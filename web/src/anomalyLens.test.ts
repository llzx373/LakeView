import assert from 'node:assert/strict';
import test from 'node:test';
import type { PipelineStatus } from './types';
import { compareLensWindow, defaultLensWindow, findLensWindowByTimestamps, normalizeLensWindow, type LensSample } from './anomalyLens.ts';

function samples(values: number[], statuses: PipelineStatus[] = []): LensSample[] {
  return values.map((value, index) => ({
    throughput: value,
    latency: value * 2,
    timestamp: new Date(Date.UTC(2026, 11, 2, 0, 0, index * 2)).toISOString(),
    status: statuses[index],
  }));
}

test('默认窗口只选择最近真实样本，样本不足时保持可识别边界', () => {
  assert.deepEqual(defaultLensWindow(8), { start: 5, end: 7 });
  assert.deepEqual(defaultLensWindow(4, 3), { start: 2, end: 3 });
  assert.deepEqual(defaultLensWindow(0), { start: 0, end: 0 });
  assert.deepEqual(normalizeLensWindow(8, 6, 3), { start: 3, end: 6 });
});

test('历史上限移除旧点时按起止时间戳重定位，找不到时保持无结论', () => {
  const history = samples(Array.from({ length: 30 }, (_, index) => index * 10));
  const selected = history.slice(20, 28);
  assert.deepEqual(findLensWindowByTimestamps(history, selected[0].timestamp, selected.at(-1)!.timestamp), { start: 20, end: 27 });
  const shifted = history.slice(3);
  assert.deepEqual(findLensWindowByTimestamps(shifted, selected[0].timestamp, selected.at(-1)!.timestamp), { start: 17, end: 24 });
  assert.equal(findLensWindowByTimestamps(history.slice(0, 10), selected[0].timestamp, selected.at(-1)!.timestamp), null);
});

test('选择集与前序基线严格分离且所有指标可复算', () => {
  const analysis = compareLensWindow(samples([10, 20, 30, 40, 60, 80]), 'throughput', 3, 5);
  assert.ok(analysis);
  assert.equal(analysis.baseline.count, 3);
  assert.equal(analysis.baseline.mean, 20);
  assert.equal(analysis.baseline.firstTimestamp, samples([10])[0].timestamp);
  assert.equal(analysis.selection.count, 3);
  assert.equal(analysis.selection.mean, 60);
  assert.equal(analysis.selection.minimum, 40);
  assert.equal(analysis.selection.maximum, 80);
  assert.equal(analysis.delta, 40);
  assert.equal(analysis.deltaPercent, 200);
  assert.equal(analysis.baseline.lastTimestamp < analysis.selection.firstTimestamp, true);
});

test('空样本、单点、重叠窗口与不足基线不生成比较结论', () => {
  assert.equal(compareLensWindow([], 'throughput', 0, 0), null);
  assert.equal(compareLensWindow(samples([10]), 'throughput', 0, 0), null);
  assert.equal(compareLensWindow(samples([10, 20, 30, 40]), 'throughput', 1, 3), null);
  assert.equal(compareLensWindow(samples([10, 20, 30, 40]), 'throughput', 2, 2), null);
});

test('零基线不伪造变化率，运行状态按选择集统计', () => {
  const zero = compareLensWindow(samples([0, 0, 0, 10]), 'throughput', 2, 3);
  assert.ok(zero);
  assert.equal(zero.deltaPercent, null);
  const stable = compareLensWindow(samples([0, 0, 0, 0]), 'throughput', 2, 3);
  assert.ok(stable);
  assert.equal(stable.deltaPercent, 0);
  const withStatus = compareLensWindow(samples([10, 20, 30, 40], ['running', 'running', 'paused', 'failed']), 'latency', 2, 3);
  assert.ok(withStatus);
  assert.deepEqual(withStatus.statusCounts, { running: 0, paused: 1, failed: 1, unknown: 0 });
});
