import type {
  QueryCostEstimate,
  QueryFingerprintStats,
  QueryIO,
  QueryLeaderboardList,
  QueryLeaderboardWindow,
  QueryOperatorProfile,
  QueryOperatorTree,
  QueryRun,
  QueryRunDetail,
  QueryRunSummary,
  QuerySort,
  QuerySourceApp,
  QueryStage,
  QueryStatus,
} from './types';
import { formatRunBytes, formatRunDuration, formatRunRows, formatRunTimestamp } from './pipelineRuns.ts';

/* ---------------------------------------------------------------------------
 * 查询工作负载页签的纯函数与文案（步骤 09 / 路线图 5.2.2）。
 * 原则：
 *  - 筛选参数与服务端 URL 严格一一对应（limit / status / user / role / warehouse /
 *    database / from / to / sort / window），非法值给出可读原因而不是崩溃；
 *  - 比率、样本数与对比窗口必须能解释“结论从哪来”：0 与 1 是真实值，
 *    缺失才是“未采集”，样本不足时绝不给确定性排名或变化率；
 *  - 成本一律标注“估算 · 非账单 · 可能有延迟”，不能当作实时账单；
 *  - 图表一律提供等价数据表：算子树既提供树形结构，也提供拍平表格。
 * ------------------------------------------------------------------------- */

export const QUERY_LIMIT_MIN = 1;
export const QUERY_LIMIT_MAX = 100;
export const DEFAULT_QUERY_LIMIT = 20;
export const DEFAULT_QUERY_SORT: QuerySort = 'recent';
export const DEFAULT_QUERY_WINDOW: QueryLeaderboardWindow = '24h';
export const QUERY_LEADERBOARD_MINIMUM_SAMPLE = 3;
export const QUERY_FINGERPRINT_DEGRADE_THRESHOLD = 0.3;

export const QUERY_STATUSES: readonly QueryStatus[] = ['queued', 'compiling', 'running', 'succeeded', 'failed', 'cancelled', 'timed-out'];
export const QUERY_SORTS: readonly QuerySort[] = ['recent', 'duration-desc', 'scanned-desc'];
export const QUERY_SOURCE_APPS: readonly QuerySourceApp[] = ['bi', 'sql-editor', 'api', 'federation'];
export const QUERY_WINDOWS: readonly QueryLeaderboardWindow[] = ['1h', '24h', '7d'];

export function isQueryStatus(value: string): value is QueryStatus {
  return (QUERY_STATUSES as readonly string[]).includes(value);
}

export function isQuerySort(value: string): value is QuerySort {
  return (QUERY_SORTS as readonly string[]).includes(value);
}

export function isQueryLeaderboardWindow(value: string): value is QueryLeaderboardWindow {
  return (QUERY_WINDOWS as readonly string[]).includes(value);
}

export function isQuerySourceApp(value: string): value is QuerySourceApp {
  return (QUERY_SOURCE_APPS as readonly string[]).includes(value);
}

/* ---------------------------------------------------------------------------
 * 筛选状态与 URL 编解码
 * ------------------------------------------------------------------------- */

/**
 * 查询工作负载的筛选状态。字段名与服务端查询参数一一对应：
 * user / role / warehouse / database / status / from / to / sort / limit / window。
 * `window` 只作用于排行榜接口，其余字段作用于查询列表接口。
 */
export interface QueryWorkloadFilters {
  user: string;
  role: string;
  warehouse: string;
  database: string;
  statuses: QueryStatus[];
  /** RFC3339 时间；空字符串表示不限。 */
  from: string;
  to: string;
  sort: QuerySort;
  limit: number;
  window: QueryLeaderboardWindow;
}

/** 每次调用都返回新的对象与数组，避免筛选状态被共享修改。 */
export function defaultQueryWorkloadFilters(): QueryWorkloadFilters {
  return {
    user: '',
    role: '',
    warehouse: '',
    database: '',
    statuses: [],
    from: '',
    to: '',
    sort: DEFAULT_QUERY_SORT,
    limit: DEFAULT_QUERY_LIMIT,
    window: DEFAULT_QUERY_WINDOW,
  };
}

/** 判断筛选是否处于默认状态（用于决定是否把 queries 参数写进 URL）。 */
export function isDefaultQueryWorkloadFilters(filters?: Partial<QueryWorkloadFilters> | null): boolean {
  if (!filters) return true;
  return encodeQueryWorkloadFilters(filters) === '';
}

/**
 * 把筛选编码成 URL 查询串（不含 `?`）。空值与默认值不写入，保持 URL 简洁；
 * 输出顺序固定，便于测试与人工核对。
 */
