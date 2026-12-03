package control

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// 本文件实现路线图 5.2.2「通用 SQL 查询历史与查询工作负载」与第 7 节运维观测中的
// 「SQL 查询工作负载、Query Profile」控制面领域模型。约定：
//   - 查询历史、Query Profile、IO / 资源、阶段、算子树、成本估算与排行榜都通过独立 GET
//     返回 Collection/Record，不进入 2 秒一次的 SSE 快照（路线图 3.4）；
//   - 通用 SQL 查询历史与步骤 02 的联邦 X-Ray 是两种证据：
//     X-Ray 是单次 FDW 查询的阶段透视，本文件是跨 Warehouse / 用户 / 应用的查询工作负载历史，
//     联邦查询在这里只作为一种「来源应用」被统计，不复用 X-Ray 的语义；
//   - 演示数据统一 origin=demo、source=内置查询演示数据、observedAt 为空、isEstimate=true；
//   - 成本只给按查询粒度的显式估算，并写明口径与最长 72 小时延迟（路线图 5.2.3 / 12.2），
//     成本域、预算与单位经济性属于步骤 14，本文件不呈现账单；
//   - 同指纹性能变化只在与前序等长窗口都具备足够样本时给出变化率，
//     否则显式标注样本不足，不伪造长期结论。

// ---------------------------------------------------------------------------
// 枚举
// ---------------------------------------------------------------------------

// QueryStatus 是一次 SQL 查询的执行状态。
// 前端 web/src/queryWorkload.ts 中的文案与语气按这里的枚举逐项映射。
type QueryStatus string

const (
	QueryStatusQueued    QueryStatus = "queued"
	QueryStatusCompiling QueryStatus = "compiling"
	QueryStatusRunning   QueryStatus = "running"
	QueryStatusSucceeded QueryStatus = "succeeded"
	QueryStatusFailed    QueryStatus = "failed"
	QueryStatusCancelled QueryStatus = "cancelled"
	QueryStatusTimedOut  QueryStatus = "timed-out"
)

// QueryStatuses 按“从排队到结束”的顺序列出全部状态。
func QueryStatuses() []QueryStatus {
	return []QueryStatus{
		QueryStatusQueued,
		QueryStatusCompiling,
		QueryStatusRunning,
		QueryStatusSucceeded,
		QueryStatusFailed,
		QueryStatusCancelled,
		QueryStatusTimedOut,
	}
}

// Valid 判断状态是否属于受支持的枚举值。
func (s QueryStatus) Valid() bool {
	for _, status := range QueryStatuses() {
		if status == s {
			return true
		}
	}
	return false
}

// Terminal 表示查询已经结束，不会再有新的耗时与 IO 采集。
func (s QueryStatus) Terminal() bool {
	switch s {
	case QueryStatusSucceeded, QueryStatusFailed, QueryStatusCancelled, QueryStatusTimedOut:
		return true
	default:
		return false
	}
}

// QueryStatusLabel 返回状态的中文标签，供过滤器选项与说明文案复用。
func QueryStatusLabel(s QueryStatus) string {
	switch s {
	case QueryStatusQueued:
		return "排队中"
	case QueryStatusCompiling:
		return "编译中"
	case QueryStatusRunning:
		return "执行中"
	case QueryStatusSucceeded:
		return "成功"
	case QueryStatusFailed:
		return "失败"
	case QueryStatusCancelled:
		return "已取消"
	case QueryStatusTimedOut:
		return "超时"
	default:
		return "未知状态"
	}
}

// QuerySourceApp 是发起查询的来源应用类别。
type QuerySourceApp string

const (
	QuerySourceAppBI         QuerySourceApp = "bi"
	QuerySourceAppSQLEditor  QuerySourceApp = "sql-editor"
	QuerySourceAppAPI        QuerySourceApp = "api"
	QuerySourceAppFederation QuerySourceApp = "federation"
)

// QuerySourceApps 按前端展示顺序列出全部来源应用类别。
func QuerySourceApps() []QuerySourceApp {
	return []QuerySourceApp{QuerySourceAppBI, QuerySourceAppSQLEditor, QuerySourceAppAPI, QuerySourceAppFederation}
}

// Valid 判断来源应用类别是否受支持。
func (a QuerySourceApp) Valid() bool {
	for _, app := range QuerySourceApps() {
		if app == a {
			return true
		}
	}
	return false
}

// QuerySort 是查询列表的排序方式；必须与前端 queryWorkload.ts 的枚举严格一致。
type QuerySort string

const (
	QuerySortRecent       QuerySort = "recent"
	QuerySortDurationDesc QuerySort = "duration-desc"
	QuerySortScannedDesc  QuerySort = "scanned-desc"
)

// QuerySorts 列出全部合法排序方式。
func QuerySorts() []QuerySort {
	return []QuerySort{QuerySortRecent, QuerySortDurationDesc, QuerySortScannedDesc}
}

// Valid 判断排序方式是否合法。
func (s QuerySort) Valid() bool {
	for _, sortKey := range QuerySorts() {
		if sortKey == s {
			return true
		}
	}
	return false
}

// QueryLeaderboardWindow 是排行榜统计窗口。
type QueryLeaderboardWindow string

const (
	QueryLeaderboard1h  QueryLeaderboardWindow = "1h"
	QueryLeaderboard24h QueryLeaderboardWindow = "24h"
	QueryLeaderboard7d  QueryLeaderboardWindow = "7d"
)

// QueryLeaderboardWindows 按窗口从短到长列出全部合法值。
func QueryLeaderboardWindows() []QueryLeaderboardWindow {
	return []QueryLeaderboardWindow{QueryLeaderboard1h, QueryLeaderboard24h, QueryLeaderboard7d}
}

// Valid 判断窗口是否合法。
func (w QueryLeaderboardWindow) Valid() bool {
	for _, window := range QueryLeaderboardWindows() {
		if window == w {
			return true
		}
	}
	return false
}

// Duration 返回窗口长度。
func (w QueryLeaderboardWindow) Duration() time.Duration {
	switch w {
	case QueryLeaderboard1h:
		return time.Hour
	case QueryLeaderboard7d:
		return 7 * 24 * time.Hour
	default:
		return 24 * time.Hour
	}
}

// Label 返回窗口的中文标签，排行榜必须显示统计窗口。
func (w QueryLeaderboardWindow) Label() string {
	switch w {
	case QueryLeaderboard1h:
		return "最近 1 小时"
	case QueryLeaderboard7d:
		return "最近 7 天"
	default:
		return "最近 24 小时"
	}
}

// QueryCostBasis 是成本估算的口径。
type QueryCostBasis string

const (
	QueryCostBasisScannedBytes QueryCostBasis = "scanned-bytes"
	QueryCostBasisRuntime      QueryCostBasis = "runtime"
)

// QueryCostBasisLabel 返回口径的中文表达式，必须与 UnitPrice / Quantity 一起展示。
func QueryCostBasisLabel(basis QueryCostBasis) string {
	switch basis {
	case QueryCostBasisScannedBytes:
		return "按扫描字节 × 单价"
	case QueryCostBasisRuntime:
		return "按运行时长 × Warehouse 单价"
	default:
		return "估算口径未声明"
	}
}

// QueryStageType 是查询阶段的类型。
type QueryStageType string

const (
	QueryStageScan      QueryStageType = "scan"
	QueryStageFilter    QueryStageType = "filter"
	QueryStageShuffle   QueryStageType = "shuffle"
	QueryStageJoin      QueryStageType = "join"
	QueryStageAggregate QueryStageType = "aggregate"
	QueryStageWindow    QueryStageType = "window"
	QueryStageSort      QueryStageType = "sort"
	QueryStageLimit     QueryStageType = "limit"
	QueryStageExchange  QueryStageType = "exchange"
	QueryStageWrite     QueryStageType = "write"
)

// QueryErrorCategories 列出查询错误的可归类类型。
func QueryErrorCategories() []string {
	return []string{"compile", "execution", "resource", "timeout", "cancelled", "remote", "schema", "permission"}
}

// ---------------------------------------------------------------------------
// 领域模型：查询、IO、资源、阶段、算子、成本、指纹、排行榜、过滤器
// ---------------------------------------------------------------------------

// QueryRun 是一条 SQL 查询的执行记录。
// 通用查询历史以 QueryID 为主键；LineageLinks 由步骤 05 的血缘 producerId 反查得到，
// 用于跨页证据链（资产 / 血缘 / 查询工作负载）。
type QueryRun struct {
	QueryID       string         `json:"queryId"`
	SQLText       string         `json:"sqlText"`
	Fingerprint   string         `json:"fingerprint"`
	Status        QueryStatus    `json:"status"`
	SubmittedBy   string         `json:"submittedBy"`
	Role          string         `json:"role"`
	SourceApp     QuerySourceApp `json:"sourceApp"`
	SourceAppName string         `json:"sourceAppName"`
	Database      string         `json:"database"`
	Schema        string         `json:"schema"`
	Warehouse     string         `json:"warehouse"`
	ComputeUnit   string         `json:"computeUnit"`
	QueuedAt      *time.Time     `json:"queuedAt,omitempty"`
	StartedAt     *time.Time     `json:"startedAt,omitempty"`
	FinishedAt    *time.Time     `json:"finishedAt,omitempty"`
	QueueMs       int64          `json:"queueMs"`
	CompileMs     int64          `json:"compileMs"`
	ExecutionMs   int64          `json:"executionMs"`
	DurationMs    int64          `json:"durationMs"`
	ReturnedRows  int64          `json:"returnedRows"`
	RetryCount    int            `json:"retryCount"`
	ErrorCode     string         `json:"errorCode,omitempty"`
	ErrorMessage  string         `json:"errorMessage,omitempty"`
	CancelReason  string         `json:"cancelReason,omitempty"`
	TimeoutReason string         `json:"timeoutReason,omitempty"`
	ScannedBytes  int64          `json:"scannedBytes"`
	ScannedTables []string       `json:"scannedTables"`
	Evidence      EvidenceMeta   `json:"evidence"`
	// detail 是不进入列表 JSON 的明细（IO、资源、阶段、算子树、错误与重试）。
	// 用非导出字段承载，既保证列表载荷不会被明细放大，也避免维护两份演示数据。
	detail *queryExtra
}

// QueryRunSummary 是查询列表行：只保留列表需要的字段，不携带 IO / 阶段 / 算子树明细。
type QueryRunSummary struct {
	QueryID       string         `json:"queryId"`
	Fingerprint   string         `json:"fingerprint"`
	Status        QueryStatus    `json:"status"`
	SubmittedBy   string         `json:"submittedBy"`
	Role          string         `json:"role"`
	SourceApp     QuerySourceApp `json:"sourceApp"`
	SourceAppName string         `json:"sourceAppName"`
	Database      string         `json:"database"`
	Warehouse     string         `json:"warehouse"`
	QueuedAt      *time.Time     `json:"queuedAt,omitempty"`
	StartedAt     *time.Time     `json:"startedAt,omitempty"`
	DurationMs    int64          `json:"durationMs"`
	ScannedBytes  int64          `json:"scannedBytes"`
	ReturnedRows  int64          `json:"returnedRows"`
	RetryCount    int            `json:"retryCount"`
	ScannedTables []string       `json:"scannedTables"`
	FailureNote   string         `json:"failureNote"`
}

// QueryScannedTable 是扫描表清单的一行。
// AssetID 为空表示该表不在当前演示目录内（例如外部宽表或联邦远端表），不能当成“没有扫描”。
type QueryScannedTable struct {
	TableName         string `json:"tableName"`
	AssetID           string `json:"assetId,omitempty"`
	ScannedPartitions int    `json:"scannedPartitions"`
	TotalPartitions   int    `json:"totalPartitions"`
	ScannedFiles      int    `json:"scannedFiles"`
	TotalFiles        int    `json:"totalFiles"`
	ScannedBytes      int64  `json:"scannedBytes"`
}

// QueryIO 是查询的扫描与命中口径。
// 裁剪率与命中率都是 [0,1] 的比值；分母为 0 时返回 0，并由 Note 说明该比率不可解读。
type QueryIO struct {
	ScannedTables           []QueryScannedTable `json:"scannedTables"`
	ScannedPartitions       int                 `json:"scannedPartitions"`
	TotalPartitions         int                 `json:"totalPartitions"`
	ScannedFiles            int                 `json:"scannedFiles"`
	TotalFiles              int                 `json:"totalFiles"`
	ScannedBytes            int64               `json:"scannedBytes"`
	ReturnedBytes           int64               `json:"returnedBytes"`
	PartitionPruningRate    float64             `json:"partitionPruningRate"`
	FilePruningRate         float64             `json:"filePruningRate"`
	CacheHitRate            float64             `json:"cacheHitRate"`
	MaterializedViewHitRate float64             `json:"materializedViewHitRate"`
	MaterializedViews       []string            `json:"materializedViews"`
	Note                    string              `json:"note"`
	Evidence                EvidenceMeta        `json:"evidence"`
}

// QueryResources 是查询占用的计算资源。
type QueryResources struct {
	ShuffleBytes  int64        `json:"shuffleBytes"`
	SpillBytes    int64        `json:"spillBytes"`
	NetworkBytes  int64        `json:"networkBytes"`
	PeakMemoryMiB int64        `json:"peakMemoryMiB"`
	CPUTimeMs     int64        `json:"cpuTimeMs"`
	Concurrency   int          `json:"concurrency"`
	Note          string       `json:"note"`
	Evidence      EvidenceMeta `json:"evidence"`
}

// QueryStage 是查询计划中的一个阶段。Slowest 表示该阶段是耗时最长的阶段。
type QueryStage struct {
	StageID    string         `json:"stageId"`
	Name       string         `json:"name"`
	Type       QueryStageType `json:"type"`
	DurationMs int64          `json:"durationMs"`
	Rows       int64          `json:"rows"`
	Bytes      int64          `json:"bytes"`
	Slowest    bool           `json:"slowest"`
	Note       string         `json:"note,omitempty"`
}

// QueryOperatorProfile 是算子级 Query Profile 的一个节点。
// DurationMs 记录自耗时（不含子节点），因此“最耗时节点”不会永远等于根节点；
// Children 支持 3–4 层嵌套。
type QueryOperatorProfile struct {
	NodeID      string                 `json:"nodeId"`
	Name        string                 `json:"name"`
	Type        QueryStageType         `json:"type"`
	DurationMs  int64                  `json:"durationMs"`
	Rows        int64                  `json:"rows"`
	OutputBytes int64                  `json:"outputBytes"`
	Slowest     bool                   `json:"slowest"`
	Children    []QueryOperatorProfile `json:"children"`
}

// QueryOperatorTree 是算子树与最耗时节点的定位结果。
type QueryOperatorTree struct {
	Roots                 []QueryOperatorProfile `json:"roots"`
	SlowestNodeID         string                 `json:"slowestNodeId,omitempty"`
	SlowestNodeName       string                 `json:"slowestNodeName,omitempty"`
	SlowestNodeDurationMs int64                  `json:"slowestNodeDurationMs"`
	SlowestNodeDepth      int                    `json:"slowestNodeDepth"`
	TotalSelfDurationMs   int64                  `json:"totalSelfDurationMs"`
	MaxDepth              int                    `json:"maxDepth"`
	NodeCount             int                    `json:"nodeCount"`
	Degraded              bool                   `json:"degraded"`
	Note                  string                 `json:"note"`
	Evidence              EvidenceMeta           `json:"evidence"`
}

// QueryCostEstimate 是按单条查询计算的成本估算。
// 它永远不是账单：Available 只表示“有足够信息给出估算”，BillingStatus 固定为 estimate-not-bill，
// DelayNote 写明成本数据最长 72 小时延迟（路线图 5.2.3、12.2）。成本域本身属于步骤 14。
type QueryCostEstimate struct {
	Available      bool           `json:"available"`
	Currency       string         `json:"currency"`
	EstimatedCost  float64        `json:"estimatedCost"`
	Basis          QueryCostBasis `json:"basis"`
	BasisLabel     string         `json:"basisLabel"`
	UnitPrice      float64        `json:"unitPrice"`
	Unit           string         `json:"unit"`
	Quantity       float64        `json:"quantity"`
	QuantityUnit   string         `json:"quantityUnit"`
	IsEstimate     bool           `json:"isEstimate"`
	BillingStatus  string         `json:"billingStatus"`
	BillingNote    string         `json:"billingNote"`
	DataDelayHours int            `json:"dataDelayHours"`
	DelayNote      string         `json:"delayNote"`
	CostDomainNote string         `json:"costDomainNote"`
	Note           string         `json:"note"`
	Evidence       EvidenceMeta   `json:"evidence"`
}

// QueryFingerprintPoint 是同指纹趋势序列中的一个采样点（一次执行）。
type QueryFingerprintPoint struct {
	QueryID      string      `json:"queryId"`
	Status       QueryStatus `json:"status"`
	StartedAt    *time.Time  `json:"startedAt,omitempty"`
	DurationMs   int64       `json:"durationMs"`
	ScannedBytes int64       `json:"scannedBytes"`
}

// QueryFingerprintComparison 是同指纹性能变化的等长窗口对比。
// 两个窗口样本数必须一致且都不少于 QueryFingerprintMinimumWindowSample 才给出变化率。
type QueryFingerprintComparison struct {
	Available           bool    `json:"available"`
	ChangeRate          float64 `json:"changeRate"`
	CurrentWindowLabel  string  `json:"currentWindowLabel"`
	PreviousWindowLabel string  `json:"previousWindowLabel"`
	CurrentSampleCount  int     `json:"currentSampleCount"`
	PreviousSampleCount int     `json:"previousSampleCount"`
	CurrentAverageMs    float64 `json:"currentAverageMs"`
	PreviousAverageMs   float64 `json:"previousAverageMs"`
	Note                string  `json:"note"`
}

// QueryFingerprintStats 是同指纹 SQL 的历史执行统计。
type QueryFingerprintStats struct {
	Fingerprint       string                     `json:"fingerprint"`
	NormalizedSQL     string                     `json:"normalizedSql"`
	ExecutionCount    int                        `json:"executionCount"`
	CompletedCount    int                        `json:"completedCount"`
	AverageDurationMs float64                    `json:"averageDurationMs"`
	MaxDurationMs     int64                      `json:"maxDurationMs"`
	LatestDurationMs  int64                      `json:"latestDurationMs"`
	LatestQueryID     string                     `json:"latestQueryId,omitempty"`
	LatestStartedAt   *time.Time                 `json:"latestStartedAt,omitempty"`
	TrendWindow       string                     `json:"trendWindow"`
	SampleIntervalSec int64                      `json:"sampleIntervalSeconds"`
	Trend             []QueryFingerprintPoint    `json:"trend"`
	Comparison        QueryFingerprintComparison `json:"comparison"`
	Degraded          bool                       `json:"degraded"`
	DegradeNote       string                     `json:"degradeNote"`
	Note              string                     `json:"note"`
	Evidence          EvidenceMeta               `json:"evidence"`
}

// QueryLeaderboardEntry 是排行榜中的一条查询。
// Rank 为 0 表示样本不足、不提供确定性排名；此时条目仅按时间倒序陈列。
type QueryLeaderboardEntry struct {
	Rank         int            `json:"rank"`
	QueryID      string         `json:"queryId"`
	Status       QueryStatus    `json:"status"`
	SubmittedBy  string         `json:"submittedBy"`
	Role         string         `json:"role"`
	Warehouse    string         `json:"warehouse"`
	Database     string         `json:"database"`
	SourceApp    QuerySourceApp `json:"sourceApp"`
	StartedAt    *time.Time     `json:"startedAt,omitempty"`
	DurationMs   int64          `json:"durationMs"`
	ScannedBytes int64          `json:"scannedBytes"`
	ReturnedRows int64          `json:"returnedRows"`
	FailureNote  string         `json:"failureNote,omitempty"`
}

