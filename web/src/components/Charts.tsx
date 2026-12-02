import { useId, useMemo, useState } from 'react';
import { getChartSampleLabel, getChartSummary, moveChartIndex } from '../chartAccessibility';

export function Sparkline({ values, color = '#70f5d2' }: { values: number[]; color?: string }) {
  const id = useId().replaceAll(':', '');
  const points = useMemo(() => toPoints(values, 110, 34, 3), [values]);
  return (
    <svg className="sparkline" viewBox="0 0 110 38" aria-hidden="true">
      <defs>
        <linearGradient id={id} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor={color} stopOpacity=".25" />
          <stop offset="1" stopColor={color} stopOpacity="0" />
        </linearGradient>
      </defs>
      <path d={`${points} L107,38 L3,38 Z`} fill={`url(#${id})`} stroke="none" />
      <path d={points} fill="none" stroke={color} strokeWidth="1.7" vectorEffect="non-scaling-stroke" />
    </svg>
  );
}

function toPoints(values: number[], width: number, height: number, pad: number, domain?: { min: number; max: number }) {
  if (!values.length) return '';
  const min = domain?.min ?? Math.min(...values) * 0.9;
  const max = domain?.max ?? Math.max(...values) * 1.04;
  return values.map((value, index) => {
    const x = pad + index * ((width - pad * 2) / Math.max(1, values.length - 1));
    const y = pad + (1 - (value - min) / Math.max(1, max - min)) * (height - pad * 2);
    return `${index === 0 ? 'M' : 'L'}${x.toFixed(2)},${y.toFixed(2)}`;
  }).join(' ');
}

