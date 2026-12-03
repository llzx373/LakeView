import { useMemo, useState } from 'react';
import type { HistoryPoint, HistorySeries } from '../../types';
import {
  HISTORY_GRANULARITY_LABELS,
  breakdownHistoryPoints,
  formatHistoryTimestamp,
  type HistoryBreakdown,
} from '../../historySeries';
import { cx } from '../../utils';

/**
 * 持久历史曲线。
 *
 * 硬性要求（路线图 5.3.4 / 8.2）：
 *  - 缺口必须可视化为断点与缺口区间，绝不跨缺口连线；
 *  - 必须同时提供等价数据表，图形不是唯一信息通道（路线图 12.5）；
 *  - 键盘可逐桶移动，焦点位置有可见文本说明，不依赖 hover。
 */

const CHART_WIDTH = 760;
const CHART_HEIGHT = 200;
const CHART_PAD = 16;

export interface HistoryChartProps {
  series: HistorySeries;
}

function sortPoints(points: readonly HistoryPoint[]): HistoryPoint[] {
  return [...points].sort((left, right) => Date.parse(left.timestamp) - Date.parse(right.timestamp));
}

function describePoint(point: HistoryPoint, unit: string): string {
  if (point.gap || point.value === null || point.value === undefined) {
    return `缺口 · ${point.gapReason ?? '没有采集到样本'}`;
  }
  return `${point.value.toFixed(2)} ${unit} · 样本 ${point.samples}/${point.expectedSamples}`;
}