// QueryLeaderboardList 是一个榜单：窗口、样本数、排序依据缺一不可。
type QueryLeaderboardList struct {
	Kind               string                  `json:"kind"`
	Title              string                  `json:"title"`
	Window             QueryLeaderboardWindow  `json:"window"`
	WindowLabel        string                  `json:"windowLabel"`
	SampleSize         int                     `json:"sampleSize"`
	MinimumSample      int                     `json:"minimumSample"`
	SortBasis          string                  `json:"sortBasis"`
	InsufficientSample bool                    `json:"insufficientSample"`
	Reason             string                  `json:"reason,omitempty"`
	Items              []QueryLeaderboardEntry `json:"items"`
	Note               string                  `json:"note"`
	Evidence           EvidenceMeta            `json:"evidence"`
}

// QueryLeaderboard 是慢查询、失败查询、高扫描查询三个榜单。
type QueryLeaderboard struct {
	Window        QueryLeaderboardWindow `json:"window"`
	WindowLabel   string                 `json:"windowLabel"`
	MinimumSample int                    `json:"minimumSample"`
	Slow          QueryLeaderboardList   `json:"slow"`
	Failed        QueryLeaderboardList   `json:"failed"`
	HighScan      QueryLeaderboardList   `json:"highScan"`
	Note          string                 `json:"note"`
	Evidence      EvidenceMeta           `json:"evidence"`
}

// QueryFilterOption 是过滤器的一个可选项，Count 来自演示数据的真实聚合。
type QueryFilterOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

// QueryFilterTimeRange 是演示数据覆盖的时间范围，用于约束时间筛选。
type QueryFilterTimeRange struct {
	Earliest *time.Time `json:"earliest,omitempty"`
	Latest   *time.Time `json:"latest,omitempty"`
	Note     string     `json:"note"`
}

// QueryFilterOptions 是 GET /api/v1/queries/filters 的载荷；所有选项都由数据聚合而来。
type QueryFilterOptions struct {
	Users        []QueryFilterOption  `json:"users"`
	Roles        []QueryFilterOption  `json:"roles"`
	Warehouses   []QueryFilterOption  `json:"warehouses"`
	Databases    []QueryFilterOption  `json:"databases"`
	Statuses     []QueryFilterOption  `json:"statuses"`
	TimeRange    QueryFilterTimeRange `json:"timeRange"`
	TotalQueries int                  `json:"totalQueries"`
	Note         string               `json:"note"`
	Evidence     EvidenceMeta         `json:"evidence"`
}

// QueryError 是查询详情中的错误条目。
type QueryError struct {
	Code       string       `json:"code"`
	Message    string       `json:"message"`
	Category   string       `json:"category"`
	StageID    string       `json:"stageId,omitempty"`
	Retryable  bool         `json:"retryable"`
	OccurredAt *time.Time   `json:"occurredAt,omitempty"`
	Evidence   EvidenceMeta `json:"evidence"`
}

// QueryRetry 是一次 Attempt 记录；Attempt 1 失败后才会出现重试原因。
type QueryRetry struct {
	Attempt      int          `json:"attempt"`
	Status       QueryStatus  `json:"status"`
	StartedAt    *time.Time   `json:"startedAt,omitempty"`
	FinishedAt   *time.Time   `json:"finishedAt,omitempty"`
	DurationMs   int64        `json:"durationMs"`
	Reason       string       `json:"reason,omitempty"`
	ErrorCode    string       `json:"errorCode,omitempty"`
	ErrorMessage string       `json:"errorMessage,omitempty"`
	Evidence     EvidenceMeta `json:"evidence"`
}

// QueryRelatedAsset 是查询扫描表在当前演示目录中的资产引用。
type QueryRelatedAsset struct {
	AssetID           string `json:"assetId"`
	Name              string `json:"name"`
	Namespace         string `json:"namespace"`
	Role              string `json:"role"`
	ScannedBytes      int64  `json:"scannedBytes"`
	ScannedPartitions int    `json:"scannedPartitions"`
}

// QueryLineageLink 是查询 ID 在步骤 05 血缘图中作为 producerId 出现的证据链。
type QueryLineageLink struct {
	ProducerID   string          `json:"producerId"`
	ProducerKind LineageProducer `json:"producerKind"`
	FromNodeID   string          `json:"fromNodeId"`
	ToNodeID     string          `json:"toNodeId"`
	FromName     string          `json:"fromName"`
	ToName       string          `json:"toName"`
	Evidence     EvidenceMeta    `json:"evidence"`
}

// QueryRunDetail 是单条查询的完整明细。
type QueryRunDetail struct {
	Query         QueryRun              `json:"query"`
	IO            QueryIO               `json:"io"`
	Resources     QueryResources        `json:"resources"`
	Stages        []QueryStage          `json:"stages"`
	OperatorTree  QueryOperatorTree     `json:"operatorTree"`
	Cost          QueryCostEstimate     `json:"cost"`
	Fingerprint   QueryFingerprintStats `json:"fingerprint"`
	Errors        []QueryError          `json:"errors"`
	Retries       []QueryRetry          `json:"retries"`
	RelatedAssets []QueryRelatedAsset   `json:"relatedAssets"`
	LineageLinks  []QueryLineageLink    `json:"lineageLinks"`
	Note          string                `json:"note"`
	Evidence      EvidenceMeta          `json:"evidence"`
}

// ---------------------------------------------------------------------------
// 纯函数：SQL 归一化、指纹、比率、最耗时节点
// ---------------------------------------------------------------------------

// NormalizeQuerySQL 生成用于指纹的规范化 SQL：
//   - 去掉行注释与块注释；
//   - 字符串字面量替换为 `?`，数字字面量替换为 `?`；
//   - 全部转为小写、折叠空白、去掉标点两侧的多余空格与结尾分号。
//
// 这样“同一条 SQL 只是换了时间范围 / 参数”的多次执行会落到同一个指纹。
func NormalizeQuerySQL(sql string) string {
	runes := []rune(sql)
	var builder strings.Builder
	builder.Grow(len(sql))
	pendingSpace := false
	appendToken := func(token string) {
		if token == "" {
			return
		}
		if pendingSpace && builder.Len() > 0 {
			builder.WriteByte(' ')
		}
		builder.WriteString(token)
		pendingSpace = false
	}
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == '-' && i+1 < len(runes) && runes[i+1] == '-':
			for i < len(runes) && runes[i] != '\n' {
				i++
			}
			pendingSpace = true
		case r == '/' && i+1 < len(runes) && runes[i+1] == '*':
			i += 2
			for i+1 < len(runes) && !(runes[i] == '*' && runes[i+1] == '/') {
				i++
			}
			i++
			pendingSpace = true
		case r == '\'':
			i++
			for i < len(runes) {
				if runes[i] == '\'' {
					if i+1 < len(runes) && runes[i+1] == '\'' {
						i += 2
						continue
					}
					break
				}
				if runes[i] == '\\' && i+1 < len(runes) {
					i += 2
					continue
				}
				i++
			}
			appendToken("?")
		case r == '"':
			// 双引号标识符：保留内容并小写化，与未加引号的标识符保持一致。
			var ident strings.Builder
			i++
			for i < len(runes) {
				if runes[i] == '"' {
					if i+1 < len(runes) && runes[i+1] == '"' {
						ident.WriteRune('"')
						i += 2
						continue
					}
					break
				}
				ident.WriteRune(runes[i])
				i++
			}
			appendToken(strings.ToLower(ident.String()))
		case unicode.IsSpace(r):
			pendingSpace = true
		case unicode.IsDigit(r) && (i == 0 || !isQueryIdentifierRune(runes[i-1])):
			for i+1 < len(runes) && (unicode.IsDigit(runes[i+1]) || runes[i+1] == '.') {
				i++
			}
			appendToken("?")
		default:
			appendToken(strings.ToLower(string(r)))
		}
	}
	normalized := builder.String()
	// 反复折叠标点两侧的空格，直到稳定：这样 `a , b`、`a,b` 与 `a ,b` 都会归一化成 `a,b`，
	// 避免仅因空白差异产生不同指纹。
	replacer := strings.NewReplacer(
		" ,", ",", ", ", ",",
		"( ", "(", " )", ")",
		" ;", ";", "; ", ";",
		" =", "=", "= ", "=",
	)
	for {
		next := replacer.Replace(normalized)
		if next == normalized {
			break
		}
		normalized = next
	}
	normalized = strings.TrimSpace(normalized)
	normalized = strings.TrimSuffix(normalized, ";")
	return strings.TrimSpace(normalized)
}

func isQueryIdentifierRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '.' || r == '"'
}

// QueryFingerprint 返回规范化 SQL 的短哈希指纹（12 位十六进制）。
func QueryFingerprint(sql string) string {
	normalized := NormalizeQuerySQL(sql)
	if normalized == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(normalized))
	return fmt.Sprintf("fp-%x", sum[:6])
}

// QueryPruningRate 计算裁剪率：(total - scanned) / total，限定在 [0,1]。
// 分母为 0（没有可扫描分区/文件）时返回 0，调用方必须在文案里说明该比率不可解读。
func QueryPruningRate(scanned, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return clampQueryRate(float64(total-scanned) / float64(total))
}

// QueryHitRate 计算命中率：hits / total，限定在 [0,1]；分母为 0 时返回 0。
func QueryHitRate(hits, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return clampQueryRate(float64(hits) / float64(total))
}

func clampQueryRate(value float64) float64 {
	if math.IsNaN(value) || value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}

func roundQueryFloat(value float64, digits int) float64 {
	scale := math.Pow(10, float64(digits))
	return math.Round(value*scale) / scale
}

// QueryStageSlowest 返回耗时最长的阶段下标；并列时取 StageID 字典序更小的那个，保证可复现。
// 没有阶段时返回 -1。
func QueryStageSlowest(stages []QueryStage) int {
	if len(stages) == 0 {
		return -1
	}
	best := 0
	for index := 1; index < len(stages); index++ {
		if stages[index].DurationMs > stages[best].DurationMs {
			best = index
			continue
		}
		if stages[index].DurationMs == stages[best].DurationMs && stages[index].StageID < stages[best].StageID {
			best = index
		}
	}
	return best
}

// MarkQueryStagesSlowest 返回标记了 Slowest 的阶段副本；原切片不会被修改。
func MarkQueryStagesSlowest(stages []QueryStage) []QueryStage {
	out := make([]QueryStage, len(stages))
	copy(out, stages)
	for index := range out {
		out[index].Slowest = false
	}
	if slowest := QueryStageSlowest(stages); slowest >= 0 {
		out[slowest].Slowest = true
	}
	return out
}

// FlattenQueryOperators 按先序展开算子树，返回深度与路径；用于测试与前端等价表格。
func FlattenQueryOperators(roots []QueryOperatorProfile) []QueryOperatorProfile {
	out := make([]QueryOperatorProfile, 0)
	var walk func(nodes []QueryOperatorProfile)
	walk = func(nodes []QueryOperatorProfile) {
		for _, node := range nodes {
			copied := node
			copied.Children = nil
			out = append(out, copied)
			walk(node.Children)
		}
	}
	walk(roots)
	return out
}

// BuildQueryOperatorTree 克隆算子树、计算节点数/深度/自耗时合计，并定位最耗时节点。
// 最耗时节点 = 自耗时（不含子节点）最大的算子；并列时取节点 ID 字典序更小者。
// 空树或全部自耗时为 0 时 Degraded=true，前端必须显示未采集/降级而不是“没有瓶颈”。
func BuildQueryOperatorTree(roots []QueryOperatorProfile) QueryOperatorTree {
	tree := QueryOperatorTree{
		Roots:    cloneQueryOperators(roots),
		Degraded: true,
		Note:     "算子耗时按自耗时（不含子节点）记录；最耗时节点取自耗时最大的算子，并列时取节点 ID 字典序更小者。",
	}
	if len(tree.Roots) == 0 {
		tree.Note = "没有算子级 Profile：查询尚未进入执行阶段或未采集。"
		return tree
	}
	var slowestID, slowestName string
	var slowestDuration, totalSelf int64
	var slowestDepth int
	var walk func(nodes []QueryOperatorProfile, depth int)
	walk = func(nodes []QueryOperatorProfile, depth int) {
		for _, node := range nodes {
			tree.NodeCount++
			if depth > tree.MaxDepth {
				tree.MaxDepth = depth
			}
			totalSelf += node.DurationMs
			if node.DurationMs > slowestDuration || (node.DurationMs == slowestDuration && slowestID != "" && node.NodeID < slowestID) {
				slowestID = node.NodeID
				slowestName = node.Name
				slowestDuration = node.DurationMs
				slowestDepth = depth
				if slowestDuration > 0 {
					tree.Degraded = false
				}
			}
			walk(node.Children, depth+1)
		}
	}
	walk(tree.Roots, 1)
	tree.TotalSelfDurationMs = totalSelf
	tree.SlowestNodeID = slowestID
	tree.SlowestNodeName = slowestName
	tree.SlowestNodeDurationMs = slowestDuration
	tree.SlowestNodeDepth = slowestDepth
	if totalSelf == 0 {
		tree.Degraded = true
		tree.Note = "算子树缺少耗时数据：最耗时节点无法确定。"
	}
	markQueryOperatorsSlowest(tree.Roots, slowestID, &markedOnce{})
	return tree
}

type markedOnce struct{ done bool }

func markQueryOperatorsSlowest(nodes []QueryOperatorProfile, slowestID string, once *markedOnce) {
	for index := range nodes {
		if !once.done && nodes[index].NodeID == slowestID {
			nodes[index].Slowest = true
			once.done = true
		}
		markQueryOperatorsSlowest(nodes[index].Children, slowestID, once)
	}
}

func cloneQueryOperators(nodes []QueryOperatorProfile) []QueryOperatorProfile {
	if len(nodes) == 0 {
		return []QueryOperatorProfile{}
	}
	out := make([]QueryOperatorProfile, len(nodes))
	for index, node := range nodes {
		out[index] = node
		out[index].Children = cloneQueryOperators(node.Children)
	}
	return out
}

// ---------------------------------------------------------------------------
// 查询参数解析
// ---------------------------------------------------------------------------

const (
	// DefaultQueriesLimit 是未显式传 limit 时的默认返回条数。
	DefaultQueriesLimit = 20
	// MinQueriesLimit / MaxQueriesLimit 是 API 允许的 limit 范围。
	MinQueriesLimit = 1
	MaxQueriesLimit = 100
	// DefaultQueryLeaderboardWindow 是未显式传 window 时的默认排行榜窗口。
	DefaultQueryLeaderboardWindow = QueryLeaderboard24h
	// QueryLeaderboardMinimumSample 是给出确定性排名所需的最小样本数。
	// 低于该值时排行榜只陈列证据、不排名（路线图 12.2：样本不足不给确定结论）。
	QueryLeaderboardMinimumSample = 3
	// QueryFingerprintMinimumWindowSample 是等长窗口对比所需的每窗口最小样本数。
	QueryFingerprintMinimumWindowSample = 2
	// QueryFingerprintDegradeThreshold 是判定“明显变慢”的变化率阈值（30%）。
	QueryFingerprintDegradeThreshold = 0.3
)

// QueriesQuery 是解析后的查询列表参数。
type QueriesQuery struct {
	Limit     int
	Statuses  []QueryStatus
	User      string
	Role      string
	Warehouse string
	Database  string
	From      *time.Time
	To        *time.Time
	Sort      QuerySort
}

// ParseQueriesQuery 解析查询列表参数。
// 非法参数必须返回可读原因（handler 映射为 400），不静默纠正。
// status 支持逗号分隔多值，空值与 all 表示全部；时间必须是 RFC3339。
func ParseQueriesQuery(limitRaw, statusRaw, userRaw, roleRaw, warehouseRaw, databaseRaw, fromRaw, toRaw, sortRaw string) (QueriesQuery, error) {
	query := QueriesQuery{
		Limit:    DefaultQueriesLimit,
		Statuses: []QueryStatus{},
		Sort:     QuerySortRecent,
	}
	if raw := strings.TrimSpace(limitRaw); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < MinQueriesLimit || limit > MaxQueriesLimit {
			return QueriesQuery{}, fmt.Errorf("limit 必须是 %d 到 %d 之间的整数，收到 %q", MinQueriesLimit, MaxQueriesLimit, raw)
		}
		query.Limit = limit
	}
	rawStatuses := strings.TrimSpace(statusRaw)
	if rawStatuses != "" && rawStatuses != "all" {
		seen := map[QueryStatus]bool{}
		for _, part := range strings.Split(rawStatuses, ",") {
			value := QueryStatus(strings.TrimSpace(part))
			if value == "" {
				continue
			}
			if !value.Valid() {
				return QueriesQuery{}, fmt.Errorf("status 必须是 %s 之一，收到 %q", joinQueryStatuses(), value)
			}
			if seen[value] {
				continue
			}
			seen[value] = true
			query.Statuses = append(query.Statuses, value)
		}
	}
	query.User = strings.TrimSpace(userRaw)
	query.Role = strings.TrimSpace(roleRaw)
	query.Warehouse = strings.TrimSpace(warehouseRaw)
	query.Database = strings.TrimSpace(databaseRaw)
	if raw := strings.TrimSpace(fromRaw); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return QueriesQuery{}, fmt.Errorf("from 必须使用 RFC3339 时间（例如 2026-12-01T00:00:00Z），收到 %q", raw)
		}
		utc := parsed.UTC()
		query.From = &utc
	}
	if raw := strings.TrimSpace(toRaw); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return QueriesQuery{}, fmt.Errorf("to 必须使用 RFC3339 时间（例如 2026-12-02T00:00:00Z），收到 %q", raw)
		}
		utc := parsed.UTC()
		query.To = &utc
	}
	if query.From != nil && query.To != nil && !query.To.After(*query.From) {
		return QueriesQuery{}, errors.New("to 必须晚于 from")
	}
	if raw := strings.TrimSpace(sortRaw); raw != "" {
		value := QuerySort(raw)
		if !value.Valid() {
			return QueriesQuery{}, fmt.Errorf("sort 必须是 %s 之一，收到 %q", joinQuerySorts(), raw)
		}
		query.Sort = value
	}
	return query, nil
}

// ParseQueryLeaderboardWindow 解析排行榜窗口；空值使用默认 24h，未知值返回可读原因。
func ParseQueryLeaderboardWindow(raw string) (QueryLeaderboardWindow, error) {
	value := QueryLeaderboardWindow(strings.TrimSpace(raw))
	if value == "" {
		return DefaultQueryLeaderboardWindow, nil
	}
	if !value.Valid() {
		return "", fmt.Errorf("window 必须是 %s 之一，收到 %q", joinQueryWindows(), raw)
	}
	return value, nil
}

func joinQueryStatuses() string {
	labels := make([]string, 0, len(QueryStatuses()))
	for _, status := range QueryStatuses() {
		labels = append(labels, string(status))
	}
	return strings.Join(labels, "、")
}

func joinQuerySorts() string {
	labels := make([]string, 0, len(QuerySorts()))
	for _, sortKey := range QuerySorts() {
		labels = append(labels, string(sortKey))
	}
	return strings.Join(labels, "、")
}

