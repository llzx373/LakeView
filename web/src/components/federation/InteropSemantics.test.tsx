import assert from 'node:assert/strict';
import { after, before, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createServer, type ViteDevServer } from 'vite';
import type {
  EvidenceMeta,
  FederationConnection,
  InteropBlock,
  InteropBoundary,
  InteropCatalogOwnership,
  InteropCatalogSync,
  InteropCostAndEgressRisk,
  InteropEngineAccessMatrix,
  InteropResponsibilityMatrix,
  InteropStorageBoundary,
  InteropTableTypeSummary,
  InteropWriteConflictState,
} from '../../types.ts';

let server: ViteDevServer;
before(async () => {
  server = await createServer({ root: fileURLToPath(new URL('../../..', import.meta.url)), appType: 'custom', logLevel: 'silent', server: { middlewareMode: true } });
});
after(async () => { await server.close(); });

const evidence: EvidenceMeta = {
  origin: 'demo',
  observedAt: null,
  source: '内置互操作演示数据',
  window: '互操作语义测试',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

function collected<T>(value: T): InteropBlock<T> {
  return { collected: true, value, evidence };
}

function missing<T>(reason: string): InteropBlock<T> {
  return { collected: false, reason, value: null, evidence };
}

const connection: FederationConnection = {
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
};

const ownership: InteropCatalogOwnership = {
  catalogType: 'aws-glue',
  catalogOwner: '交易数据域（AWS 账户 2210）',
  metadataPointerManager: 'remote-rest-catalog',
  databaseCount: 4,
  tableCount: 27,
  scopeNote: 'orders / customers（演示范围）',
  note: 'metadata pointer 由远端 REST Catalog 持有',
};

const storage: InteropStorageBoundary = {
  dataLocationPrefix: 's3://trade-lake-prod-apse1/orders/data/',
  metadataLocationPrefix: 's3://trade-lake-prod-apse1/orders/metadata/',
  storageSystem: 's3',
  storageOwner: '交易数据域',
  crossAccount: true,
  managedStorage: false,
  boundaryNote: '外部存储边界：跨账户访问需存储桶策略与 KMS 授权。',
  note: '演示未发起真实 S3 请求。',
};

const engines: InteropEngineAccessMatrix = {
  engines: [
    { engineId: 'flink', engineName: 'Apache Flink', accessPath: 'rest-catalog', readable: true, writable: false, credentialMode: 'vended-credentials', writeConstraints: ['远端未授予写权限'], note: '' },
    { engineId: 'bi-engine', engineName: '外部 BI 查询引擎', accessPath: 'external-catalog', readable: true, writable: false, credentialMode: 'none', writeConstraints: [], note: '' },
  ],
  note: '所有引擎都是只读。',
};

const tableTypes: InteropTableTypeSummary = {
  tables: [
    { tableType: 'managed', count: 0, localAssetIds: [], storageOwner: 'data-owner', metadataOwner: 'remote-catalog', deleteOwner: 'data-owner', difference: '本连接没有托管表。', note: '' },
    { tableType: 'external-catalog', count: 27, localAssetIds: [], storageOwner: 'data-owner', metadataOwner: 'remote-catalog', deleteOwner: 'data-owner', difference: 'metadata pointer 在远端 Catalog。', note: '远端表不在本地目录。' },
  ],
  note: '表类型与本地资产目录使用同一枚举。',
};

const sync: InteropCatalogSync = {
  mode: 'rest-catalog-events',
  state: 'failed',
  stateReason: '最近一次同步失败：跨账户凭证过期。',
  intervalSeconds: 3600,
  lastRefreshAt: '2026-12-03T06:41:00Z',
  lagSeconds: 7320,
  cursor: 'rest-cursor=2026-12-03T06:41Z/7f3a',
  errors: [{ code: 'auth-expired', message: '跨账户临时凭证过期，REST Catalog 返回 401', occurredAt: '2026-12-03T06:41:00Z', retryable: true }],
  note: '失败与未配置不同。',
};

const conflicts: InteropWriteConflictState = {
  conflictCount: 2,
  lastConflictAt: '2026-12-03T05:41:00Z',
  commitFailureCount: 3,
  failureReasons: ['并发提交冲突：远端 Catalog 乐观锁拒绝'],
  engines: ['spark-demo', 'flink'],
  advisory: '建议把写入收敛到单一引擎。',
  advisoryOnly: true,
  note: '演示编排的提交日志。',
};

const costEgress: InteropCostAndEgressRisk = {
  refreshCost: { basis: 'REST Catalog 事件 + 每小时兜底轮询', callsPerDay: 24, costOwner: '交易数据域（远端账户）', isEstimate: true, note: '估算调用量，非账单。' },
  queryCost: { basis: '远端账户执行扫描', callsPerDay: null, costOwner: '交易数据域（远端账户）', isEstimate: true, note: '' },
  egress: {
    level: 'medium', crossCloud: false, crossRegion: true, publicInternet: false, requiresApproval: true,
    description: '跨区域（us-east-1 → ap-southeast-1）读取会产生 egress 费用。', note: '风险等级为演示评估。',
  },
  billingNote: '调用量与跨区域流量均为估算口径，不是账单。',
};

const matrix: InteropResponsibilityMatrix = {
  items: [
    { area: 'catalog-metadata', owner: 'remote-catalog', ownerNote: '远端 REST Catalog 团队', detail: 'metadata pointer 由远端维护。', undefined: false },
    { area: 'backup', owner: 'undefined', ownerNote: '未界定', detail: '外部存储桶的备份策略没有登记责任人。', undefined: true },
    { area: 'maintenance', owner: 'remote-catalog', ownerNote: '远端 REST Catalog 团队', detail: '压缩与清理由远端负责。', undefined: false },
  ],
  definedCount: 2,
  undefinedCount: 1,
  note: '备份责任未界定。',
};

const fullBoundary: InteropBoundary = {
  connectionId: connection.id,
  connectionName: connection.name,
  connectionKind: 'catalog',
  access: 'read-only',
  readOnlyIntentVerified: false,
  accessNote: '只读意图来自本地连接定义；远端角色是否强制只读未验证。',
  catalogOwnership: collected(ownership),
  storageBoundary: collected(storage),
  engineAccess: collected(engines),
  tableTypes: collected(tableTypes),
  catalogSync: collected(sync),
  writeConflicts: collected(conflicts),
  costEgress: collected(costEgress),
  responsibilityMatrix: collected(matrix),
  note: '互操作演示数据独立于连接定义状态。',
  evidence,
};

async function renderView(props: Record<string, unknown>) {
  const { InteropBoundaryView } = await server.ssrLoadModule('/src/components/federation/InteropBoundary.tsx');
  return renderToStaticMarkup(createElement(InteropBoundaryView, {
    connection,
    boundary: fullBoundary,
    state: 'collected',
    reason: '',
    evidence,
    onRefresh: () => {},
    ...props,
  }));
}

test('互操作面板提供访问意图、同步三态、引擎矩阵与责任矩阵的可访问语义', async () => {
  const html = await renderView({});
  assert.match(html, /aria-label="订单域 · Glue \/ Iceberg 互操作与责任边界"/);
  assert.match(html, /只读意图 · 远端强制未验证/);
  assert.match(html, /只读只是本地意图，不等于远端已强制只读/);
  assert.match(html, /DEMO · 演示数据/);
  assert.match(html, /<caption>引擎读写矩阵：/);
  assert.match(html, /<caption>表类型责任：/);
  assert.match(html, /<caption>责任矩阵：/);
  assert.match(html, /scope="col"/);
  assert.match(html, /scope="row"/);
  assert.match(html, /远端 REST Catalog/);
  assert.match(html, /凭证下发（Vended Credentials）/);
  assert.match(html, /未说明写入约束/);
  assert.match(html, /全部责任项未界定|项责任中 1 项未界定/);
  assert.match(html, /未界定/);
  assert.match(html, /同步失败/);
  assert.match(html, /错误清单/);
  assert.match(html, /仅建议 · 未执行/);
  assert.match(html, /估算口径 · 非账单/);
  assert.match(html, /中风险/);
  assert.match(html, /跨区域/);
  assert.match(html, /需要数据 Owner 审批/);
});

test('互操作面板在未界定责任项上保留未界定而不是本地平台', async () => {
  const html = await renderView({});
  assert.match(html, /is-undefined/);
  assert.match(html, /未界定/);
  assert.doesNotMatch(html, /<span class="interop-owner">本地平台<\/span>/);
  assert.match(html, /外部存储 · 存储 Owner 负责/);
  assert.match(html, /跨账户.*需存储桶策略与密钥授权/);
});

test('FDW 连接解释不管理表格式生命周期，未采集区块给出原因', async () => {
  const fdwConnection = { ...connection, id: 'pg-orders-demo', name: '订单库 · postgres_fdw', kind: 'fdw' as const, access: 'read-only' as const };
  const fdwBoundary: InteropBoundary = {
    ...fullBoundary,
    connectionId: fdwConnection.id,
    connectionName: fdwConnection.name,
    connectionKind: 'fdw',
    catalogOwnership: missing<InteropCatalogOwnership>('FDW 连接不管理表格式生命周期：没有 Catalog 所有权。'),
    storageBoundary: missing<InteropStorageBoundary>('FDW 连接不管理表格式生命周期：数据文件仍在远端 PostgreSQL。'),
    tableTypes: missing<InteropTableTypeSummary>('FDW 连接不管理表格式生命周期：Foreign Table 没有表类型归属。'),
    writeConflicts: missing<InteropWriteConflictState>('FDW 连接不管理表格式生命周期：只读连接没有写入路径。'),
    responsibilityMatrix: missing<InteropResponsibilityMatrix>('FDW 连接不管理表格式生命周期：责任矩阵未界定。'),
    engineAccess: collected<InteropEngineAccessMatrix>({
      engines: [{ engineId: 'postgres-fdw', engineName: 'PostgreSQL postgres_fdw', accessPath: 'fdw', readable: true, writable: false, credentialMode: 'static-key-reference', writeConstraints: ['远端用户映射只授予 SELECT'], note: '' }],
      note: 'FDW 只有查询访问路径。',
    }),
    catalogSync: collected<InteropCatalogSync>({ ...sync, state: 'not-configured', mode: 'none', intervalSeconds: null, lastRefreshAt: null, lagSeconds: null, cursor: '', errors: [], stateReason: 'FDW 连接不管理表格式生命周期，未配置 Catalog 同步。', note: '与未采集、同步失败区分。' }),
  };
  const html = await renderView({ connection: fdwConnection, boundary: fdwBoundary });
  assert.match(html, /FDW 连接不管理表格式生命周期/);
  assert.match(html, /未采集/);
  assert.match(html, /不适用/);
  assert.match(html, /未配置同步/);
  assert.doesNotMatch(html, /Catalog 同步错误清单/);
  assert.doesNotMatch(html, /class="interop-state-pill danger"/);
  assert.match(html, /PostgreSQL postgres_fdw/);
  assert.match(html, /无自动同步/);
});

test('互操作载荷缺失时区分未接入并保留证据', async () => {
  const html = await renderView({ boundary: null, state: 'not-connected', reason: '当前联邦演示数据中不存在该连接' });
  assert.match(html, /未接入/);
  assert.match(html, /当前联邦演示数据中不存在该连接/);
  assert.match(html, /互操作与责任边界证据/);
  assert.doesNotMatch(html, /<caption>责任矩阵：/);
});
