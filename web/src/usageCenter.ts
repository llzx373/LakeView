import type {
  DeprecationRequest,
  DeprecationState,
  DeprecationStatus,
  DownstreamConsumers,
  RiskAsset,
  RiskLevel,
  RiskType,
  SharingIntent,
  SharingObject,
  SharingRefreshState,
  SharingScope,
  TopConsumer,
  UsagePeak,
  UsageSummary,
  UsageTrend,
} from './types';
import type { RunTone } from './pipelineRuns.ts';

/**
 * 步骤 20 · 数据使用热度、消费者与共享关系的纯函数与文案。
 *
 * 原则：
 *  - 未知枚举、缺失值与空字符串一律显式说明，绝不回落到「健康」「无风险」或「无消费者」；
 *  - 未采集不等于 0：结果为 null / 缺失时显示「未采集」，只有已采集的空集合才显示 0；
 *  - 只读意图不等于共享已受限：意图文案必须与「实际权限」分开；
 *  - 通知与弃用只登记申请：所有申请文案必须写明「未执行 / 未发送通知 / 未改变状态」；
 *  - 长期无读取阈值必须随文案披露，不能只给「长期」两个字。
 */

export type UsageTone = RunTone;

function normalized(value?: string | null): string {
  return typeof value === 'string' ? value.trim() : '';
}

function finiteNumber(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value);
}

/* ---------------------------------------------------------------------------
 * 数值与时间格式化
 * ------------------------------------------------------------------------- */

/** 访问次数；null / 非数值是未采集，0 是已采集的零访问。 */
export function formatUsageCount(value?: number | null): string {
  if (!finiteNumber(value)) return '未采集';
  return `${new Intl.NumberFormat('zh-CN').format(Math.round(value))} 次`;
}

