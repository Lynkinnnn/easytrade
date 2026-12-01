package main

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type server struct {
	decisions *decisionService
	reference *referenceSource
	market    *marketSource
	db        *sql.DB
	demo      bool
}

func secret() (string, error) {
	var b [32]byte
	_, err := rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:]), err
}
func digest(token string) string { h := sha256.Sum256([]byte(token)); return hex.EncodeToString(h[:]) }

type problem struct {
	status int
	text   string
}

func (p problem) Error() string { return p.text }
func bad(text string) error     { return problem{400, text} }
func jsonOut(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}
func respondErr(w http.ResponseWriter, err error) {
	var p problem
	if !errors.As(err, &p) {
		log.Printf("request: %v", err)
		p = problem{500, "服务器处理失败"}
	}
	http.Error(w, p.text, p.status)
}
func body(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return bad("请求格式有误")
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return bad("请求格式有误")
	}
	return nil
}
func (s *server) user(r *http.Request) (User, error) {
	c, err := r.Cookie("easytrade")
	if err != nil {
		return User{}, problem{401, "请先登录"}
	}
	var u User
	err = s.db.QueryRow("SELECT u.id,u.name,u.role FROM sessions t JOIN users u ON t.user_id=u.id WHERE t.token=? AND t.expires>?", digest(c.Value), time.Now().Unix()).Scan(&u.ID, &u.Name, &u.Role)
	if errors.Is(err, sql.ErrNoRows) {
		return u, problem{401, "请重新登录"}
	}
	return u, err
}
func (s *server) login(w http.ResponseWriter, r *http.Request) error {
	var b struct{ Code, Demo string }
	if err := body(w, r, &b); err != nil {
		return err
	}
	var id int64
	token, err := secret()
	if err != nil {
		return err
	}
	err = transaction(s.db, func(tx *sql.Tx) error {
		if b.Demo != "" && s.demo {
			name, role := "演示维护者", "owner"
			if b.Demo == "reader" {
				name, role = "演示观察员", "reader"
			} else if b.Demo != "owner" {
				return bad("未知演示角色")
			}
			err := tx.QueryRow("SELECT id FROM users WHERE name=? AND invite IS NULL", name).Scan(&id)
			if errors.Is(err, sql.ErrNoRows) {
				res, err := tx.Exec("INSERT INTO users(name,role) VALUES(?,?)", name, role)
				if err != nil {
					return err
				}
				id, err = res.LastInsertId()
				if err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
		} else {
			err := tx.QueryRow("SELECT id FROM users WHERE invite=?", digest(strings.TrimSpace(b.Code))).Scan(&id)
			if errors.Is(err, sql.ErrNoRows) {
				return problem{401, "登录码无效"}
			}
			if err != nil {
				return err
			}
		}
		if c, err := r.Cookie("easytrade"); err == nil {
			if _, err = tx.Exec("DELETE FROM sessions WHERE token=?", digest(c.Value)); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("DELETE FROM sessions WHERE expires<=?", time.Now().Unix()); err != nil {
			return err
		}
		_, err := tx.Exec("INSERT INTO sessions VALUES(?,?,?)", digest(token), id, time.Now().Add(14*24*time.Hour).Unix())
		return err
	})
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: "easytrade", Value: token, Path: "/", HttpOnly: true, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", SameSite: http.SameSiteStrictMode, MaxAge: 14 * 86400})
	jsonOut(w, true)
	return nil
}
func localHost(h string) bool {
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	ip := net.ParseIP(strings.Trim(h, "[]"))
	return h == "localhost" || (ip != nil && ip.IsLoopback())
}
func (s *server) api(w http.ResponseWriter, r *http.Request) error {
	path := r.URL.Path
	w.Header().Set("Cache-Control", "no-store")
	if s.demo && !localHost(r.Host) {
		return problem{403, "演示登录仅限本机"}
	}
	if r.Method == "POST" {
		if r.Header.Get("Content-Type") != "application/json" {
			return problem{415, "需要 JSON 请求"}
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			o, err := url.Parse(origin)
			if err != nil || o.Host != r.Host {
				return problem{403, "来源不匹配"}
			}
		}
	} else if r.Method != "GET" {
		return problem{405, "请求方法有误"}
	}
	if path == "/api/config" && r.Method == "GET" {
		jsonOut(w, map[string]bool{"demo": s.demo})
		return nil
	}
	if path == "/api/login" && r.Method == "POST" {
		return s.login(w, r)
	}
	u, err := s.user(r)
	if err != nil {
		return err
	}
	if path == "/api/session" && r.Method == "GET" {
		jsonOut(w, u)
		return nil
	}
	if path == "/api/decisions" && r.Method == http.MethodGet {
		q := r.URL.Query()
		sym := q.Get("symbol")
		if _, _, ok := instrument(sym); !ok {
			return bad("未知标的")
		}
		day := int64(0)
		if q.Get("day") != "" {
			day, err = strconv.ParseInt(q.Get("day"), 10, 64)
			if err != nil || day <= 0 || day%86400 != 0 || day > tradingDay(time.Now()) {
				return bad("交易日无效")
			}
		}
		result, err := s.decisions.report(sym, day, q.Get("sample"), q.Get("segment"), time.Now())
		if err != nil {
			return err
		}
		jsonOut(w, result)
		return nil
	}
	if path == "/api/reference" {
		if r.Method == http.MethodPost {
			if done := s.reference.startIfDue(manualReferenceRefresh); done != nil {
				select {
				case <-done:
				case <-r.Context().Done():
					return r.Context().Err()
				}
			}
		}
		result, err := s.reference.view()
		if err != nil {
			return err
		}
		jsonOut(w, result)
		return nil
	}
	if path == "/api/market" && r.Method == "GET" {
		jsonOut(w, s.market.latest())
		return nil
	}
	if (path == "/api/zone-review" || path == "/api/indicators") && r.Method == "GET" {
		symbol := r.URL.Query().Get("symbol")
		day, err := strconv.ParseInt(r.URL.Query().Get("day"), 10, 64)
		if _, _, ok := instrument(symbol); !ok || err != nil {
			return bad("请选择标的和交易日")
		}
		var raw string
		if err = s.db.QueryRow("SELECT body FROM reference_prices WHERE symbol=?", symbol).Scan(&raw); errors.Is(err, sql.ErrNoRows) {
			return problem{404, "尚无历史行情"}
		} else if err != nil {
			return err
		}
		var row referenceRow
		if err = json.Unmarshal([]byte(raw), &row); err != nil {
			return err
		}
		bars := closedHistory(row)
		for i, b := range bars {
			if b.Time == day {
				if path == "/api/indicators" {
					jsonOut(w, indicatorSeries(bars[:i+1]))
				} else {
					jsonOut(w, zonesFor(symbol, bars[:i], day))
				}
				return nil
			}
		}
		return problem{404, "该交易日暂无已收盘数据"}
	}
	if path == "/api/level-alerts" && r.Method == "GET" {
		inbox, err := readLevelInbox(s.db, u.ID)
		if err != nil {
			return err
		}
		jsonOut(w, inbox)
		return nil
	}
	if path == "/api/logout" && r.Method == "POST" {
		c, _ := r.Cookie("easytrade")
		if _, err = s.db.Exec("DELETE FROM sessions WHERE token=?", digest(c.Value)); err != nil {
			return err
		}
		http.SetCookie(w, &http.Cookie{Name: "easytrade", Path: "/", MaxAge: -1, HttpOnly: true})
		jsonOut(w, true)
		return nil
	}
	if r.Method != "POST" {
		return problem{404, "接口不存在"}
	}
	if path == "/api/level-alerts" {
		var b struct {
			Symbol  string
			Enabled *bool
		}
		if err = body(w, r, &b); err != nil {
			return err
		}
		if _, _, ok := instrument(b.Symbol); !ok || b.Enabled == nil {
			return bad("请指定标的和提醒开关")
		}
		if *b.Enabled {
			_, err = s.db.Exec("INSERT INTO level_subs VALUES(?,?,?) ON CONFLICT(user_id,symbol) DO NOTHING", u.ID, b.Symbol, time.Now().Unix())
			if err == nil {
				s.reference.startIfDue(referenceRefresh)
			}
		} else {
			_, err = s.db.Exec("DELETE FROM level_subs WHERE user_id=? AND symbol=?", u.ID, b.Symbol)
		}
		if err != nil {
			return err
		}
		jsonOut(w, true)
		return nil
	}
	return problem{404, "接口不存在"}
}
func main() {
	addr := flag.String("listen", "127.0.0.1:8787", "HTTP listener")
	file := flag.String("db", "data/easytrade.db", "database file")
	dist := flag.String("web", "dist", "web assets")
	demo := flag.Bool("demo", false, "enable local demo profiles")
	invite := flag.String("invite", "", "create a local account: owner or reader")
	initOwner := flag.Bool("init-owner", false, "create the first private owner if none exists")
	name := flag.String("name", "", "account display name")
	noteFile := flag.String("zone-notes", "", "optional dated analyst zone editions (JSON)")
	flag.Parse()
	if *noteFile != "" {
		data, err := os.ReadFile(*noteFile)
		if err != nil {
			log.Fatal(err)
		}
		analystZones, err = loadZoneBook(data)
		if err != nil {
			log.Fatal(err)
		}
	}
	if *demo && !localHost(*addr) {
		log.Fatal("demo mode needs a loopback listener")
	}
	if err := os.MkdirAll(filepath.Dir(*file), 0700); err != nil {
		log.Fatal(err)
	}
	db, err := openDB(*file)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	if *invite != "" || *initOwner {
		if *initOwner {
			if *invite != "" {
				log.Fatal("use either -init-owner or -invite")
			}
			*invite, *name = "owner", "维护者"
		}
		if (*invite != "owner" && *invite != "reader") || strings.TrimSpace(*name) == "" {
			log.Fatal("supply -invite owner|reader and -name")
		}
		key, err := secret()
		if err != nil {
			log.Fatal(err)
		}
		stmt := "INSERT INTO users(name,role,invite) SELECT ?,?,?"
		if *initOwner {
			stmt += " WHERE NOT EXISTS (SELECT 1 FROM users WHERE role='owner' AND invite IS NOT NULL)"
		}
		result, err := db.Exec(stmt, *name, *invite, digest(key))
		if err != nil {
			log.Fatal(err)
		}
		count, err := result.RowsAffected()
		if err != nil {
			log.Fatal(err)
		}
		if count > 0 {
			fmt.Println(key)
		}
		return
	}
	s := &server{reference: newReferenceSource(db), market: configuredMarket(), db: db, demo: *demo}
	s.decisions = newDecisionService(db, s.reference)
	go s.decisions.monitor()
	go s.reference.monitorSubscriptions()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		if err := s.api(w, r); err != nil {
			respondErr(w, err)
		}
	})
	mux.Handle("/", http.FileServer(http.Dir(*dist)))
	log.Printf("EasyTrade http://%s · market quotes and daily history", *addr)
	log.Fatal((&http.Server{Addr: *addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}).ListenAndServe())
}
