import { lazy, Suspense, useEffect, useMemo, useState } from 'react';
import { Activity, ArrowRight, ArrowUpRight, CirclePause, CirclePlay, Expand, GitBranch, List, Minimize, Network, Orbit, Plus, Radio, RotateCcw, Sparkles, Sun, TriangleAlert, X } from 'lucide-react';
import type { PageKey, Snapshot } from '../../types';
import { getClusterNodes, getExternalTraffic, getRelatedPipelines, getRuntimeClusters, getSolarRoutes } from '../../resources';
import { formatEventRate, getOperationalAlerts, getServiceLoad, getSharedTelemetryScale, getTelemetryWindow } from '../../telemetry';
import usePlanetTelemetry from '../../usePlanetTelemetry';
import { getSolarStatusCount } from '../../solarStatus';
import { AreaChart } from '../../components/Charts';
import ServiceLogo from '../../components/ServiceLogo';
import PlanetTelemetryChart from '../../components/PlanetTelemetryChart';
import SolarSystemFallback from './SolarSystemFallback';
import ClusterInspector from './ClusterInspector';
import RuntimeInventory from '../../components/RuntimeInventory';
import GovernancePanel from '../../components/GovernancePanel';
import GovernanceHighlights from '../../components/GovernanceHighlights';
import { cx, formatNumber } from '../../utils';

const SolarSystemScene = lazy(() => import('./SolarSystemScene'));

function useCompactSolar() {
  const [compact, setCompact] = useState(() => window.matchMedia('(max-width: 760px)').matches);
  useEffect(() => {
    const media = window.matchMedia('(max-width: 760px)');
    const update = () => setCompact(media.matches);
    media.addEventListener('change', update);
    return () => media.removeEventListener('change', update);
  }, []);
  return compact;
}

function SectionTitle({ eyebrow, title, children }: { eyebrow: string; title: string; children?: React.ReactNode }) {
  return <div className="panel-title"><div><span>{eyebrow}</span><h2>{title}</h2></div>{children && <div className="panel-actions">{children}</div>}</div>;
}

