import assert from 'node:assert/strict';
import test from 'node:test';
import { getNavScrollOptions } from './navigationAccessibility.ts';

test('仅窄屏导航需要把当前项滚入视口', () => {
  assert.equal(getNavScrollOptions(false, false), null);
  assert.deepEqual(getNavScrollOptions(true, false), { block: 'nearest', inline: 'nearest', behavior: 'smooth' });
});

test('减少动态效果时当前项立即定位', () => {
  assert.deepEqual(getNavScrollOptions(true, true), { block: 'nearest', inline: 'nearest', behavior: 'auto' });
});
