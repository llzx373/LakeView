import type {
  AccessConsistency,
  AccessEffectiveAccess,
  AccessIntent,
  AccessNetworkBoundary,
  AccessPermissionChange,
  AccessPolicyDisplayState,
  AccessPolicyFamily,
  AccessPolicySummary,
  AccessPrivilege,
  AccessRecord,
  AccessSensitivityScan,
  AccessSensitiveClassification,
  EffectiveGrant,
} from './types';
import type { RunTone } from './pipelineRuns.ts';

/**
 * 步骤 13 · 实际权限、敏感数据与访问审计的纯函数与文案。
 *
 * 原则：
 *  - 未知枚举、缺失值与空字符串一律显式说明（未采集），绝不回落到「已强制」或「低风险」；
 *  - 「未配置策略」与「未采集策略」分开：未配置是已确认事实，未采集表示没有结果；
 *  - deny 优先于 allow：只要存在显式 DENY，展示必须以拒绝为准；
 *  - 低置信度分类只能显示为建议，不能当作确定结论；
 *  - 「只读意图」不等于远端已强制只读：意图、实际权限与一致性分开描述；
 *  - Secret 只展示引用，不展示任何值。
 */

export type AccessTone = RunTone;

function hasOwn(record: object, key: string): boolean {
  return Object.prototype.hasOwnProperty.call(record, key);
}

function normalized(value?: string | null): string {
  return typeof value === 'string' ? value.trim() : '';
}

/* ---------------------------------------------------------------------------
 * 主体与权限
 * ------------------------------------------------------------------------- */

export interface GranteeTypeDescription {
  label: string;
  tone: AccessTone;
  hint: string;
}

const GRANTEE_TYPE_DESCRIPTIONS: Record<string, GranteeTypeDescription> = {
  user: { label: '用户', tone: 'info', hint: '直接以用户身份持有权限' },
  group: { label: '组', tone: 'info', hint: '通过组成员资格继承权限' },
  role: { label: '角色', tone: 'info', hint: '通过角色继承权限' },
  'service-account': { label: '服务账号', tone: 'info', hint: '以服务账号身份访问，通常需要轮换与最小权限复核' },
};

/** 主体类型文案；未知类型必须显式说明，不能猜成用户。 */
export function describeGranteeType(type?: string | null): GranteeTypeDescription {
  const value = normalized(type);
  if (value && hasOwn(GRANTEE_TYPE_DESCRIPTIONS, value)) return GRANTEE_TYPE_DESCRIPTIONS[value];
  return {
    label: '未知主体',
    tone: 'pending',
    hint: value ? `未知主体类型「${value}」，不能按用户或角色展示` : '主体类型未采集',
  };
}

export function formatGrantee(grantee?: { type?: string | null; name?: string | null } | null): string {
  const name = normalized(grantee?.name);
  if (!name) return '主体未采集';
  const type = describeGranteeType(grantee?.type);
  return `${type.label} · ${name}`;
}

/** 权限文案；未知权限原样披露，不做大小写猜测。 */
export function describeAccessPrivilege(privilege?: string | null): string {
  const value = normalized(privilege);
  switch (value) {
    case 'select':
      return 'SELECT';
    case 'insert':
      return 'INSERT';
    case 'update':
      return 'UPDATE';
    case 'delete':
      return 'DELETE';
    case 'create':
      return 'CREATE';
    case 'drop':
      return 'DROP';
    case 'alter':
      return 'ALTER';
    case 'all':
      return 'ALL';
    default:
      return value ? `未知权限「${value}」` : '权限未采集';
  }
}

/** 对象层级文案。 */
export function describeAccessObjectLevel(level?: string | null): string {
  switch (normalized(level)) {
    case 'catalog':
      return 'Catalog';
    case 'schema':
      return 'Schema';
    case 'table':
      return '表';
    case 'column':
      return '列';
    default:
      return '未知层级';
  }
}

/** 授权来源文案。 */
export function describeGrantSource(source?: string | null): string {
  switch (normalized(source)) {
    case 'direct':
      return '直接授权';
    case 'group':
      return '组继承';
    case 'role':
      return '角色继承';
    case 'tag-policy':
      return '标签策略（ABAC）';
    default:
      return '来源未采集';
  }
}

