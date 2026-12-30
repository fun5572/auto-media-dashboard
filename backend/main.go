package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"auto-media-dashboard/internal/collectors"
	"auto-media-dashboard/internal/config"
	"auto-media-dashboard/internal/magnet"
	"auto-media-dashboard/internal/state"
	"auto-media-dashboard/internal/web"
)

type Server struct {
	cfg      config.Config
	store    *state.Store
	hostCol  *collectors.HostCollector
	dockCol  *collectors.DockerCollector
	arrCol   *collectors.ArrCollector
	dlCol     *collectors.DownloadsCollector
	jfCol     *collectors.JellyfinCollector
	rcloneCol *collectors.RcloneCollector
	magEng    *magnet.Engine
	webHand   *web.Handler
	demoMode  bool

	refreshMu     sync.Mutex
	lastRefresh   time.Time
	discoverMu    sync.Mutex
	discoverCache []collectors.DiscoverItem
	discoverAt    time.Time
	jfIDsMu       sync.RWMutex
	jfIDs         collectors.JellyfinIDMap
	adultDlMu     sync.RWMutex
	adultDlItems  []state.DownloadItem
	adultGdUpload state.GDriveUploadState
	imgClient     *http.Client
}

func main() {
	cfg := config.Load()
	passwordFile := os.Getenv("DASHBOARD_PASSWORD_FILE")
	demoMode := strings.EqualFold(os.Getenv("DEMO_MODE"), "true")

	arrCol := collectors.NewArrCollector(cfg)
	dlCol := collectors.NewDownloadsCollector(cfg)
	store := state.NewStore(cfg.HostIP, cfg.ReadOnlyMode, passwordFile != "")
	prowlarrAdapter := func(ctx context.Context, q string, indexerID int, alias bool) ([]magnet.ProwlarrItem, error) {
		var ids []int
		if alias {
			// dmhy rate limits repeated searches. Only send it the original title.
			for _, idx := range store.Get().Snapshot.Services.Prowlarr.Indexers {
				if idx.Healthy && !strings.EqualFold(idx.Name, "dmhy") && (indexerID == 0 || idx.ID == indexerID) {
					ids = append(ids, idx.ID)
				}
			}
			if len(ids) == 0 {
				return nil, nil
			}
		} else if indexerID > 0 {
			ids = []int{indexerID}
		}
		res, err := arrCol.SearchIndexers(ctx, q, ids...)
		if err != nil {
			return nil, err
		}
		out := make([]magnet.ProwlarrItem, 0, len(res))
		for _, r := range res {
			out = append(out, magnet.ProwlarrItem{
				Title:       r.Title,
				Indexer:     r.Indexer,
				Size:        r.Size,
				Seeders:     r.Seeders,
				Leechers:    r.Leechers,
				MagnetURL:   r.MagnetURL,
				DownloadURL: r.DownloadURL,
				InfoHash:    r.InfoHash,
				PublishDate: r.PublishDate,
			})
		}
		return out, nil
	}

	srv := &Server{
		cfg:       cfg,
		store:     store,
		hostCol:   collectors.NewHostCollector(cfg.GDriveMountPath),
		dockCol:   collectors.NewDockerCollector(cfg.DockerSockPath, cfg.MonitorContainers),
		arrCol:    arrCol,
		dlCol:     dlCol,
		jfCol:     collectors.NewJellyfinCollector(cfg),
		rcloneCol: collectors.NewRcloneCollector(),
		magEng:    magnet.NewEngine(cfg.DataDir, prowlarrAdapter, dlCol.AddDownload, arrCol.SearchTitle),
		webHand:   web.NewHandler(),
		demoMode:  demoMode,
		imgClient: &http.Client{Timeout: 12 * time.Second},
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if demoMode {
		srv.seedDemoState()
		go srv.runDemoLoop(ctx)
	} else {
		// Initial parallel warmup so first HTTP request is already populated in <1ms
		srv.refreshAll(ctx)
		go srv.runLoops(ctx)
		go srv.magEng.StartScheduler(ctx)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", srv.handleHealthz)
	mux.HandleFunc("GET /api/health", srv.handleMediaHealth)
	mux.HandleFunc("GET /api/snapshot", srv.handleSnapshot)
	mux.HandleFunc("GET /api/events", srv.handleSSE)
	mux.HandleFunc("POST /api/refresh", srv.handleRefresh)

	mux.HandleFunc("GET /api/search/lookup", srv.handleLookup)
	mux.HandleFunc("GET /api/search/prowlarr", srv.handleProwlarrSearch)
	mux.HandleFunc("POST /api/radarr/add", srv.handleAddMovie)
	mux.HandleFunc("POST /api/sonarr/add", srv.handleAddSeries)
	mux.HandleFunc("GET /api/discover", srv.handleDiscover)
	mux.HandleFunc("POST /api/arr/search", srv.handleArrSearch)
	mux.HandleFunc("POST /api/arr/queue/remove", srv.handleQueueRemove)
	mux.HandleFunc("POST /api/prowlarr/test-all", srv.handleTestIndexers)

	mux.HandleFunc("POST /api/downloads/add", srv.handleDownloadAdd)
	mux.HandleFunc("POST /api/downloads/action", srv.handleDownloadAction)

	mux.HandleFunc("POST /api/containers/restart", srv.handleContainerRestart)
	mux.HandleFunc("GET /api/containers/logs", srv.handleContainerLogs)

	// Magnet aggregation, scheduled hot feeds, subscriptions & Adult Mode gate
	mux.HandleFunc("GET /api/img-proxy", srv.handleImgProxy)
	mux.HandleFunc("GET /api/magnet/sources", srv.handleMagnetSources)
	mux.HandleFunc("GET /api/magnet/search", srv.handleMagnetSearch)
	mux.HandleFunc("POST /api/magnet/quick-download", srv.handleMagnetQuickDownload)
	mux.HandleFunc("GET /api/magnet/feeds", srv.handleMagnetFeeds)
	mux.HandleFunc("POST /api/magnet/feeds/refresh", srv.handleMagnetFeedsRefresh)
	mux.HandleFunc("POST /api/magnet/schedule", srv.handleMagnetSchedule)
	mux.HandleFunc("POST /api/magnet/subscriptions", srv.handleMagnetSubUpsert)
	mux.HandleFunc("DELETE /api/magnet/subscriptions", srv.handleMagnetSubDelete)
	mux.HandleFunc("POST /api/magnet/like", srv.handleMagnetToggleLike)

	mux.HandleFunc("GET /api/adult/status", srv.handleAdultStatus)
	mux.HandleFunc("POST /api/adult/setup-pin", srv.handleAdultSetupPin)
	mux.HandleFunc("POST /api/adult/unlock", srv.handleAdultUnlock)
	mux.HandleFunc("POST /api/adult/change-pin", srv.handleAdultChangePin)
	mux.HandleFunc("POST /api/adult/lock", srv.handleAdultLock)
	mux.HandleFunc("GET /api/adult/downloads", srv.handleAdultDownloads)

	mux.Handle("/", srv.webHand)

	var handler http.Handler = mux
	if passwordFile != "" {
		if cfg.ServicePaths {
			if err := web.RegisterServices(mux, cfg); err != nil {
				log.Fatal(err)
			}
		}
		var err error
		handler, err = web.WithLogin(mux, passwordFile)
		if err != nil {
			log.Fatal(err)
		}
	}
	mainServer := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	// Backward-compatible media-health listener on :9999
	var healthServer *http.Server
	if cfg.HealthPort != "" && cfg.HealthPort != cfg.Port {
		hmux := http.NewServeMux()
		hmux.HandleFunc("/", srv.handleMediaHealth)
		hmux.HandleFunc("/healthz", srv.handleHealthz)
		healthServer = &http.Server{
			Addr:              ":" + cfg.HealthPort,
			Handler:           hmux,
			ReadHeaderTimeout: 3 * time.Second,
		}
		go func() {
			log.Printf("media-health compatibility API listening on :%s", cfg.HealthPort)
			if err := healthServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				log.Printf("health server stopped: %v", err)
			}
		}()
	}

	go func() {
		log.Printf("auto-media-dashboard listening on :%s (demo=%v)", cfg.Port, demoMode)
		if err := mainServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("main server error: %v", err)
		}
	}()

	<-ctx.Done()
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = mainServer.Shutdown(shutCtx)
	if healthServer != nil {
		_ = healthServer.Shutdown(shutCtx)
	}
}

