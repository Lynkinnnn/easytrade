package main

import (
	"database/sql"
	"log"
	"net/url"
	"sync"
	"time"
)

const macroSchema = `
CREATE TABLE IF NOT EXISTS macro_spot(symbol TEXT,asof INTEGER,value REAL NOT NULL,PRIMARY KEY(symbol,asof));
CREATE TABLE IF NOT EXISTS macro_baselines(symbol TEXT,day INTEGER,value REAL NOT NULL,PRIMARY KEY(symbol,day));
`

var macroSymbols = []struct{ name, kind string }{
	{"^TNX", "INDEX"}, {"^VIX3M", "INDEX"}, {"^VXN", "INDEX"},
	{"IWM", "ETF"}, {"HYG", "ETF"}, {"SPY", "ETF"}, {"BTC-USD", "CRYPTOCURRENCY"},
}

type macroQuote struct {
	Symbol              string
	AsOf                int64
	Value               float64
	Change, RelativeSPY *float64
}

type macroReading struct {
	Quotes    []macroQuote
	TermRatio *float64
	TermAsOf  int64
}

func (s *decisionService) refreshMacro() {
	var wg sync.WaitGroup
	jobs := make(chan int)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				p := macroSymbols[i]
				if err := s.fetchMacro(p.name, p.kind); err != nil {
					log.Printf("macro %s: %v", p.name, err)
				}
			}
		}()
	}
	for i := range macroSymbols {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
}

func (s *decisionService) fetchMacro(symbol, kind string) error {
	address := "https://query1.finance.yahoo.com/v8/finance/chart/" + url.PathEscape(symbol) + "?interval=5m&range=5d"
	raw, err := publicData(s.client, address, 1<<20)
	if err != nil {
		return err
	}
	points, prior, err := parseYahooSpot(raw, symbol, kind, time.Now().Unix())
	if err != nil {
		return err
	}
	last := points[len(points)-1]
	return transaction(s.db, func(tx *sql.Tx) error {
		var existing int64
		if err := tx.QueryRow("SELECT coalesce(max(asof),0) FROM macro_spot WHERE symbol=?", symbol).Scan(&existing); err != nil {
			return err
		}
		stmt, err := tx.Prepare("INSERT INTO macro_spot VALUES(?,?,?) ON CONFLICT(symbol,asof) DO UPDATE SET value=excluded.value WHERE value<>excluded.value")
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, p := range points {
			if p.Time < existing-3600 {
				continue
			}
			if _, err = stmt.Exec(symbol, p.Time, p.Value); err != nil {
				return err
			}
		}
		if symbol != "BTC-USD" && validVIX(prior) {
			_, err = tx.Exec("INSERT OR IGNORE INTO macro_baselines VALUES(?,?,?)", symbol, dayOf(last.Time), prior)
		}
		return err
	})
}

func (s *decisionService) macroQuoteAt(symbol string, cut, window int64) macroQuote {
	q := macroQuote{Symbol: symbol}
	_ = s.db.QueryRow("SELECT asof,value FROM macro_spot WHERE symbol=? AND asof BETWEEN ? AND ? ORDER BY asof DESC LIMIT 1", symbol, cut-window, cut).Scan(&q.AsOf, &q.Value)
	return q
}

func alignedMacro(a, b, window int64) bool {
	return a > 0 && b > 0 && dayOf(a) == dayOf(b) && max(a, b)-min(a, b) <= window
}

func (s *decisionService) termRatioAt(cut int64, window int64) (*float64, int64) {
	q := s.macroQuoteAt("^VIX3M", cut, window)
	var spot vixPoint
	_ = s.db.QueryRow("SELECT asof,value FROM vix_spot WHERE asof BETWEEN ? AND ? ORDER BY asof DESC LIMIT 1", cut-window, cut).Scan(&spot.Time, &spot.Value)
	if alignedMacro(q.AsOf, spot.Time, 15*60) && q.Value > 0 && spot.Value > 0 {
		return ptr(spot.Value / q.Value), min(q.AsOf, spot.Time)
	}
	return nil, 0
}

func (s *decisionService) macroAt(symbol string, cut int64) macroReading {
	r := macroReading{Quotes: []macroQuote{}}
	r.TermRatio, r.TermAsOf = s.termRatioAt(cut, 7*86400)
	window := int64(7 * 86400)
	change := func(q macroQuote) *float64 {
		var previous float64
		if q.Value <= 0 || s.db.QueryRow("SELECT value FROM macro_baselines WHERE symbol=? AND day=?", q.Symbol, dayOf(q.AsOf)).Scan(&previous) != nil || previous <= 0 {
			return nil
		}
		if q.Symbol == "^TNX" {
			return ptr((q.Value - previous) * 100)
		}
		return ptr(100 * (q.Value/previous - 1))
	}
	spy := s.macroQuoteAt("SPY", cut, window)
	spyChange := change(spy)
	for _, sym := range []string{"^TNX", "^VIX3M", "^VXN", "IWM", "HYG", "BTC-USD"} {
		if sym == "BTC-USD" && symbol != "MSTR" {
			continue
		}
		q := s.macroQuoteAt(sym, cut, window)
		if q.AsOf == 0 {
			continue
		}
		if sym == "BTC-USD" {
			prior := s.macroQuoteAt(sym, q.AsOf-86400, 20*60)
			if prior.Value > 0 {
				q.Change = ptr(100 * (q.Value/prior.Value - 1))
			}
		} else {
			q.Change = change(q)
			if (sym == "IWM" || sym == "HYG") && spyChange != nil && q.Change != nil && alignedMacro(q.AsOf, spy.AsOf, 15*60) {
				q.RelativeSPY = ptr(*q.Change - *spyChange)
			}
		}
		r.Quotes = append(r.Quotes, q)
	}
	return r
}
