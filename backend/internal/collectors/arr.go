package collectors

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"auto-media-dashboard/internal/config"
	"auto-media-dashboard/internal/state"
)

// API keys and replayable login/RPC bodies must never follow a service redirect.
func rejectServiceRedirect(_ *http.Request, _ []*http.Request) error {
	return http.ErrUseLastResponse
}

type ArrCollector struct {
	cfg    config.Config
	client *http.Client
}

func NewArrCollector(cfg config.Config) *ArrCollector {
	transport := &http.Transport{
		MaxIdleConns:        60,
		MaxIdleConnsPerHost: 20,
		IdleConnTimeout:     90 * time.Second,
	}
	return &ArrCollector{
		cfg: cfg,
		client: &http.Client{
			CheckRedirect: rejectServiceRedirect,
			Transport:     transport,
			Timeout:       5 * time.Second,
		},
	}
}

func (a *ArrCollector) doJSON(ctx context.Context, method, fullURL, apiKey string, body interface{}, out interface{}) (float64, error) {
	start := time.Now()
	var bodyReader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		return 0, err
	}
	req.Header.Set("X-Api-Key", apiKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.client.Do(req)
	lat := float64(int(float64(time.Since(start).Microseconds())/100.0)) / 10.0
	if err != nil {
		return lat, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return lat, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(msg))
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return lat, err
		}
	}
	return lat, nil
}

type ArrBundle struct {
	Prowlarr state.ProwlarrState
	Radarr   state.RadarrState
	Sonarr   state.SonarrState
	Alerts   []state.HealthAlert
	ArrQueue []state.ArrQueueItem
	Calendar []state.CalendarItem
	Wanted   []state.WantedItem
	Library  []state.LibraryItem
}

func (a *ArrCollector) CollectAll(ctx context.Context) ArrBundle {
	var (
		wg       sync.WaitGroup
		prowlarr state.ProwlarrState
		pAlerts  []state.HealthAlert

		radarr   state.RadarrState
		rAlerts  []state.HealthAlert
		rQueue   []state.ArrQueueItem
		rCal     []state.CalendarItem
		rWanted  []state.WantedItem
		rLib     []state.LibraryItem

		sonarr  state.SonarrState
		sAlerts []state.HealthAlert
		sQueue  []state.ArrQueueItem
		sCal    []state.CalendarItem
		sWanted []state.WantedItem
		sLib    []state.LibraryItem
	)

	wg.Add(3)
	go func() {
		defer wg.Done()
		prowlarr, pAlerts = a.collectProwlarr(ctx)
	}()
	go func() {
		defer wg.Done()
		radarr, rAlerts, rQueue, rCal, rWanted, rLib = a.collectRadarr(ctx)
	}()
	go func() {
		defer wg.Done()
		sonarr, sAlerts, sQueue, sCal, sWanted, sLib = a.collectSonarr(ctx)
	}()
	wg.Wait()

	alerts := make([]state.HealthAlert, 0, len(pAlerts)+len(rAlerts)+len(sAlerts))
	alerts = append(alerts, pAlerts...)
	alerts = append(alerts, rAlerts...)
	alerts = append(alerts, sAlerts...)

	queue := make([]state.ArrQueueItem, 0, len(rQueue)+len(sQueue))
	queue = append(queue, rQueue...)
	queue = append(queue, sQueue...)

	cal := make([]state.CalendarItem, 0, len(rCal)+len(sCal))
	cal = append(cal, rCal...)
	cal = append(cal, sCal...)
	sort.Slice(cal, func(i, j int) bool {
		return cal[i].ReleaseDate < cal[j].ReleaseDate
	})

	wanted := make([]state.WantedItem, 0, len(rWanted)+len(sWanted))
	wanted = append(wanted, rWanted...)
	wanted = append(wanted, sWanted...)

	lib := make([]state.LibraryItem, 0, len(rLib)+len(sLib))
	lib = append(lib, rLib...)
	lib = append(lib, sLib...)

	return ArrBundle{
		Prowlarr: prowlarr,
		Radarr:   radarr,
		Sonarr:   sonarr,
		Alerts:   alerts,
		ArrQueue: queue,
		Calendar: cal,
		Wanted:   wanted,
		Library:  mergeManualLibrary(lib, "/logs/manual-library.json"),
	}
}

