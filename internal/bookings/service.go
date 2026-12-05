package bookings

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/tanovicm/fit-klinci/internal/apperr"
	"github.com/tanovicm/fit-klinci/internal/children"
	"github.com/tanovicm/fit-klinci/internal/packages"
	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/settings"
	"github.com/tanovicm/fit-klinci/internal/store"
	"github.com/tanovicm/fit-klinci/internal/text"
)

var (
	// ErrNotFound means the booking does not exist or belongs to another parent.
	ErrNotFound = apperr.New(text.BookingNotFound)
	// ErrTooLate means the booking can no longer be cancelled.
	ErrTooLate = apperr.New(text.BookingCancelTooLate)
)

// Service holds the booking rules.
type Service struct {
	db       *sql.DB
	repo     *Repository
	schedule *schedule.Service
	settings *settings.Service
	now      func() time.Time
}

// NewService creates the bookings service.
func NewService(db *sql.DB, sched *schedule.Service, st *settings.Service) *Service {
	return &Service{db: db, repo: NewRepository(db), schedule: sched, settings: st, now: time.Now}
}

// Week is one week of sessions with who is booked.
type Week struct {
	Start  time.Time // Monday 00:00 Belgrade
	Window schedule.Window
	Open   bool // booking for this week has opened
	Slots  []Slot
}

// BookingWeek returns the week parents can book now: next week after Sunday's
// opening time, otherwise the current week (spec 3.4, and booking stays open
// after Monday 10:00 while there are free spots).
func (s *Service) BookingWeek(ctx context.Context) (Week, error) {
	st, err := s.settings.Load(ctx)
	if err != nil {
		return Week{}, err
	}
	ws, err := schedule.DueWeek(s.now(), st)
	if err != nil {
		return Week{}, err
	}
	return s.Week(ctx, ws)
}

// Week returns the sessions of the week containing weekStart with their bookings.
func (s *Service) Week(ctx context.Context, weekStart time.Time) (Week, error) {
	ws := schedule.WeekStart(weekStart)
	w := Week{Start: ws}
	opens, ok, err := s.repo.WindowOpensAt(ctx, ws)
	if err != nil {
		return Week{}, err
	}
	w.Open = ok && !s.now().Before(opens)

	sessions, err := s.schedule.ListWeek(ctx, ws)
	if err != nil {
		return Week{}, err
	}
	from, to := ws.UTC(), ws.AddDate(0, 0, 7).UTC()
	kids, err := s.repo.KidsInRange(ctx, from, to)
	if err != nil {
		return Week{}, err
	}
	trials, err := s.repo.TrialsInRange(ctx, from, to)
	if err != nil {
		return Week{}, err
	}
	for _, sess := range sessions {
		w.Slots = append(w.Slots, Slot{Session: sess, Kids: kids[sess.ID], Trials: trials[sess.ID]})
	}
	return w, nil
}

// Book books a parent's child into the given sessions, one by one, and returns the
// result for each session. A failure for one session does not stop the others.
func (s *Service) Book(ctx context.Context, parentID, childID int64, sessionIDs []int64) ([]Result, error) {
	if _, err := children.NewRepository(s.db).GetForParent(ctx, childID, parentID); errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.New(text.ChildNotFound)
	} else if err != nil {
		return nil, err
	}
	results := make([]Result, 0, len(sessionIDs))
	for _, id := range sessionIDs {
		reason, err := s.bookOne(ctx, childID, id)
		if err != nil {
			return results, err
		}
		results = append(results, Result{SessionID: id, Reason: reason})
	}
	return results, nil
}

// bookOne books one session in its own transaction (spec 6.1). The database allows
// a single connection, so two parents can never take the same last spot.
func (s *Service) bookOne(ctx context.Context, childID, sessionID int64) (reason string, err error) {
	now := s.now().UTC()
	err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		repo := NewRepository(tx)
		sess, err := repo.Session(ctx, sessionID)
		if errors.Is(err, sql.ErrNoRows) {
			reason = ReasonNotFound
			return nil
		}
		if err != nil {
			return err
		}
		if sess.Status != schedule.StatusOpen {
			reason = ReasonCancelled
			return nil
		}
		if !now.Before(sess.StartsAt) {
			reason = ReasonPast
			return nil
		}
		opens, ok, err := repo.WindowOpensAt(ctx, schedule.WeekStart(sess.StartsAt))
		if err != nil {
			return err
		}
		if !ok || now.Before(opens) {
			reason = ReasonNotOpen
			return nil
		}
		if booked, err := repo.IsBooked(ctx, childID, sessionID); err != nil {
			return err
		} else if booked {
			reason = ReasonAlready
			return nil
		}
		regular, trials, err := repo.Counts(ctx, sessionID)
		if err != nil {
			return err
		}
		slot := Slot{Session: sess, Kids: make([]Kid, regular), Trials: trials}
		if slot.FreeRegular() <= 0 {
			reason = ReasonFull
			return nil
		}
		pkgs, err := packages.NewRepository(tx).ListByChild(ctx, childID)
		if err != nil {
			return err
		}
		pkg, ok := packages.PickFIFO(pkgs, sess.StartsAt)
		if !ok {
			reason = ReasonNoPackage
			return nil
		}
		id, err := repo.Insert(ctx, childID, sessionID, pkg.ID, now)
		if err != nil {
			return err
		}
		reason = ReasonOK
		return store.Audit(ctx, tx, "child:"+itoa(childID), "booking_create", "booking", id,
			map[string]any{"session_id": sessionID, "package_id": pkg.ID})
	})
	return reason, err
}

// Cancel cancels a parent's booking. It is allowed until midnight before the session day,
// and the session goes back to the package automatically (spec 6.3).
func (s *Service) Cancel(ctx context.Context, parentID, bookingID int64) error {
	now := s.now().UTC()
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		repo := NewRepository(tx)
		b, err := repo.Get(ctx, bookingID)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && (b.ParentID != parentID || b.Status != StatusBooked)) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if !CanCancel(b.StartsAt, now) {
			return ErrTooLate
		}
		if _, err := repo.Cancel(ctx, bookingID, now); err != nil {
			return err
		}
		return store.Audit(ctx, tx, "parent:"+itoa(parentID), "booking_cancel", "booking", bookingID, nil)
	})
}

// Upcoming returns a child's future bookings.
func (s *Service) Upcoming(ctx context.Context, childID int64) ([]Upcoming, error) {
	return s.repo.UpcomingForChild(ctx, childID, s.now().UTC())
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
