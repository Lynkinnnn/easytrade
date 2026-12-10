package main

import "math"

type indicatorPoint struct {
	Day                             int64
	EMA20, DIF, DEA, Histogram, RSI *float64
	EMA50                           *float64        `json:",omitempty"`
	SMA50                           *float64        `json:",omitempty"`
	SMA200                          *float64        `json:",omitempty"`
	RVOL20                          *float64        `json:",omitempty"`
	ATR14                           *float64        `json:",omitempty"`
	ATRPercentile                   *float64        `json:",omitempty"`
	Trend                           string          `json:",omitempty"`
	Relative                        []dailyRelative `json:",omitempty"`
	Cross                           string          `json:",omitempty"`
	Bias                            string
}

type dailyRelative struct {
	Benchmark string
	RS5, RS20 *float64
}

// Each EMA is seeded with the arithmetic mean of its first full period.
type ema struct {
	period, count int
	sum, value    float64
}

func (e *ema) next(x float64) *float64 {
	e.count++
	switch {
	case e.count <= e.period:
		e.sum += x
		if e.count < e.period {
			return nil
		}
		e.value = e.sum / float64(e.period)
	default:
		e.value += (2 / float64(e.period+1)) * (x - e.value)
	}
	value := e.value
	return &value
}

func indicatorSeries(bars []Bar) []indicatorPoint {
	result := make([]indicatorPoint, 0, len(bars))
	fast, slow, signal, trend := ema{period: 12}, ema{period: 26}, ema{period: 9}, ema{period: 20}
	var gain, loss float64
	for i, b := range bars {
		p := indicatorPoint{Day: b.Time, EMA20: trend.next(b.Close), Bias: "pending"}
		if i > 0 {
			delta := b.Close - bars[i-1].Close
			up, down := max(delta, 0), max(-delta, 0)
			if i <= 14 {
				gain += up
				loss += down
				if i == 14 {
					gain /= 14
					loss /= 14
				}
			} else {
				gain = (13*gain + up) / 14
				loss = (13*loss + down) / 14
			}
			if i >= 14 {
				rsi := 50.0
				if gain+loss > 0 {
					rsi = 100 * gain / (gain + loss)
				}
				p.RSI = &rsi
			}
		}
		f, s := fast.next(b.Close), slow.next(b.Close)
		if f != nil && s != nil {
			dif := *f - *s
			p.DIF = &dif
			p.DEA = signal.next(dif)
			if p.DEA != nil {
				h := dif - *p.DEA
				if math.Abs(h) <= 1e-12*max(1.0, b.Close) {
					h = 0
				}
				p.Histogram = &h
				if previous := result[i-1].Histogram; previous != nil {
					if *previous <= 0 && h > 0 {
						p.Cross = "up"
					}
					if *previous >= 0 && h < 0 {
						p.Cross = "down"
					}
				}
				switch {
				case h == 0 || math.Abs(*p.RSI-50) < 1e-10:
					p.Bias = "neutral"
				case h > 0 && *p.RSI > 50:
					p.Bias = "bull"
				case h < 0 && *p.RSI < 50:
					p.Bias = "bear"
				default:
					p.Bias = "mixed"
				}
			}
		}
		result = append(result, p)
	}
	return result
}

func dailyIndicatorSeries(bars []Bar, benchmarks map[string][]Bar) []indicatorPoint {
	out := indicatorSeries(bars)
	comparison := map[string]map[int64]float64{}
	for _, name := range []string{"QQQ", "SPY"} {
		if len(benchmarks[name]) == 0 {
			continue
		}
		prices := make(map[int64]float64, len(benchmarks[name]))
		for _, b := range benchmarks[name] {
			prices[b.Time] = b.Close
		}
		comparison[name] = prices
	}
	ema50 := ema{period: 50}
	var sum50, sum200, atr float64
	normalizedATR := make([]float64, len(bars))
	for i, b := range bars {
		p := &out[i]
		p.EMA50 = ema50.next(b.Close)
		sum50 += b.Close
		sum200 += b.Close
		if i >= 50 {
			sum50 -= bars[i-50].Close
		}
		if i >= 200 {
			sum200 -= bars[i-200].Close
		}
		if i >= 49 {
			p.SMA50 = ptr(sum50 / 50)
		}
		if i >= 199 {
			p.SMA200 = ptr(sum200 / 200)
			p.Trend = "mixed"
			if b.Close > *p.EMA20 && *p.EMA20 > *p.SMA50 && *p.SMA50 > *p.SMA200 {
				p.Trend = "bull"
			} else if b.Close < *p.EMA20 && *p.EMA20 < *p.SMA50 && *p.SMA50 < *p.SMA200 {
				p.Trend = "bear"
			}
		}
		tr := b.High - b.Low
		if i > 0 {
			prev := bars[i-1].Close
			tr = max(b.High, prev) - min(b.Low, prev)
		}
		if i < 14 {
			atr += tr / 14
		} else {
			atr = (13*atr + tr) / 14
		}
		if i >= 13 {
			p.ATR14 = ptr(atr)
			normalizedATR[i] = atr / b.Close
			if i >= 73 {
				below, equal := 0, 0
				for _, prior := range normalizedATR[i-60 : i] {
					if prior < normalizedATR[i] {
						below++
					}
					if prior == normalizedATR[i] {
						equal++
					}
				}
				p.ATRPercentile = ptr(100 * (float64(below) + float64(equal)/2) / 60)
			}
		}
		if i >= 20 && b.Volume != nil {
			var volume float64
			n := 0
			for _, prior := range bars[i-20 : i] {
				if prior.Volume != nil {
					volume += *prior.Volume
					n++
				}
			}
			if n == 20 && volume > 0 {
				p.RVOL20 = ptr(*b.Volume * 20 / volume)
			}
		}
		for _, name := range []string{"QQQ", "SPY"} {
			prices := comparison[name]
			today := prices[b.Time]
			if today <= 0 {
				continue
			}
			rs := dailyRelative{Benchmark: name}
			change := func(period int) *float64 {
				if i < period {
					return nil
				}
				base := bars[i-period]
				if prior := prices[base.Time]; prior > 0 && base.Close > 0 {
					return ptr(100 * (b.Close/base.Close - today/prior))
				}
				return nil
			}
			rs.RS5, rs.RS20 = change(5), change(20)
			if rs.RS5 != nil || rs.RS20 != nil {
				p.Relative = append(p.Relative, rs)
			}
		}
	}
	return out
}
