package launchbox

import (
	"context"
	"regexp"
	"slices"
	"sort"
	"strings"

	"game-db/internal/barcode"
)

// platforms maps LaunchBox platform names to the names collectors use.
var platforms = []struct {
	name    string
	aliases []string
}{
	{"Nintendo Switch 2", []string{"switch 2"}},
	{"Nintendo Switch", []string{"switch"}},
	{"Nintendo 3DS", []string{"3ds", "new nintendo 3ds", "nintendo 2ds", "2ds"}},
	{"Nintendo DS", []string{"nds", "ds"}},
	{"Nintendo Wii U", []string{"wii u"}},
	{"Nintendo Wii", []string{"wii"}},
	{"Nintendo GameCube", []string{"gamecube", "game cube"}},
	{"Nintendo 64", []string{"n64"}},
	{"Super Nintendo Entertainment System", []string{"super nintendo", "snes", "super famicom"}},
	{"Nintendo Entertainment System", []string{"nes", "famicom", "family computer"}},
	{"Nintendo Game Boy Advance", []string{"game boy advance", "gba"}},
	{"Nintendo Game Boy Color", []string{"game boy color", "gbc"}},
	{"Nintendo Game Boy", []string{"game boy", "gb"}},
	{"Nintendo Virtual Boy", []string{"virtual boy"}},
	{"Sony Playstation 5", []string{"playstation 5", "ps5"}},
	{"Sony Playstation 4", []string{"playstation 4", "ps4"}},
	{"Sony Playstation 3", []string{"playstation 3", "ps3"}},
	{"Sony Playstation 2", []string{"playstation 2", "ps2"}},
	{"Sony Playstation Vita", []string{"playstation vita", "ps vita", "vita"}},
	{"Sony Playstation", []string{"playstation", "ps1", "psx", "playstation 1"}},
	{"Sony PSP", []string{"playstation portable", "psp", "sony playstation portable"}},
	{"Microsoft Xbox Series X/S", []string{"xbox series x s", "xbox series x", "xbox series s", "xbox series"}},
	{"Microsoft Xbox One", []string{"xbox one"}},
	{"Microsoft Xbox 360", []string{"xbox 360"}},
	{"Microsoft Xbox", []string{"xbox"}},
	{"Sega Genesis", []string{"genesis mega drive", "genesis", "mega drive", "sega mega drive", "sega mega drive genesis"}},
	{"Sega Game Gear", []string{"game gear"}},
	{"Sega Master System", []string{"master system", "sega master system mark iii"}},
	{"Sega CD", []string{"mega cd", "sega mega cd"}},
	{"Sega 32X", []string{"32x"}},
	{"Sega Saturn", []string{"saturn"}},
	{"Sega Dreamcast", []string{"dreamcast"}},
	{"Atari 2600", nil},
	{"Atari 7800", nil},
	{"Atari Lynx", []string{"lynx"}},
	{"Atari Jaguar", []string{"jaguar"}},
	{"NEC TurboGrafx-16", []string{"turbografx 16", "turbografx 16 pc engine", "pc engine"}},
	{"3DO Interactive Multiplayer", []string{"3do"}},
	{"Windows", []string{"pc", "pc microsoft windows", "microsoft windows"}},
}

// PlatformKey is one spelling for every name of a platform, or "" for one that
// LaunchBox art isn't used for.
func PlatformKey(name string) string {
	key := barcode.FoldName(name)
	for _, p := range platforms {
		full := barcode.FoldName(p.name)
		if key == full {
			return full
		}
		for _, a := range p.aliases {
			if key == a {
				return full
			}
		}
	}
	return ""
}

// nameKey makes titles comparable: case, accents, punctuation, articles, roman
// numerals, and a trailing "Version" don't matter.
func nameKey(title string) string { return strings.Join(nameWords(title), "") }

func nameWords(title string) []string {
	words := strings.Fields(barcode.FoldName(title))
	if n := len(words); n > 1 && words[n-1] == "version" {
		words = words[:n-1]
	}
	var out []string
	for _, w := range words {
		switch w {
		case "the", "a", "an", "and", "s":
			continue
		}
		w = barcode.CanonToken(w)
		// "IV-V-VI" is the same collection as "IV-VI".
		if n := len(out); n >= 2 && follows(out[n-2], out[n-1]) && follows(out[n-1], w) {
			out = out[:n-1]
			out = append(out, w)
			continue
		}
		out = append(out, w)
	}
	return out
}

