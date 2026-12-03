import type {
  FailoverResult,
  FailoverState,
  FailoverStatus,
  ImmutabilityState,
  RecoveryCoverageState,
  RecoveryDrill,
  RecoveryDrillIssue,
  RecoveryDrillResult,
  RecoveryDrillScope,
  RecoveryMeasurementSource,
  RecoveryObjective,
  RecoveryResponsibilityArea,
  RecoveryResponsibilityOwner,
  RecoveryScopeEntry,
  RecoveryScopeItem,
  RecoveryStorageKind,
  RecoveryVerdict,
  RecoveryVerificationStatus,
  RecoveryVerificationStep,
  ReplicationLagSample,
  ReplicationStatus,
  ReplicationTarget,
  StorageResponsibilityRow,
} from './types';

/**
 * 备份、复制、容灾与恢复演练的纯函数层（步骤 19 / 路线图 5.3.6）。
 *
 * 这里只做「证据 → 可读结论」的翻译，不发请求、不读 DOM：
 *  - RPO / RTO 判定由目标与实测重新计算：没有实测值一律 not-measured，
 *    未测量不得显示为达标，实测超过目标不得显示为达标；
 *  - 复制状态五态严格区分：未配置 / 未采集都不能当作健康；
 *  - 备份覆盖矩阵里 unknown（未界定）与 excluded（有意排除）分开计数，
 *    未知枚举按未界定处理，绝不悄悄算成已纳入；
 *  - 不可变备份未启用、未验证或未采集都必须显示风险；
 *  - Failover 就绪不等于已切换，已切回必须同时有切换与切回时间；
 *  - 演练结果必须带逐项验证摘要与问题清单，未通过项不会被摘要抹平；
 *  - 责任未界定不得默认归平台：owner 为空、未知枚举或 undefined=true 都按未界定处理。
 */

export type RecoveryTone = 'positive' | 'warning' | 'critical' | 'pending' | 'neutral';

/** 恢复与容灾页签 id；与 observabilityTabs.ts 注册的页签保持一致。 */
export const RECOVERY_OBSERVABILITY_TAB = 'recovery';
export const RECOVERY_TAB_LABEL = '恢复与容灾';

/** 备份 / 复制覆盖矩阵的固定顺序与中文标签，与 Go 侧 RecoveryScopeItems 镜像。 */
export const RECOVERY_SCOPE_ITEMS: ReadonlyArray<{ value: RecoveryScopeItem; label: string }> = [
  { value: 'data-files', label: '数据文件' },
  { value: 'catalog-metadata', label: 'Catalog 元数据' },
  { value: 'permission-policy', label: '权限策略' },
  { value: 'pipeline-config', label: 'Pipeline 配置' },
  { value: 'quality-rules', label: '质量规则' },
  { value: 'lineage', label: '血缘' },
  { value: 'snapshot-manifest', label: '快照清单' },
];

export const RECOVERY_SCOPE_ITEM_LABELS: Record<RecoveryScopeItem, string> = {
  'data-files': '数据文件',
  'catalog-metadata': 'Catalog 元数据',
  'permission-policy': '权限策略',
  'pipeline-config': 'Pipeline 配置',
  'quality-rules': '质量规则',
  lineage: '血缘',
  'snapshot-manifest': '快照清单',
};

/** 演练申请可选范围，与 Go 侧 RecoveryDrillScopes 镜像。 */
export const RECOVERY_DRILL_SCOPES: ReadonlyArray<{ value: RecoveryDrillScope; label: string; description: string }> = [
  { value: 'full', label: '全量恢复演练', description: '覆盖数据、Catalog、权限、Pipeline 配置、质量规则、血缘、快照清单与外部存储引用。' },
  { value: 'catalog-metadata', label: 'Catalog 元数据恢复演练', description: '只恢复本地 Catalog 的 metadata pointer 与表版本。' },
  { value: 'data-files', label: '数据文件恢复演练', description: '恢复 Iceberg 数据文件与快照清单，需要先冻结写入。' },
  { value: 'permission-policy', label: '权限策略恢复演练', description: '恢复角色、GRANT 与行列脱敏策略，并逐项核对。' },
  { value: 'failover-failback', label: 'Failover / Failback 演练', description: '切换生产主区域到备集群并切回，可能影响真实流量。' },
];

const DRILL_SCOPE_LABELS: Record<RecoveryDrillScope, string> = {
  full: '全量恢复演练',
  'catalog-metadata': 'Catalog 元数据恢复演练',
  'data-files': '数据文件恢复演练',
  'permission-policy': '权限策略恢复演练',
  'failover-failback': 'Failover / Failback 演练',
};

function trimmed(value?: string | null): string {
  return typeof value === 'string' ? value.trim() : '';
}

function isFiniteNumber(value?: number | null): value is number {
  return typeof value === 'number' && Number.isFinite(value);
}

// ---------------------------------------------------------------------------
// 时间与大小格式化
// ---------------------------------------------------------------------------

