import { Box, Waves, Zap } from 'lucide-react';
import type { Metric, Service } from '../../types';
import type { PlanetActivity, PlanetTraffic } from '../../resources';
import { cx } from '../../utils';

const positions = [
  { left: '13%', top: '22%' },
  { right: '11%', top: '20%' },
  { left: '16%', bottom: '12%' },
];

const identities = {
  flink: { className: 'flink', icon: Waves },
  starrocks: { className: 'starrocks', icon: Zap },
  rustfs: { className: 'rustfs', icon: Box },
};

export default function SolarSystemFallback({ services, metrics, activities, traffic, selectedId, onSelect, onHome }: { services: Service[]; metrics: Metric[]; activities: PlanetActivity[]; traffic: PlanetTraffic[]; selectedId: string | null; onSelect: (id: string) => void; onHome: () => void }) {
  return <div className="solar-fallback" aria-label="二维太阳系集群视图">
    <div className="fallback-orbit orbit-one" /><div className="fallback-orbit orbit-two" /><div className="fallback-orbit orbit-three" />
    <button className="fallback-core" onClick={onHome} aria-label="点击太阳返回太阳系全景">
      <span>LAKE CORE</span>
      <strong>{metrics[0]?.value ?? '—'}<small>{metrics[0]?.unit}</small></strong>
      <div>{metrics.slice(1, 4).map((metric) => <span key={metric.id}><small>{metric.label}</small><b>{metric.value} {metric.unit}</b></span>)}</div>
    </button>
    {services.map((service, index) => {
      const identity = identities[service.id as keyof typeof identities] ?? identities.flink;
      const activity = activities.find((item) => item.id === service.id);
      const visitors = traffic.find((item) => item.id === service.id);
      const Icon = identity.icon;
      return <button key={service.id} style={positions[index % positions.length]} className={cx('fallback-planet', identity.className, selectedId === service.id && 'selected')} onClick={() => onSelect(service.id)} aria-label={`展开 ${service.name} 集群`}>
        <span className="fallback-planet-sphere"><Icon size={22} /><span className="fallback-activity-bars" aria-hidden="true">{Array.from({ length: 5 }, (_, bar) => <i key={bar} style={{ height: `${18 + (activity?.intensity ?? 0) * (28 + (bar % 3) * 18)}%`, animationDelay: `${bar * -.2}s` }} />)}</span></span>
        <span><strong>{service.name}</strong><small>{service.healthyNodes} / {service.nodes} 节点在线</small><small>{activity?.count ?? 0} {activity?.label ?? '活动'} · 1s</small><small>外部访客 ↓{visitors?.inboundVisits ?? 0} ↑{visitors?.outboundVisits ?? 0}</small></span>
        <i className={service.status} />
      </button>;
    })}
  </div>;
}
