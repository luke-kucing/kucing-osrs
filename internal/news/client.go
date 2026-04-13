package news

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client scrapes OSRS news from multiple sources.
type Client struct {
	rssURLs    []string
	httpClient *http.Client
	userAgent  string
}

// NewClient creates a news scraper.
func NewClient(rssURLs []string) *Client {
	return &Client{
		rssURLs: rssURLs,
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
		userAgent: "kucing-osrs/1.0 (contact: luke@malas.io)",
	}
}

// FetchLatest fetches the latest news posts from all configured RSS sources.
func (c *Client) FetchLatest(ctx context.Context) ([]NewsItem, error) {
	var allPosts []NewsItem
	for _, rssURL := range c.rssURLs {
		posts, err := c.fetchRSS(ctx, rssURL)
		if err != nil {
			continue // skip bad sources
		}
		allPosts = append(allPosts, posts...)
	}
	return allPosts, nil
}

func (c *Client) fetchRSS(ctx context.Context, rssURL string) ([]NewsItem, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rssURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.userAgent)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("RSS fetch error: %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	// Detect source type from URL
	source := "official"
	if strings.Contains(rssURL, "reddit") {
		source = "reddit"
	} else if strings.Contains(rssURL, "wiki") {
		source = "wiki"
	}

	return parseRSSFeed(body, source)
}

// NewsItem is a single news post.
type NewsItem struct {
	Title    string
	URL      string
	Body     string
	PostedAt time.Time
	Source   string // "official", "wiki", "reddit"
}

type rssFeed struct {
	XMLName xml.Name  `xml:"rss"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title       string   `xml:"title"`
	Description string   `xml:"description"`
	Items       []rssItem `xml:"item"`
}

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	Description string `xml:"description"`
	PubDate     string `xml:"pubDate"`
	GUID        string `xml:"guid"`
}

type atomFeed struct {
	XMLName xml.Name   `xml:"feed"`
	Entries []atomEntry `xml:"entry"`
}

type atomEntry struct {
	Title   string `xml:"title"`
	Link    string `xml:"link"`
	Summary string `xml:"summary"`
	Updated string `xml:"updated"`
	ID      string `xml:"id"`
}

func parseRSSFeed(body []byte, source string) ([]NewsItem, error) {
	// Try RSS first
	var feed rssFeed
	if err := xml.Unmarshal(body, &feed); err == nil && len(feed.Channel.Items) > 0 {
		items := make([]NewsItem, 0, len(feed.Channel.Items))
		for _, item := range feed.Channel.Items {
			postedAt, _ := parseDate(item.PubDate)
			newsItem := NewsItem{
				Title:    cleanHTML(item.Title),
				URL:      item.Link,
				Body:     cleanHTML(item.Description),
				PostedAt: postedAt,
				Source:   source,
			}
			if newsItem.URL == "" {
				newsItem.URL = item.GUID
			}
			items = append(items, newsItem)
		}
		return items, nil
	}

	// Try Atom
	var atom atomFeed
	if err := xml.Unmarshal(body, &atom); err == nil && len(atom.Entries) > 0 {
		items := make([]NewsItem, 0, len(atom.Entries))
		for _, entry := range atom.Entries {
			postedAt, _ := parseDate(entry.Updated)
			link := ""
			if len(entry.Link) > 0 {
				link = entry.Link
			}
			newsItem := NewsItem{
				Title:    cleanHTML(entry.Title),
				URL:      link,
				Body:     cleanHTML(entry.Summary),
				PostedAt: postedAt,
				Source:   source,
			}
			if newsItem.URL == "" {
				newsItem.URL = entry.ID
			}
			items = append(items, newsItem)
		}
		return items, nil
	}

	return nil, fmt.Errorf("unrecognized feed format")
}

// parseDate tries multiple date formats used in RSS/Atom feeds.
func parseDate(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	formats := []string{
		time.RFC1123,
		time.RFC1123Z,
		time.RFC822Z,
		time.RFC822,
		"Mon, 02 Jan 2006 15:04:05 -0700",
		"2006-01-02T15:04:05Z",
		"2006-01-02T15:04:05-07:00",
		"2006-01-02 15:04:05",
	}
	for _, f := range formats {
		if t, err := time.Parse(f, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("could not parse date: %s", s)
}

// cleanHTML removes basic HTML tags from a string.
func cleanHTML(s string) string {
	// Remove common HTML tags
	s = strings.ReplaceAll(s, "<p>", "")
	s = strings.ReplaceAll(s, "</p>", "\n")
	s = strings.ReplaceAll(s, "<br>", "\n")
	s = strings.ReplaceAll(s, "<br/>", "\n")
	s = strings.ReplaceAll(s, "<br />", "\n")
	s = strings.ReplaceAll(s, "&amp;", "&")
	s = strings.ReplaceAll(s, "&lt;", "<")
	s = strings.ReplaceAll(s, "&gt;", ">")
	s = strings.ReplaceAll(s, "&quot;", "\"")
	s = strings.ReplaceAll(s, "&#39;", "'")
	s = strings.ReplaceAll(s, "&nbsp;", " ")

	// Strip remaining tags
	var result strings.Builder
	inTag := false
	for _, r := range s {
		if r == '<' {
			inTag = true
		} else if r == '>' {
			inTag = false
		} else if !inTag {
			result.WriteRune(r)
		}
	}
	return strings.TrimSpace(result.String())
}

// FetchRedditPosts fetches posts from a subreddit's RSS.
func (c *Client) FetchRedditPosts(ctx context.Context, subreddit string, limit int) ([]NewsItem, error) {
	rssURL := fmt.Sprintf("https://www.reddit.com/r/%s/.rss", url.PathEscape(subreddit))
	posts, err := c.fetchRSS(ctx, rssURL)
	if err != nil {
		return nil, err
	}
	if limit > 0 && len(posts) > limit {
		posts = posts[:limit]
	}
	return posts, nil
}
