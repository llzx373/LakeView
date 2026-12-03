import type {
  InteropBoundary,
  InteropCatalogSyncState,
  InteropCredentialMode,
  InteropEgressRisk,
  InteropEgressRiskLevel,
  InteropEngineAccess,
  InteropResponsibilityItem,
  InteropResponsibilityOwner,
} from './types';
import type { RunTone } from './pipelineRuns.ts';

/**
 * 步骤 12 · 开放表格式互操作与责任边界的纯函数与文案。
 *
 * 原则：
 *  - 未知枚举、缺失值与空字符串一律显式说明（未采集 / 未界定），
 *    绝不回落到「同步正常」「本地平台」或「无风险」；
 *  - 同步三态必须可区分：未配置同步是已确认事实，同步失败带错误记录，未采集表示没有结果；
 *  - 「只读意图」不等于远端已强制只读：访问意图与远端验证分开描述；
 *  - 不可写引擎必须能说明写入约束，缺失时显式提示而不是留空；
 *  - 未界定责任项必须醒目标注，统计上单独计数。
 */

export type InteropTone = RunTone;

function hasOwn<T extends object>(record: T, key: string): boolean {
  return Object.prototype.hasOwnProperty.call(record, key);
}

/* ---------------------------------------------------------------------------
 * 责任归属
 * ------------------------------------------------------------------------- */

export interface InteropOwnerDescription {
  owner: InteropResponsibilityOwner;
  label: string;
  tone: InteropTone;
  /** 未界定（含未知枚举与空值）：调用方必须醒目标注，不能按平台展示。 */
  undefined: boolean;
  hint: string;
}

const OWNER_DESCRIPTIONS: Record<InteropResponsibilityOwner, Omit<InteropOwnerDescription, 'owner'>> = {
  'local-platform': {
    label: '本地平台',
    tone: 'info',
    undefined: false,
    hint: '由 LakeView 本地平台承担',
  },
  'remote-catalog': {
    label: '远端 Catalog',
    tone: 'info',
    undefined: false,
    hint: '由远端 Catalog 团队承担',
  },
  'storage-provider': {
    label: '存储提供方',
    tone: 'info',
    undefined: false,
    hint: '由存储提供方（对象存储）承担',
  },
  'data-owner': {
    label: '数据 Owner',
    tone: 'info',
    undefined: false,
    hint: '由数据 Owner 承担',
  },
  undefined: {
    label: '未界定',
    tone: 'warning',
    undefined: true,
    hint: '该责任项尚未界定：不得默认归给本地平台',
  },
};

/** 归一责任归属：空值、空白与未知枚举一律按未界定处理。 */
export function describeResponsibilityOwner(owner?: string | null): InteropOwnerDescription {
  const normalized = typeof owner === 'string' ? owner.trim() : '';
  if (normalized && hasOwn(OWNER_DESCRIPTIONS, normalized)) {
    return { owner: normalized as InteropResponsibilityOwner, ...OWNER_DESCRIPTIONS[normalized as InteropResponsibilityOwner] };
  }
  return {
    owner: 'undefined',
    label: '未界定',
    tone: 'warning',
    undefined: true,
    hint: normalized
      ? `未知责任归属「${normalized}」按未界定处理，不能默认归给本地平台`
      : '未提供责任归属：按未界定处理，不能默认归给本地平台',
  };
}

export interface InteropResponsibilitySummary {
  total: number;
  defined: number;
  undefined: number;
  allUndefined: boolean;
  text: string;
}

/** 统计未界定项：owner 为空、未知枚举或 undefined=true 都计入，绝不默认算作已界定。 */
export function countUndefinedResponsibility(items?: InteropResponsibilityItem[] | null): InteropResponsibilitySummary {
  if (!items || items.length === 0) {
    return { total: 0, defined: 0, undefined: 0, allUndefined: false, text: '责任矩阵未采集' };
  }
  let undefinedCount = 0;
  for (const item of items) {
    const description = describeResponsibilityOwner(item?.owner);
    if (description.undefined || item?.undefined === true) undefinedCount += 1;
  }
  const defined = items.length - undefinedCount;
  const allUndefined = undefinedCount === items.length;
  const text = allUndefined
    ? `全部 ${items.length} 项责任均未界定`
    : undefinedCount === 0
      ? `${items.length} 项责任均已界定`
      : `${items.length} 项责任中 ${undefinedCount} 项未界定`;
  return { total: items.length, defined, undefined: undefinedCount, allUndefined, text };
}

