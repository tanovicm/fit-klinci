package settings

import (
	"context"
	"database/sql"

	"github.com/tanovicm/fit-klinci/internal/store"
)

// Service loads and saves settings.
type Service struct {
	db   *sql.DB
	repo *Repository
}

// NewService creates the settings service.
func NewService(db *sql.DB) *Service {
	return &Service{db: db, repo: NewRepository(db)}
}

// Load reads the settings; keys missing from the database get their default values.
func (s *Service) Load(ctx context.Context) (Settings, error) {
	kv, err := s.repo.All(ctx)
	if err != nil {
		return Settings{}, err
	}
	st := Defaults()
	if err := st.apply(kv); err != nil {
		return Settings{}, err
	}
	return st, nil
}

// Save validates and stores all settings, and records who changed them.
func (s *Service) Save(ctx context.Context, st Settings, actor string) error {
	if err := st.Validate(); err != nil {
		return err
	}
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		repo := NewRepository(tx)
		for k, v := range st.toMap() {
			if err := repo.Set(ctx, k, v); err != nil {
				return err
			}
		}
		return store.Audit(ctx, tx, actor, "settings_update", "settings", 0, st)
	})
}
