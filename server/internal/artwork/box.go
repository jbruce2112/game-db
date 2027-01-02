package artwork

import (
	"image"
	"math"

	"golang.org/x/image/draw"
)

// Front is a picture that was checked against what the front of a platform's box
// looks like.
type Front struct {
	JPEG []byte
	// Height is the box's height in the original picture, in pixels.
	Height int
	// Fits is false for a shape no box of the platform has: posters, whole
	// wraparound covers, icons, and most angled photos.
	Fits bool
	// Marked is true when the platform's logo strip is where it belongs, or the
	// platform's boxes have none that can be told apart.
	Marked bool
	// Reissue is true for the strip of a budget line such as Greatest Hits.
	Reissue bool
	// Loose is true when the bottom corners are empty, as around a box that was
	// photographed at an angle.
	Loose bool
}

type span struct{ min, max float64 }

// shapes is width divided by height of each platform's boxes, with some room for
// how people crop their scans. Platforms that aren't listed take any shape.
var shapes = map[string][]span{
	"nintendo switch":                     {{.585, .645}},
	"nintendo switch 2":                   {{.585, .645}},
	"nintendo 3ds":                        {{1.03, 1.2}},
	"nintendo ds":                         {{1.03, 1.2}},
	"nintendo wii":                        {{.68, .735}},
	"nintendo wii u":                      {{.68, .735}},
	"nintendo gamecube":                   {{.68, .735}},
	"nintendo 64":                         {{1.28, 1.48}, {.68, .78}},
	"super nintendo entertainment system": {{1.28, 1.5}, {.5, .78}},
	"nintendo entertainment system":       {{.66, .78}},
	"nintendo game boy":                   {{.94, 1.06}},
	"nintendo game boy color":             {{.94, 1.06}},
	"nintendo game boy advance":           {{.94, 1.06}},
	"sony playstation":                    {{.93, 1.08}, {.58, .72}},
	"sony playstation 2":                  {{.68, .735}},
	"sony playstation 3":                  {{.78, .89}},
	"sony playstation 4":                  {{.77, .84}},
	"sony playstation 5":                  {{.77, .84}},
	"sony playstation vita":               {{.76, .82}},
	"sony psp":                            {{.56, .61}},
	"microsoft xbox":                      {{.68, .735}},
	"microsoft xbox 360":                  {{.68, .74}},
	"microsoft xbox one":                  {{.76, .84}},
	"microsoft xbox series x s":           {{.76, .84}},
	"sega genesis":                        {{.67, .75}},
	// Shops show a Blu-ray with or without the blue strip above its cover.
	"disc dvd":       {{.66, .76}},
	"disc blu-ray":   {{.74, .89}},
	"disc vhs":       {{.5, .64}},
	"disc set":       {{.5, 1.15}},
	"sega dreamcast": {{.95, 1.08}},
	"sega saturn":    {{.57, .63}, {.95, 1.05}},
}

// CheckFront looks at a picture of a box front. Platform is a name from
// launchbox.PlatformKey. White margins around the box are cut off.
func CheckFront(data []byte, platform string) (Front, error) {
	src, err := decode(data)
	if err != nil {
		return Front{}, err
	}
	full := src.Bounds()
	small := newSample(src, full)
	crop := full
	if part, ok := small.trim(platform); ok {
		sx := float64(full.Dx()) / float64(small.w)
		sy := float64(full.Dy()) / float64(small.h)
		crop = image.Rect(
			full.Min.X+int(math.Round(float64(part.Min.X)*sx)), full.Min.Y+int(math.Round(float64(part.Min.Y)*sy)),
			full.Min.X+int(math.Round(float64(part.Max.X)*sx)), full.Min.Y+int(math.Round(float64(part.Max.Y)*sy)),
		).Intersect(full)
		small = newSample(src, crop)
	}
	f := Front{
		Height:  crop.Dy(),
		Fits:    fits(crop, platform),
		Marked:  small.marked(platform),
		Reissue: small.reissue(platform),
		Loose:   small.blank(0, .96, .04, 1) && small.blank(.96, .96, 1, 1),
	}
	f.JPEG, err = encode(src, crop)
	return f, err
}

