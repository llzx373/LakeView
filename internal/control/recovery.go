package control

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// 本文件实现路线图 5.3.6「备份、复制、容灾和恢复演练」的控制面领域模型。
//
// 约定：
//   - 备份、复制、RPO / RTO、不可变备份、Failover / Failback 与外部 / 托管存储的
//     责任边界都通过独立按需 GET（GET /api/v1/recovery）返回 Record[RecoveryOverview]，
//     每块独立 collected + 证据，绝不进入 2 秒一次的 SSE 快照；
//   - 演练明细通过 GET /api/v1/recovery/drills 返回 Collection[RecoveryDrill]；
//   - 「申请恢复演练」只登记待审批申请（requiresApproval=true、executed=false、
//     state=pending），响应头固定声明 X-LakeView-Execution: not-executed。
//     本文件不包含任何恢复、Failover、Failback 或数据回滚执行路径（路线图 12.3）；
//   - 演练不等于真实恢复：演练结果必须带逐项验证证据，未通过项与问题清单不能被摘要抹平；
//   - 未测量不得显示为达标：没有实测值的 RPO / RTO 一律判定为 not-measured，
//     判定结果由目标与实测按固定规则重新计算，调用方不能自行声明 met；
//   - 责任未界定不得默认归平台：外部存储的备份 / Fail-safe / 恢复责任直接沿用
//     步骤 12 的责任矩阵，未界定项保持 undefined 并显式标注；
//   - 不可变备份未启用必须显示风险，不允许用「没有数据」暗示「没有风险」。

// ---------------------------------------------------------------------------
// 常量
// ---------------------------------------------------------------------------

const (
	// RecoveryDemoSource 是本步骤全部演示数据的固定来源标签。
	RecoveryDemoSource = "内置恢复演示数据"
	// RecoveryExecutionHeader 是演练申请响应头 X-LakeView-Execution 的固定值。
	RecoveryExecutionHeader = "not-executed"
	// RecoveryDrillRequestPendingNote 说明申请登记与执行之间的边界。
	RecoveryDrillRequestPendingNote = "仅登记待审批申请：不会执行恢复、Failover、Failback 或数据回滚；演练必须在人工审批后由具备权限的团队独立执行并留下验证证据。"
	// RecoveryDrillRequestRiskNote 说明申请不会自动转换为审批通过或执行完成。
	RecoveryDrillRequestRiskNote = "申请登记不等于审批通过；审批通过也不等于演练执行，演练结果需要独立证据。"
	// RecoveryDrillRequestScopeRiskNote 说明演练不等于真实恢复。
	RecoveryDrillRequestScopeRiskNote = "演练不等于真实恢复：演练使用隔离环境或只读副本，验证未通过项不能视为已恢复。"
	// RecoveryDrillRequestResponsibilityRiskNote 说明未界定责任不能被申请绕过。
	RecoveryDrillRequestResponsibilityRiskNote = "责任未界定不得默认归平台：外部存储的备份与恢复责任未界定时，演练范围与责任方需要先确认。"
	// RecoveryMaxReasonRunes 是演练申请原因允许的最大字符数。
	RecoveryMaxReasonRunes = 200

	// DefaultRecoveryDrillLimit 是未显式传 limit 时的默认演练返回条数。
	DefaultRecoveryDrillLimit = 20
	// MinRecoveryDrillLimit / MaxRecoveryDrillLimit 是 API 允许的 limit 范围。
	MinRecoveryDrillLimit = 1
	MaxRecoveryDrillLimit = 50
)

// ---------------------------------------------------------------------------
// 枚举
// ---------------------------------------------------------------------------

// RecoveryScopeItem 是备份 / 复制范围中的一个对象类别（路线图 5.3.6 的覆盖清单）。
type RecoveryScopeItem string

const (
	RecoveryScopeDataFiles        RecoveryScopeItem = "data-files"
	RecoveryScopeCatalogMetadata  RecoveryScopeItem = "catalog-metadata"
	RecoveryScopePermissionPolicy RecoveryScopeItem = "permission-policy"
	RecoveryScopePipelineConfig   RecoveryScopeItem = "pipeline-config"
	RecoveryScopeQualityRules     RecoveryScopeItem = "quality-rules"
	RecoveryScopeLineage          RecoveryScopeItem = "lineage"
	RecoveryScopeSnapshotManifest RecoveryScopeItem = "snapshot-manifest"
)

// RecoveryScopeItems 按路线图顺序列出全部覆盖类别。
func RecoveryScopeItems() []RecoveryScopeItem {
	return []RecoveryScopeItem{
		RecoveryScopeDataFiles,
		RecoveryScopeCatalogMetadata,
		RecoveryScopePermissionPolicy,
		RecoveryScopePipelineConfig,
		RecoveryScopeQualityRules,
		RecoveryScopeLineage,
		RecoveryScopeSnapshotManifest,
	}
}

// Valid 判断覆盖类别是否属于受支持枚举。
func (i RecoveryScopeItem) Valid() bool {
	for _, candidate := range RecoveryScopeItems() {
		if candidate == i {
			return true
		}
	}
	return false
}

// RecoveryScopeItemLabel 返回覆盖类别的中文标签。
func RecoveryScopeItemLabel(item RecoveryScopeItem) string {
	switch item {
	case RecoveryScopeDataFiles:
		return "数据文件"
	case RecoveryScopeCatalogMetadata:
		return "Catalog 元数据"
	case RecoveryScopePermissionPolicy:
		return "权限策略"
	case RecoveryScopePipelineConfig:
		return "Pipeline 配置"
	case RecoveryScopeQualityRules:
		return "质量规则"
	case RecoveryScopeLineage:
		return "血缘"
	case RecoveryScopeSnapshotManifest:
		return "快照清单"
	default:
		return "未识别覆盖项"
	}
}

// RecoveryCoverageState 是单个覆盖类别的纳入状态。
// unknown 与 excluded 严格区分：excluded 是已确认的有意排除（必须写明原因），
// unknown 是责任或事实未界定（同样必须写明原因），两者都不能当作 included。
type RecoveryCoverageState string

const (
	RecoveryCoverageIncluded RecoveryCoverageState = "included"
	RecoveryCoverageExcluded RecoveryCoverageState = "excluded"
	RecoveryCoverageUnknown  RecoveryCoverageState = "unknown"
)

// RecoveryCoverageStates 按「已纳入 → 已排除 → 未界定」的顺序列出全部状态。
func RecoveryCoverageStates() []RecoveryCoverageState {
	return []RecoveryCoverageState{RecoveryCoverageIncluded, RecoveryCoverageExcluded, RecoveryCoverageUnknown}
}

// Valid 判断覆盖状态是否属于受支持枚举。
func (s RecoveryCoverageState) Valid() bool {
	for _, candidate := range RecoveryCoverageStates() {
		if candidate == s {
			return true
		}
	}
	return false
}

// RecoveryCoverageStateLabel 返回覆盖状态的中文标签。
func RecoveryCoverageStateLabel(state RecoveryCoverageState) string {
	switch state {
	case RecoveryCoverageIncluded:
		return "已纳入"
	case RecoveryCoverageExcluded:
		return "已排除"
	case RecoveryCoverageUnknown:
		return "未界定"
	default:
		return "未识别状态"
	}
}

// RecoveryStorageKind 是备份 / 复制 / 责任边界所处的存储形态。
type RecoveryStorageKind string

const (
	RecoveryStorageManaged  RecoveryStorageKind = "managed"
	RecoveryStorageExternal RecoveryStorageKind = "external"
)

// RecoveryStorageKinds 列出全部存储形态。
func RecoveryStorageKinds() []RecoveryStorageKind {
	return []RecoveryStorageKind{RecoveryStorageManaged, RecoveryStorageExternal}
}

// Valid 判断存储形态是否属于受支持枚举。
func (k RecoveryStorageKind) Valid() bool {
	return k == RecoveryStorageManaged || k == RecoveryStorageExternal
}

// RecoveryStorageKindLabel 返回存储形态的中文标签。
func RecoveryStorageKindLabel(kind RecoveryStorageKind) string {
	switch kind {
	case RecoveryStorageManaged:
		return "托管存储"
	case RecoveryStorageExternal:
		return "外部存储"
	default:
		return "未识别存储形态"
	}
}

// ReplicationMode 是复制模式；none 表示未配置复制。
type ReplicationMode string

const (
	ReplicationModeSync  ReplicationMode = "sync"
	ReplicationModeAsync ReplicationMode = "async"
	ReplicationModeNone  ReplicationMode = "none"
)

// ReplicationModes 列出全部复制模式。
func ReplicationModes() []ReplicationMode {
	return []ReplicationMode{ReplicationModeSync, ReplicationModeAsync, ReplicationModeNone}
}

// Valid 判断复制模式是否属于受支持枚举。
func (m ReplicationMode) Valid() bool {
	return m == ReplicationModeSync || m == ReplicationModeAsync || m == ReplicationModeNone
}

// ReplicationModeLabel 返回复制模式的中文标签。
func ReplicationModeLabel(mode ReplicationMode) string {
	switch mode {
	case ReplicationModeSync:
		return "同步"
	case ReplicationModeAsync:
		return "异步"
	case ReplicationModeNone:
		return "未配置"
	default:
		return "未识别模式"
	}
}

// ReplicationStatus 是复制状态五态。
// not-configured（已确认没有配置复制）与 not-collected（没有采集到复制结果）严格区分，
// 二者都不能被当作 healthy。
type ReplicationStatus string

const (
	ReplicationHealthy       ReplicationStatus = "healthy"
	ReplicationLagging       ReplicationStatus = "lagging"
	ReplicationFailed        ReplicationStatus = "failed"
	ReplicationNotConfigured ReplicationStatus = "not-configured"
	ReplicationNotCollected  ReplicationStatus = "not-collected"
)

// ReplicationStatuses 按「正常 → 延迟增长 → 失败 → 未配置 → 未采集」的顺序列出全部状态。
func ReplicationStatuses() []ReplicationStatus {
	return []ReplicationStatus{
		ReplicationHealthy,
		ReplicationLagging,
		ReplicationFailed,
		ReplicationNotConfigured,
		ReplicationNotCollected,
	}
}

// Valid 判断复制状态是否属于受支持枚举。
func (s ReplicationStatus) Valid() bool {
	for _, candidate := range ReplicationStatuses() {
		if candidate == s {
			return true
		}
	}
	return false
}

// Configured 表示该状态是否意味着复制确实已经配置（正常、延迟增长或失败）。
func (s ReplicationStatus) Configured() bool {
	return s == ReplicationHealthy || s == ReplicationLagging || s == ReplicationFailed
}

// NeedsAttention 表示该状态是否需要人工处理（延迟增长或失败）。
func (s ReplicationStatus) NeedsAttention() bool {
	return s == ReplicationLagging || s == ReplicationFailed
}

// ReplicationStatusLabel 返回复制状态的中文标签。
func ReplicationStatusLabel(status ReplicationStatus) string {
	switch status {
	case ReplicationHealthy:
		return "复制正常"
	case ReplicationLagging:
		return "复制延迟增长"
	case ReplicationFailed:
		return "复制失败"
	case ReplicationNotConfigured:
		return "未配置复制"
	case ReplicationNotCollected:
		return "未采集复制状态"
	default:
		return "未识别复制状态"
	}
}

// RecoveryVerdict 是 RPO / RTO 的判定。
type RecoveryVerdict string

const (
	RecoveryVerdictMet         RecoveryVerdict = "met"
	RecoveryVerdictAtRisk      RecoveryVerdict = "at-risk"
	RecoveryVerdictBreached    RecoveryVerdict = "breached"
	RecoveryVerdictNotMeasured RecoveryVerdict = "not-measured"
)

// RecoveryVerdicts 按「达标 → 余量不足 → 违约 → 未测量」的顺序列出全部判定。
func RecoveryVerdicts() []RecoveryVerdict {
	return []RecoveryVerdict{RecoveryVerdictMet, RecoveryVerdictAtRisk, RecoveryVerdictBreached, RecoveryVerdictNotMeasured}
}

// Valid 判断判定是否属于受支持枚举。
func (v RecoveryVerdict) Valid() bool {
	for _, candidate := range RecoveryVerdicts() {
		if candidate == v {
			return true
		}
	}
	return false
}

// RecoveryVerdictLabel 返回判定的中文标签。未测量固定写「未测量」，不写成「达标」。
func RecoveryVerdictLabel(verdict RecoveryVerdict) string {
	switch verdict {
	case RecoveryVerdictMet:
		return "达标"
	case RecoveryVerdictAtRisk:
		return "余量不足"
	case RecoveryVerdictBreached:
		return "违约"
	case RecoveryVerdictNotMeasured:
		return "未测量"
	default:
		return "未识别判定"
	}
}

// RecoveryVerdictFor 按固定规则计算 RPO / RTO 判定：
//   - 目标或实测缺一 → not-measured（未测量不得显示为达标）；
//   - 实测超过目标 → breached；
//   - 实测落在目标 80% 以上（余量不足 20%）→ at-risk；
//   - 其余 → met。
//
// 目标是正秒数，实测不能为负；非法输入一律判为 not-measured。
func RecoveryVerdictFor(target, actual *int64) RecoveryVerdict {
	if target == nil || actual == nil {
		return RecoveryVerdictNotMeasured
	}
	if *target <= 0 || *actual < 0 {
		return RecoveryVerdictNotMeasured
	}
	switch {
	case *actual > *target:
		return RecoveryVerdictBreached
	case *actual*5 <= *target*4:
		return RecoveryVerdictMet
	default:
		return RecoveryVerdictAtRisk
	}
}

// RecoveryMeasurementSource 说明实测值的来源。
type RecoveryMeasurementSource string

const (
	RecoveryMeasurementDrill       RecoveryMeasurementSource = "drill"
	RecoveryMeasurementIncident    RecoveryMeasurementSource = "incident"
	RecoveryMeasurementNotMeasured RecoveryMeasurementSource = "not-measured"
)

// RecoveryMeasurementSources 列出全部实测值来源。
func RecoveryMeasurementSources() []RecoveryMeasurementSource {
	return []RecoveryMeasurementSource{RecoveryMeasurementDrill, RecoveryMeasurementIncident, RecoveryMeasurementNotMeasured}
}

// Valid 判断实测值来源是否属于受支持枚举。
func (s RecoveryMeasurementSource) Valid() bool {
	return s == RecoveryMeasurementDrill || s == RecoveryMeasurementIncident || s == RecoveryMeasurementNotMeasured
}

// RecoveryMeasurementSourceLabel 返回实测值来源的中文标签。
func RecoveryMeasurementSourceLabel(source RecoveryMeasurementSource) string {
	switch source {
	case RecoveryMeasurementDrill:
		return "最近恢复演练"
	case RecoveryMeasurementIncident:
		return "最近真实故障"
	case RecoveryMeasurementNotMeasured:
		return "未测量"
	default:
		return "未识别来源"
	}
}

// ImmutabilityRiskLevel 是不可变备份缺失风险的等级。
type ImmutabilityRiskLevel string

const (
	ImmutabilityRiskNone   ImmutabilityRiskLevel = "none"
	ImmutabilityRiskLow    ImmutabilityRiskLevel = "low"
	ImmutabilityRiskMedium ImmutabilityRiskLevel = "medium"
	ImmutabilityRiskHigh   ImmutabilityRiskLevel = "high"
)

// ImmutabilityRiskLevels 按「无风险 → 高」的顺序列出全部等级。
func ImmutabilityRiskLevels() []ImmutabilityRiskLevel {
	return []ImmutabilityRiskLevel{ImmutabilityRiskNone, ImmutabilityRiskLow, ImmutabilityRiskMedium, ImmutabilityRiskHigh}
}

// Valid 判断风险等级是否属于受支持枚举。
func (l ImmutabilityRiskLevel) Valid() bool {
	for _, candidate := range ImmutabilityRiskLevels() {
		if candidate == l {
			return true
		}
	}
	return false
}

// ImmutabilityRiskLevelLabel 返回风险等级的中文标签。
func ImmutabilityRiskLevelLabel(level ImmutabilityRiskLevel) string {
	switch level {
	case ImmutabilityRiskNone:
		return "无已知风险"
	case ImmutabilityRiskLow:
		return "低风险"
	case ImmutabilityRiskMedium:
		return "中风险"
	case ImmutabilityRiskHigh:
		return "高风险"
	default:
		return "未识别风险"
	}
}

// FailoverStatus 是 Failover / Failback 状态机的状态。
type FailoverStatus string

const (
	FailoverNotConfigured FailoverStatus = "not-configured"
	FailoverStandbyReady  FailoverStatus = "standby-ready"
	FailoverFailedOver    FailoverStatus = "failed-over"
	FailoverFailedBack    FailoverStatus = "failed-back"
)

// FailoverStatuses 按状态机顺序列出全部状态。
func FailoverStatuses() []FailoverStatus {
	return []FailoverStatus{FailoverNotConfigured, FailoverStandbyReady, FailoverFailedOver, FailoverFailedBack}
}

// Valid 判断 Failover 状态是否属于受支持枚举。
func (s FailoverStatus) Valid() bool {
	for _, candidate := range FailoverStatuses() {
		if candidate == s {
			return true
		}
	}
	return false
}

// FailoverStatusLabel 返回 Failover 状态的中文标签。
func FailoverStatusLabel(status FailoverStatus) string {
	switch status {
	case FailoverNotConfigured:
		return "未配置灾备"
	case FailoverStandbyReady:
		return "备集群就绪"
	case FailoverFailedOver:
		return "已切换（Failover）"
	case FailoverFailedBack:
		return "已切回（Failback）"
	default:
		return "未识别灾备状态"
	}
}

// FailoverResult 是一次 Failover 或 Failback 的执行结果。
type FailoverResult string

const (
	FailoverResultSucceeded FailoverResult = "succeeded"
	FailoverResultPartial   FailoverResult = "partial"
	FailoverResultFailed    FailoverResult = "failed"
	FailoverResultNotRun    FailoverResult = "not-run"
)

// FailoverResults 列出全部执行结果。
func FailoverResults() []FailoverResult {
	return []FailoverResult{FailoverResultSucceeded, FailoverResultPartial, FailoverResultFailed, FailoverResultNotRun}
}

