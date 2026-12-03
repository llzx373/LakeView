import { useMemo, useState } from 'react';
import { ArrowLeft, Database, RefreshCw } from 'lucide-react';
import type { AccessPermissionChange, AccessRecord, AIAssetDetail, Asset, AssetAccess as AssetAccessModel, AssetAIContext, AssetProfile, AssetQuality as AssetQualityModel, AssetSchema as AssetSchemaModel, AssetSemantics as AssetSemanticsModel, AssetUsage as AssetUsageModel, ImpactAnalysis, LineageGraph, LineageGraphQuery, MaintenanceDetail, MetricDefinitionDetail, MetricDefinitionSummary, SharingObject, SnapshotDetail } from '../../types';
import { assetValue } from '../../assetViews';
import { buildAssetTabs, resolveAssetTab } from '../../assetTabs';
import { describeTableType } from '../../assetProfile';
import { describeAssetAIContext } from '../../aiGovernance';
import { DEFAULT_LINEAGE_DEPTH, buildImpactRequestUrl, buildLineageRequestUrl, summarizeMaskedNodes } from '../../lineageGraph';
import { DEFAULT_SNAPSHOT_LIMIT } from '../../snapshotHealth';
import { summarizeAssetSemantics } from '../../semanticMetrics';
import { useResource } from '../../useResource';
import { TabPanel, Tabs } from '../Tabs';
import { EvidenceBadge, EvidenceDetail } from '../Evidence';
import { AssetAccess } from './AssetAccess';
import { AssetAI } from './AssetAI';
import { AssetLineage } from './AssetLineage';
import { AssetOverview } from './AssetOverview';
import { AssetQuality } from './AssetQuality';
import { AssetSchema } from './AssetSchema';
import { AssetSemantics } from './AssetSemantics';
import { AssetSnapshots } from './AssetSnapshots';
import { AssetUsage } from './AssetUsage';

interface AssetWorkspaceProps {
  asset: Asset;
  onBack: () => void;
  onRefresh?: () => void;
  /** 从目录页“查看质量”等入口打开时指定的初始页签；无数据时仍按回落规则处理。 */
  initialTab?: string;
  /** 页签变化时同步 URL（atab），便于刷新与治理总览下钻后保持一致。 */
  onTabChange?: (tab: string) => void;
}

/**
 * 完整资产工作区：取代右侧 300px 窄栏，占满内容宽度。
 * 页签只注册已实现能力（概览、Schema、质量、血缘、快照与维护、权限与访问、使用与共享、语义、AI 与模型）；
 * 各项明细各自走独立 GET + Record[T] / Collection[T]，不进入 2 秒一次的 SSE 快照。
 * 步骤 22 的 AI 资产是资产的扩展类型：不新增主导航（路线图 7.2），
 * 只在有模型 / Agent 消费本资产时追加「AI 与模型」页签。
 */
