import { Activity, CloudUpload, Cpu, Database, HardDrive, Lock, LogOut, Plus, RefreshCw, Search, Settings, Zap } from 'lucide-react';
import { formatBytes } from '../api';
import type { DashboardSnapshot, HostInfo } from '../types';

function trafficSize(bytes: number) {
  const unit = bytes >= 1e12 ? 1e12 : bytes >= 1e9 ? 1e9 : 1e6;
  return (bytes / unit).toFixed(unit === 1e6 ? 1 : 2) + (unit === 1e12 ? ' TB' : unit === 1e9 ? ' GB' : ' MB');
}

// OCI PAYG tier B93455, in the billing API's GB units.
const freeEgressGB = 10 * 1024;

function MonthlyTraffic({ traffic }: { traffic: NonNullable<HostInfo['traffic']> }) {
  const { billing } = traffic;
  const used = billing?.egressGB;
  const available = used == null ? null : Math.max(0, Math.min(100, 100 * (1 - used / freeEgressGB)));
  const percent = available == null ? '' : available.toLocaleString('zh-CN', { maximumFractionDigits: 3 }) + '%';
  const updated = new Date(traffic.updatedAt);
  const stale = Date.now() - updated.getTime() > 35 * 60_000;
  return (
    <div className="host-meter">
      <button type="button" className="sys-pill" aria-describedby="traffic-detail">
        <CloudUpload size={14} />
        <span>{available == null ? '本机出站' : '出站可用'}</span>
        <strong className="mono">
          {(stale || (available == null && traffic.partial)) && '≈'}
          {available == null ? trafficSize(traffic.outbound) : percent}
        </strong>
      </button>
      <div role="tooltip" className="meter-detail" id="traffic-detail">
        <b>Oracle 本月用量</b>
        {available != null && used != null && (
          <>
            <div>公网出站可用 <strong>{percent}</strong></div>
            <progress aria-label="公网出站可用比例" value={available} max={100} />
            <div className="quota-caption"><span>已用 {used.toFixed(2)} GB</span><span>免费额度 10 TB</span></div>
          </>
        )}
        <div className="monthly-cost">
          账号本月费用
          <strong>{billing?.amount != null && billing.currency
            ? `${billing.currency} ${billing.amount.toFixed(2)}` : '暂无数据'}</strong>
        </div>
        <div>本机出站 / 入站 <strong>{trafficSize(traffic.outbound)} / {trafficSize(traffic.inbound)}</strong></div>
        {traffic.partial && <p className="partial">本机部分时段缺少数据。</p>}
        <p className={stale ? 'partial' : ''}>{stale && '更新延迟 · '}查询于 {updated.toLocaleString('zh-CN', { hour12: false })}</p>
        <p>按 UTC 自然月统计。OCI 用量和费用可能延迟 48 小时，以账单为准。</p>
      </div>
    </div>
  );
}

function LocalDisk({ disk }: { disk: HostInfo['diskRoot'] }) {
  if (!disk.totalBytes) return null;
  const size = (bytes: number) => (bytes / 2 ** 30).toFixed(2) + ' GiB';
  return (
    <div className="host-meter disk-meter">
      <button type="button" className="sys-pill" aria-describedby="disk-detail" onClick={e => e.currentTarget.focus()}>
        <Database size={13} />
        <span>本地磁盘</span>
        <strong className="mono">{disk.percent.toFixed(1)}%</strong>
        <progress aria-hidden="true" value={disk.percent} max={100} />
      </button>
      <div role="tooltip" className="meter-detail" id="disk-detail">
        <b>系统盘 {disk.path}</b>
        <div>已用 <strong>{size(disk.usedBytes)}</strong></div>
        <div>可用 <strong>{size(disk.freeBytes)}</strong></div>
        <div>总容量 <strong>{size(disk.totalBytes)}</strong></div>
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
            <LocalDisk disk={host.diskRoot} />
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
