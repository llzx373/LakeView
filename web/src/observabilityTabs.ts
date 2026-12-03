import type { TabItem } from './components/Tabs';

/**
 * 运维观测页签注册表（步骤 09）。
 *
 * - `realtime` 实时观测：保留原有 GeneratorControl、全链路性能矩阵、SLO、实时日志流等内容，
 *   组件与文案原样嵌入，不改动其行为；
 * - `queries` 查询工作负载（步骤 09 / 路线图 5.2.2）：筛选栏、慢查询 / 失败查询 / 高扫描查询
 *   排行榜、查询列表与查询详情（耗时分解、IO 与资源、阶段、算子级 Query Profile、
 *   同指纹性能变化、成本估算、错误与重试）。
 *
 * 路线图第 7 节还要求「持久历史、事故管理、审计与访问历史、恢复演练」，
 * 它们分别属于步骤 10、13、18、19。这些能力落地前不建立空页签（路线图 12.6）；
 * 后续步骤只需在 extraTabs 追加，页签顺序与键盘路径保持稳定。
 */
export const OBSERVABILITY_TABS: readonly TabItem[] = [
  { id: 'realtime', label: '实时观测' },
  { id: 'queries', label: '查询工作负载' },
];

export const DEFAULT_OBSERVABILITY_TAB = 'realtime';
export const REALTIME_OBSERVABILITY_TAB = 'realtime';
export const QUERY_WORKLOAD_OBSERVABILITY_TAB = 'queries';

/** 运维观测页签的 URL 参数名；与 `?page=observability` 组合使用。 */
export const OBSERVABILITY_TAB_PARAM = 'qtab';

export interface ObservabilityTabsOptions {
  /** 查询工作负载页签的提示，例如「44 条查询」「未采集」。 */
  queriesHint?: string;
  /** 运行时追加的额外页签（步骤 10/13/18/19 使用），必须排在内置页签之后。 */
  extraTabs?: readonly TabItem[];
}

/**
 * 构造当前可展示的页签。两个内置页签始终存在：查询工作负载页签本身负责区分
 * 「未接入 / 未采集 / 空集合 / 采集失败」，隐藏它会让查询缺口不可见。
 */
export function buildObservabilityTabs(options: ObservabilityTabsOptions = {}): readonly TabItem[] {
  const extra = options.extraTabs ?? [];
  const known = new Set(OBSERVABILITY_TABS.map((tab) => tab.id));
  const appended = extra.filter((tab) => tab.id.trim() && !known.has(tab.id));
  return [...OBSERVABILITY_TABS, ...appended].map((tab) => {
    if (tab.id !== QUERY_WORKLOAD_OBSERVABILITY_TAB) return tab;
    const hint = options.queriesHint?.trim();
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

/** 从 URL 查询串读取显式页签参数（qtab）。 */
export function getObservabilityTabFromSearch(search: string): string | undefined {
  const value = new URLSearchParams(search).get(OBSERVABILITY_TAB_PARAM)?.trim();
  return value || undefined;
}

/**
 * 刷新/深链接恢复规则：
 *  1. 显式 qtab 合法时以它为准；
 *  2. URL 里已经带了查询工作负载的筛选（queries）或选中查询（query）时回到「查询工作负载」；
 *  3. 其余情况回到默认「实时观测」。
 */
export function resolveObservabilityTabFromSearch(search: string, tabs: readonly TabItem[] = OBSERVABILITY_TABS): string {
  const explicit = getObservabilityTabFromSearch(search);
  if (explicit && tabs.some((tab) => tab.id === explicit)) return explicit;
  const params = new URLSearchParams(search);
  if (params.has('queries') || params.has('query')) {
    const queryTab = tabs.find((tab) => tab.id === QUERY_WORKLOAD_OBSERVABILITY_TAB);
    if (queryTab) return queryTab.id;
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
