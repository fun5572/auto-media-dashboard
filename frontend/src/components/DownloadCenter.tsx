import { useMemo, useState } from 'react';
import {
  ArrowDown,
  ArrowUp,
  CloudUpload,
  Pause,
  Play,
  Plus,
  RefreshCw,
  Trash2,
} from 'lucide-react';
import { api, formatBytes, formatETA, formatSpeed } from '../api';
import type { DashboardSnapshot, SpeedPoint } from '../types';

interface Props {
  initialSource?: 'all' | 'aria2';
  data: DashboardSnapshot;
  onOpenAddDownload: () => void;
  onToast: (msg: string, ok?: boolean) => void;
}

type FilterKey = 'all' | 'downloading' | 'seeding' | 'paused' | 'qb' | 'aria2';

function SpeedSparkline({ points }: { points: SpeedPoint[] }) {
  const width = 640;
  const height = 74;
  if (!points || points.length < 2) {
    return (
      <div style={{ height, display: 'grid', placeItems: 'center', color: 'var(--text-muted)', fontSize: 12 }}>
        正在采集实时速率曲线...
      </div>
    );
  }

  const maxVal = Math.max(
    1024 * 100,
    ...points.map((p) => Math.max(p.dl, p.ul))
  );

  const buildPath = (pick: (p: SpeedPoint) => number) =>
    points
      .map((p, idx) => {
        const x = (idx / (points.length - 1)) * width;
        const y = height - 6 - (pick(p) / maxVal) * (height - 14);
        return `${idx === 0 ? 'M' : 'L'}${x.toFixed(1)},${y.toFixed(1)}`;
      })
      .join(' ');

  const dlPath = buildPath((p) => p.dl);
  const ulPath = buildPath((p) => p.ul);
  const dlArea = `${dlPath} L${width},${height} L0,${height} Z`;

  return (
    <svg
      viewBox={`0 0 ${width} ${height}`}
      preserveAspectRatio="none"
      style={{ width: '100%', height: 74, display: 'block' }}
    >
      <defs>
        <linearGradient id="dlAreaGrad" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stopColor="#38bdf8" stopOpacity="0.28" />
          <stop offset="100%" stopColor="#38bdf8" stopOpacity="0.01" />
        </linearGradient>
      </defs>
      <path d={dlArea} fill="url(#dlAreaGrad)" />
      <path d={dlPath} fill="none" stroke="#38bdf8" strokeWidth="2" strokeLinecap="round" />
      <path d={ulPath} fill="none" stroke="#10b981" strokeWidth="1.5" strokeDasharray="4 3" />
    </svg>
  );
}

