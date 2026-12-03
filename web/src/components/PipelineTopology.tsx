import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import type { CSSProperties } from 'react';
import { Activity, ArrowRight, Box, CheckCircle2, ChevronRight, CirclePause, CirclePlay, Clock3, Database, ExternalLink, GitBranch, Layers3, Maximize2, Minimize2, Minus, Plus, Radio, RefreshCw, RotateCcw, Server, Waves, X, Zap } from 'lucide-react';
import type { EventItem, Pipeline, Service, Snapshot } from '../types';
import { getClusterNodes } from '../resources';
import { compareSources, createPipelineGroup, getTargetEngine, groupPipelines } from '../pipelineViews';
import type { PipelineGroup } from '../pipelineViews';
import { cx, formatNumber } from '../utils';
import { getPipelineEvidence } from '../pipelineEvidence';
import AnomalyLens from './AnomalyLens';

type NodeKind = 'source' | 'compute' | 'table' | 'olap' | 'storage';
type InspectorView = 'node' | 'route' | 'group';
export type TopologyMode = 'detailed' | 'grouped' | 'focused';

interface TopologyNodeModel {
  id: string;
  kind: NodeKind;
  name: string;
  subtitle: string;
  x: number;
  y: number;
  width: number;
  height: number;
  pipelines: Pipeline[];
  service?: Service;
  version?: string;
}

interface EdgeModel {
  id: string;
  path: string;
  group: PipelineGroup;
  nodeIds: string[];
  labelX: number;
  labelY: number;
}

interface PortModel {
  id: string;
  x: number;
  y: number;
  status: string;
}

export interface PipelineSample {
  throughput: number;
  latency: number;
  timestamp: string;
  status: Pipeline['status'];
}

interface GroupFilter {
  source?: string;
  target?: string;
}

const GRAPH_WIDTH = 920;
const GRAPH_HEIGHT = 620;
const HISTORY_LIMIT = 30;
const ROUTE_PREVIEW_LIMIT = 40;
const nodeIcons = { source: Database, compute: Waves, table: Layers3, olap: Zap, storage: Box };
const statusLabels: Record<string, string> = { running: '运行中', paused: '已暂停', failed: '异常', healthy: '健康', degraded: '降级', offline: '离线' };

function formatDecimal(value: number) {
  return new Intl.NumberFormat('zh-CN', { maximumFractionDigits: 1 }).format(value);
}

function runningPipelines(pipelines: Pipeline[]) {
  return pipelines.filter((pipeline) => pipeline.status === 'running');
}

function averageLatency(pipelines: Pipeline[]) {
  const active = runningPipelines(pipelines);
  if (!active.length) return 0;
  return Math.round(active.reduce((sum, pipeline) => sum + pipeline.latency, 0) / active.length);
}

function totalThroughput(pipelines: Pipeline[]) {
  return runningPipelines(pipelines).reduce((sum, pipeline) => sum + pipeline.throughput, 0);
}

function horizontalCurve(x1: number, y1: number, x2: number, y2: number) {
  const direction = x2 >= x1 ? 1 : -1;
  const bend = Math.max(45, Math.abs(x2 - x1) * .42) * direction;
  return `M ${x1} ${y1} C ${x1 + bend} ${y1}, ${x2 - bend} ${y2}, ${x2} ${y2}`;
}

export function StatusBadge({ status }: { status: string }) {
  return <span className={cx('topology-status-badge', status)}><i />{statusLabels[status] ?? status}</span>;
}

function ResourceMeter({ label, value }: { label: string; value: number }) {
  const clamped = Math.max(0, Math.min(100, value));
  return <div className="resource-meter"><div><span>{label}</span><strong>{formatDecimal(value)}<small>%</small></strong></div><div><i className={cx(clamped >= 85 && 'high', clamped >= 65 && clamped < 85 && 'medium')} style={{ width: `${clamped}%` }} /></div></div>;
}

function RouteLoadBars({ pipelines }: { pipelines: Pipeline[] }) {
  const maximum = Math.max(1, ...pipelines.map((pipeline) => pipeline.throughput));
  const visible = [...pipelines].sort((a, b) => b.throughput - a.throughput).slice(0, 2);
  return <div className="node-route-bars">{visible.map((pipeline) => <div key={pipeline.id} title={`${pipeline.name} · ${formatNumber(pipeline.throughput)} evt/s`}>
    <span>{getTargetEngine(pipeline)}</span><div><i className={pipeline.status} style={{ width: `${pipeline.throughput / maximum * 100}%` }} /></div><b>{formatNumber(pipeline.throughput)}</b>
  </div>)}</div>;
}

function ComputeChart({ service, pipelines }: { service?: Service; pipelines: Pipeline[] }) {
  const parallelism = pipelines.reduce((sum, pipeline) => sum + pipeline.parallelism, 0);
  return <div className="node-compute-chart"><div className="node-resource-stack"><ResourceMeter label="CPU" value={service?.cpu ?? 0} /><ResourceMeter label="MEM" value={service?.memory ?? 0} /></div><div className="node-compute-meta"><span>并行度 <b>{parallelism}</b></span><span>响应 <b>{formatDecimal(service?.latency ?? 0)} ms</b></span></div></div>;
}

