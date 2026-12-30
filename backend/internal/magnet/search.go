package magnet

import (
	"context"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const browserUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36"

var NormalSources = []SourceInfo{
	{ID: "prowlarr", Label: "Prowlarr 索引池"},
	{ID: "5cili", Label: "无极磁链"},
	{ID: "btdig", Label: "BTDigg"},
	{ID: "apibay", Label: "PirateBay"},
	{ID: "solid", Label: "SolidTorrents"},
	{ID: "nyaa", Label: "Nyaa"},
	{ID: "cilixiong", Label: "磁力熊"},
}

var AdultSources = []SourceInfo{
	{ID: "javdb", Label: "JavDB 磁链库", Adult: true},
	{ID: "sukebei", Label: "Sukebei Nyaa", Adult: true},
	{ID: "btdig", Label: "BTDigg", Adult: true},
	{ID: "5cili", Label: "无极磁链", Adult: true},
}

func SourceLabelByID(id string) string {
	for _, s := range NormalSources {
		if s.ID == id {
			return s.Label
		}
	}
	for _, s := range AdultSources {
		if s.ID == id {
			return s.Label
		}
	}
	return id
}

type ProwlarrItem struct {
	Title       string
	Indexer     string
	Size        int64
	Seeders     *int
	Leechers    int
	MagnetURL   string
	DownloadURL string
	InfoHash    string
	PublishDate string
}

type ProwlarrFunc func(ctx context.Context, query string, indexerID int, alias bool) ([]ProwlarrItem, error)

var (
	reTags        = regexp.MustCompile(`<[^>]+>`)
	reBtih        = regexp.MustCompile(`(?i)btih:([a-f0-9]{40}|[a-z2-7]{32})`)
	reMagnetHref  = regexp.MustCompile(`(?i)(?:href|value|data-clipboard-text)=["'](magnet:\?xt=urn:btih:[^"']+)["']`)
	reSizeGeneral = regexp.MustCompile(`(?i)([\d.]+)\s*([KMGT]i?B|B)\b`)
	reTitleSuffix = regexp.MustCompile(`(?i)^(.+?)\s*[(（]?((?:19|20)\d{2}|S\d{1,2}(?:E\d{1,3})?)[)）]?$`)
	reYear        = regexp.MustCompile(`\b(19\d{2}|20\d{2})\b`)
	reJavCode     = regexp.MustCompile(`(?i)\b([a-z]{2,6})[-_]?0*(\d{2,5})\b`)

	re4K    = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(2160p|4k|uhd|3840\s*[x×]\s*2160)(?:[^a-z0-9]|$)`)
	re1080p = regexp.MustCompile(`(?i)(?:bd\.?|hd\.?|full\.?|f)?1080p?\b|\bfhd\b|1920\s*[x×]\s*1080`)
	re720p  = regexp.MustCompile(`(?i)(?:bd\.?|hd\.?)?720p\b|\bhd720\b`)
	re480p  = regexp.MustCompile(`(?i)\b(480p|360p)\b`)

	reRemux  = regexp.MustCompile(`(?i)\b(bd\s*remux|remux)\b`)
	reBluray = regexp.MustCompile(`(?i)\b(blu-?ray|bdrip)\b`)
	reWebDL  = regexp.MustCompile(`(?i)\b(web-?dl|webrip|web-?rip)\b`)
	reHDTV   = regexp.MustCompile(`(?i)\b(hdtv|hdrip)\b`)
	reCam    = regexp.MustCompile(`(?i)\b(cam|hdcam|telesync|hdts|screener)\b`)

	reChineseSub = regexp.MustCompile(`(?i)(中字|字幕|简繁|简体|繁体|中英|国语|cnsub|chinese|[-_.\s\[]c[\]\s._-]|[-_]ch\b|\bchs\b|\bcht\b)`)

	reCiliRow      = regexp.MustCompile(`(?is)<tr[\s>](.*?)</tr>`)
	reCiliLink     = regexp.MustCompile(`(?is)href=["'](/![A-Za-z0-9_-]+)["'][^>]*>(.*?)</a>`)
	reCiliDate     = regexp.MustCompile(`(\d{4}-\d{2}-\d{2})`)
	reBtdigName    = regexp.MustCompile(`(?is)class=["']torrent_name["'].*?<a[^>]*>(.*?)</a>`)
	reBtdigSize    = regexp.MustCompile(`(?is)class=["']torrent_size["'][^>]*>([^<]*)<`)
	reBtdigAge     = regexp.MustCompile(`(?is)class=["']torrent_age["'][^>]*>([^<]*)<`)
	reNyaaRow      = regexp.MustCompile(`(?is)<tr class="(?:default|success|danger)">.*?<a href="(/view/\d+)"[^>]*title="([^"]*)".*?href="(magnet:\?[^"]+)".*?<td class="text-center">([^<]*)</td>.*?<td class="text-center" data-timestamp="(\d+)"[^>]*>.*?<td class="text-center">(\d+)</td>\s*<td class="text-center">(\d+)</td>`)
	reCilixiongHit = regexp.MustCompile(`(?is)href=["'](/(?:movie|drama)/\d+\.html)["'][^>]*>(.*?)</a>`)
	reJavdbListBox = regexp.MustCompile(`(?is)<a href="(/v/[A-Za-z0-9]+)" class="box"[^>]*>(.*?)</a>`)
	reJavdbCode    = regexp.MustCompile(`(?is)<div class="video-title">\s*<strong>([^<]+)</strong>\s*([^<]*)</div>`)
	reJavdbMagItem = regexp.MustCompile(`(?is)<div class="item[^"]*"[^>]*data-type="magnet"[^>]*>(.*?)</div>\s*</div>`)
	reJavdbMagName = regexp.MustCompile(`(?is)<span class="name">([^<]+)</span>`)
	reJavdbMagMeta = regexp.MustCompile(`(?is)<span class="meta">([^<]+)</span>`)
	reJavdbMagTime = regexp.MustCompile(`(?is)<span class="time">([^<]+)</span>`)
)

var noiseTokens = map[string]bool{
	"1080p": true, "720p": true, "2160p": true, "480p": true, "4k": true, "uhd": true,
	"hdr": true, "bluray": true, "bdrip": true, "webrip": true, "web": true, "dl": true,
	"webdl": true, "hdtv": true, "remux": true, "x264": true, "x265": true, "h264": true,
	"h265": true, "hevc": true, "aac": true, "dts": true, "atmos": true, "mp4": true,
	"mkv": true, "the": true, "and": true, "for": true,
}

func stripHTML(s string) string {
	clean := reTags.ReplaceAllString(s, "")
	clean = html.UnescapeString(clean)
	return strings.TrimSpace(strings.Join(strings.Fields(clean), " "))
}

func extractInfoHash(magnetURI string) string {
	m := reBtih.FindStringSubmatch(magnetURI)
	if len(m) >= 2 {
		return canonicalHash(m[1])
	}
	return ""
}

func canonicalHash(s string) string {
	s = strings.TrimSpace(s)
	if len(s) == 32 {
		if raw, err := base32.StdEncoding.DecodeString(strings.ToUpper(s)); err == nil {
			return hex.EncodeToString(raw)
		}
	}
	return strings.ToLower(s)
}

func buildMagnetURI(hash, name string) string {
	h := canonicalHash(hash)
	if h == "" {
		return ""
	}
	if name != "" {
		return fmt.Sprintf("magnet:?xt=urn:btih:%s&dn=%s", h, url.QueryEscape(name))
	}
	return "magnet:?xt=urn:btih:" + h
}

func parseHumanSize(s string) int64 {
	s = strings.ReplaceAll(s, "\u00a0", " ")
	m := reSizeGeneral.FindStringSubmatch(s)
	if len(m) < 3 {
		return 0
	}
	val, err := strconv.ParseFloat(m[1], 64)
	if err != nil || val <= 0 {
		return 0
	}
	unit := strings.ToUpper(m[2])
	switch unit {
	case "KB", "KIB":
		return int64(val * 1024)
	case "MB", "MIB":
		return int64(val * 1024 * 1024)
	case "GB", "GIB":
		return int64(val * 1024 * 1024 * 1024)
	case "TB", "TIB":
		return int64(val * 1024 * 1024 * 1024 * 1024)
	default:
		return int64(val)
	}
}

func (e *Engine) fetchText(ctx context.Context, targetURL string, headers map[string]string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := e.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 3*1024*1024))
	if err != nil {
		return "", err
	}
	txt := string(body)
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if strings.Contains(txt, "<title>Just a moment...</title>") || strings.Contains(txt, "cf-browser-verification") {
		return "", fmt.Errorf("上游站点开启了人机验证保护")
	}
	return txt, nil
}

