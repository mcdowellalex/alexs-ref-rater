package analyser

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"ref-analyser/internal/football"
	"ref-analyser/internal/scraper"
)

const claudeAPI   = "https://api.anthropic.com/v1/messages"
const claudeModel = "claude-sonnet-4-20250514"

// RefereeReport is what Claude returns — the analysis fields only.
// Quantitative scoring and confidence are computed separately in main.go.
type RefereeReport struct {
	Name           string   `json:"name"`
	KeyIncidents   []string `json:"key_incidents"`
	OverallVerdict string   `json:"overall_verdict"`
}

type Client struct {
	apiKey     string
	httpClient *http.Client
}

func New(apiKey string) *Client {
	return &Client{
		apiKey: apiKey,
		httpClient: &http.Client{Timeout: 60 * time.Second},
	}
}

func (c *Client) AnalyseReferee(
	refName string,
	role string,
	history []football.FixtureWithStats,
	homeTeam, awayTeam string,
	articles []scraper.Article,
	tweets []scraper.Tweet,
) (*RefereeReport, error) {
	prompt := buildPrompt(refName, role, history, homeTeam, awayTeam, articles, tweets)

	systemPrompt := `You are an expert football analyst specialising in referee performance assessment.
You analyse statistical data, news articles, and social media sentiment to produce objective,
evidence-based evaluations of Premier League referees.

You MUST respond with a single valid JSON object — no preamble, no markdown fences.

Schema:
{
  "name": "string",
  "key_incidents":   ["string", ...],
  "overall_verdict": "string (2-3 sentences)"
}

You are responsible only for qualitative synthesis.
Do NOT invent or output numeric scores, confidence levels, or consensus labels.
Those are computed deterministically by the application.

key_incidents: specific decisions mentioned in sources (penalty calls, red cards,
  VAR reviews). Each one sentence. Do not repeat the same incident.

overall_verdict: 2–3 sentences. Summarise the referee's performance based on the
available evidence, explicitly acknowledging when evidence is thin or incomplete.`

	body, _ := json.Marshal(map[string]interface{}{
		"model":      claudeModel,
		"max_tokens": 1024,
		"system":     systemPrompt,
		"messages":   []map[string]string{{"role": "user", "content": prompt}},
	})

	req, err := http.NewRequest("POST", claudeAPI, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", c.apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("claude API request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)

	var envelope struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Error *struct{ Message string `json:"message"` } `json:"error"`
	}
	if err := json.Unmarshal(respBody, &envelope); err != nil {
		return nil, fmt.Errorf("failed to decode claude response: %w", err)
	}
	if envelope.Error != nil {
		return nil, fmt.Errorf("claude API error: %s", envelope.Error.Message)
	}

	var rawJSON string
	for _, block := range envelope.Content {
		if block.Type == "text" {
			rawJSON = block.Text
			break
		}
	}

	// Strip any accidental markdown fences
	rawJSON = strings.TrimPrefix(strings.TrimPrefix(rawJSON, "```json"), "```")
	rawJSON = strings.TrimSuffix(rawJSON, "```")
	rawJSON = strings.TrimSpace(rawJSON)

	var report RefereeReport
	if err := json.Unmarshal([]byte(rawJSON), &report); err != nil {
		return nil, fmt.Errorf("failed to parse claude JSON: %w\nraw: %s", err, rawJSON)
	}

	return &report, nil
}

// ── Prompt builder ────────────────────────────────────────────────────────────

