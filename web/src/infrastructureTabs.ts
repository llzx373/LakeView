import type { TabItem } from './components/Tabs';

/**
 * 计算与存储页签注册表（步骤 14 建立外壳，步骤 15 增量注册 Warehouse 页签）。
 *
 * - `clusters` 集群视图：现有容器卡片、资源清单与容量三分，原样保留；
 * - `costs` 成本与预算（路线图 5.2.3）：成本类别分解、维度归集、预算、单位经济性
 *   与规则异常。成本不是实时遥测，页签提示固定标注「非实时」。
 * - `warehouse` Warehouse 与容量（路线图 5.2.4）：Warehouse 列表、Auto-scale、Slot、
 *   资源联合分析、对象存储、容量三分、工作负载组、容量建议与叠加时间线。
 *
 * 页签顺序与键盘路径保持稳定：内置页签始终在前，`extraTabs` 只追加、不覆盖、
 * 不改变内置顺序；步骤 22 / 23 也不应在这里新增空页签（路线图 12.6）。
 */
export const INFRASTRUCTURE_TABS: readonly TabItem[] = [
  { id: 'clusters', label: '集群视图' },
  { id: 'costs', label: '成本与预算' },
];

export const DEFAULT_INFRASTRUCTURE_TAB = 'clusters';
export const CLUSTERS_INFRASTRUCTURE_TAB = 'clusters';
export const COSTS_INFRASTRUCTURE_TAB = 'costs';
export const WAREHOUSE_INFRASTRUCTURE_TAB = 'warehouse';

/** 步骤 15 的 Warehouse 与容量页签；通过 `extraTabs` 追加为第三个页签。 */
export const WAREHOUSE_INFRASTRUCTURE_TAB_ITEM: TabItem = {
  id: WAREHOUSE_INFRASTRUCTURE_TAB,
  label: 'Warehouse 与容量',
};

/** 计算与存储页签的 URL 参数名；与 `?page=infrastructure` 组合使用。 */
export const INFRASTRUCTURE_TAB_PARAM = 'itab';

export interface InfrastructureTabsOptions {
  /** 成本与预算页签的提示，例如「非实时」「72 小时延迟」。 */
  costsHint?: string;
  /** Warehouse 与容量页签的提示，例如「演示数据」「非实时」。 */
  warehouseHint?: string;
  /** 运行时追加的额外页签（步骤 15 使用），必须排在内置页签之后。 */
  extraTabs?: readonly TabItem[];
}

/**
 * 构造当前可展示的页签。两个内置页签始终存在：隐藏「成本与预算」会让
 * 未采集 / 非实时的成本缺口不可见。
 */
export function buildInfrastructureTabs(options: InfrastructureTabsOptions = {}): readonly TabItem[] {
  const extra = options.extraTabs ?? [];
  const known = new Set(INFRASTRUCTURE_TABS.map((tab) => tab.id));
  const appended = extra.filter((tab) => tab.id.trim() && !known.has(tab.id));
  return [...INFRASTRUCTURE_TABS, ...appended].map((tab) => {
    const hint = tab.id === COSTS_INFRASTRUCTURE_TAB
      ? options.costsHint?.trim()
      : tab.id === WAREHOUSE_INFRASTRUCTURE_TAB
        ? options.warehouseHint?.trim()
        : undefined;
    return hint ? { ...tab, hint } : tab;
  });
}

/** 步骤 15 起计算与存储的完整页签：集群视图 → 成本与预算 → Warehouse 与容量。 */
export function buildWarehouseCapacityTabs(options: Omit<InfrastructureTabsOptions, 'extraTabs'> & { extraTabs?: readonly TabItem[] } = {}): readonly TabItem[] {
  const extraTabs = [WAREHOUSE_INFRASTRUCTURE_TAB_ITEM, ...(options.extraTabs ?? [])];
  return buildInfrastructureTabs({ ...options, extraTabs });
}

/** 深链接或刷新后的页签解析：未知 id 回到集群视图，不抛错。 */
export function resolveInfrastructureTab(id?: string | null, tabs: readonly TabItem[] = INFRASTRUCTURE_TABS): string {
  const requested = id?.trim();
  if (requested && tabs.some((tab) => tab.id === requested)) return requested;
  return tabs[0]?.id ?? DEFAULT_INFRASTRUCTURE_TAB;
}

/** 判断页签 id 是否已经实现（不判断当前是否有成本数据）。 */
export function isInfrastructureTabId(id?: string | null, tabs: readonly TabItem[] = INFRASTRUCTURE_TABS): boolean {
  const requested = id?.trim();
  return Boolean(requested) && tabs.some((tab) => tab.id === requested);
}

/** 从 URL 查询串读取页签参数（itab），用于治理总览下钻到成本 / Warehouse 页签。 */
export function getInfrastructureTabFromSearch(search: string): string | undefined {
  const value = new URLSearchParams(search).get(INFRASTRUCTURE_TAB_PARAM)?.trim();
  return value || undefined;
}

/** 把页签写回 URL；集群视图为默认页签，不写入参数。 */
export function withInfrastructureTabInUrl(tab: string, currentUrl: string): string {
  const url = new URL(currentUrl);
  if (tab && tab !== DEFAULT_INFRASTRUCTURE_TAB) url.searchParams.set(INFRASTRUCTURE_TAB_PARAM, tab);
  else url.searchParams.delete(INFRASTRUCTURE_TAB_PARAM);
  return `${url.pathname}${url.search}${url.hash}`;
}

/**
 * 成本页签提示：只描述数据是否可用与最大延迟，不推断金额或健康度。
 * 延迟未知时仍标注「非实时」，不能把成本页伪装成实时遥测。
 */
export function describeCostsTabHint(summary?: { available?: boolean; dataDelayHours?: number | null } | null): string | undefined {
  if (!summary) return '非实时';
  if (summary.available === false) return undefined;
  const delay = typeof summary.dataDelayHours === 'number' && Number.isFinite(summary.dataDelayHours) && summary.dataDelayHours > 0
    ? Math.round(summary.dataDelayHours)
    : null;
  return delay === null ? '非实时' : `非实时 · ${delay}h`;
}

/**
 * Warehouse 页签提示：演示数据必须显式标注「演示 · 非实时」，
 * 不能因为页签里有容量与延迟指标就暗示实时遥测。
 */
export function describeWarehouseTabHint(summary?: { available?: boolean; origin?: string } | null): string | undefined {
  if (!summary) return '演示 · 非实时';
  if (summary.available === false) return undefined;
  if (summary.origin && summary.origin !== 'demo') return '非实时';
  return '演示 · 非实时';
}
