import { Activity, ArrowDownUp, Clock3 } from 'lucide-react';
import type { DataState, EvidenceMeta, ResourceTimeline } from '../../types';
import {
  describeTimeline,
  formatWarehouseNumber,
  mergeTimelineRows,
} from '../../warehouseCapacity';
import { cx } from '../../utils';
import { DataStatePanel, EvidenceBadge, EvidenceDetail } from '../Evidence';

export const TIMELINE_RANGES = [
  { id: '24h', label: '最近 24 小时', hours: 24 },
  { id: '7d', label: '最近 7 天', hours: 24 * 7 },
  { id: '14d', label: '最近 14 天', hours: 24 * 14 },
] as const;

export type TimelineRangeId = (typeof TIMELINE_RANGES)[number]['id'];

function shortTime(at: string): string {
  const parsed = Date.parse(at);
  if (Number.isNaN(parsed)) return '—';
  const date = new Date(parsed);
  const pad = (input: number) => String(input).padStart(2, '0');
  return `${pad(date.getUTCMonth() + 1)}-${pad(date.getUTCDate())} ${pad(date.getUTCHours())}:${pad(date.getUTCMinutes())}`;
}

function timeOf(at: string): number {
  const parsed = Date.parse(at);
  return Number.isNaN(parsed) ? Number.NaN : parsed;
}

/**
 * 资源变更 × 查询性能叠加图。
 *
 * P95 延迟与平均排队时长各自按自身峰值缩放（两套纵轴），因此图形只表达趋势与事件时刻；
 * 原始数值看下方等价数据表，不能从图形反推绝对值。
 */
function TimelineOverlayChart({ timeline }: { timeline: ResourceTimeline }) {
  const width = 760;
  const height = 220;
  const padX = 48;
  const padY = 20;
  const samples = timeline.performance.filter((sample) => Number.isFinite(timeOf(sample.at)));
  const events = timeline.events.filter((event) => Number.isFinite(timeOf(event.at)));
  const parsedFrom = timeOf(timeline.from);
  const parsedTo = timeOf(timeline.to);
  const allTimes = [
    ...(Number.isFinite(parsedFrom) ? [parsedFrom] : []),
    ...(Number.isFinite(parsedTo) ? [parsedTo] : []),
    ...samples.map((sample) => timeOf(sample.at)),
    ...events.map((event) => timeOf(event.at)),
  ];
  if (!allTimes.length) {
    return <p className="warehouse-note">当前窗口没有可用于绘图的时间戳。</p>;
  }
  const start = Math.min(...allTimes);
  const end = Math.max(...allTimes);
  const span = Math.max(1, end - start);
  const maxP95 = Math.max(1, ...samples.map((sample) => sample.p95LatencyMs));
  const maxQueue = Math.max(1, ...samples.map((sample) => sample.averageQueueMs));
  const x = (time: number) => padX + ((time - start) / span) * (width - padX * 2);
  const yP95 = (value: number) => height - padY - (value / maxP95) * (height - padY * 2);
  const yQueue = (value: number) => height - padY - (value / maxQueue) * (height - padY * 2);
  const p95Path = samples.map((sample, index) => `${index === 0 ? 'M' : 'L'}${x(timeOf(sample.at)).toFixed(1)},${yP95(sample.p95LatencyMs).toFixed(1)}`).join(' ');
  const queuePath = samples.map((sample, index) => `${index === 0 ? 'M' : 'L'}${x(timeOf(sample.at)).toFixed(1)},${yQueue(sample.averageQueueMs).toFixed(1)}`).join(' ');
  const summary = `资源变更与查询性能叠加图：${events.length} 个资源事件、${samples.length} 个性能采样；P95 延迟峰值 ${formatWarehouseNumber(maxP95)} 毫秒，平均排队峰值 ${formatWarehouseNumber(maxQueue)} 毫秒。两条曲线各自按自身峰值缩放，原始数值见等价数据表。`;
  return (
    <figure className="warehouse-timeline-figure">
      <svg className="warehouse-timeline-chart" viewBox={`0 0 ${width} ${height + 34}`} role="img" aria-label={summary}>
        {[0.15, 0.4, 0.65, 0.9].map((ratio) => (
          <line key={ratio} x1={padX} x2={width - padX} y1={padY + ratio * (height - padY * 2)} y2={padY + ratio * (height - padY * 2)} className="warehouse-timeline-grid" />
        ))}
        {events.map((event) => {
          const position = x(timeOf(event.at));
          return (
            <g key={event.id} className="warehouse-timeline-event">
              <line x1={position} x2={position} y1={padY} y2={height - padY} />
              <circle cx={position} cy={padY} r={4} />
            </g>
          );
        })}
        {samples.length > 0 && (
          <>
            <path d={p95Path} className="warehouse-timeline-p95" />
            <path d={queuePath} className="warehouse-timeline-queue" />
          </>
        )}
        <text x={padX} y={height + 22} className="warehouse-timeline-axis">{shortTime(new Date(start).toISOString())}</text>
        <text x={width / 2} y={height + 22} textAnchor="middle" className="warehouse-timeline-axis">{shortTime(new Date(start + span / 2).toISOString())}</text>
        <text x={width - padX} y={height + 22} textAnchor="end" className="warehouse-timeline-axis">{shortTime(new Date(end).toISOString())}</text>
        <text x={padX - 8} y={padY + 4} textAnchor="end" className="warehouse-timeline-axis">P95 {formatWarehouseNumber(maxP95)} ms</text>
        <text x={padX - 8} y={height - padY} textAnchor="end" className="warehouse-timeline-axis">排队 {formatWarehouseNumber(maxQueue)} ms</text>
      </svg>
      <figcaption className="warehouse-timeline-legend">
        <span><i className="legend-p95" aria-hidden="true" />P95 延迟（按自身峰值缩放）</span>
        <span><i className="legend-queue" aria-hidden="true" />平均排队时长（按自身峰值缩放）</span>
        <span><i className="legend-event" aria-hidden="true" />资源变更事件</span>
      </figcaption>
    </figure>
  );
}

