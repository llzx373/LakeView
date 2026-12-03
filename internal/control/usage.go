package control

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 步骤 20 · 数据使用热度、消费者与共享关系（路线图 5.1.6、7.1、10.5）。
//
// 本文件提供四类按需接口的数据模型与演示数据，四者都不进入 2 秒一次的 SSE 快照：
//   - GET /api/v1/assets/{id}/usage            → Record[AssetUsage]
//   - GET /api/v1/assets/{id}/sharing          → Collection[SharingObject]
//   - GET /api/v1/usage/risk                   → Collection[RiskAsset]
//   - POST /api/v1/assets/{id}/deprecation-requests → 201 Record[DeprecationRequest]
//
// 语义边界（路线图 3.3 / 5.1.6 / 10.5 / 12.6）：
//   - 证据先于结论：全部数据来自内置使用热度演示数据，origin=demo、observedAt 为空、
//     isEstimate=true；未采集不等于「没有消费者」或「没有风险」；
//   - 只读意图不等于共享已受限：SharingObject.Intent 只是意图，实际权限仍以步骤 13 的
//     权限与访问页签为准；
//   - 通知与弃用只登记申请：本文件不包含任何发送通知、改变共享状态、改变弃用状态或
//     执行下线的代码路径；申请响应固定 requiresApproval=true、executed=false、state=pending；
//   - 长期无读取阈值可配置并披露：默认 30 天，可通过 unusedDays 在 1–365 天之间调整；
//     未采集最近读取时间时不做 long-unused 判定；
//   - 上下游依赖与血缘同源：直接上游（写入方）与直接下游（1 跳消费团队）由内置演示
//     血缘索引派生，与 GET /api/v1/assets/{id}/lineage 和影响分析保持一致。

// ---------------------------------------------------------------------------
// 常量
// ---------------------------------------------------------------------------

const (
	// UsageDemoSource 是本步骤全部演示数据的固定来源标签。
	UsageDemoSource = "内置使用热度演示数据"
	// UsageExecutionHeader 是弃用申请响应头 X-LakeView-Execution 的固定值。
	UsageExecutionHeader = "not-executed"
	// DefaultUsageRiskThresholdDays 是长期无读取的默认阈值（天）。
	DefaultUsageRiskThresholdDays = 30
	// MinUsageRiskThresholdDays / MaxUsageRiskThresholdDays 是 API 允许的阈值范围。
	MinUsageRiskThresholdDays = 1
	MaxUsageRiskThresholdDays = 365
	// UsageMaxReasonRunes 是弃用申请原因允许的最大字符数。
	UsageMaxReasonRunes = 200
	// UsageRiskScoringNote 公开风险评分规则，避免风险等级成为不可解释的黑箱。
	UsageRiskScoringNote = "风险评分规则：long-unused 2 分（存在活跃共享订阅再 +1）、no-owner 2 分、no-quality-rules 2 分、deprecated-with-consumers 4 分（存在未确认消费者再 +1）、同时存在多项风险 +1；总分 ≥5 为高、3–4 为中、≤2 为低。"
	// UsageDeprecationRequestPendingNote 说明申请登记与执行之间的边界。
	UsageDeprecationRequestPendingNote = "仅登记待审批申请：不会发送任何真实通知、不会改变共享或弃用状态、不会回收权限或停止写入；审批后仍需由具备权限的团队独立执行并留下验证证据。"
	// UsageDeprecationRequestRiskNote 说明登记申请不等于通知送达。
	UsageDeprecationRequestRiskNote = "申请登记不等于消费者已收到通知，也不等于消费者已确认迁移；通知送达与确认状态必须分别采集。"
	// UsageDeprecationRequestStateNote 说明登记申请不会改变资产弃用状态。
	UsageDeprecationRequestStateNote = "申请登记不会改变当前弃用状态；资产目录的弃用登记、使用与共享页签的状态机与申请记录三者互不代表。"
)

// ---------------------------------------------------------------------------
// 枚举
// ---------------------------------------------------------------------------

// ConsumerKind 是高频消费者的类型。
type ConsumerKind string

const (
	ConsumerKindUser        ConsumerKind = "user"
	ConsumerKindRole        ConsumerKind = "role"
	ConsumerKindQuery       ConsumerKind = "query"
	ConsumerKindDashboard   ConsumerKind = "dashboard"
	ConsumerKindApplication ConsumerKind = "application"
)

// ConsumerKinds 按展示顺序列出全部消费者类型。
func ConsumerKinds() []ConsumerKind {
	return []ConsumerKind{
		ConsumerKindUser,
		ConsumerKindRole,
		ConsumerKindQuery,
		ConsumerKindDashboard,
		ConsumerKindApplication,
	}
}

// Valid 判断消费者类型是否属于受支持枚举。
func (k ConsumerKind) Valid() bool {
	for _, candidate := range ConsumerKinds() {
		if candidate == k {
			return true
		}
	}
	return false
}

func consumerKindOrder(kind ConsumerKind) int {
	for index, candidate := range ConsumerKinds() {
		if candidate == kind {
			return index
		}
	}
	return len(ConsumerKinds())
}

// SharingObjectKind 是共享对象类型。
type SharingObjectKind string

const (
	SharingKindInternalListing    SharingObjectKind = "internal-listing"
	SharingKindMarketplace        SharingObjectKind = "marketplace"
	SharingKindExternalSubscriber SharingObjectKind = "external-subscriber"
)

// SharingObjectKinds 列出全部共享对象类型。
func SharingObjectKinds() []SharingObjectKind {
	return []SharingObjectKind{
		SharingKindInternalListing,
		SharingKindMarketplace,
		SharingKindExternalSubscriber,
	}
}

// Valid 判断共享对象类型是否属于受支持枚举。
func (k SharingObjectKind) Valid() bool {
	for _, candidate := range SharingObjectKinds() {
		if candidate == k {
			return true
		}
	}
	return false
}

// SharingScope 是共享范围。
type SharingScope string

const (
	SharingScopeOrganization      SharingScope = "organization"
	SharingScopeCrossAccount      SharingScope = "cross-account"
	SharingScopeCrossOrganization SharingScope = "cross-organization"
)

// SharingScopes 列出全部共享范围。
func SharingScopes() []SharingScope {
	return []SharingScope{SharingScopeOrganization, SharingScopeCrossAccount, SharingScopeCrossOrganization}
}

// Valid 判断共享范围是否属于受支持枚举。
func (s SharingScope) Valid() bool {
	for _, candidate := range SharingScopes() {
		if candidate == s {
			return true
		}
	}
	return false
}

// SharingIntent 是共享权限意图。意图不等于远端已强制生效。
type SharingIntent string

const (
	SharingIntentReadOnly  SharingIntent = "read-only"
	SharingIntentReadWrite SharingIntent = "read-write"
)

// SharingIntents 列出全部共享权限意图。
func SharingIntents() []SharingIntent {
	return []SharingIntent{SharingIntentReadOnly, SharingIntentReadWrite}
}

// Valid 判断权限意图是否属于受支持枚举。
func (i SharingIntent) Valid() bool {
	return i == SharingIntentReadOnly || i == SharingIntentReadWrite
}

// SharingRefreshState 是共享对象刷新状态。
type SharingRefreshState string

const (
	SharingRefreshSynced        SharingRefreshState = "synced"
	SharingRefreshPending       SharingRefreshState = "pending"
	SharingRefreshFailed        SharingRefreshState = "failed"
	SharingRefreshNotConfigured SharingRefreshState = "not-configured"
	SharingRefreshNotCollected  SharingRefreshState = "not-collected"
)

// SharingRefreshStates 按刷新进度列出全部状态。
func SharingRefreshStates() []SharingRefreshState {
	return []SharingRefreshState{
		SharingRefreshSynced,
		SharingRefreshPending,
		SharingRefreshFailed,
		SharingRefreshNotConfigured,
		SharingRefreshNotCollected,
	}
}

// Valid 判断刷新状态是否属于受支持枚举。
func (s SharingRefreshState) Valid() bool {
	for _, candidate := range SharingRefreshStates() {
		if candidate == s {
			return true
		}
	}
	return false
}

// HasFailureEvidence 表示该状态需要给出可读原因；未采集与未配置也必须解释。
func (s SharingRefreshState) HasFailureEvidence() bool {
	switch s {
	case SharingRefreshFailed, SharingRefreshNotConfigured, SharingRefreshNotCollected, SharingRefreshPending:
		return true
	default:
		return false
	}
}

// SharingSubscriberStatus 是订阅者状态。
type SharingSubscriberStatus string

const (
	SharingSubscriberActive    SharingSubscriberStatus = "active"
	SharingSubscriberPending   SharingSubscriberStatus = "pending"
	SharingSubscriberSuspended SharingSubscriberStatus = "suspended"
)

// SharingSubscriberStatuses 列出全部订阅者状态。
func SharingSubscriberStatuses() []SharingSubscriberStatus {
	return []SharingSubscriberStatus{SharingSubscriberActive, SharingSubscriberPending, SharingSubscriberSuspended}
}

// Valid 判断订阅者状态是否属于受支持枚举。
func (s SharingSubscriberStatus) Valid() bool {
	for _, candidate := range SharingSubscriberStatuses() {
		if candidate == s {
			return true
		}
	}
	return false
}

// RiskType 是风险资产类型。四种类型是路线图 5.1.6 的固定范围。
type RiskType string

const (
	RiskTypeLongUnused              RiskType = "long-unused"
	RiskTypeNoOwner                 RiskType = "no-owner"
	RiskTypeNoQualityRules          RiskType = "no-quality-rules"
	RiskTypeDeprecatedWithConsumers RiskType = "deprecated-with-consumers"
)

// RiskTypes 按判定顺序列出全部风险类型。
func RiskTypes() []RiskType {
	return []RiskType{
		RiskTypeLongUnused,
		RiskTypeNoOwner,
		RiskTypeNoQualityRules,
		RiskTypeDeprecatedWithConsumers,
	}
}

// Valid 判断风险类型是否属于受支持枚举。
func (t RiskType) Valid() bool {
	for _, candidate := range RiskTypes() {
		if candidate == t {
			return true
		}
	}
	return false
}

func riskTypeOrder(risk RiskType) int {
	for index, candidate := range RiskTypes() {
		if candidate == risk {
			return index
		}
	}
	return len(RiskTypes())
}

// RiskLevel 是风险资产等级。
type RiskLevel string

const (
	RiskLevelHigh   RiskLevel = "high"
	RiskLevelMedium RiskLevel = "medium"
	RiskLevelLow    RiskLevel = "low"
)

// RiskLevels 按严重程度列出全部风险等级。
func RiskLevels() []RiskLevel {
	return []RiskLevel{RiskLevelHigh, RiskLevelMedium, RiskLevelLow}
}

// Valid 判断风险等级是否属于受支持枚举。
func (l RiskLevel) Valid() bool {
	for _, candidate := range RiskLevels() {
		if candidate == l {
			return true
		}
	}
	return false
}

// DeprecationStatus 是弃用流程状态机的状态。
type DeprecationStatus string

const (
	DeprecationActive               DeprecationStatus = "active"
	DeprecationNoticeSent           DeprecationStatus = "notice-sent"
	DeprecationAwaitingConfirmation DeprecationStatus = "awaiting-confirmation"
	DeprecationConfirmed            DeprecationStatus = "confirmed"
	DeprecationDeprecated           DeprecationStatus = "deprecated"
)

// DeprecationStatuses 按流程顺序列出全部弃用状态。
func DeprecationStatuses() []DeprecationStatus {
	return []DeprecationStatus{
		DeprecationActive,
		DeprecationNoticeSent,
		DeprecationAwaitingConfirmation,
		DeprecationConfirmed,
		DeprecationDeprecated,
	}
}

// Valid 判断弃用状态是否属于受支持枚举。
func (s DeprecationStatus) Valid() bool {
	for _, candidate := range DeprecationStatuses() {
		if candidate == s {
			return true
		}
	}
	return false
}

