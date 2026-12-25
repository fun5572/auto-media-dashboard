package state

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"
)

type CachedPayload struct {
	Snapshot *DashboardSnapshot
	RawJSON  []byte
	GzipJSON []byte
	Health   []byte
	Version  uint64
}

type Store struct {
	current     atomic.Pointer[CachedPayload]
	mu          sync.Mutex
	snapshot    DashboardSnapshot
	speedRing   []SpeedPoint
	version     uint64
	subsMu      sync.RWMutex
	subscribers map[chan []byte]struct{}
}

func NewStore(hostIP string, readOnly, loginEnabled bool) *Store {
	s := &Store{
		subscribers: make(map[chan []byte]struct{}),
		speedRing:   make([]SpeedPoint, 0, 60),
		snapshot: DashboardSnapshot{
			ReadOnly:     readOnly,
			LoginEnabled: loginEnabled,
			Host: HostInfo{
				ConfiguredIP: hostIP,
				GDrive: GDriveStatus{
					TopDirs: []string{},
				},
			},
			Health: HealthSummary{
				GDriveStatus: "检测中",
				Overall:      "healthy",
				Containers:   []ContainerInfo{},
				Alerts:       []HealthAlert{},
			},
			Services: ServicesState{
				Prowlarr: ProwlarrState{Indexers: []IndexerInfo{}},
				Radarr:   RadarrState{RootFolders: []RootFolder{}, QualityProfiles: []QualityProfile{}},
				Sonarr:   SonarrState{RootFolders: []RootFolder{}, QualityProfiles: []QualityProfile{}},
				Jellyfin: JellyfinState{Sessions: []JellyfinSession{}, RecentItems: []JellyfinItem{}},
			},
			Downloads: DownloadsState{
				SpeedHistory: []SpeedPoint{},
				Items:        []DownloadItem{},
				ArrQueue:     []ArrQueueItem{},
			},
			Calendar: []CalendarItem{},
			Wanted:   []WantedItem{},
			Library:  []LibraryItem{},
		},
	}
	s.publishLocked(false)
	return s
}

func (s *Store) Get() *CachedPayload {
	return s.current.Load()
}

func (s *Store) SubscriberCount() int {
	s.subsMu.RLock()
	defer s.subsMu.RUnlock()
	return len(s.subscribers)
}

func (s *Store) Subscribe() chan []byte {
	ch := make(chan []byte, 4)
	s.subsMu.Lock()
	s.subscribers[ch] = struct{}{}
	s.subsMu.Unlock()
	return ch
}

func (s *Store) Unsubscribe(ch chan []byte) {
	s.subsMu.Lock()
	if _, ok := s.subscribers[ch]; ok {
		delete(s.subscribers, ch)
		close(ch)
	}
	s.subsMu.Unlock()
}

func (s *Store) Update(fn func(snap *DashboardSnapshot, ring *[]SpeedPoint)) {
	s.mu.Lock()
	fn(&s.snapshot, &s.speedRing)
	s.recomputeHealthLocked()
	s.publishLocked(true)
	s.mu.Unlock()
}

