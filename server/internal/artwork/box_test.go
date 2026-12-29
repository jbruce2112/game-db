package artwork

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"testing"
)

var (
	paper = color.RGBA{255, 255, 255, 255}
	sky   = color.RGBA{0, 80, 180, 255}
	mud   = color.RGBA{120, 90, 40, 255}
	hits  = color.RGBA{200, 20, 30, 255}
	ink   = color.RGBA{20, 20, 20, 255}
)

type patch struct {
	x0, y0, x1, y1 int
	c              color.RGBA
}

func picture(t *testing.T, w, h int, patches ...patch) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for _, p := range patches {
		draw.Draw(img, image.Rect(p.x0, p.y0, p.x1, p.y1), image.NewUniform(p.c), image.Point{}, draw.Src)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestCheckFront(t *testing.T) {
	const ps2, ps4, ps5 = "sony playstation 2", "sony playstation 4", "sony playstation 5"
	for _, tc := range []struct {
		name, platform        string
		data                  []byte
		fits, marked, reissue bool
		loose                 bool
		wantWidth, wantHeight int
	}{
		{"box", ps4, picture(t, 400, 500, patch{0, 0, 400, 500, mud}, patch{0, 0, 400, 50, sky}), true, true, false, false, 400, 500},
		{"red art under the strip", ps4, picture(t, 400, 500, patch{0, 0, 400, 500, hits}, patch{0, 0, 400, 55, sky}), true, true, false, false, 400, 500},
		{"poster", ps4, picture(t, 300, 400, patch{0, 0, 300, 400, mud}), false, false, false, false, 300, 400},
		{"whole cover", ps4, picture(t, 800, 480, patch{0, 0, 800, 480, mud}, patch{0, 0, 800, 48, sky}), false, true, false, false, 800, 480},
		{"white margins", ps4, picture(t, 700, 700, patch{0, 0, 700, 700, paper}, patch{150, 100, 550, 600, mud}, patch{150, 100, 550, 150, sky}), true, true, false, false, 400, 500},
		{"white strip in white margins", ps5, picture(t, 700, 700, patch{0, 0, 700, 700, paper}, patch{150, 155, 550, 600, mud}, patch{170, 115, 210, 140, ink}), true, true, false, false, 400, 500},
		{"budget line", ps2, picture(t, 350, 500, patch{0, 0, 350, 500, ink}, patch{0, 0, 350, 45, hits}), true, true, true, false, 350, 500},
		{"Sega Classic", "sega genesis", picture(t, 700, 1000, patch{0, 0, 700, 1000, ink}, patch{0, 0, 130, 1000, hits}, patch{0, 910, 700, 1000, hits}, patch{200, 60, 640, 100, paper}), true, true, true, false, 560, 800},
		{"standard", ps2, picture(t, 350, 500, patch{0, 0, 350, 500, mud}, patch{0, 0, 350, 45, ink}), true, true, false, false, 350, 500},
		{"unknown platform", "", picture(t, 300, 400, patch{0, 0, 300, 400, mud}), true, true, false, false, 300, 400},
		{"angled", ps4, picture(t, 400, 500, patch{0, 0, 400, 500, paper}, patch{0, 0, 400, 440, mud}, patch{100, 440, 300, 500, mud}), true, false, false, true, 400, 500},
	} {
		f, err := CheckFront(tc.data, tc.platform)
		if err != nil {
			t.Fatal(tc.name, err)
		}
		if f.Fits != tc.fits || f.Marked != tc.marked || f.Reissue != tc.reissue || f.Loose != tc.loose {
			t.Errorf("%s: fits %v marked %v reissue %v loose %v", tc.name, f.Fits, f.Marked, f.Reissue, f.Loose)
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(f.JPEG))
		if err != nil {
			t.Fatal(tc.name, err)
		}
		if abs(cfg.Width-tc.wantWidth) > 6 || abs(cfg.Height-tc.wantHeight) > 6 {
			t.Errorf("%s: %dx%d, want %dx%d", tc.name, cfg.Width, cfg.Height, tc.wantWidth, tc.wantHeight)
		}
	}
	if _, err := CheckFront([]byte("no"), ps4); err != ErrNotImage {
		t.Errorf("got %v", err)
	}
}

func abs(n int) int { return max(n, -n) }
