package ebay

import (
	"sort"
	"strings"

	"game-db/internal/barcode"
)

// target is the game being priced, prepared once and compared with each listing.
type target struct {
	title     []string // canonical tokens, leading article dropped
	fold      string   // folded title padded with spaces, for phrase lookups
	platform  string   // canonical platform key, "" when unknown
	rawPlat   string   // folded platform name when it has no known key
	region    string
	editions  map[string]bool // editions named by the title
	inferred  map[string]bool // editions learned from the barcode's listings
	words     []string        // words of the edition field that aren't a known edition
	named     []string        // what the edition field adds to a search
	hasTitle  bool
	hasSystem bool
}

func newTarget(title, platform, region string) target {
	// "Pokemon Yellow Version: Special Pikachu Edition" is how a catalog names
	// the ordinary release, so sellers often leave the subtitle out.
	if main, sub, ok := strings.Cut(title, ":"); ok && len(tokens(main)) > 1 && strings.Contains(pad(tokens(sub)), " edition ") {
		known := false
		for e := range editionsIn(tokens(sub)) {
			known = known || knownEditions[e]
		}
		if !known {
			title = main
		}
	}
	full := tokens(title)
	raw := withoutEdition(full)
	canon := canonTokens(raw)
	if len(canon) > 1 && (raw[0] == "the" || raw[0] == "a" || raw[0] == "an") {
		canon = canon[1:]
	}
	t := target{
		title:     canon,
		fold:      pad(full),
		region:    region,
		editions:  editionsIn(full),
		inferred:  map[string]bool{},
		hasTitle:  len(canon) > 0,
		hasSystem: strings.TrimSpace(platform) != "",
	}
	plat := tokens(platform)
	if found, _ := findPlatforms(plat, nil); len(found) > 0 {
		t.platform = pickPlatform(found)
	} else {
		t.rawPlat = pad(plat)
	}
	return t
}

// addEdition applies the copy's own edition field, which is free text.
func (t *target) addEdition(edition string) {
	toks := tokens(edition)
	if len(toks) == 0 {
		return
	}
	t.fold += pad(toks)
	// "Limited Run Games" is a publisher, not an edition.
	text := strings.ReplaceAll(pad(toks), " limited run ", " ")
	for phrase, name := range editionPhrases {
		phrase = strings.Replace(phrase, " edition ", " ", 1)
		if strings.Contains(text, phrase) {
			t.nameEdition(name)
			text = strings.ReplaceAll(text, phrase, " ")
		}
	}
	var words, colors []string
	for _, w := range strings.Fields(text) {
		if w == "collector" {
			w = "collectors"
		}
		switch {
		case knownEditions[w]:
			// "Gold" is only an edition of its own when nothing else is named.
			if colorWords[w] {
				colors = append(colors, w)
			} else {
				t.nameEdition(w)
			}
		case colorWords[w]:
			colors = append(colors, w)
		case !editionFiller[w]:
			words = append(words, w)
		}
	}
	if len(words) == 0 && len(t.named) == 0 {
		words = colors
	}
	t.words = words
	sort.Strings(t.named)
	t.named = append(t.named, words...)
}

func (t *target) nameEdition(name string) {
	if !t.editions[name] {
		t.editions[name] = true
		t.named = append(t.named, name)
	}
}

// match is a listing that passed every check, sorted into a condition bucket.
type match struct {
	listing
	bucket bucket
}

type bucket int

const (
	bucketUnlabelled bucket = iota
	bucketLoose
	bucketCIB
	bucketNew
)

