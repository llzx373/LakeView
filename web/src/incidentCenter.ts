import type {
  AlertNotification,
  AlertNotificationState,
  AlertNotificationSummary,
  AlertRule,
  AlertSeverity,
  AlertStatus,
  ErrorBudget,
  IncidentAckStatus,
  IncidentEvidenceConfidence,
  IncidentEvidenceLink,
  IncidentMTTR,
  IncidentSeverity,
  IncidentStatus,
  IncidentSummary,
  IncidentTimelineEvent,
  SLI,
  SLIStatus,
} from './types';

/**
 * 告警、事故与 SLO 的纯函数层（步骤 18 / 路线图 5.3.5）。
 *
 * 这里只做「证据 → 可读结论」的翻译，不发请求、不读 DOM：
 *  - SLI 四要素（公式 / 数据来源 / 统计窗口 / 排除条件）缺一即未采集，
 *    即使后端漏标 complete 也在这里再判一次（证据先于结论）；
 *  - burn rate 与预计耗尽时间必须带口径；样本不足、零消耗、已耗尽都不外推；
 *  - 未配置的告警渠道永远显示「渠道未配置」，绝不显示成已送达；
 *  - 事故关联证据固定分成「已关联证据」与「仅同时段、未证实因果」两组；
 *  - MTTR 只在事故已解决且时间线自洽时展示，未解决写「未解决」。
 */

/** Ack 本地登记的固定文案：与 Go 侧 IncidentAckLocalNote 镜像。 */
export const ACK_LOCAL_NOTICE = '本地控制面登记 · 未同步外部告警系统';

/** 关联证据两类的固定标签，与 Go 侧常量镜像。 */
export const EVIDENCE_CONFIRMED_LABEL = '已关联证据';
export const EVIDENCE_TEMPORAL_LABEL = '仅同时段、未证实因果';

/** 事故与 SLO 页签 id；与 observabilityTabs.ts 注册的页签保持一致。 */
export const INCIDENTS_OBSERVABILITY_TAB = 'incidents';
/** 事故页签的深链接参数名。 */
export const INCIDENT_PARAM_KEYS = ['incident', 'istatus', 'iseverity'] as const;

/** SLI 四要素的固定顺序与中文名。 */
export const SLI_ELEMENT_KEYS = ['formula', 'source', 'window', 'exclusions'] as const;
export type SLIElementKey = (typeof SLI_ELEMENT_KEYS)[number];
export const SLI_ELEMENT_LABELS: Record<SLIElementKey, string> = {
  formula: '公式',
  source: '数据来源',
  window: '统计窗口',
  exclusions: '排除条件',
};

/** 页面上使用的语气；与 styles.css 中的 `.incidents-tone-*` 对应。 */
export type IncidentTone = 'positive' | 'warning' | 'critical' | 'pending' | 'neutral';

export const INCIDENT_STATUS_OPTIONS: ReadonlyArray<{ value: IncidentStatus; label: string }> = [
  { value: 'open', label: '待处理' },
  { value: 'acknowledged', label: '已确认' },
  { value: 'mitigating', label: '处理中' },
  { value: 'resolved', label: '已解决' },
];

export const INCIDENT_SEVERITY_OPTIONS: ReadonlyArray<{ value: IncidentSeverity; label: string }> = [
  { value: 'critical', label: '严重' },
  { value: 'major', label: '重大' },
  { value: 'minor', label: '次要' },
  { value: 'warning', label: '提示' },
];

/**
 * 允许登记 Ack 的操作人名单，与 Go 侧 incidentResponders 镜像。
 * 界面只提供这份名单：未知身份不会被写进事故时间线。
 */
export const INCIDENT_RESPONDERS: ReadonlyArray<{ name: string; role: string }> = [
  { name: '李明', role: '交易数据域负责人' },
  { name: '陈然', role: '用户增长域负责人' },
  { name: '周航', role: '供应链域负责人' },
  { name: '何清', role: '财务数据域负责人' },
  { name: '沈悦', role: '客户数据域负责人' },
  { name: '林可', role: '财务域数据管家' },
  { name: '秦溯', role: '平台 SRE 值班' },
];

/** 判断操作人是否在 Ack 名单内。 */
export function isIncidentResponder(name?: string | null): boolean {
  const value = trimmed(name);
  return INCIDENT_RESPONDERS.some((responder) => responder.name === value);
}

function trimmed(value?: string | null): string {
  return typeof value === 'string' ? value.trim() : '';
}

