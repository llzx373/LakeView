import assert from 'node:assert/strict';
import test from 'node:test';
import type {
  AutoScaleEvent,
  AutoScaleState,
  CapacityBreakdown,
  CapacityRecommendation,
  ObjectStorageStats,
  ResourceMetric,
  ResourceTimeline,
  SlotState,
  TimelineSource,
  WarehouseSummary,
  WorkloadGroup,
} from './types.ts';
import {
  capacityBreakdownRows,
  describeAutoScale,
  describeAutoScaleEvent,
  describeLastActivity,
  describeObjectStorage,
  describeQueueConcurrency,
  describeRecommendation,
  describeRecommendationBlock,
  describeResourceMetric,
  describeSlots,
  describeTimeline,
  describeTimelineSource,
  describeWarehouseSpec,
  describeWorkloadGroup,
  evaluateResourceCombos,
  formatCapacityFigureValue,
  formatWarehouseDuration,
  formatWarehousePercent,
  formatWarehouseTimestamp,
  mergeTimelineRows,
  recommendationTypeLabel,
  resourceKindLabel,
  summarizeCapacityBreakdown,
  summarizeResourceAlerts,
  warehouseStatusLabel,
  warehouseStatusTone,
  workloadPriorityLabel,
} from './warehouseCapacity.ts';

const slotBase: SlotState = {
  state: 'collected',
  unit: 'slot',
  configured: 192,
  allocated: 190,
  utilized: 186,
  idle: 2,
  utilization: 0.9688,
  utilizationNote: '利用率 = 实际利用 / 已配置',
  consistencyNote: '已配置 192 = 已分配 190 + 空闲 2；实际利用 186 ≤ 已分配 190。',
  evidence: {
    origin: 'demo', observedAt: null, source: '内置仓库容量演示数据',
    window: 'Slot 口径', unit: 'slot', isEstimate: true, retention: '最近 14 天（演示数据）',
  },
};

const autoScaleBase: AutoScaleState = {
  state: 'collected',
  currentClusters: 4,
  targetClusters: 6,
  minClusters: 3,
  maxClusters: 8,
  inProgress: true,
  stateLabel: '扩缩容中 · 4 → 6 集群',
  events: [],
  eventCount: 5,
  note: '',
  evidence: slotBase.evidence,
};

const summaryBase: WarehouseSummary = {
  id: 'wh-analytics-large',
  name: '分析工作负载 · 大规格',
  size: 'L',
  sizeLabel: 'L · 32 vCPU / 256 GiB',
  vcpuPerCluster: 32,
  memoryGiBPerCluster: 256,
  owner: '赵敏',
  environment: 'prod',
  status: 'resizing',
  statusLabel: '扩缩容中',
  runningQueries: 46,
  queuedQueries: 18,
  maxConcurrency: 48,
  averageQueueMs: 42_300,
  lastActivityAt: '2026-12-03T05:07:55Z',
  timeBasis: '演示时间轴：时间相对控制面启动时刻回推构造，不是真实观测时刻。',
  note: '',
  evidence: slotBase.evidence,
};

const capacityBase: CapacityBreakdown = {
  state: 'collected',
  dimension: 'Warehouse 计算内存（当前集群）',
  configured: { value: 1024, unit: 'GiB', evidence: slotBase.evidence },
  used: { value: 902, unit: 'GiB', evidence: slotBase.evidence },
  available: { value: 122, unit: 'GiB', evidence: slotBase.evidence },
  utilization: 0.8809,
  separationNote: '配置容量、可用容量、已用容量是三个独立口径；禁止合并。',
  note: '',
  evidence: slotBase.evidence,
};