// classify reports whether l is the target game and, if so, which condition it
// is in. byBarcode listings were found by UPC, so they may leave out details
// (platform, region) that a keyword result has to state.
func (t target) classify(l listing, byBarcode bool) (bucket, bool) {
	if l.Variations || l.ConditionID == "7000" {
		return 0, false
	}
	raw := tokens(l.Title)
	canon := canonTokens(raw)
	start := -1
	if t.hasTitle {
		start = indexOf(canon, t.title)
	}
	// Words that belong to the game's own name say nothing about the copy.
	masked := make([]bool, len(raw))
	if start >= 0 {
		for i := start; i < start+len(t.title); i++ {
			masked[i] = true
		}
	}
	plats, platMask := findPlatforms(raw, masked)
	if !t.titleMatches(raw, canon, start, platMask) || !t.platformMatches(raw, plats, byBarcode) {
		return 0, false
	}
	rest := pad(maskTokens(raw, masked))
	if t.hasPhrase(rest, skipPhrases) || !t.regionMatches(rest, byBarcode) || !t.editionMatches(raw, masked) {
		return 0, false
	}
	return conditionBucket(l, rest)
}

func (t target) titleMatches(raw, canon []string, start int, platMask []bool) bool {
	if !t.hasTitle {
		return true
	}
	if start >= 0 {
		return !isSequel(raw, canon, start+len(t.title), platMask)
	}
	// Sellers shorten long names, so allow missing words, but never a missing
	// number: "Halo" is not "Halo 3".
	have := map[string]bool{}
	numbers := map[string]bool{}
	for i, tok := range canon {
		have[tok] = true
		if !platMask[i] || tok == "64" {
			numbers[tok] = true
		}
	}
	need, hit := 0, 0
	for _, tok := range t.title {
		if titleStopWords[tok] {
			continue
		}
		if isNumber(tok) && !numbers[tok] {
			return false
		}
		need++
		if have[tok] {
			hit++
		}
	}
	return need > 0 && float64(hit)/float64(need) >= 0.7
}

// isSequel reports a number right after the title, such as "Mario Party 5"
// when pricing "Mario Party".
func isSequel(raw, canon []string, next int, platMask []bool) bool {
	if next < len(canon) && !platMask[next] {
		switch raw[next] {
		case "part", "episode", "chapter", "volume", "vol":
			return next+1 < len(canon) && isNumber(canon[next+1])
		}
	}
	if next >= len(canon) || platMask[next] {
		return false
	}
	n := canon[next]
	if !isNumber(n) || len(n) > 2 || n == "1" {
		return false
	}
	if next+1 < len(raw) {
		switch raw[next+1] {
		case "disc", "discs", "disk", "disks", "cd", "cds", "player", "players":
			return false
		}
	}
	return true
}

func (t target) platformMatches(raw []string, found map[string]bool, byBarcode bool) bool {
	if !t.hasSystem {
		return true
	}
	if t.platform == "" {
		return strings.Contains(pad(raw), t.rawPlat) || (byBarcode && len(found) == 0)
	}
	if len(found) == 0 {
		return byBarcode
	}
	return found[t.platform]
}

func (t target) regionMatches(rest string, byBarcode bool) bool {
	japan := containsAny(rest, japanPhrases)
	pal := containsAny(rest, palPhrases)
	switch t.region {
	case "other":
		return true
	case "jp":
		return japan || (byBarcode && !pal)
	case "eu", "au":
		return pal || (byBarcode && !japan)
	default:
		return !japan && !pal && !containsAny(rest, importPhrases)
	}
}

func (t target) editionMatches(raw []string, masked []bool) bool {
	listed := editionsIn(maskTokens(raw, masked))
	for e := range listed {
		if len(t.named) > 0 && editionFiller[e] {
			continue
		}
		if !t.editions[e] && !t.inferred[e] && !strings.Contains(t.fold, " "+e+" ") {
			return false
		}
	}
	all := pad(raw)
	for _, w := range t.words {
		if !strings.Contains(all, " "+w+" ") {
			return false
		}
	}
	for _, want := range []map[string]bool{t.editions, t.inferred} {
		for e := range want {
			if e == "complete" {
				if !strings.Contains(all, " complete edition ") {
					return false
				}
				continue
			}
			if !listed[e] && !editionsIn(raw)[e] && !strings.Contains(all, " "+e+" ") {
				return false
			}
		}
	}
	return true
}

