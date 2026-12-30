package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"auto-media-dashboard/internal/config"
)

func TestServicePaths(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "media.example" || r.Header.Get("X-Forwarded-Proto") != "https" ||
			r.Header.Get("Cookie") != "SID=backend" || r.Header.Get("X-Api-Key") != "" {
			t.Error("wrong host or credential isolation")
		}
		if r.URL.Path == "/radarr/" {
			http.SetCookie(w, &http.Cookie{Name: "RadarrAuth", Value: "user", Path: "/", HttpOnly: true})
			http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "other", Path: "/"})
			http.Redirect(w, r, "http://media.example/radarr/login?returnUrl=%2Fradarr%2F", 302)
			return
		}
		if r.URL.RequestURI() != "/api/v2/app/version?view=1" {
			t.Error("unexpected path", r.URL.Path)
		}
		w.WriteHeader(200)
	}))
	defer upstream.Close()
	mux := http.NewServeMux()
	err := RegisterServices(mux, config.Config{
		RadarrURL: upstream.URL + "/radarr", SonarrURL: upstream.URL + "/sonarr",
		ProwlarrURL: upstream.URL + "/prowlarr", QBURL: upstream.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	gate := newLogin(mux, []byte("test"))
	for _, prefix := range []string{"/radarr/", "/sonarr/", "/prowlarr/", "/qbittorrent/", "/aria2/"} {
		w := httptest.NewRecorder()
		gate.ServeHTTP(w, httptest.NewRequest("GET", "https://media.example"+prefix, nil))
		if w.Code != 303 || w.Header().Get("Location") != "/login?next="+prefix {
			t.Fatal("lost service login destination", prefix)
		}
	}
	w := httptest.NewRecorder()
	gate.ServeHTTP(w, httptest.NewRequest("GET", "https://media.example/radarr/api/v3/movie", nil))
	if w.Code != 401 {
		t.Fatal("unprotected service API")
	}
	form := url.Values{"username": {"media"}, "password": {"test"}}
	login := httptest.NewRequest("POST", "https://media.example/login?next=/radarr/", strings.NewReader(form.Encode()))
	login.Header.Set("Origin", "https://media.example")
	login.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = httptest.NewRecorder()
	gate.ServeHTTP(w, login)
	if w.Header().Get("Location") != "/radarr/" {
		t.Fatal("wrong login return URL")
	}
	session := w.Result().Cookies()[0]
	get := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "https://media.example"+path, nil)
		r.AddCookie(session)
		r.AddCookie(&http.Cookie{Name: "SID", Value: "backend"})
		rec := httptest.NewRecorder()
		gate.ServeHTTP(rec, r)
		return rec
	}
	w = get("/radarr/")
	if w.Header().Get("Location") != "/radarr/login?returnUrl=%2Fradarr%2F" {
		t.Fatal("incorrect service redirect", w.Header().Get("Location"))
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Path != "/radarr/" || !cookies[0].HttpOnly || !cookies[0].Secure {
		t.Fatal("incorrect service cookie scope")
	}
	if get("/qbittorrent/api/v2/app/version?view=1").Code != 200 {
		t.Fatal("qBittorrent prefix not removed")
	}
}

func TestRadarrWorkerImport(t *testing.T) {
	const file = "/123-0123456789abcdefabcd.js"
	h := NewHandler()
	for _, ref := range []string{"https://media.example/radarr", "https://other.example/radarr", "https://media.example/sonarr"} {
		r := httptest.NewRequest("GET", "https://media.example"+file, nil)
		r.Header.Set("Referer", ref+"/515-0123456789abcdefabcd.js")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if ref == "https://media.example/radarr" {
			if w.Code != 307 || w.Header().Get("Location") != "/radarr"+file {
				t.Fatal("worker import not mapped")
			}
		} else if w.Code != 404 {
			t.Fatal("unrelated requests must not be remapped")
		}
	}
}