/** 把来源路径格式化为可读链路；空路径必须显示未采集。 */
export function formatGrantPath(origin?: { path?: string[] | null } | null): string {
  const path = (origin?.path ?? []).map((part) => normalized(part)).filter(Boolean);
  return path.length ? path.join(' → ') : '来源路径未采集';
}

export interface EffectiveGrantDecision {
  decision: 'allow' | 'deny' | 'not-granted' | 'unknown';
  label: string;
  tone: AccessTone;
  hint: string;
  deny: boolean;
  sourceCount: number;
}

/**
 * 有效权限判定：
 * - explicitDeny 优先于 allowed，任何显式 DENY 都展示为拒绝；
 * - allowed=true 才展示为允许；
 * - 两者都不满足说明该权限只有 deny 或数据不完整，不能当作允许。
 */
export function summarizeEffectiveGrant(grant?: EffectiveGrant | null): EffectiveGrantDecision {
  if (!grant) {
    return { decision: 'unknown', label: '未采集', tone: 'pending', hint: '没有有效权限记录', deny: false, sourceCount: 0 };
  }
  const sources = Array.isArray(grant.sources) ? grant.sources : [];
  if (grant.explicitDeny === true) {
    return {
      decision: 'deny',
      label: '显式拒绝 · DENY 优先',
      tone: 'danger',
      hint: '该权限存在显式 DENY：即使同时存在 allow，也以拒绝为准。',
      deny: true,
      sourceCount: sources.length,
    };
  }
  if (grant.allowed === true) {
    return {
      decision: 'allow',
      label: '允许生效',
      tone: 'positive',
      hint: '没有显式 DENY，且至少一条 allow 到达该主体。',
      deny: false,
      sourceCount: sources.length,
    };
  }
  return {
    decision: 'not-granted',
    label: '未授予',
    tone: 'neutral',
    hint: '没有到达该主体的 allow；这与显式拒绝不同。',
    deny: false,
    sourceCount: sources.length,
  };
}

export interface GrantDecisionSummary {
  total: number;
  allowed: number;
  denied: number;
  notGranted: number;
  text: string;
}

/** 汇总一个资产的有效权限判定，deny 单独计数，绝不折算成允许。 */
export function summarizeGrantDecisions(grants?: EffectiveGrant[] | null): GrantDecisionSummary {
  if (!grants || grants.length === 0) {
    return { total: 0, allowed: 0, denied: 0, notGranted: 0, text: '有效权限未采集' };
  }
  let allowed = 0;
  let denied = 0;
  let notGranted = 0;
  for (const grant of grants) {
    const decision = summarizeEffectiveGrant(grant);
    if (decision.decision === 'deny') denied += 1;
    else if (decision.decision === 'allow') allowed += 1;
    else if (decision.decision === 'not-granted') notGranted += 1;
  }
  const parts = [`${grants.length} 条有效权限`, `${allowed} 允许`];
  if (denied > 0) parts.push(`${denied} 显式拒绝`);
  if (notGranted > 0) parts.push(`${notGranted} 未授予`);
  return { total: grants.length, allowed, denied, notGranted, text: parts.join(' · ') };
}

/* ---------------------------------------------------------------------------
 * 策略状态
 * ------------------------------------------------------------------------- */

export interface PolicyStateDescription {
  state: 'configured' | 'not-configured' | 'not-collected';
  label: string;
  tone: AccessTone;
  configured: boolean;
  collected: boolean;
  hint: string;
}

const POLICY_STATE_DESCRIPTIONS: Record<PolicyStateDescription['state'], Omit<PolicyStateDescription, 'state'>> = {
  configured: {
    label: '已配置',
    tone: 'info',
    configured: true,
    collected: true,
    hint: '已采集到该类策略的配置',
  },
  'not-configured': {
    label: '未配置',
    tone: 'neutral',
    configured: false,
    collected: true,
    hint: '已确认没有配置该类策略：这是事实，不是采集失败',
  },
  'not-collected': {
    label: '未采集',
    tone: 'pending',
    configured: false,
    collected: false,
    hint: '尚未采集该类策略：不能当作未配置，也不能当作没有风险',
  },
};