func (s *Server) refreshAll(ctx context.Context) {
	cCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	var (
		wg         sync.WaitGroup
		hostInfo   state.HostInfo
		containers []state.ContainerInfo
		arrBundle  collectors.ArrBundle
		qbState    state.QBState
		arState    state.Aria2State
		dlItems    []state.DownloadItem
		jfState    state.JellyfinState
		jfIDs      collectors.JellyfinIDMap
		gdUpload   state.GDriveUploadState
		adultGd    state.GDriveUploadState
	)

	wg.Add(6)
	go func() {
		defer wg.Done()
		hostInfo = s.hostCol.Collect(s.cfg.HostIP)
	}()
	go func() {
		defer wg.Done()
		containers = s.dockCol.Collect(cCtx)
	}()
	go func() {
		defer wg.Done()
		arrBundle = s.arrCol.CollectAll(cCtx)
	}()
	go func() {
		defer wg.Done()
		qbState, arState, dlItems = s.dlCol.Collect(cCtx)
	}()
	go func() {
		defer wg.Done()
		jfState, jfIDs = s.jfCol.CollectWithIDs(cCtx)
	}()
	go func() {
		defer wg.Done()
		gdUpload, adultGd = s.rcloneCol.CollectWithAdult(cCtx)
	}()
	wg.Wait()

	publicItems, adultItems := splitAdultDownloads(dlItems, &qbState, &arState)
	s.adultDlMu.Lock()
	s.adultDlItems = adultItems
	s.adultGdUpload = adultGd
	s.adultDlMu.Unlock()

	s.jfIDsMu.Lock()
	s.jfIDs = jfIDs
	s.jfIDsMu.Unlock()
	applyJellyfinIDs(arrBundle.Library, jfIDs)

	s.store.Update(func(snap *state.DashboardSnapshot, ring *[]state.SpeedPoint) {
		snap.Host = hostInfo
		snap.ServicePaths = s.cfg.ServicePaths
		snap.Health.Containers = containers
		snap.Health.Alerts = arrBundle.Alerts
		snap.Services.Prowlarr = arrBundle.Prowlarr
		snap.Services.Radarr = arrBundle.Radarr
		snap.Services.Sonarr = arrBundle.Sonarr
		snap.Services.QBittorrent = qbState
		snap.Services.Aria2 = arState
		snap.Services.Jellyfin = jfState

		totalDl := qbState.DlSpeed + arState.DlSpeed
		totalUl := qbState.UlSpeed + arState.UlSpeed
		*ring = append(*ring, state.SpeedPoint{
			Timestamp: time.Now().Unix(),
			DlSpeed:   totalDl,
			UlSpeed:   totalUl,
		})
		if len(*ring) > 60 {
			*ring = (*ring)[len(*ring)-60:]
		}
		history := make([]state.SpeedPoint, len(*ring))
		copy(history, *ring)

		snap.Downloads = state.DownloadsState{
			TotalDlSpeed: totalDl,
			TotalUlSpeed: totalUl,
			SpeedHistory: history,
			Items:        publicItems,
			ArrQueue:     arrBundle.ArrQueue,
			GDriveUpload: gdUpload,
		}
		snap.Calendar = arrBundle.Calendar
		snap.Wanted = arrBundle.Wanted
		snap.Library = arrBundle.Library
	})
}

