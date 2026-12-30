package state

import "time"

type DiskInfo struct {
	Path       string  `json:"path"`
	UsedBytes  uint64  `json:"usedBytes"`
	TotalBytes uint64  `json:"totalBytes"`
	FreeBytes  uint64  `json:"freeBytes"`
	Percent    float64 `json:"percent"`
}

type GDriveStatus struct {
	Path       string   `json:"path"`
	Status     string   `json:"status"` // online | offline | timeout
	LatencyMs  float64  `json:"latencyMs"`
	HasEntries bool     `json:"hasEntries"`
	UsedBytes  uint64   `json:"usedBytes"`
	TotalBytes uint64   `json:"totalBytes"`
	FreeBytes  uint64   `json:"freeBytes"`
	Percent    float64  `json:"percent"`
	TopDirs    []string `json:"topDirs"`
	Error      string   `json:"error,omitempty"`
}

type Billing struct {
	Currency string   `json:"currency,omitempty"`
	Amount   *float64 `json:"amount,omitempty"`
	EgressGB *float64 `json:"egressGB,omitempty"`
}

type Traffic struct {
	Since     time.Time `json:"since"`
	UpdatedAt time.Time `json:"updatedAt"`
	Partial   bool      `json:"partial"`
	Inbound   uint64    `json:"inbound"`
	Outbound  uint64    `json:"outbound"`
	Billing   *Billing  `json:"billing,omitempty"`
}

type HostInfo struct {
	Traffic       *Traffic     `json:"traffic,omitempty"`
	ConfiguredIP  string       `json:"configuredIp"`
	Hostname      string       `json:"hostname"`
	UptimeSec     uint64       `json:"uptimeSec"`
	CpuPercent    float64      `json:"cpuPercent"`
	MemUsedBytes  uint64       `json:"memUsedBytes"`
	MemTotalBytes uint64       `json:"memTotalBytes"`
	MemPercent    float64      `json:"memPercent"`
	Load1         float64      `json:"load1"`
	DiskRoot      DiskInfo     `json:"diskRoot"`
	GDrive        GDriveStatus `json:"gdrive"`
}

type ContainerInfo struct {
	Name         string  `json:"name"`
	ID           string  `json:"id"`
	State        string  `json:"state"`
	Status       string  `json:"status"`
	Image        string  `json:"image"`
	Running      bool    `json:"running"`
	RestartCount int     `json:"restartCount"`
	CpuPercent   float64 `json:"cpuPercent"`
	MemBytes     uint64  `json:"memBytes"`
}

type HealthAlert struct {
	Source  string `json:"source"`
	Type    string `json:"type"`
	Message string `json:"message"`
	WikiURL string `json:"wikiUrl,omitempty"`
}

type HealthSummary struct {
	ServicesOnline int             `json:"servicesOnline"`
	ServicesTotal  int             `json:"servicesTotal"`
	IndexersOk     int             `json:"indexersOk"`
	IndexersTotal  int             `json:"indexersTotal"`
	AlertsCount    int             `json:"alertsCount"`
	GDriveStatus   string          `json:"gdriveStatus"`
	Overall        string          `json:"overall"` // healthy | degraded | critical
	Containers     []ContainerInfo `json:"containers"`
	Alerts         []HealthAlert   `json:"alerts"`
}

type IndexerInfo struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	Protocol     string `json:"protocol"`
	Privacy      string `json:"privacy"`
	Enabled      bool   `json:"enabled"`
	Healthy      bool   `json:"healthy"`
	DisabledTill string `json:"disabledTill,omitempty"`
	FailCount    int    `json:"failCount"`
	Grabs        int    `json:"grabs"`
	Queries      int    `json:"queries"`
}

type ProwlarrState struct {
	Configured      bool          `json:"configured"`
	Online          bool          `json:"online"`
	LatencyMs       float64       `json:"latencyMs"`
	ExternalPort    int           `json:"externalPort"`
	IndexersTotal   int           `json:"indexersTotal"`
	IndexersEnabled int           `json:"indexersEnabled"`
	IndexersHealthy int           `json:"indexersHealthy"`
	GrabsTotal      int           `json:"grabsTotal"`
	QueriesTotal    int           `json:"queriesTotal"`
	FailedQueries   int           `json:"failedQueries"`
	Error           string        `json:"error,omitempty"`
	Indexers        []IndexerInfo `json:"indexers"`
}

type RootFolder struct {
	ID         int    `json:"id"`
	Path       string `json:"path"`
	FreeSpace  int64  `json:"freeSpace"`
	Accessible bool   `json:"accessible"`
}

type QualityProfile struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type RadarrState struct {
	Configured      bool             `json:"configured"`
	Online          bool             `json:"online"`
	LatencyMs       float64          `json:"latencyMs"`
	ExternalPort    int              `json:"externalPort"`
	MoviesTotal     int              `json:"moviesTotal"`
	Monitored       int              `json:"monitored"`
	Downloaded      int              `json:"downloaded"`
	Missing         int              `json:"missing"`
	SizeOnDisk      int64            `json:"sizeOnDisk"`
	QueueCount      int              `json:"queueCount"`
	Error           string           `json:"error,omitempty"`
	RootFolders     []RootFolder     `json:"rootFolders"`
	QualityProfiles []QualityProfile `json:"qualityProfiles"`
}

