package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"errors"
	"html/template"
	"net"
	"net/http"
	"os"
	"sync"
	"time"
)

//go:embed login.html
var loginHTML string

//go:embed night.webp
var night []byte

var loginPage = template.Must(template.New("login").Parse(loginHTML))

const sessionCookie = "__Host-media"

type session struct {
	ctx context.Context
	end context.CancelFunc
}

type login struct {
	next     http.Handler
	password []byte
	mu       sync.Mutex
	sessions map[string]session
	failures map[string]int
}

func WithLogin(next http.Handler, file string) (http.Handler, error) {
	password, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	password = bytes.TrimSpace(password)
	if len(password) == 0 {
		return nil, errors.New("empty dashboard password")
	}
	return newLogin(next, password), nil
}

func newLogin(next http.Handler, password []byte) *login {
	return &login{next: next, password: password, sessions: make(map[string]session), failures: make(map[string]int)}
}

func (l *login) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	if r.URL.Path == "/login/night.webp" && r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "image/webp")
		w.Write(night)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		origin := r.Header.Get("Origin")
		host, _, _ := net.SplitHostPort(r.Host)
		local := host == "127.0.0.1" || host == "localhost"
		if origin != "https://"+r.Host && !(local && origin == "http://"+r.Host) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
	}

	var current session
	if c, err := r.Cookie(sessionCookie); err == nil {
		l.mu.Lock()
		current = l.sessions[c.Value]
		l.mu.Unlock()
	}
	active := current.ctx != nil && current.ctx.Err() == nil
	if r.URL.Path == "/logout" && r.Method == http.MethodPost {
		if active {
			current.end()
		}
		setCookie(w, "", -1)
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if r.URL.Path == "/login" {
		if active {
			http.Redirect(w, r, destination(r), http.StatusSeeOther)
		} else if r.Method == http.MethodPost {
			l.signIn(w, r)
		} else {
			showLogin(w, http.StatusOK, "")
		}
		return
	}
	if !active {
		if r.Method == http.MethodGet && serviceRoot(r.URL.Path) {
			http.Redirect(w, r, "/login?next="+r.URL.Path, http.StatusSeeOther)
			return
		}
		switch r.URL.Path {
		case "/", "/index.html":
			http.Redirect(w, r, "/login", http.StatusSeeOther)
		case "/watch", "/watch/", "/watch/index.html":
			http.Redirect(w, r, "/login?next=/watch/", http.StatusSeeOther)
		default:
			w.Header().Set("X-Login-Required", "1")
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
		}
		return
	}

	// Revoke long-lived event streams when the session ends, including on other tabs.
	if r.URL.Path == "/api/events" || r.Header.Get("Upgrade") != "" {
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		stop := context.AfterFunc(current.ctx, cancel)
		defer stop()
		r = r.WithContext(ctx)
	}
	l.next.ServeHTTP(w, r)
}

func destination(r *http.Request) string {
	if next := r.URL.Query().Get("next"); next == "/watch/" || serviceRoot(next) {
		return next
	}
	return "/"
}

func setCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", MaxAge: maxAge,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
}

func showLogin(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'; script-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	w.WriteHeader(status)
	_ = loginPage.Execute(w, message)
}

func (l *login) signIn(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		showLogin(w, http.StatusBadRequest, "请重新输入账号和密码")
		return
	}
	ip := r.Header.Get("X-Real-IP") // Overwritten by Caddy.
	if ip == "" {
		ip, _, _ = net.SplitHostPort(r.RemoteAddr)
	}
	l.mu.Lock()
	if l.failures[ip] >= 8 {
		l.mu.Unlock()
		w.Header().Set("Retry-After", "60")
		showLogin(w, http.StatusTooManyRequests, "尝试次数过多，请稍后再试")
		return
	}
	if r.PostForm.Get("username") != "media" || subtle.ConstantTimeCompare(l.password, []byte(r.PostForm.Get("password"))) != 1 {
		l.failures[ip]++
		if l.failures[ip] == 1 {
			time.AfterFunc(time.Minute, func() {
				l.mu.Lock()
				delete(l.failures, ip)
				l.mu.Unlock()
			})
		}
		l.mu.Unlock()
		showLogin(w, http.StatusUnauthorized, "用户名或密码不正确")
		return
	}

	lifetime, maxAge := 12*time.Hour, 0
	if r.PostForm.Get("remember") == "on" {
		lifetime = 7 * 24 * time.Hour
		maxAge = int(lifetime.Seconds())
	}
	token := rand.Text()
	ctx, cancel := context.WithTimeout(context.Background(), lifetime)
	l.sessions[token] = session{ctx, cancel}
	l.mu.Unlock()
	context.AfterFunc(ctx, func() {
		l.mu.Lock()
		delete(l.sessions, token)
		l.mu.Unlock()
	})
	setCookie(w, token, maxAge)
	http.Redirect(w, r, destination(r), http.StatusSeeOther)
}
