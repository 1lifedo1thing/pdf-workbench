package document

import (
	"context"
	"fmt"
	"slices"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

type pageDestination struct {
	page   int
	params types.Array
}

func (d pageDestination) array(pages map[int]types.IndirectRef) types.Array {
	ref, ok := pages[d.page]
	if !ok {
		return nil
	}
	return append(types.Array{ref}, d.params...)
}

type pageLink struct {
	index  int
	direct types.Dict
	dest   pageDestination
	action *linkAction
}

type pageNavigation struct {
	names    map[string]pageDestination
	outlines []pageOutline
	links    map[int][]pageLink
	uriBase  types.Object
}

func readPageNavigation(ctx context.Context, doc *model.Context) (pageNavigation, error) {
	nav := pageNavigation{names: make(map[string]pageDestination), links: make(map[int][]pageLink)}
	uri, err := doc.DereferenceDict(doc.RootDict["URI"])
	if err != nil {
		return nav, err
	}
	nav.uriBase, err = doc.Dereference(uri["Base"])
	if err != nil {
		return nav, err
	}
	pages, err := pageReferences(ctx, doc)
	if err != nil {
		return nav, err
	}
	numbers := make(map[types.IndirectRef]int, len(pages))
	for i, page := range pages {
		numbers[page] = i + 1
	}
	names, err := namedDestinations(ctx, doc)
	if err != nil {
		return nav, err
	}
	for name, value := range names {
		if err := ctx.Err(); err != nil {
			return nav, err
		}
		dest, err := readPageDestination(doc, value, numbers, nil)
		if err != nil {
			return nav, err
		}
		if dest.page != 0 {
			nav.names[name] = dest
		}
	}
	actions := linkActionReader{
		doc: doc, pages: numbers, names: nav.names, cache: make(map[types.IndirectRef]*linkAction),
	}
	for i, ref := range pages {
		if err := ctx.Err(); err != nil {
			return nav, err
		}
		page, err := doc.DereferenceDict(ref)
		if err != nil {
			return nav, err
		}
		annots, err := doc.DereferenceArray(page["Annots"])
		if err != nil {
			return nav, err
		}
		for index, ref := range annots {
			if err := ctx.Err(); err != nil {
				return nav, err
			}
			annotation, err := doc.DereferenceDict(ref)
			if err != nil {
				return nav, err
			}
			subtype, _, err := doc.DereferenceNameEntry(annotation, "Subtype")
			if err != nil {
				return nav, err
			}
			if subtype == nil || subtype.Value() != "Link" {
				continue
			}
			link := pageLink{index: index}
			if annotation["A"] != nil {
				link.action, err = actions.read(ctx, annotation["A"], 0)
			} else if annotation["Dest"] != nil {
				link.direct = annotation
				link.dest, err = readPageDestination(doc, annotation["Dest"], numbers, nav.names)
			}
			if err != nil {
				return nav, err
			}
			if link.direct != nil || link.action != nil {
				nav.links[i+1] = append(nav.links[i+1], link)
			}
		}
	}
	nav.outlines, err = readPageOutlines(ctx, doc, numbers, nav.names)
	return nav, err
}

func pageReferences(ctx context.Context, doc *model.Context) ([]types.IndirectRef, error) {
	root, err := doc.Pages()
	if err != nil {
		return nil, err
	}
	stack := []types.IndirectRef{*root}
	visited := make(map[types.IndirectRef]bool)
	var pages []types.IndirectRef
	for len(stack) > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		ref := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if visited[ref] {
			return nil, fmt.Errorf("%w: repeated page tree object %v", ErrInvalidPDF, ref)
		}
		visited[ref] = true
		node, err := doc.DereferenceDict(ref)
		if err != nil {
			return nil, err
		}
		name, _, err := doc.DereferenceNameEntry(node, "Type")
		if err != nil {
			return nil, err
		}
		if name != nil && name.Value() == "Page" {
			pages = append(pages, ref)
			continue
		}
		kids, err := doc.DereferenceArray(node["Kids"])
		if err != nil {
			return nil, err
		}
		for _, kid := range slices.Backward(kids) {
			if ref, ok := kid.(types.IndirectRef); ok {
				stack = append(stack, ref)
			}
		}
	}
	return pages, nil
}

func localDestinationEntry(doc *model.Context, dict types.Dict) (types.Dict, string, error) {
	action, err := doc.DereferenceDict(dict["A"])
	if err != nil {
		return nil, "", err
	}
	if action != nil {
		kind, _, err := doc.DereferenceNameEntry(action, "S")
		if err != nil {
			return nil, "", err
		}
		if kind != nil && kind.Value() == "GoTo" {
			return action, "D", nil
		}
		return nil, "", nil
	}
	if dict["Dest"] != nil {
		return dict, "Dest", nil
	}
	return nil, "", nil
}

