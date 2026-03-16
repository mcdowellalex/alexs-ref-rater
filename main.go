package main

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"ref-analyser/internal/analyser"
	"ref-analyser/internal/football"
	"ref-analyser/internal/scraper"
)

func main() {
	apiFootballKey := requireEnv("API_FOOTBALL_KEY")
	claudeKey := requireEnv("ANTHROPIC_API_KEY")

	fc := football.NewClient(apiFootballKey)
	sc := scraper.New()
	ac := analyser.New(claudeKey)

	mux := http.NewServeMux()
	mux.HandleFunc("/analyse", methodHandler(http.MethodPost, makeHandler(fc, sc, ac)))
	mux.HandleFunc("/fixtures/cache", methodHandler(http.MethodPost, makeFixtureCacheHandler(fc)))
	mux.HandleFunc("/fixtures/list", methodHandler(http.MethodPost, makeFixtureListHandler(apiFootballKey)))
	mux.HandleFunc("/fixtures/import", methodHandler(http.MethodPost, makeFixtureImportHandler(apiFootballKey)))
	mux.HandleFunc("/health", methodHandler(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	}))

	log.Println("ref-analyser listening on :8081")
	log.Fatal(http.ListenAndServe(":8081", mux))
}

func makeHandler(fc *football.Client, sc *scraper.Scraper, ac *analyser.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req AnalyseRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			httpError(w, "invalid request body: "+err.Error(), http.StatusBadRequest)
			return
		}

		report, err := runAnalysis(fc, sc, ac, req)
		if err != nil {
			log.Printf("analysis error: %v", err)
			httpError(w, err.Error(), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		enc.Encode(report)
	}
}

func makeFixtureCacheHandler(fc *football.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req SeedFixtureCacheRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			httpError(w, "invalid request body: "+err.Error(), http.StatusBadRequest)
			return
		}
		if req.FixtureID <= 0 {
			httpError(w, "fixture_id must be a positive integer", http.StatusBadRequest)
			return
		}

		match, err := fc.FindByID(req.FixtureID)
		if err != nil {
			httpError(w, "could not seed fixture cache: "+err.Error(), http.StatusBadGateway)
			return
		}

		resp := SeedFixtureCacheResponse{
			Cached: true,
			Match: SeededFixtureMatch{
				FixtureID: match.FixtureID,
				Date:      match.Date,
				HomeTeam:  match.HomeTeam,
				AwayTeam:  match.AwayTeam,
			},
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}
}

func makeFixtureImportHandler(defaultAPIKey string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req ImportFixtureRangeRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			httpError(w, "invalid request body: "+err.Error(), http.StatusBadRequest)
			return
		}
		if req.StartDate == "" || req.EndDate == "" {
			httpError(w, "start_date and end_date are required", http.StatusBadRequest)
			return
		}

		apiKey := strings.TrimSpace(req.APIKey)
		if apiKey == "your_api_football_key" {
			httpError(w, "replace api_key placeholder with a real api-football key or omit api_key to use the server default", http.StatusBadRequest)
			return
		}
		if apiKey == "" {
			apiKey = defaultAPIKey
		}

		client := football.NewClient(apiKey)
		result, err := client.ImportFixtureRange(req.StartDate, req.EndDate)
		if err != nil {
			httpError(w, "could not import fixtures: "+err.Error(), http.StatusBadGateway)
			return
		}

		resp := ImportFixtureRangeResponse{
			StartDate:     result.StartDate,
			EndDate:       result.EndDate,
			DaysProcessed: result.DaysProcessed,
			ImportedCount: result.ImportedCount,
			SkippedCount:  result.SkippedCount,
			Fixtures:      make([]SeededFixtureMatch, 0, len(result.Fixtures)),
			Errors:        make([]ImportRangeError, 0, len(result.Errors)),
		}
		for _, fixture := range result.Fixtures {
			resp.Fixtures = append(resp.Fixtures, SeededFixtureMatch{
				FixtureID: fixture.FixtureID,
				HomeTeam:  fixture.HomeTeam,
				AwayTeam:  fixture.AwayTeam,
				Date:      fixture.Date,
			})
		}
		for _, importErr := range result.Errors {
			resp.Errors = append(resp.Errors, ImportRangeError{
				Date:    importErr.Date,
				Message: importErr.Message,
			})
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}
}

