package control

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 步骤 18：告警、事故与 SLO 的可执行信息与运营闭环（路线图 5.3.5）。
//
// 本文件只处理告警 / 事故 / SLO 域：SLI 的公式、数据来源、统计窗口与排除条件，
// 错误预算的消耗速度与预计耗尽时间，告警规则的条件 / 阈值 / 持续时间 / 分组 /
// 抑制 / 通知送达，以及事故的等级、Owner、Ack、时间线、影响面、关联证据、
// Runbook、根因、行动项、复发次数与 MTTR。
//
// 五条不可破坏的边界（路线图 3.3、12.3、5.3.5）：
//  1. 证据先于结论：SLI 的公式 / 数据来源 / 统计窗口 / 排除条件四项缺一不可；
//     任一缺失时该 SLI 一律为 not-collected，不展示当前值，也不给出达标结论。
//  2. 未配置的告警渠道只能是 not-configured，绝不允许显示成已送达；
//     已送达必须有送达时间，失败必须有失败原因。
//  3. 性能与事故的关联必须区分「已关联证据」与「仅同时段、未证实因果」：
//     confirmed 只表示存在对象级引用，不构成因果证明；temporal 只表示时间窗口重合。
//  4. Ack 是本步骤唯一允许产生状态变化的事故操作，且只在本地控制面登记，
//     必须声明「未同步到外部告警系统」（响应头 X-LakeView-Execution: local-registration）。
//     修复、回滚、重放、静默、关闭一律不实现。
//  5. 全部数据都是内置演示数据：origin=demo、source=内置事故演示数据、
//     observedAt 为空、isEstimate=true；未连接真实告警系统、PagerDuty、On-call 或事故平台。
//
// 五个接口全部按需返回，不进入 2 秒一次的 SSE 快照：
//
//	GET  /api/v1/slos                          → Collection[SLI]（含错误预算）
//	GET  /api/v1/alerts                        → Collection[AlertRule]（含通知与抑制）
//	GET  /api/v1/incidents?status=&severity=&limit=1..50 → Collection[IncidentSummary]
//	GET  /api/v1/incidents/{id}                → Record[IncidentDetail]
//	POST /api/v1/incidents/{id}/ack            → Record[IncidentSummary]（仅本地登记）
//
// 后续步骤的衔接点：
//   - 步骤 19（恢复演练）可以直接复用 IncidentTimelineEvent / IncidentMTTR 与
//     「本地登记、不同步外部系统」的边界写法，但它需要独立的演练对象与证据；
//   - 步骤 22（AI 治理）复用 IncidentEvidenceConfidence 的两级因果标注，避免把
//     模型建议直接说成结论；
//   - 步骤 23（总览事故待办）用 State.IncidentSummaries() 取未解决 / 未 Ack 计数，
//     前端用 incidentCenter.describeIncidentsTabHint 生成提示，不需要重复解析明细。

const (
	// IncidentDemoSource 是事故演示域唯一允许的证据来源字符串。
	IncidentDemoSource = "内置事故演示数据"

	// IncidentAckLocalNote 是 Ack 本地登记的固定说明。
	IncidentAckLocalNote = "本地控制面登记，未同步到外部告警系统"
	// IncidentAckExecutionHeader 是 Ack 响应头 X-LakeView-Execution 的固定值。
	IncidentAckExecutionHeader = "local-registration"
	// IncidentAckBoundaryNote 说明 Ack 与其它高风险操作的边界。
	IncidentAckBoundaryNote = "Ack 是本步骤唯一允许产生状态变化的事故操作：只在本地控制面登记确认人与备注，不发送通知、不回写外部告警系统；修复、回滚、重放、静默与关闭一律不实现（路线图 12.3）。"
	// IncidentPendingAckNote 说明尚未 Ack 时的同步状态。
	IncidentPendingAckNote = "尚未 Ack：本地控制面与外部告警系统都没有确认记录。"

	// IncidentEvidenceConfirmedLabel 是「已关联证据」的展示标签。
	IncidentEvidenceConfirmedLabel = "已关联证据"
	// IncidentEvidenceTemporalLabel 是「仅同时段、未证实因果」的展示标签。
	IncidentEvidenceTemporalLabel = "仅同时段、未证实因果"
	// IncidentEvidenceBoundaryNote 说明两类关联的判定口径。
	IncidentEvidenceBoundaryNote = "「已关联证据」表示事故记录中存在可核对的对象级引用（部署、Schema 变更、资源变更、查询、运行或质量事故），关联本身不等于因果；「仅同时段、未证实因果」只表示时间窗口重合，没有任何对象级关联证据。"
	// IncidentConfirmedEvidenceNote 是 confirmed 关联的固定说明。
	IncidentConfirmedEvidenceNote = "对象级引用可核对；引用存在不代表它就是根因，因果需要变更对照或回放实验。"
	// IncidentTemporalEvidenceNote 是 temporal 关联的固定说明。
	IncidentTemporalEvidenceNote = "只有时间窗口重合，没有任何对象级关联证据；不得据此把该对象写成根因。"

	// IncidentActionBoundaryNote 说明行动项只登记不执行。
	IncidentActionBoundaryNote = "行动项只是演示编排的待办：executed 恒为 false，本步骤不执行任何修复、回滚、重放、扩容或配置变更。"
	// IncidentRunbookBoundaryNote 说明 Runbook 只是链接与步骤清单。
	IncidentRunbookBoundaryNote = "Runbook 只提供链接与步骤清单，不提供一键执行；所有步骤都需要人工在对应系统里操作并留下独立证据。"

	// ErrorBudgetBurnRateFormula 是 burn rate 的唯一口径说明。
	ErrorBudgetBurnRateFormula = "burnRate = 最近窗口消耗的错误预算单位 ÷ (预算总额 × 窗口时长 ÷ 统计周期)；burnRate=1 表示恰好按可持续速度消耗，>1 表示超速"
	// ErrorBudgetExhaustionFormula 是预计耗尽时间的口径说明。
	ErrorBudgetExhaustionFormula = "预计耗尽时间 = 当前时间 + 剩余错误预算 ÷ 最近窗口的消耗速度（线性外推，不是预测模型）"
	// IncidentMTTRFormula 是 MTTR 的唯一口径说明。
	IncidentMTTRFormula = "mttrSeconds = resolvedAt − detectedAt；只有 state=resolved 且两个时间都存在的演示事故才计算，未解决一律返回 null"
	// SLIElementsNote 说明 SLI 四要素的硬要求。
	SLIElementsNote = "SLI 必须同时具备公式、数据来源、统计窗口与排除条件；四项缺一不可，缺失时状态强制为 not-collected。"

	// IncidentMinLimit 是事故列表允许的最小 limit。
	IncidentMinLimit = 1
	// IncidentMaxLimit 是事故列表允许的最大 limit。
	IncidentMaxLimit = 50
	// IncidentDefaultLimit 是事故列表默认返回条数。
	IncidentDefaultLimit = 20
	// IncidentMaxAckNoteRunes 是 Ack 备注允许的最大字符数。
	IncidentMaxAckNoteRunes = 200
	// ErrorBudgetDefaultMinSamples 是计算 burn rate 所需的默认最少窗口采样数。
	ErrorBudgetDefaultMinSamples = 6
	// SLIAtRiskBudgetPercent 是判定「预算紧张」的剩余预算百分比阈值。
	SLIAtRiskBudgetPercent = 25.0
)

// ---------------------------------------------------------------------------
// 枚举
// ---------------------------------------------------------------------------

// SLIDirection 表示指标方向：越高越好或越低越好。
type SLIDirection string

const (
	SLIDirectionHigher SLIDirection = "higher-is-better"
	SLIDirectionLower  SLIDirection = "lower-is-better"
)

// SLIDirections 按展示顺序列出全部方向。
func SLIDirections() []SLIDirection {
	return []SLIDirection{SLIDirectionHigher, SLIDirectionLower}
}

// Valid 判断方向是否属于受支持枚举。
func (d SLIDirection) Valid() bool {
	return d == SLIDirectionHigher || d == SLIDirectionLower
}

// SLIDirectionLabel 返回方向的中文标签。
func SLIDirectionLabel(d SLIDirection) string {
	switch d {
	case SLIDirectionHigher:
		return "越高越好"
	case SLIDirectionLower:
		return "越低越好"
	default:
		return "未知方向"
	}
}

// SLIStatus 是 SLI 的达标状态。not-collected 表示定义不完整，不能给出结论。
type SLIStatus string

const (
	SLIStatusMet          SLIStatus = "met"
	SLIStatusAtRisk       SLIStatus = "at-risk"
	SLIStatusBreached     SLIStatus = "breached"
	SLIStatusNotCollected SLIStatus = "not-collected"
)

// SLIStatuses 按「达标 → 紧张 → 违约 → 未采集」列出全部状态。
func SLIStatuses() []SLIStatus {
	return []SLIStatus{SLIStatusMet, SLIStatusAtRisk, SLIStatusBreached, SLIStatusNotCollected}
}

// Valid 判断 SLI 状态是否属于受支持枚举。
func (s SLIStatus) Valid() bool {
	for _, candidate := range SLIStatuses() {
		if s == candidate {
			return true
		}
	}
	return false
}

// SLIStatusLabel 返回 SLI 状态的中文标签。
func SLIStatusLabel(s SLIStatus) string {
	switch s {
	case SLIStatusMet:
		return "达标"
	case SLIStatusAtRisk:
		return "预算紧张"
	case SLIStatusBreached:
		return "未达标"
	case SLIStatusNotCollected:
		return "未采集"
	default:
		return "未知状态"
	}
}

// ErrorBudgetState 是错误预算的计算状态。
// insufficient-samples 是合法状态：窗口采样不足时不给 burn rate 与耗尽时间。
type ErrorBudgetState string

const (
	ErrorBudgetCalculated         ErrorBudgetState = "calculated"
	ErrorBudgetInsufficientSample ErrorBudgetState = "insufficient-samples"
	ErrorBudgetExhausted          ErrorBudgetState = "exhausted"
	ErrorBudgetNotCollected       ErrorBudgetState = "not-collected"
)

// ErrorBudgetStates 按计算成功 → 样本不足 → 已耗尽 → 未采集列出全部状态。
func ErrorBudgetStates() []ErrorBudgetState {
	return []ErrorBudgetState{
		ErrorBudgetCalculated,
		ErrorBudgetInsufficientSample,
		ErrorBudgetExhausted,
		ErrorBudgetNotCollected,
	}
}

// Valid 判断错误预算状态是否属于受支持枚举。
func (s ErrorBudgetState) Valid() bool {
	for _, candidate := range ErrorBudgetStates() {
		if s == candidate {
			return true
		}
	}
	return false
}

// ErrorBudgetStateLabel 返回错误预算状态的中文标签。
func ErrorBudgetStateLabel(s ErrorBudgetState) string {
	switch s {
	case ErrorBudgetCalculated:
		return "已计算"
	case ErrorBudgetInsufficientSample:
		return "样本不足"
	case ErrorBudgetExhausted:
		return "预算已耗尽"
	case ErrorBudgetNotCollected:
		return "未采集"
	default:
		return "未知状态"
	}
}

// AlertStatus 是告警规则的当前状态。
type AlertStatus string

const (
	AlertStatusFiring   AlertStatus = "firing"
	AlertStatusPending  AlertStatus = "pending"
	AlertStatusResolved AlertStatus = "resolved"
	AlertStatusSilenced AlertStatus = "silenced"
)

// AlertStatuses 按 firing → pending → silenced → resolved 列出全部状态。
func AlertStatuses() []AlertStatus {
	return []AlertStatus{AlertStatusFiring, AlertStatusPending, AlertStatusSilenced, AlertStatusResolved}
}

// Valid 判断告警状态是否属于受支持枚举。
func (s AlertStatus) Valid() bool {
	for _, candidate := range AlertStatuses() {
		if s == candidate {
			return true
		}
	}
	return false
}

// AlertStatusLabel 返回告警状态的中文标签。
func AlertStatusLabel(s AlertStatus) string {
	switch s {
	case AlertStatusFiring:
		return "触发中"
	case AlertStatusPending:
		return "等待持续"
	case AlertStatusResolved:
		return "已恢复"
	case AlertStatusSilenced:
		return "已抑制"
	default:
		return "未知状态"
	}
}

// AlertSeverity 是告警规则的严重级别。
type AlertSeverity string

const (
	AlertSeverityCritical AlertSeverity = "critical"
	AlertSeverityWarning  AlertSeverity = "warning"
	AlertSeverityInfo     AlertSeverity = "info"
)

// AlertSeverities 按严重程度列出全部级别。
func AlertSeverities() []AlertSeverity {
	return []AlertSeverity{AlertSeverityCritical, AlertSeverityWarning, AlertSeverityInfo}
}

// Valid 判断告警级别是否属于受支持枚举。
func (s AlertSeverity) Valid() bool {
	for _, candidate := range AlertSeverities() {
		if s == candidate {
			return true
		}
	}
	return false
}

// AlertSeverityLabel 返回告警级别的中文标签。
func AlertSeverityLabel(s AlertSeverity) string {
	switch s {
	case AlertSeverityCritical:
		return "紧急"
	case AlertSeverityWarning:
		return "警告"
	case AlertSeverityInfo:
		return "提示"
	default:
		return "未知级别"
	}
}

// AlertNotificationChannel 是告警通知渠道。
type AlertNotificationChannel string

const (
	AlertChannelEmail   AlertNotificationChannel = "email"
	AlertChannelIM      AlertNotificationChannel = "im"
	AlertChannelWebhook AlertNotificationChannel = "webhook"
)

// AlertNotificationChannels 按展示顺序列出全部渠道。
func AlertNotificationChannels() []AlertNotificationChannel {
	return []AlertNotificationChannel{AlertChannelEmail, AlertChannelIM, AlertChannelWebhook}
}

// Valid 判断通知渠道是否属于受支持枚举。
func (c AlertNotificationChannel) Valid() bool {
	for _, candidate := range AlertNotificationChannels() {
		if c == candidate {
			return true
		}
	}
	return false
}

// AlertNotificationChannelLabel 返回通知渠道的中文标签。
func AlertNotificationChannelLabel(c AlertNotificationChannel) string {
	switch c {
	case AlertChannelEmail:
		return "邮件"
	case AlertChannelIM:
		return "IM"
	case AlertChannelWebhook:
		return "Webhook"
	default:
		return "未知渠道"
	}
}

// AlertNotificationState 是通知送达状态。
// not-configured 表示渠道本身没有配置，绝不允许显示成 delivered。
type AlertNotificationState string

const (
	AlertNotificationDelivered     AlertNotificationState = "delivered"
	AlertNotificationFailed        AlertNotificationState = "failed"
	AlertNotificationPending       AlertNotificationState = "pending"
	AlertNotificationNotConfigured AlertNotificationState = "not-configured"
)

// AlertNotificationStates 按送达 → 待发送 → 失败 → 未配置列出全部状态。
func AlertNotificationStates() []AlertNotificationState {
	return []AlertNotificationState{
		AlertNotificationDelivered,
		AlertNotificationPending,
		AlertNotificationFailed,
		AlertNotificationNotConfigured,
	}
}

// Valid 判断通知状态是否属于受支持枚举。
func (s AlertNotificationState) Valid() bool {
	for _, candidate := range AlertNotificationStates() {
		if s == candidate {
			return true
		}
	}
	return false
}

// AlertNotificationStateLabel 返回通知状态的中文标签。
func AlertNotificationStateLabel(s AlertNotificationState) string {
	switch s {
	case AlertNotificationDelivered:
		return "已送达"
	case AlertNotificationPending:
		return "待发送"
	case AlertNotificationFailed:
		return "发送失败"
	case AlertNotificationNotConfigured:
		return "渠道未配置"
	default:
		return "未知状态"
	}
}

// IncidentSeverity 是事故等级。
type IncidentSeverity string

const (
	IncidentSeverityCritical IncidentSeverity = "critical"
	IncidentSeverityMajor    IncidentSeverity = "major"
	IncidentSeverityMinor    IncidentSeverity = "minor"
	IncidentSeverityWarning  IncidentSeverity = "warning"
)

// IncidentSeverities 按严重程度列出全部事故等级。
func IncidentSeverities() []IncidentSeverity {
	return []IncidentSeverity{
		IncidentSeverityCritical,
		IncidentSeverityMajor,
		IncidentSeverityMinor,
		IncidentSeverityWarning,
	}
}

// Valid 判断事故等级是否属于受支持枚举。
func (s IncidentSeverity) Valid() bool {
	for _, candidate := range IncidentSeverities() {
		if s == candidate {
			return true
		}
	}
	return false
}

// IncidentSeverityLabel 返回事故等级的中文标签。
func IncidentSeverityLabel(s IncidentSeverity) string {
	switch s {
	case IncidentSeverityCritical:
		return "严重"
	case IncidentSeverityMajor:
		return "重大"
	case IncidentSeverityMinor:
		return "次要"
	case IncidentSeverityWarning:
		return "提示"
	default:
		return "未知等级"
	}
}

// IncidentStatus 是事故处理状态。resolved 表示已解决。
type IncidentStatus string

const (
	IncidentStatusOpen         IncidentStatus = "open"
	IncidentStatusAcknowledged IncidentStatus = "acknowledged"
	IncidentStatusMitigating   IncidentStatus = "mitigating"
	IncidentStatusResolved     IncidentStatus = "resolved"
)

// IncidentStatuses 按发现 → 已确认 → 处理中 → 已解决列出全部状态。
func IncidentStatuses() []IncidentStatus {
	return []IncidentStatus{
		IncidentStatusOpen,
		IncidentStatusAcknowledged,
		IncidentStatusMitigating,
		IncidentStatusResolved,
	}
}

// Valid 判断事故状态是否属于受支持枚举。
func (s IncidentStatus) Valid() bool {
	for _, candidate := range IncidentStatuses() {
		if s == candidate {
			return true
		}
	}
	return false
}