func (s *Server) refreshFast(ctx context.Context) {
	cCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	var (
		wg       sync.WaitGroup
		hostInfo state.HostInfo
		qbState  state.QBState
		arState  state.Aria2State
		dlItems  []state.DownloadItem
		gdUpload state.GDriveUploadState
		adultGd  state.GDriveUploadState
	)
	wg.Add(3)
	go func() {
		defer wg.Done()
		hostInfo = s.hostCol.Collect(s.cfg.HostIP)
	}()
	go func() {
		defer wg.Done()
		qbState, arState, dlItems = s.dlCol.Collect(cCtx)
	}()
	go func() {
		defer wg.Done()
		gdUpload, adultGd = s.rcloneCol.CollectWithAdult(cCtx)
	}()
	wg.Wait()

	publicItems, adultItems := splitAdultDownloads(dlItems, &qbState, &arState)
	s.adultDlMu.Lock()
	s.adultDlItems = adultItems
	s.adultGdUpload = adultGd
	s.adultDlMu.Unlock()

	s.store.Update(func(snap *state.DashboardSnapshot, ring *[]state.SpeedPoint) {
		snap.Host = hostInfo
		snap.Services.QBittorrent = qbState
		snap.Services.Aria2 = arState

		totalDl := qbState.DlSpeed + arState.DlSpeed
		totalUl := qbState.UlSpeed + arState.UlSpeed
		*ring = append(*ring, state.SpeedPoint{
			Timestamp: time.Now().Unix(),
			DlSpeed:   totalDl,
			UlSpeed:   totalUl,
		})
		if len(*ring) > 60 {
			*ring = (*ring)[len(*ring)-60:]
		}
		history := make([]state.SpeedPoint, len(*ring))
		copy(history, *ring)

		snap.Downloads.TotalDlSpeed = totalDl
		snap.Downloads.TotalUlSpeed = totalUl
		snap.Downloads.SpeedHistory = history
		snap.Downloads.Items = publicItems
		snap.Downloads.GDriveUpload = gdUpload
	})
}

