package control

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// 步骤 22 · AI 资产治理：模型、Agent、工具、调用、Token、敏感暴露、配置变更与端到端血缘
// （路线图 5.1.7、7.2、8）。
//
// 三个按需 GET（都不进入 2 秒一次的 SSE 快照）：
//
//	GET /api/v1/ai/assets             → Collection[AIAssetSummary]
//	GET /api/v1/ai/assets/{id}        → Record[AIAssetDetail]
//	GET /api/v1/assets/{id}/ai        → Record[AssetAIContext]
//
// 语义边界：
//   - 证据先于结论：全部数据来自内置 AI 资产演示数据，origin=demo、
//     source=内置 AI 资产演示数据、observedAt 为空、isEstimate=true；
//   - 未采集不等于 0，也不等于安全：策略未采集（not-collected）时风险等级只能是
//     undetermined，界面必须写明「不能视为已安全」；
//   - 低置信度自动分类只能作为复核建议，不能当作确定结论；
//   - Token 与成本都是估算：成本类别固定 model-inference、isEstimate=true、isBill=false，
//     并按步骤 14 的估算延迟口径披露（不是账单）；
//   - 样本不足（insufficient-samples）时不给错误率与成本，避免用小样本编造稳定性结论；
//   - 不伪造分布式追踪：traceState 恒为 field-match，载荷里不存在 traceId 字段，
//     执行节点只是「同一批字段被多次记录」，不代表一次请求的因果传播；
//   - 不新增独立 AI 导航（路线图 7.2）：AI 资产是湖仓资产的扩展类型，通过资产页签呈现。
//
// 与既有底座的关系：
//   - 敏感分类、策略四态与低置信度阈值复用 access.go（SensitiveClassification /
//     PolicyDisplayState / IsLowConfidence）；
//   - 成本类别与估算延迟复用 costs.go（CostCategoryModelInference）；
//   - traceState 与「字段匹配关联 · 非分布式 Trace」标签复用 history.go；
//   - 血缘节点类型与节点元数据复用 lineage.go，链路上的血缘边直接取自演示血缘图；
//   - Agent 消费者与语义指标 ID 复用 semantics.go（指标必须真实存在）；
//   - 关联证据的两级因果标注复用 incidents.go（IncidentEvidenceConfidence）。

// ---------------------------------------------------------------------------
// 常量
// ---------------------------------------------------------------------------

const (
	// AIAssetsDemoSource 是本步骤全部演示数据的固定来源标签。
	AIAssetsDemoSource = "内置 AI 资产演示数据"

	// AITokenCostNote 说明 Token 与成本的估算口径。
	AITokenCostNote = "Token 与成本均为估算口径：调用量、Token 与延迟来自内置演示编排，" +
		"成本按假设单价推算，不是账单；model-inference 类别估算延迟 1 小时，真实账单最长可能延迟 72 小时。"
	// AISensitiveExposureNote 说明敏感暴露的判定口径。
	AISensitiveExposureNote = "敏感暴露按敏感分类与行 / 列策略覆盖判定：分类未采集或策略未采集时不能视为已安全；" +
		"低置信度分类只作为建议，不是确定结论。"
	// AILowConfidenceNote 说明低置信度分类的边界。
	AILowConfidenceNote = "低置信度自动分类只能作为复核建议：它不能当作确定结论，也不能说明敏感列已被完整识别。"
	// AIPolicyNotCollectedNote 说明策略未采集时的边界。
	AIPolicyNotCollectedNote = "策略未采集：无法确认行过滤与列脱敏是否覆盖敏感列，不能视为已安全。"
	// AITraceBoundaryNote 说明执行 Trace 的关联语义。
	AITraceBoundaryNote = TraceStateLabel + "：本控制面没有接入分布式追踪，不产生 traceId，" +
		"执行节点按字段相等关联，时间顺序来自节点自身的记录时间，不代表同一次请求的因果传播。"
	// AITraceMatchFields 是执行节点的字段匹配依据。
	AITraceMatchFields = "aiAssetId, requestKey"
	// AIInsufficientSamplesNote 说明样本不足时的口径。
	AIInsufficientSamplesNote = "样本不足：调用样本少于最小样本量，错误率与成本估算不给出，避免用小样本编造稳定性结论。"
	// AIDeprecatedStillCalledNote 说明弃用资产的调用边界。
	AIDeprecatedStillCalledNote = "已弃用但仍被调用：弃用不等于已下线，调用量大于 0 说明仍有真实消费者，迁移完成前不能直接下线。"
	// AIReferenceOnlyEndpointNote 说明只作为血缘终点的服务端点。
	AIReferenceOnlyEndpointNote = "该服务端点只作为端到端血缘的终点出现，尚未纳入本次 AI 资产登记范围。"
	// AIDataNotCollectedReason 说明资产没有 AI 治理上下文的原因。
	AIDataNotCollectedReason = "已采集：当前没有任何已登记的模型或 Agent 直接消费该资产，因此没有 AI 治理上下文；" +
		"这不等于该资产从未被 AI 使用，消费者采集范围仍以内置演示编排为准。"
	// AILineageNotCollectedReason 说明下游没有 AI 节点时的原因。
	AILineageNotCollectedReason = "已采集：该资产的下游血缘中没有已登记的模型、Agent、特征表或服务端点。"
	// MinAIAssetCallSamples 是给出错误率与成本估算所需的最小调用样本量。
	MinAIAssetCallSamples int64 = 500
)

// ---------------------------------------------------------------------------
// 枚举
// ---------------------------------------------------------------------------

// AIAssetKind 是 AI 资产类型（路线图 5.1.7「模型、模型版本、特征表、向量索引、函数和服务端点」）。
type AIAssetKind string

const (
	AIAssetModel        AIAssetKind = "model"
	AIAssetAgent        AIAssetKind = "agent"
	AIAssetTool         AIAssetKind = "tool"
	AIAssetVectorIndex  AIAssetKind = "vector-index"
	AIAssetFeatureTable AIAssetKind = "feature-table"
	AIAssetFunction     AIAssetKind = "function"
	AIAssetEndpoint     AIAssetKind = "endpoint"
)

// AIAssetKinds 按模型 → 端点的展示顺序列出全部 AI 资产类型。
func AIAssetKinds() []AIAssetKind {
	return []AIAssetKind{
		AIAssetModel,
		AIAssetAgent,
		AIAssetTool,
		AIAssetVectorIndex,
		AIAssetFeatureTable,
		AIAssetFunction,
		AIAssetEndpoint,
	}
}

// Valid 判断 AI 资产类型是否属于受支持枚举。
func (k AIAssetKind) Valid() bool {
	for _, candidate := range AIAssetKinds() {
		if candidate == k {
			return true
		}
	}
	return false
}

// AIAssetStatus 是 AI 资产的生命周期状态。
type AIAssetStatus string

const (
	AIAssetActive        AIAssetStatus = "active"
	AIAssetDeprecated    AIAssetStatus = "deprecated"
	AIAssetPendingReview AIAssetStatus = "pending-review"
	AIAssetNotConfigured AIAssetStatus = "not-configured"
)

// AIAssetStatuses 按 active → not-configured 的顺序列出全部状态。
func AIAssetStatuses() []AIAssetStatus {
	return []AIAssetStatus{AIAssetActive, AIAssetDeprecated, AIAssetPendingReview, AIAssetNotConfigured}
}

// Valid 判断 AI 资产状态是否属于受支持枚举。
func (s AIAssetStatus) Valid() bool {
	for _, candidate := range AIAssetStatuses() {
		if candidate == s {
			return true
		}
	}
	return false
}

// AIPolicyCoverage 是敏感列的行 / 列策略覆盖四态。
// not-collected 表示没有采集到策略结果，绝不等于「没有策略」或「已安全」。
type AIPolicyCoverage string

const (
	AIPolicyCovered      AIPolicyCoverage = "covered"
	AIPolicyPartial      AIPolicyCoverage = "partial"
	AIPolicyUncovered    AIPolicyCoverage = "uncovered"
	AIPolicyNotCollected AIPolicyCoverage = "not-collected"
)

// AIPolicyCoverages 按已覆盖 → 未采集的顺序列出全部策略覆盖状态。
func AIPolicyCoverages() []AIPolicyCoverage {
	return []AIPolicyCoverage{AIPolicyCovered, AIPolicyPartial, AIPolicyUncovered, AIPolicyNotCollected}
}

// Valid 判断策略覆盖状态是否属于受支持枚举。
func (c AIPolicyCoverage) Valid() bool {
	for _, candidate := range AIPolicyCoverages() {
		if candidate == c {
			return true
		}
	}
	return false
}

// AIRiskLevel 是敏感暴露风险等级。undetermined 表示证据不足，不能按低风险处理。
type AIRiskLevel string

const (
	AIRiskLow          AIRiskLevel = "low"
	AIRiskMedium       AIRiskLevel = "medium"
	AIRiskHigh         AIRiskLevel = "high"
	AIRiskCritical     AIRiskLevel = "critical"
	AIRiskUndetermined AIRiskLevel = "undetermined"
)

// AIRiskLevels 按低风险 → 无法判定的顺序列出全部等级。
func AIRiskLevels() []AIRiskLevel {
	return []AIRiskLevel{AIRiskLow, AIRiskMedium, AIRiskHigh, AIRiskCritical, AIRiskUndetermined}
}

// Valid 判断风险等级是否属于受支持枚举。
func (r AIRiskLevel) Valid() bool {
	for _, candidate := range AIRiskLevels() {
		if candidate == r {
			return true
		}
	}
	return false
}

// RequiresAttention 表示该等级需要在治理视图中优先处理（含证据不足）。
func (r AIRiskLevel) RequiresAttention() bool {
	return r == AIRiskHigh || r == AIRiskCritical || r == AIRiskUndetermined
}

// AISampleState 是调用样本状态。insufficient-samples 与 not-collected 都不能当作 0。
type AISampleState string

const (
	AISampleSufficient   AISampleState = "sufficient"
	AISampleInsufficient AISampleState = "insufficient-samples"
	AISampleNotCollected AISampleState = "not-collected"
)

// AISampleStates 按充足 → 未采集的顺序列出全部样本状态。
func AISampleStates() []AISampleState {
	return []AISampleState{AISampleSufficient, AISampleInsufficient, AISampleNotCollected}
}

// Valid 判断样本状态是否属于受支持枚举。
func (s AISampleState) Valid() bool {
	for _, candidate := range AISampleStates() {
		if candidate == s {
			return true
		}
	}
	return false
}

// AITraceNodeKind 是执行节点类型：工具调用、数据读取、模型调用与返回。
type AITraceNodeKind string

const (
	AITraceToolCall  AITraceNodeKind = "tool-call"
	AITraceDataRead  AITraceNodeKind = "data-read"
	AITraceModelCall AITraceNodeKind = "model-call"
	AITraceReturn    AITraceNodeKind = "return"
)

// AITraceNodeKinds 按执行顺序列出全部节点类型。
func AITraceNodeKinds() []AITraceNodeKind {
	return []AITraceNodeKind{AITraceToolCall, AITraceDataRead, AITraceModelCall, AITraceReturn}
}

// Valid 判断执行节点类型是否属于受支持枚举。
func (k AITraceNodeKind) Valid() bool {
	for _, candidate := range AITraceNodeKinds() {
		if candidate == k {
			return true
		}
	}
	return false
}

// AITraceNodeStatus 是执行节点状态。
type AITraceNodeStatus string

const (
	AITraceStatusOK      AITraceNodeStatus = "ok"
	AITraceStatusError   AITraceNodeStatus = "error"
	AITraceStatusSkipped AITraceNodeStatus = "skipped"
)

// AITraceNodeStatuses 列出全部执行节点状态。
func AITraceNodeStatuses() []AITraceNodeStatus {
	return []AITraceNodeStatus{AITraceStatusOK, AITraceStatusError, AITraceStatusSkipped}
}

// Valid 判断执行节点状态是否属于受支持枚举。
func (s AITraceNodeStatus) Valid() bool {
	for _, candidate := range AITraceNodeStatuses() {
		if candidate == s {
			return true
		}
	}
	return false
}

// AIConfigChangeKind 是配置变更项类型。
type AIConfigChangeKind string

const (
	AIConfigModelVersion AIConfigChangeKind = "model-version"
	AIConfigToolSet      AIConfigChangeKind = "tool-set"
	AIConfigSystemPrompt AIConfigChangeKind = "system-prompt"
	AIConfigSemanticView AIConfigChangeKind = "semantic-view"
	AIConfigDataObject   AIConfigChangeKind = "data-object"
	AIConfigLifecycle    AIConfigChangeKind = "lifecycle"
)

// AIConfigChangeKinds 按模型版本 → 生命周期的顺序列出全部变更项类型。
func AIConfigChangeKinds() []AIConfigChangeKind {
	return []AIConfigChangeKind{
		AIConfigModelVersion,
		AIConfigToolSet,
		AIConfigSystemPrompt,
		AIConfigSemanticView,
		AIConfigDataObject,
		AIConfigLifecycle,
	}
}

// Valid 判断变更项类型是否属于受支持枚举。
func (k AIConfigChangeKind) Valid() bool {
	for _, candidate := range AIConfigChangeKinds() {
		if candidate == k {
			return true
		}
	}
	return false
}

// AIGovernanceFlag 是治理标记，用于列表与步骤 23 的聚合视图。
type AIGovernanceFlag string

const (
	AIGovernanceDeprecatedStillCalled AIGovernanceFlag = "deprecated-still-called"
	AIGovernancePolicyNotCollected    AIGovernanceFlag = "policy-not-collected"
	AIGovernanceLowConfidenceOnly     AIGovernanceFlag = "low-confidence-only"
	AIGovernanceInsufficientSamples   AIGovernanceFlag = "insufficient-samples"
	AIGovernanceSensitiveExposure     AIGovernanceFlag = "sensitive-exposure"
	AIGovernanceNoConfiguration       AIGovernanceFlag = "not-configured"
)

// AIGovernanceFlags 按「弃用仍调用 → 未配置」的优先级列出全部治理标记。
func AIGovernanceFlags() []AIGovernanceFlag {
	return []AIGovernanceFlag{
		AIGovernanceDeprecatedStillCalled,
		AIGovernancePolicyNotCollected,
		AIGovernanceLowConfidenceOnly,
		AIGovernanceInsufficientSamples,
		AIGovernanceSensitiveExposure,
		AIGovernanceNoConfiguration,
	}
}

// Valid 判断治理标记是否属于受支持枚举。
func (f AIGovernanceFlag) Valid() bool {
	for _, candidate := range AIGovernanceFlags() {
		if candidate == f {
			return true
		}
	}
	return false
}

// AIGovernanceFlagNote 返回治理标记的固定说明。
func AIGovernanceFlagNote(flag AIGovernanceFlag) string {
	switch flag {
	case AIGovernanceDeprecatedStillCalled:
		return AIDeprecatedStillCalledNote
	case AIGovernancePolicyNotCollected:
		return AIPolicyNotCollectedNote
	case AIGovernanceLowConfidenceOnly:
		return "只有低置信度分类且没有任何策略覆盖：按高风险建议处理，必须人工复核分类后再定级。"
	case AIGovernanceInsufficientSamples:
		return AIInsufficientSamplesNote
	case AIGovernanceSensitiveExposure:
		return "该 AI 资产访问了敏感列（或无法判定是否访问），需要在权限与访问页签核对行列策略。"
	case AIGovernanceNoConfiguration:
		return "该 AI 资产尚未完成治理配置（状态 not-configured）：不能按已纳管资产对待。"
	default:
		return "未知治理标记"
	}
}

// AIGovernanceFlagNoteFor 把多个治理标记拼成一句可读说明。
func AIGovernanceFlagNoteFor(flags []AIGovernanceFlag) string {
	if len(flags) == 0 {
		return "未发现治理标记：敏感分类与策略均已采集，且样本充足。"
	}
	parts := make([]string, 0, len(flags))
	for _, flag := range flags {
		parts = append(parts, AIGovernanceFlagNote(flag))
	}
	return strings.Join(parts, " ")
}

// ---------------------------------------------------------------------------
// 领域模型：调用、Token 与成本
// ---------------------------------------------------------------------------

// AITokenUsage 是 Token 用量。TotalTokens 必须等于输入 + 输出，不能各算一套。
type AITokenUsage struct {
	InputTokens  int64 `json:"inputTokens"`
	OutputTokens int64 `json:"outputTokens"`
	TotalTokens  int64 `json:"totalTokens"`
}

// Validate 校验 Token 分项与合计的一致性。
func (t AITokenUsage) Validate() error {
	if t.InputTokens < 0 || t.OutputTokens < 0 {
		return errors.New("Token 分项不能为负")
	}
	if t.TotalTokens != t.InputTokens+t.OutputTokens {
		return fmt.Errorf("Token 合计 %d 不等于输入 %d + 输出 %d", t.TotalTokens, t.InputTokens, t.OutputTokens)
	}
	return nil
}

// AICostEstimate 是模型调用的成本估算（model-inference 类别，非账单）。
type AICostEstimate struct {
	Category       CostCategory  `json:"category"`
	Basis          CostBasisKind `json:"basis"`
	AmountCNY      float64       `json:"amountCny"`
	Currency       string        `json:"currency"`
	IsEstimate     bool          `json:"isEstimate"`
	IsBill         bool          `json:"isBill"`
	PricingBasis   string        `json:"pricingBasis"`
	DelayHours     int           `json:"delayHours"`
	DelayNote      string        `json:"delayNote"`
	NonBillingNote string        `json:"nonBillingNote"`
	Note           string        `json:"note,omitempty"`
	Evidence       EvidenceMeta  `json:"evidence"`
}

// Validate 校验成本估算口径：类别、口径、估算标记与延迟说明缺一不可。
func (c AICostEstimate) Validate() error {
	if c.Category != CostCategoryModelInference {
		return fmt.Errorf("AI 调用成本类别必须是 %q，得到 %q", CostCategoryModelInference, c.Category)
	}
	if c.Basis != CostBasisEstimate {
		return fmt.Errorf("AI 调用成本口径必须是 %q，得到 %q", CostBasisEstimate, c.Basis)
	}
	if !c.IsEstimate {
		return errors.New("AI 调用成本必须标记 isEstimate=true")
	}
	if c.IsBill {
		return errors.New("AI 调用成本不是账单，isBill 必须为 false")
	}
	if math.IsNaN(c.AmountCNY) || math.IsInf(c.AmountCNY, 0) || c.AmountCNY < 0 {
		return errors.New("AI 调用成本金额必须是有限的非负数")
	}
	if strings.TrimSpace(c.Currency) == "" {
		return errors.New("AI 调用成本必须声明币种")
	}
	if strings.TrimSpace(c.PricingBasis) == "" {
		return errors.New("AI 调用成本必须声明估算单价依据")
	}
	if c.DelayHours != CostCategoryEstimateDelayHours(CostCategoryModelInference) {
		return fmt.Errorf("AI 调用成本估算延迟必须是 %d 小时，得到 %d",
			CostCategoryEstimateDelayHours(CostCategoryModelInference), c.DelayHours)
	}
	if strings.TrimSpace(c.DelayNote) == "" || strings.TrimSpace(c.NonBillingNote) == "" {
		return errors.New("AI 调用成本必须同时说明数据延迟与非账单口径")
	}
	if !c.Evidence.Valid() {
		return fmt.Errorf("AI 调用成本证据非法：%+v", c.Evidence)
	}
	return nil
}

// AICallMetrics 是调用与成本分块。
// 样本不足或未采集时分项用 null 表达，绝不写成 0。
type AICallMetrics struct {
	State        DataState       `json:"state"`
	SampleState  AISampleState   `json:"sampleState"`
	Reason       string          `json:"reason,omitempty"`
	Window       string          `json:"window"`
	CallCount    *int64          `json:"callCount"`
	MinSamples   int64           `json:"minSamples"`
	Tokens       *AITokenUsage   `json:"tokens"`
	LatencyP50Ms *float64        `json:"latencyP50Ms"`
	LatencyP95Ms *float64        `json:"latencyP95Ms"`
	ErrorRate    *float64        `json:"errorRate"`
	Cost         *AICostEstimate `json:"cost"`
	Note         string          `json:"note"`
	Evidence     EvidenceMeta    `json:"evidence"`
}

