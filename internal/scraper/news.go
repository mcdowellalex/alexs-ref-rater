package scraper

import (
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
)

// Article is a scraped news item.
type Article struct {
	Source  string
	Title   string
	URL     string
	Excerpt string
}

// newsSource defines a target publication.
// We prefer RSS where available — it's far more stable than scraping HTML.
type newsSource struct {
	Name       string
	RSSSearch  string // URL template for search RSS, %s = query
	WebSearch  string // fallback: Google site: search URL template
	ArticleSel string // CSS selector for article body (fallback only)
}

var sources = []newsSource{
	{
		Name:       "BBC Sport",
		RSSSearch:  "", // BBC Sport doesn't expose a search RSS
		WebSearch:  "https://www.bbc.co.uk/search?q=%s&filter=sport",
		ArticleSel: "[data-component='text-block'] p",
	},
	{
		Name:       "The Guardian",
		RSSSearch:  "https://www.theguardian.com/football/rss?q=%s",
		WebSearch:  "https://www.theguardian.com/search?q=%s&section=football",
		ArticleSel: ".article-body-commercial-selector p",
	},
	{
		Name:       "Sky Sports",
		RSSSearch:  "",
		WebSearch:  "https://www.skysports.com/search?term=%s",
		ArticleSel: ".sdc-article-body p",
	},
	{
		Name:       "The Athletic",
		RSSSearch:  "",
		WebSearch:  "https://theathletic.com/search/?query=%s",
		ArticleSel: ".article-body p",
	},
}

type Scraper struct {
	client *http.Client
}

func New() *Scraper {
	return &Scraper{
		client: &http.Client{
			Timeout: 10 * time.Second,
			// Follow redirects but cap at 5
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return fmt.Errorf("too many redirects")
				}
				return nil
			},
		},
	}
}

// FetchNewsArticles searches all configured sources for articles mentioning
// the referee and match, returning up to maxPerSource results per source.
func (s *Scraper) FetchNewsArticles(refName, homeTeam, awayTeam string, maxPerSource int) []Article {
	query := fmt.Sprintf("%s %s %s referee", refName, homeTeam, awayTeam)

	results := make([]Article, 0)
	for _, src := range sources {
		articles, err := s.fetchFromSource(src, query, maxPerSource)
		if err != nil {
			// Non-fatal — log and continue
			continue
		}
		results = append(results, articles...)
	}
	return results
}

func (s *Scraper) fetchFromSource(src newsSource, query string, max int) ([]Article, error) {
	// Try RSS first
	if src.RSSSearch != "" {
		articles, err := s.fetchRSS(src.Name, fmt.Sprintf(src.RSSSearch, url.QueryEscape(query)), max)
		if err == nil && len(articles) > 0 {
			return articles, nil
		}
	}

	// Fallback: scrape search results page
	return s.fetchWebSearch(src, query, max)
}

// ── RSS fetcher ───────────────────────────────────────────────────────────────

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	Description string `xml:"description"`
	PubDate     string `xml:"pubDate"`
}

type rssFeed struct {
	Items []rssItem `xml:"channel>item"`
}

func (s *Scraper) fetchRSS(sourceName, feedURL string, max int) ([]Article, error) {
	resp, err := s.get(feedURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var feed rssFeed
	if err := xml.Unmarshal(body, &feed); err != nil {
		return nil, err
	}

	articles := make([]Article, 0, max)
	for i, item := range feed.Items {
		if i >= max {
			break
		}
		articles = append(articles, Article{
			Source:  sourceName,
			Title:   cleanText(item.Title),
			URL:     item.Link,
			Excerpt: cleanText(stripHTML(item.Description)),
		})
	}
	return articles, nil
}

// ── Web search scraper ────────────────────────────────────────────────────────

func (s *Scraper) fetchWebSearch(src newsSource, query string, max int) ([]Article, error) {
	searchURL := fmt.Sprintf(src.WebSearch, url.QueryEscape(query))

	resp, err := s.get(searchURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	doc, err := goquery.NewDocumentFromReader(resp.Body)
	if err != nil {
		return nil, err
	}

	articles := make([]Article, 0, max)

	// Each source has a slightly different search results page structure.
	// We look for <a> tags that look like article links.
	doc.Find("a[href]").Each(func(i int, sel *goquery.Selection) {
		if len(articles) >= max {
			return
		}
		href, exists := sel.Attr("href")
		if !exists {
			return
		}

		// Only keep links that look like article URLs (contain /20 for year, or /article/)
		if !looksLikeArticle(href, src.Name) {
			return
		}

		title := cleanText(sel.Text())
		if len(title) < 10 {
			return // skip nav links, etc.
		}

		// Resolve relative URLs
		href = resolveURL(href, searchURL)

		articles = append(articles, Article{
			Source:  src.Name,
			Title:   title,
			URL:     href,
			Excerpt: "", // populated lazily if needed
		})
	})

	// Fetch excerpts for the top results
	for i := range articles {
		if i >= 3 { // only fetch full text for top 3 per source
			break
		}
		excerpt, err := s.fetchArticleExcerpt(articles[i].URL, src.ArticleSel)
		if err == nil {
			articles[i].Excerpt = excerpt
		}
	}

	return articles, nil
}

// fetchArticleExcerpt fetches an article page and extracts the first ~500 chars
// of body text using the source-specific CSS selector.
func (s *Scraper) fetchArticleExcerpt(articleURL, selector string) (string, error) {
	resp, err := s.get(articleURL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	doc, err := goquery.NewDocumentFromReader(resp.Body)
	if err != nil {
		return "", err
	}

	var sb strings.Builder
	doc.Find(selector).Each(func(i int, sel *goquery.Selection) {
		if sb.Len() >= 600 {
			return
		}
		sb.WriteString(cleanText(sel.Text()))
		sb.WriteString(" ")
	})

	excerpt := strings.TrimSpace(sb.String())
	if len(excerpt) > 500 {
		excerpt = excerpt[:500] + "…"
	}
	return excerpt, nil
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func (s *Scraper) get(u string) (*http.Response, error) {
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return nil, err
	}
	// Set a realistic UA to avoid bot blocks
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; ref-analyser/1.0)")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	return s.client.Do(req)
}

func looksLikeArticle(href, source string) bool {
	lower := strings.ToLower(href)
	switch source {
	case "BBC Sport":
		return strings.Contains(lower, "/sport/football/") && strings.Contains(lower, "-")
	case "The Guardian":
		return strings.Contains(lower, "/football/") && strings.Contains(lower, "/20")
	case "Sky Sports":
		return strings.Contains(lower, "/football/") && strings.Contains(lower, "/news/")
	case "The Athletic":
		return strings.Contains(lower, "theathletic.com/") && strings.Contains(lower, "/20")
	}
	return false
}

func resolveURL(href, base string) string {
	if strings.HasPrefix(href, "http") {
		return href
	}
	if strings.HasPrefix(href, "//") {
		if strings.HasPrefix(base, "https") {
			return "https:" + href
		}
		return "http:" + href
	}
	// Relative — prepend the origin
	u, err := url.Parse(base)
	if err != nil {
		return href
	}
	return u.Scheme + "://" + u.Host + href
}

func stripHTML(s string) string {
	var sb strings.Builder
	inTag := false
	for _, ch := range s {
		if ch == '<' {
			inTag = true
			continue
		}
		if ch == '>' {
			inTag = false
			continue
		}
		if !inTag {
			sb.WriteRune(ch)
		}
	}
	return sb.String()
}

func cleanText(s string) string {
	// Collapse whitespace
	fields := strings.Fields(s)
	return strings.Join(fields, " ")
}
