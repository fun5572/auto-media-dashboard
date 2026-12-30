package magnet

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const pinSalt = "amd-adult-gate-v1:"

type DownloadAdder func(ctx context.Context, client, targetURL, savePath, category string) error

type cachedSearch struct {
	at   time.Time
	resp MagnetSearchResponse
}

type persistedState struct {
	AdultPinHash     string                `json:"adultPinHash,omitempty"`
	IntervalHours    int                   `json:"intervalHours"`
	LastNormalSync   string                `json:"lastNormalSync,omitempty"`
	LastAdultSync    string                `json:"lastAdultSync,omitempty"`
	NormalSections   map[string][]FeedItem `json:"normalSections"`
	AdultSections    map[string][]FeedItem `json:"adultSections"`
	Subscriptions    []SubscriptionRule    `json:"subscriptions"`
	History          []AutoGrabRecord      `json:"history"`
	GrabbedKeys      map[string]int64      `json:"grabbedKeys"`
	ZhTitles         map[string]string     `json:"zhTitles,omitempty"`
	LikedItems       map[string]LikedItem  `json:"likedItems,omitempty"`
}

type Engine struct {
	dataDir     string
	stateFile   string
	httpClient  *http.Client
	prowlarrFn  ProwlarrFunc
	searchTitle func(context.Context, string) string
	dlAdder     DownloadAdder

	mu            sync.RWMutex
	st            persistedState
	updatingNorm  bool
	updatingAdult bool
	lastNormErr   string
	lastAdultErr  string

	sessMu   sync.RWMutex
	sessions map[string]time.Time

	cacheMu     sync.RWMutex
	searchCache map[string]cachedSearch
}

func NewEngine(dataDir string, prowlarrFn ProwlarrFunc, dlAdder DownloadAdder, searchTitle func(context.Context, string) string) *Engine {
	if strings.TrimSpace(dataDir) == "" {
		dataDir = "./data"
	}
	_ = os.MkdirAll(dataDir, 0o755)

	e := &Engine{
		dataDir:   dataDir,
		stateFile: filepath.Join(dataDir, "magnet_state.json"),
		httpClient: &http.Client{
			Timeout: 12 * time.Second,
			Transport: &http.Transport{
				MaxIdleConns:        30,
				MaxIdleConnsPerHost: 8,
				IdleConnTimeout:     60 * time.Second,
			},
		},
		prowlarrFn:  prowlarrFn,
		searchTitle: searchTitle,
		dlAdder:     dlAdder,
		sessions:    make(map[string]time.Time),
		searchCache: make(map[string]cachedSearch),
	}
	e.loadState()
	return e
}

func hashPin(pin string) string {
	sum := sha256.Sum256([]byte(pinSalt + strings.TrimSpace(pin)))
	return hex.EncodeToString(sum[:])
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (e *Engine) loadState() {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.st = persistedState{
		IntervalHours:  6,
		NormalSections: make(map[string][]FeedItem),
		AdultSections:  make(map[string][]FeedItem),
		GrabbedKeys:    make(map[string]int64),
	}

	if raw, err := os.ReadFile(e.stateFile); err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &e.st)
	}
	if e.st.IntervalHours < 1 || e.st.IntervalHours > 72 {
		e.st.IntervalHours = 6
	}
	if e.st.NormalSections == nil {
		e.st.NormalSections = make(map[string][]FeedItem)
	}
	if e.st.AdultSections == nil {
		e.st.AdultSections = make(map[string][]FeedItem)
	}
	if e.st.GrabbedKeys == nil {
		e.st.GrabbedKeys = make(map[string]int64)
	}
	if e.st.ZhTitles == nil {
		e.st.ZhTitles = make(map[string]string)
	}
	if e.st.LikedItems == nil {
		e.st.LikedItems = make(map[string]LikedItem)
	}

	// Allow env var override/initialization for ADULT_MODE_PIN
	if envPin := strings.TrimSpace(os.Getenv("ADULT_MODE_PIN")); envPin != "" && e.st.AdultPinHash == "" {
		e.st.AdultPinHash = hashPin(envPin)
	}
}

func (e *Engine) saveStateLocked() error {
	tmp := e.stateFile + ".tmp"
	raw, err := json.MarshalIndent(e.st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, e.stateFile)
}

// --- Adult Mode Gate & Session Auth ---

func (e *Engine) AdultStatus(token string) map[string]interface{} {
	e.mu.RLock()
	pinConfigured := e.st.AdultPinHash != ""
	e.mu.RUnlock()
	return map[string]interface{}{
		"pinConfigured": pinConfigured,
		"unlocked":      e.VerifyAdultToken(token),
	}
}

func (e *Engine) VerifyAdultToken(token string) bool {
	token = strings.TrimSpace(token)
	if token == "" {
		return false
	}
	e.sessMu.RLock()
	exp, ok := e.sessions[token]
	e.sessMu.RUnlock()
	if !ok {
		return false
	}
	if time.Now().After(exp) {
		e.sessMu.Lock()
		delete(e.sessions, token)
		e.sessMu.Unlock()
		return false
	}
	return true
}

func (e *Engine) issueAdultSession() string {
	tok := randHex(24)
	e.sessMu.Lock()
	// Prune expired
	now := time.Now()
	for k, exp := range e.sessions {
		if now.After(exp) {
			delete(e.sessions, k)
		}
	}
	e.sessions[tok] = now.Add(12 * time.Hour)
	e.sessMu.Unlock()
	return tok
}

