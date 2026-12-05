package web

import (
	"database/sql"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

func get(t *testing.T, c *http.Client, u string) (*http.Response, string) {
	t.Helper()
	resp, err := c.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func postBody(t *testing.T, c *http.Client, u string, form url.Values) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", u, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func enrollForm(phone string) url.Values {
	month := time.Now().Format("2006-01")
	return url.Values{
		"child_name": {"Mia Anić"}, "birth_year": {"2019"},
		"parent_name": {"Ana Anić"}, "phone": {phone}, "channel": {"sms"},
		"month": {month}, "size": {"8"}, "consent": {"1"},
	}
}

var codeRe = regexp.MustCompile(`\b(\d{6})\b`)

// lastMessage returns the newest queued notification body sent to a phone.
func lastMessage(t *testing.T, db *sql.DB, phone string) string {
	t.Helper()
	var body string
	if err := db.QueryRow(`SELECT body FROM notifications WHERE to_addr = ? ORDER BY id DESC LIMIT 1`, phone).Scan(&body); err != nil {
		t.Fatal(err)
	}
	return body
}

func TestParentFlow(t *testing.T) {
	ts, admin, _, db := setupDB(t)
	jar, _ := cookiejar.New(nil)
	parent := &http.Client{Jar: jar}

	// 1. Enrollment shows the payment details.
	resp, body := postBody(t, parent, ts.URL+"/enroll", enrollForm("064 123 4567"))
	if resp.StatusCode != 200 || !strings.Contains(body, "8.000 din") || !strings.Contains(body, "Mia") {
		t.Fatalf("enroll: %d\n%s", resp.StatusCode, body)
	}
	// The same phone cannot enroll twice.
	if resp, _ := postBody(t, parent, ts.URL+"/enroll", enrollForm("0641234567")); resp.StatusCode != http.StatusConflict {
		t.Errorf("duplicate phone: status %d", resp.StatusCode)
	}
	// Missing consent is shown as a form error.
	f := enrollForm("065 999 8888")
	f.Del("consent")
	if resp, _ := postBody(t, parent, ts.URL+"/enroll", f); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("no consent: status %d", resp.StatusCode)
	}

	// 2. The portal needs a login.
	if resp, _ := get(t, parent, ts.URL+"/portal"); resp.Request.URL.Path != "/login" {
		t.Errorf("portal without login ended at %s", resp.Request.URL.Path)
	}

	// 3. Login with a one-time code. Read the code from the notification queue.
	postBody(t, parent, ts.URL+"/login", url.Values{"phone": {"+381 64 123 4567"}})
	code := codeRe.FindString(lastMessage(t, db, "641234567"))
	if code != "000000" {
		if resp, _ := postBody(t, parent, ts.URL+"/login/verify", url.Values{"phone": {"0641234567"}, "code": {"000000"}}); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("wrong code: status %d", resp.StatusCode)
		}
	}
	resp, body = postBody(t, parent, ts.URL+"/login/verify", url.Values{"phone": {"0641234567"}, "code": {code}})
	if resp.Request.URL.Path != "/portal" || !strings.Contains(body, "Mia") || strings.Contains(body, "Anić") {
		t.Fatalf("login: %s\n%s", resp.Request.URL.Path, body)
	}
	if !strings.Contains(body, "čeka uplatu") || !strings.Contains(body, "Preostalo termina: <strong>0</strong>") {
		t.Errorf("portal before payment:\n%s", body)
	}

	// 4. Admin confirms the payment.
	post(t, admin, ts.URL+"/admin/login", url.Values{"email": {"coach@example.com"}, "password": {"secret-password-123"}})
	_, body = get(t, admin, ts.URL+"/admin/payments")
	if !strings.Contains(body, "Mia Anić") || !strings.Contains(body, "8.000 din") {
		t.Fatalf("payments page:\n%s", body)
	}
	if r := post(t, admin, ts.URL+"/admin/packages/1/paid", nil); r.Request.URL.Query().Get("ok") != "package_paid" {
		t.Errorf("mark paid: %s", r.Request.URL)
	}
	if r := post(t, admin, ts.URL+"/admin/packages/1/paid", nil); r.StatusCode != http.StatusBadRequest {
		t.Errorf("paying twice: status %d", r.StatusCode)
	}
	_, body = get(t, parent, ts.URL+"/portal")
	if !strings.Contains(body, "Preostalo termina: <strong>8</strong>") {
		t.Errorf("portal after payment:\n%s", body)
	}

	// 5. Add a second child and buy a package for it.
	postBody(t, parent, ts.URL+"/portal/children/new", url.Values{"child_name": {"Luka Anić"}, "birth_year": {"2017"}})
	resp, body = postBody(t, parent, ts.URL+"/portal/packages/new",
		url.Values{"child": {"2"}, "month": {time.Now().Format("2006-01")}, "size": {"4"}})
	if resp.StatusCode != 200 || !strings.Contains(body, "4.000 din") || !strings.Contains(body, "Luka") {
		t.Fatalf("buy package: %d\n%s", resp.StatusCode, body)
	}

	// 6. Another parent cannot buy a package for someone else's child.
	jar2, _ := cookiejar.New(nil)
	other := &http.Client{Jar: jar2}
	postBody(t, other, ts.URL+"/enroll", enrollForm("065 111 2222"))
	postBody(t, other, ts.URL+"/login", url.Values{"phone": {"065 111 2222"}})
	postBody(t, other, ts.URL+"/login/verify", url.Values{"phone": {"0651112222"}, "code": {codeRe.FindString(lastMessage(t, db, "651112222"))}})
	if resp, _ := postBody(t, other, ts.URL+"/portal/packages/new",
		url.Values{"child": {"1"}, "month": {time.Now().Format("2006-01")}, "size": {"4"}}); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("buying for another parent's child: status %d", resp.StatusCode)
	}
}

