import type { Pipeline, Service } from './types';
import { getEndpointCluster, isRuntimeCluster } from './resources';

export type IOValue = number | null;
export type IOChannel = 'read' | 'write';
export const ringAmplitude = 18;

export interface PlanetIO {
  id: string;
  timestamp: string;
  read: IOValue;
  write: IOValue;
}

export interface PlanetIOSample {
  timestamp: string;
  read: IOValue;
  write: IOValue;
}

export interface PlanetTelemetry extends PlanetIO {
  samples: PlanetIOSample[];
  coverageSeconds: number;
}

export type LoadBand = 'offline' | 'idle' | 'normal' | 'watch' | 'high' | 'critical';

export interface ServiceLoad {
  value: number;
  dominant: 'CPU' | 'MEM' | 'NONE';
  band: LoadBand;
  color: string;
  label: string;
}

export interface OperationalAlert {
  id: string;
  serviceIds: string[];
  severity: 'warning' | 'critical';
  title: string;
  detail: string;
}

const runningThroughput = (pipelines: Pipeline[]) => pipelines.reduce((sum, pipeline) => sum + (pipeline.status === 'running' && pipeline.throughput > 0 ? pipeline.throughput : 0), 0);

export function getPlanetIO(pipelines: Pipeline[], services: Service[], timestamp: string): PlanetIO[] {
  return services.filter(isRuntimeCluster).map((service) => {
    if (service.id === 'flink') {
      const throughput = runningThroughput(pipelines);
      return { id: service.id, timestamp, read: throughput, write: throughput };
    }
    const hasSource = pipelines.some((pipeline) => getEndpointCluster(pipeline.source) === service.id);
    const read = hasSource ? runningThroughput(pipelines.filter((pipeline) => getEndpointCluster(pipeline.source) === service.id)) : null;
    const write = runningThroughput(pipelines.filter((pipeline) => getEndpointCluster(pipeline.target) === service.id));
    return { id: service.id, timestamp, read, write };
  });
}

export function getTelemetryWindow(current: PlanetIO[], history: Record<string, PlanetIOSample[]>, seconds: number): PlanetTelemetry[] {
  return current.map((latest) => {
    const end = Date.parse(latest.timestamp);
    const samples = (history[latest.id] ?? []).filter((sample) => {
      const time = Date.parse(sample.timestamp);
      return !Number.isFinite(end) || !Number.isFinite(time) || time >= end - seconds * 1000;
    });
    const visible = samples.length ? samples : [{ timestamp: latest.timestamp, read: latest.read, write: latest.write }];
    const first = Date.parse(visible[0].timestamp);
    const last = Date.parse(visible[visible.length - 1].timestamp);
    return {
      ...latest,
      samples: visible,
      coverageSeconds: Number.isFinite(first) && Number.isFinite(last) ? Math.max(0, Math.round((last - first) / 1000)) : 0,
    };
  });
}

export function getSharedTelemetryScale(telemetry: PlanetTelemetry[]) {
  let maximum = 1;
  telemetry.forEach((planet) => planet.samples.forEach((sample) => {
    if (sample.read !== null) maximum = Math.max(maximum, sample.read);
    if (sample.write !== null) maximum = Math.max(maximum, sample.write);
  }));
  return maximum * 1.06;
}

export function getServiceLoad(service: Service): ServiceLoad {
  const value = Math.round(Math.max(0, Math.min(100, Math.max(service.cpu, service.memory))));
  const dominant = value === 0 ? 'NONE' : service.cpu >= service.memory ? 'CPU' : 'MEM';
  if (service.status === 'offline') return { value, dominant, band: 'offline', color: '#64748b', label: 'OFFLINE' };
  const band: LoadBand = value >= 90 ? 'critical' : value >= 75 ? 'high' : value >= 60 ? 'watch' : value >= 30 ? 'normal' : 'idle';
  const colors: Record<Exclude<LoadBand, 'offline'>, string> = {
    idle: '#52677f',
    normal: '#249a9b',
    watch: '#bd873c',
    high: '#d36346',
    critical: '#e1466f',
  };
  return { value, dominant, band, color: colors[band], label: `LOAD ${value}% · ${dominant}` };
}