/**
 * 时长文案。空值与非法值写「未测量」，负数写「时间异常」；
 * 1 分钟以内保留秒，1 小时以内保留分钟（不足 10 分钟时补秒）。
 */
export function formatRecoveryDuration(seconds?: number | null): string {
  if (!isFiniteNumber(seconds)) return '未测量';
  if (seconds < 0) return '时间异常';
  const total = Math.round(seconds);
  if (total === 0) return '小于 1 秒';
  if (total < 60) return `${total} 秒`;
  if (total < 3600) {
    const minutes = Math.floor(total / 60);
    const rest = total % 60;
    return rest === 0 || minutes >= 10 ? `${minutes} 分钟` : `${minutes} 分钟 ${rest} 秒`;
  }
  if (total < 86400) {
    const hours = Math.floor(total / 3600);
    const minutes = Math.floor((total % 3600) / 60);
    return minutes === 0 ? `${hours} 小时` : `${hours} 小时 ${minutes} 分钟`;
  }
  const days = Math.floor(total / 86400);
  const hours = Math.floor((total % 86400) / 3600);
  return hours === 0 ? `${days} 天` : `${days} 天 ${hours} 小时`;
}

/** 数据规模文案；空值写「未记录规模」，负数写「规模异常」。 */
export function formatRecoveryBytes(bytes?: number | null): string {
  if (!isFiniteNumber(bytes)) return '未记录规模';
  if (bytes < 0) return '规模异常';
  if (bytes === 0) return '0 B';
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB'];
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  const digits = value >= 100 || unit === 0 ? 0 : value >= 10 ? 1 : 2;
  const text = value.toFixed(digits).replace(/(\.\d*?)0+$/, '$1').replace(/\.$/, '');
  return `${text} ${units[unit]}`;
}

/** 绝对时间文案：演示数据没有真实时区，统一按 UTC 展示并标注。 */
export function formatRecoveryTimestamp(value?: string | null): string {
  if (!value) return '时间未记录';
  const parsed = Date.parse(value);
  if (Number.isNaN(parsed)) return '时间无法解析';
  const date = new Date(parsed);
  const pad = (input: number) => String(input).padStart(2, '0');
  return `${date.getUTCFullYear()}-${pad(date.getUTCMonth() + 1)}-${pad(date.getUTCDate())} ${pad(date.getUTCHours())}:${pad(date.getUTCMinutes())} UTC`;
}

// ---------------------------------------------------------------------------
// 备份覆盖矩阵
// ---------------------------------------------------------------------------

export interface CoverageStateDescription {
  state: RecoveryCoverageState | 'unknown-state';
  label: string;
  tone: RecoveryTone;
  hint: string;
}

/** 覆盖状态文案。unknown 与 excluded 的标签与含义必须不同。 */
export function describeCoverageState(state?: string | null): CoverageStateDescription {
  switch (state) {
    case 'included':
      return { state: 'included', label: '已纳入', tone: 'positive', hint: '该类别已在备份范围内，并有对应的恢复路径。' };
    case 'excluded':
      return { state: 'excluded', label: '已排除', tone: 'neutral', hint: '已确认有意排除，排除原因必须与该项一起展示。' };
    case 'unknown':
      return { state: 'unknown', label: '未界定', tone: 'warning', hint: '事实或责任尚未界定：不能当作已纳入，也不能当作有意排除。' };
    default:
      return { state: 'unknown-state', label: '未知状态', tone: 'pending', hint: '接口返回了无法识别的覆盖状态，按未界定处理。' };
  }
}

export function describeStorageKind(kind?: RecoveryStorageKind | string | null): string {
  switch (kind) {
    case 'managed':
      return '托管存储';
    case 'external':
      return '外部存储';
    default:
      return '未知存储形态';
  }
}

export interface BackupCoverageSummary {
  total: number;
  included: number;
  excluded: number;
  unknown: number;
  gaps: string[];
  text: string;
  tone: RecoveryTone;
}

/**
 * 汇总一条备份策略的覆盖矩阵：included / excluded / unknown 分开计数，
 * gaps 列出所有未纳入项（含排除原因归属），未知枚举按 unknown 处理。
 */
export function summarizeBackupCoverage(entries?: RecoveryScopeEntry[] | null): BackupCoverageSummary {
  const list = Array.isArray(entries) ? entries : [];
  if (list.length === 0) {
    return { total: 0, included: 0, excluded: 0, unknown: 0, gaps: [], text: '备份覆盖范围未采集', tone: 'pending' };
  }
  let included = 0;
  let excluded = 0;
  let unknown = 0;
  const gaps: string[] = [];
  for (const entry of list) {
    const label = trimmed(entry?.label)
      || (entry?.item && entry.item in RECOVERY_SCOPE_ITEM_LABELS ? RECOVERY_SCOPE_ITEM_LABELS[entry.item] : trimmed(entry?.item) || '未命名覆盖项');
    if (entry?.state === 'included') {
      included += 1;
    } else if (entry?.state === 'excluded') {
      excluded += 1;
      gaps.push(`${label}（已排除）`);
    } else {
      unknown += 1;
      gaps.push(`${label}（未界定）`);
    }
  }
  const tone: RecoveryTone = unknown > 0 ? 'warning' : excluded > 0 ? 'pending' : 'positive';
  return {
    total: list.length,
    included,
    excluded,
    unknown,
    gaps,
    text: `覆盖 ${list.length} 项：已纳入 ${included} · 已排除 ${excluded} · 未界定 ${unknown}`,
    tone,
  };
}

