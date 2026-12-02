import assert from 'node:assert/strict';
import test from 'node:test';
import { getSolarStatusCount } from './solarStatus.ts';

test('星图状态数量对应实际可见状态项', () => {
  assert.equal(getSolarStatusCount(false, false, 0), 0);
  assert.equal(getSolarStatusCount(true, false, 0), 1);
  assert.equal(getSolarStatusCount(true, true, 0), 2);
  assert.equal(getSolarStatusCount(true, true, 3), 3);
});

test('多个异常只占一个聚合状态入口', () => {
  assert.equal(getSolarStatusCount(false, false, 1), 1);
  assert.equal(getSolarStatusCount(false, false, 8), 1);
});
