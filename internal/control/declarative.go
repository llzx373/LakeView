package control

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 步骤 16：动态表、物化视图与声明式刷新（路线图 5.2.5）。
//
// 本文件只处理声明式对象域：对象定义、依赖、刷新模式与原因、Target Lag 与实际新鲜度、
// 调度与失败、刷新历史、一致性快照、冻结与回填、按对象归集的刷新成本，以及
// 只登记不执行的手动刷新 / 暂停 / 恢复申请。
//
// 四条不可破坏的边界（路线图 3.1、3.3、12.3）：
//  1. 全部数据都是内置演示数据：origin=demo、source=内置声明式刷新演示数据、
//     observedAt 为空、isEstimate=true。定义 SQL 是演示定义，不代表远端已创建。
//  2. 定义、意图、执行、验证必须分开：对象定义不等于刷新已执行；刷新历史中一条
//     succeeded 记录也只表示演示历史中的一次执行，不等于验证了业务结果。
//  3. 手动刷新、暂停、恢复都只登记待审批申请（requiresApproval=true、executed=false、
//     state=pending），绝不调用刷新执行器、绝不改变对象状态。
//  4. 实际新鲜度必须由最近一次成功刷新时间推导，并公开推导口径；没有刷新证据时
//     返回 not-collected，不能用 0 冒充“刚刚刷新”。
//
// 四个接口全部按需返回，不进入 2 秒一次的 SSE 快照：
//
//	GET  /api/v1/declarative                    → Collection[DeclarativeObjectSummary]
//	GET  /api/v1/declarative/{id}               → Record[DeclarativeDetail]
//	GET  /api/v1/declarative/{id}/refreshes     → Collection[RefreshRun]
//	POST /api/v1/declarative/{id}/requests      → 201 Record[DeclarativeRequest]

const (
	// DeclarativeDemoSource 是声明式刷新演示域唯一允许的证据来源字符串。
	DeclarativeDemoSource = "内置声明式刷新演示数据"
	// DeclarativeDefinitionNote 区分定义与执行：定义存在不等于刷新已成功。
	DeclarativeDefinitionNote = "以下 SQL 是内置演示定义，不代表已在远端创建；定义存在不等于刷新已执行或结果已验证。"
	// DeclarativeExecutionNote 说明刷新历史与成本的执行边界。
	DeclarativeExecutionNote = "刷新历史、成本与新鲜度全部来自内置演示数据；当前未连接声明式刷新执行器，不会执行任何刷新。"
	// DeclarativeVerificationNote 区分执行与验证。
	DeclarativeVerificationNote = "刷新结果为 succeeded 只表示演示历史中的一次执行记录；本页不验证业务口径正确性或上游数据完整性。"
	// DeclarativeFreshnessDerivation 是实际新鲜度的统一推导口径。
	DeclarativeFreshnessDerivation = "actualLagSeconds = 服务端当前时间 − 最近一次成功刷新结束时间；不包含上游事件时间延迟、时区换算与时钟偏差校正。"
	// DeclarativeRequestPendingNote 是申请登记后的固定说明。
	DeclarativeRequestPendingNote = "当前未连接声明式刷新执行器：本次仅登记待审批申请（state=pending、executed=false），未执行任何刷新、暂停或恢复动作。"
	// DeclarativeRequestRiskNote 说明申请不会自动转换为审批通过或执行。
	DeclarativeRequestRiskNote = "申请登记不等于审批通过；审批通过也不等于执行完成，执行结果需要独立证据。"
	// DefaultDeclarativeRefreshLimit 是刷新历史默认返回条数。
	DefaultDeclarativeRefreshLimit = 10
	// MinDeclarativeRefreshLimit / MaxDeclarativeRefreshLimit 是 API 允许的 limit 范围。
	MinDeclarativeRefreshLimit = 1
	MaxDeclarativeRefreshLimit = 50
	// DeclarativeMaxReasonRunes 是申请原因的最大字符数。
	DeclarativeMaxReasonRunes = 500
)

// ---------------------------------------------------------------------------
// 枚举
// ---------------------------------------------------------------------------

// DeclarativeObjectType 是声明式对象类型（路线图 5.2.5）。
// 前端 web/src/declarativeRefresh.ts 的标签表按这里的枚举逐项映射。
type DeclarativeObjectType string

const (
	DeclarativeTypeDynamicTable     DeclarativeObjectType = "dynamic-table"
	DeclarativeTypeMaterializedView DeclarativeObjectType = "materialized-view"
	DeclarativeTypeStreamingTable   DeclarativeObjectType = "streaming-table"
)

// DeclarativeObjectTypes 按展示顺序列出全部对象类型。
func DeclarativeObjectTypes() []DeclarativeObjectType {
	return []DeclarativeObjectType{
		DeclarativeTypeDynamicTable,
		DeclarativeTypeMaterializedView,
		DeclarativeTypeStreamingTable,
	}
}

// Valid 判断对象类型是否属于受支持枚举。
func (t DeclarativeObjectType) Valid() bool {
	for _, candidate := range DeclarativeObjectTypes() {
		if candidate == t {
			return true
		}
	}
	return false
}

// DeclarativeObjectTypeLabel 返回对象类型中文标签；未知类型明确写「未知声明式对象」。
func DeclarativeObjectTypeLabel(objectType DeclarativeObjectType) string {
	switch objectType {
	case DeclarativeTypeDynamicTable:
		return "动态表"
	case DeclarativeTypeMaterializedView:
		return "物化视图"
	case DeclarativeTypeStreamingTable:
		return "Streaming Table"
	default:
		return "未知声明式对象"
	}
}

// DeclarativeStatus 是声明式对象状态。
type DeclarativeStatus string

const (
	DeclarativeStatusActive       DeclarativeStatus = "active"
	DeclarativeStatusPaused       DeclarativeStatus = "paused"
	DeclarativeStatusFailed       DeclarativeStatus = "failed"
	DeclarativeStatusInitializing DeclarativeStatus = "initializing"
)

// DeclarativeStatuses 按展示顺序列出全部状态。
func DeclarativeStatuses() []DeclarativeStatus {
	return []DeclarativeStatus{
		DeclarativeStatusActive,
		DeclarativeStatusInitializing,
		DeclarativeStatusPaused,
		DeclarativeStatusFailed,
	}
}

// Valid 判断状态是否属于受支持枚举。
func (s DeclarativeStatus) Valid() bool {
	for _, candidate := range DeclarativeStatuses() {
		if candidate == s {
			return true
		}
	}
	return false
}

// DeclarativeStatusLabel 返回状态中文标签；未知状态返回「未知状态」。
func DeclarativeStatusLabel(status DeclarativeStatus) string {
	switch status {
	case DeclarativeStatusActive:
		return "运行中"
	case DeclarativeStatusPaused:
		return "已暂停"
	case DeclarativeStatusFailed:
		return "刷新失败"
	case DeclarativeStatusInitializing:
		return "初始化中"
	default:
		return "未知状态"
	}
}

// RefreshMode 是声明式刷新模式。
type RefreshMode string

const (
	RefreshModeIncremental RefreshMode = "incremental"
	RefreshModeFull        RefreshMode = "full"
	RefreshModeAuto        RefreshMode = "auto"
	RefreshModeAdaptive    RefreshMode = "adaptive"
)

// RefreshModes 按「增量 → 全量 → 自动 → 自适应」列出全部模式。
func RefreshModes() []RefreshMode {
	return []RefreshMode{
		RefreshModeIncremental,
		RefreshModeFull,
		RefreshModeAuto,
		RefreshModeAdaptive,
	}
}

// Valid 判断刷新模式是否属于受支持枚举。
func (m RefreshMode) Valid() bool {
	for _, candidate := range RefreshModes() {
		if candidate == m {
			return true
		}
	}
	return false
}

// RefreshModeLabel 返回刷新模式中文标签；未知模式返回「未知刷新模式」。
func RefreshModeLabel(mode RefreshMode) string {
	switch mode {
	case RefreshModeIncremental:
		return "增量刷新"
	case RefreshModeFull:
		return "全量刷新"
	case RefreshModeAuto:
		return "自动刷新"
	case RefreshModeAdaptive:
		return "自适应刷新"
	default:
		return "未知刷新模式"
	}
}

// RefreshTrigger 是刷新触发方式。
type RefreshTrigger string

const (
	RefreshTriggerAutomatic RefreshTrigger = "automatic"
	RefreshTriggerManual    RefreshTrigger = "manual"
	RefreshTriggerBackfill  RefreshTrigger = "backfill"
)

// RefreshTriggers 按展示顺序列出全部触发方式。
func RefreshTriggers() []RefreshTrigger {
	return []RefreshTrigger{RefreshTriggerAutomatic, RefreshTriggerManual, RefreshTriggerBackfill}
}

// Valid 判断触发方式是否属于受支持枚举。
func (t RefreshTrigger) Valid() bool {
	for _, candidate := range RefreshTriggers() {
		if candidate == t {
			return true
		}
	}
	return false
}

// RefreshTriggerLabel 返回触发方式中文标签。
func RefreshTriggerLabel(trigger RefreshTrigger) string {
	switch trigger {
	case RefreshTriggerAutomatic:
		return "自动"
	case RefreshTriggerManual:
		return "手动"
	case RefreshTriggerBackfill:
		return "回填"
	default:
		return "未知触发方式"
	}
}

// RefreshResult 是一次已结束刷新的结果。
type RefreshResult string

const (
	RefreshResultSucceeded RefreshResult = "succeeded"
	RefreshResultFailed    RefreshResult = "failed"
	RefreshResultSkipped   RefreshResult = "skipped"
)

// RefreshResults 按结果顺序列出全部已结束结果。
func RefreshResults() []RefreshResult {
	return []RefreshResult{RefreshResultSucceeded, RefreshResultFailed, RefreshResultSkipped}
}

// Valid 判断刷新结果是否属于受支持枚举。
func (r RefreshResult) Valid() bool {
	for _, candidate := range RefreshResults() {
		if candidate == r {
			return true
		}
	}
	return false
}

// RefreshResultLabel 返回刷新结果中文标签。
func RefreshResultLabel(result RefreshResult) string {
	switch result {
	case RefreshResultSucceeded:
		return "成功"
	case RefreshResultFailed:
		return "失败"
	case RefreshResultSkipped:
		return "跳过"
	default:
		return "未知结果"
	}
}

// ConsistencyStatus 是一致性快照组的三态：达成、部分落后、未采集。
type ConsistencyStatus string

const (
	ConsistencyStatusConsistent   ConsistencyStatus = "consistent"
	ConsistencyStatusPartial      ConsistencyStatus = "partial"
	ConsistencyStatusNotCollected ConsistencyStatus = "not-collected"
)

// ConsistencyStatuses 按展示顺序列出三态。
func ConsistencyStatuses() []ConsistencyStatus {
	return []ConsistencyStatus{
		ConsistencyStatusConsistent,
		ConsistencyStatusPartial,
		ConsistencyStatusNotCollected,
	}
}

// Valid 判断一致性三态是否受支持。
func (s ConsistencyStatus) Valid() bool {
	for _, candidate := range ConsistencyStatuses() {
		if candidate == s {
			return true
		}
	}
	return false
}

// ConsistencyStatusLabel 返回一致性三态中文标签。
func ConsistencyStatusLabel(status ConsistencyStatus) string {
	switch status {
	case ConsistencyStatusConsistent:
		return "组内一致性已达成"
	case ConsistencyStatusPartial:
		return "组内部分落后"
	case ConsistencyStatusNotCollected:
		return "一致性未采集"
	default:
		return "未知一致性状态"
	}
}

// ConsistencyMemberState 是单个一致性成员的状态。
type ConsistencyMemberState string

const (
	ConsistencyMemberConsistent   ConsistencyMemberState = "consistent"
	ConsistencyMemberLagging      ConsistencyMemberState = "lagging"
	ConsistencyMemberNotCollected ConsistencyMemberState = "not-collected"
)

// ConsistencyMemberStates 按展示顺序列出成员状态。
func ConsistencyMemberStates() []ConsistencyMemberState {
	return []ConsistencyMemberState{
		ConsistencyMemberConsistent,
		ConsistencyMemberLagging,
		ConsistencyMemberNotCollected,
	}
}

// Valid 判断成员状态是否受支持。
func (s ConsistencyMemberState) Valid() bool {
	for _, candidate := range ConsistencyMemberStates() {
		if candidate == s {
			return true
		}
	}
	return false
}

// ConsistencyMemberStateLabel 返回成员状态中文标签。
func ConsistencyMemberStateLabel(state ConsistencyMemberState) string {
	switch state {
	case ConsistencyMemberConsistent:
		return "与组快照一致"
	case ConsistencyMemberLagging:
		return "落后于组快照"
	case ConsistencyMemberNotCollected:
		return "未采集"
	default:
		return "未知成员状态"
	}
}

// DeclarativeBackfillStatus 是声明式对象冻结与回填状态机的状态。
// 与步骤 07 的 BackfillStatus 分开：后者描述运行回填任务，本枚举额外包含 none，
// 并使用 pending-approval 表达「等待审批」。
type DeclarativeBackfillStatus string

const (
	DeclarativeBackfillNone            DeclarativeBackfillStatus = "none"
	DeclarativeBackfillPendingApproval DeclarativeBackfillStatus = "pending-approval"
	DeclarativeBackfillRunning         DeclarativeBackfillStatus = "running"
	DeclarativeBackfillCompleted       DeclarativeBackfillStatus = "completed"
	DeclarativeBackfillRejected        DeclarativeBackfillStatus = "rejected"
)

// DeclarativeBackfillStatuses 按状态机顺序列出全部状态。
func DeclarativeBackfillStatuses() []DeclarativeBackfillStatus {
	return []DeclarativeBackfillStatus{
		DeclarativeBackfillNone,
		DeclarativeBackfillPendingApproval,
		DeclarativeBackfillRunning,
		DeclarativeBackfillCompleted,
		DeclarativeBackfillRejected,
	}
}

// Valid 判断回填状态是否受支持。
func (s DeclarativeBackfillStatus) Valid() bool {
	for _, candidate := range DeclarativeBackfillStatuses() {
		if candidate == s {
			return true
		}
	}
	return false
}

// DeclarativeBackfillStatusLabel 返回回填状态中文标签。
func DeclarativeBackfillStatusLabel(status DeclarativeBackfillStatus) string {
	switch status {
	case DeclarativeBackfillNone:
		return "未登记回填"
	case DeclarativeBackfillPendingApproval:
		return "等待审批"
	case DeclarativeBackfillRunning:
		return "回填中"
	case DeclarativeBackfillCompleted:
		return "回填完成"
	case DeclarativeBackfillRejected:
		return "审批拒绝"
	default:
		return "未知回填状态"
	}
}

// ValidDeclarativeBackfillTransition 校验冻结与回填状态机：
//
//	none → pending-approval
//	pending-approval → running | rejected
//	running → completed
//	completed / rejected 为终态
//
// 只允许前进一步，禁止跳过审批或从终态回退。
func ValidDeclarativeBackfillTransition(from, to DeclarativeBackfillStatus) bool {
	switch from {
	case DeclarativeBackfillNone:
		return to == DeclarativeBackfillPendingApproval
	case DeclarativeBackfillPendingApproval:
		return to == DeclarativeBackfillRunning || to == DeclarativeBackfillRejected
	case DeclarativeBackfillRunning:
		return to == DeclarativeBackfillCompleted
	default:
		return false
	}
}

// DeclarativeRequestAction 是操作申请的动作。
type DeclarativeRequestAction string

const (
	DeclarativeRequestRefresh DeclarativeRequestAction = "refresh"
	DeclarativeRequestPause   DeclarativeRequestAction = "pause"
	DeclarativeRequestResume  DeclarativeRequestAction = "resume"
)

// DeclarativeRequestActions 按展示顺序列出全部动作。
func DeclarativeRequestActions() []DeclarativeRequestAction {
	return []DeclarativeRequestAction{
		DeclarativeRequestRefresh,
		DeclarativeRequestPause,
		DeclarativeRequestResume,
	}
}

