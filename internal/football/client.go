package football

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const baseURL = "https://v3.football.api-sports.io"

// Premier League ID in api-football
const PremierLeagueID = 39

type Client struct {
	apiKey     string
	httpClient *http.Client
	cache      *FixtureCache
}

func NewClient(apiKey string) *Client {
	return &Client{
		apiKey: apiKey,
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
		cache: newFixtureCache(defaultFixtureCachePath()),
	}
}

// get performs an authenticated GET and decodes the response envelope.
func (c *Client) get(path string, params url.Values, out interface{}) error {
	u := baseURL + path
	if len(params) > 0 {
		u += "?" + params.Encode()
	}

	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("x-apisports-key", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("api-football request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}

	// api-football wraps everything in {"response": [...], "errors": {...}}
	var envelope struct {
		Errors   interface{}     `json:"errors"`
		Response json.RawMessage `json:"response"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return fmt.Errorf("failed to decode envelope: %w", err)
	}
	if apiErr := formatAPIErrors(envelope.Errors); apiErr != "" {
		return fmt.Errorf("api-football error: %s", apiErr)
	}

	return json.Unmarshal(envelope.Response, out)
}

func formatAPIErrors(raw interface{}) string {
	switch v := raw.(type) {
	case nil:
		return ""
	case []interface{}:
		return joinErrorValues(v)
	case map[string]interface{}:
		parts := make([]string, 0, len(v))
		for _, value := range v {
			text := strings.TrimSpace(fmt.Sprint(value))
			if text != "" && text != "<nil>" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "; ")
	default:
		text := strings.TrimSpace(fmt.Sprint(v))
		if text == "" || text == "<nil>" || text == "map[]" || text == "[]" {
			return ""
		}
		return text
	}
}

func joinErrorValues(values []interface{}) string {
	parts := make([]string, 0, len(values))
	for _, value := range values {
		text := strings.TrimSpace(fmt.Sprint(value))
		if text != "" && text != "<nil>" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "; ")
}

// ── Fixture lookup ────────────────────────────────────────────────────────────

type fixtureResponse struct {
	Fixture struct {
		ID     int    `json:"id"`
		Date   string `json:"date"`
		Referee string `json:"referee"` // "Michael Oliver, England"
		Status struct {
			Short string `json:"short"`
		} `json:"status"`
	} `json:"fixture"`
	League struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"league"`
	Teams struct {
		Home struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		} `json:"home"`
		Away struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		} `json:"away"`
	} `json:"teams"`
	Goals struct {
		Home *int `json:"home"`
		Away *int `json:"away"`
	} `json:"goals"`
	// VAR referee is buried in lineups, not fixtures — we fetch it separately
}

// MatchResult is the cleaned-up result from a fixture lookup.
type MatchResult struct {
	FixtureID  int
	Date       string
	Status     string
	HomeTeamID int
	HomeTeam   string
	AwayTeamID int
	AwayTeam   string
	HomeGoals  *int
	AwayGoals  *int
	HeadRef    string // "Michael Oliver"
	VARRef     string // fetched from lineups
}

// FindByTeams searches the PL fixture list for a match between two teams on a given date.
// date format: "YYYY-MM-DD"
func (c *Client) FindByTeams(homeTeam, awayTeam, date string) (*MatchResult, error) {
	if cached, err := c.cache.Lookup(date, homeTeam, awayTeam); err != nil {
		return nil, fmt.Errorf("reading fixture cache: %w", err)
	} else if cached != nil {
		match, err := c.FindByID(cached.FixtureID)
		if err != nil {
			return nil, fmt.Errorf("cached fixture_id %d for %s vs %s on %s could not be loaded: %w", cached.FixtureID, homeTeam, awayTeam, date, err)
		}
		return match, nil
	}

	params := url.Values{}
	params.Set("league", fmt.Sprintf("%d", PremierLeagueID))
	params.Set("season", fmt.Sprintf("%d", seasonForDate(date)))
	params.Set("date", date)

	var fixtures []fixtureResponse
	if err := c.get("/fixtures", params, &fixtures); err != nil {
		publicFixture, publicErr := c.findPublicFixture(homeTeam, awayTeam, date)
		if publicErr == nil && publicFixture != nil {
			return nil, fmt.Errorf("%w: found %s vs %s on %s via %s (event %s); call /analyse once with fixture_id to seed %s for future team/date lookups",
				err,
				publicFixture.HomeTeam,
				publicFixture.AwayTeam,
				date,
				publicFixture.Provider,
				publicFixture.ProviderFixtureID,
				c.cache.path,
			)
		}
		return nil, err
	}

	for _, f := range fixtures {
		h := f.Teams.Home.Name
		a := f.Teams.Away.Name
		if (fuzzyMatch(h, homeTeam) && fuzzyMatch(a, awayTeam)) ||
			(fuzzyMatch(h, awayTeam) && fuzzyMatch(a, homeTeam)) {
			match := c.buildMatchResult(f)
			if err := c.rememberMatch(match, "api-football"); err != nil {
				return nil, err
			}
			return match, nil
		}
	}

	if publicFixture, err := c.findPublicFixture(homeTeam, awayTeam, date); err == nil && publicFixture != nil {
		return nil, fmt.Errorf("found %s vs %s on %s via %s (event %s), but no api-football fixture_id is cached yet; call /analyse once with fixture_id to seed %s for future team/date lookups",
			publicFixture.HomeTeam,
			publicFixture.AwayTeam,
			date,
			publicFixture.Provider,
			publicFixture.ProviderFixtureID,
			c.cache.path,
		)
	}

	return nil, fmt.Errorf("no fixture found for %s vs %s on %s", homeTeam, awayTeam, date)
}

func seasonForDate(date string) int {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return 0
	}

	season := t.Year()
	if t.Month() < time.August {
		season--
	}
	return season
}