func splitAdultDownloads(all []state.DownloadItem, qb *state.QBState, ar *state.Aria2State) ([]state.DownloadItem, []state.DownloadItem) {
	pub := make([]state.DownloadItem, 0, len(all))
	adult := make([]state.DownloadItem, 0)
	for _, it := range all {
		if it.IsAdult {
			adult = append(adult, it)
			if it.Source == "qb" && qb != nil {
				if qb.DlSpeed >= it.DlSpeed {
					qb.DlSpeed -= it.DlSpeed
				}
				if qb.UlSpeed >= it.UlSpeed {
					qb.UlSpeed -= it.UlSpeed
				}
				if it.State == "downloading" && qb.DownloadingCount > 0 {
					qb.DownloadingCount--
				}
				if qb.ActiveCount > 0 && (it.State == "downloading" || it.UlSpeed > 0) {
					qb.ActiveCount--
				}
			} else if it.Source == "aria2" && ar != nil {
				if ar.DlSpeed >= it.DlSpeed {
					ar.DlSpeed -= it.DlSpeed
				}
				if ar.UlSpeed >= it.UlSpeed {
					ar.UlSpeed -= it.UlSpeed
				}
			}
		} else {
			pub = append(pub, it)
		}
	}
	return pub, adult
}

func applyJellyfinIDs(lib []state.LibraryItem, jfIDs collectors.JellyfinIDMap) {
	for i := range lib {
		it := &lib[i]
		if it.Service == "radarr" && it.TmdbID > 0 {
			if id, ok := jfIDs.ByTmdb[it.TmdbID]; ok {
				it.JellyfinID = id
			}
		} else if it.Service == "sonarr" && it.TvdbID > 0 {
			if id, ok := jfIDs.ByTvdb[it.TvdbID]; ok {
				it.JellyfinID = id
			}
		}
	}
}

func (s *Server) refreshMedium(ctx context.Context) {
	cCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	containers := s.dockCol.Collect(cCtx)
	jfState, jfIDs := s.jfCol.CollectWithIDs(cCtx)
	s.jfIDsMu.Lock()
	s.jfIDs = jfIDs
	s.jfIDsMu.Unlock()
	s.store.Update(func(snap *state.DashboardSnapshot, _ *[]state.SpeedPoint) {
		snap.Health.Containers = containers
		snap.Services.Jellyfin = jfState
		applyJellyfinIDs(snap.Library, jfIDs)
	})
}

func (s *Server) refreshSlow(ctx context.Context) {
	cCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	arrBundle := s.arrCol.CollectAll(cCtx)
	s.jfIDsMu.RLock()
	jfIDs := s.jfIDs
	s.jfIDsMu.RUnlock()
	applyJellyfinIDs(arrBundle.Library, jfIDs)
	s.store.Update(func(snap *state.DashboardSnapshot, _ *[]state.SpeedPoint) {
		snap.Health.Alerts = arrBundle.Alerts
		snap.Services.Prowlarr = arrBundle.Prowlarr
		snap.Services.Radarr = arrBundle.Radarr
		snap.Services.Sonarr = arrBundle.Sonarr
		snap.Downloads.ArrQueue = arrBundle.ArrQueue
		snap.Calendar = arrBundle.Calendar
		snap.Wanted = arrBundle.Wanted
		snap.Library = arrBundle.Library
	})
}

func (s *Server) autoHealAlerts(ctx context.Context) {
	if s.cfg.ReadOnlyMode {
		return
	}
	healed, disabled, err := s.arrCol.AutoHealFailedIndexers(ctx)
	if err != nil {
		log.Printf("auto-heal indexers error: %v", err)
		return
	}
	if healed > 0 || disabled > 0 {
		log.Printf("auto-heal indexers: recovered=%d disabled=%d", healed, disabled)
		time.Sleep(3 * time.Second)
		s.refreshSlow(ctx)
	}
}