/* ---------------------------------------------------------------------------
 * Catalog 同步三态
 * ------------------------------------------------------------------------- */

export interface InteropSyncDescription {
  state: InteropCatalogSyncState;
  label: string;
  tone: InteropTone;
  configured: boolean;
  failed: boolean;
  collected: boolean;
  hint: string;
}

const SYNC_DESCRIPTIONS: Record<InteropCatalogSyncState, Omit<InteropSyncDescription, 'state'>> = {
  synchronized: {
    label: '同步正常',
    tone: 'positive',
    configured: true,
    failed: false,
    collected: true,
    hint: '最近一次同步成功，游标已推进',
  },
  'not-configured': {
    label: '未配置同步',
    tone: 'neutral',
    configured: false,
    failed: false,
    collected: true,
    hint: '没有任何自动同步任务：这是已确认的未配置，不是采集失败',
  },
  failed: {
    label: '同步失败',
    tone: 'danger',
    configured: true,
    failed: true,
    collected: true,
    hint: '已配置同步但最近一次失败；游标停留在上次成功位置',
  },
  'not-collected': {
    label: '未采集',
    tone: 'pending',
    configured: false,
    failed: false,
    collected: false,
    hint: '尚未采集同步状态，不能当作未配置或已同步',
  },
};

/** 同步状态文案：三态严格区分，空值与未知枚举只能落到「未采集」。 */
export function describeCatalogSyncState(state?: string | null): InteropSyncDescription {
  const normalized = typeof state === 'string' ? state.trim() : '';
  if (normalized && hasOwn(SYNC_DESCRIPTIONS, normalized)) {
    return { state: normalized as InteropCatalogSyncState, ...SYNC_DESCRIPTIONS[normalized as InteropCatalogSyncState] };
  }
  return {
    state: 'not-collected',
    ...SYNC_DESCRIPTIONS['not-collected'],
    hint: normalized
      ? `未知同步状态「${normalized}」按未采集处理，不能当作未配置或已同步`
      : '同步状态未提供：未采集，不能当作未配置或已同步',
  };
}

/** 同步方式文案。 */
export function describeCatalogSyncMode(mode?: string | null): string {
  switch ((mode ?? '').trim()) {
    case 'polling':
      return '轮询';
    case 'rest-catalog-events':
      return 'REST Catalog 事件';
    case 'none':
      return '无自动同步';
    default:
      return '未采集';
  }
}

/* ---------------------------------------------------------------------------
 * 凭证下发
 * ------------------------------------------------------------------------- */

export interface InteropCredentialDescription {
  mode: InteropCredentialMode | 'unknown';
  label: string;
  tone: InteropTone;
  hint: string;
}

const CREDENTIAL_DESCRIPTIONS: Record<InteropCredentialMode, { label: string; tone: InteropTone; hint: string }> = {
  'vended-credentials': {
    label: '凭证下发（Vended Credentials）',
    tone: 'info',
    hint: '由 Catalog 换取短时凭证，不保存长期密钥',
  },
  'static-key-reference': {
    label: '静态密钥引用',
    tone: 'neutral',
    hint: '引用静态密钥或密钥引用，需关注轮换与权限范围',
  },
  none: {
    label: '无凭证下发',
    tone: 'neutral',
    hint: '不持有对象存储凭证（例如经其他引擎查询）',
  },
  'not-collected': {
    label: '未采集',
    tone: 'pending',
    hint: '凭证下发方式未采集，不能假设没有凭证',
  },
};

/** 凭证下发方式文案；未知枚举按未采集处理。 */
export function describeCredentialMode(mode?: string | null): InteropCredentialDescription {
  const normalized = typeof mode === 'string' ? mode.trim() : '';
  if (normalized && hasOwn(CREDENTIAL_DESCRIPTIONS, normalized)) {
    return { mode: normalized as InteropCredentialMode, ...CREDENTIAL_DESCRIPTIONS[normalized as InteropCredentialMode] };
  }
  return {
    mode: 'unknown',
    ...CREDENTIAL_DESCRIPTIONS['not-collected'],
    hint: normalized ? `未知凭证模式「${normalized}」按未采集处理` : '凭证下发方式未提供：未采集，不能假设没有凭证',
  };
}

/* ---------------------------------------------------------------------------
 * 引擎能力与读写矩阵
 * ------------------------------------------------------------------------- */

