package collectors

import (
	"os"
	"testing"
	"time"
)

func TestReadTraffic(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	file := t.TempDir() + "/traffic.json"
	if readTraffic(file, now) != nil {
		t.Fatal("missing snapshot shown as zero")
	}
	data := `{"since":"2026-12-01T00:00:00Z","updatedAt":"2026-12-25T11:45:00Z","outbound":6000000000,"inbound":7500000000,"partial":true}`
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	got := readTraffic(file, now)
	if got == nil || got.Outbound != 6000000000 || got.Inbound != 7500000000 || !got.Partial {
		t.Fatal("incorrect traffic snapshot")
	}
	if readTraffic(file, now.AddDate(0, 0, 7)) != nil {
		t.Fatal("showing last month's traffic after UTC rollover")
	}
}
