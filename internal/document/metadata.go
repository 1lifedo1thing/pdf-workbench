package document

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
)

const (
	rdfNS = "http://www.w3.org/1999/02/22-rdf-syntax-ns#"
	dcNS  = "http://purl.org/dc/elements/1.1/"
	pdfNS = "http://ns.adobe.com/pdf/1.3/"
)

type metadataField struct {
	key   string
	name  xml.Name
	value *string
}

func editMetadata(ctx context.Context, doc *model.Context, opts *request.Metadata) error {
	if opts == nil {
		return failure.InvalidOptions
	}
	fields := []metadataField{
		{"Title", xml.Name{Space: dcNS, Local: "title"}, opts.Title},
		{"Author", xml.Name{Space: dcNS, Local: "creator"}, opts.Author},
		{"Subject", xml.Name{Space: dcNS, Local: "description"}, opts.Subject},
		{"Keywords", xml.Name{Space: pdfNS, Local: "Keywords"}, opts.Keywords},
	}
	var changes []metadataField
	for _, f := range fields {
		if f.value == nil {
			continue
		}
		if len(*f.value) > 4096 || !utf8.ValidString(*f.value) || strings.ContainsFunc(*f.value, func(r rune) bool {
			return (r < 0x20 && r != '\t' && r != '\n' && r != '\r') || r == 0xfffe || r == 0xffff
		}) {
			return failure.InvalidOptions
		}
		changes = append(changes, f)
	}
	if len(changes) == 0 {
		return failure.InvalidOptions
	}
	info := types.NewDict()
	if doc.Info != nil {
		var err error
		info, err = doc.DereferenceDict(*doc.Info)
		if err != nil {
			return err
		}
	}
	if info == nil {
		return failure.InvalidPDF
	}
	for _, f := range changes {
		if *f.value == "" {
			info.Delete(f.key)
		} else {
			info.Update(f.key, types.NewHexLiteral([]byte(types.EncodeUTF16String(*f.value))))
		}
	}
	if doc.Info == nil {
		var err error
		doc.Info, err = doc.IndRefForNewObject(info)
		if err != nil {
			return err
		}
	}
	root, err := doc.Catalog()
	if err != nil {
		return err
	}
	metadata, ok := root.Find("Metadata")
	if !ok {
		return nil
	}
	stream, _, err := doc.DereferenceStreamDict(metadata)
	if err != nil || stream == nil {
		return fmt.Errorf("%w: invalid XMP stream", failure.InvalidPDF)
	}
	const maxXMP = 8 << 20
	if err := stream.DecodeWithLimit(maxXMP); err != nil {
		return fmt.Errorf("%w: decode XMP: %w", failure.InvalidPDF, err)
	}
	if len(stream.Content) > maxXMP {
		return failure.InvalidPDF
	}
	updated, err := updateXMP(ctx, stream.Content, changes)
	if err != nil {
		return fmt.Errorf("%w: update XMP: %w", failure.InvalidPDF, err)
	}
	replacement, err := doc.NewStreamDictForBuf(updated)
	if err != nil {
		return err
	}
	replacement.InsertName("Type", "Metadata")
	replacement.InsertName("Subtype", "XML")
	if err := replacement.Encode(); err != nil {
		return err
	}
	ref, err := doc.IndRefForNewObject(*replacement)
	if err != nil {
		return err
	}
	root.Update("Metadata", *ref)
	return nil
}