// Search executes multi-source magnet aggregation with caching, relevance filtering, and quality ranking.
func (e *Engine) Search(ctx context.Context, query, source, mode string, fresh bool) (MagnetSearchResponse, error) {
	start := time.Now()
	q := strings.TrimSpace(query)
	if mode != "adult" {
		mode = "normal"
	}
	if source == "" {
		source = "all"
	}
	resp := MagnetSearchResponse{
		Query:   q,
		Mode:    mode,
		Source:  source,
		Sources: make(map[string]SourceMeta),
		Results: []MagnetResult{},
	}
	if q == "" {
		return resp, fmt.Errorf("请输入搜索关键词或番号")
	}

	// Never allow adult sources in normal mode
	if mode != "adult" && (source == "sukebei" || source == "javdb") {
		return resp, fmt.Errorf("请先解锁成人模式后再使用该搜索源")
	}

	cacheKey := fmt.Sprintf("%s|%s|%s", mode, source, strings.ToLower(q))
	if !fresh {
		e.cacheMu.RLock()
		entry, ok := e.searchCache[cacheKey]
		e.cacheMu.RUnlock()
		if ok && time.Since(entry.at) < 10*time.Minute {
			cached := entry.resp
			cached.Cached = true
			cached.DurationMs = time.Since(start).Milliseconds()
			return cached, nil
		}
	}

	var targets []string
	if source == "all" {
		if mode == "adult" {
			targets = []string{"javdb", "sukebei", "btdig", "5cili"}
		} else {
			targets = []string{"prowlarr", "5cili", "btdig", "apibay", "solid", "nyaa", "cilixiong"}
		}
	} else {
		targets = []string{source}
	}

	// A localized query and its catalog title are matched independently.
	pool := "prowlarr"
	if strings.HasPrefix(source, "prowlarr:") {
		pool = source
	}
	const alternate = "catalog-alias"
	if source == alternate {
		return resp, fmt.Errorf("未知搜索源")
	}
	if mode == "normal" && containsCJK(q) && e.searchTitle != nil && (source == "all" || source == pool) {
		targets = append(targets, alternate)
	}
	type srcOut struct {
		query string
		id    string
		rows  []MagnetResult
		err   error
	}

	outCh := make(chan srcOut, len(targets))
	var wg sync.WaitGroup
	for _, srcID := range targets {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			timeout := 14 * time.Second
			if source == "all" && mode == "normal" && id != pool && id != alternate {
				timeout = 5 * time.Second
			}
			sCtx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			query, target := q, id
			if id == alternate {
				lookup, done := context.WithTimeout(sCtx, 3*time.Second)
				title, suffix := q, ""
				if parts := reTitleSuffix.FindStringSubmatch(q); parts != nil {
					title, suffix = parts[1], " "+parts[2]
				}
				query = strings.TrimSpace(e.searchTitle(lookup, title))
				done()
				if query == "" || strings.EqualFold(query, title) {
					return
				}
				query += suffix
				id, target = "Prowlarr · "+query, pool
			}
			rows, err := e.searchSingleSource(sCtx, target, query, query != q)
			outCh <- srcOut{id: id, query: query, rows: rows, err: err}
		}(srcID)
	}
	wg.Wait()
	close(outCh)

	var allRaw []MagnetResult
	for o := range outCh {
		if o.err != nil {
			resp.Sources[o.id] = SourceMeta{
				OK:    false,
				Error: o.err.Error(),
			}
			continue
		}
		filtered := filterAndScoreResults(o.rows, o.query, mode == "adult")
		resp.Sources[o.id] = SourceMeta{
			OK:       true,
			RawCount: len(o.rows),
			Count:    len(filtered),
		}
		allRaw = append(allRaw, filtered...)
	}

	resp.Results = dedupeAndSortMagnets(allRaw)
	if mode == "adult" && len(resp.Results) > 0 {
		tCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
		e.TranslateMagnetResults(tCtx, resp.Results)
		cancel()
	}
	resp.Total = len(resp.Results)
	resp.DurationMs = time.Since(start).Milliseconds()

	if resp.Total > 0 {
		e.cacheMu.Lock()
		if len(e.searchCache) > 200 {
			e.searchCache = make(map[string]cachedSearch)
		}
		e.searchCache[cacheKey] = cachedSearch{at: time.Now(), resp: resp}
		e.cacheMu.Unlock()
	}

	return resp, nil
}