// Valid 判断动作是否属于受支持枚举。
func (a DeclarativeRequestAction) Valid() bool {
	for _, candidate := range DeclarativeRequestActions() {
		if candidate == a {
			return true
		}
	}
	return false
}

// DeclarativeRequestActionLabel 返回动作中文标签。
func DeclarativeRequestActionLabel(action DeclarativeRequestAction) string {
	switch action {
	case DeclarativeRequestRefresh:
		return "手动刷新"
	case DeclarativeRequestPause:
		return "暂停刷新"
	case DeclarativeRequestResume:
		return "恢复刷新"
	default:
		return "未知操作"
	}
}

// DeclarativeRequestState 是申请状态；本步骤只会产生 pending。
type DeclarativeRequestState string

const (
	DeclarativeRequestStatePending DeclarativeRequestState = "pending"
)

// Valid 判断申请状态是否受支持。
func (s DeclarativeRequestState) Valid() bool {
	return s == DeclarativeRequestStatePending
}

// ---------------------------------------------------------------------------
// 域模型
// ---------------------------------------------------------------------------

// DeclarativeBlockState 是声明式对象详情内单个区块的采集状态。
// 暂停、失败或尚未采集时区块必须给出 not-collected 与原因，不能返回零值冒充已采集。
type DeclarativeBlockState struct {
	State  DataState `json:"state"`
	Reason string    `json:"reason,omitempty"`
}

// DeclarativeDefinition 是对象定义：SQL、版本、Target Lag 与配置来源。
type DeclarativeDefinition struct {
	SQL              string       `json:"sql"`
	Version          string       `json:"version"`
	DefinedAt        *time.Time   `json:"definedAt,omitempty"`
	TargetLagSeconds int64        `json:"targetLagSeconds"`
	TargetLagText    string       `json:"targetLagText"`
	TargetLag        string       `json:"targetLag"`
	TargetLagSource  string       `json:"targetLagSource"`
	Note             string       `json:"note"`
	Evidence         EvidenceMeta `json:"evidence"`
}

// DeclarativeDependency 是基表或下游依赖。基表依赖必须至少给出 AssetID 或 ExternalTable；
// 被权限遮罩的下游只保留节点类型、遮罩原因与隐藏下游数量。
type DeclarativeDependency struct {
	ID              string          `json:"id"`
	Name            string          `json:"name"`
	Kind            string          `json:"kind"`
	KindLabel       string          `json:"kindLabel"`
	LineageNodeKind LineageNodeKind `json:"lineageNodeKind,omitempty"`
	Role            string          `json:"role"`
	AssetID         string          `json:"assetId,omitempty"`
	ExternalTable   string          `json:"externalTable,omitempty"`
	Namespace       string          `json:"namespace"`
	Owner           string          `json:"owner"`
	Distance        int             `json:"distance"`
	Masked          bool            `json:"masked"`
	MaskReason      string          `json:"maskReason,omitempty"`
	HiddenChildren  int             `json:"hiddenChildren"`
	External        bool            `json:"external"`
	Note            string          `json:"note"`
	Evidence        EvidenceMeta    `json:"evidence"`
}

// DeclarativeDependencySet 是基表与直接下游依赖集合。
type DeclarativeDependencySet struct {
	DeclarativeBlockState
	BaseTables            []DeclarativeDependency `json:"baseTables"`
	Downstream            []DeclarativeDependency `json:"downstream"`
	BaseTableCount        int                     `json:"baseTableCount"`
	DownstreamCount       int                     `json:"downstreamCount"`
	MaskedDownstreamCount int                     `json:"maskedDownstreamCount"`
	LineageNodeID         string                  `json:"lineageNodeId"`
	LineageNodeKind       LineageNodeKind         `json:"lineageNodeKind"`
	LineageNote           string                  `json:"lineageNote"`
	Note                  string                  `json:"note"`
	Evidence              EvidenceMeta            `json:"evidence"`
}

// DeclarativeRefreshModeInfo 记录声明式刷新模式、选择原因与全量 / 重新初始化原因。
// Mode=full 时 FullRefreshReason 必填；Reinitialized=true 时 ReinitializeReason 必填。
type DeclarativeRefreshModeInfo struct {
	Mode                RefreshMode  `json:"mode"`
	ModeLabel           string       `json:"modeLabel"`
	Reason              string       `json:"reason"`
	FullRefreshReason   string       `json:"fullRefreshReason,omitempty"`
	ReinitializeReason  string       `json:"reinitializeReason,omitempty"`
	Reinitialized       bool         `json:"reinitialized"`
	LastReinitializedAt *time.Time   `json:"lastReinitializedAt,omitempty"`
	LastFullRefreshAt   *time.Time   `json:"lastFullRefreshAt,omitempty"`
	Note                string       `json:"note"`
	Evidence            EvidenceMeta `json:"evidence"`
}

// DeclarativeSchedule 是调度与执行状态。
type DeclarativeSchedule struct {
	DeclarativeBlockState
	LastRefreshAt           *time.Time    `json:"lastRefreshAt,omitempty"`
	LastRefreshResult       RefreshResult `json:"lastRefreshResult,omitempty"`
	LastRefreshResultLabel  string        `json:"lastRefreshResultLabel,omitempty"`
	LastDurationMs          *int64        `json:"lastDurationMs,omitempty"`
	NextRefreshAt           *time.Time    `json:"nextRefreshAt,omitempty"`
	NextRefreshSource       string        `json:"nextRefreshSource"`
	RefreshInProgress       bool          `json:"refreshInProgress"`
	CurrentRefreshStartedAt *time.Time    `json:"currentRefreshStartedAt,omitempty"`
	CurrentRefreshMode      RefreshMode   `json:"currentRefreshMode,omitempty"`
	CurrentRefreshModeLabel string        `json:"currentRefreshModeLabel,omitempty"`
	CurrentRefreshNote      string        `json:"currentRefreshNote"`
	Note                    string        `json:"note"`
	Evidence                EvidenceMeta  `json:"evidence"`
}

// DeclarativeFailure 是最近失败信息；没有失败记录时 HasFailure=false。
type DeclarativeFailure struct {
	DeclarativeBlockState
	HasFailure          bool         `json:"hasFailure"`
	LastFailedAt        *time.Time   `json:"lastFailedAt,omitempty"`
	Reason              string       `json:"reason,omitempty"`
	ErrorExcerpt        string       `json:"errorExcerpt,omitempty"`
	ConsecutiveFailures int          `json:"consecutiveFailures"`
	Note                string       `json:"note"`
	Evidence            EvidenceMeta `json:"evidence"`
}

// DeclarativeFreshness 是目标新鲜度与实际新鲜度。实际新鲜度由最近一次成功刷新结束时间推导。
type DeclarativeFreshness struct {
	DeclarativeBlockState
	TargetLagSeconds        int64        `json:"targetLagSeconds"`
	TargetLagText           string       `json:"targetLagText"`
	TargetLagSource         string       `json:"targetLagSource"`
	ActualLagSeconds        *int64       `json:"actualLagSeconds"`
	ActualLagSource         string       `json:"actualLagSource"`
	Violated                bool         `json:"violated"`
	ThresholdText           string       `json:"thresholdText"`
	LastSuccessfulRefreshAt *time.Time   `json:"lastSuccessfulRefreshAt,omitempty"`
	Note                    string       `json:"note"`
	Evidence                EvidenceMeta `json:"evidence"`
}

// DeclarativeConsistencyMember 是一致性快照组的成员与最近刷新时间。
type DeclarativeConsistencyMember struct {
	ObjectID         string                 `json:"objectId"`
	Name             string                 `json:"name"`
	Type             DeclarativeObjectType  `json:"type"`
	TypeLabel        string                 `json:"typeLabel"`
	LastRefreshAt    *time.Time             `json:"lastRefreshAt,omitempty"`
	ActualLagSeconds *int64                 `json:"actualLagSeconds"`
	State            ConsistencyMemberState `json:"state"`
	StateLabel       string                 `json:"stateLabel"`
	Note             string                 `json:"note"`
}

// DeclarativeConsistency 是一致性快照组：达成 / 部分落后 / 未采集三态。
type DeclarativeConsistency struct {
	DeclarativeBlockState
	GroupID              string                         `json:"groupId"`
	GroupName            string                         `json:"groupName"`
	Status               ConsistencyStatus              `json:"status"`
	StatusLabel          string                         `json:"statusLabel"`
	ConsistentSnapshotAt *time.Time                     `json:"consistentSnapshotAt"`
	TargetSnapshotAt     *time.Time                     `json:"targetSnapshotAt"`
	Members              []DeclarativeConsistencyMember `json:"members"`
	MemberCount          int                            `json:"memberCount"`
	ConsistentCount      int                            `json:"consistentCount"`
	LaggingCount         int                            `json:"laggingCount"`
	MissingCount         int                            `json:"missingCount"`
	SnapshotSource       string                         `json:"snapshotSource"`
	Note                 string                         `json:"note"`
	Evidence             EvidenceMeta                   `json:"evidence"`
}

// DeclarativeFreezeRange 是冻结范围：时间区间或分区区间。
type DeclarativeFreezeRange struct {
	Kind       string     `json:"kind"`
	From       *time.Time `json:"from,omitempty"`
	To         *time.Time `json:"to,omitempty"`
	Partitions []string   `json:"partitions"`
	Text       string     `json:"text"`
}

// DeclarativeBackfill 是冻结与回填状态机、进度与幂等说明。
type DeclarativeBackfill struct {
	DeclarativeBlockState
	Status              DeclarativeBackfillStatus `json:"status"`
	StatusLabel         string                    `json:"statusLabel"`
	Range               DeclarativeFreezeRange    `json:"range"`
	ProgressPercent     *float64                  `json:"progressPercent"`
	ProcessedPartitions int                       `json:"processedPartitions"`
	TotalPartitions     int                       `json:"totalPartitions"`
	IdempotencyNote     string                    `json:"idempotencyNote"`
	Note                string                    `json:"note"`
	Evidence            EvidenceMeta              `json:"evidence"`
}

// RefreshRun 是一次已结束的刷新历史记录。
// 结果只允许 succeeded / failed / skipped；刷新中的执行不进入历史结果。
type RefreshRun struct {
	RefreshID        string         `json:"refreshId"`
	ObjectID         string         `json:"objectId"`
	Mode             RefreshMode    `json:"mode"`
	ModeLabel        string         `json:"modeLabel"`
	ModeReason       string         `json:"modeReason"`
	Trigger          RefreshTrigger `json:"trigger"`
	TriggerLabel     string         `json:"triggerLabel"`
	TriggerReason    string         `json:"triggerReason"`
	StartedAt        time.Time      `json:"startedAt"`
	EndedAt          time.Time      `json:"endedAt"`
	DurationMs       int64          `json:"durationMs"`
	RowsProcessed    int64          `json:"rowsProcessed"`
	BytesProcessed   int64          `json:"bytesProcessed"`
	WarehouseID      string         `json:"warehouseId"`
	WarehouseName    string         `json:"warehouseName"`
	EstimatedCost    float64        `json:"estimatedCost"`
	Currency         string         `json:"currency"`
	CostBasis        CostBasisKind  `json:"costBasis"`
	CostBasisLabel   string         `json:"costBasisLabel"`
	BillingStatus    string         `json:"billingStatus"`
	IsEstimate       bool           `json:"isEstimate"`
	CostEstimateNote string         `json:"costEstimateNote"`
	Result           RefreshResult  `json:"result"`
	ResultLabel      string         `json:"resultLabel"`
	SkipReason       string         `json:"skipReason,omitempty"`
	FailureReason    string         `json:"failureReason,omitempty"`
	ErrorExcerpt     string         `json:"errorExcerpt,omitempty"`
	InputSnapshot    string         `json:"inputSnapshot"`
	OutputSnapshot   string         `json:"outputSnapshot"`
	Reinitialized    bool           `json:"reinitialized"`
	Evidence         EvidenceMeta   `json:"evidence"`
}

// DeclarativeRefreshSummary 是刷新历史聚合摘要。
type DeclarativeRefreshSummary struct {
	DeclarativeBlockState
	RunCount            int          `json:"runCount"`
	SucceededRuns       int          `json:"succeededRuns"`
	FailedRuns          int          `json:"failedRuns"`
	SkippedRuns         int          `json:"skippedRuns"`
	TotalRowsProcessed  int64        `json:"totalRowsProcessed"`
	TotalBytesProcessed int64        `json:"totalBytesProcessed"`
	LastRefreshAt       *time.Time   `json:"lastRefreshAt,omitempty"`
	LastSuccessAt       *time.Time   `json:"lastSuccessAt,omitempty"`
	LastFailureAt       *time.Time   `json:"lastFailureAt,omitempty"`
	Note                string       `json:"note"`
	Evidence            EvidenceMeta `json:"evidence"`
}

// DeclarativeCostAggregate 是按对象归集的刷新成本。
// 只有估算口径：标注 isEstimate=true、billingStatus=estimate-not-bill，不提供真实账单。
type DeclarativeCostAggregate struct {
	DeclarativeBlockState
	Currency             string          `json:"currency"`
	TotalEstimatedCost   float64         `json:"totalEstimatedCost"`
	AverageEstimatedCost float64         `json:"averageEstimatedCost"`
	LastRefreshCost      float64         `json:"lastRefreshCost"`
	RunCount             int             `json:"runCount"`
	RowsProcessed        int64           `json:"rowsProcessed"`
	BytesProcessed       int64           `json:"bytesProcessed"`
	CostBasis            CostBasisKind   `json:"costBasis"`
	CostBasisLabel       string          `json:"costBasisLabel"`
	BillingStatus        string          `json:"billingStatus"`
	IsEstimate           bool            `json:"isEstimate"`
	Attribution          CostAttribution `json:"attribution"`
	Window               string          `json:"window"`
	Note                 string          `json:"note"`
	Evidence             EvidenceMeta    `json:"evidence"`
}

// DeclarativeObjectSummary 是对象清单行。
type DeclarativeObjectSummary struct {
	ID                     string                `json:"id"`
	Name                   string                `json:"name"`
	Type                   DeclarativeObjectType `json:"type"`
	TypeLabel              string                `json:"typeLabel"`
	Namespace              string                `json:"namespace"`
	Owner                  string                `json:"owner"`
	Environment            string                `json:"environment"`
	Status                 DeclarativeStatus     `json:"status"`
	StatusLabel            string                `json:"statusLabel"`
	TargetLagSeconds       int64                 `json:"targetLagSeconds"`
	TargetLagText          string                `json:"targetLagText"`
	TargetLag              string                `json:"targetLag"`
	TargetLagSource        string                `json:"targetLagSource"`
	ActualLagSeconds       *int64                `json:"actualLagSeconds"`
	ActualLagSource        string                `json:"actualLagSource"`
	FreshnessState         DataState             `json:"freshnessState"`
	FreshnessViolated      bool                  `json:"freshnessViolated"`
	FreshnessThresholdText string                `json:"freshnessThresholdText"`
	RefreshMode            RefreshMode           `json:"refreshMode"`
	RefreshModeLabel       string                `json:"refreshModeLabel"`
	ConsistencyGroupID     string                `json:"consistencyGroupId"`
	ConsistencyGroupName   string                `json:"consistencyGroupName"`
	ConsistencyStatus      ConsistencyStatus     `json:"consistencyStatus"`
	LastRefreshAt          *time.Time            `json:"lastRefreshAt,omitempty"`
	NextRefreshAt          *time.Time            `json:"nextRefreshAt,omitempty"`
	RefreshInProgress      bool                  `json:"refreshInProgress"`
	LineageNodeID          string                `json:"lineageNodeId"`
	LineageNodeKind        LineageNodeKind       `json:"lineageNodeKind"`
	Note                   string                `json:"note"`
	Evidence               EvidenceMeta          `json:"evidence"`
}

