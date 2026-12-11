package ocr

import (
	"context"
	"image"
	"strings"
	"testing"
)

type positionedOCREngine struct{}

func (positionedOCREngine) Recognize(context.Context, []byte, int, int, int) (string, error) {
	return strings.Repeat("5\t1\t1\t1\t1\t1\t520\t98\t40\t12\t99\ttext\n", 4), nil
}

func (positionedOCREngine) Close() {}

func TestRecognizeBestMapsDeskewedBoundsToSource(t *testing.T) {
	gray := image.NewGray(image.Rect(0, 0, 640, 480))
	for i := range gray.Pix {
		gray.Pix[i] = 255
	}
	for row := 100; row < 400; row += 35 {
		for x := 64; x < 576; x++ {
			y := row + (x-320)/25
			for i := 0; i < 5; i++ {
				gray.Pix[(y+i)*gray.Stride+x] = 0
			}
		}
	}
	result, err := RecognizeBest(t.Context(), positionedOCREngine{}, gray, 200)
	if err != nil {
		t.Fatal(err)
	}
	box := result.SourceBounds(image.Rect(520, 98, 560, 110))
	// The original first line at x=540 lies at y=108–112.
	if !image.Pt(540, 110).In(box) || box.Min.Y < 104 || !box.In(gray.Bounds()) {
		t.Fatalf("deskewed word mapped to %v", box)
	}
}