func TestRepeatOrderAndCancel(t *testing.T) {
	ts, admin, _, db := setupDB(t)
	jar, _ := cookiejar.New(nil)
	parent := &http.Client{Jar: jar}
	postBody(t, parent, ts.URL+"/enroll", enrollForm("064 123 4567"))
	postBody(t, parent, ts.URL+"/login", url.Values{"phone": {"0641234567"}})
	postBody(t, parent, ts.URL+"/login/verify", url.Values{"phone": {"0641234567"}, "code": {codeRe.FindString(lastMessage(t, db, "641234567"))}})

	next := time.Now().AddDate(0, 1, 0).Format("2006-01")
	order := url.Values{"child": {"1"}, "month": {next}, "size": {"16"}}

	// Ordering redirects to the package page, so a refresh does not order again.
	resp, body := postBody(t, parent, ts.URL+"/portal/packages/new", order)
	if resp.Request.URL.Path != "/portal/packages/2" || !strings.Contains(body, "16.000 din") {
		t.Fatalf("order: %s\n%s", resp.Request.URL.Path, body)
	}
	// The same order again right away (double click, back + resubmit) returns the first one.
	resp, _ = postBody(t, parent, ts.URL+"/portal/packages/new", order)
	if resp.Request.URL.Path != "/portal/packages/2" {
		t.Errorf("repeat order created a new package: %s", resp.Request.URL.Path)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM packages WHERE status <> 'cancelled'`).Scan(&n)
	if n != 2 {
		t.Errorf("packages = %d, want 2 (enrollment + one order)", n)
	}

	// Another parent cannot see or cancel this package.
	jar2, _ := cookiejar.New(nil)
	other := &http.Client{Jar: jar2}
	postBody(t, other, ts.URL+"/enroll", enrollForm("065 111 2222"))
	postBody(t, other, ts.URL+"/login", url.Values{"phone": {"0651112222"}})
	postBody(t, other, ts.URL+"/login/verify", url.Values{"phone": {"0651112222"}, "code": {codeRe.FindString(lastMessage(t, db, "651112222"))}})
	if resp, _ := get(t, other, ts.URL+"/portal/packages/2"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("other parent sees package: %d", resp.StatusCode)
	}
	if resp, _ := postBody(t, other, ts.URL+"/portal/packages/2/cancel", nil); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("other parent cancels package: %d", resp.StatusCode)
	}

	// The parent cancels their own pending package.
	resp, _ = postBody(t, parent, ts.URL+"/portal/packages/2/cancel", nil)
	if resp.Request.URL.Query().Get("ok") != "package_canceled" {
		t.Errorf("cancel: %s", resp.Request.URL)
	}
	// The admin cancels the enrollment package from the payments page.
	post(t, admin, ts.URL+"/admin/login", url.Values{"email": {"coach@example.com"}, "password": {"secret-password-123"}})
	if r := post(t, admin, ts.URL+"/admin/packages/1/cancel", nil); r.Request.URL.Query().Get("ok") != "package_canceled" {
		t.Errorf("admin cancel: %s", r.Request.URL)
	}
	// A cancelled package can no longer be paid.
	if r := post(t, admin, ts.URL+"/admin/packages/1/paid", nil); r.StatusCode != http.StatusBadRequest {
		t.Errorf("paying a cancelled package: %d", r.StatusCode)
	}
}