type SonarrState struct {
	Configured      bool             `json:"configured"`
	Online          bool             `json:"online"`
	LatencyMs       float64          `json:"latencyMs"`
	ExternalPort    int              `json:"externalPort"`
	SeriesTotal     int              `json:"seriesTotal"`
	Monitored       int              `json:"monitored"`
	EpisodesTotal   int              `json:"episodesTotal"`
	EpisodesHave    int              `json:"episodesHave"`
	Missing         int              `json:"missing"`
	SizeOnDisk      int64            `json:"sizeOnDisk"`
	QueueCount      int              `json:"queueCount"`
	Error           string           `json:"error,omitempty"`
	RootFolders     []RootFolder     `json:"rootFolders"`
	QualityProfiles []QualityProfile `json:"qualityProfiles"`
}

type QBState struct {
	Configured       bool    `json:"configured"`
	Online           bool    `json:"online"`
	LatencyMs        float64 `json:"latencyMs"`
	ExternalPort     int     `json:"externalPort"`
	DlSpeed          int64   `json:"dlSpeed"`
	UlSpeed          int64   `json:"ulSpeed"`
	DlTotal          int64   `json:"dlTotal"`
	UlTotal          int64   `json:"ulTotal"`
	ActiveCount      int     `json:"activeCount"`
	DownloadingCount int     `json:"downloadingCount"`
	SeedingCount     int     `json:"seedingCount"`
	PausedCount      int     `json:"pausedCount"`
	DhtNodes         int     `json:"dhtNodes"`
	ConnectionStatus string  `json:"connectionStatus"`
	Error            string  `json:"error,omitempty"`
}

type Aria2State struct {
	Configured   bool    `json:"configured"`
	Online       bool    `json:"online"`
	LatencyMs    float64 `json:"latencyMs"`
	ExternalPort int     `json:"externalPort"`
	DlSpeed      int64   `json:"dlSpeed"`
	UlSpeed      int64   `json:"ulSpeed"`
	NumActive    int     `json:"numActive"`
	NumWaiting   int     `json:"numWaiting"`
	NumStopped   int     `json:"numStopped"`
	Version      string  `json:"version"`
	Error        string  `json:"error,omitempty"`
}

type JellyfinSession struct {
	ID           string  `json:"id"`
	UserName     string  `json:"userName"`
	Client       string  `json:"client"`
	DeviceName   string  `json:"deviceName"`
	NowPlaying   string  `json:"nowPlaying"`
	MediaType    string  `json:"mediaType"`
	ProgressPct  float64 `json:"progressPct"`
	IsPaused     bool    `json:"isPaused"`
	PlayMethod   string  `json:"playMethod"`
}

type JellyfinItem struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	Year      int    `json:"year,omitempty"`
	Series    string `json:"series,omitempty"`
	AddedAt   string `json:"addedAt,omitempty"`
}

type JellyfinState struct {
	Configured    bool              `json:"configured"`
	HasKey        bool              `json:"hasKey"`
	Online        bool              `json:"online"`
	LatencyMs     float64           `json:"latencyMs"`
	ExternalPort  int               `json:"externalPort"`
	ServerName    string            `json:"serverName"`
	Version       string            `json:"version"`
	ActiveStreams int               `json:"activeStreams"`
	MovieCount    int               `json:"movieCount"`
	SeriesCount   int               `json:"seriesCount"`
	EpisodeCount  int               `json:"episodeCount"`
	Error         string            `json:"error,omitempty"`
	Sessions      []JellyfinSession `json:"sessions"`
	RecentItems   []JellyfinItem    `json:"recentItems"`
}

type ServicesState struct {
	Prowlarr    ProwlarrState `json:"prowlarr"`
	Radarr      RadarrState   `json:"radarr"`
	Sonarr      SonarrState   `json:"sonarr"`
	QBittorrent QBState       `json:"qbittorrent"`
	Aria2       Aria2State    `json:"aria2"`
	Jellyfin    JellyfinState `json:"jellyfin"`
}

type SpeedPoint struct {
	Timestamp int64 `json:"t"`
	DlSpeed   int64 `json:"dl"`
	UlSpeed   int64 `json:"ul"`
}

type DownloadItem struct {
	ID         string  `json:"id"`
	Source     string  `json:"source"` // qb | aria2
	Name       string  `json:"name"`
	Size       int64   `json:"size"`
	Completed  int64   `json:"completed"`
	Progress   float64 `json:"progress"`
	DlSpeed    int64   `json:"dlSpeed"`
	UlSpeed    int64   `json:"ulSpeed"`
	ETA        int64   `json:"eta"`
	State      string  `json:"state"` // downloading | seeding | paused | queued | error | completed
	RawState   string  `json:"rawState"`
	Seeds      int     `json:"seeds"`
	Peers      int     `json:"peers"`
	Ratio      float64 `json:"ratio"`
	Category   string  `json:"category,omitempty"`
	SavePath   string  `json:"savePath,omitempty"`
	AddedOn    int64   `json:"addedOn"`
	ErrorMsg   string  `json:"errorMsg,omitempty"`
	IsAdult    bool    `json:"isAdult,omitempty"`
}

