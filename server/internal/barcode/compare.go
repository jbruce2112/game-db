package barcode

import (
	"sort"
	"strconv"
	"strings"
)

// consolePhrases maps folded names of a console to one key.
var consolePhrases = map[string]string{
	"nintendo switch 2": "switch2", "switch 2": "switch2", "nintendo switch2": "switch2", "switch2": "switch2", "nsw2": "switch2",
	"nintendo switch": "switch", "switch": "switch",
	"nintendo 64": "n64", "n64": "n64",
	"nintendo gamecube": "gamecube", "gamecube": "gamecube", "game cube": "gamecube",
	"nintendo wii u": "wiiu", "wii u": "wiiu",
	"nintendo wii": "wii", "wii": "wii",
	"nintendo 3ds": "3ds", "3ds": "3ds",
	"nintendo ds": "ds", "nds": "ds",
	"game boy advance": "gba", "gameboy advance": "gba", "gba": "gba",
	"game boy color": "gbc", "gameboy color": "gbc", "gbc": "gbc",
	"game boy": "gameboy", "gameboy": "gameboy",
	"super nintendo entertainment system": "snes", "super nintendo": "snes", "snes": "snes",
	"nintendo entertainment system": "nes", "nes": "nes",
	"playstation 5": "ps5", "ps5": "ps5",
	"playstation 4": "ps4", "ps4": "ps4",
	"playstation 3": "ps3", "ps3": "ps3",
	"playstation 2": "ps2", "ps2": "ps2",
	"playstation vita": "vita", "ps vita": "vita", "psvita": "vita",
	"playstation portable": "psp", "psp": "psp",
	"playstation 1": "playstation", "playstation": "playstation", "ps1": "playstation", "psx": "playstation", "psone": "playstation",
	"xbox series x s": "xboxseries", "xbox series x": "xboxseries", "xbox series s": "xboxseries", "xbox series": "xboxseries",
	"xbox one": "xboxone", "xbox 360": "xbox360", "xbox": "xbox",
	"sega genesis": "genesis", "genesis": "genesis", "sega mega drive": "genesis", "mega drive": "genesis", "megadrive": "genesis",
	"sega game gear": "gamegear", "game gear": "gamegear",
	"sega saturn": "saturn", "sega dreamcast": "dreamcast", "dreamcast": "dreamcast",
	"pc": "pc", "pc dvd": "pc", "pc cd rom": "pc", "pc cd": "pc", "windows": "pc",
	"pc microsoft windows": "pc", "microsoft windows": "pc",
}

// vagueConsoles are names that sellers also use for the later consoles listed.
var vagueConsoles = map[string][]string{
	"playstation": {"ps2", "ps3", "ps4", "ps5", "vita", "psp"},
	"xbox":        {"xbox360", "xboxone", "xboxseries"},
	"gameboy":     {"gbc", "gba"},
	"switch":      {"switch2"},
}

