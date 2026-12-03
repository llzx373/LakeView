package control

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

type State struct {
	mu               sync.RWMutex
	snapshot         Snapshot
	sequence         int
	generator        *MonitorGenerator
	manualStatuses   map[string]string
	observedServices map[string]Service
	observedMode     string
	observedRuntime  string
	// profiles / dataProducts / schemas 是资产画像、数据产品与 Schema 明细的按需数据，
	// 不进入 2 秒 SSE 快照。它们由内置演示目录构造，分别随
	// GET /api/v1/assets/{id}/profile 与 GET /api/v1/assets/{id}/schema 返回 Record[T]。
	profiles     map[string]AssetProfile
	dataProducts map[string]DataProduct
	schemas      map[string]AssetSchema
	// lineage 是步骤 05 的演示血缘索引，同样不进入 SSE 快照；
	// 表级/列级展开与影响分析都通过独立 GET 返回 Record[T]。
	lineage *lineageIndex
	// quality 是步骤 06 的演示质量域索引（规则、结果、趋势、失败样本与事故），
	// 通过 GET /api/v1/assets/{id}/quality 按需返回，不进入 SSE 快照；
	// qualityCoverage 是全局覆盖率，通过 GET /api/v1/quality/coverage 返回。
	quality         map[string]AssetQuality
	qualityCoverage QualityCoverage
	// runs 是步骤 07 的演示运行历史（按链路分组，新→旧）；runRequests 记录
	// 重跑/回填申请——只登记、不执行。二者都不进入 2 秒一次的 SSE 快照。
	runs          map[string]*pipelineRunHistory
	runRequests   []RunRequest
	runRequestSeq int
	// streaming 是步骤 08 的演示流处理正确性数据（按链路分组：lag、CDC 位点、
	// watermark、checkpoint、savepoint、backpressure、exactly-once 覆盖与 DLQ）；
	// replayRequests 记录重放申请——只登记、不执行。二者都不进入 2 秒一次的 SSE 快照。
	streaming        map[string]*StreamingCorrectness
	replayRequests   []ReplayRequest
	replayRequestSeq int
	// queries 是步骤 09 的演示通用 SQL 查询历史（查询、IO、资源、阶段、算子树、
	// 成本估算、指纹统计与排行榜）。查询明细与排行榜都通过独立 GET 返回，
	// 不进入 2 秒一次的 SSE 快照；成本只给单查询粒度的估算，成本域属于步骤 14。
	queries *queryIndex
	// history 是步骤 10 的长期历史存储（分钟/小时/天级落盘）。
	// 它由 cmd/lakeview/main.go 在启动时加载历史并挂载；SSE 快照不包含历史数据，
	// 历史写盘也在独立协程中进行，不阻塞 2 秒一次的推进。
	history *HistoryStore
	// tableSnapshots 是步骤 11 的 Iceberg 快照与表维护演示域：快照、分支 / 标签、
	// 回滚点、保留与时间旅行、文件健康、分区统计、元数据状态、维护历史与自动维护。
	// 它通过独立 GET 返回 Record[T]，不进入 2 秒一次的 SSE 快照；
	// maintenanceRequests 只登记待审批申请——绝不执行任何维护动作。
	tableSnapshots        map[string]*tableSnapshotDomain
	maintenanceRequests   []MaintenanceRequest
	maintenanceRequestSeq int
	// interop 是步骤 12 的开放表格式互操作与责任边界演示域：Catalog 所有权、存储边界、
	// 引擎读写矩阵、表类型责任、Catalog 同步、写冲突、成本口径 / Egress 风险与责任矩阵。
	// 它通过独立 GET 返回 Record[InteropBoundary]，不进入 2 秒一次的 SSE 快照。
	interop map[string]*InteropBoundary
	// access 是步骤 13 的实际权限、敏感数据与访问审计演示域：有效权限、四类策略、
	// 敏感分类、访问记录、权限变更、凭证与网络边界。它通过独立 GET 返回
	// Record[AssetAccess] / Collection[AccessRecord] / Collection[PermissionChange]，
	// 不进入 2 秒一次的 SSE 快照；connectionAccess 承载连接访问意图与实际生效权限。
	access           map[string]*assetAccessDomain
	connectionAccess map[string]*ConnectionAccessSummary
	// costs 是步骤 14 的成本、预算与单位经济性演示域：成本记录（三种口径严格分离）、
	// 预算与预测超支、单位经济性与规则异常。四个 GET 接口都按需读取，
	// 不进入 2 秒一次的 SSE 快照；单位经济性在请求时复用步骤 07 的成功运行分母。
	costs *costDomain
	// warehouses 是步骤 15 的 Warehouse、工作负载与容量管理演示域：Warehouse 列表、
	// 详情（Auto-scale / Slot / 资源联合分析 / 对象存储 / 容量三分 / 工作负载组 / 建议）
	// 与「资源变更 × 查询性能」叠加时间线。三个 GET 都按需读取，不进入 2 秒 SSE 快照；
	// 容量建议只登记不执行，时间线两侧数据都是演示构造。
	warehouses *warehouseDomain
	// declaratives 是步骤 16 的声明式刷新演示域：动态表、物化视图与 Streaming Table 的
	// 定义、依赖、刷新模式与原因、Target Lag / 实际新鲜度、调度与失败、刷新历史、
	// 一致性快照组、冻结与回填、按对象归集的估算成本，以及只登记不执行的手动刷新 /
	// 暂停 / 恢复申请。四个接口都按需读取，不进入 2 秒 SSE 快照。
	declaratives *declarativeDomain
	// deployments 是步骤 17 的部署版本演示域：定义版本、Git Commit、Artifact 摘要、
	// 计划 / 已应用 / 已验证三状态、配置与定义差异、部署前后性能窗口的相关性观察、
	// 回滚证据、配置漂移，以及只登记不执行的回滚申请。四个接口都按需读取，
	// 不进入 2 秒 SSE 快照。
	deployments *deploymentDomain
	// incidents 是步骤 18 的告警 / 事故 / SLO 演示域：SLI（公式、来源、窗口、排除条件
	// 与错误预算）、告警规则（条件、阈值、持续时间、分组、抑制、通知送达）与事故
	// （时间线、影响面、关联证据、Runbook、根因、行动项、复发与 MTTR）。
	// 五个接口都按需读取，不进入 2 秒 SSE 快照；Ack 是唯一允许的本地状态变更，
	// 只登记在内存，不写任何外部告警系统。
	incidents *incidentDomain
	// recovery 是步骤 19 的备份、复制、容灾与恢复演练演示域：备份策略与覆盖矩阵、
	// 复制目标与延迟趋势、RPO / RTO 目标与实测、不可变备份、Failover / Failback、
	// 逐项验证的恢复演练，以及沿用步骤 12 责任矩阵的存储责任边界。
	// 三个接口都按需读取，不进入 2 秒 SSE 快照；演练申请只登记在内存，
	// 绝不执行恢复、Failover、Failback 或数据回滚。
	recovery *recoveryDomain
	// usage 是步骤 20 的数据使用热度、消费者与共享关系演示域：查询热度、趋势与高峰时段、
	// 高频消费者、上下游依赖、共享对象（内部清单 / Marketplace / 外部订阅）、风险资产
	// 与弃用流程。四个接口都按需读取，不进入 2 秒 SSE 快照；弃用申请只登记在内存，
	// 绝不发送通知或改变共享 / 弃用状态。
	usage *usageDomain
	// semantics 是步骤 21 的语义层与指标层演示域：业务实体、实体关系（Join 路径、基数、
	// 防重复计数规则与 fan-out 标记）与指标定义（公式、聚合、时间语义、版本、认证状态、
	// 变更记录、依赖、消费者、已验证问题与口径冲突）。三个接口都按需读取，
	// 不进入 2 秒 SSE 快照；认证状态只描述定义评审，验证样本必须单独采集。
	semantics *semanticDomain
	// aiAssets 是步骤 22 的 AI 资产治理演示域：模型、Agent、工具、调用与 Token、
	// 敏感暴露、配置变更、执行 Trace（字段匹配，非分布式）与端到端血缘。
	// 三个接口都按需读取，不进入 2 秒 SSE 快照；策略未采集 / 分类未采集时
	// 风险等级只能是 undetermined，不能视为已安全。
	aiAssets *aiAssetDomain
}

