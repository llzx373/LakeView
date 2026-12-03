package control

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// 步骤 15：Warehouse、工作负载与容量管理（路线图 5.2.4）。
//
// 本文件只处理 Warehouse 域：Warehouse 列表、Auto-scale、Slot、CPU / 内存 / 磁盘 /
// 网络 / Spill 联合分析、对象存储请求口径、配置 / 可用 / 已用容量三分、工作负载组配额、
// 容量建议，以及“资源变更 × 查询性能”叠加时间线。
//
// 三条不可破坏的边界：
//  1. 本步骤全部是内置演示数据（origin=demo、source=内置仓库容量演示数据、observedAt 为空、
//     isEstimate=true）。演示数据不得标成 runtime，也不得伪装成会话采样或持久历史。
//  2. 配置容量、可用容量、已用容量必须分别给出 CapacityFigure，禁止在服务端合并成一个数字；
//     Slot 必须同时给出已配置 / 已分配 / 实际利用 / 空闲四个原始值。
//  3. 容量建议只做规则判定，一律 executed=false、requiresApproval=true，
//     并显式声明“仅建议：未执行任何变更”。
//
// 三个 GET 接口全部按需返回，不进入 2 秒一次的 SSE 快照：
//
//	GET /api/v1/warehouses                    → Collection[WarehouseSummary]
//	GET /api/v1/warehouses/{id}               → Record[WarehouseDetail]
//	GET /api/v1/warehouses/{id}/timeline      → Record[ResourceTimeline]

const (
	// WarehouseDemoSource 是 Warehouse 演示域唯一允许的证据来源字符串。
	WarehouseDemoSource = "内置仓库容量演示数据"
	// WarehouseTelemetryNote 说明 Warehouse 容量视图不是实时遥测。
	WarehouseTelemetryNote = "Warehouse 容量视图来自内置演示数据，不是实时遥测：所有数值都是构造值，没有真实采集时刻。"
	// WarehouseSuggestionDeclaration 是建议区块与每条建议都必须携带的声明。
	WarehouseSuggestionDeclaration = "仅建议：未执行任何变更。"
	// WarehouseDemoClockNote 说明演示时间轴：最近活动时间与事件时间都是回推构造值。
	WarehouseDemoClockNote = "演示时间轴：时间相对控制面启动时刻回推构造，不是真实观测时刻。"
	// WarehouseTimelineCoverage 是演示性能采样的覆盖窗口。
	WarehouseTimelineCoverage = 14 * 24 * time.Hour
	// WarehouseTimelineSampleInterval 是演示性能采样间隔。
	WarehouseTimelineSampleInterval = 6 * time.Hour
	// WarehouseTimelineDefaultRange 是时间线接口未传 from / to 时的默认窗口。
	WarehouseTimelineDefaultRange = 24 * time.Hour
	// WarehouseTimelineMaxRange 是时间线接口允许的最大查询窗口。
	WarehouseTimelineMaxRange = 90 * 24 * time.Hour
	// WarehouseObjectStorageWindow 是对象存储请求口径的统计窗口。
	WarehouseObjectStorageWindow = "最近 24 小时"
)

// ---------------------------------------------------------------------------
// 枚举
// ---------------------------------------------------------------------------

// WarehouseStatus 是 Warehouse 运行状态。
type WarehouseStatus string

const (
	WarehouseStatusRunning     WarehouseStatus = "running"
	WarehouseStatusSuspended   WarehouseStatus = "suspended"
	WarehouseStatusResizing    WarehouseStatus = "resizing"
	WarehouseStatusUnavailable WarehouseStatus = "unavailable"
)

// WarehouseStatuses 按展示顺序列出全部状态。
func WarehouseStatuses() []WarehouseStatus {
	return []WarehouseStatus{
		WarehouseStatusRunning,
		WarehouseStatusResizing,
		WarehouseStatusSuspended,
		WarehouseStatusUnavailable,
	}
}

// Valid 判断状态是否属于受支持的枚举值。
func (s WarehouseStatus) Valid() bool {
	for _, candidate := range WarehouseStatuses() {
		if candidate == s {
			return true
		}
	}
	return false
}

// WarehouseStatusLabel 返回状态中文标签；未知状态返回“未知状态”。
func WarehouseStatusLabel(status WarehouseStatus) string {
	switch status {
	case WarehouseStatusRunning:
		return "运行中"
	case WarehouseStatusSuspended:
		return "已挂起"
	case WarehouseStatusResizing:
		return "扩缩容中"
	case WarehouseStatusUnavailable:
		return "不可用"
	default:
		return "未知状态"
	}
}

// AutoScaleDirection 是扩缩容方向。
type AutoScaleDirection string

const (
	AutoScaleDirectionOut AutoScaleDirection = "scale-out"
	AutoScaleDirectionIn  AutoScaleDirection = "scale-in"
)

// AutoScaleDirections 列出全部扩缩容方向。
func AutoScaleDirections() []AutoScaleDirection {
	return []AutoScaleDirection{AutoScaleDirectionOut, AutoScaleDirectionIn}
}

// Valid 判断方向是否合法。
func (d AutoScaleDirection) Valid() bool {
	return oneOf(string(d), string(AutoScaleDirectionOut), string(AutoScaleDirectionIn))
}

// AutoScaleDirectionLabel 返回方向中文标签。
func AutoScaleDirectionLabel(direction AutoScaleDirection) string {
	switch direction {
	case AutoScaleDirectionOut:
		return "扩容"
	case AutoScaleDirectionIn:
		return "缩容"
	default:
		return "未知方向"
	}
}

// ResourceKind 是 Warehouse 资源维度。
type ResourceKind string

const (
	ResourceKindCPU     ResourceKind = "cpu"
	ResourceKindMemory  ResourceKind = "memory"
	ResourceKindDisk    ResourceKind = "disk"
	ResourceKindNetwork ResourceKind = "network"
	ResourceKindSpill   ResourceKind = "spill"
)

// ResourceKinds 按展示顺序列出全部资源维度。
func ResourceKinds() []ResourceKind {
	return []ResourceKind{
		ResourceKindCPU,
		ResourceKindMemory,
		ResourceKindDisk,
		ResourceKindNetwork,
		ResourceKindSpill,
	}
}

// Valid 判断资源维度是否合法。
func (k ResourceKind) Valid() bool {
	for _, candidate := range ResourceKinds() {
		if candidate == k {
			return true
		}
	}
	return false
}

// ResourceKindLabel 返回资源维度中文标签。
func ResourceKindLabel(kind ResourceKind) string {
	switch kind {
	case ResourceKindCPU:
		return "CPU"
	case ResourceKindMemory:
		return "内存"
	case ResourceKindDisk:
		return "磁盘"
	case ResourceKindNetwork:
		return "网络"
	case ResourceKindSpill:
		return "Spill"
	default:
		return "未知资源"
	}
}

// ResourceSignal 是单资源维度的信号强度；它只是一个维度的判定，不能单独解释性能。
type ResourceSignal string

const (
	ResourceSignalNormal   ResourceSignal = "normal"
	ResourceSignalElevated ResourceSignal = "elevated"
	ResourceSignalCritical ResourceSignal = "critical"
)

// ResourceSignals 按从轻到重列出全部信号。
func ResourceSignals() []ResourceSignal {
	return []ResourceSignal{ResourceSignalNormal, ResourceSignalElevated, ResourceSignalCritical}
}

// Valid 判断信号是否合法。
func (s ResourceSignal) Valid() bool {
	for _, candidate := range ResourceSignals() {
		if candidate == s {
			return true
		}
	}
	return false
}

// ResourceSignalLabel 返回信号中文标签。
func ResourceSignalLabel(signal ResourceSignal) string {
	switch signal {
	case ResourceSignalNormal:
		return "正常"
	case ResourceSignalElevated:
		return "偏高"
	case ResourceSignalCritical:
		return "临界"
	default:
		return "未知信号"
	}
}

// WorkloadPriority 是工作负载组优先级。
type WorkloadPriority string

const (
	WorkloadPriorityCritical WorkloadPriority = "critical"
	WorkloadPriorityHigh     WorkloadPriority = "high"
	WorkloadPriorityNormal   WorkloadPriority = "normal"
	WorkloadPriorityLow      WorkloadPriority = "low"
)

// WorkloadPriorities 按从高到低列出全部优先级。
func WorkloadPriorities() []WorkloadPriority {
	return []WorkloadPriority{
		WorkloadPriorityCritical,
		WorkloadPriorityHigh,
		WorkloadPriorityNormal,
		WorkloadPriorityLow,
	}
}

// Valid 判断优先级是否合法。
func (p WorkloadPriority) Valid() bool {
	for _, candidate := range WorkloadPriorities() {
		if candidate == p {
			return true
		}
	}
	return false
}

// WorkloadPriorityLabel 返回优先级中文标签。
func WorkloadPriorityLabel(priority WorkloadPriority) string {
	switch priority {
	case WorkloadPriorityCritical:
		return "关键"
	case WorkloadPriorityHigh:
		return "高"
	case WorkloadPriorityNormal:
		return "普通"
	case WorkloadPriorityLow:
		return "低"
	default:
		return "未知优先级"
	}
}

// CapacityRecommendationType 是容量建议类型。
type CapacityRecommendationType string

const (
	RecommendationLongTermLowUtilization CapacityRecommendationType = "long-term-low-utilization"
	RecommendationSustainedSaturation    CapacityRecommendationType = "sustained-saturation"
	RecommendationSizeMismatch           CapacityRecommendationType = "size-mismatch"
	RecommendationSpillPressure          CapacityRecommendationType = "spill-pressure"
)

// CapacityRecommendationTypes 按严重程度顺序列出全部建议类型。
func CapacityRecommendationTypes() []CapacityRecommendationType {
	return []CapacityRecommendationType{
		RecommendationSustainedSaturation,
		RecommendationSpillPressure,
		RecommendationSizeMismatch,
		RecommendationLongTermLowUtilization,
	}
}

// Valid 判断建议类型是否合法。
func (t CapacityRecommendationType) Valid() bool {
	for _, candidate := range CapacityRecommendationTypes() {
		if candidate == t {
			return true
		}
	}
	return false
}

// CapacityRecommendationTypeLabel 返回建议类型中文标签。
func CapacityRecommendationTypeLabel(kind CapacityRecommendationType) string {
	switch kind {
	case RecommendationLongTermLowUtilization:
		return "长期低利用"
	case RecommendationSustainedSaturation:
		return "持续饱和"
	case RecommendationSizeMismatch:
		return "规格不匹配"
	case RecommendationSpillPressure:
		return "Spill 压力"
	default:
		return "未知建议类型"
	}
}

// TimelineSourceKind 是时间线数据来源类别。
// demo 与 runtime-session / persistent-history 必须区分：演示数据永远不能标成 runtime。
type TimelineSourceKind string

const (
	TimelineSourceDemo              TimelineSourceKind = "demo"
	TimelineSourceSessionSampling   TimelineSourceKind = "session-sampling"
	TimelineSourcePersistentHistory TimelineSourceKind = "persistent-history"
)

// TimelineSourceKinds 列出全部来源类别。
func TimelineSourceKinds() []TimelineSourceKind {
	return []TimelineSourceKind{
		TimelineSourceDemo,
		TimelineSourceSessionSampling,
		TimelineSourcePersistentHistory,
	}
}

// Valid 判断来源类别是否合法。
func (k TimelineSourceKind) Valid() bool {
	for _, candidate := range TimelineSourceKinds() {
		if candidate == k {
			return true
		}
	}
	return false
}

// TimelineSourceKindLabel 返回来源类别中文标签。
func TimelineSourceKindLabel(kind TimelineSourceKind) string {
	switch kind {
	case TimelineSourceDemo:
		return "演示数据"
	case TimelineSourceSessionSampling:
		return "会话采样"
	case TimelineSourcePersistentHistory:
		return "持久历史"
	default:
		return "未知来源"
	}
}

// TimelineEventKind 是资源变更事件类型。
type TimelineEventKind string

const (
	TimelineEventScaleOut TimelineEventKind = "scale-out"
	TimelineEventScaleIn  TimelineEventKind = "scale-in"
	TimelineEventResize   TimelineEventKind = "resize"
	TimelineEventSuspend  TimelineEventKind = "suspend"
	TimelineEventResume   TimelineEventKind = "resume"
)

// TimelineEventKinds 列出全部资源变更事件类型。
func TimelineEventKinds() []TimelineEventKind {
	return []TimelineEventKind{
		TimelineEventScaleOut,
		TimelineEventScaleIn,
		TimelineEventResize,
		TimelineEventSuspend,
		TimelineEventResume,
	}
}

// Valid 判断事件类型是否合法。
func (k TimelineEventKind) Valid() bool {
	for _, candidate := range TimelineEventKinds() {
		if candidate == k {
			return true
		}
	}
	return false
}

// TimelineEventKindLabel 返回事件类型中文标签。
func TimelineEventKindLabel(kind TimelineEventKind) string {
	switch kind {
	case TimelineEventScaleOut:
		return "扩容"
	case TimelineEventScaleIn:
		return "缩容"
	case TimelineEventResize:
		return "规格调整"
	case TimelineEventSuspend:
		return "挂起"
	case TimelineEventResume:
		return "恢复"
	default:
		return "未知事件"
	}
}

