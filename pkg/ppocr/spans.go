package ppocr

import (
	"context"
	"errors"
	"image"
	"image/draw"
	"strings"
	"sync"
	"unicode/utf16"

	engine "new-router/pkg/ppocr/internal/ppocr"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

type Span struct {
	Start  int
	End    int
	Marker string
}

type labelBox struct {
	bounds image.Rectangle
	marker string
}

func (doc *Document) RedactSpans(ctx context.Context, lines []int, spans map[int][]Span) ([]byte, error) {
	if len(spans) == 0 {
		return doc.RedactContext(ctx, lines)
	}
	if len(lines) > len(doc.lines) {
		return nil, errors.New("too many OCR selections")
	}
	for _, index := range lines {
		if index < 0 || index >= len(doc.lines) {
			return nil, errors.New("invalid OCR line")
		}
	}
	return doc.paint(ctx, func(img *image.RGBA) {
		for _, index := range lines {
			for _, label := range locateSpans(img, doc.lines[index], spans[index]) {
				draw.Draw(img, label.bounds, image.Black, image.Point{}, draw.Src)
				drawMarker(img, label)
			}
		}
	})
}

func gapBoundary(img *image.RGBA, line engine.Line, offset int) (int, bool) {
	center, found := line.Gaps[offset]
	if !found || center <= line.Box.Min.X || center >= line.Box.Max.X {
		return 0, false
	}
	radius := max(3, line.Box.Dy()/4)
	run, longest, boundary := 0, 0, 0
	for col := max(line.Box.Min.X, center-radius); col <= min(line.Box.Max.X-1, center+radius); col++ {
		run++
		for row := line.Box.Min.Y; row < line.Box.Max.Y; row++ {
			pixel := img.RGBAAt(col, row)
			if min(pixel.R, pixel.G, pixel.B) < 240 {
				run = 0
				break
			}
		}
		if run > longest {
			longest, boundary = run, col-run/2
		}
	}
	return boundary, longest >= max(3, line.Box.Dy()/8)
}

func locateSpans(img *image.RGBA, line engine.Line, spans []Span) []labelBox {
	black := []labelBox{{bounds: line.Box}}
	if len(spans) == 0 {
		return black
	}
	units := 0
	for _, letter := range line.Text {
		units += utf16.RuneLen(letter)
	}
	markers := make([]string, 0, len(spans))
	labels := make([]labelBox, 0, len(spans))
	previous := 0
	for _, span := range spans {
		if span.Start < previous || span.End <= span.Start || span.End > units || span.Marker == "" || len(span.Marker) > 120 {
			return black
		}
		previous = span.End
		markers = append(markers, span.Marker)
		bounds := line.Box
		if span.Start != 0 {
			left, ok := gapBoundary(img, line, span.Start-1)
			if !ok {
				continue
			}
			bounds.Min.X = left
		}
		if span.End != units {
			right, ok := gapBoundary(img, line, span.End)
			if !ok {
				continue
			}
			bounds.Max.X = right
		}
		if bounds.Empty() || len(labels) > 0 && labels[len(labels)-1].bounds.Max.X > bounds.Min.X {
			continue
		}
		labels = append(labels, labelBox{bounds, span.Marker})
	}
	if len(labels) != len(spans) {
		return []labelBox{{line.Box, strings.Join(markers, " ")}}
	}
	return labels
}

var markerFont = sync.OnceValues(func() (*opentype.Font, error) {
	return opentype.Parse(gomonobold.TTF)
})

func drawMarker(img *image.RGBA, label labelBox) {
	if label.marker == "" {
		return
	}
	box := label.bounds.Inset(4)
	size := min(32, box.Dy(), box.Dx()*5/(3*len(label.marker)))
	if size < 13 {
		box = label.bounds.Inset(2)
		if box.Dx() < 4*len(label.marker) || box.Dy() < 8 {
			return
		}
		size = min(12, box.Dy())
	}
	data, err := markerFont()
	if err != nil {
		return
	}
	face, err := opentype.NewFace(data, &opentype.FaceOptions{Size: float64(size), DPI: 72})
	if err != nil {
		return
	}
	defer face.Close()
	bounds, advance := font.BoundString(face, label.marker)
	if (bounds.Max.Y - bounds.Min.Y).Ceil() > box.Dy() {
		return
	}
	width := advance.Ceil()
	if width > box.Dx() {
		strip := image.NewRGBA(image.Rect(0, 0, width, size))
		draw.Draw(strip, strip.Bounds(), image.Black, image.Point{}, draw.Src)
		writer := font.Drawer{Dst: strip, Src: image.White, Face: face, Dot: fixed.P(0, (size+face.Metrics().CapHeight.Ceil())/2)}
		writer.DrawString(label.marker)
		top := box.Min.Y + (box.Dy()-size)/2
		xdraw.BiLinear.Scale(img, image.Rect(box.Min.X, top, box.Max.X, top+size), strip, strip.Bounds(), draw.Src, nil)
		return
	}
	left := box.Min.X + (box.Dx()-width)/2
	baseline := box.Min.Y + (box.Dy()+face.Metrics().CapHeight.Ceil())/2
	writer := font.Drawer{Dst: img.SubImage(label.bounds).(*image.RGBA), Src: image.White, Face: face, Dot: fixed.P(left, baseline)}
	writer.DrawString(label.marker)
}