func (e *Engine) searchSingleSource(ctx context.Context, srcID, q string, alias bool) ([]MagnetResult, error) {
	indexerID := 0
	if id, ok := strings.CutPrefix(srcID, "prowlarr:"); ok {
		parsed, err := strconv.Atoi(id)
		if err != nil || parsed <= 0 {
			return nil, fmt.Errorf("无效的索引器")
		}
		indexerID, srcID = parsed, "prowlarr"
	}
	switch srcID {
	case "prowlarr":
		if e.prowlarrFn == nil {
			return nil, fmt.Errorf("Prowlarr 未启用")
		}
		items, err := e.prowlarrFn(ctx, q, indexerID, alias)
		if err != nil {
			return nil, err
		}
		var out []MagnetResult
		for _, it := range items {
			mag := strings.TrimSpace(it.MagnetURL)
			dl := strings.TrimSpace(it.DownloadURL)
			if mag == "" && it.InfoHash != "" {
				mag = buildMagnetURI(it.InfoHash, it.Title)
			}
			if mag == "" && strings.HasPrefix(strings.ToLower(dl), "magnet:?") {
				mag = dl
			}
			if mag == "" && dl == "" {
				continue
			}
			hash := strings.ToLower(it.InfoHash)
			if hash == "" && mag != "" {
				hash = extractInfoHash(mag)
			}
			added := ""
			if len(it.PublishDate) >= 10 {
				added = it.PublishDate[:10]
			}
			count := 0
			if it.Seeders != nil {
				count = *it.Seeders
			}
			out = append(out, MagnetResult{
				Name:        it.Title,
				Magnet:      mag,
				DownloadURL: dl,
				InfoHash:    hash,
				SizeBytes:   it.Size,
				Seeders:     count,
				SeedsKnown:  it.Seeders != nil && count >= 0,
				Leechers:    it.Leechers,
				Source:      "prowlarr",
				SourceLabel: "Prowlarr · " + it.Indexer,
				Added:       added,
			})
		}
		return out, nil

	case "5cili":
		return e.search5Cili(ctx, q)
	case "btdig":
		return e.searchBtdig(ctx, q)
	case "apibay":
		return e.searchApibay(ctx, q)
	case "solid":
		return e.searchSolid(ctx, q)
	case "nyaa":
		return e.searchNyaaFamily(ctx, q, "https://nyaa.si", "nyaa", "Nyaa")
	case "sukebei":
		return e.searchNyaaFamily(ctx, q, "https://sukebei.nyaa.si", "sukebei", "Sukebei")
	case "cilixiong":
		return e.searchCilixiong(ctx, q)
	case "javdb":
		return e.searchJavDB(ctx, q)
	default:
		return nil, fmt.Errorf("未知搜索源: %s", srcID)
	}
}

