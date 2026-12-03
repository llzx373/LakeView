import type { Asset, AssetField, EvidenceMeta, EvidenceOrigin } from './types';

/** 缺失值的统一文案：没有数据就明确写“未采集”，不能用 0 或默认值替代。 */
export const MISSING_ASSET_VALUE = '未采集';

/** 目录字段缺失时的展示值；空白字符串也算未采集。 */
export function assetValue(value?: string | null): string {
  const trimmed = value?.trim();
  return trimmed ? trimmed : MISSING_ASSET_VALUE;
}

/**
 * 选中规则（纯函数，便于测试与 URL 恢复）：
 * - URL 指定的有效 id 始终优先（窄屏也一样，直接粘贴链接即可看到该表）；
 * - 显式传入空串表示用户关闭了检查器，桌面端也不再自动展开；
 * - 未指定时，桌面端默认第一张表，窄屏等待用户选择，避免遮挡资产列表；
 * - URL 指定了不存在的 id 时按“无法恢复”处理，回落到默认行为（App 会清除该参数）。
 */
export function resolveAssetSelection(assets: Asset[], requestedId: string | undefined, compact: boolean): string {
  const requested = requestedId?.trim();
  if (requested) {
    if (assets.some((asset) => asset.id === requested)) return requested;
    return compact ? '' : assets[0]?.id ?? '';
  }
  if (requestedId !== undefined) return '';
  return compact ? '' : assets[0]?.id ?? '';
}

/** 字段类型的装饰色，仅用于行首圆点；不承担任何语义。 */
export function schemaFieldColor(type?: string | null): string {
  const normalized = type?.toUpperCase() ?? '';
  if (/STRUCT|MAP|LIST|ARRAY/.test(normalized)) return '#c5a2ff';
  if (/TIME|DATE/.test(normalized)) return '#80b8ff';
  if (/DECIMAL|DOUBLE|FLOAT|LONG|INT|BIGINT|SHORT|BYTE/.test(normalized)) return '#71e8d0';
  if (/STRING|CHAR|TEXT|UUID/.test(normalized)) return '#f2c46b';
  return '#8aa5a2';
}

/** 字段可空性必须显式展示；类型缺失时同样显示“未采集”。 */
export function describeAssetField(field: AssetField): string {
  const type = field.type?.trim() || '类型未采集';
  return `${type} · ${field.nullable ? '可空' : '非空'}`;
}

/** 快照提交时间按本地时区展示；缺失或无法解析时明确说明，不猜测时间。 */
export function formatSnapshotCommittedAt(value?: string | null): string {
  if (!value || !value.trim()) return MISSING_ASSET_VALUE;
  const parsed = new Date(value);
  if (Number.isNaN(parsed.getTime())) return '提交时间无法解析';
  const pad = (part: number) => String(part).padStart(2, '0');
  return `${parsed.getFullYear()}-${pad(parsed.getMonth() + 1)}-${pad(parsed.getDate())} ${pad(parsed.getHours())}:${pad(parsed.getMinutes())}`;
}

export interface SnapshotActivityBar {
  value: number;
  /** 相对最大值的百分比高度，最小 3% 以保证零值仍可见。 */
  height: number;
  active: boolean;
}

/** 由资产模型的活跃度数组计算柱高，最后一根标记为当前窗口。 */
export function describeSnapshotActivity(values: number[] = []): SnapshotActivityBar[] {
  const finite = values.filter((value) => Number.isFinite(value));
  if (!finite.length) return [];
  const max = Math.max(...finite);
  return finite.map((value, index) => ({
    value,
    height: Math.max(3, max > 0 ? Math.round((Math.max(value, 0) / max) * 100) : 0),
    active: index === finite.length - 1,
  }));
}

/** 柱状图的可访问名称：逐窗口列出真实数值，读屏用户不依赖图形高度。 */
export function describeSnapshotActivityLabel(values: number[] = []): string {
  const finite = values.filter((value) => Number.isFinite(value));
  if (!finite.length) return '快照活跃度未采集';
  return `快照活跃度，共 ${finite.length} 个窗口：${finite.map((value) => value.toLocaleString('zh-CN')).join('、')}`;
}

export interface AssetFormatCoverage {
  /** 声明了格式的资产数。 */
  declared: number;
  /** 目录中的资产总数。 */
  total: number;
  /** 全部声明一致的格式；混合声明时为 null。 */
  format: string | null;
  text: string;
  /** 聚合后的证据；没有任何声明时为 null（按未采集展示）。 */
  evidence: EvidenceMeta | null;
}

function aggregateFormatEvidence(assets: Asset[]): EvidenceMeta {
  const origins = new Set<EvidenceOrigin>(assets.map((asset) => asset.evidence?.origin ?? 'unknown'));
  const sources = new Set(assets.map((asset) => asset.evidence?.source?.trim() || '来源未标注'));
  const observed = assets.map((asset) => asset.evidence?.observedAt ?? null);
  const origin: EvidenceOrigin = origins.size === 1 ? [...origins][0] : 'unknown';
  return {
    origin,
    observedAt: observed.every((value) => value !== null && value === observed[0]) ? observed[0] : null,
    source: sources.size === 1 ? [...sources][0] : `多来源聚合（${sources.size} 个来源）`,
    window: `聚合 ${assets.length} 张表的格式声明`,
    isEstimate: assets.some((asset) => asset.evidence?.isEstimate === true),
  };
}

/**
 * 页头的格式信息必须由资产数据聚合得出，并带上聚合来源；
 * 不再展示 `ICEBERG V2`、`ACID VERIFIED` 这类没有证据的静态标签。
 */
export function summarizeFormatCoverage(assets: Asset[]): AssetFormatCoverage {
  const total = assets.length;
  const declaredAssets = assets.filter((asset) => asset.format?.trim());
  const formats = [...new Set(declaredAssets.map((asset) => asset.format.trim()))];
  const declared = declaredAssets.length;
  if (!declared) {
    return {
      declared,
      total,
      format: null,
      text: total ? `格式覆盖：0 / ${total} 张表声明格式` : '格式覆盖：未采集',
      evidence: null,
    };
  }
  const format = formats.length === 1 ? formats[0] : null;
  return {
    declared,
    total,
    format,
    text: format
      ? `格式覆盖：${declared} / ${total} 张表声明为 ${format}`
      : `格式覆盖：${declared} / ${total} 张表 · ${formats.length} 种声明格式`,
    evidence: aggregateFormatEvidence(declaredAssets),
  };
}
