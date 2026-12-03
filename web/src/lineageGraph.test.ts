import assert from 'node:assert/strict';
import test from 'node:test';
import type { EvidenceMeta, ImpactAnalysis, ImpactConsumer, LineageEdge, LineageGraph, LineageNode } from './types.ts';
import {
  DEFAULT_LINEAGE_DEPTH,
  buildImpactRequestUrl,
  buildLineageEdgeRows,
  buildLineageNodeRows,
  buildLineageRequestUrl,
  computeLineageRanks,
  describeLineageDistance,
  describeLineageKind,
  describeLineageProducer,
  emptyLineageGraph,
  findLineageEdgesForNode,
  findLineageNode,
  groupLineageNodes,
  lineageAriaSummary,
  lineageEdgeKey,
  lineageNodeLabel,
  normalizeLineageGraph,
  normalizeLineageQuery,
  summarizeImpact,
  summarizeLineageSql,
  summarizeMaskedNodes,
  trimLineageGraph,
} from './lineageGraph.ts';

const EVIDENCE: EvidenceMeta = {
  origin: 'demo',
  source: '内置演示血缘图',
  window: '测试窗口',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

function node(id: string, overrides: Partial<LineageNode> = {}): LineageNode {
  return {
    id,
    kind: 'table',
    name: id,
    namespace: 'lakeview.test',
    assetId: id,
    owner: '测试 Owner',
    visibility: 'visible',
    hiddenChildren: 0,
    external: false,
    lastActivityAt: null,
    lastWriteTask: '',
    lastReadQuery: '',
    sensitiveTags: [],
    evidence: EVIDENCE,
    ...overrides,
  };
}

function edge(fromNodeId: string, toNodeId: string, overrides: Partial<LineageEdge> = {}): LineageEdge {
  return {
    fromNodeId,
    toNodeId,
    level: 'table',
    fromColumns: [],
    toColumns: [],
    producedBy: 'pipeline',
    producerId: 'pl-orders',
    sqlText: 'SELECT 1;',
    firstSeenAt: null,
    lastSeenAt: null,
    evidence: EVIDENCE,
    ...overrides,
  };
}

function graph(rootNodeId: string, nodes: LineageNode[], edges: LineageEdge[], overrides: Partial<LineageGraph['root']> = {}): LineageGraph {
  return {
    root: { nodeId: rootNodeId, assetId: rootNodeId, level: 'table', direction: 'both', depth: 4, ...overrides },
    nodes,
    edges,
    unsupported: [],
    evidence: EVIDENCE,
  };
}

function consumer(nodeId: string, overrides: Partial<ImpactConsumer> = {}): ImpactConsumer {
  return {
    nodeId,
    kind: 'table',
    name: nodeId,
    namespace: 'lakeview.test',
    owner: 'Owner A',
    distance: 1,
    masked: false,
    hiddenChildren: 0,
    external: false,
    requiresNotification: true,
    ...overrides,
  };
}

test('空图与非法输入返回明确空状态，不抛出异常', () => {
  for (const value of [null, undefined, {}, { nodes: 'oops' }, { nodes: [] }]) {
    const normalized = normalizeLineageGraph(value);
    assert.deepEqual(normalized.nodes, []);
    assert.equal(normalized.root.nodeId, '');
  }
  assert.deepEqual(emptyLineageGraph().nodes, []);
  assert.deepEqual(trimLineageGraph(null).nodes, []);
  assert.deepEqual(computeLineageRanks(undefined), {});
  assert.deepEqual(groupLineageNodes(null), []);
  assert.equal(summarizeMaskedNodes(null).maskedCount, 0);
  assert.equal(summarizeImpact(null).total, 0);
  assert.match(summarizeImpact(null).note, /未采集/);
  assert.match(lineageAriaSummary(null), /暂无可用节点/);
  assert.deepEqual(buildLineageNodeRows(null), []);
  assert.deepEqual(buildLineageEdgeRows(null), []);
  const invalid = normalizeLineageGraph({
    root: { nodeId: 'a' },
    nodes: [{ id: '' }, { id: 'a', kind: 'not-a-kind', visibility: 'what' }],
    edges: [{ fromNodeId: 'a', toNodeId: 'missing' }],
  });
  assert.equal(invalid.nodes.length, 1);
  assert.equal(invalid.root.nodeId, 'a');
  assert.equal(invalid.nodes[0].kind, 'table');
  assert.equal(invalid.nodes[0].visibility, 'visible');
  assert.deepEqual(invalid.edges, []);
  const missingRoot = normalizeLineageGraph({ root: { nodeId: 'missing' }, nodes: [{ id: 'a' }] });
  assert.deepEqual(missingRoot.nodes, []);
  assert.equal(missingRoot.root.nodeId, 'missing');
});

test('单节点图仍能计算 rank、分组、清单与 aria 摘要', () => {
  const single = graph('a', [node('a', { name: 'fact_orders' })], []);
  const trimmed = trimLineageGraph(single, { direction: 'both', depth: 2 });
  assert.deepEqual(trimmed.nodes.map((item) => item.id), ['a']);
  assert.deepEqual(computeLineageRanks(trimmed), { a: { rank: 0, distance: 0, direction: 'root' } });
  assert.deepEqual(groupLineageNodes(trimmed.nodes).map((group) => group.kind), ['table']);
  const rows = buildLineageNodeRows(trimmed);
  assert.equal(rows.length, 1);
  assert.equal(rows[0].direction, 'root');
  assert.equal(rows[0].name, 'fact_orders');
  assert.match(lineageAriaSummary(trimmed), /根节点 fact_orders/);
  assert.match(lineageAriaSummary(trimmed), /等价/);
});

test('按方向与深度裁剪，链式与有环图都能安全终止', () => {
  const chain = graph('a', [node('a'), node('b'), node('c')], [edge('a', 'b'), edge('b', 'c')]);
  assert.deepEqual(trimLineageGraph(chain, { direction: 'downstream', depth: 1 }).nodes.map((item) => item.id), ['a', 'b']);
  assert.deepEqual(trimLineageGraph(chain, { direction: 'downstream', depth: 2 }).nodes.map((item) => item.id), ['a', 'b', 'c']);
  const upstream = graph('c', [node('a'), node('b'), node('c')], [edge('a', 'b'), edge('b', 'c')]);
  assert.deepEqual(trimLineageGraph(upstream, { direction: 'upstream', depth: 1 }).nodes.map((item) => item.id).sort(), ['b', 'c']);
  const middle = graph('b', [node('a'), node('b'), node('c')], [edge('a', 'b'), edge('b', 'c')]);
  assert.deepEqual(trimLineageGraph(middle, { direction: 'both', depth: 1 }).nodes.map((item) => item.id).sort(), ['a', 'b', 'c']);

  const cycle = graph('a', [node('a'), node('b')], [edge('a', 'b'), edge('b', 'a')]);
  const trimmedCycle = trimLineageGraph(cycle, { direction: 'both', depth: 4 });
  assert.equal(trimmedCycle.nodes.length, 2);
  assert.equal(trimmedCycle.edges.length, 2);
  const ranks = computeLineageRanks(cycle);
  assert.equal(ranks.a.direction, 'root');
  assert.equal(ranks.b.direction, 'both');
  assert.equal(ranks.b.distance, 1);
});

test('节点分层：下游为正、上游为负、双向可达取距离之差', () => {
  const middle = graph('b', [node('a'), node('b'), node('c')], [edge('a', 'b'), edge('b', 'c')]);
  const ranks = computeLineageRanks(middle);
  assert.deepEqual(ranks.a, { rank: -1, distance: 1, direction: 'upstream' });
  assert.deepEqual(ranks.b, { rank: 0, distance: 0, direction: 'root' });
  assert.deepEqual(ranks.c, { rank: 1, distance: 1, direction: 'downstream' });
});

test('按类型分组与遮罩聚合保持稳定顺序，不泄露遮罩名称', () => {
  const nodes = [
    node('table-a'),
    node('dash-a', { kind: 'dashboard' }),
    node('report-a', { kind: 'external-report' }),
    node('masked-model', {
      kind: 'model',
      visibility: 'masked',
      name: '真实模型名',
      owner: '真实 Owner',
      maskReason: '无权限查看该数据域',
      hiddenChildren: 3,
    }),
    node('masked-agent', {
      kind: 'agent',
      visibility: 'masked',
      name: '真实 Agent 名',
      maskReason: '无权限查看该数据域',
      hiddenChildren: 2,
    }),
  ];
  const groups = groupLineageNodes(nodes);
  assert.deepEqual(groups.map((group) => group.kind), ['table', 'dashboard', 'model', 'agent', 'external-report']);
  assert.equal(groups[2].nodes[0].name, '真实模型名');
  assert.equal(lineageNodeLabel(groups[2].nodes[0]), '权限受限节点');
  const masked = summarizeMaskedNodes(nodes);
  assert.equal(masked.maskedCount, 2);
  assert.equal(masked.hiddenChildren, 5);
  assert.deepEqual(masked.reasons, ['无权限查看该数据域']);
  assert.deepEqual(masked.nodes.map((item) => item.id), ['masked-agent', 'masked-model']);
  assert.equal(describeLineageKind('dashboard').label, '仪表盘');
  assert.equal(describeLineageProducer('pipeline'), 'Pipeline');
  assert.equal(describeLineageDistance(0), '根节点 · 0 跳');
  assert.equal(describeLineageDistance(3), '3 跳');
  assert.equal(describeLineageDistance(Number.NaN), '距离未知');
});

test('影响摘要按类型分组、重算计数并保留仅建议语义', () => {
  const analysis = {
    assetId: 'orders',
    level: 'table',
    consumers: [
      consumer('tbl', { owner: 'Owner A', distance: 1 }),
      consumer('dash', { kind: 'dashboard', owner: 'Owner B', distance: 1 }),
      consumer('model', { kind: 'model', owner: 'Owner C', distance: 2 }),
      consumer('masked', { kind: 'model', masked: true, name: '真实模型名', owner: '', requiresNotification: false, distance: 2, maskReason: '无权限查看该数据域', hiddenChildren: 3 }),
      consumer('report', { kind: 'external-report', owner: 'Owner D', external: true, distance: 3 }),
    ],
    impactedCount: 99,
    visibleCount: 0,
    maskedCount: 0,
    notifiableConsumerCount: 0,
    maskedHiddenChildren: 0,
    maxDistance: 0,
    recommendations: [
      { id: 'r1', title: '通知 Owner', detail: '需审批', requiresApproval: true, executed: true },
    ],
    note: '仅建议，未执行任何动作。',
    evidence: EVIDENCE,
  } as unknown as ImpactAnalysis;
  const summary = summarizeImpact(analysis);
  assert.equal(summary.total, 5);
  assert.equal(summary.visible, 4);
  assert.equal(summary.masked, 1);
  assert.equal(summary.maskedHiddenChildren, 3);
  assert.equal(summary.notifiable, 4);
  assert.equal(summary.notificationOwners, 4);
  assert.equal(summary.maxDistance, 3);
  assert.deepEqual(summary.groups.map((group) => group.kind), ['table', 'dashboard', 'model', 'external-report']);
  assert.equal(summary.groups[2].consumers.length, 2);
  assert.equal(summary.groups[2].consumers[1].name, '权限受限节点');
  assert.equal(summary.recommendations[0].executed, false);
  assert.match(summary.note, /仅建议/);
});

test('等价的节点/边清单包含方向、距离、执行证据与遮罩降级', () => {
  const nodes = [
    node('a', { name: 'fact_orders', lastActivityAt: '2026-12-03T11:00:00.000Z' }),
    node('b', { name: 'v_order_payment', kind: 'view' }),
    node('c', { name: 'dash_orders', kind: 'dashboard' }),
    node('masked', { kind: 'model', visibility: 'masked', name: '真实模型名', maskReason: '无权限查看该数据域', hiddenChildren: 2 }),
  ];
  const edges = [
    edge('a', 'b', { producedBy: 'pipeline', producerId: 'pl-orders', sqlText: 'INSERT INTO b SELECT * FROM a;' }),
    edge('b', 'c', { producedBy: 'query', producerId: 'q-orders-daily', sqlText: 'SELECT warehouse_id,\n  SUM(payload.total_amount) AS gmv\nFROM b GROUP BY warehouse_id;' }),
    edge('b', 'masked', { producedBy: 'query', producerId: 'q-restricted', sqlText: '' }),
  ];
  const lineage = graph('a', nodes, edges);
  const now = new Date('2026-12-03T12:00:00.000Z');
  const rows = buildLineageNodeRows(lineage, now);
  const maskedRow = rows.find((row) => row.id === 'masked');
  assert.ok(maskedRow);
  assert.equal(maskedRow.name, '权限受限节点');
  assert.equal(maskedRow.masked, true);
  assert.equal(maskedRow.distance, 2);
  assert.equal(maskedRow.distanceLabel, '2 跳');
  assert.equal(maskedRow.directionLabel, '下游');
  const sourceRow = rows.find((row) => row.id === 'a');
  assert.equal(sourceRow?.directionLabel, '根节点');
  assert.match(sourceRow?.lastActivityLabel ?? '', /小时前/);
  assert.match(sourceRow?.executionLabel ?? '', /Pipeline · pl-orders/);
  const bRow = rows.find((row) => row.id === 'b');
  assert.match(bRow?.executionLabel ?? '', /Pipeline · pl-orders/);

  const edgeRows = buildLineageEdgeRows(lineage, now);
  const maskedEdge = edgeRows.find((row) => row.edge.toNodeId === 'masked');
  assert.equal(maskedEdge?.sqlSummary, '权限受限 · SQL 未采集');
  const dashboardEdge = edgeRows.find((row) => row.edge.toNodeId === 'c');
  assert.match(dashboardEdge?.sqlSummary ?? '', /SELECT warehouse_id, SUM/);
  assert.equal(dashboardEdge?.producerLabel, 'SQL 查询');

  const edgeKeys = new Set(edges.map(lineageEdgeKey));
  assert.equal(edgeRows.length, edgeKeys.size);
  assert.equal(findLineageNode(lineage, 'a')?.name, 'fact_orders');
  assert.equal(findLineageNode(lineage, 'missing'), null);
  const related = findLineageEdgesForNode(lineage, 'b');
  assert.equal(related.incoming.length, 1);
  assert.equal(related.outgoing.length, 2);
});

test('请求 URL 与控件状态归一化不会静默接受非法方向或深度', () => {
  assert.deepEqual(normalizeLineageQuery(), { direction: 'both', depth: DEFAULT_LINEAGE_DEPTH, column: '' });
  assert.deepEqual(normalizeLineageQuery({ direction: 'sideways' as never, depth: 99, column: ' customer_id ' }), {
    direction: 'both',
    depth: 4,
    column: 'customer_id',
  });
  assert.deepEqual(normalizeLineageQuery({ direction: 'upstream', depth: -2, column: '' }), {
    direction: 'upstream',
    depth: 1,
    column: '',
  });
  assert.equal(buildLineageRequestUrl('orders', { direction: 'downstream', depth: 2, column: 'customer_id' }), '/api/v1/assets/orders/lineage?direction=downstream&depth=2&column=customer_id');
  assert.equal(buildLineageRequestUrl('orders', { direction: 'both', depth: 4, column: '' }), '/api/v1/assets/orders/lineage?direction=both&depth=4');
  assert.equal(buildImpactRequestUrl('orders', 'customer_id'), '/api/v1/assets/orders/impact?column=customer_id');
  assert.equal(buildImpactRequestUrl('orders', null), '/api/v1/assets/orders/impact');
  assert.equal(summarizeLineageSql('  SELECT  a,\n b  '), 'SELECT a, b');
  assert.equal(summarizeLineageSql('', 10), '未采集 SQL');
  assert.ok(summarizeLineageSql('x'.repeat(200), 10).endsWith('…'));
});

test('aria 摘要同时报告节点、边、方向与遮罩数量', () => {
  const lineage = graph('a', [
    node('a', { name: 'fact_orders' }),
    node('b', { name: 'payment_wide', kind: 'materialized-view' }),
    node('masked', { kind: 'model', visibility: 'masked', maskReason: '无权限查看该数据域', hiddenChildren: 2 }),
  ], [edge('a', 'b'), edge('b', 'masked')], { direction: 'downstream', level: 'table', depth: 2 });
  const summary = lineageAriaSummary(lineage);
  assert.match(summary, /表级血缘图/);
  assert.match(summary, /下游方向/);
  assert.match(summary, /根节点 fact_orders/);
  assert.match(summary, /共 3 个节点、2 条边/);
  assert.match(summary, /权限受限 1 个/);
  assert.match(summary, /等价的节点与边清单/);
});
