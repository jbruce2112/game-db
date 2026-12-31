// Package tmdb finds films and TV seasons in The Movie Database (TMDB). It needs
// a free key. TMDB lists films, not discs, so an id here names what is in a box.
package tmdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Catalog names this source in an item's catalog field.
const Catalog = "tmdb"

var (
	apiURL   = "https://api.themoviedb.org/3"
	imageURL = "https://image.tmdb.org/t/p"
)

const (
	maxBytes = 15 << 20
	maxTries = 3
	// maxFilms is how many films or seasons one box can have.
	maxFilms = 60
)

var (
	ErrBadKey   = errors.New("TMDB doesn't accept the server's TMDB_API_KEY")
	ErrBusy     = errors.New("TMDB is busy. Try again in a moment")
	ErrNotFound = errors.New("not in TMDB")
)

// Client is safe for concurrent use.
type Client struct {
	HTTP     *http.Client
	URL      string
	ImageURL string
	key      string
}

// New makes a client. key is either of the two that TMDB gives out: the short
// API key or the long read access token.
func New(key string) *Client {
	return &Client{HTTP: &http.Client{Timeout: 10 * time.Second}, URL: apiURL, ImageURL: imageURL, key: key}
}

func (c *Client) get(ctx context.Context, path string, params url.Values, out any) error {
	if params == nil {
		params = url.Values{}
	}
	token := strings.Contains(c.key, ".") // only the long one has dots
	if !token {
		params.Set("api_key", c.key)
	}
	link := c.URL + path + "?" + params.Encode()
	for try := range maxTries {
		if try > 0 {
			select {
			case <-time.After(time.Duration(try) * time.Second):
			case <-ctx.Done():
				return ErrBusy
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
		if err != nil {
			return errors.New("tmdb: bad request")
		}
		req.Header.Set("Accept", "application/json")
		if token {
			req.Header.Set("Authorization", "Bearer "+c.key)
		}
		res, err := c.HTTP.Do(req)
		if err != nil {
			return plain(err)
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, maxBytes))
		res.Body.Close()
		switch {
		case res.StatusCode == http.StatusTooManyRequests:
			continue
		case res.StatusCode == http.StatusUnauthorized:
			return ErrBadKey
		case res.StatusCode == http.StatusNotFound:
			return ErrNotFound
		case res.StatusCode != http.StatusOK:
			return fmt.Errorf("tmdb: HTTP %d", res.StatusCode)
		case err != nil:
			return plain(err)
		}
		return json.Unmarshal(body, out)
	}
	return ErrBusy
}

// plain leaves the address, which has the key in it, out of an error.
func plain(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		err = u.Err
	}
	return fmt.Errorf("tmdb: %w", err)
}

var posterPath = regexp.MustCompile(`^/[A-Za-z0-9_-]+\.(jpg|jpeg|png)$`)

// ValidPoster reports whether path has the form of a TMDB picture's.
func ValidPoster(path string) bool { return posterPath.MatchString(path) }

// PosterURL is a small picture for lists, or empty when there is none.
func (c *Client) PosterURL(path string) string {
	if !ValidPoster(path) {
		return ""
	}
	return c.ImageURL + "/w342" + path
}

// Poster downloads a picture by its path.
func (c *Client) Poster(ctx context.Context, path string) ([]byte, error) {
	if !ValidPoster(path) {
		return nil, ErrNotFound
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.ImageURL+"/w780"+path, nil)
	if err != nil {
		return nil, err
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, plain(err)
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
		return io.ReadAll(io.LimitReader(res.Body, maxBytes))
	case http.StatusNotFound:
		return nil, ErrNotFound
	}
	return nil, fmt.Errorf("tmdb picture: HTTP %d", res.StatusCode)
}

// Ref says what is in a box: films, or seasons of one show. As text it is
// "movie/603", "movie/603,604,605" or "tv/1396/1,2".
type Ref struct {
	Films   []int
	Show    int
	Seasons []int
}

var refText = regexp.MustCompile(`^(?:movie|tv/([1-9]\d{0,9}))/(\d{1,10}(?:,\d{1,10})*)$`)

func ParseRef(s string) (Ref, bool) {
	m := refText.FindStringSubmatch(s)
	if m == nil {
		return Ref{}, false
	}
	var ids []int
	seen := map[int]bool{}
	for _, part := range strings.Split(m[2], ",") {
		n, err := strconv.Atoi(part)
		// Season 0 is a show's specials.
		if err != nil || seen[n] || n == 0 && m[1] == "" || len(ids) == maxFilms {
			return Ref{}, false
		}
		seen[n] = true
		ids = append(ids, n)
	}
	if m[1] == "" {
		return Ref{Films: ids}, true
	}
	show, err := strconv.Atoi(m[1])
	return Ref{Show: show, Seasons: ids}, err == nil
}

// ValidRef reports whether s names films or seasons.
func ValidRef(s string) bool {
	_, ok := ParseRef(s)
	return ok
}
