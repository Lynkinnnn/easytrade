package main

import (
	"database/sql"
	"errors"
	"math"
	"time"
)

// Synthetic price paths for exercising alert transitions in tests.
var fixtureBase = map[string]float64{
	"QQQ":   505,
	"SPY":   596,
	"NDX":   20350,
	"SPX":   5925,
	"AAPL":  228,
	"NVDA":  138,
	"TSLA":  319,
	"ANT":   102,
	"SPCX":  149,
	"AMD":   174,
	"META":  528,
	"GOOGL": 184,
}

const barCount = 78

var openTime = time.Date(2026, 11, 30, 14, 30, 0, 0, time.UTC).Unix()

type Quote struct {
	Instrument
	Price, Change float64
}
type Zone struct {
	ID                      int64
	Symbol, Side            string
	Low, High               float64
	Source, URL, Phase      string
	Enter, Confirm, Invalid bool
}
type Event struct {
	ID, ZoneID       int64
	Symbol, Kind     string
	Time             int64
	Price, Low, High float64
	Side, Source     string
}
type Rule struct {
	Phase        string
	Above, Below int
}

func money(x float64) float64 { return math.Round(x*100) / 100 }
func demoClose(s Instrument, i, k int) float64 {
	if k < 0 {
		return fixtureBase[s.Symbol]
	}
	// A drift with a pullback, recovery and later breakdown, repeated across symbols with different amplitudes.
	t := float64(k)
	phase := float64(i) * 0.38
	p := 0.0045*math.Sin(t*.35+phase) + 0.0022*math.Sin(t*1.82+phase) + .00007*t
	if k >= 26 && k < 42 {
		p -= .012 * math.Sin(math.Pi*(t-26)/16)
	}
	if k >= 50 && k < 70 {
		p += .012 * math.Sin(math.Pi*(t-50)/20)
	}
	return money(fixtureBase[s.Symbol] * (1 + p))
}
func barAt(s Instrument, i, k int) Bar {
	o, c := demoClose(s, i, k-1), demoClose(s, i, k)
	wick := fixtureBase[s.Symbol] * (.00055 + .00035*math.Abs(math.Sin(float64(k+i)*1.31)))
	return Bar{Time: openTime + int64(k)*300, Open: o, High: money(math.Max(o, c) + wick), Low: money(math.Min(o, c) - wick*.9), Close: c}
}
func eventTime(k int) int64 { return openTime + int64(k+1)*300 }

// A touch needs an overlapping bar. A gap beyond a zone does not count as a test.
func advance(r Rule, z Zone, b Bar) (Rule, []string) {
	var events []string
	if r.Phase == "invalid" {
		return r, events
	}
	if r.Phase == "" || r.Phase == "watch" {
		r.Phase = "watch"
		if b.Low > z.High || b.High < z.Low {
			return r, events
		}
		r.Phase = "entered"
		events = append(events, "enter")
	}
	if b.Close > z.High {
		r.Above++
	} else {
		r.Above = 0
	}
	if b.Close < z.Low {
		r.Below++
	} else {
		r.Below = 0
	}
	good, bad := r.Above, r.Below
	if z.Side == "resistance" {
		good, bad = bad, good
	}
	if bad >= 2 {
		r.Phase = "invalid"
		events = append(events, "invalid")
	} else if good >= 2 && r.Phase == "entered" {
		r.Phase = "confirmed"
		events = append(events, "confirm")
	}
	return r, events
}

