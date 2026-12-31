package barcode

import (
	"html"
	"regexp"
	"strconv"
	"strings"
)

// Disc is what a shop's name for a DVD or Blu-ray says about it.
type Disc struct {
	// Title is the name without what shops add to it.
	Title string
	Year  int
	// Format is how the library names it, such as "Blu-ray", or empty.
	Format  string
	Edition string
	// Set means that there seem to be several films in the box.
	Set bool
	// Show means that it seems to be TV. Seasons are the ones named, if any, and
	// Complete means all of them.
	Show     bool
	Seasons  []int
	Complete bool
}

var discFormats = []struct {
	name string
	re   *regexp.Regexp
}{
	{"4K Ultra HD", regexp.MustCompile(`(?i)\b(4k([\s/+-]*(ultra[\s-]*hd|uhd))?|ultra[\s-]*hd|uhd)\b([\s-]*blu[\s-]*ray)?`)},
	{"Blu-ray", regexp.MustCompile(`(?i)\bblu[\s-]*ray(\s*3d)?(\s*discs?)?\b`)},
	{"DVD", regexp.MustCompile(`(?i)\b(dvds?|digital (video|versatile) discs?)\b`)},
	{"HD DVD", regexp.MustCompile(`(?i)\bhd[\s-]dvd\b`)},
	{"VHS", regexp.MustCompile(`(?i)\bvhs\b`)},
	{"LaserDisc", regexp.MustCompile(`(?i)\blaser\s?discs?\b`)},
}

// discEditions are in the order of what tells one release from another best.
var discEditions = []struct {
	name string
	re   *regexp.Regexp
}{
	{"Steelbook", regexp.MustCompile(`(?i)\bsteel\s?book\b`)},
	{"Criterion Collection", regexp.MustCompile(`(?i)\b(the )?criterion( collection)?\b`)},
	{"Extended Edition", regexp.MustCompile(`(?i)\bext(ended|\.)?( (cut|edition|version))\b|\bextended\b`)},
	{"Director's Cut", regexp.MustCompile(`(?i)\bdirector'?s'? (cut|edition)\b`)},
	{"Final Cut", regexp.MustCompile(`(?i)\b(the )?final cut\b`)},
	{"Theatrical Cut", regexp.MustCompile(`(?i)\btheatrical (cut|edition|version)\b`)},
	{"Unrated", regexp.MustCompile(`(?i)\bunrated( (cut|edition|version|director'?s cut))?\b`)},
	{"Collector's Edition", regexp.MustCompile(`(?i)\bcollector'?s'? (edition|set)\b`)},
	{"Anniversary Edition", regexp.MustCompile(`(?i)\b(\d+(st|nd|rd|th) )?anniversary( (edition|collection))?\b`)},
	{"Ultimate Edition", regexp.MustCompile(`(?i)\bultimate (collector'?s )?edition\b`)},
	{"Limited Edition", regexp.MustCompile(`(?i)\blimited edition\b`)},
	{"Special Edition", regexp.MustCompile(`(?i)\b(two[- ]disc )?special edition\b`)},
	{"Deluxe Edition", regexp.MustCompile(`(?i)\bdeluxe edition\b`)},
}