/** 策略三态文案；未知枚举与空值一律按未采集处理。 */
export function describePolicyState(state?: string | null): PolicyStateDescription {
  const value = normalized(state);
  if (value && hasOwn(POLICY_STATE_DESCRIPTIONS, value)) {
    return { state: value as PolicyStateDescription['state'], ...POLICY_STATE_DESCRIPTIONS[value as PolicyStateDescription['state']] };
  }
  return {
    state: 'not-collected',
    ...POLICY_STATE_DESCRIPTIONS['not-collected'],
    hint: value
      ? `未知策略状态「${value}」按未采集处理，不能当作未配置或已强制`
      : '策略状态未采集，不能当作未配置或已强制',
  };
}

export interface PolicyFamilyDescription {
  state: AccessPolicyDisplayState;
  label: string;
  tone: AccessTone;
  hint: string;
}

const POLICY_FAMILY_DESCRIPTIONS: Record<AccessPolicyDisplayState, Omit<PolicyFamilyDescription, 'state'>> = {
  enforced: {
    label: '已强制',
    tone: 'positive',
    hint: '该类策略已配置，并确认真正强制执行',
  },
  declared: {
    label: '已声明',
    tone: 'warning',
    hint: '策略已配置，但尚未确认真实强制：不能当作已经生效',
  },
  'not-configured': {
    label: '未配置',
    tone: 'neutral',
    hint: '已确认没有配置该类策略，不是采集失败',
  },
  'not-collected': {
    label: '未采集',
    tone: 'pending',
    hint: '尚未采集该类策略，不能当作未配置或没有风险',
  },
};

/**
 * 策略族四态：已强制 / 已声明 / 未配置 / 未采集。
 * configured + enforced=true → 已强制；configured + enforced=false → 已声明。
 */
export function describePolicyFamily<T>(family?: AccessPolicyFamily<T> | null): PolicyFamilyDescription {
  if (!family) {
    return { state: 'not-collected', ...POLICY_FAMILY_DESCRIPTIONS['not-collected'] };
  }
  const description = describePolicyState(family.state);
  if (description.state === 'configured') {
    const state: AccessPolicyDisplayState = family.enforced === true ? 'enforced' : 'declared';
    return { state, ...POLICY_FAMILY_DESCRIPTIONS[state] };
  }
  if (description.state === 'not-configured') {
    return { state: 'not-configured', ...POLICY_FAMILY_DESCRIPTIONS['not-configured'] };
  }
  return { state: 'not-collected', ...POLICY_FAMILY_DESCRIPTIONS['not-collected'] };
}

export interface PolicySummaryDescription {
  text: string;
  tone: AccessTone;
  allNotConfigured: boolean;
  missing: boolean;
}

/** 四类策略汇总文案：未配置与未采集分别计数。 */
export function summarizePolicySummary(summary?: AccessPolicySummary | null): PolicySummaryDescription {
  if (!summary || !Number.isFinite(summary.families) || summary.families <= 0) {
    return { text: '策略状态未采集', tone: 'pending', allNotConfigured: false, missing: true };
  }
  const count = (value: number | undefined): number => (typeof value === 'number' && Number.isFinite(value) && value > 0 ? Math.floor(value) : 0);
  const enforced = count(summary.enforced);
  const declared = count(summary.declared);
  const notConfigured = count(summary.notConfigured);
  const notCollected = count(summary.notCollected);
  const parts = [`${enforced} 已强制`];
  if (declared > 0) parts.push(`${declared} 已声明`);
  if (notConfigured > 0) parts.push(`${notConfigured} 未配置`);
  if (notCollected > 0) parts.push(`${notCollected} 未采集`);
  const allNotConfigured = notConfigured === summary.families;
  const tone: AccessTone = notCollected > 0 ? 'pending' : declared > 0 ? 'warning' : notConfigured > 0 ? 'neutral' : 'positive';
  return { text: parts.join(' · '), tone, allNotConfigured, missing: false };
}

/* ---------------------------------------------------------------------------
 * 敏感分类
 * ------------------------------------------------------------------------- */

export interface SensitivityLevelDescription {
  level: 'high' | 'medium' | 'low' | 'unknown';
  label: string;
  tone: AccessTone;
  /** true 表示只能作为建议，不能当作确定结论。 */
  suggestion: boolean;
  hint: string;
}

