import { useEffect, useState } from 'react';
import { RefreshCw, X } from 'lucide-react';
import { api, formatBytes, formatUptime } from '../api';
import type { DashboardSnapshot } from '../types';

export function AddDownloadModal({
  initialSource,
  open,
  onClose,
  onToast,
}: {
  initialSource: 'qb' | 'aria2';
  open: boolean;
  onClose: () => void;
  onToast: (msg: string, ok?: boolean) => void;
}) {
  const [source, setSource] = useState<'qb' | 'aria2'>(initialSource);
  const [url, setUrl] = useState('');
  const [savePath, setSavePath] = useState('');
  const [category, setCategory] = useState('');
  const [submitting, setSubmitting] = useState(false);

  if (!open) return null;

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!url.trim()) return;
    setSubmitting(true);
    try {
      await api.addDownload(source, url.trim(), savePath.trim(), category.trim());
      onToast(`已提交下载任务到 ${source === 'qb' ? 'qBittorrent' : 'Aria2'}`);
      setUrl('');
      onClose();
    } catch (err) {
      onToast((err as Error).message, false);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="modal-backdrop" onClick={onClose}>
      <div className="modal-box sm" onClick={(e) => e.stopPropagation()}>
        <div className="modal-head">
          <strong style={{ fontSize: 15 }}>新建下载任务</strong>
          <button type="button" className="btn btn-icon btn-xs" onClick={onClose}>
            <X size={15} />
          </button>
        </div>
        <form className="modal-body" onSubmit={submit}>
          <div className="form-group">
            <label className="form-label">目标下载引擎</label>
            <div className="chip-group">
              <button
                type="button"
                className={`chip ${source === 'qb' ? 'active' : ''}`}
                onClick={() => setSource('qb')}
              >
                qBittorrent (磁力 / BT)
              </button>
              <button
                type="button"
                className={`chip ${source === 'aria2' ? 'active' : ''}`}
                onClick={() => setSource('aria2')}
              >
                Aria2 (直链 / HTTP / 磁力)
              </button>
            </div>
          </div>

          <div className="form-group">
            <label className="form-label">磁力链接 / HTTP URL</label>
            <textarea
              className="textarea"
              rows={3}
              required
              placeholder="magnet:?xt=urn:btih:... 或 https://..."
              value={url}
              onChange={(e) => setUrl(e.target.value)}
            />
          </div>

          <div className="form-group">
            <label className="form-label">保存路径（可选，留空使用默认）</label>
            <input
              type="text"
              className="input"
              placeholder={source === 'qb' ? '/downloads' : '/mnt/gdrive/Movies'}
              value={savePath}
              onChange={(e) => setSavePath(e.target.value)}
            />
          </div>

          {source === 'qb' && (
            <div className="form-group">
              <label className="form-label">分类标签（可选，如 radarr / sonarr）</label>
              <input
                type="text"
                className="input"
                placeholder="radarr"
                value={category}
                onChange={(e) => setCategory(e.target.value)}
              />
            </div>
          )}

          <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
            <button type="button" className="btn" onClick={onClose}>
              取消
            </button>
            <button type="submit" className="btn btn-primary" disabled={submitting}>
              {submitting ? '提交中...' : '立即开始下载'}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}

export function ContainerLogsModal({
  containerName,
  onClose,
}: {
  containerName: string | null;
  onClose: () => void;
}) {
  const [logs, setLogs] = useState('');
  const [loading, setLoading] = useState(false);

  const load = async () => {
    if (!containerName) return;
    setLoading(true);
    try {
      const res = await api.getContainerLogs(containerName, 150);
      setLogs(res.logs || '(暂无日志输出)');
    } catch (err) {
      setLogs(`加载日志失败: ${(err as Error).message}`);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    if (containerName) {
      load();
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [containerName]);

  if (!containerName) return null;

  return (
    <div className="modal-backdrop" onClick={onClose}>
      <div className="modal-box" onClick={(e) => e.stopPropagation()}>
        <div className="modal-head">
          <strong className="mono" style={{ fontSize: 14 }}>
            容器日志 · {containerName}
          </strong>
          <div style={{ display: 'flex', gap: 6 }}>
            <button type="button" className="btn btn-xs" onClick={load} disabled={loading}>
              <RefreshCw size={12} /> 刷新
            </button>
            <button type="button" className="btn btn-icon btn-xs" onClick={onClose}>
              <X size={15} />
            </button>
          </div>
        </div>
        <div className="modal-body">
          <pre className="logs-pre">{loading ? '正在拉取 Docker 日志...' : logs}</pre>
        </div>
      </div>
    </div>
  );
}

export function SettingsModal({
  open,
  data,
  hostIpOverride,
  resolvedIp,
  onSaveOverride,
  onClose,
}: {
  open: boolean;
  data: DashboardSnapshot;
  hostIpOverride: string;
  resolvedIp: string;
  onSaveOverride: (ip: string) => void;
  onClose: () => void;
}) {
  const [ipInput, setIpInput] = useState(hostIpOverride);

  useEffect(() => {
    setIpInput(hostIpOverride);
  }, [hostIpOverride, open]);

  if (!open) return null;

  return (
    <div className="modal-backdrop" onClick={onClose}>
      <div className="modal-box sm" onClick={(e) => e.stopPropagation()}>
        <div className="modal-head">
          <strong style={{ fontSize: 15 }}>控制台设置与运行诊断</strong>
          <button type="button" className="btn btn-icon btn-xs" onClick={onClose}>
            <X size={15} />
          </button>
        </div>
        <div className="modal-body stack-md">
          <div className="form-group" style={{ marginBottom: 0 }}>
            <label className="form-label">服务跳转主机地址（留空自动使用当前访问 IP）</label>
            <div style={{ display: 'flex', gap: 8 }}>
              <input
                type="text"
                className="input"
                placeholder={`自动检测 (${resolvedIp})`}
                value={ipInput}
                onChange={(e) => setIpInput(e.target.value)}
              />
              <button
                type="button"
                className="btn btn-primary"
                onClick={() => {
                  onSaveOverride(ipInput);
                  onClose();
                }}
              >
                保存
              </button>
            </div>
            <span style={{ fontSize: 11.5, color: 'var(--text-muted)' }}>
              当前生效跳转地址：<span className="mono">{resolvedIp}</span>（环境变量：{data.host.configuredIp || '未设定'}）
            </span>
          </div>

          <div className="list-rows">
            <div className="list-row">
              <span className="list-row-sub">宿主机运行时间</span>
              <span className="mono">{formatUptime(data.host.uptimeSec)}</span>
            </div>
            <div className="list-row">
              <span className="list-row-sub">系统根分区 (/)</span>
              <span className="mono">
                {formatBytes(data.host.diskRoot.usedBytes)} / {formatBytes(data.host.diskRoot.totalBytes)} ({data.host.diskRoot.percent}%)
              </span>
            </div>
            <div className="list-row">
              <span className="list-row-sub">当前快照版本号</span>
              <span className="mono">#{data.version}</span>
            </div>
            <div className="list-row">
              <span className="list-row-sub">快捷键</span>
              <span className="mono">⌘K / 搜索 · R 刷新 · 1~4 切换视图</span>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