// TimelinePointKind 是叠加时间线中的行类型。
type TimelinePointKind string

const (
	TimelinePointResourceEvent     TimelinePointKind = "resource-event"
	TimelinePointPerformanceSample TimelinePointKind = "performance-sample"
)

// TimelinePointKinds 列出叠加时间线的行类型。
func TimelinePointKinds() []TimelinePointKind {
	return []TimelinePointKind{TimelinePointResourceEvent, TimelinePointPerformanceSample}
}

// Valid 判断行类型是否合法。
func (k TimelinePointKind) Valid() bool {
	return oneOf(string(k), string(TimelinePointResourceEvent), string(TimelinePointPerformanceSample))
}

// TimelinePointKindLabel 返回行类型中文标签。
func TimelinePointKindLabel(kind TimelinePointKind) string {
	switch kind {
	case TimelinePointResourceEvent:
		return "资源变更"
	case TimelinePointPerformanceSample:
		return "性能采样"
	default:
		return "未知行类型"
	}
}

// ---------------------------------------------------------------------------
// 域模型
// ---------------------------------------------------------------------------

// WarehouseBlockState 是 Warehouse 详情内单个区块的采集状态。
// 已挂起或未接入时区块必须给出 not-collected / not-connected 与原因，
// 不能返回零值对象冒充已采集。
type WarehouseBlockState struct {
	State  DataState `json:"state"`
	Reason string    `json:"reason,omitempty"`
}

// WarehouseSummary 是 Warehouse 列表行。
type WarehouseSummary struct {
	ID                  string          `json:"id"`
	Name                string          `json:"name"`
	Size                string          `json:"size"`
	SizeLabel           string          `json:"sizeLabel"`
	VCPUPerCluster      int             `json:"vcpuPerCluster"`
	MemoryGiBPerCluster float64         `json:"memoryGiBPerCluster"`
	Owner               string          `json:"owner"`
	Environment         string          `json:"environment"`
	Status              WarehouseStatus `json:"status"`
	StatusLabel         string          `json:"statusLabel"`
	RunningQueries      int             `json:"runningQueries"`
	QueuedQueries       int             `json:"queuedQueries"`
	MaxConcurrency      int             `json:"maxConcurrency"`
	AverageQueueMs      int64           `json:"averageQueueMs"`
	LastActivityAt      *time.Time      `json:"lastActivityAt,omitempty"`
	TimeBasis           string          `json:"timeBasis"`
	Note                string          `json:"note"`
	Evidence            EvidenceMeta    `json:"evidence"`
}

// AutoScaleEvent 是一次扩缩容事件。Events 按时间倒序（最近优先）返回。
type AutoScaleEvent struct {
	ID             string             `json:"id"`
	At             time.Time          `json:"at"`
	Direction      AutoScaleDirection `json:"direction"`
	DirectionLabel string             `json:"directionLabel"`
	Reason         string             `json:"reason"`
	DurationMs     int64              `json:"durationMs"`
	ClustersFrom   int                `json:"clustersFrom"`
	ClustersTo     int                `json:"clustersTo"`
	Evidence       EvidenceMeta       `json:"evidence"`
}

// AutoScaleState 是 Auto-scale 状态：当前 / 目标集群数、最小 / 最大范围与最近事件。
type AutoScaleState struct {
	WarehouseBlockState
	CurrentClusters int              `json:"currentClusters"`
	TargetClusters  int              `json:"targetClusters"`
	MinClusters     int              `json:"minClusters"`
	MaxClusters     int              `json:"maxClusters"`
	InProgress      bool             `json:"inProgress"`
	StateLabel      string           `json:"stateLabel"`
	Events          []AutoScaleEvent `json:"events"`
	EventCount      int              `json:"eventCount"`
	Note            string           `json:"note"`
	Evidence        EvidenceMeta     `json:"evidence"`
}

// SlotState 是 Slot 口径。利用率 = 实际利用 / 已配置，四个原始值必须同时给出，
// 空闲 = 已配置 − 已分配。
type SlotState struct {
	WarehouseBlockState
	Unit            string       `json:"unit"`
	Configured      int          `json:"configured"`
	Allocated       int          `json:"allocated"`
	Utilized        int          `json:"utilized"`
	Idle            int          `json:"idle"`
	Utilization     float64      `json:"utilization"`
	UtilizationNote string       `json:"utilizationNote"`
	ConsistencyNote string       `json:"consistencyNote"`
	Evidence        EvidenceMeta `json:"evidence"`
}

// ResourceMetric 是单个资源维度的观测值：利用率 + 关键绝对量 + 阈值与信号。
type ResourceMetric struct {
	Kind              ResourceKind   `json:"kind"`
	Label             string         `json:"label"`
	Utilization       float64        `json:"utilization"`
	Threshold         float64        `json:"threshold"`
	CriticalThreshold float64        `json:"criticalThreshold"`
	Signal            ResourceSignal `json:"signal"`
	SignalLabel       string         `json:"signalLabel"`
	AbsoluteValue     float64        `json:"absoluteValue"`
	AbsoluteUnit      string         `json:"absoluteUnit"`
	CapacityValue     float64        `json:"capacityValue"`
	CapacityUnit      string         `json:"capacityUnit"`
	Note              string         `json:"note"`
	Evidence          EvidenceMeta   `json:"evidence"`
}

// ResourceCombination 是成对 / 成组资源阈值判定，例如「CPU 高且 Spill 也高」。
type ResourceCombination struct {
	ID       string         `json:"id"`
	Label    string         `json:"label"`
	Active   bool           `json:"active"`
	Severity string         `json:"severity"`
	Metrics  []ResourceKind `json:"metrics"`
	Detail   string         `json:"detail"`
}

// ResourceUsage 是资源联合分析：逐项利用率 + 组合判定 + flags。
// 单一百分比不足以解释性能，前端必须能同时看到绝对量与组合标记。
type ResourceUsage struct {
	WarehouseBlockState
	Metrics      []ResourceMetric      `json:"metrics"`
	Combinations []ResourceCombination `json:"combinations"`
	Flags        []string              `json:"flags"`
	JointNote    string                `json:"jointNote"`
	Evidence     EvidenceMeta          `json:"evidence"`
}

// ObjectStorageStats 是对象存储请求口径：请求量、错误率、限流与读写延迟。
// 错误率与限流率都由原始计数换算，调用方不需要自己再算。
type ObjectStorageStats struct {
	WarehouseBlockState
	Provider          string       `json:"provider"`
	SourceDescription string       `json:"sourceDescription"`
	RequestsPerSecond float64      `json:"requestsPerSecond"`
	RequestCount      int64        `json:"requestCount"`
	ErrorCount        int64        `json:"errorCount"`
	ErrorRate         float64      `json:"errorRate"`
	ThrottledCount    int64        `json:"throttledCount"`
	ThrottleRate      float64      `json:"throttleRate"`
	ReadLatencyP50Ms  float64      `json:"readLatencyP50Ms"`
	ReadLatencyP95Ms  float64      `json:"readLatencyP95Ms"`
	WriteLatencyP50Ms float64      `json:"writeLatencyP50Ms"`
	WriteLatencyP95Ms float64      `json:"writeLatencyP95Ms"`
	Note              string       `json:"note"`
	Evidence          EvidenceMeta `json:"evidence"`
}

// CapacityBreakdown 是 Warehouse 计算内存的容量三分口径。
// Configured / Available / Used 各自是独立的 CapacityFigure，
// 服务端不提供、也不允许前端拼出一个“总容量”字段。
type CapacityBreakdown struct {
	WarehouseBlockState
	Dimension      string          `json:"dimension"`
	Configured     CapacityFigure  `json:"configured"`
	Available      *CapacityFigure `json:"available,omitempty"`
	Used           *CapacityFigure `json:"used,omitempty"`
	Utilization    float64         `json:"utilization"`
	SeparationNote string          `json:"separationNote"`
	Note           string          `json:"note"`
	Evidence       EvidenceMeta    `json:"evidence"`
}

// WorkloadGroup 是一个工作负载组：优先级、资源配额、当前用量与是否超配额。
type WorkloadGroup struct {
	Name             string           `json:"name"`
	Priority         WorkloadPriority `json:"priority"`
	PriorityLabel    string           `json:"priorityLabel"`
	QuotaSlots       int              `json:"quotaSlots"`
	UsedSlots        int              `json:"usedSlots"`
	QuotaConcurrency int              `json:"quotaConcurrency"`
	UsedConcurrency  int              `json:"usedConcurrency"`
	UsageRatio       float64          `json:"usageRatio"`
	OverQuota        bool             `json:"overQuota"`
	OverQuotaNote    string           `json:"overQuotaNote"`
	Note             string           `json:"note"`
	Evidence         EvidenceMeta     `json:"evidence"`
}

// WorkloadGroupBlock 是工作负载组区块。已挂起时整块为 not-collected。
type WorkloadGroupBlock struct {
	WarehouseBlockState
	Groups   []WorkloadGroup `json:"groups"`
	Note     string          `json:"note"`
	Evidence EvidenceMeta    `json:"evidence"`
}

// CapacityRecommendation 是一条容量建议。Executed 恒为 false：
// 本步骤只生成建议，从不执行任何扩缩容、规格调整或配额变更。
type CapacityRecommendation struct {
	ID               string                     `json:"id"`
	Type             CapacityRecommendationType `json:"type"`
	TypeLabel        string                     `json:"typeLabel"`
	Severity         string                     `json:"severity"`
	Title            string                     `json:"title"`
	DataBasis        []string                   `json:"dataBasis"`
	Rationale        string                     `json:"rationale"`
	Action           string                     `json:"action"`
	ExpectedImpact   string                     `json:"expectedImpact"`
	Executed         bool                       `json:"executed"`
	RequiresApproval bool                       `json:"requiresApproval"`
	Approver         string                     `json:"approver"`
	ApprovalNote     string                     `json:"approvalNote"`
	Declaration      string                     `json:"declaration"`
	Note             string                     `json:"note"`
	Evidence         EvidenceMeta               `json:"evidence"`
}

// RecommendationBlock 是建议区块。NoChangesExecuted 恒为 true。
type RecommendationBlock struct {
	WarehouseBlockState
	Items             []CapacityRecommendation `json:"items"`
	NoChangesExecuted bool                     `json:"noChangesExecuted"`
	Declaration       string                   `json:"declaration"`
	Note              string                   `json:"note"`
	Evidence          EvidenceMeta             `json:"evidence"`
}

// WarehouseCostLink 说明本条 Warehouse 与成本域（步骤 14）的关联口径。
// 本步骤只给出归集键，不在 Warehouse 页面伪造仓库级成本金额。
type WarehouseCostLink struct {
	AttributionKeys []string     `json:"attributionKeys"`
	CostEndpoint    string       `json:"costEndpoint"`
	CostGroupBy     string       `json:"costGroupBy"`
	Note            string       `json:"note"`
	Evidence        EvidenceMeta `json:"evidence"`
}

// WarehouseDetail 是 GET /api/v1/warehouses/{id} 的载荷。
type WarehouseDetail struct {
	Warehouse       WarehouseSummary    `json:"warehouse"`
	AutoScale       AutoScaleState      `json:"autoScale"`
	Slots           SlotState           `json:"slots"`
	Resources       ResourceUsage       `json:"resources"`
	ObjectStorage   ObjectStorageStats  `json:"objectStorage"`
	Capacity        CapacityBreakdown   `json:"capacity"`
	WorkloadGroups  WorkloadGroupBlock  `json:"workloadGroups"`
	Recommendations RecommendationBlock `json:"recommendations"`
	CostLink        WarehouseCostLink   `json:"costLink"`
	Note            string              `json:"note"`
	Evidence        EvidenceMeta        `json:"evidence"`
}

// TimelineSource 描述时间线一侧的数据来源与覆盖范围。
// 会话采样必须给出 CoverageStart / CoverageEnd；持久历史必须给出 Granularity / Retention；
// 演示数据必须 Kind=demo 且 IsRealTime=false。
type TimelineSource struct {
	Kind          TimelineSourceKind `json:"kind"`
	Label         string             `json:"label"`
	Window        string             `json:"window"`
	Granularity   string             `json:"granularity,omitempty"`
	Retention     string             `json:"retention,omitempty"`
	CoverageStart *time.Time         `json:"coverageStart,omitempty"`
	CoverageEnd   *time.Time         `json:"coverageEnd,omitempty"`
	IsRealTime    bool               `json:"isRealTime"`
	Note          string             `json:"note"`
	Evidence      EvidenceMeta       `json:"evidence"`
}

// ResourceTimelineEvent 是时间线中的资源变更事件。
type ResourceTimelineEvent struct {
	ID           string             `json:"id"`
	At           time.Time          `json:"at"`
	Kind         TimelineEventKind  `json:"kind"`
	KindLabel    string             `json:"kindLabel"`
	Title        string             `json:"title"`
	Detail       string             `json:"detail"`
	ClustersFrom *int               `json:"clustersFrom,omitempty"`
	ClustersTo   *int               `json:"clustersTo,omitempty"`
	SizeFrom     string             `json:"sizeFrom,omitempty"`
	SizeTo       string             `json:"sizeTo,omitempty"`
	Source       TimelineSourceKind `json:"source"`
	SourceLabel  string             `json:"sourceLabel"`
	Evidence     EvidenceMeta       `json:"evidence"`
}