// DeprecationRequestAction 是弃用申请动作。
type DeprecationRequestAction string

const (
	DeprecationActionNotifyConsumers    DeprecationRequestAction = "notify-consumers"
	DeprecationActionRequestDeprecation DeprecationRequestAction = "request-deprecation"
)

// DeprecationRequestActions 列出全部弃用申请动作。
func DeprecationRequestActions() []DeprecationRequestAction {
	return []DeprecationRequestAction{DeprecationActionNotifyConsumers, DeprecationActionRequestDeprecation}
}

// Valid 判断弃用申请动作是否属于受支持枚举。
func (a DeprecationRequestAction) Valid() bool {
	return a == DeprecationActionNotifyConsumers || a == DeprecationActionRequestDeprecation
}

// DeprecationRequestState 是弃用申请状态；本步骤只有 pending。
type DeprecationRequestState string

const (
	DeprecationRequestPending DeprecationRequestState = "pending"
)

// ---------------------------------------------------------------------------
// 模型
// ---------------------------------------------------------------------------

// UsageTrendPoint 是查询趋势中的一个窗口。
type UsageTrendPoint struct {
	Label       string    `json:"label"`
	StartAt     time.Time `json:"startAt"`
	EndAt       time.Time `json:"endAt"`
	QueryCount  int       `json:"queryCount"`
	UniqueUsers int       `json:"uniqueUsers"`
	ReadBytes   int64     `json:"readBytes"`
}

// UsageTrend 是查询趋势序列，必须带采样间隔与覆盖范围。
type UsageTrend struct {
	Points           []UsageTrendPoint `json:"points"`
	SamplingInterval string            `json:"samplingInterval"`
	Coverage         string            `json:"coverage"`
	Window           string            `json:"window"`
	PointCount       int               `json:"pointCount"`
	TotalQueryCount  int               `json:"totalQueryCount"`
	Note             string            `json:"note"`
	Evidence         EvidenceMeta      `json:"evidence"`
}

// UsagePeakHour 是按小时聚合的访问量。
type UsagePeakHour struct {
	Hour        int    `json:"hour"`
	Label       string `json:"label"`
	QueryCount  int    `json:"queryCount"`
	UniqueUsers int    `json:"uniqueUsers"`
}

// UsagePeak 是高峰期数据；peakHour 为空表示没有可用访问量，不能当作 0 点。
type UsagePeak struct {
	Window         string          `json:"window"`
	Hours          []UsagePeakHour `json:"hours"`
	PeakHour       *int            `json:"peakHour"`
	PeakQueryCount int             `json:"peakQueryCount"`
	Note           string          `json:"note"`
	Evidence       EvidenceMeta    `json:"evidence"`
}

// UsageSummary 是资产使用热度摘要。
type UsageSummary struct {
	QueryCount      int          `json:"queryCount"`
	UniqueUserCount int          `json:"uniqueUserCount"`
	LastAccessedAt  *time.Time   `json:"lastAccessedAt"`
	ReadBytes       int64        `json:"readBytes"`
	WrittenBytes    int64        `json:"writtenBytes"`
	ReadRows        int64        `json:"readRows"`
	Peak            UsagePeak    `json:"peak"`
	Trend           UsageTrend   `json:"trend"`
	Note            string       `json:"note"`
	Evidence        EvidenceMeta `json:"evidence"`
}

// TopConsumer 是高频消费者。ResultRows 为空表示结果规模未采集，不能当作 0 行。
type TopConsumer struct {
	Kind           ConsumerKind `json:"kind"`
	Name           string       `json:"name"`
	QueryCount     int          `json:"queryCount"`
	LastAccessedAt *time.Time   `json:"lastAccessedAt"`
	ResultRows     *int64       `json:"resultRows"`
	Note           string       `json:"note"`
	Evidence       EvidenceMeta `json:"evidence"`
}

// UpstreamDependency 是上游依赖方（写入方 Pipeline / 任务或外部来源节点）。
type UpstreamDependency struct {
	Kind       string       `json:"kind"`
	ID         string       `json:"id"`
	Name       string       `json:"name"`
	NodeID     string       `json:"nodeId"`
	NodeName   string       `json:"nodeName"`
	Role       string       `json:"role"`
	LastSeenAt *time.Time   `json:"lastSeenAt"`
	Note       string       `json:"note"`
	Evidence   EvidenceMeta `json:"evidence"`
}

// UpstreamDependencies 是上游依赖集合；state 说明写入方是否被采集到。
type UpstreamDependencies struct {
	Items    []UpstreamDependency `json:"items"`
	State    DataState            `json:"state"`
	Reason   string               `json:"reason,omitempty"`
	Note     string               `json:"note"`
	Evidence EvidenceMeta         `json:"evidence"`
}

// DownstreamTeam 是下游消费团队：团队名 + 资产数 + 消费者清单。
type DownstreamTeam struct {
	Team       string       `json:"team"`
	AssetCount int          `json:"assetCount"`
	Consumers  []string     `json:"consumers"`
	Evidence   EvidenceMeta `json:"evidence"`
}

// DownstreamConsumers 是下游消费团队集合，只统计血缘图的 1 跳直接下游。
type DownstreamConsumers struct {
	Teams           []DownstreamTeam `json:"teams"`
	TotalAssetCount int              `json:"totalAssetCount"`
	MaskedCount     int              `json:"maskedCount"`
	State           DataState        `json:"state"`
	Reason          string           `json:"reason,omitempty"`
	Note            string           `json:"note"`
	Evidence        EvidenceMeta     `json:"evidence"`
}

// SharingSubscriber 是共享对象的一个订阅者。
type SharingSubscriber struct {
	ID           string                  `json:"id"`
	AccountID    string                  `json:"accountId"`
	DisplayName  string                  `json:"displayName"`
	Status       SharingSubscriberStatus `json:"status"`
	SubscribedAt *time.Time              `json:"subscribedAt"`
	Note         string                  `json:"note"`
}

// SharingObject 是共享对象（内部数据产品清单 / 外部 Listing / 外部订阅）。
type SharingObject struct {
	ID                    string              `json:"id"`
	Name                  string              `json:"name"`
	Kind                  SharingObjectKind   `json:"kind"`
	Scope                 SharingScope        `json:"scope"`
	Intent                SharingIntent       `json:"intent"`
	RefreshState          SharingRefreshState `json:"refreshState"`
	LastSyncedAt          *time.Time          `json:"lastSyncedAt"`
	RefreshReason         string              `json:"refreshReason"`
	Subscribers           []SharingSubscriber `json:"subscribers"`
	SubscriberCount       int                 `json:"subscriberCount"`
	ActiveSubscriberCount int                 `json:"activeSubscriberCount"`
	Note                  string              `json:"note"`
	Evidence              EvidenceMeta        `json:"evidence"`
}

// DeprecationConsumer 是弃用通知与确认状态中的一个消费者。
type DeprecationConsumer struct {
	Name        string       `json:"name"`
	Kind        ConsumerKind `json:"kind"`
	NotifiedAt  *time.Time   `json:"notifiedAt"`
	Confirmed   bool         `json:"confirmed"`
	ConfirmedAt *time.Time   `json:"confirmedAt"`
	Note        string       `json:"note"`
}

// DeprecationState 是资产弃用流程状态机。
type DeprecationState struct {
	Status             DeprecationStatus     `json:"status"`
	CatalogDeprecated  bool                  `json:"catalogDeprecated"`
	DeprecatedAt       *time.Time            `json:"deprecatedAt"`
	NoticeSentAt       *time.Time            `json:"noticeSentAt"`
	ReplacementAssetID string                `json:"replacementAssetId"`
	Consumers          []DeprecationConsumer `json:"consumers"`
	ConfirmedCount     int                   `json:"confirmedCount"`
	UnconfirmedCount   int                   `json:"unconfirmedCount"`
	NextAction         string                `json:"nextAction"`
	NextActionExecuted bool                  `json:"nextActionExecuted"`
	Note               string                `json:"note"`
	Evidence           EvidenceMeta          `json:"evidence"`
}

// AssetUsage 是 GET /api/v1/assets/{id}/usage 的单对象载荷。
type AssetUsage struct {
	AssetID      string               `json:"assetId"`
	AssetName    string               `json:"assetName"`
	Namespace    string               `json:"namespace"`
	Summary      UsageSummary         `json:"summary"`
	TopConsumers []TopConsumer        `json:"topConsumers"`
	Upstream     UpstreamDependencies `json:"upstream"`
	Downstream   DownstreamConsumers  `json:"downstream"`
	Deprecation  DeprecationState     `json:"deprecation"`
	Note         string               `json:"note"`
	Evidence     EvidenceMeta         `json:"evidence"`
}

// RiskAsset 是跨资产聚合的风险资产条目。
type RiskAsset struct {
	AssetID                  string       `json:"assetId"`
	AssetName                string       `json:"assetName"`
	Namespace                string       `json:"namespace"`
	Owner                    string       `json:"owner"`
	OwnerSource              string       `json:"ownerSource"`
	OwnerMissing             bool         `json:"ownerMissing"`
	OwnerNote                string       `json:"ownerNote"`
	HasQualityRules          bool         `json:"hasQualityRules"`
	QualityRuleCount         int          `json:"qualityRuleCount"`
	EnabledQualityRuleCount  int          `json:"enabledQualityRuleCount"`
	LastReadAt               *time.Time   `json:"lastReadAt"`
	IdleDays                 int          `json:"idleDays"`
	LongUnused               bool         `json:"longUnused"`
	UnusedThresholdDays      int          `json:"unusedThresholdDays"`
	ThresholdNote            string       `json:"thresholdNote"`
	SharingObjectCount       int          `json:"sharingObjectCount"`
	ActiveSubscriberCount    int          `json:"activeSubscriberCount"`
	Deprecated               bool         `json:"deprecated"`
	UnconfirmedConsumerCount int          `json:"unconfirmedConsumerCount"`
	Risks                    []RiskType   `json:"risks"`
	Severity                 RiskLevel    `json:"severity"`
	Note                     string       `json:"note"`
	Evidence                 EvidenceMeta `json:"evidence"`
}

// DeprecationRequestInput 是弃用申请请求体。
type DeprecationRequestInput struct {
	Action DeprecationRequestAction `json:"action"`
	Reason string                   `json:"reason,omitempty"`
}

// DeprecationRequestImpact 是申请的影响范围，只描述不执行。
type DeprecationRequestImpact struct {
	DeprecationStatus        DeprecationStatus `json:"deprecationStatus"`
	ConsumerCount            int               `json:"consumerCount"`
	ConfirmedConsumerCount   int               `json:"confirmedConsumerCount"`
	UnconfirmedConsumerCount int               `json:"unconfirmedConsumerCount"`
	DownstreamAssetCount     int               `json:"downstreamAssetCount"`
	SharingObjectCount       int               `json:"sharingObjectCount"`
	ActiveSubscriberCount    int               `json:"activeSubscriberCount"`
	PlannedDeprecationAt     *time.Time        `json:"plannedDeprecationAt"`
	ReplacementAssetID       string            `json:"replacementAssetId"`
	Note                     string            `json:"note"`
	Evidence                 EvidenceMeta      `json:"evidence"`
}

// DeprecationRequest 是弃用申请记录；本步骤只登记不执行。
type DeprecationRequest struct {
	RequestID        string                   `json:"requestId"`
	AssetID          string                   `json:"assetId"`
	AssetName        string                   `json:"assetName"`
	Action           DeprecationRequestAction `json:"action"`
	Reason           string                   `json:"reason"`
	RequestedAt      time.Time                `json:"requestedAt"`
	RequiresApproval bool                     `json:"requiresApproval"`
	Executed         bool                     `json:"executed"`
	State            DeprecationRequestState  `json:"state"`
	Impact           DeprecationRequestImpact `json:"impact"`
	RiskNotes        []string                 `json:"riskNotes"`
	ExecutionNote    string                   `json:"executionNote"`
	Note             string                   `json:"note"`
	Evidence         EvidenceMeta             `json:"evidence"`
}

