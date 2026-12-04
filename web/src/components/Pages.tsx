import { useCallback, useEffect, useMemo, useState } from 'react';
import { Activity, ArrowUpRight, Box, Braces, CheckCircle2, CirclePause, CirclePlay, Clock3, Cpu, Database, FileClock, Filter, GitBranch, Layers3, MemoryStick, Plus, RefreshCw, Search, Server, ShieldCheck, Sparkles, TerminalSquare, Waves, X, Zap } from 'lucide-react';
import type { Asset, GeneratorConfig, GeneratorFault, GeneratorScenario, RiskAsset, Service, Snapshot } from '../types';
import { AreaChart, RadialGauge, Sparkline } from './Charts';
import GeneratorControl from './GeneratorControl';
import RuntimeInventory from './RuntimeInventory';
import PipelineExplorer from './PipelineExplorer';
import PipelineRuns from './runs/PipelineRuns';
import StreamingCorrectness from './streaming/StreamingCorrectness';
import DeclarativeObjects from './declarative/DeclarativeObjects';
import { Deployments } from './deployments/Deployments';
import QueryWorkload from './queries/QueryWorkload';
import HistoryExplorer from './history/HistoryExplorer';
import { IncidentCenter } from './incidents/IncidentCenter';
import { RecoveryCenter } from './recovery/RecoveryCenter';
import CostExplorer from './costs/CostExplorer';
import WarehouseCapacity from './warehouse/WarehouseCapacity';
import { AssetWorkspace } from './asset/AssetWorkspace';
import { RiskAssetsPanel } from './asset/RiskAssets';
import { TabPanel, Tabs } from './Tabs';
import { cx, formatNumber } from '../utils';
import { useResource } from '../useResource';
import { getRuntimeClusters } from '../resources';
import { resolveAssetSelection, summarizeFormatCoverage } from '../assetViews';
import { getPipelineEvidence } from '../pipelineEvidence';
import { buildPipelineTabs, getPipelineTabFromSearch, resolvePipelineTab, withPipelineTabInUrl } from '../pipelineTabs';
import { buildObservabilityTabs, recoveryObservabilityTabs, resolveObservabilityTab, resolveObservabilityTabFromSearch, withObservabilityTabInUrl } from '../observabilityTabs';
import { buildWarehouseCapacityTabs, describeCostsTabHint, describeWarehouseTabHint, getInfrastructureTabFromSearch, resolveInfrastructureTab, withInfrastructureTabInUrl } from '../infrastructureTabs';
import { getAssetTabFromSearch, withAssetTabInUrl } from '../assetTabs';
import { describeQualitySummary, summarizeAssetQuality } from '../qualityScore';
import { useTheme } from '../theme/ThemeProvider';
import { DataStatePanel, CapacitySplit, EvidenceBadge, EvidenceDetail, formatCapacityFigure } from './Evidence';

// 运维观测的完整页签集合：四个内置页签 + 步骤 19 追加的「恢复与容灾」。
// 深链接 / 刷新恢复统一用这个集合解析 qtab，保证恢复页签可以被直接分享。
const OBSERVABILITY_TABS_WITH_RECOVERY = buildObservabilityTabs({ extraTabs: recoveryObservabilityTabs() });

/** SSR 与测试环境可能没有 window.location：读取 URL 参数前统一保护。 */
function locationSearch(): string {
  return typeof window === 'undefined' || !window.location ? '' : window.location.search;
}

export function WorkspaceHeading({ code, title, description, children }: { code: string; title: string; description: string; children?: React.ReactNode }) {
  return <section className="page-heading compact"><div><div className="eyebrow"><span>{code}</span><i /><span>LAKEVIEW CONTROL PLANE</span></div><h1>{title}<span className="title-dot">.</span></h1><p>{description}</p></div><div className="heading-actions">{children}</div></section>;
}

function StatePill({ status }: { status: string }) {
  return <span className={cx('status-pill', status)}><i />{status === 'running' || status === 'healthy' ? status === 'healthy' ? '健康' : '运行中' : status === 'paused' ? '已暂停' : status === 'failed' ? '异常' : status === 'degraded' ? '降级' : '离线'}</span>;
}