// ---------------------------------------------------------------------------
// RPO / RTO
// ---------------------------------------------------------------------------

/**
 * 与 Go 侧 RecoveryVerdictFor 镜像的判定规则：
 * 目标或实测缺一 → not-measured；实测超目标 → breached；
 * 实测落在目标 80% 以上 → at-risk；其余 → met。非法输入一律 not-measured。
 */
export function evaluateRecoveryVerdict(target?: number | null, actual?: number | null): RecoveryVerdict {
  if (!isFiniteNumber(target) || !isFiniteNumber(actual)) return 'not-measured';
  if (target <= 0 || actual < 0) return 'not-measured';
  if (actual > target) return 'breached';
  if (actual * 5 <= target * 4) return 'met';
  return 'at-risk';
}

export interface RecoveryVerdictDescription {
  verdict: RecoveryVerdict | 'unknown';
  label: string;
  tone: RecoveryTone;
  hint: string;
}

/** 判定文案；未知枚举绝不按达标展示。 */
export function describeRecoveryVerdict(verdict?: string | null): RecoveryVerdictDescription {
  switch (verdict) {
    case 'met':
      return { verdict: 'met', label: '达标', tone: 'positive', hint: '实测值在目标内且保留至少 20% 余量。' };
    case 'at-risk':
      return { verdict: 'at-risk', label: '余量不足', tone: 'warning', hint: '实测值仍在目标内，但余量不足 20%，需要关注。' };
    case 'breached':
      return { verdict: 'breached', label: '违约', tone: 'critical', hint: '实测值已经超过目标，属于恢复能力缺口。' };
    case 'not-measured':
      return { verdict: 'not-measured', label: '未测量', tone: 'pending', hint: '没有实测值：未测量不得显示为达标。' };
    default:
      return { verdict: 'unknown', label: '未知判定', tone: 'neutral', hint: '接口返回了无法识别的判定，不能按达标处理。' };
  }
}

export interface RecoveryMetricNarrative {
  verdict: RecoveryVerdict;
  verdictLabel: string;
  tone: RecoveryTone;
  measured: boolean;
  text: string;
}

/** 目标与实测并列文案；判定由纯函数重新计算，未测量固定写「未测量」。 */
export function describeRecoveryMetric(input?: { targetSeconds?: number | null; actualSeconds?: number | null } | null): RecoveryMetricNarrative {
  const target = input?.targetSeconds ?? null;
  const actual = input?.actualSeconds ?? null;
  const verdict = evaluateRecoveryVerdict(target, actual);
  const description = describeRecoveryVerdict(verdict);
  const targetText = isFiniteNumber(target) ? formatRecoveryDuration(target) : '目标未登记';
  const actualText = isFiniteNumber(actual) ? formatRecoveryDuration(actual) : '未测量';
  return {
    verdict,
    verdictLabel: description.label,
    tone: description.tone,
    measured: isFiniteNumber(actual),
    text: `目标 ${targetText} · 实测 ${actualText} · ${description.label}`,
  };
}

/** 实测值来源文案。 */
export function describeMeasurementSource(source?: RecoveryMeasurementSource | string | null): string {
  switch (source) {
    case 'drill':
      return '最近恢复演练';
    case 'incident':
      return '最近真实故障';
    case 'not-measured':
      return '未测量';
    default:
      return '未知来源';
  }
}

export interface RecoveryObjectiveSummary {
  total: number;
  met: number;
  atRisk: number;
  breached: number;
  notMeasured: number;
  text: string;
  tone: RecoveryTone;
}

/** 汇总恢复目标：未测量单独计数，不并入达标。 */
export function summarizeRecoveryObjectives(objectives?: RecoveryObjective[] | null): RecoveryObjectiveSummary {
  const list = Array.isArray(objectives) ? objectives : [];
  if (list.length === 0) {
    return { total: 0, met: 0, atRisk: 0, breached: 0, notMeasured: 0, text: 'RPO / RTO 目标未采集', tone: 'pending' };
  }
  let met = 0;
  let atRisk = 0;
  let breached = 0;
  let notMeasured = 0;
  for (const objective of list) {
    const rpo = evaluateRecoveryVerdict(objective?.rpoTargetSeconds, objective?.rpoActualSeconds);
    const rto = evaluateRecoveryVerdict(objective?.rtoTargetSeconds, objective?.rtoActualSeconds);
    for (const verdict of [rpo, rto]) {
      if (verdict === 'met') met += 1;
      else if (verdict === 'at-risk') atRisk += 1;
      else if (verdict === 'breached') breached += 1;
      else notMeasured += 1;
    }
  }
  const checks = met + atRisk + breached + notMeasured;
  const tone: RecoveryTone = breached > 0 ? 'critical' : notMeasured > 0 ? 'warning' : atRisk > 0 ? 'warning' : 'positive';
  return {
    total: list.length,
    met,
    atRisk,
    breached,
    notMeasured,
    text: `${list.length} 个目标 / ${checks} 项判定：达标 ${met} · 余量不足 ${atRisk} · 违约 ${breached} · 未测量 ${notMeasured}`,
    tone,
  };
}

