package ppocr

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	engine "new-router/pkg/ppocr/internal/ppocr"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func sampleImage(t *testing.T) []byte {
	t.Helper()
	return sampleImageAtSize(t, 35)
}

func sampleImageAtSize(t *testing.T, size float64) []byte {
	t.Helper()
	faceData, err := opentype.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	face, err := opentype.NewFace(faceData, &opentype.FaceOptions{Size: size, DPI: 72})
	if err != nil {
		t.Fatal(err)
	}
	defer face.Close()
	canvas := image.NewRGBA(image.Rect(0, 0, 512, 160))
	draw.Draw(canvas, canvas.Bounds(), image.White, image.Point{}, draw.Src)
	writer := font.Drawer{Dst: canvas, Src: image.Black, Face: face, Dot: fixed.P(28, 54)}
	writer.DrawString("PRIVATE NOTE")
	writer.Dot = fixed.P(28, 126)
	writer.DrawString("PUBLIC LINE")
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, canvas); err != nil {
		t.Fatal(err)
	}
	return encoded.Bytes()
}

func TestReadRealWeights(t *testing.T) {
	if os.Getenv("PPOCR_DIR") == "" {
		t.Skip("set PPOCR_DIR to the local PP-OCRv6 weights directory")
	}
	source := sampleImage(t)
	document, err := Read(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	lines := document.Lines()
	if len(lines) != 2 || !strings.Contains(lines[0], "PRIVATE") || !strings.Contains(lines[1], "PUBLIC") {
		t.Fatalf("unexpected screenshot lines %q", lines)
	}
	t.Logf("recognized %q", lines)
	if boundary, ok := document.lines[0].Gaps[7]; !ok || boundary < 166 || boundary > 206 {
		t.Fatalf("unexpected OCR space position %d", boundary)
	}
	lines[0] = "changed"
	if document.Lines()[0] == lines[0] {
		t.Fatal("caller changed OCR data")
	}
	original, err := decodeImage(source)
	if err != nil {
		t.Fatal(err)
	}
	clear(source)
	result, err := document.RedactContext(t.Context(), []int{0})
	if err != nil {
		t.Fatal(err)
	}
	masked, err := decodeImage(result)
	if err != nil {
		t.Fatal(err)
	}
	privateBox := document.lines[0].Box
	for row := range original.Rect.Dy() {
		for col := range original.Rect.Dx() {
			before := original.RGBAAt(col, row)
			after := masked.RGBAAt(col, row)
			if image.Pt(col, row).In(privateBox) {
				if after != (color.RGBA{A: 255}) {
					t.Fatalf("clear pixel left at %d,%d", col, row)
				}
			} else if before != after || row < 80 && before.R < 240 {
				t.Fatalf("unexpected pixel outside mask at %d,%d with box %v", col, row, privateBox)
			}
		}
	}
	second, err := Read(t.Context(), result)
	if err != nil {
		t.Fatal(err)
	}
	if got := second.Lines(); len(got) != 1 || !strings.Contains(got[0], "PUBLIC") {
		t.Fatalf("re-read after masking %q", got)
	}
}

func TestSmallMarkerReadback(test *testing.T) {
	if os.Getenv("PPOCR_DIR") == "" {
		test.Skip("set PPOCR_DIR to the local PP-OCRv6 weights directory")
	}
	const marker = "NRDCMKNU78Q4T98"
	document, err := Read(test.Context(), sampleImageAtSize(test, 20))
	if err != nil {
		test.Fatal(err)
	}
	if lines := document.Lines(); len(lines) != 2 || !strings.HasPrefix(lines[0], "PRIVATE ") {
		test.Fatalf("unexpected source lines %q", lines)
	}
	result, err := document.RedactSpans(test.Context(), []int{0}, map[int][]Span{0: {{End: 7, Marker: marker}}})
	if err != nil {
		test.Fatal(err)
	}
	second, err := Read(test.Context(), result)
	if err != nil {
		test.Fatal(err)
	}
	text := strings.Join(second.Lines(), " ")
	if strings.Contains(text, "PRIVATE") || !strings.Contains(text, marker) || !strings.Contains(text, "NOTE") || !strings.Contains(text, "PUBLIC") {
		test.Fatalf("small marker or surrounding text not preserved %q", text)
	}
}

func TestMarkerBoundariesAndFallback(test *testing.T) {
	line := engine.Line{Text: "🦊 fox public", Box: image.Rect(0, 0, 320, 40), Gaps: map[int]int{2: 60, 6: 180}}
	canvas := image.NewRGBA(line.Box)
	draw.Draw(canvas, line.Box, image.White, image.Point{}, draw.Src)
	spans := []Span{{Start: 3, End: 6, Marker: "REGISTERED"}}
	regions := locateSpans(canvas, line, spans)
	if len(regions) != 1 || regions[0].bounds != image.Rect(60, 0, 180, 40) || regions[0].marker != spans[0].Marker {
		test.Fatalf("wrong UTF-16 selection %v", regions)
	}
	draw.Draw(canvas, image.Rect(165, 0, 195, 40), image.Black, image.Point{}, draw.Src)
	for _, selection := range [][]Span{spans, nil, {{Start: 3, End: 4, Marker: "SHORT"}}, {{Start: 0, End: 100, Marker: "INVALID"}}} {
		regions := locateSpans(canvas, line, selection)
		if len(regions) != 1 || regions[0].bounds != line.Box {
			test.Fatalf("uncertain boundaries must cover the entire line: %v", regions)
		}
	}
	box := image.Rect(2, 2, 58, 17)
	doc := &Document{source: sampleImage(test), lines: []engine.Line{{Text: "fox", Box: box}}}
	data, err := doc.RedactSpans(test.Context(), []int{0}, map[int][]Span{0: {{End: 3, Marker: strings.Repeat("X", 64)}}})
	if err != nil {
		test.Fatal(err)
	}
	output, err := decodeImage(data)
	if err != nil {
		test.Fatal(err)
	}
	for row := box.Min.Y; row < box.Max.Y; row++ {
		for col := box.Min.X; col < box.Max.X; col++ {
			if output.RGBAAt(col, row) != (color.RGBA{A: 255}) {
				test.Fatal("an oversized marker must leave an opaque black box")
			}
		}
	}
}

func TestCompactMarkerBounds(test *testing.T) {
	const marker = "NRDCMKNU78Q4T98"
	for _, width := range []int{63, 64, 74, 112} {
		box := image.Rect(14, 11, 14+width, 35)
		canvas := image.NewRGBA(image.Rect(0, 0, 152, 46))
		draw.Draw(canvas, box, image.Black, image.Point{}, draw.Src)
		drawMarker(canvas, labelBox{bounds: box, marker: marker})
		visible := false
		for row := range canvas.Rect.Dy() {
			for col := range canvas.Rect.Dx() {
				pixel := canvas.RGBAAt(col, row)
				if !image.Pt(col, row).In(box) {
					if pixel != (color.RGBA{}) {
						test.Fatalf("marker outside %v at %d,%d", box, col, row)
					}
					continue
				}
				if pixel.A != 255 {
					test.Fatalf("non-opaque marker in %v", box)
				}
				visible = visible || pixel.R > 0
			}
		}
		if visible != (width >= 64) {
			test.Fatalf("unexpected marker visibility for %v", box)
		}
	}
}

func TestMarkerOpaqueOverAnyBackground(test *testing.T) {
	box := image.Rect(24, 25, 187, 74)
	var reference []byte
	for _, background := range []color.RGBA{{R: 255, A: 255}, {G: 255, B: 255, A: 255}} {
		canvas := image.NewRGBA(image.Rect(0, 0, 256, 96))
		draw.Draw(canvas, canvas.Bounds(), image.White, image.Point{}, draw.Src)
		draw.Draw(canvas, box, image.NewUniform(background), image.Point{}, draw.Src)
		var source bytes.Buffer
		if err := png.Encode(&source, canvas); err != nil {
			test.Fatal(err)
		}
		doc := &Document{source: source.Bytes(), lines: []engine.Line{{Text: "PRIVATE", Box: box}}}
		result, err := doc.RedactSpans(test.Context(), []int{0}, map[int][]Span{0: {{End: 7, Marker: "NRDCMKNU78Q4T98"}}})
		if err != nil {
			test.Fatal(err)
		}
		if reference != nil && !bytes.Equal(reference, result) {
			test.Fatal("marker pixels depend on the original content")
		}
		reference = result
	}
}

func TestReadBlankBanners(t *testing.T) {
	if os.Getenv("PPOCR_DIR") == "" {
		t.Skip("set PPOCR_DIR to the local PP-OCRv6 weights directory")
	}
	for _, size := range []image.Point{{X: 8, Y: 8}, {X: 8, Y: maxSide}, {X: maxSide, Y: 8}} {
		var buffer bytes.Buffer
		if err := png.Encode(&buffer, image.NewRGBA(image.Rectangle{Max: size})); err != nil {
			t.Fatal(err)
		}
		result, err := Read(t.Context(), buffer.Bytes())
		if err != nil || len(result.Lines()) != 0 {
			t.Fatalf("blank banner %v should contain no text, got %v", size, err)
		}
	}
}

func injectChunk(data []byte, kind string, value []byte) []byte {
	chunk := binary.BigEndian.AppendUint32(nil, uint32(len(value)))
	chunk = append(chunk, kind...)
	chunk = append(chunk, value...)
	chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(chunk[4:]))
	return slices.Concat(data[:33], chunk, data[33:])
}