// FindByID fetches a specific fixture by its api-football ID.
func (c *Client) FindByID(fixtureID int) (*MatchResult, error) {
	params := url.Values{}
	params.Set("id", fmt.Sprintf("%d", fixtureID))

	var fixtures []fixtureResponse
	if err := c.get("/fixtures", params, &fixtures); err != nil {
		return nil, err
	}
	if len(fixtures) == 0 {
		return nil, fmt.Errorf("fixture %d not found", fixtureID)
	}
	match := c.buildMatchResult(fixtures[0])
	if err := c.rememberMatch(match, "api-football"); err != nil {
		return nil, err
	}
	return match, nil
}

func (c *Client) buildMatchResult(f fixtureResponse) *MatchResult {
	mr := &MatchResult{
		FixtureID:  f.Fixture.ID,
		Date:       f.Fixture.Date,
		Status:     f.Fixture.Status.Short,
		HomeTeamID: f.Teams.Home.ID,
		HomeTeam:   f.Teams.Home.Name,
		AwayTeamID: f.Teams.Away.ID,
		AwayTeam:   f.Teams.Away.Name,
		HomeGoals:  f.Goals.Home,
		AwayGoals:  f.Goals.Away,
		HeadRef:    cleanRefName(f.Fixture.Referee),
	}
	return mr
}

func (c *Client) rememberMatch(match *MatchResult, source string) error {
	if match == nil {
		return nil
	}
	entry := FixtureCacheEntry{
		Date:      match.Date[:10],
		HomeTeam:  match.HomeTeam,
		AwayTeam:  match.AwayTeam,
		FixtureID: match.FixtureID,
		Source:    source,
	}
	if err := c.cache.Save(entry); err != nil {
		return fmt.Errorf("writing fixture cache: %w", err)
	}
	return nil
}

func (c *Client) ImportFixtureRange(startDate, endDate string) (*FixtureImportResult, error) {
	rangeStart, rangeEnd, err := parseFixtureDateRange(startDate, endDate)
	if err != nil {
		return nil, err
	}

	result := &FixtureImportResult{
		StartDate: startDate,
		EndDate:   endDate,
		Fixtures:  []FixtureCacheEntry{},
		Errors:    []FixtureImportError{},
	}

	for day := rangeStart; !day.After(rangeEnd); day = day.AddDate(0, 0, 1) {
		dayString := day.Format("2006-01-02")
		result.DaysProcessed++
		fixtures, err := c.fetchFixturesByDate(dayString)
		if err != nil {
			result.Errors = append(result.Errors, FixtureImportError{
				Date:    dayString,
				Message: err.Error(),
			})
			continue
		}

		for _, fixture := range fixtures {
			entry := FixtureCacheEntry{
				Date:      fixture.Date[:10],
				HomeTeam:  fixture.HomeTeam,
				AwayTeam:  fixture.AwayTeam,
				FixtureID: fixture.FixtureID,
				Source:    "api-football-import",
			}
			saved, err := c.cache.SaveIfMissing(entry)
			if err != nil {
				return nil, fmt.Errorf("writing fixture cache: %w", err)
			}
			if saved {
				result.ImportedCount++
				result.Fixtures = append(result.Fixtures, entry)
			} else {
				result.SkippedCount++
			}
		}
	}

	return result, nil
}

