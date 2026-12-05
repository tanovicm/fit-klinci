package web

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/tanovicm/fit-klinci/internal/apperr"
	"github.com/tanovicm/fit-klinci/internal/bookings"
	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/settings"
	"github.com/tanovicm/fit-klinci/internal/text"
)

// Sessions page handlers.

type sessionView struct {
	ID         int64
	Time       string
	Status     string
	CapRegular int
	CapTrial   int // trial spots = total − regular
	Booked     int
	Trials     int
	Names      []string
	Kids       []kidView
	Years      string
	AgeWarn    bool // birth years differ more than the setting allows
	Started    bool // attendance can be marked
}

type kidView struct {
	BookingID int64
	Name      string
	BirthYear int
	Status    string // booked, attended, no_show
}

type childOption struct {
	ID    int64
	Label string
}

type dayView struct {
	Label    string
	Sessions []sessionView
}

type weekView struct {
	WeekParam  string
	Label      string
	Prev, Next string
	Generated  bool
	Window     string
	Days       []dayView
	Times      []string
	Children   []childOption // active children, for adding a kid to a session
}

var dayNames = text.DayNames

func dateLabel(t time.Time) string { return t.In(schedule.Loc).Format("02.01.2006.") }

func dateTimeLabel(t time.Time) string {
	l := t.In(schedule.Loc)
	return fmt.Sprintf(text.DateTimeAt, strings.ToLower(dayNames[l.Weekday()]), l.Format("02.01."), l.Format("15:04"))
}

// parseWeek reads ?week=2026-12-07 (any day of the week); without it, the week that is due.
func (s *Server) parseWeek(r *http.Request, v string, st settings.Settings) (time.Time, error) {
	if v == "" {
		return schedule.DueWeek(s.Now(), st)
	}
	d, err := time.ParseInLocation("2006-01-02", v, schedule.Loc)
	if err != nil {
		return time.Time{}, errors.New(text.InvalidDate)
	}
	return schedule.WeekStart(d), nil
}

func (s *Server) weekPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	st, err := s.Settings.Load(ctx)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	ws, err := s.parseWeek(r, r.URL.Query().Get("week"), st)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	week, err := s.Bookings.Week(ctx, ws)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	gen, err := s.Schedule.WeekGenerated(ctx, ws)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	_, win, err := schedule.Plan(ws, st)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	end := ws.AddDate(0, 0, 6)
	v := weekView{
		WeekParam: ws.Format("2006-01-02"),
		Label:     fmt.Sprintf("%s – %s", dateLabel(ws), dateLabel(end)),
		Prev:      ws.AddDate(0, 0, -7).Format("2006-01-02"),
		Next:      ws.AddDate(0, 0, 7).Format("2006-01-02"),
		Generated: gen,
		Window: fmt.Sprintf(text.BookingWindow,
			dateTimeLabel(win.OpensAt), dateTimeLabel(win.ClosesAt), dateTimeLabel(win.TrialOpensAt)),
		Times: st.Times,
	}
	members, err := s.Parents.Members(ctx)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	for _, m := range members {
		if m.Active {
			v.Children = append(v.Children, childOption{ID: m.ChildID, Label: fmt.Sprintf("%s (%d)", m.ChildName, m.BirthYear)})
		}
	}
	now := s.Now()
	for _, x := range week.Slots {
		l := x.StartsAt.In(schedule.Loc)
		label := dayNames[l.Weekday()] + " " + l.Format("02.01.")
		if len(v.Days) == 0 || v.Days[len(v.Days)-1].Label != label {
			v.Days = append(v.Days, dayView{Label: label})
		}
		d := &v.Days[len(v.Days)-1]
		sv := sessionView{
			ID: x.ID, Time: l.Format("15:04") + "–" + x.EndsAt.In(schedule.Loc).Format("15:04"),
			Status: x.Status, CapRegular: x.CapRegular, CapTrial: x.CapTotal - x.CapRegular,
			Booked: len(x.Kids), Trials: x.Trials, Names: x.SortedNames(), Years: x.YearsLabel(),
			AgeWarn: x.AgeGapTooBig(st.AgeGapWarn), Started: !now.Before(x.StartsAt),
		}
		for _, k := range x.Kids {
			sv.Kids = append(sv.Kids, kidView{BookingID: k.BookingID, Name: k.Name, BirthYear: k.BirthYear, Status: k.Status})
		}
		sort.Slice(sv.Kids, func(i, j int) bool { return sv.Kids[i].Name < sv.Kids[j].Name })
		d.Sessions = append(d.Sessions, sv)
	}
	p := page{Title: text.TitleSessions, Active: "sessions", Data: v}
	if n, err := strconv.Atoi(r.URL.Query().Get("created")); err == nil {
		p.Flash = fmt.Sprintf(text.FlashGenerated, n)
	}
	if reason := r.URL.Query().Get("fail"); reason != "" {
		p.Error = text.AdminBookFailed + text.BookingReasons[reason]
	}
	s.render(w, r, "week", http.StatusOK, p)
}

func (s *Server) generateWeek(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	st, err := s.Settings.Load(ctx)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	ws, err := s.parseWeek(r, r.FormValue("week"), st)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	n, err := s.Schedule.Generate(ctx, ws, st, actor(r))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/admin/sessions?week=%s&created=%d", ws.Format("2006-01-02"), n), http.StatusSeeOther)
}

func (s *Server) setSessionStatus(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	status := r.FormValue("status")
	if err := s.Schedule.SetStatus(r.Context(), id, status, actor(r)); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	code := "session_reopened"
	if status == schedule.StatusCancelled {
		code = "session_canceled"
	}
	http.Redirect(w, r, "/admin/sessions?week="+r.FormValue("week")+"&ok="+code, http.StatusSeeOther)
}

func (s *Server) addSession(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	st, err := s.Settings.Load(ctx)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	day, err := time.ParseInLocation("2006-01-02", r.FormValue("date"), schedule.Loc)
	if err != nil {
		http.Error(w, text.InvalidDate, http.StatusBadRequest)
		return
	}
	if _, err := s.Schedule.Add(ctx, day, r.FormValue("time"), st, actor(r)); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/admin/sessions?week="+day.Format("2006-01-02")+"&ok=session_added", http.StatusSeeOther)
}

// adminBook adds a child to a session (coach).
func (s *Server) adminBook(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	child, err2 := strconv.ParseInt(r.FormValue("child"), 10, 64)
	if err != nil || err2 != nil {
		http.Error(w, text.InvalidForm, http.StatusBadRequest)
		return
	}
	reason, err := s.Bookings.AdminBook(r.Context(), child, id)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	back := "/admin/sessions?week=" + r.FormValue("week")
	if reason != bookings.ReasonOK {
		http.Redirect(w, r, back+"&fail="+reason, http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, back+"&ok=kid_added", http.StatusSeeOther)
}

// adminBooking removes a child from a session or marks attendance (coach).
func (s *Server) adminBooking(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ok := "kid_removed"
	switch chi.URLParam(r, "action") {
	case "cancel":
		err = s.Bookings.AdminCancel(r.Context(), id, actor(r))
	case "attendance":
		err, ok = s.Bookings.SetAttendance(r.Context(), id, r.FormValue("status"), actor(r)), "attendance_saved"
	default:
		http.NotFound(w, r)
		return
	}
	if apperr.IsUser(err) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, "/admin/sessions?week="+r.FormValue("week")+"&ok="+ok, http.StatusSeeOther)
}
