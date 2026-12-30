package api

import (
	"context"
	"sort"
	"strings"

	"game-db/internal/barcode"
	"game-db/internal/igdb"
	"game-db/internal/model"
)

// platformNamer spells platforms one way across the library, so that "Playstation 5"
// or "PS5" doesn't become a second PlayStation 5.
type platformNamer struct {
	inUse map[string]int // copies by spelling
	known []string       // IGDB's names
}

func (h *Handler) platformNamer(ctx context.Context) (platformNamer, error) {
	inUse, err := h.store.PlatformSpellings(ctx)
	if err != nil {
		return platformNamer{}, err
	}
	plats, err := h.store.ListPlatforms(ctx)
	if err != nil {
		return platformNamer{}, err
	}
	n := platformNamer{inUse: inUse}
	for _, p := range plats {
		n.known = append(n.known, p.Name)
	}
	return n, nil
}

// name is the library's name for the console, in its usual spelling. A console
// that isn't in the library yet gets IGDB's name, and an unknown one stays as typed.
func (n platformNamer) name(platform string) string {
	platform = strings.TrimSpace(platform)
	key := barcode.ConsoleKey(platform)
	if key == "" {
		return platform
	}
	usual := ""
	for _, k := range n.known {
		if barcode.ConsoleKey(k) == key {
			usual = k
			break
		}
	}
	if usual == "" {
		usual = barcode.ConsoleName(platform)
	}

	// Names that differ in more than capitals and spacing, such as "Genesis" and
	// "Mega Drive", compete by how many copies use them.
	copies, best := map[string]int{}, map[string]string{}
	var inUse []string
	for s := range n.inUse {
		if barcode.ConsoleKey(s) == key {
			inUse = append(inUse, s)
		}
	}
	sort.Strings(inUse)
	for _, s := range inUse {
		c := barcode.CompactName(s)
		copies[c] += n.inUse[s]
		if b, ok := best[c]; !ok || n.inUse[s] > n.inUse[b] {
			best[c] = s
		}
	}
	usualKey, top := barcode.CompactName(usual), ""
	for _, s := range inUse {
		c := barcode.CompactName(s)
		if top == "" || copies[c] > copies[top] || copies[c] == copies[top] && c == usualKey {
			top = c
		}
	}
	switch {
	case usual != "" && (top == "" || top == usualKey):
		return usual
	case top != "":
		return best[top]
	}
	return platform
}

// respelling is the name to change platform to, or "" when it is the only
// spelling in use for its console.
func (n platformNamer) respelling(platform string) string {
	key := barcode.ConsoleKey(platform)
	for s := range n.inUse {
		if s != platform && barcode.ConsoleKey(s) == key {
			if name := n.name(platform); name != platform {
				return name
			}
			return ""
		}
	}
	return ""
}

// namePlatforms spells the platforms of copies that a device sends the way the
// library does. Copies whose platform the device didn't change are left alone.
func (h *Handler) namePlatforms(ctx context.Context, items []model.Item) error {
	if len(items) == 0 {
		return nil
	}
	namer, err := h.platformNamer(ctx)
	if err != nil {
		return err
	}
	for i := range items {
		old, err := h.store.Get(ctx, items[i].ID)
		if !items[i].IsGame() || err == nil && (!old.IsGame() || old.Platform == items[i].Platform) {
			continue
		}
		items[i].Platform = namer.name(items[i].Platform)
		if err != nil {
			continue // a new copy
		}
		if err := h.movePlatform(ctx, old, &items[i]); err != nil {
			return err
		}
	}
	return nil
}

// movePlatform gives an edited copy the IGDB id of its new console, unless the
// edit brought one or only changed the spelling.
func (h *Handler) movePlatform(ctx context.Context, before model.Item, item *model.Item) error {
	if barcode.ConsoleKey(before.Platform) == barcode.ConsoleKey(item.Platform) {
		return nil
	}
	if before.IGDBPlatformID == nil || item.IGDBPlatformID == nil || *before.IGDBPlatformID != *item.IGDBPlatformID {
		return nil
	}
	plats, err := h.store.ListPlatforms(ctx)
	if err != nil {
		return err
	}
	item.IGDBPlatformID = igdb.MatchPlatformID(item.Platform, toIGDBPlatforms(plats))
	return nil
}