// ---------------------------------------------------------------------------
// 复制
// ---------------------------------------------------------------------------

export interface ReplicationStatusDescription {
  status: ReplicationStatus | 'unknown';
  label: string;
  tone: RecoveryTone;
  hint: string;
}

const REPLICATION_STATUS_DESCRIPTIONS: Record<ReplicationStatus, ReplicationStatusDescription> = {
  healthy: { status: 'healthy', label: '复制正常', tone: 'positive', hint: '复制已配置且延迟稳定，没有最近错误。' },
  lagging: { status: 'lagging', label: '复制延迟增长', tone: 'critical', hint: '延迟采样持续增长：即使仍在同步，RPO 也可能已经违约。' },
  failed: { status: 'failed', label: '复制失败', tone: 'critical', hint: '复制已配置但最近失败：异地副本可能已经过期。' },
  'not-configured': { status: 'not-configured', label: '未配置复制', tone: 'pending', hint: '已确认没有配置跨区域复制，不能当作复制正常。' },
  'not-collected': { status: 'not-collected', label: '未采集复制状态', tone: 'pending', hint: '没有采集到复制结果，不能推断复制健康。' },
};

/** 复制状态五态文案；未知枚举不按健康处理。 */
export function describeReplicationStatus(status?: string | null): ReplicationStatusDescription {
  return REPLICATION_STATUS_DESCRIPTIONS[status as ReplicationStatus] ?? {
    status: 'unknown',
    label: '未知复制状态',
    tone: 'neutral',
    hint: '接口返回了无法识别的复制状态，不能据此判断复制是否健康。',
  };
}

export function describeReplicationMode(mode?: string | null): string {
  switch (mode) {
    case 'sync':
      return '同步';
    case 'async':
      return '异步';
    case 'none':
      return '未配置';
    default:
      return '未知模式';
  }
}

/** 复制延迟文案：空值写「未采集」，负数写「时间异常」。 */
export function formatReplicationLag(seconds?: number | null): string {
  if (!isFiniteNumber(seconds)) return '未采集';
  if (seconds < 0) return '时间异常';
  return formatRecoveryDuration(seconds);
}

export interface LagTrendSummary {
  direction: 'rising' | 'falling' | 'stable' | 'not-collected';
  deltaSeconds: number | null;
  text: string;
  tone: RecoveryTone;
}

/**
 * 延迟趋势：至少两个采样才能形成趋势；首尾对比只描述方向，不外推。
 * 采样缺失、值非法或不足两个时返回 not-collected，不能伪造「平稳」。
 */
export function summarizeLagTrend(samples?: ReplicationLagSample[] | null): LagTrendSummary {
  const list = Array.isArray(samples) ? samples : [];
  if (list.length < 2) {
    return { direction: 'not-collected', deltaSeconds: null, text: `延迟趋势未采集（${list.length} 个采样）`, tone: 'pending' };
  }
  const first = list[0]?.lagSeconds;
  const last = list[list.length - 1]?.lagSeconds;
  if (!isFiniteNumber(first) || !isFiniteNumber(last)) {
    return { direction: 'not-collected', deltaSeconds: null, text: '延迟趋势未采集（采样值无法解析）', tone: 'pending' };
  }
  const delta = last - first;
  if (delta > 0) {
    return {
      direction: 'rising',
      deltaSeconds: delta,
      text: `持续增长 · ${formatReplicationLag(first)} → ${formatReplicationLag(last)}（+${formatReplicationLag(delta)}）`,
      tone: 'critical',
    };
  }
  if (delta < 0) {
    return {
      direction: 'falling',
      deltaSeconds: delta,
      text: `下降 · ${formatReplicationLag(first)} → ${formatReplicationLag(last)}`,
      tone: 'positive',
    };
  }
  return { direction: 'stable', deltaSeconds: 0, text: `平稳 · ${formatReplicationLag(last)}`, tone: 'positive' };
}

/** 复制延迟一句话文案，用于卡片标题；未采集时明确写未采集。 */
export function describeReplicationLatency(target?: Partial<ReplicationTarget> | null): string {
  const status = describeReplicationStatus(target?.status);
  if (!target || !isFiniteNumber(target.lagSeconds)) {
    return `${status.label} · 复制延迟未采集`;
  }
  return `${status.label} · 当前延迟 ${formatReplicationLag(target.lagSeconds)}`;
}

