import test from 'node:test';
import assert from 'node:assert/strict';
import { getTelemetryAreaPath, getTelemetrySampleX, getTelemetrySegments } from './telemetryChart.ts';
import { mergeTelemetrySample } from './telemetry.ts';

const bounds = { left: 10, top: 5, width: 100, height: 50 };
const samples = [
  { timestamp: '2026-12-01T00:00:00.000Z', read: 20, write: 10 },
  { timestamp: '2026-12-01T00:00:02.000Z', read: 40, write: null },
  { timestamp: '2026-12-01T00:00:04.000Z', read: 80, write: 30 },
];

test('直角坐标图按真实时间定位，最新样本固定在右侧', () => {
  assert.ok(Math.abs(getTelemetrySampleX(samples, 0, 60, bounds) - (110 - 4 / 60 * 100)) < 1e-10);
  assert.equal(getTelemetrySampleX(samples, 2, 60, bounds), 110);
  const points = getTelemetrySegments(samples, 'read', 100, 60, bounds)[0];
  assert.equal(points[0].y, 45);
  assert.ok(Math.abs(points[2].y - 15) < 1e-10);
});

test('缺失通道独立分段，不把 N/A 当成零值', () => {
  const readSegments = getTelemetrySegments(samples, 'read', 100, 60, bounds);
  const writeSegments = getTelemetrySegments(samples, 'write', 100, 60, bounds);
  assert.equal(readSegments.length, 1);
  assert.equal(readSegments[0].length, 3);
  assert.equal(writeSegments.length, 2);
  assert.deepEqual(writeSegments.map((segment) => segment.length), [1, 1]);
});

test('超过五秒的采样中断保留为断线', () => {
  const interrupted = [samples[0], { ...samples[1], timestamp: '2026-12-01T00:00:10.000Z', write: 20 }];
  assert.equal(getTelemetrySegments(interrupted, 'read', 100, 60, bounds).length, 2);
});

test('单点不生成面积，多段线才闭合到共同基线', () => {
  const segments = getTelemetrySegments(samples, 'read', 100, 60, bounds);
  assert.equal(getTelemetryAreaPath(segments[0].slice(0, 1), 55), '');
  assert.match(getTelemetryAreaPath(segments[0], 55), / L110\.00,55\.00 L.+ Z$/);
});

test('场景切换只更新当前点，不清空星图历史', () => {
  const updated = mergeTelemetrySample(samples, { timestamp: samples[2].timestamp, read: 240, write: 180 });
  assert.equal(updated.length, samples.length);
  assert.deepEqual(updated.slice(0, 2), samples.slice(0, 2));
  assert.equal(updated[2].read, 240);
  assert.equal(updated[2].write, 180);
});

test('下一拍追加采样，乱序旧包不会覆盖当前点', () => {
  const appended = mergeTelemetrySample(samples, { timestamp: '2026-12-01T00:00:06.000Z', read: 160, write: 90 });
  assert.equal(appended.length, 4);
  assert.equal(appended[3].read, 160);
  const stale = mergeTelemetrySample(appended, { timestamp: '2026-12-01T00:00:04.000Z', read: 1, write: 1 });
  assert.equal(stale, appended);
});