// Validate 校验调用与成本分块的状态一致性。
func (m AICallMetrics) Validate() error {
	if !m.State.Valid() {
		return fmt.Errorf("调用分块状态非法：%q", m.State)
	}
	if !m.SampleState.Valid() {
		return fmt.Errorf("调用样本状态非法：%q", m.SampleState)
	}
	if !m.Evidence.Valid() {
		return fmt.Errorf("调用分块证据非法：%+v", m.Evidence)
	}
	if strings.TrimSpace(m.Window) == "" {
		return errors.New("调用分块必须声明统计窗口")
	}
	if m.MinSamples < 0 {
		return errors.New("最小样本量不能为负")
	}
	switch m.State {
	case DataStateCollected:
		if m.CallCount == nil {
			return errors.New("调用分块已采集时必须给出调用量；未采集请使用 not-collected")
		}
		if *m.CallCount < 0 {
			return errors.New("调用量不能为负")
		}
	case DataStateNotCollected, DataStateNotConnected, DataStatePermissionDenied, DataStateCollectionFailed:
		if m.CallCount != nil || m.Tokens != nil || m.ErrorRate != nil || m.Cost != nil {
			return fmt.Errorf("调用分块在 %s 状态下不能携带调用量、Token、错误率或成本", m.State)
		}
		if strings.TrimSpace(m.Reason) == "" {
			return fmt.Errorf("调用分块在 %s 状态下必须写明原因", m.State)
		}
		return nil
	case DataStateEmpty:
		if m.CallCount != nil && *m.CallCount != 0 {
			return errors.New("调用分块为 empty 时调用量只能为 0 或不给出")
		}
	default:
		return fmt.Errorf("调用分块状态非法：%q", m.State)
	}
	if m.Tokens != nil {
		if err := m.Tokens.Validate(); err != nil {
			return err
		}
	}
	if m.ErrorRate != nil {
		if math.IsNaN(*m.ErrorRate) || *m.ErrorRate < 0 || *m.ErrorRate > 1 {
			return fmt.Errorf("错误率必须在 0–1 之间，得到 %v", *m.ErrorRate)
		}
	}
	if m.LatencyP50Ms != nil && *m.LatencyP50Ms < 0 {
		return errors.New("P50 延迟不能为负")
	}
	if m.LatencyP95Ms != nil && *m.LatencyP95Ms < 0 {
		return errors.New("P95 延迟不能为负")
	}
	if m.LatencyP50Ms != nil && m.LatencyP95Ms != nil && *m.LatencyP95Ms < *m.LatencyP50Ms {
		return errors.New("P95 延迟不能小于 P50 延迟")
	}
	switch m.SampleState {
	case AISampleSufficient:
		if m.CallCount == nil || *m.CallCount < m.MinSamples {
			return fmt.Errorf("样本状态为 sufficient 时调用量必须不少于 %d", m.MinSamples)
		}
		if m.ErrorRate == nil {
			return errors.New("样本充足时必须给出错误率")
		}
		if m.Cost == nil {
			return errors.New("样本充足时必须给出成本估算")
		}
	case AISampleInsufficient:
		if m.CallCount == nil || *m.CallCount >= m.MinSamples {
			return fmt.Errorf("样本状态为 %q 时调用量必须小于最小样本量 %d", AISampleInsufficient, m.MinSamples)
		}
		if m.ErrorRate != nil {
			return fmt.Errorf("样本不足时不能给出错误率，必须用 null 表达")
		}
		if m.Cost != nil {
			return fmt.Errorf("样本不足时不能给出成本估算，必须用 null 表达")
		}
		if strings.TrimSpace(m.Reason) == "" {
			return fmt.Errorf("样本不足时必须写明原因")
		}
	case AISampleNotCollected:
		if m.CallCount != nil || m.ErrorRate != nil || m.Cost != nil {
			return fmt.Errorf("样本状态为 %q 时不能给出调用量、错误率或成本", AISampleNotCollected)
		}
		if strings.TrimSpace(m.Reason) == "" {
			return fmt.Errorf("样本状态为 %q 时必须写明原因", AISampleNotCollected)
		}
	default:
		return fmt.Errorf("调用样本状态非法：%q", m.SampleState)
	}
	if m.Cost != nil {
		if err := m.Cost.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// 领域模型：依赖、语义视图与工具
// ---------------------------------------------------------------------------

// AIDataDependency 是 AI 资产消费的数据对象与字段。
type AIDataDependency struct {
	AssetID   string       `json:"assetId"`
	AssetName string       `json:"assetName"`
	Columns   []string     `json:"columns"`
	Purpose   string       `json:"purpose"`
	Note      string       `json:"note,omitempty"`
	Evidence  EvidenceMeta `json:"evidence"`
}

// AISemanticView 是 AI 资产使用的语义视图或指标（引用步骤 21 的指标 ID）。
type AISemanticView struct {
	MetricID    string       `json:"metricId"`
	DisplayName string       `json:"displayName"`
	Purpose     string       `json:"purpose"`
	Evidence    EvidenceMeta `json:"evidence"`
}

// AIFeatureSource 是 AI 资产消费的特征表或向量索引（血缘图里的中间产物节点）。
type AIFeatureSource struct {
	NodeID   string       `json:"nodeId"`
	Name     string       `json:"name"`
	Kind     AIAssetKind  `json:"kind"`
	Purpose  string       `json:"purpose"`
	Evidence EvidenceMeta `json:"evidence"`
}

// AIToolUsage 是 Agent 可调用的工具。是否访问敏感数据必须显式声明。
type AIToolUsage struct {
	ID                    string       `json:"id"`
	Name                  string       `json:"name"`
	Purpose               string       `json:"purpose"`
	AccessesSensitiveData bool         `json:"accessesSensitiveData"`
	SensitiveColumns      []string     `json:"sensitiveColumns"`
	CallCount             *int64       `json:"callCount"`
	Note                  string       `json:"note,omitempty"`
	Evidence              EvidenceMeta `json:"evidence"`
}

// ---------------------------------------------------------------------------
// 领域模型：敏感暴露
// ---------------------------------------------------------------------------

// SensitiveColumnExposure 是 AI 资产接触到的敏感列与分类标签。
// 分类结构复用 access.go：低置信度只作为建议，不能当作确定结论。
type SensitiveColumnExposure struct {
	AssetID       string               `json:"assetId"`
	AssetName     string               `json:"assetName"`
	Column        string               `json:"column"`
	Tag           SensitiveTag         `json:"tag"`
	Source        ClassificationSource `json:"source"`
	Confidence    float64              `json:"confidence"`
	LowConfidence bool                 `json:"lowConfidence"`
	LastScannedAt *time.Time           `json:"lastScannedAt"`
	Note          string               `json:"note,omitempty"`
}

// SensitiveExposure 是 AI 资产的敏感暴露判定结果。
type SensitiveExposure struct {
	// AccessesSensitive 只有在 ScanState=collected/empty 时才有意义；
	// 分类未采集时它是 false，但风险等级必须是 undetermined，不能读成「未访问敏感数据」。
	AccessesSensitive  bool                      `json:"accessesSensitive"`
	ScanState          DataState                 `json:"scanState"`
	ScanReason         string                    `json:"scanReason,omitempty"`
	Threshold          float64                   `json:"threshold"`
	Columns            []SensitiveColumnExposure `json:"columns"`
	LowConfidenceCount int                       `json:"lowConfidenceCount"`
	PolicyCoverage     AIPolicyCoverage          `json:"policyCoverage"`
	PolicyNote         string                    `json:"policyNote"`
	RowFilterState     PolicyDisplayState        `json:"rowFilterState"`
	ColumnMaskState    PolicyDisplayState        `json:"columnMaskState"`
	TagPolicyState     PolicyDisplayState        `json:"tagPolicyState"`
	ProjectionState    PolicyDisplayState        `json:"projectionState"`
	// SensitiveAccessCount7d 是近 7 天敏感访问次数；未采集时为 null，不能写成 0。
	SensitiveAccessCount7d *int64       `json:"sensitiveAccessCount7d"`
	AccessWindow           string       `json:"accessWindow"`
	RiskLevel              AIRiskLevel  `json:"riskLevel"`
	RiskReasons            []string     `json:"riskReasons"`
	Note                   string       `json:"note"`
	Evidence               EvidenceMeta `json:"evidence"`
}

// AISensitiveColumn 是判定输入里的一列敏感分类（带所属资产）。
type AISensitiveColumn struct {
	AssetID        string
	AssetName      string
	Classification SensitiveClassification
}

// SensitiveExposureInput 是敏感暴露判定的完整输入。
type SensitiveExposureInput struct {
	ScanState              DataState
	ScanReason             string
	Threshold              float64
	Columns                []AISensitiveColumn
	RowFilterState         PolicyDisplayState
	ColumnMaskState        PolicyDisplayState
	TagPolicyState         PolicyDisplayState
	ProjectionState        PolicyDisplayState
	SensitiveAccessCount7d *int64
	AccessWindow           string
	Note                   string
}

// SensitiveExposureRiskInput 是风险等级判定的输入。
type SensitiveExposureRiskInput struct {
	ScanState      DataState
	Columns        []SensitiveClassification
	PolicyCoverage AIPolicyCoverage
}

// EvaluateAIPolicyCoverage 把四类策略的展示状态汇总为覆盖四态：
//   - 任一策略未采集 → not-collected（不能判断覆盖，也不能当安全）；
//   - 全部已强制 → covered；
//   - 有已配置条目但未全部强制（declared / enforced 混合）→ partial；
//   - 全部未配置 → uncovered。
func EvaluateAIPolicyCoverage(states ...PolicyDisplayState) AIPolicyCoverage {
	if len(states) == 0 {
		return AIPolicyNotCollected
	}
	configured := 0
	enforced := 0
	for _, state := range states {
		switch state {
		case PolicyDisplayNotCollected:
			return AIPolicyNotCollected
		case PolicyDisplayEnforced:
			configured++
			enforced++
		case PolicyDisplayDeclared:
			configured++
		case PolicyDisplayNotConfigured:
			// 已确认未配置：不计入覆盖。
		default:
			return AIPolicyNotCollected
		}
	}
	switch {
	case configured == 0:
		return AIPolicyUncovered
	case enforced == len(states):
		return AIPolicyCovered
	default:
		return AIPolicyPartial
	}
}

// AIPolicyCoverageNote 返回覆盖四态的固定说明；未采集时必须写明「不能视为已安全」。
func AIPolicyCoverageNote(coverage AIPolicyCoverage) string {
	switch coverage {
	case AIPolicyCovered:
		return "行过滤、列脱敏、标签策略与投影限制均已配置并强制生效。"
	case AIPolicyPartial:
		return "仅部分策略已强制：存在已声明但未生效或未配置的策略族，敏感列仍可能以原值返回。"
	case AIPolicyUncovered:
		return "已确认没有任何行过滤或列脱敏策略：敏感列会以原值返回，必须补齐策略。"
	case AIPolicyNotCollected:
		return AIPolicyNotCollectedNote
	default:
		return "策略覆盖状态未知：不能视为已安全。"
	}
}

// EvaluateSensitiveRisk 依据分类采集状态、敏感列与策略覆盖判定风险等级。
// 规则固定且可测试：
//  1. 分类未采集 → undetermined（不能视为已安全）；
//  2. 策略未采集 → undetermined（无法确认覆盖）；
//  3. 未发现敏感列 → low（策略不足时仍说明）；
//  4. 仅有低置信度分类且无策略 → high（高风险建议）；
//     仅有低置信度分类且部分覆盖 → medium；全部覆盖 → medium（分类本身仍需复核）；
//  5. 存在高置信度敏感列：未覆盖 → critical；部分覆盖 → medium；全覆盖 → low。
func EvaluateSensitiveRisk(input SensitiveExposureRiskInput) (AIRiskLevel, []string) {
	reasons := make([]string, 0, 3)
	collected := input.ScanState == DataStateCollected || input.ScanState == DataStateEmpty
	if !collected {
		return AIRiskUndetermined, append(reasons, "敏感分类未采集：无法判定是否访问敏感数据，不能视为已安全。")
	}
	if !input.PolicyCoverage.Valid() {
		return AIRiskUndetermined, append(reasons, "策略覆盖状态未知：不能视为已安全。")
	}
	if input.PolicyCoverage == AIPolicyNotCollected {
		return AIRiskUndetermined, append(reasons, AIPolicyNotCollectedNote)
	}
	if len(input.Columns) == 0 {
		reasons = append(reasons, "敏感分类已采集且未发现敏感列。")
		if input.PolicyCoverage != AIPolicyCovered {
			reasons = append(reasons, AIPolicyCoverageNote(input.PolicyCoverage))
		}
		return AIRiskLow, reasons
	}
	lowConfidenceCount := CountLowConfidence(input.Columns)
	if lowConfidenceCount == len(input.Columns) {
		reasons = append(reasons, "仅有低置信度分类：按复核建议处理，不能当作确定结论。")
		switch input.PolicyCoverage {
		case AIPolicyUncovered:
			reasons = append(reasons, "且没有任何行 / 列策略覆盖：按高风险建议处理。")
			return AIRiskHigh, reasons
		case AIPolicyPartial:
			reasons = append(reasons, "策略仅部分覆盖：按中风险处理。")
			return AIRiskMedium, reasons
		default:
			reasons = append(reasons, "策略已完整覆盖，但分类本身仍需人工复核。")
			return AIRiskMedium, reasons
		}
	}
	if lowConfidenceCount > 0 {
		reasons = append(reasons, fmt.Sprintf("其中 %d 列为低置信度分类，仅作建议。", lowConfidenceCount))
	}
	switch input.PolicyCoverage {
	case AIPolicyUncovered:
		reasons = append(reasons, "存在高置信度敏感列且没有任何行 / 列策略覆盖。")
		return AIRiskCritical, reasons
	case AIPolicyPartial:
		reasons = append(reasons, "存在高置信度敏感列，但策略仅部分覆盖。")
		return AIRiskMedium, reasons
	default:
		reasons = append(reasons, "存在高置信度敏感列，行 / 列策略已完整覆盖。")
		return AIRiskLow, reasons
	}
}

// BuildSensitiveExposure 组装敏感暴露分块：按阈值重算低置信度标注、判定覆盖与风险。
func BuildSensitiveExposure(input SensitiveExposureInput, evidence EvidenceMeta) (SensitiveExposure, error) {
	if !evidence.Valid() {
		return SensitiveExposure{}, fmt.Errorf("敏感暴露证据非法：%+v", evidence)
	}
	threshold := NormalizeSensitivityThreshold(input.Threshold)
	classifications := make([]SensitiveClassification, 0, len(input.Columns))
	columns := make([]SensitiveColumnExposure, 0, len(input.Columns))
	for _, column := range input.Columns {
		applied, _ := ApplySensitivityThreshold([]SensitiveClassification{column.Classification}, threshold)
		classified := applied[0]
		classifications = append(classifications, classified)
		columns = append(columns, SensitiveColumnExposure{
			AssetID:       strings.TrimSpace(column.AssetID),
			AssetName:     strings.TrimSpace(column.AssetName),
			Column:        classified.Column,
			Tag:           classified.Tag,
			Source:        classified.Source,
			Confidence:    classified.Confidence,
			LowConfidence: classified.LowConfidence,
			LastScannedAt: classified.LastScannedAt,
			Note:          classified.Note,
		})
	}
	coverage := EvaluateAIPolicyCoverage(input.RowFilterState, input.ColumnMaskState, input.TagPolicyState, input.ProjectionState)
	risk, reasons := EvaluateSensitiveRisk(SensitiveExposureRiskInput{
		ScanState:      input.ScanState,
		Columns:        classifications,
		PolicyCoverage: coverage,
	})
	note := strings.TrimSpace(input.Note)
	if note == "" {
		note = AISensitiveExposureNote
	}
	exposure := SensitiveExposure{
		AccessesSensitive:      input.ScanState == DataStateCollected && len(columns) > 0,
		ScanState:              input.ScanState,
		ScanReason:             strings.TrimSpace(input.ScanReason),
		Threshold:              threshold,
		Columns:                columns,
		LowConfidenceCount:     CountLowConfidence(classifications),
		PolicyCoverage:         coverage,
		PolicyNote:             AIPolicyCoverageNote(coverage),
		RowFilterState:         input.RowFilterState,
		ColumnMaskState:        input.ColumnMaskState,
		TagPolicyState:         input.TagPolicyState,
		ProjectionState:        input.ProjectionState,
		SensitiveAccessCount7d: cloneAIInt64(input.SensitiveAccessCount7d),
		AccessWindow:           strings.TrimSpace(input.AccessWindow),
		RiskLevel:              risk,
		RiskReasons:            reasons,
		Note:                   note,
		Evidence:               evidence,
	}
	if err := exposure.Validate(); err != nil {
		return SensitiveExposure{}, err
	}
	return exposure, nil
}

// Validate 校验敏感暴露分块：状态、覆盖四态与风险等级必须自洽。
func (e SensitiveExposure) Validate() error {
	if !e.ScanState.Valid() {
		return fmt.Errorf("敏感分类采集状态非法：%q", e.ScanState)
	}
	if !e.PolicyCoverage.Valid() {
		return fmt.Errorf("策略覆盖状态非法：%q", e.PolicyCoverage)
	}
	if !e.RiskLevel.Valid() {
		return fmt.Errorf("风险等级非法：%q", e.RiskLevel)
	}
	if !e.Evidence.Valid() {
		return fmt.Errorf("敏感暴露证据非法：%+v", e.Evidence)
	}
	if e.Columns == nil {
		return errors.New("敏感暴露的 columns 必须是数组而不是 null")
	}
	if e.RiskReasons == nil {
		return errors.New("敏感暴露的 riskReasons 必须是数组而不是 null")
	}
	if e.Threshold <= 0 || e.Threshold > 1 || math.IsNaN(e.Threshold) {
		return fmt.Errorf("敏感分类阈值必须在 (0, 1] 之间，得到 %v", e.Threshold)
	}
	for _, family := range []PolicyDisplayState{e.RowFilterState, e.ColumnMaskState, e.TagPolicyState, e.ProjectionState} {
		if !family.Valid() {
			return fmt.Errorf("策略展示状态非法：%q", family)
		}
	}
	if want := EvaluateAIPolicyCoverage(e.RowFilterState, e.ColumnMaskState, e.TagPolicyState, e.ProjectionState); want != e.PolicyCoverage {
		return fmt.Errorf("策略覆盖 %q 与四类策略状态不一致（应为 %q）", e.PolicyCoverage, want)
	}
	if strings.TrimSpace(e.PolicyNote) == "" {
		return errors.New("敏感暴露必须说明策略覆盖含义")
	}
	switch e.ScanState {
	case DataStateCollected:
		if len(e.Columns) == 0 {
			return errors.New("敏感分类声明 collected 但没有任何分类条目，请使用 empty")
		}
	case DataStateEmpty:
		if len(e.Columns) != 0 {
			return errors.New("敏感分类为 empty 时不能携带分类条目")
		}
		if e.AccessesSensitive {
			return errors.New("敏感分类为 empty 时不能声明访问了敏感数据")
		}
	case DataStateNotCollected, DataStateNotConnected, DataStatePermissionDenied, DataStateCollectionFailed:
		if len(e.Columns) != 0 {
			return fmt.Errorf("敏感分类在 %s 状态下不能携带分类条目", e.ScanState)
		}
		if strings.TrimSpace(e.ScanReason) == "" {
			return fmt.Errorf("敏感分类在 %s 状态下必须写明原因", e.ScanState)
		}
		if e.AccessesSensitive {
			return fmt.Errorf("敏感分类在 %s 状态下不能声明访问了敏感数据", e.ScanState)
		}
	default:
		return fmt.Errorf("敏感分类采集状态非法：%q", e.ScanState)
	}
	classifications := make([]SensitiveClassification, 0, len(e.Columns))
	for _, column := range e.Columns {
		if strings.TrimSpace(column.Column) == "" {
			return errors.New("敏感暴露必须带列名")
		}
		if !column.Tag.Valid() {
			return fmt.Errorf("敏感标签非法：%q", column.Tag)
		}
		if !column.Source.Valid() {
			return fmt.Errorf("分类来源非法：%q", column.Source)
		}
		if math.IsNaN(column.Confidence) || column.Confidence < 0 || column.Confidence > 1 {
			return fmt.Errorf("列 %s 的置信度必须在 0–1 之间", column.Column)
		}
		if column.LowConfidence != IsLowConfidence(column.Confidence, e.Threshold) {
			return fmt.Errorf("列 %s 的低置信度标注与阈值不一致", column.Column)
		}
		classifications = append(classifications, SensitiveClassification{
			Column: column.Column, Tag: column.Tag, Source: column.Source,
			Confidence: column.Confidence, LowConfidence: column.LowConfidence,
		})
	}
	if e.LowConfidenceCount != CountLowConfidence(classifications) {
		return errors.New("低置信度计数与分类条目不匹配")
	}
	if e.AccessesSensitive != (e.ScanState == DataStateCollected && len(e.Columns) > 0) {
		return errors.New("accessesSensitive 必须由分类采集状态与分类条目推导")
	}
	wantRisk, _ := EvaluateSensitiveRisk(SensitiveExposureRiskInput{
		ScanState:      e.ScanState,
		Columns:        classifications,
		PolicyCoverage: e.PolicyCoverage,
	})
	if wantRisk != e.RiskLevel {
		return fmt.Errorf("风险等级 %q 与判定规则不一致（应为 %q）", e.RiskLevel, wantRisk)
	}
	if len(e.RiskReasons) == 0 {
		return errors.New("敏感暴露必须给出风险判定依据")
	}
	if e.PolicyCoverage == AIPolicyNotCollected && e.RiskLevel != AIRiskUndetermined {
		return errors.New("策略未采集时风险等级必须是 undetermined，不能视为已安全")
	}
	if e.ScanState != DataStateCollected && e.ScanState != DataStateEmpty && e.RiskLevel != AIRiskUndetermined {
		return errors.New("敏感分类未采集时风险等级必须是 undetermined")
	}
	if e.SensitiveAccessCount7d != nil && *e.SensitiveAccessCount7d < 0 {
		return errors.New("近 7 天敏感访问次数不能为负")
	}
	if strings.TrimSpace(e.AccessWindow) == "" {
		return errors.New("敏感暴露必须声明访问统计窗口")
	}
	if strings.TrimSpace(e.Note) == "" {
		return errors.New("敏感暴露必须说明判定边界")
	}
	return nil
}

// ---------------------------------------------------------------------------
// 领域模型：配置变更
// ---------------------------------------------------------------------------

// AIConfigChangeItem 是一条配置变更项的前后值。
type AIConfigChangeItem struct {
	Kind    AIConfigChangeKind `json:"kind"`
	Label   string             `json:"label"`
	Before  string             `json:"before"`
	After   string             `json:"after"`
	Changed bool               `json:"changed"`
}

// AIConfigChange 是一条配置变更记录。
type AIConfigChange struct {
	ID        string               `json:"id"`
	ChangedAt time.Time            `json:"changedAt"`
	ChangedBy string               `json:"changedBy"`
	Items     []AIConfigChangeItem `json:"items"`
	Summary   string               `json:"summary"`
	Evidence  EvidenceMeta         `json:"evidence"`
}

// AIConfigChangeDiff 是一条配置变更的前后差异摘要。
type AIConfigChangeDiff struct {
	Changed   []AIConfigChangeItem `json:"changed"`
	Unchanged []AIConfigChangeItem `json:"unchanged"`
	Text      string               `json:"text"`
}

// DiffAIConfigChangeItems 计算变更项差异：changed 以 before != after 判定，
// 并输出可读摘要（变更 N 项：…；未变更 M 项）。
func DiffAIConfigChangeItems(items []AIConfigChangeItem) AIConfigChangeDiff {
	diff := AIConfigChangeDiff{Changed: []AIConfigChangeItem{}, Unchanged: []AIConfigChangeItem{}}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		changed := strings.TrimSpace(item.Before) != strings.TrimSpace(item.After)
		normalizedItem := item
		normalizedItem.Changed = changed
		if changed {
			diff.Changed = append(diff.Changed, normalizedItem)
			label := strings.TrimSpace(item.Label)
			if label == "" {
				label = string(item.Kind)
			}
			parts = append(parts, fmt.Sprintf("%s：%s → %s", label, aiConfigValueOrEmpty(item.Before), aiConfigValueOrEmpty(item.After)))
		} else {
			diff.Unchanged = append(diff.Unchanged, normalizedItem)
		}
	}
	switch {
	case len(diff.Changed) == 0:
		diff.Text = fmt.Sprintf("未发生配置变更：%d 项配置与上一版本一致。", len(diff.Unchanged))
	case len(diff.Unchanged) == 0:
		diff.Text = fmt.Sprintf("变更 %d 项：%s", len(diff.Changed), strings.Join(parts, "；"))
	default:
		diff.Text = fmt.Sprintf("变更 %d 项：%s；未变更 %d 项。", len(diff.Changed), strings.Join(parts, "；"), len(diff.Unchanged))
	}
	return diff
}

func aiConfigValueOrEmpty(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "（空）"
	}
	return trimmed
}