func makeFixtureListHandler(defaultAPIKey string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req ListFixtureRangeRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			httpError(w, "invalid request body: "+err.Error(), http.StatusBadRequest)
			return
		}
		if req.StartDate == "" || req.EndDate == "" {
			httpError(w, "start_date and end_date are required", http.StatusBadRequest)
			return
		}

		apiKey := strings.TrimSpace(req.APIKey)
		if apiKey == "your_api_football_key" {
			httpError(w, "replace api_key placeholder with a real api-football key or omit api_key to use the server default", http.StatusBadRequest)
			return
		}
		if apiKey == "" {
			apiKey = defaultAPIKey
		}

		client := football.NewClient(apiKey)
		result, err := client.ListFixtureRange(req.StartDate, req.EndDate)
		if err != nil {
			httpError(w, "could not list fixtures: "+err.Error(), http.StatusBadGateway)
			return
		}

		resp := ListFixtureRangeResponse{
			StartDate:     result.StartDate,
			EndDate:       result.EndDate,
			DaysProcessed: result.DaysProcessed,
			Fixtures:      make([]SeededFixtureMatch, 0, len(result.Fixtures)),
			Errors:        make([]ImportRangeError, 0, len(result.Errors)),
		}
		for _, fixture := range result.Fixtures {
			resp.Fixtures = append(resp.Fixtures, SeededFixtureMatch{
				FixtureID: fixture.FixtureID,
				HomeTeam:  fixture.HomeTeam,
				AwayTeam:  fixture.AwayTeam,
				Date:      fixture.Date,
			})
		}
		for _, listErr := range result.Errors {
			resp.Errors = append(resp.Errors, ImportRangeError{
				Date:    listErr.Date,
				Message: listErr.Message,
			})
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}
}

