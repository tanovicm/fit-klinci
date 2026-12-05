package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/tanovicm/fit-klinci/internal/apperr"
	"github.com/tanovicm/fit-klinci/internal/bookings"
	"github.com/tanovicm/fit-klinci/internal/children"
	"github.com/tanovicm/fit-klinci/internal/packages"
	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/text"
)

// Session booking for parents: the weekly calendar, booking and cancelling.

type slotView struct {
	ID    int64
	Time  string
	Free  int
	Years string
	State string // "free", "mine", "full", "past", "cancelled", "closed"
	Label string // text shown for states other than "free"
}

type bookDay struct {
	Label string
	Slots []slotView
}

type bookedView struct {
	ID        int64
	When      string
	CanCancel bool
}

type resultView struct {
	When string
	OK   bool
	Text string
}

type bookView struct {
	Children []option // tabs, Value is the child id
	ChildID  int64
	Name     string
	Balance  int
	Week     string
	Open     bool
	OpensAt  string
	Days     []bookDay
	Booked   []bookedView
	Results  []resultView
	Any      bool // at least one session can be chosen
}

// sessionLabel formats a session like "Utorak 08.12. 17:00–17:45" in Belgrade time.
func sessionLabel(start, end time.Time) string {
	l := start.In(schedule.Loc)
	return fmt.Sprintf("%s %s %s–%s", text.DayNames[l.Weekday()], l.Format("02.01."), l.Format("15:04"),
		end.In(schedule.Loc).Format("15:04"))
}

// pickChild returns the child chosen with ?child=, or the first child.
func pickChild(kids []children.Child, id int64) (children.Child, bool) {
	for _, c := range kids {
		if c.ID == id {
			return c, true
		}
	}
	if len(kids) > 0 && id == 0 {
		return kids[0], true
	}
	return children.Child{}, false
}

func (s *Server) bookPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	parent, _ := parentFrom(ctx)
	kids, err := s.Parents.Children(ctx, parent.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	id, _ := strconv.ParseInt(r.URL.Query().Get("child"), 10, 64)
	child, ok := pickChild(kids, id)
	if !ok {
		http.Redirect(w, r, "/portal", http.StatusSeeOther)
		return
	}
	now := s.Now()

	pkgs, err := s.Packages.ListByChild(ctx, child.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	week, err := s.Bookings.BookingWeek(ctx)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	st, err := s.Settings.Load(ctx)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	_, win, err := schedule.Plan(week.Start, st)
	if err != nil {
		s.serverError(w, r, err)
		return
	}

	v := bookView{ChildID: child.ID, Name: child.FirstName(), Balance: packages.Balance(pkgs, now), Open: week.Open,
		Week:    dateLabel(week.Start) + " – " + dateLabel(week.Start.AddDate(0, 0, 6)),
		OpensAt: dateTimeLabel(win.OpensAt)}
	for _, c := range kids {
		v.Children = append(v.Children, option{Value: strconv.FormatInt(c.ID, 10), Label: c.FirstName(), Selected: c.ID == child.ID})
	}
	labels := map[int64]string{}
	for _, sl := range week.Slots {
		l := sl.StartsAt.In(schedule.Loc)
		labels[sl.ID] = sessionLabel(sl.StartsAt, sl.EndsAt)
		if !now.Before(endOfDay(sl.StartsAt)) {
			continue // days that are over are not shown
		}
		dayLabel := text.DayNames[l.Weekday()] + " " + l.Format("02.01.")
		if len(v.Days) == 0 || v.Days[len(v.Days)-1].Label != dayLabel {
			v.Days = append(v.Days, bookDay{Label: dayLabel})
		}
		sv := slotView{ID: sl.ID, Time: l.Format("15:04"), Free: sl.FreeRegular(), Years: sl.YearsLabel()}
		_, mine := sl.Has(child.ID)
		switch {
		case mine:
			sv.State, sv.Label = "mine", text.SlotMine
		case sl.Status == schedule.StatusCancelled:
			sv.State, sv.Label = "cancelled", text.SlotCancelled
		case !now.Before(sl.StartsAt):
			sv.State, sv.Label = "past", text.SlotPast
		case sv.Free == 0:
			sv.State, sv.Label = "full", text.SlotFull
		case !week.Open:
			sv.State, sv.Label = "closed", ""
		default:
			sv.State = "free"
			v.Any = true
		}
		d := &v.Days[len(v.Days)-1]
		d.Slots = append(d.Slots, sv)
	}

	// The whole week is over (e.g. Saturday): show when booking for the next week opens instead.
	if len(week.Slots) == 0 || !now.Before(week.Slots[len(week.Slots)-1].StartsAt) {
		next := week.Start.AddDate(0, 0, 7)
		if _, nextWin, err := schedule.Plan(next, st); err == nil {
			v.Days, v.Any, v.Open = nil, false, false
			v.Week = dateLabel(next) + " – " + dateLabel(next.AddDate(0, 0, 6))
			v.OpensAt = dateTimeLabel(nextWin.OpensAt)
		}
	}

	up, err := s.Bookings.Upcoming(ctx, child.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	for _, b := range up {
		v.Booked = append(v.Booked, bookedView{ID: b.ID, When: sessionLabel(b.StartsAt, b.EndsAt),
			CanCancel: bookings.CanCancel(b.StartsAt, now)})
	}

	// Results of the last booking, passed in the URL as r=12.ok,13.full
	for _, part := range strings.Split(r.URL.Query().Get("r"), ",") {
		idStr, reason, found := strings.Cut(part, ".")
		sid, err := strconv.ParseInt(idStr, 10, 64)
		if !found || err != nil {
			continue
		}
		when := labels[sid]
		if when == "" {
			when = "#" + idStr
		}
		rv := resultView{When: when, OK: reason == bookings.ReasonOK, Text: text.BookingBooked}
		if !rv.OK {
			rv.Text = text.BookingReasons[reason]
		}
		v.Results = append(v.Results, rv)
	}

	s.render(w, r, "book", http.StatusOK, page{Title: text.TitleBook, Active: "book", Data: v})
}

func (s *Server) book(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	parent, _ := parentFrom(ctx)
	if err := r.ParseForm(); err != nil {
		http.Error(w, text.InvalidForm, http.StatusBadRequest)
		return
	}
	childID, _ := strconv.ParseInt(r.PostForm.Get("child"), 10, 64)
	back := "/portal/book?child=" + strconv.FormatInt(childID, 10)
	var ids []int64
	for _, v := range r.PostForm["session"] {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	results, err := s.Bookings.Book(ctx, parent.ID, childID, ids)
	if apperr.IsUser(err) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	parts := make([]string, len(results))
	for i, res := range results {
		parts[i] = strconv.FormatInt(res.SessionID, 10) + "." + res.Reason
	}
	// Redirect, so refreshing the page does not book again.
	http.Redirect(w, r, back+"&r="+url.QueryEscape(strings.Join(parts, ",")), http.StatusSeeOther)
}

func (s *Server) cancelBooking(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	parent, _ := parentFrom(ctx)
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	err := s.Bookings.Cancel(ctx, parent.ID, id)
	if errors.Is(err, bookings.ErrNotFound) || errors.Is(err, bookings.ErrTooLate) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, "/portal/book?child="+r.FormValue("child")+"&ok=booking_canceled", http.StatusSeeOther)
}

// endOfDay returns midnight after t's day, Belgrade time.
func endOfDay(t time.Time) time.Time {
	l := t.In(schedule.Loc)
	return time.Date(l.Year(), l.Month(), l.Day()+1, 0, 0, 0, 0, schedule.Loc)
}
