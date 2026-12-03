import type {
  CompatibilityAssessment,
  CompatibilityVerdict,
  ContractViolation,
  DeprecationWindow,
  PartitionField,
  SchemaChange,
  SchemaChangeRequest,
  SchemaChangeType,
  SchemaColumn,
  SchemaConstraint,
  SchemaVersionDiff,
} from './types';
import type { StatusTone } from './assetProfile.ts';
import { MISSING_ASSET_VALUE } from './assetViews.ts';

/**
 * Schema 页签的展示纯函数。
 *
 * 服务端已经给出兼容性判定时，前端只做展示与分组（summarizeCompatibility 优先采用
 * server verdict）；assessSchemaChange / assessCompatibility 是保守的镜像实现，
 * 只在旧 payload 缺少判定结果时兜底，规则与 internal/control/schema.go 保持一致：
 * - 向后兼容 = 新 Schema 能读旧数据（old data vs new schema）；
 * - 向前兼容 = 旧 Schema 能读新数据（new data vs old schema）；
 * - 任一破坏性变更都按「不兼容」展示。
 */

/* ---------------------------------------------------------------------------
 * 字段层级
 * ------------------------------------------------------------------------- */

export interface FlattenedSchemaColumn {
  column: SchemaColumn;
  /** 缩进层级，顶层为 0。 */
  depth: number;
  /** 由祖先列名拼接的稳定路径，用于展开状态与 React key。 */
  path: string;
  parentPath: string | null;
  /** 祖先路径列表；只有全部展开时该行才可见。 */
  ancestors: string[];
  hasChildren: boolean;
}

/** 递归拍平字段树；空名或缺失子数组都不抛错，按「未命名列」保守展示。 */
export function flattenSchemaColumns(
  columns?: SchemaColumn[] | null,
  depth = 0,
  parentPath = '',
  ancestors: string[] = [],
): FlattenedSchemaColumn[] {
  const list = Array.isArray(columns) ? columns : [];
  return list.flatMap((column) => {
    if (!column) return [];
    const name = column.name?.trim() || '未命名列';
    const path = parentPath ? `${parentPath}.${name}` : name;
    const children = Array.isArray(column.children) ? column.children : [];
    const node: FlattenedSchemaColumn = {
      column,
      depth,
      path,
      parentPath: parentPath || null,
      ancestors: [...ancestors],
      hasChildren: children.length > 0,
    };
    if (!node.hasChildren) return [node];
    return [node, ...flattenSchemaColumns(children, depth + 1, path, [...ancestors, path])];
  });
}

/** 展开状态判定：所有祖先路径都已展开时，该行才可见。 */
export function isSchemaColumnVisible(row: FlattenedSchemaColumn, expandedPaths: ReadonlySet<string>): boolean {
  return row.ancestors.every((path) => expandedPaths.has(path));
}

/** 统计字段树节点总数（含嵌套子字段），用于页签提示与标题。 */
export function countSchemaColumns(columns?: SchemaColumn[] | null): number {
  const list = Array.isArray(columns) ? columns : [];
  return list.reduce((total, column) => {
    if (!column) return total;
    const children = Array.isArray(column.children) ? column.children : [];
    return total + 1 + countSchemaColumns(children);
  }, 0);
}

/* ---------------------------------------------------------------------------
 * 类型、默认值、统计信息与可空性
 * ------------------------------------------------------------------------- */

export type SchemaTypeTone = 'nested' | 'temporal' | 'numeric' | 'text' | 'unknown';

export interface ColumnTypeDescription {
  label: string;
  tone: SchemaTypeTone;
  missing: boolean;
}

/** 类型标签：保留声明原文，缺失时明确写「类型未采集」，未知类型按 unknown 展示。 */
export function describeColumnType(type?: string | null): ColumnTypeDescription {
  const normalized = type?.trim() ?? '';
  if (!normalized) return { label: '类型未采集', tone: 'unknown', missing: true };
  const upper = normalized.toUpperCase();
  const tone: SchemaTypeTone = /STRUCT|MAP|LIST|ARRAY/.test(upper)
    ? 'nested'
    : /TIME|DATE/.test(upper)
      ? 'temporal'
      : /DECIMAL|DOUBLE|FLOAT|LONG|INT|BIGINT|SHORT|BYTE|NUMBER/.test(upper)
        ? 'numeric'
        : /STRING|CHAR|TEXT|UUID/.test(upper)
          ? 'text'
          : 'unknown';
  return { label: normalized, tone, missing: false };
}