test('Warehouse 状态与枚举遇到未知值时显式降级', () => {
  assert.equal(warehouseStatusLabel('running'), '运行中');
  assert.equal(warehouseStatusLabel('suspended'), '已挂起');
  assert.equal(warehouseStatusLabel('paused'), '未知状态');
  assert.equal(warehouseStatusLabel(null), '未知状态');
  assert.equal(warehouseStatusTone('running'), 'healthy');
  assert.equal(warehouseStatusTone('resizing'), 'warning');
  assert.equal(warehouseStatusTone('unavailable'), 'danger');
  assert.equal(warehouseStatusTone('paused'), 'neutral');
  assert.equal(resourceKindLabel('spill'), 'Spill');
  assert.equal(resourceKindLabel('gpu'), '未知资源');
  assert.equal(workloadPriorityLabel('critical'), '关键');
  assert.equal(workloadPriorityLabel('urgent'), '未知优先级');
  assert.equal(recommendationTypeLabel('size-mismatch'), '规格不匹配');
  assert.equal(recommendationTypeLabel('auto-approve'), '未知建议类型');
});

test('规格文案优先 sizeLabel，并在缺少标签时用原始字段拼装', () => {
  assert.equal(describeWarehouseSpec(summaryBase), 'L · 32 vCPU / 256 GiB');
  assert.equal(describeWarehouseSpec({ size: 'M', sizeLabel: '', vcpuPerCluster: 16, memoryGiBPerCluster: 128 }), 'M · 16 vCPU · 128 GiB');
  assert.equal(describeWarehouseSpec({ size: '', sizeLabel: '', vcpuPerCluster: 0, memoryGiBPerCluster: 0 }), '规格未采集');
  assert.equal(describeWarehouseSpec(null), '规格未采集');
});

test('队列与并发文案区分零排队、有排队与未采集', () => {
  const saturated = describeQueueConcurrency(summaryBase);
  assert.equal(saturated.queueing, true);
  assert.equal(saturated.missing, false);
  assert.match(saturated.text, /排队 18 个/);
  assert.match(saturated.text, /运行 46 \/ 最大并发 48/);
  assert.match(saturated.text, /平均排队 42\.3 秒/);

  const healthy = describeQueueConcurrency({ ...summaryBase, queuedQueries: 0, runningQueries: 4, maxConcurrency: 8, averageQueueMs: 180 });
  assert.equal(healthy.queueing, false);
  assert.match(healthy.text, /无排队/);
  assert.match(healthy.text, /平均排队 0 毫秒/);

  assert.equal(describeQueueConcurrency(null).missing, true);
  const broken = describeQueueConcurrency({ ...summaryBase, queuedQueries: Number.NaN, runningQueries: Number.NaN, maxConcurrency: Number.NaN, averageQueueMs: Number.NaN });
  assert.equal(broken.missing, true);
  assert.match(broken.text, /未采集/);
});

test('时长与百分比格式化不输出 NaN 或 Infinity', () => {
  assert.equal(formatWarehouseDuration(0), '0 毫秒');
  assert.equal(formatWarehouseDuration(180), '180 毫秒');
  assert.equal(formatWarehouseDuration(42300), '42.3 秒');
  assert.equal(formatWarehouseDuration(8_600), '8.6 秒');
  assert.equal(formatWarehouseDuration(3_600_000), '1.0 小时');
  assert.equal(formatWarehouseDuration(6 * 86_400_000), '6.0 天');
  assert.equal(formatWarehouseDuration(-1), '未采集');
  assert.equal(formatWarehouseDuration(Number.POSITIVE_INFINITY), '未采集');
  assert.equal(formatWarehousePercent(0.9688), '96.9%');
  assert.equal(formatWarehousePercent(Number.NaN), '未采集');
  assert.equal(formatWarehouseTimestamp('2026-12-03T05:07:00Z'), '2026-12-03 05:07 UTC');
  assert.equal(formatWarehouseTimestamp('not-a-time'), '时间无法解析');
  assert.equal(formatWarehouseTimestamp(null), '时间未标注');
  assert.equal(formatCapacityFigureValue({ value: 1024, unit: 'GiB', evidence: slotBase.evidence }), '1,024 GiB');
  assert.equal(formatCapacityFigureValue(null), null);
});

test('Slot 文案同时给出四值，利用率按实际利用 / 已配置计算', () => {
  const description = describeSlots(slotBase);
  assert.equal(description.missing, false);
  assert.equal(description.zeroConfigured, false);
  assert.equal(description.configured, 192);
  assert.equal(description.allocated, 190);
  assert.equal(description.utilized, 186);
  assert.equal(description.idle, 2);
  assert.match(description.valuesText, /已配置 192/);
  assert.match(description.valuesText, /已分配 190/);
  assert.match(description.valuesText, /实际利用 186/);
  assert.match(description.valuesText, /空闲 2/);
  assert.match(description.utilizationText, /96\.9%（实际利用 \/ 已配置）/);
  assert.match(description.consistencyText, /已配置 192 = 已分配 190 \+ 空闲 2/);
});

