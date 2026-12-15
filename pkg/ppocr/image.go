package ppocr

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"

	"golang.org/x/image/webp"
)

const (
	MaxImageBytes = 8 << 20
	maxPixels     = 8 << 20
	maxSide       = 4096
)

var errInvalidImage = errors.New("PP-OCRv6 requires a valid, static PNG, JPEG or WebP image within size limits")

type imageBuffer struct {
	ctx    context.Context
	buffer bytes.Buffer
}

func (out *imageBuffer) Write(data []byte) (int, error) {
	if err := out.ctx.Err(); err != nil {
		return 0, err
	}
	if len(data) > MaxImageBytes-out.buffer.Len() {
		return 0, errInvalidImage
	}
	return out.buffer.Write(data)
}

func staticPNG(data []byte) bool {
	for chunks := data[8:]; len(chunks) >= 12; {
		size := binary.BigEndian.Uint32(chunks)
		if size > uint32(len(chunks)-12) {
			return false
		}
		switch string(chunks[4:8]) {
		case "acTL", "fcTL", "fdAT":
			return false
		case "IEND":
			return len(chunks) == 12
		}
		chunks = chunks[12+size:]
	}
	return false
}

func staticWebP(data []byte) bool {
	if binary.LittleEndian.Uint32(data[4:]) != uint32(len(data)-8) {
		return false
	}
	frames := 0
	for chunks := data[12:]; len(chunks) > 0; {
		if len(chunks) < 8 {
			return false
		}
		size := binary.LittleEndian.Uint32(chunks[4:])
		if size > uint32(len(chunks)-8) || size+size%2 > uint32(len(chunks)-8) {
			return false
		}
		switch string(chunks[:4]) {
		case "ANIM", "ANMF":
			return false
		case "VP8X":
			if size != 10 || chunks[8]&2 != 0 {
				return false
			}
		case "VP8 ", "VP8L":
			frames++
		}
		chunks = chunks[8+size+size%2:]
	}
	return frames == 1
}

func decodeImage(data []byte) (*image.RGBA, error) {
	if len(data) < 12 || len(data) > MaxImageBytes {
		return nil, errInvalidImage
	}
	var config func(io.Reader) (image.Config, error)
	var decode func(io.Reader) (image.Image, error)
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) && staticPNG(data):
		config, decode = png.DecodeConfig, png.Decode
	case bytes.HasPrefix(data, []byte("\xff\xd8\xff")):
		config, decode = jpeg.DecodeConfig, jpeg.Decode
	case string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP" && staticWebP(data):
		config, decode = webp.DecodeConfig, webp.Decode
	default:
		return nil, errInvalidImage
	}
	size, err := config(bytes.NewReader(data))
	if err != nil || min(size.Width, size.Height) < 8 || max(size.Width, size.Height) > maxSide || size.Width*size.Height > maxPixels {
		return nil, errInvalidImage
	}
	source, err := decode(bytes.NewReader(data))
	if err != nil || source.Bounds().Size() != image.Pt(size.Width, size.Height) {
		return nil, errInvalidImage
	}
	canvas := image.NewRGBA(source.Bounds())
	draw.Draw(canvas, canvas.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(canvas, canvas.Bounds(), source, source.Bounds().Min, draw.Over)
	return canvas, nil
}
