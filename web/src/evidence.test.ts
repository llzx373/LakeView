import assert from 'node:assert/strict';
import test from 'node:test';
import type { EvidenceMeta, EvidenceOrigin } from './types.ts';
import { describeEvidence, describeOrigin, describeRetention, evidenceToneOf, formatObservedAt } from './evidence.ts';

const now = new Date('2026-12-03T12:00:00.000Z');

test('describeOrigin 覆盖全部来源并保留英文缩写', () => {
  const expected: Array<[EvidenceOrigin, string, string, string]> = [
    ['runtime', 'RUNTIME', 'RUNTIME · 运行时采集', 'runtime'],
    ['configuration', 'CONFIG', 'CONFIG · 部署定义', 'configuration'],
    ['demo', 'DEMO', 'DEMO · 演示数据', 'demo'],
    ['simulation', 'SIMULATION', 'SIMULATION · 模拟数据', 'simulation'],
    ['local-planner', 'LOCAL', 'LOCAL · 本地规则规划', 'local-planner'],
  ];
  for (const [origin, short, label, tone] of expected) {
    const description = describeOrigin(origin);
    assert.equal(description.short, short);
    assert.equal(description.label, label);
    assert.equal(description.tone, tone);
    assert.equal(description.origin, origin);
  }
});

test('describeOrigin 对缺失与非法来源返回未标注语义', () => {
  for (const value of [undefined, null, '', 'unknown', 'realtime', 'RUNTIME']) {
    const description = describeOrigin(value);
    assert.equal(description.origin, 'unknown');
    assert.equal(description.label, '来源未标注');
    assert.equal(description.tone, 'unverified');
  }
});

test('formatObservedAt 对空值与非法时间给出明确说明', () => {
  assert.equal(formatObservedAt(undefined, now), '未观测');
  assert.equal(formatObservedAt(null, now), '未观测');
  assert.equal(formatObservedAt('', now), '未观测');
  assert.equal(formatObservedAt('not-a-date', now), '观测时间无法解析');
  assert.equal(formatObservedAt('2026-12-03T12:05:00.000Z', now), '观测时间晚于当前时钟');
});

test('formatObservedAt 输出相对时间', () => {
  assert.equal(formatObservedAt('2026-12-03T11:59:59.000Z', now), '刚刚');
  assert.equal(formatObservedAt('2026-12-03T11:59:30.000Z', now), '30 秒前');
  assert.equal(formatObservedAt('2026-12-03T11:55:00.000Z', now), '5 分钟前');
  assert.equal(formatObservedAt('2026-12-03T09:00:00.000Z', now), '3 小时前');
  assert.equal(formatObservedAt('2026-12-01T12:00:00.000Z', now), '2 天前');
});

test('describeRetention 明确区分已声明与未声明', () => {
  assert.equal(describeRetention(undefined), '未声明保留范围');
  assert.equal(describeRetention(null), '未声明保留范围');
  assert.equal(describeRetention('   '), '未声明保留范围');
  assert.equal(describeRetention('  仅当前会话  '), '仅当前会话');
});

test('describeEvidence 汇总来源、窗口、观测时间与估算标记', () => {
  const meta: EvidenceMeta = {
    origin: 'simulation',
    observedAt: '2026-12-03T11:59:30.000Z',
    source: 'monitor-generator',
    window: '2 秒采样窗口',
    unit: 'K evt/s',
    isEstimate: true,
    retention: '仅当前会话',
  };
  assert.equal(
    describeEvidence(meta, now),
    'SIMULATION · 模拟数据 · 来源 monitor-generator · 窗口 2 秒采样窗口 · 观测 30 秒前 · 估算值 · 保留 仅当前会话',
  );
});

test('describeEvidence 对缺失字段与非法来源保持诚实', () => {
  assert.equal(describeEvidence(undefined, now), '未提供证据元数据');
  assert.equal(describeEvidence(null, now), '未提供证据元数据');
  const incomplete = describeEvidence({ origin: 'runtime', source: '', window: ' ', isEstimate: false }, now);
  assert.match(incomplete, /来源 未声明/);
  assert.match(incomplete, /窗口 未声明/);
  assert.match(incomplete, /观测 未观测/);
  assert.doesNotMatch(incomplete, /估算值/);
  const invalidOrigin = describeEvidence({ origin: 'unknown' as EvidenceOrigin, source: 'legacy', window: '未知', isEstimate: false }, now);
  assert.match(invalidOrigin, /来源未标注/);
});

test('evidenceToneOf 与来源语气一致', () => {
  assert.equal(evidenceToneOf({ origin: 'runtime', source: 'podman stats', window: '最近一次采样', isEstimate: false }), 'runtime');
  assert.equal(evidenceToneOf({ origin: 'configuration', source: 'deploy/start.sh', window: '静态声明', isEstimate: false }), 'configuration');
  assert.equal(evidenceToneOf({ origin: 'demo', source: 'fixtures', window: '演示', isEstimate: true }), 'demo');
  assert.equal(evidenceToneOf({ origin: 'simulation', source: 'monitor-generator', window: '2 秒', isEstimate: true }), 'simulation');
  assert.equal(evidenceToneOf({ origin: 'local-planner', source: 'planner', window: '方案预览', isEstimate: false }), 'local-planner');
  assert.equal(evidenceToneOf(undefined), 'unverified');
  assert.equal(evidenceToneOf({ origin: 'unknown', source: '', window: '', isEstimate: false }), 'unverified');
});
