package main

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDailyHistoryFactorsAndAlignment(t *testing.T) {
	bars, peer := make([]Bar, 222), make([]Bar, 222)
	for i := range bars {
		close := float64(100 + i)
		bars[i] = Bar{Time: int64(i+1) * 86400, High: close + 1, Low: close - 1, Close: close, Volume: ptr(10)}
		peer[i] = Bar{Time: bars[i].Time, Close: 100}
	}
	bars[221].Volume = ptr(20)
	peer[216].Time++
	series := dailyIndicatorSeries(bars, map[string][]Bar{"QQQ": peer})
	p := series[221]
	if p.EMA50 == nil || *p.SMA50 != 296.5 || *p.SMA200 != 221.5 || p.Trend != "bull" || *p.RVOL20 != 2 || math.Abs(*p.ATR14-2) > 1e-9 || *p.ATRPercentile != 0 {
		t.Fatal("daily factors", p)
	}
	if p.Relative[0].RS5 != nil || math.Abs(*p.Relative[0].RS20-100*(321.0/301-1)) > 1e-9 {
		t.Fatal("relative return must use the exact common close dates", p.Relative)
	}
	bars[220].Volume = nil
	got := dailyIndicatorSeries(bars, nil)
	if got[221].RVOL20 != nil || got[198].SMA200 != nil || got[72].ATRPercentile != nil {
		t.Fatal("samples were filled before sufficient history")
	}
}

func TestSessionStructureBandsAndQuality(t *testing.T) {
	end := testQuarter(9, 45)
	day := dayOf(end)
	before := []Bar{
		{Time: day - 8*86400, High: 98, Low: 86, Close: 92},
		{Time: day - 5*86400, High: 111, Low: 88, Close: 99},
		{Time: day - 86400, High: 103, Low: 96, Close: 100},
	}
	bars := []decisionBar{
		{End: end, Open: 102, Low: 101, High: 105, Close: 104, Volume: 10, Amount: 1030},
		{End: end + quarter, Open: 104, Low: 100, High: 108, Close: 101, Volume: 30, Amount: 3120},
		{End: end + 3*quarter, Open: 105, Low: 99, High: 110, Close: 100},
	}
	st := sessionStructure(day, bars, before, indicatorPoint{ATR14: ptr(5), Trend: "bull"})
	if *st[0].WeekHigh != 111 || *st[0].PDH != 103 || *st[0].GapATR != .4 || *st[0].GapFilled || st[0].ORB30High != nil || *st[1].ORB30High != 108 || !*st[1].GapFilled || *st[1].RangeATR != 1.6 || st[2].RangeATR != nil {
		t.Fatal(st)
	}
	q := qualityOf(bars[0])
	if q.CLV != .75 || q.UpperWick != .25 || q.LowerWick != .25 || qualityOf(decisionBar{}) != nil {
		t.Fatal("trigger candle quality", q)
	}
	f := barStudies(bars)
	got := f[bars[1].End]
	if *got.VWAP != 103.75 || math.Abs(got.VWAPBands.Upper1-103.75-math.Sqrt(.1875)) > 1e-9 || got.VWAPPct == nil || f[bars[2].End].VWAP != nil {
		t.Fatal("weighted bands", got)
	}
}

func TestExpiryAndLeaderCalendar(t *testing.T) {
	for input, want := range map[string]bool{"2026-06-18": true, "2026-06-19": false, "2025-04-17": true, "2025-04-18": false, "2026-12-18": true, "2026-12-11": false} {
		d, _ := time.Parse(time.DateOnly, input)
		if onOptionsExpiry(d) != want {
			t.Fatal(input, want)
		}
	}
	const day = "2026-12-18"
	p, err := parseBLS([]byte("BEGIN:VEVENT\nDTSTART:20261218T133000Z\nSUMMARY:Producer Price Index for November\nEND:VEVENT"))
	if err != nil || len(p.Events) != 1 || p.Events[0].Name != "PPI" {
		t.Fatal(p, err)
	}
	pages := map[string]calendarPage{"bls": p, allEarningsPrefix + day: {From: day, Through: day, Events: []marketEvent{{Date: day, Symbol: "NVDA", Name: "预计财报"}}}}
	cal := calendarFor(pages, "AMD", day, 0)
	if len(cal.Events) != 3 || !strings.Contains(cal.Events[1].Name, "NVDA") || !strings.Contains(cal.Events[2].Name, "四巫日") {
		t.Fatal(cal)
	}
}