func (s *Store) recomputeHealthLocked() {
	snap := &s.snapshot
	// Alerts aggregation from Prowlarr, Radarr, Sonarr is handled when arr updates,
	// here we compute overall status and counts.
	svcOk := 0
	for _, c := range snap.Health.Containers {
		if c.Running {
			svcOk++
		}
	}
	snap.Health.ServicesTotal = len(snap.Health.Containers)
	if snap.Health.ServicesTotal == 0 {
		// A split deployment can monitor the APIs without granting access to Docker.
		count := func(configured, online bool) {
			if configured {
				snap.Health.ServicesTotal++
				if online {
					svcOk++
				}
			}
		}
		svc := snap.Services
		count(svc.Prowlarr.Configured, svc.Prowlarr.Online)
		count(svc.Radarr.Configured, svc.Radarr.Online)
		count(svc.Sonarr.Configured, svc.Sonarr.Online)
		count(svc.QBittorrent.Configured, svc.QBittorrent.Online)
		count(svc.Aria2.Configured, svc.Aria2.Online)
		count(svc.Jellyfin.Configured, svc.Jellyfin.Online)
	}
	snap.Health.ServicesOnline = svcOk

	snap.Health.IndexersOk = snap.Services.Prowlarr.IndexersHealthy
	snap.Health.IndexersTotal = snap.Services.Prowlarr.IndexersEnabled
	snap.Health.AlertsCount = len(snap.Health.Alerts)

	switch snap.Host.GDrive.Status {
	case "online":
		snap.Health.GDriveStatus = "在线"
	case "timeout":
		snap.Health.GDriveStatus = "超时"
	default:
		snap.Health.GDriveStatus = "断连"
	}

	overall := "healthy"
	if (snap.Health.ServicesTotal > 0 && svcOk < snap.Health.ServicesTotal) ||
		snap.Host.GDrive.Status == "offline" {
		overall = "critical"
	} else if snap.Health.AlertsCount > 0 ||
		(snap.Health.IndexersTotal > 0 && snap.Health.IndexersOk < snap.Health.IndexersTotal) ||
		snap.Host.GDrive.Status == "timeout" {
		overall = "degraded"
	}
	snap.Health.Overall = overall
}

func (s *Store) publishLocked(broadcast bool) {
	s.version++
	s.snapshot.Version = s.version
	s.snapshot.GeneratedAt = time.Now().UTC()

	// Make a clean copy so current pointer holds an immutable snapshot
	snapCopy := s.snapshot
	raw, err := json.Marshal(&snapCopy)
	if err != nil {
		return
	}

	var gzBuf bytes.Buffer
	gz, _ := gzip.NewWriterLevel(&gzBuf, gzip.BestSpeed)
	if gz != nil {
		_, _ = gz.Write(raw)
		_ = gz.Close()
	}

	// Build backward-compatible media-health JSON
	containersMap := make(map[string]bool, len(snapCopy.Health.Containers))
	for _, c := range snapCopy.Health.Containers {
		containersMap[c.Name] = c.Running
	}
	failedIDs := make([]int, 0)
	for _, idx := range snapCopy.Services.Prowlarr.Indexers {
		if idx.Enabled && !idx.Healthy {
			failedIDs = append(failedIDs, idx.ID)
		}
	}
	alertMsgs := make([]string, 0, len(snapCopy.Health.Alerts))
	for _, a := range snapCopy.Health.Alerts {
		alertMsgs = append(alertMsgs, a.Message)
	}
	compat := MediaHealthCompat{
		Services: formatRatio(snapCopy.Health.ServicesOnline, snapCopy.Health.ServicesTotal),
		Indexers: formatRatio(snapCopy.Health.IndexersOk, snapCopy.Health.IndexersTotal),
		Alerts:   snapCopy.Health.AlertsCount,
		GDrive:   snapCopy.Health.GDriveStatus,
		Details: map[string]interface{}{
			"containers":         containersMap,
			"failed_indexer_ids": failedIDs,
			"alerts":             alertMsgs,
			"gdrive_latency_ms":  snapCopy.Host.GDrive.LatencyMs,
		},
	}
	healthBytes, _ := json.Marshal(compat)

	payload := &CachedPayload{
		Snapshot: &snapCopy,
		RawJSON:  raw,
		GzipJSON: gzBuf.Bytes(),
		Health:   healthBytes,
		Version:  s.version,
	}
	s.current.Store(payload)

	if broadcast {
		s.subsMu.RLock()
		for ch := range s.subscribers {
			select {
			case ch <- raw:
			default:
				// Drop slow consumer frame instead of blocking collector
			}
		}
		s.subsMu.RUnlock()
	}
}

func formatRatio(ok, total int) string {
	return string(bytes.Join([][]byte{itoa(ok), itoa(total)}, []byte("/")))
}

func itoa(n int) []byte {
	if n == 0 {
		return []byte("0")
	}
	var buf [20]byte
	i := len(buf)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return buf[i:]
}
