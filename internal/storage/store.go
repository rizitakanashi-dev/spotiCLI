package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct{ db *sql.DB }

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	f.Close()
	if err = os.Chmod(path, 0600); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000;
 CREATE TABLE IF NOT EXISTS cache (key TEXT PRIMARY KEY, body BLOB NOT NULL, expires INTEGER NOT NULL);
 CREATE TABLE IF NOT EXISTS queue (id TEXT PRIMARY KEY, body BLOB NOT NULL, updated INTEGER NOT NULL);
 CREATE TABLE IF NOT EXISTS history (id INTEGER PRIMARY KEY AUTOINCREMENT, title TEXT NOT NULL, detail TEXT NOT NULL, created INTEGER NOT NULL);`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}
func (s *Store) Close() error { return s.db.Close() }
func (s *Store) GetCache(ctx context.Context, key string) ([]byte, bool) {
	var b []byte
	err := s.db.QueryRowContext(ctx, "SELECT body FROM cache WHERE key=? AND expires>?", key, time.Now().Unix()).Scan(&b)
	return b, err == nil
}
func (s *Store) PutCache(ctx context.Context, key string, b []byte, ttl time.Duration) error {
	_, err := s.db.ExecContext(ctx, "INSERT OR REPLACE INTO cache VALUES (?,?,?)", key, b, time.Now().Add(ttl).Unix())
	return err
}
func (s *Store) Save(ctx context.Context, id string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "INSERT INTO queue(id,body,updated) VALUES (?,?,?) ON CONFLICT(id) DO UPDATE SET body=excluded.body", id, b, time.Now().UnixNano())
	return err
}
func (s *Store) Delete(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM queue WHERE id=?", id)
	return err
}
func (s *Store) Load(ctx context.Context) ([][]byte, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT body FROM queue ORDER BY updated,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][]byte
	for rows.Next() {
		var b []byte
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

type Activity struct {
	Title   string
	Detail  string
	Created time.Time
}

func (s *Store) Record(ctx context.Context, title, detail string) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO history(title,detail,created) VALUES(?,?,?)", title, detail, time.Now().Unix())
	return err
}
func (s *Store) Recent(ctx context.Context) ([]Activity, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT title,detail,created FROM history ORDER BY id DESC LIMIT 5")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Activity{}
	for rows.Next() {
		var a Activity
		var t int64
		if err := rows.Scan(&a.Title, &a.Detail, &t); err != nil {
			return nil, err
		}
		a.Created = time.Unix(t, 0)
		out = append(out, a)
	}
	return out, rows.Err()
}
