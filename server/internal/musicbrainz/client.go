// Package musicbrainz finds albums, pressing by pressing, in MusicBrainz, and
// their covers in the Cover Art Archive. Neither needs an account, and the data
// saved from MusicBrainz is public domain (CC0).
package musicbrainz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Catalog names this source in an item's catalog field.
const Catalog = "musicbrainz"

const (
	apiURL    = "https://musicbrainz.org/ws/2"
	coverURL  = "https://coverartarchive.org"
	pace      = 1100 * time.Millisecond // it allows one request a second
	maxTries  = 8
	maxAlbums = 100
	maxBytes  = 30 << 20
)

var (
	// ErrBusy means MusicBrainz turned every try away, which it does when many
	// people use it at once.
	ErrBusy     = errors.New("MusicBrainz is busy. Try again in a moment")
	ErrNotFound = errors.New("not in MusicBrainz")
)

// Client is safe for concurrent use. All requests share one pace.
type Client struct {
	HTTP      *http.Client
	Covers    *http.Client
	URL       string
	CoverURL  string
	Pace      time.Duration
	userAgent string

	mu        sync.Mutex
	next      time.Time
	suggested map[string]suggestion
}

// New makes a client. contact is a web or mail address for MusicBrainz to reach
// whoever runs this server, and may be empty.
func New(contact string) *Client {
	if contact == "" {
		contact = "self-hosted library"
	}
	return &Client{
		HTTP: &http.Client{Timeout: 10 * time.Second},
		// The archive's storage often takes over ten seconds to start sending.
		Covers: &http.Client{Timeout: 45 * time.Second}, URL: apiURL, CoverURL: coverURL, Pace: pace,
		userAgent: "MediaLibrary/0.1 ( " + contact + " )",
	}
}

// ByBarcode finds the pressings with a barcode, given in all the ways it may be
// written. raw is what was typed, in case it is a catalog number of only digits.
func (c *Client) ByBarcode(ctx context.Context, codes []string, raw string) ([]Release, error) {
	out, err := c.search(ctx, "barcode:("+strings.Join(codes, " OR ")+") OR catno:"+quoted(raw))
	sortPressings(out)
	return out, err
}

// Search finds pressings by catalog number, or by words from the artist and
// title. format narrows it to "CD", "Vinyl" or "Cassette"; empty means any.
func (c *Client) Search(ctx context.Context, text, format string) ([]Release, error) {
	var words []string
	for _, w := range strings.Fields(text) {
		if w = quoted(w); w != `""` {
			words = append(words, "(release:"+w+" OR artist:"+w+")")
		}
	}
	if len(words) == 0 {
		return []Release{}, nil
	}
	return c.search(ctx, "(catno:"+quoted(text)+" OR ("+strings.Join(words, " AND ")+"))"+inFormat(format))
}

// Pressings finds the pressings of an album that Suggest gave, by its id there.
func (c *Client) Pressings(ctx context.Context, albumID, format string) ([]Release, error) {
	if !ValidID(albumID) {
		return []Release{}, nil
	}
	out, err := c.search(ctx, "rgid:"+albumID+inFormat(format))
	sortPressings(out)
	return out, err
}

func inFormat(format string) string {
	switch f := strings.ToLower(format); f {
	case "cd", "vinyl", "cassette":
		return " AND format:*" + f + "*"
	}
	return ""
}

func quoted(s string) string {
	return `"` + strings.TrimSpace(strings.NewReplacer(`"`, "", `\`, "").Replace(s)) + `"`
}

func (c *Client) search(ctx context.Context, q string) ([]Release, error) {
	var res struct {
		Releases []rawRelease `json:"releases"`
	}
	params := url.Values{"query": {q}, "limit": {fmt.Sprint(maxAlbums)}}
	if err := c.get(ctx, "/release", params, &res); err != nil {
		return nil, err
	}
	out := []Release{}
	for _, r := range res.Releases {
		if r.owned() {
			out = append(out, r.release(c.CoverURL))
		}
	}
	return out, nil
}

var mbid = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// ValidID reports whether id has the form of a MusicBrainz id.
func ValidID(id string) bool { return mbid.MatchString(id) }

// Release gets one pressing with its tracks.
func (c *Client) Release(ctx context.Context, id string) (Release, error) {
	if !ValidID(id) {
		return Release{}, ErrNotFound
	}
	var raw rawRelease
	err := c.get(ctx, "/release/"+id, url.Values{"inc": {"recordings artist-credits labels release-groups"}}, &raw)
	if err != nil {
		return Release{}, err
	}
	return raw.release(c.CoverURL), nil
}

func (c *Client) get(ctx context.Context, path string, params url.Values, out any) error {
	link := c.URL + path + "?fmt=json&" + params.Encode()
	for range maxTries {
		if err := c.wait(ctx); err != nil {
			return ErrBusy
		}
		status, body, err := fetch(ctx, c.HTTP, c.userAgent, link)
		if ctx.Err() != nil {
			return ErrBusy
		}
		switch {
		case err != nil:
			return err
		case status == http.StatusNotFound:
			return ErrNotFound
		case status == http.StatusServiceUnavailable || status == http.StatusTooManyRequests:
			continue
		case status != http.StatusOK:
			return fmt.Errorf("musicbrainz: HTTP %d", status)
		}
		return json.Unmarshal(body, out)
	}
	return ErrBusy
}

// wait holds a request until the pace allows it.
func (c *Client) wait(ctx context.Context) error {
	c.mu.Lock()
	at := time.Now()
	if c.next.After(at) {
		at = c.next
	}
	if deadline, ok := ctx.Deadline(); ok && at.After(deadline) {
		c.mu.Unlock()
		return context.DeadlineExceeded
	}
	c.next = at.Add(c.Pace)
	c.mu.Unlock()
	select {
	case <-time.After(time.Until(at)):
		return nil
	case <-ctx.Done():
		// Typing gives up many requests. The next one can have this turn.
		c.mu.Lock()
		if c.next.Equal(at.Add(c.Pace)) {
			c.next = at
		}
		c.mu.Unlock()
		return ctx.Err()
	}
}

func fetch(ctx context.Context, client *http.Client, userAgent, link string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	res, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBytes))
	return res.StatusCode, body, err
}

// Cover downloads the front of a pressing, or of the album in general when that
// pressing has no picture. It returns ErrNotFound when neither has one.
func (c *Client) Cover(ctx context.Context, r Release) ([]byte, error) {
	paths := []string{"/release/" + r.ID}
	if r.GroupID != "" {
		paths = append(paths, "/release-group/"+r.GroupID)
	}
	for _, path := range paths {
		status, body, err := fetch(ctx, c.Covers, c.userAgent, c.CoverURL+path+"/front-1200")
		if err != nil {
			return nil, err
		}
		switch status {
		case http.StatusOK:
			return body, nil
		case http.StatusNotFound:
		default:
			return nil, fmt.Errorf("cover art archive: HTTP %d", status)
		}
	}
	return nil, ErrNotFound
}