func (a *ArrCollector) collectProwlarr(ctx context.Context) (state.ProwlarrState, []state.HealthAlert) {
	st := state.ProwlarrState{
		Configured:   a.cfg.ProwlarrKey != "",
		ExternalPort: a.cfg.ProwlarrExternalPort,
		Indexers:     []state.IndexerInfo{},
	}
	if !st.Configured {
		return st, nil
	}

	type rawIndexer struct {
		ID       int    `json:"id"`
		Name     string `json:"name"`
		Protocol string `json:"protocol"`
		Privacy  string `json:"privacy"`
		Enable   bool   `json:"enable"`
	}
	type rawStatus struct {
		IndexerID    int    `json:"indexerId"`
		DisabledTill string `json:"disabledTill"`
	}
	type rawStats struct {
		Indexers []struct {
			IndexerID             int `json:"indexerId"`
			NumberOfQueries       int `json:"numberOfQueries"`
			NumberOfGrabs         int `json:"numberOfGrabs"`
			NumberOfFailedQueries int `json:"numberOfFailedQueries"`
			NumberOfFailedGrabs   int `json:"numberOfFailedGrabs"`
		} `json:"indexers"`
	}
	type rawHealth struct {
		Type    string `json:"type"`
		Message string `json:"message"`
		WikiURL string `json:"wikiUrl"`
	}

	var (
		wg        sync.WaitGroup
		indexers  []rawIndexer
		statuses  []rawStatus
		stats     rawStats
		healths   []rawHealth
		lat       float64
		mainErr   error
	)

	wg.Add(4)
	go func() {
		defer wg.Done()
		lat, mainErr = a.doJSON(ctx, http.MethodGet, a.cfg.ProwlarrURL+"/api/v1/indexer", a.cfg.ProwlarrKey, nil, &indexers)
	}()
	go func() {
		defer wg.Done()
		_, _ = a.doJSON(ctx, http.MethodGet, a.cfg.ProwlarrURL+"/api/v1/indexerstatus", a.cfg.ProwlarrKey, nil, &statuses)
	}()
	go func() {
		defer wg.Done()
		_, _ = a.doJSON(ctx, http.MethodGet, a.cfg.ProwlarrURL+"/api/v1/indexerstats", a.cfg.ProwlarrKey, nil, &stats)
	}()
	go func() {
		defer wg.Done()
		_, _ = a.doJSON(ctx, http.MethodGet, a.cfg.ProwlarrURL+"/api/v1/health", a.cfg.ProwlarrKey, nil, &healths)
	}()
	wg.Wait()

	st.LatencyMs = lat
	if mainErr != nil {
		st.Error = mainErr.Error()
		return st, nil
	}
	st.Online = true
	st.IndexersTotal = len(indexers)

	disabledMap := make(map[int]string, len(statuses))
	for _, s := range statuses {
		if s.DisabledTill != "" {
			disabledMap[s.IndexerID] = s.DisabledTill
		}
	}

	statMap := make(map[int]struct{ q, g, fq int }, len(stats.Indexers))
	for _, s := range stats.Indexers {
		statMap[s.IndexerID] = struct{ q, g, fq int }{
			q:  s.NumberOfQueries,
			g:  s.NumberOfGrabs,
			fq: s.NumberOfFailedQueries + s.NumberOfFailedGrabs,
		}
		st.QueriesTotal += s.NumberOfQueries
		st.GrabsTotal += s.NumberOfGrabs
		st.FailedQueries += s.NumberOfFailedQueries
	}

	for _, idx := range indexers {
		disabledTill := disabledMap[idx.ID]
		healthy := idx.Enable && disabledTill == ""
		if idx.Enable {
			st.IndexersEnabled++
			if healthy {
				st.IndexersHealthy++
			}
		}
		sm := statMap[idx.ID]
		st.Indexers = append(st.Indexers, state.IndexerInfo{
			ID:           idx.ID,
			Name:         idx.Name,
			Protocol:     idx.Protocol,
			Privacy:      idx.Privacy,
			Enabled:      idx.Enable,
			Healthy:      healthy,
			DisabledTill: disabledTill,
			FailCount:    sm.fq,
			Grabs:        sm.g,
			Queries:      sm.q,
		})
	}

	alerts := make([]state.HealthAlert, 0, len(healths))
	for _, h := range healths {
		alerts = append(alerts, state.HealthAlert{
			Source:  "Prowlarr",
			Type:    h.Type,
			Message: h.Message,
			WikiURL: h.WikiURL,
		})
	}
	return st, alerts
}

type arrImage struct {
	CoverType string `json:"coverType"`
	RemoteURL string `json:"remoteUrl"`
	URL       string `json:"url"`
}

func pickPoster(imgs []arrImage) string {
	for _, img := range imgs {
		if img.CoverType == "poster" && img.RemoteURL != "" {
			return img.RemoteURL
		}
	}
	return ""
}

