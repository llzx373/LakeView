import type {
  GovernanceContributor,
  GovernanceDrilldown,
  GovernanceFilterOptions,
  GovernanceFilters,
  GovernanceGroup,
  GovernanceMetric,
  GovernanceMetricState,
  GovernanceWindow,
  PageKey,
} from './types';

/**
 * 治理总览纯函数（步骤 23）。
 *
 * 与 internal/control/governance.go 严格镜像：
 * - 指标状态与文案：未采集 / 空集合 / 样本不足 / 权限受限必须使用不同语气，且不只靠颜色表达；
 * - 分组排序固定，未知分组追加在后，不会隐藏分组；
 * - 筛选条件与 URL 编解码一一对应服务端 environment / domain / owner / window；
 * - 下钻 URL 使用各页真实参数名：qtab / itab / ptab / atab / asset / pipeline；
 * - 数值格式化在 value=null 时返回状态标签，绝不显示 0。
 */

// ---------------------------------------------------------------------------
// 指标状态
// ---------------------------------------------------------------------------

export type GovernanceStateTone = 'positive' | 'sample' | 'neutral' | 'pending' | 'warning' | 'error';

export interface GovernanceStateDescription {
  state: GovernanceMetricState;
  label: string;
  tone: GovernanceStateTone;
  hint: string;
}

const STATE_DESCRIPTIONS: Record<GovernanceMetricState, GovernanceStateDescription> = {
  collected: { state: 'collected', label: '已采集', tone: 'positive', hint: '' },
  'insufficient-samples': {
    state: 'insufficient-samples',
    label: '样本不足',
    tone: 'sample',
    hint: '已有部分数据，但样本不足以形成确定性结论；数值仅供参考',
  },
  empty: { state: 'empty', label: '空集合', tone: 'neutral', hint: '已成功采集，但当前筛选范围内没有匹配记录' },
  'not-collected': { state: 'not-collected', label: '未采集', tone: 'pending', hint: '该指标尚无采集结果，不能据此判断数量或健康度' },
  'not-connected': { state: 'not-connected', label: '未接入', tone: 'pending', hint: '数据源尚未接入，接入后才能判断是否存在数据' },
  'permission-denied': {
    state: 'permission-denied',
    label: '权限受限',
    tone: 'warning',
    hint: '当前身份无权读取该数据，需授权后复核，不能按空结果处理',
  },
  'collection-failed': { state: 'collection-failed', label: '采集失败', tone: 'error', hint: '采集过程出错，本次结果不可用，请稍后重试' },
};

const UNKNOWN_STATE = STATE_DESCRIPTIONS['not-collected'];

/** 未知状态按「未采集」处理：不猜测，也不显示成 0。 */
export function describeGovernanceMetricState(state?: GovernanceMetricState | string | null): GovernanceStateDescription {
  if (!state) return UNKNOWN_STATE;
  return STATE_DESCRIPTIONS[state as GovernanceMetricState] ?? UNKNOWN_STATE;
}

/** 用于 CSS 类名的语气；未知状态按 pending。 */
export function governanceStateTone(state?: GovernanceMetricState | string | null): GovernanceStateTone {
  return describeGovernanceMetricState(state).tone;
}

export function governanceStateIconsName(state?: GovernanceMetricState | string | null): string {
  const described = describeGovernanceMetricState(state);
  switch (described.tone) {
    case 'positive':
      return 'check';
    case 'sample':
      return 'sample';
    case 'warning':
      return 'warning';
    case 'error':
      return 'error';
    default:
      return 'pending';
  }
}

// ---------------------------------------------------------------------------
// 分组排序
// ---------------------------------------------------------------------------

/** 服务端固定的九个分组顺序；未知分组追加在末尾，不丢弃。 */
export const GOVERNANCE_GROUP_ORDER: readonly string[] = [
  'products',
  'quality',
  'access',
  'lineage',
  'operations',
  'storage',
  'costs',
  'delivery',
  'semantic-ai',
];

export function sortGovernanceGroups(groups?: readonly GovernanceGroup[] | null): GovernanceGroup[] {
  const known = new Map(GOVERNANCE_GROUP_ORDER.map((id, index) => [id, index]));
  return [...(groups ?? [])].sort((left, right) => {
    const leftIndex = known.get(left.id);
    const rightIndex = known.get(right.id);
    if (leftIndex !== undefined && rightIndex !== undefined) return leftIndex - rightIndex;
    if (leftIndex !== undefined) return -1;
    if (rightIndex !== undefined) return 1;
    return left.id.localeCompare(right.id);
  });
}