export function HistoryChart({ series }: HistoryChartProps) {
  const ordered = useMemo(() => sortPoints(series.points), [series.points]);
  const breakdown: HistoryBreakdown = useMemo(() => breakdownHistoryPoints(ordered, series.granularity), [ordered, series.granularity]);
  const [active, setActive] = useState<number | null>(null);

  const valuePoints = ordered.filter((point) => !point.gap && typeof point.value === 'number' && Number.isFinite(point.value));
  const domain = useMemo(() => {
    const values = valuePoints.map((point) => point.value as number);
    if (!values.length) return { min: 0, max: 1 };
    const min = Math.min(...values);
    const max = Math.max(...values);
    if (min === max) return { min: min - 1, max: max + 1 };
    const span = max - min;
    return { min: min - span * 0.12, max: max + span * 0.12 };
  }, [valuePoints]);

  const indexOf = useMemo(() => {
    const map = new Map<string, number>();
    ordered.forEach((point, index) => map.set(point.timestamp, index));
    return map;
  }, [ordered]);

  const plotWidth = CHART_WIDTH - CHART_PAD * 2;
  const plotHeight = CHART_HEIGHT - CHART_PAD * 2;
  const step = ordered.length > 1 ? plotWidth / (ordered.length - 1) : plotWidth;
  const xFor = (index: number) => (ordered.length > 1 ? CHART_PAD + index * step : CHART_PAD + plotWidth / 2);
  const yFor = (value: number) => CHART_PAD + (1 - (value - domain.min) / Math.max(1e-9, domain.max - domain.min)) * plotHeight;

  const paths = breakdown.segments.map((segment) => segment.map((point, index) => {
    const x = xFor(indexOf.get(point.timestamp) ?? 0);
    const y = yFor(point.value as number);
    return `${index === 0 ? 'M' : 'L'}${x.toFixed(2)},${y.toFixed(2)}`;
  }).join(' '));

  const gapBands = breakdown.gaps.slice(0, 40).map((gap, index) => {
    const startIndex = indexOf.get(gap.from) ?? 0;
    const endIndex = Math.min(ordered.length - 1, startIndex + Math.max(1, gap.missingBuckets) - 1);
    const left = xFor(startIndex) - step / 2;
    const right = xFor(endIndex) + step / 2;
    return { key: `${gap.from}-${index}`, left, width: Math.max(2, right - left), gap };
  });

  const tickIndices = useMemo(() => {
    if (!ordered.length) return [];
    const candidates = [0, Math.floor((ordered.length - 1) / 3), Math.floor(((ordered.length - 1) * 2) / 3), ordered.length - 1];
    return [...new Set(candidates)].filter((index) => index >= 0 && index < ordered.length);
  }, [ordered.length]);

  const activePoint = active === null ? null : ordered[active] ?? null;
  const summary = valuePoints.length
    ? `历史曲线：${series.metricLabel} · ${HISTORY_GRANULARITY_LABELS[series.granularity]}级 · ${valuePoints.length} 个数据点 · ${breakdown.gapMarkers} 个缺口标记 · 单位 ${series.unit} · 时间均为 UTC`
    : `历史曲线：${series.metricLabel} · 无可用数据点`;

  return (
    <div className="history-chart-container">
      <div className="history-chart">
        <svg
          viewBox={`0 0 ${CHART_WIDTH} ${CHART_HEIGHT + 26}`}
          preserveAspectRatio="none"
          role="img"
          aria-label={summary}
          tabIndex={0}
          onBlur={() => setActive(null)}
          onKeyDown={(event) => {
            if (!ordered.length) return;
            const current = active ?? -1;
            let next: number | null = null;
            if (event.key === 'ArrowRight') next = Math.min(ordered.length - 1, current + 1);
            else if (event.key === 'ArrowLeft') next = Math.max(0, current - 1);
            else if (event.key === 'Home') next = 0;
            else if (event.key === 'End') next = ordered.length - 1;
            else if (event.key === 'Escape') { next = null; }
            if (next === null && event.key !== 'Escape') return;
            event.preventDefault();
            setActive(next);
          }}
          onPointerLeave={() => setActive(null)}
          onPointerMove={(event) => {
            if (!ordered.length) return;
            const rect = event.currentTarget.getBoundingClientRect();
            const ratio = Math.max(0, Math.min(1, (event.clientX - rect.left) / rect.width));
            setActive(Math.round(ratio * (ordered.length - 1)));
          }}
        >
          <defs>
            <linearGradient id={`history-fill-${series.metric}-${series.granularity}`} x1="0" y1="0" x2="0" y2="1">
              <stop offset="0" stopColor="var(--chart-fill, #55e7d0)" stopOpacity=".22" />
              <stop offset="1" stopColor="var(--chart-fill, #55e7d0)" stopOpacity="0" />
            </linearGradient>
          </defs>
          {[0.2, 0.45, 0.7, 0.95].map((ratio) => (
            <line key={ratio} x1={CHART_PAD} x2={CHART_WIDTH - CHART_PAD} y1={CHART_PAD + plotHeight * ratio} y2={CHART_PAD + plotHeight * ratio} className="history-chart-grid" />
          ))}
          {gapBands.map((band) => (
            <g key={band.key}>
              <rect
                x={band.left}
                y={CHART_PAD}
                width={band.width}
                height={plotHeight}
                className="history-chart-gap-band"
              >
                <title>{`缺口 ${formatHistoryTimestamp(band.gap.from, series.granularity)} → ${formatHistoryTimestamp(band.gap.to, series.granularity)} · ${band.gap.reason}`}</title>
              </rect>
            </g>
          ))}
          {paths.map((path, index) => (
            <path key={`segment-${index}`} d={path} fill="none" className="history-chart-line" vectorEffect="non-scaling-stroke" />
          ))}
          {breakdown.segments.filter((segment) => segment.length === 1).map((segment) => {
            const point = segment[0];
            return (
              <circle
                key={`dot-${point.timestamp}`}
                cx={xFor(indexOf.get(point.timestamp) ?? 0)}
                cy={yFor(point.value as number)}
                r="3"
                className="history-chart-dot"
              >
                <title>{`${formatHistoryTimestamp(point.timestamp, series.granularity)} · ${describePoint(point, series.unit)}`}</title>
              </circle>
            );
          })}
          {active !== null && ordered[active] && (
            <g>
              <line
                x1={xFor(active)}
                x2={xFor(active)}
                y1={CHART_PAD}
                y2={CHART_PAD + plotHeight}
                className="history-chart-cursor"
              />
              {!ordered[active].gap && typeof ordered[active].value === 'number' && (
                <circle cx={xFor(active)} cy={yFor(ordered[active].value as number)} r="4" className="history-chart-cursor-dot" />
              )}
            </g>
          )}
          {tickIndices.map((index, position) => (
            <text
              key={`tick-${index}`}
              x={xFor(index)}
              y={CHART_HEIGHT + 18}
              textAnchor={position === 0 ? 'start' : position === tickIndices.length - 1 ? 'end' : 'middle'}
              className="history-chart-axis-label"
            >
              {formatHistoryTimestamp(ordered[index]?.timestamp, series.granularity)}
            </text>
          ))}
        </svg>
        {activePoint && (
          <p className="history-chart-focus" role="status">
            <strong>{formatHistoryTimestamp(activePoint.timestamp, series.granularity)}</strong>
            <span>{describePoint(activePoint, series.unit)}</span>
            {activePoint.coverage !== null && activePoint.coverage !== undefined && !activePoint.gap && (
              <small>覆盖率 {(activePoint.coverage * 100).toFixed(1)}%</small>
            )}
          </p>
        )}
      </div>

      <p className="history-chart-legend" role="note">
        <span className="history-legend-item"><i className="history-legend-line" aria-hidden="true" />数据点</span>
        <span className="history-legend-item"><i className="history-legend-gap" aria-hidden="true" />缺口区间（不连线、不插值）</span>
        <span className="history-legend-item">时间均为 UTC · 缺口 {breakdown.gaps.length} 段 / {breakdown.gapMarkers} 个桶</span>
      </p>

      <details className="history-data-details">
        <summary>查看等价数据表（{ordered.length} 行）</summary>
        <div className="history-table-scroll">
          <table className="history-table" aria-label="持久历史等价数据表">
            <caption>
              {series.metricLabel} · {HISTORY_GRANULARITY_LABELS[series.granularity]}级 · 时间均为 UTC；缺口行没有数值，状态列说明原因
            </caption>
            <thead>
              <tr>
                <th scope="col">时间桶</th>
                <th scope="col">数值（{series.unit}）</th>
                <th scope="col">样本 / 期望</th>
                <th scope="col">覆盖率</th>
                <th scope="col">最小 / 最大</th>
                <th scope="col">来源</th>
                <th scope="col">状态</th>
              </tr>
            </thead>
            <tbody>
              {ordered.map((point) => {
                const isGap = point.gap || point.value === null || point.value === undefined;
                return (
                  <tr key={point.timestamp} className={cx(isGap && 'is-gap')}>
                    <th scope="row">{formatHistoryTimestamp(point.timestamp, series.granularity)}</th>
                    <td>{isGap ? '—' : (point.value as number).toFixed(2)}</td>
                    <td>{isGap ? '0 / ' : `${point.samples} / `}{point.expectedSamples}</td>
                    <td>{isGap || point.coverage === null || point.coverage === undefined ? '—' : `${(point.coverage * 100).toFixed(1)}%`}</td>
                    <td>{isGap || point.minValue === null || point.minValue === undefined || point.maxValue === null || point.maxValue === undefined
                      ? '—'
                      : `${point.minValue.toFixed(2)} / ${point.maxValue.toFixed(2)}`}</td>
                    <td>{point.origin}</td>
                    <td>{isGap ? `缺口 · ${point.gapReason ?? '未登记原因'}` : '已采集'}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </details>
    </div>
  );
}

export default HistoryChart;