// IncidentStatusLabel 返回事故状态的中文标签。
func IncidentStatusLabel(s IncidentStatus) string {
	switch s {
	case IncidentStatusOpen:
		return "待处理"
	case IncidentStatusAcknowledged:
		return "已确认"
	case IncidentStatusMitigating:
		return "处理中"
	case IncidentStatusResolved:
		return "已解决"
	default:
		return "未知状态"
	}
}

// IncidentAckStatus 是事故确认（Ack）状态。
type IncidentAckStatus string

const (
	IncidentAckPending      IncidentAckStatus = "pending"
	IncidentAckAcknowledged IncidentAckStatus = "acknowledged"
)

// IncidentAckStatuses 列出全部 Ack 状态。
func IncidentAckStatuses() []IncidentAckStatus {
	return []IncidentAckStatus{IncidentAckPending, IncidentAckAcknowledged}
}

// Valid 判断 Ack 状态是否属于受支持枚举。
func (s IncidentAckStatus) Valid() bool {
	return s == IncidentAckPending || s == IncidentAckAcknowledged
}

// IncidentAckStatusLabel 返回 Ack 状态的中文标签。
func IncidentAckStatusLabel(s IncidentAckStatus) string {
	switch s {
	case IncidentAckAcknowledged:
		return "已 Ack"
	case IncidentAckPending:
		return "待 Ack"
	default:
		return "未知状态"
	}
}

// IncidentTimelineStage 是事故时间线节点：
// 发现 → 告警通知 → Ack → 处理 → 缓解 → 恢复 → 事后复盘。
type IncidentTimelineStage string

const (
	IncidentStageDetected      IncidentTimelineStage = "detected"
	IncidentStageNotified      IncidentTimelineStage = "notified"
	IncidentStageAcknowledged  IncidentTimelineStage = "acknowledged"
	IncidentStageInvestigating IncidentTimelineStage = "investigating"
	IncidentStageMitigated     IncidentTimelineStage = "mitigated"
	IncidentStageRecovered     IncidentTimelineStage = "recovered"
	IncidentStageRetrospective IncidentTimelineStage = "retrospective"
)

// IncidentTimelineStages 按闭环顺序列出全部时间线节点。
func IncidentTimelineStages() []IncidentTimelineStage {
	return []IncidentTimelineStage{
		IncidentStageDetected,
		IncidentStageNotified,
		IncidentStageAcknowledged,
		IncidentStageInvestigating,
		IncidentStageMitigated,
		IncidentStageRecovered,
		IncidentStageRetrospective,
	}
}

// Valid 判断时间线节点是否属于受支持枚举。
func (s IncidentTimelineStage) Valid() bool {
	for _, candidate := range IncidentTimelineStages() {
		if s == candidate {
			return true
		}
	}
	return false
}

// IncidentTimelineStageLabel 返回时间线节点的中文标签。
func IncidentTimelineStageLabel(s IncidentTimelineStage) string {
	switch s {
	case IncidentStageDetected:
		return "发现"
	case IncidentStageNotified:
		return "告警通知"
	case IncidentStageAcknowledged:
		return "Ack"
	case IncidentStageInvestigating:
		return "处理"
	case IncidentStageMitigated:
		return "缓解"
	case IncidentStageRecovered:
		return "恢复"
	case IncidentStageRetrospective:
		return "事后复盘"
	default:
		return "未知节点"
	}
}

// IncidentEvidenceKind 是事故关联证据的对象类型。
type IncidentEvidenceKind string

const (
	IncidentEvidenceDeployment     IncidentEvidenceKind = "deployment"
	IncidentEvidenceSchemaChange   IncidentEvidenceKind = "schema-change"
	IncidentEvidenceCapacityChange IncidentEvidenceKind = "capacity-change"
	IncidentEvidenceSlowQuery      IncidentEvidenceKind = "slow-query"
	IncidentEvidenceFailedRun      IncidentEvidenceKind = "failed-run"
	IncidentEvidenceQuality        IncidentEvidenceKind = "quality-incident"
)

// IncidentEvidenceKinds 按展示顺序列出全部关联证据类型。
func IncidentEvidenceKinds() []IncidentEvidenceKind {
	return []IncidentEvidenceKind{
		IncidentEvidenceDeployment,
		IncidentEvidenceSchemaChange,
		IncidentEvidenceCapacityChange,
		IncidentEvidenceSlowQuery,
		IncidentEvidenceFailedRun,
		IncidentEvidenceQuality,
	}
}

// Valid 判断关联证据类型是否属于受支持枚举。
func (k IncidentEvidenceKind) Valid() bool {
	for _, candidate := range IncidentEvidenceKinds() {
		if k == candidate {
			return true
		}
	}
	return false
}

// IncidentEvidenceKindLabel 返回关联证据类型的中文标签。
func IncidentEvidenceKindLabel(k IncidentEvidenceKind) string {
	switch k {
	case IncidentEvidenceDeployment:
		return "部署"
	case IncidentEvidenceSchemaChange:
		return "Schema 变更"
	case IncidentEvidenceCapacityChange:
		return "容量变更"
	case IncidentEvidenceSlowQuery:
		return "慢查询"
	case IncidentEvidenceFailedRun:
		return "失败运行"
	case IncidentEvidenceQuality:
		return "质量事故"
	default:
		return "未知类型"
	}
}

// IncidentEvidenceConfidence 是关联证据的因果置信度分类。
type IncidentEvidenceConfidence string

const (
	IncidentEvidenceConfirmed IncidentEvidenceConfidence = "confirmed"
	IncidentEvidenceTemporal  IncidentEvidenceConfidence = "temporal"
)

// IncidentEvidenceConfidences 按「已关联证据 → 仅同时段」列出全部置信度。
func IncidentEvidenceConfidences() []IncidentEvidenceConfidence {
	return []IncidentEvidenceConfidence{IncidentEvidenceConfirmed, IncidentEvidenceTemporal}
}

// Valid 判断因果置信度是否属于受支持枚举。
func (c IncidentEvidenceConfidence) Valid() bool {
	return c == IncidentEvidenceConfirmed || c == IncidentEvidenceTemporal
}

// IncidentEvidenceConfidenceLabel 返回因果置信度的中文标签。
func IncidentEvidenceConfidenceLabel(c IncidentEvidenceConfidence) string {
	switch c {
	case IncidentEvidenceConfirmed:
		return IncidentEvidenceConfirmedLabel
	case IncidentEvidenceTemporal:
		return IncidentEvidenceTemporalLabel
	default:
		return "未知置信度"
	}
}

// IncidentEvidenceConfidenceNote 返回因果置信度的固定说明。
func IncidentEvidenceConfidenceNote(c IncidentEvidenceConfidence) string {
	switch c {
	case IncidentEvidenceConfirmed:
		return IncidentConfirmedEvidenceNote
	case IncidentEvidenceTemporal:
		return IncidentTemporalEvidenceNote
	default:
		return "置信度未知：无法判断该关联是否可核对。"
	}
}

// IncidentActionStatus 是后续行动项状态。
type IncidentActionStatus string

const (
	IncidentActionPending    IncidentActionStatus = "pending"
	IncidentActionInProgress IncidentActionStatus = "in-progress"
	IncidentActionDone       IncidentActionStatus = "done"
)

// IncidentActionStatuses 按待办 → 进行中 → 完成列出全部状态。
func IncidentActionStatuses() []IncidentActionStatus {
	return []IncidentActionStatus{IncidentActionPending, IncidentActionInProgress, IncidentActionDone}
}

// Valid 判断行动项状态是否属于受支持枚举。
func (s IncidentActionStatus) Valid() bool {
	for _, candidate := range IncidentActionStatuses() {
		if s == candidate {
			return true
		}
	}
	return false
}

// IncidentActionStatusLabel 返回行动项状态的中文标签。
func IncidentActionStatusLabel(s IncidentActionStatus) string {
	switch s {
	case IncidentActionPending:
		return "待办"
	case IncidentActionInProgress:
		return "进行中"
	case IncidentActionDone:
		return "已完成"
	default:
		return "未知状态"
	}
}

// IncidentMTTRState 是 MTTR 的计算状态。
type IncidentMTTRState string

const (
	IncidentMTTRCalculated  IncidentMTTRState = "calculated"
	IncidentMTTRNotResolved IncidentMTTRState = "not-resolved"
	IncidentMTTRInvalid     IncidentMTTRState = "invalid"
)

// Valid 判断 MTTR 状态是否属于受支持枚举。
func (s IncidentMTTRState) Valid() bool {
	return s == IncidentMTTRCalculated || s == IncidentMTTRNotResolved || s == IncidentMTTRInvalid
}

// IncidentMTTRStateLabel 返回 MTTR 状态的中文标签。
func IncidentMTTRStateLabel(s IncidentMTTRState) string {
	switch s {
	case IncidentMTTRCalculated:
		return "已计算"
	case IncidentMTTRNotResolved:
		return "未解决"
	case IncidentMTTRInvalid:
		return "时间线异常"
	default:
		return "未知状态"
	}
}

// ---------------------------------------------------------------------------
// SLI 与错误预算
// ---------------------------------------------------------------------------

// ErrorBudgetInput 是错误预算计算的输入，全部字段都由调用方显式给出。
// WindowUnits 是「最近窗口内消耗的预算单位」，不是比例。
type ErrorBudgetInput struct {
	Total            float64
	Consumed         float64
	WindowUnits      float64
	WindowDuration   time.Duration
	PeriodDuration   time.Duration
	MinSamples       int
	AvailableSamples int
	Now              time.Time
}

// ErrorBudget 是错误预算的计算结果与口径证据。
// BurnRate / ExhaustionEta 为空时必须由 ExhaustionNote 与 Note 说明原因，
// 不允许留空当作 0，也不允许让调用方自己猜「为什么没有耗尽时间」。
type ErrorBudget struct {
	State             ErrorBudgetState `json:"state"`
	StateLabel        string           `json:"stateLabel"`
	Total             float64          `json:"total"`
	Consumed          float64          `json:"consumed"`
	Remaining         float64          `json:"remaining"`
	RemainingPercent  *float64         `json:"remainingPercent"`
	BurnRate          *float64         `json:"burnRate"`
	BurnRateWindow    string           `json:"burnRateWindow"`
	BurnRateFormula   string           `json:"burnRateFormula"`
	ExhaustionEta     *time.Time       `json:"exhaustionEta"`
	ExhaustionFormula string           `json:"exhaustionFormula"`
	ExhaustionNote    string           `json:"exhaustionNote"`
	MinSamples        int              `json:"minSamples"`
	AvailableSamples  int              `json:"availableSamples"`
	WindowUnits       float64          `json:"windowUnits"`
	Note              string           `json:"note"`
	Evidence          EvidenceMeta     `json:"evidence"`
}

// SLIInput 是构造 SLI 的种子。Formula / Source / Window / Exclusions 是四个必填要素。
type SLIInput struct {
	ID           string
	Name         string
	Formula      string
	Source       string
	Window       string
	Exclusions   string
	Unit         string
	Direction    SLIDirection
	CurrentValue *float64
	Target       *float64
	Budget       ErrorBudgetInput
	Note         string
}

// SLI 是一条服务等级指标及其错误预算。
// Complete=false 时 Status 强制为 not-collected、CurrentValue 为空。
type SLI struct {
	ID              string       `json:"id"`
	Name            string       `json:"name"`
	Formula         string       `json:"formula"`
	Source          string       `json:"source"`
	Window          string       `json:"window"`
	Exclusions      string       `json:"exclusions"`
	Unit            string       `json:"unit"`
	Direction       SLIDirection `json:"direction"`
	DirectionLabel  string       `json:"directionLabel"`
	CurrentValue    *float64     `json:"currentValue"`
	Target          *float64     `json:"target"`
	Status          SLIStatus    `json:"status"`
	StatusLabel     string       `json:"statusLabel"`
	Complete        bool         `json:"complete"`
	MissingElements []string     `json:"missingElements"`
	Budget          ErrorBudget  `json:"errorBudget"`
	Note            string       `json:"note"`
	Evidence        EvidenceMeta `json:"evidence"`
}

// sliElementLabels 是四要素的展示名，顺序固定。
func sliElementLabels() map[string]string {
	return map[string]string{
		"formula":    "公式",
		"source":     "数据来源",
		"window":     "统计窗口",
		"exclusions": "排除条件",
	}
}

// SLIMissingElementLabels 把缺项 key 转成可读中文，顺序固定。
func SLIMissingElementLabels(missing []string) []string {
	labels := sliElementLabels()
	order := []string{"formula", "source", "window", "exclusions"}
	out := make([]string, 0, len(missing))
	for _, key := range order {
		for _, candidate := range missing {
			if candidate == key {
				out = append(out, labels[key])
			}
		}
	}
	return out
}

// BuildSLI 构造一条 SLI，并强制四要素校验与状态降级。
//
// 降级路径：任一要素为空 → status=not-collected、complete=false、currentValue=nil、
// errorBudget.state=not-collected，Note 写清缺了哪几项。
// 计算路径：先比较当前值与目标判断是否违约，再看错误预算是否紧张（剩余 < 25%
// 或 burn rate > 1 或已耗尽），否则为达标。
func BuildSLI(input SLIInput, now time.Time) SLI {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	direction := input.Direction
	if !direction.Valid() {
		direction = SLIDirectionHigher
	}
	sli := SLI{
		ID:             strings.TrimSpace(input.ID),
		Name:           strings.TrimSpace(input.Name),
		Formula:        strings.TrimSpace(input.Formula),
		Source:         strings.TrimSpace(input.Source),
		Window:         strings.TrimSpace(input.Window),
		Exclusions:     strings.TrimSpace(input.Exclusions),
		Unit:           strings.TrimSpace(input.Unit),
		Direction:      direction,
		DirectionLabel: SLIDirectionLabel(direction),
		Target:         cloneFloatPtr(input.Target),
		Evidence:       demoIncidentEvidence("SLI · " + strings.TrimSpace(input.Name) + " · " + strings.TrimSpace(input.Window)),
	}
	missing := make([]string, 0, 4)
	if sli.Formula == "" {
		missing = append(missing, "formula")
	}
	if sli.Source == "" {
		missing = append(missing, "source")
	}
	if sli.Window == "" {
		missing = append(missing, "window")
	}
	if sli.Exclusions == "" {
		missing = append(missing, "exclusions")
	}
	sli.MissingElements = missing
	if len(missing) > 0 {
		sli.Complete = false
		sli.Status = SLIStatusNotCollected
		sli.StatusLabel = SLIStatusLabel(SLIStatusNotCollected)
		sli.CurrentValue = nil
		sli.Budget = ErrorBudget{
			State:             ErrorBudgetNotCollected,
			StateLabel:        ErrorBudgetStateLabel(ErrorBudgetNotCollected),
			BurnRateWindow:    "未定义",
			BurnRateFormula:   ErrorBudgetBurnRateFormula,
			ExhaustionFormula: ErrorBudgetExhaustionFormula,
			ExhaustionNote:    "SLI 定义不完整：没有任何错误预算计算，因此预计耗尽时间为空。",
			MinSamples:        ErrorBudgetDefaultMinSamples,
			Note:              "SLI 定义不完整：没有公式、来源、窗口与排除条件就无法解释数值来源，因此不展示当前值，也不计算错误预算。",
			Evidence:          demoIncidentEvidence("错误预算 · " + sli.Name + " · SLI 定义不完整"),
		}
		labels := strings.Join(SLIMissingElementLabels(missing), "、")
		sli.Note = strings.TrimSpace(input.Note)
		if sli.Note != "" {
			sli.Note += " "
		}
		sli.Note += "缺少" + labels + "；补齐四要素前该 SLI 一律按未采集展示（" + SLIElementsNote + "）。"
		return sli
	}
	sli.Complete = true
	sli.CurrentValue = cloneFloatPtr(input.CurrentValue)
	budgetInput := input.Budget
	if budgetInput.Now.IsZero() {
		budgetInput.Now = now
	}
	sli.Budget = ComputeErrorBudget(budgetInput)
	sli.Status = sliStatusFor(direction, sli.CurrentValue, sli.Target, sli.Budget)
	sli.StatusLabel = SLIStatusLabel(sli.Status)
	sli.Note = strings.TrimSpace(input.Note)
	return sli
}

// sliStatusFor 由当前值、目标值与错误预算推导达标状态，纯函数。
func sliStatusFor(direction SLIDirection, current, target *float64, budget ErrorBudget) SLIStatus {
	if current == nil || target == nil {
		return SLIStatusNotCollected
	}
	breached := false
	switch direction {
	case SLIDirectionLower:
		breached = *current > *target
	default:
		breached = *current < *target
	}
	if breached {
		return SLIStatusBreached
	}
	if budget.State == ErrorBudgetExhausted {
		return SLIStatusAtRisk
	}
	if budget.RemainingPercent != nil && *budget.RemainingPercent < SLIAtRiskBudgetPercent {
		return SLIStatusAtRisk
	}
	if budget.BurnRate != nil && *budget.BurnRate > 1 {
		return SLIStatusAtRisk
	}
	return SLIStatusMet
}

