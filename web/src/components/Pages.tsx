import { useEffect, useMemo, useState } from 'react';
import { ArrowRight, ArrowUpRight, Box, Braces, CheckCircle2, CirclePause, CirclePlay, Clock3, Cpu, Database, FileClock, Filter, GitBranch, Layers3, ListFilter, MemoryStick, MoreHorizontal, Plus, RefreshCw, Search, Server, ShieldCheck, Sparkles, TerminalSquare, Waves, X, Zap } from 'lucide-react';
import type { Asset, GeneratorConfig, GeneratorFault, GeneratorScenario, Pipeline, Service, Snapshot } from '../types';
import { AreaChart, RadialGauge } from './Charts';
import GeneratorControl from './GeneratorControl';
import PipelineTopology from './PipelineTopology';
import { cx, formatNumber } from '../utils';
import { getRuntimeClusters } from '../resources';
import { useTheme } from '../theme/ThemeProvider';

export function WorkspaceHeading({ code, title, description, children }: { code: string; title: string; description: string; children?: React.ReactNode }) {
  return <section className="page-heading compact"><div><div className="eyebrow"><span>{code}</span><i /><span>LAKEVIEW CONTROL PLANE</span></div><h1>{title}<span className="title-dot">.</span></h1><p>{description}</p></div><div className="heading-actions">{children}</div></section>;
}

function StatePill({ status }: { status: string }) {
  return <span className={cx('status-pill', status)}><i />{status === 'running' || status === 'healthy' ? status === 'healthy' ? '健康' : '运行中' : status === 'paused' ? '已暂停' : status === 'failed' ? '异常' : status === 'degraded' ? '降级' : '离线'}</span>;
}

export function PipelinesPage({ snapshot, onCreate, onStatus }: { snapshot: Snapshot; onCreate: () => void; onStatus: (id: string, action: 'pause' | 'resume') => Promise<void> }) {
  const [query, setQuery] = useState('');
  const [status, setStatus] = useState('all');
  const [selected, setSelected] = useState(snapshot.pipelines[0]?.id);
  const [busy, setBusy] = useState<string | null>(null);
  const filtered = snapshot.pipelines.filter((pipeline) => (status === 'all' || pipeline.status === status) && `${pipeline.name}${pipeline.source}${pipeline.target}`.toLowerCase().includes(query.toLowerCase()));
  const active = snapshot.pipelines.find((pipeline) => pipeline.id === selected) ?? snapshot.pipelines[0];
  const toggle = async (pipeline: Pipeline) => {
    setBusy(pipeline.id);
    try { await onStatus(pipeline.id, pipeline.status === 'running' ? 'pause' : 'resume'); } finally { setBusy(null); }
  };
  return <div className="page">
    <WorkspaceHeading code="STREAM ORCHESTRATION" title="数据链路" description="编排、监控并治理每一条实时数据通路">
      <div className="heading-stat"><span>当前链路在线率</span><strong>{snapshot.pipelines.length ? (snapshot.pipelines.filter((pipeline) => pipeline.status === 'running').length / snapshot.pipelines.length * 100).toFixed(2) : '0.00'}<small>%</small></strong></div>
      <button className="primary-action" onClick={onCreate}><span className="action-orbit"><Plus size={17} /></span><span>构筑同步链路<small>NEW DATA PIPELINE</small></span><ArrowUpRight size={16} /></button>
    </WorkspaceHeading>
    <PipelineTopology snapshot={snapshot} selectedPipelineId={active?.id} onSelectPipeline={setSelected} />
    <section className="panel data-panel">
      <div className="data-toolbar"><div className="search-field"><Search size={15} /><input value={query} onChange={(e) => setQuery(e.target.value)} placeholder="搜索链路、数据源或目标表" /><kbd>/</kbd></div><div className="filter-tabs">{[['all', '全部'], ['running', '运行中'], ['paused', '已暂停']].map(([value, label]) => <button key={value} className={status === value ? 'active' : ''} onClick={() => setStatus(value)}>{label}<span>{value === 'all' ? snapshot.pipelines.length : snapshot.pipelines.filter((p) => p.status === value).length}</span></button>)}</div><button className="filter-button" onClick={() => { setQuery(''); setStatus('all'); }} title="重置筛选"><ListFilter size={15} />重置</button></div>
      <div className="data-table pipeline-table"><div className="data-table-head"><span>链路 / 标识</span><span>数据通路</span><span>吞吐 / 延迟</span><span>Checkpoint</span><span>状态</span><span>操作</span></div>
        {filtered.map((pipeline) => <div className={cx('data-table-row', selected === pipeline.id && 'selected')} key={pipeline.id} onClick={() => setSelected(pipeline.id)}>
          <span className="name-cell"><span className="pipeline-glyph"><GitBranch size={15} /></span><span><strong>{pipeline.name}</strong><small>{pipeline.id.toUpperCase()}</small></span></span>
          <span className="route-cell"><b>{pipeline.source}</b><i><ArrowRight size={12} /></i><b>{pipeline.target}</b></span>
          <span className="throughput-cell"><strong>{formatNumber(pipeline.throughput)} <small>evt/s</small></strong><small>P95 {pipeline.latency} ms · 并行度 {pipeline.parallelism}</small></span>
          <span className="checkpoint-cell"><CheckCircle2 size={14} /><span><strong>{pipeline.checkpoint}</strong><small>状态一致</small></span></span>
          <StatePill status={pipeline.status} />
          <span className="row-actions"><button disabled={busy === pipeline.id} onClick={(e) => { e.stopPropagation(); void toggle(pipeline); }} title={pipeline.status === 'running' ? '暂停链路' : '恢复链路'}>{busy === pipeline.id ? <RefreshCw size={15} className="spin" /> : pipeline.status === 'running' ? <CirclePause size={16} /> : <CirclePlay size={16} />}</button><button onClick={(e) => { e.stopPropagation(); setSelected(pipeline.id); }} title="查看链路"><MoreHorizontal size={16} /></button></span>
        </div>)}
        {!filtered.length && <div className="empty-state"><Search size={28} /><strong>没有匹配的数据链路</strong><span>调整关键词或状态筛选后重试</span></div>}
      </div>
    </section>
  </div>;
}

