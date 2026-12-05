package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/tanovicm/fit-klinci/internal/apperr"
	"github.com/tanovicm/fit-klinci/internal/children"
	"github.com/tanovicm/fit-klinci/internal/notify"
	"github.com/tanovicm/fit-klinci/internal/packages"
	"github.com/tanovicm/fit-klinci/internal/parents"
	"github.com/tanovicm/fit-klinci/internal/settings"
	"github.com/tanovicm/fit-klinci/internal/text"
)

// Public pages: the enrollment form and parent login with a one-time code.

// option is one choice in a select or radio list.
type option struct {
	Value, Label string
	Selected     bool
}

// packageChoice holds the month and size options of a package form.
type packageChoice struct {
	Months []option
	Sizes  []option
}

func (s *Server) packageChoice(st settings.Settings, month string, size int) packageChoice {
	var c packageChoice
	for i, m := range packages.MonthOptions(s.Now()) {
		v := m.Format("2006-01")
		c.Months = append(c.Months, option{Value: v, Label: text.MonthLabel(m), Selected: v == month || (month == "" && i == 0)})
	}
	for _, n := range packages.Sizes {
		c.Sizes = append(c.Sizes, option{
			Value:    strconv.Itoa(n),
			Label:    strconv.Itoa(n) + " termina – " + text.RSD(n*st.PricePerSession),
			Selected: n == size || (size == 0 && n == 8),
		})
	}
	return c
}

// parseMonth reads "2026-12" from a form.
func parseMonth(v string) time.Time {
	t, err := time.Parse("2006-01", v)
	if err != nil {
		return time.Time{}
	}
	// Middle of the month, so the Belgrade/UTC difference can never move it to another month.
	return t.AddDate(0, 0, 14)
}

// paymentView is shown after ordering a package.
type paymentView struct {
	ID        int64
	Child     string
	Size      int
	Month     string
	Amount    string
	Details   string
	Reference string
	NewParent bool // just enrolled: also explain how to log in
	Pending   bool // still waiting for payment: the parent can cancel it
}

func newPaymentView(p packages.Package, childFirstName string, st settings.Settings) paymentView {
	return paymentView{
		ID: p.ID, Child: childFirstName, Size: p.Size, Month: text.MonthLabel(p.Month), Amount: text.RSD(p.Amount),
		Details: st.PaymentDetails, Reference: packages.PaymentReference(p),
	}
}

type enrollView struct {
	Form     parents.Enrollment
	Month    string
	Choice   packageChoice
	MinYear  int
	MaxYear  int
	SMS      bool
	BirthStr string
}

func (s *Server) enrollView(st settings.Settings, e parents.Enrollment, month string) enrollView {
	y := s.Now().Year()
	v := enrollView{Form: e, Month: month, Choice: s.packageChoice(st, month, e.Size),
		MinYear: y - 18, MaxYear: y - 2, SMS: e.Channel != notify.ChannelEmail}
	if e.BirthYear != 0 {
		v.BirthStr = strconv.Itoa(e.BirthYear)
	}
	return v
}

func (s *Server) enrollForm(w http.ResponseWriter, r *http.Request) {
	st, err := s.Settings.Load(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, "enroll", http.StatusOK, page{Title: text.TitleEnroll, Data: s.enrollView(st, parents.Enrollment{}, "")})
}

func (s *Server) enroll(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	st, err := s.Settings.Load(ctx)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	birthYear, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("birth_year")))
	size, _ := strconv.Atoi(r.FormValue("size"))
	month := r.FormValue("month")
	e := parents.Enrollment{
		ParentName: r.FormValue("parent_name"),
		Phone:      r.FormValue("phone"),
		Email:      r.FormValue("email"),
		Channel:    r.FormValue("channel"),
		Consent:    r.FormValue("consent") == "1",
		ChildName:  r.FormValue("child_name"),
		BirthYear:  birthYear,
		Month:      parseMonth(month),
		Size:       size,
	}
	if !s.formLimiter.Allow(clientIP(r)) {
		s.render(w, r, "enroll", http.StatusTooManyRequests, page{Title: text.TitleEnroll,
			Error: text.TooManyAttempts, Data: s.enrollView(st, e, month)})
		return
	}
	shown := e // keep the phone as typed if the form is shown again
	pkg, err := s.Parents.Enroll(ctx, e)
	if err != nil {
		var status int
		switch {
		case errors.Is(err, parents.ErrPhoneTaken):
			status = http.StatusConflict
		case apperr.IsUser(err):
			status = http.StatusUnprocessableEntity
		default:
			s.serverError(w, r, err)
			return
		}
		s.render(w, r, "enroll", status, page{Title: text.TitleEnroll, Error: err.Error(), Data: s.enrollView(st, shown, month)})
		return
	}
	v := newPaymentView(pkg, children.Child{FullName: e.ChildName}.FirstName(), st)
	v.NewParent = true
	s.render(w, r, "payment_info", http.StatusOK, page{Title: text.TitleEnrolled, Data: v})
}

type codeView struct {
	Phone string
}

func (s *Server) parentLoginForm(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "parent_login", http.StatusOK, page{Title: text.TitleParentLogin})
}

func (s *Server) parentRequestCode(w http.ResponseWriter, r *http.Request) {
	phone := strings.TrimSpace(r.FormValue("phone"))
	if !s.codeLimiter.Allow(clientIP(r)) {
		s.render(w, r, "parent_login", http.StatusTooManyRequests, page{Title: text.TitleParentLogin,
			Error: text.TooManyAttempts, Data: phone})
		return
	}
	if err := s.Parents.RequestCode(r.Context(), phone); err != nil {
		if parents.NormalizePhone(phone) == "" {
			s.render(w, r, "parent_login", http.StatusUnprocessableEntity, page{Title: text.TitleParentLogin,
				Error: err.Error(), Data: phone})
			return
		}
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, "parent_code", http.StatusOK, page{Title: text.TitleEnterCode, Flash: text.LoginCodeSent,
		Data: codeView{Phone: phone}})
}

func (s *Server) parentVerifyCode(w http.ResponseWriter, r *http.Request) {
	phone := strings.TrimSpace(r.FormValue("phone"))
	code := strings.TrimSpace(r.FormValue("code"))
	if !s.codeLimiter.Allow(clientIP(r)) {
		s.render(w, r, "parent_code", http.StatusTooManyRequests, page{Title: text.TitleEnterCode,
			Error: text.TooManyAttempts, Data: codeView{Phone: phone}})
		return
	}
	tok, exp, err := s.Parents.VerifyCode(r.Context(), phone, code)
	if errors.Is(err, parents.ErrBadCode) {
		s.render(w, r, "parent_code", http.StatusUnauthorized, page{Title: text.TitleEnterCode,
			Error: err.Error(), Data: codeView{Phone: phone}})
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.setCookie(w, r, parentCookieName, tok, exp)
	http.Redirect(w, r, "/portal", http.StatusSeeOther)
}
