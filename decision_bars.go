package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"
)

// End is the close of a regular-session 15-minute bar, in Unix seconds.
type decisionBar struct {
	End                                    int64
	Open, High, Low, Close, Volume, Amount float64
}

const quarter = int64(15 * 60)

var intradaySymbols = func() []string {
	var symbols []string
	for _, inst := range universe {
		symbols = append(symbols, inst.Symbol)
	}
	for _, inst := range universe {
		if inst.peerETF != "" && !slices.Contains(symbols, inst.peerETF) {
			symbols = append(symbols, inst.peerETF)
		}
	}
	return symbols
}()

var indexETF = map[string]string{"SPX": "SPY", "NDX": "QQQ"}

func publicData(client *http.Client, addr string, limit int64) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, addr, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; EasyTrade/1.0)")
	req.Header.Set("Accept", "*/*")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("provider HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if int64(len(b)) > limit {
		return nil, errors.New("provider response exceeds limit")
	}
	return b, err
}
func fetchDecisionBars(client *http.Client, symbol string, now time.Time) ([]decisionBar, error) {
	code := symbol
	switch symbol {
	case "SPX":
		code = ".INX"
	case "NDX":
		code = ".NDX"
	}
	b, err := publicData(client, "https://stock.finance.sina.com.cn/usstock/api/json.php/US_MinKService.getMinK?symbol="+url.QueryEscape(code)+"&type=15", 512<<10)
	if err != nil {
		return nil, err
	}
	return parseDecisionBars(b, now)
}
func dayOf(end int64) int64 { return tradingDay(time.Unix(end, 0)) }
func closeSlot(end int64) int {
	t := time.Unix(end, 0).In(eastern)
	return t.Hour()*60 + t.Minute() - 570
}
func sessionMinutes(end int64) int {
	t := time.Unix(end, 0).In(eastern)
	m, d := t.Month(), t.Day()
	if (m == time.November && t.Weekday() == time.Friday && d >= 23 && d <= 29) || (m == time.December && d == 24) || (m == time.July && d == 3) {
		return 210
	}
	return 390
}
func parseDecisionBars(raw []byte, now time.Time) ([]decisionBar, error) {
	var rows []struct{ D, O, H, L, C, V, A string }
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	out := []decisionBar{}
	// A successor timestamp proves the previous interval has ended at the
	// provider. Using wall time alone would include delayed, partial bars.
	for i := 0; i+1 < len(rows); i++ {
		row := rows[i]
		const stamp = "2006-01-02 15:04:05"
		t, err := time.ParseInLocation(stamp, row.D, eastern)
		next, nextErr := time.ParseInLocation(stamp, rows[i+1].D, eastern)
		if err != nil || nextErr != nil || !next.After(t) || next.After(now.Add(15*time.Minute)) {
			continue
		}
		end := t.Unix()
		slot := closeSlot(end)
		if end > now.Unix() || t.Second() != 0 || t.Weekday() == time.Saturday || t.Weekday() == time.Sunday || slot < 15 || slot > sessionMinutes(end) || slot%15 != 0 || (len(out) > 0 && out[len(out)-1].End >= end) {
			continue
		}
		var v [6]float64
		valid := true
		for i, field := range []string{row.O, row.H, row.L, row.C, row.V, row.A} {
			n, e := strconv.ParseFloat(field, 64)
			if e != nil || n < 0 || math.IsNaN(n) || math.IsInf(n, 0) {
				valid = false
				break
			}
			v[i] = n
		}
		if !valid || v[2] <= 0 || v[1] < max(v[0], v[3]) || v[2] > min(v[0], v[3]) {
			continue
		}
		out = append(out, decisionBar{end, v[0], v[1], v[2], v[3], v[4], v[5]})
	}
	if len(out) == 0 {
		return nil, errors.New("no closed regular-session bars")
	}
	return out, nil
}

type barFactors struct {
	VWAP, RVOL, Return, Close *float64
	VWAPPct                   *float64   `json:",omitempty"`
	VWAPBands                 *vwapBands `json:",omitempty"`
	Samples                   int
}

