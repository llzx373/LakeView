import type { TabItem } from './components/Tabs';
// 运行时导入必须带扩展名：`node --test` 直接加载 .ts 时不做无扩展名解析。
import { HISTORY_PARAM_KEYS } from './historySeries.ts';
import { INCIDENT_PARAM_KEYS, INCIDENTS_OBSERVABILITY_TAB as INCIDENTS_TAB_ID } from './incidentCenter.ts';
import { RECOVERY_OBSERVABILITY_TAB as RECOVERY_TAB_ID, RECOVERY_TAB_LABEL } from './recoveryReadiness.ts';

/**
 * 运维观测页签注册表（步骤 09 / 步骤 10 / 步骤 18 / 步骤 19）。
 *
 * - `realtime` 实时观测：保留原有 GeneratorControl、全链路性能矩阵、SLO GUARDIAN 面板、
 *   实时日志流等内容，组件与文案原样嵌入，不改动其行为；
 * - `queries` 查询工作负载（步骤 09 / 路线图 5.2.2）：筛选栏、慢查询 / 失败查询 / 高扫描查询
 *   排行榜、查询列表与查询详情（耗时分解、IO 与资源、阶段、算子级 Query Profile、
 *   同指纹性能变化、成本估算、错误与重试）；
 * - `history` 持久历史（步骤 10 / 路线图 5.3.4）：7/30/90 天与自定义窗口、分钟/小时/天粒度、
 *   保留期与降采样披露、缺口断点、基线比较与跨组件「字段匹配关联」（非分布式 Trace）；
 * - `incidents` 事故与 SLO（步骤 18 / 路线图 5.3.5）：SLI 公式 / 来源 / 窗口 / 排除条件、
 *   错误预算 burn rate 与预计耗尽时间、告警规则与抑制、通知送达、事故时间线、影响面、
 *   关联证据、Runbook、根因、行动项、复发与 MTTR，以及只登记在本地的 Ack；
 * - `recovery` 恢复与容灾（步骤 19 / 路线图 5.3.6）：备份覆盖矩阵、复制状态与延迟趋势、
 *   RPO / RTO 目标与实测、不可变备份、Failover / Failback、恢复演练与存储责任边界。
 *
 * 四个内置页签保持顺序稳定；新增页签通过 extraTabs 追加，键盘路径与深链接行为保持不变。
 */
export const OBSERVABILITY_TABS: readonly TabItem[] = [
  { id: 'realtime', label: '实时观测' },
  { id: 'queries', label: '查询工作负载' },
  { id: 'history', label: '持久历史' },
  { id: 'incidents', label: '事故与 SLO' },
];

export const DEFAULT_OBSERVABILITY_TAB = 'realtime';
export const REALTIME_OBSERVABILITY_TAB = 'realtime';
export const QUERY_WORKLOAD_OBSERVABILITY_TAB = 'queries';
export const HISTORY_OBSERVABILITY_TAB = 'history';
export const INCIDENTS_OBSERVABILITY_TAB = INCIDENTS_TAB_ID;
export const RECOVERY_OBSERVABILITY_TAB = RECOVERY_TAB_ID;

/** 步骤 19 追加的「恢复与容灾」页签定义；既有四个页签保持不变。 */
export const RECOVERY_TAB_ITEM: TabItem = { id: RECOVERY_OBSERVABILITY_TAB, label: RECOVERY_TAB_LABEL };

/** 返回需要追加到内置页签之后的额外页签（步骤 19 起使用）。 */
export function recoveryObservabilityTabs(): readonly TabItem[] {
  return [RECOVERY_TAB_ITEM];
}

/** 运维观测页签的 URL 参数名；与 `?page=observability` 组合使用。 */
export const OBSERVABILITY_TAB_PARAM = 'qtab';

/** 持久历史页签使用的 URL 参数前缀（见 historySeries.ts 的 HISTORY_PARAM_KEYS）。 */
export const HISTORY_URL_PARAM_PREFIX = 'h';

/** 事故与 SLO 页签使用的 URL 参数名（见 incidentCenter.ts 的 INCIDENT_PARAM_KEYS）。 */
export const INCIDENT_URL_PARAM_KEYS = INCIDENT_PARAM_KEYS;

export interface ObservabilityTabsOptions {
  /** 查询工作负载页签的提示，例如「44 条查询」「未采集」。 */
  queriesHint?: string;
  /** 持久历史页签的提示，例如「168 点 · 小时」「未积累」。 */
  historyHint?: string;
  /** 事故与 SLO 页签的提示，例如「3 起未解决」「无未解决」。 */
  incidentsHint?: string;
  /** 运行时追加的额外页签（步骤 19 使用），必须排在内置页签之后。 */
  extraTabs?: readonly TabItem[];
}

/**
 * 构造当前可展示的页签。四个内置页签始终存在：每个页签自身负责区分
 * 「未接入 / 未采集 / 空集合 / 采集失败」，隐藏它会让对应的数据缺口不可见。
 */