export function AssetsPage({ snapshot }: { snapshot: Snapshot }) {
  const [query, setQuery] = useState('');
  const [selectedId, setSelectedId] = useState(snapshot.assets[0]?.id);
  const assets = snapshot.assets.filter((asset) => `${asset.name}${asset.namespace}${asset.owner}`.toLowerCase().includes(query.toLowerCase()));
  const selected = snapshot.assets.find((asset) => asset.id === selectedId);
  const totalRows = snapshot.assets.reduce((sum, asset) => {
    const value = Number.parseFloat(asset.rows.replaceAll(',', ''));
    return sum + value * (asset.rows.includes('亿') ? 1 : asset.rows.includes('万') ? .0001 : .00000001);
  }, 0);
  const averageQuality = snapshot.assets.length ? snapshot.assets.reduce((sum, asset) => sum + asset.quality, 0) / snapshot.assets.length : 0;
  return <div className="page">
    <WorkspaceHeading code="UNIFIED DATA CATALOG" title="湖仓资产" description="以 Apache Iceberg 为开放底座，统一管理数据、模式与快照">
      <div className="catalog-badges"><span><Layers3 size={13} />ICEBERG V2</span><span><ShieldCheck size={13} />ACID VERIFIED</span></div>
      <button className="secondary-action" onClick={() => setQuery('')}><RefreshCw size={15} />刷新目录</button>
    </WorkspaceHeading>
    <section className="asset-stat-grid"><div className="panel"><Database size={18} /><span>数据表</span><strong>{snapshot.assets.length}<small>张核心表</small></strong><p>跨 {new Set(snapshot.assets.map((asset) => asset.owner)).size} 个数据域</p></div><div className="panel"><Braces size={18} /><span>总记录规模</span><strong>{totalRows.toFixed(2)}<small>亿行</small></strong><p>按当前目录资产求和</p></div><div className="panel"><FileClock size={18} /><span>Iceberg 快照</span><strong>{formatNumber(snapshot.assets.reduce((sum, asset) => sum + asset.snapshots, 0))}<small>个</small></strong><p>支持时间旅行</p></div><div className="panel"><ShieldCheck size={18} /><span>平均质量分</span><strong>{averageQuality.toFixed(2)}<small>/ 100</small></strong><p>按当前目录资产计算</p></div></section>
    <section className={cx('asset-layout', !selected && 'no-inspector')}>
      <article className="panel data-panel">
        <div className="data-toolbar"><div className="search-field"><Search size={15} /><input value={query} onChange={(e) => setQuery(e.target.value)} placeholder="搜索表、命名空间或数据域" /></div><button className="filter-button" onClick={() => setQuery('')}><Filter size={14} />清除筛选</button></div>
        <div className="data-table asset-table"><div className="data-table-head"><span>表 / 命名空间</span><span>记录 / 大小</span><span>快照</span><span>新鲜度</span><span>质量</span></div>
          {assets.map((asset) => <button className={cx('data-table-row', selected?.id === asset.id && 'selected')} key={asset.id} onClick={() => setSelectedId(asset.id)}><span className="name-cell"><span className="table-glyph"><Database size={15} /></span><span><strong>{asset.name}</strong><small>{asset.namespace}</small></span></span><span><strong>{asset.rows}</strong><small>{asset.size}</small></span><span><GitBranch size={12} />{formatNumber(asset.snapshots)}</span><span className="freshness"><i />{asset.freshness}</span><span className="quality-cell"><strong>{asset.quality}</strong><div><i style={{ width: `${asset.quality}%` }} /></div></span></button>)}
        </div>
      </article>
      {selected && <AssetInspector asset={selected} onClose={() => setSelectedId('')} />}
    </section>
  </div>;
}

