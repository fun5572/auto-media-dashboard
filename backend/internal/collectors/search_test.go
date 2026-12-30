package collectors

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"auto-media-dashboard/internal/config"
)

func TestSearchIndexersPreservesRowsUntilTitleFiltering(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ids := r.URL.Query()["indexerIds"]
		if len(ids) != 2 || ids[0] != "7" || ids[1] != "9" {
			t.Errorf("wrong indexers %v", ids)
		}
		zero := 0
		rows := make([]ProwlarrSearchResult, 65)
		rows[0].Seeders = &zero
		rows[64].Title = "Example"
		rows[64].GUID = "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567"
		rows[64].DownloadURL = "http://indexer/download?apikey=examplekey"
		json.NewEncoder(w).Encode(rows)
	}))
	defer server.Close()
	a := NewArrCollector(config.Config{ProwlarrURL: server.URL, ProwlarrKey: "examplekey"})
	rows, err := a.SearchIndexers(context.Background(), "Example", 7, 9)
	if err != nil || len(rows) != 65 || rows[0].Seeders == nil || rows[64].Seeders != nil ||
		rows[64].MagnetURL == "" || rows[64].DownloadURL != "" {
		t.Fatalf("unexpected result count or unsafe links, count=%d err=%v", len(rows), err)
	}
}

func TestCatalogTitleUsesExactAliasOrUnambiguousSeries(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v3/series/lookup" {
			w.Write([]byte(`[{"title":"Example Show"}]`))
		} else if r.URL.Query().Get("term") == "测试剧集" {
			w.Write([]byte(`[{"title":"El Camino: An Example Show Movie","alternateTitles":[{"title":"测试剧集"}]}]`))
		} else {
			w.Write([]byte(`[{"title":"Example Movie","alternateTitles":[{"title":"测试电影"}]}]`))
		}
	}))
	defer server.Close()
	a := NewArrCollector(config.Config{RadarrURL: server.URL, RadarrKey: "test", SonarrURL: server.URL, SonarrKey: "test"})
	if title := a.SearchTitle(context.Background(), "测试电影"); title != "Example Movie" {
		t.Errorf("expected exact movie alias, got %q", title)
	}
	if title := a.SearchTitle(context.Background(), "测试剧集"); title != "Example Show" {
		t.Errorf("selected a spin-off instead of the series: %q", title)
	}
	if title := a.SearchTitle(context.Background(), "同名"); title != "" {
		t.Errorf("ambiguous alias %q", title)
	}
}