// DeclarativeObject 是完整的声明式对象域模型。
// 它是服务端内部与校验使用的完整对象；接口按列表 / 详情拆分返回。
type DeclarativeObject struct {
	ID                 string
	Name               string
	Type               DeclarativeObjectType
	Namespace          string
	Owner              string
	Environment        string
	Status             DeclarativeStatus
	Definition         DeclarativeDefinition
	Dependencies       DeclarativeDependencySet
	RefreshMode        DeclarativeRefreshModeInfo
	Schedule           DeclarativeSchedule
	Failure            DeclarativeFailure
	Consistency        DeclarativeConsistency
	FreezeBackfill     DeclarativeBackfill
	Costs              DeclarativeCostAggregate
	Refreshes          []RefreshRun
	RefreshSummary     DeclarativeRefreshSummary
	LastSuccessfulAt   *time.Time
	ConsistencyGroupID string
	Note               string
	Evidence           EvidenceMeta
}

// DeclarativeDetail 是 GET /api/v1/declarative/{id} 的载荷。
type DeclarativeDetail struct {
	Object         DeclarativeObjectSummary   `json:"object"`
	Freshness      DeclarativeFreshness       `json:"freshness"`
	Definition     DeclarativeDefinition      `json:"definition"`
	Dependencies   DeclarativeDependencySet   `json:"dependencies"`
	RefreshMode    DeclarativeRefreshModeInfo `json:"refreshMode"`
	Schedule       DeclarativeSchedule        `json:"schedule"`
	Failure        DeclarativeFailure         `json:"failure"`
	Consistency    DeclarativeConsistency     `json:"consistency"`
	FreezeBackfill DeclarativeBackfill        `json:"freezeBackfill"`
	Costs          DeclarativeCostAggregate   `json:"costs"`
	RefreshSummary DeclarativeRefreshSummary  `json:"refreshSummary"`
	Note           string                     `json:"note"`
	Evidence       EvidenceMeta               `json:"evidence"`
}

// DeclarativeRequestInput 是 POST /api/v1/declarative/{id}/requests 的请求体。
// 不包含 executed / state / requiresApproval：这些字段由服务端固定，
// 客户端提交会因未知字段被拒绝（decodeJSON 使用 DisallowUnknownFields）。
type DeclarativeRequestInput struct {
	Action DeclarativeRequestAction `json:"action"`
	Reason string                   `json:"reason"`
}

// DeclarativeRequestImpact 是申请登记时记录的影响范围。
type DeclarativeRequestImpact struct {
	Action                DeclarativeRequestAction `json:"action"`
	ActionLabel           string                   `json:"actionLabel"`
	DownstreamCount       int                      `json:"downstreamCount"`
	DownstreamNames       []string                 `json:"downstreamNames"`
	MaskedDownstreamCount int                      `json:"maskedDownstreamCount"`
	NextRefreshAt         *time.Time               `json:"nextRefreshAt,omitempty"`
	NextRefreshNote       string                   `json:"nextRefreshNote"`
	EstimatedCost         *float64                 `json:"estimatedCost"`
	EstimatedRows         *int64                   `json:"estimatedRows"`
	EstimatedDurationMs   *int64                   `json:"estimatedDurationMs"`
	CostNote              string                   `json:"costNote"`
	ImpactEvaluated       bool                     `json:"impactEvaluated"`
	ImpactNote            string                   `json:"impactNote"`
	Evidence              EvidenceMeta             `json:"evidence"`
}

// DeclarativeRequest 是被登记下来的待审批操作申请。
// 本步骤只会返回 executed=false、state=pending、requiresApproval=true 的记录。
type DeclarativeRequest struct {
	RequestID        string                   `json:"requestId"`
	ObjectID         string                   `json:"objectId"`
	ObjectName       string                   `json:"objectName"`
	Action           DeclarativeRequestAction `json:"action"`
	ActionLabel      string                   `json:"actionLabel"`
	Reason           string                   `json:"reason,omitempty"`
	RequestedAt      time.Time                `json:"requestedAt"`
	RequiresApproval bool                     `json:"requiresApproval"`
	Executed         bool                     `json:"executed"`
	State            DeclarativeRequestState  `json:"state"`
	Impact           DeclarativeRequestImpact `json:"impact"`
	RiskNotes        []string                 `json:"riskNotes"`
	Note             string                   `json:"note"`
	Evidence         EvidenceMeta             `json:"evidence"`
}

// ---------------------------------------------------------------------------
// 错误与查询参数
// ---------------------------------------------------------------------------

var (
	// ErrDeclarativeObjectUnknown 表示对象不在当前声明式刷新演示域中（handler 映射为 404）。
	ErrDeclarativeObjectUnknown = errors.New("声明式对象不在当前演示数据中")
	// ErrDeclarativeQueryInvalid 表示 limit 等查询参数非法（handler 映射为 400）。
	ErrDeclarativeQueryInvalid = errors.New("声明式刷新查询参数无效")
	// ErrDeclarativeRequestInvalid 表示操作申请参数非法（handler 映射为 400）。
	ErrDeclarativeRequestInvalid = errors.New("声明式刷新申请参数无效")
)

// ParseDeclarativeRefreshLimit 解析刷新历史 limit（1..50，默认 10）。
func ParseDeclarativeRefreshLimit(raw string) (int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return DefaultDeclarativeRefreshLimit, nil
	}
	limit, err := strconv.Atoi(trimmed)
	if err != nil || limit < MinDeclarativeRefreshLimit || limit > MaxDeclarativeRefreshLimit {
		return 0, fmt.Errorf("limit 必须是 %d 到 %d 之间的整数，收到 %q：%w", MinDeclarativeRefreshLimit, MaxDeclarativeRefreshLimit, raw, ErrDeclarativeQueryInvalid)
	}
	return limit, nil
}

// ---------------------------------------------------------------------------
// 内部域
// ---------------------------------------------------------------------------

type declarativeDomain struct {
	objects    []*DeclarativeObject
	byID       map[string]*DeclarativeObject
	groupOrder []string
	groups     map[string][]string
	requests   []DeclarativeRequest
	requestSeq int
}

// ---------------------------------------------------------------------------
// 证据
// ---------------------------------------------------------------------------

func demoDeclarativeEvidence(window string) EvidenceMeta {
	return DemoEvidence(
		DeclarativeDemoSource,
		window,
		WithRetention("仅在内置演示环境有效"),
	)
}

// ---------------------------------------------------------------------------
// 校验
// ---------------------------------------------------------------------------

// ValidateDeclarativeObject 校验对象定义、模式原因、全量 / 重新初始化原因与刷新历史。
// 该函数供演示数据构造与测试共用，确保「模式与原因必填」不会在新增对象时被遗漏。
func ValidateDeclarativeObject(object DeclarativeObject) error {
	if strings.TrimSpace(object.ID) == "" {
		return errors.New("声明式对象缺少 ID")
	}
	if strings.TrimSpace(object.Name) == "" {
		return fmt.Errorf("声明式对象 %q 缺少名称", object.ID)
	}
	if !object.Type.Valid() {
		return fmt.Errorf("声明式对象 %q 的类型 %q 非法", object.ID, object.Type)
	}
	if !object.Status.Valid() {
		return fmt.Errorf("声明式对象 %q 的状态 %q 非法", object.ID, object.Status)
	}
	if strings.TrimSpace(object.Namespace) == "" || strings.TrimSpace(object.Owner) == "" || strings.TrimSpace(object.Environment) == "" {
		return fmt.Errorf("声明式对象 %q 必须写明命名空间、Owner 与环境", object.ID)
	}
	if strings.TrimSpace(object.Definition.SQL) == "" {
		return fmt.Errorf("声明式对象 %q 缺少定义 SQL", object.ID)
	}
	if object.Definition.TargetLagSeconds <= 0 || strings.TrimSpace(object.Definition.TargetLagText) == "" {
		return fmt.Errorf("声明式对象 %q 必须给出正数 Target Lag 与文本", object.ID)
	}
	if strings.TrimSpace(object.Definition.TargetLagSource) == "" {
		return fmt.Errorf("声明式对象 %q 必须写明 Target Lag 配置来源", object.ID)
	}
	if !object.RefreshMode.Mode.Valid() {
		return fmt.Errorf("声明式对象 %q 的刷新模式 %q 非法", object.ID, object.RefreshMode.Mode)
	}
	if strings.TrimSpace(object.RefreshMode.Reason) == "" {
		return fmt.Errorf("声明式对象 %q 必须说明为什么选择刷新模式 %q", object.ID, object.RefreshMode.Mode)
	}
	if object.RefreshMode.Mode == RefreshModeFull && strings.TrimSpace(object.RefreshMode.FullRefreshReason) == "" {
		return fmt.Errorf("声明式对象 %q 使用全量刷新，必须说明全量刷新原因", object.ID)
	}
	if object.RefreshMode.Reinitialized && strings.TrimSpace(object.RefreshMode.ReinitializeReason) == "" {
		return fmt.Errorf("声明式对象 %q 发生过重新初始化，必须说明触发原因", object.ID)
	}
	for _, dependency := range append(append([]DeclarativeDependency{}, object.Dependencies.BaseTables...), object.Dependencies.Downstream...) {
		if dependency.Role == "base" && strings.TrimSpace(dependency.AssetID) == "" && strings.TrimSpace(dependency.ExternalTable) == "" {
			return fmt.Errorf("声明式对象 %q 的基表依赖 %q 必须给出 assetId 或外部表名", object.ID, dependency.ID)
		}
	}
	if object.ConsistencyGroupID != "" && len(object.Consistency.Members) == 0 {
		return fmt.Errorf("声明式对象 %q 属于一致性组 %q，但没有成员清单", object.ID, object.ConsistencyGroupID)
	}
	if object.Status == DeclarativeStatusPaused {
		missing := 0
		for name, state := range map[string]DataState{
			"schedule":       object.Schedule.State,
			"failure":        object.Failure.State,
			"consistency":    object.Consistency.State,
			"freezeBackfill": object.FreezeBackfill.State,
			"costs":          object.Costs.State,
			"refreshes":      object.RefreshSummary.State,
		} {
			if state == DataStateNotCollected {
				missing++
				continue
			}
			return fmt.Errorf("暂停对象 %q 的 %s 区块必须为 not-collected，得到 %q", object.ID, name, state)
		}
		if missing < 5 {
			return fmt.Errorf("暂停对象 %q 至少需要 5 个区块未采集，得到 %d", object.ID, missing)
		}
	}
	for _, run := range object.Refreshes {
		if err := validateRefreshRun(object.ID, run); err != nil {
			return err
		}
	}
	return nil
}

func validateRefreshRun(objectID string, run RefreshRun) error {
	if strings.TrimSpace(run.RefreshID) == "" {
		return fmt.Errorf("对象 %q 存在缺少 refreshId 的刷新记录", objectID)
	}
	if !run.Mode.Valid() {
		return fmt.Errorf("刷新 %q 的模式 %q 非法", run.RefreshID, run.Mode)
	}
	if !run.Trigger.Valid() {
		return fmt.Errorf("刷新 %q 的触发方式 %q 非法", run.RefreshID, run.Trigger)
	}
	if !run.Result.Valid() {
		return fmt.Errorf("刷新 %q 的结果 %q 非法", run.RefreshID, run.Result)
	}
	if strings.TrimSpace(run.WarehouseID) == "" || strings.TrimSpace(run.WarehouseName) == "" {
		return fmt.Errorf("刷新 %q 必须写明使用的 Warehouse", run.RefreshID)
	}
	if run.StartedAt.IsZero() || run.EndedAt.IsZero() || run.EndedAt.Before(run.StartedAt) {
		return fmt.Errorf("刷新 %q 的开始与结束时间非法", run.RefreshID)
	}
	if run.DurationMs < 0 || run.RowsProcessed < 0 || run.BytesProcessed < 0 || run.EstimatedCost < 0 {
		return fmt.Errorf("刷新 %q 的时长 / 行数 / 字节 / 成本不能为负", run.RefreshID)
	}
	// 全量刷新与重新初始化必须给出触发原因。
	if (run.Mode == RefreshModeFull || run.Reinitialized) && strings.TrimSpace(run.TriggerReason) == "" {
		return fmt.Errorf("刷新 %q 为全量刷新或重新初始化，必须给出触发原因", run.RefreshID)
	}
	switch run.Result {
	case RefreshResultSkipped:
		if strings.TrimSpace(run.SkipReason) == "" {
			return fmt.Errorf("跳过的刷新 %q 必须给出跳过原因", run.RefreshID)
		}
	case RefreshResultFailed:
		if strings.TrimSpace(run.FailureReason) == "" || strings.TrimSpace(run.ErrorExcerpt) == "" {
			return fmt.Errorf("失败的刷新 %q 必须给出失败原因与错误摘录", run.RefreshID)
		}
	}
	if strings.TrimSpace(run.ModeReason) == "" {
		return fmt.Errorf("刷新 %q 必须说明本次为何采用该模式", run.RefreshID)
	}
	return nil
}

// ---------------------------------------------------------------------------
// 配置与依赖
// ---------------------------------------------------------------------------

// declarativeLineageKindFor 把声明式对象类型映射为既有血缘节点类型。
// streaming-table 在步骤 05 血缘中没有独立节点类型，按物理表（table）记录，
// 因此这里只要求 dynamic-table ↔ dynamic-table、materialized-view ↔ materialized-view。
func declarativeLineageKindFor(objectType DeclarativeObjectType) LineageNodeKind {
	switch objectType {
	case DeclarativeTypeDynamicTable:
		return LineageKindDynamicTable
	case DeclarativeTypeMaterializedView:
		return LineageKindMaterializedView
	default:
		return LineageKindTable
	}
}

func declarativeDependencyKindLabel(kind LineageNodeKind) string {
	switch kind {
	case LineageKindTable:
		return "表"
	case LineageKindView:
		return "视图"
	case LineageKindMaterializedView:
		return "物化视图"
	case LineageKindDynamicTable:
		return "动态表"
	case LineageKindDashboard:
		return "仪表盘"
	case LineageKindModel:
		return "模型"
	case LineageKindFeature:
		return "特征"
	case LineageKindAgent:
		return "AI Agent"
	case LineageKindExternalReport:
		return "外部报表"
	default:
		return "未知节点"
	}
}

func declarativeDependencyFromNode(node LineageNode, role string, distance int) DeclarativeDependency {
	dependency := DeclarativeDependency{
		ID:              node.ID,
		Kind:            string(node.Kind),
		KindLabel:       declarativeDependencyKindLabel(node.Kind),
		LineageNodeKind: node.Kind,
		Role:            role,
		Namespace:       node.Namespace,
		Owner:           node.Owner,
		Distance:        distance,
		External:        node.External,
		Evidence:        demoDeclarativeEvidence("依赖元数据 · " + node.Name),
	}
	if node.Visibility == LineageVisibilityMasked {
		dependency.Name = "权限受限节点"
		dependency.Masked = true
		dependency.MaskReason = node.MaskReason
		dependency.HiddenChildren = node.HiddenChildren
		dependency.Note = "无权限查看该下游：只保留节点类型与隐藏下游数量，不能据此认为没有影响。"
		return dependency
	}
	dependency.Name = node.Name
	if node.External {
		dependency.ExternalTable = node.Name
		dependency.Note = "外部系统 · 未接入采集：仅保留配置或演示元数据。"
		return dependency
	}
	dependency.AssetID = node.AssetID
	if dependency.AssetID == "" {
		// 视图、物化视图等血缘节点可能不在演示目录资产中；使用血缘节点 ID 作为稳定标识，
		// 仍然满足「基表依赖必须给出 assetId 或外部表名」的约束。
		dependency.AssetID = node.ID
	}
	if node.Kind == LineageKindDashboard || node.Kind == LineageKindModel || node.Kind == LineageKindFeature || node.Kind == LineageKindAgent {
		dependency.Note = "非表下游：刷新会改变其读取的快照时间。"
	} else {
		dependency.Note = "当前演示血缘图中的直接依赖。"
	}
	return dependency
}

