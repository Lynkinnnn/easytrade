package main

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const latestTradesURL = "https://data.alpaca.markets/v2/stocks/trades/latest"
const quoteTTL = 15 * time.Second

type marketQuote struct {
	Symbol    string
	Name      string
	Group     string
	Price     *float64   `json:",omitempty"`
	TradeTime *time.Time `json:",omitempty"`
}
type marketSnapshot struct {
	Feed   string
	Status string
	// CheckedAt is when the server checked the provider, never the trade time.
	CheckedAt *time.Time `json:",omitempty"`
	Quotes    []marketQuote
}
type marketSource struct {
	key, secret, feed, endpoint string
	client                      *http.Client
	mu                          sync.Mutex
	next                        time.Time
	cache                       marketSnapshot
}

func configuredMarket() *marketSource {
	feed := strings.ToLower(strings.TrimSpace(os.Getenv("EASYTRADE_ALPACA_FEED")))
	if feed == "" {
		feed = "iex"
	}
	return &marketSource{key: os.Getenv("APCA_API_KEY_ID"), secret: os.Getenv("APCA_API_SECRET_KEY"), feed: feed, endpoint: latestTradesURL, client: &http.Client{Timeout: 6 * time.Second}}
}
func (s *marketSource) latest() marketSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Now().Before(s.next) {
		return s.cache
	}
	result := marketSnapshot{Feed: s.feed, Status: "unconfigured"}
	stockSymbols := make([]string, 0, len(universe))
	for _, inst := range universe {
		result.Quotes = append(result.Quotes, marketQuote{Symbol: inst.Symbol, Name: inst.Name, Group: inst.Group})
		if inst.Group != "指数" {
			stockSymbols = append(stockSymbols, inst.Symbol)
		}
	}
	if s.feed != "iex" && s.feed != "sip" {
		result.Status = "invalid_feed"
	} else if s.key != "" && s.secret != "" {
		result.Status = s.fetch(stockSymbols, result.Quotes)
		checked := time.Now().UTC()
		result.CheckedAt = &checked
	}
	s.next = time.Now().Add(quoteTTL)
	if result.Status == "rate_limited" {
		s.next = time.Now().Add(time.Minute)
	}
	s.cache = result
	return result
}
func (s *marketSource) fetch(symbols []string, quotes []marketQuote) string {
	req, err := http.NewRequest("GET", s.endpoint, nil)
	if err != nil {
		return "unavailable"
	}
	req.URL.RawQuery = url.Values{"symbols": {strings.Join(symbols, ",")}, "feed": {s.feed}}.Encode()
	req.Header.Set("APCA-API-KEY-ID", s.key)
	req.Header.Set("APCA-API-SECRET-KEY", s.secret)
	res, err := s.client.Do(req)
	if err != nil {
		return "unavailable"
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 401, 403:
		return "unauthorized"
	case 429:
		return "rate_limited"
	case 200:
	default:
		return "unavailable"
	}
	var data struct {
		Trades map[string]struct {
			Price float64   `json:"p"`
			Time  time.Time `json:"t"`
		}
	}
	if err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&data); err != nil || data.Trades == nil {
		return "unavailable"
	}
	count := 0
	for i, q := range quotes {
		if q.Group == "指数" {
			continue
		}
		tr, ok := data.Trades[q.Symbol]
		if !ok || tr.Price <= 0 || math.IsInf(tr.Price, 0) || tr.Time.IsZero() {
			continue
		}
		quotes[i].Price = &tr.Price
		quotes[i].TradeTime = &tr.Time
		count++
	}
	if count == 0 {
		return "empty"
	}
	return "connected"
}