// runAnalysis orchestrates the full pipeline.
func runAnalysis(fc *football.Client, sc *scraper.Scraper, ac *analyser.Client, req AnalyseRequest) (*AnalysisReport, error) {

	// ── Step 1: Resolve the match ─────────────────────────────────────────────
	log.Println("step 1: resolving match...")
	var match *football.MatchResult
	var err error

	if req.HomeTeam != "" && req.AwayTeam != "" && req.Date != "" {
		match, err = fc.FindByTeams(req.HomeTeam, req.AwayTeam, req.Date)
		if err != nil && req.FixtureID > 0 {
			log.Printf("team name lookup failed (%v), falling back to fixture ID", err)
			match, err = fc.FindByID(req.FixtureID)
		}
	} else if req.FixtureID > 0 {
		match, err = fc.FindByID(req.FixtureID)
	} else {
		return nil, fmt.Errorf("provide either (home_team + away_team + date) or fixture_id")
	}

	if err != nil {
		return nil, fmt.Errorf("could not resolve match: %w", err)
	}
	log.Printf("resolved: %s vs %s (fixture %d), head ref: %s",
		match.HomeTeam, match.AwayTeam, match.FixtureID, match.HeadRef)

	// ── Step 2: Fetch VAR ref ─────────────────────────────────────────────────
	log.Println("step 2: fetching VAR referee...")
	varRef, err := fc.FetchVARRef(match.FixtureID)
	if err != nil {
		log.Printf("VAR ref fetch failed (non-fatal): %v", err)
		varRef = "Unknown"
	}
	match.VARRef = varRef
	log.Printf("VAR ref: %s", varRef)

	// ── Step 3: Parallel data fetch ───────────────────────────────────────────
	// Ref history (both refs), news articles, and tweets all run concurrently.
	log.Println("step 3: parallel data fetch (ref history, news, tweets)...")

	season := currentSeason()

	var (
		headRefHistory []football.FixtureWithStats
		varRefHistory  []football.FixtureWithStats
		articles       []scraper.Article
		tweets         []scraper.Tweet
		varTweets      []scraper.Tweet
	)

	g := new(errgroup.Group)

	g.Go(func() error {
		h, err := fc.FetchRefHistory(match.HeadRef, season)
		if err != nil {
			log.Printf("head ref history fetch failed (non-fatal): %v", err)
			return nil // non-fatal
		}
		headRefHistory = h
		log.Printf("head ref history: %d fixtures", len(h))
		return nil
	})

	g.Go(func() error {
		if match.VARRef == "Unknown" || match.VARRef == "VAR not listed" {
			return nil
		}
		h, err := fc.FetchRefHistory(match.VARRef, season)
		if err != nil {
			log.Printf("VAR ref history fetch failed (non-fatal): %v", err)
			return nil
		}
		varRefHistory = h
		log.Printf("VAR ref history: %d fixtures", len(h))
		return nil
	})

	g.Go(func() error {
		articles = sc.FetchNewsArticles(match.HeadRef, match.HomeTeam, match.AwayTeam, 4)
		log.Printf("news articles scraped: %d", len(articles))
		return nil
	})

	g.Go(func() error {
		tweets = sc.FetchTweets(match.HeadRef, match.HomeTeam, match.AwayTeam, 20)
		log.Printf("tweets scraped: %d", len(tweets))
		return nil
	})

	if err := g.Wait(); err != nil {
		return nil, err
	}

	// ── Step 4: Claude analysis ───────────────────────────────────────────────
	log.Println("step 4: running Claude analysis...")

	var headReport *analyser.RefereeReport
	var varReport  *analyser.RefereeReport

	g2 := new(errgroup.Group)

	g2.Go(func() error {
		r, err := ac.AnalyseReferee(
			match.HeadRef, "Head Referee",
			headRefHistory,
			match.HomeTeam, match.AwayTeam,
			articles, tweets,
		)
		if err != nil {
			log.Printf("head ref analysis failed, falling back to degraded report: %v", err)
			headReport = fallbackRefereeReport(match.HeadRef, "Head Referee", len(headRefHistory), len(articles), len(tweets), err)
			return nil
		}
		headReport = r
		return nil
	})

	g2.Go(func() error {
		if match.VARRef == "Unknown" || match.VARRef == "VAR not listed" {
			varReport = &analyser.RefereeReport{
				Name:           match.VARRef,
				OverallVerdict: "VAR referee information not available for this fixture.",
			}
			return nil
		}

		// For VAR, fetch tweets specifically mentioning VAR decisions
		varTweets = sc.FetchTweets(match.VARRef+" VAR", match.HomeTeam, match.AwayTeam, 20)

		r, err := ac.AnalyseReferee(
			match.VARRef, "VAR Referee",
			varRefHistory,
			match.HomeTeam, match.AwayTeam,
			articles, // reuse same articles — most will mention VAR too
			varTweets,
		)
		if err != nil {
			log.Printf("VAR ref analysis failed, falling back to degraded report: %v", err)
			varReport = fallbackRefereeReport(match.VARRef, "VAR Referee", len(varRefHistory), len(articles), len(varTweets), err)
			return nil
		}
		varReport = r
		return nil
	})

	if err := g2.Wait(); err != nil {
		return nil, err
	}

	// ── Step 5: Assemble report ───────────────────────────────────────────────
	log.Println("step 5: assembling final report...")

	report := &AnalysisReport{}

	report.Match.FixtureID = match.FixtureID
	report.Match.HomeTeam  = match.HomeTeam
	report.Match.AwayTeam  = match.AwayTeam
	report.Match.Date      = match.Date
	report.Match.Score     = formatScore(match.HomeGoals, match.AwayGoals)

	report.HeadRef = toRefereeReport(headReport, headRefHistory, match.HomeTeam, match.AwayTeam, articles, tweets)
	report.VARRef  = toRefereeReport(varReport, varRefHistory, match.HomeTeam, match.AwayTeam, articles, varTweets)

	// Convert scraper types to output types
	report.Sources.Articles = make([]Article, len(articles))
	for i, a := range articles {
		report.Sources.Articles[i] = Article{
			Source:  a.Source,
			Title:   a.Title,
			URL:     a.URL,
			Excerpt: a.Excerpt,
		}
	}

	report.Sources.Tweets = make([]Tweet, len(tweets))
	for i, t := range tweets {
		report.Sources.Tweets[i] = Tweet{
			Author:  t.Author,
			Content: t.Content,
			Date:    t.Date,
		}
	}

	return report, nil
}

// ── Helpers ───────────────────────────────────────────────────────────────────

