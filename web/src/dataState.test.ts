import assert from 'node:assert/strict';
import test from 'node:test';
import type { DataState } from './types.ts';
import { describeDataState } from './dataState.ts';

const STATES: DataState[] = ['collected', 'empty', 'not-collected', 'not-connected', 'permission-denied', 'collection-failed'];

test('describeDataState 覆盖全部六个状态', () => {
  assert.deepEqual(STATES.map((state) => describeDataState(state).label), ['已采集', '空集合', '未采集', '未接入', '权限受限', '采集失败']);
  assert.deepEqual(STATES.map((state) => describeDataState(state).tone), ['collected', 'neutral', 'pending', 'pending', 'warning', 'error']);
  for (const state of STATES) {
    const description = describeDataState(state);
    assert.equal(description.state, state);
    if (state === 'collected') continue;
    assert.notEqual(description.hint, '', `${state} 必须给出解释`);
  }
});

test('已采集状态不显示提示语', () => {
  const description = describeDataState('collected');
  assert.equal(description.hint, '');
  assert.equal(description.label, '已采集');
});

test('未采集、未接入、权限受限、空集合、采集失败互不混淆', () => {
  const missing = ['not-collected', 'not-connected', 'permission-denied', 'empty', 'collection-failed'] as const;
  const labels = missing.map((state) => describeDataState(state).label);
  assert.equal(new Set(labels).size, labels.length);
  const hints = missing.map((state) => describeDataState(state).hint);
  assert.equal(new Set(hints).size, hints.length);
  for (const state of missing) {
    const { label, hint } = describeDataState(state);
    for (const confusing of ['无数据', '0']) {
      assert.ok(!label.includes(confusing), `${state} 标签不得包含“${confusing}”`);
      assert.ok(!hint.includes(confusing), `${state} 提示不得包含“${confusing}”`);
    }
  }
});

test('未知状态按未采集处理', () => {
  const fallback = describeDataState('not-collected');
  for (const value of [undefined, null, '', 'no-data', 'denied', 'COLLECTED']) {
    assert.deepEqual(describeDataState(value), fallback);
  }
  assert.equal(describeDataState('no-data').label, '未采集');
});
