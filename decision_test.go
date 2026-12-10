package main

import (
	"encoding/json"
	"math"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func testQuarter(hour, minute int) int64 {
	return time.Date(2026, 12, 1, hour, minute, 0, 0, eastern).Unix()
}

func intradayBar(end int64, low, high, close float64) decisionBar {
	return decisionBar{End: end, Open: close, Low: low, High: high, Close: close, Volume: 100, Amount: 100 * close}
}

func TestDecisionCloseAndRevisions(t *testing.T) {
	source := []map[string]string{}
	for _, stamp := range []string{"2026-12-01 09:45:00", "2026-12-01 10:00:00", "2026-12-01 10:15:00"} {
		source = append(source, map[string]string{"d": stamp, "o": "10", "h": "12", "l": "9", "c": "11", "v": "40", "a": "440"})
	}
	parse := func() []decisionBar {
		raw, _ := json.Marshal(source)
		bars, err := parseDecisionBars(raw, time.Unix(testQuarter(10, 4), 0))
		if err != nil {
			t.Fatal(err)
		}
		return bars
	}
	bars := parse()
	if len(bars) != 2 || bars[1].End != testQuarter(10, 0) {
		t.Fatal(bars)
	}
	source[2]["d"] = "unexpected"
	if len(parse()) != 1 {
		t.Fatal("invalid successor should not close a bar")
	}
	src := decisionService{}
	observe := func(minute int, b decisionBar) bool {
		r := src.settled("QQQ", []decisionBar{b}, time.Unix(testQuarter(10, minute), 0))
		return len(r) > 0
	}
	b := bars[1]
	if observe(11, b) {
		t.Fatal("first observation accepted")
	}
	b.Volume++
	if observe(16, b) || observe(17, b) || !observe(21, b) {
		t.Fatal("price/volume revision did not reset the stability window")
	}
	halfDay := time.Date(2026, 11, 27, 13, 0, 0, 0, eastern)
	if sessionMinutes(halfDay.Unix()) != 210 || sessionMinutes(b.End) != 390 {
		t.Fatal("wrong session length")
	}
}

func TestDecisionSequences(t *testing.T) {
	open := testQuarter(9, 45)
	for _, tc := range []struct {
		name, role string
		prior      float64
		ohlc       [][3]float64
		want       []string
	}{
		{"support", "支撑", 106, [][3]float64{{101, 107, 103}, {103, 107, 106}, {96, 105, 99}, {97, 100, 98}}, []string{"touch15", "reclaim", "support_lost"}},
		{"resistance", "压力", 99, [][3]float64{{98, 103, 102}, {102, 108, 106}, {104, 109, 107}, {97, 105, 99}}, []string{"touch15", "breakout", "retest", "break_failed"}},
		{"gap below support", "支撑", 107, [][3]float64{{96, 98, 97}, {97, 100, 98}}, []string{"support_lost"}},
		{"gap above resistance", "压力", 95, [][3]float64{{107, 110, 108}, {105, 109, 107}}, []string{"breakout", "retest"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var bs []decisionBar
			for i, v := range tc.ohlc {
				bs = append(bs, intradayBar(open+int64(i)*quarter, v[0], v[1], v[2]))
			}
			z := []priceZone{{Low: 100, High: 105, Role: tc.role}, {Low: 125, High: 130, Role: "压力"}}
			sigs := zoneSignals("QQQ", bs, z, tc.prior)
			var kinds []string
			for _, s := range sigs {
				kinds = append(kinds, s.Kind)
				if s.Price > 100 && (s.Target == nil || *s.Target != 125) {
					t.Fatal("wrong target", s)
				}
			}
			if !slices.Equal(kinds, tc.want) {
				t.Fatalf("%v, want %v", kinds, tc.want)
			}
			if a := zoneSignals("QQQ", bs[1:], z, tc.prior); len(a) != 0 {
				t.Fatal("missed session open", a)
			}
			bs[1].End += quarter
			if a := zoneSignals("QQQ", bs, z, tc.prior); len(a) > 1 {
				t.Fatal("generated past gap", a)
			}
		})
	}
}

func TestIntradayFactorsAndBenchmarks(t *testing.T) {
	var bars []decisionBar
	day := time.Date(2026, 9, 1, 9, 45, 0, 0, eastern)
	for count := 0; count < 21; day = day.AddDate(0, 0, 1) {
		if day.Weekday() == time.Sunday || day.Weekday() == time.Saturday {
			continue
		}
		b := intradayBar(day.Unix(), 9, 14, 10)
		if count == 20 {
			b.Volume = 200
			b.Amount = 2200
		}
		bars = append(bars, b)
		count++
	}
	last := bars[len(bars)-1]
	b := intradayBar(last.End+quarter, 10, 14, 12)
	bars = append(bars, b, intradayBar(b.End+quarter*2, 9, 14, 12))
	studies := barStudies(bars)
	v := studies[last.End]
	if v.RVOL == nil || *v.RVOL != 2 || v.Samples != 20 || v.VWAP == nil || *v.VWAP != 11 {
		t.Fatal(v)
	}
	if earlier := studies[bars[19].End]; earlier.Samples != 19 || earlier.RVOL != nil {
		t.Fatal("future leakage", earlier)
	}
	if got := studies[b.End]; got.RVOL != nil || got.VWAP == nil || math.Abs(*got.VWAP-3400.0/300) > 1e-5 {
		t.Fatal(got)
	}
	if studies[b.End+2*quarter].VWAP != nil {
		t.Fatal("incomplete session VWAP")
	}
	end := last.End
	all := map[string]map[int64]barFactors{"AMD": {end: {Return: ptr(3)}}, "SMH": {end: {Return: ptr(2)}}, "QQQ": {end: {Return: ptr(1), VWAP: ptr(650)}}, "SPY": {end: {Return: ptr(0)}}, "NDX": {end: {Return: ptr(1.2)}}}
	e := pointEvidence("AMD", end, all)
	if *e.Relative != 2 || *e.SectorRelative != 1 || *e.SectorMarket != 1 {
		t.Fatal(e)
	}
	e = pointEvidence("NDX", end, all)
	if e.VolumeSymbol != "QQQ" || *e.VWAP != 650 || *e.Relative != 1.2 || pointEvidence("NDX", end+quarter, all).Relative != nil {
		t.Fatal(e)
	}
}

func TestDecisionScoreCutoffsAndDenominators(t *testing.T) {
	end := testQuarter(10, 0)
	touch := decisionSignal{Day: dayOf(end), End: end, Touch: end, Kind: "touch15", Zone: priceZone{Low: 99, High: 100}, Price: 100, Sample: "运行记录", EventClass: "事件日"}
	confirm := touch
	confirm.End += quarter
	confirm.Price = 101
	confirm.Kind = "retest"
	signals := []decisionSignal{touch, confirm}
	var bars []decisionBar
	for i := int64(1); i <= 5; i++ {
		bars = append(bars, intradayBar(end+i*quarter, 96, 104, 98))
	}
	r := scoreSignals(signals, bars, end+4*quarter, "运行记录", "事件日")
	if r[0].Complete != 1 || r[0].Lost != 1 || r[0].FalseBreak != 1 || r[0].MissBase != 1 || r[0].Missed != 0 || math.Abs(r[0].Adverse-4) > .0001 || r[1].Pending != 1 || r[1].Wait != 15 {
		t.Fatal(r)
	}
	if a := scoreSignals(signals[:1], bars, end+4*quarter, "", ""); a[0].Missed != 1 {
		t.Fatal(a)
	}
	if a := scoreSignals(signals, bars[1:], end+5*quarter, "", ""); a[0].Incomplete != 1 || a[0].Complete != 0 {
		t.Fatal(a)
	}
	if a := scoreSignals(signals, bars, end+5*quarter, "历史回算", ""); a[0].Total != 0 {
		t.Fatal(a)
	}
}

func TestDecisionSubscriptionAndHistory(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "decision.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := newDecisionService(db, nil)
	s.next = time.Now().Add(time.Hour)
	for _, stmt := range []string{"INSERT INTO users(name,role) VALUES('early','reader'),('late','reader')", "INSERT INTO level_subs VALUES(1,'TSLA',0),(2,'TSLA',9999999999)"} {
		if _, err = db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	end := testQuarter(9, 45)
	d := dayOf(end)
	ref := referenceRow{Bars: []Bar{{Time: d - 86400, Close: 413.73}, {Time: d, Close: 999}}}
	bars := []decisionBar{intradayBar(end, 412, 425, 421), intradayBar(end+quarter, 420, 470, 466)}
	if err = s.recordDay("TSLA", d, bars, ref, nil, nil, nil, time.Unix(end+quarter+18*60, 0)); err != nil {
		t.Fatal(err)
	}
	if err = s.recordDay("TSLA", d, bars, ref, nil, nil, nil, time.Unix(end+quarter+19*60, 0)); err != nil {
		t.Fatal(err)
	}
	for i, want := range []int{1, 0} {
		inbox, e := readLevelInbox(db, int64(i+1))
		if e != nil || len(inbox.Alerts) != want {
			t.Fatal(i, inbox, e)
		}
		if want == 1 && (inbox.Alerts[0].Decision == nil || inbox.Alerts[0].Kind != "breakout" || inbox.Alerts[0].Decision.Sample != "运行记录") {
			t.Fatal(inbox)
		}
		if want == 1 {
			snapshot := inbox.Alerts[0].Decision
			if snapshot.Quality == nil || snapshot.Structure == nil || snapshot.OpEx == nil {
				t.Fatal("missing snapshot factors", snapshot)
			}
		}
	}
	report, e := s.report("TSLA", d, "", "", time.Unix(end+3*quarter, 0))
	if e != nil || len(report.Signals) != 2 || report.Signals[1].Sample != "历史回算" || report.Day.PriorClose != 413.73 {
		t.Fatal(report, e)
	}
	previous, e := s.report("TSLA", d-86400, "", "", time.Unix(end+3*quarter, 0))
	if e != nil || previous.Day != nil || previous.Scores[0].Total != 0 {
		t.Fatal("review looks ahead", previous, e)
	}
}

func TestDecisionCalendar(t *testing.T) {
	p, e := parseBLS([]byte("BEGIN:VEVENT\r\nDTSTART:20261204T133000Z\r\nSUMMARY:Employment Situation\r\nEND:VEVENT"))
	if e != nil || len(p.Events) != 1 || p.Events[0].TimeET != "08:30" {
		t.Fatal(p, e)
	}
	p.From = "2026-12-01"
	pages := map[string]calendarPage{"bls": p, "fed": {From: "2026-01-01", Through: "2026-12-31"}}
	pages[allEarningsPrefix+"2026-12-04"] = calendarPage{From: "2026-12-04", Through: "2026-12-04"}
	if c := calendarFor(pages, "QQQ", "2026-12-04", 0); eventClass(c) != "事件日" || len(c.Missing) != 0 {
		t.Fatal(c)
	}
	if c := calendarFor(pages, "AMD", "2026-12-01", 0); eventClass(c) != "排期不全" {
		t.Fatal(c)
	}
	pages["earn:2026-12-01"] = calendarPage{From: "2026-12-01", Through: "2026-12-01", Events: []marketEvent{{Date: "2026-12-01", Name: "预计财报", Symbol: "META"}}}
	if c := calendarFor(pages, "AMD", "2026-12-01", 0); eventClass(c) != "无已知事件" {
		t.Fatal(c)
	}
	if c := calendarFor(pages, "OKLO", "2026-12-01", 0); eventClass(c) != "排期不全" {
		t.Fatal("legacy earnings coverage must not imply that a newly added stock has no earnings", c)
	}
	pages[allEarningsPrefix+"2026-12-01"] = calendarPage{From: "2026-12-01", Through: "2026-12-01", Events: []marketEvent{{Date: "2026-12-01", Name: "预计财报", Symbol: "OKLO"}}}
	if c := calendarFor(pages, "OKLO", "2026-12-01", 0); eventClass(c) != "事件日" || len(c.Events) != 1 {
		t.Fatal(c)
	}
	if c := calendarFor(pages, "MSTR", "2026-12-01", 0); eventClass(c) != "无已知事件" {
		t.Fatal(c)
	}
}
