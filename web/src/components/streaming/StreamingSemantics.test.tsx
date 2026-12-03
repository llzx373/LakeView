import assert from 'node:assert/strict';
import { after, before, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createServer, type ViteDevServer } from 'vite';
import type {
  BackpressureState,
  CheckpointHistory,
  ConsumerLag,
  DeadLetterRecords,
  EvidenceMeta,
  ExactlyOnceCoverage,
  Pipeline,
  ReplayImpact,
  SavepointState,
  SourceProgress,
  StreamingBlock,
  StreamingCorrectness,
  WatermarkState,
} from '../../types.ts';

let server: ViteDevServer;

before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('../../..', import.meta.url)),
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true },
  });
});

after(async () => {
  await server.close();
});

const evidence: EvidenceMeta = {
  origin: 'demo',
  observedAt: null,
  source: '内置流处理演示数据',
  window: '流处理正确性语义测试',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

function collected<T>(value: T): StreamingBlock<T> {
  return { collected: true, value, evidence };
}

const pipeline: Pipeline = {
  id: 'pl-events',
  name: '用户行为流式同步',
  source: 'Kafka',
  target: 'Iceberg / events',
  status: 'running',
  throughput: 68420,
  latency: 216,
  parallelism: 12,
  checkpoint: '8 秒前',
  updatedAt: '2026-12-03T09:00:00Z',
};

const lag: ConsumerLag = {
  topic: 'events_raw',
  consumerGroup: 'lv-events',
  partitions: [
    { partitionId: 0, offset: 8_920_400, committedOffset: 8_800_000, lag: 120_400, isMaxLag: false },
    { partitionId: 7, offset: 9_356_200, committedOffset: 8_870_000, lag: 486_200, isMaxLag: true },
  ],
  totalLag: 606_600,
  maxLagPartitionId: 7,
  maxLag: 486_200,
  peakLagAt: '2026-12-03T08:56:00Z',
  collectedAt: null,
  lagTrend: 'rising',
  trendSamples: [480_000, 520_000, 606_600],
  sourceLabel: '内置流处理演示数据 · 演示编排 · 未调用 Kafka AdminClient（非 Kafka API 采集）',
  note: '总 lag 持续升高',
  evidence,
};

const source: SourceProgress = {
  sourceType: 'kafka-offset',
  sourceName: 'Kafka events_raw',
  binlogPosition: 0,
  consumedBinlogPosition: 0,
  partition: 7,
  sourceOffset: 9_204_800,
  consumedOffset: 8_718_600,
  lagSeconds: 428,
  currentPosition: 'partition 7 · offset 9,204,800',
  consumedPosition: 'partition 7 · offset 8,718,600',
  positionSource: '演示编排 · 未调用 Kafka AdminClient',
  note: '位点延迟 428 秒',
  evidence,
};

const watermark: WatermarkState = {
  currentWatermark: '2026-12-03T08:54:00Z',
  eventTimeLagSeconds: 6,
  outOfOrderRecords: 1_204,
  lateRecords: 12_480,
  allowedLatenessSeconds: 60,
  allowedLatenessSource: 'Flink job 配置定义 · allowedLateness=60s（CONFIG 语义）',
  lastThresholdExceededAt: '2026-12-03T08:52:00Z',
  observationWindow: '最近 15 分钟',
  note: 'late data 已进入侧输出',
  evidence,
};

const checkpoints: CheckpointHistory = {
  checkpoints: [
    { checkpointId: 'cp-events-128', triggeredAt: '2026-12-03T08:59:42Z', durationMs: 18_000, sizeBytes: 47_480_000_000, status: 'in-progress', consecutiveFailures: 3 },
    { checkpointId: 'cp-events-127', triggeredAt: '2026-12-03T08:52:00Z', durationMs: 600_000, sizeBytes: 47_020_000_000, status: 'timeout', failureReason: 'State 大小 47.0 GiB，超过 checkpointTimeout=10min', consecutiveFailures: 3 },
    { checkpointId: 'cp-events-126', triggeredAt: '2026-12-03T08:44:00Z', durationMs: 320_000, sizeBytes: 46_640_000_000, status: 'failed', failureReason: 'S3 多段上传被中断：rustfs-3 连接重置', consecutiveFailures: 2 },
  ],
  latestCheckpointId: 'cp-events-128',
  consecutiveFailures: 3,
  failedCount: 1,
  timeoutCount: 1,
  abortedCount: 0,
  lastFailureReason: 'State 大小 47.0 GiB，超过 checkpointTimeout=10min',
  stateBackend: 'RocksDB · 增量 checkpoint',
  stateSizeTrend: {
    window: '最近 40 分钟',
    sampleIntervalSeconds: 300,
    samples: [
      { sampleIndex: 1, sizeBytes: 33_420_000_000 },
      { sampleIndex: 2, sizeBytes: 39_640_000_000 },
      { sampleIndex: 3, sizeBytes: 47_480_000_000 },
    ],
    note: 'state 在 40 分钟内持续增长',
    evidence,
  },
  note: '连续 3 次 checkpoint 超时/失败',
  evidence,
};

const savepoints: SavepointState = {
  latestSavepoint: { savepointId: 'sp-events-20261203-0900', createdAt: '2026-12-03T07:00:00Z', sizeBytes: 40_210_000_000, trigger: 'manual', resumable: true },
  restorePoints: [
    { savepointId: 'sp-events-20261203-0900', createdAt: '2026-12-03T07:00:00Z', sizeBytes: 40_210_000_000, trigger: 'manual', resumable: true },
    { savepointId: 'sp-events-20261202-1200', createdAt: '2026-12-02T04:00:00Z', sizeBytes: 31_240_000_000, trigger: 'periodic', resumable: true },
  ],
  lastDrill: { drilledAt: '2026-11-30T09:00:00Z', result: 'failed', durationMs: 900_000, restoredFrom: 'sp-events-20261202-1200', note: '反压导致状态校验超时' },
  recoveryEstimate: {
    affectedPartitions: ['events_raw-0', 'events_raw-7'],
    duplicateWriteRisk: 'medium',
    duplicateWriteNote: 'sink 没有端到端幂等验证',
    estimatedRows: 4_279_045,
    downstreamAssetCount: 3,
    note: '从 savepoint 恢复会回退 12 个分区',
  },
  note: '最近一次恢复演练失败',
  evidence,
};

const backpressure: BackpressureState = {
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
  note: 'subtask 0 与 subtask 5 相差 2.42 倍',
  evidence,
};

const exactlyOnce: ExactlyOnceCoverage = {
  segments: [
    {
      stage: 'source',
      name: 'Kafka source（events_raw）',
      configIntent: 'checkpoint 完成时提交 consumer offset',
      configSource: 'Flink job 定义 · 演示（CONFIG 语义）',
      verified: true,
      verificationMethod: '从 savepoint 恢复后比对 committed offset',
      verificationNote: 'source 段已验证',
      lastVerifiedAt: '2026-11-30T09:00:00Z',
    },
    {
      stage: 'operator',
      name: 'Flink 有状态去重算子',
      configIntent: 'checkpoint exactly-once + keyed state',
      configSource: 'Flink job 定义 · 演示（CONFIG 语义）',
      verified: false,
      verificationMethod: '无验证记录',
      verificationNote: '没有状态一致性验证证据',
    },
    {
      stage: 'sink',
      name: 'Iceberg sink（user_events）',
      configIntent: '',
      configSource: '未记录配置意图',
      verified: false,
      verificationMethod: '无验证记录',
      verificationNote: '该段既没有配置意图，也没有验证证据',
    },
  ],
  verdict: 'partial',
  configIntentCount: 2,
  verifiedSegmentCount: 1,
  note: 'source 已验证，operator 与 sink 未验证',
  evidence,
};

const deadLetter: DeadLetterRecords = {
  topic: 'events-dlq',
  recordCount: 1_284,
  schemaIncompatibleCount: 312,
  lastRecordAt: '2026-12-03T08:54:00Z',
  samples: [
    {
      sampleId: 'dlq-events-8842',
      failureKind: 'schema-incompatible',
      recordedAt: '2026-12-03T08:54:00Z',
      maskedMessage: '{"event_id":"evt_****","user_id":"u_****"}',
      maskedFields: ['user_id', 'device.fingerprint'],
      maskApplied: true,
      note: 'schema v24 新增必填字段',
    },
  ],
  handlingSuggestions: ['仅建议：先确认 schema v24 的兼容性回退策略。', '仅建议：不要直接清空 DLQ。'],
  note: 'DLQ 计数与样例来自内置演示数据；处理建议未执行。',
  evidence,
};

const correctness: StreamingCorrectness = {
  pipelineId: pipeline.id,
  pipelineName: pipeline.name,
  pipelineStatus: 'running',
  operationalState: 'lag-rising',
  summary: '分区 lag 持续升高，checkpoint 连续超时',
  consumerLag: collected(lag),
  sourceProgress: collected(source),
  watermark: collected(watermark),
  checkpoints: collected(checkpoints),
  savepoints: collected(savepoints),
  backpressure: collected(backpressure),
  exactlyOnce: collected(exactlyOnce),
  deadLetter: collected(deadLetter),
  note: '演示数据 · 未连接 Kafka / Flink / CDC 运行时；配置意图与验证证据分列。',
  evidence,
};

const replayImpact: ReplayImpact = {
  pipelineId: pipeline.id,
  source: 'savepoint',
  target: 'savepoint sp-events-20261203-0900',
  checkpointId: 'sp-events-20261203-0900',
  affectedPartitions: ['events_raw-0', 'events_raw-7'],
  affectedPartitionCount: 2,
  duplicateWriteRisk: 'medium',
  duplicateWriteNote: '只有部分链路段有验证证据',
  outputSnapshot: 'lakeview.dwd.user_events@903118472',
  outputSnapshotNote: '当前已知输出快照',
  downstreamAssetCount: 3,
  downstreamAssets: ['user_events_daily'],
  maskedDownstreamCount: 0,
  impactEvaluated: true,
  impactNote: '从 savepoint 重放会回退全部分区',
  estimatedRows: 4_279_045,
  estimateNote: '按最近一次运行输出行数估算',
  requiresApproval: true,
  executed: false,
  note: '仅影响分析，未执行任何重放',
  evidence,
};

const pausedCorrectness: StreamingCorrectness = {
  ...correctness,
  pipelineId: 'pl-archive',
  pipelineName: '历史订单归档',
  pipelineStatus: 'paused',
  operationalState: 'paused',
  summary: '链路已暂停：8 个区块中 6 个未采集',
  consumerLag: { collected: false, value: null, reason: '链路已暂停（2 小时前人工暂停）：未采集分区 lag', evidence },
  sourceProgress: { collected: false, value: null, reason: '链路已暂停：未采集 CDC 位点', evidence },
  watermark: { collected: false, value: null, reason: '链路已暂停：未采集 watermark', evidence },
  checkpoints: { collected: false, value: null, reason: '链路已暂停：未采集 checkpoint 历史', evidence },
  backpressure: { collected: false, value: null, reason: '链路已暂停：未采集 backpressure', evidence },
  exactlyOnce: { collected: false, value: null, reason: '链路已暂停：未采集 exactly-once 覆盖', evidence },
};

test('流处理正确性视图按块展示证据、表格与重放未执行边界', async () => {
  const { StreamingCorrectnessView } = await server.ssrLoadModule('/src/components/streaming/StreamingCorrectness.tsx');
  const html = renderToStaticMarkup(createElement(StreamingCorrectnessView, {
    pipeline,
    correctness,
    state: 'collected',
    reason: '',
    evidence,
    replay: replayImpact,
    replayState: 'collected',
    replayReason: '',
    onRefresh: () => {},
    onRequestReplay: () => {},
  }));

  assert.match(html, /aria-label="流处理正确性摘要"/);
  assert.match(html, /消费积压持续升高/);
  assert.match(html, /8 个区块全部已采集/);

  assert.match(html, /aria-label="分区消费积压"/);
  assert.match(html, /<caption>分区消费积压：分区 ID、当前 offset、已提交 offset、lag 与最大 lag 标记<\/caption>/);
  assert.match(html, /class="is-max-lag"/);
  assert.match(html, /events_raw-7/);
  assert.match(html, /486,200/);

  assert.match(html, /aria-label="源位点进度"/);
  assert.match(html, /Kafka Offset/);
  assert.match(html, /partition 7 · offset 9,204,800/);

  assert.match(html, /aria-label="Watermark 与 late data"/);
  assert.match(html, /乱序 1,204 条 · late data 12,480 条/);
  assert.match(html, /允许最大延迟 1 分钟/);
  assert.match(html, /CONFIG 语义/);

  assert.match(html, /aria-label="Checkpoint 历史与状态大小"/);
  assert.match(html, /<caption>Checkpoint 历史：ID、触发时间、持续时间、大小、状态、连续失败与原因<\/caption>/);
  assert.match(html, /cp-events-127/);
  assert.match(html, /连续失败 3 次/);
  assert.match(html, /<svg[^>]*role="img"[^>]*aria-labelledby="[^"]+-title [^"]+-desc"/);
  assert.match(html, /<title id="[^"]+-title">State backend 状态大小趋势图<\/title>/);
  assert.match(html, /<desc id="[^"]+-desc">3 个采样点/);
  assert.match(html, /<caption>State backend 状态大小等价数据表：采样序号、大小与环比<\/caption>/);
  assert.match(html, /第 3 个采样/);

  assert.match(html, /aria-label="Savepoint 与恢复演练"/);
  assert.match(html, /恢复演练失败/);
  assert.match(html, /sp-events-20261203-0900/);

  assert.match(html, /aria-label="反压与 subtask 倾斜"/);
  assert.match(html, /严重反压/);
  assert.match(html, /倾斜比 2\.42 · 严重倾斜/);
  assert.match(html, /subtask 0/);

  assert.match(html, /aria-label="Exactly-once 覆盖矩阵"/);
  assert.match(html, /<caption>Exactly-once 覆盖矩阵：链路段、配置意图（CONFIG 语义）与验证证据分列<\/caption>/);
  assert.match(html, /<th scope="col">配置意图<\/th>/);
  assert.match(html, /<th scope="col">验证证据<\/th>/);
  assert.match(html, /部分验证/);
  assert.match(html, /仅配置/);
  assert.match(html, /未验证/);
  assert.match(html, /checkpoint 完成时提交 consumer offset/);

  assert.match(html, /aria-label="DLQ 与毒消息"/);
  assert.match(html, /events-dlq/);
  assert.match(html, /u_\*\*\*\*/);
  assert.match(html, /已脱敏/);
  assert.match(html, /仅建议，未执行/);

  assert.match(html, /aria-label="重放影响与申请"/);
  assert.match(html, /未执行 · executed=false/);
  assert.match(html, /需要人工审批/);
  assert.match(html, /重复写入风险中/);
  assert.match(html, /申请重放/);
  assert.match(html, /只登记 · 不执行/);
  assert.doesNotMatch(html, /已执行 · executed=true/);
  assert.match(html, /证据来源：DEMO · 演示数据/);
});

test('paused 链路的未采集区块给出原因而不是空表', async () => {
  const { StreamingCorrectnessView } = await server.ssrLoadModule('/src/components/streaming/StreamingCorrectness.tsx');
  const html = renderToStaticMarkup(createElement(StreamingCorrectnessView, {
    pipeline: { ...pipeline, id: 'pl-archive', name: '历史订单归档', status: 'paused' },
    correctness: pausedCorrectness,
    state: 'collected',
    reason: '',
    evidence,
    replay: null,
    replayState: 'not-collected',
    replayReason: '没有可恢复点，无法分析重放影响',
    onRefresh: () => {},
    onRequestReplay: () => {},
  }));
  assert.match(html, /链路已暂停/);
  assert.match(html, /链路已暂停（2 小时前人工暂停）：未采集分区 lag/);
  assert.match(html, /2 \/ 8 个区块已采集/);
  assert.match(html, /分区 lag、CDC 位点、Watermark、Checkpoint 历史、Backpressure、Exactly-once 覆盖 未采集/);
  assert.match(html, /data-state-panel/);
  assert.doesNotMatch(html, /<caption>分区消费积压/);
  assert.doesNotMatch(html, /<caption>Checkpoint 历史/);
  // 暂停链路仍保留可恢复点与 DLQ 存量。
  assert.match(html, /aria-label="Savepoint 与恢复演练"/);
  assert.match(html, /aria-label="DLQ 与毒消息"/);
  assert.match(html, /没有可恢复点，无法分析重放影响/);
});

test('未采集时显示空状态而不是伪造区块', async () => {
  const { StreamingCorrectnessView } = await server.ssrLoadModule('/src/components/streaming/StreamingCorrectness.tsx');
  const html = renderToStaticMarkup(createElement(StreamingCorrectnessView, {
    pipeline,
    correctness: null,
    state: 'not-collected',
    reason: '链路已存在，但尚未采集流处理正确性数据',
    evidence,
    replay: null,
    replayState: 'not-collected',
    replayReason: '尚未采集流处理正确性数据，无法分析重放影响',
    onRefresh: () => {},
    onRequestReplay: () => {},
  }));
  assert.match(html, /未采集/);
  assert.match(html, /链路已存在，但尚未采集流处理正确性数据/);
  assert.doesNotMatch(html, /<table/);
  assert.doesNotMatch(html, /8 \/ 8 个区块已采集/);
});

test('重放确认对话框声明未执行边界并提供 savepoint / offset 两种起点', async () => {
  const { ReplayRequestDialog } = await server.ssrLoadModule('/src/components/streaming/ReplayRequestDialog.tsx');
  const withSavepoints = renderToStaticMarkup(createElement(ReplayRequestDialog, {
    pipeline,
    impact: replayImpact,
    savepoints,
    onSubmit: async () => { throw new Error('not used'); },
    onClose: () => {},
  }));
  assert.match(withSavepoints, /<dialog[^>]*class="modal-layer replay-request-layer"[^>]*aria-modal="true"[^>]*aria-label="重放申请 · 用户行为流式同步"/);
  assert.match(withSavepoints, /aria-labelledby="replay-request-title"/);
  assert.match(withSavepoints, /当前未连接重放通道/);
  assert.match(withSavepoints, /不会执行任何重放/);
  assert.match(withSavepoints, /只登记 · 不执行/);
  assert.match(withSavepoints, /影响范围（提交前分析）/);
  assert.match(withSavepoints, /aria-label="选择可恢复点"/);
  assert.match(withSavepoints, /aria-label="重放原因"/);
  assert.match(withSavepoints, /aria-label="关闭重放申请对话框"/);
  assert.match(withSavepoints, /未执行 · executed=false/);

  const withoutSavepoints = renderToStaticMarkup(createElement(ReplayRequestDialog, {
    pipeline,
    impact: replayImpact,
    savepoints: null,
    onSubmit: async () => { throw new Error('not used'); },
    onClose: () => {},
  }));
  assert.match(withoutSavepoints, /aria-label="重放起始 offset"/);
  assert.match(withoutSavepoints, /未采集可恢复点/);
  assert.match(withoutSavepoints, /<input type="radio" disabled="" name="replay-source" value="savepoint"\/>/);
});
