package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"sync"
	"time"
)

const (
	sessionCookieName = "lx_session"
	sessionTTL        = 24 * time.Hour
)

type session struct {
	token     string
	expiresAt time.Time
}

// Auth provides PSK-based authentication with session cookie support.
type Auth struct {
	psk      []byte
	mu       sync.RWMutex
	sessions map[string]session
}

func New(psk string) *Auth {
	a := &Auth{
		psk:      []byte(psk),
		sessions: make(map[string]session),
	}
	go a.cleanupLoop()
	return a
}

// Middleware returns an HTTP middleware that enforces authentication.
// Requests with a valid session cookie pass through.
// Requests with a valid X-PSK header get a session cookie set.
// All other requests are redirected to the login page.
func (a *Auth) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Check session cookie first
		if cookie, err := r.Cookie(sessionCookieName); err == nil {
			if a.validSession(cookie.Value) {
				next.ServeHTTP(w, r)
				return
			}
		}

		// Check X-PSK header (for API/CLI clients)
		if pskHeader := r.Header.Get("X-PSK"); pskHeader != "" {
			if a.verifyPSK(pskHeader) {
				token := a.createSession()
				a.setSessionCookie(w, token)
				next.ServeHTTP(w, r)
				return
			}
			http.Error(w, "invalid PSK", http.StatusUnauthorized)
			return
		}

		// No valid auth — redirect to login
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	})
}

// HandleLogin processes the login form POST.
func (a *Auth) HandleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		// Serve login page (will be replaced with template in Phase 4)
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<!DOCTYPE html>
<html><head><title>Local Exchange - Login</title>
<style>
body{font-family:system-ui;display:flex;justify-content:center;align-items:center;min-height:100vh;margin:0;background:#1a1a2e}
.card{background:#16213e;padding:2rem;border-radius:8px;color:#e0e0e0;min-width:300px}
h2{margin-top:0;color:#e94560}
input{width:100%;padding:0.5rem;margin:0.5rem 0;box-sizing:border-box;border:1px solid #444;border-radius:4px;background:#0f3460;color:#e0e0e0}
button{width:100%;padding:0.5rem;background:#e94560;color:white;border:none;border-radius:4px;cursor:pointer;font-size:1rem}
button:hover{background:#c73e54}
</style></head>
<body><div class="card"><h2>Local Exchange</h2>
<form method="POST" action="/login">
<label>Pre-Shared Key</label>
<input type="password" name="psk" autofocus required>
<button type="submit">Login</button>
</form></div></body></html>`))
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	psk := r.FormValue("psk")
	if !a.verifyPSK(psk) {
		http.Redirect(w, r, "/login?error=invalid", http.StatusSeeOther)
		return
	}

	token := a.createSession()
	a.setSessionCookie(w, token)
	http.Redirect(w, r, "/files/", http.StatusSeeOther)
}

// HandleLogout clears the session.
func (a *Auth) HandleLogout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookieName); err == nil {
		a.mu.Lock()
		delete(a.sessions, cookie.Value)
		a.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
	})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (a *Auth) verifyPSK(candidate string) bool {
	return subtle.ConstantTimeCompare([]byte(candidate), a.psk) == 1
}

func (a *Auth) createSession() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand failed: " + err.Error())
	}
	token := hex.EncodeToString(b)

	a.mu.Lock()
	a.sessions[token] = session{
		token:     token,
		expiresAt: time.Now().Add(sessionTTL),
	}
	a.mu.Unlock()

	return token
}

func (a *Auth) validSession(token string) bool {
	a.mu.RLock()
	s, ok := a.sessions[token]
	a.mu.RUnlock()

	if !ok {
		return false
	}
	return time.Now().Before(s.expiresAt)
}

func (a *Auth) setSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(sessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
	})
}

func (a *Auth) cleanupLoop() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		a.mu.Lock()
		now := time.Now()
		for k, s := range a.sessions {
			if now.After(s.expiresAt) {
				delete(a.sessions, k)
			}
		}
		a.mu.Unlock()
	}
}