export function encodeQueryWorkloadFilters(filters?: Partial<QueryWorkloadFilters> | null): string {
  if (!filters) return '';
  const params = new URLSearchParams();
  if (filters.user?.trim()) params.set('user', filters.user.trim());
  if (filters.role?.trim()) params.set('role', filters.role.trim());
  if (filters.warehouse?.trim()) params.set('warehouse', filters.warehouse.trim());
  if (filters.database?.trim()) params.set('database', filters.database.trim());
  const statuses = Array.isArray(filters.statuses) ? dedupeStatuses(filters.statuses) : [];
  if (statuses.length) params.set('status', statuses.join(','));
  if (filters.from?.trim()) params.set('from', filters.from.trim());
  if (filters.to?.trim()) params.set('to', filters.to.trim());
  if (filters.sort && filters.sort !== DEFAULT_QUERY_SORT) params.set('sort', filters.sort);
  if (typeof filters.limit === 'number' && Number.isFinite(filters.limit) && filters.limit !== DEFAULT_QUERY_LIMIT) {
    params.set('limit', String(filters.limit));
  }
  if (filters.window && filters.window !== DEFAULT_QUERY_WINDOW) params.set('window', filters.window);
  return params.toString();
}

function dedupeStatuses(statuses: readonly QueryStatus[]): QueryStatus[] {
  const seen = new Set<QueryStatus>();
  const out: QueryStatus[] = [];
  for (const status of statuses) {
    if (!isQueryStatus(status) || seen.has(status)) continue;
    seen.add(status);
    out.push(status);
  }
  return out;
}

export interface QueryWorkloadDecodeResult {
  filters: QueryWorkloadFilters;
  /** 可读的非法参数原因；组件必须展示而不是静默丢弃。 */
  issues: string[];
}

function normalizeRfc3339(value: string): string | null {
  const trimmed = value.trim();
  if (!trimmed) return null;
  if (!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(:\d{2}(\.\d+)?)?(Z|[+-]\d{2}:\d{2})$/.test(trimmed)) return null;
  const parsed = Date.parse(trimmed);
  if (Number.isNaN(parsed)) return null;
  return new Date(parsed).toISOString();
}

const QUERY_FILTER_PARAM_KEYS = new Set(['user', 'role', 'warehouse', 'database', 'status', 'from', 'to', 'sort', 'limit', 'window']);

/**
 * 解析 URL 中的 `queries` 查询串。非法值不会导致崩溃：
 *  - 未知枚举、越界 limit、非法时间 → 回退默认值并记录 issue；
 *  - `to` 不晚于 `from` → 丢弃两个时间并记录 issue；
 *  - 未知参数名 → 记录 issue（例如旧链接或拼写错误）。
 */
export function decodeQueryWorkloadFilters(raw?: string | null): QueryWorkloadDecodeResult {
  const filters = defaultQueryWorkloadFilters();
  const issues: string[] = [];
  if (!raw?.trim()) return { filters, issues };
  const params = new URLSearchParams(raw);
  for (const key of params.keys()) {
    if (!QUERY_FILTER_PARAM_KEYS.has(key)) {
      issues.push(`未知筛选参数 “${key}” 已忽略`);
    }
  }
  const user = params.get('user')?.trim();
  if (user) filters.user = user;
  const role = params.get('role')?.trim();
  if (role) filters.role = role;
  const warehouse = params.get('warehouse')?.trim();
  if (warehouse) filters.warehouse = warehouse;
  const database = params.get('database')?.trim();
  if (database) filters.database = database;

  const rawStatuses = params.getAll('status').join(',');
  if (rawStatuses.trim() && rawStatuses.trim() !== 'all') {
    for (const part of rawStatuses.split(',')) {
      const value = part.trim();
      if (!value) continue;
      if (!isQueryStatus(value)) {
        issues.push(`status 必须是 ${QUERY_STATUSES.join('、')} 之一，收到 “${value}” 已忽略`);
        continue;
      }
      if (!filters.statuses.includes(value)) filters.statuses.push(value);
    }
  }

  const sort = params.get('sort')?.trim();
  if (sort) {
    if (isQuerySort(sort)) filters.sort = sort;
    else issues.push(`sort 必须是 ${QUERY_SORTS.join('、')} 之一，收到 “${sort}” 已回退为 ${DEFAULT_QUERY_SORT}`);
  }

  const limit = params.get('limit')?.trim();
  if (limit) {
    const parsed = Number(limit);
    if (!Number.isInteger(parsed) || parsed < QUERY_LIMIT_MIN || parsed > QUERY_LIMIT_MAX) {
      issues.push(`limit 必须是 ${QUERY_LIMIT_MIN} 到 ${QUERY_LIMIT_MAX} 之间的整数，收到 “${limit}” 已回退为 ${DEFAULT_QUERY_LIMIT}`);
    } else {
      filters.limit = parsed;
    }
  }

  const window = params.get('window')?.trim();
  if (window) {
    if (isQueryLeaderboardWindow(window)) filters.window = window;
    else issues.push(`window 必须是 ${QUERY_WINDOWS.join('、')} 之一，收到 “${window}” 已回退为 ${DEFAULT_QUERY_WINDOW}`);
  }

  const rawFrom = params.get('from')?.trim() ?? '';
  const rawTo = params.get('to')?.trim() ?? '';
  const from = rawFrom ? normalizeRfc3339(rawFrom) : null;
  const to = rawTo ? normalizeRfc3339(rawTo) : null;
  if (rawFrom && !from) issues.push(`from 必须是 RFC3339 时间，收到 “${rawFrom}” 已忽略`);
  if (rawTo && !to) issues.push(`to 必须是 RFC3339 时间，收到 “${rawTo}” 已忽略`);
  if (from && to) {
    if (Date.parse(to) <= Date.parse(from)) {
      issues.push('to 必须晚于 from：已忽略该时间范围');
    } else {
      filters.from = from;
      filters.to = to;
    }
  } else {
    filters.from = from ?? '';
    filters.to = to ?? '';
  }
  return { filters, issues };
}