func (s *Server) runLoops(ctx context.Context) {
	fastTick := time.NewTicker(2 * time.Second)
	medTick := time.NewTicker(10 * time.Second)
	slowTick := time.NewTicker(20 * time.Second)
	healTick := time.NewTicker(10 * time.Minute)
	defer fastTick.Stop()
	defer medTick.Stop()
	defer slowTick.Stop()
	defer healTick.Stop()

	// Run one initial auto-heal pass 15s after startup
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(15 * time.Second):
			s.autoHealAlerts(ctx)
		}
	}()

	idleCount := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-fastTick.C:
			if s.store.SubscriberCount() > 0 {
				idleCount = 0
				s.refreshFast(ctx)
			} else {
				idleCount++
				if idleCount >= 6 { // every 12s when no browser is connected
					idleCount = 0
					s.refreshFast(ctx)
				}
			}
		case <-medTick.C:
			s.refreshMedium(ctx)
		case <-slowTick.C:
			s.refreshSlow(ctx)
		case <-healTick.C:
			go s.autoHealAlerts(ctx)
		}
	}
}

// --- HTTP Handlers ---

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

func (s *Server) handleDiscover(w http.ResponseWriter, r *http.Request) {
	snap := s.store.Get().Snapshot
	inLib := make(map[int]bool)
	for _, m := range snap.Library {
		if m.Service == "radarr" && m.TmdbID > 0 {
			inLib[m.TmdbID] = true
		}
	}

	s.discoverMu.Lock()
	if len(s.discoverCache) > 0 && time.Since(s.discoverAt) < 10*time.Minute && r.URL.Query().Get("refresh") != "1" {
		items := make([]collectors.DiscoverItem, len(s.discoverCache))
		copy(items, s.discoverCache)
		s.discoverMu.Unlock()
		for i := range items {
			if inLib[items[i].TmdbID] {
				items[i].InLibrary = true
			}
		}
		writeJSON(w, http.StatusOK, items)
		return
	}
	s.discoverMu.Unlock()

	items, err := s.arrCol.DiscoverMovies(r.Context(), inLib)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	s.discoverMu.Lock()
	s.discoverCache = items
	s.discoverAt = time.Now()
	s.discoverMu.Unlock()
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleMediaHealth(w http.ResponseWriter, _ *http.Request) {
	payload := s.store.Get()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(payload.Health)
}

func (s *Server) handleSnapshot(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	payload := s.store.Get()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Snapshot-Version", strconv.FormatUint(payload.Version, 10))
	w.Header().Set("X-Response-Time-Us", strconv.FormatInt(time.Since(start).Microseconds(), 10))

	if len(payload.GzipJSON) > 0 && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Vary", "Accept-Encoding")
		_, _ = w.Write(payload.GzipJSON)
		return
	}
	_, _ = w.Write(payload.RawJSON)
}

func (s *Server) handleSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	// Send immediate initial snapshot
	initPayload := s.store.Get()
	_, _ = fmt.Fprintf(w, "event: snapshot\ndata: %s\n\n", initPayload.RawJSON)
	flusher.Flush()

	ch := s.store.Subscribe()
	defer s.store.Unsubscribe(ch)

	keepAlive := time.NewTicker(15 * time.Second)
	defer keepAlive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case data, open := <-ch:
			if !open {
				return
			}
			_, _ = fmt.Fprintf(w, "event: snapshot\ndata: %s\n\n", data)
			flusher.Flush()
		case <-keepAlive.C:
			_, _ = w.Write([]byte(": ping\n\n"))
			flusher.Flush()
		}
	}
}

func (s *Server) handleRefresh(w http.ResponseWriter, r *http.Request) {
	s.refreshMu.Lock()
	if time.Since(s.lastRefresh) < 1200*time.Millisecond {
		s.refreshMu.Unlock()
		writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "cached": true})
		return
	}
	s.lastRefresh = time.Now()
	s.refreshMu.Unlock()

	if !s.demoMode {
		s.refreshAll(r.Context())
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true})
}

