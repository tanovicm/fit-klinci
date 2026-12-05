// Package web is the HTTP layer: routes, handlers, templates and static files.
//
// Handlers only read the request, call a service (auth, settings, schedule, ...)
// and render a page or redirect. They never run SQL themselves.
//
// Files: server.go (router, middleware, rendering), admin.go (login/logout),
// admin_sessions.go (Sessions page), admin_settings.go (Settings page).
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
	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/settings"
	"github.com/tanovicm/fit-klinci/internal/text"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

const cookieName = "fk_admin"

// Server holds the dependencies of the HTTP layer.
type Server struct {
	Auth          *auth.Service
	Settings      *settings.Service
	Schedule      *schedule.Service
	SecureCookies bool // turn on when the app runs over HTTPS
	Now           func() time.Time

	pages        map[string]*template.Template
	loginLimiter *auth.Limiter
}

// New creates the server and loads the templates.
func New(authSvc *auth.Service, settingsSvc *settings.Service, scheduleSvc *schedule.Service, secureCookies bool) (*Server, error) {
	s := &Server{
		Auth:          authSvc,
		Settings:      settingsSvc,
		Schedule:      scheduleSvc,
		SecureCookies: secureCookies,
		Now:           time.Now,
		pages:         map[string]*template.Template{},
		loginLimiter:  auth.NewLimiter(10, 15*time.Minute),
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
			r.Get("/settings", s.settingsPage)
			r.Post("/settings", s.saveSettings)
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

func adminFrom(ctx context.Context) (auth.Admin, bool) {
	a, ok := ctx.Value(ctxKey{}).(auth.Admin)
	return a, ok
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
	Flash  string
	Error  string
	Active string
	Data   any
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, name string, status int, p page) {
	if a, ok := adminFrom(r.Context()); ok {
		p.Admin = &a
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