/** 最近错误文案：没有错误与未采集必须区分。 */
export function describeReplicationError(target?: Partial<ReplicationTarget> | null): string {
  if (!target) return '未采集复制状态';
  const error = trimmed(target.lastError);
  if (error) {
    return `${error}（${formatRecoveryTimestamp(target.lastErrorAt)}）`;
  }
  if (target.status === 'healthy') return '没有最近错误';
  if (target.status === 'failed') return '复制失败但没有记录错误原因';
  return '没有登记复制错误';
}

// ---------------------------------------------------------------------------
// 不可变备份
// ---------------------------------------------------------------------------

export interface ImmutabilityRiskNarrative {
  state: 'enabled' | 'enabled-unverified' | 'disabled' | 'not-collected';
  enabled: boolean;
  risk: boolean;
  label: string;
  tone: RecoveryTone;
  riskText: string;
}

/**
 * 不可变备份风险判断：
 *  - 未采集 → 风险（不能视为已启用）；
 *  - 已启用并验证 → 无风险；
 *  - 已启用但没有验证证据 → 风险；
 *  - 未启用 → 风险（使用后端风险说明，缺失时给出默认文案）。
 */
export function describeImmutabilityRisk(state?: Partial<ImmutabilityState> | null): ImmutabilityRiskNarrative {
  if (!state) {
    return {
      state: 'not-collected',
      enabled: false,
      risk: true,
      label: '未采集',
      tone: 'pending',
      riskText: '不可变备份状态未采集：不能视为已启用。',
    };
  }
  if (state.enabled === true && state.verified === true) {
    return {
      state: 'enabled',
      enabled: true,
      risk: false,
      label: '已启用并验证',
      tone: 'positive',
      riskText: '不可变备份已启用并验证：锁定截止前删除或覆盖应被拒绝。',
    };
  }
  if (state.enabled === true) {
    return {
      state: 'enabled-unverified',
      enabled: true,
      risk: true,
      label: '已启用但未验证',
      tone: 'warning',
      riskText: trimmed(state.riskNote) || '没有验证证据：不能确认对象锁或存储保护实际生效。',
    };
  }
  return {
    state: 'disabled',
    enabled: false,
    risk: true,
    label: '未启用',
    tone: 'critical',
    riskText: trimmed(state.riskNote) || '不可变备份未启用：备份可能被误删或覆盖，恢复点无法保证不可篡改。',
  };
}

/** 锁定截止文案。 */
export function describeImmutabilityLock(state?: Partial<ImmutabilityState> | null): string {
  if (!state) return '未采集锁定截止时间';
  if (!state.lockUntil) return '未提供锁定截止时间';
  return `锁定至 ${formatRecoveryTimestamp(state.lockUntil)}`;
}

export interface ImmutabilitySummary {
  total: number;
  enabled: number;
  unverified: number;
  disabled: number;
  riskCount: number;
  text: string;
  tone: RecoveryTone;
}

/** 汇总不可变备份状态；空列表不能被当成「没有风险」。 */
export function summarizeImmutability(states?: ImmutabilityState[] | null): ImmutabilitySummary {
  const list = Array.isArray(states) ? states : [];
  if (list.length === 0) {
    return {
      total: 0,
      enabled: 0,
      unverified: 0,
      disabled: 0,
      riskCount: 0,
      text: '不可变备份状态未采集：不能视为已启用',
      tone: 'pending',
    };
  }
  let enabled = 0;
  let unverified = 0;
  let disabled = 0;
  let riskCount = 0;
  for (const state of list) {
    const narrative = describeImmutabilityRisk(state);
    if (narrative.state === 'enabled' || narrative.state === 'enabled-unverified') enabled += 1;
    if (narrative.state === 'enabled-unverified') unverified += 1;
    if (narrative.state === 'disabled') disabled += 1;
    if (narrative.risk) riskCount += 1;
  }
  return {
    total: list.length,
    enabled,
    unverified,
    disabled,
    riskCount,
    text: `${list.length} 条策略：已启用 ${enabled}（其中未验证 ${unverified}）· 未启用 ${disabled} · 风险 ${riskCount}`,
    tone: riskCount > 0 ? 'critical' : 'positive',
  };
}

// ---------------------------------------------------------------------------
// Failover / Failback
// ---------------------------------------------------------------------------

export interface FailoverStatusDescription {
  status: FailoverStatus | 'unknown';
  label: string;
  tone: RecoveryTone;
  hint: string;
}

const FAILOVER_STATUS_DESCRIPTIONS: Record<FailoverStatus, FailoverStatusDescription> = {
  'not-configured': { status: 'not-configured', label: '未配置灾备', tone: 'pending', hint: '没有配置备集群：不存在可切换的灾备单元。' },
  'standby-ready': { status: 'standby-ready', label: '备集群就绪', tone: 'positive', hint: '备集群就绪但尚未切换：就绪不等于已经 Failover。' },
  'failed-over': { status: 'failed-over', label: '已切换（Failover）', tone: 'warning', hint: '当前由备集群承载，尚未切回主区域。' },
  'failed-back': { status: 'failed-back', label: '已切回（Failback）', tone: 'positive', hint: '已经完成 Failback，当前主区域已恢复。' },
};

