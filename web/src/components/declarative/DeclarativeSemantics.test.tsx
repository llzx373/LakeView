import assert from 'node:assert/strict';
import { after, before, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createServer, type ViteDevServer } from 'vite';
import type { DeclarativeDetail, EvidenceMeta, RefreshRun } from '../../types.ts';

let server: ViteDevServer;
before(async () => {
  server = await createServer({ root: fileURLToPath(new URL('../../..', import.meta.url)), appType: 'custom', logLevel: 'silent', server: { middlewareMode: true } });
});
after(async () => { await server.close(); });

const evidence: EvidenceMeta = {
  origin: 'demo',
  observedAt: null,
  source: '内置声明式刷新演示数据',
  window: '声明式刷新语义测试',
  isEstimate: true,
  retention: '仅在内置演示环境有效',
};

const at = '2026-12-03T12:00:00Z';

const run: RefreshRun = {
  refreshId: 'refresh-dt-1',
  objectId: 'dt-growth-funnel',
  mode: 'incremental',
  modeLabel: '增量刷新',
  modeReason: '上游有新的 Snapshot。',
  trigger: 'automatic',
  triggerLabel: '自动',
  triggerReason: '到达目标新鲜度窗口。',
  startedAt: at,
  endedAt: at,
  durationMs: 44_000,
  rowsProcessed: 1_340_000,
  bytesProcessed: 524_000_000,
  warehouseId: 'wh-analytics-large',
  warehouseName: '分析工作负载 · 大规格',
  estimatedCost: 0.96,
  currency: 'USD',
  costBasis: 'estimate',
  costBasisLabel: '估算成本',
  billingStatus: 'estimate-not-bill',
  isEstimate: true,
  costEstimateNote: '估算，不是账单。',
  result: 'succeeded',
  resultLabel: '成功',
  inputSnapshot: 'events@1',
  outputSnapshot: 'dt@1',
  reinitialized: false,
  evidence,
};

