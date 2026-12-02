package document

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/filter"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
)

const pointsPerMM = 72.0 / 25.4

func targetPages(pages []int, count int) ([]int, error) {
	if !validPages(pages, count) {
		return nil, failure.InvalidOptions
	}
	if len(pages) == 0 {
		all := make([]int, count)
		for i := range all {
			all[i] = i + 1
		}
		return all, nil
	}
	ordered := slices.Clone(pages)
	slices.Sort(ordered)
	return ordered, nil
}

func cropPDF(ctx context.Context, src *model.Context, task request.Task) error {
	m := task.Crop
	if m == nil {
		return failure.InvalidOptions
	}
	margins := [4]float64{m.Top, m.Right, m.Bottom, m.Left}
	for _, v := range margins {
		if !validMargin(v, 5000) {
			return failure.InvalidOptions
		}
	}
	pages, err := targetPages(task.Pages, src.PageCount)
	if err != nil {
		return err
	}
	for _, page := range pages {
		dict, _, attrs, err := src.PageDict(ctx, page, false)
		if err != nil {
			return err
		}
		box := *attrs.MediaBox
		if crop := attrs.CropBox; crop != nil {
			box.LL.X = max(box.LL.X, crop.LL.X)
			box.LL.Y = max(box.LL.Y, crop.LL.Y)
			box.UR.X = min(box.UR.X, crop.UR.X)
			box.UR.Y = min(box.UR.Y, crop.UR.Y)
		}
		unit := 1.0
		if obj, ok := dict.Find("UserUnit"); ok {
			// UserUnit is a page entry, with 1 point as the default.
			number, err := src.DereferenceNumber(obj)
			if err != nil || number <= 0 {
				return failure.InvalidPDF
			}
			unit = number
		}
		step := ((attrs.Rotate % 360) + 360) % 360 / 90
		inset := func(edge int) float64 { return margins[(edge+step)%4] * pointsPerMM / unit }
		box.UR.Y -= inset(0)
		box.UR.X -= inset(1)
		box.LL.Y += inset(2)
		box.LL.X += inset(3)
		if box.Width() <= 0 || box.Height() <= 0 {
			return failure.InvalidOptions
		}
		dict.Update("CropBox", box.Array())
	}
	return nil
}

func validMargin(v, maxValue float64) bool { return v >= 0 && v <= maxValue }

func numberPDF(ctx context.Context, src *model.Context, task request.Task) error {
	n := task.Numbers
	if n == nil || n.Start < 1 || n.Start > 999999 || !slices.Contains([]string{"bl", "bc", "br"}, n.Position) {
		return failure.InvalidOptions
	}
	pages, err := targetPages(task.Pages, src.PageCount)
	if err != nil {
		return err
	}
	dx := map[string]int{"bl": 12, "br": -12}[n.Position]
	desc := fmt.Sprintf("position:%s, offset:%d 12, rotation:0, points:11, scalefactor:1 abs, fillcolor:0 0 0", n.Position, dx)
	stamps := make(map[int]*model.Watermark, len(pages))
	for i, page := range pages {
		label := fmt.Sprint(n.Start + i)
		if n.Total {
			label = fmt.Sprintf("%s / %d", label, len(pages))
		}
		stamp, err := api.TextWatermark(ctx, label, desc, true, false, types.POINTS, src.Conf)
		if err != nil {
			return err
		}
		stamps[page] = stamp
	}
	return pdfcpu.AddWatermarksMap(ctx, src, stamps)
}

func textWatermark(text string, data []byte) (*bytes.Reader, error) {
	text = strings.TrimSpace(text)
	if text == "" || !utf8.ValidString(text) || utf8.RuneCountInString(text) > 100 || strings.ContainsFunc(text, unicode.IsControl) {
		return nil, failure.InvalidOptions
	}
	f, err := loadWatermarkFont(data)
	if err != nil {
		return nil, err
	}
	var scratch sfnt.Buffer
	for _, r := range text {
		g, err := f.GlyphIndex(&scratch, r)
		if err != nil || g == 0 {
			return nil, failure.UnsupportedText
		}
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: 72, DPI: 72})
	if err != nil {
		return nil, err
	}
	defer face.Close()
	bounds, _ := font.BoundString(face, text)
	left, top := bounds.Min.X.Floor(), bounds.Min.Y.Floor()
	pixels := image.NewNRGBA(image.Rect(0, 0, bounds.Max.X.Ceil()-left+4, bounds.Max.Y.Ceil()-top+4))
	d := font.Drawer{Dst: pixels, Src: image.NewUniform(color.NRGBA{R: 76, G: 76, B: 76, A: 255}),
		Face: face, Dot: fixed.P(2-left, 2-top)}
	d.DrawString(text)
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, pixels); err != nil {
		return nil, err
	}
	return bytes.NewReader(encoded.Bytes()), nil
}