export type InteropEngineCapability = 'read-write' | 'read-only' | 'write-only' | 'no-access' | 'unknown';

export interface InteropEngineCapabilityDescription {
  capability: InteropEngineCapability;
  label: string;
  tone: InteropTone;
  hint: string;
}

/** 引擎可读 / 可写组合摘要；未提供布尔值时按未采集处理。 */
export function summarizeEngineCapability(engine?: Pick<InteropEngineAccess, 'readable' | 'writable'> | null): InteropEngineCapabilityDescription {
  const readable = engine?.readable;
  const writable = engine?.writable;
  if (typeof readable !== 'boolean' || typeof writable !== 'boolean') {
    return { capability: 'unknown', label: '未采集', tone: 'pending', hint: '可读 / 可写未采集，不能假设只读或可写' };
  }
  if (readable && writable) {
    return { capability: 'read-write', label: '可读 · 可写', tone: 'positive', hint: '可读且可写' };
  }
  if (readable) {
    return { capability: 'read-only', label: '只读', tone: 'info', hint: '可读但不可写' };
  }
  if (writable) {
    return { capability: 'write-only', label: '仅可写', tone: 'warning', hint: '可写但不可读：写入前无法校验读路径' };
  }
  return { capability: 'no-access', label: '无访问路径', tone: 'warning', hint: '既不可读也不可写' };
}

export interface InteropEngineMatrixSummary {
  total: number;
  readable: number;
  writable: number;
  readOnly: number;
  unavailable: number;
  /** 不可写却没有写明写入约束的引擎名称。 */
  missingConstraints: string[];
  text: string;
}

/** 引擎矩阵摘要：可写引擎数、只读引擎数与缺少写入约束说明的引擎。 */
export function summarizeEngineMatrix(engines?: InteropEngineAccess[] | null): InteropEngineMatrixSummary {
  if (!engines || engines.length === 0) {
    return { total: 0, readable: 0, writable: 0, readOnly: 0, unavailable: 0, missingConstraints: [], text: '引擎读写矩阵未采集' };
  }
  let readable = 0;
  let writable = 0;
  let readOnly = 0;
  let unavailable = 0;
  const missingConstraints: string[] = [];
  for (const engine of engines) {
    if (engine.readable) readable += 1;
    if (engine.writable) {
      writable += 1;
    } else {
      readOnly += 1;
      const constraints = (engine.writeConstraints ?? []).filter((constraint) => constraint.trim() !== '');
      if (constraints.length === 0) missingConstraints.push(engine.engineName?.trim() || engine.engineId || '未命名引擎');
    }
    if (!engine.readable && !engine.writable) unavailable += 1;
  }
  const parts = [`${engines.length} 个引擎`, `${writable} 个可写`, `${readOnly} 个不可写`];
  if (unavailable > 0) parts.push(`${unavailable} 个无访问路径`);
  parts.push(missingConstraints.length > 0 ? `${missingConstraints.length} 个缺少写入约束说明` : '不可写引擎都写明了约束');
  return { total: engines.length, readable, writable, readOnly, unavailable, missingConstraints, text: parts.join(' · ') };
}

/* ---------------------------------------------------------------------------
 * Egress 风险
 * ------------------------------------------------------------------------- */

export interface InteropEgressSummary {
  level: InteropEgressRiskLevel | 'unknown';
  label: string;
  tone: InteropTone;
  channels: string[];
  channelsText: string;
  requiresApproval: boolean;
  approvalText: string;
  description: string;
}

/** Egress 风险摘要：等级、跨域通道与审批要求；缺失或未知等级按未采集处理。 */
export function summarizeEgressRisk(risk?: InteropEgressRisk | null): InteropEgressSummary {
  if (!risk) {
    return {
      level: 'unknown',
      label: '未采集',
      tone: 'pending',
      channels: [],
      channelsText: '跨域通道未采集',
      requiresApproval: false,
      approvalText: '审批要求未采集',
      description: '',
    };
  }
  const level = typeof risk.level === 'string' ? risk.level.trim() : '';
  const labels: Record<InteropEgressRiskLevel, { label: string; tone: InteropTone }> = {
    none: { label: '无跨域 Egress', tone: 'positive' },
    low: { label: '低风险', tone: 'info' },
    medium: { label: '中风险', tone: 'warning' },
    high: { label: '高风险', tone: 'danger' },
  };
  const channels: string[] = [];
  if (risk.crossCloud) channels.push('跨云');
  if (risk.crossRegion) channels.push('跨区域');
  if (risk.publicInternet) channels.push('公网');
  const channelsText = channels.length ? channels.join(' · ') : '无跨云 / 跨区域 / 公网通道';
  const requiresApproval = risk.requiresApproval === true;
  const approvalText = requiresApproval ? '需要数据 Owner 审批' : '不需要额外审批（仍受最小权限约束）';
  if (hasOwn(labels, level)) {
    const description = labels[level as InteropEgressRiskLevel];
    return {
      level: level as InteropEgressRiskLevel,
      label: description.label,
      tone: description.tone,
      channels,
      channelsText,
      requiresApproval,
      approvalText,
      description: risk.description?.trim() || '',
    };
  }
  return {
    level: 'unknown',
    label: '未采集',
    tone: 'pending',
    channels,
    channelsText,
    requiresApproval,
    approvalText: '审批要求未采集',
    description: risk.description?.trim() || '',
  };
}

