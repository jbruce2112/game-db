package tmdb

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"game-db/internal/model"
)

// Kinds of Match.
const (
	KindFilm = "movie"
	KindSet  = "set"
	KindShow = "tv"
)

// Match is something that a search found.
type Match struct {
	// ID is "movie/603", "collection/2344" or "tv/1396". Only the first can be
	// saved with an item as it is; the others stand for several films or seasons.
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Title    string `json:"title"`
	Released string `json:"released"`
	Overview string `json:"overview"`
	// PosterURL is a small picture, or empty.
	PosterURL string `json:"poster_url"`
	// Votes is how many people rated it, which tells the film that everybody
	// knows from others of its name. Sets have none.
	Votes int `json:"-"`
	// OtherTitle is the title in the original language.
	OtherTitle string `json:"-"`
}

type rawResult struct {
	ID            int    `json:"id"`
	Title         string `json:"title"`
	Name          string `json:"name"`
	OriginalTitle string `json:"original_title"`
	OriginalName  string `json:"original_name"`
	Released      string `json:"release_date"`
	FirstAired    string `json:"first_air_date"`
	Overview      string `json:"overview"`
	Poster        string `json:"poster_path"`
	Votes         int    `json:"vote_count"`
}

// Films searches for films by title. A year narrows it; 0 means any.
func (c *Client) Films(ctx context.Context, title string, year int) ([]Match, error) {
	params := url.Values{"query": {title}, "include_adult": {"false"}}
	if year > 0 {
		params.Set("year", strconv.Itoa(year))
	}
	return c.search(ctx, "/search/movie", KindFilm, "movie/", params)
}

// Sets searches for series of films, such as "The Matrix Collection".
func (c *Client) Sets(ctx context.Context, title string) ([]Match, error) {
	return c.search(ctx, "/search/collection", KindSet, "collection/", url.Values{"query": {title}, "include_adult": {"false"}})
}

// Shows searches for TV shows by title.
func (c *Client) Shows(ctx context.Context, title string) ([]Match, error) {
	return c.search(ctx, "/search/tv", KindShow, "tv/", url.Values{"query": {title}, "include_adult": {"false"}})
}

func (c *Client) search(ctx context.Context, path, kind, prefix string, params url.Values) ([]Match, error) {
	var res struct {
		Results []rawResult `json:"results"`
	}
	if err := c.get(ctx, path, params, &res); err != nil {
		return nil, err
	}
	out := []Match{}
	for _, r := range res.Results {
		out = append(out, Match{
			ID: prefix + strconv.Itoa(r.ID), Kind: kind, Title: r.Title + r.Name, OtherTitle: r.OriginalTitle + r.OriginalName,
			Released: r.Released + r.FirstAired, Overview: r.Overview, PosterURL: c.PosterURL(r.Poster), Votes: r.Votes,
		})
	}
	return out, nil
}

// Part is one film of a set or one season of a show, to tick off.
type Part struct {
	// Number is the film's id, or the season's number.
	Number    int    `json:"number"`
	Title     string `json:"title"`
	Released  string `json:"released"`
	Episodes  int    `json:"episodes,omitempty"`
	PosterURL string `json:"poster_url"`
}

// Parts is what a set or show consists of. Prefix and the numbers of the parts in
// a box, with commas between them, make the id to save.
type Parts struct {
	Prefix string `json:"prefix"`
	Title  string `json:"title"`
	Parts  []Part `json:"parts"`
}

type rawShow struct {
	Name    string `json:"name"`
	Poster  string `json:"poster_path"`
	Seasons []struct {
		Number   int    `json:"season_number"`
		Name     string `json:"name"`
		Aired    string `json:"air_date"`
		Episodes int    `json:"episode_count"`
		Overview string `json:"overview"`
		Poster   string `json:"poster_path"`
	} `json:"seasons"`
	Creators []struct {
		Name string `json:"name"`
	} `json:"created_by"`
}