// inferEditions learns the edition from the listings that share the copy's
// barcode. A barcode belongs to one release, so when most of its listings say
// "Collector's Edition" the owned copy is one even if its title doesn't say so.
func (t *target) inferEditions(in []listing) {
	if len(in) < minListings {
		return
	}
	counts := map[string]int{}
	for _, l := range in {
		for e := range editionsIn(tokens(l.Title)) {
			counts[e]++
		}
	}
	for e, n := range counts {
		if n*2 > len(in) && !t.editions[e] {
			t.inferred[e] = true
		}
	}
}

// hasPhrase ignores phrases that the game's own title contains.
func (t target) hasPhrase(rest string, phrases []string) bool {
	for _, p := range phrases {
		if strings.Contains(rest, p) && !strings.Contains(t.fold, p) {
			return true
		}
	}
	return false
}

func conditionBucket(l listing, rest string) (bucket, bool) {
	loose := containsAny(rest, loosePhrases)
	if l.ConditionID == "1000" || (l.ConditionID == "" && strings.EqualFold(l.Condition, "New")) {
		// "New" on a bare disc or an opened copy isn't a sealed game.
		if loose || containsAny(rest, openedPhrases) {
			return 0, false
		}
		return bucketNew, true
	}
	if loose {
		return bucketLoose, true
	}
	if containsAny(strings.NewReplacer(" complete edition ", " ", " complete collection ", " ").Replace(rest), cibPhrases) {
		return bucketCIB, true
	}
	if containsAny(rest, cartPhrases) {
		return bucketLoose, true
	}
	return bucketUnlabelled, true
}

const (
	// minListings is how many agreeing listings a price needs.
	minListings = 3
	// Listings further than this from the median are dropped as outliers.
	outlierHigh = 2.5
	outlierLow  = 0.4
)

type prices struct {
	Loose, CIB, New *int
}

// onePerSeller keeps each seller's cheapest copy in a condition. Three copies
// at one seller's fantasy price aren't three listings that agree.
func onePerSeller(in []match) []match {
	type key struct {
		seller string
		bucket bucket
	}
	at := map[key]int{}
	var out []match
	for _, m := range in {
		k := key{m.Seller, m.bucket}
		if i, ok := at[k]; ok && m.Seller != "" {
			if m.Cents < out[i].Cents {
				out[i] = m
			}
			continue
		}
		at[k] = len(out)
		out = append(out, m)
	}
	return out
}

func priceBuckets(in []match) prices {
	by := map[bucket][]int{}
	for _, m := range onePerSeller(in) {
		by[m.bucket] = append(by[m.bucket], m.Cents)
	}
	p := prices{
		Loose: marketPrice(by[bucketLoose]),
		CIB:   marketPrice(by[bucketCIB]),
		New:   marketPrice(by[bucketNew]),
	}
	if p.Loose == nil {
		// PriceCharting counts a listing as loose when the title doesn't say.
		// Do the same, but only when too few sellers say so themselves.
		p.Loose = marketPrice(append(by[bucketLoose], by[bucketUnlabelled]...))
	}
	return p
}

// marketPrice is the lower quartile of the listings that aren't outliers, or nil
// for too few. Asking prices run above what copies sell for, so the cheaper end
// is closer to the market than the middle.
func marketPrice(cents []int) *int {
	mid := medianPtr(cents)
	if mid == nil {
		return nil
	}
	var kept []int
	for _, c := range cents {
		if r := float64(c) / float64(*mid); *mid > 0 && r <= outlierHigh && r >= outlierLow {
			kept = append(kept, c)
		}
	}
	if len(kept) < minListings {
		return nil
	}
	return lowerQuartilePtr(kept)
}

func phrases(list ...string) []string {
	out := make([]string, len(list))
	for i, p := range list {
		out[i] = " " + p + " "
	}
	return out
}

