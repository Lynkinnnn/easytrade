package main

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"
)

type priceZone struct {
	Low, High                    float64
	Role, Strength, Note, Source string
	Basis                        int64
	ValidUntil                   string  `json:",omitempty"`
	Touches                      []int64 `json:",omitempty"`
}

type referenceLevels struct {
	BaseDay int64
	Stale   bool
	Zones   []priceZone
}

//go:embed zone_notes.json
var defaultNotes []byte

type zoneEdition struct {
	Symbol, From, Until, Source string
	Zones                       []priceZone
}
type zoneBook map[string][]zoneEdition

const defaultNoteDays = 7 // Calendar days, including the first day.
const maxZoneDataAge = 7 * 24 * time.Hour

func loadZoneBook(data []byte) (zoneBook, error) {
	var editions []zoneEdition
	if err := json.Unmarshal(data, &editions); err != nil {
		return nil, err
	}
	book := zoneBook{}
	for _, e := range editions {
		from, err := time.Parse(time.DateOnly, e.From)
		if err != nil {
			return nil, err
		}
		if e.Until == "" {
			e.Until = from.AddDate(0, 0, defaultNoteDays-1).Format(time.DateOnly)
		} else {
			end, err := time.Parse(time.DateOnly, e.Until)
			if err != nil || end.Before(from) {
				return nil, errors.New("invalid zone end date")
			}
		}
		if _, _, ok := instrument(e.Symbol); !ok || e.Source == "" || len(e.Zones) == 0 {
			return nil, errors.New("missing zone symbol, source or ranges")
		}
		for i := range e.Zones {
			z := &e.Zones[i]
			if z.Low <= 0 || z.High <= z.Low || z.Role == "" {
				return nil, fmt.Errorf("invalid zone for %s", e.Symbol)
			}
			if z.Strength == "" {
				z.Strength = "未标注"
			}
			z.Source, z.Basis, z.ValidUntil, z.Touches = e.Source, from.Unix(), e.Until, nil
		}
		for _, old := range book[e.Symbol] {
			if old.From == e.From {
				return nil, fmt.Errorf("duplicate zone edition for %s on %s", e.Symbol, e.From)
			}
		}
		book[e.Symbol] = append(book[e.Symbol], e)
	}
	for _, list := range book {
		slices.SortFunc(list, func(a, b zoneEdition) int { return cmp.Compare(b.From, a.From) })
	}
	return book, nil
}

var analystZones = func() zoneBook {
	book, err := loadZoneBook(defaultNotes)
	if err != nil {
		panic(err)
	}
	return book
}()

func (book zoneBook) forDay(symbol string, day int64) []priceZone {
	date := time.Unix(day, 0).UTC().Format(time.DateOnly)
	for _, e := range book[symbol] {
		if date < e.From {
			continue
		}
		if date > e.Until {
			return nil
		}
		return e.Zones
	}
	return nil
}

func closedHistory(q referenceRow) []Bar {
	bars := q.Bars
	n := len(bars)
	if n > 0 && bars[n-1].Time == tradingDay(q.AsOf) && q.AsOf.In(eastern).Hour() < 16 {
		return bars[:n-1]
	}
	return bars
}
func zoneDataExpired(basis, day int64) bool {
	return day-basis > int64(maxZoneDataAge/time.Second)
}

func chartLevels(q referenceRow, now time.Time) *referenceLevels {
	base := closedHistory(q)
	today := tradingDay(now)
	p := &referenceLevels{Stale: zoneDataExpired(tradingDay(q.AsOf), today), Zones: []priceZone{}}
	effective := today
	if len(base) > 0 {
		p.BaseDay = base[len(base)-1].Time
		// A completed close supplies the plan going forward. A stopped feed
		// must never freeze the date used to expire a live observation plan.
		effective = max(effective, p.BaseDay+86400)
		p.Stale = p.Stale || zoneDataExpired(p.BaseDay, effective)
	}
	if p.Stale {
		return p
	}
	p.Zones = zonesFor(q.Symbol, base, effective)
	return p
}

