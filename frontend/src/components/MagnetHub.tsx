import { useCallback, useEffect, useRef, useState } from 'react';
import {
  Bell,
  Check,
  Clock,
  CloudUpload,
  Copy,
  Download,
  Eye,
  EyeOff,
  Film,
  Flame,
  Heart,
  Lock,
  Pause,
  Play,
  Plus,
  RefreshCw,
  Search,
  ShieldAlert,
  Sparkles,
  Trash2,
  Tv,
  Unlock,
  X,
  Zap,
} from 'lucide-react';
import { api, copyToClipboard, formatBytes, formatETA, formatSpeed } from '../api';
import type {
  AdultDownloadsResponse,
  DashboardSnapshot,
  FeedItem,
  FeedsPayload,
  MagnetSearchResponse,
  MagnetSourceInfo,
  SubscriptionRule,
} from '../types';

interface Props {
  data: DashboardSnapshot;
  adultUnlocked: boolean;
  adultPinConfigured: boolean;
  onAdultStateChange: (unlocked: boolean, pinConfigured?: boolean) => void;
  onToast: (msg: string, ok?: boolean) => void;
}

type NormalSubTab = 'for_you' | 'douban_movie' | 'douban_tv' | 'douban_top' | 'liked' | 'subscriptions';
type AdultSubTab = 'for_you' | 'javdb_weekly' | 'javdb_daily' | 'actress_feed' | 'sukebei_latest' | 'liked' | 'subscriptions' | 'private_dl';

const NORMAL_DEFAULT_SOURCES: MagnetSourceInfo[] = [
  { id: 'prowlarr', label: 'Prowlarr 索引池' },
  { id: '5cili', label: '无极磁链' },
  { id: 'btdig', label: 'BTDigg' },
  { id: 'apibay', label: 'PirateBay' },
  { id: 'solid', label: 'SolidTorrents' },
  { id: 'nyaa', label: 'Nyaa' },
  { id: 'cilixiong', label: '磁力熊' },
];

const ADULT_DEFAULT_SOURCES: MagnetSourceInfo[] = [
  { id: 'javdb', label: 'JavDB 磁链库', adult: true },
  { id: 'sukebei', label: 'Sukebei Nyaa', adult: true },
  { id: 'btdig', label: 'BTDigg', adult: true },
  { id: '5cili', label: '无极磁链', adult: true },
];

