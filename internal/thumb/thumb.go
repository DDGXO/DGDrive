package thumb

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
)

var (
	ErrTooLarge    = errors.New("image too large")
	ErrUnsupported = errors.New("unsupported image type")
	ErrBusy        = errors.New("thumbnail renderer busy")
)

const (
	MaxInputBytes = 32 << 20
	MaxPixels     = 40_000_000
	MaxDimension  = 12000
)

var sem = make(chan struct{}, 4)

func Render(w io.Writer, r io.Reader, maxDim int) error {
	if maxDim <= 0 {
		return ErrUnsupported
	}
	if maxDim > 1024 {
		maxDim = 1024
	}
	select {
	case sem <- struct{}{}:
		defer func() { <-sem }()
	default:
		return ErrBusy
	}
	raw, err := io.ReadAll(io.LimitReader(r, MaxInputBytes+1))
	if err != nil {
		return err
	}
	if len(raw) > MaxInputBytes {
		return ErrTooLarge
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return ErrUnsupported
	}
	if format != "jpeg" && format != "png" && format != "gif" {
		return ErrUnsupported
	}
	if cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > MaxDimension || cfg.Height > MaxDimension ||
		int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return ErrTooLarge
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return ErrUnsupported
	}
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return ErrUnsupported
	}
	scale := 1.0
	if sw > maxDim || sh > maxDim {
		sx := float64(maxDim) / float64(sw)
		sy := float64(maxDim) / float64(sh)
		if sx < sy {
			scale = sx
		} else {
			scale = sy
		}
	}
	dw := max(1, int(float64(sw)*scale))
	dh := max(1, int(float64(sh)*scale))
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{color.White}, image.Point{}, draw.Src)

	for y := 0; y < dh; y++ {
		fy := (float64(y)+0.5)/scale - 0.5
		y0 := clamp(int(fy), 0, sh-1)
		y1 := clamp(y0+1, 0, sh-1)
		ty := fy - float64(int(fy))
		if fy < 0 {
			ty = 0
		}
		for x := 0; x < dw; x++ {
			fx := (float64(x)+0.5)/scale - 0.5
			x0 := clamp(int(fx), 0, sw-1)
			x1 := clamp(x0+1, 0, sw-1)
			tx := fx - float64(int(fx))
			if fx < 0 {
				tx = 0
			}
			c := bilerp(src, b.Min.X+x0, b.Min.Y+y0, b.Min.X+x1, b.Min.Y+y1, tx, ty)
			dst.Set(x, y, c)
		}
	}
	return jpeg.Encode(w, dst, &jpeg.Options{Quality: 82})
}

func bilerp(src image.Image, x0, y0, x1, y1 int, tx, ty float64) color.Color {
	r00, g00, b00, _ := src.At(x0, y0).RGBA()
	r10, g10, b10, _ := src.At(x1, y0).RGBA()
	r01, g01, b01, _ := src.At(x0, y1).RGBA()
	r11, g11, b11, _ := src.At(x1, y1).RGBA()
	mix := func(a, b, c, d uint32) uint8 {
		top := float64(a)*(1-tx) + float64(b)*tx
		bot := float64(c)*(1-tx) + float64(d)*tx
		return uint8((top*(1-ty) + bot*ty) / 257)
	}
	return color.RGBA{mix(r00, r10, r01, r11), mix(g00, g10, g01, g11), mix(b00, b10, b01, b11), 255}
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
