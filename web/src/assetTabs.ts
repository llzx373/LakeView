import type { AssetProfile, QualityScoreState } from './types';
import type { TabItem } from './components/Tabs';

/**
 * 资产页签注册表。已实现的页签：概览（步骤 03）、Schema（步骤 04）、
 * 质量（步骤 06）、血缘（步骤 05）、快照与维护（步骤 11）、权限与访问（步骤 13）、
 * 使用与共享（步骤 20）、语义（步骤 21）与 AI 与模型（步骤 22）。
 *
 * AI 资产是湖仓资产的扩展类型，不新增独立导航页（路线图 7.2）：只有当本资产
 * 确实被已登记的模型 / Agent 消费时，才追加「AI 与模型」页签；没有消费者时不建立
 * 空页签，回落规则与其它页签保持一致（路线图 12.6）。
 */
export const ASSET_TABS: readonly TabItem[] = [
  { id: 'overview', label: '概览' },
  { id: 'schema', label: 'Schema' },
  { id: 'quality', label: '质量' },
  { id: 'lineage', label: '血缘' },
  { id: 'snapshots', label: '快照与维护' },
  { id: 'access', label: '权限与访问' },
  { id: 'usage', label: '使用与共享' },
  { id: 'semantics', label: '语义' },
  { id: 'ai', label: 'AI 与模型' },
];

export const DEFAULT_ASSET_TAB = 'overview';
export const SCHEMA_ASSET_TAB = 'schema';
export const QUALITY_ASSET_TAB = 'quality';
export const LINEAGE_ASSET_TAB = 'lineage';
export const SNAPSHOTS_ASSET_TAB = 'snapshots';
export const ACCESS_ASSET_TAB = 'access';
export const USAGE_ASSET_TAB = 'usage';
export const SEMANTICS_ASSET_TAB = 'semantics';
export const AI_ASSET_TAB = 'ai';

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
 * 质量页签的可用性。质量明细来自独立 GET 接口：
 * - 没有质量明细（未接入 / 采集失败）时不建立空页签；
 * - 接口返回“没有规则”仍算可用数据，因为覆盖率缺口本身就是结论，
 *   此时提示写「无规则」，不能隐藏页签让缺口不可见。
 */
export interface AssetQualityTabAvailability {
  available: boolean;
  /** 规则数；为 0 时提示「无规则」。 */
  ruleCount?: number;
  /** 失败规则数，用于页签提示。 */
  failedRuleCount?: number;
  /** 质量分状态；not-run 时提示「未运行」。 */
  scoreState?: QualityScoreState;
}

/**
 * 快照与维护页签的可用性。明细来自独立 GET 接口：
 * - 记录不可用（未接入 / 采集失败）时不建立空页签；
 * - 视图资产没有物理布局时仍保留页签，用来解释“没有快照、没有文件”的原因，
 *   此时提示写「无物理布局」，而不是隐藏或显示 0 个快照。
 */
export interface AssetSnapshotsTabAvailability {
  available: boolean;
  /** 保留快照数；为 0 或未采集时不显示计数。 */
  snapshotCount?: number;
  /** 是否有物理布局；false 时提示「无物理布局」。 */
  hasPhysicalLayout?: boolean;
}

/**
 * 权限与访问页签的可用性。明细来自独立 GET 接口：
 * - 记录不可用（未接入 / 采集失败）时不建立空页签；
 * - 返回“没有有效权限”仍算可用数据，因为策略缺口本身就是结论；
 * - denied 与低置信度优先作为提示，避免被「N 授权」淹没。
 */
export interface AssetAccessTabAvailability {
  available: boolean;
  /** 有效权限条目数；为 0 或未采集时不显示授权计数。 */
  grantCount?: number;
  /** 被拒绝的访问记录数；大于 0 时优先提示。 */
  deniedRecordCount?: number;
  /** 低置信度分类数；大于 0 时提示需要复核。 */
  lowConfidenceCount?: number;
}

/**
 * 使用与共享页签的可用性。明细来自两个独立 GET（usage + sharing）：
 * - 记录不可用（未接入 / 采集失败）时不建立空页签；
 * - 返回“没有访问记录”仍算可用数据，因为零访问本身是结论；
 * - 未确认弃用消费者优先作为提示，避免被查询次数淹没。
 */
export interface AssetUsageTabAvailability {
  available: boolean;
  /** 查询次数；已采集的 0 次显示「无访问记录」。 */
  queryCount?: number;
  /** 未确认弃用消费者数；大于 0 时优先提示。 */
  unconfirmedConsumerCount?: number;
}