export function buildObservabilityTabs(options: ObservabilityTabsOptions = {}): readonly TabItem[] {
  const extra = options.extraTabs ?? [];
  const known = new Set(OBSERVABILITY_TABS.map((tab) => tab.id));
  const appended = extra.filter((tab) => tab.id.trim() && !known.has(tab.id));
  const hintOf: Record<string, string | undefined> = {
    [QUERY_WORKLOAD_OBSERVABILITY_TAB]: options.queriesHint,
    [HISTORY_OBSERVABILITY_TAB]: options.historyHint,
    [INCIDENTS_OBSERVABILITY_TAB]: options.incidentsHint,
  };
  return [...OBSERVABILITY_TABS, ...appended].map((tab) => {
    const hint = hintOf[tab.id]?.trim();
    return hint ? { ...tab, hint } : tab;
  });
}

/** 深链接或刷新后的页签解析：未知 id 回到首个页签，不抛错。 */
export function resolveObservabilityTab(id?: string | null, tabs: readonly TabItem[] = OBSERVABILITY_TABS): string {
  const requested = id?.trim();
  if (requested && tabs.some((tab) => tab.id === requested)) return requested;
  return tabs[0]?.id ?? DEFAULT_OBSERVABILITY_TAB;
}

/** 判断页签 id 是否已经实现（不判断当前是否有查询数据）。 */
export function isObservabilityTabId(id?: string | null, tabs: readonly TabItem[] = OBSERVABILITY_TABS): boolean {
  const requested = id?.trim();
  return Boolean(requested) && tabs.some((tab) => tab.id === requested);
}

/** 查询工作负载页签的提示文案；不推断健康度，只描述已采集的查询条数。 */
export function describeQueriesTabHint(summary?: { total?: number | null; available?: boolean } | null): string | undefined {
  if (!summary || summary.available === false) return undefined;
  const total = typeof summary.total === 'number' && Number.isFinite(summary.total) ? summary.total : null;
  if (total === null) return undefined;
  if (total <= 0) return '未采集';
  return `${total} 条查询`;
}

/**
 * 持久历史页签的提示文案：只描述当前窗口已积累的数据点数量，
 * 不推断趋势，也不把“未积累”说成 0 个点。
 */
export function describeHistoryTabHint(summary?: { points?: number | null; granularity?: string | null; available?: boolean } | null): string | undefined {
  if (!summary || summary.available === false) return undefined;
  const points = typeof summary.points === 'number' && Number.isFinite(summary.points) ? summary.points : null;
  if (points === null) return undefined;
  if (points <= 0) return '未积累';
  const granularity = summary.granularity?.trim();
  return granularity ? `${points} 点 · ${granularity}` : `${points} 点`;
}

/** 从 URL 查询串读取显式页签参数（qtab）。 */
export function getObservabilityTabFromSearch(search: string): string | undefined {
  const value = new URLSearchParams(search).get(OBSERVABILITY_TAB_PARAM)?.trim();
  return value || undefined;
}

/**
 * 刷新/深链接恢复规则：
 *  1. 显式 qtab 合法时以它为准；
 *  2. URL 里带了持久历史参数（hmetric / hgran / hwindow / hrun …）时回到「持久历史」；
 *  3. URL 里已经带了查询工作负载的筛选（queries）或选中查询（query）时回到「查询工作负载」；
 *  4. URL 里带了事故参数（incident / istatus / iseverity）时回到「事故与 SLO」；
 *  5. 其余情况回到默认「实时观测」。
 */
export function resolveObservabilityTabFromSearch(search: string, tabs: readonly TabItem[] = OBSERVABILITY_TABS): string {
  const explicit = getObservabilityTabFromSearch(search);
  if (explicit && tabs.some((tab) => tab.id === explicit)) return explicit;
  const params = new URLSearchParams(search);
  if (HISTORY_PARAM_KEYS.some((key) => params.has(key))) {
    const historyTab = tabs.find((tab) => tab.id === HISTORY_OBSERVABILITY_TAB);
    if (historyTab) return historyTab.id;
  }
  if (params.has('queries') || params.has('query')) {
    const queryTab = tabs.find((tab) => tab.id === QUERY_WORKLOAD_OBSERVABILITY_TAB);
    if (queryTab) return queryTab.id;
  }
  if (INCIDENT_PARAM_KEYS.some((key) => params.has(key))) {
    const incidentTab = tabs.find((tab) => tab.id === INCIDENTS_OBSERVABILITY_TAB);
    if (incidentTab) return incidentTab.id;
  }
  return tabs[0]?.id ?? DEFAULT_OBSERVABILITY_TAB;
}

/** 把页签写回 URL；切回默认页签时移除参数，保持 URL 简洁。 */
export function withObservabilityTabInUrl(tab: string, currentUrl: string): string {
  const url = new URL(currentUrl);
  if (tab && tab !== DEFAULT_OBSERVABILITY_TAB) url.searchParams.set(OBSERVABILITY_TAB_PARAM, tab);
  else url.searchParams.delete(OBSERVABILITY_TAB_PARAM);
  return url.toString();
}
