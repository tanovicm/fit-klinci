package web

import (
	"errors"
	"net/http"
	"strings"

	"github.com/tanovicm/fit-klinci/internal/auth"
	"github.com/tanovicm/fit-klinci/internal/text"
)

// Login and logout handlers.

func (s *Server) loginForm(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "login", http.StatusOK, page{Title: text.TitleLogin})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	email := strings.TrimSpace(r.FormValue("email"))
	password := r.FormValue("password")
	if !s.loginLimiter.Allow(clientIP(r)) {
		s.render(w, r, "login", http.StatusTooManyRequests, page{Title: text.TitleLogin,
			Error: text.TooManyAttempts, Data: email})
		return
	}
	tok, exp, err := s.Auth.Login(r.Context(), email, password)
	if errors.Is(err, auth.ErrBadCredentials) {
		s.render(w, r, "login", http.StatusUnauthorized, page{Title: text.TitleLogin, Error: err.Error(), Data: email})
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: tok, Path: "/", Expires: exp,
		HttpOnly: true, Secure: s.SecureCookies || r.TLS != nil, SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, "/admin/sessions", http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		s.Auth.Logout(r.Context(), c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.SecureCookies || r.TLS != nil, SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
}

func actor(r *http.Request) string {
	if a, ok := adminFrom(r.Context()); ok {
		return a.Email
	}
	return "?"
}