func (e *Engine) search5Cili(ctx context.Context, q string) ([]MagnetResult, error) {
	hosts := []string{"https://j.5cili.click", "https://cili.im", "https://0cili.com"}
	var lastErr error
	for _, base := range hosts {
		txt, err := e.fetchText(ctx, base+"/search?q="+url.QueryEscape(q), map[string]string{"Referer": base + "/"})
		if err != nil {
			lastErr = err
			continue
		}
		type hit struct {
			path  string
			name  string
			size  int64
			added string
		}
		var hits []hit
		for _, tr := range reCiliRow.FindAllStringSubmatch(txt, 25) {
			rowHTML := tr[1]
			lm := reCiliLink.FindStringSubmatch(rowHTML)
			if len(lm) < 3 {
				continue
			}
			name := stripHTML(lm[2])
			if name == "" {
				continue
			}
			sz := parseHumanSize(rowHTML)
			added := ""
			if dm := reCiliDate.FindStringSubmatch(rowHTML); len(dm) >= 2 {
				added = dm[1]
			}
			hits = append(hits, hit{path: lm[1], name: name, size: sz, added: added})
			if len(hits) >= 8 {
				break
			}
		}
		if len(hits) == 0 {
			continue
		}

		var (
			mu  sync.Mutex
			wg  sync.WaitGroup
			out []MagnetResult
		)
		for _, h := range hits {
			wg.Add(1)
			go func(item hit) {
				defer wg.Done()
				dCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
				defer cancel()
				dHTML, err := e.fetchText(dCtx, base+item.path, map[string]string{"Referer": base + "/"})
				if err != nil {
					return
				}
				mm := reMagnetHref.FindStringSubmatch(dHTML)
				if len(mm) < 2 {
					return
				}
				mag := html.UnescapeString(mm[1])
				hash := extractInfoHash(mag)
				mu.Lock()
				out = append(out, MagnetResult{
					Name:        item.name,
					Magnet:      mag,
					InfoHash:    hash,
					SizeBytes:   item.size,
					Source:      "5cili",
					SourceLabel: "无极磁链",
					Added:       item.added,
				})
				mu.Unlock()
			}(h)
		}
		wg.Wait()
		if len(out) > 0 {
			return out, nil
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, nil
}

func (e *Engine) searchBtdig(ctx context.Context, q string) ([]MagnetResult, error) {
	txt, err := e.fetchText(ctx, "https://btdig.com/search?q="+url.QueryEscape(q), nil)
	if err != nil {
		return nil, err
	}
	chunks := strings.Split(txt, "one_result")
	var out []MagnetResult
	for i := 1; i < len(chunks) && len(out) < 20; i++ {
		c := chunks[i]
		mm := reMagnetHref.FindStringSubmatch(c)
		if len(mm) < 2 {
			continue
		}
		mag := html.UnescapeString(mm[1])
		name := ""
		if nm := reBtdigName.FindStringSubmatch(c); len(nm) >= 2 {
			name = stripHTML(nm[1])
		}
		if name == "" {
			name = extractInfoHash(mag)
		}
		var sz int64
		if sm := reBtdigSize.FindStringSubmatch(c); len(sm) >= 2 {
			sz = parseHumanSize(stripHTML(sm[1]))
		}
		added := ""
		if am := reBtdigAge.FindStringSubmatch(c); len(am) >= 2 {
			added = stripHTML(am[1])
		}
		out = append(out, MagnetResult{
			Name:        name,
			Magnet:      mag,
			InfoHash:    extractInfoHash(mag),
			SizeBytes:   sz,
			Source:      "btdig",
			SourceLabel: "BTDigg",
			Added:       added,
		})
	}
	return out, nil
}

func (e *Engine) searchApibay(ctx context.Context, q string) ([]MagnetResult, error) {
	txt, err := e.fetchText(ctx, "https://apibay.org/q.php?q="+url.QueryEscape(q), nil)
	if err != nil {
		return nil, err
	}
	var items []struct {
		Name     string      `json:"name"`
		InfoHash string      `json:"info_hash"`
		Size     json.Number `json:"size"`
		Seeders  json.Number `json:"seeders"`
		Leechers json.Number `json:"leechers"`
		Added    json.Number `json:"added"`
	}
	if err := json.Unmarshal([]byte(txt), &items); err != nil {
		return nil, err
	}
	var out []MagnetResult
	for _, it := range items {
		name := strings.TrimSpace(it.Name)
		hash := strings.ToLower(strings.TrimSpace(it.InfoHash))
		if name == "" || name == "No results returned" || strings.Trim(hash, "0") == "" {
			continue
		}
		sz, _ := it.Size.Int64()
		seeds, _ := it.Seeders.Int64()
		leech, _ := it.Leechers.Int64()
		addedUnix, _ := it.Added.Int64()
		added := ""
		if addedUnix > 0 {
			added = time.Unix(addedUnix, 0).Format("2006-01-02")
		}
		out = append(out, MagnetResult{
			Name:        name,
			Magnet:      buildMagnetURI(hash, name),
			InfoHash:    hash,
			SizeBytes:   sz,
			Seeders:     int(seeds),
			SeedsKnown:  it.Seeders != "",
			Leechers:    int(leech),
			Source:      "apibay",
			SourceLabel: "PirateBay",
			Added:       added,
		})
		if len(out) >= 25 {
			break
		}
	}
	return out, nil
}

func (e *Engine) searchSolid(ctx context.Context, q string) ([]MagnetResult, error) {
	u := "https://solidtorrents.to/api/v1/search?q=" + url.QueryEscape(q) + "&category=all&sort=seeders"
	txt, err := e.fetchText(ctx, u, nil)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Results []struct {
			Title    string `json:"title"`
			Infohash string `json:"infohash"`
			Size     int64  `json:"size"`
			Magnet   string `json:"magnet"`
			Swarm    struct {
				Seeders  int `json:"seeders"`
				Leechers int `json:"leechers"`
			} `json:"swarm"`
			Imported string `json:"imported"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(txt), &doc); err != nil {
		return nil, err
	}
	var out []MagnetResult
	for _, r := range doc.Results {
		name := strings.TrimSpace(r.Title)
		hash := strings.ToLower(strings.TrimSpace(r.Infohash))
		mag := strings.TrimSpace(r.Magnet)
		if mag == "" && hash != "" {
			mag = buildMagnetURI(hash, name)
		}
		if name == "" || mag == "" {
			continue
		}
		added := ""
		if len(r.Imported) >= 10 {
			added = r.Imported[:10]
		}
		out = append(out, MagnetResult{
			Name:        name,
			Magnet:      mag,
			InfoHash:    hash,
			SizeBytes:   r.Size,
			Seeders:     r.Swarm.Seeders,
			SeedsKnown:  true,
			Leechers:    r.Swarm.Leechers,
			Source:      "solid",
			SourceLabel: "SolidTorrents",
			Added:       added,
		})
		if len(out) >= 25 {
			break
		}
	}
	return out, nil
}

func (e *Engine) searchNyaaFamily(ctx context.Context, q, base, srcID, label string) ([]MagnetResult, error) {
	txt, err := e.fetchText(ctx, fmt.Sprintf("%s/?f=0&c=0_0&q=%s", base, url.QueryEscape(q)), nil)
	if err != nil {
		return nil, err
	}
	var out []MagnetResult
	for _, m := range reNyaaRow.FindAllStringSubmatch(txt, 25) {
		if len(m) < 8 {
			continue
		}
		name := html.UnescapeString(strings.TrimSpace(m[2]))
		mag := html.UnescapeString(strings.TrimSpace(m[3]))
		sz := parseHumanSize(stripHTML(m[4]))
		ts, _ := strconv.ParseInt(m[5], 10, 64)
		seeds, _ := strconv.Atoi(m[6])
		leech, _ := strconv.Atoi(m[7])
		added := ""
		if ts > 0 {
			added = time.Unix(ts, 0).Format("2006-01-02")
		}
		out = append(out, MagnetResult{
			Name:        name,
			Magnet:      mag,
			InfoHash:    extractInfoHash(mag),
			SizeBytes:   sz,
			Seeders:     seeds,
			SeedsKnown:  true,
			Leechers:    leech,
			Source:      srcID,
			SourceLabel: label,
			Added:       added,
		})
	}
	return out, nil
}

func (e *Engine) searchCilixiong(ctx context.Context, q string) ([]MagnetResult, error) {
	hosts := []string{"https://www.cilixiong.uk", "https://cilixiong.org"}
	noRedirClient := &http.Client{
		Timeout: 8 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	for _, base := range hosts {
		form := url.Values{
			"classid":  {"1,2"},
			"show":     {"title"},
			"tempid":   {"1"},
			"keyboard": {q},
			"Submit":   {"立即搜索"},
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/e/search/index.php", strings.NewReader(form.Encode()))
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", browserUA)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Referer", base+"/search/")
		resp, err := noRedirClient.Do(req)
		if err != nil {
			continue
		}
		var cookies []string
		for _, c := range resp.Cookies() {
			cookies = append(cookies, c.Name+"="+c.Value)
		}
		loc := resp.Header.Get("Location")
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
		resp.Body.Close()

		searchHTML := string(bodyBytes)
		if resp.StatusCode >= 300 && resp.StatusCode < 400 && loc != "" {
			u, err := url.Parse(base + "/e/search/index.php")
			if err == nil {
				if nextURL, err2 := u.Parse(loc); err2 == nil {
					searchHTML, _ = e.fetchText(ctx, nextURL.String(), map[string]string{
						"Cookie":  strings.Join(cookies, "; "),
						"Referer": base + "/e/search/index.php",
					})
				}
			}
		}

		var paths []struct{ path, title string }
		seenP := make(map[string]bool)
		for _, hm := range reCilixiongHit.FindAllStringSubmatch(searchHTML, 12) {
			p := hm[1]
			t := stripHTML(hm[2])
			if seenP[p] || t == "" {
				continue
			}
			seenP[p] = true
			paths = append(paths, struct{ path, title string }{p, t})
			if len(paths) >= 4 {
				break
			}
		}
		if len(paths) == 0 {
			continue
		}

		var out []MagnetResult
		for _, hit := range paths {
			dHTML, err := e.fetchText(ctx, base+hit.path, nil)
			if err != nil {
				continue
			}
			for _, mm := range reMagnetHref.FindAllStringSubmatch(dHTML, 15) {
				mag := html.UnescapeString(mm[1])
				hash := extractInfoHash(mag)
				if hash == "" {
					continue
				}
				name := hit.title
				if u, err := url.Parse(mag); err == nil {
					if dn := u.Query().Get("dn"); dn != "" {
						name = dn
					}
				}
				out = append(out, MagnetResult{
					Name:        name,
					Magnet:      mag,
					InfoHash:    hash,
					SizeBytes:   parseHumanSize(name),
					Source:      "cilixiong",
					SourceLabel: "磁力熊",
				})
			}
		}
		if len(out) > 0 {
			return out, nil
		}
	}
	return nil, nil
}

func (e *Engine) searchJavDB(ctx context.Context, q string) ([]MagnetResult, error) {
	headers := map[string]string{
		"Cookie":  "over18=1; locale=zh",
		"Referer": "https://javdb.com/",
	}
	searchHTML, err := e.fetchText(ctx, "https://javdb.com/search?q="+url.QueryEscape(q)+"&f=all", headers)
	if err != nil {
		return nil, err
	}

	type vHit struct {
		path  string
		code  string
		title string
	}
	var hits []vHit
	qNorm := normalizeAlphaNum(q)
	for _, bm := range reJavdbListBox.FindAllStringSubmatch(searchHTML, 12) {
		path := bm[1]
		inner := bm[2]
		cm := reJavdbCode.FindStringSubmatch(inner)
		if len(cm) < 3 {
			continue
		}
		code := strings.TrimSpace(stripHTML(cm[1]))
		ttl := strings.TrimSpace(stripHTML(cm[2]))
		// Prioritize exact code match if user searched a code
		if qNorm != "" && normalizeAlphaNum(code) == qNorm {
			hits = append([]vHit{{path: path, code: code, title: ttl}}, hits...)
		} else {
			hits = append(hits, vHit{path: path, code: code, title: ttl})
		}
	}
	if len(hits) == 0 {
		return nil, nil
	}
	if len(hits) > 3 {
		hits = hits[:3]
	}

	var (
		mu  sync.Mutex
		wg  sync.WaitGroup
		out []MagnetResult
	)
	for _, h := range hits {
		wg.Add(1)
		go func(v vHit) {
			defer wg.Done()
			dCtx, cancel := context.WithTimeout(ctx, 7*time.Second)
			defer cancel()
			dHTML, err := e.fetchText(dCtx, "https://javdb.com"+v.path, headers)
			if err != nil {
				return
			}
			// Extract magnets inside magnets-content
			idx := strings.Index(dHTML, "magnets-content")
			section := dHTML
			if idx >= 0 {
				section = dHTML[idx:]
			}
			blocks := strings.Split(section, `data-type="magnet"`)
			for i := 1; i < len(blocks) && i <= 15; i++ {
				blk := blocks[i]
				if end := strings.Index(blk, `data-type="`); end > 0 {
					blk = blk[:end]
				}
				mm := reMagnetHref.FindStringSubmatch(blk)
				if len(mm) < 2 {
					continue
				}
				mag := html.UnescapeString(mm[1])
				name := v.code
				if nm := reJavdbMagName.FindStringSubmatch(blk); len(nm) >= 2 {
					rawN := stripHTML(nm[1])
					if rawN != "" {
						name = fmt.Sprintf("[%s] %s - %s", v.code, rawN, v.title)
					}
				}
				hasSub := strings.Contains(blk, "字幕") || reChineseSub.MatchString(name)
				isHD := strings.Contains(blk, "高清")
				if hasSub && !strings.Contains(name, "中字") {
					name = "[中字] " + name
				}
				if isHD && !re1080p.MatchString(name) && !re4K.MatchString(name) {
					name = name + " [1080p]"
				}
				var sz int64
				if sm := reJavdbMagMeta.FindStringSubmatch(blk); len(sm) >= 2 {
					sz = parseHumanSize(stripHTML(sm[1]))
				}
				added := ""
				if tm := reJavdbMagTime.FindStringSubmatch(blk); len(tm) >= 2 {
					added = stripHTML(tm[1])
				}
				mu.Lock()
				out = append(out, MagnetResult{
					Name:        name,
					Magnet:      mag,
					InfoHash:    extractInfoHash(mag),
					SizeBytes:   sz,
					Source:      "javdb",
					SourceLabel: "JavDB",
					Added:       added,
					HasSub:      hasSub,
				})
				mu.Unlock()
			}
		}(h)
	}
	wg.Wait()
	return out, nil
}