function TableChart({ node }: { node: TopologyNodeModel }) {
  return <div className="node-table-chart"><div className="node-primary-metric"><span>平均 P95 延迟</span><strong>{averageLatency(node.pipelines)}<small> ms</small></strong></div><div className="node-definition-meta"><span>ICEBERG {node.version ?? '—'}</span><span>OPEN TABLE FORMAT</span></div></div>;
}

function OlapChart({ service, pipelines }: { service?: Service; pipelines: Pipeline[] }) {
  return <div className="node-olap-chart"><div className="node-primary-metric"><span>平均 P95 延迟</span><strong>{averageLatency(pipelines)}<small> ms</small></strong></div><div className="node-inline-resources">{[['CPU', service?.cpu ?? 0], ['MEM', service?.memory ?? 0]].map(([label, raw]) => { const value = Number(raw); return <span key={label}>{label}<i><b style={{ width: `${Math.max(0, Math.min(100, value))}%` }} /></i><strong>{formatDecimal(value)}%</strong></span>; })}</div></div>;
}

function StorageChart({ service }: { service?: Service }) {
  const nodes = service ? getClusterNodes(service) : [];
  return <div className="node-storage-chart"><div className="node-health-grid">{nodes.map((node) => <i key={node.id} className={node.online ? 'online' : 'offline'} title={`${node.name} · ${node.online ? 'ONLINE' : 'OFFLINE'}`}><Server size={12} /></i>)}</div><div><strong>{service?.healthyNodes ?? 0}<small> / {service?.nodes ?? 0}</small></strong><span>存储节点在线</span></div></div>;
}

function NodeChart({ node }: { node: TopologyNodeModel }) {
  if (node.kind === 'source') return <RouteLoadBars pipelines={node.pipelines} />;
  if (node.kind === 'compute') return <ComputeChart service={node.service} pipelines={node.pipelines} />;
  if (node.kind === 'table') return <TableChart node={node} />;
  if (node.kind === 'olap') return <OlapChart service={node.service} pipelines={node.pipelines} />;
  return <StorageChart service={node.service} />;
}

function getNodeStatus(node: TopologyNodeModel) {
  if (node.service?.status === 'offline' || node.pipelines.some((pipeline) => pipeline.status === 'failed')) return 'failed';
  if (node.service?.status === 'degraded') return 'degraded';
  return runningPipelines(node.pipelines).length ? 'running' : 'paused';
}

function RouteLinks({ pipelines, selectedPipelineId, onSelectPipeline }: { pipelines: Pipeline[]; selectedPipelineId?: string; onSelectPipeline: (id: string) => void }) {
  return <>{pipelines.slice(0, ROUTE_PREVIEW_LIMIT).map((pipeline) => <button key={pipeline.id} className={cx(selectedPipelineId === pipeline.id && 'selected')} onClick={() => onSelectPipeline(pipeline.id)}><i className={pipeline.status} /><span><strong>{pipeline.name}</strong><small>{pipeline.source} → {pipeline.target}</small></span><span className="route-row-value"><b>{formatNumber(pipeline.throughput)}</b><small>evt/s</small></span><ChevronRight size={13} /></button>)}{!pipelines.length && <div className="inspector-empty">当前没有关联链路</div>}{pipelines.length > ROUTE_PREVIEW_LIMIT && <div className="inspector-empty">仅预览前 {ROUTE_PREVIEW_LIMIT} 条，完整结果请进入清单</div>}</>;
}

function NodeDetails({ node, assets, selectedPipelineId, onSelectPipeline, onShowRoutes }: { node: TopologyNodeModel; assets: Snapshot['assets']; selectedPipelineId?: string; onSelectPipeline: (id: string) => void; onShowRoutes: () => void }) {
  const active = runningPipelines(node.pipelines).length;
  const relatedAssets = assets.filter((asset) => node.pipelines.some((pipeline) => pipeline.target.split(' / ')[1] === asset.id));
  const snapshots = relatedAssets.reduce((sum, asset) => sum + asset.snapshots, 0);
  return <div className="node-inspector">
    <div className="topology-details-heading"><div><span>{node.subtitle}</span><h3>{node.name}</h3><code>{node.id}</code></div><StatusBadge status={getNodeStatus(node)} /></div>
    <div className="topology-detail-metrics">
      <div><span>活跃链路</span><strong>{active}<small> / {node.pipelines.length}</small></strong></div>
      <div><span>实时吞吐</span><strong>{formatNumber(totalThroughput(node.pipelines))}<small> evt/s</small></strong></div>
      <div><span>平均 P95</span><strong>{averageLatency(node.pipelines)}<small> ms</small></strong></div>
      {node.service ? <div><span>健康节点</span><strong>{node.service.healthyNodes}<small> / {node.service.nodes}</small></strong></div> : <div><span>{node.kind === 'source' ? '对象类型' : '格式版本'}</span><strong className="detail-text-value">{node.kind === 'source' ? '外部数据源' : node.version ?? '—'}</strong></div>}
    </div>
    {node.service && <section className="inspector-section"><div className="inspector-section-title"><span>资源与运行时</span><small>{node.service.version}</small></div><div className="topology-resource-detail"><ResourceMeter label="CPU" value={node.service.cpu} /><ResourceMeter label="内存" value={node.service.memory} /><div className="node-endpoint"><code>{node.service.endpoint}</code><span>{formatDecimal(node.service.latency)} ms 响应</span></div></div></section>}
    {node.kind === 'table' && <div className="topology-definition-detail"><Layers3 size={16} /><span>开放表格式目标</span><strong>{relatedAssets.length} 张关联表 · {formatNumber(snapshots)} 个快照</strong><small>表格式定义不承担计算节点资源指标</small></div>}
    {node.kind === 'storage' && <div className="topology-definition-detail"><Box size={16} /><span>对象存储底座</span><strong>{relatedAssets.length} 张关联表</strong><small>冗余策略与容量证据未采集 · 不以静态标签代替存储验证</small></div>}
    <section className="topology-details-routes"><div className="inspector-section-title"><span>关联链路</span><small>{node.pipelines.length}</small></div><RouteLinks pipelines={node.pipelines} selectedPipelineId={selectedPipelineId} onSelectPipeline={onSelectPipeline} /></section>
    <div className="node-inspector-links"><button className="topology-console-link" onClick={onShowRoutes}>在清单中查看<ArrowRight size={13} /></button>{node.service?.url && <a className="topology-console-link" href={node.service.url} target="_blank" rel="noreferrer">原生控制台<ExternalLink size={13} /></a>}</div>
  </div>;
}