func (a *ArrCollector) collectRadarr(ctx context.Context) (
	state.RadarrState, []state.HealthAlert, []state.ArrQueueItem, []state.CalendarItem, []state.WantedItem, []state.LibraryItem,
) {
	st := state.RadarrState{
		Configured:      a.cfg.RadarrKey != "",
		ExternalPort:    a.cfg.RadarrExternalPort,
		RootFolders:     []state.RootFolder{},
		QualityProfiles: []state.QualityProfile{},
	}
	if !st.Configured {
		return st, nil, nil, nil, nil, nil
	}

	type rawMovie struct {
		ID         int        `json:"id"`
		Title      string     `json:"title"`
		Year       int        `json:"year"`
		Status     string     `json:"status"`
		Monitored  bool       `json:"monitored"`
		HasFile    bool       `json:"hasFile"`
		IsAvail    bool       `json:"isAvailable"`
		SizeOnDisk int64      `json:"sizeOnDisk"`
		TmdbID     int        `json:"tmdbId"`
		Overview   string     `json:"overview"`
		InCinemas  string     `json:"inCinemas"`
		Digital    string     `json:"digitalRelease"`
		Images     []arrImage `json:"images"`
		Ratings    struct {
			Tmdb struct {
				Value float64 `json:"value"`
			} `json:"tmdb"`
		} `json:"ratings"`
		MovieFile *struct {
			Quality struct {
				Quality struct {
					Name string `json:"name"`
				} `json:"quality"`
			} `json:"quality"`
		} `json:"movieFile"`
	}
	type rawHealth struct {
		Type    string `json:"type"`
		Message string `json:"message"`
		WikiURL string `json:"wikiUrl"`
	}
	type rawQueueResp struct {
		TotalRecords int `json:"totalRecords"`
		Records      []struct {
			ID                    int     `json:"id"`
			Title                 string  `json:"title"`
			Status                string  `json:"status"`
			TrackedDownloadState  string  `json:"trackedDownloadState"`
			DownloadClient        string  `json:"downloadClient"`
			Protocol              string  `json:"protocol"`
			Size                  float64 `json:"size"`
			SizeLeft              float64 `json:"sizeleft"`
			TimeLeft              string  `json:"timeleft"`
			ErrorMessage          string  `json:"errorMessage"`
			Movie                 *struct {
				Title string `json:"title"`
			} `json:"movie"`
		} `json:"records"`
	}

	now := time.Now().UTC()
	calURL := fmt.Sprintf("%s/api/v3/calendar?start=%s&end=%s",
		a.cfg.RadarrURL,
		now.Add(-24*time.Hour).Format("2006-01-02"),
		now.Add(14*24*time.Hour).Format("2006-01-02"),
	)

	var (
		wg       sync.WaitGroup
		movies   []rawMovie
		healths  []rawHealth
		queue    rawQueueResp
		calRaw   []rawMovie
		roots    []state.RootFolder
		profiles []state.QualityProfile
		lat      float64
		mainErr  error
	)

	wg.Add(6)
	go func() {
		defer wg.Done()
		lat, mainErr = a.doJSON(ctx, http.MethodGet, a.cfg.RadarrURL+"/api/v3/movie", a.cfg.RadarrKey, nil, &movies)
	}()
	go func() {
		defer wg.Done()
		_, _ = a.doJSON(ctx, http.MethodGet, a.cfg.RadarrURL+"/api/v3/health", a.cfg.RadarrKey, nil, &healths)
	}()
	go func() {
		defer wg.Done()
		_, _ = a.doJSON(ctx, http.MethodGet, a.cfg.RadarrURL+"/api/v3/queue?pageSize=30&includeMovie=true", a.cfg.RadarrKey, nil, &queue)
	}()
	go func() {
		defer wg.Done()
		_, _ = a.doJSON(ctx, http.MethodGet, calURL, a.cfg.RadarrKey, nil, &calRaw)
	}()
	go func() {
		defer wg.Done()
		_, _ = a.doJSON(ctx, http.MethodGet, a.cfg.RadarrURL+"/api/v3/rootfolder", a.cfg.RadarrKey, nil, &roots)
	}()
	go func() {
		defer wg.Done()
		_, _ = a.doJSON(ctx, http.MethodGet, a.cfg.RadarrURL+"/api/v3/qualityprofile", a.cfg.RadarrKey, nil, &profiles)
	}()
	wg.Wait()

	st.LatencyMs = lat
	if mainErr != nil {
		st.Error = mainErr.Error()
		return st, nil, nil, nil, nil, nil
	}
	st.Online = true
	st.MoviesTotal = len(movies)
	st.QueueCount = queue.TotalRecords
	if roots != nil {
		st.RootFolders = roots
	}
	if profiles != nil {
		st.QualityProfiles = profiles
	}

	wanted := make([]state.WantedItem, 0, 16)
	lib := make([]state.LibraryItem, 0, len(movies))

	for _, m := range movies {
		if m.Monitored {
			st.Monitored++
		}
		if m.HasFile {
			st.Downloaded++
		} else if m.Monitored && m.IsAvail {
			st.Missing++
			if len(wanted) < 20 {
				wanted = append(wanted, state.WantedItem{
					ID:          m.ID,
					ItemID:      m.ID,
					Service:     "radarr",
					Title:       m.Title,
					SubTitle:    strconv.Itoa(m.Year),
					ReleaseDate: m.Digital,
					Monitored:   m.Monitored,
				})
			}
		}
		st.SizeOnDisk += m.SizeOnDisk
		quality := ""
		if m.MovieFile != nil {
			quality = m.MovieFile.Quality.Quality.Name
		}
		lib = append(lib, state.LibraryItem{
			ID:         m.ID,
			Service:    "radarr",
			Title:      m.Title,
			Year:       m.Year,
			Status:     m.Status,
			Monitored:  m.Monitored,
			HasFile:    m.HasFile,
			SizeOnDisk: m.SizeOnDisk,
			Quality:    quality,
			PosterURL:  pickPoster(m.Images),
			TmdbID:     m.TmdbID,
			Rating:     m.Ratings.Tmdb.Value,
		})
	}

	alerts := make([]state.HealthAlert, 0, len(healths))
	for _, h := range healths {
		alerts = append(alerts, state.HealthAlert{
			Source:  "Radarr",
			Type:    h.Type,
			Message: h.Message,
			WikiURL: h.WikiURL,
		})
	}

	arrQueue := make([]state.ArrQueueItem, 0, len(queue.Records))
	for _, q := range queue.Records {
		pct := 0.0
		if q.Size > 0 {
			pct = float64(int(((q.Size-q.SizeLeft)/q.Size)*1000)) / 10
		}
		title := q.Title
		sub := ""
		if q.Movie != nil && q.Movie.Title != "" {
			sub = q.Title
			title = q.Movie.Title
		}
		arrQueue = append(arrQueue, state.ArrQueueItem{
			ID:             q.ID,
			Service:        "radarr",
			Title:          title,
			SubTitle:       sub,
			Status:         q.Status,
			TrackedState:   q.TrackedDownloadState,
			DownloadClient: q.DownloadClient,
			Protocol:       q.Protocol,
			Size:           q.Size,
			SizeLeft:       q.SizeLeft,
			Progress:       pct,
			TimeLeft:       q.TimeLeft,
			ErrorMessage:   q.ErrorMessage,
		})
	}

	cal := make([]state.CalendarItem, 0, len(calRaw))
	for _, m := range calRaw {
		rel := m.Digital
		if rel == "" {
			rel = m.InCinemas
		}
		cal = append(cal, state.CalendarItem{
			ID:          m.ID,
			Service:     "radarr",
			Title:       m.Title,
			SubTitle:    strconv.Itoa(m.Year),
			ReleaseDate: rel,
			HasFile:     m.HasFile,
			Monitored:   m.Monitored,
			Overview:    m.Overview,
			PosterURL:   pickPoster(m.Images),
		})
	}

	return st, alerts, arrQueue, cal, wanted, lib
}