type ArrQueueItem struct {
	ID             int     `json:"id"`
	Service        string  `json:"service"` // radarr | sonarr
	Title          string  `json:"title"`
	SubTitle       string  `json:"subTitle,omitempty"`
	Status         string  `json:"status"`
	TrackedState   string  `json:"trackedState"`
	DownloadClient string  `json:"downloadClient"`
	Protocol       string  `json:"protocol"`
	Size           float64 `json:"size"`
	SizeLeft       float64 `json:"sizeLeft"`
	Progress       float64 `json:"progress"`
	TimeLeft       string  `json:"timeLeft,omitempty"`
	ErrorMessage   string  `json:"errorMessage,omitempty"`
}

type GDriveUploadItem struct {
	Name     string  `json:"name"`
	Source   string  `json:"source"` // rclone-mount | rclone-move
	Bytes    int64   `json:"bytes"`
	Size     int64   `json:"size"`
	Progress float64 `json:"progress"` // 0..100
	Speed    int64   `json:"speed"`    // bytes/sec
	ETA      int64   `json:"eta"`      // seconds
}

type GDriveUploadState struct {
	TotalSpeed  int64              `json:"totalSpeed"`
	ActiveCount int                `json:"activeCount"`
	QueuedCount int                `json:"queuedCount"`
	CacheBytes  int64              `json:"cacheBytes"`
	Items       []GDriveUploadItem `json:"items"`
}

type DownloadsState struct {
	TotalDlSpeed int64             `json:"totalDlSpeed"`
	TotalUlSpeed int64             `json:"totalUlSpeed"`
	SpeedHistory []SpeedPoint      `json:"speedHistory"`
	Items        []DownloadItem    `json:"items"`
	ArrQueue     []ArrQueueItem    `json:"arrQueue"`
	GDriveUpload GDriveUploadState `json:"gdriveUpload"`
}

type CalendarItem struct {
	ID          int    `json:"id"`
	Service     string `json:"service"` // radarr | sonarr
	Title       string `json:"title"`
	SubTitle    string `json:"subTitle,omitempty"`
	ReleaseDate string `json:"releaseDate"`
	HasFile     bool   `json:"hasFile"`
	Monitored   bool   `json:"monitored"`
	Overview    string `json:"overview,omitempty"`
	PosterURL   string `json:"posterUrl,omitempty"`
}

type WantedItem struct {
	ID          int    `json:"id"`
	ItemID      int    `json:"itemId"` // movieId or episodeId
	Service     string `json:"service"`
	Title       string `json:"title"`
	SubTitle    string `json:"subTitle,omitempty"`
	ReleaseDate string `json:"releaseDate,omitempty"`
	Monitored   bool   `json:"monitored"`
}

type LibraryItem struct {
	ID         int     `json:"id"`
	Service    string  `json:"service"` // radarr | sonarr
	Title      string  `json:"title"`
	Year       int     `json:"year"`
	Status     string  `json:"status"`
	Monitored  bool    `json:"monitored"`
	HasFile    bool    `json:"hasFile"`
	SizeOnDisk int64   `json:"sizeOnDisk"`
	Quality    string  `json:"quality,omitempty"`
	PosterURL  string  `json:"posterUrl,omitempty"`
	TmdbID     int     `json:"tmdbId,omitempty"`
	TvdbID     int     `json:"tvdbId,omitempty"`
	JellyfinID string  `json:"jellyfinId,omitempty"`
	Rating     float64 `json:"rating,omitempty"`
	Episodes   string  `json:"episodes,omitempty"`
}

type DashboardSnapshot struct {
	Version     uint64         `json:"version"`
	GeneratedAt time.Time      `json:"generatedAt"`
	ReadOnly    bool           `json:"readOnly"`
	LoginEnabled bool          `json:"loginEnabled,omitempty"`
	ServicePaths bool          `json:"servicePaths,omitempty"`
	Host        HostInfo       `json:"host"`
	Health      HealthSummary  `json:"health"`
	Services    ServicesState  `json:"services"`
	Downloads   DownloadsState `json:"downloads"`
	Calendar    []CalendarItem `json:"calendar"`
	Wanted      []WantedItem   `json:"wanted"`
	Library     []LibraryItem  `json:"library"`
}

type MediaHealthCompat struct {
	Services string                 `json:"services"`
	Indexers string                 `json:"indexers"`
	Alerts   int                    `json:"alerts"`
	GDrive   string                 `json:"gdrive"`
	Details  map[string]interface{} `json:"details"`
}