// ComputeErrorBudget 由预算总额、已消耗与最近窗口消耗计算 burn rate 与预计耗尽时间，纯函数。
//
// 降级路径：
//  1. total ≤ 0 → not-collected（预算总额未定义）；
//  2. 已消耗 ≥ 总额 → exhausted（已耗尽，不给出预计耗尽时间）；
//  3. 可用采样少于 minSamples → insufficient-samples（不给 burn rate 与耗尽时间）；
//  4. 最近窗口消耗为 0 → 已计算、burnRate=0、不给出耗尽时间并说明无燃尽风险；
//  5. burnRate ≤ 1 → 已计算但视为可持续速度，不给出耗尽时间并说明原因；
//  6. 其余情况给出线性外推的预计耗尽时间。
func ComputeErrorBudget(input ErrorBudgetInput) ErrorBudget {
	now := input.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	minSamples := input.MinSamples
	if minSamples <= 0 {
		minSamples = ErrorBudgetDefaultMinSamples
	}
	budget := ErrorBudget{
		State:             ErrorBudgetNotCollected,
		StateLabel:        ErrorBudgetStateLabel(ErrorBudgetNotCollected),
		Total:             input.Total,
		Consumed:          input.Consumed,
		BurnRateWindow:    errorBudgetWindowLabel(input),
		BurnRateFormula:   ErrorBudgetBurnRateFormula,
		ExhaustionFormula: ErrorBudgetExhaustionFormula,
		ExhaustionNote:    "错误预算总额未定义（total ≤ 0）：不给出预计耗尽时间。",
		MinSamples:        minSamples,
		AvailableSamples:  input.AvailableSamples,
		WindowUnits:       input.WindowUnits,
		Evidence:          demoIncidentEvidence("错误预算 · " + errorBudgetWindowLabel(input)),
	}
	if input.Total <= 0 {
		budget.Note = "错误预算总额未定义（total ≤ 0）：无法计算剩余比例、burn rate 或预计耗尽时间。"
		return budget
	}
	remaining := input.Total - input.Consumed
	if remaining < 0 {
		remaining = 0
	}
	budget.Remaining = remaining
	percent := math.Round(remaining/input.Total*1000) / 10
	budget.RemainingPercent = &percent

	samplesOK := input.AvailableSamples >= minSamples
	burnRate := (*float64)(nil)
	if samplesOK && input.WindowDuration > 0 && input.PeriodDuration > 0 {
		windowFraction := input.WindowDuration.Seconds() / input.PeriodDuration.Seconds()
		if expected := input.Total * windowFraction; expected > 0 {
			rate := math.Round(input.WindowUnits/expected*100) / 100
			burnRate = &rate
		}
	}
	budget.BurnRate = burnRate

	if input.Consumed >= input.Total {
		budget.State = ErrorBudgetExhausted
		budget.StateLabel = ErrorBudgetStateLabel(ErrorBudgetExhausted)
		budget.ExhaustionNote = "错误预算已经耗尽，因此不给出预计耗尽时间；需要等统计周期滚动或重新评估 SLO 目标。"
		if burnRate != nil {
			budget.Note = fmt.Sprintf("错误预算已耗尽：已消耗 %.1f / %.1f，剩余 0%%；最近窗口仍以 %.2f 的 burn rate 消耗。", input.Consumed, input.Total, *burnRate)
		} else {
			budget.Note = fmt.Sprintf("错误预算已耗尽：已消耗 %.1f / %.1f，剩余 0%%；可用采样 %d 个少于所需 %d 个，未计算 burn rate。", input.Consumed, input.Total, input.AvailableSamples, minSamples)
		}
		return budget
	}
	if !samplesOK {
		budget.State = ErrorBudgetInsufficientSample
		budget.StateLabel = ErrorBudgetStateLabel(ErrorBudgetInsufficientSample)
		budget.ExhaustionNote = "样本不足，不给出预计耗尽时间：缺少采样时任何外推都是猜测。"
		budget.Note = fmt.Sprintf("最近窗口只有 %d 个可用采样，少于所需的 %d 个；样本不足，不计算 burn rate 与预计耗尽时间。", input.AvailableSamples, minSamples)
		return budget
	}
	if burnRate == nil {
		budget.ExhaustionNote = "缺少窗口时长或统计周期：无法计算 burn rate，也不给出预计耗尽时间。"
		budget.Note = "缺少窗口时长或统计周期：无法计算 burn rate，也不给出预计耗尽时间。"
		return budget
	}
	budget.State = ErrorBudgetCalculated
	budget.StateLabel = ErrorBudgetStateLabel(ErrorBudgetCalculated)
	if input.WindowUnits <= 0 {
		budget.ExhaustionNote = "最近窗口没有消耗错误预算（0 单位），burn rate 为 0：不存在燃尽风险，因此预计耗尽时间为空。"
		budget.Note = fmt.Sprintf("最近窗口没有消耗错误预算（0 单位），burn rate 为 0；按当前速度不存在燃尽风险，因此不给出预计耗尽时间。剩余 %.1f%%。", percent)
		return budget
	}
	if *burnRate <= 1 {
		budget.ExhaustionNote = fmt.Sprintf("burn rate 为 %.2f（≤ 1）：按最近窗口速度在统计周期内不会耗尽错误预算，因此预计耗尽时间为空。", *burnRate)
		budget.Note = fmt.Sprintf("burn rate 为 %.2f（≤ 1）：按最近窗口速度在统计周期内不会耗尽错误预算，因此不给出预计耗尽时间。剩余 %.1f%%。", *burnRate, percent)
		return budget
	}
	perSecond := input.WindowUnits / input.WindowDuration.Seconds()
	seconds := remaining / perSecond
	if math.IsInf(seconds, 0) || math.IsNaN(seconds) || seconds > float64(10*365*24*3600) {
		budget.ExhaustionNote = "线性外推的耗尽时间超过 10 年：视为没有可执行的燃尽风险，因此预计耗尽时间为空。"
		budget.Note = fmt.Sprintf("burn rate 为 %.2f，但线性外推的耗尽时间超过 10 年，视为没有可执行的燃尽风险，因此不给出预计耗尽时间。剩余 %.1f%%。", *burnRate, percent)
		return budget
	}
	eta := now.Add(time.Duration(seconds * float64(time.Second))).UTC().Truncate(time.Minute)
	budget.ExhaustionEta = &eta
	budget.ExhaustionNote = fmt.Sprintf("按最近窗口速度线性外推：剩余 %.1f 单位 ÷ 每小时消耗 %.2f 单位，得到 %s。", remaining, input.WindowUnits/input.WindowDuration.Hours(), eta.Format("2006-01-02 15:04 MST"))
	budget.Note = fmt.Sprintf("burn rate 为 %.2f（> 1）：错误预算正在超速消耗，预计 %s 耗尽。剩余 %.1f%%。", *burnRate, eta.Format("2006-01-02 15:04"), percent)
	return budget
}

// errorBudgetWindowLabel 返回 burn rate 口径的可读描述。
func errorBudgetWindowLabel(input ErrorBudgetInput) string {
	return fmt.Sprintf("最近 %s 窗口 · 统计周期 %s", incidentDurationLabel(input.WindowDuration), incidentDurationLabel(input.PeriodDuration))
}

// incidentDurationLabel 把时长格式化为可读中文；零值写「未定义」而不是 0。
func incidentDurationLabel(d time.Duration) string {
	switch {
	case d <= 0:
		return "未定义"
	case d%(24*time.Hour) == 0:
		return fmt.Sprintf("%d 天", int64(d/(24*time.Hour)))
	case d%time.Hour == 0:
		return fmt.Sprintf("%d 小时", int64(d/time.Hour))
	case d%time.Minute == 0:
		return fmt.Sprintf("%d 分钟", int64(d/time.Minute))
	default:
		return d.String()
	}
}

// ---------------------------------------------------------------------------
// 告警规则与通知
// ---------------------------------------------------------------------------

// AlertSuppression 描述一条抑制关系：抑制方、被抑制方与原因。
type AlertSuppression struct {
	RuleID   string `json:"ruleId"`
	RuleName string `json:"ruleName"`
	Reason   string `json:"reason"`
}

// AlertNotification 是一条通知投递记录。
// ChannelConfigured=false 时 State 必须是 not-configured，且不允许出现送达时间。
type AlertNotification struct {
	ID                string                   `json:"id"`
	Channel           AlertNotificationChannel `json:"channel"`
	ChannelLabel      string                   `json:"channelLabel"`
	ChannelConfigured bool                     `json:"channelConfigured"`
	Target            string                   `json:"target,omitempty"`
	State             AlertNotificationState   `json:"state"`
	StateLabel        string                   `json:"stateLabel"`
	DeliveredAt       *time.Time               `json:"deliveredAt"`
	Attempts          int                      `json:"attempts"`
	FailureReason     string                   `json:"failureReason,omitempty"`
	Note              string                   `json:"note"`
	Evidence          EvidenceMeta             `json:"evidence"`
}

// AlertRule 是一条告警规则及其抑制关系与通知结果。
type AlertRule struct {
	ID            string              `json:"id"`
	Name          string              `json:"name"`
	Condition     string              `json:"condition"`
	Threshold     string              `json:"threshold"`
	For           string              `json:"for"`
	ForSeconds    int                 `json:"forSeconds"`
	Severity      AlertSeverity       `json:"severity"`
	SeverityLabel string              `json:"severityLabel"`
	Status        AlertStatus         `json:"status"`
	StatusLabel   string              `json:"statusLabel"`
	GroupingKeys  []string            `json:"groupingKeys"`
	SilencedBy    []AlertSuppression  `json:"silencedBy"`
	Suppresses    []AlertSuppression  `json:"suppresses"`
	LastFiredAt   *time.Time          `json:"lastFiredAt"`
	PendingSince  *time.Time          `json:"pendingSince"`
	SLIIDs        []string            `json:"sliIds"`
	Notifications []AlertNotification `json:"notifications"`
	Note          string              `json:"note"`
	Evidence      EvidenceMeta        `json:"evidence"`
}

// ValidAlertNotification 校验一条通知记录的自洽性。
//
// 硬约束：
//   - 渠道未配置 → state 必须是 not-configured，且不能有送达时间或发送尝试；
//   - 渠道已配置 → state 不能是 not-configured；
//   - delivered 必须有送达时间；failed 必须有失败原因。
func ValidAlertNotification(notification AlertNotification) error {
	label := notification.ID
	if strings.TrimSpace(label) == "" {
		label = string(notification.Channel)
	}
	if !notification.Channel.Valid() {
		return fmt.Errorf("通知 %s 的渠道 %q 不受支持", label, notification.Channel)
	}
	if !notification.State.Valid() {
		return fmt.Errorf("通知 %s 的状态 %q 不受支持", label, notification.State)
	}
	if !notification.ChannelConfigured {
		if notification.State != AlertNotificationNotConfigured {
			return fmt.Errorf("通知 %s 的渠道未配置，状态必须是 not-configured，不能是 %q", label, notification.State)
		}
		if notification.DeliveredAt != nil {
			return fmt.Errorf("通知 %s 的渠道未配置，不能声明送达时间", label)
		}
		if notification.Attempts > 0 {
			return fmt.Errorf("通知 %s 的渠道未配置，不能声明发送尝试次数", label)
		}
		return nil
	}
	if notification.State == AlertNotificationNotConfigured {
		return fmt.Errorf("通知 %s 的渠道已配置，状态不能是 not-configured", label)
	}
	if notification.State == AlertNotificationDelivered && notification.DeliveredAt == nil {
		return fmt.Errorf("通知 %s 的状态是 delivered，必须给出送达时间", label)
	}
	if notification.State == AlertNotificationFailed {
		if notification.DeliveredAt != nil {
			return fmt.Errorf("通知 %s 的状态是 failed，不能同时声明送达时间", label)
		}
		if strings.TrimSpace(notification.FailureReason) == "" {
			return fmt.Errorf("通知 %s 的状态是 failed，必须给出失败原因", label)
		}
	}
	return nil
}

// NormalizeAlertNotifications 校正通知状态的展示字段，并保证未配置渠道不会被显示成已送达。
// 它只做保守修正（未配置 → not-configured、非 delivered 清空送达时间、补齐标签），
// 不改变已配置渠道的既有状态语义。
func NormalizeAlertNotifications(items []AlertNotification) []AlertNotification {
	out := make([]AlertNotification, len(items))
	for index, item := range items {
		normalized := item
		normalized.ChannelLabel = AlertNotificationChannelLabel(item.Channel)
		if !item.ChannelConfigured {
			normalized.State = AlertNotificationNotConfigured
			normalized.DeliveredAt = nil
			normalized.Attempts = 0
			if strings.TrimSpace(normalized.Note) == "" {
				normalized.Note = "渠道未配置：控制面没有登记该渠道的接收方或 Webhook，因此这条通知从未发送，也不可能已送达。"
			}
		}
		normalized.StateLabel = AlertNotificationStateLabel(normalized.State)
		if normalized.State != AlertNotificationDelivered {
			normalized.DeliveredAt = nil
		}
		out[index] = normalized
	}
	return out
}

// ValidAlertRule 校验一条告警规则的自洽性。
//
// 要求：名称、条件、阈值、持续时间、严重级别、状态都必须有效；
// 每条通知必须自洽（见 ValidAlertNotification）；silenced 状态必须给出抑制来源与原因。
func ValidAlertRule(rule AlertRule) error {
	if strings.TrimSpace(rule.ID) == "" || strings.TrimSpace(rule.Name) == "" {
		return errors.New("告警规则必须有 id 与 name")
	}
	if strings.TrimSpace(rule.Condition) == "" || strings.TrimSpace(rule.Threshold) == "" {
		return fmt.Errorf("告警规则 %q 缺少条件表达式或阈值", rule.ID)
	}
	if strings.TrimSpace(rule.For) == "" || rule.ForSeconds <= 0 {
		return fmt.Errorf("告警规则 %q 缺少持续时间（for）", rule.ID)
	}
	if !rule.Severity.Valid() {
		return fmt.Errorf("告警规则 %q 的严重级别 %q 不受支持", rule.ID, rule.Severity)
	}
	if !rule.Status.Valid() {
		return fmt.Errorf("告警规则 %q 的状态 %q 不受支持", rule.ID, rule.Status)
	}
	if rule.Status == AlertStatusSilenced {
		if len(rule.SilencedBy) == 0 {
			return fmt.Errorf("告警规则 %q 处于 silenced 状态，必须给出抑制来源", rule.ID)
		}
		for _, suppression := range rule.SilencedBy {
			if strings.TrimSpace(suppression.Reason) == "" {
				return fmt.Errorf("告警规则 %q 的抑制关系缺少原因", rule.ID)
			}
		}
	}
	for _, suppression := range rule.Suppresses {
		if strings.TrimSpace(suppression.RuleName) == "" || strings.TrimSpace(suppression.Reason) == "" {
			return fmt.Errorf("告警规则 %q 的抑制目标缺少规则名或原因", rule.ID)
		}
	}
	if rule.Status == AlertStatusFiring && rule.LastFiredAt == nil {
		return fmt.Errorf("告警规则 %q 处于 firing 状态，必须给出最近触发时间", rule.ID)
	}
	for _, notification := range rule.Notifications {
		if err := ValidAlertNotification(notification); err != nil {
			return fmt.Errorf("告警规则 %q：%w", rule.ID, err)
		}
	}
	return nil
}

// AlertNotificationSummary 汇总一条规则的通知送达情况，供列表与提示使用。
type AlertNotificationSummary struct {
	Total         int  `json:"total"`
	Delivered     int  `json:"delivered"`
	Failed        int  `json:"failed"`
	Pending       int  `json:"pending"`
	NotConfigured int  `json:"notConfigured"`
	HasFailure    bool `json:"hasFailure"`
}

// SummarizeAlertNotifications 统计通知状态，纯函数。
func SummarizeAlertNotifications(items []AlertNotification) AlertNotificationSummary {
	summary := AlertNotificationSummary{Total: len(items)}
	for _, item := range items {
		switch item.State {
		case AlertNotificationDelivered:
			summary.Delivered++
		case AlertNotificationFailed:
			summary.Failed++
		case AlertNotificationPending:
			summary.Pending++
		case AlertNotificationNotConfigured:
			summary.NotConfigured++
		}
	}
	summary.HasFailure = summary.Failed > 0
	return summary
}

// ---------------------------------------------------------------------------
// 事故
// ---------------------------------------------------------------------------

// IncidentAck 是事故确认信息。Ack 只存在于本地控制面。
type IncidentAck struct {
	Status       IncidentAckStatus `json:"status"`
	StatusLabel  string            `json:"statusLabel"`
	Acknowledged bool              `json:"acknowledged"`
	By           string            `json:"by"`
	At           *time.Time        `json:"at"`
	Note         string            `json:"note,omitempty"`
	LocalOnly    bool              `json:"localOnly"`
	SyncNote     string            `json:"syncNote"`
}

// IncidentTimelineEvent 是时间线节点。At 为空表示该节点尚未发生。
type IncidentTimelineEvent struct {
	Stage     IncidentTimelineStage `json:"stage"`
	Label     string                `json:"label"`
	At        *time.Time            `json:"at"`
	Actor     string                `json:"actor"`
	Detail    string                `json:"detail"`
	Completed bool                  `json:"completed"`
	Evidence  EvidenceMeta          `json:"evidence"`
}

// IncidentImpactedAsset 是受影响资产引用（名称取自演示目录）。
type IncidentImpactedAsset struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Note      string `json:"note"`
}

// IncidentImpactedProduct 是受影响数据产品引用。
type IncidentImpactedProduct struct {
	ID           string `json:"id"`
	BusinessName string `json:"businessName"`
	Owner        string `json:"owner"`
	Reason       string `json:"reason"`
}

// IncidentImpactedConsumer 是受影响消费者（仪表盘、任务、模型等）。
type IncidentImpactedConsumer struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Impact string `json:"impact"`
}

// IncidentImpact 是影响面。消费者数量必须与列表一致，不做估算放大。
type IncidentImpact struct {
	Assets        []IncidentImpactedAsset    `json:"assets"`
	DataProducts  []IncidentImpactedProduct  `json:"dataProducts"`
	Consumers     []IncidentImpactedConsumer `json:"consumers"`
	AssetCount    int                        `json:"assetCount"`
	ProductCount  int                        `json:"productCount"`
	ConsumerCount int                        `json:"consumerCount"`
	Note          string                     `json:"note"`
	Evidence      EvidenceMeta               `json:"evidence"`
}

