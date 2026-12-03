package main

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

func TestIntradayChartUsesSessionBarsAndKnownSignals(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "chart.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := newDecisionService(db, nil)
	s.next = time.Now().Add(time.Hour)
	end := testQuarter(9, 45)
	day := dayOf(end)
	insertBar := func(symbol string, end int64, price, volume float64) {
		t.Helper()
		if _, err := db.Exec("INSERT INTO decision_bars VALUES(?,?,?,?,?,?,?,?)", symbol, end, price, price+1, price-1, price, volume, volume*price); err != nil {
			t.Fatal(err)
		}
	}
	for i := int64(0); i < 26; i++ {
		insertBar("QQQ", end-86400+i*quarter, 100, 10)
	}
	insertBar("QQQ", end, 120, 10)
	insertBar("QQQ", end+quarter, 124, 30)
	insertBar("QQQ", end+3*quarter, 150, 10)
	insertBar("QQQ", end+86400, 300, 10)
	insertBar("NDX", end, 21000, 0)
	insertBar("NDX", end+2*quarter, 21100, 0)
	zone := priceZone{Low: 115, High: 122}
	raw, _ := json.Marshal(dayDecision{Day: day, Zones: []priceZone{zone}})
	if _, err := db.Exec("INSERT INTO decision_days VALUES(?,?,?)", "QQQ", day, raw); err != nil {
		t.Fatal(err)
	}
	for _, signal := range []chartSignal{
		{end, "touch15", zone},
		{end + quarter, "reclaim", zone},
		{end + quarter, "breakout", zone},
		{end + quarter, "retest", zone},
		{end + 2*quarter, "reclaim", priceZone{Low: 125, High: 130}},
	} {
		raw, _ := json.Marshal(signal)
		if _, err := db.Exec("INSERT INTO decision_signals VALUES(?,?,?,?,?,?)", "QQQ", day, zoneKey(signal.Zone), signal.Kind, signal.End, raw); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Unix(end+86400+35*60, 0)
	r, err := s.chart("QQQ", day, now)
	if err != nil || r.Day != day || len(r.Bars) != 3 || len(r.Points) != 3 || len(r.Signals) != 3 || len(r.Zones) != 1 {
		t.Fatal(r, err)
	}
	if r.Points[0].Day != end || r.Points[0].EMA20 == nil || *r.Points[0].EMA20 >= 120 || r.Bars[1].Time != r.Signals[1].End || r.Signals[1].Kind != "breakout" {
		t.Fatal("indicators and saved signals must align with candle close")
	}
	if r.Bars[1].VWAP == nil || *r.Bars[1].VWAP != 123 || r.Bars[2].VWAP != nil {
		t.Fatal("VWAP must be session-weighted and stop at a gap")
	}
	latest, err := s.chart("QQQ", 0, now)
	if err != nil || latest.Day != day+86400 || len(latest.Bars) != 1 || len(latest.Signals) != 0 || len(latest.Zones) != 0 {
		t.Fatal(latest, err)
	}
	empty, err := s.chart("QQQ", day-2*86400, now)
	if err != nil || len(empty.Bars) != 0 || len(empty.Signals) != 0 {
		t.Fatal(empty, err)
	}
	idx, err := s.chart("NDX", day, now)
	if err != nil || idx.VolumeSymbol != "QQQ" || len(idx.Bars) != 2 || idx.Bars[0].Volume == nil || *idx.Bars[0].Volume != 10 || idx.Bars[0].VWAP != nil || idx.Bars[1].Volume != nil {
		t.Fatal("index proxy volume must match exact bar closes and stay off index price scale", idx, err)
	}
}
