package qr

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"math/rand/v2"
	"strings"
	"testing"

	"golang.org/x/image/draw"
	"golang.org/x/image/math/f64"
)

const uri = "otpauth://totp/GitHub:me%40example.com?secret=JBSWY3DPEHPK3PXP&issuer=GitHub"

func code(t testing.TB, text string, scale int) image.Image {
	t.Helper()
	b, err := Encode(text, scale)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func expect(t *testing.T, name string, img image.Image, want ...string) {
	t.Helper()
	got := Decode(img)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s: got %q want %q", name, got, want)
	}
}

// desktop paints a noisy fake screen with codes placed on it.
func desktop(w, h int, dark bool, place map[image.Point]image.Image) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	bg := color.RGBA{250, 250, 250, 255}
	if dark {
		bg = color.RGBA{25, 25, 25, 255}
	}
	draw.Draw(img, img.Rect, image.NewUniform(bg), image.Point{}, draw.Src)
	r := rand.New(rand.NewPCG(1, 2))
	for range 1500 { // text-like clutter
		x, y := r.IntN(w), r.IntN(h)
		c := color.RGBA{uint8(r.IntN(256)), uint8(r.IntN(256)), uint8(r.IntN(256)), 255}
		draw.Draw(img, image.Rect(x, y, x+2+r.IntN(40), y+1+r.IntN(8)), image.NewUniform(c), image.Point{}, draw.Src)
	}
	for p, q := range place {
		draw.Draw(img, q.Bounds().Add(p), q, image.Point{}, draw.Src)
	}
	return img
}

func TestRoundTrip(t *testing.T) {
	for _, s := range []int{1, 2, 3, 8, 20} {
		expect(t, "plain", code(t, uri, s), uri)
	}
	unicode := "otpauth://totp/Ünï?secret=AAAA"
	expect(t, "unicode", code(t, unicode, 6), unicode)
}

func TestScreens(t *testing.T) {
	second := strings.Replace(uri, "GitHub", "Gitlab", 2)
	expect(t, "1080p", desktop(1920, 1080, false, map[image.Point]image.Image{{900, 400}: code(t, uri, 5)}), uri)
	expect(t, "small code on 4K", desktop(3840, 2160, false, map[image.Point]image.Image{{3000, 1500}: code(t, uri, 3)}), uri)
	expect(t, "dark mode", desktop(2560, 1440, true, map[image.Point]image.Image{{300, 900}: code(t, uri, 4)}), uri)
	expect(t, "two codes", desktop(1920, 1080, false, map[image.Point]image.Image{{100, 100}: code(t, uri, 6), {1200, 500}: code(t, second, 6)}), uri, second)
	expect(t, "nothing", desktop(1920, 1080, false, nil))
}

func TestInvertedAndTransparent(t *testing.T) {
	src := code(t, uri, 6)
	inv := image.NewRGBA(src.Bounds())
	clear := image.NewNRGBA(src.Bounds())
	for y := range src.Bounds().Dy() {
		for x := range src.Bounds().Dx() {
			r, _, _, _ := src.At(x, y).RGBA()
			inv.Set(x, y, color.Gray{255 - uint8(r>>8)})
			if r == 0 {
				clear.Set(x, y, color.Black)
			}
		}
	}
	expect(t, "inverted", inv, uri)
	expect(t, "transparent background", clear, uri)
}

// Roughly what a webcam pointed at a phone produces.
func TestPhotographed(t *testing.T) {
	long := "otpauth-migration://offline?data=" + strings.Repeat("CjEKCkhlbGxvId6tvu8SGEV4YW1w", 12)
	for name, text := range map[string]string{"single": uri, "dense export": long} {
		src := code(t, text, 8)
		canvas := desktop(1280, 960, true, nil).(*image.RGBA)
		s, a := 760/float64(src.Bounds().Dx()), 6*math.Pi/180
		m := f64.Aff3{s * math.Cos(a), -s * math.Sin(a), 280, s * math.Sin(a), s * math.Cos(a), 70}
		draw.BiLinear.Transform(canvas, m, src, src.Bounds(), draw.Over, nil)
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, canvas, &jpeg.Options{Quality: 80}); err != nil {
			t.Fatal(err)
		}
		got, err := DecodeFrame(buf.Bytes())
		if err != nil || len(got) != 1 || got[0] != text {
			t.Errorf("%s: got %.60q, %v", name, got, err)
		}
	}
}

func TestRejectsBadInput(t *testing.T) {
	for _, b := range [][]byte{nil, []byte("hello"), []byte("\x89PNG\r\n\x1a\n")} {
		if _, err := DecodeImage(b); err != ErrImage {
			t.Errorf("%q: got %v", b, err)
		}
	}
	// A tiny file claiming to be 60000×60000.
	var buf bytes.Buffer
	_ = png.Encode(&buf, image.NewGray(image.Rect(0, 0, 1, 1)))
	bomb := buf.Bytes()
	copy(bomb[16:], []byte{0, 0, 0xea, 0x60, 0, 0, 0xea, 0x60})
	if _, err := DecodeImage(bomb); err == nil {
		t.Error("decompression bomb accepted")
	}
}

func BenchmarkFrame(b *testing.B) {
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, desktop(1280, 960, true, nil), nil)
	for b.Loop() {
		_, _ = DecodeFrame(buf.Bytes())
	}
}

func BenchmarkEmpty4K(b *testing.B) {
	img := desktop(3840, 2160, false, nil)
	for b.Loop() {
		Decode(img)
	}
}