// IncidentEvidenceLink 是一条关联证据。
// Confidence=confirmed 表示对象级引用可核对；temporal 表示只有时间窗口重合。
type IncidentEvidenceLink struct {
	ID              string                     `json:"id"`
	Kind            IncidentEvidenceKind       `json:"kind"`
	KindLabel       string                     `json:"kindLabel"`
	RefID           string                     `json:"refId"`
	Title           string                     `json:"title"`
	Detail          string                     `json:"detail"`
	At              *time.Time                 `json:"at"`
	Confidence      IncidentEvidenceConfidence `json:"confidence"`
	ConfidenceLabel string                     `json:"confidenceLabel"`
	ConfidenceNote  string                     `json:"confidenceNote"`
	Evidence        EvidenceMeta               `json:"evidence"`
}

// IncidentEvidenceGroup 是按因果置信度分组的关联证据。
type IncidentEvidenceGroup struct {
	Confidence      IncidentEvidenceConfidence `json:"confidence"`
	ConfidenceLabel string                     `json:"confidenceLabel"`
	ConfidenceNote  string                     `json:"confidenceNote"`
	Count           int                        `json:"count"`
	Items           []IncidentEvidenceLink     `json:"items"`
}

// IncidentRunbookStep 是 Runbook 的一个步骤。Executed 恒为 false。
type IncidentRunbookStep struct {
	Order    int    `json:"order"`
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	Executed bool   `json:"executed"`
	Note     string `json:"note"`
}

// IncidentRunbook 是 Runbook 链接与步骤清单，不提供一键执行。
type IncidentRunbook struct {
	ID       string                `json:"id"`
	Title    string                `json:"title"`
	URL      string                `json:"url"`
	Steps    []IncidentRunbookStep `json:"steps"`
	Executed bool                  `json:"executed"`
	Note     string                `json:"note"`
	Evidence EvidenceMeta          `json:"evidence"`
}

// IncidentActionItem 是一条后续行动项。Executed 恒为 false：本步骤不执行任何动作。
type IncidentActionItem struct {
	ID          string               `json:"id"`
	Description string               `json:"description"`
	Owner       string               `json:"owner"`
	DueAt       *time.Time           `json:"dueAt"`
	Status      IncidentActionStatus `json:"status"`
	StatusLabel string               `json:"statusLabel"`
	Executed    bool                 `json:"executed"`
	Note        string               `json:"note"`
}

// IncidentRecurrence 是同类事故复发统计。
type IncidentRecurrence struct {
	Count          int          `json:"count"`
	LastOccurredAt *time.Time   `json:"lastOccurredAt"`
	Window         string       `json:"window"`
	Note           string       `json:"note"`
	Evidence       EvidenceMeta `json:"evidence"`
}

// IncidentMTTR 是 MTTR 结果。Seconds 为空表示未解决或时间线异常。
type IncidentMTTR struct {
	State      IncidentMTTRState `json:"state"`
	StateLabel string            `json:"stateLabel"`
	Seconds    *int64            `json:"seconds"`
	Display    string            `json:"display"`
	Formula    string            `json:"formula"`
	Note       string            `json:"note"`
	Evidence   EvidenceMeta      `json:"evidence"`
}

// IncidentSummary 是事故列表行，也是 Ack 接口的返回载荷。
// LocalOnly / ExecutionNote 只在通过本地 Ack 登记后为 true / 非空。
type IncidentSummary struct {
	ID                     string           `json:"id"`
	Title                  string           `json:"title"`
	Severity               IncidentSeverity `json:"severity"`
	SeverityLabel          string           `json:"severityLabel"`
	Owner                  string           `json:"owner"`
	Status                 IncidentStatus   `json:"status"`
	StatusLabel            string           `json:"statusLabel"`
	Ack                    IncidentAck      `json:"ack"`
	DetectedAt             *time.Time       `json:"detectedAt"`
	ResolvedAt             *time.Time       `json:"resolvedAt"`
	MTTRSeconds            *int64           `json:"mttrSeconds"`
	MTTRDisplay            string           `json:"mttrDisplay"`
	AffectedAssetCount     int              `json:"affectedAssetCount"`
	AffectedProductCount   int              `json:"affectedProductCount"`
	AffectedConsumerCount  int              `json:"affectedConsumerCount"`
	ConfirmedEvidenceCount int              `json:"confirmedEvidenceCount"`
	TemporalEvidenceCount  int              `json:"temporalEvidenceCount"`
	RecurrenceCount        int              `json:"recurrenceCount"`
	LastOccurredAt         *time.Time       `json:"lastOccurredAt"`
	LocalOnly              bool             `json:"localOnly"`
	ExecutionNote          string           `json:"executionNote,omitempty"`
	Note                   string           `json:"note"`
	Evidence               EvidenceMeta     `json:"evidence"`
}

// IncidentDetail 是 GET /api/v1/incidents/{id} 的载荷。
type IncidentDetail struct {
	Incident         IncidentSummary         `json:"incident"`
	Timeline         []IncidentTimelineEvent `json:"timeline"`
	Impact           IncidentImpact          `json:"impact"`
	EvidenceLinks    []IncidentEvidenceLink  `json:"evidenceLinks"`
	EvidenceGroups   []IncidentEvidenceGroup `json:"evidenceGroups"`
	Runbook          IncidentRunbook         `json:"runbook"`
	RootCause        string                  `json:"rootCause"`
	ActionItems      []IncidentActionItem    `json:"actionItems"`
	Recurrence       IncidentRecurrence      `json:"recurrence"`
	MTTR             IncidentMTTR            `json:"mttr"`
	AckBoundary      string                  `json:"ackBoundary"`
	ActionBoundary   string                  `json:"actionBoundary"`
	EvidenceBoundary string                  `json:"evidenceBoundary"`
	Note             string                  `json:"note"`
	Evidence         EvidenceMeta            `json:"evidence"`
}

// Incident 是服务端内部的完整事故模型；接口按摘要 / 详情拆分返回。
type Incident struct {
	ID          string
	Title       string
	Severity    IncidentSeverity
	Owner       string
	Status      IncidentStatus
	Ack         IncidentAck
	DetectedAt  *time.Time
	ResolvedAt  *time.Time
	Timeline    []IncidentTimelineEvent
	Impact      IncidentImpact
	Links       []IncidentEvidenceLink
	Runbook     IncidentRunbook
	RootCause   string
	ActionItems []IncidentActionItem
	Recurrence  IncidentRecurrence
	Note        string
	Evidence    EvidenceMeta
}

// IncidentAckInput 是 POST /api/v1/incidents/{id}/ack 的请求体。
// 不包含 status / localOnly / synced：这些字段由服务端固定，客户端提交会因未知字段被拒绝。
type IncidentAckInput struct {
	By   string `json:"by"`
	Note string `json:"note"`
}

// IncidentQuery 是事故列表的过滤条件。
type IncidentQuery struct {
	Status   IncidentStatus
	Severity IncidentSeverity
	Limit    int
}

// incidentResponders 是允许登记 Ack 的演示操作人白名单（姓名 → 角色）。
// 不在白名单中的 by 一律按非法参数拒绝，避免把匿名或未知身份写进时间线。
var incidentResponders = map[string]string{
	"李明": "交易数据域负责人",
	"陈然": "用户增长域负责人",
	"周航": "供应链域负责人",
	"何清": "财务数据域负责人",
	"沈悦": "客户数据域负责人",
	"林可": "财务域数据管家",
	"秦溯": "平台 SRE 值班",
}

// IncidentResponders 按固定顺序返回允许登记 Ack 的操作人。
func IncidentResponders() []string {
	return []string{"李明", "陈然", "周航", "何清", "沈悦", "林可", "秦溯"}
}

// IncidentResponderRole 返回操作人角色；未知操作人返回空字符串。
func IncidentResponderRole(name string) string {
	return incidentResponders[strings.TrimSpace(name)]
}

// IncidentMTTRDisplay 返回列表中的 MTTR 展示文案。
func IncidentMTTRDisplay(status IncidentStatus, mttr IncidentMTTR) string {
	if status == IncidentStatusResolved && mttr.State == IncidentMTTRCalculated && mttr.Seconds != nil {
		return FormatMTTRSeconds(*mttr.Seconds)
	}
	if status == IncidentStatusResolved && mttr.State == IncidentMTTRInvalid {
		return "时间线异常"
	}
	return "未解决"
}

// FormatMTTRSeconds 把秒数格式化为「1 小时 20 分钟」这类可读文案。
// 负数与零值分别返回「时间线异常」与「小于 1 秒」，避免把 0 当成已恢复。
func FormatMTTRSeconds(seconds int64) string {
	if seconds < 0 {
		return "时间线异常"
	}
	if seconds == 0 {
		return "小于 1 秒"
	}
	days := seconds / 86400
	hours := (seconds % 86400) / 3600
	minutes := (seconds % 3600) / 60
	rest := seconds % 60
	parts := make([]string, 0, 4)
	if days > 0 {
		parts = append(parts, fmt.Sprintf("%d 天", days))
	}
	if hours > 0 {
		parts = append(parts, fmt.Sprintf("%d 小时", hours))
	}
	if minutes > 0 {
		parts = append(parts, fmt.Sprintf("%d 分钟", minutes))
	}
	if rest > 0 && days == 0 && hours == 0 {
		parts = append(parts, fmt.Sprintf("%d 秒", rest))
	}
	if len(parts) == 0 {
		return "小于 1 分钟"
	}
	return strings.Join(parts, " ")
}

// ComputeMTTR 计算 MTTR，纯函数：只依赖入参。
//
// 只有 detectedAt 与 resolvedAt 都存在、且 resolvedAt 不早于 detectedAt 时才返回秒数；
// 事故未解决时返回 not-resolved，Seconds 为空，不允许用进行中的时长冒充恢复速度。
func ComputeMTTR(detectedAt, resolvedAt *time.Time) IncidentMTTR {
	mttr := IncidentMTTR{
		State:      IncidentMTTRNotResolved,
		StateLabel: IncidentMTTRStateLabel(IncidentMTTRNotResolved),
		Display:    "未解决",
		Formula:    IncidentMTTRFormula,
		Evidence:   demoIncidentEvidence("MTTR · 事故未解决"),
	}
	if detectedAt == nil {
		mttr.State = IncidentMTTRInvalid
		mttr.StateLabel = IncidentMTTRStateLabel(IncidentMTTRInvalid)
		mttr.Display = "时间线异常"
		mttr.Note = "缺少发现时间：无法计算 MTTR。"
		mttr.Evidence = demoIncidentEvidence("MTTR · 缺少发现时间")
		return mttr
	}
	if resolvedAt == nil {
		mttr.Note = "事故尚未解决：不计算 MTTR，避免用进行中的时长冒充恢复速度。"
		return mttr
	}
	if resolvedAt.Before(*detectedAt) {
		mttr.State = IncidentMTTRInvalid
		mttr.StateLabel = IncidentMTTRStateLabel(IncidentMTTRInvalid)
		mttr.Display = "时间线异常"
		mttr.Note = "解决时间早于发现时间：时间线自相矛盾，拒绝计算 MTTR。"
		mttr.Evidence = demoIncidentEvidence("MTTR · 时间线异常")
		return mttr
	}
	seconds := int64(resolvedAt.Sub(*detectedAt).Round(time.Second) / time.Second)
	mttr.State = IncidentMTTRCalculated
	mttr.StateLabel = IncidentMTTRStateLabel(IncidentMTTRCalculated)
	mttr.Seconds = &seconds
	mttr.Display = FormatMTTRSeconds(seconds)
	mttr.Note = "由发现时间与解决时间直接相减得到；演示数据，不代表真实值班响应速度。"
	mttr.Evidence = demoIncidentEvidence("MTTR · 发现到解决")
	return mttr
}

// GroupIncidentEvidenceLinks 按因果置信度分组，纯函数。
// 两组始终都会返回（已关联证据在前），空组带 count=0，便于前端区分「没有证据」与「未采集」。
func GroupIncidentEvidenceLinks(links []IncidentEvidenceLink) []IncidentEvidenceGroup {
	groups := make([]IncidentEvidenceGroup, 0, len(IncidentEvidenceConfidences()))
	for _, confidence := range IncidentEvidenceConfidences() {
		group := IncidentEvidenceGroup{
			Confidence:      confidence,
			ConfidenceLabel: IncidentEvidenceConfidenceLabel(confidence),
			ConfidenceNote:  IncidentEvidenceConfidenceNote(confidence),
			Items:           make([]IncidentEvidenceLink, 0, 2),
		}
		for _, link := range links {
			if link.Confidence == confidence {
				group.Items = append(group.Items, link)
			}
		}
		group.Count = len(group.Items)
		groups = append(groups, group)
	}
	return groups
}

// CountIncidentEvidenceConfidence 统计指定置信度的关联数量，纯函数。
func CountIncidentEvidenceConfidence(links []IncidentEvidenceLink, confidence IncidentEvidenceConfidence) int {
	count := 0
	for _, link := range links {
		if link.Confidence == confidence {
			count++
		}
	}
	return count
}

// ValidateIncidentAck 校验 Ack 请求体，纯函数。
// 未知操作人、空操作人、超长备注都返回错误（handler 映射为 400）。
func ValidateIncidentAck(input IncidentAckInput) error {
	by := strings.TrimSpace(input.By)
	if by == "" {
		return fmt.Errorf("by 不能为空：Ack 必须写明确认人：%w", ErrIncidentAckInvalid)
	}
	if IncidentResponderRole(by) == "" {
		return fmt.Errorf("未知操作人 %q：单据只能由演示值班名单中的成员 Ack：%w", by, ErrIncidentAckInvalid)
	}
	if runes := []rune(strings.TrimSpace(input.Note)); len(runes) > IncidentMaxAckNoteRunes {
		return fmt.Errorf("note 不能超过 %d 个字符（收到 %d 个）：%w", IncidentMaxAckNoteRunes, len(runes), ErrIncidentAckInvalid)
	}
	return nil
}

// ParseIncidentListQuery 解析事故列表的 status / severity / limit。
func ParseIncidentListQuery(status, severity, limit string) (IncidentQuery, error) {
	query := IncidentQuery{Limit: IncidentDefaultLimit}
	trimmedStatus := strings.TrimSpace(status)
	if trimmedStatus != "" {
		candidate := IncidentStatus(trimmedStatus)
		if !candidate.Valid() {
			return IncidentQuery{}, fmt.Errorf("status 必须是 open、acknowledged、mitigating 或 resolved 之一，收到 %q：%w", status, ErrIncidentQueryInvalid)
		}
		query.Status = candidate
	}
	trimmedSeverity := strings.TrimSpace(severity)
	if trimmedSeverity != "" {
		candidate := IncidentSeverity(trimmedSeverity)
		if !candidate.Valid() {
			return IncidentQuery{}, fmt.Errorf("severity 必须是 critical、major、minor 或 warning 之一，收到 %q：%w", severity, ErrIncidentQueryInvalid)
		}
		query.Severity = candidate
	}
	trimmedLimit := strings.TrimSpace(limit)
	if trimmedLimit != "" {
		parsed, err := strconv.Atoi(trimmedLimit)
		if err != nil || parsed < IncidentMinLimit || parsed > IncidentMaxLimit {
			return IncidentQuery{}, fmt.Errorf("limit 必须是 %d 到 %d 之间的整数，收到 %q：%w", IncidentMinLimit, IncidentMaxLimit, limit, ErrIncidentQueryInvalid)
		}
		query.Limit = parsed
	}
	return query, nil
}

// FilterIncidentSummaries 按状态与级别过滤并截断，纯函数；结果按发现时间从新到旧稳定排序。
func FilterIncidentSummaries(items []IncidentSummary, query IncidentQuery) []IncidentSummary {
	limit := query.Limit
	if limit <= 0 {
		limit = IncidentDefaultLimit
	}
	if limit > IncidentMaxLimit {
		limit = IncidentMaxLimit
	}
	filtered := make([]IncidentSummary, 0, len(items))
	for _, item := range items {
		if query.Status != "" && item.Status != query.Status {
			continue
		}
		if query.Severity != "" && item.Severity != query.Severity {
			continue
		}
		filtered = append(filtered, item)
	}
	sort.SliceStable(filtered, func(first, second int) bool {
		left, right := filtered[first].DetectedAt, filtered[second].DetectedAt
		switch {
		case left == nil && right == nil:
			return filtered[first].ID < filtered[second].ID
		case left == nil:
			return false
		case right == nil:
			return true
		default:
			return left.After(*right)
		}
	})
	if len(filtered) > limit {
		filtered = filtered[:limit]
	}
	return filtered
}

// ---------------------------------------------------------------------------
// 错误与内部域
// ---------------------------------------------------------------------------

var (
	// ErrSLIUnknown 表示 SLI 不在当前演示域中（本步骤暂不按 ID 查询 SLI，保留给后续步骤）。
	ErrSLIUnknown = errors.New("SLI 不在当前事故演示数据中")
	// ErrAlertUnknown 表示告警规则不在当前演示域中。
	ErrAlertUnknown = errors.New("告警规则不在当前事故演示数据中")
	// ErrIncidentUnknown 表示事故不在当前演示域中（handler 映射为 404）。
	ErrIncidentUnknown = errors.New("事故不在当前事故演示数据中")
	// ErrIncidentQueryInvalid 表示 status / severity / limit 非法（handler 映射为 400）。
	ErrIncidentQueryInvalid = errors.New("事故查询参数无效")
	// ErrIncidentAckInvalid 表示 Ack 请求体非法（handler 映射为 400）。
	ErrIncidentAckInvalid = errors.New("事故 Ack 参数无效")
	// ErrIncidentAlreadyResolved 表示对已解决事故重复 Ack（handler 映射为 400）。
	ErrIncidentAlreadyResolved = errors.New("已解决的事故不能再 Ack")
	// ErrIncidentAlreadyAcknowledged 表示重复 Ack（handler 映射为 400）。
	ErrIncidentAlreadyAcknowledged = errors.New("该事故已经 Ack，重复 Ack 会被拒绝")
)

// incidentDomain 是事故演示域索引：SLI、告警规则、事故与本地 Ack 登记。
type incidentDomain struct {
	slis          []SLI
	slisByID      map[string]*SLI
	alerts        []AlertRule
	alertsByID    map[string]*AlertRule
	incidentOrder []string
	incidents     map[string]*Incident
}

