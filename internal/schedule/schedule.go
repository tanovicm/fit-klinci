// Package schedule creates the sessions and the booking window for one week.
//
// All calculations use the Europe/Belgrade time zone; the database stores UTC.
// Generation is idempotent: running it again never creates duplicate sessions and
// never brings back sessions an admin has cancelled.
//
// Layers: schedule.go has the pure time calculations (no database), Service (service.go)
// holds the rules, Repository (repository.go) runs the SQL, and the HTTP handlers
// live in internal/web.
package schedule

import (
	"time"
	_ "time/tzdata" // time zone works even on a server without a tz database

	"github.com/tanovicm/fit-klinci/internal/settings"
)

// Loc is the time zone the club works in.
var Loc = mustLoad("Europe/Belgrade")

func mustLoad(name string) *time.Location {
	l, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return l
}

// Session statuses.
const (
	StatusOpen      = "open"
	StatusCancelled = "cancelled"
)

// Slot is one planned session.
type Slot struct {
	Start, End time.Time // UTC
}

// Window is the booking window for one week.
type Window struct {
	WeekStart    time.Time // Monday 00:00 Belgrade time
	OpensAt      time.Time // UTC: the Sunday before that week, at OpenTime
	ClosesAt     time.Time // UTC: Monday of that week, at CloseTime
	TrialOpensAt time.Time // UTC: same as ClosesAt
}

// Session is a session row from the database.
type Session struct {
	ID         int64
	StartsAt   time.Time
	EndsAt     time.Time
	CapRegular int
	CapTotal   int
	Status     string
}

// WeekStart returns Monday 00:00 (Belgrade) of the week containing t.
func WeekStart(t time.Time) time.Time {
	l := t.In(Loc)
	offset := (int(l.Weekday()) + 6) % 7 // Mon=0 ... Sun=6
	return time.Date(l.Year(), l.Month(), l.Day()-offset, 0, 0, 0, 0, Loc)
}

// at returns the moment "day + HH:MM" in Belgrade time, as UTC.
func at(day time.Time, hhmm string) (time.Time, error) {
	h, m, err := settings.ParseHHMM(hhmm)
	if err != nil {
		return time.Time{}, err
	}
	d := day.In(Loc)
	return time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, Loc).UTC(), nil
}

// Plan computes the sessions and booking window for the week starting at weekStart (no database writes).
func Plan(weekStart time.Time, s settings.Settings) ([]Slot, Window, error) {
	ws := WeekStart(weekStart)
	var slots []Slot
	for _, d := range s.Days {
		l := ws.In(Loc)
		day := time.Date(l.Year(), l.Month(), l.Day()+d-1, 0, 0, 0, 0, Loc)
		for _, t := range s.Times {
			start, err := at(day, t)
			if err != nil {
				return nil, Window{}, err
			}
			slots = append(slots, Slot{Start: start, End: start.Add(time.Duration(s.SessionMinutes) * time.Minute)})
		}
	}
	l := ws.In(Loc)
	sunday := time.Date(l.Year(), l.Month(), l.Day()-1, 0, 0, 0, 0, Loc)
	opens, err := at(sunday, s.OpenTime)
	if err != nil {
		return nil, Window{}, err
	}
	closes, err := at(ws, s.CloseTime)
	if err != nil {
		return nil, Window{}, err
	}
	return slots, Window{WeekStart: ws, OpensAt: opens, ClosesAt: closes, TrialOpensAt: closes}, nil
}

// WeekKey is the Monday date stored as midnight UTC, so it is always written the same way
// (the week_windows.week_start column).
func WeekKey(ws time.Time) time.Time {
	l := ws.In(Loc)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC)
}

// DueWeek returns the week that should already be generated at time now:
// next week if Sunday OpenTime has passed, otherwise the current week.
func DueWeek(now time.Time, s settings.Settings) (time.Time, error) {
	next := WeekStart(now).AddDate(0, 0, 7)
	_, win, err := Plan(next, s)
	if err != nil {
		return time.Time{}, err
	}
	if !now.Before(win.OpensAt) {
		return next, nil
	}
	return WeekStart(now), nil
}
