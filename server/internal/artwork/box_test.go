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

// at fills fractions of a w by h picture, the way the checks describe areas.
func at(w, h int, x0, y0, x1, y1 float64, c color.RGBA) patch {
	return patch{int(x0 * float64(w)), int(y0 * float64(h)), int(x1 * float64(w)), int(y1 * float64(h)), c}
}

func TestReissue(t *testing.T) {
	var (
		silver = color.RGBA{200, 200, 200, 255}
		grey   = color.RGBA{140, 145, 135, 255}
		lime   = color.RGBA{140, 200, 60, 255}
		brass  = color.RGBA{150, 120, 60, 255}
		yellow = color.RGBA{250, 190, 0, 255}
		tan    = color.RGBA{170, 150, 120, 255}
		offish = color.RGBA{235, 235, 235, 255} // white enough, but not trimmed off
	)
	draw := func(w, h int, ground color.RGBA, areas ...[5]any) []byte {
		patches := []patch{{0, 0, w, h, ground}}
		for _, a := range areas {
			patches = append(patches, at(w, h, a[0].(float64), a[1].(float64), a[2].(float64), a[3].(float64), a[4].(color.RGBA)))
		}
		return picture(t, w, h, patches...)
	}
	area := func(x0, y0, x1, y1 float64, c color.RGBA) [5]any { return [5]any{x0, y0, x1, y1, c} }
	// ring is a seal or logo: gold around a green and blue middle.
	ring := func(x, y float64) [][5]any {
		return [][5]any{area(x-.1, y-.14, x+.1, y+.14, brass),
			area(x-.04, y-.06, x, y+.06, color.RGBA{0, 150, 40, 255}), area(x, y-.06, x+.04, y+.06, sky)}
	}
	selects := [][5]any{area(0, 0, .09, 1, hits), area(.86, 0, .89, 1, hits), area(.89, 0, 1, 1, offish), area(.04, 0, .23, .15, brass)}
	for _, tc := range []struct {
		name, platform string
		data           []byte
		want           bool
	}{
		{"Xbox Platinum Hits", "microsoft xbox", draw(210, 300, mud, area(0, 0, 1, .11, offish), area(0, .11, 1, .16, silver),
			area(.2, .12, .8, .14, ink)), true},
		{"Xbox white header", "microsoft xbox", draw(210, 300, mud, area(0, 0, 1, .11, offish)), false},
		{"360 framed", "microsoft xbox 360", draw(210, 300, mud, area(0, 0, 1, .12, offish), area(0, .12, 1, 1, grey),
			area(.6, .16, .88, .21, lime), area(.14, .23, .95, .93, mud), area(.94, .23, .97, .93, lime)), true},
		{"360 grey art", "microsoft xbox 360", draw(210, 300, grey, area(0, 0, 1, .12, offish)), false},
		{"360 grey header", "microsoft xbox 360", draw(210, 300, mud, area(0, 0, 1, .12, silver), area(.65, 0, 1, .12, lime),
			area(.72, .08, .92, .1, offish)), true},
		{"Kinect", "microsoft xbox 360", draw(210, 300, mud, area(0, 0, 1, .12, offish), area(.65, 0, 1, .12, lime),
			area(.72, .05, .92, .09, offish)), false},
		{"Greatness Is Earned", "microsoft xbox 360", draw(210, 300, mud, area(0, 0, 1, .12, ink), area(0, .11, 1, .14, lime)), true},
		{"3DS Selects", "nintendo 3ds", draw(300, 265, mud, selects...), true},
		{"3DS orange frame", "nintendo 3ds", draw(300, 265, mud, area(0, 0, .09, 1, yellow), area(.86, 0, .89, 1, yellow),
			area(.04, 0, .23, .15, brass)), false},
		{"Wii U Selects", "nintendo wii u", draw(214, 300, mud, area(0, 0, .09, 1, hits), area(.95, 0, 1, 1, hits),
			area(.04, 0, .23, .15, brass)), true},
		{"N64 seal", "nintendo 64", draw(300, 210, mud, ring(.87, .19)...), true},
		{"N64 page curl", "nintendo 64", draw(300, 210, mud, area(.8, 0, 1, .24, yellow), area(.85, .06, .96, .2, offish),
			area(.8, .24, 1, 1, hits)), false},
		{"SNES seal", "super nintendo entertainment system", draw(300, 215, ink, area(.74, .05, .98, .32, brass),
			area(.4, .85, .8, .95, brass)), true},
		{"SNES gold art", "super nintendo entertainment system", draw(300, 215, brass, area(.4, .85, .8, .95, hits)), false},
		{"tall Super Famicom", "super nintendo entertainment system", draw(170, 300, ink, area(.74, .05, .98, .32, brass),
			area(.4, .85, .8, .95, brass)), false},
		{"3DS Selects in a white border", "nintendo 3ds", draw(300, 265, mud, area(0, 0, .03, 1, offish),
			area(.05, 0, .09, 1, hits), area(.86, 0, .89, 1, hits), area(.89, 0, 1, 1, offish), area(.04, 0, .23, .15, brass)), true},
		{"Game Boy silver", "nintendo game boy", draw(300, 300, mud, area(0, 0, .2, 1, silver), area(.03, 0, .17, .08, hits)), true},
		{"Game Boy grey art", "nintendo game boy", draw(300, 300, silver), false},
		{"Game Boy tan", "nintendo game boy", draw(300, 300, mud, area(0, 0, .2, 1, tan)), true},
		{"Game Boy yellowed", "nintendo game boy", draw(300, 300, mud, area(0, 0, .2, 1, tan), area(.05, .3, .15, .7, sky)), false},
		{"blue Sega Classic", "sega genesis", draw(210, 300, sky, area(.15, .07, .85, .1, offish), area(.15, .11, .85, .13, hits),
			area(.08, .25, .9, .97, ink)), true},
		{"blue art", "sega genesis", draw(210, 300, sky, area(.15, .07, .85, .1, offish)), false},
		{"PS2 red cover", "sony playstation 2", draw(210, 300, hits), false},
		{"PS3 lettering", "sony playstation 3", draw(260, 300, mud, area(0, 0, 1, .09, hits), area(.4, .02, .45, .035, offish),
			area(.55, .02, .6, .035, offish)), true},
		{"PS3 red art", "sony playstation 3", draw(260, 300, hits, area(.45, .01, .55, .3, offish)), false},
		{"PS3 Favoritos", "sony playstation 3", draw(260, 300, mud, area(0, 0, 1, .14, brass), area(.3, .095, .7, .115, ink)), true},
		{"PSP lettering", "sony psp", draw(175, 300, mud, area(0, 0, 1, .06, hits), area(.25, .01, .75, .025, offish)), true},
		{"PS1 green side", "sony playstation", draw(300, 300, mud, area(0, 0, .1, 1, lime)), false},
	} {
		f, err := CheckFront(tc.data, tc.platform)
		if err != nil {
			t.Fatal(tc.name, err)
		}
		if f.Reissue != tc.want {
			t.Errorf("%s: reissue %v", tc.name, f.Reissue)
		}
	}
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
		{"budget line", ps2, picture(t, 350, 500, patch{0, 0, 350, 500, ink}, patch{0, 0, 350, 45, hits}, patch{70, 20, 240, 30, paper}), true, true, true, false, 350, 500},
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
