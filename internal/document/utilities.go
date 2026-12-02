package document

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
)

func passwordPDF(ctx context.Context, task request.Task, dst io.Writer) error {
	if !utf8.ValidString(task.Password) || len(task.Password) > 127 || (task.Tool == request.ProtectPDF && task.Password == "") {
		return failure.InvalidOptions
	}
	conf := model.NewDefaultConfiguration()
	conf.Offline, conf.PreserveInfoDict = true, true
	src := task.Inputs[0]
	var err error
	if task.Tool == request.ProtectPDF {
		var owner [24]byte
		if _, err := rand.Read(owner[:]); err != nil {
			return err
		}
		conf.UserPW, conf.OwnerPW = task.Password, hex.EncodeToString(owner[:])
		conf.EncryptUsingAES, conf.EncryptKeyLength = true, 256
		conf.Permissions = model.PermissionsAll
		err = api.Encrypt(ctx, src, dst, conf)
	} else {
		conf.UserPW, conf.OwnerPW = task.Password, task.Password
		err = api.Decrypt(ctx, src, dst, conf)
	}
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case err == nil:
		return nil
	case errors.Is(err, pdfcpu.ErrOwnerPasswordRequired), errors.Is(err, pdfcpu.ErrPermissionDenied):
		return failure.OwnerPassword
	case errors.Is(err, pdfcpu.ErrWrongPassword):
		return failure.WrongPassword
	case errors.Is(err, pdfcpu.ErrEncrypted):
		return failure.AlreadyEncrypted
	case errors.Is(err, pdfcpu.ErrNotEncrypted):
		return failure.NotEncrypted
	default:
		return fmt.Errorf("%w: %w", failure.InvalidPDF, err)
	}
}

func inspectPDF(ctx context.Context, src io.ReadSeeker, conf *model.Configuration, dst io.Writer) error {
	info, err := api.PDFInfo(ctx, src, "", nil, true, conf)
	if err != nil {
		if errors.Is(err, pdfcpu.ErrWrongPassword) || errors.Is(err, pdfcpu.ErrOwnerPasswordRequired) {
			// The file header remains readable without decrypting the body.
			var header [1024]byte
			var version string
			if _, seekErr := src.Seek(0, io.SeekStart); seekErr == nil {
				n, _ := io.ReadFull(src, header[:])
				version = pdfHeaderVersion(string(header[:n]))
			}
			return json.NewEncoder(dst).Encode(request.PDFInfo{Encrypted: true, Version: version})
		}
		return fmt.Errorf("%w: %w", failure.InvalidPDF, err)
	}
	result := request.PDFInfo{
		Version: info.Version, PageCount: info.PageCount, Encrypted: info.Encrypted,
		Title: info.Title, Author: info.Author, Subject: info.Subject, Keywords: strings.Join(info.Keywords, ", "),
		Creator: info.Creator, Producer: info.Producer,
	}
	for dim := range info.PageDimensions {
		result.Sizes = append(result.Sizes, fmt.Sprintf("%.1f × %.1f mm", dim.Width/pointsPerMM, dim.Height/pointsPerMM))
	}
	for _, font := range info.Fonts {
		result.Fonts = append(result.Fonts, font.Name)
	}
	slices.Sort(result.Sizes)
	slices.Sort(result.Fonts)
	result.Fonts = slices.Compact(result.Fonts)
	return json.NewEncoder(dst).Encode(result)
}

func pdfHeaderVersion(header string) string {
	_, after, found := strings.Cut(header, "%PDF-")
	if found && len(after) >= 3 && (after[0] == '1' || after[0] == '2') && after[1] == '.' && after[2] >= '0' && after[2] <= '9' {
		return after[:3]
	}
	return ""
}

