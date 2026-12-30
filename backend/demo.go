package main

import (
	"context"
	"encoding/json"
	"math/rand"
	"time"

	"auto-media-dashboard/internal/collectors"
	"auto-media-dashboard/internal/state"
)

func (s *Server) seedDemoState() {
	now := time.Now()
	ring := make([]state.SpeedPoint, 0, 40)
	for i := 39; i >= 0; i-- {
		ring = append(ring, state.SpeedPoint{
			Timestamp: now.Add(-time.Duration(i*2) * time.Second).Unix(),
			DlSpeed:   int64(28_000_000 + rand.Intn(14_000_000)),
			UlSpeed:   int64(1_800_000 + rand.Intn(1_200_000)),
		})
	}

	s.store.Update(func(snap *state.DashboardSnapshot, r *[]state.SpeedPoint) {
		*r = ring
		snap.Host = state.HostInfo{
			ConfiguredIP:  s.cfg.HostIP,
			Hostname:      "gdrive-nas-tokyo",
			UptimeSec:     86400*12 + 4320,
			CpuPercent:    14.6,
			MemUsedBytes:  3_120_000_000,
			MemTotalBytes: 8_589_934_592,
			MemPercent:    36.3,
			Load1:         0.52,
			DiskRoot: state.DiskInfo{
				Path:       "/",
				UsedBytes:  42_000_000_000,
				TotalBytes: 100_000_000_000,
				FreeBytes:  58_000_000_000,
				Percent:    42.0,
			},
			GDrive: state.GDriveStatus{
				Path:       "/mnt/gdrive",
				Status:     "online",
				LatencyMs:  1.4,
				HasEntries: true,
				UsedBytes:  4_200_000_000_000,
				TotalBytes: 10_000_000_000_000,
				FreeBytes:  5_800_000_000_000,
				Percent:    42.0,
				TopDirs:    []string{"Anime", "Downloads", "Movies", "TV Shows"},
			},
		}

		snap.Health.Containers = []state.ContainerInfo{
			{Name: "prowlarr", ID: "8f12c9a01b23", State: "running", Status: "Up 12 days (healthy)", Image: "lscr.io/linuxserver/prowlarr:latest", Running: true},
			{Name: "radarr", ID: "4e91b2c88d10", State: "running", Status: "Up 12 days (healthy)", Image: "lscr.io/linuxserver/radarr:latest", Running: true},
			{Name: "sonarr", ID: "9a33f1e22c04", State: "running", Status: "Up 12 days (healthy)", Image: "lscr.io/linuxserver/sonarr:latest", Running: true},
			{Name: "homepage", ID: "1c77d0b44a98", State: "running", Status: "Up 2 hours (healthy)", Image: "auto-media-dashboard:latest", Running: true},
		}

		snap.Health.Alerts = []state.HealthAlert{
			{Source: "Prowlarr", Type: "warning", Message: "索引器 TorrentGalaxy 请求速率受限，将在 14 分钟后自动恢复"},
		}

		snap.Services.Prowlarr = state.ProwlarrState{
			Configured:      true,
			Online:          true,
			LatencyMs:       3.2,
			ExternalPort:    9696,
			IndexersTotal:   6,
			IndexersEnabled: 5,
			IndexersHealthy: 4,
			GrabsTotal:      1428,
			QueriesTotal:    9640,
			FailedQueries:   12,
			Indexers: []state.IndexerInfo{
				{ID: 1, Name: "Nyaa.si", Protocol: "torrent", Privacy: "public", Enabled: true, Healthy: true, Grabs: 612, Queries: 3200},
				{ID: 2, Name: "1337x", Protocol: "torrent", Privacy: "public", Enabled: true, Healthy: true, Grabs: 410, Queries: 2800},
				{ID: 3, Name: "YTS", Protocol: "torrent", Privacy: "public", Enabled: true, Healthy: true, Grabs: 215, Queries: 1450},
				{ID: 4, Name: "EZTV", Protocol: "torrent", Privacy: "public", Enabled: true, Healthy: true, Grabs: 132, Queries: 1210},
				{ID: 5, Name: "TorrentGalaxy", Protocol: "torrent", Privacy: "public", Enabled: true, Healthy: false, DisabledTill: now.Add(14 * time.Minute).Format(time.RFC3339), FailCount: 4, Grabs: 59, Queries: 980},
				{ID: 6, Name: "RARBG-Mirror", Protocol: "torrent", Privacy: "public", Enabled: false, Healthy: false},
			},
		}

		snap.Services.Radarr = state.RadarrState{
			Configured:   true,
			Online:       true,
			LatencyMs:    4.5,
			ExternalPort: 7878,
			MoviesTotal:  486,
			Monitored:    452,
			Downloaded:   448,
			Missing:      4,
			SizeOnDisk:   2_640_000_000_000,
			QueueCount:   2,
			RootFolders: []state.RootFolder{
				{ID: 1, Path: "/mnt/gdrive/Movies", FreeSpace: 5_800_000_000_000, Accessible: true},
			},
			QualityProfiles: []state.QualityProfile{
				{ID: 1, Name: "Bluray-1080p"},
				{ID: 2, Name: "Remux-2160p"},
			},
		}

		snap.Services.Sonarr = state.SonarrState{
			Configured:    true,
			Online:        true,
			LatencyMs:     4.9,
			ExternalPort:  8989,
			SeriesTotal:   74,
			Monitored:     68,
			EpisodesTotal: 2340,
			EpisodesHave:  2318,
			Missing:       22,
			SizeOnDisk:    1_560_000_000_000,
			QueueCount:    1,
			RootFolders: []state.RootFolder{
				{ID: 1, Path: "/mnt/gdrive/TV Shows", FreeSpace: 5_800_000_000_000, Accessible: true},
			},
			QualityProfiles: []state.QualityProfile{
				{ID: 1, Name: "WEB-DL 1080p"},
				{ID: 2, Name: "4K HDR"},
			},
		}

		snap.Services.QBittorrent = state.QBState{
			Configured:       true,
			Online:           true,
			LatencyMs:        2.1,
			ExternalPort:     8090,
			DlSpeed:          34_800_000,
			UlSpeed:          2_400_000,
			DlTotal:          482_000_000_000,
			UlTotal:          198_000_000_000,
			ActiveCount:      3,
			DownloadingCount: 2,
			SeedingCount:     18,
			DhtNodes:         312,
			ConnectionStatus: "connected",
		}

		snap.Services.Aria2 = state.Aria2State{
			Configured:   true,
			Online:       true,
			LatencyMs:    1.6,
			ExternalPort: 6880,
			DlSpeed:      8_200_000,
			UlSpeed:      0,
			NumActive:    1,
			NumWaiting:   1,
			NumStopped:   6,
			Version:      "1.37.0",
		}

		snap.Services.Jellyfin = state.JellyfinState{
			Configured:    true,
			HasKey:        true,
			Online:        true,
			LatencyMs:     1.8,
			ExternalPort:  8096,
			ServerName:    "GDrive Cinema",
			Version:       "10.10.3",
			ActiveStreams: 1,
			MovieCount:    448,
			SeriesCount:   74,
			EpisodeCount:  2318,
			Sessions: []state.JellyfinSession{
				{
					ID:          "sess-1",
					UserName:    "IVMYM",
					Client:      "Infuse",
					DeviceName:  "Apple TV 4K",
					NowPlaying:  "Severance · S02E05 Trojan's Horse",
					MediaType:   "Episode",
					ProgressPct: 62.4,
					PlayMethod:  "DirectPlay",
				},
			},
			RecentItems: []state.JellyfinItem{
				{ID: "jf1", Name: "Dune: Part Two", Type: "Movie", Year: 2024},
				{ID: "jf2", Name: "Severance", Type: "Series", Year: 2022},
				{ID: "jf3", Name: "Oppenheimer", Type: "Movie", Year: 2023},
				{ID: "jf4", Name: "Solo Leveling", Type: "Series", Year: 2024},
			},
		}

		snap.Downloads = state.DownloadsState{
			TotalDlSpeed: 43_000_000,
			TotalUlSpeed: 2_400_000,
			SpeedHistory: ring,
			Items: []state.DownloadItem{
				{
					ID:        "qb-hash-1",
					Source:    "qb",
					Name:      "Blade.Runner.2049.2017.2160p.UHD.BluRay.REMUX.HEVC.DTS-HD.MA.7.1",
					Size:      64_400_000_000,
					Completed: 43_800_000_000,
					Progress:  68.0,
					DlSpeed:   26_400_000,
					UlSpeed:   1_500_000,
					ETA:       780,
					State:     "downloading",
					RawState:  "downloading",
					Seeds:     48,
					Peers:     12,
					Ratio:     0.24,
					Category:  "radarr",
					SavePath:  "/downloads/movies",
				},
				{
					ID:        "qb-hash-2",
					Source:    "qb",
					Name:      "Severance.S02E06.1080p.ATVP.WEB-DL.DDP5.1.H.264",
					Size:      3_200_000_000,
					Completed: 1_440_000_000,
					Progress:  45.0,
					DlSpeed:   8_400_000,
					UlSpeed:   420_000,
					ETA:       210,
					State:     "downloading",
					RawState:  "downloading",
					Seeds:     112,
					Peers:     29,
					Ratio:     0.15,
					Category:  "sonarr",
					SavePath:  "/downloads/tv",
				},
				{
					ID:        "aria2-gid-1",
					Source:    "aria2",
					Name:      "The.Wild.Robot.2024.1080p.WEB-DL.DDP5.1.Atmos.H264.mkv",
					Size:      8_600_000_000,
					Completed: 6_880_000_000,
					Progress:  80.0,
					DlSpeed:   8_200_000,
					ETA:       209,
					State:     "downloading",
					RawState:  "active",
					Peers:     16,
					SavePath:  "/mnt/gdrive/Movies",
				},
				{
					ID:        "qb-hash-3",
					Source:    "qb",
					Name:      "Interstellar.2014.IMAX.2160p.BluRay.x265.10bit.HDR",
					Size:      28_900_000_000,
					Completed: 28_900_000_000,
					Progress:  100.0,
					UlSpeed:   480_000,
					State:     "seeding",
					RawState:  "uploading",
					Seeds:     18,
					Peers:     4,
					Ratio:     2.41,
					Category:  "radarr",
					SavePath:  "/downloads/movies",
				},
			},
			ArrQueue: []state.ArrQueueItem{
				{ID: 101, Service: "radarr", Title: "Blade Runner 2049", SubTitle: "2160p UHD BluRay REMUX", Status: "downloading", TrackedState: "downloading", DownloadClient: "qBittorrent", Protocol: "torrent", Size: 64_400_000_000, SizeLeft: 20_600_000_000, Progress: 68.0, TimeLeft: "00:13:00"},
				{ID: 202, Service: "sonarr", Title: "Severance", SubTitle: "S02E06 · Attila", Status: "downloading", TrackedState: "downloading", DownloadClient: "qBittorrent", Protocol: "torrent", Size: 3_200_000_000, SizeLeft: 1_760_000_000, Progress: 45.0, TimeLeft: "00:03:30"},
			},
		}

		snap.Calendar = []state.CalendarItem{
			{ID: 1, Service: "sonarr", Title: "Severance", SubTitle: "S02E07 · Chikhai Bardo", ReleaseDate: now.Add(18 * time.Hour).Format(time.RFC3339), Monitored: true},
			{ID: 2, Service: "sonarr", Title: "Solo Leveling", SubTitle: "S02E09 · It Was All Worth It", ReleaseDate: now.Add(48 * time.Hour).Format(time.RFC3339), Monitored: true},
			{ID: 3, Service: "radarr", Title: "Mickey 17", SubTitle: "2025", ReleaseDate: now.Add(96 * time.Hour).Format(time.RFC3339), Monitored: true},
		}

		snap.Wanted = []state.WantedItem{
			{ID: 11, ItemID: 11, Service: "radarr", Title: "Anora", SubTitle: "2024", Monitored: true},
			{ID: 22, ItemID: 22, Service: "sonarr", Title: "The White Lotus", SubTitle: "S03E02 · Special Treatments", Monitored: true},
		}

		snap.Library = []state.LibraryItem{
			{ID: 1, Service: "radarr", Title: "Dune: Part Two", Year: 2024, Status: "released", Monitored: true, HasFile: true, SizeOnDisk: 24_500_000_000, Quality: "Bluray-2160p", Rating: 8.3},
			{ID: 2, Service: "radarr", Title: "Blade Runner 2049", Year: 2017, Status: "released", Monitored: true, HasFile: false, Rating: 8.0},
			{ID: 3, Service: "sonarr", Title: "Severance", Year: 2022, Status: "continuing", Monitored: true, HasFile: true, SizeOnDisk: 48_000_000_000, Rating: 8.7, Episodes: "14/19"},
			{ID: 4, Service: "sonarr", Title: "Solo Leveling", Year: 2024, Status: "continuing", Monitored: true, HasFile: true, SizeOnDisk: 18_200_000_000, Rating: 8.5, Episodes: "20/24"},
		}
	})
}

