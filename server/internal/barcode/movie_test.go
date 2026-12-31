package barcode

import (
	"slices"
	"testing"
)

// The first ones are how UPCitemdb names real discs.
func TestParseDisc(t *testing.T) {
	for name, want := range map[string]Disc{
		"Inception [Blu-ray]  Feature Sci Fi Science Fiction  Action Adventure": {Title: "Inception", Format: "Blu-ray"},
		"Lord of the Rings: Trillogy - Ext Cut (Bluray)":                        {Title: "Lord of the Rings: Trilogy", Format: "Blu-ray", Edition: "Extended Edition", Set: true},
		"Godfather Collection-copella Edition [dvd/5 Discs] (Paramount)":        {Title: "Godfather Collection-coppola Edition", Format: "DVD", Set: true},
		"Paramount - Gladiator [DIGITAL VIDEO DISC]":                            {Title: "Gladiator", Format: "DVD"},
		"A Knight's Tale (Steelbook) (Steelbook) (4K/UHD)(2001)":                {Title: "A Knight's Tale", Format: "4K Ultra HD", Edition: "Steelbook", Year: 2001},
		"The Godfather Trilogy":                                                 {Title: "The Godfather Trilogy", Set: true},
		"Blu-ray: Heat":                                                         {Title: "Heat", Format: "Blu-ray"},
		"The Fox and the Hound (DVD)":                                           {Title: "The Fox and the Hound", Format: "DVD"},
		"Fox and His Friends (The Criterion Collection) [Blu-ray]":              {Title: "Fox and His Friends", Format: "Blu-ray", Edition: "Criterion Collection"},
		"Dune (4K Ultra HD + Blu-ray + Digital Copy)":                           {Title: "Dune", Format: "4K Ultra HD"},
		"Breaking Bad: The Complete First Season (DVD)":                         {Title: "Breaking Bad", Format: "DVD", Show: true, Seasons: []int{1}},
		"Friends Season Three DVD":                                              {Title: "Friends", Format: "DVD", Show: true, Seasons: []int{3}},
		"The Office: Seasons 1-3 [DVD]":                                         {Title: "The Office", Format: "DVD", Show: true, Seasons: []int{1, 2, 3}},
		"The Wire: The Complete Series (Blu-ray)":                               {Title: "The Wire", Format: "Blu-ray", Show: true, Complete: true},
		"Game of Thrones: The Complete 4th Season Blu-ray":                      {Title: "Game of Thrones", Format: "Blu-ray", Show: true, Seasons: []int{4}},
		"Shrek 4-Movie Collection (Blu-ray + Digital)":                          {Title: "Shrek 4-Movie Collection", Format: "Blu-ray", Set: true},
		"2001: A Space Odyssey (Two-Disc Special Edition) DVD":                  {Title: "2001: A Space Odyssey", Format: "DVD", Edition: "Special Edition"},
		"Blade Runner: The Final Cut (Blu-ray)":                                 {Title: "Blade Runner", Format: "Blu-ray", Edition: "Final Cut"},
		"Season of the Witch (DVD)":                                             {Title: "Season of the Witch", Format: "DVD"},
		"Se7en - Warner Home Video":                                             {Title: "Se7en"},
	} {
		got := ParseDisc(name)
		if got.Title != want.Title || got.Format != want.Format || got.Edition != want.Edition || got.Year != want.Year ||
			got.Set != want.Set || got.Show != want.Show || got.Complete != want.Complete || !slices.Equal(got.Seasons, want.Seasons) {
			t.Errorf("%s:\n got %+v\nwant %+v", name, got, want)
		}
	}
}

func TestDiscQueries(t *testing.T) {
	for name, want := range map[string]string{
		"Godfather Collection-copella Edition [dvd/5 Discs]": "Godfather",
		"Lord of the Rings: Trillogy - Ext Cut (Bluray)":     "Lord of the Rings",
		"Heat Al Pacino Robert De Niro (DVD)":                "Heat Al",
	} {
		if got := ParseDisc(name).Queries(); !slices.Contains(got, want) {
			t.Errorf("%s: %q", name, got)
		}
	}
	if got := ParseDisc("").Queries(); len(got) != 0 {
		t.Errorf("%q", got)
	}
}