var (
	titleStopWords = map[string]bool{
		"the": true, "a": true, "an": true, "of": true, "and": true, "for": true, "in": true, "to": true,
		"version": true, // "Pokemon Red" is "Pokemon Red Version"
	}

	skipPhrases = phrases(
		// several games, or a price that isn't for one copy
		"lot", "lots", "bundle", "you pick", "u pick", "you choose", "pick your", "choose your",
		"pick and choose", "your choice", "console", "system bundle",
		// not the game
		"box only", "case only", "manual only", "manuals only", "cover only", "insert only", "artwork only",
		"empty box", "empty case", "case and manual only", "no game", "no disc", "no cartridge", "game not included",
		"replacement case", "replacement box", "replacement cover", "box art only", "cover art only",
		"strategy guide", "guide book", "soundtrack", "poster", "display case", "protector", "box protector",
		"digital code", "digital download", "download code", "code only", "dlc", "account",
		// not an original, or not working
		"repro", "reproduction", "reprint", "bootleg", "fan made", "custom", "homebrew", "aftermarket",
		"for parts", "parts only", "not working", "broken", "as is", "damaged", "demo", "not for resale",
		// graded and autographed copies
		"graded", "wata", "vga", "cgc", "psa", "ukg", "p1g",
		"signed", "autograph", "autographed", "signature", "numbered", "exclusive",
	)
	loosePhrases = phrases(
		"loose", "disc only", "discs only", "disk only", "disks only", "cart only", "cartridge only", "game only",
		"game disc only", "game cartridge only", "no box", "no case", "no manual", "no manuals", "no booklet",
		"without box", "without case", "without manual", "missing manual", "missing case", "missing box",
		"w o manual", "w o case", "w o box", "incomplete", "not complete", "generic case", "disc no case",
	)
	cartPhrases = phrases("cart", "cartridge")
	cibPhrases  = phrases(
		"cib", "complete", "boxed", "with box", "w box", "with case", "w case", "with manual", "w manual",
		"box and manual", "box manual", "case and manual", "case manual", "in box", "in case", "with original case",
		"with original box", "and case", "manual included", "and manual",
	)
	openedPhrases = phrases("opened", "open box", "unsealed", "not sealed", "no shrinkwrap", "no shrink wrap", "resealed")

	japanPhrases  = phrases("japan", "japanese", "jp", "jpn", "ntsc j", "japan import", "famicom", "super famicom")
	palPhrases    = phrases("pal", "european", "europe", "uk", "eu", "aus")
	importPhrases = phrases("import", "korean", "korea", "asian", "asia", "chinese", "german", "italian")
)

// withoutEdition drops the edition from a title. editionMatches compares it
// separately, since sellers write "GOTY" for "Game of the Year Edition".
func withoutEdition(raw []string) []string {
	text := strings.NewReplacer(" game of the year edition ", " ", " game of the year ", " ", " goty edition ", " ", " goty ", " ").Replace(pad(raw))
	words := strings.Fields(text)
	var out []string
	for i := 0; i < len(words); i++ {
		named := i+1 < len(words) && words[i+1] == "edition"
		if named && (knownEditions[words[i]] || words[i] == "collector") {
			i++
			continue
		}
		out = append(out, words[i])
	}
	if len(out) == 0 {
		return raw
	}
	return out
}

// editionsIn finds the special editions and budget reprints a name mentions.
func editionsIn(raw []string) map[string]bool {
	out := map[string]bool{}
	text := pad(raw)
	text = strings.NewReplacer(" limited run ", " ", " steel book ", " steelbook ").Replace(text)
	for phrase, name := range editionPhrases {
		if strings.Contains(text, phrase) {
			out[name] = true
		}
	}
	words := strings.Fields(text)
	for i, w := range words {
		if (w != "edition" && w != "ed") || i == 0 {
			continue
		}
		prev := words[i-1]
		if prev == "collector" {
			prev = "collectors"
		}
		if prev == "year" || plainEditions[prev] {
			continue
		}
		out[prev] = true
	}
	return out
}

