package web

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/tanovicm/fit-klinci/internal/auth"
	"github.com/tanovicm/fit-klinci/internal/bookings"
	"github.com/tanovicm/fit-klinci/internal/packages"
	"github.com/tanovicm/fit-klinci/internal/parents"
	"github.com/tanovicm/fit-klinci/internal/reports"
	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/settings"
	"github.com/tanovicm/fit-klinci/internal/store"
	"github.com/tanovicm/fit-klinci/internal/trials"
)

func setup(t *testing.T) (*httptest.Server, *http.Client, *Server) {
	t.Helper()
	ts, c, s, _ := setupDB(t)
	return ts, c, s
}

func setupDB(t *testing.T) (*httptest.Server, *http.Client, *Server, *sql.DB) {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	authSvc := auth.NewService(db)
	if err := authSvc.CreateOrUpdateAdmin(context.Background(), "coach@example.com", "secret-password-123"); err != nil {
		t.Fatal(err)
	}
	settingsSvc := settings.NewService(db)
	scheduleSvc := schedule.NewService(db, settingsSvc)
	bookingsSvc := bookings.NewService(db, scheduleSvc, settingsSvc)
	s, err := New(Services{
		Auth:     authSvc,
		Trials:   trials.NewService(db, bookingsSvc, settingsSvc),
		Reports:  reports.NewService(db),
		Settings: settingsSvc,
		Schedule: scheduleSvc,
		Bookings: bookingsSvc,
		Parents:  parents.NewService(db, settingsSvc),
		Packages: packages.NewService(db, settingsSvc),
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	jar, _ := cookiejar.New(nil)
	return ts, &http.Client{Jar: jar}, s, db
}

func post(t *testing.T, c *http.Client, u string, form url.Values) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("POST", u, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

func TestAdminRequiresLogin(t *testing.T) {
	ts, c, _ := setup(t)
	resp, err := c.Get(ts.URL + "/admin/settings")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Request.URL.Path != "/admin/login" {
		t.Errorf("without login it should redirect to login, but ended at %s", resp.Request.URL.Path)
	}
}

func TestLoginAndSettings(t *testing.T) {
	ts, c, s := setup(t)

	if r := post(t, c, ts.URL+"/admin/login", url.Values{"email": {"coach@example.com"}, "password": {"wrong"}}); r.StatusCode != http.StatusUnauthorized {
		t.Errorf("wrong password: status %d", r.StatusCode)
	}
	r := post(t, c, ts.URL+"/admin/login", url.Values{"email": {"Coach@Example.com"}, "password": {"secret-password-123"}})
	if r.Request.URL.Path != "/admin/sessions" || r.StatusCode != 200 {
		t.Fatalf("login: %d %s", r.StatusCode, r.Request.URL.Path)
	}

	form := url.Values{
		"price_per_session": {"1200"}, "cap_regular": {"4"}, "cap_total": {"6"}, "valid_day": {"10"},
		"schedule_days": {"1", "3", "5"}, "schedule_times": {"17:00, 16:00"}, "session_minutes": {"50"},
		"open_time": {"19:00"}, "close_time": {"09:00"}, "age_gap_warn": {"2"}, "payment_details": {"Account 123"},
	}
	r = post(t, c, ts.URL+"/admin/settings", form)
	if r.StatusCode != 200 || r.Request.URL.Query().Get("ok") != "settings_saved" {
		t.Fatalf("saving settings: %d %s", r.StatusCode, r.Request.URL)
	}
	st, err := s.Settings.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.PricePerSession != 1200 || st.CapTotal != 6 || len(st.Days) != 3 || st.Times[0] != "16:00" || st.NotifyParents {
		t.Errorf("saved: %+v", st)
	}

	// invalid: more regular spots than total
	form.Set("cap_regular", "9")
	if r := post(t, c, ts.URL+"/admin/settings", form); r.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("invalid settings: status %d", r.StatusCode)
	}

	// generate a week through the admin page
	r = post(t, c, ts.URL+"/admin/sessions/generate", url.Values{"week": {"2026-12-07"}})
	if r.Request.URL.Query().Get("created") != "6" {
		t.Errorf("generate: %s", r.Request.URL)
	}
}

func TestCrossOriginPostBlocked(t *testing.T) {
	ts, c, _ := setup(t)
	req, _ := http.NewRequest("POST", ts.URL+"/admin/login", strings.NewReader("email=a&password=b"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("a cross-site POST must be rejected, status %d", resp.StatusCode)
	}
}
