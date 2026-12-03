import assert from 'node:assert/strict';
import test from 'node:test';
import {
  ACCESS_ASSET_TAB,
  AI_ASSET_TAB,
  ASSET_TABS,
  DEFAULT_ASSET_TAB,
  LINEAGE_ASSET_TAB,
  QUALITY_ASSET_TAB,
  SCHEMA_ASSET_TAB,
  SEMANTICS_ASSET_TAB,
  SNAPSHOTS_ASSET_TAB,
  USAGE_ASSET_TAB,
  buildAssetTabs,
  getAssetTabFromSearch,
  isAssetTabId,
  resolveAssetTab,
  withAssetTabInUrl,
} from './assetTabs.ts';
import type { AssetProfile } from './types.ts';

test('已注册页签为概览、Schema、质量、血缘、快照与维护、权限与访问、使用与共享、语义与 AI 与模型，未实现能力不建立空导航', () => {
  assert.deepEqual(ASSET_TABS.map((tab) => tab.id), ['overview', 'schema', 'quality', 'lineage', 'snapshots', 'access', 'usage', 'semantics', 'ai']);
  assert.equal(ASSET_TABS[0].label, '概览');
  assert.equal(ASSET_TABS[1].label, 'Schema');
  assert.equal(ASSET_TABS[2].label, '质量');
  assert.equal(ASSET_TABS[3].label, '血缘');
  assert.equal(ASSET_TABS[4].label, '快照与维护');
  assert.equal(ASSET_TABS[5].label, '权限与访问');
  assert.equal(ASSET_TABS[6].label, '使用与共享');
  assert.equal(ASSET_TABS[7].label, '语义');
  assert.equal(ASSET_TABS[8].label, 'AI 与模型');
  assert.equal(DEFAULT_ASSET_TAB, 'overview');
  assert.equal(SCHEMA_ASSET_TAB, 'schema');
  assert.equal(QUALITY_ASSET_TAB, 'quality');
  assert.equal(LINEAGE_ASSET_TAB, 'lineage');
  assert.equal(SNAPSHOTS_ASSET_TAB, 'snapshots');
  assert.equal(ACCESS_ASSET_TAB, 'access');
  assert.equal(USAGE_ASSET_TAB, 'usage');
  assert.equal(SEMANTICS_ASSET_TAB, 'semantics');
  assert.equal(AI_ASSET_TAB, 'ai');
});

test('Schema 页签只在数据可用时展示', () => {
  assert.deepEqual(buildAssetTabs().map((tab) => tab.id), ['overview']);
  assert.deepEqual(buildAssetTabs(null, { available: false }).map((tab) => tab.id), ['overview']);
  assert.deepEqual(buildAssetTabs(null, { available: true }).map((tab) => tab.id), ['overview', 'schema']);
  const withCount = buildAssetTabs(null, { available: true, fieldCount: 9 });
  assert.equal(withCount.length, 2);
  assert.equal(withCount[1].hint, '9 字段');
  const withoutCount = buildAssetTabs(null, { available: true, fieldCount: 0 });
  assert.equal(withoutCount[1].hint, undefined);
  assert.equal(buildAssetTabs(null, { available: true, fieldCount: Number.NaN })[1].hint, undefined);
});

test('质量页签只在质量明细可用时展示，无规则也保留以暴露覆盖率缺口', () => {
  assert.deepEqual(buildAssetTabs(null, null, null, { available: false }).map((tab) => tab.id), ['overview']);
  assert.deepEqual(buildAssetTabs(null, null, null, { available: true, ruleCount: 6 }).map((tab) => tab.id), ['overview', 'quality']);
  const withRules = buildAssetTabs(null, null, null, { available: true, ruleCount: 6, failedRuleCount: 1, scoreState: 'calculated' });
  assert.equal(withRules[1].hint, '6 规则 · 1 失败');
  const notRun = buildAssetTabs(null, null, null, { available: true, ruleCount: 3, scoreState: 'not-run' });
  assert.equal(notRun[1].hint, '3 规则 · 未运行');
  const noRules = buildAssetTabs(null, null, null, { available: true, ruleCount: 0, scoreState: 'not-collected' });
  assert.equal(noRules[1].hint, '无规则');
  assert.equal(buildAssetTabs(null, null, null, { available: true })[1].hint, undefined);
  assert.deepEqual(
    buildAssetTabs(null, { available: true }, { available: true }, { available: true, ruleCount: 2 }).map((tab) => tab.id),
    ['overview', 'schema', 'quality', 'lineage'],
  );
});

