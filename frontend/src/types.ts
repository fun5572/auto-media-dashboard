export interface DiskInfo {
  path: string;
  usedBytes: number;
  totalBytes: number;
  freeBytes: number;
  percent: number;
}

export interface GDriveStatus {
  path: string;
  status: 'online' | 'offline' | 'timeout' | string;
  latencyMs: number;
  hasEntries: boolean;
  usedBytes: number;
  totalBytes: number;
  freeBytes: number;
  percent: number;
  topDirs: string[];
  error?: string;
}

export interface HostInfo {
  traffic?: {
    since: string;
    updatedAt: string;
    partial: boolean;
    inbound: number;
    outbound: number;
    billing?: { currency?: string; amount?: number; egressGB?: number };
  };
  configuredIp: string;
  hostname: string;
  uptimeSec: number;
  cpuPercent: number;
  memUsedBytes: number;
  memTotalBytes: number;
  memPercent: number;
  load1: number;
  diskRoot: DiskInfo;
  gdrive: GDriveStatus;
}

export interface ContainerInfo {
  name: string;
  id: string;
  state: string;
  status: string;
  image: string;
  running: boolean;
  restartCount: number;
  cpuPercent: number;
  memBytes: number;
}

export interface HealthAlert {
  source: string;
  type: string;
  message: string;
  wikiUrl?: string;
}

export interface HealthSummary {
  servicesOnline: number;
  servicesTotal: number;
  indexersOk: number;
  indexersTotal: number;
  alertsCount: number;
  gdriveStatus: string;
  overall: 'healthy' | 'degraded' | 'critical' | string;
  containers: ContainerInfo[];
  alerts: HealthAlert[];
}

export interface IndexerInfo {
  id: number;
  name: string;
  protocol: string;
  privacy: string;
  enabled: boolean;
  healthy: boolean;
  disabledTill?: string;
  failCount: number;
  grabs: number;
  queries: number;
}

export interface ProwlarrState {
  configured: boolean;
  online: boolean;
  latencyMs: number;
  externalPort: number;
  indexersTotal: number;
  indexersEnabled: number;
  indexersHealthy: number;
  grabsTotal: number;
  queriesTotal: number;
  failedQueries: number;
  error?: string;
  indexers: IndexerInfo[];
}

export interface RootFolder {
  id: number;
  path: string;
  freeSpace: number;
  accessible: boolean;
}

export interface QualityProfile {
  id: number;
  name: string;
}

export interface RadarrState {
  configured: boolean;
  online: boolean;
  latencyMs: number;
  externalPort: number;
  moviesTotal: number;
  monitored: number;
  downloaded: number;
  missing: number;
  sizeOnDisk: number;
  queueCount: number;
  error?: string;
  rootFolders: RootFolder[];
  qualityProfiles: QualityProfile[];
}

export interface SonarrState {
  configured: boolean;
  online: boolean;
  latencyMs: number;
  externalPort: number;
  seriesTotal: number;
  monitored: number;
  episodesTotal: number;
  episodesHave: number;
  missing: number;
  sizeOnDisk: number;
  queueCount: number;
  error?: string;
  rootFolders: RootFolder[];
  qualityProfiles: QualityProfile[];
}

export interface QBState {
  configured: boolean;
  online: boolean;
  latencyMs: number;
  externalPort: number;
  dlSpeed: number;
  ulSpeed: number;
  dlTotal: number;
  ulTotal: number;
  activeCount: number;
  downloadingCount: number;
  seedingCount: number;
  pausedCount: number;
  dhtNodes: number;
  connectionStatus: string;
  error?: string;
}

export interface Aria2State {
  configured: boolean;
  online: boolean;
  latencyMs: number;
  externalPort: number;
  dlSpeed: number;
  ulSpeed: number;
  numActive: number;
  numWaiting: number;
  numStopped: number;
  version: string;
  error?: string;
}

export interface JellyfinSession {
  id: string;
  userName: string;
  client: string;
  deviceName: string;
  nowPlaying: string;
  mediaType: string;
  progressPct: number;
  isPaused: boolean;
  playMethod: string;
}

export interface JellyfinItem {
  id: string;
  name: string;
  type: string;
  year?: number;
  series?: string;
  addedAt?: string;
}

export interface JellyfinState {
  configured: boolean;
  hasKey: boolean;
  online: boolean;
  latencyMs: number;
  externalPort: number;
  serverName: string;
  version: string;
  activeStreams: number;
  movieCount: number;
  seriesCount: number;
  episodeCount: number;
  error?: string;
  sessions: JellyfinSession[];
  recentItems: JellyfinItem[];
}

export interface SpeedPoint {
  t: number;
  dl: number;
  ul: number;
}

export interface DownloadItem {
  id: string;
  source: 'qb' | 'aria2';
  name: string;
  size: number;
  completed: number;
  progress: number;
  dlSpeed: number;
  ulSpeed: number;
  eta: number;
  state: string;
  rawState: string;
  seeds: number;
  peers: number;
  ratio: number;
  category?: string;
  savePath?: string;
  addedOn: number;
  errorMsg?: string;
}

export interface ArrQueueItem {
  id: number;
  service: 'radarr' | 'sonarr';
  title: string;
  subTitle?: string;
  status: string;
  trackedState: string;
  downloadClient: string;
  protocol: string;
  size: number;
  sizeLeft: number;
  progress: number;
  timeLeft?: string;
  errorMessage?: string;
}

export interface CalendarItem {
  id: number;
  service: 'radarr' | 'sonarr';
  title: string;
  subTitle?: string;
  releaseDate: string;
  hasFile: boolean;
  monitored: boolean;
  overview?: string;
  posterUrl?: string;
}

