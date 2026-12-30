package musicbrainz

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"game-db/internal/model"
)

// Release is one pressing of an album.
type Release struct {
	ID         string `json:"id"`
	GroupID    string `json:"-"`
	Title      string `json:"title"`
	Artist     string `json:"artist"`
	ArtistSort string `json:"artist_sort"`
	// Date is as exact as MusicBrainz has it: a year, a month, or a day.
	Date          string `json:"date"`
	FirstReleased string `json:"-"`
	Country       string `json:"country"`
	Label         string `json:"label"`
	CatalogNumber string `json:"catalog_number"`
	Barcode       string `json:"barcode"`
	// Format is how the library names it, such as "Vinyl".
	Format string `json:"format"`
	// Media is what is in the package, such as `2 × 12" Vinyl`.
	Media string `json:"media"`
	// Note tells pressings apart that are otherwise alike.
	Note    string `json:"note"`
	Tracks  int    `json:"tracks"`
	Edition string `json:"edition"`
	Region  string `json:"region"`
	// CoverURL and AlbumCoverURL are small pictures of this pressing and of the
	// album in general. Either may not exist.
	CoverURL      string            `json:"cover_url"`
	AlbumCoverURL string            `json:"album_cover_url"`
	Discs         []model.AlbumDisc `json:"-"`
}

// Details is what the library keeps about an album besides its common fields.
func (r Release) Details() model.AlbumDetails {
	return model.AlbumDetails{
		Artist: r.Artist, ArtistSort: r.ArtistSort, Released: r.Date, FirstReleased: r.FirstReleased,
		Country: r.Country, Label: r.Label, CatalogNumber: r.CatalogNumber, Media: r.Media, Pressing: r.Note,
		Discs: r.Discs,
	}
}

type credit []struct {
	Name       string `json:"name"`
	JoinPhrase string `json:"joinphrase"`
	Artist     struct {
		SortName string `json:"sort-name"`
	} `json:"artist"`
}

func (c credit) name() string {
	var b strings.Builder
	for _, a := range c {
		b.WriteString(a.Name + a.JoinPhrase)
	}
	return strings.TrimSpace(b.String())
}

func (c credit) sortName() string {
	var b strings.Builder
	for _, a := range c {
		b.WriteString(a.Artist.SortName + a.JoinPhrase)
	}
	return strings.TrimSpace(b.String())
}

type rawRelease struct {
	ID             string `json:"id"`
	Title          string `json:"title"`
	Status         string `json:"status"`
	Disambiguation string `json:"disambiguation"`
	Date           string `json:"date"`
	Country        string `json:"country"`
	Barcode        string `json:"barcode"`
	Credit         credit `json:"artist-credit"`
	Group          struct {
		ID    string `json:"id"`
		First string `json:"first-release-date"`
	} `json:"release-group"`
	Labels []struct {
		CatalogNumber string `json:"catalog-number"`
		Label         *struct {
			Name string `json:"name"`
		} `json:"label"`
	} `json:"label-info"`
	Media []struct {
		Format     string `json:"format"`
		Title      string `json:"title"`
		TrackCount int    `json:"track-count"`
		Tracks     []struct {
			Number string `json:"number"`
			Title  string `json:"title"`
			Length int    `json:"length"`
			Credit credit `json:"artist-credit"`
		} `json:"tracks"`
	} `json:"media"`
}

// owned reports whether it is something to have on a shelf: not a download, and
// not a translated track list, which MusicBrainz keeps as a release of its own.
func (r rawRelease) owned() bool {
	if r.Status == "Pseudo-Release" {
		return false
	}
	for _, m := range r.Media {
		if m.Format != "Digital Media" {
			return true
		}
	}
	return len(r.Media) == 0
}

func (r rawRelease) release(covers string) Release {
	out := Release{
		ID: r.ID, GroupID: r.Group.ID, Title: r.Title, Artist: r.Credit.name(), ArtistSort: r.Credit.sortName(),
		Date: r.Date, FirstReleased: r.Group.First, Country: r.Country, Barcode: r.Barcode, Note: r.Disambiguation,
		Edition: edition(r.Disambiguation), Region: region(r.Country),
		CoverURL: covers + "/release/" + r.ID + "/front-250",
	}
	if r.Group.ID != "" {
		out.AlbumCoverURL = covers + "/release-group/" + r.Group.ID + "/front-250"
	}
	var labels, numbers, formats []string
	add := func(list *[]string, s string) {
		if s = strings.TrimSpace(s); s != "" && s != "[none]" && !slices.Contains(*list, s) {
			*list = append(*list, s)
		}
	}
	for _, l := range r.Labels {
		if l.Label != nil {
			add(&labels, l.Label.Name)
		}
		add(&numbers, l.CatalogNumber)
	}
	out.Label, out.CatalogNumber = strings.Join(labels, ", "), strings.Join(numbers, ", ")

	counts := map[string]int{}
	for _, m := range r.Media {
		add(&formats, m.Format)
		counts[strings.TrimSpace(m.Format)]++
		out.Tracks += m.TrackCount
		disc := model.AlbumDisc{Format: m.Format, Title: m.Title}
		for _, t := range m.Tracks {
			track := model.AlbumTrack{Number: t.Number, Title: t.Title, Seconds: (t.Length + 500) / 1000}
			if by := t.Credit.name(); by != "" && by != out.Artist {
				track.Artist = by
			}
			disc.Tracks = append(disc.Tracks, track)
		}
		if len(disc.Tracks) > 0 {
			out.Discs = append(out.Discs, disc)
		}
	}
	for i, f := range formats {
		if i == 0 {
			out.Format = format(f)
		}
		if n := counts[f]; n > 1 {
			formats[i] = fmt.Sprintf("%d × %s", n, f)
		}
	}
	out.Media = strings.Join(formats, " + ")
	return out
}

// format is the shelf that a MusicBrainz format belongs on.
func format(f string) string {
	switch {
	case strings.Contains(f, "Vinyl"):
		return "Vinyl"
	case strings.Contains(f, "SACD"):
		return "SACD"
	case strings.Contains(f, "Cassette"):
		return "Cassette"
	case strings.HasSuffix(f, "CD") && f != "VCD" && f != "SVCD", f == "CD-R":
		return "CD"
	}
	return f
}

var editionWords = regexp.MustCompile(`(?i)\b(edition|deluxe|remaster(ed)?|anniversary|expanded|limited)\b`)

// edition picks out the notes that name an edition. Most are about small
// differences in print, which don't belong in the album's name.
func edition(note string) string {
	if !editionWords.MatchString(note) || len(note) > 60 {
		return ""
	}
	return strings.ToUpper(note[:1]) + note[1:]
}

var europe = strings.Fields("XE GB IE DE FR IT ES PT NL BE LU AT CH SE NO DK FI IS PL CZ SK HU GR RO BG HR SI RS EE LV LT CY MT UA XC")

// region is the library's name for a country, or empty when it isn't known.
func region(country string) string {
	switch {
	case country == "":
		return ""
	case country == "US" || country == "JP" || country == "AU":
		return strings.ToLower(country)
	case slices.Contains(europe, country):
		return "eu"
	}
	return "other"
}

// sortPressings puts US pressings first, then dated ones from old to new.
func sortPressings(list []Release) {
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if us := a.Country == "US"; us != (b.Country == "US") {
			return us
		}
		if (a.Date == "") != (b.Date == "") {
			return a.Date != ""
		}
		return a.Date < b.Date
	})
}
