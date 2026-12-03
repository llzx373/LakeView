import assert from 'node:assert/strict';
import test from 'node:test';
import type { CompatibilityAssessment, SchemaChange, SchemaColumn } from './types.ts';
import {
  assessCompatibility,
  assessSchemaChange,
  classifyChangeRisk,
  countSchemaColumns,
  describeChangeType,
  describeChangeRequestStatus,
  describeColumnComment,
  describeColumnDefault,
  describeColumnNullability,
  describeColumnStatistics,
  describeColumnType,
  describeCompatibilityVerdict,
  describeConstraintEnforcement,
  describeConstraintKind,
  describeContractEnforceMode,
  describeContractStatus,
  describeDownstreamConfirmations,
  describePartitionField,
  describePartitionTransform,
  describeSchemaChangeValues,
  describeSortOrder,
  describeViolationLinks,
  flattenSchemaColumns,
  groupSchemaChanges,
  isSchemaColumnVisible,
  summarizeCompatibility,
  summarizeDeprecationWindow,
  summarizeVersionDiff,
  compatibilityVerdict,
} from './schemaDiff.ts';

function column(name: string, type: string, children: SchemaColumn[] = []): SchemaColumn {
  return {
    name,
    type,
    nullable: true,
    hasDefault: false,
    partitionKey: false,
    hasStatistics: false,
    children,
  };
}

function change(overrides: Partial<SchemaChange> & { type: SchemaChange['type'] }): SchemaChange {
  return {
    column: 'c',
    before: '',
    after: '',
    nullable: false,
    beforeNullable: false,
    hasDefault: false,
    renameAlias: false,
    destructive: false,
    ...overrides,
  };
}

const assessment = (overrides: Partial<CompatibilityAssessment> = {}): CompatibilityAssessment => ({
  verdict: 'full',
  backwardCompatible: true,
  forwardCompatible: true,
  requiresContractApproval: false,
  reasons: [],
  changes: [],
  evidence: { origin: 'demo', observedAt: null, source: '内置演示目录', window: '测试', isEstimate: true },
  ...overrides,
});

test('字段层级拍平保留深度、祖先路径与稳定 key', () => {
  const payload = column('payload', 'STRUCT<…>', [
    column('channel', 'STRING'),
    column('items', 'ARRAY<STRUCT<…>>', [column('element', 'STRUCT<…>', [column('item_id', 'STRING')])]),
  ]);
  const rows = flattenSchemaColumns([column('order_id', 'LONG'), payload]);
  assert.deepEqual(rows.map((row) => row.path), [
    'order_id',
    'payload',
    'payload.channel',
    'payload.items',
    'payload.items.element',
    'payload.items.element.item_id',
  ]);
  assert.deepEqual(rows.map((row) => row.depth), [0, 0, 1, 1, 2, 3]);
  assert.deepEqual(rows[4].ancestors, ['payload', 'payload.items']);
  assert.equal(rows[4].parentPath, 'payload.items');
  assert.equal(rows[4].hasChildren, true);
  assert.equal(rows[3].hasChildren, true);
  assert.equal(rows[2].hasChildren, false);
});

test('字段层级拍平对空值、空数组与未命名列保持保守', () => {
  assert.deepEqual(flattenSchemaColumns(null), []);
  assert.deepEqual(flattenSchemaColumns(undefined), []);
  assert.deepEqual(flattenSchemaColumns([]), []);
  const rows = flattenSchemaColumns([{ ...column('', 'STRING'), name: '' }]);
  assert.equal(rows.length, 1);
  assert.equal(rows[0].path, '未命名列');
  const missingChildren = flattenSchemaColumns([{ ...column('x', 'LONG'), children: undefined as unknown as SchemaColumn[] }]);
  assert.equal(missingChildren.length, 1);
  assert.equal(missingChildren[0].hasChildren, false);
});

