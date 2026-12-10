package main

import (
	"strings"
)

type decisionSignal struct {
	Symbol, Kind, Side, Sample, EventClass string
	Day, End, Touch                        int64
	ObservedAt                             int64 `json:",omitempty"`
	Price                                  float64
	Zone                                   priceZone
	Factors                                evidence
	Events                                 []marketEvent
	Breadth                                *breadth          `json:",omitempty"`
	VIX                                    *vixReading       `json:",omitempty"`
	Structure                              *structureReading `json:",omitempty"`
	Quality                                *candleQuality    `json:",omitempty"`
	TermRatio                              *float64          `json:",omitempty"`
	OpEx                                   *bool             `json:",omitempty"`
	Target, RewardRisk                     *float64
}

func zoneSide(z priceZone, prior float64) string {
	switch {
	case strings.Contains(z.Role, "支撑") || strings.Contains(z.Role, "下沿") || strings.Contains(z.Role, "下方"):
		return "支撑"
	case strings.Contains(z.Role, "压力") || strings.Contains(z.Role, "上沿"):
		return "压力"
	case prior > z.High:
		return "支撑"
	case prior < z.Low:
		return "压力"
	}
	return ""
}
func zoneSignals(symbol string, bars []decisionBar, zones []priceZone, prior float64) []decisionSignal {
	out := []decisionSignal{}
	if len(bars) == 0 || closeSlot(bars[0].End) != 15 {
		return out
	}
	for _, z := range zones {
		side := zoneSide(z, prior)
		if side == "" {
			continue
		}
		var touch, broken int64
		previous := prior
		confirmed := false
		for i, b := range bars {
			if i > 0 && b.End-bars[i-1].End != quarter {
				break
			}
			emit := func(kind string) {
				sig := decisionSignal{Symbol: symbol, Day: dayOf(b.End), End: b.End, Touch: touch, Zone: z, Side: side, Price: b.Close, Kind: kind, Quality: qualityOf(b)}
				if b.Close > z.Low {
					for _, other := range zones {
						if other.Low > b.Close && (sig.Target == nil || other.Low < *sig.Target) {
							sig.Target = ptr(other.Low)
						}
					}
					if sig.Target != nil {
						sig.RewardRisk = ptr((*sig.Target - b.Close) / (b.Close - z.Low))
					}
				}
				out = append(out, sig)
			}
			intersects := b.Low <= z.High && b.High >= z.Low
			if touch == 0 && intersects && ((side == "支撑" && previous >= z.Low) || (side == "压力" && previous <= z.High)) {
				touch = b.End
				emit("touch15")
			}
			if side == "支撑" {
				if broken != 0 && b.High >= z.Low && b.Close < z.Low {
					emit("support_lost")
					break
				}
				if b.Close >= z.Low {
					broken = 0
				} else if broken == 0 && previous >= z.Low {
					broken = b.End
				}
				if touch != 0 && !confirmed && b.Close > z.High {
					emit("reclaim")
					confirmed = true
				}
			}
			if side == "压力" {
				if broken != 0 {
					if b.Close < z.Low {
						emit("break_failed")
						break
					}
					if !confirmed && b.Low <= z.High && b.Close >= z.High {
						emit("retest")
						confirmed = true
					}
				} else if previous <= z.High && b.Close > z.High {
					broken = b.End
					emit("breakout")
				}
			}
			previous = b.Close
		}
	}
	return out
}

type scoreRow struct {
	Rule                                                                                        string
	Total, Complete, Pending, Incomplete, Lost, FalseBreak, FalseBase, Paired, Missed, MissBase int
	Adverse, Wait, Cost                                                                         float64
}
type episodeID struct {
	Day  int64
	Zone string
}

func scoreSignals(signals []decisionSignal, bars []decisionBar, cut int64, sample, segment string) []scoreRow {
	touches := map[episodeID]decisionSignal{}
	confirms := map[episodeID]decisionSignal{}
	for _, s := range signals {
		if s.End > cut {
			continue
		}
		k := episodeID{s.Day, zoneKey(s.Zone)}
		switch s.Kind {
		case "touch15":
			touches[k] = s
		case "reclaim", "retest":
			confirms[k] = s
		}
	}
	idx := map[int64]decisionBar{}
	for _, b := range bars {
		if b.End <= cut {
			idx[b.End] = b
		}
	}
	rows := []scoreRow{{Rule: "首次触及"}, {Rule: "收复 / 回踩确认"}}
	for _, s := range signals {
		if s.End > cut || (sample != "" && s.Sample != sample) || (segment != "" && s.EventClass != segment) {
			continue
		}
		i := 0
		switch s.Kind {
		case "touch15":
		case "reclaim", "retest":
			i = 1
		default:
			continue
		}
		r := &rows[i]
		r.Total++
		k := episodeID{s.Day, zoneKey(s.Zone)}
		if t, ok := touches[k]; i == 1 && ok && s.Touch == t.End && s.End >= t.End {
			r.Paired++
			r.Wait += float64(s.End-t.End) / 60
			r.Cost += 100 * (s.Price/t.Price - 1)
		}
		horizon := s.End + 4*quarter
		if closeSlot(s.End) > sessionMinutes(s.End)-60 {
			r.Incomplete++
			continue
		}
		if horizon > cut {
			r.Pending++
			continue
		}
		low, high := s.Price, s.Price
		lost, falseBreak, full := false, false, true
		for j := int64(1); j <= 4; j++ {
			b, ok := idx[s.End+j*quarter]
			if !ok {
				full = false
				break
			}
			low = min(low, b.Low)
			high = max(high, b.High)
			lost = lost || b.Close < s.Zone.Low
			falseBreak = falseBreak || b.Close < s.Zone.High
		}
		if !full {
			r.Incomplete++
			continue
		}
		r.Complete++
		r.Adverse += 100 * (1 - low/s.Price)
		if lost {
			r.Lost++
		}
		if s.Price >= s.Zone.High {
			r.FalseBase++
			if falseBreak {
				r.FalseBreak++
			}
		}
		if i == 0 && high >= s.Price*1.01 {
			r.MissBase++
			c, ok := confirms[k]
			if !ok || c.Touch != s.End || c.End > horizon {
				r.Missed++
			}
		}
	}
	for i := range rows {
		r := &rows[i]
		if r.Complete > 0 {
			r.Adverse /= float64(r.Complete)
		}
		if r.Paired > 0 {
			r.Wait /= float64(r.Paired)
			r.Cost /= float64(r.Paired)
		}
	}
	return rows
}
