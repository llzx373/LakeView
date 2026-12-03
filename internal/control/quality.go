package control

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// 本文件实现路线图 5.1.3「数据质量规则、结果与事故闭环」的控制面领域模型。
//
// 约定：
//   - 规则、结果、趋势、失败样本与质量事故都通过 GET /api/v1/assets/{id}/quality
//     按需返回 Record[AssetQuality]，不进入 2 秒一次的 SSE 快照；
//   - 全局覆盖率通过 GET /api/v1/quality/coverage 返回 Record[QualityCoverage]，
//     供步骤 23 的总览治理指标接入；
//   - 所有演示数据一律使用 origin=demo、source=内置质量演示数据、observedAt 为空、
//     isEstimate=true，口径写在每条证据的 window 里；
//   - 质量分只能由规则结果加权推导：没有规则就是 not-collected，全部未运行就是 not-run，
//     不允许再出现 99.8 这类既无法解释也无法行动的固定分数；
//   - 事故只做展示与证据，不执行任何自动修复；建议动作一律标记为未执行；
//   - 样本不足时漂移状态必须为 insufficient-samples，不能给出确定漂移结论。

// ---------------------------------------------------------------------------
// 枚举
// ---------------------------------------------------------------------------

// QualityDimension 是路线图 5.1.3 要求的六个质量维度。
type QualityDimension string

const (
	QualityDimensionCompleteness QualityDimension = "completeness"
	QualityDimensionUniqueness   QualityDimension = "uniqueness"
	QualityDimensionNotNull      QualityDimension = "not-null"
	QualityDimensionValidity     QualityDimension = "validity"
	QualityDimensionConsistency  QualityDimension = "consistency"
	QualityDimensionTimeliness   QualityDimension = "timeliness"
)

// QualityDimensions 按展示顺序列出全部质量维度。
func QualityDimensions() []QualityDimension {
	return []QualityDimension{
		QualityDimensionCompleteness,
		QualityDimensionUniqueness,
		QualityDimensionNotNull,
		QualityDimensionValidity,
		QualityDimensionConsistency,
		QualityDimensionTimeliness,
	}
}

// Valid 判断质量维度是否属于受支持枚举。
func (d QualityDimension) Valid() bool {
	for _, dimension := range QualityDimensions() {
		if d == dimension {
			return true
		}
	}
	return false
}

// QualityScopeKind 是检查范围类型：整表、字段、分区或过滤后的子集。
type QualityScopeKind string

const (
	QualityScopeTable     QualityScopeKind = "table"
	QualityScopeColumn    QualityScopeKind = "column"
	QualityScopePartition QualityScopeKind = "partition"
	QualityScopeSubset    QualityScopeKind = "subset"
)

// QualityScopeKinds 列出全部受支持的检查范围。
func QualityScopeKinds() []QualityScopeKind {
	return []QualityScopeKind{QualityScopeTable, QualityScopeColumn, QualityScopePartition, QualityScopeSubset}
}

// Valid 判断检查范围是否属于受支持枚举。
func (k QualityScopeKind) Valid() bool {
	for _, kind := range QualityScopeKinds() {
		if k == kind {
			return true
		}
	}
	return false
}

// QualityComparison 是阈值比较方式。
type QualityComparison string

const (
	QualityCompareGTE     QualityComparison = "gte"
	QualityCompareLTE     QualityComparison = "lte"
	QualityCompareEQ      QualityComparison = "eq"
	QualityCompareBetween QualityComparison = "between"
	QualityCompareAnomaly QualityComparison = "anomaly"
)

// QualityComparisons 列出全部受支持的比较方式。
func QualityComparisons() []QualityComparison {
	return []QualityComparison{QualityCompareGTE, QualityCompareLTE, QualityCompareEQ, QualityCompareBetween, QualityCompareAnomaly}
}

// Valid 判断比较方式是否属于受支持枚举。
func (c QualityComparison) Valid() bool {
	for _, comparison := range QualityComparisons() {
		if c == comparison {
			return true
		}
	}
	return false
}

// QualityResultStatus 是规则最近一次执行结果。
type QualityResultStatus string

const (
	QualityResultPass   QualityResultStatus = "pass"
	QualityResultFail   QualityResultStatus = "fail"
	QualityResultWarn   QualityResultStatus = "warn"
	QualityResultNotRun QualityResultStatus = "not-run"
)

// QualityResultStatuses 按通过 → 失败 → 警告 → 未运行的顺序列出全部结果状态。
func QualityResultStatuses() []QualityResultStatus {
	return []QualityResultStatus{QualityResultPass, QualityResultFail, QualityResultWarn, QualityResultNotRun}
}

// Valid 判断结果状态是否属于受支持枚举。
func (s QualityResultStatus) Valid() bool {
	for _, status := range QualityResultStatuses() {
		if s == status {
			return true
		}
	}
	return false
}

// QualityScoreState 是资产质量分的状态。
// 没有规则时是 not-collected，有规则但全部未执行时是 not-run，两者都不能返回分数。
type QualityScoreState string

const (
	QualityScoreCalculated   QualityScoreState = "calculated"
	QualityScoreNotCollected QualityScoreState = "not-collected"
	QualityScoreNotRun       QualityScoreState = "not-run"
)

// QualityScoreStates 列出全部质量分状态。
func QualityScoreStates() []QualityScoreState {
	return []QualityScoreState{QualityScoreCalculated, QualityScoreNotCollected, QualityScoreNotRun}
}

// Valid 判断质量分状态是否属于受支持枚举。
func (s QualityScoreState) Valid() bool {
	for _, state := range QualityScoreStates() {
		if s == state {
			return true
		}
	}
	return false
}

// QualityBaselineState 是趋势基线的可用性。
// insufficient-samples 是合法状态：历史窗口不足时只说明“样本不足”，不给漂移结论。
type QualityBaselineState string

const (
	QualityBaselineSufficient          QualityBaselineState = "sufficient"
	QualityBaselineInsufficientSamples QualityBaselineState = "insufficient-samples"
	QualityBaselineNotCollected        QualityBaselineState = "not-collected"
)

// Valid 判断基线状态是否属于受支持枚举。
func (s QualityBaselineState) Valid() bool {
	return s == QualityBaselineSufficient || s == QualityBaselineInsufficientSamples || s == QualityBaselineNotCollected
}

// QualityDriftState 是当前窗口与历史基线的比较结论。
type QualityDriftState string

const (
	QualityDriftStable             QualityDriftState = "stable"
	QualityDriftDeviation          QualityDriftState = "deviation"
	QualityDriftInsufficientSample QualityDriftState = "insufficient-samples"
	QualityDriftNotEvaluated       QualityDriftState = "not-evaluated"
)

// Valid 判断漂移状态是否属于受支持枚举。
func (s QualityDriftState) Valid() bool {
	switch s {
	case QualityDriftStable, QualityDriftDeviation, QualityDriftInsufficientSample, QualityDriftNotEvaluated:
		return true
	default:
		return false
	}
}

// QualityIncidentSeverity 是质量事故等级。
type QualityIncidentSeverity string

const (
	QualityIncidentCritical QualityIncidentSeverity = "critical"
	QualityIncidentHigh     QualityIncidentSeverity = "high"
	QualityIncidentMedium   QualityIncidentSeverity = "medium"
	QualityIncidentLow      QualityIncidentSeverity = "low"
)

// Valid 判断事故等级是否属于受支持枚举。
func (s QualityIncidentSeverity) Valid() bool {
	return s == QualityIncidentCritical || s == QualityIncidentHigh || s == QualityIncidentMedium || s == QualityIncidentLow
}

// QualityIncidentStatus 是事故处理状态。resolved 表示已解决。
type QualityIncidentStatus string

const (
	QualityIncidentOpen       QualityIncidentStatus = "open"
	QualityIncidentAcked      QualityIncidentStatus = "acknowledged"
	QualityIncidentMitigating QualityIncidentStatus = "mitigating"
	QualityIncidentResolved   QualityIncidentStatus = "resolved"
)

// QualityIncidentStatuses 按发现 → 已确认 → 处理中 → 已解决列出全部状态。
func QualityIncidentStatuses() []QualityIncidentStatus {
	return []QualityIncidentStatus{QualityIncidentOpen, QualityIncidentAcked, QualityIncidentMitigating, QualityIncidentResolved}
}

// Valid 判断事故状态是否属于受支持枚举。
func (s QualityIncidentStatus) Valid() bool {
	for _, status := range QualityIncidentStatuses() {
		if s == status {
			return true
		}
	}
	return false
}

// QualityAckStatus 是事故确认（Ack）状态。
type QualityAckStatus string

const (
	QualityAckPending      QualityAckStatus = "pending"
	QualityAckAcknowledged QualityAckStatus = "acknowledged"
)

// Valid 判断 Ack 状态是否属于受支持枚举。
func (s QualityAckStatus) Valid() bool {
	return s == QualityAckPending || s == QualityAckAcknowledged
}

// QualityTimelineStage 是事故时间线的阶段：发现 → Ack → 处理 → 恢复。
type QualityTimelineStage string

const (
	QualityStageDetected     QualityTimelineStage = "detected"
	QualityStageAcknowledged QualityTimelineStage = "acknowledged"
	QualityStageMitigating   QualityTimelineStage = "mitigating"
	QualityStageRecovered    QualityTimelineStage = "recovered"
)

// QualityTimelineStages 按闭环顺序列出全部时间线阶段。
func QualityTimelineStages() []QualityTimelineStage {
	return []QualityTimelineStage{QualityStageDetected, QualityStageAcknowledged, QualityStageMitigating, QualityStageRecovered}
}

// Valid 判断时间线阶段是否属于受支持枚举。
func (s QualityTimelineStage) Valid() bool {
	for _, stage := range QualityTimelineStages() {
		if s == stage {
			return true
		}
	}
	return false
}

// QualityFollowUpStatus 是后续行动状态。
type QualityFollowUpStatus string

const (
	QualityFollowUpOpen QualityFollowUpStatus = "open"
	QualityFollowUpDone QualityFollowUpStatus = "done"
)

// Valid 判断后续行动状态是否属于受支持枚举。
func (s QualityFollowUpStatus) Valid() bool {
	return s == QualityFollowUpOpen || s == QualityFollowUpDone
}

// ---------------------------------------------------------------------------
// 规则、结果与样本
// ---------------------------------------------------------------------------

