package collectors

import (
	"encoding/json"
	"os"
	"sort"
	"strings"

	"auto-media-dashboard/internal/state"
)

// The upload worker publishes only verified, non-private video records.
// Service is the library category used by the desktop and mobile filters.
func mergeManualLibrary(lib []state.LibraryItem, path string) []state.LibraryItem {
	data, err := os.ReadFile(path)
	var records map[string]state.LibraryItem
	if err != nil || json.Unmarshal(data, &records) != nil {
		return lib
	}
	var added []state.LibraryItem
	for _, item := range records {
		if item.Status != "manual" || item.ID >= 0 || !item.HasFile || item.SizeOnDisk <= 0 ||
			(item.Service != "radarr" && item.Service != "sonarr") {
			continue
		}
		i := matchingTitle(lib, item)
		if i < 0 {
			added = append(added, item)
		} else if !lib[i].HasFile && lib[i].SizeOnDisk == 0 {
			lib[i].HasFile = true
			lib[i].SizeOnDisk = item.SizeOnDisk
			lib[i].Status = item.Status
			lib[i].Episodes = item.Episodes
		}
	}
	if len(added) == 0 {
		return lib
	}
	sort.Slice(added, func(i, j int) bool { return added[i].ID < added[j].ID })
	return append(added, lib...)
}

func matchingTitle(lib []state.LibraryItem, item state.LibraryItem) int {
	for i, known := range lib {
		if known.Service != item.Service {
			continue
		}
		a, b := known.TmdbID, item.TmdbID
		if item.Service == "sonarr" {
			a, b = known.TvdbID, item.TvdbID
		}
		if a > 0 && b > 0 {
			if a == b {
				return i
			}
		} else if item.Year > 0 && known.Year == item.Year && strings.EqualFold(known.Title, item.Title) {
			return i
		}
	}
	return -1
}