func (s *Server) runDemoLoop(ctx context.Context) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.store.Update(func(snap *state.DashboardSnapshot, ring *[]state.SpeedPoint) {
				dl := int64(26_000_000 + rand.Intn(18_000_000))
				ul := int64(1_400_000 + rand.Intn(1_500_000))
				snap.Host.CpuPercent = float64(100+rand.Intn(90)) / 10.0
				snap.Downloads.TotalDlSpeed = dl
				snap.Downloads.TotalUlSpeed = ul
				snap.Services.QBittorrent.DlSpeed = dl - 8_000_000
				snap.Services.QBittorrent.UlSpeed = ul
				if len(snap.Downloads.Items) > 0 && snap.Downloads.Items[0].Progress < 99.5 {
					snap.Downloads.Items[0].Progress = float64(int((snap.Downloads.Items[0].Progress+0.4)*10)) / 10
					snap.Downloads.Items[0].DlSpeed = dl - 8_000_000
				}
				*ring = append(*ring, state.SpeedPoint{
					Timestamp: time.Now().Unix(),
					DlSpeed:   dl,
					UlSpeed:   ul,
				})
				if len(*ring) > 60 {
					*ring = (*ring)[len(*ring)-60:]
				}
				history := make([]state.SpeedPoint, len(*ring))
				copy(history, *ring)
				snap.Downloads.SpeedHistory = history
			})
		}
	}
}

