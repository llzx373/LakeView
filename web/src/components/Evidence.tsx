import { CircleDashed, Database, FlaskConical, Gauge, Globe2 } from 'lucide-react';
import type { Capacity, CapacityFigure, DataState, EvidenceMeta } from '../types';
import { describeEvidence, describeOrigin, describeRetention, formatObservedAt } from '../evidence';
import { describeDataState } from '../dataState';
import { cx } from '../utils';

/** 把容量数值格式化为“12,524 MiB”；缺失时返回 null，由调用方决定显示“未声明”。 */
export function formatCapacityFigure(figure?: CapacityFigure | null): string | null {
  if (!figure || !Number.isFinite(figure.value)) return null;
  const value = Number.isInteger(figure.value) ? figure.value.toLocaleString('zh-CN') : figure.value.toFixed(2);
  return `${value} ${figure.unit ?? ''}`.trim();
}

const ORIGIN_ICONS = {
  runtime: Gauge,
  configuration: Database,
  demo: FlaskConical,
  simulation: FlaskConical,
  'local-planner': Globe2,
  unverified: CircleDashed,
} as const;

export function EvidenceBadge({ evidence, compact = true, className }: { evidence?: EvidenceMeta | null; compact?: boolean; className?: string }) {
  const origin = describeOrigin(evidence?.origin);
  const Icon = ORIGIN_ICONS[origin.tone] ?? CircleDashed;
  return (
    <span
      className={cx('evidence-badge', origin.tone, compact && 'compact', className)}
      title={describeEvidence(evidence)}
      role="img"
      aria-label={`证据来源：${origin.label}`}
    >
      <Icon size={11} aria-hidden="true" />
      <span>{compact ? origin.short : origin.label}</span>
    </span>
  );
}

export function EvidenceDetail({ evidence, now, summary = '证据详情', className }: { evidence?: EvidenceMeta | null; now?: Date; summary?: string; className?: string }) {
  const origin = describeOrigin(evidence?.origin);
  const rows: Array<[string, string]> = [
    ['来源类型', origin.label],
    ['采集来源', evidence?.source?.trim() || '未声明'],
    ['统计窗口', evidence?.window?.trim() || '未声明'],
    ['观测时间', formatObservedAt(evidence?.observedAt, now)],
    ['口径单位', evidence?.unit?.trim() || '未声明'],
    ['是否估算', evidence?.isEstimate ? '是 · 估算或推算值' : '否'],
    ['保留范围', describeRetention(evidence?.retention)],
  ];
  return (
    <details className={cx('evidence-detail', className)}>
      <summary aria-label={`${summary}：${describeEvidence(evidence, now)}`}>{summary}</summary>
      <dl className="evidence-detail-grid">
        {rows.map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}
      </dl>
    </details>
  );
}

export function DataStatePanel({ state, reason, title, className }: { state?: DataState | string | null; reason?: string; title?: string; className?: string }) {
  const description = describeDataState(state);
  return (
    <div className={cx('data-state-panel', description.tone, className)} role="note" aria-label={`${title ?? '数据状态'}：${description.label}`}>
      <span className="data-state-label"><i aria-hidden="true" />{description.label}</span>
      {description.hint && <p>{description.hint}</p>}
      {reason && <small>{reason}</small>}
    </div>
  );
}

interface CapacityRow {
  key: 'configured' | 'observed' | 'used' | 'simulated' | 'available';
  label: string;
  figure: CapacityFigure | null;
  missing: string;
}

export function CapacitySplit({ capacity, title = '集群容量口径', note, observedMissingNote = '未连接 Podman 采集器', now, className, compact = false }: {
  capacity?: Capacity | null;
  title?: string;
  note?: string;
  observedMissingNote?: string;
  now?: Date;
  className?: string;
  compact?: boolean;
}) {
  const rows: CapacityRow[] = [
    { key: 'configured', label: '配置', figure: capacity?.configured ?? null, missing: '未声明' },
    { key: 'observed', label: '观测', figure: capacity?.observed ?? null, missing: '未采集' },
    { key: 'simulated', label: '模拟', figure: capacity?.simulated ?? null, missing: '未启用' },
  ];
  if (capacity?.used) rows.push({ key: 'used', label: '已用', figure: capacity.used, missing: '未采集' });
  if (capacity?.available) rows.push({ key: 'available', label: '可用', figure: capacity.available, missing: '未采集' });
  const described = rows.filter((row) => row.figure);
  return (
    <section className={cx('capacity-split', compact && 'compact', className)} aria-label={title}>
      <header className="capacity-split-head"><span>{title}</span>{note && <small>{note}</small>}</header>
      <dl className="capacity-split-list">
        {rows.map((row) => <div key={row.key} className={cx('capacity-row', row.key, !row.figure && 'is-missing')}>
          <dt>{row.label}</dt>
          <dd>
            {row.figure
              ? <><strong>{formatCapacityFigure(row.figure)}</strong><EvidenceBadge evidence={row.figure.evidence} /></>
              : <span className="capacity-missing">{row.missing}</span>}
          </dd>
        </div>)}
      </dl>
      {!capacity?.observed && <DataStatePanel className="capacity-state" state="not-connected" title="观测容量" reason={observedMissingNote} />}
      {!compact && <details className="capacity-evidence">
        <summary>容量口径与来源</summary>
        <ul>
          {described.length
            ? described.map((row) => <li key={row.key}><span>{row.label}</span><EvidenceDetail evidence={row.figure?.evidence} now={now} summary="证据" /></li>)
            : <li><span>暂无可用口径</span></li>}
        </ul>
      </details>}
    </section>
  );
}
