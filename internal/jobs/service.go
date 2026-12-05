// Package jobs runs the scheduled jobs from spec 8 (except creating sessions, which
// is in internal/schedule, and sending messages, which is in internal/notify):
// the coach's Viber text on Sunday, the weekly overview on Monday, and the daily
// reminders for parents. Every run is recorded in job_runs, so restarting the app
// never sends the same messages twice.
package jobs

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/tanovicm/fit-klinci/internal/bookings"
	"github.com/tanovicm/fit-klinci/internal/children"
	"github.com/tanovicm/fit-klinci/internal/notify"
	"github.com/tanovicm/fit-klinci/internal/packages"
	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/settings"
	"github.com/tanovicm/fit-klinci/internal/store"
	"github.com/tanovicm/fit-klinci/internal/text"
)

// Job names (stored in job_runs).
const (
	JobOpenWeek  = "open_week"
	JobCloseWeek = "close_week"
	JobReminders = "daily_reminders"
)

// ReminderHour is when daily reminders go out (Belgrade time).
const ReminderHour = 9

// late is how long after its time a weekly message is still worth sending
// (e.g. the app was down). Older ones are skipped.
const late = 12 * time.Hour

// Service runs the jobs.
type Service struct {
	db       *sql.DB
	repo     *Repository
	bookings *bookings.Service
	settings *settings.Service
	now      func() time.Time
	BaseURL  string // public address of the app, e.g. https://fitklinci.rs (for links in messages)

	// BackupDir is where the daily database copy goes; empty turns backups off.
	BackupDir string
}

// NewService creates the jobs service.
func NewService(db *sql.DB, b *bookings.Service, st *settings.Service, baseURL string) *Service {
	return &Service{db: db, repo: NewRepository(db), bookings: b, settings: st, now: time.Now,
		BaseURL: strings.TrimRight(baseURL, "/")}
}

// RunDue runs every job whose time has come. Call it every minute.
func (s *Service) RunDue(ctx context.Context) error {
	st, err := s.settings.Load(ctx)
	if err != nil {
		return err
	}
	now := s.now()
	for _, run := range []func(context.Context, settings.Settings, time.Time) error{
		s.openWeek, s.closeWeek, s.dailyReminders, s.backup,
	} {
		if err := run(ctx, st, now); err != nil {
			return err
		}
	}
	return nil
}

// once runs fn in a transaction if the job has not run for key yet.
func (s *Service) once(ctx context.Context, job, key string, now time.Time, fn func(tx *sql.Tx) error) error {
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		ok, err := NewRepository(tx).Claim(ctx, job, key, now.UTC())
		if err != nil || !ok {
			return err
		}
		return fn(tx)
	})
}

func (s *Service) link(path string) string {
	if s.BaseURL == "" {
		return ""
	}
	return s.BaseURL + path
}

// openWeek sends the coach the text for the parents' Viber group when booking opens (Sunday 20:00).
func (s *Service) openWeek(ctx context.Context, st settings.Settings, now time.Time) error {
	ws := schedule.WeekStart(now).AddDate(0, 0, 7)
	win, ok, err := s.repo.Window(ctx, ws)
	if err != nil || !ok || now.Before(win.OpensAt) || now.Sub(win.OpensAt) > late || st.AdminEmail == "" {
		return err
	}
	body := ViberText(win, s.link("/portal/book"))
	return s.once(ctx, JobOpenWeek, schedule.WeekKey(ws).Format("2006-01-02"), now, func(tx *sql.Tx) error {
		return notify.EnqueueAdmin(ctx, tx, st.AdminEmail, text.ViberSubject, body)
	})
}

// ViberText is the message the coach posts in the parents' Viber group.
func ViberText(win schedule.Window, link string) string {
	b := fmt.Sprintf(text.ViberBody, text.DateLabel(win.WeekStart.In(schedule.Loc)),
		text.When(win.ClosesAt.In(schedule.Loc)))
	if link != "" {
		b += "\n" + link
	}
	return b
}

// closeWeek sends the coach the week overview when regular booking closes (Monday 10:00).
func (s *Service) closeWeek(ctx context.Context, st settings.Settings, now time.Time) error {
	ws := schedule.WeekStart(now)
	win, ok, err := s.repo.Window(ctx, ws)
	if err != nil || !ok || now.Before(win.ClosesAt) || now.Sub(win.ClosesAt) > late || st.AdminEmail == "" {
		return err
	}
	week, err := s.bookings.Week(ctx, ws)
	if err != nil {
		return err
	}
	body := WeekOverview(week, st, s.link("/trial"))
	return s.once(ctx, JobCloseWeek, schedule.WeekKey(ws).Format("2006-01-02"), now, func(tx *sql.Tx) error {
		return notify.EnqueueAdmin(ctx, tx, st.AdminEmail,
			fmt.Sprintf(text.OverviewSubject, text.DateLabel(ws.In(schedule.Loc))), body)
	})
}