function detail(): DeclarativeDetail {
  return {
    object: {
      id: 'dt-growth-funnel', name: 'dt_growth_funnel_1h', type: 'dynamic-table', typeLabel: '动态表',
      namespace: 'lakeview.growth', owner: '用户增长域', environment: 'prod', status: 'active', statusLabel: '运行中',
      targetLagSeconds: 300, targetLagText: '5 minutes', targetLagSource: "TARGET_LAG = '5 minutes'",
      actualLagSeconds: 180, actualLagSource: 'actualLagSeconds = 服务端当前时间 − 最近一次成功刷新结束时间',
      freshnessState: 'collected', freshnessViolated: false, freshnessThresholdText: '阈值：实际新鲜度 180 秒 ≤ 目标新鲜度 300 秒',
      refreshMode: 'adaptive', refreshModeLabel: '自适应刷新', consistencyGroupId: 'cg-hourly-realtime',
      consistencyGroupName: '整点实时一致快照组', consistencyStatus: 'consistent',
      lastRefreshAt: at, nextRefreshAt: at, refreshInProgress: false,
      lineageNodeId: 'dt-growth-funnel', lineageNodeKind: 'dynamic-table', note: '', evidence,
    },
    freshness: {
      state: 'collected', targetLagSeconds: 300, targetLagText: '5 minutes', targetLagSource: "TARGET_LAG = '5 minutes'",
      actualLagSeconds: 180, actualLagSource: 'actualLagSeconds = 服务端当前时间 − 最近一次成功刷新结束时间',
      violated: false, thresholdText: '阈值：实际新鲜度 180 秒 ≤ 目标新鲜度 300 秒',
      lastSuccessfulRefreshAt: at, note: '实际新鲜度在 Target Lag 之内。', evidence,
    },
    definition: {
      sql: 'CREATE OR REPLACE DYNAMIC TABLE lakeview.growth.dt_growth_funnel_1h\n  TARGET_LAG = \'5 minutes\'\nAS SELECT 1;',
      version: 'def-v12', definedAt: at, targetLagSeconds: 300, targetLagText: '5 minutes',
      targetLagSource: "TARGET_LAG = '5 minutes'", note: '演示定义。', evidence,
    },
    dependencies: {
      state: 'collected',
      baseTables: [{ id: 'events', name: 'user_events', kind: 'table', kindLabel: '表', lineageNodeKind: 'table', role: 'base', assetId: 'events', namespace: 'lakeview.dwd', owner: '用户增长域', distance: 1, masked: false, hiddenChildren: 0, external: false, note: '直接基表', evidence }],
      downstream: [{ id: 'dash-growth-funnel', name: '增长漏斗看板 funnel_daily', kind: 'dashboard', kindLabel: '仪表盘', lineageNodeKind: 'dashboard', role: 'downstream', namespace: 'BI · 增长分析', owner: '增长分析组', distance: 1, masked: false, hiddenChildren: 0, external: false, note: '非表下游', evidence }],
      baseTableCount: 1, downstreamCount: 1, maskedDownstreamCount: 0,
      lineageNodeId: 'dt-growth-funnel', lineageNodeKind: 'dynamic-table', lineageNote: '对象在演示血缘图中是动态表节点。',
      note: '只列出直接依赖。', evidence,
    },
    refreshMode: {
      mode: 'adaptive', modeLabel: '自适应刷新',
      reason: '基表既有持续小批量提交，也会出现大批量变更。',
      fullRefreshReason: '', reinitialized: false, note: '模式原因来自演示定义。', evidence,
    },
    schedule: {
      state: 'collected', lastRefreshAt: at, lastRefreshResult: 'succeeded', lastRefreshResultLabel: '成功',
      lastDurationMs: 44_000, nextRefreshAt: at, nextRefreshSource: '声明式调度器按 TARGET_LAG 推导',
      refreshInProgress: false, currentRefreshNote: '刷新中的执行不计入历史结果。', note: '演示排程。', evidence,
    },
    failure: { state: 'collected', hasFailure: false, consecutiveFailures: 0, note: '没有失败记录。', evidence },
    consistency: {
      state: 'collected', groupId: 'cg-hourly-realtime', groupName: '整点实时一致快照组',
      status: 'consistent', statusLabel: '组内一致性已达成', consistentSnapshotAt: at, targetSnapshotAt: at,
      members: [
        { objectId: 'dt-growth-funnel', name: 'dt_growth_funnel_1h', type: 'dynamic-table', typeLabel: '动态表', lastRefreshAt: at, actualLagSeconds: 180, state: 'consistent', stateLabel: '与组快照一致', note: '' },
        { objectId: 'inventory', name: 'inventory_snapshot', type: 'streaming-table', typeLabel: 'Streaming Table', lastRefreshAt: at, actualLagSeconds: 180, state: 'consistent', stateLabel: '与组快照一致', note: '' },
        { objectId: 'orders', name: 'fact_orders', type: 'streaming-table', typeLabel: 'Streaming Table', lastRefreshAt: at, actualLagSeconds: 180, state: 'consistent', stateLabel: '与组快照一致', note: '' },
      ],
      memberCount: 3, consistentCount: 3, laggingCount: 0, missingCount: 0,
      snapshotSource: '共享刷新窗口提交的 Iceberg Snapshot', note: '所有成员共享同一快照时间。', evidence,
    },
    freezeBackfill: {
      state: 'collected', status: 'pending-approval', statusLabel: '等待审批',
      range: { kind: 'time-range', from: '2026-11-01T00:00:00Z', to: '2026-11-15T00:00:00Z', partitions: ['2026-11-01', '2026-11-02'], text: '按 order_day 分区冻结' },
      progressPercent: 0, processedPartitions: 0, totalPartitions: 15,
      idempotencyNote: '按 order_id 幂等 upsert。', note: '等待审批。', evidence,
    },
    costs: {
      state: 'collected', currency: 'USD', totalEstimatedCost: 2.66, averageEstimatedCost: 0.665,
      lastRefreshCost: 0.96, runCount: 4, rowsProcessed: 4_000_000, bytesProcessed: 1_500_000_000,
      costBasis: 'estimate', costBasisLabel: '估算成本', billingStatus: 'estimate-not-bill', isEstimate: true,
      attribution: { project: 'lakeview-modernization', environment: 'prod', domain: '用户增长域', owner: '用户增长域', pipelineId: '', assetId: 'events', warehouse: 'wh-analytics-large' },
      window: '演示窗口', note: '估算成本，不是账单。', evidence,
    },
    refreshSummary: {
      state: 'collected', runCount: 4, succeededRuns: 3, failedRuns: 0, skippedRuns: 1,
      totalRowsProcessed: 4_000_000, totalBytesProcessed: 1_500_000_000,
      lastRefreshAt: at, lastSuccessAt: at, lastFailureAt: null, note: '', evidence,
    },
    note: '', evidence,
  };
}