func readPageDestination(doc *model.Context, value types.Object, pages map[types.IndirectRef]int, names map[string]pageDestination) (pageDestination, error) {
	obj, err := doc.Dereference(value)
	if err != nil {
		return pageDestination{}, err
	}
	if dict, ok := obj.(types.Dict); ok {
		obj, err = doc.Dereference(dict["D"])
		if err != nil {
			return pageDestination{}, err
		}
	}
	arr, ok := obj.(types.Array)
	if !ok {
		name, err := doc.DestName(obj)
		return names[name], err
	}
	if len(arr) < 2 {
		return pageDestination{}, nil
	}
	var page int
	switch target := arr[0].(type) {
	case types.IndirectRef:
		page = pages[target]
	case types.Integer:
		// Some PDFs store a zero-based page index in a local destination.
		if target >= 0 && int(target) < len(pages) {
			page = int(target) + 1
		}
	}
	if page == 0 {
		return pageDestination{}, nil
	}
	params := make(types.Array, 0, len(arr)-1)
	for _, value := range arr[1:] {
		value, err := doc.Dereference(value)
		if err != nil {
			return pageDestination{}, err
		}
		switch value.(type) {
		case nil, types.Name, types.Integer, types.Float:
			params = append(params, value)
		default:
			return pageDestination{}, nil
		}
	}
	return pageDestination{page, params}, nil
}

func (nav pageNavigation) extract(ctx context.Context, src *model.Context, pages []int) (*model.Context, error) {
	// The extractor mutates its source name tree and may follow a direct link
	// into a page outside the selection. Add the destinations after copying.
	tree, hasTree := src.Names["Dests"]
	delete(src.Names, "Dests")
	defer func() {
		if hasTree {
			src.Names["Dests"] = tree
		}
	}()
	type removedEntry struct {
		dict  types.Dict
		key   string
		value types.Object
	}
	var removed []removedEntry
	defer func() {
		for _, entry := range removed {
			entry.dict[entry.key] = entry.value
		}
	}()
	detach := func(dict types.Dict, key string) {
		if value, ok := dict[key]; ok {
			removed = append(removed, removedEntry{dict, key, value})
			dict.Delete(key)
		}
	}
	seenActions := make(map[*linkAction]bool)
	for _, page := range pages {
		for _, link := range nav.links[page] {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if link.action == nil {
				detach(link.direct, "Dest")
				continue
			}
			if err := link.action.detach(ctx, seenActions, detach); err != nil {
				return nil, err
			}
		}
	}
	return pdfcpu.ExtractPages(ctx, src, pages, false)
}

func (nav pageNavigation) apply(ctx context.Context, doc *model.Context, pages []int) error {
	if nav.uriBase != nil {
		doc.RootDict["URI"] = types.Dict{"Base": nav.uriBase}
	}
	refs, err := pageReferences(ctx, doc)
	if err != nil {
		return err
	}
	if len(refs) != len(pages) {
		return fmt.Errorf("%w: expected %d exported pages, found %d", ErrInvalidPDF, len(pages), len(refs))
	}
	// The pdfcpu writer expects a direct /Type on each copied page.
	for _, ref := range refs {
		if err := ctx.Err(); err != nil {
			return err
		}
		page, err := doc.DereferenceDict(ref)
		if err != nil {
			return err
		}
		page["Type"] = types.Name("Page")
	}
	if len(nav.names) == 0 && len(nav.links) == 0 && len(nav.outlines) == 0 {
		return ctx.Err()
	}
	targets := make(map[int]types.IndirectRef, len(pages))
	for i, page := range pages {
		targets[page] = refs[i]
	}
	names := make(map[string]types.Object)
	for name, dest := range nav.names {
		if target := dest.array(targets); target != nil {
			names[name] = target
		}
	}
	if err := setNamedDestinations(ctx, doc, names); err != nil {
		return err
	}
	actions := linkActionWriter{doc: doc, targets: targets, cache: make(map[types.IndirectRef]types.Object)}
	for i, page := range pages {
		if err := ctx.Err(); err != nil {
			return err
		}
		if links := nav.links[page]; len(links) != 0 {
			if err := remapPageLinks(ctx, &actions, refs[i], links); err != nil {
				return err
			}
		}
	}
	return writePageOutlines(ctx, doc, nav.outlines, targets)
}

func remapPageLinks(ctx context.Context, actions *linkActionWriter, ref types.IndirectRef, links []pageLink) error {
	doc := actions.doc
	page, err := doc.DereferenceDict(ref)
	if err != nil {
		return err
	}
	annots, err := doc.DereferenceArray(page["Annots"])
	if err != nil {
		return err
	}
	for _, link := range slices.Backward(links) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if link.index >= len(annots) {
			return fmt.Errorf("%w: missing copied link annotation", ErrInvalidPDF)
		}
		dict, err := doc.DereferenceDict(annots[link.index])
		if err != nil {
			return err
		}
		if link.action != nil {
			action, err := actions.remap(ctx, dict["A"], link.action)
			if err != nil {
				return err
			}
			if action != nil {
				dict["A"] = action
				continue
			}
		} else if target := link.dest.array(actions.targets); target != nil {
			dict["Dest"] = target
			continue
		}
		annots = slices.Delete(annots, link.index, link.index+1)
	}
	if len(annots) == 0 {
		page.Delete("Annots")
	} else {
		page["Annots"] = annots
	}
	return nil
}