// ---------------------------------------------------------------------------
// SLI
// ---------------------------------------------------------------------------

export interface SLICompleteness {
  complete: boolean;
  missingKeys: SLIElementKey[];
  missingLabels: string[];
  text: string;
  tone: IncidentTone;
}

/**
 * 判定 SLI 四要素是否齐全。空字符串、纯空白与缺失字段都算缺项；
 * 缺项时 text 必须写清缺哪几项，供 DataStatePanel 与卡片标题直接使用。
 *
 * 入参里的 complete 会被忽略并重新计算：即使后端漏标或误标，前端也不展示数字。
 */
export function describeSLICompleteness(sli?: Partial<Pick<SLI, 'formula' | 'source' | 'window' | 'exclusions' | 'complete'>> | null): SLICompleteness {
  const missingKeys = SLI_ELEMENT_KEYS.filter((key) => trimmed(sli?.[key] as string | undefined) === '');
  const missingLabels = missingKeys.map((key) => SLI_ELEMENT_LABELS[key]);
  if (missingKeys.length === 0) {
    return { complete: true, missingKeys, missingLabels, text: '公式、数据来源、统计窗口与排除条件齐全', tone: 'positive' };
  }
  return {
    complete: false,
    missingKeys,
    missingLabels,
    text: `未采集：缺少${missingLabels.join('、')}`,
    tone: 'pending',
  };
}

export interface SLIStatusDescription {
  status: SLIStatus | 'unknown';
  label: string;
  tone: IncidentTone;
  hint: string;
}

const SLI_STATUS_DESCRIPTIONS: Record<SLIStatus, SLIStatusDescription> = {
  met: { status: 'met', label: '达标', tone: 'positive', hint: '当前值与错误预算都在目标内' },
  'at-risk': { status: 'at-risk', label: '预算紧张', tone: 'warning', hint: '当前值可能仍达标，但错误预算剩余不足或正在超速消耗' },
  breached: { status: 'breached', label: '未达标', tone: 'critical', hint: '当前值已经越过目标，需要按事故或行动项处理' },
  'not-collected': { status: 'not-collected', label: '未采集', tone: 'pending', hint: 'SLI 定义不完整或没有采集结果，不能据此判断达标与否' },
};

/** 把 SLI 状态翻译成标签与语气；未知枚举按未采集处理，不猜测。 */
export function describeSLIStatus(status?: string | null): SLIStatusDescription {
  return SLI_STATUS_DESCRIPTIONS[status as SLIStatus] ?? SLI_STATUS_DESCRIPTIONS['not-collected'];
}

/** SLI 当前值与目标的展示文案；未采集时不显示数字。 */
export function describeSLIValue(sli?: Pick<SLI, 'currentValue' | 'target' | 'unit' | 'status'> | null): string {
  const unit = trimmed(sli?.unit);
  const current = typeof sli?.currentValue === 'number' && Number.isFinite(sli.currentValue)
    ? `${sli.currentValue}${unit}`
    : '未采集';
  const target = typeof sli?.target === 'number' && Number.isFinite(sli.target) ? `目标 ${sli.target}${unit}` : '目标未登记';
  return `当前 ${current} / ${target}`;
}

// ---------------------------------------------------------------------------
// 错误预算
// ---------------------------------------------------------------------------

export interface ErrorBudgetNarrative {
  stateLabel: string;
  tone: IncidentTone;
  remainingText: string;
  burnRateText: string;
  exhaustionText: string;
  note: string;
}

function formatNumber(value: number, digits = 2): string {
  if (!Number.isFinite(value)) return '—';
  const rounded = Math.round(value * 10 ** digits) / 10 ** digits;
  return Number.isInteger(rounded) ? String(rounded) : rounded.toFixed(digits).replace(/0+$/, '').replace(/\.$/, '');
}

/** burn rate 文案；空值必须说明原因，不能显示成 0。 */
export function formatBurnRate(budget?: ErrorBudget | null): string {
  if (!budget) return '未采集';
  if (budget.state === 'insufficient-samples') {
    return `样本不足（${budget.availableSamples}/${budget.minSamples}）`;
  }
  if (budget.state === 'not-collected') return '未采集';
  if (typeof budget.burnRate !== 'number' || !Number.isFinite(budget.burnRate)) return '未计算';
  if (budget.burnRate === 0) return '0 · 最近窗口未消耗';
  return `${formatNumber(budget.burnRate)} × 可持续速度`;
}