func (e *Engine) SetupAdultPin(pin string) (string, error) {
	pin = strings.TrimSpace(pin)
	if len(pin) < 4 || len(pin) > 32 {
		return "", fmt.Errorf("访问密码长度需为 4~32 位")
	}
	e.mu.Lock()
	if e.st.AdultPinHash != "" {
		e.mu.Unlock()
		return "", fmt.Errorf("成人模式密码已设置，请直接输入密码解锁")
	}
	e.st.AdultPinHash = hashPin(pin)
	_ = e.saveStateLocked()
	e.mu.Unlock()
	return e.issueAdultSession(), nil
}

func (e *Engine) UnlockAdult(pin string) (string, error) {
	e.mu.RLock()
	want := e.st.AdultPinHash
	e.mu.RUnlock()
	if want == "" {
		return "", fmt.Errorf("尚未初始化成人模式密码")
	}
	got := hashPin(pin)
	if subtle.ConstantTimeCompare([]byte(want), []byte(got)) != 1 {
		return "", fmt.Errorf("访问密码错误")
	}
	return e.issueAdultSession(), nil
}

func (e *Engine) ChangeAdultPin(oldPin, newPin string) error {
	newPin = strings.TrimSpace(newPin)
	if len(newPin) < 4 || len(newPin) > 32 {
		return fmt.Errorf("新密码长度需为 4~32 位")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.st.AdultPinHash != "" {
		got := hashPin(oldPin)
		if subtle.ConstantTimeCompare([]byte(e.st.AdultPinHash), []byte(got)) != 1 {
			return fmt.Errorf("原密码错误")
		}
	}
	e.st.AdultPinHash = hashPin(newPin)
	return e.saveStateLocked()
}

func (e *Engine) LockAdult(token string) {
	token = strings.TrimSpace(token)
	if token == "" {
		return
	}
	e.sessMu.Lock()
	delete(e.sessions, token)
	e.sessMu.Unlock()
}

// --- One-Click Search & Auto Download + Upload ---

type QuickDownloadRequest struct {
	Query     string `json:"query"`
	Title     string `json:"title"`
	Mode      string `json:"mode"`      // normal | adult
	MediaType string `json:"mediaType"` // movie | tv | adult
	Magnet    string `json:"magnet"`    // optional direct magnet/url
	Client    string `json:"client"`    // qb | aria2
}

type QuickDownloadResponse struct {
	OK        bool         `json:"ok"`
	Client    string       `json:"client"`
	Category  string       `json:"category"`
	TargetDir string       `json:"targetDir"`
	Chosen    MagnetResult `json:"chosen"`
}

func (e *Engine) QuickDownload(ctx context.Context, req QuickDownloadRequest) (QuickDownloadResponse, error) {
	if e.dlAdder == nil {
		return QuickDownloadResponse{}, fmt.Errorf("下载器未初始化")
	}
	client := strings.TrimSpace(req.Client)
	if client != "aria2" {
		client = "qb"
	}
	mode := req.Mode
	if mode != "adult" {
		mode = "normal"
	}
	mediaType := req.MediaType
	if mode == "adult" {
		mediaType = "adult"
	} else if mediaType != "tv" {
		mediaType = "movie"
	}

	var chosen MagnetResult
	direct := strings.TrimSpace(req.Magnet)
	if direct != "" {
		chosen = MagnetResult{
			Name:   firstNonEmpty(req.Title, req.Query, "手动推送磁力任务"),
			Magnet: direct,
			Source: "direct",
		}
	} else {
		q := strings.TrimSpace(req.Query)
		if q == "" {
			q = strings.TrimSpace(req.Title)
		}
		if q == "" {
			return QuickDownloadResponse{}, fmt.Errorf("缺少搜种关键词或磁力链")
		}
		sr, err := e.Search(ctx, q, "all", mode, false)
		if err != nil {
			return QuickDownloadResponse{}, err
		}
		if len(sr.Results) == 0 {
			return QuickDownloadResponse{}, fmt.Errorf("未搜到与「%s」匹配的可用磁力源", q)
		}
		chosen = sr.Results[0]
		if mode == "normal" && chosen.Seeders <= 0 {
			return QuickDownloadResponse{}, fmt.Errorf("暂无来源报告有人做种，请在搜索结果中手动选择")
		}
	}

	dlURL := chosen.Magnet
	if dlURL == "" {
		dlURL = chosen.DownloadURL
	}
	if dlURL == "" {
		return QuickDownloadResponse{}, fmt.Errorf("优选结果缺少下载链接")
	}

	category := ""
	savePath := ""
	targetDir := "gdrive:Movies/"
	switch mediaType {
	case "adult":
		category = "adult"
		targetDir = "gdrive:Private/JAV/"
		if client == "aria2" {
			savePath = "/opt/aria2/downloads/adult"
		} else {
			savePath = "/opt/qbittorrent/downloads/adult"
		}
	case "tv":
		category = "manual-tv"
		targetDir = "gdrive:TV/"
		if client == "aria2" {
			savePath = "/opt/aria2/downloads/tv"
		}
	default:
		category = "manual-movie"
		targetDir = "gdrive:Movies/"
	}

	if err := e.dlAdder(ctx, client, dlURL, savePath, category); err != nil {
		return QuickDownloadResponse{}, err
	}

	// Mark hash as grabbed so auto-scheduler won't re-grab duplicate
	if h := firstNonEmpty(chosen.InfoHash, extractInfoHash(dlURL)); h != "" {
		e.mu.Lock()
		e.st.GrabbedKeys[strings.ToLower(h)] = time.Now().Unix()
		if code := normalizeJavCode(firstNonEmpty(req.Query, chosen.Name)); code != "" {
			e.st.GrabbedKeys["code:"+code] = time.Now().Unix()
		}
		_ = e.saveStateLocked()
		e.mu.Unlock()
	}

	return QuickDownloadResponse{
		OK:        true,
		Client:    client,
		Category:  category,
		TargetDir: targetDir,
		Chosen:    chosen,
	}, nil
}

// --- Scheduled Feed & Subscription Engine ---

func (e *Engine) StartScheduler(ctx context.Context) {
	// Warmup check shortly after boot
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(6 * time.Second):
			e.checkAndRunScheduledSync(ctx)
		}
	}()

	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			e.checkAndRunScheduledSync(ctx)
		}
	}
}