test('展开状态按祖先路径判定，折叠父级时子行不可见', () => {
  const rows = flattenSchemaColumns([column('payload', 'STRUCT<…>', [column('items', 'ARRAY<…>', [column('item_id', 'STRING')])])]);
  const none = new Set<string>();
  assert.deepEqual(rows.map((row) => isSchemaColumnVisible(row, none)), [true, false, false]);
  const firstLevel = new Set(['payload']);
  assert.deepEqual(rows.map((row) => isSchemaColumnVisible(row, firstLevel)), [true, true, false]);
  const all = new Set(['payload', 'payload.items']);
  assert.deepEqual(rows.map((row) => isSchemaColumnVisible(row, all)), [true, true, true]);
});

test('统计字段树节点总数包含嵌套子字段', () => {
  assert.equal(countSchemaColumns(null), 0);
  assert.equal(countSchemaColumns([]), 0);
  assert.equal(countSchemaColumns([column('a', 'LONG'), column('b', 'STRUCT<…>', [column('c', 'STRING', [column('d', 'INT')])])]), 4);
});

test('类型标签识别嵌套、时间、数值、文本与未知类型', () => {
  assert.equal(describeColumnType('STRUCT<…>').tone, 'nested');
  assert.equal(describeColumnType('MAP<STRING, STRING>').tone, 'nested');
  assert.equal(describeColumnType('ARRAY<STRUCT<…>>').tone, 'nested');
  assert.equal(describeColumnType('TIMESTAMPTZ').tone, 'temporal');
  assert.equal(describeColumnType('DECIMAL(18,2)').tone, 'numeric');
  assert.equal(describeColumnType('BIGINT').tone, 'numeric');
  assert.equal(describeColumnType('VARCHAR(32)').tone, 'text');
  assert.equal(describeColumnType('GEOGRAPHY').tone, 'unknown');
  assert.equal(describeColumnType('GEOGRAPHY').missing, false);
  assert.equal(describeColumnType('').label, '类型未采集');
  assert.equal(describeColumnType(null).missing, true);
});

test('默认值、统计信息、可空性与注释区分未采集和确认没有', () => {
  assert.equal(describeColumnDefault({ hasDefault: false, defaultValue: '' }, true), '无默认值');
  assert.equal(describeColumnDefault({ hasDefault: true, defaultValue: "'created'" }, true), "'created'");
  assert.equal(describeColumnDefault({ hasDefault: true, defaultValue: '' }, true), '默认值未采集');
  assert.equal(describeColumnDefault({ hasDefault: false, defaultValue: '' }, false), '未采集');
  assert.equal(describeColumnDefault(null, true), '无默认值');
  assert.equal(describeColumnStatistics({ hasStatistics: true, statisticsNote: 'null 比例 0' }, true), '有 · null 比例 0');
  assert.equal(describeColumnStatistics({ hasStatistics: false }, true), '无');
  assert.equal(describeColumnStatistics({ hasStatistics: true }, false), '未采集');
  assert.equal(describeColumnNullability({ nullable: true }), '可空');
  assert.equal(describeColumnNullability({ nullable: false }), '非空');
  assert.equal(describeColumnNullability(null), '未采集');
  assert.equal(describeColumnComment({ comment: '订单主键' }), '订单主键');
  assert.equal(describeColumnComment({ comment: '  ' }), '未采集');
  assert.equal(describeColumnComment(null), '未采集');
});

