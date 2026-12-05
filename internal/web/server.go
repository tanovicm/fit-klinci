// Package web is the HTTP layer: routes, handlers, templates and static files.
//
// Handlers only read the request, call a service (auth, settings, schedule, ...)
// and render a page or redirect. They never run SQL themselves.
//
// Files: server.go (router, middleware, rendering), admin.go (admin login/logout),
// admin_sessions.go (Sessions page), admin_settings.go (Settings page),
// admin_payments.go (Payments page), public.go (enrollment form, parent login),
// portal.go (parent pages), portal_book.go (session booking).
package web

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"html/template"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/tanovicm/fit-klinci/internal/auth"
	"github.com/tanovicm/fit-klinci/internal/bookings"
	"github.com/tanovicm/fit-klinci/internal/packages"
	"github.com/tanovicm/fit-klinci/internal/parents"
	"github.com/tanovicm/fit-klinci/internal/reports"
	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/settings"
	"github.com/tanovicm/fit-klinci/internal/text"
	"github.com/tanovicm/fit-klinci/internal/trials"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

const (
	cookieName       = "fk_admin"
	parentCookieName = "fk_parent"
)

// Services are the business logic services the HTTP layer uses.
type Services struct {
	Auth     *auth.Service
	Settings *settings.Service
	Schedule *schedule.Service
	Parents  *parents.Service
	Packages *packages.Service
	Bookings *bookings.Service
	Trials   *trials.Service
	Reports  *reports.Service
}

// Server holds the dependencies of the HTTP layer.
type Server struct {
	Services
	SecureCookies bool // turn on when the app runs over HTTPS
	Now           func() time.Time

	pages        map[string]*template.Template
	loginLimiter *auth.Limiter // admin login attempts per IP
	codeLimiter  *auth.Limiter // parent code requests and checks per IP
	formLimiter  *auth.Limiter // public enrollment form per IP
}

// New creates the server and loads the templates.
func New(svc Services, secureCookies bool) (*Server, error) {
	s := &Server{
		Services:      svc,
		SecureCookies: secureCookies,
		Now:           time.Now,
		pages:         map[string]*template.Template{},
		loginLimiter:  auth.NewLimiter(10, 15*time.Minute),
		codeLimiter:   auth.NewLimiter(10, 15*time.Minute),
		formLimiter:   auth.NewLimiter(10, time.Hour),
	}
	names, err := fs.Glob(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		base := strings.TrimSuffix(strings.TrimPrefix(n, "templates/"), ".html")
		if base == "layout" {
			continue
		}
		t, err := template.New("layout.html").ParseFS(templateFS, "templates/layout.html", n)
		if err != nil {
			return nil, err
		}
		s.pages[base] = t
	}
	return s, nil
}

// Handler returns the complete HTTP handler.
func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID, requestLogger, middleware.Recoverer, securityHeaders)

	static, _ := fs.Sub(staticFS, "static")
	r.Handle("/static/*", http.StripPrefix("/static/", http.FileServer(http.FS(static))))
	r.Get("/", s.home)
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })

	// Public pages for parents.
	r.Get("/enroll", s.enrollForm)
	r.Post("/enroll", s.enroll)
	r.Get("/login", s.parentLoginForm)
	r.Post("/login", s.parentRequestCode)
	r.Post("/login/verify", s.parentVerifyCode)
	r.Get("/trial", s.trialForm)
	r.Post("/trial", s.bookTrial)

	// Parent portal (logged-in parents only).
	r.Route("/portal", func(r chi.Router) {
		r.Use(s.requireParent)
		r.Get("/", s.portalHome)
		r.Get("/packages/new", s.buyPackageForm)
		r.Post("/packages/new", s.buyPackage)
		r.Get("/packages/{id}", s.packagePage)
		r.Post("/packages/{id}/cancel", s.parentCancelPackage)
		r.Get("/children/new", s.addChildForm)
		r.Post("/children/new", s.addChild)
		r.Get("/book", s.bookPage)
		r.Post("/book", s.book)
		r.Post("/bookings/{id}/cancel", s.cancelBooking)
		r.Post("/logout", s.parentLogout)
	})

	r.Route("/admin", func(r chi.Router) {
		r.Get("/login", s.loginForm)
		r.Post("/login", s.login)
		r.Group(func(r chi.Router) {
			r.Use(s.requireAdmin)
			r.Post("/logout", s.logout)
			r.Get("/", func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "/admin/sessions", http.StatusSeeOther)
			})
			r.Get("/sessions", s.weekPage)
			r.Post("/sessions/generate", s.generateWeek)
			r.Post("/sessions/add", s.addSession)
			r.Post("/sessions/{id}/status", s.setSessionStatus)
			r.Post("/sessions/{id}/book", s.adminBook)
			r.Post("/bookings/{id}/{action}", s.adminBooking)
			r.Get("/settings", s.settingsPage)
			r.Post("/settings", s.saveSettings)
			r.Get("/payments", s.paymentsPage)
			r.Get("/report", s.monthReport)
			r.Get("/trials", s.trialsPage)
			r.Get("/stats", s.statsPage)
			r.Get("/export/{kind}", s.export)
			r.Get("/children", s.childrenPage)
			r.Get("/children/{id}", s.childPage)
			r.Post("/children/{id}/{action}", s.childAction)
			r.Post("/trials/{id}/{flag}", s.setTrialFlag)
			r.Post("/packages/{id}/paid", s.markPaid)
			r.Post("/packages/{id}/cancel", s.adminCancelPackage)
		})
	})

	// CSRF protection: rejects POST requests that do not come from our own site
	// (checks the Sec-Fetch-Site / Origin headers, built into Go).
	cop := http.NewCrossOriginProtection()
	return cop.Handler(r)
}

func requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		slog.Info("http", "method", r.Method, "path", r.URL.Path, "status", ww.Status(), "ms", time.Since(start).Milliseconds())
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; img-src 'self' data:; form-action 'self'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

type ctxKey struct{}
type parentCtxKey struct{}

func adminFrom(ctx context.Context) (auth.Admin, bool) {
	a, ok := ctx.Value(ctxKey{}).(auth.Admin)
	return a, ok
}

func parentFrom(ctx context.Context) (parents.Parent, bool) {
	p, ok := ctx.Value(parentCtxKey{}).(parents.Parent)
	return p, ok
}

func (s *Server) requireParent(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(parentCookieName)
		if err == nil {
			p, err := s.Parents.Lookup(r.Context(), c.Value)
			if err == nil {
				next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), parentCtxKey{}, p)))
				return
			}
			if !errors.Is(err, parents.ErrNoSession) {
				s.serverError(w, r, err)
				return
			}
		}
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	})
}

// setCookie sets a session cookie (or deletes it when value is empty).
func (s *Server) setCookie(w http.ResponseWriter, r *http.Request, name, value string, expires time.Time) {
	c := &http.Cookie{Name: name, Value: value, Path: "/", Expires: expires,
		HttpOnly: true, Secure: s.SecureCookies || r.TLS != nil, SameSite: http.SameSiteLaxMode}
	if value == "" {
		c.Expires, c.MaxAge = time.Time{}, -1
	}
	http.SetCookie(w, c)
}

func (s *Server) requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(cookieName)
		if err == nil {
			a, err := s.Auth.Lookup(r.Context(), c.Value)
			if err == nil {
				next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, a)))
				return
			}
			if !errors.Is(err, auth.ErrNoSession) {
				s.serverError(w, r, err)
				return
			}
		}
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
	})
}

// page is the data every template receives.
type page struct {
	Title  string
	Admin  *auth.Admin
	Parent *parents.Parent
	Flash  string
	Error  string
	Active string
	Data   any
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, name string, status int, p page) {
	if a, ok := adminFrom(r.Context()); ok {
		p.Admin = &a
	}
	if par, ok := parentFrom(r.Context()); ok {
		p.Parent = &par
	}
	if p.Flash == "" {
		p.Flash = flashText[r.URL.Query().Get("ok")]
	}
	t, ok := s.pages[name]
	if !ok {
		s.serverError(w, r, errors.New("no template "+name))
		return
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "layout", p); err != nil {
		s.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	buf.WriteTo(w)
}

func (s *Server) serverError(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("server error", "path", r.URL.Path, "err", err)
	http.Error(w, text.ServerError, http.StatusInternalServerError)
}

// flashText holds the messages shown after a successful action (sent as ?ok=code).
var flashText = map[string]string{
	"settings_saved":   text.FlashSettingsSaved,
	"session_canceled": text.FlashSessionCanceled,
	"session_reopened": text.FlashSessionReopened,
	"session_added":    text.FlashSessionAdded,
	"package_paid":     text.FlashPackagePaid,
	"child_added":      text.FlashChildAdded,
	"package_canceled": text.FlashPackageCancel,
	"booking_canceled": text.FlashBookingCanceled,
	"trial_saved":      text.FlashTrialSaved,
	"child_saved":      text.FlashChildSaved,
	"parent_saved":     text.FlashParentSaved,
	"child_deleted":    text.FlashChildDeleted,
	"kid_added":        text.FlashKidAdded,
	"kid_removed":      text.FlashKidRemoved,
	"attendance_saved": text.FlashTrialSaved,
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "home", http.StatusOK, page{Title: text.TitleHome})
}