func (c *Client) ListFixtureRange(startDate, endDate string) (*FixtureListResult, error) {
	rangeStart, rangeEnd, err := parseFixtureDateRange(startDate, endDate)
	if err != nil {
		return nil, err
	}

	result := &FixtureListResult{
		StartDate: startDate,
		EndDate:   endDate,
		Fixtures:  []FixtureCacheEntry{},
		Errors:    []FixtureImportError{},
	}

	for day := rangeStart; !day.After(rangeEnd); day = day.AddDate(0, 0, 1) {
		dayString := day.Format("2006-01-02")
		result.DaysProcessed++
		fixtures, err := c.fetchFixturesByDate(dayString)
		if err != nil {
			result.Errors = append(result.Errors, FixtureImportError{
				Date:    dayString,
				Message: err.Error(),
			})
			continue
		}

		for _, fixture := range fixtures {
			result.Fixtures = append(result.Fixtures, FixtureCacheEntry{
				Date:      fixture.Date[:10],
				HomeTeam:  fixture.HomeTeam,
				AwayTeam:  fixture.AwayTeam,
				FixtureID: fixture.FixtureID,
				Source:    "api-football-list",
			})
		}
	}

	return result, nil
}

func parseFixtureDateRange(startDate, endDate string) (time.Time, time.Time, error) {
	rangeStart, err := time.Parse("2006-01-02", startDate)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("invalid start_date: %w", err)
	}
	rangeEnd, err := time.Parse("2006-01-02", endDate)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("invalid end_date: %w", err)
	}
	if rangeEnd.Before(rangeStart) {
		return time.Time{}, time.Time{}, fmt.Errorf("end_date must be on or after start_date")
	}
	return rangeStart, rangeEnd, nil
}

func (c *Client) fetchFixturesByDate(date string) ([]*MatchResult, error) {
	params := url.Values{}
	params.Set("league", fmt.Sprintf("%d", PremierLeagueID))
	params.Set("season", fmt.Sprintf("%d", seasonForDate(date)))
	params.Set("date", date)

	var fixtures []fixtureResponse
	if err := c.get("/fixtures", params, &fixtures); err != nil {
		return nil, fmt.Errorf("fetching fixtures for %s: %w", date, err)
	}

	results := make([]*MatchResult, 0, len(fixtures))
	for _, fixture := range fixtures {
		results = append(results, c.buildMatchResult(fixture))
	}
	return results, nil
}

type FixtureImportResult struct {
	StartDate     string
	EndDate       string
	DaysProcessed int
	ImportedCount int
	SkippedCount  int
	Fixtures      []FixtureCacheEntry
	Errors        []FixtureImportError
}

type FixtureListResult struct {
	StartDate     string
	EndDate       string
	DaysProcessed int
	Fixtures      []FixtureCacheEntry
	Errors        []FixtureImportError
}

type FixtureImportError struct {
	Date    string
	Message string
}

// ── Lineups (VAR ref) ─────────────────────────────────────────────────────────

type lineupResponse struct {
	Team    struct{ Name string } `json:"team"`
	Coach   struct{ Name string } `json:"coach"`
}

type fixtureEventsEnvelope struct {
	Fixture struct {
		ID      int    `json:"id"`
		Referee string `json:"referee"`
	} `json:"fixture"`
}

// FetchVARRef fetches the VAR referee for a fixture from the /fixtures/lineups endpoint.
// api-football puts all officials (head ref, VAR, assistants) in the lineups response
// under a separate "officials" key on paid plans. On free plans it may be absent.
func (c *Client) FetchVARRef(fixtureID int) (string, error) {
	params := url.Values{}
	params.Set("fixture", fmt.Sprintf("%d", fixtureID))

	// Try the officials endpoint first
	var raw []struct {
		Team      struct{ Name string } `json:"team"`
		Officials []struct {
			Name string `json:"name"`
			Type string `json:"type"` // "Referee", "Video Assistant Referee", "Assistant Referee 1/2"
		} `json:"officials"`
	}

	if err := c.get("/fixtures/lineups", params, &raw); err != nil {
		return "", err
	}

	for _, lineup := range raw {
		for _, o := range lineup.Officials {
			if o.Type == "Video Assistant Referee" {
				return cleanRefName(o.Name), nil
			}
		}
	}

	return "VAR not listed", nil
}

// ── Referee historical stats ──────────────────────────────────────────────────

// A season's worth of fixtures officiated by a referee — we derive stats from events.
type eventResponse struct {
	Time    struct{ Elapsed int } `json:"time"`
	Team    struct{ Name string } `json:"team"`
	Type    string               `json:"type"`    // "Card", "Goal", etc.
	Detail  string               `json:"detail"`  // "Yellow Card", "Red Card", "Penalty"
}