func (a *ArrCollector) collectSonarr(ctx context.Context) (
	state.SonarrState, []state.HealthAlert, []state.ArrQueueItem, []state.CalendarItem, []state.WantedItem, []state.LibraryItem,
) {
	st := state.SonarrState{
		Configured:      a.cfg.SonarrKey != "",
		ExternalPort:    a.cfg.SonarrExternalPort,
		RootFolders:     []state.RootFolder{},
		QualityProfiles: []state.QualityProfile{},
	}
	if !st.Configured {
		return st, nil, nil, nil, nil, nil
	}

	type rawSeries struct {
		ID         int        `json:"id"`
		Title      string     `json:"title"`
		Year       int        `json:"year"`
		Status     string     `json:"status"`
		Monitored  bool       `json:"monitored"`
		TvdbID     int        `json:"tvdbId"`
		Images     []arrImage `json:"images"`
		Ratings    struct {
			Value float64 `json:"value"`
		} `json:"ratings"`
		Statistics struct {
			EpisodeFileCount  int   `json:"episodeFileCount"`
			EpisodeCount      int   `json:"episodeCount"`
			TotalEpisodeCount int   `json:"totalEpisodeCount"`
			SizeOnDisk        int64 `json:"sizeOnDisk"`
		} `json:"statistics"`
	}
	type rawHealth struct {
		Type    string `json:"type"`
		Message string `json:"message"`
		WikiURL string `json:"wikiUrl"`
	}
	type rawQueueResp struct {
		TotalRecords int `json:"totalRecords"`
		Records      []struct {
			ID                   int     `json:"id"`
			Title                string  `json:"title"`
			Status               string  `json:"status"`
			TrackedDownloadState string  `json:"trackedDownloadState"`
			DownloadClient       string  `json:"downloadClient"`
			Protocol             string  `json:"protocol"`
			Size                 float64 `json:"size"`
			SizeLeft             float64 `json:"sizeleft"`
			TimeLeft             string  `json:"timeleft"`
			ErrorMessage         string  `json:"errorMessage"`
			Series               *struct {
				Title string `json:"title"`
			} `json:"series"`
			Episode *struct {
				SeasonNumber  int    `json:"seasonNumber"`
				EpisodeNumber int    `json:"episodeNumber"`
				Title         string `json:"title"`
			} `json:"episode"`
		} `json:"records"`
	}
	type rawEpisode struct {
		ID            int    `json:"id"`
		Title         string `json:"title"`
		SeasonNumber  int    `json:"seasonNumber"`
		EpisodeNumber int    `json:"episodeNumber"`
		AirDateUTC    string `json:"airDateUtc"`
		HasFile       bool   `json:"hasFile"`
		Monitored     bool   `json:"monitored"`
		Overview      string `json:"overview"`
		Series        *struct {
			Title  string     `json:"title"`
			Images []arrImage `json:"images"`
		} `json:"series"`
	}
	type rawMissingResp struct {
		Records []rawEpisode `json:"records"`
	}

	now := time.Now().UTC()
	calURL := fmt.Sprintf("%s/api/v3/calendar?start=%s&end=%s&includeSeries=true",
		a.cfg.SonarrURL,
		now.Add(-24*time.Hour).Format("2006-01-02"),
		now.Add(14*24*time.Hour).Format("2006-01-02"),
	)

	var (
		wg       sync.WaitGroup
		series   []rawSeries
		healths  []rawHealth
		queue    rawQueueResp
		calRaw   []rawEpisode
		missing  rawMissingResp
		roots    []state.RootFolder
		profiles []state.QualityProfile
		lat      float64
		mainErr  error
	)

	wg.Add(7)
	go func() {
		defer wg.Done()
		lat, mainErr = a.doJSON(ctx, http.MethodGet, a.cfg.SonarrURL+"/api/v3/series", a.cfg.SonarrKey, nil, &series)
	}()
	go func() {
		defer wg.Done()
		_, _ = a.doJSON(ctx, http.MethodGet, a.cfg.SonarrURL+"/api/v3/health", a.cfg.SonarrKey, nil, &healths)
	}()
	go func() {
		defer wg.Done()
		_, _ = a.doJSON(ctx, http.MethodGet, a.cfg.SonarrURL+"/api/v3/queue?pageSize=30&includeSeries=true&includeEpisode=true", a.cfg.SonarrKey, nil, &queue)
	}()
	go func() {
		defer wg.Done()
		_, _ = a.doJSON(ctx, http.MethodGet, calURL, a.cfg.SonarrKey, nil, &calRaw)
	}()
	go func() {
		defer wg.Done()
		_, _ = a.doJSON(ctx, http.MethodGet, a.cfg.SonarrURL+"/api/v3/wanted/missing?pageSize=20&includeSeries=true&sortKey=airDateUtc&sortDirection=descending", a.cfg.SonarrKey, nil, &missing)
	}()
	go func() {
		defer wg.Done()
		_, _ = a.doJSON(ctx, http.MethodGet, a.cfg.SonarrURL+"/api/v3/rootfolder", a.cfg.SonarrKey, nil, &roots)
	}()
	go func() {
		defer wg.Done()
		_, _ = a.doJSON(ctx, http.MethodGet, a.cfg.SonarrURL+"/api/v3/qualityprofile", a.cfg.SonarrKey, nil, &profiles)
	}()
	wg.Wait()

	st.LatencyMs = lat
	if mainErr != nil {
		st.Error = mainErr.Error()
		return st, nil, nil, nil, nil, nil
	}
	st.Online = true
	st.SeriesTotal = len(series)
	st.QueueCount = queue.TotalRecords
	if roots != nil {
		st.RootFolders = roots
	}
	if profiles != nil {
		st.QualityProfiles = profiles
	}

	lib := make([]state.LibraryItem, 0, len(series))
	for _, s := range series {
		if s.Monitored {
			st.Monitored++
		}
		st.EpisodesTotal += s.Statistics.EpisodeCount
		st.EpisodesHave += s.Statistics.EpisodeFileCount
		if s.Statistics.EpisodeCount > s.Statistics.EpisodeFileCount && s.Monitored {
			st.Missing += s.Statistics.EpisodeCount - s.Statistics.EpisodeFileCount
		}
		st.SizeOnDisk += s.Statistics.SizeOnDisk

		lib = append(lib, state.LibraryItem{
			ID:         s.ID,
			Service:    "sonarr",
			Title:      s.Title,
			Year:       s.Year,
			Status:     s.Status,
			Monitored:  s.Monitored,
			HasFile:    s.Statistics.EpisodeFileCount > 0,
			SizeOnDisk: s.Statistics.SizeOnDisk,
			PosterURL:  pickPoster(s.Images),
			TvdbID:     s.TvdbID,
			Rating:     s.Ratings.Value,
			Episodes:   fmt.Sprintf("%d/%d", s.Statistics.EpisodeFileCount, s.Statistics.EpisodeCount),
		})
	}

	alerts := make([]state.HealthAlert, 0, len(healths))
	for _, h := range healths {
		alerts = append(alerts, state.HealthAlert{
			Source:  "Sonarr",
			Type:    h.Type,
			Message: h.Message,
			WikiURL: h.WikiURL,
		})
	}

	arrQueue := make([]state.ArrQueueItem, 0, len(queue.Records))
	for _, q := range queue.Records {
		pct := 0.0
		if q.Size > 0 {
			pct = float64(int(((q.Size-q.SizeLeft)/q.Size)*1000)) / 10
		}
		title := q.Title
		sub := ""
		if q.Series != nil {
			title = q.Series.Title
			if q.Episode != nil {
				sub = fmt.Sprintf("S%02dE%02d · %s", q.Episode.SeasonNumber, q.Episode.EpisodeNumber, q.Episode.Title)
			}
		}
		arrQueue = append(arrQueue, state.ArrQueueItem{
			ID:             q.ID,
			Service:        "sonarr",
			Title:          title,
			SubTitle:       sub,
			Status:         q.Status,
			TrackedState:   q.TrackedDownloadState,
			DownloadClient: q.DownloadClient,
			Protocol:       q.Protocol,
			Size:           q.Size,
			SizeLeft:       q.SizeLeft,
			Progress:       pct,
			TimeLeft:       q.TimeLeft,
			ErrorMessage:   q.ErrorMessage,
		})
	}

	cal := make([]state.CalendarItem, 0, len(calRaw))
	for _, ep := range calRaw {
		title := ep.Title
		poster := ""
		if ep.Series != nil {
			title = ep.Series.Title
			poster = pickPoster(ep.Series.Images)
		}
		cal = append(cal, state.CalendarItem{
			ID:          ep.ID,
			Service:     "sonarr",
			Title:       title,
			SubTitle:    fmt.Sprintf("S%02dE%02d · %s", ep.SeasonNumber, ep.EpisodeNumber, ep.Title),
			ReleaseDate: ep.AirDateUTC,
			HasFile:     ep.HasFile,
			Monitored:   ep.Monitored,
			Overview:    ep.Overview,
			PosterURL:   poster,
		})
	}

	wanted := make([]state.WantedItem, 0, len(missing.Records))
	for _, ep := range missing.Records {
		title := ep.Title
		if ep.Series != nil {
			title = ep.Series.Title
		}
		wanted = append(wanted, state.WantedItem{
			ID:          ep.ID,
			ItemID:      ep.ID,
			Service:     "sonarr",
			Title:       title,
			SubTitle:    fmt.Sprintf("S%02dE%02d · %s", ep.SeasonNumber, ep.EpisodeNumber, ep.Title),
			ReleaseDate: ep.AirDateUTC,
			Monitored:   ep.Monitored,
		})
	}

	return st, alerts, arrQueue, cal, wanted, lib
}