// ---------------------------------------------------------------------------
// 窗口与筛选
// ---------------------------------------------------------------------------

export const GOVERNANCE_WINDOWS: readonly GovernanceWindow[] = ['24h', '7d', '30d'];
export const DEFAULT_GOVERNANCE_WINDOW: GovernanceWindow = '24h';

const WINDOW_LABELS: Record<GovernanceWindow, string> = {
  '24h': '最近 24 小时',
  '7d': '最近 7 天',
  '30d': '最近 30 天',
};

export function isGovernanceWindow(value?: string | null): value is GovernanceWindow {
  return typeof value === 'string' && (GOVERNANCE_WINDOWS as readonly string[]).includes(value);
}

export function governanceWindowLabel(window?: string | null): string {
  return isGovernanceWindow(window) ? WINDOW_LABELS[window] : WINDOW_LABELS[DEFAULT_GOVERNANCE_WINDOW];
}

export function defaultGovernanceFilters(): GovernanceFilters {
  return { environment: '', domain: '', owner: '', window: DEFAULT_GOVERNANCE_WINDOW };
}

/**
 * URL 参数名与服务端字段一一对应；使用 g 前缀避免与其它页面的 window / domain 参数冲突。
 * 服务端参数名仍是 environment / domain / owner / window（见 buildGovernanceApiUrl）。
 */
export const GOVERNANCE_FILTER_URL_KEYS = {
  environment: 'genv',
  domain: 'gdomain',
  owner: 'gowner',
  window: 'gwindow',
} as const;

export interface GovernanceFilterDecodeResult {
  filters: GovernanceFilters;
  issues: string[];
  /** URL 是否带有治理筛选参数（用于提示与测试）。 */
  requested: boolean;
}

function trimmed(value: string | null): string {
  return value?.trim() ?? '';
}

function optionExists(options: readonly { value: string }[], value: string): boolean {
  return options.some((option) => option.value === value);
}

/** 读取 URL 中的治理筛选参数，只校验窗口枚举；环境 / 数据域 / Owner 由 resolve 校验。 */
export function readGovernanceFilters(search: string): GovernanceFilterDecodeResult {
  const params = new URLSearchParams(search);
  const filters = defaultGovernanceFilters();
  const issues: string[] = [];
  const windowValue = trimmed(params.get(GOVERNANCE_FILTER_URL_KEYS.window));
  if (windowValue) {
    if (isGovernanceWindow(windowValue)) filters.window = windowValue;
    else issues.push(`时间窗口 ${windowValue} 不是受支持的值（24h / 7d / 30d），已回退到最近 24 小时。`);
  }
  filters.environment = trimmed(params.get(GOVERNANCE_FILTER_URL_KEYS.environment));
  filters.domain = trimmed(params.get(GOVERNANCE_FILTER_URL_KEYS.domain));
  filters.owner = trimmed(params.get(GOVERNANCE_FILTER_URL_KEYS.owner));
  const requested = (Object.values(GOVERNANCE_FILTER_URL_KEYS) as string[]).some((key) => params.has(key));
  return { filters, issues, requested };
}

/**
 * 用真实聚合的筛选项校验 URL：未知环境 / 数据域 / Owner 必须回退为「全部」并给出可读原因。
 * options 为空时保留 readGovernanceFilters 的结果，只追加一条未校验提示。
 */
export function resolveGovernanceFilters(search: string, options?: GovernanceFilterOptions | null): GovernanceFilterDecodeResult {
  const decoded = readGovernanceFilters(search);
  if (!options) {
    if (decoded.filters.environment || decoded.filters.domain || decoded.filters.owner) {
      decoded.issues.push('筛选项尚未加载：环境 / 数据域 / Owner 未校验，暂未生效。');
    }
    return decoded;
  }
  const checks: Array<{ key: 'environment' | 'domain' | 'owner'; label: string; options: readonly { value: string }[] }> = [
    { key: 'environment', label: '环境', options: options.environments },
    { key: 'domain', label: '数据域', options: options.domains },
    { key: 'owner', label: 'Owner', options: options.owners },
  ];
  for (const check of checks) {
    const value = decoded.filters[check.key];
    if (!value) continue;
    if (check.options.length === 0) {
      decoded.issues.push(`${check.label} ${value} 无法校验：当前没有可用的${check.label}选项，已回到「全部」。`);
      decoded.filters[check.key] = '';
      continue;
    }
    if (!optionExists(check.options, value)) {
      decoded.issues.push(`${check.label} ${value} 不在真实聚合的选项里，已回到「全部」。`);
      decoded.filters[check.key] = '';
    }
  }
  return decoded;
}