/** 默认值列：未采集默认值定义时不能显示成「无默认值」。 */
export function describeColumnDefault(
  column?: Pick<SchemaColumn, 'hasDefault' | 'defaultValue'> | null,
  defaultsCollected?: boolean | null,
): string {
  if (defaultsCollected !== true) return MISSING_ASSET_VALUE;
  if (!column || column.hasDefault !== true) return '无默认值';
  const value = column.defaultValue?.trim();
  return value ? value : '默认值未采集';
}

/** 统计信息列：未采集统计定义时显示未采集，而不是「无」。 */
export function describeColumnStatistics(
  column?: Pick<SchemaColumn, 'hasStatistics' | 'statisticsNote'> | null,
  statisticsCollected?: boolean | null,
): string {
  if (statisticsCollected !== true) return MISSING_ASSET_VALUE;
  if (!column || column.hasStatistics !== true) return '无';
  const note = column.statisticsNote?.trim();
  return note ? `有 · ${note}` : '有';
}

/** 可空性必须有显式文案，不能只靠颜色或图标表达。 */
export function describeColumnNullability(column?: Pick<SchemaColumn, 'nullable'> | null): string {
  if (!column) return MISSING_ASSET_VALUE;
  return column.nullable ? '可空' : '非空';
}

/** 注释缺失统一显示未采集。 */
export function describeColumnComment(column?: Pick<SchemaColumn, 'comment'> | null): string {
  return column?.comment?.trim() || MISSING_ASSET_VALUE;
}

/* ---------------------------------------------------------------------------
 * 约束
 * ------------------------------------------------------------------------- */

const CONSTRAINT_KINDS: Record<string, { label: string; tone: StatusTone; detail: string }> = {
  'primary-key': { label: '主键', tone: 'info', detail: '声明该列组合唯一标识一行' },
  'foreign-key': { label: '外键', tone: 'info', detail: '声明对另一张表的引用关系' },
  unique: { label: '唯一', tone: 'info', detail: '声明该列组合不得重复' },
  check: { label: '检查', tone: 'info', detail: '声明列值必须满足的表达式' },
};

export interface ConstraintKindDescription {
  key: string;
  label: string;
  tone: StatusTone;
  detail: string;
}

/** 约束类型标签；空值与未知枚举回落到「未采集 / 未识别」，不猜测语义。 */
export function describeConstraintKind(kind?: string | null): ConstraintKindDescription {
  const normalized = kind?.trim();
  if (!normalized) {
    return { key: 'not-collected', label: '约束类型未采集', tone: 'neutral', detail: '上游没有返回约束类型' };
  }
  const known = CONSTRAINT_KINDS[normalized];
  if (known) return { key: normalized, ...known };
  return {
    key: 'unknown',
    label: '约束类型未识别',
    tone: 'neutral',
    detail: `取值 ${normalized} 不在受支持枚举内，按未采集处理`,
  };
}
export interface ConstraintEnforcementDescription {
  label: string;
  tone: StatusTone;
  detail: string;
  enforced: boolean;
}

/** 强制执行状态：必须显式区分「已强制」与「已声明 · 未强制」。 */
export function describeConstraintEnforcement(
  constraint?: Pick<SchemaConstraint, 'enforced' | 'enforcementNote'> | null,
): ConstraintEnforcementDescription {
  if (!constraint) {
    return { label: '执行状态未采集', tone: 'neutral', detail: '没有约束定义，无法判断是否被引擎强制', enforced: false };
  }
  const note = constraint.enforcementNote?.trim();
  if (constraint.enforced === true) {
    return {
      label: '已强制执行',
      tone: 'positive',
      detail: note || '引擎会拒绝违反该约束的写入',
      enforced: true,
    };
  }
  return {
    label: '已声明 · 未强制',
    tone: 'warning',
    detail: note || '仅登记约束声明，引擎不校验；不要把它当作已生效的保证',
    enforced: false,
  };
}

/* ---------------------------------------------------------------------------
 * 分区、聚簇与排序
 * ------------------------------------------------------------------------- */