// Valid 判断执行结果是否属于受支持枚举。
func (r FailoverResult) Valid() bool {
	return r == FailoverResultSucceeded || r == FailoverResultPartial || r == FailoverResultFailed || r == FailoverResultNotRun
}

// FailoverResultLabel 返回执行结果的中文标签。
func FailoverResultLabel(result FailoverResult) string {
	switch result {
	case FailoverResultSucceeded:
		return "成功"
	case FailoverResultPartial:
		return "部分成功"
	case FailoverResultFailed:
		return "失败"
	case FailoverResultNotRun:
		return "未执行"
	default:
		return "未识别结果"
	}
}

// RecoveryDrillResult 是一次恢复演练的结果。
type RecoveryDrillResult string

const (
	RecoveryDrillSucceeded RecoveryDrillResult = "succeeded"
	RecoveryDrillPartial   RecoveryDrillResult = "partial"
	RecoveryDrillFailed    RecoveryDrillResult = "failed"
	RecoveryDrillNotRun    RecoveryDrillResult = "not-run"
)

// RecoveryDrillResults 列出全部演练结果。
func RecoveryDrillResults() []RecoveryDrillResult {
	return []RecoveryDrillResult{RecoveryDrillSucceeded, RecoveryDrillPartial, RecoveryDrillFailed, RecoveryDrillNotRun}
}

// Valid 判断演练结果是否属于受支持枚举。
func (r RecoveryDrillResult) Valid() bool {
	return r == RecoveryDrillSucceeded || r == RecoveryDrillPartial || r == RecoveryDrillFailed || r == RecoveryDrillNotRun
}

// RecoveryDrillResultLabel 返回演练结果的中文标签。
func RecoveryDrillResultLabel(result RecoveryDrillResult) string {
	switch result {
	case RecoveryDrillSucceeded:
		return "成功"
	case RecoveryDrillPartial:
		return "部分成功"
	case RecoveryDrillFailed:
		return "失败"
	case RecoveryDrillNotRun:
		return "未执行"
	default:
		return "未识别结果"
	}
}

// RecoveryDrillScope 是演练申请可选择的演练范围。
type RecoveryDrillScope string

const (
	RecoveryDrillScopeFull             RecoveryDrillScope = "full"
	RecoveryDrillScopeCatalogMetadata  RecoveryDrillScope = "catalog-metadata"
	RecoveryDrillScopeDataFiles        RecoveryDrillScope = "data-files"
	RecoveryDrillScopePermissionPolicy RecoveryDrillScope = "permission-policy"
	RecoveryDrillScopeFailoverFailback RecoveryDrillScope = "failover-failback"
)

// RecoveryDrillScopes 按范围由大到小列出全部演练范围。
func RecoveryDrillScopes() []RecoveryDrillScope {
	return []RecoveryDrillScope{
		RecoveryDrillScopeFull,
		RecoveryDrillScopeCatalogMetadata,
		RecoveryDrillScopeDataFiles,
		RecoveryDrillScopePermissionPolicy,
		RecoveryDrillScopeFailoverFailback,
	}
}

// Valid 判断演练范围是否属于受支持枚举。
func (s RecoveryDrillScope) Valid() bool {
	for _, candidate := range RecoveryDrillScopes() {
		if candidate == s {
			return true
		}
	}
	return false
}

// RecoveryDrillScopeLabel 返回演练范围的中文标签。
func RecoveryDrillScopeLabel(scope RecoveryDrillScope) string {
	switch scope {
	case RecoveryDrillScopeFull:
		return "全量恢复演练"
	case RecoveryDrillScopeCatalogMetadata:
		return "Catalog 元数据恢复演练"
	case RecoveryDrillScopeDataFiles:
		return "数据文件恢复演练"
	case RecoveryDrillScopePermissionPolicy:
		return "权限策略恢复演练"
	case RecoveryDrillScopeFailoverFailback:
		return "Failover / Failback 演练"
	default:
		return "未识别演练范围"
	}
}

// RecoveryVerificationStatus 是演练验证步骤的逐项状态。
type RecoveryVerificationStatus string

const (
	RecoveryVerificationPassed  RecoveryVerificationStatus = "passed"
	RecoveryVerificationFailed  RecoveryVerificationStatus = "failed"
	RecoveryVerificationSkipped RecoveryVerificationStatus = "skipped"
	RecoveryVerificationNotRun  RecoveryVerificationStatus = "not-run"
)

// RecoveryVerificationStatuses 列出全部验证状态。
func RecoveryVerificationStatuses() []RecoveryVerificationStatus {
	return []RecoveryVerificationStatus{
		RecoveryVerificationPassed,
		RecoveryVerificationFailed,
		RecoveryVerificationSkipped,
		RecoveryVerificationNotRun,
	}
}

// Valid 判断验证状态是否属于受支持枚举。
func (s RecoveryVerificationStatus) Valid() bool {
	for _, candidate := range RecoveryVerificationStatuses() {
		if candidate == s {
			return true
		}
	}
	return false
}

// RecoveryVerificationStatusLabel 返回验证状态的中文标签。
func RecoveryVerificationStatusLabel(status RecoveryVerificationStatus) string {
	switch status {
	case RecoveryVerificationPassed:
		return "通过"
	case RecoveryVerificationFailed:
		return "未通过"
	case RecoveryVerificationSkipped:
		return "跳过"
	case RecoveryVerificationNotRun:
		return "未执行"
	default:
		return "未识别验证状态"
	}
}

// RecoveryIssueSeverity 是演练发现问题的严重程度。
type RecoveryIssueSeverity string

const (
	RecoveryIssueHigh   RecoveryIssueSeverity = "high"
	RecoveryIssueMedium RecoveryIssueSeverity = "medium"
	RecoveryIssueLow    RecoveryIssueSeverity = "low"
)

// RecoveryIssueSeverities 按严重程度从高到低列出全部等级。
func RecoveryIssueSeverities() []RecoveryIssueSeverity {
	return []RecoveryIssueSeverity{RecoveryIssueHigh, RecoveryIssueMedium, RecoveryIssueLow}
}

// Valid 判断问题级别是否属于受支持枚举。
func (s RecoveryIssueSeverity) Valid() bool {
	return s == RecoveryIssueHigh || s == RecoveryIssueMedium || s == RecoveryIssueLow
}

// RecoveryIssueSeverityLabel 返回问题级别中文标签。
func RecoveryIssueSeverityLabel(severity RecoveryIssueSeverity) string {
	switch severity {
	case RecoveryIssueHigh:
		return "严重"
	case RecoveryIssueMedium:
		return "中"
	case RecoveryIssueLow:
		return "低"
	default:
		return "未识别级别"
	}
}

// RecoveryRequestState 是演练申请状态；本步骤只会产生 pending。
type RecoveryRequestState string

// RecoveryRequestPending 表示申请已登记、等待人工审批，尚未执行。
const RecoveryRequestPending RecoveryRequestState = "pending"

// RecoveryResponsibilityAreas 按「备份 → Fail-safe → 恢复」列出存储责任边界表的维度。
// 直接复用步骤 12 的 ResponsibilityArea 枚举，保证两处责任维度不会漂移。
func RecoveryResponsibilityAreas() []ResponsibilityArea {
	return []ResponsibilityArea{
		ResponsibilityBackup,
		ResponsibilityFailSafe,
		ResponsibilityRecovery,
	}
}

// IsRecoveryResponsibilityArea 判断责任维度是否属于恢复责任边界表的三个维度。
func IsRecoveryResponsibilityArea(area ResponsibilityArea) bool {
	for _, candidate := range RecoveryResponsibilityAreas() {
		if candidate == area {
			return true
		}
	}
	return false
}

// RecoveryResponsibilityAreaLabel 返回责任维度的中文标签。
func RecoveryResponsibilityAreaLabel(area ResponsibilityArea) string {
	switch area {
	case ResponsibilityBackup:
		return "备份"
	case ResponsibilityFailSafe:
		return "Fail-safe"
	case ResponsibilityRecovery:
		return "恢复"
	default:
		return "未识别责任维度"
	}
}

// ---------------------------------------------------------------------------
// 区块包装：每块独立 collected + 证据
// ---------------------------------------------------------------------------

// RecoveryBlock 是恢复概览聚合中的单个区块。
// Collected=false 时 Value 必须为 nil，Reason 必须说明为什么没有采集，
// 不能用零值对象把「未采集」展示成「没有风险」。
type RecoveryBlock[T any] struct {
	Collected bool         `json:"collected"`
	Reason    string       `json:"reason,omitempty"`
	Value     *T           `json:"value"`
	Evidence  EvidenceMeta `json:"evidence"`
}

// Available 表示该区块是否真的带有可用数据。
func (b RecoveryBlock[T]) Available() bool {
	return b.Collected && b.Value != nil
}

func collectedRecoveryBlock[T any](value T, evidence EvidenceMeta) RecoveryBlock[T] {
	payload := value
	return RecoveryBlock[T]{Collected: true, Value: &payload, Evidence: evidence}
}

func missingRecoveryBlock[T any](reason string, evidence EvidenceMeta) RecoveryBlock[T] {
	return RecoveryBlock[T]{Collected: false, Reason: strings.TrimSpace(reason), Value: nil, Evidence: evidence}
}

func validateRecoveryBlock[T any](name string, block RecoveryBlock[T]) error {
	if !block.Evidence.Valid() {
		return fmt.Errorf("%s 的证据非法：%+v", name, block.Evidence)
	}
	if block.Collected {
		if block.Value == nil {
			return fmt.Errorf("%s 声明 collected=true 但 value 为空", name)
		}
		if strings.TrimSpace(block.Reason) != "" {
			return fmt.Errorf("%s 已采集时不应再带未采集原因", name)
		}
		return nil
	}
	if block.Value != nil {
		return fmt.Errorf("%s 未采集时 value 必须为空", name)
	}
	if strings.TrimSpace(block.Reason) == "" {
		return fmt.Errorf("%s 未采集时必须写明原因", name)
	}
	return nil
}

// ---------------------------------------------------------------------------
// 覆盖矩阵
// ---------------------------------------------------------------------------

// RecoveryScopeEntry 是覆盖矩阵中的一行：某个覆盖类别的纳入状态与原因。
type RecoveryScopeEntry struct {
	Item  RecoveryScopeItem     `json:"item"`
	Label string                `json:"label"`
	State RecoveryCoverageState `json:"state"`
	Note  string                `json:"note"`
}

// NormalizeRecoveryScope 把覆盖行归一为路线图顺序的完整矩阵：
// 七个类别必须各出现一次，unknown / excluded 必须写明原因，标签由服务端填充。
func NormalizeRecoveryScope(entries []RecoveryScopeEntry) ([]RecoveryScopeEntry, error) {
	byItem := make(map[RecoveryScopeItem]RecoveryScopeEntry, len(entries))
	for _, entry := range entries {
		if !entry.Item.Valid() {
			return nil, fmt.Errorf("覆盖类别非法：%q", entry.Item)
		}
		if _, duplicated := byItem[entry.Item]; duplicated {
			return nil, fmt.Errorf("覆盖类别 %s 重复声明", entry.Item)
		}
		if !entry.State.Valid() {
			return nil, fmt.Errorf("覆盖类别 %s 的状态非法：%q", entry.Item, entry.State)
		}
		entry.Note = strings.TrimSpace(entry.Note)
		if entry.State != RecoveryCoverageIncluded && entry.Note == "" {
			return nil, fmt.Errorf("覆盖类别 %s 为 %s 时必须写明原因", entry.Item, entry.State)
		}
		entry.Label = RecoveryScopeItemLabel(entry.Item)
		byItem[entry.Item] = entry
	}
	out := make([]RecoveryScopeEntry, 0, len(RecoveryScopeItems()))
	for _, item := range RecoveryScopeItems() {
		entry, ok := byItem[item]
		if !ok {
			return nil, fmt.Errorf("覆盖矩阵缺少类别 %s（%s）", item, RecoveryScopeItemLabel(item))
		}
		out = append(out, entry)
	}
	return out, nil
}

// CoverageCounts 统计覆盖矩阵中的已纳入 / 已排除 / 未界定数量。
// 未知状态不计入任何一类，避免把未知状态悄悄算成「已排除」或「已纳入」。
func CoverageCounts(entries []RecoveryScopeEntry) (included, excluded, unknown int) {
	for _, entry := range entries {
		switch entry.State {
		case RecoveryCoverageIncluded:
			included++
		case RecoveryCoverageExcluded:
			excluded++
		case RecoveryCoverageUnknown:
			unknown++
		}
	}
	return included, excluded, unknown
}

// ScopeEntryFor 返回指定覆盖类别的行；不存在时返回 false。
func ScopeEntryFor(entries []RecoveryScopeEntry, item RecoveryScopeItem) (RecoveryScopeEntry, bool) {
	for _, entry := range entries {
		if entry.Item == item {
			return entry, true
		}
	}
	return RecoveryScopeEntry{}, false
}

// ---------------------------------------------------------------------------
// 备份
// ---------------------------------------------------------------------------

// BackupPolicy 是一条备份策略。
type BackupPolicy struct {
	ID                     string               `json:"id"`
	Name                   string               `json:"name"`
	StorageKind            RecoveryStorageKind  `json:"storageKind"`
	StorageKindLabel       string               `json:"storageKindLabel"`
	StorageLocation        string               `json:"storageLocation"`
	Schedule               string               `json:"schedule"`
	IntervalSeconds        *int                 `json:"intervalSeconds"`
	RetentionDays          *int                 `json:"retentionDays"`
	RetentionNote          string               `json:"retentionNote"`
	Scope                  []RecoveryScopeEntry `json:"scope"`
	IncludedCount          int                  `json:"includedCount"`
	ExcludedCount          int                  `json:"excludedCount"`
	UnknownCount           int                  `json:"unknownCount"`
	LastSuccessAt          *time.Time           `json:"lastSuccessAt"`
	LastSuccessSizeBytes   *int64               `json:"lastSuccessSizeBytes"`
	LastSuccessObjectCount *int                 `json:"lastSuccessObjectCount"`
	LastSuccessNote        string               `json:"lastSuccessNote"`
	LastFailureAt          *time.Time           `json:"lastFailureAt"`
	LastFailureReason      string               `json:"lastFailureReason"`
	Note                   string               `json:"note"`
	Evidence               EvidenceMeta         `json:"evidence"`
}

// Validate 校验备份策略：覆盖矩阵完整、成功 / 失败记录自洽、未登记项都有原因。
func (p BackupPolicy) Validate() error {
	if strings.TrimSpace(p.ID) == "" || strings.TrimSpace(p.Name) == "" {
		return errors.New("备份策略必须带 id 与 name")
	}
	if !p.StorageKind.Valid() {
		return fmt.Errorf("备份策略 %s 的存储形态非法：%q", p.ID, p.StorageKind)
	}
	if strings.TrimSpace(p.StorageLocation) == "" {
		return fmt.Errorf("备份策略 %s 必须写明备份存储位置", p.ID)
	}
	if strings.TrimSpace(p.Schedule) == "" {
		return fmt.Errorf("备份策略 %s 必须写明计划频率", p.ID)
	}
	if p.IntervalSeconds != nil && *p.IntervalSeconds <= 0 {
		return fmt.Errorf("备份策略 %s 的间隔必须是正秒数", p.ID)
	}
	if p.RetentionDays != nil && *p.RetentionDays <= 0 {
		return fmt.Errorf("备份策略 %s 的保留期限必须是正天数", p.ID)
	}
	if p.RetentionDays == nil && strings.TrimSpace(p.RetentionNote) == "" {
		return fmt.Errorf("备份策略 %s 没有保留期限时必须写明原因", p.ID)
	}
	scope, err := NormalizeRecoveryScope(p.Scope)
	if err != nil {
		return fmt.Errorf("备份策略 %s：%w", p.ID, err)
	}
	included, excluded, unknown := CoverageCounts(scope)
	if p.IncludedCount != included || p.ExcludedCount != excluded || p.UnknownCount != unknown {
		return fmt.Errorf("备份策略 %s 的覆盖计数与矩阵不一致：included=%d/%d excluded=%d/%d unknown=%d/%d",
			p.ID, p.IncludedCount, included, p.ExcludedCount, excluded, p.UnknownCount, unknown)
	}
	if p.LastSuccessAt != nil {
		if p.LastSuccessSizeBytes == nil || p.LastSuccessObjectCount == nil {
			return fmt.Errorf("备份策略 %s 有成功备份时必须给出对象规模", p.ID)
		}
		if *p.LastSuccessSizeBytes <= 0 || *p.LastSuccessObjectCount <= 0 {
			return fmt.Errorf("备份策略 %s 的对象规模必须为正数", p.ID)
		}
		if strings.TrimSpace(p.LastSuccessNote) != "" {
			return fmt.Errorf("备份策略 %s 已有成功备份时不应再声明未成功原因", p.ID)
		}
	} else {
		if p.LastSuccessSizeBytes != nil || p.LastSuccessObjectCount != nil {
			return fmt.Errorf("备份策略 %s 没有成功备份时不能给出对象规模", p.ID)
		}
		if strings.TrimSpace(p.LastSuccessNote) == "" {
			return fmt.Errorf("备份策略 %s 没有成功备份时必须写明原因", p.ID)
		}
	}
	p.LastFailureReason = strings.TrimSpace(p.LastFailureReason)
	if p.LastFailureAt != nil {
		if p.LastFailureReason == "" {
			return fmt.Errorf("备份策略 %s 有失败备份时必须写明原因", p.ID)
		}
	} else if p.LastFailureReason != "" {
		return fmt.Errorf("备份策略 %s 没有失败备份时不能给出失败原因", p.ID)
	}
	if !p.Evidence.Valid() {
		return fmt.Errorf("备份策略 %s 的证据非法：%+v", p.ID, p.Evidence)
	}
	return nil
}

// BackupState 是备份区块的聚合载荷。
type BackupState struct {
	Policies []BackupPolicy `json:"policies"`
	Note     string         `json:"note"`
}

