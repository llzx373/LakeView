import { Box, Waves, Zap } from 'lucide-react';
import type { Metric, Service } from '../../types';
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

export default function SolarSystemFallback({ services, metrics, selectedId, onSelect, onHome }: { services: Service[]; metrics: Metric[]; selectedId: string | null; onSelect: (id: string) => void; onHome: () => void }) {
  return <div className="solar-fallback" aria-label="二维太阳系集群视图">
    <div className="fallback-orbit orbit-one" /><div className="fallback-orbit orbit-two" /><div className="fallback-orbit orbit-three" />
    <button className="fallback-core" onClick={onHome} aria-label="点击太阳返回太阳系全景">
      <span>LAKE CORE</span>
      <strong>{metrics[0]?.value ?? '—'}<small>{metrics[0]?.unit}</small></strong>
      <div>{metrics.slice(1, 4).map((metric) => <span key={metric.id}><small>{metric.label}</small><b>{metric.value} {metric.unit}</b></span>)}</div>
    </button>
    {services.map((service, index) => {
      const identity = identities[service.id as keyof typeof identities] ?? identities.flink;
      const Icon = identity.icon;
      return <button key={service.id} style={positions[index % positions.length]} className={cx('fallback-planet', identity.className, selectedId === service.id && 'selected')} onClick={() => onSelect(service.id)} aria-label={`展开 ${service.name} 集群`}>
        <span className="fallback-planet-sphere"><Icon size={22} /></span>
        <span><strong>{service.name}</strong><small>{service.healthyNodes} / {service.nodes} 节点在线</small></span>
        <i className={service.status} />
      </button>;
    })}
  </div>;
}
