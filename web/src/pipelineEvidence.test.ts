import assert from 'node:assert/strict';
import test from 'node:test';
import type { EventItem, Pipeline } from './types';
import { eventMatchesPipeline, getPipelineEvidence } from './pipelineEvidence.ts';

const pipeline: Pipeline = {
  id: 'pipe-orders',
  name: '订单实时入湖',
  source: 'PostgreSQL',
  target: 'Iceberg / orders',
  status: 'running',
  throughput: 100,
  latency: 80,
  parallelism: 2,
  checkpoint: '1m',
  updatedAt: '2026-12-02T00:00:00Z',
};

function event(id: string, title: string, detail = '', source = 'system'): EventItem {
  return { id, time: '12:00:00', type: 'system', level: 'INFO', source, title, detail };
}

test('链路证据支持 ID、名称、目标资产与源端的确定性匹配', () => {
  assert.ok(eventMatchesPipeline(event('a', 'pipe-orders checkpoint completed'), pipeline));
  assert.ok(eventMatchesPipeline(event('b', '订单实时入湖已暂停'), pipeline));
  assert.ok(eventMatchesPipeline(event('c', 'orders schema updated'), pipeline));
  assert.ok(eventMatchesPipeline(event('d', 'PostgreSQL connector ready'), pipeline));
});

test('事件时间线排除无关事件且不复制匹配结果', () => {
  const events = [
    event('a', 'pipe-orders checkpoint completed', 'orders committed'),
    event('b', '订单实时入湖已暂停'),
    event('c', 'unrelated query completed'),
  ];
  assert.deepEqual(getPipelineEvidence(events, pipeline).map((item) => item.id), ['a', 'b']);
  assert.ok(!eventMatchesPipeline(event('d', 'go', 'ok', 'io'), pipeline));
});
