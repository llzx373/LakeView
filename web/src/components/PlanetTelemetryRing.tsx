import { TriangleAlert } from 'lucide-react';
import type { Service } from '../types';
import type { PlanetTelemetry } from '../telemetry';
import { formatEventRate, getCircularSeriesPath, getLatestRingPoint, getServiceLoad, ringAmplitude } from '../telemetry';
import { cx } from '../utils';
import ServiceLogo from './ServiceLogo';

export default function PlanetTelemetryRing({ service, telemetry, scaleMax, windowSeconds, alertCount = 0, compact = false }: { service: Service; telemetry: PlanetTelemetry; scaleMax: number; windowSeconds: number; alertCount?: number; compact?: boolean }) {
  const capacity = Math.max(1, Math.round(windowSeconds / 2));
  const load = getServiceLoad(service);
  const readPath = getCircularSeriesPath(telemetry.samples, 'read', scaleMax, capacity, 82, ringAmplitude, 1);
  const writePath = getCircularSeriesPath(telemetry.samples, 'write', scaleMax, capacity, 66, ringAmplitude, -1);
  const readPoint = getLatestRingPoint(telemetry.samples, 'read', scaleMax, capacity, 82, ringAmplitude, 1);
  const writePoint = getLatestRingPoint(telemetry.samples, 'write', scaleMax, capacity, 66, ringAmplitude, -1);
  return <div className={cx('planet-telemetry-ring', compact && 'compact', `load-${load.band}`)} style={{ '--load-color': load.color } as React.CSSProperties} role="img" aria-label={`${service.name}，${load.label}，读取 ${formatEventRate(telemetry.read)}，写入 ${formatEventRate(telemetry.write)}，${alertCount} 个活动异常`}>
    <svg viewBox="0 0 200 200" aria-hidden="true">
      <g transform="translate(100 100)">
        <circle r="94" className="telemetry-boundary" />
        {Array.from({ length: 60 }, (_, index) => {
          const angle = index / 60 * Math.PI * 2;
          const inner = index % 5 === 0 ? 91 : 93;
          return <line key={index} className="telemetry-tick" x1={Math.cos(angle) * inner} y1={Math.sin(angle) * inner} x2={Math.cos(angle) * 96} y2={Math.sin(angle) * 96} />;
        })}
        <circle r="82" className={cx('telemetry-track read', telemetry.read === null && 'unavailable')} />
        <circle r="66" className={cx('telemetry-track write', telemetry.write === null && 'unavailable')} />
        <circle r="53" className="telemetry-core-track" />
        {readPath && <path d={readPath} className="telemetry-series read" />}
        {writePath && <path d={writePath} className="telemetry-series write" />}
        {readPoint && <g transform={`translate(${readPoint.x} ${readPoint.y})`}><circle r="4.2" className="telemetry-latest-halo read" /><circle r="2" className="telemetry-latest read" /></g>}
        {writePoint && <g transform={`translate(${writePoint.x} ${writePoint.y})`}><circle r="4.2" className="telemetry-latest-halo write" /><circle r="2" className="telemetry-latest write" /></g>}
        <path d="M0,-99 L-3,-94 L3,-94 Z" className="telemetry-now-marker" />
      </g>
    </svg>
    <span className="telemetry-ring-now">NOW</span>
    <span className="telemetry-ring-center"><ServiceLogo serviceId={service.id} size={compact ? 27 : 39} /><strong>{service.status === 'offline' ? 'OFF' : `${load.value}%`}</strong><small>{service.status === 'offline' ? 'NO SIGNAL' : `${load.dominant} LOAD`}</small></span>
    {alertCount > 0 && <span className={cx('telemetry-alert-badge', alertCount > 0 && 'active')}><TriangleAlert size={11} />{alertCount}</span>}
    <span className="telemetry-ring-window">{windowSeconds === 60 ? '60S' : '5MIN'} · {Math.min(telemetry.samples.length, capacity)}/{capacity}</span>
  </div>;
}