const ROLE_LABELS: Record<string, string> = { partition: '分区', cluster: '聚簇' };

/** 转换标签：bucket/truncate 带参数，缺参数时明确说明而不是显示 bucket[undefined]。 */
export function describePartitionTransform(transform?: string | null, parameter?: number | null): string {
  const normalized = transform?.trim();
  if (!normalized) return '转换未采集';
  if (normalized === 'bucket' || normalized === 'truncate') {
    return typeof parameter === 'number' && Number.isFinite(parameter) && parameter > 0
      ? `${normalized}[${parameter}]`
      : `${normalized}[参数未采集]`;
  }
  if (['identity', 'year', 'month', 'day', 'hour'].includes(normalized)) return normalized;
  return `未知转换（${normalized}）`;
}

export interface PartitionFieldDescription {
  sourceColumn: string;
  transform: string;
  role: string;
  missingParameter: boolean;
}

/** 布局字段的可读描述；源列缺失时仍显示未采集，不猜测列名。 */
export function describePartitionField(field?: PartitionField | null): PartitionFieldDescription {
  const sourceColumn = field?.sourceColumn?.trim() || MISSING_ASSET_VALUE;
  const transform = describePartitionTransform(field?.transform, field?.transformParameter);
  const roleKey = field?.kind?.trim();
  const role = roleKey ? ROLE_LABELS[roleKey] ?? `未知布局（${roleKey}）` : MISSING_ASSET_VALUE;
  const missingParameter = (field?.transform === 'bucket' || field?.transform === 'truncate')
    && !(typeof field?.transformParameter === 'number' && field.transformParameter > 0);
  return { sourceColumn, transform, role, missingParameter };
}

export function describeSortOrder(sort?: { column?: string; direction?: string; nullOrder?: string } | null): string {
  const column = sort?.column?.trim() || MISSING_ASSET_VALUE;
  const direction = sort?.direction === 'desc' ? '降序' : sort?.direction === 'asc' ? '升序' : sort?.direction?.trim() ? `未知方向（${sort.direction}）` : MISSING_ASSET_VALUE;
  const nullOrder = sort?.nullOrder === 'nulls-first'
    ? 'NULL 在前'
    : sort?.nullOrder === 'nulls-last'
      ? 'NULL 在后'
      : sort?.nullOrder?.trim()
        ? `未知 NULL 顺序（${sort.nullOrder}）`
        : MISSING_ASSET_VALUE;
  return `${column} · ${direction} · ${nullOrder}`;
}

/* ---------------------------------------------------------------------------
 * 变更与风险分组
 * ------------------------------------------------------------------------- */

const CHANGE_TYPES: Record<SchemaChangeType, { label: string; tone: StatusTone }> = {
  'add-column': { label: '新增字段', tone: 'positive' },
  'drop-column': { label: '删除字段', tone: 'danger' },
  'rename-column': { label: '字段改名', tone: 'warning' },
  'widen-type': { label: '类型放宽', tone: 'info' },
  'narrow-type': { label: '类型收窄', tone: 'danger' },
  'change-nullability': { label: '可空性变化', tone: 'warning' },
  'change-default': { label: '默认值变化', tone: 'info' },
};

export interface ChangeTypeDescription {
  key: string;
  label: string;
  tone: StatusTone;
}

/** 变更类型标签；未知类型保留原文，方便排查上游新增枚举。 */
export function describeChangeType(type?: string | null): ChangeTypeDescription {
  const normalized = type?.trim();
  if (!normalized) return { key: 'not-collected', label: '变更类型未采集', tone: 'neutral' };
  const known = CHANGE_TYPES[normalized as SchemaChangeType];
  if (known) return { key: normalized, ...known };
  return {
    key: 'unknown',
    label: `未知变更（${normalized}）`,
    tone: 'neutral',
  };
}
export interface SchemaChangeAssessment {
  destructive: boolean;
  backward: boolean;
  forward: boolean;
  requiresApproval: boolean;
}

/**
 * 单条变更的保守判定，镜像 internal/control/schema.go 的 ClassifySchemaChange。
 * 只用于服务端缺少 destructive 标记时的兜底展示。
 */
