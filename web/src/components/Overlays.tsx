import { useEffect, useMemo, useRef, useState } from 'react';
import { Activity, AlertCircle, ArrowRight, ArrowUpRight, Box, CheckCircle2, ChevronRight, Command, Cpu, Database, ExternalLink, Gauge, Layers3, MemoryStick, Network, Radio, Search, Server, Share2, Waves, X, Zap } from 'lucide-react';
import type { PageKey, Service, Snapshot } from '../types';
import type { ConnectionState } from '../api';
import { cx } from '../utils';
import { isRuntimeCluster } from '../resources';
import { useTheme } from '../theme/ThemeProvider';
import useModalDialog from '../useModalDialog';
import { getToastLiveMode, getToastRole, getToastTimeout, type ToastTone } from '../toastAccessibility';

const pages: Array<{ id: PageKey; title: string; subtitle: string; icon: typeof Gauge }> = [
  { id: 'overview', title: '全域总览', subtitle: '数据引力场与全局态势', icon: Gauge },
  { id: 'pipelines', title: '数据链路', subtitle: '编排实时同步任务', icon: Network },
  { id: 'federation', title: '连接与联邦', subtitle: '外部 Catalog、FDW 与双界映射', icon: Share2 },
  { id: 'assets', title: '湖仓资产', subtitle: 'Iceberg 表、Schema 与快照', icon: Database },
  { id: 'infrastructure', title: '计算与存储', subtitle: '分布式服务与容器节点', icon: Server },
  { id: 'observability', title: '运维观测', subtitle: 'SLO、日志与实时事件', icon: Activity },
];

export function CommandPalette({ snapshot, onClose, onNavigate, onPipeline, onAsset, onService }: { snapshot: Snapshot; onClose: () => void; onNavigate: (page: PageKey) => void; onPipeline: (id: string) => void; onAsset: (id: string) => void; onService: (service: Service) => void }) {
  const { theme } = useTheme();
  const dialogRef = useModalDialog();
  const [query, setQuery] = useState('');
  const [selectedIndex, setSelectedIndex] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => {
    input.current?.focus();
    const handler = (event: KeyboardEvent) => { if (event.key === 'Escape') onClose(); };
    window.addEventListener('keydown', handler);
    return () => window.removeEventListener('keydown', handler);
  }, [onClose]);
  useEffect(() => {
    document.getElementById(`command-option-${selectedIndex}`)?.scrollIntoView({ block: 'nearest' });
  }, [selectedIndex]);
  const results = useMemo(() => {
    const normalized = query.toLowerCase();
    return [
      ...pages.filter((page) => `${page.title}${page.subtitle}`.toLowerCase().includes(normalized)).map((page) => ({ id: page.id, title: page.title, subtitle: page.subtitle, type: '页面', icon: page.icon, action: () => onNavigate(page.id) })),
      ...snapshot.services.filter((service) => (theme === 'eclipse' || isRuntimeCluster(service)) && `${service.name}${service.role}`.toLowerCase().includes(normalized)).map((service) => ({ id: service.id, title: service.name, subtitle: service.description, type: '服务', icon: Box, action: () => onService(service) })),
      ...snapshot.pipelines.filter((pipeline) => `${pipeline.name}${pipeline.source}${pipeline.target}`.toLowerCase().includes(normalized)).map((pipeline) => ({ id: pipeline.id, title: pipeline.name, subtitle: `${pipeline.source} → ${pipeline.target}`, type: '链路', icon: Network, action: () => onPipeline(pipeline.id) })),
      ...snapshot.assets.filter((asset) => `${asset.name}${asset.namespace}`.toLowerCase().includes(normalized)).map((asset) => ({ id: asset.id, title: asset.name, subtitle: `${asset.namespace} · ${asset.format}`, type: '数据表', icon: Layers3, action: () => onAsset(asset.id) })),
    ].slice(0, 9);
  }, [query, snapshot, onNavigate, onPipeline, onAsset, onService, theme]);
  return <dialog ref={dialogRef} className="modal-layer command-layer" aria-modal="true" aria-label="全局命令面板" onCancel={(event) => { event.preventDefault(); onClose(); }}><div className="modal-backdrop" onClick={onClose} /><section className="command-palette" onKeyDown={(event) => { if (event.key === 'ArrowDown') { event.preventDefault(); setSelectedIndex((index) => Math.min(results.length - 1, index + 1)); } else if (event.key === 'ArrowUp') { event.preventDefault(); setSelectedIndex((index) => Math.max(0, index - 1)); } else if (event.key === 'Enter' && results[selectedIndex]) { results[selectedIndex].action(); onClose(); } }}><div className="command-search"><Search size={19} /><input ref={input} value={query} role="combobox" aria-label="搜索页面、服务、链路或数据表" aria-expanded="true" aria-controls="command-results" aria-autocomplete="list" aria-activedescendant={results[selectedIndex] ? `command-option-${selectedIndex}` : undefined} onChange={(e) => { setQuery(e.target.value); setSelectedIndex(0); }} placeholder="搜索页面、服务、链路或数据表…" /><kbd>ESC</kbd></div><div className="command-context"><Command size={12} />LAKEVIEW UNIVERSAL COMMAND<span aria-live="polite" aria-atomic="true">{results.length} RESULTS</span></div><div className="command-results" id="command-results" role="listbox" aria-label="命令搜索结果">{results.map((result, index) => { const Icon = result.icon; return <button className={index === selectedIndex ? 'selected' : ''} id={`command-option-${index}`} role="option" aria-selected={index === selectedIndex} key={`${result.type}-${result.id}`} onClick={() => { result.action(); onClose(); }}><span className="command-result-icon"><Icon size={17} /></span><span><strong>{result.title}</strong><small>{result.subtitle}</small></span><span className="command-result-type">{result.type}</span><ArrowUpRight size={14} /></button>; })}{!results.length && <div className="empty-state"><Search size={24} /><strong>未找到匹配资源</strong><span>尝试 “Flink”、“订单” 或 “Iceberg”</span></div>}</div><footer className="command-footer"><span><kbd>↑</kbd><kbd>↓</kbd>浏览</span><span><kbd>↵</kbd>打开</span><span>所有操作均可通过命令抵达</span></footer></section></dialog>;
}