async function loadPanels() {
  return await server.ssrLoadModule('/src/components/declarative/DeclarativePanels.tsx') as typeof import('./DeclarativePanels.tsx');
}

async function renderPanels(value: DeclarativeDetail, runs: RefreshRun[]) {
  const {
    DeclarativeBackfillPanel,
    DeclarativeConsistencyPanel,
    DeclarativeCostPanel,
    DeclarativeDefinitionPanel,
    DeclarativeDependenciesPanel,
    DeclarativeHero,
    DeclarativeRefreshHistoryPanel,
    DeclarativeRefreshModePanel,
    DeclarativeSchedulePanel,
  } = await loadPanels();
  return renderToStaticMarkup(createElement('div', null,
    createElement(DeclarativeHero, { detail: value }),
    createElement(DeclarativeDefinitionPanel, { detail: value }),
    createElement(DeclarativeDependenciesPanel, { detail: value }),
    createElement(DeclarativeRefreshModePanel, { detail: value }),
    createElement(DeclarativeSchedulePanel, { detail: value }),
    createElement(DeclarativeRefreshHistoryPanel, { detail: value, runs, state: 'collected', reason: '', evidence }),
    createElement(DeclarativeConsistencyPanel, { detail: value }),
    createElement(DeclarativeBackfillPanel, { detail: value }),
    createElement(DeclarativeCostPanel, { detail: value }),
  ));
}