var (
	misspelled = strings.NewReplacer("Trillogy", "Trilogy", "trillogy", "trilogy", "Triology", "Trilogy", "triology", "trilogy",
		"copella", "coppola", "Copella", "Coppola", "’", "'", "‘", "'", "–", "-", "—", "-")
	inBrackets = regexp.MustCompile(`\[[^\]]*\]|\([^)]*\)`)
	discYear   = regexp.MustCompile(`[(\[]\s*((?:19|20)\d\d)\s*[)\]]`)

	seasonWords = `one|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve`
	nthWords    = `first|second|third|fourth|fifth|sixth|seventh|eighth|ninth|tenth|eleventh|twelfth`
	seasonRange = regexp.MustCompile(`(?i)\b(?:seasons?|series)\s*(\d{1,2})\s*(?:-|to|thru|through|&|and)\s*(\d{1,2})\b`)
	seasonAfter = regexp.MustCompile(`(?i)\b(?:the )?(?:complete )?(?:season|series)[\s:#]*(\d{1,2}|` + seasonWords + `)\b`)
	seasonNth   = regexp.MustCompile(`(?i)\b(?:the )?(?:complete )?(?:(` + nthWords + `)|(\d{1,2})(?:st|nd|rd|th)) (?:complete )?(?:season|series)\b`)
	wholeShow   = regexp.MustCompile(`(?i)\b(?:the )?(?:complete|entire) (?:tv |television |original )?series\b|\bcomplete seasons?\b`)

	setWords = regexp.MustCompile(`(?i)\b(the )?(complete )?(trilogy|quadrilogy|tetralogy|anthology|saga|box(ed)? ?set|movies? collection|films? collection|collection|(\d{1,2}|` +
		seasonWords + `|double|triple)[\s-]*(movies?|films?|features?)([\s-]*(collection|set|pack|favorites|marathon))?|\d{1,2}[\s-]*pack|double feature)\b`)

	// discNoise is wording about the package. Only phrases that aren't part of
	// titles are here.
	discNoise = regexp.MustCompile(`(?i)\b(\d+[\s-]*discs?( set)?|(two|three|four)[\s-]discs?( set)?|digital (copy|hd|code|download)|ultraviolet|uv copy|with slip ?(cover|case)|slip ?(cover|case)|` +
		`(anamorphic )?wide ?screen( edition)?|full ?screen( edition)?|region (free|[0-9abc])|ntsc|brand new|factory sealed|sealed|new sealed|combo pack|remastered|multi[\s-]?format|import)\b`)

	studios = []string{
		"20th century fox home entertainment", "20th century fox", "20th century studios", "twentieth century fox", "anchor bay", "buena vista", "buena vista home entertainment",
		"columbia pictures", "columbia tristar", "disney", "dreamworks", "fox", "hbo", "hbo studios", "lionsgate", "lions gate", "mca", "mgm", "miramax", "new line cinema",
		"new line home video", "orion", "paramount", "paramount pictures", "paramount home entertainment", "rko", "shout factory", "shout! factory", "sony pictures",
		"sony pictures home entertainment", "studio distribution services", "touchstone", "tristar", "universal", "universal pictures", "universal studios", "universal studios home entertainment", "walt disney", "walt disney studios",
		"walt disney video", "warner", "warner brothers", "warner bros", "warner bros.", "warner home video", "warner bros. home entertainment",
	}
)

var countWords = func() map[string]int {
	out := map[string]int{}
	for _, list := range []string{seasonWords, nthWords} {
		for i, w := range strings.Split(list, "|") {
			out[w] = i + 1
		}
	}
	return out
}()

func countOf(s string) int {
	if n, ok := countWords[strings.ToLower(s)]; ok {
		return n
	}
	n, _ := strconv.Atoi(s)
	return n
}

// ParseDisc reads a shop's name for a DVD or Blu-ray, such as
// "Paramount - Gladiator [DIGITAL VIDEO DISC]".
func ParseDisc(product string) Disc {
	s := misspelled.Replace(tradeMarks.Replace(html.UnescapeString(product)))
	var d Disc
	at := len(s) // where the first word about the format is
	for _, f := range discFormats {
		if loc := f.re.FindStringIndex(s); loc != nil {
			if d.Format == "" || f.name == "HD DVD" {
				d.Format = f.name // the best one in a combo pack
			}
			at = min(at, loc[0])
		}
	}
	for _, e := range discEditions {
		if e.re.MatchString(s) {
			d.Edition = e.name
			break
		}
	}
	if m := discYear.FindStringSubmatch(s); m != nil {
		d.Year, _ = strconv.Atoi(m[1])
	}
	d.readSeasons(s)

	// Shops put the genre, actors and more after the format, so what is before it
	// is the title. A few start with the format instead.
	if head := s[:at]; hasTitle(head) {
		s = strings.TrimRight(head, " ([")
	}
	s = strings.NewReplacer("[", " ", "]", " ", "(", " ", ")", " ").Replace(inBrackets.ReplaceAllString(s, " "))
	for _, f := range discFormats {
		s = f.re.ReplaceAllString(s, " ")
	}
	for _, e := range discEditions {
		s = e.re.ReplaceAllString(s, " ")
	}
	s = discNoise.ReplaceAllString(s, " ")
	if !d.Show {
		d.Set = setWords.MatchString(s)
	}
	for _, re := range []*regexp.Regexp{seasonRange, wholeShow, seasonNth, seasonAfter} {
		if d.Show {
			s = re.ReplaceAllString(s, " ")
		}
	}
	d.Title = stripStudio(tidyTitle(s))
	return d
}