func joinQueryWindows() string {
	labels := make([]string, 0, len(QueryLeaderboardWindows()))
	for _, window := range QueryLeaderboardWindows() {
		labels = append(labels, string(window))
	}
	return strings.Join(labels, "、")
}

// ---------------------------------------------------------------------------
// 错误
// ---------------------------------------------------------------------------

var (
	// ErrQueryUnknown 表示查询不在当前演示查询历史中（handler 映射为 404）。
	ErrQueryUnknown = errors.New("查询不在当前演示查询历史中")
)

// ---------------------------------------------------------------------------
// 索引与 State 接口
// ---------------------------------------------------------------------------

// queryIndex 是演示查询历史的只读索引（按开始时间新→旧）。
type queryIndex struct {
	runs []QueryRun
	byID map[string]QueryRun
}

func newQueryIndex(runs []QueryRun) *queryIndex {
	index := &queryIndex{runs: make([]QueryRun, 0, len(runs)), byID: make(map[string]QueryRun, len(runs))}
	for _, run := range runs {
		if strings.TrimSpace(run.QueryID) == "" {
			continue
		}
		if _, exists := index.byID[run.QueryID]; exists {
			continue
		}
		index.byID[run.QueryID] = run
		index.runs = append(index.runs, run)
	}
	sort.SliceStable(index.runs, func(i, j int) bool {
		left, right := queryStartTime(index.runs[i]), queryStartTime(index.runs[j])
		if left == nil && right == nil {
			return index.runs[i].QueryID < index.runs[j].QueryID
		}
		if left == nil {
			return false
		}
		if right == nil {
			return true
		}
		if !left.Equal(*right) {
			return left.After(*right)
		}
		return index.runs[i].QueryID < index.runs[j].QueryID
	})
	return index
}

func queryStartTime(run QueryRun) *time.Time {
	if run.StartedAt != nil {
		return run.StartedAt
	}
	return run.QueuedAt
}

// QueryRuns 返回查询列表 Collection[QueryRunSummary]。
// 没有查询历史时返回 not-collected，筛选后为空返回 empty，二者不能混为一谈。
func (s *State) QueryRuns(query QueriesQuery) Collection[QueryRunSummary] {
	s.mu.RLock()
	defer s.mu.RUnlock()
	evidence := demoQueriesEvidence(fmt.Sprintf("查询列表 · %s", describeQueriesQuery(query)))
	if s.queries == nil || len(s.queries.runs) == 0 {
		collection, err := NewMissingCollection[QueryRunSummary](
			DataStateNotCollected,
			"尚未采集任何 SQL 查询历史",
			evidence,
		)
		if err != nil {
			return Collection[QueryRunSummary]{}
		}
		return collection
	}
	matched := make([]QueryRun, 0, len(s.queries.runs))
	for _, run := range s.queries.runs {
		if !matchesQueriesQuery(run, query) {
			continue
		}
		matched = append(matched, run)
	}
	sortQueryRuns(matched, query.Sort)
	if len(matched) > query.Limit {
		matched = matched[:query.Limit]
	}
	items := make([]QueryRunSummary, 0, len(matched))
	for _, run := range matched {
		items = append(items, summarizeQueryRun(run))
	}
	return NewCollection(items, evidence)
}

// QueryRunDetail 返回单条查询的完整明细。
func (s *State) QueryRunDetail(queryID string) (QueryRunDetail, error) {
	queryID = strings.TrimSpace(queryID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.queries == nil {
		return QueryRunDetail{}, fmt.Errorf("查询 %q：%w", queryID, ErrQueryUnknown)
	}
	run, ok := s.queries.byID[queryID]
	if !ok {
		return QueryRunDetail{}, fmt.Errorf("查询 %q：%w", queryID, ErrQueryUnknown)
	}
	return s.queryDetailLocked(run), nil
}

// QueryLeaderboard 返回指定窗口的慢查询、失败查询与高扫描查询排行榜。
func (s *State) QueryLeaderboard(window QueryLeaderboardWindow) QueryLeaderboard {
	s.mu.RLock()
	defer s.mu.RUnlock()
	runs := []QueryRun{}
	if s.queries != nil {
		runs = s.queries.runs
	}
	return buildQueryLeaderboard(runs, window, time.Now())
}

// QueryFilterOptions 返回由演示数据真实聚合出的过滤器选项。
func (s *State) QueryFilterOptions() QueryFilterOptions {
	s.mu.RLock()
	defer s.mu.RUnlock()
	runs := []QueryRun{}
	if s.queries != nil {
		runs = s.queries.runs
	}
	return buildQueryFilterOptions(runs)
}

func (s *State) queryDetailLocked(run QueryRun) QueryRunDetail {
	extra := run.detail
	if extra == nil {
		extra = &queryExtra{
			IO:        QueryIO{ScannedTables: []QueryScannedTable{}, MaterializedViews: []string{}, Note: "该查询没有可用的扫描明细", Evidence: demoQueriesEvidence("扫描与命中口径 · 未采集")},
			resources: QueryResources{Note: "该查询没有可用的资源明细", Evidence: demoQueriesEvidence("资源用量 · 未采集")},
			stages:    []QueryStage{},
			errors:    []QueryError{},
			retries:   []QueryRetry{},
		}
	}
	io := extra.IO
	operatorTree := BuildQueryOperatorTree(extra.operators)
	operatorTree.Evidence = demoQueriesEvidence(fmt.Sprintf("算子级 Query Profile · %s", run.QueryID))
	detail := QueryRunDetail{
		Query:         run,
		IO:            io,
		Resources:     extra.resources,
		Stages:        MarkQueryStagesSlowest(extra.stages),
		OperatorTree:  operatorTree,
		Cost:          buildQueryCostEstimate(run, io),
		Fingerprint:   s.fingerprintStatsLocked(run),
		Errors:        cloneQueryErrors(extra.errors),
		Retries:       cloneQueryRetries(extra.retries),
		RelatedAssets: s.queryRelatedAssetsLocked(io),
		LineageLinks:  s.queryLineageLinksLocked(run.QueryID),
		Note:          "演示查询明细：通用 SQL 查询历史（不是联邦 X-Ray）。成本为单查询粒度的估算，不是账单，最长可能有 72 小时延迟；成本域属于步骤 14。",
		Evidence:      demoQueriesEvidence(fmt.Sprintf("查询详情 · %s", run.QueryID)),
	}
	if detail.Errors == nil {
		detail.Errors = []QueryError{}
	}
	if detail.Retries == nil {
		detail.Retries = []QueryRetry{}
	}
	if detail.RelatedAssets == nil {
		detail.RelatedAssets = []QueryRelatedAsset{}
	}
	if detail.LineageLinks == nil {
		detail.LineageLinks = []QueryLineageLink{}
	}
	if detail.Stages == nil {
		detail.Stages = []QueryStage{}
	}
	return detail
}

func cloneQueryErrors(in []QueryError) []QueryError {
	if len(in) == 0 {
		return []QueryError{}
	}
	return append([]QueryError{}, in...)
}

func cloneQueryRetries(in []QueryRetry) []QueryRetry {
	if len(in) == 0 {
		return []QueryRetry{}
	}
	return append([]QueryRetry{}, in...)
}

// queryExtra 在 QueryRun 上挂载不进入列表 JSON 的明细（IO、资源、阶段、算子树、错误与重试）。
// 之所以不放进 QueryRun 的 JSON，是为了保证列表与详情是两种载荷，列表不会拖起重明细。
type queryExtra struct {
	IO        QueryIO
	resources QueryResources
	stages    []QueryStage
	operators []QueryOperatorProfile
	errors    []QueryError
	retries   []QueryRetry
}

func (s *State) queryRelatedAssetsLocked(io QueryIO) []QueryRelatedAsset {
	out := make([]QueryRelatedAsset, 0, len(io.ScannedTables))
	for _, table := range io.ScannedTables {
		if table.AssetID == "" {
			continue
		}
		for _, asset := range s.snapshot.Assets {
			if asset.ID != table.AssetID {
				continue
			}
			out = append(out, QueryRelatedAsset{
				AssetID:           asset.ID,
				Name:              asset.Name,
				Namespace:         asset.Namespace,
				Role:              "scan",
				ScannedBytes:      table.ScannedBytes,
				ScannedPartitions: table.ScannedPartitions,
			})
		}
	}
	return out
}

// queryLineageLinksLocked 用查询 ID 反查步骤 05 血缘图中的 producerId，形成跨页证据链。
func (s *State) queryLineageLinksLocked(queryID string) []QueryLineageLink {
	out := make([]QueryLineageLink, 0)
	if s.lineage == nil {
		return out
	}
	for _, edge := range s.lineage.tableEdges {
		if edge.ProducerID != queryID {
			continue
		}
		link := QueryLineageLink{
			ProducerID:   edge.ProducerID,
			ProducerKind: edge.ProducedBy,
			FromNodeID:   edge.FromNodeID,
			ToNodeID:     edge.ToNodeID,
			FromName:     s.lineage.nodes[edge.FromNodeID].Name,
			ToName:       s.lineage.nodes[edge.ToNodeID].Name,
			Evidence:     edge.Evidence,
		}
		if link.FromName == "" {
			link.FromName = edge.FromNodeID
		}
		if link.ToName == "" {
			link.ToName = edge.ToNodeID
		}
		out = append(out, link)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].FromNodeID != out[j].FromNodeID {
			return out[i].FromNodeID < out[j].FromNodeID
		}
		return out[i].ToNodeID < out[j].ToNodeID
	})
	return out
}

func (s *State) fingerprintStatsLocked(run QueryRun) QueryFingerprintStats {
	if s.queries == nil {
		return buildQueryFingerprintStats(run, []QueryRun{run})
	}
	group := make([]QueryRun, 0, 8)
	for _, candidate := range s.queries.runs {
		if candidate.Fingerprint != "" && candidate.Fingerprint == run.Fingerprint {
			group = append(group, candidate)
		}
	}
	if len(group) == 0 {
		group = append(group, run)
	}
	sort.SliceStable(group, func(i, j int) bool {
		left, right := queryStartTime(group[i]), queryStartTime(group[j])
		if left == nil || right == nil {
			return group[i].QueryID < group[j].QueryID
		}
		if !left.Equal(*right) {
			return left.Before(*right)
		}
		return group[i].QueryID < group[j].QueryID
	})
	return buildQueryFingerprintStats(run, group)
}

func summarizeQueryRun(run QueryRun) QueryRunSummary {
	return QueryRunSummary{
		QueryID:       run.QueryID,
		Fingerprint:   run.Fingerprint,
		Status:        run.Status,
		SubmittedBy:   run.SubmittedBy,
		Role:          run.Role,
		SourceApp:     run.SourceApp,
		SourceAppName: run.SourceAppName,
		Database:      run.Database,
		Warehouse:     run.Warehouse,
		QueuedAt:      cloneRunTime(run.QueuedAt),
		StartedAt:     cloneRunTime(run.StartedAt),
		DurationMs:    run.DurationMs,
		ScannedBytes:  run.ScannedBytes,
		ReturnedRows:  run.ReturnedRows,
		RetryCount:    run.RetryCount,
		ScannedTables: cloneRunStrings(run.ScannedTables),
		FailureNote:   queryFailureNote(run),
	}
}

func queryFailureNote(run QueryRun) string {
	switch run.Status {
	case QueryStatusFailed, QueryStatusTimedOut:
		if strings.TrimSpace(run.ErrorMessage) != "" {
			return run.ErrorMessage
		}
		if strings.TrimSpace(run.ErrorCode) != "" {
			return run.ErrorCode
		}
		return "失败原因未采集"
	case QueryStatusCancelled:
		if strings.TrimSpace(run.CancelReason) != "" {
			return run.CancelReason
		}
		return "取消原因未采集"
	case QueryStatusQueued, QueryStatusCompiling, QueryStatusRunning:
		return QueryStatusLabel(run.Status)
	default:
		return ""
	}
}

