package ge

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// Client fetches OSRS Grand Exchange price data.
type Client struct {
	baseURL string
	httpClient *http.Client
	userAgent string
}

// NewClient creates a new GE API client.
func NewClient(baseURL string) *Client {
	if baseURL == "" {
		baseURL = "https://secure.runescape.com/m=itemdb_oldschool/api"
	}
	return &Client{
		baseURL: baseURL,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
		userAgent: "kucing-osrs/1.0 (contact: luke@malas.io)",
	}
}

// FetchItemDetail fetches details for a single item.
func (c *Client) FetchItemDetail(ctx context.Context, itemID int64) (*ItemDetail, error) {
	url := fmt.Sprintf("%s/catalogue/detail.json?item=%d", c.baseURL, itemID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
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
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		return nil, fmt.Errorf("GE API error: %d %s", resp.StatusCode, string(body))
	}

	var wrapper struct {
		Item ItemDetail `json:"item"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&wrapper); err != nil {
		return nil, err
	}
	return &wrapper.Item, nil
}

// FetchPriceHistory fetches daily average price history for an item (last ~180 days).
func (c *Client) FetchPriceHistory(ctx context.Context, itemID int64) (*PriceHistory, error) {
	url := fmt.Sprintf("%s/graph/%d.json", c.baseURL, itemID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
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
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		return nil, fmt.Errorf("GE price history API error: %d %s", resp.StatusCode, string(body))
	}

	var hist PriceHistory
	if err := json.NewDecoder(resp.Body).Decode(&hist); err != nil {
		return nil, err
	}
	return &hist, nil
}

// ItemDetail is the response from the catalogue detail API.
type ItemDetail struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Type        string  `json:"type"`
	Description string  `json:"description"`
	Members     bool    `json:"members"`
	Current     PriceInfo `json:"current"`
	Today       PriceInfo `json:"today"`
	Day30       TrendInfo `json:"day30"`
	Day90       TrendInfo `json:"day90"`
	Day180      TrendInfo `json:"day180"`
	IconURL     string  `json:"icon"`
	IconLarge   string  `json:"icon_large"`
}

// PriceInfo contains current or today's price info.
type PriceInfo struct {
	Trend string `json:"trend"` // "positive", "negative", "neutral"
	Price string `json:"price"` // e.g. "298" or "- 2" (with leading minus space)
}

// TrendInfo contains a % change trend.
type TrendInfo struct {
	Trend  string `json:"trend"`
	Change string `json:"change"` // e.g. "-2.0%"
}

// ParsePrice parses a price string like "298" or "- 2" into an int64.
func ParsePrice(s string) (int64, error) {
	s = trimPrice(s)
	if s == "null" || s == "" {
		return 0, nil
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, err
	}
	return v, nil
}

// PriceHistory is the response from the graph API.
type PriceHistory struct {
	Daily   map[string]int64 `json:"daily"`   // timestamp_ms -> price
	Average map[string]int64 `json:"average"` // timestamp_ms -> avg_price
}

func trimPrice(s string) string {
	// Remove spaces and common formatting
	s = replaceAll(s, " ", "")
	s = replaceAll(s, ",", "")
	return s
}

func replaceAll(s, old, new string) string {
	for i := 0; i < len(s); {
		idx := indexOf(s, old, i)
		if idx < 0 {
			break
		}
		s = s[:idx] + new + s[idx+len(old):]
		i = idx + len(new)
	}
	return s
}

func indexOf(s, substr string, start int) int {
	for i := start; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return i
		}
	}
	return -1
}

// LatestPrices is the structure returned by prices.runescape.wiki's latest endpoint
// (when User-Agent is set correctly).
type LatestPrices struct {
	Data map[string]PriceEntry `json:"data"`
}

// PriceEntry is a single item price entry from the wiki API.
type PriceEntry struct {
	BuyPrice  int64 `json:"buy"`  // what you pay to buy from GE
	SellPrice int64 `json:"sell"` // what you get selling to GE
	HighPrice int64 `json:"high"`
	LowPrice  int64 `json:"low"`
	AvgPrice  int64 `json:"avg"`
	Volume    int64 `json:"volume"` // daily volume
}

// FetchWikiLatest fetches latest prices from prices.runescape.wiki.
// NOTE: This endpoint requires a descriptive User-Agent and may require
// joining the OSRS Wiki Discord for API access.
func (c *Client) FetchWikiLatest(ctx context.Context) (*LatestPrices, error) {
	// The wiki prices API requires a specific User-Agent and possibly an API key.
	// This will return HTML if not properly authenticated.
	url := "https://prices.runescape.wiki/osrs/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.userAgent+" (OSRS Price Tracker)")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("wiki prices API error: %d", resp.StatusCode)
	}

	var result LatestPrices
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("wiki prices API: expected JSON, got HTML (likely need User-Agent + Discord API key)")
	}
	return &result, nil
}