/**
 * 错误预算的四段文案：剩余、burn rate、预计耗尽时间与口径说明。
 * 预计耗尽时间为空时必须给出原因（零消耗 / 样本不足 / 已耗尽 / 速度可持续），
 * 不允许留空让读者以为「马上耗尽」或「永远安全」。
 */
export function describeErrorBudget(budget?: ErrorBudget | null): ErrorBudgetNarrative {
  if (!budget) {
    return {
      stateLabel: '未采集',
      tone: 'pending',
      remainingText: '剩余未采集',
      burnRateText: '未采集',
      exhaustionText: '没有错误预算数据，不预测耗尽时间',
      note: '该 SLI 没有错误预算记录：未采集不等于预算充足。',
    };
  }
  const percent = typeof budget.remainingPercent === 'number' && Number.isFinite(budget.remainingPercent)
    ? `${formatNumber(budget.remainingPercent, 1)}%`
    : '未计算';
  const remainingText = `剩余 ${percent}（${formatNumber(budget.remaining, 2)} / ${formatNumber(budget.total, 2)}）`;
  const burnRateText = formatBurnRate(budget);
  let exhaustionText: string;
  let tone: IncidentTone = 'positive';
  if (budget.state === 'exhausted') {
    exhaustionText = '预算已耗尽：不再给出预计耗尽时间';
    tone = 'critical';
  } else if (budget.state === 'insufficient-samples') {
    exhaustionText = `样本不足：最近窗口 ${budget.availableSamples} 个采样，少于所需的 ${budget.minSamples} 个，不预测耗尽时间`;
    tone = 'pending';
  } else if (budget.state === 'not-collected' || budget.state === null || budget.state === undefined) {
    exhaustionText = '未采集：不预测耗尽时间';
    tone = 'pending';
  } else if (typeof budget.exhaustionEta === 'string' && trimmed(budget.exhaustionEta) !== '') {
    exhaustionText = `预计 ${formatIncidentTime(budget.exhaustionEta)} 耗尽（线性外推）`;
    tone = 'critical';
  } else if (typeof budget.burnRate === 'number' && budget.burnRate === 0) {
    exhaustionText = '无燃尽风险：最近窗口没有消耗错误预算，因此不给出预计耗尽时间';
  } else if (typeof budget.burnRate === 'number' && budget.burnRate <= 1) {
    exhaustionText = '按最近窗口速度在统计周期内不会耗尽，因此不给出预计耗尽时间';
  } else {
    exhaustionText = '未给出预计耗尽时间（口径未声明）';
    tone = 'warning';
  }
  if (tone === 'positive' && typeof budget.remainingPercent === 'number' && budget.remainingPercent < 25) {
    tone = 'warning';
  }
  return {
    stateLabel: trimmed(budget.stateLabel) || '未知状态',
    tone,
    remainingText,
    burnRateText,
    exhaustionText,
    note: trimmed(budget.note) || '错误预算没有附加说明',
  };
}

// ---------------------------------------------------------------------------
// 告警
// ---------------------------------------------------------------------------

export interface AlertStatusDescription {
  status: AlertStatus | 'unknown';
  label: string;
  tone: IncidentTone;
  hint: string;
}

const ALERT_STATUS_DESCRIPTIONS: Record<AlertStatus, AlertStatusDescription> = {
  firing: { status: 'firing', label: '触发中', tone: 'critical', hint: '条件已满足且超过持续时间，正在告警' },
  pending: { status: 'pending', label: '等待持续', tone: 'pending', hint: '条件已满足，但还没达到 for 持续时间，尚未通知' },
  resolved: { status: 'resolved', label: '已恢复', tone: 'positive', hint: '条件不再满足，告警已恢复' },
  silenced: { status: 'silenced', label: '已抑制', tone: 'warning', hint: '被抑制规则覆盖，期间不会发送通知；原因必须与规则一起展示' },
};

/** 告警状态文案；未知枚举标为未知，不按已恢复处理。 */
export function describeAlertStatus(status?: string | null): AlertStatusDescription {
  return ALERT_STATUS_DESCRIPTIONS[status as AlertStatus] ?? {
    status: 'unknown',
    label: '未知状态',
    tone: 'neutral',
    hint: '接口返回了无法识别的告警状态，不能据此判断是否在告警',
  };
}

export interface AlertSeverityDescription {
  severity: AlertSeverity | 'unknown';
  label: string;
  tone: IncidentTone;
}