function AssetInspector({ asset, onClose }: { asset: Asset; onClose: () => void }) {
  const [showTimeTravel, setShowTimeTravel] = useState(false);
  return <aside className="panel asset-inspector"><div className="inspector-top"><span>TABLE INSPECTOR</span><button onClick={onClose}><X size={14} /></button></div><div className="asset-glyph-large"><Layers3 size={26} /><i /></div><h2>{asset.name}</h2><p>{asset.namespace} · {asset.format}</p><div className="asset-tags"><span>PARQUET</span><span>ZSTD</span><span>OPTIMIZED</span></div><div className="inspector-metrics"><div><span>存储大小</span><strong>{asset.size}</strong></div><div><span>记录数</span><strong>{asset.rows}</strong></div></div><div className="schema-block"><div><span>SCHEMA EVOLUTION</span><small>v18</small></div>{[['order_id', 'LONG', '#71e8d0'], ['event_time', 'TIMESTAMPTZ', '#80b8ff'], ['customer_id', 'LONG', '#71e8d0'], ['payload', 'STRUCT<…>', '#c5a2ff']].map(([name, type, color]) => <div className="schema-row" key={name}><i style={{ background: color }} /><strong>{name}</strong><span>{type}</span></div>)}</div><div className="snapshot-timeline"><div><span>SNAPSHOT TIMELINE</span><button title="快照信息"><FileClock size={13} /></button></div><div className="snapshot-track">{[38, 62, 47, 78, 52, 88, 68, 94].map((height, index) => <i key={index} style={{ height: `${height}%` }} className={index === 7 ? 'active' : ''} />)}</div><p><GitBranch size={12} />最新快照 <strong>841902761</strong> · {asset.freshness}</p></div><button className="inspector-action" onClick={() => setShowTimeTravel(!showTimeTravel)}><Clock3 size={15} />{showTimeTravel ? '收起查询模板' : '生成时间旅行查询'}<ArrowUpRight size={14} /></button>{showTimeTravel && <pre className="time-travel-query">SELECT * FROM {asset.namespace}.{asset.name}\nVERSION AS OF 841902761;</pre>}</aside>;
}

