package ocr

import (
	"context"
	"image"
	"math"
	"strconv"
	"strings"
)

type Recognition struct {
	TSV      string
	rotation pageRotation
}

// SourceBounds maps a box from the OCR image to the original page's pixels.
func (r Recognition) SourceBounds(box image.Rectangle) image.Rectangle {
	if !r.rotation.active {
		return box
	}
	return r.rotation.sourceBounds(box)
}

// RecognizeBest deskews a grayscale page and retries an enhanced copy when
// the first pass is uncertain. TSV coordinates refer to the deskewed image.
func RecognizeBest(ctx context.Context, engine Engine, source *image.Gray, dpi int) (Recognition, error) {
	if source == nil || source.Rect.Empty() {
		return Recognition{}, nil
	}
	width, height := source.Rect.Dx(), source.Rect.Dy()
	angle := deskewAngle(ctx, source)
	aligned := source
	var result Recognition
	if angle != 0 {
		result.rotation = newPageRotation(width, height, angle)
		aligned = rotateGray(source, result.rotation)
	}
	text, err := engine.Recognize(ctx, aligned.Pix, width, height, dpi)
	if err != nil {
		return Recognition{}, err
	}
	result.TSV = text
	best := tsvScore(text)
	if best.confidence >= 88 && best.words >= 4 {
		return result, nil
	}
	if err := ctx.Err(); err != nil {
		return Recognition{}, err
	}
	enhanced := enhanceGray(aligned)
	candidate, err := engine.Recognize(ctx, enhanced.Pix, width, height, dpi)
	if err != nil {
		return Recognition{}, err
	}
	if score := tsvScore(candidate); score.betterThan(best) {
		result.TSV = candidate
	}
	return result, nil
}

type recognitionScore struct {
	confidence float64
	words      int
	characters int
}

func (s recognitionScore) betterThan(other recognitionScore) bool {
	if s.words == 0 {
		return false
	}
	if other.words == 0 {
		return true
	}
	// Prefer a similarly confident result that retains more recognized text.
	return s.confidence+min(8, float64(s.characters-other.characters))*0.35 > other.confidence+0.75
}

func tsvScore(tsv string) recognitionScore {
	var score recognitionScore
	var confidence float64
	for _, line := range strings.Split(tsv, "\n") {
		fields := strings.SplitN(line, "\t", 12)
		if len(fields) != 12 || fields[0] != "5" || strings.TrimSpace(fields[11]) == "" {
			continue
		}
		value, err := strconv.ParseFloat(fields[10], 64)
		if err == nil && value >= 0 && value <= 100 {
			confidence += value
			score.words++
			score.characters += len([]rune(strings.TrimSpace(fields[11])))
		}
	}
	if score.words > 0 {
		score.confidence = confidence / float64(score.words)
	}
	return score
}

func deskewAngle(ctx context.Context, source *image.Gray) float64 {
	const scale = 4
	w, h := source.Rect.Dx(), source.Rect.Dy()
	if w < 240 || h < 240 {
		return 0
	}
	smallW, smallH := max(1, w/scale), max(1, h/scale)
	small := make([]uint8, smallW*smallH)
	for y := range smallH {
		if y&31 == 0 && ctx.Err() != nil {
			return 0
		}
		for x := range smallW {
			small[y*smallW+x] = source.GrayAt(source.Rect.Min.X+x*scale, source.Rect.Min.Y+y*scale).Y
		}
	}
	bestAngle, baseline, best := 0.0, projectionScore(ctx, small, smallW, smallH, 0), 0.0
	for step := -15; step <= 15; step++ {
		if ctx.Err() != nil {
			return 0
		}
		angle := float64(step) * 0.2
		if angle == 0 {
			continue
		}
		score := projectionScore(ctx, small, smallW, smallH, angle)
		if score > best {
			bestAngle, best = angle, score
		}
	}
	if math.Abs(bestAngle) < 0.4 || best <= baseline*1.015 {
		return 0
	}
	return bestAngle
}

func projectionScore(ctx context.Context, pixels []uint8, width, height int, angle float64) float64 {
	rad := angle * math.Pi / 180
	cosine, sine := math.Cos(rad), math.Sin(rad)
	cx, cy := float64(width-1)/2, float64(height-1)/2
	rows := make([]float64, height)
	for y := 0; y < height; y++ {
		if y&63 == 0 && ctx.Err() != nil {
			return 0
		}
		for x := 0; x < width; x++ {
			if pixels[y*width+x] >= 170 {
				continue
			}
			dx, dy := float64(x)-cx, float64(y)-cy
			rotatedY := int(math.Round(sine*dx + cosine*dy + cy))
			if rotatedY >= 0 && rotatedY < height {
				rows[rotatedY]++
			}
		}
	}
	mean := 0.0
	for _, count := range rows {
		mean += count
	}
	mean /= float64(height)
	variance := 0.0
	for _, count := range rows {
		delta := count - mean
		variance += delta * delta
	}
	return variance / float64(height)
}

