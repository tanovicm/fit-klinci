package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/tanovicm/fit-klinci/internal/auth"
	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/settings"
	"github.com/tanovicm/fit-klinci/internal/store"
)

// ---------- prijava ----------

func (s *Server) loginForm(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "login", http.StatusOK, page{Title: "Prijava"})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	email := strings.TrimSpace(r.FormValue("email"))
	password := r.FormValue("password")
	if !s.loginLimiter.Allow(clientIP(r)) {
		s.render(w, r, "login", http.StatusTooManyRequests, page{Title: "Prijava",
			Error: "Previše pokušaja. Sačekajte 15 minuta pa pokušajte ponovo.", Data: email})
		return
	}
	id, err := auth.Authenticate(r.Context(), s.DB, email, password)
	if errors.Is(err, auth.ErrBadCredentials) {
		s.render(w, r, "login", http.StatusUnauthorized, page{Title: "Prijava", Error: err.Error(), Data: email})
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	tok, exp, err := auth.NewSession(r.Context(), s.DB, id)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: tok, Path: "/", Expires: exp,
		HttpOnly: true, Secure: s.SecureCookies || r.TLS != nil, SameSite: http.SameSiteLaxMode,
	})
	store.Audit(r.Context(), s.DB, email, "login", "admin", id, nil)
	http.Redirect(w, r, "/admin/termini", http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		auth.DeleteSession(r.Context(), s.DB, c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.SecureCookies || r.TLS != nil, SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, "/admin/prijava", http.StatusSeeOther)
}

func actor(r *http.Request) string {
	if a, ok := adminFrom(r.Context()); ok {
		return a.Email
	}
	return "?"
}

// ---------- termini ----------

type sessionView struct {
	ID         int64
	Time       string
	Status     string
	CapRegular int
	CapTrial   int // mesta za probni = ukupno − redovni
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
}

var dayNames = [...]string{"Nedelja", "Ponedeljak", "Utorak", "Sreda", "Četvrtak", "Petak", "Subota"}

func dateLabel(t time.Time) string { return t.In(schedule.Loc).Format("02.01.2006.") }

func dateTimeLabel(t time.Time) string {
	l := t.In(schedule.Loc)
	return fmt.Sprintf("%s %s u %s", strings.ToLower(dayNames[l.Weekday()]), l.Format("02.01."), l.Format("15:04"))
}

// parseWeek čita ?nedelja=2026-12-07 (bilo koji dan u nedelji); bez parametra – nedelja koja je na redu.
func (s *Server) parseWeek(r *http.Request, v string, st settings.Settings) (time.Time, error) {
	if v == "" {
		return schedule.DueWeek(s.Now(), st)
	}
	d, err := time.ParseInLocation("2006-01-02", v, schedule.Loc)
	if err != nil {
		return time.Time{}, errors.New("neispravan datum")
	}
	return schedule.WeekStart(d), nil
}

func (s *Server) weekPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	st, err := settings.Load(ctx, s.DB)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	ws, err := s.parseWeek(r, r.URL.Query().Get("nedelja"), st)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	list, err := schedule.ListWeek(ctx, s.DB, ws)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	gen, err := schedule.WeekGenerated(ctx, s.DB, ws)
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
		Window: fmt.Sprintf("Prijava za redovne: od %s do %s. Probni od %s.",
			dateTimeLabel(win.OpensAt), dateTimeLabel(win.ClosesAt), dateTimeLabel(win.TrialOpensAt)),
		Times: st.Times,
	}
	for _, x := range list {
		l := x.StartsAt.In(schedule.Loc)
		label := dayNames[l.Weekday()] + " " + l.Format("02.01.")
		if len(v.Days) == 0 || v.Days[len(v.Days)-1].Label != label {
			v.Days = append(v.Days, dayView{Label: label})
		}
		d := &v.Days[len(v.Days)-1]
		d.Sessions = append(d.Sessions, sessionView{
			ID: x.ID, Time: l.Format("15:04") + "–" + x.EndsAt.In(schedule.Loc).Format("15:04"),
			Status: x.Status, CapRegular: x.CapRegular, CapTrial: x.CapTotal - x.CapRegular,
		})
	}
	p := page{Title: "Termini", Active: "termini", Data: v}
	if n, err := strconv.Atoi(r.URL.Query().Get("novih")); err == nil {
		p.Flash = fmt.Sprintf("Generisanje završeno. Novih termina: %d.", n)
	}
	s.render(w, r, "week", http.StatusOK, p)
}