/* ---------------------------------------------------------------------------
 * 访问意图：只读意图 ≠ 远端已强制只读
 * ------------------------------------------------------------------------- */

export interface InteropAccessIntent {
  mode: 'read-only' | 'read-write' | 'unverified' | 'unknown';
  label: string;
  tone: InteropTone;
  verified: boolean;
  hint: string;
}

/** 访问意图文案，沿用 FederationConnection.access 语义，并与远端验证分开。 */
export function describeAccessIntent(access?: string | null, verified?: boolean | null): InteropAccessIntent {
  const normalized = typeof access === 'string' ? access.trim() : '';
  if (normalized === 'read-only') {
    if (verified === true) {
      return { mode: 'read-only', label: '只读（远端正强制）', tone: 'positive', verified: true, hint: '远端角色与授权已确认只读' };
    }
    return {
      mode: 'read-only',
      label: '只读意图 · 远端强制未验证',
      tone: 'warning',
      verified: false,
      hint: '只读只是本地意图，不等于远端已强制只读',
    };
  }
  if (normalized === 'read-write') {
    return {
      mode: 'read-write',
      label: '读写意图',
      tone: 'info',
      verified: verified === true,
      hint: verified === true ? '远端权限已确认' : '读写意图来自本地定义，远端权限未验证',
    };
  }
  if (normalized === 'unverified') {
    return { mode: 'unverified', label: '访问模式未验证', tone: 'pending', verified: false, hint: '连接定义没有给出可验证的访问模式' };
  }
  return {
    mode: 'unknown',
    label: '访问模式未采集',
    tone: 'pending',
    verified: false,
    hint: '访问模式缺失：既不能当作只读，也不能当作读写',
  };
}

/* ---------------------------------------------------------------------------
 * 枚举文案
 * ------------------------------------------------------------------------- */

export function describeCatalogType(type?: string | null): string {
  switch ((type ?? '').trim()) {
    case 'iceberg-rest':
      return 'Iceberg REST';
    case 'hive-metastore':
      return 'Hive Metastore';
    case 'aws-glue':
      return 'AWS Glue';
    case 'self-hosted':
      return '自建 Catalog';
    default:
      return '未采集';
  }
}

export function describeMetadataPointerManager(manager?: string | null): string {
  switch ((manager ?? '').trim()) {
    case 'local-catalog':
      return '本地 Catalog';
    case 'remote-rest-catalog':
      return '远端 REST Catalog';
    case 'table-owner':
      return '表 Owner';
    case 'not-collected':
      return '未采集';
    default:
      return '未采集';
  }
}

export function describeStorageSystem(system?: string | null): string {
  switch ((system ?? '').trim()) {
    case 'rustfs':
      return 'RustFS（本地）';
    case 's3':
      return 'AWS S3';
    case 'external-object-storage':
      return '外部对象存储';
    default:
      return '未采集';
  }
}

export function describeAccessPath(path?: string | null): string {
  switch ((path ?? '').trim()) {
    case 'native':
      return '原生（Native）';
    case 'rest-catalog':
      return 'REST Catalog';
    case 'external-catalog':
      return '外部 Catalog';
    case 'fdw':
      return 'FDW';
    default:
      return '未采集';
  }
}

export function describeResponsibilityArea(area?: string | null): string {
  switch ((area ?? '').trim()) {
    case 'catalog-metadata':
      return 'Catalog 元数据';
    case 'data-files':
      return '数据文件';
    case 'permission-policy':
      return '权限策略';
    case 'backup':
      return '备份';
    case 'fail-safe':
      return 'Fail-safe';
    case 'recovery':
      return '恢复';
    case 'maintenance':
      return '维护';
    default:
      return '未知责任维度';
  }
}