// QualityThreshold 是规则阈值。Value 用于 gte/lte/eq/anomaly，Lower/Upper 用于 between；
// 不适用的字段保持 nil，前端不得把 nil 显示成 0。
type QualityThreshold struct {
	Comparison QualityComparison `json:"comparison"`
	Value      *float64          `json:"value"`
	Lower      *float64          `json:"lower"`
	Upper      *float64          `json:"upper"`
	Unit       string            `json:"unit"`
	// Display 是可直接展示的阈值文本，避免前端重复拼装比较符与单位。
	Display string `json:"display"`
}

// QualityRuleScope 描述检查范围。整表范围没有字段与过滤条件；
// 字段范围必须列出具体字段；分区范围必须写明分区表达式；过滤子集必须写明过滤条件。
type QualityRuleScope struct {
	Kind        QualityScopeKind `json:"kind"`
	Columns     []string         `json:"columns"`
	Partition   string           `json:"partition,omitempty"`
	Filter      string           `json:"filter,omitempty"`
	Description string           `json:"description"`
}

// QualityRule 是一条质量规则定义。
type QualityRule struct {
	ID         string           `json:"id"`
	AssetID    string           `json:"assetId"`
	Name       string           `json:"name"`
	Dimension  QualityDimension `json:"dimension"`
	Expression string           `json:"expression"`
	Owner      string           `json:"owner"`
	Enabled    bool             `json:"enabled"`
	Scope      QualityRuleScope `json:"scope"`
	// Schedule 是调度频率的可读描述；为空表示未登记调度。
	Schedule  string           `json:"schedule"`
	Threshold QualityThreshold `json:"threshold"`
	Evidence  EvidenceMeta     `json:"evidence"`
}

// QualitySampleSet 是失败样本集合。
// Redaction 必须写明脱敏边界：哪些列被遮罩、保留了多少位、哪些敏感内容不在样本中。
// 样本值本身必须是脱敏后的演示值，不能包含真实客户标识或支付凭据。
type QualitySampleSet struct {
	Collected bool         `json:"collected"`
	Redacted  bool         `json:"redacted"`
	Columns   []string     `json:"columns"`
	Rows      [][]string   `json:"rows"`
	Redaction string       `json:"redaction"`
	Note      string       `json:"note"`
	Evidence  EvidenceMeta `json:"evidence"`
}

// QualityCheckResult 是规则最近一次执行结果。
type QualityCheckResult struct {
	ID                  string              `json:"id"`
	RuleID              string              `json:"ruleId"`
	Status              QualityResultStatus `json:"status"`
	ActualValue         *float64            `json:"actualValue"`
	ExpectedValue       *float64            `json:"expectedValue"`
	Threshold           QualityThreshold    `json:"threshold"`
	ExecutedAt          *time.Time          `json:"executedAt"`
	DurationMs          int64               `json:"durationMs"`
	DataWindow          string              `json:"dataWindow"`
	TotalRows           int64               `json:"totalRows"`
	FailedRows          int64               `json:"failedRows"`
	FailedRatio         *float64            `json:"failedRatio"`
	Samples             QualitySampleSet    `json:"samples"`
	ConsecutiveFailures int                 `json:"consecutiveFailures"`
	LastRecoveredAt     *time.Time          `json:"lastRecoveredAt"`
	Note                string              `json:"note"`
	Evidence            EvidenceMeta        `json:"evidence"`
}

// QualityTrendPoint 是一个趋势窗口。PassRate 为空表示该窗口没有已执行规则。
type QualityTrendPoint struct {
	WindowStart    *time.Time `json:"windowStart"`
	Label          string     `json:"label"`
	PassRate       *float64   `json:"passRate"`
	FailedRules    int        `json:"failedRules"`
	WarningRules   int        `json:"warningRules"`
	EvaluatedRules int        `json:"evaluatedRules"`
	NotRunRules    int        `json:"notRunRules"`
}

// QualityTrend 是规则结果趋势。Window 与 SampleInterval 必须写明窗口口径；
// BaselineState=insufficient-samples 时前端只能显示“样本不足”，不能绘制确定曲线。
type QualityTrend struct {
	Window           string               `json:"window"`
	SampleInterval   string               `json:"sampleInterval"`
	MinSamples       int                  `json:"minSamples"`
	AvailableSamples int                  `json:"availableSamples"`
	BaselineState    QualityBaselineState `json:"baselineState"`
	Note             string               `json:"note"`
	Points           []QualityTrendPoint  `json:"points"`
	Evidence         EvidenceMeta         `json:"evidence"`
}

// QualityDrift 是当前窗口与历史基线的比较。
// State=insufficient-samples 表示可用窗口少于基线要求，此时不得给出漂移结论。
type QualityDrift struct {
	State            QualityDriftState `json:"state"`
	Metric           string            `json:"metric"`
	CurrentValue     *float64          `json:"currentValue"`
	BaselineValue    *float64          `json:"baselineValue"`
	DeviationPoints  *float64          `json:"deviationPoints"`
	MinSamples       int               `json:"minSamples"`
	AvailableSamples int               `json:"availableSamples"`
	ThresholdPoints  float64           `json:"thresholdPoints"`
	Note             string            `json:"note"`
	Evidence         EvidenceMeta      `json:"evidence"`
}

// QualityDimensionCoverage 是六维度覆盖矩阵的一行。
type QualityDimensionCoverage struct {
	Dimension        QualityDimension `json:"dimension"`
	RuleCount        int              `json:"ruleCount"`
	EnabledRuleCount int              `json:"enabledRuleCount"`
	Covered          bool             `json:"covered"`
	Note             string           `json:"note"`
}

// ---------------------------------------------------------------------------
// 质量分
// ---------------------------------------------------------------------------

// QualityScoreFormula 是质量分公式的唯一来源，接口字段 scoreFormula 与前端展示共用。
// pass=1.0、warn=0.5、fail=0、not-run 不参与分母；只统计启用规则。
const QualityScoreFormula = "qualityScore = 100 × Σ(状态权重) ÷ 已执行规则数；pass=1.0、warn=0.5、fail=0、not-run 不参与分母且标记 partial；仅统计启用规则"

// QualityMinBaselineSamples 是历史基线所需的最少窗口数。
// 少于该数量时漂移状态必须是 insufficient-samples。
const QualityMinBaselineSamples = 5

// QualityDriftThresholdPoints 是判定漂移的通过率偏差阈值（百分点）。
const QualityDriftThresholdPoints = 2.0

// QualityRuleScoreInput 是质量分计算的输入。
type QualityRuleScoreInput struct {
	RuleID  string
	Enabled bool
	Status  QualityResultStatus
}

// QualityScoreWeight 是公式中公开的权重与命中规则数。
type QualityScoreWeight struct {
	Status    QualityResultStatus `json:"status"`
	Weight    float64             `json:"weight"`
	RuleCount int                 `json:"ruleCount"`
}

// QualityScore 是资产质量分及其完整推导证据。
// ScoreState 是核心结论字段：not-collected 表示没有规则，not-run 表示规则全部未执行，
// 只有 calculated 才允许 Value 非空。
type QualityScore struct {
	ScoreState         QualityScoreState    `json:"scoreState"`
	Value              *float64             `json:"value"`
	ScoreFormula       string               `json:"scoreFormula"`
	ScoreEvidence      EvidenceMeta         `json:"scoreEvidence"`
	IsEstimate         bool                 `json:"isEstimate"`
	Source             string               `json:"source"`
	EnabledRuleCount   int                  `json:"enabledRuleCount"`
	EvaluatedRuleCount int                  `json:"evaluatedRuleCount"`
	NotRunRuleCount    int                  `json:"notRunRuleCount"`
	PassingRuleCount   int                  `json:"passingRuleCount"`
	WarningRuleCount   int                  `json:"warningRuleCount"`
	FailingRuleCount   int                  `json:"failingRuleCount"`
	Partial            bool                 `json:"partial"`
	Weights            []QualityScoreWeight `json:"weights"`
}

func qualityScoreWeights(passing, warning, failing, notRun int) []QualityScoreWeight {
	return []QualityScoreWeight{
		{Status: QualityResultPass, Weight: 1, RuleCount: passing},
		{Status: QualityResultWarn, Weight: 0.5, RuleCount: warning},
		{Status: QualityResultFail, Weight: 0, RuleCount: failing},
		{Status: QualityResultNotRun, Weight: 0, RuleCount: notRun},
	}
}

// ComputeQualityScore 由规则结果计算质量分，纯函数：只依赖入参。
//
// 降级路径：
//  1. 没有任何规则 → state=not-collected，Value 必须为 nil；
//  2. 有规则但没有任何启用规则，或启用规则全部 not-run → state=not-run，Value 必须为 nil；
//  3. 否则按公式计算，Value 保留一位小数、IsEstimate=true，并标记 partial。
//
// 未知结果状态一律按 not-run 处理，避免把无法识别的状态当成通过。
func ComputeQualityScore(inputs []QualityRuleScoreInput) QualityScore {
	score := QualityScore{
		ScoreState:    QualityScoreNotCollected,
		ScoreFormula:  QualityScoreFormula,
		ScoreEvidence: demoQualityEvidence("质量分 · 由规则结果加权推导 · 演示编排"),
		Source:        "内置质量演示数据 · 规则结果加权推导",
		Weights:       qualityScoreWeights(0, 0, 0, 0),
	}
	if len(inputs) == 0 {
		score.Weights = qualityScoreWeights(0, 0, 0, 0)
		return score
	}
	for _, input := range inputs {
		if !input.Enabled {
			continue
		}
		score.EnabledRuleCount++
		switch input.Status {
		case QualityResultPass:
			score.PassingRuleCount++
			score.EvaluatedRuleCount++
		case QualityResultWarn:
			score.WarningRuleCount++
			score.EvaluatedRuleCount++
		case QualityResultFail:
			score.FailingRuleCount++
			score.EvaluatedRuleCount++
		default:
			score.NotRunRuleCount++
		}
	}
	score.Weights = qualityScoreWeights(score.PassingRuleCount, score.WarningRuleCount, score.FailingRuleCount, score.NotRunRuleCount)
	if score.EnabledRuleCount == 0 || score.EvaluatedRuleCount == 0 {
		score.ScoreState = QualityScoreNotRun
		return score
	}
	raw := 100 * (float64(score.PassingRuleCount) + 0.5*float64(score.WarningRuleCount)) / float64(score.EvaluatedRuleCount)
	value := math.Round(raw*10) / 10
	score.ScoreState = QualityScoreCalculated
	score.Value = &value
	score.IsEstimate = true
	score.Partial = score.NotRunRuleCount > 0
	return score
}