// updateXMP uses XML offsets to preserve unrelated markup, namespace aliases,
// comments and the packet wrapper. Only document-level RDF properties are edited.
func updateXMP(ctx context.Context, data []byte, changes []metadataField) ([]byte, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var out bytes.Buffer
	var depth, rdfDepth, rdfStart, descriptionDepth, cursor int
	var written bool
	values := make(map[xml.Name]string, len(changes))
	for _, f := range changes {
		values[f.name] = *f.value
	}
	writeTo := func(end int) { out.Write(data[cursor:end]); cursor = end }
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		start := int(decoder.InputOffset())
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		end := int(decoder.InputOffset())
		switch t := token.(type) {
		case xml.StartElement:
			depth++
			switch {
			case rdfDepth == 0 && t.Name == (xml.Name{Space: rdfNS, Local: "RDF"}):
				rdfDepth, rdfStart = depth, start
			case rdfDepth > 0 && depth == rdfDepth+1 && t.Name == (xml.Name{Space: rdfNS, Local: "Description"}) && documentDescription(t):
				descriptionDepth = depth
				writeTo(start)
				if err := writeXMPDescription(&out, data[start:end], t, values, changes, !written); err != nil {
					return nil, err
				}
				written = true
				cursor = end
			case descriptionDepth > 0 && depth == descriptionDepth+1:
				if _, changed := values[t.Name]; changed {
					writeTo(start)
					if err := decoder.Skip(); err != nil {
						return nil, err
					}
					cursor = int(decoder.InputOffset())
					depth--
				}
			}
		case xml.EndElement:
			if depth == descriptionDepth {
				descriptionDepth = 0
			}
			if depth == rdfDepth {
				if !written {
					writeTo(start)
					selfClosing := bytes.HasSuffix(data[rdfStart:start], []byte("/>"))
					if selfClosing {
						out.Truncate(out.Len() - 2)
						out.WriteByte('>')
					}
					out.WriteString(`<rdf:Description xmlns:rdf="` + rdfNS + `" rdf:about="">`)
					writeXMPFields(&out, changes)
					out.WriteString("</rdf:Description>")
					if selfClosing {
						raw, err := xml.NewDecoder(bytes.NewReader(data[rdfStart:start])).RawToken()
						if err != nil {
							return nil, err
						}
						name := raw.(xml.StartElement).Name
						out.WriteString("</" + xmpQName(name) + ">")
					}
					written = true
				}
				rdfDepth = 0
			}
			depth--
		}
	}
	if !written {
		return nil, errors.New("missing document RDF")
	}
	writeTo(len(data))
	return out.Bytes(), nil
}

func documentDescription(t xml.StartElement) bool {
	for _, attr := range t.Attr {
		if attr.Name.Space != rdfNS {
			continue
		}
		switch attr.Name.Local {
		case "ID", "nodeID":
			return false
		case "about":
			if attr.Value != "" {
				return false
			}
		}
	}
	return true
}

func writeXMPDescription(dst *bytes.Buffer, original []byte, tag xml.StartElement, values map[xml.Name]string, changes []metadataField, add bool) error {
	raw := xml.NewDecoder(bytes.NewReader(original))
	token, err := raw.RawToken()
	if err != nil {
		return err
	}
	start := token.(xml.StartElement)
	dst.WriteString("<" + xmpQName(start.Name))
	for i, attr := range start.Attr {
		if _, changed := values[tag.Attr[i].Name]; changed {
			continue
		}
		dst.WriteString(" " + xmpQName(attr.Name) + `="`)
		xml.EscapeText(dst, []byte(attr.Value))
		dst.WriteByte('"')
	}
	dst.WriteByte('>')
	if add {
		writeXMPFields(dst, changes)
	}
	if bytes.HasSuffix(original, []byte("/>")) {
		dst.WriteString("</" + xmpQName(start.Name) + ">")
	}
	return nil
}

func xmpQName(n xml.Name) string {
	if n.Space == "" {
		return n.Local
	}
	return n.Space + ":" + n.Local
}

func writeXMPFields(dst *bytes.Buffer, changes []metadataField) {
	for _, f := range changes {
		if *f.value == "" {
			continue
		}
		prefix := "dc"
		if f.name.Space == pdfNS {
			prefix = "pdf"
		}
		name := prefix + ":" + f.name.Local
		dst.WriteString("<" + name + " xmlns:" + prefix + `="` + f.name.Space + `">`)
		switch f.key {
		case "Title", "Subject":
			dst.WriteString(`<rdf:Alt xmlns:rdf="` + rdfNS + `"><rdf:li xml:lang="x-default">`)
		case "Author":
			dst.WriteString(`<rdf:Seq xmlns:rdf="` + rdfNS + `"><rdf:li>`)
		}
		xml.EscapeText(dst, []byte(*f.value))
		switch f.key {
		case "Title", "Subject":
			dst.WriteString("</rdf:li></rdf:Alt>")
		case "Author":
			dst.WriteString("</rdf:li></rdf:Seq>")
		}
		dst.WriteString("</" + name + ">")
	}
}