test('Slot 零配置时四值照常展示但利用率不可计算', () => {
  const description = describeSlots({ ...slotBase, configured: 0, allocated: 0, utilized: 0, idle: 0, utilization: 0 });
  assert.equal(description.zeroConfigured, true);
  assert.equal(description.utilizationPercent, null);
  assert.match(description.utilizationText, /不可计算/);
  assert.match(description.valuesText, /已配置 0/);
});

test('Slot 未采集或利用率缺失时不会伪造百分比', () => {
  const missing = describeSlots(null);
  assert.equal(missing.missing, true);
  assert.match(missing.valuesText, /未采集/);
  assert.match(missing.utilizationText, /不可计算/);

  const notCollected = describeSlots({ ...slotBase, state: 'not-collected' });
  assert.equal(notCollected.missing, true);

  const derived = describeSlots({ ...slotBase, utilization: Number.NaN, configured: 10, allocated: 5, utilized: 4, idle: 5 });
  assert.equal(derived.utilizationPercent, 40);
  assert.match(derived.utilizationText, /40\.0%/);
});

test('Auto-scale 文案给出当前 / 目标 / 范围，并标注扩缩容中', () => {
  const description = describeAutoScale(autoScaleBase);
  assert.equal(description.missing, false);
  assert.equal(description.inProgress, true);
  assert.equal(description.eventCount, 5);
  assert.match(description.text, /当前 4 集群/);
  assert.match(description.text, /目标 6 集群/);
  assert.match(description.text, /范围 3–8 集群/);
  assert.match(description.text, /正在扩缩容/);
  assert.match(description.text, /最近事件 5 条/);

  assert.equal(describeAutoScale(null).missing, true);
  assert.equal(describeAutoScale({ ...autoScaleBase, state: 'not-collected' }).missing, true);
  const stable = describeAutoScale({ ...autoScaleBase, inProgress: false, eventCount: 0, events: [] });
  assert.match(stable.text, /稳定/);
  assert.doesNotMatch(stable.text, /最近事件/);
});

test('扩缩容事件文案覆盖方向、集群变化与耗时，未知方向降级', () => {
  const event: AutoScaleEvent = {
    id: 'e1', at: '2026-12-03T01:07:00Z', direction: 'scale-out', directionLabel: '扩容',
    reason: '排队时长超过 30 秒阈值', durationMs: 140_000, clustersFrom: 3, clustersTo: 4, evidence: slotBase.evidence,
  };
  const description = describeAutoScaleEvent(event);
  assert.equal(description.tone, 'out');
  assert.match(description.text, /扩容/);
  assert.match(description.text, /3 → 4 集群/);
  assert.match(description.text, /耗时 2\.3 分钟/);
  assert.match(description.text, /2026-12-03 01:07 UTC/);
  assert.match(description.text, /排队时长超过 30 秒阈值/);

  const unknown = describeAutoScaleEvent({ ...event, direction: 'burst' as AutoScaleEvent['direction'], reason: '' });
  assert.equal(unknown.tone, 'neutral');
  assert.match(unknown.text, /未知方向/);
  assert.match(unknown.text, /未记录原因/);
  assert.equal(describeAutoScaleEvent(null).tone, 'neutral');
});