func (d *Disc) readSeasons(s string) {
	if m := seasonRange.FindStringSubmatch(s); m != nil {
		if a, b := countOf(m[1]), countOf(m[2]); a > 0 && b > a && b-a < 30 {
			for n := a; n <= b; n++ {
				d.Seasons = append(d.Seasons, n)
			}
			d.Show = true
			return
		}
	}
	if m := seasonNth.FindStringSubmatch(s); m != nil {
		d.Show, d.Seasons = true, []int{countOf(m[1] + m[2])}
		return
	}
	if m := seasonAfter.FindStringSubmatch(s); m != nil {
		d.Show, d.Seasons = true, []int{countOf(m[1])}
		return
	}
	if wholeShow.MatchString(s) {
		d.Show, d.Complete = true, true
	}
}

// hasTitle reports whether anything but wording about the package is in s.
func hasTitle(s string) bool {
	s = discNoise.ReplaceAllString(inBrackets.ReplaceAllString(s, " "), " ")
	return stripStudio(tidyTitle(s)) != ""
}

func tidyTitle(s string) string {
	var kept []string
	for _, f := range strings.Fields(s) {
		if isBarcodeToken(strings.Trim(f, ".,;:|-")) {
			continue
		}
		if strings.Trim(f, ".,;:|+/-") == "" && (f != "-" || len(kept) == 0) {
			continue
		}
		kept = append(kept, f)
	}
	return strings.Trim(strings.Join(kept, " "), " .,;:|+/-")
}

// stripStudio removes a studio that is set apart from the title, as in
// "Paramount - Gladiator". "Fox and the Hound" keeps its fox.
func stripStudio(s string) string {
	for _, studio := range studios {
		if len(s) >= len(studio) && strings.EqualFold(s[:len(studio)], studio) {
			rest := strings.TrimLeft(s[len(studio):], " ")
			if rest == "" {
				return ""
			}
			if strings.ContainsAny(rest[:1], "-:|") {
				return strings.TrimLeft(rest, " -:|")
			}
		}
		if i := len(s) - len(studio); i > 0 && strings.EqualFold(s[i:], studio) {
			if before := strings.TrimRight(s[:i], " "); strings.HasSuffix(before, "-") || strings.HasSuffix(before, "|") {
				return strings.TrimRight(before, " -|")
			}
		}
	}
	return s
}

// SetTitle is the title without words such as "Trilogy".
func (d Disc) SetTitle() string { return tidyTitle(setWords.ReplaceAllString(d.Title, " ")) }

// Queries are the titles to search for, most exact first.
func (d Disc) Queries() []string {
	var out []string
	add := func(s string) {
		s = tidyTitle(s)
		if s == "" {
			return
		}
		for _, have := range out {
			if strings.EqualFold(have, s) {
				return
			}
		}
		out = append(out, s)
	}
	add(d.Title)
	base := d.Title
	if d.Set {
		base = d.SetTitle()
		add(base)
	}
	for _, sep := range []string{" - ", " / ", ": ", "-"} {
		head, _, ok := strings.Cut(base, sep)
		if ok && len(strings.Fields(head)) > 0 && len(CompactName(head)) >= 4 {
			add(head)
		}
	}
	// Words that aren't part of the title are mostly at the end.
	words := strings.Fields(base)
	for n := len(words) - 1; n >= 2 && len(out) < 7; n-- {
		add(strings.Join(words[:n], " "))
	}
	return out
}
