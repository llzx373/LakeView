import { ArrowRight, ArrowUpRight, Box, CheckCircle2, ChevronLeft, Circle, Cpu, ExternalLink, MemoryStick, Radio, Server, Waves, X, Zap } from 'lucide-react';
import type { PageKey, Pipeline, Service } from '../../types';
import { getClusterNodes } from '../../resources';
import { cx, formatNumber } from '../../utils';

const statusLabels = { healthy: '健康运行', degraded: '部分降级', offline: '等待接入' };

export default function ClusterInspector({ service, pipelines, onClose, onNavigate }: { service: Service; pipelines: Pipeline[]; onClose: () => void; onNavigate: (page: PageKey) => void }) {
  const nodes = getClusterNodes(service);
  const Icon = service.id === 'flink' ? Waves : service.id === 'starrocks' ? Zap : Box;
  return <aside className="cluster-inspector" aria-label={`${service.name} 集群详情`}>
    <header><button className="cluster-back" onClick={onClose}><ChevronLeft size={15} />太阳系</button><span>CLUSTER FOCUS</span><button className="cluster-close" onClick={onClose} aria-label="关闭集群详情"><X size={17} /></button></header>
    <div className="cluster-identity">
      <span className={cx('cluster-identity-icon', service.id)}><Icon size={25} /></span>
      <div><span>{service.role}</span><h2>{service.name}</h2><small>VERSION {service.version}</small></div>
      <span className={cx('cluster-state', service.status)}><i />{statusLabels[service.status]}</span>
    </div>
    <p className="cluster-description">{service.description}</p>
    <div className="cluster-metrics">
      <div><Cpu size={15} /><span>集群 CPU</span><strong>{service.cpu}<small>%</small></strong></div>
      <div><MemoryStick size={15} /><span>集群内存</span><strong>{service.memory}<small>%</small></strong></div>
      <div><Radio size={15} /><span>响应延迟</span><strong>{service.latency}<small>ms</small></strong></div>
    </div>
    <section className="cluster-section">
      <div className="cluster-section-title"><span>节点卫星</span><small>{service.healthyNodes} / {service.nodes} ONLINE</small></div>
      <div className="cluster-node-list">
        {nodes.map((node) => <div key={node.id}><span className={cx('cluster-node-icon', !node.online && 'offline')}><Server size={15} /><i /></span><span><strong>{node.name}</strong><small>{node.role} · Podman</small></span><b className={node.online ? 'online' : 'offline'}>{node.online ? 'ONLINE' : 'OFFLINE'}</b></div>)}
        {!nodes.length && <div className="cluster-no-nodes"><Circle size={14} />尚未发现运行节点</div>}
      </div>
    </section>
    <section className="cluster-section cluster-links">
      <div className="cluster-section-title"><span>相关数据链路</span><small>{pipelines.length} ROUTES</small></div>
      {pipelines.slice(0, 3).map((pipeline) => <button key={pipeline.id} onClick={() => onNavigate('pipelines')}><span className={cx('pipeline-link-dot', pipeline.status)} /><span><strong>{pipeline.name}</strong><small>{pipeline.source} → {pipeline.target}</small></span><b>{formatNumber(pipeline.throughput)}<small> evt/s</small></b></button>)}
      {!pipelines.length && <p>当前没有可确认的关联链路</p>}
    </section>
    <div className="cluster-endpoint"><span>SERVICE ENDPOINT</span><code>{service.endpoint}</code><small><CheckCircle2 size={12} />由控制面持续探测</small></div>
    <footer>
      {service.url && <a href={service.url} target="_blank" rel="noreferrer" className="cluster-console-link">原生控制台<ExternalLink size={14} /></a>}
      <button onClick={() => onNavigate('infrastructure')}>运行节点<ArrowUpRight size={14} /></button>
      <button className="cluster-return" onClick={onClose}>返回太阳系<ArrowRight size={14} /></button>
    </footer>
  </aside>;
}