export function InfrastructurePage({ snapshot, onService, onRefresh }: { snapshot: Snapshot; onService: (service: Service) => void; onRefresh: () => void }) {
  const { theme } = useTheme();
  const [selected, setSelected] = useState('all');
  const visibleServices = theme === 'helios' ? getRuntimeClusters(snapshot.services) : snapshot.services;
  const services = selected === 'all' ? visibleServices : visibleServices.filter((service) => service.id === selected);
  const healthyNodes = visibleServices.reduce((sum, service) => sum + service.healthyNodes, 0);
  const totalNodes = visibleServices.reduce((sum, service) => sum + service.nodes, 0);
  const clusterHealth = totalNodes ? healthyNodes / totalNodes * 100 : 0;
  return <div className="page">
    <WorkspaceHeading code="DISTRIBUTED RUNTIME" title="计算与存储" description="原生 Podman 容器编排 · 分布式节点与资源池实时透视">
      <div className="runtime-chip"><span className="live-dot" /><div><strong>PODMAN / LAKEVIEW</strong><small>8 vCPU · 8 GiB PROFILE</small></div></div>
      <button className="secondary-action" onClick={onRefresh}><RefreshCw size={15} />同步节点状态</button>
    </WorkspaceHeading>
    <section className="infrastructure-summary panel"><div className="infra-ring"><RadialGauge value={clusterHealth} label={clusterHealth.toFixed(1)} sublabel="CLUSTER HEALTH" /></div><div><span>CLUSTER FABRIC</span><h2>LakeView 本地分布式集群</h2><p>所有工作负载运行在独立 Podman 网络 <code>lakeview-net</code></p></div><div className="infra-summary-stat"><span>运行容器</span><strong>{healthyNodes}<small>/ {totalNodes}</small></strong></div><div className="infra-summary-stat"><span>可用算力</span><strong>128<small>vCPU</small></strong></div><div className="infra-summary-stat"><span>对象冗余</span><strong>EC 2+2<small>4 NODES</small></strong></div></section>
    <div className="filter-tabs infrastructure-tabs">{[['all', '全部服务'], ...visibleServices.map((s) => [s.id, s.name])].map(([id, label]) => <button key={id} className={selected === id ? 'active' : ''} onClick={() => setSelected(id)}>{label}</button>)}</div>
    <section className="service-card-grid">{services.map((service) => <article className="panel service-card" key={service.id} onClick={() => onService(service)}><div className="service-card-top"><span className={cx('service-logo large', service.id)}>{service.id === 'flink' ? <Waves size={21} /> : service.id === 'rustfs' ? <Box size={21} /> : service.id === 'iceberg' ? <Layers3 size={21} /> : <Zap size={21} />}</span><StatePill status={service.status} /></div><span className="service-role">{service.role}</span><h2>{service.name}</h2><p>{service.description}</p><div className="service-version"><span>VERSION {service.version}</span><code>{service.endpoint}</code></div><div className="service-resource"><span><Cpu size={12} />CPU <b>{service.cpu}%</b></span><div><i style={{ width: `${service.cpu}%` }} /></div></div><div className="service-resource"><span><MemoryStick size={12} />MEMORY <b>{service.memory}%</b></span><div><i style={{ width: `${service.memory}%` }} /></div></div><div className="node-matrix"><div><span>分布式节点</span><strong>{service.healthyNodes} / {service.nodes}</strong></div><div>{Array.from({ length: service.nodes }, (_, index) => <span key={index} className={index < service.healthyNodes ? 'online' : 'offline'}><Server size={13} /><small>{index === 0 ? 'controller' : `worker-0${index}`}</small><i /></span>)}</div></div><button className="service-card-action">进入服务控制面<ArrowUpRight size={14} /></button></article>)}</section>
    <section className="panel container-terminal"><div><TerminalSquare size={16} /><span>PODMAN RUNTIME</span><i />NATIVE CONTAINER FABRIC</div><code><span>$</span> podman ps --filter name=lakeview --format json</code><span><CheckCircle2 size={13} />健康检查由 Go 控制面每 10 秒执行</span></section>
  </div>;
}

interface ObservabilityPageProps {
  snapshot: Snapshot;
  onGeneratorConfig: (config: GeneratorConfig) => Promise<void>;
  onGeneratorScenario: (scenario: Exclude<GeneratorScenario, 'custom'>) => Promise<void>;
  onGeneratorFault: (fault: GeneratorFault, active: boolean) => Promise<void>;
  onClearGeneratorFaults: () => Promise<void>;
}

