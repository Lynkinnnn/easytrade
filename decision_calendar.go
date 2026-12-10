package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

const blsURL = "https://www.bls.gov/schedule/news_release/bls.ics"
const fedURL = "https://www.federalreserve.gov/monetarypolicy/fomccalendars.htm"
const earningsURL = "https://api.nasdaq.com/api/calendar/earnings?date="

// Older installations saved only these eight stocks when caching an earnings
// date. A missing symbol on one of those pages is meaningful only for them.
var legacyEarningsStocks = []string{"AAPL", "NVDA", "TSLA", "ANT", "SPCX", "AMD", "META", "GOOGL"}

const allEarningsPrefix = "earn:all:"
const blsCacheKey = "bls-ppi"
const earningsWindow = "name LIKE 'calendar:earn:%' AND substr(name,-10) BETWEEN ? AND ?"

type marketEvent struct{ Date, TimeET, Name, Symbol, Source, URL string }
type calendarPage struct {
	From, Through string
	Events        []marketEvent
}
type calendarInfo struct {
	Events  []marketEvent
	Missing []string
}

func dayText(day int64) string { return time.Unix(day, 0).UTC().Format(time.DateOnly) }
func advanceDate(s string, days int) string {
	t, _ := time.Parse(time.DateOnly, s)
	return t.AddDate(0, 0, days).Format(time.DateOnly)
}

// Dated fallback from the published BLS release schedule. Keep the coverage
// interval explicit when access to the live calendar is unavailable.
func blsPublishedDates() calendarPage {
	p := calendarPage{From: "2026-10-01", Through: "2027-01-31"}
	for _, s := range []string{
		"2026-10-02 非农就业", "2026-10-14 CPI", "2026-10-15 PPI",
		"2026-11-06 非农就业", "2026-11-10 CPI", "2026-11-13 PPI",
		"2026-12-04 非农就业", "2026-12-10 CPI", "2026-12-15 PPI",
		"2027-01-08 非农就业", "2027-01-13 CPI", "2027-01-14 PPI",
	} {
		d, n, _ := strings.Cut(s, " ")
		p.Events = append(p.Events, marketEvent{d, "08:30", n, "", "BLS 月度排期", "https://www.bls.gov/schedule/" + d[:4] + "/" + d[5:7] + "_sched_list.htm"})
	}
	return p
}
func parseBLS(raw []byte) (calendarPage, error) {
	p := calendarPage{}
	txt := strings.ReplaceAll(string(raw), "\r\n", "\n")
	txt = strings.ReplaceAll(strings.ReplaceAll(txt, "\n ", ""), "\n\t", "")
	for _, block := range strings.Split(txt, "BEGIN:VEVENT")[1:] {
		block, _, _ = strings.Cut(block, "END:VEVENT")
		var name, dt string
		for _, l := range strings.Split(block, "\n") {
			key, val, ok := strings.Cut(strings.TrimSpace(l), ":")
			if !ok {
				continue
			}
			if key == "SUMMARY" {
				name = val
			}
			if key == "DTSTART" || strings.HasPrefix(key, "DTSTART;") {
				dt = val
			}
		}
		layout := "20060102T150405"
		loc := eastern
		if strings.HasSuffix(dt, "Z") {
			dt = strings.TrimSuffix(dt, "Z")
			loc = time.UTC
		}
		t, err := time.ParseInLocation(layout, dt, loc)
		if err != nil {
			continue
		}
		t = t.In(eastern)
		d := t.Format(time.DateOnly)
		if p.From == "" || d < p.From {
			p.From = d
		}
		p.Through = max(p.Through, d)
		title := ""
		if name == "Consumer Price Index" || strings.HasPrefix(name, "Consumer Price Index for ") {
			title = "CPI"
		}
		if name == "Employment Situation" || strings.HasPrefix(name, "Employment Situation for ") {
			title = "非农就业"
		}
		if name == "Producer Price Index" || strings.HasPrefix(name, "Producer Price Index for ") {
			title = "PPI"
		}
		if title != "" {
			p.Events = append(p.Events, marketEvent{d, t.Format("15:04"), title, "", "BLS", blsURL})
		}
	}
	if len(p.Events) == 0 {
		return p, errors.New("BLS calendar has no verified releases")
	}
	return p, nil
}