// toRefereeReport maps an analyser.RefereeReport + raw history into the output RefereeReport.
// Confidence is computed here from concrete counts — not delegated to Claude.
func toRefereeReport(ar *analyser.RefereeReport, history []football.FixtureWithStats, homeTeam string, awayTeam string, articles []scraper.Article, tweets []scraper.Tweet) RefereeReport {
	if ar == nil {
		return RefereeReport{
			Confidence: computeConfidence(len(articles), len(tweets)),
			History: RefereeHistory{
				Fixtures:          []RefereeStat{},
				InvolvingHomeTeam: []RefereeStat{},
				InvolvingAwayTeam: []RefereeStat{},
			},
		}
	}

	bySource := computeSourceSentiment(history, homeTeam, awayTeam, articles, tweets)
	overallScore := computeOverallScore(bySource)
	biasIndicators := buildBiasIndicators(history, homeTeam, awayTeam)

	rr := RefereeReport{
		Name:           ar.Name,
		OverallScore:   overallScore,
		Valence:        valenceForScore(overallScore),
		Consensus:      consensusForScores(bySource),
		BySource:       bySource,
		KeyIncidents:   ar.KeyIncidents,
		BiasIndicators: biasIndicators,
		OverallVerdict: ar.OverallVerdict,
		Confidence:     computeConfidence(len(articles), len(tweets)),
	}

	// Build history aggregates
	rh := RefereeHistory{
		Name:              ar.Name,
		Fixtures:          make([]RefereeStat, 0, len(history)),
		InvolvingHomeTeam: make([]RefereeStat, 0),
		InvolvingAwayTeam: make([]RefereeStat, 0),
	}

	if n := len(history); n > 0 {
		totalY, totalR, totalP, totalF, homeWins := 0, 0, 0, 0, 0
		for _, f := range history {
			totalY += f.Stats.YellowCards
			totalR += f.Stats.RedCards
			totalP += f.Stats.Penalties
			totalF += f.Stats.Fouls
			if f.HomeGoals > f.AwayGoals {
				homeWins++
			}
			stat := RefereeStat{
				FixtureID:   f.FixtureID,
				Date:        f.Date,
				HomeTeam:    f.HomeTeam,
				AwayTeam:    f.AwayTeam,
				HomeGoals:   f.HomeGoals,
				AwayGoals:   f.AwayGoals,
				YellowCards: f.Stats.YellowCards,
				RedCards:    f.Stats.RedCards,
				Fouls:       f.Stats.Fouls,
				Penalties:   f.Stats.Penalties,
			}
			rh.Fixtures = append(rh.Fixtures, stat)
			if fixtureInvolvesTeam(f, homeTeam) {
				rh.InvolvingHomeTeam = append(rh.InvolvingHomeTeam, stat)
			}
			if fixtureInvolvesTeam(f, awayTeam) {
				rh.InvolvingAwayTeam = append(rh.InvolvingAwayTeam, stat)
			}
		}
		fn := float64(n)
		rh.AvgYellowCards = float64(totalY) / fn
		rh.AvgRedCards    = float64(totalR) / fn
		rh.AvgFouls       = float64(totalF) / fn
		rh.AvgPenalties   = float64(totalP) / fn
		rh.HomeWinRate    = float64(homeWins) / fn * 100
	}

	rr.History = rh
	return rr
}

func fallbackRefereeReport(name string, role string, historyCount int, articleCount int, tweetCount int, cause error) *analyser.RefereeReport {
	verdict := fmt.Sprintf(
		"Automated %s analysis is temporarily unavailable because the Anthropic request failed. Returning a degraded report built from collected source counts only: %d history fixtures, %d articles, %d tweets.",
		strings.ToLower(role),
		historyCount,
		articleCount,
		tweetCount,
	)
	if cause != nil {
		verdict += " Upstream error: " + cause.Error()
	}

	return &analyser.RefereeReport{
		Name:           name,
		KeyIncidents:   []string{},
		OverallVerdict: verdict,
	}
}

func computeSourceSentiment(history []football.FixtureWithStats, homeTeam string, awayTeam string, articles []scraper.Article, tweets []scraper.Tweet) SourceSentiment {
	return SourceSentiment{
		PressScore:       sentimentScoreFromArticles(articles),
		SocialScore:      sentimentScoreFromTweets(tweets),
		StatisticalScore: statisticalScoreFromHistory(history, homeTeam, awayTeam),
	}
}

