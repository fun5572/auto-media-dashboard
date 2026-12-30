import { useEffect, useMemo, useRef, useState } from 'react';
import { Check, Copy, Download, Film, Magnet, Plus, Search, Sparkles, Tv, X, Zap } from 'lucide-react';
import { api, copyToClipboard, formatBytes } from '../api';
import type {
  DashboardSnapshot,
  LookupResult,
  MagnetResult,
  ProwlarrSearchResult,
} from '../types';

interface Props {
  open: boolean;
  data: DashboardSnapshot;
  adultUnlocked?: boolean;
  onClose: () => void;
  onToast: (msg: string, ok?: boolean) => void;
}

type SearchMode = 'library' | 'lookup' | 'magnet' | 'prowlarr';

export function CommandSearch({ open, data, adultUnlocked = false, onClose, onToast }: Props) {
  const [mode, setMode] = useState<SearchMode>('lookup');
  const [query, setQuery] = useState('');
  const [loading, setLoading] = useState(false);
  const [lookupResults, setLookupResults] = useState<LookupResult[]>([]);
  const [magnetResults, setMagnetResults] = useState<MagnetResult[]>([]);
  const [prowlarrResults, setProwlarrResults] = useState<ProwlarrSearchResult[]>([]);
  const [addingKey, setAddingKey] = useState<string | null>(null);
  const [copiedKey, setCopiedKey] = useState<string | null>(null);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (open) {
      setTimeout(() => inputRef.current?.focus(), 30);
    }
  }, [open]);

  // Instant 0ms local library filter (only downloaded items)
  const downloadedLibrary = useMemo(
    () => data.library.filter((it) => it.hasFile || it.sizeOnDisk > 0),
    [data.library]
  );

  const localMatches = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return downloadedLibrary.slice(0, 12);
    return downloadedLibrary
      .filter((it) => it.title.toLowerCase().includes(q))
      .slice(0, 20);
  }, [downloadedLibrary, query]);

  if (!open) return null;

  const runRemoteSearch = async (e?: React.FormEvent) => {
    e?.preventDefault();
    const q = query.trim();
    if (!q || mode === 'library') return;

    setLoading(true);
    try {
      if (mode === 'lookup') {
        const res = await api.lookupMedia(q, 'all');
        setLookupResults(res || []);
      } else if (mode === 'magnet') {
        const res = await api.searchMagnets(q, 'all', adultUnlocked ? 'adult' : 'normal', false);
        setMagnetResults(res.results || []);
      } else if (mode === 'prowlarr') {
        const res = await api.searchProwlarr(q);
        setProwlarrResults(res || []);
      }
    } catch (err) {
      onToast((err as Error).message, false);
    } finally {
      setLoading(false);
    }
  };

  const handleAddMedia = async (item: LookupResult) => {
    const key = `${item.service}-${item.tmdbId || item.tvdbId}`;
    setAddingKey(key);
    try {
      if (item.service === 'radarr') {
        const prof = data.services.radarr.qualityProfiles[0]?.id || 1;
        const root = data.services.radarr.rootFolders[0]?.path || '/movies';
        await api.addMovie(item.raw, prof, root);
        onToast(`已将电影《${item.title}》添加到 Radarr 并开始搜种`);
      } else {
        const prof = data.services.sonarr.qualityProfiles[0]?.id || 1;
        const root = data.services.sonarr.rootFolders[0]?.path || '/tv';
        await api.addSeries(item.raw, prof, root);
        onToast(`已将剧集《${item.title}》加入 Sonarr 追踪`);
      }
    } catch (err) {
      onToast((err as Error).message, false);
    } finally {
      setAddingKey(null);
    }
  };

  const handlePushTorrent = async (r: ProwlarrSearchResult, target: 'qb' | 'aria2') => {
    const dlUrl = r.magnetUrl || r.downloadUrl;
    if (!dlUrl) {
      onToast('该资源无有效磁力/种子链接', false);
      return;
    }
    try {
      await api.addDownload(target, dlUrl);
      onToast(`已推送到 ${target === 'qb' ? 'qBittorrent' : 'Aria2'}: ${r.title.slice(0, 40)}...`);
    } catch (err) {
      onToast((err as Error).message, false);
    }
  };

  const handleCopyLink = async (r: ProwlarrSearchResult, key: string) => {
    const link = r.magnetUrl || r.downloadUrl;
    if (!link) {
      onToast('该资源无有效磁力/种子链接', false);
      return;
    }
    try {
      if (navigator.clipboard && window.isSecureContext) {
        await navigator.clipboard.writeText(link);
      } else {
        const ta = document.createElement('textarea');
        ta.value = link;
        ta.style.position = 'fixed';
        ta.style.opacity = '0';
        document.body.appendChild(ta);
        ta.focus();
        ta.select();
        document.execCommand('copy');
        document.body.removeChild(ta);
      }
      setCopiedKey(key);
      onToast(r.magnetUrl ? '已复制磁力链接' : '已复制种子链接');
      setTimeout(() => setCopiedKey((prev) => (prev === key ? null : prev)), 1800);
    } catch {
      onToast('复制失败，请手动选中链接复制', false);
    }
  };

  return (
    <div className="modal-backdrop" onClick={onClose}>
      <div className="modal-box" onClick={(e) => e.stopPropagation()}>
        <div className="modal-head">
          <div className="chip-group">
            <button
              type="button"
              className={`chip ${mode === 'lookup' ? 'active' : ''}`}
              onClick={() => setMode('lookup')}
            >
              <Sparkles size={12} style={{ marginRight: 4, verticalAlign: -1 }} />
              追剧 / 搜片入库
            </button>
            <button
              type="button"
              className={`chip ${mode === 'magnet' ? 'active' : ''}`}
              onClick={() => setMode('magnet')}
            >
              <Magnet size={12} style={{ marginRight: 4, verticalAlign: -1 }} />
              全网多源搜磁力{adultUnlocked ? ' (含18+)' : ''}
            </button>
            <button
              type="button"
              className={`chip ${mode === 'prowlarr' ? 'active' : ''}`}
              onClick={() => setMode('prowlarr')}
            >
              <Search size={12} style={{ marginRight: 4, verticalAlign: -1 }} />
              Prowlarr 索引器
            </button>
            <button
              type="button"
              className={`chip ${mode === 'library' ? 'active' : ''}`}
              onClick={() => setMode('library')}
            >
              本地媒体库 ({downloadedLibrary.length})
            </button>
          </div>

          <button type="button" className="btn btn-icon btn-xs" onClick={onClose}>
            <X size={15} />
          </button>
        </div>

        <div className="modal-body stack-md">
          <form onSubmit={runRemoteSearch} style={{ display: 'flex', gap: 8 }}>
            <input
              ref={inputRef}
              type="text"
              className="input"
              placeholder={
                mode === 'lookup'
                  ? '输入电影或剧集名称（支持中英文 / IMDb / TMDB），回车查找...'
                  : mode === 'magnet'
                    ? adultUnlocked
                      ? '输入番号、女优或影视名，并行检索 JavDB / Sukebei / 无极磁链 / BTDigg...'
                      : '输入影视名，并行检索 无极磁链 / BTDigg / PirateBay / Solid / Nyaa / 磁力熊 / Prowlarr...'
                  : mode === 'prowlarr'
                    ? '输入关键词实时搜索所有 Prowlarr 索引器，回车搜索...'
                    : '实时过滤本地已追踪电影与剧集...'
              }
              value={query}
              onChange={(e) => setQuery(e.target.value)}
            />
            {mode !== 'library' && (
              <button type="submit" className="btn btn-primary" disabled={loading}>
                {loading ? '搜索中...' : '搜索'}
              </button>
            )}
          </form>

          {mode === 'library' && (
            <div className="list-rows">
              {localMatches.map((m) => (
                <div key={`${m.service}-${m.id}`} className="list-row">
                  <div className="list-row-left">
                    {m.service === 'radarr' ? <Film size={15} color="#f59e0b" /> : <Tv size={15} color="#38bdf8" />}
                    <div>
                      <div className="list-row-title">
                        {m.title} ({m.year})
                      </div>
                      <div className="list-row-sub mono">
                        {m.service === 'radarr' ? '电影' : `剧集 · ${m.episodes || ''}`}
                        {m.sizeOnDisk > 0 ? ` · ${formatBytes(m.sizeOnDisk)}` : ''}
                      </div>
                    </div>
                  </div>
                  <span className={`badge ${m.hasFile ? 'green' : 'amber'}`}>
                    {m.hasFile ? '已下载' : '等待中'}
                  </span>
                </div>
              ))}
              {localMatches.length === 0 && (
                <div className="empty-state">本地媒体库无匹配项，可切换到“追剧 / 搜片一键入库”</div>
              )}
            </div>
          )}

          {mode === 'lookup' && (
            <div className="list-rows">
              {lookupResults.map((it, idx) => {
                const key = `${it.service}-${it.tmdbId || it.tvdbId || idx}`;
                return (
                  <div key={key} className="list-row" style={{ alignItems: 'flex-start' }}>
                    <div className="list-row-left" style={{ alignItems: 'flex-start', flex: 1 }}>
                      {it.posterUrl ? (
                        <img
                          src={it.posterUrl}
                          alt={it.title}
                          style={{ width: 44, height: 66, objectFit: 'cover', borderRadius: 6, flexShrink: 0 }}
                        />
                      ) : (
                        <div
                          style={{
                            width: 44,
                            height: 66,
                            borderRadius: 6,
                            background: 'var(--bg-input)',
                            display: 'grid',
                            placeItems: 'center',
                            flexShrink: 0,
                          }}
                        >
                          {it.service === 'radarr' ? <Film size={16} /> : <Tv size={16} />}
                        </div>
                      )}
                      <div style={{ minWidth: 0 }}>
                        <div className="list-row-title">
                          {it.title} ({it.year || '未知'})
                          <span
                            className={`badge ${it.service === 'radarr' ? 'amber' : 'blue'}`}
                            style={{ marginLeft: 8 }}
                          >
                            {it.service === 'radarr' ? '电影 · Radarr' : '剧集 · Sonarr'}
                          </span>
                          {it.rating ? (
                            <span className="badge neutral" style={{ marginLeft: 6 }}>
                              ★ {it.rating.toFixed(1)}
                            </span>
                          ) : null}
                        </div>
                        <div
                          style={{
                            fontSize: 12,
                            color: 'var(--text-secondary)',
                            marginTop: 4,
                            display: '-webkit-box',
                            WebkitLineClamp: 2,
                            WebkitBoxOrient: 'vertical',
                            overflow: 'hidden',
                          }}
                        >
                          {it.overview || '暂无简介'}
                        </div>
                      </div>
                    </div>

                    <div className="list-row-actions">
                      {it.inLibrary ? (
                        <span className="badge green">已在库中</span>
                      ) : (
                        !data.readOnly && (
                          <button
                            type="button"
                            className="btn btn-xs btn-primary"
                            disabled={addingKey === key}
                            onClick={() => handleAddMedia(it)}
                          >
                            <Plus size={12} />
                            {addingKey === key ? '添加中...' : '添加并搜种'}
                          </button>
                        )
                      )}
                    </div>
                  </div>
                );
              })}
              {!loading && lookupResults.length === 0 && (
                <div className="empty-state">
                  输入影片或剧集名称按回车，将同时查询 Radarr 与 Sonarr 元数据库并支持一键添加下载
                </div>
              )}
            </div>
          )}

          {mode === 'magnet' && (
            <div className="list-rows">
              {magnetResults.map((r, idx) => {
                const rowKey = `mag-${r.infoHash || idx}`;
                const link = r.magnet || r.downloadUrl || '';
                const isCopied = copiedKey === rowKey;
                return (
                  <div key={rowKey} className="list-row" style={{ alignItems: 'flex-start' }}>
                    <div className="list-row-left" style={{ flex: 1, minWidth: 0 }}>
                      <div style={{ minWidth: 0, width: '100%' }}>
                        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 5, marginBottom: 4 }}>
                          {r.hasSub && <span className="badge green">中字</span>}
                          {r.resolution && <span className="badge blue">{r.resolution}</span>}
                          {r.codecTag && <span className="badge neutral">{r.codecTag}</span>}
                          <span className="badge neutral">{r.sourceLabel}</span>
                        </div>
                        <div className="list-row-title">{r.titleZh || r.name}</div>
                        {r.titleZh && r.titleZh !== r.name && (
                          <div className="list-row-sub mono">{r.name}</div>
                        )}
                        <div className="list-row-sub mono">
                          {r.sizeBytes > 0 ? `大小 ${formatBytes(r.sizeBytes)}` : '大小未知'}
                          {r.seeders > 0 ? ` · 做种 ↑${r.seeders}` : r.seedsKnown ? ' · 0 做种' : ' · 做种未知'}
                          {r.added ? ` · ${r.added}` : ''}
                        </div>
                      </div>
                    </div>
                    <div className="list-row-actions" style={{ flexShrink: 0 }}>
                      {link && (
                        <button
                          type="button"
                          className="btn btn-xs"
                          onClick={async () => {
                            if (await copyToClipboard(link)) {
                              setCopiedKey(rowKey);
                              onToast('已复制磁力链接');
                              setTimeout(() => setCopiedKey(null), 1800);
                            }
                          }}
                        >
                          {isCopied ? <Check size={12} color="var(--green)" /> : <Copy size={12} />}
                          {isCopied ? '已复制' : '复制磁力'}
                        </button>
                      )}
                      {!data.readOnly && link && (
                        <button
                          type="button"
                          className="btn btn-xs btn-primary"
                          onClick={async () => {
                            try {
                              const res = await api.quickDownload({
                                query,
                                title: r.name,
                                mode: adultUnlocked ? 'adult' : 'normal',
                                magnet: link,
                                client: 'qb',
                              });
                              onToast(`已推送下载 → 完成后自动上传至 ${res.targetDir}`);
                            } catch (err) {
                              onToast((err as Error).message, false);
                            }
                          }}
                        >
                          <Zap size={12} /> 下载并上传
                        </button>
                      )}
                    </div>
                  </div>
                );
              })}
              {!loading && magnetResults.length === 0 && (
                <div className="empty-state">
                  输入关键词回车即可多源并行搜磁力，按清晰度与相关性优先排序，支持一键推送下载并自动上传 Google Drive
                </div>
              )}
            </div>
          )}

          {mode === 'prowlarr' && (
            <div className="list-rows">
              {prowlarrResults.map((r, idx) => {
                const rowKey = `${r.guid || r.title}-${idx}`;
                const link = r.magnetUrl || r.downloadUrl;
                const isMagnet = Boolean(r.magnetUrl);
                const isCopied = copiedKey === rowKey;
                return (
                  <div key={rowKey} className="list-row" style={{ alignItems: 'flex-start' }}>
                    <div className="list-row-left" style={{ flex: 1, minWidth: 0 }}>
                      <div style={{ minWidth: 0, width: '100%' }}>
                        <div className="list-row-title">{r.title}</div>
                        <div className="list-row-sub mono">
                          <span className="badge neutral" style={{ marginRight: 6 }}>{r.indexer}</span>
                          大小 {formatBytes(r.size)} · 做种 <strong style={{ color: 'var(--green)' }}>{r.seeders ?? '未知'}</strong> / 下载 {r.leechers}
                        </div>
                        {link && (
                          <div
                            className="mono"
                            title={link}
                            onClick={() => handleCopyLink(r, rowKey)}
                            style={{
                              marginTop: 6,
                              padding: '4px 8px',
                              borderRadius: 6,
                              background: 'var(--bg-input)',
                              border: '1px solid var(--border)',
                              fontSize: 11,
                              color: 'var(--text-secondary)',
                              whiteSpace: 'nowrap',
                              overflow: 'hidden',
                              textOverflow: 'ellipsis',
                              cursor: 'pointer',
                              userSelect: 'all',
                            }}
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
                          onClick={() => handleCopyLink(r, rowKey)}
                          title={isMagnet ? '复制磁力链接' : '复制种子链接'}
                        >
                          {isCopied ? <Check size={12} color="var(--green)" /> : <Copy size={12} />}
                          {isCopied ? '已复制' : isMagnet ? '复制磁力' : '复制链接'}
                        </button>
                      )}
                      {!data.readOnly && (
                        <>
                          <button
                            type="button"
                            className="btn btn-xs btn-primary"
                            onClick={() => handlePushTorrent(r, 'qb')}
                          >
                            <Download size={12} /> 推到 qB
                          </button>
                          <button
                            type="button"
                            className="btn btn-xs"
                            onClick={() => handlePushTorrent(r, 'aria2')}
                          >
                            Aria2
                          </button>
                        </>
                      )}
                    </div>
                  </div>
                );
              })}
              {!loading && prowlarrResults.length === 0 && (
                <div className="empty-state">
                  输入关键词按回车，直接聚合搜索 Prowlarr 全部索引器，支持查看/复制磁力或一键推送至下载器
                </div>
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
