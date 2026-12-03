import type { EvidenceMeta, EvidenceOrigin } from './types';

/** 证据来源的视觉语气，与 styles.css 中的 `.evidence-badge.<tone>` 对应。 */
export type EvidenceTone = 'runtime' | 'configuration' | 'demo' | 'simulation' | 'local-planner' | 'unverified';

export interface OriginDescription {
  origin: EvidenceOrigin;
  /** 中文标签，用于详情与可访问名称。 */
  label: string;
  /** 芯片缩写，技术缩写保留英文。 */
  short: string;
  tone: EvidenceTone;
}

const UNKNOWN_ORIGIN: OriginDescription = {
  origin: 'unknown',
  label: '来源未标注',
  short: 'UNKNOWN',
  tone: 'unverified',
};

const ORIGINS: Record<Exclude<EvidenceOrigin, 'unknown'>, OriginDescription> = {
  runtime: { origin: 'runtime', label: 'RUNTIME · 运行时采集', short: 'RUNTIME', tone: 'runtime' },
  configuration: { origin: 'configuration', label: 'CONFIG · 部署定义', short: 'CONFIG', tone: 'configuration' },
  demo: { origin: 'demo', label: 'DEMO · 演示数据', short: 'DEMO', tone: 'demo' },
  simulation: { origin: 'simulation', label: 'SIMULATION · 模拟数据', short: 'SIMULATION', tone: 'simulation' },
  'local-planner': { origin: 'local-planner', label: 'LOCAL · 本地规则规划', short: 'LOCAL', tone: 'local-planner' },
};

/** 把来源枚举翻译成中文标签与视觉语气；缺失或非法值统一按“来源未标注”处理。 */
export function describeOrigin(origin?: EvidenceOrigin | string | null): OriginDescription {
  if (!origin) return UNKNOWN_ORIGIN;
  return ORIGINS[origin as Exclude<EvidenceOrigin, 'unknown'>] ?? UNKNOWN_ORIGIN;
}

/** 相对时间展示；未观测、空值与非法时间必须显式说明，不能伪装成“刚刚”。 */
export function formatObservedAt(value?: string | null, now: Date = new Date()): string {
  if (!value) return '未观测';
  const observed = Date.parse(value);
  if (Number.isNaN(observed)) return '观测时间无法解析';
  const delta = now.getTime() - observed;
  if (delta < -5000) return '观测时间晚于当前时钟';
  if (delta <= 5000) return '刚刚';
  const seconds = Math.round(delta / 1000);
  if (seconds < 60) return `${seconds} 秒前`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes} 分钟前`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours} 小时前`;
  return `${Math.floor(hours / 24)} 天前`;
}

/** 保留期限；未声明时明确说明，而不是留空。 */
export function describeRetention(retention?: string | null): string {
  const trimmed = retention?.trim();
  return trimmed ? trimmed : '未声明保留范围';
}

/** 一行可读的证据摘要，用于 title / aria-label / 详情标题。 */
export function describeEvidence(meta?: EvidenceMeta | null, now: Date = new Date()): string {
  if (!meta) return '未提供证据元数据';
  const parts = [
    describeOrigin(meta.origin).label,
    `来源 ${meta.source?.trim() || '未声明'}`,
    `窗口 ${meta.window?.trim() || '未声明'}`,
    `观测 ${formatObservedAt(meta.observedAt, now)}`,
  ];
  if (meta.isEstimate) parts.push('估算值');
  if (meta.retention?.trim()) parts.push(`保留 ${meta.retention.trim()}`);
  return parts.join(' · ');
}

/** 证据的整体语气；没有任何证据时按“待补充”展示。 */
export function evidenceToneOf(meta?: EvidenceMeta | null): EvidenceTone {
  return describeOrigin(meta?.origin).tone;
}
