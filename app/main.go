package main

import (
	"bytes"
	_ "embed"
	"image"
	"image/png"

	"golang.org/x/image/draw"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"pdfworkbench/app/locales"
	"pdfworkbench/internal/document/request"
)

const (
	wideWidth    = 1024
	surfaceClass = "bg-white dark:bg-slate-900"
	dividerClass = "border-slate-200 dark:border-slate-700"
	mutedClass   = "text-slate-600 dark:text-slate-300"
)

type toolCopy struct {
	title, description message
	icon               func() *core.SVG
}

var toolCopyByID = map[request.Tool]toolCopy{
	request.ProtectPDF:     {locales.ProtectTitle, locales.ProtectDescription, lucide.Lock},
	request.UnlockPDF:      {locales.UnlockTitle, locales.UnlockDescription, lucide.LockOpen},
	request.InfoPDF:        {locales.InfoTitle, locales.InfoDescription, lucide.Info},
	request.EmbeddedImages: {locales.EmbeddedImagesTitle, locales.EmbeddedImagesDescription, lucide.Images},
	request.PDFToExcel:     {locales.PdfToExcelTitle, locales.PdfToExcelDescription, lucide.Sheet},
	request.InvoiceToExcel: {locales.InvoiceToExcelTitle, locales.InvoiceToExcelDescription, lucide.Receipt},
	request.PDFToText:      {locales.PdfToTextTitle, locales.PdfToTextDescription, lucide.FileText},
	request.SearchPDF:      {locales.SearchPDFTitle, locales.SearchPDFDescription, lucide.Search},
	request.ResizePDF:      {locales.ResizePDFTitle, locales.ResizePDFDescription, lucide.Scaling},
	request.NUpPDF:         {locales.NUpTitle, locales.NUpDescription, lucide.LayoutGrid},
	request.BookletPDF:     {locales.BookletTitle, locales.BookletDescription, lucide.BookOpen},
	request.HalvePDF:       {locales.HalveTitle, locales.HalveDescription, lucide.Columns2},
	request.FillPDF:        {locales.FillPDFTitle, locales.FillPDFDescription, lucide.ClipboardPen},
	request.AnnotatePDF:    {locales.AnnotateTitle, locales.AnnotateDescription, lucide.MessageSquare},
	request.RedactPDF:      {locales.RedactTitle, locales.RedactDescription, lucide.Square},
	request.OCRPDF:         {locales.OcrTitle, locales.OcrDescription, lucide.ScanText},
	request.CompressPDF:    {locales.CompressTitle, locales.CompressDescription, lucide.Minimize2},
	request.WatermarkPDF:   {locales.WatermarkTitle, locales.WatermarkDescription, lucide.Stamp},
	request.NumberPDF:      {locales.NumbersTitle, locales.NumbersDescription, lucide.Hash},
	request.CropPDF:        {locales.CropTitle, locales.CropDescription, lucide.Crop},
	request.MetadataPDF:    {locales.MetadataTitle, locales.MetadataDescription, lucide.FilePenLine},
	request.ImagesToPDF:    {locales.ImagesImportTitle, locales.ImagesImportDescription, lucide.Images},
	request.PDFToImages:    {locales.ImagesExportTitle, locales.ImagesExportDescription, lucide.ImageDown},
	"jpg-to-pdf":           {locales.JpgToPdfTitle, locales.ImagesImportDescription, lucide.Images},
	"png-to-pdf":           {locales.PngToPdfTitle, locales.ImagesImportDescription, lucide.Images},
	"webp-to-pdf":          {locales.WebpToPdfTitle, locales.ImagesImportDescription, lucide.Images},
	"tiff-to-pdf":          {locales.TiffToPdfTitle, locales.ImagesImportDescription, lucide.Images},
	"pdf-to-jpg":           {locales.PdfToJpgTitle, locales.ImagesExportDescription, lucide.ImageDown},
	"pdf-to-png":           {locales.PdfToPngTitle, locales.ImagesExportDescription, lucide.ImageDown},
	"pdf-to-tiff":          {locales.PdfToTiffTitle, locales.ImagesExportDescription, lucide.ImageDown},
	request.MergePDF:       {locales.MergeTitle, locales.MergeDescription, lucide.Combine},
	request.SplitPDF:       {locales.SplitTitle, locales.SplitDescription, lucide.Scissors},
	request.ExtractPDF:     {locales.ExtractTitle, locales.ExtractDescription, lucide.FileOutput},
	request.DeletePDF:      {locales.DeleteTitle, locales.DeleteDescription, lucide.FileMinus},
	request.RotatePDF:      {locales.RotateTitle, locales.RotateDescription, lucide.RotateCw},
	request.OrganizePDF:    {locales.OrganizeTitle, locales.OrganizeDescription, lucide.ListOrdered},
}

//go:embed assets/BrandMark.png
var brandPNG []byte

var brandMark = func() core.ImageSource {
	mark, err := png.Decode(bytes.NewReader(brandPNG))
	if err != nil {
		panic(err)
	}
	pixels := image.NewRGBA(image.Rect(0, 0, 60, 60))
	draw.ApproxBiLinear.Scale(pixels, pixels.Bounds(), mark, mark.Bounds(), draw.Over, nil)
	return core.ImageSource{Pixels: pixels}
}()

func heading(cx *core.Scope, label message, level int) core.Node {
	size := core.Points(14)
	if level == 1 {
		size = 19
	}
	return core.Text{ContentFunc: func() string { return label(cx) },
		Role: core.RoleHeader, AccessibilityLevel: func() int { return level },
		Style: core.Style{FontWeight: core.FontWeightBold, FontSize: size}}
}

func button(cx *core.Scope, label message, secondary bool, press func()) ui.Button {
	variant := ui.ButtonPrimary
	if secondary {
		variant = ui.ButtonSecondary
	}
	return ui.Button{TextFunc: func() string { return label(cx) }, OnPress: press, Variant: variant,
		Size: ui.SizeDefault, Style: core.Style{MaxWidth: core.Pct(100), CornerRadius: 5}}
}

func statusText(cx *core.Scope, value *core.Signal[message]) core.Text {
	return core.Text{
		Class: mutedClass, Role: core.RoleStatus,
		ContentFunc: func() string {
			if status := value.Get(); status != nil {
				return status(cx)
			}
			return ""
		},
		StyleFunc: func() core.Style {
			if value.Get() == nil {
				return core.Style{Display: core.DisplayNone}
			}
			return core.Style{FontSize: 14}
		},
	}
}

func main() { nsgo.Run(Root) }