func (s *Server) handleLookup(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	kind := strings.TrimSpace(r.URL.Query().Get("type"))
	if q == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请输入搜索关键词"})
		return
	}
	if s.demoMode {
		writeJSON(w, http.StatusOK, demoLookup(q))
		return
	}
	res, err := s.arrCol.Lookup(r.Context(), kind, q)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleProwlarrSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请输入搜索关键词"})
		return
	}
	if s.demoMode {
		writeJSON(w, http.StatusOK, demoProwlarrSearch(q))
		return
	}
	res, err := s.arrCol.SearchProwlarr(r.Context(), q)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleAddMovie(w http.ResponseWriter, r *http.Request) {
	if s.cfg.ReadOnlyMode {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "只读模式已开启"})
		return
	}
	var body struct {
		Raw              map[string]interface{} `json:"raw"`
		QualityProfileID int                    `json:"qualityProfileId"`
		RootFolderPath   string                 `json:"rootFolderPath"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if s.demoMode {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if err := s.arrCol.AddMovie(r.Context(), body.Raw, body.QualityProfileID, body.RootFolderPath); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	go s.refreshSlow(context.Background())
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAddSeries(w http.ResponseWriter, r *http.Request) {
	if s.cfg.ReadOnlyMode {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "只读模式已开启"})
		return
	}
	var body struct {
		Raw              map[string]interface{} `json:"raw"`
		QualityProfileID int                    `json:"qualityProfileId"`
		RootFolderPath   string                 `json:"rootFolderPath"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if s.demoMode {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if err := s.arrCol.AddSeries(r.Context(), body.Raw, body.QualityProfileID, body.RootFolderPath); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	go s.refreshSlow(context.Background())
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleArrSearch(w http.ResponseWriter, r *http.Request) {
	if s.cfg.ReadOnlyMode {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "只读模式已开启"})
		return
	}
	var body struct {
		Service string `json:"service"`
		ItemID  int    `json:"itemId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if s.demoMode {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if err := s.arrCol.TriggerSearch(r.Context(), body.Service, body.ItemID); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleQueueRemove(w http.ResponseWriter, r *http.Request) {
	if s.cfg.ReadOnlyMode {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "只读模式已开启"})
		return
	}
	var body struct {
		Service   string `json:"service"`
		ID        int    `json:"id"`
		Blocklist bool   `json:"blocklist"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if s.demoMode {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if err := s.arrCol.RemoveQueueItem(r.Context(), body.Service, body.ID, body.Blocklist); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	go s.refreshSlow(context.Background())
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleTestIndexers(w http.ResponseWriter, r *http.Request) {
	if s.cfg.ReadOnlyMode {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "只读模式已开启"})
		return
	}
	if s.demoMode {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if err := s.arrCol.TestAllIndexers(r.Context()); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	go s.refreshSlow(context.Background())
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDownloadAdd(w http.ResponseWriter, r *http.Request) {
	if s.cfg.ReadOnlyMode {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "只读模式已开启"})
		return
	}
	var body struct {
		Source   string `json:"source"`
		URL      string `json:"url"`
		SavePath string `json:"savePath"`
		Category string `json:"category"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.URL) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请提供有效的下载链接或磁力链"})
		return
	}
	if s.demoMode {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if err := s.dlCol.AddDownload(r.Context(), body.Source, strings.TrimSpace(body.URL), strings.TrimSpace(body.SavePath), strings.TrimSpace(body.Category)); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	go s.refreshFast(context.Background())
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDownloadAction(w http.ResponseWriter, r *http.Request) {
	if s.cfg.ReadOnlyMode {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "只读模式已开启"})
		return
	}
	var body struct {
		Source string `json:"source"`
		Action string `json:"action"`
		ID     string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if s.demoMode {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if err := s.dlCol.ControlDownload(r.Context(), body.Source, body.Action, body.ID); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	go s.refreshFast(context.Background())
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleContainerRestart(w http.ResponseWriter, r *http.Request) {
	if s.cfg.ReadOnlyMode {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "只读模式已开启"})
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Name == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "缺少容器名称"})
		return
	}
	if s.demoMode {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if err := s.dockCol.RestartContainer(r.Context(), body.Name); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	go s.refreshMedium(context.Background())
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleContainerLogs(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	tail, _ := strconv.Atoi(r.URL.Query().Get("tail"))
	if name == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "缺少容器名称"})
		return
	}
	if s.demoMode {
		writeJSON(w, http.StatusOK, map[string]string{
			"name": name,
			"logs": fmt.Sprintf("[INFO] %s initialized successfully\n[INFO] Connected to media-net bridge\n[INFO] Health check passed in 1.2ms\n", name),
		})
		return
	}
	logs, err := s.dockCol.GetContainerLogs(r.Context(), name, tail)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"name": name, "logs": logs})
}

// --- Magnet Aggregation, Scheduled Updates & Adult Mode Handlers ---

func adultTokenFromReq(r *http.Request) string {
	if tok := strings.TrimSpace(r.Header.Get("X-Adult-Token")); tok != "" {
		return tok
	}
	return strings.TrimSpace(r.URL.Query().Get("adult_token"))
}

func (s *Server) requireAdultAuth(w http.ResponseWriter, r *http.Request) bool {
	if s.magEng.VerifyAdultToken(adultTokenFromReq(r)) {
		return true
	}
	writeJSON(w, http.StatusForbidden, map[string]string{"error": "成人模式已锁定，请先验证 18+ 访问密码"})
	return false
}

func (s *Server) handleImgProxy(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimSpace(r.URL.Query().Get("u"))
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		http.Error(w, "invalid url", http.StatusBadRequest)
		return
	}
	host := strings.ToLower(u.Hostname())
	allowed := strings.HasSuffix(host, ".doubanio.com") ||
		strings.HasSuffix(host, ".jdbstatic.com") ||
		strings.HasSuffix(host, ".dmm.co.jp") ||
		host == "image.tmdb.org"
	if !allowed {
		http.Error(w, "host not allowed", http.StatusForbidden)
		return
	}

	// img9.doubanio.com anycast edge can time out from overseas Docker resolvers;
	// img1/img3.doubanio.com serve identical poster objects reliably in <100ms.
	candidates := []string{u.String()}
	if strings.HasSuffix(host, ".doubanio.com") {
		u1 := *u
		u1.Host = "img1.doubanio.com"
		u3 := *u
		u3.Host = "img3.doubanio.com"
		if host == "img9.doubanio.com" {
			candidates = []string{u1.String(), u3.String(), u.String()}
		} else {
			candidates = []string{u.String(), u1.String(), u3.String()}
		}
	}

	var resp *http.Response
	for _, target := range candidates {
		tCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		req, err := http.NewRequestWithContext(tCtx, http.MethodGet, target, nil)
		if err != nil {
			cancel()
			continue
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36")
		if strings.HasSuffix(host, ".doubanio.com") {
			req.Header.Set("Referer", "https://movie.douban.com/")
		} else if strings.HasSuffix(host, ".jdbstatic.com") {
			req.Header.Set("Referer", "https://javdb.com/")
		}
		r0, err := s.imgClient.Do(req)
		if err == nil && r0.StatusCode < 400 {
			resp = r0
			defer cancel()
			break
		}
		if r0 != nil {
			r0.Body.Close()
		}
		cancel()
	}
	if resp == nil {
		http.Error(w, "upstream error", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = io.Copy(w, io.LimitReader(resp.Body, 5*1024*1024))
}

func (s *Server) handleMagnetSources(w http.ResponseWriter, r *http.Request) {
	mode := strings.TrimSpace(r.URL.Query().Get("mode"))
	if mode == "adult" {
		if !s.requireAdultAuth(w, r) {
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"sources": magnet.AdultSources})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"sources": magnet.NormalSources})
}

func (s *Server) handleMagnetSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	source := strings.TrimSpace(r.URL.Query().Get("source"))
	mode := strings.TrimSpace(r.URL.Query().Get("mode"))
	fresh := r.URL.Query().Get("fresh") == "1"

	if mode == "adult" || source == "sukebei" || source == "javdb" {
		if !s.requireAdultAuth(w, r) {
			return
		}
		mode = "adult"
	} else {
		mode = "normal"
	}

	res, err := s.magEng.Search(r.Context(), q, source, mode, fresh)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleMagnetQuickDownload(w http.ResponseWriter, r *http.Request) {
	if s.cfg.ReadOnlyMode {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "只读模式已开启"})
		return
	}
	var req magnet.QuickDownloadRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if req.Mode == "adult" || req.MediaType == "adult" {
		if !s.requireAdultAuth(w, r) {
			return
		}
		req.Mode = "adult"
		req.MediaType = "adult"
	}
	res, err := s.magEng.QuickDownload(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	go s.refreshFast(context.Background())
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleMagnetFeeds(w http.ResponseWriter, r *http.Request) {
	mode := strings.TrimSpace(r.URL.Query().Get("mode"))
	if mode == "adult" {
		if !s.requireAdultAuth(w, r) {
			return
		}
	} else {
		mode = "normal"
	}
	writeJSON(w, http.StatusOK, s.magEng.GetFeeds(mode))
}

func (s *Server) handleMagnetFeedsRefresh(w http.ResponseWriter, r *http.Request) {
	if s.cfg.ReadOnlyMode {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "只读模式已开启"})
		return
	}
	var body struct {
		Mode string `json:"mode"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	mode := strings.TrimSpace(body.Mode)
	if mode == "adult" || mode == "all" {
		if !s.requireAdultAuth(w, r) {
			return
		}
	} else {
		mode = "normal"
	}
	if err := s.magEng.RefreshFeeds(r.Context(), mode); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, s.magEng.GetFeeds(map[bool]string{true: "adult", false: "normal"}[mode == "adult"]))
}

func (s *Server) handleMagnetSchedule(w http.ResponseWriter, r *http.Request) {
	if s.cfg.ReadOnlyMode {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "只读模式已开启"})
		return
	}
	var body struct {
		IntervalHours int `json:"intervalHours"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if err := s.magEng.SetScheduleInterval(body.IntervalHours); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "intervalHours": body.IntervalHours})
}

func (s *Server) handleMagnetSubUpsert(w http.ResponseWriter, r *http.Request) {
	if s.cfg.ReadOnlyMode {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "只读模式已开启"})
		return
	}
	var rule magnet.SubscriptionRule
	if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if rule.Mode == "adult" || rule.MediaType == "adult" {
		if !s.requireAdultAuth(w, r) {
			return
		}
		rule.Mode = "adult"
	}
	saved, err := s.magEng.UpsertSubscription(rule)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	// Trigger background feed update for new adult actress subscription so works show immediately
	if saved.Mode == "adult" {
		go func() {
			_ = s.magEng.RefreshFeeds(context.Background(), "adult")
		}()
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleMagnetSubDelete(w http.ResponseWriter, r *http.Request) {
	if s.cfg.ReadOnlyMode {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "只读模式已开启"})
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	mode := strings.TrimSpace(r.URL.Query().Get("mode"))
	if mode == "adult" {
		if !s.requireAdultAuth(w, r) {
			return
		}
	} else {
		mode = "normal"
	}
	if err := s.magEng.DeleteSubscription(id, mode); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMagnetToggleLike(w http.ResponseWriter, r *http.Request) {
	if s.cfg.ReadOnlyMode {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "只读模式已开启"})
		return
	}
	var body struct {
		Mode string          `json:"mode"`
		Item magnet.FeedItem `json:"item"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	mode := strings.TrimSpace(body.Mode)
	if mode == "adult" || body.Item.MediaType == "adult" {
		if !s.requireAdultAuth(w, r) {
			return
		}
		mode = "adult"
	} else {
		mode = "normal"
	}
	liked, ids, err := s.magEng.ToggleLike(mode, body.Item)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":       true,
		"liked":    liked,
		"likedIds": ids,
	})
}

