import type { Pipeline, Service } from './types';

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