// TimelinePerformancePoint 是时间线中的一个性能采样点（P95 延迟与排队时长）。
type TimelinePerformancePoint struct {
	At             time.Time          `json:"at"`
	P95LatencyMs   int64              `json:"p95LatencyMs"`
	AverageQueueMs int64              `json:"averageQueueMs"`
	SampleCount    int                `json:"sampleCount"`
	Source         TimelineSourceKind `json:"source"`
	SourceLabel    string             `json:"sourceLabel"`
	Evidence       EvidenceMeta       `json:"evidence"`
}

// ResourceTimelinePoint 是叠加后的时间线行：资源变更与性能采样共用同一时间轴。
// 每一行都带自己的时间戳、来源类别与证据，避免读者把两个来源混为一谈。
type ResourceTimelinePoint struct {
	At             time.Time          `json:"at"`
	Kind           TimelinePointKind  `json:"kind"`
	KindLabel      string             `json:"kindLabel"`
	Title          string             `json:"title"`
	Detail         string             `json:"detail"`
	EventKind      TimelineEventKind  `json:"eventKind,omitempty"`
	P95LatencyMs   *int64             `json:"p95LatencyMs,omitempty"`
	AverageQueueMs *int64             `json:"averageQueueMs,omitempty"`
	Source         TimelineSourceKind `json:"source"`
	SourceLabel    string             `json:"sourceLabel"`
	Evidence       EvidenceMeta       `json:"evidence"`
}

// ResourceTimeline 是 GET /api/v1/warehouses/{id}/timeline 的载荷。
// Points 是按时间升序合并后的行；Events / Performance 保留两侧原始结构。
type ResourceTimeline struct {
	WarehouseID       string                     `json:"warehouseId"`
	WarehouseName     string                     `json:"warehouseName"`
	From              time.Time                  `json:"from"`
	To                time.Time                  `json:"to"`
	WindowLabel       string                     `json:"windowLabel"`
	Events            []ResourceTimelineEvent    `json:"events"`
	Performance       []TimelinePerformancePoint `json:"performance"`
	Points            []ResourceTimelinePoint    `json:"points"`
	EventSource       TimelineSource             `json:"eventSource"`
	PerformanceSource TimelineSource             `json:"performanceSource"`
	CoverageNote      string                     `json:"coverageNote"`
	MergeNote         string                     `json:"mergeNote"`
	IsRealTime        bool                       `json:"isRealTime"`
	TelemetryNote     string                     `json:"telemetryNote"`
	Source            string                     `json:"source"`
	Note              string                     `json:"note"`
	Evidence          EvidenceMeta               `json:"evidence"`
}

// ---------------------------------------------------------------------------
// 证据
// ---------------------------------------------------------------------------

// demoWarehouseEvidence 构造 Warehouse 域的证据：来源固定为内置仓库容量演示数据，
// 观测时间为空，isEstimate=true，并披露演示保留范围。
func demoWarehouseEvidence(window, unit string) EvidenceMeta {
	options := []EvidenceOption{
		WithRetention(fmt.Sprintf("最近 %d 天（演示数据）", int(WarehouseTimelineCoverage.Hours()/24))),
	}
	if strings.TrimSpace(unit) != "" {
		options = append(options, WithUnit(unit))
	}
	return DemoEvidence(WarehouseDemoSource, window, options...)
}

// ---------------------------------------------------------------------------
// Slot 口径
// ---------------------------------------------------------------------------

// buildSlotState 用四个原始值装配 SlotState，并强制
// 实际利用 ≤ 已分配 ≤ 已配置。被修正时会在 ConsistencyNote 中写明，
// 而不是静默改变数字，也不是只给一个百分比。
func buildSlotState(configured, allocated, utilized int) SlotState {
	if configured < 0 {
		configured = 0
	}
	if allocated < 0 {
		allocated = 0
	}
	if utilized < 0 {
		utilized = 0
	}
	corrected := false
	if allocated > configured {
		allocated = configured
		corrected = true
	}
	if utilized > allocated {
		utilized = allocated
		corrected = true
	}
	idle := configured - allocated
	utilization := 0.0
	utilizationNote := "已配置 slot 为 0：利用率不可计算，四值与百分比都不成立。"
	if configured > 0 {
		utilization = round4(float64(utilized) / float64(configured))
		utilizationNote = fmt.Sprintf("利用率 = 实际利用 / 已配置 = %d / %d = %.1f%%（不是已分配 / 已配置）。", utilized, configured, utilization*100)
	}
	consistency := fmt.Sprintf("已配置 %d = 已分配 %d + 空闲 %d；实际利用 %d ≤ 已分配 %d。", configured, allocated, idle, utilized, allocated)
	if corrected {
		consistency = "演示数据违反 实际利用 ≤ 已分配 ≤ 已配置，已按约束修正：" + consistency
	}
	return SlotState{
		WarehouseBlockState: WarehouseBlockState{State: DataStateCollected},
		Unit:                "slot",
		Configured:          configured,
		Allocated:           allocated,
		Utilized:            utilized,
		Idle:                idle,
		Utilization:         utilization,
		UtilizationNote:     utilizationNote,
		ConsistencyNote:     consistency,
		Evidence:            demoWarehouseEvidence("Slot 口径 · 已配置 / 已分配 / 实际利用 / 空闲（演示）", "slot"),
	}
}

// round4 保留 4 位小数，避免浮点噪声进入 JSON 契约。
func round4(value float64) float64 {
	return math.Round(value*10000) / 10000
}

// ---------------------------------------------------------------------------
// 资源联合分析
// ---------------------------------------------------------------------------

// WarehouseResourceThreshold 返回单个资源维度的偏高 / 临界阈值。
// Spill 阈值明显低于其他维度：只要有明显落盘就值得联合分析。
func WarehouseResourceThreshold(kind ResourceKind) (elevated, critical float64) {
	switch kind {
	case ResourceKindCPU:
		return 0.75, 0.9
	case ResourceKindMemory:
		return 0.8, 0.92
	case ResourceKindDisk:
		return 0.7, 0.85
	case ResourceKindNetwork:
		return 0.7, 0.85
	case ResourceKindSpill:
		return 0.2, 0.4
	default:
		return 0.75, 0.9
	}
}

// resourceSignalOf 把利用率换算成信号强度。
func resourceSignalOf(kind ResourceKind, utilization float64) ResourceSignal {
	elevated, critical := WarehouseResourceThreshold(kind)
	switch {
	case utilization >= critical:
		return ResourceSignalCritical
	case utilization >= elevated:
		return ResourceSignalElevated
	default:
		return ResourceSignalNormal
	}
}

// resourceComboRule 是成组资源阈值规则。
type resourceComboRule struct {
	ID         string
	Label      string
	Metrics    []ResourceKind
	Thresholds []float64
	Severity   string
	Detail     string
}

// warehouseResourceComboRules 是成组阈值规则表。单项偏高不构成组合结论，
// 只有同一时刻所有维度都达到阈值时 Active 才为 true。
func warehouseResourceComboRules() []resourceComboRule {
	return []resourceComboRule{
		{
			ID: "cpu-spill", Label: "CPU 与 Spill 同时高",
			Metrics:    []ResourceKind{ResourceKindCPU, ResourceKindSpill},
			Thresholds: []float64{0.85, 0.2},
			Severity:   "critical",
			Detail:     "CPU 已接近上限且发生明显 Spill：更可能是内存不足导致落盘，而不是单纯的算力不足；只调大集群数不一定有效。",
		},
		{
			ID: "memory-spill", Label: "内存与 Spill 同时高",
			Metrics:    []ResourceKind{ResourceKindMemory, ResourceKindSpill},
			Thresholds: []float64{0.85, 0.2},
			Severity:   "critical",
			Detail:     "内存接近上限且发生 Spill：优先检查大窗口 / 大 Join 的每查询内存上限与分区粒度。",
		},
		{
			ID: "cpu-network", Label: "CPU 与网络同时高",
			Metrics:    []ResourceKind{ResourceKindCPU, ResourceKindNetwork},
			Thresholds: []float64{0.85, 0.75},
			Severity:   "warning",
			Detail:     "CPU 与网络同时高：常见于 Shuffle / Exchange 主导的查询，需要结合 Query Profile 判断。",
		},
		{
			ID: "disk-network", Label: "磁盘与网络同时高",
			Metrics:    []ResourceKind{ResourceKindDisk, ResourceKindNetwork},
			Thresholds: []float64{0.7, 0.7},
			Severity:   "warning",
			Detail:     "磁盘与网络同时高：扫描与远程读取可能同时受限，需要确认对象存储限流与本地缓存命中率。",
		},
	}
}

// metricUtilization 读取指定资源维度的利用率；未采集时返回 false。
func metricUtilization(metrics []ResourceMetric, kind ResourceKind) (float64, bool) {
	for _, metric := range metrics {
		if metric.Kind == kind {
			return metric.Utilization, true
		}
	}
	return 0, false
}

// evaluateResourceCombinations 对给定指标集合执行全部成组阈值规则。
func evaluateResourceCombinations(metrics []ResourceMetric) []ResourceCombination {
	combinations := make([]ResourceCombination, 0, len(warehouseResourceComboRules()))
	for _, rule := range warehouseResourceComboRules() {
		active := true
		for index, kind := range rule.Metrics {
			utilization, ok := metricUtilization(metrics, kind)
			if !ok || utilization < rule.Thresholds[index] {
				active = false
				break
			}
		}
		combinations = append(combinations, ResourceCombination{
			ID:       rule.ID,
			Label:    rule.Label,
			Active:   active,
			Severity: rule.Severity,
			Metrics:  append([]ResourceKind(nil), rule.Metrics...),
			Detail:   rule.Detail,
		})
	}
	return combinations
}

// resourceFlags 汇总单维度偏高与已激活组合的标记。
// 例如「cpu-high」只说明 CPU 一个维度偏高；「cpu-spill」才说明 CPU 与 Spill 同时高。
func resourceFlags(metrics []ResourceMetric, combinations []ResourceCombination) []string {
	flags := make([]string, 0, len(metrics)+len(combinations))
	for _, kind := range ResourceKinds() {
		utilization, ok := metricUtilization(metrics, kind)
		if !ok {
			continue
		}
		if resourceSignalOf(kind, utilization) != ResourceSignalNormal {
			flags = append(flags, string(kind)+"-high")
		}
	}
	for _, combination := range combinations {
		if combination.Active {
			flags = append(flags, combination.ID)
		}
	}
	return flags
}

// ---------------------------------------------------------------------------
// 容量建议
// ---------------------------------------------------------------------------

// sizeRank 把规格映射成序号，用于“规格不匹配”判定；未知规格返回 -1。
func sizeRank(size string) int {
	switch strings.ToUpper(strings.TrimSpace(size)) {
	case "XS":
		return 0
	case "S":
		return 1
	case "M":
		return 2
	case "L":
		return 3
	case "XL":
		return 4
	default:
		return -1
	}
}

// formatWarehouseDuration 把毫秒格式化成中文可读文案。
func formatWarehouseDuration(ms int64) string {
	switch {
	case ms <= 0:
		return "0 毫秒"
	case ms < 1000:
		return fmt.Sprintf("%d 毫秒", ms)
	case ms < 60_000:
		return fmt.Sprintf("%.1f 秒", float64(ms)/1000)
	case ms < 3_600_000:
		return fmt.Sprintf("%.1f 分钟", float64(ms)/60_000)
	case ms < 86_400_000:
		return fmt.Sprintf("%.1f 小时", float64(ms)/3_600_000)
	default:
		return fmt.Sprintf("%.1f 天", float64(ms)/86_400_000)
	}
}

// capacityRecommendationSeverityRank 用于建议排序：严重的在前。
func capacityRecommendationSeverityRank(severity string) int {
	switch severity {
	case "critical":
		return 0
	case "warning":
		return 1
	default:
		return 2
	}
}

// capacityRecommendationTypeRank 是同等严重程度下的类型顺序。
func capacityRecommendationTypeRank(kind CapacityRecommendationType) int {
	for index, candidate := range CapacityRecommendationTypes() {
		if candidate == kind {
			return index
		}
	}
	return len(CapacityRecommendationTypes())
}

// sortCapacityRecommendations 按严重程度、类型顺序、ID 稳定排序。
func sortCapacityRecommendations(items []CapacityRecommendation) {
	sort.SliceStable(items, func(left, right int) bool {
		leftSeverity := capacityRecommendationSeverityRank(items[left].Severity)
		rightSeverity := capacityRecommendationSeverityRank(items[right].Severity)
		if leftSeverity != rightSeverity {
			return leftSeverity < rightSeverity
		}
		leftType := capacityRecommendationTypeRank(items[left].Type)
		rightType := capacityRecommendationTypeRank(items[right].Type)
		if leftType != rightType {
			return leftType < rightType
		}
		return items[left].ID < items[right].ID
	})
}