var fedYear = regexp.MustCompile(`([0-9]{4}) FOMC Meetings`)
var fedDate = regexp.MustCompile(`(?s)fomc-meeting__month[^>]*>\s*<strong>([^<]+)</strong>.*?fomc-meeting__date[^>]*>([^<]+)<`)

func parseFed(raw []byte) (calendarPage, error) {
	p := calendarPage{}
	txt := string(raw)
	years := fedYear.FindAllStringSubmatchIndex(txt, -1)
	for i, y := range years {
		year := txt[y[2]:y[3]]
		end := len(txt)
		if i+1 < len(years) {
			end = years[i+1][0]
		}
		var events []marketEvent
		for _, m := range fedDate.FindAllStringSubmatch(txt[y[1]:end], -1) {
			months := strings.Split(m[1], "/")
			month := strings.TrimSpace(months[len(months)-1])
			days := strings.FieldsFunc(m[2], func(r rune) bool { return r < '0' || r > '9' })
			if len(days) == 0 {
				continue
			}
			var t time.Time
			var err error
			for _, layout := range []string{"2006 January 2", "2006 Jan 2"} {
				t, err = time.Parse(layout, year+" "+month+" "+days[len(days)-1])
				if err == nil {
					break
				}
			}
			if err == nil {
				events = append(events, marketEvent{t.Format(time.DateOnly), "时间待公告", "FOMC 决议日", "", "美联储", fedURL})
			}
		}
		if len(events) >= 8 {
			from, to := year+"-01-01", year+"-12-31"
			if p.From == "" || from < p.From {
				p.From = from
			}
			p.Through = max(p.Through, to)
			p.Events = append(p.Events, events...)
		}
	}
	if len(p.Events) == 0 {
		return p, errors.New("missing FOMC dates")
	}
	return p, nil
}
func fetchEarnings(client *http.Client, date string) (calendarPage, error) {
	raw, err := publicData(client, earningsURL+date, 2<<20)
	if err != nil {
		return calendarPage{}, err
	}
	var msg struct {
		Data *struct {
			AsOf string
			Rows []struct{ Symbol, Time string }
		}
		Status struct{ RCode int }
	}
	if err = json.Unmarshal(raw, &msg); err != nil || msg.Data == nil || msg.Status.RCode != 200 {
		return calendarPage{}, errors.New("missing earnings calendar")
	}
	t, err := time.Parse("Mon, Jan 2, 2006", msg.Data.AsOf)
	if err != nil || t.Format(time.DateOnly) != date {
		return calendarPage{}, errors.New("earnings date mismatch")
	}
	p := calendarPage{From: date, Through: date}
	for _, r := range msg.Data.Rows {
		if r.Symbol == "" {
			continue
		}
		when := map[string]string{"time-after-hours": "盘后", "time-pre-market": "盘前"}[r.Time]
		if when == "" {
			when = "时间待公告"
		}
		p.Events = append(p.Events, marketEvent{date, when, "预计财报", r.Symbol, "Nasdaq", "https://www.nasdaq.com/market-activity/earnings?date=" + date})
	}
	return p, nil
}
func calendarFor(pages map[string]calendarPage, symbol, date string, days int) calendarInfo {
	res := calendarInfo{Events: []marketEvent{}, Missing: []string{}}
	stock, _, _ := instrument(symbol)
	linkedNVDA := slices.Contains([]string{"QQQ", "NDX", "AMD", "SMH"}, symbol)
	for i := 0; i <= days; i++ {
		d := advanceDate(date, i)
		keys := []string{"bls", "fed"}
		t, _ := time.Parse(time.DateOnly, d)
		if (linkedNVDA || stock.Group == "个股") && t.Weekday() != time.Saturday && t.Weekday() != time.Sunday {
			key := allEarningsPrefix + d
			if pages[key].From == "" && (slices.Contains(legacyEarningsStocks, symbol) || linkedNVDA) {
				key = "earn:" + d
			}
			keys = append(keys, key)
		}
		for _, k := range keys {
			p := pages[k]
			if k == "bls" && (d < p.From || d > p.Through) {
				p = blsPublishedDates()
			}
			if d < p.From || d > p.Through {
				n := map[string]string{"bls": "CPI / PPI / 非农", "fed": "FOMC"}[k]
				if n == "" {
					n = "财报"
				}
				if !slices.Contains(res.Missing, n) {
					res.Missing = append(res.Missing, n)
				}
				continue
			}
			for _, e := range p.Events {
				if e.Date == d && (e.Symbol == "" || e.Symbol == symbol) {
					res.Events = append(res.Events, e)
				} else if e.Date == d && e.Symbol == "NVDA" && linkedNVDA {
					e.Name = "NVDA 预计财报 · 关联龙头"
					res.Events = append(res.Events, e)
				}
			}
		}
		if onOptionsExpiry(t) {
			title := "月度期权到期（OpEx）"
			if t.Month()%3 == 0 {
				title = "季度集中到期（四巫日）"
			}
			res.Events = append(res.Events, marketEvent{d, "常规交易日", title, "", "Cboe / CME 日历规则", "https://www.cboe.com/about/hours/us-options"})
		}
	}
	return res
}

