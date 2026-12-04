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

/** 目录字段定义；完整 Schema（嵌套、约束、分区、契约）由 AssetSchema 承载。 */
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
  /**
   * 质量域计算的派生摘要（步骤 06），不再是不带解释的固定 99.8：
   * 没有规则 → state=not-collected；规则全部未运行 → not-run；其余按规则结果加权。
   * 规则、结果、失败样本与事故只通过 GET /api/v1/assets/{id}/quality 返回。
   */
  quality: QualityAssetSummary;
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

/** 字段说明入口：概览页只提供摘要，完整 Schema 由 AssetSchema 承载。 */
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

/* ---------------------------------------------------------------------------
 * Schema 领域模型（路线图 5.1.5），与 internal/control/schema.go 严格镜像。
 * 全部类型都通过 GET /api/v1/assets/{id}/schema 按需返回，不进入 SSE 快照。
 * ------------------------------------------------------------------------- */

/** 字段定义，支持 STRUCT（children 子字段）/ ARRAY<T>（children=[element]）/ MAP<K,V>（children=[key,value]）。 */
export interface SchemaColumn {
  name: string;
  type: string;
  comment?: string;
  nullable: boolean;
  hasDefault: boolean;
  defaultValue?: string;
  partitionKey: boolean;
  hasStatistics: boolean;
  statisticsNote?: string;
  children: SchemaColumn[];
}

/** 约束类型，与 Go 侧的 SchemaConstraintKind 镜像。 */
export type SchemaConstraintKind = 'primary-key' | 'foreign-key' | 'unique' | 'check';

/** 表级约束；enforced=false 必须展示为「已声明 · 未强制」，不能与已强制混淆。 */
export interface SchemaConstraint {
  id: string;
  kind: SchemaConstraintKind | string;
  columns: string[];
  referencedTable?: string;
  referencedColumns?: string[];
  enforced: boolean;
  enforcementNote?: string;
  evidence: EvidenceMeta;
}

/** 约束区块；collected=false 表示未采集，空数组不代表「确认没有约束」。 */
export interface SchemaConstraintBlock {
  collected: boolean;
  items: SchemaConstraint[];
  note?: string;
  evidence: EvidenceMeta;
}

/** 分区转换枚举，与 Go 侧的 PartitionTransform 镜像。 */
export type PartitionTransform = 'identity' | 'bucket' | 'truncate' | 'year' | 'month' | 'day' | 'hour';
export type PartitionFieldKind = 'partition' | 'cluster';

export interface PartitionField {
  sourceColumn: string;
  transform: PartitionTransform | string;
  /** bucket[N] / truncate[N] 的 N；其余转换为 0 或缺失。 */
  transformParameter?: number;
  kind: PartitionFieldKind | string;
}

export type SchemaSortDirection = 'asc' | 'desc';
export type SchemaNullOrder = 'nulls-first' | 'nulls-last';

export interface SchemaSortOrder {
  column: string;
  direction: SchemaSortDirection | string;
  nullOrder: SchemaNullOrder | string;
}

/** 分区、聚簇与排序布局；collected=false 表示上游未返回布局定义。 */
export interface SchemaLayout {
  collected: boolean;
  partitionFields: PartitionField[];
  clusterKeys: string[];
  sortOrders: SchemaSortOrder[];
  note?: string;
  evidence: EvidenceMeta;
}

/** 契约状态，与 Go 侧的 ContractStatus 镜像。 */
export type ContractStatus = 'approved' | 'pending' | 'not-covered';

/** 显式登记的列重命名；未登记的重命名会被判定为「删除 + 新增」。 */
export interface SchemaRename {
  from: string;
  to: string;
  aliased: boolean;
}

export interface SchemaVersion {
  version: string;
  effectiveAt?: string | null;
  changeTask: string;
  changedBy: string;
  changeReason: string;
  contractStatus: ContractStatus | string;
  /** 默认值定义是否被采集；false 时默认值列显示「未采集」而不是「无默认值」。 */
  defaultsCollected: boolean;
  statisticsCollected: boolean;
  columns: SchemaColumn[];
  renames: SchemaRename[];
  evidence: EvidenceMeta;
}

/** 变更类型，与 Go 侧的 SchemaChangeType 镜像。 */
export type SchemaChangeType =
  | 'add-column'
  | 'drop-column'
  | 'rename-column'
  | 'widen-type'
  | 'narrow-type'
  | 'change-nullability'
  | 'change-default';

export interface SchemaChange {
  type: SchemaChangeType | string;
  column: string;
  before: string;
  after: string;
  nullable: boolean;
  beforeNullable: boolean;
  hasDefault: boolean;
  renameAlias: boolean;
  /** 判定结果，由服务端回填；前端只做展示与分组。 */
  destructive: boolean;
}

export interface SchemaVersionDiff {
  fromVersion: string;
  toVersion: string;
  changes: SchemaChange[];
  note?: string;
  evidence: EvidenceMeta;
}

/** 兼容性结论；方向语义见 CompatibilityAssessment 注释。 */
export type CompatibilityVerdict = 'full' | 'backward' | 'forward' | 'breaking';

export interface CompatibilityAssessment {
  verdict: CompatibilityVerdict | string;
  /** 向后兼容：新 Schema 能读旧数据（old data vs new schema）。 */
  backwardCompatible: boolean;
  /** 向前兼容：旧 Schema 能读新数据（new data vs old schema）。 */
  forwardCompatible: boolean;
  requiresContractApproval: boolean;
  reasons: string[];
  changes: SchemaChange[];
  evidence: EvidenceMeta;
}

/** 契约执行模式，与 Go 侧的 ContractEnforceMode 镜像。 */
export type ContractEnforceMode = 'warn' | 'reject' | 'quarantine';

export interface ContractPolicy {
  enforceMode: ContractEnforceMode | string;
  owner: string;
  violationsLast7d: number;
  rejectedRecords: number;
  sampleViolation: string;
  /** 样例违反的脱敏边界说明；样例本身不得包含真实 PII。 */
  sampleRedaction: string;
}

export interface ContractViolation {
  id: string;
  rule: string;
  column: string;
  occurredAt?: string | null;
  recordCount: number;
  sample: string;
  sampleRedacted: boolean;
  /** 关联质量事故（步骤 06）的稳定 ID；未关联时为空字符串。 */
  qualityIncidentId: string;
  /** 关联链路失败（步骤 05/10）的稳定 ID；未关联时为空字符串。 */
  pipelineFailureId: string;
  evidence: EvidenceMeta;
}

export interface DataContract {
  collected: boolean;
  policy: ContractPolicy;
  violations: ContractViolation[];
  note?: string;
  evidence: EvidenceMeta;
}

/** 变更申请审批状态，与 Go 侧的 ChangeRequestStatus 镜像。 */
export type ChangeRequestStatus = 'pending' | 'approved' | 'rejected' | 'withdrawn';

export interface DeprecationWindow {
  start?: string | null;
  end?: string | null;
  note?: string;
  evidence: EvidenceMeta;
}

export interface SchemaChangeRequest {
  id: string;
  title: string;
  requester: string;
  submittedAt?: string | null;
  status: ChangeRequestStatus | string;
  changes: SchemaChange[];
  /** 下游确认数 / 总数；总数 0 表示下游清单未登记。 */
  downstreamConfirmations: number;
  downstreamTotal: number;
  deprecation: DeprecationWindow | null;
  evidence: EvidenceMeta;
}

export interface SchemaChangeRequestBlock {
  collected: boolean;
  items: SchemaChangeRequest[];
  note?: string;
  evidence: EvidenceMeta;
}

/** Schema 页签的完整明细，对应 GET /api/v1/assets/{id}/schema 的 Record[AssetSchema]。 */
export interface AssetSchema {
  assetId: string;
  currentVersion: SchemaVersion;
  history: SchemaVersion[];
  diff: SchemaVersionDiff;
  compatibility: CompatibilityAssessment;
  constraints: SchemaConstraintBlock;
  layout: SchemaLayout;
  contract: DataContract;
  pendingRequests: SchemaChangeRequestBlock;
  note?: string;
  evidence: EvidenceMeta;
}

/* ---------------------------------------------------------------------------
 * 血缘领域模型（路线图 5.1.2），与 internal/control/lineage.go 严格镜像。
 * 表级/列级血缘图与影响分析都通过独立 GET 返回 Record[T]，不进入 SSE 快照。
 * ------------------------------------------------------------------------- */

export type LineageNodeKind =
  | 'table'
  | 'view'
  | 'materialized-view'
  | 'dynamic-table'
  | 'dashboard'
  | 'model'
  | 'feature'
  | 'agent'
  | 'external-report';

export type LineageVisibility = 'visible' | 'masked';
export type LineageDirection = 'upstream' | 'downstream' | 'both';
export type LineageLevel = 'table' | 'column';
export type LineageProducer = 'sql' | 'pipeline' | 'query' | 'procedure';
export type LineageUnsupportedKind = 'depth-limit' | 'permission-masked' | 'external-not-connected' | 'not-collected';

export interface LineageNode {
  id: string;
  kind: LineageNodeKind;
  name: string;
  namespace: string;
  assetId: string;
  /** 列级节点的列名；表级节点为空。列级节点 id 固定为 `${assetId}::${column}`。 */
  column?: string;
  owner: string;
  visibility: LineageVisibility;
  maskReason?: string;
  hiddenChildren: number;
  /** 外部系统节点：只保留配置或演示元数据，不表示已接入采集。 */
  external: boolean;
  lastActivityAt?: string | null;
  lastWriteTask: string;
  lastReadQuery: string;
  sensitiveTags: string[];
  evidence: EvidenceMeta;
}

export interface LineageEdge {
  fromNodeId: string;
  toNodeId: string;
  level: LineageLevel;
  fromColumns: string[];
  toColumns: string[];
  producedBy: LineageProducer;
  producerId: string;
  sqlText: string;
  firstSeenAt?: string | null;
  lastSeenAt?: string | null;
  evidence: EvidenceMeta;
}

export interface LineageRoot {
  nodeId: string;
  assetId: string;
  column?: string;
  level: LineageLevel;
  direction: LineageDirection;
  depth: number;
}

export interface LineageUnsupported {
  nodeId: string;
  kind: LineageUnsupportedKind;
  reason: string;
  hiddenChildren?: number;
}

export interface LineageGraph {
  root: LineageRoot;
  nodes: LineageNode[];
  edges: LineageEdge[];
  unsupported: LineageUnsupported[];
  evidence: EvidenceMeta;
}

export interface ImpactConsumer {
  nodeId: string;
  kind: LineageNodeKind;
  name: string;
  namespace: string;
  owner: string;
  distance: number;
  masked: boolean;
  maskReason?: string;
  hiddenChildren: number;
  external: boolean;
  requiresNotification: boolean;
}

export interface ImpactRecommendation {
  id: string;
  title: string;
  detail: string;
  requiresApproval: boolean;
  /** 本步骤只给建议，不执行任何动作；该字段必须始终为 false。 */
  executed: boolean;
}

export interface ImpactAnalysis {
  assetId: string;
  column?: string;
  level: LineageLevel;
  consumers: ImpactConsumer[];
  impactedCount: number;
  visibleCount: number;
  maskedCount: number;
  notifiableConsumerCount: number;
  notificationOwnerCount: number;
  maskedHiddenChildren: number;
  maxDistance: number;
  recommendations: ImpactRecommendation[];
  note: string;
  evidence: EvidenceMeta;
}

/** 血缘页签控件状态；column 为空表示表级。 */
export interface LineageGraphQuery {
  direction: LineageDirection;
  depth: number;
  column: string;
}

/* ---------------------------------------------------------------------------
 * 质量领域模型（路线图 5.1.3），与 internal/control/quality.go 严格镜像。
 * 资产质量明细通过 GET /api/v1/assets/{id}/quality 返回，全局覆盖率通过
 * GET /api/v1/quality/coverage 返回，都不进入 SSE 快照。
 * 质量分只能由规则结果加权推导；没有规则或全部未运行时不得显示分数。
 * ------------------------------------------------------------------------- */

export type QualityDimension = 'completeness' | 'uniqueness' | 'not-null' | 'validity' | 'consistency' | 'timeliness';
export type QualityScopeKind = 'table' | 'column' | 'partition' | 'subset';
export type QualityComparison = 'gte' | 'lte' | 'eq' | 'between' | 'anomaly';
export type QualityResultStatus = 'pass' | 'fail' | 'warn' | 'not-run';
export type QualityScoreState = 'calculated' | 'not-collected' | 'not-run';
export type QualityBaselineState = 'sufficient' | 'insufficient-samples' | 'not-collected';
export type QualityDriftState = 'stable' | 'deviation' | 'insufficient-samples' | 'not-evaluated';
export type QualityIncidentSeverity = 'critical' | 'high' | 'medium' | 'low';
export type QualityIncidentStatus = 'open' | 'acknowledged' | 'mitigating' | 'resolved';
export type QualityAckStatus = 'pending' | 'acknowledged';
export type QualityTimelineStage = 'detected' | 'acknowledged' | 'mitigating' | 'recovered';
export type QualityFollowUpStatus = 'open' | 'done';

/** 进入 SSE 快照的最小质量摘要；不含规则、结果、样本或事故明细。 */
export interface QualityAssetSummary {
  scoreState: QualityScoreState;
  score: number | null;
  ruleCount: number;
  failedRuleCount: number;
  warningRuleCount: number;
  openIncidentCount: number;
  isEstimate: boolean;
  evidence: EvidenceMeta;
}

export interface QualityThreshold {
  comparison: QualityComparison;
  value: number | null;
  lower: number | null;
  upper: number | null;
  unit: string;
  display: string;
}

export interface QualityRuleScope {
  kind: QualityScopeKind;
  columns: string[];
  partition?: string;
  filter?: string;
  description: string;
}

export interface QualityRule {
  id: string;
  assetId: string;
  name: string;
  dimension: QualityDimension;
  expression: string;
  owner: string;
  enabled: boolean;
  scope: QualityRuleScope;
  schedule: string;
  threshold: QualityThreshold;
  evidence: EvidenceMeta;
}