// Parts lists the films of a set ("collection/2344") or the seasons of a show
// ("tv/1396").
func (c *Client) Parts(ctx context.Context, id string) (Parts, error) {
	kind, num, _ := strings.Cut(id, "/")
	n, err := strconv.Atoi(num)
	if err != nil || n <= 0 {
		return Parts{}, ErrNotFound
	}
	switch kind {
	case "collection":
		var raw struct {
			Name  string      `json:"name"`
			Parts []rawResult `json:"parts"`
		}
		if err := c.get(ctx, fmt.Sprintf("/collection/%d", n), nil, &raw); err != nil {
			return Parts{}, err
		}
		out := Parts{Prefix: "movie/", Title: raw.Name, Parts: []Part{}}
		for _, r := range raw.Parts {
			// Without a date it hasn't come out, so it isn't in a box either.
			if r.Released != "" {
				out.Parts = append(out.Parts, Part{Number: r.ID, Title: r.Title, Released: r.Released, PosterURL: c.PosterURL(r.Poster)})
			}
		}
		sortByDate(out.Parts)
		return out, nil
	case "tv":
		var raw rawShow
		if err := c.get(ctx, fmt.Sprintf("/tv/%d", n), nil, &raw); err != nil {
			return Parts{}, err
		}
		out := Parts{Prefix: fmt.Sprintf("tv/%d/", n), Title: raw.Name, Parts: []Part{}}
		for _, s := range raw.Seasons {
			out.Parts = append(out.Parts, Part{Number: s.Number, Title: s.Name, Released: s.Aired, Episodes: s.Episodes, PosterURL: c.PosterURL(s.Poster)})
		}
		return out, nil
	}
	return Parts{}, ErrNotFound
}

func sortByDate(parts []Part) {
	for i := 1; i < len(parts); i++ {
		for j := i; j > 0 && parts[j].Released < parts[j-1].Released; j-- {
			parts[j], parts[j-1] = parts[j-1], parts[j]
		}
	}
}

// Contents gets the films or seasons that ref names. Those TMDB no longer has are
// left out; ErrNotFound means that it has none of them.
func (c *Client) Contents(ctx context.Context, ref Ref) ([]model.Film, error) {
	var out []model.Film
	if ref.Show != 0 {
		var raw rawShow
		if err := c.get(ctx, fmt.Sprintf("/tv/%d", ref.Show), nil, &raw); err != nil {
			return nil, err
		}
		var by []string
		for _, p := range raw.Creators {
			by = append(by, p.Name)
		}
		for _, want := range ref.Seasons {
			for _, s := range raw.Seasons {
				if s.Number != want {
					continue
				}
				poster := s.Poster
				if poster == "" {
					poster = raw.Poster
				}
				number := want
				out = append(out, model.Film{ID: want, Title: raw.Name + ": " + s.Name, Released: s.Aired, Season: &number,
					Episodes: s.Episodes, Creator: strings.Join(by, ", "), Overview: s.Overview, Poster: poster})
			}
		}
	}
	for _, id := range ref.Films {
		var raw struct {
			rawResult
			Runtime int `json:"runtime"`
			Credits struct {
				Crew []struct {
					Name string `json:"name"`
					Job  string `json:"job"`
				} `json:"crew"`
			} `json:"credits"`
		}
		err := c.get(ctx, fmt.Sprintf("/movie/%d", id), url.Values{"append_to_response": {"credits"}}, &raw)
		if err == ErrNotFound {
			continue
		}
		if err != nil {
			return nil, err
		}
		var by []string
		for _, p := range raw.Credits.Crew {
			if p.Job == "Director" {
				by = append(by, p.Name)
			}
		}
		out = append(out, model.Film{ID: id, Title: raw.Title, Released: raw.Released, Minutes: raw.Runtime,
			Director: strings.Join(by, ", "), Overview: raw.Overview, Poster: raw.Poster})
	}
	if len(out) == 0 {
		return nil, ErrNotFound
	}
	return out, nil
}