test('约束类型与执行状态显式区分已声明与已强制', () => {
  assert.equal(describeConstraintKind('primary-key').label, '主键');
  assert.equal(describeConstraintKind('foreign-key').label, '外键');
  assert.equal(describeConstraintKind('unique').label, '唯一');
  assert.equal(describeConstraintKind('check').label, '检查');
  assert.equal(describeConstraintKind('').key, 'not-collected');
  assert.equal(describeConstraintKind('index').key, 'unknown');
  assert.match(describeConstraintKind('index').detail, /不在受支持枚举内/);

  const enforced = describeConstraintEnforcement({ enforced: true, enforcementNote: '引擎拒绝违反写入' });
  assert.equal(enforced.label, '已强制执行');
  assert.equal(enforced.enforced, true);
  assert.equal(enforced.tone, 'positive');
  const declaredOnly = describeConstraintEnforcement({ enforced: false, enforcementNote: '只登记声明' });
  assert.equal(declaredOnly.label, '已声明 · 未强制');
  assert.equal(declaredOnly.enforced, false);
  assert.equal(declaredOnly.tone, 'warning');
  const unknown = describeConstraintEnforcement(null);
  assert.equal(unknown.label, '执行状态未采集');
  assert.equal(unknown.tone, 'neutral');
});

test('分区转换、布局角色与排序键对缺失参数与未知枚举保持诚实', () => {
  assert.equal(describePartitionTransform('identity'), 'identity');
  assert.equal(describePartitionTransform('bucket', 16), 'bucket[16]');
  assert.equal(describePartitionTransform('truncate', 4), 'truncate[4]');
  assert.equal(describePartitionTransform('bucket'), 'bucket[参数未采集]');
  assert.equal(describePartitionTransform(''), '转换未采集');
  assert.equal(describePartitionTransform('week'), '未知转换（week）');

  const partitioned = describePartitionField({ sourceColumn: 'event_time', transform: 'day', kind: 'partition' });
  assert.deepEqual(partitioned, { sourceColumn: 'event_time', transform: 'day', role: '分区', missingParameter: false });
  const clustered = describePartitionField({ sourceColumn: 'user_id', transform: 'bucket', transformParameter: 8, kind: 'cluster' });
  assert.equal(clustered.role, '聚簇');
  const broken = describePartitionField({ sourceColumn: '', transform: 'bucket', kind: 'unknown' });
  assert.equal(broken.sourceColumn, '未采集');
  assert.equal(broken.transform, 'bucket[参数未采集]');
  assert.equal(broken.role, '未知布局（unknown）');
  assert.equal(broken.missingParameter, true);
  assert.equal(describePartitionField(null).role, '未采集');

  assert.equal(describeSortOrder({ column: 'event_time', direction: 'desc', nullOrder: 'nulls-last' }), 'event_time · 降序 · NULL 在后');
  assert.equal(describeSortOrder({ column: 'a', direction: 'asc', nullOrder: 'nulls-first' }), 'a · 升序 · NULL 在前');
  assert.match(describeSortOrder({ column: 'a', direction: 'sideways', nullOrder: 'unknown' }), /未知方向（sideways） · 未知 NULL 顺序（unknown）/);
  assert.equal(describeSortOrder(null), '未采集 · 未采集 · 未采集');
});

test('变更类型标签覆盖全部枚举并对未知值保留原文', () => {
  assert.equal(describeChangeType('add-column').label, '新增字段');
  assert.equal(describeChangeType('drop-column').label, '删除字段');
  assert.equal(describeChangeType('rename-column').label, '字段改名');
  assert.equal(describeChangeType('widen-type').label, '类型放宽');
  assert.equal(describeChangeType('narrow-type').label, '类型收窄');
  assert.equal(describeChangeType('change-nullability').label, '可空性变化');
  assert.equal(describeChangeType('change-default').label, '默认值变化');
  assert.equal(describeChangeType('').key, 'not-collected');
  assert.equal(describeChangeType('reorder-columns').label, '未知变更（reorder-columns）');
});

