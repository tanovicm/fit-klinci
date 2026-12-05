// Package store otvara SQLite bazu i pokreće migracije.
package store

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"fmt"
	"time"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite" // čist Go SQLite drajver, bez CGO
)

//go:embed migrations/*.sql
var migrations embed.FS

// Open otvara bazu na datoj putanji (":memory:" za testove) i primenjuje migracije.
func Open(path string) (*sql.DB, error) {
	dsn := "file:" + path + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_time_format=sqlite"
	if path != ":memory:" {
		dsn += "&_pragma=journal_mode(WAL)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// Jedna konekcija: svi upisi idu redom, pa dve istovremene prijave
	// ne mogu da zauzmu isto poslednje mesto. Za ovaj obim je više nego dovoljno.
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	if err := Migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// Migrate dovodi šemu na poslednju verziju.
func Migrate(db *sql.DB) error {
	goose.SetBaseFS(migrations)
	goose.SetLogger(goose.NopLogger())
	if err := goose.SetDialect("sqlite3"); err != nil {
		return err
	}
	if err := goose.Up(db, "migrations"); err != nil {
		return fmt.Errorf("migracije: %w", err)
	}
	return nil
}

// Execer je zajednički interfejs za *sql.DB i *sql.Tx.
type Execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// Audit upisuje stavku u audit_log.
func Audit(ctx context.Context, db Execer, actor, action, entity string, entityID int64, data any) error {
	var raw []byte
	if data != nil {
		var err error
		if raw, err = json.Marshal(data); err != nil {
			return err
		}
	}
	var id any
	if entityID != 0 {
		id = entityID
	}
	_, err := db.ExecContext(ctx,
		`INSERT INTO audit_log (actor, action, entity, entity_id, data, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		actor, action, entity, id, string(raw), time.Now().UTC())
	return err
}