function GroupDetails({ group, selectedPipelineId, onSelectPipeline, onShowRoutes }: { group: PipelineGroup; selectedPipelineId?: string; onSelectPipeline: (id: string) => void; onShowRoutes: () => void }) {
  return <div className="group-inspector"><div className="topology-details-heading"><div><span>AGGREGATED ROUTE</span><h3>{group.label}</h3><code>{group.id}</code></div><StatusBadge status={group.status} /></div><div className="group-inspector-callout"><Layers3 size={16} /><span>聚合连线</span><strong>{group.pipelines.length} 条独立链路</strong></div><div className="topology-detail-metrics"><div><span>链路数量</span><strong>{group.pipelines.length}<small> 条</small></strong></div><div><span>聚合吞吐</span><strong>{formatNumber(group.throughput)}<small> evt/s</small></strong></div><div><span>平均 P95</span><strong>{group.latency}<small> ms</small></strong></div><div><span>总并行度</span><strong>{group.parallelism}<small> slots</small></strong></div></div><section className="topology-details-routes"><div className="inspector-section-title"><span>组内链路</span><small>{group.pipelines.length}</small></div><RouteLinks pipelines={group.pipelines} selectedPipelineId={selectedPipelineId} onSelectPipeline={onSelectPipeline} /></section><button className="topology-console-link" onClick={onShowRoutes}>在清单中查看全部分组链路<ArrowRight size={13} /></button></div>;
}

function TrendChart({ label, values, unit, tone }: { label: string; values: number[]; unit: string; tone: 'throughput' | 'latency' }) {
  const id = useId().replaceAll(':', '');
  const width = 292;
  const height = 64;
  const latest = values.at(-1) ?? 0;
  const minimum = Math.min(...values);
  const maximum = Math.max(...values);
  const range = Math.max(1, maximum - minimum);
  const lower = Math.max(0, minimum - range * .2);
  const upper = maximum + range * .2;
  const points = values.map((value, index) => ({
    x: 5 + index * ((width - 10) / Math.max(1, values.length - 1)),
    y: 5 + (1 - (value - lower) / Math.max(1, upper - lower)) * (height - 10),
  }));
  const line = points.map((point, index) => `${index ? 'L' : 'M'}${point.x.toFixed(1)},${point.y.toFixed(1)}`).join(' ');
  return <div className={cx('route-trend', tone)}><div className="route-trend-heading"><span>{label}</span><strong>{formatDecimal(latest)}<small> {unit}</small></strong></div>{values.length > 1 ? <svg viewBox={`0 0 ${width} ${height}`} preserveAspectRatio="none" role="img" aria-label={`${label}当前会话趋势`}><defs><linearGradient id={id} x1="0" y1="0" x2="0" y2="1"><stop offset="0" stopColor="var(--trend-color)" stopOpacity=".24" /><stop offset="1" stopColor="var(--trend-color)" stopOpacity="0" /></linearGradient></defs><path d={`${line} L${points.at(-1)?.x ?? width - 5},${height} L5,${height} Z`} fill={`url(#${id})`} /><path d={line} fill="none" stroke="var(--trend-color)" strokeWidth="1.8" vectorEffect="non-scaling-stroke" />{points.length > 0 && <circle cx={points.at(-1)?.x} cy={points.at(-1)?.y} r="3" fill="var(--trend-color)" />}</svg> : <div className="trend-waiting"><Activity size={13} />正在积累实时样本</div>}<div className="route-trend-footer"><span>当前会话 · 2s 采样</span><span>{values.length} / {HISTORY_LIMIT} 点</span></div></div>;
}

