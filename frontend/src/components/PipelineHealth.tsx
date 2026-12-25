import { useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Container,
  FolderOpen,
  HeartPulse,
  RotateCw,
  ShieldAlert,
  Terminal,
} from 'lucide-react';
import { api, formatBytes } from '../api';
import type { DashboardSnapshot } from '../types';

interface Props {
  data: DashboardSnapshot;
  onViewLogs: (containerName: string) => void;
  onToast: (msg: string, ok?: boolean) => void;
}

export function PipelineHealth({ data, onViewLogs, onToast }: Props) {
  const [testingIdx, setTestingIdx] = useState(false);
  const [restartingName, setRestartingName] = useState<string | null>(null);

  const { health, host, services } = data;
  const gdrive = host.gdrive;
  const hasContainers = health.containers.length > 0;

  const handleTestIndexers = async () => {
    setTestingIdx(true);
    try {
      await api.testAllIndexers();
      onToast('已触发 Prowlarr 全部索引器连通性测试');
    } catch (e) {
      onToast((e as Error).message, false);
    } finally {
      setTestingIdx(false);
    }
  };

  const handleRestart = async (name: string) => {
    if (!window.confirm(`确定要重启容器 "${name}" 吗？`)) return;
    setRestartingName(name);
    try {
      await api.restartContainer(name);
      onToast(`容器 ${name} 重启指令已发送`);
    } catch (e) {
      onToast((e as Error).message, false);
    } finally {
      setRestartingName(null);
    }
  };

  return (
    <div className="stack-md">
      {/* 4-stage visual pipeline */}
      <div className="pipeline-strip">
        <div className="pipe-node">
          <div className="pipe-node-top">
            <span>1. {hasContainers ? '容器集群' : '服务连接'}</span>
            <span
              className={`badge ${
                health.servicesOnline === health.servicesTotal && health.servicesTotal > 0
                  ? 'green'
                  : 'red'
              }`}
            >
              {health.servicesOnline}/{health.servicesTotal} 在线
            </span>
          </div>
          <div className="pipe-node-val">
            {health.servicesOnline === health.servicesTotal ? '全部正常' : '存在异常'}
          </div>
          <div className="pipe-node-sub">{hasContainers ? 'Docker Engine 实时监控' : '服务 API 实时检测'}</div>
        </div>

        <div className="pipe-node">
          <div className="pipe-node-top">
            <span>2. Prowlarr 索引</span>
            <span
              className={`badge ${
                health.indexersOk === health.indexersTotal && health.indexersTotal > 0
                  ? 'green'
                  : 'amber'
              }`}
            >
              {health.indexersOk}/{health.indexersTotal} 健康
            </span>
          </div>
          <div className="pipe-node-val">{services.prowlarr.queriesTotal} 次查询</div>
          <div className="pipe-node-sub">
            累计抓取 {services.prowlarr.grabsTotal} · 失败 {services.prowlarr.failedQueries}
          </div>
        </div>

        <div className="pipe-node">
          <div className="pipe-node-top">
            <span>3. 系统告警</span>
            <span className={`badge ${health.alertsCount === 0 ? 'green' : 'amber'}`}>
              {health.alertsCount} 条告警
            </span>
          </div>
          <div className="pipe-node-val">
            {health.alertsCount === 0 ? '零告警' : `${health.alertsCount} 项需关注`}
          </div>
          <div className="pipe-node-sub">Prowlarr / Radarr / Sonarr</div>
        </div>

        <div className="pipe-node">
          <div className="pipe-node-top">
            <span>4. Google Drive 挂载</span>
            <span
              className={`badge ${
                gdrive.status === 'online'
                  ? 'green'
                  : gdrive.status === 'timeout'
                    ? 'amber'
                    : 'red'
              }`}
            >
              {health.gdriveStatus}
            </span>
          </div>
          <div className="pipe-node-val">{gdrive.latencyMs.toFixed(1)} ms</div>
          <div className="pipe-node-sub">
            {gdrive.totalBytes > 0
              ? `可用 ${formatBytes(gdrive.freeBytes)} / ${formatBytes(gdrive.totalBytes)}`
              : gdrive.path}
          </div>
        </div>
      </div>

      <div className="grid-2">
        {/* Containers & Alerts */}
        <div className="panel">
          <div className="panel-header">
            <h2 className="panel-title">
              <Container size={16} />
              {hasContainers ? '容器状态与全链路告警' : '服务告警'}
            </h2>
            {hasContainers && <span className="badge neutral">{health.containers.length} 个托管容器</span>}
          </div>
          <div className="panel-body stack-md">
            <div className="list-rows">
              {health.containers.map((c) => (
                <div key={c.name} className="list-row">
                  <div className="list-row-left">
                    <span className={`status-dot ${c.running ? 'on' : 'off'}`} />
                    <div style={{ minWidth: 0 }}>
                      <div className="list-row-title">{c.name}</div>
                      <div className="list-row-sub">
                        {c.status} {c.id ? `· ${c.id}` : ''}
                      </div>
                    </div>
                  </div>
                  <div className="list-row-actions">
                    <button
                      type="button"
                      className="btn btn-xs"
                      onClick={() => onViewLogs(c.name)}
                      title="查看实时日志"
                    >
                      <Terminal size={12} /> 日志
                    </button>
                    {!data.readOnly && (
                      <button
                        type="button"
                        className="btn btn-xs"
                        disabled={restartingName === c.name}
                        onClick={() => handleRestart(c.name)}
                        title="重启容器"
                      >
                        <RotateCw size={12} /> 重启
                      </button>
                    )}
                  </div>
                </div>
              ))}
              {health.containers.length === 0 && (
                <div className="empty-state">未连接 Docker，容器日志和重启功能已停用。</div>
              )}
            </div>

            {health.alerts.length > 0 ? (
              <div className="list-rows">
                {health.alerts.map((a, idx) => (
                  <div
                    key={idx}
                    className="list-row"
                    style={{ borderColor: 'rgba(245, 158, 11, 0.3)', background: 'var(--amber-soft)' }}
                  >
                    <div className="list-row-left">
                      <AlertTriangle size={15} color="var(--amber)" style={{ flexShrink: 0 }} />
                      <div>
                        <div className="list-row-title">[{a.source}] {a.message}</div>
                      </div>
                    </div>
                  </div>
                ))}
              </div>
            ) : (
              <div
                className="list-row"
                style={{ background: 'rgba(16, 185, 129, 0.06)', borderColor: 'rgba(16, 185, 129, 0.2)' }}
              >
                <div className="list-row-left">
                  <CheckCircle2 size={15} color="var(--green)" />
                  <span style={{ fontSize: 12.5, color: 'var(--text-secondary)' }}>
                    Prowlarr / Radarr / Sonarr 当前无任何系统告警
                  </span>
                </div>
              </div>
            )}
          </div>
        </div>

        {/* Indexers & GDrive Mount */}
        <div className="panel">
          <div className="panel-header">
            <h2 className="panel-title">
              <HeartPulse size={16} />
              索引器健康明细 & 云盘目录
            </h2>
            {services.prowlarr.configured && !data.readOnly && (
              <button
                type="button"
                className="btn btn-xs"
                onClick={handleTestIndexers}
                disabled={testingIdx}
              >
                <ShieldAlert size={12} />
                {testingIdx ? '测试中...' : '一键测试全部索引'}
              </button>
            )}
          </div>
          <div className="panel-body stack-md">
            <div className="list-rows">
              {services.prowlarr.indexers.map((idx) => (
                <div key={idx.id} className="list-row">
                  <div className="list-row-left">
                    <span
                      className={`status-dot ${
                        !idx.enabled ? 'idle' : idx.healthy ? 'on' : 'off'
                      }`}
                    />
                    <div style={{ minWidth: 0 }}>
                      <div className="list-row-title">{idx.name}</div>
                      <div className="list-row-sub">
                        {idx.protocol} · 抓取 {idx.grabs} · 查询 {idx.queries}
                        {idx.disabledTill ? ' · 冷却中' : ''}
                      </div>
                    </div>
                  </div>
                  <span
                    className={`badge ${
                      !idx.enabled ? 'neutral' : idx.healthy ? 'green' : 'red'
                    }`}
                  >
                    {!idx.enabled ? '已禁用' : idx.healthy ? '健康' : '异常/限流'}
                  </span>
                </div>
              ))}
              {services.prowlarr.indexers.length === 0 && (
                <div className="empty-state">
                  {services.prowlarr.configured ? '暂无索引器数据' : 'Prowlarr 未配置 API Key'}
                </div>
              )}
            </div>

            <div className="list-row">
              <div className="list-row-left">
                <FolderOpen size={16} color="var(--accent)" />
                <div>
                  <div className="list-row-title">
                    {gdrive.path} · {gdrive.topDirs.length > 0 ? gdrive.topDirs.join(' / ') : gdrive.error || '空目录'}
                  </div>
                  <div className="list-row-sub">
                    探测耗时 {gdrive.latencyMs.toFixed(1)} ms（带 1.2s FUSE 防卡死熔断）
                  </div>
                </div>
              </div>
              <span className={`badge ${gdrive.status === 'online' ? 'green' : 'red'}`}>
                {health.gdriveStatus}
              </span>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