// demoIncidentEvidence 构造事故域统一证据：来源固定为内置事故演示数据，
// 没有真实观测时间，全部标记为估算，并写明保留范围。
func demoIncidentEvidence(window string) EvidenceMeta {
	return DemoEvidence(
		IncidentDemoSource,
		window,
		WithRetention("仅在演示环境有效 · 未连接真实告警系统、On-call 与事故管理平台"),
	)
}

// ---------------------------------------------------------------------------
// 构造辅助
// ---------------------------------------------------------------------------

// demoIncidentEvent 构造一个时间线节点；未发生的节点 At 为空、completed=false。
func demoIncidentEvent(stage IncidentTimelineStage, at *time.Time, actor, detail string, completed bool) IncidentTimelineEvent {
	return IncidentTimelineEvent{
		Stage:     stage,
		Label:     IncidentTimelineStageLabel(stage),
		At:        at,
		Actor:     actor,
		Detail:    detail,
		Completed: completed,
		Evidence:  demoIncidentEvidence("事故时间线 · " + IncidentTimelineStageLabel(stage)),
	}
}

// demoIncidentLink 构造一条关联证据，并固定置信度标签与说明。
func demoIncidentLink(id string, kind IncidentEvidenceKind, refID, title, detail string, at *time.Time, confidence IncidentEvidenceConfidence) IncidentEvidenceLink {
	return IncidentEvidenceLink{
		ID:              id,
		Kind:            kind,
		KindLabel:       IncidentEvidenceKindLabel(kind),
		RefID:           refID,
		Title:           title,
		Detail:          detail,
		At:              at,
		Confidence:      confidence,
		ConfidenceLabel: IncidentEvidenceConfidenceLabel(confidence),
		ConfidenceNote:  IncidentEvidenceConfidenceNote(confidence),
		Evidence:        demoIncidentEvidence("关联证据 · " + IncidentEvidenceKindLabel(kind) + " · " + IncidentEvidenceConfidenceLabel(confidence)),
	}
}

// demoRunbookStep 构造一个 Runbook 步骤；executed 恒为 false。
func demoRunbookStep(order int, title, detail string) IncidentRunbookStep {
	return IncidentRunbookStep{
		Order:    order,
		Title:    title,
		Detail:   detail,
		Executed: false,
		Note:     "仅步骤清单：本步骤不提供一键执行，需要人工在对应系统操作并留下独立证据。",
	}
}

// demoIncidentRunbook 构造一个 Runbook；executed 恒为 false。
func demoIncidentRunbook(id, title, url string, steps []IncidentRunbookStep) IncidentRunbook {
	return IncidentRunbook{
		ID:       id,
		Title:    title,
		URL:      url,
		Steps:    append([]IncidentRunbookStep{}, steps...),
		Executed: false,
		Note:     IncidentRunbookBoundaryNote,
		Evidence: demoIncidentEvidence("Runbook · " + title),
	}
}

// demoIncidentAction 构造一条行动项；executed 恒为 false。
func demoIncidentAction(id, description, owner string, dueAt *time.Time, status IncidentActionStatus, note string) IncidentActionItem {
	return IncidentActionItem{
		ID:          id,
		Description: description,
		Owner:       owner,
		DueAt:       dueAt,
		Status:      status,
		StatusLabel: IncidentActionStatusLabel(status),
		Executed:    false,
		Note:        note,
	}
}

// demoIncidentRecurrence 构造复发统计。
func demoIncidentRecurrence(count int, last *time.Time, window, note string) IncidentRecurrence {
	return IncidentRecurrence{
		Count:          count,
		LastOccurredAt: last,
		Window:         window,
		Note:           note,
		Evidence:       demoIncidentEvidence("复发统计 · " + window),
	}
}

// demoIncidentAck 构造 Ack 信息。已 Ack 的记录一律声明 localOnly=true：
// 演示环境没有连接任何外部告警系统，确认记录只存在于本地控制面。
func demoIncidentAck(status IncidentAckStatus, by string, at *time.Time, note string) IncidentAck {
	ack := IncidentAck{
		Status:       status,
		StatusLabel:  IncidentAckStatusLabel(status),
		Acknowledged: status == IncidentAckAcknowledged,
		By:           strings.TrimSpace(by),
		At:           cloneTimePtr(at),
		Note:         strings.TrimSpace(note),
		SyncNote:     IncidentPendingAckNote,
	}
	if ack.Acknowledged {
		ack.LocalOnly = true
		ack.SyncNote = IncidentAckLocalNote
	}
	if !ack.Acknowledged {
		ack.By = ""
		ack.At = nil
	}
	return ack
}

// demoIncidentNotification 构造一条告警通知记录。
func demoIncidentNotification(id string, channel AlertNotificationChannel, configured bool, target string, state AlertNotificationState, deliveredAt *time.Time, attempts int, failureReason, note string) AlertNotification {
	return AlertNotification{
		ID:                id,
		Channel:           channel,
		ChannelLabel:      AlertNotificationChannelLabel(channel),
		ChannelConfigured: configured,
		Target:            target,
		State:             state,
		StateLabel:        AlertNotificationStateLabel(state),
		DeliveredAt:       deliveredAt,
		Attempts:          attempts,
		FailureReason:     failureReason,
		Note:              note,
		Evidence:          demoIncidentEvidence("告警通知 · " + AlertNotificationChannelLabel(channel) + " · " + AlertNotificationStateLabel(state)),
	}
}

// demoIncidentAsset 从演示目录解析受影响资产；目录中没有该 ID 时返回 false。
func demoIncidentAsset(assets []Asset, id, note string) (IncidentImpactedAsset, bool) {
	for _, asset := range assets {
		if asset.ID != id {
			continue
		}
		return IncidentImpactedAsset{ID: asset.ID, Name: asset.Name, Namespace: asset.Namespace, Note: note}, true
	}
	return IncidentImpactedAsset{}, false
}

// demoIncidentProduct 从演示目录解析受影响数据产品；目录中没有该 ID 时返回 false。
func demoIncidentProduct(products map[string]DataProduct, id, reason string) (IncidentImpactedProduct, bool) {
	product, ok := products[id]
	if !ok {
		return IncidentImpactedProduct{}, false
	}
	return IncidentImpactedProduct{ID: product.ID, BusinessName: product.BusinessName, Owner: product.Owner, Reason: reason}, true
}

// demoQualityIncidentRef 在既有质量事故中按 ID 查找，用于事故域的引用与展示。
func demoQualityIncidentRef(qualities map[string]AssetQuality, id string) (QualityIncident, bool) {
	for _, quality := range qualities {
		for _, incident := range quality.Incidents {
			if incident.ID == id {
				return incident, true
			}
		}
	}
	return QualityIncident{}, false
}

// demoQualityIncidentLinkDetail 复用既有 QualityIncident 的标题、等级与状态，
// 避免在事故域重复定义同一质量事故。
func demoQualityIncidentLinkDetail(qualities map[string]AssetQuality, id string) (string, string) {
	incident, ok := demoQualityIncidentRef(qualities, id)
	if !ok {
		return id, "引用的质量事故不在当前演示质量数据中（未命中 → 只能按引用缺失展示）"
	}
	return fmt.Sprintf("%s（%s · %s）", incident.Title, QualityIncidentSeverityLabel(incident.Severity), QualityIncidentStatusLabel(incident.Status)),
		fmt.Sprintf("引用既有质量事故记录 %s：资产 %s、Owner %s、当前状态 %s；事故域不重复定义该记录，只提供引用与时间线对齐。",
			incident.ID, incident.AssetID, incident.Owner, QualityIncidentStatusLabel(incident.Status))
}

// ---------------------------------------------------------------------------
// 演示数据：SLI
// ---------------------------------------------------------------------------

// demoSLIs 构造 5 条 SLI，覆盖达标、预算紧张（给出预计耗尽时间）、样本不足、
// 定义未采集（缺公式与排除条件）以及未达标：
//   - 交易订单入湖新鲜度：达标，最近窗口零消耗 → burnRate=0 且不给耗尽时间；
//   - 支付清结算成功率：预算紧张，给出预计耗尽时间；
//   - 用户行为流消费延迟：采样不足 → insufficient-samples；
//   - 客户画像查询 P95：缺公式与排除条件 → not-collected，不展示当前值；
//   - 支付清结算延迟 P95：未达标，预算接近耗尽。
func demoSLIs(now time.Time) []SLI {
	window := time.Hour
	period := 28 * 24 * time.Hour
	return []SLI{
		BuildSLI(SLIInput{
			ID:           "sli-orders-ingest-freshness",
			Name:         "交易订单入湖新鲜度",
			Formula:      "5 分钟内可见的订单事件数 ÷ 全部订单事件数（按 2 秒采样求平均）",
			Source:       "Flink 作业指标 event.freshness（演示编排）· Iceberg commit 时间戳",
			Window:       "滚动 28 天 · 1 小时采样窗口",
			Exclusions:   "排除 03:00–04:00 计划维护窗口与手动回填批次",
			Unit:         "%",
			Direction:    SLIDirectionHigher,
			CurrentValue: floatPtr(99.982),
			Target:       floatPtr(99.9),
			Budget: ErrorBudgetInput{
				Total: 100, Consumed: 8.4, WindowUnits: 0,
				WindowDuration: window, PeriodDuration: period,
				MinSamples: 6, AvailableSamples: 168, Now: now,
			},
			Note: "达标。最近 1 小时没有消耗错误预算，因此给出 burnRate=0 且不提供预计耗尽时间（不是「已稳定」的结论）。",
		}, now),
		BuildSLI(SLIInput{
			ID:           "sli-payment-settlement-success",
			Name:         "支付清结算成功率",
			Formula:      "成功入仓的结算记录数 ÷ 全部结算记录数（按 1 小时窗口求平均）",
			Source:       "结算作业明细（演示编排）· payment_wide 写入统计",
			Window:       "滚动 28 天 · 1 小时采样窗口",
			Exclusions:   "排除对账重跑批次与 02:00 结算批的首次失败重试",
			Unit:         "%",
			Direction:    SLIDirectionHigher,
			CurrentValue: floatPtr(99.905),
			Target:       floatPtr(99.9),
			Budget: ErrorBudgetInput{
				Total: 100, Consumed: 87.6, WindowUnits: 0.32,
				WindowDuration: window, PeriodDuration: period,
				MinSamples: 6, AvailableSamples: 60, Now: now,
			},
			Note: "当前值仍高于目标，但错误预算只剩 12.4%，burnRate > 1：按最近窗口速度会提前耗尽，因此状态为预算紧张而不是达标。",
		}, now),
		BuildSLI(SLIInput{
			ID:           "sli-events-consumer-lag",
			Name:         "用户行为流消费延迟",
			Formula:      "sum(flink_taskmanager_job_lag_max) ÷ 活跃分区数（按 1 小时窗口取最大值）",
			Source:       "Flink Kafka consumer lag 指标（演示编排）",
			Window:       "滚动 28 天 · 1 小时采样窗口",
			Exclusions:   "排除 Topic 扩容后的 30 分钟再均衡窗口",
			Unit:         "秒",
			Direction:    SLIDirectionLower,
			CurrentValue: floatPtr(18),
			Target:       floatPtr(30),
			Budget: ErrorBudgetInput{
				Total: 100, Consumed: 2.1, WindowUnits: 0.04,
				WindowDuration: window, PeriodDuration: period,
				MinSamples: 6, AvailableSamples: 3, Now: now,
			},
			Note: "当前延迟低于目标，但最近窗口只有 3 个采样点：样本不足，不做 burn rate 与耗尽时间外推。",
		}, now),
		BuildSLI(SLIInput{
			ID:           "sli-customer-query-latency",
			Name:         "客户画像查询 P95",
			Formula:      "",
			Source:       "StarRocks 查询审计（演示编排）",
			Window:       "滚动 7 天 · 5 分钟采样窗口",
			Exclusions:   "",
			Unit:         "毫秒",
			Direction:    SLIDirectionLower,
			CurrentValue: floatPtr(1240),
			Target:       floatPtr(800),
			Budget:       ErrorBudgetInput{Total: 100, Consumed: 42},
			Note:         "该 SLI 只有标题与目标值：公式和排除条件都没登记，任何人看到 1240ms 都无法复算，因此一律按未采集展示。",
		}, now),
		BuildSLI(SLIInput{
			ID:           "sli-payment-settlement-lag",
			Name:         "支付清结算延迟 P95",
			Formula:      "histogram_quantile(0.95, rate(settlement_lag_seconds_bucket[5m]))",
			Source:       "Prometheus settlement-lag 指标（演示编排）",
			Window:       "滚动 28 天 · 5 分钟采样窗口",
			Exclusions:   "排除月中结算批的批量补数窗口（每月 15 日 22:00–23:00）",
			Unit:         "分钟",
			Direction:    SLIDirectionLower,
			CurrentValue: floatPtr(26),
			Target:       floatPtr(10),
			Budget: ErrorBudgetInput{
				Total: 100, Consumed: 96.8, WindowUnits: 1.1,
				WindowDuration: window, PeriodDuration: period,
				MinSamples: 6, AvailableSamples: 60, Now: now,
			},
			Note: "当前 P95 为 26 分钟，是 10 分钟目标的 2.6 倍：已未达标，且预算只剩 3.2%。",
		}, now),
	}
}

// ---------------------------------------------------------------------------
// 演示数据：告警规则
// ---------------------------------------------------------------------------