export function MagnetHub({
  data,
  adultUnlocked,
  adultPinConfigured,
  onAdultStateChange,
  onToast,
}: Props) {
  const [mode, setMode] = useState<'normal' | 'adult'>('normal');
  const [normalTab, setNormalTab] = useState<NormalSubTab>('douban_movie');
  const [adultTab, setAdultTab] = useState<AdultSubTab>('for_you');

  // Adult Gate Modal & NSFW cover shield
  const [gateOpen, setGateOpen] = useState(false);
  const [ageConfirmed, setAgeConfirmed] = useState(false);
  const [pinInput, setPinInput] = useState('');
  const [pinConfirm, setPinConfirm] = useState('');
  const [gateSubmitting, setGateSubmitting] = useState(false);
  const [nsfwBlur, setNsfwBlur] = useState(true);
  const [revealedIds, setRevealedIds] = useState<Record<string, boolean>>({});

  // Magnet Search State
  const [searchQuery, setSearchQuery] = useState('');
  const [selectedSource, setSelectedSource] = useState('all');
  const [targetMediaType, setTargetMediaType] = useState<'movie' | 'tv'>('movie');
  const [searching, setSearching] = useState(false);
  const [seededOnly, setSeededOnly] = useState(false);
  const [searchResp, setSearchResp] = useState<MagnetSearchResponse | null>(null);
  const [copiedHash, setCopiedHash] = useState<string | null>(null);
  const [pushingKey, setPushingKey] = useState<string | null>(null);
  const searchBoxRef = useRef<HTMLDivElement>(null);

  // Scheduled Feeds & Subscriptions
  const [feeds, setFeeds] = useState<FeedsPayload | null>(null);
  const [loadingFeeds, setLoadingFeeds] = useState(false);
  const [syncingFeeds, setSyncingFeeds] = useState(false);

  // Subscription Form
  const [subKeyword, setSubKeyword] = useState('');
  const [subMediaType, setSubMediaType] = useState<'movie' | 'tv'>('movie');
  const [subAutoDl, setSubAutoDl] = useState(true);
  const [subPreferSub, setSubPreferSub] = useState(true);
  const [subMinRes, setSubMinRes] = useState<'any' | '1080p' | '4k'>('1080p');
  const [savingSub, setSavingSub] = useState(false);
  const [actressFilter, setActressFilter] = useState('');

  // Private Adult Downloads
  const [adultDl, setAdultDl] = useState<AdultDownloadsResponse>({
    items: [],
    gdriveUpload: { totalSpeed: 0, activeCount: 0, queuedCount: 0, cacheBytes: 0, items: [] },
  });

  // Switch back to normal mode automatically if adult mode gets locked from header
  useEffect(() => {
    if (!adultUnlocked && mode === 'adult') {
      setMode('normal');
      setSearchResp(null);
      setSelectedSource('all');
    }
  }, [adultUnlocked, mode]);

  const loadFeeds = useCallback(
    async (targetMode: 'normal' | 'adult') => {
      if (targetMode === 'adult' && !adultUnlocked) return;
      setLoadingFeeds(true);
      try {
        const res = await api.getFeeds(targetMode);
        setFeeds(res);
      } catch (err) {
        onToast((err as Error).message, false);
      } finally {
        setLoadingFeeds(false);
      }
    },
    [adultUnlocked, onToast]
  );

  useEffect(() => {
    loadFeeds(mode);
  }, [mode, loadFeeds]);

  // Poll private adult downloads while in adult mode
  const loadAdultDownloads = useCallback(async () => {
    if (!adultUnlocked) return;
    try {
      const res = await api.getAdultDownloads();
      setAdultDl(res);
    } catch {
      // ignore transient poll error
    }
  }, [adultUnlocked]);

  useEffect(() => {
    if (mode !== 'adult' || !adultUnlocked) return;
    loadAdultDownloads();
    const timer = setInterval(loadAdultDownloads, 3000);
    return () => clearInterval(timer);
  }, [mode, adultUnlocked, loadAdultDownloads]);

  const handleSwitchMode = (target: 'normal' | 'adult') => {
    if (target === 'normal') {
      setMode('normal');
      setSelectedSource('all');
      setSearchResp(null);
      return;
    }
    if (adultUnlocked) {
      setMode('adult');
      setSelectedSource('all');
      setSearchResp(null);
    } else {
      setPinInput('');
      setPinConfirm('');
      setGateOpen(true);
    }
  };

  const handleUnlockSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!ageConfirmed) {
      onToast('请先勾选确认年满 18 周岁', false);
      return;
    }
    if (!adultPinConfigured && pinInput !== pinConfirm) {
      onToast('两次输入的密码不一致', false);
      return;
    }
    setGateSubmitting(true);
    try {
      if (!adultPinConfigured) {
        await api.setupAdultPin(pinInput);
        onAdultStateChange(true, true);
        onToast('成人模式访问密码已设置并解锁');
      } else {
        await api.unlockAdult(pinInput);
        onAdultStateChange(true, true);
        onToast('已进入 18+ 成人模式（关闭标签页将自动锁定）');
      }
      setGateOpen(false);
      setMode('adult');
      setSelectedSource('all');
      setSearchResp(null);
    } catch (err) {
      onToast((err as Error).message, false);
    } finally {
      setGateSubmitting(false);
    }
  };

  const handleLockAdult = async () => {
    await api.lockAdult();
    onAdultStateChange(false);
    setMode('normal');
    setSearchResp(null);
    setRevealedIds({});
    onToast('已退出并锁定成人模式');
  };

  const runSearch = async (qOverride?: string, fresh = false) => {
    const q = (qOverride !== undefined ? qOverride : searchQuery).trim();
    if (!q) {
      onToast(mode === 'adult' ? '请输入番号、女优名或关键词' : '请输入影视名称或关键词', false);
      return;
    }
    if (qOverride !== undefined) {
      setSearchQuery(q);
      searchBoxRef.current?.scrollIntoView({ behavior: 'smooth', block: 'start' });
    }
    setSearching(true);
    try {
      const res = await api.searchMagnets(q, selectedSource, mode, fresh);
      setSearchResp(res);
      if (res.total === 0) {
        onToast(`未找到与「${q}」强相关的磁力源`, false);
      }
    } catch (err) {
      onToast((err as Error).message, false);
    } finally {
      setSearching(false);
    }
  };

  const handleQuickAutoDownload = async (opts: {
    query: string;
    title?: string;
    mediaType?: 'movie' | 'tv' | 'adult';
    magnet?: string;
    client?: 'qb' | 'aria2';
    key: string;
  }) => {
    if (data.readOnly) return;
    setPushingKey(opts.key);
    try {
      const mType = mode === 'adult' ? 'adult' : opts.mediaType || targetMediaType;
      const res = await api.quickDownload({
        query: opts.query,
        title: opts.title || opts.query,
        mode,
        mediaType: mType,
        magnet: opts.magnet,
        client: opts.client || 'qb',
      });
      const qTag = [res.chosen.resolution, res.chosen.hasSub ? '中字' : ''].filter(Boolean).join(' ');
      const szTag = res.chosen.sizeBytes > 0 ? ` (${formatBytes(res.chosen.sizeBytes)})` : '';
      onToast(
        `已推送 ${res.client === 'qb' ? 'qBittorrent' : 'Aria2'}${qTag ? ` [${qTag}]` : ''}${szTag} → 完成后自动上传 ${res.targetDir}`
      );
      if (mode === 'adult') {
        setTimeout(loadAdultDownloads, 1200);
      }
    } catch (err) {
      onToast((err as Error).message, false);
    } finally {
      setPushingKey(null);
    }
  };

  const handleCopy = async (text: string, key: string, label = '已复制磁力链接') => {
    const ok = await copyToClipboard(text);
    if (ok) {
      setCopiedHash(key);
      onToast(label);
      setTimeout(() => setCopiedHash((prev) => (prev === key ? null : prev)), 1800);
    } else {
      onToast('复制失败，请手动长按复制', false);
    }
  };

  const handleManualSyncFeeds = async () => {
    setSyncingFeeds(true);
    try {
      const res = await api.refreshFeeds(mode);
      setFeeds(res);
      onToast(mode === 'adult' ? 'JAV 热榜与关注女优新作已同步更新' : '豆瓣热门影视榜单已同步更新');
    } catch (err) {
      onToast((err as Error).message, false);
    } finally {
      setSyncingFeeds(false);
    }
  };

  const handleIntervalChange = async (hours: number) => {
    try {
      await api.setScheduleInterval(hours);
      setFeeds((prev) => (prev ? { ...prev, intervalHours: hours } : prev));
      onToast(`定时自动更新周期已设为每 ${hours} 小时`);
    } catch (err) {
      onToast((err as Error).message, false);
    }
  };

  const handleAddSubscription = async (e: React.FormEvent) => {
    e.preventDefault();
    const kw = subKeyword.trim();
    if (!kw) return;
    setSavingSub(true);
    try {
      await api.upsertSubscription({
        keyword: kw,
        mode,
        mediaType: mode === 'adult' ? 'adult' : subMediaType,
        kind: mode === 'adult' ? 'actress' : 'keyword',
        autoDownload: subAutoDl,
        preferSub: subPreferSub,
        minResolution: subMinRes,
      });
      setSubKeyword('');
      onToast(`已添加定时追更: ${kw}${subAutoDl ? '（发现新资源将自动下载上传）' : ''}`);
      await loadFeeds(mode);
    } catch (err) {
      onToast((err as Error).message, false);
    } finally {
      setSavingSub(false);
    }
  };

  const handleToggleSubAuto = async (rule: SubscriptionRule) => {
    try {
      await api.upsertSubscription({
        ...rule,
        autoDownload: !rule.autoDownload,
      });
      onToast(
        `${rule.keyword}: 已${!rule.autoDownload ? '开启' : '关闭'}定时自动下载上传`
      );
      await loadFeeds(mode);
    } catch (err) {
      onToast((err as Error).message, false);
    }
  };

  const handleDeleteSub = async (rule: SubscriptionRule) => {
    if (!window.confirm(`确定移除「${rule.keyword}」的定时追踪吗？`)) return;
    try {
      await api.deleteSubscription(rule.id, mode);
      onToast(`已移除订阅: ${rule.keyword}`);
      await loadFeeds(mode);
    } catch (err) {
      onToast((err as Error).message, false);
    }
  };

  const handleAdultDlAction = async (
    source: 'qb' | 'aria2',
    action: 'pause' | 'resume' | 'delete' | 'delete_with_files',
    id: string
  ) => {
    try {
      await api.downloadAction(source, action, id);
      onToast('操作已执行');
      setTimeout(loadAdultDownloads, 600);
    } catch (err) {
      onToast((err as Error).message, false);
    }
  };

  const handleToggleLike = async (item: FeedItem, e: React.MouseEvent) => {
    e.stopPropagation();
    e.preventDefault();
    if (data.readOnly) return;
    try {
      const res = await api.toggleLike(item, mode);
      onToast(res.liked ? `🩷 已喜欢「${item.code || item.title.slice(0, 16)}」，将优先推荐同类作品` : '已取消喜欢');
      await loadFeeds(mode);
    } catch (err) {
      onToast((err as Error).message, false);
    }
  };

  const indexers = data.services.prowlarr.indexers.filter((i) => i.enabled);
  const seeded = searchResp?.results.filter((r) => r.seeders > 0) ?? [];
  const visibleResults = mode === 'normal' && seededOnly ? seeded : searchResp?.results ?? [];
  const sourcesList = mode === 'adult' ? ADULT_DEFAULT_SOURCES : NORMAL_DEFAULT_SOURCES;
  const sections = feeds?.sections || {};
  const likedItems = feeds?.likedItems || [];
  const likedSet = new Set(feeds?.likedIds || []);
  const subs = feeds?.subscriptions || [];
  const history = feeds?.history || [];

  const renderFeedCards = (list: FeedItem[], emptyMsg: string) => {
    if (loadingFeeds && list.length === 0) {
      return <div className="empty-state">正在同步最新榜单数据...</div>;
    }
    if (list.length === 0) {
      return (
        <div className="empty-state">
          <p>{emptyMsg}</p>
          <button
            type="button"
            className="btn btn-xs btn-primary"
            style={{ marginTop: 8 }}
            disabled={syncingFeeds}
            onClick={handleManualSyncFeeds}
          >
            <RefreshCw size={12} className={syncingFeeds ? 'spin' : ''} />
            {syncingFeeds ? '正在抓取...' : '立即抓取最新榜单'}
          </button>
        </div>
      );
    }

    return (
      <div className={`media-grid ${mode === 'adult' ? 'adult-grid' : ''}`}>
        {list.map((it) => {
          const isAdultCard = mode === 'adult' || it.mediaType === 'adult';
          const blurred = isAdultCard && nsfwBlur && !revealedIds[it.id];
          const searchKey = it.code || it.title;
          const quickKey = `quick-${it.id}`;
          const isLiked = Boolean(it.liked || likedSet.has(it.id));

          return (
            <div
              key={it.id}
              className={`media-card ${isAdultCard ? 'adult-card' : ''}`}
            >
              <div
                className={`media-poster ${blurred ? 'nsfw-shield' : ''}`}
                onClick={() => {
                  if (blurred) {
                    setRevealedIds((prev) => ({ ...prev, [it.id]: true }));
                  }
                }}
              >
                {it.coverUrl ? (
                  <img
                    src={it.coverUrl}
                    alt={it.title}
                    loading="lazy"
                    referrerPolicy="no-referrer"
                  />
                ) : (
                  <div style={{ padding: 12, textAlign: 'center', fontSize: 12 }}>
                    <Film size={26} style={{ marginBottom: 6, opacity: 0.6 }} />
                    <div>{it.code || it.title.slice(0, 18)}</div>
                  </div>
                )}

                {blurred && (
                  <div className="nsfw-overlay">
                    <Eye size={18} />
                    <span>18+ 防窥遮罩</span>
                    <small>点击查看封面</small>
                  </div>
                )}

                {it.badge && (
                  <span className={`badge media-poster-tag ${it.hasSub ? 'green' : isAdultCard ? 'red' : 'amber'}`}>
                    {it.badge}
                  </span>
                )}
                {it.rating && it.rating > 0 ? (
                  <span className="media-poster-rating">★ {it.rating.toFixed(1)}</span>
                ) : null}

                {!data.readOnly && (
                  <button
                    type="button"
                    className={`like-btn ${isLiked ? 'liked' : ''}`}
                    onClick={(e) => handleToggleLike(it, e)}
                    title={isLiked ? '取消喜欢' : '标记 🩷 喜欢并优先推荐同类'}
                    aria-label={isLiked ? '取消喜欢' : '喜欢'}
                  >
                    {isLiked ? '🩷' : '🤍'}
                  </button>
                )}
              </div>

              <div className="media-body" style={{ gap: 6, flex: 1, justifyContent: 'space-between' }}>
                <div>
                  {it.recommendReason && (
                    <div className="rec-reason-pill" title={it.recommendReason}>
                      {it.recommendReason}
                    </div>
                  )}
                  {it.code && (
                    <div
                      className="mono"
                      style={{
                        fontSize: 12,
                        fontWeight: 700,
                        color: '#f43f5e',
                        cursor: 'pointer',
                        display: 'inline-flex',
                        alignItems: 'center',
                        gap: 4,
                      }}
                      title="点击复制番号"
                      onClick={() => handleCopy(it.code!, `code-${it.id}`, `已复制番号 ${it.code}`)}
                    >
                      {it.code}
                      <Copy size={10} />
                    </div>
                  )}
                  <div
                    className="media-title"
                    title={it.origTitle ? `${it.title}\n日文原题: ${it.origTitle}` : it.title}
                    style={{
                      whiteSpace: 'normal',
                      display: '-webkit-box',
                      WebkitLineClamp: 2,
                      WebkitBoxOrient: 'vertical',
                      lineHeight: 1.4,
                    }}
                  >
                    {it.title}
                  </div>
                  <div className="media-sub mono" style={{ marginTop: 3 }}>
                    <span>{it.subTitle || it.date || (it.mediaType === 'tv' ? '剧集' : '电影')}</span>
                  </div>
                </div>

                <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 6, marginTop: 4 }}>
                  <button
                    type="button"
                    className="btn btn-xs"
                    onClick={() => {
                      if (!isAdultCard) {
                        setTargetMediaType(it.mediaType === 'tv' ? 'tv' : 'movie');
                      }
                      runSearch(searchKey, false);
                    }}
                  >
                    <Search size={11} /> 搜磁力
                  </button>

                  {!data.readOnly && (
                    <button
                      type="button"
                      className="btn btn-xs btn-primary"
                      disabled={pushingKey === quickKey}
                      onClick={() =>
                        handleQuickAutoDownload({
                          query: searchKey,
                          title: it.code ? `${it.code} ${it.title}` : it.title,
                          mediaType: it.mediaType,
                          magnet: it.directMagnet,
                          key: quickKey,
                        })
                      }
                      title="自动择优磁力推送 qBittorrent 并上传云盘"
                    >
                      <Zap size={11} />
                      {pushingKey === quickKey ? '搜推中' : '一键下载'}
                    </button>
                  )}
                </div>
              </div>
            </div>
          );
        })}
      </div>
    );
  };

  const renderSubscriptionsPanel = () => (
    <div className="stack-md">
      <div className="panel">
        <div className="panel-header">
          <h2 className="panel-title">
            <Bell size={16} color={mode === 'adult' ? '#f43f5e' : '#38bdf8'} />
            {mode === 'adult'
              ? '女优 / 番号定时追踪与自动下载（上传至 gdrive:Private/JAV/）'
              : '影视关键词定时追更与自动下载（上传至 gdrive:Movies 或 TV）'}
          </h2>
        </div>
        <div className="panel-body stack-md">
          {!data.readOnly && (
            <form onSubmit={handleAddSubscription} className="sub-form-grid">
              <input
                type="text"
                className="input"
                placeholder={
                  mode === 'adult'
                    ? '输入关注女优名或番号前缀（如 河北彩伽 / SONE）...'
                    : '输入想定时追更的电影或剧集关键词...'
                }
                value={subKeyword}
                onChange={(e) => setSubKeyword(e.target.value)}
                required
              />
              {mode === 'normal' && (
                <select
                  className="select"
                  value={subMediaType}
                  onChange={(e) => setSubMediaType(e.target.value as 'movie' | 'tv')}
                >
                  <option value="movie">电影 (gdrive:Movies)</option>
                  <option value="tv">剧集 (gdrive:TV)</option>
                </select>
              )}
              <select
                className="select"
                value={subMinRes}
                onChange={(e) => setSubMinRes(e.target.value as 'any' | '1080p' | '4k')}
              >
                <option value="1080p">最低 1080p 高清</option>
                <option value="4k">仅限 4K UHD</option>
                <option value="any">不限分辨率</option>
              </select>
              <label className="chip" style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                <input
                  type="checkbox"
                  checked={subPreferSub}
                  onChange={(e) => setSubPreferSub(e.target.checked)}
                />
                中字优先
              </label>
              <label className="chip" style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                <input
                  type="checkbox"
                  checked={subAutoDl}
                  onChange={(e) => setSubAutoDl(e.target.checked)}
                />
                定时自动下载上传
              </label>
              <button type="submit" className="btn btn-primary" disabled={savingSub}>
                <Plus size={14} /> {savingSub ? '保存中...' : '添加定时追踪'}
              </button>
            </form>
          )}

          <div className="list-rows">
            {subs.map((rule) => (
              <div key={rule.id} className="list-row">
                <div className="list-row-left" style={{ flex: 1 }}>
                  <span className={`badge ${rule.autoDownload ? 'green' : 'neutral'}`}>
                    {rule.autoDownload ? '自动下载开启' : '仅追踪榜单'}
                  </span>
                  <div style={{ minWidth: 0 }}>
                    <div className="list-row-title">{rule.keyword}</div>
                    <div className="list-row-sub mono">
                      画质 ≥ {rule.minResolution.toUpperCase()}
                      {rule.preferSub ? ' · 中字优先' : ''}
                      {rule.downloadedCnt > 0 ? ` · 已自动抓取 ${rule.downloadedCnt} 部` : ''}
                      {rule.lastCheckedAt
                        ? ` · 上次检查 ${new Date(rule.lastCheckedAt).toLocaleString('zh-CN', { hour12: false })}`
                        : ''}
                    </div>
                  </div>
                </div>
                <div className="list-row-actions">
                  <button
                    type="button"
                    className="btn btn-xs"
                    onClick={() => runSearch(rule.keyword, false)}
                  >
                    <Search size={12} /> 立即搜种
                  </button>
                  {!data.readOnly && (
                    <>
                      <button
                        type="button"
                        className={`btn btn-xs ${rule.autoDownload ? '' : 'btn-primary'}`}
                        onClick={() => handleToggleSubAuto(rule)}
                      >
                        {rule.autoDownload ? '暂停自动下' : '开启自动下'}
                      </button>
                      <button
                        type="button"
                        className="btn btn-xs btn-danger"
                        onClick={() => handleDeleteSub(rule)}
                      >
                        <Trash2 size={12} />
                      </button>
                    </>
                  )}
                </div>
              </div>
            ))}
            {subs.length === 0 && (
              <div className="empty-state">暂无定时追更规则，在上方添加后即可定时巡检并自动下载上传至 Google Drive</div>
            )}
          </div>
        </div>
      </div>

      {history.length > 0 && (
        <div className="panel">
          <div className="panel-header">
            <h2 className="panel-title">
              <Clock size={16} /> 定时自动下载与上传记录
            </h2>
            <span className="badge neutral">{history.length} 条</span>
          </div>
          <div className="panel-body">
            <div className="list-rows">
              {history.slice(0, 20).map((h, i) => (
                <div key={`${h.time}-${i}`} className="list-row">
                  <div className="list-row-left">
                    <span className="badge blue">{h.ruleName}</span>
                    <div>
                      <div className="list-row-title">{h.title}</div>
                      <div className="list-row-sub mono">
                        {new Date(h.time).toLocaleString('zh-CN', { hour12: false })}
                        {h.quality ? ` · ${h.quality}` : ''}
                        {h.sizeBytes > 0 ? ` · ${formatBytes(h.sizeBytes)}` : ''}
                        {` · 目标 ${h.targetDir}`}
                      </div>
                    </div>
                  </div>
                </div>
              ))}
            </div>
          </div>
        </div>
      )}
    </div>
  );

  const lastSyncLabel = feeds?.lastUpdatedAt
    ? new Date(feeds.lastUpdatedAt).toLocaleString('zh-CN', {
        month: '2-digit',
        day: '2-digit',
        hour: '2-digit',
        minute: '2-digit',
        hour12: false,
      })
    : '待首次同步';

  const actressWorks = (sections.actress_feed || []).filter(
    (it) => !actressFilter || (it.badge || '').includes(actressFilter) || (it.subTitle || '').includes(actressFilter)
  );

  return (
    <div className="stack-md">
      {/* Top Mode & Scheduled Update Bar */}
      <div className="panel">
        <div className="panel-header">
          <div className="chip-group">
            <button
              type="button"
              className={`chip ${mode === 'normal' ? 'active' : ''}`}
              onClick={() => handleSwitchMode('normal')}
            >
              <Film size={13} style={{ marginRight: 5, verticalAlign: -2 }} />
              影视档案馆 · 全网搜种 & 豆瓣热榜
            </button>

            <button
              type="button"
              className={`chip ${mode === 'adult' ? 'adult-active' : ''}`}
              onClick={() => handleSwitchMode('adult')}
            >
              {adultUnlocked ? (
                <Unlock size={13} style={{ marginRight: 5, verticalAlign: -2, color: '#f43f5e' }} />
              ) : (
                <Lock size={13} style={{ marginRight: 5, verticalAlign: -2 }} />
              )}
              18+ 成人模式 · JAV 档案馆
            </button>

            {adultUnlocked && (
              <>
                <button
                  type="button"
                  className="btn btn-xs"
                  onClick={() => {
                    setNsfwBlur((v) => !v);
                    setRevealedIds({});
                  }}
                  title="切换封面防窥毛玻璃遮罩"
                >
                  {nsfwBlur ? <EyeOff size={12} /> : <Eye size={12} />}
                  {nsfwBlur ? '防窥模糊: 开' : '防窥模糊: 关'}
                </button>
                <button
                  type="button"
                  className="btn btn-xs btn-danger"
                  onClick={handleLockAdult}
                >
                  <Lock size={12} /> 退出并锁定 18+
                </button>
              </>
            )}
          </div>

          <div className="chip-group">
            <span className="badge neutral mono" title={feeds?.nextUpdateAt ? `下次计划同步: ${new Date(feeds.nextUpdateAt).toLocaleString('zh-CN')}` : ''}>
              <Clock size={11} /> 同步于 {lastSyncLabel}
            </span>

            {!data.readOnly && (
              <select
                className="select"
                style={{ width: 'auto', padding: '4px 8px', fontSize: 12 }}
                value={feeds?.intervalHours || 6}
                onChange={(e) => handleIntervalChange(Number(e.target.value))}
                aria-label="定时更新周期"
              >
                <option value={2}>每 2 小时自动更新</option>
                <option value={6}>每 6 小时自动更新</option>
                <option value={12}>每 12 小时自动更新</option>
                <option value={24}>每 24 小时自动更新</option>
              </select>
            )}

            {!data.readOnly && (
              <button
                type="button"
                className="btn btn-xs"
                disabled={syncingFeeds || feeds?.updating}
                onClick={handleManualSyncFeeds}
              >
                <RefreshCw size={12} className={syncingFeeds || feeds?.updating ? 'spin' : ''} />
                {syncingFeeds || feeds?.updating ? '同步中...' : '立即同步榜单'}
              </button>
            )}
          </div>
        </div>
      </div>

      {/* Multi-Source Magnet Search & One-Click Auto Download/Upload */}
      <div ref={searchBoxRef} className={`panel ${mode === 'adult' ? 'adult-border' : ''}`}>
        <div className="panel-header">
          <h2 className="panel-title">
            <Search size={16} color={mode === 'adult' ? '#f43f5e' : '#38bdf8'} />
            {mode === 'adult'
              ? 'JAV 番号 / 女优多源磁力直搜（中字高清优先 · 独立上传至 gdrive:Private/JAV/）'
              : '多源磁力聚合搜索引擎（相关性 + 4K/1080p 画质 + 做种热度智能排序）'}
          </h2>
          {searchResp && (
            <button
              type="button"
              className="btn btn-xs"
              onClick={() => setSearchResp(null)}
            >
              清空结果
            </button>
          )}
        </div>

        <div className="panel-body stack-md">
          <form
            onSubmit={(e) => {
              e.preventDefault();
              runSearch(undefined, false);
            }}
            className="magnet-search-bar"
          >
            <input
              type="search"
              className="input"
              placeholder={
                mode === 'adult'
                  ? '输入番号（如 SNOS-525）、女优名或关键词...'
                  : '输入电影、剧集、动漫名称（如 沙丘2 / 绝命毒师 / Breaking Bad）...'
              }
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
            />

            <select
              className="select"
              style={{ width: 'auto', minWidth: 145 }}
              value={selectedSource}
              onChange={(e) => setSelectedSource(e.target.value)}
            >
              <option value="all">全部源并行聚合</option>
              {mode === 'normal' && indexers.length > 0 && (
                <optgroup label="Prowlarr 索引器">
                  {indexers.map((i) => (
                    <option key={i.id} value={`prowlarr:${i.id}`}>{i.name}</option>
                  ))}
                </optgroup>
              )}
              {sourcesList.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.label}
                </option>
              ))}
            </select>

            {mode === 'normal' && (
              <select
                className="select"
                style={{ width: 'auto', minWidth: 155 }}
                value={targetMediaType}
                onChange={(e) => setTargetMediaType(e.target.value as 'movie' | 'tv')}
                title="一键下载完成后自动上传的 Google Drive 目录"
              >
                <option value="movie">上传至 Movies (电影)</option>
                <option value="tv">上传至 TV (剧集)</option>
              </select>
            )}

            <button type="submit" className="btn btn-primary" disabled={searching}>
              <Search size={14} />
              {searching ? '聚合检索中...' : '搜磁力'}
            </button>

            {!data.readOnly && (
              <button
                type="button"
                className="btn"
                style={{
                  borderColor: mode === 'adult' ? 'rgba(244,63,94,0.45)' : 'rgba(16,185,129,0.45)',
                  color: mode === 'adult' ? '#fb7185' : '#34d399',
                }}
                disabled={searching || pushingKey === 'top-auto'}
                onClick={() =>
                  handleQuickAutoDownload({
                    query: searchQuery,
                    key: 'top-auto',
                  })
                }
                title="无需挑种，自动搜寻全网最优高清/中字磁力并推送下载+自动上传云盘"
              >
                <Zap size={14} />
                {pushingKey === 'top-auto' ? '自动择优中...' : '一键搜种并下载上传'}
              </button>
            )}
          </form>

          {searchResp && (
            <div className="stack-md">
              <div className="chip-group" style={{ fontSize: 12 }}>
                <span className="badge blue mono">
                  {searchResp.total} 条结果 · {searchResp.durationMs}ms
                  {searchResp.cached ? ' (缓存)' : ''}
                </span>
                {mode === 'normal' && (
                  <label className="chip" style={{ display: 'inline-flex', alignItems: 'center', gap: 5, cursor: 'pointer' }}>
                    <input type="checkbox" checked={seededOnly} onChange={(e) => setSeededOnly(e.target.checked)} />
                    只看有做种（{seeded.length}）
                  </label>
                )}
                {Object.entries(searchResp.sources).map(([id, meta]) => (
                  <span
                    key={id}
                    className={`badge ${!meta.ok ? 'red' : meta.count > 0 ? 'green' : 'neutral'} mono`}
                    title={meta.error || `原始 ${meta.rawCount} 条，匹配 ${meta.count} 条`}
                  >
                    {indexers.find((i) => `prowlarr:${i.id}` === id)?.name ?? id} · {meta.ok ? `${meta.count}条` : '超时/受限'}
                  </span>
                ))}
                <button
                  type="button"
                  className="btn btn-xs"
                  disabled={searching}
                  onClick={() => runSearch(searchResp.query, true)}
                >
                  <RefreshCw size={11} /> 强制刷新源
                </button>
              </div>

              {searchResp.results.length === 0 ? (
                <div className="empty-state">
                  未检索到与「{searchResp.query}」匹配的磁力链接，建议精简关键词或切换中英文/番号重试
                </div>
              ) : (
                <div className="list-rows">
                  {visibleResults.length === 0 && <div className="empty-state">暂无来源报告有人做种，取消筛选可查看全部结果</div>}
                  {visibleResults.map((r, idx) => {
                    const rowKey = r.infoHash || `${r.source}-${idx}`;
                    const link = r.magnet || r.downloadUrl || '';
                    const isCopied = copiedHash === rowKey;
                    const pushQbKey = `qb-${rowKey}`;
                    const pushArKey = `ar-${rowKey}`;

                    return (
                      <div key={rowKey} className="list-row" style={{ alignItems: 'flex-start' }}>
                        <div className="list-row-left" style={{ flex: 1, minWidth: 0 }}>
                          <div style={{ minWidth: 0, width: '100%' }}>
                            <div style={{ display: 'flex', flexWrap: 'wrap', gap: 5, marginBottom: 4 }}>
                              {r.hasSub && <span className="badge green">中字</span>}
                              {r.resolution && (
                                <span className={`badge ${r.resolution === '4K' ? 'amber' : 'blue'}`}>
                                  {r.resolution}
                                </span>
                              )}
                              {r.codecTag && <span className="badge neutral">{r.codecTag}</span>}
                              <span className="badge neutral">{r.sourceLabel}</span>
                            </div>

                            <div className="list-row-title" style={{ whiteSpace: 'normal', wordBreak: 'break-word' }}>
                              {r.titleZh || r.name}
                            </div>
                            {r.titleZh && r.titleZh !== r.name && (
                              <div className="list-row-sub mono" style={{ whiteSpace: 'normal', wordBreak: 'break-word', marginTop: 2 }}>
                                原名: {r.name}
                              </div>
                            )}

                            <div className="list-row-sub mono" style={{ marginTop: 3 }}>
                              {r.sizeBytes > 0 ? `大小 ${formatBytes(r.sizeBytes)}` : '大小未知'}
                              {r.seeders > 0 ? (
                                <>
                                  {' · 做种 '}
                                  <strong style={{ color: 'var(--green)' }}>↑{r.seeders}</strong>
                                </>
                              ) : r.seedsKnown ? ' · 0 做种' : ' · 做种未知'}
                              {r.added ? ` · ${r.added}` : ''}
                            </div>

                            {link && (
                              <div
                                className="mono magnet-preview"
                                title="点击复制磁力链接"
                                onClick={() => handleCopy(link, rowKey)}
                              >
                                {link}
                              </div>
                            )}
                          </div>
                        </div>

                        <div className="list-row-actions" style={{ flexShrink: 0 }}>
                          {link && (
                            <button
                              type="button"
                              className="btn btn-xs"
                              onClick={() => handleCopy(link, rowKey)}
                            >
                              {isCopied ? <Check size={12} color="var(--green)" /> : <Copy size={12} />}
                              {isCopied ? '已复制' : '复制磁力'}
                            </button>
                          )}
                          {!data.readOnly && link && (
                            <>
                              <button
                                type="button"
                                className="btn btn-xs btn-primary"
                                disabled={pushingKey === pushQbKey}
                                onClick={() =>
                                  handleQuickAutoDownload({
                                    query: searchResp.query,
                                    title: r.name,
                                    magnet: link,
                                    client: 'qb',
                                    key: pushQbKey,
                                  })
                                }
                              >
                                <Download size={12} />
                                {pushingKey === pushQbKey ? '推送中' : '下载并上传'}
                              </button>
                              <button
                                type="button"
                                className="btn btn-xs"
                                disabled={pushingKey === pushArKey}
                                onClick={() =>
                                  handleQuickAutoDownload({
                                    query: searchResp.query,
                                    title: r.name,
                                    magnet: link,
                                    client: 'aria2',
                                    key: pushArKey,
                                  })
                                }
                              >
                                Aria2
                              </button>
                            </>
                          )}
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
            </div>
          )}
        </div>
      </div>

      {/* Mode-Specific Scheduled Hot Feeds & Subscriptions */}
      {mode === 'normal' ? (
        <>
          <div className="panel">
            <div className="panel-header">
              <div className="chip-group">
                <button
                  type="button"
                  className={`chip ${normalTab === 'for_you' ? 'active' : ''}`}
                  onClick={() => setNormalTab('for_you')}
                >
                  🩷 猜你喜欢 ({(sections.for_you || []).length})
                </button>
                <button
                  type="button"
                  className={`chip ${normalTab === 'douban_movie' ? 'active' : ''}`}
                  onClick={() => setNormalTab('douban_movie')}
                >
                  <Flame size={12} style={{ marginRight: 4, verticalAlign: -1 }} />
                  豆瓣热门电影 ({(sections.douban_movie || []).length})
                </button>
                <button
                  type="button"
                  className={`chip ${normalTab === 'douban_tv' ? 'active' : ''}`}
                  onClick={() => setNormalTab('douban_tv')}
                >
                  <Tv size={12} style={{ marginRight: 4, verticalAlign: -1 }} />
                  豆瓣热门剧集 ({(sections.douban_tv || []).length})
                </button>
                <button
                  type="button"
                  className={`chip ${normalTab === 'douban_top' ? 'active' : ''}`}
                  onClick={() => setNormalTab('douban_top')}
                >
                  <Sparkles size={12} style={{ marginRight: 4, verticalAlign: -1 }} />
                  豆瓣高分口碑 ({(sections.douban_top || []).length})
                </button>
                <button
                  type="button"
                  className={`chip ${normalTab === 'liked' ? 'active' : ''}`}
                  onClick={() => setNormalTab('liked')}
                >
                  🩷 我的喜欢 ({likedItems.length})
                </button>
                <button
                  type="button"
                  className={`chip ${normalTab === 'subscriptions' ? 'active' : ''}`}
                  onClick={() => setNormalTab('subscriptions')}
                >
                  <Bell size={12} style={{ marginRight: 4, verticalAlign: -1 }} />
                  定时追更订阅 ({subs.length})
                </button>
              </div>
            </div>
          </div>

          {normalTab === 'subscriptions' ? (
            renderSubscriptionsPanel()
          ) : (
            <div className="panel">
              <div className="panel-body">
                {renderFeedCards(
                  normalTab === 'liked' ? likedItems : sections[normalTab] || [],
                  normalTab === 'liked'
                    ? '还没有点过 🩷 喜欢，点击卡片右下角 🤍 即可收藏并开启偏好优先推荐'
                    : '榜单尚未同步，点击右上角「立即同步榜单」拉取豆瓣实时热门影视'
                )}
              </div>
            </div>
          )}
        </>
      ) : (
        /* Adult Mode Tabs */
        <>
          <div className="panel adult-border">
            <div className="panel-header">
              <div className="chip-group">
                <button
                  type="button"
                  className={`chip ${adultTab === 'for_you' ? 'adult-active' : ''}`}
                  onClick={() => setAdultTab('for_you')}
                >
                  🩷 猜你喜欢 ({(sections.for_you || []).length})
                </button>
                <button
                  type="button"
                  className={`chip ${adultTab === 'javdb_weekly' ? 'adult-active' : ''}`}
                  onClick={() => setAdultTab('javdb_weekly')}
                >
                  <Flame size={12} style={{ marginRight: 4, verticalAlign: -1 }} />
                  JavDB 本周热榜 ({(sections.javdb_weekly || []).length})
                </button>
                <button
                  type="button"
                  className={`chip ${adultTab === 'javdb_daily' ? 'adult-active' : ''}`}
                  onClick={() => setAdultTab('javdb_daily')}
                >
                  <Zap size={12} style={{ marginRight: 4, verticalAlign: -1 }} />
                  JavDB 今日热榜 ({(sections.javdb_daily || []).length})
                </button>
                <button
                  type="button"
                  className={`chip ${adultTab === 'actress_feed' ? 'adult-active' : ''}`}
                  onClick={() => setAdultTab('actress_feed')}
                >
                  <Heart size={12} style={{ marginRight: 4, verticalAlign: -1 }} />
                  关注演员新作 ({(sections.actress_feed || []).length})
                </button>
                <button
                  type="button"
                  className={`chip ${adultTab === 'sukebei_latest' ? 'adult-active' : ''}`}
                  onClick={() => setAdultTab('sukebei_latest')}
                >
                  <Sparkles size={12} style={{ marginRight: 4, verticalAlign: -1 }} />
                  Sukebei 最新直推 ({(sections.sukebei_latest || []).length})
                </button>
                <button
                  type="button"
                  className={`chip ${adultTab === 'liked' ? 'adult-active' : ''}`}
                  onClick={() => setAdultTab('liked')}
                >
                  🩷 我的喜欢 ({likedItems.length})
                </button>
                <button
                  type="button"
                  className={`chip ${adultTab === 'subscriptions' ? 'adult-active' : ''}`}
                  onClick={() => setAdultTab('subscriptions')}
                >
                  <Bell size={12} style={{ marginRight: 4, verticalAlign: -1 }} />
                  关注管理 & 自动追更 ({subs.length})
                </button>
                <button
                  type="button"
                  className={`chip ${adultTab === 'private_dl' ? 'adult-active' : ''}`}
                  onClick={() => setAdultTab('private_dl')}
                >
                  <Download size={12} style={{ marginRight: 4, verticalAlign: -1 }} />
                  隐私下载/上传 ({adultDl.items.length + adultDl.gdriveUpload.items.length})
                </button>
              </div>
            </div>
          </div>

          {adultTab === 'subscriptions' ? (
            renderSubscriptionsPanel()
          ) : adultTab === 'private_dl' ? (
            <div className="panel adult-border">
              <div className="panel-header">
                <h2 className="panel-title">
                  <CloudUpload size={16} color="#f43f5e" />
                  隐私下载与 Google Drive 隔离上传队列 (gdrive:Private/JAV/)
                </h2>
                <span className="badge red">常规模式与家庭影院完全不可见</span>
              </div>
              <div className="panel-body stack-md">
                {adultDl.gdriveUpload.items.length > 0 && (
                  <div className="dl-list">
                    {adultDl.gdriveUpload.items.map((u, idx) => (
                      <div key={`up-${idx}`} className="dl-item">
                        <div className="dl-item-head">
                          <div className="dl-item-title-wrap">
                            <span className="badge green">上传云盘中</span>{' '}
                            <span className="dl-item-name">{u.name}</span>
                          </div>
                          <div className="dl-item-meta mono">
                            <span style={{ color: '#10b981' }}>{formatSpeed(u.speed)}</span>
                            <span>{u.progress.toFixed(1)}%</span>
                            {u.eta > 0 && <span>ETA {formatETA(u.eta)}</span>}
                          </div>
                        </div>
                        <div className="progress-track">
                          <div
                            className="progress-fill seeding"
                            style={{ width: `${Math.min(100, u.progress)}%` }}
                          />
                        </div>
                      </div>
                    ))}
                  </div>
                )}

                <div className="dl-list">
                  {adultDl.items.map((it) => (
                    <div key={`${it.source}-${it.id}`} className="dl-item">
                      <div className="dl-item-head">
                        <div className="dl-item-title-wrap">
                          <div className="dl-item-name">{it.name}</div>
                          <div className="dl-item-meta mono">
                            <span className="badge red">隐私隔离</span>
                            <span>
                              {formatBytes(it.completed)} / {formatBytes(it.size)} ({it.progress.toFixed(1)}%)
                            </span>
                            {it.dlSpeed > 0 && (
                              <span style={{ color: '#38bdf8' }}>↓ {formatSpeed(it.dlSpeed)}</span>
                            )}
                          </div>
                        </div>
                        {!data.readOnly && (
                          <div className="list-row-actions">
                            {it.state === 'paused' ? (
                              <button
                                type="button"
                                className="btn btn-xs"
                                onClick={() => handleAdultDlAction(it.source, 'resume', it.id)}
                              >
                                <Play size={12} />
                              </button>
                            ) : (
                              <button
                                type="button"
                                className="btn btn-xs"
                                onClick={() => handleAdultDlAction(it.source, 'pause', it.id)}
                              >
                                <Pause size={12} />
                              </button>
                            )}
                            <button
                              type="button"
                              className="btn btn-xs btn-danger"
                              onClick={() =>
                                handleAdultDlAction(
                                  it.source,
                                  it.source === 'qb' ? 'delete_with_files' : 'delete',
                                  it.id
                                )
                              }
                            >
                              <Trash2 size={12} />
                            </button>
                          </div>
                        )}
                      </div>
                      <div className="progress-track">
                        <div
                          className="progress-fill"
                          style={{ width: `${Math.min(100, it.progress)}%` }}
                        />
                      </div>
                    </div>
                  ))}
                  {adultDl.items.length === 0 && adultDl.gdriveUpload.items.length === 0 && (
                    <div className="empty-state">
                      当前暂无进行中的隐私下载任务；下载完成后将自动移动至 Google Drive 的 Private/JAV 目录并清理本地种子记录
                    </div>
                  )}
                </div>
              </div>
            </div>
          ) : (
            <div className="panel adult-border">
              {adultTab === 'actress_feed' && subs.length > 0 && (
                <div className="panel-header">
                  <div className="chip-group">
                    <button
                      type="button"
                      className={`chip ${actressFilter === '' ? 'adult-active' : ''}`}
                      onClick={() => setActressFilter('')}
                    >
                      全部关注 ({(sections.actress_feed || []).length})
                    </button>
                    {subs.map((s) => (
                      <button
                        key={s.id}
                        type="button"
                        className={`chip ${actressFilter === s.keyword ? 'adult-active' : ''}`}
                        onClick={() => setActressFilter(s.keyword)}
                      >
                        {s.keyword}
                      </button>
                    ))}
                  </div>
                </div>
              )}
              <div className="panel-body">
                {renderFeedCards(
                  adultTab === 'liked'
                    ? likedItems
                    : adultTab === 'actress_feed'
                      ? actressWorks
                      : sections[adultTab] || [],
                  adultTab === 'liked'
                    ? '还没有点过 🩷 喜欢，在任意作品封面右下角点击 🤍 即可收藏并开启根据 🩷 的智能优先推荐'
                    : '正在准备 JAV 榜单数据，点击右上角「立即同步榜单」即可拉取最新排行'
                )}
              </div>
            </div>
          )}
        </>
      )}

      {/* 18+ Adult Mode Verification & PIN Gate Modal */}
      {gateOpen && (
        <div className="modal-backdrop" onClick={() => setGateOpen(false)}>
          <div className="modal-box sm" onClick={(e) => e.stopPropagation()}>
            <div className="modal-head">
              <strong style={{ fontSize: 15, display: 'flex', alignItems: 'center', gap: 8 }}>
                <ShieldAlert size={18} color="#f43f5e" />
                18+ 成人模式安全门禁
              </strong>
              <button type="button" className="btn btn-icon btn-xs" onClick={() => setGateOpen(false)}>
                <X size={15} />
              </button>
            </div>
            <form className="modal-body stack-md" onSubmit={handleUnlockSubmit}>
              <div
                style={{
                  padding: '10px 12px',
                  borderRadius: 8,
                  background: 'rgba(244, 63, 94, 0.1)',
                  border: '1px solid rgba(244, 63, 94, 0.28)',
                  fontSize: 12.5,
                  color: '#fecdd3',
                  lineHeight: 1.55,
                }}
              >
                该专区包含仅限成人（18+）访问的 JAV 番号检索与定时榜单。开启后所有下载将自动隔离至{' '}
                <code className="mono">gdrive:Private/JAV/</code>，不会进入 Jellyfin 家庭库或家庭影院页；关闭当前浏览器标签页会自动重新上锁。
              </div>

              <label
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  gap: 8,
                  fontSize: 13,
                  cursor: 'pointer',
                }}
              >
                <input
                  type="checkbox"
                  checked={ageConfirmed}
                  onChange={(e) => setAgeConfirmed(e.target.checked)}
                />
                <span>我确认已年满 18 周岁，且处于私密浏览环境</span>
              </label>

              <div className="form-group" style={{ marginBottom: 0 }}>
                <label className="form-label">
                  {adultPinConfigured ? '输入成人模式访问密码 (PIN)' : '首次使用：请设置成人模式访问密码（4~32 位）'}
                </label>
                <input
                  type="password"
                  className="input"
                  autoFocus
                  required
                  minLength={4}
                  placeholder={adultPinConfigured ? '请输入访问密码...' : '设置访问密码（至少 4 位）...'}
                  value={pinInput}
                  onChange={(e) => setPinInput(e.target.value)}
                />
              </div>

              {!adultPinConfigured && (
                <div className="form-group" style={{ marginBottom: 0 }}>
                  <label className="form-label">再次确认访问密码</label>
                  <input
                    type="password"
                    className="input"
                    required
                    minLength={4}
                    placeholder="请再次输入相同密码..."
                    value={pinConfirm}
                    onChange={(e) => setPinConfirm(e.target.value)}
                  />
                </div>
              )}

              <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
                <button type="button" className="btn" onClick={() => setGateOpen(false)}>
                  取消
                </button>
                <button
                  type="submit"
                  className="btn btn-primary"
                  style={{ background: '#e11d48', borderColor: '#f43f5e' }}
                  disabled={gateSubmitting}
                >
                  {gateSubmitting ? '验证中...' : adultPinConfigured ? '验证并解锁' : '保存密码并进入'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}
