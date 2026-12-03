import type {
  Backfill,
  BackfillStatus,
  DataState,
  PipelineRunDetail,
  PipelineRunHealth,
  PipelineRunSummary,
  RunRequest,
  RunRequestImpact,
  RunStatus,
  RunTrigger,
  TaskDAG,
  TaskDAGNode,
} from './types';
import { describeDataState } from './dataState.ts';
import type { DataStateTone } from './dataState';

/* ---------------------------------------------------------------------------
 * 运行历史页签的纯函数与文案。
 * 原则：
 *  - 未知枚举、缺失值和非法时间一律显式说明（未采集 / 时间无法解析），
 *    不回落到“成功”“刚刚”或 0%；
 *  - 成功率只由后端给出的样本与窗口渲染，没有样本时显示“未采集”；
 *  - DAG 辅助函数对空任务、缺依赖与依赖环都必须给出可展示的降级结果。
 * ------------------------------------------------------------------------- */

export type RunTone = 'positive' | 'danger' | 'warning' | 'info' | 'pending' | 'neutral';

export interface RunStatusDescription {
  status: RunStatus | null;
  label: string;
  tone: RunTone;
  hint: string;
}

const RUN_STATUS_DESCRIPTIONS: Record<RunStatus, RunStatusDescription> = {
  queued: { status: 'queued', label: '排队中', tone: 'pending', hint: '已进入队列，尚未开始执行' },
  running: { status: 'running', label: '运行中', tone: 'info', hint: '正在执行，结束时间与耗时尚未确定' },
  succeeded: { status: 'succeeded', label: '成功', tone: 'positive', hint: '运行已成功结束' },
  failed: { status: 'failed', label: '失败', tone: 'danger', hint: '运行失败，需要查看失败日志与重试原因' },
  cancelled: { status: 'cancelled', label: '已取消', tone: 'neutral', hint: '运行被人工或调度器取消，未执行的任务会标记为跳过' },
  skipped: { status: 'skipped', label: '已跳过', tone: 'warning', hint: '任务因上游失败或运行取消而没有执行' },
};

const UNKNOWN_RUN_STATUS: RunStatusDescription = {
  status: null,
  label: '未知状态',
  tone: 'neutral',
  hint: '后端返回了前端未识别的运行状态，按未知处理',
};

export function describeRunStatus(status?: RunStatus | string | null): RunStatusDescription {
  if (!status) return UNKNOWN_RUN_STATUS;
  return RUN_STATUS_DESCRIPTIONS[status as RunStatus] ?? UNKNOWN_RUN_STATUS;
}

export interface RunTriggerDescription {
  trigger: RunTrigger | null;
  label: string;
  short: string;
  hint: string;
}

const RUN_TRIGGER_DESCRIPTIONS: Record<RunTrigger, RunTriggerDescription> = {
  manual: { trigger: 'manual', label: '手动触发', short: 'MANUAL', hint: '由用户在控制面手动发起' },
  schedule: { trigger: 'schedule', label: '定时调度', short: 'SCHEDULE', hint: '由调度器按计划发起' },
  api: { trigger: 'api', label: 'API 调用', short: 'API', hint: '由外部系统通过 API 发起' },
  event: { trigger: 'event', label: '事件触发', short: 'EVENT', hint: '由上游事件或数据到达触发' },
};

const UNKNOWN_RUN_TRIGGER: RunTriggerDescription = {
  trigger: null,
  label: '未知触发',
  short: 'UNKNOWN',
  hint: '后端返回了前端未识别的触发方式',
};

export function describeRunTrigger(trigger?: RunTrigger | string | null): RunTriggerDescription {
  if (!trigger) return UNKNOWN_RUN_TRIGGER;
  return RUN_TRIGGER_DESCRIPTIONS[trigger as RunTrigger] ?? UNKNOWN_RUN_TRIGGER;
}

/* ---------------------------------------------------------------------------
 * 数值与时间格式化
 * ------------------------------------------------------------------------- */

