// Package store fetches Skarnik data from skarnik.app (and, as a last resort, the skarnik_admin API) and keeps
// the downloaded dictionaries on disk. It never talks to Supabase.
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/alehmazok/skarnik_cli/internal/dict"
	"github.com/alehmazok/skarnik_cli/internal/search"
)

const (
	DefaultBaseURL  = "https://skarnik.app"
	DefaultAdminURL = "https://skarnik.play.of.by"
	// ManifestPath lists the web shards: words with their text, stress and sanitized translation HTML.
	ManifestPath = "/offline-data/manifest.json"
	maxRetryWait = 30 * time.Second
	retries      = 3
)

// ErrNotFound means the server has no such word or shard.
var ErrNotFound = errors.New("not found")

// Client talks to skarnik.app and the admin API.
type Client struct {
	BaseURL   string
	AdminURL  string
	UserAgent string
	HTTP      *http.Client
	// Wait is called before waiting out a 503 while skarnik.app builds its dictionaries.
	Wait  func(d time.Duration)
	sleep func(d time.Duration)
}

// NewClient returns a client with the default hosts.
func NewClient(userAgent string) *Client {
	return &Client{
		BaseURL:   DefaultBaseURL,
		AdminURL:  DefaultAdminURL,
		UserAgent: userAgent,
		HTTP:      &http.Client{Timeout: 60 * time.Second},
	}
}

// ShardInfo is one shard of a dictionary in the manifest.
type ShardInfo struct {
	N     int    `json:"n"`
	Words int    `json:"words"`
	Bytes int64  `json:"bytes"`
	Hash  string `json:"hash"`
	Path  string `json:"path"`
}

// DictInfo is one dictionary in the manifest.
type DictInfo struct {
	Dict   dict.Dict   `json:"dict"`
	Words  int         `json:"words"`
	Bytes  int64       `json:"bytes"`
	Shards []ShardInfo `json:"shards"`
}

// Manifest is skarnik.app's /offline-data/manifest.json.
type Manifest struct {
	Dicts []DictInfo `json:"dicts"`
}

// Dict returns the manifest entry for d, or nil.
func (m *Manifest) Dict(d dict.Dict) *DictInfo {
	if m == nil {
		return nil
	}
	for i := range m.Dicts {
		if m.Dicts[i].Dict == d {
			return &m.Dicts[i]
		}
	}
	return nil
}

// get sends a GET and waits out 503 + Retry-After a few times. The caller closes the body.
func (c *Client) get(ctx context.Context, rawURL string, gzipped bool) (*http.Response, error) {
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", c.UserAgent)
		if gzipped {
			// Set explicitly so net/http hands over the gzip bytes untouched: shards are stored as they come.
			req.Header.Set("Accept-Encoding", "gzip")
		}
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return nil, err
		}
		switch {
		case resp.StatusCode == http.StatusOK:
			return resp, nil
		case resp.StatusCode == http.StatusNotFound:
			resp.Body.Close()
			return nil, ErrNotFound
		case resp.StatusCode == http.StatusServiceUnavailable && attempt < retries:
			wait := retryAfter(resp.Header.Get("Retry-After"))
			resp.Body.Close()
			if c.Wait != nil {
				c.Wait(wait)
			}
			sleep := c.sleep
			if sleep == nil {
				sleep = func(d time.Duration) {
					select {
					case <-time.After(d):
					case <-ctx.Done():
					}
				}
			}
			sleep(wait)
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		default:
			resp.Body.Close()
			return nil, fmt.Errorf("%s: HTTP %d", rawURL, resp.StatusCode)
		}
	}
}

func retryAfter(h string) time.Duration {
	s, err := strconv.Atoi(h)
	if err != nil || s <= 0 {
		return 10 * time.Second
	}
	return min(time.Duration(s)*time.Second, maxRetryWait)
}

// FetchManifest reads the dictionary manifest.
func (c *Client) FetchManifest(ctx context.Context) (*Manifest, error) {
	resp, err := c.get(ctx, c.BaseURL+ManifestPath, false)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var m Manifest
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		return nil, fmt.Errorf("manifest: %w", err)
	}
	return &m, nil
}

// FetchShard downloads one shard as gzip bytes.
func (c *Client) FetchShard(ctx context.Context, path string) ([]byte, error) {
	resp, err := c.get(ctx, c.BaseURL+path, true)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}

// Search runs the apps' search on skarnik.app.
func (c *Client) Search(ctx context.Context, q string, d dict.Dict) (search.Result, error) {
	v := url.Values{"q": {q}}
	if d != "" {
		v.Set("dict", string(d))
	}
	resp, err := c.get(ctx, c.BaseURL+"/api/search?"+v.Encode(), false)
	if err != nil {
		return search.Result{}, err
	}
	defer resp.Body.Close()
	var r search.Result
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return search.Result{}, fmt.Errorf("search: %w", err)
	}
	return r, nil
}

// AdminWord reads one word from the skarnik_admin API (raw translation HTML).
func (c *Client) AdminWord(ctx context.Context, d dict.Dict, id int) (*Entry, error) {
	resp, err := c.get(ctx, fmt.Sprintf("%s/api/words/%s/%d/", c.AdminURL, d, id), false)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var row struct {
		Text        string  `json:"text"`
		Translation string  `json:"translation"`
		Stress      *string `json:"stress"`
		RedirectTo  *string `json:"redirect_to"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&row); err != nil {
		return nil, fmt.Errorf("admin: %w", err)
	}
	e := &Entry{Dict: d, ID: id, Text: row.Text, HTML: row.Translation}
	if row.Stress != nil {
		e.Stress = *row.Stress
	}
	if row.RedirectTo != nil {
		e.RedirectTo = ParseRef(*row.RedirectTo)
	}
	return e, nil
}
