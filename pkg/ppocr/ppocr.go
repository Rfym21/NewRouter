package ppocr

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"

	engine "new-router/pkg/ppocr/internal/ppocr"
)

var ErrNotInstalled = errors.New("PP-OCRv6 is not installed")

var modelAssets = [...]struct {
	name   string
	size   int64
	digest string
}{
	{"det.onnx", 9880512, "d73e0058b7a8086bbd57f3d10b8bcd4ff95363f67e06e2762b5e814fe9c9410e"},
	{"rec.onnx", 21159378, "5435fd747c9e0efe15a96d0b378d5bd157e9492ed8fd80edf08f30d02fa24634"},
	{"rec.yml", 150579, "ab078671bb49f06228eadccd34f1bb501e157f7a047095ffb943ba81512c77d1"},
}

var (
	imageSlot = make(chan struct{}, 1)
	reader    *engine.Reader
	readerDir string
)

func loadReader(ctx context.Context, dir string) (*engine.Reader, error) {
	if reader != nil && readerDir == dir {
		return reader, nil
	}
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotInstalled
	} else if err != nil {
		return nil, err
	}
	var files [len(modelAssets)][]byte
	for index, asset := range modelAssets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		path := filepath.Join(dir, asset.name)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() != asset.size {
			return nil, fmt.Errorf("missing or invalid PP-OCRv6 asset %s", asset.name)
		}
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		data := make([]byte, asset.size)
		_, readErr := io.ReadFull(file, data)
		closeErr := file.Close()
		digest := sha256.Sum256(data)
		if readErr != nil || closeErr != nil || hex.EncodeToString(digest[:]) != asset.digest {
			return nil, fmt.Errorf("PP-OCRv6 asset failed integrity validation: %s", asset.name)
		}
		files[index] = data
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	loaded, err := engine.New(files[0], files[1], files[2])
	if err != nil {
		return nil, err
	}
	reader, readerDir = loaded, dir
	return loaded, nil
}

type Document struct {
	source []byte
	lines  []engine.Line
}

func acquire(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case imageSlot <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func Read(ctx context.Context, data []byte) (*Document, error) {
	if err := acquire(ctx); err != nil {
		return nil, err
	}
	defer func() { <-imageSlot }()
	img, err := decodeImage(data)
	if err != nil {
		return nil, err
	}
	dir := strings.TrimSpace(os.Getenv("PPOCR_DIR"))
	if dir == "" {
		dir = filepath.Join("data", "pp-ocr")
	}
	model, err := loadReader(ctx, dir)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	lines, err := model.Read(ctx, img)
	if err != nil {
		return nil, err
	}
	return &Document{source: bytes.Clone(data), lines: lines}, nil
}

func (doc *Document) Lines() []string {
	lines := make([]string, len(doc.lines))
	for index, line := range doc.lines {
		lines[index] = line.Text
	}
	return lines
}

func (doc *Document) Redact(lines []int) ([]byte, error) {
	return doc.RedactContext(context.Background(), lines)
}

func (doc *Document) RedactContext(ctx context.Context, lines []int) ([]byte, error) {
	if len(lines) > len(doc.lines) {
		return nil, errors.New("too many PP-OCRv6 line indices")
	}
	for _, index := range lines {
		if index < 0 || index >= len(doc.lines) {
			return nil, errors.New("invalid PP-OCRv6 line index")
		}
	}
	return doc.paint(ctx, func(img *image.RGBA) {
		for _, index := range lines {
			draw.Draw(img, doc.lines[index].Box, image.Black, image.Point{}, draw.Src)
		}
	})
}

func (doc *Document) paint(ctx context.Context, cover func(*image.RGBA)) ([]byte, error) {
	if err := acquire(ctx); err != nil {
		return nil, err
	}
	defer func() { <-imageSlot }()
	img, err := decodeImage(doc.source)
	if err != nil {
		return nil, err
	}
	cover(img)
	output := imageBuffer{ctx: ctx}
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&output, img); err != nil {
		return nil, err
	}
	return output.buffer.Bytes(), ctx.Err()
}
