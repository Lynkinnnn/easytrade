package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const holdingsURL = "https://www.ssga.com/library-content/products/fund-data/etfs/us/holdings-daily-us-en-spy.xlsx"
const nasdaq100URL = "https://api.nasdaq.com/api/quote/list-type/nasdaq100"

type breadth struct {
	Source, MembersDate   string
	AsOf                  int64
	Up, Down, Flat, Total int
}

func (b *breadth) add(v float64) {
	if v > 0 {
		b.Up++
	} else if v < 0 {
		b.Down++
	} else {
		b.Flat++
	}
}
func nasdaqBreadth(client *http.Client) (breadth, error) {
	b, err := publicData(client, nasdaq100URL, 512<<10)
	if err != nil {
		return breadth{}, err
	}
	var v struct {
		Data struct {
			Date         string
			TotalRecords int
			Data         struct {
				Rows []struct{ Symbol, PercentageChange string }
			}
		}
	}
	if err = json.Unmarshal(b, &v); err != nil {
		return breadth{}, err
	}
	d := v.Data
	t, err := time.ParseInLocation("Jan 2, 2006 3:04 PM", strings.TrimSuffix(d.Date, " ET"), eastern)
	if err != nil || len(d.Data.Rows) < 90 || d.TotalRecords < len(d.Data.Rows) {
		return breadth{}, errors.New("incomplete Nasdaq-100 list")
	}
	br := breadth{Source: "Nasdaq 100 成分证券", AsOf: t.Unix(), Total: d.TotalRecords, MembersDate: t.Format(time.DateOnly)}
	for _, r := range d.Data.Rows {
		if x, e := strconv.ParseFloat(strings.TrimSuffix(r.PercentageChange, "%"), 64); e == nil {
			br.add(x)
		}
	}
	if br.Up+br.Down+br.Flat == 0 {
		return breadth{}, errors.New("empty Nasdaq returns")
	}
	return br, nil
}

type members struct {
	Date    string
	Symbols []string
}

var usTicker = regexp.MustCompile(`^[A-Z]{1,5}([.-][A-Z])?$`)

// The issuer publishes an OOXML workbook. Read just the ticker column and
// holdings date from the equity table; exclude cash and footer rows.
func spyMembers(raw []byte) (members, error) {
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return members{}, err
	}
	read := func(name string, dst any) error {
		r, e := z.Open(name)
		if e != nil {
			return e
		}
		defer r.Close()
		return xml.NewDecoder(io.LimitReader(r, 5<<20)).Decode(dst)
	}
	var ss struct {
		Items []struct {
			Text string `xml:"t"`
		} `xml:"si"`
	}
	var sheet struct {
		Rows []struct {
			Cells []struct {
				Ref   string `xml:"r,attr"`
				Type  string `xml:"t,attr"`
				Value string `xml:"v"`
			} `xml:"c"`
		} `xml:"sheetData>row"`
	}
	if err = read("xl/sharedStrings.xml", &ss); err != nil {
		return members{}, err
	}
	if err = read("xl/worksheets/sheet1.xml", &sheet); err != nil {
		return members{}, err
	}
	m := members{}
	active := false
	seen := map[string]bool{}
	for _, r := range sheet.Rows {
		cols := map[string]string{}
		for _, c := range r.Cells {
			v := c.Value
			if c.Type == "s" {
				i, e := strconv.Atoi(v)
				if e != nil || i < 0 || i >= len(ss.Items) {
					continue
				}
				v = ss.Items[i].Text
			}
			cols[strings.TrimRight(c.Ref, "0123456789")] = strings.TrimSpace(v)
		}
		if cols["A"] == "Holdings:" {
			t, e := time.Parse("2-Jan-2006", strings.TrimPrefix(cols["B"], "As of "))
			if e == nil {
				m.Date = t.Format(time.DateOnly)
			}
		}
		if cols["A"] == "Name" && cols["B"] == "Ticker" {
			active = true
			continue
		}
		s := cols["B"]
		if active && cols["H"] == "USD" && usTicker.MatchString(s) && s != "USD" && !seen[s] {
			seen[s] = true
			m.Symbols = append(m.Symbols, s)
		}
	}
	if m.Date == "" || len(m.Symbols) < 450 || len(m.Symbols) > 530 {
		return members{}, errors.New("invalid SPY holdings table")
	}
	return m, nil
}
func spyBreadth(client *http.Client, m members) (breadth, error) {
	type tick struct {
		when   int64
		change float64
	}
	ticks := map[string]tick{}
	var newest int64
	for i := 0; i < len(m.Symbols); i += 65 {
		list := []string{}
		allowed := map[string]bool{}
		for _, s := range m.Symbols[i:min(i+65, len(m.Symbols))] {
			s = strings.ReplaceAll(s, "-", ".")
			list = append(list, "us"+s)
			allowed[s] = true
		}
		raw, e := publicData(client, "https://qt.gtimg.cn/q="+strings.Join(list, ","), 180<<10)
		if e != nil {
			continue
		}
		for _, line := range strings.Split(string(raw), ";") {
			key, value, ok := strings.Cut(strings.TrimSpace(line), "=\"")
			if !ok {
				continue
			}
			key = strings.TrimPrefix(key, "v_us")
			f := strings.Split(value, "~")
			if !allowed[key] || len(f) < 36 || !strings.HasPrefix(f[2], key+".") {
				continue
			}
			p, a := positive(f[3])
			prev, b := positive(f[4])
			t, e := time.ParseInLocation("2006-01-02 15:04:05", f[30], eastern)
			if a && b && e == nil {
				ticks[key] = tick{t.Unix(), p - prev}
				newest = max(newest, t.Unix())
			}
		}
	}
	br := breadth{Source: "SPY 持仓 · 腾讯延时报价", AsOf: newest, Total: len(m.Symbols), MembersDate: m.Date}
	for _, q := range ticks {
		if dayOf(q.when) == dayOf(newest) && newest-q.when <= 900 {
			br.add(q.change)
		}
	}
	if br.Up+br.Down+br.Flat == 0 {
		return breadth{}, errors.New("no synchronized SPY holdings quotes")
	}
	return br, nil
}
func (s *decisionService) breadths(now time.Time) map[string]breadth {
	var nd, sp breadth
	s.cached("breadth:QQQ", 10*time.Minute, &nd, func() (any, error) { return nasdaqBreadth(s.client) })
	var m members
	s.cached("spy-holdings", 18*time.Hour, &m, func() (any, error) {
		b, e := publicData(s.client, holdingsURL, 512<<10)
		if e != nil {
			return nil, e
		}
		return spyMembers(b)
	})
	if len(m.Symbols) > 0 && m.Date >= advanceDate(now.In(eastern).Format(time.DateOnly), -7) {
		s.cached("breadth:SPY", 10*time.Minute, &sp, func() (any, error) { return spyBreadth(s.client, m) })
	}
	return map[string]breadth{"QQQ": nd, "SPY": sp}
}