func fits(r image.Rectangle, platform string) bool {
	spans, ok := shapes[platform]
	if !ok {
		return true
	}
	ratio := float64(r.Dx()) / float64(r.Dy())
	for _, s := range spans {
		if ratio >= s.min && ratio <= s.max {
			return true
		}
	}
	return false
}

// sample is a small copy of a picture for looking at its colors.
type sample struct {
	img  *image.RGBA
	w, h int
}

func newSample(src image.Image, crop image.Rectangle) sample {
	w, h := crop.Dx(), crop.Dy()
	if long := max(w, h); long > 300 {
		w, h = max(1, w*300/long), max(1, h*300/long)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	draw.ApproxBiLinear.Scale(img, img.Bounds(), src, crop, draw.Over, nil)
	return sample{img, w, h}
}

// share is the part of an area, given in fractions of the picture, whose color
// passes is.
func (s sample) share(x0, y0, x1, y1 float64, is func(r, g, b int) bool) float64 {
	n, hit := 0, 0
	for y := int(y0 * float64(s.h)); y < max(int(y0*float64(s.h))+1, int(y1*float64(s.h))) && y < s.h; y++ {
		for x := int(x0 * float64(s.w)); x < max(int(x0*float64(s.w))+1, int(x1*float64(s.w))) && x < s.w; x++ {
			c := s.img.RGBAAt(x, y)
			n++
			if is(int(c.R), int(c.G), int(c.B)) {
				hit++
			}
		}
	}
	if n == 0 {
		return 0
	}
	return float64(hit) / float64(n)
}

func white(r, g, b int) bool  { return min(r, g, b) >= 245 }
func pale(r, g, b int) bool   { return min(r, g, b) >= 205 && max(r, g, b)-min(r, g, b) <= 25 }
func red(r, g, b int) bool    { return r >= 85 && r >= 2*g && r >= 2*b }
func warm(r, g, b int) bool   { return r >= 85 && r >= g+60 && r >= b+60 }
func blue(r, g, b int) bool   { return b >= 90 && b >= r+50 && b > g+15 }
func green(r, g, b int) bool  { return g >= 80 && g >= r+30 && g >= b+20 }
func yellow(r, g, b int) bool { return r >= 180 && g >= 150 && b <= 110 }
func gold(r, g, b int) bool   { return r >= 110 && g >= 80 && b <= g-30 && r >= g }
func silver(r, g, b int) bool { return min(r, g, b) >= 120 && max(r, g, b)-min(r, g, b) <= 30 }
func dark(r, g, b int) bool   { return max(r, g, b) <= 110 }
func light(r, g, b int) bool  { return min(r, g, b) >= 150 }
func bright(r, g, b int) bool { return min(r, g, b) >= 190 }
func dull(r, g, b int) bool   { return max(r, g, b) <= 215 }
func olive(r, g, b int) bool  { return g >= 70 && g >= r+8 && g >= b+25 }
func tan(r, g, b int) bool    { return r >= 90 && r >= g && r >= b+10 && r <= b+90 }
func brass(r, g, b int) bool  { return r >= 90 && r >= g && r <= g+60 && b <= g-20 }

// lettered is what a red strip with white lettering is made of.
func lettered(r, g, b int) bool { return warm(r, g, b) || light(r, g, b) }

// steel is the mid grey of Game Boy's silver budget sidebar.
func steel(r, g, b int) bool {
	return min(r, g, b) >= 100 && max(r, g, b) <= 225 && max(r, g, b)-min(r, g, b) <= 30
}

// frame is the grey of the border around Xbox 360's older budget covers.
func frame(r, g, b int) bool {
	return min(r, g, b) >= 50 && max(r, g, b) <= 200 && max(r, g, b)-min(r, g, b) <= 50
}

func (s sample) blank(x0, y0, x1, y1 float64) bool {
	return s.share(x0, y0, x1, y1, white) >= .98
}

// trim finds the box inside white margins. A box with a white cover has no clear
// edge and is left alone.
func (s sample) trim(platform string) (image.Rectangle, bool) {
	fw, fh := float64(s.w), float64(s.h)
	col := func(x int) float64 { return s.share(float64(x)/fw, .15, float64(x)/fw, .95, white) }
	row := func(y, x0, x1 int) float64 {
		return s.share(float64(x0)/fw, float64(y)/fh, float64(x1)/fw, float64(y)/fh, white)
	}
	const empty, edge = .985, .35
	left, right, top, bottom := 0, s.w, 0, s.h
	for left < s.w/2 && col(left) >= empty {
		left++
	}
	for right > s.w/2 && col(right-1) >= empty {
		right--
	}
	for bottom > s.h/2 && row(bottom-1, left, right) >= empty {
		bottom--
	}
	for top < s.h/2 && row(top, left, right) >= empty {
		top++
	}
	if left+(s.w-right)+top+(s.h-bottom) < 4 || right-left < s.w/4 || bottom-top < s.h/4 {
		return image.Rectangle{}, false
	}
	// Two pixels in, the edge of a real box is mostly printed.
	if (left > 0 && col(min(left+2, s.w-1)) > edge) || (right < s.w && col(max(right-3, 0)) > edge) ||
		(bottom < s.h && row(max(bottom-3, 0), left, right) > edge) {
		return image.Rectangle{}, false
	}
	if platform == "sony playstation 5" {
		// Its logo strip is white too, so the width says where the box begins.
		top = max(0, bottom-int(math.Round(float64(right-left)/.8)))
	}
	return image.Rect(left, top, right, bottom), true
}

// marked looks for the platform's logo strip.
func (s sample) marked(platform string) bool {
	switch platform {
	case "sony playstation 5":
		return s.share(.4, .015, .97, .08, pale) >= .85 && s.share(.03, .02, .4, .1, pale) < .97
	case "sony playstation 4":
		return s.share(.4, .015, .97, .07, blue) >= .7
	case "nintendo switch":
		return s.share(.02, .01, .18, .1, red) >= .5
	case "nintendo switch 2":
		return s.share(.05, .01, .35, .09, red) >= .8 && s.share(.65, .01, .95, .09, red) >= .8
	case "microsoft xbox one":
		return s.share(.6, .01, .95, .06, green) >= .7
	}
	return true
}

// reissueRules is the version of each platform's budget line rule. Raise it when
// the rule changes, so that copies already matched are searched again.
var reissueRules = map[string]int{
	"sony playstation": 2, "sony playstation 2": 2, "sony psp": 2, "sony playstation 3": 2, "sony playstation 4": 1,
	"nintendo gamecube": 2, "nintendo wii": 1, "nintendo wii u": 2, "nintendo 3ds": 2, "nintendo 64": 2,
	"super nintendo entertainment system": 2, "nintendo game boy": 2,
	"microsoft xbox": 2, "microsoft xbox 360": 2, "sega genesis": 2,
}

// KnowsReissues reports whether Front.Reissue can be true for a platform.
func KnowsReissues(platform string) bool { return reissueRules[platform] > 0 }

// ReissueRule is the version of the rule that tells Front.Reissue, or 0.
func ReissueRule(platform string) int { return reissueRules[platform] }

// reissue looks for a budget line's strip. Where the cover art itself could have
// that color, it also looks for the lettering.
func (s sample) reissue(platform string) bool {
	switch platform {
	case "sony playstation":
		// The lettering tells it from the green side of some educational discs.
		return s.share(.01, .3, .06, .95, green) >= .5 && s.share(.02, .25, .1, .75, light) >= .05
	case "sony playstation 2":
		return s.share(.3, .015, .6, .035, warm) >= .75 && s.share(.05, .02, .75, .13, light) >= .02
	case "sony psp":
		// The lettering can cover the middle of the strip, leaving its ends.
		return s.share(.3, .015, .6, .035, warm) >= .75 ||
			s.share(.05, .015, .2, .035, warm) >= .9 && s.share(.8, .015, .95, .035, warm) >= .9 &&
				s.share(.3, .015, .7, .04, light) >= .1
	case "sony playstation 3":
		// Latin America's line is gold, with "FAVORITOS" in dark letters.
		if s.share(.3, .005, .7, .03, brass) >= .8 && s.share(.03, .07, .12, .12, brass) >= .9 &&
			s.share(.88, .07, .97, .12, brass) >= .9 && s.share(.2, .09, .8, .125, dark) >= .15 {
			return true
		}
		sides := s.share(.12, .005, .28, .018, warm) >= .8 && s.share(.75, .005, .95, .018, warm) >= .8 ||
			s.share(.22, .008, .3, .035, red) >= .85 && s.share(.7, .008, .78, .035, red) >= .85
		// A row of "GREATEST HITS" in the middle, high up, with plain strip beside
		// it. Below it comes more strip or a white band, not the broken light of art.
		for y := .01; sides && y < .047; y += .005 {
			row := func(x0, y, x1 float64, is func(r, g, b int) bool) float64 { return s.share(x0, y, x1, y+.008, is) }
			below := row(.33, y+.015, .67, light)
			if row(.33, y, .67, light) >= .18 && row(.33, y, .67, lettered) >= .85 && row(.2, y, .3, light) < .1 &&
				(below < .1 || below > .8) {
				return true
			}
		}
	case "sony playstation 4":
		return s.share(.4, .015, .97, .07, blue) >= .7 &&
			s.share(.05, .125, .2, .145, red) >= .8 && s.share(.8, .125, .95, .145, red) >= .8 &&
			s.share(.3, .125, .7, .15, light) >= .25
	case "nintendo gamecube":
		return s.share(.12, .015, .25, .035, yellow) >= .4 && s.share(.75, .01, .97, .035, yellow) >= .6
	case "nintendo wii":
		return s.share(.005, .3, .02, .9, red) >= .8 && s.share(.98, .3, .995, .9, red) >= .8 &&
			s.share(.06, .01, .25, .08, gold) >= .3
	case "nintendo 3ds":
		// The white spine is right of the red frame.
		return s.selects(.865, .875)
	case "nintendo wii u":
		return s.selects(.97, .985)
	case "nintendo 64":
		// Only the wide US boxes have this seal, not tall Japanese ones.
		if s.w <= s.h {
			return false
		}
		// The gold "Players Choice" seal sits lower and further in than the page
		// curl of a regular box.
		for _, x := range []float64{.865, .875} {
			for _, y := range []float64{.18, .2} {
				if s.seal(x, y) {
					return true
				}
			}
		}
	case "super nintendo entertainment system":
		// Gold seal, and a gold logo at the bottom where regular boxes have red.
		// Only on the wide US boxes, which keeps out tall tan Super Famicom ones.
		return s.w > s.h && s.share(.76, .08, .96, .3, brass) >= .3 && s.share(.45, .86, .75, .93, brass) >= .3 &&
			s.share(.45, .86, .75, .93, red) < .1
	case "nintendo game boy":
		// A tan or silver sidebar without the blue lettering. Silver also needs
		// the red Nintendo oval above it, as grey art has none.
		return s.share(.02, .15, .19, .85, blue) < .05 && (s.share(.02, .15, .19, .85, tan) >= .45 ||
			s.share(.02, .15, .19, .85, steel) >= .55 && s.share(.04, .015, .16, .07, red) >= .1)
	case "sega genesis":
		// "SEGA CLASSIC" in white across a black field, with red strips to the left
		// and below.
		black := s.share(.02, .3, .08, .8, red) >= .7 && s.share(.22, .19, .97, .23, dark) >= .9 &&
			s.share(.24, .05, .96, .16, light) >= .2 && s.share(.24, .05, .96, .16, dark) >= .3 &&
			s.share(.23, .92, .45, .96, red) >= .7
		// Or across a blue one, above a black card.
		return black || s.share(.04, .02, .06, .2, blue) >= .5 && s.share(.94, .02, .96, .2, blue) >= .5 &&
			s.share(.08, .05, .9, .16, blue) >= .4 && s.share(.08, .05, .9, .16, light) >= .2 &&
			s.share(.08, .05, .9, .16, red) >= .05 && s.share(.1, .4, .2, .8, dark) >= .6
	case "microsoft xbox":
		// A silver header, then "PLATINUM HITS" in dark letters on silver, lower
		// down when an Xbox Live strip comes between them.
		header := s.share(.35, .02, .6, .07, silver) >= .8
		for y := .095; header && y < .2; y += .005 {
			if s.share(.03, y, .09, y+.035, silver) >= .7 && s.share(.92, y, .98, y+.035, silver) >= .7 &&
				s.share(.1, y, .9, y+.035, silver) >= .5 && s.share(.1, y, .9, y+.035, dark) >= .04 {
				return true
			}
		}
	case "microsoft xbox 360":
		return s.platinumFrame() || s.platinumHeader() || s.greatness()
	}
	return false
}

// selects looks for the Nintendo Selects red frame, whose right side is between
// x0 and x1, and its ribbon at the top left.
func (s sample) selects(x0, x1 float64) bool {
	// A scan with a white border has the left side further in, often washed out.
	left := s.share(.035, .35, .05, .75, red) >= .8 ||
		s.share(.005, .35, .02, .75, light) >= .9 && s.share(.055, .35, .065, .75, warm) >= .85
	return left && s.share(.05, .03, .22, .08, brass) >= .4 && s.share(x0, .35, x1, .75, red) >= .8
}

// seal looks for a gold ring around the N64 logo centered at x, y.
func (s sample) seal(x, y float64) bool {
	logo := func(is func(r, g, b int) bool) bool { return s.share(x-.035, y-.05, x+.035, y+.05, is) >= .15 }
	sum := 0.0
	for _, side := range []float64{
		s.share(x-.095, y-.03, x-.065, y+.03, brass), s.share(x+.06, y-.03, x+.09, y+.03, brass),
		s.share(x-.03, y-.13, x+.03, y-.09, brass), s.share(x-.03, y+.09, x+.03, y+.13, brass),
	} {
		if side < .2 {
			return false
		}
		sum += side
	}
	return sum >= 1.6 && logo(green) && logo(blue)
}

// platinumFrame is the older Xbox 360 design: the cover set in a grey frame with
// a green line down its right side, under "PLATINUM HITS" or "FAMILY HITS".
func (s sample) platinumFrame() bool {
	if s.share(.02, .3, .11, .7, frame) < .8 || s.share(.6, .16, .88, .21, olive) < .12 {
		return false
	}
	for x := .93; x < .976; x += .005 {
		if s.share(x, .3, x, .8, olive) >= .8 {
			return true
		}
	}
	return false
}

// platinumHeader is a grey Xbox 360 header with small white "PLATINUM HITS" on
// the green at its right. "KINECT" is there too, but higher and on white.
func (s sample) platinumHeader() bool {
	if s.share(.2, .015, .3, .035, dull) < .8 || s.share(.68, .04, .97, .12, green) < .5 ||
		s.share(.7, .03, .94, .055, bright) >= .1 {
		return false
	}
	for y := .07; y < .101; y += .005 {
		if s.share(.7, y, .94, y+.015, bright) >= .15 {
			return true
		}
	}
	return false
}

// greatness is a dark Xbox 360 header over a green "GREATNESS IS EARNED" line.
func (s sample) greatness() bool {
	if s.share(.65, .02, .97, .09, dark) < .5 {
		return false
	}
	for y := .1; y < .14; y += .005 {
		if s.share(.03, y, .2, y, green) >= .8 && s.share(.8, y, .97, y, green) >= .8 {
			return true
		}
	}
	return false
}
