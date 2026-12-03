package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

type chartBar struct {
	Bar
	Volume, VWAP *float64
}

type chartSignal struct {
	End  int64
	Kind string
	Zone priceZone
}

type intradayChart struct {
	Day          int64
	Bars         []chartBar
	Points       []indicatorPoint
	Zones        []priceZone
	Signals      []chartSignal
	VolumeSymbol string
	Updating     bool
}

func (s *decisionService) chart(symbol string, day int64, now time.Time) (intradayChart, error) {
	s.kick()
	s.mu.RLock()
	updating := s.busy
	s.mu.RUnlock()
	out := intradayChart{Day: day, Bars: []chartBar{}, Signals: []chartSignal{}, VolumeSymbol: symbol, Updating: updating}
	cut := now.Unix()
	if day > 0 {
		date, _ := time.ParseInLocation(time.DateOnly, dayText(day), eastern)
		cut = min(cut, date.AddDate(0, 0, 1).Unix()-1)
	}
	bars, err := s.readBars(symbol, cut)
	if err != nil || len(bars) == 0 {
		return out, err
	}
	if day == 0 {
		out.Day = dayOf(bars[len(bars)-1].End)
	}
	session := barsFor(bars, out.Day)
	if len(session) == 0 {
		return out, nil
	}
	prices := make([]Bar, len(bars))
	for i, b := range bars {
		prices[i] = Bar{Time: b.End, Open: b.Open, High: b.High, Low: b.Low, Close: b.Close}
	}
	points := indicatorSeries(prices)
	visible := len(bars) - len(session)
	out.Points = points[visible:]
	volumeBars := session
	if etf := indexETF[symbol]; etf != "" {
		out.VolumeSymbol = etf
		proxy, err := s.readBars(etf, session[len(session)-1].End)
		if err != nil {
			return out, err
		}
		volumeBars = barsFor(proxy, out.Day)
	}
	volumes := make(map[int64]float64, len(volumeBars))
	for _, b := range volumeBars {
		if b.Volume > 0 {
			volumes[b.End] = b.Volume
		}
	}
	studies := barStudies(session)
	out.Bars = make([]chartBar, 0, len(session))
	for _, b := range prices[visible:] {
		row := chartBar{Bar: b}
		if v, ok := volumes[b.Time]; ok {
			row.Volume = ptr(v)
		}
		// An ETF VWAP is denominated in dollars and cannot share an index price scale.
		if out.VolumeSymbol == symbol {
			row.VWAP = studies[b.Time].VWAP
		}
		out.Bars = append(out.Bars, row)
	}
	var raw []byte
	err = s.db.QueryRow("SELECT body FROM decision_days WHERE symbol=? AND day=?", symbol, out.Day).Scan(&raw)
	if err == nil {
		var plan dayDecision
		if err = json.Unmarshal(raw, &plan); err != nil {
			return out, err
		}
		out.Zones = plan.Zones
	} else if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	rows, err := s.db.Query(`SELECT s.body FROM decision_signals s JOIN decision_bars b ON b.symbol=s.symbol AND b.end=s.end
		WHERE s.symbol=? AND s.day=? AND s.end<=? AND s.kind IN ('touch15','reclaim','breakout')
		ORDER BY s.end,s.kind,s.zone`, symbol, out.Day, cut)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var signal chartSignal
		if err = rows.Scan(&raw); err != nil {
			return out, err
		}
		if err = json.Unmarshal(raw, &signal); err != nil {
			return out, err
		}
		out.Signals = append(out.Signals, signal)
	}
	return out, rows.Err()
}
