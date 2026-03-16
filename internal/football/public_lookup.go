package football

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// fixture id for march 14 everton v arsenal
// 1379259

const espnScoreboardURL = "https://site.api.espn.com/apis/site/v2/sports/soccer/eng.1/scoreboard"

type PublicFixture struct {
	Provider          string
	ProviderFixtureID string
	Date              string
	Kickoff           string
	HomeTeam          string
	AwayTeam          string
	Status            string
}

func (c *Client) findPublicFixture(homeTeam, awayTeam, date string) (*PublicFixture, error) {
	params := url.Values{}
	params.Set("dates", strings.ReplaceAll(date, "-", ""))

	req, err := http.NewRequest(http.MethodGet, espnScoreboardURL+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("public fixture lookup failed: %w", err)
	}
	defer resp.Body.Close()

	var payload struct {
		Events []struct {
			ID           string `json:"id"`
			Date         string `json:"date"`
			Competitions []struct {
				Competitors []struct {
					HomeAway string `json:"homeAway"`
					Team     struct {
						DisplayName string `json:"displayName"`
					} `json:"team"`
				} `json:"competitors"`
			} `json:"competitions"`
			Status struct {
				Type struct {
					Description string `json:"description"`
				} `json:"type"`
			} `json:"status"`
		} `json:"events"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}

	for _, event := range payload.Events {
		fixture := PublicFixture{
			Provider:          "ESPN",
			ProviderFixtureID: event.ID,
			Date:              date,
			Kickoff:           event.Date,
			Status:            event.Status.Type.Description,
		}

		for _, competitor := range firstCompetition(event.Competitions) {
			switch competitor.HomeAway {
			case "home":
				fixture.HomeTeam = competitor.Team.DisplayName
			case "away":
				fixture.AwayTeam = competitor.Team.DisplayName
			}
		}

		if teamsEqualish(fixture.HomeTeam, homeTeam) && teamsEqualish(fixture.AwayTeam, awayTeam) {
			return &fixture, nil
		}
		if teamsEqualish(fixture.HomeTeam, awayTeam) && teamsEqualish(fixture.AwayTeam, homeTeam) {
			return &fixture, nil
		}
	}

	return nil, nil
}

func firstCompetition(competitions []struct {
	Competitors []struct {
		HomeAway string `json:"homeAway"`
		Team     struct {
			DisplayName string `json:"displayName"`
		} `json:"team"`
	} `json:"competitors"`
}) []struct {
	HomeAway string `json:"homeAway"`
	Team     struct {
		DisplayName string `json:"displayName"`
	} `json:"team"`
} {
	if len(competitions) == 0 {
		return nil
	}
	return competitions[0].Competitors
}

func teamsEqualish(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return normalizeFixtureToken(a) == normalizeFixtureToken(b) || fuzzyMatch(a, b)
}