func NewState() *State {
	now := time.Now()
	// 演示目录在控制面启动时构造一次：每张表的 Schema、快照、压缩与维护状态互不相同，
	// 并统一标记为 demo 来源，避免前端继续使用固定 Schema / 固定快照号 / 固定验证标签。
	assets := demoAssets(now)
	profiles, dataProducts := demoCatalog(assets, now)
	// 质量分迁移：asset 模型不再保存固定的 99.8 演示分数。质量域先由规则结果计算，
	// 再把“分数状态 / 分数 / 规则数 / 失败与未处理事故数”的最小摘要回填到 Asset.Quality，
	// 供资产列表解释；完整规则、结果、失败样本与事故仍只走独立 GET。
	quality, qualityCoverage, qualitySummaries := demoQuality(assets, profiles, dataProducts, now)
	for index := range assets {
		if summary, ok := qualitySummaries[assets[index].ID]; ok {
			assets[index].Quality = summary
		}
	}
	schemas := demoSchemas(assets, now)
	lineage := demoLineage(assets, profiles, schemas, now)
	state := &State{manualStatuses: map[string]string{}, generator: NewMonitorGenerator(), profiles: profiles, dataProducts: dataProducts, schemas: schemas, lineage: lineage, quality: quality, qualityCoverage: qualityCoverage, runs: demoRunHistory(now), runRequests: []RunRequest{}, snapshot: Snapshot{
		Timestamp: now, Mode: "simulation", Runtime: "SIMULATION · GO CONTROL PLANE ONLINE",
		Metrics: []Metric{
			{ID: "throughput", Label: "实时摄取吞吐", Value: "128.46", Unit: "K evt/s", Delta: "+12.8%", Trend: "up", Hint: "运行链路求和 · 2 秒采样", Evidence: initialMetricEvidence("K evt/s")},
			{ID: "latency", Label: "端到端延迟 P95", Value: "238", Unit: "ms", Delta: "-18.2%", Trend: "down", Hint: "链路 P95 峰值 · 2 秒采样", Evidence: initialMetricEvidence("ms")},
			{ID: "storage", Label: "湖仓数据总量", Value: "2.84", Unit: "PB", Delta: "+64.2 TB", Trend: "up", Hint: "按 2 KiB / 事件推算 · 会话累计", Evidence: initialMetricEvidence("PB")},
			{ID: "jobs", Label: "活跃同步链路", Value: "42", Unit: "/ 45", Delta: "99.99%", Trend: "neutral", Hint: "与当前链路状态一致", Evidence: initialMetricEvidence("/ 45")},
		},
		Capacity:           DeclaredClusterCapacity(),
		ThroughputSeries:   []float64{},
		ThroughputBaseline: []float64{},
		LatencySeries:      []float64{},
		StorageSeries:      []float64{},
		JobsSeries:         []float64{},
		Services: []Service{
			{ID: "flink", Kind: "cluster", Name: "Apache Flink", Role: "STREAM COMPUTE", Status: "offline", Version: "2.3.0", Nodes: 3, CPU: 0, Memory: 0, Latency: 0, Description: "实时计算引擎 · Exactly-once 状态一致性", Endpoint: "jobmanager:8081", URL: "http://localhost:8081"},
			{ID: "starrocks", Kind: "cluster", Name: "StarRocks", Role: "REALTIME OLAP", Status: "offline", Version: "4.0", Nodes: 4, CPU: 0, Memory: 0, Latency: 0, Description: "实时分析引擎 · 3 BE + 1 FE", Endpoint: "frontend:9030", URL: "http://localhost:8030"},
			{ID: "rustfs", Kind: "cluster", Name: "RustFS", Role: "OBJECT STORAGE", Status: "offline", Version: "1.0.0", Nodes: 4, CPU: 0, Memory: 0, Latency: 0, Description: "S3 兼容对象存储 · 分布式 Erasure Coding", Endpoint: "s3:9000", URL: "http://localhost:19001"},
			{ID: "iceberg", Kind: "definition", Name: "Apache Iceberg", Role: "OPEN TABLE FORMAT", Status: "offline", Version: "1.12", Nodes: 1, CPU: 0, Memory: 0, Latency: 0, Description: "开放表格式 · ACID / Schema Evolution", Endpoint: "catalog:8181"},
		},
		Pipelines: []Pipeline{
			{ID: "pl-orders", Name: "交易订单实时入湖", Source: "PostgreSQL", Target: "Iceberg / orders", Status: "running", Throughput: 42860, Latency: 184, Parallelism: 8, Checkpoint: "12 秒前", UpdatedAt: now},
			{ID: "pl-events", Name: "用户行为流式同步", Source: "Kafka", Target: "Iceberg / events", Status: "running", Throughput: 68420, Latency: 216, Parallelism: 12, Checkpoint: "8 秒前", UpdatedAt: now},
			{ID: "pl-inventory", Name: "库存变更镜像", Source: "MySQL", Target: "StarRocks / inventory", Status: "running", Throughput: 12840, Latency: 302, Parallelism: 4, Checkpoint: "21 秒前", UpdatedAt: now},
			{ID: "pl-payment", Name: "支付清结算宽表", Source: "Kafka", Target: "StarRocks / payment", Status: "running", Throughput: 8640, Latency: 196, Parallelism: 6, Checkpoint: "16 秒前", UpdatedAt: now},
			{ID: "pl-archive", Name: "历史订单归档", Source: "Oracle", Target: "Iceberg / archive", Status: "paused", Throughput: 0, Latency: 0, Parallelism: 2, Checkpoint: "2 小时前", UpdatedAt: now},
		},
		Assets: assets,
		Events: []Event{
			{ID: "e1", Time: now.Format("15:04:05"), Type: "commit", Title: "Iceberg 快照已提交", Detail: fmt.Sprintf("%s · snapshot %s", assets[0].Name, assets[0].CurrentSnapshotID)},
			{ID: "e2", Time: now.Add(-4 * time.Second).Format("15:04:05"), Type: "checkpoint", Title: "Checkpoint 完成", Detail: "用户行为流式同步 · 68.4 MB · 1.8s"},
			{ID: "e3", Time: now.Add(-8 * time.Second).Format("15:04:05"), Type: "query", Title: "StarRocks 查询加速", Detail: "payment_wide · 18ms · 命中物化视图"},
			{ID: "e4", Time: now.Add(-15 * time.Second).Format("15:04:05"), Type: "schema", Title: "Schema 演进已应用", Detail: "customer_360 · ADD COLUMN membership_tier"},
			{ID: "e5", Time: now.Add(-22 * time.Second).Format("15:04:05"), Type: "system", Title: "RustFS 分片校验通过", Detail: "4 / 4 节点 · 128 / 128 数据块"},
		},
		Federation: NewFederationWorkspace(),
	}}
	state.observedServices = make(map[string]Service, len(state.snapshot.Services))
	for _, service := range state.snapshot.Services {
		state.observedServices[service.ID] = service
	}
	state.observedMode = state.snapshot.Mode
	state.observedRuntime = state.snapshot.Runtime
	// 流处理正确性演示数据依赖演示血缘图（重放影响复用下游分析）与运行历史（重放行数上界），
	// 因此必须在二者构造完成后初始化。
	state.streaming = demoStreaming(now, state.lineage, state.runs)
	state.replayRequests = []ReplayRequest{}
	// 查询历史演示数据同样在血缘图之后构造：查询详情会用查询 ID 反查血缘 producerId，
	// 形成从查询工作负载到资产 / 血缘页的跨页证据链。
	state.queries = demoQueryIndex(now)
	// 快照与维护演示域依赖资产目录、资产画像与 Schema 分区布局；
	// 它在查询演示数据之后构造，读取时深拷贝，同样不进入 SSE 快照。
	state.tableSnapshots = demoTableSnapshots(assets, profiles, schemas, now)
	state.maintenanceRequests = []MaintenanceRequest{}
	// 互操作演示域在联邦工作区之后构造：连接 ID、名称与访问模式直接取自快照，
	// 避免两处枚举漂移；它同样不进入 SSE 快照，读取时深拷贝。
	state.interop = demoInteropBoundaries(state.snapshot.Federation, now)
	// 权限与访问演示域依赖资产目录（资产 ID / 名称）、继承链与四类策略；
	// 连接访问摘要复用联邦连接定义，二者都不进入 SSE 快照，读取时深拷贝。
	state.access = demoAccessDomains(assets, now)
	state.connectionAccess = demoConnectionAccess(state.snapshot.Federation, now)
	// 成本演示域只依赖启动时间：13 个成本类别、5 个项目 / 3 个环境 / 5 个 Owner，
	// 以及 4 个预算。成本不是实时遥测，因此它既不进入 SSE 快照，也不由生成器推进。
	state.costs = demoCosts(now)
	// Warehouse 演示域同样只依赖启动时间：5 个形态不同的 Warehouse（健康低负载、
	// 持续饱和、Spill 压力、长期低利用、已挂起），每个都带容量三分口径与叠加时间线。
	// 时间线的性能侧是演示构造采样，绝不标成 runtime；它也不进入 SSE 快照。
	state.warehouses = demoWarehouses(now)
	// 声明式刷新演示域依赖步骤 05 血缘图（基表 / 下游依赖直接取自既有节点，避免两处漂移）
	// 与 Warehouse 演示域（刷新历史引用 Warehouse ID）。它同样不进入 SSE 快照。
	state.declaratives = demoDeclaratives(state.lineage, now)
	// 部署版本演示域依赖步骤 05 血缘（回滚影响范围复用影响分析）、步骤 04 Schema 变更申请
	// （变更 ID 直接复用）与资产目录（资产名称）。它同样不进入 SSE 快照。
	state.deployments = demoDeployments(assets, schemas, state.lineage, now)
	// 告警 / 事故 / SLO 演示域依赖演示目录（资产与数据产品名称）与步骤 06 的质量事故
	// （直接引用既有 QualityIncident，不重复定义）。它同样不进入 SSE 快照；
	// Ack 只在内存里登记，重启后回到演示初始状态。
	state.incidents = demoIncidents(assets, dataProducts, quality, now)
	// 恢复与容灾演示域依赖步骤 12 的互操作责任矩阵：托管 / 外部存储的备份、Fail-safe
	// 与恢复责任直接复用，避免两处责任归属漂移。它同样不进入 SSE 快照；
	// 演练申请只在内存登记，绝不执行任何恢复或切换动作。
	state.recovery = demoRecovery(state.interop, now)
	// 使用与共享演示域依赖演示目录（资产 / 数据产品 / 弃用信息）、质量规则数
	// 与步骤 05 血缘图（上下游依赖直接由血缘边派生，避免两处消费者漂移）。
	// 它同样不进入 SSE 快照；弃用申请只在内存登记，重启后回到演示初始状态。
	state.usage = demoUsage(assets, profiles, quality, state.lineage, now)
	// 语义层演示域依赖演示目录（资产 ID / 名称 / 字段）：实体主键与指标依赖字段必须
	// 能在目录 Schema 中找到，避免语义层引用不存在的物理字段。它同样不进入 SSE 快照；
	// 认证状态与验证样本状态严格分离，未采集的验证样本不会出现在「已验证」清单里。
	state.semantics = demoSemantics(assets, now)
	// AI 资产治理演示域依赖语义指标 ID（Agent 引用的指标必须真实存在）与
	// 步骤 05 血缘图（端到端链路直接取自演示血缘边，避免与血缘页矛盾）。
	// 它同样不进入 SSE 快照；Token 与成本都是估算，traceState 恒为 field-match。
	state.aiAssets = demoAIAssets(assets, state.semantics, state.lineage, now)
	state.generator.Generate(&state.snapshot, now, state.manualStatuses)
	return state
}

