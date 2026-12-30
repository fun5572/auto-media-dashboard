package config

import (
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Port              string
	HealthPort        string
	HostIP            string
	GDriveMountPath   string
	DataDir           string
	DockerSockPath    string
	MonitorContainers []string
	ReadOnlyMode      bool
	ServicePaths      bool

	ProwlarrURL string
	ProwlarrKey string

	RadarrURL string
	RadarrKey string

	SonarrURL          string
	SonarrKey          string
	SonarrEpisodeQueue bool

	QBURL  string
	QBUser string
	QBPass string

	Aria2URL    string
	Aria2Secret string

	JellyfinURL string
	JellyfinKey string

	ProwlarrExternalPort int
	RadarrExternalPort   int
	SonarrExternalPort   int
	QBExternalPort       int
	AriaNgExternalPort   int
	JellyfinExternalPort int
}

func Load() Config {
	containersRaw, set := os.LookupEnv("MONITOR_CONTAINERS")
	if !set {
		containersRaw = "prowlarr,radarr,sonarr,homepage"
	}
	var containers []string
	for _, c := range strings.Split(containersRaw, ",") {
		c = strings.TrimSpace(c)
		if c != "" {
			containers = append(containers, c)
		}
	}

	cfg := Config{
		Port:              envOr("PORT", "3000"),
		HealthPort:        envOr("HEALTH_PORT", "9999"),
		HostIP:            envOr("HOMEPAGE_VAR_HOST_IP", ""),
		GDriveMountPath:   envOr("GDRIVE_MOUNT_PATH", "/mnt/gdrive"),
		DataDir:           envOr("DATA_DIR", "/app/data"),
		DockerSockPath:    envOr("DOCKER_SOCK_PATH", "/var/run/docker.sock"),
		MonitorContainers: containers,
		ReadOnlyMode:      strings.EqualFold(os.Getenv("READ_ONLY_MODE"), "true"),

		ProwlarrURL: strings.TrimRight(envOr("PROWLARR_INTERNAL_URL", envOr("PROWLARR_URL", "http://prowlarr:9696")), "/"),
		ProwlarrKey: cleanSecret(envOr("HOMEPAGE_VAR_PROWLARR_KEY", os.Getenv("PROWLARR_API_KEY"))),

		RadarrURL: strings.TrimRight(envOr("RADARR_INTERNAL_URL", envOr("RADARR_URL", "http://radarr:7878")), "/"),
		RadarrKey: cleanSecret(envOr("HOMEPAGE_VAR_RADARR_KEY", os.Getenv("RADARR_API_KEY"))),

		SonarrURL:          strings.TrimRight(envOr("SONARR_INTERNAL_URL", envOr("SONARR_URL", "http://sonarr:8989")), "/"),
		SonarrKey:          cleanSecret(envOr("HOMEPAGE_VAR_SONARR_KEY", os.Getenv("SONARR_API_KEY"))),
		SonarrEpisodeQueue: strings.EqualFold(os.Getenv("SONARR_EPISODE_QUEUE"), "true"),

		QBURL:  strings.TrimRight(envOr("QB_INTERNAL_URL", "http://host.docker.internal:8090"), "/"),
		QBUser: envOr("HOMEPAGE_VAR_QB_USER", ""),
		QBPass: cleanSecret(os.Getenv("HOMEPAGE_VAR_QB_PASS")),

		Aria2URL:    envOr("ARIA2_INTERNAL_URL", "http://host.docker.internal:6800/jsonrpc"),
		Aria2Secret: cleanSecret(os.Getenv("HOMEPAGE_VAR_ARIA2_SECRET")),

		JellyfinURL: strings.TrimRight(envOr("JELLYFIN_INTERNAL_URL", "http://host.docker.internal:8096"), "/"),
		JellyfinKey: cleanSecret(envOr("HOMEPAGE_VAR_JELLYFIN_KEY", os.Getenv("JELLYFIN_API_KEY"))),

		ProwlarrExternalPort: envInt("PROWLARR_EXTERNAL_PORT", 9696),
		RadarrExternalPort:   envInt("RADARR_EXTERNAL_PORT", 7878),
		SonarrExternalPort:   envInt("SONARR_EXTERNAL_PORT", 8989),
		QBExternalPort:       envInt("QB_EXTERNAL_PORT", 8090),
		AriaNgExternalPort:   envInt("ARIANG_EXTERNAL_PORT", 6880),
		JellyfinExternalPort: envInt("JELLYFIN_EXTERNAL_PORT", 8096),
	}
	if strings.EqualFold(os.Getenv("JELLYFIN_ENABLED"), "false") {
		cfg.JellyfinURL, cfg.JellyfinKey, cfg.JellyfinExternalPort = "", "", 0
	}
	cfg.ServicePaths = strings.EqualFold(os.Getenv("DASHBOARD_SERVICE_PATHS"), "true") && !cfg.ReadOnlyMode &&
		os.Getenv("DASHBOARD_PASSWORD_FILE") != "" && !strings.EqualFold(os.Getenv("DEMO_MODE"), "true")
	if os.Getenv("ARIANG_EXTERNAL_PORT") == "0" {
		cfg.AriaNgExternalPort = 0
	}
	return cfg
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return fallback
}

func cleanSecret(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || strings.HasPrefix(v, "your_") {
		return ""
	}
	return v
}
