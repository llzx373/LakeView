import assert from 'node:assert/strict';
import test from 'node:test';
import type {
  BackpressureState,
  CheckpointHistory,
  ConsumerLag,
  DeadLetterRecords,
  EvidenceMeta,
  ReplayImpact,
  ReplayRequest,
  SavepointState,
  SourceProgress,
  StateSizeTrend,
  StreamingBlock,
  StreamingCorrectness,
  WatermarkState,
} from './types.ts';
import {
  buildStateSizeRows,
  describeBlockAvailability,
  describeCheckpointStatus,
  describeCheckpointStreak,
  describeDeadLetter,
  describeExactlyOnceVerdict,
  describeLagTrend,
  describeOperationalState,
  describeReplayRequest,
  describeRestoreDrill,
  describeSkewRatio,
  describeSourceType,
  describeStateSizeTrend,
  formatLagCount,
  formatOffset,
  formatPositionDelay,
  formatStateSize,
  isBlockAvailable,
  summarizeBackpressure,
  summarizeLag,
  summarizeReplayImpact,
  summarizeSavepoints,
  summarizeSourceProgress,
  summarizeStreamingAvailability,
  summarizeWatermark,
} from './streamingCorrectness.ts';

const evidence: EvidenceMeta = {
  origin: 'demo',
  observedAt: null,
  source: '内置流处理演示数据',
  window: '流处理正确性单元测试',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

function makeLag(overrides: Partial<ConsumerLag> = {}): ConsumerLag {
  return {
    topic: 'events_raw',
    consumerGroup: 'lv-events',
    partitions: [
      { partitionId: 0, offset: 1_100, committedOffset: 1_000, lag: 100, isMaxLag: false },
      { partitionId: 1, offset: 2_100, committedOffset: 1_000, lag: 1_100, isMaxLag: true },
    ],
    totalLag: 1_200,
    maxLagPartitionId: 1,
    maxLag: 1_100,
    peakLagAt: '2026-12-03T09:00:00Z',
    collectedAt: null,
    lagTrend: 'rising',
    trendSamples: [800, 1_000, 1_200],
    sourceLabel: '内置流处理演示数据',
    note: 'lag 持续升高',
    evidence,
    ...overrides,
  };
}

function makeWatermark(overrides: Partial<WatermarkState> = {}): WatermarkState {
  return {
    currentWatermark: '2026-12-03T08:29:00Z',
    eventTimeLagSeconds: 1_860,
    outOfOrderRecords: 48_260,
    lateRecords: 12_480,
    allowedLatenessSeconds: 300,
    allowedLatenessSource: 'Flink job 配置定义 · allowedLateness=300s（CONFIG 语义）',
    lastThresholdExceededAt: '2026-12-03T08:48:00Z',
    observationWindow: '最近 30 分钟',
    note: 'late data 已进入侧输出',
    evidence,
    ...overrides,
  };
}

function makeTrend(overrides: Partial<StateSizeTrend> = {}): StateSizeTrend {
  return {
    window: '最近 40 分钟',
    sampleIntervalSeconds: 300,
    samples: [
      { sampleIndex: 1, sizeBytes: 33_420_000_000 },
      { sampleIndex: 2, sizeBytes: 35_180_000_000 },
      { sampleIndex: 3, sizeBytes: 47_480_000_000 },
    ],
    note: 'state 持续增长',
    evidence,
    ...overrides,
  };
}

function makeCheckpoints(overrides: Partial<CheckpointHistory> = {}): CheckpointHistory {
  return {
    checkpoints: [],
    latestCheckpointId: 'cp-1',
    consecutiveFailures: 2,
    failedCount: 1,
    timeoutCount: 1,
    abortedCount: 0,
    lastFailureReason: '超时',
    stateBackend: 'RocksDB',
    stateSizeTrend: makeTrend(),
    note: '演示 checkpoint 历史',
    evidence,
    ...overrides,
  };
}

function makeBackpressure(overrides: Partial<BackpressureState> = {}): BackpressureState {
  return {
    level: 'critical',
    busyPercent: 86.5,
    idlePercent: 13.5,
    subtasks: [
      { subtaskIndex: 0, busyPercent: 99.8 },
      { subtaskIndex: 5, busyPercent: 41.3 },
    ],
    busiestSubtask: 0,
    idlestSubtask: 5,
    skewRatio: 2.42,
    window: '最近 5 分钟',
    note: 'subtask 倾斜明显',
    evidence,
    ...overrides,
  };
}

function makeSavepoints(overrides: Partial<SavepointState> = {}): SavepointState {
  return {
    latestSavepoint: { savepointId: 'sp-1', createdAt: '2026-12-03T08:00:00Z', sizeBytes: 4_260_000_000, trigger: 'manual', resumable: true },
    restorePoints: [{ savepointId: 'sp-1', createdAt: '2026-12-03T08:00:00Z', sizeBytes: 4_260_000_000, trigger: 'manual', resumable: true }],
    lastDrill: { drilledAt: '2026-12-02T08:00:00Z', result: 'failed', durationMs: 900_000, restoredFrom: 'sp-0', note: '反压导致超时' },
    recoveryEstimate: {
      affectedPartitions: ['payment_raw-0', 'payment_raw-1'],
      duplicateWriteRisk: 'high',
      duplicateWriteNote: '未验证',
      estimatedRows: 2_400_000,
      downstreamAssetCount: 3,
      note: '恢复影响说明',
    },
    note: '演示 savepoint',
    evidence,
    ...overrides,
  };
}

function makeReplayImpact(overrides: Partial<ReplayImpact> = {}): ReplayImpact {
  return {
    pipelineId: 'pl-orders',
    source: 'savepoint',
    target: 'savepoint sp-1',
    checkpointId: 'sp-1',
    affectedPartitions: ['orders-cdc-0', 'orders-cdc-1'],
    affectedPartitionCount: 2,
    duplicateWriteRisk: 'low',
    duplicateWriteNote: '已验证幂等',
    outputSnapshot: 'lakeview.ods.fact_orders@841902761',
    outputSnapshotNote: '当前已知快照',
    downstreamAssetCount: 4,
    downstreamAssets: ['a', 'b'],
    maskedDownstreamCount: 1,
    impactEvaluated: true,
    impactNote: '影响说明',
    estimatedRows: 4_279_045,
    estimateNote: '上界估算',
    requiresApproval: true,
    executed: false,
    note: '仅影响分析，未执行任何重放',
    evidence,
    ...overrides,
  };
}

function makeCorrectness(overrides: Partial<StreamingCorrectness> = {}): StreamingCorrectness {
  const collected = <T>(value: T): StreamingBlock<T> => ({ collected: true, value, evidence });
  return {
    pipelineId: 'pl-events',
    pipelineName: '用户行为流式同步',
    pipelineStatus: 'running',
    operationalState: 'lag-rising',
    summary: 'lag 持续升高',
    consumerLag: collected(makeLag()),
    sourceProgress: collected({
      sourceType: 'kafka-offset', sourceName: 'events_raw', binlogPosition: 0, consumedBinlogPosition: 0,
      partition: 7, sourceOffset: 9_204_800, consumedOffset: 8_718_600, lagSeconds: 428,
      currentPosition: 'partition 7 · offset 9,204,800', consumedPosition: 'partition 7 · offset 8,718,600',
      positionSource: '演示编排', note: '位点延迟', evidence,
    }),
    watermark: collected(makeWatermark({ eventTimeLagSeconds: 6, lateRecords: 0 })),
    checkpoints: collected(makeCheckpoints()),
    savepoints: collected(makeSavepoints()),
    backpressure: collected(makeBackpressure()),
    exactlyOnce: collected({
      segments: [],
      verdict: 'partial',
      configIntentCount: 2,
      verifiedSegmentCount: 1,
      note: '部分验证',
      evidence,
    }),
    deadLetter: collected({
      topic: 'events-dlq', recordCount: 1284, schemaIncompatibleCount: 312,
      samples: [], handlingSuggestions: ['仅建议'], note: '演示 DLQ', evidence,
    }),
    note: '演示数据',
    evidence,
    ...overrides,
  };
}

/* ---------------------------------------------------------------------------
 * 数值与位点格式化
 * ------------------------------------------------------------------------- */

test('lag 计数对空值、零与超大数值都给出明确结果', () => {
  assert.equal(formatLagCount(null), '未采集');
  assert.equal(formatLagCount(undefined), '未采集');
  assert.equal(formatLagCount(Number.NaN), '未采集');
  assert.equal(formatLagCount(-1), '未采集');
  assert.equal(formatLagCount(0), '0');
  assert.equal(formatLagCount(145), '145');
  assert.equal(formatLagCount(1_842_600), '1,842,600');
  assert.equal(formatLagCount(Number.MAX_SAFE_INTEGER), '9,007,199,254,740,991');
});

test('offset 与位点延迟格式化区分零、缺失与超大值', () => {
  assert.equal(formatOffset(null), '未采集');
  assert.equal(formatOffset(-3), '未采集');
  assert.equal(formatOffset(0), 'offset 0');
  assert.equal(formatOffset(9_214_806), 'offset 9,214,806');
  assert.equal(formatOffset(Number.MAX_SAFE_INTEGER), 'offset 9,007,199,254,740,991');
  assert.equal(formatPositionDelay(null), '未采集');
  assert.equal(formatPositionDelay(-1), '未采集');
  assert.equal(formatPositionDelay(0), '0 秒');
  assert.equal(formatPositionDelay(2), '2 秒');
  assert.equal(formatPositionDelay(59.6), '1 分钟');
  assert.equal(formatPositionDelay(1_860), '31 分钟');
  assert.equal(formatPositionDelay(3_720), '1 小时 2 分');
  assert.equal(formatPositionDelay(86_400), '1 天');
  assert.equal(formatPositionDelay(90_000), '1 天 1 小时');
});

test('状态大小格式化复用字节口径并区分缺失与零', () => {
  assert.equal(formatStateSize(null), '未采集');
  assert.equal(formatStateSize(undefined), '未采集');
  assert.equal(formatStateSize(0), '0 B');
  assert.equal(formatStateSize(39_640_000_000), '36.9 GiB');
});

test('lag 趋势与摘要区分稳定、升高、未知与零 lag', () => {
  assert.deepEqual(describeLagTrend('rising'), { text: '持续升高', tone: 'danger' });
  assert.deepEqual(describeLagTrend('stable'), { text: '稳定', tone: 'positive' });
  assert.deepEqual(describeLagTrend('falling'), { text: '回落中', tone: 'info' });
  assert.deepEqual(describeLagTrend('mystery'), { text: '趋势未采集', tone: 'neutral' });
  assert.deepEqual(describeLagTrend(null), { text: '趋势未采集', tone: 'neutral' });

  const unavailable = summarizeLag(null);
  assert.equal(unavailable.available, false);
  assert.equal(unavailable.totalText, '总 lag 未采集');
  assert.match(unavailable.note, /0 不代表没有积压/);

  const zero = summarizeLag(makeLag({ totalLag: 0, maxLag: 0, maxLagPartitionId: 0, lagTrend: 'stable' }));
  assert.equal(zero.available, true);
  assert.equal(zero.totalText, '0 条');
  assert.equal(zero.tone, 'positive');
  assert.equal(zero.maxPartitionText, '分区 0（0 条）');

  const huge = summarizeLag(makeLag({ totalLag: Number.MAX_SAFE_INTEGER, maxLag: Number.MAX_SAFE_INTEGER }));
  assert.match(huge.totalText, /9,007,199,254,740,991/);

  const missingMax = summarizeLag(makeLag({ maxLagPartitionId: null }));
  assert.equal(missingMax.maxPartitionText, '最大 lag 分区未采集');
  assert.equal(summarizeLag(makeLag({ collectedAt: null })).collectedText, '演示数据未记录采集时刻');
  assert.equal(summarizeLag(makeLag({ collectedAt: '2026-12-03T09:00:00Z' })).collectedText.length > 0, true);
});

/* ---------------------------------------------------------------------------
 * CDC 位点
 * ------------------------------------------------------------------------- */

test('源位点摘要区分三种来源类型与未知类型', () => {
  assert.equal(describeSourceType('postgres-wal'), 'PostgreSQL WAL');
  assert.equal(describeSourceType('mysql-binlog'), 'MySQL Binlog');
  assert.equal(describeSourceType('kafka-offset'), 'Kafka Offset');
  assert.equal(describeSourceType('oracle-redo'), '未知来源类型');
  assert.equal(describeSourceType(null), '未知来源类型');

  const unavailable = summarizeSourceProgress(null);
  assert.equal(unavailable.available, false);
  assert.equal(unavailable.lagText, '位点延迟未采集');

  const source: SourceProgress = {
    sourceType: 'mysql-binlog', sourceName: 'wms.inventory', binlogFile: 'mysql-bin.000842',
    binlogPosition: 152_340_021, consumedBinlogFile: 'mysql-bin.000842', consumedBinlogPosition: 151_998_004,
    partition: 0, sourceOffset: 0, consumedOffset: 0, lagSeconds: 1_860,
    currentPosition: 'mysql-bin.000842:152,340,021', consumedPosition: 'mysql-bin.000842:151,998,004',
    positionSource: '演示编排', note: 'binlog 位点延迟', evidence,
  };
  const summary = summarizeSourceProgress(source);
  assert.equal(summary.typeText, 'MySQL Binlog');
  assert.match(summary.lagText, /31 分钟/);
  assert.equal(summary.lagTone, 'danger');

  assert.equal(summarizeSourceProgress({ ...source, lagSeconds: 0 }).lagTone, 'positive');
  assert.equal(summarizeSourceProgress({ ...source, lagSeconds: 120 }).lagTone, 'warning');
  assert.equal(summarizeSourceProgress({ ...source, lagSeconds: -1 }).lagText, '位点延迟未采集');
  assert.equal(summarizeSourceProgress({ ...source, currentPosition: '' }).currentText, '当前位置未采集');
});

/* ---------------------------------------------------------------------------
 * Watermark
 * ------------------------------------------------------------------------- */

test('watermark 摘要区分无 late data、超阈值与缺失配置', () => {
  const unavailable = summarizeWatermark(null);
  assert.equal(unavailable.available, false);
  assert.equal(unavailable.lateText, '乱序与 late data 未采集');
  assert.equal(unavailable.configNote, '配置意图未知');

  const late = summarizeWatermark(makeWatermark());
  assert.equal(late.available, true);
  assert.equal(late.tone, 'danger');
  assert.match(late.lagText, /31 分钟/);
  assert.match(late.lateText, /12,480/);
  assert.match(late.thresholdText, /允许最大延迟/);
  assert.match(late.exceededText, /最近超过阈值/);
  assert.match(late.configNote, /CONFIG/);

  const clean = summarizeWatermark(makeWatermark({ lateRecords: 0, lastThresholdExceededAt: null }));
  assert.equal(clean.tone, 'positive');
  assert.equal(clean.exceededText, '未记录超过阈值的事件');

  const missingThreshold = summarizeWatermark(makeWatermark({ allowedLatenessSeconds: -1 }));
  assert.equal(missingThreshold.thresholdText, '允许延迟配置未采集');
});

/* ---------------------------------------------------------------------------
 * Checkpoint 与状态大小趋势
 * ------------------------------------------------------------------------- */

test('checkpoint 状态文案覆盖全部枚举与未知值', () => {
  assert.equal(describeCheckpointStatus('completed').label, '已完成');
  assert.equal(describeCheckpointStatus('completed').tone, 'positive');
  assert.equal(describeCheckpointStatus('in-progress').label, '进行中');
  assert.equal(describeCheckpointStatus('failed').label, '失败');
  assert.equal(describeCheckpointStatus('timeout').label, '超时');
  assert.equal(describeCheckpointStatus('timeout').tone, 'danger');
  assert.equal(describeCheckpointStatus('aborted').label, '已放弃');
  assert.equal(describeCheckpointStatus('aborted').tone, 'warning');
  assert.equal(describeCheckpointStatus('mystery').label, '未知 checkpoint 状态');
  assert.equal(describeCheckpointStatus('mystery').tone, 'neutral');
  assert.equal(describeCheckpointStatus(null).label, '未知 checkpoint 状态');
});

test('连续失败文案区分未采集、零次与三次以上', () => {
  assert.equal(describeCheckpointStreak(null).text, '连续失败未采集');
  assert.equal(describeCheckpointStreak(makeCheckpoints({ consecutiveFailures: 0 })).text, '最近无连续失败');
  assert.equal(describeCheckpointStreak(makeCheckpoints({ consecutiveFailures: 0 })).tone, 'positive');
  const two = describeCheckpointStreak(makeCheckpoints({ consecutiveFailures: 2 }));
  assert.equal(two.text, '连续失败 2 次');
  assert.equal(two.tone, 'warning');
  assert.match(two.detail, /失败 1 次 · 超时 1 次/);
  const three = describeCheckpointStreak(makeCheckpoints({ consecutiveFailures: 3 }));
  assert.equal(three.tone, 'danger');
  const broken = describeCheckpointStreak(makeCheckpoints({ consecutiveFailures: Number.NaN }));
  assert.equal(broken.text, '连续失败未采集');
});

test('状态大小趋势在样本不足时不给方向结论', () => {
  const empty = describeStateSizeTrend(null);
  assert.equal(empty.available, false);
  assert.equal(empty.directionText, '趋势未采集');

  const one = describeStateSizeTrend(makeTrend({ samples: [{ sampleIndex: 1, sizeBytes: 1_000 }] }));
  assert.equal(one.available, false);
  assert.equal(one.chartable, false);
  assert.match(one.note, /样本不足（1 \/ 至少 3 个采样点）/);

  const two = describeStateSizeTrend(makeTrend({ samples: [{ sampleIndex: 1, sizeBytes: 1_000 }, { sampleIndex: 2, sizeBytes: 2_000 }] }));
  assert.equal(two.available, false);
  assert.equal(two.chartable, true);
  assert.doesNotMatch(two.directionText, /增长|下降/);

  const rising = describeStateSizeTrend(makeTrend());
  assert.equal(rising.available, true);
  assert.equal(rising.directionText, '增长');
  assert.match(rising.growthText, /^\+/);
  assert.match(rising.samplesText, /3 个采样点/);
  assert.match(rising.samplesText, /采样间隔 5 分钟/);

  const flat = describeStateSizeTrend(makeTrend({ samples: [
    { sampleIndex: 1, sizeBytes: 1_000 },
    { sampleIndex: 2, sizeBytes: 1_000 },
    { sampleIndex: 3, sizeBytes: 1_000 },
  ] }));
  assert.equal(flat.directionText, '持平');

  const zeroBase = describeStateSizeTrend(makeTrend({ samples: [
    { sampleIndex: 1, sizeBytes: 0 },
    { sampleIndex: 2, sizeBytes: 0 },
    { sampleIndex: 3, sizeBytes: 10 },
  ] }));
  assert.equal(zeroBase.growthText, '基准为 0，无法计算比例');

  const rows = buildStateSizeRows(makeTrend());
  assert.equal(rows.length, 3);
  assert.equal(rows[0].deltaText, '—');
  assert.match(rows[1].deltaText, /^\+/);
  assert.deepEqual(buildStateSizeRows(null), []);
});

/* ---------------------------------------------------------------------------
 * Savepoint 与恢复演练
 * ------------------------------------------------------------------------- */

test('恢复演练结果映射到明确语气', () => {
  assert.equal(describeRestoreDrill(null).text, '恢复演练未采集');
  assert.equal(describeRestoreDrill(null).tone, 'pending');
  assert.equal(describeRestoreDrill({ drilledAt: null, result: 'succeeded', durationMs: 0, restoredFrom: '', note: '' }).text, '恢复演练成功');
  const failed = describeRestoreDrill({ drilledAt: '2026-12-02T08:00:00Z', result: 'failed', durationMs: 900_000, restoredFrom: 'sp-0', note: '反压超时' });
  assert.equal(failed.tone, 'danger');
  assert.match(failed.detail, /反压超时/);
  assert.equal(describeRestoreDrill({ drilledAt: null, result: 'not-run', durationMs: 0, restoredFrom: '', note: '' }).tone, 'warning');
  assert.equal(describeRestoreDrill({ drilledAt: null, result: 'mystery' as never, durationMs: 0, restoredFrom: '', note: '' }).text, '未知恢复演练结果');
});

test('savepoint 摘要区分未采集、可恢复点与失败演练', () => {
  const unavailable = summarizeSavepoints(null);
  assert.equal(unavailable.available, false);
  assert.equal(unavailable.latestText, '最近 savepoint 未采集');

  const summary = summarizeSavepoints(makeSavepoints());
  assert.equal(summary.available, true);
  assert.match(summary.latestText, /sp-1/);
  assert.match(summary.pointsText, /1 个可恢复点/);
  assert.equal(summary.drillText, '恢复演练失败');
  assert.equal(summary.drillTone, 'danger');
  assert.equal(summary.riskTone, 'danger');
  assert.match(summary.estimateText, /2 个分区/);

  const pausedLike = summarizeSavepoints(makeSavepoints({
    latestSavepoint: null,
    restorePoints: [],
    recoveryEstimate: {
      affectedPartitions: [],
      duplicateWriteRisk: 'unknown',
      duplicateWriteNote: '证据未采集',
      estimatedRows: 0,
      downstreamAssetCount: 0,
      note: '分区未采集',
    },
  }));
  assert.equal(pausedLike.latestText, '最近 savepoint 未记录');
  assert.equal(pausedLike.pointsText, '可恢复点清单为空');
  assert.match(pausedLike.estimateText, /0 不代表没有影响/);
  assert.equal(pausedLike.estimateNote, '分区未采集');
  assert.equal(pausedLike.riskTone, 'pending');
});

/* ---------------------------------------------------------------------------
 * Backpressure 与倾斜
 * ------------------------------------------------------------------------- */

test('倾斜比在不可计算与各阈值区间给出明确文案', () => {
  assert.deepEqual(describeSkewRatio(null), { text: '倾斜比不可计算', tone: 'neutral', available: false });
  assert.equal(describeSkewRatio(0).available, false);
  assert.equal(describeSkewRatio(Number.NaN).available, false);
  assert.equal(describeSkewRatio(1.1).text, '倾斜比 1.10 · 基本均衡');
  assert.equal(describeSkewRatio(1.1).tone, 'positive');
  assert.equal(describeSkewRatio(1.4).tone, 'info');
  assert.equal(describeSkewRatio(1.8).tone, 'warning');
  assert.equal(describeSkewRatio(2.42).text, '倾斜比 2.42 · 严重倾斜');
  assert.equal(describeSkewRatio(2.42).tone, 'danger');
});

test('反压摘要区分未采集、严重反压与缺失 subtask', () => {
  const unavailable = summarizeBackpressure(null);
  assert.equal(unavailable.available, false);
  assert.equal(unavailable.levelText, '反压等级未采集');
  assert.match(unavailable.note, /0% 不代表没有反压/);

  const critical = summarizeBackpressure(makeBackpressure());
  assert.equal(critical.levelText, '严重反压');
  assert.equal(critical.tone, 'danger');
  assert.equal(critical.busyText, '86.5%');
  assert.equal(critical.idleText, '13.5%');
  assert.equal(critical.busiestText, 'subtask 0');
  assert.equal(critical.idlestText, 'subtask 5');
  assert.match(critical.skewText, /严重倾斜/);

  const missing = summarizeBackpressure(makeBackpressure({ busiestSubtask: null, idlestSubtask: null, busyPercent: -1 }));
  assert.equal(missing.busiestText, '最忙 subtask 未采集');
  assert.equal(missing.busyText, '未采集');
  assert.equal(describeBackpressureLevelUnknown(), '未知反压等级');
});

function describeBackpressureLevelUnknown(): string {
  return summarizeBackpressure(makeBackpressure({ level: 'mystery' as never })).levelText;
}

/* ---------------------------------------------------------------------------
 * Exactly-once 判定：绝不把配置写成已验证
 * ------------------------------------------------------------------------- */

test('exactly-once 四态文案严格区分配置与验证', () => {
  const verified = describeExactlyOnceVerdict('verified');
  assert.equal(verified.label, '已验证');
  assert.equal(verified.tone, 'positive');

  const partial = describeExactlyOnceVerdict('partial');
  assert.equal(partial.label, '部分验证');
  assert.equal(partial.tone, 'warning');

  const configured = describeExactlyOnceVerdict('configured-only');
  assert.equal(configured.label, '仅配置');
  assert.notEqual(configured.label, '已验证');
  assert.equal(configured.tone, 'danger');
  assert.match(configured.detail, /配置不等于已验证语义/);
  assert.match(configured.detail, /没有任何验证证据/);

  const unverified = describeExactlyOnceVerdict('unverified');
  assert.equal(unverified.label, '未验证');
  assert.equal(unverified.tone, 'danger');

  const unknown = describeExactlyOnceVerdict('mystery');
  assert.equal(unknown.label, '未知判定');
  assert.equal(unknown.verdict, null);
  assert.equal(describeExactlyOnceVerdict(null).label, '未知判定');
});

/* ---------------------------------------------------------------------------
 * DLQ
 * ------------------------------------------------------------------------- */

test('DLQ 摘要区分未采集、零记录与脱敏样例', () => {
  const unavailable = describeDeadLetter(null);
  assert.equal(unavailable.available, false);
  assert.equal(unavailable.countText, 'DLQ 计数未采集');

  const records: DeadLetterRecords = {
    topic: 'events-dlq', recordCount: 0, schemaIncompatibleCount: 0, lastRecordAt: null,
    samples: [], handlingSuggestions: [], note: '空 DLQ', evidence,
  };
  const empty = describeDeadLetter(records);
  assert.equal(empty.countText, '0 条');
  assert.equal(empty.lastText, '最近记录时间未记录');
  assert.equal(empty.sampleNote, '当前窗口没有毒消息样例');

  const populated = describeDeadLetter({ ...records, recordCount: 1_284, schemaIncompatibleCount: 312, samples: [
    { sampleId: 's1', failureKind: 'schema-incompatible', maskedMessage: '{"user_id":"u_****"}', maskedFields: ['user_id'], maskApplied: true },
  ] });
  assert.equal(populated.countText, '1,284 条');
  assert.equal(populated.schemaText, 'Schema 不兼容 312 条');
  assert.equal(populated.sampleNote, '1 条脱敏样例');
});

/* ---------------------------------------------------------------------------
 * 重放影响与申请
 * ------------------------------------------------------------------------- */

test('重放影响摘要强调审批与未执行边界', () => {
  const unavailable = summarizeReplayImpact(null);
  assert.equal(unavailable.available, false);
  assert.equal(unavailable.executedText, '执行状态未采集');

  const impact = summarizeReplayImpact(makeReplayImpact());
  assert.equal(impact.available, true);
  assert.match(impact.partitionText, /2 个分区/);
  assert.equal(impact.riskTone, 'positive');
  assert.equal(impact.approvalText, '需要人工审批');
  assert.equal(impact.executedText, '未执行 · executed=false');
  assert.match(impact.rowsText, /上界估算/);

  const executed = summarizeReplayImpact(makeReplayImpact({ executed: true }));
  assert.equal(executed.executedText, '已执行');

  const many = summarizeReplayImpact(makeReplayImpact({
    affectedPartitions: ['p0', 'p1', 'p2', 'p3'],
    affectedPartitionCount: 4,
    impactEvaluated: false,
    downstreamAssetCount: 0,
  }));
  assert.match(many.partitionText, /等/);
  assert.match(many.downstreamText, /0 不代表没有下游/);

  const savepointOutOfScope = summarizeReplayImpact(makeReplayImpact({ affectedPartitions: [], affectedPartitionCount: 0 }));
  assert.match(savepointOutOfScope.partitionText, /0 不代表没有影响/);
});

test('重放申请文案区分待审批与异常的已执行状态', () => {
  assert.equal(describeReplayRequest(null).title, '尚未提交重放申请');
  const pending: ReplayRequest = {
    requestId: 'replayreq-1', pipelineId: 'pl-orders', source: 'savepoint', checkpointId: 'sp-1',
    reason: '核对重放范围', requestedAt: '2026-12-03T09:00:00Z', requiresApproval: true,
    executed: false, state: 'pending', impact: makeReplayImpact(), note: '仅登记待审批申请', evidence,
  };
  const view = describeReplayRequest(pending);
  assert.equal(view.title, '重放申请已登记 · 待审批');
  assert.equal(view.tone, 'warning');
  assert.match(view.stateText, /executed=false/);

  const executed = describeReplayRequest({ ...pending, executed: true });
  assert.equal(executed.tone, 'danger');
  assert.match(executed.detail, /不应出现已执行/);
});

/* ---------------------------------------------------------------------------
 * 区块可用性、paused 降级与流处理形态
 * ------------------------------------------------------------------------- */

test('区块可用性要求 collected 且值非空', () => {
  const value = makeLag();
  assert.equal(isBlockAvailable({ collected: true, value, evidence }), true);
  assert.equal(isBlockAvailable({ collected: false, value: null, reason: '链路已暂停', evidence }), false);
  assert.equal(isBlockAvailable({ collected: true, value: null, evidence }), false, 'collected 但无值不等于可用');
  assert.equal(isBlockAvailable(null), false);

  const missing = describeBlockAvailability({ collected: false, value: null, reason: '链路已暂停（2 小时前人工暂停）', evidence }, '分区 lag');
  assert.equal(missing.available, false);
  assert.equal(missing.title, '分区 lag');
  assert.match(missing.reason, /暂停/);

  const fallback = describeBlockAvailability({ collected: false, value: null, evidence }, 'Watermark');
  assert.match(fallback.reason, /未采集/);

  const available = describeBlockAvailability({ collected: true, value, evidence }, '分区 lag');
  assert.equal(available.available, true);
  assert.equal(available.reason, '');
});

test('paused 链路的区块可用性说明未采集原因', () => {
  const paused = makeCorrectness({
    operationalState: 'paused',
    pipelineStatus: 'paused',
    consumerLag: { collected: false, value: null, reason: '链路已暂停（2 小时前人工暂停）：未采集该区块的实时数据', evidence },
    sourceProgress: { collected: false, value: null, reason: '链路已暂停：未采集 CDC 位点', evidence },
    watermark: { collected: false, value: null, reason: '链路已暂停：未采集 watermark', evidence },
    checkpoints: { collected: false, value: null, reason: '链路已暂停：未采集 checkpoint', evidence },
    backpressure: { collected: false, value: null, reason: '链路已暂停：未采集 backpressure', evidence },
    exactlyOnce: { collected: false, value: null, reason: '链路已暂停：未采集 exactly-once 覆盖', evidence },
  });
  const availability = summarizeStreamingAvailability(paused);
  assert.equal(availability.paused, true);
  assert.equal(availability.collectedCount, 2);
  assert.equal(availability.totalCount, 8);
  assert.deepEqual(availability.missingLabels, ['分区 lag', 'CDC 位点', 'Watermark', 'Checkpoint 历史', 'Backpressure', 'Exactly-once 覆盖']);
  assert.match(availability.text, /2 \/ 8 个区块已采集/);
  assert.match(availability.text, /链路已暂停/);
  assert.equal(availability.tone, 'neutral');

  const all = summarizeStreamingAvailability(makeCorrectness());
  assert.equal(all.collectedCount, 8);
  assert.equal(all.tone, 'positive');
  // 用户手动暂停但区块仍有数据时，不应伪造“未采集”提示。
  const manuallyPaused = summarizeStreamingAvailability(makeCorrectness({ pipelineStatus: 'paused' }));
  assert.equal(manuallyPaused.paused, true);
  assert.deepEqual(manuallyPaused.missingLabels, []);
  assert.equal(manuallyPaused.tone, 'positive');
  assert.equal(summarizeStreamingAvailability(null).text, '流处理区块未采集');
});

test('流处理形态文案覆盖全部枚举与未知值', () => {
  assert.equal(describeOperationalState('healthy').label, '健康');
  assert.equal(describeOperationalState('lag-rising').label, '消费积压持续升高');
  assert.equal(describeOperationalState('watermark-delay').tone, 'warning');
  assert.equal(describeOperationalState('backpressure').tone, 'danger');
  assert.equal(describeOperationalState('paused').tone, 'neutral');
  assert.equal(describeOperationalState('mystery').label, '未知流处理形态');
  assert.equal(describeOperationalState(null).tone, 'neutral');
});
