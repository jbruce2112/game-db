package model

import (
	"encoding/json"
	"time"
)

// MovieDetails is what a movie's details hold. Clients may add other keys, which
// are kept.
type MovieDetails struct {
	// Released, Director and DiscRegion are typed by hand. What a catalog says is
	// only in Films.
	Released   string `json:"released,omitempty"`
	Director   string `json:"director,omitempty"`
	DiscRegion string `json:"disc_region,omitempty"`
	// Films are the films or TV seasons in the box, from the catalog.
	Films []Film `json:"films,omitempty"`
	// FilmsAt is when they were fetched. A catalog may limit how long to keep them.
	FilmsAt string `json:"films_at,omitempty"`
}

// Film is one film, or one season of a show.
type Film struct {
	// ID is the film's in the catalog, or the season's number.
	ID       int    `json:"id"`
	Title    string `json:"title"`
	Released string `json:"released,omitempty"`
	Minutes  int    `json:"minutes,omitempty"`
	Director string `json:"director,omitempty"`
	// Season is set for a season of a show, where 0 is the specials.
	Season   *int   `json:"season,omitempty"`
	Episodes int    `json:"episodes,omitempty"`
	Creator  string `json:"creator,omitempty"`
	Overview string `json:"overview,omitempty"`
	// Poster is the picture's path in the catalog.
	Poster string `json:"poster,omitempty"`
}

// Movie reads an item's details. Anything unreadable is left out.
func (it Item) Movie() MovieDetails {
	var d MovieDetails
	if json.Unmarshal(it.Details, &d) != nil {
		return MovieDetails{}
	}
	return d
}

// FilmsAge is how long ago the films were fetched.
func (d MovieDetails) FilmsAge(now time.Time) time.Duration {
	at, err := ParseTime(d.FilmsAt)
	if err != nil {
		return now.Sub(time.Time{})
	}
	return now.Sub(at)
}
