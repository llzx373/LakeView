import type { AssetField, AssetProfile, AssetSample, AssetTableType, CertificationStatus } from './types';
import { MISSING_ASSET_VALUE } from './assetViews.ts';

/** 状态语气，与 styles.css 中的 `.asset-status-pill.<tone>` 对应。 */
export type StatusTone = 'positive' | 'info' | 'warning' | 'danger' | 'neutral' | 'pending';

export interface EnumDescription {
  /** 稳定键：受支持枚举值，或 not-collected / unknown。 */
  key: string;
  label: string;
  tone: StatusTone;
  detail: string;
}

const CERTIFICATIONS: Record<CertificationStatus, EnumDescription> = {
  certified: { key: 'certified', label: '已认证', tone: 'positive', detail: '通过认证，可作为生产数据产品使用' },
  draft: { key: 'draft', label: '草稿', tone: 'pending', detail: '仍处于草稿状态，尚未完成认证' },
  'pending-review': { key: 'pending-review', label: '待复核', tone: 'info', detail: '已提交复核，结论尚未产生' },
  deprecated: { key: 'deprecated', label: '已弃用', tone: 'warning', detail: '不再推荐新下游接入，按迁移计划退场' },
  retired: { key: 'retired', label: '已废弃', tone: 'danger', detail: '已停止对外提供访问' },
};

/** 认证状态的中文标签与语气；空值与未知枚举都回落到“未采集”语义，不猜测结论。 */
export function describeCertification(value?: string | null): EnumDescription {
  const normalized = value?.trim();
  if (!normalized) {
    return { key: 'not-collected', label: MISSING_ASSET_VALUE, tone: 'neutral', detail: '认证状态尚未采集，不能推断是否可用于生产' };
  }
  return CERTIFICATIONS[normalized as CertificationStatus] ?? {
    key: 'unknown',
    label: '状态未识别',
    tone: 'neutral',
    detail: `认证状态取值 ${normalized} 不在受支持枚举内，按未采集处理`,
  };
}

const TABLE_TYPES: Record<AssetTableType, EnumDescription> = {
  managed: { key: 'managed', label: '托管表', tone: 'positive', detail: '由当前湖仓 Catalog 托管数据与生命周期' },
  external: { key: 'external', label: '外部表', tone: 'info', detail: '数据位置由外部存储持有，Catalog 只登记元数据' },
  'external-catalog': { key: 'external-catalog', label: '外部目录表', tone: 'info', detail: '通过外部 Catalog 联邦映射，权限与写入由外部系统负责' },
  view: { key: 'view', label: '视图', tone: 'neutral', detail: '查询时求值的逻辑视图，不额外存储数据' },
  'materialized-view': { key: 'materialized-view', label: '物化视图', tone: 'info', detail: '按刷新策略物化的结果集，读取前需确认刷新时间' },
  'dynamic-table': { key: 'dynamic-table', label: '动态表', tone: 'info', detail: '按声明式刷新策略持续更新的结果集' },
};

/** 表类型的中文标签与语气；空值与未知枚举同样回落到“未采集”。 */
export function describeTableType(value?: string | null): EnumDescription {
  const normalized = value?.trim();
  if (!normalized) {
    return { key: 'not-collected', label: MISSING_ASSET_VALUE, tone: 'neutral', detail: '表类型尚未采集' };
  }
  return TABLE_TYPES[normalized as AssetTableType] ?? {
    key: 'unknown',
    label: '类型未识别',
    tone: 'neutral',
    detail: `表类型取值 ${normalized} 不在受支持枚举内，按未采集处理`,
  };
}

export interface LifecycleDescription {
  label: string;
  tone: StatusTone;
  detail: string;
}

/**
 * 生命周期描述由认证状态与弃用登记共同推导：
 * 认证状态回答“是否可生产使用”，弃用信息回答“何时退场、由谁替代”。
 * 数据缺失时只展示未采集，不生成“健康/在用”之类结论。
 */
export function describeLifecycle(profile?: AssetProfile | null): LifecycleDescription {
  if (!profile) {
    return { label: MISSING_ASSET_VALUE, tone: 'neutral', detail: '资产画像尚未采集，无法判断生命周期' };
  }
  const certification = describeCertification(profile.dataProduct?.certification);
  const hasDeprecation = Boolean(profile.deprecation?.replacementAssetId?.trim()) || Boolean(profile.deprecation?.deprecatedAt);
  const deprecationDetail = `弃用日期 ${formatProfileDate(profile.deprecation?.deprecatedAt)}${profile.deprecation?.replacementAssetId?.trim() ? ` · 替代资产 ${profile.deprecation.replacementAssetId.trim()}` : ' · 替代资产未登记'}`;
  switch (certification.key) {
    case 'certified':
      return hasDeprecation
        ? { label: '已认证 · 已登记弃用', tone: 'warning', detail: deprecationDetail }
        : { label: '已认证 · 生产可用', tone: 'positive', detail: '认证状态来自数据产品元数据；未登记弃用信息' };
    case 'draft':
      return { label: '草稿 · 尚未认证', tone: 'pending', detail: '草稿状态不能作为生产结论，需要完成认证复核' };
    case 'pending-review':
      return { label: '待复核 · 认证未闭环', tone: 'info', detail: '复核结论尚未产生，不能按已认证展示' };
    case 'deprecated':
      return { label: '已弃用 · 迁移期', tone: 'warning', detail: deprecationDetail };
    case 'retired':
      return { label: '已废弃 · 停止访问', tone: 'danger', detail: '数据产品已退场，不再提供访问' };
    default:
      return { label: certification.label, tone: certification.tone, detail: certification.detail };
  }
}

