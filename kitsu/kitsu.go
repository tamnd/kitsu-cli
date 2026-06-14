// Package kitsu is the library behind the kitsu command line:
// the HTTP client, request shaping, and the typed data models for kitsu.io.
//
// The Client here is the spine every command shares. It sets a real
// User-Agent, paces requests so a busy session stays polite, and retries the
// transient failures (429 and 5xx) that any public site throws under load.
// Build your endpoint calls and JSON decoding on top of it.
package kitsu

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// DefaultUserAgent identifies the client to kitsu. A real, honest
// User-Agent is both polite and the thing most likely to keep you unblocked.
const DefaultUserAgent = "kitsu-cli/dev (+https://github.com/tamnd/kitsu-cli)"

// Host is the site this client talks to.
const Host = "kitsu.io"

// BaseURL is the root every request is built from.
const BaseURL = "https://" + Host + "/api/edge"

// Client talks to kitsu.io over HTTP.
type Client struct {
	HTTP      *http.Client
	UserAgent string
	// Rate is the minimum gap between requests. Zero means no pacing.
	Rate    time.Duration
	Retries int

	last time.Time
}

// NewClient returns a Client with sensible defaults: a 30s timeout, a 200ms
// minimum gap between requests, and five retries on transient errors.
func NewClient() *Client {
	return &Client{
		HTTP:      &http.Client{Timeout: 30 * time.Second},
		UserAgent: DefaultUserAgent,
		Rate:      200 * time.Millisecond,
		Retries:   5,
	}
}

// Get fetches url and returns the response body. It paces and retries according
// to the client's settings. The caller owns nothing extra; the body is read
// fully and closed here.
func (c *Client) Get(ctx context.Context, url string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= c.Retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff(attempt)):
			}
		}
		body, retry, err := c.do(ctx, url)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if !retry {
			return nil, err
		}
	}
	return nil, fmt.Errorf("get %s: %w", url, lastErr)
}

func (c *Client) do(ctx context.Context, url string) (body []byte, retry bool, err error) {
	c.pace()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/vnd.api+json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return nil, true, fmt.Errorf("http %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("http %d", resp.StatusCode)
	}

	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, true, err
	}
	return b, false, nil
}

// pace blocks until at least Rate has passed since the previous request.
func (c *Client) pace() {
	if c.Rate <= 0 {
		return
	}
	if wait := c.Rate - time.Since(c.last); wait > 0 {
		time.Sleep(wait)
	}
	c.last = time.Now()
}

func backoff(attempt int) time.Duration {
	d := time.Duration(attempt) * 500 * time.Millisecond
	if d > 5*time.Second {
		d = 5 * time.Second
	}
	return d
}

// --- Output types ---

// Anime is a single anime record from kitsu.io/api/edge/anime.
type Anime struct {
	ID           string `kit:"id" json:"id"`
	Title        string `json:"title"`
	Synopsis     string `json:"synopsis"`
	Rating       string `json:"rating"`
	EpisodeCount int    `json:"episode_count"`
	Status       string `json:"status"`
	StartDate    string `json:"start_date"`
	EndDate      string `json:"end_date"`
	Poster       string `json:"poster"`
}

// Manga is a single manga record from kitsu.io/api/edge/manga.
type Manga struct {
	ID           string `kit:"id" json:"id"`
	Title        string `json:"title"`
	Synopsis     string `json:"synopsis"`
	Rating       string `json:"rating"`
	ChapterCount int    `json:"chapter_count"`
	VolumeCount  int    `json:"volume_count"`
	Status       string `json:"status"`
	StartDate    string `json:"start_date"`
	EndDate      string `json:"end_date"`
}

// Category is a single category from kitsu.io/api/edge/categories.
type Category struct {
	ID         string `kit:"id" json:"id"`
	Title      string `json:"title"`
	MediaCount int    `json:"media_count"`
}

// --- Wire structs for JSON:API decoding ---