export function describeTableType(type?: string | null): string {
  switch ((type ?? '').trim()) {
    case 'managed':
      return '托管表';
    case 'external':
      return '外部表';
    case 'external-catalog':
      return '外部目录表';
    case 'view':
      return '视图';
    case 'materialized-view':
      return '物化视图';
    case 'dynamic-table':
      return '动态表';
    default:
      return '未知表类型';
  }
}

/* ---------------------------------------------------------------------------
 * 时间与调用量格式
 * ------------------------------------------------------------------------- */

/** 同步间隔：null / 0 表示未配置；其余按秒换算。 */
export function formatSyncInterval(seconds?: number | null): string {
  if (typeof seconds !== 'number' || !Number.isFinite(seconds) || seconds <= 0) return '未配置';
  if (seconds < 60) return `每 ${Math.round(seconds)} 秒`;
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return `每 ${minutes} 分钟`;
  const hours = Math.round(minutes / 60);
  if (hours < 24) return `每 ${hours} 小时`;
  return `每 ${Math.round(hours / 24)} 天`;
}

/** 同步延迟与时长：缺失显示未采集，不做「0 即没有延迟」的推断。 */
export function formatInteropDuration(seconds?: number | null): string {
  if (typeof seconds !== 'number' || !Number.isFinite(seconds) || seconds < 0) return '未采集';
  const rounded = Math.round(seconds);
  if (rounded < 60) return `${rounded} 秒`;
  const minutes = Math.floor(rounded / 60);
  if (minutes < 60) return `${minutes} 分钟`;
  const hours = Math.floor(minutes / 60);
  const remainderMinutes = minutes % 60;
  if (hours < 24) return remainderMinutes ? `${hours} 小时 ${remainderMinutes} 分` : `${hours} 小时`;
  const days = Math.floor(hours / 24);
  const remainderHours = hours % 24;
  return remainderHours ? `${days} 天 ${remainderHours} 小时` : `${days} 天`;
}

/** 自动刷新估算调用量：缺失显示未估算，并保留“估算、非账单”口径。 */
export function formatCallsPerDay(calls?: number | null): string {
  if (typeof calls !== 'number' || !Number.isFinite(calls) || calls < 0) return '未估算';
  return `${calls.toLocaleString('zh-CN')} 次/天（估算）`;
}

/* ---------------------------------------------------------------------------
 * 区块采集情况
 * ------------------------------------------------------------------------- */

const INTEROP_BLOCK_LABELS = [
  'Catalog 所有权',
  '存储边界',
  '引擎读写矩阵',
  '表类型责任',
  'Catalog 同步',
  '写冲突与提交失败',
  '成本与 Egress 风险',
  '责任矩阵',
] as const;

export interface InteropAvailability {
  total: number;
  collected: number;
  missing: string[];
  text: string;
}

/** 互操作聚合的采集情况：按固定顺序统计，未采集区块必须逐一列出。 */
export function summarizeInteropAvailability(boundary?: InteropBoundary | null): InteropAvailability {
  const total = INTEROP_BLOCK_LABELS.length;
  if (!boundary) {
    return { total, collected: 0, missing: [...INTEROP_BLOCK_LABELS], text: '互操作载荷未采集' };
  }
  const blocks = [
    boundary.catalogOwnership,
    boundary.storageBoundary,
    boundary.engineAccess,
    boundary.tableTypes,
    boundary.catalogSync,
    boundary.writeConflicts,
    boundary.costEgress,
    boundary.responsibilityMatrix,
  ];
  const missing: string[] = [];
  blocks.forEach((block, index) => {
    if (!block?.collected || block.value === null || block.value === undefined) missing.push(INTEROP_BLOCK_LABELS[index]);
  });
  const collected = total - missing.length;
  return {
    total,
    collected,
    missing,
    text: `${collected} / ${total} 个区块已采集`,
  };
}

/** 表类型责任行的数量文案：本地资产只列出确实存在的对象，远端对象只披露数量。 */
export function describeTableTypeCount(localAssetIds?: string[] | null): string {
  const ids = (localAssetIds ?? []).filter((id) => id.trim() !== '');
  return ids.length ? `本地资产：${ids.join('、')}` : '不含本地资产登记';
}