func extractEmbedded(ctx context.Context, task request.Task, dst io.Writer, conf *model.Configuration) (bool, error) {
	conf.UnsupportedResourcePolicy = model.UnsupportedResourceSkip
	archive := zip.NewWriter(dst)
	seen := make(map[int]bool)
	partial := false
	count := 0
	err := api.ExtractImages(ctx, task.Inputs[0], pageSelection(task.Pages), func(im model.Image, _ bool, _ int) error {
		if im.Thumb || im.IsImgMask {
			return nil
		}
		if seen[im.ObjNr] {
			return nil
		}
		seen[im.ObjNr] = true
		switch im.FileType {
		case "jpg", "png", "tif", "tiff", "jp2", "jpx", "webp", "jbig2":
		default:
			partial = true
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		w, err := archive.CreateHeader(&zip.FileHeader{
			Name:   fmt.Sprintf("page-%03d-image-%03d.%s", im.PageNr, count+1, im.FileType),
			Method: zip.Store,
		})
		if err != nil {
			return err
		}
		count++
		_, err = io.Copy(w, &cancellableReader{ctx: ctx, Reader: im.Reader})
		return err
	}, conf)
	if err != nil {
		var skipped *api.UnsupportedResourceError
		if !errors.As(err, &skipped) || ctx.Err() != nil {
			return false, err
		}
		partial = true
	}
	if count == 0 {
		if partial {
			return false, failure.UnsupportedImages
		}
		return false, failure.NoImages
	}
	return partial, archive.Close()
}

type cancellableReader struct {
	ctx context.Context
	io.Reader
}

func (r *cancellableReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

func pageSelection(pages []int) []string {
	if len(pages) == 0 {
		return nil
	}
	selection := make([]string, len(pages))
	for i, p := range pages {
		selection[i] = strconv.Itoa(p)
	}
	return selection
}

func layoutPDF(ctx context.Context, task request.Task, src *model.Context, dst io.Writer) error {
	l := task.Layout
	if l == nil {
		return failure.InvalidOptions
	}
	if !validPages(task.Pages, src.PageCount) {
		return failure.InvalidOptions
	}
	switch task.Tool {
	case request.ResizePDF:
		var dim types.Dim
		switch l.Paper {
		case "A4", "Letter":
			dim = *types.PaperSize[l.Paper]
		case "custom":
			if !(l.Width >= 10 && l.Width <= 1500 && l.Height >= 10 && l.Height <= 1500) {
				return failure.InvalidOptions
			}
			dim = types.Dim{Width: l.Width * pointsPerMM, Height: l.Height * pointsPerMM}
		default:
			return failure.InvalidOptions
		}
		res := &model.Resize{PageDim: &dim, UserDim: true, EnforceOrient: true, DisableContentRotation: true}
		pages, err := targetPages(task.Pages, src.PageCount)
		if err != nil {
			return err
		}
		if err := pdfcpu.Resize(ctx, src, pageSet(pages), res); err != nil {
			return err
		}
		return api.Write(ctx, src, dst, src.Conf)
	case request.HalvePDF:
		return halvePDF(ctx, src, dst, pageSet(task.Pages), l.Vertical)
	}
	return failure.InvalidOptions
}

func sheetPDF(ctx context.Context, task request.Task, dst io.Writer, conf *model.Configuration) error {
	if task.Layout == nil {
		return failure.InvalidOptions
	}
	if task.Tool == request.BookletPDF {
		nup, err := api.PDFBookletConfig(2, "formsize:A4L", conf)
		if err != nil {
			return err
		}
		return api.Booklet(ctx, task.Inputs[0], dst, nil, nil, nup, conf)
	}
	if task.Layout.PerSheet != 2 && task.Layout.PerSheet != 4 {
		return failure.InvalidOptions
	}
	paper := "A4"
	if task.Layout.PerSheet == 2 {
		paper = "A4L"
	}
	nup, err := api.PDFNUpConfig(task.Layout.PerSheet, "formsize:"+paper, conf)
	if err != nil {
		return err
	}
	return api.NUp(ctx, task.Inputs[0], dst, nil, nil, nup, conf)
}

func halvePDF(ctx context.Context, src *model.Context, dst io.Writer, selected types.IntSet, vertical bool) error {
	var order []int
	for page := 1; page <= src.PageCount; page++ {
		order = append(order, page)
		if len(selected) == 0 || selected[page] {
			order = append(order, page)
		}
	}
	out, err := pdfcpu.ExtractPages(ctx, src, order, false)
	if err != nil {
		return err
	}
	// Imported page lists cache dimensions separately; the new page tree owns
	// one dictionary per occurrence when usePgCache is false.
	out.PageCount = len(order)
	index := 1
	for page := 1; page <= src.PageCount; page++ {
		if len(selected) != 0 && !selected[page] {
			index++
			continue
		}
		for half := range 2 {
			dict, _, attrs, err := out.PageDict(ctx, index, false)
			if err != nil {
				return err
			}
			region := request.Region{Width: 0.5, Height: 1, X: float64(half) / 2}
			if vertical {
				region = request.Region{Width: 1, Height: 0.5, Y: float64(half) / 2}
			}
			box := pdfRegion(attrs, region)
			dict.Update("CropBox", box.Array())
			dict.Update("MediaBox", box.Array())
			index++
		}
	}
	return api.Write(ctx, out, dst, src.Conf)
}
