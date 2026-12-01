package main

import (
	"math"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

var screenshotDate = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).Unix()

func TestDatedScreenshotPlansAndFallback(t *testing.T) {
	before := []Bar{{Time: screenshotDate - 86400, Close: 413.73}}
	plan := zonesFor("TSLA", before, screenshotDate)
	if len(plan) != 4 || plan[0].Low != 419 || plan[0].High != 465 || plan[0].Strength != "超强" || plan[2].Low != 331 || plan[3].High != 326 {
		t.Fatal(plan)
	}
	if plan[0].ValidUntil != "2026-12-07" || len(analystZones.forDay("TSLA", screenshotDate+6*86400)) != 4 || len(analystZones.forDay("TSLA", screenshotDate+7*86400)) != 0 {
		t.Fatal("screenshot must expire after the seventh calendar day")
	}
	spx := zonesFor("SPX", before, screenshotDate)
	if len(spx) != 2 || spx[1].Low != 6800 || spx[0].Strength != "未标注" {
		t.Fatal(spx)
	}
	for _, sym := range []string{"QQQ", "SPY", "SPCX"} {
		if z := zonesFor(sym, before, screenshotDate); len(z) != 0 {
			t.Fatal("cross-symbol notes", sym, z)
		}
	}
	if z := zonesFor("TSLA", before, screenshotDate-86400); len(z) != 0 {
		t.Fatal("future note", z)
	}
	book := zoneBook{"TSLA": {{From: "2026-12-05", Until: "2026-12-08", Zones: plan[:1]}, {From: "2026-12-01", Zones: plan}}}
	if len(book.forDay("TSLA", screenshotDate+4*86400)) != 1 || len(book.forDay("TSLA", screenshotDate+8*86400)) != 0 {
		t.Fatal("superseded or expired edition leaked")
	}

}

func TestLiveZoneExpiryAndDailyRefresh(t *testing.T) {
	// The latest bar is Friday, Dec 4. A stopped feed still has to retire
	// the screenshot on Tuesday, Dec 8, using today's Eastern date.
	friday := screenshotDate + 3*86400
	bars := make([]Bar, zoneLookback)
	for i := range bars {
		c := 100 + 4*math.Sin(float64(i)*math.Pi/4)
		bars[i] = Bar{Time: friday - int64(len(bars)-1-i)*86400, Close: c, High: c + 1, Low: c - 1}
	}
	close := time.Unix(friday, 0).Add(21 * time.Hour)
	q := referenceRow{Symbol: "TSLA", Bars: bars, AsOf: close, FetchedAt: close}
	end := time.Date(2026, 12, 7, 23, 59, 59, 0, eastern)
	active := chartLevels(q, end)
	if active.Stale || len(active.Zones) != 4 || active.Zones[0].ValidUntil != "2026-12-07" {
		t.Fatal("active up to last Eastern date", active)
	}
	expired := chartLevels(q, end.Add(time.Second))
	if expired.Stale || len(expired.Zones) == 0 || !reflect.DeepEqual(expired.Zones, technicalZones(bars)) {
		t.Fatal("expired edition should fall back to dated technical zones", expired)
	}
	// An upstream that keeps re-serving old data can have a fresh fetch time.
	nextMonth := end.AddDate(0, 1, 0)
	q.FetchedAt = nextMonth
	if stopped := chartLevels(q, nextMonth); !stopped.Stale || stopped.BaseDay != friday || len(stopped.Zones) != 0 {
		t.Fatal("old quote promoted to a current plan", stopped)
	}
	if z := zonesFor(q.Symbol, bars, tradingDay(nextMonth)); len(z) != 0 {
		t.Fatal("new quote reused a stale daily basis for an alert", z)
	}
	q.AsOf = nextMonth
	if stuck := chartLevels(q, nextMonth); !stuck.Stale || len(stuck.Zones) != 0 {
		t.Fatal("fresh quote promoted stale bars to a current plan", stuck)
	}
	q.Bars = append(bars, Bar{Time: tradingDay(nextMonth), High: 114, Low: 88, Close: 102})
	// The new close updates both the date and the ATR-based boundaries.
	fresh := chartLevels(q, nextMonth)
	if fresh.Stale || fresh.BaseDay != tradingDay(nextMonth) || len(fresh.Zones) == 0 || fresh.Zones[0].Low == expired.Zones[0].Low {
		t.Fatal("new close should update the technical plan", fresh)
	}
	if archived := zonesFor("TSLA", nil, screenshotDate); !reflect.DeepEqual(archived, active.Zones) {
		t.Fatal("live expiry changed historical edition", archived)
	}
}