type pageRotation struct {
	active       bool
	cosine, sine float64
	cx, cy       float64
	bounds       image.Rectangle
}

func newPageRotation(width, height int, angle float64) pageRotation {
	sine, cosine := math.Sincos(angle * math.Pi / 180)
	return pageRotation{
		active: true, cosine: cosine, sine: sine,
		cx: float64(width-1) / 2, cy: float64(height-1) / 2,
		bounds: image.Rect(0, 0, width, height),
	}
}

func (r pageRotation) sourcePoint(x, y float64) (float64, float64) {
	dx, dy := x-r.cx, y-r.cy
	return r.cosine*dx + r.sine*dy + r.cx, -r.sine*dx + r.cosine*dy + r.cy
}

func (r pageRotation) sourceBounds(box image.Rectangle) image.Rectangle {
	x0, y0 := r.sourcePoint(float64(box.Min.X), float64(box.Min.Y))
	x1, y1 := r.sourcePoint(float64(box.Max.X), float64(box.Min.Y))
	x2, y2 := r.sourcePoint(float64(box.Min.X), float64(box.Max.Y))
	x3, y3 := r.sourcePoint(float64(box.Max.X), float64(box.Max.Y))
	return image.Rect(int(math.Floor(min(x0, x1, x2, x3))), int(math.Floor(min(y0, y1, y2, y3))),
		int(math.Ceil(max(x0, x1, x2, x3))), int(math.Ceil(max(y0, y1, y2, y3)))).Intersect(r.bounds)
}

func rotateGray(source *image.Gray, rotation pageRotation) *image.Gray {
	w, h := source.Rect.Dx(), source.Rect.Dy()
	output := image.NewGray(image.Rect(0, 0, w, h))
	for i := range output.Pix {
		output.Pix[i] = 255
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			sx, sy := rotation.sourcePoint(float64(x), float64(y))
			if sx < 0 || sy < 0 || sx >= float64(w-1) || sy >= float64(h-1) {
				continue
			}
			x0, y0 := int(sx), int(sy)
			fx, fy := sx-float64(x0), sy-float64(y0)
			at := func(px, py int) float64 { return float64(source.GrayAt(source.Rect.Min.X+px, source.Rect.Min.Y+py).Y) }
			top := at(x0, y0)*(1-fx) + at(x0+1, y0)*fx
			bottom := at(x0, y0+1)*(1-fx) + at(x0+1, y0+1)*fx
			output.Pix[y*output.Stride+x] = uint8(math.Round(top*(1-fy) + bottom*fy))
		}
	}
	return output
}

func enhanceGray(source *image.Gray) *image.Gray {
	w, h := source.Rect.Dx(), source.Rect.Dy()
	histogram := make([]int, 256)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			histogram[source.GrayAt(source.Rect.Min.X+x, source.Rect.Min.Y+y).Y]++
		}
	}
	count := w * h
	low, high := percentile(histogram, count/100), percentile(histogram, count-count/200)
	if high <= low {
		return source
	}
	stretched := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			value := int(source.GrayAt(source.Rect.Min.X+x, source.Rect.Min.Y+y).Y)
			value = (value - low) * 255 / (high - low)
			stretched.Pix[y*stretched.Stride+x] = uint8(max(0, min(255, value)))
		}
	}
	filtered := image.NewGray(stretched.Rect)
	window := make([]uint8, 9)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x == 0 || y == 0 || x == w-1 || y == h-1 {
				filtered.Pix[y*filtered.Stride+x] = stretched.Pix[y*stretched.Stride+x]
				continue
			}
			at := 0
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					window[at] = stretched.Pix[(y+dy)*stretched.Stride+x+dx]
					at++
				}
			}
			for i := 1; i < len(window); i++ {
				value, j := window[i], i
				for j > 0 && window[j-1] > value {
					window[j] = window[j-1]
					j--
				}
				window[j] = value
			}
			filtered.Pix[y*filtered.Stride+x] = window[4]
		}
	}
	return filtered
}

func percentile(histogram []int, target int) int {
	if target <= 0 {
		for i, count := range histogram {
			if count > 0 {
				return i
			}
		}
		return 0
	}
	total := 0
	for i, count := range histogram {
		total += count
		if total >= target {
			return i
		}
	}
	return len(histogram) - 1
}
