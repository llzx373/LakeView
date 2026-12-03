import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { after, before, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createServer, type ViteDevServer } from 'vite';
import type {
  BackupPolicy,
  EvidenceMeta,
  FailoverState,
  ImmutabilityState,
  RecoveryDrill,
  RecoveryObjective,
  RecoveryOverview,
  RecoveryScopeEntry,
  RecoveryScopeItem,
  ReplicationTarget,
  StorageResponsibilityRow,
} from '../../types.ts';

let server: ViteDevServer;
before(async () => {
  server = await createServer({ root: fileURLToPath(new URL('../../..', import.meta.url)), appType: 'custom', logLevel: 'silent', server: { middlewareMode: true } });
});
after(async () => { await server.close(); });

const evidence: EvidenceMeta = {
  origin: 'demo',
  observedAt: null,
  source: '内置恢复演示数据',
  window: '恢复与容灾语义测试',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

const SCOPE_ITEMS: RecoveryScopeItem[] = [
  'data-files',
  'catalog-metadata',
  'permission-policy',
  'pipeline-config',
  'quality-rules',
  'lineage',
  'snapshot-manifest',
];

function entry(item: RecoveryScopeItem, state: RecoveryScopeEntry['state'], note = ''): RecoveryScopeEntry {
  return { item, label: item, state, note };
}

function fullScope(): RecoveryScopeEntry[] {
  return SCOPE_ITEMS.map((item) => entry(item, 'included', ''));
}

const managedPolicy: BackupPolicy = {
  id: 'backup-managed-lakehouse',
  name: '托管湖仓全量 + 增量备份',
  storageKind: 'managed',
  storageKindLabel: '托管存储',
  storageLocation: 's3://rustfs/lakeview/backup/（托管）',
  schedule: '每日 02:00 UTC 全量 + 每小时增量',
  intervalSeconds: 3600,
  retentionDays: 35,
  retentionNote: '保留 35 天；不可变锁定与保留期一致。',
  scope: fullScope(),
  includedCount: 7,
  excludedCount: 0,
  unknownCount: 0,
  lastSuccessAt: '2026-12-03T03:14:00Z',
  lastSuccessSizeBytes: 1_920_000_000_000,
  lastSuccessObjectCount: 1_284_000,
  lastSuccessNote: '',
  lastFailureAt: null,
  lastFailureReason: '',
  note: '七个覆盖类别全部纳入备份。',
  evidence,
};

const externalPolicy: BackupPolicy = {
  ...managedPolicy,
  id: 'backup-external-trade-lake',
  name: '交易域外部 S3 备份（责任未界定）',
  storageKind: 'external',
  storageKindLabel: '外部存储',
  storageLocation: 's3://trade-lake-prod-apse1/backup/（外部账户 2210）',
  schedule: '无平台侧自动备份计划：仅依赖远端账户版本控制（未验证）',
  intervalSeconds: null,
  retentionDays: null,
  retentionNote: '远端账户自述保留 7 天，但没有提供可核对的版本控制或对象锁证据。',
  scope: [
    entry('data-files', 'unknown', '远端存储桶的版本控制与复制策略未登记。'),
    entry('catalog-metadata', 'unknown', '远端 Glue Catalog 的备份责任未界定。'),
    entry('permission-policy', 'excluded', '远端账户权限策略不随湖仓备份。'),
    entry('pipeline-config', 'included', '本地仍保存该连接的读取定义。'),
    entry('quality-rules', 'excluded', '外部目录表的质量规则由远端维护。'),
    entry('lineage', 'excluded', '外部对象在本地只保存引用。'),
    entry('snapshot-manifest', 'unknown', '远端表的 manifest 清单未导出到本地备份。'),
  ],
  includedCount: 1,
  excludedCount: 3,
  unknownCount: 3,
  lastSuccessAt: null,
  lastSuccessSizeBytes: null,
  lastSuccessObjectCount: null,
  lastSuccessNote: '没有登记过成功备份：外部账户未提供备份任务记录。',
  lastFailureAt: '2026-12-02T11:20:00Z',
  lastFailureReason: '跨账户写入被桶策略拒绝（AccessDenied）：备份任务未在外部账户登记。',
  note: '外部存储的备份责任未界定：数据文件、Catalog 元数据与快照清单为 unknown。',
};

const laggingTarget: ReplicationTarget = {
  id: 'replication-external-trade-lake',
  name: '交易域外部 S3 跨区域复制',
  storageKind: 'external',
  storageKindLabel: '外部存储',
  scope: fullScope(),
  targetRegion: 'ap-southeast-1（远端灾备区域）',
  targetCloud: 'AWS S3 跨区域复制（远端账户 2210）',
  mode: 'async',
  modeLabel: '异步',
  status: 'lagging',
  statusLabel: '复制延迟增长',
  statusReason: '复制延迟在 2 小时内从 480 秒增长到 7320 秒。',
  lagSeconds: 7320,
  lagSamples: [
    { at: '2026-12-03T10:00:00Z', lagSeconds: 480 },
    { at: '2026-12-03T11:00:00Z', lagSeconds: 7320 },
  ],
  lastError: '跨账户临时凭证过期，复制任务返回 401；重试 3 次未成功。',
  lastErrorAt: '2026-12-03T09:00:00Z',
  lastSyncAt: '2026-12-03T09:00:00Z',
  note: '延迟持续增长按采样首尾对比判定。',
  evidence,
};

const objectives: RecoveryObjective[] = [
  {
    id: 'objective-managed-lakehouse',
    name: '托管湖仓核心表恢复目标',
    scope: '五张核心表 + Catalog + 权限策略',
    storageKind: 'managed',
    storageKindLabel: '托管存储',
    rpoTargetSeconds: 900,
    rpoActualSeconds: 240,
    rpoVerdict: 'met',
    rpoVerdictLabel: '达标',
    rtoTargetSeconds: 3600,
    rtoActualSeconds: 1560,
    rtoVerdict: 'met',
    rtoVerdictLabel: '达标',
    measurementSource: 'drill',
    measurementSourceLabel: '最近恢复演练',
    measurementRefId: 'drill-managed-full',
    measurementNote: '实测值来自最近一次成功的全量恢复演练。',
    note: 'RPO / RTO 均在目标内。',
    evidence,
  },
  {
    id: 'objective-customer-analytics',
    name: '客户画像分析域恢复目标',
    scope: 'customer_360 与外部对象存储引用',
    storageKind: 'external',
    storageKindLabel: '外部存储',
    rpoTargetSeconds: 3600,
    rpoActualSeconds: 540,
    rpoVerdict: 'met',
    rpoVerdictLabel: '达标',
    rtoTargetSeconds: 7200,
    rtoActualSeconds: null,
    rtoVerdict: 'not-measured',
    rtoVerdictLabel: '未测量',
    measurementSource: 'incident',
    measurementSourceLabel: '最近真实故障',
    measurementRefId: 'OPS-2026-1128',
    measurementNote: 'RTO 未测量：外部存储从未执行过恢复演练。',
    note: 'RPO 达标但 RTO 未测量。',
    evidence,
  },
];

const immutabilityEnabled: ImmutabilityState = {
  id: 'immutability-managed-lakehouse',
  policyId: 'backup-managed-lakehouse',
  policyName: '托管湖仓全量 + 增量备份',
  storageKind: 'managed',
  storageKindLabel: '托管存储',
  enabled: true,
  provider: 'RustFS 对象锁（WORM）',
  mode: 'COMPLIANCE',
  lockUntil: '2027-01-07T03:14:00Z',
  verification: '对象锁验证报告 OBJ-LOCK-2026-12-03：7 次删除与覆盖尝试全部被拒绝。',
  verified: true,
  riskLevel: 'none',
  riskLevelLabel: '无已知风险',
  riskNote: '',
  note: '不可变备份已启用并验证。',
  evidence,
};

const immutabilityDisabled: ImmutabilityState = {
  ...immutabilityEnabled,
  id: 'immutability-external-trade-lake',
  policyId: 'backup-external-trade-lake',
  policyName: '交易域外部 S3 备份（责任未界定）',
  storageKind: 'external',
  storageKindLabel: '外部存储',
  enabled: false,
  provider: '',
  mode: '',
  lockUntil: null,
  verification: '未提供：远端账户没有提供对象锁、版本控制或 WORM 证据。',
  verified: false,
  riskLevel: 'high',
  riskLevelLabel: '高风险',
  riskNote: '不可变备份未启用：备份可能被误删或覆盖，恢复点无法保证不可篡改。',
};

const failoverStates: FailoverState[] = [
  {
    id: 'failover-managed-primary',
    name: '托管湖仓主集群',
    storageKind: 'managed',
    storageKindLabel: '托管存储',
    status: 'standby-ready',
    statusLabel: '备集群就绪',
    statusReason: '温备集群已同步到 42 秒延迟，等待人工批准后才能切换。',
    primaryRegion: 'cn-north-1（本地主集群）',
    standbyRegion: 'cn-east-2（温备集群）',
    lastFailoverAt: null,
    lastFailbackAt: null,
    executedBy: '',
    result: 'not-run',
    resultLabel: '未执行',
    resultNote: '备集群就绪不等于已经切换。',
    note: 'Failover 只在人工审批后执行。',
    evidence,
  },
  {
    id: 'failover-external-trade-lake',
    name: '交易域外部存储灾备单元',
    storageKind: 'external',
    storageKindLabel: '外部存储',
    status: 'failed-back',
    statusLabel: '已切回（Failback）',
    statusReason: '2026-11-18 区域网络抖动触发 Failover，11-19 完成 Failback。',
    primaryRegion: 'us-east-1（交易域账户 2210）',
    standbyRegion: 'ap-southeast-1（交易域灾备）',
    lastFailoverAt: '2026-11-18T03:10:00Z',
    lastFailbackAt: '2026-11-19T08:40:00Z',
    executedBy: '秦溯（平台 SRE 值班）',
    result: 'succeeded',
    resultLabel: '成功',
    resultNote: 'Failover 与 Failback 都由远端目录团队确认完成。',
    note: '已切回原主区域。',
    evidence,
  },
];

function responsibilityRow(kind: StorageResponsibilityRow['storageKind'], area: StorageResponsibilityRow['area'], owner: StorageResponsibilityRow['owner'], note: string, detail: string): StorageResponsibilityRow {
  return {
    storageKind: kind,
    storageKindLabel: kind === 'managed' ? '托管存储' : '外部存储',
    area,
    areaLabel: area === 'backup' ? '备份' : area === 'fail-safe' ? 'Fail-safe' : '恢复',
    owner,
    ownerNote: note,
    undefined: owner === 'undefined',
    detail,
  };
}

const responsibilityRows: StorageResponsibilityRow[] = [
  responsibilityRow('managed', 'backup', 'local-platform', 'LakeView 本地数据平台', '托管存储的备份策略由平台备份链路执行。'),
  responsibilityRow('managed', 'fail-safe', 'local-platform', 'LakeView 本地数据平台', 'Fail-safe 快照保留属性由本地 Catalog 统一配置。'),
  responsibilityRow('managed', 'recovery', 'local-platform', 'LakeView 本地数据平台', '恢复流程与恢复演练由平台负责。'),
  responsibilityRow('external', 'backup', 'undefined', '未界定', '未界定：外部存储桶的备份与版本策略没有登记责任人，不能默认归给本地平台。'),
  responsibilityRow('external', 'fail-safe', 'remote-catalog', '远端 REST Catalog 团队', 'Fail-safe 快照保留属性由远端表属性管理。'),
  responsibilityRow('external', 'recovery', 'remote-catalog', '远端 REST Catalog 团队', '恢复流程由远端目录团队负责。'),
];

const overview: RecoveryOverview = {
  backup: { collected: true, value: { policies: [managedPolicy, externalPolicy], note: '托管存储七个类别全部纳入；外部存储存在未界定项。' }, evidence },
  replication: { collected: true, value: { targets: [laggingTarget], note: '复制状态区分五种状态。' }, evidence },
  objectives: { collected: true, value: { objectives, note: 'RPO / RTO 判定由目标与实测重新计算。' }, evidence },
  immutability: { collected: true, value: { states: [immutabilityEnabled, immutabilityDisabled], enabledCount: 1, disabledCount: 1, note: '外部存储未启用不可变备份。' }, evidence },
  failover: { collected: true, value: { states: failoverStates, note: '备集群就绪不等于已切换。' }, evidence },
  responsibility: {
    collected: true,
    value: {
      rows: responsibilityRows,
      definedCount: 5,
      undefinedCount: 1,
      managedSourceConnectionId: 'lakeview-iceberg-config',
      externalSourceConnectionId: 'glue-orders-demo',
      note: '责任归属沿用步骤 12 的互操作责任矩阵。',
      evidence,
    },
    evidence,
  },
  note: '演练不等于真实恢复，未测量不显示为达标。',
  evidence,
};

function verification(id: string, name: string, status: RecoveryDrill['verification'][number]['status'], detail: string): RecoveryDrill['verification'][number] {
  return { id, order: 1, name, status, statusLabel: status, detail, checkedBy: '秦溯' };
}

const succeededDrill: RecoveryDrill = {
  id: 'drill-managed-full',
  name: '托管湖仓全量恢复演练',
  scope: 'full',
  scopeLabel: '全量恢复演练',
  scopeNote: '五张核心表 + Catalog + 权限策略（隔离命名空间）。',
  plannedAt: '2026-12-01T02:00:00Z',
  startedAt: '2026-12-01T02:01:00Z',
  completedAt: '2026-12-01T02:27:00Z',
  durationSeconds: 1560,
  result: 'succeeded',
  resultLabel: '成功',
  recoveryCompleted: true,
  executedBy: '秦溯（平台 SRE 值班）',
  recoveredObjects: [{ kind: 'asset', name: 'fact_orders', sizeBytes: 428_600_000_000 }],
  recoveredObjectCount: 5,
  recoveredDataBytes: 1_920_000_000_000,
  verification: [verification('v1', 'Catalog metadata pointer 与表版本一致', 'passed', '一致'), verification('v2', '数据文件校验和一致', 'passed', '一致')],
  verificationPassed: 2,
  verificationFailed: 0,
  issues: [],
  measuredRpoSeconds: 240,
  measuredRtoSeconds: 1560,
  sideEffects: ['演练在隔离命名空间执行。'],
  productionImpact: false,
  sideEffectNote: '没有生产影响。',
  note: '26 分钟完成恢复。',
  evidence,
};

const partialDrill: RecoveryDrill = {
  ...succeededDrill,
  id: 'drill-managed-partial',
  name: '托管湖仓权限与质量规则恢复演练',
  scope: 'permission-policy',
  scopeLabel: '权限策略恢复演练',
  result: 'partial',
  resultLabel: '部分成功',
  recoveredObjectCount: 4,
  recoveredDataBytes: 1_600_000_000_000,
  verification: [
    verification('v1', '权限策略恢复后 GRANT 数量一致', 'failed', '未通过：3 条列级脱敏策略在恢复后未生效。'),
    verification('v2', '质量规则与阈值恢复后一致', 'passed', '一致'),
  ],
  verificationPassed: 1,
  verificationFailed: 1,
  issues: [{ id: 'i1', severity: 'high', severityLabel: '严重', description: '恢复后 3 条列级脱敏策略缺失。', owner: '林可', followUp: '补齐脱敏策略。' }],
  measuredRpoSeconds: 300,
  measuredRtoSeconds: 2100,
  productionImpact: true,
  sideEffectNote: '演练读取生产只读副本，分析查询变慢 35 分钟。',
  note: '恢复动作跑完，但脱敏策略验证未通过。',
};

const failedDrill: RecoveryDrill = {
  ...succeededDrill,
  id: 'drill-finance-failed',
  name: '财务清结算域恢复演练',
  scope: 'catalog-metadata',
  scopeLabel: 'Catalog 元数据恢复演练',
  durationSeconds: 7200,
  result: 'failed',
  resultLabel: '失败',
  recoveryCompleted: false,
  verification: [
    verification('v1', 'Catalog metadata pointer 与表版本一致', 'failed', '未通过：metadata pointer 恢复到旧版本。'),
    verification('v2', '数据文件校验和一致', 'failed', '未通过：校验和不匹配。'),
  ],
  verificationPassed: 0,
  verificationFailed: 2,
  issues: [{ id: 'i1', severity: 'high', severityLabel: '严重', description: '恢复顺序错误。', owner: '秦溯', followUp: '重排恢复步骤。' }],
  measuredRpoSeconds: 5400,
  measuredRtoSeconds: 7200,
  productionImpact: false,
  sideEffectNote: '预发环境执行，没有生产影响。',
  note: '恢复在 2 小时后失败。',
};

const notRunDrill: RecoveryDrill = {
  ...succeededDrill,
  id: 'drill-external-scope-not-run',
  name: '交易域外部存储恢复演练（未执行）',
  plannedAt: '2026-12-10T02:00:00Z',
  startedAt: null,
  completedAt: null,
  durationSeconds: null,
  result: 'not-run',
  resultLabel: '未执行',
  recoveryCompleted: false,
  executedBy: '',
  recoveredObjects: [],
  recoveredObjectCount: 0,
  recoveredDataBytes: null,
  verification: [
    verification('v1', 'Catalog metadata pointer 与表版本一致', 'not-run', '未执行：演练没有开始。'),
    verification('v2', '权限策略恢复后 GRANT 数量一致', 'not-run', '未执行：演练没有开始。'),
  ],
  verificationPassed: 0,
  verificationFailed: 0,
  issues: [],
  measuredRpoSeconds: null,
  measuredRtoSeconds: null,
  sideEffects: [],
  productionImpact: false,
  sideEffectNote: '未执行：没有产生任何副作用。',
  note: '未执行：外部存储的备份与恢复责任未界定。',
};

const drills: RecoveryDrill[] = [succeededDrill, partialDrill, failedDrill, notRunDrill];

async function loadModule<T>(path: string): Promise<T> {
  return await server.ssrLoadModule(path) as T;
}

test('备份策略卡展示覆盖矩阵、频率、保留、最近成功与失败', async () => {
  const { BackupPolicyPanel } = await loadModule<typeof import('./RecoveryPanels.tsx')>('/src/components/recovery/RecoveryPanels.tsx');
  const html = renderToStaticMarkup(createElement(BackupPolicyPanel, { block: overview.backup }));
  assert.match(html, /备份策略与覆盖矩阵/);
  assert.match(html, /<caption>托管湖仓全量 \+ 增量备份 · 覆盖矩阵（included \/ excluded \/ unknown）<\/caption>/);
  assert.match(html, /每日 02:00 UTC 全量 \+ 每小时增量/);
  assert.match(html, /35 天/);
  assert.match(html, /1\.75 TiB/);
  assert.match(html, /1,284,000 个对象/);
  assert.match(html, /AccessDenied/);
  assert.match(html, /已纳入/);
  assert.match(html, /已排除/);
  assert.match(html, /未界定/);
  assert.match(html, /未界定不等于有意排除/);
  assert.match(html, /覆盖 7 项：已纳入 1 · 已排除 3 · 未界定 3/);
});

test('复制卡展示目标区域、模式、延迟趋势图与等价数据表', async () => {
  const { ReplicationPanel } = await loadModule<typeof import('./RecoveryPanels.tsx')>('/src/components/recovery/RecoveryPanels.tsx');
  const html = renderToStaticMarkup(createElement(ReplicationPanel, { block: overview.replication }));
  assert.match(html, /复制目标与延迟/);
  assert.match(html, /复制延迟增长/);
  assert.match(html, /ap-southeast-1/);
  assert.match(html, /AWS S3 跨区域复制/);
  assert.match(html, /异步/);
  assert.match(html, /role="img"/);
  assert.match(html, /aria-label="复制延迟趋势：持续增长/);
  assert.match(html, /等价数据表/);
  assert.match(html, /<caption>复制延迟采样（按时间升序）<\/caption>/);
  assert.match(html, /跨账户临时凭证过期/);
  assert.match(html, /延迟持续增长：即使当前仍在同步，RPO 也可能已经违约/);
});

test('RPO / RTO 卡并列目标与实测，未测量明确显示未测量', async () => {
  const { RecoveryObjectivesPanel } = await loadModule<typeof import('./RecoveryPanels.tsx')>('/src/components/recovery/RecoveryPanels.tsx');
  const html = renderToStaticMarkup(createElement(RecoveryObjectivesPanel, { block: overview.objectives }));
  assert.match(html, /<caption>恢复目标：目标、实测、判定与实测值来源<\/caption>/);
  assert.match(html, /目标 15 分钟 · 实测 4 分钟 · 达标/);
  assert.match(html, /目标 1 小时 · 实测 26 分钟 · 达标/);
  assert.match(html, /目标 2 小时 · 实测 未测量 · 未测量/);
  assert.match(html, /RTO 未测量：外部存储从未执行过恢复演练/);
  assert.match(html, /未测量不等于达标/);
  assert.match(html, /最近真实故障/);
  assert.doesNotMatch(html, /目标 2 小时 · 实测 2 小时 · 达标/);
});

test('不可变备份卡区分已启用并验证与未启用风险', async () => {
  const { ImmutabilityPanel } = await loadModule<typeof import('./RecoveryPanels.tsx')>('/src/components/recovery/RecoveryPanels.tsx');
  const html = renderToStaticMarkup(createElement(ImmutabilityPanel, { block: overview.immutability }));
  assert.match(html, /不可变备份与存储保护/);
  assert.match(html, /已启用并验证/);
  assert.match(html, /RustFS 对象锁（WORM）/);
  assert.match(html, /锁定至 2027-01-07 03:14 UTC/);
  assert.match(html, /未启用/);
  assert.match(html, /误删或覆盖/);
  assert.match(html, /2 条策略：已启用 1（其中未验证 0）· 未启用 1 · 风险 1/);
});

test('Failover 卡展示就绪与切回状态、时间与执行人', async () => {
  const { FailoverPanel } = await loadModule<typeof import('./RecoveryPanels.tsx')>('/src/components/recovery/RecoveryPanels.tsx');
  const html = renderToStaticMarkup(createElement(FailoverPanel, { block: overview.failover }));
  assert.match(html, /备集群就绪/);
  assert.match(html, /备集群就绪但尚未切换/);
  assert.match(html, /已切回（Failback）/);
  assert.match(html, /2026-11-18 03:10 UTC/);
  assert.match(html, /2026-11-19 08:40 UTC/);
  assert.match(html, /秦溯（平台 SRE 值班）/);
  assert.match(html, /cn-north-1/);
  assert.match(html, /us-east-1/);
});

test('存储责任边界表显式标注未界定，不默认归平台', async () => {
  const { StorageResponsibilityPanel } = await loadModule<typeof import('./RecoveryPanels.tsx')>('/src/components/recovery/RecoveryPanels.tsx');
  const html = renderToStaticMarkup(createElement(StorageResponsibilityPanel, { block: overview.responsibility }));
  assert.match(html, /<caption>托管 \/ 外部存储在备份、Fail-safe 与恢复上的责任方<\/caption>/);
  assert.match(html, /6 项责任中 1 项未界定/);
  assert.match(html, /外部存储 \/ 备份/);
  assert.match(html, /不能默认归给本地平台/);
  assert.match(html, /远端 Catalog/);
  assert.match(html, /来源连接：托管 lakeview-iceberg-config · 外部 glue-orders-demo/);
});

test('恢复演练表保留结果、验证项、问题清单与实测 RPO / RTO', async () => {
  const { RecoveryDrillsPanel } = await loadModule<typeof import('./RecoveryDrills.tsx')>('/src/components/recovery/RecoveryDrills.tsx');
  const html = renderToStaticMarkup(createElement(RecoveryDrillsPanel, {
    items: drills,
    state: 'collected',
    reason: '',
    evidence,
    onRequest: () => {},
  }));
  assert.match(html, /<caption>恢复演练：范围 \/ 时间 \/ 耗时 \/ 结果 \/ 恢复规模 \/ 验证项 \/ 问题 \/ 实测 RPO 与 RTO \/ 副作用<\/caption>/);
  assert.match(html, /部分成功/);
  assert.match(html, /恢复动作跑完，但脱敏策略验证未通过/);
  assert.match(html, /验证 2 项：通过 1 · 未通过 1/);
  assert.match(html, /问题与后续行动/);
  assert.match(html, /恢复后 3 条列级脱敏策略缺失/);
  assert.match(html, /实测 RPO 5 分钟 · RTO 35 分钟/);
  assert.match(html, /实测 RPO 4 分钟 · RTO 26 分钟/);
  assert.match(html, /未执行，没有实测 RPO \/ RTO/);
  assert.match(html, /有生产影响：演练读取生产只读副本/);
  assert.match(html, /演练不等于真实恢复/);
  assert.match(html, /本页不提供执行入口/);
});

test('演练申请对话框展示范围、影响与仅登记未执行', async () => {
  const { RecoveryDrillDialog } = await loadModule<typeof import('./RecoveryDrillDialog.tsx')>('/src/components/recovery/RecoveryDrillDialog.tsx');
  const html = renderToStaticMarkup(createElement(RecoveryDrillDialog, {
    onSubmit: async () => { throw new Error('not used'); },
    onClose: () => {},
  }));
  assert.match(html, /<dialog[^>]*aria-modal="true"/);
  assert.match(html, /仅登记申请，未执行/);
  assert.match(html, /不会执行恢复、Failover、Failback 或数据回滚/);
  assert.match(html, /<select[^>]*aria-label="选择恢复演练范围"/);
  assert.match(html, /<textarea[^>]*aria-label="恢复演练申请原因"/);
  assert.match(html, /影响范围（提交前预览）/);
  assert.match(html, /外部 S3 只读引用：备份责任未界定/);
  assert.match(html, /只登记 · 未执行/);
  assert.match(html, /最多 200 字/);
  assert.doesNotMatch(html, /立即执行|开始恢复|开始演练|执行 Failover/);
});

test('恢复页签容器在无浏览器环境下渲染边界声明且不崩溃', async () => {
  const { RecoveryCenter } = await loadModule<typeof import('./RecoveryCenter.tsx')>('/src/components/recovery/RecoveryCenter.tsx');
  const html = renderToStaticMarkup(createElement(RecoveryCenter));
  assert.match(html, /备份、复制、容灾与恢复演练/);
  assert.match(html, /origin=demo/);
  assert.match(html, /演练不等于真实恢复/);
  assert.match(html, /责任未界定不默认归平台/);
  assert.match(html, /唯一写操作是演练申请登记/);
  assert.match(html, /data-state-panel/);
  assert.doesNotMatch(html, /<table/);
});

test('运维观测页签保留既有四个页签并接入恢复与容灾', () => {
  const pages = readFileSync(fileURLToPath(new URL('../Pages.tsx', import.meta.url)), 'utf8');
  assert.match(pages, /SLO GUARDIAN/);
  assert.match(pages, /id="realtime"/);
  assert.match(pages, /id="queries"/);
  assert.match(pages, /id="history"/);
  assert.match(pages, /id="incidents"/);
  assert.match(pages, /id="recovery"/);
  assert.match(pages, /<RecoveryCenter \/>/);
  assert.match(pages, /recoveryObservabilityTabs\(\)/);
  const tabs = readFileSync(fileURLToPath(new URL('../../observabilityTabs.ts', import.meta.url)), 'utf8');
  assert.match(tabs, /\{ id: 'realtime', label: '实时观测' \}/);
  assert.match(tabs, /\{ id: 'incidents', label: '事故与 SLO' \}/);
  assert.match(tabs, /RECOVERY_OBSERVABILITY_TAB/);
  assert.match(tabs, /RECOVERY_TAB_LABEL/);
  assert.match(tabs, /export function recoveryObservabilityTabs/);
});