// buildCapacityRecommendations 生成容量建议。它是纯规则函数：
// 只读取已采集的区块，输入未采集时返回 nil；任何建议都不会被标记为已执行。
func buildCapacityRecommendations(warehouse WarehouseSummary, autoScale AutoScaleState, slots SlotState, resources ResourceUsage, capacity CapacityBreakdown) []CapacityRecommendation {
	if resources.State != DataStateCollected {
		return nil
	}
	cpu, cpuOK := metricUtilization(resources.Metrics, ResourceKindCPU)
	memory, memoryOK := metricUtilization(resources.Metrics, ResourceKindMemory)
	spill, spillOK := metricUtilization(resources.Metrics, ResourceKindSpill)
	if !cpuOK {
		return nil
	}

	const (
		sustainedCPU        = 0.85
		sustainedSlots      = 0.9
		lowCPU              = 0.25
		lowMemory           = 0.35
		spillPressure       = 0.2
		sizeMismatchCeiling = 0.35
	)
	queue := warehouse.QueuedQueries
	slotCollected := slots.State == DataStateCollected
	scaleCollected := autoScale.State == DataStateCollected
	items := make([]CapacityRecommendation, 0, 3)

	newRecommendation := func(kind CapacityRecommendationType, severity, title string, basis []string, rationale, action, impact string) CapacityRecommendation {
		return CapacityRecommendation{
			ID:               fmt.Sprintf("recommendation-%s-%s", warehouse.ID, kind),
			Type:             kind,
			TypeLabel:        CapacityRecommendationTypeLabel(kind),
			Severity:         severity,
			Title:            title,
			DataBasis:        basis,
			Rationale:        rationale,
			Action:           action,
			ExpectedImpact:   impact,
			Executed:         false,
			RequiresApproval: true,
			Approver:         "Warehouse Owner + 平台值班审批",
			ApprovalNote:     "变更规格或集群数会影响在跑的查询与成本，必须由 Owner 审批后由人工执行。",
			Declaration:      WarehouseSuggestionDeclaration,
			Note:             "本建议由固定阈值规则生成，不是自动执行结果，也不是机器学习结论。",
			Evidence:         demoWarehouseEvidence(fmt.Sprintf("容量建议 · %s · 规则判定", CapacityRecommendationTypeLabel(kind)), ""),
		}
	}

	// 1) 持续饱和：CPU 高且仍有排队或 Slot 接近打满。
	slotsSaturated := slotCollected && slots.Utilization >= sustainedSlots
	if cpu >= sustainedCPU && (queue > 0 || slotsSaturated) {
		severity := "warning"
		if cpu >= 0.9 && queue > 0 {
			severity = "critical"
		}
		basis := []string{
			fmt.Sprintf("CPU 利用率 %.1f%%（饱和阈值 %.0f%%）", cpu*100, sustainedCPU*100),
			fmt.Sprintf("排队查询 %d 个 · 平均排队 %s · 最大并发 %d", queue, formatWarehouseDuration(warehouse.AverageQueueMs), warehouse.MaxConcurrency),
		}
		if slotCollected {
			basis = append(basis, fmt.Sprintf("Slot 利用率 %.1f%%：实际利用 %d / 已配置 %d（空闲 %d）", slots.Utilization*100, slots.Utilized, slots.Configured, slots.Idle))
		}
		if scaleCollected {
			basis = append(basis, fmt.Sprintf("Auto-scale：当前 %d / 目标 %d / 上限 %d 集群", autoScale.CurrentClusters, autoScale.TargetClusters, autoScale.MaxClusters))
		}
		items = append(items, newRecommendation(
			RecommendationSustainedSaturation,
			severity,
			fmt.Sprintf("%s 持续饱和：排队 %d 个查询", warehouse.Name, queue),
			basis,
			"CPU 与 Slot 连续处于高位，且仍有查询排队：当前规格或集群数不足以承载该工作负载。",
			"评估上调 Warehouse 规格一档，或在 Auto-scale 上限内增加最小集群数；变更前先确认慢查询与 Spill 情况。",
			"可能缩短平均排队时长，同时提高计算成本；实际效果需要变更后对比 P95 延迟与排队时长。",
		))
	}

	// 2) Spill 压力：Spill 明显发生即单独给建议，因为它通常不是加集群能解决的。
	if spillOK && spill >= spillPressure {
		basis := []string{
			fmt.Sprintf("Spill 利用率 %.1f%%（阈值 %.0f%%）", spill*100, spillPressure*100),
			fmt.Sprintf("CPU 利用率 %.1f%% · 内存利用率 %.1f%%", cpu*100, memory*100),
		}
		for _, metric := range resources.Metrics {
			if metric.Kind == ResourceKindSpill {
				basis = append(basis, fmt.Sprintf("落盘量 %.2f %s / 每查询上限 %.0f %s", metric.AbsoluteValue, metric.AbsoluteUnit, metric.CapacityValue, metric.CapacityUnit))
			}
		}
		items = append(items, newRecommendation(
			RecommendationSpillPressure,
			"warning",
			fmt.Sprintf("%s 存在 Spill 压力", warehouse.Name),
			basis,
			"查询执行过程中发生明显落盘，通常意味着每查询内存不足、分区/分桶粒度不合理或出现数据倾斜。",
			"检查 Query Profile 中最耗内存的算子（大 Join / 大窗口），评估按分区拆分、提高单查询内存上限或重建分区键。",
			"减少落盘与磁盘 I/O 后 P95 延迟通常下降；若继续只加 CPU，Spill 可能反而增加。",
		))
	}

	// 3) 长期低利用：CPU 与内存都低，且没有排队。
	if cpu <= lowCPU && memoryOK && memory <= lowMemory && queue == 0 {
		basis := []string{
			fmt.Sprintf("CPU 利用率 %.1f%%（低利用阈值 %.0f%%）", cpu*100, lowCPU*100),
			fmt.Sprintf("内存利用率 %.1f%%（低利用阈值 %.0f%%）", memory*100, lowMemory*100),
			fmt.Sprintf("排队查询 %d 个 · 最大并发 %d", queue, warehouse.MaxConcurrency),
		}
		if slotCollected {
			basis = append(basis, fmt.Sprintf("Slot 空闲 %d / 已配置 %d（%.1f%% 未分配）", slots.Idle, slots.Configured, float64(slots.Idle)/math.Max(1, float64(slots.Configured))*100))
		}
		items = append(items, newRecommendation(
			RecommendationLongTermLowUtilization,
			"warning",
			fmt.Sprintf("%s 长期低利用", warehouse.Name),
			basis,
			"最近一个观察窗口内 CPU 与内存都远低于阈值，且没有排队：继续维持当前规格会造成闲置成本。",
			"考虑降低最小集群数或在业务低峰挂起 Warehouse；保留 Auto-scale 上限以应对临时高峰。",
			"可释放闲置计算容量与成本；需要确认是否存在月末/季末固定高峰。",
		))
	}

	// 4) 规格不匹配：低利用 + 规格偏大。与长期低利用分开，因为动作是“降档”而不是“停机”。
	rank := sizeRank(warehouse.Size)
	if cpu <= sizeMismatchCeiling && queue == 0 && rank >= 2 && (!spillOK || spill < spillPressure) {
		basis := []string{
			fmt.Sprintf("规格 %s（%s）· 每集群 %d vCPU / %.0f GiB", warehouse.Size, warehouse.SizeLabel, warehouse.VCPUPerCluster, warehouse.MemoryGiBPerCluster),
			fmt.Sprintf("CPU 峰值利用率 %.1f%% ≤ 规格不匹配阈值 %.0f%%", cpu*100, sizeMismatchCeiling*100),
			fmt.Sprintf("配置容量 %.2f %s · 已用 %.2f %s", capacity.Configured.Value, capacity.Configured.Unit, capacityUsedValue(capacity), capacity.Configured.Unit),
		}
		if slotCollected {
			basis = append(basis, fmt.Sprintf("实际利用 %d / 已配置 %d 个 slot", slots.Utilized, slots.Configured))
		}
		items = append(items, newRecommendation(
			RecommendationSizeMismatch,
			"warning",
			fmt.Sprintf("%s 规格可能过大", warehouse.Name),
			basis,
			fmt.Sprintf("规格 %s 的配置容量远高于实际峰值用量，属于规格与负载不匹配（不是短期波动）。", warehouse.Size),
			"评估降档一档（例如 L → M）并观察一周 P95 延迟与排队；降档前需确认没有周期性批处理高峰。",
			"降档会降低单位时间成本；若降档后出现排队或 Spill，应回退并改用 Auto-scale 而非固定大规格。",
		))
	}

	sortCapacityRecommendations(items)
	return items
}

// capacityUsedValue 读取已用容量数值；未采集时返回 0，仅用于文案拼接。
func capacityUsedValue(capacity CapacityBreakdown) float64 {
	if capacity.Used == nil {
		return 0
	}
	return capacity.Used.Value
}

// ---------------------------------------------------------------------------
// 查询参数
// ---------------------------------------------------------------------------

var (
	// ErrWarehouseUnknown 表示请求的 Warehouse 不在当前演示域中（handler 映射为 404）。
	ErrWarehouseUnknown = errors.New("未找到 Warehouse")
	// ErrWarehouseTimelineQueryInvalid 表示时间线参数非法（handler 映射为 400）。
	ErrWarehouseTimelineQueryInvalid = errors.New("Warehouse 时间线查询参数无效")
)

// WarehouseTimelineQuery 是解析后的时间线查询窗口。
type WarehouseTimelineQuery struct {
	From time.Time
	To   time.Time
}

// ParseWarehouseTimelineQuery 解析 from / to。
// 两者都为空时默认最近 24 小时；只给一个、格式非法、from ≥ to、
// 窗口超过 90 天或起始时间晚于当前时钟都返回 ErrWarehouseTimelineQueryInvalid。
func ParseWarehouseTimelineQuery(fromRaw, toRaw string, now time.Time) (WarehouseTimelineQuery, error) {
	fromRaw = strings.TrimSpace(fromRaw)
	toRaw = strings.TrimSpace(toRaw)
	if fromRaw == "" && toRaw == "" {
		return WarehouseTimelineQuery{From: now.Add(-WarehouseTimelineDefaultRange), To: now}, nil
	}
	if fromRaw == "" || toRaw == "" {
		return WarehouseTimelineQuery{}, fmt.Errorf("from 与 to 必须同时提供：%w", ErrWarehouseTimelineQueryInvalid)
	}
	from, err := parseWarehouseTimelineTime(fromRaw)
	if err != nil {
		return WarehouseTimelineQuery{}, fmt.Errorf("from 格式非法：%v：%w", err, ErrWarehouseTimelineQueryInvalid)
	}
	to, err := parseWarehouseTimelineTime(toRaw)
	if err != nil {
		return WarehouseTimelineQuery{}, fmt.Errorf("to 格式非法：%v：%w", err, ErrWarehouseTimelineQueryInvalid)
	}
	if !from.Before(to) {
		return WarehouseTimelineQuery{}, fmt.Errorf("from 必须早于 to：%w", ErrWarehouseTimelineQueryInvalid)
	}
	if to.Sub(from) > WarehouseTimelineMaxRange {
		return WarehouseTimelineQuery{}, fmt.Errorf("查询窗口不能超过 %d 天：%w", int(WarehouseTimelineMaxRange.Hours()/24), ErrWarehouseTimelineQueryInvalid)
	}
	if from.After(now) {
		return WarehouseTimelineQuery{}, fmt.Errorf("查询窗口不能完全位于未来：%w", ErrWarehouseTimelineQueryInvalid)
	}
	return WarehouseTimelineQuery{From: from, To: to}, nil
}

// parseWarehouseTimelineTime 接受 RFC3339 或日期（2006-01-02）。
func parseWarehouseTimelineTime(raw string) (time.Time, error) {
	if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
		return parsed, nil
	}
	if parsed, err := time.Parse("2006-01-02", raw); err == nil {
		return parsed, nil
	}
	return time.Time{}, fmt.Errorf("时间 %q 必须是 RFC3339 或 YYYY-MM-DD", raw)
}

// ---------------------------------------------------------------------------
// 时间线合并
// ---------------------------------------------------------------------------

// mergeWarehouseTimeline 把资源事件与性能采样合并成升序行。
// 同一时刻先放资源事件、再放性能采样；再按标题排序，保证输出稳定可测试。
func mergeWarehouseTimeline(events []ResourceTimelineEvent, performance []TimelinePerformancePoint) []ResourceTimelinePoint {
	points := make([]ResourceTimelinePoint, 0, len(events)+len(performance))
	for _, event := range events {
		points = append(points, ResourceTimelinePoint{
			At:          event.At,
			Kind:        TimelinePointResourceEvent,
			KindLabel:   TimelinePointKindLabel(TimelinePointResourceEvent),
			Title:       event.Title,
			Detail:      event.Detail,
			EventKind:   event.Kind,
			Source:      event.Source,
			SourceLabel: event.SourceLabel,
			Evidence:    event.Evidence,
		})
	}
	for _, sample := range performance {
		p95 := sample.P95LatencyMs
		queue := sample.AverageQueueMs
		points = append(points, ResourceTimelinePoint{
			At:             sample.At,
			Kind:           TimelinePointPerformanceSample,
			KindLabel:      TimelinePointKindLabel(TimelinePointPerformanceSample),
			Title:          fmt.Sprintf("P95 %d ms · 排队 %d ms", sample.P95LatencyMs, sample.AverageQueueMs),
			Detail:         fmt.Sprintf("采样点覆盖 %d 个查询 · 来源 %s", sample.SampleCount, sample.SourceLabel),
			P95LatencyMs:   &p95,
			AverageQueueMs: &queue,
			Source:         sample.Source,
			SourceLabel:    sample.SourceLabel,
			Evidence:       sample.Evidence,
		})
	}
	sort.SliceStable(points, func(left, right int) bool {
		if !points[left].At.Equal(points[right].At) {
			return points[left].At.Before(points[right].At)
		}
		if points[left].Kind != points[right].Kind {
			return points[left].Kind == TimelinePointResourceEvent
		}
		if points[left].Title != points[right].Title {
			return points[left].Title < points[right].Title
		}
		return points[left].SourceLabel < points[right].SourceLabel
	})
	return points
}

