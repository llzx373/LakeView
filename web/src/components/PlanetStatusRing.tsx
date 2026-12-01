import { TriangleAlert } from 'lucide-react';
import type { Service } from '../types';
import { getServiceLoad } from '../telemetry';
import { cx } from '../utils';
import ServiceLogo from './ServiceLogo';

export default function PlanetStatusRing({ service, alertCount = 0, compact = false }: { service: Service; alertCount?: number; compact?: boolean }) {
  const load = getServiceLoad(service);
  const progress = service.status === 'offline' ? 0 : load.value * .75;
  return <span className={cx('planet-status-ring', compact && 'compact', `load-${load.band}`)} style={{ '--load-color': load.color } as React.CSSProperties} role="img" aria-label={`${service.name}，${load.label}，${alertCount} 个活动异常`}>
    <svg viewBox="0 0 120 120" aria-hidden="true">
      <circle cx="60" cy="60" r="52" pathLength="100" className="status-ring-track" transform="rotate(135 60 60)" />
      <circle cx="60" cy="60" r="52" pathLength="100" className="status-ring-progress" strokeDasharray={`${progress} 100`} transform="rotate(135 60 60)" />
      <circle cx="60" cy="60" r="43" className="status-ring-core" />
      {Array.from({ length: 12 }, (_, index) => <line key={index} x1="60" y1="3" x2="60" y2={index % 3 === 0 ? '7' : '5'} className="status-ring-tick" transform={`rotate(${index * 30} 60 60)`} />)}
    </svg>
    <span className="status-ring-center"><ServiceLogo serviceId={service.id} size={compact ? 27 : 36} /><strong>{service.status === 'offline' ? 'OFF' : `${load.value}%`}</strong><small>{service.status === 'offline' ? 'NO SIGNAL' : `${load.dominant} LOAD`}</small></span>
    {alertCount > 0 && <span className="status-ring-alert"><TriangleAlert size={11} />{alertCount}</span>}
  </span>;
}
