package main

import (
	"database/sql"
	"errors"
	"net/http"
	"time"
)

const guestCookie = "easytrade_guest"
const guestLifetime = 90 * 24 * time.Hour

func (s *server) guestID(r *http.Request, now time.Time) (int64, error) {
	cookie, err := r.Cookie(guestCookie)
	if err != nil {
		return 0, nil
	}
	var id int64
	err = s.db.QueryRow(`SELECT u.id FROM sessions t JOIN users u ON u.id=t.user_id
		WHERE t.token=? AND t.expires>? AND u.role='guest'`, digest(cookie.Value), now.Unix()).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

func (s *server) levelAlerts(w http.ResponseWriter, r *http.Request, userID int64) error {
	now := time.Now()
	if s.public {
		var err error
		userID, err = s.guestID(r, now)
		if err != nil {
			return err
		}
	}
	if r.Method == http.MethodGet {
		inbox, err := readLevelInbox(s.db, userID)
		if err != nil {
			return err
		}
		jsonOut(w, inbox)
		return nil
	}
	var b struct {
		Symbol  string
		Enabled *bool
	}
	if err := body(w, r, &b); err != nil {
		return err
	}
	if _, _, ok := instrument(b.Symbol); !ok || b.Enabled == nil {
		return bad("请指定标的和提醒开关")
	}
	if !*b.Enabled {
		if userID != 0 {
			if _, err := s.db.Exec("DELETE FROM level_subs WHERE user_id=? AND symbol=?", userID, b.Symbol); err != nil {
				return err
			}
		}
		jsonOut(w, true)
		return nil
	}
	const subscribe = "INSERT INTO level_subs VALUES(?,?,?) ON CONFLICT(user_id,symbol) DO NOTHING"
	if userID != 0 {
		if _, err := s.db.Exec(subscribe, userID, b.Symbol, now.Unix()); err != nil {
			return err
		}
	} else {
		token, err := secret()
		if err != nil {
			return err
		}
		err = transaction(s.db, func(tx *sql.Tx) error {
			var id int64
			if err := tx.QueryRow("INSERT INTO users(name,role) VALUES('访客','guest') RETURNING id").Scan(&id); err != nil {
				return err
			}
			if _, err := tx.Exec("INSERT INTO sessions VALUES(?,?,?)", digest(token), id, now.Add(guestLifetime).Unix()); err != nil {
				return err
			}
			_, err := tx.Exec(subscribe, id, b.Symbol, now.Unix())
			return err
		})
		if err != nil {
			return err
		}
		http.SetCookie(w, &http.Cookie{
			Name: guestCookie, Value: token, Path: "/", HttpOnly: true,
			Secure:   r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
			SameSite: http.SameSiteStrictMode, MaxAge: int(guestLifetime.Seconds()),
		})
	}
	s.reference.startIfDue(referenceRefresh)
	jsonOut(w, true)
	return nil
}

func pruneGuests(db *sql.DB, now time.Time) error {
	return transaction(db, func(tx *sql.Tx) error {
		const expired = "SELECT id FROM users WHERE role='guest' AND id NOT IN (SELECT user_id FROM sessions WHERE expires>?)"
		for _, table := range []string{"level_subs", "level_alerts", "zone_alerts", "sessions"} {
			if _, err := tx.Exec("DELETE FROM "+table+" WHERE user_id IN ("+expired+")", now.Unix()); err != nil {
				return err
			}
		}
		_, err := tx.Exec("DELETE FROM users WHERE id IN ("+expired+")", now.Unix())
		return err
	})
}