/** 从完整 URL 或查询串读取筛选状态；非法项通过 issues 暴露。 */
export function getQueryWorkloadFromSearch(search: string): QueryWorkloadDecodeResult {
  const raw = new URLSearchParams(search).get('queries');
  return decodeQueryWorkloadFilters(raw);
}

/** 读取选中的查询 ID（?query=...），用于刷新后恢复详情。 */
export function getSelectedQueryFromSearch(search: string): string | undefined {
  const value = new URLSearchParams(search).get('query')?.trim();
  return value || undefined;
}

/**
 * 把筛选与选中查询写回当前 URL，保留 page / pipeline / asset 等其它参数。
 * queries 为空时移除该参数；query 为空时移除选中项。
 */
export function withQueryWorkloadInUrl(currentUrl: string, filters: QueryWorkloadFilters, selectedQueryId?: string | null): string {
  const url = new URL(currentUrl);
  const encoded = encodeQueryWorkloadFilters(filters);
  if (encoded) url.searchParams.set('queries', encoded);
  else url.searchParams.delete('queries');
  const selected = selectedQueryId?.trim();
  if (selected) url.searchParams.set('query', selected);
  else url.searchParams.delete('query');
  return url.toString();
}

/**
 * 查询列表接口 URL。参数名必须与服务端 ParseQueriesQuery 完全一致；
 * limit 始终显式写出，避免前后端默认值漂移。
 */
export function buildQueriesApiUrl(filters: QueryWorkloadFilters): string {
  const params = new URLSearchParams();
  params.set('limit', String(filters.limit));
  if (filters.statuses.length) params.set('status', filters.statuses.join(','));
  for (const key of ['user', 'role', 'warehouse', 'database'] as const) {
    const value = filters[key].trim();
    if (value) params.set(key, value);
  }
  if (filters.from) params.set('from', filters.from);
  if (filters.to) params.set('to', filters.to);
  if (filters.sort !== DEFAULT_QUERY_SORT) params.set('sort', filters.sort);
  return `/api/v1/queries?${params.toString()}`;
}

export function buildQueryLeaderboardApiUrl(window: QueryLeaderboardWindow): string {
  return `/api/v1/queries/leaderboard?window=${encodeURIComponent(window)}`;
}

export const QUERY_FILTERS_API_URL = '/api/v1/queries/filters';

export function buildQueryDetailApiUrl(queryId: string): string {
  return `/api/v1/queries/${encodeURIComponent(queryId)}`;
}

/** 筛选状态的一行摘要，用于列表证据说明与空集合提示。 */
export function describeQueryWorkloadFilters(filters: QueryWorkloadFilters): string {
  const parts: string[] = [];
  if (filters.user) parts.push(`用户 ${filters.user}`);
  if (filters.role) parts.push(`角色 ${filters.role}`);
  if (filters.warehouse) parts.push(`Warehouse ${filters.warehouse}`);
  if (filters.database) parts.push(`数据库 ${filters.database}`);
  if (filters.statuses.length) parts.push(`状态 ${filters.statuses.map((status) => describeQueryStatus(status).label).join('、')}`);
  if (filters.from || filters.to) parts.push(`时间 ${filters.from ? formatRunTimestamp(filters.from) : '不限'} → ${filters.to ? formatRunTimestamp(filters.to) : '不限'}`);
  if (!parts.length) return '未设置筛选';
  return parts.join(' · ');
}

/* ---------------------------------------------------------------------------
 * 枚举文案
 * ------------------------------------------------------------------------- */

export type QueryTone = 'positive' | 'danger' | 'warning' | 'info' | 'pending' | 'neutral';

export interface QueryStatusDescription {
  status: QueryStatus | null;
  label: string;
  tone: QueryTone;
  hint: string;
}

const QUERY_STATUS_DESCRIPTIONS: Record<QueryStatus, QueryStatusDescription> = {
  queued: { status: 'queued', label: '排队中', tone: 'pending', hint: '已进入队列，等待 Warehouse 资源' },
  compiling: { status: 'compiling', label: '编译中', tone: 'pending', hint: '正在解析 SQL 与生成执行计划，尚未开始扫描' },
  running: { status: 'running', label: '执行中', tone: 'info', hint: '正在执行，耗时与扫描量为已采集的部分值' },
  succeeded: { status: 'succeeded', label: '成功', tone: 'positive', hint: '查询已成功结束' },
  failed: { status: 'failed', label: '失败', tone: 'danger', hint: '查询失败，需要查看错误与重试记录' },
  cancelled: { status: 'cancelled', label: '已取消', tone: 'neutral', hint: '查询被用户或会话取消，结果不完整' },
  'timed-out': { status: 'timed-out', label: '超时', tone: 'danger', hint: '查询超过 statement timeout 被终止' },
};

const UNKNOWN_QUERY_STATUS: QueryStatusDescription = {
  status: null,
  label: '未知状态',
  tone: 'neutral',
  hint: '后端返回了前端未识别的查询状态，按未知处理',
};

