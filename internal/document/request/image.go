package request

import "bytes"

// ImageImportKind returns the input format for a direct entry.
func (t Tool) ImageImportKind() (string, bool) {
	switch t {
	case ImagesToPDF:
		return "", true
	case "jpg-to-pdf":
		return "jpeg", true
	case "png-to-pdf":
		return "png", true
	case "webp-to-pdf":
		return "webp", true
	case "tiff-to-pdf":
		return "tiff", true
	default:
		return "", false
	}
}

// ImageExportKind returns the output format for a direct entry.
func (t Tool) ImageExportKind() (string, bool) {
	switch t {
	case PDFToImages:
		return "", true
	case "pdf-to-jpg":
		return "jpeg", true
	case "pdf-to-png":
		return "png", true
	case "pdf-to-tiff":
		return "tiff", true
	default:
		return "", false
	}
}

// DetectImageHeader recognizes the supported image containers from at most
// twelve bytes. The importer still validates the full image.
func DetectImageHeader(head []byte) bool {
	return bytes.HasPrefix(head, []byte("\xff\xd8\xff")) ||
		bytes.HasPrefix(head, []byte("\x89PNG\r\n\x1a\n")) ||
		bytes.HasPrefix(head, []byte("II*\x00")) ||
		bytes.HasPrefix(head, []byte("MM\x00*")) ||
		(len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP")
}

func (t *Task) UseImageConversion(head []byte) bool {
	kind, conversion := t.Tool.Conversion()
	if !conversion || kind != "" || !DetectImageHeader(head) {
		return false
	}
	t.Import = &ImageImport{Paper: "A4", Margin: 10}
	t.Tool = ImagesToPDF
	return true
}
