package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/tanovicm/fit-klinci/internal/apperr"
	"github.com/tanovicm/fit-klinci/internal/children"
	"github.com/tanovicm/fit-klinci/internal/packages"
	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/text"
)

// Parent portal handlers. Every handler here runs behind requireParent,
// and a parent can only see and change their own children.

type packageRow struct {
	ID         int64
	Month      string
	Size       int
	Remaining  int
	ValidUntil string
	Status     string
	Pending    bool
}

type childView struct {
	ID        int64
	Name      string // first name only (spec 3.6)
	BirthYear int
	Balance   int
	Packages  []packageRow
	Upcoming  []string
}

func packageStatus(p packages.Package, now time.Time) string {
	switch {
	case p.Status == packages.StatusPending:
		return text.PackageStatusPending
	case now.After(p.ValidUntil):
		return text.PackageStatusExpired
	case p.Remaining() <= 0:
		return text.PackageStatusUsedUp
	default:
		return text.PackageStatusActive
	}
}

func (s *Server) portalHome(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	parent, _ := parentFrom(ctx)
	kids, err := s.Parents.Children(ctx, parent.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	now := s.Now()
	views := make([]childView, 0, len(kids))
	for _, c := range kids {
		pkgs, err := s.Packages.ListByChild(ctx, c.ID)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		v := childView{ID: c.ID, Name: c.FirstName(), BirthYear: c.BirthYear, Balance: packages.Balance(pkgs, now)}
		for _, p := range pkgs {
			v.Packages = append(v.Packages, packageRow{
				ID: p.ID, Month: text.MonthLabel(p.Month), Size: p.Size, Remaining: p.Remaining(),
				ValidUntil: text.DateLabel(p.ValidUntil.In(schedule.Loc)),
				Status:     packageStatus(p, now), Pending: p.Status == packages.StatusPending,
			})
		}
		up, err := s.Bookings.Upcoming(ctx, c.ID)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		for _, b := range up {
			v.Upcoming = append(v.Upcoming, sessionLabel(b.StartsAt, b.EndsAt))
		}
		views = append(views, v)
	}
	s.render(w, r, "portal", http.StatusOK, page{Title: text.TitlePortal, Active: "portal", Data: views})
}

type buyView struct {
	Children []option
	Choice   packageChoice
}

func (s *Server) buyView(r *http.Request, kids []children.Child, childID int64, month string, size int) (buyView, error) {
	st, err := s.Settings.Load(r.Context())
	if err != nil {
		return buyView{}, err
	}
	v := buyView{Choice: s.packageChoice(st, month, size)}
	for _, c := range kids {
		v.Children = append(v.Children, option{Value: strconv.FormatInt(c.ID, 10),
			Label: c.FirstName() + " (" + strconv.Itoa(c.BirthYear) + ")", Selected: c.ID == childID})
	}
	return v, nil
}

func (s *Server) buyPackageForm(w http.ResponseWriter, r *http.Request) {
	parent, _ := parentFrom(r.Context())
	kids, err := s.Parents.Children(r.Context(), parent.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	childID, _ := strconv.ParseInt(r.URL.Query().Get("child"), 10, 64)
	v, err := s.buyView(r, kids, childID, "", 0)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, "buy_package", http.StatusOK, page{Title: text.TitleBuyPackage, Active: "portal", Data: v})
}

func (s *Server) buyPackage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	parent, _ := parentFrom(ctx)
	childID, _ := strconv.ParseInt(r.FormValue("child"), 10, 64)
	size, _ := strconv.Atoi(r.FormValue("size"))
	month := r.FormValue("month")
	pkg, err := s.Packages.Order(ctx, parent.ID, childID, parseMonth(month), size)
	if err != nil {
		if !apperr.IsUser(err) {
			s.serverError(w, r, err)
			return
		}
		kids, kerr := s.Parents.Children(ctx, parent.ID)
		if kerr != nil {
			s.serverError(w, r, kerr)
			return
		}
		v, verr := s.buyView(r, kids, childID, month, size)
		if verr != nil {
			s.serverError(w, r, verr)
			return
		}
		s.render(w, r, "buy_package", http.StatusUnprocessableEntity, page{Title: text.TitleBuyPackage,
			Active: "portal", Error: err.Error(), Data: v})
		return
	}
	// Redirect, so refreshing the page does not send the order again.
	http.Redirect(w, r, "/portal/packages/"+strconv.FormatInt(pkg.ID, 10), http.StatusSeeOther)
}

// packagePage shows the payment details of one of the parent's packages.
func (s *Server) packagePage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	parent, _ := parentFrom(ctx)
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	pkg, child, err := s.Packages.GetForParent(ctx, parent.ID, id)
	if errors.Is(err, packages.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	st, err := s.Settings.Load(ctx)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	v := newPaymentView(pkg, child, st)
	v.Pending = pkg.Status == packages.StatusPending
	s.render(w, r, "payment_info", http.StatusOK, page{Title: text.TitlePaymentInfo, Active: "portal", Data: v})
}

// parentCancelPackage lets a parent cancel their own package while it waits for payment.
func (s *Server) parentCancelPackage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	parent, _ := parentFrom(ctx)
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	err := s.Packages.Cancel(ctx, id, parent.ID, "parent:"+parent.Phone)
	if apperr.IsUser(err) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, "/portal?ok=package_canceled", http.StatusSeeOther)
}

type addChildView struct {
	Name      string
	BirthYear string
	MinYear   int
	MaxYear   int
}

func (s *Server) addChildForm(w http.ResponseWriter, r *http.Request) {
	y := s.Now().Year()
	s.render(w, r, "add_child", http.StatusOK, page{Title: text.TitleAddChild, Active: "portal",
		Data: addChildView{MinYear: y - 18, MaxYear: y - 2}})
}

func (s *Server) addChild(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	parent, _ := parentFrom(ctx)
	name := strings.Join(strings.Fields(r.FormValue("child_name")), " ")
	yearStr := strings.TrimSpace(r.FormValue("birth_year"))
	year, _ := strconv.Atoi(yearStr)
	_, err := s.Parents.AddChild(ctx, parent.ID, name, year)
	if err != nil {
		if !apperr.IsUser(err) {
			s.serverError(w, r, err)
			return
		}
		y := s.Now().Year()
		s.render(w, r, "add_child", http.StatusUnprocessableEntity, page{Title: text.TitleAddChild, Active: "portal",
			Error: err.Error(), Data: addChildView{Name: name, BirthYear: yearStr, MinYear: y - 18, MaxYear: y - 2}})
		return
	}
	http.Redirect(w, r, "/portal?ok=child_added", http.StatusSeeOther)
}

func (s *Server) parentLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(parentCookieName); err == nil {
		if err := s.Parents.Logout(r.Context(), c.Value); err != nil {
			s.serverError(w, r, err)
			return
		}
	}
	s.setCookie(w, r, parentCookieName, "", time.Time{})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