// ---------------------------------------------------------------------------
// 漂移判定
// ---------------------------------------------------------------------------

// AssessQualityDrift 由趋势窗口计算当前窗口相对历史基线的偏差，纯函数：只依赖入参。
//
// 样本不足时返回 insufficient-samples，并在 Note 中写明可用窗口数与最低要求；
// 只有窗口数达到 minSamples 时才允许给出 stable 或 deviation 结论。
// 当前窗口与基线都取通过率（百分点），基线是除当前窗口外的历史窗口平均值。
func AssessQualityDrift(points []QualityTrendPoint, minSamples int, thresholdPoints float64) QualityDrift {
	if minSamples <= 0 {
		minSamples = QualityMinBaselineSamples
	}
	if thresholdPoints <= 0 {
		thresholdPoints = QualityDriftThresholdPoints
	}
	drift := QualityDrift{
		State:           QualityDriftNotEvaluated,
		Metric:          "规则通过率",
		MinSamples:      minSamples,
		ThresholdPoints: thresholdPoints,
		Evidence:        demoQualityEvidence("质量漂移 · 通过率与历史基线比较 · 演示编排"),
	}
	values := make([]float64, 0, len(points))
	for _, point := range points {
		if point.PassRate == nil {
			continue
		}
		if math.IsNaN(*point.PassRate) || math.IsInf(*point.PassRate, 0) {
			continue
		}
		values = append(values, *point.PassRate)
	}
	drift.AvailableSamples = len(values)
	if len(values) < minSamples {
		drift.State = QualityDriftInsufficientSample
		drift.Note = fmt.Sprintf("可用窗口 %d 个，少于基线所需的 %d 个；样本不足，不做漂移结论。", len(values), minSamples)
		return drift
	}
	current := values[len(values)-1]
	baseline := current
	if len(values) > 1 {
		sum := 0.0
		for _, value := range values[:len(values)-1] {
			sum += value
		}
		baseline = sum / float64(len(values)-1)
	}
	deviation := current - baseline
	drift.CurrentValue = &current
	drift.BaselineValue = &baseline
	drift.DeviationPoints = &deviation
	if math.Abs(deviation) >= thresholdPoints {
		drift.State = QualityDriftDeviation
		drift.Note = fmt.Sprintf("最近窗口通过率 %.1f%%，相对前 %d 个窗口基线 %.1f%% 偏差 %.1f 个百分点，达到阈值 %.1f；演示数据，不构成真实长期异常结论。", current, len(values)-1, baseline, deviation, thresholdPoints)
		return drift
	}
	drift.State = QualityDriftStable
	drift.Note = fmt.Sprintf("最近窗口通过率 %.1f%%，相对前 %d 个窗口基线 %.1f%% 偏差 %.1f 个百分点，低于阈值 %.1f；演示数据。", current, len(values)-1, baseline, deviation, thresholdPoints)
	return drift
}

// ---------------------------------------------------------------------------
// 覆盖率与汇总
// ---------------------------------------------------------------------------

// QualityAffectedProduct 是受影响数据产品的引用（复用 catalog.go 的 DataProduct 标识）。
type QualityAffectedProduct struct {
	ID           string `json:"id"`
	BusinessName string `json:"businessName"`
	Owner        string `json:"owner"`
	Reason       string `json:"reason"`
}

// QualityAssetCoverage 是单资产的覆盖率相关字段，供质量页签与列表解释口径。
type QualityAssetCoverage struct {
	RuleCount                   int                      `json:"ruleCount"`
	EnabledRuleCount            int                      `json:"enabledRuleCount"`
	EvaluatedRuleCount          int                      `json:"evaluatedRuleCount"`
	PassingRuleCount            int                      `json:"passingRuleCount"`
	WarningRuleCount            int                      `json:"warningRuleCount"`
	FailedRuleCount             int                      `json:"failedRuleCount"`
	NotRunRuleCount             int                      `json:"notRunRuleCount"`
	OpenIncidentCount           int                      `json:"openIncidentCount"`
	UnacknowledgedIncidentCount int                      `json:"unacknowledgedIncidentCount"`
	ConsecutiveFailures         int                      `json:"consecutiveFailures"`
	LastRecoveredAt             *time.Time               `json:"lastRecoveredAt"`
	AffectedProducts            []QualityAffectedProduct `json:"affectedProducts"`
}

// QualityFollowUp 是一条后续行动。Executed=false 是硬约束：
// 本步骤只展示建议，不执行任何自动修复动作。
type QualityFollowUp struct {
	ID       string                `json:"id"`
	Action   string                `json:"action"`
	Owner    string                `json:"owner"`
	Status   QualityFollowUpStatus `json:"status"`
	Executed bool                  `json:"executed"`
	Note     string                `json:"note"`
}

// QualityIncidentEvent 是事故时间线事件。At 为空表示该阶段尚未发生。
type QualityIncidentEvent struct {
	Stage     QualityTimelineStage `json:"stage"`
	Label     string               `json:"label"`
	At        *time.Time           `json:"at"`
	Actor     string               `json:"actor"`
	Detail    string               `json:"detail"`
	Completed bool                 `json:"completed"`
}

// QualityIncident 是一次质量事故。
type QualityIncident struct {
	ID                   string                  `json:"id"`
	AssetID              string                  `json:"assetId"`
	Title                string                  `json:"title"`
	Severity             QualityIncidentSeverity `json:"severity"`
	Owner                string                  `json:"owner"`
	Status               QualityIncidentStatus   `json:"status"`
	AckStatus            QualityAckStatus        `json:"ackStatus"`
	AcknowledgedAt       *time.Time              `json:"acknowledgedAt"`
	AcknowledgedBy       string                  `json:"acknowledgedBy"`
	DetectedAt           *time.Time              `json:"detectedAt"`
	ResolvedAt           *time.Time              `json:"resolvedAt"`
	Timeline             []QualityIncidentEvent  `json:"timeline"`
	AffectedAssetIDs     []string                `json:"affectedAssetIds"`
	AffectedDataProducts []DataProduct           `json:"affectedDataProducts"`
	RuleIDs              []string                `json:"ruleIds"`
	PipelineRunIDs       []string                `json:"pipelineRunIds"`
	QueryIDs             []string                `json:"queryIds"`
	SchemaChangeIDs      []string                `json:"schemaChangeIds"`
	RootCause            string                  `json:"rootCause"`
	FollowUps            []QualityFollowUp       `json:"followUps"`
	Note                 string                  `json:"note"`
	Evidence             EvidenceMeta            `json:"evidence"`
}

// AssetQuality 是质量页签的完整明细，由独立 GET 接口按需返回。
type AssetQuality struct {
	AssetID    string                     `json:"assetId"`
	AssetName  string                     `json:"assetName"`
	Score      QualityScore               `json:"score"`
	Rules      []QualityRule              `json:"rules"`
	Results    []QualityCheckResult       `json:"results"`
	Trend      QualityTrend               `json:"trend"`
	Drift      QualityDrift               `json:"drift"`
	Dimensions []QualityDimensionCoverage `json:"dimensions"`
	Incidents  []QualityIncident          `json:"incidents"`
	Coverage   QualityAssetCoverage       `json:"coverage"`
	Note       string                     `json:"note"`
	Evidence   EvidenceMeta               `json:"evidence"`
}

// QualityAssetSummary 是进入 SSE 快照的最小摘要：只回答“分数是什么状态、有几条规则、
// 是否有失败与未处理事故”，不携带规则明细、失败样本或事故时间线。
// 它由质量域计算后回填到 Asset.Quality，替代 asset 模型中固定的 99.8 演示分数。
type QualityAssetSummary struct {
	ScoreState        QualityScoreState `json:"scoreState"`
	Score             *float64          `json:"score"`
	RuleCount         int               `json:"ruleCount"`
	FailedRuleCount   int               `json:"failedRuleCount"`
	WarningRuleCount  int               `json:"warningRuleCount"`
	OpenIncidentCount int               `json:"openIncidentCount"`
	IsEstimate        bool              `json:"isEstimate"`
	Evidence          EvidenceMeta      `json:"evidence"`
}

// QualityCoverageGap 是没有任何质量规则的资产。
type QualityCoverageGap struct {
	AssetID     string `json:"assetId"`
	AssetName   string `json:"assetName"`
	Owner       string `json:"owner"`
	ProductID   string `json:"productId"`
	Description string `json:"description"`
}

// QualityCoverage 是全局质量覆盖率，供总览与治理页接入。
// 覆盖率的分子是“有质量规则的表数”，不是“通过检查的表数”；没有规则不等于质量合格。
type QualityCoverage struct {
	CoreTableTotal              int                      `json:"coreTableTotal"`
	TablesWithRules             int                      `json:"tablesWithRules"`
	RuleCoverageRatio           float64                  `json:"ruleCoverageRatio"`
	AssetsWithoutRules          []QualityCoverageGap     `json:"assetsWithoutRules"`
	TotalRuleCount              int                      `json:"totalRuleCount"`
	EnabledRuleCount            int                      `json:"enabledRuleCount"`
	EvaluatedRuleCount          int                      `json:"evaluatedRuleCount"`
	NotRunRuleCount             int                      `json:"notRunRuleCount"`
	PassingRuleCount            int                      `json:"passingRuleCount"`
	WarningRuleCount            int                      `json:"warningRuleCount"`
	FailedRuleCount             int                      `json:"failedRuleCount"`
	AffectedProductCount        int                      `json:"affectedProductCount"`
	AffectedProducts            []QualityAffectedProduct `json:"affectedProducts"`
	OpenIncidentCount           int                      `json:"openIncidentCount"`
	UnacknowledgedIncidentCount int                      `json:"unacknowledgedIncidentCount"`
	CoverageFormula             string                   `json:"coverageFormula"`
	ScoreFormula                string                   `json:"scoreFormula"`
	Note                        string                   `json:"note"`
	Evidence                    EvidenceMeta             `json:"evidence"`
}

func qualityDimensionCoverage(rules []QualityRule) []QualityDimensionCoverage {
	matrix := make([]QualityDimensionCoverage, 0, len(QualityDimensions()))
	for _, dimension := range QualityDimensions() {
		entry := QualityDimensionCoverage{Dimension: dimension, Note: "缺失：没有任何该维度的质量规则"}
		for _, rule := range rules {
			if rule.Dimension != dimension {
				continue
			}
			entry.RuleCount++
			if rule.Enabled {
				entry.EnabledRuleCount++
			}
		}
		if entry.RuleCount > 0 {
			entry.Covered = true
			if entry.EnabledRuleCount > 0 {
				entry.Note = fmt.Sprintf("%d 条规则，其中 %d 条启用", entry.RuleCount, entry.EnabledRuleCount)
			} else {
				entry.Note = fmt.Sprintf("%d 条规则，但全部停用", entry.RuleCount)
			}
		}
		matrix = append(matrix, entry)
	}
	return matrix
}

