package request

// DocumentKind identifies an imported document independently of its filename.
type DocumentKind string

const (
	DOCX     DocumentKind = "docx"
	XLSX     DocumentKind = "xlsx"
	TXT      DocumentKind = "txt"
	Markdown DocumentKind = "markdown"
	HTML     DocumentKind = "html"
	RTF      DocumentKind = "rtf"
	EML      DocumentKind = "eml"
	EPUB     DocumentKind = "epub"
	ODT      DocumentKind = "odt"
	ODS      DocumentKind = "ods"
	ODP      DocumentKind = "odp"
	ODG      DocumentKind = "odg"
	PPTX     DocumentKind = "pptx"
)

const ConvertToPDF Tool = "convert-to-pdf"

func (t Tool) TextExportKind() (DocumentKind, bool) {
	switch t {
	case "pdf-to-html":
		return HTML, true
	case "pdf-to-markdown":
		return Markdown, true
	case "pdf-to-rtf":
		return RTF, true
	case "pdf-to-epub":
		return EPUB, true
	default:
		return "", false
	}
}

// Conversion returns the format required by a direct entry. The unified
// entries leave it empty so the worker can identify the source.
func (t Tool) Conversion() (DocumentKind, bool) {
	switch t {
	case ConvertToPDF, "pdf-converter":
		return "", true
	case "docx-to-pdf":
		return DOCX, true
	case "xlsx-to-pdf":
		return XLSX, true
	case "txt-to-pdf":
		return TXT, true
	case "markdown-to-pdf":
		return Markdown, true
	case "webpage-to-pdf":
		return HTML, true
	case "rtf-to-pdf":
		return RTF, true
	case "eml-to-pdf":
		return EML, true
	case "epub-to-pdf":
		return EPUB, true
	case "odt-to-pdf":
		return ODT, true
	case "ods-to-pdf":
		return ODS, true
	case "odp-to-pdf":
		return ODP, true
	case "odg-to-pdf":
		return ODG, true
	case "pptx-to-pdf":
		return PPTX, true
	default:
		return "", false
	}
}

type Conversion struct {
	Name  string `json:"name,omitempty"`
	Sheet string `json:"sheet,omitempty"` // empty selects all visible worksheets
}

type ConversionWarning string

const (
	LayoutChanged        ConversionWarning = "layoutChanged"
	MissingFormulaResult ConversionWarning = "missingFormulaResult"
	ExternalImages       ConversionWarning = "externalImages"
	MissingGlyphs        ConversionWarning = "missingGlyphs"
)

// Result reports only an output that the caller can publish after success.
type Result struct {
	Format                     Format
	OriginalBytes, OutputBytes int64
	OriginalUsed               bool
	Partial                    bool
	Warnings                   []ConversionWarning
}
