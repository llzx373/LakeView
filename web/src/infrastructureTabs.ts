import type { TabItem } from './components/Tabs';

/**
 * 计算与存储页签注册表（步骤 14 建立外壳）。
 *
 * - `clusters` 集群视图：现有容器卡片、资源清单与容量三分，原样保留；
 * - `costs` 成本与预算（路线图 5.2.3）：成本类别分解、维度归集、预算、单位经济性
 *   与规则异常。成本不是实时遥测，页签提示固定标注「非实时」。
 *
 * 步骤 15（Warehouse 容量与工作负载）只需通过 `extraTabs` 追加，页签顺序与键盘路径保持稳定；
 * 步骤 22 / 23 也不应在这里新增空页签（路线图 12.6）。
 */
export const INFRASTRUCTURE_TABS: readonly TabItem[] = [
  { id: 'clusters', label: '集群视图' },
  { id: 'costs', label: '成本与预算' },
];

export const DEFAULT_INFRASTRUCTURE_TAB = 'clusters';
export const CLUSTERS_INFRASTRUCTURE_TAB = 'clusters';
export const COSTS_INFRASTRUCTURE_TAB = 'costs';

/** 计算与存储页签的 URL 参数名；与 `?page=infrastructure` 组合使用。 */
export const INFRASTRUCTURE_TAB_PARAM = 'itab';

export interface InfrastructureTabsOptions {
  /** 成本与预算页签的提示，例如「非实时」「72 小时延迟」。 */
  costsHint?: string;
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
    const hint = tab.id === COSTS_INFRASTRUCTURE_TAB ? options.costsHint?.trim() : undefined;
    return hint ? { ...tab, hint } : tab;
  });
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