test('血缘页签只在数据可用时展示，遮罩节点同样视为可用数据', () => {
  assert.deepEqual(buildAssetTabs(null, null, { available: false }).map((tab) => tab.id), ['overview']);
  assert.deepEqual(buildAssetTabs(null, null, { available: true }).map((tab) => tab.id), ['overview', 'lineage']);
  const withCount = buildAssetTabs(null, null, { available: true, nodeCount: 8, maskedCount: 1 });
  assert.equal(withCount.length, 2);
  assert.equal(withCount[1].hint, '8 节点 · 1 受限');
  assert.equal(buildAssetTabs(null, null, { available: true, nodeCount: 8, maskedCount: 0 })[1].hint, '8 节点');
  assert.equal(buildAssetTabs(null, null, { available: true, nodeCount: 0 })[1].hint, undefined);
  assert.equal(buildAssetTabs(null, null, { available: true, nodeCount: Number.NaN })[1].hint, undefined);
  // 权限受限不等于无数据：即使只有遮罩节点，也必须保留血缘页签。
  assert.deepEqual(buildAssetTabs(null, null, { available: true, nodeCount: 1, maskedCount: 1 }).map((tab) => tab.id), ['overview', 'lineage']);
  assert.deepEqual(buildAssetTabs(null, { available: true }, { available: true }).map((tab) => tab.id), ['overview', 'schema', 'lineage']);
});

test('快照与维护页签只在快照明细可用时展示，视图资产保留页签解释无物理布局', () => {
  assert.deepEqual(buildAssetTabs(null, null, null, null, { available: false }).map((tab) => tab.id), ['overview']);
  assert.deepEqual(
    buildAssetTabs(null, null, null, null, { available: true, snapshotCount: 10, hasPhysicalLayout: true }).map((tab) => tab.id),
    ['overview', 'snapshots'],
  );
  const withCount = buildAssetTabs(null, null, null, null, { available: true, snapshotCount: 10, hasPhysicalLayout: true });
  assert.equal(withCount[1].hint, '10 快照');
  const withoutCount = buildAssetTabs(null, null, null, null, { available: true, snapshotCount: 0, hasPhysicalLayout: true });
  assert.equal(withoutCount[1].hint, undefined);
  const view = buildAssetTabs(null, null, null, null, { available: true, snapshotCount: 0, hasPhysicalLayout: false });
  assert.deepEqual(view.map((tab) => tab.id), ['overview', 'snapshots']);
  assert.equal(view[1].hint, '无物理布局');
  assert.deepEqual(
    buildAssetTabs(null, { available: true }, { available: true }, { available: true, ruleCount: 2 }, { available: true, snapshotCount: 3 }).map((tab) => tab.id),
    ['overview', 'schema', 'quality', 'lineage', 'snapshots'],
  );
  assert.equal(resolveAssetTab('snapshots', buildAssetTabs(null)), 'overview');
  assert.equal(resolveAssetTab('snapshots', buildAssetTabs(null, null, null, null, { available: true })), 'snapshots');
});

