package main

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMarketNeverUsesReplayPrices(t *testing.T) {
	s := &marketSource{feed: "iex"}
	got := s.latest()
	if got.Status != "unconfigured" || len(got.Quotes) != len(universe) {
		t.Fatal(got.Status, len(got.Quotes))
	}
	for _, q := range got.Quotes {
		if q.Price != nil || q.TradeTime != nil {
			t.Fatalf("unexpected price for %s", q.Symbol)
		}
	}
}
func TestMarketUsesProviderTimeAndCoverage(t *testing.T) {
	calls := 0
	s := &marketSource{feed: "sip", key: "test-key", secret: "test-secret", endpoint: latestTradesURL, client: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		symbols := strings.Split(r.URL.Query().Get("symbols"), ",")
		if len(symbols) != len(universe)-2 || r.URL.Query().Get("feed") != "sip" || r.Header.Get("APCA-API-KEY-ID") != "test-key" || r.Header.Get("APCA-API-SECRET-KEY") != "test-secret" {
			t.Fatal("unexpected provider request")
		}
		for _, sym := range symbols {
			if sym == "NDX" || sym == "SPX" {
				t.Fatal("cash index requested as stock")
			}
		}
		for _, sym := range []string{"OKLO", "MSTR", "UUUU", "RKLB", "IONQ"} {
			inst, _, listed := instrument(sym)
			if !listed || inst.Group != "个股" || inst.Theme == "" || inst.quoteCode == "" || inst.Exchange == "" ||
				!slices.Contains(symbols, sym) || !slices.Contains(intradaySymbols, sym) || !slices.Contains(intradaySymbols, inst.peerETF) {
				t.Fatalf("missing stock, quote feed or comparison coverage for %s", sym)
			}
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"trades":{"QQQ":{"p":701.25,"t":"2026-11-30T19:50:00Z"},"SPX":{"p":1,"t":"2026-11-30T19:51:00Z"}}}`))}, nil
	})}}
	got := s.latest()
	_ = s.latest()
	if got.Status != "connected" || calls != 1 {
		t.Fatal(got.Status, calls)
	}
	for _, q := range got.Quotes {
		if q.Symbol == "QQQ" {
			if q.Price == nil || *q.Price != 701.25 || q.TradeTime == nil || q.TradeTime.Format(time.RFC3339) != "2026-11-30T19:50:00Z" {
				t.Fatal(q)
			}
		} else if q.Price != nil {
			t.Fatalf("invented price for %s", q.Symbol)
		}
	}
	s.next = time.Time{}
	s.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 403, Body: http.NoBody}, nil
	})
	got = s.latest()
	if got.Status != "unauthorized" || got.Quotes[0].Price != nil {
		t.Fatal("old trade survived authorization failure")
	}
}
