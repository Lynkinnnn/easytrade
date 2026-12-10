package main

import (
	"database/sql"

	_ "modernc.org/sqlite"
)

const schema = `
PRAGMA journal_mode=WAL;
PRAGMA foreign_keys=ON;
PRAGMA busy_timeout=4000;
CREATE TABLE IF NOT EXISTS reference_prices(symbol TEXT PRIMARY KEY,asof INTEGER NOT NULL,body TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS users(id INTEGER PRIMARY KEY,name TEXT NOT NULL,role TEXT NOT NULL,invite TEXT UNIQUE);
CREATE TABLE IF NOT EXISTS password_accounts(user_id INTEGER PRIMARY KEY REFERENCES users(id),username TEXT NOT NULL UNIQUE,salt BLOB NOT NULL,verifier BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS level_subs(user_id INTEGER NOT NULL REFERENCES users(id),symbol TEXT NOT NULL,since INTEGER NOT NULL,PRIMARY KEY(user_id,symbol));
CREATE TABLE IF NOT EXISTS level_alerts(id INTEGER PRIMARY KEY,user_id INTEGER NOT NULL REFERENCES users(id),symbol TEXT NOT NULL,day INTEGER NOT NULL,kind TEXT NOT NULL,level REAL NOT NULL,extreme REAL NOT NULL,asof INTEGER NOT NULL,UNIQUE(user_id,symbol,day,kind));
CREATE TABLE IF NOT EXISTS zone_alerts(id INTEGER PRIMARY KEY,user_id INTEGER NOT NULL REFERENCES users(id),symbol TEXT NOT NULL,day INTEGER NOT NULL,zone_key TEXT NOT NULL,kind TEXT NOT NULL,body TEXT NOT NULL,price REAL NOT NULL,asof INTEGER NOT NULL,UNIQUE(user_id,symbol,day,zone_key,kind));
CREATE TABLE IF NOT EXISTS sessions(token TEXT PRIMARY KEY,user_id INTEGER NOT NULL REFERENCES users(id),expires INTEGER NOT NULL);
`

func openDB(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(schema + decisionSchema + macroSchema); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}
func transaction(db *sql.DB, f func(*sql.Tx) error) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

type User struct {
	ID         int64
	Name, Role string
	Username   string `json:",omitempty"`
	NeedsSetup bool   `json:",omitempty"`
}
