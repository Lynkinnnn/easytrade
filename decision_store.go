package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"slices"
	"sync"
	"time"
)

const decisionSchema = `
CREATE TABLE IF NOT EXISTS decision_bars(symbol TEXT,end INTEGER,o REAL,h REAL,l REAL,c REAL,v REAL,a REAL,PRIMARY KEY(symbol,end));
CREATE TABLE IF NOT EXISTS decision_days(symbol TEXT,day INTEGER,body BLOB NOT NULL,PRIMARY KEY(symbol,day));
CREATE TABLE IF NOT EXISTS decision_signals(symbol TEXT,day INTEGER,zone TEXT,kind TEXT,end INTEGER,body BLOB NOT NULL,PRIMARY KEY(symbol,day,zone,kind));
CREATE TABLE IF NOT EXISTS decision_cache(name TEXT PRIMARY KEY,fetched INTEGER,body BLOB);
CREATE TABLE IF NOT EXISTS decision_breadth(symbol TEXT,asof INTEGER,body BLOB NOT NULL,PRIMARY KEY(symbol,asof));
CREATE TABLE IF NOT EXISTS vix_spot(asof INTEGER PRIMARY KEY,value REAL NOT NULL);
`

type dayDecision struct {
	Day, End          int64
	Price, PriorClose float64
	PlanReady         bool
	Gapped            bool
	BarCount          int
	Zones             []priceZone
	Factors           evidence
	Structure         *structureReading `json:",omitempty"`
}
type decisionReport struct {
	Day      *dayDecision
	Signals  []decisionSignal
	Scores   []scoreRow
	Breadth  *breadth
	VIX      *vixReading
	Macro    macroReading
	Calendar calendarInfo
	Updating bool
	Issue    string
	Checked  int64
}
type decisionService struct {
	db             *sql.DB
	client         *http.Client
	reference      *referenceSource
	mu             sync.RWMutex
	busy           bool
	next           time.Time
	checked        int64
	issues         map[string]string
	pages          map[string]calendarPage
	recent         map[string]map[int64]barObservation
	vixCloses      []vixPoint
	earningsCursor int
}

type barObservation struct {
	bar   decisionBar
	since int64
}

// A vendor can revise the preceding row after it has started its next row.
// Require a second matching observation for newly closed bars.
func (s *decisionService) settled(symbol string, bars []decisionBar, now time.Time) []decisionBar {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.recent == nil {
		s.recent = make(map[string]map[int64]barObservation)
	}
	recent := make(map[int64]barObservation)
	out := bars[:0]
	for _, b := range bars {
		age := now.Unix() - b.End
		if age >= 35*60 {
			out = append(out, b)
			continue
		}
		obs, ok := s.recent[symbol][b.End]
		if !ok || obs.bar != b {
			obs = barObservation{bar: b, since: now.Unix()}
		}
		recent[b.End] = obs
		if age >= 15*60 && now.Unix()-obs.since >= 3*60 {
			out = append(out, b)
		}
	}
	s.recent[symbol] = recent
	return out
}

func newDecisionService(db *sql.DB, ref *referenceSource) *decisionService {
	s := &decisionService{db: db, reference: ref, client: &http.Client{Timeout: 8 * time.Second}, issues: map[string]string{}, pages: map[string]calendarPage{}}
	var history []byte
	if db.QueryRow("SELECT body FROM decision_cache WHERE name='vix:closes'").Scan(&history) == nil {
		_ = json.Unmarshal(history, &s.vixCloses)
	}
	today := dayText(tradingDay(time.Now()))
	rows, e := db.Query("SELECT substr(name,10),body FROM decision_cache WHERE name IN (?, 'calendar:fed') OR ("+earningsWindow+")", "calendar:"+blsCacheKey, advanceDate(today, -95), advanceDate(today, 6))
	if e == nil {
		defer rows.Close()
		for rows.Next() {
			var k string
			var b []byte
			var p calendarPage
			if rows.Scan(&k, &b) == nil && json.Unmarshal(b, &p) == nil {
				if k == blsCacheKey {
					k = "bls"
				}
				s.pages[k] = p
			}
		}
	}
	return s
}
func (s *decisionService) cached(key string, ttl time.Duration, dst any, get func() (any, error)) {
	var ts int64
	var body []byte
	err := s.db.QueryRow("SELECT fetched,body FROM decision_cache WHERE name=?", key).Scan(&ts, &body)
	if err == nil && json.Unmarshal(body, dst) == nil && time.Since(time.Unix(ts, 0)) < ttl {
		return
	}
	v, err := get()
	if err != nil {
		log.Printf("decision %s: %v", key, err)
		return
	}
	body, err = json.Marshal(v)
	if err != nil {
		return
	}
	if err = json.Unmarshal(body, dst); err != nil {
		return
	}
	if _, err = s.db.Exec("INSERT OR REPLACE INTO decision_cache VALUES(?,?,?)", key, time.Now().Unix(), body); err != nil {
		log.Print(err)
	}
}
func (s *decisionService) kick() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy || time.Now().Before(s.next) {
		return
	}
	s.busy = true
	go func() {
		now := time.Now()
		issues, pages := s.cycle(now)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.issues = issues
		s.pages = pages
		s.busy = false
		s.checked = time.Now().Unix()
		wait := 5 * time.Minute
		t := time.Now().In(eastern)
		if t.Hour() < 9 || t.Hour() > 16 || t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
			wait = 30 * time.Minute
		}
		s.next = time.Now().Add(wait)
	}()
}
func (s *decisionService) monitor() {
	for {
		s.kick()
		time.Sleep(time.Minute)
	}
}