export interface WantedItem {
  id: number;
  itemId: number;
  service: 'radarr' | 'sonarr';
  title: string;
  subTitle?: string;
  releaseDate?: string;
  monitored: boolean;
}

export interface LibraryItem {
  id: number;
  service: 'radarr' | 'sonarr';
  title: string;
  year: number;
  status: string;
  monitored: boolean;
  hasFile: boolean;
  sizeOnDisk: number;
  quality?: string;
  posterUrl?: string;
  tmdbId?: number;
  tvdbId?: number;
  jellyfinId?: string;
  rating?: number;
  episodes?: string;
}

export interface GDriveUploadItem {
  name: string;
  source: 'rclone-mount' | 'rclone-move';
  bytes: number;
  size: number;
  progress: number;
  speed: number;
  eta: number;
}

export interface GDriveUploadState {
  totalSpeed: number;
  activeCount: number;
  queuedCount: number;
  cacheBytes: number;
  items: GDriveUploadItem[];
}

export interface DashboardSnapshot {
  version: number;
  generatedAt: string;
  readOnly: boolean;
  loginEnabled?: boolean;
  servicePaths?: boolean;
  host: HostInfo;
  health: HealthSummary;
  services: {
    prowlarr: ProwlarrState;
    radarr: RadarrState;
    sonarr: SonarrState;
    qbittorrent: QBState;
    aria2: Aria2State;
    jellyfin: JellyfinState;
  };
  downloads: {
    totalDlSpeed: number;
    totalUlSpeed: number;
    speedHistory: SpeedPoint[];
    items: DownloadItem[];
    arrQueue: ArrQueueItem[];
    gdriveUpload?: GDriveUploadState;
  };
  calendar: CalendarItem[];
  wanted: WantedItem[];
  library: LibraryItem[];
}

export interface LookupResult {
  service: 'radarr' | 'sonarr';
  title: string;
  year: number;
  overview: string;
  posterUrl: string;
  tmdbId?: number;
  tvdbId?: number;
  jellyfinId?: string;
  rating?: number;
  inLibrary: boolean;
  libraryId?: number;
  raw: Record<string, unknown>;
}

export interface ProwlarrSearchResult {
  guid: string;
  title: string;
  indexerId: number;
  indexer: string;
  size: number;
  seeders: number | null;
  leechers: number;
  protocol: string;
  downloadUrl: string;
  magnetUrl: string;
  infoHash?: string;
  infoUrl: string;
  publishDate: string;
  age: number;
}

export interface DiscoverItem {
  service: 'radarr';
  title: string;
  year: number;
  overview: string;
  posterUrl: string;
  tmdbId: number;
  rating: number;
  genres?: string[];
  isRecommendation: boolean;
  isTrending: boolean;
  isPopular: boolean;
  inLibrary: boolean;
  raw: Record<string, unknown>;
}

export interface MagnetSourceInfo {
  id: string;
  label: string;
  adult?: boolean;
}

export interface MagnetSourceMeta {
  ok: boolean;
  count: number;
  rawCount: number;
  error?: string;
}

export interface MagnetResult {
  name: string;
  titleZh?: string;
  magnet: string;
  downloadUrl?: string;
  infoHash: string;
  sizeBytes: number;
  seeders: number;
  seedsKnown: boolean;
  leechers: number;
  source: string;
  sourceLabel: string;
  added?: string;
  resolution?: string;
  codecTag?: string;
  hasSub: boolean;
  score: number;
}

export interface MagnetSearchResponse {
  query: string;
  mode: 'normal' | 'adult';
  source: string;
  cached: boolean;
  durationMs: number;
  total: number;
  sources: Record<string, MagnetSourceMeta>;
  results: MagnetResult[];
}

export interface FeedItem {
  id: string;
  code?: string;
  title: string;
  origTitle?: string;
  subTitle?: string;
  actresses?: string[];
  coverUrl?: string;
  rating?: number;
  date?: string;
  mediaType: 'movie' | 'tv' | 'adult';
  category: string;
  badge?: string;
  hasSub?: boolean;
  sourceUrl?: string;
  directMagnet?: string;
  sizeBytes?: number;
  liked?: boolean;
  recommendReason?: string;
}

export interface SubscriptionRule {
  id: string;
  keyword: string;
  mode: 'normal' | 'adult';
  mediaType: 'movie' | 'tv' | 'adult';
  kind: 'keyword' | 'actress';
  autoDownload: boolean;
  preferSub: boolean;
  minResolution: 'any' | '1080p' | '4k' | string;
  createdAt: string;
  lastCheckedAt?: string;
  lastMatched?: string;
  downloadedCnt: number;
}

export interface AutoGrabRecord {
  time: string;
  ruleId: string;
  ruleName: string;
  title: string;
  code?: string;
  magnet: string;
  sizeBytes: number;
  quality?: string;
  targetDir: string;
  mode: string;
}

export interface FeedsPayload {
  mode: 'normal' | 'adult';
  intervalHours: number;
  lastUpdatedAt: string;
  nextUpdateAt: string;
  updating: boolean;
  lastError?: string;
  sections: Record<string, FeedItem[]>;
  likedIds?: string[];
  likedItems?: FeedItem[];
  subscriptions: SubscriptionRule[];
  history: AutoGrabRecord[];
}

export interface QuickDownloadResponse {
  ok: boolean;
  client: string;
  category: string;
  targetDir: string;
  chosen: MagnetResult;
}

export interface AdultStatusResponse {
  pinConfigured: boolean;
  unlocked: boolean;
}

export interface AdultDownloadsResponse {
  items: DownloadItem[];
  gdriveUpload: GDriveUploadState;
}
