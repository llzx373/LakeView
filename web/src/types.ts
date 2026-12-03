export type PageKey = 'overview' | 'pipelines' | 'federation' | 'assets' | 'infrastructure' | 'observability';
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

export type FederationOrigin = 'demo' | 'configuration' | 'runtime' | 'local-planner';
export type FederationStatus = 'healthy' | 'warning' | 'error' | 'unverified';
export type FederationHealthStatus = FederationStatus | 'not-applicable';
export type FederationMappingStatus = 'synced' | 'drifted' | 'error' | 'pending' | 'unverified';

export interface FederationHealth {
  id: string;
  label: string;
  status: FederationHealthStatus;
  detail: string;
  origin: FederationOrigin;
}

export interface FederationMapping {
  id: string;
  remoteName: string;
  localName: string;
  remoteType: string;
  localType: string;
  status: FederationMappingStatus;
  detail: string;
  remoteSnapshot?: string;
  localSnapshot?: string;
}

export interface FederationQueryStage {
  id: string;
  label: string;
  location: 'LOCAL' | 'FDW' | 'REMOTE' | 'NETWORK' | string;
  latencyMs: number | null;
  rows: number | null;
  bytes: number | null;
  status: FederationHealthStatus;
  detail: string;
}

export interface FederationQueryEvidence {
  id: string;
  name: string;
  sql: string;
  origin: FederationOrigin;
  totalLatencyMs: number | null;
  rowsReturned: number | null;
  bytesReturned: number | null;
  stages: FederationQueryStage[];
}

export interface FederationConnection {
  id: string;
  name: string;
  kind: 'catalog' | 'fdw';
  provider: string;
  description: string;
  origin: FederationOrigin;
  status: FederationStatus;
  access: 'read-only' | 'read-write' | 'unverified';
  endpoint: string;
  localName: string;
  owner: string;
  syncScope: string;
  capabilities: string[];
  health: FederationHealth[];
  mappings: FederationMapping[];
  query?: FederationQueryEvidence;
}

export interface FederationPlanStep {
  id: string;
  title: string;
  detail: string;
  status: 'pending' | 'running' | 'done' | 'failed';
}

export interface FederationPlan {
  id: string;
  name: string;
  kind: 'catalog' | 'fdw';
  provider: 'iceberg-rest' | 'postgres' | 'oracle';
  intent: string;
  endpoint: string;
  database: string;
  access: 'read-only' | 'read-write';
  excludeSensitive: boolean;
  status: 'preview' | 'saved';
  origin: 'local-planner';
  sql: string;
  steps: FederationPlanStep[];
  warnings: string[];
  createdAt: string;
}

export interface FederationWorkspace {
  connections: FederationConnection[];
  plans: FederationPlan[];
}

export interface FederationPlanDraft {
  intent: string;
  kind: 'catalog' | 'fdw';
  provider: 'iceberg-rest' | 'postgres' | 'oracle';
  name: string;
  endpoint: string;
  database: string;
  access: 'read-only' | 'read-write';
  excludeSensitive: boolean;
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
  federation: FederationWorkspace;
}

export interface PipelineDraft {
  name: string;
  source: string;
  target: string;
  parallelism: number;
  checkpoint: string;
}