export function PipelinesPage({ snapshot, selectedPipelineId, onSelectPipeline, onShowEvents, onCreate, onStatus }: { snapshot: Snapshot; selectedPipelineId?: string; onSelectPipeline: (id?: string) => void; onShowEvents: (id: string) => void; onCreate: () => void; onStatus: (id: string, action: 'pause' | 'resume') => Promise<void> }) {
  const runningPipelines = snapshot.pipelines.filter((pipeline) => pipeline.status === 'running');
  const pausedCount = snapshot.pipelines.filter((pipeline) => pipeline.status === 'paused').length;
  const failedCount = snapshot.pipelines.filter((pipeline) => pipeline.status === 'failed').length;
  const totalThroughput = runningPipelines.reduce((sum, pipeline) => sum + pipeline.throughput, 0);
  const peakLatency = Math.max(0, ...runningPipelines.map((pipeline) => pipeline.latency));
  const runningParallelism = runningPipelines.reduce((sum, pipeline) => sum + pipeline.parallelism, 0);
  const totalParallelism = snapshot.pipelines.reduce((sum, pipeline) => sum + pipeline.parallelism, 0);
  // 页签状态：拓扑视图为默认页签；选择会写回 ?ptab=，治理总览可直接下钻到
  // 运行历史 / 部署版本；未知 ptab 回落到拓扑视图（见 pipelineTabs.ts）。
  const [activeTab, setActiveTab] = useState<string>(() => resolvePipelineTab(getPipelineTabFromSearch(locationSearch())));
  const [runsHint, setRunsHint] = useState<string | undefined>(undefined);
  const tabs = useMemo(() => buildPipelineTabs({ runsHint }), [runsHint]);
  const resolvedTab = resolvePipelineTab(activeTab, tabs);
  const changeTab = useCallback((id: string) => {
    setActiveTab(id);
    window.history.replaceState({ ...window.history.state, ptab: id }, '', withPipelineTabInUrl(id, window.location.href));
  }, []);
  const selectedPipeline = snapshot.pipelines.find((pipeline) => pipeline.id === selectedPipelineId);
  // 运行历史 / 流处理正确性 / 部署版本都需要一条具体链路。未显式选择时回落到
  // 第一条链路并说明，避免用户切到页签只看到空白；URL 语义不变（不写入 pipeline）。
  const fallbackPipeline = snapshot.pipelines[0];
  const contextPipeline = selectedPipeline ?? fallbackPipeline;
  const usingFallbackPipeline = !selectedPipeline && Boolean(fallbackPipeline);
  const handleRunsHint = useCallback((hint?: string) => {
    setRunsHint((current) => (current === hint ? current : hint));
  }, []);
  return <div className="page">
    <WorkspaceHeading code="STREAM ORCHESTRATION" title="数据链路" description="编排、监控并治理每一条实时数据通路">
      <div className="heading-stat"><span>当前链路在线率</span><strong>{snapshot.pipelines.length ? (runningPipelines.length / snapshot.pipelines.length * 100).toFixed(2) : '0.00'}<small>%</small></strong></div>
      <button className="primary-action" onClick={onCreate}><span className="action-orbit"><Plus size={17} /></span><span>创建同步链路<small>NEW DATA PIPELINE</small></span><ArrowUpRight size={16} /></button>
    </WorkspaceHeading>
    <section className="pipeline-summary panel" aria-label="数据链路运行摘要">
      <div className="pipeline-summary-item"><span className="pipeline-summary-icon"><Activity size={17} /></span><div><span>活跃链路</span><strong>{runningPipelines.length}<small> / {snapshot.pipelines.length}</small></strong><p>{pausedCount} 条暂停 · {failedCount} 条异常</p></div><div className="summary-health-track"><i style={{ width: `${snapshot.pipelines.length ? runningPipelines.length / snapshot.pipelines.length * 100 : 0}%` }} /></div></div>
      <div className="pipeline-summary-item"><span className="pipeline-summary-icon"><Zap size={17} /></span><div><span>实时总吞吐</span><strong>{formatNumber(totalThroughput)}<small> evt/s</small></strong><p>仅聚合运行中的链路</p></div><Sparkline values={snapshot.throughputSeries} color="#55bfa6" /></div>
      <div className="pipeline-summary-item"><span className="pipeline-summary-icon"><Clock3 size={17} /></span><div><span>峰值 P95 延迟</span><strong>{formatNumber(peakLatency)}<small> ms</small></strong><p>运行链路中的最大值</p></div><Sparkline values={snapshot.latencySeries} color="#8b7ee8" /></div>
      <div className="pipeline-summary-item"><span className="pipeline-summary-icon"><Cpu size={17} /></span><div><span>运行并行度</span><strong>{runningParallelism}<small> / {totalParallelism} slots</small></strong><p>已运行 / 已配置并行度</p></div><div className="summary-slot-grid" aria-hidden="true">{snapshot.pipelines.slice(0, 24).map((pipeline) => <i key={pipeline.id} className={pipeline.status} style={{ flexGrow: pipeline.parallelism }} />)}</div></div>
    </section>
    <Tabs items={tabs} activeId={resolvedTab} onChange={changeTab} label="数据链路页签" idBase="pipelines" className="pipeline-page-tabs" />
    <p className="pipeline-tab-note">页签选择会写入 URL（?pipeline=&amp;ptab=），刷新或从治理总览下钻时可以恢复；未知页签回落到拓扑视图。</p>
    {usingFallbackPipeline && (resolvedTab === 'runs' || resolvedTab === 'streaming' || resolvedTab === 'deployments') && <p className="pipeline-tab-note pipeline-context-fallback" role="note">未显式选择链路：当前默认展示「{contextPipeline?.name}」，可在「拓扑视图」中切换。</p>}
    <TabPanel idBase="pipelines" id="topology" active={resolvedTab === 'topology'} className="pipeline-tab-panel">
      <PipelineExplorer snapshot={snapshot} selectedPipelineId={selectedPipelineId} onSelectPipeline={onSelectPipeline} onShowEvents={onShowEvents} onStatus={onStatus} />
    </TabPanel>
    <TabPanel idBase="pipelines" id="runs" active={resolvedTab === 'runs'} className="pipeline-tab-panel">
      {contextPipeline
        ? <PipelineRuns pipeline={contextPipeline} onRunsHint={handleRunsHint} />
        : <div className="panel pipeline-runs-empty"><DataStatePanel state="empty" title="运行历史" reason="当前目录没有可展示的链路：请先创建同步链路" /></div>}
    </TabPanel>
    <TabPanel idBase="pipelines" id="streaming" active={resolvedTab === 'streaming'} className="pipeline-tab-panel">
      {contextPipeline
        ? <StreamingCorrectness pipeline={contextPipeline} />
        : <div className="panel pipeline-runs-empty"><DataStatePanel state="empty" title="流处理正确性" reason="当前目录没有可展示的链路：请先创建同步链路" /></div>}
    </TabPanel>
    <TabPanel idBase="pipelines" id="declarative" active={resolvedTab === 'declarative'} className="pipeline-tab-panel">
      <DeclarativeObjects />
    </TabPanel>
    <TabPanel idBase="pipelines" id="deployments" active={resolvedTab === 'deployments'} className="pipeline-tab-panel">
      {contextPipeline
        ? <Deployments pipeline={contextPipeline} />
        : <div className="panel pipeline-runs-empty"><DataStatePanel state="empty" title="部署版本" reason="当前目录没有可展示的链路：请先创建同步链路" /></div>}
    </TabPanel>
  </div>;
}

