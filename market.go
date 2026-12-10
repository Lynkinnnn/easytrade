package main

type Instrument struct {
	Symbol, Name, Group, Exchange string
	Theme                         string `json:",omitempty"`
	quoteCode, peerETF            string
}

// Exchange identifies the external chart venue. quoteCode is the listing-specific
// Tencent identifier, which is also checked against the provider response.
var universe = []Instrument{
	{"QQQ", "纳指 100 ETF", "ETF", "NASDAQ", "", "usQQQ.OQ", ""},
	{"SPY", "标普 500 ETF", "ETF", "AMEX", "", "usSPY.AM", ""},
	{"NDX", "纳斯达克 100", "指数", "NASDAQ", "", "us.NDX", ""},
	{"SPX", "标普 500", "指数", "SP", "", "us.INX", ""},
	{"AAPL", "苹果", "个股", "NASDAQ", "", "usAAPL.OQ", "XLK"},
	{"NVDA", "英伟达", "个股", "NASDAQ", "", "usNVDA.OQ", "SMH"},
	{"TSLA", "特斯拉", "个股", "NASDAQ", "", "usTSLA.OQ", "XLY"},
	{"ANT", "Anthropic", "个股", "NASDAQ", "", "usANT.OQ", "XLK"},
	{"SPCX", "SpaceX", "个股", "NASDAQ", "", "usSPCX.OQ", "XLI"},
	{"AMD", "超威半导体", "个股", "NASDAQ", "", "usAMD.OQ", "SMH"},
	{"META", "Meta Platforms", "个股", "NASDAQ", "", "usMETA.OQ", "XLC"},
	{"GOOGL", "Alphabet A 类", "个股", "NASDAQ", "", "usGOOGL.OQ", "XLC"},
	{"OKLO", "Oklo", "个股", "NYSE", "先进核能", "usOKLO.N", "NLR"},
	{"MSTR", "Strategy", "个股", "NASDAQ", "比特币储备", "usMSTR.OQ", "IBIT"},
	{"UUUU", "Energy Fuels", "个股", "AMEX", "铀矿与稀土", "usUUUU.AM", "URA"},
	{"RKLB", "Rocket Lab", "个股", "NASDAQ", "商业航天", "usRKLB.OQ", "XLI"},
	{"IONQ", "IonQ", "个股", "NYSE", "量子计算", "usIONQ.N", "XLK"},
}

type Bar struct {
	Time                   int64
	Open, High, Low, Close float64
	Volume                 *float64 `json:",omitempty"`
}

func instrument(symbol string) (Instrument, int, bool) {
	for i, s := range universe {
		if s.Symbol == symbol {
			return s, i, true
		}
	}
	return Instrument{}, 0, false
}
