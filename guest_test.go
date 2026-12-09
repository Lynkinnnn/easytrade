package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGuestSubscriptionsAreIsolatedAndExpire(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "guest.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ref := newReferenceSource(db)
	ref.finished = time.Now()
	s := &server{db: db, reference: ref, public: true}
	admin, password, err := initAdmin(db)
	if err != nil {
		t.Fatal(err)
	}
	private := &server{db: db, reference: ref}
	w := authRequest(private, "POST", "login", map[string]string{"Username": admin, "Password": password}, nil)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	adminCookie := w.Result().Cookies()[0]
	if _, err := db.Exec("INSERT INTO level_subs SELECT user_id,'SPY',0 FROM password_accounts"); err != nil {
		t.Fatal(err)
	}
	inbox := func(s *server, cookie *http.Cookie, snippet string, status int) {
		t.Helper()
		w := authRequest(s, "GET", "level-alerts", nil, cookie)
		if w.Code != status || !strings.Contains(w.Body.String(), snippet) {
			t.Fatalf("unexpected inbox %d: %s", w.Code, w.Body.String())
		}
	}
	inbox(s, adminCookie, `"Following":[]`, 200)
	inbox(s, nil, `"Following":[]`, 200)
	if authRequest(s, "POST", "register", nil, nil).Code != 404 {
		t.Fatal("registration available in guest mode")
	}
	request := func(payload string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("POST", "https://localhost/api/level-alerts", strings.NewReader(payload))
		r.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		if err := s.api(w, r); err != nil {
			t.Fatal(err)
		}
		return w
	}
	if w := request(`{"Symbol":"QQQ","Enabled":false}`, nil); len(w.Result().Cookies()) != 0 {
		t.Fatal("unsubscribing created a guest")
	}
	for _, symbol := range []string{"QQQ", "NDX"} {
		w := request(`{"Symbol":"`+symbol+`","Enabled":true}`, nil)
		cookies := w.Result().Cookies()
		if len(cookies) != 1 || cookies[0].Name != guestCookie || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteStrictMode {
			t.Fatal("expected an isolated secure guest cookie")
		}
		cookie := cookies[0]
		inbox(s, cookie, `"Following":["`+symbol+`"]`, 200)
		inbox(private, cookie, "请先登录", 401)
	}
	inbox(s, nil, `"Following":[]`, 200)
	if _, err := db.Exec("UPDATE sessions SET expires=0 WHERE user_id IN (SELECT id FROM users WHERE role='guest')"); err != nil {
		t.Fatal(err)
	}
	if err := pruneGuests(db, time.Now()); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM users").Scan(&count); err != nil || count != 1 {
		t.Fatal("expired guests were not removed", count, err)
	}
	inbox(private, adminCookie, `"Following":["SPY"]`, 200)
}
