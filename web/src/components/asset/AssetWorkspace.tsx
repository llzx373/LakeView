import { useMemo, useState } from 'react';
import { ArrowLeft, Database, RefreshCw } from 'lucide-react';
import type { Asset, AssetProfile, AssetSchema as AssetSchemaModel, ImpactAnalysis, LineageGraph, LineageGraphQuery } from '../../types';
import { assetValue } from '../../assetViews';
import { buildAssetTabs, resolveAssetTab } from '../../assetTabs';
import { describeTableType } from '../../assetProfile';
import { DEFAULT_LINEAGE_DEPTH, buildImpactRequestUrl, buildLineageRequestUrl, summarizeMaskedNodes } from '../../lineageGraph';
import { useResource } from '../../useResource';
import { TabPanel, Tabs } from '../Tabs';
import { EvidenceBadge, EvidenceDetail } from '../Evidence';
import { AssetLineage } from './AssetLineage';
import { AssetOverview } from './AssetOverview';
import { AssetSchema } from './AssetSchema';

interface AssetWorkspaceProps {
  asset: Asset;
  onBack: () => void;
  onRefresh?: () => void;
}

/**
 * 完整资产工作区：取代右侧 300px 窄栏，占满内容宽度。
 * 页签只注册已实现能力（概览、Schema、血缘）；画像、Schema 与血缘明细各自走独立 GET + Record[T]，
 * 不进入 2 秒一次的 SSE 快照。
 */
export function AssetWorkspace({ asset, onBack, onRefresh }: AssetWorkspaceProps) {
  const [activeTab, setActiveTab] = useState<string>(() => resolveAssetTab(undefined));
  const [lineageQuery, setLineageQuery] = useState<LineageGraphQuery>({ direction: 'both', depth: DEFAULT_LINEAGE_DEPTH, column: '' });
  const resource = useResource<AssetProfile>(`/api/v1/assets/${encodeURIComponent(asset.id)}/profile`, { shape: 'record' });
  const schemaResource = useResource<AssetSchemaModel>(`/api/v1/assets/${encodeURIComponent(asset.id)}/schema`, { shape: 'record' });
  const lineageUrl = useMemo(() => buildLineageRequestUrl(asset.id, lineageQuery), [asset.id, lineageQuery]);
  const lineageResource = useResource<LineageGraph>(lineageUrl, { shape: 'record' });
  const profile = resource.record;
  const schema = schemaResource.record;
  const lineage = lineageResource.record;
  // Schema 页签只在确有字段数据时展示：资产模型已有字段，或 Schema 接口返回了可用明细。
  const schemaAvailable = Boolean(schema) || (asset.schemaFields?.length ?? 0) > 0;
  // 页签提示使用顶层字段数，与概览页的字段摘要保持一致；含嵌套的总数在 Schema 页签内展示。
  const schemaFieldCount = schema ? schema.currentVersion?.columns?.length ?? 0 : asset.schemaFields?.length ?? 0;
  // 血缘页签只在接口返回可用节点时展示；遮罩节点同样算可用数据，不能退化成「无下游」。
  const lineageAvailable = Boolean(lineage && (lineage.nodes?.length ?? 0) > 0);
  const lineageNodeCount = lineage?.nodes?.length ?? 0;
  const lineageMaskedCount = summarizeMaskedNodes(lineage?.nodes ?? []).maskedCount;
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
    ),
    [profile, schemaAvailable, schemaFieldCount, lineageAvailable, lineageNodeCount, lineageMaskedCount],
  );
  const active = resolveAssetTab(activeTab, tabs);
  const impactUrl = useMemo(() => buildImpactRequestUrl(asset.id, lineageQuery.column), [asset.id, lineageQuery.column]);
  const impactResource = useResource<ImpactAnalysis>(impactUrl, { shape: 'record', enabled: active === 'lineage' });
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

      <Tabs items={tabs} activeId={active} onChange={setActiveTab} label="资产页签" idBase={idBase} className="asset-tabs" />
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
    </section>
  );
}