// ---------------------------------------------------------------------------
// 热度聚合（纯函数）
// ---------------------------------------------------------------------------

// UsageEvent 是聚合热度的最小事件单元。Count 表示该事件在统计窗口内重复发生的次数。
type UsageEvent struct {
	ConsumerKind ConsumerKind
	ConsumerName string
	Actor        string
	ActorRole    string
	SourceApp    string
	OccurredAt   time.Time
	Count        int
	ResultRows   *int64
}

// UsageAggregation 是访问事件聚合结果。
type UsageAggregation struct {
	QueryCount      int
	UniqueUserCount int
	UniqueRoleCount int
	LastAccessedAt  *time.Time
	ResultRows      int64
	PeakHours       []UsagePeakHour
	TopConsumers    []TopConsumer
}

type usageConsumerAccumulator struct {
	kind    ConsumerKind
	name    string
	count   int
	last    *time.Time
	rows    int64
	hasRows bool
}

// AggregateUsageEvents 聚合访问事件：
//   - Count<=0 或没有发生时间的事件不计入（没有发生的事实不能产生访问量）；
//   - 独立用户按 Actor 去重（去空格），独立角色按 ActorRole 去重；
//   - 最近访问时间是全部事件的最大 OccurredAt；
//   - 高峰时段按小时分桶，桶内独立用户同样去重；
//   - TopConsumers 按次数降序、最近访问降序、类型顺序、名称升序排序。
func AggregateUsageEvents(events []UsageEvent, evidence EvidenceMeta) UsageAggregation {
	aggregation := UsageAggregation{
		PeakHours:    make([]UsagePeakHour, 24),
		TopConsumers: []TopConsumer{},
	}
	users := map[string]bool{}
	roles := map[string]bool{}
	hourUsers := [24]map[string]bool{}
	peakCounter := [24]int{}
	for hour := 0; hour < 24; hour++ {
		aggregation.PeakHours[hour] = UsagePeakHour{Hour: hour, Label: usageHourLabel(hour)}
		hourUsers[hour] = map[string]bool{}
	}
	accumulators := map[string]*usageConsumerAccumulator{}
	for _, event := range events {
		if event.Count <= 0 || event.OccurredAt.IsZero() {
			continue
		}
		actor := strings.TrimSpace(event.Actor)
		role := strings.TrimSpace(event.ActorRole)
		if actor != "" {
			users[actor] = true
			hourUsers[event.OccurredAt.UTC().Hour()][actor] = true
		}
		if role != "" {
			roles[role] = true
		}
		occurred := event.OccurredAt.UTC()
		aggregation.QueryCount += event.Count
		peakCounter[occurred.Hour()] += event.Count
		if aggregation.LastAccessedAt == nil || occurred.After(*aggregation.LastAccessedAt) {
			value := occurred
			aggregation.LastAccessedAt = &value
		}
		if event.ResultRows != nil && *event.ResultRows > 0 {
			aggregation.ResultRows += *event.ResultRows
		}
		name := strings.TrimSpace(event.ConsumerName)
		if name == "" || !event.ConsumerKind.Valid() {
			continue
		}
		key := string(event.ConsumerKind) + "\x00" + name
		accumulator, ok := accumulators[key]
		if !ok {
			accumulator = &usageConsumerAccumulator{kind: event.ConsumerKind, name: name}
			accumulators[key] = accumulator
		}
		accumulator.count += event.Count
		if accumulator.last == nil || occurred.After(*accumulator.last) {
			value := occurred
			accumulator.last = &value
		}
		if event.ResultRows != nil && *event.ResultRows >= 0 {
			accumulator.rows += *event.ResultRows
			accumulator.hasRows = true
		}
	}
	aggregation.UniqueUserCount = len(users)
	aggregation.UniqueRoleCount = len(roles)
	for hour := 0; hour < 24; hour++ {
		aggregation.PeakHours[hour].QueryCount = peakCounter[hour]
		aggregation.PeakHours[hour].UniqueUsers = len(hourUsers[hour])
	}
	consumers := make([]TopConsumer, 0, len(accumulators))
	for _, accumulator := range accumulators {
		consumer := TopConsumer{
			Kind:           accumulator.kind,
			Name:           accumulator.name,
			QueryCount:     accumulator.count,
			LastAccessedAt: accumulator.last,
			Evidence:       evidence,
		}
		if accumulator.hasRows {
			rows := accumulator.rows
			consumer.ResultRows = &rows
		}
		if accumulator.last == nil {
			consumer.Note = "最近访问时间未采集"
		}
		consumers = append(consumers, consumer)
	}
	sort.SliceStable(consumers, func(i, j int) bool {
		left, right := consumers[i], consumers[j]
		if left.QueryCount != right.QueryCount {
			return left.QueryCount > right.QueryCount
		}
		if (left.LastAccessedAt == nil) != (right.LastAccessedAt == nil) {
			return left.LastAccessedAt != nil
		}
		if left.LastAccessedAt != nil && !left.LastAccessedAt.Equal(*right.LastAccessedAt) {
			return left.LastAccessedAt.After(*right.LastAccessedAt)
		}
		if leftKind, rightKind := consumerKindOrder(left.Kind), consumerKindOrder(right.Kind); leftKind != rightKind {
			return leftKind < rightKind
		}
		return left.Name < right.Name
	})
	aggregation.TopConsumers = consumers
	return aggregation
}

func usageHourLabel(hour int) string {
	return fmt.Sprintf("%02d:00–%02d:00", hour, (hour+1)%24)
}

// BuildUsageTrend 由窗口点构造趋势：复制点、计算点数、查询总数与覆盖窗口。
// 没有可用窗口时 pointCount=0、window 为空，调用方必须按未采集展示，不能当作 0 次查询。
func BuildUsageTrend(points []UsageTrendPoint, samplingInterval, coverage string, evidence EvidenceMeta) UsageTrend {
	trend := UsageTrend{
		Points:           make([]UsageTrendPoint, len(points)),
		SamplingInterval: strings.TrimSpace(samplingInterval),
		Coverage:         strings.TrimSpace(coverage),
		Note:             "趋势窗口只覆盖列出的采样点；更早的窗口未采集，不回填不存在的样本。",
		Evidence:         evidence,
	}
	copy(trend.Points, points)
	trend.PointCount = len(trend.Points)
	if trend.PointCount == 0 {
		return trend
	}
	for _, point := range trend.Points {
		trend.TotalQueryCount += point.QueryCount
	}
	trend.Window = fmt.Sprintf("%s → %s", formatUsageTime(trend.Points[0].StartAt), formatUsageTime(trend.Points[trend.PointCount-1].EndAt))
	return trend
}

func formatUsageTime(value time.Time) string {
	if value.IsZero() {
		return "未采集"
	}
	return value.UTC().Format("2006-01-02 15:04")
}

// ---------------------------------------------------------------------------
// 风险和弃用规则（纯函数）
// ---------------------------------------------------------------------------

// RiskEvaluationInput 是风险资产判定输入。全部字段都来自已采集的演示数据，
// 未采集的最近读取时间不能推导为 long-unused。
type RiskEvaluationInput struct {
	AssetID                  string
	AssetName                string
	Namespace                string
	Owner                    string
	OwnerSource              string
	OwnerNote                string
	QualityRuleCount         int
	EnabledQualityRuleCount  int
	LastReadAt               *time.Time
	SharingObjectCount       int
	ActiveSubscriberCount    int
	ConsumerCount            int
	UnconfirmedConsumerCount int
	DownstreamConsumerCount  int
	Deprecated               bool
	Now                      time.Time
	ThresholdDays            int
	Evidence                 EvidenceMeta
}

// EvaluateRiskAsset 按固定规则判定风险类型与等级。
// 阈值边界：最近读取时间严格早于阈值才判定 long-unused；恰好等于阈值不算。
func EvaluateRiskAsset(input RiskEvaluationInput) RiskAsset {
	evaluated := RiskAsset{
		AssetID:                  strings.TrimSpace(input.AssetID),
		AssetName:                strings.TrimSpace(input.AssetName),
		Namespace:                strings.TrimSpace(input.Namespace),
		Owner:                    strings.TrimSpace(input.Owner),
		OwnerSource:              strings.TrimSpace(input.OwnerSource),
		OwnerMissing:             strings.TrimSpace(input.Owner) == "",
		OwnerNote:                strings.TrimSpace(input.OwnerNote),
		QualityRuleCount:         input.QualityRuleCount,
		EnabledQualityRuleCount:  input.EnabledQualityRuleCount,
		HasQualityRules:          input.QualityRuleCount > 0,
		LastReadAt:               cloneUsageTime(input.LastReadAt),
		UnusedThresholdDays:      input.ThresholdDays,
		SharingObjectCount:       input.SharingObjectCount,
		ActiveSubscriberCount:    input.ActiveSubscriberCount,
		Deprecated:               input.Deprecated,
		UnconfirmedConsumerCount: input.UnconfirmedConsumerCount,
		Risks:                    []RiskType{},
		Evidence:                 input.Evidence,
	}
	evaluated.ThresholdNote = fmt.Sprintf(
		"长期无读取阈值 %d 天（unusedDays 可在 %d–%d 天之间调整）；最近读取时间严格早于阈值才判定 long-unused，未采集最近读取时间时不判定。",
		input.ThresholdDays, MinUsageRiskThresholdDays, MaxUsageRiskThresholdDays,
	)
	if input.LastReadAt != nil && !input.Now.IsZero() {
		idle := input.Now.Sub(input.LastReadAt.UTC())
		if idle < 0 {
			idle = 0
		}
		evaluated.IdleDays = int(idle / (24 * time.Hour))
		if idle > time.Duration(input.ThresholdDays)*24*time.Hour {
			evaluated.LongUnused = true
		}
	}
	if evaluated.LongUnused {
		evaluated.Risks = append(evaluated.Risks, RiskTypeLongUnused)
	}
	if evaluated.OwnerMissing {
		evaluated.Risks = append(evaluated.Risks, RiskTypeNoOwner)
	}
	if !evaluated.HasQualityRules {
		evaluated.Risks = append(evaluated.Risks, RiskTypeNoQualityRules)
	}
	deprecatedWithConsumers := input.Deprecated && (input.UnconfirmedConsumerCount > 0 || input.ConsumerCount > 0 || input.DownstreamConsumerCount > 0)
	if deprecatedWithConsumers {
		evaluated.Risks = append(evaluated.Risks, RiskTypeDeprecatedWithConsumers)
	}
	sort.SliceStable(evaluated.Risks, func(i, j int) bool {
		return riskTypeOrder(evaluated.Risks[i]) < riskTypeOrder(evaluated.Risks[j])
	})
	score := 0
	if evaluated.LongUnused {
		score += 2
		if evaluated.ActiveSubscriberCount > 0 {
			score++
		}
	}
	if evaluated.OwnerMissing {
		score += 2
	}
	if !evaluated.HasQualityRules {
		score += 2
	}
	if deprecatedWithConsumers {
		score += 4
		if input.UnconfirmedConsumerCount > 0 {
			score++
		}
	}
	if len(evaluated.Risks) >= 2 {
		score++
	}
	evaluated.Severity = usageRiskLevel(score)
	evaluated.Note = fmt.Sprintf(
		"风险分 %d：%s 风险资产按使用与共享演示数据判定，未采集的共享订阅者与权限结果不计入。%s",
		score, UsageRiskScoringNote, usageOwnerDisclosure(evaluated),
	)
	if len(evaluated.Risks) == 0 {
		evaluated.Note = "当前规则未命中任何风险类型；这不等于资产安全，质量事故、权限与共享刷新失败仍需分别检查。"
	}
	return evaluated
}