func onOptionsExpiry(t time.Time) bool {
	year, month, _ := t.Date()
	first := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	friday := first.AddDate(0, 0, (7+int(time.Friday-first.Weekday()))%7+14)
	// Friday closures that can fall on the third Friday.
	if friday.Equal(goodFriday(year)) || (year >= 2022 && month == time.June && friday.Day() == 19) {
		friday = friday.AddDate(0, 0, -1)
	}
	return t.Format(time.DateOnly) == friday.Format(time.DateOnly)
}

func goodFriday(year int) time.Time {
	// Gregorian Easter using the Meeus/Jones/Butcher calculation.
	a, b, c := year%19, year/100, year%100
	d, e := b/4, b%4
	h := (19*a + b - d - (b-(b+8)/25+1)/3 + 15) % 30
	l := (32 + 2*e + 2*(c/4) - h - c%4) % 7
	m := (a + 11*h + 22*l) / 451
	day := h + l - 7*m + 114
	return time.Date(year, time.Month(day/31), day%31+1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -2)
}
func eventClass(info calendarInfo) string {
	if len(info.Events) > 0 {
		return "事件日"
	}
	if len(info.Missing) > 0 {
		return "排期不全"
	}
	return "无已知事件"
}
func (s *decisionService) calendars(now time.Time) map[string]calendarPage {
	d := now.In(eastern).Format(time.DateOnly)
	data := map[string]calendarPage{}
	// Keep dated earnings pages for the rolling review window as well.
	load := func(key string, ttl time.Duration, fetch func() (calendarPage, error)) {
		var p calendarPage
		s.cached("calendar:"+key, ttl, &p, func() (any, error) { return fetch() })
		data[key] = p
	}
	load(blsCacheKey, 12*time.Hour, func() (calendarPage, error) {
		b, e := publicData(s.client, blsURL, 3<<20)
		if e != nil {
			return calendarPage{}, e
		}
		return parseBLS(b)
	})
	data["bls"] = data[blsCacheKey]
	delete(data, blsCacheKey)
	load("fed", 24*time.Hour, func() (calendarPage, error) {
		b, e := publicData(s.client, fedURL, 1<<20)
		if e != nil {
			return calendarPage{}, e
		}
		return parseFed(b)
	})
	for i := 0; i < 7; i++ {
		date := advanceDate(d, i)
		t, _ := time.Parse(time.DateOnly, date)
		if t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
			continue
		}
		load(allEarningsPrefix+date, 6*time.Hour, func() (calendarPage, error) { return fetchEarnings(s.client, date) })
	}
	// Fill earlier earnings dates progressively without blocking live coverage
	// on an entire quarter's worth of requests in one monitoring cycle.
	for count, attempts := 0, 0; count < 2 && attempts < 60; attempts++ {
		s.earningsCursor = s.earningsCursor%60 + 1
		date := advanceDate(d, -s.earningsCursor)
		t, _ := time.Parse(time.DateOnly, date)
		if t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
			continue
		}
		var known bool
		if s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM decision_cache WHERE name=?)", "calendar:"+allEarningsPrefix+date).Scan(&known) != nil || known {
			continue
		}
		count++
		load(allEarningsPrefix+date, 90*24*time.Hour, func() (calendarPage, error) { return fetchEarnings(s.client, date) })
	}
	rows, err := s.db.Query("SELECT name,body FROM decision_cache WHERE "+earningsWindow, advanceDate(d, -95), advanceDate(d, 6))
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var k string
			var b []byte
			if rows.Scan(&k, &b) == nil {
				var p calendarPage
				if json.Unmarshal(b, &p) == nil {
					data[strings.TrimPrefix(k, "calendar:")] = p
				}
			}
		}
	}
	return data
}