func (s *Server) generateWeek(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	st, err := settings.Load(ctx, s.DB)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	ws, err := s.parseWeek(r, r.FormValue("nedelja"), st)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	n, err := schedule.Generate(ctx, s.DB, ws, st, actor(r))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/admin/termini?nedelja=%s&novih=%d", ws.Format("2006-01-02"), n), http.StatusSeeOther)
}

func (s *Server) setSessionStatus(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	status := r.FormValue("status")
	if err := schedule.SetStatus(r.Context(), s.DB, id, status, actor(r)); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	code := "vracen"
	if status == "cancelled" {
		code = "otkazan"
	}
	http.Redirect(w, r, "/admin/termini?nedelja="+r.FormValue("nedelja")+"&ok="+code, http.StatusSeeOther)
}

func (s *Server) addSession(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	st, err := settings.Load(ctx, s.DB)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	day, err := time.ParseInLocation("2006-01-02", r.FormValue("datum"), schedule.Loc)
	if err != nil {
		http.Error(w, "Neispravan datum.", http.StatusBadRequest)
		return
	}
	if _, err := schedule.Add(ctx, s.DB, day, r.FormValue("vreme"), st, actor(r)); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/admin/termini?nedelja="+day.Format("2006-01-02")+"&ok=dodat", http.StatusSeeOther)
}

// ---------- podešavanja ----------

type settingsView struct {
	S        settings.Settings
	DaysSel  map[int]bool
	DayNames []struct {
		N    int
		Name string
	}
	TimesText string
}

func newSettingsView(st settings.Settings) settingsView {
	v := settingsView{S: st, DaysSel: map[int]bool{}, TimesText: strings.Join(st.Times, ", ")}
	for _, d := range st.Days {
		v.DaysSel[d] = true
	}
	for i := 1; i <= 7; i++ {
		v.DayNames = append(v.DayNames, struct {
			N    int
			Name string
		}{i, dayNames[i%7]})
	}
	return v
}

func (s *Server) settingsPage(w http.ResponseWriter, r *http.Request) {
	st, err := settings.Load(r.Context(), s.DB)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, "settings", http.StatusOK, page{Title: "Podešavanja", Active: "podesavanja", Data: newSettingsView(st)})
}

func (s *Server) saveSettings(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Neispravna forma.", http.StatusBadRequest)
		return
	}
	get := func(k string) string {
		if k == "schedule_days" {
			return strings.Join(r.PostForm["schedule_days"], ",")
		}
		return r.PostForm.Get(k)
	}
	st, err := settings.FromForm(get)
	if err != nil {
		// prikaži formu ponovo sa unetim vrednostima
		shown := st
		if shown.Days == nil && shown.Times == nil {
			shown, _ = settings.Load(r.Context(), s.DB)
		}
		s.render(w, r, "settings", http.StatusUnprocessableEntity, page{Title: "Podešavanja", Active: "podesavanja",
			Error: err.Error(), Data: newSettingsView(shown)})
		return
	}
	if err := settings.Save(r.Context(), s.DB, st); err != nil {
		s.serverError(w, r, err)
		return
	}
	store.Audit(r.Context(), s.DB, actor(r), "settings_update", "settings", 0, st)
	http.Redirect(w, r, "/admin/podesavanja?ok=podesavanja", http.StatusSeeOther)
}