func usageOwnerDisclosure(risk RiskAsset) string {
	if !risk.OwnerMissing {
		if source := strings.TrimSpace(risk.OwnerSource); source != "" {
			return "Owner 来源：" + source + "。"
		}
		return ""
	}
	if note := strings.TrimSpace(risk.OwnerNote); note != "" {
		return "Owner 缺失说明：" + note
	}
	return "Owner 缺失：使用与共享登记没有可问责责任人，不能当作已确认无风险。"
}

func usageRiskLevel(score int) RiskLevel {
	switch {
	case score >= 5:
		return RiskLevelHigh
	case score >= 3:
		return RiskLevelMedium
	case score >= 1:
		return RiskLevelLow
	default:
		return RiskLevelLow
	}
}

// DeprecationStatusFrom 是弃用状态机的唯一入口：
//   - 没有通知也没有确认 → active；
//   - 已通知但还没有任何确认 → notice-sent；
//   - 有确认但仍有未确认消费者 → awaiting-confirmation；
//   - 全部确认但弃用日期未到 → confirmed；
//   - 全部确认且弃用日期已到 → deprecated。
func DeprecationStatusFrom(noticeSentAt *time.Time, confirmedCount, unconfirmedCount int, deprecatedAt *time.Time, now time.Time) DeprecationStatus {
	switch {
	case noticeSentAt == nil && confirmedCount == 0:
		return DeprecationActive
	case confirmedCount > 0 && unconfirmedCount == 0:
		if deprecatedAt != nil && !now.Before(deprecatedAt.UTC()) {
			return DeprecationDeprecated
		}
		return DeprecationConfirmed
	case confirmedCount > 0:
		return DeprecationAwaitingConfirmation
	default:
		return DeprecationNoticeSent
	}
}

// DeprecationNextAction 返回下一步动作建议；全部为建议，未执行。
func DeprecationNextAction(status DeprecationStatus) string {
	switch status {
	case DeprecationNoticeSent:
		return "建议：等待消费者回复迁移计划；未收到确认前不得停止写入、回收权限或下线。"
	case DeprecationAwaitingConfirmation:
		return "建议：催促未确认消费者完成迁移并登记确认；未确认前不得下线，也不得默认消费者已迁移。"
	case DeprecationConfirmed:
		return "建议：确认弃用日期、替代资产与保留 / 清理策略后再提交下线审批；本页不执行任何动作。"
	case DeprecationDeprecated:
		return "建议：进入保留期与权限收缩复核；数据清理需要独立审批与独立执行证据。"
	default:
		return "建议：资产未登记弃用；如需弃用，请先登记弃用申请（仅登记，未执行）。"
	}
}

// ---------------------------------------------------------------------------
// 校验与解析
// ---------------------------------------------------------------------------

var (
	// ErrUsageAssetUnknown 表示当前目录中不存在该资产（handler 映射为 404）。
	ErrUsageAssetUnknown = errors.New("使用与共享资产不存在")
	// ErrUsageQueryInvalid 表示 unusedDays 等查询参数非法（handler 映射为 400）。
	ErrUsageQueryInvalid = errors.New("使用热度查询参数无效")
	// ErrUsageRequestInvalid 表示弃用申请参数非法（handler 映射为 400）。
	ErrUsageRequestInvalid = errors.New("弃用申请参数无效")
)

// ParseUsageRiskThreshold 解析 unusedDays；空值使用默认 30 天。
func ParseUsageRiskThreshold(raw string) (int, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return DefaultUsageRiskThresholdDays, nil
	}
	days, err := strconv.Atoi(value)
	if err != nil || days < MinUsageRiskThresholdDays || days > MaxUsageRiskThresholdDays {
		return 0, fmt.Errorf("unusedDays 必须是 %d 到 %d 之间的整数，收到 %q：%w",
			MinUsageRiskThresholdDays, MaxUsageRiskThresholdDays, raw, ErrUsageQueryInvalid)
	}
	return days, nil
}

// ValidateUsageRiskThreshold 校验内部调用传入的阈值。
func ValidateUsageRiskThreshold(days int) error {
	if days < MinUsageRiskThresholdDays || days > MaxUsageRiskThresholdDays {
		return fmt.Errorf("unusedDays 必须是 %d 到 %d 之间的整数，收到 %d：%w",
			MinUsageRiskThresholdDays, MaxUsageRiskThresholdDays, days, ErrUsageQueryInvalid)
	}
	return nil
}

// ValidateDeprecationRequest 校验申请动作与原因长度。
func ValidateDeprecationRequest(input DeprecationRequestInput) error {
	action := DeprecationRequestAction(strings.TrimSpace(string(input.Action)))
	if !action.Valid() {
		return fmt.Errorf("action 必须是 %s 之一，收到 %q：%w",
			usageJoinActions(), input.Action, ErrUsageRequestInvalid)
	}
	reason := strings.TrimSpace(input.Reason)
	if len([]rune(reason)) > UsageMaxReasonRunes {
		return fmt.Errorf("reason 不能超过 %d 个字符（收到 %d 个）：%w",
			UsageMaxReasonRunes, len([]rune(reason)), ErrUsageRequestInvalid)
	}
	return nil
}

func usageJoinActions() string {
	actions := DeprecationRequestActions()
	values := make([]string, len(actions))
	for index, action := range actions {
		values[index] = string(action)
	}
	return strings.Join(values, " / ")
}

// ---------------------------------------------------------------------------
// 演示域
// ---------------------------------------------------------------------------

type usageDomain struct {
	now        time.Time
	usage      map[string]AssetUsage
	sharing    map[string][]SharingObject
	riskInputs map[string]RiskEvaluationInput
	assetOrder []string
	requests   []DeprecationRequest
	requestSeq int
}

type demoDeprecationSpec struct {
	deprecatedAt *time.Time
	noticeSentAt *time.Time
	replacement  string
	consumers    []DeprecationConsumer
	note         string
}

type demoUsageSpec struct {
	owner        string
	ownerSource  string
	ownerNote    string
	queryCount   int
	uniqueUsers  int
	lastRead     time.Duration
	readBytes    int64
	writtenBytes int64
	readRows     int64
	trendCounts  []int
	peakCounts   [24]int
	peakUsers    [24]int
	events       []UsageEvent
	sharing      []SharingObject
	deprecation  demoDeprecationSpec
}

func demoUsageEvidence(window string) EvidenceMeta {
	return DemoEvidence(
		UsageDemoSource,
		window,
		WithRetention("仅在演示环境有效 · 使用热度数据不代表真实查询审计"),
	)
}

// demoUsage 构造内置使用热度演示域：5 张资产形态互不相同，
// 上下游依赖直接由血缘索引派生，质量规则数直接取质量域。
func demoUsage(assets []Asset, profiles map[string]AssetProfile, quality map[string]AssetQuality, lineage *lineageIndex, now time.Time) *usageDomain {
	domain := &usageDomain{
		now:        now.UTC(),
		usage:      map[string]AssetUsage{},
		sharing:    map[string][]SharingObject{},
		riskInputs: map[string]RiskEvaluationInput{},
		assetOrder: make([]string, 0, len(assets)),
	}
	specs := demoUsageSpecs(now)
	for _, asset := range assets {
		spec, ok := specs[asset.ID]
		if !ok {
			continue
		}
		profile := profiles[asset.ID]
		usageQuality := quality[asset.ID]
		summary := buildDemoUsageSummary(spec, now)
		aggregation := AggregateUsageEvents(spec.events, demoUsageEvidence("高频消费者 · 按次数聚合的演示访问事件"))
		// 最近访问时间必须不早于任一 Top 消费者的最近访问：摘要与明细由同一次演示编排产生，
		// 不能出现「摘要说 20 小时前、明细说 30 分钟前」的矛盾。
		if aggregation.LastAccessedAt != nil && (summary.LastAccessedAt == nil || aggregation.LastAccessedAt.After(*summary.LastAccessedAt)) {
			latest := aggregation.LastAccessedAt.UTC()
			summary.LastAccessedAt = &latest
		}
		upstream := buildUsageUpstream(lineage, asset.ID, asset.Name)
		downstream := buildUsageDownstream(lineage, asset.ID, asset.Name)
		deprecation := buildDemoDeprecation(spec.deprecation, profile.Deprecation.DeprecatedAt != nil, now)
		usage := AssetUsage{
			AssetID:      asset.ID,
			AssetName:    asset.Name,
			Namespace:    asset.Namespace,
			Summary:      summary,
			TopConsumers: aggregation.TopConsumers,
			Upstream:     upstream,
			Downstream:   downstream,
			Deprecation:  deprecation,
			Note:         "全部为内置演示数据：查询次数、读写量与趋势为演示编排；Top 消费者只列前 N 名，计数之和不等于查询总数；上下游依赖由演示血缘图派生。",
			Evidence:     demoUsageEvidence("资产使用与共享 · " + asset.Name + " · 使用热度演示编排"),
		}
		sharing := normalizeSharingObjects(spec.sharing)
		domain.usage[asset.ID] = usage
		domain.sharing[asset.ID] = sharing
		domain.assetOrder = append(domain.assetOrder, asset.ID)
		domain.riskInputs[asset.ID] = RiskEvaluationInput{
			AssetID:                  asset.ID,
			AssetName:                asset.Name,
			Namespace:                asset.Namespace,
			Owner:                    spec.owner,
			OwnerSource:              spec.ownerSource,
			OwnerNote:                spec.ownerNote,
			QualityRuleCount:         len(usageQuality.Rules),
			EnabledQualityRuleCount:  countEnabledQualityRules(usageQuality.Rules),
			LastReadAt:               summary.LastAccessedAt,
			SharingObjectCount:       len(sharing),
			ActiveSubscriberCount:    totalActiveSubscribers(sharing),
			ConsumerCount:            len(deprecation.Consumers),
			UnconfirmedConsumerCount: deprecation.UnconfirmedCount,
			DownstreamConsumerCount:  downstream.TotalAssetCount,
			Deprecated:               profile.Deprecation.DeprecatedAt != nil,
			Now:                      domain.now,
			ThresholdDays:            DefaultUsageRiskThresholdDays,
			Evidence:                 demoUsageEvidence("风险资产 · " + asset.Name + " · 阈值 " + fmt.Sprintf("%d", DefaultUsageRiskThresholdDays) + " 天"),
		}
	}
	return domain
}

func countEnabledQualityRules(rules []QualityRule) int {
	enabled := 0
	for _, rule := range rules {
		if rule.Enabled {
			enabled++
		}
	}
	return enabled
}

func totalActiveSubscribers(objects []SharingObject) int {
	total := 0
	for _, object := range objects {
		total += object.ActiveSubscriberCount
	}
	return total
}

func normalizeSharingObjects(objects []SharingObject) []SharingObject {
	out := make([]SharingObject, len(objects))
	for index, object := range objects {
		out[index] = cloneSharingObject(object)
		out[index].Subscribers = append([]SharingSubscriber{}, object.Subscribers...)
		out[index].SubscriberCount = len(object.Subscribers)
		out[index].ActiveSubscriberCount = 0
		for _, subscriber := range object.Subscribers {
			if subscriber.Status == SharingSubscriberActive {
				out[index].ActiveSubscriberCount++
			}
		}
	}
	return out
}