// --- Interactive *arr Operations ---

type LookupResult struct {
	Service   string  `json:"service"` // radarr | sonarr
	Title     string  `json:"title"`
	Year      int     `json:"year"`
	Overview  string  `json:"overview"`
	PosterURL string  `json:"posterUrl"`
	TmdbID    int     `json:"tmdbId,omitempty"`
	TvdbID    int     `json:"tvdbId,omitempty"`
	Rating    float64 `json:"rating,omitempty"`
	InLibrary bool    `json:"inLibrary"`
	LibraryID int     `json:"libraryId,omitempty"`
	Raw       json.RawMessage `json:"raw"`
}

func (a *ArrCollector) Lookup(ctx context.Context, kind, query string) ([]LookupResult, error) {
	var (
		wg      sync.WaitGroup
		movies  []LookupResult
		series  []LookupResult
		mErr    error
		sErr    error
	)

	q := url.QueryEscape(query)
	if (kind == "" || kind == "all" || kind == "movie") && a.cfg.RadarrKey != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var rawList []json.RawMessage
			_, mErr = a.doJSON(ctx, http.MethodGet, a.cfg.RadarrURL+"/api/v3/movie/lookup?term="+q, a.cfg.RadarrKey, nil, &rawList)
			if mErr != nil {
				return
			}
			for i, raw := range rawList {
				if i >= 15 {
					break
				}
				var m struct {
					ID       int        `json:"id"`
					Title    string     `json:"title"`
					Year     int        `json:"year"`
					Overview string     `json:"overview"`
					TmdbID   int        `json:"tmdbId"`
					Images   []arrImage `json:"images"`
					Ratings  struct {
						Tmdb struct {
							Value float64 `json:"value"`
						} `json:"tmdb"`
					} `json:"ratings"`
				}
				if json.Unmarshal(raw, &m) == nil {
					movies = append(movies, LookupResult{
						Service:   "radarr",
						Title:     m.Title,
						Year:      m.Year,
						Overview:  m.Overview,
						PosterURL: pickPoster(m.Images),
						TmdbID:    m.TmdbID,
						Rating:    m.Ratings.Tmdb.Value,
						InLibrary: m.ID > 0,
						LibraryID: m.ID,
						Raw:       raw,
					})
				}
			}
		}()
	}

	if (kind == "" || kind == "all" || kind == "tv") && a.cfg.SonarrKey != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var rawList []json.RawMessage
			_, sErr = a.doJSON(ctx, http.MethodGet, a.cfg.SonarrURL+"/api/v3/series/lookup?term="+q, a.cfg.SonarrKey, nil, &rawList)
			if sErr != nil {
				return
			}
			for i, raw := range rawList {
				if i >= 15 {
					break
				}
				var s struct {
					ID       int        `json:"id"`
					Title    string     `json:"title"`
					Year     int        `json:"year"`
					Overview string     `json:"overview"`
					TvdbID   int        `json:"tvdbId"`
					Images   []arrImage `json:"images"`
					Ratings  struct {
						Value float64 `json:"value"`
					} `json:"ratings"`
				}
				if json.Unmarshal(raw, &s) == nil {
					series = append(series, LookupResult{
						Service:   "sonarr",
						Title:     s.Title,
						Year:      s.Year,
						Overview:  s.Overview,
						PosterURL: pickPoster(s.Images),
						TvdbID:    s.TvdbID,
						Rating:    s.Ratings.Value,
						InLibrary: s.ID > 0,
						LibraryID: s.ID,
						Raw:       raw,
					})
				}
			}
		}()
	}

	wg.Wait()
	out := make([]LookupResult, 0, len(movies)+len(series))
	out = append(out, movies...)
	out = append(out, series...)
	if len(out) == 0 && mErr != nil && sErr != nil {
		return nil, mErr
	}
	return out, nil
}