func zonesFor(symbol string, before []Bar, day int64) []priceZone {
	if len(before) > 0 && zoneDataExpired(before[len(before)-1].Time, day) {
		return []priceZone{}
	}
	if zones := analystZones.forDay(symbol, day); len(zones) > 0 {
		return zones
	}
	return technicalZones(before)
}

type turningPoint struct {
	price float64
	i     int
}

const zoneLookback = 40

func technicalZones(bars []Bar) []priceZone {
	zones := []priceZone{}
	if len(bars) < zoneLookback {
		return zones
	}
	bars = bars[len(bars)-zoneLookback:]
	last := bars[len(bars)-1]
	var tr float64
	for i := len(bars) - 14; i < len(bars); i++ {
		b := bars[i]
		tr += max(b.High, bars[i-1].Close) - min(b.Low, bars[i-1].Close)
	}
	atr := tr / 14
	if atr <= 0 {
		return zones
	}
	// A pivot needs two complete bars on each side. Nearby pivots of either
	// kind may describe the same price area; count separated visits only.
	var points []turningPoint
	for i := 2; i < len(bars)-2; i++ {
		b := bars[i]
		if b.High > max(bars[i-2].High, bars[i-1].High) && b.High >= max(bars[i+1].High, bars[i+2].High) {
			points = append(points, turningPoint{b.High, i})
		}
		if b.Low < min(bars[i-2].Low, bars[i-1].Low) && b.Low <= min(bars[i+1].Low, bars[i+2].Low) {
			points = append(points, turningPoint{b.Low, i})
		}
	}
	slices.SortStableFunc(points, func(a, b turningPoint) int { return cmp.Compare(a.price, b.price) })
	for len(points) > 0 {
		n := 1
		for n < len(points) && points[n].price-points[0].price <= 0.8*atr {
			n++
		}
		group := points[:n]
		points = points[n:]
		if len(group) < 2 {
			continue
		}
		slices.SortFunc(group, func(a, b turningPoint) int { return cmp.Compare(a.i, b.i) })
		var dates []int64
		lo, hi := group[0].price, group[0].price
		prev := -4
		for _, p := range group {
			if p.i-prev < 4 {
				continue
			}
			dates = append(dates, bars[p.i].Time)
			lo, hi = min(lo, p.price), max(hi, p.price)
			prev = p.i
		}
		if len(dates) < 2 {
			continue
		}
		// Narrow padding is limited to preserve the gap between clusters.
		lo = math.Max(0.01, math.Floor((lo-.1*atr)*100)/100)
		hi = math.Ceil((hi+.1*atr)*100) / 100
		role, note := "整理区", "区内观察；越过边界后关注能否站稳"
		if last.Close > hi {
			role, note = "支撑观察", "回到区内观察承接；跌破下沿关注转弱"
		}
		if last.Close < lo {
			role, note = "压力观察", "进入区内观察阻力；越过上沿关注能否站稳"
		}
		strength := "中"
		if len(dates) >= 3 {
			strength = "强"
		}
		zones = append(zones, priceZone{Low: lo, High: hi, Role: role, Strength: strength, Note: note, Source: "技术测算", Basis: last.Time, Touches: dates})
	}
	distance := func(z priceZone) float64 { return max(z.Low-last.Close, last.Close-z.High, 0) }
	slices.SortStableFunc(zones, func(a, b priceZone) int { return cmp.Compare(distance(a), distance(b)) })
	zones = zones[:min(4, len(zones))]
	slices.SortFunc(zones, func(a, b priceZone) int { return cmp.Compare(b.Low, a.Low) })
	return zones
}

// Compare actual sampled prices. A jump across the whole range records the
// crossed boundary without fabricating a trade inside the band.
func zoneTransition(z priceZone, before, after float64) string {
	switch {
	case before <= z.High && after > z.High:
		return "above"
	case before >= z.Low && after < z.Low:
		return "below"
	case (before < z.Low || before > z.High) && after >= z.Low && after <= z.High:
		return "enter"
	default:
		return ""
	}
}
func zoneKey(z priceZone) string { return fmt.Sprintf("%s/%.2f/%.2f", z.Source, z.Low, z.High) }