func buildDemoUsageSummary(spec demoUsageSpec, now time.Time) UsageSummary {
	points := make([]UsageTrendPoint, len(spec.trendCounts))
	for index, count := range spec.trendCounts {
		start := now.Add(-time.Duration(len(spec.trendCounts)-index) * 24 * time.Hour).UTC().Truncate(time.Minute)
		unique := 0
		if count > 0 {
			unique = count/60 + 1
		}
		points[index] = UsageTrendPoint{
			Label:       start.Format("01-02"),
			StartAt:     start,
			EndAt:       start.Add(24 * time.Hour),
			QueryCount:  count,
			UniqueUsers: unique,
			ReadBytes:   int64(count) * 1_200_000,
		}
	}
	hours := make([]UsagePeakHour, 24)
	peakHour := -1
	peakCount := 0
	for hour := 0; hour < 24; hour++ {
		hours[hour] = UsagePeakHour{
			Hour:        hour,
			Label:       usageHourLabel(hour),
			QueryCount:  spec.peakCounts[hour],
			UniqueUsers: spec.peakUsers[hour],
		}
		if spec.peakCounts[hour] > peakCount {
			peakCount = spec.peakCounts[hour]
			peakHour = hour
		}
	}
	peak := UsagePeak{
		Window:   "最近 30 天 · 按小时聚合（演示）",
		Hours:    hours,
		Note:     "高峰时段只说明演示访问量的小时分布；没有访问量时 peakHour 为空，不当作 0 点。",
		Evidence: demoUsageEvidence("高峰时段 · 按小时聚合的演示访问量"),
	}
	if peakHour >= 0 {
		hour := peakHour
		peak.PeakHour = &hour
		peak.PeakQueryCount = peakCount
	}
	lastAccessed := now.Add(spec.lastRead).UTC()
	trend := BuildUsageTrend(points, "24h", "最近 "+strconv.Itoa(len(points))+" 天 · 每日一个窗口", demoUsageEvidence("查询趋势 · 每日窗口的演示查询次数"))
	return UsageSummary{
		QueryCount:      spec.queryCount,
		UniqueUserCount: spec.uniqueUsers,
		LastAccessedAt:  &lastAccessed,
		ReadBytes:       spec.readBytes,
		WrittenBytes:    spec.writtenBytes,
		ReadRows:        spec.readRows,
		Peak:            peak,
		Trend:           trend,
		Note:            "查询次数与独立用户数来自内置使用热度演示数据的全量聚合；Top 消费者只列前 N 名，因此其计数之和不等于查询总数。",
		Evidence:        demoUsageEvidence("使用热度摘要 · 查询次数 / 独立用户 / 最近访问 / 读写量"),
	}
}

func buildDemoDeprecation(spec demoDeprecationSpec, catalogDeprecated bool, now time.Time) DeprecationState {
	state := DeprecationState{
		CatalogDeprecated:  catalogDeprecated,
		DeprecatedAt:       cloneUsageTime(spec.deprecatedAt),
		NoticeSentAt:       cloneUsageTime(spec.noticeSentAt),
		ReplacementAssetID: strings.TrimSpace(spec.replacement),
		Consumers:          make([]DeprecationConsumer, len(spec.consumers)),
		NextActionExecuted: false,
		Evidence:           demoUsageEvidence("弃用流程 · 消费者通知与确认状态"),
	}
	for index, consumer := range spec.consumers {
		state.Consumers[index] = consumer
		state.Consumers[index].NotifiedAt = cloneUsageTime(consumer.NotifiedAt)
		state.Consumers[index].ConfirmedAt = cloneUsageTime(consumer.ConfirmedAt)
	}
	for _, consumer := range state.Consumers {
		if consumer.Confirmed {
			state.ConfirmedCount++
		}
	}
	state.UnconfirmedCount = len(state.Consumers) - state.ConfirmedCount
	state.Status = DeprecationStatusFrom(state.NoticeSentAt, state.ConfirmedCount, state.UnconfirmedCount, state.DeprecatedAt, now)
	state.NextAction = DeprecationNextAction(state.Status)
	state.Note = strings.TrimSpace(spec.note)
	if state.Note == "" {
		state.Note = "弃用状态由通知时间、消费者确认数与弃用日期按固定状态机推导；本页只给建议，不发送通知也不改变状态。"
	}
	return state
}

// producerDisplayNames 为演示血缘图里的执行者提供可读名称；未知 producer 回落为 ID。
var producerDisplayNames = map[string]string{
	"pl-orders":                   "交易订单实时入湖",
	"pl-events":                   "用户行为流式同步",
	"pl-inventory":                "库存变更镜像",
	"q-payment-materialize":       "支付宽表物化任务",
	"proc-customer-360-refresh":   "客户 360 日快照存储过程",
	"sql-v-order-payment":         "v_order_payment_daily 视图定义",
	"q-orders-daily":              "经营分析订单查询",
	"q-orders-region-tableau":     "订单区域收入查询",
	"q-growth-funnel":             "增长漏斗聚合查询",
	"q-inventory-availability":    "库存可用量查询",
	"q-finance-settlement-report": "财务清结算报表查询",
	"q-customer-360-lookback":     "客户 360 回看查询",
	"q-restricted-7f3a":           "权限受限查询",
	"pl-payment":                  "支付清结算宽表同步",
	"pg-query-demo":               "联邦 PostgreSQL 查询",
	"q-growth-funnel-dashboard":   "增长看板刷新查询",
	"q-churn-training":            "流失模型训练查询",
	"q-utm-feature":               "UTM 特征计算查询",
	"q-growth-agent-tool":         "增长 Agent 工具查询",
}

func producerDisplayName(producerID string) string {
	if name, ok := producerDisplayNames[producerID]; ok {
		return name
	}
	return producerID
}

// buildUsageUpstream 从血缘索引的直接入边派生写入方与外部来源。
// 没有入边时返回 not-collected，而不是声称「没有写入方」。
func buildUsageUpstream(index *lineageIndex, assetID, assetName string) UpstreamDependencies {
	evidence := demoUsageEvidence("上游依赖 · 由演示血缘图直接入边派生")
	dependencies := UpstreamDependencies{
		Items:    []UpstreamDependency{},
		State:    DataStateCollected,
		Note:     "只统计血缘图中指向该资产的直接入边；写入方类型与 ID 与血缘页签同源。",
		Evidence: evidence,
	}
	if index == nil {
		dependencies.State = DataStateNotConnected
		dependencies.Reason = "血缘索引未初始化：无法派生上游依赖方"
		return dependencies
	}
	seen := map[string]bool{}
	for _, position := range index.tableIn[assetID] {
		edge := index.tableEdges[position]
		node, ok := index.nodes[edge.FromNodeID]
		if !ok {
			continue
		}
		writerKey := "writer\x00" + string(edge.ProducedBy) + "\x00" + edge.ProducerID
		if edge.ProducerID != "" && !seen[writerKey] {
			seen[writerKey] = true
			dependencies.Items = append(dependencies.Items, UpstreamDependency{
				Kind:       string(edge.ProducedBy),
				ID:         edge.ProducerID,
				Name:       producerDisplayName(edge.ProducerID),
				NodeID:     node.ID,
				NodeName:   node.Name,
				Role:       "writer",
				LastSeenAt: cloneUsageTime(edge.LastSeenAt),
				Note:       fmt.Sprintf("写入 %s；血缘边执行证据来自 %s。", assetName, edge.ProducerID),
				Evidence:   demoUsageEvidence("上游写入方 · " + edge.ProducerID),
			})
		}
		if node.External {
			sourceKey := "source\x00" + node.ID
			if !seen[sourceKey] {
				seen[sourceKey] = true
				dependencies.Items = append(dependencies.Items, UpstreamDependency{
					Kind:       "external-source",
					ID:         node.ID,
					Name:       node.Name,
					NodeID:     node.ID,
					NodeName:   node.Name,
					Role:       "source",
					LastSeenAt: cloneUsageTime(node.LastActivityAt),
					Note:       strings.TrimSpace(node.Namespace) + " · 外部来源，未接入真实采集",
					Evidence:   demoUsageEvidence("上游来源 · " + node.Name),
				})
			}
		}
	}
	sort.SliceStable(dependencies.Items, func(i, j int) bool {
		left, right := dependencies.Items[i], dependencies.Items[j]
		leftRole, rightRole := usageRoleOrder(left.Role), usageRoleOrder(right.Role)
		if leftRole != rightRole {
			return leftRole < rightRole
		}
		if left.Kind != right.Kind {
			return left.Kind < right.Kind
		}
		return left.Name < right.Name
	})
	if len(dependencies.Items) == 0 {
		dependencies.State = DataStateNotCollected
		dependencies.Reason = "内置演示血缘图没有登记该资产的写入边：无法确认写入方，不能当作没有上游依赖"
	}
	return dependencies
}

func usageRoleOrder(role string) int {
	switch role {
	case "writer":
		return 0
	case "source":
		return 1
	default:
		return 2
	}
}

// buildUsageDownstream 从血缘索引的直接出边派生下游消费团队（1 跳）。
// 团队按节点 Owner 归并；被遮罩节点只计数，不猜测团队名。
func buildUsageDownstream(index *lineageIndex, assetID, assetName string) DownstreamConsumers {
	evidence := demoUsageEvidence("下游消费团队 · 由演示血缘图直接出边派生")
	downstream := DownstreamConsumers{
		Teams:    []DownstreamTeam{},
		State:    DataStateCollected,
		Note:     "只统计直达下游（1 跳）；多跳影响请查看血缘与影响分析页签。团队按血缘节点的 Owner 归并。",
		Evidence: evidence,
	}
	if index == nil {
		downstream.State = DataStateNotConnected
		downstream.Reason = "血缘索引未初始化：无法派生下游消费团队"
		return downstream
	}
	type teamAccumulator struct {
		team      string
		consumers []string
		seen      map[string]bool
	}
	teams := map[string]*teamAccumulator{}
	seenNodes := map[string]bool{}
	for _, position := range index.tableOut[assetID] {
		edge := index.tableEdges[position]
		if seenNodes[edge.ToNodeID] {
			continue
		}
		seenNodes[edge.ToNodeID] = true
		node, ok := index.nodes[edge.ToNodeID]
		if !ok {
			continue
		}
		downstream.TotalAssetCount++
		if node.Visibility == LineageVisibilityMasked {
			downstream.MaskedCount++
			continue
		}
		team := strings.TrimSpace(node.Owner)
		if team == "" {
			team = "Owner 未登记"
		}
		accumulator, ok := teams[team]
		if !ok {
			accumulator = &teamAccumulator{team: team, consumers: []string{}, seen: map[string]bool{}}
			teams[team] = accumulator
		}
		if !accumulator.seen[node.Name] {
			accumulator.seen[node.Name] = true
			accumulator.consumers = append(accumulator.consumers, node.Name)
		}
	}
	for _, accumulator := range teams {
		sort.Strings(accumulator.consumers)
		downstream.Teams = append(downstream.Teams, DownstreamTeam{
			Team:       accumulator.team,
			AssetCount: len(accumulator.consumers),
			Consumers:  accumulator.consumers,
			Evidence:   demoUsageEvidence("下游消费团队 · " + accumulator.team),
		})
	}
	sort.SliceStable(downstream.Teams, func(i, j int) bool {
		if downstream.Teams[i].AssetCount != downstream.Teams[j].AssetCount {
			return downstream.Teams[i].AssetCount > downstream.Teams[j].AssetCount
		}
		return downstream.Teams[i].Team < downstream.Teams[j].Team
	})
	if downstream.TotalAssetCount == 0 {
		downstream.State = DataStateEmpty
		downstream.Note = "已采集：演示血缘图没有该资产的直接下游；多跳与外部报表请以血缘页签为准。"
	}
	return downstream
}

// ---------------------------------------------------------------------------
// 演示数据
// ---------------------------------------------------------------------------

