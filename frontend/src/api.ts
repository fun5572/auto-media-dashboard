import type {
  AdultDownloadsResponse,
  AdultStatusResponse,
  DashboardSnapshot,
  DiscoverItem,
  FeedItem,
  FeedsPayload,
  LookupResult,
  MagnetSearchResponse,
  MagnetSourceInfo,
  ProwlarrSearchResult,
  QuickDownloadResponse,
  SubscriptionRule,
} from './types';

const ADULT_TOKEN_KEY = 'amd_adult_session_token';

export function getAdultToken(): string {
  try {
    return sessionStorage.getItem(ADULT_TOKEN_KEY) || '';
  } catch {
    return '';
  }
}

export function setAdultToken(token: string): void {
  try {
    if (token) sessionStorage.setItem(ADULT_TOKEN_KEY, token);
    else sessionStorage.removeItem(ADULT_TOKEN_KEY);
  } catch {
    // ignore storage restriction
  }
}

function withAdultHeaders(headers?: HeadersInit): HeadersInit {
  const tok = getAdultToken();
  const base: Record<string, string> = {};
  if (headers) {
    if (headers instanceof Headers) {
      headers.forEach((v, k) => {
        base[k] = v;
      });
    } else if (Array.isArray(headers)) {
      for (const [k, v] of headers) base[k] = v;
    } else {
      Object.assign(base, headers);
    }
  }
  if (tok) {
    base['X-Adult-Token'] = tok;
  }
  return base;
}

async function apiFetch<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, {
    ...init,
    headers: withAdultHeaders(init?.headers),
  });
  if (res.status === 401 && res.headers.has('X-Login-Required')) {
    setAdultToken('');
    window.location.replace('/login');
    throw new Error('请重新登录');
  }
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new Error((data as { error?: string }).error || `请求失败 (${res.status})`);
  }
  return data as T;
}

export const api = {
  getSnapshot: () => apiFetch<DashboardSnapshot>('/api/snapshot'),
  refresh: () => apiFetch<{ ok: boolean }>('/api/refresh', { method: 'POST' }),

  lookupMedia: (q: string, type: 'all' | 'movie' | 'tv' = 'all') =>
    apiFetch<LookupResult[]>(`/api/search/lookup?q=${encodeURIComponent(q)}&type=${type}`),

  searchProwlarr: (q: string) =>
    apiFetch<ProwlarrSearchResult[]>(`/api/search/prowlarr?q=${encodeURIComponent(q)}`),

  addMovie: (raw: Record<string, unknown>, qualityProfileId: number, rootFolderPath: string) =>
    apiFetch<{ ok: boolean }>('/api/radarr/add', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ raw, qualityProfileId, rootFolderPath }),
    }),

  addSeries: (raw: Record<string, unknown>, qualityProfileId: number, rootFolderPath: string) =>
    apiFetch<{ ok: boolean }>('/api/sonarr/add', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ raw, qualityProfileId, rootFolderPath }),
    }),

  triggerArrSearch: (service: 'radarr' | 'sonarr' | 'sonarr_series', itemId: number) =>
    apiFetch<{ ok: boolean }>('/api/arr/search', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ service, itemId }),
    }),

  removeQueueItem: (service: 'radarr' | 'sonarr', id: number, blocklist = false) =>
    apiFetch<{ ok: boolean }>('/api/arr/queue/remove', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ service, id, blocklist }),
    }),

  testAllIndexers: () =>
    apiFetch<{ ok: boolean }>('/api/prowlarr/test-all', { method: 'POST' }),

  addDownload: (source: 'qb' | 'aria2', url: string, savePath?: string, category?: string) =>
    apiFetch<{ ok: boolean }>('/api/downloads/add', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ source, url, savePath, category }),
    }),

  downloadAction: (
    source: 'qb' | 'aria2',
    action: 'pause' | 'resume' | 'delete' | 'delete_with_files' | 'recheck' | 'pause_all' | 'resume_all',
    id = ''
  ) =>
    apiFetch<{ ok: boolean }>('/api/downloads/action', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ source, action, id }),
    }),

  restartContainer: (name: string) =>
    apiFetch<{ ok: boolean }>('/api/containers/restart', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name }),
    }),

  getContainerLogs: (name: string, tail = 150) =>
    apiFetch<{ name: string; logs: string }>(`/api/containers/logs?name=${encodeURIComponent(name)}&tail=${tail}`),

  discover: (refresh = false) =>
    apiFetch<DiscoverItem[]>(`/api/discover${refresh ? '?refresh=1' : ''}`),

  // Multi-source Magnet Search, Scheduled Updates & Adult Mode APIs
  getMagnetSources: (mode: 'normal' | 'adult' = 'normal') =>
    apiFetch<{ sources: MagnetSourceInfo[] }>(`/api/magnet/sources?mode=${mode}`),

  searchMagnets: (q: string, source = 'all', mode: 'normal' | 'adult' = 'normal', fresh = false) =>
    apiFetch<MagnetSearchResponse>(
      `/api/magnet/search?q=${encodeURIComponent(q)}&source=${encodeURIComponent(source)}&mode=${mode}${fresh ? '&fresh=1' : ''}`
    ),

  quickDownload: (payload: {
    query?: string;
    title?: string;
    mode?: 'normal' | 'adult';
    mediaType?: 'movie' | 'tv' | 'adult';
    magnet?: string;
    client?: 'qb' | 'aria2';
  }) =>
    apiFetch<QuickDownloadResponse>('/api/magnet/quick-download', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    }),

  getFeeds: (mode: 'normal' | 'adult' = 'normal') =>
    apiFetch<FeedsPayload>(`/api/magnet/feeds?mode=${mode}`),

  refreshFeeds: (mode: 'normal' | 'adult' | 'all' = 'normal') =>
    apiFetch<FeedsPayload>('/api/magnet/feeds/refresh', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ mode }),
    }),

  setScheduleInterval: (intervalHours: number) =>
    apiFetch<{ ok: boolean; intervalHours: number }>('/api/magnet/schedule', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ intervalHours }),
    }),

  upsertSubscription: (rule: Partial<SubscriptionRule> & { keyword: string }) =>
    apiFetch<SubscriptionRule>('/api/magnet/subscriptions', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(rule),
    }),

  deleteSubscription: (id: string, mode: 'normal' | 'adult' = 'normal') =>
    apiFetch<{ ok: boolean }>(`/api/magnet/subscriptions?id=${encodeURIComponent(id)}&mode=${mode}`, {
      method: 'DELETE',
    }),

  toggleLike: (item: FeedItem, mode: 'normal' | 'adult' = 'normal') =>
    apiFetch<{ ok: boolean; liked: boolean; likedIds: string[] }>('/api/magnet/like', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ item, mode }),
    }),

  getAdultStatus: () => apiFetch<AdultStatusResponse>('/api/adult/status'),

  setupAdultPin: async (pin: string) => {
    const res = await apiFetch<{ ok: boolean; token: string }>('/api/adult/setup-pin', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ pin }),
    });
    if (res.token) setAdultToken(res.token);
    return res;
  },

  unlockAdult: async (pin: string) => {
    const res = await apiFetch<{ ok: boolean; token: string }>('/api/adult/unlock', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ pin }),
    });
    if (res.token) setAdultToken(res.token);
    return res;
  },

  changeAdultPin: (oldPin: string, newPin: string) =>
    apiFetch<{ ok: boolean }>('/api/adult/change-pin', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ oldPin, newPin }),
    }),

  lockAdult: async () => {
    try {
      await apiFetch<{ ok: boolean }>('/api/adult/lock', { method: 'POST' });
    } finally {
      setAdultToken('');
    }
  },

  getAdultDownloads: () => apiFetch<AdultDownloadsResponse>('/api/adult/downloads'),
};