func TestMacroQuotesUseKnownTimesAndCorrectUnits(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "macro.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := newDecisionService(db, nil)
	cut := testQuarter(11, 0)
	prices := []struct {
		symbol string
		end    int64
		value  float64
	}{
		{"^TNX", cut - 300, 4.937}, {"^TNX", cut + 300, 10}, {"^VIX3M", cut - 300, 20},
		{"IWM", cut, 101}, {"HYG", cut - 3600, 100}, {"SPY", cut, 100.5},
		{"BTC-USD", cut, 50000}, {"BTC-USD", cut - 86400, 40000},
	}
	for _, p := range prices {
		if _, err = db.Exec("INSERT INTO macro_spot VALUES(?,?,?)", p.symbol, p.end, p.value); err != nil {
			t.Fatal(err)
		}
	}
	for symbol, prior := range map[string]float64{"^TNX": 5.004, "IWM": 100, "HYG": 99, "SPY": 100} {
		if _, err = db.Exec("INSERT INTO macro_baselines VALUES(?,?,?)", symbol, dayOf(cut), prior); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.Exec("INSERT INTO vix_spot VALUES(?,?)", cut, 22); err != nil {
		t.Fatal(err)
	}
	r := s.macroAt("MSTR", cut)
	if *r.TermRatio != 1.1 || r.TermAsOf != cut-300 {
		t.Fatal(r)
	}
	for _, q := range r.Quotes {
		switch q.Symbol {
		case "^TNX":
			if q.Value != 4.937 || math.Abs(*q.Change+6.7) > 1e-9 {
				t.Fatal(q)
			}
		case "IWM":
			if math.Abs(*q.RelativeSPY-.5) > 1e-9 {
				t.Fatal(q)
			}
		case "HYG":
			if q.RelativeSPY != nil {
				t.Fatal("out-of-sync proxy", q)
			}
		case "BTC-USD":
			if *q.Change != 25 {
				t.Fatal(q)
			}
		}
	}
	if ratio, _ := s.termRatioAt(cut+3600, 45*60); ratio != nil {
		t.Fatal("stale ratio entered a signal")
	}
}

func TestCryptoHistorySurvivesFutureSpotTimestamp(t *testing.T) {
	cut := testQuarter(11, 0) + 45
	start := cut - 45
	raw := fmt.Sprintf(`{"chart":{"result":[{"meta":{"symbol":"BTC-USD","instrumentType":"CRYPTOCURRENCY","dataGranularity":"5m","regularMarketTime":%d,"regularMarketPrice":50000},"timestamp":[%d,%d],"indicators":{"quote":[{"close":[49000,50000]}]}}]}}`, cut+8, start-300, start)
	got, _, err := parseYahooSpot([]byte(raw), "BTC-USD", "CRYPTOCURRENCY", cut)
	if err != nil || len(got) != 1 || got[0].Time != start || got[0].Value != 49000 {
		t.Fatal(got, err)
	}
}

func TestCrossSymbolFactorScoresSeparateSignals(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "scores.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := newDecisionService(db, nil)
	end := testQuarter(10, 0)
	day := dayOf(end)
	opex := true
	sig := decisionSignal{Day: day, End: end, Kind: "support_lost", Side: "支撑", Price: 100, Zone: priceZone{Low: 101, High: 104}, OpEx: &opex, Structure: &structureReading{Trend: "bear"}, Factors: evidence{barFactors: barFactors{RVOL: ptr(1.8)}}}
	for symbol, close := range map[string]float64{"QQQ": 97, "MSTR": 103} {
		sig.Symbol = symbol
		raw, _ := json.Marshal(sig)
		if _, err = db.Exec("INSERT INTO decision_signals VALUES(?,?,?,?,?,?)", symbol, day, "z", sig.Kind, end, raw); err != nil {
			t.Fatal(err)
		}
		for i := int64(1); i <= 4; i++ {
			if _, err = db.Exec("INSERT INTO decision_bars VALUES(?,?,?,?,?,?,?,?)", symbol, end+i*quarter, close, close+1, close-1, close, 100, 100*close); err != nil {
				t.Fatal(err)
			}
		}
	}
	f := scoreFilters{scope: "all", compare: "volume", factors: map[string]string{"trend": "aligned", "expiry": "opex"}}
	r, err := s.scores("QQQ", end+4*quarter, f)
	if err != nil || len(r) != 1 || r[0].Complete != 2 || r[0].Right != 1 || r[0].Reversed != 1 || r[0].Direction != "down" || r[0].Slice != "high" {
		t.Fatal(r, err)
	}
	f.scope = "speculative"
	r, err = s.scores("QQQ", end+4*quarter, f)
	if err != nil || len(r) != 1 || r[0].Complete != 1 || r[0].Return >= 0 {
		t.Fatal(r, err)
	}
}