// --- Relevance & Quality Ranking (ported & upgraded from ent_mag.js + ent_app.js) ---

func normalizeAlphaNum(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func containsCJK(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) || (r >= 0x3040 && r <= 0x30ff) {
			return true
		}
	}
	return false
}

func normalizeJavCode(s string) string {
	m := reJavCode.FindStringSubmatch(s)
	if len(m) >= 3 {
		return strings.ToUpper(m[1]) + "-" + m[2]
	}
	return ""
}

func isRelevant(name, query string, isAdult bool) (bool, int) {
	n := strings.TrimSpace(name)
	q := strings.TrimSpace(query)
	if n == "" || q == "" {
		return false, 0
	}

	// 1. Check JAV code exact match (e.g. SNOS-525 == snos00525 / SNOS525)
	qCode := normalizeJavCode(q)
	if isAdult && qCode != "" {
		for _, m := range reJavCode.FindAllStringSubmatch(n, 5) {
			nCode := strings.ToUpper(m[1]) + "-" + m[2]
			if nCode == qCode {
				return true, 100
			}
		}
		// If user explicitly queried a JAV code in adult mode, reject non-matching codes
		if len(strings.Fields(q)) == 1 {
			return false, 0
		}
	}

	nComp := normalizeAlphaNum(n)
	qComp := normalizeAlphaNum(q)
	if qComp == "" {
		return false, 0
	}

	// Check year mismatch if query includes a year like "沙丘 2024"
	qYears := reYear.FindAllString(q, -1)
	yearBonus := 0
	if len(qYears) > 0 {
		wantY := qYears[len(qYears)-1]
		nYears := reYear.FindAllString(n, -1)
		if len(nYears) > 0 {
			matchedY := false
			for _, ny := range nYears {
				if ny == wantY {
					matchedY = true
					yearBonus = 15
					break
				}
			}
			if !matchedY {
				return false, 0
			}
		}
	}

	if !isAdult {
		// A sequel number must be a separate number, not the start of a year or resolution.
		for _, word := range strings.Fields(q) {
			if len(word) == 1 && word[0] >= '0' && word[0] <= '9' {
				numbers := strings.FieldsFunc(n, func(r rune) bool { return !unicode.IsDigit(r) })
				if !slices.Contains(numbers, word) {
					return false, 0
				}
			}
		}
	}
	if strings.Contains(nComp, qComp) {
		return true, 100 + yearBonus
	}

	if containsCJK(q) {
		// Split CJK tokens by whitespace
		parts := strings.Fields(q)
		hit := 0
		for _, p := range parts {
			if reYear.MatchString(p) {
				continue
			}
			pc := normalizeAlphaNum(p)
			if pc != "" && strings.Contains(nComp, pc) {
				hit++
			}
		}
		if hit > 0 && hit >= len(parts)-len(qYears) {
			return true, 90 + yearBonus
		}
		return false, 0
	}

	// Latin tokens
	tokens := strings.FieldsFunc(strings.ToLower(q), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	var reqTokens []string
	for _, t := range tokens {
		if len(t) <= 1 || noiseTokens[t] || reYear.MatchString(t) {
			continue
		}
		reqTokens = append(reqTokens, t)
	}
	if len(reqTokens) == 0 {
		return strings.Contains(nComp, qComp), 75
	}
	nLow := strings.ToLower(n)
	matched := 0
	for _, t := range reqTokens {
		if strings.Contains(nLow, t) || strings.Contains(nComp, t) {
			matched++
		}
	}
	if matched == len(reqTokens) {
		return true, 88 + yearBonus
	}
	if len(reqTokens) >= 3 && float64(matched)/float64(len(reqTokens)) >= 0.75 {
		return true, 65 + yearBonus
	}
	return false, 0
}

func annotateAndScore(r MagnetResult, relScore int, isAdult bool) MagnetResult {
	name := r.Name
	resScore := 40
	switch {
	case re4K.MatchString(name):
		r.Resolution = "4K"
		resScore = 400
	case re1080p.MatchString(name):
		r.Resolution = "1080p"
		resScore = 320
	case re720p.MatchString(name):
		r.Resolution = "720p"
		resScore = 200
	case re480p.MatchString(name):
		r.Resolution = "480p"
		resScore = 100
	}

	tagScore := 0
	switch {
	case reRemux.MatchString(name):
		r.CodecTag = "REMUX"
		tagScore = 55
	case reBluray.MatchString(name):
		r.CodecTag = "BluRay"
		tagScore = 42
	case reWebDL.MatchString(name):
		r.CodecTag = "WEB-DL"
		tagScore = 32
	case reHDTV.MatchString(name):
		r.CodecTag = "HDTV"
		tagScore = 18
	}
	if reCam.MatchString(name) {
		r.CodecTag = "CAM"
		resScore = 20
		tagScore = -120
	}

	if !r.HasSub && reChineseSub.MatchString(name) {
		r.HasSub = true
	}
	subBonus := 0
	if r.HasSub {
		if isAdult {
			subBonus = 180 // Huge preference for Chinese subtitles in JAV mode
		} else {
			subBonus = 45
		}
	}

	avail := 0
	if r.Seeders > 0 {
		avail = int(math.Min(120, math.Round(math.Log10(float64(r.Seeders)+1)*45)))
	} else {
		// These are only quality hints within the same availability group.
		switch {
		case r.SizeBytes >= 6*1024*1024*1024 && r.SizeBytes <= 35*1024*1024*1024:
			avail += 24
		case r.SizeBytes >= 1500*1024*1024:
			avail += 16
		case r.SizeBytes > 0 && r.SizeBytes < 40*1024*1024:
			avail -= 80 // tiny spam archive
		}
		if strings.HasPrefix(r.Added, "2026") || strings.HasPrefix(r.Added, "2025") {
			avail += 15
		}
	}

	r.Score = relScore*1000 + (resScore+tagScore+subBonus)*10 + avail
	if !isAdult && r.Seeders > 0 {
		r.Score += avail * 20
	}
	return r
}

func filterAndScoreResults(rows []MagnetResult, query string, isAdult bool) []MagnetResult {
	var out []MagnetResult
	for _, r := range rows {
		if r.Magnet == "" && r.DownloadURL == "" {
			continue
		}
		ok, rel := isRelevant(r.Name, query, isAdult)
		if !ok {
			continue
		}
		out = append(out, annotateAndScore(r, rel, isAdult))
	}
	return out
}

func availability(r MagnetResult) int {
	if r.Seeders > 0 {
		return 2
	}
	if !r.SeedsKnown {
		return 1
	}
	return 0
}

func dedupeAndSortMagnets(rows []MagnetResult) []MagnetResult {
	byKey := make(map[string]MagnetResult, len(rows))
	for _, r := range rows {
		key := canonicalHash(r.InfoHash)
		if key == "" && r.Magnet != "" {
			key = extractInfoHash(r.Magnet)
		}
		r.InfoHash = key
		if key == "" {
			key = strings.ToLower(r.Name) + ":" + strconv.FormatInt(r.SizeBytes, 10)
		}
		if prev, exists := byKey[key]; exists {
			// The same swarm may appear on several sites. Never add their counts.
			if prev.Seeders > r.Seeders || (prev.Seeders == r.Seeders && prev.Score > r.Score) {
				prev, r = r, prev
			}
			r.SeedsKnown = r.SeedsKnown || prev.SeedsKnown
			r.HasSub = r.HasSub || prev.HasSub
			if r.Magnet == "" || strings.Count(prev.Magnet, "&tr=") > strings.Count(r.Magnet, "&tr=") {
				r.Magnet = prev.Magnet
			}
		}
		byKey[key] = r
	}

	out := make([]MagnetResult, 0, len(byKey))
	for _, r := range byKey {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if a, b := availability(out[i]), availability(out[j]); a != b {
			return a > b
		}
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		if out[i].Seeders != out[j].Seeders {
			return out[i].Seeders > out[j].Seeders
		}
		if out[i].SizeBytes != out[j].SizeBytes {
			return out[i].SizeBytes > out[j].SizeBytes
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > 60 {
		out = out[:60]
	}
	return out
}