var editionPhrases = map[string]string{
	" collectors ":           "collectors",
	" limited ":              "limited",
	" steelbook ":            "steelbook",
	" foil ":                 "foil",
	" deluxe edition ":       "deluxe",
	" goty ":                 "goty",
	" game of the year ":     "goty",
	" greatest hits ":        "greatest hits",
	" platinum hits ":        "platinum hits",
	" platinum family hits ": "platinum hits",
	" players choice ":       "players choice",
	" player choice ":        "players choice",
	" nintendo selects ":     "nintendo selects",
}

// knownEditions are words that mark a separate release of the same game.
var knownEditions = map[string]bool{
	"collectors": true, "limited": true, "special": true, "deluxe": true, "goty": true, "steelbook": true,
	"ultimate": true, "legendary": true, "anniversary": true, "definitive": true, "complete": true,
	"premium": true, "gold": true, "platinum": true, "enhanced": true, "royal": true,
}

// editionFiller words don't tell one release from another.
var editionFiller = map[string]bool{
	"edition": true, "ed": true, "version": true, "release": true, "case": true, "cover": true, "box": true,
	"art": true, "variant": true, "textured": true, "games": true, "print": true,
	"the": true, "a": true, "of": true, "with": true, "and": true, "in": true,
}

// colorWords are left out by many sellers when the edition has another name.
var colorWords = map[string]bool{
	"gold": true, "golden": true, "silver": true, "black": true, "white": true, "red": true, "blue": true, "green": true,
}

// plainEditions come before "edition" on ordinary copies.
var plainEditions = map[string]bool{
	"standard": true, "first": true, "1st": true, "original": true, "launch": true, "physical": true,
	"regular": true, "one": true, "1": true, "us": true, "usa": true, "english": true, "this": true,
	"label": true, "2": true, "switch": true, "retail": true,
}

type platformAlias struct {
	words []string
	key   string
}

var platformAliases = buildAliases(map[string][]string{
	"switch2": {"nintendo switch 2", "switch 2", "ns2"},
	"switch":  {"nintendo switch", "switch", "nsw"},
	"wiiu":    {"nintendo wii u", "wii u", "wiiu"},
	"wii":     {"nintendo wii", "wii"},
	"gc":      {"nintendo gamecube", "gamecube", "game cube", "gcn", "ngc", "gc"},
	"n64":     {"nintendo 64", "nintendo64", "n64"},
	"snes":    {"super nintendo entertainment system", "super nintendo", "super nes", "snes"},
	"nes":     {"nintendo entertainment system", "nes"},
	"sfc":     {"super famicom"},
	"fc":      {"family computer", "famicom"},
	"3ds":     {"new nintendo 3ds", "nintendo 3ds", "3ds", "2ds"},
	"ds":      {"nintendo ds", "nintendo dsi", "nds", "ds", "dsi"},
	"gba":     {"nintendo game boy advance", "game boy advance", "gameboy advance", "gba"},
	"gbc":     {"nintendo game boy color", "game boy color", "gameboy color", "gbc"},
	"gb":      {"nintendo game boy", "game boy", "gameboy", "gb"},
	"vb":      {"virtual boy"},
	"ps5":     {"playstation 5", "ps5", "ps 5"},
	"ps4":     {"playstation 4", "ps4", "ps 4"},
	"ps3":     {"playstation 3", "ps3", "ps 3"},
	"ps2":     {"playstation 2", "ps2", "ps 2"},
	"ps1":     {"playstation 1", "playstation one", "playstation", "ps1", "ps 1", "ps one", "psx", "psone"},
	"vita":    {"playstation vita", "ps vita", "psvita", "vita"},
	"psp":     {"playstation portable", "psp"},
	"xsx":     {"xbox series x s", "xbox series x", "xbox series s", "xbox series", "series x", "xsx"},
	"xone":    {"xbox one", "xb1", "xbone"},
	"x360":    {"xbox 360", "xbox360", "x360", "360"},
	"xbox":    {"original xbox", "xbox original", "xbox"},
	"genesis": {"sega mega drive genesis", "sega genesis", "sega mega drive", "genesis", "mega drive", "megadrive"},
	"segacd":  {"sega cd", "mega cd"},
	"32x":     {"sega 32x", "32x"},
	"saturn":  {"sega saturn", "saturn"},
	"dc":      {"sega dreamcast", "dreamcast"},
	"gg":      {"sega game gear", "game gear"},
	"sms":     {"sega master system", "master system"},
	"tg16":    {"turbografx 16 pc engine", "turbografx 16", "turbografx", "pc engine"},
	"2600":    {"atari 2600"},
	"5200":    {"atari 5200"},
	"7800":    {"atari 7800"},
	"jaguar":  {"atari jaguar"},
	"lynx":    {"atari lynx"},
	"neogeo":  {"neo geo"},
	"3do":     {"3do"},
	"pc":      {"pc microsoft windows", "windows pc", "pc", "windows", "pc cd rom", "pc dvd"},
})