// Validate 校验一条配置变更记录。
func (c AIConfigChange) Validate() error {
	if strings.TrimSpace(c.ID) == "" {
		return errors.New("配置变更必须带 id")
	}
	if c.ChangedAt.IsZero() {
		return errors.New("配置变更必须带变更时间")
	}
	if strings.TrimSpace(c.ChangedBy) == "" {
		return errors.New("配置变更必须带操作人")
	}
	if !c.Evidence.Valid() {
		return fmt.Errorf("配置变更证据非法：%+v", c.Evidence)
	}
	if len(c.Items) == 0 {
		return fmt.Errorf("配置变更 %s 必须至少包含一个变更项", c.ID)
	}
	changed := 0
	for _, item := range c.Items {
		if !item.Kind.Valid() {
			return fmt.Errorf("配置变更 %s 的变更项类型非法：%q", c.ID, item.Kind)
		}
		if strings.TrimSpace(item.Label) == "" {
			return fmt.Errorf("配置变更 %s 的变更项必须带可读标签", c.ID)
		}
		if strings.TrimSpace(item.Before) == strings.TrimSpace(item.After) {
			return fmt.Errorf("配置变更 %s 的变更项 %s 前后值相同，请改用未变更项", c.ID, item.Kind)
		}
		if !item.Changed {
			return fmt.Errorf("配置变更 %s 的变更项 %s 必须标记 changed=true", c.ID, item.Kind)
		}
		changed++
	}
	if changed == 0 {
		return fmt.Errorf("配置变更 %s 必须至少包含一个真实变更", c.ID)
	}
	if strings.TrimSpace(c.Summary) == "" {
		return fmt.Errorf("配置变更 %s 必须给出摘要", c.ID)
	}
	return nil
}

// SortAIConfigChanges 按变更时间从新到旧排序；时间相同时按 id 稳定排序。
func SortAIConfigChanges(changes []AIConfigChange) {
	sort.SliceStable(changes, func(i, j int) bool {
		if !changes[i].ChangedAt.Equal(changes[j].ChangedAt) {
			return changes[i].ChangedAt.After(changes[j].ChangedAt)
		}
		return changes[i].ID < changes[j].ID
	})
}

// ---------------------------------------------------------------------------
// 领域模型：执行 Trace（字段匹配，不是分布式 Trace）
// ---------------------------------------------------------------------------

// AITraceNode 是一个执行节点。Confidence 复用 incidents.go 的两级因果标注：
// confirmed 表示字段相等可核对，temporal 表示只有时间窗口重合。
type AITraceNode struct {
	ID              string                     `json:"id"`
	Kind            AITraceNodeKind            `json:"kind"`
	Label           string                     `json:"label"`
	StartedAt       time.Time                  `json:"startedAt"`
	EndedAt         time.Time                  `json:"endedAt"`
	Status          AITraceNodeStatus          `json:"status"`
	Detail          string                     `json:"detail"`
	MatchField      string                     `json:"matchField"`
	Confidence      IncidentEvidenceConfidence `json:"confidence"`
	ConfidenceLabel string                     `json:"confidenceLabel"`
	ConfidenceNote  string                     `json:"confidenceNote"`
	Evidence        EvidenceMeta               `json:"evidence"`
}

// AIExecutionTrace 是执行 Trace 分块。traceState 恒为 field-match；载荷中不存在 traceId。
type AIExecutionTrace struct {
	State            DataState     `json:"state"`
	Reason           string        `json:"reason,omitempty"`
	TraceState       string        `json:"traceState"`
	TraceStateLabel  string        `json:"traceStateLabel"`
	Explanation      string        `json:"explanation"`
	DistributedTrace bool          `json:"distributedTrace"`
	MatchFields      []string      `json:"matchFields"`
	Nodes            []AITraceNode `json:"nodes"`
	Note             string        `json:"note"`
	Evidence         EvidenceMeta  `json:"evidence"`
}

// SortAITraceNodes 按开始时间升序排列执行节点；开始时间相同时按 ID 稳定排序。
func SortAITraceNodes(nodes []AITraceNode) {
	sort.SliceStable(nodes, func(i, j int) bool {
		if !nodes[i].StartedAt.Equal(nodes[j].StartedAt) {
			return nodes[i].StartedAt.Before(nodes[j].StartedAt)
		}
		return nodes[i].ID < nodes[j].ID
	})
}

// Validate 校验执行 Trace：字段匹配关联、节点时间序与置信度标注必须自洽。
func (t AIExecutionTrace) Validate() error {
	if !t.State.Valid() {
		return fmt.Errorf("执行 Trace 状态非法：%q", t.State)
	}
	if !t.Evidence.Valid() {
		return fmt.Errorf("执行 Trace 证据非法：%+v", t.Evidence)
	}
	if t.TraceState != TraceStateFieldMatch {
		return fmt.Errorf("执行 Trace 的 traceState 只能是 %q，得到 %q", TraceStateFieldMatch, t.TraceState)
	}
	if t.TraceStateLabel != TraceStateLabel {
		return fmt.Errorf("执行 Trace 的 traceStateLabel 必须是 %q", TraceStateLabel)
	}
	if strings.TrimSpace(t.Explanation) == "" {
		return errors.New("执行 Trace 必须解释字段匹配关联的含义")
	}
	if t.DistributedTrace {
		return errors.New("本控制面没有接入分布式追踪，distributedTrace 必须为 false")
	}
	if t.MatchFields == nil || len(t.MatchFields) == 0 {
		return errors.New("执行 Trace 必须声明字段匹配依据")
	}
	if t.Nodes == nil {
		return errors.New("执行 Trace 的 nodes 必须是数组而不是 null")
	}
	if strings.TrimSpace(t.Note) == "" {
		return errors.New("执行 Trace 必须给出边界说明")
	}
	if t.State != DataStateCollected {
		if len(t.Nodes) != 0 {
			return fmt.Errorf("执行 Trace 在 %s 状态下不能携带节点", t.State)
		}
		if strings.TrimSpace(t.Reason) == "" {
			return fmt.Errorf("执行 Trace 在 %s 状态下必须写明原因", t.State)
		}
		return nil
	}
	if len(t.Nodes) == 0 {
		return errors.New("执行 Trace 已采集时必须包含节点")
	}
	var previousStart time.Time
	for index, node := range t.Nodes {
		if strings.TrimSpace(node.ID) == "" || strings.TrimSpace(node.Label) == "" {
			return fmt.Errorf("执行 Trace 第 %d 个节点必须带 ID 与标签", index+1)
		}
		if !node.Kind.Valid() {
			return fmt.Errorf("执行 Trace 节点 %s 的类型非法：%q", node.ID, node.Kind)
		}
		if !node.Status.Valid() {
			return fmt.Errorf("执行 Trace 节点 %s 的状态非法：%q", node.ID, node.Status)
		}
		if node.StartedAt.IsZero() || node.EndedAt.IsZero() {
			return fmt.Errorf("执行 Trace 节点 %s 必须带起止时间", node.ID)
		}
		if node.EndedAt.Before(node.StartedAt) {
			return fmt.Errorf("执行 Trace 节点 %s 的结束时间早于开始时间", node.ID)
		}
		if index > 0 && node.StartedAt.Before(previousStart) {
			return fmt.Errorf("执行 Trace 节点必须按时间升序排列：节点 %s 早于前一个节点", node.ID)
		}
		if !node.Confidence.Valid() {
			return fmt.Errorf("执行 Trace 节点 %s 的因果置信度非法：%q", node.ID, node.Confidence)
		}
		if node.ConfidenceLabel != IncidentEvidenceConfidenceLabel(node.Confidence) {
			return fmt.Errorf("执行 Trace 节点 %s 的置信度标签与枚举不一致", node.ID)
		}
		if strings.TrimSpace(node.ConfidenceNote) == "" {
			return fmt.Errorf("执行 Trace 节点 %s 必须说明关联置信度", node.ID)
		}
		if strings.TrimSpace(node.MatchField) == "" {
			return fmt.Errorf("执行 Trace 节点 %s 必须声明匹配字段", node.ID)
		}
		if !node.Evidence.Valid() {
			return fmt.Errorf("执行 Trace 节点 %s 的证据非法", node.ID)
		}
		previousStart = node.StartedAt
	}
	return nil
}

// ---------------------------------------------------------------------------
// 领域模型：端到端血缘
// ---------------------------------------------------------------------------

// AIChainNodeSource 说明链路上的节点来自哪里。
type AIChainNodeSource string

const (
	// AIChainNodeFromLineage 表示节点与元数据直接取自演示血缘图。
	AIChainNodeFromLineage AIChainNodeSource = "lineage"
	// AIChainNodeFromRegistry 表示节点来自 AI 资产登记（例如向量索引、服务端点）。
	AIChainNodeFromRegistry AIChainNodeSource = "ai-registry"
)

// Valid 判断链路节点来源是否属于受支持枚举。
func (s AIChainNodeSource) Valid() bool {
	return s == AIChainNodeFromLineage || s == AIChainNodeFromRegistry
}

// AIChainEdgeSource 说明一条链路边的事实来源。
type AIChainEdgeSource string

const (
	// AIChainEdgeLineage 表示边直接取自演示血缘图（带 producerId 与执行证据）。
	AIChainEdgeLineage AIChainEdgeSource = "lineage"
	// AIChainEdgeDeclaredDependency 表示边来自 AI 资产登记的数据依赖 / 特征来源，
	// 是「已声明的依赖」而不是血缘执行证据。
	AIChainEdgeDeclaredDependency AIChainEdgeSource = "declared-dependency"
	// AIChainEdgeServing 表示模型或 Agent → 服务端点的服务关系（AI 资产登记）。
	AIChainEdgeServing AIChainEdgeSource = "serving-endpoint"
)

// Valid 判断链路边来源是否属于受支持枚举。
func (s AIChainEdgeSource) Valid() bool {
	switch s {
	case AIChainEdgeLineage, AIChainEdgeDeclaredDependency, AIChainEdgeServing:
		return true
	default:
		return false
	}
}

// AIChainNode 是端到端链路上的节点。Kind 复用 lineage.go 的节点类型枚举。
type AIChainNode struct {
	NodeID     string            `json:"nodeId"`
	Name       string            `json:"name"`
	Kind       LineageNodeKind   `json:"kind"`
	AssetKind  AIAssetKind       `json:"assetKind,omitempty"`
	AssetID    string            `json:"assetId,omitempty"`
	Namespace  string            `json:"namespace"`
	Owner      string            `json:"owner"`
	Source     AIChainNodeSource `json:"source"`
	InLineage  bool              `json:"inLineage"`
	Registered bool              `json:"registered"`
	Note       string            `json:"note"`
	Evidence   EvidenceMeta      `json:"evidence"`
}

// AIChainEdge 是端到端链路上的一条边。
type AIChainEdge struct {
	FromNodeID string                     `json:"fromNodeId"`
	ToNodeID   string                     `json:"toNodeId"`
	Source     AIChainEdgeSource          `json:"source"`
	Purpose    string                     `json:"purpose"`
	ProducerID string                     `json:"producerId,omitempty"`
	Confidence IncidentEvidenceConfidence `json:"confidence"`
	Evidence   EvidenceMeta               `json:"evidence"`
}

// AIEndToEndLineage 是「数据 → 特征 / 模型 / Agent → 服务端点」的端到端链路。
type AIEndToEndLineage struct {
	State      DataState     `json:"state"`
	Reason     string        `json:"reason,omitempty"`
	RootNodeID string        `json:"rootNodeId,omitempty"`
	Nodes      []AIChainNode `json:"nodes"`
	Edges      []AIChainEdge `json:"edges"`
	Note       string        `json:"note"`
	Evidence   EvidenceMeta  `json:"evidence"`
}

// ---------------------------------------------------------------------------
// 领域模型：AI 资产
// ---------------------------------------------------------------------------

// AIAssetDetail 是单资产 AI 治理明细（Record[AIAssetDetail]）。
type AIAssetDetail struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Namespace   string        `json:"namespace"`
	Kind        AIAssetKind   `json:"kind"`
	Version     string        `json:"version"`
	Owner       string        `json:"owner"`
	Status      AIAssetStatus `json:"status"`
	Endpoint    string        `json:"endpoint,omitempty"`
	Description string        `json:"description"`

	DataDependencies []AIDataDependency `json:"dataDependencies"`
	FeatureSources   []AIFeatureSource  `json:"featureSources"`
	SemanticViews    []AISemanticView   `json:"semanticViews"`
	Tools            []AIToolUsage      `json:"tools"`

	Calls    AICallMetrics     `json:"calls"`
	Exposure SensitiveExposure `json:"exposure"`

	ConfigChanges     []AIConfigChange `json:"configChanges"`
	ConfigChangeState DataState        `json:"configChangeState"`
	ConfigChangeNote  string           `json:"configChangeNote"`

	Trace   AIExecutionTrace  `json:"trace"`
	Lineage AIEndToEndLineage `json:"lineage"`

	Note     string       `json:"note"`
	Evidence EvidenceMeta `json:"evidence"`
}

// AIAssetSummary 是 AI 资产注册表条目（Collection[AIAssetSummary]）。
type AIAssetSummary struct {
	ID                   string             `json:"id"`
	Name                 string             `json:"name"`
	Kind                 AIAssetKind        `json:"kind"`
	Version              string             `json:"version"`
	Owner                string             `json:"owner"`
	Status               AIAssetStatus      `json:"status"`
	Endpoint             string             `json:"endpoint,omitempty"`
	CallCount            *int64             `json:"callCount"`
	CallSampleState      AISampleState      `json:"callSampleState"`
	TotalTokens          *int64             `json:"totalTokens"`
	ExposureRisk         AIRiskLevel        `json:"exposureRisk"`
	PolicyCoverage       AIPolicyCoverage   `json:"policyCoverage"`
	SensitiveColumnCount int                `json:"sensitiveColumnCount"`
	LowConfidenceCount   int                `json:"lowConfidenceCount"`
	EstimatedCostCNY     *float64           `json:"estimatedCostCny"`
	CostIsEstimate       bool               `json:"costIsEstimate"`
	TraceState           string             `json:"traceState"`
	GovernanceFlags      []AIGovernanceFlag `json:"governanceFlags"`
	GovernanceNote       string             `json:"governanceNote"`
	Evidence             EvidenceMeta       `json:"evidence"`
}

// Summary 从明细派生注册表条目，保证摘要与明细只有一套口径。
func (d AIAssetDetail) Summary() AIAssetSummary {
	summary := AIAssetSummary{
		ID:                   d.ID,
		Name:                 d.Name,
		Kind:                 d.Kind,
		Version:              d.Version,
		Owner:                d.Owner,
		Status:               d.Status,
		Endpoint:             d.Endpoint,
		CallCount:            cloneAIInt64(d.Calls.CallCount),
		CallSampleState:      d.Calls.SampleState,
		ExposureRisk:         d.Exposure.RiskLevel,
		PolicyCoverage:       d.Exposure.PolicyCoverage,
		SensitiveColumnCount: len(d.Exposure.Columns),
		LowConfidenceCount:   d.Exposure.LowConfidenceCount,
		CostIsEstimate:       d.Calls.Cost != nil && d.Calls.Cost.IsEstimate,
		TraceState:           d.Trace.TraceState,
		GovernanceFlags:      AIGovernanceFlagsFor(d),
		Evidence:             d.Evidence,
	}
	if d.Calls.Tokens != nil {
		total := d.Calls.Tokens.TotalTokens
		summary.TotalTokens = &total
	}
	if d.Calls.Cost != nil {
		amount := d.Calls.Cost.AmountCNY
		summary.EstimatedCostCNY = &amount
	}
	summary.GovernanceNote = AIGovernanceFlagNoteFor(summary.GovernanceFlags)
	return summary
}