func demoUsageSpecs(now time.Time) map[string]demoUsageSpec {
	ordersLastRead := -4 * time.Minute
	eventsLastRead := -2 * time.Minute
	inventoryLastRead := -61 * 24 * time.Hour
	paymentLastRead := -7 * time.Minute
	customerLastRead := -20 * time.Hour
	customerDeprecatedAt := demoTime(now, -30*24*time.Hour)
	customerNoticeAt := demoTime(now, -37*24*time.Hour)
	pendingNotice := customerNoticeAt
	return map[string]demoUsageSpec{
		"orders": {
			owner:        "李明（交易数据域负责人）",
			ownerSource:  "数据产品目录 · Owner",
			queryCount:   128460,
			uniqueUsers:  342,
			lastRead:     ordersLastRead,
			readBytes:    96_420_000_000_000,
			writtenBytes: 42_860_000_000_000,
			readRows:     1_842_000_000,
			trendCounts:  []int{7260, 8120, 7940, 9010, 10480, 11240, 9860, 8120, 9040, 10720, 11860, 12420, 10980, 9760},
			peakCounts: [24]int{
				1820, 1210, 860, 640, 720, 1480, 3620, 6840, 9420, 11860, 12480, 10940,
				9860, 11240, 10860, 9720, 8640, 7420, 5980, 4860, 3720, 2840, 2180, 1640,
			},
			peakUsers: [24]int{
				62, 41, 28, 21, 24, 48, 96, 142, 188, 216, 231, 208,
				196, 224, 212, 190, 172, 148, 124, 108, 92, 76, 62, 52,
			},
			events: []UsageEvent{
				{ConsumerKind: ConsumerKindUser, ConsumerName: "li.ming（交易域负责人）", Actor: "li.ming", ActorRole: "trade-steward", SourceApp: "Ad-hoc SQL", OccurredAt: now.Add(-35 * time.Minute), Count: 12840, ResultRows: usageInt64(842000)},
				{ConsumerKind: ConsumerKindRole, ConsumerName: "finance-analyst", Actor: "finance.ops", ActorRole: "finance-analyst", SourceApp: "财务对账作业", OccurredAt: now.Add(-5 * time.Minute), Count: 9860, ResultRows: usageInt64(2140000)},
				{ConsumerKind: ConsumerKindUser, ConsumerName: "gu.yan（客户域数据管家）", Actor: "gu.yan", ActorRole: "crm-steward", SourceApp: "CRM 客户视图", OccurredAt: now.Add(-2 * time.Hour), Count: 6420, ResultRows: usageInt64(128000)},
				{ConsumerKind: ConsumerKindQuery, ConsumerName: "q-orders-daily", Actor: "bi.scheduler", ActorRole: "bi-service", SourceApp: "经营分析 BI 工作区", OccurredAt: now.Add(-3 * time.Minute), Count: 2160, ResultRows: usageInt64(42000)},
				{ConsumerKind: ConsumerKindDashboard, ConsumerName: "orders_daily 经营分析看板", Actor: "bi.scheduler", ActorRole: "bi-service", SourceApp: "经营分析 BI 工作区", OccurredAt: now.Add(-3 * time.Minute), Count: 1440, ResultRows: usageInt64(860000)},
				{ConsumerKind: ConsumerKindApplication, ConsumerName: "经营分析 BI 工作区", Actor: "bi.scheduler", ActorRole: "bi-service", SourceApp: "经营分析 BI 工作区", OccurredAt: now.Add(-18 * time.Minute), Count: 760, ResultRows: usageInt64(540000)},
				{ConsumerKind: ConsumerKindQuery, ConsumerName: "q-orders-region-tableau", Actor: "tableau.extract", ActorRole: "bi-extract", SourceApp: "Tableau · 交易分析", OccurredAt: now.Add(-90 * time.Minute), Count: 480, ResultRows: usageInt64(126000)},
				{ConsumerKind: ConsumerKindApplication, ConsumerName: "Tableau · 交易分析", Actor: "tableau.extract", ActorRole: "bi-extract", SourceApp: "Tableau · 交易分析", OccurredAt: now.Add(-95 * time.Minute), Count: 320, ResultRows: nil},
			},
			sharing: []SharingObject{
				{
					ID:           "share-orders-internal",
					Name:         "交易订单核心数据产品清单",
					Kind:         SharingKindInternalListing,
					Scope:        SharingScopeOrganization,
					Intent:       SharingIntentReadOnly,
					RefreshState: SharingRefreshSynced,
					LastSyncedAt: demoTime(now, -12*time.Minute),
					Subscribers: []SharingSubscriber{
						{ID: "sub-orders-01", AccountID: "acct-trade-analytics", DisplayName: "交易分析组", Status: SharingSubscriberActive, SubscribedAt: demoTime(now, -180*24*time.Hour), Note: "只读订阅，用于经营分析看板"},
						{ID: "sub-orders-02", AccountID: "acct-finance-ops", DisplayName: "财务数据平台", Status: SharingSubscriberActive, SubscribedAt: demoTime(now, -150*24*time.Hour), Note: "只读订阅，用于清结算物化"},
						{ID: "sub-orders-03", AccountID: "acct-risk-models", DisplayName: "风控特征组", Status: SharingSubscriberActive, SubscribedAt: demoTime(now, -90*24*time.Hour), Note: "只读订阅，用于实时风控特征"},
						{ID: "sub-orders-04", AccountID: "acct-dq-review", DisplayName: "数据质量复核组", Status: SharingSubscriberPending, SubscribedAt: demoTime(now, -2*24*time.Hour), Note: "订阅申请待审批"},
					},
					Note:     "内部清单只给组织内消费者；只读意图不等于远端已强制只读，实际权限以权限与访问页签为准。",
					Evidence: demoUsageEvidence("共享清单 · 交易订单内部数据产品清单"),
				},
				{
					ID:           "share-orders-marketplace",
					Name:         "LakeView Marketplace · 交易订单数据集",
					Kind:         SharingKindMarketplace,
					Scope:        SharingScopeCrossOrganization,
					Intent:       SharingIntentReadOnly,
					RefreshState: SharingRefreshSynced,
					LastSyncedAt: demoTime(now, -26*time.Minute),
					Subscribers: []SharingSubscriber{
						{ID: "sub-orders-mp-01", AccountID: "org-retail-partner-88", DisplayName: "零售合作方（外部组织）", Status: SharingSubscriberActive, SubscribedAt: demoTime(now, -60*24*time.Hour), Note: "Marketplace 只读订阅，按数据集版本同步"},
						{ID: "sub-orders-mp-02", AccountID: "org-analytics-lab-12", DisplayName: "外部分析实验室", Status: SharingSubscriberPending, SubscribedAt: demoTime(now, -3*24*time.Hour), Note: "订阅审核中"},
					},
					Note:     "Marketplace Listing 与内部清单分离：列表同步成功不代表订阅者已拉取最新版本；只读意图不等于远端已强制只读。",
					Evidence: demoUsageEvidence("共享清单 · 交易订单 Marketplace Listing"),
				},
			},
			deprecation: demoDeprecationSpec{note: "未登记弃用：本资产没有弃用日期与替代资产。"},
		},
		"events": {
			owner:        "",
			ownerSource:  "使用与共享登记 · 责任人未登记",
			ownerNote:    "演示数据刻意构造 Owner 缺口：使用与共享登记没有回填责任人；资产目录中的业务负责人「陈然（用户增长域负责人）」保留为业务联系人，不代表使用治理责任人已补齐。",
			queryCount:   86420,
			uniqueUsers:  186,
			lastRead:     eventsLastRead,
			readBytes:    812_600_000_000_000,
			writtenBytes: 816_200_000_000_000,
			readRows:     9_618_000_000,
			trendCounts:  []int{4120, 4860, 5240, 6180, 7420, 8640, 7920, 6840, 7240, 8120, 9080, 9640, 8420, 7860},
			peakCounts: [24]int{
				2860, 1980, 1420, 980, 1240, 2620, 5840, 8860, 11420, 9820, 7640, 6820,
				7240, 7860, 8240, 9420, 9860, 8640, 7240, 6120, 4860, 3940, 3240, 2680,
			},
			peakUsers: [24]int{
				48, 36, 24, 18, 21, 42, 78, 112, 148, 132, 108, 96,
				104, 116, 122, 138, 146, 128, 108, 92, 76, 62, 54, 44,
			},
			events: []UsageEvent{
				{ConsumerKind: ConsumerKindRole, ConsumerName: "growth-analyst", Actor: "growth.analyst", ActorRole: "growth-analyst", SourceApp: "增长漏斗看板 funnel_daily", OccurredAt: now.Add(-2 * time.Minute), Count: 9860, ResultRows: usageInt64(1820000)},
				{ConsumerKind: ConsumerKindQuery, ConsumerName: "q-growth-funnel", Actor: "flink.job", ActorRole: "streaming-job", SourceApp: "dt_growth_funnel_1h", OccurredAt: now.Add(-90 * time.Second), Count: 7200, ResultRows: usageInt64(2400000)},
				{ConsumerKind: ConsumerKindApplication, ConsumerName: "推荐特征回填", Actor: "rec.feature.bot", ActorRole: "feature-pipeline", SourceApp: "推荐特征回填 rec_backfill", OccurredAt: now.Add(-20 * time.Minute), Count: 4120, ResultRows: usageInt64(960000)},
				{ConsumerKind: ConsumerKindUser, ConsumerName: "chen.ran（增长域负责人）", Actor: "chen.ran", ActorRole: "growth-owner", SourceApp: "Ad-hoc SQL", OccurredAt: now.Add(-3 * time.Hour), Count: 2860, ResultRows: usageInt64(42000)},
				{ConsumerKind: ConsumerKindDashboard, ConsumerName: "增长漏斗看板 funnel_daily", Actor: "bi.scheduler", ActorRole: "bi-service", SourceApp: "增长漏斗看板 funnel_daily", OccurredAt: now.Add(-2 * time.Minute), Count: 2140, ResultRows: usageInt64(680000)},
			},
			sharing: []SharingObject{
				{
					ID:            "share-events-internal",
					Name:          "用户行为事件内部数据产品清单",
					Kind:          SharingKindInternalListing,
					Scope:         SharingScopeOrganization,
					Intent:        SharingIntentReadOnly,
					RefreshState:  SharingRefreshNotConfigured,
					RefreshReason: "内部清单已创建，但刷新调度未配置：无法确认订阅者看到的是最新口径，也不能据此判断清单内容是终版。",
					Subscribers: []SharingSubscriber{
						{ID: "sub-events-01", AccountID: "acct-growth-analytics", DisplayName: "增长分析组", Status: SharingSubscriberActive, SubscribedAt: demoTime(now, -120*24*time.Hour), Note: "只读订阅"},
						{ID: "sub-events-02", AccountID: "acct-rec-platform", DisplayName: "推荐平台组", Status: SharingSubscriberActive, SubscribedAt: demoTime(now, -80*24*time.Hour), Note: "只读订阅，用于特征回填"},
						{ID: "sub-events-03", AccountID: "acct-experiment", DisplayName: "实验平台", Status: SharingSubscriberPending, SubscribedAt: demoTime(now, -5*24*time.Hour), Note: "订阅申请待审批"},
					},
					Note:     "未配置刷新调度不等于共享已失效：订阅仍存在，但无法确认版本新鲜度；只读意图不等于远端已强制只读。",
					Evidence: demoUsageEvidence("共享清单 · 用户行为事件内部清单"),
				},
			},
			deprecation: demoDeprecationSpec{note: "未登记弃用：本资产没有弃用日期与替代资产。"},
		},
		"inventory": {
			owner:        "周航（供应链域负责人）",
			ownerSource:  "数据产品目录 · Owner",
			queryCount:   3120,
			uniqueUsers:  9,
			lastRead:     inventoryLastRead,
			readBytes:    48_300_000_000_000,
			writtenBytes: 48_300_000_000_000,
			readRows:     286_000_000,
			trendCounts:  []int{260, 310, 280, 220, 180, 120, 60, 20, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
			peakCounts: [24]int{
				0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
				0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
			},
			peakUsers: [24]int{},
			events: []UsageEvent{
				{ConsumerKind: ConsumerKindUser, ConsumerName: "zhou.hang（供应链域负责人）", Actor: "zhou.hang", ActorRole: "supply-owner", SourceApp: "Ad-hoc SQL", OccurredAt: now.Add(inventoryLastRead), Count: 620, ResultRows: usageInt64(28600)},
				{ConsumerKind: ConsumerKindRole, ConsumerName: "supply-chain-reader", Actor: "svc-supply", ActorRole: "external-catalog-reader", SourceApp: "库存健康看板 inventory_health", OccurredAt: now.Add(inventoryLastRead + 2*time.Hour), Count: 1480, ResultRows: usageInt64(64200)},
				{ConsumerKind: ConsumerKindQuery, ConsumerName: "q-inventory-availability", Actor: "bi.scheduler", ActorRole: "bi-service", SourceApp: "库存健康看板 inventory_health", OccurredAt: now.Add(inventoryLastRead + 3*time.Hour), Count: 640, ResultRows: usageInt64(18400)},
				{ConsumerKind: ConsumerKindDashboard, ConsumerName: "库存健康看板 inventory_health", Actor: "bi.scheduler", ActorRole: "bi-service", SourceApp: "库存健康看板 inventory_health", OccurredAt: now.Add(inventoryLastRead + 3*time.Hour), Count: 240, ResultRows: usageInt64(18400)},
				{ConsumerKind: ConsumerKindApplication, ConsumerName: "WMS 库存同步作业", Actor: "wms.sync", ActorRole: "integration-job", SourceApp: "WMS 库存同步作业", OccurredAt: now.Add(inventoryLastRead + 4*time.Hour), Count: 140, ResultRows: nil},
			},
			sharing: []SharingObject{
				{
					ID:            "share-inventory-subscription",
					Name:          "WMS 库存快照外部订阅",
					Kind:          SharingKindExternalSubscriber,
					Scope:         SharingScopeCrossAccount,
					Intent:        SharingIntentReadOnly,
					RefreshState:  SharingRefreshPending,
					LastSyncedAt:  demoTime(now, inventoryLastRead),
					RefreshReason: "订阅刷新已排队：最近一次成功同步在 61 天前，等待下一次库存快照发布；订阅者当前只能访问旧快照。",
					Subscribers: []SharingSubscriber{
						{ID: "sub-inventory-01", AccountID: "2210-3371-8802", DisplayName: "华东仓配中心（跨账户）", Status: SharingSubscriberActive, SubscribedAt: demoTime(now, -200*24*time.Hour), Note: "仍持有旧快照，刷新排队中"},
						{ID: "sub-inventory-02", AccountID: "2210-3371-9904", DisplayName: "前置仓补货服务（跨账户）", Status: SharingSubscriberSuspended, SubscribedAt: demoTime(now, -120*24*time.Hour), Note: "因数据新鲜度不足暂停读取"},
					},
					Note:     "存在活跃订阅不等于资产仍被有效使用：外部订阅仍指向旧快照，最近读取时间已超过阈值；只读意图不等于远端已强制只读。",
					Evidence: demoUsageEvidence("共享清单 · WMS 库存快照外部订阅"),
				},
			},
			deprecation: demoDeprecationSpec{note: "未登记弃用：本资产没有弃用日期与替代资产。"},
		},
		"payment": {
			owner:        "何清（财务数据域负责人）",
			ownerSource:  "数据产品目录 · Owner",
			queryCount:   96420,
			uniqueUsers:  128,
			lastRead:     paymentLastRead,
			readBytes:    286_400_000_000_000,
			writtenBytes: 286_400_000_000_000,
			readRows:     1_268_000_000,
			trendCounts:  []int{5840, 6120, 5980, 6940, 7120, 6840, 7420, 6980, 7240, 7860, 8120, 7640, 7280, 7020},
			peakCounts: [24]int{
				980, 620, 420, 320, 480, 1240, 2640, 4280, 5840, 6840, 7240, 6980,
				6240, 5860, 5480, 5120, 4860, 4240, 3620, 2980, 2420, 1860, 1420, 1120,
			},
			peakUsers: [24]int{
				28, 18, 14, 10, 14, 32, 62, 86, 108, 118, 122, 116,
				108, 102, 96, 92, 86, 78, 68, 58, 48, 40, 34, 30,
			},
			events: []UsageEvent{
				{ConsumerKind: ConsumerKindRole, ConsumerName: "finance-analyst", Actor: "finance.analyst", ActorRole: "finance-analyst", SourceApp: "结算对账看板", OccurredAt: now.Add(-7 * time.Minute), Count: 8640, ResultRows: usageInt64(1240000)},
				{ConsumerKind: ConsumerKindQuery, ConsumerName: "q-finance-settlement-report", Actor: "bi.scheduler", ActorRole: "bi-service", SourceApp: "财务清结算日报", OccurredAt: now.Add(-30 * time.Minute), Count: 4320, ResultRows: usageInt64(860000)},
				{ConsumerKind: ConsumerKindApplication, ConsumerName: "结算对账服务 settlement_api", Actor: "settlement.svc", ActorRole: "settlement-service", SourceApp: "结算对账服务 settlement_api", OccurredAt: now.Add(-12 * time.Minute), Count: 2860, ResultRows: usageInt64(540000)},
				{ConsumerKind: ConsumerKindUser, ConsumerName: "he.qing（财务域负责人）", Actor: "he.qing", ActorRole: "finance-owner", SourceApp: "Ad-hoc SQL", OccurredAt: now.Add(-4 * time.Hour), Count: 1240, ResultRows: usageInt64(18000)},
				{ConsumerKind: ConsumerKindDashboard, ConsumerName: "财务清结算日报", Actor: "bi.scheduler", ActorRole: "bi-service", SourceApp: "财务清结算日报", OccurredAt: now.Add(-30 * time.Minute), Count: 960, ResultRows: usageInt64(860000)},
			},
			sharing: []SharingObject{
				{
					ID:            "share-payment-marketplace",
					Name:          "财务清结算 Marketplace Listing",
					Kind:          SharingKindMarketplace,
					Scope:         SharingScopeCrossOrganization,
					Intent:        SharingIntentReadOnly,
					RefreshState:  SharingRefreshFailed,
					LastSyncedAt:  demoTime(now, -72*time.Hour),
					RefreshReason: "Marketplace Listing 刷新失败：外部 API 返回 502；订阅者仍可访问 3 天前的版本，失败原因需要重新采集确认。",
					Subscribers: []SharingSubscriber{
						{ID: "sub-payment-mp-01", AccountID: "org-finance-audit-21", DisplayName: "外部审计机构（跨组织）", Status: SharingSubscriberActive, SubscribedAt: demoTime(now, -90*24*time.Hour), Note: "只读订阅，当前看到 3 天前版本"},
						{ID: "sub-payment-mp-02", AccountID: "org-tax-service-07", DisplayName: "税务服务商（跨组织）", Status: SharingSubscriberActive, SubscribedAt: demoTime(now, -60*24*time.Hour), Note: "只读订阅，当前看到 3 天前版本"},
						{ID: "sub-payment-mp-03", AccountID: "org-bank-recon-33", DisplayName: "银行对账平台（跨组织）", Status: SharingSubscriberPending, SubscribedAt: demoTime(now, -4*24*time.Hour), Note: "订阅审核中"},
					},
					Note:     "刷新失败不等于订阅已中断：订阅者仍能访问旧版本，但无法确认最新清算口径；只读意图不等于远端已强制只读。",
					Evidence: demoUsageEvidence("共享清单 · 财务清结算 Marketplace Listing"),
				},
			},
			deprecation: demoDeprecationSpec{note: "未登记弃用：本资产没有弃用日期与替代资产。"},
		},
		"customer": {
			owner:        "沈悦（客户数据域负责人）",
			ownerSource:  "数据产品目录 · Owner",
			queryCount:   8640,
			uniqueUsers:  26,
			lastRead:     customerLastRead,
			readBytes:    18_900_000_000_000,
			writtenBytes: 0,
			readRows:     84_260_000,
			trendCounts:  []int{1840, 1620, 1480, 1260, 1120, 980, 860, 740, 620, 540, 460, 380, 320, 280},
			peakCounts: [24]int{
				180, 120, 80, 60, 80, 160, 320, 480, 560, 620, 580, 520,
				480, 460, 420, 380, 340, 300, 260, 220, 180, 140, 100, 60,
			},
			peakUsers: [24]int{
				6, 4, 3, 2, 3, 5, 10, 14, 16, 18, 16, 15,
				14, 13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3,
			},
			events: []UsageEvent{
				{ConsumerKind: ConsumerKindRole, ConsumerName: "crm-steward", Actor: "gu.yan", ActorRole: "crm-steward", SourceApp: "CRM 客户视图", OccurredAt: now.Add(-30 * time.Minute), Count: 2840, ResultRows: usageInt64(8426)},
				{ConsumerKind: ConsumerKindUser, ConsumerName: "gu.yan（客户域数据管家）", Actor: "gu.yan", ActorRole: "crm-steward", SourceApp: "CRM 客户视图", OccurredAt: now.Add(-45 * time.Minute), Count: 640, ResultRows: usageInt64(12000)},
				{ConsumerKind: ConsumerKindDashboard, ConsumerName: "客户 360 运营看板", Actor: "bi.scheduler", ActorRole: "bi-service", SourceApp: "客户 360 运营看板", OccurredAt: now.Add(-20 * time.Hour), Count: 1240, ResultRows: usageInt64(84000)},
				{ConsumerKind: ConsumerKindQuery, ConsumerName: "q-customer-360-lookback", Actor: "bi.scheduler", ActorRole: "bi-service", SourceApp: "客户 360 运营看板", OccurredAt: now.Add(-20 * time.Hour), Count: 960, ResultRows: usageInt64(200)},
				{ConsumerKind: ConsumerKindApplication, ConsumerName: "CRM 客户视图（迁移中）", Actor: "crm.app", ActorRole: "crm-service", SourceApp: "CRM 客户视图", OccurredAt: now.Add(-14 * time.Hour), Count: 760, ResultRows: usageInt64(4200)},
				{ConsumerKind: ConsumerKindApplication, ConsumerName: "会员权益实验平台（迁移中）", Actor: "member.exp.bot", ActorRole: "experiment-service", SourceApp: "会员权益实验平台", OccurredAt: now.Add(-26 * time.Hour), Count: 540, ResultRows: usageInt64(1800)},
			},
			sharing: []SharingObject{
				{
					ID:            "share-customer-subscription",
					Name:          "客户 360 外部订阅（弃用迁移中）",
					Kind:          SharingKindExternalSubscriber,
					Scope:         SharingScopeCrossOrganization,
					Intent:        SharingIntentReadOnly,
					RefreshState:  SharingRefreshNotCollected,
					RefreshReason: "订阅清单未采集：该资产处于弃用迁移期，远端订阅关系未导出；未采集不等于没有外部订阅者。",
					Subscribers:   []SharingSubscriber{},
					Note:          "处于弃用迁移期：共享对象仍登记为只读，但订阅者清单未采集；不能据此判断已无外部消费者；只读意图不等于远端已强制只读。",
					Evidence:      demoUsageEvidence("共享清单 · 客户 360 外部订阅（未采集）"),
				},
			},
			deprecation: demoDeprecationSpec{
				deprecatedAt: customerDeprecatedAt,
				noticeSentAt: pendingNotice,
				replacement:  "customer_360_v2",
				consumers: []DeprecationConsumer{
					{Name: "customer_360_daily", Kind: ConsumerKindQuery, NotifiedAt: pendingNotice, Confirmed: true, ConfirmedAt: demoTime(now, -22*24*time.Hour), Note: "日快照任务已切换到 customer_360_v2 的试运行分支。"},
					{Name: "客户 360 运营看板", Kind: ConsumerKindDashboard, NotifiedAt: pendingNotice, Confirmed: true, ConfirmedAt: demoTime(now, -18*24*time.Hour), Note: "看板已切换替代资产，保留旧视图只读对照。"},
					{Name: "CRM 客户视图（迁移中）", Kind: ConsumerKindApplication, NotifiedAt: pendingNotice, Confirmed: false, Note: "迁移排期未确认，仍读取旧视图。"},
					{Name: "会员权益实验平台", Kind: ConsumerKindApplication, NotifiedAt: pendingNotice, Confirmed: false, Note: "实验平台未接入替代资产，未回复确认。"},
					{Name: "营销自动化任务", Kind: ConsumerKindApplication, NotifiedAt: pendingNotice, Confirmed: false, Note: "服务账号未登记在迁移白名单，最近一次访问被拒绝。"},
				},
				note: "资产目录已登记弃用（30 天前），但 3 名消费者未确认迁移完成：弃用流程不能视为已完成，本页不发送通知、不改变状态、不回收权限。",
			},
		},
	}
}

func usageInt64(value int64) *int64 {
	return &value
}

// ---------------------------------------------------------------------------
// 深拷贝
// ---------------------------------------------------------------------------

func cloneUsageTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	cloned := value.UTC()
	return &cloned
}

