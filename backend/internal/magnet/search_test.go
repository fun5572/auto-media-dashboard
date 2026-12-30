package magnet

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestLiveSeedersWinBeforeQualityAndDedup(t *testing.T) {
	hash := strings.Repeat("a", 40)
	rows := []MagnetResult{
		{Name: "Example 4K REMUX", InfoHash: hash, Magnet: "m1", Score: 110000},
		{Name: "Example 1080p", InfoHash: hash, Magnet: "m2", Seeders: 12, Score: 82000},
		{Name: "Another", InfoHash: strings.Repeat("b", 40), Score: 120000},
	}
	got := dedupeAndSortMagnets(rows)
	if len(got) != 2 || got[0].Seeders != 12 || got[0].Magnet != "m2" {
		t.Fatalf("got %+v", got)
	}
}

func TestNoUnseededAutomaticGrab(t *testing.T) {
	if got := pickMatchingMagnet([]MagnetResult{{Name: "Example", Resolution: "4K"}}, SubscriptionRule{}); got != nil {
		t.Fatal("picked a release without seeders")
	}
}

func TestEpisodeNumberAloneIsNotATitle(t *testing.T) {
	if ok, _ := isRelevant("Other Show S01E01", "Example Series S01E01", false); ok {
		t.Fatal("wrong show")
	}
}

func TestMixedHashEncodings(t *testing.T) {
	hex := "0123456789abcdef0123456789abcdef01234567"
	if extractInfoHash("magnet:?xt=urn:btih:AERUKZ4JVPG66AJDIVTYTK6N54ASGRLH") != hex {
		t.Fatal("base32 and hex must deduplicate")
	}
}

func TestNormalQuickDownloadNeedsAPositiveReport(t *testing.T) {
	e := NewEngine(t.TempDir(), nil, func(context.Context, string, string, string, string) error {
		t.Fatal("unexpected download")
		return nil
	}, nil)
	key := "normal|all|test"
	e.searchCache[key] = cachedSearch{at: time.Now(), resp: MagnetSearchResponse{Results: []MagnetResult{{Name: "Test", Magnet: "magnet:?xt=test"}}}}
	if _, err := e.QuickDownload(context.Background(), QuickDownloadRequest{Query: "Test"}); err == nil {
		t.Fatal("missing warning")
	}
}

func TestLocalizedIndexerSearch(t *testing.T) {
	seeders := 9
	provider := func(ctx context.Context, query string, id int, alias bool) ([]ProwlarrItem, error) {
		if id != 7 || alias != (query == "Example 2014") {
			t.Errorf("wrong indexer %d", id)
		}
		if query == "测试片 2014" {
			return nil, nil
		}
		if query != "Example 2014" {
			t.Errorf("wrong query %q", query)
		}
		return []ProwlarrItem{
			{Title: "Example.2014.1080p", Seeders: &seeders, InfoHash: strings.Repeat("1", 40)},
			{Title: "Example.2022.4K", Seeders: &seeders, InfoHash: strings.Repeat("2", 40)},
		}, nil
	}
	alias := func(ctx context.Context, title string) string {
		if title != "测试片" {
			t.Errorf("unexpected title %q", title)
		}
		return "Example"
	}
	e := NewEngine(t.TempDir(), provider, nil, alias)
	result, err := e.Search(context.Background(), "测试片 2014", "prowlarr:7", "normal", true)
	if err != nil || result.Total != 1 || !result.Results[0].SeedsKnown || result.Results[0].Seeders != 9 {
		t.Fatalf("localized result %+v err %v", result, err)
	}
}

func TestAvailabilityGroups(t *testing.T) {
	items := dedupeAndSortMagnets([]MagnetResult{
		{Name: "dead", SeedsKnown: true, Score: 100}, {Name: "unknown", Score: 50}, {Name: "live", Seeders: 2, SeedsKnown: true, Score: 10},
	})
	if items[0].Name != "live" || items[1].Name != "unknown" || items[2].Name != "dead" {
		t.Fatal(items)
	}
	if ok, _ := isRelevant("Example 2019 1080p", "Example 2", false); ok {
		t.Fatal("matched a year as a sequel number")
	}
}
