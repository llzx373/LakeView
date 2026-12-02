import assert from 'node:assert/strict';
import test from 'node:test';
import { getChartSampleLabel, getChartSummary, moveChartIndex } from './chartAccessibility.ts';

test('图表键盘采样支持方向键、首尾键和边界钳制', () => {
  assert.equal(moveChartIndex('ArrowLeft', 0, 4), 0);
  assert.equal(moveChartIndex('ArrowRight', 3, 4), 3);
  assert.equal(moveChartIndex('ArrowLeft', null, 4), 2);
  assert.equal(moveChartIndex('Home', 2, 4), 0);
  assert.equal(moveChartIndex('End', 2, 4), 3);
  assert.equal(moveChartIndex('Enter', 2, 4), null);
  assert.equal(moveChartIndex('ArrowLeft', null, 0), null);
});

test('时间标签按真实采样索引映射', () => {
  const labels = ['10:00', '10:15', '10:30', '10:45'];
  assert.equal(getChartSampleLabel(labels, 0, 5), '10:00');
  assert.equal(getChartSampleLabel(labels, 4, 5), '10:45');
  assert.equal(getChartSampleLabel(undefined, 2, 5), '实时采样');
});

test('图表摘要包含最新值、范围和键盘当前采样', () => {
  assert.equal(getChartSummary([], 'ms', null), '数据趋势，暂无采样');
  assert.equal(getChartSummary([2, 5, 3], 'ms', null), '数据趋势，3 个采样，最新 3.0 ms，范围 2.0 至 5.0 ms');
  assert.equal(getChartSummary([2, 5, 3], 'ms', 1, '10:15'), '数据趋势，3 个采样，最新 3.0 ms，范围 2.0 至 5.0 ms，当前查看 10:15，数值 5.0 ms');
});
