package main

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

var invalidLogin = problem{401, "账号或密码不正确"}
var invalidCode = problem{401, "设置码无效或已使用"}

func loginName(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

func validLoginName(name string) bool {
	if name == "" || utf8.RuneCountInString(name) > 48 {
		return false
	}
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("._-", r) {
			return false
		}
	}
	return true
}

// Only provisioned user IDs (and one shared bucket for unknown names) get
// entries. Hash outside SQLite and bound concurrent work on the single-core VPS.
type passwordWindow struct {
	start  time.Time
	checks int
}
type passwordGuard struct {
	mu      sync.Mutex
	active  int
	windows map[int64]passwordWindow
}

func (g *passwordGuard) begin(id int64) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.active >= 2 {
		return problem{429, "登录请求繁忙，请稍后重试"}
	}
	if g.windows == nil {
		g.windows = make(map[int64]passwordWindow)
	}
	w := g.windows[id]
	if time.Since(w.start) >= time.Minute {
		w = passwordWindow{start: time.Now()}
	}
	if w.checks >= 8 {
		return problem{429, "尝试次数较多，请一分钟后重试"}
	}
	w.checks++
	g.windows[id] = w
	g.active++
	return nil
}
func (g *passwordGuard) end(id int64, success bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.active--
	if success {
		delete(g.windows, id)
	}
}

func passwordKey(password string, salt []byte) ([]byte, error) {
	return pbkdf2.Key(sha256.New, password, salt, 600000, 32)
}

func validateCredentials(name, password string) error {
	if !validLoginName(name) {
		return bad("账号可用 1–48 个字母、汉字、数字、点、短横线或下划线")
	}
	if n := utf8.RuneCountInString(password); n < 12 || n > 128 {
		return bad("密码长度须为 12–128 个字符")
	}
	return nil
}

type passwordHash struct{ salt, key []byte }

func hashPassword(password string) (passwordHash, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return passwordHash{}, err
	}
	key, err := passwordKey(password, salt)
	return passwordHash{salt, key}, err
}

func savePassword(tx *sql.Tx, id int64, name string, hash passwordHash) error {
	var taken bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM password_accounts WHERE username=? AND user_id<>?)", name, id).Scan(&taken); err != nil {
		return err
	}
	if taken {
		return problem{409, "该账号名已被使用，请换一个"}
	}
	_, err := tx.Exec("INSERT INTO password_accounts(user_id,username,salt,verifier) VALUES(?,?,?,?) ON CONFLICT(user_id) DO UPDATE SET username=excluded.username,salt=excluded.salt,verifier=excluded.verifier", id, name, hash.salt, hash.key)
	return err
}

func (s *server) startSession(w http.ResponseWriter, r *http.Request, identify func(*sql.Tx) (int64, error)) error {
	token, err := secret()
	if err != nil {
		return err
	}
	now := time.Now()
	const lifetime = 14 * 24 * time.Hour
	err = transaction(s.db, func(tx *sql.Tx) error {
		id, err := identify(tx)
		if err != nil {
			return err
		}
		if c, err := r.Cookie("easytrade"); err == nil {
			if _, err = tx.Exec("DELETE FROM sessions WHERE token=?", digest(c.Value)); err != nil {
				return err
			}
		}
		if _, err = tx.Exec("DELETE FROM sessions WHERE expires<=?", now.Unix()); err != nil {
			return err
		}
		_, err = tx.Exec("INSERT INTO sessions VALUES(?,?,?)", digest(token), id, now.Add(lifetime).Unix())
		return err
	})
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: "easytrade", Value: token, Path: "/", HttpOnly: true, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", SameSite: http.SameSiteStrictMode, MaxAge: int(lifetime.Seconds())})
	jsonOut(w, true)
	return nil
}

func (s *server) login(w http.ResponseWriter, r *http.Request) error {
	var b struct{ Username, Password, Demo string }
	if err := body(w, r, &b); err != nil {
		return err
	}
	if b.Demo != "" {
		if !s.demo || b.Username != "" || b.Password != "" || (b.Demo != "owner" && b.Demo != "reader") {
			return invalidLogin
		}
		return s.startSession(w, r, func(tx *sql.Tx) (int64, error) {
			name := "演示维护者"
			if b.Demo == "reader" {
				name = "演示观察员"
			}
			var id int64
			err := tx.QueryRow("SELECT u.id FROM users u LEFT JOIN password_accounts a ON a.user_id=u.id WHERE u.name=? AND u.role=? AND u.invite IS NULL AND a.user_id IS NULL", name, b.Demo).Scan(&id)
			if !errors.Is(err, sql.ErrNoRows) {
				return id, err
			}
			res, err := tx.Exec("INSERT INTO users(name,role) VALUES(?,?)", name, b.Demo)
			if err != nil {
				return 0, err
			}
			return res.LastInsertId()
		})
	}
	name := loginName(b.Username)
	if !validLoginName(name) || b.Password == "" || utf8.RuneCountInString(b.Password) > 128 {
		return invalidLogin
	}
	const lookup = "SELECT a.user_id,a.salt,a.verifier FROM password_accounts a JOIN users u ON u.id=a.user_id WHERE a.username=? AND u.invite IS NULL"
	var id int64
	var salt, check []byte
	err := s.db.QueryRow(lookup, name).Scan(&id, &salt, &check)
	if errors.Is(err, sql.ErrNoRows) {
		salt = make([]byte, 16)
	} else if err != nil {
		return err
	}
	if err = s.passwords.begin(id); err != nil {
		return err
	}
	valid := false
	defer func() { s.passwords.end(id, valid) }()
	key, err := passwordKey(b.Password, salt)
	if err != nil {
		return err
	}
	if id == 0 || subtle.ConstantTimeCompare(key, check) != 1 {
		return invalidLogin
	}
	valid = true
	return s.startSession(w, r, func(tx *sql.Tx) (int64, error) {
		// Check the credential again in the session transaction in case of a concurrent reset.
		var current int64
		err := tx.QueryRow("SELECT a.user_id FROM password_accounts a JOIN users u ON u.id=a.user_id WHERE a.user_id=? AND a.verifier=? AND u.invite IS NULL", id, check).Scan(&current)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, invalidLogin
		}
		return current, err
	})
}