// buildDeclarativeDependencies 从既有演示血缘图推导基表与直接下游依赖，
// 再补充 SQL 引用但未进入演示血缘图的外部表。这样对象依赖与 lineage.go 不会漂移。
func buildDeclarativeDependencies(index *lineageIndex, objectID string, extraBaseTables []DeclarativeDependency) DeclarativeDependencySet {
	set := DeclarativeDependencySet{
		DeclarativeBlockState: DeclarativeBlockState{State: DataStateCollected},
		BaseTables:            []DeclarativeDependency{},
		Downstream:            []DeclarativeDependency{},
		LineageNodeID:         objectID,
		Evidence:              demoDeclarativeEvidence("依赖关系 · " + objectID),
	}
	if index == nil {
		set.State = DataStateNotCollected
		set.Reason = "当前控制面没有挂载演示血缘图，无法推导基表与下游依赖。"
		return set
	}
	node, ok := index.nodes[objectID]
	if !ok {
		set.State = DataStateNotCollected
		set.Reason = fmt.Sprintf("演示血缘图中不存在节点 %q，无法推导依赖。", objectID)
		return set
	}
	set.LineageNodeKind = node.Kind
	for _, edgeIndex := range index.tableIn[objectID] {
		edge := index.tableEdges[edgeIndex]
		base, exists := index.nodes[edge.FromNodeID]
		if !exists {
			continue
		}
		set.BaseTables = append(set.BaseTables, declarativeDependencyFromNode(base, "base", 1))
	}
	for _, base := range extraBaseTables {
		base.Role = "base"
		base.Distance = 1
		set.BaseTables = append(set.BaseTables, base)
	}
	for _, edgeIndex := range index.tableOut[objectID] {
		edge := index.tableEdges[edgeIndex]
		downstream, exists := index.nodes[edge.ToNodeID]
		if !exists {
			continue
		}
		dependency := declarativeDependencyFromNode(downstream, "downstream", 1)
		if dependency.Masked {
			set.MaskedDownstreamCount++
		}
		set.Downstream = append(set.Downstream, dependency)
	}
	sort.SliceStable(set.BaseTables, func(i, j int) bool {
		if set.BaseTables[i].Masked != set.BaseTables[j].Masked {
			return !set.BaseTables[i].Masked
		}
		return set.BaseTables[i].Name < set.BaseTables[j].Name
	})
	sort.SliceStable(set.Downstream, func(i, j int) bool {
		if set.Downstream[i].Masked != set.Downstream[j].Masked {
			return !set.Downstream[i].Masked
		}
		return set.Downstream[i].Name < set.Downstream[j].Name
	})
	set.BaseTableCount = len(set.BaseTables)
	set.DownstreamCount = len(set.Downstream)
	set.LineageNote = fmt.Sprintf("对象在演示血缘图中是 %s 节点；基表与直接下游均来自该图。", declarativeDependencyKindLabel(node.Kind))
	set.Note = "只列出直接依赖；多跳影响请查看资产血缘与影响分析。streaming-table 在演示血缘中按物理表节点记录。"
	return set
}

// externalBaseDependency 构造 SQL 引用但未进入演示血缘图的外部基表。
func externalBaseDependency(name, namespace, note string) DeclarativeDependency {
	return DeclarativeDependency{
		ID:            "external:" + name,
		Name:          name,
		Kind:          "external-table",
		KindLabel:     "外部表 · 未接入血缘",
		Role:          "base",
		ExternalTable: name,
		Namespace:     namespace,
		Distance:      1,
		External:      true,
		Note:          note,
		Evidence:      demoDeclarativeEvidence("外部基表引用 · " + name),
	}
}

// ---------------------------------------------------------------------------
// 演示数据
// ---------------------------------------------------------------------------

type declarativeRunSeed struct {
	idSuffix       string
	mode           RefreshMode
	modeReason     string
	trigger        RefreshTrigger
	triggerReason  string
	startedAgo     time.Duration
	duration       time.Duration
	rows           int64
	bytes          int64
	warehouseID    string
	cost           float64
	result         RefreshResult
	skipReason     string
	failureReason  string
	errorExcerpt   string
	inputSnapshot  string
	outputSnapshot string
	reinitialized  bool
}

type declarativeSeed struct {
	id                 string
	name               string
	objectType         DeclarativeObjectType
	namespace          string
	owner              string
	environment        string
	status             DeclarativeStatus
	sql                string
	definitionVersion  string
	targetLagSeconds   int64
	targetLagText      string
	targetLagSource    string
	mode               RefreshMode
	modeReason         string
	fullReason         string
	reinitializeReason string
	reinitialized      bool
	lastReinitialized  time.Duration
	lastFullRefresh    time.Duration
	nextRefreshSeconds int64
	refreshInProgress  bool
	currentStartedAgo  time.Duration
	currentMode        RefreshMode
	lastRefreshAgo     time.Duration
	lastRefreshResult  RefreshResult
	lastDuration       time.Duration
	extraBaseTables    []DeclarativeDependency
	consistencyGroup   string
	runs               []declarativeRunSeed
	failure            *declarativeFailureSeed
	backfill           *declarativeBackfillSeed
	pausedReason       string
	note               string
}

type declarativeFailureSeed struct {
	ago          time.Duration
	reason       string
	errorExcerpt string
	consecutive  int
}

type declarativeBackfillSeed struct {
	status         DeclarativeBackfillStatus
	fromAgo        time.Duration
	toAgo          time.Duration
	partitionCount int
	processed      int
	progress       *float64
	idempotency    string
	note           string
}

func declarativeWarehouseName(id string) string {
	switch id {
	case "wh-analytics-large":
		return "分析工作负载 · 大规格"
	case "wh-etl-medium":
		return "批处理 ETL · 中规格"
	case "wh-bi-small":
		return "BI 自助分析 · 小规格"
	case "wh-finance-small":
		return "财务结算 · 过度规格"
	default:
		return "未采集 Warehouse 名称"
	}
}

func demoTargetLag(seconds int64) string {
	switch {
	case seconds%86400 == 0:
		return fmt.Sprintf("%d 天", seconds/86400)
	case seconds%3600 == 0:
		return fmt.Sprintf("%d 小时", seconds/3600)
	case seconds%60 == 0:
		return fmt.Sprintf("%d 分钟", seconds/60)
	default:
		return fmt.Sprintf("%d 秒", seconds)
	}
}

func cloneDeclarativeTime(in *time.Time) *time.Time {
	if in == nil {
		return nil
	}
	cloned := *in
	return &cloned
}

func cloneDeclarativeDependency(in DeclarativeDependency) DeclarativeDependency {
	out := in
	return out
}

func cloneDeclarativeDependencies(in []DeclarativeDependency) []DeclarativeDependency {
	out := make([]DeclarativeDependency, len(in))
	for index, dependency := range in {
		out[index] = cloneDeclarativeDependency(dependency)
	}
	return out
}

func cloneRefreshRuns(in []RefreshRun) []RefreshRun {
	out := make([]RefreshRun, len(in))
	copy(out, in)
	return out
}

func cloneDeclarativeConsistency(in DeclarativeConsistency) DeclarativeConsistency {
	out := in
	out.Members = append([]DeclarativeConsistencyMember(nil), in.Members...)
	out.ConsistentSnapshotAt = cloneDeclarativeTime(in.ConsistentSnapshotAt)
	out.TargetSnapshotAt = cloneDeclarativeTime(in.TargetSnapshotAt)
	return out
}

func cloneDeclarativeBackfill(in DeclarativeBackfill) DeclarativeBackfill {
	out := in
	out.Range.Partitions = append([]string(nil), in.Range.Partitions...)
	out.Range.From = cloneDeclarativeTime(in.Range.From)
	out.Range.To = cloneDeclarativeTime(in.Range.To)
	if in.ProgressPercent != nil {
		progress := *in.ProgressPercent
		out.ProgressPercent = &progress
	}
	return out
}

func cloneDeclarativeSchedule(in DeclarativeSchedule) DeclarativeSchedule {
	out := in
	out.LastRefreshAt = cloneDeclarativeTime(in.LastRefreshAt)
	out.NextRefreshAt = cloneDeclarativeTime(in.NextRefreshAt)
	out.CurrentRefreshStartedAt = cloneDeclarativeTime(in.CurrentRefreshStartedAt)
	if in.LastDurationMs != nil {
		duration := *in.LastDurationMs
		out.LastDurationMs = &duration
	}
	return out
}

func cloneDeclarativeObject(in *DeclarativeObject) DeclarativeObject {
	out := *in
	out.Dependencies.BaseTables = cloneDeclarativeDependencies(in.Dependencies.BaseTables)
	out.Dependencies.Downstream = cloneDeclarativeDependencies(in.Dependencies.Downstream)
	out.Refreshes = cloneRefreshRuns(in.Refreshes)
	out.Consistency = cloneDeclarativeConsistency(in.Consistency)
	out.FreezeBackfill = cloneDeclarativeBackfill(in.FreezeBackfill)
	out.Schedule = cloneDeclarativeSchedule(in.Schedule)
	out.Definition.DefinedAt = cloneDeclarativeTime(in.Definition.DefinedAt)
	out.RefreshMode.LastReinitializedAt = cloneDeclarativeTime(in.RefreshMode.LastReinitializedAt)
	out.RefreshMode.LastFullRefreshAt = cloneDeclarativeTime(in.RefreshMode.LastFullRefreshAt)
	out.Failure.LastFailedAt = cloneDeclarativeTime(in.Failure.LastFailedAt)
	out.LastSuccessfulAt = cloneDeclarativeTime(in.LastSuccessfulAt)
	out.RefreshSummary.LastRefreshAt = cloneDeclarativeTime(in.RefreshSummary.LastRefreshAt)
	out.RefreshSummary.LastSuccessAt = cloneDeclarativeTime(in.RefreshSummary.LastSuccessAt)
	out.RefreshSummary.LastFailureAt = cloneDeclarativeTime(in.RefreshSummary.LastFailureAt)
	return out
}

func cloneDeclarativeRequest(in DeclarativeRequest) DeclarativeRequest {
	out := in
	out.RiskNotes = append([]string{}, in.RiskNotes...)
	out.Impact.DownstreamNames = append([]string{}, in.Impact.DownstreamNames...)
	out.Impact.NextRefreshAt = cloneDeclarativeTime(in.Impact.NextRefreshAt)
	if in.Impact.EstimatedCost != nil {
		cost := *in.Impact.EstimatedCost
		out.Impact.EstimatedCost = &cost
	}
	if in.Impact.EstimatedRows != nil {
		rows := *in.Impact.EstimatedRows
		out.Impact.EstimatedRows = &rows
	}
	if in.Impact.EstimatedDurationMs != nil {
		duration := *in.Impact.EstimatedDurationMs
		out.Impact.EstimatedDurationMs = &duration
	}
	return out
}

// demoDeclarativeObjects 构造 6 个声明式对象，覆盖三种类型、四种刷新模式与全部演示场景。
func demoDeclarativeObjects(index *lineageIndex, now time.Time) []*DeclarativeObject {
	seeds := demoDeclarativeSeeds()
	objects := make([]*DeclarativeObject, 0, len(seeds))
	for _, seed := range seeds {
		object := buildDeclarativeObject(seed, index, now)
		objects = append(objects, object)
	}
	for _, object := range objects {
		object.Consistency = buildDeclarativeConsistency(object, objects, now)
	}
	return objects
}