func qualityResultStatusForRule(rule QualityRule, results []QualityCheckResult) QualityResultStatus {
	for _, result := range results {
		if result.RuleID == rule.ID {
			return result.Status
		}
	}
	return QualityResultNotRun
}

func qualityAssetCoverage(rules []QualityRule, results []QualityCheckResult, incidents []QualityIncident) QualityAssetCoverage {
	coverage := QualityAssetCoverage{
		RuleCount:        len(rules),
		AffectedProducts: []QualityAffectedProduct{},
	}
	for _, rule := range rules {
		if rule.Enabled {
			coverage.EnabledRuleCount++
		}
		status := qualityResultStatusForRule(rule, results)
		switch status {
		case QualityResultPass:
			coverage.PassingRuleCount++
			coverage.EvaluatedRuleCount++
		case QualityResultWarn:
			coverage.WarningRuleCount++
			coverage.EvaluatedRuleCount++
		case QualityResultFail:
			coverage.FailedRuleCount++
			coverage.EvaluatedRuleCount++
		default:
			coverage.NotRunRuleCount++
		}
	}
	for _, result := range results {
		if result.ConsecutiveFailures > coverage.ConsecutiveFailures {
			coverage.ConsecutiveFailures = result.ConsecutiveFailures
		}
		if result.LastRecoveredAt != nil && (coverage.LastRecoveredAt == nil || result.LastRecoveredAt.After(*coverage.LastRecoveredAt)) {
			coverage.LastRecoveredAt = cloneTimePtr(result.LastRecoveredAt)
		}
	}
	for _, incident := range incidents {
		if incident.Status != QualityIncidentResolved {
			coverage.OpenIncidentCount++
		}
		if incident.AckStatus == QualityAckPending {
			coverage.UnacknowledgedIncidentCount++
		}
	}
	return coverage
}

func qualitySummaryFromAsset(quality AssetQuality) QualityAssetSummary {
	return QualityAssetSummary{
		ScoreState:        quality.Score.ScoreState,
		Score:             cloneFloatPtr(quality.Score.Value),
		RuleCount:         len(quality.Rules),
		FailedRuleCount:   quality.Coverage.FailedRuleCount,
		WarningRuleCount:  quality.Coverage.WarningRuleCount,
		OpenIncidentCount: quality.Coverage.OpenIncidentCount,
		IsEstimate:        quality.Score.IsEstimate,
		Evidence:          quality.Evidence,
	}
}

func buildQualityCoverage(assets []Asset, qualities map[string]AssetQuality, profiles map[string]AssetProfile) QualityCoverage {
	coverage := QualityCoverage{
		CoreTableTotal:     len(assets),
		AssetsWithoutRules: []QualityCoverageGap{},
		AffectedProducts:   []QualityAffectedProduct{},
		CoverageFormula:    "ruleCoverageRatio = 有质量规则的表数 ÷ 核心表总数；失败规则数只统计 fail 结果；受影响数据产品 = 有 fail/warn 规则或未解决事故的数据产品",
		ScoreFormula:       QualityScoreFormula,
		Note:               "覆盖率回答“多少核心表有规则”，不代表这些表的数据质量已经合格；演示数据，未连接真实质量调度器。",
		Evidence:           demoQualityEvidence("质量覆盖率 · 按内置演示目录的 5 张核心表聚合"),
	}
	affectedByID := map[string]QualityAffectedProduct{}
	for _, asset := range assets {
		quality, ok := qualities[asset.ID]
		if !ok {
			continue
		}
		profile := profiles[asset.ID]
		if len(quality.Rules) > 0 {
			coverage.TablesWithRules++
		} else {
			coverage.AssetsWithoutRules = append(coverage.AssetsWithoutRules, QualityCoverageGap{
				AssetID:     asset.ID,
				AssetName:   asset.Name,
				Owner:       asset.Owner,
				ProductID:   profile.ProductID,
				Description: "该资产没有任何质量规则；属于覆盖率缺口，不能据此判断数据质量合格。",
			})
		}
		coverage.TotalRuleCount += len(quality.Rules)
		coverage.EnabledRuleCount += quality.Coverage.EnabledRuleCount
		coverage.EvaluatedRuleCount += quality.Coverage.EvaluatedRuleCount
		coverage.PassingRuleCount += quality.Coverage.PassingRuleCount
		coverage.WarningRuleCount += quality.Coverage.WarningRuleCount
		coverage.FailedRuleCount += quality.Coverage.FailedRuleCount
		coverage.NotRunRuleCount += quality.Coverage.NotRunRuleCount
		coverage.OpenIncidentCount += quality.Coverage.OpenIncidentCount
		coverage.UnacknowledgedIncidentCount += quality.Coverage.UnacknowledgedIncidentCount
		for _, product := range quality.Coverage.AffectedProducts {
			if existing, ok := affectedByID[product.ID]; ok {
				if product.Reason != "" && !strings.Contains(existing.Reason, product.Reason) {
					existing.Reason = strings.TrimSpace(existing.Reason + "；" + product.Reason)
				}
				affectedByID[product.ID] = existing
				continue
			}
			affectedByID[product.ID] = product
		}
	}
	if coverage.CoreTableTotal > 0 {
		coverage.RuleCoverageRatio = float64(coverage.TablesWithRules) / float64(coverage.CoreTableTotal)
	}
	for _, asset := range assets {
		quality, ok := qualities[asset.ID]
		if !ok {
			continue
		}
		for _, product := range quality.Coverage.AffectedProducts {
			if merged, ok := affectedByID[product.ID]; ok {
				coverage.AffectedProducts = append(coverage.AffectedProducts, merged)
				delete(affectedByID, product.ID)
			}
		}
	}
	coverage.AffectedProductCount = len(coverage.AffectedProducts)
	return coverage
}

// ---------------------------------------------------------------------------
// 状态访问
// ---------------------------------------------------------------------------

// AssetQualityByID 按资产 ID 返回质量明细；未知 ID 返回 false，由 handler 决定 404 语义。
func (s *State) AssetQualityByID(id string) (AssetQuality, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	quality, ok := s.quality[strings.TrimSpace(id)]
	if !ok {
		return AssetQuality{}, false
	}
	return cloneAssetQuality(quality), true
}

// QualityCoverageSnapshot 返回全局质量覆盖率。覆盖率永远有定义（即使为 0），
// 因此这里不使用指针，由 handler 包装成 collected 的 Record[QualityCoverage]。
func (s *State) QualityCoverageSnapshot() QualityCoverage {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneQualityCoverage(s.qualityCoverage)
}

// ---------------------------------------------------------------------------
// 克隆
// ---------------------------------------------------------------------------

func cloneFloatPtr(in *float64) *float64 {
	if in == nil {
		return nil
	}
	value := *in
	return &value
}

func cloneThreshold(in QualityThreshold) QualityThreshold {
	out := in
	out.Value = cloneFloatPtr(in.Value)
	out.Lower = cloneFloatPtr(in.Lower)
	out.Upper = cloneFloatPtr(in.Upper)
	return out
}

func cloneRuleScope(in QualityRuleScope) QualityRuleScope {
	out := in
	out.Columns = append([]string{}, in.Columns...)
	return out
}

func cloneQualityRule(in QualityRule) QualityRule {
	out := in
	out.Scope = cloneRuleScope(in.Scope)
	out.Threshold = cloneThreshold(in.Threshold)
	return out
}

func cloneSampleSet(in QualitySampleSet) QualitySampleSet {
	out := in
	out.Columns = append([]string{}, in.Columns...)
	out.Rows = make([][]string, len(in.Rows))
	for index, row := range in.Rows {
		out.Rows[index] = append([]string(nil), row...)
	}
	return out
}

func cloneQualityResult(in QualityCheckResult) QualityCheckResult {
	out := in
	out.ActualValue = cloneFloatPtr(in.ActualValue)
	out.ExpectedValue = cloneFloatPtr(in.ExpectedValue)
	out.Threshold = cloneThreshold(in.Threshold)
	out.ExecutedAt = cloneTimePtr(in.ExecutedAt)
	out.FailedRatio = cloneFloatPtr(in.FailedRatio)
	out.Samples = cloneSampleSet(in.Samples)
	out.LastRecoveredAt = cloneTimePtr(in.LastRecoveredAt)
	return out
}

func cloneQualityTrend(in QualityTrend) QualityTrend {
	out := in
	out.Points = make([]QualityTrendPoint, len(in.Points))
	for index, point := range in.Points {
		out.Points[index] = point
		out.Points[index].WindowStart = cloneTimePtr(point.WindowStart)
		out.Points[index].PassRate = cloneFloatPtr(point.PassRate)
	}
	return out
}

func cloneQualityDrift(in QualityDrift) QualityDrift {
	out := in
	out.CurrentValue = cloneFloatPtr(in.CurrentValue)
	out.BaselineValue = cloneFloatPtr(in.BaselineValue)
	out.DeviationPoints = cloneFloatPtr(in.DeviationPoints)
	return out
}

func cloneQualityIncident(in QualityIncident) QualityIncident {
	out := in
	out.AcknowledgedAt = cloneTimePtr(in.AcknowledgedAt)
	out.DetectedAt = cloneTimePtr(in.DetectedAt)
	out.ResolvedAt = cloneTimePtr(in.ResolvedAt)
	out.Timeline = make([]QualityIncidentEvent, len(in.Timeline))
	for index, event := range in.Timeline {
		out.Timeline[index] = event
		out.Timeline[index].At = cloneTimePtr(event.At)
	}
	out.AffectedAssetIDs = append([]string{}, in.AffectedAssetIDs...)
	out.AffectedDataProducts = make([]DataProduct, len(in.AffectedDataProducts))
	for index, product := range in.AffectedDataProducts {
		out.AffectedDataProducts[index] = cloneDataProduct(product)
	}
	out.RuleIDs = append([]string{}, in.RuleIDs...)
	out.PipelineRunIDs = append([]string{}, in.PipelineRunIDs...)
	out.QueryIDs = append([]string{}, in.QueryIDs...)
	out.SchemaChangeIDs = append([]string{}, in.SchemaChangeIDs...)
	out.FollowUps = append([]QualityFollowUp{}, in.FollowUps...)
	return out
}

