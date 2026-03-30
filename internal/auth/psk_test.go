package auth

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestVerifyPSK(t *testing.T) {
	a := New("test-secret-key")

	if !a.verifyPSK("test-secret-key") {
		t.Error("valid PSK should pass")
	}
	if a.verifyPSK("wrong-key") {
		t.Error("invalid PSK should fail")
	}
	if a.verifyPSK("") {
		t.Error("empty PSK should fail")
	}
	if a.verifyPSK("test-secret-ke") {
		t.Error("partial PSK should fail")
	}
}

func TestSessionCreation(t *testing.T) {
	a := New("test-secret-key")

	token := a.createSession()
	if token == "" {
		t.Fatal("session token should not be empty")
	}
	if !a.validSession(token) {
		t.Error("newly created session should be valid")
	}
	if a.validSession("invalid-token") {
		t.Error("random token should not be valid")
	}
}

func TestMiddlewareBlocksUnauthenticated(t *testing.T) {
	a := New("test-secret-key")
	handler := a.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("GET", "/files/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Errorf("expected redirect (303), got %d", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/login" {
		t.Errorf("expected redirect to /login, got %s", loc)
	}
}

func TestMiddlewareAcceptsValidHeader(t *testing.T) {
	a := New("test-secret-key")
	called := false
	handler := a.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("GET", "/files/", nil)
	req.Header.Set("X-PSK", "test-secret-key")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if !called {
		t.Error("handler should have been called with valid PSK header")
	}
}

func TestMiddlewareRejectsInvalidHeader(t *testing.T) {
	a := New("test-secret-key")
	handler := a.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("handler should not be called with invalid PSK")
	}))

	req := httptest.NewRequest("GET", "/files/", nil)
	req.Header.Set("X-PSK", "wrong-key")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", rec.Code)
	}
}

func TestLoginFlow(t *testing.T) {
	a := New("test-secret-key")

	// POST login with correct PSK
	form := url.Values{"psk": {"test-secret-key"}}
	req := httptest.NewRequest("POST", "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	a.HandleLogin(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Errorf("expected redirect (303), got %d", rec.Code)
	}

	// Should have set a session cookie
	cookies := rec.Result().Cookies()
	found := false
	for _, c := range cookies {
		if c.Name == sessionCookieName {
			found = true
			if !c.HttpOnly {
				t.Error("cookie should be HttpOnly")
			}
			if !c.Secure {
				t.Error("cookie should be Secure")
			}
		}
	}
	if !found {
		t.Error("session cookie not set after login")
	}
}

func TestLoginRejectsInvalidPSK(t *testing.T) {
	a := New("test-secret-key")

	form := url.Values{"psk": {"wrong-key"}}
	req := httptest.NewRequest("POST", "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	a.HandleLogin(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Errorf("expected redirect (303), got %d", rec.Code)
	}
	if loc := rec.Header().Get("Location"); !strings.Contains(loc, "error=invalid") {
		t.Errorf("expected redirect to login with error, got %s", loc)
	}
}
