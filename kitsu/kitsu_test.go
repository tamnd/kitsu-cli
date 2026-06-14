package kitsu_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tamnd/kitsu-cli/kitsu"
)

// animePayload returns a minimal JSON:API single-anime response.
func animePayload(id, title, rating string, episodes int) []byte {
	v := map[string]any{
		"data": map[string]any{
			"id":   id,
			"type": "anime",
			"attributes": map[string]any{
				"canonicalTitle": title,
				"synopsis":       "A great show.",
				"averageRating":  rating,
				"episodeCount":   episodes,
				"status":         "finished",
				"startDate":      "1998-04-03",
				"endDate":        "1999-04-24",
				"posterImage":    map[string]any{"small": "https://media.kitsu.io/anime/1/poster_image/small.jpg"},
			},
		},
	}
	b, _ := json.Marshal(v)
	return b
}

// mangaPayload returns a minimal JSON:API single-manga response.
func mangaPayload(id, title string) []byte {
	v := map[string]any{
		"data": map[string]any{
			"id":   id,
			"type": "manga",
			"attributes": map[string]any{
				"canonicalTitle": title,
				"synopsis":       "A great read.",
				"averageRating":  "80.00",
				"chapterCount":   200,
				"volumeCount":    20,
				"status":         "finished",
				"startDate":      "2000-01-01",
				"endDate":        "2010-12-31",
			},
		},
	}
	b, _ := json.Marshal(v)
	return b
}

// listAnimePayload returns a minimal JSON:API anime list response.
func listAnimePayload(n int) []byte {
	items := make([]any, n)
	for i := 0; i < n; i++ {
		items[i] = map[string]any{
			"id":   "1",
			"type": "anime",
			"attributes": map[string]any{
				"canonicalTitle": "Cowboy Bebop",
				"averageRating":  "82.36",
				"episodeCount":   26,
			},
		}
	}
	v := map[string]any{"data": items}
	b, _ := json.Marshal(v)
	return b
}

func TestGet(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("request carried no User-Agent")
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	c := kitsu.NewClient()
	c.Rate = 0

	body, err := c.Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "ok" {
		t.Errorf("body = %q, want %q", body, "ok")
	}
}

func TestGetRetriesOn503(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if hits < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("recovered"))
	}))
	defer srv.Close()

	c := kitsu.NewClient()
	c.Rate = 0
	c.Retries = 5

	start := time.Now()
	body, err := c.Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "recovered" {
		t.Errorf("body = %q after retries", body)
	}
	if hits != 3 {
		t.Errorf("server saw %d hits, want 3", hits)
	}
	if time.Since(start) < 500*time.Millisecond {
		t.Error("retries did not back off")
	}
}

func TestGetAnime(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/edge/anime/1" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = w.Write(animePayload("1", "Cowboy Bebop", "82.36", 26))
	}))
	defer srv.Close()

	c := kitsu.NewClient()
	c.Rate = 0
	// Point client at test server by overriding the HTTP client transport.
	// We do this by wrapping via a custom RoundTripper that rewrites the host.
	c.HTTP = &http.Client{
		Timeout: 5 * time.Second,
		Transport: rewriteHost(srv.URL),
	}

	a, err := c.GetAnime(context.Background(), "1")
	if err != nil {
		t.Fatal(err)
	}
	if a.ID != "1" {
		t.Errorf("ID = %q, want 1", a.ID)
	}
	if a.Title != "Cowboy Bebop" {
		t.Errorf("Title = %q, want Cowboy Bebop", a.Title)
	}
	if a.Rating != "82.36" {
		t.Errorf("Rating = %q, want 82.36", a.Rating)
	}
	if a.EpisodeCount != 26 {
		t.Errorf("EpisodeCount = %d, want 26", a.EpisodeCount)
	}
}

func TestGetManga(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/edge/manga/7" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = w.Write(mangaPayload("7", "Berserk"))
	}))
	defer srv.Close()

	c := kitsu.NewClient()
	c.Rate = 0
	c.HTTP = &http.Client{
		Timeout:   5 * time.Second,
		Transport: rewriteHost(srv.URL),
	}

	m, err := c.GetManga(context.Background(), "7")
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != "7" {
		t.Errorf("ID = %q, want 7", m.ID)
	}
	if m.Title != "Berserk" {
		t.Errorf("Title = %q, want Berserk", m.Title)
	}
	if m.ChapterCount != 200 {
		t.Errorf("ChapterCount = %d, want 200", m.ChapterCount)
	}
	if m.VolumeCount != 20 {
		t.Errorf("VolumeCount = %d, want 20", m.VolumeCount)
	}
}

func TestTopAnime(t *testing.T) {
	const want = 5
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/edge/anime" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		if r.URL.Query().Get("sort") != "-averageRating" {
			t.Errorf("missing sort=-averageRating, got %q", r.URL.Query().Get("sort"))
		}
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = w.Write(listAnimePayload(want))
	}))
	defer srv.Close()

	c := kitsu.NewClient()
	c.Rate = 0
	c.HTTP = &http.Client{
		Timeout:   5 * time.Second,
		Transport: rewriteHost(srv.URL),
	}

	animes, err := c.TopAnime(context.Background(), want)
	if err != nil {
		t.Fatal(err)
	}
	if len(animes) != want {
		t.Errorf("len = %d, want %d", len(animes), want)
	}
}

func TestGetNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	c := kitsu.NewClient()
	c.Rate = 0
	c.HTTP = &http.Client{
		Timeout:   5 * time.Second,
		Transport: rewriteHost(srv.URL),
	}

	_, err := c.GetAnime(context.Background(), "9999999")
	if err == nil {
		t.Error("expected error for 404 response")
	}
}

// rewriteHost returns a RoundTripper that redirects all requests to baseURL,
// preserving path and query. This lets tests point the client at httptest servers
// without changing BaseURL.
func rewriteHost(baseURL string) http.RoundTripper {
	return &hostRewriter{base: baseURL}
}

type hostRewriter struct {
	base string
}

func (h *hostRewriter) RoundTrip(req *http.Request) (*http.Response, error) {
	cloned := req.Clone(req.Context())
	// Replace scheme+host with test server, keep path+query.
	cloned.URL.Scheme = "http"
	// Parse the test server URL to get host.
	parsed, _ := http.NewRequest("GET", h.base, nil)
	cloned.URL.Host = parsed.URL.Host
	return http.DefaultTransport.RoundTrip(cloned)
}