const replaySchema = `
CREATE TABLE IF NOT EXISTS runs(id INTEGER PRIMARY KEY,cursor INTEGER NOT NULL DEFAULT -1,playing INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS zones(id INTEGER PRIMARY KEY,symbol TEXT NOT NULL,side TEXT NOT NULL,low REAL NOT NULL,high REAL NOT NULL,source TEXT NOT NULL,url TEXT NOT NULL,created_run INTEGER,created_cursor INTEGER);
CREATE TABLE IF NOT EXISTS rules(run INTEGER NOT NULL,zone INTEGER NOT NULL,phase TEXT NOT NULL,above INTEGER NOT NULL,below INTEGER NOT NULL,PRIMARY KEY(run,zone));
CREATE TABLE IF NOT EXISTS subs(user_id INTEGER NOT NULL,zone INTEGER NOT NULL,enter INTEGER NOT NULL,confirm INTEGER NOT NULL,invalid INTEGER NOT NULL,PRIMARY KEY(user_id,zone));
CREATE TABLE IF NOT EXISTS events(id INTEGER PRIMARY KEY,run INTEGER NOT NULL,zone INTEGER NOT NULL,kind TEXT NOT NULL,ts INTEGER NOT NULL,price REAL NOT NULL,UNIQUE(run,zone,kind));
CREATE TABLE IF NOT EXISTS deliveries(user_id INTEGER NOT NULL,event INTEGER NOT NULL,PRIMARY KEY(user_id,event));
`