export function PipelineDetails({ pipeline, samples, events, flink, busy, onStatus, onShowEvents }: { pipeline: Pipeline; samples: PipelineSample[]; events: EventItem[]; flink?: Service; busy: boolean; onStatus: (pipeline: Pipeline) => Promise<void>; onShowEvents: (id: string) => void }) {
  const relatedEvents = getPipelineEvidence(events, pipeline);
  return <div className="pipeline-inspector">
    <div className="topology-details-heading"><div><span>STREAMING PIPELINE</span><h3>{pipeline.name}</h3><code>{pipeline.id}</code></div><StatusBadge status={pipeline.status} /></div>
    <div className="topology-detail-metrics pipeline-metrics"><div><span>实时吞吐</span><strong>{formatNumber(pipeline.throughput)}<small> evt/s</small></strong></div><div><span>P95 延迟</span><strong>{formatNumber(pipeline.latency)}<small> ms</small></strong></div><div><span>并行度</span><strong>{pipeline.parallelism}<small> slots</small></strong></div><div><span>最近 Checkpoint</span><strong className="detail-text-value">{pipeline.checkpoint}</strong></div></div>
    <div className="inspector-route-path" aria-label={`${pipeline.source} 经 Flink 写入 ${pipeline.target}`}><span><Database size={14} /><b>{pipeline.source}</b></span><ArrowRight size={13} /><span><Waves size={14} /><b>Flink</b></span><ArrowRight size={13} /><span><Layers3 size={14} /><b title={pipeline.target}>{pipeline.target}</b></span></div>
    <section className="inspector-section"><div className="inspector-section-title"><span>实时性能</span><small>SESSION METRICS</small></div><div className="route-trend-stack"><TrendChart label="吞吐" values={samples.map((sample) => sample.throughput)} unit="evt/s" tone="throughput" /><TrendChart label="P95 延迟" values={samples.map((sample) => sample.latency)} unit="ms" tone="latency" /></div></section>
    <AnomalyLens pipelineName={pipeline.name} samples={samples} />
    <section className="inspector-section"><div className="inspector-section-title"><span>运行配置</span><small>CONFIGURATION</small></div><dl className="pipeline-definition-list"><div><dt>链路 ID</dt><dd>{pipeline.id}</dd></div><div><dt>数据源</dt><dd>{pipeline.source}</dd></div><div><dt>目标</dt><dd>{pipeline.target}</dd></div><div><dt>最近更新</dt><dd>{new Date(pipeline.updatedAt).toLocaleTimeString('zh-CN', { hour12: false })}</dd></div></dl></section>
    <section className="inspector-section pipeline-event-section"><div className="inspector-section-title"><span>关联事件</span><small>{relatedEvents.length} 条确定性匹配</small></div>{relatedEvents.slice(0, 3).map((event) => <div className="pipeline-event" key={event.id}><i className={event.level.toLowerCase()} /><div><strong>{event.title}</strong><p>{event.detail}</p><small>{event.time} · {event.source} · {event.level}</small></div></div>)}{!relatedEvents.length && <div className="inspector-empty">当前事件流中没有该链路的关联事件</div>}<button className="topology-console-link pipeline-evidence-link" onClick={() => onShowEvents(pipeline.id)}>在事件时间线查看{relatedEvents.length ? ` ${relatedEvents.length} 条证据` : '当前上下文'}<ArrowRight size={13} /></button></section>
    <div className="pipeline-inspector-actions"><button className={cx('route-control', pipeline.status !== 'running' && 'resume')} disabled={busy} onClick={() => void onStatus(pipeline)}>{busy ? <RefreshCw size={14} className="spin" /> : pipeline.status === 'running' ? <CirclePause size={14} /> : <CirclePlay size={14} />}{pipeline.status === 'running' ? '暂停链路' : '恢复链路'}</button>{flink?.url && <a href={flink.url} target="_blank" rel="noreferrer">Flink 控制台<ExternalLink size={12} /></a>}</div>
  </div>;
}

export function usePipelineHistory(snapshot: Snapshot) {
  const [history, setHistory] = useState<Record<string, PipelineSample[]>>({});
  const lastSampleId = useRef(-1);
  useEffect(() => {
    if (lastSampleId.current === snapshot.sampleId) return;
    lastSampleId.current = snapshot.sampleId;
    setHistory((current) => {
      const next = { ...current };
      snapshot.pipelines.forEach((pipeline) => {
        next[pipeline.id] = [...(current[pipeline.id] ?? []), { throughput: pipeline.throughput, latency: pipeline.latency, timestamp: snapshot.timestamp, status: pipeline.status }].slice(-HISTORY_LIMIT);
      });
      return next;
    });
  }, [snapshot.pipelines, snapshot.sampleId]);
  return history;
}