func (e *Engine) checkAndRunScheduledSync(ctx context.Context) {
	e.mu.RLock()
	interval := time.Duration(e.st.IntervalHours) * time.Hour
	lastNorm, _ := time.Parse(time.RFC3339, e.st.LastNormalSync)
	lastAdult, _ := time.Parse(time.RFC3339, e.st.LastAdultSync)
	normEmpty := len(e.st.NormalSections) == 0
	adultEnabled := e.st.AdultPinHash != ""
	adultEmpty := len(e.st.AdultSections) == 0
	adultUntranslated := false
	for _, list := range e.st.AdultSections {
		for _, it := range list {
			if ContainsJapaneseKana(it.Title) {
				adultUntranslated = true
				break
			}
		}
		if adultUntranslated {
			break
		}
	}
	e.mu.RUnlock()

	if normEmpty || lastNorm.IsZero() || time.Since(lastNorm) >= interval {
		if err := e.RefreshFeeds(ctx, "normal"); err != nil {
			log.Printf("[magnet-scheduler] normal feed sync error: %v", err)
		}
	}
	if adultEnabled && (adultEmpty || adultUntranslated || lastAdult.IsZero() || time.Since(lastAdult) >= interval) {
		if err := e.RefreshFeeds(ctx, "adult"); err != nil {
			log.Printf("[magnet-scheduler] adult feed sync error: %v", err)
		}
	}
}

func (e *Engine) SetScheduleInterval(hours int) error {
	if hours < 1 || hours > 72 {
		return fmt.Errorf("更新周期需在 1 ~ 72 小时之间")
	}
	e.mu.Lock()
	e.st.IntervalHours = hours
	err := e.saveStateLocked()
	e.mu.Unlock()
	return err
}

func (e *Engine) GetFeeds(mode string) FeedsPayload {
	if mode != "adult" {
		mode = "normal"
	}
	e.mu.RLock()
	defer e.mu.RUnlock()

	interval := e.st.IntervalHours
	var lastSync string
	var updating bool
	var lastErr string
	sections := make(map[string][]FeedItem)

	if mode == "adult" {
		lastSync = e.st.LastAdultSync
		updating = e.updatingAdult
		lastErr = e.lastAdultErr
		for k, v := range e.st.AdultSections {
			cp := make([]FeedItem, len(v))
			copy(cp, v)
			sections[k] = cp
		}
	} else {
		lastSync = e.st.LastNormalSync
		updating = e.updatingNorm
		lastErr = e.lastNormErr
		for k, v := range e.st.NormalSections {
			cp := make([]FeedItem, len(v))
			copy(cp, v)
			sections[k] = cp
		}
	}

	nextSync := ""
	if t, err := time.Parse(time.RFC3339, lastSync); err == nil {
		nextSync = t.Add(time.Duration(interval) * time.Hour).Format(time.RFC3339)
	}

	var subs []SubscriptionRule
	for _, s := range e.st.Subscriptions {
		if s.Mode == mode {
			subs = append(subs, s)
		}
	}
	var hist []AutoGrabRecord
	for _, h := range e.st.History {
		if h.Mode == mode {
			hist = append(hist, h)
		}
	}

	// Collect 🩷 liked items for this mode & build preference profile
	likedSet := make(map[string]bool)
	likedCodeSet := make(map[string]bool)
	var likedEntries []LikedItem
	for _, lk := range e.st.LikedItems {
		if lk.Mode != mode {
			continue
		}
		likedEntries = append(likedEntries, lk)
		likedSet[lk.Item.ID] = true
		if c := normalizeJavCode(lk.Item.Code); c != "" {
			likedCodeSet[c] = true
		}
	}
	sort.Slice(likedEntries, func(i, j int) bool {
		return likedEntries[i].LikedAt > likedEntries[j].LikedAt
	})
	likedIDs := make([]string, 0, len(likedEntries))
	likedFeedItems := make([]FeedItem, 0, len(likedEntries))
	for _, lk := range likedEntries {
		it := lk.Item
		it.Liked = true
		likedIDs = append(likedIDs, it.ID)
		likedFeedItems = append(likedFeedItems, it)
	}

	prof := buildPrefProfile(likedEntries)

	// Mark liked flags, boost matching items within sections, and build "for_you" (🩷 猜你喜欢)
	var allCandidates []FeedItem
	seenCand := make(map[string]bool)
	for secKey, list := range sections {
		for i := range list {
			c := normalizeJavCode(list[i].Code)
			if likedSet[list[i].ID] || (c != "" && likedCodeSet[c]) {
				list[i].Liked = true
			}
			_, reason := scoreItemPref(list[i], prof)
			if reason != "" {
				list[i].RecommendReason = reason
			}
			dedupeKey := list[i].ID
			if c != "" {
				dedupeKey = "code:" + c
			}
			if !seenCand[dedupeKey] {
				seenCand[dedupeKey] = true
				allCandidates = append(allCandidates, list[i])
			}
		}
		// If user has 🩷 likes, gently prioritize preference-matched items inside each section
		if prof.totalLikes > 0 && secKey != "sukebei_latest" {
			sort.SliceStable(list, func(i, j int) bool {
				si, _ := scoreItemPref(list[i], prof)
				sj, _ := scoreItemPref(list[j], prof)
				return si > sj
			})
		}
		sections[secKey] = list
	}

	// Build "for_you" personalized recommendation section (unliked items sorted by 🩷 preference score -> rating)
	type scoredCand struct {
		item  FeedItem
		score int
	}
	var scored []scoredCand
	for _, it := range allCandidates {
		if it.Liked {
			continue
		}
		sc, reason := scoreItemPref(it, prof)
		if sc > 0 {
			it.RecommendReason = reason
		}
		// Tie-breaker: rating + followed actress bonus
		bonus := int(it.Rating * 5)
		if it.Category == "actress_feed" {
			bonus += 12
		}
		scored = append(scored, scoredCand{item: it, score: sc*100 + bonus})
	}
	sort.SliceStable(scored, func(i, j int) bool {
		return scored[i].score > scored[j].score
	})
	forYou := make([]FeedItem, 0, minInt(36, len(scored)))
	for i := 0; i < len(scored) && i < 36; i++ {
		forYou = append(forYou, scored[i].item)
	}
	sections["for_you"] = forYou

	return FeedsPayload{
		Mode:          mode,
		IntervalHours: interval,
		LastUpdatedAt: lastSync,
		NextUpdateAt:  nextSync,
		Updating:      updating,
		LastError:     lastErr,
		Sections:      sections,
		LikedIDs:      likedIDs,
		LikedItems:    likedFeedItems,
		Subscriptions: subs,
		History:       hist,
	}
}