func (s *Server) handleAdultStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.magEng.AdultStatus(adultTokenFromReq(r)))
}

func (s *Server) handleAdultSetupPin(w http.ResponseWriter, r *http.Request) {
	if s.cfg.ReadOnlyMode {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "只读模式已开启"})
		return
	}
	var body struct {
		Pin string `json:"pin"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	tok, err := s.magEng.SetupAdultPin(body.Pin)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "token": tok})
}

func (s *Server) handleAdultUnlock(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Pin string `json:"pin"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	tok, err := s.magEng.UnlockAdult(body.Pin)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "token": tok})
}

func (s *Server) handleAdultChangePin(w http.ResponseWriter, r *http.Request) {
	if s.cfg.ReadOnlyMode {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "只读模式已开启"})
		return
	}
	var body struct {
		OldPin string `json:"oldPin"`
		NewPin string `json:"newPin"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if err := s.magEng.ChangeAdultPin(body.OldPin, body.NewPin); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdultLock(w http.ResponseWriter, r *http.Request) {
	s.magEng.LockAdult(adultTokenFromReq(r))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdultDownloads(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdultAuth(w, r) {
		return
	}
	s.adultDlMu.RLock()
	items := make([]state.DownloadItem, len(s.adultDlItems))
	copy(items, s.adultDlItems)
	gd := s.adultGdUpload
	s.adultDlMu.RUnlock()

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"items":        items,
		"gdriveUpload": gd,
	})
}

func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