test('单条变更风险与 Go 判定规则一致', () => {
  const cases: Array<[SchemaChange, boolean, boolean, boolean]> = [
    [change({ type: 'add-column', nullable: true }), false, true, true],
    [change({ type: 'add-column', nullable: false, hasDefault: true }), false, true, true],
    [change({ type: 'add-column', nullable: false }), true, false, true],
    [change({ type: 'drop-column' }), true, true, false],
    [change({ type: 'rename-column', renameAlias: true }), false, true, true],
    [change({ type: 'rename-column' }), true, false, false],
    [change({ type: 'widen-type' }), false, true, false],
    [change({ type: 'narrow-type' }), true, false, true],
    [change({ type: 'change-nullability', nullable: true, beforeNullable: false }), false, true, false],
    [change({ type: 'change-nullability', nullable: false, beforeNullable: true }), true, false, true],
    [change({ type: 'change-default' }), false, true, true],
    [change({ type: 'reorder-columns' }), true, false, false],
  ];
  for (const [input, destructive, backward, forward] of cases) {
    const decision = assessSchemaChange(input);
    assert.equal(decision.destructive, destructive, `${input.type} destructive`);
    assert.equal(decision.backward, backward, `${input.type} backward`);
    assert.equal(decision.forward, forward, `${input.type} forward`);
    assert.equal(decision.requiresApproval, destructive || input.type === 'change-default' || (input.type === 'change-nullability' && input.nullable), `${input.type} approval`);
  }
  const fallback = assessSchemaChange(undefined);
  assert.equal(fallback.destructive, true);
  assert.equal(assessSchemaChange(null).backward, false);
});

test('风险标签优先采用服务端的 destructive 标记', () => {
  const compatible = classifyChangeRisk(change({ type: 'add-column', nullable: true }));
  assert.equal(compatible.risk, 'compatible');
  assert.equal(compatible.label, '兼容变更');
  const approval = classifyChangeRisk(change({ type: 'widen-type' }));
  assert.equal(approval.risk, 'compatible');
  const forced = classifyChangeRisk(change({ type: 'add-column', nullable: true, destructive: true }));
  assert.equal(forced.risk, 'breaking');
  assert.equal(forced.destructive, true);
  assert.equal(forced.requiresApproval, true);
  assert.equal(classifyChangeRisk(null).risk, 'unknown');
  assert.equal(classifyChangeRisk(undefined).label, '风险未判定');
});

test('差异按风险分组且破坏性优先', () => {
  const grouped = groupSchemaChanges([
    change({ type: 'add-column', nullable: true, column: 'a' }),
    change({ type: 'drop-column', column: 'b' }),
    change({ type: 'change-default', column: 'c' }),
    change({ type: 'reorder-columns', column: 'd' }),
  ]);
  assert.equal(grouped.total, 4);
  assert.deepEqual(grouped.breaking.map((item) => item.column), ['b', 'd']);
  assert.deepEqual(grouped.approval.map((item) => item.column), ['c']);
  assert.deepEqual(grouped.compatible.map((item) => item.column), ['a']);
  assert.deepEqual(groupSchemaChanges(null), { breaking: [], approval: [], compatible: [], total: 0 });
});

test('前后值文案不会留下空白单元格', () => {
  assert.deepEqual(describeSchemaChangeValues(change({ type: 'add-column', after: 'LONG NULL' })), { before: '不存在', after: 'LONG NULL', note: '' });
  assert.deepEqual(describeSchemaChangeValues(change({ type: 'drop-column', before: 'STRING NULL' })), { before: 'STRING NULL', after: '已删除', note: '' });
  const rename = describeSchemaChangeValues(change({ type: 'rename-column', before: 'tier', after: 'membership_tier', renameAlias: false }));
  assert.equal(rename.before, 'tier');
  assert.equal(rename.after, 'membership_tier');
  assert.match(rename.note, /未登记别名/);
  assert.deepEqual(describeSchemaChangeValues(change({ type: 'widen-type', before: 'INT', after: 'LONG' })), { before: 'INT', after: 'LONG', note: '' });
  assert.deepEqual(describeSchemaChangeValues(null), { before: '未采集', after: '未采集', note: '' });
});