export function describeFailoverStatus(status?: string | null): FailoverStatusDescription {
  return FAILOVER_STATUS_DESCRIPTIONS[status as FailoverStatus] ?? {
    status: 'unknown',
    label: '未知灾备状态',
    tone: 'neutral',
    hint: '接口返回了无法识别的灾备状态，不能据此判断是否已切换。',
  };
}

export interface FailoverResultDescription {
  result: FailoverResult | 'unknown';
  label: string;
  tone: RecoveryTone;
}

export function describeFailoverResult(result?: string | null): FailoverResultDescription {
  switch (result) {
    case 'succeeded':
      return { result: 'succeeded', label: '成功', tone: 'positive' };
    case 'partial':
      return { result: 'partial', label: '部分成功', tone: 'warning' };
    case 'failed':
      return { result: 'failed', label: '失败', tone: 'critical' };
    case 'not-run':
      return { result: 'not-run', label: '未执行', tone: 'pending' };
    default:
      return { result: 'unknown', label: '未知结果', tone: 'neutral' };
  }
}

export interface FailoverTimelineNarrative {
  failoverText: string;
  failbackText: string;
  operatorText: string;
  resultText: string;
  primaryText: string;
}

/** Failover / Failback 事实文案：缺失时间写「时间未记录」，执行人缺失写「未记录执行人」。 */
export function describeFailoverTimeline(state?: Partial<FailoverState> | null): FailoverTimelineNarrative {
  if (!state) {
    return {
      failoverText: '时间未记录',
      failbackText: '时间未记录',
      operatorText: '未记录执行人',
      resultText: '未知结果',
      primaryText: '未采集',
    };
  }
  const result = describeFailoverResult(state.result);
  return {
    failoverText: state.lastFailoverAt ? formatRecoveryTimestamp(state.lastFailoverAt) : '时间未记录',
    failbackText: state.lastFailbackAt ? formatRecoveryTimestamp(state.lastFailbackAt) : '时间未记录',
    operatorText: trimmed(state.executedBy) || '未记录执行人',
    resultText: `${result.label}${trimmed(state.resultNote) ? ` · ${trimmed(state.resultNote)}` : ''}`,
    primaryText: trimmed(state.primaryRegion) || '未采集',
  };
}

// ---------------------------------------------------------------------------
// 恢复演练
// ---------------------------------------------------------------------------

export interface DrillResultDescription {
  result: RecoveryDrillResult | 'unknown';
  label: string;
  tone: RecoveryTone;
  hint: string;
}

/** 演练结果文案；部分成功不能被说成成功，未执行不能被说成失败。 */
export function describeDrillResult(result?: string | null): DrillResultDescription {
  switch (result) {
    case 'succeeded':
      return { result: 'succeeded', label: '成功', tone: 'positive', hint: '恢复完成且全部验证项通过。' };
    case 'partial':
      return { result: 'partial', label: '部分成功', tone: 'warning', hint: '恢复动作跑完，但有验证项未通过；不能视为恢复完成。' };
    case 'failed':
      return { result: 'failed', label: '失败', tone: 'critical', hint: '恢复未完成，必须保留问题清单与实测值。' };
    case 'not-run':
      return { result: 'not-run', label: '未执行', tone: 'pending', hint: '演练没有开始：没有执行时间、耗时或实测 RPO / RTO。' };
    default:
      return { result: 'unknown', label: '未知结果', tone: 'neutral', hint: '接口返回了无法识别的演练结果。' };
  }
}

export interface DrillVerificationSummary {
  total: number;
  passed: number;
  failed: number;
  skipped: number;
  notRun: number;
  unknown: number;
  text: string;
  tone: RecoveryTone;
}

/** 逐项验证摘要：未通过 / 跳过 / 未执行 / 未知状态分别计数，不会被摘要抹平。 */
export function summarizeDrillVerification(drill?: Pick<RecoveryDrill, 'verification'> | null): DrillVerificationSummary {
  const steps = Array.isArray(drill?.verification) ? drill.verification : [];
  if (steps.length === 0) {
    return { total: 0, passed: 0, failed: 0, skipped: 0, notRun: 0, unknown: 0, text: '验证项未采集', tone: 'pending' };
  }
  let passed = 0;
  let failed = 0;
  let skipped = 0;
  let notRun = 0;
  let unknown = 0;
  for (const step of steps) {
    switch (step?.status) {
      case 'passed':
        passed += 1;
        break;
      case 'failed':
        failed += 1;
        break;
      case 'skipped':
        skipped += 1;
        break;
      case 'not-run':
        notRun += 1;
        break;
      default:
        unknown += 1;
    }
  }
  const tone: RecoveryTone = failed > 0 ? 'critical' : unknown > 0 ? 'warning' : passed === steps.length ? 'positive' : 'pending';
  return {
    total: steps.length,
    passed,
    failed,
    skipped,
    notRun,
    unknown,
    text: `验证 ${steps.length} 项：通过 ${passed} · 未通过 ${failed} · 跳过 ${skipped} · 未执行 ${notRun}${unknown > 0 ? ` · 未知 ${unknown}` : ''}`,
    tone,
  };
}

