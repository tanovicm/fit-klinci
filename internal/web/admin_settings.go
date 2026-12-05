package web

import (
	"net/http"
	"strings"

	"github.com/tanovicm/fit-klinci/internal/settings"
	"github.com/tanovicm/fit-klinci/internal/text"
)

// Settings page handlers.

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
	st, err := s.Settings.Load(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, "settings", http.StatusOK, page{Title: text.TitleSettings, Active: "settings", Data: newSettingsView(st)})
}

func (s *Server) saveSettings(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, text.InvalidForm, http.StatusBadRequest)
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
		// show the form again with the values that were entered
		shown := st
		if shown.Days == nil && shown.Times == nil {
			shown, _ = s.Settings.Load(r.Context())
		}
		s.render(w, r, "settings", http.StatusUnprocessableEntity, page{Title: text.TitleSettings, Active: "settings",
			Error: err.Error(), Data: newSettingsView(shown)})
		return
	}
	if err := s.Settings.Save(r.Context(), st, actor(r)); err != nil {
		s.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, "/admin/settings?ok=settings_saved", http.StatusSeeOther)
}