func (a *ArrCollector) AddMovie(ctx context.Context, raw map[string]interface{}, qualityProfileID int, rootFolderPath string) error {
	if a.cfg.RadarrKey == "" {
		return fmt.Errorf("Radarr 未配置")
	}
	raw["qualityProfileId"] = qualityProfileID
	raw["rootFolderPath"] = rootFolderPath
	raw["monitored"] = true
	raw["addOptions"] = map[string]interface{}{"searchForMovie": true}
	_, err := a.doJSON(ctx, http.MethodPost, a.cfg.RadarrURL+"/api/v3/movie", a.cfg.RadarrKey, raw, nil)
	return err
}

func (a *ArrCollector) AddSeries(ctx context.Context, raw map[string]interface{}, qualityProfileID int, rootFolderPath string) error {
	if a.cfg.SonarrKey == "" {
		return fmt.Errorf("Sonarr 未配置")
	}
	if a.cfg.SonarrEpisodeQueue {
		var profiles []state.QualityProfile
		if _, err := a.doJSON(ctx, http.MethodGet, a.cfg.SonarrURL+"/api/v3/qualityprofile", a.cfg.SonarrKey, nil, &profiles); err != nil {
			return err
		}
		qualityProfileID = 0
		for _, profile := range profiles {
			if profile.Name == "HD-1080p" {
				qualityProfileID = profile.ID
				break
			}
		}
		if qualityProfileID == 0 {
			return fmt.Errorf("Sonarr 缺少 HD-1080p 质量配置")
		}
	}
	raw["qualityProfileId"] = qualityProfileID
	raw["rootFolderPath"] = rootFolderPath
	raw["monitored"] = true
	raw["seasonFolder"] = true
	raw["addOptions"] = map[string]interface{}{"searchForMissingEpisodes": !a.cfg.SonarrEpisodeQueue}
	_, err := a.doJSON(ctx, http.MethodPost, a.cfg.SonarrURL+"/api/v3/series", a.cfg.SonarrKey, raw, nil)
	return err
}

func (a *ArrCollector) TriggerSearch(ctx context.Context, service string, itemID int) error {
	switch service {
	case "radarr":
		_, err := a.doJSON(ctx, http.MethodPost, a.cfg.RadarrURL+"/api/v3/command", a.cfg.RadarrKey, map[string]interface{}{
			"name":     "MoviesSearch",
			"movieIds": []int{itemID},
		}, nil)
		return err
	case "sonarr":
		_, err := a.doJSON(ctx, http.MethodPost, a.cfg.SonarrURL+"/api/v3/command", a.cfg.SonarrKey, map[string]interface{}{
			"name":       "EpisodeSearch",
			"episodeIds": []int{itemID},
		}, nil)
		return err
	case "sonarr_series":
		_, err := a.doJSON(ctx, http.MethodPost, a.cfg.SonarrURL+"/api/v3/command", a.cfg.SonarrKey, map[string]interface{}{
			"name":     "SeriesSearch",
			"seriesId": itemID,
		}, nil)
		return err
	default:
		return fmt.Errorf("未知服务: %s", service)
	}
}