func cloneQualityAssetCoverage(in QualityAssetCoverage) QualityAssetCoverage {
	out := in
	out.LastRecoveredAt = cloneTimePtr(in.LastRecoveredAt)
	out.AffectedProducts = append([]QualityAffectedProduct{}, in.AffectedProducts...)
	return out
}

func cloneAssetQuality(in AssetQuality) AssetQuality {
	out := in
	out.Score.Value = cloneFloatPtr(in.Score.Value)
	out.Score.Weights = append([]QualityScoreWeight{}, in.Score.Weights...)
	out.Rules = make([]QualityRule, len(in.Rules))
	for index, rule := range in.Rules {
		out.Rules[index] = cloneQualityRule(rule)
	}
	out.Results = make([]QualityCheckResult, len(in.Results))
	for index, result := range in.Results {
		out.Results[index] = cloneQualityResult(result)
	}
	out.Trend = cloneQualityTrend(in.Trend)
	out.Drift = cloneQualityDrift(in.Drift)
	out.Dimensions = append([]QualityDimensionCoverage{}, in.Dimensions...)
	out.Incidents = make([]QualityIncident, len(in.Incidents))
	for index, incident := range in.Incidents {
		out.Incidents[index] = cloneQualityIncident(incident)
	}
	out.Coverage = cloneQualityAssetCoverage(in.Coverage)
	return out
}

func cloneQualityCoverage(in QualityCoverage) QualityCoverage {
	out := in
	out.AssetsWithoutRules = append([]QualityCoverageGap{}, in.AssetsWithoutRules...)
	out.AffectedProducts = append([]QualityAffectedProduct{}, in.AffectedProducts...)
	return out
}

// ---------------------------------------------------------------------------
// 演示数据
// ---------------------------------------------------------------------------

// demoQualityEvidence 构造质量域统一证据：来源固定为内置质量演示数据，
// 没有真实观测时间，全部标记为估算，并写明保留范围。
func demoQualityEvidence(window string) EvidenceMeta {
	return DemoEvidence(
		"内置质量演示数据",
		window,
		WithRetention("仅在演示环境有效 · 未连接真实质量调度器"),
	)
}

func qualityThresholdValue(comparison QualityComparison, value float64, unit string) QualityThreshold {
	return QualityThreshold{
		Comparison: comparison,
		Value:      floatPtr(value),
		Unit:       unit,
		Display:    comparisonDisplay(comparison, value, unit),
	}
}

func qualityThresholdRange(lower, upper float64, unit string) QualityThreshold {
	lowerLabel := fmt.Sprintf("%g", lower)
	upperLabel := fmt.Sprintf("%g", upper)
	unitLabel := unit
	if unit == "比例" {
		lowerLabel = fmt.Sprintf("%g%%", lower*100)
		upperLabel = fmt.Sprintf("%g%%", upper*100)
		unitLabel = ""
	}
	if unitLabel != "" {
		unitLabel = " " + unitLabel
	}
	return QualityThreshold{
		Comparison: QualityCompareBetween,
		Lower:      floatPtr(lower),
		Upper:      floatPtr(upper),
		Unit:       unit,
		Display:    fmt.Sprintf("between %s 和 %s%s", lowerLabel, upperLabel, unitLabel),
	}
}

func comparisonDisplay(comparison QualityComparison, value float64, unit string) string {
	number := fmt.Sprintf("%g", value)
	unitLabel := unit
	// 比例类阈值在展示时换算为百分比；接口里的 Value 仍保留 0..1 的比例值。
	if unit == "比例" {
		number = fmt.Sprintf("%g%%", value*100)
		unitLabel = ""
	}
	suffix := strings.TrimSpace(unitLabel)
	if suffix != "" {
		suffix = " " + suffix
	}
	switch comparison {
	case QualityCompareGTE:
		return fmt.Sprintf(">= %s%s", number, suffix)
	case QualityCompareLTE:
		return fmt.Sprintf("<= %s%s", number, suffix)
	case QualityCompareEQ:
		return fmt.Sprintf("== %s%s", number, suffix)
	case QualityCompareBetween:
		return fmt.Sprintf("between %s%s", number, suffix)
	case QualityCompareAnomaly:
		return fmt.Sprintf("异常检测：偏离基线不超过 %s 个百分点", number)
	default:
		return fmt.Sprintf("%s%s", number, suffix)
	}
}

func floatPtr(value float64) *float64 {
	return &value
}

func qualityTableScope() QualityRuleScope {
	return QualityRuleScope{Kind: QualityScopeTable, Columns: []string{}, Description: "整表"}
}

func qualityColumnScope(columns ...string) QualityRuleScope {
	return QualityRuleScope{
		Kind:        QualityScopeColumn,
		Columns:     append([]string{}, columns...),
		Description: "字段：" + strings.Join(columns, "、"),
	}
}

func qualityPartitionScope(partition string, columns ...string) QualityRuleScope {
	return QualityRuleScope{
		Kind:        QualityScopePartition,
		Columns:     append([]string{}, columns...),
		Partition:   partition,
		Description: fmt.Sprintf("分区 %s · 字段：%s", partition, strings.Join(columns, "、")),
	}
}

func qualitySubsetScope(filter string, columns ...string) QualityRuleScope {
	return QualityRuleScope{
		Kind:        QualityScopeSubset,
		Columns:     append([]string{}, columns...),
		Filter:      filter,
		Description: fmt.Sprintf("过滤子集：%s", filter),
	}
}

func demoQualityRule(id, assetID, name string, dimension QualityDimension, expression, owner string, enabled bool, scope QualityRuleScope, schedule string, threshold QualityThreshold, window string) QualityRule {
	return QualityRule{
		ID:         id,
		AssetID:    assetID,
		Name:       name,
		Dimension:  dimension,
		Expression: expression,
		Owner:      owner,
		Enabled:    enabled,
		Scope:      scope,
		Schedule:   schedule,
		Threshold:  threshold,
		Evidence:   demoQualityEvidence("规则定义 · " + name + " · " + window),
	}
}

func demoQualityEmptySamples(note string) QualitySampleSet {
	return QualitySampleSet{
		Collected: false,
		Redacted:  false,
		Columns:   []string{},
		Rows:      [][]string{},
		Redaction: "没有失败样本可展示",
		Note:      note,
		Evidence:  demoQualityEvidence("失败样本 · 无失败行"),
	}
}

func demoQualitySamples(columns []string, rows [][]string, redaction, note, window string) QualitySampleSet {
	aligned := make([][]string, len(rows))
	for index, row := range rows {
		values := make([]string, len(columns))
		copy(values, row)
		aligned[index] = values
	}
	return QualitySampleSet{
		Collected: true,
		Redacted:  true,
		Columns:   append([]string{}, columns...),
		Rows:      aligned,
		Redaction: redaction,
		Note:      note,
		Evidence:  demoQualityEvidence("失败样本 · " + window),
	}
}

func demoQualityResult(rule QualityRule, status QualityResultStatus, actual, expected *float64, executedAt *time.Time, durationMs int64, dataWindow string, totalRows, failedRows int64, failedRatio *float64, samples QualitySampleSet, consecutiveFailures int, lastRecoveredAt *time.Time, note string) QualityCheckResult {
	if samples.Columns == nil {
		samples.Columns = []string{}
	}
	if samples.Rows == nil {
		samples.Rows = [][]string{}
	}
	if samples.Evidence.Origin == "" {
		samples.Evidence = demoQualityEvidence("失败样本 · " + rule.Name + " · " + dataWindow)
	}
	return QualityCheckResult{
		ID:                  "result-" + rule.ID,
		RuleID:              rule.ID,
		Status:              status,
		ActualValue:         actual,
		ExpectedValue:       expected,
		Threshold:           rule.Threshold,
		ExecutedAt:          executedAt,
		DurationMs:          durationMs,
		DataWindow:          dataWindow,
		TotalRows:           totalRows,
		FailedRows:          failedRows,
		FailedRatio:         failedRatio,
		Samples:             samples,
		ConsecutiveFailures: consecutiveFailures,
		LastRecoveredAt:     lastRecoveredAt,
		Note:                note,
		Evidence:            demoQualityEvidence("规则结果 · " + rule.Name + " · " + dataWindow),
	}
}

func demoQualityNotRunResult(rule QualityRule, reason string) QualityCheckResult {
	return QualityCheckResult{
		ID:                  "result-" + rule.ID,
		RuleID:              rule.ID,
		Status:              QualityResultNotRun,
		ActualValue:         nil,
		ExpectedValue:       nil,
		Threshold:           rule.Threshold,
		ExecutedAt:          nil,
		DurationMs:          0,
		DataWindow:          "未执行",
		TotalRows:           0,
		FailedRows:          0,
		FailedRatio:         nil,
		Samples:             demoQualityEmptySamples("规则未执行，没有失败样本"),
		ConsecutiveFailures: 0,
		LastRecoveredAt:     nil,
		Note:                reason,
		Evidence:            demoQualityEvidence("规则结果 · " + rule.Name + " · 未执行"),
	}
}

func demoQualityTrend(now time.Time, window, note string, rates []float64, failedRules, warningRules, evaluatedRules, notRunRules int) QualityTrend {
	points := make([]QualityTrendPoint, len(rates))
	for index, rate := range rates {
		offset := time.Duration(len(rates)-1-index) * 24 * time.Hour
		value := rate
		points[index] = QualityTrendPoint{
			WindowStart:    demoTime(now, -offset),
			Label:          now.Add(-offset).Format("01-02"),
			PassRate:       &value,
			FailedRules:    failedRules,
			WarningRules:   warningRules,
			EvaluatedRules: evaluatedRules,
			NotRunRules:    notRunRules,
		}
	}
	baselineState := QualityBaselineSufficient
	baselineNote := note
	if len(rates) < QualityMinBaselineSamples {
		baselineState = QualityBaselineInsufficientSamples
		if baselineNote == "" {
			baselineNote = fmt.Sprintf("可用窗口 %d 个，少于基线所需的 %d 个；样本不足，不做漂移结论。", len(rates), QualityMinBaselineSamples)
		}
	}
	return QualityTrend{
		Window:           window,
		SampleInterval:   "24 小时",
		MinSamples:       QualityMinBaselineSamples,
		AvailableSamples: len(rates),
		BaselineState:    baselineState,
		Note:             baselineNote,
		Points:           points,
		Evidence:         demoQualityEvidence("规则结果趋势 · " + window),
	}
}