/** 分类标签文案。 */
export function describeSensitivityTag(tag?: string | null): string {
  switch (normalized(tag)) {
    case 'pii':
      return '个人信息（PII）';
    case 'financial':
      return '财务敏感';
    case 'contact':
      return '联系信息';
    case 'secret':
      return '密钥凭据';
    default:
      return '未知敏感标签';
  }
}

/** 分类来源文案。 */
export function describeClassificationSource(source?: string | null): string {
  switch (normalized(source)) {
    case 'manual':
      return '人工确认';
    case 'automated-scanner':
      return '自动扫描';
    case 'inherited-from-lineage':
      return '沿血缘继承';
    default:
      return '来源未采集';
  }
}

/**
 * 置信度等级：
 * - 低于阈值 → 低置信度建议（suggestion=true）；
 * - 达到阈值 → 中 / 高置信度；
 * - 缺失或非法置信度 → 未采集，同样不得当作结论。
 */
export function describeSensitivityLevel(confidence?: number | null, threshold?: number | null): SensitivityLevelDescription {
  const normalizedThreshold = typeof threshold === 'number' && Number.isFinite(threshold) && threshold > 0 && threshold <= 1
    ? threshold
    : 0.7;
  if (typeof confidence !== 'number' || !Number.isFinite(confidence) || confidence < 0 || confidence > 1) {
    return {
      level: 'unknown',
      label: '置信度未采集',
      tone: 'pending',
      suggestion: true,
      hint: '没有可用的置信度，不能当作确定分类结论',
    };
  }
  if (confidence < normalizedThreshold) {
    return {
      level: 'low',
      label: '低置信度建议',
      tone: 'warning',
      suggestion: true,
      hint: `置信度 ${formatConfidence(confidence)} 低于阈值 ${formatConfidence(normalizedThreshold)}：只能作为建议，需要人工复核`,
    };
  }
  if (confidence >= 0.9) {
    return { level: 'high', label: '高置信度', tone: 'positive', suggestion: false, hint: `置信度 ${formatConfidence(confidence)}，高于阈值` };
  }
  return { level: 'medium', label: '中置信度', tone: 'info', suggestion: false, hint: `置信度 ${formatConfidence(confidence)}，达到阈值` };
}

/** 置信度百分比；缺失返回未采集。 */
export function formatConfidence(confidence?: number | null): string {
  if (typeof confidence !== 'number' || !Number.isFinite(confidence) || confidence < 0 || confidence > 1) return '未采集';
  return `${Math.round(confidence * 100)}%`;
}

export interface SensitivitySummaryDescription {
  text: string;
  tone: AccessTone;
  lowConfidence: number;
  total: number;
  missing: boolean;
}

/** 敏感分类采集摘要：低置信度单独计数，未采集不等同于「无敏感列」。 */
export function summarizeSensitivityScan(scan?: AccessSensitivityScan | null): SensitivitySummaryDescription {
  if (!scan || scan.state === 'not-collected') {
    return { text: '敏感分类未采集', tone: 'pending', lowConfidence: 0, total: 0, missing: true };
  }
  if (scan.state === 'not-connected') {
    return { text: '敏感分类未接入', tone: 'pending', lowConfidence: 0, total: 0, missing: true };
  }
  if (scan.state === 'permission-denied') {
    return { text: '敏感分类权限受限', tone: 'warning', lowConfidence: 0, total: 0, missing: true };
  }
  if (scan.state === 'collection-failed') {
    return { text: '敏感分类采集失败', tone: 'danger', lowConfidence: 0, total: 0, missing: true };
  }
  const total = Array.isArray(scan.classifications) ? scan.classifications.length : 0;
  const lowConfidence = scan.lowConfidenceCount ?? total;
  if (total === 0) {
    return { text: '已扫描，未发现敏感列', tone: 'positive', lowConfidence: 0, total: 0, missing: false };
  }
  const tone: AccessTone = lowConfidence > 0 ? 'warning' : 'info';
  const text = lowConfidence > 0
    ? `${total} 条分类中 ${lowConfidence} 条为低置信度建议`
    : `${total} 条分类均达到置信度阈值`;
  return { text, tone, lowConfidence, total, missing: false };
}

