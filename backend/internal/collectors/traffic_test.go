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
	data := `{"since":"2026-12-01T00:00:00Z","updatedAt":"2026-12-25T11:45:00Z","outbound":6000000000,"inbound":7500000000,"partial":true,"billing":{"currency":"SGD","amount":0,"egressGB":0.4}}`
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	got := readTraffic(file, now)
	if got == nil || got.Outbound != 6000000000 || got.Inbound != 7500000000 || !got.Partial {
		t.Fatal("incorrect traffic snapshot")
	}
	if got.Billing == nil || got.Billing.Currency != "SGD" || got.Billing.Amount == nil || *got.Billing.Amount != 0 ||
		got.Billing.EgressGB == nil || *got.Billing.EgressGB != 0.4 {
		t.Fatal("zero cost or public egress lost")
	}
	if readTraffic(file, now.AddDate(0, 0, 7)) != nil {
		t.Fatal("showing last month's traffic after UTC rollover")
	}
}
