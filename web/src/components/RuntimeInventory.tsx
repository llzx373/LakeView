import { ArrowUpRight, CircleCheck, CircleOff, Server } from 'lucide-react';
import type { Pipeline, Service } from '../types';
import { getClusterNodes, getRelatedPipelines } from '../resources';
import { getServiceLoad } from '../telemetry';
import { cx, formatNumber } from '../utils';
import ServiceLogo from './ServiceLogo';

const statusLabels = { healthy: '健康', degraded: '降级', offline: '离线' };

export default function RuntimeInventory({ services, pipelines, selectedServiceId, selectedNodeId, onSelectService, onSelectNode }: {
  services: Service[];
  pipelines: Pipeline[];
  selectedServiceId?: string | null;
  selectedNodeId?: string | null;
  onSelectService: (service: Service) => void;
  onSelectNode?: (serviceId: string, nodeId: string) => void;
}) {
  return <section className="runtime-inventory" aria-label="运行资源清单">
    <header className="runtime-inventory-heading"><div><span>RUNTIME INVENTORY / REAL SERVICE HEALTH</span><h2>运行资源清单</h2><p>集群指标与节点身份分开呈现；节点级 CPU、内存和延迟未接入。</p></div><div><span>{services.length} CLUSTERS</span><strong>{services.reduce((sum, service) => sum + service.healthyNodes, 0)} / {services.reduce((sum, service) => sum + service.nodes, 0)}<small> 节点在线</small></strong></div></header>
    <div className="runtime-inventory-scroll">
      <table className="runtime-inventory-table">
        <thead><tr><th>运行集群</th><th>状态</th><th>综合负载</th><th>集群资源</th><th>实际节点</th><th>关联链路</th><th>操作</th></tr></thead>
        <tbody>{services.map((service) => {
          const nodes = getClusterNodes(service);
          const related = getRelatedPipelines(service, pipelines);
          const running = related.filter((pipeline) => pipeline.status === 'running');
          const failed = related.filter((pipeline) => pipeline.status === 'failed');
          const load = getServiceLoad(service);
          return <tr key={service.id} className={cx(selectedServiceId === service.id && 'selected')} style={{ '--runtime-load': load.color } as React.CSSProperties}>
            <td data-label="运行集群"><button className="runtime-cluster" onClick={() => onSelectService(service)} aria-pressed={selectedServiceId === service.id}><ServiceLogo serviceId={service.id} size={24} /><span><strong>{service.name}</strong><small>{service.role} · v{service.version}</small></span></button></td>
            <td data-label="状态"><span className={cx('runtime-status', service.status)}><i />{statusLabels[service.status]}</span></td>
            <td data-label="综合负载"><div className="runtime-load"><div><strong>{load.value}<small>%</small></strong><span>{load.label}</span></div><div><i style={{ width: `${Math.min(100, load.value)}%` }} /></div></div></td>
            <td data-label="集群资源"><div className="runtime-resources"><span>CPU <strong>{formatNumber(service.cpu)}%</strong></span><span>MEM <strong>{formatNumber(service.memory)}%</strong></span><small>探测 {formatNumber(service.latency)} ms</small></div></td>
            <td data-label="实际节点"><div className="runtime-nodes"><div>{nodes.map((node) => {
              const content = <><Server size={12} /><span>{node.name}</span><small>{node.role} · {node.online ? '在线' : '离线'} · 资源未接入</small></>;
              return onSelectNode ? <button key={node.id} className={cx(node.online ? 'online' : 'offline', selectedNodeId === node.id && 'selected')} onClick={() => onSelectNode(service.id, node.id)} aria-pressed={selectedNodeId === node.id} aria-label={`${node.name}，${node.role}，${node.online ? '在线' : '离线'}，节点资源未接入`} title={`${node.name} · ${node.role}`}>{content}</button> : <span key={node.id} className={node.online ? 'online' : 'offline'} title={`${node.name} · ${node.role} · ${node.online ? '在线' : '离线'}`}>{content}</span>;
            })}</div><small>{service.healthyNodes}/{service.nodes} 在线 · 节点资源未接入</small></div></td>
            <td data-label="关联链路"><div className="runtime-routes"><strong>{running.length}<small> / {related.length}</small></strong><span>{failed.length ? `${failed.length} 条异常` : `${formatNumber(running.reduce((sum, pipeline) => sum + pipeline.throughput, 0))} evt/s`}</span></div></td>
            <td data-label="操作"><button className="runtime-inspect" onClick={() => onSelectService(service)}>{selectedServiceId === service.id ? '正在检查' : '检查集群'}<ArrowUpRight size={13} /></button></td>
          </tr>;
        })}</tbody>
      </table>
      {!services.length && <div className="runtime-inventory-empty"><CircleOff size={22} /><strong>没有运行集群</strong><span>当前快照没有可展示的真实运行服务。</span></div>}
    </div>
    <footer className="runtime-inventory-footer"><span><CircleCheck size={12} />负载 = max(CPU, MEM)，仅用于集群级比较</span><span>点击集群聚焦详情；节点只表达已知身份与在线状态</span></footer>
  </section>;
}
