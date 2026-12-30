package musicbrainz

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	minSuggestText = 3
	maxSuggestions = 8
	suggestAge     = 24 * time.Hour
	maxSuggestKept = 500
)

// Album is an album in general, whatever its pressings.
type Album struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Artist string `json:"artist"`
	// Released is when it first came out: a year, a month, or a day.
	Released string `json:"released"`
	// Type is such as "Album", "Single" or "Live". It may be empty.
	Type string `json:"type"`
	// CoverURL is a small picture, which may not exist.
	CoverURL string `json:"cover_url"`
}

type rawGroup struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Released  string   `json:"first-release-date"`
	Primary   string   `json:"primary-type"`
	Secondary []string `json:"secondary-types"`
	Count     int      `json:"count"`
	Credit    credit   `json:"artist-credit"`
}

type suggestion struct {
	albums []Album
	at     time.Time
}

// Suggest finds the albums that somebody may be typing the title or artist of,
// best known first. The last word may be unfinished.
func (c *Client) Suggest(ctx context.Context, text string) ([]Album, error) {
	text = strings.ToLower(strings.Join(strings.Fields(text), " "))
	q := suggestQuery(text)
	if q == "" {
		return []Album{}, nil
	}
	c.mu.Lock()
	kept, ok := c.suggested[text]
	c.mu.Unlock()
	if ok && time.Since(kept.at) < suggestAge {
		return kept.albums, nil
	}

	var res struct {
		Groups []rawGroup `json:"release-groups"`
	}
	if err := c.get(ctx, "/release-group", url.Values{"query": {q}, "limit": {"50"}}, &res); err != nil {
		return nil, err
	}
	// The more pressings an album has, the likelier it is on a shelf.
	slices.SortStableFunc(res.Groups, func(a, b rawGroup) int { return b.Count - a.Count })
	out := []Album{}
	for _, g := range res.Groups[:min(len(res.Groups), maxSuggestions)] {
		kind := g.Primary
		if len(g.Secondary) > 0 {
			kind = g.Secondary[0]
		}
		out = append(out, Album{ID: g.ID, Title: g.Title, Artist: g.Credit.name(), Released: g.Released, Type: kind,
			CoverURL: c.CoverURL + "/release-group/" + g.ID + "/front-250"})
	}

	c.mu.Lock()
	if c.suggested == nil || len(c.suggested) >= maxSuggestKept {
		c.suggested = map[string]suggestion{}
	}
	c.suggested[text] = suggestion{out, time.Now()}
	c.mu.Unlock()
	return out, nil
}

// suggestQuery is empty when there is too little to go by.
func suggestQuery(text string) string {
	letters := 0
	for _, r := range text {
		if isWordRune(r) {
			letters++
		}
	}
	if letters < minSuggestText {
		return ""
	}
	var words []string
	fields := strings.Fields(text)
	for i, w := range fields {
		if w == "and" || !strings.ContainsFunc(w, isWordRune) {
			continue // "Simon & Garfunkel" is also "Simon and Garfunkel"
		}
		forms := []string{quoted(w)}
		if s := strings.TrimSuffix(w, "s"); s != w && len(s) > 2 && !strings.ContainsAny(w, "'’") {
			forms = append(forms, quoted(s+"'s")) // "whats" for "What's"
		}
		if i == len(fields)-1 && !strings.ContainsFunc(w, func(r rune) bool { return !isWordRune(r) }) {
			forms = append(forms, w+"*")
		}
		any := "(" + strings.Join(forms, " OR ") + ")"
		words = append(words, "(releasegroup:"+any+" OR artist:"+any+")")
	}
	if len(words) == 0 {
		return ""
	}
	// Only so many come back, and short titles first, so the ones with many
	// pressings are moved up.
	return "+(" + strings.Join(words, " AND ") + ") releases:[5 TO 999]^4 releases:[20 TO 999]^4"
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) }