/** 画像日期统一按本地时区展示为 YYYY-MM-DD HH:mm；缺失与无法解析分开说明。 */
export function formatProfileDate(value?: string | null): string {
  const trimmed = value?.trim();
  if (!trimmed) return MISSING_ASSET_VALUE;
  const parsed = new Date(trimmed);
  if (Number.isNaN(parsed.getTime())) return '时间无法解析';
  const pad = (part: number) => String(part).padStart(2, '0');
  return `${parsed.getFullYear()}-${pad(parsed.getMonth() + 1)}-${pad(parsed.getDate())} ${pad(parsed.getHours())}:${pad(parsed.getMinutes())}`;
}

export interface ConsumerSummary {
  count: number;
  items: string[];
  text: string;
  empty: boolean;
}

/** 下游消费者摘要：空白项会被剔除；没有任何登记时明确返回未采集。 */
export function summarizeConsumers(consumers?: string[] | null): ConsumerSummary {
  const items = (consumers ?? []).map((item) => item.trim()).filter(Boolean);
  return {
    count: items.length,
    items,
    text: items.length ? `共 ${items.length} 个消费者：${items.join('、')}` : MISSING_ASSET_VALUE,
    empty: items.length === 0,
  };
}

export interface TagSummary {
  count: number;
  items: string[];
  empty: boolean;
}

/** 标签摘要：空白标签不算已采集。 */
export function summarizeTags(tags?: string[] | null): TagSummary {
  const items = (tags ?? []).map((tag) => tag.trim()).filter(Boolean);
  return { count: items.length, items, empty: items.length === 0 };
}

export interface SampleColumn {
  name: string;
  /** 与 Schema 字段对齐时的类型；未对齐的样本列显示类型未采集。 */
  type: string;
  matched: boolean;
}

export interface SampleTableModel {
  state: 'collected' | 'not-collected';
  columns: SampleColumn[];
  rows: string[][];
  /** 样本列名与 Schema 字段完全一致（含顺序）时为 true。 */
  aligned: boolean;
  notice: string;
  truncated: boolean;
}

/**
 * 样本表列对齐：
 * - 样本缺失 → not-collected，不渲染空表冒充数据；
 * - Schema 缺失 → 仍按样本原始列展示，但标记未对齐；
 * - 样本列与 schemaFields 有增有缺或顺序不同 → 降级展示并写明差异；
 * - 行值不足 → 用“未采集”补齐，多余值忽略，不猜测列含义。
 */
export function alignSampleColumns(sample?: AssetSample | null, schemaFields?: AssetField[] | null): SampleTableModel {
  const sampleColumns = (sample?.columns ?? []).map((column) => column.trim()).filter(Boolean);
  if (!sample || sampleColumns.length === 0) {
    return {
      state: 'not-collected',
      columns: [],
      rows: [],
      aligned: false,
      notice: '数据样本尚未采集，不能据此推断真实数据',
      truncated: false,
    };
  }
  const fields = (schemaFields ?? []).filter((field) => field.name?.trim());
  const fieldNames = fields.map((field) => field.name.trim());
  const fieldTypes = new Map(fieldNames.map((name, index) => [name, fields[index].type?.trim() || '类型未采集']));
  const columns: SampleColumn[] = sampleColumns.map((name) => ({
    name,
    type: fieldTypes.get(name) ?? '类型未采集',
    matched: fieldTypes.has(name),
  }));
  const rows = (sample.rows ?? []).map((row) => columns.map((_, index) => {
    const value = Array.isArray(row) ? row[index] : undefined;
    return typeof value === 'string' && value.trim() ? value : MISSING_ASSET_VALUE;
  }));
  const notes: string[] = [];
  if (sample.note?.trim()) notes.push(sample.note.trim());
  if (rows.length === 0) notes.push('样本未包含数据行');
  if (fieldNames.length === 0) {
    notes.push('资产 Schema 尚未采集，样本列无法与字段定义对齐，仅按样本原始列展示');
    return { state: 'collected', columns, rows, aligned: false, notice: notes.join('；'), truncated: sample.truncated === true };
  }
  const extra = sampleColumns.filter((name) => !fieldTypes.has(name));
  const missing = fieldNames.filter((name) => !sampleColumns.includes(name));
  const matchedOrder = sampleColumns.filter((name) => fieldTypes.has(name));
  const orderMismatch = matchedOrder.length === fieldNames.length && matchedOrder.join(',') !== fieldNames.join(',');
  if (extra.length) notes.push(`样本包含 Schema 未定义的列：${extra.join('、')}`);
  if (missing.length) notes.push(`Schema 中有 ${missing.length} 个字段不在样本里：${missing.join('、')}`);
  if (orderMismatch) notes.push('样本列顺序与 Schema 字段顺序不同');
  return {
    state: 'collected',
    columns,
    rows,
    aligned: extra.length === 0 && missing.length === 0 && !orderMismatch,
    notice: notes.join('；'),
    truncated: sample.truncated === true,
  };
}