type fixtureStatFixture struct {
	Fixture struct {
		ID   int    `json:"id"`
		Date string `json:"date"`
		Referee string `json:"referee"`
	} `json:"fixture"`
	Teams struct {
		Home struct{ Name string } `json:"home"`
		Away struct{ Name string } `json:"away"`
	} `json:"teams"`
	Goals struct {
		Home *int `json:"home"`
		Away *int `json:"away"`
	} `json:"goals"`
}

// FetchRefHistory fetches all PL fixtures for the current season where this referee
// officiated, then enriches each with event-level stats (cards, penalties).
// refName should be the cleaned name e.g. "Michael Oliver".
func (c *Client) FetchRefHistory(refName string, season int) ([]FixtureWithStats, error) {
	params := url.Values{}
	params.Set("league", fmt.Sprintf("%d", PremierLeagueID))
	params.Set("season", fmt.Sprintf("%d", season))
	params.Set("referee", refName)

	var fixtures []fixtureStatFixture
	if err := c.get("/fixtures", params, &fixtures); err != nil {
		return nil, fmt.Errorf("fetching ref fixtures: %w", err)
	}

	results := make([]FixtureWithStats, 0, len(fixtures))
	for _, f := range fixtures {
		stats, err := c.fetchFixtureEvents(f.Fixture.ID)
		if err != nil {
			// Non-fatal — include fixture with zero stats
			stats = EventStats{}
		}
		homeGoals, awayGoals := 0, 0
		if f.Goals.Home != nil { homeGoals = *f.Goals.Home }
		if f.Goals.Away != nil { awayGoals = *f.Goals.Away }

		results = append(results, FixtureWithStats{
			FixtureID: f.Fixture.ID,
			Date:      f.Fixture.Date[:10],
			HomeTeam:  f.Teams.Home.Name,
			AwayTeam:  f.Teams.Away.Name,
			HomeGoals: homeGoals,
			AwayGoals: awayGoals,
			Stats:     stats,
		})
	}
	return results, nil
}

// EventStats holds counts derived from the fixture events endpoint.
type EventStats struct {
	YellowCards int
	RedCards    int
	Penalties   int
	Fouls       int // api-football doesn't expose fouls in events; use statistics endpoint
}

type FixtureWithStats struct {
	FixtureID int
	Date      string
	HomeTeam  string
	AwayTeam  string
	HomeGoals int
	AwayGoals int
	Stats     EventStats
}

func (c *Client) fetchFixtureEvents(fixtureID int) (EventStats, error) {
	params := url.Values{}
	params.Set("fixture", fmt.Sprintf("%d", fixtureID))

	var events []eventResponse
	if err := c.get("/fixtures/events", params, &events); err != nil {
		return EventStats{}, err
	}

	var s EventStats
	for _, e := range events {
		switch e.Type {
		case "Card":
			switch e.Detail {
			case "Yellow Card":
				s.YellowCards++
			case "Red Card", "Second Yellow card":
				s.RedCards++
			}
		case "Goal":
			if e.Detail == "Penalty" {
				s.Penalties++
			}
		}
	}

	// Fetch fouls from fixture statistics
	fouls, err := c.fetchFixtureFouls(fixtureID)
	if err == nil {
		s.Fouls = fouls
	}

	return s, nil
}

func (c *Client) fetchFixtureFouls(fixtureID int) (int, error) {
	params := url.Values{}
	params.Set("fixture", fmt.Sprintf("%d", fixtureID))

	var stats []struct {
		Statistics []struct {
			Type  string      `json:"type"`
			Value interface{} `json:"value"`
		} `json:"statistics"`
	}
	if err := c.get("/fixtures/statistics", params, &stats); err != nil {
		return 0, err
	}

	total := 0
	for _, team := range stats {
		for _, s := range team.Statistics {
			if s.Type == "Fouls" {
				switch v := s.Value.(type) {
				case float64:
					total += int(v)
				}
			}
		}
	}
	return total, nil
}

// ── Helpers ───────────────────────────────────────────────────────────────────

// cleanRefName strips the nationality suffix api-football appends.
// "Michael Oliver, England" → "Michael Oliver"
func cleanRefName(raw string) string {
	for i, ch := range raw {
		if ch == ',' {
			return raw[:i]
		}
	}
	return raw
}

// fuzzyMatch does a case-insensitive contains check so "Arsenal" matches
// "Arsenal FC" and vice versa.
func fuzzyMatch(a, b string) bool {
	a = toLower(a)
	b = toLower(b)
	return contains(a, b) || contains(b, a)
}

func toLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

func contains(s, sub string) bool {
	if len(sub) == 0 {
		return true
	}
	if len(sub) > len(s) {
		return false
	}
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
