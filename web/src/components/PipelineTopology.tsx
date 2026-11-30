import { useMemo, useState } from 'react';
import type { CSSProperties } from 'react';
import { ArrowRight, Box, CheckCircle2, Cpu, Database, ExternalLink, GitBranch, Layers3, MemoryStick, Radio, Server, Waves, Zap } from 'lucide-react';
import type { Pipeline, Service, Snapshot } from '../types';
import { getClusterNodes } from '../resources';
import { cx, formatNumber } from '../utils';

type NodeKind = 'source' | 'compute' | 'table' | 'olap' | 'storage';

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
}

interface EdgeModel {
  id: string;
  path: string;
  pipeline?: Pipeline;
  selected: boolean;
}

const nodeIcons = { source: Database, compute: Waves, table: Layers3, olap: Zap, storage: Box };
const sourceOrder = ['PostgreSQL', 'Kafka', 'MySQL', 'Oracle'];

function averageLatency(pipelines: Pipeline[]) {
  const active = pipelines.filter((pipeline) => pipeline.status === 'running');
  if (!active.length) return 0;
  return Math.round(active.reduce((sum, pipeline) => sum + pipeline.latency, 0) / active.length);
}

function totalThroughput(pipelines: Pipeline[]) {
  return pipelines.reduce((sum, pipeline) => sum + pipeline.throughput, 0);
}

function horizontalCurve(x1: number, y1: number, x2: number, y2: number) {
  const direction = x2 >= x1 ? 1 : -1;
  const bend = Math.max(45, Math.abs(x2 - x1) * .42) * direction;
  return `M ${x1} ${y1} C ${x1 + bend} ${y1}, ${x2 - bend} ${y2}, ${x2} ${y2}`;
}

function RouteLoadBars({ pipelines }: { pipelines: Pipeline[] }) {
  const maximum = Math.max(1, ...pipelines.map((pipeline) => pipeline.throughput));
  return <div className="node-route-bars">{pipelines.slice(0, 3).map((pipeline) => <div key={pipeline.id} title={`${pipeline.name} · ${formatNumber(pipeline.throughput)} evt/s`}>
    <span>{pipeline.target.split(' / ')[0]}</span><div><i className={pipeline.status} style={{ width: `${pipeline.throughput / maximum * 100}%` }} /></div><b>{formatNumber(pipeline.throughput)}</b>
  </div>)}</div>;
}

function Gauge({ value, label }: { value: number; label: string }) {
  const clamped = Math.max(0, Math.min(100, value));
  const circumference = 2 * Math.PI * 24;
  return <div className="node-gauge"><svg viewBox="0 0 60 60" aria-label={`${label} ${clamped}%`}><circle cx="30" cy="30" r="24" className="node-gauge-track" /><circle cx="30" cy="30" r="24" className={cx('node-gauge-value', clamped >= 85 && 'high', clamped >= 65 && clamped < 85 && 'medium')} strokeDasharray={`${circumference * clamped / 100} ${circumference}`} /></svg><span><strong>{clamped}<small>%</small></strong><small>{label}</small></span></div>;
}

function ComputeChart({ service, pipelines }: { service?: Service; pipelines: Pipeline[] }) {
  const parallelism = pipelines.reduce((sum, pipeline) => sum + pipeline.parallelism, 0);
  return <div className="node-compute-chart"><div className="node-gauge-pair"><Gauge value={service?.cpu ?? 0} label="CPU" /><Gauge value={service?.memory ?? 0} label="MEM" /></div><div className="node-parallelism"><span>链路并行度</span><div>{pipelines.map((pipeline) => <i key={pipeline.id} className={pipeline.status} style={{ flexGrow: pipeline.parallelism }} title={`${pipeline.name} · 并行度 ${pipeline.parallelism}`} />)}</div><strong>{parallelism}<small> TOTAL SLOTS</small></strong></div></div>;
}

function LatencyChart({ pipelines }: { pipelines: Pipeline[] }) {
  return <div className="node-latency-bars">{pipelines.slice(0, 3).map((pipeline) => <div key={pipeline.id} title={`${pipeline.name} · P95 ${pipeline.latency} ms`}><span>{pipeline.source}</span><div><i className={cx(pipeline.latency > 300 && 'high')} style={{ width: `${Math.min(100, pipeline.latency / 500 * 100)}%` }} /></div><b>{pipeline.latency}<small> ms</small></b></div>)}</div>;
}