func TestTechnicalZonesUseOnlyConfirmedPivots(t *testing.T) {
	bars := make([]Bar, zoneLookback)
	for i := range bars {
		c := 100 + 4*math.Sin(float64(i)*math.Pi/4)
		bars[i] = Bar{Time: screenshotDate + int64(i)*86400, Open: c, Close: c, High: c + 1, Low: c - 1}
	}
	zones := technicalZones(bars)
	if len(zones) != 2 || zones[0].Strength != "强" || zones[0].Source != "技术测算" {
		t.Fatal(zones)
	}
	for _, z := range zones {
		if z.Low >= z.High || len(z.Touches) < 2 {
			t.Fatal(z)
		}
		for i, date := range z.Touches {
			if date > bars[len(bars)-3].Time || (i > 0 && date-z.Touches[i-1] < 4*86400) {
				t.Fatal(z)
			}
		}
	}
	at := time.Unix(bars[len(bars)-1].Time, 0).UTC().Add(39 * time.Hour)
	q := referenceRow{Symbol: "QQQ", AsOf: at, Bars: append(bars, Bar{Time: tradingDay(at), High: 1e6, Low: 1, Close: 400})}
	if got := chartLevels(q, at); got.BaseDay != bars[len(bars)-1].Time || !reflect.DeepEqual(got.Zones, zones) {
		t.Fatal("partial day changed zone boundaries", got)
	}
}
func TestZoneCrossingsAndGaps(t *testing.T) {
	z := priceZone{Low: 10, High: 20}
	for _, c := range []struct {
		a, b float64
		want string
	}{
		{9, 10, "enter"}, {21, 20, "enter"}, {10, 20, ""}, {15, 21, "above"}, {15, 9, "below"},
		{9, 25, "above"}, {25, 9, "below"}, {9, 9, ""}, {12, 12, ""},
	} {
		if got := zoneTransition(z, c.a, c.b); got != c.want {
			t.Fatal(c, got)
		}
	}
}

func TestZonePrivateDeliveryRetriesAndStaleQuotes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alerts.db")
	db, err := openDB(path)
	if err != nil {
		t.Fatal(err)
	}
	s := newReferenceSource(db)
	open := time.Date(2026, 12, 1, 9, 30, 0, 0, eastern)
	for _, name := range []string{"early", "late", "other"} {
		if _, err = db.Exec("INSERT INTO users(name,role) VALUES(?,'reader')", name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.Exec("INSERT INTO level_subs VALUES(1,'TSLA',?),(2,'TSLA',?),(3,'SPX',?)", open.Unix()-1, open.Unix()+60, open.Unix()-1); err != nil {
		t.Fatal(err)
	}
	q := referenceRow{Symbol: "TSLA", Bars: []Bar{{Time: screenshotDate - 86400, Close: 413.73}, {Time: screenshotDate, High: 470, Low: 350}}}
	save := func(minutes int, price float64, lag time.Duration) {
		t.Helper()
		q.Price = price
		q.AsOf = open.Add(time.Duration(minutes) * time.Minute)
		q.FetchedAt = q.AsOf.Add(lag)
		if err := s.save(q); err != nil {
			t.Fatal(err)
		}
	}
	save(4, 423, 5*time.Minute)
	save(4, 423, 5*time.Minute)
	save(2, 470, 5*time.Minute)
	save(9, 466, 5*time.Minute)
	save(14, 445, 5*time.Minute)
	save(20, 465.2, 5*time.Minute)
	db.Close()
	db, err = openDB(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s = newReferenceSource(db)
	save(25, 468, 5*time.Minute)
	save(30, 411, 2*time.Hour)
	for i, want := range []int{2, 2, 0} {
		inbox, err := readLevelInbox(db, int64(i+1))
		if err != nil || len(inbox.Alerts) != want || len(inbox.Following) != 1 {
			t.Fatal(i, inbox, err)
		}
		if want > 0 {
			first := inbox.Alerts[len(inbox.Alerts)-1]
			if first.Study == nil || first.Study.Day != screenshotDate-86400 || first.Study.Histogram != nil || first.Study.Bias != "pending" {
				t.Fatal("delivery should preserve prior close information", first)
			}
			if first.Zone.Low != 419 || first.Zone.High != 465 || first.Zone.Source != "视野环球财经 · 用户提供的截图" {
				t.Fatal(first)
			}
			if i == 0 && (first.Kind != "enter" || first.Price != 423) {
				t.Fatal(first)
			}
			if i == 1 && (first.Kind != "above" || first.Price != 466) {
				t.Fatal(first)
			}
		}
	}
}
