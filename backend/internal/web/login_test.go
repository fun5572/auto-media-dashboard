package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestLoginGate(t *testing.T) {
	started := make(chan struct{})
	gate := newLogin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/events" {
			close(started)
			<-r.Context().Done()
		}
		w.WriteHeader(http.StatusOK)
	}), []byte("test password"))
	request := func(path, form string, cookie *http.Cookie) *httptest.ResponseRecorder {
		method := "GET"
		if form != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, "https://example.org"+path, strings.NewReader(form))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", "https://example.org")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		gate.ServeHTTP(w, r)
		if w.Header().Get("WWW-Authenticate") != "" {
			t.Error("login must never display a browser auth dialog")
		}
		return w
	}
	for _, p := range []string{"/api/snapshot", "/api/events", "/api/downloads/add", "/assets/index.js"} {
		if w := request(p, "", nil); w.Code != 401 {
			t.Errorf("unauthenticated request to %s got %d", p, w.Code)
		}
	}
	if w := request("/", "", nil); w.Header().Get("Location") != "/login" {
		t.Fatal("no redirect to login")
	}
	if w := request("/watch/", "", nil); w.Header().Get("Location") != "/login?next=/watch/" {
		t.Fatal("lost watch destination")
	}
	if w := request("/login", "username=media&password=wrong", nil); w.Code != 401 || len(w.Result().Cookies()) != 0 {
		t.Fatal("invalid password created a session")
	}
	values := url.Values{"username": {"media"}, "password": {"test password"}, "remember": {"on"}}
	w := request("/login?next=/watch/", values.Encode(), nil)
	if w.Code != 303 || w.Header().Get("Location") != "/watch/" || len(w.Result().Cookies()) != 1 {
		t.Fatal("expected session and watch redirect")
	}
	c := w.Result().Cookies()[0]
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.MaxAge != 604800 || c.Path != "/" {
		t.Fatal("wrong cookie restrictions")
	}
	if request("/api/snapshot", "", c).Code != 200 {
		t.Fatal("authenticated API access failed")
	}
	w = request("/login?next=//evil.invalid", values.Encode(), nil)
	if w.Header().Get("Location") != "/" || w.Result().Cookies()[0].Value == c.Value {
		t.Fatal("unsafe redirect or shared session")
	}
	done := make(chan struct{})
	go func() {
		request("/api/events", "", c)
		close(done)
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("stream did not start")
	}
	if w = request("/logout", "logout=1", c); w.Code != 303 || w.Result().Cookies()[0].MaxAge >= 0 {
		t.Fatal("logout failed")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("logout left a running stream")
	}
	if request("/api/snapshot", "", c).Code != 401 {
		t.Fatal("logged out cookie still valid")
	}
}

func TestLoginRefusesMissingCredentials(t *testing.T) {
	if _, err := WithLogin(http.NotFoundHandler(), t.TempDir()+"/not-present"); err == nil {
		t.Fatal("missing password file must not disable auth")
	}
}

func TestLoginOriginAndThrottle(t *testing.T) {
	gate := newLogin(http.NotFoundHandler(), []byte("test password"))
	post := func(origin, ip string) int {
		r := httptest.NewRequest(http.MethodPost, "https://example.org/login", strings.NewReader("username=media&password=invalid"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", origin)
		r.Header.Set("X-Real-IP", ip)
		w := httptest.NewRecorder()
		gate.ServeHTTP(w, r)
		return w.Code
	}
	if post("https://example.org.evil.invalid", "192.0.2.1") != 403 {
		t.Fatal("cross-origin login accepted")
	}
	for i := 0; i < 8; i++ {
		if post("https://example.org", "192.0.2.1") != 401 {
			t.Fatal("unexpected failure before rate limit")
		}
	}
	if post("https://example.org", "192.0.2.1") != 429 || post("https://example.org", "192.0.2.2") != 401 {
		t.Fatal("rate limit should apply to the offending IP only")
	}
}