test('兜底兼容性判定与 Go 规则保持一致', () => {
  assert.equal(compatibilityVerdict(false, true, true), 'full');
  assert.equal(compatibilityVerdict(false, true, false), 'backward');
  assert.equal(compatibilityVerdict(false, false, true), 'forward');
  assert.equal(compatibilityVerdict(false, false, false), 'breaking');
  assert.equal(compatibilityVerdict(true, true, true), 'breaking');

  assert.equal(assessCompatibility([change({ type: 'add-column', nullable: true })]).verdict, 'full');
  assert.equal(assessCompatibility([change({ type: 'add-column', nullable: false })]).verdict, 'breaking');
  assert.equal(assessCompatibility([change({ type: 'widen-type' })]).verdict, 'backward');
  assert.equal(assessCompatibility([change({ type: 'rename-column' })]).verdict, 'breaking');
  const empty = assessCompatibility([]);
  assert.equal(empty.verdict, 'full');
  assert.equal(empty.backward, true);
  assert.equal(empty.forward, true);
  assert.equal(assessCompatibility(null).verdict, 'full');
});

test('兼容性摘要优先服务端判定，只在缺失时兜底', () => {
  const server = summarizeCompatibility(assessment({
    verdict: 'breaking',
    backwardCompatible: false,
    forwardCompatible: false,
    requiresContractApproval: true,
    reasons: ['删除列 email_hash：旧读取器无法读取', '  '],
    changes: [change({ type: 'drop-column' })],
  }));
  assert.equal(server.source, 'server');
  assert.equal(server.known, true);
  assert.equal(server.verdict, 'breaking');
  assert.equal(server.label, '不兼容');
  assert.equal(server.tone, 'danger');
  assert.equal(server.backward, false);
  assert.equal(server.forward, false);
  assert.equal(server.requiresApproval, true);
  assert.deepEqual(server.reasons, ['删除列 email_hash：旧读取器无法读取']);
  assert.equal(server.changes.length, 1);

  const fallback = summarizeCompatibility(null, [change({ type: 'widen-type' })]);
  assert.equal(fallback.source, 'local');
  assert.equal(fallback.verdict, 'backward');
  assert.equal(fallback.backward, true);
  assert.equal(fallback.forward, false);
  assert.deepEqual(fallback.reasons, []);

  const unknownVerdict = summarizeCompatibility(assessment({ verdict: 'not-a-verdict' }), [change({ type: 'add-column', nullable: true })]);
  assert.equal(unknownVerdict.source, 'local');
  assert.equal(unknownVerdict.verdict, 'full');

  const none = summarizeCompatibility(null, null);
  assert.equal(none.source, 'none');
  assert.equal(none.known, false);
  assert.equal(none.label, '兼容性未判定');
  assert.equal(none.backward, null);
  assert.equal(none.forward, null);
  assert.equal(none.tone, 'neutral');
});

test('兼容性结论标签覆盖四类方向与未知值', () => {
  assert.equal(describeCompatibilityVerdict('full').label, '完全兼容');
  assert.equal(describeCompatibilityVerdict('backward').label, '向后兼容');
  assert.equal(describeCompatibilityVerdict('forward').label, '向前兼容');
  assert.equal(describeCompatibilityVerdict('breaking').label, '不兼容');
  assert.equal(describeCompatibilityVerdict('').key, 'unknown');
  assert.equal(describeCompatibilityVerdict('sideways').key, 'unknown');
  assert.match(describeCompatibilityVerdict('full').detail, /新 Schema 可读旧数据/);
  assert.match(describeCompatibilityVerdict('forward').detail, /旧 Schema 可读新数据/);
});