/**
 * 语义页签的可用性。明细来自独立 GET `/api/v1/assets/{id}/semantics`：
 * - 记录不可用（未纳入语义模型 / 未接入 / 采集失败）时不建立空页签；
 * - 有实体或指标即算可用数据；认证状态是定义，不能当验证结论，因此提示用「已认证」而非「已验证」；
 * - fan-out 风险数优先于认证数出现在提示里，避免风险被覆盖统计淹没。
 */
export interface AssetSemanticsTabAvailability {
  available: boolean;
  /** 与该资产相关的指标数；为 0 或未采集时不显示计数。 */
  metricCount?: number;
  /** 已认证定义数（不是验证结果）。 */
  certifiedCount?: number;
  /** fan-out 风险指标数；大于 0 时优先提示。 */
  fanOutCount?: number;
}

/**
 * AI 与模型页签的可用性。明细来自独立 GET `/api/v1/assets/{id}/ai`：
 * - 记录不可用（未接入 / 采集失败 / 没有 AI 消费者）时不建立空页签；
 * - 记录可用即算有数据：风险与证据不足优先出现在提示里，避免被数量淹没；
 * - 未采集的策略不显示成「已覆盖」，页签只做计数，不给出安全结论。
 */
export interface AssetAITabAvailability {
  available: boolean;
  /** 消费该资产的 AI 资产数；为 0 或未采集时不显示计数。 */
  consumerCount?: number;
  /** 需要优先处理的消费者数（高 / 严重 / 无法判定）；大于 0 时优先提示。 */
  attentionCount?: number;
  /** 低置信度分类数；大于 0 时提示需要人工复核。 */
  lowConfidenceCount?: number;
}

/**
 * 返回当前可用页签：
 * - 概览始终存在，用画像字段数作为提示；
 * - Schema 仅在 schema.available=true 时追加，并显示字段数提示；
 * - 质量仅在 quality.available=true 时追加；有规则显示规则数，无规则显示「无规则」；
 * - 血缘仅在 lineage.available=true 时追加，并显示节点数提示；
 * - 快照与维护仅在 snapshots.available=true 时追加；有物理布局显示快照数，否则显示「无物理布局」；
 * - 权限与访问仅在 access.available=true 时追加；拒绝与低置信度优先作为提示；
 * - 使用与共享仅在 usage.available=true 时追加；未确认弃用消费者优先，其次显示查询次数；
 * - 语义仅在 semantics.available=true 时追加；fan-out 风险优先，其次显示已认证定义数；
 * - AI 与模型仅在 ai.available=true 时追加；需优先处理的风险优先，其次低置信度，最后消费者数。
 */