func cloneTopConsumers(in []TopConsumer) []TopConsumer {
	out := make([]TopConsumer, len(in))
	for index, consumer := range in {
		out[index] = consumer
		out[index].LastAccessedAt = cloneUsageTime(consumer.LastAccessedAt)
		if consumer.ResultRows != nil {
			rows := *consumer.ResultRows
			out[index].ResultRows = &rows
		}
	}
	return out
}

func cloneUsageTrend(in UsageTrend) UsageTrend {
	out := in
	out.Points = append([]UsageTrendPoint{}, in.Points...)
	return out
}

func cloneUsageSummary(in UsageSummary) UsageSummary {
	out := in
	out.LastAccessedAt = cloneUsageTime(in.LastAccessedAt)
	out.Peak.Hours = append([]UsagePeakHour{}, in.Peak.Hours...)
	if in.Peak.PeakHour != nil {
		hour := *in.Peak.PeakHour
		out.Peak.PeakHour = &hour
	}
	out.Trend = cloneUsageTrend(in.Trend)
	return out
}

func cloneSharingObject(in SharingObject) SharingObject {
	out := in
	out.LastSyncedAt = cloneUsageTime(in.LastSyncedAt)
	out.Subscribers = make([]SharingSubscriber, len(in.Subscribers))
	for index, subscriber := range in.Subscribers {
		out.Subscribers[index] = subscriber
		out.Subscribers[index].SubscribedAt = cloneUsageTime(subscriber.SubscribedAt)
	}
	return out
}