test('权限与访问页签只在聚合可用时展示，拒绝与低置信度优先作为提示', () => {
  assert.deepEqual(buildAssetTabs(null, null, null, null, null, { available: false }).map((tab) => tab.id), ['overview']);
  const basic = buildAssetTabs(null, null, null, null, null, { available: true, grantCount: 12 });
  assert.deepEqual(basic.map((tab) => tab.id), ['overview', 'access']);
  assert.equal(basic[1].hint, '12 授权');
  const risk = buildAssetTabs(null, null, null, null, null, { available: true, grantCount: 12, deniedRecordCount: 2, lowConfidenceCount: 3 });
  assert.equal(risk[1].hint, '2 拒绝 · 3 低置信度');
  const lowConfidence = buildAssetTabs(null, null, null, null, null, { available: true, grantCount: 4, lowConfidenceCount: 4 });
  assert.equal(lowConfidence[1].hint, '4 低置信度');
  const noCount = buildAssetTabs(null, null, null, null, null, { available: true });
  assert.equal(noCount[1].hint, undefined);
  assert.deepEqual(
    buildAssetTabs(null, { available: true }, { available: true }, { available: true, ruleCount: 2 }, { available: true, snapshotCount: 3 }, { available: true, grantCount: 5 }).map((tab) => tab.id),
    ['overview', 'schema', 'quality', 'lineage', 'snapshots', 'access'],
  );
  assert.equal(resolveAssetTab('access', buildAssetTabs(null)), 'overview');
  assert.equal(resolveAssetTab('access', buildAssetTabs(null, null, null, null, null, { available: true })), 'access');
});

test('使用与共享页签只在数据可用时展示，未确认消费者优先于查询次数提示', () => {
  assert.deepEqual(buildAssetTabs(null, null, null, null, null, null, { available: false }).map((tab) => tab.id), ['overview']);
  const basic = buildAssetTabs(null, null, null, null, null, null, { available: true, queryCount: 128460 });
  assert.deepEqual(basic.map((tab) => tab.id), ['overview', 'usage']);
  assert.match(basic[1].hint ?? '', /128,460 次查询/);
  const zero = buildAssetTabs(null, null, null, null, null, null, { available: true, queryCount: 0 });
  assert.equal(zero[1].hint, '无访问记录');
  const deprecating = buildAssetTabs(null, null, null, null, null, null, { available: true, queryCount: 8640, unconfirmedConsumerCount: 3 });
  assert.equal(deprecating[1].hint, '3 消费者待确认');
  const noCount = buildAssetTabs(null, null, null, null, null, null, { available: true });
  assert.equal(noCount[1].hint, undefined);
  assert.deepEqual(
    buildAssetTabs(null, { available: true }, { available: true }, { available: true, ruleCount: 2 }, { available: true, snapshotCount: 3 }, { available: true, grantCount: 5 }, { available: true, queryCount: 10 }).map((tab) => tab.id),
    ['overview', 'schema', 'quality', 'lineage', 'snapshots', 'access', 'usage'],
  );
  assert.equal(resolveAssetTab('usage', buildAssetTabs(null)), 'overview');
  assert.equal(resolveAssetTab('usage', buildAssetTabs(null, null, null, null, null, null, { available: true })), 'usage');
});

test('语义页签只在语义定义可用时展示，fan-out 风险优先于认证数量提示', () => {
  assert.deepEqual(buildAssetTabs(null, null, null, null, null, null, null, { available: false }).map((tab) => tab.id), ['overview']);
  const basic = buildAssetTabs(null, null, null, null, null, null, null, { available: true, metricCount: 5 });
  assert.deepEqual(basic.map((tab) => tab.id), ['overview', 'semantics']);
  assert.equal(basic[1].hint, '5 指标');
  const risky = buildAssetTabs(null, null, null, null, null, null, null, { available: true, metricCount: 5, certifiedCount: 3, fanOutCount: 2 });
  assert.equal(risky[1].hint, '5 指标 · 2 fan-out');
  const certified = buildAssetTabs(null, null, null, null, null, null, null, { available: true, metricCount: 3, certifiedCount: 2, fanOutCount: 0 });
  assert.equal(certified[1].hint, '3 指标 · 2 已认证');
  const noCount = buildAssetTabs(null, null, null, null, null, null, null, { available: true });
  assert.equal(noCount[1].hint, undefined);
  assert.deepEqual(
    buildAssetTabs(null, { available: true }, { available: true }, { available: true, ruleCount: 2 }, { available: true, snapshotCount: 3 }, { available: true, grantCount: 5 }, { available: true, queryCount: 10 }, { available: true, metricCount: 2 }).map((tab) => tab.id),
    ['overview', 'schema', 'quality', 'lineage', 'snapshots', 'access', 'usage', 'semantics'],
  );
  assert.equal(resolveAssetTab('semantics', buildAssetTabs(null)), 'overview');
  assert.equal(resolveAssetTab('semantics', buildAssetTabs(null, null, null, null, null, null, null, { available: true })), 'semantics');
});

