package main

import "time"

type structureReading struct {
	PDH, PDL, WeekHigh, WeekLow              *float64
	ORB15High, ORB15Low, ORB30High, ORB30Low *float64
	GapPct, GapATR, RangeATR                 *float64
	GapFilled                                *bool
	Trend                                    string
}

type candleQuality struct {
	CLV, UpperWick, LowerWick float64
}

func qualityOf(b decisionBar) *candleQuality {
	width := b.High - b.Low
	if width <= 0 {
		return nil
	}
	return &candleQuality{
		CLV:       (b.Close - b.Low) / width,
		UpperWick: (b.High - max(b.Open, b.Close)) / width,
		LowerWick: (min(b.Open, b.Close) - b.Low) / width,
	}
}

func sessionStructure(day int64, bars []decisionBar, before []Bar, seed indicatorPoint) []structureReading {
	var ctx structureReading
	var priorClose float64
	if len(before) > 0 {
		p := before[len(before)-1]
		if !zoneDataExpired(p.Time, day) {
			ctx.PDH, ctx.PDL = ptr(p.High), ptr(p.Low)
			priorClose = p.Close
			ctx.Trend = seed.Trend
		}
		monday := day - int64((int(time.Unix(day, 0).UTC().Weekday())+6)%7)*86400
		weekStart := monday - 7*86400
		if before[0].Time <= weekStart {
			for _, b := range before {
				if b.Time < weekStart || b.Time >= monday {
					continue
				}
				if ctx.WeekHigh == nil || b.High > *ctx.WeekHigh {
					ctx.WeekHigh = ptr(b.High)
				}
				if ctx.WeekLow == nil || b.Low < *ctx.WeekLow {
					ctx.WeekLow = ptr(b.Low)
				}
			}
		}
	}
	atr := seed.ATR14
	result := make([]structureReading, len(bars))
	var high, low, gap float64
	complete := len(bars) > 0 && closeSlot(bars[0].End) == 15
	for i, b := range bars {
		if i > 0 && b.End-bars[i-1].End != quarter {
			complete = false
		}
		if !complete {
			// Keep already completed opening ranges, and a known fill. A
			// missing interval could contain a wider range or an unseen fill.
			ctx.RangeATR = nil
			if gap > 0 && b.Low <= priorClose || gap < 0 && b.High >= priorClose {
				filled := true
				ctx.GapFilled = &filled
			} else if ctx.GapFilled != nil && !*ctx.GapFilled {
				ctx.GapFilled = nil
			}
			result[i] = ctx
			continue
		}
		if i == 0 {
			high, low = b.High, b.Low
			ctx.ORB15High, ctx.ORB15Low = ptr(high), ptr(low)
			if priorClose > 0 {
				gap = b.Open - priorClose
				ctx.GapPct = ptr(100 * gap / priorClose)
				if atr != nil && *atr > 0 {
					ctx.GapATR = ptr(gap / *atr)
				}
			}
		} else {
			high, low = max(high, b.High), min(low, b.Low)
		}
		if i == 1 {
			ctx.ORB30High, ctx.ORB30Low = ptr(high), ptr(low)
		}
		if gap != 0 {
			filled := gap > 0 && low <= priorClose || gap < 0 && high >= priorClose
			ctx.GapFilled = &filled
		}
		if priorClose > 0 && atr != nil && *atr > 0 {
			ctx.RangeATR = ptr((high - low) / *atr)
		}
		result[i] = ctx
	}
	return result
}