func demoDeclarativeSeeds() []declarativeSeed {
	skippedRun := func(ago time.Duration, reason string) declarativeRunSeed {
		return declarativeRunSeed{
			mode:           RefreshModeIncremental,
			modeReason:     "增量：系统判断本次可以增量刷新，但上游窗口没有新提交。",
			trigger:        RefreshTriggerAutomatic,
			triggerReason:  "到达目标新鲜度窗口，自动检查上游提交。",
			startedAgo:     ago,
			duration:       800 * time.Millisecond,
			rows:           0,
			bytes:          0,
			warehouseID:    "wh-analytics-large",
			result:         RefreshResultSkipped,
			skipReason:     reason,
			inputSnapshot:  "未产生输入快照（上游无新提交）",
			outputSnapshot: "未产生输出快照（本次跳过）",
		}
	}
	return []declarativeSeed{
		{
			id:                "dt-growth-funnel",
			name:              "dt_growth_funnel_1h",
			objectType:        DeclarativeTypeDynamicTable,
			namespace:         "lakeview.growth",
			owner:             "用户增长域",
			environment:       "prod",
			status:            DeclarativeStatusActive,
			definitionVersion: "def-v12",
			sql: `CREATE OR REPLACE DYNAMIC TABLE lakeview.growth.dt_growth_funnel_1h
  TARGET_LAG = '5 minutes'
  WAREHOUSE = wh_analytics_large
  REFRESH_MODE = ADAPTIVE
AS
SELECT
  user_id,
  event_id,
  event_time,
  page_url,
  properties['utm_source'] AS utm_source,
  properties['experiment'] AS experiment
FROM lakeview.dwd.user_events
WHERE event_time >= CURRENT_TIMESTAMP - INTERVAL '1' HOUR;`,
			targetLagSeconds:   300,
			targetLagText:      "5 minutes",
			targetLagSource:    "定义 SQL · TARGET_LAG = '5 minutes'（内置演示定义）",
			mode:               RefreshModeAdaptive,
			modeReason:         "基表 events 既有持续小批量提交，也会在每日埋点重放时出现大批量变更；自适应模式按变更量在增量与全量之间切换。",
			nextRefreshSeconds: 120,
			lastRefreshAgo:     3 * time.Minute,
			lastRefreshResult:  RefreshResultSucceeded,
			lastDuration:       44 * time.Second,
			consistencyGroup:   "cg-hourly-realtime",
			runs: []declarativeRunSeed{
				{idSuffix: "01", mode: RefreshModeIncremental, modeReason: "增量：检测到 events 新增提交，变更量低于自适应全量阈值。", trigger: RefreshTriggerAutomatic, triggerReason: "到达 5 分钟目标新鲜度窗口，自动增量刷新。", startedAgo: 63 * time.Minute, duration: 38 * time.Second, rows: 1_180_000, bytes: 460_000_000, warehouseID: "wh-analytics-large", cost: 0.82, result: RefreshResultSucceeded, inputSnapshot: "events@903118410", outputSnapshot: "dt_growth_funnel_1h@20261203-2100"},
				{idSuffix: "02", mode: RefreshModeIncremental, modeReason: "增量：窗口内变更量 1.26M 行，仍低于全量阈值。", trigger: RefreshTriggerAutomatic, triggerReason: "到达 5 分钟目标新鲜度窗口，自动增量刷新。", startedAgo: 33 * time.Minute, duration: 41 * time.Second, rows: 1_260_000, bytes: 492_000_000, warehouseID: "wh-analytics-large", cost: 0.88, result: RefreshResultSucceeded, inputSnapshot: "events@903118422", outputSnapshot: "dt_growth_funnel_1h@20261203-2130"},
				skippedRun(15*time.Minute, "上游 events 在刷新窗口内没有新的 Iceberg Snapshot（最后提交未变化）。"),
				{idSuffix: "04", mode: RefreshModeIncremental, modeReason: "增量：检测到新的 events 提交，且自适应评估未超过全量阈值。", trigger: RefreshTriggerAutomatic, triggerReason: "到达 5 分钟目标新鲜度窗口，自动增量刷新。", startedAgo: 3*time.Minute + 44*time.Second, duration: 44 * time.Second, rows: 1_340_000, bytes: 524_000_000, warehouseID: "wh-analytics-large", cost: 0.96, result: RefreshResultSucceeded, inputSnapshot: "events@903118471", outputSnapshot: "dt_growth_funnel_1h@20261203-2159"},
			},
			backfill: &declarativeBackfillSeed{status: DeclarativeBackfillNone, idempotency: "未登记冻结与回填；动态表按上游快照重算，不提供历史覆盖回填。", note: "当前对象没有冻结范围或回填申请。"},
			note:     "自适应刷新对象：定义与依赖来自演示配置，实际新鲜度由最近一次成功刷新推导。",
		},
		{
			id:                "payment",
			name:              "payment_wide",
			objectType:        DeclarativeTypeMaterializedView,
			namespace:         "lakeview.dws",
			owner:             "财务数据域",
			environment:       "prod",
			status:            DeclarativeStatusActive,
			definitionVersion: "def-v31",
			sql: `CREATE OR REPLACE MATERIALIZED VIEW lakeview.dws.payment_wide
  TARGET_LAG = '10 minutes'
  WAREHOUSE = wh_finance_small
AS
SELECT
  p.payment_id,
  d.order_id,
  p.settled_at,
  p.amount,
  p.currency,
  p.channel
FROM lakeview.ods.payment_events p
JOIN lakeview.dws.v_order_payment_daily d ON d.order_id = p.order_id
WHERE p.settled_at >= CURRENT_DATE - INTERVAL '2' DAY;`,
			targetLagSeconds:   600,
			targetLagText:      "10 minutes",
			targetLagSource:    "定义 SQL · TARGET_LAG = '10 minutes'（内置演示定义）",
			mode:               RefreshModeFull,
			modeReason:         "基表 v_order_payment_daily 是视图，且 payment_events 未提供变更数据捕获，无法按增量扫描；只能按最近 2 天窗口全量重算。",
			fullReason:         "物化视图定义没有 DELTA 支持，刷新只能整段重算；上游窗口限制在最近 2 天以控制成本。",
			lastFullRefresh:    4 * time.Minute,
			nextRefreshSeconds: 360,
			lastRefreshAgo:     4 * time.Minute,
			lastRefreshResult:  RefreshResultSucceeded,
			lastDuration:       3*time.Minute + 12*time.Second,
			extraBaseTables: []DeclarativeDependency{
				externalBaseDependency("lakeview.ods.payment_events", "lakeview.ods", "SQL 直接引用；该表未进入演示血缘图，因此没有血缘边。"),
			},
			consistencyGroup: "cg-serving-layer",
			runs: []declarativeRunSeed{
				{idSuffix: "00", mode: RefreshModeFull, modeReason: "全量：回填窗口覆盖最近 7 天，必须整段重算。", trigger: RefreshTriggerBackfill, triggerReason: "回填申请审批通过后执行（演示历史）：覆盖最近 7 个结算分区。", startedAgo: 8 * 24 * time.Hour, duration: 18*time.Minute + 20*time.Second, rows: 58_000_000, bytes: 21_000_000_000, warehouseID: "wh-finance-small", cost: 88.40, result: RefreshResultSucceeded, inputSnapshot: "v_order_payment_daily@20261125-2133", outputSnapshot: "payment_wide@backfill-20261125"},
				{idSuffix: "01", mode: RefreshModeFull, modeReason: "全量：基表无 CDC，按最近 2 天窗口重算。", trigger: RefreshTriggerAutomatic, triggerReason: "到达 10 分钟目标新鲜度窗口，自动全量刷新。", startedAgo: 34 * time.Minute, duration: 3*time.Minute + 5*time.Second, rows: 8_200_000, bytes: 3_000_000_000, warehouseID: "wh-finance-small", cost: 12.10, result: RefreshResultSucceeded, inputSnapshot: "v_order_payment_daily@20261203-2110", outputSnapshot: "payment_wide@20261203-2113"},
				{idSuffix: "02", mode: RefreshModeFull, modeReason: "全量：基表无 CDC，按最近 2 天窗口重算。", trigger: RefreshTriggerAutomatic, triggerReason: "到达 10 分钟目标新鲜度窗口，自动全量刷新。", startedAgo: 24 * time.Minute, duration: 3*time.Minute + 18*time.Second, rows: 8_400_000, bytes: 3_100_000_000, warehouseID: "wh-finance-small", cost: 12.40, result: RefreshResultSucceeded, inputSnapshot: "v_order_payment_daily@20261203-2120", outputSnapshot: "payment_wide@20261203-2123"},
				{idSuffix: "03", mode: RefreshModeFull, modeReason: "全量：基表无 CDC，按最近 2 天窗口重算。", trigger: RefreshTriggerAutomatic, triggerReason: "到达 10 分钟目标新鲜度窗口，自动全量刷新。", startedAgo: 14 * time.Minute, duration: 3*time.Minute + 22*time.Second, rows: 8_600_000, bytes: 3_200_000_000, warehouseID: "wh-finance-small", cost: 12.70, result: RefreshResultSucceeded, inputSnapshot: "v_order_payment_daily@20261203-2130", outputSnapshot: "payment_wide@20261203-2133"},
				{idSuffix: "04", mode: RefreshModeFull, modeReason: "全量：基表无 CDC，按最近 2 天窗口重算。", trigger: RefreshTriggerAutomatic, triggerReason: "到达 10 分钟目标新鲜度窗口，自动全量刷新。", startedAgo: 4 * time.Minute, duration: 3*time.Minute + 12*time.Second, rows: 8_300_000, bytes: 3_100_000_000, warehouseID: "wh-finance-small", cost: 12.30, result: RefreshResultSucceeded, inputSnapshot: "v_order_payment_daily@20261203-2140", outputSnapshot: "payment_wide@20261203-2143"},
			},
			backfill: &declarativeBackfillSeed{status: DeclarativeBackfillCompleted, fromAgo: 9 * 24 * time.Hour, toAgo: 2 * 24 * time.Hour, partitionCount: 7, processed: 7, progress: floatPointer(100), idempotency: "按 payment_id + settled_at 覆盖写；同一窗口重跑不会产生重复支付行。", note: "最近一次回填已审批并完成；历史范围为演示构造。"},
			note:     "全量刷新对象：全量原因与重新初始化原因必须分开记录；本对象没有发生重新初始化。",
		},
		{
			id:                "starrocks-payment",
			name:              "finance.payment_wide_olap",
			objectType:        DeclarativeTypeStreamingTable,
			namespace:         "StarRocks · 实时分析",
			owner:             "财务数据平台",
			environment:       "prod",
			status:            DeclarativeStatusActive,
			definitionVersion: "def-v9",
			sql: `CREATE OR REFRESH STREAMING TABLE finance.payment_wide_olap
  TARGET_LAG = '2 minutes'
  WAREHOUSE = wh_analytics_large
AS
SELECT
  payment_id,
  order_id,
  settled_at,
  amount,
  currency,
  channel
FROM lakeview.dws.payment_wide
WHERE settled_at >= CURRENT_DATE - INTERVAL '7' DAY;`,
			targetLagSeconds:   120,
			targetLagText:      "2 minutes",
			targetLagSource:    "定义 SQL · TARGET_LAG = '2 minutes'（内置演示定义）",
			mode:               RefreshModeIncremental,
			modeReason:         "上游 payment_wide 是 Iceberg 表，按 Snapshot 提交，可读取增量文件；无需每次全量重算。",
			nextRefreshSeconds: -720,
			lastRefreshAgo:     4 * time.Minute,
			lastRefreshResult:  RefreshResultSkipped,
			lastDuration:       800 * time.Millisecond,
			consistencyGroup:   "cg-serving-layer",
			runs: []declarativeRunSeed{
				{idSuffix: "01", mode: RefreshModeIncremental, modeReason: "增量：上游 payment_wide 出现新的可见快照。", trigger: RefreshTriggerAutomatic, triggerReason: "到达 2 分钟目标新鲜度窗口，自动增量刷新。", startedAgo: 34 * time.Minute, duration: 18 * time.Second, rows: 620_000, bytes: 240_000_000, warehouseID: "wh-analytics-large", cost: 0.18, result: RefreshResultSucceeded, inputSnapshot: "payment_wide@918736420", outputSnapshot: "finance.payment_wide_olap@20261203-2112"},
				{idSuffix: "02", mode: RefreshModeIncremental, modeReason: "增量：上游快照可增量扫描。", trigger: RefreshTriggerAutomatic, triggerReason: "到达 2 分钟目标新鲜度窗口，自动增量刷新。", startedAgo: 24 * time.Minute, duration: 22 * time.Second, rows: 640_000, bytes: 248_000_000, warehouseID: "wh-analytics-large", cost: 0.19, result: RefreshResultSucceeded, inputSnapshot: "payment_wide@918736455", outputSnapshot: "finance.payment_wide_olap@20261203-2122"},
				{idSuffix: "03", mode: RefreshModeIncremental, modeReason: "增量：上游快照可增量扫描。", trigger: RefreshTriggerAutomatic, triggerReason: "到达 2 分钟目标新鲜度窗口，自动增量刷新。", startedAgo: 14 * time.Minute, duration: 26 * time.Second, rows: 655_000, bytes: 252_000_000, warehouseID: "wh-analytics-large", cost: 0.20, result: RefreshResultSucceeded, inputSnapshot: "payment_wide@918736500", outputSnapshot: "finance.payment_wide_olap@20261203-2132"},
				{idSuffix: "04", mode: RefreshModeIncremental, modeReason: "增量：上游有新提交，尝试读取增量文件。", trigger: RefreshTriggerAutomatic, triggerReason: "到达 2 分钟目标新鲜度窗口，自动增量刷新。", startedAgo: 9 * time.Minute, duration: 31 * time.Second, rows: 120_000, bytes: 46_000_000, warehouseID: "wh-analytics-large", cost: 0.12, result: RefreshResultFailed, failureReason: "增量刷新失败：上游 payment_wide 快照 918736500 未通过可见性检查。", errorExcerpt: "DELTA_SCAN_FAILED: snapshot 918736500 is not visible for table lakeview.dws.payment_wide (retry 3/3)", inputSnapshot: "payment_wide@918736500", outputSnapshot: "未提交（失败回滚）"},
				skippedRun(4*time.Minute, "上游没有新的可见 Snapshot：上一次失败未恢复，跳过以避免重复失败。"),
			},
			failure:  &declarativeFailureSeed{ago: 9 * time.Minute, reason: "增量刷新失败：上游快照对当前 Warehouse 不可见。", errorExcerpt: "DELTA_SCAN_FAILED: snapshot 918736500 is not visible for table lakeview.dws.payment_wide (retry 3/3)", consecutive: 1},
			backfill: &declarativeBackfillSeed{status: DeclarativeBackfillNone, idempotency: "未登记冻结与回填；增量刷新失败不会自动回补。", note: "当前对象没有冻结范围或回填申请。"},
			note:     "新鲜度违约对象：最近成功刷新在 14 分钟前，目标仅 2 分钟；最近一次增量刷新失败。",
		},
		{
			id:                "inventory",
			name:              "inventory_snapshot",
			objectType:        DeclarativeTypeStreamingTable,
			namespace:         "lakeview.dwd",
			owner:             "供应链域",
			environment:       "prod",
			status:            DeclarativeStatusActive,
			definitionVersion: "def-v8",
			sql: `CREATE OR REFRESH STREAMING TABLE lakeview.dwd.inventory_snapshot
  TARGET_LAG = '5 minutes'
  WAREHOUSE = wh_etl_medium
  REFRESH_MODE = AUTO
AS
SELECT
  sku_id,
  warehouse_id,
  on_hand,
  reserved,
  updated_at
FROM STREAM wms.inventory_snapshot;`,
			targetLagSeconds:   300,
			targetLagText:      "5 minutes",
			targetLagSource:    "定义 SQL · TARGET_LAG = '5 minutes'（内置演示定义）",
			mode:               RefreshModeAuto,
			modeReason:         "上游同时提供 MySQL CDC 变更流与每日全量镜像；系统按可用变更位点自动选择增量或全量。",
			fullReason:         "上游 Schema 变更后，现有增量状态与新字段不兼容，系统改由全量刷新重建目标表。",
			reinitializeReason: "上游 wms.inventory_snapshot 新增字段 reserved_at（Schema 变更），增量状态与新 Schema 不兼容，触发全量重新初始化。",
			reinitialized:      true,
			lastReinitialized:  6 * time.Hour,
			lastFullRefresh:    6 * time.Hour,
			nextRefreshSeconds: 120,
			refreshInProgress:  true,
			currentStartedAgo:  40 * time.Second,
			currentMode:        RefreshModeIncremental,
			lastRefreshAgo:     3 * time.Minute,
			lastRefreshResult:  RefreshResultSucceeded,
			lastDuration:       34 * time.Second,
			consistencyGroup:   "cg-hourly-realtime",
			extraBaseTables: []DeclarativeDependency{
				externalBaseDependency("wms.inventory_snapshot", "MySQL · 供应链", "SQL 引用 STREAM 源；该源未进入演示血缘图。"),
			},
			runs: []declarativeRunSeed{
				{idSuffix: "01", mode: RefreshModeIncremental, modeReason: "增量：CDC 位点可用，变更量 84k 行。", trigger: RefreshTriggerAutomatic, triggerReason: "到达 5 分钟目标新鲜度窗口，自动增量刷新。", startedAgo: 50 * time.Minute, duration: 28 * time.Second, rows: 84_000, bytes: 12_000_000, warehouseID: "wh-etl-medium", cost: 0.22, result: RefreshResultSucceeded, inputSnapshot: "wms.inventory_snapshot@binlog-88120", outputSnapshot: "inventory_snapshot@20261203-2110"},
				{idSuffix: "02", mode: RefreshModeFull, modeReason: "全量：Schema 变更后增量状态不可继续使用，必须重建。", trigger: RefreshTriggerAutomatic, triggerReason: "上游 Schema 变更导致重新初始化：新增 reserved_at 字段。", startedAgo: 6 * time.Hour, duration: 4*time.Minute + 40*time.Second, rows: 28_600_000, bytes: 4_200_000_000, warehouseID: "wh-etl-medium", cost: 5.80, result: RefreshResultSucceeded, inputSnapshot: "wms.inventory_snapshot@full-snapshot-20261203", outputSnapshot: "inventory_snapshot@reinit-20261203", reinitialized: true},
				{idSuffix: "03", mode: RefreshModeIncremental, modeReason: "增量：重新初始化后 CDC 位点恢复可用。", trigger: RefreshTriggerAutomatic, triggerReason: "到达 5 分钟目标新鲜度窗口，自动增量刷新。", startedAgo: 33 * time.Minute, duration: 31 * time.Second, rows: 92_000, bytes: 13_000_000, warehouseID: "wh-etl-medium", cost: 0.24, result: RefreshResultSucceeded, inputSnapshot: "wms.inventory_snapshot@binlog-89210", outputSnapshot: "inventory_snapshot@20261203-2127"},
				{idSuffix: "04", mode: RefreshModeIncremental, modeReason: "增量：CDC 位点推进，变更量 95k 行。", trigger: RefreshTriggerAutomatic, triggerReason: "到达 5 分钟目标新鲜度窗口，自动增量刷新。", startedAgo: 3*time.Minute + 34*time.Second, duration: 34 * time.Second, rows: 95_000, bytes: 14_000_000, warehouseID: "wh-etl-medium", cost: 0.25, result: RefreshResultSucceeded, inputSnapshot: "wms.inventory_snapshot@binlog-89520", outputSnapshot: "inventory_snapshot@20261203-2157"},
			},
			backfill: &declarativeBackfillSeed{status: DeclarativeBackfillNone, idempotency: "未登记冻结与回填；Schema 变更后的重建由声明式刷新完成，不等同于历史回填。", note: "当前对象没有冻结范围或回填申请。"},
			note:     "自动模式对象：发生过上游 Schema 变更导致的全量重新初始化；当前有一次刷新正在进行。",
		},
		{
			id:                "orders",
			name:              "fact_orders",
			objectType:        DeclarativeTypeStreamingTable,
			namespace:         "lakeview.ods",
			owner:             "交易数据域",
			environment:       "prod",
			status:            DeclarativeStatusActive,
			definitionVersion: "def-v18",
			sql: `CREATE OR REFRESH STREAMING TABLE lakeview.ods.fact_orders
  TARGET_LAG = '5 minutes'
  WAREHOUSE = wh_analytics_large
AS
SELECT
  order_id,
  event_time,
  customer_id,
  warehouse_id,
  payload
FROM STREAM postgres_trade.public.orders;`,
			targetLagSeconds:   300,
			targetLagText:      "5 minutes",
			targetLagSource:    "定义 SQL · TARGET_LAG = '5 minutes'（内置演示定义）",
			mode:               RefreshModeIncremental,
			modeReason:         "上游 PostgreSQL 提供逻辑复制位点，可按主键合并变更，不需要整表重写。",
			nextRefreshSeconds: 120,
			lastRefreshAgo:     3 * time.Minute,
			lastRefreshResult:  RefreshResultSucceeded,
			lastDuration:       18 * time.Second,
			consistencyGroup:   "cg-hourly-realtime",
			runs: []declarativeRunSeed{
				{idSuffix: "01", mode: RefreshModeIncremental, modeReason: "增量：逻辑复制位点推进 42k 条订单变更。", trigger: RefreshTriggerAutomatic, triggerReason: "到达 5 分钟目标新鲜度窗口，自动增量刷新。", startedAgo: 63 * time.Minute, duration: 17 * time.Second, rows: 42_000, bytes: 31_000_000, warehouseID: "wh-analytics-large", cost: 0.09, result: RefreshResultSucceeded, inputSnapshot: "orders@lsn-8820190", outputSnapshot: "fact_orders@20261203-2100"},
				{idSuffix: "02", mode: RefreshModeIncremental, modeReason: "增量：人工触发后按逻辑复制位点补齐 40k 条订单变更。", trigger: RefreshTriggerManual, triggerReason: "运维在核对支付对账后手动申请刷新（演示历史）。", startedAgo: 48 * time.Minute, duration: 16 * time.Second, rows: 40_000, bytes: 30_000_000, warehouseID: "wh-analytics-large", cost: 0.09, result: RefreshResultSucceeded, inputSnapshot: "orders@lsn-8822400", outputSnapshot: "fact_orders@20261203-2115"},
				{idSuffix: "03", mode: RefreshModeIncremental, modeReason: "增量：逻辑复制位点推进 45k 条订单变更。", trigger: RefreshTriggerAutomatic, triggerReason: "到达 5 分钟目标新鲜度窗口，自动增量刷新。", startedAgo: 33 * time.Minute, duration: 19 * time.Second, rows: 45_000, bytes: 33_000_000, warehouseID: "wh-analytics-large", cost: 0.10, result: RefreshResultSucceeded, inputSnapshot: "orders@lsn-8826300", outputSnapshot: "fact_orders@20261203-2130"},
				skippedRun(18*time.Minute, "上游逻辑复制位点未推进，本次没有可应用的变更。"),
				{idSuffix: "05", mode: RefreshModeIncremental, modeReason: "增量：逻辑复制位点推进 44k 条订单变更。", trigger: RefreshTriggerAutomatic, triggerReason: "到达 5 分钟目标新鲜度窗口，自动增量刷新。", startedAgo: 3*time.Minute + 18*time.Second, duration: 18 * time.Second, rows: 44_000, bytes: 32_000_000, warehouseID: "wh-analytics-large", cost: 0.10, result: RefreshResultSucceeded, inputSnapshot: "orders@lsn-8831400", outputSnapshot: "fact_orders@20261203-2159"},
			},
			backfill: &declarativeBackfillSeed{
				status:         DeclarativeBackfillPendingApproval,
				fromAgo:        30 * 24 * time.Hour,
				toAgo:          15 * 24 * time.Hour,
				partitionCount: 15,
				processed:      0,
				progress:       floatPointer(0),
				idempotency:    "按 order_id 幂等 upsert；同一窗口重跑不会产生重复订单行。",
				note:           "回填申请等待人工审批；审批通过前不会启动任何回填。",
			},
			note: "回填待审批对象：冻结范围与回填进度来自演示编排，未执行任何回填。",
		},
		{
			id:                "customer-360-daily",
			name:              "customer_360_daily",
			objectType:        DeclarativeTypeStreamingTable,
			namespace:         "lakeview.ads",
			owner:             "客户数据域",
			environment:       "prod",
			status:            DeclarativeStatusPaused,
			definitionVersion: "def-v3",
			sql: `CREATE OR REFRESH STREAMING TABLE lakeview.ads.customer_360_daily
  TARGET_LAG = '1 day'
  WAREHOUSE = wh_etl_medium
AS
SELECT
  customer_id,
  membership_tier,
  lifetime_value,
  last_seen_at,
  tags
FROM lakeview.ads.customer_360;`,
			targetLagSeconds:  86400,
			targetLagText:     "1 day",
			targetLagSource:   "定义 SQL · TARGET_LAG = '1 day'（内置演示定义）",
			mode:              RefreshModeFull,
			modeReason:        "上游 customer_360 是视图且没有变更位点，声明式定义选择每日全量覆盖。",
			fullReason:        "每日 INSERT OVERWRITE 全量重建；上游视图不支持增量读取。",
			pausedReason:      "对象已暂停 14 天：调度器不再排定刷新，最近一次成功刷新时间只来自历史记录；暂停不等于删除，历史快照仍可读。",
			lastRefreshAgo:    14 * 24 * time.Hour,
			lastRefreshResult: RefreshResultSucceeded,
			lastDuration:      6*time.Minute + 10*time.Second,
			consistencyGroup:  "cg-serving-layer",
			note:              "暂停对象：定义与依赖仍可读，调度、失败、一致性、成本与刷新历史均为未采集。",
		},
	}
}