/* ---------------------------------------------------------------------------
 * 凭证与网络边界
 * ------------------------------------------------------------------------- */

/** 凭证类型文案。 */
export function describeCredentialType(type?: string | null): string {
  switch (normalized(type)) {
    case 'vended':
      return '凭证下发（短时）';
    case 'static-secret-ref':
      return '静态密钥引用';
    case 'workload-identity':
      return '工作负载身份';
    default:
      return '未知凭证类型';
  }
}

export interface CredentialExpiryDescription {
  state: 'no-expiry' | 'healthy' | 'expiring' | 'expired' | 'unknown';
  label: string;
  tone: AccessTone;
  daysUntilExpiry?: number;
  warn: boolean;
  hint: string;
}

/**
 * 凭证到期评估。剩余天数向下取整；日期缺失显示未登记，非法日期显示未采集。
 * 默认预警窗口 14 天，与 Go 侧 DefaultCredentialWarningDays 对齐。
 */
export function evaluateCredentialExpiry(expiresAt?: string | null, now: Date = new Date(), warningDays = 14): CredentialExpiryDescription {
  if (!expiresAt || !normalized(expiresAt)) {
    return { state: 'no-expiry', label: '未登记到期时间', tone: 'neutral', warn: false, hint: '没有到期时间：需要确认是否为长期凭证或未采集' };
  }
  const expires = new Date(expiresAt);
  if (Number.isNaN(expires.getTime())) {
    return { state: 'unknown', label: '到期时间无法解析', tone: 'pending', warn: true, hint: `到期时间「${expiresAt}」不是合法日期` };
  }
  const window = Number.isFinite(warningDays) && warningDays > 0 ? Math.floor(warningDays) : 14;
  const remaining = expires.getTime() - now.getTime();
  const days = Math.floor(remaining / 86_400_000);
  if (remaining <= 0) {
    return { state: 'expired', label: '已过期', tone: 'danger', daysUntilExpiry: days, warn: true, hint: '凭证已经过期：访问可能立即失败' };
  }
  if (days <= window) {
    return {
      state: 'expiring',
      label: days <= 0 ? '即将到期 · 不足 1 天' : `即将到期 · 剩余 ${days} 天`,
      tone: 'warning',
      daysUntilExpiry: days,
      warn: true,
      hint: `到期时间在 ${window} 天预警窗口内，需要安排轮换`,
    };
  }
  return {
    state: 'healthy',
    label: `剩余 ${days} 天`,
    tone: 'positive',
    daysUntilExpiry: days,
    warn: false,
    hint: `剩余时间超过 ${window} 天预警窗口`,
  };
}

/** 来源 IP 策略文案。 */
export function describeSourceIPPolicy(policy?: string | null): string {
  switch (normalized(policy)) {
    case 'allowlist':
      return '来源 IP 允许列表';
    case 'any':
      return '任意来源';
    case 'not-collected':
      return '来源策略未采集';
    default:
      return '未知来源策略';
  }
}

export interface NetworkRiskDescription {
  level: 'low' | 'medium' | 'high' | 'unknown';
  label: string;
  tone: AccessTone;
  reasons: string[];
  text: string;
}

/** 网络策略风险评估；未采集不能当作低风险。 */
export function summarizeNetworkRisk(boundary?: AccessNetworkBoundary | null): NetworkRiskDescription {
  const policy = normalized(boundary?.sourceIPPolicy);
  if (!boundary) {
    return { level: 'unknown', label: '未采集', tone: 'pending', reasons: ['网络边界未采集，不能据此判断风险'], text: '网络边界未采集' };
  }
  if (policy !== 'allowlist' && policy !== 'any') {
    const reasons = ['来源 IP 策略未采集或未知：不能据此判断低风险'];
    if (boundary.privateLink !== true) reasons.push('未启用私网连接');
    return { level: 'unknown', label: '未采集', tone: 'pending', reasons, text: reasons.join('；') };
  }
  const reasons: string[] = [];
  let score = 0;
  if (policy === 'any') {
    score += 2;
    reasons.push('来源 IP 策略为任意地址，未限制访问来源');
  } else if (!Array.isArray(boundary.allowedCIDRs) || boundary.allowedCIDRs.length === 0) {
    score += 1;
    reasons.push('来源 IP 策略声明为允许列表，但没有登记任何 CIDR');
  }
  if (boundary.privateLink !== true) {
    score += 1;
    reasons.push('未启用私网连接，访问可能经过公网路径');
  }
  if (score >= 2) {
    return { level: 'high', label: '高风险', tone: 'danger', reasons, text: reasons.join('；') };
  }
  if (score === 1) {
    return { level: 'medium', label: '中风险', tone: 'warning', reasons, text: reasons.join('；') };
  }
  return {
    level: 'low',
    label: '低风险',
    tone: 'positive',
    reasons: reasons.length ? reasons : ['已启用私网连接，且来源 IP 限制在允许 CIDR 内'],
    text: '已启用私网连接，且来源 IP 限制在允许 CIDR 内',
  };
}

