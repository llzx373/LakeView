import assert from 'node:assert/strict';
import test from 'node:test';
import {
  CERTIFICATION_BOUNDARY_NOTE,
  describeAggregation,
  describeAssetRole,
  describeCardinality,
  describeCertification,
  describeCertificationFilter,
  describeEntity,
  describeEntityKind,
  describeFanOut,
  describeMetricUnit,
  describeTimeSemantics,
  describeVerification,
  describeVerifiedQuestion,
  filterMetricsByCertification,
  formatMetricNumber,
  formatMetricValue,
  formatSemanticTimestamp,
  formatSynonyms,
  groupMetricConsumers,
  summarizeAssetSemantics,
  summarizeCertificationCoverage,
  summarizeConflicts,
} from './semanticMetrics.ts';
import type {
  AssetSemantics,
  EvidenceMeta,
  MetricConsumer,
  MetricDefinitionSummary,
  VerifiedQuestion,
} from './types.ts';

const evidence: EvidenceMeta = {
  origin: 'demo',
  observedAt: null,
  source: '内置语义演示数据',
  window: '纯函数测试',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

function summary(overrides: Partial<MetricDefinitionSummary> = {}): MetricDefinitionSummary {
  return {
    id: 'metric-test',
    name: 'test_metric',
    displayName: '测试指标',
    certification: 'certified',
    owner: '财务数据域 · 沈嘉',
    version: 'v1',
    aggregation: 'sum',
    unit: '单',
    timeBasis: 'event-time',
    dependencyAssetIds: ['orders'],
    dependencyAssetNames: ['fact_orders'],
    consumerCount: 0,
    consumerKinds: [],
    fanOutRisk: false,
    verifiedQuestionCount: 0,
    hasVerifiedSamples: false,
    conflictCount: 0,
    grainUnique: true,
    evidence,
    ...overrides,
  };
}

function consumer(kind: MetricConsumer['kind'], id: string): MetricConsumer {
  return { kind, id, name: id, purpose: '测试用途', note: '', evidence };
}

function question(id: string, overrides: Partial<VerifiedQuestion> = {}): VerifiedQuestion {
  return {
    id,
    question: '上个月净收入是多少？',
    sql: 'SELECT SUM(amount) FROM payment_wide',
    verifiedBy: '沈嘉',
    verifiedAt: '2026-11-21T09:00:00Z',
    note: '',
    ...overrides,
  };
}

/* ---------------------------------------------------------------------------
 * 认证状态
 * ------------------------------------------------------------------------- */

test('认证状态文案覆盖四种枚举，并始终说明「定义不等于验证」', () => {
  const certified = describeCertification('certified');
  assert.equal(certified.label, '已认证');
  assert.equal(certified.tone, 'positive');
  assert.match(certified.hint, /不是验证结果/);
  assert.equal(certified.definitionNote, CERTIFICATION_BOUNDARY_NOTE);

  assert.equal(describeCertification('draft').label, '草稿');
  assert.equal(describeCertification('draft').tone, 'pending');
  assert.equal(describeCertification('deprecated').label, '已弃用');
  assert.equal(describeCertification('deprecated').tone, 'warning');
  assert.match(describeCertification('deprecated').hint, /不等于已下线/);
  assert.equal(describeCertification('pending-review').label, '待复核');
  assert.equal(describeCertification('pending-review').tone, 'info');
});

test('未知或空认证状态显式降级，不夸大为已认证', () => {
  for (const value of ['archived', '', '  ', null, undefined]) {
    const described = describeCertification(value);
    assert.equal(described.status, null);
    assert.equal(described.label, '认证状态未知');
    assert.equal(described.tone, 'neutral');
    assert.doesNotMatch(described.label, /认证$/);
  }
});

/* ---------------------------------------------------------------------------
 * 聚合方式与单位格式
 * ------------------------------------------------------------------------- */

test('聚合方式覆盖六种枚举，未知值不猜测为求和或计数', () => {
  assert.equal(describeAggregation('sum').label, '求和');
  assert.equal(describeAggregation('count').label, '计数');
  assert.equal(describeAggregation('distinct-count').label, '去重计数');
  assert.equal(describeAggregation('avg').label, '平均');
  assert.equal(describeAggregation('ratio').label, '比率');
  assert.equal(describeAggregation('custom').label, '自定义');
  for (const value of ['median', '', null, undefined]) {
    const described = describeAggregation(value);
    assert.equal(described.label, '未知聚合方式');
    assert.equal(described.tone, 'pending');
    assert.match(described.hint, /不能按求和或计数推断/);
  }
});

test('单位与小数位格式化：空值是未声明，越界小数位被收敛', () => {
  const missing = describeMetricUnit(null);
  assert.equal(missing.available, false);
  assert.equal(missing.text, '单位未声明');
  assert.equal(missing.decimalsText, '小数位未声明');

  const percent = describeMetricUnit({ unit: '%', displayUnit: '%', decimals: 2, format: '0.00%' });
  assert.equal(percent.available, true);
  assert.equal(percent.text, '% · 2 位小数 · 格式 0.00%');

  const tooMany = describeMetricUnit({ unit: 'CNY', displayUnit: '万元', decimals: 9, format: '#,##0.00' });
  assert.match(tooMany.decimalsText, /6 位小数/);
  const negative = describeMetricUnit({ unit: '单', displayUnit: '', decimals: -3, format: '' });
  assert.match(negative.decimalsText, /0 位小数/);
  assert.equal(negative.displayUnit, '单');
  assert.match(negative.formatText, /未声明/);

  assert.equal(formatMetricNumber(null), '未采集');
  assert.equal(formatMetricNumber(Number.NaN), '未采集');
  assert.equal(formatMetricNumber(1234.5, 2), '1,234.50');
  assert.equal(formatMetricNumber(0, 0), '0');
  assert.equal(formatMetricValue(1234.5, { unit: 'CNY', displayUnit: '万元', decimals: 2, format: '#,##0.00' }), '1,234.50 万元');
  assert.equal(formatMetricValue(12, null), '12.00（单位未声明）');
  assert.equal(formatMetricValue(null, null), '未采集');
});

/* ---------------------------------------------------------------------------
 * 时间语义
 * ------------------------------------------------------------------------- */

test('时间语义区分事件时间与处理时间，未采集时不比较窗口', () => {
  const missing = describeTimeSemantics(null);
  assert.equal(missing.available, false);
  assert.equal(missing.basisLabel, '时间语义未采集');
  assert.match(missing.note, /无法判断窗口边界/);

  const event = describeTimeSemantics({
    basis: 'event-time',
    eventTimeField: 'payment_wide.settled_at',
    timezone: 'Asia/Shanghai',
    period: '自然月',
    lateDataPolicy: '允许 3 天迟到数据',
    note: '按清算时间归属',
  });
  assert.equal(event.available, true);
  assert.equal(event.basisLabel, '事件时间');
  assert.equal(event.eventTimeText, 'payment_wide.settled_at');
  assert.match(event.text, /Asia\/Shanghai/);

  const eventWithoutField = describeTimeSemantics({
    basis: 'event-time',
    eventTimeField: '',
    timezone: 'Asia/Shanghai',
    period: '自然月',
    lateDataPolicy: '',
    note: '',
  });
  assert.equal(eventWithoutField.eventTimeText, '事件时间字段未声明');
  assert.match(eventWithoutField.lateDataText, /未声明/);

  const processing = describeTimeSemantics({
    basis: 'processing-time',
    eventTimeField: '',
    timezone: 'Asia/Shanghai',
    period: '滚动 30 天',
    lateDataPolicy: 'CDC 延迟 5–15 分钟',
    note: '库存是 CDC 镜像',
  });
  assert.equal(processing.basisLabel, '处理时间');
  assert.equal(processing.basisTone, 'warning');
  assert.match(processing.eventTimeText, /不使用业务事件时间字段/);

  const unknown = describeTimeSemantics({
    basis: 'ingestion-time' as never,
    eventTimeField: '',
    timezone: 'UTC',
    period: '自然日',
    lateDataPolicy: '无',
    note: '未知枚举',
  });
  assert.equal(unknown.basis, null);
  assert.equal(unknown.basisLabel, '未知时间语义');
  assert.equal(unknown.basisTone, 'pending');
});

/* ---------------------------------------------------------------------------
 * 同义词与 fan-out
 * ------------------------------------------------------------------------- */

test('同义词空值显示未登记，不编造别名', () => {
  const empty = formatSynonyms([]);
  assert.equal(empty.hasSynonyms, false);
  assert.equal(empty.text, '未登记同义词');
  assert.equal(formatSynonyms(null).text, '未登记同义词');
  const filled = formatSynonyms([' 收入 ', '', '营收']);
  assert.deepEqual(filled.items, ['收入', '营收']);
  assert.equal(filled.text, '收入、营收');
});

test('fan-out 判定文案：有风险给出处理方式，无风险也要解释原因', () => {
  const missing = describeFanOut(null);
  assert.equal(missing.available, false);
  assert.equal(missing.label, 'fan-out 风险未采集');
  assert.equal(missing.tone, 'pending');

  const risky = describeFanOut({ risk: true, source: 'rel-order-payment', handling: '先按 payment_id 去重', note: '' });
  assert.equal(risky.risky, true);
  assert.equal(risky.label, '存在 fan-out 风险');
  assert.equal(risky.tone, 'warning');
  assert.match(risky.text, /rel-order-payment/);
  assert.match(risky.text, /先按 payment_id 去重/);

  const riskyWithoutHandling = describeFanOut({ risk: true, source: '', handling: '', note: '' });
  assert.equal(riskyWithoutHandling.handlingText, '未给出处理方式');
  assert.match(riskyWithoutHandling.text, /未给出处理方式/);

  const safe = describeFanOut({ risk: false, source: '', handling: '使用 EXISTS 子查询，不放大行数', note: '' });
  assert.equal(safe.risky, false);
  assert.equal(safe.label, '未标记 fan-out 风险');
  assert.equal(safe.tone, 'positive');
  assert.match(safe.text, /EXISTS/);

  const safeWithoutReason = describeFanOut({ risk: false, source: '', handling: '', note: '' });
  assert.match(safeWithoutReason.handlingText, /未说明为何不会被放大/);
});

test('关系基数文案与去重要求一致', () => {
  assert.equal(describeCardinality('one-to-one').requiresDedup, false);
  assert.equal(describeCardinality('many-to-one').requiresDedup, false);
  assert.equal(describeCardinality('one-to-many').requiresDedup, true);
  assert.equal(describeCardinality('one-to-many').tone, 'warning');
  assert.equal(describeCardinality('many-to-many').requiresDedup, true);
  assert.equal(describeCardinality('many-to-many').tone, 'danger');
  const unknown = describeCardinality('one-to-many-ish');
  assert.equal(unknown.label, '未知基数');
  assert.equal(unknown.requiresDedup, false);
});

/* ---------------------------------------------------------------------------
 * 消费者分组
 * ------------------------------------------------------------------------- */

test('消费者按仪表盘 / BI / 告警 / Agent 分组，无消费者不显示 0 个消费方', () => {
  const empty = groupMetricConsumers(null);
  assert.equal(empty.empty, true);
  assert.equal(empty.total, 0);
  assert.equal(empty.groups.length, 4);
  assert.ok(empty.groups.every((group) => group.count === 0));
  assert.match(empty.text, /不等于没有消费方/);

  const grouped = groupMetricConsumers([
    consumer('dashboard', 'dash-a'),
    consumer('bi', 'bi-a'),
    consumer('bi', 'bi-b'),
    consumer('alert', 'alert-a'),
    consumer('agent', 'agent-a'),
  ]);
  assert.equal(grouped.total, 5);
  assert.equal(grouped.empty, false);
  assert.equal(grouped.groups.find((group) => group.kind === 'dashboard')?.count, 1);
  assert.equal(grouped.groups.find((group) => group.kind === 'bi')?.count, 2);
  assert.equal(grouped.groups.find((group) => group.kind === 'alert')?.count, 1);
  assert.equal(grouped.groups.find((group) => group.kind === 'agent')?.count, 1);
  assert.equal(grouped.unknownCount, 0);
  assert.match(grouped.text, /仪表盘 1/);

  const withUnknown = groupMetricConsumers([consumer('notebook' as never, 'nb-1')]);
  assert.equal(withUnknown.unknownCount, 1);
  assert.equal(withUnknown.groups.length, 5);
  assert.equal(withUnknown.groups.at(-1)?.kind, 'unknown');
  assert.match(withUnknown.groups.at(-1)?.label ?? '', /未知消费者类型/);
});

/* ---------------------------------------------------------------------------
 * 认证覆盖统计
 * ------------------------------------------------------------------------- */

test('认证覆盖统计覆盖四种状态、fan-out 与缺验证样本数', () => {
  const missing = summarizeCertificationCoverage(null);
  assert.equal(missing.available, false);
  assert.equal(missing.total, 0);
  assert.match(missing.text, /指标注册表未采集/);
  assert.match(missing.text, /没有未认证指标/);

  const coverage = summarizeCertificationCoverage([
    summary({ id: 'a', certification: 'certified', hasVerifiedSamples: true, verifiedQuestionCount: 1 }),
    summary({ id: 'b', certification: 'certified', fanOutRisk: true, hasVerifiedSamples: true, verifiedQuestionCount: 2 }),
    summary({ id: 'c', certification: 'certified', fanOutRisk: true }),
    summary({ id: 'd', certification: 'draft', conflictCount: 1, grainUnique: false }),
    summary({ id: 'e', certification: 'deprecated' }),
    summary({ id: 'f', certification: 'pending-review' }),
    summary({ id: 'g', certification: 'archived' as never }),
  ]);
  assert.equal(coverage.available, true);
  assert.equal(coverage.total, 7);
  assert.equal(coverage.counts.certified, 3);
  assert.equal(coverage.counts.draft, 1);
  assert.equal(coverage.counts.deprecated, 1);
  assert.equal(coverage.counts['pending-review'], 1);
  assert.equal(coverage.unknownCount, 1);
  assert.equal(coverage.fanOutRiskCount, 2);
  assert.equal(coverage.missingVerifiedSampleCount, 5);
  assert.equal(coverage.conflictMetricCount, 1);
  assert.equal(coverage.grainNotUniqueCount, 1);
  assert.match(coverage.text, /已认证 3/);
});

/* ---------------------------------------------------------------------------
 * 冲突口径
 * ------------------------------------------------------------------------- */

test('冲突口径摘要回答「口径是否唯一」，空列表不假装没有冲突', () => {
  const unique = summarizeConflicts([], true, '唯一口径');
  assert.equal(unique.available, true);
  assert.equal(unique.count, 0);
  assert.equal(unique.unique, true);
  assert.equal(unique.tone, 'positive');
  assert.match(unique.text, /口径唯一/);
  assert.equal(summarizeConflicts(null).count, 0);

  const unresolved = summarizeConflicts([], false, '成功判定依赖未接入的回调');
  assert.equal(unresolved.unique, false);
  assert.equal(unresolved.tone, 'warning');
  assert.match(unresolved.text, /口径未唯一/);
  assert.match(unresolved.text, /未接入的回调/);

  const conflicts = summarizeConflicts([
    {
      id: 'conflict-1',
      label: '含退款总额 vs 净收入',
      description: '历史口径把退款仍计入收入',
      alternatives: ['含退款总额', '净收入'],
      decision: '净收入',
      rationale: '与财务月结一致',
      decidedBy: '沈嘉',
      decidedAt: '2026-10-15T09:00:00Z',
    },
  ], true, '已统一');
  assert.equal(conflicts.count, 1);
  assert.equal(conflicts.items[0].decisionText, '净收入');
  assert.equal(conflicts.items[0].rationaleText, '与财务月结一致');
  assert.match(conflicts.items[0].decidedText, /沈嘉/);
  assert.match(conflicts.text, /采纳口径与理由/);

  const incomplete = summarizeConflicts([
    {
      id: '',
      label: '',
      description: '',
      alternatives: [],
      decision: '',
      rationale: '',
      decidedBy: '',
      decidedAt: '',
    },
  ], false);
  assert.equal(incomplete.items[0].id, 'conflict-unknown');
  assert.equal(incomplete.items[0].label, '未命名口径冲突');
  assert.equal(incomplete.items[0].decisionText, '采纳口径未登记');
  assert.equal(incomplete.items[0].rationaleText, '采纳理由未登记');
  assert.match(incomplete.items[0].decidedText, /决策人未登记/);
  assert.equal(incomplete.unique, false);
});

/* ---------------------------------------------------------------------------
 * 验证样本
 * ------------------------------------------------------------------------- */

test('验证样本未采集时明确标注，不显示 0 条已验证', () => {
  const missing = describeVerification(null, 'not-collected', '支付渠道对账数据未接入');
  assert.equal(missing.state, 'not-collected');
  assert.equal(missing.hasSamples, false);
  assert.equal(missing.count, 0);
  assert.equal(missing.label, '验证样本未采集');
  assert.equal(missing.tone, 'pending');
  assert.equal(missing.text, '支付渠道对账数据未接入');

  const emptyCollected = describeVerification([], 'collected');
  assert.equal(emptyCollected.state, 'empty');
  assert.equal(emptyCollected.hasSamples, false);
  assert.match(emptyCollected.label, /为空/);

  // 缺少 SQL 或问题的条目不算已验证。
  const incomplete = describeVerification([question('a', { sql: '' })], 'collected');
  assert.equal(incomplete.hasSamples, false);

  const collected = describeVerification([question('a'), question('b')], 'collected');
  assert.equal(collected.hasSamples, true);
  assert.equal(collected.count, 2);
  assert.equal(collected.label, '2 条已验证问题');
  assert.equal(collected.tone, 'positive');

  const defaulted = describeVerification([question('a')], null);
  assert.equal(defaulted.state, 'collected');
  assert.equal(defaulted.hasSamples, true);
});

test('已验证问题条目展示验证人与验证时间，缺失时显式说明', () => {
  const described = describeVerifiedQuestion(question('a'));
  assert.equal(described.question, '上个月净收入是多少？');
  assert.match(described.sql, /SELECT/);
  assert.match(described.verifiedText, /沈嘉/);

  const missing = describeVerifiedQuestion(null);
  assert.equal(missing.question, '问题未登记');
  assert.equal(missing.sql, '未采集 SQL');
  assert.match(missing.verifiedText, /验证人未登记/);

  const noVerifier = describeVerifiedQuestion(question('b', { verifiedBy: '' }));
  assert.match(noVerifier.verifiedText, /验证人未登记/);
});

/* ---------------------------------------------------------------------------
 * 实体、角色与筛选
 * ------------------------------------------------------------------------- */

test('实体与资产角色文案在空值时不猜测', () => {
  const emptyEntity = describeEntity(null);
  assert.equal(emptyEntity.titleText, '实体未命名');
  assert.equal(emptyEntity.assetText, '物理资产未登记');
  assert.equal(emptyEntity.primaryKeyText, '主键未登记');
  assert.equal(emptyEntity.grainText, '粒度未登记');
  assert.equal(emptyEntity.dimensionsText, '未登记维度');
  assert.equal(emptyEntity.ownerText, 'Owner 未登记');

  const entity = describeEntity({
    id: 'entity-order',
    name: '订单',
    displayName: '交易订单',
    description: '',
    kind: 'fact',
    assetId: 'orders',
    assetName: 'fact_orders',
    primaryKey: ['order_id'],
    grain: '一行一个订单',
    dimensions: ['event_time 下单时间'],
    owner: '交易数据域 · 陈然',
    evidence,
  });
  assert.equal(entity.titleText, '交易订单');
  assert.equal(entity.assetText, 'fact_orders · orders');
  assert.equal(entity.primaryKeyText, 'order_id');
  assert.equal(entity.dimensionsText, 'event_time 下单时间');

  assert.equal(describeEntityKind('fact').label, '事实实体');
  assert.equal(describeEntityKind('dimension').label, '维度实体');
  assert.equal(describeEntityKind('bridge').label, '未知实体类别');

  assert.equal(describeAssetRole('fact').label, '事实表');
  assert.equal(describeAssetRole('dimension').label, '维度表');
  assert.equal(describeAssetRole('bridge').label, 'Bridge 表');
  assert.equal(describeAssetRole('unknown').label, '角色未采集');
  assert.equal(describeAssetRole(null).tone, 'pending');
});

test('注册表筛选：全部、指定状态与未知筛选值', () => {
  const items = [
    summary({ id: 'a', certification: 'certified' }),
    summary({ id: 'b', certification: 'draft' }),
    summary({ id: 'c', certification: 'certified' }),
    summary({ id: 'd', certification: 'deprecated' }),
  ];
  assert.deepEqual(filterMetricsByCertification(items, 'all').map((item) => item.id), ['a', 'b', 'c', 'd']);
  assert.deepEqual(filterMetricsByCertification(items, null).map((item) => item.id), ['a', 'b', 'c', 'd']);
  assert.deepEqual(filterMetricsByCertification(items, '  ').map((item) => item.id), ['a', 'b', 'c', 'd']);
  assert.deepEqual(filterMetricsByCertification(items, 'certified').map((item) => item.id), ['a', 'c']);
  assert.deepEqual(filterMetricsByCertification(items, 'draft').map((item) => item.id), ['b']);
  assert.deepEqual(filterMetricsByCertification(items, 'archived').map((item) => item.id), []);
  assert.deepEqual(filterMetricsByCertification(null, 'certified'), []);
  assert.equal(describeCertificationFilter('all'), '全部认证状态');
  assert.equal(describeCertificationFilter(null), '全部认证状态');
  assert.equal(describeCertificationFilter('certified'), '已认证');
  assert.equal(describeCertificationFilter('pending-review'), '待复核');
  assert.equal(describeCertificationFilter('archived'), '未知认证状态');
});

test('资产语义摘要统计实体、指标、关系与 fan-out 数量', () => {
  const missing = summarizeAssetSemantics(null);
  assert.equal(missing.available, false);
  assert.equal(missing.metricCount, 0);
  assert.equal(missing.text, '语义定义未采集');

  const semantics: AssetSemantics = {
    assetId: 'inventory',
    assetName: 'inventory_snapshot',
    namespace: 'lakeview.dwd',
    role: 'bridge',
    roleNote: '同时承载库存事实与维度',
    entities: [],
    metrics: [
      summary({ id: 'a', certification: 'certified', fanOutRisk: true }),
      summary({ id: 'b', certification: 'draft' }),
    ],
    relationships: [],
    note: '测试',
    evidence,
  };
  const described = summarizeAssetSemantics(semantics);
  assert.equal(described.available, true);
  assert.equal(described.metricCount, 2);
  assert.equal(described.certifiedCount, 1);
  assert.equal(described.fanOutCount, 1);
  assert.equal(described.roleLabel, 'Bridge 表');
  assert.match(described.text, /2 个指标/);
});

/* ---------------------------------------------------------------------------
 * 时间戳
 * ------------------------------------------------------------------------- */

test('时间戳格式化：空值与非法值显式说明', () => {
  assert.equal(formatSemanticTimestamp(null), '未采集');
  assert.equal(formatSemanticTimestamp(''), '未采集');
  assert.equal(formatSemanticTimestamp('not-a-date'), '时间无法解析');
  assert.match(formatSemanticTimestamp('2026-11-21T09:00:00Z'), /^2026-11-21 \d{2}:\d{2}$/);
});