func cloneObservability(in Observability) Observability {
	out := in
	out.Stages = append([]PerformanceStage(nil), in.Stages...)
	out.SLOs = append([]ServiceLevelObjective(nil), in.SLOs...)
	return out
}

// initialMetricEvidence 标记初始快照里的静态占位值：
// 它们不是任何真实采集结果，首个 2 秒采样后会被 monitor-generator 覆盖。
func initialMetricEvidence(unit string) EvidenceMeta {
	return DemoEvidence(
		"control/state.go 初始快照",
		"静态初始值 · 首个 2 秒采样后由 monitor-generator 覆盖",
		WithUnit(unit),
		WithRetention("仅在首次采样前有效"),
	)
}

// demoCatalogEvidence 标记内置演示目录：没有连接真实 Iceberg Catalog，
// 因此来源必须是 demo，并写明真实产生者（控制面内置演示目录）。
func demoCatalogEvidence() EvidenceMeta {
	return DemoEvidence(
		"内置演示目录",
		"控制面启动时加载的静态演示目录 · 未连接真实 Iceberg Catalog",
		WithRetention("仅在演示环境有效"),
	)
}

// demoAssets 返回 5 张演示表。每张表拥有自己的 Schema 版本、字段集、当前快照、
// 提交时间、压缩与维护状态，前端不再共享固定值。
// 字段只在资产模型中维护；前端缺少字段时显示“未采集”，不得回退到默认 Schema。
func demoAssets(now time.Time) []Asset {
	evidence := demoCatalogEvidence()
	committed := func(offset time.Duration) *time.Time {
		at := now.Add(-offset).UTC()
		return &at
	}
	return []Asset{
		{
			ID: "orders", Name: "fact_orders", Namespace: "lakeview.ods", Format: "ICEBERG v2",
			Rows: "18.42 亿", Size: "428.6 TB", Snapshots: 1284, Freshness: "4 秒前", Owner: "交易数据域",
			SchemaVersion: "v18",
			SchemaFields: []AssetField{
				{Name: "order_id", Type: "LONG", Nullable: false, Comment: "订单主键"},
				{Name: "event_time", Type: "TIMESTAMPTZ", Nullable: false, Comment: "事件时间"},
				{Name: "customer_id", Type: "LONG", Nullable: true, Comment: "下单客户"},
				{Name: "warehouse_id", Type: "LONG", Nullable: true, Comment: "履约仓"},
				{Name: "payload", Type: "STRUCT<…>", Nullable: true, Comment: "订单明细结构"},
			},
			CurrentSnapshotID:   "841902761",
			SnapshotCommittedAt: committed(4 * time.Second),
			Compression:         "ZSTD",
			FileFormat:          "PARQUET",
			MaintenanceStatus:   "OPTIMIZED",
			SnapshotActivity:    []float64{42, 58, 35, 71, 49, 83, 64, 92},
			Evidence:            evidence,
		},
		{
			ID: "events", Name: "user_events", Namespace: "lakeview.dwd", Format: "ICEBERG v2",
			Rows: "96.18 亿", Size: "816.2 TB", Snapshots: 3286, Freshness: "2 秒前", Owner: "用户增长域",
			SchemaVersion: "v23",
			SchemaFields: []AssetField{
				{Name: "event_id", Type: "STRING", Nullable: false, Comment: "事件主键"},
				{Name: "event_time", Type: "TIMESTAMPTZ", Nullable: false, Comment: "事件时间"},
				{Name: "user_id", Type: "LONG", Nullable: false, Comment: "匿名用户标识"},
				{Name: "page_url", Type: "STRING", Nullable: true, Comment: "页面地址"},
				{Name: "device", Type: "STRUCT<…>", Nullable: true, Comment: "设备信息"},
				{Name: "properties", Type: "MAP<STRING, STRING>", Nullable: true, Comment: "自定义属性"},
			},
			CurrentSnapshotID:   "903118472",
			SnapshotCommittedAt: committed(2 * time.Second),
			Compression:         "GZIP",
			FileFormat:          "ORC",
			MaintenanceStatus:   "COMPACTION_PENDING",
			SnapshotActivity:    []float64{24, 31, 27, 45, 39, 52, 48, 61},
			Evidence:            evidence,
		},
		{
			ID: "inventory", Name: "inventory_snapshot", Namespace: "lakeview.dwd", Format: "ICEBERG v2",
			Rows: "2.86 亿", Size: "48.3 TB", Snapshots: 846, Freshness: "12 秒前", Owner: "供应链域",
			SchemaVersion: "v7",
			SchemaFields: []AssetField{
				{Name: "sku_id", Type: "STRING", Nullable: false, Comment: "商品编码"},
				{Name: "warehouse_id", Type: "LONG", Nullable: false, Comment: "仓库编号"},
				{Name: "on_hand", Type: "LONG", Nullable: false, Comment: "在库数量"},
				{Name: "reserved", Type: "LONG", Nullable: true, Comment: "锁定数量"},
				{Name: "updated_at", Type: "TIMESTAMPTZ", Nullable: true, Comment: "库存更新时间"},
			},
			CurrentSnapshotID:   "772640115",
			SnapshotCommittedAt: committed(12 * time.Second),
			Compression:         "SNAPPY",
			FileFormat:          "PARQUET",
			MaintenanceStatus:   "OPTIMIZE_QUEUED",
			SnapshotActivity:    []float64{18, 22, 26, 21, 34, 29, 37, 41},
			Evidence:            evidence,
		},
		{
			ID: "payment", Name: "payment_wide", Namespace: "lakeview.dws", Format: "ICEBERG v2",
			Rows: "12.68 亿", Size: "286.4 TB", Snapshots: 1642, Freshness: "7 秒前", Owner: "财务数据域",
			SchemaVersion: "v31",
			SchemaFields: []AssetField{
				{Name: "payment_id", Type: "STRING", Nullable: false, Comment: "支付单号"},
				{Name: "order_id", Type: "LONG", Nullable: false, Comment: "关联订单"},
				{Name: "settled_at", Type: "TIMESTAMPTZ", Nullable: false, Comment: "清算时间"},
				{Name: "amount", Type: "DECIMAL(18,2)", Nullable: false, Comment: "清算金额"},
				{Name: "currency", Type: "STRING", Nullable: false, Comment: "币种"},
				{Name: "channel", Type: "STRING", Nullable: true, Comment: "支付渠道"},
			},
			CurrentSnapshotID:   "918736500",
			SnapshotCommittedAt: committed(7 * time.Second),
			Compression:         "LZ4",
			FileFormat:          "PARQUET",
			MaintenanceStatus:   "STATS_STALE",
			SnapshotActivity:    []float64{56, 49, 63, 58, 72, 66, 81, 74},
			Evidence:            evidence,
		},
		{
			ID: "customer", Name: "customer_360", Namespace: "lakeview.ads", Format: "ICEBERG v2",
			Rows: "8,426 万", Size: "18.9 TB", Snapshots: 0, Freshness: "36 秒前", Owner: "客户数据域",
			SchemaVersion: "v12",
			SchemaFields: []AssetField{
				{Name: "customer_id", Type: "LONG", Nullable: false, Comment: "客户主键"},
				{Name: "membership_tier", Type: "STRING", Nullable: true, Comment: "会员等级"},
				{Name: "lifetime_value", Type: "DECIMAL(18,2)", Nullable: true, Comment: "生命周期价值"},
				{Name: "last_seen_at", Type: "TIMESTAMPTZ", Nullable: true, Comment: "最近活跃时间"},
				{Name: "tags", Type: "LIST<STRING>", Nullable: true, Comment: "客户标签"},
			},
			// customer_360 是逻辑视图，没有物理快照、文件格式或压缩格式。
			// 步骤 11 起这些字段必须保持“未采集”，否则概览页会声称一个不存在的当前快照；
			// 完整未采集原因由快照与维护页签的分块说明提供。
			CurrentSnapshotID:   "",
			SnapshotCommittedAt: nil,
			Compression:         "",
			FileFormat:          "",
			MaintenanceStatus:   "MANUAL_REVIEW",
			SnapshotActivity:    []float64{},
			Evidence:            evidence,
		},
	}
}

