package settings

import (
	"context"

	"github.com/tanovicm/fit-klinci/internal/store"
)

// Repository is the database layer for settings. It only runs SQL.
type Repository struct {
	db store.DBTX
}

// NewRepository creates a repository on a database or a transaction.
func NewRepository(db store.DBTX) *Repository { return &Repository{db: db} }

// All returns every stored setting as key → value.
func (r *Repository) All(ctx context.Context) (map[string]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	kv := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		kv[k] = v
	}
	return kv, rows.Err()
}

// Set stores one setting, replacing any previous value.
func (r *Repository) Set(ctx context.Context, key, value string) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO settings (key, value) VALUES (?, ?)
		 ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}
