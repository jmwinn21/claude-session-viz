package web

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

// Protect wraps the UI and API with a shared token when one is set (config.toml `token`), for
// serving on an address others can reach. `csviz json` runs the handler in-process and never
// goes through this. The token arrives once as ?token= (kept in a cookie afterwards) or on every
// request as an Authorization: Bearer header; anything else gets 401.
func Protect(h http.Handler, token string) http.Handler {
	if token == "" {
		return h
	}
	ok := func(got string) bool { return subtle.ConstantTimeCompare([]byte(got), []byte(token)) == 1 }
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("token"); ok(got) {
			// MaxAge keeps it past a restart: a home-screen app on iOS drops session cookies when it closes
			http.SetCookie(w, &http.Cookie{Name: "csviz_token", Value: token, Path: "/", MaxAge: 400 * 24 * 3600, HttpOnly: true, SameSite: http.SameSiteLaxMode})
			u := r.URL
			q := u.Query()
			q.Del("token")
			u.RawQuery = q.Encode()
			http.Redirect(w, r, u.String(), http.StatusFound)
			return
		}
		c, _ := r.Cookie("csviz_token")
		if c != nil && ok(c.Value) || ok(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")) {
			h.ServeHTTP(w, r)
			return
		}
		http.Error(w, "csviz needs the token (config.toml `token`): open this URL with ?token=... once", http.StatusUnauthorized)
	})
}