func demoQualityEmptyTrend(baselineState QualityBaselineState, window, note string) QualityTrend {
	return QualityTrend{
		Window:           window,
		SampleInterval:   "24 小时",
		MinSamples:       QualityMinBaselineSamples,
		AvailableSamples: 0,
		BaselineState:    baselineState,
		Note:             note,
		Points:           []QualityTrendPoint{},
		Evidence:         demoQualityEvidence("规则结果趋势 · " + window),
	}
}

func demoQualityDriftNotEvaluated(note string) QualityDrift {
	return QualityDrift{
		State:            QualityDriftNotEvaluated,
		Metric:           "规则通过率",
		MinSamples:       QualityMinBaselineSamples,
		AvailableSamples: 0,
		ThresholdPoints:  QualityDriftThresholdPoints,
		Note:             note,
		Evidence:         demoQualityEvidence("质量漂移 · 未评估 · 演示编排"),
	}
}

func demoQualityIncidentEvent(stage QualityTimelineStage, at *time.Time, actor, detail string, completed bool) QualityIncidentEvent {
	labels := map[QualityTimelineStage]string{
		QualityStageDetected:     "发现",
		QualityStageAcknowledged: "Ack",
		QualityStageMitigating:   "处理中",
		QualityStageRecovered:    "恢复",
	}
	label, ok := labels[stage]
	if !ok {
		label = string(stage)
	}
	return QualityIncidentEvent{Stage: stage, Label: label, At: at, Actor: actor, Detail: detail, Completed: completed}
}

func demoProductFor(profiles map[string]AssetProfile, products map[string]DataProduct, assetID string) (DataProduct, bool) {
	profile, ok := profiles[assetID]
	if !ok {
		return DataProduct{}, false
	}
	product, ok := products[profile.ProductID]
	if !ok {
		return DataProduct{}, false
	}
	return product, true
}

// demoAffectedProducts 只把“有 fail/warn 规则结果或仍有未解决事故”的资产数据产品算作受影响，
// 已解决且当前全绿的历史事故不会继续扩大受影响范围。
func demoAffectedProducts(assetID string, results []QualityCheckResult, incidents []QualityIncident, profiles map[string]AssetProfile, products map[string]DataProduct) []QualityAffectedProduct {
	product, ok := demoProductFor(profiles, products, assetID)
	if !ok {
		return []QualityAffectedProduct{}
	}
	failing := 0
	warning := 0
	for _, result := range results {
		if result.Status == QualityResultFail {
			failing++
		}
		if result.Status == QualityResultWarn {
			warning++
		}
	}
	openIncidents := 0
	for _, incident := range incidents {
		if incident.Status != QualityIncidentResolved {
			openIncidents++
		}
	}
	if failing == 0 && warning == 0 && openIncidents == 0 {
		return []QualityAffectedProduct{}
	}
	reasons := make([]string, 0, 2)
	if failing > 0 {
		reasons = append(reasons, fmt.Sprintf("%d 条失败规则", failing))
	}
	if warning > 0 {
		reasons = append(reasons, fmt.Sprintf("%d 条警告规则", warning))
	}
	if openIncidents > 0 {
		reasons = append(reasons, fmt.Sprintf("%d 个未解决质量事故", openIncidents))
	}
	return []QualityAffectedProduct{{
		ID:           product.ID,
		BusinessName: product.BusinessName,
		Owner:        product.Owner,
		Reason:       strings.Join(reasons, " · "),
	}}
}

// demoQualitySeed 是单资产的手工编排质量数据，组装时统一计算分数、覆盖率与维度矩阵。
type demoQualitySeed struct {
	rules     []QualityRule
	results   []QualityCheckResult
	trend     QualityTrend
	drift     QualityDrift
	incidents []QualityIncident
	note      string
}

// demoQuality 为 5 张演示表构造互不相同的质量状况：
//   - orders：所有规则通过，历史事故已恢复；
//   - events：完全没有规则（覆盖率缺口）；
//   - inventory：规则全部停用，从未运行；
//   - payment：存在失败规则与未 Ack 质量事故；
//   - customer：仅 2 个趋势窗口，漂移状态为样本不足。
func demoQuality(assets []Asset, profiles map[string]AssetProfile, products map[string]DataProduct, now time.Time) (map[string]AssetQuality, QualityCoverage, map[string]QualityAssetSummary) {
	seeds := map[string]demoQualitySeed{
		"orders":    demoOrdersQualitySeed(now, products["dp-trade-orders"]),
		"events":    demoEventsQualitySeed(),
		"inventory": demoInventoryQualitySeed(now),
		"payment":   demoPaymentQualitySeed(now, products["dp-finance-settlement"]),
		"customer":  demoCustomerQualitySeed(now, products["dp-customer-profile"]),
	}
	qualities := make(map[string]AssetQuality, len(assets))
	summaries := make(map[string]QualityAssetSummary, len(assets))
	for _, asset := range assets {
		seed, ok := seeds[asset.ID]
		if !ok {
			continue
		}
		scoreInputs := make([]QualityRuleScoreInput, len(seed.rules))
		for index, rule := range seed.rules {
			scoreInputs[index] = QualityRuleScoreInput{
				RuleID:  rule.ID,
				Enabled: rule.Enabled,
				Status:  qualityResultStatusForRule(rule, seed.results),
			}
		}
		coverage := qualityAssetCoverage(seed.rules, seed.results, seed.incidents)
		coverage.AffectedProducts = demoAffectedProducts(asset.ID, seed.results, seed.incidents, profiles, products)
		quality := AssetQuality{
			AssetID:    asset.ID,
			AssetName:  asset.Name,
			Score:      ComputeQualityScore(scoreInputs),
			Rules:      append([]QualityRule{}, seed.rules...),
			Results:    append([]QualityCheckResult{}, seed.results...),
			Trend:      seed.trend,
			Drift:      seed.drift,
			Dimensions: qualityDimensionCoverage(seed.rules),
			Incidents:  append([]QualityIncident{}, seed.incidents...),
			Coverage:   coverage,
			Note:       seed.note,
			Evidence:   demoQualityEvidence("资产质量 · " + asset.Name + " · 规则结果与事故演示编排"),
		}
		qualities[asset.ID] = quality
		summaries[asset.ID] = qualitySummaryFromAsset(quality)
	}
	return qualities, buildQualityCoverage(assets, qualities, profiles), summaries
}

func demoOrdersQualitySeed(now time.Time, product DataProduct) demoQualitySeed {
	owner := "李明（交易数据域负责人）"
	rules := []QualityRule{
		demoQualityRule("orders-pk-uniqueness", "orders", "order_id 唯一性", QualityDimensionUniqueness,
			"COUNT(*) - COUNT(DISTINCT order_id) = 0", owner, true, qualityColumnScope("order_id"), "每 15 分钟",
			qualityThresholdValue(QualityCompareLTE, 0, "行"), "fact_orders · 订单主键"),
		demoQualityRule("orders-pk-not-null", "orders", "order_id 非空", QualityDimensionNotNull,
			"SUM(CASE WHEN order_id IS NULL THEN 1 ELSE 0 END) = 0", owner, true, qualityColumnScope("order_id"), "每 15 分钟",
			qualityThresholdValue(QualityCompareLTE, 0, "比例"), "fact_orders · 订单主键"),
		demoQualityRule("orders-event-time-freshness", "orders", "event_time 新鲜度", QualityDimensionTimeliness,
			"MAX(CURRENT_TIMESTAMP - event_time) 落在 0 到 300 秒之间", owner, true,
			qualityPartitionScope("dt >= CURRENT_DATE - INTERVAL '1' DAY", "event_time"), "每 5 分钟",
			qualityThresholdRange(0, 300, "秒"), "fact_orders · 事件时间分区"),
		demoQualityRule("orders-payload-amount-validity", "orders", "payload.total_amount 有效性", QualityDimensionValidity,
			"SUM(CASE WHEN payload.total_amount <= 0 THEN 1 ELSE 0 END) / COUNT(*) <= 0.001", owner, true,
			qualitySubsetScope("payload.total_amount IS NOT NULL", "payload"), "每小时",
			qualityThresholdValue(QualityCompareLTE, 0.001, "比例"), "fact_orders · 订单金额子集"),
		demoQualityRule("orders-warehouse-consistency", "orders", "warehouse_id 关联一致性", QualityDimensionConsistency,
			"LEFT JOIN 仓库维度后未匹配行的比例 <= 0.001", owner, true, qualityColumnScope("warehouse_id"), "每 6 小时",
			qualityThresholdValue(QualityCompareLTE, 0.001, "比例"), "fact_orders · 履约仓字段"),
		demoQualityRule("orders-row-count-completeness", "orders", "行数完整性", QualityDimensionCompleteness,
			"当前行数相对 7 日基线的偏差不超过 5 个百分点", owner, true, qualityTableScope(), "每小时",
			qualityThresholdValue(QualityCompareAnomaly, 5, "个百分点"), "fact_orders · 整表"),
	}
	executed := demoTime(now, -6*time.Minute)
	window := "最近 24 小时 · 演示窗口"
	results := []QualityCheckResult{
		demoQualityResult(rules[0], QualityResultPass, floatPtr(0), floatPtr(0), executed, 4120, window, 1842000000, 0, floatPtr(0), demoQualityEmptySamples("规则通过，没有失败样本"), 0, nil, "订单主键无重复。"),
		demoQualityResult(rules[1], QualityResultPass, floatPtr(0), floatPtr(0), executed, 3880, window, 1842000000, 0, floatPtr(0), demoQualityEmptySamples("规则通过，没有失败样本"), 0, nil, "订单主键无空值。"),
		demoQualityResult(rules[2], QualityResultPass, floatPtr(4), floatPtr(300), executed, 1260, window, 1842000000, 0, floatPtr(0), demoQualityEmptySamples("规则通过，没有失败样本"), 0, nil, "最近事件 4 秒前写入，低于 300 秒目标。"),
		demoQualityResult(rules[3], QualityResultPass, floatPtr(0), floatPtr(0.001), executed, 2740, window, 1842000000, 0, floatPtr(0), demoQualityEmptySamples("规则通过，没有失败样本"), 0, nil, "订单金额无非法负值。"),
		demoQualityResult(rules[4], QualityResultPass, floatPtr(0.0002), floatPtr(0.001), executed, 2210, window, 1842000000, 0, floatPtr(0), demoQualityEmptySamples("规则通过，没有失败样本"), 0, demoTime(now, -36*time.Hour), "存在少量未匹配仓库，但低于阈值；36 小时前由一次维度回填恢复。"),
		demoQualityResult(rules[5], QualityResultPass, floatPtr(1.2), floatPtr(0), executed, 980, window, 1842000000, 0, floatPtr(0), demoQualityEmptySamples("规则通过，没有失败样本"), 0, nil, "行数相对 7 日基线偏差 1.2 个百分点，低于 5 个百分点阈值。"),
	}
	trend := demoQualityTrend(now, "最近 7 天 · 每 24 小时一个窗口", "7 个窗口全部通过；演示数据，不代表真实长期稳定性。", []float64{100, 100, 100, 100, 100, 100, 100}, 0, 0, 6, 0)
	drift := AssessQualityDrift(trend.Points, QualityMinBaselineSamples, QualityDriftThresholdPoints)
	incident := QualityIncident{
		ID:             "qi-orders-warehouse-null",
		AssetID:        "orders",
		Title:          "warehouse_id 回填窗口内出现关联缺口",
		Severity:       QualityIncidentMedium,
		Owner:          owner,
		Status:         QualityIncidentResolved,
		AckStatus:      QualityAckAcknowledged,
		AcknowledgedAt: demoTime(now, -5*24*time.Hour+2*time.Hour),
		AcknowledgedBy: "李明",
		DetectedAt:     demoTime(now, -5*24*time.Hour),
		ResolvedAt:     demoTime(now, -4*24*time.Hour),
		Timeline: []QualityIncidentEvent{
			demoQualityIncidentEvent(QualityStageDetected, demoTime(now, -5*24*time.Hour), "质量调度器（演示）", "warehouse_id 关联一致性规则连续 2 次未通过。", true),
			demoQualityIncidentEvent(QualityStageAcknowledged, demoTime(now, -5*24*time.Hour+2*time.Hour), "李明", "Owner 已确认，安排仓库维度回填。", true),
			demoQualityIncidentEvent(QualityStageMitigating, demoTime(now, -5*24*time.Hour+4*time.Hour), "李明", "提交仓库维度回填计划，等待上游确认。", true),
			demoQualityIncidentEvent(QualityStageRecovered, demoTime(now, -4*24*time.Hour), "质量调度器（演示）", "回填完成后规则恢复通过。", true),
		},
		AffectedAssetIDs:     []string{"orders"},
		AffectedDataProducts: []DataProduct{product},
		RuleIDs:              []string{"orders-warehouse-consistency"},
		PipelineRunIDs:       []string{"run-orders-backfill-20261128-0300"},
		QueryIDs:             []string{},
		SchemaChangeIDs:      []string{},
		RootCause:            "仓库维度回填窗口内 warehouse_id 尚未写入，导致关联一致性规则未通过（演示推断）。",
		FollowUps: []QualityFollowUp{{
			ID:       "fu-orders-warehouse-default",
			Action:   "为 warehouse_id 增加默认值与非空校验，避免回填窗口再次出现关联缺口",
			Owner:    owner,
			Status:   QualityFollowUpOpen,
			Executed: false,
			Note:     "预防性建议，本步骤未执行任何变更。",
		}},
		Note:     "历史已恢复样例 · 演示数据，未执行任何处理动作。",
		Evidence: demoQualityEvidence("质量事故 · fact_orders warehouse_id 关联缺口 · 已解决演示记录"),
	}
	return demoQualitySeed{
		rules:     rules,
		results:   results,
		trend:     trend,
		drift:     drift,
		incidents: []QualityIncident{incident},
		note:      "6 条规则全部启用且通过；质量分由规则结果加权计算，不是固定值。",
	}
}

