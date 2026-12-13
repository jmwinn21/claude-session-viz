package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProtect(t *testing.T) {
	ok204 := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	h := Protect(ok204, "s3cr3t-token")
	code := func(r *http.Request) int {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec.Code
	}

	// no token: 401
	if c := code(httptest.NewRequest("GET", "/api/sessions", nil)); c != http.StatusUnauthorized {
		t.Fatalf("no token = %d, want 401", c)
	}
	// bearer token passes, a wrong one does not
	r := httptest.NewRequest("GET", "/api/sessions", nil)
	r.Header.Set("Authorization", "Bearer s3cr3t-token")
	if c := code(r); c != 204 {
		t.Fatalf("bearer = %d, want 204", c)
	}
	r = httptest.NewRequest("GET", "/api/sessions", nil)
	r.Header.Set("Authorization", "Bearer nope")
	if c := code(r); c != http.StatusUnauthorized {
		t.Fatalf("wrong bearer = %d, want 401", c)
	}
	// ?token= sets a cookie and redirects without the parameter
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/?token=s3cr3t-token&x=1", nil))
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/?x=1" {
		t.Fatalf("?token = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "csviz_token" || cookies[0].MaxAge < 30*24*3600 { // a session cookie logs the iOS app out on close
		t.Fatalf("cookies = %v", cookies)
	}
	// the cookie then passes on its own
	r = httptest.NewRequest("GET", "/", nil)
	r.AddCookie(cookies[0])
	if c := code(r); c != 204 {
		t.Fatalf("cookie = %d, want 204", c)
	}
}

// With no token configured, Protect is open (loopback default).
func TestProtectEmptyToken(t *testing.T) {
	ok204 := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	rec := httptest.NewRecorder()
	Protect(ok204, "").ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 204 {
		t.Fatalf("open = %d, want 204", rec.Code)
	}
}
