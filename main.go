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
	public    bool
	passwords passwordGuard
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
	err = s.db.QueryRow("SELECT u.id,u.name,u.role,coalesce(a.username,''),u.invite IS NOT NULL FROM sessions t JOIN users u ON t.user_id=u.id LEFT JOIN password_accounts a ON a.user_id=u.id WHERE t.token=? AND t.expires>? AND u.role<>'guest'", digest(c.Value), time.Now().Unix()).Scan(&u.ID, &u.Name, &u.Role, &u.Username, &u.NeedsSetup)
	if errors.Is(err, sql.ErrNoRows) {
		return u, problem{401, "请重新登录"}
	}
	if err == nil && !s.demo && u.Username == "" && !u.NeedsSetup {
		return User{}, problem{401, "请使用账号密码登录"}
	}
	return u, err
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
		jsonOut(w, struct {
			Demo   bool `json:"demo"`
			Public bool `json:"public,omitempty"`
		}{Demo: s.demo, Public: s.public})
		return nil
	}
	if s.public {
		switch path {
		case "/api/login", "/api/register", "/api/activate", "/api/session", "/api/logout":
			return problem{404, "当前为免登录模式"}
		}
	}
	if path == "/api/login" && r.Method == "POST" {
		return s.login(w, r)
	}
	if path == "/api/register" && r.Method == http.MethodPost {
		return s.register(w, r)
	}
	if path == "/api/activate" && r.Method == http.MethodPost {
		return s.activate(w, r)
	}
	var u User
	var err error
	if !s.public {
		u, err = s.user(r)
		if err != nil {
			return err
		}
		if path == "/api/session" && r.Method == http.MethodGet {
			jsonOut(w, u)
			return nil
		}
		if u.NeedsSetup && path != "/api/logout" {
			return problem{403, "请先设置账号密码"}
		}
	}
	if (path == "/api/decisions" || path == "/api/intraday" || path == "/api/decision-scores") && r.Method == http.MethodGet {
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
		if path == "/api/intraday" {
			result, err := s.decisions.chart(sym, day, time.Now())
			if err != nil {
				return err
			}
			jsonOut(w, result)
			return nil
		}
		if path == "/api/decision-scores" {
			filters, err := scoreFiltersFrom(q)
			if err != nil {
				return err
			}
			result, err := s.decisions.scores(sym, reportCut(day, time.Now()), filters)
			if err != nil {
				return err
			}
			jsonOut(w, result)
			return nil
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
					benchmarks := make(map[string][]Bar)
					for _, bench := range []string{"QQQ", "SPY"} {
						if bench == symbol {
							continue
						}
						var raw []byte
						var peer referenceRow
						if s.db.QueryRow("SELECT body FROM reference_prices WHERE symbol=?", bench).Scan(&raw) == nil && json.Unmarshal(raw, &peer) == nil {
							benchmarks[bench] = closedHistory(peer)
						}
					}
					jsonOut(w, dailyIndicatorSeries(bars[:i+1], benchmarks))
				} else {
					jsonOut(w, zonesFor(symbol, bars[:i], day))
				}
				return nil
			}
		}
		return problem{404, "该交易日暂无已收盘数据"}
	}
	if path == "/api/level-alerts" {
		return s.levelAlerts(w, r, u.ID)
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
	return problem{404, "接口不存在"}
}
func main() {
	addr := flag.String("listen", "127.0.0.1:8787", "HTTP listener")
	file := flag.String("db", "data/easytrade.db", "database file")
	dist := flag.String("web", "dist", "web assets")
	demo := flag.Bool("demo", false, "enable local demo profiles")
	requireLogin := flag.Bool("require-login", os.Getenv("EASYTRADE_REQUIRE_LOGIN") == "1", "require accounts instead of public access")
	invite := flag.String("invite", "", "create a local account: owner or reader")
	initOwner := flag.Bool("init-owner", false, "create the first private owner if none exists")
	bootstrap := flag.Bool("init-admin", false, "initialize the primary administrator and print its generated password once")
	reset := flag.String("reset-password", "", "issue a one-time setup code for a login username")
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
	if *bootstrap {
		if *invite != "" || *initOwner || *reset != "" {
			log.Fatal("use -init-admin on its own")
		}
		username, password, err := initAdmin(db)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println("管理员账号：" + username)
		if password != "" {
			fmt.Println("管理员初始密码：" + password)
		}
		return
	}
	if *reset != "" {
		if *invite != "" || *initOwner {
			log.Fatal("use -reset-password on its own")
		}
		code, err := resetPassword(db, *reset)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(code)
		return
	}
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
			stmt += " WHERE NOT EXISTS (SELECT 1 FROM users u LEFT JOIN password_accounts a ON u.id=a.user_id WHERE u.role='owner' AND (u.invite IS NOT NULL OR a.user_id IS NOT NULL))"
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
	s := &server{reference: newReferenceSource(db), market: configuredMarket(), db: db, demo: *demo, public: !*demo && !*requireLogin}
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
