import { Activity, ArrowDownToLine, ArrowRight, ArrowUpFromLine, ArrowUpRight, CheckCircle2, ChevronLeft, Circle, Cpu, ExternalLink, MemoryStick, Radio, Server, TriangleAlert, X } from 'lucide-react';
import type { PageKey, Pipeline, Service } from '../../types';
import { getClusterNodes } from '../../resources';
import type { OperationalAlert, PlanetTelemetry } from '../../telemetry';
import { formatEventRate, getServiceLoad } from '../../telemetry';
import PlanetTelemetryRing from '../../components/PlanetTelemetryRing';
import ServiceLogo from '../../components/ServiceLogo';
import { cx, formatNumber } from '../../utils';

const statusLabels = { healthy: '健康运行', degraded: '部分降级', offline: '等待接入' };

interface ClusterInspectorProps {
  service: Service;
  pipelines: Pipeline[];
  telemetry: PlanetTelemetry;
  telemetryScale: number;
  windowSeconds: number;
  onWindowChange: (seconds: number) => void;
  alerts: OperationalAlert[];
  onClose: () => void;
  onNavigate: (page: PageKey) => void;
}

export default function ClusterInspector({ service, pipelines, telemetry, telemetryScale, windowSeconds, onWindowChange, alerts, onClose, onNavigate }: ClusterInspectorProps) {
  const nodes = getClusterNodes(service);
  const load = getServiceLoad(service);
  const capability = service.id === 'flink'
    ? `反压与 Checkpoint 时长未接入 · 最近状态 ${pipelines[0]?.checkpoint ?? 'N/A'}`
    : service.id === 'starrocks'
      ? '查询 P95 与活跃查询数未接入 · 查询事件不作为 QPS'
      : '容量水位与磁盘健康未接入 · 存储总量不代表容量压力';
  return <aside className="cluster-inspector" aria-label={`${service.name} 集群详情`}>
    <header><button className="cluster-back" onClick={onClose}><ChevronLeft size={15} />太阳系</button><span>CLUSTER FOCUS</span><button className="cluster-close" onClick={onClose} aria-label="关闭集群详情"><X size={17} /></button></header>
    <div className="cluster-identity">
      <span className={cx('cluster-identity-icon', service.id)}><ServiceLogo serviceId={service.id} size={31} /></span>
      <div><span>{service.role}</span><h2>{service.name}</h2><small>VERSION {service.version}</small></div>
      <span className={cx('cluster-state', service.status)}><i />{statusLabels[service.status]}</span>
    </div>
    <p className="cluster-description">{service.description}</p>
    <div className="cluster-metrics">
      <div><Cpu size={15} /><span>集群 CPU</span><strong>{service.cpu}<small>%</small></strong></div>
      <div><MemoryStick size={15} /><span>集群内存</span><strong>{service.memory}<small>%</small></strong></div>
      <div><Radio size={15} /><span>探测延迟</span><strong>{service.latency}<small>ms</small></strong></div>
    </div>
    <div className="cluster-pressure" style={{ '--load-color': load.color } as React.CSSProperties}><span><i />RESOURCE PRESSURE</span><strong>{load.label}</strong><div><i style={{ width: `${load.value}%` }} /></div><small>取 CPU 与内存较高值 · 延迟和故障独立表达</small></div>

    <section className="cluster-section cluster-telemetry-section">
      <div className="cluster-section-title"><span>读写遥测环</span><div className="chart-tabs"><button className={windowSeconds === 60 ? 'active' : ''} aria-pressed={windowSeconds === 60} onClick={() => onWindowChange(60)}>60 秒</button><button className={windowSeconds === 300 ? 'active' : ''} aria-pressed={windowSeconds === 300} onClick={() => onWindowChange(300)}>5 分钟</button></div></div>
      <div className="cluster-telemetry-layout">
        <PlanetTelemetryRing service={service} telemetry={telemetry} scaleMax={telemetryScale} windowSeconds={windowSeconds} alertCount={alerts.length} />
        <div className="cluster-io-values">
          <div><span><ArrowDownToLine size={13} />READ / 读取</span><strong>{formatEventRate(telemetry.read, false)}<small>evt/s</small></strong><small>{telemetry.read === null ? '没有可确认的源端读取链路' : '由源端运行链路推导'}</small></div>
          <div><span><ArrowUpFromLine size={13} />WRITE / 写入</span><strong>{formatEventRate(telemetry.write, false)}<small>evt/s</small></strong><small>由目标端运行链路推导</small></div>
        </div>
      </div>
      <div className="cluster-telemetry-meta"><span>统一线性刻度 <b>{formatEventRate(telemetryScale, false)} evt/s</b></span><span>有效覆盖 <b>{telemetry.coverageSeconds}s / {windowSeconds}s</b></span></div>
      <p className="cluster-telemetry-source"><Activity size={11} />2 秒 SSE 采样 · 链路事件当量，非引擎字节 I/O；历史从本次页面会话开始积累，不回填假数据。</p>
    </section>

    <section className="cluster-section cluster-alerts-section">
      <div className="cluster-section-title"><span>活动异常</span><small>{alerts.length} ACTIVE</small></div>
      {alerts.map((alert) => <button className={cx('cluster-alert-row', alert.severity)} key={alert.id} onClick={() => onNavigate('observability')}><TriangleAlert size={14} /><span><strong>{alert.title}</strong><small>{alert.detail}</small></span><b>ACTIVE</b></button>)}
      {!alerts.length && <p className="cluster-no-alerts"><CheckCircle2 size={13} />当前没有持久异常</p>}
    </section>

    <section className="cluster-section">
      <div className="cluster-section-title"><span>节点卫星</span><small>{service.healthyNodes} / {service.nodes} ONLINE</small></div>
      <div className="cluster-node-list">
        {nodes.map((node) => <div key={node.id}><span className={cx('cluster-node-icon', !node.online && 'offline')}><Server size={15} /><i /></span><span><strong>{node.name}</strong><small>{node.role} · Podman</small></span><b className={node.online ? 'online' : 'offline'}>{node.online ? 'ONLINE' : 'OFFLINE'}</b></div>)}
        {!nodes.length && <div className="cluster-no-nodes"><Circle size={14} />尚未发现运行节点</div>}
      </div>
    </section>
    <section className="cluster-section cluster-links">
      <div className="cluster-section-title"><span>相关数据链路</span><small>{pipelines.length} ROUTES</small></div>
      {pipelines.slice(0, 4).map((pipeline) => <button key={pipeline.id} onClick={() => onNavigate('pipelines')}><span className={cx('pipeline-link-dot', pipeline.status)} /><span><strong>{pipeline.name}</strong><small>{pipeline.source} → {pipeline.target} · P95 {pipeline.latency}ms</small></span><b>{formatNumber(pipeline.throughput)}<small> evt/s</small></b></button>)}
      {!pipelines.length && <p>当前没有可确认的关联链路</p>}
    </section>
    <div className="cluster-capability"><span>ENGINE OBSERVABILITY</span><p>{capability}</p></div>
    <div className="cluster-endpoint"><span>SERVICE ENDPOINT</span><code>{service.endpoint}</code><small><CheckCircle2 size={12} />由控制面持续探测</small></div>
    <footer>
      {service.url && <a href={service.url} target="_blank" rel="noreferrer" className="cluster-console-link">原生控制台<ExternalLink size={14} /></a>}
      <button onClick={() => onNavigate('infrastructure')}>运行节点<ArrowUpRight size={14} /></button>
      <button className="cluster-return" onClick={onClose}>返回太阳系<ArrowRight size={14} /></button>
    </footer>
  </aside>;
}