// AIGovernanceFlagsFor 派生治理标记；顺序固定，便于前端与步骤 23 聚合。
func AIGovernanceFlagsFor(detail AIAssetDetail) []AIGovernanceFlag {
	found := map[AIGovernanceFlag]bool{}
	if detail.Status == AIAssetDeprecated && detail.Calls.CallCount != nil && *detail.Calls.CallCount > 0 {
		found[AIGovernanceDeprecatedStillCalled] = true
	}
	if detail.Status == AIAssetNotConfigured {
		found[AIGovernanceNoConfiguration] = true
	}
	if detail.Exposure.PolicyCoverage == AIPolicyNotCollected {
		found[AIGovernancePolicyNotCollected] = true
	}
	if detail.Exposure.LowConfidenceCount > 0 && detail.Exposure.PolicyCoverage == AIPolicyUncovered {
		found[AIGovernanceLowConfidenceOnly] = true
	}
	if detail.Calls.SampleState == AISampleInsufficient {
		found[AIGovernanceInsufficientSamples] = true
	}
	if detail.Exposure.RiskLevel.RequiresAttention() || detail.Exposure.PolicyCoverage == AIPolicyPartial {
		found[AIGovernanceSensitiveExposure] = true
	}
	flags := make([]AIGovernanceFlag, 0, len(found))
	for _, flag := range AIGovernanceFlags() {
		if found[flag] {
			flags = append(flags, flag)
		}
	}
	return flags
}

// Validate 校验 AI 资产明细的完整性与内部一致性。
func (d AIAssetDetail) Validate() error {
	if strings.TrimSpace(d.ID) == "" {
		return errors.New("AI 资产必须带 id")
	}
	if strings.TrimSpace(d.Name) == "" {
		return fmt.Errorf("AI 资产 %s 必须带名称", d.ID)
	}
	if !d.Kind.Valid() {
		return fmt.Errorf("AI 资产 %s 的类型非法：%q", d.ID, d.Kind)
	}
	if strings.TrimSpace(d.Version) == "" || strings.TrimSpace(d.Owner) == "" {
		return fmt.Errorf("AI 资产 %s 必须有版本与 Owner", d.ID)
	}
	if !d.Status.Valid() {
		return fmt.Errorf("AI 资产 %s 的状态非法：%q", d.ID, d.Status)
	}
	if strings.TrimSpace(d.Description) == "" {
		return fmt.Errorf("AI 资产 %s 必须说明用途", d.ID)
	}
	if d.Kind == AIAssetEndpoint && strings.TrimSpace(d.Endpoint) == "" {
		return fmt.Errorf("服务端点资产 %s 必须给出服务地址", d.ID)
	}
	if d.ModelEndpointLike() && !strings.HasPrefix(d.Endpoint, "http") {
		return fmt.Errorf("AI 资产 %s 的服务地址必须是可读 URL，得到 %q", d.ID, d.Endpoint)
	}
	if !d.Evidence.Valid() || d.Evidence.Origin != OriginDemo {
		return fmt.Errorf("AI 资产 %s 的证据必须是 demo 来源", d.ID)
	}
	if d.Evidence.Source != AIAssetsDemoSource {
		return fmt.Errorf("AI 资产 %s 的证据来源必须是 %q，得到 %q", d.ID, AIAssetsDemoSource, d.Evidence.Source)
	}
	if d.Evidence.ObservedAt != nil {
		return fmt.Errorf("AI 资产 %s 是演示数据，不能声明观测时间", d.ID)
	}
	if !d.Evidence.IsEstimate {
		return fmt.Errorf("AI 资产 %s 的证据必须标记为估算", d.ID)
	}
	if d.DataDependencies == nil || d.FeatureSources == nil || d.SemanticViews == nil || d.Tools == nil {
		return fmt.Errorf("AI 资产 %s 的依赖、特征来源、语义视图与工具必须是数组而不是 null", d.ID)
	}
	if len(d.DataDependencies) == 0 && d.Kind != AIAssetEndpoint && d.Kind != AIAssetTool {
		return fmt.Errorf("AI 资产 %s 必须声明数据依赖", d.ID)
	}
	for _, dependency := range d.DataDependencies {
		if strings.TrimSpace(dependency.AssetID) == "" || strings.TrimSpace(dependency.AssetName) == "" {
			return fmt.Errorf("AI 资产 %s 的数据依赖必须带资产 ID 与名称", d.ID)
		}
		if len(dependency.Columns) == 0 {
			return fmt.Errorf("AI 资产 %s 依赖的资产 %s 必须列出字段", d.ID, dependency.AssetID)
		}
		if strings.TrimSpace(dependency.Purpose) == "" {
			return fmt.Errorf("AI 资产 %s 依赖的资产 %s 必须说明用途", d.ID, dependency.AssetID)
		}
		if !dependency.Evidence.Valid() {
			return fmt.Errorf("AI 资产 %s 的数据依赖 %s 证据非法", d.ID, dependency.AssetID)
		}
	}
	for _, source := range d.FeatureSources {
		if strings.TrimSpace(source.NodeID) == "" || strings.TrimSpace(source.Name) == "" {
			return fmt.Errorf("AI 资产 %s 的特征来源必须带节点 ID 与名称", d.ID)
		}
		if source.Kind != AIAssetFeatureTable && source.Kind != AIAssetVectorIndex {
			return fmt.Errorf("AI 资产 %s 的特征来源 %s 类型必须是 feature-table 或 vector-index", d.ID, source.NodeID)
		}
		if strings.TrimSpace(source.Purpose) == "" {
			return fmt.Errorf("AI 资产 %s 的特征来源 %s 必须说明用途", d.ID, source.NodeID)
		}
		if !source.Evidence.Valid() {
			return fmt.Errorf("AI 资产 %s 的特征来源 %s 证据非法", d.ID, source.NodeID)
		}
	}
	for _, view := range d.SemanticViews {
		if strings.TrimSpace(view.MetricID) == "" || strings.TrimSpace(view.DisplayName) == "" {
			return fmt.Errorf("AI 资产 %s 的语义视图必须带指标 ID 与显示名", d.ID)
		}
		if strings.TrimSpace(view.Purpose) == "" {
			return fmt.Errorf("AI 资产 %s 的语义视图 %s 必须说明用途", d.ID, view.MetricID)
		}
		if !view.Evidence.Valid() {
			return fmt.Errorf("AI 资产 %s 的语义视图 %s 证据非法", d.ID, view.MetricID)
		}
	}
	if d.Kind == AIAssetAgent && len(d.Tools) == 0 {
		return fmt.Errorf("Agent 资产 %s 必须登记可调用工具", d.ID)
	}
	for _, tool := range d.Tools {
		if strings.TrimSpace(tool.ID) == "" || strings.TrimSpace(tool.Name) == "" || strings.TrimSpace(tool.Purpose) == "" {
			return fmt.Errorf("AI 资产 %s 的工具必须带 ID、名称与用途", d.ID)
		}
		if tool.SensitiveColumns == nil {
			return fmt.Errorf("AI 资产 %s 的工具 %s 的 sensitiveColumns 必须是数组而不是 null", d.ID, tool.ID)
		}
		if tool.AccessesSensitiveData && len(tool.SensitiveColumns) == 0 {
			return fmt.Errorf("AI 资产 %s 的工具 %s 声明访问敏感数据，必须列出敏感列", d.ID, tool.ID)
		}
		if !tool.AccessesSensitiveData && len(tool.SensitiveColumns) > 0 {
			return fmt.Errorf("AI 资产 %s 的工具 %s 未声明访问敏感数据，不能列出敏感列", d.ID, tool.ID)
		}
		if tool.CallCount != nil && *tool.CallCount < 0 {
			return fmt.Errorf("AI 资产 %s 的工具 %s 调用量不能为负", d.ID, tool.ID)
		}
		if !tool.Evidence.Valid() {
			return fmt.Errorf("AI 资产 %s 的工具 %s 证据非法", d.ID, tool.ID)
		}
	}
	if err := d.Calls.Validate(); err != nil {
		return fmt.Errorf("AI 资产 %s 的调用分块：%w", d.ID, err)
	}
	if err := d.Exposure.Validate(); err != nil {
		return fmt.Errorf("AI 资产 %s 的敏感暴露：%w", d.ID, err)
	}
	if err := validateAIConfigChanges(d); err != nil {
		return err
	}
	if err := d.Trace.Validate(); err != nil {
		return fmt.Errorf("AI 资产 %s 的执行 Trace：%w", d.ID, err)
	}
	if err := d.Lineage.Validate(); err != nil {
		return fmt.Errorf("AI 资产 %s 的端到端血缘：%w", d.ID, err)
	}
	if strings.TrimSpace(d.Note) == "" {
		return fmt.Errorf("AI 资产 %s 必须给出治理说明", d.ID)
	}
	return nil
}

// ModelEndpointLike 表示该资产是否应当声明服务地址（模型 / Agent / 端点 / 函数 / 工具）。
func (d AIAssetDetail) ModelEndpointLike() bool {
	switch d.Kind {
	case AIAssetModel, AIAssetAgent, AIAssetEndpoint, AIAssetFunction, AIAssetTool:
		return strings.TrimSpace(d.Endpoint) != ""
	default:
		return false
	}
}

func validateAIConfigChanges(detail AIAssetDetail) error {
	if detail.ConfigChanges == nil {
		return fmt.Errorf("AI 资产 %s 的 configChanges 必须是数组而不是 null", detail.ID)
	}
	if !detail.ConfigChangeState.Valid() {
		return fmt.Errorf("AI 资产 %s 的配置变更状态非法：%q", detail.ID, detail.ConfigChangeState)
	}
	switch detail.ConfigChangeState {
	case DataStateCollected:
		if len(detail.ConfigChanges) == 0 {
			return fmt.Errorf("AI 资产 %s 声明配置变更已采集但没有任何记录", detail.ID)
		}
	case DataStateEmpty:
		if len(detail.ConfigChanges) != 0 {
			return fmt.Errorf("AI 资产 %s 的配置变更为空时不能携带记录", detail.ID)
		}
	case DataStateNotCollected, DataStateNotConnected, DataStatePermissionDenied, DataStateCollectionFailed:
		if len(detail.ConfigChanges) != 0 {
			return fmt.Errorf("AI 资产 %s 在 %s 状态下不能携带配置变更记录", detail.ID, detail.ConfigChangeState)
		}
		if strings.TrimSpace(detail.ConfigChangeNote) == "" {
			return fmt.Errorf("AI 资产 %s 在 %s 状态下必须说明配置变更未采集原因", detail.ID, detail.ConfigChangeState)
		}
	default:
		return fmt.Errorf("AI 资产 %s 的配置变更状态非法：%q", detail.ID, detail.ConfigChangeState)
	}
	for _, change := range detail.ConfigChanges {
		if err := change.Validate(); err != nil {
			return fmt.Errorf("AI 资产 %s 的配置变更：%w", detail.ID, err)
		}
	}
	return nil
}

// Validate 校验端到端链路的自洽性（不含血缘索引核对，见 ValidateAIChainAgainstLineage）。
func (l AIEndToEndLineage) Validate() error {
	if !l.State.Valid() {
		return fmt.Errorf("端到端链路状态非法：%q", l.State)
	}
	if !l.Evidence.Valid() {
		return fmt.Errorf("端到端链路证据非法：%+v", l.Evidence)
	}
	if l.Nodes == nil || l.Edges == nil {
		return errors.New("端到端链路的 nodes 与 edges 必须是数组而不是 null")
	}
	if strings.TrimSpace(l.Note) == "" {
		return errors.New("端到端链路必须说明证据来源")
	}
	if l.State != DataStateCollected {
		if len(l.Nodes) != 0 || len(l.Edges) != 0 {
			return fmt.Errorf("端到端链路在 %s 状态下不能携带节点或边", l.State)
		}
		if strings.TrimSpace(l.Reason) == "" {
			return fmt.Errorf("端到端链路在 %s 状态下必须写明原因", l.State)
		}
		return nil
	}
	if len(l.Nodes) < 2 {
		return errors.New("端到端链路至少需要两个节点")
	}
	if len(l.Edges) == 0 {
		return errors.New("端到端链路必须至少包含一条边")
	}
	nodes := map[string]AIChainNode{}
	for _, node := range l.Nodes {
		if strings.TrimSpace(node.NodeID) == "" || strings.TrimSpace(node.Name) == "" {
			return errors.New("端到端链路节点必须带节点 ID 与名称")
		}
		if !node.Kind.Valid() {
			return fmt.Errorf("端到端链路节点 %s 的血缘节点类型非法：%q", node.NodeID, node.Kind)
		}
		if node.AssetKind != "" && !node.AssetKind.Valid() {
			return fmt.Errorf("端到端链路节点 %s 的 AI 资产类型非法：%q", node.NodeID, node.AssetKind)
		}
		if !node.Source.Valid() {
			return fmt.Errorf("端到端链路节点 %s 的来源非法：%q", node.NodeID, node.Source)
		}
		if node.Source == AIChainNodeFromLineage && !node.InLineage {
			return fmt.Errorf("端到端链路节点 %s 声明来自血缘图，inLineage 必须为 true", node.NodeID)
		}
		if node.Source == AIChainNodeFromRegistry && node.InLineage {
			return fmt.Errorf("端到端链路节点 %s 来自 AI 资产登记，inLineage 必须为 false", node.NodeID)
		}
		if _, exists := nodes[node.NodeID]; exists {
			return fmt.Errorf("端到端链路存在重复节点 %s", node.NodeID)
		}
		if !node.Evidence.Valid() {
			return fmt.Errorf("端到端链路节点 %s 的证据非法", node.NodeID)
		}
		nodes[node.NodeID] = node
	}
	seen := map[string]bool{}
	for _, edge := range l.Edges {
		if _, ok := nodes[edge.FromNodeID]; !ok {
			return fmt.Errorf("端到端链路边引用了未知起点 %s", edge.FromNodeID)
		}
		if _, ok := nodes[edge.ToNodeID]; !ok {
			return fmt.Errorf("端到端链路边引用了未知终点 %s", edge.ToNodeID)
		}
		if !edge.Source.Valid() {
			return fmt.Errorf("端到端链路边 %s → %s 的来源非法：%q", edge.FromNodeID, edge.ToNodeID, edge.Source)
		}
		if strings.TrimSpace(edge.Purpose) == "" {
			return fmt.Errorf("端到端链路边 %s → %s 必须说明用途", edge.FromNodeID, edge.ToNodeID)
		}
		if edge.Source == AIChainEdgeLineage && strings.TrimSpace(edge.ProducerID) == "" {
			return fmt.Errorf("血缘边 %s → %s 必须带 producerId", edge.FromNodeID, edge.ToNodeID)
		}
		if !edge.Confidence.Valid() {
			return fmt.Errorf("端到端链路边 %s → %s 的因果置信度非法", edge.FromNodeID, edge.ToNodeID)
		}
		key := string(edge.Source) + "\x00" + edge.FromNodeID + "\x00" + edge.ToNodeID
		if seen[key] {
			return fmt.Errorf("端到端链路存在重复边 %s → %s", edge.FromNodeID, edge.ToNodeID)
		}
		seen[key] = true
		if !edge.Evidence.Valid() {
			return fmt.Errorf("端到端链路边 %s → %s 的证据非法", edge.FromNodeID, edge.ToNodeID)
		}
	}
	return nil
}

