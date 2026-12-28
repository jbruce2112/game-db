// Package launchbox finds physical box fronts in the free LaunchBox Games
// Database. The site publishes all of it as one XML archive, so the server keeps
// a small local index of names and box fronts and only downloads the images it
// shows.
package launchbox

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const (
	metadataURL = "https://gamesdb.launchbox-app.com/Metadata.zip"
	imageBase   = "https://images.launchbox-app.com/"
	indexName   = "launchbox.sqlite"
	// indexVersion changes when an older index can no longer be read.
	indexVersion = 2
	maxAge       = 30 * 24 * time.Hour
	retryAfter   = 6 * time.Hour
	maxImage     = 25 << 20
)

type Client struct {
	HTTP        *http.Client
	MetadataURL string
	ImageBase   string

	dir string

	refreshing sync.Mutex
	mu         sync.RWMutex
	db         *sql.DB
	builtAt    time.Time
	failedAt   time.Time
}

// New opens the index in dir if one was built before.
func New(dir string) *Client {
	c := &Client{
		HTTP:        &http.Client{Timeout: 30 * time.Minute},
		MetadataURL: metadataURL,
		ImageBase:   imageBase,
		dir:         dir,
	}
	if db, built, err := openIndex(filepath.Join(dir, indexName)); err == nil {
		c.db, c.builtAt = db, built
	}
	return c
}

func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil {
		return nil
	}
	err := c.db.Close()
	c.db = nil
	return err
}

// Ready reports whether there is an index to search.
func (c *Client) Ready() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.db != nil
}

// Building reports whether a first index is still to come. It is false after a
// failed try, so callers can go on with other sources.
func (c *Client) Building() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.db == nil && c.failedAt.IsZero()
}

// Refresh builds the index when there is none or it is a month old. After a
// failure it waits before it tries again.
func (c *Client) Refresh(ctx context.Context) error {
	c.refreshing.Lock()
	defer c.refreshing.Unlock()
	c.mu.RLock()
	fresh := c.db != nil && time.Since(c.builtAt) < maxAge
	waiting := time.Since(c.failedAt) < retryAfter
	c.mu.RUnlock()
	if fresh || waiting {
		return nil
	}
	err := c.rebuild(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		c.failedAt = time.Now()
		return err
	}
	c.failedAt = time.Time{}
	return nil
}

func (c *Client) rebuild(ctx context.Context) error {
	tmp, err := os.MkdirTemp(c.dir, "launchbox-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	archive := filepath.Join(tmp, "Metadata.zip")
	if err := c.fetch(ctx, archive); err != nil {
		return err
	}
	built := filepath.Join(tmp, indexName)
	if err := buildIndex(ctx, archive, built); err != nil {
		return err
	}
	final := filepath.Join(c.dir, indexName)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db != nil {
		_ = c.db.Close()
		c.db = nil
	}
	if err := os.Rename(built, final); err != nil {
		return err
	}
	c.db, c.builtAt, err = openIndex(final)
	return err
}

func (c *Client) fetch(ctx context.Context, path string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.MetadataURL, nil)
	if err != nil {
		return err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("launchbox metadata: %s", resp.Status)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		_ = f.Close()
		return fmt.Errorf("launchbox metadata: %w", err)
	}
	return f.Close()
}

// ImageURL is where a box front can be downloaded.
func (c *Client) ImageURL(file string) string {
	return strings.TrimRight(c.ImageBase, "/") + "/" + url.PathEscape(file)
}

func (c *Client) Download(ctx context.Context, file string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.ImageURL(file), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &StatusError{Code: resp.StatusCode, Status: resp.Status}
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxImage))
}

type StatusError struct {
	Code   int
	Status string
}

func (e *StatusError) Error() string { return "launchbox image: " + e.Status }

// Gone reports whether err says that the image no longer exists.
func Gone(err error) bool {
	var s *StatusError
	return errors.As(err, &s) && (s.Code == http.StatusNotFound || s.Code == http.StatusGone)
}