test('AI 与模型页签只在有 AI 消费者时展示，风险与低置信度优先于数量提示', () => {
  assert.deepEqual(buildAssetTabs(undefined, null, null, null, null, null, null, null, { available: false }).map((tab) => tab.id), ['overview']);
  const basic = buildAssetTabs(undefined, null, null, null, null, null, null, null, { available: true, consumerCount: 3 });
  assert.deepEqual(basic.map((tab) => tab.id), ['overview', 'ai']);
  assert.equal(basic[1].hint, '3 资产');
  const risky = buildAssetTabs(undefined, null, null, null, null, null, null, null, { available: true, consumerCount: 3, attentionCount: 2 });
  assert.equal(risky[1].hint, '3 资产 · 2 需优先处理');
  const lowConfidence = buildAssetTabs(undefined, null, null, null, null, null, null, null, { available: true, consumerCount: 2, lowConfidenceCount: 4 });
  assert.equal(lowConfidence[1].hint, '2 资产 · 4 低置信度');
  const noCount = buildAssetTabs(undefined, null, null, null, null, null, null, null, { available: true });
  assert.equal(noCount[1].hint, undefined);
  assert.deepEqual(
    buildAssetTabs(undefined, { available: true }, { available: true }, { available: true, ruleCount: 2 }, { available: true, snapshotCount: 3 }, { available: true, grantCount: 5 }, { available: true, queryCount: 10 }, { available: true, metricCount: 2 }, { available: true, consumerCount: 1 }).map((tab) => tab.id),
    ['overview', 'schema', 'quality', 'lineage', 'snapshots', 'access', 'usage', 'semantics', 'ai'],
  );
  assert.equal(resolveAssetTab('ai', buildAssetTabs(undefined)), 'overview');
  assert.equal(resolveAssetTab('ai', buildAssetTabs(undefined, null, null, null, null, null, null, null, { available: true })), 'ai');
  assert.equal(resolveAssetTab('ai', buildAssetTabs(undefined, null, null, null, null, null, null, null, { available: false })), 'overview');
});

test('概览页签继续显示画像字段数提示，未采集时不显示 0', () => {
  const withFields = buildAssetTabs({ fieldGuide: { fieldCount: 5 } } as unknown as AssetProfile);
  assert.equal(withFields.length, 1);
  assert.equal(withFields[0].hint, '5 字段');
  const withoutFields = buildAssetTabs({ fieldGuide: { fieldCount: 0 } } as unknown as AssetProfile);
  assert.equal(withoutFields[0].hint, undefined);
  assert.equal(buildAssetTabs(null)[0].hint, undefined);
});

test('未知页签回落到概览；Schema / 质量 / 血缘 / 快照无数据时同样回落，不渲染空面板', () => {
  assert.equal(resolveAssetTab('overview'), 'overview');
  assert.equal(resolveAssetTab(' overview '), 'overview');
  assert.equal(resolveAssetTab('schema'), 'schema');
  assert.equal(resolveAssetTab(' schema '), 'schema');
  assert.equal(resolveAssetTab('schema', buildAssetTabs(null)), 'overview');
  assert.equal(resolveAssetTab('lineage'), 'lineage');
  assert.equal(resolveAssetTab(' lineage '), 'lineage');
  assert.equal(resolveAssetTab('lineage', buildAssetTabs(null, { available: true })), 'overview');
  assert.equal(resolveAssetTab('lineage', buildAssetTabs(null, null, { available: true })), 'lineage');
  assert.equal(resolveAssetTab('quality'), 'quality');
  assert.equal(resolveAssetTab(' quality '), 'quality');
  assert.equal(resolveAssetTab('quality', buildAssetTabs(null)), 'overview');
  assert.equal(resolveAssetTab('quality', buildAssetTabs(null, null, null, { available: true })), 'quality');
  assert.equal(resolveAssetTab('snapshots'), 'snapshots');
  assert.equal(resolveAssetTab(' snapshots '), 'snapshots');
  assert.equal(resolveAssetTab('snapshots', buildAssetTabs(null, null, null, null, { available: false })), 'overview');
  assert.equal(resolveAssetTab('semantics'), 'semantics');
  assert.equal(resolveAssetTab(' semantics '), 'semantics');
  assert.equal(resolveAssetTab('semantics', buildAssetTabs(null)), 'overview');
  assert.equal(resolveAssetTab('semantics', buildAssetTabs(null, null, null, null, null, null, null, { available: true })), 'semantics');
  assert.equal(resolveAssetTab(''), 'overview');
  assert.equal(resolveAssetTab(null), 'overview');
  assert.equal(resolveAssetTab(undefined), 'overview');
  assert.equal(resolveAssetTab('schema', []), 'overview');
});

