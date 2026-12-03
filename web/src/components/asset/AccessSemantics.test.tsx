import assert from 'node:assert/strict';
import { after, before, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { createElement } from 'react';
import type { ReactElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createServer, type ViteDevServer } from 'vite';
import type {
  AccessPermissionChange,
  AccessPolicyFamily,
  AccessRecord,
  AssetAccess,
  ConnectionAccessSummary,
  EvidenceMeta,
  FederationConnection,
} from '../../types.ts';

let server: ViteDevServer;
let AssetAccessView: (props: Record<string, unknown>) => ReactElement;
let ConnectionAccessView: (props: Record<string, unknown>) => ReactElement;

before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('../../..', import.meta.url)),
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true },
  });
  const accessModule = await server.ssrLoadModule('/src/components/asset/AssetAccess.tsx');
  AssetAccessView = accessModule.AssetAccess;
  const connectionModule = await server.ssrLoadModule('/src/components/federation/ConnectionAccess.tsx');
  ConnectionAccessView = connectionModule.ConnectionAccessView;
});

after(async () => {
  await server.close();
});

const evidence: EvidenceMeta = {
  origin: 'demo',
  observedAt: null,
  source: '内置权限演示数据',
  window: '权限语义测试',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

function configuredFamily<T>(items: T[], enforced: boolean): AccessPolicyFamily<T> {
  return { state: 'configured', enforced, items, evidence };
}

function missingFamily<T>(state: 'not-configured' | 'not-collected', reason: string): AccessPolicyFamily<T> {
  return { state, enforced: false, items: [], reason, evidence };
}

const access: AssetAccess = {
  assetId: 'orders',
  assetName: 'fact_orders',
  effectiveGrants: {
    state: 'collected',
    items: [
      {
        grantee: { type: 'user', name: 'zhang.wei' },
        objectLevel: 'column',
        object: 'lakeview.ods.fact_orders.customer_id',
        privilege: 'select',
        allowed: false,
        explicitDeny: true,
        source: 'role',
        sourcePath: ['role:data-analyst', 'user:zhang.wei'],
        sources: [
          { source: 'group', path: ['group:analysts', 'user:zhang.wei'], grantedBy: '李明', grantedAt: '2026-08-01T00:00:00Z', deny: false },
          { source: 'role', path: ['role:data-analyst', 'user:zhang.wei'], grantedBy: '合规平台', grantedAt: '2026-11-27T00:00:00Z', deny: true },
        ],
        grantedBy: '合规平台',
        grantedAt: '2026-11-27T00:00:00Z',
      },
    ],
    evidence,
  },
  policies: {
    rowFilters: configuredFamily([
      { name: 'analyst-warehouse-scope', expression: 'warehouse_id IN (1, 17)', scope: '表级 SELECT', appliesTo: ['group:trade-analysts'], enabled: true, enforced: true },
    ], true),
    columnMasks: configuredFamily([
      { name: 'customer-id-partial', column: 'customer_id', masking: 'partial', appliesTo: ['group:trade-analysts'], enabled: true, enforced: false, note: '远端尚未启用' },
    ], false),
    tagPolicies: missingFamily('not-configured', '该资产没有标签策略：已确认未配置。'),
    projectionRestrictions: missingFamily('not-collected', '该资产的投影限制尚未采集。'),
  },
  policySummary: { families: 4, enforced: 1, declared: 1, notConfigured: 1, notCollected: 1, enforcedItems: 1, declaredItems: 1 },
  sensitivity: {
    state: 'collected',
    threshold: 0.7,
    classifications: [
      { column: 'customer_id', tag: 'pii', source: 'automated-scanner', confidence: 0.61, lastScannedAt: '2026-11-26T00:00:00Z', note: '未人工复核', lowConfidence: true },
      { column: 'payload', tag: 'financial', source: 'manual', confidence: 0.99, lastScannedAt: '2026-11-26T00:00:00Z', lowConfidence: false },
    ],
    lowConfidenceCount: 1,
    note: '低置信度分类只作为建议。',
    evidence,
  },
  credential: {
    type: 'static-secret-ref',
    secretRef: 'vault://kv/lakeview/orders/reader',
    lastRotatedAt: '2026-11-20T00:00:00Z',
    expiresAt: '2026-12-09T12:00:00Z',
    rotationOwner: '',
    note: '轮换责任人缺失。',
    evidence,
  },
  networkBoundary: {
    privateLink: false,
    proxy: '',
    sourceIPPolicy: 'any',
    allowedCIDRs: [],
    note: '任意来源访问。',
    evidence,
  },
  accessRecordCount: 2,
  deniedRecordCount: 1,
  permissionChangeCount: 1,
  note: '演示权限形态。',
  evidence,
};

const records: AccessRecord[] = [
  {
    id: 'ar-1',
    actor: 'intern.lu',
    actorRole: 'data-analyst',
    object: 'lakeview.ods.fact_orders',
    columns: ['order_id', 'customer_id'],
    accessedAt: '2026-12-03T08:00:00Z',
    sourceApp: 'Ad-hoc SQL',
    resultRows: null,
    action: 'select',
    outcome: 'denied',
    denialReason: '列级显式 DENY 覆盖 allow。',
    evidence,
  },
  {
    id: 'ar-2',
    actor: 'zhang.wei',
    actorRole: 'data-analyst',
    object: 'lakeview.ods.fact_orders',
    columns: ['order_id'],
    accessedAt: '2026-12-03T07:00:00Z',
    sourceApp: 'orders_daily',
    resultRows: 12840,
    action: 'select',
    outcome: 'allowed',
    evidence,
  },
];

const changes: AccessPermissionChange[] = [
  {
    id: 'pc-1',
    changedAt: '2026-11-27T00:00:00Z',
    changedBy: '合规平台',
    grantee: { type: 'role', name: 'data-analyst' },
    objectLevel: 'column',
    object: 'lakeview.ods.fact_orders.customer_id',
    before: ['select'],
    after: [],
    changeType: 'deny',
    reason: '追加列级显式 DENY。',
    evidence,
  },
];

function renderAssetAccess(overrides: Record<string, unknown> = {}): string {
  return renderToStaticMarkup(createElement(AssetAccessView, {
    assetId: 'orders',
    assetName: 'fact_orders',
    access,
    state: 'collected',
    reason: '',
    evidence,
    records,
    recordsState: 'collected',
    recordsReason: '',
    recordsEvidence: evidence,
    changes,
    changesState: 'collected',
    changesReason: '',
    changesEvidence: evidence,
    onRetry: () => {},
    ...overrides,
  }));
}

test('权限与访问页签提供表格、策略四态、deny 与低置信度建议的可访问语义', () => {
  const html = renderAssetAccess();
  assert.match(html, /aria-label="fact_orders 权限与访问"/);
  assert.match(html, /<caption>有效权限/);
  assert.match(html, /<caption>敏感分类/);
  assert.match(html, /<caption>访问记录/);
  assert.match(html, /aria-label="权限变更时间线"/);
  assert.match(html, /DENY 优先/);
  assert.match(html, /显式拒绝/);
  assert.match(html, /group:analysts → user:zhang.wei/);
  assert.match(html, /已强制/);
  assert.match(html, /已声明/);
  assert.match(html, /未配置/);
  assert.match(html, /未采集/);
  assert.match(html, /低置信度建议/);
  assert.match(html, /置信度 61%/);
  assert.match(html, /仅显示引用，不包含任何密钥值/);
  assert.match(html, /vault:\/\/kv\/lakeview\/orders\/reader/);
  assert.doesNotMatch(html, /secretValue|password=|BEGIN PRIVATE/);
  assert.match(html, /已拒绝/);
  assert.match(html, /列级显式 DENY 覆盖 allow/);
  assert.match(html, /未采集/);
  assert.match(html, /高风险/);
  assert.match(html, /移除/);
});

test('权限与访问缺失时展示数据状态与证据，不渲染空表格', () => {
  const html = renderAssetAccess({ access: null, state: 'not-connected', reason: '当前目录不存在该资产' });
  assert.match(html, /当前目录不存在该资产/);
  assert.match(html, /未接入/);
  assert.doesNotMatch(html, /<caption>有效权限/);
});

function connection(overrides: Partial<FederationConnection> = {}): FederationConnection {
  return {
    id: 'glue-orders-demo',
    name: '订单域 · Glue / Iceberg',
    kind: 'catalog',
    provider: 'AWS Glue + Iceberg REST',
    description: '演示连接',
    origin: 'demo',
    status: 'warning',
    access: 'read-only',
    endpoint: 'glue.us-east-1.amazonaws.com',
    localName: 'lakeview_orders',
    owner: '交易数据域',
    syncScope: 'orders',
    capabilities: [],
    health: [],
    mappings: [],
    ...overrides,
  };
}

const summary: ConnectionAccessSummary = {
  connectionId: 'glue-orders-demo',
  connectionName: '订单域 · Glue / Iceberg',
  connectionKind: 'catalog',
  intent: 'read-only',
  intentNote: '意图来自本地连接定义。',
  effective: {
    mode: 'read-write',
    verified: true,
    source: '远端授权清单（演示）',
    note: '远端角色仍带 INSERT。',
    grantees: [],
  },
  consistency: 'inconsistent',
  consistencyReason: '本地意图为只读，但远端实际授予了写入权限。',
  note: '演示数据。',
  evidence,
};

test('连接检查器并排展示只读意图、实际权限与不一致原因', () => {
  const html = renderToStaticMarkup(createElement(ConnectionAccessView, {
    connection: connection(),
    summary,
    state: 'collected',
    reason: '',
    evidence,
    onRefresh: () => {},
  }));
  assert.match(html, /aria-label="订单域 · Glue \/ Iceberg 实际有效权限"/);
  assert.match(html, /只读意图/);
  assert.match(html, /实际可读写/);
  assert.match(html, /意图与实际不一致/);
  assert.match(html, /本地意图为只读，但远端实际授予了写入权限/);
  assert.match(html, /只读意图不等于远端已强制只读/);
});

test('连接访问无法验证时显示无法验证而不是一致或只读', () => {
  const unverifiedSummary: ConnectionAccessSummary = {
    ...summary,
    intent: 'unverified',
    effective: { mode: 'not-collected', verified: false, source: '', note: '未执行远端授权发现。', grantees: [] },
    consistency: 'unverified',
    consistencyReason: '没有任何远端授权证据。',
  };
  const html = renderToStaticMarkup(createElement(ConnectionAccessView, {
    connection: connection({ id: 'config', access: 'unverified' }),
    summary: unverifiedSummary,
    state: 'collected',
    reason: '',
    evidence,
    onRefresh: () => {},
  }));
  assert.match(html, /无法验证/);
  assert.match(html, /实际权限未采集/);
  assert.doesNotMatch(html, /意图与实际一致/);
});

test('连接访问缺失时展示未接入状态与原因', () => {
  const html = renderToStaticMarkup(createElement(ConnectionAccessView, {
    connection: connection(),
    summary: null,
    state: 'not-connected',
    reason: '连接不在当前联邦演示目录中',
    evidence,
    onRefresh: () => {},
  }));
  assert.match(html, /未接入/);
  assert.match(html, /连接不在当前联邦演示目录中/);
  assert.doesNotMatch(html, /意图与实际一致/);
});
