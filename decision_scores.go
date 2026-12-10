package main

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
)

type scoreFilters struct {
	scope, sample, event, compare string
	factors                       map[string]string
}

var factorsForScore = []string{"trend", "volume", "term", "range", "expiry"}

func scoreFiltersFrom(q url.Values) (scoreFilters, error) {
	f := scoreFilters{scope: q.Get("scope"), sample: q.Get("sample"), event: q.Get("segment"), compare: q.Get("compare"), factors: map[string]string{}}
	if !slices.Contains([]string{"", "all", "index", "tech", "speculative"}, f.scope) ||
		!slices.Contains([]string{"", "event", "trend", "volume", "term", "range", "expiry"}, f.compare) {
		return f, bad("成绩单分组无效")
	}
	for _, factor := range factorsForScore {
		if v := q.Get(factor); v != "" {
			f.factors[factor] = v
		}
	}
	return f, nil
}

type factorScore struct {
	Side, Kind, Slice                                     string
	Direction                                             string
	Total, Complete, Incomplete, Pending, Right, Reversed int
	Return, Adverse, Favorable                            float64
}

func signalDirection(s decisionSignal) int {
	switch s.Kind {
	case "support_lost", "break_failed":
		return -1
	case "touch15":
		if s.Side == "压力" {
			return -1
		}
	}
	return 1
}

func scoreFactor(s decisionSignal, key string) string {
	switch key {
	case "event":
		switch s.EventClass {
		case "事件日":
			return "event"
		case "无已知事件":
			return "ordinary"
		}
	case "expiry":
		if s.OpEx != nil {
			if *s.OpEx {
				return "opex"
			}
			return "other"
		}
	case "trend":
		if s.Structure != nil {
			switch s.Structure.Trend {
			case "bull", "bear":
				if (s.Structure.Trend == "bull") == (signalDirection(s) > 0) {
					return "aligned"
				}
				return "opposed"
			case "mixed":
				return "mixed"
			}
		}
	case "volume":
		if v := s.Factors.RVOL; v != nil {
			if *v >= 1.5 {
				return "high"
			}
			if *v < 0.8 {
				return "low"
			}
			return "mid"
		}
	case "term":
		if v := s.TermRatio; v != nil {
			if *v > 1 {
				return "inverted"
			}
			if *v < 0.9 {
				return "contango"
			}
			return "mid"
		}
	case "range":
		if s.Structure != nil && s.Structure.RangeATR != nil {
			if *s.Structure.RangeATR >= 1 {
				return "full"
			}
			return "under"
		}
	}
	return "unknown"
}

func scopedSymbols(symbol, scope string) []string {
	if scope == "" {
		return []string{symbol}
	}
	var out []string
	for _, inst := range universe {
		index := inst.Group != "个股"
		switch scope {
		case "all":
			out = append(out, inst.Symbol)
		case "index":
			if index {
				out = append(out, inst.Symbol)
			}
		case "tech":
			if !index && inst.Theme == "" {
				out = append(out, inst.Symbol)
			}
		case "speculative":
			if inst.Theme != "" {
				out = append(out, inst.Symbol)
			}
		}
	}
	return out
}

func (s *decisionService) scores(symbol string, cut int64, filters scoreFilters) ([]factorScore, error) {
	result := map[[4]string]*factorScore{}
	for _, symbol := range scopedSymbols(symbol, filters.scope) {
		signals, err := s.scoreSamples(symbol, cut)
		if err != nil {
			return nil, err
		}
		if len(signals) == 0 {
			continue
		}
		bars, err := s.readBars(symbol, cut)
		if err != nil {
			return nil, err
		}
		idx := make(map[int64]decisionBar, len(bars))
		for _, b := range bars {
			idx[b.End] = b
		}
		for _, a := range signals {
			if filters.sample != "" && a.Sample != filters.sample || filters.event != "" && a.EventClass != filters.event {
				continue
			}
			matches := true
			for key, value := range filters.factors {
				if scoreFactor(a, key) != value {
					matches = false
					break
				}
			}
			if !matches || a.Price <= 0 {
				continue
			}
			direction := "up"
			if signalDirection(a) < 0 {
				direction = "down"
			}
			slice := ""
			if filters.compare != "" {
				slice = scoreFactor(a, filters.compare)
			}
			key := [4]string{a.Side, a.Kind, slice, direction}
			r := result[key]
			if r == nil {
				r = &factorScore{Side: a.Side, Kind: a.Kind, Slice: slice, Direction: direction}
				result[key] = r
			}
			scoreWindow(r, a, idx, cut)
		}
	}
	rows := make([]factorScore, 0, len(result))
	for _, r := range result {
		if r.Complete > 0 {
			n := float64(r.Complete)
			r.Return /= n
			r.Adverse /= n
			r.Favorable /= n
		}
		rows = append(rows, *r)
	}
	slices.SortFunc(rows, func(a, b factorScore) int {
		return strings.Compare(a.Side+"|"+a.Kind+"|"+a.Slice+"|"+a.Direction, b.Side+"|"+b.Kind+"|"+b.Slice+"|"+b.Direction)
	})
	return rows, nil
}

func (s *decisionService) scoreSamples(symbol string, cut int64) ([]decisionSignal, error) {
	rows, err := s.db.Query("SELECT body FROM decision_signals WHERE symbol=? AND end BETWEEN ? AND ?", symbol, cut-90*86400, cut)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var samples []decisionSignal
	for rows.Next() {
		var raw []byte
		var signal decisionSignal
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &signal); err != nil {
			return nil, err
		}
		samples = append(samples, signal)
	}
	return samples, rows.Err()
}

func scoreWindow(row *factorScore, signal decisionSignal, bars map[int64]decisionBar, cut int64) {
	row.Total++
	if closeSlot(signal.End)+60 > sessionMinutes(signal.End) {
		row.Incomplete++
		return
	}
	if signal.End+4*quarter > cut {
		row.Pending++
		return
	}
	direction := signalDirection(signal)
	boundary := signal.Zone.Low
	switch signal.Kind {
	case "breakout", "retest", "reclaim":
		boundary = signal.Zone.High
	case "touch15":
		if direction < 0 {
			boundary = signal.Zone.High
		}
	}
	low, high, last := signal.Price, signal.Price, signal.Price
	reversed := false
	for i := int64(1); i <= 4; i++ {
		b, ok := bars[signal.End+i*quarter]
		if !ok {
			row.Incomplete++
			return
		}
		low, high, last = min(low, b.Low), max(high, b.High), b.Close
		reversed = reversed || float64(direction)*(b.Close-boundary) < 0
	}
	row.Complete++
	if reversed {
		row.Reversed++
	}
	move := 100 * float64(direction) * (last/signal.Price - 1)
	if move > 0 {
		row.Right++
	}
	row.Return += move
	favorable, adverse := high-signal.Price, signal.Price-low
	if direction < 0 {
		favorable, adverse = adverse, favorable
	}
	row.Favorable += 100 * favorable / signal.Price
	row.Adverse += 100 * adverse / signal.Price
}