export function buildAssetTabs(
  profile?: AssetProfile | null,
  schema?: AssetSchemaTabAvailability | null,
  lineage?: AssetLineageTabAvailability | null,
  quality?: AssetQualityTabAvailability | null,
  snapshots?: AssetSnapshotsTabAvailability | null,
  access?: AssetAccessTabAvailability | null,
  usage?: AssetUsageTabAvailability | null,
  semantics?: AssetSemanticsTabAvailability | null,
  ai?: AssetAITabAvailability | null,
): readonly TabItem[] {
  return ASSET_TABS
    .filter((tab) => tab.id !== SCHEMA_ASSET_TAB || schema?.available === true)
    .filter((tab) => tab.id !== LINEAGE_ASSET_TAB || lineage?.available === true)
    .filter((tab) => tab.id !== QUALITY_ASSET_TAB || quality?.available === true)
    .filter((tab) => tab.id !== SNAPSHOTS_ASSET_TAB || snapshots?.available === true)
    .filter((tab) => tab.id !== ACCESS_ASSET_TAB || access?.available === true)
    .filter((tab) => tab.id !== USAGE_ASSET_TAB || usage?.available === true)
    .filter((tab) => tab.id !== SEMANTICS_ASSET_TAB || semantics?.available === true)
    .filter((tab) => tab.id !== AI_ASSET_TAB || ai?.available === true)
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
      if (tab.id === QUALITY_ASSET_TAB) {
        const ruleCount = quality?.ruleCount;
        if (typeof ruleCount !== 'number' || !Number.isFinite(ruleCount)) return tab;
        if (ruleCount <= 0) return { ...tab, hint: '无规则' };
        const failedCount = quality?.failedRuleCount;
        if (typeof failedCount === 'number' && Number.isFinite(failedCount) && failedCount > 0) {
          return { ...tab, hint: `${ruleCount} 规则 · ${failedCount} 失败` };
        }
        if (quality?.scoreState === 'not-run') return { ...tab, hint: `${ruleCount} 规则 · 未运行` };
        return { ...tab, hint: `${ruleCount} 规则` };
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
      if (tab.id === SNAPSHOTS_ASSET_TAB) {
        if (snapshots?.hasPhysicalLayout === false) return { ...tab, hint: '无物理布局' };
        const snapshotCount = snapshots?.snapshotCount;
        if (typeof snapshotCount !== 'number' || !Number.isFinite(snapshotCount) || snapshotCount <= 0) return tab;
        return { ...tab, hint: `${snapshotCount} 快照` };
      }
      if (tab.id === ACCESS_ASSET_TAB) {
        const denied = access?.deniedRecordCount;
        const lowConfidence = access?.lowConfidenceCount;
        const grantCount = access?.grantCount;
        const hints: string[] = [];
        if (typeof denied === 'number' && Number.isFinite(denied) && denied > 0) hints.push(`${denied} 拒绝`);
        if (typeof lowConfidence === 'number' && Number.isFinite(lowConfidence) && lowConfidence > 0) hints.push(`${lowConfidence} 低置信度`);
        if (hints.length === 0 && typeof grantCount === 'number' && Number.isFinite(grantCount) && grantCount > 0) hints.push(`${grantCount} 授权`);
        return hints.length ? { ...tab, hint: hints.join(' · ') } : tab;
      }
      if (tab.id === USAGE_ASSET_TAB) {
        const unconfirmed = usage?.unconfirmedConsumerCount;
        if (typeof unconfirmed === 'number' && Number.isFinite(unconfirmed) && unconfirmed > 0) {
          return { ...tab, hint: `${unconfirmed} 消费者待确认` };
        }
        const queryCount = usage?.queryCount;
        if (typeof queryCount !== 'number' || !Number.isFinite(queryCount)) return tab;
        if (queryCount <= 0) return { ...tab, hint: '无访问记录' };
        return { ...tab, hint: `${queryCount.toLocaleString('zh-CN')} 次查询` };
      }
      if (tab.id === SEMANTICS_ASSET_TAB) {
        const metricCount = semantics?.metricCount;
        if (typeof metricCount !== 'number' || !Number.isFinite(metricCount) || metricCount <= 0) return tab;
        const fanOutCount = semantics?.fanOutCount;
        if (typeof fanOutCount === 'number' && Number.isFinite(fanOutCount) && fanOutCount > 0) {
          return { ...tab, hint: `${metricCount} 指标 · ${fanOutCount} fan-out` };
        }
        const certifiedCount = semantics?.certifiedCount;
        if (typeof certifiedCount === 'number' && Number.isFinite(certifiedCount) && certifiedCount > 0) {
          return { ...tab, hint: `${metricCount} 指标 · ${certifiedCount} 已认证` };
        }
        return { ...tab, hint: `${metricCount} 指标` };
      }
      if (tab.id === AI_ASSET_TAB) {
        const consumerCount = ai?.consumerCount;
        if (typeof consumerCount !== 'number' || !Number.isFinite(consumerCount) || consumerCount <= 0) return tab;
        const attentionCount = ai?.attentionCount;
        if (typeof attentionCount === 'number' && Number.isFinite(attentionCount) && attentionCount > 0) {
          return { ...tab, hint: `${consumerCount} 资产 · ${attentionCount} 需优先处理` };
        }
        const lowConfidenceCount = ai?.lowConfidenceCount;
        if (typeof lowConfidenceCount === 'number' && Number.isFinite(lowConfidenceCount) && lowConfidenceCount > 0) {
          return { ...tab, hint: `${consumerCount} 资产 · ${lowConfidenceCount} 低置信度` };
        }
        return { ...tab, hint: `${consumerCount} 资产` };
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

/** 资产页签的 URL 参数名；与 `?page=assets&asset=...` 组合使用。 */
export const ASSET_TAB_PARAM = 'atab';

/** 从 URL 查询串读取资产页签参数（atab），供治理总览下钻到质量 / 血缘 / 权限等页签。 */
export function getAssetTabFromSearch(search: string): string | undefined {
  const value = new URLSearchParams(search).get(ASSET_TAB_PARAM)?.trim();
  return value || undefined;
}

/** 把资产页签写回 URL；概览为默认页签，不写入参数。 */
export function withAssetTabInUrl(tab: string, currentUrl: string): string {
  const url = new URL(currentUrl);
  if (tab && tab !== DEFAULT_ASSET_TAB) url.searchParams.set(ASSET_TAB_PARAM, tab);
  else url.searchParams.delete(ASSET_TAB_PARAM);
  return `${url.pathname}${url.search}${url.hash}`;
}