export function DownloadCenter({ data, onOpenAddDownload, onToast, initialSource = 'all' }: Props) {
  const [filter, setFilter] = useState<FilterKey>(initialSource);
  const [query, setQuery] = useState('');
  const [busyId, setBusyId] = useState<string | null>(null);

  const items = useMemo(() => {
    const q = query.trim().toLowerCase();
    return data.downloads.items.filter((it) => {
      if (q && !it.name.toLowerCase().includes(q)) return false;
      if (filter === 'qb' || filter === 'aria2') return it.source === filter;
      if (filter === 'downloading') return it.state === 'downloading' || it.state === 'queued';
      if (filter === 'seeding') return it.state === 'seeding' || it.state === 'completed';
      if (filter === 'paused') return it.state === 'paused' || it.state === 'error';
      return true;
    });
  }, [data.downloads.items, filter, query]);

  const handleAction = async (
    source: 'qb' | 'aria2',
    action: 'pause' | 'resume' | 'delete' | 'delete_with_files' | 'recheck' | 'pause_all' | 'resume_all',
    id = '',
    confirmText?: string
  ) => {
    if (confirmText && !window.confirm(confirmText)) return;
    setBusyId(`${source}:${id}:${action}`);
    try {
      await api.downloadAction(source, action, id);
      onToast('操作已下发');
    } catch (e) {
      onToast((e as Error).message, false);
    } finally {
      setBusyId(null);
    }
  };

  const handleQueueRemove = async (service: 'radarr' | 'sonarr', id: number, blocklist: boolean) => {
    const msg = blocklist ? '移除并拉黑该发布（将自动重新搜种）？' : '确认从入库队列中移除该任务？';
    if (!window.confirm(msg)) return;
    try {
      await api.removeQueueItem(service, id, blocklist);
      onToast(blocklist ? '已移除并加入黑名单' : '已从队列移除');
    } catch (e) {
      onToast((e as Error).message, false);
    }
  };

  return (
    <div className="stack-md">
      {/* Live Throughput Sparkline */}
      <div className="sparkline-box">
        <div className="sparkline-head">
          <div className="sparkline-stats">
            <div className="spark-stat">
              <ArrowDown size={15} color="#38bdf8" />
              <span style={{ color: 'var(--text-secondary)' }}>总下载</span>
              <strong className="mono" style={{ fontSize: 16, color: '#38bdf8' }}>
                {formatSpeed(data.downloads.totalDlSpeed)}
              </strong>
            </div>
            <div className="spark-stat">
              <ArrowUp size={15} color="#10b981" />
              <span style={{ color: 'var(--text-secondary)' }}>总上传</span>
              <strong className="mono" style={{ fontSize: 16, color: '#10b981' }}>
                {formatSpeed(data.downloads.totalUlSpeed)}
              </strong>
            </div>
          </div>

          {!data.readOnly && (
            <div className="chip-group">
              <button type="button" className="btn btn-xs btn-primary" onClick={onOpenAddDownload}>
                <Plus size={12} /> 新建下载
              </button>
              <button
                type="button"
                className="btn btn-xs"
                onClick={() => handleAction('qb', 'resume_all')}
              >
                <Play size={12} /> 全部恢复 (qB)
              </button>
              <button
                type="button"
                className="btn btn-xs"
                onClick={() => handleAction('qb', 'pause_all')}
              >
                <Pause size={12} /> 全部暂停 (qB)
              </button>
            </div>
          )}
        </div>
        <SpeedSparkline points={data.downloads.speedHistory} />
      </div>

      {/* Google Drive Real-Time Upload Queue */}
      {(() => {
        const gd = data.downloads.gdriveUpload;
        const activeItems = gd?.items || [];
        const hasActivity = (gd?.activeCount || 0) > 0 || (gd?.queuedCount || 0) > 0 || activeItems.length > 0;
        return (
          <div className="panel">
            <div className="panel-header">
              <h2 className="panel-title">
                <CloudUpload size={16} color="#10b981" />
                Google Drive 实时上传队列
              </h2>
              <div className="chip-group">
                <span className={`badge ${hasActivity ? 'green' : 'neutral'} mono`}>
                  上传速率 {formatSpeed(gd?.totalSpeed || 0)}
                </span>
                <span className="badge blue mono">
                  上传中 {gd?.activeCount || 0}
                </span>
                <span className="badge amber mono">
                  待上传 {gd?.queuedCount || 0}
                </span>
                {(gd?.cacheBytes || 0) > 0 && (
                  <span className="badge neutral mono">
                    缓存 {formatBytes(gd?.cacheBytes || 0)}
                  </span>
                )}
              </div>
            </div>
            <div className="panel-body">
              {activeItems.length > 0 ? (
                <div className="dl-list">
                  {activeItems.map((u, idx) => (
                    <div key={`${u.source}-${u.name}-${idx}`} className="dl-item">
                      <div className="dl-item-head">
                        <div className="dl-item-title-wrap">
                          <span className={`badge ${u.source === 'rclone-mount' ? 'blue' : 'green'}`}>
                            {u.source === 'rclone-mount' ? 'Mount' : 'Move'}
                          </span>
                          <span className="dl-item-name" title={u.name}>
                            {u.name}
                          </span>
                        </div>
                        <div className="dl-item-meta mono">
                          <span style={{ color: '#10b981', fontWeight: 600 }}>
                            {formatSpeed(u.speed)}
                          </span>
                          <span>{u.progress.toFixed(1)}%</span>
                          {u.size > 0 && (
                            <span>
                              {formatBytes(u.bytes)} / {formatBytes(u.size)}
                            </span>
                          )}
                          {u.eta > 0 && <span>ETA {formatETA(u.eta)}</span>}
                        </div>
                      </div>
                      <div className="progress-track">
                        <div
                          className="progress-fill"
                          style={{
                            width: `${Math.min(100, Math.max(0, u.progress))}%`,
                            background: 'linear-gradient(90deg, #10b981, #34d399)',
                          }}
                        />
                      </div>
                    </div>
                  ))}
                </div>
              ) : (
                <div className="empty-state" style={{ padding: '16px 12px' }}>
                  {(gd?.queuedCount || 0) > 0
                    ? `有 ${gd?.queuedCount} 个文件排队等待上传至 Google Drive...`
                    : '当前无正在上传至 Google Drive 的任务'}
                </div>
              )}
            </div>
          </div>
        );
      })()}

      {/* Unified Download Queue */}
      <div className="panel">
        <div className="panel-header">
          <div className="filter-bar" style={{ width: '100%' }}>
            <div className="chip-group">
              {(
                [
                  ['all', `全部 (${data.downloads.items.length})`],
                  ['downloading', '下载中'],
                  ['seeding', '做种 / 完成'],
                  ['paused', '暂停 / 异常'],
                  ['qb', 'qBittorrent'],
                  ['aria2', 'Aria2'],
                ] as [FilterKey, string][]
              ).map(([k, label]) => (
                <button
                  key={k}
                  type="button"
                  className={`chip ${filter === k ? 'active' : ''}`}
                  onClick={() => setFilter(k)}
                >
                  {label}
                </button>
              ))}
            </div>

            <input
              type="text"
              className="input"
              style={{ maxWidth: 240, padding: '6px 10px', fontSize: 12.5 }}
              placeholder="过滤下载任务名称..."
              value={query}
              onChange={(e) => setQuery(e.target.value)}
            />
          </div>
        </div>

        <div className="panel-body">
          <div className="dl-list">
            {items.map((it) => {
              const isPaused = it.state === 'paused';
              const isErr = it.state === 'error';
              const isSeeding = it.state === 'seeding' || it.state === 'completed';

              return (
                <div key={`${it.source}-${it.id}`} className="dl-item">
                  <div className="dl-item-head">
                    <div className="dl-item-title-wrap">
                      <div className="dl-item-name">{it.name}</div>
                      <div className="dl-item-meta mono">
                        <span className={`badge ${it.source === 'qb' ? 'blue' : 'amber'}`}>
                          {it.source === 'qb' ? 'qBittorrent' : 'Aria2'}
                        </span>
                        {it.category && <span className="badge neutral">{it.category}</span>}
                        <span>
                          {formatBytes(it.completed)} / {formatBytes(it.size)} ({it.progress.toFixed(1)}%)
                        </span>
                        {it.dlSpeed > 0 && <span style={{ color: '#38bdf8' }}>↓ {formatSpeed(it.dlSpeed)}</span>}
                        {it.ulSpeed > 0 && <span style={{ color: '#10b981' }}>↑ {formatSpeed(it.ulSpeed)}</span>}
                        {it.state === 'downloading' && <span>ETA {formatETA(it.eta)}</span>}
                        <span>做种 {it.seeds} · 连接 {it.peers}</span>
                        {it.ratio > 0 && <span>分享率 {it.ratio.toFixed(2)}</span>}
                      </div>
                    </div>

                    {!data.readOnly && (
                      <div className="list-row-actions">
                        {isPaused ? (
                          <button
                            type="button"
                            className="btn btn-xs"
                            disabled={busyId !== null}
                            onClick={() => handleAction(it.source, 'resume', it.id)}
                            title="恢复"
                          >
                            <Play size={12} />
                          </button>
                        ) : (
                          <button
                            type="button"
                            className="btn btn-xs"
                            disabled={busyId !== null}
                            onClick={() => handleAction(it.source, 'pause', it.id)}
                            title="暂停"
                          >
                            <Pause size={12} />
                          </button>
                        )}
                        {it.source === 'qb' && (
                          <button
                            type="button"
                            className="btn btn-xs"
                            disabled={busyId !== null}
                            onClick={() => handleAction('qb', 'recheck', it.id)}
                            title="强制校验"
                          >
                            <RefreshCw size={12} />
                          </button>
                        )}
                        <button
                          type="button"
                          className="btn btn-xs btn-danger"
                          disabled={busyId !== null}
                          onClick={() =>
                            handleAction(
                              it.source,
                              it.source === 'qb' ? 'delete_with_files' : 'delete',
                              it.id,
                              `确定删除任务 "${it.name}" 吗？${it.source === 'qb' ? '（将同时删除下载文件）' : ''}`
                            )
                          }
                          title="删除任务"
                        >
                          <Trash2 size={12} />
                        </button>
                      </div>
                    )}
                  </div>

                  <div className="progress-track">
                    <div
                      className={`progress-fill ${
                        isErr ? 'error' : isPaused ? 'paused' : isSeeding ? 'seeding' : ''
                      }`}
                      style={{ width: `${Math.min(100, Math.max(0, it.progress))}%` }}
                    />
                  </div>
                  {it.errorMsg && (
                    <div style={{ fontSize: 12, color: 'var(--red)' }}>{it.errorMsg}</div>
                  )}
                </div>
              );
            })}

            {items.length === 0 && (
              <div className="empty-state">当前过滤条件下暂无下载任务</div>
            )}
          </div>
        </div>
      </div>

      {/* Radarr / Sonarr Import Queue */}
      {data.downloads.arrQueue.length > 0 && (
        <div className="panel">
          <div className="panel-header">
            <h2 className="panel-title">Radarr / Sonarr 自动入库队列</h2>
            <span className="badge neutral">{data.downloads.arrQueue.length} 项</span>
          </div>
          <div className="panel-body">
            <div className="list-rows">
              {data.downloads.arrQueue.map((q) => (
                <div key={`${q.service}-${q.id}`} className="list-row">
                  <div className="list-row-left" style={{ flex: 1 }}>
                    <span className={`badge ${q.service === 'radarr' ? 'amber' : 'blue'}`}>
                      {q.service}
                    </span>
                    <div style={{ minWidth: 0 }}>
                      <div className="list-row-title">{q.title}</div>
                      <div className="list-row-sub mono">
                        {q.subTitle ? `${q.subTitle} · ` : ''}
                        {q.downloadClient} · {q.progress.toFixed(1)}%
                        {q.timeLeft ? ` · 剩余 ${q.timeLeft}` : ''}
                        {q.errorMessage ? ` · ${q.errorMessage}` : ''}
                      </div>
                    </div>
                  </div>
                  {!data.readOnly && (
                    <div className="list-row-actions">
                      <button
                        type="button"
                        className="btn btn-xs"
                        onClick={() => handleQueueRemove(q.service, q.id, true)}
                      >
                        拉黑重搜
                      </button>
                      <button
                        type="button"
                        className="btn btn-xs btn-danger"
                        onClick={() => handleQueueRemove(q.service, q.id, false)}
                      >
                        移除
                      </button>
                    </div>
                  )}
                </div>
              ))}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
