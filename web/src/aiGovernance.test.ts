import assert from 'node:assert/strict';
import test from 'node:test';
import {
  describeAIAssetKind,
  describeAIAssetStatus,
  describeAICost,
  describeAssetAIContext,
  describeEvidenceConfidence,
  describeExposureRisk,
  describeGovernanceFlag,
  describePolicyCoverage,
  describeSensitiveColumn,
  describeTraceNodeKind,
  describeTraceNodeStatus,
  describeTraceState,
  formatAICallCount,
  formatAIErrorRate,
  formatAILatency,
  formatAITimestamp,
  formatTraceDuration,
  formatTokenUsage,
  groupEndToEndChain,
  sortConsumersByRisk,
  sortTraceNodes,
  summarizeAIAssets,
  summarizeAIConfigChange,
  summarizeAITrace,
  summarizeAssetConsumers,
  summarizeCallMetrics,
  summarizeSensitiveExposure,
} from './aiGovernance.ts';
import type {
  AIAssetSummary,
  AICallMetrics,
  AIConfigChange,
  AICostEstimate,
  AIChainEdge,
  AIChainNode,
  AIExecutionTrace,
  AISensitiveExposure,
  AITraceNode,
  AssetAIContext,
  AssetAIConsumer,
  EvidenceMeta,
  SensitiveColumnExposure,
} from './types.ts';

