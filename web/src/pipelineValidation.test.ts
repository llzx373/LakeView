import assert from 'node:assert/strict';
import test from 'node:test';
import { getPipelineNameError } from './pipelineValidation.ts';

test('空名称和纯空格名称返回明确修复提示', () => {
  assert.equal(getPipelineNameError(''), '请为同步链路命名');
  assert.equal(getPipelineNameError('   '), '请为同步链路命名');
  assert.equal(getPipelineNameError('\n\t'), '请为同步链路命名');
});

test('包含实际内容的名称可以进入下一步', () => {
  assert.equal(getPipelineNameError('交易订单实时入湖'), '');
  assert.equal(getPipelineNameError('  orders  '), '');
});