/** 失败样本：样本值必须是脱敏后的演示值，redaction 必须写明脱敏边界。 */
export interface QualitySampleSet {
  collected: boolean;
  /** 样本是否已脱敏；展示层必须同时给出 redaction 边界说明。 */
  redacted: boolean;
  columns: string[];
  rows: string[][];
  redaction: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface QualityCheckResult {
  id: string;
  ruleId: string;
  status: QualityResultStatus;
  actualValue: number | null;
  expectedValue: number | null;
  threshold: QualityThreshold;
  executedAt?: string | null;
  durationMs: number;
  dataWindow: string;
  totalRows: number;
  failedRows: number;
  failedRatio: number | null;
  samples: QualitySampleSet;
  consecutiveFailures: number;
  lastRecoveredAt?: string | null;
  note: string;
  evidence: EvidenceMeta;
}

export interface QualityTrendPoint {
  windowStart?: string | null;
  label: string;
  passRate: number | null;
  failedRules: number;
  warningRules: number;
  evaluatedRules: number;
  notRunRules: number;
}

export interface QualityTrend {
  window: string;
  sampleInterval: string;
  minSamples: number;
  availableSamples: number;
  baselineState: QualityBaselineState;
  note: string;
  points: QualityTrendPoint[];
  evidence: EvidenceMeta;
}

export interface QualityDrift {
  state: QualityDriftState;
  metric: string;
  currentValue: number | null;
  baselineValue: number | null;
  deviationPoints: number | null;
  minSamples: number;
  availableSamples: number;
  thresholdPoints: number;
  note: string;
  evidence: EvidenceMeta;
}

export interface QualityScoreWeight {
  status: QualityResultStatus;
  weight: number;
  ruleCount: number;
}

export interface QualityScore {
  scoreState: QualityScoreState;
  value: number | null;
  scoreFormula: string;
  scoreEvidence: EvidenceMeta;
  isEstimate: boolean;
  source: string;
  enabledRuleCount: number;
  evaluatedRuleCount: number;
  notRunRuleCount: number;
  passingRuleCount: number;
  warningRuleCount: number;
  failingRuleCount: number;
  partial: boolean;
  weights: QualityScoreWeight[];
}

export interface QualityDimensionCoverage {
  dimension: QualityDimension;
  ruleCount: number;
  enabledRuleCount: number;
  covered: boolean;
  note: string;
}

export interface QualityAffectedProduct {
  id: string;
  businessName: string;
  owner: string;
  reason: string;
}

export interface QualityAssetCoverage {
  ruleCount: number;
  enabledRuleCount: number;
  evaluatedRuleCount: number;
  passingRuleCount: number;
  warningRuleCount: number;
  failedRuleCount: number;
  notRunRuleCount: number;
  openIncidentCount: number;
  unacknowledgedIncidentCount: number;
  consecutiveFailures: number;
  lastRecoveredAt?: string | null;
  affectedProducts: QualityAffectedProduct[];
}

export interface QualityFollowUp {
  id: string;
  action: string;
  owner: string;
  status: QualityFollowUpStatus;
  /** 本步骤只展示建议，不执行任何自动修复；该字段必须始终为 false。 */
  executed: boolean;
  note: string;
}

export interface QualityIncidentEvent {
  stage: QualityTimelineStage;
  label: string;
  at?: string | null;
  actor: string;
  detail: string;
  completed: boolean;
}

export interface QualityIncident {
  id: string;
  assetId: string;
  title: string;
  severity: QualityIncidentSeverity;
  owner: string;
  status: QualityIncidentStatus;
  ackStatus: QualityAckStatus;
  acknowledgedAt?: string | null;
  acknowledgedBy: string;
  detectedAt?: string | null;
  resolvedAt?: string | null;
  timeline: QualityIncidentEvent[];
  affectedAssetIds: string[];
  affectedDataProducts: DataProduct[];
  ruleIds: string[];
  pipelineRunIds: string[];
  queryIds: string[];
  schemaChangeIds: string[];
  rootCause: string;
  followUps: QualityFollowUp[];
  note: string;
  evidence: EvidenceMeta;
}

/** 资产质量页签的完整明细，对应 GET /api/v1/assets/{id}/quality 的 Record[AssetQuality]。 */
export interface AssetQuality {
  assetId: string;
  assetName: string;
  score: QualityScore;
  rules: QualityRule[];
  results: QualityCheckResult[];
  trend: QualityTrend;
  drift: QualityDrift;
  dimensions: QualityDimensionCoverage[];
  incidents: QualityIncident[];
  coverage: QualityAssetCoverage;
  note: string;
  evidence: EvidenceMeta;
}

export interface QualityCoverageGap {
  assetId: string;
  assetName: string;
  owner: string;
  productId: string;
  description: string;
}

/** 全局质量覆盖率，对应 GET /api/v1/quality/coverage 的 Record[QualityCoverage]。 */
export interface QualityCoverage {
  coreTableTotal: number;
  tablesWithRules: number;
  ruleCoverageRatio: number;
  assetsWithoutRules: QualityCoverageGap[];
  totalRuleCount: number;
  enabledRuleCount: number;
  evaluatedRuleCount: number;
  notRunRuleCount: number;
  passingRuleCount: number;
  warningRuleCount: number;
  failedRuleCount: number;
  affectedProductCount: number;
  affectedProducts: QualityAffectedProduct[];
  openIncidentCount: number;
  unacknowledgedIncidentCount: number;
  coverageFormula: string;
  scoreFormula: string;
  note: string;
  evidence: EvidenceMeta;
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

/* ---------------------------------------------------------------------------
 * 步骤 12：开放表格式互操作与责任边界。
 * 与 internal/control/interop.go 的 JSON 契约严格镜像：每个区块独立 collected + 证据，
 * 未采集与未界定都不能被展示成健康或「平台默认负责」。
 * ------------------------------------------------------------------------- */

export type InteropCatalogType = 'iceberg-rest' | 'hive-metastore' | 'aws-glue' | 'self-hosted';
export type InteropMetadataPointerManager = 'local-catalog' | 'remote-rest-catalog' | 'table-owner' | 'not-collected';
export type InteropStorageSystem = 'rustfs' | 's3' | 'external-object-storage';
export type InteropAccessPath = 'native' | 'rest-catalog' | 'external-catalog' | 'fdw';
export type InteropCredentialMode = 'vended-credentials' | 'static-key-reference' | 'none' | 'not-collected';
export type InteropCatalogSyncMode = 'polling' | 'rest-catalog-events' | 'none';
/** 同步四态：未配置 / 失败 / 未采集必须严格区分，synchronized 表示最近一次成功。 */
export type InteropCatalogSyncState = 'synchronized' | 'not-configured' | 'failed' | 'not-collected';
export type InteropEgressRiskLevel = 'none' | 'low' | 'medium' | 'high';
/** undefined 是显式的「未界定」，不能默认回落到 local-platform。 */
export type InteropResponsibilityOwner = 'local-platform' | 'remote-catalog' | 'storage-provider' | 'data-owner' | 'undefined';
export type InteropResponsibilityArea = 'catalog-metadata' | 'data-files' | 'permission-policy' | 'backup' | 'fail-safe' | 'recovery' | 'maintenance';

export interface InteropBlock<T> {
  collected: boolean;
  reason?: string;
  value: T | null;
  evidence: EvidenceMeta;
}

export interface InteropCatalogOwnership {
  catalogType: InteropCatalogType;
  catalogOwner: string;
  metadataPointerManager: InteropMetadataPointerManager;
  databaseCount: number;
  tableCount: number;
  scopeNote: string;
  note: string;
}

export interface InteropStorageBoundary {
  dataLocationPrefix: string;
  metadataLocationPrefix: string;
  storageSystem: InteropStorageSystem;
  storageOwner: string;
  crossAccount: boolean;
  /** true 表示平台托管存储；false 表示外部存储边界。 */
  managedStorage: boolean;
  boundaryNote: string;
  note: string;
}

export interface InteropEngineAccess {
  engineId: string;
  engineName: string;
  accessPath: InteropAccessPath;
  readable: boolean;
  writable: boolean;
  credentialMode: InteropCredentialMode;
  /** 不可写时必须写明约束；空数组代表未说明。 */
  writeConstraints: string[];
  note: string;
}

export interface InteropEngineAccessMatrix {
  engines: InteropEngineAccess[];
  note: string;
}

export interface InteropTableTypeResponsibility {
  tableType: AssetTableType;
  count: number;
  /** 只登记确实存在于本地资产目录中的对象；远端对象只披露数量。 */
  localAssetIds: string[];
  storageOwner: InteropResponsibilityOwner;
  metadataOwner: InteropResponsibilityOwner;
  deleteOwner: InteropResponsibilityOwner;
  difference: string;
  note: string;
}

export interface InteropTableTypeSummary {
  tables: InteropTableTypeResponsibility[];
  note: string;
}

export interface InteropCatalogSyncError {
  code: string;
  message: string;
  occurredAt: string | null;
  retryable: boolean;
}

export interface InteropCatalogSync {
  mode: InteropCatalogSyncMode;
  state: InteropCatalogSyncState;
  stateReason: string;
  intervalSeconds: number | null;
  lastRefreshAt: string | null;
  lagSeconds: number | null;
  cursor: string;
  errors: InteropCatalogSyncError[];
  note: string;
}

export interface InteropWriteConflictState {
  conflictCount: number;
  lastConflictAt: string | null;
  commitFailureCount: number;
  failureReasons: string[];
  engines: string[];
  advisory: string;
  /** 恒为 true：互操作面板只给建议，不执行任何写入、回滚或重试。 */
  advisoryOnly: boolean;
  note: string;
}

export interface InteropCostBasis {
  basis: string;
  callsPerDay: number | null;
  costOwner: string;
  isEstimate: boolean;
  note: string;
}

export interface InteropEgressRisk {
  level: InteropEgressRiskLevel;
  crossCloud: boolean;
  crossRegion: boolean;
  publicInternet: boolean;
  requiresApproval: boolean;
  description: string;
  note: string;
}

export interface InteropCostAndEgressRisk {
  refreshCost: InteropCostBasis;
  queryCost: InteropCostBasis;
  egress: InteropEgressRisk;
  billingNote: string;
}

export interface InteropResponsibilityItem {
  area: InteropResponsibilityArea;
  owner: InteropResponsibilityOwner;
  ownerNote: string;
  detail: string;
  undefined: boolean;
}

export interface InteropResponsibilityMatrix {
  items: InteropResponsibilityItem[];
  definedCount: number;
  undefinedCount: number;
  note: string;
}

/** GET /api/v1/federation/connections/{id}/interop 的单对象载荷。 */
export interface InteropBoundary {
  connectionId: string;
  connectionName: string;
  connectionKind: 'catalog' | 'fdw';
  access: 'read-only' | 'read-write' | 'unverified';
  /** 只读意图是否已被远端强制验证；演示数据恒为 false。 */
  readOnlyIntentVerified: boolean;
  accessNote: string;
  catalogOwnership: InteropBlock<InteropCatalogOwnership>;
  storageBoundary: InteropBlock<InteropStorageBoundary>;
  engineAccess: InteropBlock<InteropEngineAccessMatrix>;
  tableTypes: InteropBlock<InteropTableTypeSummary>;
  catalogSync: InteropBlock<InteropCatalogSync>;
  writeConflicts: InteropBlock<InteropWriteConflictState>;
  costEgress: InteropBlock<InteropCostAndEgressRisk>;
  responsibilityMatrix: InteropBlock<InteropResponsibilityMatrix>;
  note: string;
  evidence: EvidenceMeta;
}

/* ---------------------------------------------------------------------------
 * 权限与访问领域模型（路线图 5.1.4），与 internal/control/access.go 严格镜像。
 * 全部通过独立 GET 返回，不进入 SSE 快照；未配置策略与未采集策略必须分开。
 * ------------------------------------------------------------------------- */

export type AccessObjectLevel = 'catalog' | 'schema' | 'table' | 'column';
export type AccessPrivilege = 'select' | 'insert' | 'update' | 'delete' | 'create' | 'drop' | 'alter' | 'all';
export type GranteeType = 'user' | 'group' | 'role' | 'service-account';

export interface Grantee {
  type: GranteeType | string;
  name: string;
}

export type AccessGrantSource = 'direct' | 'group' | 'role' | 'tag-policy';

export interface AccessGrantOrigin {
  source: AccessGrantSource | string;
  path: string[];
  grantedBy: string;
  grantedAt?: string | null;
  deny: boolean;
  tag?: string;
  note?: string;
}

/** 一个主体在某个对象上实际生效的权限；deny 优先于 allow。 */
export interface EffectiveGrant {
  grantee: Grantee;
  objectLevel: AccessObjectLevel | string;
  object: string;
  privilege: AccessPrivilege | string;
  allowed: boolean;
  explicitDeny: boolean;
  source: AccessGrantSource | string;
  sourcePath: string[];
  sources: AccessGrantOrigin[];
  grantedBy: string;
  grantedAt?: string | null;
  note?: string;
}

/** 策略配置状态：configured / not-configured / not-collected 三态不可混淆。 */
export type AccessPolicyState = 'configured' | 'not-configured' | 'not-collected';
/** 策略展示四态：已强制 / 已声明 / 未配置 / 未采集。 */
export type AccessPolicyDisplayState = 'enforced' | 'declared' | 'not-configured' | 'not-collected';

export interface AccessPolicyFamily<T> {
  state: AccessPolicyState | string;
  reason?: string;
  /** 仅在 state=configured 时有效：该类策略是否全部真正强制执行。 */
  enforced: boolean;
  items: T[];
  evidence: EvidenceMeta;
}

export interface AccessRowFilterPolicy {
  name: string;
  expression: string;
  scope: string;
  appliesTo: string[];
  enabled: boolean;
  enforced: boolean;
  note?: string;
}

export type AccessColumnMasking = 'full' | 'partial' | 'hash' | 'null';

export interface AccessColumnMaskPolicy {
  name: string;
  column: string;
  masking: AccessColumnMasking | string;
  appliesTo: string[];
  enabled: boolean;
  enforced: boolean;
  note?: string;
}

export interface AccessTagPolicy {
  name: string;
  tag: string;
  effect: string;
  appliesTo: string;
  privileges: AccessPrivilege[];
  enabled: boolean;
  enforced: boolean;
  note?: string;
}

export interface AccessProjectionRestriction {
  name: string;
  restriction: string;
  maxColumns?: number | null;
  allowedAggregations: string[];
  appliesTo: string[];
  enabled: boolean;
  enforced: boolean;
  note?: string;
}

export interface AccessPolicies {
  rowFilters: AccessPolicyFamily<AccessRowFilterPolicy>;
  columnMasks: AccessPolicyFamily<AccessColumnMaskPolicy>;
  tagPolicies: AccessPolicyFamily<AccessTagPolicy>;
  projectionRestrictions: AccessPolicyFamily<AccessProjectionRestriction>;
}

export interface AccessPolicySummary {
  families: number;
  enforced: number;
  declared: number;
  notConfigured: number;
  notCollected: number;
  enforcedItems: number;
  declaredItems: number;
}

export type AccessSensitiveTag = 'pii' | 'financial' | 'contact' | 'secret';
export type AccessClassificationSource = 'manual' | 'automated-scanner' | 'inherited-from-lineage';

export interface AccessSensitiveClassification {
  column: string;
  tag: AccessSensitiveTag | string;
  source: AccessClassificationSource | string;
  confidence: number;
  lastScannedAt?: string | null;
  note?: string;
  /** 由阈值计算：true 时只能展示为「低置信度建议」，不能当作确定结论。 */
  lowConfidence: boolean;
}

export interface AccessSensitivityScan {
  state: DataState;
  reason?: string;
  threshold: number;
  classifications: AccessSensitiveClassification[];
  lowConfidenceCount: number;
  note?: string;
  evidence: EvidenceMeta;
}

/** 聚合中可独立缺失的分块：collected / empty / not-collected。 */
export interface AccessSection<T> {
  state: DataState;
  reason?: string;
  items: T[];
  evidence: EvidenceMeta;
}

export type AccessPermissionChangeType = 'grant' | 'revoke' | 'deny' | 'revoke-deny' | 'modify';

export interface AccessPermissionChange {
  id: string;
  changedAt?: string | null;
  changedBy: string;
  grantee: Grantee;
  objectLevel: AccessObjectLevel | string;
  object: string;
  before: AccessPrivilege[];
  after: AccessPrivilege[];
  changeType: AccessPermissionChangeType | string;
  reason: string;
  evidence: EvidenceMeta;
}

export type AccessAction = 'select' | 'export';
export type AccessOutcome = 'allowed' | 'denied';

export interface AccessRecord {
  id: string;
  actor: string;
  actorRole: string;
  object: string;
  columns: string[];
  accessedAt?: string | null;
  sourceApp: string;
  /** null 表示结果规模未采集，不能当作 0 行。 */
  resultRows?: number | null;
  action: AccessAction | string;
  outcome: AccessOutcome | string;
  denialReason?: string;
  evidence: EvidenceMeta;
}

export type AccessCredentialType = 'vended' | 'static-secret-ref' | 'workload-identity';

export interface AccessCredentialInfo {
  type: AccessCredentialType | string;
  /** 只放引用，绝不放任何密钥值。 */
  secretRef: string;
  lastRotatedAt?: string | null;
  expiresAt?: string | null;
  rotationOwner: string;
  note?: string;
  evidence: EvidenceMeta;
}

export type AccessSourceIPPolicy = 'allowlist' | 'any' | 'not-collected';

export interface AccessNetworkBoundary {
  privateLink: boolean;
  proxy: string;
  sourceIPPolicy: AccessSourceIPPolicy | string;
  allowedCIDRs: string[];
  note?: string;
  evidence: EvidenceMeta;
}

/** GET /api/v1/assets/{id}/access 的单对象载荷。 */
export interface AssetAccess {
  assetId: string;
  assetName: string;
  effectiveGrants: AccessSection<EffectiveGrant>;
  policies: AccessPolicies;
  policySummary: AccessPolicySummary;
  sensitivity: AccessSensitivityScan;
  credential: AccessCredentialInfo;
  networkBoundary: AccessNetworkBoundary;
  accessRecordCount: number;
  deniedRecordCount: number;
  permissionChangeCount: number;
  note: string;
  evidence: EvidenceMeta;
}

export type AccessIntent = 'read-only' | 'read-write' | 'unverified';
export type AccessEffectiveMode = 'read-only' | 'read-write' | 'not-collected';
export type AccessConsistency = 'consistent' | 'inconsistent' | 'unverified';

export interface AccessEffectiveAccess {
  mode: AccessEffectiveMode | string;
  verified: boolean;
  source: string;
  note: string;
  grantees: EffectiveGrant[];
}

/** GET /api/v1/federation/connections/{id}/access 的单对象载荷。 */
export interface ConnectionAccessSummary {
  connectionId: string;
  connectionName: string;
  connectionKind: 'catalog' | 'fdw' | string;
  intent: AccessIntent | string;
  intentNote: string;
  effective: AccessEffectiveAccess;
  consistency: AccessConsistency | string;
  consistencyReason: string;
  note: string;
  evidence: EvidenceMeta;
}


/* ---------------------------------------------------------------------------
 * 使用与共享域模型（路线图 5.1.6、7.1、10.5，步骤 20）。
 * 与 internal/control/usage.go 严格镜像：全部为按需接口，不进入 2 秒 SSE 快照。
 * ------------------------------------------------------------------------- */

export type UsageConsumerKind = 'user' | 'role' | 'query' | 'dashboard' | 'application';

export interface UsageTrendPoint {
  label: string;
  startAt: string;
  endAt: string;
  queryCount: number;
  uniqueUsers: number;
  readBytes: number;
}

export interface UsageTrend {
  points: UsageTrendPoint[];
  samplingInterval: string;
  coverage: string;
  window: string;
  pointCount: number;
  totalQueryCount: number;
  note: string;
  evidence: EvidenceMeta;
}

export interface UsagePeakHour {
  hour: number;
  label: string;
  queryCount: number;
  uniqueUsers: number;
}

export interface UsagePeak {
  window: string;
  hours: UsagePeakHour[];
  peakHour: number | null;
  peakQueryCount: number;
  note: string;
  evidence: EvidenceMeta;
}

export interface UsageSummary {
  queryCount: number;
  uniqueUserCount: number;
  lastAccessedAt: string | null;
  readBytes: number;
  writtenBytes: number;
  readRows: number;
  peak: UsagePeak;
  trend: UsageTrend;
  note: string;
  evidence: EvidenceMeta;
}

export interface TopConsumer {
  kind: UsageConsumerKind;
  name: string;
  queryCount: number;
  lastAccessedAt: string | null;
  resultRows: number | null;
  note?: string;
  evidence: EvidenceMeta;
}

export interface UpstreamDependency {
  kind: string;
  id: string;
  name: string;
  nodeId: string;
  nodeName: string;
  role: 'writer' | 'source' | string;
  lastSeenAt: string | null;
  note: string;
  evidence: EvidenceMeta;
}

export interface UpstreamDependencies {
  items: UpstreamDependency[];
  state: DataState;
  reason?: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface DownstreamTeam {
  team: string;
  assetCount: number;
  consumers: string[];
  evidence: EvidenceMeta;
}

export interface DownstreamConsumers {
  teams: DownstreamTeam[];
  totalAssetCount: number;
  maskedCount: number;
  state: DataState;
  reason?: string;
  note: string;
  evidence: EvidenceMeta;
}

export type SharingObjectKind = 'internal-listing' | 'marketplace' | 'external-subscriber';
export type SharingScope = 'organization' | 'cross-account' | 'cross-organization';
export type SharingIntent = 'read-only' | 'read-write';
export type SharingRefreshState = 'synced' | 'pending' | 'failed' | 'not-configured' | 'not-collected';
export type SharingSubscriberStatus = 'active' | 'pending' | 'suspended';

export interface SharingSubscriber {
  id: string;
  accountId: string;
  displayName: string;
  status: SharingSubscriberStatus;
  subscribedAt: string | null;
  note: string;
}

export interface SharingObject {
  id: string;
  name: string;
  kind: SharingObjectKind;
  scope: SharingScope;
  intent: SharingIntent;
  refreshState: SharingRefreshState;
  lastSyncedAt: string | null;
  refreshReason: string;
  subscribers: SharingSubscriber[];
  subscriberCount: number;
  activeSubscriberCount: number;
  note: string;
  evidence: EvidenceMeta;
}

export type RiskType = 'long-unused' | 'no-owner' | 'no-quality-rules' | 'deprecated-with-consumers';
export type RiskLevel = 'high' | 'medium' | 'low';

export interface RiskAsset {
  assetId: string;
  assetName: string;
  namespace: string;
  owner: string;
  ownerSource: string;
  ownerMissing: boolean;
  ownerNote: string;
  hasQualityRules: boolean;
  qualityRuleCount: number;
  enabledQualityRuleCount: number;
  lastReadAt: string | null;
  idleDays: number;
  longUnused: boolean;
  unusedThresholdDays: number;
  thresholdNote: string;
  sharingObjectCount: number;
  activeSubscriberCount: number;
  deprecated: boolean;
  unconfirmedConsumerCount: number;
  risks: RiskType[];
  severity: RiskLevel;
  note: string;
  evidence: EvidenceMeta;
}

export type DeprecationStatus = 'active' | 'notice-sent' | 'awaiting-confirmation' | 'confirmed' | 'deprecated';

export interface DeprecationConsumer {
  name: string;
  kind: UsageConsumerKind;
  notifiedAt: string | null;
  confirmed: boolean;
  confirmedAt: string | null;
  note: string;
}

export interface DeprecationState {
  status: DeprecationStatus;
  catalogDeprecated: boolean;
  deprecatedAt: string | null;
  noticeSentAt: string | null;
  replacementAssetId: string;
  consumers: DeprecationConsumer[];
  confirmedCount: number;
  unconfirmedCount: number;
  nextAction: string;
  nextActionExecuted: boolean;
  note: string;
  evidence: EvidenceMeta;
}

export interface AssetUsage {
  assetId: string;
  assetName: string;
  namespace: string;
  summary: UsageSummary;
  topConsumers: TopConsumer[];
  upstream: UpstreamDependencies;
  downstream: DownstreamConsumers;
  deprecation: DeprecationState;
  note: string;
  evidence: EvidenceMeta;
}

export type DeprecationRequestAction = 'notify-consumers' | 'request-deprecation';
export type DeprecationRequestState = 'pending';

export interface DeprecationRequestImpact {
  deprecationStatus: DeprecationStatus;
  consumerCount: number;
  confirmedConsumerCount: number;
  unconfirmedConsumerCount: number;
  downstreamAssetCount: number;
  sharingObjectCount: number;
  activeSubscriberCount: number;
  plannedDeprecationAt: string | null;
  replacementAssetId: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface DeprecationRequest {
  requestId: string;
  assetId: string;
  assetName: string;
  action: DeprecationRequestAction;
  reason: string;
  requestedAt: string;
  requiresApproval: boolean;
  executed: boolean;
  state: DeprecationRequestState;
  impact: DeprecationRequestImpact;
  riskNotes: string[];
  executionNote: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface DeprecationRequestInput {
  action: DeprecationRequestAction;
  reason?: string;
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

/* ---------------------------------------------------------------------------
 * 运行域模型（路线图 5.3.1），与 internal/control/runs.go 严格镜像。
 * Pipeline Run、Task Run、Attempt、回填与重跑/回填申请都通过独立 GET/POST 返回，
 * 不进入 2 秒一次的 SSE 快照。重跑与回填只登记待审批申请，不会执行任何动作。
 * ------------------------------------------------------------------------- */

export type RunTrigger = 'manual' | 'schedule' | 'api' | 'event';
export type RunStatus = 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled' | 'skipped';
export type RunScheduleState = 'scheduled' | 'paused';
export type BackfillStatus = 'pending' | 'awaiting-approval' | 'running' | 'completed' | 'rejected';
export type BackfillWriteMode = 'overwrite' | 'append';
export type TaskDAGState = 'complete' | 'empty' | 'cycle-detected';
export type RunRequestKind = 'rerun' | 'backfill';
export type RunRequestState = 'pending';

export interface RunResourceUsage {
  parallelism: number;
  slotSeconds: number;
  cpuCoreSeconds: number;
  peakMemoryMiB: number;
  shuffleBytes: number;
  note: string;
  evidence: EvidenceMeta;
}

export interface RunAttempt {
  attemptId: string;
  index: number;
  status: RunStatus;
  /** 明确写出“为什么重试”；首次 Attempt 为空字符串。 */
  retryReason: string;
  startedAt?: string | null;
  finishedAt?: string | null;
  durationMs: number;
  errorCode?: string;
  errorMessage?: string;
  logExcerpt: string[];
  evidence: EvidenceMeta;
}

export interface TaskRun {
  taskId: string;
  name: string;
  status: RunStatus;
  startedAt?: string | null;
  finishedAt?: string | null;
  durationMs: number;
  input: string;
  output: string;
  inputRows: number;
  outputRows: number;
  dependsOn: string[];
  attempt: number;
  failureLog: string[];
  skipReason?: string;
  evidence: EvidenceMeta;
}

export interface BackfillProgress {
  coveredPartitionCount: number;
  totalPartitionCount: number;
  coveredRows: number;
  estimatedTotalRows: number;
  percent: number;
}

export interface BackfillGuard {
  idempotencyKey: string;
  writeMode: BackfillWriteMode;
  writeModeLabel: string;
  dedupeColumns: string[];
  duplicateWritesBlocked: boolean;
  description: string;
}

export interface Backfill {
  backfillId: string;
  pipelineId: string;
  runId?: string;
  windowStart?: string | null;
  windowEnd?: string | null;
  inputParameters: Record<string, string>;
  progress: BackfillProgress;
  coveredPartitions: string[];
  pendingPartitions: string[];
  guard: BackfillGuard;
  estimatedAffectedRows: number;
  status: BackfillStatus;
  note: string;
  evidence: EvidenceMeta;
}

export interface PipelineRun {
  runId: string;
  pipelineId: string;
  pipelineName: string;
  outputAssetId: string;
  trigger: RunTrigger;
  status: RunStatus;
  scheduleState: RunScheduleState;
  queuedAt?: string | null;
  startedAt?: string | null;
  finishedAt?: string | null;
  durationMs: number;
  inputRows: number;
  outputRows: number;
  inputBytes: number;
  outputBytes: number;
  inputSnapshot: string;
  outputSnapshot: string;
  partitions: string[];
  attemptCount: number;
  lastSuccessAt?: string | null;
  consecutiveFailures: number;
  nextRunAt?: string | null;
  failureSummary: string;
  resources: RunResourceUsage;
  attempts: RunAttempt[];
  taskRuns: TaskRun[];
  backfill?: Backfill | null;
  evidence: EvidenceMeta;
}

export interface PipelineRunSummary {
  runId: string;
  pipelineId: string;
  pipelineName: string;
  trigger: RunTrigger;
  status: RunStatus;
  queuedAt?: string | null;
  startedAt?: string | null;
  finishedAt?: string | null;
  durationMs: number;
  inputRows: number;
  outputRows: number;
  attemptCount: number;
  taskCount: number;
  failureSummary: string;
  hasBackfill: boolean;
}

export interface RunRelatedAsset {
  assetId: string;
  name: string;
  namespace: string;
  role: string;
  snapshotId: string;
}

export interface RunDownstreamImpact {
  outputAssetId: string;
  downstreamAssetCount: number;
  maskedDownstreamCount: number;
  downstreamAssets: string[];
  /** false 表示无法评估（资产不在演示血缘图内），此时 0 不代表“没有下游”。 */
  evaluated: boolean;
  note: string;
  evidence: EvidenceMeta;
}

export interface RunFailureLog {
  scope: 'attempt' | 'task' | string;
  attemptId?: string;
  taskId?: string;
  level: string;
  message: string;
  lines: string[];
  evidence: EvidenceMeta;
}

export interface TaskDAGNode {
  taskId: string;
  name: string;
  status: RunStatus;
  /** -1 表示因依赖环无法确定层级。 */
  level: number;
  durationMs: number;
  dependsOn: string[];
  critical: boolean;
}

export interface TaskDAGEdge {
  from: string;
  to: string;
}

export interface TaskDependencyGap {
  taskId: string;
  missingDependency: string;
}

export interface TaskDAG {
  state: TaskDAGState;
  nodes: TaskDAGNode[];
  edges: TaskDAGEdge[];
  levels: string[][];
  criticalPath: string[];
  criticalPathDurationMs: number;
  parallelBranches: string[][];
  maxLevel: number;
  missingDependencies: TaskDependencyGap[];
  cycleNodes: string[];
  degraded: boolean;
  reason?: string;
}

export interface PipelineRunDetail {
  run: PipelineRun;
  dag: TaskDAG;
  failureLogs: RunFailureLog[];
  relatedAssets: RunRelatedAsset[];
  downstreamImpact: RunDownstreamImpact;
  note: string;
  evidence: EvidenceMeta;
}

export interface BackfillSummary {
  backfillId: string;
  status: BackfillStatus;
  windowStart?: string | null;
  windowEnd?: string | null;
  progressPercent: number;
  note: string;
  evidence: EvidenceMeta;
}

export interface PipelineRunHealth {
  pipelineId: string;
  pipelineName: string;
  scheduleState: RunScheduleState;
  lastSuccessAt?: string | null;
  consecutiveFailures: number;
  nextRunAt?: string | null;
  /** null 表示没有可判定的运行样本，前端必须显示“未采集”而不是 0%。 */
  successRate: number | null;
  successRateSample: number;
  successRateWindow: string;
  runsLast24h: number;
  totalRuns: number;
  lastBackfill?: BackfillSummary | null;
  note: string;
  evidence: EvidenceMeta;
}

export interface RunRequestInput {
  kind: RunRequestKind;
  runId?: string;
  windowStart?: string;
  windowEnd?: string;
  partitionFilter?: string;
}

export interface RunRequestImpact {
  affectedPartitions: string[];
  affectedPartitionCount: number;
  outputSnapshot: string;
  outputSnapshotNote: string;
  downstreamAssetCount: number;
  downstreamAssets: string[];
  maskedDownstreamCount: number;
  estimatedAffectedRows: number;
  estimateNote: string;
  impactEvaluated: boolean;
  impactNote: string;
  evidence: EvidenceMeta;
}

export interface RunRequest {
  requestId: string;
  pipelineId: string;
  kind: RunRequestKind;
  targetRunId?: string;
  windowStart?: string | null;
  windowEnd?: string | null;
  partitionFilter?: string;
  requestedAt: string;
  requiresApproval: boolean;
  /** 本步骤只会返回 false；申请绝不执行。 */
  executed: boolean;
  state: RunRequestState;
  impact: RunRequestImpact;
  note: string;
  evidence: EvidenceMeta;
}
/* ---------------------------------------------------------------------------
 * 流处理正确性域模型（路线图 5.3.2），与 internal/control/streaming.go 严格镜像。
 * lag、CDC 位点、watermark、checkpoint、savepoint、backpressure、exactly-once 覆盖与
 * DLQ 都通过独立 GET/POST 返回，不进入 2 秒一次的 SSE 快照。
 * 重放只做影响分析并登记待审批申请：requiresApproval 恒为 true、executed 恒为 false。
 * ------------------------------------------------------------------------- */

export type StreamingOperationalState = 'healthy' | 'lag-rising' | 'watermark-delay' | 'backpressure' | 'paused';
export type StreamingSourcePositionType = 'postgres-wal' | 'mysql-binlog' | 'kafka-offset';
export type CheckpointStatus = 'completed' | 'failed' | 'timeout' | 'aborted' | 'in-progress';
export type ExactlyOnceStage = 'source' | 'operator' | 'sink';
export type ExactlyOnceVerdict = 'verified' | 'partial' | 'configured-only' | 'unverified';
export type BackpressureLevel = 'ok' | 'low' | 'high' | 'critical';
export type ReplaySource = 'offset' | 'savepoint';
export type ReplayRequestState = 'pending';
export type RestoreDrillResult = 'succeeded' | 'failed' | 'not-run';
export type DuplicateWriteRisk = 'low' | 'medium' | 'high' | 'unknown';

/** 区块包装：collected=false 时 value 必为 null，reason 说明未采集原因。 */
export interface StreamingBlock<T> {
  collected: boolean;
  reason?: string;
  value: T | null;
  evidence: EvidenceMeta;
}

export interface ConsumerLagPartition {
  partitionId: number;
  offset: number;
  committedOffset: number;
  lag: number;
  isMaxLag: boolean;
}

export interface ConsumerLag {
  topic: string;
  consumerGroup: string;
  partitions: ConsumerLagPartition[];
  totalLag: number;
  maxLagPartitionId: number | null;
  maxLag: number;
  peakLagAt?: string | null;
  collectedAt?: string | null;
  lagTrend: string;
  trendSamples: number[];
  sourceLabel: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface SourceProgress {
  sourceType: StreamingSourcePositionType;
  sourceName: string;
  lsn?: string;
  consumedLsn?: string;
  binlogFile?: string;
  binlogPosition: number;
  consumedBinlogFile?: string;
  consumedBinlogPosition: number;
  partition: number;
  sourceOffset: number;
  consumedOffset: number;
  lagSeconds: number;
  currentPosition: string;
  consumedPosition: string;
  positionSource: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface WatermarkState {
  currentWatermark?: string | null;
  eventTimeLagSeconds: number;
  outOfOrderRecords: number;
  lateRecords: number;
  /** 配置定义（CONFIG 语义），不是运行时验证结论。 */
  allowedLatenessSeconds: number;
  allowedLatenessSource: string;
  lastThresholdExceededAt?: string | null;
  observationWindow: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface CheckpointEntry {
  checkpointId: string;
  triggeredAt?: string | null;
  durationMs: number;
  sizeBytes: number;
  status: CheckpointStatus;
  failureReason?: string;
  consecutiveFailures: number;
}

export interface StateSizeSample {
  sampleIndex: number;
  sizeBytes: number;
}

export interface StateSizeTrend {
  window: string;
  sampleIntervalSeconds: number;
  samples: StateSizeSample[];
  note: string;
  evidence: EvidenceMeta;
}

export interface CheckpointHistory {
  checkpoints: CheckpointEntry[];
  latestCheckpointId: string;
  consecutiveFailures: number;
  failedCount: number;
  timeoutCount: number;
  abortedCount: number;
  lastFailureReason: string;
  stateBackend: string;
  stateSizeTrend: StateSizeTrend;
  note: string;
  evidence: EvidenceMeta;
}

export interface RestorePoint {
  savepointId: string;
  createdAt?: string | null;
  sizeBytes: number;
  trigger: string;
  resumable: boolean;
  note?: string;
}

export interface RestoreDrill {
  drilledAt?: string | null;
  result: RestoreDrillResult;
  durationMs: number;
  restoredFrom: string;
  note: string;
}

export interface RecoveryEstimate {
  affectedPartitions: string[];
  duplicateWriteRisk: DuplicateWriteRisk;
  duplicateWriteNote: string;
  estimatedRows: number;
  downstreamAssetCount: number;
  note: string;
}

export interface SavepointState {
  latestSavepoint?: RestorePoint | null;
  restorePoints: RestorePoint[];
  lastDrill?: RestoreDrill | null;
  recoveryEstimate: RecoveryEstimate;
  note: string;
  evidence: EvidenceMeta;
}

export interface SubtaskLoad {
  subtaskIndex: number;
  busyPercent: number;
}

export interface BackpressureState {
  level: BackpressureLevel;
  busyPercent: number;
  idlePercent: number;
  subtasks: SubtaskLoad[];
  busiestSubtask: number | null;
  idlestSubtask: number | null;
  /** 最忙 / 最闲 busy 率；0 表示存在 0 负载 subtask，倾斜比不可计算。 */
  skewRatio: number;
  window: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface ExactlyOnceSegment {
  stage: ExactlyOnceStage;
  name: string;
  /** 配置意图：只说明“希望采用什么语义”，不能当成已验证。 */
  configIntent: string;
  configSource: string;
  verified: boolean;
  verificationMethod: string;
  verificationNote: string;
  lastVerifiedAt?: string | null;
}

export interface ExactlyOnceCoverage {
  segments: ExactlyOnceSegment[];
  verdict: ExactlyOnceVerdict;
  configIntentCount: number;
  verifiedSegmentCount: number;
  note: string;
  evidence: EvidenceMeta;
}

export interface DeadLetterSample {
  sampleId: string;
  failureKind: string;
  recordedAt?: string | null;
  maskedMessage: string;
  maskedFields: string[];
  maskApplied: boolean;
  note?: string;
}

export interface DeadLetterRecords {
  topic: string;
  recordCount: number;
  schemaIncompatibleCount: number;
  lastRecordAt?: string | null;
  samples: DeadLetterSample[];
  /** 仅建议，未执行任何修复、清理或重放动作。 */
  handlingSuggestions: string[];
  note: string;
  evidence: EvidenceMeta;
}

export interface StreamingCorrectness {
  pipelineId: string;
  pipelineName: string;
  pipelineStatus: string;
  operationalState: StreamingOperationalState;
  summary: string;
  consumerLag: StreamingBlock<ConsumerLag>;
  sourceProgress: StreamingBlock<SourceProgress>;
  watermark: StreamingBlock<WatermarkState>;
  checkpoints: StreamingBlock<CheckpointHistory>;
  savepoints: StreamingBlock<SavepointState>;
  backpressure: StreamingBlock<BackpressureState>;
  exactlyOnce: StreamingBlock<ExactlyOnceCoverage>;
  deadLetter: StreamingBlock<DeadLetterRecords>;
  note: string;
  evidence: EvidenceMeta;
}

/** 从 offset 或 savepoint 重放的影响分析；requiresApproval 恒为 true、executed 恒为 false。 */
export interface ReplayImpact {
  pipelineId: string;
  source: ReplaySource;
  target: string;
  checkpointId?: string;
  offset?: number;
  partitionId?: number;
  affectedPartitions: string[];
  affectedPartitionCount: number;
  duplicateWriteRisk: DuplicateWriteRisk;
  duplicateWriteNote: string;
  outputSnapshot: string;
  outputSnapshotNote: string;
  downstreamAssetCount: number;
  downstreamAssets: string[];
  maskedDownstreamCount: number;
  impactEvaluated: boolean;
  impactNote: string;
  estimatedRows: number;
  estimateNote: string;
  requiresApproval: boolean;
  executed: boolean;
  note: string;
  evidence: EvidenceMeta;
}

export interface ReplayRequestInput {
  source: ReplaySource;
  checkpointId?: string;
  offset?: number;
  reason: string;
}

export interface ReplayRequest {
  requestId: string;
  pipelineId: string;
  source: ReplaySource;
  checkpointId?: string;
  offset?: number;
  reason: string;
  requestedAt: string;
  requiresApproval: boolean;
  /** 本步骤只会返回 false；重放申请绝不执行。 */
  executed: boolean;
  state: ReplayRequestState;
  impact: ReplayImpact;
  note: string;
  evidence: EvidenceMeta;
}

/* ---------------------------------------------------------------------------
 * 通用 SQL 查询历史与查询工作负载（路线图 5.2.2），
 * 与 internal/control/queries.go 严格镜像。
 * 查询列表 / 详情 / 排行榜 / 过滤器都通过独立 GET 返回，不进入 2 秒 SSE 快照。
 * 通用查询历史不是联邦 X-Ray：X-Ray 是单次 FDW 查询的阶段透视，
 * 这里的 federation 只是「来源应用」的一个取值。
 * 成本一律是单查询粒度的估算（estimate-not-bill），最长可能有 72 小时延迟。
 * ------------------------------------------------------------------------- */

export type QueryStatus = 'queued' | 'compiling' | 'running' | 'succeeded' | 'failed' | 'cancelled' | 'timed-out';
export type QuerySourceApp = 'bi' | 'sql-editor' | 'api' | 'federation';
export type QuerySort = 'recent' | 'duration-desc' | 'scanned-desc';
export type QueryLeaderboardWindow = '1h' | '24h' | '7d';
export type QueryCostBasis = 'scanned-bytes' | 'runtime';
export type QueryStageType = 'scan' | 'filter' | 'shuffle' | 'join' | 'aggregate' | 'window' | 'sort' | 'limit' | 'exchange' | 'write';

export interface QueryRun {
  queryId: string;
  sqlText: string;
  fingerprint: string;
  status: QueryStatus;
  submittedBy: string;
  role: string;
  sourceApp: QuerySourceApp;
  sourceAppName: string;
  database: string;
  schema: string;
  warehouse: string;
  computeUnit: string;
  queuedAt?: string | null;
  startedAt?: string | null;
  finishedAt?: string | null;
  queueMs: number;
  compileMs: number;
  executionMs: number;
  durationMs: number;
  returnedRows: number;
  retryCount: number;
  errorCode?: string;
  errorMessage?: string;
  cancelReason?: string;
  timeoutReason?: string;
  scannedBytes: number;
  scannedTables: string[];
  evidence: EvidenceMeta;
}

export interface QueryRunSummary {
  queryId: string;
  fingerprint: string;
  status: QueryStatus;
  submittedBy: string;
  role: string;
  sourceApp: QuerySourceApp;
  sourceAppName: string;
  database: string;
  warehouse: string;
  queuedAt?: string | null;
  startedAt?: string | null;
  durationMs: number;
  scannedBytes: number;
  returnedRows: number;
  retryCount: number;
  scannedTables: string[];
  failureNote: string;
}

export interface QueryScannedTable {
  tableName: string;
  assetId?: string;
  scannedPartitions: number;
  totalPartitions: number;
  scannedFiles: number;
  totalFiles: number;
  scannedBytes: number;
}

export interface QueryIO {
  scannedTables: QueryScannedTable[];
  scannedPartitions: number;
  totalPartitions: number;
  scannedFiles: number;
  totalFiles: number;
  scannedBytes: number;
  returnedBytes: number;
  partitionPruningRate: number;
  filePruningRate: number;
  cacheHitRate: number;
  materializedViewHitRate: number;
  materializedViews: string[];
  note: string;
  evidence: EvidenceMeta;
}

export interface QueryResources {
  shuffleBytes: number;
  spillBytes: number;
  networkBytes: number;
  peakMemoryMiB: number;
  cpuTimeMs: number;
  concurrency: number;
  note: string;
  evidence: EvidenceMeta;
}

export interface QueryStage {
  stageId: string;
  name: string;
  type: QueryStageType;
  durationMs: number;
  rows: number;
  bytes: number;
  slowest: boolean;
  note?: string;
}

/** 算子耗时是自耗时（不含子节点），所以最耗时节点可能位于深层而不是根节点。 */
export interface QueryOperatorProfile {
  nodeId: string;
  name: string;
  type: QueryStageType;
  durationMs: number;
  rows: number;
  outputBytes: number;
  slowest: boolean;
  children: QueryOperatorProfile[];
}

export interface QueryOperatorTree {
  roots: QueryOperatorProfile[];
  slowestNodeId?: string;
  slowestNodeName?: string;
  slowestNodeDurationMs: number;
  slowestNodeDepth: number;
  totalSelfDurationMs: number;
  maxDepth: number;
  nodeCount: number;
  degraded: boolean;
  note: string;
  evidence?: EvidenceMeta;
}

export interface QueryCostEstimate {
  available: boolean;
  currency: string;
  estimatedCost: number;
  basis: QueryCostBasis;
  basisLabel: string;
  unitPrice: number;
  unit: string;
  quantity: number;
  quantityUnit: string;
  isEstimate: boolean;
  /** 固定为 estimate-not-bill：估算不是账单。 */
  billingStatus: string;
  billingNote: string;
  dataDelayHours: number;
  delayNote: string;
  costDomainNote: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface QueryFingerprintPoint {
  queryId: string;
  status: QueryStatus;
  startedAt?: string | null;
  durationMs: number;
  scannedBytes: number;
}

export interface QueryFingerprintComparison {
  available: boolean;
  changeRate: number;
  currentWindowLabel: string;
  previousWindowLabel: string;
  currentSampleCount: number;
  previousSampleCount: number;
  currentAverageMs: number;
  previousAverageMs: number;
  note: string;
}

export interface QueryFingerprintStats {
  fingerprint: string;
  normalizedSql: string;
  executionCount: number;
  completedCount: number;
  averageDurationMs: number;
  maxDurationMs: number;
  latestDurationMs: number;
  latestQueryId?: string;
  latestStartedAt?: string | null;
  trendWindow: string;
  sampleIntervalSeconds: number;
  trend: QueryFingerprintPoint[];
  comparison: QueryFingerprintComparison;
  degraded: boolean;
  degradeNote: string;
  note: string;
  evidence: EvidenceMeta;
}

/** rank 为 0 表示样本不足、没有确定性排名。 */
export interface QueryLeaderboardEntry {
  rank: number;
  queryId: string;
  status: QueryStatus;
  submittedBy: string;
  role: string;
  warehouse: string;
  database: string;
  sourceApp: QuerySourceApp;
  startedAt?: string | null;
  durationMs: number;
  scannedBytes: number;
  returnedRows: number;
  failureNote?: string;
}

export interface QueryLeaderboardList {
  kind: 'slow' | 'failed' | 'high-scan';
  title: string;
  window: QueryLeaderboardWindow;
  windowLabel: string;
  sampleSize: number;
  minimumSample: number;
  sortBasis: string;
  insufficientSample: boolean;
  reason?: string;
  items: QueryLeaderboardEntry[];
  note: string;
  evidence: EvidenceMeta;
}

export interface QueryLeaderboard {
  window: QueryLeaderboardWindow;
  windowLabel: string;
  minimumSample: number;
  slow: QueryLeaderboardList;
  failed: QueryLeaderboardList;
  highScan: QueryLeaderboardList;
  note: string;
  evidence: EvidenceMeta;
}

export interface QueryFilterOption {
  value: string;
  label: string;
  count: number;
}

export interface QueryFilterTimeRange {
  earliest?: string | null;
  latest?: string | null;
  note: string;
}

export interface QueryFilterOptions {
  users: QueryFilterOption[];
  roles: QueryFilterOption[];
  warehouses: QueryFilterOption[];
  databases: QueryFilterOption[];
  statuses: QueryFilterOption[];
  timeRange: QueryFilterTimeRange;
  totalQueries: number;
  note: string;
  evidence: EvidenceMeta;
}

export interface QueryErrorEntry {
  code: string;
  message: string;
  category: string;
  stageId?: string;
  retryable: boolean;
  occurredAt?: string | null;
  evidence: EvidenceMeta;
}

export interface QueryRetry {
  attempt: number;
  status: QueryStatus;
  startedAt?: string | null;
  finishedAt?: string | null;
  durationMs: number;
  reason?: string;
  errorCode?: string;
  errorMessage?: string;
  evidence: EvidenceMeta;
}

export interface QueryRelatedAsset {
  assetId: string;
  name: string;
  namespace: string;
  role: string;
  scannedBytes: number;
  scannedPartitions: number;
}

/** 查询 ID 在步骤 05 血缘中作为 producerId 出现时的跨页证据链。 */
export interface QueryLineageLink {
  producerId: string;
  producerKind: LineageProducer;
  fromNodeId: string;
  toNodeId: string;
  fromName: string;
  toName: string;
  evidence: EvidenceMeta;
}

export interface QueryRunDetail {
  query: QueryRun;
  io: QueryIO;
  resources: QueryResources;
  stages: QueryStage[];
  operatorTree: QueryOperatorTree;
  cost: QueryCostEstimate;
  fingerprint: QueryFingerprintStats;
  errors: QueryErrorEntry[];
  retries: QueryRetry[];
  relatedAssets: QueryRelatedAsset[];
  lineageLinks: QueryLineageLink[];
  note: string;
  evidence: EvidenceMeta;
}

// =============================================================================
// 步骤 10 · 长期历史、降采样、保留期、数据缺口与跨组件因果证据
// 与 internal/control/history.go 的 JSON 结构严格镜像。
// =============================================================================

export type HistoryGranularity = 'minute' | 'hour' | 'day';

/** 时间戳来源：本地时钟 / 生成器时间 / 演示种子。 */
export type HistoryTimestampSource = 'local-clock' | 'generator-time' | 'demo-seed';

/**
 * 一个历史数据点。缺口点没有 value（gap=true），前端必须据此断开曲线，
 * 不得插值或补 0。
 */
export interface HistoryPoint {
  timestamp: string;
  value?: number | null;
  samples: number;
  expectedSamples: number;
  coverage?: number | null;
  minValue?: number | null;
  maxValue?: number | null;
  gap: boolean;
  gapReason?: string;
  origin: EvidenceOrigin;
}

export interface HistoryGap {
  from: string;
  to: string;
  reason: string;
  missingBuckets: number;
  origin: EvidenceOrigin;
}

export interface HistoryRangeInfo {
  from?: string | null;
  to?: string | null;
  points: number;
  gaps: number;
  buckets: number;
  origin: EvidenceOrigin;
  demoPoints: number;
}

export interface HistoryRetentionInfo {
  granularity: HistoryGranularity;
  label: string;
  hours: number;
  note: string;
}

export interface HistorySamplingInfo {
  rawIntervalSeconds: number;
  recorderIntervalSeconds: number;
  bucketSeconds: number;
  expectedSamplesPerBucket: number;
}

export interface HistoryDownsampleRule {
  input: string;
  output: string;
  value: string;
  minMax: string;
  samples: string;
  gapPolicy: string;
  idempotent: string;
  summary: string;
}

export type HistoryComparisonState = 'sufficient' | 'insufficient-samples' | 'not-collected' | 'zero-baseline';

export interface HistoryComparisonWindow {
  from: string;
  to: string;
  points: number;
  samples: number;
  gaps: number;
  mean?: number | null;
  min?: number | null;
  max?: number | null;
  coverage?: number | null;
}

export interface HistoryChange {
  absolute: number;
  percent?: number | null;
  direction: 'up' | 'down' | 'flat';
}

export interface HistoryComparisonEntry {
  kind: string;
  label: string;
  state: HistoryComparisonState;
  reason?: string;
  current: HistoryComparisonWindow;
  baseline: HistoryComparisonWindow;
  change?: HistoryChange | null;
}

export interface HistoryComparison {
  granularity: HistoryGranularity;
  minimumSamples: number;
  comparisons: HistoryComparisonEntry[];
  note: string;
}

export interface HistorySeriesStats {
  points: number;
  gapMarkers: number;
  samples: number;
  expectedSamples: number;
  coverage?: number | null;
  demoPoints: number;
  livePoints: number;
  firstPoint?: string | null;
  lastPoint?: string | null;
}

export interface HistoryRequestedRange {
  from: string;
  to: string;
  requestedTo: string;
  defaulted: boolean;
  clamped: boolean;
  note?: string;
}

export interface HistorySeries {
  metric: string;
  metricLabel: string;
  granularity: HistoryGranularity;
  unit: string;
  points: HistoryPoint[];
  gaps: HistoryGap[];
  range: HistoryRequestedRange;
  available: HistoryRangeInfo;
  retention: HistoryRetentionInfo;
  sampling: HistorySamplingInfo;
  downsample: HistoryDownsampleRule;
  comparison: HistoryComparison;
  timestampSource: HistoryTimestampSource;
  timestampSourceLabel: string;
  stats: HistorySeriesStats;
  demoSeed: boolean;
  evidence: EvidenceMeta;
}

export interface HistoryMetricInfo {
  id: string;
  label: string;
  unit: string;
  description: string;
  granularities: HistoryGranularity[];
  retention: Record<HistoryGranularity, HistoryRetentionInfo>;
  sampling: Record<HistoryGranularity, HistorySamplingInfo>;
  downsample: Record<HistoryGranularity, HistoryDownsampleRule>;
  available: Record<HistoryGranularity, HistoryRangeInfo>;
  evidence: EvidenceMeta;
}

export type CorrelationNodeKind = 'run' | 'query' | 'lineage-edge' | 'asset-snapshot' | 'pipeline';

export interface CorrelationNode {
  id: string;
  kind: CorrelationNodeKind;
  at?: string | null;
  title: string;
  detail: string;
  matchField: string;
  runId?: string;
  queryId?: string;
  snapshotId?: string;
  pipelineId?: string;
  assetId?: string;
  state?: string;
  evidence: EvidenceMeta;
}

export interface CorrelationLink {
  from: string;
  to: string;
  matchField: string;
  detail: string;
}

export interface CorrelationIdentifier {
  kind: string;
  value: string;
  resolved: boolean;
  matches: number;
  note?: string;
}

export interface CorrelationCoverage {
  runs: number;
  queries: number;
  lineageEdges: number;
  assetSnapshots: number;
  pipelines: number;
}

/**
 * 跨组件关联链。traceState 恒为 field-match：这是字段匹配关联，
 * 不是分布式 Trace；载荷中不存在 traceId。
 */
export interface CorrelationChain {
  query: Record<string, string | undefined>;
  traceState: 'field-match';
  traceStateLabel: string;
  traceExplanation: string;
  distributedTrace: boolean;
  identifiers: CorrelationIdentifier[];
  nodes: CorrelationNode[];
  links: CorrelationLink[];
  coverage: CorrelationCoverage;
  truncated: boolean;
  truncatedReason?: string;
  missing: string[];
  evidence: EvidenceMeta;
}

/* =========================================================================
 * 步骤 11：真实 Iceberg 快照与表维护信息
 * GET /api/v1/assets/{id}/snapshots、GET /api/v1/assets/{id}/maintenance 与
 * POST /api/v1/assets/{id}/maintenance/requests 都返回 Record[T]，不进入 SSE 快照。
 * 维护申请恒为 pending / executed=false：前端只能展示影响与风险，不得执行任何维护动作。
 * ========================================================================= */

export type SnapshotOperation = 'append' | 'overwrite' | 'delete' | 'replace' | 'expire';
export type SnapshotRefType = 'branch' | 'tag';
export type MaintenanceOperation = 'optimize' | 'compact' | 'vacuum' | 'expire-snapshots' | 'rewrite-manifests' | 'analyze';
export type MaintenanceTrigger = 'automatic' | 'manual' | 'scheduled';
export type MaintenanceResult = 'succeeded' | 'failed' | 'skipped';
export type MaintenanceSkipCategory = 'condition-not-met' | 'retention-window' | 'policy' | 'deferred' | 'not-applicable';
export type MaintenanceSkipCode =
  | 'no-small-files'
  | 'no-orphan-files'
  | 'no-expired-snapshots'
  | 'no-delete-files'
  | 'statistics-fresh'
  | 'retention-window'
  | 'auto-maintenance-disabled'
  | 'approval-required'
  | 'write-in-progress'
  | 'queue-slot-unavailable'
  | 'not-applicable';
export type AutoMaintenanceScope = 'table' | 'namespace' | 'catalog-default';
export type MaintenanceRequestState = 'pending';

/** 快照 / 维护聚合中的单个区块；collected=false 时 value 必须为 null 且 reason 说明原因。 */
export interface SnapshotBlock<T> {
  collected: boolean;
  reason?: string;
  value: T | null;
  evidence: EvidenceMeta;
}

export interface SnapshotSummaryMetrics {
  addedRecords: number;
  deletedRecords: number;
  addedFiles: number;
  deletedFiles: number;
  addedBytes: number;
  deletedBytes: number;
}

export interface TableSnapshot {
  snapshotId: string;
  parentSnapshotId: string;
  committedAt: string | null;
  committedBy: string;
  operation: SnapshotOperation;
  summary: SnapshotSummaryMetrics;
  manifestCount: number;
  manifestBytes: number;
  isCurrent: boolean;
}

export interface SnapshotRef {
  name: string;
  type: SnapshotRefType;
  snapshotId: string;
  retentionPolicy: string;
  maxRefAge: string;
}

export interface RollbackPoint {
  snapshotId: string;
  committedAt: string | null;
  refName: string;
  reason: string;
  withinRetention: boolean;
}

export interface SnapshotRefs {
  branches: SnapshotRef[];
  tags: SnapshotRef[];
  rollbackPoints: RollbackPoint[];
  currentBranch: string;
  note: string;
}

export interface SnapshotActivityPoint {
  index: number;
  startAt: string | null;
  endAt: string | null;
  commitCount: number;
  addedRecords: number;
  deletedRecords: number;
  addedBytes: number;
}

export interface SnapshotList {
  limit: number;
  returnedCount: number;
  lifetimeSnapshotCount: number;
  retainedSnapshotCount: number;
  expiredSnapshotCount: number;
  snapshots: TableSnapshot[];
  activity: SnapshotActivityPoint[];
  note: string;
}

export interface SnapshotRetentionPolicy {
  maxSnapshotCount: number;
  maxSnapshotAgeDays: number;
  minSnapshotsToKeep: number;
  expiryWarningDays: number;
  source: string;
  evidence: EvidenceMeta;
}

export interface TimeTravelRange {
  earliestAt: string | null;
  earliestSnapshotId: string;
  latestAt: string | null;
  latestSnapshotId: string;
  retainedSnapshotCount: number;
  excludedSnapshotCount: number;
  basis: string;
  note: string;
}

export interface ExpiringSnapshot {
  snapshotId: string;
  committedAt: string | null;
  expiresAt: string | null;
  daysUntilExpiry: number | null;
  trigger: 'retention-age' | 'retention-count' | string;
  reason: string;
}

export interface SnapshotRetention {
  policy: SnapshotRetentionPolicy;
  timeTravel: TimeTravelRange;
  expiring: ExpiringSnapshot[];
  note: string;
}

export interface FileSizeBucket {
  label: string;
  lowerBytes: number;
  upperBytes: number | null;
  fileCount: number;
  bytes: number;
}

export interface DeleteFileStats {
  positionDeleteFileCount: number;
  positionDeleteBytes: number;
  equalityDeleteFileCount: number;
  equalityDeleteBytes: number;
  danglingDeleteFileCount: number;
  danglingDeleteBytes: number;
}

export interface TableFileStats {
  dataFileCount: number;
  dataBytes: number;
  averageFileBytes: number;
  p50FileBytes: number;
  p95FileBytes: number;
  smallFileThresholdBytes: number;
  smallFileRatioWarnThreshold: number;
  smallFileCount: number;
  smallFileRatio: number;
  fileSizeBuckets: FileSizeBucket[];
  deleteFiles: DeleteFileStats;
  orphanFileCount: number;
  orphanBytes: number;
  activeBytes: number;
  reclaimableBytes: number;
  metadataBytes: number;
  note: string;
  evidence: EvidenceMeta;
}

export interface PartitionFileStat {
  partition: string;
  fileCount: number;
  bytes: number;
  recordCount: number;
  isHottest: boolean;
}

export interface SkewThreshold {
  hottestShareMax: number;
  p95P50RatioMax: number;
  source: string;
}

export interface PartitionSkew {
  hottestShare: number;
  p95P50Ratio: number;
  threshold: SkewThreshold;
  exceeded: boolean;
  measure: string;
}

export interface TablePartitionStats {
  partitionCount: number;
  partitionField: string;
  listedPartitionCount: number;
  partitions: PartitionFileStat[];
  hottest: PartitionFileStat | null;
  skew: PartitionSkew;
  note: string;
  evidence: EvidenceMeta;
}

export interface MetadataState {
  metadataFileLocation: string;
  manifestCount: number;
  manifestBytes: number;
  oldMetadataFileCount: number;
  statisticsComputedAt: string | null;
  statisticsAgeHours: number;
  statisticsStaleAfterHours: number;
  statisticsStale: boolean;
  statisticsColumnCount: number;
  note: string;
  evidence: EvidenceMeta;
}

export interface SnapshotDetail {
  assetId: string;
  tableName: string;
  tableType: AssetTableType;
  fileFormat: string;
  compression: string;
  hasPhysicalLayout: boolean;
  currentSnapshot: TableSnapshot | null;
  snapshots: SnapshotBlock<SnapshotList>;
  refs: SnapshotBlock<SnapshotRefs>;
  retention: SnapshotBlock<SnapshotRetention>;
  fileHealth: SnapshotBlock<TableFileStats>;
  partitions: SnapshotBlock<TablePartitionStats>;
  metadata: SnapshotBlock<MetadataState>;
  note: string;
  evidence: EvidenceMeta;
}

export interface MaintenanceSkip {
  code: MaintenanceSkipCode;
  category: MaintenanceSkipCategory;
  reason: string;
}

export interface MaintenanceCostEstimate {
  amount: number;
  currency: string;
  basis: string;
  isEstimate: boolean;
  owner: string;
  note: string;
}

export interface MaintenanceRun {
  runId: string;
  operation: MaintenanceOperation;
  trigger: MaintenanceTrigger;
  startedAt: string | null;
  finishedAt: string | null;
  durationMs: number;
  scannedBytes: number;
  reclaimedBytes: number;
  affectedFiles: number;
  affectedSnapshots: number;
  estimatedCost: MaintenanceCostEstimate;
  result: MaintenanceResult;
  skip?: MaintenanceSkip;
  error?: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface MaintenanceHistory {
  runs: MaintenanceRun[];
  succeededCount: number;
  failedCount: number;
  skippedCount: number;
  lastSucceededAt: string | null;
  note: string;
}

export interface AutoMaintenancePolicy {
  optimizeIntervalHours: number;
  compactThresholdBytes: number;
  snapshotRetentionDays: number;
  statisticsRefreshHours: number;
  vacuumGracePeriodHours: number;
}

export interface AutoMaintenanceSkip {
  operation: MaintenanceOperation;
  code: MaintenanceSkipCode;
  category: MaintenanceSkipCategory;
  reason: string;
  since: string | null;
}

export interface AutoMaintenance {
  enabled: boolean;
  inheritedFrom: AutoMaintenanceScope;
  scopeName: string;
  effectivePolicy: AutoMaintenancePolicy;
  skippedOperations: AutoMaintenanceSkip[];
  nextScheduledAt: string | null;
  note: string;
  evidence: EvidenceMeta;
}

export interface MaintenanceOperationOption {
  operation: MaintenanceOperation;
  label: string;
  description: string;
  applicable: boolean;
  applicabilityReason?: string;
  threshold: string;
  retentionWindow: string;
  impactScope: string;
  riskLevel: string;
  risks: string[];
}

export interface MaintenanceDetail {
  assetId: string;
  tableName: string;
  tableType: AssetTableType;
  hasPhysicalLayout: boolean;
  history: SnapshotBlock<MaintenanceHistory>;
  autoMaintenance: SnapshotBlock<AutoMaintenance>;
  operations: MaintenanceOperationOption[];
  note: string;
  evidence: EvidenceMeta;
}

export interface MaintenanceRequestInput {
  operation: MaintenanceOperation;
  reason?: string;
  dryRun?: boolean;
}

export interface MaintenanceImpact {
  affectedSnapshotCount: number;
  affectedSnapshots: string[];
  affectedFileCount: number;
  affectedOrphanFileCount: number;
  affectedManifestCount: number;
  retentionWindow: string;
  estimatedReclaimedBytes: number;
  estimatedScannedBytes: number;
  timeTravelEarliestBefore: string | null;
  timeTravelEarliestAfter: string | null;
  note: string;
  evidence: EvidenceMeta;
}

export interface MaintenanceApproval {
  required: boolean;
  state: string;
  approvers: string[];
  requestedBy: string;
  executor: string;
  note: string;
}

export interface MaintenanceRequest {
  requestId: string;
  assetId: string;
  operation: MaintenanceOperation;
  reason: string;
  requestedAt: string;
  dryRun: boolean;
  requiresApproval: boolean;
  executed: boolean;
  state: MaintenanceRequestState;
  impact: MaintenanceImpact;
  approval: MaintenanceApproval;
  risks: string[];
  note: string;
  evidence: EvidenceMeta;
}

// ---------------------------------------------------------------------------
// 步骤 14：成本、预算与单位经济性（与 internal/control/costs.go 严格镜像）
// ---------------------------------------------------------------------------

export type CostCategory =
  | 'stream-compute'
  | 'batch-compute'
  | 'sql-warehouse'
  | 'serverless'
  | 'storage'
  | 'time-travel'
  | 'reclaimable-storage'
  | 'metadata'
  | 'network-egress'
  | 'maintenance'
  | 'quality-checks'
  | 'monitoring'
  | 'model-inference';

/** 三种成本口径；任何聚合都不得把不同口径相加成一个数。 */
export type CostBasisKind = 'actual-billing' | 'estimate' | 'forecast';
export type CostBasisFilter = 'all' | CostBasisKind;
export type CostGroupBy = 'category' | 'project' | 'environment' | 'domain' | 'owner' | 'pipeline' | 'asset';
export type CostWindow = '24h' | '7d' | '30d';

export interface CostAttribution {
  project: string;
  environment: string;
  domain: string;
  owner: string;
  pipelineId: string;
  assetId: string;
  warehouse: string;
}

export interface CostRecord {
  id: string;
  category: CostCategory;
  categoryLabel: string;
  attribution: CostAttribution;
  from: string;
  to: string;
  windowLabel: string;
  amount: number;
  currency: string;
  basis: CostBasisKind;
  basisLabel: string;
  billingStatus: string;
  isEstimate: boolean;
  dataDelayHours: number;
  delayNote: string;
  source: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface CostBasisSlice {
  basis: CostBasisKind;
  basisLabel: string;
  amount: number;
  currency: string;
  recordCount: number;
  isEstimate: boolean;
  billingStatus: string;
  dataDelayHours: number;
}

export interface CostGroup {
  key: string;
  label: string;
  dimension: CostGroupBy;
  amounts: CostBasisSlice[];
  recordCount: number;
  currency: string;
  dataDelayHours: number;
  detail: CostRecord[];
  detailTruncated: boolean;
  detailNote?: string;
}

export interface CostSummary {
  groupBy: CostGroupBy;
  groupByLabel: string;
  basisFilter: CostBasisFilter;
  basisFilterLabel: string;
  from: string;
  to: string;
  windowLabel: string;
  currency: string;
  groups: CostGroup[];
  totals: CostBasisSlice[];
  mixedBasis: boolean;
  mixedBasisNote: string;
  recordCount: number;
  dataDelayHours: number;
  delayNote: string;
  isRealTime: boolean;
  telemetryNote: string;
  source: string;
  note: string;
  evidence: EvidenceMeta;
}

export type BudgetScope = 'global' | 'project' | 'environment' | 'domain' | 'owner' | 'pipeline';
export type BudgetStatus = 'healthy' | 'near-limit' | 'over-budget';

export interface Budget {
  id: string;
  name: string;
  scope: BudgetScope;
  scopeValue: string;
  scopeLabel: string;
  limitAmount: number;
  currency: string;
  period: string;
  periodLabel: string;
  periodStart: string;
  periodEnd: string;
  consumedActual: number;
  consumedEstimate: number;
  progressActual: number;
  progressEstimate: number;
  forecastBasis: CostBasisKind;
  forecastBasisLabel: string;
  forecastPeriodStart: string;
  forecastPeriodEnd: string;
  forecastPeriodEndAmount: number;
  forecastProgress: number;
  forecastOverageAt?: string | null;
  forecastOverageNote: string;
  forecastMethod: string;
  status: BudgetStatus;
  statusLabel: string;
  statusReason: string;
  alertThreshold: number;
  hardLimit: boolean;
  quotaEnforced: boolean;
  dataDelayHours: number;
  delayNote: string;
  note: string;
  evidence: EvidenceMeta;
}

export type UnitMetricState = 'ok' | 'not-applicable';

export interface UnitMetric {
  id: string;
  label: string;
  numeratorAmount: number;
  numeratorBasis: CostBasisKind;
  numeratorBasisLabel: string;
  numeratorCategories: CostCategory[];
  numeratorCategoryLabels: string[];
  currency: string;
  denominator: number;
  denominatorUnit: string;
  denominatorLabel: string;
  denominatorSource: string;
  value: number | null;
  state: UnitMetricState;
  reason: string;
  window: string;
  note: string;
  dataDelayHours: number;
  evidence: EvidenceMeta;
}

export interface UnitEconomics {
  window: CostWindow;
  windowLabel: string;
  from: string;
  to: string;
  currency: string;
  numeratorBasis: CostBasisKind;
  numeratorBasisLabel: string;
  metrics: UnitMetric[];
  dataDelayHours: number;
  delayNote: string;
  isRealTime: boolean;
  telemetryNote: string;
  source: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface CostAnomalyContributor {
  dimension: CostGroupBy;
  key: string;
  label: string;
  currentAmount: number;
  baselineAmount: number;
  delta: number;
  share: number;
  currency: string;
}

export interface CostAnomaly {
  id: string;
  category: CostCategory;
  categoryLabel: string;
  scope: string;
  window: CostWindow;
  windowLabel: string;
  from: string;
  to: string;
  baselineFrom: string;
  baselineTo: string;
  basis: CostBasisKind;
  basisLabel: string;
  currentAmount: number;
  baselineAmount: number;
  delta: number;
  changeRate: number | null;
  currency: string;
  rule: string;
  ruleType: string;
  thresholdPercent: number;
  minimumDelta: number;
  isMachineLearning: boolean;
  method: string;
  contributors: CostAnomalyContributor[];
  contributorCount: number;
  sampleSize: number;
  minimumSample: number;
  sampleSufficient: boolean;
  conclusion: string;
  dataDelayHours: number;
  delayNote: string;
  note: string;
  evidence: EvidenceMeta;
}

// ---------------------------------------------------------------------------
// 步骤 15：Warehouse、工作负载与容量管理（与 internal/control/warehouse.go 严格镜像）
// ---------------------------------------------------------------------------

export type WarehouseStatus = 'running' | 'suspended' | 'resizing' | 'unavailable';
export type AutoScaleDirection = 'scale-out' | 'scale-in';
export type ResourceKind = 'cpu' | 'memory' | 'disk' | 'network' | 'spill';
export type ResourceSignal = 'normal' | 'elevated' | 'critical';
export type WorkloadPriority = 'critical' | 'high' | 'normal' | 'low';
export type CapacityRecommendationType =
  | 'long-term-low-utilization'
  | 'sustained-saturation'
  | 'size-mismatch'
  | 'spill-pressure';
/** 时间线来源：demo 与 runtime 会话采样 / 持久历史必须区分。 */
export type TimelineSourceKind = 'demo' | 'session-sampling' | 'persistent-history';
export type TimelineEventKind = 'scale-out' | 'scale-in' | 'resize' | 'suspend' | 'resume';
export type TimelinePointKind = 'resource-event' | 'performance-sample';

/** 详情区块的采集状态：未采集时必须带原因，不能用零值冒充数据。 */
export interface WarehouseBlockState {
  state: DataState;
  reason?: string;
}

export interface WarehouseSummary {
  id: string;
  name: string;
  size: string;
  sizeLabel: string;
  vcpuPerCluster: number;
  memoryGiBPerCluster: number;
  owner: string;
  environment: string;
  status: WarehouseStatus;
  statusLabel: string;
  runningQueries: number;
  queuedQueries: number;
  maxConcurrency: number;
  averageQueueMs: number;
  lastActivityAt?: string | null;
  timeBasis: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface AutoScaleEvent {
  id: string;
  at: string;
  direction: AutoScaleDirection;
  directionLabel: string;
  reason: string;
  durationMs: number;
  clustersFrom: number;
  clustersTo: number;
  evidence: EvidenceMeta;
}

export interface AutoScaleState extends WarehouseBlockState {
  currentClusters: number;
  targetClusters: number;
  minClusters: number;
  maxClusters: number;
  inProgress: boolean;
  stateLabel: string;
  events: AutoScaleEvent[];
  eventCount: number;
  note: string;
  evidence: EvidenceMeta;
}

export interface SlotState extends WarehouseBlockState {
  unit: string;
  configured: number;
  allocated: number;
  utilized: number;
  idle: number;
  utilization: number;
  utilizationNote: string;
  consistencyNote: string;
  evidence: EvidenceMeta;
}

export interface ResourceMetric {
  kind: ResourceKind;
  label: string;
  utilization: number;
  threshold: number;
  criticalThreshold: number;
  signal: ResourceSignal;
  signalLabel: string;
  absoluteValue: number;
  absoluteUnit: string;
  capacityValue: number;
  capacityUnit: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface ResourceCombination {
  id: string;
  label: string;
  active: boolean;
  severity: string;
  metrics: ResourceKind[];
  detail: string;
}

export interface ResourceUsage extends WarehouseBlockState {
  metrics: ResourceMetric[];
  combinations: ResourceCombination[];
  flags: string[];
  jointNote: string;
  evidence: EvidenceMeta;
}

export interface ObjectStorageStats extends WarehouseBlockState {
  provider: string;
  sourceDescription: string;
  requestsPerSecond: number;
  requestCount: number;
  errorCount: number;
  errorRate: number;
  throttledCount: number;
  throttleRate: number;
  readLatencyP50Ms: number;
  readLatencyP95Ms: number;
  writeLatencyP50Ms: number;
  writeLatencyP95Ms: number;
  note: string;
  evidence: EvidenceMeta;
}

/** 配置 / 可用 / 已用容量必须分开：三个口径各自是独立 CapacityFigure。 */
export interface CapacityBreakdown extends WarehouseBlockState {
  dimension: string;
  configured: CapacityFigure;
  available?: CapacityFigure | null;
  used?: CapacityFigure | null;
  utilization: number;
  separationNote: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface WorkloadGroup {
  name: string;
  priority: WorkloadPriority;
  priorityLabel: string;
  quotaSlots: number;
  usedSlots: number;
  quotaConcurrency: number;
  usedConcurrency: number;
  usageRatio: number;
  overQuota: boolean;
  overQuotaNote: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface WorkloadGroupBlock extends WarehouseBlockState {
  groups: WorkloadGroup[];
  note: string;
  evidence: EvidenceMeta;
}

export interface CapacityRecommendation {
  id: string;
  type: CapacityRecommendationType;
  typeLabel: string;
  severity: string;
  title: string;
  dataBasis: string[];
  rationale: string;
  action: string;
  expectedImpact: string;
  executed: boolean;
  requiresApproval: boolean;
  approver: string;
  approvalNote: string;
  declaration: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface RecommendationBlock extends WarehouseBlockState {
  items: CapacityRecommendation[];
  noChangesExecuted: boolean;
  declaration: string;
  note: string;
  evidence: EvidenceMeta;
}

/** Warehouse ↔ 成本归集口径：只给归集键，不在 Warehouse 页面伪造仓库级金额。 */
export interface WarehouseCostLink {
  attributionKeys: string[];
  costEndpoint: string;
  costGroupBy: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface WarehouseDetail {
  warehouse: WarehouseSummary;
  autoScale: AutoScaleState;
  slots: SlotState;
  resources: ResourceUsage;
  objectStorage: ObjectStorageStats;
  capacity: CapacityBreakdown;
  workloadGroups: WorkloadGroupBlock;
  recommendations: RecommendationBlock;
  costLink: WarehouseCostLink;
  note: string;
  evidence: EvidenceMeta;
}

export interface TimelineSource {
  kind: TimelineSourceKind;
  label: string;
  window: string;
  granularity?: string;
  retention?: string;
  coverageStart?: string | null;
  coverageEnd?: string | null;
  isRealTime: boolean;
  note: string;
  evidence: EvidenceMeta;
}

export interface ResourceTimelineEvent {
  id: string;
  at: string;
  kind: TimelineEventKind;
  kindLabel: string;
  title: string;
  detail: string;
  clustersFrom?: number | null;
  clustersTo?: number | null;
  sizeFrom?: string;
  sizeTo?: string;
  source: TimelineSourceKind;
  sourceLabel: string;
  evidence: EvidenceMeta;
}

export interface TimelinePerformancePoint {
  at: string;
  p95LatencyMs: number;
  averageQueueMs: number;
  sampleCount: number;
  source: TimelineSourceKind;
  sourceLabel: string;
  evidence: EvidenceMeta;
}

export interface ResourceTimelinePoint {
  at: string;
  kind: TimelinePointKind;
  kindLabel: string;
  title: string;
  detail: string;
  eventKind?: TimelineEventKind;
  p95LatencyMs?: number | null;
  averageQueueMs?: number | null;
  source: TimelineSourceKind;
  sourceLabel: string;
  evidence: EvidenceMeta;
}

export interface ResourceTimeline {
  warehouseId: string;
  warehouseName: string;
  from: string;
  to: string;
  windowLabel: string;
  events: ResourceTimelineEvent[];
  performance: TimelinePerformancePoint[];
  points: ResourceTimelinePoint[];
  eventSource: TimelineSource;
  performanceSource: TimelineSource;
  coverageNote: string;
  mergeNote: string;
  isRealTime: boolean;
  telemetryNote: string;
  source: string;
  note: string;
  evidence: EvidenceMeta;
}

// ---------------------------------------------------------------------------
// 步骤 16：动态表、物化视图与声明式刷新（路线图 5.2.5）
// 与 internal/control/declarative.go 的 JSON 契约严格镜像；演示数据来源为 demo。
// ---------------------------------------------------------------------------

export type DeclarativeObjectType = 'dynamic-table' | 'materialized-view' | 'streaming-table';
export type DeclarativeStatus = 'active' | 'paused' | 'failed' | 'initializing';
export type DeclarativeRefreshMode = 'incremental' | 'full' | 'auto' | 'adaptive';
export type DeclarativeRefreshTrigger = 'automatic' | 'manual' | 'backfill';
export type DeclarativeRefreshResult = 'succeeded' | 'failed' | 'skipped';
export type DeclarativeConsistencyStatus = 'consistent' | 'partial' | 'not-collected';
export type DeclarativeConsistencyMemberState = 'consistent' | 'lagging' | 'not-collected';
export type DeclarativeBackfillStatus = 'none' | 'pending-approval' | 'running' | 'completed' | 'rejected';
export type DeclarativeRequestAction = 'refresh' | 'pause' | 'resume';
export type DeclarativeRequestState = 'pending';

export interface DeclarativeBlockState {
  state: DataState;
  reason?: string;
}

export interface DeclarativeDefinition {
  sql: string;
  version: string;
  definedAt?: string | null;
  targetLagSeconds: number;
  targetLagText: string;
  /** 与 targetLagText 等值的契约别名，对应路线图中的 targetLag。 */
  targetLag?: string;
  targetLagSource: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface DeclarativeDependency {
  id: string;
  name: string;
  kind: string;
  kindLabel: string;
  lineageNodeKind?: LineageNodeKind;
  role: 'base' | 'downstream' | string;
  assetId?: string;
  externalTable?: string;
  namespace: string;
  owner: string;
  distance: number;
  masked: boolean;
  maskReason?: string;
  hiddenChildren: number;
  external: boolean;
  note: string;
  evidence: EvidenceMeta;
}

export interface DeclarativeDependencySet extends DeclarativeBlockState {
  baseTables: DeclarativeDependency[];
  downstream: DeclarativeDependency[];
  baseTableCount: number;
  downstreamCount: number;
  maskedDownstreamCount: number;
  lineageNodeId: string;
  lineageNodeKind: LineageNodeKind;
  lineageNote: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface DeclarativeRefreshModeInfo {
  mode: DeclarativeRefreshMode;
  modeLabel: string;
  reason: string;
  fullRefreshReason?: string;
  reinitializeReason?: string;
  reinitialized: boolean;
  lastReinitializedAt?: string | null;
  lastFullRefreshAt?: string | null;
  note: string;
  evidence: EvidenceMeta;
}

export interface DeclarativeSchedule extends DeclarativeBlockState {
  lastRefreshAt?: string | null;
  lastRefreshResult?: DeclarativeRefreshResult;
  lastRefreshResultLabel?: string;
  lastDurationMs?: number | null;
  nextRefreshAt?: string | null;
  nextRefreshSource: string;
  refreshInProgress: boolean;
  currentRefreshStartedAt?: string | null;
  currentRefreshMode?: DeclarativeRefreshMode;
  currentRefreshModeLabel?: string;
  currentRefreshNote: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface DeclarativeFailure extends DeclarativeBlockState {
  hasFailure: boolean;
  lastFailedAt?: string | null;
  reason?: string;
  errorExcerpt?: string;
  consecutiveFailures: number;
  note: string;
  evidence: EvidenceMeta;
}

export interface DeclarativeFreshness extends DeclarativeBlockState {
  targetLagSeconds: number;
  targetLagText: string;
  targetLagSource: string;
  actualLagSeconds: number | null;
  actualLagSource: string;
  violated: boolean;
  thresholdText: string;
  lastSuccessfulRefreshAt?: string | null;
  note: string;
  evidence: EvidenceMeta;
}

export interface DeclarativeConsistencyMember {
  objectId: string;
  name: string;
  type: DeclarativeObjectType;
  typeLabel: string;
  lastRefreshAt?: string | null;
  actualLagSeconds: number | null;
  state: DeclarativeConsistencyMemberState;
  stateLabel: string;
  note: string;
}

export interface DeclarativeConsistency extends DeclarativeBlockState {
  groupId: string;
  groupName: string;
  status: DeclarativeConsistencyStatus;
  statusLabel: string;
  consistentSnapshotAt: string | null;
  targetSnapshotAt: string | null;
  members: DeclarativeConsistencyMember[];
  memberCount: number;
  consistentCount: number;
  laggingCount: number;
  missingCount: number;
  snapshotSource: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface DeclarativeFreezeRange {
  kind: string;
  from?: string | null;
  to?: string | null;
  partitions: string[];
  text: string;
}

export interface DeclarativeBackfill extends DeclarativeBlockState {
  status: DeclarativeBackfillStatus;
  statusLabel: string;
  range: DeclarativeFreezeRange;
  progressPercent: number | null;
  processedPartitions: number;
  totalPartitions: number;
  idempotencyNote: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface RefreshRun {
  refreshId: string;
  objectId: string;
  mode: DeclarativeRefreshMode;
  modeLabel: string;
  modeReason: string;
  trigger: DeclarativeRefreshTrigger;
  triggerLabel: string;
  triggerReason: string;
  startedAt: string;
  endedAt: string;
  durationMs: number;
  rowsProcessed: number;
  bytesProcessed: number;
  warehouseId: string;
  warehouseName: string;
  estimatedCost: number;
  currency: string;
  costBasis: CostBasisKind;
  costBasisLabel: string;
  billingStatus: string;
  isEstimate: boolean;
  costEstimateNote: string;
  result: DeclarativeRefreshResult;
  resultLabel: string;
  skipReason?: string;
  failureReason?: string;
  errorExcerpt?: string;
  inputSnapshot: string;
  outputSnapshot: string;
  reinitialized: boolean;
  evidence: EvidenceMeta;
}

export interface DeclarativeRefreshSummary extends DeclarativeBlockState {
  runCount: number;
  succeededRuns: number;
  failedRuns: number;
  skippedRuns: number;
  totalRowsProcessed: number;
  totalBytesProcessed: number;
  lastRefreshAt?: string | null;
  lastSuccessAt?: string | null;
  lastFailureAt?: string | null;
  note: string;
  evidence: EvidenceMeta;
}

export interface DeclarativeCostAggregate extends DeclarativeBlockState {
  currency: string;
  totalEstimatedCost: number;
  averageEstimatedCost: number;
  lastRefreshCost: number;
  runCount: number;
  rowsProcessed: number;
  bytesProcessed: number;
  costBasis: CostBasisKind;
  costBasisLabel: string;
  billingStatus: string;
  isEstimate: boolean;
  attribution: CostAttribution;
  window: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface DeclarativeObjectSummary {
  id: string;
  name: string;
  type: DeclarativeObjectType;
  typeLabel: string;
  namespace: string;
  owner: string;
  environment: string;
  status: DeclarativeStatus;
  statusLabel: string;
  targetLagSeconds: number;
  targetLagText: string;
  /** 与 targetLagText 等值的契约别名，对应路线图中的 targetLag。 */
  targetLag?: string;
  targetLagSource: string;
  actualLagSeconds: number | null;
  actualLagSource: string;
  freshnessState: DataState;
  freshnessViolated: boolean;
  freshnessThresholdText: string;
  refreshMode: DeclarativeRefreshMode;
  refreshModeLabel: string;
  consistencyGroupId: string;
  consistencyGroupName: string;
  consistencyStatus: DeclarativeConsistencyStatus;
  lastRefreshAt?: string | null;
  nextRefreshAt?: string | null;
  refreshInProgress: boolean;
  lineageNodeId: string;
  lineageNodeKind: LineageNodeKind;
  note: string;
  evidence: EvidenceMeta;
}

export interface DeclarativeDetail {
  object: DeclarativeObjectSummary;
  freshness: DeclarativeFreshness;
  definition: DeclarativeDefinition;
  dependencies: DeclarativeDependencySet;
  refreshMode: DeclarativeRefreshModeInfo;
  schedule: DeclarativeSchedule;
  failure: DeclarativeFailure;
  consistency: DeclarativeConsistency;
  freezeBackfill: DeclarativeBackfill;
  costs: DeclarativeCostAggregate;
  refreshSummary: DeclarativeRefreshSummary;
  note: string;
  evidence: EvidenceMeta;
}

export interface DeclarativeRequestInput {
  action: DeclarativeRequestAction;
  reason?: string;
}

export interface DeclarativeRequestImpact {
  action: DeclarativeRequestAction;
  actionLabel: string;
  downstreamCount: number;
  downstreamNames: string[];
  maskedDownstreamCount: number;
  nextRefreshAt?: string | null;
  nextRefreshNote: string;
  estimatedCost: number | null;
  estimatedRows: number | null;
  estimatedDurationMs: number | null;
  costNote: string;
  impactEvaluated: boolean;
  impactNote: string;
  evidence: EvidenceMeta;
}

export interface DeclarativeRequest {
  requestId: string;
  objectId: string;
  objectName: string;
  action: DeclarativeRequestAction;
  actionLabel: string;
  reason?: string;
  requestedAt: string;
  requiresApproval: boolean;
  executed: boolean;
  state: DeclarativeRequestState;
  impact: DeclarativeRequestImpact;
  riskNotes: string[];
  note: string;
  evidence: EvidenceMeta;
}

/* ---------------------------------------------------------------------------
 * 步骤 17：部署版本、配置差异与回滚证据（路线图 5.3.3）
 * 与 internal/control/deployments.go 的 JSON 契约严格镜像；全部为演示数据（origin=demo）。
 * ------------------------------------------------------------------------- */

export type DeploymentEnvironment = 'production' | 'staging';
export type DeploymentPhase = 'planned' | 'applied' | 'verified';
export type DeploymentPhaseState = 'completed' | 'pending' | 'not-collected';
export type ConfigCategory = 'parallelism' | 'checkpoint' | 'source' | 'auth' | 'sink' | 'resource';
export type ConfigChangeType = 'added' | 'removed' | 'modified';
export type ConfigRiskLevel = 'none' | 'low' | 'medium' | 'high';
export type DefinitionChangeKind = 'added' | 'removed' | 'context';
export type PerformanceVerdict = 'associated' | 'not-associated' | 'insufficient-samples';
export type RollbackResult = 'succeeded' | 'failed' | 'not-executed';
export type DriftState = 'matches' | 'drifted' | 'not-collected';
export type DeploymentRollbackRequestState = 'pending';

/** 单个部署阶段的状态、时间与证据；三个阶段互不覆盖。 */
export interface DeploymentPhaseRecord {
  phase: DeploymentPhase;
  phaseLabel: string;
  state: DeploymentPhaseState;
  stateLabel: string;
  at: string | null;
  by?: string;
  note: string;
  evidence: EvidenceMeta;
}

/**
 * 部署三状态：planned / applied / verified 各自独立。
 * appliedNotVerified=true 时界面必须展示「已应用但未验证」，不得显示为已验证。
 */
export interface DeploymentStatus {
  planned: DeploymentPhaseRecord;
  applied: DeploymentPhaseRecord;
  verified: DeploymentPhaseRecord;
  stage: DeploymentPhase;
  stageLabel: string;
  appliedNotVerified: boolean;
  summary: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface DeploymentArtifact {
  image: string;
  digest: string;
  registry: string;
  builtAt: string | null;
  builtFromCommit: string;
  evidence: EvidenceMeta;
}

export interface ConfigDiffItem {
  field: string;
  label: string;
  category: ConfigCategory;
  categoryLabel: string;
  changeType: ConfigChangeType;
  changeTypeLabel: string;
  before: string;
  after: string;
  sensitive: boolean;
  secretReference?: string;
  risk: ConfigRiskLevel;
  riskLabel: string;
  riskNote: string;
  evidence: EvidenceMeta;
}

export interface ConfigDiff {
  state: DataState;
  reason?: string;
  fromVersion: string;
  toVersion: string;
  items: ConfigDiffItem[];
  changedCount: number;
  riskCount: number;
  highestRisk: ConfigRiskLevel;
  highestRiskLabel: string;
  secretHandlingNote: string;
  evidence: EvidenceMeta;
}

export interface DefinitionDiffLine {
  kind: DefinitionChangeKind;
  kindLabel: string;
  beforeLineNumber: number | null;
  afterLineNumber: number | null;
  before: string;
  after: string;
  summary: string;
}

export interface DefinitionDiff {
  state: DataState;
  reason?: string;
  fromVersion: string;
  toVersion: string;
  beforeText: string;
  afterText: string;
  lines: DefinitionDiffLine[];
  addedLines: number;
  removedLines: number;
  changedLines: number;
  summary: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface DeploymentPerformanceWindow {
  label: string;
  labelText: string;
  from: string | null;
  to: string | null;
  durationMinutes: number;
  sampleCount: number;
  samplingIntervalMinutes: number;
  p95LatencyMs: number | null;
  throughputPerSecond: number | null;
  failureRatePercent: number | null;
  window: string;
  evidence: EvidenceMeta;
}

/** 部署前后性能对比：只是相关性观察，causalityNote 必须展示。 */
export interface PerformanceImpact {
  state: DataState;
  reason?: string;
  verdict: PerformanceVerdict;
  verdictLabel: string;
  before: DeploymentPerformanceWindow;
  after: DeploymentPerformanceWindow;
  p95ChangePercent: number | null;
  throughputChangePercent: number | null;
  failureRateChangePoints: number | null;
  minSamplesPerWindow: number;
  p95RegressionThresholdPercent: number;
  throughputDropThresholdPercent: number;
  failureRateRiseThresholdPoints: number;
  associationNote: string;
  causalityNote: string;
  evidence: EvidenceMeta;
}

export interface RollbackTarget {
  deploymentId: string;
  version: string;
  gitCommitShort: string;
  artifactImage: string;
  artifactDigest: string;
  deployedAt: string | null;
  verified: boolean;
  eligible: boolean;
  reason: string;
}

export interface RollbackHistoryEntry {
  rollbackId: string;
  result: RollbackResult;
  resultLabel: string;
  requestedAt: string | null;
  completedAt: string | null;
  fromVersion: string;
  toVersion: string;
  fromDeploymentId: string;
  toDeploymentId: string;
  operator: string;
  approver: string;
  failureReason?: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface RollbackImpact {
  state: DataState;
  reason?: string;
  targetAssetId: string;
  targetAssetName: string;
  downstreamCount: number;
  visibleConsumerCount: number;
  maskedConsumerCount: number;
  maxDistance: number;
  consumerNames: string[];
  impactNote: string;
  evidence: EvidenceMeta;
}

/** 回滚证据：requiresApproval 恒为 true；rollbackable=false 时必须给出原因。 */
export interface RollbackState {
  state: DataState;
  reason?: string;
  rollbackable: boolean;
  rollbackableReason: string;
  requiresApproval: boolean;
  approvalNote: string;
  targets: RollbackTarget[];
  recommendedTarget: RollbackTarget | null;
  lastRollback?: RollbackHistoryEntry | null;
  history: RollbackHistoryEntry[];
  impact: RollbackImpact;
  executionBoundary: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface ConfigDriftItem {
  field: string;
  label: string;
  category: ConfigCategory;
  categoryLabel: string;
  definedValue: string;
  actualValue: string;
  state: DriftState;
  stateLabel: string;
  note: string;
  source: string;
  evidence: EvidenceMeta;
}

export interface ConfigDrift {
  state: DataState;
  reason?: string;
  pipelineId: string;
  deploymentId: string;
  version: string;
  environment: DeploymentEnvironment;
  items: ConfigDriftItem[];
  matchedCount: number;
  driftedCount: number;
  notCollectedCount: number;
  driftDetected: boolean;
  summary: string;
  actualSourceNote: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface DeploymentSchemaChange {
  state: DataState;
  reason?: string;
  changeRequestId: string;
  changeRequestTitle: string;
  assetId: string;
  assetName: string;
  status: ChangeRequestStatus;
  statusLabel: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface DeploymentSummary {
  id: string;
  pipelineId: string;
  pipelineName: string;
  assetId: string;
  version: string;
  gitCommit: string;
  gitCommitShort: string;
  artifactImage: string;
  artifactDigest: string;
  environment: DeploymentEnvironment;
  environmentLabel: string;
  deployedBy: string;
  deployedAt: string | null;
  approver: string;
  approvedAt: string | null;
  changeTicket?: string;
  status: DeploymentStatus;
  driftState: DriftState;
  driftLabel: string;
  driftDetected: boolean;
  configChangedCount: number;
  definitionChangedLines: number;
  performanceVerdict: PerformanceVerdict;
  performanceVerdictLabel: string;
  rollbackable: boolean;
  schemaChangeCount: number;
  note: string;
  evidence: EvidenceMeta;
}

export interface DeploymentDetail {
  deployment: DeploymentSummary;
  artifact: DeploymentArtifact;
  configDiff: ConfigDiff;
  definitionDiff: DefinitionDiff;
  performanceImpact: PerformanceImpact;
  rollback: RollbackState;
  drift: ConfigDrift;
  schemaChanges: DeploymentSchemaChange[];
  separationNote: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface DeploymentRollbackRequestInput {
  targetDeploymentId: string;
  reason?: string;
}

export interface DeploymentRollbackRequest {
  requestId: string;
  deploymentId: string;
  pipelineId: string;
  pipelineName: string;
  currentVersion: string;
  targetDeploymentId: string;
  targetVersion: string;
  reason?: string;
  requestedAt: string;
  requiresApproval: boolean;
  executed: boolean;
  state: DeploymentRollbackRequestState;
  impact: RollbackImpact;
  riskNotes: string[];
  note: string;
  evidence: EvidenceMeta;
}

// ---------------------------------------------------------------------------
// 告警、事故与 SLO（步骤 18 / 路线图 5.3.5）
// 与 internal/control/incidents.go 的 JSON 契约严格镜像。所有证据都是 demo：
// origin=demo、source=内置事故演示数据、observedAt 为空、isEstimate=true。
// ---------------------------------------------------------------------------

export type SLIDirection = 'higher-is-better' | 'lower-is-better';
/**
 * SLI 达标状态。`not-collected` 表示公式 / 数据来源 / 统计窗口 / 排除条件缺项，
 * 此时接口不会给出 currentValue，前端也不得自行补一个数值。
 */
export type SLIStatus = 'met' | 'at-risk' | 'breached' | 'not-collected';
/** 错误预算状态：`insufficient-samples` 与 `exhausted` 都禁止外推耗尽时间。 */
export type ErrorBudgetState = 'calculated' | 'insufficient-samples' | 'exhausted' | 'not-collected';
export type AlertStatus = 'firing' | 'pending' | 'resolved' | 'silenced';
export type AlertSeverity = 'critical' | 'warning' | 'info';
export type AlertNotificationChannel = 'email' | 'im' | 'webhook';
/** 通知状态：`not-configured` 表示渠道本身没有配置，绝不能被展示成 delivered。 */
export type AlertNotificationState = 'delivered' | 'failed' | 'pending' | 'not-configured';
export type IncidentSeverity = 'critical' | 'major' | 'minor' | 'warning';
export type IncidentStatus = 'open' | 'acknowledged' | 'mitigating' | 'resolved';
export type IncidentAckStatus = 'pending' | 'acknowledged';
export type IncidentTimelineStage = 'detected' | 'notified' | 'acknowledged' | 'investigating' | 'mitigated' | 'recovered' | 'retrospective';
export type IncidentEvidenceKind = 'deployment' | 'schema-change' | 'capacity-change' | 'slow-query' | 'failed-run' | 'quality-incident';
/** 关联证据的因果置信度：confirmed=已关联证据，temporal=仅同时段、未证实因果。 */
export type IncidentEvidenceConfidence = 'confirmed' | 'temporal';
export type IncidentActionStatus = 'pending' | 'in-progress' | 'done';
export type IncidentMTTRState = 'calculated' | 'not-resolved' | 'invalid';

/** 错误预算：burnRate / exhaustionEta 为空时必须由 note 解释原因。 */
export interface ErrorBudget {
  state: ErrorBudgetState;
  stateLabel: string;
  total: number;
  consumed: number;
  remaining: number;
  remainingPercent: number | null;
  burnRate: number | null;
  burnRateWindow: string;
  burnRateFormula: string;
  exhaustionEta: string | null;
  exhaustionFormula: string;
  exhaustionNote: string;
  minSamples: number;
  availableSamples: number;
  windowUnits: number;
  note: string;
  evidence: EvidenceMeta;
}

/** 一条 SLI 及其错误预算；complete=false 时 status 必为 not-collected。 */
export interface SLI {
  id: string;
  name: string;
  formula: string;
  source: string;
  window: string;
  exclusions: string;
  unit: string;
  direction: SLIDirection;
  directionLabel: string;
  currentValue: number | null;
  target: number | null;
  status: SLIStatus;
  statusLabel: string;
  complete: boolean;
  missingElements: string[];
  errorBudget: ErrorBudget;
  note: string;
  evidence: EvidenceMeta;
}

export interface AlertSuppression {
  ruleId: string;
  ruleName: string;
  reason: string;
}

export interface AlertNotification {
  id: string;
  channel: AlertNotificationChannel;
  channelLabel: string;
  channelConfigured: boolean;
  target?: string;
  state: AlertNotificationState;
  stateLabel: string;
  deliveredAt: string | null;
  attempts: number;
  failureReason?: string;
  note: string;
  evidence: EvidenceMeta;
}

/** 一条告警规则：条件、阈值、持续时间、分组、抑制关系与通知送达。 */
export interface AlertRule {
  id: string;
  name: string;
  condition: string;
  threshold: string;
  for: string;
  forSeconds: number;
  severity: AlertSeverity;
  severityLabel: string;
  status: AlertStatus;
  statusLabel: string;
  groupingKeys: string[];
  silencedBy: AlertSuppression[];
  suppresses: AlertSuppression[];
  lastFiredAt: string | null;
  pendingSince: string | null;
  sliIds: string[];
  notifications: AlertNotification[];
  note: string;
  evidence: EvidenceMeta;
}

export interface AlertNotificationSummary {
  total: number;
  delivered: number;
  failed: number;
  pending: number;
  notConfigured: number;
  hasFailure: boolean;
}

/** 事故 Ack 信息。localOnly=true 表示只在本地控制面登记，未同步外部告警系统。 */
export interface IncidentAck {
  status: IncidentAckStatus;
  statusLabel: string;
  acknowledged: boolean;
  by: string;
  at: string | null;
  note?: string;
  localOnly: boolean;
  syncNote: string;
}

export interface IncidentTimelineEvent {
  stage: IncidentTimelineStage;
  label: string;
  at: string | null;
  actor: string;
  detail: string;
  completed: boolean;
  evidence: EvidenceMeta;
}

export interface IncidentImpactedAsset {
  id: string;
  name: string;
  namespace: string;
  note: string;
}

export interface IncidentImpactedProduct {
  id: string;
  businessName: string;
  owner: string;
  reason: string;
}

export interface IncidentImpactedConsumer {
  id: string;
  name: string;
  kind: string;
  impact: string;
}

export interface IncidentImpact {
  assets: IncidentImpactedAsset[];
  dataProducts: IncidentImpactedProduct[];
  consumers: IncidentImpactedConsumer[];
  assetCount: number;
  productCount: number;
  consumerCount: number;
  note: string;
  evidence: EvidenceMeta;
}

export interface IncidentEvidenceLink {
  id: string;
  kind: IncidentEvidenceKind;
  kindLabel: string;
  refId: string;
  title: string;
  detail: string;
  at: string | null;
  confidence: IncidentEvidenceConfidence;
  confidenceLabel: string;
  confidenceNote: string;
  evidence: EvidenceMeta;
}

export interface IncidentEvidenceGroup {
  confidence: IncidentEvidenceConfidence;
  confidenceLabel: string;
  confidenceNote: string;
  count: number;
  items: IncidentEvidenceLink[];
}

export interface IncidentRunbookStep {
  order: number;
  title: string;
  detail: string;
  executed: boolean;
  note: string;
}

export interface IncidentRunbook {
  id: string;
  title: string;
  url: string;
  steps: IncidentRunbookStep[];
  executed: boolean;
  note: string;
  evidence: EvidenceMeta;
}

export interface IncidentActionItem {
  id: string;
  description: string;
  owner: string;
  dueAt: string | null;
  status: IncidentActionStatus;
  statusLabel: string;
  executed: boolean;
  note: string;
}

export interface IncidentRecurrence {
  count: number;
  lastOccurredAt: string | null;
  window: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface IncidentMTTR {
  state: IncidentMTTRState;
  stateLabel: string;
  seconds: number | null;
  display: string;
  formula: string;
  note: string;
  evidence: EvidenceMeta;
}

/** 事故列表行；也是 POST /api/v1/incidents/{id}/ack 的返回载荷。 */
export interface IncidentSummary {
  id: string;
  title: string;
  severity: IncidentSeverity;
  severityLabel: string;
  owner: string;
  status: IncidentStatus;
  statusLabel: string;
  ack: IncidentAck;
  detectedAt: string | null;
  resolvedAt: string | null;
  mttrSeconds: number | null;
  mttrDisplay: string;
  affectedAssetCount: number;
  affectedProductCount: number;
  affectedConsumerCount: number;
  confirmedEvidenceCount: number;
  temporalEvidenceCount: number;
  recurrenceCount: number;
  lastOccurredAt: string | null;
  localOnly: boolean;
  executionNote?: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface IncidentDetail {
  incident: IncidentSummary;
  timeline: IncidentTimelineEvent[];
  impact: IncidentImpact;
  evidenceLinks: IncidentEvidenceLink[];
  evidenceGroups: IncidentEvidenceGroup[];
  runbook: IncidentRunbook;
  rootCause: string;
  actionItems: IncidentActionItem[];
  recurrence: IncidentRecurrence;
  mttr: IncidentMTTR;
  ackBoundary: string;
  actionBoundary: string;
  evidenceBoundary: string;
  note: string;
  evidence: EvidenceMeta;
}

/** Ack 请求体：只有 by 与 note，状态与同步标记由服务端固定。 */
export interface IncidentAckInput {
  by: string;
  note?: string;
}

// ---------------------------------------------------------------------------
// 步骤 19 · 备份、复制、容灾与恢复演练（路线图 5.3.6）
//
// 全部为内置恢复演示数据：origin=demo、source=内置恢复演示数据、
// observedAt 为空、isEstimate=true。RPO / RTO 的 not-measured 不能被展示成达标；
// 外部存储未界定的责任不能被默认归给平台；不可变备份未启用必须显示风险。
// ---------------------------------------------------------------------------

export type RecoveryScopeItem =
  | 'data-files'
  | 'catalog-metadata'
  | 'permission-policy'
  | 'pipeline-config'
  | 'quality-rules'
  | 'lineage'
  | 'snapshot-manifest';
export type RecoveryCoverageState = 'included' | 'excluded' | 'unknown';
export type RecoveryStorageKind = 'managed' | 'external';
export type ReplicationMode = 'sync' | 'async' | 'none';
export type ReplicationStatus = 'healthy' | 'lagging' | 'failed' | 'not-configured' | 'not-collected';
export type RecoveryVerdict = 'met' | 'at-risk' | 'breached' | 'not-measured';
export type RecoveryMeasurementSource = 'drill' | 'incident' | 'not-measured';
export type ImmutabilityRiskLevel = 'none' | 'low' | 'medium' | 'high';
export type FailoverStatus = 'not-configured' | 'standby-ready' | 'failed-over' | 'failed-back';
export type FailoverResult = 'succeeded' | 'partial' | 'failed' | 'not-run';
export type RecoveryDrillResult = 'succeeded' | 'partial' | 'failed' | 'not-run';
export type RecoveryDrillScope = 'full' | 'catalog-metadata' | 'data-files' | 'permission-policy' | 'failover-failback';
export type RecoveryVerificationStatus = 'passed' | 'failed' | 'skipped' | 'not-run';
export type RecoveryIssueSeverity = 'high' | 'medium' | 'low';
export type RecoveryRequestState = 'pending';
export type RecoveryResponsibilityArea = 'backup' | 'fail-safe' | 'recovery';
export type RecoveryResponsibilityOwner = 'local-platform' | 'remote-catalog' | 'storage-provider' | 'data-owner' | 'undefined';

/** 恢复概览中的单个区块：未采集时 value 必须为 null，reason 必须说明原因。 */
export interface RecoveryBlock<T> {
  collected: boolean;
  reason?: string;
  value: T | null;
  evidence: EvidenceMeta;
}

export interface RecoveryScopeEntry {
  item: RecoveryScopeItem;
  label: string;
  state: RecoveryCoverageState;
  note: string;
}

export interface BackupPolicy {
  id: string;
  name: string;
  storageKind: RecoveryStorageKind;
  storageKindLabel: string;
  storageLocation: string;
  schedule: string;
  intervalSeconds: number | null;
  retentionDays: number | null;
  retentionNote: string;
  scope: RecoveryScopeEntry[];
  includedCount: number;
  excludedCount: number;
  unknownCount: number;
  lastSuccessAt: string | null;
  lastSuccessSizeBytes: number | null;
  lastSuccessObjectCount: number | null;
  lastSuccessNote: string;
  lastFailureAt: string | null;
  lastFailureReason: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface BackupState {
  policies: BackupPolicy[];
  note: string;
}

export interface ReplicationLagSample {
  at: string;
  lagSeconds: number;
}

export interface ReplicationTarget {
  id: string;
  name: string;
  storageKind: RecoveryStorageKind;
  storageKindLabel: string;
  scope: RecoveryScopeEntry[];
  targetRegion: string;
  targetCloud: string;
  mode: ReplicationMode;
  modeLabel: string;
  status: ReplicationStatus;
  statusLabel: string;
  statusReason: string;
  lagSeconds: number | null;
  lagSamples: ReplicationLagSample[];
  lastError: string;
  lastErrorAt: string | null;
  lastSyncAt: string | null;
  note: string;
  evidence: EvidenceMeta;
}

export interface ReplicationState {
  targets: ReplicationTarget[];
  note: string;
}

/** RPO / RTO 目标与实测。not-measured 表示没有实测值，绝不能显示成达标。 */
export interface RecoveryObjective {
  id: string;
  name: string;
  scope: string;
  storageKind: RecoveryStorageKind;
  storageKindLabel: string;
  rpoTargetSeconds: number | null;
  rpoActualSeconds: number | null;
  rpoVerdict: RecoveryVerdict;
  rpoVerdictLabel: string;
  rtoTargetSeconds: number | null;
  rtoActualSeconds: number | null;
  rtoVerdict: RecoveryVerdict;
  rtoVerdictLabel: string;
  measurementSource: RecoveryMeasurementSource;
  measurementSourceLabel: string;
  measurementRefId: string;
  measurementNote: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface RecoveryObjectives {
  objectives: RecoveryObjective[];
  note: string;
}

export interface ImmutabilityState {
  id: string;
  policyId: string;
  policyName: string;
  storageKind: RecoveryStorageKind;
  storageKindLabel: string;
  enabled: boolean;
  provider: string;
  mode: string;
  lockUntil: string | null;
  verification: string;
  verified: boolean;
  riskLevel: ImmutabilityRiskLevel;
  riskLevelLabel: string;
  riskNote: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface ImmutabilityCoverage {
  states: ImmutabilityState[];
  enabledCount: number;
  disabledCount: number;
  note: string;
}

export interface FailoverState {
  id: string;
  name: string;
  storageKind: RecoveryStorageKind;
  storageKindLabel: string;
  status: FailoverStatus;
  statusLabel: string;
  statusReason: string;
  primaryRegion: string;
  standbyRegion: string;
  lastFailoverAt: string | null;
  lastFailbackAt: string | null;
  executedBy: string;
  result: FailoverResult;
  resultLabel: string;
  resultNote: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface FailoverCoverage {
  states: FailoverState[];
  note: string;
}

export interface RecoveredObject {
  kind: string;
  name: string;
  sizeBytes: number | null;
}

export interface RecoveryVerificationStep {
  id: string;
  order: number;
  name: string;
  status: RecoveryVerificationStatus;
  statusLabel: string;
  detail: string;
  checkedBy: string;
}

export interface RecoveryDrillIssue {
  id: string;
  severity: RecoveryIssueSeverity;
  severityLabel: string;
  description: string;
  owner: string;
  followUp: string;
}

/** 一次恢复演练记录。演练不等于真实恢复：验证项与问题清单逐项保留。 */
export interface RecoveryDrill {
  id: string;
  name: string;
  scope: RecoveryDrillScope;
  scopeLabel: string;
  scopeNote: string;
  plannedAt: string | null;
  startedAt: string | null;
  completedAt: string | null;
  durationSeconds: number | null;
  result: RecoveryDrillResult;
  resultLabel: string;
  recoveryCompleted: boolean;
  executedBy: string;
  recoveredObjects: RecoveredObject[];
  recoveredObjectCount: number;
  recoveredDataBytes: number | null;
  verification: RecoveryVerificationStep[];
  verificationPassed: number;
  verificationFailed: number;
  issues: RecoveryDrillIssue[];
  measuredRpoSeconds: number | null;
  measuredRtoSeconds: number | null;
  sideEffects: string[];
  productionImpact: boolean;
  sideEffectNote: string;
  note: string;
  evidence: EvidenceMeta;
}

export interface StorageResponsibilityRow {
  storageKind: RecoveryStorageKind;
  storageKindLabel: string;
  area: RecoveryResponsibilityArea;
  areaLabel: string;
  owner: RecoveryResponsibilityOwner;
  ownerNote: string;
  undefined: boolean;
  detail: string;
}

export interface StorageResponsibility {
  rows: StorageResponsibilityRow[];
  definedCount: number;
  undefinedCount: number;
  managedSourceConnectionId: string;
  externalSourceConnectionId: string;
  note: string;
  evidence: EvidenceMeta;
}

/** GET /api/v1/recovery 的单对象载荷：六个区块各自独立 collected + 证据。 */
export interface RecoveryOverview {
  backup: RecoveryBlock<BackupState>;
  replication: RecoveryBlock<ReplicationState>;
  objectives: RecoveryBlock<RecoveryObjectives>;
  immutability: RecoveryBlock<ImmutabilityCoverage>;
  failover: RecoveryBlock<FailoverCoverage>;
  responsibility: RecoveryBlock<StorageResponsibility>;
  note: string;
  evidence: EvidenceMeta;
}

/** 演练申请：只有 scope 与可选 reason，状态与执行标记由服务端固定。 */
export interface RecoveryDrillRequestInput {
  scope: RecoveryDrillScope;
  reason?: string;
}

export interface RecoveryDrillRequestImpact {
  scope: RecoveryDrillScope;
  scopeLabel: string;
  includesManagedStorage: boolean;
  includesExternalStorage: boolean;
  affectedSystems: string[];
  productionImpactRisk: string;
  estimatedDurationNote: string;
  executionBoundary: string;
  impactNote: string;
  evidence: EvidenceMeta;
}

/** 待审批的演练申请：固定 requiresApproval=true、executed=false、state=pending。 */
export interface RecoveryDrillRequest {
  requestId: string;
  scope: RecoveryDrillScope;
  scopeLabel: string;
  reason: string;
  requestedAt: string;
  requiresApproval: boolean;
  executed: boolean;
  state: RecoveryRequestState;
  impact: RecoveryDrillRequestImpact;
  riskNotes: string[];
  executionNote: string;
  note: string;
  evidence: EvidenceMeta;
}

/* ---------------------------------------------------------------------------
 * 步骤 21 · 语义层、指标层与认证指标（路线图 5.1.7、7.1、8）
 *
 * 认证状态（certification）是定义状态，不是验证结果；已验证的自然语言问题
 * 单独由 verifiedQuestions + verificationState 表达，未采集时是 not-collected。
 * Agent 消费者只登记标识与类型，治理细节属于步骤 22。
 * ------------------------------------------------------------------------- */

export type MetricCertification = 'certified' | 'draft' | 'deprecated' | 'pending-review';
export type MetricAggregation = 'sum' | 'count' | 'distinct-count' | 'avg' | 'ratio' | 'custom';
export type MetricTimeBasis = 'event-time' | 'processing-time';
export type EntityCardinality = 'one-to-one' | 'one-to-many' | 'many-to-one' | 'many-to-many';
export type SemanticConsumerKind = 'dashboard' | 'bi' | 'alert' | 'agent';
export type SemanticEntityKind = 'fact' | 'dimension';
export type SemanticAssetRole = 'fact' | 'dimension' | 'bridge';

/** 业务实体：业务概念与其物理资产、主键、粒度与 Owner 的绑定。 */
export interface SemanticEntity {
  id: string;
  name: string;
  displayName: string;
  description: string;
  kind: SemanticEntityKind;
  assetId: string;
  assetName: string;
  primaryKey: string[];
  grain: string;
  dimensions: string[];
  owner: string;
  evidence: EvidenceMeta;
}

/** 实体关系：Join 路径、基数、防重复计数规则与 fan-out 标记。 */
export interface EntityRelationship {
  id: string;
  name: string;
  leftEntityId: string;
  leftEntityName: string;
  rightEntityId: string;
  rightEntityName: string;
  joinPath: string;
  cardinality: EntityCardinality;
  dedupRule: string;
  fanOutRisk: boolean;
  fanOutNote: string;
  owner: string;
  evidence: EvidenceMeta;
}

/** 指标时间语义：事件时间 / 处理时间、时区、期间定义与迟到数据策略。 */
export interface MetricTimeSemantics {
  basis: MetricTimeBasis;
  eventTimeField: string;
  timezone: string;
  period: string;
  lateDataPolicy: string;
  note: string;
}

/** 指标单位与展示格式（含小数位）。 */
export interface MetricUnit {
  unit: string;
  displayUnit: string;
  decimals: number;
  format: string;
}

export interface MetricEntityDependency {
  entityId: string;
  entityName: string;
  assetId: string;
  assetName: string;
  fields: string[];
}

export interface MetricRelationshipDependency {
  relationshipId: string;
  name: string;
  cardinality: EntityCardinality;
  dedupRule: string;
  fanOutRisk: boolean;
}

/** fan-out 风险与处理方式；risk=false 时 handling 仍需说明为何不会被放大。 */
export interface MetricFanOut {
  risk: boolean;
  source: string;
  handling: string;
  note: string;
}

export interface MetricConsumer {
  kind: SemanticConsumerKind;
  id: string;
  name: string;
  purpose: string;
  note: string;
  evidence: EvidenceMeta;
}

/** 已验证的自然语言问题与 SQL 样本：必须同时具备问题、SQL、验证人与验证时间。 */
export interface VerifiedQuestion {
  id: string;
  question: string;
  sql: string;
  verifiedBy: string;
  verifiedAt: string;
  note: string;
}

/** 历史口径冲突与最终采纳理由。 */
export interface MetricConflict {
  id: string;
  label: string;
  description: string;
  alternatives: string[];
  decision: string;
  rationale: string;
  decidedBy: string;
  decidedAt: string;
}

export interface MetricChangeEntry {
  version: string;
  changedAt: string;
  changedBy: string;
  summary: string;
}

/** 指标完整定义（Record[MetricDefinitionDetail]）。 */
export interface MetricDefinitionDetail {
  id: string;
  name: string;
  displayName: string;
  description: string;
  synonyms: string[];
  aggregation: MetricAggregation;
  formula: string;
  filters: string[];
  timeSemantics: MetricTimeSemantics;
  unit: MetricUnit;
  version: string;
  owner: string;
  certification: MetricCertification;
  certificationNote: string;
  changeLog: MetricChangeEntry[];
  dependencies: MetricEntityDependency[];
  relationships: MetricRelationshipDependency[];
  fanOut: MetricFanOut;
  consumers: MetricConsumer[];
  verifiedQuestions: VerifiedQuestion[];
  verificationState: DataState;
  verificationNote: string;
  conflicts: MetricConflict[];
  grainUnique: boolean;
  grainNote: string;
  note: string;
  evidence: EvidenceMeta;
}

/** 指标注册表条目（Collection[MetricDefinitionSummary]）。 */
export interface MetricDefinitionSummary {
  id: string;
  name: string;
  displayName: string;
  certification: MetricCertification;
  owner: string;
  version: string;
  aggregation: MetricAggregation;
  unit: string;
  timeBasis: MetricTimeBasis;
  dependencyAssetIds: string[];
  dependencyAssetNames: string[];
  consumerCount: number;
  consumerKinds: SemanticConsumerKind[];
  fanOutRisk: boolean;
  verifiedQuestionCount: number;
  hasVerifiedSamples: boolean;
  conflictCount: number;
  grainUnique: boolean;
  evidence: EvidenceMeta;
}

/** 资产在语义层中的角色、相关实体、指标与关系（Record[AssetSemantics]）。 */
export interface AssetSemantics {
  assetId: string;
  assetName: string;
  namespace: string;
  role: SemanticAssetRole;
  roleNote: string;
  entities: SemanticEntity[];
  metrics: MetricDefinitionSummary[];
  relationships: EntityRelationship[];
  note: string;
  evidence: EvidenceMeta;
}

/* ---------------------------------------------------------------------------
 * 步骤 22 · AI 资产治理（路线图 5.1.7、7.2、8）
 *
 * AI 资产是湖仓资产的扩展类型，不新增独立导航页（路线图 7.2）。
 * 证据边界：策略未采集（not-collected）时敏感暴露风险只能是 undetermined，
 * 不能视为已安全；低置信度分类只作为建议；Token 与成本是估算，不是账单；
 * 执行 Trace 的 traceState 恒为 field-match，载荷中不存在 traceId 字段。
 * ------------------------------------------------------------------------- */

export type AIAssetKind = 'model' | 'agent' | 'tool' | 'vector-index' | 'feature-table' | 'function' | 'endpoint';
export type AIAssetStatus = 'active' | 'deprecated' | 'pending-review' | 'not-configured';
export type AIPolicyCoverage = 'covered' | 'partial' | 'uncovered' | 'not-collected';
export type AIRiskLevel = 'low' | 'medium' | 'high' | 'critical' | 'undetermined';
export type AISampleState = 'sufficient' | 'insufficient-samples' | 'not-collected';
export type AITraceNodeKind = 'tool-call' | 'data-read' | 'model-call' | 'return';
export type AITraceNodeStatus = 'ok' | 'error' | 'skipped';
export type AIConfigChangeKind =
  | 'model-version'
  | 'tool-set'
  | 'system-prompt'
  | 'semantic-view'
  | 'data-object'
  | 'lifecycle';
export type AIGovernanceFlag =
  | 'deprecated-still-called'
  | 'policy-not-collected'
  | 'low-confidence-only'
  | 'insufficient-samples'
  | 'sensitive-exposure'
  | 'not-configured';
export type AIChainNodeSource = 'lineage' | 'ai-registry';
export type AIChainEdgeSource = 'lineage' | 'declared-dependency' | 'serving-endpoint';
/** 关联证据的两级因果标注（与 incidents.go 的 IncidentEvidenceConfidence 镜像）。 */
export type AIEvidenceConfidence = 'confirmed' | 'temporal';

/** Token 用量：合计必须等于输入 + 输出。 */
export interface AITokenUsage {
  inputTokens: number;
  outputTokens: number;
  totalTokens: number;
}

/** model-inference 估算成本：isEstimate=true、isBill=false，不是账单。 */
export interface AICostEstimate {
  category: CostCategory;
  basis: string;
  amountCny: number;
  currency: string;
  isEstimate: boolean;
  isBill: boolean;
  pricingBasis: string;
  delayHours: number;
  delayNote: string;
  nonBillingNote: string;
  note?: string;
  evidence: EvidenceMeta;
}

/** 调用与成本分块：样本不足 / 未采集时分项为 null，绝不写成 0。 */
export interface AICallMetrics {
  state: DataState;
  sampleState: AISampleState;
  reason?: string;
  window: string;
  callCount: number | null;
  minSamples: number;
  tokens: AITokenUsage | null;
  latencyP50Ms: number | null;
  latencyP95Ms: number | null;
  errorRate: number | null;
  cost: AICostEstimate | null;
  note: string;
  evidence: EvidenceMeta;
}

export interface AIDataDependency {
  assetId: string;
  assetName: string;
  columns: string[];
  purpose: string;
  note?: string;
  evidence: EvidenceMeta;
}

export interface AISemanticView {
  metricId: string;
  displayName: string;
  purpose: string;
  evidence: EvidenceMeta;
}

export interface AIFeatureSource {
  nodeId: string;
  name: string;
  kind: AIAssetKind;
  purpose: string;
  evidence: EvidenceMeta;
}

export interface AIToolUsage {
  id: string;
  name: string;
  purpose: string;
  accessesSensitiveData: boolean;
  sensitiveColumns: string[];
  callCount: number | null;
  note?: string;
  evidence: EvidenceMeta;
}

/** 敏感列分类：低置信度只作为建议，不是确定结论。 */
export interface SensitiveColumnExposure {
  assetId: string;
  assetName: string;
  column: string;
  tag: AccessSensitiveTag | string;
  source: AccessClassificationSource | string;
  confidence: number;
  lowConfidence: boolean;
  lastScannedAt: string | null;
  note?: string;
}

/** 敏感暴露：策略覆盖四态 + 风险等级 + 依据。 */
export interface AISensitiveExposure {
  accessesSensitive: boolean;
  scanState: DataState;
  scanReason?: string;
  threshold: number;
  columns: SensitiveColumnExposure[];
  lowConfidenceCount: number;
  policyCoverage: AIPolicyCoverage;
  policyNote: string;
  rowFilterState: AccessPolicyDisplayState;
  columnMaskState: AccessPolicyDisplayState;
  tagPolicyState: AccessPolicyDisplayState;
  projectionState: AccessPolicyDisplayState;
  sensitiveAccessCount7d: number | null;
  accessWindow: string;
  riskLevel: AIRiskLevel;
  riskReasons: string[];
  note: string;
  evidence: EvidenceMeta;
}

export interface AIConfigChangeItem {
  kind: AIConfigChangeKind;
  label: string;
  before: string;
  after: string;
  changed: boolean;
}

export interface AIConfigChange {
  id: string;
  changedAt: string;
  changedBy: string;
  items: AIConfigChangeItem[];
  summary: string;
  evidence: EvidenceMeta;
}

/** 执行节点：字段匹配关联，不是分布式 Trace。 */
export interface AITraceNode {
  id: string;
  kind: AITraceNodeKind;
  label: string;
  startedAt: string;
  endedAt: string;
  status: AITraceNodeStatus;
  detail: string;
  matchField: string;
  confidence: AIEvidenceConfidence;
  confidenceLabel: string;
  confidenceNote: string;
  evidence: EvidenceMeta;
}

export interface AIExecutionTrace {
  state: DataState;
  reason?: string;
  traceState: string;
  traceStateLabel: string;
  explanation: string;
  distributedTrace: boolean;
  matchFields: string[];
  nodes: AITraceNode[];
  note: string;
  evidence: EvidenceMeta;
}

export interface AIChainNode {
  nodeId: string;
  name: string;
  kind: LineageNodeKind;
  assetKind?: AIAssetKind;
  assetId?: string;
  namespace: string;
  owner: string;
  source: AIChainNodeSource;
  inLineage: boolean;
  registered: boolean;
  note: string;
  evidence: EvidenceMeta;
}

export interface AIChainEdge {
  fromNodeId: string;
  toNodeId: string;
  source: AIChainEdgeSource;
  purpose: string;
  producerId?: string;
  confidence: AIEvidenceConfidence;
  evidence: EvidenceMeta;
}

export interface AIEndToEndLineage {
  state: DataState;
  reason?: string;
  rootNodeId?: string;
  nodes: AIChainNode[];
  edges: AIChainEdge[];
  note: string;
  evidence: EvidenceMeta;
}

/** AI 资产治理明细（Record[AIAssetDetail]）。 */
export interface AIAssetDetail {
  id: string;
  name: string;
  namespace: string;
  kind: AIAssetKind;
  version: string;
  owner: string;
  status: AIAssetStatus;
  endpoint?: string;
  description: string;
  dataDependencies: AIDataDependency[];
  featureSources: AIFeatureSource[];
  semanticViews: AISemanticView[];
  tools: AIToolUsage[];
  calls: AICallMetrics;
  exposure: AISensitiveExposure;
  configChanges: AIConfigChange[];
  configChangeState: DataState;
  configChangeNote: string;
  trace: AIExecutionTrace;
  lineage: AIEndToEndLineage;
  note: string;
  evidence: EvidenceMeta;
}

/** AI 资产注册表条目（Collection[AIAssetSummary]）。 */
export interface AIAssetSummary {
  id: string;
  name: string;
  kind: AIAssetKind;
  version: string;
  owner: string;
  status: AIAssetStatus;
  endpoint?: string;
  callCount: number | null;
  callSampleState: AISampleState;
  totalTokens: number | null;
  exposureRisk: AIRiskLevel;
  policyCoverage: AIPolicyCoverage;
  sensitiveColumnCount: number;
  lowConfidenceCount: number;
  estimatedCostCny: number | null;
  costIsEstimate: boolean;
  traceState: string;
  governanceFlags: AIGovernanceFlag[];
  governanceNote: string;
  evidence: EvidenceMeta;
}

/** 消费某个湖仓资产的 AI 资产摘要。 */
export interface AssetAIConsumer {
  assetId: string;
  name: string;
  kind: AIAssetKind;
  version: string;
  owner: string;
  status: AIAssetStatus;
  purpose: string;
  callCount: number | null;
  sampleState: AISampleState;
  totalTokens: number | null;
  exposureRisk: AIRiskLevel;
  policyCoverage: AIPolicyCoverage;
  sensitiveColumnCount: number;
  lowConfidenceCount: number;
  traceState: string;
  governanceFlags: AIGovernanceFlag[];
  evidence: EvidenceMeta;
}

export interface AIRiskCount {
  level: AIRiskLevel;
  count: number;
}

export interface AIPolicyCoverageCount {
  coverage: AIPolicyCoverage;
  count: number;
}

export interface AssetAIExposureSummary {
  consumerCount: number;
  sensitiveConsumerCount: number;
  attentionCount: number;
  maxRisk: AIRiskLevel;
  riskCounts: AIRiskCount[];
  coverageCounts: AIPolicyCoverageCount[];
  sensitiveColumns: string[];
  lowConfidenceCount: number;
  totalTokens: number | null;
  note: string;
  evidence: EvidenceMeta;
}

/** 资产 AI 上下文（Record[AssetAIContext]）。 */
export interface AssetAIContext {
  assetId: string;
  assetName: string;
  namespace: string;
  consumers: AssetAIConsumer[];
  exposure: AssetAIExposureSummary;
  chain: AIEndToEndLineage;
  note: string;
  evidence: EvidenceMeta;
}

/* ---------------------------------------------------------------------------
 * 治理总览（步骤 23），与 internal/control/governance.go 严格镜像。
 * 指标未采集 / 空集合 / 样本不足时 value 为 null，前端不得显示为 0。
 * ------------------------------------------------------------------------- */

export type GovernanceMetricState =
  | 'collected'
  | 'insufficient-samples'
  | 'empty'
  | 'not-collected'
  | 'not-connected'
  | 'permission-denied'
  | 'collection-failed';

export type GovernanceWindow = '24h' | '7d' | '30d';

export interface GovernanceQueryParam {
  key: string;
  value: string;
}

/** 下钻目标：页面标识 + 该页真实使用的 URL 参数（qtab / itab / ptab / atab / asset / pipeline）。 */
export interface GovernanceDrilldown {
  page: PageKey;
  label: string;
  params: GovernanceQueryParam[];
}

export interface GovernanceContributor {
  label: string;
  dimension: string;
  amount?: number | null;
  share?: number | null;
  currency?: string;
  note?: string;
}

export interface GovernanceMetric {
  id: string;
  label: string;
  description?: string;
  value: number | null;
  unit: string;
  display?: string;
  state: GovernanceMetricState;
  reason?: string;
  evidence: EvidenceMeta;
  source: string;
  filterApplied: boolean;
  filterNote?: string;
  appliedFilters: string[];
  drilldown: GovernanceDrilldown;
  contributors: GovernanceContributor[];
  numerator?: number | null;
  denominator?: number | null;
}

export interface GovernanceGroup {
  id: string;
  label: string;
  description?: string;
  note?: string;
  metrics: GovernanceMetric[];
}

export interface GovernanceAppliedFilters {
  environment: string;
  domain: string;
  owner: string;
  window: string;
  windowLabel: string;
  requested: string[];
  summary: string;
}

export interface GovernanceSnapshot {
  generatedAt: string;
  filters: GovernanceAppliedFilters;
  groups: GovernanceGroup[];
  notes: string[];
  evidence: EvidenceMeta;
}

export interface GovernanceFilterOption {
  value: string;
  label: string;
  count: number;
  sources: string[];
}

export interface GovernanceFilterOptions {
  environments: GovernanceFilterOption[];
  domains: GovernanceFilterOption[];
  owners: GovernanceFilterOption[];
  windows: GovernanceFilterOption[];
  defaultWindow: string;
  note: string;
  evidence: EvidenceMeta;
}

/** 前端治理筛选状态；空字符串表示「全部」。 */
export interface GovernanceFilters {
  environment: string;
  domain: string;
  owner: string;
  window: GovernanceWindow;
}