// filterWarehouseTimeline 按窗口过滤两侧数据（闭区间）。
func filterWarehouseTimeline(events []ResourceTimelineEvent, performance []TimelinePerformancePoint, from, to time.Time) ([]ResourceTimelineEvent, []TimelinePerformancePoint) {
	filteredEvents := make([]ResourceTimelineEvent, 0, len(events))
	for _, event := range events {
		if event.At.Before(from) || event.At.After(to) {
			continue
		}
		filteredEvents = append(filteredEvents, event)
	}
	filteredPerformance := make([]TimelinePerformancePoint, 0, len(performance))
	for _, sample := range performance {
		if sample.At.Before(from) || sample.At.After(to) {
			continue
		}
		filteredPerformance = append(filteredPerformance, sample)
	}
	return filteredEvents, filteredPerformance
}

// ---------------------------------------------------------------------------
// 演示数据
// ---------------------------------------------------------------------------

// warehouseTimelineData 是演示时间线的原始两侧数据与来源元数据。
type warehouseTimelineData struct {
	available    bool
	reason       string
	events       []ResourceTimelineEvent
	performance  []TimelinePerformancePoint
	eventSource  TimelineSource
	source       TimelineSource
	coverageFrom *time.Time
	coverageTo   *time.Time
}

// warehouseDomain 是 Warehouse 演示域：按创建顺序保存详情与时间线。
// 它不进入 2 秒 SSE 快照，读取时深拷贝。
type warehouseDomain struct {
	order     []string
	details   map[string]WarehouseDetail
	timelines map[string]warehouseTimelineData
}

// resourceSample 是单个资源维度的演示采样。
type resourceSample struct {
	utilization   float64
	absoluteValue float64
	capacityValue float64
	absoluteUnit  string
	capacityUnit  string
	note          string
}

// objectStorageSample 是对象存储口径的演示采样。
type objectStorageSample struct {
	requestsPerSecond float64
	requestCount      int64
	errorCount        int64
	throttledCount    int64
	readP50Ms         float64
	readP95Ms         float64
	writeP50Ms        float64
	writeP95Ms        float64
}

// workloadGroupSeed 是一个工作负载组的演示种子。
type workloadGroupSeed struct {
	name             string
	priority         WorkloadPriority
	quotaSlots       int
	usedSlots        int
	quotaConcurrency int
	usedConcurrency  int
	note             string
}

// autoScaleEventSeed 是一条扩缩容事件的演示种子。
type autoScaleEventSeed struct {
	ago          time.Duration
	direction    AutoScaleDirection
	reason       string
	duration     time.Duration
	clustersFrom int
	clustersTo   int
}

// autoScaleSeed 是 Auto-scale 的演示种子。
type autoScaleSeed struct {
	current    int
	target     int
	min        int
	max        int
	inProgress bool
	events     []autoScaleEventSeed
}

// timelineEventSeed 是时间线中额外的资源变更事件（规格调整 / 挂起 / 恢复）。
type timelineEventSeed struct {
	ago      time.Duration
	kind     TimelineEventKind
	title    string
	detail   string
	sizeFrom string
	sizeTo   string
}

// timelineSeed 是查询性能演示曲线的种子。
// stressStartAgo / stressEndAgo 定义压力窗口；stressEndAgo 为 0 表示压力持续到现在。
type timelineSeed struct {
	baseP95Ms      int64
	baseQueueMs    int64
	peakP95Ms      int64
	peakQueueMs    int64
	stressStartAgo time.Duration
	stressEndAgo   time.Duration
	sampleCount    int
	events         []timelineEventSeed
}

// warehouseSeed 是一个 Warehouse 的完整演示种子。
type warehouseSeed struct {
	id                  string
	name                string
	size                string
	vcpuPerCluster      int
	memoryGiBPerCluster float64
	owner               string
	environment         string
	status              WarehouseStatus
	runningQueries      int
	queuedQueries       int
	maxConcurrency      int
	averageQueueMs      int64
	lastActivityAgo     time.Duration
	slots               [3]int
	metrics             map[ResourceKind]resourceSample
	storage             objectStorageSample
	configuredGiB       float64
	usedGiB             float64
	groups              []workloadGroupSeed
	autoScale           autoScaleSeed
	timeline            timelineSeed
	costKeys            []string
	note                string
	// suspended 为 true 时，除配置容量外的全部区块都按未采集处理。
	suspended bool
}

// sizeLabelOf 返回规格文案。
func sizeLabelOf(size string, vcpu int, memoryGiB float64) string {
	return fmt.Sprintf("%s · %d vCPU / %.0f GiB", strings.ToUpper(size), vcpu, memoryGiB)
}