// --- 🩷 Like & Preference Recommendation Engine ---

type prefProfile struct {
	totalLikes int
	prefixes   map[string]int
	keywords   map[string]int
}

func extractCodePrefix(code string) string {
	norm := normalizeJavCode(code)
	if idx := strings.Index(norm, "-"); idx > 0 {
		return norm[:idx]
	}
	return ""
}

var prefStopWords = map[string]bool{
	"电影": true, "剧集": true, "热门": true, "最新": true, "高清": true, "中字": true,
	"字幕": true, "周榜": true, "日榜": true, "作品": true, "合集": true, "完整": true,
	"新人": true, "出道": true, "限定": true, "特典": true, "独占": true, "配信": true,
}

func extractPrefKeywords(it FeedItem) []string {
	seen := make(map[string]bool)
	var out []string
	add := func(tok string) {
		tok = strings.TrimSpace(tok)
		if len([]rune(tok)) < 2 || prefStopWords[tok] || seen[tok] {
			return
		}
		seen[tok] = true
		out = append(out, tok)
	}
	for _, a := range it.Actresses {
		add(a)
	}
	// If badge is an actress name (from actress_feed)
	if it.Category == "actress_feed" && it.Badge != "" {
		add(it.Badge)
	}
	// Extract meaningful 2~6 char CJK/alphanumeric tokens from title & origTitle
	for _, src := range []string{it.Title, it.OrigTitle} {
		parts := strings.FieldsFunc(src, func(r rune) bool {
			return !(unicode.IsLetter(r) || unicode.IsDigit(r))
		})
		for _, p := range parts {
			rs := []rune(p)
			if len(rs) >= 2 && len(rs) <= 8 {
				add(p)
			} else if len(rs) > 8 && containsCJK(p) {
				// Sample 2-char CJK bigrams for Chinese title theme matching
				for i := 0; i+2 <= len(rs) && i < 16; i += 2 {
					add(string(rs[i : i+2]))
				}
			}
		}
	}
	if len(out) > 16 {
		out = out[:16]
	}
	return out
}

func buildPrefProfile(liked []LikedItem) prefProfile {
	p := prefProfile{
		totalLikes: len(liked),
		prefixes:   make(map[string]int),
		keywords:   make(map[string]int),
	}
	for _, lk := range liked {
		if lk.Prefix != "" {
			p.prefixes[lk.Prefix]++
		}
		for _, kw := range lk.Keywords {
			p.keywords[kw]++
		}
	}
	return p
}

