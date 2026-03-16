package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ref-analyser/internal/football"
)

const knownFixtureID = 1379259

func TestFixtureCacheHandler_KnownFixture(t *testing.T) {
	apiKey := strings.TrimSpace(os.Getenv("API_FOOTBALL_KEY"))
	if apiKey == "" {
		t.Skip("API_FOOTBALL_KEY is not set")
	}

	cachePath := filepath.Join(t.TempDir(), "fixture-cache.json")
	t.Setenv("FIXTURE_CACHE_PATH", cachePath)

	client := football.NewClient(apiKey)
	handler := makeFixtureCacheHandler(client)

	body := bytes.NewBufferString(`{"fixture_id":1379259}`)
	req := httptest.NewRequest(http.MethodPost, "/fixtures/cache", body)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d with body %s", rec.Code, rec.Body.String())
	}

	var resp SeedFixtureCacheResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if !resp.Cached {
		t.Fatalf("expected cached=true, got false")
	}
	if resp.Match.FixtureID != knownFixtureID {
		t.Fatalf("expected fixture ID %d, got %d", knownFixtureID, resp.Match.FixtureID)
	}
	if resp.Match.HomeTeam != "Arsenal" {
		t.Fatalf("expected home team Arsenal, got %q", resp.Match.HomeTeam)
	}
	if resp.Match.AwayTeam != "Everton" {
		t.Fatalf("expected away team Everton, got %q", resp.Match.AwayTeam)
	}

	cacheBody, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatalf("failed to read cache file: %v", err)
	}

	var cacheFile struct {
		Fixtures []football.FixtureCacheEntry `json:"fixtures"`
	}
	if err := json.Unmarshal(cacheBody, &cacheFile); err != nil {
		t.Fatalf("failed to decode cache file: %v", err)
	}
	if len(cacheFile.Fixtures) != 1 {
		t.Fatalf("expected 1 cached fixture, got %d", len(cacheFile.Fixtures))
	}
	if cacheFile.Fixtures[0].FixtureID != knownFixtureID {
		t.Fatalf("expected cached fixture ID %d, got %d", knownFixtureID, cacheFile.Fixtures[0].FixtureID)
	}
}