// demoWarehouseSeeds 返回 5 个形态不同的 Warehouse：
// 健康低负载、持续饱和并排队（含扩缩容事件与超配额组）、Spill 压力、
// 长期低利用（规格过大）与已挂起（多数区块未采集）。
// Warehouse ID 复用步骤 09 查询历史中的 warehouse 值，保证跨页可对照。
func demoWarehouseSeeds() []warehouseSeed {
	return []warehouseSeed{
		{
			id: "wh-bi-small", name: "BI 自助分析 · 小规格", size: "S",
			vcpuPerCluster: 8, memoryGiBPerCluster: 32,
			owner: "李娜", environment: "prod", status: WarehouseStatusRunning,
			runningQueries: 4, queuedQueries: 0, maxConcurrency: 8, averageQueueMs: 180,
			lastActivityAgo: 2 * time.Minute,
			slots:           [3]int{32, 12, 9},
			metrics: map[ResourceKind]resourceSample{
				ResourceKindCPU:     {utilization: 0.22, absoluteValue: 1.76, capacityValue: 8, absoluteUnit: "vCPU", capacityUnit: "vCPU", note: "交互式看板查询为主，峰值出现在整点刷新。"},
				ResourceKindMemory:  {utilization: 0.38, absoluteValue: 12.16, capacityValue: 32, absoluteUnit: "GiB", capacityUnit: "GiB", note: "没有大 Join，内存压力低。"},
				ResourceKindDisk:    {utilization: 0.12, absoluteValue: 3.84, capacityValue: 32, absoluteUnit: "GiB", capacityUnit: "GiB", note: "本地临时空间使用平稳。"},
				ResourceKindNetwork: {utilization: 0.09, absoluteValue: 18, capacityValue: 200, absoluteUnit: "MiB/s", capacityUnit: "MiB/s", note: "对象存储读取占比低。"},
				ResourceKindSpill:   {utilization: 0, absoluteValue: 0, capacityValue: 64, absoluteUnit: "GiB", capacityUnit: "GiB", note: "没有发生 Spill。"},
			},
			storage:       objectStorageSample{requestsPerSecond: 210, requestCount: 18_144_000, errorCount: 544, throttledCount: 0, readP50Ms: 8.2, readP95Ms: 21.4, writeP50Ms: 12.6, writeP95Ms: 34.8},
			configuredGiB: 32, usedGiB: 12.16,
			groups: []workloadGroupSeed{
				{name: "bi-dashboards", priority: WorkloadPriorityNormal, quotaSlots: 16, usedSlots: 8, quotaConcurrency: 6, usedConcurrency: 4, note: "看板刷新是主要负载。"},
				{name: "bi-adhoc", priority: WorkloadPriorityLow, quotaSlots: 8, usedSlots: 3, quotaConcurrency: 4, usedConcurrency: 1, note: "临时探索查询，允许被抢占。"},
			},
			autoScale: autoScaleSeed{
				current: 1, target: 1, min: 1, max: 3,
				events: []autoScaleEventSeed{
					{ago: 12 * 24 * time.Hour, direction: AutoScaleDirectionOut, reason: "季度报表并发上升", duration: 95 * time.Second, clustersFrom: 1, clustersTo: 2},
					{ago: 3 * 24 * time.Hour, direction: AutoScaleDirectionIn, reason: "夜间查询量回落", duration: 42 * time.Second, clustersFrom: 2, clustersTo: 1},
				},
			},
			timeline: timelineSeed{
				baseP95Ms: 620, baseQueueMs: 120, peakP95Ms: 1100, peakQueueMs: 260,
				stressStartAgo: 12 * 24 * time.Hour, stressEndAgo: 3 * 24 * time.Hour,
			},
			costKeys: []string{"wh-bi-small"},
			note:     "健康低负载：CPU 与内存都在正常区间，没有排队，也没有 Spill。",
		},
		{
			id: "wh-analytics-large", name: "分析工作负载 · 大规格", size: "L",
			vcpuPerCluster: 32, memoryGiBPerCluster: 256,
			owner: "赵敏", environment: "prod", status: WarehouseStatusResizing,
			runningQueries: 46, queuedQueries: 18, maxConcurrency: 48, averageQueueMs: 42_300,
			lastActivityAgo: 8 * time.Second,
			slots:           [3]int{192, 190, 186},
			metrics: map[ResourceKind]resourceSample{
				ResourceKindCPU:     {utilization: 0.94, absoluteValue: 30.08, capacityValue: 32, absoluteUnit: "vCPU", capacityUnit: "vCPU", note: "持续接近上限；扩缩容尚未完成。"},
				ResourceKindMemory:  {utilization: 0.88, absoluteValue: 225.28, capacityValue: 256, absoluteUnit: "GiB", capacityUnit: "GiB", note: "大 Join 与窗口算子占用高。"},
				ResourceKindDisk:    {utilization: 0.72, absoluteValue: 1843, capacityValue: 2560, absoluteUnit: "GiB", capacityUnit: "GiB", note: "Spill 与 Shuffle 共同推高本地磁盘压力。"},
				ResourceKindNetwork: {utilization: 0.81, absoluteValue: 648, capacityValue: 800, absoluteUnit: "MiB/s", capacityUnit: "MiB/s", note: "Shuffle 与对象存储读取同时偏高。"},
				ResourceKindSpill:   {utilization: 0.34, absoluteValue: 87, capacityValue: 256, absoluteUnit: "GiB", capacityUnit: "GiB", note: "Spill 与内存高同时出现：更像是每查询内存不足。"},
			},
			storage:       objectStorageSample{requestsPerSecond: 5400, requestCount: 466_560_000, errorCount: 16_230, throttledCount: 1240, readP50Ms: 24.5, readP95Ms: 148.2, writeP50Ms: 31.4, writeP95Ms: 210.6},
			configuredGiB: 1024, usedGiB: 902,
			groups: []workloadGroupSeed{
				{name: "dashboard-refresh", priority: WorkloadPriorityCritical, quotaSlots: 96, usedSlots: 104, quotaConcurrency: 24, usedConcurrency: 26, note: "关键看板刷新：已超出配额，仍被允许继续运行。"},
				{name: "adhoc-analytics", priority: WorkloadPriorityNormal, quotaSlots: 64, usedSlots: 61, quotaConcurrency: 12, usedConcurrency: 11, note: "接近配额上限。"},
				{name: "etl-backfill", priority: WorkloadPriorityLow, quotaSlots: 24, usedSlots: 18, quotaConcurrency: 6, usedConcurrency: 5, note: "低优先级回填，可被抢占。"},
			},
			autoScale: autoScaleSeed{
				current: 4, target: 6, min: 3, max: 8, inProgress: true,
				events: []autoScaleEventSeed{
					{ago: 12 * 24 * time.Hour, direction: AutoScaleDirectionOut, reason: "月初报表并发上升", duration: 150 * time.Second, clustersFrom: 3, clustersTo: 4},
					{ago: 9 * 24 * time.Hour, direction: AutoScaleDirectionOut, reason: "排队时长超过 30 秒", duration: 165 * time.Second, clustersFrom: 4, clustersTo: 5},
					{ago: 6 * 24 * time.Hour, direction: AutoScaleDirectionIn, reason: "夜间负载回落", duration: 58 * time.Second, clustersFrom: 5, clustersTo: 4},
					{ago: 2 * 24 * time.Hour, direction: AutoScaleDirectionIn, reason: "周中负载回落", duration: 61 * time.Second, clustersFrom: 4, clustersTo: 3},
					{ago: 4 * time.Hour, direction: AutoScaleDirectionOut, reason: "排队时长再次超过 30 秒阈值", duration: 140 * time.Second, clustersFrom: 3, clustersTo: 4},
				},
			},
			timeline: timelineSeed{
				baseP95Ms: 1800, baseQueueMs: 400, peakP95Ms: 6200, peakQueueMs: 42_000,
				stressStartAgo: 10 * 24 * time.Hour,
			},
			costKeys: []string{"wh-analytics-m", "wh-analytics-s"},
			note:     "持续饱和：CPU 与 Slot 接近打满，排队严重，Auto-scale 正在扩容；同时存在 Spill 压力与超配额工作负载组。",
		},
		{
			id: "wh-etl-medium", name: "批处理 ETL · 中规格", size: "M",
			vcpuPerCluster: 16, memoryGiBPerCluster: 128,
			owner: "张伟", environment: "prod", status: WarehouseStatusRunning,
			runningQueries: 18, queuedQueries: 6, maxConcurrency: 24, averageQueueMs: 8_600,
			lastActivityAgo: 25 * time.Second,
			slots:           [3]int{96, 88, 84},
			metrics: map[ResourceKind]resourceSample{
				ResourceKindCPU:     {utilization: 0.91, absoluteValue: 14.56, capacityValue: 16, absoluteUnit: "vCPU", capacityUnit: "vCPU", note: "夜间批处理叠加回填。"},
				ResourceKindMemory:  {utilization: 0.82, absoluteValue: 104.96, capacityValue: 128, absoluteUnit: "GiB", capacityUnit: "GiB", note: "宽表聚合占用高。"},
				ResourceKindDisk:    {utilization: 0.66, absoluteValue: 422, capacityValue: 640, absoluteUnit: "GiB", capacityUnit: "GiB", note: "Spill 与 Shuffle 写入。"},
				ResourceKindNetwork: {utilization: 0.58, absoluteValue: 232, capacityValue: 400, absoluteUnit: "MiB/s", capacityUnit: "MiB/s", note: "对象存储读取为主。"},
				ResourceKindSpill:   {utilization: 0.27, absoluteValue: 34.56, capacityValue: 128, absoluteUnit: "GiB", capacityUnit: "GiB", note: "窗口聚合发生落盘，CPU 与 Spill 同时偏高。"},
			},
			storage:       objectStorageSample{requestsPerSecond: 1450, requestCount: 125_280_000, errorCount: 6890, throttledCount: 320, readP50Ms: 18.2, readP95Ms: 96.4, writeP50Ms: 22.8, writeP95Ms: 134.5},
			configuredGiB: 256, usedGiB: 209.92,
			groups: []workloadGroupSeed{
				{name: "etl-nightly", priority: WorkloadPriorityHigh, quotaSlots: 64, usedSlots: 60, quotaConcurrency: 16, usedConcurrency: 15, note: "夜间批处理主负载。"},
				{name: "etl-heavy-shuffle", priority: WorkloadPriorityNormal, quotaSlots: 24, usedSlots: 26, quotaConcurrency: 8, usedConcurrency: 9, note: "重 Shuffle 作业已超出配额。"},
			},
			autoScale: autoScaleSeed{
				current: 2, target: 2, min: 2, max: 6,
				events: []autoScaleEventSeed{
					{ago: 11 * 24 * time.Hour, direction: AutoScaleDirectionOut, reason: "回填任务排队", duration: 118 * time.Second, clustersFrom: 1, clustersTo: 2},
					{ago: 5 * 24 * time.Hour, direction: AutoScaleDirectionIn, reason: "回填完成释放集群", duration: 47 * time.Second, clustersFrom: 2, clustersTo: 1},
					{ago: 4 * 24 * time.Hour, direction: AutoScaleDirectionOut, reason: "新增宽表聚合任务", duration: 132 * time.Second, clustersFrom: 1, clustersTo: 2},
				},
			},
			timeline: timelineSeed{
				baseP95Ms: 2400, baseQueueMs: 300, peakP95Ms: 5600, peakQueueMs: 12_000,
				stressStartAgo: 6 * 24 * time.Hour,
			},
			costKeys: []string{"wh-etl-medium", "spark-batch"},
			note:     "批处理形态：CPU 与 Spill 同时高，且排队持续；建议先处理每查询内存与分区粒度。",
		},
		{
			id: "wh-finance-small", name: "财务结算 · 过度规格", size: "L",
			vcpuPerCluster: 32, memoryGiBPerCluster: 256,
			owner: "陈静", environment: "prod", status: WarehouseStatusRunning,
			runningQueries: 1, queuedQueries: 0, maxConcurrency: 16, averageQueueMs: 0,
			lastActivityAgo: 4 * time.Minute,
			slots:           [3]int{64, 6, 3},
			metrics: map[ResourceKind]resourceSample{
				ResourceKindCPU:     {utilization: 0.06, absoluteValue: 1.92, capacityValue: 32, absoluteUnit: "vCPU", capacityUnit: "vCPU", note: "只有月末结算窗口有短时负载。"},
				ResourceKindMemory:  {utilization: 0.11, absoluteValue: 28.16, capacityValue: 256, absoluteUnit: "GiB", capacityUnit: "GiB", note: "内存远低于配置。"},
				ResourceKindDisk:    {utilization: 0.04, absoluteValue: 102, capacityValue: 2560, absoluteUnit: "GiB", capacityUnit: "GiB", note: "没有大范围重写。"},
				ResourceKindNetwork: {utilization: 0.02, absoluteValue: 16, capacityValue: 800, absoluteUnit: "MiB/s", capacityUnit: "MiB/s", note: "读取量小。"},
				ResourceKindSpill:   {utilization: 0, absoluteValue: 0, capacityValue: 256, absoluteUnit: "GiB", capacityUnit: "GiB", note: "没有 Spill。"},
			},
			storage:       objectStorageSample{requestsPerSecond: 38, requestCount: 3_283_200, errorCount: 12, throttledCount: 0, readP50Ms: 6.1, readP95Ms: 14.2, writeP50Ms: 9.4, writeP95Ms: 21.8},
			configuredGiB: 256, usedGiB: 28.16,
			groups: []workloadGroupSeed{
				{name: "finance-close", priority: WorkloadPriorityHigh, quotaSlots: 32, usedSlots: 3, quotaConcurrency: 8, usedConcurrency: 1, note: "仅月末结算窗口使用。"},
				{name: "finance-adhoc", priority: WorkloadPriorityLow, quotaSlots: 16, usedSlots: 1, quotaConcurrency: 4, usedConcurrency: 1, note: "偶发核对查询。"},
			},
			autoScale: autoScaleSeed{
				current: 1, target: 1, min: 1, max: 4,
				events: []autoScaleEventSeed{
					{ago: 8 * 24 * time.Hour, direction: AutoScaleDirectionIn, reason: "结算窗口结束后释放空闲集群", duration: 52 * time.Second, clustersFrom: 2, clustersTo: 1},
				},
			},
			timeline: timelineSeed{
				baseP95Ms: 280, baseQueueMs: 25, peakP95Ms: 900, peakQueueMs: 600,
				stressStartAgo: 13 * 24 * time.Hour, stressEndAgo: 8 * 24 * time.Hour,
				events: []timelineEventSeed{
					{
						ago: 10 * 24 * time.Hour, kind: TimelineEventResize,
						title:    "规格调整 · M → L",
						detail:   "为月末结算临时提高规格，结算结束后未回退：这是当前长期低利用的历史原因。",
						sizeFrom: "M", sizeTo: "L",
					},
				},
			},
			costKeys: []string{"wh-finance-l"},
			note:     "长期低利用：规格 L 但 CPU 与 Slot 长期低于 10%，属于规格过大，而不是短期波动。",
		},
		{
			id: "wh-serverless-scan", name: "Serverless 扫描 · 已挂起", size: "XS",
			vcpuPerCluster: 4, memoryGiBPerCluster: 16,
			owner: "张伟", environment: "staging", status: WarehouseStatusSuspended,
			runningQueries: 0, queuedQueries: 0, maxConcurrency: 12, averageQueueMs: 0,
			lastActivityAgo: 6 * 24 * time.Hour,
			configuredGiB:   16,
			costKeys:        []string{"wh-serverless-scan", "serverless-analytics"},
			suspended:       true,
			note:            "已挂起 6 天：多数区块未采集，只保留规格推算的配置容量。",
		},
	}
}

// buildDemoWarehouse 按种子装配详情与时间线。
func buildDemoWarehouse(seed warehouseSeed, now time.Time) (WarehouseDetail, warehouseTimelineData) {
	summary := WarehouseSummary{
		ID:                  seed.id,
		Name:                seed.name,
		Size:                strings.ToUpper(seed.size),
		SizeLabel:           sizeLabelOf(seed.size, seed.vcpuPerCluster, seed.memoryGiBPerCluster),
		VCPUPerCluster:      seed.vcpuPerCluster,
		MemoryGiBPerCluster: seed.memoryGiBPerCluster,
		Owner:               seed.owner,
		Environment:         seed.environment,
		Status:              seed.status,
		StatusLabel:         WarehouseStatusLabel(seed.status),
		RunningQueries:      seed.runningQueries,
		QueuedQueries:       seed.queuedQueries,
		MaxConcurrency:      seed.maxConcurrency,
		AverageQueueMs:      seed.averageQueueMs,
		LastActivityAt:      demoWarehouseTime(now, seed.lastActivityAgo),
		TimeBasis:           WarehouseDemoClockNote,
		Note:                seed.note,
		Evidence:            demoWarehouseEvidence(fmt.Sprintf("Warehouse 列表行 · %s · 规格与队列（演示）", seed.id), ""),
	}
	detail := WarehouseDetail{
		Warehouse: summary,
		CostLink: WarehouseCostLink{
			AttributionKeys: append([]string(nil), seed.costKeys...),
			CostEndpoint:    "/api/v1/costs?groupBy=project&basis=estimate",
			CostGroupBy:     "project",
			Note:            "成本域按 CostAttribution.warehouse 携带该归集键；Warehouse 页面只给关联口径，不重建仓库级金额。",
			Evidence:        demoWarehouseEvidence("Warehouse ↔ 成本归集键（演示）", ""),
		},
		Note:     WarehouseTelemetryNote,
		Evidence: demoWarehouseEvidence(fmt.Sprintf("Warehouse 详情 · %s（演示）", seed.id), ""),
	}

	if seed.suspended {
		suspendedReason := fmt.Sprintf("Warehouse 已挂起 %s：控制面没有采集运行态数据，本区块保持未采集。", formatWarehouseDuration(int64(seed.lastActivityAgo/time.Millisecond)))
		detail.AutoScale = AutoScaleState{
			WarehouseBlockState: WarehouseBlockState{State: DataStateNotCollected, Reason: suspendedReason},
			Note:                "挂起后不再有扩缩容事件。",
			Evidence:            demoWarehouseEvidence("Auto-scale 状态 · 未采集（演示）", ""),
		}
		detail.Slots = SlotState{
			WarehouseBlockState: WarehouseBlockState{State: DataStateNotCollected, Reason: suspendedReason},
			Unit:                "slot",
			UtilizationNote:     "未采集 slot，不能给出利用率。",
			ConsistencyNote:     "未采集，不能推断已配置 / 已分配 / 实际利用。",
			Evidence:            demoWarehouseEvidence("Slot 口径 · 未采集（演示）", "slot"),
		}
		detail.Resources = ResourceUsage{
			WarehouseBlockState: WarehouseBlockState{State: DataStateNotCollected, Reason: suspendedReason},
			Metrics:             []ResourceMetric{},
			Combinations:        []ResourceCombination{},
			Flags:               []string{},
			JointNote:           "未采集资源，无法做联合分析，也不生成任何资源组合结论。",
			Evidence:            demoWarehouseEvidence("资源联合分析 · 未采集（演示）", ""),
		}
		detail.ObjectStorage = ObjectStorageStats{
			WarehouseBlockState: WarehouseBlockState{State: DataStateNotCollected, Reason: suspendedReason},
			Provider:            "RustFS / S3 兼容对象存储",
			SourceDescription:   "未采集",
			Note:                "挂起后没有 Warehouse 侧对象存储请求，不能填 0 冒充已采集。",
			Evidence:            demoWarehouseEvidence("对象存储请求口径 · 未采集（演示）", ""),
		}
		detail.Capacity = CapacityBreakdown{
			WarehouseBlockState: WarehouseBlockState{
				State:  DataStateCollected,
				Reason: "已挂起：只保留规格与集群数推算的配置容量；已用与可用容量未采集。",
			},
			Dimension: "Warehouse 计算内存（当前集群）",
			Configured: CapacityFigure{
				Value:    seed.configuredGiB,
				Unit:     "GiB",
				Evidence: demoWarehouseEvidence("配置容量 · 规格 × 集群数推算（演示）", "GiB"),
			},
			Utilization:    0,
			SeparationNote: "配置 / 可用 / 已用容量分别列示：挂起时可用与已用未采集，不能当成 0，也不能与配置容量合并。",
			Note:           "挂起后已用与可用容量停止采集；配置容量仍按规格声明保留。",
			Evidence:       demoWarehouseEvidence("容量三分口径 · 仅配置可用（演示）", "GiB"),
		}
		detail.WorkloadGroups = WorkloadGroupBlock{
			WarehouseBlockState: WarehouseBlockState{State: DataStateNotCollected, Reason: suspendedReason},
			Groups:              []WorkloadGroup{},
			Note:                "挂起后没有运行中的工作负载组用量。",
			Evidence:            demoWarehouseEvidence("工作负载组 · 未采集（演示）", ""),
		}
		detail.Recommendations = RecommendationBlock{
			WarehouseBlockState: WarehouseBlockState{
				State:  DataStateNotCollected,
				Reason: "数据不足：挂起后没有资源与排队数据，不生成确定结论（路线图 12.2）。",
			},
			Items:             []CapacityRecommendation{},
			NoChangesExecuted: true,
			Declaration:       WarehouseSuggestionDeclaration,
			Note:              "资料不足时不给出容量建议；这本身不是“没有容量问题”的结论。",
			Evidence:          demoWarehouseEvidence("容量建议 · 未采集（演示）", ""),
		}
		timeline := warehouseTimelineData{
			available: false,
			reason:    fmt.Sprintf("Warehouse 已挂起 %s：挂起期间没有资源变更事件，也没有查询性能采样，时间线未采集。", formatWarehouseDuration(int64(seed.lastActivityAgo/time.Millisecond))),
		}
		return detail, timeline
	}

	detail.AutoScale = buildDemoAutoScale(seed, now)
	detail.Slots = buildSlotState(seed.slots[0], seed.slots[1], seed.slots[2])
	detail.Resources = buildDemoResourceUsage(seed)
	detail.ObjectStorage = buildDemoObjectStorage(seed)
	detail.Capacity = buildDemoCapacity(seed)
	detail.WorkloadGroups = buildDemoWorkloadGroups(seed)
	detail.Recommendations = RecommendationBlock{
		WarehouseBlockState: WarehouseBlockState{State: DataStateCollected},
		Items:               buildCapacityRecommendations(detail.Warehouse, detail.AutoScale, detail.Slots, detail.Resources, detail.Capacity),
		NoChangesExecuted:   true,
		Declaration:         WarehouseSuggestionDeclaration,
		Note:                "建议由固定阈值规则生成；本页不执行任何扩缩容、规格调整或配额变更。",
		Evidence:            demoWarehouseEvidence("容量建议 · 规则判定（演示）", ""),
	}
	timeline := buildDemoTimeline(seed, now)
	return detail, timeline
}