export function AssetWorkspace({ asset, onBack, onRefresh, initialTab, onTabChange }: AssetWorkspaceProps) {
  const [activeTab, setActiveTab] = useState<string>(() => resolveAssetTab(initialTab));
  const [lineageQuery, setLineageQuery] = useState<LineageGraphQuery>({ direction: 'both', depth: DEFAULT_LINEAGE_DEPTH, column: '' });
  const [snapshotLimit, setSnapshotLimit] = useState(DEFAULT_SNAPSHOT_LIMIT);
  const resource = useResource<AssetProfile>(`/api/v1/assets/${encodeURIComponent(asset.id)}/profile`, { shape: 'record' });
  const schemaResource = useResource<AssetSchemaModel>(`/api/v1/assets/${encodeURIComponent(asset.id)}/schema`, { shape: 'record' });
  const qualityResource = useResource<AssetQualityModel>(`/api/v1/assets/${encodeURIComponent(asset.id)}/quality`, { shape: 'record' });
  const lineageUrl = useMemo(() => buildLineageRequestUrl(asset.id, lineageQuery), [asset.id, lineageQuery]);
  const lineageResource = useResource<LineageGraph>(lineageUrl, { shape: 'record' });
  const snapshotsUrl = useMemo(
    () => `/api/v1/assets/${encodeURIComponent(asset.id)}/snapshots?limit=${snapshotLimit}`,
    [asset.id, snapshotLimit],
  );
  const snapshotsResource = useResource<SnapshotDetail>(snapshotsUrl, { shape: 'record' });
  const accessUrl = `/api/v1/assets/${encodeURIComponent(asset.id)}/access`;
  const accessResource = useResource<AssetAccessModel>(accessUrl, { shape: 'record' });
  const accessRecordsUrl = useMemo(
    () => `/api/v1/assets/${encodeURIComponent(asset.id)}/access/records?limit=50`,
    [asset.id],
  );
  const accessRecordsResource = useResource<AccessRecord>(accessRecordsUrl, { shape: 'collection' });
  const accessChangesUrl = `/api/v1/assets/${encodeURIComponent(asset.id)}/access/changes`;
  const accessChangesResource = useResource<AccessPermissionChange>(accessChangesUrl, { shape: 'collection' });
  // 步骤 20：使用与共享页签走两个独立 GET；页签只在 usage 记录可用时展示，
  // 共享集合仍然独立请求，未采集时由页签内的 DataStatePanel 解释。
  const usageUrl = `/api/v1/assets/${encodeURIComponent(asset.id)}/usage`;
  const usageResource = useResource<AssetUsageModel>(usageUrl, { shape: 'record' });
  const sharingUrl = `/api/v1/assets/${encodeURIComponent(asset.id)}/sharing`;
  const sharingResource = useResource<SharingObject>(sharingUrl, { shape: 'collection' });
  // 步骤 21：语义页签走两个独立 GET —— 资产语义定义（实体 / 关系 / 指标）
  // 与全量指标注册表（认证覆盖、fan-out 与验证样本缺口）。两者都不进入 SSE 快照。
  const semanticsUrl = `/api/v1/assets/${encodeURIComponent(asset.id)}/semantics`;
  const semanticsResource = useResource<AssetSemanticsModel>(semanticsUrl, { shape: 'record' });
  const semanticsRegistryResource = useResource<MetricDefinitionSummary>('/api/v1/semantics/metrics', { shape: 'collection' });
  // 步骤 22：AI 与模型页签走两个独立 GET —— 资产 AI 上下文（谁在消费本资产、暴露摘要、
  // 端到端链路）与选中 AI 资产的治理明细（依赖、工具、调用与成本、配置变更、Trace）。
  // 两者都不进入 SSE 快照；没有 AI 消费者时不建立空页签（路线图 7.2 / 12.6）。
  const aiContextUrl = `/api/v1/assets/${encodeURIComponent(asset.id)}/ai`;
  const aiContextResource = useResource<AssetAIContext>(aiContextUrl, { shape: 'record' });
  const aiContext = aiContextResource.record;
  const [selectedAIAsset, setSelectedAIAsset] = useState<string | null>(null);
  const aiAssetId = selectedAIAsset ?? aiContext?.consumers?.[0]?.assetId ?? null;
  const aiDetailUrl = aiAssetId ? `/api/v1/ai/assets/${encodeURIComponent(aiAssetId)}` : null;
  const aiDetailResource = useResource<AIAssetDetail>(aiDetailUrl, { shape: 'record', enabled: Boolean(aiDetailUrl) });
  const profile = resource.record;
  const schema = schemaResource.record;
  const quality = qualityResource.record;
  const lineage = lineageResource.record;
  const snapshots = snapshotsResource.record;
  const access = accessResource.record;
  const usage = usageResource.record;
  const sharing = sharingResource.data;
  const semantics = semanticsResource.record;
  const semanticsRegistry = semanticsRegistryResource.data;
  // 语义页签里选中的指标由工作区持有：默认取本资产相关指标的第一个，
  // 也可以在完整注册表中选择其它指标；详情走独立 GET，不进入 SSE 快照。
  const [selectedSemanticMetric, setSelectedSemanticMetric] = useState<string | null>(null);
  const semanticMetricId = selectedSemanticMetric ?? semantics?.metrics?.[0]?.id ?? null;
  const semanticMetricUrl = semanticMetricId
    ? `/api/v1/semantics/metrics/${encodeURIComponent(semanticMetricId)}`
    : null;
  const semanticMetricResource = useResource<MetricDefinitionDetail>(semanticMetricUrl, {
    shape: 'record',
    enabled: Boolean(semanticMetricUrl),
  });
  // Schema 页签只在确有字段数据时展示：资产模型已有字段，或 Schema 接口返回了可用明细。
  const schemaAvailable = Boolean(schema) || (asset.schemaFields?.length ?? 0) > 0;
  // 页签提示使用顶层字段数，与概览页的字段摘要保持一致；含嵌套的总数在 Schema 页签内展示。
  const schemaFieldCount = schema ? schema.currentVersion?.columns?.length ?? 0 : asset.schemaFields?.length ?? 0;
  // 血缘页签只在接口返回可用节点时展示；遮罩节点同样算可用数据，不能退化成「无下游」。
  const lineageAvailable = Boolean(lineage && (lineage.nodes?.length ?? 0) > 0);
  const lineageNodeCount = lineage?.nodes?.length ?? 0;
  const lineageMaskedCount = summarizeMaskedNodes(lineage?.nodes ?? []).maskedCount;
  // 质量页签只在质量明细可用时展示：接口返回“没有规则”也算可用数据，
  // 因为覆盖率缺口本身就是需要暴露的结论；未接入或采集失败时不建立空页签。
  const qualityAvailable = Boolean(quality);
  const qualityRuleCount = quality?.rules?.length ?? 0;
  const qualityFailedCount = quality?.results?.filter((result) => result.status === 'fail').length ?? 0;
  // 快照与维护页签只在快照明细可用时展示；视图资产也保留页签，用来解释没有物理布局。
  const snapshotsAvailable = Boolean(snapshots);
  const snapshotCount = snapshots?.snapshots.value?.retainedSnapshotCount ?? 0;
  const snapshotsPhysical = snapshots?.hasPhysicalLayout;
  // 权限与访问页签只在聚合可用时展示：策略未配置或全部未采集本身也是需要解释的结论。
  // 被拒绝访问与低置信度分类优先出现在页签提示里，避免被「N 授权」淹没。
  const accessAvailable = Boolean(access);
  const accessGrantCount = access?.effectiveGrants.state === 'collected' ? access.effectiveGrants.items.length : 0;
  const accessDeniedCount = access?.deniedRecordCount ?? 0;
  const accessLowConfidenceCount = access?.sensitivity.lowConfidenceCount ?? 0;
  // 使用与共享页签只在 usage 记录可用时展示：零访问本身也是需要解释的结论，
  // 未确认弃用消费者优先出现在页签提示里。
  const usageAvailable = Boolean(usage);
  const usageQueryCount = usage?.summary?.queryCount ?? 0;
  const usageUnconfirmedCount = usage?.deprecation?.unconfirmedCount ?? 0;
  // 语义页签只在语义定义真正带实体或指标时展示：未纳入语义模型的资产（例如事件表）
  // 不建立空页签，落回概览；这正好符合路线图 12.6「不为空能力建立空导航」。
  const semanticsSummary = summarizeAssetSemantics(semantics);
  const semanticsAvailable = semanticsSummary.available
    && semanticsSummary.entityCount + semanticsSummary.metricCount > 0;
  const semanticsMetricCount = semanticsSummary.metricCount;
  const semanticsCertifiedCount = semanticsSummary.certifiedCount;
  const semanticsFanOutCount = semanticsSummary.fanOutCount;
  // AI 与模型页签只在有 AI 消费者时展示：没有模型 / Agent 消费本资产时不建立空页签，
  // 风险与证据不足优先出现在提示里，避免被「N 个资产」淹没。
  const aiTabHint = describeAssetAIContext(aiContext);
  const aiAvailable = aiTabHint.available;
  const aiConsumerCount = aiTabHint.consumerCount;
  const aiAttentionCount = aiTabHint.attentionCount;
  const aiLowConfidenceCount = aiContext?.exposure?.lowConfidenceCount ?? 0;
  const columnOptions = useMemo(() => {
    const fromSchema = schema?.currentVersion?.columns?.map((column) => column.name).filter(Boolean) ?? [];
    const fromAsset = asset.schemaFields?.map((field) => field.name).filter(Boolean) ?? [];
    return Array.from(new Set([...fromSchema, ...fromAsset]));
  }, [schema, asset.schemaFields]);
  const tabs = useMemo(
    () => buildAssetTabs(
      profile,
      { available: schemaAvailable, fieldCount: schemaFieldCount },
      { available: lineageAvailable, nodeCount: lineageNodeCount, maskedCount: lineageMaskedCount },
      { available: qualityAvailable, ruleCount: qualityRuleCount, failedRuleCount: qualityFailedCount, scoreState: quality?.score?.scoreState },
      { available: snapshotsAvailable, snapshotCount, hasPhysicalLayout: snapshotsPhysical },
      { available: accessAvailable, grantCount: accessGrantCount, deniedRecordCount: accessDeniedCount, lowConfidenceCount: accessLowConfidenceCount },
      { available: usageAvailable, queryCount: usageQueryCount, unconfirmedConsumerCount: usageUnconfirmedCount },
      {available: semanticsAvailable, metricCount: semanticsMetricCount, certifiedCount: semanticsCertifiedCount, fanOutCount: semanticsFanOutCount},
      { available: aiAvailable, consumerCount: aiConsumerCount, attentionCount: aiAttentionCount, lowConfidenceCount: aiLowConfidenceCount },
    ),
    [profile, schemaAvailable, schemaFieldCount, lineageAvailable, lineageNodeCount, lineageMaskedCount, qualityAvailable, qualityRuleCount, qualityFailedCount, quality?.score?.scoreState, snapshotsAvailable, snapshotCount, snapshotsPhysical, accessAvailable, accessGrantCount, accessDeniedCount, accessLowConfidenceCount, usageAvailable, usageQueryCount, usageUnconfirmedCount, semanticsAvailable, semanticsMetricCount, semanticsCertifiedCount, semanticsFanOutCount, aiAvailable, aiConsumerCount, aiAttentionCount, aiLowConfidenceCount],
  );
  const active = resolveAssetTab(activeTab, tabs);
  const impactUrl = useMemo(() => buildImpactRequestUrl(asset.id, lineageQuery.column), [asset.id, lineageQuery.column]);
  const impactResource = useResource<ImpactAnalysis>(impactUrl, { shape: 'record', enabled: active === 'lineage' });
  const maintenanceResource = useResource<MaintenanceDetail>(
    `/api/v1/assets/${encodeURIComponent(asset.id)}/maintenance`,
    { shape: 'record' },
  );
  const maintenance = maintenanceResource.record;
  const tableType = describeTableType(profile?.tableType);
  const idBase = `asset-${asset.id}`;
  const subtitle = profile?.businessDescription?.trim()
    ? profile.businessDescription.trim()
    : `${assetValue(asset.namespace)} · ${tableType.label}`;

  return (
    <section className="asset-workspace" aria-label={`${asset.name} 资产工作区`}>
      <nav className="asset-breadcrumb" aria-label="资产路径">
        <button type="button" className="asset-back" onClick={onBack} aria-label="返回湖仓资产目录">
          <ArrowLeft size={14} aria-hidden="true" />
          <span>湖仓资产</span>
        </button>
        <span className="asset-breadcrumb-sep" aria-hidden="true">/</span>
        <span className="asset-breadcrumb-current" aria-current="page">{asset.name}</span>
      </nav>

      <header className="asset-workspace-head">
        <div className="asset-identity">
          <span className="asset-glyph-large" aria-hidden="true"><Database size={24} /></span>
          <div>
            <div className="asset-identity-eyebrow">
              <span>{assetValue(asset.namespace)}</span>
              <i aria-hidden="true" />
              <span>{tableType.label}</span>
              <i aria-hidden="true" />
              <span>{assetValue(asset.format)}</span>
            </div>
            <h1>{asset.name}</h1>
            <p>{subtitle}</p>
          </div>
        </div>
        <div className="asset-workspace-actions">
          <EvidenceBadge evidence={asset.evidence} compact={false} />
          <small className="asset-evidence-source">{asset.evidence?.source?.trim() || '来源未标注'}</small>
          <EvidenceDetail evidence={asset.evidence} summary="目录证据" />
          <button type="button" className="secondary-action" onClick={onRefresh} disabled={!onRefresh}><RefreshCw size={14} />刷新目录</button>
        </div>
      </header>

      <Tabs items={tabs} activeId={active} onChange={(tab) => { setActiveTab(tab); onTabChange?.(tab); }} label="资产页签" idBase={idBase} className="asset-tabs" />
      <TabPanel idBase={idBase} id="overview" active={active === 'overview'} className="asset-tab-panel">
        <AssetOverview
          asset={asset}
          profile={profile}
          state={resource.state}
          reason={resource.reason}
          recordEvidence={resource.evidence ?? null}
          onOpenSchema={schemaAvailable ? () => setActiveTab('schema') : undefined}
          onRetry={() => void resource.reload()}
        />
      </TabPanel>
      <TabPanel idBase={idBase} id="schema" active={active === 'schema'} className="asset-tab-panel">
        <AssetSchema
          assetName={asset.name}
          schema={schema}
          state={schemaResource.state}
          reason={schemaResource.reason}
          recordEvidence={schemaResource.evidence ?? null}
          onRetry={() => void schemaResource.reload()}
        />
      </TabPanel>
      <TabPanel idBase={idBase} id="quality" active={active === 'quality'} className="asset-tab-panel">
        <AssetQuality
          assetId={asset.id}
          assetName={asset.name}
          quality={quality}
          state={qualityResource.state}
          reason={qualityResource.reason}
          recordEvidence={qualityResource.evidence ?? null}
          onRetry={() => void qualityResource.reload()}
        />
      </TabPanel>
      <TabPanel idBase={idBase} id="lineage" active={active === 'lineage'} className="asset-tab-panel">
        <AssetLineage
          assetName={asset.name}
          assetId={asset.id}
          columns={columnOptions}
          query={lineageQuery}
          onQueryChange={setLineageQuery}
          graph={lineage}
          graphState={lineageResource.state}
          graphReason={lineageResource.reason}
          graphEvidence={lineageResource.evidence ?? null}
          onRetryGraph={() => void lineageResource.reload()}
          impact={impactResource.record}
          impactState={impactResource.state}
          impactReason={impactResource.reason}
          impactEvidence={impactResource.evidence ?? null}
          onRetryImpact={() => void impactResource.reload()}
        />
      </TabPanel>
      {snapshotsAvailable && (
        <TabPanel idBase={idBase} id="snapshots" active={active === 'snapshots'} className="asset-tab-panel">
          <AssetSnapshots
            assetId={asset.id}
            assetName={asset.name}
            detail={snapshots}
            state={snapshotsResource.state}
            reason={snapshotsResource.reason}
            evidence={snapshotsResource.evidence ?? null}
            maintenance={maintenance}
            maintenanceState={maintenanceResource.state}
            maintenanceReason={maintenanceResource.reason}
            maintenanceEvidence={maintenanceResource.evidence ?? null}
            limit={snapshotLimit}
            onLimitChange={setSnapshotLimit}
            onRetry={() => {
              void snapshotsResource.reload();
              void maintenanceResource.reload();
            }}
          />
        </TabPanel>
      )}
      {accessAvailable && (
        <TabPanel idBase={idBase} id="access" active={active === 'access'} className="asset-tab-panel">
          <AssetAccess
            assetId={asset.id}
            assetName={asset.name}
            access={access}
            state={accessResource.state}
            reason={accessResource.reason}
            evidence={accessResource.evidence ?? null}
            records={accessRecordsResource.data}
            recordsState={accessRecordsResource.state}
            recordsReason={accessRecordsResource.reason}
            recordsEvidence={accessRecordsResource.evidence ?? null}
            changes={accessChangesResource.data}
            changesState={accessChangesResource.state}
            changesReason={accessChangesResource.reason}
            changesEvidence={accessChangesResource.evidence ?? null}
            onRetry={() => {
              void accessResource.reload();
              void accessRecordsResource.reload();
              void accessChangesResource.reload();
            }}
          />
        </TabPanel>
      )}
      {usageAvailable && (
        <TabPanel idBase={idBase} id="usage" active={active === 'usage'} className="asset-tab-panel">
          <AssetUsage
            assetId={asset.id}
            assetName={asset.name}
            usage={usage}
            state={usageResource.state}
            reason={usageResource.reason}
            evidence={usageResource.evidence ?? null}
            sharing={sharing}
            sharingState={sharingResource.state}
            sharingReason={sharingResource.reason}
            sharingEvidence={sharingResource.evidence ?? null}
            onRetry={() => {
              void usageResource.reload();
              void sharingResource.reload();
            }}
          />
        </TabPanel>
      )}
      {semanticsAvailable && (
        <TabPanel idBase={idBase} id="semantics" active={active === 'semantics'} className="asset-tab-panel">
          <AssetSemantics
            assetId={asset.id}
            assetName={asset.name}
            semantics={semantics}
            state={semanticsResource.state}
            reason={semanticsResource.reason}
            evidence={semanticsResource.evidence ?? null}
            metricId={semanticMetricId}
            onSelectMetric={setSelectedSemanticMetric}
            metric={semanticMetricResource.record}
            metricState={semanticMetricResource.state}
            metricReason={semanticMetricResource.reason}
            metricEvidence={semanticMetricResource.evidence ?? null}
            onRetryMetric={() => void semanticMetricResource.reload()}
            registry={semanticsRegistry}
            registryState={semanticsRegistryResource.state}
            registryReason={semanticsRegistryResource.reason}
            registryEvidence={semanticsRegistryResource.evidence ?? null}
            onRetry={() => {
              void semanticsResource.reload();
              void semanticsRegistryResource.reload();
            }}
          />
        </TabPanel>
      )}
      {aiAvailable && (
        <TabPanel idBase={idBase} id="ai" active={active === 'ai'} className="asset-tab-panel">
          <AssetAI
            assetId={asset.id}
            assetName={asset.name}
            context={aiContext}
            state={aiContextResource.state}
            reason={aiContextResource.reason}
            evidence={aiContextResource.evidence ?? null}
            selectedAssetId={aiAssetId}
            onSelectAsset={setSelectedAIAsset}
            detail={aiDetailResource.record}
            detailState={aiDetailResource.state}
            detailReason={aiDetailResource.reason}
            detailEvidence={aiDetailResource.evidence ?? null}
            onRetryDetail={() => void aiDetailResource.reload()}
            onRetry={() => {
              void aiContextResource.reload();
              if (aiAssetId) void aiDetailResource.reload();
            }}
          />
        </TabPanel>
      )}
    </section>
  );
}