func TestRedactOpaqueAndWithoutMetadata(t *testing.T) {
	data := injectChunk(sampleImage(t), "tEXt", []byte("description\x00source-metadata"))
	document := &Document{source: data, lines: []engine.Line{{Text: "first", Box: image.Rect(15, 10, 355, 70)}}}
	for _, indices := range [][]int{{-1}, {1}, {0, 1}} {
		if _, err := document.Redact(indices); err == nil {
			t.Fatalf("invalid indices accepted %v", indices)
		}
	}
	result, err := document.Redact([]int{0})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(result, []byte("source-metadata")) {
		t.Fatal("PNG retained source metadata")
	}
	img, err := png.Decode(bytes.NewReader(result))
	if err != nil || img.At(16, 15) != (color.RGBA{A: 255}) {
		t.Fatal("expected an opaque block", err)
	}
}

func TestReadImageBoundsAndCancellation(t *testing.T) {
	data := sampleImage(t)
	oversize := bytes.Clone(data)
	binary.BigEndian.PutUint32(oversize[16:], uint32(maxSide))
	binary.BigEndian.PutUint32(oversize[20:], uint32(maxSide))
	binary.BigEndian.PutUint32(oversize[29:], crc32.ChecksumIEEE(oversize[12:29]))
	animated := injectChunk(data, "acTL", []byte{0, 0, 0, 2, 0, 0, 0, 1})
	for _, invalid := range [][]byte{nil, []byte("unsupported!"), make([]byte, MaxImageBytes+1), oversize, data[:len(data)-10], animated, []byte("GIF89a0123456789"), []byte("RIFF\x0c\x00\x00\x00WEBPANIM\x00\x00\x00\x00")} {
		if _, err := Read(t.Context(), invalid); !errors.Is(err, errInvalidImage) {
			t.Fatalf("expected invalid image, got %v", err)
		}
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 64, 16)), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := decodeImage(encoded.Bytes()); err != nil {
		t.Fatal(err)
	}
	imageSlot <- struct{}{}
	defer func() { <-imageSlot }()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if _, err := Read(ctx, data); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("image queue did not honor deadline %v", err)
	}
	if _, err := (&Document{}).RedactContext(ctx, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("encoder did not honor deadline %v", err)
	}
}

func TestReaderRefusesInvalidWeights(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "not-installed")
	t.Setenv("PPOCR_DIR", path)
	if _, err := Read(t.Context(), sampleImage(t)); !errors.Is(err, ErrNotInstalled) {
		t.Fatalf("expected absent weights error, got %v", err)
	}
	t.Setenv("PPOCR_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, "det.onnx"), make([]byte, modelAssets[0].size), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(t.Context(), sampleImage(t)); err == nil || !strings.Contains(err.Error(), "integrity") {
		t.Fatalf("invalid weights were not rejected before loading %v", err)
	}
}

func TestOutputLimit(t *testing.T) {
	output := imageBuffer{ctx: t.Context()}
	if _, err := output.Write(make([]byte, MaxImageBytes+1)); !errors.Is(err, errInvalidImage) || output.buffer.Len() != 0 {
		t.Fatal("oversized encoded image was retained")
	}
}