func floatPointer(value float64) *float64 {
	cloned := value
	return &cloned
}

func int64Pointer(value int64) *int64 {
	cloned := value
	return &cloned
}

func buildDeclarativeObject(seed declarativeSeed, index *lineageIndex, now time.Time) *DeclarativeObject {
	object := &DeclarativeObject{
		ID:          seed.id,
		Name:        seed.name,
		Type:        seed.objectType,
		Namespace:   seed.namespace,
		Owner:       seed.owner,
		Environment: seed.environment,
		Status:      seed.status,
		Definition: DeclarativeDefinition{
			SQL:              seed.sql,
			Version:          seed.definitionVersion,
			DefinedAt:        demoTime(now, -30*24*time.Hour),
			TargetLagSeconds: seed.targetLagSeconds,
			TargetLagText:    seed.targetLagText,
			TargetLag:        seed.targetLagText,
			TargetLagSource:  seed.targetLagSource,
			Note:             DeclarativeDefinitionNote,
			Evidence:         demoDeclarativeEvidence("对象定义 · " + seed.name),
		},
		Dependencies: buildDeclarativeDependencies(index, seed.id, seed.extraBaseTables),
		RefreshMode: DeclarativeRefreshModeInfo{
			Mode:               seed.mode,
			ModeLabel:          RefreshModeLabel(seed.mode),
			Reason:             seed.modeReason,
			FullRefreshReason:  seed.fullReason,
			ReinitializeReason: seed.reinitializeReason,
			Reinitialized:      seed.reinitialized,
			Note:               "模式原因来自演示定义与上游能力评估；全量刷新与重新初始化必须分别记录触发原因。",
			Evidence:           demoDeclarativeEvidence("刷新模式 · " + seed.name),
		},
		ConsistencyGroupID: seed.consistencyGroup,
		Note:               seed.note,
		Evidence:           demoDeclarativeEvidence("声明式对象 · " + seed.name),
	}
	if seed.lastReinitialized > 0 {
		object.RefreshMode.LastReinitializedAt = demoTime(now, -seed.lastReinitialized)
	}
	if seed.lastFullRefresh > 0 {
		object.RefreshMode.LastFullRefreshAt = demoTime(now, -seed.lastFullRefresh)
	}

	runs := make([]RefreshRun, 0, len(seed.runs))
	for _, runSeed := range seed.runs {
		startedAt := now.Add(-runSeed.startedAgo)
		endedAt := startedAt.Add(runSeed.duration)
		cost := runSeed.cost
		if runSeed.result == RefreshResultSkipped {
			cost = 0
		}
		run := RefreshRun{
			RefreshID:        fmt.Sprintf("refresh-%s-%s", seed.id, runSeed.idSuffix),
			ObjectID:         seed.id,
			Mode:             runSeed.mode,
			ModeLabel:        RefreshModeLabel(runSeed.mode),
			ModeReason:       runSeed.modeReason,
			Trigger:          runSeed.trigger,
			TriggerLabel:     RefreshTriggerLabel(runSeed.trigger),
			TriggerReason:    runSeed.triggerReason,
			StartedAt:        startedAt.UTC(),
			EndedAt:          endedAt.UTC(),
			DurationMs:       runSeed.duration.Milliseconds(),
			RowsProcessed:    runSeed.rows,
			BytesProcessed:   runSeed.bytes,
			WarehouseID:      runSeed.warehouseID,
			WarehouseName:    declarativeWarehouseName(runSeed.warehouseID),
			EstimatedCost:    cost,
			Currency:         "USD",
			CostBasis:        CostBasisEstimate,
			CostBasisLabel:   CostBasisLabel(CostBasisEstimate),
			BillingStatus:    CostBasisBillingStatus(CostBasisEstimate),
			IsEstimate:       true,
			CostEstimateNote: "按 Warehouse 规格与刷新时长推算的估算值，不是账单。",
			Result:           runSeed.result,
			ResultLabel:      RefreshResultLabel(runSeed.result),
			SkipReason:       runSeed.skipReason,
			FailureReason:    runSeed.failureReason,
			ErrorExcerpt:     runSeed.errorExcerpt,
			InputSnapshot:    runSeed.inputSnapshot,
			OutputSnapshot:   runSeed.outputSnapshot,
			Reinitialized:    runSeed.reinitialized,
			Evidence:         demoDeclarativeEvidence(fmt.Sprintf("刷新历史 · %s · %s", seed.name, runSeed.idSuffix)),
		}
		runs = append(runs, run)
	}
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].StartedAt.After(runs[j].StartedAt) })
	object.Refreshes = runs

	object.RefreshSummary = summarizeDeclarativeRuns(seed.name, runs)
	object.Schedule = declarativeScheduleFor(seed, runs, now)
	object.Failure = declarativeFailureFor(seed, runs, now)
	object.FreezeBackfill = declarativeBackfillFor(seed, now)
	object.Costs = declarativeCostsFor(object, runs)
	object.LastSuccessfulAt = lastSuccessAt(runs)

	if object.Status == DeclarativeStatusPaused {
		applyPausedDeclarativeBlocks(object, seed.pausedReason)
	}

	// 一致性组在 objects 全部构造完成后统一计算；这里先给出成员清单的占位状态。
	object.Consistency = DeclarativeConsistency{
		DeclarativeBlockState: DeclarativeBlockState{State: DataStateCollected},
		GroupID:               seed.consistencyGroup,
		Members:               []DeclarativeConsistencyMember{},
		Status:                ConsistencyStatusNotCollected,
		StatusLabel:           ConsistencyStatusLabel(ConsistencyStatusNotCollected),
		Evidence:              demoDeclarativeEvidence("一致性快照 · " + seed.name),
	}
	return object
}

func summarizeDeclarativeRuns(name string, runs []RefreshRun) DeclarativeRefreshSummary {
	summary := DeclarativeRefreshSummary{
		DeclarativeBlockState: DeclarativeBlockState{State: DataStateCollected},
		RunCount:              len(runs),
		Note:                  "刷新历史只包含已结束的刷新；刷新中的执行不计入结果统计。",
		Evidence:              demoDeclarativeEvidence("刷新历史聚合 · " + name),
	}
	for _, run := range runs {
		switch run.Result {
		case RefreshResultSucceeded:
			summary.SucceededRuns++
		case RefreshResultFailed:
			summary.FailedRuns++
		case RefreshResultSkipped:
			summary.SkippedRuns++
		}
		summary.TotalRowsProcessed += run.RowsProcessed
		summary.TotalBytesProcessed += run.BytesProcessed
	}
	if len(runs) > 0 {
		ended := runs[0].EndedAt
		summary.LastRefreshAt = &ended
	}
	for _, run := range runs {
		if run.Result == RefreshResultSucceeded {
			ended := run.EndedAt
			summary.LastSuccessAt = &ended
			break
		}
	}
	for _, run := range runs {
		if run.Result == RefreshResultFailed {
			ended := run.EndedAt
			summary.LastFailureAt = &ended
			break
		}
	}
	return summary
}

func lastSuccessAt(runs []RefreshRun) *time.Time {
	for _, run := range runs {
		if run.Result == RefreshResultSucceeded {
			ended := run.EndedAt
			return &ended
		}
	}
	return nil
}

func declarativeScheduleFor(seed declarativeSeed, runs []RefreshRun, now time.Time) DeclarativeSchedule {
	schedule := DeclarativeSchedule{
		DeclarativeBlockState:   DeclarativeBlockState{State: DataStateCollected},
		NextRefreshSource:       "声明式调度器按 TARGET_LAG 推导（内置演示排程）",
		RefreshInProgress:       seed.refreshInProgress,
		CurrentRefreshMode:      seed.currentMode,
		CurrentRefreshModeLabel: RefreshModeLabel(seed.currentMode),
		CurrentRefreshNote:      "刷新中的执行尚未结束，因此不进入刷新历史结果；这里的开始时间不代表完成。",
		Note:                    "上次与下次刷新时间来自演示排程；当前未连接真实刷新执行器。",
		Evidence:                demoDeclarativeEvidence("调度与执行 · " + seed.name),
	}
	if len(runs) > 0 {
		ended := runs[0].EndedAt
		schedule.LastRefreshAt = &ended
		schedule.LastRefreshResult = runs[0].Result
		schedule.LastRefreshResultLabel = RefreshResultLabel(runs[0].Result)
		duration := runs[0].DurationMs
		schedule.LastDurationMs = &duration
	}
	if seed.refreshInProgress {
		schedule.CurrentRefreshStartedAt = demoTime(now, -seed.currentStartedAgo)
	}
	if seed.nextRefreshSeconds != 0 {
		next := now.Add(time.Duration(seed.nextRefreshSeconds) * time.Second)
		schedule.NextRefreshAt = &next
		if seed.nextRefreshSeconds < 0 {
			schedule.Note = "下次刷新时间已经逾期：最近一次刷新失败后调度器尚未重新排定。"
		}
	}
	return schedule
}

func declarativeFailureFor(seed declarativeSeed, runs []RefreshRun, now time.Time) DeclarativeFailure {
	failure := DeclarativeFailure{
		DeclarativeBlockState: DeclarativeBlockState{State: DataStateCollected},
		Note:                  "已采集的刷新历史中没有失败记录。",
		Evidence:              demoDeclarativeEvidence("最近失败 · " + seed.name),
	}
	if seed.failure != nil {
		failure.HasFailure = true
		failure.LastFailedAt = demoTime(now, -seed.failure.ago)
		failure.Reason = seed.failure.reason
		failure.ErrorExcerpt = seed.failure.errorExcerpt
		failure.ConsecutiveFailures = seed.failure.consecutive
		failure.Note = "失败原因与错误摘录来自演示刷新历史；失败不等于对象定义无效。"
		return failure
	}
	for _, run := range runs {
		if run.Result == RefreshResultFailed {
			ended := run.EndedAt
			failure.HasFailure = true
			failure.LastFailedAt = &ended
			failure.Reason = run.FailureReason
			failure.ErrorExcerpt = run.ErrorExcerpt
			failure.ConsecutiveFailures = 1
			break
		}
	}
	return failure
}

func declarativeBackfillFor(seed declarativeSeed, now time.Time) DeclarativeBackfill {
	if seed.backfill == nil {
		return DeclarativeBackfill{
			DeclarativeBlockState: DeclarativeBlockState{State: DataStateCollected},
			Status:                DeclarativeBackfillNone,
			StatusLabel:           DeclarativeBackfillStatusLabel(DeclarativeBackfillNone),
			Range:                 DeclarativeFreezeRange{Kind: "none", Partitions: []string{}, Text: "未声明冻结范围"},
			ProcessedPartitions:   0,
			TotalPartitions:       0,
			IdempotencyNote:       "未登记冻结与回填。",
			Note:                  "当前对象没有冻结范围或回填申请。",
			Evidence:              demoDeclarativeEvidence("冻结与回填 · " + seed.name),
		}
	}
	backfill := DeclarativeBackfill{
		DeclarativeBlockState: DeclarativeBlockState{State: DataStateCollected},
		Status:                seed.backfill.status,
		StatusLabel:           DeclarativeBackfillStatusLabel(seed.backfill.status),
		Range: DeclarativeFreezeRange{
			Kind:       "time-range",
			From:       demoTime(now, -seed.backfill.fromAgo),
			To:         demoTime(now, -seed.backfill.toAgo),
			Partitions: demoPartitions(now, seed.backfill.fromAgo, seed.backfill.toAgo, seed.backfill.partitionCount),
			Text:       fmt.Sprintf("按时间区间冻结并从回填队列读取，共 %d 个分区（演示构造）", seed.backfill.partitionCount),
		},
		ProgressPercent:     cloneFloatPointer(seed.backfill.progress),
		ProcessedPartitions: seed.backfill.processed,
		TotalPartitions:     seed.backfill.partitionCount,
		IdempotencyNote:     seed.backfill.idempotency,
		Note:                seed.backfill.note,
		Evidence:            demoDeclarativeEvidence("冻结与回填 · " + seed.name),
	}
	return backfill
}

