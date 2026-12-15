// Package ppocr reads the text in an image with PaddleOCR's PP-OCR
// models, run here by a small ONNX interpreter of its own (onnx.go,
// ops.go) so it needs no library on the system: on Linux, in Docker and
// on Windows alike. A detection model (DB) finds each line's box, and a
// recognition model (CTC) reads the line in it.
package ppocr

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
)

// Reader reads text with a detection and a recognition model. It is safe
// to use from several goroutines.
type Reader struct {
	det, rec *net
	chars    []string // the recognition model's classes, 0 CTC's blank
}

// New is a Reader of the detection and recognition models' ONNX files,
// the recognition model's characters read from its inference.yml.
func New(det, rec, recYAML []byte) (*Reader, error) {
	chars, err := dictOf(recYAML)
	if err != nil {
		return nil, err
	}
	d, err := newNet(det)
	if err != nil {
		return nil, fmt.Errorf("detection model: %w", err)
	}
	r, err := newNet(rec)
	if err != nil {
		return nil, fmt.Errorf("recognition model: %w", err)
	}
	return &Reader{det: d, rec: r, chars: chars}, nil
}

// dictOf is the classes of a recognition model's inference.yml: CTC's
// blank, the characters under PostProcess's character_dict, then a space.
func dictOf(yml []byte) ([]string, error) {
	lines := strings.Split(string(yml), "\n")
	i := slices.Index(lines, "  character_dict:")
	if i < 0 {
		return nil, errors.New("recognition model: no character_dict in inference.yml")
	}
	out := []string{""}
	for _, l := range lines[i+1:] {
		s, ok := strings.CutPrefix(strings.TrimSuffix(l, "\r"), "  - ")
		if !ok {
			break
		}
		if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
			s = strings.ReplaceAll(s[1:len(s)-1], "''", "'")
		}
		out = append(out, s)
	}
	if len(out) < 2 {
		return nil, errors.New("recognition model: empty character_dict")
	}
	return append(out, " "), nil
}

const MaxSide = 1536

// Detection's thresholds, PaddleOCR's own: a pixel is text over thresh,
// a region is a line when its pixels average over boxThresh, and it is
// grown by unclip times its area over its perimeter (DB shrank it so).
const (
	thresh    = 0.2
	boxThresh = 0.45
	unclip    = 1.4
)

// recH is the height a line is read at; recMinW the least width (the
// rest padded), as PaddleOCR reads one.
const (
	recH      = 48
	recMinW   = 320
	recMaxW   = 4096
	recBudget = 1 << 17
	maxLines  = 256
)

// ErrTooMuchText is an image whose lines would take more than recBudget
// to read.
var ErrTooMuchText = errors.New("the image has more text than is read")

type Line struct {
	Text string
	Box  image.Rectangle
	Gaps map[int]int
}

// recWidth is the width box is read at.
func recWidth(box image.Rectangle) int {
	return max(1, int(math.Ceil(recH*float64(box.Dx())/float64(box.Dy()))))
}

func (reader *Reader) Read(ctx context.Context, img *image.RGBA) ([]Line, error) {
	boxes, err := reader.find(ctx, img)
	if err != nil {
		return nil, err
	}
	budget := recBudget
	for _, box := range boxes {
		width := max(recMinW, recWidth(box))
		budget -= width
		if width > recMaxW || budget < 0 {
			return nil, ErrTooMuchText
		}
	}
	lines := make([]Line, 0, len(boxes))
	for _, box := range boxes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		line, err := reader.recognize(ctx, img, box)
		if err != nil {
			return nil, err
		}
		if line.Text != "" {
			lines = append(lines, line)
		}
	}
	if len(boxes) > 0 && len(lines) == 0 {
		return nil, errors.New("PP-OCRv6 could not read any detected text")
	}
	return lines, ctx.Err()
}

func (reader *Reader) recognize(ctx context.Context, img *image.RGBA, box image.Rectangle) (Line, error) {
	actual := recWidth(box)
	width := max(recMinW, actual)
	input := newTensor(1, 3, recH, width)
	scale := [3]float32{0.5, 0.5, 0.5}
	resample(img, box, actual, recH, width, input.F, scale, scale)
	output, err := reader.rec.run(ctx, input)
	if err != nil {
		return Line{}, err
	}
	classes := len(reader.chars)
	if len(output.Shape) != 3 || output.Shape[2] != classes || len(output.F) != classes*output.Shape[1] {
		return Line{}, errors.New("PP-OCRv6 returned an unexpected character table")
	}
	var text strings.Builder
	var gaps map[int]int
	units := 0
	previous := 0
	for offset := 0; offset < len(output.F); offset += classes {
		row := output.F[offset : offset+classes]
		best := 0
		for index, score := range row {
			if score > row[best] {
				best = index
			}
		}
		if best != 0 && best != previous {
			for _, letter := range reader.chars[best] {
				if unicode.IsSpace(letter) {
					if units == 0 {
						continue
					}
					if gaps == nil {
						gaps = make(map[int]int)
					}
					column := (float64(offset/classes) + 0.5) * float64(width) / float64(output.Shape[1])
					gaps[units] = box.Min.X + int(column*float64(box.Dx())/float64(actual))
				}
				text.WriteRune(letter)
				units += utf16.RuneLen(letter)
			}
		}
		previous = best
	}
	return Line{Text: strings.TrimSpace(text.String()), Box: box, Gaps: gaps}, nil
}

