# Referee Analyser

An HTTP service that analyses Premier League referee performance by combining
api-football statistics, news article scraping, and Nitter (Twitter) sentiment,
processed through Claude to produce a structured JSON report.

---

## Setup

```bash
export API_FOOTBALL_KEY=your_api_football_key
export ANTHROPIC_API_KEY=your_anthropic_key

go mod tidy
go run .
```

Listens on **:8081**.

---

## Usage

```bash
# By team names (works immediately on paid api-football plans)
curl -X POST http://localhost:8081/analyse \
  -H "Content-Type: application/json" \
  -d '{"home_team": "Arsenal", "away_team": "Chelsea", "date": "2026-03-10"}' \
  | jq .

# By fixture ID (works on free plans when you already know the api-football ID)
curl -X POST http://localhost:8081/analyse \
  -H "Content-Type: application/json" \
  -d '{"fixture_id": 1035274}' \
  | jq .

# Both provided: tries team names first, falls back to ID, and seeds the local fixture cache
curl -X POST http://localhost:8081/analyse \
  -H "Content-Type: application/json" \
  -d @sample-request.json | jq .
```

### Free-plan fixture cache

When api-football blocks team/date searches on the free tier, the service now:

- checks a local `fixture-cache.json` first
- tries public ESPN fixture lookup to confirm the match exists
- tells you to provide `fixture_id` once if the match is public but no api-football ID has been cached yet

After one successful request with `fixture_id`, future requests for the same
match can use just `home_team`, `away_team`, and `date` because the resolved
api-football ID is stored locally.

You can seed that cache without running a full analysis:

```bash
curl -X POST http://localhost:8081/fixtures/cache \
  -H "Content-Type: application/json" \
  -d '{"fixture_id": 123456}' | jq .
```

That stores the match mapping in `fixture-cache.json`. After that, requests to
`/analyse` can use the same match's teams and date.

You can also import a whole date range of fixture IDs into the same cache.
Existing entries are preserved and not overwritten.

If you only want the fixture IDs from api-football without writing anything to
the cache, use:

```bash
curl -X POST http://localhost:8081/fixtures/list \
  -H "Content-Type: application/json" \
  -d '{
    "start_date": "2026-03-14",
    "end_date": "2026-03-16"
  }' | jq .
```

```bash
curl -X POST http://localhost:8081/fixtures/import \
  -H "Content-Type: application/json" \
  -d '{
    "api_key": "your_api_football_key",
    "start_date": "2026-03-14",
    "end_date": "2026-03-16"
  }' | jq .
```

If `api_key` is omitted, the server uses its configured `API_FOOTBALL_KEY`.
Do not send the literal placeholder `your_api_football_key`.
Dates your plan cannot access are returned in `errors` and do not stop later
days in the requested range from being imported.

---

## Output schema

```json
{
  "match": {
    "fixture_id": 1035274,
    "home_team": "Arsenal",
    "away_team": "Chelsea",
    "score": "2 - 1",
    "date": "2026-03-10T15:00:00Z"
  },
  "head_referee": {
    "name": "Michael Oliver",
    "history": {
      "avg_yellow_cards": 3.8,
      "avg_red_cards": 0.1,
      "avg_fouls": 22.4,
      "avg_penalties": 0.3,
      "home_win_rate": 48.0,
      "fixtures": [...]
    },
    "sentiment_score": -0.4,
    "sentiment_label": "negative",
    "key_incidents": [
      "Controversial penalty award in 67th minute",
      "Missed foul in build-up to Arsenal's opener"
    ],
    "bias_indicators": [
      "Home win rate in Arsenal games (71%) significantly above season average (48%)"
    ],
    "overall_verdict": "Oliver had a difficult afternoon...",
    "confidence_level": "high"
  },
  "var_referee": { ... },
  "sources": {
    "articles": [
      {
        "source": "The Guardian",
        "title": "Arsenal beat Chelsea in contentious match",
        "url": "https://...",
        "excerpt": "Referee Michael Oliver was at the centre of..."
      }
    ],
    "tweets": [
      {
        "author": "@ChelseaFan92",
        "content": "That penalty was never a foul, Oliver is having a nightmare",
        "date": "2026-03-10"
      }
    ]
  }
}
```

---

## Pipeline

```
POST /analyse
     │
     ├─ 1. Resolve match (team names → fixture ID, or direct ID lookup)
     ├─ 2. Fetch VAR referee from lineups endpoint
     │
     ├─ 3. Parallel fetch
     │    ├─ Head ref historical fixtures + events (api-football)
     │    ├─ VAR ref historical fixtures + events (api-football)
     │    ├─ News articles (BBC Sport, Guardian, Sky Sports, The Athletic)
     │    └─ Tweets (Nitter, with 4-instance fallback)
     │
     ├─ 4. Parallel Claude analysis
     │    ├─ Head referee report
     │    └─ VAR referee report
     │
     └─ 5. Assemble + return JSON
```

---

## Notes

- **Nitter**: Public instances go up and down. The scraper tries 4 instances
  in order. If all fail, tweets are omitted and confidence is downgraded.
- **VAR data**: api-football only includes VAR officials on certain plan tiers.
  If unavailable, the VAR report will note this.
- **Rate limits**: api-football free tier is 100 req/day. The analyser makes
  ~3 + N requests per analysis (where N = number of historical fixtures). For
  a referee with 20 games this season, that's ~23 requests per call.
- **Free-plan lookup limits**: api-football free plans may block team/date
  fixture discovery for older dates or newer seasons. When that happens, seed
  `fixture-cache.json` with one successful `fixture_id` request and reuse the
  cached mapping for subsequent team/date lookups.
- **Piping to PDF**: pipe this service's output directly into the vet invoice
  PDF service pattern — replace the invoice schema with the referee report schema.
