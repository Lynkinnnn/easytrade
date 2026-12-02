package main

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestTwoClosesAndGap(t *testing.T) {
	z := Zone{Side: "support", Low: 99, High: 101}
	r, k := advance(Rule{}, z, Bar{Low: 94, High: 97, Close: 96})
	if r.Phase != "watch" || len(k) > 0 {
		t.Fatal("gap counted as touch")
	}
	r, k = advance(r, z, Bar{Low: 100, High: 103, Close: 102})
	if r.Phase != "entered" || len(k) != 1 || k[0] != "enter" {
		t.Fatal(r, k)
	}
	r, k = advance(r, z, Bar{Low: 101.5, High: 104, Close: 103})
	if r.Phase != "confirmed" || len(k) != 1 || k[0] != "confirm" {
		t.Fatal(r, k)
	}
	r, _ = advance(r, z, Bar{Low: 96, High: 100, Close: 98})
	r, k = advance(r, z, Bar{Low: 96, High: 98, Close: 97})
	if r.Phase != "invalid" || len(k) != 1 || k[0] != "invalid" {
		t.Fatal(r, k)
	}
	_, k = advance(r, z, Bar{Low: 96, High: 103, Close: 100})
	if len(k) != 0 {
		t.Fatal("repeated event")
	}
	z.Side = "resistance"
	r, _ = advance(Rule{}, z, Bar{Low: 98, High: 101, Close: 98})
	r, k = advance(r, z, Bar{Low: 97, High: 98, Close: 97})
	if r.Phase != "confirmed" || len(k) != 1 {
		t.Fatal("resistance confirmation", r, k)
	}
}

func TestReplayPersistenceAndPrivateDelivery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "replay.db")
	db, err := openReplayFixture(path)
	if err != nil {
		t.Fatal(err)
	}
	err = transaction(db, func(tx *sql.Tx) error {
		u := User{ID: 1}
		start, err := snapshot(tx, u, "QQQ")
		if err != nil {
			return err
		}
		if len(start.Quotes) != len(fixtureBase) || len(start.Bars) != 18 {
			t.Fatal("unexpected initial snapshot")
		}
		for _, name := range []string{"A", "B"} {
			if _, err := tx.Exec("INSERT INTO users(name,role) VALUES(?,'reader')", name); err != nil {
				return err
			}
		}
		z, err := tx.Exec("INSERT INTO zones(symbol,side,low,high,source,url,created_run,created_cursor) VALUES('QQQ','support',1,9999,'test','',?,?)", start.Run, start.Cursor)
		if err != nil {
			return err
		}
		id, _ := z.LastInsertId()
		if _, err = tx.Exec("INSERT INTO subs VALUES(?,?,1,0,0)", u.ID, id); err != nil {
			return err
		}
		if err = step(tx); err != nil {
			return err
		}
		if err = step(tx); err != nil {
			return err
		}
		a, err := snapshot(tx, u, "QQQ")
		if err != nil {
			return err
		}
		b, err := snapshot(tx, User{ID: 2}, "QQQ")
		if err != nil {
			return err
		}
		if len(a.Alerts) != 1 || a.Alerts[0].ZoneID != id || len(b.Alerts) != 0 {
			t.Fatal("delivery mismatch")
		}
		if err = newRun(tx, 1); err != nil {
			return err
		}
		fresh, err := snapshot(tx, u, "QQQ")
		if err != nil {
			return err
		}
		if len(fresh.Alerts) != 0 {
			t.Fatal("unexpected delivery on reset")
		}
		for _, zone := range fresh.Zones {
			if zone.ID == id {
				t.Fatal("future zone visible")
			}
		}
		return nil
	})
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	db, err = openDB(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err = db.QueryRow("SELECT count(*) FROM deliveries").Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}
