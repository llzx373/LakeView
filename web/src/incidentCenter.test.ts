import assert from 'node:assert/strict';
import test from 'node:test';
import {
  ACK_LOCAL_NOTICE,
  EVIDENCE_CONFIRMED_LABEL,
  EVIDENCE_TEMPORAL_LABEL,
  INCIDENT_PARAM_KEYS,
  INCIDENT_RESPONDERS,
  SLI_ELEMENT_LABELS,
  buildIncidentFilterParams,
  describeAlertDelivery,
  describeAlertSeverity,
  describeAlertStatus,
  describeErrorBudget,
  describeEvidenceConfidence,
  describeEvidenceKind,
  describeIncidentAck,
  describeIncidentAckStatus,
  describeIncidentAge,
  describeIncidentFilterSummary,
  describeIncidentHeading,
  describeIncidentMTTR,
  describeIncidentSeverity,
  describeIncidentStatus,
  describeIncidentsTabHint,
  describeNotificationChannel,
  describeNotificationState,
  describeRecurrence,
  describeSLICompleteness,
  describeSLIStatus,
  describeSLIValue,
  describeSuppressions,
  describeTimelineEvent,
  filterIncidents,
  formatBurnRate,
  formatIncidentTime,
  formatMTTRSeconds,
  groupIncidentEvidenceLinks,
  hasIncidentSearchParams,
  isIncidentResponder,
  parseIncidentFilters,
  summarizeAlertNotifications,
  summarizeIncidentBoard,
} from './incidentCenter.ts';
import type {
  AlertNotification,
  ErrorBudget,
  IncidentEvidenceLink,
  IncidentSummary,
  IncidentTimelineEvent,
  SLI,
} from './types.ts';