func scoreItemPref(it FeedItem, prof prefProfile) (int, string) {
	if prof.totalLikes == 0 {
		return 0, ""
	}
	score := 0
	var reasons []string

	if pref := extractCodePrefix(it.Code); pref != "" {
		if cnt := prof.prefixes[pref]; cnt > 0 {
			pts := cnt * 35
			if pts > 70 {
				pts = 70
			}
			score += pts
			reasons = append(reasons, pref+" 系列")
		}
	}

	blob := it.Title + " " + it.OrigTitle + " " + it.Badge + " " + it.SubTitle
	kwHits := 0
	for kw, cnt := range prof.keywords {
		if len([]rune(kw)) >= 2 && strings.Contains(blob, kw) {
			score += minInt(cnt*18, 36)
			kwHits++
			if len(reasons) < 2 {
				reasons = append(reasons, kw)
			}
		}
	}

	if score == 0 {
		return 0, ""
	}
	if len(reasons) > 0 {
		return score, "🩷 偏好: " + strings.Join(reasons, " · ")
	}
	if kwHits > 0 {
		return score, "🩷 猜你喜欢"
	}
	return score, ""
}

func (e *Engine) ToggleLike(mode string, item FeedItem) (bool, []string, error) {
	if mode != "adult" {
		mode = "normal"
	}
	if strings.TrimSpace(item.ID) == "" {
		return false, nil, fmt.Errorf("缺少作品 ID")
	}
	key := mode + ":" + item.ID

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.st.LikedItems == nil {
		e.st.LikedItems = make(map[string]LikedItem)
	}
	liked := false
	if _, exists := e.st.LikedItems[key]; exists {
		delete(e.st.LikedItems, key)
		liked = false
	} else {
		item.Liked = true
		e.st.LikedItems[key] = LikedItem{
			Item:     item,
			Mode:     mode,
			Prefix:   extractCodePrefix(item.Code),
			Keywords: extractPrefKeywords(item),
			LikedAt:  time.Now().Format(time.RFC3339),
		}
		liked = true
	}
	if err := e.saveStateLocked(); err != nil {
		return liked, nil, err
	}
	var ids []string
	for _, lk := range e.st.LikedItems {
		if lk.Mode == mode {
			ids = append(ids, lk.Item.ID)
		}
	}
	return liked, ids, nil
}

func (e *Engine) UpsertSubscription(rule SubscriptionRule) (SubscriptionRule, error) {
	kw := strings.TrimSpace(rule.Keyword)
	if kw == "" {
		return rule, fmt.Errorf("请输入订阅关键词、片名或演员名")
	}
	if rule.Mode != "adult" {
		rule.Mode = "normal"
	}
	if rule.Mode == "adult" {
		rule.MediaType = "adult"
	} else if rule.MediaType != "tv" {
		rule.MediaType = "movie"
	}
	if rule.Kind != "actress" {
		rule.Kind = "keyword"
	}
	if rule.MinResolution == "" {
		rule.MinResolution = "1080p"
	}
	rule.Keyword = kw

	e.mu.Lock()
	defer e.mu.Unlock()

	if rule.ID != "" {
		for i := range e.st.Subscriptions {
			if e.st.Subscriptions[i].ID == rule.ID {
				rule.CreatedAt = e.st.Subscriptions[i].CreatedAt
				rule.DownloadedCnt = e.st.Subscriptions[i].DownloadedCnt
				rule.LastCheckedAt = e.st.Subscriptions[i].LastCheckedAt
				rule.LastMatched = e.st.Subscriptions[i].LastMatched
				e.st.Subscriptions[i] = rule
				_ = e.saveStateLocked()
				return rule, nil
			}
		}
	}

	// Prevent duplicate keyword in same mode
	for i := range e.st.Subscriptions {
		if e.st.Subscriptions[i].Mode == rule.Mode && strings.EqualFold(e.st.Subscriptions[i].Keyword, kw) {
			e.st.Subscriptions[i].AutoDownload = rule.AutoDownload
			e.st.Subscriptions[i].PreferSub = rule.PreferSub
			e.st.Subscriptions[i].MinResolution = rule.MinResolution
			e.st.Subscriptions[i].MediaType = rule.MediaType
			e.st.Subscriptions[i].Kind = rule.Kind
			_ = e.saveStateLocked()
			return e.st.Subscriptions[i], nil
		}
	}

	rule.ID = "sub-" + randHex(6)
	rule.CreatedAt = time.Now().Format(time.RFC3339)
	e.st.Subscriptions = append([]SubscriptionRule{rule}, e.st.Subscriptions...)
	_ = e.saveStateLocked()
	return rule, nil
}

func (e *Engine) DeleteSubscription(id, mode string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	next := make([]SubscriptionRule, 0, len(e.st.Subscriptions))
	removed := false
	for _, s := range e.st.Subscriptions {
		if s.ID == id && (mode == "" || s.Mode == mode) {
			removed = true
			continue
		}
		next = append(next, s)
	}
	if !removed {
		return fmt.Errorf("未找到该订阅规则")
	}
	e.st.Subscriptions = next
	return e.saveStateLocked()
}

func (e *Engine) RefreshFeeds(ctx context.Context, mode string) error {
	if mode == "all" {
		err1 := e.RefreshFeeds(ctx, "normal")
		err2 := e.RefreshFeeds(ctx, "adult")
		if err1 != nil {
			return err1
		}
		return err2
	}
	if mode == "adult" {
		return e.refreshAdultFeeds(ctx)
	}
	return e.refreshNormalFeeds(ctx)
}

func proxyImgURL(rawURL string) string {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return ""
	}
	return "/api/img-proxy?u=" + url.QueryEscape(rawURL)
}