function isFiniteNumber(value?: number | null): value is number {
  return typeof value === 'number' && Number.isFinite(value);
}

function pad(value: number): string {
  return value.toString().padStart(2, '0');
}

/** 时长：毫秒 → “52 秒”“1 分 12 秒”“2 小时 5 分”“3 天 4 小时”。缺失与负值显示未记录。 */
export function formatRunDuration(ms?: number | null): string {
  if (!isFiniteNumber(ms) || ms < 0) return '未记录';
  if (ms < 1000) return `${Math.round(ms)} 毫秒`;
  const seconds = ms / 1000;
  if (seconds < 60) return `${seconds < 10 ? seconds.toFixed(1) : Math.round(seconds)} 秒`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes} 分 ${Math.round(seconds % 60)} 秒`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours} 小时 ${minutes % 60} 分`;
  return `${Math.floor(hours / 24)} 天 ${hours % 24} 小时`;
}

/** 行数：0 是真实值，缺失才显示未采集。 */
export function formatRunRows(rows?: number | null): string {
  if (!isFiniteNumber(rows) || rows < 0) return '未采集';
  if (rows === 0) return '0 行';
  if (rows < 10_000) return `${rows.toLocaleString('zh-CN')} 行`;
  if (rows < 100_000_000) return `${(rows / 10_000).toFixed(2)} 万行`;
  return `${(rows / 100_000_000).toFixed(2)} 亿行`;
}

/** 字节：按 1024 进制格式化；缺失显示未采集。 */
export function formatRunBytes(bytes?: number | null): string {
  if (!isFiniteNumber(bytes) || bytes < 0) return '未采集';
  if (bytes === 0) return '0 B';
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB'];
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  return `${value >= 10 ? value.toFixed(1) : value.toFixed(2)} ${units[unit]}`;
}