func openReplayFixture(path string) (*sql.DB, error) {
	db, err := openDB(path)
	if err != nil {
		return nil, err
	}
	if _, err = db.Exec(replaySchema); err != nil {
		db.Close()
		return nil, err
	}
	err = transaction(db, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRow("SELECT count(*) FROM runs").Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return nil
		}
		for _, s := range universe {
			if _, ok := fixtureBase[s.Symbol]; !ok {
				continue
			}
			for _, side := range []string{"support", "resistance"} {
				offset := -.004
				if side == "resistance" {
					offset = .006
				}
				if _, err := tx.Exec("INSERT INTO zones(symbol,side,low,high,source,url) VALUES(?,?,?,?,?,?)", s.Symbol, side, money(fixtureBase[s.Symbol]*(1+offset-.0008)), money(fixtureBase[s.Symbol]*(1+offset+.0008)), "演示盘前观察", ""); err != nil {
					return err
				}
			}
		}
		return newRun(tx, 18)
	})
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}
func current(tx *sql.Tx) (run int64, cursor int, playing bool, err error) {
	err = tx.QueryRow("SELECT id,cursor,playing FROM runs ORDER BY id DESC LIMIT 1").Scan(&run, &cursor, &playing)
	return
}
func newRun(tx *sql.Tx, warm int) error {
	if _, err := tx.Exec("INSERT INTO runs DEFAULT VALUES"); err != nil {
		return err
	}
	for k := 0; k < warm; k++ {
		if err := step(tx); err != nil {
			return err
		}
	}
	return nil
}
func step(tx *sql.Tx) error {
	run, k, _, err := current(tx)
	if err != nil {
		return err
	}
	if k >= barCount-1 {
		return nil
	}
	k++
	rows, err := tx.Query(`SELECT z.id,z.symbol,z.side,z.low,z.high,coalesce(r.phase,'watch'),coalesce(r.above,0),coalesce(r.below,0)
	FROM zones z LEFT JOIN rules r ON r.zone=z.id AND r.run=? WHERE z.created_run IS NULL OR z.created_cursor<? ORDER BY z.id`, run, k)
	if err != nil {
		return err
	}
	type input struct {
		z Zone
		r Rule
	}
	var inputs []input
	for rows.Next() {
		var x input
		if err := rows.Scan(&x.z.ID, &x.z.Symbol, &x.z.Side, &x.z.Low, &x.z.High, &x.r.Phase, &x.r.Above, &x.r.Below); err != nil {
			rows.Close()
			return err
		}
		inputs = append(inputs, x)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, x := range inputs {
		s, i, ok := instrument(x.z.Symbol)
		if !ok {
			return errors.New("unknown symbol in database")
		}
		bar := barAt(s, i, k)
		next, kinds := advance(x.r, x.z, bar)
		if next == x.r {
			continue
		}
		if _, err = tx.Exec("INSERT OR REPLACE INTO rules VALUES(?,?,?,?,?)", run, x.z.ID, next.Phase, next.Above, next.Below); err != nil {
			return err
		}
		for _, kind := range kinds {
			res, err := tx.Exec("INSERT INTO events(run,zone,kind,ts,price) VALUES(?,?,?,?,?)", run, x.z.ID, kind, eventTime(k), bar.Close)
			if err != nil {
				return err
			}
			id, err := res.LastInsertId()
			if err != nil {
				return err
			}
			_, err = tx.Exec(`INSERT INTO deliveries SELECT user_id,? FROM subs WHERE zone=? AND CASE ? WHEN 'enter' THEN enter WHEN 'confirm' THEN confirm WHEN 'invalid' THEN invalid END=1`, id, x.z.ID, kind)
			if err != nil {
				return err
			}
		}
	}
	_, err = tx.Exec("UPDATE runs SET cursor=?,playing=CASE WHEN ? THEN 0 ELSE playing END WHERE id=?", k, k == barCount-1, run)
	return err
}

type Snapshot struct {
	Symbol          string
	User            User
	Run             int64
	Cursor          int
	Playing         bool
	AsOf            int64
	Quotes          []Quote
	Bars            []Bar
	Zones           []Zone
	History, Alerts []Event
}

func readEvents(tx *sql.Tx, run, user int64, symbol string) ([]Event, error) {
	q := `SELECT e.id,z.id,z.symbol,e.kind,e.ts,e.price,z.low,z.high,z.side,z.source FROM events e JOIN zones z ON e.zone=z.id WHERE e.run=?`
	args := []any{run}
	if user != 0 {
		q += " AND EXISTS(SELECT 1 FROM deliveries d WHERE d.event=e.id AND d.user_id=?)"
		args = append(args, user)
	}
	if symbol != "" {
		q += " AND z.symbol=?"
		args = append(args, symbol)
	}
	rows, err := tx.Query(q+" ORDER BY e.ts DESC,e.id DESC", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Event{}
	for rows.Next() {
		var e Event
		if err = rows.Scan(&e.ID, &e.ZoneID, &e.Symbol, &e.Kind, &e.Time, &e.Price, &e.Low, &e.High, &e.Side, &e.Source); err != nil {
			return nil, err
		}
		result = append(result, e)
	}
	return result, rows.Err()
}
func snapshot(tx *sql.Tx, u User, sym string) (s Snapshot, err error) {
	s.User = u
	s.Symbol = sym
	s.Zones = []Zone{}
	s.Run, s.Cursor, s.Playing, err = current(tx)
	if err != nil {
		return
	}
	s.AsOf = eventTime(s.Cursor)
	for i, inst := range universe {
		if _, ok := fixtureBase[inst.Symbol]; !ok {
			continue
		}
		p := demoClose(inst, i, s.Cursor)
		s.Quotes = append(s.Quotes, Quote{inst, p, (p/fixtureBase[inst.Symbol] - 1) * 100})
		if inst.Symbol == sym {
			for k := 0; k <= s.Cursor; k++ {
				s.Bars = append(s.Bars, barAt(inst, i, k))
			}
		}
	}
	rows, err := tx.Query(`SELECT z.id,z.symbol,z.side,z.low,z.high,z.source,z.url,coalesce(r.phase,'watch'),coalesce(t.enter,0),coalesce(t.confirm,0),coalesce(t.invalid,0)
	FROM zones z LEFT JOIN rules r ON r.zone=z.id AND r.run=? LEFT JOIN subs t ON t.zone=z.id AND t.user_id=? WHERE z.symbol=? AND (z.created_cursor IS NULL OR z.created_cursor<=?) ORDER BY z.id DESC`, s.Run, u.ID, sym, s.Cursor)
	if err != nil {
		return
	}
	for rows.Next() {
		var z Zone
		if err = rows.Scan(&z.ID, &z.Symbol, &z.Side, &z.Low, &z.High, &z.Source, &z.URL, &z.Phase, &z.Enter, &z.Confirm, &z.Invalid); err != nil {
			rows.Close()
			return
		}
		s.Zones = append(s.Zones, z)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return
	}
	if s.History, err = readEvents(tx, s.Run, 0, sym); err != nil {
		return
	}
	s.Alerts, err = readEvents(tx, s.Run, u.ID, "")
	return
}