// Validate 校验备份区块：至少一条策略，且每条策略自身合法。
func (b BackupState) Validate() error {
	if len(b.Policies) == 0 {
		return errors.New("备份区块至少需要一条备份策略")
	}
	for _, policy := range b.Policies {
		if err := policy.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// Policy 按 ID 查找备份策略；不存在时返回 false。
func (b BackupState) Policy(id string) (BackupPolicy, bool) {
	for _, policy := range b.Policies {
		if policy.ID == id {
			return policy, true
		}
	}
	return BackupPolicy{}, false
}

// ---------------------------------------------------------------------------
// 复制
// ---------------------------------------------------------------------------

// ReplicationLagSample 是一个复制延迟采样点。
type ReplicationLagSample struct {
	At         time.Time `json:"at"`
	LagSeconds int64     `json:"lagSeconds"`
}

// ReplicationTarget 是一条复制目标。
type ReplicationTarget struct {
	ID               string                 `json:"id"`
	Name             string                 `json:"name"`
	StorageKind      RecoveryStorageKind    `json:"storageKind"`
	StorageKindLabel string                 `json:"storageKindLabel"`
	Scope            []RecoveryScopeEntry   `json:"scope"`
	TargetRegion     string                 `json:"targetRegion"`
	TargetCloud      string                 `json:"targetCloud"`
	Mode             ReplicationMode        `json:"mode"`
	ModeLabel        string                 `json:"modeLabel"`
	Status           ReplicationStatus      `json:"status"`
	StatusLabel      string                 `json:"statusLabel"`
	StatusReason     string                 `json:"statusReason"`
	LagSeconds       *int64                 `json:"lagSeconds"`
	LagSamples       []ReplicationLagSample `json:"lagSamples"`
	LastError        string                 `json:"lastError"`
	LastErrorAt      *time.Time             `json:"lastErrorAt"`
	LastSyncAt       *time.Time             `json:"lastSyncAt"`
	Note             string                 `json:"note"`
	Evidence         EvidenceMeta           `json:"evidence"`
}

// Validate 校验复制目标五态语义：未配置 / 未采集不能携带延迟，延迟增长必须真的在增长，
// 失败必须带错误原因，正常不能同时有最近错误。
func (t ReplicationTarget) Validate() error {
	if strings.TrimSpace(t.ID) == "" || strings.TrimSpace(t.Name) == "" {
		return errors.New("复制目标必须带 id 与 name")
	}
	if !t.StorageKind.Valid() {
		return fmt.Errorf("复制目标 %s 的存储形态非法：%q", t.ID, t.StorageKind)
	}
	if _, err := NormalizeRecoveryScope(t.Scope); err != nil {
		return fmt.Errorf("复制目标 %s：%w", t.ID, err)
	}
	if !t.Mode.Valid() {
		return fmt.Errorf("复制目标 %s 的复制模式非法：%q", t.ID, t.Mode)
	}
	if !t.Status.Valid() {
		return fmt.Errorf("复制目标 %s 的复制状态非法：%q", t.ID, t.Status)
	}
	if strings.TrimSpace(t.StatusReason) == "" {
		return fmt.Errorf("复制目标 %s 必须写明状态原因", t.ID)
	}
	if !t.Evidence.Valid() {
		return fmt.Errorf("复制目标 %s 的证据非法：%+v", t.ID, t.Evidence)
	}
	if !t.Status.Configured() {
		if t.Mode != ReplicationModeNone {
			return fmt.Errorf("复制目标 %s 为 %s 时复制模式必须是 none", t.ID, t.Status)
		}
		if t.LagSeconds != nil || len(t.LagSamples) > 0 || t.LastSyncAt != nil {
			return fmt.Errorf("复制目标 %s 在 %s 状态下不能给出延迟或最近同步时间", t.ID, t.Status)
		}
		if strings.TrimSpace(t.LastError) != "" || t.LastErrorAt != nil {
			return fmt.Errorf("复制目标 %s 在 %s 状态下不能携带复制错误", t.ID, t.Status)
		}
		if strings.TrimSpace(t.TargetRegion) == "" || strings.TrimSpace(t.TargetCloud) == "" {
			return fmt.Errorf("复制目标 %s 必须写明目标区域与云", t.ID)
		}
		return nil
	}
	if t.Mode == ReplicationModeNone {
		return fmt.Errorf("复制目标 %s 已配置复制，复制模式不能是 none", t.ID)
	}
	if strings.TrimSpace(t.TargetRegion) == "" || strings.TrimSpace(t.TargetCloud) == "" {
		return fmt.Errorf("复制目标 %s 必须写明目标区域与云", t.ID)
	}
	if t.LagSeconds == nil || *t.LagSeconds < 0 {
		return fmt.Errorf("复制目标 %s 必须给出非负的复制延迟", t.ID)
	}
	if t.LastSyncAt == nil {
		return fmt.Errorf("复制目标 %s 必须给出最近同步时间", t.ID)
	}
	if len(t.LagSamples) < 2 {
		return fmt.Errorf("复制目标 %s 必须至少给出两个延迟采样才能形成趋势", t.ID)
	}
	for index, sample := range t.LagSamples {
		if sample.LagSeconds < 0 {
			return fmt.Errorf("复制目标 %s 的延迟采样不能为负", t.ID)
		}
		if index > 0 && !sample.At.After(t.LagSamples[index-1].At) {
			return fmt.Errorf("复制目标 %s 的延迟采样必须按时间升序排列", t.ID)
		}
	}
	last := t.LagSamples[len(t.LagSamples)-1]
	if last.LagSeconds != *t.LagSeconds {
		return fmt.Errorf("复制目标 %s 的当前延迟与最后一个采样不一致", t.ID)
	}
	if t.Status == ReplicationLagging {
		first := t.LagSamples[0]
		if last.LagSeconds <= first.LagSeconds {
			return fmt.Errorf("复制目标 %s 声明 lagging，但延迟采样没有持续增长", t.ID)
		}
	}
	t.LastError = strings.TrimSpace(t.LastError)
	if t.Status == ReplicationFailed && t.LastError == "" {
		return fmt.Errorf("复制目标 %s 复制失败时必须给出最近错误", t.ID)
	}
	if t.Status == ReplicationHealthy && t.LastError != "" {
		return fmt.Errorf("复制目标 %s 复制正常时不能携带最近错误", t.ID)
	}
	if t.LastError != "" && t.LastErrorAt == nil {
		return fmt.Errorf("复制目标 %s 有最近错误时必须给出错误时间", t.ID)
	}
	if t.LastError == "" && t.LastErrorAt != nil {
		return fmt.Errorf("复制目标 %s 没有最近错误时不能给出错误时间", t.ID)
	}
	return nil
}

// ReplicationState 是复制区块的聚合载荷。
type ReplicationState struct {
	Targets []ReplicationTarget `json:"targets"`
	Note    string              `json:"note"`
}

// Validate 校验复制区块：至少一个目标，且每个目标自身合法。
func (r ReplicationState) Validate() error {
	if len(r.Targets) == 0 {
		return errors.New("复制区块至少需要一个复制目标")
	}
	for _, target := range r.Targets {
		if err := target.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// Target 按 ID 查找复制目标；不存在时返回 false。
func (r ReplicationState) Target(id string) (ReplicationTarget, bool) {
	for _, target := range r.Targets {
		if target.ID == id {
			return target, true
		}
	}
	return ReplicationTarget{}, false
}

// ---------------------------------------------------------------------------
// RPO / RTO
// ---------------------------------------------------------------------------

// RecoveryObjective 是一个恢复目标（RPO / RTO 目标与实测）。
type RecoveryObjective struct {
	ID                     string                    `json:"id"`
	Name                   string                    `json:"name"`
	Scope                  string                    `json:"scope"`
	StorageKind            RecoveryStorageKind       `json:"storageKind"`
	StorageKindLabel       string                    `json:"storageKindLabel"`
	RPOTargetSeconds       *int64                    `json:"rpoTargetSeconds"`
	RPOActualSeconds       *int64                    `json:"rpoActualSeconds"`
	RPOVerdict             RecoveryVerdict           `json:"rpoVerdict"`
	RPOVerdictLabel        string                    `json:"rpoVerdictLabel"`
	RTOTargetSeconds       *int64                    `json:"rtoTargetSeconds"`
	RTOActualSeconds       *int64                    `json:"rtoActualSeconds"`
	RTOVerdict             RecoveryVerdict           `json:"rtoVerdict"`
	RTOVerdictLabel        string                    `json:"rtoVerdictLabel"`
	MeasurementSource      RecoveryMeasurementSource `json:"measurementSource"`
	MeasurementSourceLabel string                    `json:"measurementSourceLabel"`
	MeasurementRefID       string                    `json:"measurementRefId"`
	MeasurementNote        string                    `json:"measurementNote"`
	Note                   string                    `json:"note"`
	Evidence               EvidenceMeta              `json:"evidence"`
}

// Validate 校验恢复目标：判定必须由目标 / 实测按规则重新计算，未测量必须写明原因，
// 有实测值时必须写明来源（最近演练或最近真实故障）。
func (o RecoveryObjective) Validate() error {
	if strings.TrimSpace(o.ID) == "" || strings.TrimSpace(o.Name) == "" {
		return errors.New("恢复目标必须带 id 与 name")
	}
	if strings.TrimSpace(o.Scope) == "" {
		return fmt.Errorf("恢复目标 %s 必须写明范围", o.ID)
	}
	if !o.StorageKind.Valid() {
		return fmt.Errorf("恢复目标 %s 的存储形态非法：%q", o.ID, o.StorageKind)
	}
	for label, value := range map[string]*int64{"RPO 目标": o.RPOTargetSeconds, "RTO 目标": o.RTOTargetSeconds} {
		if value != nil && *value <= 0 {
			return fmt.Errorf("恢复目标 %s 的 %s 必须是正秒数", o.ID, label)
		}
	}
	for label, value := range map[string]*int64{"RPO 实测": o.RPOActualSeconds, "RTO 实测": o.RTOActualSeconds} {
		if value != nil && *value < 0 {
			return fmt.Errorf("恢复目标 %s 的 %s 不能为负", o.ID, label)
		}
	}
	if want := RecoveryVerdictFor(o.RPOTargetSeconds, o.RPOActualSeconds); o.RPOVerdict != want {
		return fmt.Errorf("恢复目标 %s 的 RPO 判定与目标 / 实测不一致：声明 %s，按规则应为 %s", o.ID, o.RPOVerdict, want)
	}
	if want := RecoveryVerdictFor(o.RTOTargetSeconds, o.RTOActualSeconds); o.RTOVerdict != want {
		return fmt.Errorf("恢复目标 %s 的 RTO 判定与目标 / 实测不一致：声明 %s，按规则应为 %s", o.ID, o.RTOVerdict, want)
	}
	if !o.MeasurementSource.Valid() {
		return fmt.Errorf("恢复目标 %s 的实测值来源非法：%q", o.ID, o.MeasurementSource)
	}
	measured := o.RPOActualSeconds != nil || o.RTOActualSeconds != nil
	if measured {
		if o.MeasurementSource == RecoveryMeasurementNotMeasured {
			return fmt.Errorf("恢复目标 %s 有实测值时来源不能是 not-measured", o.ID)
		}
		if strings.TrimSpace(o.MeasurementRefID) == "" {
			return fmt.Errorf("恢复目标 %s 有实测值时必须写明来源引用", o.ID)
		}
	} else {
		if o.MeasurementSource != RecoveryMeasurementNotMeasured {
			return fmt.Errorf("恢复目标 %s 没有实测值时来源必须是 not-measured", o.ID)
		}
		if strings.TrimSpace(o.MeasurementRefID) != "" {
			return fmt.Errorf("恢复目标 %s 没有实测值时不能给出来源引用", o.ID)
		}
	}
	if (o.RPOVerdict == RecoveryVerdictNotMeasured || o.RTOVerdict == RecoveryVerdictNotMeasured) && strings.TrimSpace(o.MeasurementNote) == "" {
		return fmt.Errorf("恢复目标 %s 存在未测量的 RPO / RTO 时必须写明原因", o.ID)
	}
	if !o.Evidence.Valid() {
		return fmt.Errorf("恢复目标 %s 的证据非法：%+v", o.ID, o.Evidence)
	}
	return nil
}

// RecoveryObjectives 是 RPO / RTO 区块的聚合载荷。
type RecoveryObjectives struct {
	Objectives []RecoveryObjective `json:"objectives"`
	Note       string              `json:"note"`
}

// Validate 校验目标区块：至少一个目标，且每个目标自身合法。
func (o RecoveryObjectives) Validate() error {
	if len(o.Objectives) == 0 {
		return errors.New("RPO / RTO 区块至少需要一个恢复目标")
	}
	for _, objective := range o.Objectives {
		if err := objective.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// 不可变备份
// ---------------------------------------------------------------------------

// ImmutabilityState 是一条备份策略的不可变备份 / 存储保护状态。
// 未启用时必须给出风险等级与风险说明：不能用「未采集」暗示「没有风险」。
type ImmutabilityState struct {
	ID               string                `json:"id"`
	PolicyID         string                `json:"policyId"`
	PolicyName       string                `json:"policyName"`
	StorageKind      RecoveryStorageKind   `json:"storageKind"`
	StorageKindLabel string                `json:"storageKindLabel"`
	Enabled          bool                  `json:"enabled"`
	Provider         string                `json:"provider"`
	Mode             string                `json:"mode"`
	LockUntil        *time.Time            `json:"lockUntil"`
	Verification     string                `json:"verification"`
	Verified         bool                  `json:"verified"`
	RiskLevel        ImmutabilityRiskLevel `json:"riskLevel"`
	RiskLevelLabel   string                `json:"riskLevelLabel"`
	RiskNote         string                `json:"riskNote"`
	Note             string                `json:"note"`
	Evidence         EvidenceMeta          `json:"evidence"`
}

// Validate 校验不可变状态：启用必须带提供方、锁定截止与验证证据；未启用必须显示风险。
func (s ImmutabilityState) Validate() error {
	if strings.TrimSpace(s.ID) == "" || strings.TrimSpace(s.PolicyID) == "" || strings.TrimSpace(s.PolicyName) == "" {
		return errors.New("不可变备份状态必须带 id、policyId 与 policyName")
	}
	if !s.StorageKind.Valid() {
		return fmt.Errorf("不可变备份状态 %s 的存储形态非法：%q", s.ID, s.StorageKind)
	}
	if !s.RiskLevel.Valid() {
		return fmt.Errorf("不可变备份状态 %s 的风险等级非法：%q", s.ID, s.RiskLevel)
	}
	if !s.Evidence.Valid() {
		return fmt.Errorf("不可变备份状态 %s 的证据非法：%+v", s.ID, s.Evidence)
	}
	s.RiskNote = strings.TrimSpace(s.RiskNote)
	if !s.Enabled {
		if strings.TrimSpace(s.Provider) != "" || strings.TrimSpace(s.Mode) != "" || s.LockUntil != nil {
			return fmt.Errorf("不可变备份状态 %s 未启用时不能给出提供方、模式或锁定截止时间", s.ID)
		}
		if s.Verified {
			return fmt.Errorf("不可变备份状态 %s 未启用时不能声明已验证", s.ID)
		}
		if s.RiskLevel != ImmutabilityRiskMedium && s.RiskLevel != ImmutabilityRiskHigh {
			return fmt.Errorf("不可变备份状态 %s 未启用时必须显示中 / 高风险", s.ID)
		}
		if s.RiskNote == "" {
			return fmt.Errorf("不可变备份状态 %s 未启用时必须写明风险说明", s.ID)
		}
		return nil
	}
	if strings.TrimSpace(s.Provider) == "" || strings.TrimSpace(s.Mode) == "" {
		return fmt.Errorf("不可变备份状态 %s 启用时必须写明提供方与模式", s.ID)
	}
	if s.LockUntil == nil {
		return fmt.Errorf("不可变备份状态 %s 启用时必须给出锁定截止时间", s.ID)
	}
	if strings.TrimSpace(s.Verification) == "" {
		return fmt.Errorf("不可变备份状态 %s 启用时必须给出验证证据", s.ID)
	}
	if s.Verified {
		if s.RiskLevel != ImmutabilityRiskNone {
			return fmt.Errorf("不可变备份状态 %s 已验证时不应再声明风险等级 %s", s.ID, s.RiskLevel)
		}
		if s.RiskNote != "" {
			return fmt.Errorf("不可变备份状态 %s 已验证时不应再带风险说明", s.ID)
		}
	} else {
		if s.RiskLevel != ImmutabilityRiskMedium && s.RiskLevel != ImmutabilityRiskHigh {
			return fmt.Errorf("不可变备份状态 %s 未验证时必须显示中 / 高风险", s.ID)
		}
		if s.RiskNote == "" {
			return fmt.Errorf("不可变备份状态 %s 未验证时必须写明风险说明", s.ID)
		}
	}
	return nil
}

// ImmutabilityCoverage 是不可变备份区块的聚合载荷。
type ImmutabilityCoverage struct {
	States        []ImmutabilityState `json:"states"`
	EnabledCount  int                 `json:"enabledCount"`
	DisabledCount int                 `json:"disabledCount"`
	Note          string              `json:"note"`
}

// Validate 校验不可变区块：状态与计数一致、每条状态自身合法。
func (c ImmutabilityCoverage) Validate() error {
	if len(c.States) == 0 {
		return errors.New("不可变备份区块至少需要一条状态")
	}
	enabled, disabled := 0, 0
	for _, state := range c.States {
		if err := state.Validate(); err != nil {
			return err
		}
		if state.Enabled {
			enabled++
		} else {
			disabled++
		}
	}
	if c.EnabledCount != enabled || c.DisabledCount != disabled {
		return fmt.Errorf("不可变备份计数与状态不一致：enabled=%d/%d disabled=%d/%d", c.EnabledCount, enabled, c.DisabledCount, disabled)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Failover / Failback
// ---------------------------------------------------------------------------

// FailoverState 是一个灾备单元的状态。
type FailoverState struct {
	ID               string              `json:"id"`
	Name             string              `json:"name"`
	StorageKind      RecoveryStorageKind `json:"storageKind"`
	StorageKindLabel string              `json:"storageKindLabel"`
	Status           FailoverStatus      `json:"status"`
	StatusLabel      string              `json:"statusLabel"`
	StatusReason     string              `json:"statusReason"`
	PrimaryRegion    string              `json:"primaryRegion"`
	StandbyRegion    string              `json:"standbyRegion"`
	LastFailoverAt   *time.Time          `json:"lastFailoverAt"`
	LastFailbackAt   *time.Time          `json:"lastFailbackAt"`
	ExecutedBy       string              `json:"executedBy"`
	Result           FailoverResult      `json:"result"`
	ResultLabel      string              `json:"resultLabel"`
	ResultNote       string              `json:"resultNote"`
	Note             string              `json:"note"`
	Evidence         EvidenceMeta        `json:"evidence"`
}

// Validate 校验 Failover 状态机：未配置不带事件，备集群就绪不带切换记录，
// 已切换必须有切换时间与执行人，已切回必须同时有切换与切回时间且切回晚于切换。
func (f FailoverState) Validate() error {
	if strings.TrimSpace(f.ID) == "" || strings.TrimSpace(f.Name) == "" {
		return errors.New("Failover 状态必须带 id 与 name")
	}
	if !f.StorageKind.Valid() {
		return fmt.Errorf("Failover 状态 %s 的存储形态非法：%q", f.ID, f.StorageKind)
	}
	if !f.Status.Valid() {
		return fmt.Errorf("Failover 状态 %s 非法：%q", f.ID, f.Status)
	}
	if strings.TrimSpace(f.StatusReason) == "" {
		return fmt.Errorf("Failover 状态 %s 必须写明状态原因", f.ID)
	}
	if !f.Result.Valid() {
		return fmt.Errorf("Failover 状态 %s 的执行结果非法：%q", f.ID, f.Result)
	}
	if !f.Evidence.Valid() {
		return fmt.Errorf("Failover 状态 %s 的证据非法：%+v", f.ID, f.Evidence)
	}
	if strings.TrimSpace(f.PrimaryRegion) == "" {
		return fmt.Errorf("Failover 状态 %s 必须写明当前主区域", f.ID)
	}
	f.ExecutedBy = strings.TrimSpace(f.ExecutedBy)
	switch f.Status {
	case FailoverNotConfigured, FailoverStandbyReady:
		if f.LastFailoverAt != nil || f.LastFailbackAt != nil {
			return fmt.Errorf("Failover 状态 %s 为 %s 时不能给出 Failover / Failback 时间", f.ID, f.Status)
		}
		if f.ExecutedBy != "" {
			return fmt.Errorf("Failover 状态 %s 为 %s 时不能给出执行人", f.ID, f.Status)
		}
		if f.Result != FailoverResultNotRun {
			return fmt.Errorf("Failover 状态 %s 为 %s 时执行结果必须是 not-run", f.ID, f.Status)
		}
		if f.Status == FailoverStandbyReady && strings.TrimSpace(f.StandbyRegion) == "" {
			return fmt.Errorf("Failover 状态 %s 备集群就绪时必须写明备区域", f.ID)
		}
	case FailoverFailedOver:
		if f.LastFailoverAt == nil {
			return fmt.Errorf("Failover 状态 %s 已切换时必须给出 Failover 时间", f.ID)
		}
		if f.LastFailbackAt != nil {
			return fmt.Errorf("Failover 状态 %s 未切回时不能给出 Failback 时间", f.ID)
		}
		if f.ExecutedBy == "" {
			return fmt.Errorf("Failover 状态 %s 已切换时必须写明执行人", f.ID)
		}
		if f.Result == FailoverResultNotRun {
			return fmt.Errorf("Failover 状态 %s 已切换时执行结果不能是 not-run", f.ID)
		}
		if strings.TrimSpace(f.StandbyRegion) == "" {
			return fmt.Errorf("Failover 状态 %s 已切换时必须写明备区域", f.ID)
		}
	case FailoverFailedBack:
		if f.LastFailoverAt == nil || f.LastFailbackAt == nil {
			return fmt.Errorf("Failover 状态 %s 已切回时必须同时给出 Failover 与 Failback 时间", f.ID)
		}
		if !f.LastFailbackAt.After(*f.LastFailoverAt) {
			return fmt.Errorf("Failover 状态 %s 的 Failback 时间必须晚于 Failover 时间", f.ID)
		}
		if f.ExecutedBy == "" {
			return fmt.Errorf("Failover 状态 %s 已切回时必须写明执行人", f.ID)
		}
		if f.Result == FailoverResultNotRun {
			return fmt.Errorf("Failover 状态 %s 已切回时执行结果不能是 not-run", f.ID)
		}
	}
	return nil
}

// FailoverCoverage 是 Failover / Failback 区块的聚合载荷。
type FailoverCoverage struct {
	States []FailoverState `json:"states"`
	Note   string          `json:"note"`
}

// Validate 校验灾备区块：至少一个状态，且每个状态自身合法。
func (c FailoverCoverage) Validate() error {
	if len(c.States) == 0 {
		return errors.New("Failover 区块至少需要一个灾备单元")
	}
	for _, state := range c.States {
		if err := state.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// State 按 ID 查找灾备单元；不存在时返回 false。
func (c FailoverCoverage) State(id string) (FailoverState, bool) {
	for _, state := range c.States {
		if state.ID == id {
			return state, true
		}
	}
	return FailoverState{}, false
}

// ---------------------------------------------------------------------------
// 恢复演练
// ---------------------------------------------------------------------------

// RecoveredObject 是演练中实际恢复的对象与规模。
type RecoveredObject struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	SizeBytes *int64 `json:"sizeBytes"`
}

// RecoveryVerificationStep 是演练的一项验证步骤及其结果。
type RecoveryVerificationStep struct {
	ID          string                     `json:"id"`
	Order       int                        `json:"order"`
	Name        string                     `json:"name"`
	Status      RecoveryVerificationStatus `json:"status"`
	StatusLabel string                     `json:"statusLabel"`
	Detail      string                     `json:"detail"`
	CheckedBy   string                     `json:"checkedBy"`
}

// RecoveryDrillIssue 是演练发现的问题。
type RecoveryDrillIssue struct {
	ID            string                `json:"id"`
	Severity      RecoveryIssueSeverity `json:"severity"`
	SeverityLabel string                `json:"severityLabel"`
	Description   string                `json:"description"`
	Owner         string                `json:"owner"`
	FollowUp      string                `json:"followUp"`
}

// RecoveryDrill 是一次恢复演练的完整记录。
// 演练不等于真实恢复：验证项与问题清单逐项保留，未通过的验证项不能被摘要抹平。
type RecoveryDrill struct {
	ID                   string                     `json:"id"`
	Name                 string                     `json:"name"`
	Scope                RecoveryDrillScope         `json:"scope"`
	ScopeLabel           string                     `json:"scopeLabel"`
	ScopeNote            string                     `json:"scopeNote"`
	PlannedAt            *time.Time                 `json:"plannedAt"`
	StartedAt            *time.Time                 `json:"startedAt"`
	CompletedAt          *time.Time                 `json:"completedAt"`
	DurationSeconds      *int64                     `json:"durationSeconds"`
	Result               RecoveryDrillResult        `json:"result"`
	ResultLabel          string                     `json:"resultLabel"`
	RecoveryCompleted    bool                       `json:"recoveryCompleted"`
	ExecutedBy           string                     `json:"executedBy"`
	RecoveredObjects     []RecoveredObject          `json:"recoveredObjects"`
	RecoveredObjectCount int                        `json:"recoveredObjectCount"`
	RecoveredDataBytes   *int64                     `json:"recoveredDataBytes"`
	Verification         []RecoveryVerificationStep `json:"verification"`
	VerificationPassed   int                        `json:"verificationPassed"`
	VerificationFailed   int                        `json:"verificationFailed"`
	Issues               []RecoveryDrillIssue       `json:"issues"`
	MeasuredRPOSeconds   *int64                     `json:"measuredRpoSeconds"`
	MeasuredRTOSeconds   *int64                     `json:"measuredRtoSeconds"`
	SideEffects          []string                   `json:"sideEffects"`
	ProductionImpact     bool                       `json:"productionImpact"`
	SideEffectNote       string                     `json:"sideEffectNote"`
	Note                 string                     `json:"note"`
	Evidence             EvidenceMeta               `json:"evidence"`
}

// VerificationCounts 统计验证项通过 / 未通过 / 跳过 / 未执行的数量。
func (d RecoveryDrill) VerificationCounts() (passed, failed, skipped, notRun int) {
	for _, step := range d.Verification {
		switch step.Status {
		case RecoveryVerificationPassed:
			passed++
		case RecoveryVerificationFailed:
			failed++
		case RecoveryVerificationSkipped:
			skipped++
		case RecoveryVerificationNotRun:
			notRun++
		}
	}
	return passed, failed, skipped, notRun
}

// Validate 校验演练记录：结果与验证项、耗时、实测值、副作用与问题清单必须自洽。
func (d RecoveryDrill) Validate() error {
	if strings.TrimSpace(d.ID) == "" || strings.TrimSpace(d.Name) == "" {
		return errors.New("恢复演练必须带 id 与 name")
	}
	if !d.Scope.Valid() {
		return fmt.Errorf("恢复演练 %s 的范围非法：%q", d.ID, d.Scope)
	}
	if !d.Result.Valid() {
		return fmt.Errorf("恢复演练 %s 的结果非法：%q", d.ID, d.Result)
	}
	if d.PlannedAt == nil {
		return fmt.Errorf("恢复演练 %s 必须给出计划时间", d.ID)
	}
	if !d.Evidence.Valid() {
		return fmt.Errorf("恢复演练 %s 的证据非法：%+v", d.ID, d.Evidence)
	}
	for index, step := range d.Verification {
		if strings.TrimSpace(step.ID) == "" || strings.TrimSpace(step.Name) == "" {
			return fmt.Errorf("恢复演练 %s 的第 %d 个验证项缺少 id 或名称", d.ID, index+1)
		}
		if !step.Status.Valid() {
			return fmt.Errorf("恢复演练 %s 的验证项 %s 状态非法：%q", d.ID, step.ID, step.Status)
		}
		if strings.TrimSpace(step.Detail) == "" {
			return fmt.Errorf("恢复演练 %s 的验证项 %s 必须写明结果说明", d.ID, step.ID)
		}
	}
	passed, failed, skipped, notRun := d.VerificationCounts()
	if d.VerificationPassed != passed || d.VerificationFailed != failed {
		return fmt.Errorf("恢复演练 %s 的验证计数与验证项不一致：passed=%d/%d failed=%d/%d",
			d.ID, d.VerificationPassed, passed, d.VerificationFailed, failed)
	}
	if d.RecoveredObjectCount != len(d.RecoveredObjects) {
		return fmt.Errorf("恢复演练 %s 的恢复对象计数与清单不一致", d.ID)
	}
	if d.RecoveredDataBytes != nil && *d.RecoveredDataBytes < 0 {
		return fmt.Errorf("恢复演练 %s 的恢复数据规模不能为负", d.ID)
	}
	for _, object := range d.RecoveredObjects {
		if strings.TrimSpace(object.Kind) == "" || strings.TrimSpace(object.Name) == "" {
			return fmt.Errorf("恢复演练 %s 的恢复对象必须写明类型与名称", d.ID)
		}
		if object.SizeBytes != nil && *object.SizeBytes < 0 {
			return fmt.Errorf("恢复演练 %s 的恢复对象规模不能为负", d.ID)
		}
	}
	for index, issue := range d.Issues {
		if !issue.Severity.Valid() {
			return fmt.Errorf("恢复演练 %s 的第 %d 个问题级别非法：%q", d.ID, index+1, issue.Severity)
		}
		if strings.TrimSpace(issue.Description) == "" || strings.TrimSpace(issue.Owner) == "" {
			return fmt.Errorf("恢复演练 %s 的第 %d 个问题必须写明描述与负责人", d.ID, index+1)
		}
	}
	if d.ProductionImpact && strings.TrimSpace(d.SideEffectNote) == "" {
		return fmt.Errorf("恢复演练 %s 声明了生产影响时必须写明副作用说明", d.ID)
	}
	d.ExecutedBy = strings.TrimSpace(d.ExecutedBy)
	if d.Result == RecoveryDrillNotRun {
		if d.StartedAt != nil || d.CompletedAt != nil || d.DurationSeconds != nil {
			return fmt.Errorf("恢复演练 %s 未执行时不能给出执行时间或耗时", d.ID)
		}
		if d.MeasuredRPOSeconds != nil || d.MeasuredRTOSeconds != nil {
			return fmt.Errorf("恢复演练 %s 未执行时不能给出实测 RPO / RTO", d.ID)
		}
		if d.RecoveryCompleted || d.ExecutedBy != "" {
			return fmt.Errorf("恢复演练 %s 未执行时不能声明已完成或给出执行人", d.ID)
		}
		if d.RecoveredObjectCount != 0 || d.RecoveredDataBytes != nil || len(d.RecoveredObjects) > 0 {
			return fmt.Errorf("恢复演练 %s 未执行时不能给出恢复对象或数据规模", d.ID)
		}
		if passed > 0 || failed > 0 {
			return fmt.Errorf("恢复演练 %s 未执行时验证项不能有通过 / 未通过结果", d.ID)
		}
		return nil
	}
	if d.StartedAt == nil || d.CompletedAt == nil || d.DurationSeconds == nil {
		return fmt.Errorf("恢复演练 %s 已执行时必须给出开始、结束时间与耗时", d.ID)
	}
	if !d.CompletedAt.After(*d.StartedAt) {
		return fmt.Errorf("恢复演练 %s 的结束时间必须晚于开始时间", d.ID)
	}
	if seconds := int64(d.CompletedAt.Sub(*d.StartedAt) / time.Second); *d.DurationSeconds != seconds {
		return fmt.Errorf("恢复演练 %s 的耗时与起止时间不一致：%d vs %d", d.ID, *d.DurationSeconds, seconds)
	}
	if *d.DurationSeconds <= 0 {
		return fmt.Errorf("恢复演练 %s 的耗时必须为正数", d.ID)
	}
	if d.ExecutedBy == "" {
		return fmt.Errorf("恢复演练 %s 已执行时必须写明执行人", d.ID)
	}
	if d.MeasuredRPOSeconds == nil || d.MeasuredRTOSeconds == nil {
		return fmt.Errorf("恢复演练 %s 已执行时必须给出实测 RPO 与 RTO", d.ID)
	}
	if *d.MeasuredRPOSeconds < 0 || *d.MeasuredRTOSeconds < 0 {
		return fmt.Errorf("恢复演练 %s 的实测 RPO / RTO 不能为负", d.ID)
	}
	if len(d.Verification) == 0 {
		return fmt.Errorf("恢复演练 %s 已执行时必须有验证项", d.ID)
	}
	switch d.Result {
	case RecoveryDrillSucceeded:
		if !d.RecoveryCompleted {
			return fmt.Errorf("恢复演练 %s 结果为 succeeded 时必须声明恢复已完成", d.ID)
		}
		if failed > 0 || skipped > 0 || notRun > 0 {
			return fmt.Errorf("恢复演练 %s 结果为 succeeded 时不能有未通过 / 跳过 / 未执行的验证项", d.ID)
		}
	case RecoveryDrillPartial:
		if !d.RecoveryCompleted {
			return fmt.Errorf("恢复演练 %s 结果为 partial 时必须声明恢复动作已跑完", d.ID)
		}
		if failed == 0 && skipped == 0 {
			return fmt.Errorf("恢复演练 %s 结果为 partial 时至少需要一个未通过或跳过的验证项", d.ID)
		}
		if passed == 0 {
			return fmt.Errorf("恢复演练 %s 结果为 partial 时至少需要一个通过的验证项", d.ID)
		}
		if len(d.Issues) == 0 {
			return fmt.Errorf("恢复演练 %s 结果为 partial 时必须列出发现的问题", d.ID)
		}
	case RecoveryDrillFailed:
		if d.RecoveryCompleted {
			return fmt.Errorf("恢复演练 %s 结果为 failed 时不能声明恢复已完成", d.ID)
		}
		if failed == 0 {
			return fmt.Errorf("恢复演练 %s 结果为 failed 时至少需要一个未通过的验证项", d.ID)
		}
		if len(d.Issues) == 0 {
			return fmt.Errorf("恢复演练 %s 结果为 failed 时必须列出发现的问题", d.ID)
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// 存储责任边界
// ---------------------------------------------------------------------------

// StorageResponsibilityRow 是存储责任边界表中的一行。
type StorageResponsibilityRow struct {
	StorageKind      RecoveryStorageKind `json:"storageKind"`
	StorageKindLabel string              `json:"storageKindLabel"`
	Area             ResponsibilityArea  `json:"area"`
	AreaLabel        string              `json:"areaLabel"`
	Owner            ResponsibilityOwner `json:"owner"`
	OwnerNote        string              `json:"ownerNote"`
	Undefined        bool                `json:"undefined"`
	Detail           string              `json:"detail"`
}

// StorageResponsibility 是存储责任边界区块。
// 责任归属直接来自步骤 12 的责任矩阵；未界定项保持 undefined，绝不默认归平台。
type StorageResponsibility struct {
	Rows                       []StorageResponsibilityRow `json:"rows"`
	DefinedCount               int                        `json:"definedCount"`
	UndefinedCount             int                        `json:"undefinedCount"`
	ManagedSourceConnectionID  string                     `json:"managedSourceConnectionId"`
	ExternalSourceConnectionID string                     `json:"externalSourceConnectionId"`
	Note                       string                     `json:"note"`
	Evidence                   EvidenceMeta               `json:"evidence"`
}

// Validate 校验责任边界表：六个组合齐全不重复，未界定标记与归属一致，计数一致。
func (s StorageResponsibility) Validate() error {
	if strings.TrimSpace(s.ManagedSourceConnectionID) == "" || strings.TrimSpace(s.ExternalSourceConnectionID) == "" {
		return errors.New("存储责任边界必须写明托管与外部存储的来源连接")
	}
	if !s.Evidence.Valid() {
		return fmt.Errorf("存储责任边界的证据非法：%+v", s.Evidence)
	}
	seen := make(map[string]bool, len(s.Rows))
	defined, undefined := 0, 0
	for _, row := range s.Rows {
		if !row.StorageKind.Valid() {
			return fmt.Errorf("存储责任行 %s 的存储形态非法：%q", row.StorageKind, row.Area)
		}
		if !IsRecoveryResponsibilityArea(row.Area) {
			return fmt.Errorf("存储责任行的维度非法：%q", row.Area)
		}
		key := string(row.StorageKind) + "/" + string(row.Area)
		if seen[key] {
			return fmt.Errorf("存储责任行 %s 重复声明", key)
		}
		seen[key] = true
		if !row.Owner.Valid() {
			return fmt.Errorf("存储责任行 %s 的归属非法：%q", key, row.Owner)
		}
		wantUndefined := row.Owner == OwnerUndefined
		if row.Undefined != wantUndefined {
			return fmt.Errorf("存储责任行 %s 的 undefined 标记与归属不一致", key)
		}
		if strings.TrimSpace(row.Detail) == "" {
			return fmt.Errorf("存储责任行 %s 必须写明责任说明", key)
		}
		if wantUndefined {
			undefined++
			if strings.TrimSpace(row.OwnerNote) == "" {
				return fmt.Errorf("存储责任行 %s 未界定时必须写明 ownerNote", key)
			}
		} else {
			defined++
		}
	}
	for _, kind := range RecoveryStorageKinds() {
		for _, area := range RecoveryResponsibilityAreas() {
			key := string(kind) + "/" + string(area)
			if !seen[key] {
				return fmt.Errorf("存储责任边界缺少 %s", key)
			}
		}
	}
	if len(s.Rows) != len(RecoveryStorageKinds())*len(RecoveryResponsibilityAreas()) {
		return fmt.Errorf("存储责任边界必须覆盖 %d 行，当前 %d 行", len(RecoveryStorageKinds())*len(RecoveryResponsibilityAreas()), len(s.Rows))
	}
	if s.DefinedCount != defined || s.UndefinedCount != undefined {
		return fmt.Errorf("存储责任边界计数与内容不一致：defined=%d/%d undefined=%d/%d", s.DefinedCount, defined, s.UndefinedCount, undefined)
	}
	return nil
}

// RowFor 返回指定存储形态 + 维度的责任行；不存在时返回 false。
func (s StorageResponsibility) RowFor(kind RecoveryStorageKind, area ResponsibilityArea) (StorageResponsibilityRow, bool) {
	for _, row := range s.Rows {
		if row.StorageKind == kind && row.Area == area {
			return row, true
		}
	}
	return StorageResponsibilityRow{}, false
}

// BuildStorageResponsibility 用步骤 12 的责任矩阵构造存储责任边界：
// 托管存储与外部存储 × 备份 / Fail-safe / 恢复共六行，归属直接沿用矩阵，
// 矩阵中未界定（undefined）的项保持未界定，绝不默认归给本地平台。
func BuildStorageResponsibility(
	managedConnectionID string,
	managed ResponsibilityMatrix,
	externalConnectionID string,
	external ResponsibilityMatrix,
	evidence EvidenceMeta,
) (StorageResponsibility, error) {
	if err := managed.Validate(); err != nil {
		return StorageResponsibility{}, fmt.Errorf("托管存储责任矩阵无效：%w", err)
	}
	if err := external.Validate(); err != nil {
		return StorageResponsibility{}, fmt.Errorf("外部存储责任矩阵无效：%w", err)
	}
	result := StorageResponsibility{
		Rows:                       make([]StorageResponsibilityRow, 0, len(RecoveryStorageKinds())*len(RecoveryResponsibilityAreas())),
		ManagedSourceConnectionID:  strings.TrimSpace(managedConnectionID),
		ExternalSourceConnectionID: strings.TrimSpace(externalConnectionID),
		Note:                       "责任归属直接沿用步骤 12 的互操作责任矩阵：托管存储与外部存储各自给出备份 / Fail-safe / 恢复责任方，未界定项不会默认归给平台。",
		Evidence:                   evidence,
	}
	sources := map[RecoveryStorageKind]ResponsibilityMatrix{
		RecoveryStorageManaged:  managed,
		RecoveryStorageExternal: external,
	}
	for _, kind := range RecoveryStorageKinds() {
		for _, area := range RecoveryResponsibilityAreas() {
			item, ok := sources[kind].OwnerFor(area)
			if !ok {
				return StorageResponsibility{}, fmt.Errorf("责任矩阵缺少维度 %s", area)
			}
			owner := NormalizeResponsibilityOwner(string(item.Owner))
			row := StorageResponsibilityRow{
				StorageKind:      kind,
				StorageKindLabel: RecoveryStorageKindLabel(kind),
				Area:             area,
				AreaLabel:        RecoveryResponsibilityAreaLabel(area),
				Owner:            owner,
				OwnerNote:        strings.TrimSpace(item.OwnerNote),
				Undefined:        owner == OwnerUndefined,
				Detail:           storageResponsibilityDetail(kind, area),
			}
			if row.Undefined {
				if row.OwnerNote == "" {
					row.OwnerNote = "未界定"
				}
				row.Detail = "未界定：" + row.Detail + " 不能默认归给本地平台。"
				result.UndefinedCount++
			} else {
				result.DefinedCount++
			}
			result.Rows = append(result.Rows, row)
		}
	}
	return result, nil
}

// storageResponsibilityDetail 返回指定存储形态 + 责任维度的说明文案。
func storageResponsibilityDetail(kind RecoveryStorageKind, area ResponsibilityArea) string {
	switch kind {
	case RecoveryStorageManaged:
		switch area {
		case ResponsibilityBackup:
			return "托管存储的备份策略由平台备份链路执行（全量 + 增量），恢复点与演练证据见本页备份策略与恢复演练表。"
		case ResponsibilityFailSafe:
			return "Fail-safe 快照保留属性由本地 Catalog 统一配置；外部写入方不参与保留策略。"
		case ResponsibilityRecovery:
			return "恢复流程与恢复演练由平台负责；演练结果按验证项与实测 RPO / RTO 判定，演练不等于真实恢复。"
		}
	case RecoveryStorageExternal:
		switch area {
		case ResponsibilityBackup:
			return "外部存储桶的备份与版本策略由远端账户管理；本地只能引用对象，无法确认备份是否覆盖。"
		case ResponsibilityFailSafe:
			return "Fail-safe 快照保留属性由远端 Catalog 的表属性管理；本地只读引用不写入保留属性。"
		case ResponsibilityRecovery:
			return "恢复流程由远端目录团队负责；LakeView 只读引用不参与恢复执行，也不能代替远端发起恢复。"
		}
	}
	return "该责任项的边界尚未登记。"
}

// ---------------------------------------------------------------------------
// 恢复概览
// ---------------------------------------------------------------------------

// RecoveryOverview 是 GET /api/v1/recovery 的单对象载荷。
// 六个区块各自独立 collected + 证据：未采集必须写清原因，不能用零值对象冒充「没有风险」。
type RecoveryOverview struct {
	Backup         RecoveryBlock[BackupState]           `json:"backup"`
	Replication    RecoveryBlock[ReplicationState]      `json:"replication"`
	Objectives     RecoveryBlock[RecoveryObjectives]    `json:"objectives"`
	Immutability   RecoveryBlock[ImmutabilityCoverage]  `json:"immutability"`
	Failover       RecoveryBlock[FailoverCoverage]      `json:"failover"`
	Responsibility RecoveryBlock[StorageResponsibility] `json:"responsibility"`
	Note           string                               `json:"note"`
	Evidence       EvidenceMeta                         `json:"evidence"`
}

// Validate 校验整个恢复概览：区块包装、嵌套内容与顶置元数据。
func (o RecoveryOverview) Validate() error {
	if !o.Evidence.Valid() {
		return fmt.Errorf("恢复概览的证据非法：%+v", o.Evidence)
	}
	for _, err := range []error{
		validateRecoveryBlock("backup", o.Backup),
		validateRecoveryBlock("replication", o.Replication),
		validateRecoveryBlock("objectives", o.Objectives),
		validateRecoveryBlock("immutability", o.Immutability),
		validateRecoveryBlock("failover", o.Failover),
		validateRecoveryBlock("responsibility", o.Responsibility),
	} {
		if err != nil {
			return err
		}
	}
	if o.Backup.Value != nil {
		if err := o.Backup.Value.Validate(); err != nil {
			return err
		}
	}
	if o.Replication.Value != nil {
		if err := o.Replication.Value.Validate(); err != nil {
			return err
		}
	}
	if o.Objectives.Value != nil {
		if err := o.Objectives.Value.Validate(); err != nil {
			return err
		}
	}
	if o.Immutability.Value != nil {
		if err := o.Immutability.Value.Validate(); err != nil {
			return err
		}
	}
	if o.Failover.Value != nil {
		if err := o.Failover.Value.Validate(); err != nil {
			return err
		}
	}
	if o.Responsibility.Value != nil {
		if err := o.Responsibility.Value.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// 演练申请：只登记，不执行
// ---------------------------------------------------------------------------

// RecoveryDrillRequestInput 是 POST /api/v1/recovery/drill-requests 的请求体。
// 不包含 executed / state / requiresApproval：这些字段由服务端固定，
// 客户端提交会因未知字段被拒绝（decodeJSON 使用 DisallowUnknownFields）。
type RecoveryDrillRequestInput struct {
	Scope  RecoveryDrillScope `json:"scope"`
	Reason string             `json:"reason"`
}

// RecoveryDrillRequestImpact 是申请登记时记录的影响范围与风险提示。
type RecoveryDrillRequestImpact struct {
	Scope                   RecoveryDrillScope `json:"scope"`
	ScopeLabel              string             `json:"scopeLabel"`
	IncludesManagedStorage  bool               `json:"includesManagedStorage"`
	IncludesExternalStorage bool               `json:"includesExternalStorage"`
	AffectedSystems         []string           `json:"affectedSystems"`
	ProductionImpactRisk    string             `json:"productionImpactRisk"`
	EstimatedDurationNote   string             `json:"estimatedDurationNote"`
	ExecutionBoundary       string             `json:"executionBoundary"`
	ImpactNote              string             `json:"impactNote"`
	Evidence                EvidenceMeta       `json:"evidence"`
}

// RecoveryDrillRequest 是被登记下来的待审批演练申请。
// 本步骤只会返回 executed=false、state=pending、requiresApproval=true 的记录。
type RecoveryDrillRequest struct {
	RequestID        string                     `json:"requestId"`
	Scope            RecoveryDrillScope         `json:"scope"`
	ScopeLabel       string                     `json:"scopeLabel"`
	Reason           string                     `json:"reason"`
	RequestedAt      time.Time                  `json:"requestedAt"`
	RequiresApproval bool                       `json:"requiresApproval"`
	Executed         bool                       `json:"executed"`
	State            RecoveryRequestState       `json:"state"`
	Impact           RecoveryDrillRequestImpact `json:"impact"`
	RiskNotes        []string                   `json:"riskNotes"`
	ExecutionNote    string                     `json:"executionNote"`
	Note             string                     `json:"note"`
	Evidence         EvidenceMeta               `json:"evidence"`
}

// ValidateRecoveryDrillRequest 校验演练申请参数：范围必须是已知枚举，原因长度受限。
// 未知 scope 与超长 reason 都返回可读原因，由 handler 映射为 400。
func ValidateRecoveryDrillRequest(input RecoveryDrillRequestInput) error {
	scope := RecoveryDrillScope(strings.TrimSpace(string(input.Scope)))
	if !scope.Valid() {
		return fmt.Errorf("scope 必须是 %s 之一，收到 %q：%w", joinRecoveryScopes(), input.Scope, ErrRecoveryRequestInvalid)
	}
	reason := []rune(strings.TrimSpace(input.Reason))
	if len(reason) > RecoveryMaxReasonRunes {
		return fmt.Errorf("reason 不能超过 %d 个字符（收到 %d 个）：%w", RecoveryMaxReasonRunes, len(reason), ErrRecoveryRequestInvalid)
	}
	return nil
}

// joinRecoveryScopes 返回用于错误提示的 scope 枚举列表。
func joinRecoveryScopes() string {
	scopes := RecoveryDrillScopes()
	names := make([]string, len(scopes))
	for index, scope := range scopes {
		names[index] = string(scope)
	}
	return strings.Join(names, "、")
}

// ---------------------------------------------------------------------------
// 错误与查询参数
// ---------------------------------------------------------------------------

var (
	// ErrRecoveryQueryInvalid 表示 limit 等查询参数非法（handler 映射为 400）。
	ErrRecoveryQueryInvalid = errors.New("恢复查询参数无效")
	// ErrRecoveryRequestInvalid 表示演练申请参数非法（handler 映射为 400）。
	ErrRecoveryRequestInvalid = errors.New("恢复演练申请参数无效")
)

// ParseRecoveryDrillLimit 解析演练列表 limit（1..50，默认 20）。
func ParseRecoveryDrillLimit(raw string) (int, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return DefaultRecoveryDrillLimit, nil
	}
	limit, err := strconv.Atoi(value)
	if err != nil || limit < MinRecoveryDrillLimit || limit > MaxRecoveryDrillLimit {
		return 0, fmt.Errorf("limit 必须是 %d 到 %d 之间的整数，收到 %q：%w", MinRecoveryDrillLimit, MaxRecoveryDrillLimit, raw, ErrRecoveryQueryInvalid)
	}
	return limit, nil
}

// ---------------------------------------------------------------------------
// 内部域与证据
// ---------------------------------------------------------------------------

// recoveryDomain 是恢复演示域：概览、演练清单与本地登记的演练申请。
type recoveryDomain struct {
	overview   RecoveryOverview
	drills     []RecoveryDrill
	requests   []RecoveryDrillRequest
	requestSeq int
}

// demoRecoveryEvidence 构造恢复演示证据：来源固定为内置恢复演示数据，
// 观测时间为空，isEstimate=true，并写明没有连接真实备份 / 复制 / 灾备执行器。
func demoRecoveryEvidence(window string) EvidenceMeta {
	return DemoEvidence(
		RecoveryDemoSource,
		window,
		WithRetention("仅在演示环境有效 · 未连接真实备份、复制、灾备或恢复执行器"),
	)
}

// recoveryTime 返回相对当前时间的 UTC 时间指针。
func recoveryTime(now time.Time, offset time.Duration) *time.Time {
	at := now.Add(offset).UTC()
	return &at
}

func recoveryIntPtr(value int) *int { return &value }

func recoveryInt64Ptr(value int64) *int64 { return &value }

// ---------------------------------------------------------------------------
// 演示数据：备份策略
// ---------------------------------------------------------------------------

// demoBackupPolicies 构造两条备份策略：
//   - 托管湖仓：七个类别全部纳入，最近成功备份与不可变备份证据齐全；
//   - 外部交易域：数据文件、Catalog 元数据与快照清单未界定，权限 / 质量 / 血缘被有意排除
//     （各自写明原因），最近一次备份失败，且不可变备份未启用。
func demoBackupPolicies(storageLocationManaged, storageLocationExternal string, now time.Time) []BackupPolicy {
	scope := func(states map[RecoveryScopeItem]RecoveryCoverageState, notes map[RecoveryScopeItem]string) []RecoveryScopeEntry {
		entries := make([]RecoveryScopeEntry, 0, len(RecoveryScopeItems()))
		for _, item := range RecoveryScopeItems() {
			state, ok := states[item]
			if !ok {
				state = RecoveryCoverageIncluded
			}
			entries = append(entries, RecoveryScopeEntry{Item: item, State: state, Note: notes[item]})
		}
		return entries
	}

	managedScope := scope(map[RecoveryScopeItem]RecoveryCoverageState{}, map[RecoveryScopeItem]string{})
	managedIncluded, managedExcluded, managedUnknown := CoverageCounts(managedScope)

	externalScope := scope(
		map[RecoveryScopeItem]RecoveryCoverageState{
			RecoveryScopeDataFiles:        RecoveryCoverageUnknown,
			RecoveryScopeCatalogMetadata:  RecoveryCoverageUnknown,
			RecoveryScopeSnapshotManifest: RecoveryCoverageUnknown,
			RecoveryScopePermissionPolicy: RecoveryCoverageExcluded,
			RecoveryScopeQualityRules:     RecoveryCoverageExcluded,
			RecoveryScopeLineage:          RecoveryCoverageExcluded,
		},
		map[RecoveryScopeItem]string{
			RecoveryScopeDataFiles:        "远端存储桶的版本控制与跨区域复制策略未登记，无法确认数据文件是否纳入备份。",
			RecoveryScopeCatalogMetadata:  "远端 Glue Catalog 的备份责任未界定：本地只保存 metadata pointer 引用。",
			RecoveryScopeSnapshotManifest: "远端表的 manifest 清单未导出到本地备份，责任方未登记。",
			RecoveryScopePermissionPolicy: "远端账户权限策略不随湖仓备份：责任在远端账户，平台无权导出。",
			RecoveryScopeQualityRules:     "外部目录表的质量规则由远端维护，未纳入本地备份。",
			RecoveryScopeLineage:          "外部对象在本地只保存引用，远端血缘不在本地备份范围内。",
		},
	)
	externalIncluded, externalExcluded, externalUnknown := CoverageCounts(externalScope)

	return []BackupPolicy{
		{
			ID:                     "backup-managed-lakehouse",
			Name:                   "托管湖仓全量 + 增量备份",
			StorageKind:            RecoveryStorageManaged,
			StorageKindLabel:       RecoveryStorageKindLabel(RecoveryStorageManaged),
			StorageLocation:        storageLocationManaged,
			Schedule:               "每日 02:00 UTC 全量 + 每小时增量",
			IntervalSeconds:        recoveryIntPtr(3600),
			RetentionDays:          recoveryIntPtr(35),
			RetentionNote:          "保留 35 天；不可变锁定与保留期一致。",
			Scope:                  managedScope,
			IncludedCount:          managedIncluded,
			ExcludedCount:          managedExcluded,
			UnknownCount:           managedUnknown,
			LastSuccessAt:          recoveryTime(now, -11*time.Hour),
			LastSuccessSizeBytes:   recoveryInt64Ptr(1_920_000_000_000),
			LastSuccessObjectCount: recoveryIntPtr(1_284_000),
			LastSuccessNote:        "",
			LastFailureAt:          nil,
			LastFailureReason:      "",
			Note:                   "七个类别全部纳入备份：数据、Catalog、权限、Pipeline 配置、质量规则、血缘与快照清单都有对应恢复路径。",
			Evidence:               demoRecoveryEvidence("备份策略 · 托管湖仓全量 + 增量"),
		},
		{
			ID:                     "backup-external-trade-lake",
			Name:                   "交易域外部 S3 备份（责任未界定）",
			StorageKind:            RecoveryStorageExternal,
			StorageKindLabel:       RecoveryStorageKindLabel(RecoveryStorageExternal),
			StorageLocation:        storageLocationExternal,
			Schedule:               "无平台侧自动备份计划：仅依赖远端账户版本控制（未验证）",
			RetentionDays:          nil,
			RetentionNote:          "远端账户自述保留 7 天，但没有提供可核对的版本控制或对象锁证据。",
			Scope:                  externalScope,
			IncludedCount:          externalIncluded,
			ExcludedCount:          externalExcluded,
			UnknownCount:           externalUnknown,
			LastSuccessAt:          nil,
			LastSuccessSizeBytes:   nil,
			LastSuccessObjectCount: nil,
			LastSuccessNote:        "没有登记过成功备份：外部账户未提供备份任务记录，平台侧也没有该存储桶的写入权限。",
			LastFailureAt:          recoveryTime(now, -26*time.Hour),
			LastFailureReason:      "跨账户写入被桶策略拒绝（AccessDenied）：备份任务未在外部账户登记，平台无法代为备份。",
			Note:                   "外部存储的备份责任未界定：数据文件、Catalog 元数据与快照清单为 unknown；权限、质量与血缘为有意 excluded。",
			Evidence:               demoRecoveryEvidence("备份策略 · 交易域外部 S3"),
		},
	}
}

// ---------------------------------------------------------------------------
// 演示数据：复制
// ---------------------------------------------------------------------------

// demoReplicationTargets 构造四个复制目标，覆盖 healthy / lagging / not-configured / not-collected：
//   - 托管存储跨区域异步复制正常；
//   - 外部交易域复制延迟持续增长且最近有失败；
//   - 客户分析域未配置跨区域复制；
//   - 财务预发域复制监控未接入。
func demoReplicationTargets(now time.Time) []ReplicationTarget {
	scope := func(states map[RecoveryScopeItem]RecoveryCoverageState, notes map[RecoveryScopeItem]string) []RecoveryScopeEntry {
		entries := make([]RecoveryScopeEntry, 0, len(RecoveryScopeItems()))
		for _, item := range RecoveryScopeItems() {
			state, ok := states[item]
			if !ok {
				state = RecoveryCoverageIncluded
			}
			entries = append(entries, RecoveryScopeEntry{Item: item, State: state, Note: notes[item]})
		}
		return entries
	}

	healthySamples := []ReplicationLagSample{
		{At: now.Add(-10 * time.Minute).UTC(), LagSeconds: 38},
		{At: now.Add(-8 * time.Minute).UTC(), LagSeconds: 44},
		{At: now.Add(-6 * time.Minute).UTC(), LagSeconds: 41},
		{At: now.Add(-4 * time.Minute).UTC(), LagSeconds: 46},
		{At: now.Add(-2 * time.Minute).UTC(), LagSeconds: 40},
		{At: now.Add(-42 * time.Second).UTC(), LagSeconds: 42},
	}
	// 延迟采样按时间升序排列：首尾对比必须显示持续增长，才能声明 lagging。
	laggingSamples := []ReplicationLagSample{
		{At: now.Add(-2 * time.Hour).UTC(), LagSeconds: 480},
		{At: now.Add(-90 * time.Minute).UTC(), LagSeconds: 1320},
		{At: now.Add(-60 * time.Minute).UTC(), LagSeconds: 2640},
		{At: now.Add(-40 * time.Minute).UTC(), LagSeconds: 4380},
		{At: now.Add(-20 * time.Minute).UTC(), LagSeconds: 6120},
		{At: now.Add(-5 * time.Minute).UTC(), LagSeconds: 7320},
	}

	return []ReplicationTarget{
		{
			ID:               "replication-managed-cross-region",
			Name:             "托管存储跨区域异步复制",
			StorageKind:      RecoveryStorageManaged,
			StorageKindLabel: RecoveryStorageKindLabel(RecoveryStorageManaged),
			Scope:            scope(map[RecoveryScopeItem]RecoveryCoverageState{}, map[RecoveryScopeItem]string{}),
			TargetRegion:     "cn-east-2（温备集群）",
			TargetCloud:      "本地私有云 · RustFS 双集群",
			Mode:             ReplicationModeAsync,
			ModeLabel:        ReplicationModeLabel(ReplicationModeAsync),
			Status:           ReplicationHealthy,
			StatusLabel:      ReplicationStatusLabel(ReplicationHealthy),
			StatusReason:     "最近 6 个采样延迟在 38–46 秒之间波动，未持续增长，也没有复制错误。",
			LagSeconds:       recoveryInt64Ptr(42),
			LagSamples:       healthySamples,
			LastError:        "",
			LastErrorAt:      nil,
			LastSyncAt:       recoveryTime(now, -42*time.Second),
			Note:             "托管存储的复制延迟采样由演示编排生成，未连接真实复制链路。",
			Evidence:         demoRecoveryEvidence("复制目标 · 托管存储跨区域异步复制"),
		},
		{
			ID:               "replication-external-trade-lake",
			Name:             "交易域外部 S3 跨区域复制",
			StorageKind:      RecoveryStorageExternal,
			StorageKindLabel: RecoveryStorageKindLabel(RecoveryStorageExternal),
			Scope: scope(
				map[RecoveryScopeItem]RecoveryCoverageState{
					RecoveryScopePermissionPolicy: RecoveryCoverageExcluded,
					RecoveryScopeQualityRules:     RecoveryCoverageExcluded,
				},
				map[RecoveryScopeItem]string{
					RecoveryScopePermissionPolicy: "权限策略由远端账户维护，不参与跨区域复制。",
					RecoveryScopeQualityRules:     "质量规则属于本地定义，不随外部数据复制。",
				},
			),
			TargetRegion: "ap-southeast-1（远端灾备区域）",
			TargetCloud:  "AWS S3 跨区域复制（远端账户 2210）",
			Mode:         ReplicationModeAsync,
			ModeLabel:    ReplicationModeLabel(ReplicationModeAsync),
			Status:       ReplicationLagging,
			StatusLabel:  ReplicationStatusLabel(ReplicationLagging),
			StatusReason: "复制延迟在 2 小时内从 480 秒增长到 7320 秒，跨账户临时凭证过期后重试未成功。",
			LagSeconds:   recoveryInt64Ptr(7320),
			LagSamples:   laggingSamples,
			LastError:    "跨账户临时凭证过期，复制任务返回 401；重试 3 次未成功，远端桶策略未覆盖新增订单前缀。",
			LastErrorAt:  recoveryTime(now, -2*time.Hour),
			LastSyncAt:   recoveryTime(now, -2*time.Hour),
			Note:         "延迟持续增长按采样首尾对比判定：最后一个采样必须大于第一个采样，不能只凭一个瞬时值声明 lagging。",
			Evidence:     demoRecoveryEvidence("复制目标 · 交易域外部 S3 跨区域复制"),
		},
		{
			ID:               "replication-customer-not-configured",
			Name:             "客户画像分析域跨区域复制",
			StorageKind:      RecoveryStorageExternal,
			StorageKindLabel: RecoveryStorageKindLabel(RecoveryStorageExternal),
			Scope: scope(
				map[RecoveryScopeItem]RecoveryCoverageState{},
				map[RecoveryScopeItem]string{},
			),
			TargetRegion: "ap-southeast-1",
			TargetCloud:  "外部对象存储（客户分析域账户）",
			Mode:         ReplicationModeNone,
			ModeLabel:    ReplicationModeLabel(ReplicationModeNone),
			Status:       ReplicationNotConfigured,
			StatusLabel:  ReplicationStatusLabel(ReplicationNotConfigured),
			StatusReason: "外部存储未登记跨区域复制：责任方尚未确认，这是已确认的未配置，不是采集失败。",
			LagSeconds:   nil,
			LagSamples:   []ReplicationLagSample{},
			LastError:    "",
			LastErrorAt:  nil,
			LastSyncAt:   nil,
			Note:         "未配置复制不等于复制正常：该域没有异地副本，RPO 只能依赖备份。",
			Evidence:     demoRecoveryEvidence("复制目标 · 客户画像分析域"),
		},
		{
			ID:               "replication-finance-not-collected",
			Name:             "财务预发域跨区域复制",
			StorageKind:      RecoveryStorageManaged,
			StorageKindLabel: RecoveryStorageKindLabel(RecoveryStorageManaged),
			Scope:            scope(map[RecoveryScopeItem]RecoveryCoverageState{}, map[RecoveryScopeItem]string{}),
			TargetRegion:     "cn-east-2",
			TargetCloud:      "本地私有云 · RustFS 双集群",
			Mode:             ReplicationModeNone,
			ModeLabel:        ReplicationModeLabel(ReplicationModeNone),
			Status:           ReplicationNotCollected,
			StatusLabel:      ReplicationStatusLabel(ReplicationNotCollected),
			StatusReason:     "复制监控尚未接入：没有采集到该域的延迟采样与最近同步结果，不能推断复制健康。",
			LagSeconds:       nil,
			LagSamples:       []ReplicationLagSample{},
			LastError:        "",
			LastErrorAt:      nil,
			LastSyncAt:       nil,
			Note:             "未采集不是未配置：该域可能已有复制，只是当前没有采集证据。",
			Evidence:         demoRecoveryEvidence("复制目标 · 财务预发域"),
		},
	}
}

// ---------------------------------------------------------------------------
// 演示数据：RPO / RTO
// ---------------------------------------------------------------------------

// demoRecoveryObjectives 构造四个恢复目标：
//   - 托管湖仓：RPO / RTO 全部达标，实测来自最近一次成功的全量演练；
//   - 交易域跨区域复制：RPO 因复制延迟违约，RTO 达标，实测来自最近一次真实故障；
//   - 客户画像分析域：RPO 达标，RTO 从未测量（并写明原因），不可变备份与责任边界都有缺口；
//   - 财务清结算域：RPO / RTO 均违约，实测来自最近一次失败的恢复演练。
func demoRecoveryObjectives() []RecoveryObjective {
	build := func(objective RecoveryObjective) RecoveryObjective {
		objective.StorageKindLabel = RecoveryStorageKindLabel(objective.StorageKind)
		objective.RPOVerdict = RecoveryVerdictFor(objective.RPOTargetSeconds, objective.RPOActualSeconds)
		objective.RTOVerdict = RecoveryVerdictFor(objective.RTOTargetSeconds, objective.RTOActualSeconds)
		objective.RPOVerdictLabel = RecoveryVerdictLabel(objective.RPOVerdict)
		objective.RTOVerdictLabel = RecoveryVerdictLabel(objective.RTOVerdict)
		objective.MeasurementSourceLabel = RecoveryMeasurementSourceLabel(objective.MeasurementSource)
		return objective
	}
	return []RecoveryObjective{
		build(RecoveryObjective{
			ID:                "objective-managed-lakehouse",
			Name:              "托管湖仓核心表恢复目标",
			Scope:             "orders / events / inventory / payment / customer 五张核心表 + Catalog + 权限策略",
			StorageKind:       RecoveryStorageManaged,
			RPOTargetSeconds:  recoveryInt64Ptr(900),
			RPOActualSeconds:  recoveryInt64Ptr(240),
			RTOTargetSeconds:  recoveryInt64Ptr(3600),
			RTOActualSeconds:  recoveryInt64Ptr(1560),
			MeasurementSource: RecoveryMeasurementDrill,
			MeasurementRefID:  "drill-managed-full",
			MeasurementNote:   "实测值来自最近一次成功的全量恢复演练（26 分钟完成，验证项全部通过）。",
			Note:              "RPO / RTO 均在目标内且余量充足；不可变备份已启用并与保留期一致。",
			Evidence:          demoRecoveryEvidence("RPO / RTO · 托管湖仓核心表"),
		}),
		build(RecoveryObjective{
			ID:                "objective-external-trade-lake",
			Name:              "交易域跨区域复制恢复目标",
			Scope:             "外部 S3 跨区域复制 + 远端 Catalog 引用",
			StorageKind:       RecoveryStorageExternal,
			RPOTargetSeconds:  recoveryInt64Ptr(900),
			RPOActualSeconds:  recoveryInt64Ptr(4200),
			RTOTargetSeconds:  recoveryInt64Ptr(7200),
			RTOActualSeconds:  recoveryInt64Ptr(5400),
			MeasurementSource: RecoveryMeasurementIncident,
			MeasurementRefID:  "OPS-2026-1118",
			MeasurementNote:   "实测值来自 2026-11-18 区域网络抖动后的 Failover / Failback 记录；该记录登记在运维工单，尚未接入事故演示域。",
			Note:              "复制延迟持续增长导致 RPO 违约；RTO 达标但不能抵消数据丢失风险。",
			Evidence:          demoRecoveryEvidence("RPO / RTO · 交易域跨区域复制"),
		}),
		build(RecoveryObjective{
			ID:                "objective-customer-analytics",
			Name:              "客户画像分析域恢复目标",
			Scope:             "customer_360 与外部对象存储引用",
			StorageKind:       RecoveryStorageExternal,
			RPOTargetSeconds:  recoveryInt64Ptr(3600),
			RPOActualSeconds:  recoveryInt64Ptr(540),
			RTOTargetSeconds:  recoveryInt64Ptr(7200),
			RTOActualSeconds:  nil,
			MeasurementSource: RecoveryMeasurementIncident,
			MeasurementRefID:  "OPS-2026-1128",
			MeasurementNote:   "RTO 未测量：外部存储从未执行过恢复演练；2026-11-28 的故障只恢复了读取权限，没有执行数据恢复。责任方确认前不安排演练。",
			Note:              "RPO 达标但 RTO 未测量：未测量不得显示为达标，恢复耗时仍然未知。",
			Evidence:          demoRecoveryEvidence("RPO / RTO · 客户画像分析域"),
		}),
		build(RecoveryObjective{
			ID:                "objective-finance-settlement",
			Name:              "财务清结算域恢复目标",
			Scope:             "payment_wide 与清结算宽表",
			StorageKind:       RecoveryStorageManaged,
			RPOTargetSeconds:  recoveryInt64Ptr(900),
			RPOActualSeconds:  recoveryInt64Ptr(5400),
			RTOTargetSeconds:  recoveryInt64Ptr(3600),
			RTOActualSeconds:  recoveryInt64Ptr(7200),
			MeasurementSource: RecoveryMeasurementDrill,
			MeasurementRefID:  "drill-finance-failed",
			MeasurementNote:   "实测值来自最近一次失败的恢复演练（Catalog metadata pointer 恢复失败）。",
			Note:              "RPO / RTO 均违约：失败演练暴露了快照清单与 Catalog 指针恢复顺序问题。",
			Evidence:          demoRecoveryEvidence("RPO / RTO · 财务清结算域"),
		}),
	}
}

// ---------------------------------------------------------------------------
// 演示数据：不可变备份
// ---------------------------------------------------------------------------

// demoImmutabilityStates 构造两条不可变备份状态：
//   - 托管湖仓已启用对象锁并有验证证据；
//   - 外部交易域未启用（远端账户没有对象锁或版本控制证据），显示高风险。
func demoImmutabilityStates(now time.Time) []ImmutabilityState {
	return []ImmutabilityState{
		{
			ID:               "immutability-managed-lakehouse",
			PolicyID:         "backup-managed-lakehouse",
			PolicyName:       "托管湖仓全量 + 增量备份",
			StorageKind:      RecoveryStorageManaged,
			StorageKindLabel: RecoveryStorageKindLabel(RecoveryStorageManaged),
			Enabled:          true,
			Provider:         "RustFS 对象锁（WORM）",
			Mode:             "COMPLIANCE",
			LockUntil:        recoveryTime(now, 35*24*time.Hour),
			Verification:     "对象锁验证报告 OBJ-LOCK-2026-12-03：7 次删除与覆盖尝试全部被拒绝，锁定截止与保留期一致。",
			Verified:         true,
			RiskLevel:        ImmutabilityRiskNone,
			RiskLevelLabel:   ImmutabilityRiskLevelLabel(ImmutabilityRiskNone),
			RiskNote:         "",
			Note:             "不可变备份已启用并验证：删除或覆盖在锁定截止前不可能成功。",
			Evidence:         demoRecoveryEvidence("不可变备份 · 托管湖仓"),
		},
		{
			ID:               "immutability-external-trade-lake",
			PolicyID:         "backup-external-trade-lake",
			PolicyName:       "交易域外部 S3 备份（责任未界定）",
			StorageKind:      RecoveryStorageExternal,
			StorageKindLabel: RecoveryStorageKindLabel(RecoveryStorageExternal),
			Enabled:          false,
			Provider:         "",
			Mode:             "",
			LockUntil:        nil,
			Verification:     "未提供：远端账户没有提供对象锁、版本控制或 WORM 证据。",
			Verified:         false,
			RiskLevel:        ImmutabilityRiskHigh,
			RiskLevelLabel:   ImmutabilityRiskLevelLabel(ImmutabilityRiskHigh),
			RiskNote:         "不可变备份未启用：备份可能被误删或覆盖，恢复点无法保证不可篡改；责任方确认前不能假设备份可用。",
			Note:             "未启用不可变备份是已确认的风险，不是「未采集」：远端账户明确没有登记对象锁。",
			Evidence:         demoRecoveryEvidence("不可变备份 · 交易域外部 S3"),
		},
	}
}

// ---------------------------------------------------------------------------
// 演示数据：Failover / Failback
// ---------------------------------------------------------------------------

// demoFailoverStates 构造两个灾备单元：一个备集群就绪（尚未切换），一个已完成 Failover 与 Failback。
func demoFailoverStates(now time.Time) []FailoverState {
	failoverAt := recoveryTime(now, -15*24*time.Hour)
	failbackAt := recoveryTime(now, -14*24*time.Hour)
	return []FailoverState{
		{
			ID:               "failover-managed-primary",
			Name:             "托管湖仓主集群",
			StorageKind:      RecoveryStorageManaged,
			StorageKindLabel: RecoveryStorageKindLabel(RecoveryStorageManaged),
			Status:           FailoverStandbyReady,
			StatusLabel:      FailoverStatusLabel(FailoverStandbyReady),
			StatusReason:     "温备集群已同步到 42 秒延迟，等待人工批准后才能切换；当前主区域未变化。",
			PrimaryRegion:    "cn-north-1（本地主集群）",
			StandbyRegion:    "cn-east-2（温备集群）",
			LastFailoverAt:   nil,
			LastFailbackAt:   nil,
			ExecutedBy:       "",
			Result:           FailoverResultNotRun,
			ResultLabel:      FailoverResultLabel(FailoverResultNotRun),
			ResultNote:       "备集群就绪不等于已经切换：没有任何 Failover 执行记录。",
			Note:             "Failover 只在人工审批后由值班团队执行；本页只读状态。",
			Evidence:         demoRecoveryEvidence("Failover · 托管湖仓主集群"),
		},
		{
			ID:               "failover-external-trade-lake",
			Name:             "交易域外部存储灾备单元",
			StorageKind:      RecoveryStorageExternal,
			StorageKindLabel: RecoveryStorageKindLabel(RecoveryStorageExternal),
			Status:           FailoverFailedBack,
			StatusLabel:      FailoverStatusLabel(FailoverFailedBack),
			StatusReason:     "2026-11-18 区域网络抖动触发 Failover，11-19 完成 Failback；外部存储备份与恢复责任仍未界定。",
			PrimaryRegion:    "us-east-1（交易域账户 2210）",
			StandbyRegion:    "ap-southeast-1（交易域灾备）",
			LastFailoverAt:   failoverAt,
			LastFailbackAt:   failbackAt,
			ExecutedBy:       "秦溯（平台 SRE 值班）",
			Result:           FailoverResultSucceeded,
			ResultLabel:      FailoverResultLabel(FailoverResultSucceeded),
			ResultNote:       "Failover 与 Failback 都由远端目录团队确认完成；本次只记录结果，不重新执行任何切换。",
			Note:             "已切回原主区域：当前主区域为 us-east-1；外部存储备份责任仍未界定。",
			Evidence:         demoRecoveryEvidence("Failover / Failback · 交易域外部存储"),
		},
	}
}

// ---------------------------------------------------------------------------
// 演示数据：恢复演练
// ---------------------------------------------------------------------------

// recoveryVerificationSeed 是构造验证项的输入。
type recoveryVerificationSeed struct {
	ID     string
	Name   string
	Status RecoveryVerificationStatus
	Detail string
}

// demoVerificationSteps 按固定六项验证清单构造验证结果。
func demoVerificationSteps(seeds []recoveryVerificationSeed, checkedBy string) []RecoveryVerificationStep {
	steps := make([]RecoveryVerificationStep, 0, len(seeds))
	for index, seed := range seeds {
		steps = append(steps, RecoveryVerificationStep{
			ID:          seed.ID,
			Order:       index + 1,
			Name:        seed.Name,
			Status:      seed.Status,
			StatusLabel: RecoveryVerificationStatusLabel(seed.Status),
			Detail:      seed.Detail,
			CheckedBy:   checkedBy,
		})
	}
	return steps
}

// demoDrillVerification 返回六项标准验证清单；status 指定默认状态，
// failed / skipped 指定未通过与跳过的验证项及其原因。
func demoDrillVerification(status RecoveryVerificationStatus, failed map[string]string, skipped map[string]string, checkedBy string) []RecoveryVerificationStep {
	names := map[string]string{
		"verify-catalog-pointer": "Catalog metadata pointer 与表版本一致",
		"verify-data-files":      "数据文件校验和与快照清单一致",
		"verify-permission":      "权限策略恢复后 GRANT 数量一致",
		"verify-pipeline-config": "Pipeline 定义提交版本与恢复点一致",
		"verify-quality-rules":   "质量规则与阈值恢复后一致",
		"verify-query":           "恢复后查询抽样 20 条通过",
	}
	order := []string{
		"verify-catalog-pointer",
		"verify-data-files",
		"verify-permission",
		"verify-pipeline-config",
		"verify-quality-rules",
		"verify-query",
	}
	seeds := make([]recoveryVerificationSeed, 0, len(order))
	for _, id := range order {
		stepStatus := status
		detail := "验证通过：结果与恢复点一致。"
		if status == RecoveryVerificationNotRun {
			detail = "未执行：演练没有开始，没有验证结果。"
		}
		if failedDetail, ok := failed[id]; ok {
			stepStatus = RecoveryVerificationFailed
			detail = failedDetail
		}
		if skippedDetail, ok := skipped[id]; ok {
			stepStatus = RecoveryVerificationSkipped
			detail = skippedDetail
		}
		seeds = append(seeds, recoveryVerificationSeed{ID: id, Name: names[id], Status: stepStatus, Detail: detail})
	}
	return demoVerificationSteps(seeds, checkedBy)
}

// demoDrillIssue 构造一条演练问题。
func demoDrillIssue(id string, severity RecoveryIssueSeverity, description, owner, followUp string) RecoveryDrillIssue {
	return RecoveryDrillIssue{
		ID:            id,
		Severity:      severity,
		SeverityLabel: RecoveryIssueSeverityLabel(severity),
		Description:   description,
		Owner:         owner,
		FollowUp:      followUp,
	}
}

// recoveredObject 构造一个恢复对象。
func recoveredObject(kind, name string, sizeBytes int64) RecoveredObject {
	return RecoveredObject{Kind: kind, Name: name, SizeBytes: recoveryInt64Ptr(sizeBytes)}
}

// finalizeDrill 填充由内容推导的标签与计数，并按起止时间计算耗时：
// 演示数据与测试共用该函数，保证耗时与时间字段不会两处漂移。
func finalizeDrill(drill RecoveryDrill) RecoveryDrill {
	drill.ScopeLabel = RecoveryDrillScopeLabel(drill.Scope)
	drill.ResultLabel = RecoveryDrillResultLabel(drill.Result)
	for index := range drill.Verification {
		drill.Verification[index].StatusLabel = RecoveryVerificationStatusLabel(drill.Verification[index].Status)
		if drill.Verification[index].Order == 0 {
			drill.Verification[index].Order = index + 1
		}
	}
	for index := range drill.Issues {
		drill.Issues[index].SeverityLabel = RecoveryIssueSeverityLabel(drill.Issues[index].Severity)
	}
	passed, failed, _, _ := drill.VerificationCounts()
	drill.VerificationPassed = passed
	drill.VerificationFailed = failed
	drill.RecoveredObjectCount = len(drill.RecoveredObjects)
	if drill.StartedAt != nil && drill.CompletedAt != nil && drill.DurationSeconds == nil {
		duration := int64(drill.CompletedAt.Sub(*drill.StartedAt) / time.Second)
		drill.DurationSeconds = &duration
	}
	return drill
}

// demoDrills 构造四次恢复演练：成功、部分成功、失败、未执行各一次。
func demoDrills(now time.Time) []RecoveryDrill {
	managedPlanned := now.Add(-54 * time.Hour).UTC().Truncate(time.Minute)
	managedStarted := managedPlanned.Add(time.Minute)
	managedCompleted := managedPlanned.Add(27 * time.Minute)

	partialPlanned := now.Add(-13 * 24 * time.Hour).UTC().Truncate(time.Minute)
	partialStarted := partialPlanned.Add(2 * time.Minute)
	partialCompleted := partialPlanned.Add(37 * time.Minute)

	failedPlanned := now.Add(-23 * 24 * time.Hour).UTC().Truncate(time.Minute)
	failedStarted := failedPlanned.Add(5 * time.Minute)
	failedCompleted := failedPlanned.Add(2*time.Hour + 5*time.Minute)

	notRunPlanned := now.Add(7 * 24 * time.Hour).UTC().Truncate(time.Minute)

	return []RecoveryDrill{
		finalizeDrill(RecoveryDrill{
			ID:                "drill-managed-full",
			Name:              "托管湖仓全量恢复演练",
			Scope:             RecoveryDrillScopeFull,
			ScopeNote:         "五张核心表 + Catalog + 权限策略 + Pipeline 配置 + 质量规则 + 血缘 + 快照清单（隔离命名空间）。",
			PlannedAt:         &managedPlanned,
			StartedAt:         &managedStarted,
			CompletedAt:       &managedCompleted,
			Result:            RecoveryDrillSucceeded,
			RecoveryCompleted: true,
			ExecutedBy:        "秦溯（平台 SRE 值班）",
			RecoveredObjects: []RecoveredObject{
				recoveredObject("asset", "fact_orders", 428_600_000_000),
				recoveredObject("asset", "user_events", 816_200_000_000),
				recoveredObject("asset", "inventory_snapshot", 48_300_000_000),
				recoveredObject("asset", "payment_wide", 286_400_000_000),
				recoveredObject("asset", "customer_360", 18_900_000_000),
				recoveredObject("catalog", "lakeview 本地 Catalog metadata", 12_000_000_000),
				recoveredObject("policy-set", "角色 / GRANT / 行列策略导出", 3_000_000_000),
			},
			RecoveredDataBytes: recoveryInt64Ptr(1_920_000_000_000),
			Verification:       demoDrillVerification(RecoveryVerificationPassed, nil, nil, "秦溯"),
			Issues:             []RecoveryDrillIssue{},
			MeasuredRPOSeconds: recoveryInt64Ptr(240),
			MeasuredRTOSeconds: recoveryInt64Ptr(1560),
			SideEffects:        []string{"演练在隔离命名空间与只读副本上执行，未对生产写入路径加压。"},
			ProductionImpact:   false,
			SideEffectNote:     "没有生产影响：演练使用隔离命名空间，生产流量未经过演练集群。",
			Note:               "26 分钟完成恢复，六项验证全部通过；实测 RPO 240 秒、RTO 1560 秒。",
			Evidence:           demoRecoveryEvidence("恢复演练 · 托管湖仓全量"),
		}),
		finalizeDrill(RecoveryDrill{
			ID:                "drill-managed-partial",
			Name:              "托管湖仓权限与质量规则恢复演练",
			Scope:             RecoveryDrillScopePermissionPolicy,
			ScopeNote:         "权限策略 + 质量规则 + 血缘（托管存储，读取生产只读副本）。",
			PlannedAt:         &partialPlanned,
			StartedAt:         &partialStarted,
			CompletedAt:       &partialCompleted,
			Result:            RecoveryDrillPartial,
			RecoveryCompleted: true,
			ExecutedBy:        "何清（财务数据域负责人）",
			RecoveredObjects: []RecoveredObject{
				recoveredObject("policy-set", "角色 / GRANT 导出", 2_400_000_000),
				recoveredObject("quality-rules", "质量规则与阈值", 600_000_000),
				recoveredObject("lineage", "血缘边与列级映射", 1_100_000_000),
				recoveredObject("catalog", "lakeview 本地 Catalog 元数据", 9_000_000_000),
			},
			RecoveredDataBytes: recoveryInt64Ptr(1_600_000_000_000),
			Verification: demoDrillVerification(RecoveryVerificationPassed, map[string]string{
				"verify-permission": "未通过：3 条列级脱敏策略在恢复后未生效，GRANT 数量比恢复点少 3 条。",
			}, nil, "何清"),
			Issues: []RecoveryDrillIssue{
				demoDrillIssue("issue-permission-gap", RecoveryIssueHigh, "恢复后 3 条列级脱敏策略缺失，敏感列在恢复窗口内可被越权读取。", "林可（财务域数据管家）", "补齐脱敏策略并把恢复脚本纳入自动化回归。"),
				demoDrillIssue("issue-drill-script-coverage", RecoveryIssueMedium, "演练脚本没有覆盖脱敏策略校验，验证项漏检。", "秦溯（平台 SRE 值班）", "在验证清单中加入脱敏策略逐项核对。"),
			},
			MeasuredRPOSeconds: recoveryInt64Ptr(300),
			MeasuredRTOSeconds: recoveryInt64Ptr(2100),
			SideEffects:        []string{"演练读取生产只读副本：期间分析查询 P95 从 180 ms 上升到 620 ms。", "恢复过程创建了临时命名空间，演练结束后需要人工清理。"},
			ProductionImpact:   true,
			SideEffectNote:     "生产影响：只读副本压力导致分析查询变慢约 35 分钟，没有影响写入。",
			Note:               "恢复动作跑完，但脱敏策略验证未通过：部分成功不等于恢复完成，问题清单必须保留。",
			Evidence:           demoRecoveryEvidence("恢复演练 · 托管湖仓权限与质量规则"),
		}),
		finalizeDrill(RecoveryDrill{
			ID:                "drill-finance-failed",
			Name:              "财务清结算域恢复演练",
			Scope:             RecoveryDrillScopeCatalogMetadata,
			ScopeNote:         "payment_wide 的 Catalog metadata pointer + 快照清单（预发环境）。",
			PlannedAt:         &failedPlanned,
			StartedAt:         &failedStarted,
			CompletedAt:       &failedCompleted,
			Result:            RecoveryDrillFailed,
			RecoveryCompleted: false,
			ExecutedBy:        "林可（财务域数据管家）",
			RecoveredObjects: []RecoveredObject{
				recoveredObject("catalog", "payment 表元数据（部分）", 4_000_000_000),
				recoveredObject("snapshot-manifest", "payment 快照清单（部分）", 640_000_000_000),
			},
			RecoveredDataBytes: recoveryInt64Ptr(640_000_000_000),
			Verification: demoDrillVerification(RecoveryVerificationPassed, map[string]string{
				"verify-catalog-pointer": "未通过：metadata pointer 恢复到旧版本，表版本与快照清单不一致。",
				"verify-data-files":      "未通过：部分数据文件校验和与快照清单不匹配。",
				"verify-permission":      "未通过：恢复中断后 GRANT 只恢复了一半。",
			}, map[string]string{
				"verify-query": "跳过：Catalog 指针未恢复，无法执行查询抽样。",
			}, "林可"),
			Issues: []RecoveryDrillIssue{
				demoDrillIssue("issue-pointer-order", RecoveryIssueHigh, "恢复顺序错误：先恢复数据文件再恢复 Catalog 指针，导致表版本与快照清单不一致。", "秦溯（平台 SRE 值班）", "按「快照清单 → 数据文件 → Catalog 指针」重排恢复步骤。"),
				demoDrillIssue("issue-partial-grant", RecoveryIssueHigh, "恢复中断后权限只恢复了一半，出现半恢复状态。", "林可（财务域数据管家）", "为权限恢复增加事务化回滚与中断告警。"),
				demoDrillIssue("issue-manifest-missing", RecoveryIssueMedium, "快照清单缺少 2 个历史 manifest，恢复点不完整。", "何清（财务数据域负责人）", "补齐 manifest 备份并核对保留期。"),
			},
			MeasuredRPOSeconds: recoveryInt64Ptr(5400),
			MeasuredRTOSeconds: recoveryInt64Ptr(7200),
			SideEffects:        []string{"演练在预发环境执行，未影响生产；中途失败留下需要人工清理的暂存副本。"},
			ProductionImpact:   false,
			SideEffectNote:     "没有生产影响：演练在预发环境执行，失败后由值班团队清理暂存副本。",
			Note:               "恢复在 2 小时后失败，三项验证未通过：失败演练必须保留问题清单与实测 RPO / RTO。",
			Evidence:           demoRecoveryEvidence("恢复演练 · 财务清结算域"),
		}),
		finalizeDrill(RecoveryDrill{
			ID:                "drill-external-scope-not-run",
			Name:              "交易域外部存储恢复演练（未执行）",
			Scope:             RecoveryDrillScopeFull,
			ScopeNote:         "外部 S3 数据文件 + 远端 Catalog 引用 + 快照清单；责任方尚未确认。",
			PlannedAt:         &notRunPlanned,
			Result:            RecoveryDrillNotRun,
			RecoveryCompleted: false,
			RecoveredObjects:  []RecoveredObject{},
			Verification:      demoDrillVerification(RecoveryVerificationNotRun, nil, nil, ""),
			Issues:            []RecoveryDrillIssue{},
			SideEffects:       []string{},
			ProductionImpact:  false,
			SideEffectNote:    "未执行：没有产生任何副作用。",
			Note:              "未执行：外部存储的备份与恢复责任未界定，先确认责任方再安排演练；不能默认由平台执行。",
			Evidence:          demoRecoveryEvidence("恢复演练 · 交易域外部存储（未执行）"),
		}),
	}
}

// ---------------------------------------------------------------------------
// 演示域初始化
// ---------------------------------------------------------------------------

// demoRecovery 构造恢复演示域。责任边界直接取自步骤 12 的互操作责任矩阵，
// 因此两处责任归属不会漂移；缺失矩阵时责任区块标记为未采集而不是默认归平台。
func demoRecovery(interop map[string]*InteropBoundary, now time.Time) *recoveryDomain {
	overview := RecoveryOverview{
		Note:     "恢复与容灾为内置演示编排：演练不等于真实恢复，未测量不得显示为达标，责任未界定不得默认归平台。",
		Evidence: demoRecoveryEvidence("恢复与容灾概览 · 备份 / 复制 / RPO / RTO / 不可变 / Failover / 责任边界"),
	}
	overview.Backup = collectedRecoveryBlock(BackupState{
		Policies: demoBackupPolicies(
			"s3://rustfs/lakeview/backup/（本地 RustFS 托管桶 · 与步骤 12 存储边界同账户）",
			"s3://trade-lake-prod-apse1/backup/（外部账户 2210 · 跨账户只读引用）",
			now,
		),
		Note: "托管存储七个覆盖类别全部纳入；外部存储的数据文件、Catalog 元数据与快照清单为未界定，权限 / 质量 / 血缘为有意排除。",
	}, demoRecoveryEvidence("备份区块 · 策略 / 覆盖矩阵 / 最近成功与失败"))

	overview.Replication = collectedRecoveryBlock(ReplicationState{
		Targets: demoReplicationTargets(now),
		Note:    "复制状态区分健康、延迟增长、失败、未配置与未采集：未配置与未采集都不能被当作健康。",
	}, demoRecoveryEvidence("复制区块 · 目标区域 / 模式 / 延迟趋势 / 状态"))

	overview.Objectives = collectedRecoveryBlock(RecoveryObjectives{
		Objectives: demoRecoveryObjectives(),
		Note:       "RPO / RTO 判定由目标与实测按规则重新计算：实测超过目标即违约，未测量固定显示未测量。",
	}, demoRecoveryEvidence("RPO / RTO 区块 · 目标 / 实测 / 判定 / 来源"))

	immutability := demoImmutabilityStates(now)
	enabledCount, disabledCount := 0, 0
	for _, state := range immutability {
		if state.Enabled {
			enabledCount++
		} else {
			disabledCount++
		}
	}
	overview.Immutability = collectedRecoveryBlock(ImmutabilityCoverage{
		States:        immutability,
		EnabledCount:  enabledCount,
		DisabledCount: disabledCount,
		Note:          "外部存储未启用不可变备份并显示高风险：未启用是已确认的风险，不是未采集。",
	}, demoRecoveryEvidence("不可变备份区块 · 对象锁 / 锁定截止 / 验证证据"))

	overview.Failover = collectedRecoveryBlock(FailoverCoverage{
		States: demoFailoverStates(now),
		Note:   "备集群就绪不等于已切换；已切回必须同时有 Failover 与 Failback 时间、执行人与结果。",
	}, demoRecoveryEvidence("Failover 区块 · 状态机 / 最近切换与切回 / 当前主区域"))

	managedBoundary := interop["lakeview-iceberg-config"]
	externalBoundary := interop["glue-orders-demo"]
	switch {
	case managedBoundary == nil || managedBoundary.ResponsibilityMatrix.Value == nil:
		overview.Responsibility = missingRecoveryBlock[StorageResponsibility](
			"托管存储的来源连接（lakeview-iceberg-config）没有互操作责任矩阵：无法与步骤 12 对齐，不能默认归给平台。",
			demoRecoveryEvidence("存储责任边界 · 托管来源矩阵未采集"),
		)
	case externalBoundary == nil || externalBoundary.ResponsibilityMatrix.Value == nil:
		overview.Responsibility = missingRecoveryBlock[StorageResponsibility](
			"外部存储的来源连接（glue-orders-demo）没有互操作责任矩阵：无法确认外部存储责任，不能默认归给平台。",
			demoRecoveryEvidence("存储责任边界 · 外部来源矩阵未采集"),
		)
	default:
		responsibility, err := BuildStorageResponsibility(
			managedBoundary.ConnectionID,
			*managedBoundary.ResponsibilityMatrix.Value,
			externalBoundary.ConnectionID,
			*externalBoundary.ResponsibilityMatrix.Value,
			demoRecoveryEvidence("存储责任边界 · 沿用步骤 12 互操作责任矩阵"),
		)
		if err != nil {
			overview.Responsibility = missingRecoveryBlock[StorageResponsibility](
				fmt.Sprintf("无法由步骤 12 的责任矩阵构造存储责任边界：%v", err),
				demoRecoveryEvidence("存储责任边界 · 矩阵构造失败"),
			)
		} else {
			overview.Responsibility = collectedRecoveryBlock(responsibility, responsibility.Evidence)
		}
	}

	return &recoveryDomain{
		overview: overview,
		drills:   demoDrills(now),
		requests: []RecoveryDrillRequest{},
	}
}

// ---------------------------------------------------------------------------
// State 接口
// ---------------------------------------------------------------------------

// RecoveryOverview 返回恢复与容灾概览 Record[RecoveryOverview]。
// 六个区块各自独立 collected + 证据；恢复域未初始化时返回 not-connected。
func (s *State) RecoveryOverview() Record[RecoveryOverview] {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.recovery == nil {
		record, err := NewMissingRecord[RecoveryOverview](
			DataStateNotConnected,
			"恢复与容灾演示域尚未初始化：控制面没有挂载恢复演示数据",
			demoRecoveryEvidence("恢复与容灾概览 · 演示域未初始化"),
		)
		if err != nil {
			return Record[RecoveryOverview]{State: DataStateCollectionFailed, Evidence: demoRecoveryEvidence("恢复与容灾概览 · 构造失败"), Reason: err.Error()}
		}
		return record
	}
	overview := cloneRecoveryOverview(s.recovery.overview)
	return NewRecord(&overview, overview.Evidence)
}

// RecoveryDrills 返回恢复演练列表 Collection[RecoveryDrill]（按演示编排顺序，最多 limit 条）。
// limit 必须是 1..50；恢复域未初始化时返回 not-connected。
func (s *State) RecoveryDrills(limit int) (Collection[RecoveryDrill], error) {
	if limit < MinRecoveryDrillLimit || limit > MaxRecoveryDrillLimit {
		return Collection[RecoveryDrill]{}, fmt.Errorf("limit 必须是 %d 到 %d 之间的整数，收到 %d：%w", MinRecoveryDrillLimit, MaxRecoveryDrillLimit, limit, ErrRecoveryQueryInvalid)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.recovery == nil {
		return NewMissingCollection[RecoveryDrill](
			DataStateNotConnected,
			"恢复与容灾演示域尚未初始化：控制面没有挂载恢复演示数据",
			demoRecoveryEvidence("恢复演练列表 · 演示域未初始化"),
		)
	}
	items := s.recovery.drills
	if len(items) > limit {
		items = items[:limit]
	}
	out := make([]RecoveryDrill, len(items))
	for index, drill := range items {
		out[index] = cloneRecoveryDrill(drill)
	}
	return NewCollection(out, demoRecoveryEvidence("恢复演练列表 · 范围 / 时间 / 耗时 / 结果 / 验证项 / 问题 / 实测 RPO / RTO")), nil
}

// RecoveryDrillRequests 返回已登记的演练申请副本，供测试与后续审批页使用。
func (s *State) RecoveryDrillRequests() []RecoveryDrillRequest {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.recovery == nil {
		return []RecoveryDrillRequest{}
	}
	out := make([]RecoveryDrillRequest, len(s.recovery.requests))
	for index, request := range s.recovery.requests {
		out[index] = cloneRecoveryDrillRequest(request)
	}
	return out
}

// CreateRecoveryDrillRequest 登记一条待审批的恢复演练申请。
//
// 安全边界：本函数只会生成 requiresApproval=true、executed=false、state=pending 的记录，
// 不会调用备份 / 恢复执行器、不会触发 Failover 或 Failback、不会回滚任何数据，
// 也不会把申请标记为已执行（路线图 12.3）。
func (s *State) CreateRecoveryDrillRequest(input RecoveryDrillRequestInput) (RecoveryDrillRequest, error) {
	if err := ValidateRecoveryDrillRequest(input); err != nil {
		return RecoveryDrillRequest{}, err
	}
	scope := RecoveryDrillScope(strings.TrimSpace(string(input.Scope)))
	reason := strings.TrimSpace(input.Reason)
	now := time.Now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.recovery == nil {
		return RecoveryDrillRequest{}, errors.New("恢复与容灾演示域尚未初始化：无法登记演练申请")
	}
	s.recovery.requestSeq++
	request := RecoveryDrillRequest{
		RequestID:        fmt.Sprintf("drreq-%d", s.recovery.requestSeq),
		Scope:            scope,
		ScopeLabel:       RecoveryDrillScopeLabel(scope),
		Reason:           reason,
		RequestedAt:      now,
		RequiresApproval: true,
		Executed:         false,
		State:            RecoveryRequestPending,
		Impact:           buildRecoveryDrillRequestImpact(scope),
		RiskNotes:        recoveryDrillRequestRiskNotes(scope),
		ExecutionNote:    RecoveryDrillRequestPendingNote,
		Note:             "申请只登记在本控制面内存中，重启后回到演示初始状态；申请登记不会产生任何执行结果。",
		Evidence:         demoRecoveryEvidence("恢复演练申请 · " + RecoveryDrillScopeLabel(scope)),
	}
	s.recovery.requests = append(s.recovery.requests, cloneRecoveryDrillRequest(request))
	return cloneRecoveryDrillRequest(request), nil
}

// buildRecoveryDrillRequestImpact 构造申请影响范围：只描述范围、涉及系统与风险，不执行任何动作。
func buildRecoveryDrillRequestImpact(scope RecoveryDrillScope) RecoveryDrillRequestImpact {
	impact := RecoveryDrillRequestImpact{
		Scope:                   scope,
		ScopeLabel:              RecoveryDrillScopeLabel(scope),
		IncludesManagedStorage:  true,
		IncludesExternalStorage: false,
		AffectedSystems:         []string{},
		ExecutionBoundary:       RecoveryDrillRequestPendingNote,
		ImpactNote:              "影响范围来自演示编排的恢复域，不代表已经执行任何恢复动作。",
		Evidence:                demoRecoveryEvidence("演练申请影响 · " + RecoveryDrillScopeLabel(scope)),
	}
	switch scope {
	case RecoveryDrillScopeFull:
		impact.IncludesExternalStorage = true
		impact.AffectedSystems = []string{"备份链路", "本地 Catalog", "Flink / Pipeline 配置", "权限策略", "质量规则", "血缘元数据", "外部 S3 只读引用", "温备集群"}
		impact.ProductionImpactRisk = "全量演练可能触发 Failover：切换窗口内生产读写会短暂中断，必须人工审批并通知数据 Owner。"
		impact.EstimatedDurationNote = "预计 30–90 分钟（参照最近成功演练 26 分钟；外部存储范围未演练过，耗时未知）。"
	case RecoveryDrillScopeCatalogMetadata:
		impact.AffectedSystems = []string{"本地 Catalog", "metadata pointer 与表版本"}
		impact.ProductionImpactRisk = "恢复 Catalog 元数据会短暂锁定表：期间新提交可能排队或失败。"
		impact.EstimatedDurationNote = "预计 10–20 分钟（失败演练暴露了恢复顺序问题，需先修正脚本）。"
	case RecoveryDrillScopeDataFiles:
		impact.AffectedSystems = []string{"Iceberg 数据文件", "快照清单"}
		impact.ProductionImpactRisk = "数据文件恢复可能覆盖当前快照引用：必须先冻结写入并确认恢复点。"
		impact.EstimatedDurationNote = "预计 30–120 分钟（取决于数据量；演示未给真实估算）。"
	case RecoveryDrillScopePermissionPolicy:
		impact.AffectedSystems = []string{"角色 / GRANT", "行列脱敏策略"}
		impact.ProductionImpactRisk = "权限策略恢复可能改变现有授权：恢复后必须逐项核对 GRANT 与脱敏策略数量。"
		impact.EstimatedDurationNote = "预计 5–15 分钟（参照部分成功演练的 35 分钟总耗时）。"
	case RecoveryDrillScopeFailoverFailback:
		impact.IncludesExternalStorage = false
		impact.AffectedSystems = []string{"温备集群", "DNS / 路由", "Flink 作业", "StarRocks 查询入口"}
		impact.ProductionImpactRisk = "Failover 演练会切换生产主区域：即使演练也可能影响真实流量，必须人工审批并准备 Failback 方案。"
		impact.EstimatedDurationNote = "预计 15–60 分钟（含 Failback；参照 2026-11-18 真实故障的 90 分钟 RTO）。"
	}
	return impact
}

// recoveryDrillRequestRiskNotes 返回申请风险提示：执行边界、演练与真实恢复的区别、责任边界。
func recoveryDrillRequestRiskNotes(scope RecoveryDrillScope) []string {
	notes := []string{
		"只登记申请：不会执行恢复、Failover、Failback 或数据回滚。",
		RecoveryDrillRequestRiskNote,
		RecoveryDrillRequestScopeRiskNote,
	}
	if scope == RecoveryDrillScopeFull || scope == RecoveryDrillScopeFailoverFailback {
		notes = append(notes, "该范围涉及生产主区域或外部存储：切换与恢复可能影响真实流量，必须完成审批与通知。")
	}
	if scope == RecoveryDrillScopeFull {
		notes = append(notes, RecoveryDrillRequestResponsibilityRiskNote)
	}
	return notes
}

// ---------------------------------------------------------------------------
// 深拷贝
// ---------------------------------------------------------------------------

func cloneRecoveryBlock[T any](in RecoveryBlock[T], cloneValue func(T) T) RecoveryBlock[T] {
	out := in
	if in.Value != nil {
		value := cloneValue(*in.Value)
		out.Value = &value
	}
	return out
}

func cloneRecoveryOverview(in RecoveryOverview) RecoveryOverview {
	out := in
	out.Backup = cloneRecoveryBlock(in.Backup, cloneBackupState)
	out.Replication = cloneRecoveryBlock(in.Replication, cloneReplicationState)
	out.Objectives = cloneRecoveryBlock(in.Objectives, cloneRecoveryObjectives)
	out.Immutability = cloneRecoveryBlock(in.Immutability, cloneImmutabilityCoverage)
	out.Failover = cloneRecoveryBlock(in.Failover, cloneFailoverCoverage)
	out.Responsibility = cloneRecoveryBlock(in.Responsibility, cloneStorageResponsibility)
	return out
}

func cloneRecoveryScope(in []RecoveryScopeEntry) []RecoveryScopeEntry {
	out := make([]RecoveryScopeEntry, len(in))
	copy(out, in)
	return out
}

func cloneBackupState(in BackupState) BackupState {
	out := in
	out.Policies = make([]BackupPolicy, len(in.Policies))
	for index, policy := range in.Policies {
		out.Policies[index] = policy
		out.Policies[index].Scope = cloneRecoveryScope(policy.Scope)
		out.Policies[index].LastSuccessAt = cloneTimePtr(policy.LastSuccessAt)
		out.Policies[index].LastSuccessSizeBytes = cloneInt64Ptr(policy.LastSuccessSizeBytes)
		out.Policies[index].LastSuccessObjectCount = cloneIntPtr(policy.LastSuccessObjectCount)
		out.Policies[index].IntervalSeconds = cloneIntPtr(policy.IntervalSeconds)
		out.Policies[index].RetentionDays = cloneIntPtr(policy.RetentionDays)
		out.Policies[index].LastFailureAt = cloneTimePtr(policy.LastFailureAt)
	}
	return out
}

func cloneIntPtr(in *int) *int {
	if in == nil {
		return nil
	}
	value := *in
	return &value
}

func cloneInt64Ptr(in *int64) *int64 {
	if in == nil {
		return nil
	}
	value := *in
	return &value
}

func cloneReplicationState(in ReplicationState) ReplicationState {
	out := in
	out.Targets = make([]ReplicationTarget, len(in.Targets))
	for index, target := range in.Targets {
		out.Targets[index] = target
		out.Targets[index].Scope = cloneRecoveryScope(target.Scope)
		out.Targets[index].LagSamples = append([]ReplicationLagSample{}, target.LagSamples...)
		out.Targets[index].LastErrorAt = cloneTimePtr(target.LastErrorAt)
		out.Targets[index].LastSyncAt = cloneTimePtr(target.LastSyncAt)
		out.Targets[index].LagSeconds = cloneInt64Ptr(target.LagSeconds)
	}
	return out
}

func cloneRecoveryObjectives(in RecoveryObjectives) RecoveryObjectives {
	out := in
	out.Objectives = make([]RecoveryObjective, len(in.Objectives))
	for index, objective := range in.Objectives {
		out.Objectives[index] = objective
		out.Objectives[index].RPOTargetSeconds = cloneInt64Ptr(objective.RPOTargetSeconds)
		out.Objectives[index].RPOActualSeconds = cloneInt64Ptr(objective.RPOActualSeconds)
		out.Objectives[index].RTOTargetSeconds = cloneInt64Ptr(objective.RTOTargetSeconds)
		out.Objectives[index].RTOActualSeconds = cloneInt64Ptr(objective.RTOActualSeconds)
	}
	return out
}

func cloneImmutabilityCoverage(in ImmutabilityCoverage) ImmutabilityCoverage {
	out := in
	out.States = make([]ImmutabilityState, len(in.States))
	for index, state := range in.States {
		out.States[index] = state
		out.States[index].LockUntil = cloneTimePtr(state.LockUntil)
	}
	return out
}

func cloneFailoverCoverage(in FailoverCoverage) FailoverCoverage {
	out := in
	out.States = make([]FailoverState, len(in.States))
	for index, state := range in.States {
		out.States[index] = state
		out.States[index].LastFailoverAt = cloneTimePtr(state.LastFailoverAt)
		out.States[index].LastFailbackAt = cloneTimePtr(state.LastFailbackAt)
	}
	return out
}

func cloneStorageResponsibility(in StorageResponsibility) StorageResponsibility {
	out := in
	out.Rows = append([]StorageResponsibilityRow{}, in.Rows...)
	return out
}

func cloneRecoveryDrill(in RecoveryDrill) RecoveryDrill {
	out := in
	out.PlannedAt = cloneTimePtr(in.PlannedAt)
	out.StartedAt = cloneTimePtr(in.StartedAt)
	out.CompletedAt = cloneTimePtr(in.CompletedAt)
	out.DurationSeconds = cloneInt64Ptr(in.DurationSeconds)
	out.MeasuredRPOSeconds = cloneInt64Ptr(in.MeasuredRPOSeconds)
	out.MeasuredRTOSeconds = cloneInt64Ptr(in.MeasuredRTOSeconds)
	out.RecoveredDataBytes = cloneInt64Ptr(in.RecoveredDataBytes)
	out.RecoveredObjects = make([]RecoveredObject, len(in.RecoveredObjects))
	for index, object := range in.RecoveredObjects {
		out.RecoveredObjects[index] = object
		out.RecoveredObjects[index].SizeBytes = cloneInt64Ptr(object.SizeBytes)
	}
	out.Verification = append([]RecoveryVerificationStep{}, in.Verification...)
	out.Issues = append([]RecoveryDrillIssue{}, in.Issues...)
	out.SideEffects = append([]string{}, in.SideEffects...)
	return out
}

func cloneRecoveryDrillRequest(in RecoveryDrillRequest) RecoveryDrillRequest {
	out := in
	out.Impact.AffectedSystems = append([]string{}, in.Impact.AffectedSystems...)
	out.RiskNotes = append([]string{}, in.RiskNotes...)
	return out
}