/** 把治理筛选写回 URL；默认窗口与空值不写入，保留其它页面参数与锚点。 */
export function withGovernanceFiltersInUrl(filters: GovernanceFilters, currentUrl: string): string {
  const url = new URL(currentUrl);
  for (const key of Object.values(GOVERNANCE_FILTER_URL_KEYS)) url.searchParams.delete(key);
  if (filters.environment.trim()) url.searchParams.set(GOVERNANCE_FILTER_URL_KEYS.environment, filters.environment.trim());
  if (filters.domain.trim()) url.searchParams.set(GOVERNANCE_FILTER_URL_KEYS.domain, filters.domain.trim());
  if (filters.owner.trim()) url.searchParams.set(GOVERNANCE_FILTER_URL_KEYS.owner, filters.owner.trim());
  if (filters.window !== DEFAULT_GOVERNANCE_WINDOW) url.searchParams.set(GOVERNANCE_FILTER_URL_KEYS.window, filters.window);
  return `${url.pathname}${url.search}${url.hash}`;
}

/** 构造治理 API URL：参数名必须与服务端一致（environment / domain / owner / window）。 */
export function buildGovernanceApiUrl(filters: GovernanceFilters, options?: GovernanceFilterOptions | null): string {
  const params = new URLSearchParams();
  const validated = (key: 'environment' | 'domain' | 'owner', value: string, items?: readonly { value: string }[]) => {
    const trimmedValue = value.trim();
    if (!trimmedValue) return;
    if (items && !optionExists(items, trimmedValue)) return;
    params.set(key, trimmedValue);
  };
  validated('environment', filters.environment, options?.environments);
  validated('domain', filters.domain, options?.domains);
  validated('owner', filters.owner, options?.owners);
  // 默认窗口不写入：服务端把它当成「未显式筛选窗口」，避免静态指标被误标为部分筛选未生效。
  const windowValue = isGovernanceWindow(filters.window) ? filters.window : DEFAULT_GOVERNANCE_WINDOW;
  if (windowValue !== DEFAULT_GOVERNANCE_WINDOW) params.set('window', windowValue);
  const query = params.toString();
  return query ? `/api/v1/governance?${query}` : '/api/v1/governance';
}

export const GOVERNANCE_FILTERS_API_PATH = '/api/v1/governance/filters';

/** 筛选摘要：只描述当前条件，不推断健康度。 */
export function describeGovernanceFilterSummary(filters?: GovernanceFilters | null): string {
  if (!filters) return `全部范围 · ${WINDOW_LABELS[DEFAULT_GOVERNANCE_WINDOW]}`;
  const parts: string[] = [];
  if (filters.environment.trim()) parts.push(`环境 ${filters.environment.trim()}`);
  if (filters.domain.trim()) parts.push(`数据域 ${filters.domain.trim()}`);
  if (filters.owner.trim()) parts.push(`Owner ${filters.owner.trim()}`);
  parts.push(governanceWindowLabel(filters.window));
  return parts.join(' · ');
}

// ---------------------------------------------------------------------------
// 下钻
// ---------------------------------------------------------------------------

const PAGE_KEYS: readonly PageKey[] = ['overview', 'pipelines', 'federation', 'assets', 'infrastructure', 'observability'];

export function isGovernancePage(value?: string | null): value is PageKey {
  return typeof value === 'string' && (PAGE_KEYS as readonly string[]).includes(value);
}

/**
 * 构造下钻链接。页面标识非法时回退总览，参数按服务端顺序编码；
 * 空 key / 空 value 会被丢弃，避免生成无意义参数。
 */
export function buildGovernanceDrilldownHref(drilldown?: GovernanceDrilldown | null): string {
  if (!drilldown || !isGovernancePage(drilldown.page)) return '?page=overview';
  const params = new URLSearchParams();
  params.set('page', drilldown.page);
  for (const param of drilldown.params ?? []) {
    const key = param.key?.trim();
    const value = param.value?.trim();
    if (!key || !value) continue;
    params.set(key, value);
  }
  return `?${params.toString()}`;
}

// ---------------------------------------------------------------------------
// 数值格式化
// ---------------------------------------------------------------------------

function isFiniteNumber(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value);
}

function trimDecimal(value: number, digits = 1): string {
  const rounded = Number(value.toFixed(digits));
  return Number.isInteger(rounded) ? rounded.toLocaleString('zh-CN') : rounded.toLocaleString('zh-CN', { maximumFractionDigits: digits });
}