function OlapChart({ service, pipelines }: { service?: Service; pipelines: Pipeline[] }) {
  return <div className="node-olap-chart"><div className="node-vertical-meters">{[['CPU', service?.cpu ?? 0], ['MEM', service?.memory ?? 0]].map(([label, raw]) => { const value = Number(raw); return <div key={label}><div><i className={cx(value >= 85 && 'high')} style={{ height: `${Math.max(0, Math.min(100, value))}%` }} /></div><strong>{value}%</strong><small>{label}</small></div>; })}</div><div className="node-olap-latency"><span>平均 P95 延迟</span><strong>{averageLatency(pipelines)}<small> ms</small></strong><div><i style={{ width: `${Math.min(100, averageLatency(pipelines) / 500 * 100)}%` }} /></div><small>{service?.healthyNodes ?? 0} / {service?.nodes ?? 0} 节点在线</small></div></div>;
}

function StorageChart({ service }: { service?: Service }) {
  const nodes = service ? getClusterNodes(service) : [];
  return <div className="node-storage-chart"><div className="node-health-grid">{nodes.map((node) => <i key={node.id} className={node.online ? 'online' : 'offline'} title={`${node.name} · ${node.online ? 'ONLINE' : 'OFFLINE'}`}><Server size={12} /></i>)}</div><div><strong>{service?.healthyNodes ?? 0} / {service?.nodes ?? 0}</strong><span>存储节点在线</span></div><b>EC 2+2</b></div>;
}

function NodeChart({ node }: { node: TopologyNodeModel }) {
  if (node.kind === 'source') return <RouteLoadBars pipelines={node.pipelines} />;
  if (node.kind === 'compute') return <ComputeChart service={node.service} pipelines={node.pipelines} />;
  if (node.kind === 'table') return <LatencyChart pipelines={node.pipelines} />;
  if (node.kind === 'olap') return <OlapChart service={node.service} pipelines={node.pipelines} />;
  return <StorageChart service={node.service} />;
}

function NodeDetails({ node, assets, selectedPipelineId, onSelectPipeline }: { node: TopologyNodeModel; assets: Snapshot['assets']; selectedPipelineId?: string; onSelectPipeline: (id: string) => void }) {
  const active = node.pipelines.filter((pipeline) => pipeline.status === 'running').length;
  const snapshots = assets.reduce((sum, asset) => sum + asset.snapshots, 0);
  return <aside className="topology-details" aria-label={`${node.name} 节点详情`}>
    <div className="topology-details-heading"><div><span>NODE DETAILS</span><h3>{node.name}</h3></div><span className={cx('topology-kind', node.kind)}>{node.kind.toUpperCase()}</span></div>
    <div className="topology-detail-metrics">
      <div><span>关联链路</span><strong>{active}<small> / {node.pipelines.length} 活跃</small></strong></div>
      <div><span>聚合吞吐</span><strong>{formatNumber(totalThroughput(node.pipelines))}<small> evt/s</small></strong></div>
      <div><span>平均 P95</span><strong>{averageLatency(node.pipelines)}<small> ms</small></strong></div>
      {node.service ? <div><span>健康节点</span><strong>{node.service.healthyNodes}<small> / {node.service.nodes}</small></strong></div> : <div><span>对象类型</span><strong className="detail-text-value">{node.kind === 'source' ? '数据源' : '表格式'}</strong></div>}
    </div>
    {node.service && <div className="topology-resource-detail"><div><Cpu size={13} /><span>CPU</span><b>{node.service.cpu}%</b></div><div><MemoryStick size={13} /><span>内存</span><b>{node.service.memory}%</b></div><div><Radio size={13} /><span>响应</span><b>{node.service.latency} ms</b></div><code>{node.service.endpoint}</code></div>}
    {node.kind === 'table' && <div className="topology-definition-detail"><Layers3 size={15} /><span>开放表格式目标</span><strong>{assets.length} 张表 · {formatNumber(snapshots)} 个快照</strong><small>格式定义不承担运行节点指标</small></div>}
    {node.kind === 'storage' && <div className="topology-definition-detail"><Box size={15} /><span>对象存储底座</span><strong>EC 2+2 · {assets.length} 张关联表</strong><small>承载 Iceberg 数据对象</small></div>}
    <div className="topology-details-routes"><div><span>CONNECTED ROUTES</span><small>{node.pipelines.length}</small></div>{node.pipelines.map((pipeline) => <button key={pipeline.id} className={cx(selectedPipelineId === pipeline.id && 'selected')} onClick={() => onSelectPipeline(pipeline.id)}><i className={pipeline.status} /><span><strong>{pipeline.name}</strong><small>{pipeline.source} → {pipeline.target}</small></span><b>{formatNumber(pipeline.throughput)}<small> evt/s</small></b></button>)}</div>
    {node.service?.url && <a className="topology-console-link" href={node.service.url} target="_blank" rel="noreferrer">打开原生控制台<ExternalLink size={13} /></a>}
  </aside>;
}