export function describeDrillVerificationStatus(status?: RecoveryVerificationStatus | string | null): { label: string; tone: RecoveryTone } {
  switch (status) {
    case 'passed':
      return { label: '通过', tone: 'positive' };
    case 'failed':
      return { label: '未通过', tone: 'critical' };
    case 'skipped':
      return { label: '跳过', tone: 'warning' };
    case 'not-run':
      return { label: '未执行', tone: 'pending' };
    default:
      return { label: '未知状态', tone: 'neutral' };
  }
}

/** 验证项单行文案：名称 + 状态 + 说明。 */
export function describeDrillVerificationStep(step?: Partial<RecoveryVerificationStep> | null): string {
  if (!step) return '验证项未采集';
  const status = describeDrillVerificationStatus(step.status);
  const name = trimmed(step.name) || '未命名验证项';
  const detail = trimmed(step.detail);
  return `${name} · ${status.label}${detail ? `：${detail}` : ''}`;
}

export interface DrillIssueSummary {
  total: number;
  high: number;
  text: string;
  tone: RecoveryTone;
}

/** 问题清单摘要：没有问题与未采集必须区分。 */
export function summarizeDrillIssues(issues?: RecoveryDrillIssue[] | null): DrillIssueSummary {
  const list = Array.isArray(issues) ? issues : [];
  if (list.length === 0) {
    return { total: 0, high: 0, text: '没有登记问题', tone: 'neutral' };
  }
  const high = list.filter((issue) => issue?.severity === 'high').length;
  return {
    total: list.length,
    high,
    text: `发现 ${list.length} 个问题${high > 0 ? `（其中严重 ${high} 个）` : ''}`,
    tone: high > 0 ? 'critical' : 'warning',
  };
}

export interface DrillScaleNarrative {
  text: string;
  tone: RecoveryTone;
}

/** 恢复对象与数据规模文案；未执行演练没有恢复规模。 */
export function describeDrillScale(drill?: Pick<RecoveryDrill, 'recoveredObjectCount' | 'recoveredDataBytes' | 'result'> | null): DrillScaleNarrative {
  if (!drill) return { text: '恢复规模未采集', tone: 'pending' };
  if (drill.result === 'not-run') return { text: '未执行，没有恢复对象', tone: 'pending' };
  const count = isFiniteNumber(drill.recoveredObjectCount) ? drill.recoveredObjectCount : 0;
  if (count === 0 && !isFiniteNumber(drill.recoveredDataBytes)) {
    return { text: '没有登记恢复对象与规模', tone: 'pending' };
  }
  return { text: `${count} 个对象 · ${formatRecoveryBytes(drill.recoveredDataBytes)}`, tone: 'neutral' };
}

export interface DrillSideEffectNarrative {
  text: string;
  tone: RecoveryTone;
}

/** 副作用与生产影响文案：声明生产影响时不能被折叠成一句「无影响」。 */
export function describeDrillSideEffects(drill?: Pick<RecoveryDrill, 'productionImpact' | 'sideEffectNote' | 'sideEffects' | 'result'> | null): DrillSideEffectNarrative {
  if (!drill) return { text: '副作用未采集', tone: 'pending' };
  if (drill.result === 'not-run') return { text: '未执行：没有产生副作用', tone: 'pending' };
  const note = trimmed(drill.sideEffectNote);
  const list = Array.isArray(drill.sideEffects) ? drill.sideEffects.filter((item) => trimmed(item)) : [];
  if (drill.productionImpact) {
    const detail = [note, ...list].filter(Boolean).join('；');
    return { text: `有生产影响${detail ? `：${detail}` : ''}`, tone: 'warning' };
  }
  if (list.length > 0) {
    return { text: `没有生产影响；副作用：${list.join('；')}`, tone: 'neutral' };
  }
  return { text: note || '没有登记副作用', tone: 'neutral' };
}

/** 演练实测 RPO / RTO 文案；未执行时明确写「没有实测」。 */
export function describeDrillRpoRto(drill?: Pick<RecoveryDrill, 'measuredRpoSeconds' | 'measuredRtoSeconds' | 'result'> | null): string {
  if (!drill) return '实测 RPO / RTO 未采集';
  if (drill.result === 'not-run') return '未执行，没有实测 RPO / RTO';
  return `实测 RPO ${formatRecoveryDuration(drill.measuredRpoSeconds)} · RTO ${formatRecoveryDuration(drill.measuredRtoSeconds)}`;
}