func buildPrompt(
	refName, role string,
	history []football.FixtureWithStats,
	homeTeam, awayTeam string,
	articles []scraper.Article,
	tweets []scraper.Tweet,
) string {
	var sb strings.Builder

	sb.WriteString(fmt.Sprintf("## Referee: %s (%s)\n", refName, role))
	sb.WriteString(fmt.Sprintf("## Match: %s vs %s\n\n", homeTeam, awayTeam))

	// ── Statistical history ───────────────────────────────────────────────────
	sb.WriteString("### Historical statistics (current season, Premier League)\n\n")

	if len(history) == 0 {
		sb.WriteString("No historical data available.\n\n")
	} else {
		n := len(history)
		totalY, totalR, totalP, totalF, homeWins := 0, 0, 0, 0, 0
		gamesWithHome, gamesWithAway := 0, 0
		homeYellow, awayYellow := 0, 0 // cards given in games involving each team
		homePens, awayPens := 0, 0

		for _, f := range history {
			totalY += f.Stats.YellowCards
			totalR += f.Stats.RedCards
			totalP += f.Stats.Penalties
			totalF += f.Stats.Fouls
			if f.HomeGoals > f.AwayGoals {
				homeWins++
			}
			invH := fuzzyContains(f.HomeTeam, homeTeam) || fuzzyContains(f.AwayTeam, homeTeam)
			invA := fuzzyContains(f.HomeTeam, awayTeam) || fuzzyContains(f.AwayTeam, awayTeam)
			if invH {
				gamesWithHome++
				homeYellow += f.Stats.YellowCards
				homePens += f.Stats.Penalties
			}
			if invA {
				gamesWithAway++
				awayYellow += f.Stats.YellowCards
				awayPens += f.Stats.Penalties
			}
		}

		fn := float64(n)
		sb.WriteString(fmt.Sprintf("Games officiated this season: %d\n", n))
		sb.WriteString(fmt.Sprintf("Avg yellows/game:    %.1f\n", float64(totalY)/fn))
		sb.WriteString(fmt.Sprintf("Avg reds/game:       %.2f\n", float64(totalR)/fn))
		sb.WriteString(fmt.Sprintf("Avg penalties/game:  %.2f\n", float64(totalP)/fn))
		sb.WriteString(fmt.Sprintf("Avg fouls called:    %.1f\n", float64(totalF)/fn))
		sb.WriteString(fmt.Sprintf("Home win rate:       %.0f%% (%d/%d)\n\n", float64(homeWins)/fn*100, homeWins, n))

		// Per-team breakdown
		if gamesWithHome > 0 {
			sb.WriteString(fmt.Sprintf("Games involving %s: %d\n", homeTeam, gamesWithHome))
			sb.WriteString(fmt.Sprintf("  Avg yellows: %.1f  Avg penalties: %.2f\n\n",
				float64(homeYellow)/float64(gamesWithHome),
				float64(homePens)/float64(gamesWithHome)))
		}
		if gamesWithAway > 0 {
			sb.WriteString(fmt.Sprintf("Games involving %s: %d\n", awayTeam, gamesWithAway))
			sb.WriteString(fmt.Sprintf("  Avg yellows: %.1f  Avg penalties: %.2f\n\n",
				float64(awayYellow)/float64(gamesWithAway),
				float64(awayPens)/float64(gamesWithAway)))
		}

		// Recent form — last 5
		sb.WriteString("Recent 5 games:\n")
		start := n - 5
		if start < 0 { start = 0 }
		for _, f := range history[start:] {
			sb.WriteString(fmt.Sprintf("  %s  %s %d-%d %s  Y:%d R:%d P:%d\n",
				f.Date, f.HomeTeam, f.HomeGoals, f.AwayGoals, f.AwayTeam,
				f.Stats.YellowCards, f.Stats.RedCards, f.Stats.Penalties))
		}
		sb.WriteString("\n")
	}

	// ── News articles ─────────────────────────────────────────────────────────
	sb.WriteString("### News articles\n\n")
	if len(articles) == 0 {
		sb.WriteString("No articles found.\n\n")
	} else {
		for _, a := range articles {
			sb.WriteString(fmt.Sprintf("[%s] %s\n", a.Source, a.Title))
			if a.Excerpt != "" {
				sb.WriteString(a.Excerpt + "\n")
			}
			sb.WriteString("\n")
		}
	}

	// ── Tweets ────────────────────────────────────────────────────────────────
	sb.WriteString("### Social media (Twitter/X)\n\n")
	if len(tweets) == 0 {
		sb.WriteString("No tweets found.\n\n")
	} else {
		for _, t := range tweets {
			sb.WriteString(fmt.Sprintf("@%s: %s\n", t.Author, t.Content))
		}
		sb.WriteString("\n")
	}

	sb.WriteString("---\nAnalyse the above data and return your JSON assessment.\n")
	return sb.String()
}

func fuzzyContains(s, sub string) bool {
	s   = strings.ToLower(s)
	sub = strings.ToLower(sub)
	return strings.Contains(s, sub) || strings.Contains(sub, s)
}