/** 比率（0–1）格式化为百分比；非有限值返回「—」。 */
export function formatGovernancePercent(ratio: number | null | undefined, digits = 1): string {
  if (!isFiniteNumber(ratio)) return '—';
  return `${trimDecimal(ratio * 100, digits)}%`;
}

/** 已经是百分数（0–100+）的值格式化；与 ratio 严格区分。 */
export function formatGovernancePercentValue(value: number | null | undefined, digits = 1): string {
  if (!isFiniteNumber(value)) return '—';
  return `${trimDecimal(value, digits)}%`;
}

export function formatGovernanceCount(value: number | null | undefined): string {
  if (!isFiniteNumber(value)) return '—';
  return value.toLocaleString('zh-CN', { maximumFractionDigits: 2 });
}

const BYTE_UNITS = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB'];

/** 字节格式化（1024 进制）；0 是有效测量值，null 才是未采集。 */
export function formatGovernanceBytes(bytes: number | null | undefined): string {
  if (!isFiniteNumber(bytes)) return '—';
  const sign = bytes < 0 ? '−' : '';
  let value = Math.abs(bytes);
  let unitIndex = 0;
  while (value >= 1024 && unitIndex < BYTE_UNITS.length - 1) {
    value /= 1024;
    unitIndex += 1;
  }
  const text = unitIndex === 0 ? value.toLocaleString('zh-CN') : value.toLocaleString('zh-CN', { maximumFractionDigits: 2 });
  return `${sign}${text} ${BYTE_UNITS[unitIndex]}`;
}