test('契约执行模式、违反关联与审批进度覆盖空值与未知枚举', () => {
  assert.equal(describeContractEnforceMode('warn').label, '仅告警');
  assert.equal(describeContractEnforceMode('reject').label, '拒绝写入');
  assert.equal(describeContractEnforceMode('quarantine').label, '隔离待审');
  assert.equal(describeContractEnforceMode('').key, 'not-collected');
  assert.match(describeContractEnforceMode('block').label, /未知模式（block）/);

  const both = describeViolationLinks({ qualityIncidentId: 'qi-1', pipelineFailureId: 'pl-1' });
  assert.equal(both.hasQualityIncident, true);
  assert.equal(both.hasPipelineFailure, true);
  assert.equal(both.text, '质量事故 qi-1 · 链路失败 pl-1');
  const none = describeViolationLinks({ qualityIncidentId: ' ', pipelineFailureId: '' });
  assert.equal(none.text, '未关联质量事故或链路失败');
  assert.equal(describeViolationLinks(null).text, '未关联质量事故或链路失败');

  assert.deepEqual(describeDownstreamConfirmations({ downstreamConfirmations: 2, downstreamTotal: 5 }), {
    text: '2 / 5 个下游已确认',
    complete: false,
    unknown: false,
    ratio: 2 / 5,
  });
  assert.equal(describeDownstreamConfirmations({ downstreamConfirmations: 5, downstreamTotal: 5 }).complete, true);
  assert.equal(describeDownstreamConfirmations({ downstreamConfirmations: 9, downstreamTotal: 5 }).text, '5 / 5 个下游已确认');
  assert.equal(describeDownstreamConfirmations({ downstreamConfirmations: -1, downstreamTotal: 5 }).text, '0 / 5 个下游已确认');
  assert.equal(describeDownstreamConfirmations({ downstreamConfirmations: 0, downstreamTotal: 0 }).text, '下游清单未登记');
  assert.equal(describeDownstreamConfirmations(null).text, '下游确认未采集');

  assert.deepEqual(summarizeDeprecationWindow(null), { declared: false, start: null, end: null });
  assert.deepEqual(summarizeDeprecationWindow({ start: '2026-11-01T00:00:00Z', end: null, evidence: assessment().evidence }), {
    declared: true,
    start: '2026-11-01T00:00:00Z',
    end: null,
  });
});

test('版本差异标题说明首版与无差异情况', () => {
  assert.deepEqual(summarizeVersionDiff(null), {
    total: 0,
    comparable: false,
    fromVersion: '',
    toVersion: '',
    note: '没有可比的上一版本',
  });
  const diff = summarizeVersionDiff({
    fromVersion: 'v17',
    toVersion: 'v18',
    changes: [change({ type: 'add-column', nullable: true })],
    evidence: assessment().evidence,
  });
  assert.equal(diff.total, 1);
  assert.equal(diff.comparable, true);
  assert.equal(diff.note, 'v17 → v18');
  const empty = summarizeVersionDiff({
    fromVersion: 'v17',
    toVersion: 'v18',
    changes: [],
    note: 'v17 与 v18 的字段定义没有差异',
    evidence: assessment().evidence,
  });
  assert.equal(empty.note, 'v17 与 v18 的字段定义没有差异');
});

test('契约状态与审批状态标签对空值与未知枚举保持诚实', () => {
  assert.equal(describeContractStatus('approved').label, '契约已审批');
  assert.equal(describeContractStatus('pending').label, '契约待审批');
  assert.equal(describeContractStatus('not-covered').label, '未纳入契约');
  assert.equal(describeContractStatus('').key, 'not-collected');
  assert.equal(describeContractStatus('archived').key, 'unknown');
  assert.match(describeContractStatus('archived').detail, /不在受支持枚举内/);

  assert.equal(describeChangeRequestStatus('pending').label, '待审批');
  assert.equal(describeChangeRequestStatus('approved').label, '已批准');
  assert.equal(describeChangeRequestStatus('rejected').label, '已驳回');
  assert.equal(describeChangeRequestStatus('withdrawn').label, '已撤回');
  assert.equal(describeChangeRequestStatus(null).key, 'not-collected');
  assert.equal(describeChangeRequestStatus('draft').key, 'unknown');
  assert.equal(describeChangeRequestStatus('draft').tone, 'neutral');
});
