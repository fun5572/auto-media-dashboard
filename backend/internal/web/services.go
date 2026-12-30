package web

import (
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strings"

	"auto-media-dashboard/internal/config"
)

// RegisterServices is installed inside the dashboard login gate. Each service
// keeps its own login and receives no dashboard credentials or injected API keys.
func RegisterServices(mux *http.ServeMux, cfg config.Config) error {
	for prefix, address := range map[string]string{
		"/prowlarr": cfg.ProwlarrURL, "/radarr": cfg.RadarrURL,
		"/sonarr": cfg.SonarrURL, "/qbittorrent": cfg.QBURL,
	} {
		target, err := url.Parse(address)
		if err != nil || target.Host == "" || target.User != nil || target.RawQuery != "" ||
			(target.Scheme != "http" && target.Scheme != "https") {
			return fmt.Errorf("invalid internal service URL for %s", prefix)
		}
		if prefix != "/qbittorrent" && target.Path != prefix {
			return fmt.Errorf("internal service URL must include %s", prefix)
		}
		proxy := &httputil.ReverseProxy{
			Rewrite: func(p *httputil.ProxyRequest) {
				p.SetURL(target)
				p.Out.Host = p.In.Host
				p.Out.Header.Set("X-Forwarded-Host", p.In.Host)
				p.Out.Header.Set("X-Forwarded-Proto", "https")
				p.Out.Header.Del("Cookie")
				for _, cookie := range p.In.Cookies() {
					if cookie.Name != sessionCookie {
						p.Out.AddCookie(cookie)
					}
				}
			},
			ModifyResponse: func(res *http.Response) error {
				res.Header.Del("WWW-Authenticate")
				cookies := res.Cookies()
				res.Header.Del("Set-Cookie")
				for _, c := range cookies {
					if c.Name == sessionCookie {
						continue
					}
					c.Domain, c.Path, c.Secure = "", prefix+"/", true
					res.Header.Add("Set-Cookie", c.String())
				}
				// Internal services may see HTTP even when Caddy terminates HTTPS.
				if loc := res.Header.Get("Location"); loc != "" {
					u, err := url.Parse(loc)
					if err != nil || (u.Host != "" && u.Host != target.Host && u.Host != res.Request.Host) {
						return fmt.Errorf("unexpected service redirect")
					}
					if strings.HasPrefix(u.Path, "/") {
						if !strings.HasPrefix(u.Path, prefix+"/") {
							u.Path, u.RawPath = prefix+u.Path, ""
						}
						res.Header.Set("Location", u.RequestURI())
					}
				}
				return nil
			},
		}
		mux.Handle(prefix+"/", http.StripPrefix(prefix, proxy))
	}
	mux.HandleFunc("GET /aria2", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/aria2/", http.StatusSeeOther)
	})
	return nil
}

func serviceRoot(path string) bool {
	switch path {
	case "/prowlarr/", "/radarr/", "/sonarr/", "/qbittorrent/", "/aria2/":
		return true
	}
	return false
}

// Radarr's search worker uses importScripts("/<chunk>.js") even with UrlBase.
// Redirect only that worker's imports so the browser sends the scoped auth cookie.
var radarrChunk = regexp.MustCompile(`^/[0-9]+-[0-9a-f]{20}\.js$`)

func radarrWorkerImport(r *http.Request) bool {
	if r.Method != http.MethodGet || !radarrChunk.MatchString(r.URL.Path) {
		return false
	}
	ref, err := url.Parse(r.Referer())
	return err == nil && ref.Host == r.Host && strings.HasPrefix(ref.Path, "/radarr/") &&
		radarrChunk.MatchString(strings.TrimPrefix(ref.Path, "/radarr"))
}