/** 绝对时间：本地时区 YYYY-MM-DD HH:mm:ss；缺失与非法值必须显式说明。 */
export function formatRunTimestamp(iso?: string | null): string {
  if (!iso) return '未记录';
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return '时间无法解析';
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`;
}

function formatSpan(ms: number): string {
  const seconds = Math.round(ms / 1000);
  if (seconds < 60) return `${seconds} 秒`;
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return `${minutes} 分钟`;
  const hours = Math.round(minutes / 60);
  if (hours < 24) return `${hours} 小时`;
  return `${Math.round(hours / 24)} 天`;
}

/** 相对时间：仅用于“多久以前 / 还有多久”，无法解析时不猜测。 */
export function formatRunTimeRelative(iso?: string | null, now: Date = new Date()): string {
  if (!iso) return '未记录';
  const time = Date.parse(iso);
  if (Number.isNaN(time)) return '时间无法解析';
  const delta = now.getTime() - time;
  if (delta < -5000) return `还有 ${formatSpan(-delta)}`;
  if (delta <= 5000) return '刚刚';
  return `${formatSpan(delta)}前`;
}

export function describeLastSuccess(iso?: string | null, now: Date = new Date()): string {
  if (!iso) return '未采集';
  const formatted = formatRunTimestamp(iso);
  if (formatted === '时间无法解析') return formatted;
  return `${formatted}（${formatRunTimeRelative(iso, now)}）`;
}

/** 下次运行：暂停链路必须明确显示“无下次运行”，不能留空让人误判为未采集。 */
export function describeNextRun(iso?: string | null, scheduleState?: string | null, now: Date = new Date()): string {
  if (scheduleState === 'paused') return '已暂停 · 无下次运行';
  if (!iso) return '未采集';
  const time = Date.parse(iso);
  if (Number.isNaN(time)) return '时间无法解析';
  const formatted = formatRunTimestamp(iso);
  if (time - now.getTime() > 5000) return `${formatted}（还有 ${formatSpan(time - now.getTime())}）`;
  return `${formatted}（计划时间已过）`;
}

export interface FailureStreakDescription {
  text: string;
  tone: RunTone;
  detail: string;
}

export function describeFailureStreak(count?: number | null): FailureStreakDescription {
  if (!isFiniteNumber(count) || count < 0) {
    return { text: '连续失败未采集', tone: 'pending', detail: '没有运行摘要，无法判断连续失败次数' };
  }
  if (count === 0) return { text: '最近无连续失败', tone: 'positive', detail: '最新一次已判定的运行不是失败' };
  return {
    text: `连续失败 ${count} 次`,
    tone: count >= 3 ? 'danger' : 'warning',
    detail: '按新→旧统计失败运行，成功、取消与跳过会终止统计',
  };
}

export interface SuccessRateDescription {
  text: string;
  detail: string;
  tone: RunTone;
  available: boolean;
}

/** 成功率：没有样本或没有摘要时显示未采集，绝不显示伪造的 0% / 100%。 */
export function describeSuccessRate(health?: PipelineRunHealth | null): SuccessRateDescription {
  if (!health) {
    return { text: '成功率未采集', detail: '尚未获取运行健康摘要', tone: 'pending', available: false };
  }
  const window = health.successRateWindow?.trim() || '未声明统计窗口';
  const sample = isFiniteNumber(health.successRateSample) ? health.successRateSample : 0;
  if (!isFiniteNumber(health.successRate) || sample <= 0) {
    return { text: '成功率未采集', detail: `${window} · 没有可判定的运行样本`, tone: 'pending', available: false };
  }
  const rate = Math.min(1, Math.max(0, health.successRate));
  const percent = rate * 100;
  return {
    text: `${percent.toFixed(1)}%`,
    detail: `${window} · 样本 ${sample} 次`,
    tone: percent >= 99 ? 'positive' : percent >= 90 ? 'info' : percent >= 70 ? 'warning' : 'danger',
    available: true,
  };
}

export function describeRunsLast24h(health?: PipelineRunHealth | null): string {
  if (!health || !isFiniteNumber(health.runsLast24h) || health.runsLast24h < 0) return '未采集';
  return `${health.runsLast24h} 次`;
}

/* ---------------------------------------------------------------------------
 * 回填
 * ------------------------------------------------------------------------- */

export interface BackfillStatusDescription {
  status: BackfillStatus | null;
  label: string;
  tone: RunTone;
  hint: string;
}

const BACKFILL_STATUS_DESCRIPTIONS: Record<BackfillStatus, BackfillStatusDescription> = {
  pending: { status: 'pending', label: '待提交', tone: 'pending', hint: '回填尚未提交审批' },
  'awaiting-approval': { status: 'awaiting-approval', label: '待审批', tone: 'warning', hint: '回填等待人工审批，尚未执行' },
  running: { status: 'running', label: '执行中', tone: 'info', hint: '回填正在执行，进度以已覆盖分区为准' },
  completed: { status: 'completed', label: '已完成', tone: 'positive', hint: '回填已覆盖全部目标分区' },
  rejected: { status: 'rejected', label: '已拒绝', tone: 'danger', hint: '回填申请被拒绝，未执行任何写入' },
};

const UNKNOWN_BACKFILL_STATUS: BackfillStatusDescription = {
  status: null,
  label: '未知回填状态',
  tone: 'neutral',
  hint: '后端返回了前端未识别的回填状态',
};

export function describeBackfillStatus(status?: BackfillStatus | string | null): BackfillStatusDescription {
  if (!status) return UNKNOWN_BACKFILL_STATUS;
  return BACKFILL_STATUS_DESCRIPTIONS[status as BackfillStatus] ?? UNKNOWN_BACKFILL_STATUS;
}

export interface BackfillProgressDescription {
  text: string;
  detail: string;
  percent: number | null;
  tone: RunTone;
}

export function describeBackfillProgress(backfill?: Backfill | null): BackfillProgressDescription {
  if (!backfill) {
    return { text: '无回填记录', detail: '该运行没有关联回填', percent: null, tone: 'neutral' };
  }
  const status = describeBackfillStatus(backfill.status);
  const covered = isFiniteNumber(backfill.progress?.coveredPartitionCount) ? backfill.progress.coveredPartitionCount : 0;
  const total = isFiniteNumber(backfill.progress?.totalPartitionCount) ? backfill.progress.totalPartitionCount : 0;
  if (total <= 0) {
    return { text: '分区总数未采集', detail: status.hint, percent: null, tone: 'pending' };
  }
  const raw = isFiniteNumber(backfill.progress?.percent) ? backfill.progress.percent : (covered / total) * 100;
  const percent = Math.min(100, Math.max(0, raw));
  return {
    text: `${covered} / ${total} 分区（${percent.toFixed(1)}%）`,
    detail: `${status.label} · ${formatRunRows(backfill.progress?.coveredRows)} / ${formatRunRows(backfill.progress?.estimatedTotalRows)}`,
    percent,
    tone: status.tone,
  };
}

export function describeBackfillWindow(backfill?: Backfill | null): string {
  if (!backfill) return '未记录';
  const start = formatRunTimestamp(backfill.windowStart);
  const end = formatRunTimestamp(backfill.windowEnd);
  if (start === '未记录' || end === '未记录') return '窗口未记录';
  return `${start} → ${end}`;
}

/** 重复写入防护说明：幂等键、覆盖 / 追加语义、去重列缺一不可。 */
export function describeBackfillGuard(backfill?: Backfill | null): string {
  const guard = backfill?.guard;
  if (!guard || !guard.idempotencyKey?.trim()) return '未记录重复写入防护';
  const mode = guard.writeModeLabel?.trim() || (guard.writeMode === 'append' ? '追加写入' : '覆盖写入');
  const blocked = guard.duplicateWritesBlocked ? '重复写入已阻止' : '重复写入未防护';
  const dedupe = guard.dedupeColumns?.length ? `去重列 ${guard.dedupeColumns.join('、')}` : '未声明去重列';
  return `${mode} · 幂等键 ${guard.idempotencyKey} · ${blocked} · ${dedupe}`;
}

/* ---------------------------------------------------------------------------
 * 列表筛选与选中
 * ------------------------------------------------------------------------- */

export function filterRuns<T extends { status: RunStatus }>(runs: readonly T[], status: 'all' | RunStatus): T[] {
  if (!Array.isArray(runs) || runs.length === 0) return [];
  if (status === 'all') return [...runs];
  return runs.filter((run) => run.status === status);
}

export function resolveRunSelection<T extends { runId: string }>(runs: readonly T[], selectedId?: string | null): string | undefined {
  const requested = selectedId?.trim();
  if (requested && runs.some((run) => run.runId === requested)) return requested;
  return runs[0]?.runId;
}

export interface RunCollectionSummary {
  showList: boolean;
  label: string;
  hint: string;
  tone: DataStateTone;
}

/** 区分未接入、未采集、权限受限、采集失败与空集合；只有 collected 且有行时才渲染列表。 */
export function summarizeRunCollection(state?: DataState | string | null, count = 0): RunCollectionSummary {
  const safeCount = isFiniteNumber(count) && count > 0 ? count : 0;
  const effective: DataState | string = state === 'collected' && safeCount === 0 ? 'empty' : state ?? 'not-collected';
  const described = describeDataState(effective);
  return {
    showList: state === 'collected' && safeCount > 0,
    label: described.label,
    hint: effective === 'empty' ? '已采集，但当前筛选范围内没有运行记录' : described.hint,
    tone: described.tone,
  };
}

/* ---------------------------------------------------------------------------
 * 任务 DAG：分层、关键路径与 SVG 布局
 * ------------------------------------------------------------------------- */

export interface DagLevel {
  /** -1 表示依赖环导致层级未知。 */
  level: number;
  tasks: TaskDAGNode[];
}

export function buildDagLevels(nodes?: readonly TaskDAGNode[] | null): DagLevel[] {
  if (!Array.isArray(nodes) || nodes.length === 0) return [];
  const groups = new Map<number, TaskDAGNode[]>();
  for (const node of nodes) {
    const level = isFiniteNumber(node.level) && node.level >= 0 ? node.level : -1;
    groups.set(level, [...(groups.get(level) ?? []), node]);
  }
  return [...groups.entries()]
    .sort(([left], [right]) => (left < 0 ? Number.MAX_SAFE_INTEGER : left) - (right < 0 ? Number.MAX_SAFE_INTEGER : right))
    .map(([level, tasks]) => ({ level, tasks: [...tasks].sort((left, right) => left.taskId.localeCompare(right.taskId)) }));
}

export interface CriticalPathDescription {
  text: string;
  available: boolean;
}

export function describeCriticalPath(dag?: TaskDAG | null): CriticalPathDescription {
  if (!dag) return { text: '关键路径未采集', available: false };
  if (dag.state === 'cycle-detected') return { text: '关键路径不可用：任务依赖成环', available: false };
  if (!Array.isArray(dag.nodes) || dag.nodes.length === 0 || !dag.criticalPath?.length) {
    return { text: '关键路径不可用：没有任务实例', available: false };
  }
  const names = dag.criticalPath.map((taskId) => dag.nodes.find((node) => node.taskId === taskId)?.name?.trim() || taskId);
  return {
    text: `关键路径：${names.join(' → ')}（${formatRunDuration(dag.criticalPathDurationMs)}）`,
    available: true,
  };
}

export interface DagSummary {
  state: TaskDAG['state'] | 'not-collected';
  label: string;
  tone: RunTone;
  note: string;
  degraded: boolean;
  canRenderGraph: boolean;
  criticalPathText: string;
}

export function summarizeDag(dag?: TaskDAG | null): DagSummary {
  const critical = describeCriticalPath(dag);
  if (!dag) {
    return { state: 'not-collected', label: 'DAG 未采集', tone: 'pending', note: '尚未获取任务依赖图', degraded: false, canRenderGraph: false, criticalPathText: critical.text };
  }
  if (dag.state === 'empty' || !Array.isArray(dag.nodes) || dag.nodes.length === 0) {
    return { state: 'empty', label: '没有任务实例', tone: 'neutral', note: dag.reason?.trim() || '该运行没有任务实例，无法构建依赖 DAG', degraded: false, canRenderGraph: false, criticalPathText: critical.text };
  }
  if (dag.state === 'cycle-detected') {
    return {
      state: 'cycle-detected',
      label: '依赖成环 · 已降级',
      tone: 'danger',
      note: dag.reason?.trim() || '任务依赖成环，关键路径不可计算；仅可核对依赖与层级',
      degraded: true,
      canRenderGraph: true,
      criticalPathText: critical.text,
    };
  }
  const levels = buildDagLevels(dag.nodes);
  const parallel = Array.isArray(dag.parallelBranches) ? dag.parallelBranches.length : 0;
  return {
    state: 'complete',
    label: dag.degraded ? '完整 · 存在缺依赖' : '完整',
    tone: dag.degraded ? 'warning' : 'positive',
    note: dag.degraded && dag.reason?.trim()
      ? dag.reason.trim()
      : `共 ${dag.nodes.length} 个任务、${levels.length} 层层级、${parallel} 个并行分支`,
    degraded: Boolean(dag.degraded),
    canRenderGraph: true,
    criticalPathText: critical.text,
  };
}

/** 给 role="img" 的图形提供可读摘要；表格仍然是完整信息的等价通道。 */
export function dagAriaSummary(dag?: TaskDAG | null, runId?: string): string {
  const summary = summarizeDag(dag);
  const prefix = runId ? `运行 ${runId} 的任务依赖图` : '任务依赖图';
  if (!dag || !summary.canRenderGraph) return `${prefix}：${summary.label}。${summary.note}`;
  const levels = buildDagLevels(dag.nodes);
  const parallel = Array.isArray(dag.parallelBranches) ? dag.parallelBranches.length : 0;
  const critical = describeCriticalPath(dag);
  const degraded = summary.degraded ? `已降级：${summary.note}` : '';
  return `${prefix}：${dag.nodes.length} 个任务，${levels.length} 层，${parallel} 个并行分支。${critical.text}。${degraded}`.trim();
}

export interface DagLayoutNode {
  taskId: string;
  name: string;
  level: number;
  row: number;
  column: number;
  x: number;
  y: number;
  width: number;
  height: number;
  durationMs: number;
  status: RunStatus;
  critical: boolean;
}

export interface DagLayoutEdge {
  from: string;
  to: string;
  x1: number;
  y1: number;
  x2: number;
  y2: number;
  critical: boolean;
}

export interface DagLayout {
  width: number;
  height: number;
  nodes: DagLayoutNode[];
  edges: DagLayoutEdge[];
  degraded: boolean;
}

export interface DagLayoutOptions {
  nodeWidth?: number;
  nodeHeight?: number;
  horizontalGap?: number;
  verticalGap?: number;
  padding?: number;
}

const DEFAULT_DAG_LAYOUT: Required<DagLayoutOptions> = {
  nodeWidth: 176,
  nodeHeight: 52,
  horizontalGap: 56,
  verticalGap: 14,
  padding: 12,
};

/**
 * 把 DAG 转成确定性的 SVG 坐标。
 * 层级未知（依赖环）的节点统一放到第 0 列并纵向堆叠，布局仍然可读；
 * 但调用方必须依赖 summarizeDag 的降级说明与等价表格，而不是图形本身。
 */
export function layoutDag(dag?: TaskDAG | null, options: DagLayoutOptions = {}): DagLayout {
  const config = { ...DEFAULT_DAG_LAYOUT, ...options };
  const empty: DagLayout = { width: 0, height: 0, nodes: [], edges: [], degraded: Boolean(dag?.degraded) };
  if (!dag || !Array.isArray(dag.nodes) || dag.nodes.length === 0) return empty;
  const levels = buildDagLevels(dag.nodes);
  const nodes: DagLayoutNode[] = [];
  let maxColumn = 0;
  let maxRow = 0;
  for (const group of levels) {
    const column = group.level < 0 ? 0 : group.level;
    maxColumn = Math.max(maxColumn, column);
    group.tasks.forEach((task, row) => {
      maxRow = Math.max(maxRow, row);
      nodes.push({
        taskId: task.taskId,
        name: task.name?.trim() || task.taskId,
        level: task.level,
        row,
        column,
        x: config.padding + column * (config.nodeWidth + config.horizontalGap),
        y: config.padding + row * (config.nodeHeight + config.verticalGap),
        width: config.nodeWidth,
        height: config.nodeHeight,
        durationMs: task.durationMs,
        status: task.status,
        critical: Boolean(task.critical),
      });
    });
  }
  const byId = new Map(nodes.map((node) => [node.taskId, node]));
  const critical = new Set(dag.criticalPath ?? []);
  const edges: DagLayoutEdge[] = [];
  for (const edge of dag.edges ?? []) {
    const from = byId.get(edge.from);
    const to = byId.get(edge.to);
    if (!from || !to) continue;
    edges.push({
      from: edge.from,
      to: edge.to,
      x1: from.x + from.width,
      y1: from.y + from.height / 2,
      x2: to.x,
      y2: to.y + to.height / 2,
      critical: critical.has(edge.from) && critical.has(edge.to),
    });
  }
  return {
    width: config.padding * 2 + maxColumn * (config.nodeWidth + config.horizontalGap) + config.nodeWidth,
    height: config.padding * 2 + maxRow * (config.nodeHeight + config.verticalGap) + config.nodeHeight,
    nodes,
    edges,
    degraded: Boolean(dag.degraded) || dag.state === 'cycle-detected',
  };
}

/* ---------------------------------------------------------------------------
 * 运行申请：输入校验、影响范围与结果文案
 * ------------------------------------------------------------------------- */

function toDateTimeInputValue(date: Date): string {
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

/** 回填面板的默认窗口：本地时间最近 24 小时。 */
export function defaultBackfillWindow(now: Date = new Date()): { start: string; end: string } {
  const end = new Date(now.getTime());
  const start = new Date(now.getTime() - 24 * 60 * 60 * 1000);
  return { start: toDateTimeInputValue(start), end: toDateTimeInputValue(end) };
}

/** datetime-local 输入转 RFC3339（UTC）；无法解析时返回 null，由调用方提示错误。 */
export function toRfc3339FromLocalInput(value?: string | null): string | null {
  const trimmed = value?.trim();
  if (!trimmed) return null;
  const date = new Date(trimmed);
  if (Number.isNaN(date.getTime())) return null;
  return date.toISOString();
}

export const MAX_BACKFILL_WINDOW_MS = 31 * 24 * 60 * 60 * 1000;

/**
 * 预估回填窗口会覆盖多少个分区，仅用于提交前的范围提示。
 * 口径与控制面一致：跨度不超过 48 小时按小时分区，否则按天分区，最多 200 个；
 * 最终清单以 POST 返回的 RunRequest.impact 为准。
 */
export function estimatePartitionCount(startInput?: string | null, endInput?: string | null): number | null {
  const start = toRfc3339FromLocalInput(startInput);
  const end = toRfc3339FromLocalInput(endInput);
  if (!start || !end) return null;
  const startTime = Date.parse(start);
  const endTime = Date.parse(end);
  if (!(endTime > startTime)) return null;
  const step = endTime - startTime <= 48 * 60 * 60 * 1000 ? 60 * 60 * 1000 : 24 * 60 * 60 * 1000;
  const alignedStart = Math.floor(startTime / step) * step;
  const alignedEnd = Math.floor(endTime / step) * step;
  const count = Math.max(0, Math.round((alignedEnd - alignedStart) / step));
  return Math.min(200, count === 0 ? 1 : count);
}

/** 回填窗口校验；返回 null 表示合法，否则返回可直接展示的中文原因。 */
export function validateBackfillWindow(startInput?: string | null, endInput?: string | null, now: Date = new Date()): string | null {
  const start = toRfc3339FromLocalInput(startInput);
  const end = toRfc3339FromLocalInput(endInput);
  if (!startInput?.trim() || !endInput?.trim()) return '请填写回填窗口的开始与结束时间';
  if (!start || !end) return '时间格式无法解析，请重新选择';
  const startTime = Date.parse(start);
  const endTime = Date.parse(end);
  if (endTime <= startTime) return '结束时间必须晚于开始时间';
  if (endTime - startTime > MAX_BACKFILL_WINDOW_MS) return '回填窗口不能超过 31 天';
  if (startTime > now.getTime() + 60_000) return '开始时间不能晚于当前时间';
  return null;
}

export interface ImpactSummary {
  partitionText: string;
  partitionHint: string;
  outputSnapshotText: string;
  outputSnapshotHint: string;
  downstreamText: string;
  downstreamHint: string;
  estimateText: string;
  evaluated: boolean;
}

export function summarizeRunRequestImpact(impact?: RunRequestImpact | null): ImpactSummary {
  if (!impact) {
    return {
      partitionText: '受影响分区未采集',
      partitionHint: '尚未获取影响范围',
      outputSnapshotText: '未记录',
      outputSnapshotHint: '',
      downstreamText: '下游影响未评估',
      downstreamHint: '',
      estimateText: '预计影响行数未采集',
      evaluated: false,
    };
  }
  const partitions = Array.isArray(impact.affectedPartitions) ? impact.affectedPartitions : [];
  const count = isFiniteNumber(impact.affectedPartitionCount) ? impact.affectedPartitionCount : partitions.length;
  const preview = partitions.slice(0, 3).join('、');
  return {
    partitionText: count > 0 ? `${count} 个分区${preview ? `：${preview}${count > 3 ? ' 等' : ''}` : ''}` : '未记录受影响分区',
    partitionHint: impact.impactNote?.trim() || '',
    outputSnapshotText: impact.outputSnapshot?.trim() || '未记录',
    outputSnapshotHint: impact.outputSnapshotNote?.trim() || '',
    downstreamText: impact.impactEvaluated ? `${impact.downstreamAssetCount} 个下游资产` : '下游影响未评估',
    downstreamHint: impact.impactEvaluated
      ? [impact.impactNote, impact.maskedDownstreamCount > 0 ? `另有 ${impact.maskedDownstreamCount} 个权限受限下游未展开` : ''].filter(Boolean).join(' · ')
      : impact.impactNote?.trim() || '输出资产不在演示血缘图内，0 不代表没有下游',
    estimateText: `${formatRunRows(impact.estimatedAffectedRows)} · ${impact.estimateNote?.trim() || '估算口径未声明'}`,
    evaluated: Boolean(impact.impactEvaluated),
  };
}

/** 用已选中运行的详情构造提交前的影响预览；没有详情时明确说明未采集。 */
export function buildImpactPreview(detail?: PipelineRunDetail | null): ImpactSummary {
  if (!detail) return summarizeRunRequestImpact(null);
  const impact = detail.downstreamImpact;
  const partitions = detail.run.partitions ?? [];
  return summarizeRunRequestImpact({
    affectedPartitions: partitions,
    affectedPartitionCount: partitions.length,
    outputSnapshot: detail.run.outputSnapshot,
    outputSnapshotNote: '重跑或回填成功后会生成新的输出快照；这里展示的是当前已知快照。',
    downstreamAssetCount: impact.downstreamAssetCount,
    downstreamAssets: impact.downstreamAssets,
    maskedDownstreamCount: impact.maskedDownstreamCount,
    estimatedAffectedRows: detail.run.outputRows,
    estimateNote: '按所选运行的输出行数估算。',
    impactEvaluated: impact.evaluated,
    impactNote: impact.note,
    evidence: impact.evidence,
  });
}

export interface RunRequestSummaryView {
  title: string;
  detail: string;
  stateText: string;
  executed: boolean;
  tone: RunTone;
}

export function describeRunRequest(request?: RunRequest | null): RunRequestSummaryView {
  if (!request) {
    return { title: '尚未提交申请', detail: '确认对话框提交后，这里会显示登记结果', stateText: '', executed: false, tone: 'neutral' };
  }
  if (request.executed) {
    return {
      title: '申请被标记为已执行',
      detail: '本步骤不应出现已执行申请，请核对控制面实现',
      stateText: 'executed=true',
      executed: true,
      tone: 'danger',
    };
  }
  return {
    title: '申请已登记 · 待审批',
    detail: request.note?.trim() || '当前未连接调度器：仅登记待审批申请，未执行任何动作。',
    stateText: `state=${request.state} · executed=false · 需要审批`,
    executed: false,
    tone: 'warning',
  };
}

/** 运行列表行的主键文案：列表与详情共用，避免出现两套 ID 展示。 */
export function describeRunRow(run: Pick<PipelineRunSummary, 'runId' | 'trigger' | 'status' | 'durationMs' | 'outputRows' | 'attemptCount' | 'failureSummary' | 'startedAt'>): {
  status: RunStatusDescription;
  trigger: RunTriggerDescription;
  duration: string;
  rows: string;
  attempts: string;
  failure: string;
  startedAt: string;
} {
  return {
    status: describeRunStatus(run.status),
    trigger: describeRunTrigger(run.trigger),
    duration: run.status === 'running' ? `${formatRunDuration(run.durationMs)}（已用时）` : formatRunDuration(run.durationMs),
    rows: formatRunRows(run.outputRows),
    attempts: isFiniteNumber(run.attemptCount) && run.attemptCount > 0 ? `${run.attemptCount} 次` : '未记录',
    failure: run.failureSummary?.trim() || (run.status === 'failed' ? '失败摘要未采集' : '—'),
    startedAt: formatRunTimestamp(run.startedAt),
  };
}
