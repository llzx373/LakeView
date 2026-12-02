import assert from 'node:assert/strict';
import test from 'node:test';
import { getToastLiveMode, getToastRole, getToastTimeout } from './toastAccessibility.ts';

test('成功和信息提示使用非打断式状态播报', () => {
  assert.equal(getToastRole('success'), 'status');
  assert.equal(getToastRole('info'), 'status');
  assert.equal(getToastLiveMode('success'), 'polite');
  assert.equal(getToastTimeout('success'), 8000);
});

test('错误使用警告播报且不会自动消失', () => {
  assert.equal(getToastRole('error'), 'alert');
  assert.equal(getToastLiveMode('error'), 'assertive');
  assert.equal(getToastTimeout('error'), null);
});