export function assessSchemaChange(change?: SchemaChange | null): SchemaChangeAssessment {
  switch (change?.type) {
    case 'add-column':
      return change.nullable || change.hasDefault
        ? { destructive: false, backward: true, forward: true, requiresApproval: false }
        : { destructive: true, backward: false, forward: true, requiresApproval: true };
    case 'drop-column':
      return { destructive: true, backward: true, forward: false, requiresApproval: true };
    case 'rename-column':
      return change.renameAlias
        ? { destructive: false, backward: true, forward: true, requiresApproval: false }
        : { destructive: true, backward: false, forward: false, requiresApproval: true };
    case 'widen-type':
      return { destructive: false, backward: true, forward: false, requiresApproval: false };
    case 'narrow-type':
      return { destructive: true, backward: false, forward: true, requiresApproval: true };
    case 'change-nullability':
      return change.nullable
        ? { destructive: false, backward: true, forward: false, requiresApproval: true }
        : { destructive: true, backward: false, forward: true, requiresApproval: true };
    case 'change-default':
      return { destructive: false, backward: true, forward: true, requiresApproval: true };
    default:
      return { destructive: true, backward: false, forward: false, requiresApproval: true };
  }
}

export type SchemaRisk = 'breaking' | 'approval' | 'compatible' | 'unknown';

export interface ChangeRiskDescription {
  risk: SchemaRisk;
  label: string;
  tone: StatusTone;
  detail: string;
  destructive: boolean;
  requiresApproval: boolean;
}

const RISK_LABELS: Record<SchemaRisk, { label: string; tone: StatusTone; detail: string }> = {
  breaking: { label: '破坏性变更', tone: 'danger', detail: '至少一个读写方向不可用，必须走契约审批' },
  approval: { label: '需契约审批', tone: 'warning', detail: '读写仍然可用，但需要下游确认后才能应用' },
  compatible: { label: '兼容变更', tone: 'positive', detail: '两个方向都可读，不需要契约审批' },
  unknown: { label: '风险未判定', tone: 'neutral', detail: '缺少变更定义，无法判断风险' },
};

/** 风险标签：服务端 destructive=true 优先，其余按同一规则表兜底。 */
export function classifyChangeRisk(change?: SchemaChange | null): ChangeRiskDescription {
  if (!change) {
    return { risk: 'unknown', ...RISK_LABELS.unknown, destructive: false, requiresApproval: false };
  }
  const assessment = assessSchemaChange(change);
  const destructive = assessment.destructive || change.destructive === true;
  const risk: SchemaRisk = destructive ? 'breaking' : assessment.requiresApproval ? 'approval' : 'compatible';
  return {
    risk,
    ...RISK_LABELS[risk],
    destructive,
    requiresApproval: destructive || assessment.requiresApproval,
  };
}

export interface GroupedSchemaChanges {
  breaking: SchemaChange[];
  approval: SchemaChange[];
  compatible: SchemaChange[];
  total: number;
}

/**
 * 按风险分组差异，供前端分区展示；破坏性优先，不重复归入审批组。
 * 未知变更类型按破坏性处理（与 Go 的保守规则一致），因此只会进入 breaking。
 */
export function groupSchemaChanges(changes?: SchemaChange[] | null): GroupedSchemaChanges {
  const grouped: GroupedSchemaChanges = { breaking: [], approval: [], compatible: [], total: 0 };
  const list = Array.isArray(changes) ? changes : [];
  for (const change of list) {
    if (!change) continue;
    grouped.total += 1;
    switch (classifyChangeRisk(change).risk) {
      case 'breaking':
      case 'unknown':
        grouped.breaking.push(change);
        break;
      case 'approval':
        grouped.approval.push(change);
        break;
      default:
        grouped.compatible.push(change);
    }
  }
  return grouped;
}

export interface ChangeValueDescription {
  before: string;
  after: string;
  note: string;
}

/** 前后值文案：新增列前值不存在、删除列后值已删除，避免空白单元格。 */
export function describeSchemaChangeValues(change?: SchemaChange | null): ChangeValueDescription {
  if (!change) return { before: MISSING_ASSET_VALUE, after: MISSING_ASSET_VALUE, note: '' };
  const before = change.before?.trim();
  const after = change.after?.trim();
  switch (change.type) {
    case 'add-column':
      return { before: '不存在', after: after || '定义未采集', note: '' };
    case 'drop-column':
      return { before: before || '定义未采集', after: '已删除', note: '' };
    case 'rename-column':
      return {
        before: before || '旧列名未采集',
        after: after || '新列名未采集',
        note: change.renameAlias ? '已登记别名' : '未登记别名，属于破坏性变更',
      };
    default:
      return { before: before || MISSING_ASSET_VALUE, after: after || MISSING_ASSET_VALUE, note: '' };
  }
}

