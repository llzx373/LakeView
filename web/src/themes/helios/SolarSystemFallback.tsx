import { TriangleAlert } from 'lucide-react';
import type { Service } from '../../types';
import type { PlanetTraffic } from '../../resources';
import { getClusterNodes } from '../../resources';
import type { OperationalAlert, PlanetTelemetry } from '../../telemetry';
import { formatEventRate, getServiceLoad } from '../../telemetry';
import PlanetStatusRing from '../../components/PlanetStatusRing';
import PlanetTelemetryChart from '../../components/PlanetTelemetryChart';
import { cx } from '../../utils';

interface SolarSystemFallbackProps {
  services: Service[];
  ingestThroughput: number;
  telemetry: PlanetTelemetry[];
  telemetryScale: number;
  windowSeconds: number;
  traffic: PlanetTraffic[];
  alerts: OperationalAlert[];
  selectedId: string | null;
  paused: boolean;
  onSelect: (id: string) => void;
  onHome: () => void;
}

export default function SolarSystemFallback({ services, ingestThroughput, telemetry, telemetryScale, windowSeconds, traffic, alerts, selectedId, paused, onSelect, onHome }: SolarSystemFallbackProps) {
  const healthy = services.filter((service) => service.status === 'healthy').length;
  return <div className={cx('solar-fallback', paused && 'is-paused')} aria-label="二维太阳系集群视图">
    <div className="fallback-orbit orbit-one" /><div className="fallback-orbit orbit-two" /><div className="fallback-orbit orbit-three" />
    <button className="fallback-core" onClick={onHome} aria-label="返回太阳系全景">
      <span>LAKE CORE</span>
      <strong>{formatEventRate(ingestThroughput, false)}<small>evt/s</small></strong>
      <div><span><small>集群健康</small><b>{healthy}/{services.length}</b></span><span><small>活动异常</small><b className={alerts.length ? 'has-alerts' : ''}>{alerts.length}</b></span><span><small>在线节点</small><b>{services.reduce((sum, service) => sum + service.healthyNodes, 0)}/{services.reduce((sum, service) => sum + service.nodes, 0)}</b></span></div>
    </button>
    <div className="fallback-planets">
      {services.map((service) => {
        const current = telemetry.find((item) => item.id === service.id);
        const visitors = traffic.find((item) => item.id === service.id);
        const serviceAlerts = alerts.filter((alert) => alert.serviceIds.includes(service.id));
        const load = getServiceLoad(service);
        if (!current) return null;
        const externalRate = (visitors?.inboundThroughput ?? 0) + (visitors?.outboundThroughput ?? 0);
        return <button key={service.id} className={cx('fallback-planet', service.id, selectedId === service.id && 'selected', serviceAlerts.length > 0 && 'has-alert')} style={{ '--load-color': load.color } as React.CSSProperties} onClick={() => onSelect(service.id)} aria-label={`展开 ${service.name}，${load.label}，${serviceAlerts.length} 个活动异常`}>
          <span className="fallback-planet-visual">
            <span className="fallback-satellites" aria-hidden="true">{getClusterNodes(service).map((node, index, nodes) => <i key={node.id} className={cx(!node.online && 'offline')} style={{ '--node-angle': `${index / Math.max(1, nodes.length) * 360}deg` } as React.CSSProperties} />)}</span>
            <PlanetStatusRing service={service} alertCount={serviceAlerts.length} compact />
          </span>
          <span className="fallback-planet-copy"><strong>{service.name}</strong><small>{service.healthyNodes}/{service.nodes} 节点 · {service.status.toUpperCase()}</small><b>{load.label}</b><small>{externalRate > 0 ? `EXT ↓${formatEventRate(visitors?.inboundThroughput ?? 0, false)} ↑${formatEventRate(visitors?.outboundThroughput ?? 0, false)} · 抽样` : 'EXT · 无直接外部流量'}</small>{serviceAlerts.length > 0 && <small className="fallback-alert-copy"><TriangleAlert size={10} />{serviceAlerts[0].title}</small>}</span>
          <span className="fallback-planet-performance"><PlanetTelemetryChart telemetry={current} scaleMax={telemetryScale} windowSeconds={windowSeconds} variant="compact" /></span>
        </button>;
      })}
    </div>
  </div>;
}
