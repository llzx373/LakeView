import { useId, useMemo, useState } from 'react';
import type { IOChannel, PlanetTelemetry } from '../telemetry';
import { formatEventRate } from '../telemetry';
import { getTelemetryAreaPath, getTelemetryLinePath, getTelemetrySampleX, getTelemetrySegments, telemetryColors } from '../telemetryChart';
import { cx } from '../utils';

interface PlanetTelemetryChartProps {
  telemetry: PlanetTelemetry;
  scaleMax: number;
  windowSeconds: number;
  variant?: 'compact' | 'detail' | 'comparison';
}

const channels: IOChannel[] = ['read', 'write'];

export default function PlanetTelemetryChart({ telemetry, scaleMax, windowSeconds, variant = 'detail' }: PlanetTelemetryChartProps) {
  const compact = variant === 'compact';
  const width = compact ? 220 : 360;
  const height = compact ? 52 : 160;
  const bounds = useMemo(() => compact
    ? { left: 3, top: 4, width: 214, height: 42 }
    : { left: 38, top: 12, width: 306, height: 118 }, [compact]);
  const baseline = bounds.top + bounds.height;
  const segments = useMemo(() => Object.fromEntries(channels.map((channel) => [channel, getTelemetrySegments(telemetry.samples, channel, scaleMax, windowSeconds, bounds)])) as Record<IOChannel, ReturnType<typeof getTelemetrySegments>>, [bounds, scaleMax, telemetry.samples, windowSeconds]);
  const [activeIndex, setActiveIndex] = useState<number | null>(null);
  const gradientId = useId().replaceAll(':', '');
  const activeSample = activeIndex === null ? null : telemetry.samples[activeIndex] ?? null;
  const activeX = activeIndex === null ? null : getTelemetrySampleX(telemetry.samples, activeIndex, windowSeconds, bounds);
  const activeTime = activeSample && Number.isFinite(Date.parse(activeSample.timestamp))
    ? new Date(activeSample.timestamp).toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false })
    : '实时采样';
  const label = `${channels.map((channel) => `${channel === 'read' ? '读取' : '写入'} ${formatEventRate(telemetry[channel])}`).join('，')}，${windowSeconds === 60 ? '60 秒' : '5 分钟'}链路推导历史`;

  const selectPointer = (clientX: number, svg: SVGSVGElement) => {
    const rect = svg.getBoundingClientRect();
    const x = (clientX - rect.left) / Math.max(1, rect.width) * width;
    let nearest = 0;
    let distance = Number.POSITIVE_INFINITY;
    telemetry.samples.forEach((_, index) => {
      const next = Math.abs(getTelemetrySampleX(telemetry.samples, index, windowSeconds, bounds) - x);
      if (next < distance) {
        nearest = index;
        distance = next;
      }
    });
    setActiveIndex(nearest);
  };

  return <span
    className={cx('planet-telemetry-chart', compact && 'compact', variant === 'comparison' && 'comparison')}
    role="img"
    aria-label={label}
    tabIndex={compact ? undefined : 0}
    onFocus={() => { if (!compact) setActiveIndex(telemetry.samples.length - 1); }}
    onBlur={() => setActiveIndex(null)}
    onKeyDown={(event) => {
      if (compact || (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight')) return;
      event.preventDefault();
      const direction = event.key === 'ArrowRight' ? 1 : -1;
      setActiveIndex((current) => Math.max(0, Math.min(telemetry.samples.length - 1, (current ?? telemetry.samples.length - 1) + direction)));
    }}
  >
    <span className="telemetry-chart-values">
      {channels.map((channel) => <span key={channel} className={cx(channel, telemetry[channel] === null && 'unavailable')}><i />{channel === 'read' ? 'R' : 'W'}<strong>{formatEventRate(telemetry[channel], false)}</strong><small>evt/s</small></span>)}
    </span>
    <svg
      viewBox={`0 0 ${width} ${height}`}
      aria-hidden="true"
      onPointerMove={(event) => { if (!compact) selectPointer(event.clientX, event.currentTarget); }}
      onPointerLeave={() => setActiveIndex(null)}
    >
      {!compact && <defs>{channels.map((channel) => <linearGradient key={channel} id={`${gradientId}-${channel}`} x1="0" y1="0" x2="0" y2="1"><stop offset="0" stopColor={telemetryColors[channel]} stopOpacity=".18" /><stop offset="1" stopColor={telemetryColors[channel]} stopOpacity="0" /></linearGradient>)}</defs>}
      {(compact ? [.5, 0] : [1, .5, 0]).map((ratio) => {
        const y = bounds.top + (1 - ratio) * bounds.height;
        return <g key={ratio}><line x1={bounds.left} x2={bounds.left + bounds.width} y1={y} y2={y} className={cx('telemetry-chart-grid', ratio === 0 && 'baseline')} />{!compact && <text x={bounds.left - 7} y={y + 3} textAnchor="end" className="telemetry-chart-axis">{formatEventRate(scaleMax * ratio, false)}</text>}</g>;
      })}
      <line x1={bounds.left + bounds.width} x2={bounds.left + bounds.width} y1={bounds.top} y2={baseline} className="telemetry-chart-now" />
      {channels.map((channel) => segments[channel].map((segment, segmentIndex) => {
        const line = getTelemetryLinePath(segment);
        const area = getTelemetryAreaPath(segment, baseline);
        const latest = segmentIndex === segments[channel].length - 1 ? segment.at(-1) : null;
        return <g key={`${channel}-${segmentIndex}`}>
          {area && <path d={area} fill={compact ? telemetryColors[channel] : `url(#${gradientId}-${channel})`} fillOpacity={compact ? .07 : 1} />}
          <path d={line} fill="none" stroke={telemetryColors[channel]} className="telemetry-chart-series" />
          {latest && <><circle cx={latest.x} cy={latest.y} r="5" fill={telemetryColors[channel]} className="telemetry-chart-latest-halo" /><circle cx={latest.x} cy={latest.y} r="2" fill={telemetryColors[channel]} className="telemetry-chart-latest" /></>}
        </g>;
      }))}
      {!compact && <>
        <text x={bounds.left} y={height - 7} className="telemetry-chart-axis">-{windowSeconds === 60 ? '60s' : '5min'}</text>
        <text x={bounds.left + bounds.width} y={height - 7} textAnchor="end" className="telemetry-chart-axis">NOW</text>
        {activeX !== null && <line x1={activeX} x2={activeX} y1={bounds.top} y2={baseline} className="telemetry-chart-cursor" />}
        {activeIndex !== null && channels.map((channel) => {
          const point = segments[channel].flat().find((item) => item.sampleIndex === activeIndex);
          return point ? <g key={channel}><circle cx={point.x} cy={point.y} r="6" fill={telemetryColors[channel]} opacity=".14" /><circle cx={point.x} cy={point.y} r="3" fill={telemetryColors[channel]} stroke="var(--telemetry-chart-surface, #fff)" strokeWidth="1.5" /></g> : null;
        })}
      </>}
    </svg>
    {compact && <span className="telemetry-chart-time"><span>-{windowSeconds === 60 ? '60s' : '5min'}</span><span>NOW</span></span>}
    {!compact && activeSample && activeX !== null && <span className="telemetry-chart-tooltip" style={{ left: `${Math.max(20, Math.min(80, activeX / width * 100))}%` }}><strong>{activeTime}</strong>{channels.map((channel) => <span key={channel} className={channel}><i />{channel === 'read' ? '读取' : '写入'}<b>{formatEventRate(activeSample[channel], false)} evt/s</b></span>)}</span>}
  </span>;
}