/* ---------------------------------------------------------------------------
 * 访问意图 vs 实际权限
 * ------------------------------------------------------------------------- */

export function describeAccessIntent(intent?: string | null): { label: string; tone: AccessTone; hint: string } {
  switch (normalized(intent)) {
    case 'read-only':
      return { label: '只读意图', tone: 'info', hint: '只代表希望只读访问，不代表远端已强制只读' };
    case 'read-write':
      return { label: '读写意图', tone: 'info', hint: '本地定义允许读写，远端是否授予仍需验证' };
    case 'unverified':
      return { label: '访问意图未验证', tone: 'pending', hint: '连接只有部署定义，没有可核查的访问模式' };
    default:
      return { label: '访问意图未采集', tone: 'pending', hint: '没有访问意图：不能当作只读或读写' };
  }
}

export function describeEffectiveAccessMode(mode?: string | null): { label: string; tone: AccessTone; hint: string } {
  switch (normalized(mode)) {
    case 'read-only':
      return { label: '实际只读', tone: 'positive', hint: '远端授权清单显示只授予读取权限' };
    case 'read-write':
      return { label: '实际可读写', tone: 'warning', hint: '远端授权清单包含写入权限' };
    case 'not-collected':
      return { label: '实际权限未采集', tone: 'pending', hint: '没有远端授权清单，无法判断实际生效权限' };
    default:
      return { label: '实际权限未采集', tone: 'pending', hint: '未知的实际访问模式，不能按只读展示' };
  }
}

export interface ConsistencyDescription {
  label: string;
  tone: AccessTone;
  hint: string;
  verified: boolean;
}

/** 意图与实际权限一致性文案：unverified 必须与一致 / 不一致区分。 */
export function describeConsistency(consistency?: string | null): ConsistencyDescription {
  switch (normalized(consistency)) {
    case 'consistent':
      return { label: '意图与实际一致', tone: 'positive', hint: '远端实际生效权限与本地访问意图一致', verified: true };
    case 'inconsistent':
      return { label: '意图与实际不一致', tone: 'danger', hint: '本地意图没有在远端强制：不能按意图推断实际权限', verified: true };
    case 'unverified':
      return { label: '无法验证', tone: 'pending', hint: '没有远端授权证据，既不能说一致，也不能说安全', verified: false };
    default:
      return { label: '一致性未采集', tone: 'pending', hint: '没有一致性判定结果', verified: false };
  }
}

export interface ConnectionAccessOverview {
  intent: AccessIntent | string;
  effective: AccessEffectiveAccess | null;
  consistency: AccessConsistency | string;
  text: string;
  tone: AccessTone;
  verified: boolean;
}

/** 连接访问摘要的一行文案，用于检查器小块与页签提示。 */
export function summarizeConnectionAccess(summary?: { intent?: string | null; effective?: AccessEffectiveAccess | null; consistency?: string | null } | null): ConnectionAccessOverview {
  const intent = describeAccessIntent(summary?.intent);
  const effective = describeEffectiveAccessMode(summary?.effective?.mode);
  const consistency = describeConsistency(summary?.consistency);
  return {
    intent: summary?.intent ?? '',
    effective: summary?.effective ?? null,
    consistency: summary?.consistency ?? '',
    text: `${intent.label} → ${effective.label} · ${consistency.label}`,
    tone: consistency.tone,
    verified: consistency.verified,
  };
}

/* ---------------------------------------------------------------------------
 * 访问记录与权限变更
 * ------------------------------------------------------------------------- */

