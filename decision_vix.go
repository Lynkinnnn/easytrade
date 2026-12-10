package main

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"log"
	"math"
	"slices"
	"sort"
	"strconv"
	"time"
)

const (
	vixDailyURL = "https://cdn-api.cboe.com/api/global/us_indices/daily_prices/VIX_History.csv"
	vixSpotURL  = "https://query1.finance.yahoo.com/v8/finance/chart/%5EVIX?interval=5m&range=5d"
)

type vixPoint struct {
	Time  int64
	Value float64
}

type vixReading struct {
	Value                 float64
	Day, AsOf             int64
	Basis                 string
	ComparisonDay         int64
	ChangePct, Percentile *float64
	Samples               int
	Stale                 bool
}

func validVIX(v float64) bool { return v > 0 && !math.IsInf(v, 0) && !math.IsNaN(v) }

func parseVIXDaily(raw []byte, today int64) ([]vixPoint, error) {
	r := csv.NewReader(bytes.NewReader(raw))
	header, err := r.Read()
	if err != nil || !slices.Equal(header, []string{"DATE", "OPEN", "HIGH", "LOW", "CLOSE"}) {
		return nil, errors.New("unexpected Cboe VIX history header")
	}
	var out []vixPoint
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		date, err := time.Parse("01/02/2006", row[0])
		v, parseErr := strconv.ParseFloat(row[4], 64)
		if err != nil || parseErr != nil || !validVIX(v) || (len(out) > 0 && out[len(out)-1].Time >= date.Unix()) {
			return nil, errors.New("invalid Cboe VIX history")
		}
		if date.Unix() <= today {
			out = append(out, vixPoint{date.Unix(), v})
		}
	}
	if len(out) == 0 {
		return nil, errors.New("empty Cboe VIX history")
	}
	return out, nil
}

func parseVIXSpot(raw []byte, now int64) ([]vixPoint, error) {
	points, _, err := parseYahooSpot(raw, "^VIX", "INDEX", now)
	for i := range points {
		// Preserve precision at the two decimal places used by Cboe VIX.
		points[i].Value = math.Round(points[i].Value*100) / 100
	}
	return points, err
}

func parseYahooSpot(raw []byte, symbol, kind string, now int64) ([]vixPoint, float64, error) {
	var data struct {
		Chart struct {
			Result []struct {
				Meta struct {
					Symbol, InstrumentType, DataGranularity string
					RegularMarketTime                       int64
					RegularMarketPrice, PreviousClose       float64
				}
				Timestamp  []int64
				Indicators struct{ Quote []struct{ Close []*float64 } }
			}
		}
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, 0, err
	}
	if len(data.Chart.Result) != 1 {
		return nil, 0, errors.New("missing Yahoo spot series")
	}
	r := data.Chart.Result[0]
	m := r.Meta
	if m.Symbol != symbol || m.InstrumentType != kind || m.DataGranularity != "5m" || m.RegularMarketTime <= 0 || !validVIX(m.RegularMarketPrice) {
		return nil, 0, errors.New("invalid Yahoo spot identity or time")
	}
	if m.RegularMarketTime > now && kind != "CRYPTOCURRENCY" {
		return nil, 0, errors.New("future Yahoo spot time")
	}
	if len(r.Indicators.Quote) != 1 || len(r.Timestamp) != len(r.Indicators.Quote[0].Close) {
		return nil, 0, errors.New("unaligned Yahoo spot bars")
	}
	var out []vixPoint
	for i, start := range r.Timestamp {
		if start <= 0 || (i > 0 && start <= r.Timestamp[i-1]) {
			return nil, 0, errors.New("unordered Yahoo spot bars")
		}
		v := r.Indicators.Quote[0].Close[i]
		// The vendor labels each bar by its start. A partial bar cannot be
		// assigned to that earlier time or to its as-yet unknown closing time.
		end := start + 300
		if v != nil && validVIX(*v) && end <= now && end < m.RegularMarketTime {
			out = append(out, vixPoint{end, *v})
		}
	}
	if m.RegularMarketTime <= now {
		out = append(out, vixPoint{m.RegularMarketTime, m.RegularMarketPrice})
	}
	if len(out) == 0 {
		return nil, 0, errors.New("no Yahoo observations at or before cutoff")
	}
	return out, m.PreviousClose, nil
}

