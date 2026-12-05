package trials

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/tanovicm/fit-klinci/internal/apperr"
	"github.com/tanovicm/fit-klinci/internal/bookings"
	"github.com/tanovicm/fit-klinci/internal/children"
	"github.com/tanovicm/fit-klinci/internal/notify"
	"github.com/tanovicm/fit-klinci/internal/parents"
	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/settings"
	"github.com/tanovicm/fit-klinci/internal/store"
	"github.com/tanovicm/fit-klinci/internal/text"
)

// User-facing errors.
var (
	ErrHadTrial     = apperr.New(text.TrialAlreadyHad)
	ErrEnrolled     = apperr.New(text.TrialAlreadyEnrolled)
	ErrNotAvailable = apperr.New(text.TrialNotAvailable)
	ErrNotFound     = apperr.New(text.TrialNotFound)
)

// Flags the coach can set on a trial.
const (
	FlagAttended = "attended"
	FlagEnrolled = "enrolled"
)

// Service holds the trial rules.
type Service struct {
	db       *sql.DB
	repo     *Repository
	bookings *bookings.Service
	settings *settings.Service
	now      func() time.Time
}

// NewService creates the trials service.
func NewService(db *sql.DB, b *bookings.Service, st *settings.Service) *Service {
	return &Service{db: db, repo: NewRepository(db), bookings: b, settings: st, now: time.Now}
}

// Available returns the sessions with a free trial spot that can be booked now:
// sessions of the current week that have not started, after trial booking has
// opened (Monday 10:00, spec 3.4).
func (s *Service) Available(ctx context.Context) ([]Option, error) {
	now := s.now()
	ws := schedule.WeekStart(now)
	opens, ok, err := s.repo.TrialOpensAt(ctx, ws)
	if err != nil || !ok || now.Before(opens) {
		return nil, err
	}
	week, err := s.bookings.Week(ctx, ws)
	if err != nil {
		return nil, err
	}
	var list []Option
	for _, sl := range week.Slots {
		free := sl.FreeTrial()
		if sl.Status != schedule.StatusOpen || !now.Before(sl.StartsAt) || free <= 0 {
			continue
		}
		list = append(list, Option{SessionID: sl.ID, StartsAt: sl.StartsAt, EndsAt: sl.EndsAt,
			Free: free, Years: sl.YearsLabel()})
	}
	return list, nil
}

// NextOpening returns when trial booking opens next, if it is not open now
// (used to tell parents when to come back). ok is false if it is unknown.
func (s *Service) NextOpening(ctx context.Context) (time.Time, bool, error) {
	now := s.now()
	for _, ws := range []time.Time{schedule.WeekStart(now), schedule.WeekStart(now).AddDate(0, 0, 7)} {
		t, ok, err := s.repo.TrialOpensAt(ctx, ws)
		if err != nil {
			return time.Time{}, false, err
		}
		if ok && now.Before(t) {
			return t, true, nil
		}
	}
	return time.Time{}, false, nil
}

// Book books a trial. Each child can have only one trial, recognised by the
// parent's phone and the birth year (spec 13.4 answer).
func (s *Service) Book(ctx context.Context, q Request) (Trial, error) {
	now := s.now()
	if err := q.Validate(now); err != nil {
		return Trial{}, err
	}
	st, err := s.settings.Load(ctx)
	if err != nil {
		return Trial{}, err
	}
	var t Trial
	err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		repo := NewRepository(tx)
		if had, err := repo.HadTrial(ctx, q.Phone, q.BirthYear); err != nil {
			return err
		} else if had {
			return ErrHadTrial
		}
		if enrolled, err := repo.IsEnrolled(ctx, q.Phone, q.BirthYear); err != nil {
			return err
		} else if enrolled {
			return ErrEnrolled
		}
		brepo := bookings.NewRepository(tx)
		sess, err := brepo.Session(ctx, q.SessionID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotAvailable
		}
		if err != nil {
			return err
		}
		opens, ok, err := repo.TrialOpensAt(ctx, schedule.WeekStart(sess.StartsAt))
		if err != nil {
			return err
		}
		if sess.Status != schedule.StatusOpen || !now.Before(sess.StartsAt) || !ok || now.Before(opens) {
			return ErrNotAvailable
		}
		regular, trials, err := brepo.Counts(ctx, sess.ID)
		if err != nil {
			return err
		}
		if (bookings.Slot{Session: sess, Kids: make([]bookings.Kid, regular), Trials: trials}).FreeTrial() <= 0 {
			return ErrNotAvailable
		}
		id, err := repo.Insert(ctx, q, now.UTC())
		if err != nil {
			return err
		}
		t = Trial{ID: id, SessionID: sess.ID, StartsAt: sess.StartsAt, EndsAt: sess.EndsAt,
			ChildName: q.ChildName, BirthYear: q.BirthYear, ParentName: q.ParentName,
			Phone: q.Phone, Email: q.Email, CreatedAt: now.UTC()}
		if err := store.Audit(ctx, tx, "trial:"+q.Phone, "trial_create", "trial", id,
			map[string]any{"session_id": sess.ID}); err != nil {
			return err
		}
		return enqueueMessages(ctx, tx, t, st)
	})
	return t, err
}

// enqueueMessages queues the confirmation for the parent and the notice for the coach.
func enqueueMessages(ctx context.Context, tx store.DBTX, t Trial, st settings.Settings) error {
	when := text.When(t.StartsAt.In(schedule.Loc))
	first := children.Child{FullName: t.ChildName}.FirstName()
	parent := notify.Message{
		To:      notify.RecipientFor(0, notify.ChannelEmail, t.Email, t.Phone),
		Subject: text.TrialSubject,
		Body:    fmt.Sprintf(text.TrialBody, first, when),
	}
	if err := notify.Enqueue(ctx, tx, parent, st.NotifyParents); err != nil {
		return err
	}
	if st.AdminEmail == "" {
		return nil
	}
	admin := notify.Message{
		To:      notify.Recipient{Channel: notify.ChannelEmail, Address: st.AdminEmail},
		Subject: text.TrialAdminSubject,
		Body: fmt.Sprintf(text.TrialAdminBody, t.ChildName, strconv.Itoa(t.BirthYear), when,
			t.ParentName, parents.DisplayPhone(t.Phone)),
	}
	return notify.Enqueue(ctx, tx, admin, true)
}

// Recent returns trials from the last 60 days and all upcoming ones, newest first.
func (s *Service) Recent(ctx context.Context) ([]Trial, error) {
	return s.repo.ListFrom(ctx, s.now().AddDate(0, 0, -60).UTC())
}

// SetFlag marks a trial as attended or enrolled (or clears it).
func (s *Service) SetFlag(ctx context.Context, id int64, flag string, value bool, actor string) error {
	if flag != FlagAttended && flag != FlagEnrolled {
		return ErrNotFound
	}
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		found, err := NewRepository(tx).SetFlag(ctx, id, flag, value)
		if err != nil {
			return err
		}
		if !found {
			return ErrNotFound
		}
		return store.Audit(ctx, tx, actor, "trial_"+flag, "trial", id, map[string]any{"value": value})
	})
}