test('资源指标文案同时给出利用率、绝对量与信号', () => {
  const metric: ResourceMetric = {
    kind: 'cpu', label: 'CPU', utilization: 0.94, threshold: 0.75, criticalThreshold: 0.9,
    signal: 'critical', signalLabel: '临界', absoluteValue: 30.08, absoluteUnit: 'vCPU',
    capacityValue: 32, capacityUnit: 'vCPU', note: '', evidence: slotBase.evidence,
  };
  const description = describeResourceMetric(metric);
  assert.equal(description.tone, 'critical');
  assert.match(description.text, /CPU 94\.0%/);
  assert.match(description.text, /30\.08 \/ 32 vCPU/);
  assert.match(description.text, /临界/);
  assert.equal(description.absoluteText, '30.08 / 32 vCPU');

  const unknown = describeResourceMetric({ ...metric, kind: 'gpu' as ResourceMetric['kind'], signal: 'weird' as ResourceMetric['signal'] });
  assert.equal(unknown.tone, 'neutral');
  assert.match(unknown.text, /未知资源/);
  assert.match(unknown.text, /未知信号/);
  assert.equal(describeResourceMetric(null).text, '资源维度未采集');
});

test('资源组合只有多维同时达到阈值才激活，单一 CPU 高不构成组合', () => {
  const metricOf = (kind: ResourceMetric['kind'], utilization: number): ResourceMetric => ({
    kind, label: kind, utilization, threshold: 0.75, criticalThreshold: 0.9, signal: 'normal', signalLabel: '正常',
    absoluteValue: 1, absoluteUnit: 'vCPU', capacityValue: 2, capacityUnit: 'vCPU', note: '', evidence: slotBase.evidence,
  });
  const cpuOnly = [metricOf('cpu', 0.92)];
  const cpuCombos = evaluateResourceCombos(cpuOnly);
  assert.equal(cpuCombos.find((item) => item.id === 'cpu-spill')?.active, false);

  const cpuSpill = [metricOf('cpu', 0.92), metricOf('spill', 0.24)];
  const activeCombos = evaluateResourceCombos(cpuSpill);
  assert.equal(activeCombos.find((item) => item.id === 'cpu-spill')?.severity, 'critical');
  assert.equal(activeCombos.find((item) => item.id === 'cpu-spill')?.active, true);
  assert.equal(activeCombos.find((item) => item.id === 'memory-spill')?.active, false);
});

test('资源告警汇总优先使用后端判定，未采集时不生成结论', () => {
  const metricOf = (kind: ResourceMetric['kind'], utilization: number, threshold: number): ResourceMetric => ({
    kind, label: kind, utilization, threshold, criticalThreshold: 0.9, signal: 'normal', signalLabel: '正常',
    absoluteValue: 1, absoluteUnit: 'vCPU', capacityValue: 2, capacityUnit: 'vCPU', note: '', evidence: slotBase.evidence,
  });
  const metrics = [metricOf('cpu', 0.94, 0.75), metricOf('spill', 0.34, 0.2)];
  const summary = summarizeResourceAlerts({
    state: 'collected',
    metrics,
    combinations: [{ id: 'cpu-spill', label: 'CPU 与 Spill 同时高', active: true, severity: 'critical', metrics: ['cpu', 'spill'], detail: '' }],
    flags: ['cpu-high', 'spill-high', 'cpu-spill'],
  });
  assert.equal(summary.missing, false);
  assert.equal(summary.tone, 'critical');
  assert.equal(summary.active.length, 1);
  assert.match(summary.text, /1 个资源组合告警/);
  assert.deepEqual(summary.flags, ['cpu-high', 'cpu-spill', 'spill-high']);

  const derived = summarizeResourceAlerts({ state: 'collected', metrics });
  assert.equal(derived.active.length, 1);
  assert.ok(derived.flags.includes('cpu-spill'));

  const missing = summarizeResourceAlerts(null);
  assert.equal(missing.missing, true);
  assert.equal(missing.tone, 'neutral');
  assert.match(missing.text, /未采集/);
  assert.equal(summarizeResourceAlerts({ state: 'not-collected', metrics: [] }).missing, true);
});