export function AreaChart({ values, secondary, labels, unit = 'K evt/s' }: { values: number[]; secondary?: number[]; labels?: string[]; unit?: string }) {
  const id = useId().replaceAll(':', '');
  const [hover, setHover] = useState<number | null>(null);
  const width = 760;
  const height = 190;
  const pad = 12;
  const domain = useMemo(() => {
    const all = secondary ? [...values, ...secondary] : values;
    return { min: Math.min(...all) * 0.9, max: Math.max(...all) * 1.04 };
  }, [values, secondary]);
  const line = useMemo(() => toPoints(values, width, height, pad, domain), [values, domain]);
  const line2 = useMemo(() => secondary ? toPoints(secondary, width, height, pad, domain) : '', [secondary, domain]);
  const xFor = (index: number) => pad + index * ((width - pad * 2) / Math.max(1, values.length - 1));
  const yFor = (value: number) => pad + (1 - (value - domain.min) / Math.max(1, domain.max - domain.min)) * (height - pad * 2);
  const active = hover === null ? null : values[hover];
  const activeLabel = hover === null ? undefined : getChartSampleLabel(labels, hover, values.length);
  const summary = getChartSummary(values, unit, hover, activeLabel);
  return (
    <div className="area-chart-container">
      <div className="area-chart">
      <svg viewBox={`0 0 ${width} ${height + 22}`} preserveAspectRatio="none" role="img" aria-label={summary} tabIndex={0}
        onFocus={() => setHover(values.length ? values.length - 1 : null)}
        onBlur={() => setHover(null)}
        onKeyDown={(event) => {
          const next = moveChartIndex(event.key, hover, values.length);
          if (next === null) return;
          event.preventDefault();
          setHover(next);
        }}
        onPointerLeave={() => setHover(null)}
        onPointerMove={(event) => {
          const rect = event.currentTarget.getBoundingClientRect();
          const ratio = Math.max(0, Math.min(1, (event.clientX - rect.left) / rect.width));
          setHover(Math.round(ratio * (values.length - 1)));
        }}>
        <defs>
          <linearGradient id={`${id}-fill`} x1="0" y1="0" x2="0" y2="1">
            <stop offset="0" stopColor="var(--chart-fill, #55e7d0)" stopOpacity=".23" />
            <stop offset=".75" stopColor="var(--chart-fill, #55e7d0)" stopOpacity=".025" />
            <stop offset="1" stopColor="var(--chart-fill, #55e7d0)" stopOpacity="0" />
          </linearGradient>
          <linearGradient id={`${id}-stroke`} x1="0" y1="0" x2="1" y2="0">
            <stop stopColor="var(--chart-start, #4c9fff)" /><stop offset=".55" stopColor="var(--chart-middle, #64f5d4)" /><stop offset="1" stopColor="var(--chart-end, #b5ffe9)" />
          </linearGradient>
          <filter id={`${id}-glow`}><feGaussianBlur stdDeviation="3" result="blur" /><feMerge><feMergeNode in="blur" /><feMergeNode in="SourceGraphic" /></feMerge></filter>
        </defs>
        {[0.15, 0.4, 0.65, 0.9].map((ratio) => <line key={ratio} x1="0" x2={width} y1={height * ratio} y2={height * ratio} className="chart-grid" />)}
        <path d={`${line} L${width - pad},${height} L${pad},${height} Z`} fill={`url(#${id}-fill)`} />
        {secondary && <path d={line2} fill="none" stroke="#78859c" strokeOpacity=".45" strokeWidth="1" strokeDasharray="4 6" vectorEffect="non-scaling-stroke" />}
        <path d={line} fill="none" stroke={`url(#${id}-stroke)`} strokeWidth="2" vectorEffect="non-scaling-stroke" filter={`url(#${id}-glow)`} />
        {hover !== null && <g>
          <line x1={xFor(hover)} x2={xFor(hover)} y1="4" y2={height} stroke="var(--chart-hover, #83f8df)" strokeOpacity=".35" strokeDasharray="3 4" />
          <circle cx={xFor(hover)} cy={yFor(values[hover])} r="8" fill="var(--chart-hover, #66f5d6)" opacity=".12" />
          <circle cx={xFor(hover)} cy={yFor(values[hover])} r="3" fill="var(--chart-hover, #b6ffee)" stroke="var(--panel-raised, #0a2222)" strokeWidth="1.5" />
        </g>}
        {(labels ?? ['10:00', '10:15', '10:30', '10:45']).map((label, index, all) => <text key={label} x={index * (width / (all.length - 1))} y={height + 19} textAnchor={index === 0 ? 'start' : index === all.length - 1 ? 'end' : 'middle'} className="chart-label">{label}</text>)}
      </svg>
      {hover !== null && active !== null && <div className="chart-tooltip" style={{ left: `${Math.max(12, Math.min(84, hover / Math.max(1, values.length - 1) * 100))}%`, top: `${Math.max(0, yFor(active) / (height + 22) * 100 - 8)}%` }}>
        <span>{activeLabel}</span>
        <strong>{active.toFixed(1)} <small>{unit}</small></strong>
      </div>}
      </div>
      <details className="chart-data-details">
        <summary>查看数据表</summary>
        <div><table aria-label="趋势图数据表"><thead><tr><th>时间</th><th>数值 ({unit})</th>{secondary && <th>基线 ({unit})</th>}</tr></thead><tbody>{values.map((value, index) => <tr key={index}><td>{getChartSampleLabel(labels, index, values.length)}</td><td>{value.toFixed(1)}</td>{secondary && <td>{secondary[index]?.toFixed(1) ?? 'N/A'}</td>}</tr>)}</tbody></table></div>
      </details>
    </div>
  );
}

export function RadialGauge({ value, label, sublabel }: { value: number; label: string; sublabel: string }) {
  const radius = 49;
  const circumference = Math.PI * 1.5 * radius;
  return (
    <div className="radial-gauge">
      <svg viewBox="0 0 128 128">
        <defs><linearGradient id="gauge-color" x1="0" y1="0" x2="1" y2="1"><stop stopColor="var(--gauge-start, #68f6d5)" /><stop offset="1" stopColor="var(--gauge-end, #51a8ff)" /></linearGradient></defs>
        <circle cx="64" cy="64" r={radius} fill="none" stroke="var(--chart-track, #1c2b33)" strokeWidth="5" strokeDasharray={`${circumference} 1000`} transform="rotate(135 64 64)" />
        <circle cx="64" cy="64" r={radius} fill="none" stroke="url(#gauge-color)" strokeWidth="5" strokeLinecap="round" strokeDasharray={`${circumference * value / 100} 1000`} transform="rotate(135 64 64)" className="gauge-progress" />
        <circle cx="64" cy="64" r="39" fill="none" stroke="var(--chart-track, #14232a)" strokeWidth="1" strokeDasharray="2 5" />
      </svg>
      <div className="gauge-copy"><strong>{label}</strong><span>{sublabel}</span></div>
    </div>
  );
}