var consoleWords = func() [][]string {
	out := make([][]string, 0, len(consolePhrases))
	for p := range consolePhrases {
		out = append(out, strings.Fields(p))
	}
	sort.Slice(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	return out
}()

// splitConsoles separates the consoles named in s from its other words.
func splitConsoles(s string) (consoles map[string]bool, rest []string) {
	consoles = map[string]bool{}
	words := strings.Fields(foldName(s))
next:
	for i := 0; i < len(words); {
		for _, p := range consoleWords {
			if i+len(p) <= len(words) && equalWords(words[i:i+len(p)], p) {
				consoles[consolePhrases[strings.Join(p, " ")]] = true
				i += len(p)
				continue next
			}
		}
		rest = append(rest, words[i])
		i++
	}
	return consoles, rest
}

func equalWords(a, b []string) bool {
	for i := range b {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

const (
	OtherPlatform = "platform"
	OtherTitle    = "title"
)

// Mismatch reports whether a product listing seems to be for another console or
// another game than the copy its barcode is on. It is "" when they agree or the
// listing is too vague to tell.
func Mismatch(title, platform, product string) string {
	listed, words := splitConsoles(product)
	owned, _ := splitConsoles(platform)
	if len(listed) > 0 && len(owned) > 0 && !sameConsole(owned, listed) {
		return OtherPlatform
	}
	_, want := splitConsoles(title)
	if len(want) == 0 || !latin(words) || !latin(want) {
		return ""
	}
	if otherNumber(want, words) {
		return OtherTitle
	}
	a, b := strings.Join(want, ""), strings.Join(words, "")
	if len(a) >= 4 && strings.Contains(b, a) || len(b) >= 4 && strings.Contains(a, b) {
		return ""
	}
	query := SearchQuery(strings.Join(words, " "))
	name := strings.Join(want, " ")
	if TokenCoverage(name, strings.Join(words, " ")) < 0.6 && TokenCoverage(query, name) < 0.6 {
		return OtherTitle
	}
	return ""
}

func sameConsole(owned, listed map[string]bool) bool {
	for c := range listed {
		if owned[c] {
			return true
		}
		for _, later := range vagueConsoles[c] {
			if owned[later] {
				return true
			}
		}
	}
	return false
}

// latin reports whether words has enough Latin letters to compare; Japanese
// listings can't be matched against an English title.
func latin(words []string) bool {
	n, other := 0, 0
	for _, r := range strings.Join(words, "") {
		if r < 0x250 {
			n++
		} else {
			other++
		}
	}
	return n > 1 && n > other
}

// otherNumber spots a different entry of a series, such as "Portal 2" for "Portal".
func otherNumber(want, listed []string) bool {
	mine, theirs := numbers(want), numbers(listed)
	if len(mine) > 0 && len(theirs) > 0 {
		for n := range mine {
			if theirs[n] {
				return false
			}
		}
		return true
	}
	if len(mine) > 0 {
		return false
	}
	// The listing may hold unrelated numbers, so only one right after the title counts.
	for i := 0; i+len(want) < len(listed); i++ {
		if equalWords(listed[i:i+len(want)], want) {
			n := seriesNumber(listed[i+len(want)])
			return n >= 2 && n <= 30
		}
	}
	return false
}

func numbers(words []string) map[int]bool {
	out := map[int]bool{}
	for _, w := range words {
		// Listings often leave out a first entry's number.
		if n := seriesNumber(w); n >= 2 && n < 2100 {
			out[n] = true
		}
	}
	return out
}

// "x" and "v" are left out: they are more often a name or "versus".
var romanNumbers = map[string]int{
	"ii": 2, "iii": 3, "iv": 4, "vi": 6, "vii": 7, "viii": 8, "ix": 9, "xi": 11,
	"xii": 12, "xiii": 13, "xiv": 14, "xv": 15, "xvi": 16,
}

func seriesNumber(w string) int {
	if n, ok := romanNumbers[w]; ok {
		return n
	}
	if len(w) == 4 && strings.HasPrefix(w, "2k") {
		w = "20" + w[2:]
	}
	n, err := strconv.Atoi(w)
	if err != nil {
		return 0
	}
	return n
}

var regionPhrases = []struct{ phrase, region string }{
	{"pal", "eu"}, {"eu version", "eu"}, {"uk version", "eu"}, {"european version", "eu"}, {"uk import", "eu"},
	{"japan import", "jp"}, {"japanese import", "jp"}, {"japan version", "jp"}, {"japanese version", "jp"}, {"ntsc j", "jp"},
	{"us version", "us"}, {"usa version", "us"}, {"ntsc u", "us"},
	{"australian version", "au"},
}

// RegionNamed is the region a product listing states, if any.
func RegionNamed(product string) string {
	text := " " + foldName(product) + " "
	for _, p := range regionPhrases {
		if strings.Contains(text, " "+p.phrase+" ") {
			return p.region
		}
	}
	return ""
}

var consoleMakers = map[string]bool{"sony": true, "nintendo": true, "sega": true, "microsoft": true}

// ConsoleKey is equal for two platform names that mean the same console, however
// they are spelled ("PS5", "Playstation 5").
func ConsoleKey(platform string) string {
	compact := CompactName(platform)
	for p, console := range consolePhrases {
		if strings.ReplaceAll(p, " ", "") == compact {
			return console
		}
	}
	consoles, rest := splitConsoles(platform)
	if len(consoles) != 1 {
		return compact
	}
	for _, w := range rest {
		if !consoleMakers[w] {
			return compact
		}
	}
	for c := range consoles {
		return c
	}
	return compact
}

// SameSpelling reports whether two names differ only in capitals, spacing, or
// punctuation.
func SameSpelling(a, b string) bool { return CompactName(a) == CompactName(b) }

// ConsoleName is the usual spelling of a well-known console, or "".
func ConsoleName(platform string) string {
	key := ConsoleKey(platform)
	if key == "xboxseries" {
		return "Xbox Series X|S"
	}
	for _, name := range platformPretty {
		if ConsoleKey(name) == key {
			return name
		}
	}
	return ""
}

// OtherEntry reports whether title seems to be another entry of the series than
// name is, such as "Tomb Raider IV" for "Tomb Raider".
func OtherEntry(name, title string) bool {
	return otherNumber(strings.Fields(foldName(name)), strings.Fields(foldName(title)))
}

// BetterTitle is what to call a copy whose title came from a shop's listing, or
// "" when its title is fine. matched is the name of the IGDB entry it was linked
// to, if known.
func BetterTitle(title, product, matched string) string {
	listed := tokenSet(product)
	for t := range tokenSet(title) {
		if _, ok := listed[t]; !ok {
			return "" // typed by hand
		}
	}
	if matched != "" {
		have := tokenSet(spellRange(title))
		inTitle := true
		for t := range tokenSet(matched) {
			if _, ok := have[t]; !ok {
				inTitle = false
			}
		}
		// The match may only shorten the title, not turn it into another game.
		if inTitle && !SameSpelling(matched, title) && !OtherEntry(matched, title) {
			return matched
		}
	}
	if short := StripPublisher(title); !SameSpelling(short, title) {
		return short
	}
	return ""
}