func demoEventsQualitySeed() demoQualitySeed {
	trend := demoQualityEmptyTrend(QualityBaselineNotCollected, "没有可用窗口 · 该资产没有任何质量规则", "没有质量规则，无法生成趋势或基线。")
	drift := demoQualityDriftNotEvaluated("该资产没有任何质量规则，无法评估漂移；这是覆盖率缺口，不是“无异常”。")
	return demoQualitySeed{
		rules:     []QualityRule{},
		results:   []QualityCheckResult{},
		trend:     trend,
		drift:     drift,
		incidents: []QualityIncident{},
		note:      "该资产没有任何质量规则，质量分为未采集；必须先建立规则，才能判断数据质量。",
	}
}

func demoInventoryQualitySeed(now time.Time) demoQualitySeed {
	owner := "周航（供应链域负责人）"
	rules := []QualityRule{
		demoQualityRule("inventory-on-hand-validity", "inventory", "on_hand 非负", QualityDimensionValidity,
			"SUM(CASE WHEN on_hand < 0 THEN 1 ELSE 0 END) = 0", owner, false, qualityColumnScope("on_hand"), "每 2 小时（已停用）",
			qualityThresholdValue(QualityCompareLTE, 0, "行"), "inventory_snapshot · 在库数量"),
		demoQualityRule("inventory-sku-not-null", "inventory", "sku_id 非空", QualityDimensionNotNull,
			"SUM(CASE WHEN sku_id IS NULL THEN 1 ELSE 0 END) = 0", owner, false, qualityColumnScope("sku_id"), "每 2 小时（已停用）",
			qualityThresholdValue(QualityCompareLTE, 0, "行"), "inventory_snapshot · 商品编码"),
		demoQualityRule("inventory-updated-at-freshness", "inventory", "updated_at 新鲜度", QualityDimensionTimeliness,
			"MAX(CURRENT_TIMESTAMP - updated_at) <= 7200 秒", owner, false, qualityTableScope(), "每 15 分钟（已停用）",
			qualityThresholdValue(QualityCompareLTE, 7200, "秒"), "inventory_snapshot · 更新时间"),
	}
	results := make([]QualityCheckResult, len(rules))
	for index, rule := range rules {
		results[index] = demoQualityNotRunResult(rule, "规则已停用，调度器从未执行；不能据此判断数据通过。")
	}
	trend := demoQualityEmptyTrend(QualityBaselineInsufficientSamples, "没有可用窗口 · 3 条规则全部停用", "3 条规则全部停用，从未执行；没有足够窗口形成基线，样本不足。")
	drift := demoQualityDriftNotEvaluated("规则全部停用，未执行任何窗口，无法评估漂移。")
	return demoQualitySeed{
		rules:     rules,
		results:   results,
		trend:     trend,
		drift:     drift,
		incidents: []QualityIncident{},
		note:      "3 条规则全部处于停用状态，质量为未运行；停用不等于通过。",
	}
}