func (e *Engine) refreshNormalFeeds(ctx context.Context) error {
	e.mu.Lock()
	if e.updatingNorm {
		e.mu.Unlock()
		return nil
	}
	e.updatingNorm = true
	e.mu.Unlock()

	defer func() {
		e.mu.Lock()
		e.updatingNorm = false
		e.mu.Unlock()
	}()

	rCtx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()

	type doubanTarget struct {
		key       string
		kind      string
		tag       string
		mediaType string
		limit     int
	}
	targets := []doubanTarget{
		{key: "douban_movie", kind: "movie", tag: "热门", mediaType: "movie", limit: 30},
		{key: "douban_tv", kind: "tv", tag: "热门", mediaType: "tv", limit: 30},
		{key: "douban_top", kind: "movie", tag: "豆瓣高分", mediaType: "movie", limit: 24},
	}

	newSections := make(map[string][]FeedItem)
	var firstErr error
	var mu sync.Mutex
	var wg sync.WaitGroup

	for _, t := range targets {
		wg.Add(1)
		go func(dt doubanTarget) {
			defer wg.Done()
			items, err := e.fetchDoubanSubjects(rCtx, dt.kind, dt.tag, dt.key, dt.mediaType, dt.limit)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				return
			}
			if len(items) > 0 {
				newSections[dt.key] = items
			}
		}(t)
	}
	wg.Wait()

	e.mu.Lock()
	for k, v := range newSections {
		e.st.NormalSections[k] = v
	}
	if len(newSections) > 0 {
		e.st.LastNormalSync = time.Now().Format(time.RFC3339)
		e.lastNormErr = ""
	} else if firstErr != nil {
		e.lastNormErr = firstErr.Error()
	}
	var normalRules []SubscriptionRule
	for _, r := range e.st.Subscriptions {
		if r.Mode == "normal" && r.AutoDownload {
			normalRules = append(normalRules, r)
		}
	}
	_ = e.saveStateLocked()
	e.mu.Unlock()

	if len(normalRules) > 0 {
		e.runNormalAutoSubscriptions(rCtx, normalRules)
	}
	if len(newSections) == 0 && firstErr != nil {
		return firstErr
	}
	return nil
}

func (e *Engine) fetchDoubanSubjects(ctx context.Context, kind, tag, category, mediaType string, limit int) ([]FeedItem, error) {
	u := fmt.Sprintf("https://movie.douban.com/j/search_subjects?type=%s&tag=%s&page_limit=%d&page_start=0",
		url.QueryEscape(kind), url.QueryEscape(tag), limit)
	txt, err := e.fetchText(ctx, u, map[string]string{
		"Referer": "https://movie.douban.com/explore",
	})
	if err != nil {
		return nil, err
	}
	var doc struct {
		Subjects []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
			Rate  string `json:"rate"`
			URL   string `json:"url"`
			Cover string `json:"cover"`
			IsNew bool   `json:"is_new"`
		} `json:"subjects"`
	}
	if err := json.Unmarshal([]byte(txt), &doc); err != nil {
		return nil, err
	}
	var out []FeedItem
	for idx, s := range doc.Subjects {
		rate, _ := strconv.ParseFloat(s.Rate, 64)
		badge := fmt.Sprintf("#%d", idx+1)
		if s.IsNew {
			badge = "新上榜"
		}
		out = append(out, FeedItem{
			ID:        "db-" + s.ID,
			Title:     strings.TrimSpace(s.Title),
			SubTitle:  tag,
			CoverURL:  proxyImgURL(s.Cover),
			Rating:    rate,
			MediaType: mediaType,
			Category:  category,
			Badge:     badge,
			SourceURL: s.URL,
		})
	}
	return out, nil
}

var (
	reJavdbCover = regexp.MustCompile(`(?is)<img[^>]+src=["']([^"']+)["']`)
	reJavdbScore = regexp.MustCompile(`(?is)(\d+\.\d+)分`)
	reJavdbMeta  = regexp.MustCompile(`(?is)<div class="meta">\s*([0-9]{4}-[0-9]{2}-[0-9]{2})\s*</div>`)
)

