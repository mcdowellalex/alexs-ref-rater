package main

// ── Inbound request ───────────────────────────────────────────────────────────

type AnalyseRequest struct {
	FixtureID int    `json:"fixture_id,omitempty"`
	HomeTeam  string `json:"home_team,omitempty"`
	AwayTeam  string `json:"away_team,omitempty"`
	Date      string `json:"date,omitempty"`
}

type SeedFixtureCacheRequest struct {
	FixtureID int `json:"fixture_id"`
}

type ImportFixtureRangeRequest struct {
	APIKey    string `json:"api_key,omitempty"`
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
}

type ListFixtureRangeRequest struct {
	APIKey    string `json:"api_key,omitempty"`
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
}

type SeedFixtureCacheResponse struct {
	Cached bool              `json:"cached"`
	Match  SeededFixtureMatch `json:"match"`
}

type ImportFixtureRangeResponse struct {
	StartDate     string               `json:"start_date"`
	EndDate       string               `json:"end_date"`
	DaysProcessed int                  `json:"days_processed"`
	ImportedCount int                  `json:"imported_count"`
	SkippedCount  int                  `json:"skipped_count"`
	Fixtures      []SeededFixtureMatch `json:"fixtures"`
	Errors        []ImportRangeError   `json:"errors,omitempty"`
}

type ListFixtureRangeResponse struct {
	StartDate     string               `json:"start_date"`
	EndDate       string               `json:"end_date"`
	DaysProcessed int                  `json:"days_processed"`
	Fixtures      []SeededFixtureMatch `json:"fixtures"`
	Errors        []ImportRangeError   `json:"errors,omitempty"`
}

type ImportRangeError struct {
	Date    string `json:"date"`
	Message string `json:"message"`
}

type SeededFixtureMatch struct {
	FixtureID int    `json:"fixture_id"`
	HomeTeam  string `json:"home_team"`
	AwayTeam  string `json:"away_team"`
	Date      string `json:"date"`
}

// ── api-football types ────────────────────────────────────────────────────────

type Fixture struct {
	ID     int    `json:"id"`
	Date   string `json:"date"`
	Status struct {
		Short string `json:"short"`
	} `json:"status"`
}

type Team struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type Goals struct {
	Home *int `json:"home"`
	Away *int `json:"away"`
}