/** 字节数；null 是未采集，0 是已采集的 0 字节。 */
export function formatUsageBytes(value?: number | null): string {
  if (!finiteNumber(value) || value < 0) return '未采集';
  if (value === 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB'];
  let size = value;
  let unit = 0;
  while (size >= 1024 && unit < units.length - 1) {
    size /= 1024;
    unit += 1;
  }
  const digits = size >= 100 ? 0 : 2;
  return `${size.toFixed(digits)} ${units[unit]}`;
}

/** 行数；null 是未采集（不能当 0 行）。 */
export function formatUsageRows(value?: number | null): string {
  if (!finiteNumber(value) || value < 0) return '未采集';
  if (value === 0) return '0 行';
  if (value >= 1e8) return `${formatScaled(value / 1e8)} 亿行`;
  if (value >= 1e4) return `${formatScaled(value / 1e4)} 万行`;
  return `${new Intl.NumberFormat('zh-CN').format(Math.round(value))} 行`;
}

function formatScaled(value: number): string {
  return new Intl.NumberFormat('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 2 }).format(value);
}

/** 时间戳；空值显示未采集，无法解析时原样说明。 */
export function formatUsageTimestamp(iso?: string | null): string {
  const value = normalized(iso);
  if (!value) return '未采集';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return '时间无法解析';
  const pad = (part: number) => String(part).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

/* ---------------------------------------------------------------------------
 * 热度摘要、趋势与高峰时段
 * ------------------------------------------------------------------------- */

export interface UsageSummaryDescription {
  available: boolean;
  queriesText: string;
  usersText: string;
  lastAccessText: string;
  readText: string;
  writeText: string;
  rowsText: string;
  zeroAccess: boolean;
  text: string;
  hint: string;
}

export function describeUsageSummary(summary?: UsageSummary | null): UsageSummaryDescription {
  if (!summary) {
    return {
      available: false,
      queriesText: '未采集',
      usersText: '未采集',
      lastAccessText: '未采集',
      readText: '未采集',
      writeText: '未采集',
      rowsText: '未采集',
      zeroAccess: false,
      text: '访问热度未采集',
      hint: '未采集不等于零访问：不能据此判断资产可以下线，也不能当作没有消费者。',
    };
  }
  const zeroAccess = finiteNumber(summary.queryCount) && summary.queryCount === 0;
  const queriesText = formatUsageCount(summary.queryCount);
  const usersText = finiteNumber(summary.uniqueUserCount)
    ? `${new Intl.NumberFormat('zh-CN').format(Math.round(summary.uniqueUserCount))} 名独立用户`
    : '独立用户未采集';
  const lastAccessText = formatUsageTimestamp(summary.lastAccessedAt);
  return {
    available: true,
    queriesText,
    usersText,
    lastAccessText,
    readText: formatUsageBytes(summary.readBytes),
    writeText: formatUsageBytes(summary.writtenBytes),
    rowsText: formatUsageRows(summary.readRows),
    zeroAccess,
    text: `${queriesText} · ${usersText} · 最近访问 ${lastAccessText}`,
    hint: zeroAccess
      ? '已采集：统计窗口内没有访问；这不等于资产可以下线，仍需检查共享订阅与外部消费者。'
      : '查询次数包含全部消费者；Top 消费者只列前 N 名，计数之和不等于总数。',
  };
}

export interface UsageTrendDescription {
  available: boolean;
  pointCount: number;
  totalText: string;
  intervalText: string;
  coverageText: string;
  windowText: string;
  text: string;
}

export function describeUsageTrend(trend?: UsageTrend | null): UsageTrendDescription {
  if (!trend) {
    return {
      available: false,
      pointCount: 0,
      totalText: '未采集',
      intervalText: '采样间隔未采集',
      coverageText: '覆盖范围未采集',
      windowText: '未采集',
      text: '查询趋势未采集',
    };
  }
  const points = Array.isArray(trend.points) ? trend.points : [];
  const pointCount = finiteNumber(trend.pointCount) ? trend.pointCount : points.length;
  const total = finiteNumber(trend.totalQueryCount)
    ? trend.totalQueryCount
    : points.reduce((sum, point) => sum + (finiteNumber(point.queryCount) ? point.queryCount : 0), 0);
  const intervalText = normalized(trend.samplingInterval) || '采样间隔未采集';
  const coverageText = normalized(trend.coverage) || '覆盖范围未采集';
  const windowText = normalized(trend.window) || '窗口未采集';
  const totalText = `共 ${formatUsageCount(total)}`;
  return {
    available: true,
    pointCount,
    totalText,
    intervalText,
    coverageText,
    windowText,
    text: pointCount > 0
      ? `${coverageText} · ${intervalText} · ${totalText}`
      : '已采集但没有可用趋势窗口：不能把空趋势当作 0 次查询。',
  };
}

export interface UsagePeakDescription {
  available: boolean;
  hasData: boolean;
  peakText: string;
  windowText: string;
  text: string;
}

export function describeUsagePeak(peak?: UsagePeak | null): UsagePeakDescription {
  if (!peak) {
    return { available: false, hasData: false, peakText: '高峰期未采集', windowText: '未采集', text: '高峰时段未采集' };
  }
  const hours = Array.isArray(peak.hours) ? peak.hours : [];
  const peakHour = finiteNumber(peak.peakHour) && peak.peakHour >= 0 && peak.peakHour <= 23 ? peak.peakHour : null;
  const peakCount = finiteNumber(peak.peakQueryCount) ? peak.peakQueryCount : 0;
  const windowText = normalized(peak.window) || '窗口未采集';
  if (peakHour === null || peakCount <= 0) {
    return {
      available: true,
      hasData: false,
      peakText: '没有可用访问高峰',
      windowText,
      text: `没有可用访问高峰（不是 0 点）· ${windowText}`,
    };
  }
  const label = normalized(hours.find((hour) => hour.hour === peakHour)?.label) || `${String(peakHour).padStart(2, '0')}:00`;
  const peakText = `${label} · ${formatUsageCount(peakCount)}`;
  return {
    available: true,
    hasData: true,
    peakText,
    windowText,
    text: `高峰 ${peakText} · ${windowText}`,
  };
}

/* ---------------------------------------------------------------------------
 * 消费者
 * ------------------------------------------------------------------------- */

export interface ConsumerKindDescription {
  label: string;
  tone: UsageTone;
  hint: string;
}

const CONSUMER_KIND_DESCRIPTIONS: Record<string, ConsumerKindDescription> = {
  user: { label: '用户', tone: 'info', hint: '以个人身份直接读取' },
  role: { label: '角色', tone: 'info', hint: '通过角色继承读取，实际权限以权限页签为准' },
  query: { label: '查询', tone: 'neutral', hint: '由查询任务或调度器发起' },
  dashboard: { label: '仪表盘', tone: 'neutral', hint: '看板刷新或打开时读取' },
  application: { label: '应用', tone: 'info', hint: '外部系统或服务账号读取' },
};

export function describeUsageConsumerKind(kind?: string | null): ConsumerKindDescription {
  const value = normalized(kind);
  if (value && Object.prototype.hasOwnProperty.call(CONSUMER_KIND_DESCRIPTIONS, value)) {
    return CONSUMER_KIND_DESCRIPTIONS[value];
  }
  return {
    label: '未知类型',
    tone: 'pending',
    hint: value ? `未知消费者类型「${value}」，不能按用户或应用展示` : '消费者类型未采集',
  };
}

export interface TopConsumerDescription {
  kindLabel: string;
  kindTone: UsageTone;
  countText: string;
  lastAccessText: string;
  resultRowsText: string;
  text: string;
}

export function describeTopConsumer(consumer?: TopConsumer | null): TopConsumerDescription {
  if (!consumer) {
    return {
      kindLabel: '未采集',
      kindTone: 'pending',
      countText: '未采集',
      lastAccessText: '未采集',
      resultRowsText: '未采集',
      text: '消费者未采集',
    };
  }
  const kind = describeUsageConsumerKind(consumer.kind);
  const countText = formatUsageCount(consumer.queryCount);
  const lastAccessText = formatUsageTimestamp(consumer.lastAccessedAt);
  const resultRowsText = consumer.resultRows === null || consumer.resultRows === undefined
    ? '结果规模未采集'
    : formatUsageRows(consumer.resultRows);
  const name = normalized(consumer.name) || '名称未采集';
  return {
    kindLabel: kind.label,
    kindTone: kind.tone,
    countText,
    lastAccessText,
    resultRowsText,
    text: `${kind.label} · ${name} · ${countText}`,
  };
}

/* ---------------------------------------------------------------------------
 * 上下游
 * ------------------------------------------------------------------------- */

export interface UpstreamDescription {
  roleText: string;
  kindText: string;
  lastSeenText: string;
}

export function describeUpstreamDependency(item?: { role?: string | null; kind?: string | null; lastSeenAt?: string | null } | null): UpstreamDescription {
  const role = normalized(item?.role);
  const roleText = role === 'writer' ? '写入方' : role === 'source' ? '外部来源' : role ? `未知角色「${role}」` : '角色未采集';
  const kind = normalized(item?.kind);
  const kindText = kind === 'pipeline'
    ? 'Pipeline'
    : kind === 'query'
      ? '查询任务'
      : kind === 'procedure'
        ? '存储过程'
        : kind === 'sql'
          ? 'SQL 定义'
          : kind === 'external-source'
            ? '外部系统'
            : kind || '类型未采集';
  return { roleText, kindText, lastSeenText: formatUsageTimestamp(item?.lastSeenAt) };
}

export interface DownstreamDescription {
  available: boolean;
  teamText: string;
  maskedText: string;
  totalText: string;
  text: string;
}

export function describeDownstreamConsumers(downstream?: DownstreamConsumers | null): DownstreamDescription {
  if (!downstream) {
    return {
      available: false,
      teamText: '下游团队未采集',
      maskedText: '遮罩下游未采集',
      totalText: '未采集',
      text: '下游消费团队未采集',
    };
  }
  const teams = Array.isArray(downstream.teams) ? downstream.teams : [];
  const teamCount = teams.length;
  const total = finiteNumber(downstream.totalAssetCount) ? downstream.totalAssetCount : 0;
  const masked = finiteNumber(downstream.maskedCount) ? downstream.maskedCount : 0;
  return {
    available: downstream.state === 'collected',
    teamText: teamCount > 0 ? `${teamCount} 个消费团队` : downstream.state === 'empty' ? '没有直接下游' : '下游团队未采集',
    maskedText: masked > 0 ? `${masked} 个权限受限下游` : '没有权限受限下游',
    totalText: `${finiteNumber(total) ? total : 0} 个资产`,
    text: teamCount > 0
      ? `${teamCount} 个团队 · ${total} 个直接下游${masked > 0 ? ` · ${masked} 个权限受限` : ''}`
      : '没有可展示的直接下游：未采集不等于没有消费者，多跳影响请查看血缘页签。',
  };
}

/* ---------------------------------------------------------------------------
 * 共享
 * ------------------------------------------------------------------------- */

export interface SharingKindDescription {
  label: string;
  tone: UsageTone;
  hint: string;
}

const SHARING_KIND_DESCRIPTIONS: Record<string, SharingKindDescription> = {
  'internal-listing': { label: '内部数据产品清单', tone: 'info', hint: '组织内数据产品清单，订阅者仍在组织内' },
  marketplace: { label: 'Marketplace Listing', tone: 'info', hint: '对外 Marketplace 列表，刷新与订阅状态独立' },
  'external-subscriber': { label: '外部订阅', tone: 'warning', hint: '外部账户或组织直接订阅，需要关注范围与权限' },
};

export function describeSharingObjectKind(kind?: string | null): SharingKindDescription {
  const value = normalized(kind);
  if (value && Object.prototype.hasOwnProperty.call(SHARING_KIND_DESCRIPTIONS, value)) {
    return SHARING_KIND_DESCRIPTIONS[value];
  }
  return {
    label: '未知共享类型',
    tone: 'pending',
    hint: value ? `未知共享对象类型「${value}」` : '共享对象类型未采集',
  };
}

const SHARING_SCOPE_LABELS: Record<string, string> = {
  organization: '组织内',
  'cross-account': '跨账户',
  'cross-organization': '跨组织',
};

export function describeSharingScope(scope?: SharingScope | string | null): string {
  const value = normalized(scope);
  if (value && Object.prototype.hasOwnProperty.call(SHARING_SCOPE_LABELS, value)) return SHARING_SCOPE_LABELS[value];
  return value ? `未知范围「${value}」` : '共享范围未采集';
}

const SHARING_INTENT_LABELS: Record<string, { label: string; hint: string }> = {
  'read-only': { label: '只读意图', hint: '只读意图不等于远端已强制只读，实际权限以权限与访问页签为准' },
  'read-write': { label: '读写意图', hint: '读写意图需要确认远端授权与写入责任方' },
};

export function describeSharingIntent(intent?: SharingIntent | string | null): { label: string; hint: string } {
  const value = normalized(intent);
  if (value && Object.prototype.hasOwnProperty.call(SHARING_INTENT_LABELS, value)) return SHARING_INTENT_LABELS[value];
  return { label: value ? `未知意图「${value}」` : '权限意图未采集', hint: '没有意图记录不等于没有权限' };
}

const SHARING_REFRESH_DESCRIPTIONS: Record<string, { label: string; tone: UsageTone; hint: string }> = {
  synced: { label: '已同步', tone: 'positive', hint: '最近一次刷新成功；仍需确认订阅者是否拉取' },
  pending: { label: '等待同步', tone: 'pending', hint: '刷新已排队，订阅者当前可能仍是旧版本' },
  failed: { label: '刷新失败', tone: 'danger', hint: '刷新失败不等于订阅中断，订阅者可能仍访问旧版本' },
  'not-configured': { label: '未配置刷新', tone: 'warning', hint: '已确认没有刷新调度，不是采集失败' },
  'not-collected': { label: '未采集', tone: 'pending', hint: '尚未采集刷新结果，不等于没有共享对象' },
};

export function describeSharingRefreshState(state?: SharingRefreshState | string | null): { label: string; tone: UsageTone; hint: string } {
  const value = normalized(state);
  if (value && Object.prototype.hasOwnProperty.call(SHARING_REFRESH_DESCRIPTIONS, value)) {
    return SHARING_REFRESH_DESCRIPTIONS[value];
  }
  return {
    label: '未知刷新状态',
    tone: 'pending',
    hint: value ? `未知刷新状态「${value}」，不能当作已同步` : '刷新状态未采集',
  };
}

const SUBSCRIBER_STATUS_LABELS: Record<string, string> = {
  active: '活跃',
  pending: '待审批',
  suspended: '已暂停',
};

export function describeSharingSubscriberStatus(status?: string | null): string {
  const value = normalized(status);
  if (value && Object.prototype.hasOwnProperty.call(SUBSCRIBER_STATUS_LABELS, value)) return SUBSCRIBER_STATUS_LABELS[value];
  return value ? `未知状态「${value}」` : '状态未采集';
}

export interface SharingObjectDescription {
  kindLabel: string;
  kindTone: UsageTone;
  scopeText: string;
  intentText: string;
  intentHint: string;
  refreshLabel: string;
  refreshTone: UsageTone;
  refreshHint: string;
  subscriberText: string;
  lastSyncedText: string;
  reasonText: string;
  text: string;
}

export function describeSharingObject(object?: SharingObject | null): SharingObjectDescription {
  if (!object) {
    return {
      kindLabel: '未采集',
      kindTone: 'pending',
      scopeText: '未采集',
      intentText: '未采集',
      intentHint: '没有共享记录不等于没有共享',
      refreshLabel: '未采集',
      refreshTone: 'pending',
      refreshHint: '没有共享记录不等于没有共享',
      subscriberText: '未采集',
      lastSyncedText: '未采集',
      reasonText: '',
      text: '共享对象未采集',
    };
  }
  const kind = describeSharingObjectKind(object.kind);
  const intent = describeSharingIntent(object.intent);
  const refresh = describeSharingRefreshState(object.refreshState);
  const subscribers = Array.isArray(object.subscribers) ? object.subscribers : [];
  const subscriberCount = finiteNumber(object.subscriberCount) ? object.subscriberCount : subscribers.length;
  const active = finiteNumber(object.activeSubscriberCount)
    ? object.activeSubscriberCount
    : subscribers.filter((subscriber) => subscriber.status === 'active').length;
  const notCollected = object.refreshState === 'not-collected';
  const subscriberText = notCollected
    ? '订阅者清单未采集（不等于没有订阅者）'
    : `${subscriberCount} 个订阅者（${active} 活跃）`;
  const lastSyncedText = formatUsageTimestamp(object.lastSyncedAt);
  const reasonText = normalized(object.refreshReason) || (object.refreshState === 'synced' ? '' : '刷新原因未采集');
  return {
    kindLabel: kind.label,
    kindTone: kind.tone,
    scopeText: describeSharingScope(object.scope),
    intentText: intent.label,
    intentHint: intent.hint,
    refreshLabel: refresh.label,
    refreshTone: refresh.tone,
    refreshHint: refresh.hint,
    subscriberText,
    lastSyncedText,
    reasonText,
    text: `${kind.label} · ${describeSharingScope(object.scope)} · ${intent.label} · ${refresh.label}`,
  };
}

/* ---------------------------------------------------------------------------
 * 风险资产
 * ------------------------------------------------------------------------- */

const RISK_TYPE_DESCRIPTIONS: Record<string, { label: string; hint: string }> = {
  'long-unused': { label: '长期无读取', hint: '最近读取时间超过阈值；未采集最近读取时间时不判定' },
  'no-owner': { label: '无 Owner', hint: '使用与共享登记缺少可问责责任人' },
  'no-quality-rules': { label: '无质量规则', hint: '没有任何质量规则；无规则不等于质量合格' },
  'deprecated-with-consumers': { label: '已弃用仍有消费者', hint: '已登记弃用但仍存在消费者或未确认消费者' },
};

export function describeRiskType(type?: RiskType | string | null): { label: string; hint: string } {
  const value = normalized(type);
  if (value && Object.prototype.hasOwnProperty.call(RISK_TYPE_DESCRIPTIONS, value)) return RISK_TYPE_DESCRIPTIONS[value];
  return { label: value ? `未知风险类型「${value}」` : '风险类型未采集', hint: '未知风险类型不能忽略' };
}

export interface RiskTypeSummary {
  count: number;
  labels: string[];
  text: string;
}

export function summarizeRiskTypes(risks?: Array<RiskType | string> | null): RiskTypeSummary {
  const list = Array.isArray(risks) ? risks : [];
  const labels = list.map((risk) => describeRiskType(risk).label);
  if (labels.length === 0) return { count: 0, labels: [], text: '未命中风险类型' };
  return {
    count: labels.length,
    labels,
    text: labels.length > 1 ? `${labels.join(' · ')}（${labels.length} 项风险）` : labels[0],
  };
}

const RISK_LEVEL_DESCRIPTIONS: Record<string, { label: string; tone: UsageTone }> = {
  high: { label: '高风险', tone: 'danger' },
  medium: { label: '中风险', tone: 'warning' },
  low: { label: '低风险', tone: 'neutral' },
};

export function describeRiskLevel(level?: RiskLevel | string | null): { label: string; tone: UsageTone } {
  const value = normalized(level);
  if (value && Object.prototype.hasOwnProperty.call(RISK_LEVEL_DESCRIPTIONS, value)) return RISK_LEVEL_DESCRIPTIONS[value];
  return { label: value ? `未知等级「${value}」` : '风险等级未采集', tone: 'pending' };
}

export interface RiskAssetDescription {
  available: boolean;
  riskText: string;
  riskCount: number;
  severityLabel: string;
  severityTone: UsageTone;
  ownerText: string;
  qualityText: string;
  lastReadText: string;
  sharingText: string;
  text: string;
}

export function summarizeRiskAsset(risk?: RiskAsset | null): RiskAssetDescription {
  if (!risk) {
    return {
      available: false,
      riskText: '风险未采集',
      riskCount: 0,
      severityLabel: '未采集',
      severityTone: 'pending',
      ownerText: 'Owner 未采集',
      qualityText: '质量规则未采集',
      lastReadText: '最近读取时间未采集',
      sharingText: '共享未采集',
      text: '风险资产未采集',
    };
  }
  const risks = summarizeRiskTypes(risk.risks);
  const severity = describeRiskLevel(risk.severity);
  const threshold = finiteNumber(risk.unusedThresholdDays) ? risk.unusedThresholdDays : null;
  const ownerText = risk.ownerMissing
    ? 'Owner 缺失（使用治理责任人未登记）'
    : normalized(risk.owner) || 'Owner 未采集';
  const qualityText = risk.hasQualityRules
    ? `${risk.qualityRuleCount} 条质量规则（${risk.enabledQualityRuleCount} 启用）`
    : '没有任何质量规则';
  const lastReadText = risk.lastReadAt
    ? `${formatUsageTimestamp(risk.lastReadAt)} · ${finiteNumber(risk.idleDays) ? risk.idleDays : 0} 天前${risk.longUnused && threshold !== null ? `（超过 ${threshold} 天阈值）` : ''}`
    : '最近读取时间未采集（不能判定长期无读取）';
  const sharingText = `${finiteNumber(risk.sharingObjectCount) ? risk.sharingObjectCount : 0} 个共享对象 · ${finiteNumber(risk.activeSubscriberCount) ? risk.activeSubscriberCount : 0} 个活跃订阅者`;
  return {
    available: true,
    riskText: risks.text,
    riskCount: risks.count,
    severityLabel: severity.label,
    severityTone: severity.tone,
    ownerText,
    qualityText,
    lastReadText,
    sharingText,
    text: `${severity.label} · ${risks.text}`,
  };
}

/* ---------------------------------------------------------------------------
 * 弃用流程与申请
 * ------------------------------------------------------------------------- */

const DEPRECATION_STATUS_DESCRIPTIONS: Record<string, { label: string; tone: UsageTone; hint: string }> = {
  active: { label: '未登记弃用', tone: 'neutral', hint: '没有弃用日期与消费者通知记录' },
  'notice-sent': { label: '已通知消费者', tone: 'info', hint: '通知已发出，但还没有消费者确认' },
  'awaiting-confirmation': { label: '等待消费者确认', tone: 'warning', hint: '仍有消费者未确认迁移，弃用流程未完成' },
  confirmed: { label: '消费者已全部确认', tone: 'positive', hint: '全部确认，但弃用日期尚未到达' },
  deprecated: { label: '已弃用', tone: 'danger', hint: '弃用日期已到且消费者已全部确认' },
};

export function describeDeprecationStatus(status?: DeprecationStatus | string | null): { label: string; tone: UsageTone; hint: string } {
  const value = normalized(status);
  if (value && Object.prototype.hasOwnProperty.call(DEPRECATION_STATUS_DESCRIPTIONS, value)) {
    return DEPRECATION_STATUS_DESCRIPTIONS[value];
  }
  return {
    label: value ? `未知弃用状态「${value}」` : '弃用状态未采集',
    tone: 'pending',
    hint: '未知状态不能当作未弃用或已弃用',
  };
}

export interface DeprecationDescription {
  available: boolean;
  statusLabel: string;
  statusTone: UsageTone;
  catalogText: string;
  noticeText: string;
  confirmedText: string;
  unconfirmedText: string;
  replacementText: string;
  nextActionText: string;
  text: string;
}

export function summarizeDeprecation(state?: DeprecationState | null): DeprecationDescription {
  if (!state) {
    return {
      available: false,
      statusLabel: '未采集',
      statusTone: 'pending',
      catalogText: '目录弃用信息未采集',
      noticeText: '通知时间未采集',
      confirmedText: '确认状态未采集',
      unconfirmedText: '未确认数量未采集',
      replacementText: '替代资产未采集',
      nextActionText: '下一步动作未采集',
      text: '弃用流程未采集',
    };
  }
  const status = describeDeprecationStatus(state.status);
  const total = Array.isArray(state.consumers) ? state.consumers.length : 0;
  const confirmed = finiteNumber(state.confirmedCount) ? state.confirmedCount : 0;
  const unconfirmed = finiteNumber(state.unconfirmedCount) ? state.unconfirmedCount : Math.max(0, total - confirmed);
  const noticeText = state.noticeSentAt
    ? `消费者通知：${formatUsageTimestamp(state.noticeSentAt)}`
    : '消费者通知：未发送';
  const confirmedText = total > 0 ? `${confirmed} / ${total} 已确认` : '没有登记消费者';
  const unconfirmedText = unconfirmed > 0 ? `${unconfirmed} 名消费者未确认` : total > 0 ? '全部消费者已确认' : '没有未确认消费者';
  const replacementText = normalized(state.replacementAssetId)
    ? `替代资产：${state.replacementAssetId.trim()}`
    : '替代资产未登记';
  const nextAction = normalized(state.nextAction) || '下一步动作未登记';
  const nextActionText = `${nextAction}${state.nextActionExecuted ? '' : '（仅建议，未执行）'}`;
  return {
    available: true,
    statusLabel: status.label,
    statusTone: status.tone,
    catalogText: state.catalogDeprecated ? '目录登记：已弃用' : '目录登记：未弃用',
    noticeText,
    confirmedText,
    unconfirmedText,
    replacementText,
    nextActionText,
    text: `${status.label} · ${confirmedText} · ${unconfirmedText}`,
  };
}

export function describeDeprecationRequestAction(action?: string | null): string {
  const value = normalized(action);
  switch (value) {
    case 'notify-consumers':
      return '通知消费者';
    case 'request-deprecation':
      return '申请弃用';
    default:
      return value ? `未知申请动作「${value}」` : '申请动作未采集';
  }
}

export interface DeprecationRequestDescription {
  available: boolean;
  title: string;
  actionText: string;
  stateText: string;
  executedText: string;
  approvalText: string;
  impactText: string;
  safetyText: string;
  tone: UsageTone;
}

export function summarizeDeprecationRequest(request?: DeprecationRequest | null): DeprecationRequestDescription {
  if (!request) {
    return {
      available: false,
      title: '弃用申请未采集',
      actionText: '未采集',
      stateText: '未采集',
      executedText: '未采集',
      approvalText: '未采集',
      impactText: '影响范围未采集',
      safetyText: '未采集',
      tone: 'pending',
    };
  }
  const actionText = describeDeprecationRequestAction(request.action);
  const title = `${actionText} · ${normalized(request.assetName) || normalized(request.assetId) || '资产未采集'}`;
  const stateText = request.state === 'pending'
    ? '待审批（pending，仅登记）'
    : `状态 ${normalized(request.state) || '未采集'}（本步骤只应出现 pending）`;
  const executedText = request.executed
    ? '已执行（异常：本步骤不应执行任何动作）'
    : '未执行（executed=false）';
  const approvalText = request.requiresApproval ? '需要人工审批' : '未声明需要审批（异常）';
  const impact = request.impact;
  const impactText = impact
    ? `影响 ${finiteNumber(impact.consumerCount) ? impact.consumerCount : 0} 名消费者（${finiteNumber(impact.unconfirmedConsumerCount) ? impact.unconfirmedConsumerCount : 0} 未确认）· ${finiteNumber(impact.downstreamAssetCount) ? impact.downstreamAssetCount : 0} 个直接下游 · ${finiteNumber(impact.sharingObjectCount) ? impact.sharingObjectCount : 0} 个共享对象（${finiteNumber(impact.activeSubscriberCount) ? impact.activeSubscriberCount : 0} 活跃订阅者）`
    : '影响范围未采集';
  return {
    available: true,
    title,
    actionText,
    stateText,
    executedText,
    approvalText,
    impactText,
    safetyText: '仅登记申请：未发送真实通知、未改变共享或弃用状态；审批后仍需独立执行并留下验证证据。',
    tone: request.executed ? 'danger' : 'warning',
  };
}