/* ---------------------------------------------------------------------------
 * 兼容性
 * ------------------------------------------------------------------------- */

/** 与 Go 的 compatibilityVerdict 完全一致：破坏性优先，其次按方向组合判定。 */
export function compatibilityVerdict(destructive: boolean, backward: boolean, forward: boolean): CompatibilityVerdict {
  if (destructive) return 'breaking';
  if (backward && forward) return 'full';
  if (backward) return 'backward';
  if (forward) return 'forward';
  return 'breaking';
}

export interface SchemaCompatibility {
  verdict: CompatibilityVerdict;
  backward: boolean;
  forward: boolean;
  requiresApproval: boolean;
  destructive: boolean;
}

/** 服务端未给判定时的兜底计算，规则与 Go 侧一致。 */
export function assessCompatibility(changes?: SchemaChange[] | null): SchemaCompatibility {
  const list = Array.isArray(changes) ? changes : [];
  let backward = true;
  let forward = true;
  let destructive = false;
  let requiresApproval = false;
  for (const change of list) {
    const assessment = assessSchemaChange(change);
    backward = backward && assessment.backward;
    forward = forward && assessment.forward;
    destructive = destructive || assessment.destructive || change?.destructive === true;
    requiresApproval = requiresApproval || assessment.requiresApproval;
  }
  return {
    verdict: compatibilityVerdict(destructive, backward, forward),
    backward,
    forward,
    requiresApproval,
    destructive,
  };
}

export interface VerdictDescription {
  key: CompatibilityVerdict | 'unknown';
  label: string;
  tone: StatusTone;
  detail: string;
}

/** 兼容性结论标签；空值与未知枚举回落到「未判定」。 */
export function describeCompatibilityVerdict(verdict?: string | null): VerdictDescription {
  switch (verdict?.trim()) {
    case 'full':
      return { key: 'full', label: '完全兼容', tone: 'positive', detail: '新 Schema 可读旧数据，旧 Schema 也可读新数据' };
    case 'backward':
      return { key: 'backward', label: '向后兼容', tone: 'info', detail: '新 Schema 可读旧数据；旧 Schema 读取新数据存在风险' };
    case 'forward':
      return { key: 'forward', label: '向前兼容', tone: 'warning', detail: '旧 Schema 可读新数据；新 Schema 读取旧数据存在风险' };
    case 'breaking':
      return { key: 'breaking', label: '不兼容', tone: 'danger', detail: '至少一个方向不可读，或包含破坏性变更，需要契约审批' };
    default:
      return { key: 'unknown', label: '兼容性未判定', tone: 'neutral', detail: '上游没有返回兼容性判定，也没有可参考的差异数据' };
  }
}

export interface CompatibilitySummary {
  known: boolean;
  verdict: CompatibilityVerdict | 'unknown';
  label: string;
  tone: StatusTone;
  detail: string;
  backward: boolean | null;
  forward: boolean | null;
  requiresApproval: boolean;
  reasons: string[];
  changes: SchemaChange[];
  /** server = 采用服务端判定；local = 前端兜底；none = 没有可用数据。 */
  source: 'server' | 'local' | 'none';
}

/**
 * 兼容性摘要：优先采用服务端 verdict（只做展示与分组），
 * 缺失时用 fallbackChanges 做保守兜底；两者都没有时明确返回「未判定」。
 */