func sentimentScoreFromArticles(articles []scraper.Article) float64 {
	texts := make([]string, 0, len(articles))
	for _, article := range articles {
		texts = append(texts, article.Title+" "+article.Excerpt)
	}
	return sentimentScoreFromTexts(texts)
}

func sentimentScoreFromTweets(tweets []scraper.Tweet) float64 {
	texts := make([]string, 0, len(tweets))
	for _, tweet := range tweets {
		texts = append(texts, tweet.Content)
	}
	return sentimentScoreFromTexts(texts)
}

func sentimentScoreFromTexts(texts []string) float64 {
	if len(texts) == 0 {
		return 0
	}

	positiveTerms := []string{"good", "excellent", "solid", "fair", "calm", "composed", "correct", "consistent", "well", "strong", "controlled", "praised"}
	negativeTerms := []string{"poor", "awful", "terrible", "controversial", "wrong", "missed", "harsh", "soft", "nightmare", "disgrace", "bias", "biased", "error", "mistake", "inconsistent", "bad"}

	var total float64
	for _, text := range texts {
		text = strings.ToLower(text)
		positiveCount := countTermHits(text, positiveTerms)
		negativeCount := countTermHits(text, negativeTerms)
		total += float64(positiveCount-negativeCount) / float64(positiveCount+negativeCount+1)
	}

	return clamp(total/float64(len(texts)), -1, 1)
}

func countTermHits(text string, terms []string) int {
	count := 0
	for _, term := range terms {
		count += strings.Count(text, term)
	}
	return count
}

func statisticalScoreFromHistory(history []football.FixtureWithStats, homeTeam string, awayTeam string) float64 {
	if len(history) == 0 {
		return 0
	}

	base := averageFixtureStats(history)
	anomalies := make([]float64, 0, 6)
	for _, team := range []string{homeTeam, awayTeam} {
		teamFixtures := filterFixturesForTeam(history, team)
		if len(teamFixtures) == 0 {
			continue
		}
		teamStats := averageFixtureStats(teamFixtures)
		anomalies = append(anomalies,
			scaledDeviation(teamStats.Yellows, base.Yellows, 1.0),
			scaledDeviation(teamStats.Reds, base.Reds, 0.2),
			scaledDeviation(teamStats.Penalties, base.Penalties, 0.25),
		)
	}
	if len(anomalies) == 0 {
		return 0
	}

	var total float64
	for _, anomaly := range anomalies {
		total += anomaly
	}
	avgAnomaly := total / float64(len(anomalies))
	return clamp(0.8-avgAnomaly*1.6, -1, 1)
}

type avgStats struct {
	Yellows   float64
	Reds      float64
	Penalties float64
}

func averageFixtureStats(history []football.FixtureWithStats) avgStats {
	if len(history) == 0 {
		return avgStats{}
	}

	var total avgStats
	for _, fixture := range history {
		total.Yellows += float64(fixture.Stats.YellowCards)
		total.Reds += float64(fixture.Stats.RedCards)
		total.Penalties += float64(fixture.Stats.Penalties)
	}
	denominator := float64(len(history))
	return avgStats{
		Yellows:   total.Yellows / denominator,
		Reds:      total.Reds / denominator,
		Penalties: total.Penalties / denominator,
	}
}

func filterFixturesForTeam(history []football.FixtureWithStats, team string) []football.FixtureWithStats {
	fixtures := make([]football.FixtureWithStats, 0)
	for _, fixture := range history {
		if fixtureInvolvesTeam(fixture, team) {
			fixtures = append(fixtures, fixture)
		}
	}
	return fixtures
}

func scaledDeviation(value float64, baseline float64, floor float64) float64 {
	denominator := math.Max(floor, baseline)
	return clamp(math.Abs(value-baseline)/denominator, 0, 1)
}

func buildBiasIndicators(history []football.FixtureWithStats, homeTeam string, awayTeam string) []string {
	if len(history) == 0 {
		return []string{}
	}

	baseline := averageFixtureStats(history)
	indicators := make([]string, 0, 4)
	for _, team := range []string{homeTeam, awayTeam} {
		teamFixtures := filterFixturesForTeam(history, team)
		if len(teamFixtures) == 0 {
			continue
		}
		stats := averageFixtureStats(teamFixtures)
		if math.Abs(stats.Yellows-baseline.Yellows) >= 1.0 {
			indicators = append(indicators, fmt.Sprintf("Yellow cards in %s-involved games average %.1f versus %.1f overall.", team, stats.Yellows, baseline.Yellows))
		}
		if math.Abs(stats.Penalties-baseline.Penalties) >= 0.25 {
			indicators = append(indicators, fmt.Sprintf("Penalties in %s-involved games average %.2f versus %.2f overall.", team, stats.Penalties, baseline.Penalties))
		}
		if len(indicators) >= 3 {
			break
		}
	}
	return indicators
}