test('页签判断只认已实现页签', () => {
  assert.equal(isAssetTabId('overview'), true);
  assert.equal(isAssetTabId('schema'), true);
  assert.equal(isAssetTabId('quality'), true);
  assert.equal(isAssetTabId('lineage'), true);
  assert.equal(isAssetTabId('snapshots'), true);
  assert.equal(isAssetTabId('access'), true);
  assert.equal(isAssetTabId(' schema '), true);
  assert.equal(isAssetTabId(' quality '), true);
  assert.equal(isAssetTabId(' lineage '), true);
  assert.equal(isAssetTabId(' snapshots '), true);
  assert.equal(isAssetTabId(' access '), true);
  assert.equal(isAssetTabId('usage'), true);
  assert.equal(isAssetTabId(' usage '), true);
  assert.equal(isAssetTabId('semantics'), true);
  assert.equal(isAssetTabId(' semantics '), true);
  assert.equal(isAssetTabId('ai'), true);
  assert.equal(isAssetTabId(' ai '), true);
  for (const id of ['semantic', 'ais', '', null, undefined]) {
    assert.equal(isAssetTabId(id), false, `${String(id)} 不应被当作已实现页签`);
  }
  assert.equal(isAssetTabId('schema', buildAssetTabs(null)), false);
  assert.equal(isAssetTabId('schema', buildAssetTabs(null, { available: true })), true);
  assert.equal(isAssetTabId('quality', buildAssetTabs(null)), false);
  assert.equal(isAssetTabId('quality', buildAssetTabs(null, null, null, { available: true })), true);
  assert.equal(isAssetTabId('lineage', buildAssetTabs(null)), false);
  assert.equal(isAssetTabId('lineage', buildAssetTabs(null, null, { available: true })), true);
  assert.equal(isAssetTabId('snapshots', buildAssetTabs(null)), false);
  assert.equal(isAssetTabId('snapshots', buildAssetTabs(null, null, null, null, { available: true })), true);
  assert.equal(isAssetTabId('semantics', buildAssetTabs(null)), false);
  assert.equal(isAssetTabId('semantics', buildAssetTabs(null, null, null, null, null, null, null, { available: true })), true);
  assert.equal(isAssetTabId('ai', buildAssetTabs(null)), false);
  assert.equal(isAssetTabId('ai', buildAssetTabs(undefined, null, null, null, null, null, null, null, { available: true, consumerCount: 1 })), true);
});

test('步骤 23：atab 深链接可恢复质量 / 血缘 / 权限等资产页签', () => {
  assert.equal(getAssetTabFromSearch('?page=assets&asset=orders&atab=quality'), 'quality');
  assert.equal(getAssetTabFromSearch('?atab=%20access%20'), 'access');
  assert.equal(getAssetTabFromSearch('?atab='), undefined);
  assert.equal(withAssetTabInUrl('quality', 'http://localhost:5173/?page=assets&asset=orders#quality'), '/?page=assets&asset=orders&atab=quality#quality');
  assert.equal(withAssetTabInUrl('overview', 'http://localhost:5173/?page=assets&asset=orders&atab=quality'), '/?page=assets&asset=orders');
});