/** 结果规模格式化；null / 非法值显示未采集，不能显示 0 行。 */
export function formatAccessResultRows(rows?: number | null): string {
  if (typeof rows !== 'number' || !Number.isFinite(rows) || rows < 0) return '未采集';
  return `${Math.round(rows).toLocaleString('zh-CN')} 行`;
}

export function describeAccessAction(action?: string | null): string {
  switch (normalized(action)) {
    case 'select':
      return '查询';
    case 'export':
      return '导出';
    default:
      return '未知动作';
  }
}

export interface AccessOutcomeDescription {
  label: string;
  tone: AccessTone;
  hint: string;
  denied: boolean;
}

/** 访问结果文案：denied 必须带拒绝原因，允许不能冒充「没有拒绝原因」。 */
export function describeAccessOutcome(record?: Pick<AccessRecord, 'outcome' | 'denialReason'> | null): AccessOutcomeDescription {
  if (!record) return { label: '未采集', tone: 'pending', hint: '没有访问结果', denied: false };
  const outcome = normalized(record.outcome);
  if (outcome === 'denied') {
    return {
      label: '已拒绝',
      tone: 'danger',
      hint: normalized(record.denialReason) || '拒绝原因未采集',
      denied: true,
    };
  }
  if (outcome === 'allowed') {
    return { label: '已允许', tone: 'positive', hint: '访问成功', denied: false };
  }
  return { label: '未知结果', tone: 'pending', hint: '访问结果枚举未知，不能当作允许', denied: false };
}

export function describePermissionChangeType(type?: string | null): string {
  switch (normalized(type)) {
    case 'grant':
      return '授予';
    case 'revoke':
      return '撤销';
    case 'deny':
      return '显式拒绝';
    case 'revoke-deny':
      return '撤销显式拒绝';
    case 'modify':
      return '修改';
    default:
      return '未知变更类型';
  }
}

export interface PermissionChangeDiff {
  added: string[];
  removed: string[];
  unchanged: string[];
  text: string;
}

/** 变更前后差异：新增与移除分开列出，空集合显示「无变化」。 */
export function diffPermissionChange(change?: Pick<AccessPermissionChange, 'before' | 'after'> | null): PermissionChangeDiff {
  const before = new Set(change?.before ?? []);
  const after = new Set(change?.after ?? []);
  const privileges: AccessPrivilege[] = ['select', 'insert', 'update', 'delete', 'create', 'drop', 'alter', 'all'];
  const added: string[] = [];
  const removed: string[] = [];
  const unchanged: string[] = [];
  for (const privilege of privileges) {
    const inBefore = before.has(privilege);
    const inAfter = after.has(privilege);
    if (inAfter && !inBefore) added.push(privilege);
    else if (inBefore && !inAfter) removed.push(privilege);
    else if (inBefore && inAfter) unchanged.push(privilege);
  }
  const parts: string[] = [];
  if (added.length) parts.push(`新增 ${added.map((item) => item.toUpperCase()).join('、')}`);
  if (removed.length) parts.push(`移除 ${removed.map((item) => item.toUpperCase()).join('、')}`);
  if (!parts.length) parts.push(unchanged.length ? `权限未变化：${unchanged.map((item) => item.toUpperCase()).join('、')}` : '前后均为空');
  return { added, removed, unchanged, text: parts.join('；') };
}

/** 访问记录结果规模与数量摘要。 */
export function summarizeAccessRecords(records?: AccessRecord[] | null): { total: number; denied: number; text: string } {
  if (!records || records.length === 0) return { total: 0, denied: 0, text: '访问记录未采集' };
  let denied = 0;
  for (const record of records) {
    if (normalized(record.outcome) === 'denied') denied += 1;
  }
  return {
    total: records.length,
    denied,
    text: denied > 0 ? `${records.length} 条访问记录 · ${denied} 条被拒绝` : `${records.length} 条访问记录 · 全部允许`,
  };
}

/** 用于分类表格的置信度等级，直接复用阈值判定。 */
export function describeClassification(classification: AccessSensitiveClassification, threshold?: number | null): SensitivityLevelDescription {
  return describeSensitivityLevel(classification.confidence, threshold ?? 0.7);
}