// cloneAssets 深拷贝目录条目：Schema 字段、快照活跃度和提交时间指针都不能与内部快照共享。
func cloneAssets(in []Asset) []Asset {
	out := make([]Asset, len(in))
	for index, asset := range in {
		out[index] = asset
		out[index].SchemaFields = append([]AssetField(nil), asset.SchemaFields...)
		out[index].SnapshotActivity = append([]float64(nil), asset.SnapshotActivity...)
		if asset.SnapshotCommittedAt != nil {
			committed := *asset.SnapshotCommittedAt
			out[index].SnapshotCommittedAt = &committed
		}
		// 质量摘要里的分数是指针，必须连同摘要一起深拷贝，避免快照读取方修改内部状态。
		if asset.Quality.Score != nil {
			score := *asset.Quality.Score
			out[index].Quality.Score = &score
		}
	}
	return out
}

func (s *State) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneSnapshot(s.snapshot)
}

func cloneSnapshot(in Snapshot) Snapshot {
	out := in
	out.Generator.Faults = append([]GeneratorFault{}, in.Generator.Faults...)
	out.Metrics = append([]Metric(nil), in.Metrics...)
	out.ThroughputSeries = append([]float64(nil), in.ThroughputSeries...)
	out.ThroughputBaseline = append([]float64(nil), in.ThroughputBaseline...)
	out.LatencySeries = append([]float64(nil), in.LatencySeries...)
	out.StorageSeries = append([]float64(nil), in.StorageSeries...)
	out.JobsSeries = append([]float64(nil), in.JobsSeries...)
	out.Services = append([]Service(nil), in.Services...)
	out.Pipelines = append([]Pipeline(nil), in.Pipelines...)
	out.Assets = cloneAssets(in.Assets)
	out.Events = append([]Event(nil), in.Events...)
	out.Observability = cloneObservability(in.Observability)
	out.Capacity = cloneCapacity(in.Capacity)
	out.Federation = cloneFederation(in.Federation)
	return out
}