func cloneFloatPointer(in *float64) *float64 {
	if in == nil {
		return nil
	}
	out := *in
	return &out
}

func demoPartitions(now time.Time, fromAgo, toAgo time.Duration, count int) []string {
	if count <= 0 {
		return []string{}
	}
	start := now.Add(-fromAgo).UTC()
	end := now.Add(-toAgo).UTC()
	if !end.After(start) {
		return []string{}
	}
	step := end.Sub(start) / time.Duration(count)
	partitions := make([]string, 0, count)
	for index := 0; index < count; index++ {
		partitions = append(partitions, start.Add(step*time.Duration(index)).Format("2006-01-02"))
	}
	return partitions
}

func declarativeCostsFor(object *DeclarativeObject, runs []RefreshRun) DeclarativeCostAggregate {
	costs := DeclarativeCostAggregate{
		DeclarativeBlockState: DeclarativeBlockState{State: DataStateCollected},
		Currency:              "USD",
		CostBasis:             CostBasisEstimate,
		CostBasisLabel:        CostBasisLabel(CostBasisEstimate),
		BillingStatus:         CostBasisBillingStatus(CostBasisEstimate),
		IsEstimate:            true,
		Window:                "最近一次成功刷新与当前刷新历史窗口（演示构造）",
		Note:                  "按对象归集的估算刷新成本，不是账单；跳过刷新成本为 0，但仍计入刷新次数。",
		Evidence:              demoDeclarativeEvidence("刷新成本归集 · " + object.Name),
	}
	costs.Attribution = CostAttribution{
		Project:     "lakeview-modernization",
		Environment: object.Environment,
		Domain:      object.Owner,
		Owner:       object.Owner,
		AssetID:     declarativeOutputAssetID(object.ID),
		Warehouse:   "",
	}
	for _, run := range runs {
		costs.TotalEstimatedCost += run.EstimatedCost
		costs.RowsProcessed += run.RowsProcessed
		costs.BytesProcessed += run.BytesProcessed
		costs.RunCount++
		if run.WarehouseName != "" && costs.Attribution.Warehouse == "" {
			costs.Attribution.Warehouse = run.WarehouseID
		}
	}
	if costs.RunCount > 0 {
		costs.AverageEstimatedCost = costs.TotalEstimatedCost / float64(costs.RunCount)
		costs.LastRefreshCost = runs[0].EstimatedCost
	}
	return costs
}

// declarativeOutputAssetID 把声明式对象映射到演示目录资产（仅用于成本归集与跨页跳转）。
func declarativeOutputAssetID(objectID string) string {
	switch objectID {
	case "orders", "payment", "inventory", "customer-360-daily":
		if objectID == "customer-360-daily" {
			return "customer"
		}
		return objectID
	case "dt-growth-funnel":
		return "events"
	case "starrocks-payment":
		return "payment"
	default:
		return ""
	}
}

func applyPausedDeclarativeBlocks(object *DeclarativeObject, reason string) {
	if strings.TrimSpace(reason) == "" {
		reason = "对象已暂停：该区块未采集。"
	}
	object.Schedule = DeclarativeSchedule{
		DeclarativeBlockState: DeclarativeBlockState{State: DataStateNotCollected, Reason: reason},
		NextRefreshSource:     "未排定（对象已暂停）",
		CurrentRefreshNote:    "对象已暂停，没有进行中的刷新。",
		Note:                  "暂停对象不再排定下次刷新；最近一次刷新时间仍保留在对象摘要中。",
		Evidence:              demoDeclarativeEvidence("调度与执行 · " + object.Name + " · 未采集"),
	}
	object.Failure = DeclarativeFailure{
		DeclarativeBlockState: DeclarativeBlockState{State: DataStateNotCollected, Reason: reason},
		Note:                  "对象已暂停：最近失败信息未采集。",
		Evidence:              demoDeclarativeEvidence("最近失败 · " + object.Name + " · 未采集"),
	}
	object.FreezeBackfill = DeclarativeBackfill{
		DeclarativeBlockState: DeclarativeBlockState{State: DataStateNotCollected, Reason: reason},
		Status:                DeclarativeBackfillNone,
		StatusLabel:           DeclarativeBackfillStatusLabel(DeclarativeBackfillNone),
		Range:                 DeclarativeFreezeRange{Kind: "none", Partitions: []string{}, Text: "未采集冻结范围"},
		IdempotencyNote:       "对象已暂停：幂等说明未采集。",
		Note:                  "对象已暂停：冻结与回填状态未采集。",
		Evidence:              demoDeclarativeEvidence("冻结与回填 · " + object.Name + " · 未采集"),
	}
	object.Costs = DeclarativeCostAggregate{
		DeclarativeBlockState: DeclarativeBlockState{State: DataStateNotCollected, Reason: reason},
		Currency:              "USD",
		CostBasis:             CostBasisEstimate,
		CostBasisLabel:        CostBasisLabel(CostBasisEstimate),
		BillingStatus:         CostBasisBillingStatus(CostBasisEstimate),
		IsEstimate:            true,
		Window:                "对象已暂停 · 未采集刷新成本",
		Note:                  "对象已暂停：刷新成本未采集，不能用历史成本推断当前成本。",
		Evidence:              demoDeclarativeEvidence("刷新成本归集 · " + object.Name + " · 未采集"),
	}
	object.RefreshSummary = DeclarativeRefreshSummary{
		DeclarativeBlockState: DeclarativeBlockState{State: DataStateNotCollected, Reason: reason},
		Note:                  "对象已暂停：刷新历史未采集。",
		Evidence:              demoDeclarativeEvidence("刷新历史聚合 · " + object.Name + " · 未采集"),
	}
	object.Refreshes = []RefreshRun{}
}

// buildDeclarativeConsistency 根据一致性组成员与最近成功刷新时间计算三态。
func buildDeclarativeConsistency(object *DeclarativeObject, objects []*DeclarativeObject, now time.Time) DeclarativeConsistency {
	groupID := object.ConsistencyGroupID
	groupName := ""
	members := make([]DeclarativeConsistencyMember, 0, 3)
	if groupID != "" {
		for _, candidate := range objects {
			if candidate.ConsistencyGroupID != groupID {
				continue
			}
			member := DeclarativeConsistencyMember{
				ObjectID:   candidate.ID,
				Name:       candidate.Name,
				Type:       candidate.Type,
				TypeLabel:  DeclarativeObjectTypeLabel(candidate.Type),
				State:      ConsistencyMemberNotCollected,
				StateLabel: ConsistencyMemberStateLabel(ConsistencyMemberNotCollected),
				Note:       "未采集最近一次成功刷新时间。",
			}
			if candidate.LastSuccessfulAt != nil {
				member.LastRefreshAt = cloneDeclarativeTime(candidate.LastSuccessfulAt)
				member.ActualLagSeconds = int64Pointer(int64(now.Sub(*candidate.LastSuccessfulAt).Seconds()))
				member.Note = "最近一次成功刷新结束时间。"
			} else if candidate.Status == DeclarativeStatusPaused {
				member.Note = "对象已暂停，未参与当前一致快照采集。"
			}
			members = append(members, member)
		}
		sort.SliceStable(members, func(i, j int) bool { return members[i].Name < members[j].Name })
		groupName = declarativeGroupName(groupID)
	}
	consistency := DeclarativeConsistency{
		DeclarativeBlockState: DeclarativeBlockState{State: DataStateCollected},
		GroupID:               groupID,
		GroupName:             groupName,
		Members:               members,
		MemberCount:           len(members),
		Status:                ConsistencyStatusNotCollected,
		StatusLabel:           ConsistencyStatusLabel(ConsistencyStatusNotCollected),
		SnapshotSource:        "共享刷新窗口提交的 Iceberg Snapshot（演示构造）",
		Evidence:              demoDeclarativeEvidence("一致性快照 · " + object.Name),
	}
	if groupID == "" {
		consistency.State = DataStateNotCollected
		consistency.Reason = "该对象不属于任何一致性快照组。"
		consistency.Note = "没有一致性组：无法判断与其他对象的共享快照时间。"
		return consistency
	}
	// 暂停对象自身的一致性区块固定为未采集；其他成员仍可看到组的部分落后。
	if object.Status == DeclarativeStatusPaused {
		consistency.State = DataStateNotCollected
		consistency.Reason = "对象已暂停：未参与当前一致快照采集。"
		consistency.Note = "暂停对象的成员信息仍然保留，但没有可用于一致性判定的刷新证据。"
		return consistency
	}
	// 目标快照时间是已采集成员中最近的刷新时间；一致快照时间只在所有成员对齐时给出。
	var targetSnapshot *time.Time
	for _, member := range members {
		if member.LastRefreshAt == nil {
			continue
		}
		if targetSnapshot == nil || member.LastRefreshAt.After(*targetSnapshot) {
			targetSnapshot = cloneDeclarativeTime(member.LastRefreshAt)
		}
	}
	consistency.TargetSnapshotAt = targetSnapshot
	pausedMembers := map[string]bool{}
	for _, candidate := range objects {
		if candidate.ConsistencyGroupID == groupID && candidate.Status == DeclarativeStatusPaused {
			pausedMembers[candidate.ID] = true
		}
	}
	allCollected := true
	allConsistent := true
	for index := range consistency.Members {
		member := &consistency.Members[index]
		switch {
		case member.LastRefreshAt == nil:
			allCollected = false
			allConsistent = false
			consistency.MissingCount++
			member.State = ConsistencyMemberNotCollected
			member.StateLabel = ConsistencyMemberStateLabel(ConsistencyMemberNotCollected)
		case pausedMembers[member.ObjectID]:
			allCollected = false
			allConsistent = false
			consistency.MissingCount++
			member.State = ConsistencyMemberNotCollected
			member.StateLabel = ConsistencyMemberStateLabel(ConsistencyMemberNotCollected)
			member.Note = "对象已暂停：最近成功刷新时间仅作历史参考，不参与当前一致性判定。"
		case targetSnapshot != nil && member.LastRefreshAt.Equal(*targetSnapshot):
			consistency.ConsistentCount++
			member.State = ConsistencyMemberConsistent
			member.StateLabel = ConsistencyMemberStateLabel(ConsistencyMemberConsistent)
		default:
			allConsistent = false
			consistency.LaggingCount++
			member.State = ConsistencyMemberLagging
			member.StateLabel = ConsistencyMemberStateLabel(ConsistencyMemberLagging)
			if targetSnapshot != nil {
				member.Note = fmt.Sprintf("最近成功刷新比组快照早 %d 秒。", int64(targetSnapshot.Sub(*member.LastRefreshAt).Seconds()))
			}
		}
	}
	switch {
	case !allCollected && consistency.ConsistentCount == 0 && consistency.LaggingCount == 0:
		consistency.Status = ConsistencyStatusNotCollected
	case allCollected && allConsistent:
		consistency.Status = ConsistencyStatusConsistent
		consistency.ConsistentSnapshotAt = cloneDeclarativeTime(targetSnapshot)
		consistency.Note = "所有成员最近一次成功刷新共享同一快照时间，一致性已达成。"
	default:
		consistency.Status = ConsistencyStatusPartial
		consistency.Note = "成员最近一次成功刷新时间不一致或部分成员未采集：组内一致性仅部分达成。"
	}
	if consistency.Status == ConsistencyStatusNotCollected {
		consistency.State = DataStateNotCollected
		consistency.Reason = "组内没有任何已采集的最近成功刷新时间。"
		if consistency.Note == "" {
			consistency.Note = "无法判定一致性：没有可用的成员快照时间。"
		}
	} else if consistency.Note == "" {
		consistency.Note = "一致性由成员最近一次成功刷新结束时间推导。"
	}
	consistency.StatusLabel = ConsistencyStatusLabel(consistency.Status)
	return consistency
}

func declarativeGroupName(groupID string) string {
	switch groupID {
	case "cg-hourly-realtime":
		return "整点实时一致快照组"
	case "cg-serving-layer":
		return "分析服务层一致快照组"
	default:
		return "未命名一致性组"
	}
}

// ---------------------------------------------------------------------------
// 读取与副本
// ---------------------------------------------------------------------------

func (object *DeclarativeObject) summary(now time.Time) DeclarativeObjectSummary {
	freshness := buildDeclarativeFreshness(object, now)
	summary := DeclarativeObjectSummary{
		ID:                     object.ID,
		Name:                   object.Name,
		Type:                   object.Type,
		TypeLabel:              DeclarativeObjectTypeLabel(object.Type),
		Namespace:              object.Namespace,
		Owner:                  object.Owner,
		Environment:            object.Environment,
		Status:                 object.Status,
		StatusLabel:            DeclarativeStatusLabel(object.Status),
		TargetLagSeconds:       object.Definition.TargetLagSeconds,
		TargetLagText:          object.Definition.TargetLagText,
		TargetLag:              object.Definition.TargetLagText,
		TargetLagSource:        object.Definition.TargetLagSource,
		ActualLagSeconds:       freshness.ActualLagSeconds,
		ActualLagSource:        freshness.ActualLagSource,
		FreshnessState:         freshness.State,
		FreshnessViolated:      freshness.Violated,
		FreshnessThresholdText: freshness.ThresholdText,
		RefreshMode:            object.RefreshMode.Mode,
		RefreshModeLabel:       object.RefreshMode.ModeLabel,
		ConsistencyGroupID:     object.Consistency.GroupID,
		ConsistencyGroupName:   object.Consistency.GroupName,
		ConsistencyStatus:      object.Consistency.Status,
		LastRefreshAt:          cloneDeclarativeTime(object.Schedule.LastRefreshAt),
		NextRefreshAt:          cloneDeclarativeTime(object.Schedule.NextRefreshAt),
		RefreshInProgress:      object.Schedule.RefreshInProgress,
		LineageNodeID:          object.Dependencies.LineageNodeID,
		LineageNodeKind:        object.Dependencies.LineageNodeKind,
		Note:                   object.Note,
		Evidence:               object.Evidence,
	}
	if object.Status == DeclarativeStatusPaused {
		summary.ConsistencyStatus = ConsistencyStatusNotCollected
	}
	return summary
}