/** 资源与性能时间线：来源与覆盖窗口、叠加图、等价数据表。 */
export function WarehouseTimelinePanel({ timeline, state, reason, evidence, range, onRangeChange }: {
  timeline: ResourceTimeline | null;
  state: DataState;
  reason?: string;
  evidence?: EvidenceMeta;
  range: TimelineRangeId;
  onRangeChange: (range: TimelineRangeId) => void;
}) {
  const description = describeTimeline(timeline);
  const rows = mergeTimelineRows(timeline);
  const collected = state === 'collected' && timeline !== null;
  return (
    <section className="panel warehouse-block warehouse-timeline" aria-label="资源与性能时间线">
      <header className="warehouse-block-head">
        <div>
          <span>TIMELINE OVERLAY</span>
          <h2>资源与性能时间线</h2>
          <p>资源变更事件与查询 P95 延迟 / 平均排队时长叠加展示；两侧数据都带时间戳与来源证据。</p>
        </div>
        <div className="warehouse-block-meta">
          <EvidenceBadge evidence={timeline?.evidence ?? evidence} compact={false} />
          <EvidenceDetail evidence={timeline?.evidence ?? evidence} summary="时间线证据" />
        </div>
      </header>
      <div className="filter-tabs warehouse-range-switch" role="group" aria-label="时间线窗口">
        {TIMELINE_RANGES.map((item) => (
          <button
            key={item.id}
            type="button"
            className={range === item.id ? 'active' : ''}
            aria-pressed={range === item.id}
            onClick={() => onRangeChange(item.id)}
          >
            {item.label}
          </button>
        ))}
      </div>
      {!collected || !timeline ? (
        <DataStatePanel state={state} reason={reason} title="资源与性能时间线" />
      ) : (
        <>
          <p className="warehouse-block-summary"><Activity size={14} aria-hidden="true" />{description.text}</p>
          <div className="warehouse-source-grid">
            <div className={cx('warehouse-source-card', description.performanceSource.tone)}>
              <span>性能来源</span>
              <strong>{description.performanceSource.label}</strong>
              <small>{description.performanceSource.coverageText}</small>
              <em>{description.performanceSource.isRealTime ? '实时' : '非实时'}</em>
            </div>
            <div className={cx('warehouse-source-card', description.eventSource.tone)}>
              <span>事件来源</span>
              <strong>{description.eventSource.label}</strong>
              <small>{description.eventSource.coverageText}</small>
              <em>{description.eventSource.isRealTime ? '实时' : '非实时'}</em>
            </div>
          </div>
          <p className="warehouse-coverage"><Clock3 size={13} aria-hidden="true" />{description.coverageText}</p>
          <TimelineOverlayChart timeline={timeline} />
          <p className="warehouse-note"><ArrowDownUp size={13} aria-hidden="true" />{timeline.mergeNote}</p>
          <div className="warehouse-table-scroll">
            <table className="warehouse-table warehouse-timeline-table" aria-label="资源与性能叠加时间线数据表（图形等价数据表）">
              <thead>
                <tr>
                  <th scope="col">时间</th>
                  <th scope="col">类型</th>
                  <th scope="col">P95 延迟</th>
                  <th scope="col">平均排队</th>
                  <th scope="col">来源</th>
                  <th scope="col">说明</th>
                </tr>
              </thead>
              <tbody>
                {rows.length ? rows.map((row, index) => (
                  <tr key={`${row.at}-${row.kind}-${index}`} className={row.kind === 'resource-event' ? 'is-event' : 'is-sample'}>
                    <td>{row.timestamp}</td>
                    <th scope="row">{row.kindLabel}</th>
                    <td>{row.p95Text}</td>
                    <td>{row.queueText}</td>
                    <td>{row.sourceLabel}</td>
                    <td>{row.detail || row.title}</td>
                  </tr>
                )) : <tr><td colSpan={6}>当前窗口没有可展示的时间线数据。</td></tr>}
              </tbody>
            </table>
          </div>
          <p className="warehouse-note">{timeline.telemetryNote}</p>
          <p className="warehouse-note">{description.performanceSource.note}</p>
        </>
      )}
    </section>
  );
}
