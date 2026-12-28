// Package artwork turns downloaded and uploaded pictures into cover files.
package artwork

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	ContentType = "image/jpeg"
	maxSide     = 800
	maxPixels   = 60_000_000
)

var ErrNotImage = errors.New("not a JPEG, PNG, GIF, or WebP picture")

// Normalize decodes a picture and returns it as a JPEG that is small enough for
// a phone to keep one for every game.
func Normalize(data []byte) ([]byte, error) {
	src, err := decode(data)
	if err != nil {
		return nil, err
	}
	return encode(src, src.Bounds())
}

func decode(data []byte) (image.Image, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, ErrNotImage
	}
	if cfg.Width*cfg.Height > maxPixels {
		return nil, errors.New("picture is too large")
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrNotImage
	}
	return src, nil
}

// encode returns the crop of src as a JPEG on white.
func encode(src image.Image, crop image.Rectangle) ([]byte, error) {
	var out bytes.Buffer
	if err := jpeg.Encode(&out, shrink(src, crop, maxSide), &jpeg.Options{Quality: 88}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// shrink draws the crop on white, with neither side longer than side.
func shrink(src image.Image, crop image.Rectangle, side int) *image.RGBA {
	w, h := crop.Dx(), crop.Dy()
	if long := max(w, h); long > side {
		w, h = max(1, w*side/long), max(1, h*side/long)
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, crop, draw.Over, nil)
	return dst
}