func computeOverallScore(bySource SourceSentiment) float64 {
	return clamp(bySource.PressScore*0.50+bySource.SocialScore*0.35+bySource.StatisticalScore*0.15, -1, 1)
}

func valenceForScore(score float64) ValenceLabel {
	switch {
	case score <= -0.6:
		return ValenceStronglyNegative
	case score <= -0.2:
		return ValenceNegative
	case score < 0.2:
		return ValenceMixed
	case score < 0.6:
		return ValencePositive
	default:
		return ValenceStronglyPositive
	}
}

func consensusForScores(bySource SourceSentiment) ConsensusLabel {
	press := scoreDirection(bySource.PressScore)
	social := scoreDirection(bySource.SocialScore)
	statistical := scoreDirection(bySource.StatisticalScore)

	if press != 0 && social != 0 && press != social && math.Abs(bySource.PressScore-bySource.SocialScore) >= 0.5 {
		return ConsensusPolarised
	}

	positive := 0
	negative := 0
	for _, direction := range []int{press, social, statistical} {
		switch direction {
		case 1:
			positive++
		case -1:
			negative++
		}
	}

	switch {
	case positive == 3 || negative == 3:
		return ConsensusUnanimous
	case positive >= 2 || negative >= 2:
		return ConsensusMajority
	case positive > 0 && negative > 0:
		return ConsensusPolarised
	default:
		return ConsensusSplit
	}
}

func scoreDirection(score float64) int {
	switch {
	case score >= 0.2:
		return 1
	case score <= -0.2:
		return -1
	default:
		return 0
	}
}

func clamp(value float64, min float64, max float64) float64 {
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}

func fixtureInvolvesTeam(f football.FixtureWithStats, team string) bool {
	if team == "" {
		return false
	}
	team = strings.ToLower(team)
	home := strings.ToLower(f.HomeTeam)
	away := strings.ToLower(f.AwayTeam)
	return strings.Contains(home, team) || strings.Contains(team, home) || strings.Contains(away, team) || strings.Contains(team, away)
}

// computeConfidence derives a ConfidenceMetrics from raw source counts.
// Thresholds match the schema documented in types.go.
func computeConfidence(articleCount, tweetCount int) ConfidenceMetrics {
	cm := ConfidenceMetrics{
		ArticleCount: articleCount,
		TweetCount:   tweetCount,
	}

	switch {
	case articleCount >= 5 && tweetCount >= 20:
		cm.Level = ConfidenceHigh

	case articleCount >= 2 || tweetCount >= 5:
		cm.Level = ConfidenceMedium
		if articleCount < 2 {
			cm.LimitingFactor = fmt.Sprintf("only %d article(s) found", articleCount)
		} else if tweetCount < 5 {
			cm.LimitingFactor = fmt.Sprintf("only %d tweet(s) found", tweetCount)
		}

	default:
		cm.Level = ConfidenceLow
		cm.LimitingFactor = fmt.Sprintf("%d article(s), %d tweet(s) — insufficient data", articleCount, tweetCount)
	}

	return cm
}

func formatScore(home, away *int) string {
	if home == nil || away == nil {
		return "vs"
	}
	return strconv.Itoa(*home) + " - " + strconv.Itoa(*away)
}

func currentSeason() int {
	year := time.Now().Year()
	// PL season: Aug–May. If we're Jan–May, season started last year.
	if time.Now().Month() < time.August {
		year--
	}
	return year
}

func requireEnv(key string) string {
	v := os.Getenv(key)
	if v == "" {
		log.Fatalf("required environment variable %s is not set", key)
	}
	return v
}

func methodHandler(method string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method {
			w.Header().Set("Allow", method)
			httpError(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		next(w, r)
	}
}

func httpError(w http.ResponseWriter, msg string, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