func (e *Engine) refreshAdultFeeds(ctx context.Context) error {
	e.mu.Lock()
	if e.updatingAdult {
		e.mu.Unlock()
		return nil
	}
	e.updatingAdult = true
	var adultSubs []SubscriptionRule
	for _, s := range e.st.Subscriptions {
		if s.Mode == "adult" {
			adultSubs = append(adultSubs, s)
		}
	}
	e.mu.Unlock()

	defer func() {
		e.mu.Lock()
		e.updatingAdult = false
		e.mu.Unlock()
	}()

	rCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	var (
		mu          sync.Mutex
		wg          sync.WaitGroup
		newSections = make(map[string][]FeedItem)
		firstErr    error
	)

	wg.Add(3)
	go func() {
		defer wg.Done()
		items, err := e.fetchJavDBList(rCtx, "https://javdb.com/rankings/movies?p=weekly&t=censored", "javdb_weekly", "周榜")
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return
		}
		if len(items) > 0 {
			newSections["javdb_weekly"] = items
		}
	}()

	go func() {
		defer wg.Done()
		items, err := e.fetchJavDBList(rCtx, "https://javdb.com/rankings/movies?p=daily&t=censored", "javdb_daily", "日榜")
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return
		}
		if len(items) > 0 {
			newSections["javdb_daily"] = items
		}
	}()

	go func() {
		defer wg.Done()
		items, err := e.fetchSukebeiRSS(rCtx)
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return
		}
		if len(items) > 0 {
			newSections["sukebei_latest"] = items
		}
	}()

	// Fetch latest works for followed actresses / adult subscriptions (up to 8 subscriptions)
	var followedItems []FeedItem
	var followedMu sync.Mutex
	seenFollowed := make(map[string]bool)
	limitSubs := adultSubs
	if len(limitSubs) > 8 {
		limitSubs = limitSubs[:8]
	}
	for _, sub := range limitSubs {
		wg.Add(1)
		go func(rule SubscriptionRule) {
			defer wg.Done()
			u := "https://javdb.com/search?q=" + url.QueryEscape(rule.Keyword) + "&f=all"
			items, err := e.fetchJavDBList(rCtx, u, "actress_feed", rule.Keyword)
			if err != nil || len(items) == 0 {
				return
			}
			if len(items) > 8 {
				items = items[:8]
			}
			followedMu.Lock()
			for _, it := range items {
				it.SubTitle = rule.Keyword + " · " + it.Date
				it.Badge = rule.Keyword
				key := firstNonEmpty(it.Code, it.ID)
				if !seenFollowed[key] {
					seenFollowed[key] = true
					followedItems = append(followedItems, it)
				}
			}
			followedMu.Unlock()

			if rule.AutoDownload {
				e.autoGrabAdultItems(rCtx, rule, items[:minInt(3, len(items))])
			}
		}(sub)
	}

	wg.Wait()
	if len(followedItems) > 0 {
		newSections["actress_feed"] = followedItems
	}

	// Translate all adult feed sections into Chinese (javtxt curated title -> Google GTX batch fallback)
	tCtx, tCancel := context.WithTimeout(ctx, 35*time.Second)
	for k := range newSections {
		e.TranslateFeedItems(tCtx, newSections[k])
	}
	tCancel()

	e.mu.Lock()
	for k, v := range newSections {
		e.st.AdultSections[k] = v
	}
	nowStr := time.Now().Format(time.RFC3339)
	if len(newSections) > 0 {
		e.st.LastAdultSync = nowStr
		e.lastAdultErr = ""
	} else if firstErr != nil {
		e.lastAdultErr = firstErr.Error()
	}
	for i := range e.st.Subscriptions {
		if e.st.Subscriptions[i].Mode == "adult" {
			e.st.Subscriptions[i].LastCheckedAt = nowStr
		}
	}
	_ = e.saveStateLocked()
	e.mu.Unlock()

	if len(newSections) == 0 && firstErr != nil {
		return firstErr
	}
	return nil
}

func (e *Engine) fetchJavDBList(ctx context.Context, pageURL, category, rankPrefix string) ([]FeedItem, error) {
	txt, err := e.fetchText(ctx, pageURL, map[string]string{
		"Cookie":  "over18=1; locale=zh",
		"Referer": "https://javdb.com/",
	})
	if err != nil {
		return nil, err
	}
	var out []FeedItem
	for idx, bm := range reJavdbListBox.FindAllStringSubmatch(txt, 36) {
		path := bm[1]
		inner := bm[2]
		cm := reJavdbCode.FindStringSubmatch(inner)
		if len(cm) < 3 {
			continue
		}
		code := strings.TrimSpace(stripHTML(cm[1]))
		title := strings.TrimSpace(stripHTML(cm[2]))
		cover := ""
		if im := reJavdbCover.FindStringSubmatch(inner); len(im) >= 2 {
			c := strings.TrimSpace(im[1])
			if strings.HasPrefix(c, "//") {
				c = "https:" + c
			}
			cover = proxyImgURL(c)
		}
		var rating float64
		if sm := reJavdbScore.FindStringSubmatch(inner); len(sm) >= 2 {
			rating, _ = strconv.ParseFloat(sm[1], 64)
		}
		date := ""
		if dm := reJavdbMeta.FindStringSubmatch(inner); len(dm) >= 2 {
			date = dm[1]
		}
		hasSub := strings.Contains(inner, "中字")
		badge := fmt.Sprintf("%s #%d", rankPrefix, idx+1)
		if hasSub {
			badge += " · 中字"
		}
		out = append(out, FeedItem{
			ID:        "jdb-" + strings.TrimPrefix(path, "/v/"),
			Code:      code,
			Title:     title,
			SubTitle:  date,
			CoverURL:  cover,
			Rating:    rating,
			Date:      date,
			MediaType: "adult",
			Category:  category,
			Badge:     badge,
			HasSub:    hasSub,
			SourceURL: "https://javdb.com" + path,
		})
	}
	return out, nil
}

