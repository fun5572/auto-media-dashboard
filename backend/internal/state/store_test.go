package state

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"testing"
	"time"
)

func TestStoreSnapshotAndPreGzip(t *testing.T) {
	store := NewStore("198.51.100.10", false, false)

	sub := store.Subscribe()
	defer store.Unsubscribe(sub)

	store.Update(func(snap *DashboardSnapshot, ring *[]SpeedPoint) {
		snap.Health.Containers = []ContainerInfo{
			{Name: "prowlarr", Running: true, State: "running"},
			{Name: "radarr", Running: false, State: "exited"},
		}
		snap.Services.Prowlarr.IndexersEnabled = 5
		snap.Services.Prowlarr.IndexersHealthy = 4
		snap.Host.GDrive.Status = "online"
		*ring = append(*ring, SpeedPoint{Timestamp: time.Now().Unix(), DlSpeed: 1024, UlSpeed: 512})
	})

	payload := store.Get()
	if payload.Version < 2 {
		t.Fatalf("expected version >= 2, got %d", payload.Version)
	}
	if payload.Snapshot.Health.ServicesOnline != 1 || payload.Snapshot.Health.ServicesTotal != 2 {
		t.Fatalf("unexpected container counts: %d/%d", payload.Snapshot.Health.ServicesOnline, payload.Snapshot.Health.ServicesTotal)
	}
	if payload.Snapshot.Health.Overall != "critical" {
		t.Fatalf("expected critical overall status when container is down, got %s", payload.Snapshot.Health.Overall)
	}

	// Verify pre-gzipped payload decompresses identically to RawJSON
	gr, err := gzip.NewReader(bytes.NewReader(payload.GzipJSON))
	if err != nil {
		t.Fatalf("gzip reader failed: %v", err)
	}
	defer gr.Close()
	unzipped, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("gzip read failed: %v", err)
	}
	if !bytes.Equal(unzipped, payload.RawJSON) {
		t.Fatalf("pre-gzipped JSON mismatch")
	}

	// Verify backward-compatible health JSON
	var compat MediaHealthCompat
	if err := json.Unmarshal(payload.Health, &compat); err != nil {
		t.Fatalf("health compat unmarshal failed: %v", err)
	}
	if compat.Services != "1/2" || compat.Indexers != "4/5" || compat.GDrive != "在线" {
		t.Fatalf("unexpected compat health output: %+v", compat)
	}

	// Verify SSE subscriber received broadcast
	select {
	case msg := <-sub:
		if len(msg) == 0 {
			t.Fatal("empty SSE broadcast")
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for SSE broadcast")
	}
}

func BenchmarkStoreGet(b *testing.B) {
	store := NewStore("198.51.100.10", false, false)
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			p := store.Get()
			if len(p.GzipJSON) == 0 {
				b.Fatal("empty payload")
			}
		}
	})
}

func TestHealthWithoutDockerSocket(t *testing.T) {
	store := NewStore("", false, false)
	store.Update(func(s *DashboardSnapshot, _ *[]SpeedPoint) {
		s.Host.GDrive.Status = "online"
		s.Services.Prowlarr = ProwlarrState{Configured: true, Online: true}
		s.Services.QBittorrent = QBState{Configured: true}
	})
	health := store.Get().Snapshot.Health
	if health.ServicesTotal != 2 || health.ServicesOnline != 1 || health.Overall != "critical" {
		t.Fatalf("expected health of configured services, got %+v", health)
	}
}
