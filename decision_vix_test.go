package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVIXDataAndBarEnd(t *testing.T) {
	cut := testQuarter(10, 0)
	d := dayOf(cut)
	header := "DATE,OPEN,HIGH,LOW,CLOSE\n"
	rows := "01/02/2024,14,16,13,15.6\n01/03/2024,15,17,14,16.1\n"
	h, e := parseVIXDaily([]byte(header+rows), d)
	if e != nil || len(h) != 2 || h[1].Value != 16.1 {
		t.Fatal(h, e)
	}
	for _, bad := range []string{header + rows + rows, header + "01/02/2024,0,0,0,NaN\n", "DATE,CLOSE\n12/02/2026,12\n"} {
		if _, e = parseVIXDaily([]byte(bad), d); e == nil {
			t.Fatal("invalid history admitted")
		}
	}
	raw := fmt.Sprintf(`{"chart":{"result":[{"meta":{"symbol":"^VIX","instrumentType":"INDEX","dataGranularity":"5m","regularMarketTime":%d,"regularMarketPrice":22},"timestamp":[%d,%d,%d],"indicators":{"quote":[{"close":[20,null,99]}]}}]}}`, cut+40, cut-600, cut-300, cut)
	p, e := parseVIXSpot([]byte(raw), cut+50)
	if e != nil || len(p) != 2 || p[0] != (vixPoint{cut - 300, 20}) || p[1] != (vixPoint{cut + 40, 22}) {
		t.Fatal(p, e)
	}
	if _, e = parseVIXSpot([]byte(strings.Replace(raw, "^VIX", "VXX", 1)), cut+50); e == nil {
		t.Fatal("wrong instrument accepted")
	}
	if _, e = parseVIXSpot([]byte(raw), cut); e == nil {
		t.Fatal("future quote accepted")
	}
}

func TestVIXPointInTimeAndFallback(t *testing.T) {
	cut := testQuarter(10, 0)
	d := dayOf(cut)
	var closes []vixPoint
	for i := 1; i <= 60; i++ {
		closes = append(closes, vixPoint{d - int64(61-i)*86400, float64(i)})
	}
	closes = append(closes, vixPoint{d, 999})
	v := vixContext(closes, vixPoint{cut - 60, 45}, cut)
	if v == nil || v.Basis != "spot" || v.Stale || v.Samples != 60 || v.Percentile == nil || *v.Percentile != 75 || *v.ChangePct != -25 || v.ComparisonDay != d-86400 {
		t.Fatal(v)
	}
	prev := vixContext(closes, vixPoint{cut + 1, 200}, cut)
	if prev == nil || prev.Basis != "close" || prev.Value != 60 || prev.Percentile != nil || prev.Samples != 59 {
		t.Fatal("used future or incomplete history", prev)
	}
	if vixContext(closes[60:], vixPoint{}, cut) != nil {
		t.Fatal("used same-day official close during trading")
	}
	if !vixContext(nil, vixPoint{cut - 3600, 30}, cut).Stale {
		t.Fatal("stale snapshot marked fresh")
	}
	if late := vixContext(closes, vixPoint{}, cut+9*3600); late.Basis != "close" || late.Value != 999 || late.Samples != 60 {
		t.Fatal(late)
	}
}

func TestVIXReportAndFrozenSignal(t *testing.T) {
	db, e := openDB(filepath.Join(t.TempDir(), "vix.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := newDecisionService(db, nil)
	s.next = time.Now().Add(time.Hour)
	cut := testQuarter(9, 45)
	d := dayOf(cut)
	s.vixCloses = []vixPoint{{d - 86400, 15}, {d, 99}}
	for _, p := range []vixPoint{{cut, 20}, {cut + quarter, 21}, {cut + 2*quarter, 75}} {
		if _, e = db.Exec("INSERT INTO vix_spot VALUES(?,?)", p.Time, p.Value); e != nil {
			t.Fatal(e)
		}
	}
	ref := referenceRow{Bars: []Bar{{Time: d - 86400, Close: 413.73}}}
	bars := []decisionBar{intradayBar(cut, 412, 425, 421), intradayBar(cut+quarter, 420, 470, 466)}
	if e = s.recordDay("TSLA", d, bars, ref, nil, nil, nil, time.Unix(cut+quarter+20*60, 0)); e != nil {
		t.Fatal(e)
	}
	r, e := s.report("TSLA", d, "", "", time.Unix(cut+2*quarter, 0))
	if e != nil || r.VIX == nil || r.VIX.Value != 75 || len(r.Signals) == 0 {
		t.Fatal(r, e)
	}
	for _, a := range r.Signals {
		if a.VIX == nil || a.VIX.Value >= 75 || a.VIX.AsOf > a.End {
			t.Fatal("signal used later quote", a)
		}
	}
	if _, e = db.Exec("DELETE FROM vix_spot"); e != nil {
		t.Fatal(e)
	}
	r, e = s.report("TSLA", d, "", "", time.Unix(cut+2*quarter, 0))
	if e != nil || r.VIX.Basis != "close" || r.VIX.Value != 15 || r.Signals[0].VIX.Basis != "spot" {
		t.Fatal("lost frozen snapshot or used end-of-day close", e)
	}
}
