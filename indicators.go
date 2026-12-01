package main

import "math"

type indicatorPoint struct {
	Day                             int64
	EMA20, DIF, DEA, Histogram, RSI *float64
	Cross                           string `json:",omitempty"`
	Bias                            string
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
