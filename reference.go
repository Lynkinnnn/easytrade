package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
	_ "time/tzdata"
)

const referenceEndpoint = "https://proxy.finance.qq.com/ifzqgtimg/appstock/app/newfqkline/get"
const referenceRefresh = 5 * time.Minute
const manualReferenceRefresh = 15 * time.Second
const referenceChartBars = 120
const referenceHistoryBars = 250

type referenceRow struct {
	Symbol, Name, Group  string
	Exchange             string `json:",omitempty"`
	Theme                string `json:",omitempty"`
	Price, PreviousClose float64
	AsOf                 time.Time
	FetchedAt            time.Time
	Bars                 []Bar
	Cached               bool
	Levels               *referenceLevels `json:",omitempty"`
}
type referenceView struct {
	Rows     map[string]referenceRow
	Updating bool
}
type referenceSource struct {
	db       *sql.DB
	client   *http.Client
	mu       sync.Mutex
	inFlight chan struct{}
	finished time.Time
	failed   map[string]bool
}

func newReferenceSource(db *sql.DB) *referenceSource {
	return &referenceSource{db: db, client: &http.Client{Timeout: 7 * time.Second}, failed: make(map[string]bool)}
}
func (s *referenceSource) startIfDue(interval time.Duration) <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.inFlight == nil && time.Since(s.finished) >= interval {
		s.inFlight = make(chan struct{})
		go s.refresh()
	}
	return s.inFlight
}
func (s *referenceSource) view() (referenceView, error) {
	s.startIfDue(referenceRefresh)
	s.mu.Lock()
	result := referenceView{Updating: s.inFlight != nil, Rows: make(map[string]referenceRow)}
	failed := make(map[string]bool, len(s.failed))
	for k, v := range s.failed {
		failed[k] = v
	}
	s.mu.Unlock()
	rows, err := s.db.Query("SELECT body FROM reference_prices")
	if err != nil {
		return result, err
	}
	defer rows.Close()
	now := time.Now()
	for rows.Next() {
		var raw string
		var row referenceRow
		if err := rows.Scan(&raw); err != nil {
			return result, err
		}
		if err := json.Unmarshal([]byte(raw), &row); err != nil {
			return result, err
		}
		if inst, _, ok := instrument(row.Symbol); ok {
			row.Exchange, row.Theme = inst.Exchange, inst.Theme
		}
		row.Cached = failed[row.Symbol] || time.Since(row.FetchedAt) > 2*referenceRefresh
		row.Levels = chartLevels(row, now)
		// Keep the earlier bars in SQLite to seed daily indicators, while
		// sending the existing chart window to the browser.
		row.Bars = row.Bars[max(0, len(row.Bars)-referenceChartBars):]
		result.Rows[row.Symbol] = row
	}
	return result, rows.Err()
}
func (s *referenceSource) refresh() {
	jobs := make(chan Instrument)
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for inst := range jobs {
				row, err := s.fetch(inst)
				if err == nil {
					err = s.save(row)
				}
				s.mu.Lock()
				s.failed[inst.Symbol] = err != nil
				s.mu.Unlock()
				if err != nil {
					log.Printf("reference quote %s: %v", inst.Symbol, err)
				}
			}
		}()
	}
	for _, inst := range universe {
		jobs <- inst
	}
	close(jobs)
	wg.Wait()
	s.mu.Lock()
	s.finished = time.Now()
	close(s.inFlight)
	s.inFlight = nil
	s.mu.Unlock()
}
func (s *referenceSource) fetch(inst Instrument) (referenceRow, error) {
	code := inst.quoteCode
	addr := referenceEndpoint + "?" + url.Values{"param": {code + ",day,,," + strconv.Itoa(referenceHistoryBars) + ","}}.Encode()
	resp, err := s.client.Get(addr)
	if err != nil {
		return referenceRow{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return referenceRow{}, errors.New(resp.Status)
	}
	return decodeReference(inst, code, io.LimitReader(resp.Body, 512<<10))
}
func positive(raw string) (float64, bool) {
	x, err := strconv.ParseFloat(raw, 64)
	return x, err == nil && x > 0 && !math.IsInf(x, 0) && !math.IsNaN(x)
}
func decodeReference(inst Instrument, code string, r io.Reader) (referenceRow, error) {
	var payload struct {
		Code int
		Data map[string]struct {
			Day [][]json.RawMessage
			Qt  map[string]json.RawMessage
		}
	}
	if err := json.NewDecoder(r).Decode(&payload); err != nil {
		return referenceRow{}, err
	}
	body, ok := payload.Data[code]
	if payload.Code != 0 || !ok {
		return referenceRow{}, errors.New("missing security data")
	}
	var fields []string
	if err := json.Unmarshal(body.Qt[code], &fields); err != nil || len(fields) <= 35 || fields[2] != code[2:] || fields[35] != "USD" {
		return referenceRow{}, errors.New("invalid security quote")
	}
	et, err := time.LoadLocation("America/New_York")
	if err != nil {
		return referenceRow{}, err
	}
	when, err := time.ParseInLocation("2006-01-02 15:04:05", fields[30], et)
	if err != nil {
		return referenceRow{}, err
	}
	p, ok := positive(fields[3])
	if !ok {
		return referenceRow{}, errors.New("invalid market price")
	}
	prev, _ := positive(fields[4])
	row := referenceRow{Symbol: inst.Symbol, Name: inst.Name, Group: inst.Group, Price: p, PreviousClose: prev, AsOf: when.UTC(), FetchedAt: time.Now().UTC(), Bars: []Bar{}}
	for _, record := range body.Day {
		if len(record) < 5 {
			continue
		}
		var f [5]string
		valid := true
		for i := range f {
			if json.Unmarshal(record[i], &f[i]) != nil {
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		date, err := time.Parse("2006-01-02", f[0])
		o, a := positive(f[1])
		c, b := positive(f[2])
		h, d := positive(f[3])
		l, e := positive(f[4])
		if err != nil || !a || !b || !d || !e || l > math.Min(o, c) || h < math.Max(o, c) || f[0] > when.Format("2006-01-02") {
			continue
		}
		if n := len(row.Bars); n > 0 && row.Bars[n-1].Time >= date.Unix() {
			continue
		}
		bar := Bar{Time: date.Unix(), Open: o, High: h, Low: l, Close: c}
		if len(record) > 5 {
			var volume string
			if json.Unmarshal(record[5], &volume) != nil {
				volume = string(record[5])
			}
			if v, ok := positive(volume); ok {
				bar.Volume = ptr(v)
			}
		}
		row.Bars = append(row.Bars, bar)
	}
	// The dated quote can arrive before today's candle in the daily history.
	// Use the regular-session OHLC fields from that same quote, including its
	// original timestamp. Extended-hours bid/ask fields are separate.
	o, haveOpen := positive(fields[5])
	h, haveHigh := positive(fields[33])
	l, haveLow := positive(fields[34])
	if when.Hour()*60+when.Minute() >= 570 && haveOpen && haveHigh && haveLow && l <= math.Min(o, p) && h >= math.Max(o, p) {
		bar := Bar{Time: tradingDay(when), Open: o, High: h, Low: l, Close: p}
		n := len(row.Bars)
		if n == 0 || row.Bars[n-1].Time < bar.Time {
			row.Bars = append(row.Bars, bar)
		} else if last := row.Bars[n-1]; last.Time == bar.Time && h >= last.High && l <= last.Low {
			bar.Volume = last.Volume
			row.Bars[n-1] = bar
		}
	}
	return row, nil
}