export default function PipelineTopology({ snapshot, selectedPipelineId, onSelectPipeline }: { snapshot: Snapshot; selectedPipelineId?: string; onSelectPipeline: (id: string) => void }) {
  const [selectedNodeId, setSelectedNodeId] = useState('flink');
  const model = useMemo(() => {
    const sources = Array.from(new Set(snapshot.pipelines.map((pipeline) => pipeline.source))).sort((a, b) => {
      const aIndex = sourceOrder.indexOf(a);
      const bIndex = sourceOrder.indexOf(b);
      return (aIndex < 0 ? sourceOrder.length : aIndex) - (bIndex < 0 ? sourceOrder.length : bIndex);
    });
    const service = (id: string) => snapshot.services.find((item) => item.id === id);
    const sourceNodes: TopologyNodeModel[] = sources.map((name, index) => ({ id: `source-${name}`, kind: 'source', name, subtitle: 'SOURCE / INGESTION', x: 20, y: 30 + index * 130, width: 185, height: 110, pipelines: snapshot.pipelines.filter((pipeline) => pipeline.source === name) }));
    const compute: TopologyNodeModel = { id: 'flink', kind: 'compute', name: 'Apache Flink', subtitle: 'STREAM COMPUTE', x: 315, y: 150, width: 210, height: 230, pipelines: snapshot.pipelines, service: service('flink') };
    const iceberg: TopologyNodeModel = { id: 'iceberg', kind: 'table', name: 'Apache Iceberg', subtitle: 'TABLE FORMAT / SINK', x: 645, y: 35, width: 195, height: 190, pipelines: snapshot.pipelines.filter((pipeline) => pipeline.target.toLowerCase().includes('iceberg')) };
    const starrocks: TopologyNodeModel = { id: 'starrocks', kind: 'olap', name: 'StarRocks', subtitle: 'REALTIME OLAP', x: 645, y: 270, width: 195, height: 190, pipelines: snapshot.pipelines.filter((pipeline) => pipeline.target.toLowerCase().includes('starrocks')), service: service('starrocks') };
    const rustfs: TopologyNodeModel = { id: 'rustfs', kind: 'storage', name: 'RustFS', subtitle: 'OBJECT STORAGE', x: 315, y: 440, width: 210, height: 125, pipelines: iceberg.pipelines, service: service('rustfs') };
    const nodes = [...sourceNodes, compute, iceberg, starrocks, rustfs];
    const edges: EdgeModel[] = [];
    const maximum = Math.max(1, ...snapshot.pipelines.map((pipeline) => pipeline.throughput));
    snapshot.pipelines.forEach((pipeline, pipelineIndex) => {
      const source = sourceNodes.find((node) => node.name === pipeline.source);
      if (!source) return;
      const sourceRouteIndex = source.pipelines.findIndex((item) => item.id === pipeline.id);
      const startY = source.y + 55 + (sourceRouteIndex - (source.pipelines.length - 1) / 2) * 8;
      const endY = compute.y + 46 + pipelineIndex * 25;
      edges.push({ id: `${pipeline.id}-in`, path: horizontalCurve(source.x + source.width, startY, compute.x, endY), pipeline, selected: selectedPipelineId === pipeline.id });
      const target = pipeline.target.toLowerCase().includes('iceberg') ? iceberg : starrocks;
      const targetRouteIndex = target.pipelines.findIndex((item) => item.id === pipeline.id);
      const outputY = compute.y + 55 + pipelineIndex * 24;
      const targetY = target.y + 58 + targetRouteIndex * 27;
      edges.push({ id: `${pipeline.id}-out`, path: horizontalCurve(compute.x + compute.width, outputY, target.x, targetY), pipeline, selected: selectedPipelineId === pipeline.id });
      if (target.id === 'iceberg') {
        edges.push({ id: `${pipeline.id}-storage`, path: `M ${iceberg.x + iceberg.width / 2} ${iceberg.y + iceberg.height} C ${iceberg.x + iceberg.width / 2} ${iceberg.y + iceberg.height + 105}, ${rustfs.x + rustfs.width + 85} ${rustfs.y + 62}, ${rustfs.x + rustfs.width} ${rustfs.y + 62}`, pipeline, selected: selectedPipelineId === pipeline.id });
      }
    });
    return { nodes, edges, sources, compute, iceberg, starrocks, rustfs, maximum };
  }, [snapshot.pipelines, snapshot.services, selectedPipelineId]);
  const selectedNode = model.nodes.find((node) => node.id === selectedNodeId) ?? model.compute;
  const active = snapshot.pipelines.find((pipeline) => pipeline.id === selectedPipelineId) ?? snapshot.pipelines[0];
  const running = snapshot.pipelines.filter((pipeline) => pipeline.status === 'running').length;

  return <section className="pipeline-hero panel pipeline-topology-panel">
    <div className="pipeline-hero-top"><div><span>LIVE NODE GRAPH</span><h2>实时数据拓扑</h2></div><div className="stream-status"><Radio size={13} />{running} 条链路正在传输<span>{model.nodes.length} 节点 · {snapshot.pipelines.length} 条通路</span></div></div>
    <div className="pipeline-topology-workspace">
      <div className="pipeline-graph-scroll">
        <div className="pipeline-graph" role="group" aria-label="可点击节点的数据链路拓扑">
          <svg className="pipeline-edges" width="860" height="600" aria-hidden="true">
            {model.edges.map((edge) => <path key={edge.id} d={edge.path} className={cx('pipeline-edge', edge.pipeline?.status, edge.selected && 'selected')} style={{ '--edge-pressure': 1.2 + (edge.pipeline?.throughput ?? 0) / model.maximum * 1.8 } as CSSProperties} vectorEffect="non-scaling-stroke" />)}
          </svg>
          <div className="graph-column-label source-label">SOURCES / 数据源</div><div className="graph-column-label compute-label">PROCESSING / 计算</div><div className="graph-column-label destination-label">DESTINATIONS / 目标</div>
          {model.nodes.map((node) => {
            const Icon = nodeIcons[node.kind];
            const activeRoutes = node.pipelines.filter((pipeline) => pipeline.status === 'running').length;
            return <button key={node.id} className={cx('topology-node', node.kind, selectedNode.id === node.id && 'selected')} style={{ left: node.x, top: node.y, width: node.width, height: node.height }} onClick={() => setSelectedNodeId(node.id)} aria-label={`查看 ${node.name} 节点详情`} aria-pressed={selectedNode.id === node.id}>
              <span className="topology-node-header"><span className="topology-node-icon"><Icon size={16} /></span><span><strong>{node.name}</strong><small>{node.subtitle}</small></span><i className={cx('topology-node-state', activeRoutes > 0 && 'active')} /></span>
              <span className="topology-node-chart"><NodeChart node={node} /></span>
              <span className="topology-node-footer"><span>{activeRoutes} / {node.pipelines.length} 活跃链路</span><b>{formatNumber(totalThroughput(node.pipelines))}<small> evt/s</small></b></span>
            </button>;
          })}
          {snapshot.pipelines.map((pipeline, index) => {
            const source = model.nodes.find((node) => node.id === `source-${pipeline.source}`);
            const target = pipeline.target.toLowerCase().includes('iceberg') ? model.iceberg : model.starrocks;
            const sourceIndex = source?.pipelines.findIndex((item) => item.id === pipeline.id) ?? 0;
            const targetIndex = target.pipelines.findIndex((item) => item.id === pipeline.id);
            return <span key={pipeline.id} aria-hidden="true">
              {source && <i className={cx('graph-port', pipeline.status)} style={{ left: source.x + source.width - 4, top: source.y + 51 + (sourceIndex - (source.pipelines.length - 1) / 2) * 8 }} />}
              <i className={cx('graph-port input', pipeline.status)} style={{ left: model.compute.x - 4, top: model.compute.y + 42 + index * 25 }} />
              <i className={cx('graph-port output', pipeline.status)} style={{ left: model.compute.x + model.compute.width - 4, top: model.compute.y + 51 + index * 24 }} />
              <i className={cx('graph-port input', pipeline.status)} style={{ left: target.x - 4, top: target.y + 54 + targetIndex * 27 }} />
            </span>;
          })}
          <span aria-hidden="true"><i className={cx('graph-port output', model.iceberg.pipelines.some((pipeline) => pipeline.status === 'running') ? 'running' : 'paused')} style={{ left: model.iceberg.x + model.iceberg.width / 2 - 4, top: model.iceberg.y + model.iceberg.height - 4 }} /><i className={cx('graph-port input', model.iceberg.pipelines.some((pipeline) => pipeline.status === 'running') ? 'running' : 'paused')} style={{ left: model.rustfs.x + model.rustfs.width - 4, top: model.rustfs.y + 58 }} /></span>
        </div>
      </div>
      <NodeDetails node={selectedNode} assets={snapshot.assets} selectedPipelineId={active?.id} onSelectPipeline={onSelectPipeline} />
    </div>
    {active && <div className="selected-stream"><GitBranch size={14} /><span>当前聚焦</span><strong>{active.name}</strong><i /><span>{active.source}</span><ArrowRight size={12} /><span>{active.target}</span><b>{formatNumber(active.throughput)} evt/s</b><span className="selected-stream-note"><CheckCircle2 size={12} />连线粗细表示当前吞吐占比</span></div>}
  </section>;
}
