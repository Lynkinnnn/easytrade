package main

type Instrument struct {
	Symbol, Name, Group string
}

var universe = []Instrument{
	{"QQQ", "纳指 100 ETF", "ETF"}, {"SPY", "标普 500 ETF", "ETF"},
	{"NDX", "纳斯达克 100", "指数"}, {"SPX", "标普 500", "指数"},
	{"AAPL", "苹果", "个股"}, {"NVDA", "英伟达", "个股"},
	{"TSLA", "特斯拉", "个股"}, {"ANT", "Anthropic", "个股"},
	{"SPCX", "SpaceX", "个股"}, {"AMD", "超威半导体", "个股"},
	{"META", "Meta Platforms", "个股"}, {"GOOGL", "Alphabet A 类", "个股"},
}

type Bar struct {
	Time                   int64
	Open, High, Low, Close float64
}

func instrument(symbol string) (Instrument, int, bool) {
	for i, s := range universe {
		if s.Symbol == symbol {
			return s, i, true
		}
	}
	return Instrument{}, 0, false
}