export function getOperationalAlerts(services: Service[], pipelines: Pipeline[]): OperationalAlert[] {
  const alerts: OperationalAlert[] = [];
  services.filter(isRuntimeCluster).forEach((service) => {
    if (service.status === 'offline') {
      alerts.push({ id: `service-${service.id}-offline`, serviceIds: [service.id], severity: 'critical', title: `${service.name} 离线`, detail: '服务健康探测与运行节点均不可用' });
    } else if (service.status === 'degraded' || service.healthyNodes < service.nodes) {
      alerts.push({ id: `service-${service.id}-degraded`, serviceIds: [service.id], severity: 'warning', title: `${service.name} 节点降级`, detail: `${service.healthyNodes}/${service.nodes} 节点在线 · ${service.status.toUpperCase()}` });
    }
    const load = getServiceLoad(service);
    if (service.status !== 'offline' && load.value >= 90) {
      alerts.push({ id: `service-${service.id}-load`, serviceIds: [service.id], severity: 'warning', title: `${service.name} 资源压力过高`, detail: `${load.dominant} 达到 ${load.value}%` });
    }
  });
  pipelines.filter((pipeline) => pipeline.status === 'failed').forEach((pipeline) => {
    const source = getEndpointCluster(pipeline.source) ?? 'flink';
    const target = getEndpointCluster(pipeline.target);
    alerts.push({
      id: `pipeline-${pipeline.id}-failed`,
      serviceIds: [...new Set([source, target].filter((id): id is string => Boolean(id)))],
      severity: 'critical',
      title: `${pipeline.name} 运行失败`,
      detail: `${pipeline.source} → ${pipeline.target}`,
    });
  });
  return alerts;
}

export function formatEventRate(value: IOValue, withUnit = true) {
  if (value === null) return 'N/A';
  const absolute = Math.abs(value);
  const formatted = absolute >= 1_000_000
    ? `${(value / 1_000_000).toFixed(absolute >= 10_000_000 ? 0 : 1)}M`
    : absolute >= 1000
      ? `${(value / 1000).toFixed(absolute >= 100_000 ? 0 : 1)}K`
      : `${Math.round(value)}`;
  return withUnit ? `${formatted} evt/s` : formatted;
}

export function getRingPoint(samples: PlanetIOSample[], channel: IOChannel, index: number, scaleMax: number, capacity: number, baseRadius: number, amplitude: number, direction: 1 | -1) {
  const sample = samples[index];
  const value = sample?.[channel];
  if (!sample || value === null) return null;
  const ratio = Math.max(0, Math.min(1, value / Math.max(1, scaleMax)));
  const radius = baseRadius + ratio * amplitude * direction;
  const latestTime = Date.parse(samples[samples.length - 1].timestamp);
  const sampleTime = Date.parse(sample.timestamp);
  const age = Number.isFinite(latestTime) && Number.isFinite(sampleTime)
    ? Math.max(0, (latestTime - sampleTime) / Math.max(1, capacity * 2000))
    : (samples.length - 1 - index) / Math.max(1, capacity);
  const angle = Math.PI / 2 + age * Math.PI * 2;
  return { x: Math.cos(angle) * radius, y: Math.sin(angle) * radius };
}

export function hasTelemetryGap(previous: PlanetIOSample, current: PlanetIOSample) {
  const previousTime = Date.parse(previous.timestamp);
  const currentTime = Date.parse(current.timestamp);
  return Number.isFinite(previousTime) && Number.isFinite(currentTime) && currentTime - previousTime > 5000;
}

export function getCircularSeriesPath(samples: PlanetIOSample[], channel: IOChannel, scaleMax: number, capacity: number, baseRadius: number, amplitude: number, direction: 1 | -1) {
  let path = '';
  let drawing = false;
  samples.forEach((sample, index) => {
    if (index > 0 && hasTelemetryGap(samples[index - 1], sample)) drawing = false;
    const point = getRingPoint(samples, channel, index, scaleMax, capacity, baseRadius, amplitude, direction);
    if (!point) {
      drawing = false;
      return;
    }
    path += `${drawing ? 'L' : 'M'}${point.x.toFixed(2)},${point.y.toFixed(2)}`;
    drawing = true;
  });
  return path;
}

export function getLatestRingPoint(samples: PlanetIOSample[], channel: IOChannel, scaleMax: number, capacity: number, baseRadius: number, amplitude: number, direction: 1 | -1) {
  return getRingPoint(samples, channel, samples.length - 1, scaleMax, capacity, baseRadius, amplitude, direction);
}