func demoPaymentQualitySeed(now time.Time, product DataProduct) demoQualitySeed {
	owner := "林可（财务域数据管家）"
	rules := []QualityRule{
		demoQualityRule("payment-id-uniqueness", "payment", "payment_id 唯一性", QualityDimensionUniqueness,
			"COUNT(*) - COUNT(DISTINCT payment_id) = 0", owner, true, qualityColumnScope("payment_id"), "每 10 分钟",
			qualityThresholdValue(QualityCompareLTE, 0, "行"), "payment_wide · 支付单号"),
		demoQualityRule("payment-amount-validity", "payment", "amount 有效性", QualityDimensionValidity,
			"SUM(CASE WHEN amount <= 0 THEN 1 ELSE 0 END) / COUNT(*) <= 0.0005", owner, true,
			qualitySubsetScope("amount IS NOT NULL", "amount"), "每小时",
			qualityThresholdValue(QualityCompareLTE, 0.0005, "比例"), "payment_wide · 清算金额"),
		demoQualityRule("payment-currency-validity", "payment", "currency 枚举有效性", QualityDimensionValidity,
			"currency IN ('CNY', 'USD', 'EUR')", owner, true, qualityColumnScope("currency"), "每小时",
			qualityThresholdValue(QualityCompareEQ, 0, "行"), "payment_wide · 币种"),
		demoQualityRule("payment-settled-at-freshness", "payment", "settled_at 及时性", QualityDimensionTimeliness,
			"MAX(CURRENT_TIMESTAMP - settled_at) <= 1800 秒", owner, true,
			qualityPartitionScope("settled_at >= CURRENT_DATE", "settled_at"), "每 30 分钟",
			qualityThresholdValue(QualityCompareLTE, 1800, "秒"), "payment_wide · 清算时间"),
		demoQualityRule("payment-settlement-consistency", "payment", "结算时间与订单一致性", QualityDimensionConsistency,
			"settled_at < order_event_time 的记录比例 <= 0.001", owner, true,
			qualitySubsetScope("channel IN ('wechat_pay', 'alipay')", "settled_at", "channel"), "每 6 小时",
			qualityThresholdValue(QualityCompareLTE, 0.001, "比例"), "payment_wide · 渠道子集"),
		demoQualityRule("payment-row-count-completeness", "payment", "行数完整性", QualityDimensionCompleteness,
			"COUNT(*) >= 基线行数 × 0.8", owner, true, qualityTableScope(), "每小时",
			qualityThresholdValue(QualityCompareGTE, 4000000, "行"), "payment_wide · 整表"),
	}
	executed := demoTime(now, -12*time.Minute)
	window := "2026-12-03 11:00 → 12:00 · 小时窗口"
	redaction := "脱敏边界：payment_id 与 order_id 仅保留后 4 位，settled_at 隐藏分钟，amount 以 *** 替换；样本不包含客户身份、卡号或支付凭据。"
	samples := demoQualitySamples(
		[]string{"payment_id", "order_id", "settled_at", "amount", "currency", "channel"},
		[][]string{
			{"PAY-****-88401", "1000****11", "2026-12-03 11:**", "***", "CNY", "wechat_pay"},
			{"PAY-****-88402", "1000****11", "2026-12-03 11:**", "***", "CNY", "wechat_pay"},
			{"PAY-****-88417", "1000****98", "2026-12-03 11:**", "***", "CNY", "alipay"},
		},
		redaction, "脱敏演示样本 · 仅用于说明失败行结构，不代表真实支付记录。", "payment_id 唯一性",
	)
	ratio := 128.0 / 4216880.0
	results := []QualityCheckResult{
		demoQualityResult(rules[0], QualityResultFail, floatPtr(128), floatPtr(0), executed, 5230, window, 4216880, 128, &ratio, samples, 3, nil, "同一 payment_id 在重放批次中重复写入；连续 3 个窗口未通过。"),
		demoQualityResult(rules[1], QualityResultPass, floatPtr(0), floatPtr(0.0005), executed, 3180, window, 4216880, 0, floatPtr(0), demoQualityEmptySamples("规则通过，没有失败样本"), 0, nil, "清算金额无非法负值或零值。"),
		demoQualityResult(rules[2], QualityResultPass, floatPtr(0), floatPtr(0), executed, 940, window, 4216880, 0, floatPtr(0), demoQualityEmptySamples("规则通过，没有失败样本"), 0, nil, "币种均在允许枚举内。"),
		demoQualityResult(rules[3], QualityResultWarn, floatPtr(2220), floatPtr(1800), executed, 1420, window, 4216880, 0, floatPtr(0), demoQualityEmptySamples("当前为警告，没有需要展示的失败行"), 0, nil, "清算延迟 37 分钟，超过 30 分钟目标但尚未失败；连续 2 个窗口警告。"),
		demoQualityResult(rules[4], QualityResultPass, floatPtr(0.00001), floatPtr(0.001), executed, 2680, window, 4216880, 0, floatPtr(0), demoQualityEmptySamples("规则通过，没有失败样本"), 0, nil, "结算时间早于订单事件时间的比例低于阈值。"),
		demoQualityResult(rules[5], QualityResultPass, floatPtr(4216880), floatPtr(4000000), executed, 870, window, 4216880, 0, floatPtr(0), demoQualityEmptySamples("规则通过，没有失败样本"), 0, nil, "行数高于基线 80% 下限。"),
	}
	trend := demoQualityTrend(now, "最近 7 天 · 每 24 小时一个窗口", "7 个窗口的通过率保持一致；演示数据，不构成真实长期异常结论。", []float64{66.7, 66.7, 66.7, 66.7, 66.7, 66.7, 66.7}, 1, 1, 6, 0)
	drift := AssessQualityDrift(trend.Points, QualityMinBaselineSamples, QualityDriftThresholdPoints)
	incident := QualityIncident{
		ID:             "qi-payment-duplicate-ids",
		AssetID:        "payment",
		Title:          "payment_id 重复导致清结算行重复",
		Severity:       QualityIncidentHigh,
		Owner:          owner,
		Status:         QualityIncidentOpen,
		AckStatus:      QualityAckPending,
		AcknowledgedAt: nil,
		AcknowledgedBy: "",
		DetectedAt:     demoTime(now, -90*time.Minute),
		ResolvedAt:     nil,
		Timeline: []QualityIncidentEvent{
			demoQualityIncidentEvent(QualityStageDetected, demoTime(now, -90*time.Minute), "质量调度器（演示）", "payment_id 唯一性规则连续 3 个窗口未通过，失败行 128 条。", true),
			demoQualityIncidentEvent(QualityStageAcknowledged, nil, "", "等待 Owner Ack。", false),
			demoQualityIncidentEvent(QualityStageMitigating, nil, "", "尚未开始处理。", false),
			demoQualityIncidentEvent(QualityStageRecovered, nil, "", "尚未恢复。", false),
		},
		AffectedAssetIDs:     []string{"payment"},
		AffectedDataProducts: []DataProduct{product},
		RuleIDs:              []string{"payment-id-uniqueness", "payment-settled-at-freshness"},
		PipelineRunIDs:       []string{"run-payment-settle-20261203-1200"},
		QueryIDs:             []string{"query-settlement-recon-8842"},
		SchemaChangeIDs:      []string{},
		RootCause:            "上游 Kafka 重放导致同一 payment_id 在多个批次写入；当前去重键未覆盖重放批次（演示推断）。",
		FollowUps: []QualityFollowUp{
			{ID: "fu-payment-dedup", Action: "在清洗链路补充 payment_id 去重并回放 128 行重复样本", Owner: owner, Status: QualityFollowUpOpen, Executed: false, Note: "建议动作，本步骤未执行。"},
			{ID: "fu-payment-recon", Action: "与财务对账作业确认重复批次是否已进入下游结算", Owner: owner, Status: QualityFollowUpOpen, Executed: false, Note: "建议动作，本步骤未执行。"},
		},
		Note:     "演示数据，未执行任何处理动作；Ack 仍待处理。",
		Evidence: demoQualityEvidence("质量事故 · payment_wide payment_id 重复 · 未 Ack 演示记录"),
	}
	return demoQualitySeed{
		rules:     rules,
		results:   results,
		trend:     trend,
		drift:     drift,
		incidents: []QualityIncident{incident},
		note:      "1 条失败规则与 1 条警告规则；质量分由 6 条规则结果加权计算。",
	}
}

func demoCustomerQualitySeed(now time.Time, product DataProduct) demoQualitySeed {
	owner := "沈悦（客户数据域负责人）"
	rules := []QualityRule{
		demoQualityRule("customer-id-uniqueness", "customer", "customer_id 唯一性", QualityDimensionUniqueness,
			"COUNT(*) - COUNT(DISTINCT customer_id) = 0", owner, true, qualityColumnScope("customer_id"), "每 6 小时",
			qualityThresholdValue(QualityCompareLTE, 0, "行"), "customer_360 · 客户主键"),
		demoQualityRule("customer-ltv-non-negative", "customer", "lifetime_value 非负", QualityDimensionValidity,
			"SUM(CASE WHEN lifetime_value < 0 THEN 1 ELSE 0 END) / COUNT(*) <= 0.001", owner, true,
			qualitySubsetScope("lifetime_value IS NOT NULL", "lifetime_value"), "每小时",
			qualityThresholdValue(QualityCompareLTE, 0.001, "比例"), "customer_360 · 生命周期价值"),
		demoQualityRule("customer-last-seen-freshness", "customer", "last_seen_at 新鲜度", QualityDimensionTimeliness,
			"MAX(CURRENT_TIMESTAMP - last_seen_at) <= 86400 秒", owner, true, qualityTableScope(), "每 6 小时",
			qualityThresholdValue(QualityCompareLTE, 86400, "秒"), "customer_360 · 最近活跃时间"),
	}
	executed := demoTime(now, -35*time.Minute)
	window := "最近 24 小时 · 演示窗口"
	redaction := "脱敏边界：customer_id 仅保留后 3 位，金额与日期以脱敏占位符表达；不包含真实姓名、手机号或标签明细。"
	samples := demoQualitySamples(
		[]string{"customer_id", "membership_tier", "lifetime_value", "last_seen_at"},
		[][]string{
			{"****011", "gold", "负数（已脱敏）", "2026-**-**"},
			{"****012", "silver", "负数（已脱敏）", "2026-**-**"},
		},
		redaction, "脱敏演示样本 · 仅用于说明负值记录结构。", "lifetime_value 非负",
	)
	ratio := 0.0012
	results := []QualityCheckResult{
		demoQualityResult(rules[0], QualityResultPass, floatPtr(0), floatPtr(0), executed, 1810, window, 84260000, 0, floatPtr(0), demoQualityEmptySamples("规则通过，没有失败样本"), 0, nil, "客户主键无重复。"),
		demoQualityResult(rules[1], QualityResultWarn, &ratio, floatPtr(0.001), executed, 1420, window, 84260000, 101112, &ratio, samples, 2, nil, "负 LTV 比例 0.12% 高于 0.1% 警告阈值；连续 2 个窗口警告，尚未达到失败条件。"),
		demoQualityResult(rules[2], QualityResultPass, floatPtr(38), floatPtr(86400), executed, 640, window, 84260000, 0, floatPtr(0), demoQualityEmptySamples("规则通过，没有失败样本"), 0, nil, "最近活跃时间 38 分钟前，低于 24 小时目标。"),
	}
	trend := demoQualityTrend(now, "最近 2 天 · 每 24 小时一个窗口", "仅 2 个可用窗口，少于基线所需的 5 个；样本不足，不做漂移结论。", []float64{66.7, 66.7}, 0, 1, 3, 0)
	drift := AssessQualityDrift(trend.Points, QualityMinBaselineSamples, QualityDriftThresholdPoints)
	incident := QualityIncident{
		ID:             "qi-customer-negative-ltv",
		AssetID:        "customer",
		Title:          "lifetime_value 出现负值",
		Severity:       QualityIncidentMedium,
		Owner:          owner,
		Status:         QualityIncidentMitigating,
		AckStatus:      QualityAckAcknowledged,
		AcknowledgedAt: demoTime(now, -46*time.Hour),
		AcknowledgedBy: "沈悦",
		DetectedAt:     demoTime(now, -48*time.Hour),
		ResolvedAt:     nil,
		Timeline: []QualityIncidentEvent{
			demoQualityIncidentEvent(QualityStageDetected, demoTime(now, -48*time.Hour), "质量调度器（演示）", "lifetime_value 非负规则进入警告状态，负值比例 0.12%。", true),
			demoQualityIncidentEvent(QualityStageAcknowledged, demoTime(now, -46*time.Hour), "沈悦", "Owner 已 Ack，并确认资产处于弃用迁移期。", true),
			demoQualityIncidentEvent(QualityStageMitigating, demoTime(now, -45*time.Hour), "沈悦", "已提交上游回填计划，等待 CRM 确认等级映射。", true),
			demoQualityIncidentEvent(QualityStageRecovered, nil, "", "尚未恢复。", false),
		},
		AffectedAssetIDs:     []string{"customer"},
		AffectedDataProducts: []DataProduct{product},
		RuleIDs:              []string{"customer-ltv-non-negative"},
		PipelineRunIDs:       []string{"run-customer-ltv-20261201-0200"},
		QueryIDs:             []string{},
		SchemaChangeIDs:      []string{"schema-customer-v12"},
		RootCause:            "上游 CRM 调整会员等级映射后出现负 LTV 记录（演示推断）。",
		FollowUps: []QualityFollowUp{{
			ID:       "fu-customer-ltv-backfill",
			Action:   "为 lifetime_value 增加下限校验并回填负值记录",
			Owner:    owner,
			Status:   QualityFollowUpOpen,
			Executed: false,
			Note:     "建议动作，本步骤未执行；资产已弃用，需先确认迁移计划。",
		}},
		Note:     "演示数据，已 Ack、处理中；未执行任何处理动作。",
		Evidence: demoQualityEvidence("质量事故 · customer_360 lifetime_value 负值 · 处理中演示记录"),
	}
	return demoQualitySeed{
		rules:     rules,
		results:   results,
		trend:     trend,
		drift:     drift,
		incidents: []QualityIncident{incident},
		note:      "仅 2 个趋势窗口，漂移状态为样本不足；质量分只代表已执行规则，不代表长期趋势。",
	}
}
