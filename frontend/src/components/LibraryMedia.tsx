import { useMemo, useState } from 'react';
import { Film, PlayCircle, Tv } from 'lucide-react';
import { formatBytes } from '../api';
import type { DashboardSnapshot } from '../types';

interface Props {
  data: DashboardSnapshot;
  hostIp: string;
}

export function LibraryMedia({ data, hostIp }: Props) {
  const [filter, setFilter] = useState<'all' | 'radarr' | 'sonarr'>('all');
  const [q, setQ] = useState('');

  const { jellyfin } = data.services;
  const proto = window.location.protocol === 'https:' ? 'https' : 'http';
  const jellyfinUrl = `${proto}://${hostIp}:${jellyfin.externalPort || 8096}`;

  const downloadedLibrary = useMemo(
    () => data.library.filter((it) => it.hasFile || it.sizeOnDisk > 0),
    [data.library]
  );

  const items = useMemo(() => {
    const kw = q.trim().toLowerCase();
    return downloadedLibrary
      .filter((it) => {
        if (kw && !it.title.toLowerCase().includes(kw)) return false;
        if (filter === 'radarr') return it.service === 'radarr';
        if (filter === 'sonarr') return it.service === 'sonarr';
        return true;
      });
  }, [downloadedLibrary, filter, q]);

  return (
    <div className="stack-md">
      {jellyfin.configured && <div className="panel">
        <div className="panel-header">
          <h2 className="panel-title">
            <PlayCircle size={16} color="var(--accent)" />
            Jellyfin 播放与媒体库概览
          </h2>
          <a href={jellyfinUrl} target="_blank" rel="noreferrer" className="btn btn-xs btn-primary">
            进入 Jellyfin 影院
          </a>
        </div>
        <div className="panel-body stack-md">
          {jellyfin.sessions.length > 0 ? (
            <div className="list-rows">
              {jellyfin.sessions.map((s) => (
                <div key={s.id} className="list-row">
                  <div className="list-row-left" style={{ flex: 1 }}>
                    <span className="badge green">{s.isPaused ? '已暂停' : '播放中'}</span>
                    <div style={{ minWidth: 0, flex: 1 }}>
                      <div className="list-row-title">{s.nowPlaying}</div>
                      <div className="list-row-sub mono">
                        {s.userName} · {s.client} ({s.deviceName}) · {s.playMethod} · {s.progressPct.toFixed(1)}%
                      </div>
                    </div>
                  </div>
                  <div style={{ width: 120 }}>
                    <div className="progress-track">
                      <div className="progress-fill" style={{ width: `${s.progressPct}%` }} />
                    </div>
                  </div>
                </div>
              ))}
            </div>
          ) : (
            <div style={{ fontSize: 13, color: 'var(--text-secondary)' }}>
              {jellyfin.online
                ? jellyfin.hasKey
                  ? `当前无活跃播放会话 · 电影 ${jellyfin.movieCount} 部 · 剧集 ${jellyfin.seriesCount} 部 (${jellyfin.episodeCount} 集)`
                  : `Jellyfin 在线 (${jellyfin.serverName} v${jellyfin.version}) — 在 .env 中配置 HOMEPAGE_VAR_JELLYFIN_KEY 可查看实时播放会话与最近入库`
                : 'Jellyfin 当前离线或未连接'}
            </div>
          )}
        </div>
      </div>}

      {/* Managed titles and verified manual uploads */}
      <div className="panel">
        <div className="panel-header">
          <div className="filter-bar" style={{ width: '100%' }}>
            <div className="chip-group">
              <button
                type="button"
                className={`chip ${filter === 'all' ? 'active' : ''}`}
                onClick={() => setFilter('all')}
              >
                全部已下载 ({downloadedLibrary.length})
              </button>
              <button
                type="button"
                className={`chip ${filter === 'radarr' ? 'active' : ''}`}
                onClick={() => setFilter('radarr')}
              >
                电影
              </button>
              <button
                type="button"
                className={`chip ${filter === 'sonarr' ? 'active' : ''}`}
                onClick={() => setFilter('sonarr')}
              >
                剧集
              </button>
            </div>
            <input
              type="text"
              className="input"
              style={{ maxWidth: 240, padding: '6px 10px', fontSize: 12.5 }}
              placeholder="瞬时过滤媒体库..."
              value={q}
              onChange={(e) => setQ(e.target.value)}
            />
          </div>
        </div>
        <div className="panel-body">
          <div className="media-grid">
            {items.map((it) => {
              const watchUrl = it.jellyfinId
                ? `${jellyfinUrl}/web/index.html#!/details?id=${encodeURIComponent(it.jellyfinId)}`
                : `${jellyfinUrl}/web/index.html#!/search.html?query=${encodeURIComponent(it.title)}`;
              return (
                <a
                  key={`${it.service}-${it.id}`}
                  href={jellyfin.configured ? watchUrl : undefined}
                  target="_blank"
                  rel="noreferrer"
                  className="media-card"
                  title={jellyfin.configured ? `在 Jellyfin 中观看《${it.title}》` : it.title}
                  style={{ textDecoration: 'none', color: 'inherit', cursor: jellyfin.configured ? 'pointer' : 'default' }}
                >
                  <div className="media-poster">
                    {it.posterUrl ? (
                      <img src={it.posterUrl} alt={it.title} loading="lazy" />
                    ) : it.service === 'radarr' ? (
                      <Film size={28} />
                    ) : (
                      <Tv size={28} />
                    )}
                    <span className={`badge media-poster-tag ${it.service === 'radarr' ? 'amber' : 'blue'}`}>
                      {it.status === 'manual' ? '手动入库 · ' : ''}{it.service === 'radarr' ? '电影' : '剧集'}
                    </span>
                    {it.rating ? (
                      <span className="media-poster-rating">★ {it.rating.toFixed(1)}</span>
                    ) : null}
                  </div>
                  <div className="media-body">
                    <div className="media-title" title={it.title}>
                      {it.title}
                    </div>
                    <div className="media-sub mono">
                      <span>{it.year || '--'}</span>
                      <span>
                        {it.episodes
                          ? it.episodes
                          : it.sizeOnDisk > 0
                            ? formatBytes(it.sizeOnDisk)
                            : '已入库'}
                      </span>
                    </div>
                  </div>
                </a>
              );
            })}
          </div>
          {items.length === 0 && <div className="empty-state">暂无匹配的影视项目</div>}
        </div>
      </div>
    </div>
  );
}