export function describeQueryStatus(status?: QueryStatus | string | null): QueryStatusDescription {
  if (!status || !isQueryStatus(status)) return UNKNOWN_QUERY_STATUS;
  return QUERY_STATUS_DESCRIPTIONS[status];
}

export interface QuerySourceAppDescription {
  app: QuerySourceApp | null;
  label: string;
  hint: string;
}

const QUERY_SOURCE_APP_DESCRIPTIONS: Record<QuerySourceApp, QuerySourceAppDescription> = {
  bi: { app: 'bi', label: 'BI 工具', hint: 'Tableau / Superset / Power BI 等看板工具发起的查询' },
  'sql-editor': { app: 'sql-editor', label: 'SQL 编辑器', hint: '用户在 SQL 编辑器中手动执行' },
  api: { app: 'api', label: 'API', hint: 'SDK、调度器、Agent 工具等程序化调用' },
  federation: { app: 'federation', label: '联邦查询', hint: 'FDW / 外部目录查询；单次阶段透视仍需看连接与联邦页的 X-Ray' },
};

const UNKNOWN_QUERY_SOURCE_APP: QuerySourceAppDescription = {
  app: null,
  label: '未知来源',
  hint: '后端返回了前端未识别的来源应用',
};

export function describeQuerySourceApp(app?: QuerySourceApp | string | null): QuerySourceAppDescription {
  if (!app || !isQuerySourceApp(app)) return UNKNOWN_QUERY_SOURCE_APP;
  return QUERY_SOURCE_APP_DESCRIPTIONS[app];
}

export function describeQueryWindow(window?: QueryLeaderboardWindow | string | null): string {
  switch (window) {
    case '1h': return '最近 1 小时';
    case '24h': return '最近 24 小时';
    case '7d': return '最近 7 天';
    default: return '窗口未声明';
  }
}

export function describeQuerySort(sort?: QuerySort | string | null): string {
  switch (sort) {
    case 'duration-desc': return '总耗时降序';
    case 'scanned-desc': return '扫描字节降序';
    case 'recent': return '开始时间倒序';
    default: return '排序未声明';
  }
}

const QUERY_ERROR_CATEGORY_LABELS: Record<string, string> = {
  compile: '编译错误',
  execution: '执行错误',
  resource: '资源不足',
  timeout: '超时',
  cancelled: '已取消',
  remote: '远端错误',
  schema: 'Schema 不兼容',
  permission: '权限不足',
};

export function describeQueryErrorCategory(category?: string | null): string {
  const key = category?.trim();
  if (!key) return '未分类';
  return QUERY_ERROR_CATEGORY_LABELS[key] ?? '未识别分类';
}

/* ---------------------------------------------------------------------------
 * 数值、比率与时间格式化
 * ------------------------------------------------------------------------- */

function isFiniteNumber(value?: number | null): value is number {
  return typeof value === 'number' && Number.isFinite(value);
}

/** 比率格式化：null / 非数字是「未采集」，0 与 1 是真实值（0.0% / 100.0%）。 */
export function formatQueryRate(rate?: number | null): string {
  if (!isFiniteNumber(rate)) return '未采集';
  const clamped = Math.min(1, Math.max(0, rate));
  return `${(clamped * 100).toFixed(1)}%`;
}

export function formatQueryBytes(bytes?: number | null): string {
  return formatRunBytes(bytes);
}

export function formatQueryRows(rows?: number | null): string {
  return formatRunRows(rows);
}

/** 时间区间描述；非法时间必须显式说明。 */
export function describeQueryTimeRange(from?: string | null, to?: string | null): string {
  const start = from ? formatRunTimestamp(from) : '不限';
  const end = to ? formatRunTimestamp(to) : '不限';
  if ((from && start === '时间无法解析') || (to && end === '时间无法解析')) return '时间范围无法解析';
  return `${start} → ${end}`;
}

function padQueryTime(value: number): string {
  return value.toString().padStart(2, '0');
}

/**
 * RFC3339 → `datetime-local` 输入值（本地时区，精确到分钟）。
 * 无法解析时返回空字符串，让输入框保持空的“不限”状态而不是显示假时间。
 */
export function toDateTimeLocalValue(iso?: string | null): string {
  if (!iso?.trim()) return '';
  const parsed = Date.parse(iso);
  if (Number.isNaN(parsed)) return '';
  const date = new Date(parsed);
  return `${date.getFullYear()}-${padQueryTime(date.getMonth() + 1)}-${padQueryTime(date.getDate())}T${padQueryTime(date.getHours())}:${padQueryTime(date.getMinutes())}`;
}

/**
 * `datetime-local` 输入值 → RFC3339（ISO）。空值返回空字符串（不限），
 * 无法解析返回 null，由调用方给出可读错误而不是静默使用错误时间。
 */
export function fromDateTimeLocalValue(value?: string | null): string | null {
  const trimmed = value?.trim();
  if (!trimmed) return '';
  const parsed = Date.parse(trimmed);
  if (Number.isNaN(parsed)) return null;
  return new Date(parsed).toISOString();
}

/* ---------------------------------------------------------------------------
 * 耗时分解
 * ------------------------------------------------------------------------- */

