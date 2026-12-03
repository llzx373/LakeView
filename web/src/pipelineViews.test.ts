import assert from 'node:assert/strict';
import test from 'node:test';
import type { Pipeline } from './types';
import { buildHealthMatrix, createPipelineGroup, filterAndSortPipelines, getTargetEngine, getVirtualRange, groupPipelines, healthCellKey, reconcilePipelineSelection, recommendPipelineView } from './pipelineViews.ts';

function makePipeline(id: string, overrides: Partial<Pipeline> = {}): Pipeline {
  return {
    id,
    name: `链路 ${id}`,
    source: 'Kafka',
    target: 'Iceberg / events',
    status: 'running',
    throughput: 100,
    latency: 120,
    parallelism: 2,
    checkpoint: '刚刚',
    updatedAt: '2026-12-01T10:00:00+08:00',
    ...overrides,
  };
}

const defaultFilters = { query: '', status: 'all', source: 'all', target: 'all', sort: 'updated' } as const;

test('视图按结果规模推荐，并始终允许局部钻取', () => {
  assert.equal(recommendPipelineView(0), 'detailed');
  assert.equal(recommendPipelineView(12), 'detailed');
  assert.equal(recommendPipelineView(13), 'grouped');
  assert.equal(recommendPipelineView(200), 'grouped');
  assert.equal(recommendPipelineView(201), 'matrix');
  assert.equal(recommendPipelineView(5000), 'matrix');
});

test('共享筛选同时作用于关键词、状态、来源和目标引擎', () => {
  const pipelines = [
    makePipeline('orders', { name: '订单入湖', source: 'PostgreSQL', target: 'Iceberg / orders', throughput: 500 }),
    makePipeline('events', { name: '行为事件', source: 'Kafka', target: 'Iceberg / events', throughput: 800 }),
    makePipeline('payment', { name: '支付入仓', source: 'Kafka', target: 'StarRocks / payment', status: 'paused', throughput: 0 }),
  ];
  assert.deepEqual(filterAndSortPipelines(pipelines, { ...defaultFilters, source: 'Kafka', target: 'Iceberg' }).map((pipeline) => pipeline.id), ['events']);
  assert.deepEqual(filterAndSortPipelines(pipelines, { ...defaultFilters, status: 'paused' }).map((pipeline) => pipeline.id), ['payment']);
  assert.deepEqual(filterAndSortPipelines(pipelines, { ...defaultFilters, query: 'ORDERS' }).map((pipeline) => pipeline.id), ['orders']);
  assert.deepEqual(filterAndSortPipelines(pipelines, { ...defaultFilters, sort: 'throughput' }).map((pipeline) => pipeline.id), ['events', 'orders', 'payment']);
  assert.equal(getTargetEngine(pipelines[2]), 'StarRocks');
});

test('局部血缘在筛选变化后始终保留有效选中链路', () => {
  const pipelines = [makePipeline('orders'), makePipeline('events')];
  assert.equal(reconcilePipelineSelection(pipelines, 'events', true), 'events');
  assert.equal(reconcilePipelineSelection(pipelines, 'removed', true), 'orders');
  assert.equal(reconcilePipelineSelection(pipelines, undefined, true), 'orders');
  assert.equal(reconcilePipelineSelection([], undefined, true), undefined);
  assert.equal(reconcilePipelineSelection(pipelines, undefined, false), undefined);
});

test('聚合连线只计算运行吞吐，保留异常优先级和完整链路成员', () => {
  const group = createPipelineGroup('source-Kafka', 'Kafka', [
    makePipeline('a', { throughput: 300, latency: 100, parallelism: 4 }),
    makePipeline('b', { throughput: 500, latency: 300, parallelism: 8 }),
    makePipeline('c', { status: 'paused', throughput: 0, latency: 0, parallelism: 2 }),
  ]);
  assert.equal(group.status, 'running');
  assert.equal(group.throughput, 800);
  assert.equal(group.latency, 200);
  assert.equal(group.parallelism, 14);
  assert.equal(group.pipelines.length, 3);
  assert.equal(createPipelineGroup('failed', '异常组', [makePipeline('failed', { status: 'failed' })]).status, 'failed');
  assert.equal(createPipelineGroup('paused', '暂停组', [makePipeline('paused', { status: 'paused', throughput: 0 })]).throughput, 0);
  assert.deepEqual(groupPipelines([makePipeline('a'), makePipeline('b', { target: 'StarRocks / payment' })], 'target').map((item) => item.id), ['target-Iceberg', 'target-StarRocks']);
});

test('健康矩阵聚合每个来源和目标单元格，不生成无数据单元格', () => {
  const matrix = buildHealthMatrix([
    makePipeline('a', { source: 'PostgreSQL', target: 'Iceberg / orders', throughput: 200, latency: 100 }),
    makePipeline('b', { source: 'PostgreSQL', target: 'Iceberg / archive', status: 'failed', throughput: 0, latency: 900 }),
    makePipeline('c', { source: 'Kafka', target: 'StarRocks / payment', throughput: 400, latency: 250 }),
  ]);
  assert.deepEqual(matrix.sources, ['PostgreSQL', 'Kafka']);
  assert.deepEqual(matrix.targets, ['Iceberg', 'StarRocks']);
  const cell = matrix.cells.get(healthCellKey('PostgreSQL', 'Iceberg'));
  assert.equal(cell?.running, 1);
  assert.equal(cell?.failed, 1);
  assert.equal(cell?.throughput, 200);
  assert.equal(cell?.peakLatency, 100);
  assert.equal(matrix.cells.has(healthCellKey('Kafka', 'Iceberg')), false);
  assert.equal(matrix.maximumThroughput, 400);
});

test('虚拟滚动只渲染视口与 overscan，并正确处理首尾和空列表', () => {
  const initial = getVirtualRange(1000, 0, 560, 76, 6);
  assert.equal(initial.start, 0);
  assert.equal(initial.end, 20);
  assert.equal(initial.totalHeight, 76000);
  const middle = getVirtualRange(1000, 7600, 560, 76, 6);
  assert.equal(middle.start, 94);
  assert.equal(middle.end, 120);
  assert.equal(middle.offset, 7144);
  const bottom = getVirtualRange(1000, 999999, 560, 76, 6);
  assert.equal(bottom.end, 1000);
  assert.ok(bottom.start >= 980);
  assert.deepEqual(getVirtualRange(0, 100, 560), { start: 0, end: 0, offset: 0, totalHeight: 0 });
  assert.equal(getVirtualRange(5, 0, 560).end, 5);
});