// SearchTitle resolves a localized title using the existing movie and series catalogs.
func (a *ArrCollector) SearchTitle(ctx context.Context, query string) string {
	rows, _ := a.Lookup(ctx, "all", query)
	var series, movies []string
	for _, row := range rows {
		if row.Service == "sonarr" {
			series = append(series, row.Title)
			continue
		}
		var details struct {
			OriginalTitle   string
			AlternateTitles []struct{ Title string }
		}
		if json.Unmarshal(row.Raw, &details) != nil {
			continue
		}
		match := strings.EqualFold(details.OriginalTitle, query)
		for _, alt := range details.AlternateTitles {
			match = match || strings.EqualFold(alt.Title, query)
		}
		if match {
			movies = append(movies, row.Title)
		}
	}
	if len(movies) == 1 {
		// A spin-off can list the parent show's exact localized title as an alias.
		if len(series) == 1 && strings.Contains(strings.ToLower(movies[0]), strings.ToLower(series[0])) {
			return series[0]
		}
		return movies[0]
	}
	if len(movies) == 0 && len(series) == 1 &&
		(len(rows) == 1 || strings.Contains(strings.ToLower(rows[0].Title), strings.ToLower(series[0]))) {
		return series[0]
	}
	return ""
}

type ProwlarrSearchResult struct {
	GUID        string `json:"guid"`
	Title       string `json:"title"`
	IndexerID   int    `json:"indexerId"`
	Indexer     string `json:"indexer"`
	Size        int64  `json:"size"`
	Seeders     *int   `json:"seeders"`
	Leechers    int    `json:"leechers"`
	Protocol    string `json:"protocol"`
	DownloadURL string `json:"downloadUrl"`
	MagnetURL   string `json:"magnetUrl"`
	InfoHash    string `json:"infoHash,omitempty"`
	InfoURL     string `json:"infoUrl"`
	PublishDate string `json:"publishDate"`
	Age         int    `json:"age"`
}

func (a *ArrCollector) SearchProwlarr(ctx context.Context, query string) ([]ProwlarrSearchResult, error) {
	rows, err := a.SearchIndexers(ctx, query)
	if len(rows) > 60 {
		rows = rows[:60]
	}
	return rows, err
}

// The magnet hub filters titles and duplicates before applying its own limit.
func (a *ArrCollector) SearchIndexers(ctx context.Context, query string, indexerIDs ...int) ([]ProwlarrSearchResult, error) {
	if a.cfg.ProwlarrKey == "" {
		return nil, fmt.Errorf("Prowlarr 未配置")
	}
	u := fmt.Sprintf("%s/api/v1/search?query=%s&type=search", a.cfg.ProwlarrURL, url.QueryEscape(query))
	for _, indexerID := range indexerIDs {
		u += fmt.Sprintf("&indexerIds=%d", indexerID)
	}
	var results []ProwlarrSearchResult
	// Prowlarr search across all indexers can take up to ~12s
	sCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(sCtx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Api-Key", a.cfg.ProwlarrKey)
	client := *a.client
	client.Timeout = 15 * time.Second
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Prowlarr HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&results); err != nil {
		return nil, err
	}
	for i := range results {
		// Prowlarr can return authenticated proxy links; don't surface them to clients.
		r := &results[i]
		for _, link := range []*string{&r.DownloadURL, &r.MagnetURL, &r.InfoURL, &r.GUID} {
			if strings.Contains(*link, a.cfg.ProwlarrKey) {
				*link = ""
			}
		}
		if r.MagnetURL == "" && strings.HasPrefix(r.GUID, "magnet:?") {
			r.MagnetURL = r.GUID
		}
		if results[i].MagnetURL == "" && results[i].InfoHash != "" {
			results[i].MagnetURL = fmt.Sprintf("magnet:?xt=urn:btih:%s&dn=%s", results[i].InfoHash, url.QueryEscape(results[i].Title))
		}
	}
	sort.SliceStable(results, func(i, j int) bool {
		left, right := results[i].Seeders, results[j].Seeders
		return left != nil && (right == nil || *left > *right)
	})
	return results, nil
}

func (a *ArrCollector) TestAllIndexers(ctx context.Context) error {
	if a.cfg.ProwlarrKey == "" {
		return fmt.Errorf("Prowlarr 未配置")
	}
	tCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	_, err := a.doJSON(tCtx, http.MethodPost, a.cfg.ProwlarrURL+"/api/v1/indexer/testall", a.cfg.ProwlarrKey, []interface{}{}, nil)
	return err
}

// AutoHealFailedIndexers re-tests failed Prowlarr indexers to clear transient alerts,
// disables indexers that have been failing continuously for >3 hours, and triggers
// ApplicationIndexerSync so Radarr/Sonarr alerts also clear automatically.
func (a *ArrCollector) AutoHealFailedIndexers(ctx context.Context) (int, int, error) {
	if a.cfg.ProwlarrKey == "" {
		return 0, 0, nil
	}
	hCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()

	type idxStatus struct {
		IndexerID      int    `json:"indexerId"`
		InitialFailure string `json:"initialFailure"`
		DisabledTill   string `json:"disabledTill"`
	}
	var before []idxStatus
	if _, err := a.doJSON(hCtx, http.MethodGet, a.cfg.ProwlarrURL+"/api/v1/indexerstatus", a.cfg.ProwlarrKey, nil, &before); err != nil {
		return 0, 0, err
	}
	if len(before) == 0 {
		return 0, 0, nil
	}

	// Re-test all indexers to recover transient failures
	_, _ = a.doJSON(hCtx, http.MethodPost, a.cfg.ProwlarrURL+"/api/v1/indexer/testall", a.cfg.ProwlarrKey, []interface{}{}, nil)

	var after []idxStatus
	if _, err := a.doJSON(hCtx, http.MethodGet, a.cfg.ProwlarrURL+"/api/v1/indexerstatus", a.cfg.ProwlarrKey, nil, &after); err != nil {
		return 0, 0, err
	}

	healed := len(before) - len(after)
	if healed < 0 {
		healed = 0
	}

	disabled := 0
	now := time.Now().UTC()
	for _, st := range after {
		if st.InitialFailure == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339, st.InitialFailure)
		if err != nil {
			continue
		}
		if now.Sub(t) >= 3*time.Hour {
			var idxObj map[string]interface{}
			u := fmt.Sprintf("%s/api/v1/indexer/%d", a.cfg.ProwlarrURL, st.IndexerID)
			if _, err := a.doJSON(hCtx, http.MethodGet, u, a.cfg.ProwlarrKey, nil, &idxObj); err == nil && idxObj != nil {
				if en, _ := idxObj["enable"].(bool); en {
					idxObj["enable"] = false
					if _, err := a.doJSON(hCtx, http.MethodPut, u, a.cfg.ProwlarrKey, idxObj, nil); err == nil {
						disabled++
					}
				}
			}
		}
	}

	if healed > 0 || disabled > 0 {
		_, _ = a.doJSON(hCtx, http.MethodPost, a.cfg.ProwlarrURL+"/api/v1/command", a.cfg.ProwlarrKey, map[string]interface{}{
			"name": "ApplicationIndexerSync",
		}, nil)
	}
	return healed, disabled, nil
}