export function summarizeCompatibility(
  assessment?: CompatibilityAssessment | null,
  fallbackChanges?: SchemaChange[] | null,
): CompatibilitySummary {
  const verdict = assessment?.verdict?.trim();
  if (verdict && ['full', 'backward', 'forward', 'breaking'].includes(verdict)) {
    const description = describeCompatibilityVerdict(verdict);
    return {
      known: true,
      verdict: description.key === 'unknown' ? 'unknown' : description.key,
      label: description.label,
      tone: description.tone,
      detail: description.detail,
      backward: assessment?.backwardCompatible === true,
      forward: assessment?.forwardCompatible === true,
      requiresApproval: assessment?.requiresContractApproval === true,
      reasons: Array.isArray(assessment?.reasons) ? assessment.reasons.filter((reason) => Boolean(reason?.trim())) : [],
      changes: Array.isArray(assessment?.changes) ? assessment.changes : (Array.isArray(fallbackChanges) ? fallbackChanges : []),
      source: 'server',
    };
  }
  const changes = Array.isArray(fallbackChanges) ? fallbackChanges : [];
  if (!changes.length) {
    const description = describeCompatibilityVerdict(null);
    return {
      known: false,
      verdict: 'unknown',
      label: description.label,
      tone: description.tone,
      detail: description.detail,
      backward: null,
      forward: null,
      requiresApproval: false,
      reasons: [],
      changes: [],
      source: 'none',
    };
  }
  const local = assessCompatibility(changes);
  const description = describeCompatibilityVerdict(local.verdict);
  return {
    known: true,
    verdict: local.verdict,
    label: description.label,
    tone: description.tone,
    detail: description.detail,
    backward: local.backward,
    forward: local.forward,
    requiresApproval: local.requiresApproval,
    reasons: [],
    changes,
    source: 'local',
  };
}

/* ---------------------------------------------------------------------------
 * 数据契约与变更审批
 * ------------------------------------------------------------------------- */

const ENFORCE_MODES: Record<string, { label: string; tone: StatusTone; detail: string }> = {
  warn: { label: '仅告警', tone: 'warning', detail: '记录违反但允许写入' },
  reject: { label: '拒绝写入', tone: 'danger', detail: '违反契约的记录会被拒绝' },
  quarantine: { label: '隔离待审', tone: 'pending', detail: '违反记录进入隔离区，人工复核后再决定' },
};

export interface EnforceModeDescription {
  key: string;
  label: string;
  tone: StatusTone;
  detail: string;
}

/** 契约执行模式；空值与未知枚举都按未采集展示。 */
export function describeContractEnforceMode(mode?: string | null): EnforceModeDescription {
  const normalized = mode?.trim();
  if (!normalized) return { key: 'not-collected', label: '执行模式未采集', tone: 'neutral', detail: '上游没有返回契约执行模式' };
  const known = ENFORCE_MODES[normalized];
  if (known) return { key: normalized, ...known };
  return {
    key: 'unknown',
    label: `未知模式（${normalized}）`,
    tone: 'neutral',
    detail: '执行模式不在受支持枚举内，不能据此判断写入行为',
  };
}
export interface ViolationLinkDescription {
  qualityIncidentId: string;
  pipelineFailureId: string;
  hasQualityIncident: boolean;
  hasPipelineFailure: boolean;
  text: string;
}

/** 违反记录与质量事故 / 链路失败的关联；未关联时明确说明。 */
export function describeViolationLinks(violation?: Pick<ContractViolation, 'qualityIncidentId' | 'pipelineFailureId'> | null): ViolationLinkDescription {
  const qualityIncidentId = violation?.qualityIncidentId?.trim() ?? '';
  const pipelineFailureId = violation?.pipelineFailureId?.trim() ?? '';
  const parts: string[] = [];
  if (qualityIncidentId) parts.push(`质量事故 ${qualityIncidentId}`);
  if (pipelineFailureId) parts.push(`链路失败 ${pipelineFailureId}`);
  return {
    qualityIncidentId,
    pipelineFailureId,
    hasQualityIncident: Boolean(qualityIncidentId),
    hasPipelineFailure: Boolean(pipelineFailureId),
    text: parts.length ? parts.join(' · ') : '未关联质量事故或链路失败',
  };
}

export interface DownstreamConfirmationDescription {
  text: string;
  complete: boolean;
  unknown: boolean;
  ratio: number | null;
}