func (s *State) Advance() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.generator.Generate(&s.snapshot, time.Now(), s.manualStatuses)
	return cloneSnapshot(s.snapshot)
}

func (s *State) CreatePipeline(draft PipelineDraft) (Snapshot, error) {
	draft.Name = strings.TrimSpace(draft.Name)
	if draft.Name == "" || len([]rune(draft.Name)) > 80 {
		return Snapshot{}, errors.New("链路名称不能为空且不能超过 80 个字符")
	}
	if !oneOf(draft.Source, "PostgreSQL", "Kafka", "MySQL", "Oracle") || !oneOf(draft.Target, "Iceberg", "StarRocks") {
		return Snapshot{}, errors.New("不支持的数据源或目标引擎")
	}
	if draft.Parallelism < 1 || draft.Parallelism > 16 || !oneOf(draft.Checkpoint, "5s", "10s", "30s", "60s") {
		return Snapshot{}, errors.New("并行度或 Checkpoint 配置无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sequence++
	now := time.Now()
	id := fmt.Sprintf("pl-custom-%d", now.UnixMilli())
	pipeline := Pipeline{ID: id, Name: draft.Name, Source: draft.Source, Target: draft.Target + " / streaming_sink", Status: "running", Throughput: 1280, Latency: 240, Parallelism: draft.Parallelism, Checkpoint: "刚刚", UpdatedAt: now}
	s.snapshot.Pipelines = append([]Pipeline{pipeline}, s.snapshot.Pipelines...)
	s.snapshot.Events = append([]Event{{ID: "event-" + id, Time: now.Format("15:04:05"), Type: "system", Title: "新同步链路已进入运行态", Detail: fmt.Sprintf("%s · %s → %s · parallelism=%d", draft.Name, draft.Source, draft.Target, draft.Parallelism)}}, s.snapshot.Events...)
	s.snapshot.Timestamp = now
	s.generator.Generate(&s.snapshot, now, s.manualStatuses)
	return cloneSnapshot(s.snapshot), nil
}

func (s *State) SetPipelineStatus(id, action string) (Snapshot, error) {
	if !oneOf(action, "pause", "resume") {
		return Snapshot{}, errors.New("仅支持 pause 或 resume 操作")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.snapshot.Pipelines {
		if s.snapshot.Pipelines[i].ID != id {
			continue
		}
		now := time.Now()
		if action == "pause" {
			s.snapshot.Pipelines[i].Status = "paused"
			s.snapshot.Pipelines[i].Throughput = 0
			s.snapshot.Pipelines[i].Checkpoint = "刚刚"
		} else {
			s.snapshot.Pipelines[i].Status = "running"
			s.snapshot.Pipelines[i].Throughput = 1280
			s.snapshot.Pipelines[i].Latency = 240
		}
		s.snapshot.Pipelines[i].UpdatedAt = now
		s.manualStatuses[id] = map[string]string{"pause": "paused", "resume": "running"}[action]
		s.snapshot.Events = append([]Event{{ID: fmt.Sprintf("event-%d", now.UnixNano()), Time: now.Format("15:04:05"), Type: "system", Title: map[string]string{"pause": "链路已安全暂停", "resume": "链路已恢复运行"}[action], Detail: s.snapshot.Pipelines[i].Name + " · 控制面操作已确认"}}, s.snapshot.Events...)
		s.snapshot.Timestamp = now
		s.generator.Generate(&s.snapshot, now, s.manualStatuses)
		return cloneSnapshot(s.snapshot), nil
	}
	return Snapshot{}, errors.New("未找到指定链路")
}

func (s *State) SaveFederationPlan(draft FederationPlanDraft) (Snapshot, error) {
	now := time.Now()
	plan, err := BuildFederationPlan(draft, now)
	if err != nil {
		return Snapshot{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snapshot.Federation.Plans = append([]FederationPlan{plan}, s.snapshot.Federation.Plans...)
	s.snapshot.Events = append([]Event{{
		ID: "event-" + plan.ID, Time: now.Format("15:04:05"), Type: "system", Level: "INFO", Source: "federation-planner",
		Title: "接入方案已保存，等待人工执行", Detail: plan.Name + " · 本地规则规划器 · 未访问外部系统",
	}}, s.snapshot.Events...)
	s.snapshot.Timestamp = now
	s.generator.Generate(&s.snapshot, now, s.manualStatuses)
	return cloneSnapshot(s.snapshot), nil
}

func (s *State) DeleteFederationPlan(id string) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for index, plan := range s.snapshot.Federation.Plans {
		if plan.ID != id {
			continue
		}
		s.snapshot.Federation.Plans = append(s.snapshot.Federation.Plans[:index], s.snapshot.Federation.Plans[index+1:]...)
		now := time.Now()
		s.snapshot.Events = append([]Event{{
			ID: fmt.Sprintf("event-delete-%d", now.UnixNano()), Time: now.Format("15:04:05"), Type: "system", Level: "INFO", Source: "federation-planner",
			Title: "本地接入方案已删除", Detail: plan.Name + " · 未对外部系统执行任何操作",
		}}, s.snapshot.Events...)
		s.snapshot.Timestamp = now
		s.generator.Generate(&s.snapshot, now, s.manualStatuses)
		return cloneSnapshot(s.snapshot), nil
	}
	return Snapshot{}, errors.New("未找到指定接入方案")
}

func (s *State) GeneratorConfig() GeneratorConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.generator.Config()
}

func (s *State) SetGeneratorConfig(config GeneratorConfig) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.generator.SetConfig(config); err != nil {
		return Snapshot{}, err
	}
	if !config.Enabled {
		s.restoreObservedServices()
	}
	s.generator.Generate(&s.snapshot, time.Now(), s.manualStatuses)
	return cloneSnapshot(s.snapshot), nil
}

func (s *State) SetGeneratorScenario(name string) (Snapshot, error) {
	config, err := ScenarioConfig(name)
	if err != nil {
		return Snapshot{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.generator.SetConfig(config); err != nil {
		return Snapshot{}, err
	}
	s.generator.Generate(&s.snapshot, time.Now(), s.manualStatuses)
	return cloneSnapshot(s.snapshot), nil
}

func (s *State) SetGeneratorFault(fault GeneratorFault, active bool) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.generator.SetFault(fault, active); err != nil {
		return Snapshot{}, err
	}
	s.generator.Generate(&s.snapshot, time.Now(), s.manualStatuses)
	return cloneSnapshot(s.snapshot), nil
}

func (s *State) ClearGeneratorFaults() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.generator.ClearFaults()
	s.generator.Generate(&s.snapshot, time.Now(), s.manualStatuses)
	return cloneSnapshot(s.snapshot)
}

func (s *State) restoreObservedServices() {
	if s.observedServices == nil {
		return
	}
	for index := range s.snapshot.Services {
		if observed, ok := s.observedServices[s.snapshot.Services[index].ID]; ok {
			s.snapshot.Services[index] = observed
		}
	}
	s.snapshot.Mode = s.observedMode
	s.snapshot.Runtime = s.observedRuntime
}

func oneOf(value string, allowed ...string) bool {
	for _, item := range allowed {
		if value == item {
			return true
		}
	}
	return false
}