/** 金额格式化；CNY 使用 ¥，其它币种保留代码。 */
export function formatGovernanceCurrency(amount: number | null | undefined, currency = 'CNY'): string {
  if (!isFiniteNumber(amount)) return '—';
  const sign = amount < 0 ? '−' : '';
  const text = Math.abs(amount).toLocaleString('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
  if (!currency || currency === 'CNY') return `${sign}¥${text}`;
  return `${sign}${currency} ${text}`;
}

const UNIT_LABELS: Record<string, string> = {
  count: '条',
  ratio: '',
  percent: '',
  CNY: 'CNY',
  bytes: '',
  seconds: '秒',
  ms: '毫秒',
};

export function governanceUnitLabel(unit?: string | null): string {
  if (!unit) return '';
  return UNIT_LABELS[unit] ?? unit;
}

export interface GovernanceMetricValueText {
  text: string;
  unit: string;
  missing: boolean;
  state: GovernanceStateDescription;
}

/**
 * 把指标值转换为可读文本。
 * value=null 时返回状态标签（未采集 / 空集合 / 权限受限…），绝不返回 0。
 */
export function describeGovernanceMetricValue(metric: Pick<GovernanceMetric, 'value' | 'unit' | 'state'>): GovernanceMetricValueText {
  const state = describeGovernanceMetricState(metric.state);
  if (!isFiniteNumber(metric.value)) {
    return { text: state.label, unit: '', missing: true, state };
  }
  const unit = metric.unit ?? '';
  if (unit === 'ratio') return { text: formatGovernancePercent(metric.value), unit: '', missing: false, state };
  if (unit === 'percent') return { text: formatGovernancePercentValue(metric.value), unit: '', missing: false, state };
  if (unit === 'bytes') return { text: formatGovernanceBytes(metric.value), unit: '', missing: false, state };
  if (unit === 'CNY') return { text: formatGovernanceCurrency(metric.value, 'CNY'), unit: '', missing: false, state };
  if (unit === 'count') return { text: formatGovernanceCount(metric.value), unit: '条', missing: false, state };
  return { text: formatGovernanceCount(metric.value), unit: governanceUnitLabel(unit), missing: false, state };
}

// ---------------------------------------------------------------------------
// 异常贡献者与筛选提示
// ---------------------------------------------------------------------------

export interface ContributorSummaryOptions {
  limit?: number;
  /** 指标状态为 insufficient-samples 时，空贡献者应说明原因而不是显示「无」。 */
  insufficient?: boolean;
}

/**
 * 异常贡献者摘要：最多展示 limit 项，优先使用 share（百分比），其次 amount。
 * 空数组与样本不足必须使用不同文案。
 */
export function summarizeAnomalyContributors(
  contributors?: readonly GovernanceContributor[] | null,
  options: ContributorSummaryOptions = {},
): string {
  const limit = Number.isInteger(options.limit) && (options.limit ?? 0) > 0 ? (options.limit as number) : 3;
  const valid = (contributors ?? []).filter((contributor) => contributor && typeof contributor.label === 'string' && contributor.label.trim());
  if (valid.length === 0) {
    return options.insufficient ? '样本不足，无法给出贡献者结论' : '没有已确认的贡献者';
  }
  const parts = valid.slice(0, limit).map((contributor) => {
    const label = contributor.label.trim();
    if (isFiniteNumber(contributor.share)) return `${label} ${formatGovernancePercentValue(contributor.share)}`;
    if (isFiniteNumber(contributor.amount)) return `${label} ${formatGovernanceCurrency(contributor.amount, contributor.currency || 'CNY')}`;
    return label;
  });
  const suffix = valid.length > limit ? ` · 等 ${valid.length} 项` : '';
  return `${parts.join(' · ')}${suffix}`;
}

/**
 * filterApplied=false 的提示文案；已应用全部筛选时返回 null。
 * 服务端已经给出 filterNote 时优先使用它，避免前端臆测原因。
 */
export function describeGovernanceFilterApplication(metric: Pick<GovernanceMetric, 'filterApplied' | 'filterNote' | 'appliedFilters'>): string | null {
  if (metric.filterApplied) return null;
  const note = metric.filterNote?.trim();
  if (note) return note;
  const applied = metric.appliedFilters?.length ? `已应用：${metric.appliedFilters.join('、')}。` : '';
  return `${applied}部分筛选未生效：该指标的来源域没有提供对应维度，请按未筛选口径阅读。`;
}

/** 覆盖率分子 / 分母文案；缺失时明确写未提供。 */
export function describeGovernanceCoverage(metric: Pick<GovernanceMetric, 'numerator' | 'denominator'>): string {
  const numerator = isFiniteNumber(metric.numerator) ? formatGovernanceCount(metric.numerator) : '未提供';
  const denominator = isFiniteNumber(metric.denominator) ? formatGovernanceCount(metric.denominator) : '未提供';
  return `${numerator} / ${denominator}`;
}

// ---------------------------------------------------------------------------
// 首屏摘要与分组折叠（首屏可见性）
// ---------------------------------------------------------------------------

/** 首屏摘要展示的指标 ID：只挑最能回答「现在有没有风险」的六项。 */
export const GOVERNANCE_HIGHLIGHT_METRIC_IDS: readonly string[] = [
  'quality.rule-coverage',
  'quality.failed-rules',
  'incidents.unacked',
  'usage.risk-assets',
  'costs.anomalies',
  'ai.sensitive-exposure',
];

export interface GovernanceHighlight {
  metricId: string;
  label: string;
  valueText: string;
  unit: string;
  state: GovernanceMetricState;
  stateLabel: string;
  tone: GovernanceStateTone;
  href: string;
  drilldownLabel: string;
}

/**
 * 从治理分组里挑出首屏摘要指标。缺失的指标直接跳过（不编造 0），
 * 顺序固定为 GOVERNANCE_HIGHLIGHT_METRIC_IDS，保证两套主题一致。
 */
export function pickGovernanceHighlights(groups?: readonly GovernanceGroup[] | null): GovernanceHighlight[] {
  const byId = new Map<string, GovernanceMetric>();
  for (const group of groups ?? []) {
    for (const metric of group.metrics ?? []) byId.set(metric.id, metric);
  }
  const highlights: GovernanceHighlight[] = [];
  for (const id of GOVERNANCE_HIGHLIGHT_METRIC_IDS) {
    const metric = byId.get(id);
    if (!metric) continue;
    const value = describeGovernanceMetricValue(metric);
    const state = metric.state;
    highlights.push({
      metricId: metric.id,
      label: metric.label,
      valueText: value.text,
      unit: value.unit,
      state,
      stateLabel: describeGovernanceMetricState(state).label,
      tone: governanceStateTone(state),
      href: buildGovernanceDrilldownHref(metric.drilldown),
      drilldownLabel: metric.drilldown?.label ?? '查看明细',
    });
  }
  return highlights;
}

/**
 * 分组默认展开规则：优先展开「有非 collected 指标」的分组（最多 maxGroups 个），
 * 让异常先出现；没有异常时展开第一个分组作为示例，其余折叠以便快速扫读。
 */
export function defaultExpandedGroupIds(groups?: readonly GovernanceGroup[] | null, maxGroups = 2): string[] {
  const ordered = sortGovernanceGroups(groups);
  const problematic = ordered.filter((group) => (group.metrics ?? []).some((metric) => metric.state !== 'collected'));
  const picked = (problematic.length ? problematic : ordered).slice(0, Math.max(0, maxGroups));
  return picked.map((group) => group.id);
}