export function ServiceDrawer({ service, onClose, onNavigate }: { service: Service; onClose: () => void; onNavigate: (page: PageKey) => void }) {
  const dialogRef = useModalDialog();
  useEffect(() => {
    const handler = (event: KeyboardEvent) => { if (event.key === 'Escape') onClose(); };
    window.addEventListener('keydown', handler);
    return () => window.removeEventListener('keydown', handler);
  }, [onClose]);
  return <dialog ref={dialogRef} className="drawer-layer" aria-modal="true" aria-label={`${service.name} 服务详情`} onCancel={(event) => { event.preventDefault(); onClose(); }}><div className="drawer-backdrop" onClick={onClose} /><aside className="service-drawer"><div className="drawer-grid" /><header><div><span>SERVICE INSPECTOR</span><small>实时节点详情</small></div><button onClick={onClose} aria-label="关闭服务详情"><X size={18} /></button></header><div className="drawer-service-title"><span className={cx('service-logo xlarge', service.id)}>{service.id === 'flink' ? <Waves size={28} /> : service.id === 'rustfs' ? <Box size={28} /> : service.id === 'iceberg' ? <Layers3 size={28} /> : <Zap size={28} />}</span><div><span>{service.role}</span><h2>{service.name}</h2><p>VERSION {service.version}</p></div><span className={cx('status-pill', service.status)}><i />{service.status === 'healthy' ? '健康' : '异常'}</span></div><p className="drawer-description">{service.description}</p><div className="drawer-metric-grid"><div><Cpu size={16} /><span>CPU 使用率</span><strong>{service.cpu}<small>%</small></strong><div><i style={{ width: `${service.cpu}%` }} /></div></div><div><MemoryStick size={16} /><span>内存使用率</span><strong>{service.memory}<small>%</small></strong><div><i style={{ width: `${service.memory}%` }} /></div></div><div><Radio size={16} /><span>响应延迟</span><strong>{service.latency}<small>ms</small></strong><small>最近 15 秒</small></div><div><Server size={16} /><span>健康节点</span><strong>{service.healthyNodes}<small>/ {service.nodes}</small></strong><small>分布式副本</small></div></div><div className="drawer-section"><div><span>DISTRIBUTED NODES</span><small>LIVE MEMBERSHIP</small></div><div className="drawer-node-list">{Array.from({ length: service.nodes }, (_, index) => <div key={index}><span className="drawer-node-icon"><Server size={16} /><i /></span><div><strong>lakeview-{service.id}-{String(index + 1).padStart(2, '0')}</strong><small>{index === 0 ? 'CONTROLLER / LEADER' : `WORKER / REPLICA 0${index}`}</small></div><span><b>{index < service.healthyNodes ? 'ONLINE' : 'OFFLINE'}</b><small>Podman</small></span></div>)}</div></div><div className="endpoint-block"><span>SERVICE ENDPOINT</span><code>{service.endpoint}</code><small><CheckCircle2 size={12} />内部服务发现正常</small></div><footer>{service.url && <a href={service.url} target="_blank" rel="noreferrer" className="secondary-action"><ExternalLink size={14} />打开原生控制台</a>}<button className="builder-next" onClick={() => { onNavigate('infrastructure'); onClose(); }}>进入运行节点<ArrowRight size={14} /></button></footer></aside></dialog>;
}

export function Toast({ title, detail, tone = 'success', onClose }: { title: string; detail: string; tone?: ToastTone; onClose: () => void }) {
  const [paused, setPaused] = useState(false);
  useEffect(() => {
    const timeout = getToastTimeout(tone);
    if (timeout === null || paused) return;
    const timer = window.setTimeout(onClose, timeout);
    return () => window.clearTimeout(timer);
  }, [onClose, paused, tone]);
  return <div className={cx('toast', tone)} role={getToastRole(tone)} aria-live={getToastLiveMode(tone)} aria-atomic="true" onMouseEnter={() => setPaused(true)} onMouseLeave={() => setPaused(false)} onFocus={() => setPaused(true)} onBlur={() => setPaused(false)}><span>{tone === 'error' ? <AlertCircle size={19} /> : <CheckCircle2 size={19} />}<i /></span><div><strong>{title}</strong><p>{detail}</p></div><button onClick={onClose} aria-label="关闭通知"><X size={14} /></button></div>;
}

export function OfflineNotice({ connection, hasSnapshot, onRetry }: { connection: ConnectionState; hasSnapshot: boolean; onRetry: () => void }) {
  if (connection !== 'offline') return null;
  return <button className="offline-notice" onClick={onRetry}><Radio size={13} /><span>{hasSnapshot ? '统一接口连接中断，当前展示最后一次后端快照' : 'Go 控制面未连接，未加载本地模拟数据'}</span><b>重新连接<ChevronRight size={12} /></b></button>;
}