export interface QueryDurationSegment {
  key: 'queue' | 'compile' | 'execution';
  label: string;
  ms: number;
  /** 占总耗时的比例；总耗时为 0 时是 0，不代表“没有排队”。 */
  share: number;
  text: string;
}

export interface QueryDurationBreakdown {
  totalMs: number;
  reportedMs: number;
  consistent: boolean;
  chartable: boolean;
  segments: QueryDurationSegment[];
  note: string;
}

export function describeDurationBreakdown(
  run?: Pick<QueryRun, 'queueMs' | 'compileMs' | 'executionMs' | 'durationMs' | 'status'> | null,
): QueryDurationBreakdown {
  if (!run) {
    return { totalMs: 0, reportedMs: 0, consistent: true, chartable: false, segments: [], note: '耗时未采集' };
  }
  const queue = isFiniteNumber(run.queueMs) && run.queueMs > 0 ? run.queueMs : 0;
  const compile = isFiniteNumber(run.compileMs) && run.compileMs > 0 ? run.compileMs : 0;
  const execution = isFiniteNumber(run.executionMs) && run.executionMs > 0 ? run.executionMs : 0;
  const totalMs = queue + compile + execution;
  const reportedMs = isFiniteNumber(run.durationMs) && run.durationMs > 0 ? run.durationMs : 0;
  const consistent = reportedMs === 0 || reportedMs === totalMs;
  const running = run.status === 'running' || run.status === 'compiling';
  const segments: QueryDurationSegment[] = [
    { key: 'queue', label: '排队', ms: queue, share: totalMs > 0 ? queue / totalMs : 0, text: formatRunDuration(queue) },
    { key: 'compile', label: '编译', ms: compile, share: totalMs > 0 ? compile / totalMs : 0, text: formatRunDuration(compile) },
    {
      key: 'execution',
      label: running ? '执行（已用时）' : '执行',
      ms: execution,
      share: totalMs > 0 ? execution / totalMs : 0,
      text: formatRunDuration(execution),
    },
  ];
  let note = '耗时分解 = 排队 + 编译 + 执行；控制面按阶段分别采集。';
  if (run.status === 'queued') note = '查询仍在排队：尚未开始编译与执行，耗时为 0。';
  else if (!consistent) note = '控制面返回的总耗时与阶段分解不一致，需要按明细复核。';
  return { totalMs, reportedMs, consistent, chartable: totalMs > 0, segments, note };
}

/* ---------------------------------------------------------------------------
 * IO 描述
 * ------------------------------------------------------------------------- */

export interface QueryIODescription {
  available: boolean;
  scannedText: string;
  rateText: string;
  cacheText: string;
  tables: Array<{ tableName: string; assetId?: string; partitionText: string; fileText: string; bytesText: string }>;
  note: string;
}

export function describeQueryIO(io?: QueryIO | null): QueryIODescription {
  if (!io) {
    return { available: false, scannedText: '未采集', rateText: '未采集', cacheText: '未采集', tables: [], note: '扫描明细未采集' };
  }
  const tables = (Array.isArray(io.scannedTables) ? io.scannedTables : []).map((table) => ({
    tableName: table.tableName || '未命名表',
    assetId: table.assetId,
    partitionText: `${table.scannedPartitions.toLocaleString('zh-CN')} / ${table.totalPartitions.toLocaleString('zh-CN')} 分区`,
    fileText: `${table.scannedFiles.toLocaleString('zh-CN')} / ${table.totalFiles.toLocaleString('zh-CN')} 文件`,
    bytesText: formatRunBytes(table.scannedBytes),
  }));
  const note = io.totalPartitions === 0
    ? '没有可扫描分区：分区/文件裁剪率不可解读，0 不代表“没有裁剪”。'
    : io.note?.trim() || '裁剪率 = (总数 - 扫描数) / 总数。';
  return {
    available: true,
    scannedText: `${formatQueryBytes(io.scannedBytes)} · 返回 ${formatQueryBytes(io.returnedBytes)}`,
    rateText: `分区裁剪率 ${formatQueryRate(io.partitionPruningRate)} · 文件裁剪率 ${formatQueryRate(io.filePruningRate)}`,
    cacheText: `缓存命中率 ${formatQueryRate(io.cacheHitRate)} · 物化视图命中率 ${formatQueryRate(io.materializedViewHitRate)}`,
    tables,
    note,
  };
}

/* ---------------------------------------------------------------------------
 * 成本估算
 * ------------------------------------------------------------------------- */

export interface QueryCostDescription {
  available: boolean;
  amountText: string;
  detailText: string;
  estimateText: string;
  delayText: string;
  tone: QueryTone;
  note: string;
}