export default function HeliosOverview({ snapshot, onCreate, onNavigate, onPipeline }: { snapshot: Snapshot; onCreate: () => void; onNavigate: (page: PageKey) => void; onPipeline: (id: string) => void }) {
  const clusters = useMemo(() => getRuntimeClusters(snapshot.services), [snapshot.services]);
  const solarRoutes = useMemo(() => getSolarRoutes(snapshot.pipelines, clusters), [snapshot.pipelines, clusters]);
  const externalTraffic = useMemo(() => getExternalTraffic(snapshot.pipelines, clusters), [snapshot.pipelines, clusters]);
  const operationalAlerts = useMemo(() => getOperationalAlerts(clusters, snapshot.pipelines), [clusters, snapshot.pipelines]);
  const { current, history } = usePlanetTelemetry(snapshot, clusters);
  const [windowSeconds, setWindowSeconds] = useState(60);
  const planetTelemetry = useMemo(() => getTelemetryWindow(current, history, windowSeconds), [current, history, windowSeconds]);
  const telemetryScale = useMemo(() => getSharedTelemetryScale(planetTelemetry), [planetTelemetry]);
  const activeRoutes = solarRoutes.filter((route) => route.throughput > 0);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [selectedNodeId, setSelectedNodeId] = useState<string | null>(null);
  const [paused, setPaused] = useState(() => window.matchMedia('(prefers-reduced-motion: reduce)').matches);
  const [resetSignal, setResetSignal] = useState(0);
  const [fullscreen, setFullscreen] = useState(false);
  const [presentation, setPresentation] = useState(false);
  const [performanceCompare, setPerformanceCompare] = useState(false);
  const [viewMode, setViewMode] = useState<'solar' | 'operations'>(() => window.matchMedia('(max-width: 760px)').matches ? 'operations' : 'solar');
  const [chartMetric, setChartMetric] = useState<'throughput' | 'latency'>('throughput');
  const compact = useCompactSolar();
  const selected = clusters.find((service) => service.id === selectedId) ?? null;
  const selectedNode = selected ? getClusterNodes(selected).find((node) => node.id === selectedNodeId) ?? null : null;
  const selectedTelemetry = planetTelemetry.find((planet) => planet.id === selectedId) ?? null;
  const healthy = clusters.filter((service) => service.status === 'healthy').length;
  const onlineNodes = clusters.reduce((sum, service) => sum + service.healthyNodes, 0);
  const totalNodes = clusters.reduce((sum, service) => sum + service.nodes, 0);
  const runningPipelines = snapshot.pipelines.filter((pipeline) => pipeline.status === 'running' && pipeline.throughput > 0).length;
  const generated = snapshot.generator.enabled;
  const statusCount = getSolarStatusCount(generated, paused, operationalAlerts.length);
  const ingestThroughput = solarRoutes.filter((route) => route.target === 'rustfs').reduce((sum, route) => sum + route.throughput, 0);
  const trendLabels = useMemo(() => {
    const end = Date.parse(snapshot.timestamp);
    const length = chartMetric === 'throughput' ? snapshot.throughputSeries.length : snapshot.latencySeries.length;
    return Array.from({ length: 4 }, (_, index) => {
      const sample = Math.round(index / 3 * Math.max(0, length - 1));
      return new Date(end - (length - 1 - sample) * 2000).toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false });
    });
  }, [chartMetric, snapshot.latencySeries.length, snapshot.throughputSeries.length, snapshot.timestamp]);

  useEffect(() => {
    const media = window.matchMedia('(prefers-reduced-motion: reduce)');
    const update = () => { if (media.matches) setPaused(true); };
    media.addEventListener('change', update);
    return () => media.removeEventListener('change', update);
  }, []);

  useEffect(() => {
    const handler = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return;
      if (fullscreen) setFullscreen(false);
      else if (selectedNodeId) setSelectedNodeId(null);
      else if (selectedId) setSelectedId(null);
    };
    window.addEventListener('keydown', handler);
    return () => window.removeEventListener('keydown', handler);
  }, [fullscreen, selectedId, selectedNodeId]);

  useEffect(() => {
    if (!fullscreen) return;
    const previous = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    return () => { document.body.style.overflow = previous; };
  }, [fullscreen]);

  const resetView = () => {
    setSelectedId(null);
    setSelectedNodeId(null);
    setResetSignal((key) => key + 1);
  };

  const selectCluster = (id: string) => {
    setSelectedId(id);
    setSelectedNodeId(null);
  };

  const selectNode = (serviceId: string, nodeId: string) => {
    setSelectedId(serviceId);
    setSelectedNodeId(nodeId);
  };

  const handleSceneKeys = (event: React.KeyboardEvent<HTMLDivElement>) => {
    const target = event.target as HTMLElement;
    if (!clusters.length || event.altKey || event.ctrlKey || event.metaKey || target.closest('input,textarea,select,.cluster-inspector,.solar-header')) return;
    if (/^[1-9]$/.test(event.key)) {
      const service = clusters[Number(event.key) - 1];
      if (service) {
        event.preventDefault();
        selectCluster(service.id);
      }
    } else if (event.key === '0') {
      event.preventDefault();
      resetView();
    } else if (event.key.toLowerCase() === 'p' && viewMode === 'solar') {
      event.preventDefault();
      setPresentation((current) => !current);
    } else if (event.key.toLowerCase() === 'c' && viewMode === 'solar') {
      event.preventDefault();
      setPerformanceCompare((current) => !current);
    } else if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') {
      event.preventDefault();
      const direction = event.key === 'ArrowRight' ? 1 : -1;
      const currentIndex = clusters.findIndex((service) => service.id === selectedId);
      const next = (currentIndex + direction + clusters.length) % clusters.length;
      selectCluster(clusters[next].id);
    }
  };

  return <div className="page helios-overview">
    <section className="page-heading helios-heading">
      <div><div className="eyebrow"><span>LAKEHOUSE OBSERVABILITY ATLAS</span><i /><span>数据智能观测台</span></div><h1>湖仓太阳系<span className="title-dot">.</span></h1><p>身份、负载、读写与异常，在同一片星图中保持清晰</p></div>
      <div className="heading-actions">
        <div className="live-capsule"><span className={cx('live-dot', paused && 'paused')} /><div><strong>{paused ? '视觉运动已暂停' : 'LIVE TELEMETRY'}</strong><small>{snapshot.mode === 'live' ? 'LIVE HEALTH · BACKEND ANALYTICS / DERIVED I/O' : 'BACKEND TEST DATA STREAM · DERIVED I/O'}</small></div><button onClick={() => setPaused(!paused)} aria-label={paused ? '恢复星系运动' : '暂停星系运动'}>{paused ? <CirclePlay size={17} /> : <CirclePause size={17} />}</button></div>
        <button className="primary-action" onClick={onCreate}><span className="action-orbit"><Plus size={17} /></span><span>创建同步链路<small>NEW DATA PIPELINE</small></span><ArrowUpRight size={16} /></button>
      </div>
    </section>

    <GovernanceHighlights variant="helios" />

    <section className={cx('helios-solar-panel', fullscreen && 'is-fullscreen', selected && 'has-selection', presentation && 'is-presentation', generated && 'has-generator', viewMode === 'operations' && 'is-operations')}>
      <header className="solar-header">
        <div className="solar-title"><span className="solar-title-icon"><Orbit size={19} /></span><div><span>{selectedNode ? 'NODE DETAIL / 节点详情' : selected ? 'CLUSTER ORBIT / 集群聚焦' : viewMode === 'operations' ? 'RUNTIME INVENTORY / 运维清单' : 'SYSTEM ORBIT / 全域星图'}</span><h2>{selectedNode?.name ?? selected?.name ?? (viewMode === 'operations' ? '全域运行资源' : '全域运行星系')}</h2></div></div>
        <div className="solar-actions">
          <div className="solar-view-switch" role="group" aria-label="全域总览展示方式"><button className={viewMode === 'solar' ? 'active' : ''} aria-pressed={viewMode === 'solar'} onClick={() => setViewMode('solar')}><Orbit size={14} /><span>星图</span></button><button className={viewMode === 'operations' ? 'active' : ''} aria-pressed={viewMode === 'operations'} onClick={() => setViewMode('operations')}><List size={14} /><span>运维</span></button></div>
          {viewMode === 'solar' && <button className={cx('solar-presentation-toggle', presentation && 'active')} onClick={() => setPresentation(!presentation)} title="切换展示模式 · P" aria-label={presentation ? '退出展示模式' : '进入展示模式'} aria-pressed={presentation}><Sparkles size={14} /><span>{presentation ? '退出展示' : '展示模式'}</span></button>}
          {viewMode === 'solar' && <button className={cx('solar-compare-toggle', performanceCompare && 'active')} onClick={() => setPerformanceCompare(!performanceCompare)} title="切换三集群性能对比 · C" aria-label={performanceCompare ? '收起性能对比' : '展开性能对比'} aria-expanded={performanceCompare} aria-controls="solar-performance-dock"><Activity size={14} /><span>性能对比</span></button>}
          {viewMode === 'solar' && <button className="panel-icon solar-motion-toggle" onClick={() => setPaused(!paused)} title={paused ? '恢复场景运动' : '暂停场景运动'} aria-label={paused ? '恢复场景运动' : '暂停场景运动'} aria-pressed={paused}>{paused ? <CirclePlay size={15} /> : <CirclePause size={15} />}</button>}
          <div className="solar-window-switch" aria-label="遥测时间窗口"><button className={windowSeconds === 60 ? 'active' : ''} aria-pressed={windowSeconds === 60} onClick={() => setWindowSeconds(60)}>60S</button><button className={windowSeconds === 300 ? 'active' : ''} aria-pressed={windowSeconds === 300} onClick={() => setWindowSeconds(300)}>5MIN</button></div>
          <button className="solar-route-link" onClick={() => onNavigate('pipelines')}><Network size={14} />数据链路</button>
          <button className="panel-icon" onClick={resetView} title="重置视角" aria-label="重置太阳系视角"><RotateCcw size={15} /></button>
          <button className="panel-icon" onClick={() => setFullscreen(!fullscreen)} title={fullscreen ? '退出沉浸模式' : '进入沉浸模式'} aria-label={fullscreen ? '退出沉浸模式' : '进入沉浸模式'} aria-pressed={fullscreen}>{fullscreen ? <Minimize size={15} /> : <Expand size={15} />}</button>
        </div>
      </header>
      <div className="solar-stage" onKeyDown={handleSceneKeys}>
        <div className="solar-stage-meta"><span><i className={operationalAlerts.length ? 'has-alerts' : ''} />{healthy}/{clusters.length} 集群健康 · {operationalAlerts.length} 活动异常</span><small>{onlineNodes}/{totalNodes} 节点在线 · {runningPipelines}/{snapshot.pipelines.length} 链路活跃 · {generated ? 'EXTERNAL GENERATOR DATA' : snapshot.mode === 'live' ? 'LIVE SERVICE HEALTH' : 'SIMULATED HEALTH'}</small></div>
        {statusCount > 0 && <div className="solar-status-stack" data-status-count={statusCount}>
          {generated && <div className="generator-readout"><Activity size={12} /><span>TEST DATA STREAM</span><small>{snapshot.generator.scenario.toUpperCase()} · ×{snapshot.generator.traffic.toFixed(1)} · 运维观测页可调压与注入故障</small></div>}
          {paused && <div className="solar-motion-badge"><CirclePause size={12} />视觉运动已暂停 · 遥测仍在更新</div>}
          {operationalAlerts.length > 0 && <button className="solar-alert-center" onClick={() => onNavigate('observability')}><TriangleAlert size={13} /><span>{operationalAlerts.length} {generated ? 'GENERATED ALERTS' : 'ACTIVE ALERTS'}</span><small>进入事件时间线</small></button>}
        </div>}
        {!operationalAlerts.length && <div className="solar-coordinate"><span>LAKEVIEW / LOCAL SYSTEM</span><small>{generated ? 'EXTERNAL MONITOR GENERATOR' : presentation ? 'PRESENTATION MODE · LIVE STATUS' : 'PIPELINE-DERIVED I/O · 2S SSE'}</small></div>}
        <div className="solar-telemetry">
          <div className="solar-telemetry-primary"><span>LAKE CORE / DERIVED INGEST</span><strong>{formatEventRate(ingestThroughput, false)}<small>evt/s</small></strong><b>{activeRoutes.length} ACTIVE ROUTES<i>按运行链路求和</i></b></div>
          <div className="solar-telemetry-grid"><div><span>健康集群</span><strong>{healthy}<small>/ {clusters.length}</small></strong></div><div><span>在线节点</span><strong>{onlineNodes}<small>/ {totalNodes}</small></strong></div><div><span>活动异常</span><strong className={operationalAlerts.length ? 'has-alerts' : ''}>{operationalAlerts.length}<small>ACTIVE</small></strong></div></div>
        </div>
        {viewMode === 'solar' && !compact && <Suspense fallback={<div className="solar-loading"><Sparkles size={26} /><strong>正在校准星系轨道</strong><span>构建性能图与节点卫星…</span></div>}><SolarSystemScene services={clusters} ingestThroughput={ingestThroughput} routes={solarRoutes} presentation={presentation} telemetry={planetTelemetry} telemetryScale={telemetryScale} windowSeconds={windowSeconds} traffic={externalTraffic} alerts={operationalAlerts} selectedId={selected?.id ?? null} selectedNodeId={selectedNodeId} paused={paused} resetSignal={resetSignal} onSelect={selectCluster} onSelectNode={selectNode} onHome={resetView} /></Suspense>}
        {viewMode === 'solar' && compact && <SolarSystemFallback services={clusters} ingestThroughput={ingestThroughput} telemetry={planetTelemetry} telemetryScale={telemetryScale} windowSeconds={windowSeconds} traffic={externalTraffic} alerts={operationalAlerts} selectedId={selected?.id ?? null} paused={paused} onSelect={selectCluster} onHome={resetView} />}
        {viewMode === 'operations' && <RuntimeInventory services={clusters} pipelines={snapshot.pipelines} selectedServiceId={selectedId} selectedNodeId={selectedNodeId} onSelectService={(service) => selectCluster(service.id)} onSelectNode={selectNode} />}
        {selected && <div className="solar-focus-chip"><span><i />{selectedNode ? 'NODE LOCKED' : 'TARGET LOCKED'}</span><strong>{selectedNode?.name ?? selected.name}</strong><small>{selectedNode ? `${selectedNode.role} · ${selectedNode.online ? 'ONLINE' : 'OFFLINE'}` : `${getServiceLoad(selected).label} · 点击卫星查看节点`}</small></div>}
        {selected && selectedTelemetry && <ClusterInspector service={selected} pipelines={getRelatedPipelines(selected, snapshot.pipelines)} telemetry={selectedTelemetry} telemetryScale={telemetryScale} windowSeconds={windowSeconds} onWindowChange={setWindowSeconds} alerts={operationalAlerts.filter((alert) => alert.serviceIds.includes(selected.id))} selectedNodeId={selectedNodeId} onSelectNode={setSelectedNodeId} onClose={resetView} onNavigate={onNavigate} />}
        <div className="solar-flow-legend"><span><i />PIPELINE-DERIVED I/O</span><strong>{formatEventRate(telemetryScale, false)} <small>evt/s · SHARED MAX</small></strong><b><i className="read-dot" />读取 <i className="write-dot" />写入 · 统一线性刻度</b><small>{windowSeconds === 60 ? '60S' : '5MIN'} · 2S SSE · 非引擎字节 I/O · N/A = 未接入</small><small>负载 = max(CPU, MEM) · 飞船 = 外部吞吐动画抽样</small><small>湖仓双弧 = Catalog 逻辑/能力 · 写回未观察 · 不计吞吐</small></div>
        <div className="solar-legend"><button className={cx('core', !selectedId && 'active')} onClick={resetView} aria-label="返回太阳系全景"><Sun size={13} /><span>太阳</span><kbd>0</kbd></button>{clusters.map((service, index) => { const load = getServiceLoad(service); return <button key={service.id} className={cx(selectedId === service.id && 'active', service.id)} onClick={() => selectCluster(service.id)} style={{ '--load-color': load.color } as React.CSSProperties} aria-label={`聚焦 ${service.name}，${load.label}`}><ServiceLogo serviceId={service.id} size={15} /><span>{service.name.replace('Apache ', '')}<small>{service.status === 'offline' ? 'OFFLINE' : `${load.value}%`}</small></span><kbd>{index + 1}</kbd></button>; })}</div>
        <div className="solar-hint">{viewMode === 'operations' ? '点击集群或节点聚焦 · ← → 切换集群 · 0 返回全景' : compact ? '点击行星聚焦 · 点击节点列表查看节点详情' : selectedNode ? '节点详情已展开 · Escape 返回集群 · 0 返回全景' : selected ? '点击卫星或节点列表查看节点 · ← → 切换行星 · 0 返回全景' : '拖拽环绕 · 滚轮缩放 · 1–3 聚焦 · P 展示模式 · C 性能对比'}</div>
      </div>
      {performanceCompare && viewMode === 'solar' && <div className="solar-performance-dock" id="solar-performance-dock">
        <div className="performance-dock-heading"><div><span>CLUSTER PERFORMANCE / SMALL MULTIPLES</span><h3>集群读写性能对比</h3></div><div><span>SHARED MAX</span><strong>{formatEventRate(telemetryScale, false)} <small>evt/s</small></strong></div><button onClick={() => setPerformanceCompare(false)} aria-label="关闭性能对比"><X size={16} /></button></div>
        <div className="performance-compare-grid">{clusters.map((service) => {
          const current = planetTelemetry.find((planet) => planet.id === service.id);
          if (!current) return null;
          const load = getServiceLoad(service);
          return <article key={service.id} className="performance-compare-card" style={{ '--load-color': load.color } as React.CSSProperties}>
            <header><ServiceLogo serviceId={service.id} size={23} /><div><strong>{service.name}</strong><span>{load.label} · {service.healthyNodes}/{service.nodes} NODES</span></div><i className={service.status} /></header>
            <PlanetTelemetryChart telemetry={current} scaleMax={telemetryScale} windowSeconds={windowSeconds} variant="comparison" />
            <footer><span>{current.coverageSeconds}s / {windowSeconds}s 覆盖 · {current.samples.length} 点</span><button onClick={() => selectCluster(service.id)}>聚焦集群<ArrowUpRight size={12} /></button></footer>
          </article>;
        })}</div>
        <p><Activity size={11} />相同时间窗口与统一线性刻度 · 悬停或使用 ← → 查看采样 · 链路事件当量，非引擎字节 I/O</p>
      </div>}
    </section>

    <GovernancePanel variant="helios" className="helios-governance" />

    <section className="helios-analytics-grid">
      <article className="panel helios-throughput">
        <SectionTitle eyebrow="SIGNAL HISTORY" title="全域数据趋势">
          <div className="chart-tabs"><button className={chartMetric === 'throughput' ? 'active' : ''} aria-pressed={chartMetric === 'throughput'} onClick={() => setChartMetric('throughput')}>吞吐</button><button className={chartMetric === 'latency' ? 'active' : ''} aria-pressed={chartMetric === 'latency'} onClick={() => setChartMetric('latency')}>延迟</button></div>
          <button className="text-link" onClick={() => onNavigate('observability')}>深度分析<ArrowUpRight size={12} /></button>
        </SectionTitle>
        <div className="chart-summary"><div><strong>{chartMetric === 'throughput' ? snapshot.metrics[0]?.value : snapshot.metrics[1]?.value}</strong><span>{chartMetric === 'throughput' ? 'K events / s' : 'ms / P95'}</span></div><span className="helios-sample-state"><Radio size={12} />{generated ? '后端生成器聚合指标 · 2 秒采样' : snapshot.mode === 'live' ? '链路聚合指标 · 2 秒采样' : '等待生成器 · 2 秒采样'}</span></div>
        <AreaChart values={chartMetric === 'throughput' ? snapshot.throughputSeries : snapshot.latencySeries} labels={trendLabels} unit={chartMetric === 'throughput' ? 'K evt/s' : 'ms'} />
      </article>
      <article className="panel helios-events">
        <SectionTitle eyebrow="EVENT HORIZON" title="实时事件"><span className="helios-event-count">{snapshot.events.length.toString().padStart(2, '0')}</span></SectionTitle>
        <div className="helios-event-list">{snapshot.events.slice(0, 4).map((event) => <button className="helios-event" key={event.id} onClick={() => onNavigate('observability')}><span className={cx('helios-event-marker', event.type)}><i /></span><div><div><strong>{event.title}</strong><time>{event.time}</time></div><p>{event.detail}</p></div></button>)}</div>
        <button className="helios-event-footer" onClick={() => onNavigate('observability')}>进入事件时间线<ArrowRight size={13} /></button>
      </article>
    </section>

    <section className="panel helios-pipelines">
      <SectionTitle eyebrow="ACTIVE ROUTES" title="关键数据链路"><button className="text-link" onClick={() => onNavigate('pipelines')}>管理全部 {snapshot.pipelines.length} 条链路<ArrowRight size={12} /></button></SectionTitle>
      <div className="helios-pipeline-head"><span>链路名称</span><span>数据通路</span><span>实时吞吐</span><span>P95 延迟</span><span>状态</span></div>
      {snapshot.pipelines.slice(0, 3).map((pipeline) => <button className="helios-pipeline-row" key={pipeline.id} onClick={() => onPipeline(pipeline.id)}>
        <span><span className="helios-pipeline-icon"><GitBranch size={15} /></span><span><strong>{pipeline.name}</strong><small>{pipeline.id.toUpperCase()}</small></span></span>
        <span className="route-cell"><b>{pipeline.source}</b><i><ArrowRight size={12} /></i><b>{pipeline.target}</b></span>
        <span className="helios-pipeline-number">{formatNumber(pipeline.throughput)}<small> evt/s</small></span>
        <span className="helios-pipeline-number">{pipeline.latency}<small> ms</small></span>
        <span className={cx('status-pill', pipeline.status)}><i />{pipeline.status === 'running' ? '运行中' : pipeline.status === 'paused' ? '已暂停' : '异常'}</span>
      </button>)}
    </section>
    <div className="helios-overview-footnote"><Activity size={12} />图标 = 身份 · 球色与状态环 = 负载 · 双线图 = 链路推导读写 · 卫星 = 节点 · 光路 = 链路 / Catalog 逻辑关系</div>
  </div>;
}