type animeAttrs struct {
	CanonicalTitle string `json:"canonicalTitle"`
	Synopsis       string `json:"synopsis"`
	AverageRating  string `json:"averageRating"`
	EpisodeCount   int    `json:"episodeCount"`
	Status         string `json:"status"`
	StartDate      string `json:"startDate"`
	EndDate        string `json:"endDate"`
	PosterImage    struct {
		Small string `json:"small"`
	} `json:"posterImage"`
}

type mangaAttrs struct {
	CanonicalTitle string `json:"canonicalTitle"`
	Synopsis       string `json:"synopsis"`
	AverageRating  string `json:"averageRating"`
	ChapterCount   int    `json:"chapterCount"`
	VolumeCount    int    `json:"volumeCount"`
	Status         string `json:"status"`
	StartDate      string `json:"startDate"`
	EndDate        string `json:"endDate"`
}

type categoryAttrs struct {
	Title          string `json:"title"`
	TotalMediaCount int   `json:"totalMediaCount"`
}

type singleAnimeResp struct {
	Data struct {
		ID         string     `json:"id"`
		Attributes animeAttrs `json:"attributes"`
	} `json:"data"`
}

type listAnimeResp struct {
	Data []struct {
		ID         string     `json:"id"`
		Attributes animeAttrs `json:"attributes"`
	} `json:"data"`
}

type singleMangaResp struct {
	Data struct {
		ID         string     `json:"id"`
		Attributes mangaAttrs `json:"attributes"`
	} `json:"data"`
}

type listCategoryResp struct {
	Data []struct {
		ID         string        `json:"id"`
		Attributes categoryAttrs `json:"attributes"`
	} `json:"data"`
}

// --- API methods ---

// GetAnime fetches a single anime by numeric ID.
func (c *Client) GetAnime(ctx context.Context, id string) (*Anime, error) {
	url := BaseURL + "/anime/" + id
	body, err := c.Get(ctx, url)
	if err != nil {
		return nil, err
	}
	var resp singleAnimeResp
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode anime: %w", err)
	}
	a := resp.Data.Attributes
	return &Anime{
		ID:           resp.Data.ID,
		Title:        a.CanonicalTitle,
		Synopsis:     a.Synopsis,
		Rating:       a.AverageRating,
		EpisodeCount: a.EpisodeCount,
		Status:       a.Status,
		StartDate:    a.StartDate,
		EndDate:      a.EndDate,
		Poster:       a.PosterImage.Small,
	}, nil
}

// GetManga fetches a single manga by numeric ID.
func (c *Client) GetManga(ctx context.Context, id string) (*Manga, error) {
	url := BaseURL + "/manga/" + id
	body, err := c.Get(ctx, url)
	if err != nil {
		return nil, err
	}
	var resp singleMangaResp
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode manga: %w", err)
	}
	m := resp.Data.Attributes
	return &Manga{
		ID:           resp.Data.ID,
		Title:        m.CanonicalTitle,
		Synopsis:     m.Synopsis,
		Rating:       m.AverageRating,
		ChapterCount: m.ChapterCount,
		VolumeCount:  m.VolumeCount,
		Status:       m.Status,
		StartDate:    m.StartDate,
		EndDate:      m.EndDate,
	}, nil
}

// TopAnime fetches the top N anime sorted by averageRating descending.
func (c *Client) TopAnime(ctx context.Context, limit int) ([]*Anime, error) {
	url := BaseURL + "/anime?sort=-averageRating&page[limit]=" + strconv.Itoa(limit)
	body, err := c.Get(ctx, url)
	if err != nil {
		return nil, err
	}
	var resp listAnimeResp
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode anime list: %w", err)
	}
	out := make([]*Anime, 0, len(resp.Data))
	for _, d := range resp.Data {
		a := d.Attributes
		out = append(out, &Anime{
			ID:           d.ID,
			Title:        a.CanonicalTitle,
			Synopsis:     a.Synopsis,
			Rating:       a.AverageRating,
			EpisodeCount: a.EpisodeCount,
			Status:       a.Status,
			StartDate:    a.StartDate,
			EndDate:      a.EndDate,
			Poster:       a.PosterImage.Small,
		})
	}
	return out, nil
}