const ALERT_SEVERITY_DESCRIPTIONS: Record<AlertSeverity, AlertSeverityDescription> = {
  critical: { severity: 'critical', label: '紧急', tone: 'critical' },
  warning: { severity: 'warning', label: '警告', tone: 'warning' },
  info: { severity: 'info', label: '提示', tone: 'neutral' },
};

/** 告警级别文案；未知枚举标为未知。 */
export function describeAlertSeverity(severity?: string | null): AlertSeverityDescription {
  return ALERT_SEVERITY_DESCRIPTIONS[severity as AlertSeverity] ?? { severity: 'unknown', label: '未知级别', tone: 'neutral' };
}

/** 通知渠道文案。 */
export function describeNotificationChannel(channel?: string | null): string {
  switch (channel) {
    case 'email':
      return '邮件';
    case 'im':
      return 'IM';
    case 'webhook':
      return 'Webhook';
    default:
      return '未知渠道';
  }
}

export interface NotificationStateDescription {
  state: AlertNotificationState | 'unknown';
  label: string;
  tone: IncidentTone;
  note: string;
}

/**
 * 通知送达状态文案。渠道未配置时无论后端写什么状态，都按「渠道未配置」展示：
 * 未配置渠道不可能已送达，这是硬约束。
 */
export function describeNotificationState(notification?: Pick<AlertNotification, 'state' | 'channelConfigured' | 'attempts' | 'failureReason'> | null): NotificationStateDescription {
  if (!notification) {
    return { state: 'unknown', label: '未知状态', tone: 'neutral', note: '没有通知记录' };
  }
  if (!notification.channelConfigured) {
    return {
      state: 'not-configured',
      label: '渠道未配置',
      tone: 'pending',
      note: '该渠道没有配置接收方或 Webhook：通知从未发送，不能显示为已送达。',
    };
  }
  switch (notification.state) {
    case 'delivered':
      return { state: 'delivered', label: '已送达', tone: 'positive', note: '通知已到达接收方。' };
    case 'failed':
      return {
        state: 'failed',
        label: '发送失败',
        tone: 'critical',
        note: trimmed(notification.failureReason) || '通知发送失败，但没有记录失败原因。',
      };
    case 'pending':
      return {
        state: 'pending',
        label: '待发送',
        tone: 'warning',
        note: notification.attempts > 0 ? `已尝试 ${notification.attempts} 次，仍在等待重试。` : '尚未发送：告警可能仍在 pending 或被抑制。',
      };
    case 'not-configured':
      return {
        state: 'not-configured',
        label: '渠道未配置',
        tone: 'pending',
        note: '该渠道没有配置接收方或 Webhook：通知从未发送。',
      };
    default:
      return { state: 'unknown', label: '未知状态', tone: 'neutral', note: '接口返回了无法识别的通知状态。' };
  }
}

/** 统计一条规则的通知状态；空数组得到全 0 且 hasFailure=false。 */
export function summarizeAlertNotifications(items?: AlertNotification[] | null): AlertNotificationSummary {
  const summary: AlertNotificationSummary = { total: 0, delivered: 0, failed: 0, pending: 0, notConfigured: 0, hasFailure: false };
  for (const item of items ?? []) {
    summary.total += 1;
    if (!item.channelConfigured || item.state === 'not-configured') summary.notConfigured += 1;
    else if (item.state === 'delivered') summary.delivered += 1;
    else if (item.state === 'failed') summary.failed += 1;
    else if (item.state === 'pending') summary.pending += 1;
  }
  summary.hasFailure = summary.failed > 0;
  return summary;
}

/** 一句话概括通知结果，用于规则表格的「通知」列。 */
export function describeAlertDelivery(rule?: Pick<AlertRule, 'notifications' | 'status'> | null): string {
  if (!rule || !Array.isArray(rule.notifications) || rule.notifications.length === 0) return '没有登记通知渠道';
  const summary = summarizeAlertNotifications(rule.notifications);
  if (summary.notConfigured === summary.total) return `渠道未配置（${summary.total} 个渠道均未配置）`;
  const parts: string[] = [];
  if (summary.delivered > 0) parts.push(`已送达 ${summary.delivered}`);
  if (summary.failed > 0) parts.push(`失败 ${summary.failed}`);
  if (summary.pending > 0) parts.push(`待发送 ${summary.pending}`);
  if (summary.notConfigured > 0) parts.push(`未配置 ${summary.notConfigured}`);
  return parts.join(' · ');
}

