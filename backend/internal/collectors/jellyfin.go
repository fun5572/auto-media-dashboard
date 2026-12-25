package collectors

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sync"
	"time"

	"auto-media-dashboard/internal/config"
	"auto-media-dashboard/internal/state"
)

type JellyfinCollector struct {
	cfg      config.Config
	client   *http.Client
	resolved string
	mu       sync.Mutex
}

func NewJellyfinCollector(cfg config.Config) *JellyfinCollector {
	return &JellyfinCollector{
		cfg: cfg,
		client: &http.Client{
			CheckRedirect: rejectServiceRedirect,
			Transport: &http.Transport{
				MaxIdleConns:        16,
				MaxIdleConnsPerHost: 8,
				IdleConnTimeout:     90 * time.Second,
			},
			Timeout: 3 * time.Second,
		},
		resolved: cfg.JellyfinURL,
	}
}

func (j *JellyfinCollector) doGet(ctx context.Context, base, path string, out interface{}) (float64, error) {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	if err != nil {
		return 0, err
	}
	if j.cfg.JellyfinKey != "" {
		req.Header.Set("Authorization", fmt.Sprintf(`MediaBrowser Token="%s"`, j.cfg.JellyfinKey))
	}
	resp, err := j.client.Do(req)
	lat := float64(int(float64(time.Since(start).Microseconds())/100.0)) / 10.0
	if err != nil {
		return lat, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return lat, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return lat, err
		}
	}
	return lat, nil
}

func (j *JellyfinCollector) Collect(ctx context.Context) state.JellyfinState {
	st := state.JellyfinState{
		Configured:   j.cfg.JellyfinURL != "",
		HasKey:       j.cfg.JellyfinKey != "",
		ExternalPort: j.cfg.JellyfinExternalPort,
		Sessions:     []state.JellyfinSession{},
		RecentItems:  []state.JellyfinItem{},
	}

	if !st.Configured {
		return st
	}

	j.mu.Lock()
	base := j.resolved
	j.mu.Unlock()

	var pub struct {
		ServerName string `json:"ServerName"`
		Version    string `json:"Version"`
	}
	lat, err := j.doGet(ctx, base, "/System/Info/Public", &pub)
	if err != nil && os.Getenv("JELLYFIN_INTERNAL_URL") == "" && base != "http://jellyfin:8096" {
		// Auto-fallback to Docker service hostname if host.docker.internal is unreachable
		if lat2, err2 := j.doGet(ctx, "http://jellyfin:8096", "/System/Info/Public", &pub); err2 == nil {
			j.mu.Lock()
			j.resolved = "http://jellyfin:8096"
			j.mu.Unlock()
			base = "http://jellyfin:8096"
			lat = lat2
			err = nil
		}
	}

	st.LatencyMs = lat
	if err != nil {
		st.Error = err.Error()
		return st
	}

	st.Online = true
	st.ServerName = pub.ServerName
	st.Version = pub.Version

	if j.cfg.JellyfinKey == "" {
		return st
	}

	type rawSession struct {
		ID                 string `json:"Id"`
		UserName           string `json:"UserName"`
		Client             string `json:"Client"`
		DeviceName         string `json:"DeviceName"`
		PlayState          *struct {
			IsPaused          bool   `json:"IsPaused"`
			PositionTicks     int64  `json:"PositionTicks"`
			PlayMethod        string `json:"PlayMethod"`
		} `json:"PlayState"`
		NowPlayingItem *struct {
			Name         string `json:"Name"`
			Type         string `json:"Type"`
			SeriesName   string `json:"SeriesName"`
			RunTimeTicks int64  `json:"RunTimeTicks"`
		} `json:"NowPlayingItem"`
	}
	type rawCounts struct {
		MovieCount   int `json:"MovieCount"`
		SeriesCount  int `json:"SeriesCount"`
		EpisodeCount int `json:"EpisodeCount"`
	}
	type rawItemsResp struct {
		Items []struct {
			ID          string `json:"Id"`
			Name        string `json:"Name"`
			Type        string `json:"Type"`
			Year        int    `json:"ProductionYear"`
			SeriesName  string `json:"SeriesName"`
			DateCreated string `json:"DateCreated"`
		} `json:"Items"`
	}

	var (
		wg       sync.WaitGroup
		sessions []rawSession
		counts   rawCounts
		recent   rawItemsResp
	)

	wg.Add(3)
	go func() {
		defer wg.Done()
		_, _ = j.doGet(ctx, base, "/Sessions", &sessions)
	}()
	go func() {
		defer wg.Done()
		_, _ = j.doGet(ctx, base, "/Items/Counts", &counts)
	}()
	go func() {
		defer wg.Done()
		_, _ = j.doGet(ctx, base, "/Items?Recursive=true&SortBy=DateCreated&SortOrder=Descending&Limit=10&IncludeItemTypes=Movie,Series", &recent)
	}()
	wg.Wait()

	st.MovieCount = counts.MovieCount
	st.SeriesCount = counts.SeriesCount
	st.EpisodeCount = counts.EpisodeCount

	for _, s := range sessions {
		if s.NowPlayingItem == nil {
			continue
		}
		np := s.NowPlayingItem.Name
		if s.NowPlayingItem.SeriesName != "" {
			np = s.NowPlayingItem.SeriesName + " · " + np
		}
		var pct float64
		var paused bool
		var method string
		if s.PlayState != nil {
			paused = s.PlayState.IsPaused
			method = s.PlayState.PlayMethod
			if s.NowPlayingItem.RunTimeTicks > 0 {
				pct = float64(int(float64(s.PlayState.PositionTicks)/float64(s.NowPlayingItem.RunTimeTicks)*1000)) / 10
			}
		}
		st.Sessions = append(st.Sessions, state.JellyfinSession{
			ID:          s.ID,
			UserName:    s.UserName,
			Client:      s.Client,
			DeviceName:  s.DeviceName,
			NowPlaying:  np,
			MediaType:   s.NowPlayingItem.Type,
			ProgressPct: pct,
			IsPaused:    paused,
			PlayMethod:  method,
		})
	}
	st.ActiveStreams = len(st.Sessions)

	for _, it := range recent.Items {
		st.RecentItems = append(st.RecentItems, state.JellyfinItem{
			ID:      it.ID,
			Name:    it.Name,
			Type:    it.Type,
			Year:    it.Year,
			Series:  it.SeriesName,
			AddedAt: it.DateCreated,
		})
	}

	return st
}