// follows reports whether two words are digits in a row, such as "4" and "5".
func follows(a, b string) bool {
	return len(a) == 1 && len(b) == 1 && a[0] >= '0' && b[0] <= '9' && b[0] == a[0]+1
}

// SameName reports whether two titles name the same game.
func SameName(a, b string) bool {
	key := nameKey(a)
	return key != "" && key == nameKey(b)
}

// releaseOf reports whether name is title plus the name of an edition, such as
// "Control: Ultimate Edition" for "Control".
func releaseOf(name, title string) bool {
	long, short := nameWords(name), nameWords(title)
	if len(short) == 0 || len(long) <= len(short) || !slices.Equal(long[:len(short)], short) {
		return false
	}
	switch long[len(long)-1] {
	case "edition", "remastered", "remaster":
		return true
	}
	return false
}

var yearSuffix = regexp.MustCompile(`\s*\((19|20)\d\d\)$`)

// anniversary is the end of a rerelease's title, which LaunchBox often leaves out.
var anniversary = regexp.MustCompile(`(?i)[\s:–-]+\d+(st|nd|rd|th) anniversary edition$`)

// plainName drops what LaunchBox adds to tell apart games that share a title:
// "Resident Evil 4 (2023)" and "...: Nintendo Switch 2 Edition".
func plainName(name string) string {
	name = yearSuffix.ReplaceAllString(name, "")
	name = strings.TrimSuffix(name, "Nintendo Switch 2 Edition")
	return strings.TrimRight(name, " :-–")
}

// Front is one picture of a box front. Region is LaunchBox's name for it, such as
// "North America", or empty when nobody filled it in.
type Front struct {
	Game   string
	File   string
	Region string
	Kind   Kind
}

// Kind says how far a front can be trusted to show the real box.
type Kind int

const (
	Scan          Kind = iota
	Reconstructed      // a scan that somebody cleaned up
	Unverified         // mostly store pictures, but also covers people made
)

// regionOrder lists the box art that is right for a copy, best first. Art from
// any other region is left out, since showing it would be wrong. The empty name
// is art without a region.
func regionOrder(region string) []string {
	switch region {
	case "us":
		return []string{"North America", "United States", "", "World", "Canada"}
	case "eu":
		return []string{"United Kingdom", "Europe", "", "World"}
	case "jp":
		return []string{"Japan", "Asia"}
	case "au":
		return []string{"Australia", "Oceania", "New Zealand", "Europe", "United Kingdom"}
	case "other":
		return []string{"Asia", "World", ""}
	default:
		return []string{"North America", "United States", "World", "", "Europe", "United Kingdom"}
	}
}

// Find lists the fronts that fit a title in a region, best first. When the title
// isn't listed, but exactly one edition of it is, that edition's fronts are used.
// So are those under the plain name of a "20th Anniversary Edition".
func (c *Client) Find(ctx context.Context, title, platform, region string) ([]Front, error) {
	fronts, err := c.fronts(ctx, title, platform)
	if err != nil {
		return nil, err
	}
	if len(fronts) == 0 {
		if fronts, err = c.onlyRelease(ctx, title, platform); err != nil {
			return nil, err
		}
	}
	if short := anniversary.ReplaceAllString(title, ""); len(fronts) == 0 && short != title {
		if fronts, err = c.fronts(ctx, short, platform); err != nil {
			return nil, err
		}
	}
	var out []Front
	for _, kind := range []Kind{Scan, Reconstructed, Unverified} {
		for _, want := range regionOrder(region) {
			if kind != Scan && want == "" && region != "us" && region != "" {
				continue // these are nearly all American when they don't say
			}
			for _, f := range fronts {
				if f.Kind == kind && strings.EqualFold(f.Region, want) {
					out = append(out, f)
				}
			}
		}
	}
	return out, nil
}

// stableOrder ranks pictures of the same kind. The archive lists them in another
// order each time it is published. File names that begin with "r2_" are later
// uploads, which more often show a variant.
const stableOrder = `substr(f.file, 1, 3) = 'r2_', f.file`

