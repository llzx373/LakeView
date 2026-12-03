package control

import "time"

type Metric struct {
	ID       string       `json:"id"`
	Label    string       `json:"label"`
	Value    string       `json:"value"`
	Unit     string       `json:"unit"`
	Delta    string       `json:"delta"`
	Trend    string       `json:"trend"`
	Hint     string       `json:"hint"`
	Evidence EvidenceMeta `json:"evidence"`
}

type Service struct {
	ID           string  `json:"id"`
	Kind         string  `json:"kind,omitempty"`
	Name         string  `json:"name"`
	Role         string  `json:"role"`
	Status       string  `json:"status"`
	Version      string  `json:"version"`
	Nodes        int     `json:"nodes"`
	HealthyNodes int     `json:"healthyNodes"`
	CPU          float64 `json:"cpu"`
	Memory       float64 `json:"memory"`
	Latency      float64 `json:"latency"`
	Description  string  `json:"description"`
	Endpoint     string  `json:"endpoint"`
	URL          string  `json:"url,omitempty"`
}

type Pipeline struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Source      string    `json:"source"`
	Target      string    `json:"target"`
	Status      string    `json:"status"`
	Throughput  float64   `json:"throughput"`
	Latency     float64   `json:"latency"`
	Parallelism int       `json:"parallelism"`
	Checkpoint  string    `json:"checkpoint"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// AssetField 是目录中一张表的字段定义。
// 步骤 04（Schema 治理）会在此基础上扩展嵌套字段、约束、分区与数据契约，
// 本步骤只保证字段来自资产模型本身，而不是前端固定数组。
type AssetField struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Nullable bool   `json:"nullable"`
	Comment  string `json:"comment,omitempty"`
}

type Asset struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Format    string `json:"format"`
	Rows      string `json:"rows"`
	Size      string `json:"size"`
	Snapshots int    `json:"snapshots"`
	Freshness string `json:"freshness"`
	Owner     string `json:"owner"`
	// Quality 是步骤 06 质量域计算的派生摘要，不再是固定的 99.8 演示分数：
	//   - 没有质量规则 → scoreState=not-collected，score=null；
	//   - 有规则但全部未执行 → scoreState=not-run，score=null；
	//   - 其余情况 → scoreState=calculated，score 由规则结果加权推导，isEstimate=true。
	// 规则清单、结果、失败样本与事故只通过 GET /api/v1/assets/{id}/quality 返回，
	// 不进入本 SSE 快照。
	Quality QualityAssetSummary `json:"quality"`

	// 目录元数据：每张表各自独立，前端不得再用固定 Schema、固定快照号或固定格式标签。
	// 缺失（空字符串 / 空切片）表示“未采集”，而不是零值或默认值。
	SchemaVersion       string       `json:"schemaVersion"`
	SchemaFields        []AssetField `json:"schemaFields"`
	CurrentSnapshotID   string       `json:"currentSnapshotId"`
	SnapshotCommittedAt *time.Time   `json:"snapshotCommittedAt,omitempty"`
	Compression         string       `json:"compression"`
	FileFormat          string       `json:"fileFormat"`
	MaintenanceStatus   string       `json:"maintenanceStatus"`
	// SnapshotActivity 是按提交窗口聚合的快照活跃度序列，用于驱动快照时间条；
	// 步骤 11（快照维护）会用真实 Snapshot 列表与文件指标替换它。
	SnapshotActivity []float64 `json:"snapshotActivity"`
	// Evidence 标记整块目录元数据的真实来源。内置演示目录必须是 demo，
	// 不得伪装成 runtime 采集结果。
	Evidence EvidenceMeta `json:"evidence"`
}

type Event struct {
	ID     string `json:"id"`
	Time   string `json:"time"`
	Type   string `json:"type"`
	Level  string `json:"level"`
	Source string `json:"source"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

type PerformanceStage struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Latency float64 `json:"latency"`
	Share   float64 `json:"share"`
}

type ServiceLevelObjective struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Value  float64 `json:"value"`
	Target float64 `json:"target"`
	Window string  `json:"window"`
}

type Observability struct {
	Stages      []PerformanceStage      `json:"stages"`
	SLOs        []ServiceLevelObjective `json:"slos"`
	ErrorBudget float64                 `json:"errorBudget"`
}

type Snapshot struct {
	SampleID           uint64              `json:"sampleId"`
	Timestamp          time.Time           `json:"timestamp"`
	Mode               string              `json:"mode"`
	Runtime            string              `json:"runtime"`
	Generator          GeneratorConfig     `json:"generator"`
	Metrics            []Metric            `json:"metrics"`
	ThroughputSeries   []float64           `json:"throughputSeries"`
	ThroughputBaseline []float64           `json:"throughputBaseline"`
	LatencySeries      []float64           `json:"latencySeries"`
	StorageSeries      []float64           `json:"storageSeries"`
	JobsSeries         []float64           `json:"jobsSeries"`
	Services           []Service           `json:"services"`
	Pipelines          []Pipeline          `json:"pipelines"`
	Assets             []Asset             `json:"assets"`
	Events             []Event             `json:"events"`
	Observability      Observability       `json:"observability"`
	Capacity           Capacity            `json:"capacity"`
	Federation         FederationWorkspace `json:"federation"`
}

type PipelineDraft struct {
	Name        string `json:"name"`
	Source      string `json:"source"`
	Target      string `json:"target"`
	Parallelism int    `json:"parallelism"`
	Checkpoint  string `json:"checkpoint"`
}

type PipelineAction struct {
	Action string `json:"action"`
}
