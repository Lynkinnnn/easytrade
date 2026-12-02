package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func authRequest(s *server, method, path string, fields map[string]string, cookie *http.Cookie) *httptest.ResponseRecorder {
	data, _ := json.Marshal(fields)
	r := httptest.NewRequest(method, "http://localhost/api/"+path, strings.NewReader(string(data)))
	r.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	if err := s.api(w, r); err != nil {
		respondErr(w, err)
	}
	return w
}

func TestLegacyAccountActivationAndRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private.db")
	// Start with the users and sessions schema shipped before password login.
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = old.Exec("CREATE TABLE users(id INTEGER PRIMARY KEY,name TEXT NOT NULL,role TEXT NOT NULL,invite TEXT UNIQUE); CREATE TABLE sessions(token TEXT PRIMARY KEY,user_id INTEGER NOT NULL REFERENCES users(id),expires INTEGER NOT NULL)")
	if err != nil {
		t.Fatal(err)
	}
	_, err = old.Exec("INSERT INTO users VALUES(42,'维护者','owner',?),(57,'朋友','reader',?)", digest("old-owner"), digest("old-reader"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = old.Exec("INSERT INTO sessions VALUES(?,42,?)", digest("existing"), time.Now().Add(time.Hour).Unix())
	if err != nil {
		t.Fatal(err)
	}
	old.Close()
	db, err := openDB(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := &server{db: db}
	if _, err = db.Exec("INSERT INTO level_subs VALUES(42,'QQQ',1)"); err != nil {
		t.Fatal(err)
	}
	oldCookie := &http.Cookie{Name: "easytrade", Value: "existing"}
	type payload = map[string]string
	call := func(method, path string, f payload, c *http.Cookie, want int) *httptest.ResponseRecorder {
		t.Helper()
		w := authRequest(s, method, path, f, c)
		if w.Code != want {
			t.Fatalf("%s returned %d; want %d: %s", path, w.Code, want, w.Body.String())
		}
		return w
	}
	session := func(c *http.Cookie) User {
		t.Helper()
		w := call("GET", "session", nil, c, 200)
		var u User
		if json.Unmarshal(w.Body.Bytes(), &u) != nil {
			t.Fatal("invalid identity")
		}
		return u
	}
	if u := session(oldCookie); u.ID != 42 || !u.NeedsSetup {
		t.Fatal(u)
	}
	call("GET", "level-alerts", nil, oldCookie, 403)
	call("POST", "login", payload{"Code": "old-owner"}, nil, 400)
	call("POST", "login", payload{"Demo": "owner"}, nil, 401)
	pw := "a long chosen passphrase"
	call("POST", "activate", payload{"Code": "old-owner", "Username": "Case.Owner", "Password": "short"}, nil, 400)
	w := call("POST", "activate", payload{"Code": "old-owner", "Username": "Case.Owner", "Password": pw}, nil, 200)
	ownerCookie := w.Result().Cookies()[0]
	if !ownerCookie.HttpOnly || ownerCookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("expected private session cookie")
	}
	if u := session(ownerCookie); u.ID != 42 || u.Role != "owner" || u.NeedsSetup || u.Username != "case.owner" {
		t.Fatal(u)
	}
	call("GET", "session", nil, oldCookie, 401)
	if inbox := call("GET", "level-alerts", nil, ownerCookie, 200); !strings.Contains(inbox.Body.String(), "QQQ") {
		t.Fatal("missing prior subscription")
	}
	call("POST", "activate", payload{"Code": "old-owner", "Username": "other", "Password": pw}, nil, 401)
	call("POST", "activate", payload{"Code": "old-reader", "Username": "CASE.OWNER", "Password": pw}, nil, 409)
	rc := call("POST", "activate", payload{"Code": "old-reader", "Username": "朋友", "Password": pw}, nil, 200).Result().Cookies()[0]
	if u := session(rc); u.ID != 57 || u.Role != "reader" {
		t.Fatal(u)
	}
	var salts, keys int
	if err := db.QueryRow("SELECT count(distinct hex(salt)),count(distinct hex(verifier)) FROM password_accounts WHERE length(salt)=16 AND length(verifier)=32").Scan(&salts, &keys); err != nil || salts != 2 || keys != 2 {
		t.Fatal(salts, keys, err)
	}
	login := payload{"Username": " CASE.OWNER ", "Password": pw}
	secondCookie := call("POST", "login", login, nil, 200).Result().Cookies()[0]
	call("POST", "login", payload{"Username": "case.owner", "Password": "wrong-password"}, nil, 401)
	call("POST", "login", payload{"Username": "missing", "Password": pw}, nil, 401)
	code, err := resetPassword(db, "CASE.OWNER")
	if err != nil {
		t.Fatal(err)
	}
	call("GET", "session", nil, ownerCookie, 401)
	call("GET", "session", nil, secondCookie, 401)
	call("POST", "login", login, nil, 401)
	resetCookie := call("POST", "activate", payload{"Code": code, "Username": "Case.Owner", "Password": pw + " NEW"}, nil, 200).Result().Cookies()[0]
	call("POST", "login", login, nil, 401)
	if session(resetCookie).ID != 42 || session(rc).ID != 57 {
		t.Fatal("recovery changed identity")
	}
	call("POST", "logout", payload{}, resetCookie, 200)
	call("GET", "session", nil, resetCookie, 401)
	login["Password"] = pw + " NEW"
	call("POST", "login", login, nil, 200)
}

func TestOnlyOneActivationWins(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "private.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("INSERT INTO users(name,role,invite) VALUES('演示维护者','owner',?)", digest("one-use")); err != nil {
		t.Fatal(err)
	}
	s := &server{db: db, demo: true}
	var wg sync.WaitGroup
	results := make(chan int, 2)
	for _, name := range []string{"alpha", "beta"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := authRequest(s, "POST", "activate", map[string]string{"Code": "one-use", "Username": name, "Password": "a long chosen passphrase"}, nil)
			results <- w.Code
		}()
	}
	wg.Wait()
	close(results)
	counts := map[int]int{}
	for status := range results {
		counts[status]++
	}
	if counts[200] != 1 || counts[401] != 1 {
		t.Fatal(counts)
	}
	w := authRequest(s, "POST", "login", map[string]string{"Demo": "owner"}, nil)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	demoCookie := w.Result().Cookies()[0]
	w = authRequest(s, "GET", "session", nil, demoCookie)
	var u User
	if json.Unmarshal(w.Body.Bytes(), &u) != nil || u.ID == 1 || u.Username != "" {
		t.Fatal("demo must have its own identity", u)
	}
	s.demo = false
	if authRequest(s, "GET", "session", nil, demoCookie).Code != 401 {
		t.Fatal("private mode accepted a demo session")
	}
}

func TestPasswordAttemptWindow(t *testing.T) {
	var guard passwordGuard
	for i := 0; i < 8; i++ {
		if err := guard.begin(7); err != nil {
			t.Fatal(err)
		}
		guard.end(7, false)
	}
	if guard.begin(7) == nil {
		t.Fatal("excessive retries allowed")
	}
	if err := guard.begin(8); err != nil {
		t.Fatal("other account throttled", err)
	}
	guard.end(8, true)
}