// fronts lists the art of every game with this exact title, games whose main
// name matches first.
func (c *Client) fronts(ctx context.Context, title, platform string) ([]Front, error) {
	key, plat := nameKey(title), PlatformKey(platform)
	if key == "" || plat == "" {
		return nil, nil
	}
	return c.query(ctx, `
		SELECT g.name, f.file, f.region, f.kind
		FROM (SELECT game_id, MAX(main) AS main FROM names WHERE key = ? GROUP BY game_id) n
		JOIN games g ON g.id = n.game_id
		JOIN fronts f ON f.game_id = g.id
		WHERE g.platform = ?
		ORDER BY f.kind, n.main DESC, g.id, `+stableOrder, key, plat)
}

func (c *Client) onlyRelease(ctx context.Context, title, platform string) ([]Front, error) {
	key, plat := nameKey(title), PlatformKey(platform)
	if len(key) < 4 || plat == "" {
		return nil, nil
	}
	longer, err := c.query(ctx, `
		SELECT g.name, f.file, f.region, f.kind
		FROM (SELECT DISTINCT game_id FROM names WHERE key > ? AND key < ? || '~' AND main = 1) n
		JOIN games g ON g.id = n.game_id
		JOIN fronts f ON f.game_id = g.id
		WHERE g.platform = ?
		ORDER BY f.kind, g.id, `+stableOrder, key, key, plat)
	if err != nil {
		return nil, err
	}
	var out []Front
	for _, f := range longer {
		if !releaseOf(f.Game, title) {
			continue
		}
		if len(out) > 0 && !SameName(f.Game, out[0].Game) {
			return nil, nil
		}
		out = append(out, f)
	}
	return out, nil
}

// Search lists box fronts for a person to choose from, in every region. Exact
// titles come first, then titles that contain the query. The copy's own region
// leads within each game.
func (c *Client) Search(ctx context.Context, title, platform, region string, limit int) ([]Front, error) {
	out, err := c.fronts(ctx, title, platform)
	if err != nil {
		return nil, err
	}
	key, plat := nameKey(title), PlatformKey(platform)
	if len(key) >= 3 && plat != "" {
		more, err := c.query(ctx, `
			SELECT g.name, f.file, f.region, f.kind
			FROM (SELECT DISTINCT game_id FROM names WHERE key LIKE '%' || ? || '%') n
			JOIN games g ON g.id = n.game_id
			JOIN fronts f ON f.game_id = g.id
			WHERE g.platform = ?
			ORDER BY length(g.name), g.id, f.kind, `+stableOrder+`
			LIMIT ?`, key, plat, limit)
		if err != nil {
			return nil, err
		}
		out = append(out, more...)
	}
	rank := map[string]int{}
	for i, r := range regionOrder(region) {
		rank[strings.ToLower(r)] = i - 100
	}
	group := map[string]int{}
	seen := map[string]bool{}
	unique := out[:0]
	for _, f := range out {
		if seen[f.File] {
			continue
		}
		seen[f.File] = true
		if _, ok := group[f.Game]; !ok {
			group[f.Game] = len(group)
		}
		unique = append(unique, f)
	}
	sort.SliceStable(unique, func(i, j int) bool {
		a, b := unique[i], unique[j]
		if group[a.Game] != group[b.Game] {
			return group[a.Game] < group[b.Game]
		}
		return rank[strings.ToLower(a.Region)] < rank[strings.ToLower(b.Region)]
	})
	if len(unique) > limit {
		unique = unique[:limit]
	}
	return unique, nil
}

// Has reports whether file is a box front in the index.
func (c *Client) Has(ctx context.Context, file string) (bool, error) {
	found, err := c.query(ctx, `
		SELECT g.name, f.file, f.region, f.kind FROM fronts f JOIN games g ON g.id = f.game_id
		WHERE f.file = ? LIMIT 1`, file)
	return len(found) > 0, err
}

func (c *Client) query(ctx context.Context, q string, args ...any) ([]Front, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.db == nil {
		return nil, nil
	}
	rows, err := c.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Front
	for rows.Next() {
		var f Front
		if err := rows.Scan(&f.Game, &f.File, &f.Region, &f.Kind); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