type vwapBands struct{ Lower2, Lower1, Upper1, Upper2 float64 }

func ptr(v float64) *float64 { return &v }
func barStudies(bars []decisionBar) map[int64]barFactors {
	out := make(map[int64]barFactors, len(bars))
	var prior []map[int]float64
	var slots map[int]float64
	var day, previous int64
	var open, vol, amount, mean, m2 float64
	var complete, turnoverOK bool
	for _, b := range bars {
		d := dayOf(b.End)
		slot := closeSlot(b.End)
		if day != d {
			if slots != nil {
				prior = append(prior, slots)
				if len(prior) > 20 {
					prior = prior[1:]
				}
			}
			day = d
			slots = map[int]float64{}
			open = b.Open
			vol = 0
			amount = 0
			mean, m2 = 0, 0
			complete = slot == 15
			turnoverOK = true
		} else if b.End-previous != quarter {
			complete = false
		}
		previous = b.End
		_, hasOpen := slots[15]
		v := barFactors{Close: ptr(b.Close)}
		if slot == 15 || hasOpen {
			v.Return = ptr(100 * (b.Close/open - 1))
		}
		var sum float64
		for _, p := range prior {
			if n, ok := p[slot]; ok {
				sum += n
				v.Samples++
			}
		}
		if v.Samples == 20 && sum > 0 {
			v.RVOL = ptr(b.Volume * 20 / sum)
		}
		slots[slot] = b.Volume
		vol += b.Volume
		amount += b.Amount
		if b.Volume > 0 {
			price := b.Amount / b.Volume
			turnoverOK = turnoverOK && price >= b.Low*.995 && price <= b.High*1.005
			delta := price - mean
			mean += delta * b.Volume / vol
			m2 += b.Volume * delta * (price - mean)
		}
		if complete && turnoverOK && vol > 0 {
			vwap := amount / vol
			v.VWAP = ptr(vwap)
			v.VWAPPct = ptr(100 * (b.Close/vwap - 1))
			sd := math.Sqrt(max(0, m2/vol))
			v.VWAPBands = &vwapBands{vwap - 2*sd, vwap - sd, vwap + sd, vwap + 2*sd}
		}
		out[b.End] = v
	}
	return out
}

type evidence struct {
	barFactors
	VolumeSymbol, Benchmark, Sector        string
	Relative, SectorRelative, SectorMarket *float64
}

func pointEvidence(symbol string, end int64, studies map[string]map[int64]barFactors) evidence {
	vSymbol := symbol
	if e := indexETF[symbol]; e != "" {
		vSymbol = e
	}
	inst, _, _ := instrument(symbol)
	e := evidence{barFactors: studies[vSymbol][end], VolumeSymbol: vSymbol, Benchmark: "QQQ", Sector: inst.peerETF}
	if symbol == "QQQ" || symbol == "NDX" {
		e.Benchmark = "SPY"
	}
	if symbol == "SPY" || symbol == "SPX" {
		e.Benchmark = "QQQ"
	}
	r := studies[symbol][end].Return
	bench := studies[e.Benchmark][end].Return
	if r != nil && bench != nil {
		e.Relative = ptr(*r - *bench)
	}
	if s := studies[e.Sector][end].Return; s != nil && r != nil {
		e.SectorRelative = ptr(*r - *s)
		if bench != nil {
			e.SectorMarket = ptr(*s - *bench)
		}
	}
	return e
}
func sortedDays(bars []decisionBar) []int64 {
	days := []int64{}
	for _, b := range bars {
		day := dayOf(b.End)
		if len(days) == 0 || days[len(days)-1] != day {
			days = append(days, day)
		}
	}
	return days
}
func barsFor(b []decisionBar, day int64) []decisionBar {
	i, _ := slices.BinarySearchFunc(b, day, func(b decisionBar, d int64) int { return int(dayOf(b.End) - d) })
	j := i
	for j < len(b) && dayOf(b[j].End) == day {
		j++
	}
	return b[i:j]
}
