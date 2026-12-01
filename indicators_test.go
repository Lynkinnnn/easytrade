package main

import (
	"math"
	"reflect"
	"testing"
)

func TestIndicatorsWarmupAndWilderReversal(t *testing.T) {
	var bars []Bar
	for i := 0; i < 40; i++ {
		bars = append(bars, Bar{Time: int64(i + 1), Close: float64(100 + i)})
	}
	pre := indicatorSeries(bars)
	if pre[13].RSI != nil || *pre[14].RSI != 100 || pre[18].EMA20 != nil || *pre[19].EMA20 != 109.5 || pre[24].DIF != nil || *pre[25].DIF != 7 || pre[32].DEA != nil || *pre[33].DEA != 7 || *pre[33].Histogram != 0 || pre[33].Cross != "" {
		t.Fatal("incorrect indicator warm-up or EMA seed")
	}
	bars = append(bars, Bar{Time: 41, Close: 119})
	points := indicatorSeries(bars)
	last := points[40]
	if !reflect.DeepEqual(pre, points[:40]) || last.Bias != "bear" || last.Cross != "down" || math.Abs(*last.RSI-100*13.0/33) > 1e-9 {
		t.Fatal("reversal calculation or earlier snapshot changed", last)
	}
	bars = append(bars, Bar{Time: 42, Close: 190})
	up := indicatorSeries(bars)[41]
	if up.Cross != "up" || up.Bias != "bull" {
		t.Fatal("missing bullish crossover", up)
	}
	for i := range bars {
		bars[i].Close = 113
	}
	flat := indicatorSeries(bars)[41]
	if *flat.RSI != 50 || *flat.EMA20 != 113 || *flat.Histogram != 0 || flat.Cross != "" || flat.Bias != "neutral" {
		t.Fatal("flat price gave directional signal", flat)
	}
}