export function describeQueryCost(cost?: QueryCostEstimate | null): QueryCostDescription {
  if (!cost) {
    return {
      available: false,
      amountText: '未采集',
      detailText: '缺少成本估算',
      estimateText: '估算 · 非账单 · 可能有延迟',
      delayText: '成本数据可能有延迟',
      tone: 'pending',
      note: '',
    };
  }
  const estimateText = '估算 · 非账单 · 可能有延迟';
  const amount = isFiniteNumber(cost.estimatedCost) ? cost.estimatedCost : 0;
  const amountText = cost.currency === 'CNY' ? `¥${amount.toFixed(2)}` : `${cost.currency || ''} ${amount.toFixed(2)}`.trim();
  const detailText = cost.available
    ? `${cost.basisLabel || '估算口径未声明'} · 单价 ${cost.unitPrice} ${cost.unit || ''} × 用量 ${cost.quantity} ${cost.quantityUnit || ''}`.trim()
    : cost.billingNote || '查询尚未结束，未生成成本估算';
  return {
    available: Boolean(cost.available),
    amountText,
    detailText,
    estimateText,
    delayText: cost.delayNote?.trim() || `成本数据最长可能有 ${cost.dataDelayHours || 72} 小时延迟`,
    tone: cost.available ? 'warning' : 'pending',
    note: cost.note?.trim() || '',
  };
}

/* ---------------------------------------------------------------------------
 * 排行榜
 * ------------------------------------------------------------------------- */

export interface QueryLeaderboardSummary {
  available: boolean;
  insufficientSample: boolean;
  windowText: string;
  sampleText: string;
  basisText: string;
  reasonText: string;
  shortLabel: string;
  tone: QueryTone;
}

export function describeQueryLeaderboard(list?: QueryLeaderboardList | null): QueryLeaderboardSummary {
  if (!list) {
    return {
      available: false,
      insufficientSample: false,
      windowText: '窗口未采集',
      sampleText: '样本数未采集',
      basisText: '排序依据未采集',
      reasonText: '榜单未采集',
      shortLabel: '未采集',
      tone: 'pending',
    };
  }
  const sample = isFiniteNumber(list.sampleSize) ? list.sampleSize : 0;
  const minimum = isFiniteNumber(list.minimumSample) ? list.minimumSample : QUERY_LEADERBOARD_MINIMUM_SAMPLE;
  const insufficient = Boolean(list.insufficientSample) || sample < minimum;
  return {
    available: !insufficient && list.items.length > 0,
    insufficientSample: insufficient,
    windowText: list.windowLabel?.trim() || describeQueryWindow(list.window),
    sampleText: `样本 ${sample} 条 · 阈值 ${minimum} 条`,
    basisText: list.sortBasis?.trim() || '排序依据未声明',
    reasonText: list.reason?.trim() || (insufficient ? '样本不足：不给确定性排名' : ''),
    shortLabel: insufficient ? '样本不足' : list.items.length ? `Top ${list.items.length}` : '暂无样本',
    tone: insufficient ? 'pending' : 'info',
  };
}

/* ---------------------------------------------------------------------------
 * 同指纹性能变化
 * ------------------------------------------------------------------------- */

export interface QueryFingerprintChangeDescription {
  available: boolean;
  text: string;
  detail: string;
  tone: QueryTone;
  /** 服务端给出的“明显变慢”判定；只有可用对比才可能是 true。 */
  degraded: boolean;
}

export function describeFingerprintChange(stats?: QueryFingerprintStats | null): QueryFingerprintChangeDescription {
  if (!stats) {
    return { available: false, text: '同指纹历史未采集', detail: '缺少指纹统计', tone: 'pending', degraded: false };
  }
  const comparison = stats.comparison;
  if (!comparison || !comparison.available) {
    return {
      available: false,
      text: '样本不足 · 不给变化率',
      detail: comparison?.note?.trim() || stats.note?.trim() || '前序等长窗口样本不足',
      tone: 'pending',
      degraded: false,
    };
  }
  const rate = isFiniteNumber(comparison.changeRate) ? comparison.changeRate : 0;
  const percent = (Math.abs(rate) * 100).toFixed(1);
  const windowText = `${comparison.currentWindowLabel || '最近窗口'}（${comparison.currentSampleCount} 次）对比 ${comparison.previousWindowLabel || '前序窗口'}（${comparison.previousSampleCount} 次）`;
  if (rate > 0.01) {
    return {
      available: true,
      text: `变慢 ${percent}%`,
      detail: `${windowText} · 平均耗时 ${comparison.previousAverageMs.toFixed(1)} ms → ${comparison.currentAverageMs.toFixed(1)} ms`,
      tone: stats.degraded ? 'danger' : 'warning',
      degraded: Boolean(stats.degraded),
    };
  }
  if (rate < -0.01) {
    return {
      available: true,
      text: `变快 ${percent}%`,
      detail: `${windowText} · 平均耗时 ${comparison.previousAverageMs.toFixed(1)} ms → ${comparison.currentAverageMs.toFixed(1)} ms`,
      tone: 'positive',
      degraded: false,
    };
  }
  return {
    available: true,
    text: '与前序窗口基本持平',
    detail: `${windowText} · 平均耗时 ${comparison.previousAverageMs.toFixed(1)} ms → ${comparison.currentAverageMs.toFixed(1)} ms`,
    tone: 'neutral',
    degraded: false,
  };
}

/* ---------------------------------------------------------------------------
 * 算子树：拍平、最耗时节点与等价表格
 * ------------------------------------------------------------------------- */

export interface FlatQueryOperator {
  nodeId: string;
  name: string;
  type: string;
  /** 根节点为第 1 层。 */
  depth: number;
  path: string[];
  parentId: string | null;
  durationMs: number;
  rows: number;
  outputBytes: number;
  slowest: boolean;
  hasChildren: boolean;
}