/** 目录列表的质量列：分数必须有规则数与入口；无规则时写“无规则”，不显示数字。 */
function AssetQualityCell({ asset, onOpenQuality }: { asset: Asset; onOpenQuality: () => void }) {
  const display = describeQualitySummary(asset.quality);
  const score = typeof asset.quality?.score === 'number' && Number.isFinite(asset.quality.score)
    ? Math.max(0, Math.min(100, asset.quality.score))
    : null;
  return (
    <span className="quality-cell-content">
      <span className="quality-score-line">
        <strong className={cx(display.hasScore && 'scored')}>{display.label}</strong>
        {score !== null && <span className="quality-meter" aria-hidden="true"><i style={{ width: `${score}%` }} /></span>}
      </span>
      {(display.ruleText !== display.label || display.failedText) && (
        <small>{display.ruleText}{display.failedText ? ` · ${display.failedText}` : ''}</small>
      )}
      <button
        type="button"
        className="quality-cell-entry"
        onClick={(event) => { event.stopPropagation(); onOpenQuality(); }}
        aria-label={`查看 ${asset.name} 的质量规则与事故`}
      >
        查看质量
      </button>
    </span>
  );
}

export function AssetsPage({ snapshot, selectedAssetId, onSelectAsset, onRefresh }: { snapshot: Snapshot; selectedAssetId?: string; onSelectAsset: (id?: string) => void; onRefresh: () => void }) {
  const [query, setQuery] = useState('');
  const [tabRequest, setTabRequest] = useState<{ assetId: string; tab: string } | null>(null);
  // 风险资产来自独立 GET，与目录列表数据分离；只有风险数据已采集时才允许启用筛选，
  // 避免把「未采集」误当成「没有风险资产」。
  const [riskOnly, setRiskOnly] = useState(false);
  const riskResource = useResource<RiskAsset>('/api/v1/usage/risk', { shape: 'collection' });
  const riskIds = useMemo(() => new Set((riskResource.data ?? []).map((risk) => risk.assetId)), [riskResource.data]);
  const riskFilterActive = riskOnly && riskResource.state === 'collected';
  const selectedId = resolveAssetSelection(snapshot.assets, selectedAssetId);
  const assets = snapshot.assets
    .filter((asset) => `${asset.name}${asset.namespace}${asset.owner}`.toLowerCase().includes(query.toLowerCase()))
    .filter((asset) => !riskFilterActive || riskIds.has(asset.id));
  const selected = snapshot.assets.find((asset) => asset.id === selectedId);
  const coverage = summarizeFormatCoverage(snapshot.assets);
  const qualityAggregate = summarizeAssetQuality(snapshot.assets);
  const openAsset = (id: string, tab = 'overview') => {
    setTabRequest({ assetId: id, tab });
    onSelectAsset(id);
  };
  const totalRows = snapshot.assets.reduce((sum, asset) => {
    const value = Number.parseFloat(asset.rows.replaceAll(',', ''));
    return sum + value * (asset.rows.includes('亿') ? 1 : asset.rows.includes('万') ? .0001 : .00000001);
  }, 0);
  // 选中资产后展示整页宽度的资产工作区：不再有右侧窄栏，目录列表让位给页签内容。
  if (selected) {
    return <div className="page asset-page">
      <AssetWorkspace
        key={selected.id}
        asset={selected}
        initialTab={tabRequest?.assetId === selected.id ? tabRequest.tab : getAssetTabFromSearch(locationSearch())}
        onTabChange={(tab) => {
          setTabRequest({ assetId: selected.id, tab });
          window.history.replaceState({ ...window.history.state, atab: tab }, '', withAssetTabInUrl(tab, window.location.href));
        }}
        onBack={() => { setTabRequest(null); onSelectAsset(''); }}
        onRefresh={onRefresh}
      />
    </div>;
  }
  return <div className="page">
    <WorkspaceHeading code="UNIFIED DATA CATALOG" title="湖仓资产" description="以 Apache Iceberg 为开放底座，统一管理数据、模式与快照">
      <div className="catalog-coverage" role="group" aria-label="目录格式覆盖与来源">
        <span className="catalog-coverage-chip"><Layers3 size={13} />{coverage.text}</span>
        {coverage.evidence
          ? <><EvidenceBadge evidence={coverage.evidence} compact={false} /><EvidenceDetail evidence={coverage.evidence} summary="目录证据" /></>
          : <span className="catalog-coverage-missing">未采集</span>}
      </div>
      <button className="secondary-action" onClick={onRefresh}><RefreshCw size={15} />刷新目录</button>
    </WorkspaceHeading>
    <section className="asset-stat-grid"><div className="panel"><Database size={18} /><span>数据表</span><strong>{snapshot.assets.length}<small>张核心表</small></strong><p>跨 {new Set(snapshot.assets.map((asset) => asset.owner)).size} 个数据域</p></div><div className="panel"><Braces size={18} /><span>总记录规模</span><strong>{totalRows.toFixed(2)}<small>亿行</small></strong><p>按当前目录资产求和</p></div><div className="panel"><FileClock size={18} /><span>Iceberg 快照</span><strong>{formatNumber(snapshot.assets.reduce((sum, asset) => sum + asset.snapshots, 0))}<small>个</small></strong><p>按资产模型快照数求和 · 不代表时间旅行可用</p></div><div className="panel"><ShieldCheck size={18} /><span>质量规则覆盖</span><strong>{qualityAggregate.collected ? <>{qualityAggregate.withRules}<small> / {qualityAggregate.total} 张核心表</small></> : '未采集'}</strong><p>{qualityAggregate.collected ? qualityAggregate.note : qualityAggregate.text}</p></div></section>
    <RiskAssetsPanel
      risks={riskResource.data}
      state={riskResource.state}
      reason={riskResource.reason}
      evidence={riskResource.evidence ?? null}
      riskOnly={riskOnly}
      onToggleRiskOnly={setRiskOnly}
      onOpenUsage={(id) => openAsset(id, 'usage')}
      onRetry={() => void riskResource.reload()}
    />
    <section className="asset-layout no-inspector">
      <article className="panel data-panel">
        <div className="data-toolbar"><div className="search-field"><Search size={15} /><input value={query} onChange={(e) => setQuery(e.target.value)} placeholder="搜索表、命名空间或数据域" aria-label="搜索湖仓资产" /></div><button className="filter-button" onClick={() => setQuery('')}><Filter size={14} />清除筛选</button></div>
        <div className="data-table asset-table"><div className="data-table-head"><span>表 / 命名空间</span><span>记录 / 大小</span><span>快照</span><span>新鲜度</span><span>质量</span></div>
          {assets.map((asset) => <div className="data-table-row" key={asset.id} onClick={() => openAsset(asset.id)}>
            <span className="name-cell"><span className="table-glyph"><Database size={15} /></span><span><strong><button type="button" className="asset-name-link" onClick={(event) => { event.stopPropagation(); openAsset(asset.id); }}>{asset.name}</button></strong><small>{asset.namespace}</small></span></span>
            <span data-label="记录 / 大小"><strong>{asset.rows}</strong><small>{asset.size}</small></span>
            <span data-label="快照"><GitBranch size={12} />{formatNumber(asset.snapshots)}</span>
            <span className="freshness" data-label="新鲜度"><i />{asset.freshness}</span>
            <span className="quality-cell" data-label="质量"><AssetQualityCell asset={asset} onOpenQuality={() => openAsset(asset.id, 'quality')} /></span>
          </div>)}
        </div>
      </article>
    </section>
  </div>;
}