export async function copyToClipboard(text: string): Promise<boolean> {
  if (!text) return false;
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // fallback below
  }
  try {
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.style.position = 'fixed';
    ta.style.left = '-9999px';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.focus();
    ta.select();
    const ok = document.execCommand('copy');
    document.body.removeChild(ta);
    return ok;
  } catch {
    return false;
  }
}

export function formatBytes(bytes: number, decimals = 1): string {
  if (!bytes || bytes <= 0) return '0 B';
  const k = 1024;
  const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB'];
  const i = Math.min(Math.floor(Math.log(bytes) / Math.log(k)), units.length - 1);
  return `${(bytes / Math.pow(k, i)).toFixed(i === 0 ? 0 : decimals)} ${units[i]}`;
}

export function formatSpeed(bytesPerSec: number): string {
  if (!bytesPerSec || bytesPerSec <= 0) return '0 B/s';
  return `${formatBytes(bytesPerSec, bytesPerSec > 10 * 1024 * 1024 ? 1 : 0)}/s`;
}

export function formatETA(seconds: number): string {
  if (!seconds || seconds <= 0 || seconds >= 8640000) return '∞';
  const h = Math.floor(seconds / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  const s = Math.floor(seconds % 60);
  if (h > 24) return `${Math.floor(h / 24)}d ${h % 24}h`;
  if (h > 0) return `${h}h ${m}m`;
  if (m > 0) return `${m}m ${s}s`;
  return `${s}s`;
}

export function formatUptime(seconds: number): string {
  if (!seconds || seconds <= 0) return '--';
  const d = Math.floor(seconds / 86400);
  const h = Math.floor((seconds % 86400) / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  if (d > 0) return `${d}天 ${h}时`;
  if (h > 0) return `${h}时 ${m}分`;
  return `${m}分`;
}

export function resolveHostIp(configuredIp: string, overrideIp: string): string {
  if (overrideIp.trim()) return overrideIp.trim();
  const c = (configuredIp || '').trim();
  if (c && c !== '127.0.0.1' && c !== 'localhost' && c !== '0.0.0.0') {
    return c;
  }
  return window.location.hostname || '127.0.0.1';
}