test('声明式详情提供定义 SQL、依赖表、刷新历史等价表、一致性成员与回填状态', async () => {
  const html = await renderPanels(detail(), [run, { ...run, refreshId: 'refresh-dt-2', result: 'skipped', resultLabel: '跳过', rowsProcessed: 0, bytesProcessed: 0, estimatedCost: 0, skipReason: '上游无新提交' }]);
  assert.match(html, /<figure[^>]*class="declarative-sql-figure"/);
  assert.match(html, /<pre[^>]*tabindex="0"[^>]*aria-label="dt_growth_funnel_1h 的定义 SQL"/);
  assert.match(html, /基表与下游依赖/);
  assert.match(html, /增长漏斗看板 funnel_daily/);
  assert.match(html, /刷新历史等价数据表/);
  assert.match(html, /<th scope="col">模式<\/th>/);
  assert.match(html, /<th scope="col">估算成本<\/th>/);
  assert.match(html, /<th scope="col">跳过 \/ 失败原因<\/th>/);
  assert.match(html, /全量刷新原因/);
  assert.match(html, /重新初始化原因/);
  assert.match(html, /一致快照时间/);
  assert.match(html, /inventory_snapshot/);
  assert.match(html, /等待审批/);
  assert.match(html, /按 order_id 幂等 upsert/);
  assert.match(html, /US\$2\.66/);
  assert.match(html, /estimate-not-bill/);
  assert.match(html, /角色|证据/);
  assert.match(html, /class="evidence-badge/);
  assert.match(html, /刷新耗时图/);
  assert.match(html, /跳过不是成功刷新/);
});

test('未采集区块使用 DataStatePanel 并解释 paused 原因', async () => {
  const {
    DeclarativeBackfillPanel,
    DeclarativeConsistencyPanel,
    DeclarativeCostPanel,
    DeclarativeDefinitionPanel,
    DeclarativeDependenciesPanel,
    DeclarativeHero,
    DeclarativeRefreshHistoryPanel,
    DeclarativeSchedulePanel,
  } = await loadPanels();
  const paused = detail();
  paused.object = { ...paused.object, status: 'paused', statusLabel: '已暂停', refreshInProgress: false };
  paused.schedule = { ...paused.schedule, state: 'not-collected', reason: '对象已暂停 14 天：调度器不再排定刷新。' };
  paused.failure = { ...paused.failure, state: 'not-collected', reason: '对象已暂停 14 天：最近失败信息未采集。' };
  paused.consistency = { ...paused.consistency, state: 'not-collected', reason: '对象已暂停：未参与当前一致快照采集。' };
  paused.freezeBackfill = { ...paused.freezeBackfill, state: 'not-collected', reason: '对象已暂停：冻结与回填状态未采集。' };
  paused.costs = { ...paused.costs, state: 'not-collected', reason: '对象已暂停：刷新成本未采集。' };
  paused.refreshSummary = { ...paused.refreshSummary, state: 'not-collected', reason: '对象已暂停：刷新历史未采集。' };
  const html = renderToStaticMarkup(createElement('div', null,
    createElement(DeclarativeHero, { detail: paused }),
    createElement(DeclarativeDefinitionPanel, { detail: paused }),
    createElement(DeclarativeDependenciesPanel, { detail: paused }),
    createElement(DeclarativeSchedulePanel, { detail: paused }),
    createElement(DeclarativeRefreshHistoryPanel, { detail: paused, runs: [], state: 'not-collected', reason: '对象已暂停：刷新历史未采集。', evidence }),
    createElement(DeclarativeConsistencyPanel, { detail: paused }),
    createElement(DeclarativeBackfillPanel, { detail: paused }),
    createElement(DeclarativeCostPanel, { detail: paused }),
  ));
  assert.match(html, /对象已暂停 14 天/);
  assert.match(html, /data-state-panel/);
  assert.match(html, /未采集/);
  assert.match(html, /定义 SQL/);
  assert.match(html, /基表与下游依赖/);
  assert.doesNotMatch(html, /<table[^>]*class="declarative-table declarative-refresh-table"/);
});

test('申请确认框使用原生 dialog，声明影响范围、审批要求与未执行边界', async () => {
  const { DeclarativeRequestDialog } = await server.ssrLoadModule('/src/components/declarative/DeclarativeRequestDialog.tsx') as typeof import('./DeclarativeRequestDialog.tsx');
  const html = renderToStaticMarkup(createElement(DeclarativeRequestDialog, {
    detail: detail(),
    action: 'refresh',
    onSubmit: async () => { throw new Error('not used'); },
    onClose: () => {},
  }));
  assert.match(html, /<dialog[^>]*aria-modal="true"/);
  assert.match(html, /不会执行刷新、暂停或恢复/);
  assert.match(html, /下游影响/);
  assert.match(html, /下次刷新/);
  assert.match(html, /成本估算/);
  assert.match(html, /需要人工审批 · 仅登记，不执行/);
  assert.match(html, /风险提示/);
  assert.match(html, /提交待审批申请/);
  assert.match(html, /只登记 · 不执行/);
});

test('空集合退化为 null 时冻结回填与一致性面板不崩溃（数据链路白屏回归）', async () => {
  const { DeclarativeBackfillPanel, DeclarativeConsistencyPanel } = await loadPanels();
  const broken = detail();
  broken.freezeBackfill = {
    ...broken.freezeBackfill,
    range: {
      kind: 'time-range',
      from: '2026-11-01T00:00:00Z',
      to: '2026-11-15T00:00:00Z',
      // 后端历史版本会把「已采集但为空」的集合序列化为 null，这里固定住容错行为。
      partitions: null as unknown as string[],
      text: '按时间区间冻结，共 0 个分区',
    },
  };
  broken.consistency = { ...broken.consistency, members: null as unknown as [] };
  const html = renderToStaticMarkup(createElement('div', null,
    createElement(DeclarativeBackfillPanel, { detail: broken }),
    createElement(DeclarativeConsistencyPanel, { detail: broken }),
  ));
  assert.match(html, /冻结与回填/);
  assert.match(html, /按时间区间冻结，共 0 个分区/);
  assert.doesNotMatch(html, /查看冻结分区清单/);
  assert.match(html, /一致性快照|一致快照时间/);
});