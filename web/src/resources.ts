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

export interface SolarRoute {
  id: string;
  source: string;
  target: string;
  pipelineIds: string[];
  throughput: number;
  latency: number;
  status: PipelineStatus;
}

export function getSolarRoutes(pipelines: Pipeline[], services: Service[]): SolarRoute[] {
  const clusters = new Set(services.filter(isRuntimeCluster).map((service) => service.id));
  const routes = new Map<string, { source: string; target: string; pipelines: Pipeline[] }>();
  pipelines.forEach((pipeline) => {
    const targetName = pipeline.target.toLowerCase();
    const target = targetName.includes('starrocks') ? 'starrocks' : targetName.includes('iceberg') ? 'rustfs' : null;
    const source = 'flink';
    if (!target || !clusters.has(source) || !clusters.has(target)) return;
    const id = `${source}-${target}`;
    const route = routes.get(id) ?? { source, target, pipelines: [] };
    route.pipelines.push(pipeline);
    routes.set(id, route);
  });
  return Array.from(routes, ([id, route]) => ({
    id,
    source: route.source,
    target: route.target,
    pipelineIds: route.pipelines.map((pipeline) => pipeline.id),
    throughput: route.pipelines.reduce((sum, pipeline) => sum + pipeline.throughput, 0),
    latency: Math.max(...route.pipelines.map((pipeline) => pipeline.latency)),
    status: route.pipelines.some((pipeline) => pipeline.status === 'failed') ? 'failed' : route.pipelines.every((pipeline) => pipeline.status === 'paused') ? 'paused' : 'running',
  }));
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
