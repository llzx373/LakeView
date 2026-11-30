export type PageKey = 'overview' | 'pipelines' | 'assets' | 'infrastructure' | 'observability';
export type ServiceStatus = 'healthy' | 'degraded' | 'offline';
export type ServiceKind = 'cluster' | 'definition';
export type PipelineStatus = 'running' | 'paused' | 'failed';

export interface Metric {
  id: string;
  label: string;
  value: string;
  unit: string;
  delta: string;
  trend: 'up' | 'down' | 'neutral';
  hint: string;
}

export interface Service {
  id: string;
  kind?: ServiceKind;
  name: string;
  role: string;
  status: ServiceStatus;
  version: string;
  nodes: number;
  healthyNodes: number;
  cpu: number;
  memory: number;
  latency: number;
  description: string;
  endpoint: string;
  url?: string;
}

export interface Pipeline {
  id: string;
  name: string;
  source: string;
  target: string;
  status: PipelineStatus;
  throughput: number;
  latency: number;
  parallelism: number;
  checkpoint: string;
  updatedAt: string;
}

export interface Asset {
  id: string;
  name: string;
  namespace: string;
  format: string;
  rows: string;
  size: string;
  snapshots: number;
  freshness: string;
  owner: string;
  quality: number;
}

export interface EventItem {
  id: string;
  time: string;
  type: 'commit' | 'checkpoint' | 'schema' | 'system' | 'query';
  title: string;
  detail: string;
}

export interface Snapshot {
  timestamp: string;
  mode: 'live' | 'simulation';
  runtime: string;
  metrics: Metric[];
  throughputSeries: number[];
  latencySeries: number[];
  services: Service[];
  pipelines: Pipeline[];
  assets: Asset[];
  events: EventItem[];
}

export interface PipelineDraft {
  name: string;
  source: string;
  target: string;
  parallelism: number;
  checkpoint: string;
}
