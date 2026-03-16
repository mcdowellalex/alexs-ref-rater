package scraper

import (
	"fmt"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
)

// Tweet is a scraped tweet from Nitter.
type Tweet struct {
	Author  string
	Content string
	Date    string
}

// nitterInstances is an ordered list of public Nitter instances.
// We try them in order and move on if one is down.
var nitterInstances = []string{
	"https://nitter.net",
	"https://nitter.privacydev.net",
	"https://nitter.poast.org",
	"https://nitter.catsarch.com",
}

// FetchTweets searches Nitter for tweets mentioning the referee and match.
// It tries each instance in order until one succeeds.
func (s *Scraper) FetchTweets(refName, homeTeam, awayTeam string, max int) []Tweet {
	query := buildTwitterQuery(refName, homeTeam, awayTeam)

	for _, instance := range nitterInstances {
		tweets, err := s.fetchFromNitter(instance, query, max)
		if err == nil && len(tweets) > 0 {
			return tweets
		}
	}

	// All instances failed — return empty rather than error
	// (Twitter data is supplementary, not critical)
	return []Tweet{}
}

func (s *Scraper) fetchFromNitter(instance, query string, max int) ([]Tweet, error) {
	searchURL := fmt.Sprintf("%s/search?q=%s&f=tweets", instance, urlEncodeQuery(query))

	// Nitter can be slow — give it a dedicated timeout
	oldTimeout := s.client.Timeout
	s.client.Timeout = 8 * time.Second
	defer func() { s.client.Timeout = oldTimeout }()

	resp, err := s.get(searchURL)
	if err != nil {
		return nil, fmt.Errorf("nitter %s unreachable: %w", instance, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("nitter %s returned %d", instance, resp.StatusCode)
	}

	doc, err := goquery.NewDocumentFromReader(resp.Body)
	if err != nil {
		return nil, err
	}

	tweets := make([]Tweet, 0, max)

	// Nitter's tweet structure:
	//   .timeline-item > .tweet-body > .tweet-content  (text)
	//   .timeline-item > .tweet-header > .username      (author)
	//   .timeline-item > .tweet-date > a               (date)
	doc.Find(".timeline-item").Each(func(i int, item *goquery.Selection) {
		if len(tweets) >= max {
			return
		}

		content := cleanText(item.Find(".tweet-content").Text())
		author  := cleanText(item.Find(".username").Text())
		date    := cleanText(item.Find(".tweet-date a").AttrOr("title", ""))

		// Skip retweets and replies to reduce noise
		if strings.HasPrefix(content, "RT @") {
			return
		}
		if len(content) < 10 {
			return
		}

		tweets = append(tweets, Tweet{
			Author:  author,
			Content: content,
			Date:    date,
		})
	})

	if len(tweets) == 0 {
		return nil, fmt.Errorf("no tweets found on %s", instance)
	}
	return tweets, nil
}

// buildTwitterQuery constructs a focused search query.
// We keep it tight to avoid irrelevant results.
func buildTwitterQuery(refName, homeTeam, awayTeam string) string {
	// Use just the referee's surname for broader coverage
	surname := refName
	parts := strings.Fields(refName)
	if len(parts) > 0 {
		surname = parts[len(parts)-1]
	}

	// Abbreviate team names to first word to catch more variants
	home := firstWord(homeTeam)
	away := firstWord(awayTeam)

	return fmt.Sprintf("%s referee %s %s", surname, home, away)
}

func firstWord(s string) string {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return s
	}
	return fields[0]
}

func urlEncodeQuery(q string) string {
	var sb strings.Builder
	for _, ch := range q {
		switch {
		case ch >= 'A' && ch <= 'Z':
			sb.WriteRune(ch)
		case ch >= 'a' && ch <= 'z':
			sb.WriteRune(ch)
		case ch >= '0' && ch <= '9':
			sb.WriteRune(ch)
		case ch == ' ':
			sb.WriteString("+")
		default:
			sb.WriteString(fmt.Sprintf("%%%02X", ch))
		}
	}
	return sb.String()
}