type JellyfinIDMap struct {
	ByTmdb map[int]string
	ByTvdb map[int]string
}

func (j *JellyfinCollector) CollectWithIDs(ctx context.Context) (state.JellyfinState, JellyfinIDMap) {
	st := j.Collect(ctx)
	ids := JellyfinIDMap{
		ByTmdb: map[int]string{},
		ByTvdb: map[int]string{},
	}
	if !st.Online || j.cfg.JellyfinKey == "" {
		return st, ids
	}
	j.mu.Lock()
	base := j.resolved
	j.mu.Unlock()

	var resp struct {
		Items []struct {
			ID          string            `json:"Id"`
			ProviderIds map[string]string `json:"ProviderIds"`
		} `json:"Items"`
	}
	if _, err := j.doGet(ctx, base, "/Items?Recursive=true&IncludeItemTypes=Movie,Series&Fields=ProviderIds", &resp); err == nil {
		for _, it := range resp.Items {
			if t, ok := it.ProviderIds["Tmdb"]; ok && t != "" {
				var v int
				if _, err := fmt.Sscanf(t, "%d", &v); err == nil && v > 0 {
					ids.ByTmdb[v] = it.ID
				}
			}
			if t, ok := it.ProviderIds["Tvdb"]; ok && t != "" {
				var v int
				if _, err := fmt.Sscanf(t, "%d", &v); err == nil && v > 0 {
					ids.ByTvdb[v] = it.ID
				}
			}
		}
	}
	return st, ids
}
