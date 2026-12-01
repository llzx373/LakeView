import type { Pipeline, PipelineStatus, Service } from './types';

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
  inboundShips: number;
  outboundShips: number;
}

export const getEndpointCluster = (endpoint: string) => {
  const value = endpoint.toLowerCase();
  if (value.includes('starrocks')) return 'starrocks';
  if (value.includes('rustfs') || value.includes('iceberg')) return 'rustfs';
  if (value.includes('flink')) return 'flink';
  return null;
};

const shipDensity = (throughput: number) => throughput > 0 ? Math.max(1, Math.min(8, Math.round(Math.log10(throughput + 1) * 1.8))) : 0;

export function getExternalTraffic(pipelines: Pipeline[], services: Service[]): PlanetTraffic[] {
  return services.filter(isRuntimeCluster).map((service) => {
    let inboundThroughput = 0;
    let outboundThroughput = 0;
    pipelines.filter(isRunning).forEach((pipeline) => {
      const source = getEndpointCluster(pipeline.source);
      const target = getEndpointCluster(pipeline.target);
      if (service.id === 'flink' && !source) inboundThroughput += pipeline.throughput;
      if (source === service.id && !target) outboundThroughput += pipeline.throughput;
    });
    return {
      id: service.id,
      inboundThroughput,
      outboundThroughput,
      inboundShips: shipDensity(inboundThroughput),
      outboundShips: shipDensity(outboundThroughput),
    };
  });
}

export interface SolarRoute {
  id: string;
  source: string;
  target: string;
  label: string;
  kind: 'ingest' | 'lakehouse' | 'catalog';
  verification?: 'verified' | 'not-observed';
  pipelineIds: string[];
  throughput: number;
  latency: number;
  status: PipelineStatus;
}

const isRunning = (pipeline: Pipeline) => pipeline.status === 'running' && pipeline.throughput > 0;
const totalThroughput = (pipelines: Pipeline[]) => pipelines.reduce((sum, pipeline) => sum + (isRunning(pipeline) ? pipeline.throughput : 0), 0);

export function getSolarRoutes(pipelines: Pipeline[], services: Service[]): SolarRoute[] {
  const clusters = new Set(services.filter(isRuntimeCluster).map((service) => service.id));
  const routes = new Map<string, { source: string; target: string; pipelines: Pipeline[] }>();
  pipelines.forEach((pipeline) => {
    const target = getEndpointCluster(pipeline.target);
    const source = getEndpointCluster(pipeline.source) ?? 'flink';
    if (!target || source === target || !clusters.has(source) || !clusters.has(target)) return;
    const id = `${source}-${target}`;
    const route = routes.get(id) ?? { source, target, pipelines: [] };
    route.pipelines.push(pipeline);
    routes.set(id, route);
  });
  const result: SolarRoute[] = Array.from(routes, ([id, route]): SolarRoute => ({
    id,
    source: route.source,
    target: route.target,
    label: route.target === 'rustfs' ? '实时入湖' : route.target === 'starrocks' ? '实时入仓' : '湖仓读取',
    kind: route.target === 'rustfs' ? 'ingest' : 'lakehouse',
    pipelineIds: route.pipelines.map((pipeline) => pipeline.id),
    throughput: totalThroughput(route.pipelines),
    latency: Math.max(0, ...route.pipelines.map((pipeline) => pipeline.latency)),
    status: route.pipelines.some((pipeline) => pipeline.status === 'failed') ? 'failed' : route.pipelines.some(isRunning) ? 'running' : 'paused',
  }));
  const lakePipelines = pipelines.filter((pipeline) => getEndpointCluster(pipeline.target) === 'rustfs');
  if (lakePipelines.length && clusters.has('starrocks') && clusters.has('rustfs')) {
    const available = ['starrocks', 'rustfs'].every((id) => services.find((service) => service.id === id)?.status !== 'offline');
    result.push({
      id: 'rustfs-starrocks-catalog',
      source: 'rustfs',
      target: 'starrocks',
      label: 'Iceberg 外表读取',
      kind: 'catalog',
      verification: 'verified',
      pipelineIds: lakePipelines.map((pipeline) => pipeline.id),
      throughput: 0,
      latency: 0,
      status: available ? 'running' : 'paused',
    }, {
      id: 'starrocks-rustfs-catalog-write',
      source: 'starrocks',
      target: 'rustfs',
      label: '湖仓写回',
      kind: 'catalog',
      verification: 'not-observed',
      pipelineIds: [],
      throughput: 0,
      latency: 0,
      status: available ? 'running' : 'paused',
    });
  }
  return result;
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