// demoAlerts 构造 8 条告警规则，覆盖 firing、silenced（抑制）、pending、
// 通知失败、渠道未配置与已恢复，并至少给出两条抑制关系与其原因。
func demoAlerts(now time.Time) []AlertRule {
	at := func(offset time.Duration) *time.Time { return demoTime(now, offset) }
	rules := []AlertRule{
		{
			ID:           "alert-payment-settlement-lag",
			Name:         "支付清结算延迟 P95 超目标",
			Condition:    "histogram_quantile(0.95, rate(settlement_lag_seconds_bucket[5m])) > 600",
			Threshold:    "600 秒（10 分钟）",
			For:          "5m",
			ForSeconds:   300,
			Severity:     AlertSeverityCritical,
			Status:       AlertStatusFiring,
			GroupingKeys: []string{"domain", "asset", "channel"},
			Suppresses: []AlertSuppression{{
				RuleID:   "alert-payment-settlement-warn",
				RuleName: "支付清结算延迟警告级别",
				Reason:   "同一 SLI 的 warning 规则被 critical 规则抑制，避免同一事故重复通知值班。",
			}},
			LastFiredAt: at(-95 * time.Minute),
			SLIIDs:      []string{"sli-payment-settlement-lag"},
			Notifications: NormalizeAlertNotifications([]AlertNotification{
				demoIncidentNotification("ntf-payment-lag-email", AlertChannelEmail, true, "oncall-finance@lakeview.local", AlertNotificationDelivered, at(-94*time.Minute), 1, "", "值班邮件已送达。"),
				demoIncidentNotification("ntf-payment-lag-im", AlertChannelIM, true, "#oncall-finance", AlertNotificationDelivered, at(-94*time.Minute), 1, "", "IM 值班群已送达。"),
			}),
			Note:     "触发中：延迟 P95 连续 5 分钟超过 10 分钟目标。",
			Evidence: demoIncidentEvidence("告警规则 · 支付清结算延迟 P95 · 触发中"),
		},
		{
			ID:           "alert-orders-ingest-freshness",
			Name:         "交易订单入湖新鲜度低于目标",
			Condition:    "sli_orders_ingest_freshness_ratio < 0.999",
			Threshold:    "< 99.9%",
			For:          "10m",
			ForSeconds:   600,
			Severity:     AlertSeverityWarning,
			Status:       AlertStatusSilenced,
			GroupingKeys: []string{"domain", "asset"},
			SilencedBy: []AlertSuppression{{
				RuleID:   "alert-planned-maintenance-window",
				RuleName: "计划维护窗口静默",
				Reason:   "ORDER_MAINT_20261203 维护窗口内已登记变更单：维护写入延迟属于已知影响，避免误报为故障。",
			}},
			LastFiredAt: at(-3 * time.Hour),
			SLIIDs:      []string{"sli-orders-ingest-freshness"},
			Notifications: NormalizeAlertNotifications([]AlertNotification{
				demoIncidentNotification("ntf-orders-freshness-email", AlertChannelEmail, true, "oncall-trade@lakeview.local", AlertNotificationPending, nil, 0, "", "告警处于 silenced 状态：通知未发送，抑制窗口结束后重新评估。"),
			}),
			Note:     "已抑制：维护窗口静默中，抑制来源与原因必须与告警一起展示。",
			Evidence: demoIncidentEvidence("告警规则 · 交易订单入湖新鲜度 · 已抑制"),
		},
		{
			ID:           "alert-events-checkpoint-failures",
			Name:         "用户行为流 Checkpoint 连续失败",
			Condition:    "increase(flink_checkpoint_failures_total[10m]) >= 2",
			Threshold:    ">= 2 次 / 10 分钟",
			For:          "10m",
			ForSeconds:   600,
			Severity:     AlertSeverityWarning,
			Status:       AlertStatusPending,
			GroupingKeys: []string{"job", "checkpoint"},
			PendingSince: at(-4 * time.Minute),
			SLIIDs:       []string{"sli-events-consumer-lag"},
			Notifications: NormalizeAlertNotifications([]AlertNotification{
				demoIncidentNotification("ntf-events-checkpoint-webhook", AlertChannelWebhook, true, "https://hooks.example.invalid/lakeview-checkpoint", AlertNotificationPending, nil, 0, "", "pending 状态不会发送通知：持续时间 4 分钟，未满足 for=10m。"),
			}),
			Note:     "等待持续：已触发条件但只持续 4 分钟，未达到 for=10m，因此不是 firing。",
			Evidence: demoIncidentEvidence("告警规则 · Checkpoint 连续失败 · 等待持续"),
		},
		{
			ID:           "alert-inventory-spill-pressure",
			Name:         "库存 Warehouse Spill 压力",
			Condition:    "warehouse_spill_bytes_per_second > 268435456",
			Threshold:    "> 256 MiB/s",
			For:          "3m",
			ForSeconds:   180,
			Severity:     AlertSeverityCritical,
			Status:       AlertStatusFiring,
			GroupingKeys: []string{"warehouse", "query_class"},
			LastFiredAt:  at(-38 * time.Minute),
			Notifications: NormalizeAlertNotifications([]AlertNotification{
				demoIncidentNotification("ntf-inventory-spill-webhook", AlertChannelWebhook, true, "https://hooks.example.invalid/lakeview-alerts", AlertNotificationFailed, nil, 3, "Webhook 返回 HTTP 502：目标 https://hooks.example.invalid/lakeview-alerts 在演示环境中不可达。", "3 次发送全部失败：告警仍然 firing，但没有任何外部系统收到通知。"),
			}),
			Note:     "触发中且通知失败：告警状态与送达状态必须分开看。",
			Evidence: demoIncidentEvidence("告警规则 · Spill 压力 · 通知失败"),
		},
		{
			ID:           "alert-customer-ltv-negative",
			Name:         "客户生命周期价值出现负值",
			Condition:    "quality_rule_customer_ltv_non_negative_failed_rows > 0",
			Threshold:    "> 0 行",
			For:          "30m",
			ForSeconds:   1800,
			Severity:     AlertSeverityWarning,
			Status:       AlertStatusFiring,
			GroupingKeys: []string{"asset", "rule"},
			LastFiredAt:  at(-48 * time.Hour),
			Notifications: NormalizeAlertNotifications([]AlertNotification{
				demoIncidentNotification("ntf-customer-ltv-email", AlertChannelEmail, true, "oncall-customer@lakeview.local", AlertNotificationDelivered, at(-48*time.Hour), 1, "", "值班邮件已送达。"),
				demoIncidentNotification("ntf-customer-ltv-im", AlertChannelIM, false, "", AlertNotificationNotConfigured, nil, 0, "", "渠道未配置：控制面没有登记该 IM 接收方，因此这条通知从未发送。"),
			}),
			Note:     "触发中；IM 渠道没有配置，未配置渠道不会被显示成已送达。",
			Evidence: demoIncidentEvidence("告警规则 · 客户 LTV 负值 · 渠道未配置"),
		},
		{
			ID:           "alert-schema-breaking-change",
			Name:         "Schema 破坏性变更已应用",
			Condition:    "schema_compatibility_breaking_changes > 0",
			Threshold:    "> 0 处",
			For:          "1m",
			ForSeconds:   60,
			Severity:     AlertSeverityInfo,
			Status:       AlertStatusResolved,
			GroupingKeys: []string{"asset", "change_request"},
			LastFiredAt:  at(-50 * time.Hour),
			Notifications: NormalizeAlertNotifications([]AlertNotification{
				demoIncidentNotification("ntf-schema-breaking-email", AlertChannelEmail, true, "catalog-owners@lakeview.local", AlertNotificationDelivered, at(-50*time.Hour), 1, "", "变更申请审批后已送达目录 Owner。"),
			}),
			Note:     "已恢复：变更申请已按兼容流程重新审批，当前没有破坏性变更。",
			Evidence: demoIncidentEvidence("告警规则 · Schema 破坏性变更 · 已恢复"),
		},
		{
			ID:           "alert-warehouse-queue-depth",
			Name:         "Warehouse 排队深度过高",
			Condition:    "warehouse_queued_queries > 25",
			Threshold:    "> 25 个排队查询",
			For:          "5m",
			ForSeconds:   300,
			Severity:     AlertSeverityWarning,
			Status:       AlertStatusSilenced,
			GroupingKeys: []string{"warehouse"},
			SilencedBy: []AlertSuppression{{
				RuleID:   "alert-capacity-review-window",
				RuleName: "容量评审窗口静默",
				Reason:   "2026-12-03 14:00 容量评审会已登记复核：评审窗口内的排队属于已知压力，抑制重复通知。",
			}},
			LastFiredAt: at(-6 * time.Hour),
			Notifications: NormalizeAlertNotifications([]AlertNotification{
				demoIncidentNotification("ntf-warehouse-queue-email", AlertChannelEmail, true, "capacity-review@lakeview.local", AlertNotificationPending, nil, 0, "", "告警处于 silenced 状态：通知未发送。"),
			}),
			Note:     "已抑制：容量评审窗口内不再重复通知。",
			Evidence: demoIncidentEvidence("告警规则 · Warehouse 排队深度 · 已抑制"),
		},
		{
			ID:           "alert-quality-payment-duplicates",
			Name:         "支付单号重复导致清结算行重复",
			Condition:    "quality_rule_payment_id_uniqueness_failed_rows > 50",
			Threshold:    "> 50 行",
			For:          "15m",
			ForSeconds:   900,
			Severity:     AlertSeverityCritical,
			Status:       AlertStatusFiring,
			GroupingKeys: []string{"asset", "rule", "owner"},
			Suppresses: []AlertSuppression{{
				RuleID:   "alert-payment-row-count",
				RuleName: "支付表行数异常",
				Reason:   "同源重复写入会同时触发行数异常：critical 质量规则抑制下游行数规则，避免同一根因产生两条告警。",
			}},
			LastFiredAt: at(-90 * time.Minute),
			Notifications: NormalizeAlertNotifications([]AlertNotification{
				demoIncidentNotification("ntf-quality-duplicates-email", AlertChannelEmail, true, "oncall-finance@lakeview.local", AlertNotificationDelivered, at(-90*time.Minute), 1, "", "值班邮件已送达。"),
				demoIncidentNotification("ntf-quality-duplicates-im", AlertChannelIM, true, "#oncall-finance", AlertNotificationPending, nil, 1, "", "第 1 次发送超时，等待重试（演示数据不会真的重试）。"),
			}),
			Note:     "触发中：质量规则连续 3 个窗口失败；IM 通知仍在等待重试。",
			Evidence: demoIncidentEvidence("告警规则 · 支付单号重复 · 触发中"),
		},
	}
	for index := range rules {
		rules[index].SeverityLabel = AlertSeverityLabel(rules[index].Severity)
		rules[index].StatusLabel = AlertStatusLabel(rules[index].Status)
	}
	return rules
}

// ---------------------------------------------------------------------------
// 演示数据：事故
// ---------------------------------------------------------------------------

// demoIncidentSeed 是单起事故的手工编排数据，组装时统一解析目录引用并计算 MTTR。
type demoIncidentSeed struct {
	id         string
	title      string
	severity   IncidentSeverity
	owner      string
	status     IncidentStatus
	ack        IncidentAck
	detectedAt *time.Time
	resolvedAt *time.Time
	timeline   []IncidentTimelineEvent
	assetIDs   []string
	productIDs []string
	consumers  []IncidentImpactedConsumer
	links      []IncidentEvidenceLink
	runbook    IncidentRunbook
	rootCause  string
	actions    []IncidentActionItem
	recurrence IncidentRecurrence
	note       string
}

// buildIncident 把种子组装成完整事故：解析资产 / 数据产品名称、计算影响面计数、
// 生成摘要与详情共用的证据口径。
func buildIncident(seed demoIncidentSeed, assets []Asset, products map[string]DataProduct) *Incident {
	impact := IncidentImpact{
		Assets:       make([]IncidentImpactedAsset, 0, len(seed.assetIDs)),
		DataProducts: make([]IncidentImpactedProduct, 0, len(seed.productIDs)),
		Consumers:    append([]IncidentImpactedConsumer{}, seed.consumers...),
		Note:         "影响面只统计事故记录中登记过的资产、数据产品与消费者；没有登记的对象不估算、不放大。",
		Evidence:     demoIncidentEvidence("影响面 · " + seed.title),
	}
	for _, assetID := range seed.assetIDs {
		if asset, ok := demoIncidentAsset(assets, assetID, "事故期间该资产的读取或写入受影响。"); ok {
			impact.Assets = append(impact.Assets, asset)
			continue
		}
		impact.Assets = append(impact.Assets, IncidentImpactedAsset{
			ID:   assetID,
			Name: assetID,
			Note: "资产不在当前演示目录中：只能按 ID 展示，不能补默认名称。",
		})
	}
	for _, productID := range seed.productIDs {
		if product, ok := demoIncidentProduct(products, productID, "该数据产品在事故窗口内声明受影响。"); ok {
			impact.DataProducts = append(impact.DataProducts, product)
			continue
		}
		impact.DataProducts = append(impact.DataProducts, IncidentImpactedProduct{
			ID:           productID,
			BusinessName: productID,
			Reason:       "数据产品不在当前演示目录中：只能按 ID 展示。",
		})
	}
	impact.AssetCount = len(impact.Assets)
	impact.ProductCount = len(impact.DataProducts)
	impact.ConsumerCount = len(impact.Consumers)
	return &Incident{
		ID:          seed.id,
		Title:       seed.title,
		Severity:    seed.severity,
		Owner:       seed.owner,
		Status:      seed.status,
		Ack:         seed.ack,
		DetectedAt:  cloneTimePtr(seed.detectedAt),
		ResolvedAt:  cloneTimePtr(seed.resolvedAt),
		Timeline:    append([]IncidentTimelineEvent{}, seed.timeline...),
		Impact:      impact,
		Links:       append([]IncidentEvidenceLink{}, seed.links...),
		Runbook:     seed.runbook,
		RootCause:   seed.rootCause,
		ActionItems: append([]IncidentActionItem{}, seed.actions...),
		Recurrence:  seed.recurrence,
		Note:        seed.note,
		Evidence:    demoIncidentEvidence("事故 · " + seed.title + " · " + IncidentStatusLabel(seed.status)),
	}
}

