import type { TabItem } from './components/Tabs';

/**
 * 数据链路页签注册表（步骤 07 / 08 / 16 / 17）。
 *
 * - `topology` 拓扑视图：保留原有五视图 PipelineExplorer（详细拓扑 / 聚合拓扑 /
 *   局部血缘 / 链路清单 / 健康矩阵），组件本身原样嵌入，不改动其行为；
 * - `runs` 运行历史：运行摘要、运行列表、Attempt 时间线、任务 DAG（图形 + 等价表格）、
 *   回填面板与只登记不执行的重跑/回填申请；
 * - `streaming` 流处理正确性（步骤 08）：分区 lag、CDC 位点、watermark / late data、
 *   checkpoint 历史与 state 增长、savepoint 与恢复演练、backpressure 与 subtask 倾斜、
 *   exactly-once 覆盖矩阵、DLQ 与毒消息，以及只登记不执行的重放影响与申请；
 * - `declarative` 声明式刷新（步骤 16）：动态表、物化视图与 Streaming Table 的定义、
 *   依赖、刷新模式与原因、Target Lag / 实际新鲜度、刷新历史、一致性快照、冻结回填、
 *   成本聚合，以及只登记不执行的手动刷新 / 暂停 / 恢复申请；
 * - `deployments` 部署版本（步骤 17）：定义版本、Git Commit、Artifact 摘要、三状态
 *   （计划 / 已应用 / 已验证）、配置与 SQL 差异、部署前后性能窗口的相关性观察、
 *   回滚证据与配置漂移，以及只登记不执行的回滚申请。
 *
 * 路线图 7 建议的「数据契约」属于后续步骤，在对应能力落地前不建立空页签（路线图 12.6），
 * 后续步骤只需在 PIPELINE_TABS 追加。
 */
export const PIPELINE_TABS: readonly TabItem[] = [
  { id: 'topology', label: '拓扑视图' },
  { id: 'runs', label: '运行历史' },
  { id: 'streaming', label: '流处理正确性' },
  { id: 'declarative', label: '声明式刷新' },
  { id: 'deployments', label: '部署版本' },
];

export const DEFAULT_PIPELINE_TAB = 'topology';
export const TOPOLOGY_PIPELINE_TAB = 'topology';
export const RUNS_PIPELINE_TAB = 'runs';
export const STREAMING_PIPELINE_TAB = 'streaming';
export const DECLARATIVE_PIPELINE_TAB = 'declarative';
export const DEPLOYMENTS_PIPELINE_TAB = 'deployments';

export interface PipelineTabsOptions {
  /** 运行历史页签的提示，例如「12 次运行」「1 运行中」「未采集」；空值时不显示提示。 */
  runsHint?: string;
  /** 运行时追加的额外页签（步骤 08/17 使用），必须排在内置页签之后。 */
  extraTabs?: readonly TabItem[];
}

/**
 * 构造当前可展示的页签。拓扑视图始终存在；运行历史页签同样始终存在，
 * 因为该页签本身就负责展示「未接入 / 未采集 / 空集合」的区分，
 * 隐藏它会让运行缺口不可见。
 */
export function buildPipelineTabs(options: PipelineTabsOptions = {}): readonly TabItem[] {
  const extra = options.extraTabs ?? [];
  const known = new Set(PIPELINE_TABS.map((tab) => tab.id));
  const appended = extra.filter((tab) => tab.id.trim() && !known.has(tab.id));
  return [...PIPELINE_TABS, ...appended].map((tab) => {
    if (tab.id !== RUNS_PIPELINE_TAB) return tab;
    const hint = options.runsHint?.trim();
    return hint ? { ...tab, hint } : tab;
  });
}

/**
 * 深链接行为（步骤 23 起）：URL 可以同时记录 `?pipeline=` 与 `?ptab=`，
 * 用于从治理总览直接下钻到「运行历史 / 部署版本」等页签。
 * 未知 ptab 回落到拓扑视图；不修改内置页签顺序。
 */
export function resolvePipelineTab(id?: string | null, tabs: readonly TabItem[] = PIPELINE_TABS): string {
  const requested = id?.trim();
  if (requested && tabs.some((tab) => tab.id === requested)) return requested;
  return tabs[0]?.id ?? DEFAULT_PIPELINE_TAB;
}

/** 数据链路页签的 URL 参数名；与 `?page=pipelines` 组合使用。 */
export const PIPELINE_TAB_PARAM = 'ptab';

/** 从 URL 查询串读取页签参数（ptab）。 */
export function getPipelineTabFromSearch(search: string): string | undefined {
  const value = new URLSearchParams(search).get(PIPELINE_TAB_PARAM)?.trim();
  return value || undefined;
}

/** 把页签写回 URL；拓扑视图为默认页签，不写入参数。 */
export function withPipelineTabInUrl(tab: string, currentUrl: string): string {
  const url = new URL(currentUrl);
  if (tab && tab !== DEFAULT_PIPELINE_TAB) url.searchParams.set(PIPELINE_TAB_PARAM, tab);
  else url.searchParams.delete(PIPELINE_TAB_PARAM);
  return `${url.pathname}${url.search}${url.hash}`;
}

/** 判断页签 id 是否已经实现（不判断当前链路是否有运行数据）。 */
export function isPipelineTabId(id?: string | null, tabs: readonly TabItem[] = PIPELINE_TABS): boolean {
  const requested = id?.trim();
  return Boolean(requested) && tabs.some((tab) => tab.id === requested);
}

/** 运行历史页签的提示文案；不做成功率之类的推断，只描述已采集的运行条数。 */
export function describeRunsTabHint(summary?: { totalRuns?: number | null; runningCount?: number | null; available?: boolean } | null): string | undefined {
  if (!summary || summary.available === false) return undefined;
  const total = typeof summary.totalRuns === 'number' && Number.isFinite(summary.totalRuns) ? summary.totalRuns : null;
  const running = typeof summary.runningCount === 'number' && Number.isFinite(summary.runningCount) ? summary.runningCount : null;
  if (total === null) return undefined;
  if (total <= 0) return '未采集';
  if (running && running > 0) return `${total} 次运行 · ${running} 运行中`;
  return `${total} 次运行`;
}