test('容量三分永远三行，缺失的已用 / 可用不会被合并或补零', () => {
  const rows = capacityBreakdownRows(capacityBase);
  assert.deepEqual(rows.map((row) => row.key), ['configured', 'used', 'available']);
  assert.equal(rows[0].text, '1,024 GiB');
  assert.equal(rows[1].text, '902 GiB');
  assert.equal(rows[2].text, '122 GiB');
  for (const row of rows) assert.equal(row.missing, false);

  const partial = summarizeCapacityBreakdown({ ...capacityBase, used: null, available: null });
  assert.equal(partial.missing, false);
  assert.equal(partial.rows[1].missing, true);
  assert.equal(partial.rows[1].text, '未采集');
  assert.equal(partial.rows[2].text, '未采集');
  assert.match(partial.text, /配置容量 1,024 GiB/);
  assert.match(partial.text, /已用容量 未采集/);
  assert.doesNotMatch(partial.text, /总容量/);
  assert.match(partial.separationNote, /禁止合并/);

  const missing = summarizeCapacityBreakdown({ ...capacityBase, state: 'not-collected' });
  assert.equal(missing.missing, true);
  assert.match(missing.text, /未采集/);
  assert.ok(missing.rows.every((row) => row.missing));
});

test('工作负载组文案覆盖正常、接近配额、超配额与零配额', () => {
  const normal: WorkloadGroup = {
    name: 'bi-dashboards', priority: 'normal', priorityLabel: '普通', quotaSlots: 16, usedSlots: 8,
    quotaConcurrency: 6, usedConcurrency: 4, usageRatio: 0.5, overQuota: false, overQuotaNote: '',
    note: '', evidence: slotBase.evidence,
  };
  const normalDescription = describeWorkloadGroup(normal);
  assert.equal(normalDescription.overQuota, false);
  assert.equal(normalDescription.tone, 'healthy');
  assert.match(normalDescription.text, /bi-dashboards · 普通/);
  assert.match(normalDescription.usageText, /用量 8 \/ 配额 16 个 slot（50\.0%）/);
  assert.match(normalDescription.concurrencyText, /并发 4 \/ 6/);

  const near = describeWorkloadGroup({ ...normal, usedSlots: 15, quotaSlots: 16, usageRatio: 0.9375 });
  assert.equal(near.tone, 'warning');

  const over = describeWorkloadGroup({ ...normal, name: 'dashboard-refresh', priority: 'critical', usedSlots: 104, quotaSlots: 96, overQuota: true });
  assert.equal(over.overQuota, true);
  assert.equal(over.tone, 'danger');
  assert.match(over.usageText, /用量 104 \/ 配额 96/);

  // overQuota 字段缺失但用量大于配额时仍判定超配额。
  const derived = describeWorkloadGroup({ ...normal, usedSlots: 10, quotaSlots: 8, overQuota: false });
  assert.equal(derived.overQuota, true);

  const zeroQuota = describeWorkloadGroup({ ...normal, quotaSlots: 0, usedSlots: 3 });
  assert.equal(zeroQuota.overQuota, true);
  assert.match(zeroQuota.usageText, /配额 0 个 slot（超配额）/);

  const missing = describeWorkloadGroup(null);
  assert.equal(missing.overQuota, false);
  assert.equal(missing.tone, 'neutral');
  assert.match(missing.usageText, /未采集/);
});

test('建议文案一律写明仅建议未执行，executed=true 按异常处理', () => {
  const recommendation: CapacityRecommendation = {
    id: 'recommendation-wh-finance-small-size-mismatch',
    type: 'size-mismatch', typeLabel: '规格不匹配', severity: 'warning', title: '规格可能过大',
    dataBasis: ['CPU 峰值利用率 6.0%'], rationale: '规格远高于实际用量', action: '评估降档一档',
    expectedImpact: '降低成本', executed: false, requiresApproval: true, approver: 'Warehouse Owner + 平台值班审批',
    approvalNote: '需要审批', declaration: '仅建议：未执行任何变更。', note: '', evidence: slotBase.evidence,
  };
  const description = describeRecommendation(recommendation);
  assert.equal(description.typeLabel, '规格不匹配');
  assert.equal(description.tone, 'warning');
  assert.match(description.declaration, /仅建议：未执行任何变更/);
  assert.match(description.executedText, /未执行 · 仅建议/);
  assert.match(description.approvalText, /需要审批/);

  const anomaly = describeRecommendation({ ...recommendation, executed: true });
  assert.equal(anomaly.tone, 'critical');
  assert.match(anomaly.executedText, /异常/);

  const unknown = describeRecommendation({ ...recommendation, type: 'auto-approve' as CapacityRecommendation['type'], declaration: '' });
  assert.equal(unknown.typeLabel, '未知建议类型');
  assert.match(unknown.declaration, /未执行/);

  const missing = describeRecommendation(null);
  assert.equal(missing.tone, 'neutral');
  assert.match(missing.executedText, /未采集/);
});