// find is the boxes of img's lines, in img's pixels, sorted top to
// bottom and then left to right.
func (r *Reader) find(ctx context.Context, img *image.RGBA) ([]image.Rectangle, error) {
	b := img.Rect
	w, h := b.Dx(), b.Dy()
	if w < 4 || h < 4 {
		return nil, nil
	}
	s := min(1, float64(MaxSide)/float64(max(w, h)))
	rw := max(32, int(math.Round(float64(w)*s/32))*32)
	rh := max(32, int(math.Round(float64(h)*s/32))*32)
	x := newTensor(1, 3, rh, rw)
	// ImageNet's mean and deviation, in B, G, R order as PaddleOCR's
	// images are
	resample(img, b, rw, rh, rw, x.F, [3]float32{0.485, 0.456, 0.406}, [3]float32{0.229, 0.224, 0.225})
	p, err := r.det.run(ctx, x)
	if err != nil {
		return nil, err
	}
	if len(p.F) != rw*rh {
		return nil, fmt.Errorf("detection model gave %v for %dx%d", p.Shape, rw, rh)
	}
	sx, sy := float64(w)/float64(rw), float64(h)/float64(rh)
	var out []image.Rectangle
	for _, c := range regions(p.F, rw, rh) {
		bw, bh := c.x1-c.x0+1, c.y1-c.y0+1
		if min(bw, bh) < 3 || c.sum/float64(c.n) < boxThresh {
			continue
		}
		d := float64(bw*bh) * unclip / float64(2*(bw+bh))
		x0, y0 := float64(c.x0)-d, float64(c.y0)-d
		x1, y1 := float64(c.x1+1)+d, float64(c.y1+1)+d
		if min(x1-x0, y1-y0) < 5 {
			continue
		}
		box := image.Rect(int(math.Floor(x0*sx)), int(math.Floor(y0*sy)), int(math.Ceil(x1*sx)), int(math.Ceil(y1*sy))).Add(b.Min).Intersect(b)
		if box.Dx() >= 2 && box.Dy() >= 2 {
			if len(out) == maxLines {
				return nil, ErrTooMuchText
			}
			out = append(out, box)
		}
	}
	slices.SortFunc(out, func(a, b image.Rectangle) int {
		if a.Min.Y != b.Min.Y {
			return a.Min.Y - b.Min.Y
		}
		return a.Min.X - b.Min.X
	})
	return out, nil
}

// region is a connected run of text pixels: its bounds, how many and
// their probabilities' sum.
type region struct {
	x0, y0, x1, y1, n int
	sum               float64
}

// regions are the 4-connected regions of p (w×h) over thresh.
func regions(p []float32, w, h int) []region {
	seen := make([]bool, len(p))
	var out []region
	var stack []int
	for i, v := range p {
		if v <= thresh || seen[i] {
			continue
		}
		c := region{x0: i % w, y0: i / w, x1: i % w, y1: i / w}
		seen[i] = true
		stack = append(stack[:0], i)
		for len(stack) > 0 {
			j := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			x, y := j%w, j/w
			c.n++
			c.sum += float64(p[j])
			c.x0, c.x1 = min(c.x0, x), max(c.x1, x)
			c.y0, c.y1 = min(c.y0, y), max(c.y1, y)
			for _, k := range [4]int{j - 1, j + 1, j - w, j + w} {
				switch {
				case k == j-1 && x == 0, k == j+1 && x == w-1, k < 0, k >= len(p):
					continue
				}
				if !seen[k] && p[k] > thresh {
					seen[k] = true
					stack = append(stack, k)
				}
			}
		}
		out = append(out, c)
	}
	return out
}

// resample scales src's pixels in img to w×h by bilinear filtering (as
// OpenCV's resize does, from pixel centres) into dst, a 3×h×stride
// planar image in B, G, R order, each value (v/255 - mean)/std. Columns
// from w to stride are left as they are (0: the padding).
func resample(img *image.RGBA, src image.Rectangle, w, h, stride int, dst []float32, mean, std [3]float32) {
	sw, sh := src.Dx(), src.Dy()
	type tap struct {
		i0, i1 int
		f      float32
	}
	taps := func(n, sn int) []tap {
		out := make([]tap, n)
		scale := float64(sn) / float64(n)
		for d := range out {
			s := (float64(d)+0.5)*scale - 0.5
			i := int(math.Floor(s))
			f := float32(s - float64(i))
			switch {
			case i < 0:
				i, f = 0, 0
			case i >= sn-1:
				i, f = sn-1, 0
			}
			out[d] = tap{i, min(i+1, sn-1), f}
		}
		return out
	}
	xs, ys := taps(w, sw), taps(h, sh)
	var k, o [3]float32
	for c := range 3 {
		k[c] = 1 / (255 * std[c])
		o[c] = -mean[c] / std[c]
	}
	plane := h * stride
	parallel(h, w*24, func(lo, hi int) {
		for y := lo; y < hi; y++ {
			ty := ys[y]
			r0 := img.Pix[(src.Min.Y-img.Rect.Min.Y+ty.i0)*img.Stride+(src.Min.X-img.Rect.Min.X)*4:]
			r1 := img.Pix[(src.Min.Y-img.Rect.Min.Y+ty.i1)*img.Stride+(src.Min.X-img.Rect.Min.X)*4:]
			for x, tx := range xs {
				a, b := tx.i0*4, tx.i1*4
				for c := range 3 {
					ch := 2 - c // B is RGBA's third byte
					top := float32(r0[a+ch]) + (float32(r0[b+ch])-float32(r0[a+ch]))*tx.f
					bot := float32(r1[a+ch]) + (float32(r1[b+ch])-float32(r1[a+ch]))*tx.f
					dst[c*plane+y*stride+x] = (top+(bot-top)*ty.f)*k[c] + o[c]
				}
			}
		}
	})
}
