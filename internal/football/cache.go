package football

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type FixtureCache struct {
	path string
	mu   sync.Mutex
}

type FixtureCacheEntry struct {
	Date      string `json:"date"`
	HomeTeam  string `json:"home_team"`
	AwayTeam  string `json:"away_team"`
	FixtureID int    `json:"fixture_id"`
	Source    string `json:"source,omitempty"`
	UpdatedAt string `json:"updated_at"`
}

type fixtureCacheFile struct {
	Fixtures []FixtureCacheEntry `json:"fixtures"`
}

func newFixtureCache(path string) *FixtureCache {
	return &FixtureCache{path: path}
}

func defaultFixtureCachePath() string {
	if path := strings.TrimSpace(os.Getenv("FIXTURE_CACHE_PATH")); path != "" {
		return path
	}
	return "fixture-cache.json"
}

func (c *FixtureCache) Lookup(date, teamA, teamB string) (*FixtureCacheEntry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	cacheFile, err := c.loadLocked()
	if err != nil {
		return nil, err
	}

	key := canonicalFixtureKey(date, teamA, teamB)
	for _, fixture := range cacheFile.Fixtures {
		if canonicalFixtureKey(fixture.Date, fixture.HomeTeam, fixture.AwayTeam) == key {
			entry := fixture
			return &entry, nil
		}
	}

	return nil, nil
}

func (c *FixtureCache) Save(entry FixtureCacheEntry) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	cacheFile, err := c.loadLocked()
	if err != nil {
		return err
	}

	entry.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	key := canonicalFixtureKey(entry.Date, entry.HomeTeam, entry.AwayTeam)
	for index, existing := range cacheFile.Fixtures {
		if canonicalFixtureKey(existing.Date, existing.HomeTeam, existing.AwayTeam) == key {
			cacheFile.Fixtures[index] = entry
			return c.writeLocked(cacheFile)
		}
	}

	cacheFile.Fixtures = append(cacheFile.Fixtures, entry)
	sort.Slice(cacheFile.Fixtures, func(i, j int) bool {
		return canonicalFixtureKey(cacheFile.Fixtures[i].Date, cacheFile.Fixtures[i].HomeTeam, cacheFile.Fixtures[i].AwayTeam) < canonicalFixtureKey(cacheFile.Fixtures[j].Date, cacheFile.Fixtures[j].HomeTeam, cacheFile.Fixtures[j].AwayTeam)
	})

	return c.writeLocked(cacheFile)
}

func (c *FixtureCache) SaveIfMissing(entry FixtureCacheEntry) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	cacheFile, err := c.loadLocked()
	if err != nil {
		return false, err
	}

	key := canonicalFixtureKey(entry.Date, entry.HomeTeam, entry.AwayTeam)
	for _, existing := range cacheFile.Fixtures {
		if canonicalFixtureKey(existing.Date, existing.HomeTeam, existing.AwayTeam) == key {
			return false, nil
		}
	}

	entry.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	cacheFile.Fixtures = append(cacheFile.Fixtures, entry)
	sort.Slice(cacheFile.Fixtures, func(i, j int) bool {
		return canonicalFixtureKey(cacheFile.Fixtures[i].Date, cacheFile.Fixtures[i].HomeTeam, cacheFile.Fixtures[i].AwayTeam) < canonicalFixtureKey(cacheFile.Fixtures[j].Date, cacheFile.Fixtures[j].HomeTeam, cacheFile.Fixtures[j].AwayTeam)
	})

	if err := c.writeLocked(cacheFile); err != nil {
		return false, err
	}
	return true, nil
}

func (c *FixtureCache) loadLocked() (*fixtureCacheFile, error) {
	body, err := os.ReadFile(c.path)
	if err != nil {
		if os.IsNotExist(err) {
			return &fixtureCacheFile{Fixtures: []FixtureCacheEntry{}}, nil
		}
		return nil, err
	}

	if len(body) == 0 {
		return &fixtureCacheFile{Fixtures: []FixtureCacheEntry{}}, nil
	}

	var cacheFile fixtureCacheFile
	if err := json.Unmarshal(body, &cacheFile); err != nil {
		return nil, err
	}
	if cacheFile.Fixtures == nil {
		cacheFile.Fixtures = []FixtureCacheEntry{}
	}
	return &cacheFile, nil
}

func (c *FixtureCache) writeLocked(cacheFile *fixtureCacheFile) error {
	if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil && filepath.Dir(c.path) != "." {
		return err
	}

	body, err := json.MarshalIndent(cacheFile, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')

	return os.WriteFile(c.path, body, 0o644)
}

func canonicalFixtureKey(date, teamA, teamB string) string {
	teams := []string{normalizeFixtureToken(teamA), normalizeFixtureToken(teamB)}
	sort.Strings(teams)
	return strings.TrimSpace(date) + "|" + teams[0] + "|" + teams[1]
}

func normalizeFixtureToken(value string) string {
	value = strings.ToLower(value)
	value = strings.ReplaceAll(value, "&", " and ")

	var builder strings.Builder
	for _, ch := range value {
		switch {
		case ch >= 'a' && ch <= 'z':
			builder.WriteRune(ch)
		case ch >= '0' && ch <= '9':
			builder.WriteRune(ch)
		default:
			builder.WriteByte(' ')
		}
	}

	fields := strings.Fields(builder.String())
	filtered := make([]string, 0, len(fields))
	for _, field := range fields {
		switch field {
		case "fc", "afc", "cf":
			continue
		default:
			filtered = append(filtered, field)
		}
	}

	return strings.Join(filtered, " ")
}