const evidence: EvidenceMeta = {
  origin: 'demo',
  observedAt: null,
  source: '内置 AI 资产演示数据',
  window: 'AI 治理纯函数测试',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

function traceNode(overrides: Partial<AITraceNode> = {}): AITraceNode {
  return {
    id: 'node-1',
    kind: 'tool-call',
    label: '查询语义指标',
    startedAt: '2026-12-04T01:00:00Z',
    endedAt: '2026-12-04T01:00:01Z',
    status: 'ok',
    detail: '调用 semantic_query',
    matchField: 'requestKey',
    confidence: 'confirmed',
    confidenceLabel: '已关联证据',
    confidenceNote: '对象级引用可核对',
    evidence,
    ...overrides,
  };
}

function cost(overrides: Partial<AICostEstimate> = {}): AICostEstimate {
  return {
    category: 'model-inference',
    basis: 'estimate',
    amountCny: 1230,
    currency: 'CNY',
    isEstimate: true,
    isBill: false,
    pricingBasis: '按输入 0.04 元/千 Token、输出 0.12 元/千 Token 估算',
    delayHours: 1,
    delayNote: '估算延迟 1 小时',
    nonBillingNote: '这是估算值，不是账单项',
    evidence,
    ...overrides,
  };
}

function calls(overrides: Partial<AICallMetrics> = {}): AICallMetrics {
  return {
    state: 'collected',
    sampleState: 'sufficient',
    window: '近 7 天',
    callCount: 1284600,
    minSamples: 500,
    tokens: { inputTokens: 18420000, outputTokens: 4110000, totalTokens: 22530000 },
    latencyP50Ms: 42,
    latencyP95Ms: 118,
    errorRate: 0.0042,
    cost: cost(),
    note: '估算口径',
    evidence,
    ...overrides,
  };
}

function exposure(overrides: Partial<AISensitiveExposure> = {}): AISensitiveExposure {
  return {
    accessesSensitive: true,
    scanState: 'collected',
    threshold: 0.7,
    columns: [
      {
        assetId: 'customer',
        assetName: 'customer_360',
        column: 'customer_id',
        tag: 'pii',
        source: 'manual',
        confidence: 0.98,
        lowConfidence: false,
        lastScannedAt: null,
      },
    ],
    lowConfidenceCount: 0,
    policyCoverage: 'covered',
    policyNote: '四类策略均已强制生效',
    rowFilterState: 'enforced',
    columnMaskState: 'enforced',
    tagPolicyState: 'enforced',
    projectionState: 'enforced',
    sensitiveAccessCount7d: 118240,
    accessWindow: '近 7 天',
    riskLevel: 'low',
    riskReasons: ['存在高置信度敏感列，行 / 列策略已完整覆盖。'],
    note: '演示敏感暴露',
    evidence,
    ...overrides,
  };
}

function summary(overrides: Partial<AIAssetSummary> = {}): AIAssetSummary {
  return {
    id: 'model-churn-propensity',
    name: 'churn_propensity_v3',
    kind: 'model',
    version: 'v3',
    owner: '增长算法组 · 林越',
    status: 'active',
    callCount: 1284600,
    callSampleState: 'sufficient',
    totalTokens: 22530000,
    exposureRisk: 'low',
    policyCoverage: 'covered',
    sensitiveColumnCount: 2,
    lowConfidenceCount: 0,
    estimatedCostCny: 1230,
    costIsEstimate: true,
    traceState: 'field-match',
    governanceFlags: [],
    governanceNote: '未发现治理标记',
    evidence,
    ...overrides,
  };
}

function chainNode(overrides: Partial<AIChainNode> = {}): AIChainNode {
  return {
    nodeId: 'orders',
    name: 'fact_orders',
    kind: 'table',
    namespace: 'lakeview.ods',
    owner: '交易数据域',
    source: 'lineage',
    inLineage: true,
    registered: false,
    note: '',
    evidence,
    ...overrides,
  };
}

function chainEdge(overrides: Partial<AIChainEdge> = {}): AIChainEdge {
  return {
    fromNodeId: 'orders',
    toNodeId: 'model-churn-propensity',
    source: 'declared-dependency',
    purpose: '订单事实作为训练数据',
    confidence: 'confirmed',
    evidence,
    ...overrides,
  };
}

function consumer(overrides: Partial<AssetAIConsumer> = {}): AssetAIConsumer {
  return {
    assetId: 'model-fraud-detection',
    name: 'fraud_detection_v2',
    kind: 'model',
    version: 'v2',
    owner: '风控算法组 · 韩沐',
    status: 'active',
    purpose: '订单客户与履约仓用于关联分析',
    callCount: 486200,
    sampleState: 'sufficient',
    totalTokens: 10950000,
    exposureRisk: 'medium',
    policyCoverage: 'partial',
    sensitiveColumnCount: 2,
    lowConfidenceCount: 0,
    traceState: 'field-match',
    governanceFlags: ['sensitive-exposure'],
    evidence,
    ...overrides,
  };
}

function assetContext(overrides: Partial<AssetAIContext> = {}): AssetAIContext {
  return {
    assetId: 'orders',
    assetName: 'fact_orders',
    namespace: 'lakeview.ods',
    consumers: [consumer()],
    exposure: {
      consumerCount: 1,
      sensitiveConsumerCount: 1,
      attentionCount: 0,
      maxRisk: 'medium',
      riskCounts: [
        { level: 'low', count: 0 },
        { level: 'medium', count: 1 },
        { level: 'high', count: 0 },
        { level: 'critical', count: 0 },
        { level: 'undetermined', count: 0 },
      ],
      coverageCounts: [
        { coverage: 'covered', count: 0 },
        { coverage: 'partial', count: 1 },
        { coverage: 'uncovered', count: 0 },
        { coverage: 'not-collected', count: 0 },
      ],
      sensitiveColumns: [],
      lowConfidenceCount: 0,
      totalTokens: 10950000,
      note: '1 个 AI 资产直接消费 fact_orders',
      evidence,
    },
    chain: { state: 'collected', nodes: [], edges: [], note: '链路', evidence },
    note: '资产 AI 上下文',
    evidence,
    ...overrides,
  };
}

/* ---------------------------------------------------------------------------
 * 枚举文案
 * ------------------------------------------------------------------------- */

test('AI 资产类型与状态文案覆盖已知值并对未知值显式降级', () => {
  assert.equal(describeAIAssetKind('model').label, '模型');
  assert.equal(describeAIAssetKind('agent').label, 'Agent');
  assert.equal(describeAIAssetKind('vector-index').label, '向量索引');
  assert.equal(describeAIAssetKind('endpoint').label, '服务端点');
  assert.equal(describeAIAssetKind('llm').kind, null);
  assert.match(describeAIAssetKind('llm').label, /未知/);
  assert.equal(describeAIAssetKind(null).kind, null);
  assert.match(describeAIAssetKind(undefined).hint, /不能按模型或 Agent/);

  assert.equal(describeAIAssetStatus('active').label, '使用中');
  assert.equal(describeAIAssetStatus('deprecated').label, '已弃用');
  assert.match(describeAIAssetStatus('deprecated').hint, /不等于已下线/);
  assert.equal(describeAIAssetStatus('retired').status, null);
  assert.match(describeAIAssetStatus('').label, /未知/);
});

test('策略覆盖四态文案；未采集必须写明不能视为已安全', () => {
  const covered = describePolicyCoverage('covered');
  assert.equal(covered.label, '已覆盖');
  assert.equal(covered.safeLooking, true);
  const partial = describePolicyCoverage('partial');
  assert.equal(partial.label, '部分覆盖');
  assert.equal(partial.safeLooking, false);
  const uncovered = describePolicyCoverage('uncovered');
  assert.equal(uncovered.label, '未覆盖');
  assert.equal(uncovered.tone, 'danger');
  const notCollected = describePolicyCoverage('not-collected');
  assert.equal(notCollected.label, '策略未采集');
  assert.equal(notCollected.safeLooking, false);
  assert.match(notCollected.hint, /不能视为已安全/);
  const unknown = describePolicyCoverage('unknown');
  assert.equal(unknown.coverage, null);
  assert.match(unknown.hint, /不能视为已安全/);
  assert.equal(describePolicyCoverage(null).safeLooking, false);
});

test('风险等级文案：undetermined 需要优先处理且不能当作低风险', () => {
  assert.equal(describeExposureRisk('low').label, '低风险');
  assert.equal(describeExposureRisk('low').attention, false);
  assert.equal(describeExposureRisk('medium').attention, false);
  assert.equal(describeExposureRisk('high').attention, true);
  assert.match(describeExposureRisk('high').label, /建议/);
  assert.equal(describeExposureRisk('critical').attention, true);
  const undetermined = describeExposureRisk('undetermined');
  assert.equal(undetermined.label, '无法判定');
  assert.equal(undetermined.attention, true);
  assert.match(undetermined.hint, /不能视为已安全/);
  const unknown = describeExposureRisk('severe');
  assert.equal(unknown.level, null);
  assert.equal(unknown.attention, true);
});

test('敏感列文案标注低置信度建议与未知标签', () => {
  const column: SensitiveColumnExposure = {
    assetId: 'orders',
    assetName: 'fact_orders',
    column: 'payload',
    tag: 'financial',
    source: 'automated-scanner',
    confidence: 0.58,
    lowConfidence: true,
    lastScannedAt: null,
  };
  const described = describeSensitiveColumn(column);
  assert.equal(described.column, 'payload');
  assert.match(described.text, /财务敏感/);
  assert.match(described.text, /自动扫描/);
  assert.match(described.text, /58%/);
  assert.match(described.text, /低置信度建议/);
  assert.equal(described.lowConfidence, true);

  const unknown = describeSensitiveColumn({
    ...column,
    column: '',
    tag: 'unknown-tag',
    source: 'unknown-source',
    confidence: Number.NaN,
    lowConfidence: false,
  });
  assert.equal(unknown.column, '列名未采集');
  assert.match(unknown.tagLabel, /未知标签/);
  assert.match(unknown.sourceLabel, /未知来源/);
  assert.equal(unknown.confidenceText, '置信度未采集');

  const empty = describeSensitiveColumn(null);
  assert.equal(empty.column, '列名未采集');
  assert.equal(empty.lowConfidence, false);
});

/* ---------------------------------------------------------------------------
 * 调用、Token 与成本
 * ------------------------------------------------------------------------- */

test('调用量格式化区分未采集、零调用与样本不足', () => {
  assert.equal(formatAICallCount(null, 'sufficient'), '未采集');
  assert.equal(formatAICallCount(undefined), '未采集');
  assert.equal(formatAICallCount(0, 'sufficient'), '0 次');
  assert.equal(formatAICallCount(0, 'insufficient-samples'), '0 次（样本不足）');
  assert.equal(formatAICallCount(1284600, 'sufficient'), '1,284,600 次');
  assert.equal(formatAICallCount(Number.NaN, 'sufficient'), '未采集');
});

test('Token 文案校验合计与分项一致', () => {
  const consistent = formatTokenUsage({ inputTokens: 18420000, outputTokens: 4110000, totalTokens: 22530000 });
  assert.equal(consistent.available, true);
  assert.equal(consistent.consistent, true);
  assert.match(consistent.text, /18,420,000 输入/);
  assert.match(consistent.text, /4,110,000 输出/);
  assert.match(consistent.text, /22,530,000 合计/);

  const inconsistent = formatTokenUsage({ inputTokens: 100, outputTokens: 20, totalTokens: 130 });
  assert.equal(inconsistent.consistent, false);
  assert.match(inconsistent.totalText, /不一致/);
  assert.match(inconsistent.text, /需回查计量口径/);

  const missing = formatTokenUsage(null);
  assert.equal(missing.available, false);
  assert.equal(missing.text, 'Token 未采集');
  assert.equal(formatTokenUsage({ inputTokens: 1, outputTokens: 1, totalTokens: Number.NaN }).available, false);
});

test('延迟与错误率在样本不足时不给确定结论', () => {
  assert.equal(formatAILatency(42, 118, 'sufficient'), 'P50 42 ms · P95 118 ms');
  assert.match(formatAILatency(12, 38, 'insufficient-samples'), /样本不足/);
  assert.equal(formatAILatency(null, null, 'sufficient'), '延迟未采集');
  assert.equal(formatAIErrorRate(0.0042, 'sufficient'), '0.42%');
  assert.equal(formatAIErrorRate(0, 'sufficient'), '0.00%');
  assert.equal(formatAIErrorRate(null, 'insufficient-samples'), '样本不足，未给出错误率');
  assert.equal(formatAIErrorRate(null, 'sufficient'), '错误率未采集');
  assert.equal(formatAIErrorRate(Number.NaN, 'not-collected'), '错误率未采集');
});

test('成本估算文案必须同时说明估算、非账单与数据延迟', () => {
  const described = describeAICost(cost(), 'sufficient');
  assert.equal(described.available, true);
  assert.match(described.amountText, /1,230\.00 CNY/);
  assert.match(described.text, /非账单口径/);
  assert.match(described.text, /数据延迟约 1 小时/);
  assert.match(described.estimateNote, /估算成本，不是账单/);

  const bill = describeAICost(cost({ isBill: true }), 'sufficient');
  assert.match(bill.nonBillingText, /标记为账单口径/);

  const notEstimate = describeAICost(cost({ isEstimate: false }), 'sufficient');
  assert.match(notEstimate.estimateNote, /未标记为估算/);

  const insufficient = describeAICost(null, 'insufficient-samples');
  assert.equal(insufficient.available, false);
  assert.equal(insufficient.amountText, '样本不足，未给出成本');
  assert.match(insufficient.text, /样本不足/);

  const missing = describeAICost(null, null);
  assert.equal(missing.amountText, '成本未采集');
  assert.match(missing.text, /不能据此认为没有调用成本/);

  const noDelay = describeAICost(cost({ delayHours: 0 }), 'sufficient');
  assert.equal(noDelay.delayText, '数据延迟未采集');
});

test('调用与成本整块摘要覆盖空值、样本不足与零调用', () => {
  const empty = summarizeCallMetrics(null);
  assert.equal(empty.available, false);
  assert.equal(empty.callCountText, '未采集');
  assert.match(empty.note, /未采集/);

  const insufficient = summarizeCallMetrics(calls({
    sampleState: 'insufficient-samples',
    callCount: 312,
    errorRate: null,
    cost: null,
    reason: '样本不足：调用样本少于最小样本量。',
  }));
  assert.equal(insufficient.sample.insufficient, true);
  assert.equal(insufficient.errorRateText, '样本不足，未给出错误率');
  assert.equal(insufficient.cost.amountText, '样本不足，未给出成本');
  assert.match(insufficient.callCountText, /312 次/);
  assert.ok(insufficient.reasons.some((reason) => /样本不足/.test(reason)));

  const zero = summarizeCallMetrics(calls({ callCount: 0, errorRate: null, cost: null, sampleState: 'insufficient-samples' }));
  assert.equal(zero.callCountText, '0 次（样本不足）');

  const notCollected = summarizeCallMetrics({
    ...calls(),
    state: 'not-collected',
    sampleState: 'not-collected',
    callCount: null,
    tokens: null,
    errorRate: null,
    cost: null,
    reason: '调用计量未接入',
  });
  assert.equal(notCollected.available, false);
  assert.equal(notCollected.callCountText, '未采集');
  assert.equal(notCollected.errorRateText, '错误率未采集');
});

/* ---------------------------------------------------------------------------
 * 敏感暴露
 * ------------------------------------------------------------------------- */

test('敏感暴露摘要：未采集与策略未采集都不能显示为安全', () => {
  const empty = summarizeSensitiveExposure(null);
  assert.equal(empty.available, false);
  assert.equal(empty.safeLooking, false);
  assert.match(empty.note, /不能视为已安全/);

  const notCollectedPolicy = summarizeSensitiveExposure(exposure({
    policyCoverage: 'not-collected',
    riskLevel: 'undetermined',
    riskReasons: ['策略未采集：无法确认行过滤与列脱敏是否覆盖敏感列，不能视为已安全。'],
  }));
  assert.equal(notCollectedPolicy.coverage.label, '策略未采集');
  assert.equal(notCollectedPolicy.risk.label, '无法判定');
  assert.equal(notCollectedPolicy.safeLooking, false);

  const lowCovered = summarizeSensitiveExposure(exposure());
  assert.equal(lowCovered.safeLooking, true);
  assert.equal(lowCovered.risk.label, '低风险');
  assert.equal(lowCovered.columnsText, 'customer_id');
  assert.match(lowCovered.accessCountText, /118,240 次/);

  const suggestion = summarizeSensitiveExposure(exposure({
    columns: [
      {
        assetId: 'orders',
        assetName: 'fact_orders',
        column: 'payload',
        tag: 'financial',
        source: 'automated-scanner',
        confidence: 0.58,
        lowConfidence: true,
        lastScannedAt: null,
      },
    ],
    lowConfidenceCount: 1,
    policyCoverage: 'uncovered',
    riskLevel: 'high',
    riskReasons: ['仅有低置信度分类：按复核建议处理，不能当作确定结论。'],
  }));
  assert.equal(suggestion.safeLooking, false);
  assert.match(suggestion.lowConfidenceText, /1 列仅有低置信度分类/);
  assert.match(suggestion.risk.label, /建议/);

  const scanMissing = summarizeSensitiveExposure(exposure({
    scanState: 'not-collected',
    accessesSensitive: false,
    columns: [],
    lowConfidenceCount: 0,
    policyCoverage: 'covered',
    riskLevel: 'undetermined',
  }));
  assert.match(scanMissing.accessText, /敏感分类未采集/);
  assert.equal(scanMissing.safeLooking, false);
  assert.equal(scanMissing.columnsText, '未采集');

  const noSensitive = summarizeSensitiveExposure(exposure({
    scanState: 'empty',
    accessesSensitive: false,
    columns: [],
    riskLevel: 'low',
  }));
  assert.equal(noSensitive.columnsText, '无敏感列');
  assert.equal(noSensitive.safeLooking, true);
});

/* ---------------------------------------------------------------------------
 * 配置变更
 * ------------------------------------------------------------------------- */

test('配置变更差异摘要区分真实变更与未变更项', () => {
  const change: AIConfigChange = {
    id: 'change-copilot-tools',
    changedAt: '2026-11-28T09:00:00Z',
    changedBy: '许晨（增长平台组）',
    items: [
      { kind: 'tool-set', label: '工具集', before: 'semantic_query', after: 'semantic_query, run_order_lookup', changed: true },
      { kind: 'system-prompt', label: '系统提示', before: '只回答语义指标问题', after: '只回答语义指标问题', changed: true },
    ],
    summary: '',
    evidence,
  };
  const described = summarizeAIConfigChange(change);
  assert.equal(described.changed.length, 1);
  assert.equal(described.unchanged.length, 1, '前后值相同必须以值为准，不能只信 changed 标记');
  assert.match(described.changedText, /变更 1 项/);
  assert.match(described.text, /工具集/);
  assert.match(described.text, /未变更 1 项/);
  assert.match(described.changedAtText, /2026-11-28/);
  assert.equal(described.changedBy, '许晨（增长平台组）');

  const unchanged = summarizeAIConfigChange({
    ...change,
    items: [{ kind: 'model-version', label: '模型版本', before: 'v3', after: 'v3', changed: false }],
    summary: '',
  });
  assert.equal(unchanged.changed.length, 0);
  assert.match(unchanged.text, /未发生配置变更/);

  const empty = summarizeAIConfigChange(null);
  assert.equal(empty.changedAtText, '未采集');
  assert.match(empty.text, /配置变更未采集/);
  assert.equal(empty.changedBy, '操作人未登记');
});

test('时间与时长格式化对空值、非法值显式降级', () => {
  assert.equal(formatAITimestamp(null), '未采集');
  assert.equal(formatAITimestamp('not-a-date'), '时间无法解析');
  assert.match(formatAITimestamp('2026-12-04T01:00:00Z'), /2026-12-04/);
  assert.equal(formatTraceDuration(traceNode()), '1.00 s');
  assert.equal(formatTraceDuration(traceNode({ startedAt: '2026-12-04T01:00:02Z', endedAt: '2026-12-04T01:00:01Z' })), '时长异常（结束早于开始）');
  assert.equal(formatTraceDuration(traceNode({ startedAt: 'bad', endedAt: 'bad' })), '时长未采集');
  assert.equal(formatTraceDuration(null), '时长未采集');
});

/* ---------------------------------------------------------------------------
 * 执行 Trace
 * ------------------------------------------------------------------------- */

test('执行 Trace 排序按开始时间升序，非法时间排在最后且入参不被修改', () => {
  const nodes = [
    traceNode({ id: 'c', startedAt: '2026-12-04T01:00:03Z' }),
    traceNode({ id: 'a', startedAt: '2026-12-04T01:00:01Z' }),
    traceNode({ id: 'bad', startedAt: 'not-a-date' }),
    traceNode({ id: 'b', startedAt: '2026-12-04T01:00:02Z' }),
  ];
  const sorted = sortTraceNodes(nodes);
  assert.deepEqual(sorted.map((node) => node.id), ['a', 'b', 'c', 'bad']);
  assert.deepEqual(nodes.map((node) => node.id), ['c', 'a', 'bad', 'b'], '入参不能被就地排序');
  assert.deepEqual(sortTraceNodes(null), []);
});

test('执行 Trace 摘要固定披露字段匹配关联并统计失败节点', () => {
  const trace: AIExecutionTrace = {
    state: 'collected',
    traceState: 'field-match',
    traceStateLabel: '字段匹配关联 · 非分布式 Trace',
    explanation: '没有接入分布式追踪',
    distributedTrace: false,
    matchFields: ['aiAssetId', 'requestKey'],
    nodes: [
      traceNode({ id: 'n2', startedAt: '2026-12-04T01:00:02Z', status: 'error' }),
      traceNode({ id: 'n1', startedAt: '2026-12-04T01:00:01Z' }),
    ],
    note: '字段匹配',
    evidence,
  };
  const described = summarizeAITrace(trace);
  assert.equal(described.available, true);
  assert.deepEqual(described.nodes.map((node) => node.id), ['n1', 'n2']);
  assert.equal(described.errorCount, 1);
  assert.match(described.text, /字段匹配关联，非分布式 Trace/);
  assert.match(described.statusText, /1 个失败/);
  assert.equal(described.traceState.distributed, false);

  const state = describeTraceState('distributed', true);
  assert.equal(state.known, false);
  assert.equal(state.distributed, true);
  assert.match(state.label, /未采集/);
  assert.match(state.explanation, /traceId/);

  const missing = summarizeAITrace(null);
  assert.equal(missing.available, false);
  assert.match(missing.text, /不能据此判断调用链路/);

  const notCollected = summarizeAITrace({ ...trace, state: 'not-collected', reason: '执行记录未接入', nodes: [] });
  assert.equal(notCollected.available, false);
  assert.equal(notCollected.reason, '执行记录未接入');
});

test('执行节点类型、状态与关联置信度文案对未知值降级', () => {
  assert.equal(describeTraceNodeKind('tool-call').label, '工具调用');
  assert.equal(describeTraceNodeKind('data-read').label, '数据读取');
  assert.equal(describeTraceNodeKind('model-call').label, '模型调用');
  assert.equal(describeTraceNodeKind('return').label, '返回');
  assert.match(describeTraceNodeKind('span').label, /未知/);
  assert.equal(describeTraceNodeStatus('ok').label, '成功');
  assert.equal(describeTraceNodeStatus('error').label, '失败');
  assert.match(describeTraceNodeStatus('timeout').label, /未知/);
  assert.equal(describeEvidenceConfidence('confirmed').label, '字段匹配可核对');
  assert.equal(describeEvidenceConfidence('temporal').label, '仅同时段');
  assert.match(describeEvidenceConfidence('unknown').label, /未知/);
});

/* ---------------------------------------------------------------------------
 * 端到端链路
 * ------------------------------------------------------------------------- */

test('端到端链路按数据 / 特征模型 / 服务端点分组，并区分边来源', () => {
  const nodes: AIChainNode[] = [
    chainNode(),
    chainNode({ nodeId: 'feature-utm-attribution', name: 'utm_attribution_v2', kind: 'feature', assetKind: 'feature-table' }),
    chainNode({ nodeId: 'vidx-customer-segments', name: 'customer_segment_index', kind: 'feature', assetKind: 'vector-index', source: 'ai-registry', inLineage: false, registered: true }),
    chainNode({ nodeId: 'model-churn-propensity', name: 'churn_propensity_v3', kind: 'model', assetKind: 'model' }),
    chainNode({ nodeId: 'endpoint-ai-serving', name: 'ai_serving_endpoint', kind: 'model', assetKind: 'endpoint', source: 'ai-registry', inLineage: false, registered: true }),
    chainNode({ nodeId: 'dashboard-x', name: '看板', kind: 'dashboard' }),
  ];
  const edges: AIChainEdge[] = [
    chainEdge({ fromNodeId: 'orders', toNodeId: 'model-churn-propensity', source: 'lineage', producerId: 'q-churn-training' }),
    chainEdge({ fromNodeId: 'feature-utm-attribution', toNodeId: 'vidx-customer-segments', source: 'declared-dependency' }),
    chainEdge({ fromNodeId: 'model-churn-propensity', toNodeId: 'endpoint-ai-serving', source: 'serving-endpoint' }),
  ];
  const grouped = groupEndToEndChain(nodes, edges);
  assert.equal(grouped.available, true);
  assert.equal(grouped.nodeCount, 6);
  assert.equal(grouped.edgeCount, 3);
  assert.equal(grouped.lineageEdgeCount, 1);
  assert.equal(grouped.declaredEdgeCount, 1);
  assert.equal(grouped.servingEdgeCount, 1);
  assert.equal(grouped.hasFeature, true);
  assert.equal(grouped.hasVectorIndex, true);
  assert.equal(grouped.hasEndpoint, true);
  assert.deepEqual(grouped.stages.map((stage) => stage.key), ['data', 'derived', 'serving']);
  assert.deepEqual(grouped.stages[0].nodes.map((node) => node.nodeId), ['orders']);
  assert.deepEqual(grouped.stages[1].nodes.map((node) => node.nodeId), ['feature-utm-attribution', 'vidx-customer-segments', 'model-churn-propensity']);
  assert.deepEqual(grouped.stages[2].nodes.map((node) => node.nodeId), ['endpoint-ai-serving']);
  assert.deepEqual(grouped.ungrouped.map((node) => node.nodeId), ['dashboard-x']);
  assert.match(grouped.text, /6 个节点 · 3 条边/);

  const empty = groupEndToEndChain(null, null);
  assert.equal(empty.available, false);
  assert.equal(empty.text, '端到端链路未采集');
  assert.deepEqual(empty.stages.map((stage) => stage.nodes.length), [0, 0, 0]);
  assert.equal(groupEndToEndChain([chainNode()], []).available, false);
});

/* ---------------------------------------------------------------------------
 * 汇总与页签提示
 * ------------------------------------------------------------------------- */

test('AI 资产汇总把风险与证据不足放在数量之前', () => {
  const empty = summarizeAIAssets(null);
  assert.equal(empty.available, false);
  assert.match(empty.text, /AI 资产未采集/);

  const items: AIAssetSummary[] = [
    summary(),
    summary({ id: 'agent-growth-copilot', name: 'growth_copilot_agent', kind: 'agent', exposureRisk: 'high', policyCoverage: 'uncovered', lowConfidenceCount: 2, sensitiveColumnCount: 2 }),
    summary({ id: 'agent-support-triage', name: 'support_triage_agent', kind: 'agent', exposureRisk: 'undetermined', policyCoverage: 'not-collected' }),
    summary({ id: 'vidx-customer-segments', name: 'customer_segment_index', kind: 'vector-index', callSampleState: 'insufficient-samples', estimatedCostCny: null }),
    summary({ id: 'endpoint-ai-serving', name: 'ai_serving_endpoint', kind: 'endpoint', status: 'deprecated', exposureRisk: 'low' }),
  ];
  const described = summarizeAIAssets(items);
  assert.equal(described.available, true);
  assert.equal(described.total, 5);
  assert.equal(described.kindCounts.model, 1);
  assert.equal(described.kindCounts.agent, 2);
  assert.equal(described.attentionCount, 2);
  assert.equal(described.deprecatedCount, 1);
  assert.equal(described.lowConfidenceCount, 1);
  assert.equal(described.insufficientSampleCount, 1);
  assert.equal(described.notCollectedPolicyCount, 1);
  assert.match(described.text, /共 5 个 AI 资产/);
  assert.match(described.text, /需优先处理 2/);
});

test('资产 AI 上下文摘要区分无消费者与未采集', () => {
  const hint = describeAssetAIContext(null);
  assert.equal(hint.available, false);
  assert.equal(hint.consumerCount, 0);
  assert.match(hint.text, /没有被已登记的 AI 资产消费/);

  const context = assetContext();
  const available = describeAssetAIContext(context);
  assert.equal(available.available, true);
  assert.equal(available.consumerCount, 1);
  assert.equal(available.maxRiskLabel, '中风险');
  assert.match(available.text, /1 个 AI 资产消费/);

  const consumers = summarizeAssetConsumers(context);
  assert.equal(consumers.available, true);
  assert.equal(consumers.sensitiveConsumerCount, 1);
  assert.match(consumers.riskText, /中风险 1/);
  assert.match(consumers.coverageText, /部分覆盖 1/);
  assert.match(consumers.tokenText, /10,950,000 Token/);

  const empty = summarizeAssetConsumers(null);
  assert.equal(empty.available, false);
  assert.equal(empty.tokenText, 'Token 未采集');
  assert.equal(empty.riskText, '风险聚合未采集');
});

test('治理标记文案对未知值降级，消费者按风险优先排序', () => {
  assert.equal(describeGovernanceFlag('deprecated-still-called').label, '弃用仍调用');
  assert.equal(describeGovernanceFlag('policy-not-collected').label, '策略未采集');
  assert.equal(describeGovernanceFlag('low-confidence-only').label, '仅低置信度');
  assert.equal(describeGovernanceFlag('insufficient-samples').label, '样本不足');
  assert.match(describeGovernanceFlag('unknown-flag').label, /未知/);

  const sorted = sortConsumersByRisk([
    consumer({ assetId: 'a-low', name: '低风险', exposureRisk: 'low' }),
    consumer({ assetId: 'b-undetermined', name: '无法判定', exposureRisk: 'undetermined' }),
    consumer({ assetId: 'c-critical', name: '严重', exposureRisk: 'critical' }),
    consumer({ assetId: 'd-high', name: '高', exposureRisk: 'high' }),
    consumer({ assetId: 'e-medium', name: '中', exposureRisk: 'medium' }),
  ]);
  assert.deepEqual(sorted.map((item) => item.assetId), ['c-critical', 'd-high', 'b-undetermined', 'e-medium', 'a-low']);
  assert.deepEqual(sortConsumersByRisk(null), []);
});