export function InfrastructurePage({ snapshot, onService, onRefresh }: { snapshot: Snapshot; onService: (service: Service) => void; onRefresh: () => void }) {
  const { theme } = useTheme();
  const [selected, setSelected] = useState('all');
  const [view, setView] = useState<'cards' | 'inventory'>('cards');
  const visibleServices = theme === 'helios' ? getRuntimeClusters(snapshot.services) : snapshot.services;
  const services = selected === 'all' ? visibleServices : visibleServices.filter((service) => service.id === selected);
  const healthyNodes = visibleServices.reduce((sum, service) => sum + service.healthyNodes, 0);
  const totalNodes = visibleServices.reduce((sum, service) => sum + service.nodes, 0);
  const clusterHealth = totalNodes ? healthyNodes / totalNodes * 100 : 0;
  const configuredCapacity = snapshot.capacity.configured;
  const observedCapacity = snapshot.capacity.observed;
  const configuredValue = formatCapacityFigure(configuredCapacity) ?? '未声明';
  // 计算与存储页签：现有集群视图原样保留为「集群视图」；「成本与预算」是步骤 14 的
  // 成本治理视图（非实时）；「Warehouse 与容量」是步骤 15 的 Warehouse 容量视图（演示数据）。
  // 页签定义集中在 infrastructureTabs.ts，后续步骤继续通过 extraTabs 追加。
  // 解析 URL 中的 itab 时必须传入完整页签列表，否则 `?itab=warehouse` 会因为
  // 默认列表里没有 warehouse 而被回落成「集群视图」。
  const [activeTab, setActiveTab] = useState<string>(() => resolveInfrastructureTab(getInfrastructureTabFromSearch(locationSearch()), buildWarehouseCapacityTabs()));
  const tabs = useMemo(() => buildWarehouseCapacityTabs({
    costsHint: describeCostsTabHint(),
    warehouseHint: describeWarehouseTabHint(),
  }), []);
  const resolvedTab = resolveInfrastructureTab(activeTab, tabs);
  const changeTab = useCallback((id: string) => {
    setActiveTab(id);
    window.history.replaceState({ ...window.history.state, itab: id }, '', withInfrastructureTabInUrl(id, window.location.href));
  }, []);
  return <div className="page">
    <WorkspaceHeading code="DISTRIBUTED RUNTIME" title="计算与存储" description="原生 Podman 容器编排 · 分布式节点与资源池实时透视">
      <div className="runtime-chip"><span className="live-dot" /><div><strong>PODMAN / LAKEVIEW</strong><small>{configuredCapacity ? `内存上限 ${configuredValue} · ${configuredCapacity.evidence.source || '配置来源未标注'}` : '容量配置未声明'}</small></div></div>
      <button className="secondary-action" onClick={onRefresh}><RefreshCw size={15} />同步节点状态</button>
    </WorkspaceHeading>
    <Tabs items={tabs} activeId={resolvedTab} onChange={changeTab} label="计算与存储页签" idBase="infrastructure" className="infrastructure-page-tabs" />
    <p className="infrastructure-tab-note">「集群视图」保留原有容器、资源清单与容量口径；「成本与预算」不是实时遥测，实际账单最长延迟 72 小时；「Warehouse 与容量」是内置演示数据，容量建议只建议不执行。</p>
    <TabPanel idBase="infrastructure" id="clusters" active={resolvedTab === 'clusters'} className="infrastructure-tab-panel">
      <section className="infrastructure-summary panel"><div className="infra-ring"><RadialGauge value={clusterHealth} label={clusterHealth.toFixed(1)} sublabel="CLUSTER HEALTH" /></div><div><span>CLUSTER FABRIC</span><h2>LakeView 本地分布式集群</h2><p>所有工作负载运行在独立 Podman 网络 <code>lakeview-net</code></p></div><div className="infra-summary-stat"><span>运行容器</span><strong>{healthyNodes}<small>/ {totalNodes}</small></strong></div><div className="infra-summary-stat"><span>配置容量</span><strong className="capacity-value">{configuredValue}</strong><small>{configuredCapacity?.evidence.source ?? '配置来源未标注'}</small></div><div className="infra-summary-stat"><span>观测容量</span><strong className="capacity-value">{observedCapacity ? formatCapacityFigure(observedCapacity) : '未采集'}</strong><small>{observedCapacity ? observedCapacity.evidence.source : 'PODMAN 采集器'}</small></div></section>
      <section className="panel infra-capacity" aria-label="集群容量口径">
        <CapacitySplit capacity={snapshot.capacity} title="集群容量口径" note="配置来自部署声明 · 观测来自 Podman 采集 · 模拟来自 monitor-generator" />
      </section>
      <div className="filter-tabs infrastructure-tabs">{[['all', '全部服务'], ...visibleServices.map((s) => [s.id, s.name])].map(([id, label]) => <button key={id} className={selected === id ? 'active' : ''} aria-pressed={selected === id} onClick={() => setSelected(id)}>{label}</button>)}</div>
      <div className="runtime-view-switch" role="group" aria-label="计算与存储展示方式"><button className={view === 'cards' ? 'active' : ''} aria-pressed={view === 'cards'} onClick={() => setView('cards')}><Layers3 size={14} />服务卡片</button><button className={view === 'inventory' ? 'active' : ''} aria-pressed={view === 'inventory'} onClick={() => setView('inventory')}><Server size={14} />资源清单</button></div>
      {view === 'inventory' && <RuntimeInventory services={getRuntimeClusters(services)} pipelines={snapshot.pipelines} onSelectService={onService} />}
      {view === 'cards' && <section className="service-card-grid">{services.map((service) => <article className="panel service-card" key={service.id} onClick={() => onService(service)}><div className="service-card-top"><span className={cx('service-logo large', service.id)}>{service.id === 'flink' ? <Waves size={21} /> : service.id === 'rustfs' ? <Box size={21} /> : service.id === 'iceberg' ? <Layers3 size={21} /> : <Zap size={21} />}</span><StatePill status={service.status} /></div><span className="service-role">{service.role}</span><h2>{service.name}</h2><p>{service.description}</p><div className="service-version"><span>VERSION {service.version}</span><code>{service.endpoint}</code></div><div className="service-resource"><span><Cpu size={12} />CPU <b>{service.cpu}%</b></span><div><i style={{ width: `${service.cpu}%` }} /></div></div><div className="service-resource"><span><MemoryStick size={12} />MEMORY <b>{service.memory}%</b></span><div><i style={{ width: `${service.memory}%` }} /></div></div><div className="node-matrix"><div><span>分布式节点</span><strong>{service.healthyNodes} / {service.nodes}</strong></div><div>{Array.from({ length: service.nodes }, (_, index) => <span key={index} className={index < service.healthyNodes ? 'online' : 'offline'}><Server size={13} /><small>{index === 0 ? 'controller' : `worker-0${index}`}</small><i /></span>)}</div></div><button className="service-card-action">进入服务控制面<ArrowUpRight size={14} /></button></article>)}</section>}
      <section className="panel container-terminal"><div><TerminalSquare size={16} /><span>PODMAN RUNTIME</span><i />NATIVE CONTAINER FABRIC</div><code><span>$</span> podman ps --filter name=lakeview --format json</code><span><CheckCircle2 size={13} />健康检查由 Go 控制面每 10 秒执行</span></section>
    </TabPanel>
    <TabPanel idBase="infrastructure" id="costs" active={resolvedTab === 'costs'} className="infrastructure-tab-panel">
      {resolvedTab === 'costs' ? <CostExplorer /> : null}
    </TabPanel>
    <TabPanel idBase="infrastructure" id="warehouse" active={resolvedTab === 'warehouse'} className="infrastructure-tab-panel">
      {resolvedTab === 'warehouse' ? <WarehouseCapacity /> : null}
    </TabPanel>
  </div>;
}