func matchesQueriesQuery(run QueryRun, query QueriesQuery) bool {
	if len(query.Statuses) > 0 {
		matched := false
		for _, status := range query.Statuses {
			if run.Status == status {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if query.User != "" && !strings.EqualFold(run.SubmittedBy, query.User) {
		return false
	}
	if query.Role != "" && !strings.EqualFold(run.Role, query.Role) {
		return false
	}
	if query.Warehouse != "" && !strings.EqualFold(run.Warehouse, query.Warehouse) {
		return false
	}
	if query.Database != "" && !strings.EqualFold(run.Database, query.Database) {
		return false
	}
	started := queryStartTime(run)
	if query.From != nil {
		if started == nil || started.Before(*query.From) {
			return false
		}
	}
	if query.To != nil {
		if started == nil || !started.Before(*query.To) {
			return false
		}
	}
	return true
}

func sortQueryRuns(runs []QueryRun, sortKey QuerySort) {
	sort.SliceStable(runs, func(i, j int) bool {
		left, right := runs[i], runs[j]
		switch sortKey {
		case QuerySortDurationDesc:
			if left.DurationMs != right.DurationMs {
				return left.DurationMs > right.DurationMs
			}
		case QuerySortScannedDesc:
			if left.ScannedBytes != right.ScannedBytes {
				return left.ScannedBytes > right.ScannedBytes
			}
			if left.DurationMs != right.DurationMs {
				return left.DurationMs > right.DurationMs
			}
		}
		leftStart, rightStart := queryStartTime(left), queryStartTime(right)
		if leftStart != nil && rightStart != nil && !leftStart.Equal(*rightStart) {
			return leftStart.After(*rightStart)
		}
		if leftStart != nil && rightStart == nil {
			return true
		}
		if leftStart == nil && rightStart != nil {
			return false
		}
		return left.QueryID < right.QueryID
	})
}

func describeQueriesQuery(query QueriesQuery) string {
	parts := []string{fmt.Sprintf("limit=%d", query.Limit), "sort=" + string(query.Sort)}
	if len(query.Statuses) > 0 {
		labels := make([]string, 0, len(query.Statuses))
		for _, status := range query.Statuses {
			labels = append(labels, string(status))
		}
		parts = append(parts, "status="+strings.Join(labels, ","))
	}
	for _, pair := range [][2]string{
		{"user", query.User}, {"role", query.Role}, {"warehouse", query.Warehouse}, {"database", query.Database},
	} {
		if pair[1] != "" {
			parts = append(parts, pair[0]+"="+pair[1])
		}
	}
	if query.From != nil {
		parts = append(parts, "from="+query.From.Format(time.RFC3339))
	}
	if query.To != nil {
		parts = append(parts, "to="+query.To.Format(time.RFC3339))
	}
	return strings.Join(parts, " · ")
}

// ---------------------------------------------------------------------------
// 指纹统计
// ---------------------------------------------------------------------------

// buildQueryFingerprintStats 用同一指纹的执行序列（按开始时间升序）计算历史性能变化。
// 只有全部结束的执行才参与平均耗时与窗口对比；进行中的执行仍出现在趋势里，
// 避免把“正在跑”当成已完成样本。
func buildQueryFingerprintStats(current QueryRun, group []QueryRun) QueryFingerprintStats {
	stats := QueryFingerprintStats{
		Fingerprint:   current.Fingerprint,
		NormalizedSQL: NormalizeQuerySQL(current.SQLText),
		Evidence:      demoQueriesEvidence(fmt.Sprintf("同指纹历史 · %s", current.Fingerprint)),
	}
	points := make([]QueryFingerprintPoint, 0, len(group))
	completed := make([]QueryRun, 0, len(group))
	for _, run := range group {
		points = append(points, QueryFingerprintPoint{
			QueryID:      run.QueryID,
			Status:       run.Status,
			StartedAt:    cloneRunTime(queryStartTime(run)),
			DurationMs:   run.DurationMs,
			ScannedBytes: run.ScannedBytes,
		})
		if run.Status.Terminal() {
			completed = append(completed, run)
		}
	}
	stats.ExecutionCount = len(group)
	stats.CompletedCount = len(completed)
	stats.Trend = points
	if len(completed) > 0 {
		var sum int64
		for _, run := range completed {
			sum += run.DurationMs
			if run.DurationMs > stats.MaxDurationMs {
				stats.MaxDurationMs = run.DurationMs
			}
		}
		stats.AverageDurationMs = roundQueryFloat(float64(sum)/float64(len(completed)), 1)
		// “最近一次”只取已结束执行：排队/编译/执行中的查询不能代表同指纹的最新完成耗时。
		latest := completed[len(completed)-1]
		stats.LatestQueryID = latest.QueryID
		stats.LatestDurationMs = latest.DurationMs
		stats.LatestStartedAt = cloneRunTime(queryStartTime(latest))
	} else {
		stats.LatestQueryID = current.QueryID
		stats.LatestDurationMs = current.DurationMs
		stats.LatestStartedAt = cloneRunTime(queryStartTime(current))
	}
	stats.TrendWindow = fmt.Sprintf("同指纹最近 %d 次执行 · 按开始时间升序 · 采样间隔 = 每次执行", len(points))
	if len(points) >= 2 {
		first, last := points[0].StartedAt, points[len(points)-1].StartedAt
		if first != nil && last != nil && last.After(*first) {
			stats.SampleIntervalSec = int64(last.Sub(*first).Seconds()) / int64(len(points)-1)
		}
	}
	stats.Comparison = compareFingerprintWindows(completed)
	stats.Degraded = stats.Comparison.Available && stats.Comparison.ChangeRate >= QueryFingerprintDegradeThreshold
	if stats.Degraded {
		stats.DegradeNote = fmt.Sprintf("同指纹最近窗口比前序等长窗口慢 %.1f%%，超过 %.0f%% 阈值：需要检查扫描量、裁剪率或 Warehouse 规格变化。",
			stats.Comparison.ChangeRate*100, QueryFingerprintDegradeThreshold*100)
	}
	if !stats.Comparison.Available {
		stats.Note = "样本不足：不给出同指纹性能变化结论，只陈列趋势。"
	} else {
		stats.Note = "变化率按“最近 k 次执行”与“前序 k 次执行”等长窗口对比；不包含未结束的执行。"
	}
	return stats
}

// compareFingerprintWindows 把已结束执行按时间切成两个等长窗口（各 k = n/2 次），
// 只有两窗口样本都达到 QueryFingerprintMinimumWindowSample 才给出变化率。
func compareFingerprintWindows(completed []QueryRun) QueryFingerprintComparison {
	total := len(completed)
	windowSize := total / 2
	comparison := QueryFingerprintComparison{
		CurrentWindowLabel:  "最近窗口未形成（需要至少 2 次已完成执行）",
		PreviousWindowLabel: "前序窗口未形成（需要至少 2 次已完成执行）",
		Note:                fmt.Sprintf("同指纹已完成执行 %d 次；等长窗口各需 %d 次，样本不足时不给变化率。", total, QueryFingerprintMinimumWindowSample),
	}
	if windowSize < QueryFingerprintMinimumWindowSample {
		return comparison
	}
	previous := completed[total-2*windowSize : total-windowSize]
	current := completed[total-windowSize:]
	comparison.PreviousSampleCount = len(previous)
	comparison.CurrentSampleCount = len(current)
	comparison.CurrentWindowLabel = fmt.Sprintf("最近 %d 次已完成执行", windowSize)
	comparison.PreviousWindowLabel = fmt.Sprintf("前序 %d 次已完成执行", windowSize)
	var previousSum, currentSum int64
	for _, run := range previous {
		previousSum += run.DurationMs
	}
	for _, run := range current {
		currentSum += run.DurationMs
	}
	comparison.PreviousAverageMs = roundQueryFloat(float64(previousSum)/float64(len(previous)), 1)
	comparison.CurrentAverageMs = roundQueryFloat(float64(currentSum)/float64(len(current)), 1)
	if comparison.PreviousAverageMs <= 0 {
		comparison.Note = "前序窗口平均耗时为 0，无法计算变化率。"
		return comparison
	}
	comparison.ChangeRate = roundQueryFloat((comparison.CurrentAverageMs-comparison.PreviousAverageMs)/comparison.PreviousAverageMs, 4)
	comparison.Available = true
	comparison.Note = fmt.Sprintf("%s 对比 %s：平均耗时 %.1f ms → %.1f ms。",
		comparison.CurrentWindowLabel, comparison.PreviousWindowLabel, comparison.PreviousAverageMs, comparison.CurrentAverageMs)
	return comparison
}

// ---------------------------------------------------------------------------
// 排行榜
// ---------------------------------------------------------------------------

func buildQueryLeaderboard(runs []QueryRun, window QueryLeaderboardWindow, now time.Time) QueryLeaderboard {
	cutoff := now.Add(-window.Duration())
	inWindow := make([]QueryRun, 0, len(runs))
	for _, run := range runs {
		started := queryStartTime(run)
		if started == nil || started.Before(cutoff) {
			continue
		}
		inWindow = append(inWindow, run)
	}
	board := QueryLeaderboard{
		Window:        window,
		WindowLabel:   window.Label(),
		MinimumSample: QueryLeaderboardMinimumSample,
		Slow:          buildQueryLeaderboardList("slow", "慢查询", window, inWindow),
		Failed:        buildQueryLeaderboardList("failed", "失败查询", window, inWindow),
		HighScan:      buildQueryLeaderboardList("high-scan", "高扫描查询", window, inWindow),
		Note:          "排行榜样本来自内置演示查询历史；通用查询历史不是联邦 X-Ray，联邦查询只作为一种来源应用参与统计。样本不足的榜单不提供确定性排名。",
		Evidence:      demoQueriesEvidence(fmt.Sprintf("查询排行榜 · %s", window.Label())),
	}
	return board
}

func buildQueryLeaderboardList(kind, title string, window QueryLeaderboardWindow, inWindow []QueryRun) QueryLeaderboardList {
	list := QueryLeaderboardList{
		Kind:               kind,
		Title:              title,
		Window:             window,
		WindowLabel:        window.Label(),
		MinimumSample:      QueryLeaderboardMinimumSample,
		InsufficientSample: false,
		Items:              []QueryLeaderboardEntry{},
		Note:               "窗口与样本数必须与榜单一起阅读；样本不足时不排名。",
		Evidence:           demoQueriesEvidence(fmt.Sprintf("查询排行榜 · %s · %s", title, window.Label())),
	}
	candidates := make([]QueryRun, 0, len(inWindow))
	switch kind {
	case "failed":
		list.SortBasis = "窗口内失败与超时查询按总耗时降序；并列时按开始时间倒序"
		for _, run := range inWindow {
			if run.Status == QueryStatusFailed || run.Status == QueryStatusTimedOut {
				candidates = append(candidates, run)
			}
		}
	case "high-scan":
		list.SortBasis = "窗口内成功查询按扫描字节降序；并列时按总耗时降序"
		for _, run := range inWindow {
			if run.Status == QueryStatusSucceeded && run.ScannedBytes > 0 {
				candidates = append(candidates, run)
			}
		}
	default:
		list.SortBasis = "窗口内已结束查询按总耗时降序；并列时按开始时间倒序"
		for _, run := range inWindow {
			if run.Status.Terminal() && run.DurationMs > 0 {
				candidates = append(candidates, run)
			}
		}
	}
	list.SampleSize = len(candidates)
	if len(candidates) == 0 {
		list.InsufficientSample = true
		list.Reason = fmt.Sprintf("%s内没有可比较的%s样本：不提供排名。", window.Label(), title)
		return list
	}
	if len(candidates) < QueryLeaderboardMinimumSample {
		list.InsufficientSample = true
		list.Reason = fmt.Sprintf("%s内仅有 %d 条可比较样本，少于 %d 条阈值：只陈列样本、不提供确定性排名。",
			window.Label(), len(candidates), QueryLeaderboardMinimumSample)
		sort.SliceStable(candidates, func(i, j int) bool {
			left, right := queryStartTime(candidates[i]), queryStartTime(candidates[j])
			if left == nil || right == nil {
				return candidates[i].QueryID < candidates[j].QueryID
			}
			if !left.Equal(*right) {
				return left.After(*right)
			}
			return candidates[i].QueryID < candidates[j].QueryID
		})
		for position, run := range candidates {
			if position >= 10 {
				break
			}
			list.Items = append(list.Items, queryLeaderboardEntry(0, run))
		}
		return list
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		left, right := candidates[i], candidates[j]
		if kind == "high-scan" {
			if left.ScannedBytes != right.ScannedBytes {
				return left.ScannedBytes > right.ScannedBytes
			}
			if left.DurationMs != right.DurationMs {
				return left.DurationMs > right.DurationMs
			}
		} else if left.DurationMs != right.DurationMs {
			return left.DurationMs > right.DurationMs
		}
		leftStart, rightStart := queryStartTime(left), queryStartTime(right)
		if leftStart != nil && rightStart != nil && !leftStart.Equal(*rightStart) {
			return leftStart.After(*rightStart)
		}
		return left.QueryID < right.QueryID
	})
	for position, run := range candidates {
		if position >= 10 {
			break
		}
		list.Items = append(list.Items, queryLeaderboardEntry(position+1, run))
	}
	return list
}

func queryLeaderboardEntry(rank int, run QueryRun) QueryLeaderboardEntry {
	return QueryLeaderboardEntry{
		Rank:         rank,
		QueryID:      run.QueryID,
		Status:       run.Status,
		SubmittedBy:  run.SubmittedBy,
		Role:         run.Role,
		Warehouse:    run.Warehouse,
		Database:     run.Database,
		SourceApp:    run.SourceApp,
		StartedAt:    cloneRunTime(queryStartTime(run)),
		DurationMs:   run.DurationMs,
		ScannedBytes: run.ScannedBytes,
		ReturnedRows: run.ReturnedRows,
		FailureNote:  queryFailureNote(run),
	}
}

// ---------------------------------------------------------------------------
// 过滤器选项聚合
// ---------------------------------------------------------------------------

func buildQueryFilterOptions(runs []QueryRun) QueryFilterOptions {
	options := QueryFilterOptions{
		Users:        []QueryFilterOption{},
		Roles:        []QueryFilterOption{},
		Warehouses:   []QueryFilterOption{},
		Databases:    []QueryFilterOption{},
		Statuses:     []QueryFilterOption{},
		TotalQueries: len(runs),
		Note:         "全部选项由演示查询数据实时聚合；时间范围按查询开始时间（排队中的查询按入队时间）计算。",
		Evidence:     demoQueriesEvidence("查询过滤器选项 · 由演示查询数据聚合"),
	}
	userCounts := map[string]int{}
	roleCounts := map[string]int{}
	warehouseCounts := map[string]int{}
	databaseCounts := map[string]int{}
	statusCounts := map[string]int{}
	var earliest, latest *time.Time
	for _, run := range runs {
		if value := strings.TrimSpace(run.SubmittedBy); value != "" {
			userCounts[value]++
		}
		if value := strings.TrimSpace(run.Role); value != "" {
			roleCounts[value]++
		}
		if value := strings.TrimSpace(run.Warehouse); value != "" {
			warehouseCounts[value]++
		}
		if value := strings.TrimSpace(run.Database); value != "" {
			databaseCounts[value]++
		}
		statusCounts[string(run.Status)]++
		started := queryStartTime(run)
		if started == nil {
			continue
		}
		if earliest == nil || started.Before(*earliest) {
			earliest = cloneRunTime(started)
		}
		if latest == nil || started.After(*latest) {
			latest = cloneRunTime(started)
		}
	}
	options.Users = sortedQueryFilterOptions(userCounts)
	options.Roles = sortedQueryFilterOptions(roleCounts)
	options.Warehouses = sortedQueryFilterOptions(warehouseCounts)
	options.Databases = sortedQueryFilterOptions(databaseCounts)
	for _, status := range QueryStatuses() {
		count := statusCounts[string(status)]
		if count == 0 {
			continue
		}
		options.Statuses = append(options.Statuses, QueryFilterOption{Value: string(status), Label: QueryStatusLabel(status), Count: count})
	}
	options.TimeRange = QueryFilterTimeRange{
		Earliest: earliest,
		Latest:   latest,
		Note:     "时间筛选按查询开始时间过滤；排队中的查询使用入队时间。",
	}
	return options
}

func sortedQueryFilterOptions(counts map[string]int) []QueryFilterOption {
	values := make([]string, 0, len(counts))
	for value := range counts {
		values = append(values, value)
	}
	sort.Strings(values)
	out := make([]QueryFilterOption, 0, len(values))
	for _, value := range values {
		out = append(out, QueryFilterOption{Value: value, Label: value, Count: counts[value]})
	}
	return out
}

// ---------------------------------------------------------------------------
// 成本估算
// ---------------------------------------------------------------------------

const (
	queryCostCurrency = "CNY"
	// QueryCostDataDelayHours 是成本数据的最长延迟说明（路线图 5.2.3 引用 Snowflake 官方口径）。
	QueryCostDataDelayHours = 72
)

// queryWarehousePricing 返回演示单价：serverless 按扫描字节计价，其余按 Warehouse 运行时长计价。
func queryWarehousePricing(warehouse string) (basis QueryCostBasis, price float64, unit, quantityUnit string) {
	switch warehouse {
	case "wh-serverless-scan":
		return QueryCostBasisScannedBytes, 0.028, "CNY/GiB", "GiB 扫描"
	case "wh-bi-small":
		return QueryCostBasisRuntime, 3.2, "CNY/小时", "小时运行"
	case "wh-analytics-large":
		return QueryCostBasisRuntime, 16.8, "CNY/小时", "小时运行"
	case "wh-finance-small":
		return QueryCostBasisRuntime, 4.6, "CNY/小时", "小时运行"
	default:
		return QueryCostBasisRuntime, 8.4, "CNY/小时", "小时运行"
	}
}

func buildQueryCostEstimate(run QueryRun, io QueryIO) QueryCostEstimate {
	basis, price, unit, quantityUnit := queryWarehousePricing(run.Warehouse)
	estimate := QueryCostEstimate{
		Currency:       queryCostCurrency,
		Basis:          basis,
		BasisLabel:     QueryCostBasisLabel(basis),
		UnitPrice:      price,
		Unit:           unit,
		QuantityUnit:   quantityUnit,
		IsEstimate:     true,
		BillingStatus:  "estimate-not-bill",
		DataDelayHours: QueryCostDataDelayHours,
		DelayNote:      "成本数据最长可能有 72 小时延迟；该估算不随 2 秒实时遥测更新，不能当作实时账单。",
		CostDomainNote: "成本域、预算与单位经济性属于步骤 14；本步骤只提供单查询粒度的显式估算并标注口径。",
		Evidence:       demoQueriesEvidence(fmt.Sprintf("成本估算 · %s · %s", run.QueryID, QueryCostBasisLabel(basis))),
	}
	if !run.Status.Terminal() {
		estimate.BillingNote = "估算 · 非账单 · 查询尚未结束，未生成成本估算"
		estimate.Note = "查询尚未结束：成本估算需在结束后按实际运行时长或扫描字节计算。"
		return estimate
	}
	var quantity float64
	switch basis {
	case QueryCostBasisScannedBytes:
		quantity = roundQueryFloat(float64(io.ScannedBytes)/float64(int64(1)<<30), 2)
	default:
		quantity = roundQueryFloat(float64(run.DurationMs)/float64(time.Hour/time.Millisecond), 4)
	}
	estimate.Available = true
	estimate.Quantity = quantity
	estimate.EstimatedCost = roundQueryFloat(price*quantity, 2)
	if quantity <= 0 {
		// 没有可用于计价的用量时不伪造 0 元估算：0 扫描字节可能意味着失败或未采集。
		estimate.Available = false
		estimate.EstimatedCost = 0
		estimate.BillingNote = "估算 · 非账单 · 缺少可用于计价的用量（扫描字节或运行时长）"
		estimate.Note = "没有可用于计价的用量：不能给出 0 元成本估算。"
		return estimate
	}
	estimate.BillingNote = "估算 · 非账单 · 可能有延迟"
	estimate.Note = fmt.Sprintf("估算金额 = %s × %.2f %s = %.2f %s；单价为内置演示单价，真实计费需以成本域为准。",
		estimate.BasisLabel, quantity, quantityUnit, estimate.EstimatedCost, queryCostCurrency)
	return estimate
}

// ---------------------------------------------------------------------------
// 证据
// ---------------------------------------------------------------------------

// demoQueriesEvidence 构造查询域统一证据：来源固定为内置查询演示数据，
// 没有真实观测时间，全部标记为估算，并写明保留范围。
func demoQueriesEvidence(window string) EvidenceMeta {
	return DemoEvidence(
		"内置查询演示数据",
		window,
		WithRetention("仅在演示环境有效 · 未连接真实查询历史系统与 Query Profile 存储"),
	)
}

// ---------------------------------------------------------------------------
// 演示查询历史
//
// 数据形态（全部为声明式编排，避免真实执行任何 SQL）：
//   - 7 组同指纹 SQL：orders-daily（6 次，明显变慢）、growth-funnel（3 次）、
//     inventory-availability（4 次）、payment-reconcile（4 次，含失败与超时）、
//     customer-360（2 次，样本不足）、finance-settlement（2 次）、payment-materialize（2 次）；
//   - 状态覆盖成功、失败、取消、超时、排队、编译中与执行中；
//   - 6 个提交人 / 6 种角色 / 5 个 Warehouse / 4 类来源应用（BI、SQL 编辑器、API、联邦查询）；
//   - q-orders-daily、q-growth-funnel、q-inventory-availability、q-payment-materialize、
//     q-orders-region-tableau、q-customer-360-lookback、q-finance-settlement-report 等
//     与步骤 05 血缘的 producerId 对齐，形成跨页证据链；
//   - q-payment-reconcile 同时扫描 fact_orders 与 payment_wide，可与资产 / 血缘页对齐。
// ---------------------------------------------------------------------------

// demoQuerySpec 是一条演示查询的声明式描述。
type demoQuerySpec struct {
	ID            string
	SQL           string
	Status        QueryStatus
	User          string
	Role          string
	App           QuerySourceApp
	AppName       string
	Database      string
	Schema        string
	Warehouse     string
	ComputeUnit   string
	Offset        time.Duration
	QueueMs       int64
	CompileMs     int64
	ExecMs        int64
	Rows          int64
	BytesOut      int64
	Retries       int
	ErrorCode     string
	ErrorMsg      string
	ErrorCategory string
	CancelReason  string
	TimeoutReason string
	Scans         []QueryScannedTable
	CacheHit      float64
	MVHit         float64
	MVs           []string
	ShuffleBytes  int64
	SpillBytes    int64
	NetworkBytes  int64
	PeakMemoryMiB int64
	CPUTimeMs     int64
	Concurrency   int
	Profile       demoQueryProfileShape
	Partial       bool
	StageNote     string
}

type demoQueryProfileShape string

const (
	demoProfileScanAggregate demoQueryProfileShape = "scan-aggregate"
	demoProfileJoinShuffle   demoQueryProfileShape = "join-shuffle"
	demoProfileWindowSort    demoQueryProfileShape = "window-sort"
	demoProfileLookup        demoQueryProfileShape = "lookup"
	demoProfileWrite         demoQueryProfileShape = "write"
	demoProfileFederated     demoQueryProfileShape = "federated"
	demoProfileNone          demoQueryProfileShape = "none"
)

func demoQueryIndex(now time.Time) *queryIndex {
	specs := demoQuerySpecs()
	runs := make([]QueryRun, 0, len(specs))
	for _, spec := range specs {
		run := buildDemoQueryRun(now, spec)
		runs = append(runs, run)
	}
	return newQueryIndex(runs)
}

// buildDemoQueryRun 把声明式描述展开为 QueryRun 以及不进入列表 JSON 的明细。
// 明细通过 run.queryExtra 附带，QueryRunDetail 读取；列表只使用 QueryRun 的聚合字段。
func buildDemoQueryRun(now time.Time, spec demoQuerySpec) QueryRun {
	queuedAt := now.Add(spec.Offset).UTC()
	run := QueryRun{
		QueryID:       spec.ID,
		SQLText:       strings.TrimSpace(spec.SQL),
		Fingerprint:   QueryFingerprint(spec.SQL),
		Status:        spec.Status,
		SubmittedBy:   spec.User,
		Role:          spec.Role,
		SourceApp:     spec.App,
		SourceAppName: spec.AppName,
		Database:      spec.Database,
		Schema:        spec.Schema,
		Warehouse:     spec.Warehouse,
		ComputeUnit:   spec.ComputeUnit,
		QueuedAt:      &queuedAt,
		QueueMs:       spec.QueueMs,
		CompileMs:     spec.CompileMs,
		ExecutionMs:   spec.ExecMs,
		ReturnedRows:  spec.Rows,
		RetryCount:    spec.Retries,
		ErrorCode:     spec.ErrorCode,
		ErrorMessage:  spec.ErrorMsg,
		CancelReason:  spec.CancelReason,
		TimeoutReason: spec.TimeoutReason,
		ScannedTables: []string{},
		Evidence:      demoQueriesEvidence(fmt.Sprintf("查询记录 · %s", spec.ID)),
	}
	if spec.ComputeUnit == "" {
		run.ComputeUnit = spec.Warehouse
	}
	if spec.Status != QueryStatusQueued {
		startedAt := queuedAt.Add(time.Duration(spec.QueueMs) * time.Millisecond).UTC()
		run.StartedAt = &startedAt
	}
	run.DurationMs = spec.QueueMs + spec.CompileMs + spec.ExecMs
	if spec.Status.Terminal() {
		finishedAt := queuedAt.Add(time.Duration(run.DurationMs) * time.Millisecond).UTC()
		run.FinishedAt = &finishedAt
	}
	if spec.Status == QueryStatusQueued || spec.Status == QueryStatusCompiling {
		// 排队与编译阶段尚未产生扫描与返回数据；这里保持 0，不伪造 IO。
		run.ExecutionMs = 0
		if spec.Status == QueryStatusQueued {
			run.DurationMs = 0
		} else {
			run.DurationMs = spec.QueueMs + spec.CompileMs
		}
	}
	io := buildDemoQueryIOFromScans(spec.Scans)
	io.ReturnedBytes = spec.BytesOut
	io.CacheHitRate = QueryHitRate(int64(spec.CacheHit*1000), 1000)
	io.MaterializedViewHitRate = QueryHitRate(int64(spec.MVHit*1000), 1000)
	io.MaterializedViews = cloneRunStrings(spec.MVs)
	io.Note = describeQueryIO(io)
	io.Evidence = demoQueriesEvidence(fmt.Sprintf("扫描与命中口径 · %s", spec.ID))
	if spec.Partial {
		io.Note = "查询尚未结束：扫描与命中为已采集的部分值，执行完成后会继续变化。" + io.Note
	}
	run.ScannedBytes = io.ScannedBytes
	for _, table := range io.ScannedTables {
		run.ScannedTables = append(run.ScannedTables, table.TableName)
	}
	resources := QueryResources{
		ShuffleBytes:  spec.ShuffleBytes,
		SpillBytes:    spec.SpillBytes,
		NetworkBytes:  spec.NetworkBytes,
		PeakMemoryMiB: spec.PeakMemoryMiB,
		CPUTimeMs:     spec.CPUTimeMs,
		Concurrency:   spec.Concurrency,
		Note:          "资源用量来自内置演示编排；成本归集属于步骤 14。",
		Evidence:      demoQueriesEvidence(fmt.Sprintf("资源用量 · %s", spec.ID)),
	}
	stages, operators := buildDemoQueryProfile(spec.Profile, spec.ExecMs, spec.Rows, io.ScannedBytes)
	if spec.StageNote != "" && len(stages) > 0 {
		stages[len(stages)-1].Note = spec.StageNote
	}
	extra := queryExtra{IO: io, resources: resources, stages: stages, operators: operators}
	extra.errors = buildDemoQueryErrors(now, spec)
	extra.retries = buildDemoQueryRetries(now, spec)
	run.detail = &extra
	return run
}

func describeQueryIO(io QueryIO) string {
	rates := fmt.Sprintf("分区裁剪率 %.1f%% · 文件裁剪率 %.1f%% · 缓存命中率 %.1f%% · 物化视图命中率 %.1f%%",
		io.PartitionPruningRate*100, io.FilePruningRate*100, io.CacheHitRate*100, io.MaterializedViewHitRate*100)
	if io.TotalPartitions == 0 {
		rates += "（没有可扫描分区，裁剪率不可解读）"
	}
	if len(io.MaterializedViews) > 0 {
		rates += " · 命中物化视图 " + strings.Join(io.MaterializedViews, "、")
	}
	return rates
}

func buildDemoQueryIOFromScans(scans []QueryScannedTable) QueryIO {
	io := QueryIO{ScannedTables: []QueryScannedTable{}}
	for _, table := range scans {
		io.ScannedTables = append(io.ScannedTables, table)
		io.ScannedPartitions += table.ScannedPartitions
		io.TotalPartitions += table.TotalPartitions
		io.ScannedFiles += table.ScannedFiles
		io.TotalFiles += table.TotalFiles
		io.ScannedBytes += table.ScannedBytes
	}
	io.PartitionPruningRate = QueryPruningRate(int64(io.ScannedPartitions), int64(io.TotalPartitions))
	io.FilePruningRate = QueryPruningRate(int64(io.ScannedFiles), int64(io.TotalFiles))
	return io
}

func buildDemoQueryErrors(now time.Time, spec demoQuerySpec) []QueryError {
	out := make([]QueryError, 0, 2)
	if spec.ErrorCode == "" && spec.CancelReason == "" && spec.TimeoutReason == "" {
		return out
	}
	occurred := demoTime(now, spec.Offset)
	switch spec.Status {
	case QueryStatusFailed:
		out = append(out, QueryError{
			Code:       spec.ErrorCode,
			Message:    spec.ErrorMsg,
			Category:   spec.ErrorCategory,
			Retryable:  spec.Retries > 0,
			OccurredAt: occurred,
			Evidence:   demoQueriesEvidence(fmt.Sprintf("查询错误 · %s", spec.ID)),
		})
	case QueryStatusTimedOut:
		out = append(out, QueryError{
			Code:       spec.ErrorCode,
			Message:    spec.TimeoutReason,
			Category:   "timeout",
			Retryable:  true,
			OccurredAt: occurred,
			Evidence:   demoQueriesEvidence(fmt.Sprintf("查询超时 · %s", spec.ID)),
		})
	case QueryStatusCancelled:
		out = append(out, QueryError{
			Code:       "QUERY_CANCELLED",
			Message:    spec.CancelReason,
			Category:   "cancelled",
			Retryable:  false,
			OccurredAt: occurred,
			Evidence:   demoQueriesEvidence(fmt.Sprintf("查询取消 · %s", spec.ID)),
		})
	}
	return out
}

// buildDemoQueryRetries 生成 Attempt 记录：只有 spec.Retries>0 时才出现失败后重试，
// 并且重试必须写明原因（与控制面运行历史的口径一致）。
// 时间口径：编译完成后开始 Attempt 1；Attempt 1 失败后立即重试，
// 两个 Attempt 的执行耗时之和等于 ExecutionMs，保证与 QueryRun.DurationMs 不矛盾。
func buildDemoQueryRetries(now time.Time, spec demoQuerySpec) []QueryRetry {
	if spec.Status == QueryStatusQueued || spec.Status == QueryStatusCompiling {
		// 排队与编译阶段还没有 Attempt：编译完成后才会进入执行尝试。
		return []QueryRetry{}
	}
	attemptStart := now.Add(spec.Offset).UTC().Add(time.Duration(spec.QueueMs+spec.CompileMs) * time.Millisecond)
	if spec.Retries <= 0 {
		return []QueryRetry{{
			Attempt:    1,
			Status:     spec.Status,
			StartedAt:  cloneRunTime(&attemptStart),
			FinishedAt: finishedQueryAttempt(attemptStart, spec),
			DurationMs: spec.ExecMs,
			ErrorCode:  spec.ErrorCode,
			Evidence:   demoQueriesEvidence(fmt.Sprintf("查询 Attempt · %s · 1", spec.ID)),
		}}
	}
	firstDuration := spec.ExecMs / 3
	secondDuration := spec.ExecMs - firstDuration
	firstFinished := attemptStart.Add(time.Duration(firstDuration) * time.Millisecond)
	retryReason := "Warehouse 启动时 Shuffle 服务未就绪（TRANSIENT_SHUFFLE_UNAVAILABLE），同一 SQL 重试后成功"
	return []QueryRetry{
		{
			Attempt:      1,
			Status:       QueryStatusFailed,
			StartedAt:    cloneRunTime(&attemptStart),
			FinishedAt:   &firstFinished,
			DurationMs:   firstDuration,
			Reason:       retryReason,
			ErrorCode:    "TRANSIENT_SHUFFLE_UNAVAILABLE",
			ErrorMessage: "Shuffle 服务在查询开始 8 秒内未就绪，Attempt 被终止",
			Evidence:     demoQueriesEvidence(fmt.Sprintf("查询 Attempt · %s · 1", spec.ID)),
		},
		{
			Attempt:    2,
			Status:     spec.Status,
			StartedAt:  cloneRunTime(&firstFinished),
			FinishedAt: finishedQueryAttempt(attemptStart, spec),
			DurationMs: secondDuration,
			ErrorCode:  spec.ErrorCode,
			Evidence:   demoQueriesEvidence(fmt.Sprintf("查询 Attempt · %s · 2", spec.ID)),
		},
	}
}

func finishedQueryAttempt(attemptStart time.Time, spec demoQuerySpec) *time.Time {
	if !spec.Status.Terminal() {
		return nil
	}
	finished := attemptStart.Add(time.Duration(spec.ExecMs) * time.Millisecond)
	return &finished
}

// --- 扫描表辅助函数 -------------------------------------------------------

func queryScanOrders(scannedPartitions, totalPartitions, scannedFiles, totalFiles int, scannedBytes int64) QueryScannedTable {
	return QueryScannedTable{
		TableName: "lakeview.ods.fact_orders", AssetID: "orders",
		ScannedPartitions: scannedPartitions, TotalPartitions: totalPartitions,
		ScannedFiles: scannedFiles, TotalFiles: totalFiles, ScannedBytes: scannedBytes,
	}
}

func queryScanPayment(scannedPartitions, totalPartitions, scannedFiles, totalFiles int, scannedBytes int64) QueryScannedTable {
	return QueryScannedTable{
		TableName: "lakeview.dws.payment_wide", AssetID: "payment",
		ScannedPartitions: scannedPartitions, TotalPartitions: totalPartitions,
		ScannedFiles: scannedFiles, TotalFiles: totalFiles, ScannedBytes: scannedBytes,
	}
}

func queryScanEvents(scannedPartitions, totalPartitions, scannedFiles, totalFiles int, scannedBytes int64) QueryScannedTable {
	return QueryScannedTable{
		TableName: "lakeview.dwd.user_events", AssetID: "events",
		ScannedPartitions: scannedPartitions, TotalPartitions: totalPartitions,
		ScannedFiles: scannedFiles, TotalFiles: totalFiles, ScannedBytes: scannedBytes,
	}
}

func queryScanInventory(scannedPartitions, totalPartitions, scannedFiles, totalFiles int, scannedBytes int64) QueryScannedTable {
	return QueryScannedTable{
		TableName: "lakeview.dwd.inventory_snapshot", AssetID: "inventory",
		ScannedPartitions: scannedPartitions, TotalPartitions: totalPartitions,
		ScannedFiles: scannedFiles, TotalFiles: totalFiles, ScannedBytes: scannedBytes,
	}
}

func queryScanCustomer(scannedPartitions, totalPartitions, scannedFiles, totalFiles int, scannedBytes int64) QueryScannedTable {
	return QueryScannedTable{
		TableName: "lakeview.ads.customer_360", AssetID: "customer",
		ScannedPartitions: scannedPartitions, TotalPartitions: totalPartitions,
		ScannedFiles: scannedFiles, TotalFiles: totalFiles, ScannedBytes: scannedBytes,
	}
}

func queryScanGrowthFunnel(scannedPartitions, totalPartitions, scannedFiles, totalFiles int, scannedBytes int64) QueryScannedTable {
	return QueryScannedTable{
		TableName:         "lakeview.growth.dt_growth_funnel_1h",
		ScannedPartitions: scannedPartitions, TotalPartitions: totalPartitions,
		ScannedFiles: scannedFiles, TotalFiles: totalFiles, ScannedBytes: scannedBytes,
	}
}

func queryScanPaymentEvents(scannedPartitions, totalPartitions, scannedFiles, totalFiles int, scannedBytes int64) QueryScannedTable {
	return QueryScannedTable{
		TableName:         "lakeview.ods.payment_events",
		ScannedPartitions: scannedPartitions, TotalPartitions: totalPartitions,
		ScannedFiles: scannedFiles, TotalFiles: totalFiles, ScannedBytes: scannedBytes,
	}
}

func queryScanPaymentView(scannedPartitions, totalPartitions, scannedFiles, totalFiles int, scannedBytes int64) QueryScannedTable {
	return QueryScannedTable{
		TableName:         "lakeview.dws.v_order_payment_daily",
		ScannedPartitions: scannedPartitions, TotalPartitions: totalPartitions,
		ScannedFiles: scannedFiles, TotalFiles: totalFiles, ScannedBytes: scannedBytes,
	}
}

func queryScanFinanceOLAP(scannedPartitions, totalPartitions, scannedFiles, totalFiles int, scannedBytes int64) QueryScannedTable {
	return QueryScannedTable{
		TableName:         "finance.payment_wide_olap",
		ScannedPartitions: scannedPartitions, TotalPartitions: totalPartitions,
		ScannedFiles: scannedFiles, TotalFiles: totalFiles, ScannedBytes: scannedBytes,
	}
}

func queryScanFDW(name string, scannedPartitions, totalPartitions, scannedFiles, totalFiles int, scannedBytes int64) QueryScannedTable {
	return QueryScannedTable{
		TableName:         name,
		ScannedPartitions: scannedPartitions, TotalPartitions: totalPartitions,
		ScannedFiles: scannedFiles, TotalFiles: totalFiles, ScannedBytes: scannedBytes,
	}
}

// --- 阶段与算子模板 -------------------------------------------------------

type demoStageSpec struct {
	id    string
	name  string
	kind  QueryStageType
	pct   int64
	rows  int64
	bytes int64
}

func buildDemoQueryStages(shape demoQueryProfileShape, execMs, rows, bytes int64) []QueryStage {
	stage := func(spec demoStageSpec) QueryStage {
		return QueryStage{
			StageID:    spec.id,
			Name:       spec.name,
			Type:       spec.kind,
			DurationMs: scaledQueryMs(execMs, spec.pct),
			Rows:       spec.rows,
			Bytes:      spec.bytes,
		}
	}
	switch shape {
	case demoProfileScanAggregate:
		return []QueryStage{
			stage(demoStageSpec{"stg-01", "TableScan（Iceberg）", QueryStageScan, 52, rows * 3, bytes}),
			stage(demoStageSpec{"stg-02", "HashAggregate", QueryStageAggregate, 33, rows, bytes / 8}),
			stage(demoStageSpec{"stg-03", "Sort / Output", QueryStageSort, 15, rows, bytes / 20}),
		}
	case demoProfileJoinShuffle:
		return []QueryStage{
			stage(demoStageSpec{"stg-01", "TableScan（payment_wide）", QueryStageScan, 30, rows * 2, bytes * 3 / 4}),
			stage(demoStageSpec{"stg-02", "TableScan（fact_orders）", QueryStageScan, 18, rows * 2, bytes / 4}),
			stage(demoStageSpec{"stg-03", "Shuffle Exchange", QueryStageShuffle, 27, rows * 2, bytes * 3 / 5}),
			stage(demoStageSpec{"stg-04", "HashJoin + Aggregate", QueryStageJoin, 25, rows, bytes / 6}),
		}
	case demoProfileWindowSort:
		return []QueryStage{
			stage(demoStageSpec{"stg-01", "TableScan（user_events）", QueryStageScan, 64, rows * 4, bytes}),
			stage(demoStageSpec{"stg-02", "Window Aggregate", QueryStageWindow, 21, rows * 2, bytes / 5}),
			stage(demoStageSpec{"stg-03", "Sort / Limit", QueryStageSort, 15, rows, bytes / 12}),
		}
	case demoProfileLookup:
		return []QueryStage{
			stage(demoStageSpec{"stg-01", "IndexScan（物化视图）", QueryStageScan, 71, rows * 2, bytes}),
			stage(demoStageSpec{"stg-02", "Filter", QueryStageFilter, 12, rows, bytes / 4}),
			stage(demoStageSpec{"stg-03", "Limit / Output", QueryStageLimit, 17, rows, bytes / 30}),
		}
	case demoProfileWrite:
		return []QueryStage{
			stage(demoStageSpec{"stg-01", "TableScan（user_events）", QueryStageScan, 58, rows * 2, bytes}),
			stage(demoStageSpec{"stg-02", "HashPartition", QueryStageShuffle, 22, rows, bytes / 3}),
			stage(demoStageSpec{"stg-03", "Iceberg Write", QueryStageWrite, 20, rows, bytes / 2}),
		}
	case demoProfileFederated:
		return []QueryStage{
			stage(demoStageSpec{"stg-01", "RemoteScan（FDW）", QueryStageScan, 62, rows * 2, bytes}),
			stage(demoStageSpec{"stg-02", "RemoteExchange", QueryStageExchange, 23, rows, bytes / 4}),
			stage(demoStageSpec{"stg-03", "LocalAggregate", QueryStageAggregate, 15, rows, bytes / 10}),
		}
	default:
		return []QueryStage{}
	}
}

func scaledQueryMs(total int64, pct int64) int64 {
	if total <= 0 || pct <= 0 {
		return 0
	}
	value := total * pct / 100
	if value == 0 {
		return 1
	}
	return value
}

type demoOperatorSpec struct {
	id       string
	name     string
	kind     QueryStageType
	pct      int64
	rowsPct  int64
	bytesPct int64
	children []demoOperatorSpec
}

func buildDemoQueryOperators(shape demoQueryProfileShape, execMs, rows, bytes int64) []QueryOperatorProfile {
	var build func(spec demoOperatorSpec) QueryOperatorProfile
	build = func(spec demoOperatorSpec) QueryOperatorProfile {
		children := make([]QueryOperatorProfile, 0, len(spec.children))
		for _, child := range spec.children {
			children = append(children, build(child))
		}
		return QueryOperatorProfile{
			NodeID:      spec.id,
			Name:        spec.name,
			Type:        spec.kind,
			DurationMs:  scaledQueryMs(execMs, spec.pct),
			Rows:        rows * spec.rowsPct / 100,
			OutputBytes: bytes * spec.bytesPct / 100,
			Children:    children,
		}
	}
	var specs []demoOperatorSpec
	switch shape {
	case demoProfileScanAggregate:
		specs = []demoOperatorSpec{{
			id: "op-01", name: "Output", kind: QueryStageLimit, pct: 4,
			children: []demoOperatorSpec{{
				id: "op-02", name: "HashAggregate", kind: QueryStageAggregate, pct: 34, rowsPct: 100, bytesPct: 8,
				children: []demoOperatorSpec{{
					id: "op-03", name: "TableScan（Iceberg）", kind: QueryStageScan, pct: 62, rowsPct: 300, bytesPct: 100,
				}},
			}},
		}}
	case demoProfileJoinShuffle:
		specs = []demoOperatorSpec{{
			id: "op-01", name: "Output", kind: QueryStageLimit, pct: 3,
			children: []demoOperatorSpec{{
				id: "op-02", name: "HashJoin", kind: QueryStageJoin, pct: 21, rowsPct: 100, bytesPct: 6,
				children: []demoOperatorSpec{
					{id: "op-03", name: "TableScan（payment_wide）", kind: QueryStageScan, pct: 44, rowsPct: 200, bytesPct: 75},
					{
						id: "op-04", name: "HashAggregate", kind: QueryStageAggregate, pct: 12, rowsPct: 200, bytesPct: 10,
						children: []demoOperatorSpec{
							{id: "op-05", name: "TableScan（fact_orders）", kind: QueryStageScan, pct: 20, rowsPct: 200, bytesPct: 25},
						},
					},
				},
			}},
		}}
	case demoProfileWindowSort:
		specs = []demoOperatorSpec{{
			id: "op-01", name: "Output", kind: QueryStageLimit, pct: 2,
			children: []demoOperatorSpec{{
				id: "op-02", name: "Sort", kind: QueryStageSort, pct: 13, rowsPct: 100, bytesPct: 5,
				children: []demoOperatorSpec{{
					id: "op-03", name: "Window", kind: QueryStageWindow, pct: 19, rowsPct: 200, bytesPct: 20,
					children: []demoOperatorSpec{{
						id: "op-04", name: "TableScan（user_events）", kind: QueryStageScan, pct: 66, rowsPct: 400, bytesPct: 100,
					}},
				}},
			}},
		}}
	case demoProfileLookup:
		specs = []demoOperatorSpec{{
			id: "op-01", name: "Output", kind: QueryStageLimit, pct: 5,
			children: []demoOperatorSpec{{
				id: "op-02", name: "Limit", kind: QueryStageLimit, pct: 8, rowsPct: 100, bytesPct: 3,
				children: []demoOperatorSpec{{
					id: "op-03", name: "IndexScan（物化视图）", kind: QueryStageScan, pct: 87, rowsPct: 200, bytesPct: 100,
				}},
			}},
		}}
	case demoProfileWrite:
		specs = []demoOperatorSpec{{
			id: "op-01", name: "Output", kind: QueryStageWrite, pct: 3,
			children: []demoOperatorSpec{{
				id: "op-02", name: "IcebergWrite", kind: QueryStageWrite, pct: 11, rowsPct: 100, bytesPct: 50,
				children: []demoOperatorSpec{{
					id: "op-03", name: "HashPartition", kind: QueryStageShuffle, pct: 16, rowsPct: 100, bytesPct: 33,
					children: []demoOperatorSpec{{
						id: "op-04", name: "TableScan（user_events）", kind: QueryStageScan, pct: 70, rowsPct: 200, bytesPct: 100,
					}},
				}},
			}},
		}}
	case demoProfileFederated:
		specs = []demoOperatorSpec{{
			id: "op-01", name: "Output", kind: QueryStageLimit, pct: 6,
			children: []demoOperatorSpec{{
				id: "op-02", name: "RemoteExchange", kind: QueryStageExchange, pct: 24, rowsPct: 100, bytesPct: 25,
				children: []demoOperatorSpec{{
					id: "op-03", name: "RemoteScan（FDW）", kind: QueryStageScan, pct: 70, rowsPct: 200, bytesPct: 100,
				}},
			}},
		}}
	default:
		return []QueryOperatorProfile{}
	}
	out := make([]QueryOperatorProfile, 0, len(specs))
	for _, spec := range specs {
		out = append(out, build(spec))
	}
	return out
}

func buildDemoQueryProfile(shape demoQueryProfileShape, execMs, rows, bytes int64) ([]QueryStage, []QueryOperatorProfile) {
	return buildDemoQueryStages(shape, execMs, rows, bytes), buildDemoQueryOperators(shape, execMs, rows, bytes)
}

// demoQuerySpecs 返回全部演示查询；SQL 变体只改字面量，因此同组会落在同一个指纹。
func demoQuerySpecs() []demoQuerySpec {
	const (
		ordersDailySQL = `SELECT warehouse_id, COUNT(*) AS order_count, SUM(payload.total_amount) AS gmv
FROM lakeview.ods.fact_orders
WHERE event_time >= CURRENT_TIMESTAMP - INTERVAL '%s' DAY
GROUP BY warehouse_id
ORDER BY gmv DESC`
		growthFunnelSQL = `INSERT INTO lakeview.growth.dt_growth_funnel_1h
SELECT user_id, event_id, event_time, page_url,
       properties['utm_source'] AS utm_source,
       properties['experiment'] AS experiment
FROM lakeview.dwd.user_events
WHERE event_time >= CURRENT_TIMESTAMP - INTERVAL '%s' HOUR`
		inventorySQL = `SELECT sku_id, warehouse_id, on_hand - reserved AS available
FROM lakeview.dwd.inventory_snapshot
WHERE warehouse_id = %s
  AND on_hand - reserved < %s
ORDER BY available ASC
LIMIT %s`
		paymentReconcileSQL = `SELECT p.payment_id, o.order_id, p.settled_at, p.amount, p.currency, p.channel
FROM lakeview.dws.payment_wide p
JOIN lakeview.ods.fact_orders o ON o.order_id = p.order_id
WHERE p.settled_at >= TIMESTAMP '%s'
  AND o.event_time >= TIMESTAMP '%s'`
		customerLookbackSQL = `SELECT customer_id, membership_tier, lifetime_value
FROM lakeview.ads.customer_360
WHERE last_seen_at >= CURRENT_DATE - INTERVAL '%s' DAY
ORDER BY lifetime_value DESC
LIMIT %s`
		financeSettlementSQL = `SELECT channel, currency, COUNT(*) AS payments, SUM(amount) AS settled_amount
FROM finance.payment_wide_olap
WHERE settled_at >= DATE_TRUNC('day', CURRENT_TIMESTAMP - INTERVAL '%s' DAY)
GROUP BY channel, currency`
		paymentMaterializeSQL = `INSERT INTO lakeview.dws.payment_wide
SELECT p.payment_id, d.order_id, p.settled_at, p.amount, p.currency, p.channel
FROM lakeview.ods.payment_events p
JOIN lakeview.dws.v_order_payment_daily d ON d.order_id = p.order_id
WHERE p.settled_at >= TIMESTAMP '%s'`
	)
	fmtSQL := func(template string, args ...any) string {
		return fmt.Sprintf(template, args...)
	}
	return []demoQuerySpec{
		// --- 指纹组 1：orders daily GMV（6 次，最近明显变慢） -----------------
		{
			ID: "q-orders-daily-1126", SQL: fmtSQL(ordersDailySQL, "1"), Status: QueryStatusSucceeded,
			User: "wang.lei", Role: "bi_developer", App: QuerySourceAppBI, AppName: "Tableau Desktop · 交易分析",
			Database: "lakeview", Schema: "ods", Warehouse: "wh-bi-small",
			Offset: -6*24*time.Hour - 4*time.Hour, QueueMs: 120, CompileMs: 180, ExecMs: 8100,
			Rows: 12, BytesOut: 4_214, Scans: []QueryScannedTable{queryScanOrders(6, 24, 210, 2400, 18<<30)},
			CacheHit: 0.35, ShuffleBytes: 42_000_000, NetworkBytes: 18_000_000, PeakMemoryMiB: 3_072, CPUTimeMs: 48_000, Concurrency: 4,
			Profile: demoProfileScanAggregate,
		},
		{
			ID: "q-orders-daily-1127", SQL: fmtSQL(ordersDailySQL, "2"), Status: QueryStatusSucceeded,
			User: "wang.lei", Role: "bi_developer", App: QuerySourceAppBI, AppName: "Tableau Desktop · 交易分析",
			Database: "lakeview", Schema: "ods", Warehouse: "wh-bi-small",
			Offset: -5*24*time.Hour - 3*time.Hour, QueueMs: 110, CompileMs: 190, ExecMs: 8300,
			Rows: 12, BytesOut: 4_198, Scans: []QueryScannedTable{queryScanOrders(7, 24, 240, 2400, 19<<30)},
			CacheHit: 0.31, ShuffleBytes: 44_000_000, NetworkBytes: 19_000_000, PeakMemoryMiB: 3_120, CPUTimeMs: 49_000, Concurrency: 4,
			Profile: demoProfileScanAggregate,
		},
		{
			ID: "q-orders-daily-1128", SQL: fmtSQL(ordersDailySQL, "3"), Status: QueryStatusSucceeded,
			User: "wang.lei", Role: "bi_developer", App: QuerySourceAppBI, AppName: "Tableau Desktop · 交易分析",
			Database: "lakeview", Schema: "ods", Warehouse: "wh-bi-small",
			Offset: -4*24*time.Hour - 2*time.Hour, QueueMs: 100, CompileMs: 180, ExecMs: 7920,
			Rows: 12, BytesOut: 4_236, Scans: []QueryScannedTable{queryScanOrders(6, 24, 220, 2400, 18<<30)},
			CacheHit: 0.33, ShuffleBytes: 41_000_000, NetworkBytes: 17_500_000, PeakMemoryMiB: 3_040, CPUTimeMs: 47_500, Concurrency: 4,
			Profile: demoProfileScanAggregate,
		},
		{
			ID: "q-orders-daily-1202", SQL: fmtSQL(ordersDailySQL, "7"), Status: QueryStatusSucceeded,
			User: "li.na", Role: "analyst", App: QuerySourceAppBI, AppName: "Superset · 增长分析",
			Database: "lakeview", Schema: "ods", Warehouse: "wh-bi-small",
			Offset: -26 * time.Hour, QueueMs: 180, CompileMs: 220, ExecMs: 20600,
			Rows: 12, BytesOut: 4_402, Scans: []QueryScannedTable{queryScanOrders(18, 24, 620, 2400, 34<<30)},
			CacheHit: 0.08, ShuffleBytes: 108_000_000, NetworkBytes: 47_000_000, PeakMemoryMiB: 3_584, CPUTimeMs: 121_000, Concurrency: 4,
			Profile:   demoProfileScanAggregate,
			StageNote: "扫描分区数从 6 增至 18：分区裁剪失效，耗时随之上升",
		},
		{
			ID: "q-orders-daily-1203-a", SQL: fmtSQL(ordersDailySQL, "14"), Status: QueryStatusSucceeded,
			User: "wang.lei", Role: "bi_developer", App: QuerySourceAppBI, AppName: "Tableau Desktop · 交易分析",
			Database: "lakeview", Schema: "ods", Warehouse: "wh-bi-small",
			Offset: -5 * time.Hour, QueueMs: 150, CompileMs: 210, ExecMs: 22040,
			Rows: 12, BytesOut: 4_511, Scans: []QueryScannedTable{queryScanOrders(21, 24, 700, 2400, 41<<30)},
			CacheHit: 0.04, ShuffleBytes: 128_000_000, NetworkBytes: 58_000_000, PeakMemoryMiB: 3_712, CPUTimeMs: 138_000, Concurrency: 4,
			Profile: demoProfileScanAggregate,
		},
		{
			ID: "q-orders-daily", SQL: fmtSQL(ordersDailySQL, "30"), Status: QueryStatusSucceeded,
			User: "wang.lei", Role: "bi_developer", App: QuerySourceAppBI, AppName: "Tableau Desktop · 交易分析",
			Database: "lakeview", Schema: "ods", Warehouse: "wh-bi-small",
			Offset: -35 * time.Minute, QueueMs: 90, CompileMs: 140, ExecMs: 21570,
			Rows: 12, BytesOut: 4_488, Scans: []QueryScannedTable{queryScanOrders(20, 24, 680, 2400, 42<<30)},
			CacheHit: 0.03, ShuffleBytes: 124_000_000, NetworkBytes: 56_000_000, PeakMemoryMiB: 3_680, CPUTimeMs: 132_000, Concurrency: 4,
			Profile:   demoProfileScanAggregate,
			StageNote: "最近一次执行：扫描 20/24 个分区，分区裁剪率仅 16.7%",
		},

		// --- 指纹组 2：growth funnel 小时构建（3 次，稳定） -------------------
		{
			ID: "q-growth-funnel-1202", SQL: fmtSQL(growthFunnelSQL, "1"), Status: QueryStatusSucceeded,
			User: "svc_etl", Role: "service_account", App: QuerySourceAppAPI, AppName: "Python SDK · 调度器",
			Database: "lakeview", Schema: "growth", Warehouse: "wh-etl-medium",
			Offset: -30 * time.Hour, QueueMs: 60, CompileMs: 140, ExecMs: 5000,
			Rows: 6_120_400, BytesOut: 3_561_000_000, Scans: []QueryScannedTable{queryScanEvents(2, 24, 60, 4800, 8<<30)},
			CacheHit: 0.22, ShuffleBytes: 1_240_000_000, NetworkBytes: 640_000_000, PeakMemoryMiB: 8_192, CPUTimeMs: 186_000, Concurrency: 8,
			Profile: demoProfileWrite,
		},
		{
			ID: "q-growth-funnel-1203", SQL: fmtSQL(growthFunnelSQL, "2"), Status: QueryStatusSucceeded,
			User: "svc_etl", Role: "service_account", App: QuerySourceAppAPI, AppName: "Python SDK · 调度器",
			Database: "lakeview", Schema: "growth", Warehouse: "wh-etl-medium",
			Offset: -12 * time.Hour, QueueMs: 70, CompileMs: 130, ExecMs: 5200,
			Rows: 5_984_200, BytesOut: 3_482_000_000, Scans: []QueryScannedTable{queryScanEvents(2, 24, 64, 4800, 8<<30)},
			CacheHit: 0.24, ShuffleBytes: 1_280_000_000, NetworkBytes: 660_000_000, PeakMemoryMiB: 8_320, CPUTimeMs: 191_000, Concurrency: 8,
			Profile: demoProfileWrite,
		},
		{
			ID: "q-growth-funnel", SQL: fmtSQL(growthFunnelSQL, "3"), Status: QueryStatusSucceeded,
			User: "svc_etl", Role: "service_account", App: QuerySourceAppAPI, AppName: "Python SDK · 调度器",
			Database: "lakeview", Schema: "growth", Warehouse: "wh-etl-medium",
			Offset: -90 * time.Second, QueueMs: 50, CompileMs: 140, ExecMs: 4910,
			Rows: 6_084_900, BytesOut: 3_540_000_000, Scans: []QueryScannedTable{queryScanEvents(2, 24, 62, 4800, 8<<30)},
			CacheHit: 0.25, ShuffleBytes: 1_260_000_000, NetworkBytes: 645_000_000, PeakMemoryMiB: 8_192, CPUTimeMs: 188_000, Concurrency: 8,
			Profile: demoProfileWrite,
		},

		// --- 指纹组 3：inventory availability（4 次，稳定，命中物化视图） ------
		{
			ID: "q-inventory-availability-1129", SQL: fmtSQL(inventorySQL, "17", "10", "200"), Status: QueryStatusSucceeded,
			User: "li.na", Role: "analyst", App: QuerySourceAppBI, AppName: "Superset · 供应链",
			Database: "lakeview", Schema: "dwd", Warehouse: "wh-bi-small",
			Offset: -4 * 24 * time.Hour, QueueMs: 40, CompileMs: 70, ExecMs: 1070,
			Rows: 342, BytesOut: 84_200, Scans: []QueryScannedTable{queryScanInventory(1, 32, 12, 640, 460_000_000)},
			CacheHit: 0.92, MVHit: 1, MVs: []string{"mv_inventory_available"},
			ShuffleBytes: 2_400_000, NetworkBytes: 1_200_000, PeakMemoryMiB: 512, CPUTimeMs: 6_400, Concurrency: 2,
			Profile: demoProfileLookup,
		},
		{
			ID: "q-inventory-availability-1201", SQL: fmtSQL(inventorySQL, "23", "20", "500"), Status: QueryStatusSucceeded,
			User: "li.na", Role: "analyst", App: QuerySourceAppBI, AppName: "Superset · 供应链",
			Database: "lakeview", Schema: "dwd", Warehouse: "wh-bi-small",
			Offset: -2 * 24 * time.Hour, QueueMs: 40, CompileMs: 80, ExecMs: 1120,
			Rows: 388, BytesOut: 96_400, Scans: []QueryScannedTable{queryScanInventory(1, 32, 14, 640, 480_000_000)},
			CacheHit: 0.9, MVHit: 1, MVs: []string{"mv_inventory_available"},
			ShuffleBytes: 2_600_000, NetworkBytes: 1_300_000, PeakMemoryMiB: 512, CPUTimeMs: 6_800, Concurrency: 2,
			Profile: demoProfileLookup,
		},
		{
			ID: "q-inventory-availability-1202", SQL: fmtSQL(inventorySQL, "41", "10", "200"), Status: QueryStatusSucceeded,
			User: "li.na", Role: "analyst", App: QuerySourceAppBI, AppName: "Superset · 供应链",
			Database: "lakeview", Schema: "dwd", Warehouse: "wh-bi-small",
			Offset: -26 * time.Hour, QueueMs: 50, CompileMs: 70, ExecMs: 1090,
			Rows: 356, BytesOut: 88_600, Scans: []QueryScannedTable{queryScanInventory(1, 32, 13, 640, 470_000_000)},
			CacheHit: 0.88, MVHit: 1, MVs: []string{"mv_inventory_available"},
			ShuffleBytes: 2_500_000, NetworkBytes: 1_250_000, PeakMemoryMiB: 512, CPUTimeMs: 6_600, Concurrency: 2,
			Profile: demoProfileLookup,
		},
		{
			ID: "q-inventory-availability", SQL: fmtSQL(inventorySQL, "17", "10", "200"), Status: QueryStatusSucceeded,
			User: "li.na", Role: "analyst", App: QuerySourceAppBI, AppName: "Superset · 供应链",
			Database: "lakeview", Schema: "dwd", Warehouse: "wh-bi-small",
			Offset: -8 * time.Minute, QueueMs: 40, CompileMs: 70, ExecMs: 1080,
			Rows: 341, BytesOut: 83_900, Scans: []QueryScannedTable{queryScanInventory(1, 32, 12, 640, 450_000_000)},
			CacheHit: 0.94, MVHit: 1, MVs: []string{"mv_inventory_available"},
			ShuffleBytes: 2_400_000, NetworkBytes: 1_200_000, PeakMemoryMiB: 512, CPUTimeMs: 6_400, Concurrency: 2,
			Profile: demoProfileLookup,
		},

		// --- 指纹组 4：payment reconcile（4 次，含失败、超时与重试） -----------
		{
			ID: "q-payment-reconcile-1129", SQL: fmtSQL(paymentReconcileSQL, "2026-11-28 00:00:00", "2026-11-27 00:00:00"), Status: QueryStatusSucceeded,
			User: "zhao.min", Role: "finance_analyst", App: QuerySourceAppSQLEditor, AppName: "LakeView SQL 编辑器",
			Database: "finance", Schema: "mart", Warehouse: "wh-finance-small",
			Offset: -4 * 24 * time.Hour, QueueMs: 300, CompileMs: 500, ExecMs: 73200,
			Rows: 1_182_400, BytesOut: 1_842_000_000,
			Scans: []QueryScannedTable{
				queryScanPayment(20, 48, 480, 5200, 96<<30),
				queryScanOrders(12, 24, 300, 2400, 22<<30),
			},
			CacheHit: 0.11, MVHit: 0.4, MVs: []string{"mv_payment_settled_daily"},
			ShuffleBytes: 184_000_000_000, NetworkBytes: 96_000_000_000, PeakMemoryMiB: 32_768, CPUTimeMs: 428_000, Concurrency: 12,
			Profile: demoProfileJoinShuffle,
		},
		{
			ID: "q-payment-reconcile-1201", SQL: fmtSQL(paymentReconcileSQL, "2026-11-30 00:00:00", "2026-11-29 00:00:00"), Status: QueryStatusFailed,
			User: "zhao.min", Role: "finance_analyst", App: QuerySourceAppSQLEditor, AppName: "LakeView SQL 编辑器",
			Database: "finance", Schema: "mart", Warehouse: "wh-finance-small",
			Offset: -26 * time.Hour, QueueMs: 320, CompileMs: 480, ExecMs: 30200,
			Rows: 0, BytesOut: 0,
			Scans: []QueryScannedTable{
				queryScanPayment(26, 48, 540, 5200, 112<<30),
				queryScanOrders(14, 24, 340, 2400, 26<<30),
			},
			ErrorCode: "STARROCKS_STATS_STALE", ErrorCategory: "execution",
			ErrorMsg:     "宽表 finance.payment_wide_olap 统计信息过期，覆盖写入被拒绝",
			ShuffleBytes: 120_000_000_000, NetworkBytes: 64_000_000_000, PeakMemoryMiB: 28_672, CPUTimeMs: 264_000, Concurrency: 12,
			Profile:   demoProfileJoinShuffle,
			StageNote: "HashJoin + Aggregate 阶段被远端统计信息校验拒绝，查询在此终止",
		},
		{
			ID: "q-payment-reconcile-1202", SQL: fmtSQL(paymentReconcileSQL, "2026-12-01 00:00:00", "2026-11-30 00:00:00"), Status: QueryStatusTimedOut,
			User: "zhao.min", Role: "finance_analyst", App: QuerySourceAppSQLEditor, AppName: "LakeView SQL 编辑器",
			Database: "finance", Schema: "mart", Warehouse: "wh-finance-small",
			Offset: -48 * time.Hour, QueueMs: 400, CompileMs: 600, ExecMs: 119000,
			Rows: 0, BytesOut: 0,
			Scans: []QueryScannedTable{
				queryScanPayment(46, 48, 5000, 5200, 268<<30),
				queryScanOrders(24, 24, 2400, 2400, 112<<30),
			},
			ErrorCode: "QUERY_TIMEOUT", ErrorCategory: "timeout",
			TimeoutReason: "超过 120 秒 statement timeout：扫描 46/48 个分区仍未完成 Join",
			ShuffleBytes:  412_000_000_000, NetworkBytes: 208_000_000_000, PeakMemoryMiB: 48_128, CPUTimeMs: 1_428_000, Concurrency: 12,
			Profile:   demoProfileJoinShuffle,
			StageNote: "Shuffle Exchange 阶段在 120 秒超时阈值处被终止",
		},
		{
			ID: "q-payment-reconcile", SQL: fmtSQL(paymentReconcileSQL, "2026-12-02 00:00:00", "2026-12-01 00:00:00"), Status: QueryStatusSucceeded,
			User: "zhao.min", Role: "finance_analyst", App: QuerySourceAppSQLEditor, AppName: "LakeView SQL 编辑器",
			Database: "finance", Schema: "mart", Warehouse: "wh-finance-small",
			Offset: -42 * time.Minute, QueueMs: 400, CompileMs: 600, ExecMs: 95000,
			Rows: 1_284_000, BytesOut: 1_984_000_000,
			Scans: []QueryScannedTable{
				queryScanPayment(28, 48, 640, 5200, 128<<30),
				queryScanOrders(16, 24, 380, 2400, 31<<30),
			},
			Retries:  1,
			CacheHit: 0.09, MVHit: 0.35, MVs: []string{"mv_payment_settled_daily"},
			ShuffleBytes: 226_000_000_000, NetworkBytes: 118_000_000_000, PeakMemoryMiB: 36_864, CPUTimeMs: 612_000, Concurrency: 12,
			Profile:   demoProfileJoinShuffle,
			StageNote: "第二次 Attempt 成功：Shuffle 服务就绪后 Join 阶段耗时 23.8 秒",
		},

		// --- 指纹组 5：customer 360 lookback（2 次，样本不足） -----------------
		{
			ID: "q-customer-360-lookback-1201", SQL: fmtSQL(customerLookbackSQL, "30", "200"), Status: QueryStatusSucceeded,
			User: "li.na", Role: "analyst", App: QuerySourceAppBI, AppName: "Tableau Desktop · 客户运营",
			Database: "lakeview", Schema: "ads", Warehouse: "wh-bi-small",
			Offset: -2 * 24 * time.Hour, QueueMs: 60, CompileMs: 90, ExecMs: 2950,
			Rows: 200, BytesOut: 128_400, Scans: []QueryScannedTable{queryScanCustomer(8, 16, 96, 420, 3_435_000_000)},
			CacheHit: 0.55, ShuffleBytes: 8_400_000, NetworkBytes: 4_200_000, PeakMemoryMiB: 1_024, CPUTimeMs: 18_200, Concurrency: 2,
			Profile: demoProfileScanAggregate,
		},
		{
			ID: "q-customer-360-lookback", SQL: fmtSQL(customerLookbackSQL, "60", "500"), Status: QueryStatusSucceeded,
			User: "li.na", Role: "analyst", App: QuerySourceAppBI, AppName: "Tableau Desktop · 客户运营",
			Database: "lakeview", Schema: "ads", Warehouse: "wh-bi-small",
			Offset: -20 * time.Hour, QueueMs: 70, CompileMs: 100, ExecMs: 3230,
			Rows: 500, BytesOut: 301_200, Scans: []QueryScannedTable{queryScanCustomer(12, 16, 132, 420, 4_120_000_000)},
			CacheHit: 0.51, ShuffleBytes: 9_200_000, NetworkBytes: 4_600_000, PeakMemoryMiB: 1_024, CPUTimeMs: 19_600, Concurrency: 2,
			Profile: demoProfileScanAggregate,
		},

		// --- 指纹组 6：finance settlement report（2 次，样本不足） --------------
		{
			ID: "q-finance-settlement-report-1202", SQL: fmtSQL(financeSettlementSQL, "1"), Status: QueryStatusSucceeded,
			User: "zhao.min", Role: "finance_analyst", App: QuerySourceAppBI, AppName: "Power BI · 财务分析",
			Database: "finance", Schema: "mart", Warehouse: "wh-finance-small",
			Offset: -28 * time.Hour, QueueMs: 80, CompileMs: 140, ExecMs: 6180,
			Rows: 18, BytesOut: 2_840, Scans: []QueryScannedTable{queryScanFinanceOLAP(24, 168, 210, 4400, 9<<30)},
			CacheHit: 0.62, MVHit: 0.85, MVs: []string{"mv_settlement_daily"},
			ShuffleBytes: 18_000_000, NetworkBytes: 8_400_000, PeakMemoryMiB: 2_048, CPUTimeMs: 34_200, Concurrency: 4,
			Profile: demoProfileScanAggregate,
		},
		{
			ID: "q-finance-settlement-report", SQL: fmtSQL(financeSettlementSQL, "2"), Status: QueryStatusSucceeded,
			User: "zhao.min", Role: "finance_analyst", App: QuerySourceAppBI, AppName: "Power BI · 财务分析",
			Database: "finance", Schema: "mart", Warehouse: "wh-finance-small",
			Offset: -30 * time.Minute, QueueMs: 90, CompileMs: 150, ExecMs: 7660,
			Rows: 18, BytesOut: 2_910, Scans: []QueryScannedTable{queryScanFinanceOLAP(26, 168, 240, 4400, 10<<30)},
			CacheHit: 0.58, MVHit: 0.8, MVs: []string{"mv_settlement_daily"},
			ShuffleBytes: 20_000_000, NetworkBytes: 9_200_000, PeakMemoryMiB: 2_048, CPUTimeMs: 37_800, Concurrency: 4,
			Profile: demoProfileScanAggregate,
		},

		// --- 指纹组 7：payment materialize（2 次，样本不足） -------------------
		{
			ID: "q-payment-materialize-1130", SQL: fmtSQL(paymentMaterializeSQL, "2026-11-29 00:00:00"), Status: QueryStatusSucceeded,
			User: "svc_etl", Role: "service_account", App: QuerySourceAppAPI, AppName: "Airflow · 定时物化",
			Database: "lakeview", Schema: "dws", Warehouse: "wh-etl-medium",
			Offset: -3 * 24 * time.Hour, QueueMs: 200, CompileMs: 320, ExecMs: 41480,
			Rows: 1_120_400, BytesOut: 1_642_000_000,
			Scans: []QueryScannedTable{
				queryScanPaymentEvents(18, 48, 220, 1800, 12<<30),
				queryScanPaymentView(18, 48, 260, 1200, 9<<30),
			},
			CacheHit: 0.18, ShuffleBytes: 42_000_000_000, NetworkBytes: 22_000_000_000, PeakMemoryMiB: 18_432, CPUTimeMs: 186_000, Concurrency: 8,
			Profile: demoProfileJoinShuffle,
		},
		{
			ID: "q-payment-materialize", SQL: fmtSQL(paymentMaterializeSQL, "2026-12-02 00:00:00"), Status: QueryStatusSucceeded,
			User: "svc_etl", Role: "service_account", App: QuerySourceAppAPI, AppName: "Airflow · 定时物化",
			Database: "lakeview", Schema: "dws", Warehouse: "wh-etl-medium",
			Offset: -25 * time.Minute, QueueMs: 210, CompileMs: 330, ExecMs: 45460,
			Rows: 1_184_200, BytesOut: 1_742_000_000,
			Scans: []QueryScannedTable{
				queryScanPaymentEvents(20, 48, 240, 1800, 13<<30),
				queryScanPaymentView(19, 48, 270, 1200, 10<<30),
			},
			CacheHit: 0.16, ShuffleBytes: 45_000_000_000, NetworkBytes: 23_500_000_000, PeakMemoryMiB: 18_944, CPUTimeMs: 192_000, Concurrency: 8,
			Profile: demoProfileJoinShuffle,
		},

		// --- 单独指纹：与血缘 producerId 对齐的其它查询 -----------------------
		{
			ID: "q-orders-region-tableau", SQL: `SELECT warehouse_id AS region, SUM(payload.total_amount) AS revenue
FROM lakeview.ods.fact_orders
WHERE event_time >= CURRENT_TIMESTAMP - INTERVAL '30' DAY
GROUP BY warehouse_id`, Status: QueryStatusSucceeded,
			User: "wang.lei", Role: "bi_developer", App: QuerySourceAppBI, AppName: "Tableau Desktop · 区域收入",
			Database: "lakeview", Schema: "ods", Warehouse: "wh-serverless-scan",
			Offset: -90 * time.Minute, QueueMs: 60, CompileMs: 240, ExecMs: 12300,
			Rows: 32, BytesOut: 6_420, Scans: []QueryScannedTable{queryScanOrders(14, 24, 420, 2400, 26<<30)},
			ShuffleBytes: 64_000_000, NetworkBytes: 28_000_000, PeakMemoryMiB: 4_096, CPUTimeMs: 74_000, Concurrency: 6,
			Profile: demoProfileScanAggregate,
		},
		{
			ID: "q-growth-funnel-dashboard", SQL: `SELECT experiment, utm_source, COUNT(DISTINCT user_id) AS users,
       SUM(CASE WHEN page_url LIKE '%/cart%' THEN 1 ELSE 0 END) AS cart_events
FROM lakeview.growth.dt_growth_funnel_1h
GROUP BY experiment, utm_source`, Status: QueryStatusSucceeded,
			User: "li.na", Role: "analyst", App: QuerySourceAppBI, AppName: "Superset · 增长分析",
			Database: "lakeview", Schema: "growth", Warehouse: "wh-bi-small",
			Offset: -2 * time.Minute, QueueMs: 20, CompileMs: 80, ExecMs: 2000,
			Rows: 148, BytesOut: 42_000, Scans: []QueryScannedTable{queryScanGrowthFunnel(2, 168, 40, 2100, 2_147_000_000)},
			CacheHit: 0.71, MVHit: 1, MVs: []string{"mv_growth_funnel_1h"},
			ShuffleBytes: 18_000_000, NetworkBytes: 8_400_000, PeakMemoryMiB: 1_536, CPUTimeMs: 12_400, Concurrency: 4,
			Profile: demoProfileLookup,
		},
		{
			ID: "q-churn-training", SQL: `SELECT user_id,
       AVG(CASE WHEN page_url LIKE '%/checkout%' THEN 1 ELSE 0 END) AS checkout_rate,
       COUNT(DISTINCT event_time) AS active_minutes
FROM lakeview.growth.dt_growth_funnel_1h
GROUP BY user_id`, Status: QueryStatusSucceeded,
			User: "svc_etl", Role: "service_account", App: QuerySourceAppAPI, AppName: "Python SDK · 模型训练",
			Database: "lakeview", Schema: "growth", Warehouse: "wh-analytics-large",
			Offset: -6 * time.Hour, QueueMs: 1_200, CompileMs: 1_800, ExecMs: 181000,
			Rows: 8_426_000, BytesOut: 12_840_000_000,
			Scans: []QueryScannedTable{
				queryScanGrowthFunnel(24, 168, 320, 2100, 18<<30),
				queryScanCustomer(16, 16, 420, 420, 18<<30),
			},
			CacheHit: 0.05, ShuffleBytes: 128_000_000_000, NetworkBytes: 62_000_000_000, PeakMemoryMiB: 52_224, CPUTimeMs: 2_864_000, Concurrency: 24,
			Profile: demoProfileWindowSort,
		},
		{
			ID: "q-utm-feature", SQL: `SELECT user_id, utm_source, experiment
FROM lakeview.growth.dt_growth_funnel_1h
WHERE utm_source IS NOT NULL`, Status: QueryStatusSucceeded,
			User: "svc_etl", Role: "service_account", App: QuerySourceAppAPI, AppName: "Python SDK · 特征计算",
			Database: "lakeview", Schema: "growth", Warehouse: "wh-analytics-large",
			Offset: -3 * time.Hour, QueueMs: 80, CompileMs: 180, ExecMs: 8940,
			Rows: 4_218_400, BytesOut: 2_184_000_000, Scans: []QueryScannedTable{queryScanGrowthFunnel(6, 168, 120, 2100, 6<<30)},
			CacheHit: 0.12, ShuffleBytes: 24_000_000_000, NetworkBytes: 12_000_000_000, PeakMemoryMiB: 12_288, CPUTimeMs: 142_000, Concurrency: 12,
			Profile: demoProfileScanAggregate,
		},
		{
			ID: "q-growth-agent-tool", SQL: `SELECT user_id, experiment, COUNT(*) AS events
FROM lakeview.growth.dt_growth_funnel_1h
WHERE event_time >= CURRENT_TIMESTAMP - INTERVAL '1' HOUR
GROUP BY user_id, experiment`, Status: QueryStatusSucceeded,
			User: "svc_etl", Role: "service_account", App: QuerySourceAppAPI, AppName: "Agent 工具调用 · 增长助手",
			Database: "lakeview", Schema: "growth", Warehouse: "wh-bi-small",
			Offset: -10 * time.Minute, QueueMs: 20, CompileMs: 60, ExecMs: 1320,
			Rows: 2_840, BytesOut: 284_000, Scans: []QueryScannedTable{queryScanGrowthFunnel(1, 168, 20, 2100, 1<<30)},
			CacheHit: 0.66, MVHit: 1, MVs: []string{"mv_growth_funnel_1h"},
			ShuffleBytes: 12_000_000, NetworkBytes: 5_200_000, PeakMemoryMiB: 1_024, CPUTimeMs: 8_400, Concurrency: 2,
			Profile: demoProfileLookup,
		},
		{
			ID: "q-event-funnel-daily", SQL: `SELECT page_url, COUNT(*) AS views, COUNT(DISTINCT user_id) AS users
FROM lakeview.dwd.user_events
WHERE event_time >= CURRENT_TIMESTAMP - INTERVAL '1' DAY
GROUP BY page_url
ORDER BY views DESC
LIMIT 500`, Status: QueryStatusSucceeded,
			User: "li.na", Role: "analyst", App: QuerySourceAppBI, AppName: "Superset · 增长分析",
			Database: "lakeview", Schema: "dwd", Warehouse: "wh-bi-small",
			Offset: -8 * time.Hour, QueueMs: 90, CompileMs: 120, ExecMs: 4590,
			Rows: 500, BytesOut: 268_000, Scans: []QueryScannedTable{queryScanEvents(6, 24, 180, 4800, 5<<30)},
			CacheHit: 0.28, ShuffleBytes: 18_000_000_000, NetworkBytes: 9_400_000_000, PeakMemoryMiB: 6_144, CPUTimeMs: 88_000, Concurrency: 8,
			Profile: demoProfileScanAggregate,
		},
		{
			ID: "q-supplier-scorecard", SQL: `SELECT i.warehouse_id, COUNT(DISTINCT i.sku_id) AS skus, SUM(p.amount) AS settled
FROM lakeview.dwd.inventory_snapshot i
JOIN lakeview.dws.payment_wide p ON p.channel = CAST(i.warehouse_id AS STRING)
GROUP BY i.warehouse_id`, Status: QueryStatusSucceeded,
			User: "sun.qi", Role: "platform_admin", App: QuerySourceAppAPI, AppName: "Python SDK · 供应链评分",
			Database: "lakeview", Schema: "dwd", Warehouse: "wh-analytics-large",
			Offset: -32 * time.Hour, QueueMs: 260, CompileMs: 420, ExecMs: 15720,
			Rows: 64, BytesOut: 18_200,
			Scans: []QueryScannedTable{
				queryScanInventory(10, 32, 210, 640, 8<<30),
				queryScanPayment(12, 48, 320, 5200, 42<<30),
			},
			CacheHit: 0.07, ShuffleBytes: 96_000_000_000, NetworkBytes: 46_000_000_000, PeakMemoryMiB: 24_576, CPUTimeMs: 386_000, Concurrency: 16,
			Profile: demoProfileJoinShuffle,
		},
		{
			ID: "q-online-gmv-hourly", SQL: `SELECT date_trunc('hour', event_time) AS hour_bucket, SUM(payload.total_amount) AS gmv
FROM lakeview.ods.fact_orders
WHERE event_time >= CURRENT_TIMESTAMP - INTERVAL '6' HOUR
GROUP BY 1`, Status: QueryStatusSucceeded,
			User: "wang.lei", Role: "bi_developer", App: QuerySourceAppBI, AppName: "Tableau Desktop · 交易分析",
			Database: "lakeview", Schema: "ods", Warehouse: "wh-bi-small",
			Offset: -6 * time.Minute, QueueMs: 20, CompileMs: 60, ExecMs: 3220,
			Rows: 6, BytesOut: 1_640, Scans: []QueryScannedTable{queryScanOrders(5, 24, 180, 2400, 7<<30)},
			CacheHit: 0.5, ShuffleBytes: 14_000_000, NetworkBytes: 6_400_000, PeakMemoryMiB: 1_536, CPUTimeMs: 22_400, Concurrency: 4,
			Profile: demoProfileScanAggregate,
		},
		{
			ID: "q-payment-anomaly-probe", SQL: `SELECT channel, COUNT(*) AS payments
FROM lakeview.dws.payment_wide
WHERE settled_at >= TIMESTAMP '2026-12-02 00:00:00'
GROUP BY channel`, Status: QueryStatusSucceeded,
			User: "zhao.min", Role: "finance_analyst", App: QuerySourceAppSQLEditor, AppName: "LakeView SQL 编辑器",
			Database: "finance", Schema: "mart", Warehouse: "wh-finance-small",
			Offset: -13 * time.Hour, QueueMs: 40, CompileMs: 90, ExecMs: 5470,
			Rows: 4, BytesOut: 960, Scans: []QueryScannedTable{queryScanPayment(6, 48, 180, 5200, 12<<30)},
			CacheHit: 1, ShuffleBytes: 6_400_000, NetworkBytes: 3_200_000, PeakMemoryMiB: 1_024, CPUTimeMs: 16_800, Concurrency: 2,
			Profile: demoProfileScanAggregate,
		},
		{
			ID: "q-event-dedup-check", SQL: `SELECT event_id, COUNT(*) AS copies
FROM lakeview.dwd.user_events
WHERE event_time >= CURRENT_TIMESTAMP - INTERVAL '2' HOUR
GROUP BY event_id
HAVING COUNT(*) > 1`, Status: QueryStatusSucceeded,
			User: "chen.yu", Role: "data_engineer", App: QuerySourceAppSQLEditor, AppName: "LakeView SQL 编辑器",
			Database: "lakeview", Schema: "dwd", Warehouse: "wh-etl-medium",
			Offset: -18 * time.Hour, QueueMs: 120, CompileMs: 180, ExecMs: 13900,
			Rows: 1_284, BytesOut: 486_000, Scans: []QueryScannedTable{queryScanEvents(2, 24, 96, 4800, 3<<30)},
			CacheHit: 0.2, ShuffleBytes: 32_000_000_000, NetworkBytes: 14_000_000_000, PeakMemoryMiB: 9_216, CPUTimeMs: 168_000, Concurrency: 8,
			Profile: demoProfileWindowSort,
		},
		{
			ID: "q-order-funnel-adhoc", SQL: `SELECT o.warehouse_id, COUNT(*) AS orders, COUNT(DISTINCT e.user_id) AS visitors
FROM lakeview.ods.fact_orders o
JOIN lakeview.dwd.user_events e ON e.user_id = o.customer_id
WHERE o.event_time >= CURRENT_TIMESTAMP - INTERVAL '3' DAY
GROUP BY o.warehouse_id`, Status: QueryStatusSucceeded,
			User: "li.na", Role: "analyst", App: QuerySourceAppSQLEditor, AppName: "LakeView SQL 编辑器",
			Database: "lakeview", Schema: "ods", Warehouse: "wh-serverless-scan",
			Offset: -4 * 24 * time.Hour, QueueMs: 80, CompileMs: 320, ExecMs: 30800,
			Rows: 24, BytesOut: 5_120,
			Scans: []QueryScannedTable{
				queryScanOrders(24, 24, 2400, 2400, 118<<30),
				queryScanEvents(24, 24, 4800, 4800, 216<<30),
			},
			ShuffleBytes: 318_000_000_000, NetworkBytes: 164_000_000_000, PeakMemoryMiB: 42_000, CPUTimeMs: 1_840_000, Concurrency: 20,
			Profile: demoProfileJoinShuffle,
		},

		// --- 取消 ---------------------------------------------------------------
		{
			ID: "q-orders-region-tableau-adhoc", SQL: `SELECT warehouse_id, region_name, SUM(payload.total_amount) AS revenue
FROM lakeview.ods.fact_orders
WHERE event_time >= CURRENT_TIMESTAMP - INTERVAL '14' DAY
GROUP BY warehouse_id, region_name`, Status: QueryStatusCancelled,
			User: "wang.lei", Role: "bi_developer", App: QuerySourceAppSQLEditor, AppName: "LakeView SQL 编辑器",
			Database: "lakeview", Schema: "ods", Warehouse: "wh-serverless-scan",
			Offset: -55 * time.Minute, QueueMs: 60, CompileMs: 240, ExecMs: 11700,
			Rows: 0, BytesOut: 0, Scans: []QueryScannedTable{queryScanOrders(9, 24, 260, 2400, 14<<30)},
			CancelReason: "用户取消：改为查询物化视图 mv_order_region_revenue",
			ShuffleBytes: 24_000_000, NetworkBytes: 11_000_000, PeakMemoryMiB: 2_048, CPUTimeMs: 21_400, Concurrency: 4,
			Profile: demoProfileScanAggregate,
		},
		{
			ID: "q-adhoc-explore", SQL: `SELECT e.experiment, e.utm_source, o.warehouse_id, COUNT(*) AS events
FROM lakeview.dwd.user_events e
LEFT JOIN lakeview.ods.fact_orders o ON o.customer_id = e.user_id
GROUP BY e.experiment, e.utm_source, o.warehouse_id`, Status: QueryStatusCancelled,
			User: "sun.qi", Role: "platform_admin", App: QuerySourceAppSQLEditor, AppName: "LakeView SQL 编辑器",
			Database: "lakeview", Schema: "dwd", Warehouse: "wh-analytics-large",
			Offset: -2 * time.Hour, QueueMs: 200, CompileMs: 600, ExecMs: 45200,
			Rows: 0, BytesOut: 0,
			Scans: []QueryScannedTable{
				queryScanEvents(24, 24, 4800, 4800, 216<<30),
				queryScanOrders(24, 24, 2400, 2400, 118<<30),
			},
			CancelReason: "会话关闭：预计扫描量过大，由用户主动终止",
			ShuffleBytes: 286_000_000_000, NetworkBytes: 142_000_000_000, PeakMemoryMiB: 38_912, CPUTimeMs: 1_426_000, Concurrency: 20,
			Profile: demoProfileJoinShuffle,
		},
		{
			ID: "q-finance-audit-detail", SQL: `SELECT p.payment_id, p.amount, p.currency, p.settled_at
FROM lakeview.dws.payment_wide p
WHERE p.settled_at >= TIMESTAMP '2026-12-01 00:00:00'
ORDER BY p.amount DESC
LIMIT 5000`, Status: QueryStatusCancelled,
			User: "zhao.min", Role: "finance_analyst", App: QuerySourceAppSQLEditor, AppName: "LakeView SQL 编辑器",
			Database: "finance", Schema: "mart", Warehouse: "wh-finance-small",
			Offset: -26 * time.Hour, QueueMs: 80, CompileMs: 120, ExecMs: 17800,
			Rows: 0, BytesOut: 0, Scans: []QueryScannedTable{queryScanPayment(2, 48, 120, 5200, 6<<30)},
			CancelReason: "财务口径确认前暂停：等待清结算复核结果",
			ShuffleBytes: 9_200_000, NetworkBytes: 4_400_000, PeakMemoryMiB: 1_024, CPUTimeMs: 18_600, Concurrency: 4,
			Profile: demoProfileScanAggregate,
		},

		// --- 超时 ---------------------------------------------------------------
		{
			ID: "q-payment-slow-join", SQL: `SELECT p.channel, COUNT(*) AS payments, SUM(p.amount) AS amount
FROM lakeview.dws.payment_wide p
JOIN lakeview.ods.fact_orders o ON o.order_id = p.order_id
GROUP BY p.channel`, Status: QueryStatusTimedOut,
			User: "li.na", Role: "analyst", App: QuerySourceAppSQLEditor, AppName: "LakeView SQL 编辑器",
			Database: "lakeview", Schema: "dws", Warehouse: "wh-analytics-large",
			Offset: -3 * time.Hour, QueueMs: 600, CompileMs: 900, ExecMs: 298500,
			Rows: 0, BytesOut: 0,
			Scans: []QueryScannedTable{
				queryScanPayment(48, 48, 5200, 5200, 286<<30),
				queryScanOrders(24, 24, 2400, 2400, 118<<30),
			},
			ErrorCode:     "QUERY_TIMEOUT",
			TimeoutReason: "超过 300 秒 statement timeout：全表扫描 404 GiB 仍未完成 Shuffle",
			ShuffleBytes:  612_000_000_000, NetworkBytes: 286_000_000_000, PeakMemoryMiB: 62_144, CPUTimeMs: 3_246_000, Concurrency: 20,
			Profile:   demoProfileJoinShuffle,
			StageNote: "Shuffle Exchange 阶段在 300 秒超时阈值处被终止",
		},
		{
			ID: "q-events-sessionize", SQL: `SELECT user_id, session_id, MIN(event_time) AS started_at, MAX(event_time) AS ended_at
FROM lakeview.dwd.user_events
GROUP BY user_id, session_id`, Status: QueryStatusTimedOut,
			User: "svc_etl", Role: "service_account", App: QuerySourceAppAPI, AppName: "Python SDK · 会话分析",
			Database: "lakeview", Schema: "dwd", Warehouse: "wh-analytics-large",
			Offset: -7 * time.Hour, QueueMs: 900, CompileMs: 1_200, ExecMs: 597900,
			Rows: 0, BytesOut: 0, Scans: []QueryScannedTable{queryScanEvents(24, 24, 4800, 4800, 216<<30)},
			ErrorCode:     "QUERY_TIMEOUT",
			TimeoutReason: "超过 600 秒 statement timeout：会话窗口聚合未完成",
			ShuffleBytes:  486_000_000_000, NetworkBytes: 224_000_000_000, PeakMemoryMiB: 71_680, CPUTimeMs: 5_128_000, Concurrency: 24,
			Profile: demoProfileWindowSort,
		},

		// --- 失败 ---------------------------------------------------------------
		{
			ID: "q-user-events-dedup", SQL: `SELECT event_id, user_id, event_time
FROM lakeview.dwd.user_events
WHERE event_time >= CURRENT_TIMESTAMP - INTERVAL '1' DAY
QUALIFY ROW_NUMBER() OVER (PARTITION BY event_id ORDER BY event_time DESC) = 1`, Status: QueryStatusFailed,
			User: "chen.yu", Role: "data_engineer", App: QuerySourceAppSQLEditor, AppName: "LakeView SQL 编辑器",
			Database: "lakeview", Schema: "dwd", Warehouse: "wh-etl-medium",
			Offset: -4 * time.Hour, QueueMs: 180, CompileMs: 260, ExecMs: 77560,
			Rows: 0, BytesOut: 0, Scans: []QueryScannedTable{queryScanEvents(24, 24, 4800, 4800, 216<<30)},
			ErrorCode: "OUT_OF_MEMORY", ErrorCategory: "resource",
			ErrorMsg:   "算子 Window 峰值内存 96 GiB，超过 Warehouse wh-etl-medium 的内存上限",
			SpillBytes: 42 << 30, ShuffleBytes: 384_000_000_000, NetworkBytes: 162_000_000_000, PeakMemoryMiB: 98_304, CPUTimeMs: 2_486_000, Concurrency: 8,
			Profile:   demoProfileWindowSort,
			StageNote: "Window Aggregate 阶段因内存超限被终止",
		},
		{
			ID: "q-growth-backfill", SQL: `INSERT INTO lakeview.growth.dt_growth_funnel_1h_backfill
SELECT user_id, event_id, event_time, page_url
FROM lakeview.dwd.user_events
WHERE event_time >= CURRENT_TIMESTAMP - INTERVAL '7' DAY`, Status: QueryStatusFailed,
			User: "chen.yu", Role: "data_engineer", App: QuerySourceAppAPI, AppName: "Airflow · 回填任务",
			Database: "lakeview", Schema: "growth", Warehouse: "wh-etl-medium",
			Offset: -5 * time.Hour, QueueMs: 140, CompileMs: 220, ExecMs: 12640,
			Rows: 0, BytesOut: 0, Scans: []QueryScannedTable{queryScanEvents(24, 24, 4800, 4800, 216<<30)},
			ErrorCode: "SCHEMA_MISMATCH", ErrorCategory: "schema",
			ErrorMsg:     "目标表新增必填列 experiment_id，回填写入被拒绝",
			ShuffleBytes: 18_000_000_000, NetworkBytes: 8_400_000_000, PeakMemoryMiB: 8_192, CPUTimeMs: 96_000, Concurrency: 8,
			Profile:   demoProfileWrite,
			StageNote: "Iceberg Write 阶段在 Schema 校验处失败",
		},
		{
			ID: "q-inventory-rebuild", SQL: `INSERT OVERWRITE lakeview.dwd.inventory_snapshot
SELECT sku_id, warehouse_id, on_hand, reserved, updated_at
FROM wms.inventory_snapshot_full`, Status: QueryStatusFailed,
			User: "chen.yu", Role: "data_engineer", App: QuerySourceAppSQLEditor, AppName: "LakeView SQL 编辑器",
			Database: "lakeview", Schema: "dwd", Warehouse: "wh-etl-medium",
			Offset: -20 * time.Hour, QueueMs: 220, CompileMs: 380, ExecMs: 26400,
			Rows: 0, BytesOut: 0, Scans: []QueryScannedTable{queryScanInventory(32, 32, 640, 640, 48<<30)},
			ErrorCode: "SOURCE_UNAVAILABLE", ErrorCategory: "execution",
			ErrorMsg:     "MySQL binlog 位点不可用：全量快照读取失败",
			ShuffleBytes: 24_000_000_000, NetworkBytes: 12_000_000_000, PeakMemoryMiB: 12_288, CPUTimeMs: 186_000, Concurrency: 8,
			Profile: demoProfileWrite,
		},
		{
			ID: "q-orders-export", SQL: `SELECT order_id, event_time, customer_id, warehouse_id, payload
FROM lakeview.ods.fact_orders
WHERE event_time >= TIMESTAMP '2026-11-01 00:00:00'`, Status: QueryStatusFailed,
			User: "sun.qi", Role: "platform_admin", App: QuerySourceAppAPI, AppName: "Python SDK · 数据导出",
			Database: "lakeview", Schema: "ods", Warehouse: "wh-serverless-scan",
			Offset: -2 * 24 * time.Hour, QueueMs: 80, CompileMs: 260, ExecMs: 124_000,
			Rows: 0, BytesOut: 0, Scans: []QueryScannedTable{queryScanOrders(24, 24, 2400, 2400, 118<<30)},
			ErrorCode: "RESULT_TOO_LARGE", ErrorCategory: "resource",
			ErrorMsg:     "结果集超过 20 GiB 导出上限，导出被拒绝",
			ShuffleBytes: 0, NetworkBytes: 118 << 30, PeakMemoryMiB: 16_384, CPUTimeMs: 428_000, Concurrency: 8,
			Profile: demoProfileScanAggregate,
		},

		// --- 排队 / 编译中 / 执行中 ---------------------------------------------
		{
			ID: "q-orders-daily-refresh", SQL: fmtSQL(ordersDailySQL, "30"), Status: QueryStatusQueued,
			User: "wang.lei", Role: "bi_developer", App: QuerySourceAppBI, AppName: "Tableau Desktop · 交易分析",
			Database: "lakeview", Schema: "ods", Warehouse: "wh-bi-small",
			Offset: -40 * time.Second, QueueMs: 40_000,
			Profile: demoProfileNone,
		},
		{
			ID: "q-finance-budget-check", SQL: `SELECT department, SUM(amount) AS spent
FROM finance.budget_ledger
WHERE booked_at >= DATE_TRUNC('month', CURRENT_TIMESTAMP)
GROUP BY department`, Status: QueryStatusQueued,
			User: "zhao.min", Role: "finance_analyst", App: QuerySourceAppAPI, AppName: "Python SDK · 预算巡检",
			Database: "finance", Schema: "mart", Warehouse: "wh-finance-small",
			Offset: -2 * time.Minute, QueueMs: 120_000,
			Profile: demoProfileNone,
		},
		{
			ID: "q-customer-segment-build", SQL: `CREATE OR REPLACE TABLE lakeview.ads.customer_segment AS
SELECT customer_id, membership_tier, lifetime_value
FROM lakeview.ads.customer_360
WHERE last_seen_at >= CURRENT_DATE - INTERVAL '90' DAY`, Status: QueryStatusCompiling,
			User: "li.na", Role: "analyst", App: QuerySourceAppSQLEditor, AppName: "LakeView SQL 编辑器",
			Database: "lakeview", Schema: "ads", Warehouse: "wh-analytics-large",
			Offset: -30 * time.Second, QueueMs: 200, CompileMs: 1_200,
			Profile: demoProfileNone,
		},
		{
			ID: "q-inventory-availability-live", SQL: `SELECT sku_id, SUM(on_hand - reserved) AS available
FROM lakeview.dwd.inventory_snapshot
WHERE warehouse_id IN (17, 23, 41)
GROUP BY sku_id`, Status: QueryStatusRunning,
			User: "li.na", Role: "analyst", App: QuerySourceAppBI, AppName: "Superset · 供应链",
			Database: "lakeview", Schema: "dwd", Warehouse: "wh-bi-small",
			Offset: -70 * time.Second, QueueMs: 40, CompileMs: 70, ExecMs: 62_000,
			Scans:         []QueryScannedTable{queryScanInventory(1, 32, 12, 640, 450_000_000)},
			PeakMemoryMiB: 512, CPUTimeMs: 8_400, Concurrency: 2,
			Profile: demoProfileNone, Partial: true,
		},
		{
			ID: "q-growth-funnel-backfill", SQL: `INSERT INTO lakeview.growth.dt_growth_funnel_1h
SELECT user_id, event_id, event_time, page_url
FROM lakeview.dwd.user_events
WHERE event_time >= CURRENT_TIMESTAMP - INTERVAL '14' DAY`, Status: QueryStatusRunning,
			User: "svc_etl", Role: "service_account", App: QuerySourceAppAPI, AppName: "Airflow · 回填任务",
			Database: "lakeview", Schema: "growth", Warehouse: "wh-etl-medium",
			Offset: -4 * time.Minute, QueueMs: 150, CompileMs: 240, ExecMs: 245_000,
			Scans:        []QueryScannedTable{queryScanEvents(9, 24, 1_900, 4800, 42<<30)},
			ShuffleBytes: 84_000_000_000, NetworkBytes: 38_000_000_000, PeakMemoryMiB: 12_288, CPUTimeMs: 624_000, Concurrency: 8,
			Profile: demoProfileNone, Partial: true,
		},
		{
			ID: "q-restricted-ledger-probe", SQL: `SELECT account_id, SUM(amount) AS balance
FROM finance.ledger_positions
GROUP BY account_id`, Status: QueryStatusFailed,
			User: "sun.qi", Role: "platform_admin", App: QuerySourceAppAPI, AppName: "Python SDK · 财务探针",
			Database: "finance", Schema: "mart", Warehouse: "wh-finance-small",
			Offset: -3 * 24 * time.Hour, QueueMs: 60, CompileMs: 120, ExecMs: 320,
			ErrorCode: "PERMISSION_DENIED", ErrorCategory: "permission",
			ErrorMsg: "当前角色 platform_admin 没有 finance.ledger_positions 的读取权限",
			Profile:  demoProfileNone,
		},
		{
			ID: "q-federation-region-rollup", SQL: `SELECT c.region, sum(o.amount) AS revenue
FROM orders_fdw.orders o
JOIN orders_fdw.customers c ON c.customer_id = o.customer_id
WHERE o.created_at >= TIMESTAMP '2026-11-01 00:00:00'
GROUP BY c.region`, Status: QueryStatusSucceeded,
			User: "sun.qi", Role: "platform_admin", App: QuerySourceAppFederation, AppName: "PostgreSQL FDW · 订单库",
			Database: "lakeview_orders", Schema: "public", Warehouse: "wh-serverless-scan",
			Offset: -25 * time.Hour, QueueMs: 40, CompileMs: 180, ExecMs: 8080,
			Rows: 8, BytesOut: 1_280, Scans: []QueryScannedTable{queryScanFDW("orders_fdw.orders", 4, 16, 48, 320, 6<<30)},
			PeakMemoryMiB: 2_048, CPUTimeMs: 42_000, Concurrency: 4,
			Profile:   demoProfileFederated,
			StageNote: "联邦查询仅作为一种来源应用参与工作负载统计；单次阶段透视见连接与联邦页的 X-Ray",
		},
		{
			ID: "q-federation-glue-trials", SQL: `SELECT segment, COUNT(*) AS customers
FROM lakeview_orders.dwd.customers
WHERE region = 'APAC'
GROUP BY segment`, Status: QueryStatusFailed,
			User: "sun.qi", Role: "platform_admin", App: QuerySourceAppFederation, AppName: "AWS Glue · 订单域目录",
			Database: "lakeview_orders", Schema: "dwd", Warehouse: "wh-serverless-scan",
			Offset: -2 * 24 * time.Hour, QueueMs: 120, CompileMs: 240, ExecMs: 59_640,
			Rows: 0, BytesOut: 0, Scans: []QueryScannedTable{queryScanFDW("lakeview_orders.dwd.customers", 0, 8, 0, 160, 0)},
			ErrorCode: "REMOTE_TIMEOUT", ErrorCategory: "remote",
			ErrorMsg:      "远端 Glue 目录在 60 秒内未返回元数据，查询终止",
			PeakMemoryMiB: 1_024, CPUTimeMs: 18_000, Concurrency: 2,
			Profile: demoProfileFederated,
		},
		{
			ID: "q-federation-cross-region", SQL: `SELECT date_trunc('day', o.created_at) AS day, COUNT(*) AS orders
FROM orders_fdw.orders o
WHERE o.created_at >= TIMESTAMP '2026-11-25 00:00:00'
GROUP BY 1`, Status: QueryStatusSucceeded,
			User: "sun.qi", Role: "platform_admin", App: QuerySourceAppFederation, AppName: "PostgreSQL FDW · 跨区域订单库",
			Database: "lakeview_orders", Schema: "public", Warehouse: "wh-serverless-scan",
			Offset: -6 * 24 * time.Hour, QueueMs: 60, CompileMs: 260, ExecMs: 11780,
			Rows: 7, BytesOut: 1_120, Scans: []QueryScannedTable{queryScanFDW("orders_fdw.orders", 8, 16, 96, 320, 12<<30)},
			PeakMemoryMiB: 3_072, CPUTimeMs: 68_000, Concurrency: 4,
			Profile: demoProfileFederated,
		},
	}
}
