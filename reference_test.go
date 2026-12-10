package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestReferencePricesAndSessionDate(t *testing.T) {
	raw := `{"code":0,"data":{"usQQQ.OQ":{"qt":{},"day":[["2026-11-30","104","105","108","100"],["2026-11-30","104","105","108","100"],["2026-12-01","1","1","1","1"]]}}}`
	var fixture map[string]any
	if err := json.Unmarshal([]byte(raw), &fixture); err != nil {
		t.Fatal(err)
	}
	q := make([]string, 36)
	q[2] = "QQQ.OQ"
	q[3] = "105"
	q[4] = "104"
	q[30] = "2026-11-30 16:00:01"
	q[35] = "USD"
	item := fixture["data"].(map[string]any)["usQQQ.OQ"].(map[string]any)
	item["qt"] = map[string]any{"usQQQ.OQ": q, "market": map[string]any{"x": 1}}
	parse := func() (referenceRow, error) {
		b, _ := json.Marshal(fixture)
		return decodeReference(universe[0], "usQQQ.OQ", strings.NewReader(string(b)))
	}
	r, err := parse()
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Bars) != 1 || r.Price != 105 || r.AsOf.Format(time.RFC3339) != "2026-11-30T21:00:01Z" || r.Bars[0].Close != 105 {
		t.Fatal(r)
	}
	q[30], q[5], q[33], q[34] = "2026-12-02 10:00:00", "104", "109", "99"
	item["day"] = [][]string{{"2026-12-01", "104", "103", "106", "101"}}
	r, err = parse()
	if err != nil || len(r.Bars) != 2 || r.Bars[1].Time != tradingDay(r.AsOf) || r.Bars[1].High != 109 || r.Bars[1].Low != 99 {
		t.Fatal("missing developing candle from quote OHLC", r, err)
	}
	q[2] = "SPY.AM"
	if _, err = parse(); err == nil {
		t.Fatal("wrong security accepted")
	}
}
func TestReferenceOutagePreservesCachedPrice(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	date := time.Date(2026, 11, 30, 21, 0, 0, 0, time.UTC)
	old := referenceRow{Symbol: "QQQ", Price: 109, AsOf: date, FetchedAt: time.Now().UTC(), Bars: []Bar{{Time: date.Unix(), Close: 109}}}
	raw, _ := json.Marshal(old)
	if _, err = db.Exec("INSERT INTO reference_prices VALUES (?,?,?)", "QQQ", date.Unix(), string(raw)); err != nil {
		t.Fatal(err)
	}
	s := newReferenceSource(db)
	s.client = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 503, Status: "503", Body: http.NoBody}, nil
	})}
	<-s.startIfDue(referenceRefresh)
	got, err := s.view()
	row := got.Rows["QQQ"]
	if err != nil || !row.Cached || row.Price != old.Price || !row.AsOf.Equal(old.AsOf) || len(row.Bars) != 1 {
		t.Fatal(row, err)
	}
}

func TestManualRefreshSharesWorkAndHonorsCooldown(t *testing.T) {
	s := newReferenceSource(nil)
	s.finished = time.Now().Add(-time.Minute)
	gate := make(chan struct{})
	s.client.Transport = roundTrip(func(*http.Request) (*http.Response, error) {
		<-gate
		return &http.Response{StatusCode: 503, Status: "503", Body: http.NoBody}, nil
	})
	if done := s.startIfDue(referenceRefresh); done != nil {
		close(gate)
		<-done
		t.Fatal("background cycle started early")
	}
	first := s.startIfDue(manualReferenceRefresh)
	second := s.startIfDue(manualReferenceRefresh)
	background := s.startIfDue(referenceRefresh)
	close(gate)
	if first == nil || first != second || first != background {
		t.Fatal("concurrent refresh requests did not join one provider batch")
	}
	<-first
	if done := s.startIfDue(manualReferenceRefresh); done != nil {
		<-done
		t.Fatal("immediate retry started another batch")
	}
}

func TestDailyIndicatorsUseBarsBeforeChartWindow(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "warmup.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const code = "usQQQ.OQ"
	const stamp = "2026-12-08 16:00:01"
	last := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	daily := make([][]string, referenceHistoryBars)
	for i := range daily {
		day := last.AddDate(0, 0, i-len(daily)+1).Format(time.DateOnly)
		daily[i] = []string{day, "104", "105", "108", "100", "500"}
	}
	quote := make([]string, 36)
	quote[2], quote[3], quote[4], quote[30], quote[35] = "QQQ.OQ", "105", "104", stamp, "USD"
	raw, err := json.Marshal(map[string]any{
		"code": 0,
		"data": map[string]any{code: map[string]any{"day": daily, "qt": map[string]any{code: quote}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := newReferenceSource(db)
	s.finished = time.Now()
	s.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if got := r.URL.Query().Get("param"); got != code+",day,,,250," {
			t.Fatalf("reference query = %q, want the full warm-up history", got)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(raw))}, nil
	})
	row, err := s.fetch(universe[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := s.save(row); err != nil {
		t.Fatal(err)
	}
	view, err := s.view()
	if err != nil {
		t.Fatal(err)
	}
	bars := view.Rows["QQQ"].Bars
	if len(bars) != referenceChartBars {
		t.Fatalf("chart has %d bars", len(bars))
	}
	if bars[0].Volume == nil || *bars[0].Volume != 500 {
		t.Fatal("missing daily volume")
	}
	for _, end := range []int64{bars[0].Time, bars[len(bars)-1].Time} {
		w := authRequest(&server{db: db, public: true}, "GET", "indicators?symbol=QQQ&day="+strconv.FormatInt(end, 10), nil, nil)
		var points []indicatorPoint
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &points) != nil || len(points) == 0 {
			t.Fatalf("indicators unavailable for %d: %d", end, w.Code)
		}
		i := slices.IndexFunc(points, func(p indicatorPoint) bool { return p.Day == bars[0].Time })
		if i < 0 || points[i].EMA20 == nil || points[i].Histogram == nil || points[len(points)-1].Day != end {
			t.Fatal("indicator history must warm up before the first candle and stop at the selected close")
		}
	}
}