export interface DrillSummary {
  total: number;
  succeeded: number;
  partial: number;
  failed: number;
  notRun: number;
  executed: number;
  text: string;
  tone: RecoveryTone;
}

/** 汇总演练结果：失败 > 部分成功 > 未执行 > 全部成功的语气顺序。 */
export function summarizeDrills(drills?: RecoveryDrill[] | null): DrillSummary {
  const list = Array.isArray(drills) ? drills : [];
  if (list.length === 0) {
    return { total: 0, succeeded: 0, partial: 0, failed: 0, notRun: 0, executed: 0, text: '恢复演练未采集', tone: 'pending' };
  }
  let succeeded = 0;
  let partial = 0;
  let failed = 0;
  let notRun = 0;
  for (const drill of list) {
    switch (drill?.result) {
      case 'succeeded':
        succeeded += 1;
        break;
      case 'partial':
        partial += 1;
        break;
      case 'failed':
        failed += 1;
        break;
      case 'not-run':
        notRun += 1;
        break;
    }
  }
  const executed = succeeded + partial + failed;
  return {
    total: list.length,
    succeeded,
    partial,
    failed,
    notRun,
    executed,
    text: `${list.length} 次演练：成功 ${succeeded} · 部分成功 ${partial} · 失败 ${failed} · 未执行 ${notRun}`,
    tone: failed > 0 ? 'critical' : partial > 0 ? 'warning' : notRun > 0 ? 'pending' : 'positive',
  };
}

export function describeDrillScope(scope?: string | null): string {
  return DRILL_SCOPE_LABELS[scope as RecoveryDrillScope] ?? '未知演练范围';
}

/** 演练申请状态文案：本步骤只会产生 pending。 */
export function describeRecoveryRequestState(state?: string | null): { label: string; tone: RecoveryTone } {
  if (state === 'pending') return { label: '待审批', tone: 'pending' };
  return { label: '未知状态', tone: 'neutral' };
}

// ---------------------------------------------------------------------------
// 存储责任边界
// ---------------------------------------------------------------------------

export function describeRecoveryResponsibilityArea(area?: RecoveryResponsibilityArea | string | null): string {
  switch (area) {
    case 'backup':
      return '备份';
    case 'fail-safe':
      return 'Fail-safe';
    case 'recovery':
      return '恢复';
    default:
      return '未知维度';
  }
}

export interface RecoveryOwnerDescription {
  owner: RecoveryResponsibilityOwner | 'unknown';
  label: string;
  undefined: boolean;
}

/**
 * 责任归属文案。owner 为空、未知枚举或 undefined 一律按「未界定」处理，
 * 绝不默认归给本地平台。
 */
export function describeRecoveryOwner(owner?: string | null): RecoveryOwnerDescription {
  switch (owner) {
    case 'local-platform':
      return { owner: 'local-platform', label: '本地平台', undefined: false };
    case 'remote-catalog':
      return { owner: 'remote-catalog', label: '远端 Catalog', undefined: false };
    case 'storage-provider':
      return { owner: 'storage-provider', label: '存储提供方', undefined: false };
    case 'data-owner':
      return { owner: 'data-owner', label: '数据 Owner', undefined: false };
    case 'undefined':
      return { owner: 'undefined', label: '未界定', undefined: true };
    default:
      return { owner: 'unknown', label: '未知归属（按未界定处理）', undefined: true };
  }
}

export interface StorageResponsibilitySummary {
  total: number;
  defined: number;
  undefined: number;
  text: string;
  tone: RecoveryTone;
  undefinedRows: string[];
}

/** 汇总存储责任边界：未界定项单独计数并列出，全部未界定时明确标注。 */
export function summarizeStorageResponsibility(rows?: StorageResponsibilityRow[] | null): StorageResponsibilitySummary {
  const list = Array.isArray(rows) ? rows : [];
  if (list.length === 0) {
    return { total: 0, defined: 0, undefined: 0, text: '存储责任边界未采集', tone: 'pending', undefinedRows: [] };
  }
  const undefinedRows: string[] = [];
  for (const row of list) {
    const owner = describeRecoveryOwner(row?.owner);
    const isUndefined = row?.undefined === true || owner.undefined;
    if (isUndefined) {
      const kind = trimmed(row?.storageKindLabel) || describeStorageKind(row?.storageKind);
      const area = trimmed(row?.areaLabel) || describeRecoveryResponsibilityArea(row?.area);
      undefinedRows.push(`${kind} / ${area}`);
    }
  }
  const undefinedCount = undefinedRows.length;
  const defined = list.length - undefinedCount;
  const tone: RecoveryTone = undefinedCount === list.length ? 'critical' : undefinedCount > 0 ? 'warning' : 'positive';
  return {
    total: list.length,
    defined,
    undefined: undefinedCount,
    text: undefinedCount === 0
      ? '全部责任已界定'
      : undefinedCount === list.length
        ? '全部责任未界定'
        : `${list.length} 项责任中 ${undefinedCount} 项未界定`,
    tone,
    undefinedRows,
  };
}
