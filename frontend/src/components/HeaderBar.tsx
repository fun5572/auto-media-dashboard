import { Activity, CloudUpload, Cpu, HardDrive, Lock, LogOut, Plus, RefreshCw, Search, Settings, Zap } from 'lucide-react';
import { formatBytes } from '../api';
import type { DashboardSnapshot, HostInfo } from '../types';

function trafficSize(bytes: number) {
  const unit = bytes >= 1e12 ? 1e12 : bytes >= 1e9 ? 1e9 : 1e6;
  return (bytes / unit).toFixed(unit === 1e6 ? 1 : 2) + (unit === 1e12 ? ' TB' : unit === 1e9 ? ' GB' : ' MB');
}

function MonthlyTraffic({ traffic }: { traffic: NonNullable<HostInfo['traffic']> }) {
  const start = traffic.since.slice(0, 10);
  const updated = new Date(traffic.updatedAt);
  const stale = Date.now() - updated.getTime() > 35 * 60_000;
  return (
    <div className="traffic-meter">
      <button type="button" className="sys-pill" aria-describedby="traffic-detail">
        <CloudUpload size={14} />
        <span>本月出站</span>
        <strong className="mono">{(stale || traffic.partial) && '≈'}{trafficSize(traffic.outbound)}</strong>
      </button>
      <div role="tooltip" id="traffic-detail">
        <b>Oracle 主网卡流量</b>
        <div>出站 <strong>{trafficSize(traffic.outbound)}</strong></div>
        <div>入站 <strong>{trafficSize(traffic.inbound)}</strong></div>
        <p>{start} 起，按 UTC 自然月统计。</p>
        <p className={stale ? 'partial' : ''}>{stale && '更新延迟 · '}更新于 {updated.toLocaleString('zh-CN', { hour12: false })}</p>
        {traffic.partial && <p className="partial">本月部分时段缺少数据。</p>}
        <p>数据来自 OCI 监控，包含整台主机的流量。计费以 OCI 账单为准。</p>
      </div>
    </div>
  );
}

interface Props {
  data: DashboardSnapshot;
  sseConnected: boolean;
  refreshing: boolean;
  adultUnlocked?: boolean;
  onLockAdult?: () => void;
  onRefresh: () => void;
  onOpenSearch: () => void;
  onOpenAddDownload: () => void;
  onOpenSettings: () => void;
}

export function HeaderBar({
  data,
  sseConnected,
  refreshing,
  adultUnlocked = false,
  onLockAdult,
  onRefresh,
  onOpenSearch,
  onOpenAddDownload,
  onOpenSettings,
}: Props) {
  const { host } = data;
  const gdriveOnline = host.gdrive.status === 'online';

  return (
    <header className="topbar">
      <div className="container topbar-inner">
        <div className="brand">
          <div className="brand-mark" aria-hidden="true">
            <Zap size={17} />
          </div>
          <div>
            <h1 className="brand-title">影音自动化控制台</h1>
            <div className="brand-sub">
              <span className={`live-pill ${sseConnected ? '' : 'offline'}`}>
                <span className="live-dot" />
                {sseConnected ? 'SSE 实时推送' : '重连中'}
              </span>
              <span className="mono">{host.hostname || 'NAS'}</span>
            </div>
          </div>
        </div>

        <button
          id="btn-global-search"
          type="button"
          className="search-trigger"
          onClick={onOpenSearch}
        >
          <span className="search-trigger-left">
            <Search size={15} />
            <span>搜片名追剧、Prowlarr 搜磁力、快速跳转...</span>
          </span>
          <span className="kbd">⌘K /</span>
        </button>

        <div className="topbar-right">
          <div className="sys-pills">
            {host.traffic && <MonthlyTraffic traffic={host.traffic} />}
            <div className="sys-pill" title={`负载: ${host.load1.toFixed(2)}`}>
              <Cpu size={13} />
              <span>CPU</span>
              <strong className="mono">{host.cpuPercent.toFixed(1)}%</strong>
            </div>
            <div
              className="sys-pill"
              title={`${formatBytes(host.memUsedBytes)} / ${formatBytes(host.memTotalBytes)}`}
            >
              <Activity size={13} />
              <span>内存</span>
              <strong className="mono">{host.memPercent.toFixed(0)}%</strong>
            </div>
            <div className="sys-pill" title={host.gdrive.path}>
              <HardDrive size={13} />
              <span>GDrive</span>
              <strong
                className="mono"
                style={{ color: gdriveOnline ? 'var(--green)' : 'var(--red)' }}
              >
                {gdriveOnline ? `${host.gdrive.latencyMs}ms` : data.health.gdriveStatus}
              </strong>
            </div>
          </div>

          {adultUnlocked && onLockAdult && (
            <button
              type="button"
              className="btn btn-danger"
              onClick={onLockAdult}
              title="立即退出并锁定 18+ 成人模式"
            >
              <Lock size={13} />
              <span>18+ 已解锁 · 锁定</span>
            </button>
          )}

          {!data.readOnly && (
            <button
              id="btn-add-download"
              type="button"
              className="btn btn-primary"
              onClick={onOpenAddDownload}
            >
              <Plus size={14} />
              <span>新建下载</span>
            </button>
          )}

          <button
            id="btn-force-refresh"
            type="button"
            className="btn btn-icon"
            onClick={onRefresh}
            disabled={refreshing}
            title="立即全量刷新 (快捷键 R)"
          >
            <RefreshCw size={15} className={refreshing ? 'spin' : ''} />
          </button>

          <button
            id="btn-open-settings"
            type="button"
            className="btn btn-icon"
            onClick={onOpenSettings}
            title="主机地址与系统设置"
          >
            <Settings size={15} />
          </button>
          {data.loginEnabled && (
            <form method="post" action="/logout" onSubmit={() => sessionStorage.removeItem('amd_adult_session_token')}>
              <button className="btn btn-icon" title="退出登录" aria-label="退出登录">
                <LogOut size={15} />
              </button>
            </form>
          )}
        </div>
      </div>
    </header>
  );
}
