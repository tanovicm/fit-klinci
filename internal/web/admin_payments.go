package web

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/tanovicm/fit-klinci/internal/packages"
	"github.com/tanovicm/fit-klinci/internal/parents"
	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/text"
)

// Payments page handlers: packages waiting for payment and the "Paid" button.

type paymentRow struct {
	ID        int64
	Reference string
	Child     string
	Parent    string
	Phone     string
	Month     string
	Size      int
	Amount    string
	OrderedAt string
}

func (s *Server) paymentsPage(w http.ResponseWriter, r *http.Request) {
	list, err := s.Packages.ListPending(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	rows := make([]paymentRow, 0, len(list))
	for _, p := range list {
		rows = append(rows, paymentRow{
			ID:        p.ID,
			Reference: packages.PaymentReference(p.Package),
			Child:     p.ChildName,
			Parent:    p.ParentName,
			Phone:     parents.DisplayPhone(p.Phone),
			Month:     text.MonthLabel(p.Month),
			Size:      p.Size,
			Amount:    text.RSD(p.Amount),
			OrderedAt: p.CreatedAt.In(schedule.Loc).Format("02.01. 15:04"),
		})
	}
	s.render(w, r, "admin_payments", http.StatusOK, page{Title: text.TitleAdminPayments, Active: "payments", Data: rows})
}

func (s *Server) markPaid(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	err = s.Packages.MarkPaid(r.Context(), id, actor(r))
	if errors.Is(err, packages.ErrNotPending) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, "/admin/payments?ok=package_paid", http.StatusSeeOther)
}

func (s *Server) adminCancelPackage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	err = s.Packages.Cancel(r.Context(), id, 0, actor(r))
	if errors.Is(err, packages.ErrNotPending) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, "/admin/payments?ok=package_canceled", http.StatusSeeOther)
}