/** 抑制关系文案：说明该规则被谁抑制，或它抑制了谁。 */
export function describeSuppressions(rule?: Pick<AlertRule, 'silencedBy' | 'suppresses'> | null): { silencedByText: string; suppressesText: string } {
  const silencedBy = rule?.silencedBy ?? [];
  const suppresses = rule?.suppresses ?? [];
  return {
    silencedByText: silencedBy.length
      ? silencedBy.map((item) => `${trimmed(item.ruleName) || item.ruleId}：${trimmed(item.reason) || '未写原因'}`).join('；')
      : rule?.silencedBy === undefined ? '未采集' : '未被抑制',
    suppressesText: suppresses.length
      ? suppresses.map((item) => `${trimmed(item.ruleName) || item.ruleId}：${trimmed(item.reason) || '未写原因'}`).join('；')
      : rule?.suppresses === undefined ? '未采集' : '没有抑制其它规则',
  };
}

// ---------------------------------------------------------------------------
// 事故等级与状态
// ---------------------------------------------------------------------------

export interface IncidentSeverityDescription {
  severity: IncidentSeverity | 'unknown';
  label: string;
  tone: IncidentTone;
  rank: number;
}

const INCIDENT_SEVERITY_DESCRIPTIONS: Record<IncidentSeverity, IncidentSeverityDescription> = {
  critical: { severity: 'critical', label: '严重', tone: 'critical', rank: 4 },
  major: { severity: 'major', label: '重大', tone: 'critical', rank: 3 },
  minor: { severity: 'minor', label: '次要', tone: 'warning', rank: 2 },
  warning: { severity: 'warning', label: '提示', tone: 'neutral', rank: 1 },
};

/** 事故等级文案；未知枚举按最低等级与中性语气展示，但不谎称它是已知等级。 */
export function describeIncidentSeverity(severity?: string | null): IncidentSeverityDescription {
  return INCIDENT_SEVERITY_DESCRIPTIONS[severity as IncidentSeverity] ?? { severity: 'unknown', label: '未知等级', tone: 'neutral', rank: 0 };
}

export interface IncidentStatusDescription {
  status: IncidentStatus | 'unknown';
  label: string;
  tone: IncidentTone;
  open: boolean;
  hint: string;
}

const INCIDENT_STATUS_DESCRIPTIONS: Record<IncidentStatus, IncidentStatusDescription> = {
  open: { status: 'open', label: '待处理', tone: 'critical', open: true, hint: '事故已发现但还没有人确认接手' },
  acknowledged: { status: 'acknowledged', label: '已确认', tone: 'warning', open: true, hint: 'Owner 已确认，尚未开始处理' },
  mitigating: { status: 'mitigating', label: '处理中', tone: 'warning', open: true, hint: '正在处理，尚未恢复' },
  resolved: { status: 'resolved', label: '已解决', tone: 'positive', open: false, hint: '事故已恢复并记录解决时间' },
};

/** 事故状态文案；未知枚举按未解决处理，避免把未知状态当成已恢复。 */
export function describeIncidentStatus(status?: string | null): IncidentStatusDescription {
  return INCIDENT_STATUS_DESCRIPTIONS[status as IncidentStatus] ?? {
    status: 'unknown',
    label: '未知状态',
    tone: 'neutral',
    open: true,
    hint: '接口返回了无法识别的事故状态，不能按已解决处理',
  };
}

/** Ack 状态文案；Ack 只存在于本地控制面。 */
export function describeIncidentAck(ack?: { status?: string | null; acknowledged?: boolean; by?: string; at?: string | null; localOnly?: boolean } | null): { label: string; tone: IncidentTone; text: string } {
  if (!ack || (!ack.acknowledged && ack.status !== 'acknowledged')) {
    return { label: '待 Ack', tone: 'critical', text: '尚未 Ack：本地控制面与外部告警系统都没有确认记录' };
  }
  const who = trimmed(ack.by) || '未记录操作人';
  const when = formatIncidentTime(ack.at);
  const suffix = ack.localOnly === false ? '' : ` · ${ACK_LOCAL_NOTICE}`;
  return { label: '已 Ack', tone: 'positive', text: `${who} · ${when}${suffix}` };
}

/** 时间线节点的展示状态：已完成 / 进行中 / 未开始。 */
export function describeTimelineEvent(event?: IncidentTimelineEvent | null): { label: string; state: 'done' | 'current' | 'pending'; timeText: string; actorText: string } {
  if (!event) return { label: '未采集', state: 'pending', timeText: '时间未记录', actorText: '执行人未记录' };
  const state = event.completed ? 'done' : event.at ? 'current' : 'pending';
  return {
    label: trimmed(event.label) || '未知节点',
    state,
    timeText: event.completed || event.at ? formatIncidentTime(event.at) : '尚未发生',
    actorText: trimmed(event.actor) || '执行人未记录',
  };
}