// demoIncidents 构造 6 起事故，覆盖 open（未 Ack）、acknowledged、mitigating、
// resolved（MTTR 可算）与 resolved（复发次数 > 1），并分别关联部署、Schema 变更、
// 容量变更、慢查询、失败运行与既有质量事故（含「仅同时段、未证实因果」标注）。
func demoIncidents(assets []Asset, products map[string]DataProduct, qualities map[string]AssetQuality, now time.Time) *incidentDomain {
	at := func(offset time.Duration) *time.Time { return demoTime(now, offset) }
	paymentOwner := "林可（财务域数据管家）"
	tradeOwner := "李明（交易数据域负责人）"
	growthOwner := "陈然（用户增长域负责人）"
	supplyOwner := "周航（供应链域负责人）"
	customerOwner := "沈悦（客户数据域负责人）"

	// 质量事故引用：直接读取步骤 06 的演示质量事故，不在此处重复定义。
	duplicateTitle, duplicateDetail := demoQualityIncidentLinkDetail(qualities, "qi-payment-duplicate-ids")
	negativeLtvTitle, negativeLtvDetail := demoQualityIncidentLinkDetail(qualities, "qi-customer-negative-ltv")

	seeds := []demoIncidentSeed{
		{
			id: "inc-payment-settlement-lag", title: "支付清结算延迟 P95 突破 10 分钟目标",
			severity: IncidentSeverityCritical, owner: paymentOwner, status: IncidentStatusOpen,
			ack:        demoIncidentAck(IncidentAckPending, "", nil, ""),
			detectedAt: at(-95 * time.Minute),
			timeline: []IncidentTimelineEvent{
				demoIncidentEvent(IncidentStageDetected, at(-95*time.Minute), "告警规则 alert-payment-settlement-lag（演示编排）",
					"结算延迟 P95 达到 26 分钟，超过 10 分钟目标；规则持续 5 分钟后触发。", true),
				demoIncidentEvent(IncidentStageNotified, at(-94*time.Minute), "通知渠道 email / IM（演示）",
					"邮件与 IM 两条通知均已送达值班群；送达时间来自演示投递记录。", true),
				demoIncidentEvent(IncidentStageAcknowledged, nil, "", "等待 Owner Ack：本地控制面与外部告警系统都没有确认记录。", false),
				demoIncidentEvent(IncidentStageInvestigating, nil, "", "尚未开始处理，无人确认接手。", false),
				demoIncidentEvent(IncidentStageMitigated, nil, "", "尚未缓解。", false),
				demoIncidentEvent(IncidentStageRecovered, nil, "", "尚未恢复。", false),
				demoIncidentEvent(IncidentStageRetrospective, nil, "", "事故未解决，复盘未开始。", false),
			},
			assetIDs:   []string{"payment"},
			productIDs: []string{"dp-finance-settlement"},
			consumers: []IncidentImpactedConsumer{
				{ID: "dash-settlement-daily", Name: "财务清结算日报", Kind: "仪表盘", Impact: "结算数据延迟 26 分钟，日报首屏显示旧数据。"},
				{ID: "job-reconcile-hourly", Name: "整点对账作业", Kind: "定时作业", Impact: "对账窗口被推迟，失败运行记录见关联证据。"},
				{ID: "dash-finance-budget", Name: "财务预算看板", Kind: "仪表盘", Impact: "预算执行率刷新变慢，但仍可读取。"},
			},
			links: []IncidentEvidenceLink{
				demoIncidentLink("link-payment-deploy", IncidentEvidenceDeployment, "dep-payment-31",
					"支付清结算宽表 v31 部署", "事故窗口前 6 小时应用了 v31，配置差异包含 Checkpoint 间隔与认证引用轮换；已关联部署记录，但没有变更对照实验证明它是根因。",
					at(-6*time.Hour), IncidentEvidenceConfirmed),
				demoIncidentLink("link-payment-run", IncidentEvidenceFailedRun, "run-payment-20261203-1710",
					"结算作业运行失败（STARROCKS_STATS_STALE）", "同一事故窗口内该运行以 STARROCKS_STATS_STALE 失败；运行详情可核对，因果未证实。",
					at(-32*time.Minute), IncidentEvidenceConfirmed),
				demoIncidentLink("link-payment-query", IncidentEvidenceSlowQuery, "q-payment-reconcile-1202",
					"同窗口出现超时查询", "14:05–14:20 同一时段命中一条 30 分钟超时查询，但查询与事故之间没有对象级关联证据。",
					at(-88*time.Minute), IncidentEvidenceTemporal),
			},
			runbook: demoIncidentRunbook("rb-payment-settlement-lag", "支付清结算延迟 Runbook", "https://runbooks.lakeview.local/payment/settlement-lag",
				[]IncidentRunbookStep{
					demoRunbookStep(1, "确认影响面", "核对延迟 SLI、受影响数据产品与消费者数量，确认是否影响结算窗口。"),
					demoRunbookStep(2, "核对最近变更", "对比 dep-payment-31 的配置差异与 Schema 变更，确认是否与延迟同向出现。"),
					demoRunbookStep(3, "检查上游积压", "检查 Kafka 重放批次与 settlement 上游水位，确认是否存在重放。"),
					demoRunbookStep(4, "记录与升级", "把核对结果写进事故时间线；需要变更时走审批流程，不在本页执行。"),
				}),
			rootCause: "演示推断：上游 Kafka 重放批次使 settlement_lag 上升，v31 的 Checkpoint 间隔缩短放大了写入抖动；这只是推断，需要对照回放实验才能确认因果。",
			actions: []IncidentActionItem{
				demoIncidentAction("act-payment-replay-review", "核对 Kafka 重放批次与结算去重键，给出是否回放的结论", paymentOwner, at(2*24*time.Hour), IncidentActionPending, "建议动作：本步骤未执行任何回放或去重变更。"),
				demoIncidentAction("act-payment-lag-runbook", "把延迟 SLI 的公式与窗口补进值班 Runbook 的自查清单", paymentOwner, at(5*24*time.Hour), IncidentActionPending, "文档类动作，未执行。"),
			},
			recurrence: demoIncidentRecurrence(2, at(-33*24*time.Hour), "最近 90 天",
				"最近 90 天同类延迟事故 2 次；上一次发生在 33 天前，当时同样关联了重放批次但没有留下因果验证。"),
			note: "演示事故：open 且未 Ack，修复/回滚/重放一律不实现。",
		},
		{
			id: "inc-orders-ingest-latency", title: "交易订单入湖 P95 延迟上升",
			severity: IncidentSeverityMajor, owner: tradeOwner, status: IncidentStatusAcknowledged,
			ack:        demoIncidentAck(IncidentAckAcknowledged, "李明", at(-2*time.Hour-40*time.Minute), "已确认，先核对部署与分区裁剪。"),
			detectedAt: at(-3 * time.Hour),
			timeline: []IncidentTimelineEvent{
				demoIncidentEvent(IncidentStageDetected, at(-3*time.Hour), "告警规则 alert-orders-ingest-p95（演示编排）",
					"入湖 P95 从 1.8 分钟升至 6.4 分钟，超过 4 分钟目标。", true),
				demoIncidentEvent(IncidentStageNotified, at(-2*time.Hour-58*time.Minute), "通知渠道 email（演示）",
					"值班邮件已送达。", true),
				demoIncidentEvent(IncidentStageAcknowledged, at(-2*time.Hour-40*time.Minute), "李明（交易数据域负责人）",
					"Owner 在本地控制面登记 Ack（未同步外部告警系统）。", true),
				demoIncidentEvent(IncidentStageInvestigating, nil, "", "等待 Owner 开始处理：仅在本地完成确认，尚未提交排查结论。", false),
				demoIncidentEvent(IncidentStageMitigated, nil, "", "尚未缓解。", false),
				demoIncidentEvent(IncidentStageRecovered, nil, "", "尚未恢复。", false),
				demoIncidentEvent(IncidentStageRetrospective, nil, "", "事故未解决，复盘未开始。", false),
			},
			assetIDs:   []string{"orders"},
			productIDs: []string{"dp-trade-orders"},
			consumers: []IncidentImpactedConsumer{
				{ID: "dash-orders-gmv", Name: "交易 GMV 实时看板", Kind: "仪表盘", Impact: "首屏数据延迟约 6 分钟。"},
				{ID: "job-orders-daily", Name: "订单日报作业", Kind: "定时作业", Impact: "日报仍在 SLA 内，但等待时间变长。"},
			},
			links: []IncidentEvidenceLink{
				demoIncidentLink("link-orders-deploy", IncidentEvidenceDeployment, "dep-orders-42",
					"交易订单链路 v42 定义部署", "事故前 2 小时应用了 v42，并行度与 Checkpoint 配置有变化；已关联部署记录，但未做灰度对照。",
					at(-5*time.Hour), IncidentEvidenceConfirmed),
				demoIncidentLink("link-orders-query", IncidentEvidenceSlowQuery, "q-orders-daily-1203-a",
					"同窗口订单日报查询变慢", "同一时段该查询扫描分区数上升，但没有对象级关联证据把查询与入湖延迟连起来。",
					at(-2*time.Hour), IncidentEvidenceTemporal),
			},
			runbook: demoIncidentRunbook("rb-orders-ingest-latency", "交易订单入湖延迟 Runbook", "https://runbooks.lakeview.local/trade/orders-ingest-latency",
				[]IncidentRunbookStep{
					demoRunbookStep(1, "确认延迟范围", "区分入湖延迟与查询延迟，核对 SLI 窗口是否排除了回填批次。"),
					demoRunbookStep(2, "对比部署前后窗口", "对比 dep-orders-42 前后的 P95 与并行度，注意这只是相关性观察。"),
					demoRunbookStep(3, "检查上游写入", "检查 PostgreSQL 变更捕获位点与分区裁剪率。"),
				}),
			rootCause: "尚未定论：目前只有部署记录与查询变慢两条线索，都没有形成因果证据。",
			actions: []IncidentActionItem{
				demoIncidentAction("act-orders-deploy-compare", "补一份 v42 前后的灰度对照数据，确认并行度调整的影响", tradeOwner, at(3*24*time.Hour), IncidentActionInProgress, "进行中：仅登记计划，未执行任何部署变更。"),
			},
			recurrence: demoIncidentRecurrence(1, at(-3*time.Hour), "最近 90 天", "最近 90 天同类事故 1 次（本次）。"),
			note:       "演示事故：已 Ack、等待处理；Ack 只登记在本地控制面。",
		},
		{
			id: "inc-customer-negative-ltv", title: "客户生命周期价值出现负值",
			severity: IncidentSeverityMinor, owner: customerOwner, status: IncidentStatusMitigating,
			ack:        demoIncidentAck(IncidentAckAcknowledged, "沈悦", at(-46*time.Hour), "已确认：与 CRM 等级映射调整有关，安排回填。"),
			detectedAt: at(-48 * time.Hour),
			timeline: []IncidentTimelineEvent{
				demoIncidentEvent(IncidentStageDetected, at(-48*time.Hour), "质量规则 customer-ltv-non-negative（演示编排）",
					"负 LTV 比例 0.12%，超过 0.1% 警告阈值。", true),
				demoIncidentEvent(IncidentStageNotified, at(-47*time.Hour-30*time.Minute), "通知渠道 email（演示）",
					"客户域值班邮件已送达。", true),
				demoIncidentEvent(IncidentStageAcknowledged, at(-46*time.Hour), "沈悦（客户数据域负责人）",
					"Owner 在本地控制面登记 Ack（未同步外部告警系统）。", true),
				demoIncidentEvent(IncidentStageInvestigating, at(-45*time.Hour), "沈悦",
					"定位到 CRM 会员等级映射调整后出现负值记录。", true),
				demoIncidentEvent(IncidentStageMitigated, nil, "", "处理中：回填计划已提交，等待 CRM 确认等级映射，尚未缓解。", false),
				demoIncidentEvent(IncidentStageRecovered, nil, "", "尚未恢复。", false),
				demoIncidentEvent(IncidentStageRetrospective, nil, "", "事故未解决，复盘未开始。", false),
			},
			assetIDs:   []string{"customer"},
			productIDs: []string{"dp-customer-profile"},
			consumers: []IncidentImpactedConsumer{
				{ID: "dash-customer-tier", Name: "客户分层看板", Kind: "仪表盘", Impact: "负值客户被计入最低分层，需要人工剔除。"},
			},
			links: []IncidentEvidenceLink{
				demoIncidentLink("link-customer-schema", IncidentEvidenceSchemaChange, "scr-customer-retire",
					"customer_360 弃用与字段调整申请", "事故窗口内该 Schema 变更申请处于审批流程，字段语义调整与负值现象同向出现；已关联变更申请记录。",
					at(-49*time.Hour), IncidentEvidenceConfirmed),
				demoIncidentLink("link-customer-quality", IncidentEvidenceQuality, "qi-customer-negative-ltv",
					negativeLtvTitle, negativeLtvDetail, at(-48*time.Hour), IncidentEvidenceConfirmed),
			},
			runbook: demoIncidentRunbook("rb-customer-negative-ltv", "客户 LTV 负值 Runbook", "https://runbooks.lakeview.local/customer/negative-ltv",
				[]IncidentRunbookStep{
					demoRunbookStep(1, "确认影响样本", "核对负值记录的来源批次与会员等级映射版本。"),
					demoRunbookStep(2, "核对 Schema 变更", "确认 scr-customer-retire 是否已经影响字段语义。"),
					demoRunbookStep(3, "登记回填计划", "回填属于变更，需要走审批；本页只登记行动项。"),
				}),
			rootCause: "上游 CRM 调整会员等级映射后出现负 LTV 记录（演示推断）；Schema 变更申请与该现象同时存在，但没有对照验证。",
			actions: []IncidentActionItem{
				demoIncidentAction("act-customer-backfill", "为 lifetime_value 增加下限校验并回填负值记录", customerOwner, at(2*24*time.Hour), IncidentActionInProgress, "进行中：仅登记计划，未执行回填。"),
				demoIncidentAction("act-customer-contract", "在数据契约中补充 lifetime_value ≥ 0 的断言", customerOwner, at(7*24*time.Hour), IncidentActionPending, "建议动作，未执行。"),
			},
			recurrence: demoIncidentRecurrence(1, at(-48*time.Hour), "最近 90 天", "最近 90 天同类事故 1 次（本次）。"),
			note:       "演示事故：处理中；行动项只登记不执行。",
		},
		{
			id: "inc-events-checkpoint-recovery", title: "用户行为流 Checkpoint 连续失败后恢复",
			severity: IncidentSeverityMajor, owner: growthOwner, status: IncidentStatusResolved,
			ack:        demoIncidentAck(IncidentAckAcknowledged, "陈然", at(-25*time.Hour-50*time.Minute), "已确认：Checkpoint 超时，先扩并行度再观察。"),
			detectedAt: at(-26 * time.Hour),
			resolvedAt: at(-24*time.Hour - 40*time.Minute),
			timeline: []IncidentTimelineEvent{
				demoIncidentEvent(IncidentStageDetected, at(-26*time.Hour), "告警规则 alert-events-checkpoint-failures（演示编排）",
					"10 分钟内 Checkpoint 连续失败 3 次，持续满足 for=10m。", true),
				demoIncidentEvent(IncidentStageNotified, at(-25*time.Hour-58*time.Minute), "通知渠道 email / webhook（演示）",
					"邮件与 Webhook 均已送达。", true),
				demoIncidentEvent(IncidentStageAcknowledged, at(-25*time.Hour-50*time.Minute), "陈然（用户增长域负责人）",
					"Owner 在本地控制面登记 Ack（未同步外部告警系统）。", true),
				demoIncidentEvent(IncidentStageInvestigating, at(-25*time.Hour-30*time.Minute), "陈然",
					"定位到单并行度 TaskManager 反压导致 Checkpoint 超时。", true),
				demoIncidentEvent(IncidentStageMitigated, at(-25*time.Hour), "陈然",
					"临时降低 Sink 批次大小，反压缓解（演示记录，本步骤不执行任何配置变更）。", true),
				demoIncidentEvent(IncidentStageRecovered, at(-24*time.Hour-40*time.Minute), "告警规则 alert-events-checkpoint-failures（演示编排）",
					"连续 3 次 Checkpoint 成功，告警恢复。", true),
				demoIncidentEvent(IncidentStageRetrospective, at(-24*time.Hour), "陈然",
					"复盘完成：并行度与 Sink 批次不匹配是主因，已登记行动项。", true),
			},
			assetIDs:   []string{"events"},
			productIDs: []string{"dp-growth-events"},
			consumers: []IncidentImpactedConsumer{
				{ID: "dash-growth-funnel", Name: "增长漏斗看板", Kind: "仪表盘", Impact: "事故期间数据延迟 40 分钟，恢复后已补齐。"},
				{ID: "job-growth-funnel-hourly", Name: "增长漏斗小时作业", Kind: "定时作业", Impact: "两个小时窗口失败后重跑成功。"},
			},
			links: []IncidentEvidenceLink{
				demoIncidentLink("link-events-run", IncidentEvidenceFailedRun, "run-events-20261203-1600",
					"小时作业运行失败（KAFKA_REBALANCE_TIMEOUT）", "失败运行记录与 Checkpoint 超时同窗出现，运行详情可核对；重跑后恢复。",
					at(-25*time.Hour-20*time.Minute), IncidentEvidenceConfirmed),
				demoIncidentLink("link-events-deploy", IncidentEvidenceDeployment, "dep-events-23",
					"同一时段的一次链路部署", "部署发生在事故前 1 天，与事故窗口只是相邻，没有对象级关联证据。",
					at(-44*time.Hour), IncidentEvidenceTemporal),
			},
			runbook: demoIncidentRunbook("rb-events-checkpoint", "流作业 Checkpoint 失败 Runbook", "https://runbooks.lakeview.local/streaming/checkpoint-failure",
				[]IncidentRunbookStep{
					demoRunbookStep(1, "确认失败类型", "区分 Checkpoint 超时、状态后端异常与上游反压。"),
					demoRunbookStep(2, "核对并行度与 Sink", "对比 TaskManager 并行度与 Sink 批次配置。"),
					demoRunbookStep(3, "确认恢复", "连续 3 次 Checkpoint 成功才算恢复，并用运行历史交叉验证。"),
					demoRunbookStep(4, "登记复盘", "把根因与行动项写入事故记录。"),
				}),
			rootCause: "单并行度 TaskManager 反压叠加 Sink 批次过大，导致 Checkpoint 超时（演示推断，有运行与告警证据支撑）。",
			actions: []IncidentActionItem{
				demoIncidentAction("act-events-parallelism", "把 Sink 批次大小与并行度写入链路配置基线", growthOwner, at(-20*24*time.Hour), IncidentActionDone, "已完成：配置基线文档已更新（演示记录）。"),
				demoIncidentAction("act-events-alert", "为 Checkpoint 失败补充反压维度分组", growthOwner, at(4*24*time.Hour), IncidentActionPending, "待办：仅登记，未修改告警规则。"),
			},
			recurrence: demoIncidentRecurrence(1, at(-26*time.Hour), "最近 90 天", "最近 90 天同类事故 1 次；上次同类问题已超过 90 天窗口。"),
			note:       "演示事故：已解决；MTTR 由发现与解决时间直接相减得到。",
		},
		{
			id: "inc-warehouse-spill-pressure", title: "分析 Warehouse Spill 压力导致查询排队",
			severity: IncidentSeverityCritical, owner: supplyOwner, status: IncidentStatusResolved,
			ack:        demoIncidentAck(IncidentAckAcknowledged, "周航", at(-19*24*time.Hour+20*time.Minute), "已确认：先扩容再观察排队。"),
			detectedAt: at(-19 * 24 * time.Hour),
			resolvedAt: at(-19*24*time.Hour + 2*time.Hour),
			timeline: []IncidentTimelineEvent{
				demoIncidentEvent(IncidentStageDetected, at(-19*24*time.Hour), "告警规则 alert-inventory-spill-pressure（演示编排）",
					"Spill 写入持续 180 MiB/s，超过 256 MiB/s 阈值 3 分钟。", true),
				demoIncidentEvent(IncidentStageNotified, at(-19*24*time.Hour+2*time.Minute), "通知渠道 webhook（演示）",
					"Webhook 首次投递失败，第二次重试成功。", true),
				demoIncidentEvent(IncidentStageAcknowledged, at(-19*24*time.Hour+20*time.Minute), "周航（供应链域负责人）",
					"Owner 在本地控制面登记 Ack（未同步外部告警系统）。", true),
				demoIncidentEvent(IncidentStageInvestigating, at(-19*24*time.Hour+35*time.Minute), "周航",
					"定位到库存快照查询扫描分区过多，单查询 Spill 达到内存上限。", true),
				demoIncidentEvent(IncidentStageMitigated, at(-19*24*time.Hour+1*time.Hour), "周航",
					"提交容量建议：把分析 Warehouse 从 M 提升到 L（演示记录，本步骤不执行扩容）。", true),
				demoIncidentEvent(IncidentStageRecovered, at(-19*24*time.Hour+2*time.Hour), "告警规则 alert-warehouse-queue-depth（演示编排）",
					"排队深度回到 25 以下，Spill 压力消失。", true),
				demoIncidentEvent(IncidentStageRetrospective, at(-19*24*time.Hour+4*time.Hour), "周航",
					"复盘完成：分区裁剪失效是主因，容量建议已登记为行动项。", true),
			},
			assetIDs:   []string{"inventory"},
			productIDs: []string{"dp-supply-inventory"},
			consumers: []IncidentImpactedConsumer{
				{ID: "dash-inventory-health", Name: "库存健康看板", Kind: "仪表盘", Impact: "事故期间查询超时，看板降级为静态快照。"},
				{ID: "job-inventory-rollup", Name: "库存汇总作业", Kind: "定时作业", Impact: "汇总延迟 2 小时，恢复后自动补齐。"},
				{ID: "model-replenish", Name: "补货预测模型", Kind: "模型", Impact: "训练特征读取延迟，未造成训练失败。"},
			},
			links: []IncidentEvidenceLink{
				demoIncidentLink("link-warehouse-capacity", IncidentEvidenceCapacityChange, "wh-analytics-large",
					"分析 Warehouse 规格从 M 提升到 L", "事故缓解阶段登记了容量变更记录（M → L），变更记录可核对；它解释的是缓解动作，不是根因。",
					at(-19*24*time.Hour+1*time.Hour), IncidentEvidenceConfirmed),
				demoIncidentLink("link-warehouse-query", IncidentEvidenceSlowQuery, "q-orders-daily-1202",
					"扫描分区数从 6 增至 18 的慢查询", "该查询的分区裁剪失效与 Spill 上升同时出现，查询详情可核对；仍属相关性观察。",
					at(-19*24*time.Hour+30*time.Minute), IncidentEvidenceConfirmed),
			},
			runbook: demoIncidentRunbook("rb-warehouse-spill", "Warehouse Spill 压力 Runbook", "https://runbooks.lakeview.local/warehouse/spill-pressure",
				[]IncidentRunbookStep{
					demoRunbookStep(1, "确认 Spill 来源", "按查询指纹定位 Spill 最高的查询与扫描分区数。"),
					demoRunbookStep(2, "核对容量口径", "对比 Slot、资源利用率与容量建议，区分规格不足与查询本身的问题。"),
					demoRunbookStep(3, "登记容量建议", "容量变更属于高风险操作，只能登记建议与审批，不在本页执行。"),
					demoRunbookStep(4, "验证恢复", "用排队深度与 Spill 两个信号共同确认恢复。"),
				}),
			rootCause: "库存快照查询分区裁剪失效导致单查询 Spill 超过内存上限，进而排队（演示推断，有慢查询与容量记录支撑）。",
			actions: []IncidentActionItem{
				demoIncidentAction("act-warehouse-partition", "为 inventory 查询补充分区裁剪断言与评审", supplyOwner, at(-15*24*time.Hour), IncidentActionDone, "已完成：查询模板已加入分区裁剪检查（演示记录）。"),
				demoIncidentAction("act-warehouse-capacity-review", "每季度复核分析 Warehouse 规格与峰值排队", supplyOwner, at(20*24*time.Hour), IncidentActionInProgress, "进行中：容量评审会已排期，未执行扩容。"),
			},
			recurrence: demoIncidentRecurrence(3, at(-19*24*time.Hour), "最近 90 天",
				"最近 90 天同类 Spill 事故 3 次（19 天前、41 天前、68 天前）：属于复发问题，行动项必须闭环。"),
			note: "演示事故：已解决且复发 3 次；容量变更只登记建议，未执行。",
		},
		{
			id: "inc-quality-payment-duplicates", title: "支付单号重复导致清结算行重复",
			severity: IncidentSeverityCritical, owner: paymentOwner, status: IncidentStatusOpen,
			ack:        demoIncidentAck(IncidentAckPending, "", nil, ""),
			detectedAt: at(-90 * time.Minute),
			timeline: []IncidentTimelineEvent{
				demoIncidentEvent(IncidentStageDetected, at(-90*time.Minute), "质量规则 payment-id-uniqueness（演示编排）",
					"payment_id 唯一性规则连续 3 个窗口失败，失败行 128 条。", true),
				demoIncidentEvent(IncidentStageNotified, at(-90*time.Minute+1*time.Minute), "通知渠道 email / IM（演示）",
					"邮件已送达；IM 首次发送超时，仍在等待重试。", true),
				demoIncidentEvent(IncidentStageAcknowledged, nil, "", "等待 Owner Ack：质量事故与告警同时存在，但都没有确认记录。", false),
				demoIncidentEvent(IncidentStageInvestigating, nil, "", "尚未开始处理。", false),
				demoIncidentEvent(IncidentStageMitigated, nil, "", "尚未缓解。", false),
				demoIncidentEvent(IncidentStageRecovered, nil, "", "尚未恢复。", false),
				demoIncidentEvent(IncidentStageRetrospective, nil, "", "事故未解决，复盘未开始。", false),
			},
			assetIDs:   []string{"payment"},
			productIDs: []string{"dp-finance-settlement"},
			consumers: []IncidentImpactedConsumer{
				{ID: "dash-settlement-daily", Name: "财务清结算日报", Kind: "仪表盘", Impact: "重复行会让日报金额偏高，需要人工核对。"},
				{ID: "job-reconcile-hourly", Name: "整点对账作业", Kind: "定时作业", Impact: "对账结果出现重复键，作业仍成功退出。"},
			},
			links: []IncidentEvidenceLink{
				demoIncidentLink("link-quality-duplicates", IncidentEvidenceQuality, "qi-payment-duplicate-ids",
					duplicateTitle, duplicateDetail, at(-90*time.Minute), IncidentEvidenceConfirmed),
				demoIncidentLink("link-quality-schema", IncidentEvidenceSchemaChange, "scr-payment-fee-amount",
					"支付费用字段变更申请", "变更申请与重复写入发生在同一周，但没有对象级关联证据说明两者相关。",
					at(-3*24*time.Hour), IncidentEvidenceTemporal),
				demoIncidentLink("link-quality-query", IncidentEvidenceSlowQuery, "q-payment-anomaly-probe",
					"支付异常探查查询", "该探查查询在同一时段执行，只说明有人开始排查，不构成因果证据。",
					at(-80*time.Minute), IncidentEvidenceTemporal),
			},
			runbook: demoIncidentRunbook("rb-quality-payment-duplicates", "支付重复写入 Runbook", "https://runbooks.lakeview.local/quality/payment-duplicates",
				[]IncidentRunbookStep{
					demoRunbookStep(1, "确认重复来源", "核对重放批次与去重键，确认重复发生在哪一段链路。"),
					demoRunbookStep(2, "评估下游影响", "核对清结算日报与对账作业是否已经读到重复行。"),
					demoRunbookStep(3, "登记修复计划", "去重与回放属于高风险操作，只能登记审批申请。"),
				}),
			rootCause: "演示推断：上游 Kafka 重放使同一 payment_id 在多个批次写入，当前去重键未覆盖重放批次；与既有质量事故记录一致。",
			actions: []IncidentActionItem{
				demoIncidentAction("act-quality-dedup", "在清洗链路补充 payment_id 去重并回放 128 行重复样本", paymentOwner, at(1*24*time.Hour), IncidentActionPending, "建议动作：本步骤未执行去重或回放。"),
				demoIncidentAction("act-quality-recon", "与财务对账作业确认重复批次是否已进入下游结算", paymentOwner, at(1*24*time.Hour), IncidentActionPending, "建议动作，未执行。"),
			},
			recurrence: demoIncidentRecurrence(2, at(-6*24*time.Hour), "最近 90 天",
				"最近 90 天同类重复写入事故 2 次；上一次发生在 6 天前，去重键仍未覆盖重放批次。"),
			note: "演示事故：open 且未 Ack；质量事故只做引用，不在此处重复定义。",
		},
	}

	domain := &incidentDomain{
		slis:          demoSLIs(now),
		slisByID:      map[string]*SLI{},
		alerts:        demoAlerts(now),
		alertsByID:    map[string]*AlertRule{},
		incidentOrder: make([]string, 0, len(seeds)),
		incidents:     map[string]*Incident{},
	}
	for index := range domain.slis {
		domain.slisByID[domain.slis[index].ID] = &domain.slis[index]
	}
	for index := range domain.alerts {
		domain.alertsByID[domain.alerts[index].ID] = &domain.alerts[index]
	}
	for _, seed := range seeds {
		incident := buildIncident(seed, assets, products)
		domain.incidents[incident.ID] = incident
		domain.incidentOrder = append(domain.incidentOrder, incident.ID)
	}
	return domain
}