// ValidateAIChainAgainstLineage 断言链路与演示血缘图不矛盾：
//   - 声明来自血缘图的节点必须真实存在，且类型 / 名称一致；
//   - 血缘边的 producerId 必须能在血缘图中按 from → to 找到。
func ValidateAIChainAgainstLineage(chain AIEndToEndLineage, index *lineageIndex) error {
	if chain.State != DataStateCollected {
		return nil
	}
	if index == nil {
		return errors.New("演示血缘图未初始化，无法核对端到端链路")
	}
	for _, node := range chain.Nodes {
		if !node.InLineage {
			continue
		}
		lineageNode, ok := index.nodes[node.NodeID]
		if !ok {
			return fmt.Errorf("端到端链路节点 %s 声明来自血缘图，但演示血缘图中不存在", node.NodeID)
		}
		if lineageNode.Kind != node.Kind {
			return fmt.Errorf("端到端链路节点 %s 的类型 %q 与血缘图 %q 不一致", node.NodeID, node.Kind, lineageNode.Kind)
		}
		if lineageNode.Name != node.Name {
			return fmt.Errorf("端到端链路节点 %s 的名称 %q 与血缘图 %q 不一致", node.NodeID, node.Name, lineageNode.Name)
		}
	}
	for _, edge := range chain.Edges {
		if edge.Source != AIChainEdgeLineage {
			continue
		}
		positions, ok := index.tableEdgeByPair[edge.FromNodeID+"->"+edge.ToNodeID]
		if !ok || len(positions) == 0 {
			return fmt.Errorf("端到端链路的血缘边 %s → %s 在演示血缘图中不存在", edge.FromNodeID, edge.ToNodeID)
		}
		matched := false
		for _, position := range positions {
			if index.tableEdges[position].ProducerID == edge.ProducerID {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("端到端链路的血缘边 %s → %s 的 producerId %q 与血缘图不一致",
				edge.FromNodeID, edge.ToNodeID, edge.ProducerID)
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// 资产 AI 上下文
// ---------------------------------------------------------------------------

// AssetAIConsumer 是消费某个湖仓资产的 AI 资产摘要。
type AssetAIConsumer struct {
	AssetID              string             `json:"assetId"`
	Name                 string             `json:"name"`
	Kind                 AIAssetKind        `json:"kind"`
	Version              string             `json:"version"`
	Owner                string             `json:"owner"`
	Status               AIAssetStatus      `json:"status"`
	Purpose              string             `json:"purpose"`
	CallCount            *int64             `json:"callCount"`
	SampleState          AISampleState      `json:"sampleState"`
	TotalTokens          *int64             `json:"totalTokens"`
	ExposureRisk         AIRiskLevel        `json:"exposureRisk"`
	PolicyCoverage       AIPolicyCoverage   `json:"policyCoverage"`
	SensitiveColumnCount int                `json:"sensitiveColumnCount"`
	LowConfidenceCount   int                `json:"lowConfidenceCount"`
	TraceState           string             `json:"traceState"`
	GovernanceFlags      []AIGovernanceFlag `json:"governanceFlags"`
	Evidence             EvidenceMeta       `json:"evidence"`
}

// AIRiskCount 是风险等级的计数。
type AIRiskCount struct {
	Level AIRiskLevel `json:"level"`
	Count int         `json:"count"`
}

// AIPolicyCoverageCount 是策略覆盖状态的计数。
type AIPolicyCoverageCount struct {
	Coverage AIPolicyCoverage `json:"coverage"`
	Count    int              `json:"count"`
}

// AssetAIExposureSummary 是资产被 AI 消费的暴露摘要。
type AssetAIExposureSummary struct {
	ConsumerCount          int                     `json:"consumerCount"`
	SensitiveConsumerCount int                     `json:"sensitiveConsumerCount"`
	AttentionCount         int                     `json:"attentionCount"`
	MaxRisk                AIRiskLevel             `json:"maxRisk"`
	RiskCounts             []AIRiskCount           `json:"riskCounts"`
	CoverageCounts         []AIPolicyCoverageCount `json:"coverageCounts"`
	SensitiveColumns       []string                `json:"sensitiveColumns"`
	LowConfidenceCount     int                     `json:"lowConfidenceCount"`
	TotalTokens            *int64                  `json:"totalTokens"`
	Note                   string                  `json:"note"`
	Evidence               EvidenceMeta            `json:"evidence"`
}

// AssetAIContext 是 GET /api/v1/assets/{id}/ai 的单对象载荷。
type AssetAIContext struct {
	AssetID   string                 `json:"assetId"`
	AssetName string                 `json:"assetName"`
	Namespace string                 `json:"namespace"`
	Consumers []AssetAIConsumer      `json:"consumers"`
	Exposure  AssetAIExposureSummary `json:"exposure"`
	Chain     AIEndToEndLineage      `json:"chain"`
	Note      string                 `json:"note"`
	Evidence  EvidenceMeta           `json:"evidence"`
}

// Validate 校验资产 AI 上下文的内部一致性。
func (c AssetAIContext) Validate() error {
	if strings.TrimSpace(c.AssetID) == "" || strings.TrimSpace(c.AssetName) == "" {
		return errors.New("资产 AI 上下文必须带 assetId 与 assetName")
	}
	if !c.Evidence.Valid() {
		return fmt.Errorf("资产 AI 上下文证据非法：%+v", c.Evidence)
	}
	if c.Consumers == nil || c.Exposure.RiskCounts == nil || c.Exposure.CoverageCounts == nil {
		return errors.New("资产 AI 上下文的 consumers、riskCounts 与 coverageCounts 必须是数组而不是 null")
	}
	for _, consumer := range c.Consumers {
		if strings.TrimSpace(consumer.AssetID) == "" || strings.TrimSpace(consumer.Name) == "" {
			return errors.New("AI 消费者必须带资产 ID 与名称")
		}
		if !consumer.Kind.Valid() || !consumer.Status.Valid() || !consumer.ExposureRisk.Valid() || !consumer.PolicyCoverage.Valid() {
			return fmt.Errorf("AI 消费者 %s 的枚举值非法", consumer.AssetID)
		}
		if consumer.TraceState != TraceStateFieldMatch {
			return fmt.Errorf("AI 消费者 %s 的 traceState 必须是 %q", consumer.AssetID, TraceStateFieldMatch)
		}
		if !consumer.Evidence.Valid() {
			return fmt.Errorf("AI 消费者 %s 的证据非法", consumer.AssetID)
		}
	}
	if c.Exposure.ConsumerCount != len(c.Consumers) {
		return errors.New("暴露摘要的消费者计数与消费者清单不一致")
	}
	if !c.Exposure.MaxRisk.Valid() {
		return fmt.Errorf("暴露摘要的最大风险等级非法：%q", c.Exposure.MaxRisk)
	}
	if err := c.Chain.Validate(); err != nil {
		return fmt.Errorf("资产 AI 上下文链路：%w", err)
	}
	if strings.TrimSpace(c.Note) == "" {
		return errors.New("资产 AI 上下文必须说明治理边界")
	}
	return nil
}

// ---------------------------------------------------------------------------
// 查询参数
// ---------------------------------------------------------------------------

// AIAssetFilter 是 AI 资产列表的筛选条件；零值表示不过滤。
type AIAssetFilter struct {
	Kind   AIAssetKind
	Status AIAssetStatus
}

// ParseAIAssetFilter 解析 kind / status 查询参数；非法值返回 ErrAIAssetQueryInvalid。
func ParseAIAssetFilter(kindRaw, statusRaw string) (AIAssetFilter, error) {
	filter := AIAssetFilter{Kind: AIAssetKind(strings.TrimSpace(kindRaw)), Status: AIAssetStatus(strings.TrimSpace(statusRaw))}
	if filter.Kind != "" && !filter.Kind.Valid() {
		return AIAssetFilter{}, fmt.Errorf("%w：kind 必须是 %s，得到 %q",
			ErrAIAssetQueryInvalid, strings.Join(aiAssetKindStrings(), " / "), kindRaw)
	}
	if filter.Status != "" && !filter.Status.Valid() {
		return AIAssetFilter{}, fmt.Errorf("%w：status 必须是 %s，得到 %q",
			ErrAIAssetQueryInvalid, strings.Join(aiAssetStatusStrings(), " / "), statusRaw)
	}
	return filter, nil
}

func aiAssetKindStrings() []string {
	kinds := AIAssetKinds()
	out := make([]string, 0, len(kinds))
	for _, kind := range kinds {
		out = append(out, string(kind))
	}
	return out
}

func aiAssetStatusStrings() []string {
	statuses := AIAssetStatuses()
	out := make([]string, 0, len(statuses))
	for _, status := range statuses {
		out = append(out, string(status))
	}
	return out
}

// Matches 判断资产是否满足筛选条件。
func (f AIAssetFilter) Matches(detail AIAssetDetail) bool {
	if f.Kind != "" && detail.Kind != f.Kind {
		return false
	}
	if f.Status != "" && detail.Status != f.Status {
		return false
	}
	return true
}

// 错误定义：handler 依据这些错误映射 404 / 400。
var (
	// ErrAIAssetUnknown 表示 AI 资产不在演示域中（404 + not-connected）。
	ErrAIAssetUnknown = errors.New("当前 AI 资产演示数据中不存在该资产")
	// ErrAIAssetCatalogUnknown 表示湖仓资产不在演示目录中（404 + not-connected）。
	ErrAIAssetCatalogUnknown = errors.New("当前目录中不存在该资产，无法提供 AI 治理上下文")
	// ErrAIAssetQueryInvalid 表示列表筛选参数非法（400）。
	ErrAIAssetQueryInvalid = errors.New("AI 资产查询参数非法")
)

// ---------------------------------------------------------------------------
// 演示数据
// ---------------------------------------------------------------------------

// demoAIEvidence 构造 AI 资产演示证据：来源固定为内置 AI 资产演示数据，
// 观测时间为空，isEstimate=true。
func demoAIEvidence(window string) EvidenceMeta {
	return DemoEvidence(
		AIAssetsDemoSource,
		window,
		WithRetention("仅在演示环境有效 · 未连接真实模型调用、Token 计量、追踪与账单系统"),
	)
}

// aiAssetDomain 是 AI 资产演示域。
type aiAssetDomain struct {
	now     time.Time
	assets  map[string]*AIAssetDetail
	order   []string
	catalog map[string]Asset
	lineage *lineageIndex
	metrics map[string]MetricDefinitionSummary
}

// LineageKindForAIAssetKind 把 AI 资产类型映射到 lineage.go 的节点类型。
// 血缘图没有 vector-index / endpoint / tool 节点类型，这里给出固定映射与理由，
// 保证端到端链路与既有血缘图不矛盾。
func LineageKindForAIAssetKind(kind AIAssetKind) (LineageNodeKind, string) {
	switch kind {
	case AIAssetModel:
		return LineageKindModel, ""
	case AIAssetAgent:
		return LineageKindAgent, ""
	case AIAssetFeatureTable, AIAssetVectorIndex:
		return LineageKindFeature, "血缘图没有 vector-index 节点类型：特征表与向量索引都是派生的物化产物，按 feature 登记。"
	case AIAssetFunction, AIAssetEndpoint:
		return LineageKindModel, "血缘图没有 endpoint / function 节点类型：模型服务端点与函数属于模型服务侧节点，按 model 登记。"
	case AIAssetTool:
		return LineageKindAgent, "工具不是数据血缘节点：工具的访问范围通过所属 Agent 的节点体现。"
	default:
		return LineageKindTable, "未知 AI 资产类型：按 table 登记，仅用于占位展示。"
	}
}

// lineageKindForAIAssetKind 是内部包装，便于演示域构造。
func lineageKindForAIAssetKind(kind AIAssetKind) LineageNodeKind {
	lineageKind, _ := LineageKindForAIAssetKind(kind)
	return lineageKind
}

// chainEdgeSpec 是链路构造指令。
type chainEdgeSpec struct {
	from    string
	to      string
	source  AIChainEdgeSource
	purpose string
}

// buildAIChain 依据指令构造端到端链路：
//   - 节点优先从演示血缘图取元数据（保证与血缘图一致），否则从 AI 资产登记取；
//   - 血缘边自动带上血缘图的 producerId；声明依赖与服务关系必须给出用途。
func (d *aiAssetDomain) buildAIChain(root string, specs []chainEdgeSpec, window string) (AIEndToEndLineage, error) {
	nodes := map[string]AIChainNode{}
	order := make([]string, 0, len(specs)+1)
	addNode := func(nodeID string) error {
		if _, ok := nodes[nodeID]; ok {
			return nil
		}
		if d.lineage != nil {
			if lineageNode, ok := d.lineage.nodes[nodeID]; ok && lineageNode.Visibility == LineageVisibilityVisible {
				node := AIChainNode{
					NodeID:     nodeID,
					Name:       lineageNode.Name,
					Kind:       lineageNode.Kind,
					AssetID:    lineageNode.AssetID,
					Namespace:  lineageNode.Namespace,
					Owner:      lineageNode.Owner,
					Source:     AIChainNodeFromLineage,
					InLineage:  true,
					Registered: false,
					Evidence:   demoAIEvidence("端到端链路节点 · 血缘图 · " + lineageNode.Name),
				}
				if detail, ok := d.assets[nodeID]; ok {
					node.Registered = true
					node.AssetKind = detail.Kind
					node.AssetID = detail.ID
					node.Namespace = detail.NamespaceOr("AI 资产")
				} else if feature, ok := d.featureNodeKind(nodeID); ok {
					node.AssetKind = feature
				}
				nodes[nodeID] = node
				order = append(order, nodeID)
				return nil
			}
		}
		detail, ok := d.assets[nodeID]
		if !ok {
			return fmt.Errorf("端到端链路节点 %q 既不在演示血缘图，也不在 AI 资产登记中", nodeID)
		}
		nodes[nodeID] = AIChainNode{
			NodeID:     detail.ID,
			Name:       detail.Name,
			Kind:       lineageKindForAIAssetKind(detail.Kind),
			AssetKind:  detail.Kind,
			AssetID:    detail.ID,
			Namespace:  detail.NamespaceOr("AI 资产"),
			Owner:      detail.Owner,
			Source:     AIChainNodeFromRegistry,
			InLineage:  false,
			Registered: true,
			Note:       aiChainRegistryNote(detail.Kind),
			Evidence:   demoAIEvidence("端到端链路节点 · AI 资产登记 · " + detail.Name),
		}
		order = append(order, nodeID)
		return nil
	}
	if err := addNode(root); err != nil {
		return AIEndToEndLineage{}, err
	}
	edges := make([]AIChainEdge, 0, len(specs))
	edgeKeys := map[string]bool{}
	for _, spec := range specs {
		if err := addNode(spec.from); err != nil {
			return AIEndToEndLineage{}, err
		}
		if err := addNode(spec.to); err != nil {
			return AIEndToEndLineage{}, err
		}
		key := string(spec.source) + "\x00" + spec.from + "\x00" + spec.to
		if edgeKeys[key] {
			continue
		}
		edgeKeys[key] = true
		edge := AIChainEdge{
			FromNodeID: spec.from,
			ToNodeID:   spec.to,
			Source:     spec.source,
			Purpose:    strings.TrimSpace(spec.purpose),
			Confidence: IncidentEvidenceConfirmed,
			Evidence:   demoAIEvidence("端到端链路边 · " + spec.from + " → " + spec.to),
		}
		if spec.source == AIChainEdgeLineage {
			producerID, ok := d.lineageProducerID(spec.from, spec.to)
			if !ok {
				return AIEndToEndLineage{}, fmt.Errorf("端到端链路声明血缘边 %s → %s，但演示血缘图中没有该边", spec.from, spec.to)
			}
			edge.ProducerID = producerID
			if edge.Purpose == "" {
				return AIEndToEndLineage{}, fmt.Errorf("血缘边 %s → %s 必须说明用途", spec.from, spec.to)
			}
		}
		if spec.source == AIChainEdgeDeclaredDependency {
			if err := d.validateDeclaredDependency(spec.from, spec.to); err != nil {
				return AIEndToEndLineage{}, err
			}
		}
		if spec.source == AIChainEdgeServing {
			if err := d.validateServingEdge(spec.from, spec.to); err != nil {
				return AIEndToEndLineage{}, err
			}
		}
		if edge.Purpose == "" {
			return AIEndToEndLineage{}, fmt.Errorf("端到端链路边 %s → %s 必须说明用途", spec.from, spec.to)
		}
		edges = append(edges, edge)
	}
	orderedNodes := make([]AIChainNode, 0, len(order))
	for _, nodeID := range order {
		orderedNodes = append(orderedNodes, nodes[nodeID])
	}
	chain := AIEndToEndLineage{
		State:      DataStateCollected,
		RootNodeID: root,
		Nodes:      orderedNodes,
		Edges:      edges,
		Note: "端到端链路 = 数据 → 特征 / 向量索引 → 模型 / Agent → 服务端点：" +
			"lineage 边直接取自演示血缘图（含 producerId），declared-dependency 与 serving-endpoint 边来自 AI 资产登记，" +
			"两类边在界面上必须区分展示，不能把已声明的依赖当作执行证据。",
		Evidence: demoAIEvidence("端到端血缘 · " + root),
	}
	if err := chain.Validate(); err != nil {
		return AIEndToEndLineage{}, err
	}
	if err := ValidateAIChainAgainstLineage(chain, d.lineage); err != nil {
		return AIEndToEndLineage{}, err
	}
	return chain, nil
}

func aiChainRegistryNote(kind AIAssetKind) string {
	lineageKind, note := LineageKindForAIAssetKind(kind)
	if strings.TrimSpace(note) == "" {
		return fmt.Sprintf("该节点未出现在演示血缘图中：按 AI 资产登记，血缘节点类型为 %s。", lineageKind)
	}
	return note
}

// featureNodeKind 判断一个血缘节点是否对应特征表 / 向量索引类产物。
func (d *aiAssetDomain) featureNodeKind(nodeID string) (AIAssetKind, bool) {
	for _, detail := range d.assets {
		for _, source := range detail.FeatureSources {
			if source.NodeID == nodeID {
				return source.Kind, true
			}
		}
	}
	return "", false
}

func (d *aiAssetDomain) lineageProducerID(from, to string) (string, bool) {
	if d.lineage == nil {
		return "", false
	}
	positions, ok := d.lineage.tableEdgeByPair[from+"->"+to]
	if !ok || len(positions) == 0 {
		return "", false
	}
	return d.lineage.tableEdges[positions[0]].ProducerID, true
}

// validateDeclaredDependency 校验声明依赖边：终点 AI 资产必须登记了该数据对象或特征来源。
func (d *aiAssetDomain) validateDeclaredDependency(from, to string) error {
	detail, ok := d.assets[to]
	if !ok {
		return fmt.Errorf("声明依赖边 %s → %s 的终点不是已登记的 AI 资产", from, to)
	}
	for _, dependency := range detail.DataDependencies {
		if dependency.AssetID == from {
			return nil
		}
	}
	for _, source := range detail.FeatureSources {
		if source.NodeID == from {
			return nil
		}
	}
	return fmt.Errorf("AI 资产 %s 声明依赖 %s，但它既不在 dataDependencies 也不在 featureSources 中", to, from)
}

// validateServingEdge 校验服务关系边：起点是模型 / Agent，终点是服务端点。
func (d *aiAssetDomain) validateServingEdge(from, to string) error {
	source, ok := d.assets[from]
	if !ok {
		return fmt.Errorf("服务关系边 %s → %s 的起点不是已登记的 AI 资产", from, to)
	}
	if source.Kind != AIAssetModel && source.Kind != AIAssetAgent && source.Kind != AIAssetFunction {
		return fmt.Errorf("服务关系边 %s → %s 的起点必须是模型 / Agent / 函数，得到 %q", from, to, source.Kind)
	}
	target, ok := d.assets[to]
	if !ok {
		return fmt.Errorf("服务关系边 %s → %s 的终点不是已登记的 AI 资产", from, to)
	}
	if target.Kind != AIAssetEndpoint {
		return fmt.Errorf("服务关系边 %s → %s 的终点必须是服务端点，得到 %q", from, to, target.Kind)
	}
	return nil
}

// NamespaceOr 返回命名空间，缺失时使用兜底值。
func (d AIAssetDetail) NamespaceOr(fallback string) string {
	if namespace := strings.TrimSpace(d.Namespace); namespace != "" {
		return namespace
	}
	return fallback
}

// aiAssetNamespace 是演示 AI 资产的命名空间辅助函数。
func aiAssetNamespace(namespace string) string { return strings.TrimSpace(namespace) }

func cloneAIInt64(value *int64) *int64 {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func cloneAIFloat64(value *float64) *float64 {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func aiInt64(value int64) *int64       { return &value }
func aiFloat64(value float64) *float64 { return &value }

// estimateAIInferenceCost 按输入 / 输出单价（元 / 千 Token）估算成本，保留两位小数。
// 演示域与测试共用同一函数，避免出现两套成本口径。
func estimateAIInferenceCost(tokens AITokenUsage, inputCNYPer1K, outputCNYPer1K float64) float64 {
	amount := float64(tokens.InputTokens)/1000*inputCNYPer1K + float64(tokens.OutputTokens)/1000*outputCNYPer1K
	return math.Round(amount*100) / 100
}

// demoTraceNode 构造一个执行节点；置信度标签与说明由枚举派生，避免两处漂移。
func demoTraceNode(id string, kind AITraceNodeKind, label string, startedAt, endedAt time.Time, status AITraceNodeStatus, detail, matchField string, confidence IncidentEvidenceConfidence) AITraceNode {
	return AITraceNode{
		ID:              id,
		Kind:            kind,
		Label:           label,
		StartedAt:       startedAt.UTC(),
		EndedAt:         endedAt.UTC(),
		Status:          status,
		Detail:          detail,
		MatchField:      matchField,
		Confidence:      confidence,
		ConfidenceLabel: IncidentEvidenceConfidenceLabel(confidence),
		ConfidenceNote:  IncidentEvidenceConfidenceNote(confidence),
		Evidence:        demoAIEvidence("执行节点 · " + label),
	}
}

// demoAICostEstimate 构造 model-inference 估算成本，口径字段固定。
func demoAICostEstimate(tokens AITokenUsage, inputCNYPer1K, outputCNYPer1K float64, note string) AICostEstimate {
	amount := estimateAIInferenceCost(tokens, inputCNYPer1K, outputCNYPer1K)
	return AICostEstimate{
		Category:       CostCategoryModelInference,
		Basis:          CostBasisEstimate,
		AmountCNY:      amount,
		Currency:       "CNY",
		IsEstimate:     true,
		IsBill:         false,
		PricingBasis:   fmt.Sprintf("按输入 %.2f 元/千 Token、输出 %.2f 元/千 Token 估算", inputCNYPer1K, outputCNYPer1K),
		DelayHours:     CostCategoryEstimateDelayHours(CostCategoryModelInference),
		DelayNote:      "估算随用量与单价刷新而滞后：model-inference 类别估算延迟 1 小时，账单口径最长延迟 72 小时。",
		NonBillingNote: "这是估算值，不是账单项；不得用于财务结算或与账单口径相加。",
		Note:           note,
		Evidence:       demoAIEvidence("调用成本估算 · model-inference · 非账单"),
	}
}

// ---------------------------------------------------------------------------
// 演示域构造
// ---------------------------------------------------------------------------

// aiPolicyStates 把四类策略的展示状态打包，便于演示数据逐项声明。
type aiPolicyStates struct {
	rowFilter  PolicyDisplayState
	columnMask PolicyDisplayState
	tagPolicy  PolicyDisplayState
	projection PolicyDisplayState
}

func (s aiPolicyStates) apply(input SensitiveExposureInput) SensitiveExposureInput {
	input.RowFilterState = s.rowFilter
	input.ColumnMaskState = s.columnMask
	input.TagPolicyState = s.tagPolicy
	input.ProjectionState = s.projection
	return input
}

// aiAllEnforcedPolicies 是四类策略全部强制生效的形态。
var aiAllEnforcedPolicies = aiPolicyStates{
	rowFilter:  PolicyDisplayEnforced,
	columnMask: PolicyDisplayEnforced,
	tagPolicy:  PolicyDisplayEnforced,
	projection: PolicyDisplayEnforced,
}

// aiNoPolicies 是「已确认没有任何策略」的形态。
var aiNoPolicies = aiPolicyStates{
	rowFilter:  PolicyDisplayNotConfigured,
	columnMask: PolicyDisplayNotConfigured,
	tagPolicy:  PolicyDisplayNotConfigured,
	projection: PolicyDisplayNotConfigured,
}

// aiNotCollectedPolicies 是「策略未采集」的形态：不能当作未配置，也不能当作安全。
var aiNotCollectedPolicies = aiPolicyStates{
	rowFilter:  PolicyDisplayNotCollected,
	columnMask: PolicyDisplayNotCollected,
	tagPolicy:  PolicyDisplayNotCollected,
	projection: PolicyDisplayNotCollected,
}

// aiPartialPolicies 是「行过滤与投影限制已强制、列脱敏只声明未生效、标签策略未配置」的部分覆盖形态。
var aiPartialPolicies = aiPolicyStates{
	rowFilter:  PolicyDisplayEnforced,
	columnMask: PolicyDisplayDeclared,
	tagPolicy:  PolicyDisplayNotConfigured,
	projection: PolicyDisplayEnforced,
}

// aiDependency 依据演示目录构造数据依赖，避免资产名在两处漂移。
func aiDependency(domain *aiAssetDomain, assetID, purpose string, columns ...string) AIDataDependency {
	asset := domain.catalog[assetID]
	return AIDataDependency{
		AssetID:   assetID,
		AssetName: asset.Name,
		Columns:   append([]string{}, columns...),
		Purpose:   purpose,
		Evidence:  demoAIEvidence("数据依赖 · " + asset.Name),
	}
}

// aiSemanticView 依据步骤 21 的指标注册表构造语义视图引用。
func aiSemanticView(domain *aiAssetDomain, metricID, purpose string) AISemanticView {
	display := metricID
	if summary, ok := domain.metrics[metricID]; ok {
		display = summary.DisplayName
	}
	return AISemanticView{
		MetricID:    metricID,
		DisplayName: display,
		Purpose:     purpose,
		Evidence:    demoAIEvidence("语义视图 · " + display),
	}
}

// aiFeatureSource 依据血缘节点或 AI 资产构造特征 / 向量索引来源。
func aiFeatureSource(domain *aiAssetDomain, nodeID string, kind AIAssetKind, purpose string) AIFeatureSource {
	name := nodeID
	if domain.lineage != nil {
		if node, ok := domain.lineage.nodes[nodeID]; ok {
			name = node.Name
		}
	}
	if detail, ok := domain.assets[nodeID]; ok {
		name = detail.Name
	}
	return AIFeatureSource{
		NodeID:   nodeID,
		Name:     name,
		Kind:     kind,
		Purpose:  purpose,
		Evidence: demoAIEvidence("特征来源 · " + name),
	}
}

// aiSensitiveColumn 依据演示目录构造一列敏感分类（分类结构复用 access.go）。
func aiSensitiveColumn(domain *aiAssetDomain, assetID, column string, tag SensitiveTag, source ClassificationSource, confidence float64, note string) AISensitiveColumn {
	asset := domain.catalog[assetID]
	return AISensitiveColumn{
		AssetID:   assetID,
		AssetName: asset.Name,
		Classification: SensitiveClassification{
			Column:     column,
			Tag:        tag,
			Source:     source,
			Confidence: confidence,
			Note:       note,
		},
	}
}

// aiTool 构造一条工具登记。
func aiTool(id, name, purpose string, sensitive bool, columns []string, callCount int64, note string) AIToolUsage {
	if columns == nil {
		columns = []string{}
	}
	return AIToolUsage{
		ID:                    id,
		Name:                  name,
		Purpose:               purpose,
		AccessesSensitiveData: sensitive,
		SensitiveColumns:      columns,
		CallCount:             aiInt64(callCount),
		Note:                  note,
		Evidence:              demoAIEvidence("工具登记 · " + name),
	}
}

// aiConfigChangeItem 构造一条变更项；changed 由前后值差异推导。
func aiConfigChangeItem(kind AIConfigChangeKind, label, before, after string) AIConfigChangeItem {
	return AIConfigChangeItem{
		Kind:    kind,
		Label:   label,
		Before:  before,
		After:   after,
		Changed: strings.TrimSpace(before) != strings.TrimSpace(after),
	}
}

// aiConfigChange 构造一条配置变更记录；摘要由差异函数生成，避免两处口径。
func aiConfigChange(id string, at time.Time, changedBy string, items []AIConfigChangeItem) AIConfigChange {
	diff := DiffAIConfigChangeItems(items)
	return AIConfigChange{
		ID:        id,
		ChangedAt: at.UTC(),
		ChangedBy: changedBy,
		Items:     items,
		Summary:   diff.Text,
		Evidence:  demoAIEvidence("配置变更 · " + id),
	}
}

// demoTrace 构造执行 Trace 分块：全部节点为字段匹配关联，不产生 traceId。
func demoTrace(nodes []AITraceNode, window string) AIExecutionTrace {
	ordered := append([]AITraceNode{}, nodes...)
	SortAITraceNodes(ordered)
	return AIExecutionTrace{
		State:            DataStateCollected,
		TraceState:       TraceStateFieldMatch,
		TraceStateLabel:  TraceStateLabel,
		Explanation:      AITraceBoundaryNote,
		DistributedTrace: false,
		MatchFields:      []string{"aiAssetId", "requestKey"},
		Nodes:            ordered,
		Note:             "执行节点来自演示编排：同一 requestKey 在各系统的记录被按字段相等并联，时间顺序不代表因果传播。",
		Evidence:         demoAIEvidence("执行 Trace · " + window),
	}
}

// demoAIChain 构造端到端链路；编排失败时降级为 not-collected 并写明原因，
// 保证控制面启动不会被演示数据的编排错误阻断（测试会断言所有链路都是 collected）。
func demoAIChain(domain *aiAssetDomain, root string, specs []chainEdgeSpec) AIEndToEndLineage {
	chain, err := domain.buildAIChain(root, specs, "端到端血缘 · "+root)
	if err != nil {
		return AIEndToEndLineage{
			State:    DataStateNotCollected,
			Reason:   "端到端链路未编排：" + err.Error(),
			Nodes:    []AIChainNode{},
			Edges:    []AIChainEdge{},
			Note:     "端到端链路没有可用的编排结果：不能据此判断数据到模型、模型到服务的依赖关系。",
			Evidence: demoAIEvidence("端到端血缘 · " + root),
		}
	}
	return chain
}

// demoAIExposure 构造敏感暴露；编排失败时降级为未采集，绝不静默产出一个「低风险」结论。
func demoAIExposure(input SensitiveExposureInput, evidence EvidenceMeta) SensitiveExposure {
	exposure, err := BuildSensitiveExposure(input, evidence)
	if err != nil {
		return SensitiveExposure{
			AccessesSensitive: false,
			ScanState:         DataStateNotCollected,
			ScanReason:        "敏感暴露未编排：" + err.Error(),
			Threshold:         NormalizeSensitivityThreshold(input.Threshold),
			Columns:           []SensitiveColumnExposure{},
			PolicyCoverage:    AIPolicyNotCollected,
			PolicyNote:        AIPolicyCoverageNote(AIPolicyNotCollected),
			RowFilterState:    PolicyDisplayNotCollected,
			ColumnMaskState:   PolicyDisplayNotCollected,
			TagPolicyState:    PolicyDisplayNotCollected,
			ProjectionState:   PolicyDisplayNotCollected,
			AccessWindow:      strings.TrimSpace(input.AccessWindow),
			RiskLevel:         AIRiskUndetermined,
			RiskReasons:       []string{"敏感暴露未编排：不能视为已安全。"},
			Note:              AISensitiveExposureNote,
			Evidence:          evidence,
		}
	}
	return exposure
}

func ptrAICost(cost AICostEstimate) *AICostEstimate { return &cost }

// demoChurnModelAsset：健康形态 —— 敏感列被完整行列策略覆盖，样本充足。
func demoChurnModelAsset(domain *aiAssetDomain) AIAssetDetail {
	tokens := AITokenUsage{InputTokens: 18_420_000, OutputTokens: 4_110_000, TotalTokens: 22_530_000}
	base := domain.now.Add(-6 * time.Minute)
	return AIAssetDetail{
		ID: "model-churn-propensity", Name: "churn_propensity_v3", Namespace: "ML · 增长模型",
		Kind: AIAssetModel, Version: "v3", Owner: "增长算法组 · 林越", Status: AIAssetActive,
		Endpoint:    "https://ml-serving.lakeview.internal/v1/models/churn-propensity",
		Description: "预测未来 30 天流失概率的梯度提升模型：输出 0–1 概率分数，供增长运营排优先级，不直接对客输出。",
		DataDependencies: []AIDataDependency{
			aiDependency(domain, "events", "训练与打分的行为特征来源", "user_id", "event_time", "page_url"),
			aiDependency(domain, "customer", "会员等级作为分群特征", "customer_id", "membership_tier"),
		},
		FeatureSources: []AIFeatureSource{
			aiFeatureSource(domain, "feature-utm-attribution", AIAssetFeatureTable, "UTM 归因特征表提供渠道维度特征"),
			aiFeatureSource(domain, "vidx-customer-segments", AIAssetVectorIndex, "相似客户向量召回作为冷启动特征"),
		},
		SemanticViews: []AISemanticView{},
		Tools:         []AIToolUsage{},
		Calls: AICallMetrics{
			State: DataStateCollected, SampleState: AISampleSufficient, Window: "近 7 天",
			CallCount: aiInt64(1_284_600), MinSamples: MinAIAssetCallSamples, Tokens: &tokens,
			LatencyP50Ms: aiFloat64(42), LatencyP95Ms: aiFloat64(118), ErrorRate: aiFloat64(0.0042),
			Cost: ptrAICost(demoAICostEstimate(tokens, 0.04, 0.12, "批量打分任务：按日全量打分一次。")),
			Note: AITokenCostNote, Evidence: demoAIEvidence("调用与成本 · churn_propensity_v3"),
		},
		Exposure: demoAIExposure(aiAllEnforcedPolicies.apply(SensitiveExposureInput{
			ScanState: DataStateCollected, Threshold: DefaultSensitivityThreshold,
			Columns: []AISensitiveColumn{
				aiSensitiveColumn(domain, "customer", "customer_id", SensitivePII, ClassificationManual, 0.98, "客户主键，人工确认属于个人信息。"),
				aiSensitiveColumn(domain, "events", "user_id", SensitivePII, ClassificationInheritedFromLineage, 0.74, "来自行为流，沿血缘继承的匿名用户标识。"),
			},
			SensitiveAccessCount7d: aiInt64(118_240), AccessWindow: "近 7 天",
			Note: AISensitiveExposureNote,
		}), demoAIEvidence("敏感暴露 · churn_propensity_v3")),
		ConfigChanges: []AIConfigChange{
			aiConfigChange("change-churn-v3-model", domain.now.Add(-9*24*time.Hour), "林越（增长算法组）", []AIConfigChangeItem{
				aiConfigChangeItem(AIConfigModelVersion, "模型版本", "churn_propensity_v2", "churn_propensity_v3"),
				aiConfigChangeItem(AIConfigDataObject, "训练数据对象", "events + customer_360（会员等级）", "events + customer_360（会员等级 + 客户标签）"),
				aiConfigChangeItem(AIConfigSemanticView, "特征口径", "utm_attribution_v1", "utm_attribution_v2"),
			}),
			aiConfigChange("change-churn-v2-model", domain.now.Add(-32*24*time.Hour), "林越（增长算法组）", []AIConfigChangeItem{
				aiConfigChangeItem(AIConfigModelVersion, "模型版本", "churn_propensity_v1", "churn_propensity_v2"),
				aiConfigChangeItem(AIConfigLifecycle, "服务端点", "未部署", "ml-serving/churn-propensity"),
			}),
		},
		ConfigChangeState: DataStateCollected,
		ConfigChangeNote:  "配置变更来自演示编排：模型注册表、特征口径与服务端点的倒换记录。",
		Trace: demoTrace([]AITraceNode{
			demoTraceNode("trace-churn-1", AITraceToolCall, "拉取打分批次", base, base.Add(240*time.Millisecond), AITraceStatusOK,
				"调度器读取当日待打分用户批次（1,284,600 条）", "aiAssetId", IncidentEvidenceConfirmed),
			demoTraceNode("trace-churn-2", AITraceDataRead, "读取特征表", base.Add(260*time.Millisecond), base.Add(2*time.Second), AITraceStatusOK,
				"读取 feature-utm-attribution 与客户分群向量索引", "requestKey", IncidentEvidenceConfirmed),
			demoTraceNode("trace-churn-3", AITraceDataRead, "读取会员等级缓存", base.Add(2*time.Second+120*time.Millisecond), base.Add(2*time.Second+380*time.Millisecond), AITraceStatusOK,
				"会员等级来自离线缓存，只有时间窗口重合", "requestKey", IncidentEvidenceTemporal),
			demoTraceNode("trace-churn-4", AITraceModelCall, "模型打分", base.Add(3*time.Second), base.Add(96*time.Second), AITraceStatusOK,
				"梯度提升模型批量打分，输出流失概率", "requestKey", IncidentEvidenceConfirmed),
			demoTraceNode("trace-churn-5", AITraceReturn, "写入打分结果", base.Add(96*time.Second+80*time.Millisecond), base.Add(97*time.Second), AITraceStatusOK,
				"结果写入 customer_360_daily 的降级副本", "requestKey", IncidentEvidenceConfirmed),
		}, "churn_propensity_v3"),
		Lineage: demoAIChain(domain, "model-churn-propensity", []chainEdgeSpec{
			{from: "dt-growth-funnel", to: "feature-utm-attribution", source: AIChainEdgeLineage, purpose: "行为漏斗生成 UTM 归因特征"},
			{from: "dt-growth-funnel", to: "model-churn-propensity", source: AIChainEdgeLineage, purpose: "训练样本直接取自增长漏斗动态表"},
			{from: "feature-utm-attribution", to: "vidx-customer-segments", source: AIChainEdgeDeclaredDependency, purpose: "归因特征写入客户分群向量索引"},
			{from: "vidx-customer-segments", to: "model-churn-propensity", source: AIChainEdgeDeclaredDependency, purpose: "向量召回结果作为冷启动特征"},
			{from: "model-churn-propensity", to: "endpoint-ai-serving", source: AIChainEdgeServing, purpose: "模型部署到统一 AI 服务端点"},
		}),
		Note:     "演示 AI 资产：调用量、Token、延迟与成本均为内置编排；敏感列被行 / 列策略完整覆盖，风险等级为低。",
		Evidence: demoAIEvidence("AI 资产 · churn_propensity_v3"),
	}
}

// demoFraudModelAsset：访问敏感列但策略仅部分覆盖（中风险）。
func demoFraudModelAsset(domain *aiAssetDomain) AIAssetDetail {
	tokens := AITokenUsage{InputTokens: 9_120_000, OutputTokens: 1_830_000, TotalTokens: 10_950_000}
	base := domain.now.Add(-4 * time.Minute)
	return AIAssetDetail{
		ID: "model-fraud-detection", Name: "fraud_detection_v2", Namespace: "ML · 风控模型",
		Kind: AIAssetModel, Version: "v2", Owner: "风控算法组 · 韩沐", Status: AIAssetActive,
		Endpoint:    "https://ml-serving.lakeview.internal/v1/models/fraud-detection",
		Description: "支付实时反欺诈模型：对每笔支付尝试给出风险分，命中阈值时进入人工复核队列。",
		DataDependencies: []AIDataDependency{
			aiDependency(domain, "payment", "支付金额与渠道是核心风险特征", "payment_id", "amount", "channel", "currency"),
			aiDependency(domain, "orders", "订单客户与履约仓用于关联分析", "customer_id", "warehouse_id"),
		},
		FeatureSources: []AIFeatureSource{},
		SemanticViews:  []AISemanticView{},
		Tools:          []AIToolUsage{},
		Calls: AICallMetrics{
			State: DataStateCollected, SampleState: AISampleSufficient, Window: "近 7 天",
			CallCount: aiInt64(486_200), MinSamples: MinAIAssetCallSamples, Tokens: &tokens,
			LatencyP50Ms: aiFloat64(28), LatencyP95Ms: aiFloat64(76), ErrorRate: aiFloat64(0.0125),
			Cost: ptrAICost(demoAICostEstimate(tokens, 0.04, 0.12, "实时支付风控：按笔计费。")),
			Note: AITokenCostNote, Evidence: demoAIEvidence("调用与成本 · fraud_detection_v2"),
		},
		Exposure: demoAIExposure(aiPartialPolicies.apply(SensitiveExposureInput{
			ScanState: DataStateCollected, Threshold: DefaultSensitivityThreshold,
			Columns: []AISensitiveColumn{
				aiSensitiveColumn(domain, "payment", "amount", SensitiveFinancial, ClassificationManual, 0.95, "清算金额，人工确认为财务敏感字段。"),
				aiSensitiveColumn(domain, "orders", "customer_id", SensitivePII, ClassificationManual, 0.99, "客户主键，人工确认属于个人信息。"),
			},
			SensitiveAccessCount7d: aiInt64(486_200), AccessWindow: "近 7 天",
			Note: "部分覆盖：行过滤与投影限制已强制，列脱敏只声明未生效，标签策略未配置；金额与客户主键存在原值返回风险。",
		}), demoAIEvidence("敏感暴露 · fraud_detection_v2")),
		ConfigChanges: []AIConfigChange{
			aiConfigChange("change-fraud-v2-model", domain.now.Add(-21*24*time.Hour), "韩沐（风控算法组）", []AIConfigChangeItem{
				aiConfigChangeItem(AIConfigModelVersion, "模型版本", "fraud_detection_v1", "fraud_detection_v2"),
				aiConfigChangeItem(AIConfigDataObject, "风险特征", "payment.amount + channel", "payment.amount + channel + currency"),
			}),
		},
		ConfigChangeState: DataStateCollected,
		ConfigChangeNote:  "配置变更来自演示编排：模型版本与风险特征字段的倒换记录。",
		Trace: demoTrace([]AITraceNode{
			demoTraceNode("trace-fraud-1", AITraceDataRead, "读取支付事件", base, base.Add(180*time.Millisecond), AITraceStatusOK,
				"读取 payment_wide 的金额、渠道与币种", "aiAssetId", IncidentEvidenceConfirmed),
			demoTraceNode("trace-fraud-2", AITraceToolCall, "查询订单上下文", base.Add(200*time.Millisecond), base.Add(620*time.Millisecond), AITraceStatusOK,
				"按 order_id 查询履约仓与客户画像", "requestKey", IncidentEvidenceConfirmed),
			demoTraceNode("trace-fraud-3", AITraceModelCall, "模型推理", base.Add(640*time.Millisecond), base.Add(720*time.Millisecond), AITraceStatusOK,
				"输出风险分 0.87，命中人工复核阈值", "requestKey", IncidentEvidenceConfirmed),
			demoTraceNode("trace-fraud-4", AITraceReturn, "返回风控决策", base.Add(730*time.Millisecond), base.Add(760*time.Millisecond), AITraceStatusOK,
				"返回 200 · 建议人工复核", "requestKey", IncidentEvidenceConfirmed),
		}, "fraud_detection_v2"),
		Lineage: demoAIChain(domain, "model-fraud-detection", []chainEdgeSpec{
			{from: "payment", to: "model-fraud-detection", source: AIChainEdgeDeclaredDependency, purpose: "支付宽表提供实时风险特征"},
			{from: "orders", to: "model-fraud-detection", source: AIChainEdgeDeclaredDependency, purpose: "订单上下文提供客户与履约仓维度"},
			{from: "model-fraud-detection", to: "endpoint-ai-serving", source: AIChainEdgeServing, purpose: "模型部署到统一 AI 服务端点"},
		}),
		Note:     "演示 AI 资产：访问敏感列但策略仅部分覆盖，风险等级为中；补齐列脱敏与标签策略前不得放开原值查询。",
		Evidence: demoAIEvidence("AI 资产 · fraud_detection_v2"),
	}
}

// demoGrowthCopilotAsset：只有低置信度分类且没有任何策略（高风险建议）的 Agent，
// 使用步骤 21 的语义指标并登记 3 个工具。
func demoGrowthCopilotAsset(domain *aiAssetDomain) AIAssetDetail {
	tokens := AITokenUsage{InputTokens: 2_180_000, OutputTokens: 640_000, TotalTokens: 2_820_000}
	base := domain.now.Add(-12 * time.Minute)
	return AIAssetDetail{
		ID: "agent-growth-copilot", Name: "growth_copilot_agent", Namespace: "AI · 增长助手",
		Kind: AIAssetAgent, Version: "2026.11", Owner: "增长平台组 · 许晨", Status: AIAssetActive,
		Endpoint:    "https://ai-gateway.lakeview.internal/agents/growth-copilot",
		Description: "自然语言问数 Agent：把增长团队的业务问题翻译为语义指标查询，解释结果并给出拆解建议。",
		DataDependencies: []AIDataDependency{
			aiDependency(domain, "orders", "订单数指标与客户拆解依赖订单事实", "order_id", "customer_id", "event_time"),
			aiDependency(domain, "events", "活跃与渠道拆解依赖行为事件", "user_id", "properties"),
		},
		FeatureSources: []AIFeatureSource{
			aiFeatureSource(domain, "feature-utm-attribution", AIAssetFeatureTable, "渠道归因特征用于回答渠道效果问题"),
		},
		SemanticViews: []AISemanticView{
			aiSemanticView(domain, "metric-net-revenue", "回答收入类问题：本月净收入与区域拆分"),
			aiSemanticView(domain, "metric-active-customers", "回答活跃客户类问题：月活与会员等级拆解"),
		},
		Tools: []AIToolUsage{
			aiTool("semantic_query", "语义指标查询", "按指标 ID 与维度查询步骤 21 的语义指标", false, nil, 6_120, "只命中语义层指标，不允许直接拼接 SQL。"),
			aiTool("read_customer_profile", "读取客户画像", "读取会员等级与客户标签用于分群解释", true, []string{"tags"}, 1_480, "访问 customer_360.tags，需列脱敏策略覆盖。"),
			aiTool("run_order_lookup", "订单明细查询", "按 order_id 查询订单与支付明细用于核对口径", true, []string{"customer_id"}, 1_040, "访问 fact_orders.customer_id（PII）。"),
		},
		Calls: AICallMetrics{
			State: DataStateCollected, SampleState: AISampleSufficient, Window: "近 7 天",
			CallCount: aiInt64(8_640), MinSamples: MinAIAssetCallSamples, Tokens: &tokens,
			LatencyP50Ms: aiFloat64(1_240), LatencyP95Ms: aiFloat64(3_860), ErrorRate: aiFloat64(0.031),
			Cost: ptrAICost(demoAICostEstimate(tokens, 0.08, 0.24, "问数会话：多轮对话与工具调用合并计费。")),
			Note: AITokenCostNote, Evidence: demoAIEvidence("调用与成本 · growth_copilot_agent"),
		},
		Exposure: demoAIExposure(aiNoPolicies.apply(SensitiveExposureInput{
			ScanState: DataStateCollected, Threshold: DefaultSensitivityThreshold,
			Columns: []AISensitiveColumn{
				aiSensitiveColumn(domain, "orders", "payload", SensitiveFinancial, ClassificationAutomatedScanner, 0.58, "自动扫描认为订单明细可能含金额字段，置信度低于阈值。"),
				aiSensitiveColumn(domain, "events", "properties", SensitivePII, ClassificationAutomatedScanner, 0.62, "自动扫描认为自定义属性可能含个人信息，置信度低于阈值。"),
			},
			SensitiveAccessCount7d: aiInt64(8_640), AccessWindow: "近 7 天",
			Note: "只有低置信度分类且没有任何行 / 列策略：按高风险建议处理；分类本身也需人工复核后才能定级。",
		}), demoAIEvidence("敏感暴露 · growth_copilot_agent")),
		ConfigChanges: []AIConfigChange{
			aiConfigChange("change-copilot-tools", domain.now.Add(-6*24*time.Hour), "许晨（增长平台组）", []AIConfigChangeItem{
				aiConfigChangeItem(AIConfigToolSet, "工具集", "semantic_query, read_customer_profile", "semantic_query, read_customer_profile, run_order_lookup"),
				aiConfigChangeItem(AIConfigSystemPrompt, "系统提示", "只回答语义指标问题", "只回答语义指标问题；不得输出敏感列原值，如需明细请引导到资产页面"),
			}),
			aiConfigChange("change-copilot-semantics", domain.now.Add(-14*24*time.Hour), "许晨（增长平台组）", []AIConfigChangeItem{
				aiConfigChangeItem(AIConfigSemanticView, "语义视图", "仅净收入", "净收入 + 活跃客户数"),
				aiConfigChangeItem(AIConfigModelVersion, "模型版本", "2026.09", "2026.11"),
			}),
			aiConfigChange("change-copilot-prompt", domain.now.Add(-3*24*time.Hour), "顾妍（客户数据域）", []AIConfigChangeItem{
				aiConfigChangeItem(AIConfigSystemPrompt, "敏感数据约束", "未声明", "禁止展示 customer_id / tags 原值，只允许聚合与脱敏结果"),
			}),
		},
		ConfigChangeState: DataStateCollected,
		ConfigChangeNote:  "配置变更来自演示编排：工具集、系统提示与语义视图的变更记录。",
		Trace: demoTrace([]AITraceNode{
			demoTraceNode("trace-copilot-1", AITraceToolCall, "查询语义指标", base, base.Add(360*time.Millisecond), AITraceStatusOK,
				"调用 semantic_query 读取 metric-net-revenue", "aiAssetId", IncidentEvidenceConfirmed),
			demoTraceNode("trace-copilot-2", AITraceDataRead, "读取支付宽表", base.Add(380*time.Millisecond), base.Add(920*time.Millisecond), AITraceStatusOK,
				"读取净收入所需金额与渠道列", "requestKey", IncidentEvidenceConfirmed),
			demoTraceNode("trace-copilot-3", AITraceToolCall, "读取客户画像", base.Add(960*time.Millisecond), base.Add(2*time.Second+120*time.Millisecond), AITraceStatusOK,
				"调用 read_customer_profile（访问 customer_360.tags）", "requestKey", IncidentEvidenceConfirmed),
			demoTraceNode("trace-copilot-4", AITraceModelCall, "生成回答", base.Add(2*time.Second+180*time.Millisecond), base.Add(3*time.Second+640*time.Millisecond), AITraceStatusOK,
				"模型生成区域拆分解释与下一步建议", "requestKey", IncidentEvidenceConfirmed),
			demoTraceNode("trace-copilot-5", AITraceReturn, "返回应答", base.Add(3*time.Second+660*time.Millisecond), base.Add(3*time.Second+720*time.Millisecond), AITraceStatusOK,
				"返回 200 · 附带指标口径与证据引用", "requestKey", IncidentEvidenceConfirmed),
		}, "growth_copilot_agent"),
		Lineage: demoAIChain(domain, "agent-growth-copilot", []chainEdgeSpec{
			{from: "dt-growth-funnel", to: "feature-utm-attribution", source: AIChainEdgeLineage, purpose: "行为漏斗生成渠道归因特征"},
			{from: "dt-growth-funnel", to: "agent-growth-copilot", source: AIChainEdgeLineage, purpose: "Agent 通过工具读取增长漏斗动态表"},
			{from: "feature-utm-attribution", to: "agent-growth-copilot", source: AIChainEdgeDeclaredDependency, purpose: "渠道效果问题使用归因特征回答"},
			{from: "agent-growth-copilot", to: "endpoint-ai-serving", source: AIChainEdgeServing, purpose: "Agent 通过统一 AI 服务端点对外提供"},
		}),
		Note: "演示 AI 资产：使用步骤 21 的净收入与活跃客户数指标，并登记 3 个工具；" +
			"只有低置信度分类且没有任何策略，按高风险建议处理。",
		Evidence: demoAIEvidence("AI 资产 · growth_copilot_agent"),
	}
}

// demoSupportTriageAsset：策略未采集（not-collected），不能视为已安全。
func demoSupportTriageAsset(domain *aiAssetDomain) AIAssetDetail {
	tokens := AITokenUsage{InputTokens: 6_420_000, OutputTokens: 1_120_000, TotalTokens: 7_540_000}
	base := domain.now.Add(-9 * time.Minute)
	return AIAssetDetail{
		ID: "agent-support-triage", Name: "support_triage_agent", Namespace: "AI · 客户服务",
		Kind: AIAssetAgent, Version: "2026.09", Owner: "客户服务技术组 · 罗晴", Status: AIAssetActive,
		Endpoint:    "https://ai-gateway.lakeview.internal/agents/support-triage",
		Description: "客服工单分诊 Agent：检索订单摘要与客户分群上下文，生成分诊建议与回复草稿，最终由人工确认发送。",
		DataDependencies: []AIDataDependency{
			aiDependency(domain, "orders", "按订单检索事实与状态", "order_id", "event_time"),
			aiDependency(domain, "customer", "客户标签用于分群说明", "customer_id", "tags"),
		},
		FeatureSources: []AIFeatureSource{
			aiFeatureSource(domain, "vidx-customer-segments", AIAssetVectorIndex, "相似客户召回用于分诊参考"),
		},
		SemanticViews: []AISemanticView{},
		Tools: []AIToolUsage{
			aiTool("read_order_summary", "读取订单摘要", "按 order_id 读取订单摘要与履约状态", true, []string{"customer_id"}, 12_960, "访问 fact_orders.customer_id（PII）。"),
			aiTool("read_customer_segment", "读取客户分群", "读取客户标签与会员等级", true, []string{"tags"}, 5_320, "访问 customer_360.tags（PII）。"),
			aiTool("draft_reply", "生成回复草稿", "基于上下文生成客服回复草稿（不直接发送）", false, nil, 3_120, "只生成草稿，发送动作由人工执行。"),
		},
		Calls: AICallMetrics{
			State: DataStateCollected, SampleState: AISampleSufficient, Window: "近 7 天",
			CallCount: aiInt64(21_480), MinSamples: MinAIAssetCallSamples, Tokens: &tokens,
			LatencyP50Ms: aiFloat64(980), LatencyP95Ms: aiFloat64(2_940), ErrorRate: aiFloat64(0.018),
			Cost: ptrAICost(demoAICostEstimate(tokens, 0.06, 0.18, "客服分诊会话：检索 + 生成合并计费。")),
			Note: AITokenCostNote, Evidence: demoAIEvidence("调用与成本 · support_triage_agent"),
		},
		Exposure: demoAIExposure(aiNotCollectedPolicies.apply(SensitiveExposureInput{
			ScanState: DataStateCollected, Threshold: DefaultSensitivityThreshold,
			Columns: []AISensitiveColumn{
				aiSensitiveColumn(domain, "customer", "customer_id", SensitivePII, ClassificationManual, 0.97, "客户主键，人工确认属于个人信息。"),
				aiSensitiveColumn(domain, "customer", "tags", SensitivePII, ClassificationAutomatedScanner, 0.72, "客户标签可能含联系方式与内部标记。"),
			},
			SensitiveAccessCount7d: aiInt64(21_480), AccessWindow: "近 7 天",
			Note: AIPolicyNotCollectedNote,
		}), demoAIEvidence("敏感暴露 · support_triage_agent")),
		ConfigChanges:     []AIConfigChange{},
		ConfigChangeState: DataStateNotCollected,
		ConfigChangeNote:  "未采集配置变更历史：Prompt 仓库与 Agent 注册表的变更事件尚未接入，不能假设配置从未变更。",
		Trace: demoTrace([]AITraceNode{
			demoTraceNode("trace-triage-1", AITraceToolCall, "检索订单摘要", base, base.Add(420*time.Millisecond), AITraceStatusOK,
				"调用 read_order_summary 按 order_id 检索", "aiAssetId", IncidentEvidenceConfirmed),
			demoTraceNode("trace-triage-2", AITraceDataRead, "读取客户分群向量", base.Add(440*time.Millisecond), base.Add(1*time.Second+60*time.Millisecond), AITraceStatusOK,
				"从 customer_segment_index 召回相似客户分群", "requestKey", IncidentEvidenceConfirmed),
			demoTraceNode("trace-triage-3", AITraceToolCall, "读取客户标签", base.Add(1*time.Second+80*time.Millisecond), base.Add(1*time.Second+520*time.Millisecond), AITraceStatusError,
				"调用 read_customer_segment 被拒绝：缺少列脱敏策略", "requestKey", IncidentEvidenceConfirmed),
			demoTraceNode("trace-triage-4", AITraceModelCall, "生成分诊建议", base.Add(1*time.Second+560*time.Millisecond), base.Add(2*time.Second+940*time.Millisecond), AITraceStatusOK,
				"模型基于脱敏上下文生成分诊建议", "requestKey", IncidentEvidenceConfirmed),
			demoTraceNode("trace-triage-5", AITraceReturn, "返回分诊草稿", base.Add(2*time.Second+960*time.Millisecond), base.Add(3*time.Second+40*time.Millisecond), AITraceStatusOK,
				"返回 200 · 回复草稿待人工确认", "requestKey", IncidentEvidenceConfirmed),
		}, "support_triage_agent"),
		Lineage: demoAIChain(domain, "agent-support-triage", []chainEdgeSpec{
			{from: "orders", to: "agent-support-triage", source: AIChainEdgeDeclaredDependency, purpose: "订单摘要作为分诊事实来源"},
			{from: "customer", to: "agent-support-triage", source: AIChainEdgeDeclaredDependency, purpose: "客户标签作为分群说明来源"},
			{from: "vidx-customer-segments", to: "agent-support-triage", source: AIChainEdgeDeclaredDependency, purpose: "相似客户召回用于分诊参考"},
			{from: "agent-support-triage", to: "endpoint-ai-serving", source: AIChainEdgeServing, purpose: "Agent 通过统一 AI 服务端点对外提供"},
		}),
		Note:     "演示 AI 资产：策略未采集，风险等级为无法判定，不能视为已安全；必须补齐行列策略采集后再定级。",
		Evidence: demoAIEvidence("AI 资产 · support_triage_agent"),
	}
}

// demoCustomerSegmentIndexAsset：样本不足（insufficient-samples），不给错误率与成本。
func demoCustomerSegmentIndexAsset(domain *aiAssetDomain) AIAssetDetail {
	tokens := AITokenUsage{InputTokens: 1_240_000, OutputTokens: 0, TotalTokens: 1_240_000}
	base := domain.now.Add(-2 * time.Minute)
	return AIAssetDetail{
		ID: "vidx-customer-segments", Name: "customer_segment_index", Namespace: "Vector Store · 增长",
		Kind: AIAssetVectorIndex, Version: "v1", Owner: "增长算法组 · 林越", Status: AIAssetActive,
		Description: "基于客户分群特征构建的向量索引：以客户行为与归因特征生成 embedding，供流失模型与客服 Agent 做相似客户召回。",
		DataDependencies: []AIDataDependency{
			aiDependency(domain, "events", "行为特征用于生成 embedding", "user_id", "page_url", "properties"),
			aiDependency(domain, "customer", "客户属性用于分群", "customer_id", "membership_tier"),
		},
		FeatureSources: []AIFeatureSource{
			aiFeatureSource(domain, "feature-utm-attribution", AIAssetFeatureTable, "归因特征作为 embedding 输入"),
		},
		SemanticViews: []AISemanticView{},
		Tools:         []AIToolUsage{},
		Calls: AICallMetrics{
			State: DataStateCollected, SampleState: AISampleInsufficient, Window: "近 7 天",
			CallCount: aiInt64(312), MinSamples: MinAIAssetCallSamples, Tokens: &tokens,
			LatencyP50Ms: aiFloat64(12), LatencyP95Ms: aiFloat64(38),
			Reason:   AIInsufficientSamplesNote,
			Note:     "新索引上线 5 天：只有 312 次检索，不足以给出错误率与成本估算；延迟分位数仅供参考。",
			Evidence: demoAIEvidence("调用与成本 · customer_segment_index"),
		},
		Exposure: demoAIExposure(aiAllEnforcedPolicies.apply(SensitiveExposureInput{
			ScanState: DataStateCollected, Threshold: DefaultSensitivityThreshold,
			Columns: []AISensitiveColumn{
				aiSensitiveColumn(domain, "customer", "customer_id", SensitivePII, ClassificationManual, 0.93, "客户主键写入向量元数据，人工确认。"),
				aiSensitiveColumn(domain, "events", "user_id", SensitivePII, ClassificationInheritedFromLineage, 0.74, "匿名用户标识，沿血缘继承。"),
			},
			SensitiveAccessCount7d: aiInt64(312), AccessWindow: "近 7 天",
			Note: AISensitiveExposureNote,
		}), demoAIEvidence("敏感暴露 · customer_segment_index")),
		ConfigChanges: []AIConfigChange{
			aiConfigChange("change-index-v1", domain.now.Add(-5*24*time.Hour), "林越（增长算法组）", []AIConfigChangeItem{
				aiConfigChangeItem(AIConfigModelVersion, "向量模型", "text-embedding-v2", "text-embedding-v3"),
				aiConfigChangeItem(AIConfigDataObject, "索引数据对象", "events", "events + customer_360"),
			}),
		},
		ConfigChangeState: DataStateCollected,
		ConfigChangeNote:  "配置变更来自演示编排：向量模型与索引数据对象的首次升级记录。",
		Trace: demoTrace([]AITraceNode{
			demoTraceNode("trace-index-1", AITraceToolCall, "接收召回请求", base, base.Add(90*time.Millisecond), AITraceStatusOK,
				"流失模型请求相似客户召回", "aiAssetId", IncidentEvidenceConfirmed),
			demoTraceNode("trace-index-2", AITraceDataRead, "读取索引分片", base.Add(100*time.Millisecond), base.Add(320*time.Millisecond), AITraceStatusOK,
				"读取客户分群向量索引分片", "requestKey", IncidentEvidenceConfirmed),
			demoTraceNode("trace-index-3", AITraceModelCall, "相似度计算", base.Add(330*time.Millisecond), base.Add(400*time.Millisecond), AITraceStatusOK,
				"计算余弦相似度并返回 top-k", "requestKey", IncidentEvidenceConfirmed),
			demoTraceNode("trace-index-4", AITraceReturn, "返回召回结果", base.Add(410*time.Millisecond), base.Add(430*time.Millisecond), AITraceStatusOK,
				"返回 200 · 20 个相似客户分群", "requestKey", IncidentEvidenceConfirmed),
		}, "customer_segment_index"),
		Lineage: demoAIChain(domain, "vidx-customer-segments", []chainEdgeSpec{
			{from: "dt-growth-funnel", to: "feature-utm-attribution", source: AIChainEdgeLineage, purpose: "行为漏斗生成归因特征"},
			{from: "feature-utm-attribution", to: "vidx-customer-segments", source: AIChainEdgeDeclaredDependency, purpose: "归因特征作为 embedding 输入"},
			{from: "vidx-customer-segments", to: "model-churn-propensity", source: AIChainEdgeDeclaredDependency, purpose: "相似客户召回作为冷启动特征"},
			{from: "vidx-customer-segments", to: "agent-support-triage", source: AIChainEdgeDeclaredDependency, purpose: "客服分诊使用相似客户召回"},
		}),
		Note:     "演示 AI 资产：向量索引只有 312 次检索，样本不足，不给错误率与成本估算；它不是「零错误」。",
		Evidence: demoAIEvidence("AI 资产 · customer_segment_index"),
	}
}

// demoAIServingEndpointAsset：已弃用但仍被调用（治理风险）。
func demoAIServingEndpointAsset(domain *aiAssetDomain) AIAssetDetail {
	tokens := AITokenUsage{InputTokens: 34_182_000, OutputTokens: 7_701_000, TotalTokens: 41_883_000}
	base := domain.now.Add(-1 * time.Minute)
	return AIAssetDetail{
		ID: "endpoint-ai-serving", Name: "ai_serving_endpoint", Namespace: "Model Serving · AI 网关",
		Kind: AIAssetEndpoint, Version: "v2", Owner: "AI 平台组 · 宋泽", Status: AIAssetDeprecated,
		Endpoint:         "https://ai-gateway.lakeview.internal/v1",
		Description:      "统一 AI 服务端点：模型与 Agent 共用的推理网关，负责鉴权、配额、调用记录与限流；本身不直接读取数据列。",
		DataDependencies: []AIDataDependency{},
		FeatureSources:   []AIFeatureSource{},
		SemanticViews:    []AISemanticView{},
		Tools:            []AIToolUsage{},
		Calls: AICallMetrics{
			State: DataStateCollected, SampleState: AISampleSufficient, Window: "近 7 天",
			CallCount: aiInt64(1_812_300), MinSamples: MinAIAssetCallSamples, Tokens: &tokens,
			LatencyP50Ms: aiFloat64(36), LatencyP95Ms: aiFloat64(102), ErrorRate: aiFloat64(0.006),
			Cost:     ptrAICost(demoAICostEstimate(tokens, 0.04, 0.12, "网关层汇总的推理调用估算成本。")),
			Note:     AITokenCostNote + " 已弃用端点仍在承接流量，说明调用方尚未迁移。",
			Evidence: demoAIEvidence("调用与成本 · ai_serving_endpoint"),
		},
		Exposure: demoAIExposure(aiAllEnforcedPolicies.apply(SensitiveExposureInput{
			ScanState: DataStateEmpty, Threshold: DefaultSensitivityThreshold,
			Columns:                []AISensitiveColumn{},
			SensitiveAccessCount7d: aiInt64(0), AccessWindow: "近 7 天",
			Note: "端点只做转发与鉴权，不直接读取数据列：敏感分类为空是已采集结果，不是未采集。",
		}), demoAIEvidence("敏感暴露 · ai_serving_endpoint")),
		ConfigChanges: []AIConfigChange{
			aiConfigChange("change-endpoint-deprecate", domain.now.Add(-2*24*time.Hour), "宋泽（AI 平台组）", []AIConfigChangeItem{
				aiConfigChangeItem(AIConfigLifecycle, "生命周期", "active", "deprecated"),
				aiConfigChangeItem(AIConfigModelVersion, "网关运行时", "gateway-runtime-v1", "gateway-runtime-v2"),
			}),
		},
		ConfigChangeState: DataStateCollected,
		ConfigChangeNote:  "配置变更来自演示编排：网关运行时升级与弃用标记。",
		Trace: demoTrace([]AITraceNode{
			demoTraceNode("trace-endpoint-1", AITraceToolCall, "鉴权与配额检查", base, base.Add(12*time.Millisecond), AITraceStatusOK,
				"校验调用方凭证与当日配额", "aiAssetId", IncidentEvidenceConfirmed),
			demoTraceNode("trace-endpoint-2", AITraceDataRead, "读取路由表", base.Add(14*time.Millisecond), base.Add(20*time.Millisecond), AITraceStatusOK,
				"读取路由表选择上游模型实例", "requestKey", IncidentEvidenceConfirmed),
			demoTraceNode("trace-endpoint-3", AITraceModelCall, "转发推理请求", base.Add(22*time.Millisecond), base.Add(96*time.Millisecond), AITraceStatusOK,
				"上游模型返回推理结果", "requestKey", IncidentEvidenceConfirmed),
			demoTraceNode("trace-endpoint-4", AITraceReturn, "返回网关响应", base.Add(98*time.Millisecond), base.Add(104*time.Millisecond), AITraceStatusOK,
				"返回 200 · 附带调用计量标识", "requestKey", IncidentEvidenceConfirmed),
		}, "ai_serving_endpoint"),
		Lineage: demoAIChain(domain, "endpoint-ai-serving", []chainEdgeSpec{
			{from: "model-churn-propensity", to: "endpoint-ai-serving", source: AIChainEdgeServing, purpose: "流失模型通过该端点提供服务"},
			{from: "model-fraud-detection", to: "endpoint-ai-serving", source: AIChainEdgeServing, purpose: "反欺诈模型通过该端点提供服务"},
			{from: "agent-growth-copilot", to: "endpoint-ai-serving", source: AIChainEdgeServing, purpose: "增长问数 Agent 通过该端点提供服务"},
			{from: "agent-support-triage", to: "endpoint-ai-serving", source: AIChainEdgeServing, purpose: "客服分诊 Agent 通过该端点提供服务"},
		}),
		Note: "演示 AI 资产：端点已标记 deprecated，但近 7 天仍有 1,812,300 次调用；" +
			"弃用不等于已下线，迁移完成前不能直接关闭。",
		Evidence: demoAIEvidence("AI 资产 · ai_serving_endpoint"),
	}
}

// demoAIAssets 构造 6 个形态不同的 AI 资产演示域（路线图 5.1.7 / 12.2）。
func demoAIAssets(assets []Asset, semantics *semanticDomain, lineage *lineageIndex, now time.Time) *aiAssetDomain {
	domain := &aiAssetDomain{
		now:     now.UTC(),
		assets:  map[string]*AIAssetDetail{},
		order:   make([]string, 0, 6),
		catalog: map[string]Asset{},
		lineage: lineage,
		metrics: map[string]MetricDefinitionSummary{},
	}
	for _, asset := range assets {
		domain.catalog[asset.ID] = asset
	}
	if semantics != nil {
		for _, metricID := range semantics.metricOrder {
			domain.metrics[metricID] = semantics.metrics[metricID].Summary()
		}
	}
	builders := []func(*aiAssetDomain) AIAssetDetail{
		demoChurnModelAsset,
		demoFraudModelAsset,
		demoGrowthCopilotAsset,
		demoSupportTriageAsset,
		demoCustomerSegmentIndexAsset,
		demoAIServingEndpointAsset,
	}
	// 第一阶段：先登记全部资产（链路构造要能查到兄弟资产的数据依赖与特征来源，
	// 否则声明依赖边无法校验）。此阶段链路会降级为 not-collected，稍后被覆盖。
	for _, build := range builders {
		detail := build(domain)
		detail.Lineage = AIEndToEndLineage{}
		domain.assets[detail.ID] = &detail
		domain.order = append(domain.order, detail.ID)
	}
	// 第二阶段：资产全部登记后重新构造，端到端链路可以解析血缘节点与兄弟 AI 资产。
	for _, build := range builders {
		detail := build(domain)
		domain.assets[detail.ID] = &detail
	}
	return domain
}

// ---------------------------------------------------------------------------
// 深拷贝
// ---------------------------------------------------------------------------

func cloneAIAssetDetail(in AIAssetDetail) AIAssetDetail {
	out := in
	out.DataDependencies = append([]AIDataDependency{}, in.DataDependencies...)
	for index := range out.DataDependencies {
		out.DataDependencies[index].Columns = append([]string{}, in.DataDependencies[index].Columns...)
	}
	out.FeatureSources = append([]AIFeatureSource{}, in.FeatureSources...)
	out.SemanticViews = append([]AISemanticView{}, in.SemanticViews...)
	out.Tools = append([]AIToolUsage{}, in.Tools...)
	for index := range out.Tools {
		out.Tools[index].SensitiveColumns = append([]string{}, in.Tools[index].SensitiveColumns...)
		out.Tools[index].CallCount = cloneAIInt64(in.Tools[index].CallCount)
	}
	out.Calls.CallCount = cloneAIInt64(in.Calls.CallCount)
	out.Calls.LatencyP50Ms = cloneAIFloat64(in.Calls.LatencyP50Ms)
	out.Calls.LatencyP95Ms = cloneAIFloat64(in.Calls.LatencyP95Ms)
	out.Calls.ErrorRate = cloneAIFloat64(in.Calls.ErrorRate)
	if in.Calls.Tokens != nil {
		tokens := *in.Calls.Tokens
		out.Calls.Tokens = &tokens
	}
	if in.Calls.Cost != nil {
		cost := *in.Calls.Cost
		out.Calls.Cost = &cost
	}
	out.Exposure.Columns = append([]SensitiveColumnExposure{}, in.Exposure.Columns...)
	out.Exposure.RiskReasons = append([]string{}, in.Exposure.RiskReasons...)
	out.Exposure.SensitiveAccessCount7d = cloneAIInt64(in.Exposure.SensitiveAccessCount7d)
	out.ConfigChanges = append([]AIConfigChange{}, in.ConfigChanges...)
	for index := range out.ConfigChanges {
		out.ConfigChanges[index].Items = append([]AIConfigChangeItem{}, in.ConfigChanges[index].Items...)
	}
	out.Trace.MatchFields = append([]string{}, in.Trace.MatchFields...)
	out.Trace.Nodes = append([]AITraceNode{}, in.Trace.Nodes...)
	out.Lineage.Nodes = append([]AIChainNode{}, in.Lineage.Nodes...)
	out.Lineage.Edges = append([]AIChainEdge{}, in.Lineage.Edges...)
	return out
}

func cloneAIAssetSummary(in AIAssetSummary) AIAssetSummary {
	out := in
	out.CallCount = cloneAIInt64(in.CallCount)
	out.TotalTokens = cloneAIInt64(in.TotalTokens)
	out.EstimatedCostCNY = cloneAIFloat64(in.EstimatedCostCNY)
	out.GovernanceFlags = append([]AIGovernanceFlag{}, in.GovernanceFlags...)
	return out
}

// ---------------------------------------------------------------------------
// State 接口
// ---------------------------------------------------------------------------

// AIAssets 返回 AI 资产注册表 Collection[AIAssetSummary]。
// 计数与风险标记由前端基于同一份摘要计算，后端不再提供第二套统计口径。
func (s *State) AIAssets(filter AIAssetFilter) (Collection[AIAssetSummary], error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	evidence := demoAIEvidence("AI 资产注册表 · 全量演示资产")
	if s.aiAssets == nil {
		return NewMissingCollection[AIAssetSummary](
			DataStateNotConnected,
			"AI 资产演示域尚未初始化：控制面没有挂载 AI 资产登记",
			evidence,
		)
	}
	items := make([]AIAssetSummary, 0, len(s.aiAssets.order))
	for _, assetID := range s.aiAssets.order {
		detail, ok := s.aiAssets.assets[assetID]
		if !ok || !filter.Matches(*detail) {
			continue
		}
		items = append(items, cloneAIAssetSummary(detail.Summary()))
	}
	return NewCollection(items, evidence), nil
}

// AIAssetDetail 返回单个 AI 资产的治理明细 Record[AIAssetDetail]。
// 未知 AI 资产返回 ErrAIAssetUnknown，由 handler 转成 404 + not-connected。
func (s *State) AIAssetDetail(assetID string) (Record[AIAssetDetail], error) {
	id := strings.TrimSpace(assetID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.aiAssets == nil {
		return NewMissingRecord[AIAssetDetail](
			DataStateNotConnected,
			"AI 资产演示域尚未初始化：控制面没有挂载 AI 资产登记",
			demoAIEvidence("AI 资产明细 · 演示域未初始化"),
		)
	}
	detail, ok := s.aiAssets.assets[id]
	if !ok {
		return Record[AIAssetDetail]{}, ErrAIAssetUnknown
	}
	cloned := cloneAIAssetDetail(*detail)
	return NewRecord(&cloned, cloned.Evidence), nil
}

// AssetAIContext 返回资产被 AI 消费的治理上下文 Record[AssetAIContext]。
// 未知资产返回 ErrAIAssetCatalogUnknown（404）；已知资产但没有 AI 消费者时返回
// not-collected（已采集的空结果，不是空对象，也不是未接入）。
func (s *State) AssetAIContext(assetID string) (Record[AssetAIContext], error) {
	id := strings.TrimSpace(assetID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.aiAssets == nil {
		return NewMissingRecord[AssetAIContext](
			DataStateNotConnected,
			"AI 资产演示域尚未初始化：控制面没有挂载 AI 资产登记",
			demoAIEvidence("资产 AI 上下文 · 演示域未初始化"),
		)
	}
	asset, known := s.aiAssets.catalog[id]
	if !known {
		return Record[AssetAIContext]{}, ErrAIAssetCatalogUnknown
	}
	context, hasConsumers, err := s.aiAssets.assetAIContext(asset)
	if err != nil {
		return Record[AssetAIContext]{}, err
	}
	if !hasConsumers {
		return NewMissingRecord[AssetAIContext](
			DataStateNotCollected,
			AIDataNotCollectedReason,
			demoAIEvidence("资产 AI 上下文 · "+asset.Name),
		)
	}
	return NewRecord(&context, context.Evidence), nil
}

// assetAIContext 在持有读锁时构建资产 AI 上下文。
func (d *aiAssetDomain) assetAIContext(asset Asset) (AssetAIContext, bool, error) {
	consumers := make([]AssetAIConsumer, 0, 4)
	consumerDetails := make([]AIAssetDetail, 0, 4)
	for _, assetID := range d.order {
		detail, ok := d.assets[assetID]
		if !ok {
			continue
		}
		purpose := ""
		for _, dependency := range detail.DataDependencies {
			if dependency.AssetID == asset.ID {
				purpose = dependency.Purpose
				break
			}
		}
		if purpose == "" {
			continue
		}
		consumer := AssetAIConsumer{
			AssetID:              detail.ID,
			Name:                 detail.Name,
			Kind:                 detail.Kind,
			Version:              detail.Version,
			Owner:                detail.Owner,
			Status:               detail.Status,
			Purpose:              purpose,
			CallCount:            cloneAIInt64(detail.Calls.CallCount),
			SampleState:          detail.Calls.SampleState,
			ExposureRisk:         detail.Exposure.RiskLevel,
			PolicyCoverage:       detail.Exposure.PolicyCoverage,
			SensitiveColumnCount: len(detail.Exposure.Columns),
			LowConfidenceCount:   detail.Exposure.LowConfidenceCount,
			TraceState:           detail.Trace.TraceState,
			GovernanceFlags:      AIGovernanceFlagsFor(*detail),
			Evidence:             demoAIEvidence("AI 消费者 · " + detail.Name),
		}
		if detail.Calls.Tokens != nil {
			total := detail.Calls.Tokens.TotalTokens
			consumer.TotalTokens = &total
		}
		consumers = append(consumers, consumer)
		consumerDetails = append(consumerDetails, *detail)
	}
	if len(consumers) == 0 {
		return AssetAIContext{}, false, nil
	}
	chain, err := d.buildAssetContextChain(asset, consumerDetails)
	if err != nil {
		return AssetAIContext{}, false, err
	}
	context := AssetAIContext{
		AssetID:   asset.ID,
		AssetName: asset.Name,
		Namespace: asset.Namespace,
		Consumers: consumers,
		Exposure:  BuildAssetAIExposure(consumers, asset, collectAISensitiveColumns(consumerDetails)),
		Chain:     chain,
		Note: "资产 AI 上下文只登记「谁在消费这个资产」：调用量、Token、敏感暴露与执行 Trace 的具体口径在 AI 资产详情中，" +
			"策略未采集或分类未采集时不会给出低风险结论。",
		Evidence: demoAIEvidence("资产 AI 上下文 · " + asset.Name),
	}
	if err := context.Validate(); err != nil {
		return AssetAIContext{}, false, err
	}
	return context, true, nil
}

// buildAssetContextChain 以该资产为根构建聚焦的端到端链路：
// 优先使用真实血缘路径（数据 → … → 模型 / Agent），没有血缘路径时退化为
// 已声明的数据依赖边（source=declared-dependency，必须显式区分），最后补服务端点。
func (d *aiAssetDomain) buildAssetContextChain(asset Asset, consumers []AIAssetDetail) (AIEndToEndLineage, error) {
	specs := make([]chainEdgeSpec, 0, len(consumers)*3)
	for _, consumer := range consumers {
		if path, ok := d.lineagePath(asset.ID, consumer.ID, 4); ok {
			for index := 0; index+1 < len(path); index++ {
				specs = append(specs, chainEdgeSpec{
					from: path[index], to: path[index+1], source: AIChainEdgeLineage,
					purpose: "血缘路径：" + consumer.Name + " 的上游执行证据",
				})
			}
		} else {
			specs = append(specs, chainEdgeSpec{
				from: asset.ID, to: consumer.ID, source: AIChainEdgeDeclaredDependency,
				purpose: "已声明的数据依赖：" + consumer.Name,
			})
		}
		for _, edge := range consumer.Lineage.Edges {
			if edge.Source != AIChainEdgeServing || edge.FromNodeID != consumer.ID {
				continue
			}
			specs = append(specs, chainEdgeSpec{
				from: edge.FromNodeID, to: edge.ToNodeID, source: AIChainEdgeServing, purpose: edge.Purpose,
			})
		}
	}
	chain, err := d.buildAIChain(asset.ID, specs, "资产 AI 链路 · "+asset.Name)
	if err != nil {
		return AIEndToEndLineage{
			State:    DataStateNotCollected,
			Reason:   "端到端链路未编排：" + err.Error(),
			Nodes:    []AIChainNode{},
			Edges:    []AIChainEdge{},
			Note:     "端到端链路没有可用的编排结果：不能据此判断该资产到模型、模型到服务的依赖关系。",
			Evidence: demoAIEvidence("资产 AI 链路 · " + asset.Name),
		}, nil
	}
	return chain, nil
}

// lineagePath 在演示血缘图上按 BFS 查找 from → to 的最短可见路径（含首尾）。
func (d *aiAssetDomain) lineagePath(from, to string, maxDepth int) ([]string, bool) {
	if d.lineage == nil {
		return nil, false
	}
	if from == to {
		return []string{from}, true
	}
	visited := map[string]bool{from: true}
	type step struct {
		nodeID string
		path   []string
	}
	queue := []step{{nodeID: from, path: []string{from}}}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if len(current.path) > maxDepth {
			continue
		}
		for _, position := range d.lineage.tableOut[current.nodeID] {
			edge := d.lineage.tableEdges[position]
			next := edge.ToNodeID
			if next == to {
				return append(append([]string{}, current.path...), next), true
			}
			if visited[next] {
				continue
			}
			node, ok := d.lineage.nodes[next]
			if !ok || node.Visibility != LineageVisibilityVisible {
				continue
			}
			visited[next] = true
			queue = append(queue, step{nodeID: next, path: append(append([]string{}, current.path...), next)})
		}
	}
	return nil, false
}

// BuildAssetAIExposure 汇总资产被 AI 消费的暴露摘要。
// 风险等级取消费者中的最高值：undetermined（无法判定）必须高于 low，避免被「低风险」淹没。
// sensitiveColumns 由消费者明细中的敏感列聚合而来（格式 assetName.column），不能凭空生成。
func BuildAssetAIExposure(consumers []AssetAIConsumer, asset Asset, sensitiveColumns []string) AssetAIExposureSummary {
	riskByLevel := map[AIRiskLevel]int{}
	coverageByState := map[AIPolicyCoverage]int{}
	sensitiveConsumers := 0
	attention := 0
	lowConfidence := 0
	var totalTokens int64
	hasTokens := false
	maxRisk := AIRiskLow
	for _, consumer := range consumers {
		riskByLevel[consumer.ExposureRisk]++
		coverageByState[consumer.PolicyCoverage]++
		if consumer.SensitiveColumnCount > 0 {
			sensitiveConsumers++
		}
		if consumer.ExposureRisk.RequiresAttention() {
			attention++
		}
		lowConfidence += consumer.LowConfidenceCount
		if consumer.TotalTokens != nil {
			totalTokens += *consumer.TotalTokens
			hasTokens = true
		}
		if airRiskWeight(consumer.ExposureRisk) > airRiskWeight(maxRisk) {
			maxRisk = consumer.ExposureRisk
		}
	}
	riskCounts := make([]AIRiskCount, 0, len(AIRiskLevels()))
	for _, level := range AIRiskLevels() {
		riskCounts = append(riskCounts, AIRiskCount{Level: level, Count: riskByLevel[level]})
	}
	coverageCounts := make([]AIPolicyCoverageCount, 0, len(AIPolicyCoverages()))
	for _, coverage := range AIPolicyCoverages() {
		coverageCounts = append(coverageCounts, AIPolicyCoverageCount{Coverage: coverage, Count: coverageByState[coverage]})
	}
	orderedColumns := append([]string{}, sensitiveColumns...)
	sort.Strings(orderedColumns)
	summary := AssetAIExposureSummary{
		ConsumerCount:          len(consumers),
		SensitiveConsumerCount: sensitiveConsumers,
		AttentionCount:         attention,
		MaxRisk:                maxRisk,
		RiskCounts:             riskCounts,
		CoverageCounts:         coverageCounts,
		SensitiveColumns:       orderedColumns,
		LowConfidenceCount:     lowConfidence,
		Note: fmt.Sprintf("共 %d 个 AI 资产直接消费 %s：其中 %d 个访问敏感列、%d 个需要优先处理；"+
			"风险等级取消费者中的最高值，无法判定（undetermined）不会退化成低风险。",
			len(consumers), asset.Name, sensitiveConsumers, attention),
		Evidence: demoAIEvidence("资产 AI 暴露摘要 · " + asset.Name),
	}
	if hasTokens {
		summary.TotalTokens = &totalTokens
	}
	return summary
}

// collectAISensitiveColumns 聚合消费者明细里的敏感列（assetName.column），去重并排序。
func collectAISensitiveColumns(consumers []AIAssetDetail) []string {
	seen := map[string]bool{}
	columns := make([]string, 0, 8)
	for _, consumer := range consumers {
		for _, column := range consumer.Exposure.Columns {
			key := strings.TrimSpace(column.AssetName + "." + column.Column)
			if key == "." || seen[key] {
				continue
			}
			seen[key] = true
			columns = append(columns, key)
		}
	}
	sort.Strings(columns)
	return columns
}

// airRiskWeight 给风险等级排序：undetermined 必须高于 low，避免被「低风险」淹没。
func airRiskWeight(level AIRiskLevel) int {
	switch level {
	case AIRiskCritical:
		return 4
	case AIRiskHigh:
		return 3
	case AIRiskMedium:
		return 2
	case AIRiskUndetermined:
		return 2
	case AIRiskLow:
		return 1
	default:
		return 2
	}
}