// demoWarehouseTime 把“距今多久”换算成演示时间指针。
func demoWarehouseTime(now time.Time, ago time.Duration) *time.Time {
	at := now.Add(-ago).UTC()
	return &at
}

// buildDemoAutoScale 装配 Auto-scale 区块，事件按时间倒序。
func buildDemoAutoScale(seed warehouseSeed, now time.Time) AutoScaleState {
	events := make([]AutoScaleEvent, 0, len(seed.autoScale.events))
	for index, event := range seed.autoScale.events {
		events = append(events, AutoScaleEvent{
			ID:             fmt.Sprintf("%s-autoscale-%02d", seed.id, index+1),
			At:             now.Add(-event.ago).UTC(),
			Direction:      event.direction,
			DirectionLabel: AutoScaleDirectionLabel(event.direction),
			Reason:         event.reason,
			DurationMs:     int64(event.duration / time.Millisecond),
			ClustersFrom:   event.clustersFrom,
			ClustersTo:     event.clustersTo,
			Evidence:       demoWarehouseEvidence(fmt.Sprintf("Auto-scale 事件 · %s → %d 集群（演示）", AutoScaleDirectionLabel(event.direction), event.clustersTo), "cluster"),
		})
	}
	sort.SliceStable(events, func(left, right int) bool {
		if !events[left].At.Equal(events[right].At) {
			return events[left].At.After(events[right].At)
		}
		return events[left].ID > events[right].ID
	})
	stateLabel := "稳定"
	if seed.autoScale.inProgress {
		stateLabel = fmt.Sprintf("扩缩容中 · %d → %d 集群", seed.autoScale.current, seed.autoScale.target)
	}
	return AutoScaleState{
		WarehouseBlockState: WarehouseBlockState{State: DataStateCollected},
		CurrentClusters:     seed.autoScale.current,
		TargetClusters:      seed.autoScale.target,
		MinClusters:         seed.autoScale.min,
		MaxClusters:         seed.autoScale.max,
		InProgress:          seed.autoScale.inProgress,
		StateLabel:          stateLabel,
		Events:              events,
		EventCount:          len(events),
		Note:                "集群数由 Auto-scale 规则调整；事件按时间倒序，最近一次在最前。",
		Evidence:            demoWarehouseEvidence("Auto-scale 状态与事件（演示）", "cluster"),
	}
}

// buildDemoResourceUsage 装配资源联合分析区块。
func buildDemoResourceUsage(seed warehouseSeed) ResourceUsage {
	metrics := make([]ResourceMetric, 0, len(ResourceKinds()))
	for _, kind := range ResourceKinds() {
		sample, ok := seed.metrics[kind]
		if !ok {
			continue
		}
		elevated, critical := WarehouseResourceThreshold(kind)
		signal := resourceSignalOf(kind, sample.utilization)
		metrics = append(metrics, ResourceMetric{
			Kind:              kind,
			Label:             ResourceKindLabel(kind),
			Utilization:       round4(sample.utilization),
			Threshold:         elevated,
			CriticalThreshold: critical,
			Signal:            signal,
			SignalLabel:       ResourceSignalLabel(signal),
			AbsoluteValue:     round2(sample.absoluteValue),
			AbsoluteUnit:      sample.absoluteUnit,
			CapacityValue:     round2(sample.capacityValue),
			CapacityUnit:      sample.capacityUnit,
			Note:              sample.note,
			Evidence:          demoWarehouseEvidence(fmt.Sprintf("%s 利用率与绝对量 · %s（演示）", ResourceKindLabel(kind), WarehouseObjectStorageWindow), ""),
		})
	}
	combinations := evaluateResourceCombinations(metrics)
	return ResourceUsage{
		WarehouseBlockState: WarehouseBlockState{State: DataStateCollected},
		Metrics:             metrics,
		Combinations:        combinations,
		Flags:               resourceFlags(metrics, combinations),
		JointNote:           "单一利用率不足以解释性能：每个维度同时给出绝对量，并对 CPU / 内存 / 磁盘 / 网络 / Spill 做成对阈值判定。",
		Evidence:            demoWarehouseEvidence("资源联合分析 · CPU / 内存 / 磁盘 / 网络 / Spill（演示）", ""),
	}
}

// buildDemoObjectStorage 装配对象存储请求口径。
func buildDemoObjectStorage(seed warehouseSeed) ObjectStorageStats {
	sample := seed.storage
	var errorRate, throttleRate float64
	if sample.requestCount > 0 {
		errorRate = round6(float64(sample.errorCount) / float64(sample.requestCount))
		throttleRate = round6(float64(sample.throttledCount) / float64(sample.requestCount))
	}
	return ObjectStorageStats{
		WarehouseBlockState: WarehouseBlockState{State: DataStateCollected},
		Provider:            "RustFS / S3 兼容对象存储",
		SourceDescription:   "RustFS / S3 兼容对象存储 · 服务端访问日志汇总（演示构造）",
		RequestsPerSecond:   sample.requestsPerSecond,
		RequestCount:        sample.requestCount,
		ErrorCount:          sample.errorCount,
		ErrorRate:           errorRate,
		ThrottledCount:      sample.throttledCount,
		ThrottleRate:        throttleRate,
		ReadLatencyP50Ms:    sample.readP50Ms,
		ReadLatencyP95Ms:    sample.readP95Ms,
		WriteLatencyP50Ms:   sample.writeP50Ms,
		WriteLatencyP95Ms:   sample.writeP95Ms,
		Note:                "错误率与限流率都由原始计数换算；请求量是 Warehouse 侧对象存储访问，不是整个集群的全部流量。",
		Evidence:            demoWarehouseEvidence(fmt.Sprintf("对象存储请求口径 · %s（演示）", WarehouseObjectStorageWindow), ""),
	}
}

// round6 保留 6 位小数。
func round6(value float64) float64 {
	return math.Round(value*1_000_000) / 1_000_000
}

// buildDemoCapacity 装配容量三分口径：配置 / 可用 / 已用分别给出，不合并。
func buildDemoCapacity(seed warehouseSeed) CapacityBreakdown {
	configured := CapacityFigure{
		Value:    round2(seed.configuredGiB),
		Unit:     "GiB",
		Evidence: demoWarehouseEvidence("配置容量 · 当前集群数 × 单集群内存（演示）", "GiB"),
	}
	used := &CapacityFigure{
		Value:    round2(seed.usedGiB),
		Unit:     "GiB",
		Evidence: demoWarehouseEvidence("已用容量 · Warehouse 内存占用（演示）", "GiB"),
	}
	availableValue := round2(seed.configuredGiB - seed.usedGiB)
	if availableValue < 0 {
		availableValue = 0
	}
	available := &CapacityFigure{
		Value:    availableValue,
		Unit:     "GiB",
		Evidence: demoWarehouseEvidence("可用容量 = 配置容量 − 已用容量（演示推算）", "GiB"),
	}
	utilization := 0.0
	if seed.configuredGiB > 0 {
		utilization = round4(seed.usedGiB / seed.configuredGiB)
	}
	return CapacityBreakdown{
		WarehouseBlockState: WarehouseBlockState{State: DataStateCollected},
		Dimension:           "Warehouse 计算内存（当前集群）",
		Configured:          configured,
		Available:           available,
		Used:                used,
		Utilization:         utilization,
		SeparationNote:      "配置容量、可用容量、已用容量是三个独立口径；前端必须分三行展示，禁止相加或合并成一个“总容量”。",
		Note:                "配置容量来自规格 × 当前集群数；已用容量来自演示内存占用；可用容量是按前两者推算的演示值。",
		Evidence:            demoWarehouseEvidence("容量三分口径 · 配置 / 可用 / 已用（演示）", "GiB"),
	}
}

// buildDemoWorkloadGroups 装配工作负载组区块。
func buildDemoWorkloadGroups(seed warehouseSeed) WorkloadGroupBlock {
	groups := make([]WorkloadGroup, 0, len(seed.groups))
	for _, group := range seed.groups {
		usageRatio := 0.0
		if group.quotaSlots > 0 {
			usageRatio = round4(float64(group.usedSlots) / float64(group.quotaSlots))
		}
		overQuota := group.usedSlots > group.quotaSlots
		overQuotaNote := "未超配额。"
		if overQuota {
			overQuotaNote = fmt.Sprintf("已超配额：用量 %d > 配额 %d 个 slot（超出 %d）。", group.usedSlots, group.quotaSlots, group.usedSlots-group.quotaSlots)
		}
		groups = append(groups, WorkloadGroup{
			Name:             group.name,
			Priority:         group.priority,
			PriorityLabel:    WorkloadPriorityLabel(group.priority),
			QuotaSlots:       group.quotaSlots,
			UsedSlots:        group.usedSlots,
			QuotaConcurrency: group.quotaConcurrency,
			UsedConcurrency:  group.usedConcurrency,
			UsageRatio:       usageRatio,
			OverQuota:        overQuota,
			OverQuotaNote:    overQuotaNote,
			Note:             group.note,
			Evidence:         demoWarehouseEvidence(fmt.Sprintf("工作负载组 · %s · 优先级与配额（演示）", group.name), "slot"),
		})
	}
	return WorkloadGroupBlock{
		WarehouseBlockState: WarehouseBlockState{State: DataStateCollected},
		Groups:              groups,
		Note:                "超配额表示当前用量高于配额；配额是否强制由 Warehouse 策略决定，本页只展示判定结果。",
		Evidence:            demoWarehouseEvidence("工作负载组 · 优先级 / 配额 / 用量（演示）", "slot"),
	}
}