func cloneDeprecationState(in DeprecationState) DeprecationState {
	out := in
	out.DeprecatedAt = cloneUsageTime(in.DeprecatedAt)
	out.NoticeSentAt = cloneUsageTime(in.NoticeSentAt)
	out.Consumers = make([]DeprecationConsumer, len(in.Consumers))
	for index, consumer := range in.Consumers {
		out.Consumers[index] = consumer
		out.Consumers[index].NotifiedAt = cloneUsageTime(consumer.NotifiedAt)
		out.Consumers[index].ConfirmedAt = cloneUsageTime(consumer.ConfirmedAt)
	}
	return out
}

func cloneAssetUsage(in AssetUsage) AssetUsage {
	out := in
	out.Summary = cloneUsageSummary(in.Summary)
	out.TopConsumers = cloneTopConsumers(in.TopConsumers)
	out.Upstream = in.Upstream
	out.Upstream.Items = make([]UpstreamDependency, len(in.Upstream.Items))
	for index, item := range in.Upstream.Items {
		out.Upstream.Items[index] = item
		out.Upstream.Items[index].LastSeenAt = cloneUsageTime(item.LastSeenAt)
	}
	out.Downstream = in.Downstream
	out.Downstream.Teams = make([]DownstreamTeam, len(in.Downstream.Teams))
	for index, team := range in.Downstream.Teams {
		out.Downstream.Teams[index] = team
		out.Downstream.Teams[index].Consumers = append([]string{}, team.Consumers...)
	}
	out.Deprecation = cloneDeprecationState(in.Deprecation)
	return out
}

func cloneRiskAsset(in RiskAsset) RiskAsset {
	out := in
	out.LastReadAt = cloneUsageTime(in.LastReadAt)
	out.Risks = append([]RiskType{}, in.Risks...)
	return out
}

func cloneDeprecationRequest(in DeprecationRequest) DeprecationRequest {
	out := in
	out.Impact.PlannedDeprecationAt = cloneUsageTime(in.Impact.PlannedDeprecationAt)
	out.RiskNotes = append([]string{}, in.RiskNotes...)
	return out
}

// ---------------------------------------------------------------------------
// State 接口
// ---------------------------------------------------------------------------

// AssetUsage 返回资产使用与共享单对象 Record[AssetUsage]。
// 未知资产返回 ErrUsageAssetUnknown；使用域未初始化时返回 not-connected。
func (s *State) AssetUsage(assetID string) (Record[AssetUsage], error) {
	id := strings.TrimSpace(assetID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.usage == nil {
		return NewMissingRecord[AssetUsage](
			DataStateNotConnected,
			"使用与共享演示域尚未初始化：控制面没有挂载使用热度数据",
			demoUsageEvidence("资产使用与共享 · 演示域未初始化"),
		)
	}
	usage, ok := s.usage.usage[id]
	if !ok {
		return Record[AssetUsage]{}, ErrUsageAssetUnknown
	}
	cloned := cloneAssetUsage(usage)
	return NewRecord(&cloned, cloned.Evidence), nil
}

// AssetSharing 返回资产共享对象集合 Collection[SharingObject]。
// 未知资产返回 ErrUsageAssetUnknown；没有共享对象时是 empty，不是未采集。
func (s *State) AssetSharing(assetID string) (Collection[SharingObject], error) {
	id := strings.TrimSpace(assetID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.usage == nil {
		return NewMissingCollection[SharingObject](
			DataStateNotConnected,
			"使用与共享演示域尚未初始化：控制面没有挂载共享数据",
			demoUsageEvidence("共享对象 · 演示域未初始化"),
		)
	}
	objects, ok := s.usage.sharing[id]
	if !ok {
		return Collection[SharingObject]{}, ErrUsageAssetUnknown
	}
	cloned := make([]SharingObject, len(objects))
	for index, object := range objects {
		cloned[index] = cloneSharingObject(object)
	}
	return NewCollection(cloned, demoUsageEvidence("共享对象 · 内部清单 / Marketplace / 外部订阅")), nil
}

// UsageRisks 返回跨资产风险资产集合 Collection[RiskAsset]。
// 阈值可配置；未命中的资产不进入集合，未采集共享订阅者与权限结果不计入。
func (s *State) UsageRisks(thresholdDays int) (Collection[RiskAsset], error) {
	if err := ValidateUsageRiskThreshold(thresholdDays); err != nil {
		return Collection[RiskAsset]{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	evidence := demoUsageEvidence(fmt.Sprintf("风险资产 · 阈值 %d 天 · 使用与共享演示数据聚合", thresholdDays))
	if s.usage == nil {
		return NewMissingCollection[RiskAsset](
			DataStateNotConnected,
			"使用与共享演示域尚未初始化：控制面没有挂载风险资产数据",
			evidence,
		)
	}
	items := make([]RiskAsset, 0, len(s.usage.assetOrder))
	for _, assetID := range s.usage.assetOrder {
		input := s.usage.riskInputs[assetID]
		input.ThresholdDays = thresholdDays
		input.Evidence = demoUsageEvidence(fmt.Sprintf("风险资产 · %s · 阈值 %d 天", input.AssetName, thresholdDays))
		risk := EvaluateRiskAsset(input)
		if len(risk.Risks) == 0 {
			continue
		}
		items = append(items, risk)
	}
	sort.SliceStable(items, func(i, j int) bool {
		left, right := items[i], items[j]
		if riskLevelOrder(left.Severity) != riskLevelOrder(right.Severity) {
			return riskLevelOrder(left.Severity) > riskLevelOrder(right.Severity)
		}
		if len(left.Risks) != len(right.Risks) {
			return len(left.Risks) > len(right.Risks)
		}
		return left.AssetName < right.AssetName
	})
	collection := NewCollection(items, evidence)
	if collection.State == DataStateEmpty {
		collection.Reason = fmt.Sprintf("已采集：当前阈值 %d 天下没有命中任何风险规则；这不等于所有资产都安全。", thresholdDays)
	}
	return collection, nil
}

func riskLevelOrder(level RiskLevel) int {
	switch level {
	case RiskLevelHigh:
		return 3
	case RiskLevelMedium:
		return 2
	case RiskLevelLow:
		return 1
	default:
		return 0
	}
}

// DeprecationRequests 返回已登记的弃用申请副本，供测试与后续审批页使用。
func (s *State) DeprecationRequests() []DeprecationRequest {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.usage == nil {
		return []DeprecationRequest{}
	}
	out := make([]DeprecationRequest, len(s.usage.requests))
	for index, request := range s.usage.requests {
		out[index] = cloneDeprecationRequest(request)
	}
	return out
}

// CreateDeprecationRequest 登记一条待审批的弃用申请。
//
// 安全边界：本函数只会生成 requiresApproval=true、executed=false、state=pending 的记录，
// 不会发送任何真实通知、不会改变共享或弃用状态、不会回收权限或停止写入（路线图 10.5 / 12.3）。
func (s *State) CreateDeprecationRequest(assetID string, input DeprecationRequestInput) (DeprecationRequest, error) {
	if err := ValidateDeprecationRequest(input); err != nil {
		return DeprecationRequest{}, err
	}
	id := strings.TrimSpace(assetID)
	action := DeprecationRequestAction(strings.TrimSpace(string(input.Action)))
	reason := strings.TrimSpace(input.Reason)
	now := time.Now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.usage == nil {
		return DeprecationRequest{}, errors.New("使用与共享演示域尚未初始化：无法登记弃用申请")
	}
	usage, ok := s.usage.usage[id]
	if !ok {
		return DeprecationRequest{}, ErrUsageAssetUnknown
	}
	sharing := s.usage.sharing[id]
	s.usage.requestSeq++
	request := DeprecationRequest{
		RequestID:        fmt.Sprintf("depreq-%d", s.usage.requestSeq),
		AssetID:          usage.AssetID,
		AssetName:        usage.AssetName,
		Action:           action,
		Reason:           reason,
		RequestedAt:      now,
		RequiresApproval: true,
		Executed:         false,
		State:            DeprecationRequestPending,
		Impact:           buildDeprecationRequestImpact(usage, sharing),
		RiskNotes: []string{
			UsageDeprecationRequestRiskNote,
			UsageDeprecationRequestStateNote,
			"影响范围按当前演示使用与共享数据计算；未采集的订阅者、权限与通知送达状态不在其中。",
		},
		ExecutionNote: UsageDeprecationRequestPendingNote,
		Note:          "申请只登记在本控制面内存中，重启后回到演示初始状态；申请登记不会产生任何执行结果。",
		Evidence:      demoUsageEvidence("弃用申请 · " + usage.AssetName),
	}
	s.usage.requests = append(s.usage.requests, cloneDeprecationRequest(request))
	return cloneDeprecationRequest(request), nil
}

func buildDeprecationRequestImpact(usage AssetUsage, sharing []SharingObject) DeprecationRequestImpact {
	impact := DeprecationRequestImpact{
		DeprecationStatus:        usage.Deprecation.Status,
		ConsumerCount:            len(usage.Deprecation.Consumers),
		ConfirmedConsumerCount:   usage.Deprecation.ConfirmedCount,
		UnconfirmedConsumerCount: usage.Deprecation.UnconfirmedCount,
		DownstreamAssetCount:     usage.Downstream.TotalAssetCount,
		SharingObjectCount:       len(sharing),
		PlannedDeprecationAt:     cloneUsageTime(usage.Deprecation.DeprecatedAt),
		ReplacementAssetID:       usage.Deprecation.ReplacementAssetID,
		Note:                     "影响范围只描述当前演示数据中已采集的消费者、直接下游与共享对象；未采集部分不计为 0。",
		Evidence:                 demoUsageEvidence("弃用申请影响范围 · " + usage.AssetName),
	}
	for _, object := range sharing {
		impact.ActiveSubscriberCount += object.ActiveSubscriberCount
	}
	return impact
}
