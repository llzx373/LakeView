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
  level: 'INFO' | 'WARN' | 'ERROR' | 'DEBUG';
  source: string;
  title: string;
  detail: string;
}

export type GeneratorScenario = 'normal' | 'burst' | 'stress' | 'fault' | 'custom';
export type ServiceFaultKind = 'offline' | 'degraded' | 'overload';

export interface GeneratorFault {
  target: string;
  kind: ServiceFaultKind | 'failed';
}

export interface GeneratorConfig {
  enabled: boolean;
  scenario: GeneratorScenario;
  traffic: number;
  volatility: number;
  faults: GeneratorFault[];
}

export interface PerformanceStage {
  id: string;
  name: string;
  latency: number;
  share: number;
}

export interface ServiceLevelObjective {
  id: string;
  name: string;
  value: number;
  target: number;
  window: string;
}

export interface Observability {
  stages: PerformanceStage[];
  slos: ServiceLevelObjective[];
  errorBudget: number;
}

export interface Snapshot {
  sampleId: number;
  timestamp: string;
  mode: 'live' | 'simulation';
  runtime: string;
  generator: GeneratorConfig;
  metrics: Metric[];
  throughputSeries: number[];
  throughputBaseline: number[];
  latencySeries: number[];
  storageSeries: number[];
  jobsSeries: number[];
  services: Service[];
  pipelines: Pipeline[];
  assets: Asset[];
  events: EventItem[];
  observability: Observability;
}

export interface PipelineDraft {
  name: string;
  source: string;
  target: string;
  parallelism: number;
  checkpoint: string;
}
