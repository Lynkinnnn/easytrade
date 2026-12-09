package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"time"
)

var eastern, _ = time.LoadLocation("America/New_York")

// Daily bars encode the exchange date as midnight UTC, independent of DST.
func tradingDay(t time.Time) int64 {
	y, m, d := t.In(eastern).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix()
}

// Save the quote and its deliveries atomically. An older or repeated snapshot
// never generates a second delivery, including after restarting the process.
func (s *referenceSource) save(q referenceRow) error {
	raw, err := json.Marshal(q)
	if err != nil {
		return err
	}
	return transaction(s.db, func(tx *sql.Tx) error {
		var prior referenceRow
		var body string
		err := tx.QueryRow("SELECT body FROM reference_prices WHERE symbol=?", q.Symbol).Scan(&body)
		if err == nil {
			if err = json.Unmarshal([]byte(body), &prior); err != nil {
				return err
			}
			if q.AsOf.Before(prior.AsOf) {
				return nil
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		_, err = tx.Exec(`INSERT INTO reference_prices VALUES(?,?,?) ON CONFLICT(symbol) DO UPDATE SET asof=excluded.asof,body=excluded.body`, q.Symbol, q.AsOf.Unix(), string(raw))
		if err != nil {
			return err
		}
		return deliverZoneAlerts(tx, prior, q)
	})
}

func deliverZoneAlerts(tx *sql.Tx, prior, q referenceRow) error {
	age := q.FetchedAt.Sub(q.AsOf)
	if !q.AsOf.After(prior.AsOf) || age < 0 || age > time.Hour || q.Price <= 0 {
		return nil
	}
	day := tradingDay(q.AsOf)
	y, m, d := q.AsOf.In(eastern).Date()
	open := time.Date(y, m, d, 9, 30, 0, 0, eastern)
	if q.AsOf.Before(open) {
		return nil
	}
	before := q.Bars
	if n := len(before); n > 0 && before[n-1].Time == day {
		before = before[:n-1]
	}
	if len(before) == 0 {
		return nil
	}
	previous := before[len(before)-1].Close
	eligibleSince := open.Unix()
	if !prior.AsOf.Before(open) {
		if q.AsOf.Sub(prior.AsOf) > time.Hour {
			return nil
		}
		previous = prior.Price
		eligibleSince = prior.AsOf.Unix()
	} else if q.AsOf.Sub(open) > time.Hour {
		// A first snapshot late in the day cannot date a transition from the open.
		return nil
	}
	if previous <= 0 {
		return nil
	}
	var study *indicatorPoint
	for _, z := range zonesFor(q.Symbol, before, day) {
		kind := zoneTransition(z, previous, q.Price)
		if kind == "" {
			continue
		}
		if study == nil {
			points := indicatorSeries(before)
			study = &points[len(points)-1]
		}
		raw, err := json.Marshal(savedZone{priceZone: z, Study: study})
		if err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO zone_alerts(user_id,symbol,day,zone_key,kind,body,price,asof)
			SELECT user_id,symbol,?,?,?,?,?,? FROM level_subs WHERE symbol=? AND since<=?
			ON CONFLICT(user_id,symbol,day,zone_key,kind) DO NOTHING`, day, zoneKey(z), kind, string(raw), q.Price, q.AsOf.Unix(), q.Symbol, eligibleSince)
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *referenceSource) monitorSubscriptions() {
	for {
		var active bool
		if err := s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM level_subs)").Scan(&active); err != nil {
			log.Printf("market subscriptions: %v", err)
		} else if active {
			s.startIfDue(referenceRefresh)
		}
		time.Sleep(30 * time.Second)
	}
}

// Embedding the zone keeps existing delivery snapshots readable.
type savedZone struct {
	Decision *decisionSignal `json:",omitempty"`
	priceZone
	Study *indicatorPoint `json:",omitempty"`
}
type levelAlert struct {
	Decision     *decisionSignal `json:",omitempty"`
	Study        *indicatorPoint `json:",omitempty"`
	Zone         priceZone
	ID, AsOf     int64
	Symbol, Kind string
	Price        float64
}
type levelInbox struct {
	Following []string
	Alerts    []levelAlert
}

func readLevelInbox(db *sql.DB, user int64) (levelInbox, error) {
	inbox := levelInbox{Following: []string{}, Alerts: []levelAlert{}}
	if user == 0 {
		return inbox, nil
	}
	err := transaction(db, func(tx *sql.Tx) error {
		rows, err := tx.Query("SELECT symbol FROM level_subs WHERE user_id=? ORDER BY symbol", user)
		if err != nil {
			return err
		}
		for rows.Next() {
			var symbol string
			if err := rows.Scan(&symbol); err != nil {
				rows.Close()
				return err
			}
			inbox.Following = append(inbox.Following, symbol)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		rows, err = tx.Query("SELECT id,symbol,kind,body,price,asof FROM zone_alerts WHERE user_id=? ORDER BY asof DESC,id DESC LIMIT 50", user)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a levelAlert
			var raw string
			if err := rows.Scan(&a.ID, &a.Symbol, &a.Kind, &raw, &a.Price, &a.AsOf); err != nil {
				return err
			}
			var saved savedZone
			if err := json.Unmarshal([]byte(raw), &saved); err != nil {
				return err
			}
			a.Zone, a.Study, a.Decision = saved.priceZone, saved.Study, saved.Decision
			inbox.Alerts = append(inbox.Alerts, a)
		}
		return rows.Err()
	})
	return inbox, err
}