export function flattenQueryOperators(roots?: readonly QueryOperatorProfile[] | null): FlatQueryOperator[] {
  const out: FlatQueryOperator[] = [];
  const walk = (nodes: readonly QueryOperatorProfile[], depth: number, path: string[], parentId: string | null) => {
    for (const node of nodes) {
      const nodePath = [...path, node.name || node.nodeId];
      out.push({
        nodeId: node.nodeId,
        name: node.name || node.nodeId,
        type: node.type,
        depth,
        path: nodePath,
        parentId,
        durationMs: isFiniteNumber(node.durationMs) ? node.durationMs : 0,
        rows: isFiniteNumber(node.rows) ? node.rows : 0,
        outputBytes: isFiniteNumber(node.outputBytes) ? node.outputBytes : 0,
        slowest: Boolean(node.slowest),
        hasChildren: Array.isArray(node.children) && node.children.length > 0,
      });
      walk(Array.isArray(node.children) ? node.children : [], depth + 1, nodePath, node.nodeId);
    }
  };
  walk(Array.isArray(roots) ? roots : [], 1, [], null);
  return out;
}

/**
 * 最耗时节点定位：优先使用服务端给出的 slowestNodeId（已按自耗时与节点 ID 规则选出），
 * 服务端缺失时前端按同一规则重算，保证表格与图形标记一致。
 */
export function findSlowestQueryOperator(flat: readonly FlatQueryOperator[], slowestNodeId?: string | null): FlatQueryOperator | null {
  if (!flat.length) return null;
  const requested = slowestNodeId?.trim();
  if (requested) {
    const matched = flat.find((node) => node.nodeId === requested);
    if (matched) return matched;
  }
  let best = flat[0];
  for (const node of flat.slice(1)) {
    if (node.durationMs > best.durationMs) best = node;
    else if (node.durationMs === best.durationMs && node.nodeId < best.nodeId) best = node;
  }
  return best;
}

export interface QueryOperatorTreeDescription {
  available: boolean;
  degraded: boolean;
  nodeCount: number;
  maxDepth: number;
  slowestText: string;
  note: string;
  tone: QueryTone;
}

export function describeOperatorTree(tree?: QueryOperatorTree | null): QueryOperatorTreeDescription {
  if (!tree) {
    return { available: false, degraded: false, nodeCount: 0, maxDepth: 0, slowestText: '未采集', note: '缺少算子级 Query Profile', tone: 'pending' };
  }
  const flat = flattenQueryOperators(tree.roots);
  const degraded = Boolean(tree.degraded) || flat.length === 0;
  const slowest = findSlowestQueryOperator(flat, tree.slowestNodeId);
  return {
    available: !degraded && Boolean(slowest),
    degraded,
    nodeCount: flat.length,
    maxDepth: isFiniteNumber(tree.maxDepth) ? tree.maxDepth : 0,
    slowestText: slowest
      ? `${slowest.name}（${formatRunDuration(slowest.durationMs)} · 第 ${slowest.depth} 层 · 节点 ${slowest.nodeId}）`
      : '最耗时节点无法确定',
    note: tree.note?.trim() || '算子耗时按自耗时（不含子节点）记录。',
    tone: degraded ? 'pending' : 'info',
  };
}

/** 阶段表：按服务端标记展示最耗时阶段；空阶段返回空数组。 */
export function summarizeQueryStages(stages?: readonly QueryStage[] | null): { slowestStageId: string | null; totalMs: number; note: string } {
  const list = Array.isArray(stages) ? stages : [];
  if (!list.length) return { slowestStageId: null, totalMs: 0, note: '没有阶段明细' };
  let slowest = list[0];
  let totalMs = 0;
  for (const stage of list) {
    totalMs += isFiniteNumber(stage.durationMs) ? stage.durationMs : 0;
    if (stage.slowest) slowest = stage;
  }
  return {
    slowestStageId: slowest.slowest ? slowest.stageId : null,
    totalMs,
    note: '阶段耗时按墙钟记录，阶段之间可能并行，合计可能大于总执行耗时。',
  };
}

/* ---------------------------------------------------------------------------
 * 重试与错误
 * ------------------------------------------------------------------------- */

export function describeQueryRetries(detail?: Pick<QueryRunDetail, 'query' | 'retries' | 'errors'> | null): {
  retried: boolean;
  retryText: string;
  reasonText: string;
  errorText: string;
} {
  if (!detail) return { retried: false, retryText: '未采集', reasonText: '', errorText: '' };
  const retries = Array.isArray(detail.retries) ? detail.retries : [];
  const retried = retries.length > 1;
  const failedAttempt = retries.find((attempt) => attempt.status === 'failed' && attempt.attempt < (retries[retries.length - 1]?.attempt ?? 0));
  const errors = Array.isArray(detail.errors) ? detail.errors : [];
  return {
    retried,
    retryText: retried ? `${detail.query.retryCount} 次重试 · ${retries.length} 个 Attempt` : '没有重试',
    reasonText: failedAttempt?.reason?.trim() || (retried ? '重试原因未记录' : ''),
    errorText: errors.length
      ? errors.map((error) => `${error.code || '未记录错误码'}（${describeQueryErrorCategory(error.category)}）：${error.message || '无错误信息'}`).join('；')
      : '没有错误记录',
  };
}

