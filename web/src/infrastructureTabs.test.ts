import assert from 'node:assert/strict';
import test from 'node:test';
import {
  CLUSTERS_INFRASTRUCTURE_TAB,
  COSTS_INFRASTRUCTURE_TAB,
  DEFAULT_INFRASTRUCTURE_TAB,
  INFRASTRUCTURE_TABS,
  INFRASTRUCTURE_TAB_PARAM,
  WAREHOUSE_INFRASTRUCTURE_TAB,
  buildInfrastructureTabs,
  buildWarehouseCapacityTabs,
  describeCostsTabHint,
  describeWarehouseTabHint,
  getInfrastructureTabFromSearch,
  isInfrastructureTabId,
  resolveInfrastructureTab,
  withInfrastructureTabInUrl,
} from './infrastructureTabs.ts';

test('计算与存储默认包含集群视图与成本预算两个页签', () => {
  assert.deepEqual(INFRASTRUCTURE_TABS.map((tab) => tab.id), ['clusters', 'costs']);
  assert.equal(DEFAULT_INFRASTRUCTURE_TAB, CLUSTERS_INFRASTRUCTURE_TAB);
  assert.equal(COSTS_INFRASTRUCTURE_TAB, 'costs');
  assert.equal(INFRASTRUCTURE_TAB_PARAM, 'itab');
  assert.equal(INFRASTRUCTURE_TABS[0].label, '集群视图');
  assert.equal(INFRASTRUCTURE_TABS[1].label, '成本与预算');
});

test('成本页签提示只描述非实时与延迟', () => {
  const tabs = buildInfrastructureTabs({ costsHint: '非实时' });
  assert.equal(tabs.length, 2);
  assert.equal(tabs[1].hint, '非实时');
  assert.equal(tabs[0].hint, undefined);
  assert.equal(buildInfrastructureTabs()[1].hint, undefined);
  assert.equal(describeCostsTabHint(undefined), '非实时');
  assert.equal(describeCostsTabHint({ available: false, dataDelayHours: 72 }), undefined);
  assert.equal(describeCostsTabHint({ available: true, dataDelayHours: 72 }), '非实时 · 72h');
  assert.equal(describeCostsTabHint({ available: true, dataDelayHours: null }), '非实时');
  assert.equal(describeCostsTabHint({ available: true, dataDelayHours: 0 }), '非实时');
});

test('后续步骤追加页签时保持内置顺序并忽略重复 id', () => {
  const tabs = buildInfrastructureTabs({
    costsHint: '非实时',
    extraTabs: [
      { id: 'warehouse', label: 'Warehouse 容量' },
      { id: 'costs', label: '重复的成本页签' },
      { id: '  ', label: '空白 id' },
    ],
  });
  assert.deepEqual(tabs.map((tab) => tab.id), ['clusters', 'costs', 'warehouse']);
  assert.equal(tabs[2].label, 'Warehouse 容量');
  assert.equal(buildInfrastructureTabs({ extraTabs: [] }).length, 2);
});

test('未知页签 id 回到集群视图，合法 id 原样返回', () => {
  assert.equal(resolveInfrastructureTab('costs'), 'costs');
  assert.equal(resolveInfrastructureTab(' clusters '), 'clusters');
  assert.equal(resolveInfrastructureTab('warehouse'), 'clusters');
  assert.equal(resolveInfrastructureTab(undefined), 'clusters');
  assert.equal(resolveInfrastructureTab(null), 'clusters');
  const withExtra = buildInfrastructureTabs({ extraTabs: [{ id: 'warehouse', label: 'Warehouse 容量' }] });
  assert.equal(resolveInfrastructureTab('warehouse', withExtra), 'warehouse');
  assert.equal(isInfrastructureTabId('costs'), true);
  assert.equal(isInfrastructureTabId('warehouse'), false);
  assert.equal(isInfrastructureTabId('warehouse', withExtra), true);
  assert.equal(isInfrastructureTabId(''), false);
});

test('步骤 15 通过 extraTabs 增量注册 Warehouse 与容量页签', () => {
  const tabs = buildWarehouseCapacityTabs({ costsHint: '非实时', warehouseHint: '演示 · 非实时' });
  assert.deepEqual(tabs.map((tab) => tab.id), ['clusters', 'costs', WAREHOUSE_INFRASTRUCTURE_TAB]);
  assert.equal(tabs[2].label, 'Warehouse 与容量');
  assert.equal(tabs[2].hint, '演示 · 非实时');
  assert.equal(tabs[0].hint, undefined);
  assert.equal(tabs[1].hint, '非实时');
  assert.equal(resolveInfrastructureTab('warehouse', tabs), 'warehouse');
  assert.equal(isInfrastructureTabId('warehouse', tabs), true);
  // 不传 warehouseHint 时不追加提示，也不改变内置页签顺序。
  assert.equal(buildWarehouseCapacityTabs().length, 3);
  assert.equal(buildWarehouseCapacityTabs()[2].hint, undefined);
  assert.equal(INFRASTRUCTURE_TABS.length, 2);
});

test('Warehouse 页签提示固定标注演示与非实时', () => {
  assert.equal(describeWarehouseTabHint(undefined), '演示 · 非实时');
  assert.equal(describeWarehouseTabHint({ available: false }), undefined);
  assert.equal(describeWarehouseTabHint({ available: true, origin: 'demo' }), '演示 · 非实时');
  assert.equal(describeWarehouseTabHint({ available: true, origin: 'runtime' }), '非实时');
});

test('步骤 23：itab 深链接可恢复成本 / Warehouse 页签', () => {
  assert.equal(getInfrastructureTabFromSearch('?page=infrastructure&itab=costs'), 'costs');
  assert.equal(getInfrastructureTabFromSearch('?itab=%20warehouse%20'), 'warehouse');
  assert.equal(getInfrastructureTabFromSearch('?itab='), undefined);
  assert.equal(withInfrastructureTabInUrl('costs', 'http://localhost:5173/?page=infrastructure#costs'), '/?page=infrastructure&itab=costs#costs');
  assert.equal(withInfrastructureTabInUrl('clusters', 'http://localhost:5173/?page=infrastructure&itab=costs'), '/?page=infrastructure');
});
