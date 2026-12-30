package model

import (
	"encoding/json"
	"strings"
)

// AlbumDetails is what an album's details hold. Clients may add other keys,
// which are kept.
type AlbumDetails struct {
	Artist string `json:"artist,omitempty"`
	// ArtistSort is the name to sort under, such as "Bowie, David".
	ArtistSort    string `json:"artist_sort,omitempty"`
	Released      string `json:"released,omitempty"`
	FirstReleased string `json:"first_released,omitempty"`
	Country       string `json:"country,omitempty"`
	Label         string `json:"label,omitempty"`
	CatalogNumber string `json:"catalog_number,omitempty"`
	// Media is what is in the package, such as `2 × 12" Vinyl`.
	Media string `json:"media,omitempty"`
	// Pressing is a note that tells this pressing from others like it.
	Pressing string      `json:"pressing,omitempty"`
	Discs    []AlbumDisc `json:"discs,omitempty"`
}

type AlbumDisc struct {
	Format string       `json:"format,omitempty"`
	Title  string       `json:"title,omitempty"`
	Tracks []AlbumTrack `json:"tracks"`
}

type AlbumTrack struct {
	// Number is as printed, such as "A1" on a record.
	Number  string `json:"number"`
	Title   string `json:"title"`
	Seconds int    `json:"seconds,omitempty"`
	// Artist is set when it isn't the album's.
	Artist string `json:"artist,omitempty"`
}

// Album reads an item's details. Anything unreadable is left out.
func (it Item) Album() AlbumDetails {
	var d AlbumDetails
	if json.Unmarshal(it.Details, &d) != nil {
		// One odd field shouldn't hide the artist.
		var artist struct {
			Artist string `json:"artist"`
		}
		_ = json.Unmarshal(it.Details, &artist)
		return AlbumDetails{Artist: artist.Artist}
	}
	return d
}

type object = map[string]json.RawMessage

// MergeDetails puts the keys of changes into details. An empty value (null or
// "") removes its key.
func MergeDetails(details, changes json.RawMessage) json.RawMessage {
	out, add := object{}, object{}
	_ = json.Unmarshal(details, &out)
	_ = json.Unmarshal(changes, &add)
	for k, v := range add {
		if s := strings.TrimSpace(string(v)); s == "null" || s == `""` {
			delete(out, k)
		} else {
			out[k] = v
		}
	}
	return encode(out)
}

// FillDetails adds the keys of found that details doesn't have, so that what was
// typed by hand stays.
func FillDetails(details, found json.RawMessage) json.RawMessage {
	out, add := object{}, object{}
	_ = json.Unmarshal(details, &out)
	_ = json.Unmarshal(found, &add)
	for k, v := range add {
		if _, ok := out[k]; !ok {
			out[k] = v
		}
	}
	return encode(out)
}

func encode(o object) json.RawMessage {
	if len(o) == 0 {
		return nil
	}
	raw, _ := json.Marshal(o)
	return raw
}