export default function PipelineTopology({ snapshot, pipelines, mode, selectedPipelineId, history, onSelectPipeline, onFilterGroup, onShowEvents, onStatus, busyPipelineId }: { snapshot: Snapshot; pipelines: Pipeline[]; mode: TopologyMode; selectedPipelineId?: string; history: Record<string, PipelineSample[]>; onSelectPipeline: (id?: string) => void; onFilterGroup: (filter: GroupFilter) => void; onShowEvents: (id: string) => void; onStatus: (pipeline: Pipeline) => Promise<void>; busyPipelineId: string | null }) {
  const [selectedNodeId, setSelectedNodeId] = useState('flink');
  const [selectedGroupId, setSelectedGroupId] = useState<string | null>(null);
  const [inspector, setInspector] = useState<InspectorView>(selectedPipelineId ? 'route' : 'node');
  const [hoveredEdgeId, setHoveredEdgeId] = useState<string | null>(null);
  const [fullscreen, setFullscreen] = useState(false);
  const [autoFit, setAutoFit] = useState(true);
  const [zoom, setZoom] = useState(1);
  const graphViewportRef = useRef<HTMLDivElement>(null);
  const model = useMemo(() => {
    const sources = Array.from(new Set(pipelines.map((pipeline) => pipeline.source))).sort(compareSources);
    const service = (id: string) => snapshot.services.find((item) => item.id === id);
    const sourceY = (index: number) => mode === 'focused' ? 190 : 52 + index * 132;
    const sourceNodes: TopologyNodeModel[] = sources.map((name, index) => ({ id: `source-${name}`, kind: 'source', name, subtitle: 'SOURCE / INGESTION', x: 24, y: sourceY(index), width: 194, height: 112, pipelines: pipelines.filter((pipeline) => pipeline.source === name) }));
    const computeY = mode === 'focused' ? 174 : 188;
    const targetY = mode === 'focused' ? 174 : 62;
    const compute: TopologyNodeModel = { id: 'flink', kind: 'compute', name: 'Apache Flink', subtitle: 'STREAM COMPUTE', x: 330, y: computeY, width: 220, height: 204, pipelines, service: service('flink'), version: service('flink')?.version };
    const iceberg: TopologyNodeModel = { id: 'iceberg', kind: 'table', name: 'Apache Iceberg', subtitle: 'TABLE FORMAT / SINK', x: 676, y: targetY, width: 208, height: 170, pipelines: pipelines.filter((pipeline) => getTargetEngine(pipeline) === 'Iceberg'), version: service('iceberg')?.version };
    const starrocks: TopologyNodeModel = { id: 'starrocks', kind: 'olap', name: 'StarRocks', subtitle: 'REALTIME OLAP', x: 676, y: mode === 'focused' ? 174 : 318, width: 208, height: 176, pipelines: pipelines.filter((pipeline) => getTargetEngine(pipeline) === 'StarRocks'), service: service('starrocks'), version: service('starrocks')?.version };
    const rustfs: TopologyNodeModel = { id: 'rustfs', kind: 'storage', name: 'RustFS', subtitle: 'OBJECT STORAGE', x: 330, y: mode === 'focused' ? 450 : 466, width: 220, height: 112, pipelines: iceberg.pipelines, service: service('rustfs'), version: service('rustfs')?.version };
    const nodes = mode === 'focused'
      ? [...sourceNodes, compute, ...(iceberg.pipelines.length ? [iceberg] : []), ...(starrocks.pipelines.length ? [starrocks] : []), ...(iceberg.pipelines.length ? [rustfs] : [])]
      : [...sourceNodes, compute, iceberg, starrocks, rustfs];
    const edges: EdgeModel[] = [];
    const ports: PortModel[] = [];
    const addEdge = (id: string, group: PipelineGroup, source: TopologyNodeModel, target: TopologyNodeModel, startX: number, startY: number, endX: number, endY: number, path?: string) => {
      edges.push({ id, group, path: path ?? horizontalCurve(startX, startY, endX, endY), nodeIds: [source.id, target.id], labelX: (startX + endX) / 2, labelY: (startY + endY) / 2 - 12 });
      ports.push({ id: `${id}-source`, x: startX, y: startY, status: group.status }, { id: `${id}-target`, x: endX, y: endY, status: group.status });
    };
    if (mode === 'grouped') {
      const inputGroups = groupPipelines(pipelines, 'source').sort((a, b) => compareSources(a.label, b.label));
      inputGroups.forEach((group, index) => {
        const source = sourceNodes.find((node) => node.name === group.label);
        if (!source) return;
        addEdge(`group-${group.id}-in`, group, source, compute, source.x + source.width, source.y + source.height / 2, compute.x, compute.y + 55 + index * 24);
      });
      const outputGroups = groupPipelines(pipelines, 'target').sort((a, b) => a.label.localeCompare(b.label));
      outputGroups.forEach((group, index) => {
        const target = group.label === 'Iceberg' ? iceberg : starrocks;
        addEdge(`group-${group.id}-out`, group, compute, target, compute.x + compute.width, compute.y + 65 + index * 30, target.x, target.y + target.height / 2);
      });
      if (iceberg.pipelines.length) {
        const group = createPipelineGroup('storage-Iceberg', 'Iceberg → RustFS', iceberg.pipelines);
        const path = `M ${iceberg.x + iceberg.width / 2} ${iceberg.y + iceberg.height} C ${iceberg.x + iceberg.width / 2} ${iceberg.y + iceberg.height + 110}, ${rustfs.x + rustfs.width + 88} ${rustfs.y + 56}, ${rustfs.x + rustfs.width} ${rustfs.y + 56}`;
        addEdge('group-storage-Iceberg', group, iceberg, rustfs, iceberg.x + iceberg.width / 2, iceberg.y + iceberg.height, rustfs.x + rustfs.width, rustfs.y + 56, path);
      }
    } else {
      pipelines.forEach((pipeline, pipelineIndex) => {
        const source = sourceNodes.find((node) => node.name === pipeline.source);
        if (!source) return;
        const sourceRouteIndex = source.pipelines.findIndex((item) => item.id === pipeline.id);
        const target = getTargetEngine(pipeline) === 'Iceberg' ? iceberg : starrocks;
        const targetRouteIndex = target.pipelines.findIndex((item) => item.id === pipeline.id);
        const inputGroup = createPipelineGroup(`${pipeline.id}-in`, pipeline.name, [pipeline]);
        addEdge(`${pipeline.id}-in`, inputGroup, source, compute, source.x + source.width, source.y + 57 + (sourceRouteIndex - (source.pipelines.length - 1) / 2) * 8, compute.x, compute.y + 55 + pipelineIndex * 24);
        const outputGroup = createPipelineGroup(`${pipeline.id}-out`, pipeline.name, [pipeline]);
        addEdge(`${pipeline.id}-out`, outputGroup, compute, target, compute.x + compute.width, compute.y + 65 + pipelineIndex * 23, target.x, target.y + 60 + targetRouteIndex * 27);
        if (target.id === 'iceberg') {
          const group = createPipelineGroup(`${pipeline.id}-storage`, pipeline.name, [pipeline]);
          const startX = iceberg.x + iceberg.width / 2;
          const startY = iceberg.y + iceberg.height;
          const endX = rustfs.x + rustfs.width;
          const endY = rustfs.y + 56;
          const path = `M ${startX} ${startY} C ${startX} ${startY + 110}, ${endX + 88} ${endY}, ${endX} ${endY}`;
          addEdge(`${pipeline.id}-storage`, group, iceberg, rustfs, startX, startY, endX, endY, path);
        }
      });
    }
    const maximum = Math.max(1, ...edges.map((edge) => edge.group.throughput));
    const height = mode === 'focused' ? GRAPH_HEIGHT : Math.max(GRAPH_HEIGHT, 52 + Math.max(0, sources.length - 1) * 132 + 154);
    return { nodes, edges, ports, sources, compute, iceberg, starrocks, rustfs, maximum, height };
  }, [mode, pipelines, snapshot.services]);
  const selectedNode = model.nodes.find((node) => node.id === selectedNodeId) ?? model.compute;
  const selectedGroup = model.edges.find((edge) => edge.id === selectedGroupId)?.group;
  const active = pipelines.find((pipeline) => pipeline.id === selectedPipelineId);
  const running = runningPipelines(pipelines).length;
  const failed = pipelines.filter((pipeline) => pipeline.status === 'failed').length;
  const hoveredEdge = model.edges.find((edge) => edge.id === hoveredEdgeId);
  const sampleTime = new Date(snapshot.timestamp).toLocaleTimeString('zh-CN', { hour12: false });
  const title = mode === 'grouped' ? '聚合数据拓扑' : mode === 'focused' ? '局部链路血缘' : '实时数据拓扑';

  const selectPipeline = useCallback((id?: string) => {
    onSelectPipeline(id);
    setSelectedGroupId(null);
    setInspector(id ? 'route' : 'node');
    setHoveredEdgeId(null);
  }, [onSelectPipeline]);

  const selectGroup = (edge: EdgeModel) => {
    setSelectedGroupId(edge.id);
    setInspector('group');
    setHoveredEdgeId(null);
  };

  const showNodeRoutes = (node: TopologyNodeModel) => {
    if (node.kind === 'source') onFilterGroup({ source: node.name });
    else if (node.kind === 'table' || node.kind === 'storage') onFilterGroup({ target: 'Iceberg' });
    else if (node.kind === 'olap') onFilterGroup({ target: 'StarRocks' });
    else onFilterGroup({});
  };

  const showGroupRoutes = (group: PipelineGroup) => {
    if (group.id.startsWith('source-')) onFilterGroup({ source: group.label });
    else if (group.id.startsWith('target-')) onFilterGroup({ target: group.label });
    else onFilterGroup({ target: 'Iceberg' });
  };

  const fitGraph = useCallback(() => {
    const viewport = graphViewportRef.current;
    if (!viewport) return;
    const next = Math.max(.62, Math.min(1.1, (viewport.clientWidth - 24) / GRAPH_WIDTH, (viewport.clientHeight - 24) / model.height));
    setZoom(next);
  }, [model.height]);

  const changeZoom = (delta: number) => {
    setAutoFit(false);
    setZoom((current) => Math.max(.62, Math.min(1.5, Number((current + delta).toFixed(2)))));
  };

  useEffect(() => {
    setSelectedGroupId(null);
    setHoveredEdgeId(null);
    setInspector(selectedPipelineId ? 'route' : 'node');
  }, [mode]);

  useEffect(() => {
    if (selectedPipelineId) setInspector('route');
  }, [selectedPipelineId]);

  useEffect(() => {
    if (!autoFit) return;
    fitGraph();
    const viewport = graphViewportRef.current;
    if (!viewport) return;
    const observer = new ResizeObserver(fitGraph);
    observer.observe(viewport);
    return () => observer.disconnect();
  }, [autoFit, fitGraph, fullscreen]);

  useEffect(() => {
    if (!fullscreen) return;
    const previousOverflow = document.body.style.overflow;
    const handler = (event: KeyboardEvent) => { if (event.key === 'Escape') setFullscreen(false); };
    document.body.style.overflow = 'hidden';
    window.addEventListener('keydown', handler);
    return () => {
      document.body.style.overflow = previousOverflow;
      window.removeEventListener('keydown', handler);
    };
  }, [fullscreen]);

  return <section className={cx('pipeline-hero panel pipeline-topology-panel', `mode-${mode}`, fullscreen && 'is-fullscreen')}>
    <div className="pipeline-hero-top"><div><span>{mode === 'grouped' ? 'AGGREGATED PIPELINE DAG' : mode === 'focused' ? 'FOCUSED UPSTREAM / DOWNSTREAM' : 'LIVE PIPELINE DAG'}</span><h2>{title}</h2></div><div className="pipeline-header-actions"><div className="stream-status"><Radio size={14} /><strong>{running} / {pipelines.length}</strong> 条链路活跃{failed > 0 && <b>{failed} 条异常</b>}<span>{model.nodes.length} 节点 · {mode === 'grouped' ? `${model.edges.length} 条聚合连线` : `${pipelines.length} 条通路`}</span></div><button className="topology-icon-button fullscreen-button" onClick={() => { setFullscreen((current) => !current); setAutoFit(true); }} title={fullscreen ? '退出全屏 (Esc)' : '全屏查看拓扑'} aria-label={fullscreen ? '退出全屏' : '全屏查看拓扑'}>{fullscreen ? <Minimize2 size={16} /> : <Maximize2 size={16} />}</button></div></div>
    <div className="pipeline-graph-toolbar"><div className="pipeline-legend"><span><i className="running" />运行中</span><span><i className="paused" />已暂停</span><span><i className="failed" />异常</span><span className="throughput-legend"><i />线宽表示吞吐占比</span></div><div className="topology-controls"><span className="topology-sample-time"><i />{sampleTime} · 2s</span><button onClick={() => changeZoom(-.1)} disabled={zoom <= .62} title="缩小" aria-label="缩小拓扑"><Minus size={14} /></button><button className="topology-zoom-value" onClick={() => { setAutoFit(false); setZoom(1); }} title="恢复 100%">{Math.round(zoom * 100)}%</button><button onClick={() => changeZoom(.1)} disabled={zoom >= 1.5} title="放大" aria-label="放大拓扑"><Plus size={14} /></button><button className="fit-graph-button" onClick={() => { setAutoFit(true); fitGraph(); }} title="适应画布"><RotateCcw size={13} />适应</button></div></div>
    <div className="pipeline-topology-workspace">
      <div className="pipeline-graph-scroll" ref={graphViewportRef}>
        <div className="pipeline-graph-scale" style={{ width: GRAPH_WIDTH * zoom, height: model.height * zoom }}>
          <div className="pipeline-graph" role="group" aria-label={title} style={{ transform: `scale(${zoom})`, height: model.height }}>
            <svg className="pipeline-edges" width={GRAPH_WIDTH} height={model.height} role="group" aria-label="数据链路连线">
              <defs><marker id="pipeline-arrow" viewBox="0 0 6 6" refX="5" refY="3" markerWidth="7" markerHeight="7" markerUnits="userSpaceOnUse" orient="auto-start-reverse"><path d="M 0 0 L 6 3 L 0 6 z" fill="context-stroke" /></marker></defs>
              {model.edges.map((edge) => {
                const selected = selectedGroupId === edge.id || Boolean(selectedPipelineId && edge.group.pipelines.some((pipeline) => pipeline.id === selectedPipelineId));
                const dimmed = hoveredEdgeId ? hoveredEdgeId !== edge.id : Boolean(selectedGroupId && selectedGroupId !== edge.id);
                return <g key={edge.id} className={cx('pipeline-edge-group', dimmed && 'dimmed')} role="button" tabIndex={0} aria-label={mode === 'grouped' ? `查看聚合连线 ${edge.group.label}，${edge.group.pipelines.length} 条链路` : `聚焦链路 ${edge.group.label}`} onClick={() => mode === 'grouped' ? selectGroup(edge) : selectPipeline(edge.group.pipelines[0]?.id)} onMouseEnter={() => setHoveredEdgeId(edge.id)} onMouseLeave={() => setHoveredEdgeId(null)} onFocus={() => setHoveredEdgeId(edge.id)} onBlur={() => setHoveredEdgeId(null)} onKeyDown={(event) => { if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); mode === 'grouped' ? selectGroup(edge) : selectPipeline(edge.group.pipelines[0]?.id); } }}>
                  <path d={edge.path} className={cx('pipeline-edge', edge.group.status, selected && 'selected')} style={{ '--edge-pressure': 1.2 + edge.group.throughput / model.maximum * 2.2 } as CSSProperties} vectorEffect="non-scaling-stroke" markerEnd="url(#pipeline-arrow)" />
                  <path d={edge.path} className="pipeline-edge-hit" vectorEffect="non-scaling-stroke" />
                  {mode === 'grouped' && <g className="pipeline-edge-label" transform={`translate(${edge.labelX} ${edge.labelY})`}><rect x="-48" y="-10" width="96" height="20" rx="5" /><text textAnchor="middle" dominantBaseline="middle">{edge.group.pipelines.length} 条 · {formatNumber(edge.group.throughput)} evt/s</text></g>}
                </g>;
              })}
            </svg>
            <div className="graph-column-label source-label">01 · SOURCES <span>{model.sources.length}</span></div><div className="graph-column-label compute-label">02 · PROCESSING</div><div className="graph-column-label destination-label">03 · DESTINATIONS</div>
            {model.nodes.map((node) => {
              const Icon = nodeIcons[node.kind];
              const activeRoutes = runningPipelines(node.pipelines).length;
              const routeActive = Boolean(active && node.pipelines.some((pipeline) => pipeline.id === active.id));
              const dimmed = Boolean(hoveredEdge && !hoveredEdge.nodeIds.includes(node.id));
              const selected = selectedNode.id === node.id && inspector === 'node';
              return <button key={node.id} className={cx('topology-node', node.kind, selected && 'selected', routeActive && 'route-active', dimmed && 'dimmed')} style={{ left: node.x, top: node.y, width: node.width, height: node.height }} onClick={() => { setSelectedNodeId(node.id); setSelectedGroupId(null); setInspector('node'); }} aria-label={`查看 ${node.name} 节点详情，${statusLabels[getNodeStatus(node)]}`} aria-pressed={selected}>
                <span className="topology-node-header"><span className="topology-node-icon"><Icon size={16} /></span><span><strong>{node.name}</strong><small>{node.subtitle}</small></span><i className={cx('topology-node-state', getNodeStatus(node))} /></span>
                <span className="topology-node-chart"><NodeChart node={node} /></span>
                <span className="topology-node-footer"><span>{activeRoutes} / {node.pipelines.length} 条活跃</span><b>{formatNumber(totalThroughput(node.pipelines))}<small> evt/s</small></b></span>
              </button>;
            })}
            {model.ports.map((port) => <i key={port.id} aria-hidden="true" className={cx('graph-port', port.status)} style={{ left: port.x - 4, top: port.y - 4 }} />)}
          </div>
        </div>
      </div>
      <aside className="topology-details" aria-label="拓扑检查器">
        <div className={cx('inspector-tabs', mode === 'grouped' && 'three')}>{mode === 'grouped' && <button className={inspector === 'group' ? 'active' : ''} disabled={!selectedGroup} onClick={() => setInspector('group')} aria-pressed={inspector === 'group'}><Layers3 size={14} />分组</button>}<button className={inspector === 'route' ? 'active' : ''} disabled={!active} onClick={() => setInspector('route')} aria-pressed={inspector === 'route'}><GitBranch size={14} />链路</button><button className={inspector === 'node' ? 'active' : ''} onClick={() => { setSelectedGroupId(null); setInspector('node'); }} aria-pressed={inspector === 'node'}><Box size={14} />节点</button></div>
        <div className="topology-details-scroll">{inspector === 'group' && selectedGroup ? <GroupDetails group={selectedGroup} selectedPipelineId={active?.id} onSelectPipeline={selectPipeline} onShowRoutes={() => showGroupRoutes(selectedGroup)} /> : inspector === 'route' && active ? <PipelineDetails pipeline={active} samples={history[active.id] ?? []} events={snapshot.events} flink={model.compute.service} busy={busyPipelineId === active.id} onStatus={onStatus} onShowEvents={onShowEvents} /> : <NodeDetails node={selectedNode} assets={snapshot.assets} selectedPipelineId={active?.id} onSelectPipeline={selectPipeline} onShowRoutes={() => showNodeRoutes(selectedNode)} />}</div>
      </aside>
    </div>
    <div className={cx('selected-stream', !active && !selectedGroup && 'no-selection')}>{selectedGroup && inspector === 'group' ? <><Layers3 size={14} /><span>聚合连线</span><strong>{selectedGroup.label}</strong><StatusBadge status={selectedGroup.status} /><i /><span>{selectedGroup.pipelines.length} 条链路</span><b>{formatNumber(selectedGroup.throughput)}<small> evt/s</small></b><button className="clear-focus" onClick={() => { setSelectedGroupId(null); setInspector(active ? 'route' : 'node'); }} title="清除分组聚焦" aria-label="清除分组聚焦"><X size={14} /></button></> : active ? <><GitBranch size={14} /><span>{mode === 'focused' ? '局部血缘' : '聚焦链路'}</span><strong>{active.name}</strong><StatusBadge status={active.status} /><i /><span>{active.source}</span><ArrowRight size={12} /><span>{active.target}</span><b>{formatNumber(active.throughput)}<small> evt/s</small></b><span className="selected-stream-latency">P95 {formatNumber(active.latency)} ms</span><span className="selected-stream-note"><CheckCircle2 size={12} />Checkpoint {active.checkpoint}</span><button className="clear-focus" onClick={() => selectPipeline(undefined)} title="清除链路聚焦" aria-label="清除链路聚焦"><X size={14} /></button></> : <><GitBranch size={14} /><span>未聚焦链路</span><strong>{mode === 'grouped' ? '点击聚合连线查看组内链路，或选择节点检查运行状态' : '点击连线或链路行，查看实时性能与运行配置'}</strong><span className="selected-stream-note"><Clock3 size={12} />当前会话最多保留 30 个采样点</span></>}</div>
  </section>;
}
