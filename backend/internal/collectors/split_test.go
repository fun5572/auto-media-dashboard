package collectors

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"

	"auto-media-dashboard/internal/config"
)

func TestJellyfinDisabled(t *testing.T) {
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	defer s.Close()
	t.Setenv("JELLYFIN_ENABLED", "false")
	t.Setenv("JELLYFIN_INTERNAL_URL", s.URL)
	t.Setenv("HOMEPAGE_VAR_JELLYFIN_KEY", "example")
	st, _ := NewJellyfinCollector(config.Load()).CollectWithIDs(context.Background())
	if hits.Load() != 0 || st.Configured || st.HasKey || st.Online {
		t.Fatal("disabled collector must not contact or advertise Jellyfin")
	}
}

func TestServiceCredentialsStayAtConfiguredEndpoint(t *testing.T) {
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	defer other.Close()
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer service.Close()
	cfg := config.Config{ProwlarrURL: service.URL, ProwlarrKey: "test", QBURL: service.URL,
		QBUser: "test", QBPass: "test", Aria2URL: service.URL, Aria2Secret: "test", JellyfinURL: service.URL, JellyfinKey: "test"}
	ctx := context.Background()
	arr := NewArrCollector(cfg)
	_, _ = arr.doJSON(ctx, "GET", service.URL, cfg.ProwlarrKey, nil, nil)
	_, _ = arr.SearchProwlarr(ctx, "example")
	d := NewDownloadsCollector(cfg)
	_ = d.loginQB(ctx)
	_, _, _ = d.aria2Call(ctx, "aria2.getVersion")
	_, _ = NewJellyfinCollector(cfg).doGet(ctx, service.URL, "/test", nil)
	if hits.Load() != 0 {
		t.Fatalf("followed %d redirects outside configured endpoints", hits.Load())
	}
}

func TestQBLoginNoContent(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "SID", Value: "example", Path: "/"})
		w.WriteHeader(http.StatusNoContent)
	}))
	defer s.Close()
	d := NewDownloadsCollector(config.Config{QBURL: s.URL, QBUser: "admin", QBPass: "test"})
	if err := d.loginQB(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestProwlarrDoesNotExposeAPIKey(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"downloadUrl":"http://prowlarr/download?apikey=examplekey","infoHash":"abc123"}]`))
	}))
	defer s.Close()
	a := NewArrCollector(config.Config{ProwlarrURL: s.URL, ProwlarrKey: "examplekey"})
	rows, err := a.SearchProwlarr(context.Background(), "movie")
	if err != nil || len(rows) != 1 || rows[0].DownloadURL != "" || rows[0].MagnetURL == "" {
		t.Fatal("do not return private URLs when displaying search results")
	}
}

func TestSeriesSearchOnAdd(t *testing.T) {
	for _, serial := range []bool{true, false} {
		wantProfile := 1
		if serial {
			wantProfile = 9
		}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v3/qualityprofile" {
				w.Write([]byte(`[{"id":1,"name":"Any"},{"id":9,"name":"HD-1080p"}]`))
				return
			}
			var body struct {
				Monitored        bool
				QualityProfileID int
				AddOptions       map[string]bool
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			search, ok := body.AddOptions["searchForMissingEpisodes"]
			if !ok || !body.Monitored || search == serial || body.QualityProfileID != wantProfile {
				t.Errorf("serial=%v got %+v", serial, body)
			}
			w.WriteHeader(http.StatusCreated)
		}))
		t.Setenv("SONARR_EPISODE_QUEUE", strconv.FormatBool(serial))
		cfg := config.Load()
		cfg.SonarrKey, cfg.SonarrURL = "example", server.URL
		err := NewArrCollector(cfg).AddSeries(context.Background(), map[string]interface{}{}, 1, "/tv")
		server.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
}
