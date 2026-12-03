import type { AssetProfile } from './types';
import type { TabItem } from './components/Tabs';

/**
 * 资产页签注册表。已实现的页签：概览（步骤 03）、Schema（步骤 04）、血缘（步骤 05）。
 * 其余能力（06 质量、11 快照、13 权限、20 使用热度、21 语义）尚未实现，
 * 路线图 7.2 / 12.6 禁止为它们建立空导航，必须等对应能力落地后再追加。
 */
export const ASSET_TABS: readonly TabItem[] = [
  { id: 'overview', label: '概览' },
  { id: 'schema', label: 'Schema' },
  { id: 'lineage', label: '血缘' },
];

export const DEFAULT_ASSET_TAB = 'overview';
export const SCHEMA_ASSET_TAB = 'schema';
export const LINEAGE_ASSET_TAB = 'lineage';

/**
 * 血缘页签的可用性。血缘图来自独立 GET 接口，
 * 只有接口返回可用节点时才展示；没有血缘数据时不建立空页签（路线图 12.6）。
 * 遮罩节点同样算可用数据：权限受限不等于没有血缘。
 */
export interface AssetLineageTabAvailability {
  available: boolean;
  /** 可见与遮罩节点总数；未采集或为 0 时不显示计数。 */
  nodeCount?: number;
  /** 被遮罩节点数；用于提示「权限受限」而不是「无下游」。 */
  maskedCount?: number;
}

/**
 * Schema 页签的可用性。Schema 明细来自独立 GET 接口，
 * 只有资产模型本身已有字段、或 Schema 接口返回了可用明细时才展示；
 * 既没有字段也没有明细时不建立空页签（路线图 12.6）。
 */
export interface AssetSchemaTabAvailability {
  available: boolean;
  /** 字段数（含嵌套）；未采集或为 0 时不显示计数，避免把 0 当作已采集。 */
  fieldCount?: number;
}

/**
 * 返回当前可用页签：
 * - 概览始终存在，用画像字段数作为提示；
 * - Schema 仅在 schema.available=true 时追加，并显示字段数提示；
 * - 血缘仅在 lineage.available=true 时追加，并显示节点数提示。
 */
export function buildAssetTabs(
  profile?: AssetProfile | null,
  schema?: AssetSchemaTabAvailability | null,
  lineage?: AssetLineageTabAvailability | null,
): readonly TabItem[] {
  return ASSET_TABS
    .filter((tab) => tab.id !== SCHEMA_ASSET_TAB || schema?.available === true)
    .filter((tab) => tab.id !== LINEAGE_ASSET_TAB || lineage?.available === true)
    .map((tab) => {
      if (tab.id === DEFAULT_ASSET_TAB) {
        const fieldCount = profile?.fieldGuide?.fieldCount;
        return typeof fieldCount === 'number' && Number.isFinite(fieldCount) && fieldCount > 0
          ? { ...tab, hint: `${fieldCount} 字段` }
          : tab;
      }
      if (tab.id === SCHEMA_ASSET_TAB) {
        const fieldCount = schema?.fieldCount;
        return typeof fieldCount === 'number' && Number.isFinite(fieldCount) && fieldCount > 0
          ? { ...tab, hint: `${fieldCount} 字段` }
          : tab;
      }
      if (tab.id === LINEAGE_ASSET_TAB) {
        const nodeCount = lineage?.nodeCount;
        if (typeof nodeCount !== 'number' || !Number.isFinite(nodeCount) || nodeCount <= 0) return tab;
        const maskedCount = lineage?.maskedCount;
        const maskedHint = typeof maskedCount === 'number' && Number.isFinite(maskedCount) && maskedCount > 0
          ? ` · ${maskedCount} 受限`
          : '';
        return { ...tab, hint: `${nodeCount} 节点${maskedHint}` };
      }
      return tab;
    });
}

/** URL 或本地状态里的页签 id 必须回落到已实现（且当前可用）页签，不能渲染不存在的空面板。 */
export function resolveAssetTab(id?: string | null, tabs: readonly TabItem[] = ASSET_TABS): string {
  const requested = id?.trim();
  if (requested && tabs.some((tab) => tab.id === requested)) return requested;
  return tabs[0]?.id ?? DEFAULT_ASSET_TAB;
}

/** 判断某个页签 id 是否已经实现并可展示（不判断当前资产是否有数据）。 */
export function isAssetTabId(id?: string | null, tabs: readonly TabItem[] = ASSET_TABS): boolean {
  const requested = id?.trim();
  return Boolean(requested) && tabs.some((tab) => tab.id === requested);
}