test('建议区块在未采集、空与已执行三种状态下都有明确文案', () => {
  const base = {
    state: 'collected' as const,
    items: [] as CapacityRecommendation[],
    noChangesExecuted: true,
    declaration: '仅建议：未执行任何变更。',
    note: '',
    evidence: slotBase.evidence,
  };
  const empty = describeRecommendationBlock(base);
  assert.equal(empty.missing, false);
  assert.equal(empty.allUnexecuted, true);
  assert.match(empty.text, /没有需要处理的容量建议/);

  const executedItem: CapacityRecommendation = {
    id: 'recommendation-x', type: 'sustained-saturation', typeLabel: '持续饱和', severity: 'critical', title: '持续饱和',
    dataBasis: ['CPU 94%'], rationale: '', action: '', expectedImpact: '', executed: true, requiresApproval: true,
    approver: '', approvalNote: '', declaration: '', note: '', evidence: slotBase.evidence,
  };
  const withExecuted = describeRecommendationBlock({ ...base, items: [executedItem], noChangesExecuted: false });
  assert.equal(withExecuted.allUnexecuted, false);
  assert.match(withExecuted.text, /1 条建议 · 已执行 1 条/);

  const missing = describeRecommendationBlock({ ...base, state: 'not-collected', reason: '数据不足' });
  assert.equal(missing.missing, true);
  assert.match(missing.text, /数据不足/);
  assert.equal(describeRecommendationBlock(null).missing, true);
});

test('对象存储口径由原始计数换算错误率与限流率，零请求返回不适用', () => {
  const stats: ObjectStorageStats = {
    state: 'collected',
    provider: 'RustFS / S3 兼容对象存储',
    sourceDescription: 'RustFS / S3 兼容对象存储 · 服务端访问日志汇总（演示构造）',
    requestsPerSecond: 5400,
    requestCount: 466_560_000,
    errorCount: 16_230,
    errorRate: 0.0000348,
    throttledCount: 1240,
    throttleRate: 0.0000027,
    readLatencyP50Ms: 24.5,
    readLatencyP95Ms: 148.2,
    writeLatencyP50Ms: 31.4,
    writeLatencyP95Ms: 210.6,
    note: '',
    evidence: slotBase.evidence,
  };
  const description = describeObjectStorage(stats);
  assert.equal(description.missing, false);
  assert.match(description.requestText, /466,560,000 次请求/);
  assert.match(description.requestText, /5,400 req\/s/);
  assert.match(description.errorText, /错误率 0\.003%/);
  assert.match(description.throttleText, /限流 1,240 次/);
  assert.match(description.latencyText, /读 P50 24\.5 ms \/ P95 148\.2 ms/);
  assert.match(description.latencyText, /写 P50 31\.4 ms \/ P95 210\.6 ms/);

  const empty = describeObjectStorage({ ...stats, requestCount: 0, errorCount: 0, errorRate: 0, throttledCount: 0, throttleRate: 0 });
  assert.match(empty.errorText, /不适用/);
  assert.match(empty.throttleText, /不适用/);
  assert.doesNotMatch(empty.errorText, /0\.000%/);

  const missing = describeObjectStorage({ ...stats, state: 'not-collected' });
  assert.equal(missing.missing, true);
  assert.match(missing.errorText, /未采集/);
  assert.equal(describeObjectStorage(null).missing, true);
});