// familyNames are also used loosely for their successors: "Sony PlayStation
// PS2" is a PS2 game, not a PS1 one.
var familyNames = map[string][]string{
	"ps1":    {"ps2", "ps3", "ps4", "ps5", "psp", "vita"},
	"xbox":   {"x360", "xone", "xsx"},
	"gb":     {"gba", "gbc"},
	"wii":    {"wiiu"},
	"nes":    {"snes"},
	"switch": {"switch2"},
}

func buildAliases(m map[string][]string) []platformAlias {
	var out []platformAlias
	for key, names := range m {
		for _, n := range names {
			out = append(out, platformAlias{strings.Fields(n), key})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i].words) != len(out[j].words) {
			return len(out[i].words) > len(out[j].words)
		}
		return strings.Join(out[i].words, " ") < strings.Join(out[j].words, " ")
	})
	return out
}

// findPlatforms returns the consoles named in raw and which tokens name them.
func findPlatforms(raw []string, masked []bool) (map[string]bool, []bool) {
	found := map[string]bool{}
	used := make([]bool, len(raw))
	for i := 0; i < len(raw); {
		n := 0
		for _, a := range platformAliases {
			if hasAt(raw, masked, i, a.words) {
				found[a.key] = true
				n = len(a.words)
				break
			}
		}
		for k := i; k < i+n; k++ {
			used[k] = true
		}
		if n == 0 {
			n = 1
		}
		i += n
	}
	for family, successors := range familyNames {
		for _, s := range successors {
			if found[s] {
				delete(found, family)
			}
		}
	}
	return found, used
}

func hasAt(raw []string, masked []bool, i int, words []string) bool {
	if i+len(words) > len(raw) {
		return false
	}
	for k, w := range words {
		if raw[i+k] != w || (masked != nil && masked[i+k]) {
			return false
		}
	}
	return true
}

func pickPlatform(found map[string]bool) string {
	keys := make([]string, 0, len(found))
	for k := range found {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys[0]
}

func tokens(s string) []string {
	s = strings.NewReplacer("'", "", "’", "", "&", " and ", "+", " and ").Replace(s)
	return strings.Fields(barcode.FoldName(s))
}

func canonTokens(raw []string) []string {
	out := make([]string, len(raw))
	for i, t := range raw {
		if n, ok := lateNumerals[t]; ok {
			out[i] = n
			continue
		}
		out[i] = barcode.CanonToken(t)
	}
	return out
}

var lateNumerals = map[string]string{
	"vii": "7", "viii": "8", "ix": "9", "x": "10", "xi": "11", "xii": "12", "xiii": "13", "xiv": "14", "xv": "15", "xvi": "16",
}

func isNumber(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func indexOf(list, sub []string) int {
	for i := 0; i+len(sub) <= len(list); i++ {
		if hasAt(list, nil, i, sub) {
			return i
		}
	}
	return -1
}

// maskTokens replaces masked words so phrases can't match across the gap.
func maskTokens(raw []string, masked []bool) []string {
	out := make([]string, len(raw))
	for i, t := range raw {
		if masked[i] {
			t = "|"
		}
		out[i] = t
	}
	return out
}

func pad(toks []string) string {
	return " " + strings.Join(toks, " ") + " "
}

func containsAny(s string, list []string) bool {
	for _, p := range list {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}