// ---------------------------------------------------------------------------
// MTTR 与复发
// ---------------------------------------------------------------------------

/** 把秒数格式化为「1 小时 20 分钟」；空值、负数与 0 都有明确文案。 */
export function formatMTTRSeconds(seconds?: number | null): string {
  if (seconds === null || seconds === undefined || !Number.isFinite(seconds)) return '未解决';
  if (seconds < 0) return '时间线异常';
  const total = Math.round(seconds);
  if (total === 0) return '小于 1 秒';
  const days = Math.floor(total / 86400);
  const hours = Math.floor((total % 86400) / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const rest = total % 60;
  const parts: string[] = [];
  if (days > 0) parts.push(`${days} 天`);
  if (hours > 0) parts.push(`${hours} 小时`);
  if (minutes > 0) parts.push(`${minutes} 分钟`);
  if (rest > 0 && days === 0 && hours === 0) parts.push(`${rest} 秒`);
  return parts.length ? parts.join(' ') : '小于 1 分钟';
}

/**
 * 事故 MTTR 文案：只有已解决且时间线自洽才展示时长；
 * 未解决固定写「未解决」，不让进行中的时长冒充恢复速度。
 */
export function describeIncidentMTTR(
  incident?: Pick<IncidentSummary, 'status' | 'mttrSeconds'> | null,
  mttr?: IncidentMTTR | null,
): string {
  if (!incident) return '未解决';
  if (incident.status !== 'resolved') return '未解决';
  if (mttr && mttr.state === 'invalid') return '时间线异常';
  if (typeof incident.mttrSeconds === 'number' && Number.isFinite(incident.mttrSeconds)) {
    return formatMTTRSeconds(incident.mttrSeconds);
  }
  if (mttr && mttr.state === 'calculated' && typeof mttr.seconds === 'number') return formatMTTRSeconds(mttr.seconds);
  return '已解决但 MTTR 未采集';
}

export interface RecurrenceNarrative {
  count: number;
  text: string;
  tone: IncidentTone;
}

/** 复发次数文案：>1 次必须标成复发问题；0 表示没有登记过同类事故。 */
export function describeRecurrence(recurrence?: { count?: number | null; lastOccurredAt?: string | null; window?: string } | null): RecurrenceNarrative {
  const count = typeof recurrence?.count === 'number' && Number.isFinite(recurrence.count) ? recurrence.count : 0;
  const window = trimmed(recurrence?.window) || '统计窗口未声明';
  if (count > 1) {
    return { count, text: `复发 ${count} 次 · 最近 ${formatIncidentTime(recurrence?.lastOccurredAt)} · ${window}`, tone: 'warning' };
  }
  if (count === 1) {
    return { count, text: `首次发生 · ${window}`, tone: 'neutral' };
  }
  return { count, text: `没有登记过同类事故 · ${window}`, tone: 'neutral' };
}

// ---------------------------------------------------------------------------
// 关联证据分组
// ---------------------------------------------------------------------------

export interface EvidenceConfidenceDescription {
  confidence: IncidentEvidenceConfidence | 'unknown';
  label: string;
  note: string;
  tone: IncidentTone;
}

/** 因果置信度文案：confirmed 只表示对象级引用可核对，不是因果证明。 */
export function describeEvidenceConfidence(confidence?: string | null): EvidenceConfidenceDescription {
  if (confidence === 'confirmed') {
    return {
      confidence: 'confirmed',
      label: EVIDENCE_CONFIRMED_LABEL,
      note: '存在可核对的对象级引用；引用存在不代表它就是根因。',
      tone: 'positive',
    };
  }
  if (confidence === 'temporal') {
    return {
      confidence: 'temporal',
      label: EVIDENCE_TEMPORAL_LABEL,
      note: '只有时间窗口重合，没有任何对象级关联证据。',
      tone: 'warning',
    };
  }
  return {
    confidence: 'unknown',
    label: '置信度未知',
    note: '接口返回了无法识别的置信度，不能把该关联当作已证实。',
    tone: 'neutral',
  };
}

export interface GroupedIncidentEvidence {
  confirmed: { confidence: 'confirmed'; label: string; note: string; items: IncidentEvidenceLink[] };
  temporal: { confidence: 'temporal'; label: string; note: string; items: IncidentEvidenceLink[] };
  confirmedCount: number;
  temporalCount: number;
}

/**
 * 把关联证据固定分成两组：已关联证据在前，仅同时段在后。
 * 两组始终存在（可能为空），空组表示「这一类没有记录」，而不是未采集。
 * 只有 confidence=confirmed 才进入「已关联证据」；temporal 与无法识别的枚举
 * 都按「未证实」处理，避免把未知置信度说成已关联。
 */
export function groupIncidentEvidenceLinks(links?: IncidentEvidenceLink[] | null): GroupedIncidentEvidence {
  const confirmedItems: IncidentEvidenceLink[] = [];
  const temporalItems: IncidentEvidenceLink[] = [];
  for (const link of links ?? []) {
    if (link.confidence === 'confirmed') confirmedItems.push(link);
    else temporalItems.push(link);
  }
  return {
    confirmed: { confidence: 'confirmed', label: EVIDENCE_CONFIRMED_LABEL, note: describeEvidenceConfidence('confirmed').note, items: confirmedItems },
    temporal: { confidence: 'temporal', label: EVIDENCE_TEMPORAL_LABEL, note: describeEvidenceConfidence('temporal').note, items: temporalItems },
    confirmedCount: confirmedItems.length,
    temporalCount: temporalItems.length,
  };
}

/** 关联证据类型文案。 */
export function describeEvidenceKind(kind?: string | null): string {
  switch (kind) {
    case 'deployment':
      return '部署';
    case 'schema-change':
      return 'Schema 变更';
    case 'capacity-change':
      return '容量变更';
    case 'slow-query':
      return '慢查询';
    case 'failed-run':
      return '失败运行';
    case 'quality-incident':
      return '质量事故';
    default:
      return '未知类型';
  }
}

// ---------------------------------------------------------------------------
// 过滤、深链接与汇总
// ---------------------------------------------------------------------------

export interface IncidentFilters {
  status?: IncidentStatus | '';
  severity?: IncidentSeverity | '';
}

/** 按状态与级别过滤事故；不改变顺序、不伪造记录。 */
export function filterIncidents(items?: IncidentSummary[] | null, filters?: IncidentFilters | null): IncidentSummary[] {
  const status = filters?.status ?? '';
  const severity = filters?.severity ?? '';
  return (items ?? []).filter((item) => (status ? item.status === status : true) && (severity ? item.severity === severity : true));
}

/** 从 URL 查询串读取事故筛选条件；未知值按「不过滤」处理并保留原始参数。 */
export function parseIncidentFilters(search: string): IncidentFilters {
  const params = new URLSearchParams(search);
  const status = trimmed(params.get('istatus'));
  const severity = trimmed(params.get('iseverity'));
  const knownStatus = INCIDENT_STATUS_OPTIONS.some((option) => option.value === status);
  const knownSeverity = INCIDENT_SEVERITY_OPTIONS.some((option) => option.value === severity);
  return {
    status: knownStatus ? (status as IncidentStatus) : '',
    severity: knownSeverity ? (severity as IncidentSeverity) : '',
  };
}

/** 把筛选条件写回查询串（默认值不写入，保持 URL 简洁）。 */
export function buildIncidentFilterParams(filters?: IncidentFilters | null): URLSearchParams {
  const params = new URLSearchParams();
  if (filters?.status) params.set('istatus', filters.status);
  if (filters?.severity) params.set('iseverity', filters.severity);
  return params;
}

/** 过滤结果摘要，用于列表标题与无障碍名称。 */
export function describeIncidentFilterSummary(filters: IncidentFilters | null | undefined, total: number, visible: number): string {
  const statusLabel = INCIDENT_STATUS_OPTIONS.find((option) => option.value === filters?.status)?.label;
  const severityLabel = INCIDENT_SEVERITY_OPTIONS.find((option) => option.value === filters?.severity)?.label;
  const conditions = [statusLabel ? `状态 ${statusLabel}` : '', severityLabel ? `级别 ${severityLabel}` : ''].filter(Boolean);
  const scope = conditions.length ? conditions.join(' · ') : '全部事故';
  return `${scope}：显示 ${visible} / ${total} 起（过滤不会伪造记录，空结果会说明原因）`;
}

export interface IncidentBoardSummary {
  total: number;
  unresolved: number;
  open: number;
  unacknowledged: number;
  resolved: number;
  critical: number;
  resolvedWithMTTR: number;
  averageMTTRSeconds: number | null;
}

/** 汇总事故看板统计；平均 MTTR 只统计已解决且有秒数的事故。 */
export function summarizeIncidentBoard(items?: IncidentSummary[] | null): IncidentBoardSummary {
  const summary: IncidentBoardSummary = {
    total: 0,
    unresolved: 0,
    open: 0,
    unacknowledged: 0,
    resolved: 0,
    critical: 0,
    resolvedWithMTTR: 0,
    averageMTTRSeconds: null,
  };
  let mttrTotal = 0;
  for (const item of items ?? []) {
    summary.total += 1;
    if (item.status === 'resolved') summary.resolved += 1;
    else summary.unresolved += 1;
    if (item.status === 'open') summary.open += 1;
    if (!item.ack?.acknowledged) summary.unacknowledged += 1;
    if (item.severity === 'critical') summary.critical += 1;
    if (item.status === 'resolved' && typeof item.mttrSeconds === 'number' && Number.isFinite(item.mttrSeconds)) {
      summary.resolvedWithMTTR += 1;
      mttrTotal += item.mttrSeconds;
    }
  }
  summary.averageMTTRSeconds = summary.resolvedWithMTTR > 0 ? Math.round(mttrTotal / summary.resolvedWithMTTR) : null;
  return summary;
}

/** 页签提示：只描述未解决事故数量，不推断健康度。 */
export function describeIncidentsTabHint(summary?: { unresolved?: number | null; available?: boolean } | null): string | undefined {
  if (!summary || summary.available === false) return undefined;
  const unresolved = typeof summary.unresolved === 'number' && Number.isFinite(summary.unresolved) ? summary.unresolved : null;
  if (unresolved === null) return undefined;
  if (unresolved <= 0) return '无未解决';
  return `${unresolved} 起未解决`;
}

/** 判断 URL 是否带了事故页签的深链接参数。 */
export function hasIncidentSearchParams(search: string): boolean {
  const params = new URLSearchParams(search);
  return INCIDENT_PARAM_KEYS.some((key) => params.has(key));
}

// ---------------------------------------------------------------------------
// 时间格式化
// ---------------------------------------------------------------------------

/**
 * 绝对时间文案。演示数据没有真实时区，因此统一按 UTC 展示并标注 UTC，
 * 避免在浏览器时区未知时把时间说成用户当地时间。
 */
export function formatIncidentTime(value?: string | null): string {
  if (!value) return '时间未记录';
  const parsed = Date.parse(value);
  if (Number.isNaN(parsed)) return '时间无法解析';
  const date = new Date(parsed);
  const pad = (input: number) => String(input).padStart(2, '0');
  return `${date.getUTCFullYear()}-${pad(date.getUTCMonth() + 1)}-${pad(date.getUTCDate())} ${pad(date.getUTCHours())}:${pad(date.getUTCMinutes())} UTC`;
}

/** 相对时间文案，用于列表中的发现时间；未知时间不得伪装成“刚刚”。 */
export function describeIncidentAge(value?: string | null, now: Date = new Date()): string {
  if (!value) return '时间未记录';
  const parsed = Date.parse(value);
  if (Number.isNaN(parsed)) return '时间无法解析';
  const delta = now.getTime() - parsed;
  if (delta < 0) return '时间晚于当前时钟';
  const minutes = Math.floor(delta / 60000);
  if (minutes < 1) return '刚刚';
  if (minutes < 60) return `${minutes} 分钟前`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours} 小时前`;
  return `${Math.floor(hours / 24)} 天前`;
}

/** 事故详情标题的无障碍名称：等级 + 标题 + 状态。 */
export function describeIncidentHeading(summary?: Pick<IncidentSummary, 'title' | 'severity' | 'status'> | null): string {
  if (!summary) return '未选择事故';
  const severity = describeIncidentSeverity(summary.severity).label;
  const status = describeIncidentStatus(summary.status).label;
  const title = trimmed(summary.title) || '未命名事故';
  return `${severity} · ${title} · ${status}`;
}

/** Ack 状态文案（只读展示用）。 */
export function describeIncidentAckStatus(status?: string | null): { status: IncidentAckStatus | 'unknown'; label: string; tone: IncidentTone } {
  if (status === 'acknowledged') return { status: 'acknowledged', label: '已 Ack', tone: 'positive' };
  if (status === 'pending') return { status: 'pending', label: '待 Ack', tone: 'critical' };
  return { status: 'unknown', label: '未知 Ack 状态', tone: 'neutral' };
}