func demoLookup(q string) []collectors.LookupResult {
	return []collectors.LookupResult{
		{
			Service:  "radarr",
			Title:    q + " (Movie)",
			Year:     2024,
			Overview: "Demo lookup result matching query: " + q,
			TmdbID:   693134,
			Rating:   8.4,
			Raw:      json.RawMessage(`{"title":"Demo Movie","tmdbId":693134}`),
		},
		{
			Service:  "sonarr",
			Title:    q + " (Series)",
			Year:     2023,
			Overview: "Demo TV series lookup result matching query: " + q,
			TvdbID:   371980,
			Rating:   8.7,
			Raw:      json.RawMessage(`{"title":"Demo Series","tvdbId":371980}`),
		},
	}
}

func demoProwlarrSearch(q string) []collectors.ProwlarrSearchResult {
	first, second := 142, 88
	return []collectors.ProwlarrSearchResult{
		{
			GUID:      "demo-1",
			Title:     q + ".2024.2160p.WEB-DL.DDP5.1.Atmos.H265-FLUX",
			Indexer:   "1337x",
			IndexerID: 2,
			Size:      14_800_000_000,
			Seeders:   &first,
			Leechers:  19,
			Protocol:  "torrent",
			MagnetURL: "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567",
		},
		{
			GUID:      "demo-2",
			Title:     q + ".2024.1080p.BluRay.x264-SPARKS",
			Indexer:   "Nyaa.si",
			IndexerID: 1,
			Size:      6_200_000_000,
			Seeders:   &second,
			Leechers:  7,
			Protocol:  "torrent",
			MagnetURL: "magnet:?xt=urn:btih:abcdef0123456789abcdef0123456789abcdef01",
		},
	}
}
