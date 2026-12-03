import assert from 'node:assert/strict';
import test from 'node:test';
import type {
  Asset,
  AssetQuality,
  EvidenceMeta,
  QualityAssetSummary,
  QualityCoverage,
  QualityDimensionCoverage,
  QualityDrift,
  QualityScore,
  QualityTrend,
} from './types.ts';
import {
  QUALITY_DIMENSION_ORDER,
  buildQualityDimensionMatrix,
  describeAckStatus,
  describeIncidentSeverity,
  describeIncidentStage,
  describeIncidentStatus,
  describeQualityComparison,
  describeQualityCoverage,
  describeQualityDimension,
  describeQualityDrift,
  describeQualityFollowUp,
  describeQualityResultStatus,
  describeQualityRuleScope,
  describeQualityScore,
  describeQualityScoreState,
  describeQualitySummary,
  describeQualityTrendAvailability,
  describeQualityTrendWindow,
  formatFailureRatio,
  formatQualityRate,
  formatQualityScoreValue,
  formatQualityThreshold,
  formatQualityValue,
  isQualityTrendInsufficient,
  summarizeAssetQuality,
} from './qualityScore.ts';

const evidence: EvidenceMeta = {
  origin: 'demo',
  observedAt: null,
  source: '内置质量演示数据',
  window: '质量页签纯函数测试',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

function qualityScore(overrides: Partial<QualityScore> = {}): QualityScore {
  return {
    scoreState: 'calculated',
    value: 100,
    scoreFormula: 'formula',
    scoreEvidence: evidence,
    isEstimate: true,
    source: '内置质量演示数据',
    enabledRuleCount: 6,
    evaluatedRuleCount: 6,
    notRunRuleCount: 0,
    passingRuleCount: 6,
    warningRuleCount: 0,
    failingRuleCount: 0,
    partial: false,
    weights: [],
    ...overrides,
  };
}

function summary(overrides: Partial<QualityAssetSummary> = {}): QualityAssetSummary {
  return {
    scoreState: 'calculated',
    score: 100,
    ruleCount: 6,
    failedRuleCount: 0,
    warningRuleCount: 0,
    openIncidentCount: 0,
    isEstimate: true,
    evidence,
    ...overrides,
  };
}

function trend(overrides: Partial<QualityTrend> = {}): QualityTrend {
  return {
    window: '最近 7 天 · 每 24 小时一个窗口',
    sampleInterval: '24 小时',
    minSamples: 5,
    availableSamples: 7,
    baselineState: 'sufficient',
    note: '',
    points: [100, 100, 100, 100, 100, 100, 100].map((value, index) => ({
      label: `D-${6 - index}`,
      passRate: value,
      failedRules: 0,
      warningRules: 0,
      evaluatedRules: 6,
      notRunRules: 0,
    })),
    evidence,
    ...overrides,
  };
}

function drift(overrides: Partial<QualityDrift> = {}): QualityDrift {
  return {
    state: 'stable',
    metric: '规则通过率',
    currentValue: 100,
    baselineValue: 100,
    deviationPoints: 0,
    minSamples: 5,
    availableSamples: 7,
    thresholdPoints: 2,
    note: '',
    evidence,
    ...overrides,
  };
}

test('质量分状态：无规则为未采集，全部未运行为未运行，均不显示分数', () => {
  const notCollected = describeQualityScoreState('not-collected');
  assert.equal(notCollected.label, '未采集');
  assert.equal(notCollected.hasScore, false);
  const notRun = describeQualityScoreState('not-run');
  assert.equal(notRun.label, '未运行');
  assert.equal(notRun.hasScore, false);
  const unknown = describeQualityScoreState('mystery');
  assert.equal(unknown.label, '未采集');
  assert.equal(unknown.fallback, true);
  const empty = describeQualityScoreState(null);
  assert.equal(empty.state, 'not-collected');
  assert.equal(empty.fallback, true);

  assert.equal(describeQualityScore(null).hasScore, false);
  assert.equal(describeQualityScore(qualityScore({ scoreState: 'not-collected', value: null })).label, '未采集');
  assert.equal(describeQualityScore(qualityScore({ scoreState: 'not-run', value: null })).label, '未运行');
  const calculated = describeQualityScore(qualityScore({ value: 75 }));
  assert.equal(calculated.label, '75.0');
  assert.equal(calculated.hasScore, true);
  assert.match(calculated.detail, /6 条已执行规则/);
  const partial = describeQualityScore(qualityScore({ value: 62.5, partial: true, evaluatedRuleCount: 4 }));
  assert.match(partial.detail, /仍有规则未运行/);
  // calculated 但接口没有返回分数时，不能退回 0 或凭空显示分数。
  const missing = describeQualityScore(qualityScore({ value: null }));
  assert.equal(missing.hasScore, false);
  assert.equal(missing.label, '未采集');
});

test('资产摘要展示：无规则写“无规则”，未运行写“未运行”，有分数才写数字', () => {
  assert.equal(describeQualitySummary().label, '未采集');
  assert.equal(describeQualitySummary().ruleText, '未采集');
  const legacy = describeQualitySummary(summary({ evidence: { ...evidence, origin: 'unknown' }, score: null, ruleCount: 0 }));
  assert.equal(legacy.label, '未采集');
  const noRules = describeQualitySummary(summary({ scoreState: 'not-collected', score: null, ruleCount: 0 }));
  assert.equal(noRules.label, '无规则');
  assert.equal(noRules.hasScore, false);
  const notRun = describeQualitySummary(summary({ scoreState: 'not-run', score: null, ruleCount: 3 }));
  assert.equal(notRun.label, '未运行');
  assert.equal(notRun.ruleText, '3 条规则');
  const calculated = describeQualitySummary(summary({ score: 75, ruleCount: 6, failedRuleCount: 1, openIncidentCount: 2 }));
  assert.equal(calculated.label, '75.0');
  assert.equal(calculated.hasScore, true);
  assert.equal(calculated.failedText, '1 条失败 · 2 个未处理事故');
  const unknown = describeQualitySummary(summary({ scoreState: 'mystery' as never, score: null, ruleCount: 0 }));
  assert.equal(unknown.label, '无规则');
});

test('结果状态：通过 / 失败 / 警告 / 未运行的语气与文案，未知枚举按未运行', () => {
  const pass = describeQualityResultStatus('pass');
  assert.equal(pass.label, '通过');
  assert.equal(pass.tone, 'positive');
  const fail = describeQualityResultStatus('fail');
  assert.equal(fail.label, '失败');
  assert.equal(fail.tone, 'danger');
  const warn = describeQualityResultStatus('warn');
  assert.equal(warn.label, '警告');
  assert.equal(warn.tone, 'warning');
  const notRun = describeQualityResultStatus('not-run');
  assert.equal(notRun.label, '未运行');
  assert.equal(notRun.tone, 'pending');
  const unknown = describeQualityResultStatus('broken');
  assert.equal(unknown.label, '未运行');
  assert.equal(unknown.fallback, true);
  assert.equal(describeQualityResultStatus(null).label, '未运行');
});

test('失败率格式化保留比例口径，缺值不显示成 0%', () => {
  assert.equal(formatFailureRatio(128, 128 / 4216880), '128 行 · 0.003%');
  assert.equal(formatFailureRatio(0, 0), '0 行 · 0%');
  assert.equal(formatFailureRatio(10, 0.00012), '10 行 · 0.012%');
  assert.equal(formatFailureRatio(null, null), '失败行数未采集 · 失败比例未采集');
  assert.equal(formatFailureRatio(10, Number.NaN), '10 行 · 失败比例未采集');
  assert.equal(formatFailureRatio(10, -1), '10 行 · 失败比例未采集');
});

test('覆盖率文案同时包含覆盖率、失败规则与未处理事故，不再只给平均分', () => {
  assert.equal(describeQualityCoverage(null), '质量覆盖：未采集');
  const coverage = {
    coreTableTotal: 5,
    tablesWithRules: 4,
    ruleCoverageRatio: 0.8,
    failedRuleCount: 1,
    openIncidentCount: 2,
    affectedProductCount: 2,
  } as QualityCoverage;
  const text = describeQualityCoverage(coverage);
  assert.match(text, /4 \/ 5 张核心表/);
  assert.match(text, /80%/);
  assert.match(text, /1 条失败规则/);
  assert.match(text, /2 个未处理事故/);
  assert.match(text, /2 个受影响数据产品/);
  assert.equal(describeQualityCoverage({ coreTableTotal: 0 } as QualityCoverage), '质量覆盖：核心表未采集');
});

test('资产目录质量汇总按覆盖率口径聚合，空目录返回未采集', () => {
  const empty = summarizeAssetQuality([]);
  assert.equal(empty.collected, false);
  assert.equal(empty.text, '质量规则覆盖：未采集');
  const assets = [
    { id: 'orders', quality: summary({ score: 100, ruleCount: 6 }) },
    { id: 'events', quality: summary({ scoreState: 'not-collected', score: null, ruleCount: 0 }) },
    { id: 'inventory', quality: summary({ scoreState: 'not-run', score: null, ruleCount: 3 }) },
    { id: 'payment', quality: summary({ score: 75, ruleCount: 6, failedRuleCount: 1, warningRuleCount: 1, openIncidentCount: 1 }) },
    { id: 'customer', quality: summary({ score: 83.3, ruleCount: 3, warningRuleCount: 1, openIncidentCount: 1 }) },
  ] as Array<Pick<Asset, 'quality'> & { id: string }>;
  const aggregate = summarizeAssetQuality(assets);
  assert.equal(aggregate.collected, true);
  assert.equal(aggregate.total, 5);
  assert.equal(aggregate.withRules, 4);
  assert.equal(aggregate.withoutRules, 1);
  assert.equal(aggregate.ratio, 0.8);
  assert.equal(aggregate.failedRules, 1);
  assert.equal(aggregate.warningRules, 2);
  assert.equal(aggregate.openIncidents, 2);
  assert.match(aggregate.text, /4 \/ 5 张核心表/);
  assert.match(aggregate.note, /口径：有质量规则的表数/);
  assert.match(aggregate.note, /1 条失败规则/);
  const legacy = summarizeAssetQuality([{ quality: undefined } as unknown as Pick<Asset, 'quality'>]);
  assert.equal(legacy.collected, false);
});

test('六个维度标签与覆盖矩阵：缺失维度仍然占一行并标记缺失', () => {
  assert.deepEqual(QUALITY_DIMENSION_ORDER, ['completeness', 'uniqueness', 'not-null', 'validity', 'consistency', 'timeliness']);
  assert.equal(describeQualityDimension('completeness').label, '完整性');
  assert.equal(describeQualityDimension('not-null').label, '非空');
  assert.equal(describeQualityDimension('unknown-dim').label, '未知维度');
  assert.equal(describeQualityDimension(null).fallback, true);

  const empty = buildQualityDimensionMatrix(null);
  assert.equal(empty.length, 6);
  assert.ok(empty.every((row) => row.missing && !row.covered));
  assert.match(empty[0].note, /缺失/);

  const provided: QualityDimensionCoverage[] = [
    { dimension: 'uniqueness', ruleCount: 2, enabledRuleCount: 2, covered: true, note: '2 条规则' },
    { dimension: 'validity', ruleCount: 1, enabledRuleCount: 0, covered: true, note: '1 条规则，但全部停用' },
  ];
  const matrix = buildQualityDimensionMatrix(provided);
  assert.equal(matrix.length, 6);
  assert.equal(matrix[1].dimension, 'uniqueness');
  assert.equal(matrix[1].covered, true);
  assert.equal(matrix[1].missing, false);
  assert.equal(matrix[3].dimension, 'validity');
  assert.equal(matrix[3].enabledRuleCount, 0);
  assert.equal(matrix[0].missing, true);
});

test('规则范围展示：整表 / 字段 / 分区 / 子集，未知回落为未采集', () => {
  assert.equal(describeQualityRuleScope(null), '范围未采集');
  assert.equal(describeQualityRuleScope({ kind: 'table', columns: [], description: '' }), '整表');
  assert.equal(describeQualityRuleScope({ kind: 'column', columns: ['order_id'], description: '' }), '字段：order_id');
  assert.equal(describeQualityRuleScope({ kind: 'column', columns: [], description: '' }), '字段范围（字段未采集）');
  assert.equal(
    describeQualityRuleScope({ kind: 'partition', columns: ['event_time'], partition: 'dt = 2026-12-03', description: '' }),
    '分区 dt = 2026-12-03 · 字段：event_time',
  );
  assert.equal(describeQualityRuleScope({ kind: 'subset', columns: ['amount'], filter: 'amount > 0', description: '' }), '过滤子集：amount > 0');
  assert.equal(describeQualityRuleScope({ kind: 'mystery' as never, columns: [], description: '' }), '范围未采集');
  assert.equal(
    describeQualityRuleScope({ kind: 'table', columns: [], description: '服务端范围文本' }),
    '服务端范围文本',
  );
});

test('阈值、实际值与通过率格式化', () => {
  assert.equal(formatQualityScoreValue(null), '未采集');
  assert.equal(formatQualityScoreValue(Number.NaN), '未采集');
  assert.equal(formatQualityScoreValue(83.333), '83.3');
  assert.equal(formatQualityValue(null), '未采集');
  assert.equal(formatQualityValue(4, '秒'), '4 秒');
  assert.equal(formatQualityValue(0.0012, '比例'), '0.12%');
  assert.equal(formatQualityRate(null), '未运行');
  assert.equal(formatQualityRate(66.67), '66.67%');
  assert.equal(formatQualityRate(100), '100%');
  assert.equal(formatQualityThreshold(null), '阈值未采集');
  assert.equal(
    formatQualityThreshold({ comparison: 'lte', value: 0.001, lower: null, upper: null, unit: '比例', display: '<= 0.001 比例' }),
    '<= 0.001 比例',
  );
  assert.equal(
    formatQualityThreshold({ comparison: 'between', value: null, lower: 0, upper: 1, unit: '行', display: '' }),
    'between 0 和 1 行',
  );
  assert.equal(
    formatQualityThreshold({ comparison: 'lte', value: 0.001, lower: null, upper: null, unit: '比例', display: '' }),
    '<= 0.1%',
  );
  assert.equal(
    formatQualityThreshold({ comparison: 'between', value: null, lower: 0.001, upper: 0.005, unit: '比例', display: '' }),
    'between 0.1% 和 0.5%',
  );
  assert.equal(
    formatQualityThreshold({ comparison: 'mystery' as never, value: 1, lower: null, upper: null, unit: '', display: '' }),
    '阈值未采集',
  );
  assert.equal(describeQualityComparison('anomaly').label, '异常检测');
  assert.equal(describeQualityComparison('mystery').fallback, true);
});

test('趋势窗口标签与样本不足判定：样本不足时不绘制曲线', () => {
  assert.equal(describeQualityTrendWindow(null), '趋势窗口未采集');
  assert.equal(describeQualityTrendWindow(trend()), '最近 7 天 · 每 24 小时一个窗口 · 采样间隔 24 小时');

  assert.equal(isQualityTrendInsufficient(null), true);
  assert.equal(isQualityTrendInsufficient(trend({ baselineState: 'insufficient-samples' })), true);
  assert.equal(isQualityTrendInsufficient(trend({ availableSamples: 2, points: trend().points.slice(0, 2) })), true);
  assert.equal(isQualityTrendInsufficient(trend()), false);

  const empty = describeQualityTrendAvailability(trend({ points: [], availableSamples: 0, baselineState: 'not-collected' }));
  assert.equal(empty.label, '未采集');
  assert.equal(empty.canChart, false);
  const insufficient = describeQualityTrendAvailability(trend({
    baselineState: 'insufficient-samples',
    availableSamples: 2,
    points: trend().points.slice(0, 2),
    note: '仅 2 个可用窗口',
  }));
  assert.equal(insufficient.label, '样本不足');
  assert.equal(insufficient.canChart, false);
  assert.match(insufficient.note, /2 个可用窗口/);
  const neverRun = describeQualityTrendAvailability(trend({
    baselineState: 'insufficient-samples',
    availableSamples: 0,
    points: [],
    note: '规则全部停用，从未执行',
  }));
  assert.equal(neverRun.state, 'not-run');
  assert.equal(neverRun.label, '未运行');
  assert.equal(neverRun.canChart, false);
  const ready = describeQualityTrendAvailability(trend());
  assert.equal(ready.canChart, true);
  assert.equal(ready.label, '已采集');
});

test('漂移状态：样本不足必须显示“样本不足”而不是确定结论', () => {
  const insufficient = describeQualityDrift(drift({ state: 'insufficient-samples', currentValue: null, baselineValue: null, deviationPoints: null }));
  assert.equal(insufficient.label, '样本不足');
  assert.equal(insufficient.conclusion, '样本不足，不做漂移结论');
  assert.equal(describeQualityDrift(drift()).label, '稳定');
  assert.equal(describeQualityDrift(drift({ state: 'deviation' })).label, '存在偏差');
  assert.equal(describeQualityDrift(drift({ state: 'not-evaluated' })).label, '未评估');
  const unknown = describeQualityDrift(drift({ state: 'mystery' as never }));
  assert.equal(unknown.label, '未评估');
  assert.equal(unknown.fallback, true);
  assert.equal(describeQualityDrift(null).fallback, true);
});

test('事故枚举文案：状态、Ack、等级、阶段与后续行动，未知值保守回落', () => {
  assert.equal(describeIncidentSeverity('critical').label, '严重');
  assert.equal(describeIncidentSeverity('mystery').fallback, true);
  assert.equal(describeIncidentStatus('open').label, '待处理');
  assert.equal(describeIncidentStatus('mitigating').label, '处理中');
  assert.equal(describeIncidentStatus('resolved').label, '已解决');
  assert.equal(describeIncidentStatus('mystery').label, '状态未识别');
  assert.equal(describeAckStatus('pending').label, '未 Ack');
  assert.equal(describeAckStatus('acknowledged').label, '已 Ack');
  assert.equal(describeAckStatus('mystery').fallback, true);
  assert.equal(describeIncidentStage('detected'), '发现');
  assert.equal(describeIncidentStage('acknowledged'), 'Ack');
  assert.equal(describeIncidentStage('recovered'), '恢复');
  assert.equal(describeIncidentStage('mystery'), '未知阶段');
  assert.equal(describeQualityFollowUp('open').label, '待处理');
  assert.equal(describeQualityFollowUp('done').label, '已完成');
  assert.equal(describeQualityFollowUp('mystery').fallback, true);
});

test('资产质量明细类型守卫：无规则时分数为 null 且不能显示数字', () => {
  const quality: Pick<AssetQuality, 'assetId' | 'rules' | 'score'> = {
    assetId: 'events',
    rules: [],
    score: qualityScore({ scoreState: 'not-collected', value: null, enabledRuleCount: 0, evaluatedRuleCount: 0, passingRuleCount: 0 }),
  };
  assert.equal(quality.rules.length, 0);
  assert.equal(describeQualityScore(quality.score).hasScore, false);
  assert.equal(formatQualityScoreValue(quality.score.value), '未采集');
});
