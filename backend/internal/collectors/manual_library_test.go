package collectors

import (
	"os"
	"path/filepath"
	"testing"

	"auto-media-dashboard/internal/state"
)

func TestMergeManualLibrary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manual.json")
	rows := `{
		"movie":{"id":-10,"service":"radarr","status":"manual","title":"已上传","tmdbId":19,"hasFile":true,"sizeOnDisk":123},
		"series":{"id":-11,"service":"sonarr","status":"manual","title":"Series","tvdbId":7,"hasFile":true,"sizeOnDisk":18},
		"other":{"id":-12,"service":"private","status":"manual","title":"Hidden","hasFile":true,"sizeOnDisk":51}
	}`
	if err := os.WriteFile(path, []byte(rows), 0600); err != nil {
		t.Fatal(err)
	}
	initial := []state.LibraryItem{{Service: "radarr", Title: "Managed", TmdbID: 20, HasFile: true}}
	got := mergeManualLibrary(initial, path)
	if len(got) != 3 || got[1].Title != "已上传" || got[1].SizeOnDisk != 123 {
		t.Fatalf("missing or unexpected records: %+v", got)
	}
	got = mergeManualLibrary([]state.LibraryItem{
		{ID: 8, Service: "radarr", Title: "Different translation", TmdbID: 19, HasFile: true, SizeOnDisk: 200},
		{ID: 9, Service: "sonarr", Title: "Tracked", TvdbID: 7},
	}, path)
	if len(got) != 2 || got[0].ID != 8 || got[0].SizeOnDisk != 200 || !got[1].HasFile || got[1].ID != 9 {
		t.Fatalf("wrong merge: %+v", got)
	}
}

func TestManualTitlesWithDifferentIDsAreDistinct(t *testing.T) {
	movie := state.LibraryItem{Service: "radarr", Year: 2026, Title: "Same", TmdbID: 1}
	other := movie
	other.TmdbID = 2
	if matchingTitle([]state.LibraryItem{movie}, other) >= 0 {
		t.Fatal("conflicting movie IDs merged")
	}
	other.TmdbID = 0
	if matchingTitle([]state.LibraryItem{movie}, other) != 0 {
		t.Fatal("missing year/title match")
	}
}
