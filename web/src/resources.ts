import type { EventItem, Pipeline, PipelineStatus, Service } from './types';

const clusterOrder = ['flink', 'starrocks', 'rustfs'];

export function isRuntimeCluster(service: Service) {
  return service.kind ? service.kind === 'cluster' : service.id !== 'iceberg';
}

export function getRuntimeClusters(services: Service[]) {
  return services.filter(isRuntimeCluster).sort((a, b) => {
    const aIndex = clusterOrder.indexOf(a.id);
    const bIndex = clusterOrder.indexOf(b.id);
    return (aIndex < 0 ? clusterOrder.length : aIndex) - (bIndex < 0 ? clusterOrder.length : bIndex);
  });
}

export function getRelatedPipelines(service: Service, pipelines: Pipeline[]) {
  return pipelines.filter((pipeline) => {
    const target = pipeline.target.toLowerCase();
    if (service.id === 'flink') return true;
    if (service.id === 'starrocks') return target.includes('starrocks');
    if (service.id === 'rustfs') return target.includes('iceberg');
    return false;
  });
}

export interface PlanetTraffic {
  id: string;
  inboundThroughput: number;
  outboundThroughput: number;
  inboundVisits: number;
  outboundVisits: number;
}

const endpointCluster = (endpoint: string) => {
  const value = endpoint.toLowerCase();
  if (value.includes('starrocks')) return 'starrocks';
  if (value.includes('rustfs') || value.includes('iceberg')) return 'rustfs';
  if (value.includes('flink')) return 'flink';
  return null;
};

const visitCount = (throughput: number) => throughput > 0 ? Math.max(1, Math.min(14, Math.round(Math.log10(throughput + 1) * 2.6))) : 0;

export function getExternalTraffic(pipelines: Pipeline[], services: Service[], events: EventItem[]): PlanetTraffic[] {
  return services.filter(isRuntimeCluster).map((service) => {
    const running = pipelines.filter(isRunning);
    const inbound = running.filter((pipeline) => {
      if (endpointCluster(pipeline.source)) return false;
      return service.id === 'flink' || endpointCluster(pipeline.target) === service.id;
    });
    const outbound = running.filter((pipeline) => endpointCluster(pipeline.source) === service.id && !endpointCluster(pipeline.target));
    const queryVisitors = service.id === 'starrocks' ? Math.min(14, events.filter((event) => event.type === 'query').length) : 0;
    const inboundThroughput = totalThroughput(inbound);
    const outboundThroughput = totalThroughput(outbound);
    return {
      id: service.id,
      inboundThroughput,
      outboundThroughput,
      inboundVisits: visitCount(inboundThroughput),
      outboundVisits: Math.min(14, visitCount(outboundThroughput) + queryVisitors),
    };
  });
}

export interface SolarRoute {
  id: string;
  source: string;
  target: string;
  label: string;
  kind: 'ingest' | 'lakehouse';
  bidirectional: boolean;
  pipelineIds: string[];
  throughput: number;
  latency: number;
  status: PipelineStatus;
}

export interface PlanetActivity {
  id: string;
  label: string;
  count: number;
  throughput: number;
  intensity: number;
}

const isRunning = (pipeline: Pipeline) => pipeline.status === 'running' && pipeline.throughput > 0;
const totalThroughput = (pipelines: Pipeline[]) => pipelines.reduce((sum, pipeline) => sum + (isRunning(pipeline) ? pipeline.throughput : 0), 0);

export function getPlanetActivities(pipelines: Pipeline[], services: Service[]): PlanetActivity[] {
  return services.filter(isRuntimeCluster).map((service) => {
    const running = getRelatedPipelines(service, pipelines).filter(isRunning);
    const throughput = totalThroughput(running);
    const lakeIO = service.id === 'rustfs' && running.length > 0 && pipelines.some((pipeline) => pipeline.target.toLowerCase().includes('starrocks') && isRunning(pipeline));
    const count = running.length + (lakeIO ? pipelines.filter((pipeline) => pipeline.target.toLowerCase().includes('starrocks') && isRunning(pipeline)).length : 0);
    return {
      id: service.id,
      label: service.id === 'flink' ? '传输任务' : service.id === 'starrocks' ? 'SQL 活动' : '文件读写',
      count,
      throughput,
      intensity: count ? Math.max(.18, Math.min(1, Math.log10(throughput + 1) / 5)) : 0,
    };
  });
}

export function getSolarRoutes(pipelines: Pipeline[], services: Service[]): SolarRoute[] {
  const clusters = new Set(services.filter(isRuntimeCluster).map((service) => service.id));
  if (!['flink', 'starrocks', 'rustfs'].every((id) => clusters.has(id))) return [];
  const lakePipelines = pipelines.filter((pipeline) => pipeline.target.toLowerCase().includes('iceberg'));
  const queryPipelines = pipelines.filter((pipeline) => pipeline.target.toLowerCase().includes('starrocks'));
  const routes: SolarRoute[] = [];
  if (lakePipelines.length) {
    routes.push({
      id: 'flink-rustfs',
      source: 'flink',
      target: 'rustfs',
      label: '实时入湖',
      kind: 'ingest',
      bidirectional: false,
      pipelineIds: lakePipelines.map((pipeline) => pipeline.id),
      throughput: totalThroughput(lakePipelines),
      latency: Math.max(...lakePipelines.map((pipeline) => pipeline.latency)),
      status: lakePipelines.some((pipeline) => pipeline.status === 'failed') ? 'failed' : lakePipelines.some(isRunning) ? 'running' : 'paused',
    });
  }
  if (queryPipelines.length && lakePipelines.length) {
    const active = queryPipelines.some(isRunning) && lakePipelines.some(isRunning);
    routes.push({
      id: 'starrocks-rustfs',
      source: 'starrocks',
      target: 'rustfs',
      label: 'SQL 湖仓读写',
      kind: 'lakehouse',
      bidirectional: true,
      pipelineIds: [...queryPipelines, ...lakePipelines].map((pipeline) => pipeline.id),
      throughput: active ? Math.min(totalThroughput(queryPipelines), totalThroughput(lakePipelines)) : 0,
      latency: Math.max(...queryPipelines.map((pipeline) => pipeline.latency), ...lakePipelines.map((pipeline) => pipeline.latency)),
      status: queryPipelines.some((pipeline) => pipeline.status === 'failed') || lakePipelines.some((pipeline) => pipeline.status === 'failed') ? 'failed' : active ? 'running' : 'paused',
    });
  }
  return routes;
}

export interface ClusterNode {
  id: string;
  name: string;
  role: string;
  online: boolean;
}

export function getClusterNodes(service: Service): ClusterNode[] {
  return Array.from({ length: service.nodes }, (_, index) => {
    let name = `lakeview-${service.id}-${String(index + 1).padStart(2, '0')}`;
    let role = index === 0 ? 'Controller' : `Worker ${index}`;
    if (service.id === 'flink') {
      name = index === 0 ? 'flink-jobmanager' : `flink-taskmanager-${index}`;
      role = index === 0 ? 'JobManager' : `TaskManager ${index}`;
    } else if (service.id === 'starrocks') {
      name = index === 0 ? 'starrocks-fe' : `starrocks-be${index}`;
      role = index === 0 ? 'Frontend' : `Backend ${index}`;
    } else if (service.id === 'rustfs') {
      name = `rustfs-node${index + 1}`;
      role = `Storage node ${index + 1}`;
    }
    return { id: `${service.id}-${index}`, name, role, online: index < service.healthyNodes };
  });
}
