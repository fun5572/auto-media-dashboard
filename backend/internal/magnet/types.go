package magnet

type SourceInfo struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Adult bool   `json:"adult,omitempty"`
}

type SourceMeta struct {
	OK       bool   `json:"ok"`
	Count    int    `json:"count"`
	RawCount int    `json:"rawCount"`
	Error    string `json:"error,omitempty"`
}

type MagnetResult struct {
	Name        string `json:"name"`
	TitleZh     string `json:"titleZh,omitempty"`
	Magnet      string `json:"magnet"`
	DownloadURL string `json:"downloadUrl,omitempty"`
	InfoHash    string `json:"infoHash"`
	SizeBytes   int64  `json:"sizeBytes"`
	Seeders     int    `json:"seeders"`
	SeedsKnown  bool   `json:"seedsKnown"`
	Leechers    int    `json:"leechers"`
	Source      string `json:"source"`
	SourceLabel string `json:"sourceLabel"`
	Added       string `json:"added,omitempty"`
	Resolution  string `json:"resolution,omitempty"`
	CodecTag    string `json:"codecTag,omitempty"`
	HasSub      bool   `json:"hasSub"`
	Score       int    `json:"score"`
}

type MagnetSearchResponse struct {
	Query      string                `json:"query"`
	Mode       string                `json:"mode"`
	Source     string                `json:"source"`
	Cached     bool                  `json:"cached"`
	DurationMs int64                 `json:"durationMs"`
	Total      int                   `json:"total"`
	Sources    map[string]SourceMeta `json:"sources"`
	Results    []MagnetResult        `json:"results"`
}

type FeedItem struct {
	ID           string   `json:"id"`
	Code         string   `json:"code,omitempty"`
	Title        string   `json:"title"`
	OrigTitle    string   `json:"origTitle,omitempty"`
	SubTitle     string   `json:"subTitle,omitempty"`
	Actresses    []string `json:"actresses,omitempty"`
	CoverURL     string   `json:"coverUrl,omitempty"`
	Rating       float64  `json:"rating,omitempty"`
	Date         string   `json:"date,omitempty"`
	MediaType    string   `json:"mediaType"` // movie | tv | adult
	Category     string   `json:"category"`  // douban_movie | douban_tv | douban_top | javdb_weekly | javdb_daily | sukebei_latest | actress_feed
	Badge        string   `json:"badge,omitempty"`
	HasSub       bool     `json:"hasSub,omitempty"`
	SourceURL    string   `json:"sourceUrl,omitempty"`
	DirectMagnet    string   `json:"directMagnet,omitempty"`
	SizeBytes       int64    `json:"sizeBytes,omitempty"`
	Liked           bool     `json:"liked,omitempty"`
	RecommendReason string   `json:"recommendReason,omitempty"`
}

type LikedItem struct {
	Item     FeedItem `json:"item"`
	Mode     string   `json:"mode"`
	Prefix   string   `json:"prefix,omitempty"`
	Keywords []string `json:"keywords,omitempty"`
	LikedAt  string   `json:"likedAt"`
}

type SubscriptionRule struct {
	ID            string `json:"id"`
	Keyword       string `json:"keyword"`
	Mode          string `json:"mode"`          // normal | adult
	MediaType     string `json:"mediaType"`     // movie | tv | adult
	Kind          string `json:"kind"`          // keyword | actress
	AutoDownload  bool   `json:"autoDownload"`  // auto grab new items on schedule
	PreferSub     bool   `json:"preferSub"`     // prefer Chinese subtitle
	MinResolution string `json:"minResolution"` // any | 1080p | 4k
	CreatedAt     string `json:"createdAt"`
	LastCheckedAt string `json:"lastCheckedAt,omitempty"`
	LastMatched   string `json:"lastMatched,omitempty"`
	DownloadedCnt int    `json:"downloadedCnt"`
}

type AutoGrabRecord struct {
	Time      string `json:"time"`
	RuleID    string `json:"ruleId"`
	RuleName  string `json:"ruleName"`
	Title     string `json:"title"`
	Code      string `json:"code,omitempty"`
	Magnet    string `json:"magnet"`
	SizeBytes int64  `json:"sizeBytes"`
	Quality   string `json:"quality,omitempty"`
	TargetDir string `json:"targetDir"`
	Mode      string `json:"mode"`
}

type FeedsPayload struct {
	Mode            string             `json:"mode"`
	IntervalHours   int                `json:"intervalHours"`
	LastUpdatedAt   string             `json:"lastUpdatedAt"`
	NextUpdateAt    string             `json:"nextUpdateAt"`
	Updating        bool               `json:"updating"`
	LastError       string             `json:"lastError,omitempty"`
	Sections        map[string][]FeedItem `json:"sections"`
	LikedIDs        []string              `json:"likedIds"`
	LikedItems      []FeedItem            `json:"likedItems"`
	Subscriptions   []SubscriptionRule    `json:"subscriptions"`
	History         []AutoGrabRecord      `json:"history"`
}
