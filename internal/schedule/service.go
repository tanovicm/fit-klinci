package schedule

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/tanovicm/fit-klinci/internal/settings"
	"github.com/tanovicm/fit-klinci/internal/store"
	"github.com/tanovicm/fit-klinci/internal/text"
)

// ErrExists means a session already exists at that time.
var ErrExists = errors.New(text.SessionExists)

// Service holds the rules for creating and changing sessions.
type Service struct {
	db       *sql.DB
	repo     *Repository
	settings *settings.Service
}

// NewService creates the schedule service.
func NewService(db *sql.DB, st *settings.Service) *Service {
	return &Service{db: db, repo: NewRepository(db), settings: st}
}

// Generate stores the sessions and booking window for the given week. It returns the number of new sessions.
func (s *Service) Generate(ctx context.Context, weekStart time.Time, st settings.Settings, actor string) (int, error) {
	slots, win, err := Plan(weekStart, st)
	if err != nil {
		return 0, err
	}
	created := 0
	err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		created = 0
		repo := NewRepository(tx)
		if err := repo.InsertWindow(ctx, win); err != nil {
			return err
		}
		for _, sl := range slots {
			_, ok, err := repo.InsertSession(ctx, sl.Start, sl.End, st.CapRegular, st.CapTotal)
			if err != nil {
				return err
			}
			if ok {
				created++
			}
		}
		return store.Audit(ctx, tx, actor, "generate_week", "week", 0,
			map[string]any{"week_start": win.WeekStart.Format("2006-01-02"), "created": created})
	})
	if err != nil {
		return 0, err
	}
	return created, nil
}

// WeekGenerated reports whether the week was already generated (a booking window exists).
func (s *Service) WeekGenerated(ctx context.Context, weekStart time.Time) (bool, error) {
	return s.repo.WindowExists(ctx, WeekStart(weekStart))
}

// EnsureDue generates the due week if it is not generated yet.
// It runs every minute and at startup, so it catches up even if the server was down on Sunday evening.
func (s *Service) EnsureDue(ctx context.Context, now time.Time) (weekStart time.Time, created int, err error) {
	st, err := s.settings.Load(ctx)
	if err != nil {
		return time.Time{}, 0, err
	}
	ws, err := DueWeek(now, st)
	if err != nil {
		return time.Time{}, 0, err
	}
	done, err := s.WeekGenerated(ctx, ws)
	if err != nil || done {
		return ws, 0, err
	}
	n, err := s.Generate(ctx, ws, st, "system")
	return ws, n, err
}

// ListWeek returns all sessions of the week, ordered by time.
func (s *Service) ListWeek(ctx context.Context, weekStart time.Time) ([]Session, error) {
	ws := WeekStart(weekStart)
	return s.repo.ListSessions(ctx, ws.UTC(), ws.AddDate(0, 0, 7).UTC())
}

// SetStatus opens or cancels a single session.
func (s *Service) SetStatus(ctx context.Context, id int64, status, actor string) error {
	if status != StatusOpen && status != StatusCancelled {
		return errors.New(text.UnknownSessionStat)
	}
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		repo := NewRepository(tx)
		found, err := repo.SetSessionStatus(ctx, id, status)
		if err != nil {
			return err
		}
		if !found {
			return errors.New(text.SessionNotFound)
		}
		// When the coach cancels a session, the booked kids get the session back in
		// their package (agreed rule; validity is not extended). Reopening does not
		// restore the bookings.
		var cancelled int
		if status == StatusCancelled {
			if cancelled, err = repo.CancelBookings(ctx, id, time.Now().UTC()); err != nil {
				return err
			}
		}
		return store.Audit(ctx, tx, actor, "session_"+status, "session", id,
			map[string]any{"bookings_cancelled": cancelled})
	})
}

// Add adds a single extra session (e.g. a make-up session).
func (s *Service) Add(ctx context.Context, day time.Time, hhmm string, st settings.Settings, actor string) (int64, error) {
	start, err := at(day, hhmm)
	if err != nil {
		return 0, err
	}
	var id int64
	err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		newID, ok, err := NewRepository(tx).InsertSession(ctx, start,
			start.Add(time.Duration(st.SessionMinutes)*time.Minute), st.CapRegular, st.CapTotal)
		if err != nil {
			return err
		}
		if !ok {
			return ErrExists
		}
		id = newID
		return store.Audit(ctx, tx, actor, "session_add", "session", id, nil)
	})
	return id, err
}