// WeekOverview lists every session with the booked kids, birth years and age warnings.
func WeekOverview(w bookings.Week, st settings.Settings, trialLink string) string {
	var b strings.Builder
	warnings := 0
	for _, sl := range w.Slots {
		when := text.When(sl.StartsAt.In(schedule.Loc))
		if sl.Status != schedule.StatusOpen {
			fmt.Fprintf(&b, text.OverviewCancelled+"\n", when)
			continue
		}
		fmt.Fprintf(&b, text.OverviewLine, when, len(sl.Kids), sl.CapRegular, sl.Trials)
		if y := sl.YearsLabel(); y != "" {
			b.WriteString(" · " + y)
		}
		if sl.AgeGapTooBig(st.AgeGapWarn) {
			b.WriteString(" · " + text.OverviewAgeWarning)
			warnings++
		}
		b.WriteString("\n")
		if names := sl.SortedNames(); len(names) > 0 {
			b.WriteString("   " + strings.Join(names, ", ") + "\n")
		}
	}
	if len(w.Slots) == 0 {
		b.WriteString(text.OverviewEmpty + "\n")
	}
	if warnings > 0 {
		fmt.Fprintf(&b, "\n"+text.OverviewWarnings+"\n", warnings, st.AgeGapWarn)
	}
	b.WriteString("\n" + text.OverviewTrialOpen)
	if trialLink != "" {
		b.WriteString(" " + trialLink)
	}
	return b.String()
}

// dailyReminders runs once a day from 09:00: on the 25th a reminder to buy next month's
// package, on the 1st and 7th a note about sessions that expire on the valid day (spec 3.7).
func (s *Service) dailyReminders(ctx context.Context, st settings.Settings, now time.Time) error {
	l := now.In(schedule.Loc)
	if l.Hour() < ReminderHour {
		return nil
	}
	day := l.Day()
	if day != 25 && day != 1 && day != 7 {
		return nil
	}
	return s.once(ctx, JobReminders, l.Format("2006-01-02"), now, func(tx *sql.Tx) error {
		repo := NewRepository(tx)
		if day == 25 {
			next := packages.MonthKey(time.Date(l.Year(), l.Month()+1, 1, 12, 0, 0, 0, schedule.Loc))
			list, err := repo.WithoutOrder(ctx, next)
			if err != nil {
				return err
			}
			for _, c := range list {
				body := fmt.Sprintf(text.BuyReminderBody, first(c.ChildName), text.MonthLabel(next), s.link("/portal"))
				if err := notify.Enqueue(ctx, tx, notify.Message{To: packages.Recipient(c),
					Subject: text.BuyReminderSubject, Body: strings.TrimSpace(body)}, st.NotifyParents); err != nil {
					return err
				}
			}
			return nil
		}
		prev := packages.MonthKey(time.Date(l.Year(), l.Month()-1, 15, 12, 0, 0, 0, schedule.Loc))
		list, err := repo.ExpiringFrom(ctx, prev, now.UTC())
		if err != nil {
			return err
		}
		for _, e := range list {
			body := fmt.Sprintf(text.ExpiringBody, first(e.ChildName), e.Left,
				text.DateLabel(e.ValidUntil.In(schedule.Loc)), s.link("/portal/book"))
			if err := notify.Enqueue(ctx, tx, notify.Message{To: packages.Recipient(e.Contact),
				Subject: text.ExpiringSubject, Body: strings.TrimSpace(body)}, st.NotifyParents); err != nil {
				return err
			}
		}
		return nil
	})
}

func first(full string) string { return children.Child{FullName: full}.FirstName() }

// Backups (spec 8: every day at 03:00).
const (
	BackupHour = 3
	BackupKeep = 14 // daily copies to keep
)

// backup writes a copy of the database once a day from 03:00 and keeps the last
// BackupKeep copies. The file for the day is the record that it ran.
func (s *Service) backup(ctx context.Context, _ settings.Settings, now time.Time) error {
	l := now.In(schedule.Loc)
	if s.BackupDir == "" || l.Hour() < BackupHour {
		return nil
	}
	name := filepath.Join(s.BackupDir, "fitklinci-"+l.Format("2006-01-02")+".db")
	if _, err := os.Stat(name); err == nil {
		return nil
	}
	if err := os.MkdirAll(s.BackupDir, 0o700); err != nil {
		return err
	}
	tmp := name + ".tmp"
	os.Remove(tmp)
	// VACUUM INTO writes a consistent copy while the app keeps running.
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, tmp); err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	if err := os.Rename(tmp, name); err != nil {
		return err
	}
	slog.Info("database backup written", "file", name)
	old, err := filepath.Glob(filepath.Join(s.BackupDir, "fitklinci-*.db"))
	if err != nil {
		return err
	}
	sort.Strings(old)
	for len(old) > BackupKeep {
		if err := os.Remove(old[0]); err != nil {
			return err
		}
		old = old[1:]
	}
	return nil
}