const evidence = {
  origin: 'demo' as const,
  observedAt: null,
  source: '内置事故演示数据',
  window: '告警与事故语义测试',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

function budget(overrides: Partial<ErrorBudget> = {}): ErrorBudget {
  return {
    state: 'calculated',
    stateLabel: '已计算',
    total: 100,
    consumed: 37.5,
    remaining: 62.5,
    remainingPercent: 62.5,
    burnRate: 0,
    burnRateWindow: '最近 1 小时窗口 · 统计周期 28 天',
    burnRateFormula: 'burnRate = 最近窗口消耗 ÷ (总额 × 窗口 ÷ 周期)',
    exhaustionEta: null,
    exhaustionFormula: '预计耗尽时间 = 当前时间 + 剩余 ÷ 最近窗口速度',
    exhaustionNote: '最近窗口没有消耗错误预算：预计耗尽时间为空。',
    minSamples: 6,
    availableSamples: 48,
    windowUnits: 0,
    note: '最近窗口没有消耗错误预算。',
    evidence,
    ...overrides,
  };
}

function notification(overrides: Partial<AlertNotification> = {}): AlertNotification {
  return {
    id: 'ntf-1',
    channel: 'email',
    channelLabel: '邮件',
    channelConfigured: true,
    target: 'oncall@lakeview.local',
    state: 'delivered',
    stateLabel: '已送达',
    deliveredAt: '2026-12-03T09:20:00Z',
    attempts: 1,
    note: '已送达。',
    evidence,
    ...overrides,
  };
}

function link(overrides: Partial<IncidentEvidenceLink> = {}): IncidentEvidenceLink {
  return {
    id: 'link-1',
    kind: 'deployment',
    kindLabel: '部署',
    refId: 'dep-payment-31',
    title: '支付清结算宽表 v31 部署',
    detail: '事故前 6 小时应用。',
    at: '2026-12-03T03:00:00Z',
    confidence: 'confirmed',
    confidenceLabel: EVIDENCE_CONFIRMED_LABEL,
    confidenceNote: '对象级引用可核对。',
    evidence,
    ...overrides,
  };
}

function incident(overrides: Partial<IncidentSummary> = {}): IncidentSummary {
  return {
    id: 'inc-payment-settlement-lag',
    title: '支付清结算延迟 P95 突破目标',
    severity: 'critical',
    severityLabel: '严重',
    owner: '林可（财务域数据管家）',
    status: 'open',
    statusLabel: '待处理',
    ack: {
      status: 'pending',
      statusLabel: '待 Ack',
      acknowledged: false,
      by: '',
      at: null,
      localOnly: false,
      syncNote: '尚未 Ack。',
    },
    detectedAt: '2026-12-03T08:00:00Z',
    resolvedAt: null,
    mttrSeconds: null,
    mttrDisplay: '未解决',
    affectedAssetCount: 1,
    affectedProductCount: 1,
    affectedConsumerCount: 3,
    confirmedEvidenceCount: 2,
    temporalEvidenceCount: 1,
    recurrenceCount: 2,
    lastOccurredAt: '2026-10-31T08:00:00Z',
    localOnly: false,
    note: '演示事故。',
    evidence,
    ...overrides,
  };
}

function sli(overrides: Partial<SLI> = {}): SLI {
  return {
    id: 'sli-test',
    name: '测试 SLI',
    formula: 'errors ÷ total',
    source: '演示指标源',
    window: '滚动 28 天',
    exclusions: '排除计划维护窗口',
    unit: '%',
    direction: 'higher-is-better',
    directionLabel: '越高越好',
    currentValue: 99.5,
    target: 99.9,
    status: 'met',
    statusLabel: '达标',
    complete: true,
    missingElements: [],
    errorBudget: budget(),
    note: '',
    evidence,
    ...overrides,
  };
}

// ---------------------------------------------------------------------------
// SLI 四要素
// ---------------------------------------------------------------------------

test('SLI 四要素缺一即未采集，并写清缺哪几项', () => {
  const complete = describeSLICompleteness(sli());
  assert.equal(complete.complete, true);
  assert.deepEqual(complete.missingKeys, []);
  assert.equal(complete.tone, 'positive');
  assert.match(complete.text, /齐全/);

  const missingFormula = describeSLICompleteness({ formula: '  ', source: '演示源', window: '滚动 28 天', exclusions: '排除维护' });
  assert.equal(missingFormula.complete, false);
  assert.deepEqual(missingFormula.missingKeys, ['formula']);
  assert.deepEqual(missingFormula.missingLabels, [SLI_ELEMENT_LABELS.formula]);
  assert.equal(missingFormula.tone, 'pending');
  assert.match(missingFormula.text, /未采集/);
  assert.match(missingFormula.text, /公式/);

  const missingTwo = describeSLICompleteness({ formula: '', source: 'x', window: '', exclusions: 'y' });
  assert.deepEqual(missingTwo.missingKeys, ['formula', 'window']);
  assert.match(missingTwo.text, /公式、统计窗口/);

  const empty = describeSLICompleteness({});
  assert.equal(empty.complete, false);
  assert.equal(empty.missingKeys.length, 4);
  assert.deepEqual(empty.missingKeys, ['formula', 'source', 'window', 'exclusions']);

  const nothing = describeSLICompleteness(null);
  assert.equal(nothing.complete, false);
  assert.equal(nothing.missingKeys.length, 4);
  assert.equal(describeSLICompleteness(undefined).complete, false);

  // 后端漏标 complete=true 但公式为空时，前端仍必须按未采集处理。
  const wronglyComplete = describeSLICompleteness({ ...sli(), complete: true, formula: '   ' });
  assert.equal(wronglyComplete.complete, false);
  assert.deepEqual(wronglyComplete.missingKeys, ['formula']);
});

test('Ack 操作人名单与后端白名单一致，未知身份不被接受', () => {
  assert.equal(INCIDENT_RESPONDERS.length, 7);
  assert.deepEqual(INCIDENT_RESPONDERS.map((responder) => responder.name), ['李明', '陈然', '周航', '何清', '沈悦', '林可', '秦溯']);
  assert.equal(isIncidentResponder('林可'), true);
  assert.equal(isIncidentResponder(' 秦溯 '), true);
  assert.equal(isIncidentResponder('陌生人'), false);
  assert.equal(isIncidentResponder(''), false);
  assert.equal(isIncidentResponder(null), false);
});

test('SLI 状态与当前值文案对未知枚举保持保守', () => {
  assert.equal(describeSLIStatus('met').label, '达标');
  assert.equal(describeSLIStatus('at-risk').tone, 'warning');
  assert.equal(describeSLIStatus('breached').tone, 'critical');
  assert.equal(describeSLIStatus('not-collected').label, '未采集');
  // 未知枚举按未采集展示，不猜测成达标。
  assert.equal(describeSLIStatus('mystery').status, 'not-collected');
  assert.equal(describeSLIStatus('mystery').label, '未采集');
  assert.equal(describeSLIStatus(null).status, 'not-collected');
  assert.equal(describeSLIStatus(undefined).label, '未采集');

  assert.equal(describeSLIValue(sli()), '当前 99.5% / 目标 99.9%');
  assert.equal(describeSLIValue(sli({ currentValue: null, status: 'not-collected' })), '当前 未采集 / 目标 99.9%');
  assert.equal(describeSLIValue(sli({ target: null })), '当前 99.5% / 目标未登记');
  assert.equal(describeSLIValue(null), '当前 未采集 / 目标未登记');
});

// ---------------------------------------------------------------------------
// 错误预算
// ---------------------------------------------------------------------------

test('零消耗不预测耗尽时间，并说明没有燃尽风险', () => {
  const narrative = describeErrorBudget(budget());
  assert.equal(narrative.burnRateText, '0 · 最近窗口未消耗');
  assert.match(narrative.exhaustionText, /无燃尽风险/);
  assert.match(narrative.exhaustionText, /不给出预计耗尽时间/);
  assert.equal(narrative.tone, 'positive');
  assert.match(narrative.remainingText, /剩余 62.5%/);
  assert.equal(formatBurnRate(budget()), '0 · 最近窗口未消耗');
  // 与文档同步：0 就是 0，不能显示成「未计算」。
  assert.notEqual(formatBurnRate(budget()), '未计算');
});

test('样本不足必须拒绝外推，并写清采样数', () => {
  const sparse = describeErrorBudget(budget({ state: 'insufficient-samples', stateLabel: '样本不足', burnRate: null, availableSamples: 3, minSamples: 6, windowUnits: 0.04 }));
  assert.equal(sparse.burnRateText, '样本不足（3/6）');
  assert.match(sparse.exhaustionText, /样本不足/);
  assert.match(sparse.exhaustionText, /3/);
  assert.match(sparse.exhaustionText, /6/);
  assert.doesNotMatch(sparse.exhaustionText, /预计 \d{4}-\d{2}-\d{2}/);
  assert.equal(sparse.tone, 'pending');
  assert.equal(formatBurnRate(budget({ state: 'insufficient-samples', burnRate: null, availableSamples: 2, minSamples: 6 })), '样本不足（2/6）');
});

test('burn rate > 1 给出预计耗尽时间，≤ 1 与已耗尽各有明确文案', () => {
  const burning = describeErrorBudget(budget({
    consumed: 87.6,
    remaining: 12.4,
    remainingPercent: 12.4,
    burnRate: 2.15,
    windowUnits: 0.32,
    exhaustionEta: '2026-12-05T13:45:00Z',
    note: 'burn rate 为 2.15：错误预算正在超速消耗。',
  }));
  assert.equal(burning.burnRateText, '2.15 × 可持续速度');
  assert.match(burning.exhaustionText, /预计 2026-12-05 13:45 UTC 耗尽/);
  assert.match(burning.exhaustionText, /线性外推/);
  assert.equal(burning.tone, 'critical');

  const sustainable = describeErrorBudget(budget({ burnRate: 0.42, exhaustionEta: null, remainingPercent: 70 }));
  assert.match(sustainable.exhaustionText, /不会耗尽/);
  assert.match(sustainable.exhaustionText, /不给出预计耗尽时间/);
  assert.equal(sustainable.tone, 'positive');

  const exhausted = describeErrorBudget(budget({
    state: 'exhausted',
    stateLabel: '预算已耗尽',
    consumed: 100,
    remaining: 0,
    remainingPercent: 0,
    burnRate: 4,
    exhaustionEta: null,
  }));
  assert.match(exhausted.exhaustionText, /已耗尽/);
  assert.doesNotMatch(exhausted.exhaustionText, /预计 \d{4}/);
  assert.equal(exhausted.tone, 'critical');

  const tight = describeErrorBudget(budget({ remainingPercent: 12.4, burnRate: 0.6 }));
  assert.equal(tight.tone, 'warning');
});

test('错误预算空值与未采集状态不会被说成预算充足', () => {
  const empty = describeErrorBudget(null);
  assert.equal(empty.stateLabel, '未采集');
  assert.match(empty.remainingText, /未采集/);
  assert.match(empty.exhaustionText, /不预测耗尽时间/);
  assert.match(empty.note, /未采集不等于预算充足/);
  assert.equal(empty.tone, 'pending');

  const notCollected = describeErrorBudget(budget({ state: 'not-collected', stateLabel: '未采集', burnRate: null, remainingPercent: null, remaining: 0, total: 0 }));
  assert.match(notCollected.remainingText, /未计算/);
  assert.match(notCollected.exhaustionText, /不预测耗尽时间/);
  assert.equal(formatBurnRate(null), '未采集');
  assert.equal(formatBurnRate(budget({ state: 'not-collected', burnRate: null })), '未采集');
});

// ---------------------------------------------------------------------------
// 告警状态与通知
// ---------------------------------------------------------------------------

test('告警状态、级别与抑制关系文案覆盖未知枚举', () => {
  assert.equal(describeAlertStatus('firing').label, '触发中');
  assert.equal(describeAlertStatus('firing').tone, 'critical');
  assert.equal(describeAlertStatus('pending').label, '等待持续');
  assert.equal(describeAlertStatus('resolved').tone, 'positive');
  assert.equal(describeAlertStatus('silenced').tone, 'warning');
  assert.equal(describeAlertStatus('mystery').status, 'unknown');
  assert.equal(describeAlertStatus('mystery').label, '未知状态');
  assert.equal(describeAlertStatus(null).label, '未知状态');

  assert.equal(describeAlertSeverity('critical').label, '紧急');
  assert.equal(describeAlertSeverity('warning').label, '警告');
  assert.equal(describeAlertSeverity('info').label, '提示');
  assert.equal(describeAlertSeverity('fatal').severity, 'unknown');

  const silenced = describeSuppressions({
    silencedBy: [{ ruleId: 'alert-planned-maintenance-window', ruleName: '计划维护窗口静默', reason: 'ORDER_MAINT 维护窗口' }],
    suppresses: [],
  });
  assert.match(silenced.silencedByText, /计划维护窗口静默/);
  assert.match(silenced.silencedByText, /ORDER_MAINT/);
  assert.equal(silenced.suppressesText, '没有抑制其它规则');

  const suppress = describeSuppressions({
    silencedBy: [],
    suppresses: [{ ruleId: 'alert-payment-row-count', ruleName: '支付表行数异常', reason: '同源重复写入' }],
  });
  assert.equal(suppress.silencedByText, '未被抑制');
  assert.match(suppress.suppressesText, /同源重复写入/);

  const unknown = describeSuppressions(null);
  assert.equal(unknown.silencedByText, '未采集');
  assert.equal(unknown.suppressesText, '未采集');
});

test('未配置渠道永远显示「渠道未配置」，不会被说成已送达', () => {
  // 后端即使错误地写成 delivered，前端仍按未配置展示。
  const unconfigured = describeNotificationState(notification({ channelConfigured: false, state: 'delivered', stateLabel: '已送达', deliveredAt: null, attempts: 0 }));
  assert.equal(unconfigured.state, 'not-configured');
  assert.equal(unconfigured.label, '渠道未配置');
  assert.match(unconfigured.note, /从未发送/);
  assert.match(unconfigured.note, /不能显示为已送达/);
  assert.notEqual(unconfigured.label, '已送达');

  assert.equal(describeNotificationState(notification()).state, 'delivered');
  assert.equal(describeNotificationState(notification()).tone, 'positive');

  const failed = describeNotificationState(notification({ state: 'failed', deliveredAt: null, attempts: 3, failureReason: 'Webhook 返回 HTTP 502' }));
  assert.equal(failed.label, '发送失败');
  assert.match(failed.note, /HTTP 502/);
  assert.equal(failed.tone, 'critical');

  const failedWithoutReason = describeNotificationState(notification({ state: 'failed', deliveredAt: null, failureReason: '' }));
  assert.match(failedWithoutReason.note, /没有记录失败原因/);

  const pending = describeNotificationState(notification({ state: 'pending', deliveredAt: null, attempts: 2 }));
  assert.equal(pending.label, '待发送');
  assert.match(pending.note, /已尝试 2 次/);

  const notConfiguredState = describeNotificationState(notification({ state: 'not-configured' }));
  assert.equal(notConfiguredState.label, '渠道未配置');

  const unknown = describeNotificationState(notification({ state: 'mystery' as AlertNotification['state'] }));
  assert.equal(unknown.label, '未知状态');
  assert.equal(describeNotificationState(null).label, '未知状态');

  assert.equal(describeNotificationChannel('email'), '邮件');
  assert.equal(describeNotificationChannel('im'), 'IM');
  assert.equal(describeNotificationChannel('webhook'), 'Webhook');
  assert.equal(describeNotificationChannel('sms'), '未知渠道');
  assert.equal(describeNotificationChannel(null), '未知渠道');
});

test('通知统计与送达摘要区分失败、待发送与未配置', () => {
  const empty = summarizeAlertNotifications(null);
  assert.deepEqual(empty, { total: 0, delivered: 0, failed: 0, pending: 0, notConfigured: 0, hasFailure: false });

  const mixed = summarizeAlertNotifications([
    notification(),
    notification({ id: 'ntf-2', channel: 'im', state: 'pending', deliveredAt: null, attempts: 1 }),
    notification({ id: 'ntf-3', channel: 'webhook', state: 'failed', deliveredAt: null, failureReason: 'HTTP 502' }),
    notification({ id: 'ntf-4', channel: 'im', channelConfigured: false, state: 'not-configured', deliveredAt: null, attempts: 0 }),
  ]);
  assert.equal(mixed.total, 4);
  assert.equal(mixed.delivered, 1);
  assert.equal(mixed.pending, 1);
  assert.equal(mixed.failed, 1);
  assert.equal(mixed.notConfigured, 1);
  assert.equal(mixed.hasFailure, true);

  assert.equal(describeAlertDelivery(null), '没有登记通知渠道');
  assert.equal(describeAlertDelivery({ notifications: [], status: 'firing' }), '没有登记通知渠道');
  assert.equal(describeAlertDelivery({
    notifications: [notification({ channelConfigured: false, state: 'not-configured', deliveredAt: null, attempts: 0 })],
    status: 'firing',
  }), '渠道未配置（1 个渠道均未配置）');
  assert.match(describeAlertDelivery({
    notifications: [notification(), notification({ id: 'ntf-2', state: 'failed', deliveredAt: null, failureReason: 'HTTP 502' })],
    status: 'firing',
  }), /已送达 1 · 失败 1/);
});

// ---------------------------------------------------------------------------
// 事故等级、状态与 Ack
// ---------------------------------------------------------------------------

test('事故等级、状态与 Ack 文案对未知值保持保守', () => {
  assert.equal(describeIncidentSeverity('critical').label, '严重');
  assert.equal(describeIncidentSeverity('major').rank, 3);
  assert.equal(describeIncidentSeverity('minor').tone, 'warning');
  assert.equal(describeIncidentSeverity('warning').label, '提示');
  assert.equal(describeIncidentSeverity('fatal').severity, 'unknown');
  assert.equal(describeIncidentSeverity(null).label, '未知等级');

  assert.equal(describeIncidentStatus('open').open, true);
  assert.equal(describeIncidentStatus('resolved').open, false);
  assert.equal(describeIncidentStatus('resolved').tone, 'positive');
  assert.equal(describeIncidentStatus('mitigating').label, '处理中');
  // 未知状态按未解决处理，不能当成已恢复。
  assert.equal(describeIncidentStatus('mystery').status, 'unknown');
  assert.equal(describeIncidentStatus('mystery').open, true);

  const pendingAck = describeIncidentAck(null);
  assert.equal(pendingAck.label, '待 Ack');
  assert.match(pendingAck.text, /尚未 Ack/);

  const acked = describeIncidentAck({ status: 'acknowledged', acknowledged: true, by: '李明', at: '2026-12-03T09:15:00Z', localOnly: true });
  assert.equal(acked.label, '已 Ack');
  assert.match(acked.text, /李明/);
  assert.match(acked.text, /2026-12-03 09:15 UTC/);
  assert.ok(acked.text.includes(ACK_LOCAL_NOTICE));

  assert.equal(describeIncidentAckStatus('acknowledged').label, '已 Ack');
  assert.equal(describeIncidentAckStatus('pending').label, '待 Ack');
  assert.equal(describeIncidentAckStatus('mystery').status, 'unknown');
});

test('时间线节点区分已完成、进行中与未开始', () => {
  const done: IncidentTimelineEvent = {
    stage: 'detected',
    label: '发现',
    at: '2026-12-03T08:00:00Z',
    actor: '告警规则（演示）',
    detail: 'P95 超过目标。',
    completed: true,
    evidence,
  };
  const doneView = describeTimelineEvent(done);
  assert.equal(doneView.state, 'done');
  assert.equal(doneView.timeText, '2026-12-03 08:00 UTC');
  assert.equal(doneView.actorText, '告警规则（演示）');

  const current = describeTimelineEvent({ ...done, completed: false, label: '' });
  assert.equal(current.state, 'current');
  assert.equal(current.label, '未知节点');

  const pending = describeTimelineEvent({ ...done, at: null, completed: false, actor: '  ' });
  assert.equal(pending.state, 'pending');
  assert.equal(pending.timeText, '尚未发生');
  assert.equal(pending.actorText, '执行人未记录');

  const none = describeTimelineEvent(null);
  assert.equal(none.label, '未采集');
  assert.equal(none.state, 'pending');
});

test('MTTR 只在已解决时展示时长，未解决与时间线异常各有文案', () => {
  assert.equal(formatMTTRSeconds(null), '未解决');
  assert.equal(formatMTTRSeconds(undefined), '未解决');
  assert.equal(formatMTTRSeconds(-5), '时间线异常');
  assert.equal(formatMTTRSeconds(0), '小于 1 秒');
  assert.equal(formatMTTRSeconds(30), '30 秒');
  assert.equal(formatMTTRSeconds(90), '1 分钟 30 秒');
  assert.equal(formatMTTRSeconds(4800), '1 小时 20 分钟');
  assert.equal(formatMTTRSeconds(7200), '2 小时');
  assert.equal(formatMTTRSeconds(90000), '1 天 1 小时');
  assert.equal(formatMTTRSeconds(Number.NaN), '未解决');

  const unresolved = incident({ status: 'mitigating', mttrSeconds: 4800 });
  assert.equal(describeIncidentMTTR(unresolved, null), '未解决');

  const resolved = incident({ status: 'resolved', mttrSeconds: 4800, resolvedAt: '2026-12-03T09:20:00Z' });
  assert.equal(describeIncidentMTTR(resolved, null), '1 小时 20 分钟');

  const invalid = describeIncidentMTTR(
    incident({ status: 'resolved', mttrSeconds: null }),
    { state: 'invalid', stateLabel: '时间线异常', seconds: null, display: '时间线异常', formula: 'mttrSeconds = resolvedAt − detectedAt', note: '', evidence },
  );
  assert.equal(invalid, '时间线异常');

  const missing = describeIncidentMTTR(incident({ status: 'resolved', mttrSeconds: null }), null);
  assert.equal(missing, '已解决但 MTTR 未采集');
  assert.equal(describeIncidentMTTR(null), '未解决');

  // 与详情里的 mttr.seconds 对齐（摘要有值优先）。
  const fromDetail = describeIncidentMTTR(
    incident({ status: 'resolved', mttrSeconds: null }),
    { state: 'calculated', stateLabel: '已计算', seconds: 7200, display: '2 小时', formula: 'mttrSeconds = resolvedAt − detectedAt', note: '', evidence },
  );
  assert.equal(fromDetail, '2 小时');
});

test('复发次数与最近发生时间标注复发问题', () => {
  const recurring = describeRecurrence({ count: 3, lastOccurredAt: '2026-11-14T08:00:00Z', window: '最近 90 天' });
  assert.equal(recurring.count, 3);
  assert.equal(recurring.tone, 'warning');
  assert.match(recurring.text, /复发 3 次/);
  assert.match(recurring.text, /2026-11-14 08:00 UTC/);
  assert.match(recurring.text, /最近 90 天/);

  const first = describeRecurrence({ count: 1, window: '最近 90 天' });
  assert.equal(first.tone, 'neutral');
  assert.match(first.text, /首次发生/);

  const none = describeRecurrence(null);
  assert.equal(none.count, 0);
  assert.match(none.text, /没有登记过同类事故/);

  const noWindow = describeRecurrence({ count: 2, lastOccurredAt: null });
  assert.match(noWindow.text, /时间未记录/);
  assert.match(noWindow.text, /统计窗口未声明/);
});

// ---------------------------------------------------------------------------
// 关联证据与因果标注
// ---------------------------------------------------------------------------

test('关联证据固定分成两组，未知置信度按未证实处理', () => {
  const empty = groupIncidentEvidenceLinks(null);
  assert.equal(empty.confirmedCount, 0);
  assert.equal(empty.temporalCount, 0);
  assert.equal(empty.confirmed.label, EVIDENCE_CONFIRMED_LABEL);
  assert.equal(empty.temporal.label, EVIDENCE_TEMPORAL_LABEL);

  const grouped = groupIncidentEvidenceLinks([
    link(),
    link({ id: 'link-2', kind: 'quality-incident', refId: 'qi-payment-duplicate-ids', confidence: 'confirmed' }),
    link({ id: 'link-3', kind: 'slow-query', refId: 'q-payment-reconcile-1202', confidence: 'temporal', confidenceLabel: EVIDENCE_TEMPORAL_LABEL }),
    link({ id: 'link-4', confidence: 'mystery' as IncidentEvidenceLink['confidence'] }),
  ]);
  assert.equal(grouped.confirmedCount, 2);
  assert.equal(grouped.temporalCount, 2);
  assert.deepEqual(grouped.confirmed.items.map((item) => item.id), ['link-1', 'link-2']);
  assert.deepEqual(grouped.temporal.items.map((item) => item.id), ['link-3', 'link-4']);
  assert.match(grouped.temporal.note, /没有任何对象级关联证据/);
  assert.match(grouped.confirmed.note, /不代表它就是根因/);

  const confirmed = describeEvidenceConfidence('confirmed');
  assert.equal(confirmed.label, '已关联证据');
  assert.equal(confirmed.tone, 'positive');
  const temporal = describeEvidenceConfidence('temporal');
  assert.equal(temporal.label, '仅同时段、未证实因果');
  assert.equal(temporal.tone, 'warning');
  assert.match(temporal.note, /只有时间窗口重合/);
  const unknown = describeEvidenceConfidence('causal-proof');
  assert.equal(unknown.confidence, 'unknown');
  assert.match(unknown.note, /不能把该关联当作已证实/);
  assert.equal(describeEvidenceConfidence(null).confidence, 'unknown');

  assert.equal(describeEvidenceKind('deployment'), '部署');
  assert.equal(describeEvidenceKind('schema-change'), 'Schema 变更');
  assert.equal(describeEvidenceKind('capacity-change'), '容量变更');
  assert.equal(describeEvidenceKind('slow-query'), '慢查询');
  assert.equal(describeEvidenceKind('failed-run'), '失败运行');
  assert.equal(describeEvidenceKind('quality-incident'), '质量事故');
  assert.equal(describeEvidenceKind('rumor'), '未知类型');
  assert.equal(describeEvidenceKind(undefined), '未知类型');
});

// ---------------------------------------------------------------------------
// 过滤、深链接与汇总
// ---------------------------------------------------------------------------

test('事故过滤按状态与级别生效，空输入返回空数组', () => {
  const items = [
    incident({ id: 'a', status: 'open', severity: 'critical' }),
    incident({ id: 'b', status: 'acknowledged', severity: 'major' }),
    incident({ id: 'c', status: 'resolved', severity: 'critical' }),
    incident({ id: 'd', status: 'resolved', severity: 'minor' }),
  ];
  assert.deepEqual(filterIncidents(items, { status: 'resolved' }).map((item) => item.id), ['c', 'd']);
  assert.deepEqual(filterIncidents(items, { severity: 'critical' }).map((item) => item.id), ['a', 'c']);
  assert.deepEqual(filterIncidents(items, { status: 'resolved', severity: 'critical' }).map((item) => item.id), ['c']);
  assert.deepEqual(filterIncidents(items, null).map((item) => item.id), ['a', 'b', 'c', 'd']);
  assert.deepEqual(filterIncidents(items, { status: '', severity: '' }).map((item) => item.id), ['a', 'b', 'c', 'd']);
  assert.deepEqual(filterIncidents(null, { status: 'open' }), []);
  assert.deepEqual(filterIncidents(undefined, null), []);

  assert.match(describeIncidentFilterSummary({ status: 'resolved', severity: 'critical' }, 4, 1), /状态 已解决/);
  assert.match(describeIncidentFilterSummary({ status: 'resolved', severity: 'critical' }, 4, 1), /级别 严重/);
  assert.match(describeIncidentFilterSummary({ status: 'resolved', severity: 'critical' }, 4, 1), /1 \/ 4/);
  assert.match(describeIncidentFilterSummary({}, 4, 4), /全部事故/);
});

test('事故筛选可写入并恢复 URL 参数，未知值不生效', () => {
  const params = buildIncidentFilterParams({ status: 'open', severity: 'critical' });
  assert.equal(params.get('istatus'), 'open');
  assert.equal(params.get('iseverity'), 'critical');
  assert.equal(buildIncidentFilterParams({}).toString(), '');
  assert.equal(buildIncidentFilterParams(null).toString(), '');

  const parsed = parseIncidentFilters('?page=observability&qtab=incidents&istatus=resolved&iseverity=major');
  assert.deepEqual(parsed, { status: 'resolved', severity: 'major' });
  assert.deepEqual(parseIncidentFilters('?istatus=unknown&iseverity=super'), { status: '', severity: '' });
  assert.deepEqual(parseIncidentFilters(''), { status: '', severity: '' });

  assert.equal(hasIncidentSearchParams('?incident=inc-payment-settlement-lag'), true);
  assert.equal(hasIncidentSearchParams('?istatus=open'), true);
  assert.equal(hasIncidentSearchParams('?iseverity=minor'), true);
  assert.equal(hasIncidentSearchParams('?page=observability'), false);
  assert.equal(hasIncidentSearchParams(''), false);
  assert.deepEqual([...INCIDENT_PARAM_KEYS], ['incident', 'istatus', 'iseverity']);
});

test('看板汇总与页签提示只统计已采集事故', () => {
  const board = summarizeIncidentBoard([
    incident({ id: 'a', status: 'open', severity: 'critical', mttrSeconds: null }),
    incident({ id: 'b', status: 'acknowledged', severity: 'major' }),
    incident({ id: 'c', status: 'mitigating', severity: 'minor', ack: { ...incident().ack, status: 'acknowledged', acknowledged: true, by: '沈悦', at: '2026-12-03T08:00:00Z', localOnly: true } }),
    incident({ id: 'd', status: 'resolved', severity: 'critical', mttrSeconds: 4800 }),
    incident({ id: 'e', status: 'resolved', severity: 'major', mttrSeconds: 7200 }),
  ]);
  assert.equal(board.total, 5);
  assert.equal(board.unresolved, 3);
  assert.equal(board.open, 1);
  // a 与 b 未 Ack；d、e 虽然已解决但 ack 仍是 pending —— 已解决不等于已确认。
  assert.equal(board.unacknowledged, 4);
  assert.equal(board.resolved, 2);
  assert.equal(board.critical, 2);
  assert.equal(board.resolvedWithMTTR, 2);
  assert.equal(board.averageMTTRSeconds, 6000);

  const empty = summarizeIncidentBoard(null);
  assert.equal(empty.total, 0);
  assert.equal(empty.averageMTTRSeconds, null);

  const noMttr = summarizeIncidentBoard([incident({ status: 'resolved', mttrSeconds: null })]);
  assert.equal(noMttr.averageMTTRSeconds, null);

  assert.equal(describeIncidentsTabHint(null), undefined);
  assert.equal(describeIncidentsTabHint({ available: false, unresolved: 3 }), undefined);
  assert.equal(describeIncidentsTabHint({ unresolved: null }), undefined);
  assert.equal(describeIncidentsTabHint({ unresolved: 0 }), '无未解决');
  assert.equal(describeIncidentsTabHint({ unresolved: 3 }), '3 起未解决');
});

// ---------------------------------------------------------------------------
// 时间与标题
// ---------------------------------------------------------------------------

test('时间格式化对空值与非法值显式降级', () => {
  assert.equal(formatIncidentTime('2026-12-03T09:15:00Z'), '2026-12-03 09:15 UTC');
  assert.equal(formatIncidentTime('2026-12-03T09:15:00+08:00'), '2026-12-03 01:15 UTC');
  assert.equal(formatIncidentTime(null), '时间未记录');
  assert.equal(formatIncidentTime(''), '时间未记录');
  assert.equal(formatIncidentTime('not-a-date'), '时间无法解析');

  const now = new Date('2026-12-03T12:00:00Z');
  assert.equal(describeIncidentAge('2026-12-03T11:58:00Z', now), '2 分钟前');
  assert.equal(describeIncidentAge('2026-12-03T11:59:40Z', now), '刚刚');
  assert.equal(describeIncidentAge('2026-12-03T10:00:00Z', now), '2 小时前');
  assert.equal(describeIncidentAge('2026-11-30T12:00:00Z', now), '3 天前');
  assert.equal(describeIncidentAge('2026-12-03T13:00:00Z', now), '时间晚于当前时钟');
  assert.equal(describeIncidentAge(null, now), '时间未记录');
  assert.equal(describeIncidentAge('bogus', now), '时间无法解析');

  assert.equal(describeIncidentHeading(incident()), '严重 · 支付清结算延迟 P95 突破目标 · 待处理');
  assert.equal(describeIncidentHeading(incident({ title: '  ' })), '严重 · 未命名事故 · 待处理');
  assert.equal(describeIncidentHeading(incident({ severity: 'fatal' as IncidentSummary['severity'] })), '未知等级 · 支付清结算延迟 P95 突破目标 · 待处理');
  assert.equal(describeIncidentHeading(null), '未选择事故');
});

