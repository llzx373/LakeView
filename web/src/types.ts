export type PageKey = 'overview' | 'pipelines' | 'federation' | 'assets' | 'infrastructure' | 'observability';
export type ServiceStatus = 'healthy' | 'degraded' | 'offline';
export type ServiceKind = 'cluster' | 'definition';
export type PipelineStatus = 'running' | 'paused' | 'failed';

/**
 * 证据来源，与 internal/control/evidence.go 的 EvidenceOrigin 严格镜像。
 * `unknown` 只用于旧版 payload 未携带证据的情况：它表示“来源未标注”，
 * 前端必须按未采集语义展示，不能当作 runtime 或 demo。
 */
export type EvidenceOrigin = 'runtime' | 'configuration' | 'demo' | 'simulation' | 'local-planner' | 'unknown';

export interface EvidenceMeta {
  origin: EvidenceOrigin;
  observedAt?: string | null;
  source: string;
  window: string;
  unit?: string;
  isEstimate: boolean;
  retention?: string;
}

/** 空状态分类：未采集、未接入、权限受限、空集合和采集失败必须互不混淆。 */
export type DataState = 'collected' | 'not-collected' | 'not-connected' | 'permission-denied' | 'empty' | 'collection-failed';

export interface CapacityFigure {
  value: number;
  unit: string;
  evidence: EvidenceMeta;
}

/** 同一资源维度（当前为容器内存）在配置 / 观测 / 已用 / 模拟口径下的容量。 */
export interface Capacity {
  configured?: CapacityFigure | null;
  observed?: CapacityFigure | null;
  used?: CapacityFigure | null;
  simulated?: CapacityFigure | null;
  available?: CapacityFigure | null;
}

/** 按需明细接口的统一包装，对应 Go 侧的 Collection[T]。 */
export interface Collection<T> {
  state: DataState;
  items: T[];
  evidence: EvidenceMeta;
  reason?: string;
  observedAt?: string | null;
}

export interface Metric {
  id: string;
  label: string;
  value: string;
  unit: string;
  delta: string;
  trend: 'up' | 'down' | 'neutral';
  hint: string;
  evidence: EvidenceMeta;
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

/** 目录字段定义；步骤 04（Schema 治理）会扩展嵌套字段、约束与数据契约。 */
export interface AssetField {
  name: string;
  type: string;
  nullable: boolean;
  comment?: string;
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
  /**
   * 目录元数据：全部来自资产模型本身。
   * 缺失表示“未采集”，前端不得回退到固定 Schema、固定快照号或固定格式标签。
   */
  schemaVersion?: string;
  schemaFields?: AssetField[];
  currentSnapshotId?: string;
  snapshotCommittedAt?: string | null;
  compression?: string;
  fileFormat?: string;
  maintenanceStatus?: string;
  /** 按提交窗口聚合的快照活跃度序列，驱动快照时间条。 */
  snapshotActivity?: number[];
  evidence?: EvidenceMeta;
}

/** 认证与生命周期状态，与 internal/control/catalog.go 的 CertificationStatus 镜像。 */
export type CertificationStatus = 'certified' | 'draft' | 'deprecated' | 'retired' | 'pending-review';

/** 表类型，与 internal/control/catalog.go 的 AssetTableType 镜像。 */
export type AssetTableType = 'managed' | 'external' | 'external-catalog' | 'view' | 'materialized-view' | 'dynamic-table';

/** 路线图 8 的 DataProduct：业务域、责任、认证、生命周期、服务等级与消费者。 */
export interface DataProduct {
  id: string;
  businessName: string;
  businessDescription: string;
  domain: string;
  subdomain: string;
  owner: string;
  steward: string;
  technicalContact: string;
  certification: CertificationStatus | string;
  businessTags: string[];
  governanceTags: string[];
  project: string;
  environment: string;
  costCenter: string;
  service: string;
  consumers: string[];
  serviceLevel: string;
  complianceLevel: string;
  retention: string;
  deprecatedAt?: string | null;
  replacementAssetId?: string;
  evidence: EvidenceMeta;
}

export interface AssetDeprecation {
  deprecatedAt?: string | null;
  replacementAssetId?: string;
  reason?: string;
  evidence: EvidenceMeta;
}

/** 字段说明入口：本步骤只提供摘要，完整 Schema 由步骤 04 承载。 */
export interface AssetFieldGuide {
  summary: string;
  fieldCount: number;
  detailTab: string;
  evidence: EvidenceMeta;
}

export interface AssetQueryExample {
  title: string;
  sql: string;
  evidence: EvidenceMeta;
}

export interface AssetSample {
  columns: string[];
  rows: string[][];
  truncated: boolean;
  note: string;
  evidence: EvidenceMeta;
}

/** 路线图 8 的 AssetProfile：一张表的完整画像，由独立 GET 接口按需返回。 */
export interface AssetProfile {
  assetId: string;
  tableType: AssetTableType | string;
  businessDescription: string;
  createdAt?: string | null;
  updatedAt?: string | null;
  lastChangedBy: string;
  changeReason: string;
  retention: string;
  complianceLevel: string;
  deprecation: AssetDeprecation;
  usageNotes: string;
  queryExample: AssetQueryExample;
  fieldGuide: AssetFieldGuide;
  sample: AssetSample;
  productId: string;
  dataProduct: DataProduct;
  evidence: EvidenceMeta;
}

/** 单对象按需接口的统一包装，对应 Go 侧的 Record[T]。 */
export interface RecordEnvelope<T> {
  state: DataState;
  value: T | null;
  evidence: EvidenceMeta;
  reason?: string;
  observedAt?: string | null;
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
  capacity: Capacity;
  federation: FederationWorkspace;
}

export interface PipelineDraft {
  name: string;
  source: string;
  target: string;
  parallelism: number;
  checkpoint: string;
}