func (a *ArrCollector) RemoveQueueItem(ctx context.Context, service string, id int, blocklist bool) error {
	var base, key string
	switch service {
	case "radarr":
		base, key = a.cfg.RadarrURL, a.cfg.RadarrKey
	case "sonarr":
		base, key = a.cfg.SonarrURL, a.cfg.SonarrKey
	default:
		return fmt.Errorf("未知服务: %s", service)
	}
	u := fmt.Sprintf("%s/api/v3/queue/%d?removeFromClient=true&blocklist=%v", base, id, blocklist)
	_, err := a.doJSON(ctx, http.MethodDelete, u, key, nil, nil)
	return err
}

type DiscoverItem struct {
	Service          string                 `json:"service"`
	Title            string                 `json:"title"`
	Year             int                    `json:"year"`
	Overview         string                 `json:"overview"`
	PosterURL        string                 `json:"posterUrl"`
	TmdbID           int                    `json:"tmdbId"`
	Rating           float64                `json:"rating"`
	Genres           []string               `json:"genres"`
	IsRecommendation bool                   `json:"isRecommendation"`
	IsTrending       bool                   `json:"isTrending"`
	IsPopular        bool                   `json:"isPopular"`
	InLibrary        bool                   `json:"inLibrary"`
	Raw              map[string]interface{} `json:"raw"`
}

func (a *ArrCollector) DiscoverMovies(ctx context.Context, inLibTmdb map[int]bool) ([]DiscoverItem, error) {
	if a.cfg.RadarrKey == "" {
		return []DiscoverItem{}, nil
	}
	dCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	u := a.cfg.RadarrURL + "/api/v3/importlist/movie?includeRecommendations=true&includeTrending=true&includePopular=true"
	var rawList []map[string]interface{}
	if _, err := a.doJSON(dCtx, http.MethodGet, u, a.cfg.RadarrKey, nil, &rawList); err != nil {
		return nil, err
	}

	toInt := func(v interface{}) int {
		if f, ok := v.(float64); ok {
			return int(f)
		}
		return 0
	}
	getPoster := func(m map[string]interface{}) string {
		if p, ok := m["remotePoster"].(string); ok && p != "" {
			return p
		}
		if imgs, ok := m["images"].([]interface{}); ok {
			for _, im := range imgs {
				if mp, ok := im.(map[string]interface{}); ok {
					if ct, _ := mp["coverType"].(string); ct == "poster" {
						if u, _ := mp["remoteUrl"].(string); u != "" {
							return u
						}
					}
				}
			}
		}
		return ""
	}
	getRating := func(v interface{}) float64 {
		rm, ok := v.(map[string]interface{})
		if !ok {
			return 0
		}
		for _, k := range []string{"tmdb", "imdb", "value"} {
			if k == "value" {
				if f, ok := rm[k].(float64); ok && f > 0 {
					return f
				}
			} else if sub, ok := rm[k].(map[string]interface{}); ok {
				if f, ok := sub["value"].(float64); ok && f > 0 {
					return f
				}
			}
		}
		return 0
	}

	out := make([]DiscoverItem, 0, len(rawList))
	for _, m := range rawList {
		tmdbID := toInt(m["tmdbId"])
		title, _ := m["title"].(string)
		if title == "" {
			continue
		}
		poster := getPoster(m)
		overview, _ := m["overview"].(string)
		var genres []string
		if gs, ok := m["genres"].([]interface{}); ok {
			for _, g := range gs {
				if s, ok := g.(string); ok {
					genres = append(genres, s)
				}
			}
		}
		rating := getRating(m["ratings"])
		isRec, _ := m["isRecommendation"].(bool)
		isTrd, _ := m["isTrending"].(bool)
		isPop, _ := m["isPopular"].(bool)
		inLib := inLibTmdb[tmdbID]
		if !inLib {
			if b, ok := m["isExisting"].(bool); ok && b {
				inLib = true
			}
		}

		out = append(out, DiscoverItem{
			Service:          "radarr",
			Title:            title,
			Year:             toInt(m["year"]),
			Overview:         overview,
			PosterURL:        poster,
			TmdbID:           tmdbID,
			Rating:           rating,
			Genres:           genres,
			IsRecommendation: isRec,
			IsTrending:       isTrd,
			IsPopular:        isPop,
			InLibrary:        inLib,
			Raw:              m,
		})
	}
	return out, nil
}