func buildDeclarativeFreshness(object *DeclarativeObject, now time.Time) DeclarativeFreshness {
	freshness := DeclarativeFreshness{
		DeclarativeBlockState:   DeclarativeBlockState{State: DataStateCollected},
		TargetLagSeconds:        object.Definition.TargetLagSeconds,
		TargetLagText:           object.Definition.TargetLagText,
		TargetLagSource:         object.Definition.TargetLagSource,
		ActualLagSource:         DeclarativeFreshnessDerivation,
		LastSuccessfulRefreshAt: cloneDeclarativeTime(object.LastSuccessfulAt),
		Evidence:                demoDeclarativeEvidence("新鲜度 · " + object.Name),
	}
	if object.Status == DeclarativeStatusPaused {
		freshness.State = DataStateNotCollected
		freshness.Reason = "对象已暂停：没有当前刷新证据，实际新鲜度未采集。"
		freshness.ThresholdText = fmt.Sprintf("阈值：目标新鲜度 %s（%d 秒）；实际新鲜度未采集，不作违约判定。", object.Definition.TargetLagText, object.Definition.TargetLagSeconds)
		freshness.Note = "暂停对象不伪造 0 秒新鲜度。"
		return freshness
	}
	if object.LastSuccessfulAt == nil {
		freshness.State = DataStateNotCollected
		freshness.Reason = "刷新历史中没有成功刷新记录，无法推导实际新鲜度。"
		freshness.ThresholdText = fmt.Sprintf("阈值：目标新鲜度 %s（%d 秒）；实际新鲜度未采集。", object.Definition.TargetLagText, object.Definition.TargetLagSeconds)
		return freshness
	}
	actual := int64(now.Sub(*object.LastSuccessfulAt).Seconds())
	note := ""
	if actual < 0 {
		actual = 0
		note = "最近成功刷新时间晚于服务端当前时钟：已按 0 秒处理，并保留时钟偏差风险。"
	}
	freshness.ActualLagSeconds = &actual
	freshness.Violated = actual > object.Definition.TargetLagSeconds
	operator := "≤"
	if freshness.Violated {
		operator = ">"
	}
	freshness.ThresholdText = fmt.Sprintf("阈值：实际新鲜度 %d 秒 %s 目标新鲜度 %d 秒（%s）", actual, operator, object.Definition.TargetLagSeconds, object.Definition.TargetLagText)
	if freshness.Violated {
		freshness.Note = "实际新鲜度已超过 Target Lag：需要检查最近刷新失败、调度延迟或上游提交间隔。"
	} else {
		freshness.Note = "实际新鲜度在 Target Lag 之内；这只说明刷新时间，不验证数据内容。"
	}
	if note != "" {
		freshness.Note += note
	}
	return freshness
}

func (object *DeclarativeObject) detail(now time.Time) DeclarativeDetail {
	detail := DeclarativeDetail{
		Object:         object.summary(now),
		Freshness:      buildDeclarativeFreshness(object, now),
		Definition:     object.Definition,
		Dependencies:   object.Dependencies,
		RefreshMode:    object.RefreshMode,
		Schedule:       object.Schedule,
		Failure:        object.Failure,
		Consistency:    object.Consistency,
		FreezeBackfill: object.FreezeBackfill,
		Costs:          object.Costs,
		RefreshSummary: object.RefreshSummary,
		Note:           object.Note,
		Evidence:       object.Evidence,
	}
	// 详情读取必须返回深拷贝：调用方修改切片或时间指针不得污染演示域。
	detail.Definition.DefinedAt = cloneDeclarativeTime(object.Definition.DefinedAt)
	detail.Dependencies.BaseTables = cloneDeclarativeDependencies(object.Dependencies.BaseTables)
	detail.Dependencies.Downstream = cloneDeclarativeDependencies(object.Dependencies.Downstream)
	detail.RefreshMode.LastReinitializedAt = cloneDeclarativeTime(object.RefreshMode.LastReinitializedAt)
	detail.RefreshMode.LastFullRefreshAt = cloneDeclarativeTime(object.RefreshMode.LastFullRefreshAt)
	detail.Schedule = cloneDeclarativeSchedule(object.Schedule)
	detail.Failure.LastFailedAt = cloneDeclarativeTime(object.Failure.LastFailedAt)
	detail.Consistency = cloneDeclarativeConsistency(object.Consistency)
	detail.FreezeBackfill = cloneDeclarativeBackfill(object.FreezeBackfill)
	detail.RefreshSummary.LastRefreshAt = cloneDeclarativeTime(object.RefreshSummary.LastRefreshAt)
	detail.RefreshSummary.LastSuccessAt = cloneDeclarativeTime(object.RefreshSummary.LastSuccessAt)
	detail.RefreshSummary.LastFailureAt = cloneDeclarativeTime(object.RefreshSummary.LastFailureAt)
	return detail
}

// ---------------------------------------------------------------------------
// State 接口
// ---------------------------------------------------------------------------

// DeclarativeObjects 返回声明式对象清单 Collection[DeclarativeObjectSummary]。
func (s *State) DeclarativeObjects() Collection[DeclarativeObjectSummary] {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.declaratives == nil {
		collection, err := NewMissingCollection[DeclarativeObjectSummary](
			DataStateNotConnected,
			"控制面没有加载声明式刷新演示域",
			demoDeclarativeEvidence("声明式对象列表 · 未接入"),
		)
		if err != nil {
			return Collection[DeclarativeObjectSummary]{}
		}
		return collection
	}
	now := time.Now()
	items := make([]DeclarativeObjectSummary, 0, len(s.declaratives.objects))
	for _, object := range s.declaratives.objects {
		items = append(items, object.summary(now))
	}
	return NewCollection(items, demoDeclarativeEvidence("声明式对象列表"))
}

// DeclarativeObjectDetail 返回单个对象的完整明细 Record[DeclarativeDetail]。
func (s *State) DeclarativeObjectDetail(id string) (Record[DeclarativeDetail], error) {
	id = strings.TrimSpace(id)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.declaratives == nil {
		return Record[DeclarativeDetail]{}, ErrDeclarativeObjectUnknown
	}
	object, ok := s.declaratives.byID[id]
	if !ok {
		return Record[DeclarativeDetail]{}, ErrDeclarativeObjectUnknown
	}
	detail := object.detail(time.Now())
	return NewRecord(&detail, detail.Evidence), nil
}

// DeclarativeRefreshes 返回单对象的刷新历史 Collection[RefreshRun]。
// 暂停对象返回 not-collected 与原因，而不是 empty。
func (s *State) DeclarativeRefreshes(id string, limit int) (Collection[RefreshRun], error) {
	id = strings.TrimSpace(id)
	if limit < MinDeclarativeRefreshLimit || limit > MaxDeclarativeRefreshLimit {
		return Collection[RefreshRun]{}, fmt.Errorf("limit 必须是 %d 到 %d 之间的整数：%w", MinDeclarativeRefreshLimit, MaxDeclarativeRefreshLimit, ErrDeclarativeQueryInvalid)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.declaratives == nil {
		return Collection[RefreshRun]{}, ErrDeclarativeObjectUnknown
	}
	object, ok := s.declaratives.byID[id]
	if !ok {
		return Collection[RefreshRun]{}, ErrDeclarativeObjectUnknown
	}
	if object.Status == DeclarativeStatusPaused || object.RefreshSummary.State == DataStateNotCollected {
		reason := object.RefreshSummary.Reason
		if strings.TrimSpace(reason) == "" {
			reason = "对象已暂停：刷新历史未采集。"
		}
		collection, err := NewMissingCollection[RefreshRun](DataStateNotCollected, reason, demoDeclarativeEvidence("刷新历史 · "+object.Name+" · 未采集"))
		if err != nil {
			return Collection[RefreshRun]{}, err
		}
		return collection, nil
	}
	runs := object.Refreshes
	if len(runs) > limit {
		runs = runs[:limit]
	}
	return NewCollection(cloneRefreshRuns(runs), demoDeclarativeEvidence("刷新历史 · "+object.Name)), nil
}

// DeclarativeRequests 返回已登记的申请副本，供测试与后续审批页使用。
func (s *State) DeclarativeRequests() []DeclarativeRequest {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.declaratives == nil {
		return []DeclarativeRequest{}
	}
	out := make([]DeclarativeRequest, len(s.declaratives.requests))
	for index, request := range s.declaratives.requests {
		out[index] = cloneDeclarativeRequest(request)
	}
	return out
}

// CreateDeclarativeRequest 登记一条待审批的手动刷新 / 暂停 / 恢复申请。
// 它不会调用刷新执行器、不会改变对象状态，也不会把 executed 置为 true。
func (s *State) CreateDeclarativeRequest(id string, input DeclarativeRequestInput) (DeclarativeRequest, error) {
	id = strings.TrimSpace(id)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.declaratives == nil {
		return DeclarativeRequest{}, ErrDeclarativeObjectUnknown
	}
	object, ok := s.declaratives.byID[id]
	if !ok {
		return DeclarativeRequest{}, ErrDeclarativeObjectUnknown
	}
	now := time.Now()
	draft, err := parseDeclarativeRequestInput(input, object)
	if err != nil {
		return DeclarativeRequest{}, err
	}
	s.declaratives.requestSeq++
	request := DeclarativeRequest{
		RequestID:        fmt.Sprintf("declreq-%s-%d", object.ID, s.declaratives.requestSeq),
		ObjectID:         object.ID,
		ObjectName:       object.Name,
		Action:           draft.Action,
		ActionLabel:      DeclarativeRequestActionLabel(draft.Action),
		Reason:           draft.Reason,
		RequestedAt:      now.UTC(),
		RequiresApproval: true,
		Executed:         false,
		State:            DeclarativeRequestStatePending,
		Impact:           buildDeclarativeRequestImpact(object, draft.Action),
		RiskNotes:        declarativeRequestRiskNotes(draft.Action),
		Note:             DeclarativeRequestPendingNote,
		Evidence:         demoDeclarativeEvidence(fmt.Sprintf("声明式刷新申请 · %s · %s", object.Name, draft.Action)),
	}
	s.declaratives.requests = append(s.declaratives.requests, cloneDeclarativeRequest(request))
	return cloneDeclarativeRequest(request), nil
}

type declarativeRequestDraft struct {
	Action DeclarativeRequestAction
	Reason string
}

func parseDeclarativeRequestInput(input DeclarativeRequestInput, object *DeclarativeObject) (declarativeRequestDraft, error) {
	action := DeclarativeRequestAction(strings.TrimSpace(string(input.Action)))
	if !action.Valid() {
		return declarativeRequestDraft{}, fmt.Errorf("action 必须是 refresh、pause 或 resume，收到 %q：%w", input.Action, ErrDeclarativeRequestInvalid)
	}
	reason := strings.TrimSpace(input.Reason)
	if len([]rune(reason)) > DeclarativeMaxReasonRunes {
		return declarativeRequestDraft{}, fmt.Errorf("reason 不能超过 %d 个字符：%w", DeclarativeMaxReasonRunes, ErrDeclarativeRequestInvalid)
	}
	switch action {
	case DeclarativeRequestRefresh:
		if object.Status == DeclarativeStatusPaused {
			return declarativeRequestDraft{}, fmt.Errorf("对象 %q 已暂停，必须先提交恢复申请并通过审批后才能申请刷新：%w", object.ID, ErrDeclarativeRequestInvalid)
		}
		if object.Status == DeclarativeStatusInitializing || object.Schedule.RefreshInProgress {
			return declarativeRequestDraft{}, fmt.Errorf("对象 %q 正在初始化或刷新中，不能重复申请刷新：%w", object.ID, ErrDeclarativeRequestInvalid)
		}
	case DeclarativeRequestPause:
		if object.Status == DeclarativeStatusPaused {
			return declarativeRequestDraft{}, fmt.Errorf("对象 %q 已经是暂停状态，无需重复暂停：%w", object.ID, ErrDeclarativeRequestInvalid)
		}
		if object.Schedule.RefreshInProgress {
			return declarativeRequestDraft{}, fmt.Errorf("对象 %q 正在刷新中，暂停申请可能中断当前刷新，暂不受理：%w", object.ID, ErrDeclarativeRequestInvalid)
		}
	case DeclarativeRequestResume:
		if object.Status != DeclarativeStatusPaused {
			return declarativeRequestDraft{}, fmt.Errorf("对象 %q 当前不是暂停状态，无需恢复：%w", object.ID, ErrDeclarativeRequestInvalid)
		}
	}
	return declarativeRequestDraft{Action: action, Reason: reason}, nil
}

func buildDeclarativeRequestImpact(object *DeclarativeObject, action DeclarativeRequestAction) DeclarativeRequestImpact {
	impact := DeclarativeRequestImpact{
		Action:                action,
		ActionLabel:           DeclarativeRequestActionLabel(action),
		DownstreamNames:       []string{},
		DownstreamCount:       len(object.Dependencies.Downstream),
		MaskedDownstreamCount: object.Dependencies.MaskedDownstreamCount,
		ImpactEvaluated:       object.Dependencies.State == DataStateCollected,
		Evidence:              demoDeclarativeEvidence(fmt.Sprintf("申请影响 · %s · %s", object.Name, action)),
	}
	for _, dependency := range object.Dependencies.Downstream {
		if dependency.Masked {
			continue
		}
		impact.DownstreamNames = append(impact.DownstreamNames, dependency.Name)
	}
	switch action {
	case DeclarativeRequestPause:
		impact.NextRefreshNote = "暂停申请通过后，当前下次刷新时间将被取消；审批通过前排程保持不变。"
	case DeclarativeRequestResume:
		impact.NextRefreshNote = "恢复申请通过后，按声明式目标新鲜度重新排定刷新；首次刷新可能触发全量刷新。"
	default:
		impact.NextRefreshNote = "手动刷新申请通过后会占用 Warehouse 并产生新的输出快照；审批通过前不会排队。"
	}
	if object.Status != DeclarativeStatusPaused && object.Schedule.NextRefreshAt != nil {
		impact.NextRefreshAt = cloneDeclarativeTime(object.Schedule.NextRefreshAt)
	}
	if action == DeclarativeRequestPause {
		impact.NextRefreshAt = nil
	}
	if object.Costs.State == DataStateCollected && object.Costs.RunCount > 0 {
		estimatedCost := object.Costs.AverageEstimatedCost
		impact.EstimatedCost = &estimatedCost
		impact.CostNote = "按该对象历史刷新的平均估算成本推算；估算口径，不是账单。"
	} else {
		impact.CostNote = "该对象未采集刷新成本，无法估算本次申请成本。"
	}
	if object.RefreshSummary.State == DataStateCollected && object.RefreshSummary.RunCount > 0 {
		averageRows := object.RefreshSummary.TotalRowsProcessed / int64(object.RefreshSummary.RunCount)
		impact.EstimatedRows = &averageRows
		if object.Schedule.LastDurationMs != nil {
			estimatedDuration := *object.Schedule.LastDurationMs
			impact.EstimatedDurationMs = &estimatedDuration
		}
	}
	impact.ImpactNote = "影响范围基于演示血缘图中的直接下游与演示刷新成本；未执行任何动作。"
	return impact
}

func declarativeRequestRiskNotes(action DeclarativeRequestAction) []string {
	notes := []string{
		"只登记申请：不会执行刷新、暂停或恢复，也不会改变对象状态。",
		DeclarativeRequestRiskNote,
	}
	switch action {
	case DeclarativeRequestRefresh:
		notes = append(notes,
			"手动刷新会抢占 Warehouse 资源，可能推迟同仓库的其他刷新。",
			"刷新会改变下游读到的快照时间；下游缓存与仪表盘可能短时间读到新旧两个快照。",
		)
	case DeclarativeRequestPause:
		notes = append(notes,
			"暂停后对象停止刷新，实际新鲜度会持续增长并可能违反 Target Lag。",
			"下游仍可读取最后一次成功快照，但不会自动感知新数据缺口。",
		)
	case DeclarativeRequestResume:
		notes = append(notes,
			"恢复后首次刷新可能触发全量重新初始化，持续时间和成本高于增量刷新。",
			"暂停期间的数据缺口不会自动回填，需要单独提交回填申请。",
		)
	}
	return notes
}

// ---------------------------------------------------------------------------
// 演示域初始化
// ---------------------------------------------------------------------------

func demoDeclaratives(index *lineageIndex, now time.Time) *declarativeDomain {
	objects := demoDeclarativeObjects(index, now)
	domain := &declarativeDomain{
		objects:    objects,
		byID:       make(map[string]*DeclarativeObject, len(objects)),
		groupOrder: []string{},
		groups:     map[string][]string{},
		requests:   []DeclarativeRequest{},
	}
	for _, object := range objects {
		domain.byID[object.ID] = object
		if object.ConsistencyGroupID == "" {
			continue
		}
		if _, seen := domain.groups[object.ConsistencyGroupID]; !seen {
			domain.groupOrder = append(domain.groupOrder, object.ConsistencyGroupID)
		}
		domain.groups[object.ConsistencyGroupID] = append(domain.groups[object.ConsistencyGroupID], object.ID)
	}
	return domain
}