test('时间线来源区分演示 / 会话采样 / 持久历史，演示永远不会变成实时', () => {
  const demo = describeTimelineSource({
    kind: 'demo', label: '演示时间轴', window: '最近 14 天', granularity: '6h', retention: '最近 14 天（演示数据）',
    coverageStart: '2026-11-19T13:07:00Z', coverageEnd: '2026-12-03T13:07:00Z', isRealTime: true,
    note: '演示数据：不是 runtime 会话采样，也不是持久历史。', evidence: slotBase.evidence,
  });
  assert.equal(demo.tone, 'demo');
  assert.equal(demo.isRealTime, false);
  assert.match(demo.coverageText, /覆盖 2026-11-19 13:07 UTC ~ 2026-12-03 13:07 UTC/);
  assert.match(demo.note, /不是 runtime/);

  const samplingSource: TimelineSource = {
    kind: 'session-sampling', label: '', window: '', coverageStart: '2026-12-03T00:00:00Z', coverageEnd: '2026-12-03T02:00:00Z',
    isRealTime: true, note: '', evidence: slotBase.evidence,
  };
  const sampling = describeTimelineSource(samplingSource);
  assert.equal(sampling.tone, 'runtime');
  assert.equal(sampling.isRealTime, true);
  assert.match(sampling.coverageText, /覆盖 2026-12-03 00:00 UTC/);

  const samplingNoCoverage = describeTimelineSource({ ...samplingSource, coverageStart: null, coverageEnd: null });
  assert.match(samplingNoCoverage.coverageText, /覆盖窗口未标注/);

  const historySource: TimelineSource = {
    kind: 'persistent-history', label: '', window: '', granularity: 'hour', retention: '最近 90 天',
    isRealTime: false, note: '', evidence: slotBase.evidence,
  };
  const history = describeTimelineSource(historySource);
  assert.equal(history.tone, 'history');
  assert.match(history.coverageText, /粒度 hour/);
  assert.match(history.coverageText, /保留 最近 90 天/);

  const unknown = describeTimelineSource({ ...historySource, kind: 'sidecar' as unknown as TimelineSource['kind'], isRealTime: true });
  assert.equal(unknown.tone, 'unknown');
  assert.equal(unknown.isRealTime, false);
  assert.equal(describeTimelineSource(null).tone, 'unknown');
});

function buildTimeline(): ResourceTimeline {
  return {
    warehouseId: 'wh-analytics-large',
    warehouseName: '分析工作负载 · 大规格',
    from: '2026-12-02T13:07:00Z',
    to: '2026-12-03T13:07:00Z',
    windowLabel: '2026-12-02 13:07 ~ 2026-12-03 13:07',
    events: [
      {
        id: 'e1', at: '2026-12-03T09:07:00Z', kind: 'scale-out', kindLabel: '扩容', title: '扩容 · 3 → 4 集群',
        detail: '排队时长再次超过 30 秒阈值', clustersFrom: 3, clustersTo: 4, source: 'demo', sourceLabel: '演示数据', evidence: slotBase.evidence,
      },
    ],
    performance: [
      { at: '2026-12-03T07:07:00Z', p95LatencyMs: 3200, averageQueueMs: 12000, sampleCount: 26, source: 'demo', sourceLabel: '演示数据', evidence: slotBase.evidence },
      { at: '2026-12-03T01:07:00Z', p95LatencyMs: 2800, averageQueueMs: 9000, sampleCount: 24, source: 'demo', sourceLabel: '演示数据', evidence: slotBase.evidence },
    ],
    points: [
      {
        at: '2026-12-03T01:07:00Z', kind: 'performance-sample', kindLabel: '性能采样', title: 'P95 2800 ms · 排队 9000 ms',
        detail: '', p95LatencyMs: 2800, averageQueueMs: 9000, source: 'demo', sourceLabel: '演示数据', evidence: slotBase.evidence,
      },
      {
        at: '2026-12-03T09:07:00Z', kind: 'resource-event', kindLabel: '资源变更', title: '扩容 · 3 → 4 集群',
        detail: '排队时长再次超过 30 秒阈值', eventKind: 'scale-out', source: 'demo', sourceLabel: '演示数据', evidence: slotBase.evidence,
      },
      {
        at: '2026-12-03T07:07:00Z', kind: 'performance-sample', kindLabel: '性能采样', title: 'P95 3200 ms · 排队 12000 ms',
        detail: '', p95LatencyMs: 3200, averageQueueMs: 12000, source: 'demo', sourceLabel: '演示数据', evidence: slotBase.evidence,
      },
    ],
    eventSource: {
      kind: 'demo', label: '演示资源变更事件', window: '资源变更事件 · 演示时间轴', retention: '最近 14 天（演示数据）',
      isRealTime: false, note: '', evidence: slotBase.evidence,
    },
    performanceSource: {
      kind: 'demo', label: '演示时间轴', window: '最近 14 天 · 6h 采样间隔（演示构造）', granularity: '6h',
      retention: '最近 14 天（演示数据）', coverageStart: '2026-11-19T13:07:00Z', coverageEnd: '2026-12-03T13:07:00Z',
      isRealTime: false, note: '演示数据：不是 runtime 会话采样，也不是持久历史。', evidence: slotBase.evidence,
    },
    coverageNote: '性能采样覆盖窗口：2026-11-19 13:07 ~ 2026-12-03 13:07（6h 粒度 · 57 个采样点 · 演示数据）；本次窗口命中 2 个采样点、1 个资源事件。',
    mergeNote: '按时间升序合并。',
    isRealTime: false,
    telemetryNote: '不是实时遥测。',
    source: '内置仓库容量演示数据',
    note: '',
    evidence: slotBase.evidence,
  };
}