func (s *server) register(w http.ResponseWriter, r *http.Request) error {
	var b struct{ Username, Password string }
	if err := body(w, r, &b); err != nil {
		return err
	}
	name := loginName(b.Username)
	if err := validateCredentials(name, b.Password); err != nil {
		return err
	}
	if name == "admin" {
		return bad("admin 是管理员保留账号，请换一个")
	}
	// A shared quota caps public signups on the small VPS, including successes.
	const signupBucket = -1
	if err := s.passwords.begin(signupBucket); err != nil {
		return err
	}
	defer s.passwords.end(signupBucket, false)
	hash, err := hashPassword(b.Password)
	if err != nil {
		return err
	}
	return s.startSession(w, r, func(tx *sql.Tx) (int64, error) {
		var id int64
		if err := tx.QueryRow("INSERT INTO users(name,role) VALUES(?,'reader') RETURNING id", name).Scan(&id); err != nil {
			return 0, err
		}
		return id, savePassword(tx, id, name, hash)
	})
}

func (s *server) activate(w http.ResponseWriter, r *http.Request) error {
	var b struct{ Code, Username, Password string }
	if err := body(w, r, &b); err != nil {
		return err
	}
	name := loginName(b.Username)
	if err := validateCredentials(name, b.Password); err != nil {
		return err
	}
	code := digest(strings.TrimSpace(b.Code))
	var id int64
	err := s.db.QueryRow("SELECT id FROM users WHERE invite=?", code).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return invalidCode
	}
	if err != nil {
		return err
	}
	if err = s.passwords.begin(id); err != nil {
		return err
	}
	success := false
	defer func() { s.passwords.end(id, success) }()
	hash, err := hashPassword(b.Password)
	if err != nil {
		return err
	}
	err = s.startSession(w, r, func(tx *sql.Tx) (int64, error) {
		res, err := tx.Exec("UPDATE users SET invite=NULL WHERE id=? AND invite=?", id, code)
		if err != nil {
			return 0, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, err
		}
		if n != 1 {
			return 0, invalidCode
		}
		if err = savePassword(tx, id, name, hash); err != nil {
			return 0, err
		}
		_, err = tx.Exec("DELETE FROM sessions WHERE user_id=?", id)
		return id, err
	})
	success = err == nil
	return err
}

// The installer calls this on the server. Reuse the original private owner
// so subscriptions survive upgrades. Demo profiles are never candidates.
func initAdmin(db *sql.DB) (string, string, error) {
	password, err := secret()
	if err != nil {
		return "", "", err
	}
	var name string
	err = transaction(db, func(tx *sql.Tx) error {
		const owners = " FROM users u LEFT JOIN password_accounts a ON a.user_id=u.id WHERE u.role='owner' AND (u.invite IS NOT NULL OR a.user_id IS NOT NULL)"
		// Take the write lock before selecting the owner, including on repeat installs.
		if _, err := tx.Exec("INSERT INTO users(name,role,invite) SELECT '维护者','owner',? WHERE NOT EXISTS (SELECT 1"+owners+")", digest(password)); err != nil {
			return err
		}
		var id int64
		if err := tx.QueryRow("SELECT u.id,coalesce(a.username,'')"+owners+" ORDER BY coalesce(a.username='admin',0) DESC,u.id LIMIT 1").Scan(&id, &name); err != nil {
			return err
		}
		if name != "" {
			password = ""
			return nil
		}
		hash, err := hashPassword(password)
		if err != nil {
			return err
		}
		name = "admin"
		for suffix := 2; ; suffix++ {
			err = savePassword(tx, id, name, hash)
			var p problem
			if !errors.As(err, &p) || p.status != http.StatusConflict {
				break
			}
			// An older installation may already have a reader named admin.
			name = fmt.Sprintf("admin-%d", suffix)
		}
		if err != nil {
			return err
		}
		if _, err = tx.Exec("UPDATE users SET invite=NULL WHERE id=?", id); err != nil {
			return err
		}
		_, err = tx.Exec("DELETE FROM sessions WHERE user_id=?", id)
		return err
	})
	if err != nil {
		return "", "", err
	}
	return name, password, nil
}

// Recovery is available to the administrator on the VPS. Keep the user ID,
// subscriptions, and username reservation while requiring a fresh credential.
func resetPassword(db *sql.DB, username string) (string, error) {
	code, err := secret()
	if err != nil {
		return "", err
	}
	err = transaction(db, func(tx *sql.Tx) error {
		var id int64
		err := tx.QueryRow("UPDATE users SET invite=? WHERE id=(SELECT user_id FROM password_accounts WHERE username=?) RETURNING id", digest(code), loginName(username)).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("找不到这个登录账号")
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec("DELETE FROM sessions WHERE user_id=?", id)
		return err
	})
	if err != nil {
		return "", err
	}
	return code, nil
}
