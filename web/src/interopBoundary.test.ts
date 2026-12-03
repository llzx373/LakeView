import assert from 'node:assert/strict';
import test from 'node:test';
import type {
  EvidenceMeta,
  InteropBoundary,
  InteropBlock,
  InteropCatalogOwnership,
  InteropCatalogSync,
  InteropCostAndEgressRisk,
  InteropEngineAccess,
  InteropResponsibilityItem,
  InteropStorageBoundary,
  InteropTableTypeSummary,
  InteropWriteConflictState,
  InteropResponsibilityMatrix,
  InteropEngineAccessMatrix,
} from './types.ts';
import {
  countUndefinedResponsibility,
  describeAccessIntent,
  describeCatalogSyncState,
  describeCredentialMode,
  describeResponsibilityOwner,
  describeTableTypeCount,
  formatCallsPerDay,
  formatInteropDuration,
  formatSyncInterval,
  summarizeEgressRisk,
  summarizeEngineCapability,
  summarizeEngineMatrix,
  summarizeInteropAvailability,
} from './interopBoundary.ts';

/** 中文注释：这些测试把「未知 = 未界定 / 未采集」写成可执行约束，而不是只靠文案约定。 */

const evidence: EvidenceMeta = {
  origin: 'demo',
  observedAt: null,
  source: '内置互操作演示数据',
  window: '互操作纯函数测试',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

function nilBlock<T>(): InteropBlock<T> {
  return { collected: false, reason: '未采集（测试）', value: null, evidence };
}

const emptyBoundary: InteropBoundary = {
  connectionId: 'demo',
  connectionName: '演示连接',
  connectionKind: 'catalog',
  access: 'read-only',
  readOnlyIntentVerified: false,
  accessNote: '',
  catalogOwnership: nilBlock<InteropCatalogOwnership>(),
  storageBoundary: nilBlock<InteropStorageBoundary>(),
  engineAccess: nilBlock<InteropEngineAccessMatrix>(),
  tableTypes: nilBlock<InteropTableTypeSummary>(),
  catalogSync: nilBlock<InteropCatalogSync>(),
  writeConflicts: nilBlock<InteropWriteConflictState>(),
  costEgress: nilBlock<InteropCostAndEgressRisk>(),
  responsibilityMatrix: nilBlock<InteropResponsibilityMatrix>(),
  note: '',
  evidence,
};

/* ---------------------------------------------------------------------------
 * 责任归属
 * ------------------------------------------------------------------------- */

test('责任归属：未界定不会被默认成本地平台', () => {
  assert.deepEqual(describeResponsibilityOwner('local-platform'), {
    owner: 'local-platform',
    label: '本地平台',
    tone: 'info',
    undefined: false,
    hint: '由 LakeView 本地平台承担',
  });
  assert.equal(describeResponsibilityOwner('remote-catalog').label, '远端 Catalog');
  assert.equal(describeResponsibilityOwner('storage-provider').label, '存储提供方');
  assert.equal(describeResponsibilityOwner('data-owner').label, '数据 Owner');

  for (const missing of ['', '   ', null, undefined]) {
    const described = describeResponsibilityOwner(missing);
    assert.equal(described.owner, 'undefined');
    assert.equal(described.label, '未界定');
    assert.equal(described.undefined, true);
    assert.equal(described.tone, 'warning');
    assert.notEqual(described.owner, 'local-platform');
  }
  const unknown = describeResponsibilityOwner('platform');
  assert.equal(unknown.undefined, true);
  assert.match(unknown.hint, /未知责任归属「platform」/);
  assert.doesNotMatch(unknown.hint, /由 LakeView 本地平台承担/);
});

test('未界定项统计：空矩阵、全部未界定与部分未界定', () => {
  assert.deepEqual(countUndefinedResponsibility(undefined), { total: 0, defined: 0, undefined: 0, allUndefined: false, text: '责任矩阵未采集' });
  assert.deepEqual(countUndefinedResponsibility([]), { total: 0, defined: 0, undefined: 0, allUndefined: false, text: '责任矩阵未采集' });

  const allUndefined: InteropResponsibilityItem[] = [
    { area: 'catalog-metadata', owner: 'undefined', ownerNote: '未界定', detail: '未界定', undefined: true },
    { area: 'backup', owner: 'undefined', ownerNote: '未界定', detail: '未界定', undefined: true },
  ];
  const all = countUndefinedResponsibility(allUndefined);
  assert.equal(all.total, 2);
  assert.equal(all.undefined, 2);
  assert.equal(all.allUndefined, true);
  assert.match(all.text, /全部 2 项责任均未界定/);

  const partial = countUndefinedResponsibility([
    { area: 'catalog-metadata', owner: 'local-platform', ownerNote: '平台', detail: '本地目录', undefined: false },
    { area: 'backup', owner: 'undefined', ownerNote: '未界定', detail: '未界定', undefined: true },
    // 未知枚举即使 undefined=false 也必须计入未界定。
    { area: 'recovery', owner: 'local-platform-x' as never, ownerNote: '', detail: '', undefined: false },
  ]);
  assert.deepEqual([partial.total, partial.defined, partial.undefined], [3, 1, 2]);
  assert.equal(partial.allUndefined, false);
  assert.match(partial.text, /3 项责任中 2 项未界定/);
});

/* ---------------------------------------------------------------------------
 * 同步三态
 * ------------------------------------------------------------------------- */

test('Catalog 同步：未配置、失败与未采集三态严格区分', () => {
  const synchronized = describeCatalogSyncState('synchronized');
  const notConfigured = describeCatalogSyncState('not-configured');
  const failed = describeCatalogSyncState('failed');
  const notCollected = describeCatalogSyncState('not-collected');

  assert.equal(synchronized.label, '同步正常');
  assert.equal(notConfigured.label, '未配置同步');
  assert.equal(failed.label, '同步失败');
  assert.equal(notCollected.label, '未采集');

  const labels = new Set([synchronized.label, notConfigured.label, failed.label, notCollected.label]);
  assert.equal(labels.size, 4);

  assert.equal(notConfigured.configured, false);
  assert.equal(notConfigured.failed, false);
  assert.equal(notConfigured.collected, true);
  assert.match(notConfigured.hint, /已确认的未配置/);

  assert.equal(failed.configured, true);
  assert.equal(failed.failed, true);
  assert.equal(failed.tone, 'danger');

  assert.equal(notCollected.configured, false);
  assert.equal(notCollected.collected, false);

  for (const missing of ['', '   ', null, undefined, 'paused']) {
    const described = describeCatalogSyncState(missing);
    assert.equal(described.state, 'not-collected');
    assert.equal(described.label, '未采集');
    assert.equal(described.configured, false);
    assert.equal(described.failed, false);
  }
  assert.match(describeCatalogSyncState('paused').hint, /未知同步状态「paused」/);

  assert.equal(formatSyncInterval(300), '每 5 分钟');
  assert.equal(formatSyncInterval(3600), '每 1 小时');
  assert.equal(formatSyncInterval(null), '未配置');
  assert.equal(formatSyncInterval(0), '未配置');
  assert.equal(formatInteropDuration(7320), '2 小时 2 分');
  assert.equal(formatInteropDuration(null), '未采集');
  assert.equal(formatInteropDuration(-1), '未采集');
});

/* ---------------------------------------------------------------------------
 * 凭证下发
 * ------------------------------------------------------------------------- */

test('凭证下发方式：四种模式与未知枚举的文案', () => {
  assert.equal(describeCredentialMode('vended-credentials').label, '凭证下发（Vended Credentials）');
  assert.equal(describeCredentialMode('static-key-reference').label, '静态密钥引用');
  assert.equal(describeCredentialMode('none').label, '无凭证下发');
  assert.equal(describeCredentialMode('not-collected').label, '未采集');

  for (const missing of ['', null, undefined]) {
    const described = describeCredentialMode(missing);
    assert.equal(described.label, '未采集');
    assert.equal(described.mode, 'unknown');
    assert.match(described.hint, /不能假设没有凭证/);
  }
  const unknown = describeCredentialMode('password');
  assert.equal(unknown.label, '未采集');
  assert.match(unknown.hint, /未知凭证模式「password」/);
});

/* ---------------------------------------------------------------------------
 * 引擎能力
 * ------------------------------------------------------------------------- */

test('引擎能力摘要覆盖可读可写组合与缺失值', () => {
  assert.deepEqual(summarizeEngineCapability({ readable: true, writable: true }), {
    capability: 'read-write',
    label: '可读 · 可写',
    tone: 'positive',
    hint: '可读且可写',
  });
  assert.equal(summarizeEngineCapability({ readable: true, writable: false }).label, '只读');
  assert.equal(summarizeEngineCapability({ readable: false, writable: true }).capability, 'write-only');
  assert.equal(summarizeEngineCapability({ readable: false, writable: false }).capability, 'no-access');
  assert.equal(summarizeEngineCapability(null).capability, 'unknown');
  assert.equal(summarizeEngineCapability({} as never).capability, 'unknown');

  const engines: InteropEngineAccess[] = [
    { engineId: 'flink', engineName: 'Flink', accessPath: 'native', readable: true, writable: true, credentialMode: 'vended-credentials', writeConstraints: [], note: '' },
    { engineId: 'sr', engineName: 'StarRocks', accessPath: 'external-catalog', readable: true, writable: false, credentialMode: 'static-key-reference', writeConstraints: ['只读'], note: '' },
    { engineId: 'spark', engineName: 'Spark', accessPath: 'rest-catalog', readable: true, writable: false, credentialMode: 'vended-credentials', writeConstraints: [], note: '' },
    { engineId: 'dead', engineName: '演示空引擎', accessPath: 'native', readable: false, writable: false, credentialMode: 'not-collected', writeConstraints: [], note: '' },
  ];
  const summary = summarizeEngineMatrix(engines);
  assert.deepEqual([summary.total, summary.readable, summary.writable, summary.readOnly, summary.unavailable], [4, 3, 1, 3, 1]);
  assert.deepEqual(summary.missingConstraints, ['Spark', '演示空引擎']);
  assert.match(summary.text, /4 个引擎 · 1 个可写 · 3 个不可写/);
  assert.match(summary.text, /1 个无访问路径/);
  assert.match(summary.text, /2 个缺少写入约束说明/);

  const clean = summarizeEngineMatrix([engines[0], engines[1]]);
  assert.deepEqual(clean.missingConstraints, []);
  assert.match(clean.text, /不可写引擎都写明了约束/);
  assert.equal(summarizeEngineMatrix(null).text, '引擎读写矩阵未采集');
  assert.equal(summarizeEngineMatrix([]).text, '引擎读写矩阵未采集');
});

/* ---------------------------------------------------------------------------
 * Egress 风险
 * ------------------------------------------------------------------------- */

test('Egress 风险等级与审批文案', () => {
  const base = { crossCloud: false, crossRegion: false, publicInternet: false, requiresApproval: false, description: '无跨域读取', note: '' };
  assert.equal(summarizeEgressRisk({ ...base, level: 'none' }).label, '无跨域 Egress');
  assert.equal(summarizeEgressRisk({ ...base, level: 'low' }).label, '低风险');
  const medium = summarizeEgressRisk({ ...base, level: 'medium', crossRegion: true, requiresApproval: true, description: '跨区域读取' });
  assert.equal(medium.label, '中风险');
  assert.equal(medium.tone, 'warning');
  assert.equal(medium.channelsText, '跨区域');
  assert.equal(medium.approvalText, '需要数据 Owner 审批');
  assert.equal(medium.requiresApproval, true);
  const high = summarizeEgressRisk({ ...base, level: 'high', crossCloud: true, publicInternet: true, requiresApproval: true, description: '跨云与公网' });
  assert.equal(high.label, '高风险');
  assert.equal(high.channelsText, '跨云 · 公网');
  assert.equal(summarizeEgressRisk({ ...base, level: 'none' }).channelsText, '无跨云 / 跨区域 / 公网通道');
  assert.equal(summarizeEgressRisk({ ...base, level: 'low' }).approvalText, '不需要额外审批（仍受最小权限约束）');

  const unknown = summarizeEgressRisk({ ...base, level: 'critical' as never, description: '未知等级' });
  assert.equal(unknown.level, 'unknown');
  assert.equal(unknown.label, '未采集');
  assert.equal(unknown.approvalText, '审批要求未采集');
  const missing = summarizeEgressRisk(null);
  assert.equal(missing.label, '未采集');
  assert.equal(missing.channelsText, '跨域通道未采集');
  assert.equal(missing.description, '');
});

/* ---------------------------------------------------------------------------
 * 访问意图
 * ------------------------------------------------------------------------- */

test('只读意图不等于远端已强制只读', () => {
  const readOnly = describeAccessIntent('read-only', false);
  assert.equal(readOnly.label, '只读意图 · 远端强制未验证');
  assert.equal(readOnly.tone, 'warning');
  assert.equal(readOnly.verified, false);
  assert.match(readOnly.hint, /不等于远端已强制只读/);

  assert.equal(describeAccessIntent('read-only', undefined).verified, false);
  assert.equal(describeAccessIntent('read-only', true).label, '只读（远端正强制）');
  assert.equal(describeAccessIntent('read-write', false).label, '读写意图');
  assert.equal(describeAccessIntent('unverified').label, '访问模式未验证');
  assert.equal(describeAccessIntent('').label, '访问模式未采集');
  assert.equal(describeAccessIntent(null).mode, 'unknown');
  assert.equal(describeAccessIntent('read').label, '访问模式未采集');
});

/* ---------------------------------------------------------------------------
 * 区块采集情况与表格辅助
 * ------------------------------------------------------------------------- */

test('互操作区块采集情况：空载荷、部分未采集与全部已采集', () => {
  const missing = summarizeInteropAvailability(null);
  assert.equal(missing.total, 8);
  assert.equal(missing.collected, 0);
  assert.equal(missing.missing.length, 8);
  assert.equal(missing.text, '互操作载荷未采集');

  const partial = summarizeInteropAvailability(emptyBoundary);
  assert.equal(partial.collected, 0);
  assert.equal(partial.text, '0 / 8 个区块已采集');
  assert.deepEqual(partial.missing, [
    'Catalog 所有权',
    '存储边界',
    '引擎读写矩阵',
    '表类型责任',
    'Catalog 同步',
    '写冲突与提交失败',
    '成本与 Egress 风险',
    '责任矩阵',
  ]);

  const collected = summarizeInteropAvailability({
    ...emptyBoundary,
    engineAccess: { collected: true, value: { engines: [], note: '' }, evidence },
  });
  assert.equal(collected.collected, 1);
  assert.equal(collected.missing.includes('引擎读写矩阵'), false);

  // collected=true 但 value 为空仍然算未采集，不能被展示成成功。
  const hollow = summarizeInteropAvailability({
    ...emptyBoundary,
    catalogSync: { collected: true, value: null, evidence },
  });
  assert.equal(hollow.collected, 0);
  assert.equal(hollow.missing.includes('Catalog 同步'), true);
});

test('表类型数量与调用量文案保留“估算 / 非账单”口径', () => {
  assert.match(formatCallsPerDay(288), /288 次\/天（估算）/);
  assert.equal(formatCallsPerDay(null), '未估算');
  assert.equal(formatCallsPerDay(undefined), '未估算');
  assert.equal(formatCallsPerDay(-2), '未估算');
  assert.equal(describeTableTypeCount(['orders']), '本地资产：orders');
  assert.equal(describeTableTypeCount([]), '不含本地资产登记');
  assert.equal(describeTableTypeCount(null), '不含本地资产登记');
});
