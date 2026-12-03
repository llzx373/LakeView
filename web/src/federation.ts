import type { FederationConnection, FederationMapping, FederationOrigin, FederationQueryStage, FederationWorkspace } from './types';

export type FederationFilter = 'all' | 'catalog' | 'fdw' | 'issues';

export function getFederationCounts(workspace: FederationWorkspace) {
  return {
    total: workspace.connections.length,
    catalogs: workspace.connections.filter((connection) => connection.kind === 'catalog').length,
    fdw: workspace.connections.filter((connection) => connection.kind === 'fdw').length,
    issues: workspace.connections.filter(hasFederationIssue).length,
    plans: workspace.plans.length,
    demos: workspace.connections.filter((connection) => connection.origin === 'demo').length,
  };
}

export function hasFederationIssue(connection: FederationConnection) {
  return connection.status === 'warning' || connection.status === 'error' || connection.mappings.some((mapping) => mapping.status === 'drifted' || mapping.status === 'error' || mapping.status === 'pending');
}

export function filterFederationConnections(connections: FederationConnection[], query: string, filter: FederationFilter) {
  const normalized = query.trim().toLowerCase();
  return connections.filter((connection) => {
    if (filter === 'catalog' && connection.kind !== 'catalog') return false;
    if (filter === 'fdw' && connection.kind !== 'fdw') return false;
    if (filter === 'issues' && !hasFederationIssue(connection)) return false;
    return !normalized || `${connection.name}${connection.provider}${connection.endpoint}${connection.localName}`.toLowerCase().includes(normalized);
  });
}

export function getInitialMapping(mappings: FederationMapping[]) {
  return mappings.find((mapping) => mapping.status === 'drifted' || mapping.status === 'error') ?? mappings.find((mapping) => mapping.status === 'pending') ?? mappings[0];
}

export function getMappingCounts(mappings: FederationMapping[]) {
  return {
    synced: mappings.filter((mapping) => mapping.status === 'synced').length,
    attention: mappings.filter((mapping) => mapping.status === 'drifted' || mapping.status === 'error' || mapping.status === 'pending').length,
    unverified: mappings.filter((mapping) => mapping.status === 'unverified').length,
  };
}

export function getQueryStageTotal(stages: FederationQueryStage[]) {
  const observed = stages.filter((stage) => stage.latencyMs !== null);
  return {
    observedStages: observed.length,
    totalMs: observed.reduce((sum, stage) => sum + (stage.latencyMs ?? 0), 0),
    complete: observed.length === stages.length && stages.length > 0,
  };
}

export function formatFederationBytes(value: number | null) {
  if (value === null) return '未采集';
  if (value < 1024) return `${value} B`;
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} KiB`;
  return `${(value / 1024 / 1024).toFixed(2)} MiB`;
}

export function getOriginLabel(origin: FederationOrigin) {
  return origin === 'demo' ? 'DEMO · 演示数据' : origin === 'configuration' ? 'CONFIG · 部署定义' : origin === 'runtime' ? 'RUNTIME · 已采集' : 'LOCAL · 规则方案';
}

export function getFederationStatusLabel(status: FederationConnection['status']) {
  return status === 'healthy' ? '状态正常' : status === 'warning' ? '需要复核' : status === 'error' ? '存在错误' : '未验证';
}

export function getMappingStatusLabel(status: FederationMapping['status']) {
  return status === 'synced' ? '已对齐' : status === 'drifted' ? '定义漂移' : status === 'error' ? '映射错误' : status === 'pending' ? '等待映射' : '未验证';
}
