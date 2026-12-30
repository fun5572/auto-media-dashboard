import { ExternalLink } from 'lucide-react';
import { formatBytes, formatSpeed } from '../api';
import type { DashboardSnapshot } from '../types';

interface Props {
  data: DashboardSnapshot;
  hostIp: string;
}

const BOOKMARKS = [
  { abbr: 'GD', name: 'Google Drive', href: 'https://drive.google.com/drive/my-drive' },
  { abbr: 'GC', name: 'Google Cloud', href: 'https://console.cloud.google.com/' },
  { abbr: '影', name: 'TMDB 热门电影', href: 'https://www.themoviedb.org/movie?language=zh-CN' },
  { abbr: '榜', name: 'TMDB 高分电影', href: 'https://www.themoviedb.org/movie/top-rated?language=zh-CN' },
  { abbr: '剧', name: 'TMDB 热门剧集', href: 'https://www.themoviedb.org/tv?language=zh-CN' },
  { abbr: '追', name: 'TMDB 高分剧集', href: 'https://www.themoviedb.org/tv/top-rated?language=zh-CN' },
];

export function ServiceDock({ data, hostIp }: Props) {
  const { prowlarr, radarr, sonarr, qbittorrent, aria2, jellyfin } = data.services;
  const proto = window.location.protocol === 'https:' ? 'https' : 'http';

  const cards = [
    {
      id: 'prowlarr',
      name: 'Prowlarr',
      desc: '磁力与索引聚合',
      online: prowlarr.online,
      configured: prowlarr.configured,
      lat: prowlarr.latencyMs,
      url: `${proto}://${hostIp}:${prowlarr.externalPort || 9696}`,
      m1Label: '索引健康',
      m1Val: prowlarr.configured ? `${prowlarr.indexersHealthy}/${prowlarr.indexersEnabled}` : '未配置',
      m2Label: '累计抓取',
      m2Val: prowlarr.configured ? String(prowlarr.grabsTotal) : '--',
    },
    {
      id: 'radarr',
      name: 'Radarr',
      desc: '电影自动追踪',
      online: radarr.online,
      configured: radarr.configured,
      lat: radarr.latencyMs,
      url: `${proto}://${hostIp}:${radarr.externalPort || 7878}`,
      m1Label: '已入库/缺失',
      m1Val: radarr.configured ? `${radarr.downloaded} / ${radarr.missing}` : '未配置',
      m2Label: '占用空间',
      m2Val: radarr.configured ? formatBytes(radarr.sizeOnDisk) : '--',
    },
    {
      id: 'sonarr',
      name: 'Sonarr',
      desc: '剧集自动追更',
      online: sonarr.online,
      configured: sonarr.configured,
      lat: sonarr.latencyMs,
      url: `${proto}://${hostIp}:${sonarr.externalPort || 8989}`,
      m1Label: '剧集/缺失集',
      m1Val: sonarr.configured ? `${sonarr.seriesTotal} / ${sonarr.missing}` : '未配置',
      m2Label: '占用空间',
      m2Val: sonarr.configured ? formatBytes(sonarr.sizeOnDisk) : '--',
    },
    {
      id: 'qbittorrent',
      name: 'qBittorrent',
      desc: '主力 BT 下载',
      online: qbittorrent.online,
      configured: qbittorrent.configured,
      lat: qbittorrent.latencyMs,
      url: `${proto}://${hostIp}:${qbittorrent.externalPort || 8090}`,
      m1Label: '实时下载',
      m1Val: qbittorrent.online ? formatSpeed(qbittorrent.dlSpeed) : qbittorrent.configured ? '离线' : '未配置',
      m2Label: '活动/做种',
      m2Val: qbittorrent.online ? `${qbittorrent.downloadingCount} / ${qbittorrent.seedingCount}` : '--',
    },
    {
      id: 'aria2',
      name: aria2.externalPort ? 'AriaNg (Aria2)' : 'Aria2',
      desc: '直链与磁力引擎',
      online: aria2.online,
      configured: aria2.configured,
      lat: aria2.latencyMs,
      url: aria2.externalPort ? `${proto}://${hostIp}:${aria2.externalPort}` : undefined,
      m1Label: '实时下载',
      m1Val: aria2.online ? formatSpeed(aria2.dlSpeed) : aria2.configured ? '离线' : '未配置',
      m2Label: '活动/等待',
      m2Val: aria2.online ? `${aria2.numActive} / ${aria2.numWaiting}` : '--',
    },
    {
      id: 'jellyfin',
      name: 'Jellyfin',
      desc: jellyfin.serverName || '私人媒体库',
      online: jellyfin.online,
      configured: jellyfin.configured,
      lat: jellyfin.latencyMs,
      url: `${proto}://${hostIp}:${jellyfin.externalPort || 8096}`,
      m1Label: '正在播放',
      m1Val: jellyfin.online ? (jellyfin.hasKey ? `${jellyfin.activeStreams} 路` : '在线') : '离线',
      m2Label: '版本',
      m2Val: jellyfin.version || '--',
    },
  ];

  return (
    <section className="stack-md">
      <div className="services-grid">
        {cards.filter((c) => c.id !== 'jellyfin' || c.configured).map((c) => (
          <a
            key={c.id}
            href={data.servicePaths && c.id !== 'jellyfin' ? `/${c.id}/` : c.url}
            target="_blank"
            rel="noreferrer"
            className="service-card"
          >
            <div className="service-top">
              <div className="service-name-wrap">
                <span
                  className={`status-dot ${
                    !c.configured ? 'idle' : c.online ? 'on' : 'off'
                  }`}
                />
                <span className="service-name">{c.name}</span>
              </div>
              <span className="service-lat">
                {c.online ? `${c.lat}ms` : c.configured ? '离线' : '未配置'}
              </span>
            </div>

            <div className="service-metrics">
              <div className="metric-mini">
                <div className="metric-mini-label">{c.m1Label}</div>
                <div className="metric-mini-val">{c.m1Val}</div>
              </div>
              <div className="metric-mini">
                <div className="metric-mini-label">{c.m2Label}</div>
                <div className="metric-mini-val">{c.m2Val}</div>
              </div>
            </div>

            <div className="service-foot">
              <span>{c.desc}</span>
              {(c.url || data.servicePaths) && <span className="launch-link">打开 <ExternalLink size={11} /></span>}
            </div>
          </a>
        ))}
      </div>

      <div className="bookmarks-strip">
        {BOOKMARKS.map((b) => (
          <a
            key={b.name}
            href={b.href}
            target="_blank"
            rel="noreferrer"
            className="bookmark-pill"
          >
            <span className="bookmark-abbr">{b.abbr}</span>
            <span>{b.name}</span>
          </a>
        ))}
      </div>
    </section>
  );
}