func (s *decisionService) refreshVIX(now time.Time) {
	var closes []vixPoint
	s.cached("vix:closes", 2*time.Hour, &closes, func() (any, error) {
		raw, err := publicData(s.client, vixDailyURL, 2<<20)
		if err != nil {
			return nil, err
		}
		return parseVIXDaily(raw, tradingDay(now))
	})
	if len(closes) > 0 {
		s.mu.Lock()
		s.vixCloses = closes
		s.mu.Unlock()
	}
	raw, err := publicData(s.client, vixSpotURL, 1<<20)
	if err == nil {
		var points []vixPoint
		points, err = parseVIXSpot(raw, time.Now().Unix())
		if err == nil {
			err = transaction(s.db, func(tx *sql.Tx) error {
				st, e := tx.Prepare("INSERT INTO vix_spot(asof,value) VALUES(?,?) ON CONFLICT(asof) DO UPDATE SET value=excluded.value WHERE value<>excluded.value")
				if e != nil {
					return e
				}
				defer st.Close()
				for _, p := range points {
					if _, e = st.Exec(p.Time, p.Value); e != nil {
						return e
					}
				}
				return nil
			})
		}
	}
	if err != nil {
		log.Printf("VIX spot: %v", err)
	}
}

func (s *decisionService) vixAt(cut int64) *vixReading {
	var spot vixPoint
	e := s.db.QueryRow("SELECT asof,value FROM vix_spot WHERE asof<=? AND asof>=? ORDER BY asof DESC LIMIT 1", cut, cut-7*86400).Scan(&spot.Time, &spot.Value)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		log.Printf("VIX cache: %v", e)
	}
	s.mu.RLock()
	closes := s.vixCloses // published slices are immutable
	s.mu.RUnlock()
	return vixContext(closes, spot, cut)
}

func vixContext(closes []vixPoint, spot vixPoint, cut int64) *vixReading {
	d := dayOf(cut)
	// Date-only files contain no publication timestamp. Within a trading day
	// use only earlier dates as official closes, even in a historical replay.
	idx := sort.Search(len(closes), func(i int) bool { return closes[i].Time >= d })
	t := time.Unix(cut, 0).In(eastern)
	if idx < len(closes) && closes[idx].Time == d && t.Hour() >= 17 {
		idx++
	}
	var r vixReading
	if spot.Time > 0 && spot.Time <= cut && validVIX(spot.Value) {
		r = vixReading{Basis: "spot", Value: spot.Value, Day: dayOf(spot.Time), AsOf: spot.Time, Stale: cut-spot.Time > 45*60}
	}
	if idx > 0 && closes[idx-1].Time >= r.Day {
		p := closes[idx-1]
		r = vixReading{Basis: "close", Value: p.Value, Day: p.Time, Stale: d-p.Time > 4*86400}
	}
	if r.Basis == "" {
		return nil
	}
	idx = sort.Search(idx, func(i int) bool { return closes[i].Time >= r.Day })
	if idx == 0 {
		return &r
	}
	prev := closes[idx-1]
	if r.Day-prev.Time > 7*86400 {
		return &r
	}
	r.ComparisonDay = prev.Time
	r.ChangePct = ptr(100 * (r.Value/prev.Value - 1))
	window := closes[max(0, idx-60):idx]
	r.Samples = len(window)
	if len(window) == 60 {
		below := 0
		for _, p := range window {
			if p.Value <= r.Value {
				below++
			}
		}
		r.Percentile = ptr(100 * float64(below) / float64(len(window)))
	}
	return &r
}
