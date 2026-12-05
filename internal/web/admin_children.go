package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/tanovicm/fit-klinci/internal/apperr"
	"github.com/tanovicm/fit-klinci/internal/notify"
	"github.com/tanovicm/fit-klinci/internal/parents"
	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/text"
)

// Coach pages for children and parents (spec 4.4): list, edit, deactivate, delete.

type memberRow struct {
	parents.Member
	PhoneLabel string
}

type membersView struct {
	Q        string
	All      bool // also show inactive children
	Rows     []memberRow
	Active   int
	Inactive int
}

func (s *Server) childrenPage(w http.ResponseWriter, r *http.Request) {
	list, err := s.Parents.Members(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	v := membersView{Q: strings.TrimSpace(r.URL.Query().Get("q")), All: r.URL.Query().Get("all") == "1"}
	q := strings.ToLower(v.Q)
	qPhone := parents.NormalizePhone(v.Q)
	for _, m := range list {
		if m.Active {
			v.Active++
		} else {
			v.Inactive++
		}
		if !m.Active && !v.All {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(m.ChildName+" "+m.ParentName+" "+m.Email), q) &&
			(qPhone == "" || !strings.Contains(m.Phone, qPhone)) {
			continue
		}
		v.Rows = append(v.Rows, memberRow{Member: m, PhoneLabel: parents.DisplayPhone(m.Phone)})
	}
	s.render(w, r, "admin_children", http.StatusOK, page{Title: text.TitleAdminChildren, Active: "children", Data: v})
}

type childPackageRow struct {
	Month, Status, ValidUntil string
	Size, Used                int
}

type familyChild struct {
	ID        int64
	FullName  string
	BirthYear int
	Active    bool
	Current   bool // the child the page was opened for
	Packages  []childPackageRow
	Upcoming  []string
}

type familyView struct {
	ChildID  int64
	Parent   parents.Parent
	Phone    string
	SMS      bool
	Children []familyChild
}

func (s *Server) familyView(r *http.Request, childID int64) (familyView, error) {
	ctx := r.Context()
	f, err := s.Parents.FamilyOf(ctx, childID)
	if err != nil {
		return familyView{}, err
	}
	now := s.Now()
	v := familyView{ChildID: childID, Parent: f.Parent, Phone: parents.DisplayPhone(f.Parent.Phone),
		SMS: f.Parent.NotifyChannel != notify.ChannelEmail}
	for _, c := range f.Children {
		fc := familyChild{ID: c.ID, FullName: c.FullName, BirthYear: c.BirthYear, Active: c.Active, Current: c.ID == childID}
		pkgs, err := s.Packages.ListByChild(ctx, c.ID)
		if err != nil {
			return v, err
		}
		for _, p := range pkgs {
			fc.Packages = append(fc.Packages, childPackageRow{Month: text.MonthLabel(p.Month), Status: packageStatus(p, now),
				ValidUntil: text.DateLabel(p.ValidUntil.In(schedule.Loc)), Size: p.Size, Used: p.Used})
		}
		up, err := s.Bookings.Upcoming(ctx, c.ID)
		if err != nil {
			return v, err
		}
		for _, u := range up {
			fc.Upcoming = append(fc.Upcoming, sessionLabel(u.StartsAt, u.EndsAt))
		}
		v.Children = append(v.Children, fc)
	}
	return v, nil
}

func (s *Server) renderFamily(w http.ResponseWriter, r *http.Request, childID int64, status int, errMsg string) {
	v, err := s.familyView(r, childID)
	if errors.Is(err, parents.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, "admin_child", status, page{Title: v.Parent.FullName, Active: "children", Error: errMsg, Data: v})
}

func (s *Server) childPage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	s.renderFamily(w, r, id, http.StatusOK, "")
}

// childAction handles the forms on the family page. The child id in the URL is the
// page to come back to; the form names the child or parent it changes.
func (s *Server) childAction(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pageID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	target, _ := strconv.ParseInt(r.FormValue("target"), 10, 64)
	who := actor(r)
	back := "/admin/children/" + strconv.FormatInt(pageID, 10)
	var ok string
	switch chi.URLParam(r, "action") {
	case "edit":
		year, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("birth_year")))
		err, ok = s.Parents.UpdateChild(ctx, target, r.FormValue("full_name"), year, who), "child_saved"
	case "parent":
		c := parents.Contact{FullName: r.FormValue("parent_name"), Phone: r.FormValue("phone"),
			Email: r.FormValue("email"), Channel: r.FormValue("channel")}
		err, ok = s.Parents.UpdateParent(ctx, target, c, who), "parent_saved"
	case "active":
		on := r.FormValue("active") == "1"
		err, ok = s.Parents.SetChildActive(ctx, target, on, who), "child_saved"
	case "delete":
		if r.FormValue("confirm") != "1" {
			s.renderFamily(w, r, pageID, http.StatusUnprocessableEntity, text.DeleteConfirmRequired)
			return
		}
		if err = s.Parents.DeleteChild(ctx, target, who); err == nil {
			back, ok = "/admin/children", "child_deleted"
			if target != pageID {
				back = "/admin/children/" + strconv.FormatInt(pageID, 10)
			}
		}
	default:
		http.NotFound(w, r)
		return
	}
	if errors.Is(err, parents.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if apperr.IsUser(err) {
		s.renderFamily(w, r, pageID, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, back+"?ok="+ok, http.StatusSeeOther)
}