interface ObservabilityPageProps {
  snapshot: Snapshot;
  selectedPipelineId?: string;
  onSelectPipeline: (id?: string) => void;
  onShowPipeline: (id: string) => void;
  onGeneratorConfig: (config: GeneratorConfig) => Promise<void>;
  onGeneratorScenario: (scenario: Exclude<GeneratorScenario, 'custom'>) => Promise<void>;
  onGeneratorFault: (fault: GeneratorFault, active: boolean) => Promise<void>;
  onClearGeneratorFaults: () => Promise<void>;
}

export function ObservabilityPage({ snapshot, selectedPipelineId, onSelectPipeline, onShowPipeline, onGeneratorConfig, onGeneratorScenario, onGeneratorFault, onClearGeneratorFaults }: ObservabilityPageProps) {
  const [range, setRange] = useState(60);
  const [level, setLevel] = useState('all');
  const [paused, setPaused] = useState(false);
  const [visibleEvents, setVisibleEvents] = useState(snapshot.events);
  // 运维观测页签：实时观测保留原有内容（含 SLO GUARDIAN 面板）；查询工作负载是步骤 09 新增的
  // 查询域证据；持久历史是步骤 10 新增的落盘长期历史（分钟/小时/天级）与跨组件字段匹配关联；
  // 事故与 SLO 是步骤 18 新增的告警 / 事故 / SLO 运营闭环（Ack 只在本地控制面登记）；
  // 恢复与容灾是步骤 19 新增的备份 / 复制 / RPO / RTO / Failover / 恢复演练页签（申请只登记不执行）。
  // 页签选择通过 ?qtab= 恢复；URL 已带 queries/query、历史参数或事故参数时也会回到对应页签（见 observabilityTabs.ts）。
  const [activeTab, setActiveTab] = useState<string>(() => (typeof window === 'undefined' ? 'realtime' : resolveObservabilityTabFromSearch(window.location.search, OBSERVABILITY_TABS_WITH_RECOVERY)));
  const [queriesHint, setQueriesHint] = useState<string | undefined>(undefined);
  const [historyHint, setHistoryHint] = useState<string | undefined>(undefined);
  const [incidentsHint, setIncidentsHint] = useState<string | undefined>(undefined);
  const observabilityTabs = useMemo(() => buildObservabilityTabs({ queriesHint, historyHint, incidentsHint, extraTabs: recoveryObservabilityTabs() }), [queriesHint, historyHint, incidentsHint]);
  const resolvedTab = resolveObservabilityTab(activeTab, observabilityTabs);
  const changeTab = useCallback((id: string) => {
    setActiveTab(id);
    if (typeof window !== 'undefined') {
      window.history.replaceState({ ...window.history.state, qtab: id }, '', withObservabilityTabInUrl(id, window.location.href));
    }
  }, []);
  const handleQueriesHint = useCallback((hint?: string) => setQueriesHint(hint), []);
  const handleHistoryHint = useCallback((hint?: string) => setHistoryHint(hint), []);
  // 事故页签提示只在真正变化时更新，避免与子组件的 effect 形成回写循环。
  const handleIncidentsHint = useCallback((hint?: string) => {
    setIncidentsHint((current) => (current === hint ? current : hint));
  }, []);
  useEffect(() => {
    if (typeof window === 'undefined') return;
    const handler = () => setActiveTab(resolveObservabilityTabFromSearch(window.location.search, OBSERVABILITY_TABS_WITH_RECOVERY));
    window.addEventListener('popstate', handler);
    return () => window.removeEventListener('popstate', handler);
  }, []);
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

  const contextPipeline = snapshot.pipelines.find((pipeline) => pipeline.id === selectedPipelineId);
  const contextualEvents = contextPipeline ? getPipelineEvidence(visibleEvents, contextPipeline) : visibleEvents;
  const logs = contextualEvents.map((event) => ({ ...event, message: `${event.title} — ${event.detail}` }));
  const filteredLogs = logs.filter((log) => level === 'all' || log.level === level);
  return <div className="page">
    <WorkspaceHeading code="OBSERVABILITY HORIZON" title="运维观测" description="从一次业务写入到一次分析查询，追踪完整的数据生命轨迹">
      <div className="time-selector">{[30, 60, 90].map((item) => <button className={range === item ? 'active' : ''} aria-pressed={range === item} key={item} onClick={() => setRange(item)}>{item}S</button>)}</div><button className="secondary-action" onClick={() => setPaused(!paused)}>{paused ? <CirclePlay size={15} /> : <CirclePause size={15} />}{paused ? '继续日志' : '暂停日志'}</button>
    </WorkspaceHeading>
    <Tabs items={observabilityTabs} activeId={resolvedTab} onChange={changeTab} label="运维观测页签" idBase="observability" className="observability-page-tabs" />
    <TabPanel idBase="observability" id="realtime" active={resolvedTab === 'realtime'} className="observability-tab-panel">
      <GeneratorControl config={snapshot.generator} pipelines={snapshot.pipelines} onConfig={onGeneratorConfig} onScenario={onGeneratorScenario} onFault={onGeneratorFault} onClearFaults={onClearGeneratorFaults} />
      {contextPipeline && <section className="pipeline-context-banner" aria-label={`${contextPipeline.name} 事件上下文`}><span className="pipeline-context-icon"><GitBranch size={16} /></span><div><span>PIPELINE EVIDENCE / 链路证据</span><strong>{contextPipeline.name}</strong><small>{contextPipeline.source} → {contextPipeline.target} · 当前级别显示 {filteredLogs.length} 条 · 基于字段匹配，不代表因果 Trace</small></div><button className="secondary-action" onClick={() => onShowPipeline(contextPipeline.id)}>返回链路检查器<ArrowUpRight size={14} /></button><button className="pipeline-context-clear" onClick={() => onSelectPipeline(undefined)} aria-label="清除链路事件筛选"><X size={15} /></button></section>}
      <section className="observability-grid"><article className="panel observability-chart"><div className="panel-title"><div><span>END-TO-END PERFORMANCE</span><h2>全链路性能矩阵</h2></div><div className="chart-legend"><span><i />吞吐 evt/s</span><span><i />正常流量基线</span></div></div><div className="observability-value"><strong>{throughputMetric?.value}K</strong><span className={cx('metric-delta', throughputMetric?.trend)}>{throughputMetric?.delta}</span><small>采样窗口 {range}S · 2s 分辨率</small></div><AreaChart values={values} secondary={baseline} labels={trendLabels} unit="K evt/s" /><div className="performance-breakdown">{snapshot.observability.stages.map((stage) => <div key={stage.id}><span>{stage.name}</span><div><i style={{ width: `${stage.share}%` }} /></div><strong>{stage.latency.toFixed(1)} ms</strong></div>)}</div></article>
      <aside className="panel slo-panel"><div className="panel-title"><div><span>SLO GUARDIAN</span><h2>服务质量目标</h2></div><ShieldCheck size={18} /></div>{snapshot.observability.slos.map((slo) => <div className="slo-row" key={slo.id}><div><span>{slo.name}</span><strong>{slo.value.toFixed(3)}%</strong></div><div><i style={{ width: `${slo.value}%` }} /></div><small>目标 {slo.target.toFixed(2)}% · {slo.window}</small></div>)}<div className="error-budget"><Sparkles size={20} /><div><span>剩余错误预算</span><strong>{snapshot.observability.errorBudget.toFixed(1)}%</strong><small>{snapshot.observability.errorBudget <= 0 ? '已耗尽 · 建议停止加压' : snapshot.observability.errorBudget < 25 ? '预算紧张 · 建议清除故障' : '预算充足 · 当前场景可控'}</small></div></div></aside></section>
      <section className="panel logs-panel"><div className="logs-toolbar"><div><TerminalSquare size={16} /><strong>实时日志流</strong><span className={cx('log-stream-state', paused && 'paused')}><i />{paused ? 'PAUSED' : 'TAILING'}</span></div><div className="filter-tabs">{['all', 'INFO', 'WARN', 'ERROR', 'DEBUG'].map((item) => <button key={item} className={level === item ? 'active' : ''} aria-pressed={level === item} onClick={() => setLevel(item)}>{item === 'all' ? '全部' : item}</button>)}</div><button className="filter-button" onClick={() => setLevel('all')}><X size={13} />清除筛选</button></div><div className="terminal-window"><div className="terminal-gutter">LV / STREAM<br />UTF-8<br />2s REFRESH</div><div className="terminal-lines">{filteredLogs.map((log) => <div key={log.id}><time>{log.time}</time><span className={cx('log-level', log.level.toLowerCase())}>{log.level}</span><b>[{log.source}]</b><code>{log.message}</code></div>)}</div></div></section>
    </TabPanel>
    <TabPanel idBase="observability" id="queries" active={resolvedTab === 'queries'} className="observability-tab-panel">
      <QueryWorkload onHint={handleQueriesHint} />
    </TabPanel>
    <TabPanel idBase="observability" id="history" active={resolvedTab === 'history'} className="observability-tab-panel">
      <HistoryExplorer onHint={handleHistoryHint} />
    </TabPanel>
    <TabPanel idBase="observability" id="incidents" active={resolvedTab === 'incidents'} className="observability-tab-panel">
      <IncidentCenter onHint={handleIncidentsHint} />
    </TabPanel>
    <TabPanel idBase="observability" id="recovery" active={resolvedTab === 'recovery'} className="observability-tab-panel">
      <RecoveryCenter />
    </TabPanel>
  </div>;
}