func (e *Engine) fetchSukebeiRSS(ctx context.Context) ([]FeedItem, error) {
	txt, err := e.fetchText(ctx, "https://sukebei.nyaa.si/?page=rss&c=2_2", nil)
	if err != nil {
		return nil, err
	}
	type rssDoc struct {
		Channel struct {
			Items []struct {
				Title    string `xml:"title"`
				Link     string `xml:"link"`
				GUID     string `xml:"guid"`
				PubDate  string `xml:"pubDate"`
				InfoHash string `xml:"infoHash"`
				Size     string `xml:"size"`
			} `xml:"item"`
		} `xml:"channel"`
	}
	var doc rssDoc
	if err := xml.Unmarshal([]byte(txt), &doc); err != nil {
		return nil, err
	}
	var out []FeedItem
	for idx, it := range doc.Channel.Items {
		if idx >= 24 {
			break
		}
		title := html.UnescapeString(strings.TrimSpace(it.Title))
		hash := strings.ToLower(strings.TrimSpace(it.InfoHash))
		if hash == "" {
			continue
		}
		code := normalizeJavCode(title)
		mag := buildMagnetURI(hash, title)
		hasSub := reChineseSub.MatchString(title)
		date := ""
		if t, err := time.Parse(time.RFC1123Z, it.PubDate); err == nil {
			date = t.Format("2006-01-02 15:04")
		} else if len(it.PubDate) >= 16 {
			date = it.PubDate[:16]
		}
		badge := strings.TrimSpace(it.Size)
		if hasSub {
			badge = "中字 · " + badge
		}
		out = append(out, FeedItem{
			ID:           "suk-" + hash[:12],
			Code:         code,
			Title:        title,
			SubTitle:     date,
			Date:         date,
			MediaType:    "adult",
			Category:     "sukebei_latest",
			Badge:        badge,
			HasSub:       hasSub,
			SourceURL:    it.GUID,
			DirectMagnet: mag,
			SizeBytes:    parseHumanSize(it.Size),
		})
	}
	return out, nil
}

func (e *Engine) runNormalAutoSubscriptions(ctx context.Context, rules []SubscriptionRule) {
	for _, rule := range rules {
		sr, err := e.Search(ctx, rule.Keyword, "all", "normal", true)
		if err != nil || len(sr.Results) == 0 {
			continue
		}
		best := pickMatchingMagnet(sr.Results, rule)
		if best == nil {
			continue
		}
		hashKey := strings.ToLower(firstNonEmpty(best.InfoHash, extractInfoHash(best.Magnet)))
		if hashKey == "" {
			continue
		}
		e.mu.RLock()
		_, already := e.st.GrabbedKeys[hashKey]
		e.mu.RUnlock()
		if already {
			continue
		}
		qres, err := e.QuickDownload(ctx, QuickDownloadRequest{
			Query:     rule.Keyword,
			Title:     best.Name,
			Mode:      "normal",
			MediaType: rule.MediaType,
			Magnet:    best.Magnet,
			Client:    "qb",
		})
		if err == nil && qres.OK {
			e.recordAutoGrab(rule, best.Name, "", *best, qres.TargetDir)
		}
	}
}

func (e *Engine) autoGrabAdultItems(ctx context.Context, rule SubscriptionRule, items []FeedItem) {
	for _, item := range items {
		if item.Code == "" {
			continue
		}
		codeKey := "code:" + strings.ToUpper(item.Code)
		e.mu.RLock()
		_, already := e.st.GrabbedKeys[codeKey]
		e.mu.RUnlock()
		if already {
			continue
		}
		sr, err := e.Search(ctx, item.Code, "all", "adult", false)
		if err != nil || len(sr.Results) == 0 {
			continue
		}
		best := pickMatchingMagnet(sr.Results, rule)
		if best == nil {
			continue
		}
		qres, err := e.QuickDownload(ctx, QuickDownloadRequest{
			Query:     item.Code,
			Title:     item.Code + " " + item.Title,
			Mode:      "adult",
			MediaType: "adult",
			Magnet:    best.Magnet,
			Client:    "qb",
		})
		if err == nil && qres.OK {
			e.recordAutoGrab(rule, item.Code+" "+item.Title, item.Code, *best, qres.TargetDir)
		}
	}
}

func pickMatchingMagnet(results []MagnetResult, rule SubscriptionRule) *MagnetResult {
	var fallback *MagnetResult
	for i := range results {
		r := &results[i]
		if (rule.Mode != "adult" && r.Seeders <= 0) || (rule.MinResolution == "4k" && r.Resolution != "4K") ||
			(rule.Mode != "adult" && rule.MinResolution == "1080p" && r.Resolution != "4K" && r.Resolution != "1080p") {
			continue
		}
		if !rule.PreferSub || r.HasSub {
			return r
		}
		if fallback == nil {
			fallback = r
		}
	}
	return fallback
}

func (e *Engine) recordAutoGrab(rule SubscriptionRule, title, code string, chosen MagnetResult, targetDir string) {
	nowStr := time.Now().Format(time.RFC3339)
	e.mu.Lock()
	defer e.mu.Unlock()
	rec := AutoGrabRecord{
		Time:      nowStr,
		RuleID:    rule.ID,
		RuleName:  rule.Keyword,
		Title:     title,
		Code:      code,
		Magnet:    chosen.Magnet,
		SizeBytes: chosen.SizeBytes,
		Quality:   strings.TrimSpace(chosen.Resolution + " " + map[bool]string{true: "中字"}[chosen.HasSub]),
		TargetDir: targetDir,
		Mode:      rule.Mode,
	}
	e.st.History = append([]AutoGrabRecord{rec}, e.st.History...)
	if len(e.st.History) > 80 {
		e.st.History = e.st.History[:80]
	}
	for i := range e.st.Subscriptions {
		if e.st.Subscriptions[i].ID == rule.ID {
			e.st.Subscriptions[i].DownloadedCnt++
			e.st.Subscriptions[i].LastMatched = title
			e.st.Subscriptions[i].LastCheckedAt = nowStr
		}
	}
	_ = e.saveStateLocked()
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