/* ---------------------------------------------------------------------------
 * 列表行与排序
 * ------------------------------------------------------------------------- */

export interface QueryRowDescription {
  status: QueryStatusDescription;
  sourceApp: QuerySourceAppDescription;
  duration: string;
  startedAt: string;
  scannedBytes: string;
  rows: string;
  tables: string;
}

export function describeQueryRow(row?: Pick<QueryRunSummary, 'status' | 'sourceApp' | 'durationMs' | 'startedAt' | 'queuedAt' | 'scannedBytes' | 'returnedRows' | 'scannedTables'> | null): QueryRowDescription {
  if (!row) {
    return {
      status: describeQueryStatus(null),
      sourceApp: describeQuerySourceApp(null),
      duration: '未记录',
      startedAt: '未记录',
      scannedBytes: '未采集',
      rows: '未采集',
      tables: '未采集',
    };
  }
  const status = describeQueryStatus(row.status);
  const duration = row.status === 'queued'
    ? '排队中 · 尚未开始'
    : row.status === 'running' || row.status === 'compiling'
      ? `${formatRunDuration(row.durationMs)}（已用时）`
      : formatRunDuration(row.durationMs);
  const startedAt = row.startedAt
    ? formatRunTimestamp(row.startedAt)
    : row.queuedAt
      ? `${formatRunTimestamp(row.queuedAt)}（排队）`
      : '未记录';
  return {
    status,
    sourceApp: describeQuerySourceApp(row.sourceApp),
    duration,
    startedAt,
    scannedBytes: formatRunBytes(row.scannedBytes),
    rows: formatRunRows(row.returnedRows),
    tables: Array.isArray(row.scannedTables) && row.scannedTables.length ? row.scannedTables.join('、') : '未采集',
  };
}

export type QuerySortColumn = 'queryId' | 'status' | 'submittedBy' | 'sourceApp' | 'warehouse' | 'startedAt' | 'durationMs' | 'scannedBytes' | 'returnedRows';
export type QuerySortDirection = 'asc' | 'desc';

const DESCENDING_QUERY_COLUMNS: ReadonlySet<QuerySortColumn> = new Set(['durationMs', 'scannedBytes', 'returnedRows']);

export function defaultQuerySortDirection(column: QuerySortColumn): QuerySortDirection {
  return DESCENDING_QUERY_COLUMNS.has(column) ? 'desc' : 'asc';
}

function compareQueryStrings(left: string, right: string): number {
  if (left === right) return 0;
  return left < right ? -1 : 1;
}

function querySortValue(row: QueryRunSummary, column: QuerySortColumn): string | number | null {
  switch (column) {
    case 'status': {
      const index = QUERY_STATUSES.indexOf(row.status);
      return index < 0 ? QUERY_STATUSES.length : index;
    }
    case 'sourceApp': {
      const index = QUERY_SOURCE_APPS.indexOf(row.sourceApp);
      return index < 0 ? QUERY_SOURCE_APPS.length : index;
    }
    case 'startedAt': {
      const value = row.startedAt || row.queuedAt;
      if (!value) return null;
      const parsed = Date.parse(value);
      return Number.isNaN(parsed) ? null : parsed;
    }
    case 'durationMs': return isFiniteNumber(row.durationMs) ? row.durationMs : 0;
    case 'scannedBytes': return isFiniteNumber(row.scannedBytes) ? row.scannedBytes : 0;
    case 'returnedRows': return isFiniteNumber(row.returnedRows) ? row.returnedRows : 0;
    case 'submittedBy': return row.submittedBy || '';
    case 'warehouse': return row.warehouse || '';
    case 'queryId': return row.queryId || '';
    default: return null;
  }
}

/** 行比较：空值（例如没有开始时间）无论升降序都排在最后；并列时按 queryId 升序保证稳定。 */
export function compareQueryRows(left: QueryRunSummary, right: QueryRunSummary, column: QuerySortColumn, direction: QuerySortDirection): number {
  const leftValue = querySortValue(left, column);
  const rightValue = querySortValue(right, column);
  if (leftValue === null && rightValue === null) return compareQueryStrings(left.queryId, right.queryId);
  if (leftValue === null) return 1;
  if (rightValue === null) return -1;
  let result: number;
  if (typeof leftValue === 'number' && typeof rightValue === 'number') result = leftValue - rightValue;
  else result = compareQueryStrings(String(leftValue), String(rightValue));
  if (result !== 0) return direction === 'desc' ? -result : result;
  return compareQueryStrings(left.queryId, right.queryId);
}

export function sortQueryRows(rows: readonly QueryRunSummary[], column: QuerySortColumn, direction: QuerySortDirection = defaultQuerySortDirection(column)): QueryRunSummary[] {
  return [...rows].sort((left, right) => compareQueryRows(left, right, column, direction));
}

/** 打开详情时的默认查询：优先 URL 指定，其次列表首条。 */
export function resolveQuerySelection(rows: readonly QueryRunSummary[], selectedId?: string | null): string | undefined {
  const requested = selectedId?.trim();
  if (requested && rows.some((row) => row.queryId === requested)) return requested;
  return rows[0]?.queryId;
}
