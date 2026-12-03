import { lazy, Suspense, useState } from 'react';
import { Activity, ArrowDownRight, ArrowRight, ArrowUpRight, Box, ChevronRight, CirclePause, Clock3, Database, Expand, Gauge, Layers3, Maximize2, Network, Plus, Radio, RotateCcw, Sparkles, Waves, Zap } from 'lucide-react';
import type { PageKey, Service, Snapshot } from '../types';
import { AreaChart, RadialGauge, Sparkline } from './Charts';
import { CapacitySplit, EvidenceBadge, EvidenceDetail } from './Evidence';
import GovernancePanel from './GovernancePanel';
const TopologyScene = lazy(() => import('./TopologyScene'));
import { cx, formatNumber } from '../utils';

const metricIcons = [Activity, Clock3, Database, Network];
const metricColors = ['#68efd1', '#79aeff', '#b49aff', '#ffbe7a'];
const serviceIcons = { flink: Waves, starrocks: ChartIcon, rustfs: Box, iceberg: Layers3 };

function ChartIcon(props: { size?: number }) { return <Gauge {...props} />; }

function PanelTitle({ eyebrow, title, children }: { eyebrow?: string; title: string; children?: React.ReactNode }) {
  return <div className="panel-title"><div>{eyebrow && <span>{eyebrow}</span>}<h2>{title}</h2></div>{children && <div className="panel-actions">{children}</div>}</div>;
}

