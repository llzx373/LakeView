import assert from 'node:assert/strict';
import test from 'node:test';
import {
  describeDeprecationRequestAction,
  describeDeprecationStatus,
  describeDownstreamConsumers,
  describeRiskLevel,
  describeRiskType,
  describeSharingIntent,
  describeSharingObject,
  describeSharingObjectKind,
  describeSharingRefreshState,
  describeSharingScope,
  describeSharingSubscriberStatus,
  describeTopConsumer,
  describeUpstreamDependency,
  describeUsageConsumerKind,
  describeUsagePeak,
  describeUsageSummary,
  describeUsageTrend,
  formatUsageBytes,
  formatUsageCount,
  formatUsageRows,
  formatUsageTimestamp,
  summarizeDeprecation,
  summarizeDeprecationRequest,
  summarizeRiskAsset,
  summarizeRiskTypes,
} from './usageCenter.ts';
import type {
  DeprecationRequest,
  DeprecationState,
  RiskAsset,
  SharingObject,
  TopConsumer,
  UsagePeak,
  UsageSummary,
  UsageTrend,
} from './types.ts';

const evidence = {
  origin: 'demo' as const,
  observedAt: null,
  source: '内置使用热度演示数据',
  window: '用例窗口',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

function summary(overrides: Partial<UsageSummary> = {}): UsageSummary {
  return {
    queryCount: 128460,
    uniqueUserCount: 342,
    lastAccessedAt: '2026-12-03T15:14:00Z',
    readBytes: 96_420_000_000_000,
    writtenBytes: 42_860_000_000_000,
    readRows: 18_420_000_000,
    peak: { window: '最近 30 天', hours: [], peakHour: 10, peakQueryCount: 12480, note: '', evidence },
    trend: { points: [], samplingInterval: '24h', coverage: '最近 30 天', window: '2026-11-03 00:00 → 2026-12-03 00:00', pointCount: 30, totalQueryCount: 128460, note: '', evidence },
    note: '',
    evidence,
    ...overrides,
  };
}

function risk(overrides: Partial<RiskAsset> = {}): RiskAsset {
  return {
    assetId: 'inventory',
    assetName: 'inventory_snapshot',
    namespace: 'lakeview.dwd',
    owner: '周航',
    ownerSource: '数据产品目录 · Owner',
    ownerMissing: false,
    ownerNote: '',
    hasQualityRules: true,
    qualityRuleCount: 3,
    enabledQualityRuleCount: 0,
    lastReadAt: '2026-10-03T15:18:00Z',
    idleDays: 61,
    longUnused: true,
    unusedThresholdDays: 30,
    thresholdNote: '',
    sharingObjectCount: 1,
    activeSubscriberCount: 1,
    deprecated: false,
    unconfirmedConsumerCount: 0,
    risks: ['long-unused'],
    severity: 'medium',
    note: '',
    evidence,
    ...overrides,
  };
}

function deprecation(overrides: Partial<DeprecationState> = {}): DeprecationState {
  const consumers = [
    { name: 'customer_360_daily', kind: 'query' as const, notifiedAt: '2026-10-27T00:00:00Z', confirmed: true, confirmedAt: '2026-11-11T00:00:00Z', note: '' },
    { name: '客户 360 运营看板', kind: 'dashboard' as const, notifiedAt: '2026-10-27T00:00:00Z', confirmed: true, confirmedAt: '2026-11-15T00:00:00Z', note: '' },
    { name: 'CRM 客户视图', kind: 'application' as const, notifiedAt: '2026-10-27T00:00:00Z', confirmed: false, confirmedAt: null, note: '' },
    { name: '会员权益实验平台', kind: 'application' as const, notifiedAt: '2026-10-27T00:00:00Z', confirmed: false, confirmedAt: null, note: '' },
    { name: '营销自动化任务', kind: 'application' as const, notifiedAt: '2026-10-27T00:00:00Z', confirmed: false, confirmedAt: null, note: '' },
  ];
  return {
    status: 'awaiting-confirmation',
    catalogDeprecated: true,
    deprecatedAt: '2026-11-03T00:00:00Z',
    noticeSentAt: '2026-10-27T00:00:00Z',
    replacementAssetId: 'customer_360_v2',
    consumers,
    confirmedCount: 2,
    unconfirmedCount: 3,
    nextAction: '建议：催促未确认消费者完成迁移并登记确认；未确认前不得下线。',
    nextActionExecuted: false,
    note: '',
    evidence,
    ...overrides,
  };
}

test('零访问与未采集严格区分：0 显示 0 次，缺失显示未采集', () => {
  assert.equal(formatUsageCount(null), '未采集');
  assert.equal(formatUsageCount(Number.NaN), '未采集');
  assert.equal(formatUsageCount(0), '0 次');
  assert.match(formatUsageCount(128460), /128,460 次/);
  assert.equal(formatUsageRows(null), '未采集');
  assert.equal(formatUsageRows(0), '0 行');
  assert.match(formatUsageRows(1_842_000_000), /18\.42 亿行/);
  assert.match(formatUsageRows(84_260_000), /8,426\.00 万行/);
  assert.equal(formatUsageBytes(null), '未采集');
  assert.equal(formatUsageBytes(-1), '未采集');
  assert.equal(formatUsageBytes(0), '0 B');
  assert.equal(formatUsageBytes(1024), '1.00 KB');
  assert.match(formatUsageBytes(96_420_000_000_000), /TB|PB/);
  assert.equal(formatUsageTimestamp(null), '未采集');
  assert.match(formatUsageTimestamp('2026-12-03T15:14:00Z'), /^2026-12-0[34] \d{2}:\d{2}$/);
  assert.equal(formatUsageTimestamp('not-a-date'), '时间无法解析');

  const zero = describeUsageSummary(summary({ queryCount: 0, lastAccessedAt: null }));
  assert.equal(zero.zeroAccess, true);
  assert.match(zero.text, /0 次/);
  assert.match(zero.hint, /不等于资产可以下线/);

  const missing = describeUsageSummary(null);
  assert.equal(missing.available, false);
  assert.equal(missing.queriesText, '未采集');
  assert.match(missing.hint, /未采集不等于零访问/);

  const normal = describeUsageSummary(summary());
  assert.equal(normal.available, true);
  assert.match(normal.usersText, /342 名独立用户/);
  assert.match(normal.readText, /TB|PB/);
});

test('趋势保留采样间隔与覆盖范围，空趋势不伪造 0 次查询', () => {
  const trend: UsageTrend = {
    points: [
      { label: '12-01', startAt: '2026-12-01T00:00:00Z', endAt: '2026-12-02T00:00:00Z', queryCount: 10, uniqueUsers: 1, readBytes: 0 },
      { label: '12-02', startAt: '2026-12-02T00:00:00Z', endAt: '2026-12-03T00:00:00Z', queryCount: 20, uniqueUsers: 1, readBytes: 0 },
    ],
    samplingInterval: '24h',
    coverage: '最近 2 天',
    window: '2026-12-01 00:00 → 2026-12-03 00:00',
    pointCount: 2,
    totalQueryCount: 30,
    note: '',
    evidence,
  };
  const described = describeUsageTrend(trend);
  assert.equal(described.available, true);
  assert.equal(described.pointCount, 2);
  assert.equal(described.intervalText, '24h');
  assert.equal(described.coverageText, '最近 2 天');
  assert.equal(described.totalText, '共 30 次');
  assert.match(described.windowText, /2026-12-01/);

  const empty = describeUsageTrend({ ...trend, points: [], pointCount: 0, totalQueryCount: 0, window: '' });
  assert.equal(empty.pointCount, 0);
  assert.match(empty.text, /不能把空趋势当作 0 次查询/);
  assert.equal(describeUsageTrend(null).available, false);
});

test('高峰时段：没有峰值时说明不是 0 点', () => {
  const normal: UsagePeak = {
    window: '最近 30 天',
    hours: [{ hour: 10, label: '10:00–11:00', queryCount: 12480, uniqueUsers: 231 }],
    peakHour: 10,
    peakQueryCount: 12480,
    note: '',
    evidence,
  };
  const described = describeUsagePeak(normal);
  assert.equal(described.hasData, true);
  assert.match(described.peakText, /10:00–11:00 · 12,480 次/);

  const noPeak = describeUsagePeak({ ...normal, peakHour: null, peakQueryCount: 0 });
  assert.equal(noPeak.hasData, false);
  assert.match(noPeak.peakText, /没有可用访问高峰/);
  assert.equal(describeUsagePeak(null).available, false);
});

test('消费者类型覆盖五类，未知类型不会被猜成用户', () => {
  const labels = ['user', 'role', 'query', 'dashboard', 'application'].map((kind) => describeUsageConsumerKind(kind).label);
  assert.deepEqual(labels, ['用户', '角色', '查询', '仪表盘', '应用']);
  const unknown = describeUsageConsumerKind('agent');
  assert.equal(unknown.label, '未知类型');
  assert.match(unknown.hint, /agent/);
  assert.equal(describeUsageConsumerKind(null).label, '未知类型');

  const consumer: TopConsumer = { kind: 'application', name: 'CRM 客户视图', queryCount: 760, lastAccessedAt: '2026-12-03T01:00:00Z', resultRows: null, evidence };
  const described = describeTopConsumer(consumer);
  assert.equal(described.kindLabel, '应用');
  assert.equal(described.countText, '760 次');
  assert.equal(described.resultRowsText, '结果规模未采集');
  assert.equal(describeTopConsumer(null).resultRowsText, '未采集');
});

test('共享刷新五态、范围、意图与订阅者状态文案', () => {
  const states = ['synced', 'pending', 'failed', 'not-configured', 'not-collected'].map((state) => describeSharingRefreshState(state).label);
  assert.deepEqual(states, ['已同步', '等待同步', '刷新失败', '未配置刷新', '未采集']);
  assert.equal(describeSharingRefreshState('unknown').label, '未知刷新状态');
  assert.equal(describeSharingScope('organization'), '组织内');
  assert.equal(describeSharingScope('cross-account'), '跨账户');
  assert.equal(describeSharingScope('cross-organization'), '跨组织');
  assert.equal(describeSharingScope('mars'), '未知范围「mars」');
  assert.equal(describeSharingIntent('read-only').label, '只读意图');
  assert.match(describeSharingIntent('read-only').hint, /不等于远端已强制只读/);
  assert.equal(describeSharingIntent('write').label, '未知意图「write」');
  assert.equal(describeSharingSubscriberStatus('active'), '活跃');
  assert.equal(describeSharingSubscriberStatus('gone'), '未知状态「gone」');
  assert.equal(describeSharingObjectKind('marketplace').label, 'Marketplace Listing');
  assert.equal(describeSharingObjectKind('mystery').label, '未知共享类型');

  const object: SharingObject = {
    id: 'share-customer-subscription',
    name: '客户 360 外部订阅',
    kind: 'external-subscriber',
    scope: 'cross-organization',
    intent: 'read-only',
    refreshState: 'not-collected',
    lastSyncedAt: null,
    refreshReason: '订阅清单未采集',
    subscribers: [],
    subscriberCount: 0,
    activeSubscriberCount: 0,
    note: '',
    evidence,
  };
  const described = describeSharingObject(object);
  assert.match(described.subscriberText, /订阅者清单未采集/);
  assert.doesNotMatch(described.subscriberText, /^0 个订阅者/);
  assert.match(described.intentHint, /不等于远端已强制只读/);
  assert.equal(describeSharingObject(null).kindLabel, '未采集');
});

test('风险类型与等级：未知枚举、多项风险与长阈值披露', () => {
  const labels = ['long-unused', 'no-owner', 'no-quality-rules', 'deprecated-with-consumers'].map((type) => describeRiskType(type).label);
  assert.deepEqual(labels, ['长期无读取', '无 Owner', '无质量规则', '已弃用仍有消费者']);
  assert.equal(describeRiskType('sharing-broken').label, '未知风险类型「sharing-broken」');
  assert.equal(describeRiskLevel('high').label, '高风险');
  assert.equal(describeRiskLevel('medium').label, '中风险');
  assert.equal(describeRiskLevel('low').label, '低风险');
  assert.equal(describeRiskLevel('urgent').label, '未知等级「urgent」');

  const none = summarizeRiskTypes([]);
  assert.equal(none.count, 0);
  assert.equal(none.text, '未命中风险类型');
  const all = summarizeRiskTypes(['long-unused', 'no-owner', 'no-quality-rules', 'deprecated-with-consumers']);
  assert.equal(all.count, 4);
  assert.match(all.text, /长期无读取 · 无 Owner · 无质量规则 · 已弃用仍有消费者（4 项风险）/);

  const longUnused = summarizeRiskAsset(risk());
  assert.equal(longUnused.severityLabel, '中风险');
  assert.match(longUnused.lastReadText, /超过 30 天阈值/);
  assert.match(longUnused.sharingText, /1 个共享对象 · 1 个活跃订阅者/);

  // 未采集最近读取时间：不能显示为长期无读取。
  const unknownRead = summarizeRiskAsset(risk({ lastReadAt: null, longUnused: false, idleDays: 0, risks: [] }));
  assert.match(unknownRead.lastReadText, /不能判定长期无读取/);
  assert.doesNotMatch(unknownRead.lastReadText, /超过 30 天阈值/);

  const combined = summarizeRiskAsset(risk({
    assetId: 'events',
    ownerMissing: true,
    owner: '',
    hasQualityRules: false,
    qualityRuleCount: 0,
    enabledQualityRuleCount: 0,
    lastReadAt: '2026-09-01T00:00:00Z',
    idleDays: 90,
    longUnused: true,
    risks: ['long-unused', 'no-owner', 'no-quality-rules'],
    severity: 'high',
  }));
  assert.equal(combined.riskCount, 3);
  assert.match(combined.riskText, /（3 项风险）/);
  assert.equal(combined.ownerText, 'Owner 缺失（使用治理责任人未登记）');
  assert.equal(combined.qualityText, '没有任何质量规则');
  assert.equal(summarizeRiskAsset(null).available, false);
});

test('弃用状态与未确认数量：全部状态与未知状态', () => {
  const labels = ['active', 'notice-sent', 'awaiting-confirmation', 'confirmed', 'deprecated'].map((status) => describeDeprecationStatus(status).label);
  assert.deepEqual(labels, ['未登记弃用', '已通知消费者', '等待消费者确认', '消费者已全部确认', '已弃用']);
  assert.equal(describeDeprecationStatus('paused').label, '未知弃用状态「paused」');

  const described = summarizeDeprecation(deprecation());
  assert.equal(described.available, true);
  assert.equal(described.statusLabel, '等待消费者确认');
  assert.equal(described.catalogText, '目录登记：已弃用');
  assert.match(described.noticeText, /消费者通知：/);
  assert.equal(described.confirmedText, '2 / 5 已确认');
  assert.equal(described.unconfirmedText, '3 名消费者未确认');
  assert.equal(described.replacementText, '替代资产：customer_360_v2');
  assert.match(described.nextActionText, /仅建议，未执行/);

  const allConfirmed = summarizeDeprecation(deprecation({ confirmedCount: 5, unconfirmedCount: 0, status: 'confirmed' }));
  assert.equal(allConfirmed.unconfirmedText, '全部消费者已确认');
  const noConsumers = summarizeDeprecation(deprecation({ consumers: [], confirmedCount: 0, unconfirmedCount: 0, status: 'active', catalogDeprecated: false }));
  assert.equal(noConsumers.confirmedText, '没有登记消费者');
  assert.equal(noConsumers.catalogText, '目录登记：未弃用');
  const missing = summarizeDeprecation(null);
  assert.equal(missing.available, false);
  assert.match(missing.text, /弃用流程未采集/);
});

test('申请影响摘要必须写明仅登记、未执行、未改变状态', () => {
  assert.equal(describeDeprecationRequestAction('notify-consumers'), '通知消费者');
  assert.equal(describeDeprecationRequestAction('request-deprecation'), '申请弃用');
  assert.equal(describeDeprecationRequestAction('delete'), '未知申请动作「delete」');

  const request: DeprecationRequest = {
    requestId: 'depreq-1',
    assetId: 'customer',
    assetName: 'customer_360',
    action: 'notify-consumers',
    reason: '迁移期再次通知',
    requestedAt: '2026-12-03T15:00:00Z',
    requiresApproval: true,
    executed: false,
    state: 'pending',
    impact: {
      deprecationStatus: 'awaiting-confirmation',
      consumerCount: 5,
      confirmedConsumerCount: 2,
      unconfirmedConsumerCount: 3,
      downstreamAssetCount: 1,
      sharingObjectCount: 1,
      activeSubscriberCount: 0,
      plannedDeprecationAt: '2026-11-03T00:00:00Z',
      replacementAssetId: 'customer_360_v2',
      note: '',
      evidence,
    },
    riskNotes: [],
    executionNote: '',
    note: '',
    evidence,
  };
  const described = summarizeDeprecationRequest(request);
  assert.equal(described.available, true);
  assert.match(described.title, /通知消费者 · customer_360/);
  assert.equal(described.stateText, '待审批（pending，仅登记）');
  assert.equal(described.executedText, '未执行（executed=false）');
  assert.match(described.impactText, /影响 5 名消费者（3 未确认）· 1 个直接下游 · 1 个共享对象/);
  assert.match(described.safetyText, /仅登记申请/);
  assert.match(described.safetyText, /未发送真实通知/);
  assert.equal(described.tone, 'warning');

  // executed=true 是异常，必须显式提示而不是静默通过。
  const executed = summarizeDeprecationRequest({ ...request, executed: true });
  assert.match(executed.executedText, /异常/);
  assert.equal(executed.tone, 'danger');
  assert.equal(summarizeDeprecationRequest(null).available, false);
});

test('上下游文案：未采集不当作没有上下游', () => {
  assert.equal(describeUpstreamDependency({ role: 'writer', kind: 'pipeline', lastSeenAt: '2026-12-03T15:00:00Z' }).roleText, '写入方');
  assert.equal(describeUpstreamDependency({ role: 'source', kind: 'external-source' }).roleText, '外部来源');
  assert.equal(describeUpstreamDependency({ role: 'weird' }).roleText, '未知角色「weird」');
  assert.equal(describeUpstreamDependency(null).lastSeenText, '未采集');

  const missing = describeDownstreamConsumers(null);
  assert.equal(missing.available, false);
  assert.match(missing.text, /下游消费团队未采集/);
  const empty = describeDownstreamConsumers({
    teams: [],
    totalAssetCount: 0,
    maskedCount: 0,
    state: 'empty',
    note: '',
    evidence,
  });
  assert.equal(empty.available, false);
  assert.equal(empty.teamText, '没有直接下游');
  const normal = describeDownstreamConsumers({
    teams: [
      { team: '交易分析组', assetCount: 2, consumers: ['orders_daily 经营分析看板', '订单区域收入看板'], evidence },
      { team: '财务数据域', assetCount: 1, consumers: ['v_order_payment_daily'], evidence },
    ],
    totalAssetCount: 3,
    maskedCount: 1,
    state: 'collected',
    note: '',
    evidence,
  });
  assert.equal(normal.available, true);
  assert.equal(normal.teamText, '2 个消费团队');
  assert.equal(normal.totalText, '3 个资产');
  assert.match(normal.text, /1 个权限受限/);
});
