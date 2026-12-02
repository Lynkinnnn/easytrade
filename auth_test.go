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

func TestPublicRegistrationAndAdminLogin(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "public.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := &server{db: db}
	reader := map[string]string{"Username": "First.Reader", "Password": "a long reader passphrase"}
	post := func(fields map[string]string, want int) *httptest.ResponseRecorder {
		t.Helper()
		w := authRequest(s, "POST", "register", fields, nil)
		if w.Code != want {
			t.Fatalf("registration returned %d, want %d", w.Code, want)
		}
		return w
	}
	session := func(w *httptest.ResponseRecorder) User {
		t.Helper()
		if w.Code != 200 || len(w.Result().Cookies()) != 1 {
			t.Fatal("expected a new session")
		}
		w = authRequest(s, "GET", "session", nil, w.Result().Cookies()[0])
		var u User
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &u) != nil {
			t.Fatal("unreadable session")
		}
		return u
	}
	post(map[string]string{"Username": " AdMiN ", "Password": reader["Password"]}, 400)
	post(map[string]string{"Username": "new", "Password": "short"}, 400)
	post(map[string]string{"Username": "new", "Password": reader["Password"], "Role": "owner"}, 400)
	var wg sync.WaitGroup
	results := make(chan *httptest.ResponseRecorder, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); results <- authRequest(s, "POST", "register", reader, nil) }()
	}
	wg.Wait()
	close(results)
	counts := map[int]int{}
	var readerID int64
	for w := range results {
		counts[w.Code]++
		if w.Code == 200 {
			u := session(w)
			if u.Role != "reader" || u.Username != "first.reader" {
				t.Fatal(u)
			}
			readerID = u.ID
		}
	}
	if counts[200] != 1 || counts[409] != 1 {
		t.Fatal(counts)
	}
	if session(authRequest(s, "POST", "login", reader, nil)).ID != readerID {
		t.Fatal("reader identity changed")
	}
	var total int
	if err := db.QueryRow("SELECT count(*) FROM users").Scan(&total); err != nil || total != 1 {
		t.Fatal("duplicate registration left an extra user", total, err)
	}

	name, pw, err := initAdmin(db)
	if err != nil || name != "admin" || len(pw) < 12 {
		t.Fatal("missing initial administrator", err)
	}
	u := session(authRequest(s, "POST", "login", map[string]string{"Username": name, "Password": pw}, nil))
	if u.Role != "owner" || u.ID == readerID {
		t.Fatal(u)
	}
	if same, second, err := initAdmin(db); err != nil || same != name || second != "" {
		t.Fatal("admin login was replaced", err)
	}
	if err := db.QueryRow("SELECT count(*) FROM users").Scan(&total); err != nil || total != 2 {
		t.Fatal(total, err)
	}

	for i := 2; i < 8; i++ {
		post(reader, 409)
	}
	post(reader, 429)
	if session(authRequest(s, "POST", "login", reader, nil)).ID != readerID {
		t.Fatal("registration quota blocked regular login")
	}
}

func TestInitAdminPreservesLegacyOwnerAndReader(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := &server{db: db}
	if _, err = db.Exec("INSERT INTO users(id,name,role,invite) VALUES(1,'演示维护者','owner',NULL),(2,'朋友','reader',?),(3,'维护者','owner',?);", digest("reader-code"), digest("owner-code")); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO level_subs VALUES(3,'QQQ',1)"); err != nil {
		t.Fatal(err)
	}
	// v0.3.0 allowed any private reader to pick this login name.
	fields := map[string]string{"Code": "reader-code", "Username": "admin", "Password": "a long reader passphrase"}
	if w := authRequest(s, "POST", "activate", fields, nil); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if _, err = db.Exec("INSERT INTO sessions VALUES(?,3,?)", digest("legacy-session"), time.Now().Add(time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	name, pw, err := initAdmin(db)
	if err != nil || name != "admin-2" || pw == "" {
		t.Fatal("expected a separate owner login", err)
	}
	w := authRequest(s, "POST", "login", map[string]string{"Username": name, "Password": pw}, nil)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	cookie := w.Result().Cookies()[0]
	inbox := authRequest(s, "GET", "level-alerts", nil, cookie)
	if inbox.Code != 200 || !strings.Contains(inbox.Body.String(), "QQQ") {
		t.Fatal("lost original subscription")
	}
	var owner User
	w = authRequest(s, "GET", "session", nil, cookie)
	if json.Unmarshal(w.Body.Bytes(), &owner) != nil || owner.ID != 3 || owner.Role != "owner" {
		t.Fatal(owner)
	}
	if authRequest(s, "GET", "session", nil, &http.Cookie{Name: "easytrade", Value: "legacy-session"}).Code != 401 {
		t.Fatal("legacy session survived bootstrap")
	}
	fields["Code"] = "owner-code"
	if authRequest(s, "POST", "activate", fields, nil).Code != 401 {
		t.Fatal("legacy code survived bootstrap")
	}
	if v, p, err := initAdmin(db); err != nil || v != name || p != "" {
		t.Fatal("repeat initialization changed migration", err)
	}
	var role string
	if err := db.QueryRow("SELECT role FROM users WHERE id=2").Scan(&role); err != nil || role != "reader" {
		t.Fatal("changed role of existing admin-named reader", err)
	}
}