/** 下游确认进度；总数 0 表示清单未登记，不能显示成 0 / 0 全部确认。 */
export function describeDownstreamConfirmations(
  request?: Pick<SchemaChangeRequest, 'downstreamConfirmations' | 'downstreamTotal'> | null,
): DownstreamConfirmationDescription {
  if (!request) return { text: '下游确认未采集', complete: false, unknown: true, ratio: null };
  const total = Number.isFinite(request.downstreamTotal) ? Math.max(0, Math.trunc(request.downstreamTotal)) : 0;
  if (total === 0) return { text: '下游清单未登记', complete: false, unknown: true, ratio: null };
  const confirmed = Math.min(total, Math.max(0, Number.isFinite(request.downstreamConfirmations) ? Math.trunc(request.downstreamConfirmations) : 0));
  return {
    text: `${confirmed} / ${total} 个下游已确认`,
    complete: confirmed >= total,
    unknown: false,
    ratio: confirmed / total,
  };
}

export interface DeprecationWindowSummary {
  declared: boolean;
  start: string | null;
  end: string | null;
}

/** 弃用周期：只做结构归一，日期格式化由调用方用统一的本地时间格式完成。 */
export function summarizeDeprecationWindow(window?: DeprecationWindow | null): DeprecationWindowSummary {
  if (!window) return { declared: false, start: null, end: null };
  return {
    declared: true,
    start: window.start?.trim() || null,
    end: window.end?.trim() || null,
  };
}

export interface DiffSummary {
  total: number;
  comparable: boolean;
  fromVersion: string;
  toVersion: string;
  note: string;
}

/** 版本差异标题信息：首版或空差异时明确说明，不假装有对比基线。 */
export function summarizeVersionDiff(diff?: SchemaVersionDiff | null): DiffSummary {
  const total = Array.isArray(diff?.changes) ? diff.changes.length : 0;
  const fromVersion = diff?.fromVersion?.trim() ?? '';
  return {
    total,
    comparable: Boolean(fromVersion),
    fromVersion,
    toVersion: diff?.toVersion?.trim() ?? '',
    note: diff?.note?.trim() || (fromVersion ? `${fromVersion} → ${diff?.toVersion?.trim() || MISSING_ASSET_VALUE}` : '没有可比的上一版本'),
  };
}

/* ---------------------------------------------------------------------------
 * 状态标签
 * ------------------------------------------------------------------------- */

export interface SchemaStatusDescription {
  key: string;
  label: string;
  tone: StatusTone;
  detail: string;
}

const CONTRACT_STATUSES: Record<string, SchemaStatusDescription> = {
  approved: { key: 'approved', label: '契约已审批', tone: 'positive', detail: '该版本在已审批的数据契约范围内' },
  pending: { key: 'pending', label: '契约待审批', tone: 'pending', detail: '该版本仍处于契约审批流程中' },
  'not-covered': { key: 'not-covered', label: '未纳入契约', tone: 'neutral', detail: '该版本没有对应的数据契约' },
};

/** 版本契约状态；空值与未知枚举按未采集展示。 */
export function describeContractStatus(status?: string | null): SchemaStatusDescription {
  const normalized = status?.trim();
  if (!normalized) return { key: 'not-collected', label: '契约状态未采集', tone: 'neutral', detail: '上游没有返回版本契约状态' };
  return CONTRACT_STATUSES[normalized] ?? {
    key: 'unknown',
    label: '契约状态未识别',
    tone: 'neutral',
    detail: `取值 ${normalized} 不在受支持枚举内，按未采集处理`,
  };
}

const REQUEST_STATUSES: Record<string, SchemaStatusDescription> = {
  pending: { key: 'pending', label: '待审批', tone: 'pending', detail: '申请已提交，审批结论尚未产生' },
  approved: { key: 'approved', label: '已批准', tone: 'positive', detail: '申请已通过，可以按计划应用' },
  rejected: { key: 'rejected', label: '已驳回', tone: 'danger', detail: '申请被驳回，变更不会应用' },
  withdrawn: { key: 'withdrawn', label: '已撤回', tone: 'neutral', detail: '申请人撤回了该变更申请' },
};

/** 变更申请状态；空值与未知枚举按未采集展示。 */
export function describeChangeRequestStatus(status?: string | null): SchemaStatusDescription {
  const normalized = status?.trim();
  if (!normalized) return { key: 'not-collected', label: '审批状态未采集', tone: 'neutral', detail: '上游没有返回审批状态' };
  return REQUEST_STATUSES[normalized] ?? {
    key: 'unknown',
    label: '审批状态未识别',
    tone: 'neutral',
    detail: `取值 ${normalized} 不在受支持枚举内，按未采集处理`,
  };
}