// buildDemoTimeline 装配演示时间线：由 Auto-scale 事件 + 规格事件与性能采样合并。
func buildDemoTimeline(seed warehouseSeed, now time.Time) warehouseTimelineData {
	events := make([]ResourceTimelineEvent, 0, len(seed.autoScale.events)+len(seed.timeline.events))
	for index, event := range seed.autoScale.events {
		clustersFrom := event.clustersFrom
		clustersTo := event.clustersTo
		kind := TimelineEventScaleIn
		if event.direction == AutoScaleDirectionOut {
			kind = TimelineEventScaleOut
		}
		events = append(events, ResourceTimelineEvent{
			ID:           fmt.Sprintf("%s-timeline-scale-%02d", seed.id, index+1),
			At:           now.Add(-event.ago).UTC(),
			Kind:         kind,
			KindLabel:    TimelineEventKindLabel(kind),
			Title:        fmt.Sprintf("%s · %d → %d 集群", TimelineEventKindLabel(kind), event.clustersFrom, event.clustersTo),
			Detail:       event.reason,
			ClustersFrom: &clustersFrom,
			ClustersTo:   &clustersTo,
			Source:       TimelineSourceDemo,
			SourceLabel:  TimelineSourceKindLabel(TimelineSourceDemo),
			Evidence:     demoWarehouseEvidence(fmt.Sprintf("资源变更事件 · %s（演示）", TimelineEventKindLabel(kind)), ""),
		})
	}
	for index, event := range seed.timeline.events {
		events = append(events, ResourceTimelineEvent{
			ID:          fmt.Sprintf("%s-timeline-extra-%02d", seed.id, index+1),
			At:          now.Add(-event.ago).UTC(),
			Kind:        event.kind,
			KindLabel:   TimelineEventKindLabel(event.kind),
			Title:       event.title,
			Detail:      event.detail,
			SizeFrom:    event.sizeFrom,
			SizeTo:      event.sizeTo,
			Source:      TimelineSourceDemo,
			SourceLabel: TimelineSourceKindLabel(TimelineSourceDemo),
			Evidence:    demoWarehouseEvidence(fmt.Sprintf("资源变更事件 · %s（演示）", TimelineEventKindLabel(event.kind)), ""),
		})
	}
	sort.SliceStable(events, func(left, right int) bool {
		if !events[left].At.Equal(events[right].At) {
			return events[left].At.Before(events[right].At)
		}
		return events[left].ID < events[right].ID
	})

	performance := buildDemoPerformance(seed, now)
	coverageFrom := performance[0].At
	coverageTo := performance[len(performance)-1].At
	performanceSource := TimelineSource{
		Kind:          TimelineSourceDemo,
		Label:         "演示时间轴",
		Window:        fmt.Sprintf("最近 %d 天 · %s 采样间隔（演示构造）", int(WarehouseTimelineCoverage.Hours()/24), WarehouseTimelineSampleInterval),
		Granularity:   WarehouseTimelineSampleInterval.String(),
		Retention:     fmt.Sprintf("最近 %d 天（演示数据）", int(WarehouseTimelineCoverage.Hours()/24)),
		CoverageStart: &coverageFrom,
		CoverageEnd:   &coverageTo,
		IsRealTime:    false,
		Note:          "演示数据：不是 runtime 会话采样，也不是持久历史；覆盖窗口由演示采样点首末时间确定。",
		Evidence:      demoWarehouseEvidence("时间线性能来源 · 演示构造采样（非 runtime）", "ms"),
	}
	eventSource := TimelineSource{
		Kind:       TimelineSourceDemo,
		Label:      "演示资源变更事件",
		Window:     "资源变更事件 · 演示时间轴",
		Retention:  fmt.Sprintf("最近 %d 天（演示数据）", int(WarehouseTimelineCoverage.Hours()/24)),
		IsRealTime: false,
		Note:       "演示数据：资源变更事件是构造值，不代表真实扩缩容操作。",
		Evidence:   demoWarehouseEvidence("时间线资源事件来源 · 演示构造", ""),
	}
	return warehouseTimelineData{
		available:    true,
		events:       events,
		performance:  performance,
		eventSource:  eventSource,
		source:       performanceSource,
		coverageFrom: &coverageFrom,
		coverageTo:   &coverageTo,
	}
}

// buildDemoPerformance 生成演示性能采样点。压力窗口内的 P95 延迟与排队时长按
// 三角波（上升—保持—下降）逼近峰值；其余时间贴近基线。
func buildDemoPerformance(seed warehouseSeed, now time.Time) []TimelinePerformancePoint {
	count := int(WarehouseTimelineCoverage / WarehouseTimelineSampleInterval)
	if seed.timeline.sampleCount > 0 {
		count = seed.timeline.sampleCount
	}
	start := now.Add(-WarehouseTimelineCoverage).UTC()
	points := make([]TimelinePerformancePoint, 0, count+1)
	for index := 0; index <= count; index++ {
		at := start.Add(time.Duration(index) * WarehouseTimelineSampleInterval)
		factor := seed.timeline.stressFactor(at, now)
		wave := 1 + 0.05*math.Sin(float64(index)*0.9)
		p95 := int64(float64(seed.timeline.baseP95Ms) + float64(seed.timeline.peakP95Ms-seed.timeline.baseP95Ms)*factor*wave)
		queue := int64(float64(seed.timeline.baseQueueMs) + float64(seed.timeline.peakQueueMs-seed.timeline.baseQueueMs)*factor*wave)
		if p95 < 0 {
			p95 = 0
		}
		if queue < 0 {
			queue = 0
		}
		points = append(points, TimelinePerformancePoint{
			At:             at,
			P95LatencyMs:   p95,
			AverageQueueMs: queue,
			SampleCount:    24 + index%7,
			Source:         TimelineSourceDemo,
			SourceLabel:    TimelineSourceKindLabel(TimelineSourceDemo),
			Evidence:       demoWarehouseEvidence(fmt.Sprintf("查询性能采样 · %s 粒度 · P95 延迟与平均排队（演示）", WarehouseTimelineSampleInterval), "ms"),
		})
	}
	return points
}

// stressFactor 计算采样时刻的压力系数（0..1）。
func (seed timelineSeed) stressFactor(at, now time.Time) float64 {
	if seed.peakP95Ms <= seed.baseP95Ms && seed.peakQueueMs <= seed.baseQueueMs {
		return 0
	}
	start := now.Add(-seed.stressStartAgo)
	end := now
	if seed.stressEndAgo > 0 {
		end = now.Add(-seed.stressEndAgo)
	}
	if at.Before(start) || at.After(end) {
		return 0
	}
	span := end.Sub(start)
	if span <= 0 {
		return 1
	}
	progress := at.Sub(start).Seconds() / span.Seconds()
	switch {
	case progress < 0.25:
		return progress / 0.25
	case progress > 0.85:
		return (1 - progress) / 0.15
	default:
		return 1
	}
}

// demoWarehouses 构造 Warehouse 演示域。
func demoWarehouses(now time.Time) *warehouseDomain {
	seeds := demoWarehouseSeeds()
	domain := &warehouseDomain{
		order:     make([]string, 0, len(seeds)),
		details:   make(map[string]WarehouseDetail, len(seeds)),
		timelines: make(map[string]warehouseTimelineData, len(seeds)),
	}
	for _, seed := range seeds {
		detail, timeline := buildDemoWarehouse(seed, now)
		domain.order = append(domain.order, seed.id)
		domain.details[seed.id] = detail
		domain.timelines[seed.id] = timeline
	}
	return domain
}

// ---------------------------------------------------------------------------
// 状态查询接口
// ---------------------------------------------------------------------------

// Warehouses 返回 Warehouse 列表。列表只包含摘要字段，详情走独立 GET。
func (s *State) Warehouses() Collection[WarehouseSummary] {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := make([]WarehouseSummary, 0, len(s.warehouses.order))
	for _, id := range s.warehouses.order {
		summary := s.warehouses.details[id].Warehouse
		summary.LastActivityAt = cloneWarehouseTime(summary.LastActivityAt)
		items = append(items, summary)
	}
	return NewCollection(items, demoWarehouseEvidence("Warehouse 列表 · 全部演示 Warehouse（含挂起）", ""))
}

// WarehouseDetailByID 返回单个 Warehouse 的完整详情（深拷贝）。
func (s *State) WarehouseDetailByID(id string) (WarehouseDetail, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	detail, ok := s.warehouses.details[strings.TrimSpace(id)]
	if !ok {
		return WarehouseDetail{}, ErrWarehouseUnknown
	}
	return cloneWarehouseDetail(detail), nil
}

// WarehouseTimeline 返回资源变更 × 查询性能叠加时间线。
// 已挂起的 Warehouse 返回 not-collected；窗口内没有数据时返回 empty，
// 两种情况都不会伪造一条平线。
func (s *State) WarehouseTimeline(id string, query WarehouseTimelineQuery) (Record[ResourceTimeline], error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	detail, ok := s.warehouses.details[strings.TrimSpace(id)]
	if !ok {
		return Record[ResourceTimeline]{}, ErrWarehouseUnknown
	}
	data, ok := s.warehouses.timelines[strings.TrimSpace(id)]
	if !ok {
		return Record[ResourceTimeline]{}, ErrWarehouseUnknown
	}
	evidence := demoWarehouseEvidence(fmt.Sprintf("资源变更 × 查询性能叠加时间线 · %s ~ %s（演示）",
		query.From.UTC().Format("2006-01-02 15:04"), query.To.UTC().Format("2006-01-02 15:04")), "")
	if !data.available {
		return NewMissingRecord[ResourceTimeline](DataStateNotCollected, data.reason, evidence)
	}
	events, performance := filterWarehouseTimeline(data.events, data.performance, query.From, query.To)
	if len(events) == 0 && len(performance) == 0 {
		reason := "所选窗口内没有任何资源变更事件或性能采样；不返回零值时间线。"
		return Record[ResourceTimeline]{
			State:      DataStateEmpty,
			Value:      nil,
			Evidence:   evidence,
			Reason:     reason,
			ObservedAt: evidence.ObservedAt,
		}, nil
	}
	points := mergeWarehouseTimeline(events, performance)
	windowLabel := fmt.Sprintf("%s ~ %s", query.From.UTC().Format("2006-01-02 15:04"), query.To.UTC().Format("2006-01-02 15:04"))
	coverageNote := fmt.Sprintf("性能采样覆盖窗口：%s ~ %s（%s 粒度 · %d 个采样点 · 演示数据）；本次窗口命中 %d 个采样点、%d 个资源事件。",
		data.coverageFrom.UTC().Format("2006-01-02 15:04"),
		data.coverageTo.UTC().Format("2006-01-02 15:04"),
		WarehouseTimelineSampleInterval,
		len(data.performance),
		len(performance),
		len(events),
	)
	timeline := ResourceTimeline{
		WarehouseID:       detail.Warehouse.ID,
		WarehouseName:     detail.Warehouse.Name,
		From:              query.From.UTC(),
		To:                query.To.UTC(),
		WindowLabel:       windowLabel,
		Events:            events,
		Performance:       performance,
		Points:            points,
		EventSource:       cloneTimelineSource(data.eventSource),
		PerformanceSource: cloneTimelineSource(data.source),
		CoverageNote:      coverageNote,
		MergeNote:         "资源变更事件与性能采样共用同一时间轴，按时间升序合并；同一时刻先资源事件再性能采样。",
		IsRealTime:        false,
		TelemetryNote:     WarehouseTelemetryNote,
		Source:            WarehouseDemoSource,
		Note:              "两侧数据都是演示构造：资源事件侧给出事件时间与来源，性能侧给出采样时间、覆盖窗口与来源。",
		Evidence:          evidence,
	}
	return NewRecord(&timeline, evidence), nil
}

// ---------------------------------------------------------------------------
// 深拷贝
// ---------------------------------------------------------------------------

// cloneWarehouseTime 深拷贝时间指针。
func cloneWarehouseTime(in *time.Time) *time.Time {
	if in == nil {
		return nil
	}
	value := *in
	return &value
}

// cloneCapacityFigureLocal 深拷贝容量数值。
func cloneCapacityFigureLocal(in *CapacityFigure) *CapacityFigure {
	if in == nil {
		return nil
	}
	figure := *in
	return &figure
}

// cloneTimelineSource 深拷贝来源元数据中的时间指针。
func cloneTimelineSource(in TimelineSource) TimelineSource {
	out := in
	out.CoverageStart = cloneWarehouseTime(in.CoverageStart)
	out.CoverageEnd = cloneWarehouseTime(in.CoverageEnd)
	return out
}

// cloneWarehouseEvent 深拷贝资源事件。
func cloneWarehouseEvent(in ResourceTimelineEvent) ResourceTimelineEvent {
	out := in
	if in.ClustersFrom != nil {
		value := *in.ClustersFrom
		out.ClustersFrom = &value
	}
	if in.ClustersTo != nil {
		value := *in.ClustersTo
		out.ClustersTo = &value
	}
	return out
}

// cloneWarehouseTimelinePoint 深拷贝合并行中的数值指针。
func cloneWarehouseTimelinePoint(in ResourceTimelinePoint) ResourceTimelinePoint {
	out := in
	if in.P95LatencyMs != nil {
		value := *in.P95LatencyMs
		out.P95LatencyMs = &value
	}
	if in.AverageQueueMs != nil {
		value := *in.AverageQueueMs
		out.AverageQueueMs = &value
	}
	return out
}

// cloneWarehouseDetail 深拷贝详情：切片、指针与容量数值都不能与内部演示状态共享。
func cloneWarehouseDetail(in WarehouseDetail) WarehouseDetail {
	out := in
	out.Warehouse.LastActivityAt = cloneWarehouseTime(in.Warehouse.LastActivityAt)
	out.AutoScale.Events = append([]AutoScaleEvent(nil), in.AutoScale.Events...)
	out.Resources.Metrics = append([]ResourceMetric(nil), in.Resources.Metrics...)
	out.Resources.Combinations = append([]ResourceCombination(nil), in.Resources.Combinations...)
	for index := range out.Resources.Combinations {
		out.Resources.Combinations[index].Metrics = append([]ResourceKind(nil), in.Resources.Combinations[index].Metrics...)
	}
	out.Resources.Flags = append([]string(nil), in.Resources.Flags...)
	out.Capacity.Available = cloneCapacityFigureLocal(in.Capacity.Available)
	out.Capacity.Used = cloneCapacityFigureLocal(in.Capacity.Used)
	out.WorkloadGroups.Groups = append([]WorkloadGroup(nil), in.WorkloadGroups.Groups...)
	out.Recommendations.Items = append([]CapacityRecommendation(nil), in.Recommendations.Items...)
	for index := range out.Recommendations.Items {
		out.Recommendations.Items[index].DataBasis = append([]string(nil), in.Recommendations.Items[index].DataBasis...)
	}
	out.CostLink.AttributionKeys = append([]string(nil), in.CostLink.AttributionKeys...)
	return out
}
