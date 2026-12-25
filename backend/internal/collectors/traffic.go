package collectors

import (
	"encoding/json"
	"os"
	"time"

	"auto-media-dashboard/internal/state"
)

func readTraffic(path string, now time.Time) *state.Traffic {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var traffic state.Traffic
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	if json.Unmarshal(data, &traffic) != nil || !traffic.Since.Equal(start) || traffic.UpdatedAt.Before(start) {
		return nil
	}
	return &traffic
}