type MatchInfo struct {
	Fixture Fixture `json:"fixture"`
	League  struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"league"`
	Teams struct {
		Home Team `json:"home"`
		Away Team `json:"away"`
	} `json:"teams"`
	Goals Goals `json:"goals"`
}

type RefereeStat struct {
	FixtureID   int    `json:"fixture_id"`
	Date        string `json:"date"`
	HomeTeam    string `json:"home_team"`
	AwayTeam    string `json:"away_team"`
	HomeGoals   int    `json:"home_goals"`
	AwayGoals   int    `json:"away_goals"`
	YellowCards int    `json:"yellow_cards"`
	RedCards    int    `json:"red_cards"`
	Fouls       int    `json:"fouls"`
	Penalties   int    `json:"penalties"`
}

type RefereeHistory struct {
	Name     string        `json:"name"`
	Fixtures []RefereeStat `json:"fixtures"`

	AvgYellowCards    float64 `json:"avg_yellow_cards"`
	AvgRedCards       float64 `json:"avg_red_cards"`
	AvgFouls          float64 `json:"avg_fouls"`
	AvgPenalties      float64 `json:"avg_penalties"`
	HomeWinRate       float64 `json:"home_win_rate"`
	InvolvingHomeTeam []RefereeStat `json:"involving_home_team"`
	InvolvingAwayTeam []RefereeStat `json:"involving_away_team"`
}

// ── Scraped content ───────────────────────────────────────────────────────────

type Article struct {
	Source  string `json:"source"`
	Title   string `json:"title"`
	URL     string `json:"url"`
	Excerpt string `json:"excerpt"`
}

type Tweet struct {
	Author  string `json:"author"`
	Content string `json:"content"`
	Date    string `json:"date"`
}

// ── Sentiment types ───────────────────────────────────────────────────────────

// ValenceLabel is the direction and strength of overall sentiment.
// Maps to score bands:
//   strongly_negative  ≤ −0.6
//   negative           −0.6 to −0.2
//   mixed              −0.2 to +0.2
//   positive           +0.2 to +0.6
//   strongly_positive  ≥ +0.6
type ValenceLabel string

const (
	ValenceStronglyNegative ValenceLabel = "strongly_negative"
	ValenceNegative         ValenceLabel = "negative"
	ValenceMixed            ValenceLabel = "mixed"
	ValencePositive         ValenceLabel = "positive"
	ValenceStronglyPositive ValenceLabel = "strongly_positive"
)

// ConsensusLabel describes how much agreement exists across sources.
//   unanimous   ≥ 80% of sources agree on direction
//   majority    60–80% agreement
//   split       40–60% — roughly even opinion
//   polarised   strong disagreement split along fan/neutral lines
type ConsensusLabel string

const (
	ConsensusUnanimous  ConsensusLabel = "unanimous"
	ConsensusMajority   ConsensusLabel = "majority"
	ConsensusSplit      ConsensusLabel = "split"
	ConsensusPolarised  ConsensusLabel = "polarised"
)

// ConfidenceLevel reflects the volume of data available for analysis.
// Thresholds are computed from article and tweet counts, not guessed.
//   high    ≥ 5 articles AND ≥ 20 tweets
//   medium  2–4 articles OR 5–19 tweets
//   low     0–1 articles AND < 5 tweets
type ConfidenceLevel string

const (
	ConfidenceHigh   ConfidenceLevel = "high"
	ConfidenceMedium ConfidenceLevel = "medium"
	ConfidenceLow    ConfidenceLevel = "low"
)

// SourceSentiment holds the independent score for each data source category.
// Combined into overall_score using fixed weights:
//   press × 0.50 + social × 0.35 + statistical × 0.15
type SourceSentiment struct {
	// PressScore is derived from news article tone (−1.0 to +1.0).
	// Reporters are considered more reliable signal than fans.
	PressScore float64 `json:"press_score"`

	// SocialScore is derived from tweet sentiment (−1.0 to +1.0).
	// Higher noise than press; weighted accordingly.
	SocialScore float64 `json:"social_score"`

	// StatisticalScore reflects whether the ref's decisions align with
	// historical norms. Expressed as a bias signal (−1.0 = strong bias,
	// 0.0 = neutral, +1.0 = unusually fair/consistent).
	// This is NOT a positive/negative sentiment — it's a neutrality indicator.
	StatisticalScore float64 `json:"statistical_score"`
}

// ConfidenceMetrics holds the raw counts used to derive ConfidenceLevel.
type ConfidenceMetrics struct {
	ArticleCount    int             `json:"article_count"`
	TweetCount      int             `json:"tweet_count"`
	Level           ConfidenceLevel `json:"level"`
	LimitingFactor  string          `json:"limiting_factor,omitempty"` // e.g. "only 1 article found"
}

// ── Output ────────────────────────────────────────────────────────────────────

type AnalysisReport struct {
	Match struct {
		FixtureID int    `json:"fixture_id"`
		HomeTeam  string `json:"home_team"`
		AwayTeam  string `json:"away_team"`
		Score     string `json:"score"`
		Date      string `json:"date"`
	} `json:"match"`

	HeadRef RefereeReport `json:"head_referee"`
	VARRef  RefereeReport `json:"var_referee"`

	Sources struct {
		Articles []Article `json:"articles"`
		Tweets   []Tweet   `json:"tweets"`
	} `json:"sources"`
}

// RefereeReport is the expanded per-referee section of the output.
type RefereeReport struct {
	Name    string         `json:"name"`
	History RefereeHistory `json:"history"`

	// OverallScore is the weighted composite: press×0.5 + social×0.35 + statistical×0.15
	OverallScore float64      `json:"overall_score"`
	Valence      ValenceLabel `json:"valence"`

	// Consensus describes how much sources agree with each other.
	Consensus ConsensusLabel `json:"consensus"`

	// BySource holds the individual scores before weighting.
	BySource SourceSentiment `json:"by_source"`

	// Confidence is derived from article/tweet counts — not a subjective call.
	Confidence ConfidenceMetrics `json:"confidence"`

	// KeyIncidents are specific decisions mentioned across sources.
	KeyIncidents []string `json:"key_incidents"`

	// BiasIndicators are statistical patterns suggesting systematic bias
	// toward/against the home team or a specific club.
	BiasIndicators []string `json:"bias_indicators"`

	// OverallVerdict is a 2–3 sentence human-readable summary.
	OverallVerdict string `json:"overall_verdict"`
}