// ---------------------------------------------------------------------------
// 摘要与详情
// ---------------------------------------------------------------------------

// summary 生成列表行；所有指针字段都返回副本，避免调用方改到内部状态。
func (incident *Incident) summary() IncidentSummary {
	mttr := ComputeMTTR(incident.DetectedAt, incident.ResolvedAt)
	var mttrSeconds *int64
	if mttr.Seconds != nil {
		value := *mttr.Seconds
		mttrSeconds = &value
	}
	summary := IncidentSummary{
		ID:                     incident.ID,
		Title:                  incident.Title,
		Severity:               incident.Severity,
		SeverityLabel:          IncidentSeverityLabel(incident.Severity),
		Owner:                  incident.Owner,
		Status:                 incident.Status,
		StatusLabel:            IncidentStatusLabel(incident.Status),
		Ack:                    cloneIncidentAck(incident.Ack),
		DetectedAt:             cloneTimePtr(incident.DetectedAt),
		ResolvedAt:             cloneTimePtr(incident.ResolvedAt),
		MTTRSeconds:            mttrSeconds,
		MTTRDisplay:            IncidentMTTRDisplay(incident.Status, mttr),
		AffectedAssetCount:     len(incident.Impact.Assets),
		AffectedProductCount:   len(incident.Impact.DataProducts),
		AffectedConsumerCount:  len(incident.Impact.Consumers),
		ConfirmedEvidenceCount: CountIncidentEvidenceConfidence(incident.Links, IncidentEvidenceConfirmed),
		TemporalEvidenceCount:  CountIncidentEvidenceConfidence(incident.Links, IncidentEvidenceTemporal),
		RecurrenceCount:        incident.Recurrence.Count,
		LastOccurredAt:         cloneTimePtr(incident.Recurrence.LastOccurredAt),
		LocalOnly:              incident.Ack.LocalOnly,
		Note:                   incident.Note,
		Evidence:               incident.Evidence,
	}
	if summary.LocalOnly {
		summary.ExecutionNote = IncidentAckLocalNote
	}
	return summary
}

// detail 生成详情载荷，包含时间线、影响面、关联证据分组、Runbook、根因、
// 行动项、复发统计与 MTTR。
func (incident *Incident) detail() IncidentDetail {
	links := cloneIncidentLinks(incident.Links)
	return IncidentDetail{
		Incident:         incident.summary(),
		Timeline:         cloneIncidentTimeline(incident.Timeline),
		Impact:           cloneIncidentImpact(incident.Impact),
		EvidenceLinks:    links,
		EvidenceGroups:   GroupIncidentEvidenceLinks(links),
		Runbook:          cloneIncidentRunbook(incident.Runbook),
		RootCause:        incident.RootCause,
		ActionItems:      cloneIncidentActionItems(incident.ActionItems),
		Recurrence:       cloneIncidentRecurrence(incident.Recurrence),
		MTTR:             ComputeMTTR(incident.DetectedAt, incident.ResolvedAt),
		AckBoundary:      IncidentAckBoundaryNote,
		ActionBoundary:   IncidentActionBoundaryNote,
		EvidenceBoundary: IncidentEvidenceBoundaryNote,
		Note:             incident.Note,
		Evidence:         incident.Evidence,
	}
}

// ---------------------------------------------------------------------------
// 克隆
// ---------------------------------------------------------------------------

func cloneIncidentAck(in IncidentAck) IncidentAck {
	out := in
	out.At = cloneTimePtr(in.At)
	return out
}

func cloneIncidentTimeline(in []IncidentTimelineEvent) []IncidentTimelineEvent {
	out := make([]IncidentTimelineEvent, len(in))
	for index, event := range in {
		out[index] = event
		out[index].At = cloneTimePtr(event.At)
	}
	return out
}

func cloneIncidentImpact(in IncidentImpact) IncidentImpact {
	out := in
	out.Assets = append([]IncidentImpactedAsset{}, in.Assets...)
	out.DataProducts = append([]IncidentImpactedProduct{}, in.DataProducts...)
	out.Consumers = append([]IncidentImpactedConsumer{}, in.Consumers...)
	return out
}

func cloneIncidentLinks(in []IncidentEvidenceLink) []IncidentEvidenceLink {
	out := make([]IncidentEvidenceLink, len(in))
	for index, link := range in {
		out[index] = link
		out[index].At = cloneTimePtr(link.At)
	}
	return out
}

func cloneIncidentRunbook(in IncidentRunbook) IncidentRunbook {
	out := in
	out.Steps = append([]IncidentRunbookStep{}, in.Steps...)
	return out
}

func cloneIncidentActionItems(in []IncidentActionItem) []IncidentActionItem {
	out := make([]IncidentActionItem, len(in))
	for index, item := range in {
		out[index] = item
		out[index].DueAt = cloneTimePtr(item.DueAt)
	}
	return out
}

func cloneIncidentRecurrence(in IncidentRecurrence) IncidentRecurrence {
	out := in
	out.LastOccurredAt = cloneTimePtr(in.LastOccurredAt)
	return out
}

func cloneErrorBudget(in ErrorBudget) ErrorBudget {
	out := in
	out.RemainingPercent = cloneFloatPtr(in.RemainingPercent)
	out.BurnRate = cloneFloatPtr(in.BurnRate)
	out.ExhaustionEta = cloneTimePtr(in.ExhaustionEta)
	return out
}

func cloneSLI(in SLI) SLI {
	out := in
	out.CurrentValue = cloneFloatPtr(in.CurrentValue)
	out.Target = cloneFloatPtr(in.Target)
	out.MissingElements = append([]string{}, in.MissingElements...)
	out.Budget = cloneErrorBudget(in.Budget)
	return out
}

func cloneAlertNotification(in AlertNotification) AlertNotification {
	out := in
	out.DeliveredAt = cloneTimePtr(in.DeliveredAt)
	return out
}

func cloneAlertRule(in AlertRule) AlertRule {
	out := in
	out.GroupingKeys = append([]string{}, in.GroupingKeys...)
	out.SilencedBy = append([]AlertSuppression{}, in.SilencedBy...)
	out.Suppresses = append([]AlertSuppression{}, in.Suppresses...)
	out.SLIIDs = append([]string{}, in.SLIIDs...)
	out.LastFiredAt = cloneTimePtr(in.LastFiredAt)
	out.PendingSince = cloneTimePtr(in.PendingSince)
	out.Notifications = make([]AlertNotification, len(in.Notifications))
	for index, notification := range in.Notifications {
		out.Notifications[index] = cloneAlertNotification(notification)
	}
	return out
}

// ---------------------------------------------------------------------------
// State 接口
// ---------------------------------------------------------------------------

// SLIs 返回 SLI 集合（含错误预算）。SLI 定义不完整时状态是 not-collected，
// 但集合本身仍是 collected：接口确实采集到了演示定义，缺的是 SLI 的要素。
func (s *State) SLIs() Collection[SLI] {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.incidents == nil {
		collection, err := NewMissingCollection[SLI](
			DataStateNotConnected,
			"告警 / SLO 演示域尚未初始化：控制面没有挂载事故演示数据",
			demoIncidentEvidence("SLI 列表 · 演示域未初始化"),
		)
		if err != nil {
			return Collection[SLI]{State: DataStateCollectionFailed, Items: []SLI{}, Evidence: demoIncidentEvidence("SLI 列表 · 构造失败"), Reason: err.Error()}
		}
		return collection
	}
	items := make([]SLI, len(s.incidents.slis))
	for index, sli := range s.incidents.slis {
		items[index] = cloneSLI(sli)
	}
	return NewCollection(items, demoIncidentEvidence("SLI 列表 · 公式 / 来源 / 窗口 / 排除条件与错误预算"))
}

// AlertRules 返回告警规则集合（含通知与抑制状态）。
func (s *State) AlertRules() Collection[AlertRule] {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.incidents == nil {
		collection, err := NewMissingCollection[AlertRule](
			DataStateNotConnected,
			"告警 / SLO 演示域尚未初始化：控制面没有挂载事故演示数据",
			demoIncidentEvidence("告警列表 · 演示域未初始化"),
		)
		if err != nil {
			return Collection[AlertRule]{State: DataStateCollectionFailed, Items: []AlertRule{}, Evidence: demoIncidentEvidence("告警列表 · 构造失败"), Reason: err.Error()}
		}
		return collection
	}
	items := make([]AlertRule, len(s.incidents.alerts))
	for index, rule := range s.incidents.alerts {
		items[index] = cloneAlertRule(rule)
	}
	return NewCollection(items, demoIncidentEvidence("告警列表 · 条件 / 阈值 / 持续时间 / 分组 / 抑制 / 通知送达"))
}

// Incidents 返回事故列表 Collection[IncidentSummary]。
// status / severity 为空表示不过滤；过滤后为空是 empty，不是 not-collected。
func (s *State) Incidents(query IncidentQuery) Collection[IncidentSummary] {
	summaries := s.IncidentSummaries()
	items := FilterIncidentSummaries(summaries, query)
	collection := NewCollection(items, demoIncidentEvidence("事故列表 · 等级 / Owner / Ack / 影响面 / MTTR / 复发"))
	if collection.State == DataStateEmpty {
		collection.Reason = "已采集事故演示数据，但当前筛选条件下没有匹配事故（状态 / 级别过滤不会伪造记录）。"
	}
	return collection
}

// IncidentSummaries 返回全部事故摘要副本，按内部固定顺序（演示编排顺序），
// 供过滤、测试与后续步骤 23 的总览待办使用。
func (s *State) IncidentSummaries() []IncidentSummary {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.incidents == nil {
		return []IncidentSummary{}
	}
	out := make([]IncidentSummary, 0, len(s.incidents.incidentOrder))
	for _, id := range s.incidents.incidentOrder {
		incident, ok := s.incidents.incidents[id]
		if !ok {
			continue
		}
		out = append(out, incident.summary())
	}
	return out
}

// IncidentDetailByID 返回单起事故的完整明细 Record[IncidentDetail]。
// 未知事故返回 ErrIncidentUnknown（handler 映射为 404 + not-connected）。
func (s *State) IncidentDetailByID(id string) (Record[IncidentDetail], error) {
	id = strings.TrimSpace(id)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.incidents == nil {
		return Record[IncidentDetail]{}, ErrIncidentUnknown
	}
	incident, ok := s.incidents.incidents[id]
	if !ok {
		return Record[IncidentDetail]{}, ErrIncidentUnknown
	}
	detail := incident.detail()
	return NewRecord(&detail, detail.Evidence), nil
}

// AcknowledgeIncident 在本地控制面登记一次 Ack。
//
// 安全边界：这是本步骤唯一允许产生状态变化的事故操作。它只修改内存里的确认人、
// 确认时间与备注（并把 open 提升为 acknowledged），不发送通知、不回写外部告警系统、
// 不执行任何修复 / 回滚 / 重放动作。返回的摘要固定带 localOnly=true 与同步说明。
func (s *State) AcknowledgeIncident(id string, input IncidentAckInput) (IncidentSummary, error) {
	id = strings.TrimSpace(id)
	if err := ValidateIncidentAck(input); err != nil {
		return IncidentSummary{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.incidents == nil {
		return IncidentSummary{}, ErrIncidentUnknown
	}
	incident, ok := s.incidents.incidents[id]
	if !ok {
		return IncidentSummary{}, ErrIncidentUnknown
	}
	if incident.Status == IncidentStatusResolved {
		return IncidentSummary{}, fmt.Errorf("事故 %q 已解决，不能再 Ack：%w", id, ErrIncidentAlreadyResolved)
	}
	if incident.Ack.Status == IncidentAckAcknowledged {
		return IncidentSummary{}, fmt.Errorf("事故 %q 已由 %s Ack（%s），重复 Ack 会被拒绝：%w", id, incident.Ack.By, formatIncidentTime(incident.Ack.At), ErrIncidentAlreadyAcknowledged)
	}
	by := strings.TrimSpace(input.By)
	note := strings.TrimSpace(input.Note)
	now := time.Now().UTC()
	incident.Ack = demoIncidentAck(IncidentAckAcknowledged, by, &now, note)
	if incident.Status == IncidentStatusOpen {
		incident.Status = IncidentStatusAcknowledged
	}
	actor := by
	if role := IncidentResponderRole(by); role != "" {
		actor = fmt.Sprintf("%s（%s）", by, role)
	}
	detail := fmt.Sprintf("本地控制面登记 Ack：%s。", IncidentAckLocalNote)
	if note != "" {
		detail += "备注：" + note
	}
	for index := range incident.Timeline {
		if incident.Timeline[index].Stage != IncidentStageAcknowledged {
			continue
		}
		at := now
		incident.Timeline[index].At = &at
		incident.Timeline[index].Actor = actor
		incident.Timeline[index].Detail = detail
		incident.Timeline[index].Completed = true
		incident.Timeline[index].Evidence = demoIncidentEvidence("事故时间线 · 本地 Ack 登记 · 未同步外部告警系统")
	}
	// 事故级别的证据窗口需要反映「已经发生本地 Ack」，但来源仍然是演示数据。
	incident.Evidence = demoIncidentEvidence("事故 · " + incident.Title + " · " + IncidentStatusLabel(incident.Status) + " · 含本地 Ack 登记")
	summary := incident.summary()
	summary.LocalOnly = true
	summary.ExecutionNote = IncidentAckLocalNote
	return summary, nil
}

// formatIncidentTime 把时间格式化为可读文案；为空时写「时间未记录」。
func formatIncidentTime(at *time.Time) string {
	if at == nil {
		return "时间未记录"
	}
	return at.UTC().Format("2006-01-02 15:04")
}

// ---------------------------------------------------------------------------
// 演示数据标签
// ---------------------------------------------------------------------------

// QualityIncidentSeverityLabel 返回质量事故等级的中文标签，供事故域引用时展示。
func QualityIncidentSeverityLabel(severity QualityIncidentSeverity) string {
	switch severity {
	case QualityIncidentCritical:
		return "严重"
	case QualityIncidentHigh:
		return "高"
	case QualityIncidentMedium:
		return "中"
	case QualityIncidentLow:
		return "低"
	default:
		return "未知等级"
	}
}

// QualityIncidentStatusLabel 返回质量事故状态的中文标签，供事故域引用时展示。
func QualityIncidentStatusLabel(status QualityIncidentStatus) string {
	switch status {
	case QualityIncidentOpen:
		return "待处理"
	case QualityIncidentAcked:
		return "已确认"
	case QualityIncidentMitigating:
		return "处理中"
	case QualityIncidentResolved:
		return "已解决"
	default:
		return "未知状态"
	}
}
