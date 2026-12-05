package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/tanovicm/fit-klinci/internal/apperr"
	"github.com/tanovicm/fit-klinci/internal/children"
	"github.com/tanovicm/fit-klinci/internal/parents"
	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/text"
	"github.com/tanovicm/fit-klinci/internal/trials"
)

// Trial sessions: the public form (spec 4.3) and the coach's list.

type trialOption struct {
	ID       int64
	Label    string
	Free     int
	Years    string
	Selected bool
}

type trialFormView struct {
	Form     trials.Request
	BirthStr string
	MinYear  int
	MaxYear  int
	Options  []trialOption
	OpensAt  string // when trial booking opens next, if nothing is available now
}

func (s *Server) trialView(r *http.Request, q trials.Request) (trialFormView, error) {
	ctx := r.Context()
	y := s.Now().Year()
	v := trialFormView{Form: q, MinYear: y - 18, MaxYear: y - 2}
	if q.BirthYear != 0 {
		v.BirthStr = strconv.Itoa(q.BirthYear)
	}
	opts, err := s.Trials.Available(ctx)
	if err != nil {
		return v, err
	}
	for _, o := range opts {
		v.Options = append(v.Options, trialOption{ID: o.SessionID, Label: sessionLabel(o.StartsAt, o.EndsAt),
			Free: o.Free, Years: o.Years, Selected: o.SessionID == q.SessionID})
	}
	if len(v.Options) == 0 {
		if t, ok, err := s.Trials.NextOpening(ctx); err != nil {
			return v, err
		} else if ok {
			v.OpensAt = text.When(t.In(schedule.Loc))
		}
	}
	return v, nil
}

func (s *Server) trialForm(w http.ResponseWriter, r *http.Request) {
	v, err := s.trialView(r, trials.Request{})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, "trial", http.StatusOK, page{Title: text.TitleTrial, Data: v})
}

type trialBookedView struct {
	Child string
	When  string
}

func (s *Server) bookTrial(w http.ResponseWriter, r *http.Request) {
	birthYear, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("birth_year")))
	sessionID, _ := strconv.ParseInt(r.FormValue("session"), 10, 64)
	q := trials.Request{
		ChildName:  r.FormValue("child_name"),
		BirthYear:  birthYear,
		ParentName: r.FormValue("parent_name"),
		Phone:      r.FormValue("phone"),
		Email:      r.FormValue("email"),
		SessionID:  sessionID,
		Consent:    r.FormValue("consent") == "1",
	}
	shown := q // keep the phone as typed if the form is shown again
	status, msg := 0, ""
	var t trials.Trial
	var err error
	if !s.formLimiter.Allow(clientIP(r)) {
		status, msg = http.StatusTooManyRequests, text.TooManyAttempts
	} else if t, err = s.Trials.Book(r.Context(), q); err != nil {
		if !apperr.IsUser(err) {
			s.serverError(w, r, err)
			return
		}
		status, msg = http.StatusUnprocessableEntity, err.Error()
		if errors.Is(err, trials.ErrNotAvailable) {
			shown.SessionID = 0
		}
	}
	if status != 0 {
		v, err := s.trialView(r, shown)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		s.render(w, r, "trial", status, page{Title: text.TitleTrial, Error: msg, Data: v})
		return
	}
	// The confirmation page only shows data, so showing it again on refresh would
	// re-submit the form: the "once per child" rule then stops a second trial.
	s.render(w, r, "trial_booked", http.StatusOK, page{Title: text.TitleTrialBooked, Data: trialBookedView{
		Child: children.Child{FullName: t.ChildName}.FirstName(), When: text.When(t.StartsAt.In(schedule.Loc))}})
}

type trialRow struct {
	ID                 int64
	When               string
	Child, Parent      string
	Phone, Email       string
	BirthYear          int
	Attended, Enrolled bool
	Upcoming           bool
}

type trialsView struct {
	Rows  []trialRow
	Stats trials.Stats
}

func (s *Server) trialsPage(w http.ResponseWriter, r *http.Request) {
	list, err := s.Trials.Recent(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	now := s.Now()
	v := trialsView{Stats: trials.StatsOf(list, now)}
	for _, t := range list {
		v.Rows = append(v.Rows, trialRow{ID: t.ID, When: sessionLabel(t.StartsAt, t.EndsAt),
			Child: t.ChildName, BirthYear: t.BirthYear, Parent: t.ParentName,
			Phone: parents.DisplayPhone(t.Phone), Email: t.Email,
			Attended: t.Attended, Enrolled: t.Enrolled, Upcoming: t.StartsAt.After(now)})
	}
	s.render(w, r, "admin_trials", http.StatusOK, page{Title: text.TitleAdminTrials, Active: "trials", Data: v})
}

func (s *Server) setTrialFlag(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	err = s.Trials.SetFlag(r.Context(), id, chi.URLParam(r, "flag"), r.FormValue("value") == "1", actor(r))
	if errors.Is(err, trials.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, "/admin/trials?ok=trial_saved", http.StatusSeeOther)
}
