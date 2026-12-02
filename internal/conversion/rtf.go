package conversion

import (
	"bytes"
	"encoding/hex"
	"strconv"
	"strings"
	"unicode/utf16"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
)

type rtfGroup struct {
	codepage  encoding.Encoding
	fallback  int
	hidden    bool
	ignorable bool
	image     *rtfPicture
}

type rtfPicture struct {
	bytes bytes.Buffer
	hex   bytes.Buffer
}

func (l *layout) rtf(data []byte) error {
	data = bytes.TrimSpace(data)
	var (
		text         strings.Builder
		encoded      bytes.Buffer
		stack        []rtfGroup
		group        = rtfGroup{codepage: charmap.Windows1252, fallback: 1}
		skipFallback int
		surrogate    rune
	)
	l.warnings[request.LayoutChanged] = true
	flushEncoded := func() error {
		if encoded.Len() == 0 {
			return nil
		}
		decoded, err := group.codepage.NewDecoder().Bytes(encoded.Bytes())
		if err != nil {
			return err
		}
		text.Write(decoded)
		encoded.Reset()
		return nil
	}
	flush := func() error {
		if err := flushEncoded(); err != nil {
			return err
		}
		if surrogate != 0 {
			text.WriteRune('□')
			surrogate = 0
		}
		if text.Len() == 0 {
			return nil
		}
		err := l.plain(text.String())
		text.Reset()
		return err
	}
	putByte := func(b byte) {
		if skipFallback > 0 {
			skipFallback--
		} else if !group.hidden {
			encoded.WriteByte(b)
		}
	}
	for i := 0; i < len(data); {
		if i%256 == 0 {
			if err := l.ctx.Err(); err != nil {
				return err
			}
		}
		b := data[i]
		i++
		switch b {
		case '{':
			if err := flushEncoded(); err != nil {
				return err
			}
			if len(stack) >= 128 || (len(stack) == 0 && i != 1) {
				return failure.InvalidDocument
			}
			stack = append(stack, group)
		case '}':
			if len(stack) == 0 {
				return failure.InvalidDocument
			}
			if err := flushEncoded(); err != nil {
				return err
			}
			parent := stack[len(stack)-1]
			if image := group.image; image != nil && image != parent.image {
				if err := flush(); err != nil {
					return err
				}
				raw := image.bytes.Bytes()
				if len(raw) == 0 && image.hex.Len() > 0 {
					raw = make([]byte, hex.DecodedLen(image.hex.Len()))
					if _, err := hex.Decode(raw, image.hex.Bytes()); err != nil {
						return failure.InvalidDocument
					}
				}
				decoded, err := decodeLocalImage(raw)
				if err != nil {
					return err
				}
				if err := l.picture(decoded); err != nil {
					return err
				}
			}
			group = parent
			stack = stack[:len(stack)-1]
			if len(stack) == 0 && i != len(data) {
				return failure.InvalidDocument
			}
		case '\r', '\n':
		case '\\':
			if i == len(data) {
				return failure.InvalidDocument
			}
			next := data[i]
			i++
			switch next {
			case '\\', '{', '}':
				putByte(next)
				continue
			case '\'':
				if i+2 > len(data) {
					return failure.InvalidDocument
				}
				var decoded [1]byte
				if _, err := hex.Decode(decoded[:], data[i:i+2]); err != nil {
					return failure.InvalidDocument
				}
				putByte(decoded[0])
				i += 2
				continue
			case '*':
				group.ignorable = true
				continue
			case '~', '_', '-':
				value := map[byte]byte{'~': ' ', '_': '-', '-': '-'}[next]
				putByte(value)
				continue
			}
			if !rtfLetter(next) {
				continue
			}
			start := i - 1
			for i < len(data) && rtfLetter(data[i]) {
				i++
			}
			word := string(data[start:i])
			numStart := i
			if i < len(data) && data[i] == '-' {
				i++
			}
			for i < len(data) && data[i] >= '0' && data[i] <= '9' {
				i++
			}
			value := 0
			if i > numStart {
				var err error
				value, err = strconv.Atoi(string(data[numStart:i]))
				if err != nil {
					return failure.InvalidDocument
				}
			}
			if i < len(data) && data[i] == ' ' {
				i++
			}
			if word == "bin" {
				if value < 0 || value > len(data)-i {
					return failure.InvalidDocument
				}
				if group.image != nil {
					group.image.bytes.Write(data[i : i+value])
				}
				i += value
				continue
			}
			if err := flushEncoded(); err != nil {
				return err
			}
			if group.ignorable {
				group.hidden = true
				group.ignorable = false
			}
			if group.hidden {
				continue
			}
			switch word {
			case "fonttbl", "colortbl", "stylesheet", "info", "object", "header", "footer", "listtable", "listoverridetable", "generator":
				group.hidden = true
			case "pict":
				group.image = &rtfPicture{}
				group.hidden = true
			case "ansicpg":
				codepage := rtfEncoding(value)
				if codepage == nil {
					return failure.UnsupportedFormat
				}
				group.codepage = codepage
			case "uc":
				if value < 0 || value > 16 {
					return failure.InvalidDocument
				}
				group.fallback = value
			case "u":
				if value < -32768 || value > 65535 {
					return failure.InvalidDocument
				}
				r := rune(uint16(value))
				switch {
				case surrogate != 0:
					text.WriteRune(utf16.DecodeRune(surrogate, r))
					surrogate = 0
				case r >= 0xd800 && r <= 0xdbff:
					surrogate = r
				default:
					text.WriteRune(r)
				}
				skipFallback = group.fallback
			case "par", "line":
				text.WriteByte('\n')
			case "tab":
				text.WriteByte('\t')
			case "page":
				if err := flush(); err != nil {
					return err
				}
				if err := l.page(); err != nil {
					return err
				}
			case "emdash":
				text.WriteRune('—')
			case "endash":
				text.WriteRune('–')
			case "bullet":
				text.WriteRune('•')
			}
		default:
			if group.image != nil {
				if b != ' ' && b != '\t' {
					group.image.hex.WriteByte(b)
				}
			} else {
				putByte(b)
			}
		}
	}
	if len(stack) != 0 {
		return failure.InvalidDocument
	}
	return flush()
}

func rtfLetter(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

func rtfEncoding(value int) encoding.Encoding {
	switch value {
	case 936:
		return simplifiedchinese.GBK
	case 950:
		return traditionalchinese.Big5
	case 932:
		return japanese.ShiftJIS
	case 949:
		return korean.EUCKR
	case 437:
		return charmap.CodePage437
	case 1250:
		return charmap.Windows1250
	case 1251:
		return charmap.Windows1251
	case 1252:
		return charmap.Windows1252
	case 1253:
		return charmap.Windows1253
	case 1254:
		return charmap.Windows1254
	case 1255:
		return charmap.Windows1255
	case 1256:
		return charmap.Windows1256
	case 1257:
		return charmap.Windows1257
	case 1258:
		return charmap.Windows1258
	default:
		return nil
	}
}