func watermarkPDF(ctx context.Context, src *model.Context, task request.Task) error {
	w := task.Watermark
	if w == nil || w.Image != (len(task.Inputs) == 2) || !slices.Contains([]string{"c", "tl", "tr", "bl", "br"}, w.Position) ||
		w.Rotation < -180 || w.Rotation > 180 || w.Opacity < 1 || w.Opacity > 100 || w.Size < 5 || w.Size > 100 {
		return failure.InvalidOptions
	}
	pages, err := targetPages(task.Pages, src.PageCount)
	if err != nil {
		return err
	}
	var im io.ReadSeeker
	if w.Image {
		im = task.Inputs[1]
		if _, kind, err := imageConfig(im, ""); err != nil {
			return err
		} else if kind != "jpeg" && kind != "png" {
			return failure.InvalidImage
		}
	} else {
		im, err = textWatermark(w.Text, task.WatermarkFont)
		if err != nil {
			return err
		}
	}
	desc := fmt.Sprintf("position:%s, rotation:%d, opacity:%.2f, scalefactor:%.2f rel", w.Position, w.Rotation, float64(w.Opacity)/100, float64(w.Size)/100)
	stamp, err := api.ImageWatermarkForReader(ctx, im, desc, true, false, types.POINTS)
	if err != nil {
		return err
	}
	if err := pdfcpu.AddWatermarks(ctx, src, pageSet(pages), stamp); err != nil {
		return err
	}
	return nil
}

// compressScans only rewrites plain JPEG XObjects. PDF placement and every
// reference to the image stay intact.
func compressScans(ctx context.Context, src *model.Context) error {
	const maxSide = 2000
	for object, imageObject := range src.Optimize.ImageObjects {
		if err := ctx.Err(); err != nil {
			return err
		}
		sd := imageObject.ImageDict
		if sd == nil || len(sd.FilterPipeline) != 1 || sd.FilterPipeline[0].Name != filter.DCT || len(sd.FilterPipeline[0].DecodeParms) > 0 {
			continue
		}
		if len(sd.Raw) == 0 {
			continue
		}
		space := sd.Dict.NameEntry("ColorSpace")
		depth := sd.Dict.IntEntry("BitsPerComponent")
		if space == nil || (*space != "DeviceRGB" && *space != "DeviceGray") || depth == nil || *depth != 8 {
			continue
		}
		if hasImageEffects(sd.Dict) {
			continue
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(sd.Raw))
		if err != nil || max(cfg.Width, cfg.Height) <= maxSide || !safePixels(cfg.Width, cfg.Height) {
			continue
		}
		if (*space == "DeviceGray" && cfg.ColorModel != color.GrayModel) || (*space == "DeviceRGB" && cfg.ColorModel != color.YCbCrModel) {
			continue
		}
		pixels, err := jpeg.Decode(bytes.NewReader(sd.Raw))
		if err != nil {
			continue
		}
		scale := float64(maxSide) / float64(max(cfg.Width, cfg.Height))
		rect := image.Rect(0, 0, max(1, int(math.Round(float64(cfg.Width)*scale))), max(1, int(math.Round(float64(cfg.Height)*scale))))
		var resized draw.Image
		if *space == "DeviceGray" {
			resized = image.NewGray(rect)
		} else {
			resized = image.NewRGBA(rect)
		}
		draw.ApproxBiLinear.Scale(resized, rect, pixels, pixels.Bounds(), draw.Src, nil)
		var encoded bytes.Buffer
		if err := jpeg.Encode(&encoded, resized, &jpeg.Options{Quality: 75}); err != nil {
			return err
		}
		if encoded.Len() >= len(sd.Raw) {
			continue
		}
		entry, ok := src.FindTableEntryLight(object)
		if !ok || entry == nil {
			continue
		}
		replacement := *sd
		replacement.Dict = sd.Dict.Clone().(types.Dict)
		replacement.Dict.Update("Width", types.Integer(rect.Dx()))
		replacement.Dict.Update("Height", types.Integer(rect.Dy()))
		replacement.Dict.Update("Length", types.Integer(encoded.Len()))
		length := int64(encoded.Len())
		replacement.StreamLength, replacement.StreamLengthObjNr = &length, nil
		replacement.Raw, replacement.Content = encoded.Bytes(), nil
		entry.Object = replacement
		imageObject.ImageDict = &replacement
	}
	return ctx.Err()
}

func hasImageEffects(dict types.Dict) bool {
	for _, name := range []string{"Mask", "SMask", "SMaskInData", "ImageMask", "Decode", "DecodeParms", "Alternates", "Matte", "Intent", "F", "FFilter", "FDecodeParms"} {
		if _, present := dict.Find(name); present {
			return true
		}
	}
	return false
}