export function ObservabilityPage({ snapshot, onGeneratorConfig, onGeneratorScenario, onGeneratorFault, onClearGeneratorFaults }: ObservabilityPageProps) {
  const [range, setRange] = useState(60);
  const [level, setLevel] = useState('all');
  const [paused, setPaused] = useState(false);
  const [visibleEvents, setVisibleEvents] = useState(snapshot.events);
  const sampleCount = Math.min(snapshot.throughputSeries.length, Math.ceil(range / 2) + 1);
  const values = snapshot.throughputSeries.slice(-sampleCount);
  const baseline = snapshot.throughputBaseline.slice(-sampleCount);
  const throughputMetric = snapshot.metrics.find((metric) => metric.id === 'throughput');
  const trendLabels = useMemo(() => {
    const end = Date.parse(snapshot.timestamp);
    return Array.from({ length: 4 }, (_, index) => {
      const sample = Math.round(index / 3 * Math.max(0, values.length - 1));
      return new Date(end - (values.length - 1 - sample) * 2000).toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false });
    });
  }, [snapshot.timestamp, values.length]);

  useEffect(() => {
    if (!paused) setVisibleEvents(snapshot.events);
  }, [paused, snapshot.events]);

  const logs = visibleEvents.map((event) => ({ ...event, message: `${event.title} — ${event.detail}` }));
  return <div className="page">
    <WorkspaceHeading code="OBSERVABILITY HORIZON" title="运维观测" description="从一次业务写入到一次分析查询，追踪完整的数据生命轨迹">
      <div className="time-selector">{[30, 60, 90].map((item) => <button className={range === item ? 'active' : ''} key={item} onClick={() => setRange(item)}>{item}S</button>)}</div><button className="secondary-action" onClick={() => setPaused(!paused)}>{paused ? <CirclePlay size={15} /> : <CirclePause size={15} />}{paused ? '继续日志' : '暂停日志'}</button>
    </WorkspaceHeading>
    <GeneratorControl config={snapshot.generator} pipelines={snapshot.pipelines} onConfig={onGeneratorConfig} onScenario={onGeneratorScenario} onFault={onGeneratorFault} onClearFaults={onClearGeneratorFaults} />
    <section className="observability-grid"><article className="panel observability-chart"><div className="panel-title"><div><span>END-TO-END PERFORMANCE</span><h2>全链路性能矩阵</h2></div><div className="chart-legend"><span><i />吞吐 evt/s</span><span><i />正常流量基线</span></div></div><div className="observability-value"><strong>{throughputMetric?.value}K</strong><span className={cx('metric-delta', throughputMetric?.trend)}>{throughputMetric?.delta}</span><small>采样窗口 {range}S · 2s 分辨率</small></div><AreaChart values={values} secondary={baseline} labels={trendLabels} unit="K evt/s" /><div className="performance-breakdown">{snapshot.observability.stages.map((stage) => <div key={stage.id}><span>{stage.name}</span><div><i style={{ width: `${stage.share}%` }} /></div><strong>{stage.latency.toFixed(1)} ms</strong></div>)}</div></article>
      <aside className="panel slo-panel"><div className="panel-title"><div><span>SLO GUARDIAN</span><h2>服务质量目标</h2></div><ShieldCheck size={18} /></div>{snapshot.observability.slos.map((slo) => <div className="slo-row" key={slo.id}><div><span>{slo.name}</span><strong>{slo.value.toFixed(3)}%</strong></div><div><i style={{ width: `${slo.value}%` }} /></div><small>目标 {slo.target.toFixed(2)}% · {slo.window}</small></div>)}<div className="error-budget"><Sparkles size={20} /><div><span>剩余错误预算</span><strong>{snapshot.observability.errorBudget.toFixed(1)}%</strong><small>{snapshot.observability.errorBudget <= 0 ? '已耗尽 · 建议停止加压' : snapshot.observability.errorBudget < 25 ? '预算紧张 · 建议清除故障' : '预算充足 · 当前场景可控'}</small></div></div></aside></section>
    <section className="panel logs-panel"><div className="logs-toolbar"><div><TerminalSquare size={16} /><strong>实时日志流</strong><span className={cx('log-stream-state', paused && 'paused')}><i />{paused ? 'PAUSED' : 'TAILING'}</span></div><div className="filter-tabs">{['all', 'INFO', 'WARN', 'ERROR', 'DEBUG'].map((item) => <button key={item} className={level === item ? 'active' : ''} onClick={() => setLevel(item)}>{item === 'all' ? '全部' : item}</button>)}</div><button className="filter-button" onClick={() => setLevel('all')}><X size={13} />清除筛选</button></div><div className="terminal-window"><div className="terminal-gutter">LV / STREAM<br />UTF-8<br />2s REFRESH</div><div className="terminal-lines">{logs.filter((log) => level === 'all' || log.level === level).map((log) => <div key={log.id}><time>{log.time}</time><span className={cx('log-level', log.level.toLowerCase())}>{log.level}</span><b>[{log.source}]</b><code>{log.message}</code></div>)}</div></div></section>
  </div>;
}
