package football

import (
	"os"
	"strings"
	"testing"
)

const evertonArsenalFixtureID = 1379259

func TestFindByID_KnownFixture(t *testing.T) {
	apiKey := strings.TrimSpace(os.Getenv("API_FOOTBALL_KEY"))
	if apiKey == "" {
		t.Skip("API_FOOTBALL_KEY is not set")
	}

	client := NewClient(apiKey)
	match, err := client.FindByID(evertonArsenalFixtureID)
	if err != nil {
		t.Fatalf("FindByID(%d) returned error: %v", evertonArsenalFixtureID, err)
	}

	if match.FixtureID != evertonArsenalFixtureID {
		t.Fatalf("expected fixture ID %d, got %d", evertonArsenalFixtureID, match.FixtureID)
	}
	if match.HomeTeam != "Arsenal" {
		t.Fatalf("expected home team Arsenal, got %q", match.HomeTeam)
	}
	if match.AwayTeam != "Everton" {
		t.Fatalf("expected away team Everton, got %q", match.AwayTeam)
	}
	if !strings.HasPrefix(match.Date, "2026-03-14") {
		t.Fatalf("expected fixture date to start with 2026-03-14, got %q", match.Date)
	}
}