func (s *decisionService) readBars(symbol string, cut int64) ([]decisionBar, error) {
	rows, e := s.db.Query("SELECT end,o,h,l,c,v,a FROM decision_bars WHERE symbol=? AND end<=? ORDER BY end", symbol, cut)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []decisionBar
	for rows.Next() {
		var b decisionBar
		if e := rows.Scan(&b.End, &b.Open, &b.High, &b.Low, &b.Close, &b.Volume, &b.Amount); e != nil {
			return nil, e
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
func (s *decisionService) ingest(symbol string, now time.Time) error {
	var last int64
	if err := s.db.QueryRow("SELECT coalesce(max(end),0) FROM decision_bars WHERE symbol=?", symbol).Scan(&last); err != nil {
		return err
	}
	bars, err := fetchDecisionBars(s.client, symbol, now)
	if err != nil {
		return err
	}
	bars = s.settled(symbol, bars, now)
	return transaction(s.db, func(tx *sql.Tx) error {
		st, e := tx.Prepare("INSERT OR IGNORE INTO decision_bars VALUES(?,?,?,?,?,?,?,?)")
		if e != nil {
			return e
		}
		defer st.Close()
		for _, b := range bars {
			if b.End < last-2*86400 {
				continue
			}
			if _, e = st.Exec(symbol, b.End, b.Open, b.High, b.Low, b.Close, b.Volume, b.Amount); e != nil {
				return e
			}
		}
		return nil
	})
}
func (s *decisionService) cycle(now time.Time) (map[string]string, map[string]calendarPage) {
	var wg sync.WaitGroup
	var pages map[string]calendarPage
	var br map[string]breadth
	wg.Add(4)
	go func() { defer wg.Done(); s.refreshVIX(now) }()
	go func() { defer wg.Done(); s.refreshMacro() }()
	go func() { defer wg.Done(); pages = s.calendars(now) }()
	go func() { defer wg.Done(); br = s.breadths(now) }()
	refDone := s.reference.startIfDue(referenceRefresh)
	jobs := make(chan string)
	issues := map[string]string{}
	var mu sync.Mutex
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for symbol := range jobs {
				if err := s.ingest(symbol, now); err != nil {
					mu.Lock()
					issues[symbol] = "15 分钟行情源暂不可用"
					mu.Unlock()
					log.Printf("decision bars %s: %v", symbol, err)
				}
			}
		}()
	}
	for _, sym := range intradaySymbols {
		jobs <- sym
	}
	close(jobs)
	wg.Wait()
	if refDone != nil {
		<-refDone
	}
	for sym, b := range br {
		if b.AsOf > 0 {
			raw, _ := json.Marshal(b)
			if _, e := s.db.Exec("INSERT OR IGNORE INTO decision_breadth VALUES(?,?,?)", sym, b.AsOf, raw); e != nil {
				log.Print(e)
			}
		}
	}
	cut := now.AddDate(0, 0, -90).Unix()
	if err := pruneGuests(s.db, now); err != nil {
		log.Printf("prune guest subscriptions: %v", err)
	}
	for _, q := range []string{"DELETE FROM decision_bars WHERE end<?", "DELETE FROM decision_days WHERE day<?", "DELETE FROM decision_signals WHERE day<?", "DELETE FROM decision_breadth WHERE asof<?", "DELETE FROM vix_spot WHERE asof<?", "DELETE FROM decision_cache WHERE name LIKE 'calendar:earn:%' AND fetched<?", "DELETE FROM macro_spot WHERE asof<?", "DELETE FROM macro_baselines WHERE day<?"} {
		if _, err := s.db.Exec(q, cut); err != nil {
			log.Print(err)
		}
	}
	all := map[string][]decisionBar{}
	studies := map[string]map[int64]barFactors{}
	for _, sym := range intradaySymbols {
		a, err := s.readBars(sym, now.Unix())
		if err != nil {
			issues[sym] = "分钟行情缓存读取失败"
			continue
		}
		all[sym] = a
		studies[sym] = barStudies(a)
	}
	for _, inst := range universe {
		var raw []byte
		var ref referenceRow
		if e := s.db.QueryRow("SELECT body FROM reference_prices WHERE symbol=?", inst.Symbol).Scan(&raw); e == nil {
			_ = json.Unmarshal(raw, &ref)
		}
		daily := dailyIndicatorSeries(ref.Bars, nil)
		for _, d := range sortedDays(all[inst.Symbol]) {
			bars := barsFor(all[inst.Symbol], d)
			if err := s.recordDay(inst.Symbol, d, bars, ref, daily, studies, pages, time.Now()); err != nil {
				issues[inst.Symbol] = "判断记录保存失败"
				log.Print(err)
				break
			}
		}
	}
	return issues, pages
}

func (s *decisionService) breadthAt(sym string, cut int64) *breadth {
	if sym == "NDX" {
		sym = "QQQ"
	}
	if sym == "SPX" {
		sym = "SPY"
	}
	if sym != "SPY" && sym != "QQQ" {
		return nil
	}
	var raw []byte
	var b breadth
	if s.db.QueryRow("SELECT body FROM decision_breadth WHERE symbol=? AND asof<=? ORDER BY asof DESC LIMIT 1", sym, cut).Scan(&raw) != nil || json.Unmarshal(raw, &b) != nil {
		return nil
	}
	return &b
}

func (s *decisionService) recordDay(sym string, d int64, bars []decisionBar, ref referenceRow, daily []indicatorPoint, studies map[string]map[int64]barFactors, pages map[string]calendarPage, now time.Time) error {
	var stored dayDecision
	var raw []byte
	err := s.db.QueryRow("SELECT body FROM decision_days WHERE symbol=? AND day=?", sym, d).Scan(&raw)
	if err == nil {
		if err = json.Unmarshal(raw, &stored); err != nil {
			return err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	last := bars[len(bars)-1]
	prior := 0.0
	before := ref.Bars
	i, _ := slices.BinarySearchFunc(before, d, func(b Bar, t int64) int { return int(b.Time - t) })
	before = before[:i]
	if len(before) > 0 {
		prior = before[len(before)-1].Close
	}
	if stored.PlanReady && stored.PriorClose > 0 {
		prior = stored.PriorClose
	}
	if stored.Structure != nil && stored.PlanReady && stored.End == last.End && stored.BarCount == len(bars) && d < tradingDay(now) {
		return nil
	}
	var seed indicatorPoint
	if i > 0 && len(daily) >= i {
		seed = daily[i-1]
	}
	structure := sessionStructure(d, bars, before, seed)
	r := dayDecision{Day: d, End: last.End, Price: last.Close, PriorClose: prior, BarCount: len(bars), Gapped: len(bars)*15 != closeSlot(last.End), Zones: stored.Zones, PlanReady: stored.PlanReady, Factors: pointEvidence(sym, last.End, studies)}
	r.Structure = &structure[len(structure)-1]
	if !r.PlanReady && len(before) > 0 && !zoneDataExpired(before[len(before)-1].Time, d) && (len(before) >= zoneLookback || len(analystZones.forDay(sym, d)) > 0) {
		r.Zones = zonesFor(sym, before, d)
		r.PlanReady = true
	}
	if !r.PlanReady && stored.Structure != nil && stored.End == last.End {
		return nil
	}
	signals := zoneSignals(sym, bars, r.Zones, prior)
	calendar := calendarFor(pages, sym, dayText(d), 0)
	expiry := onOptionsExpiry(time.Unix(d, 0).UTC())
	// Resolve contextual observations before entering SQLite's single-connection transaction.
	for i := range signals {
		a := &signals[i]
		a.Events = calendar.Events
		a.EventClass = eventClass(calendar)
		a.VIX = s.vixAt(a.End)
		a.Factors = pointEvidence(sym, a.End, studies)
		slot := int((a.End - bars[0].End) / quarter)
		a.Structure = &structure[slot]
		a.TermRatio, _ = s.termRatioAt(a.End, 45*60)
		a.OpEx = &expiry
		a.Sample = "历史回算"
		age := now.Unix() - a.End
		if age >= 0 && age <= 30*60 && a.End >= stored.End && a.End == last.End {
			a.Sample = "运行记录"
			a.ObservedAt = now.Unix()
		}
		if b := s.breadthAt(sym, a.End); b != nil && dayOf(b.AsOf) == d && a.End-b.AsOf <= 20*60 {
			a.Breadth = b
		}
	}
	return transaction(s.db, func(tx *sql.Tx) error {
		for _, a := range signals {
			body, err := json.Marshal(a)
			if err != nil {
				return err
			}
			res, err := tx.Exec("INSERT OR IGNORE INTO decision_signals VALUES(?,?,?,?,?,?)", sym, d, zoneKey(a.Zone), a.Kind, a.End, body)
			if err != nil {
				return err
			}
			added, err := res.RowsAffected()
			if err != nil {
				return err
			}
			if added != 0 && a.Sample == "运行记录" {
				frozen, err := json.Marshal(savedZone{priceZone: a.Zone, Decision: &a})
				if err != nil {
					return err
				}
				_, err = tx.Exec(`INSERT INTO zone_alerts(user_id,symbol,day,zone_key,kind,body,price,asof)
				SELECT user_id,symbol,?,?,?,?,?,? FROM level_subs WHERE symbol=? AND since<=?
				ON CONFLICT(user_id,symbol,day,zone_key,kind) DO NOTHING`, d, zoneKey(a.Zone), a.Kind, string(frozen), a.Price, a.End, sym, a.End-quarter)
				if err != nil {
					return err
				}
			}
		}
		body, e := json.Marshal(r)
		if e != nil {
			return e
		}
		_, e = tx.Exec("INSERT OR REPLACE INTO decision_days VALUES(?,?,?)", sym, d, body)
		return e
	})
}

func reportCut(day int64, now time.Time) int64 {
	if day == 0 {
		return now.Unix()
	}
	d := time.Unix(day, 0).UTC()
	open := time.Date(d.Year(), d.Month(), d.Day(), 9, 30, 0, 0, eastern)
	return min(now.Unix(), open.Add(time.Duration(sessionMinutes(open.Unix()))*time.Minute).Unix())
}

func (s *decisionService) report(sym string, day int64, sample, segment string, now time.Time) (decisionReport, error) {
	s.kick()
	cut := reportCut(day, now)
	today := dayText(tradingDay(now))
	days := 6
	s.mu.RLock()
	r := decisionReport{Updating: s.busy, Checked: s.checked, Issue: s.issues[sym], Signals: []decisionSignal{}}
	pages := s.pages
	s.mu.RUnlock()
	var body []byte
	var err error
	if day > 0 {
		today = dayText(day)
		days = 0
		err = s.db.QueryRow("SELECT body FROM decision_days WHERE symbol=? AND day=?", sym, day).Scan(&body)
	} else {
		err = s.db.QueryRow("SELECT body FROM decision_days WHERE symbol=? ORDER BY day DESC LIMIT 1", sym).Scan(&body)
	}
	if err == nil {
		r.Day = &dayDecision{}
		if err = json.Unmarshal(body, r.Day); err != nil {
			return r, err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return r, err
	}
	r.Calendar = calendarFor(pages, sym, today, days)
	r.VIX = s.vixAt(cut)
	r.Macro = s.macroAt(sym, cut)
	r.Breadth = s.breadthAt(sym, cut)
	if r.Breadth != nil && day > 0 && dayOf(r.Breadth.AsOf) != day {
		r.Breadth = nil
	}
	rows, e := s.db.Query("SELECT body FROM decision_signals WHERE symbol=? AND end<=? ORDER BY end,kind", sym, cut)
	if e != nil {
		return r, e
	}
	var all []decisionSignal
	historicalCalendar := map[int64]calendarInfo{}
	for rows.Next() {
		var b []byte
		var a decisionSignal
		if err = rows.Scan(&b); err != nil {
			break
		}
		if err = json.Unmarshal(b, &a); err != nil {
			break
		}
		if a.Sample == "历史回算" && a.EventClass == "排期不全" {
			info, ok := historicalCalendar[a.Day]
			if !ok {
				info = calendarFor(pages, sym, dayText(a.Day), 0)
				historicalCalendar[a.Day] = info
			}
			a.Events = info.Events
			a.EventClass = eventClass(info)
		}
		all = append(all, a)
		if r.Day != nil && a.Day == r.Day.Day {
			r.Signals = append(r.Signals, a)
		}
	}
	if err == sql.ErrNoRows {
		err = nil
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return r, err
	}
	slices.Reverse(r.Signals)
	bars, e := s.readBars(sym, cut)
	if e != nil {
		return r, e
	}
	r.Scores = scoreSignals(all, bars, cut, sample, segment)
	return r, nil
}