test('时间线合并按时间升序，同一时刻先资源变更', () => {
  const rows = mergeTimelineRows(buildTimeline());
  assert.equal(rows.length, 3);
  assert.deepEqual(rows.map((row) => row.kind), ['performance-sample', 'performance-sample', 'resource-event']);
  assert.equal(rows[0].p95Text, '2,800 ms');
  assert.equal(rows[0].queueText, '9,000 ms');
  assert.equal(rows[2].p95Text, '—');
  assert.match(rows[2].timestamp, /2026-12-03 09:07 UTC/);
  assert.equal(rows[2].sourceLabel, '演示数据');

  const at = '2026-12-03T10:00:00Z';
  const tied: ResourceTimeline = {
    ...buildTimeline(),
    points: [
      { at, kind: 'performance-sample', kindLabel: '性能采样', title: '采样', detail: '', p95LatencyMs: 100, averageQueueMs: 10, source: 'demo', sourceLabel: '演示数据', evidence: slotBase.evidence },
      { at, kind: 'resource-event', kindLabel: '资源变更', title: '缩容', detail: '', eventKind: 'scale-in', source: 'demo', sourceLabel: '演示数据', evidence: slotBase.evidence },
    ],
  };
  const tiedRows = mergeTimelineRows(tied);
  assert.deepEqual(tiedRows.map((row) => row.kind), ['resource-event', 'performance-sample']);
});

test('points 缺失时前端仍能合并两侧数据，并把未知时间放在最后', () => {
  const timeline = buildTimeline();
  const fallback: ResourceTimeline = {
    ...timeline,
    points: [],
    events: [...timeline.events, { ...timeline.events[0], id: 'broken', at: 'not-a-time' }],
  };
  const rows = mergeTimelineRows(fallback);
  assert.equal(rows.length, 4);
  assert.equal(rows[rows.length - 1].timestamp, '时间无法解析');
  assert.equal(rows[rows.length - 1].sourceKind, 'demo');
  assert.equal(mergeTimelineRows(null).length, 0);
});

test('时间线摘要显示窗口、行数与来源覆盖说明', () => {
  const description = describeTimeline(buildTimeline());
  assert.equal(description.missing, false);
  assert.match(description.text, /资源变更 1 · 性能采样 2/);
  assert.match(description.coverageText, /性能采样覆盖窗口/);
  assert.equal(description.performanceSource.tone, 'demo');
  assert.equal(description.eventSource.tone, 'demo');
  assert.equal(description.isRealTime, false);

  const missing = describeTimeline(null);
  assert.equal(missing.missing, true);
  assert.match(missing.text, /未采集/);
  assert.equal(missing.isRealTime, false);
});

test('最近活动时间必须带演示时间轴口径，缺失时显示未采集', () => {
  assert.match(describeLastActivity(summaryBase), /2026-12-03 05:07 UTC/);
  assert.match(describeLastActivity(summaryBase), /演示时间轴/);
  assert.equal(describeLastActivity({ lastActivityAt: null, timeBasis: '' }), '最近活动未采集');
  assert.match(describeLastActivity({ lastActivityAt: '2026-12-03T05:07:00Z', timeBasis: '' }), /时间口径未标注/);
});
