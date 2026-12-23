// Package qr reads and writes QR codes entirely in memory.
package qr

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"slices"

	"github.com/makiuchi-d/gozxing"
	multiqr "github.com/makiuchi-d/gozxing/multi/qrcode"
	"github.com/makiuchi-d/gozxing/qrcode"
	"github.com/makiuchi-d/gozxing/qrcode/decoder"
	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	maxImageBytes  = 25 << 20
	maxImagePixels = 80_000_000
)

var (
	ErrImage = errors.New("that file isn't an image Latch can read")
	ErrLarge = errors.New("that image is too large")
)

// DecodeImage finds all QR codes in an encoded PNG, JPEG, GIF, BMP or WebP.
func DecodeImage(b []byte) ([]string, error) {
	img, err := load(b)
	if err != nil {
		return nil, err
	}
	return Decode(img), nil
}

// DecodeFrame is a single fast pass for video frames.
func DecodeFrame(b []byte) ([]string, error) {
	img, err := load(b)
	if err != nil {
		return nil, err
	}
	return scan(toGray(img)), nil
}

func load(b []byte) (image.Image, error) {
	if len(b) > maxImageBytes {
		return nil, ErrLarge
	}
	// Check dimensions before allocating pixels (decompression bombs).
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, ErrImage
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxImagePixels {
		return nil, ErrLarge
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, ErrImage
	}
	return img, nil
}

// DecodeLuma finds QR codes in one camera frame, given as 8-bit brightness
// values. Frames come many times a second, so this makes a single attempt.
func DecodeLuma(pix []byte, width, height, stride int) []string {
	if width <= 0 || height <= 0 || width > 8192 || height > 8192 || stride < width || len(pix) < stride*(height-1)+width {
		return nil
	}
	return scan(&image.Gray{Pix: pix, Stride: stride, Rect: image.Rect(0, 0, width, height)})
}

// Decode finds all QR codes in img, trying progressively harder.
func Decode(img image.Image) []string {
	gray := toGray(img)
	if found := scan(gray); len(found) > 0 {
		return found
	}
	b := gray.Bounds()
	longest := max(b.Dx(), b.Dy())
	// Small codes on large screens get lost among other content, so look at
	// overlapping tiles as well.
	if longest > 900 {
		var found []string
		const size, step = 800, 400
		for y := 0; y == 0 || y+size-step < b.Dy(); y += step {
			for x := 0; x == 0 || x+size-step < b.Dx(); x += step {
				tile := gray.SubImage(image.Rect(x, y, min(x+size, b.Dx()), min(y+size, b.Dy()))).(*image.Gray)
				found = append(found, scan(tile)...)
			}
		}
		if len(found) > 0 {
			slices.Sort(found)
			return slices.Compact(found)
		}
	}
	for _, f := range []float64{0.5, 2, 0.25} {
		w, h := int(float64(b.Dx())*f), int(float64(b.Dy())*f)
		if min(w, h) < 40 || max(w, h) > 5000 {
			continue
		}
		dst := image.NewGray(image.Rect(0, 0, w, h))
		draw.ApproxBiLinear.Scale(dst, dst.Rect, gray, b, draw.Src, nil)
		if found := scan(dst); len(found) > 0 {
			return found
		}
	}
	return nil
}

// toGray flattens img onto white, because transparent QR images are common.
func toGray(img image.Image) *image.Gray {
	b := img.Bounds()
	g := image.NewGray(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(g, g.Rect, image.White, image.Point{}, draw.Src)
	draw.Draw(g, g.Rect, img, b.Min, draw.Over)
	return g
}

func scan(g *image.Gray) (found []string) {
	// The decoder is a port of a Java library that relies on bounds checks;
	// a hostile image must not be able to take the app down.
	defer func() {
		if recover() != nil {
			found = nil
		}
	}()
	inverted := image.NewGray(g.Rect)
	for y := g.Rect.Min.Y; y < g.Rect.Max.Y; y++ {
		src := g.Pix[g.PixOffset(g.Rect.Min.X, y):][:g.Rect.Dx()]
		dst := inverted.Pix[inverted.PixOffset(g.Rect.Min.X, y):]
		for i, p := range src {
			dst[i] = 255 - p
		}
	}
	hints := map[gozxing.DecodeHintType]any{gozxing.DecodeHintType_TRY_HARDER: true}
	for _, img := range []*image.Gray{g, inverted} {
		src := gozxing.NewLuminanceSourceFromImage(img)
		for _, bin := range []gozxing.Binarizer{gozxing.NewHybridBinarizer(src), gozxing.NewGlobalHistgramBinarizer(src)} {
			bmp, err := gozxing.NewBinaryBitmap(bin)
			if err != nil {
				continue
			}
			if rs, err := multiqr.NewQRCodeMultiReader().DecodeMultiple(bmp, hints); err == nil {
				for _, r := range rs {
					found = append(found, r.GetText())
				}
			}
			if len(found) == 0 {
				if r, err := qrcode.NewQRCodeReader().Decode(bmp, hints); err == nil {
					found = append(found, r.GetText())
				}
			}
			if len(found) > 0 {
				slices.Sort(found)
				return slices.Compact(found)
			}
		}
	}
	return nil
}

// Encode renders text as a PNG QR code with the standard 4-module margin.
func Encode(text string, scale int) ([]byte, error) {
	hints := map[gozxing.EncodeHintType]any{
		gozxing.EncodeHintType_ERROR_CORRECTION: decoder.ErrorCorrectionLevel_M,
		gozxing.EncodeHintType_MARGIN:           4,
		gozxing.EncodeHintType_CHARACTER_SET:    "UTF-8",
	}
	m, err := qrcode.NewQRCodeWriter().Encode(text, gozxing.BarcodeFormat_QR_CODE, 0, 0, hints)
	if err != nil {
		return nil, err
	}
	img := image.NewPaletted(image.Rect(0, 0, m.GetWidth()*scale, m.GetHeight()*scale), color.Palette{color.White, color.Black})
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			if m.Get(x/scale, y/scale) {
				img.SetColorIndex(x, y, 1)
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
