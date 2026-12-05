package web

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/tanovicm/fit-klinci/internal/auth"
	"github.com/tanovicm/fit-klinci/internal/settings"
	"github.com/tanovicm/fit-klinci/internal/store"
)

func setup(t *testing.T) (*httptest.Server, *http.Client, *Server) {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := auth.CreateOrUpdateAdmin(context.Background(), db, "trener@example.com", "tajna-lozinka-123"); err != nil {
		t.Fatal(err)
	}
	s, err := New(db, false)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	jar, _ := cookiejar.New(nil)
	return ts, &http.Client{Jar: jar}, s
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
	resp, err := c.Get(ts.URL + "/admin/podesavanja")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Request.URL.Path != "/admin/prijava" {
		t.Errorf("bez prijave treba preusmeriti na prijavu, a završeno na %s", resp.Request.URL.Path)
	}
}

func TestLoginAndSettings(t *testing.T) {
	ts, c, s := setup(t)

	if r := post(t, c, ts.URL+"/admin/prijava", url.Values{"email": {"trener@example.com"}, "password": {"pogresna"}}); r.StatusCode != http.StatusUnauthorized {
		t.Errorf("pogrešna lozinka: status %d", r.StatusCode)
	}
	r := post(t, c, ts.URL+"/admin/prijava", url.Values{"email": {"Trener@Example.com"}, "password": {"tajna-lozinka-123"}})
	if r.Request.URL.Path != "/admin/termini" || r.StatusCode != 200 {
		t.Fatalf("prijava: %d %s", r.StatusCode, r.Request.URL.Path)
	}

	form := url.Values{
		"price_per_session": {"1200"}, "cap_regular": {"4"}, "cap_total": {"6"}, "valid_day": {"10"},
		"schedule_days": {"1", "3", "5"}, "schedule_times": {"17:00, 16:00"}, "session_minutes": {"50"},
		"open_time": {"19:00"}, "close_time": {"09:00"}, "age_gap_warn": {"2"}, "payment_details": {"Račun 123"},
	}
	r = post(t, c, ts.URL+"/admin/podesavanja", form)
	if r.StatusCode != 200 || r.Request.URL.Query().Get("ok") != "podesavanja" {
		t.Fatalf("čuvanje podešavanja: %d %s", r.StatusCode, r.Request.URL)
	}
	st, err := settings.Load(context.Background(), s.DB)
	if err != nil {
		t.Fatal(err)
	}
	if st.PricePerSession != 1200 || st.CapTotal != 6 || len(st.Days) != 3 || st.Times[0] != "16:00" || st.NotifyParents {
		t.Errorf("sačuvano: %+v", st)
	}

	// neispravno: više redovnih nego ukupno
	form.Set("cap_regular", "9")
	if r := post(t, c, ts.URL+"/admin/podesavanja", form); r.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("neispravna podešavanja: status %d", r.StatusCode)
	}

	// generisanje nedelje preko admina
	r = post(t, c, ts.URL+"/admin/termini/generisi", url.Values{"nedelja": {"2026-12-07"}})
	if r.Request.URL.Query().Get("novih") != "6" {
		t.Errorf("generisanje: %s", r.Request.URL)
	}
}

func TestCrossOriginPostBlocked(t *testing.T) {
	ts, c, _ := setup(t)
	req, _ := http.NewRequest("POST", ts.URL+"/admin/prijava", strings.NewReader("email=a&password=b"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("POST sa drugog sajta mora biti odbijen, status %d", resp.StatusCode)
	}
}