export default function Overview({ snapshot, onCreate, onService, onNavigate }: { snapshot: Snapshot; onCreate: () => void; onService: (service: Service) => void; onNavigate: (page: PageKey) => void }) {
  const [paused, setPaused] = useState(false);
  const [sceneKey, setSceneKey] = useState(0);
  const [chartMetric, setChartMetric] = useState<'throughput' | 'latency'>('throughput');
  const [fullscreen, setFullscreen] = useState(false);
  const healthy = snapshot.services.filter((service) => service.status === 'healthy').length;
  const healthScore = snapshot.services.length ? healthy / snapshot.services.length * 100 : 0;
  const activeRoutes = snapshot.pipelines.filter((pipeline) => pipeline.status === 'running' && pipeline.throughput > 0).length;
  const metricSeries: Record<string, number[]> = {
    throughput: snapshot.throughputSeries,
    latency: snapshot.latencySeries,
    storage: snapshot.storageSeries,
    jobs: snapshot.jobsSeries,
  };
  const chartValues = chartMetric === 'throughput' ? snapshot.throughputSeries : snapshot.latencySeries;
  const chartPeak = Math.max(0, ...chartValues);
  const peakIndex = Math.max(0, chartValues.lastIndexOf(chartPeak));
  const peakTime = new Date(Date.parse(snapshot.timestamp) - (chartValues.length - 1 - peakIndex) * 2000).toLocaleTimeString('zh-CN', { hour12: false });
  return <div className="page overview-page">
    <section className="page-heading">
      <div><div className="eyebrow"><span>LAKEHOUSE COMMAND</span><i /><span>数据智能控制平面</span></div><h1>全域数据态势<span className="title-dot">.</span></h1><p>跨越流计算、开放湖仓与实时分析的统一控制界面</p></div>
      <div className="heading-actions">
        <div className="live-capsule"><span className={cx('live-dot', paused && 'paused')} /><div><strong>{paused ? '视图运动已暂停' : 'LIVE TELEMETRY'}</strong><small>{snapshot.mode === 'live' ? 'LIVE SERVICE HEALTH · BACKEND ANALYTICS' : 'BACKEND TEST DATA STREAM · 2S SSE'}</small></div><button onClick={() => setPaused(!paused)} aria-label={paused ? '恢复实时流' : '暂停实时流'}><CirclePause size={16} /></button></div>
        <button className="primary-action" onClick={onCreate}><span className="action-orbit"><Plus size={17} /></span><span>创建同步链路<small>NEW DATA PIPELINE</small></span><ArrowUpRight size={16} /></button>
      </div>
    </section>

    <section className="metric-grid">
      {snapshot.metrics.map((metric, index) => {
        const Icon = metricIcons[index] ?? Activity;
        const values = (metricSeries[metric.id] ?? []).slice(-18);
        return <article className={cx('metric-card', 'metric-card-evidence')} key={metric.id} style={{ '--metric-color': metricColors[index] } as React.CSSProperties}>
          <div className="metric-card-top"><span className="metric-icon"><Icon size={17} /></span><EvidenceBadge evidence={metric.evidence} /><span className="metric-index">0{index + 1}</span></div>
          <div className="metric-label">{metric.label}</div>
          <div className="metric-value"><strong>{metric.value}</strong><span>{metric.unit}</span></div>
          <div className="metric-foot"><div><span className={cx('metric-delta', metric.trend)}>{metric.trend === 'down' ? <ArrowDownRight size={12} /> : metric.trend === 'up' ? <ArrowUpRight size={12} /> : <Activity size={12} />}{metric.delta}</span><small>{metric.hint}</small><EvidenceDetail evidence={metric.evidence} summary="证据" /></div><Sparkline values={values} color={metricColors[index]} /></div>
          <i className="metric-scan" />
        </article>;
      })}
    </section>

    <GovernancePanel variant="eclipse" />

    <section className="command-grid">
      <article className={cx('panel topology-panel', fullscreen && 'is-fullscreen')}>
        <PanelTitle eyebrow="REALTIME DATA FABRIC" title="数据引力场">
          <div className="view-switch"><button className="active"><Sparkles size={12} />引力场</button><button onClick={() => onNavigate('pipelines')}><Network size={12} />链路视图</button></div>
          <button className="panel-icon" onClick={() => setSceneKey((key) => key + 1)} title="重置视角"><RotateCcw size={14} /></button>
          <button className="panel-icon" onClick={() => setFullscreen(!fullscreen)} title="切换沉浸模式"><Expand size={15} /></button>
        </PanelTitle>
        <div className="topology-stage">
          <div className="stage-coordinates"><span>CN-SH / LOCAL-01</span><small>X 31.2304° · Y 121.4737°</small></div>
          <div className="stage-live"><Radio size={12} /><span>STREAMING</span><i /></div>
          {!paused && <Suspense fallback={<div className="topology-paused"><Sparkles size={30} /><strong>正在构建数据引力场</strong><span>加载 WebGL 实时渲染引擎…</span></div>}><TopologyScene key={sceneKey} services={snapshot.services} throughput={snapshot.metrics[0]?.value ?? '0'} onService={onService} onExplore={() => onNavigate('pipelines')} /></Suspense>}
          {paused && <div className="topology-paused"><CirclePause size={34} /><strong>遥测视图已冻结</strong><span>点击下方继续实时演算</span><button onClick={() => setPaused(false)}>恢复数据流</button></div>}
          <div className="topology-legend"><span><i className="source" />业务数据源</span><span><i className="compute" />实时计算</span><span><i className="storage" />湖仓存储</span></div>
          <div className="topology-caption"><span>{snapshot.assets.length.toString().padStart(2, '0')}</span> DATA ASSETS <i /> <span>{activeRoutes.toString().padStart(2, '0')}</span> ACTIVE ROUTES</div>
          <div className="stage-hint"><Maximize2 size={11} />拖拽旋转 · 滚轮缩放 · 点击节点下钻</div>
        </div>
      </article>

      <aside className="panel cluster-panel">
        <PanelTitle eyebrow="INFRASTRUCTURE PULSE" title="集群脉搏"><button className="text-link" onClick={() => onNavigate('infrastructure')}>全部节点<ChevronRight size={13} /></button></PanelTitle>
        <div className="health-summary"><RadialGauge value={healthScore} label={healthScore.toFixed(1)} sublabel="HEALTH SCORE" /><div className="health-copy"><strong>{healthy === snapshot.services.length ? '全域运行稳定' : healthy > 0 ? '部分服务需要关注' : '全部服务不可用'}</strong><span><i />{healthy} / {snapshot.services.length} 核心服务在线</span><small>{healthy > 0 ? '实时健康检查持续执行' : '启动 Podman 服务后自动接入'}</small></div></div>
        <div className="service-list">
          {snapshot.services.map((service) => {
            const Icon = serviceIcons[service.id as keyof typeof serviceIcons] ?? Database;
            return <button className="service-row" key={service.id} onClick={() => onService(service)}>
              <span className={cx('service-logo', service.id)}><Icon size={17} /></span>
              <span className="service-main"><span><strong>{service.name}</strong><small>{service.role}</small></span><span className="node-dots">{Array.from({ length: Math.min(service.nodes, 4) }, (_, index) => <i key={index} className={index < service.healthyNodes ? 'online' : 'offline'} />)}{service.nodes > 4 && <small>+{service.nodes - 4}</small>}</span></span>
              <span className="service-stat"><strong>{service.cpu}<small>%</small></strong><span>CPU</span></span>
              <ChevronRight size={13} className="service-chevron" />
            </button>;
          })}
        </div>
        <div className="overview-capacity"><CapacitySplit capacity={snapshot.capacity} compact title="集群容量口径" note="配置 / 观测 / 模拟分别标注来源" /></div>
      </aside>
    </section>

    <section className="analytics-grid">
      <article className="panel throughput-panel">
        <PanelTitle eyebrow="THROUGHPUT ANALYTICS" title="数据通量趋势">
          <div className="chart-tabs"><button className={chartMetric === 'throughput' ? 'active' : ''} onClick={() => setChartMetric('throughput')}>吞吐</button><button className={chartMetric === 'latency' ? 'active' : ''} onClick={() => setChartMetric('latency')}>延迟</button></div>
          <button className="text-link" onClick={() => onNavigate('observability')}>深度分析<ArrowUpRight size={12} /></button>
        </PanelTitle>
        <div className="chart-summary"><div><strong>{chartMetric === 'throughput' ? snapshot.metrics[0]?.value : snapshot.metrics[1]?.value}</strong><span>{chartMetric === 'throughput' ? 'K events / s' : 'ms / P95'}</span></div><span className="metric-delta neutral"><Zap size={12} />峰值 {chartPeak.toFixed(2)} <small>{peakTime}</small></span></div>
        <AreaChart values={chartValues} secondary={chartMetric === 'throughput' ? snapshot.throughputBaseline : undefined} unit={chartMetric === 'throughput' ? 'K evt/s' : 'ms'} />
      </article>
      <article className="panel event-panel">
        <PanelTitle eyebrow="EVENT HORIZON" title="实时事件"><span className="event-count">{snapshot.events.length.toString().padStart(2, '0')}</span></PanelTitle>
        <div className="event-list">
          {snapshot.events.slice(0, 4).map((event) => <div className="event-row" key={event.id}><div className={cx('event-marker', event.type)}><i /></div><div><div><strong>{event.title}</strong><time>{event.time}</time></div><p>{event.detail}</p></div></div>)}
        </div>
        <button className="event-footer" onClick={() => onNavigate('observability')}>进入事件时间线<ArrowRight size={13} /></button>
      </article>
    </section>

    <section className="pipeline-preview panel">
      <PanelTitle eyebrow="ACTIVE PIPELINES" title="关键链路"><button className="text-link" onClick={() => onNavigate('pipelines')}>管理全部 {snapshot.pipelines.length} 条链路<ArrowRight size={12} /></button></PanelTitle>
      <div className="pipeline-preview-head"><span>链路名称</span><span>数据通路</span><span>实时吞吐</span><span>P95 延迟</span><span>状态</span></div>
      {snapshot.pipelines.slice(0, 3).map((pipeline) => <button className="pipeline-preview-row" key={pipeline.id} onClick={() => onNavigate('pipelines')}><span><i className={pipeline.status} /><strong>{pipeline.name}</strong><small>{pipeline.id.toUpperCase()}</small></span><span className="route-cell"><b>{pipeline.source}</b><i><ArrowRight size={12} /></i><b>{pipeline.target}</b></span><span><strong>{formatNumber(pipeline.throughput)}</strong><small> evt/s</small></span><span>{pipeline.latency} <small>ms</small></span><span className={cx('status-pill', pipeline.status)}>{pipeline.status === 'running' ? '运行中' : pipeline.status === 'paused' ? '已暂停' : '异常'}</span></button>)}
    </section>
  </div>;
}
