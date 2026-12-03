package control

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 步骤 17：部署版本、配置差异与回滚证据（路线图 5.3.3）。
//
// 本文件只处理部署域：定义版本、Git Commit、Artifact 摘要、环境与审批、
// 计划 / 已应用 / 已验证三状态、配置差异、定义文本差异、部署前后性能窗口的
// 相关性观察、回滚证据、配置漂移，以及只登记不执行的回滚申请。
//
// 五条不可破坏的边界（路线图 3.1、3.3、12.3）：
//  1. 全部数据都是内置演示数据：origin=demo、source=内置部署演示数据、
//     observedAt 为空、isEstimate=true。没有连接真实部署系统、镜像仓库或运行时采集器。
//  2. 定义、计划、已应用、已验证必须分开：已应用不等于已验证；未验证时固定展示
//     「已应用但未验证」，绝不允许把应用记录显示成验证结论（路线图 3.3）。
//  3. 性能退化只做相关性观察：部署前窗口与部署后窗口的 P95 / 吞吐 / 失败率对比
//     只说明时间窗口上的同向变化，不构成因果证明；样本不足时必须写样本不足。
//  4. 回滚属于高风险操作：回滚申请固定 requiresApproval=true、executed=false、
//     state=pending，接口只登记申请，绝不执行回滚、切换 Artifact 或回退配置。
//  5. 配置差异与漂移只允许出现密钥引用（ref:// / vault://），不得出现明文口令、
//     令牌、连接串密码或私钥。
//
// 四个接口全部按需返回，不进入 2 秒一次的 SSE 快照：
//
//	GET  /api/v1/pipelines/{id}/deployments?limit=1..50 → Collection[DeploymentSummary]
//	GET  /api/v1/deployments/{id}                       → Record[DeploymentDetail]
//	GET  /api/v1/pipelines/{id}/config-drift            → Record[ConfigDrift]
//	POST /api/v1/deployments/{id}/rollback-requests     → 201 Record[DeploymentRollbackRequest]

const (
	// DeploymentDemoSource 是部署演示域唯一允许的证据来源字符串。
	DeploymentDemoSource = "内置部署演示数据"
	// DeploymentPhaseSeparationNote 说明计划、已应用与已验证的严格分离。
	DeploymentPhaseSeparationNote = "计划、已应用与已验证必须分开登记：计划不等于已应用，已应用不等于已验证；任何未验证的部署都按「已应用但未验证」展示。"
	// DeploymentDefinitionNote 说明定义与执行、验证的关系。
	DeploymentDefinitionNote = "定义与 SQL 差异只说明控制面声明了什么，不代表远端已按该定义运行，也不代表结果已验证。"
	// DeploymentCorrelationNote 说明性能对比的因果边界。
	DeploymentCorrelationNote = "部署前后性能差异是同一链路在两个绝对时间窗口上的相关性观察，不是因果证明；同期流量变化、上游变更、资源争用与数据倾斜都可能造成同样变化。"
	// DeploymentCausalityNote 是性能影响卡片的固定声明。
	DeploymentCausalityNote = "相关性观测，非因果证明：要建立因果关系需要变更对照、回放实验或分阶段灰度证据。"
	// DeploymentSecretNote 说明配置差异中的密钥处理方式。
	DeploymentSecretNote = "配置差异只允许出现密钥引用（ref:// 或 vault://）与引用名，不得出现明文口令、令牌、连接串密码或私钥。"
	// DeploymentDriftSourceNote 说明实际运行值的来源。
	DeploymentDriftSourceNote = "实际运行值来源：内置部署演示数据（控制面内置的部署演示快照）；不是 Flink REST、JMX 或 podman stats 的实时采集。"
	// DeploymentRollbackBoundaryNote 说明回滚申请的执行边界。
	DeploymentRollbackBoundaryNote = "回滚属于高风险操作（路线图 12.3）：本页只登记待审批申请，绝不执行回滚、不切换 Artifact、不回退配置、不重启任务；响应头固定 X-LakeView-Execution: not-executed。"
	// DeploymentRollbackApprovalNote 说明审批与执行的关系。
	DeploymentRollbackApprovalNote = "回滚必须人工审批：申请登记（state=pending）不等于审批通过，审批通过也不等于回滚执行完成；执行结果需要独立证据。"
	// DeploymentRollbackPendingNote 是申请登记后的固定说明。
	DeploymentRollbackPendingNote = "当前未连接部署执行器：本次仅登记待审批回滚申请（state=pending、executed=false），未执行任何回滚动作。"
	// DeploymentRollbackRiskNote 说明影响范围的口径。
	DeploymentRollbackRiskNote = "回滚影响范围复用步骤 05 血缘影响分析；被权限遮罩的下游只计数、不展示名称，多跳与非表消费者需单独复核。"

	// DefaultDeploymentLimit 是部署列表默认返回条数。
	DefaultDeploymentLimit = 10
	// MinDeploymentLimit / MaxDeploymentLimit 是 API 允许的 limit 范围。
	MinDeploymentLimit = 1
	MaxDeploymentLimit = 50
	// DeploymentMaxReasonRunes 是回滚申请原因的最大字符数。
	DeploymentMaxReasonRunes = 500

	// DeploymentPerformanceMinSamples 是判定性能关联所需的最小窗口样本数。
	DeploymentPerformanceMinSamples = 12
	// DeploymentP95RegressionThresholdPercent 是 P95 上升的退化阈值（百分比）。
	DeploymentP95RegressionThresholdPercent = 20.0
	// DeploymentThroughputDropThresholdPercent 是吞吐下降的退化阈值（百分比）。
	DeploymentThroughputDropThresholdPercent = 15.0
	// DeploymentFailureRateRiseThresholdPoints 是失败率上升的退化阈值（百分点）。
	DeploymentFailureRateRiseThresholdPoints = 1.0
	// DeploymentPerformanceSamplingIntervalMinutes 是演示性能窗口的采样间隔。
	DeploymentPerformanceSamplingIntervalMinutes = 10
	// DeploymentPerformanceWindowHours 是演示性能窗口的固定长度（小时）。
	DeploymentPerformanceWindowHours = 24
)

// ---------------------------------------------------------------------------
// 枚举
// ---------------------------------------------------------------------------

// DeploymentEnvironment 是部署环境。
type DeploymentEnvironment string

const (
	DeploymentEnvironmentProduction DeploymentEnvironment = "production"
	DeploymentEnvironmentStaging    DeploymentEnvironment = "staging"
)

// DeploymentEnvironments 按「生产 → 预发」列出全部环境。
func DeploymentEnvironments() []DeploymentEnvironment {
	return []DeploymentEnvironment{DeploymentEnvironmentProduction, DeploymentEnvironmentStaging}
}

// Valid 判断环境是否属于受支持枚举。
func (e DeploymentEnvironment) Valid() bool {
	for _, candidate := range DeploymentEnvironments() {
		if candidate == e {
			return true
		}
	}
	return false
}

// DeploymentEnvironmentLabel 返回环境中文标签；未知环境明确写「未知环境」。
func DeploymentEnvironmentLabel(environment DeploymentEnvironment) string {
	switch environment {
	case DeploymentEnvironmentProduction:
		return "生产"
	case DeploymentEnvironmentStaging:
		return "预发"
	default:
		return "未知环境"
	}
}

// DeploymentPhase 是部署阶段：计划、已应用、已验证。
type DeploymentPhase string

const (
	DeploymentPhasePlanned  DeploymentPhase = "planned"
	DeploymentPhaseApplied  DeploymentPhase = "applied"
	DeploymentPhaseVerified DeploymentPhase = "verified"
)

// DeploymentPhases 按发生顺序列出全部阶段。
func DeploymentPhases() []DeploymentPhase {
	return []DeploymentPhase{DeploymentPhasePlanned, DeploymentPhaseApplied, DeploymentPhaseVerified}
}

// Valid 判断阶段是否属于受支持枚举。
func (p DeploymentPhase) Valid() bool {
	for _, candidate := range DeploymentPhases() {
		if candidate == p {
			return true
		}
	}
	return false
}

// DeploymentPhaseLabel 返回阶段中文标签；未知阶段返回「未知阶段」。
func DeploymentPhaseLabel(phase DeploymentPhase) string {
	switch phase {
	case DeploymentPhasePlanned:
		return "计划"
	case DeploymentPhaseApplied:
		return "已应用"
	case DeploymentPhaseVerified:
		return "已验证"
	default:
		return "未知阶段"
	}
}

// DeploymentPhaseState 是单个阶段的状态值。
// pending 表示尚未进行；not-collected 表示应发生但没有证据；completed 才表示该阶段证据已登记。
type DeploymentPhaseState string

const (
	DeploymentPhaseStateCompleted    DeploymentPhaseState = "completed"
	DeploymentPhaseStatePending      DeploymentPhaseState = "pending"
	DeploymentPhaseStateNotCollected DeploymentPhaseState = "not-collected"
)

// DeploymentPhaseStates 列出全部阶段状态。
func DeploymentPhaseStates() []DeploymentPhaseState {
	return []DeploymentPhaseState{DeploymentPhaseStateCompleted, DeploymentPhaseStatePending, DeploymentPhaseStateNotCollected}
}

// Valid 判断阶段状态是否属于受支持枚举。
func (s DeploymentPhaseState) Valid() bool {
	for _, candidate := range DeploymentPhaseStates() {
		if candidate == s {
			return true
		}
	}
	return false
}

// DeploymentPhaseStateLabel 返回阶段状态中文标签。
func DeploymentPhaseStateLabel(state DeploymentPhaseState) string {
	switch state {
	case DeploymentPhaseStateCompleted:
		return "已完成"
	case DeploymentPhaseStatePending:
		return "未开始"
	case DeploymentPhaseStateNotCollected:
		return "未采集"
	default:
		return "未知状态"
	}
}

// ConfigCategory 是配置差异的字段分类。
type ConfigCategory string

const (
	ConfigCategoryParallelism ConfigCategory = "parallelism"
	ConfigCategoryCheckpoint  ConfigCategory = "checkpoint"
	ConfigCategorySource      ConfigCategory = "source"
	ConfigCategoryAuth        ConfigCategory = "auth"
	ConfigCategorySink        ConfigCategory = "sink"
	ConfigCategoryResource    ConfigCategory = "resource"
)

// ConfigCategories 按展示顺序列出全部配置分类。
func ConfigCategories() []ConfigCategory {
	return []ConfigCategory{
		ConfigCategoryParallelism, ConfigCategoryCheckpoint, ConfigCategorySource,
		ConfigCategoryAuth, ConfigCategorySink, ConfigCategoryResource,
	}
}

// Valid 判断配置分类是否属于受支持枚举。
func (c ConfigCategory) Valid() bool {
	for _, candidate := range ConfigCategories() {
		if candidate == c {
			return true
		}
	}
	return false
}

// ConfigCategoryLabel 返回配置分类中文标签。
func ConfigCategoryLabel(category ConfigCategory) string {
	switch category {
	case ConfigCategoryParallelism:
		return "并行度"
	case ConfigCategoryCheckpoint:
		return "Checkpoint"
	case ConfigCategorySource:
		return "数据源连接"
	case ConfigCategoryAuth:
		return "认证引用"
	case ConfigCategorySink:
		return "Sink 配置"
	case ConfigCategoryResource:
		return "资源配置"
	default:
		return "未知分类"
	}
}

// ConfigChangeType 是配置变更类型。
type ConfigChangeType string

const (
	ConfigChangeAdded    ConfigChangeType = "added"
	ConfigChangeRemoved  ConfigChangeType = "removed"
	ConfigChangeModified ConfigChangeType = "modified"
)

// ConfigChangeTypes 按「新增 → 删除 → 修改」列出全部变更类型。
func ConfigChangeTypes() []ConfigChangeType {
	return []ConfigChangeType{ConfigChangeAdded, ConfigChangeRemoved, ConfigChangeModified}
}

// Valid 判断变更类型是否属于受支持枚举。
func (t ConfigChangeType) Valid() bool {
	for _, candidate := range ConfigChangeTypes() {
		if candidate == t {
			return true
		}
	}
	return false
}

// ConfigChangeTypeLabel 返回变更类型中文标签。
func ConfigChangeTypeLabel(changeType ConfigChangeType) string {
	switch changeType {
	case ConfigChangeAdded:
		return "新增"
	case ConfigChangeRemoved:
		return "删除"
	case ConfigChangeModified:
		return "修改"
	default:
		return "未知变更"
	}
}

// ConfigRiskLevel 是配置差异条目的风险等级。
type ConfigRiskLevel string

const (
	ConfigRiskNone   ConfigRiskLevel = "none"
	ConfigRiskLow    ConfigRiskLevel = "low"
	ConfigRiskMedium ConfigRiskLevel = "medium"
	ConfigRiskHigh   ConfigRiskLevel = "high"
)

// ConfigRiskLevels 按「无 → 低 → 中 → 高」列出全部风险等级。
func ConfigRiskLevels() []ConfigRiskLevel {
	return []ConfigRiskLevel{ConfigRiskNone, ConfigRiskLow, ConfigRiskMedium, ConfigRiskHigh}
}

// Valid 判断风险等级是否属于受支持枚举。
func (l ConfigRiskLevel) Valid() bool {
	for _, candidate := range ConfigRiskLevels() {
		if candidate == l {
			return true
		}
	}
	return false
}

// ConfigRiskLevelLabel 返回风险等级中文标签。
func ConfigRiskLevelLabel(level ConfigRiskLevel) string {
	switch level {
	case ConfigRiskNone:
		return "无风险"
	case ConfigRiskLow:
		return "低风险"
	case ConfigRiskMedium:
		return "中风险"
	case ConfigRiskHigh:
		return "高风险"
	default:
		return "未知风险"
	}
}

// ConfigRiskRank 返回风险等级的排序权重，用于计算最高风险。
func ConfigRiskRank(level ConfigRiskLevel) int {
	switch level {
	case ConfigRiskHigh:
		return 3
	case ConfigRiskMedium:
		return 2
	case ConfigRiskLow:
		return 1
	default:
		return 0
	}
}

// DefinitionChangeKind 是定义文本差异的行类型。
type DefinitionChangeKind string

const (
	DefinitionLineAdded   DefinitionChangeKind = "added"
	DefinitionLineRemoved DefinitionChangeKind = "removed"
	DefinitionLineContext DefinitionChangeKind = "context"
)

// DefinitionChangeKinds 列出全部行类型。
func DefinitionChangeKinds() []DefinitionChangeKind {
	return []DefinitionChangeKind{DefinitionLineAdded, DefinitionLineRemoved, DefinitionLineContext}
}

// Valid 判断行类型是否属于受支持枚举。
func (k DefinitionChangeKind) Valid() bool {
	for _, candidate := range DefinitionChangeKinds() {
		if candidate == k {
			return true
		}
	}
	return false
}

// DefinitionChangeKindLabel 返回行类型中文标签。
func DefinitionChangeKindLabel(kind DefinitionChangeKind) string {
	switch kind {
	case DefinitionLineAdded:
		return "新增"
	case DefinitionLineRemoved:
		return "删除"
	case DefinitionLineContext:
		return "未变更"
	default:
		return "未知行"
	}
}

// PerformanceVerdict 是部署前后性能对比的判定。
type PerformanceVerdict string

const (
	PerformanceAssociated          PerformanceVerdict = "associated"
	PerformanceNotAssociated       PerformanceVerdict = "not-associated"
	PerformanceInsufficientSamples PerformanceVerdict = "insufficient-samples"
)

// PerformanceVerdicts 按「关联 → 不关联 → 样本不足」列出全部判定。
func PerformanceVerdicts() []PerformanceVerdict {
	return []PerformanceVerdict{PerformanceAssociated, PerformanceNotAssociated, PerformanceInsufficientSamples}
}

// Valid 判断判定是否属于受支持枚举。
func (v PerformanceVerdict) Valid() bool {
	for _, candidate := range PerformanceVerdicts() {
		if candidate == v {
			return true
		}
	}
	return false
}

// PerformanceVerdictLabel 返回判定中文标签。
func PerformanceVerdictLabel(verdict PerformanceVerdict) string {
	switch verdict {
	case PerformanceAssociated:
		return "关联（时间窗口观察）"
	case PerformanceNotAssociated:
		return "未观察到关联"
	case PerformanceInsufficientSamples:
		return "样本不足"
	default:
		return "未知判定"
	}
}

// RollbackResult 是一次回滚记录的结果。
type RollbackResult string

const (
	RollbackResultSucceeded   RollbackResult = "succeeded"
	RollbackResultFailed      RollbackResult = "failed"
	RollbackResultNotExecuted RollbackResult = "not-executed"
)

// RollbackResults 按结果列出全部取值。
func RollbackResults() []RollbackResult {
	return []RollbackResult{RollbackResultSucceeded, RollbackResultFailed, RollbackResultNotExecuted}
}

// Valid 判断回滚结果是否属于受支持枚举。
func (r RollbackResult) Valid() bool {
	for _, candidate := range RollbackResults() {
		if candidate == r {
			return true
		}
	}
	return false
}

// RollbackResultLabel 返回回滚结果中文标签。
func RollbackResultLabel(result RollbackResult) string {
	switch result {
	case RollbackResultSucceeded:
		return "回滚成功"
	case RollbackResultFailed:
		return "回滚失败"
	case RollbackResultNotExecuted:
		return "未执行"
	default:
		return "未知结果"
	}
}

// DeploymentRollbackRequestState 是回滚申请状态；本步骤只会产生 pending。
type DeploymentRollbackRequestState string

const (
	DeploymentRollbackRequestPending DeploymentRollbackRequestState = "pending"
)

// Valid 判断申请状态是否属于受支持枚举。
func (s DeploymentRollbackRequestState) Valid() bool {
	return s == DeploymentRollbackRequestPending
}

// DriftState 是配置漂移的三种状态：一致、已漂移、未采集。
// 未采集不能被当成一致：没有实际运行值就无法判断是否漂移。
type DriftState string

const (
	DriftMatches      DriftState = "matches"
	DriftDrifted      DriftState = "drifted"
	DriftNotCollected DriftState = "not-collected"
)

// DriftStates 按「一致 → 漂移 → 未采集」列出全部状态。
func DriftStates() []DriftState {
	return []DriftState{DriftMatches, DriftDrifted, DriftNotCollected}
}

// Valid 判断漂移状态是否属于受支持枚举。
func (s DriftState) Valid() bool {
	for _, candidate := range DriftStates() {
		if candidate == s {
			return true
		}
	}
	return false
}

// DriftStateLabel 返回漂移状态中文标签。
func DriftStateLabel(state DriftState) string {
	switch state {
	case DriftMatches:
		return "一致"
	case DriftDrifted:
		return "已漂移"
	case DriftNotCollected:
		return "未采集"
	default:
		return "未知状态"
	}
}

// ---------------------------------------------------------------------------
// 部署域模型
// ---------------------------------------------------------------------------

// DeploymentPhaseRecord 是单个部署阶段的状态值、时间与证据。
// planned / applied / verified 三个阶段各有一条，互不覆盖。
type DeploymentPhaseRecord struct {
	Phase      DeploymentPhase      `json:"phase"`
	PhaseLabel string               `json:"phaseLabel"`
	State      DeploymentPhaseState `json:"state"`
	StateLabel string               `json:"stateLabel"`
	At         *time.Time           `json:"at"`
	By         string               `json:"by,omitempty"`
	Note       string               `json:"note"`
	Evidence   EvidenceMeta         `json:"evidence"`
}

// DeploymentStatus 用三个独立阶段表达部署进度。
// Stage 只是“最高已完成阶段”的派生展示值，不能替代三阶段本身；
// AppliedNotVerified 为 true 时前端必须展示「已应用但未验证」。
type DeploymentStatus struct {
	Planned            DeploymentPhaseRecord `json:"planned"`
	Applied            DeploymentPhaseRecord `json:"applied"`
	Verified           DeploymentPhaseRecord `json:"verified"`
	Stage              DeploymentPhase       `json:"stage"`
	StageLabel         string                `json:"stageLabel"`
	AppliedNotVerified bool                  `json:"appliedNotVerified"`
	Summary            string                `json:"summary"`
	Note               string                `json:"note"`
	Evidence           EvidenceMeta          `json:"evidence"`
}

// DeploymentArtifact 记录本次部署使用的镜像与摘要。
type DeploymentArtifact struct {
	Image           string       `json:"image"`
	Digest          string       `json:"digest"`
	Registry        string       `json:"registry"`
	BuiltAt         *time.Time   `json:"builtAt"`
	BuiltFromCommit string       `json:"builtFromCommit"`
	Evidence        EvidenceMeta `json:"evidence"`
}

// ConfigDiffItem 是一条配置差异。
// Sensitive=true 时 Before / After 只能是密钥引用，SecretReference 记录引用名。
type ConfigDiffItem struct {
	Field           string           `json:"field"`
	Label           string           `json:"label"`
	Category        ConfigCategory   `json:"category"`
	CategoryLabel   string           `json:"categoryLabel"`
	ChangeType      ConfigChangeType `json:"changeType"`
	ChangeTypeLabel string           `json:"changeTypeLabel"`
	Before          string           `json:"before"`
	After           string           `json:"after"`
	Sensitive       bool             `json:"sensitive"`
	SecretReference string           `json:"secretReference,omitempty"`
	Risk            ConfigRiskLevel  `json:"risk"`
	RiskLabel       string           `json:"riskLabel"`
	RiskNote        string           `json:"riskNote"`
	Evidence        EvidenceMeta     `json:"evidence"`
}

// ConfigDiff 是前后配置对比。
type ConfigDiff struct {
	State              DataState        `json:"state"`
	Reason             string           `json:"reason,omitempty"`
	FromVersion        string           `json:"fromVersion"`
	ToVersion          string           `json:"toVersion"`
	Items              []ConfigDiffItem `json:"items"`
	ChangedCount       int              `json:"changedCount"`
	RiskCount          int              `json:"riskCount"`
	HighestRisk        ConfigRiskLevel  `json:"highestRisk"`
	HighestRiskLabel   string           `json:"highestRiskLabel"`
	SecretHandlingNote string           `json:"secretHandlingNote"`
	Evidence           EvidenceMeta     `json:"evidence"`
}

// DefinitionDiffLine 是定义文本 diff 的一行。
type DefinitionDiffLine struct {
	Kind             DefinitionChangeKind `json:"kind"`
	KindLabel        string               `json:"kindLabel"`
	BeforeLineNumber *int                 `json:"beforeLineNumber"`
	AfterLineNumber  *int                 `json:"afterLineNumber"`
	Before           string               `json:"before"`
	After            string               `json:"after"`
	Summary          string               `json:"summary"`
}

// DefinitionDiff 是 SQL / 定义文本的前后差异。
type DefinitionDiff struct {
	State        DataState            `json:"state"`
	Reason       string               `json:"reason,omitempty"`
	FromVersion  string               `json:"fromVersion"`
	ToVersion    string               `json:"toVersion"`
	BeforeText   string               `json:"beforeText"`
	AfterText    string               `json:"afterText"`
	Lines        []DefinitionDiffLine `json:"lines"`
	AddedLines   int                  `json:"addedLines"`
	RemovedLines int                  `json:"removedLines"`
	ChangedLines int                  `json:"changedLines"`
	Summary      string               `json:"summary"`
	Note         string               `json:"note"`
	Evidence     EvidenceMeta         `json:"evidence"`
}

// DeploymentPerformanceWindow 是一个性能观察窗口。
// 绝对起止时间与样本数必须写明；窗口内没有采集到指标时指标为 null。
type DeploymentPerformanceWindow struct {
	Label                   string       `json:"label"`
	LabelText               string       `json:"labelText"`
	From                    *time.Time   `json:"from"`
	To                      *time.Time   `json:"to"`
	DurationMinutes         int          `json:"durationMinutes"`
	SampleCount             int          `json:"sampleCount"`
	SamplingIntervalMinutes int          `json:"samplingIntervalMinutes"`
	P95LatencyMs            *float64     `json:"p95LatencyMs"`
	ThroughputPerSecond     *float64     `json:"throughputPerSecond"`
	FailureRatePercent      *float64     `json:"failureRatePercent"`
	Window                  string       `json:"window"`
	Evidence                EvidenceMeta `json:"evidence"`
}

// PerformanceImpact 是部署前后性能对比与关联判定。
// 它只表达相关性观察；CausalityNote 必须在界面上展示。
type PerformanceImpact struct {
	State                          DataState                   `json:"state"`
	Reason                         string                      `json:"reason,omitempty"`
	Verdict                        PerformanceVerdict          `json:"verdict"`
	VerdictLabel                   string                      `json:"verdictLabel"`
	Before                         DeploymentPerformanceWindow `json:"before"`
	After                          DeploymentPerformanceWindow `json:"after"`
	P95ChangePercent               *float64                    `json:"p95ChangePercent"`
	ThroughputChangePercent        *float64                    `json:"throughputChangePercent"`
	FailureRateChangePoints        *float64                    `json:"failureRateChangePoints"`
	MinSamplesPerWindow            int                         `json:"minSamplesPerWindow"`
	P95RegressionThresholdPercent  float64                     `json:"p95RegressionThresholdPercent"`
	ThroughputDropThresholdPercent float64                     `json:"throughputDropThresholdPercent"`
	FailureRateRiseThresholdPoints float64                     `json:"failureRateRiseThresholdPoints"`
	AssociationNote                string                      `json:"associationNote"`
	CausalityNote                  string                      `json:"causalityNote"`
	Evidence                       EvidenceMeta                `json:"evidence"`
}

// RollbackTarget 是一个候选回滚目标版本。
type RollbackTarget struct {
	DeploymentID   string     `json:"deploymentId"`
	Version        string     `json:"version"`
	GitCommitShort string     `json:"gitCommitShort"`
	ArtifactImage  string     `json:"artifactImage"`
	ArtifactDigest string     `json:"artifactDigest"`
	DeployedAt     *time.Time `json:"deployedAt"`
	Verified       bool       `json:"verified"`
	Eligible       bool       `json:"eligible"`
	Reason         string     `json:"reason"`
}

// RollbackHistoryEntry 是一次历史回滚记录（成功 / 失败 / 未执行）。
type RollbackHistoryEntry struct {
	RollbackID       string         `json:"rollbackId"`
	Result           RollbackResult `json:"result"`
	ResultLabel      string         `json:"resultLabel"`
	RequestedAt      *time.Time     `json:"requestedAt"`
	CompletedAt      *time.Time     `json:"completedAt"`
	FromVersion      string         `json:"fromVersion"`
	ToVersion        string         `json:"toVersion"`
	FromDeploymentID string         `json:"fromDeploymentId"`
	ToDeploymentID   string         `json:"toDeploymentId"`
	Operator         string         `json:"operator"`
	Approver         string         `json:"approver"`
	FailureReason    string         `json:"failureReason,omitempty"`
	Note             string         `json:"note"`
	Evidence         EvidenceMeta   `json:"evidence"`
}

// RollbackImpact 是回滚的影响范围；下游数量复用步骤 05 血缘影响分析。
type RollbackImpact struct {
	State                DataState    `json:"state"`
	Reason               string       `json:"reason,omitempty"`
	TargetAssetID        string       `json:"targetAssetId"`
	TargetAssetName      string       `json:"targetAssetName"`
	DownstreamCount      int          `json:"downstreamCount"`
	VisibleConsumerCount int          `json:"visibleConsumerCount"`
	MaskedConsumerCount  int          `json:"maskedConsumerCount"`
	MaxDistance          int          `json:"maxDistance"`
	ConsumerNames        []string     `json:"consumerNames"`
	ImpactNote           string       `json:"impactNote"`
	Evidence             EvidenceMeta `json:"evidence"`
}

// RollbackState 是当前部署的回滚证据。
// RequiresApproval 恒为 true；Eligible=false 的目标会给出不可回滚原因。
type RollbackState struct {
	State              DataState              `json:"state"`
	Reason             string                 `json:"reason,omitempty"`
	Rollbackable       bool                   `json:"rollbackable"`
	RollbackableReason string                 `json:"rollbackableReason"`
	RequiresApproval   bool                   `json:"requiresApproval"`
	ApprovalNote       string                 `json:"approvalNote"`
	Targets            []RollbackTarget       `json:"targets"`
	RecommendedTarget  *RollbackTarget        `json:"recommendedTarget"`
	LastRollback       *RollbackHistoryEntry  `json:"lastRollback,omitempty"`
	History            []RollbackHistoryEntry `json:"history"`
	Impact             RollbackImpact         `json:"impact"`
	ExecutionBoundary  string                 `json:"executionBoundary"`
	Note               string                 `json:"note"`
	Evidence           EvidenceMeta           `json:"evidence"`
}

// ConfigDriftItem 是一项控制面定义值与实际运行值的对比。
type ConfigDriftItem struct {
	Field         string         `json:"field"`
	Label         string         `json:"label"`
	Category      ConfigCategory `json:"category"`
	CategoryLabel string         `json:"categoryLabel"`
	DefinedValue  string         `json:"definedValue"`
	ActualValue   string         `json:"actualValue"`
	State         DriftState     `json:"state"`
	StateLabel    string         `json:"stateLabel"`
	Note          string         `json:"note"`
	Source        string         `json:"source"`
	Evidence      EvidenceMeta   `json:"evidence"`
}

// ConfigDrift 是配置漂移比对结果。
type ConfigDrift struct {
	State             DataState             `json:"state"`
	Reason            string                `json:"reason,omitempty"`
	PipelineID        string                `json:"pipelineId"`
	DeploymentID      string                `json:"deploymentId"`
	Version           string                `json:"version"`
	Environment       DeploymentEnvironment `json:"environment"`
	Items             []ConfigDriftItem     `json:"items"`
	MatchedCount      int                   `json:"matchedCount"`
	DriftedCount      int                   `json:"driftedCount"`
	NotCollectedCount int                   `json:"notCollectedCount"`
	DriftDetected     bool                  `json:"driftDetected"`
	Summary           string                `json:"summary"`
	ActualSourceNote  string                `json:"actualSourceNote"`
	Note              string                `json:"note"`
	Evidence          EvidenceMeta          `json:"evidence"`
}

// DeploymentSchemaChange 是部署与步骤 04 Schema 变更申请的关联。
// 变更 ID 直接复用 internal/control/schema.go 的演示变更申请，避免两处枚举漂移。
type DeploymentSchemaChange struct {
	State              DataState           `json:"state"`
	Reason             string              `json:"reason,omitempty"`
	ChangeRequestID    string              `json:"changeRequestId"`
	ChangeRequestTitle string              `json:"changeRequestTitle"`
	AssetID            string              `json:"assetId"`
	AssetName          string              `json:"assetName"`
	Status             ChangeRequestStatus `json:"status"`
	StatusLabel        string              `json:"statusLabel"`
	Note               string              `json:"note"`
	Evidence           EvidenceMeta        `json:"evidence"`
}

// DeploymentSummary 是部署列表行。
type DeploymentSummary struct {
	ID                      string                `json:"id"`
	PipelineID              string                `json:"pipelineId"`
	PipelineName            string                `json:"pipelineName"`
	AssetID                 string                `json:"assetId"`
	Version                 string                `json:"version"`
	GitCommit               string                `json:"gitCommit"`
	GitCommitShort          string                `json:"gitCommitShort"`
	ArtifactImage           string                `json:"artifactImage"`
	ArtifactDigest          string                `json:"artifactDigest"`
	Environment             DeploymentEnvironment `json:"environment"`
	EnvironmentLabel        string                `json:"environmentLabel"`
	DeployedBy              string                `json:"deployedBy"`
	DeployedAt              *time.Time            `json:"deployedAt"`
	Approver                string                `json:"approver"`
	ApprovedAt              *time.Time            `json:"approvedAt"`
	ChangeTicket            string                `json:"changeTicket,omitempty"`
	Status                  DeploymentStatus      `json:"status"`
	DriftState              DriftState            `json:"driftState"`
	DriftLabel              string                `json:"driftLabel"`
	DriftDetected           bool                  `json:"driftDetected"`
	ConfigChangedCount      int                   `json:"configChangedCount"`
	DefinitionChangedLines  int                   `json:"definitionChangedLines"`
	PerformanceVerdict      PerformanceVerdict    `json:"performanceVerdict"`
	PerformanceVerdictLabel string                `json:"performanceVerdictLabel"`
	Rollbackable            bool                  `json:"rollbackable"`
	SchemaChangeCount       int                   `json:"schemaChangeCount"`
	Note                    string                `json:"note"`
	Evidence                EvidenceMeta          `json:"evidence"`
}

// DeploymentDetail 是 GET /api/v1/deployments/{id} 的载荷。
type DeploymentDetail struct {
	Deployment        DeploymentSummary        `json:"deployment"`
	Artifact          DeploymentArtifact       `json:"artifact"`
	ConfigDiff        ConfigDiff               `json:"configDiff"`
	DefinitionDiff    DefinitionDiff           `json:"definitionDiff"`
	PerformanceImpact PerformanceImpact        `json:"performanceImpact"`
	Rollback          RollbackState            `json:"rollback"`
	Drift             ConfigDrift              `json:"drift"`
	SchemaChanges     []DeploymentSchemaChange `json:"schemaChanges"`
	SeparationNote    string                   `json:"separationNote"`
	Note              string                   `json:"note"`
	Evidence          EvidenceMeta             `json:"evidence"`
}

// Deployment 是完整部署域模型（服务端内部）；接口按列表 / 详情拆分返回。
type Deployment struct {
	ID                string
	PipelineID        string
	PipelineName      string
	AssetID           string
	Version           string
	GitCommit         string
	Artifact          DeploymentArtifact
	Environment       DeploymentEnvironment
	DeployedBy        string
	DeployedAt        *time.Time
	Approver          string
	ApprovedAt        *time.Time
	ChangeTicket      string
	Status            DeploymentStatus
	ConfigDiff        ConfigDiff
	DefinitionDiff    DefinitionDiff
	PerformanceImpact PerformanceImpact
	Rollback          RollbackState
	Drift             ConfigDrift
	SchemaChanges     []DeploymentSchemaChange
	Note              string
	Evidence          EvidenceMeta
}

// DeploymentRollbackRequestInput 是 POST /api/v1/deployments/{id}/rollback-requests 的请求体。
// 不包含 requiresApproval / executed / state：这些字段由服务端固定，
// 客户端提交会因未知字段被拒绝（decodeJSON 使用 DisallowUnknownFields）。
type DeploymentRollbackRequestInput struct {
	TargetDeploymentID string `json:"targetDeploymentId"`
	Reason             string `json:"reason"`
}

// DeploymentRollbackRequest 是被登记下来的待审批回滚申请。
// 本步骤只会返回 requiresApproval=true、executed=false、state=pending 的记录。
type DeploymentRollbackRequest struct {
	RequestID          string                         `json:"requestId"`
	DeploymentID       string                         `json:"deploymentId"`
	PipelineID         string                         `json:"pipelineId"`
	PipelineName       string                         `json:"pipelineName"`
	CurrentVersion     string                         `json:"currentVersion"`
	TargetDeploymentID string                         `json:"targetDeploymentId"`
	TargetVersion      string                         `json:"targetVersion"`
	Reason             string                         `json:"reason,omitempty"`
	RequestedAt        time.Time                      `json:"requestedAt"`
	RequiresApproval   bool                           `json:"requiresApproval"`
	Executed           bool                           `json:"executed"`
	State              DeploymentRollbackRequestState `json:"state"`
	Impact             RollbackImpact                 `json:"impact"`
	RiskNotes          []string                       `json:"riskNotes"`
	Note               string                         `json:"note"`
	Evidence           EvidenceMeta                   `json:"evidence"`
}

// ---------------------------------------------------------------------------
// 错误与查询参数
// ---------------------------------------------------------------------------

var (
	// ErrDeploymentPipelineUnknown 表示链路不在当前部署演示域中（handler 映射为 404）。
	ErrDeploymentPipelineUnknown = errors.New("链路不在当前部署演示数据中")
	// ErrDeploymentUnknown 表示部署不在当前部署演示域中（handler 映射为 404）。
	ErrDeploymentUnknown = errors.New("部署不在当前部署演示数据中")
	// ErrDeploymentQueryInvalid 表示 limit 等查询参数非法（handler 映射为 400）。
	ErrDeploymentQueryInvalid = errors.New("部署查询参数无效")
	// ErrDeploymentRequestInvalid 表示回滚申请参数非法（handler 映射为 400）。
	ErrDeploymentRequestInvalid = errors.New("回滚申请参数无效")
)

// ParseDeploymentLimit 解析部署列表 limit（1..50，默认 10）。
func ParseDeploymentLimit(raw string) (int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return DefaultDeploymentLimit, nil
	}
	limit, err := strconv.Atoi(trimmed)
	if err != nil || limit < MinDeploymentLimit || limit > MaxDeploymentLimit {
		return 0, fmt.Errorf("limit 必须是 %d 到 %d 之间的整数，收到 %q：%w", MinDeploymentLimit, MaxDeploymentLimit, raw, ErrDeploymentQueryInvalid)
	}
	return limit, nil
}

// ---------------------------------------------------------------------------
// 内部域
// ---------------------------------------------------------------------------

type deploymentDomain struct {
	pipelineOrder    []string
	byPipeline       map[string][]*Deployment
	byID             map[string]*Deployment
	rollbackRequests []DeploymentRollbackRequest
	rollbackSeq      int
}

// ---------------------------------------------------------------------------
// 证据
// ---------------------------------------------------------------------------

// demoDeploymentEvidence 构造部署域统一证据：来源固定为内置部署演示数据，
// 没有真实观测时间，全部标记为估算，并写明保留范围。
func demoDeploymentEvidence(window string) EvidenceMeta {
	return DemoEvidence(
		DeploymentDemoSource,
		window,
		WithRetention("仅在内置演示环境有效 · 未连接真实部署系统与镜像仓库"),
	)
}

// ---------------------------------------------------------------------------
// 状态派生（纯函数）
// ---------------------------------------------------------------------------

// NewDeploymentStatus 由三个独立阶段派生展示状态。
// 它只读取阶段证据，不会把「已应用」升级成「已验证」：
// applied.completed=true 且 verified 未完成时，AppliedNotVerified 固定为 true。
func NewDeploymentStatus(planned, applied, verified DeploymentPhaseRecord, evidence EvidenceMeta) DeploymentStatus {
	normalize := func(record DeploymentPhaseRecord) DeploymentPhaseRecord {
		record.PhaseLabel = DeploymentPhaseLabel(record.Phase)
		record.StateLabel = DeploymentPhaseStateLabel(record.State)
		return record
	}
	planned, applied, verified = normalize(planned), normalize(applied), normalize(verified)
	status := DeploymentStatus{
		Planned:  planned,
		Applied:  applied,
		Verified: verified,
	}
	switch {
	case verified.State == DeploymentPhaseStateCompleted:
		status.Stage = DeploymentPhaseVerified
	case applied.State == DeploymentPhaseStateCompleted:
		status.Stage = DeploymentPhaseApplied
	default:
		status.Stage = DeploymentPhasePlanned
	}
	status.StageLabel = DeploymentPhaseLabel(status.Stage)
	status.AppliedNotVerified = applied.State == DeploymentPhaseStateCompleted && verified.State != DeploymentPhaseStateCompleted
	switch {
	case status.AppliedNotVerified:
		status.Summary = "已应用但未验证：部署已应用，但部署后验证证据未采集，不能展示为已验证"
		status.Note = "已应用不等于已验证。完成部署后验证并登记证据前，该部署固定按「已应用但未验证」展示。"
	case status.Stage == DeploymentPhaseVerified:
		status.Summary = "已验证：计划、已应用与部署后验证证据均已登记"
		status.Note = "已验证只代表本次部署的验证项通过，不代表长期运行与业务口径持续正确。"
	default:
		status.Summary = "计划中：部署计划已登记，尚未应用"
		status.Note = "计划不等于已应用；在应用证据登记前不得展示为已应用或已验证。"
	}
	// 阶段顺序不一致时（有应用记录但缺少计划记录）按未验证处理，绝不显示为已验证。
	if applied.State == DeploymentPhaseStateCompleted && planned.State != DeploymentPhaseStateCompleted {
		status.AppliedNotVerified = true
		status.Summary = "已应用但没有计划记录：阶段顺序不完整，按「已应用但未验证」展示"
		status.Note = "缺少计划阶段证据：即使验证记录存在，也不会展示为完整三阶段。"
	}
	status.Evidence = evidence
	return status
}

// ---------------------------------------------------------------------------
// 定义文本差异（纯函数）
// ---------------------------------------------------------------------------

// BuildDefinitionDiff 计算前后定义文本的逐行差异。
// before 为空表示没有可比较的前一版本（首次部署或前版本未采集），此时返回 not-collected，
// 但 AfterText 仍然返回真实的本次定义文本。
func BuildDefinitionDiff(fromVersion, toVersion, before, after string, evidence EvidenceMeta) DefinitionDiff {
	diff := DefinitionDiff{
		FromVersion: fromVersion,
		ToVersion:   toVersion,
		BeforeText:  before,
		AfterText:   after,
		Lines:       []DefinitionDiffLine{},
		Note:        DeploymentDefinitionNote,
		Evidence:    evidence,
	}
	if strings.TrimSpace(after) == "" {
		diff.State = DataStateNotCollected
		diff.Reason = "未采集本次部署的定义文本：无法展示前后定义差异。"
		diff.Summary = "定义文本未采集"
		return diff
	}
	if strings.TrimSpace(before) == "" {
		diff.State = DataStateNotCollected
		diff.Reason = "没有可比较的前一版本定义（首次部署或前版本定义未采集）；下方只展示本次部署的定义文本。"
		diff.Summary = "无前版本定义可比较"
		return diff
	}
	diff.State = DataStateCollected
	diff.Lines = diffDefinitionLines(before, after)
	for _, line := range diff.Lines {
		switch line.Kind {
		case DefinitionLineAdded:
			diff.AddedLines++
		case DefinitionLineRemoved:
			diff.RemovedLines++
		}
	}
	diff.ChangedLines = diff.AddedLines + diff.RemovedLines
	if diff.ChangedLines == 0 {
		diff.Summary = "与上一版本相比没有定义变化（逐行比对 0 行变更）"
	} else {
		diff.Summary = fmt.Sprintf("相对 %s 变更 %d 行：新增 %d 行、删除 %d 行", fromVersion, diff.ChangedLines, diff.AddedLines, diff.RemovedLines)
	}
	return diff
}

// diffDefinitionLines 用最长公共子序列对齐前后文本，输出带行号的逐行差异。
func diffDefinitionLines(before, after string) []DefinitionDiffLine {
	beforeLines := splitDefinitionText(before)
	afterLines := splitDefinitionText(after)
	n, m := len(beforeLines), len(afterLines)
	table := make([][]int, n+1)
	for index := range table {
		table[index] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if beforeLines[i] == afterLines[j] {
				table[i][j] = table[i+1][j+1] + 1
				continue
			}
			if table[i+1][j] >= table[i][j+1] {
				table[i][j] = table[i+1][j]
			} else {
				table[i][j] = table[i][j+1]
			}
		}
	}
	lines := make([]DefinitionDiffLine, 0, n+m)
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case beforeLines[i] == afterLines[j]:
			beforeNumber, afterNumber := i+1, j+1
			lines = append(lines, DefinitionDiffLine{
				Kind:             DefinitionLineContext,
				KindLabel:        DefinitionChangeKindLabel(DefinitionLineContext),
				BeforeLineNumber: &beforeNumber,
				AfterLineNumber:  &afterNumber,
				Before:           beforeLines[i],
				After:            afterLines[j],
				Summary:          "未变更",
			})
			i++
			j++
		case table[i+1][j] >= table[i][j+1]:
			beforeNumber := i + 1
			lines = append(lines, DefinitionDiffLine{
				Kind:             DefinitionLineRemoved,
				KindLabel:        DefinitionChangeKindLabel(DefinitionLineRemoved),
				BeforeLineNumber: &beforeNumber,
				Before:           beforeLines[i],
				Summary:          fmt.Sprintf("第 %d 行删除：%s", beforeNumber, strings.TrimSpace(beforeLines[i])),
			})
			i++
		default:
			afterNumber := j + 1
			lines = append(lines, DefinitionDiffLine{
				Kind:            DefinitionLineAdded,
				KindLabel:       DefinitionChangeKindLabel(DefinitionLineAdded),
				AfterLineNumber: &afterNumber,
				After:           afterLines[j],
				Summary:         fmt.Sprintf("第 %d 行新增：%s", afterNumber, strings.TrimSpace(afterLines[j])),
			})
			j++
		}
	}
	for ; i < n; i++ {
		beforeNumber := i + 1
		lines = append(lines, DefinitionDiffLine{
			Kind:             DefinitionLineRemoved,
			KindLabel:        DefinitionChangeKindLabel(DefinitionLineRemoved),
			BeforeLineNumber: &beforeNumber,
			Before:           beforeLines[i],
			Summary:          fmt.Sprintf("第 %d 行删除：%s", beforeNumber, strings.TrimSpace(beforeLines[i])),
		})
	}
	for ; j < m; j++ {
		afterNumber := j + 1
		lines = append(lines, DefinitionDiffLine{
			Kind:            DefinitionLineAdded,
			KindLabel:       DefinitionChangeKindLabel(DefinitionLineAdded),
			AfterLineNumber: &afterNumber,
			After:           afterLines[j],
			Summary:         fmt.Sprintf("第 %d 行新增：%s", afterNumber, strings.TrimSpace(afterLines[j])),
		})
	}
	return lines
}

func splitDefinitionText(text string) []string {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	if strings.TrimSpace(normalized) == "" {
		return []string{}
	}
	return strings.Split(normalized, "\n")
}

// ---------------------------------------------------------------------------
// 性能关联判定（纯函数）
// ---------------------------------------------------------------------------

// deploymentPercentChange 返回 after 相对 before 的变化百分比；任一侧缺失时返回 nil。
func deploymentPercentChange(before, after *float64) *float64 {
	if before == nil || after == nil || *before == 0 {
		return nil
	}
	value := (*after - *before) / *before * 100
	return &value
}

// deploymentFailureRateChangePoints 返回失败率变化（百分点）；任一侧缺失时返回 nil。
func deploymentFailureRateChangePoints(before, after *float64) *float64 {
	if before == nil || after == nil {
		return nil
	}
	value := *after - *before
	return &value
}

// performanceVerdictFor 按固定阈值判定两个窗口的关联结论。
// 样本不足优先于任何结论：样本数低于下限时一律返回 insufficient-samples。
func performanceVerdictFor(before, after DeploymentPerformanceWindow) PerformanceVerdict {
	if before.SampleCount < DeploymentPerformanceMinSamples || after.SampleCount < DeploymentPerformanceMinSamples {
		return PerformanceInsufficientSamples
	}
	if before.P95LatencyMs == nil || after.P95LatencyMs == nil {
		return PerformanceInsufficientSamples
	}
	p95Change := deploymentPercentChange(before.P95LatencyMs, after.P95LatencyMs)
	if p95Change != nil && *p95Change >= DeploymentP95RegressionThresholdPercent {
		return PerformanceAssociated
	}
	throughputChange := deploymentPercentChange(before.ThroughputPerSecond, after.ThroughputPerSecond)
	if throughputChange != nil && *throughputChange <= -DeploymentThroughputDropThresholdPercent {
		return PerformanceAssociated
	}
	failurePoints := deploymentFailureRateChangePoints(before.FailureRatePercent, after.FailureRatePercent)
	if failurePoints != nil && *failurePoints >= DeploymentFailureRateRiseThresholdPoints {
		return PerformanceAssociated
	}
	return PerformanceNotAssociated
}

// buildPerformanceImpact 由两个窗口构造性能影响卡；它只计算相关性观察结论。
func buildPerformanceImpact(before, after DeploymentPerformanceWindow, evidence EvidenceMeta) PerformanceImpact {
	impact := PerformanceImpact{
		State:                          DataStateCollected,
		Before:                         before,
		After:                          after,
		P95ChangePercent:               deploymentPercentChange(before.P95LatencyMs, after.P95LatencyMs),
		ThroughputChangePercent:        deploymentPercentChange(before.ThroughputPerSecond, after.ThroughputPerSecond),
		FailureRateChangePoints:        deploymentFailureRateChangePoints(before.FailureRatePercent, after.FailureRatePercent),
		MinSamplesPerWindow:            DeploymentPerformanceMinSamples,
		P95RegressionThresholdPercent:  DeploymentP95RegressionThresholdPercent,
		ThroughputDropThresholdPercent: DeploymentThroughputDropThresholdPercent,
		FailureRateRiseThresholdPoints: DeploymentFailureRateRiseThresholdPoints,
		AssociationNote: fmt.Sprintf(
			"关联判定规则（演示）：两个窗口样本数均 ≥ %d；部署后 P95 上升 ≥ %.0f%%、吞吐下降 ≥ %.0f%% 或失败率上升 ≥ %.1f 个百分点时标记为 associated，否则为 not-associated；样本不足时只给 insufficient-samples。",
			DeploymentPerformanceMinSamples,
			DeploymentP95RegressionThresholdPercent,
			DeploymentThroughputDropThresholdPercent,
			DeploymentFailureRateRiseThresholdPoints,
		),
		CausalityNote: DeploymentCausalityNote,
		Evidence:      evidence,
	}
	impact.Verdict = performanceVerdictFor(before, after)
	impact.VerdictLabel = PerformanceVerdictLabel(impact.Verdict)
	if before.SampleCount == 0 && after.SampleCount == 0 {
		impact.State = DataStateNotCollected
		impact.Reason = "两个窗口都没有采集到性能样本：无法做部署前后对比。"
	}
	switch impact.Verdict {
	case PerformanceInsufficientSamples:
		impact.Reason = fmt.Sprintf(
			"样本不足：部署前 %d 个样本、部署后 %d 个样本，低于最低要求 %d 个；少量样本不能作为退化或关联结论。",
			before.SampleCount, after.SampleCount, DeploymentPerformanceMinSamples,
		)
	case PerformanceAssociated:
		impact.Reason = "部署后窗口出现退化信号（P95 上升 / 吞吐下降 / 失败率上升中至少一项达到阈值）；这是时间窗口上的相关性观察，需要独立验证。"
	default:
		impact.Reason = "两个窗口样本充足，且没有达到退化阈值：未观察到部署与性能变化的关联。"
	}
	return impact
}

// ---------------------------------------------------------------------------
// 校验
// ---------------------------------------------------------------------------

// ValidateDeployment 校验部署域不变式：三状态分离、配置差异无明文密钥、
// 定义差异行数一致、性能判定合法、回滚证据与漂移状态合法。
// 该函数供演示数据构造后的测试与新增演示数据复用。
func ValidateDeployment(deployment Deployment) error {
	if strings.TrimSpace(deployment.ID) == "" || strings.TrimSpace(deployment.PipelineID) == "" {
		return errors.New("部署缺少 ID 或 pipelineId")
	}
	if strings.TrimSpace(deployment.Version) == "" || strings.TrimSpace(deployment.GitCommit) == "" || len(strings.TrimSpace(deployment.GitCommit)) < 7 {
		return fmt.Errorf("部署 %q 缺少版本或 Git Commit", deployment.ID)
	}
	if len(strings.TrimSpace(deployment.GitCommit)) < 40 {
		return fmt.Errorf("部署 %q 的 Git Commit 长度不足 40：%q", deployment.ID, deployment.GitCommit)
	}
	if !deployment.Environment.Valid() {
		return fmt.Errorf("部署 %q 的环境 %q 非法", deployment.ID, deployment.Environment)
	}
	if strings.TrimSpace(deployment.DeployedBy) == "" && deployment.Status.Applied.State == DeploymentPhaseStateCompleted {
		return fmt.Errorf("部署 %q 已应用但没有部署人", deployment.ID)
	}
	if strings.TrimSpace(deployment.Approver) == "" {
		return fmt.Errorf("部署 %q 必须写明审批人", deployment.ID)
	}
	if deployment.Status.Applied.State == DeploymentPhaseStateCompleted && deployment.DeployedAt == nil {
		return fmt.Errorf("部署 %q 已应用但没有部署时间", deployment.ID)
	}
	if err := validateDeploymentStatus(deployment.ID, deployment.Status); err != nil {
		return err
	}
	if err := validateConfigDiff(deployment.ID, deployment.ConfigDiff); err != nil {
		return err
	}
	if err := validateDefinitionDiff(deployment.ID, deployment.DefinitionDiff); err != nil {
		return err
	}
	if err := validatePerformanceImpact(deployment.ID, deployment.PerformanceImpact); err != nil {
		return err
	}
	if err := validateRollbackState(deployment.ID, deployment.Rollback); err != nil {
		return err
	}
	if err := validateConfigDrift(deployment.ID, deployment.Drift); err != nil {
		return err
	}
	return nil
}

func validateDeploymentStatus(id string, status DeploymentStatus) error {
	if !status.Stage.Valid() || !status.Planned.State.Valid() || !status.Applied.State.Valid() || !status.Verified.State.Valid() {
		return fmt.Errorf("部署 %q 的三状态枚举非法：%+v", id, status)
	}
	if status.Planned.Phase != DeploymentPhasePlanned || status.Applied.Phase != DeploymentPhaseApplied || status.Verified.Phase != DeploymentPhaseVerified {
		return fmt.Errorf("部署 %q 的阶段记录顺序错位", id)
	}
	if status.Verified.State == DeploymentPhaseStateCompleted && status.Applied.State != DeploymentPhaseStateCompleted {
		return fmt.Errorf("部署 %q 未应用却标记为已验证", id)
	}
	if status.Applied.State == DeploymentPhaseStateCompleted && status.Planned.State != DeploymentPhaseStateCompleted {
		return fmt.Errorf("部署 %q 已应用却缺少计划阶段证据", id)
	}
	if status.Applied.State == DeploymentPhaseStateCompleted && status.Applied.At == nil {
		return fmt.Errorf("部署 %q 的已应用阶段缺少时间", id)
	}
	if status.Verified.State == DeploymentPhaseStateCompleted && status.Verified.At == nil {
		return fmt.Errorf("部署 %q 的已验证阶段缺少时间", id)
	}
	if status.AppliedNotVerified && status.Stage == DeploymentPhaseVerified {
		return fmt.Errorf("部署 %q 同时标记为已应用未验证与已验证", id)
	}
	if strings.TrimSpace(status.Summary) == "" || strings.TrimSpace(status.Note) == "" {
		return fmt.Errorf("部署 %q 的状态缺少说明", id)
	}
	return nil
}

// deploymentValueHasPlaintextSecret 判断配置值里是否出现疑似明文密钥。
// 只允许 ref:// 或 vault:// 引用；出现 password=/token=/BEGIN PRIVATE KEY 等一律拒绝。
func deploymentValueHasPlaintextSecret(value string) bool {
	lower := strings.ToLower(strings.TrimSpace(value))
	if lower == "" {
		return false
	}
	for _, marker := range []string{"password=", "passwd=", "secret=", "token=", "api_key=", "apikey=", "private key", "-----begin", "akia", "bearer "} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// deploymentValueIsSecretReference 判断配置值是否只是受支持的密钥引用。
func deploymentValueIsSecretReference(value string) bool {
	lower := strings.ToLower(strings.TrimSpace(value))
	return strings.HasPrefix(lower, "ref://") || strings.HasPrefix(lower, "vault://") || strings.HasPrefix(lower, "secretref://")
}

func validateConfigDiff(id string, diff ConfigDiff) error {
	if !diff.State.Valid() {
		return fmt.Errorf("部署 %q 的配置差异状态 %q 非法", id, diff.State)
	}
	if diff.State != DataStateCollected && diff.State != DataStateNotCollected {
		return fmt.Errorf("部署 %q 的配置差异状态必须是 collected 或 not-collected，得到 %q", id, diff.State)
	}
	if !diff.HighestRisk.Valid() {
		return fmt.Errorf("部署 %q 的配置差异最高风险 %q 非法", id, diff.HighestRisk)
	}
	if strings.TrimSpace(diff.SecretHandlingNote) == "" {
		return fmt.Errorf("部署 %q 的配置差异必须说明密钥处理方式", id)
	}
	for _, item := range diff.Items {
		if strings.TrimSpace(item.Field) == "" || strings.TrimSpace(item.Label) == "" {
			return fmt.Errorf("部署 %q 存在缺少字段路径或标签的配置差异", id)
		}
		if !item.Category.Valid() || !item.ChangeType.Valid() || !item.Risk.Valid() {
			return fmt.Errorf("部署 %q 的配置差异条目 %q 枚举非法", id, item.Field)
		}
		if item.ChangeType == ConfigChangeAdded && strings.TrimSpace(item.Before) != "" {
			return fmt.Errorf("部署 %q 的配置差异条目 %q 是新增但带有前值", id, item.Field)
		}
		if item.ChangeType == ConfigChangeRemoved && strings.TrimSpace(item.After) != "" {
			return fmt.Errorf("部署 %q 的配置差异条目 %q 是删除但带有后值", id, item.Field)
		}
		if strings.TrimSpace(item.RiskNote) == "" {
			return fmt.Errorf("部署 %q 的配置差异条目 %q 缺少风险说明", id, item.Field)
		}
		if deploymentValueHasPlaintextSecret(item.Before) || deploymentValueHasPlaintextSecret(item.After) {
			return fmt.Errorf("部署 %q 的配置差异条目 %q 出现疑似明文密钥", id, item.Field)
		}
		if item.Sensitive {
			if strings.TrimSpace(item.SecretReference) == "" {
				return fmt.Errorf("部署 %q 的敏感配置条目 %q 缺少密钥引用名", id, item.Field)
			}
			if strings.TrimSpace(item.Before) != "" && !deploymentValueIsSecretReference(item.Before) {
				return fmt.Errorf("部署 %q 的敏感配置条目 %q 前值不是密钥引用", id, item.Field)
			}
			if strings.TrimSpace(item.After) != "" && !deploymentValueIsSecretReference(item.After) {
				return fmt.Errorf("部署 %q 的敏感配置条目 %q 后值不是密钥引用", id, item.Field)
			}
		}
	}
	return nil
}

func validateDefinitionDiff(id string, diff DefinitionDiff) error {
	if !diff.State.Valid() {
		return fmt.Errorf("部署 %q 的定义差异状态 %q 非法", id, diff.State)
	}
	if diff.AddedLines < 0 || diff.RemovedLines < 0 || diff.ChangedLines < 0 {
		return fmt.Errorf("部署 %q 的定义差异行数不能为负", id)
	}
	if diff.ChangedLines != diff.AddedLines+diff.RemovedLines {
		return fmt.Errorf("部署 %q 的定义差异 changedLines=%d 与 added+removed=%d 不一致", id, diff.ChangedLines, diff.AddedLines+diff.RemovedLines)
	}
	if diff.State == DataStateCollected && strings.TrimSpace(diff.AfterText) == "" {
		return fmt.Errorf("部署 %q 已采集定义差异但缺少后值文本", id)
	}
	for _, line := range diff.Lines {
		if !line.Kind.Valid() {
			return fmt.Errorf("部署 %q 的定义差异行类型 %q 非法", id, line.Kind)
		}
	}
	return nil
}

func validatePerformanceImpact(id string, impact PerformanceImpact) error {
	if !impact.State.Valid() {
		return fmt.Errorf("部署 %q 的性能影响状态 %q 非法", id, impact.State)
	}
	if !impact.Verdict.Valid() {
		return fmt.Errorf("部署 %q 的性能判定 %q 非法", id, impact.Verdict)
	}
	if strings.TrimSpace(impact.CausalityNote) == "" || !strings.Contains(impact.CausalityNote, "非因果") {
		return fmt.Errorf("部署 %q 的性能影响必须声明非因果", id)
	}
	for _, window := range []DeploymentPerformanceWindow{impact.Before, impact.After} {
		if window.SampleCount < 0 {
			return fmt.Errorf("部署 %q 的性能窗口样本数不能为负", id)
		}
		if (window.From == nil) != (window.To == nil) {
			return fmt.Errorf("部署 %q 的性能窗口起止时间必须成对出现", id)
		}
		if window.From != nil && window.To != nil && window.To.Before(*window.From) {
			return fmt.Errorf("部署 %q 的性能窗口起止时间倒置", id)
		}
		if window.SampleCount > 0 && (window.From == nil || window.To == nil) {
			return fmt.Errorf("部署 %q 的性能窗口有样本却没有绝对起止时间", id)
		}
	}
	if impact.Verdict == PerformanceInsufficientSamples && strings.TrimSpace(impact.Reason) == "" {
		return fmt.Errorf("部署 %q 的性能判定是样本不足但没有给出原因", id)
	}
	if impact.Verdict == PerformanceAssociated && impact.State != DataStateCollected {
		return fmt.Errorf("部署 %q 未采集性能数据却给出关联判定", id)
	}
	return nil
}

func validateRollbackState(id string, rollback RollbackState) error {
	if !rollback.State.Valid() {
		return fmt.Errorf("部署 %q 的回滚状态 %q 非法", id, rollback.State)
	}
	if !rollback.RequiresApproval {
		return fmt.Errorf("部署 %q 的回滚必须要求审批", id)
	}
	if strings.TrimSpace(rollback.ApprovalNote) == "" || strings.TrimSpace(rollback.ExecutionBoundary) == "" {
		return fmt.Errorf("部署 %q 的回滚缺少审批说明或执行边界", id)
	}
	for _, target := range rollback.Targets {
		if strings.TrimSpace(target.DeploymentID) == "" || strings.TrimSpace(target.Version) == "" {
			return fmt.Errorf("部署 %q 的回滚目标缺少 deploymentId 或 version", id)
		}
		if target.Eligible && !target.Verified {
			return fmt.Errorf("部署 %q 的回滚目标 %q 未验证却被标记为可回滚", id, target.DeploymentID)
		}
		if target.Eligible && strings.TrimSpace(target.ArtifactDigest) == "" {
			return fmt.Errorf("部署 %q 的回滚目标 %q 缺少 Artifact 摘要", id, target.DeploymentID)
		}
		if !target.Eligible && strings.TrimSpace(target.Reason) == "" {
			return fmt.Errorf("部署 %q 的不可回滚目标 %q 缺少原因", id, target.DeploymentID)
		}
	}
	if rollback.Rollbackable && rollback.RecommendedTarget == nil {
		return fmt.Errorf("部署 %q 标记为可回滚但没有推荐目标", id)
	}
	if !rollback.Rollbackable && rollback.RecommendedTarget != nil {
		return fmt.Errorf("部署 %q 标记为不可回滚却给出推荐目标", id)
	}
	for _, entry := range rollback.History {
		if !entry.Result.Valid() {
			return fmt.Errorf("部署 %q 的回滚历史结果 %q 非法", id, entry.Result)
		}
		if entry.Result == RollbackResultFailed && strings.TrimSpace(entry.FailureReason) == "" {
			return fmt.Errorf("部署 %q 的失败回滚记录缺少失败原因", id)
		}
	}
	if !rollback.Impact.State.Valid() {
		return fmt.Errorf("部署 %q 的回滚影响状态 %q 非法", id, rollback.Impact.State)
	}
	return nil
}

func validateConfigDrift(id string, drift ConfigDrift) error {
	if !drift.State.Valid() {
		return fmt.Errorf("部署 %q 的漂移状态 %q 非法", id, drift.State)
	}
	for _, item := range drift.Items {
		if !item.State.Valid() {
			return fmt.Errorf("部署 %q 的漂移条目 %q 状态 %q 非法", id, item.Field, item.State)
		}
		if item.State == DriftDrifted && (strings.TrimSpace(item.DefinedValue) == "" || strings.TrimSpace(item.ActualValue) == "") {
			return fmt.Errorf("部署 %q 的漂移条目 %q 缺少定义值或实际值", id, item.Field)
		}
		if strings.TrimSpace(item.Source) == "" {
			return fmt.Errorf("部署 %q 的漂移条目 %q 缺少来源说明", id, item.Field)
		}
	}
	if strings.TrimSpace(drift.ActualSourceNote) == "" {
		return fmt.Errorf("部署 %q 的漂移缺少实际运行值来源说明", id)
	}
	if drift.DriftedCount != countDriftItems(drift.Items, DriftDrifted) || drift.MatchedCount != countDriftItems(drift.Items, DriftMatches) || drift.NotCollectedCount != countDriftItems(drift.Items, DriftNotCollected) {
		return fmt.Errorf("部署 %q 的漂移计数与条目不一致", id)
	}
	if drift.DriftDetected != (drift.DriftedCount > 0) {
		return fmt.Errorf("部署 %q 的漂移标记与漂移计数不一致", id)
	}
	return nil
}

func countDriftItems(items []ConfigDriftItem, state DriftState) int {
	count := 0
	for _, item := range items {
		if item.State == state {
			count++
		}
	}
	return count
}

// ---------------------------------------------------------------------------
// 克隆
// ---------------------------------------------------------------------------

func cloneDeploymentStatus(in DeploymentStatus) DeploymentStatus {
	out := in
	out.Planned = cloneDeploymentPhaseRecord(in.Planned)
	out.Applied = cloneDeploymentPhaseRecord(in.Applied)
	out.Verified = cloneDeploymentPhaseRecord(in.Verified)
	return out
}

func cloneDeploymentPhaseRecord(in DeploymentPhaseRecord) DeploymentPhaseRecord {
	out := in
	out.At = cloneTimePtr(in.At)
	return out
}

func cloneDeploymentArtifact(in DeploymentArtifact) DeploymentArtifact {
	out := in
	out.BuiltAt = cloneTimePtr(in.BuiltAt)
	return out
}

func cloneConfigDiff(in ConfigDiff) ConfigDiff {
	out := in
	out.Items = make([]ConfigDiffItem, len(in.Items))
	copy(out.Items, in.Items)
	return out
}

func cloneDefinitionDiff(in DefinitionDiff) DefinitionDiff {
	out := in
	out.Lines = make([]DefinitionDiffLine, len(in.Lines))
	for index, line := range in.Lines {
		cloned := line
		if line.BeforeLineNumber != nil {
			value := *line.BeforeLineNumber
			cloned.BeforeLineNumber = &value
		}
		if line.AfterLineNumber != nil {
			value := *line.AfterLineNumber
			cloned.AfterLineNumber = &value
		}
		out.Lines[index] = cloned
	}
	return out
}

func cloneDeploymentPerformanceWindow(in DeploymentPerformanceWindow) DeploymentPerformanceWindow {
	out := in
	out.From = cloneTimePtr(in.From)
	out.To = cloneTimePtr(in.To)
	out.P95LatencyMs = cloneFloatPointer(in.P95LatencyMs)
	out.ThroughputPerSecond = cloneFloatPointer(in.ThroughputPerSecond)
	out.FailureRatePercent = cloneFloatPointer(in.FailureRatePercent)
	return out
}

func clonePerformanceImpact(in PerformanceImpact) PerformanceImpact {
	out := in
	out.Before = cloneDeploymentPerformanceWindow(in.Before)
	out.After = cloneDeploymentPerformanceWindow(in.After)
	out.P95ChangePercent = cloneFloatPointer(in.P95ChangePercent)
	out.ThroughputChangePercent = cloneFloatPointer(in.ThroughputChangePercent)
	out.FailureRateChangePoints = cloneFloatPointer(in.FailureRateChangePoints)
	return out
}

func cloneRollbackTarget(in RollbackTarget) RollbackTarget {
	out := in
	out.DeployedAt = cloneTimePtr(in.DeployedAt)
	return out
}

func cloneRollbackHistoryEntry(in RollbackHistoryEntry) RollbackHistoryEntry {
	out := in
	out.RequestedAt = cloneTimePtr(in.RequestedAt)
	out.CompletedAt = cloneTimePtr(in.CompletedAt)
	return out
}

func cloneRollbackImpact(in RollbackImpact) RollbackImpact {
	out := in
	out.ConsumerNames = append([]string{}, in.ConsumerNames...)
	return out
}

func cloneRollbackState(in RollbackState) RollbackState {
	out := in
	out.Targets = make([]RollbackTarget, len(in.Targets))
	for index, target := range in.Targets {
		out.Targets[index] = cloneRollbackTarget(target)
	}
	out.History = make([]RollbackHistoryEntry, len(in.History))
	for index, entry := range in.History {
		out.History[index] = cloneRollbackHistoryEntry(entry)
	}
	if in.RecommendedTarget != nil {
		target := cloneRollbackTarget(*in.RecommendedTarget)
		out.RecommendedTarget = &target
	}
	if in.LastRollback != nil {
		entry := cloneRollbackHistoryEntry(*in.LastRollback)
		out.LastRollback = &entry
	}
	out.Impact = cloneRollbackImpact(in.Impact)
	return out
}

func cloneConfigDrift(in ConfigDrift) ConfigDrift {
	out := in
	out.Items = make([]ConfigDriftItem, len(in.Items))
	copy(out.Items, in.Items)
	return out
}

func cloneDeploymentSchemaChanges(in []DeploymentSchemaChange) []DeploymentSchemaChange {
	return append([]DeploymentSchemaChange{}, in...)
}

// ---------------------------------------------------------------------------
// 摘要与详情
// ---------------------------------------------------------------------------

func (deployment *Deployment) summary() DeploymentSummary {
	return DeploymentSummary{
		ID:                      deployment.ID,
		PipelineID:              deployment.PipelineID,
		PipelineName:            deployment.PipelineName,
		AssetID:                 deployment.AssetID,
		Version:                 deployment.Version,
		GitCommit:               deployment.GitCommit,
		GitCommitShort:          shortGitCommit(deployment.GitCommit),
		ArtifactImage:           deployment.Artifact.Image,
		ArtifactDigest:          deployment.Artifact.Digest,
		Environment:             deployment.Environment,
		EnvironmentLabel:        DeploymentEnvironmentLabel(deployment.Environment),
		DeployedBy:              deployment.DeployedBy,
		DeployedAt:              cloneTimePtr(deployment.DeployedAt),
		Approver:                deployment.Approver,
		ApprovedAt:              cloneTimePtr(deployment.ApprovedAt),
		ChangeTicket:            deployment.ChangeTicket,
		Status:                  cloneDeploymentStatus(deployment.Status),
		DriftState:              deployment.driftStateForSummary(),
		DriftLabel:              deployment.driftSummaryLabel(),
		DriftDetected:           deployment.Drift.DriftDetected,
		ConfigChangedCount:      deployment.ConfigDiff.ChangedCount,
		DefinitionChangedLines:  deployment.DefinitionDiff.ChangedLines,
		PerformanceVerdict:      deployment.PerformanceImpact.Verdict,
		PerformanceVerdictLabel: PerformanceVerdictLabel(deployment.PerformanceImpact.Verdict),
		Rollbackable:            deployment.Rollback.Rollbackable,
		SchemaChangeCount:       collectedSchemaChangeCount(deployment.SchemaChanges),
		Note:                    deployment.Note,
		Evidence:                deployment.Evidence,
	}
}

// collectedSchemaChangeCount 统计真正关联成功的 Schema 变更数；未采集的关联不计入。
func collectedSchemaChangeCount(changes []DeploymentSchemaChange) int {
	count := 0
	for _, change := range changes {
		if change.State == DataStateCollected {
			count++
		}
	}
	return count
}

func (deployment *Deployment) driftSummaryLabel() string {
	if len(deployment.Drift.Items) == 0 {
		return DriftStateLabel(DriftNotCollected)
	}
	if deployment.Drift.DriftedCount > 0 {
		return fmt.Sprintf("漂移 %d 项", deployment.Drift.DriftedCount)
	}
	if deployment.Drift.NotCollectedCount > 0 {
		return fmt.Sprintf("未采集 %d 项", deployment.Drift.NotCollectedCount)
	}
	return fmt.Sprintf("一致 %d 项", deployment.Drift.MatchedCount)
}

func (deployment *Deployment) detail() DeploymentDetail {
	return DeploymentDetail{
		Deployment:        deployment.summary(),
		Artifact:          cloneDeploymentArtifact(deployment.Artifact),
		ConfigDiff:        cloneConfigDiff(deployment.ConfigDiff),
		DefinitionDiff:    cloneDefinitionDiff(deployment.DefinitionDiff),
		PerformanceImpact: clonePerformanceImpact(deployment.PerformanceImpact),
		Rollback:          cloneRollbackState(deployment.Rollback),
		Drift:             cloneConfigDrift(deployment.Drift),
		SchemaChanges:     cloneDeploymentSchemaChanges(deployment.SchemaChanges),
		SeparationNote:    DeploymentPhaseSeparationNote,
		Note:              deployment.Note,
		Evidence:          deployment.Evidence,
	}
}

// driftStateForSummary 把逐项漂移状态压缩成列表行状态：只要存在未采集项就不算「一致」。
func (deployment *Deployment) driftStateForSummary() DriftState {
	switch {
	case len(deployment.Drift.Items) == 0:
		return DriftNotCollected
	case deployment.Drift.DriftedCount > 0:
		return DriftDrifted
	case deployment.Drift.NotCollectedCount > 0:
		return DriftNotCollected
	default:
		return DriftMatches
	}
}

func shortGitCommit(commit string) string {
	trimmed := strings.TrimSpace(commit)
	if len(trimmed) <= 7 {
		return trimmed
	}
	return trimmed[:7]
}

// ---------------------------------------------------------------------------
// 演示数据 · 构造辅助
// ---------------------------------------------------------------------------

// demoDeploymentSeed 是演示部署的声明式描述；builder 负责派生证据、阶段与摘要。
type demoDeploymentSeed struct {
	ID              string
	PipelineID      string
	PipelineName    string
	AssetID         string
	Version         string
	PreviousVersion string
	GitCommit       string
	Image           string
	Digest          string
	Registry        string
	Environment     DeploymentEnvironment
	DeployedBy      string
	DeployedAgo     time.Duration
	Approver        string
	ApprovedBefore  time.Duration
	ChangeTicket    string
	// PlannedOnly=true 表示该演示记录只有计划阶段：尚未应用，也没有部署时间与验证证据。
	PlannedOnly      bool
	VerifiedAfter    *time.Duration
	VerifiedBy       string
	VerifiedNote     string
	PlanNote         string
	ApplyNote        string
	ConfigDiff       ConfigDiff
	DefinitionBefore string
	DefinitionAfter  string
	Performance      PerformanceImpact
	Rollback         RollbackState
	Drift            ConfigDrift
	SchemaChanges    []DeploymentSchemaChange
	Note             string
}

func buildDemoDeployment(seed demoDeploymentSeed, now time.Time) *Deployment {
	approvedAt := now.Add(-seed.DeployedAgo - seed.ApprovedBefore).UTC()
	plannedAt := approvedAt.Add(-time.Hour).UTC()
	if seed.PlannedOnly {
		plannedAt = now.Add(-seed.DeployedAgo).UTC()
	}
	planned := DeploymentPhaseRecord{
		Phase:    DeploymentPhasePlanned,
		State:    DeploymentPhaseStateCompleted,
		At:       &plannedAt,
		By:       seed.Approver,
		Note:     seed.PlanNote,
		Evidence: demoDeploymentEvidence(fmt.Sprintf("部署阶段 · %s · %s · 计划", seed.Version, seed.ID)),
	}
	applied := DeploymentPhaseRecord{
		Phase:    DeploymentPhaseApplied,
		State:    DeploymentPhaseStatePending,
		Note:     seed.ApplyNote,
		Evidence: demoDeploymentEvidence(fmt.Sprintf("部署阶段 · %s · %s · 未应用", seed.Version, seed.ID)),
	}
	var deployedAt *time.Time
	var approvedAtPtr *time.Time
	if !seed.PlannedOnly {
		appliedAt := now.Add(-seed.DeployedAgo).UTC()
		deployedAt = &appliedAt
		approvedAtPtr = &approvedAt
		applied.State = DeploymentPhaseStateCompleted
		applied.At = &appliedAt
		applied.By = seed.DeployedBy
		if applied.Note == "" {
			applied.Note = "部署已应用。"
		}
	}
	verified := DeploymentPhaseRecord{
		Phase:    DeploymentPhaseVerified,
		State:    DeploymentPhaseStatePending,
		Note:     seed.VerifiedNote,
		Evidence: demoDeploymentEvidence(fmt.Sprintf("部署阶段 · %s · %s · 已验证未采集", seed.Version, seed.ID)),
	}
	if seed.PlannedOnly {
		verified.Note = "部署尚未应用：没有验证证据。"
	}
	if verified.Note == "" {
		verified.Note = "部署后验证证据未采集：已应用但未验证。"
	}
	if seed.VerifiedAfter != nil && deployedAt != nil {
		verifiedAt := deployedAt.Add(*seed.VerifiedAfter).UTC()
		verified.State = DeploymentPhaseStateCompleted
		verified.At = &verifiedAt
		verified.By = seed.VerifiedBy
		if verified.Note == "" {
			verified.Note = "部署后验证证据已登记。"
		}
	}
	if seed.VerifiedAfter == nil && !seed.PlannedOnly {
		// 已应用但没有验证时间：明确标记为未采集，而不是 pending。
		verified.State = DeploymentPhaseStateNotCollected
	}
	status := NewDeploymentStatus(planned, applied, verified, demoDeploymentEvidence(fmt.Sprintf("部署状态 · %s · %s", seed.Version, seed.ID)))
	artifact := DeploymentArtifact{
		Image:           seed.Image,
		Digest:          seed.Digest,
		Registry:        seed.Registry,
		BuiltAt:         demoTime(now, -seed.DeployedAgo-time.Hour),
		BuiltFromCommit: seed.GitCommit,
		Evidence:        demoDeploymentEvidence(fmt.Sprintf("Artifact · %s · %s", seed.Version, seed.ID)),
	}
	definitionDiff := BuildDefinitionDiff(
		seed.PreviousVersion,
		seed.Version,
		seed.DefinitionBefore,
		seed.DefinitionAfter,
		demoDeploymentEvidence(fmt.Sprintf("定义差异 · %s → %s", seed.PreviousVersion, seed.Version)),
	)
	return &Deployment{
		ID:                seed.ID,
		PipelineID:        seed.PipelineID,
		PipelineName:      seed.PipelineName,
		AssetID:           seed.AssetID,
		Version:           seed.Version,
		GitCommit:         seed.GitCommit,
		Artifact:          artifact,
		Environment:       seed.Environment,
		DeployedBy:        seed.DeployedBy,
		DeployedAt:        deployedAt,
		Approver:          seed.Approver,
		ApprovedAt:        approvedAtPtr,
		ChangeTicket:      seed.ChangeTicket,
		Status:            status,
		ConfigDiff:        seed.ConfigDiff,
		DefinitionDiff:    definitionDiff,
		PerformanceImpact: seed.Performance,
		Rollback:          seed.Rollback,
		Drift:             seed.Drift,
		SchemaChanges:     cloneDeploymentSchemaChanges(seed.SchemaChanges),
		Note:              seed.Note,
		Evidence:          demoDeploymentEvidence(fmt.Sprintf("部署记录 · %s · %s", seed.PipelineName, seed.Version)),
	}
}

// demoConfigItem 构造一条配置差异；敏感条目必须传入密钥引用。
func demoConfigItem(field, label string, category ConfigCategory, changeType ConfigChangeType, before, after string, risk ConfigRiskLevel, riskNote string) ConfigDiffItem {
	return ConfigDiffItem{
		Field:           field,
		Label:           label,
		Category:        category,
		CategoryLabel:   ConfigCategoryLabel(category),
		ChangeType:      changeType,
		ChangeTypeLabel: ConfigChangeTypeLabel(changeType),
		Before:          before,
		After:           after,
		Risk:            risk,
		RiskLabel:       ConfigRiskLevelLabel(risk),
		RiskNote:        riskNote,
		Evidence:        demoDeploymentEvidence(fmt.Sprintf("配置差异 · %s", field)),
	}
}

// demoSensitiveConfigItem 构造一条只含密钥引用的敏感配置差异。
func demoSensitiveConfigItem(field, label string, changeType ConfigChangeType, beforeReference, afterReference, secretReference string, risk ConfigRiskLevel, riskNote string) ConfigDiffItem {
	item := demoConfigItem(field, label, ConfigCategoryAuth, changeType, beforeReference, afterReference, risk, riskNote)
	item.Sensitive = true
	item.SecretReference = secretReference
	return item
}

// buildConfigDiff 汇总配置差异条目并派生计数与最高风险。
func buildConfigDiff(fromVersion, toVersion string, items []ConfigDiffItem, evidence EvidenceMeta) ConfigDiff {
	diff := ConfigDiff{
		State:              DataStateCollected,
		FromVersion:        fromVersion,
		ToVersion:          toVersion,
		Items:              items,
		HighestRisk:        ConfigRiskNone,
		HighestRiskLabel:   ConfigRiskLevelLabel(ConfigRiskNone),
		SecretHandlingNote: DeploymentSecretNote,
		Evidence:           evidence,
	}
	for _, item := range items {
		diff.ChangedCount++
		if ConfigRiskRank(item.Risk) > 0 {
			diff.RiskCount++
		}
		if ConfigRiskRank(item.Risk) > ConfigRiskRank(diff.HighestRisk) {
			diff.HighestRisk = item.Risk
		}
	}
	diff.HighestRiskLabel = ConfigRiskLevelLabel(diff.HighestRisk)
	if len(items) == 0 {
		diff.State = DataStateCollected
		diff.Reason = "该部署相对上一版本没有配置变化。"
	}
	return diff
}

// demoPerformanceWindow 构造一个带绝对起止时间与样本数的性能窗口。
func demoPerformanceWindow(label, labelText string, from, to time.Time, samples int, p95, throughput, failureRate *float64) DeploymentPerformanceWindow {
	minutes := int(to.Sub(from).Minutes())
	return DeploymentPerformanceWindow{
		Label:                   label,
		LabelText:               labelText,
		From:                    &from,
		To:                      &to,
		DurationMinutes:         minutes,
		SampleCount:             samples,
		SamplingIntervalMinutes: DeploymentPerformanceSamplingIntervalMinutes,
		P95LatencyMs:            p95,
		ThroughputPerSecond:     throughput,
		FailureRatePercent:      failureRate,
		Window: fmt.Sprintf("%s · %s → %s · %d 个样本 · 采样间隔 %d 分钟",
			labelText, from.Format(time.RFC3339), to.Format(time.RFC3339), samples, DeploymentPerformanceSamplingIntervalMinutes),
		Evidence: demoDeploymentEvidence(fmt.Sprintf("性能窗口 · %s · %s → %s", labelText, from.Format(time.RFC3339), to.Format(time.RFC3339))),
	}
}

// demoPlannedPerformance 说明计划中部署没有性能窗口。
func demoPlannedPerformance(window string) PerformanceImpact {
	impact := demoHistoricalPerformance(window)
	impact.Reason = "该部署只有计划阶段：尚未应用，没有部署前后性能窗口。"
	return impact
}

// demoPlannedRollback 说明计划中部署不可回滚。
func demoPlannedRollback(window string) RollbackState {
	state := demoHistoricalRollback(window)
	state.Reason = "该部署只有计划阶段：尚未应用，没有可回滚的运行版本。"
	state.RollbackableReason = "计划中的部署不可回滚：只有在应用并完成部署后验证后，才能作为回滚目标。"
	return state
}

// demoPlannedDrift 说明计划中部署没有实际运行值可对比。
func demoPlannedDrift(pipelineID, deploymentID, version string, environment DeploymentEnvironment) ConfigDrift {
	drift := demoHistoricalDrift(pipelineID, deploymentID, version, environment)
	drift.Reason = "该部署只有计划阶段：尚未应用，没有实际运行值可对比。"
	return drift
}

// demoHistoricalPerformance 说明历史部署不重新计算性能窗口。
func demoHistoricalPerformance(window string) PerformanceImpact {
	return PerformanceImpact{
		State:        DataStateNotCollected,
		Reason:       "历史部署的部署前后性能窗口未归档：只对每个链路最近一次已应用部署计算前后窗口对比。",
		Verdict:      PerformanceInsufficientSamples,
		VerdictLabel: PerformanceVerdictLabel(PerformanceInsufficientSamples),
		Before: DeploymentPerformanceWindow{
			Label: "before", LabelText: "部署前窗口", Window: "未采集",
			Evidence: demoDeploymentEvidence("历史部署 · 部署前窗口未采集"),
		},
		After: DeploymentPerformanceWindow{
			Label: "after", LabelText: "部署后窗口", Window: "未采集",
			Evidence: demoDeploymentEvidence("历史部署 · 部署后窗口未采集"),
		},
		MinSamplesPerWindow:            DeploymentPerformanceMinSamples,
		P95RegressionThresholdPercent:  DeploymentP95RegressionThresholdPercent,
		ThroughputDropThresholdPercent: DeploymentThroughputDropThresholdPercent,
		FailureRateRiseThresholdPoints: DeploymentFailureRateRiseThresholdPoints,
		AssociationNote:                "历史部署不参与当前性能关联判定。",
		CausalityNote:                  DeploymentCausalityNote,
		Evidence:                       demoDeploymentEvidence(window),
	}
}

// demoHistoricalRollback 说明历史部署不再提供回滚入口。
func demoHistoricalRollback(window string) RollbackState {
	return RollbackState{
		State:              DataStateNotCollected,
		Reason:             "该部署已被后续部署取代：回滚目标与影响范围只对当前部署重新评估。",
		Rollbackable:       false,
		RollbackableReason: "历史部署不提供回滚入口。",
		RequiresApproval:   true,
		ApprovalNote:       DeploymentRollbackApprovalNote,
		Targets:            []RollbackTarget{},
		History:            []RollbackHistoryEntry{},
		Impact: RollbackImpact{
			State:         DataStateNotCollected,
			ConsumerNames: []string{},
			ImpactNote:    "历史部署的回滚影响未评估。",
			Evidence:      demoDeploymentEvidence("历史部署 · 回滚影响未采集"),
		},
		ExecutionBoundary: DeploymentRollbackBoundaryNote,
		Note:              "只有最新部署会重新计算回滚目标与影响范围。",
		Evidence:          demoDeploymentEvidence(window),
	}
}

// demoHistoricalDrift 说明历史部署不再比对配置漂移。
func demoHistoricalDrift(pipelineID, deploymentID, version string, environment DeploymentEnvironment) ConfigDrift {
	return ConfigDrift{
		State:            DataStateNotCollected,
		Reason:           "历史部署不再采集实际运行值：配置漂移只对当前已应用部署比对。",
		PipelineID:       pipelineID,
		DeploymentID:     deploymentID,
		Version:          version,
		Environment:      environment,
		Items:            []ConfigDriftItem{},
		Summary:          "实际运行值未采集：不能判定是否漂移",
		ActualSourceNote: DeploymentDriftSourceNote,
		Note:             "未采集不等于一致：没有实际运行值就无法判断漂移。",
		Evidence:         demoDeploymentEvidence(fmt.Sprintf("配置漂移 · %s · %s · 未采集", pipelineID, deploymentID)),
	}
}

// demoDriftItem 构造一条配置漂移比对项。
func demoDriftItem(field, label string, category ConfigCategory, defined, actual string, state DriftState, note string) ConfigDriftItem {
	return ConfigDriftItem{
		Field:         field,
		Label:         label,
		Category:      category,
		CategoryLabel: ConfigCategoryLabel(category),
		DefinedValue:  defined,
		ActualValue:   actual,
		State:         state,
		StateLabel:    DriftStateLabel(state),
		Note:          note,
		Source:        "内置部署演示数据 · 演示运行快照（非实时采集）",
		Evidence:      demoDeploymentEvidence(fmt.Sprintf("配置漂移 · %s", field)),
	}
}

// buildConfigDrift 汇总漂移条目并派生计数与摘要。
func buildConfigDrift(pipelineID, deploymentID, version string, environment DeploymentEnvironment, items []ConfigDriftItem, note string, evidence EvidenceMeta) ConfigDrift {
	drift := ConfigDrift{
		State:             DataStateCollected,
		PipelineID:        pipelineID,
		DeploymentID:      deploymentID,
		Version:           version,
		Environment:       environment,
		Items:             items,
		MatchedCount:      countDriftItems(items, DriftMatches),
		DriftedCount:      countDriftItems(items, DriftDrifted),
		NotCollectedCount: countDriftItems(items, DriftNotCollected),
		ActualSourceNote:  DeploymentDriftSourceNote,
		Note:              note,
		Evidence:          evidence,
	}
	drift.DriftDetected = drift.DriftedCount > 0
	switch {
	case drift.DriftedCount > 0:
		drift.Summary = fmt.Sprintf("发现 %d 项配置漂移：实际运行值与控制面定义不一致（一致 %d 项 · 未采集 %d 项）", drift.DriftedCount, drift.MatchedCount, drift.NotCollectedCount)
	case drift.MatchedCount == 0 && drift.NotCollectedCount > 0:
		drift.Summary = "实际运行值全部未采集：无法判定是否漂移"
	case drift.NotCollectedCount > 0:
		drift.Summary = fmt.Sprintf("已比对 %d 项一致；另有 %d 项未采集，不能判定为一致", drift.MatchedCount, drift.NotCollectedCount)
	default:
		drift.Summary = fmt.Sprintf("全部 %d 项一致", drift.MatchedCount)
	}
	if drift.State == DataStateCollected && len(items) == 0 {
		drift.Summary = "没有可对比的配置项：不能说明没有漂移"
	}
	return drift
}

// demoRollbackImpact 复用步骤 05 血缘影响分析推算下游资产数量。
// 目标资产不在演示血缘图中时返回 not-collected，不伪造 0 下游。
func demoRollbackImpact(index *lineageIndex, assetID, assetName string, window string) RollbackImpact {
	impact := RollbackImpact{
		State:           DataStateNotCollected,
		TargetAssetID:   assetID,
		TargetAssetName: assetName,
		ConsumerNames:   []string{},
		ImpactNote:      "未采集下游影响：无法从演示血缘图推算回滚影响范围。",
		Evidence:        demoDeploymentEvidence(window),
	}
	if index == nil {
		impact.Reason = "控制面没有加载演示血缘图。"
		return impact
	}
	analysis, err := index.impactFor(assetID, "")
	if err != nil {
		impact.Reason = fmt.Sprintf("资产 %q 不在当前演示血缘图中：无法推算回滚影响范围。", assetID)
		return impact
	}
	impact.State = DataStateCollected
	impact.DownstreamCount = analysis.ImpactedCount
	impact.VisibleConsumerCount = analysis.VisibleCount
	impact.MaskedConsumerCount = analysis.MaskedCount
	impact.MaxDistance = analysis.MaxDistance
	for _, consumer := range analysis.Consumers {
		if consumer.Masked || len(impact.ConsumerNames) >= 5 {
			continue
		}
		impact.ConsumerNames = append(impact.ConsumerNames, consumer.Name)
	}
	impact.ImpactNote = fmt.Sprintf(
		"影响范围复用步骤 05 血缘影响分析：%d 个下游消费者（可见 %d · 权限遮罩 %d），最远 %d 跳；非表消费者与多跳影响需单独复核。",
		impact.DownstreamCount, impact.VisibleConsumerCount, impact.MaskedConsumerCount, impact.MaxDistance,
	)
	return impact
}

// demoRollbackState 汇总回滚目标、历史与影响范围。
func demoRollbackState(targets []RollbackTarget, history []RollbackHistoryEntry, impact RollbackImpact, note, window string) RollbackState {
	sorted := make([]RollbackHistoryEntry, len(history))
	copy(sorted, history)
	sort.SliceStable(sorted, func(i, j int) bool {
		return deploymentHistoryTime(sorted[i]).After(deploymentHistoryTime(sorted[j]))
	})
	state := RollbackState{
		State:             DataStateCollected,
		RequiresApproval:  true,
		ApprovalNote:      DeploymentRollbackApprovalNote,
		Targets:           targets,
		History:           sorted,
		Impact:            impact,
		ExecutionBoundary: DeploymentRollbackBoundaryNote,
		Note:              note,
		Evidence:          demoDeploymentEvidence(window),
	}
	for _, target := range targets {
		if target.Eligible {
			candidate := target
			state.RecommendedTarget = &candidate
			break
		}
	}
	state.Rollbackable = state.RecommendedTarget != nil
	switch {
	case state.Rollbackable:
		state.RollbackableReason = fmt.Sprintf(
			"%s（%s）已完成部署后验证，且 Artifact 摘要可解析；人工审批通过后可作为回滚目标。",
			state.RecommendedTarget.Version, state.RecommendedTarget.DeploymentID,
		)
	case len(targets) > 0:
		state.RollbackableReason = fmt.Sprintf("存在 %d 个候选历史版本，但没有可用回滚目标：%s", len(targets), targets[0].Reason)
	default:
		state.RollbackableReason = "没有可回滚的历史部署：该部署是当前环境的首个版本。"
	}
	if len(sorted) > 0 {
		last := sorted[0]
		state.LastRollback = &last
	}
	return state
}

func deploymentHistoryTime(entry RollbackHistoryEntry) time.Time {
	if entry.CompletedAt != nil {
		return *entry.CompletedAt
	}
	if entry.RequestedAt != nil {
		return *entry.RequestedAt
	}
	return time.Time{}
}

// deploymentChangeRequestStatusLabel 返回 Schema 变更申请状态中文标签。
func deploymentChangeRequestStatusLabel(status ChangeRequestStatus) string {
	switch status {
	case RequestPending:
		return "待审批"
	case RequestApproved:
		return "已批准"
	case RequestRejected:
		return "已拒绝"
	case RequestWithdrawn:
		return "已撤回"
	default:
		return "未知状态"
	}
}

// deploymentSchemaChangeFor 从步骤 04 的演示 Schema 变更申请复用 ID、标题与状态。
// 变更不存在时返回 not-collected，不伪造关联。
func deploymentSchemaChangeFor(assets []Asset, schemas map[string]AssetSchema, assetID, requestID, note string) DeploymentSchemaChange {
	change := DeploymentSchemaChange{
		State:           DataStateNotCollected,
		ChangeRequestID: requestID,
		AssetID:         assetID,
		AssetName:       demoAssetName(assets, assetID),
		Note:            note,
		Evidence:        demoDeploymentEvidence(fmt.Sprintf("Schema 变更关联 · %s · %s", assetID, requestID)),
	}
	if change.AssetName == "" {
		change.AssetName = assetID
	}
	schema, ok := schemas[assetID]
	if !ok {
		change.Reason = fmt.Sprintf("资产 %q 不在当前演示 Schema 中：无法关联变更申请。", assetID)
		return change
	}
	for _, request := range schema.PendingRequests.Items {
		if request.ID != requestID {
			continue
		}
		change.State = DataStateCollected
		change.ChangeRequestTitle = request.Title
		change.Status = request.Status
		change.StatusLabel = deploymentChangeRequestStatusLabel(request.Status)
		change.Note = note
		return change
	}
	change.Reason = fmt.Sprintf("演示 Schema 中没有 id 为 %q 的变更申请：不能声称为本次部署关联的 Schema 变更。", requestID)
	return change
}

func demoAssetName(assets []Asset, assetID string) string {
	for _, asset := range assets {
		if asset.ID == assetID {
			return asset.Name
		}
	}
	return ""
}

func float64Pointer(value float64) *float64 {
	return &value
}

// ---------------------------------------------------------------------------
// 演示数据 · 五条链路
// ---------------------------------------------------------------------------

// demoDeployments 构造五条链路的部署演示域：
//   - pl-orders：全部部署已验证，配置无漂移；最近一次部署为 P95 未劣化；
//   - pl-events：当前部署存在配置漂移（实际并行度高于定义），并关联待审批 Schema 变更；
//   - pl-inventory：存在一条计划中部署 + 最近已应用部署 P95 明显退化（关联判定）；
//   - pl-payment：最近部署已应用但未验证，性能样本不足，回滚目标不可用；
//   - pl-archive：已暂停链路，存在历史回滚成功与一次回滚失败记录。
func demoDeployments(assets []Asset, schemas map[string]AssetSchema, index *lineageIndex, now time.Time) *deploymentDomain {
	domain := &deploymentDomain{
		pipelineOrder:    []string{},
		byPipeline:       map[string][]*Deployment{},
		byID:             map[string]*Deployment{},
		rollbackRequests: []DeploymentRollbackRequest{},
	}
	pipelines := []struct {
		id      string
		records []*Deployment
	}{
		{"pl-orders", demoOrdersDeployments(assets, schemas, index, now)},
		{"pl-events", demoEventsDeployments(assets, schemas, index, now)},
		{"pl-inventory", demoInventoryDeployments(assets, schemas, index, now)},
		{"pl-payment", demoPaymentDeployments(assets, schemas, index, now)},
		{"pl-archive", demoArchiveDeployments(assets, schemas, index, now)},
	}
	for _, pipeline := range pipelines {
		sorted := append([]*Deployment{}, pipeline.records...)
		sort.SliceStable(sorted, func(i, j int) bool {
			return deploymentSortTime(sorted[i]).After(deploymentSortTime(sorted[j]))
		})
		domain.pipelineOrder = append(domain.pipelineOrder, pipeline.id)
		domain.byPipeline[pipeline.id] = sorted
		for _, deployment := range sorted {
			domain.byID[deployment.ID] = deployment
		}
	}
	return domain
}

func deploymentSortTime(deployment *Deployment) time.Time {
	if deployment.DeployedAt != nil {
		return *deployment.DeployedAt
	}
	if deployment.Status.Planned.At != nil {
		return *deployment.Status.Planned.At
	}
	return time.Time{}
}

func demoOrdersDeployments(assets []Asset, schemas map[string]AssetSchema, index *lineageIndex, now time.Time) []*Deployment {
	const pipelineID = "pl-orders"
	const pipelineName = "交易订单实时入湖"
	const assetID = "orders"
	definitionV39 := `INSERT INTO lakeview.ods.fact_orders
SELECT
  o.order_id,
  o.event_time,
  o.customer_id,
  o.warehouse_id,
  o.payload
FROM lakeview.stg.orders_cdc AS o
WHERE o.event_time >= CURRENT_TIMESTAMP - INTERVAL '10' MINUTE`
	definitionV40 := `INSERT INTO lakeview.ods.fact_orders
SELECT
  o.order_id,
  o.event_time,
  CAST(o.customer_id AS BIGINT) AS customer_id,
  o.warehouse_id,
  o.payload
FROM lakeview.stg.orders_cdc AS o
WHERE o.event_time >= CURRENT_TIMESTAMP - INTERVAL '10' MINUTE`
	definitionV41 := `INSERT INTO lakeview.ods.fact_orders
SELECT
  o.order_id,
  o.event_time,
  CAST(o.customer_id AS BIGINT) AS customer_id,
  o.warehouse_id,
  o.payload
FROM lakeview.stg.orders_cdc AS o
WHERE o.event_time >= CURRENT_TIMESTAMP - INTERVAL '5' MINUTE`
	definitionV42 := `INSERT INTO lakeview.ods.fact_orders
SELECT
  o.order_id,
  o.event_time,
  CAST(o.customer_id AS BIGINT) AS customer_id,
  o.warehouse_id,
  o.settlement_currency,
  o.payload
FROM lakeview.stg.orders_cdc AS o
WHERE o.event_time >= CURRENT_TIMESTAMP - INTERVAL '2' MINUTE
  AND o.order_id IS NOT NULL`
	impact := demoRollbackImpact(index, assetID, demoAssetName(assets, assetID), "回滚影响 · 交易订单实时入湖")
	targetV41 := RollbackTarget{
		DeploymentID:   "dep-orders-41",
		Version:        "v41",
		GitCommitShort: "4a17e9c",
		ArtifactImage:  "registry.lakeview.local/flink/orders-cdc:2.3.0-v41",
		ArtifactDigest: "sha256:1b9e7c40f0a24d3d8f5c9e21aa47c0be9d3e6f1187b52c9d4a0e6f3b8c2d7a51",
		DeployedAt:     demoTime(now, -72*time.Hour),
		Verified:       true,
		Eligible:       true,
		Reason:         "该版本部署后验证已完成，Artifact 摘要可解析。",
	}
	ordersPerformance := buildPerformanceImpact(
		demoPerformanceWindow("before", "部署前窗口", now.Add(-30*time.Hour).UTC(), now.Add(-6*time.Hour).UTC(), 144, float64Pointer(184), float64Pointer(42860), float64Pointer(0.2)),
		demoPerformanceWindow("after", "部署后窗口", now.Add(-6*time.Hour).UTC(), now.UTC(), 36, float64Pointer(176), float64Pointer(44120), float64Pointer(0.15)),
		demoDeploymentEvidence("性能影响 · 交易订单实时入湖 · 部署前后各 24 小时"),
	)
	drift := buildConfigDrift(pipelineID, "dep-orders-42", "v42", DeploymentEnvironmentProduction, []ConfigDriftItem{
		demoDriftItem("spec.parallelism", "并行度", ConfigCategoryParallelism, "8", "8", DriftMatches, "控制面定义值与实际运行值一致。"),
		demoDriftItem("spec.checkpoint.interval", "Checkpoint 间隔", ConfigCategoryCheckpoint, "5s", "5s", DriftMatches, "Checkpoint 间隔一致。"),
		demoDriftItem("spec.checkpoint.mode", "Checkpoint 模式", ConfigCategoryCheckpoint, "EXACTLY_ONCE", "EXACTLY_ONCE", DriftMatches, "模式配置一致；配置一致不等于端到端语义已验证。"),
		demoDriftItem("spec.source.connection", "数据源连接", ConfigCategorySource, "postgres://orders-cdc-2.lakeview.svc:5432/orders", "postgres://orders-cdc-2.lakeview.svc:5432/orders", DriftMatches, "连接串（不含凭据）一致。"),
		demoDriftItem("spec.source.authReference", "认证引用", ConfigCategoryAuth, "ref://secret/lakeview/prod/orders-pg#credential=orders-cdc-v3", "ref://secret/lakeview/prod/orders-pg#credential=orders-cdc-v3", DriftMatches, "只比较引用名，不读取密钥内容。"),
		demoDriftItem("spec.sink.commitIntervalMs", "Sink 提交间隔", ConfigCategorySink, "60000", "60000", DriftMatches, "Sink 提交间隔一致。"),
		demoDriftItem("spec.taskManager.memoryMb", "TaskManager 内存", ConfigCategoryResource, "6144", "6144", DriftMatches, "资源配置一致。"),
	}, "全部 7 项一致：控制面定义与实际运行值没有观察到漂移；一致不代表配置本身正确。", demoDeploymentEvidence("配置漂移 · 交易订单实时入湖 · v42"))
	seeds := []demoDeploymentSeed{
		{
			ID: "dep-orders-42", PipelineID: pipelineID, PipelineName: pipelineName, AssetID: assetID,
			Version: "v42", PreviousVersion: "v41",
			GitCommit:      "9f3c2ab7d4e18c25a90f6b4317e5d2c8a1f0b9e4",
			Image:          "registry.lakeview.local/flink/orders-cdc:2.3.0-v42",
			Digest:         "sha256:5c1f0b9e4a2d7c31f8e6a05b9d4c2e7f1a3b6c8d0e2f4a6b8c0d2e4f6a8b0c2d",
			Registry:       "registry.lakeview.local",
			Environment:    DeploymentEnvironmentProduction,
			DeployedBy:     "部署机器人 · lakeview-deployer",
			DeployedAgo:    6 * time.Hour,
			Approver:       "张岚 · 数据平台值班经理",
			ApprovedBefore: 25 * time.Minute,
			ChangeTicket:   "CHG-2026-1174",
			VerifiedAfter:  durationPointer(10 * time.Minute),
			VerifiedBy:     "质量守门人 · 订单对账任务",
			VerifiedNote:   "部署后验证通过：订单行数、主键唯一性与 P95 延迟均在阈值内。",
			PlanNote:       "变更单 CHG-2026-1174 审批通过后生成部署计划。",
			ApplyNote:      "Flink 作业已滚动重启，全部 Subtask 进入 RUNNING；配置与定义版本 v42 一致。",
			ConfigDiff: buildConfigDiff("v41", "v42", []ConfigDiffItem{
				demoConfigItem("spec.parallelism", "并行度", ConfigCategoryParallelism, ConfigChangeModified, "6", "8", ConfigRiskLow, "提高并行度以承接峰值流量；需要确认 TaskManager 资源槽与上游分区数足够。"),
				demoConfigItem("spec.checkpoint.interval", "Checkpoint 间隔", ConfigCategoryCheckpoint, ConfigChangeModified, "10s", "5s", ConfigRiskMedium, "降低 Checkpoint 间隔可能增加状态后端与对象存储开销，并加重背压。"),
				demoConfigItem("spec.checkpoint.mode", "Checkpoint 模式", ConfigCategoryCheckpoint, ConfigChangeModified, "AT_LEAST_ONCE", "EXACTLY_ONCE", ConfigRiskLow, "Exactly-once 是配置意图，端到端语义仍需运行证据（见流处理正确性页签）。"),
				demoConfigItem("spec.source.connection", "数据源连接", ConfigCategorySource, ConfigChangeModified, "postgres://orders-cdc-1.lakeview.svc:5432/orders", "postgres://orders-cdc-2.lakeview.svc:5432/orders", ConfigRiskMedium, "切换 CDC 连接实例：需要确认复制槽位点与新实例的 WAL 保留策略。"),
				demoSensitiveConfigItem("spec.source.authReference", "认证引用", ConfigChangeModified,
					"ref://secret/lakeview/prod/orders-pg#credential=orders-cdc-v2",
					"ref://secret/lakeview/prod/orders-pg#credential=orders-cdc-v3",
					"orders-cdc-v3", ConfigRiskMedium,
					"认证引用轮换：只登记引用，不展示明文密钥；需要确认旧凭证在轮换窗口内仍可用。"),
				demoConfigItem("spec.sink.commitIntervalMs", "Sink 提交间隔", ConfigCategorySink, ConfigChangeAdded, "", "60000", ConfigRiskLow, "新增 Sink 提交间隔上限，减少小文件产生频率。"),
				demoConfigItem("spec.taskManager.memoryMb", "TaskManager 内存", ConfigCategoryResource, ConfigChangeModified, "4096", "6144", ConfigRiskLow, "提高 TaskManager 内存以承接更高并行度；需关注节点可用内存。"),
			}, demoDeploymentEvidence("配置差异 · 交易订单实时入湖 · v41 → v42")),
			DefinitionBefore: definitionV41,
			DefinitionAfter:  definitionV42,
			Performance:      ordersPerformance,
			Rollback: demoRollbackState(
				[]RollbackTarget{targetV41},
				[]RollbackHistoryEntry{},
				impact,
				"当前没有历史回滚记录（未执行）；回滚目标 v41 已完成验证，但回滚仍需人工审批。",
				"回滚证据 · 交易订单实时入湖 · v42",
			),
			Drift:         drift,
			SchemaChanges: []DeploymentSchemaChange{},
			Note:          "本次部署的配置差异覆盖并行度、Checkpoint、数据源连接、认证引用、Sink 与资源六类；密钥只以引用出现。",
		},
		{
			ID: "dep-orders-41", PipelineID: pipelineID, PipelineName: pipelineName, AssetID: assetID,
			Version: "v41", PreviousVersion: "v40",
			GitCommit:      "4a17e9c2b85d03f7a6e19c48d2b7f05a3c9e81d6",
			Image:          "registry.lakeview.local/flink/orders-cdc:2.3.0-v41",
			Digest:         "sha256:1b9e7c40f0a24d3d8f5c9e21aa47c0be9d3e6f1187b52c9d4a0e6f3b8c2d7a51",
			Registry:       "registry.lakeview.local",
			Environment:    DeploymentEnvironmentProduction,
			DeployedBy:     "部署机器人 · lakeview-deployer",
			DeployedAgo:    72 * time.Hour,
			Approver:       "张岚 · 数据平台值班经理",
			ApprovedBefore: 40 * time.Minute,
			ChangeTicket:   "CHG-2026-1098",
			VerifiedAfter:  durationPointer(12 * time.Minute),
			VerifiedBy:     "质量守门人 · 订单对账任务",
			VerifiedNote:   "部署后验证通过：24 小时对账无差异。",
			PlanNote:       "变更单 CHG-2026-1098 审批通过。",
			ApplyNote:      "滚动重启完成，Checkpoint 间隔调整为 5 秒。",
			ConfigDiff: buildConfigDiff("v40", "v41", []ConfigDiffItem{
				demoConfigItem("spec.checkpoint.interval", "Checkpoint 间隔", ConfigCategoryCheckpoint, ConfigChangeModified, "10s", "5s", ConfigRiskMedium, "降低 Checkpoint 间隔可能增加开销；本次部署后未观察到关联退化。"),
				demoConfigItem("spec.parallelism", "并行度", ConfigCategoryParallelism, ConfigChangeModified, "4", "6", ConfigRiskLow, "并行度提升以匹配上游分区数。"),
			}, demoDeploymentEvidence("配置差异 · 交易订单实时入湖 · v40 → v41")),
			DefinitionBefore: definitionV40,
			DefinitionAfter:  definitionV41,
			Performance:      demoHistoricalPerformance("性能影响 · 交易订单实时入湖 · v41 · 历史未归档"),
			Rollback:         demoHistoricalRollback("回滚证据 · 交易订单实时入湖 · v41 · 历史未采集"),
			Drift:            demoHistoricalDrift(pipelineID, "dep-orders-41", "v41", DeploymentEnvironmentProduction),
			Note:             "该版本已被 v42 取代；历史回滚证据不再重新评估。",
		},
		{
			ID: "dep-orders-40", PipelineID: pipelineID, PipelineName: pipelineName, AssetID: assetID,
			Version: "v40", PreviousVersion: "v39",
			GitCommit:      "c3d61f8a92b47e05d6a8c1f3e7b9024d5a6c8e01",
			Image:          "registry.lakeview.local/flink/orders-cdc:2.3.0-v40",
			Digest:         "sha256:7d2a4c9e1f6b3a05c8e7d2b4f6a1c9e3b5d7f9a0c2e4b6d8f0a1c3e5b7d9f0a2",
			Registry:       "registry.lakeview.local",
			Environment:    DeploymentEnvironmentProduction,
			DeployedBy:     "部署机器人 · lakeview-deployer",
			DeployedAgo:    9 * 24 * time.Hour,
			Approver:       "李澈 · 交易数据域 Owner",
			ApprovedBefore: 55 * time.Minute,
			ChangeTicket:   "CHG-2026-1041",
			VerifiedAfter:  durationPointer(9 * time.Minute),
			VerifiedBy:     "质量守门人 · 订单对账任务",
			VerifiedNote:   "部署后验证通过。",
			PlanNote:       "季度容量调整计划。",
			ApplyNote:      "完成 customer_id 类型收敛。",
			ConfigDiff: buildConfigDiff("v39", "v40", []ConfigDiffItem{
				demoConfigItem("spec.taskManager.memoryMb", "TaskManager 内存", ConfigCategoryResource, ConfigChangeModified, "3072", "4096", ConfigRiskLow, "内存调整用于承接日常峰值。"),
			}, demoDeploymentEvidence("配置差异 · 交易订单实时入湖 · v39 → v40")),
			DefinitionBefore: definitionV39,
			DefinitionAfter:  definitionV40,
			Performance:      demoHistoricalPerformance("性能影响 · 交易订单实时入湖 · v40 · 历史未归档"),
			Rollback:         demoHistoricalRollback("回滚证据 · 交易订单实时入湖 · v40 · 历史未采集"),
			Drift:            demoHistoricalDrift(pipelineID, "dep-orders-40", "v40", DeploymentEnvironmentProduction),
			Note:             "历史部署：定义已收敛 customer_id 类型。",
		},
		{
			ID: "dep-orders-39", PipelineID: pipelineID, PipelineName: pipelineName, AssetID: assetID,
			Version: "v39", PreviousVersion: "v38",
			GitCommit:      "8b07fe41d3c95a62e7f0b1c8d4a26e5f9b3d7c60",
			Image:          "registry.lakeview.local/flink/orders-cdc:2.3.0-v39",
			Digest:         "sha256:2f8c0e6a4d7b9f1c3e5a0b8d2f4c6e8a1b3d5f7c9e0a2b4d6f8c1e3a5b7d9f0c",
			Registry:       "registry.lakeview.local",
			Environment:    DeploymentEnvironmentProduction,
			DeployedBy:     "部署机器人 · lakeview-deployer",
			DeployedAgo:    16 * 24 * time.Hour,
			Approver:       "李澈 · 交易数据域 Owner",
			ApprovedBefore: time.Hour,
			ChangeTicket:   "CHG-2026-0987",
			VerifiedAfter:  durationPointer(15 * time.Minute),
			VerifiedBy:     "质量守门人 · 订单对账任务",
			VerifiedNote:   "部署后验证通过。",
			PlanNote:       "首次引入 5 分钟延迟窗口。",
			ApplyNote:      "作业滚动重启完成。",
			ConfigDiff: buildConfigDiff("v38", "v39", []ConfigDiffItem{
				demoConfigItem("spec.checkpoint.interval", "Checkpoint 间隔", ConfigCategoryCheckpoint, ConfigChangeModified, "30s", "10s", ConfigRiskLow, "缩短 Checkpoint 间隔以降低恢复时间。"),
			}, demoDeploymentEvidence("配置差异 · 交易订单实时入湖 · v38 → v39")),
			DefinitionBefore: definitionV39,
			DefinitionAfter:  definitionV39,
			Performance:      demoHistoricalPerformance("性能影响 · 交易订单实时入湖 · v39 · 历史未归档"),
			Rollback:         demoHistoricalRollback("回滚证据 · 交易订单实时入湖 · v39 · 历史未采集"),
			Drift:            demoHistoricalDrift(pipelineID, "dep-orders-39", "v39", DeploymentEnvironmentProduction),
			Note:             "历史部署：本次没有定义文本变化，用于验证无差异展示。",
		},
	}
	return buildDemoDeployments(seeds, now)
}

func demoEventsDeployments(assets []Asset, schemas map[string]AssetSchema, index *lineageIndex, now time.Time) []*Deployment {
	const pipelineID = "pl-events"
	const pipelineName = "用户行为流式同步"
	const assetID = "events"
	definitionV22 := `INSERT INTO lakeview.dwd.user_events
SELECT
  e.event_id,
  e.event_time,
  e.user_id,
  e.page_url,
  e.device
FROM lakeview.stg.events_raw AS e
WHERE e.event_time >= CURRENT_TIMESTAMP - INTERVAL '3' MINUTE`
	definitionV23 := `INSERT INTO lakeview.dwd.user_events
SELECT
  e.event_id,
  e.event_time,
  e.user_id,
  e.page_url,
  e.device,
  e.properties
FROM lakeview.stg.events_raw AS e
WHERE e.event_time >= CURRENT_TIMESTAMP - INTERVAL '2' MINUTE
  AND e.page_url IS NOT NULL`
	definitionV21 := `INSERT INTO lakeview.dwd.user_events
SELECT
  e.event_id,
  e.event_time,
  e.user_id,
  e.page_url,
  e.device
FROM lakeview.stg.events_raw AS e
WHERE e.event_time >= CURRENT_TIMESTAMP - INTERVAL '5' MINUTE`
	impact := demoRollbackImpact(index, assetID, demoAssetName(assets, assetID), "回滚影响 · 用户行为流式同步")
	eventsPerformance := buildPerformanceImpact(
		demoPerformanceWindow("before", "部署前窗口", now.Add(-50*time.Hour).UTC(), now.Add(-26*time.Hour).UTC(), 144, float64Pointer(216), float64Pointer(68420), float64Pointer(0.35)),
		demoPerformanceWindow("after", "部署后窗口", now.Add(-26*time.Hour).UTC(), now.Add(-2*time.Hour).UTC(), 144, float64Pointer(229), float64Pointer(67210), float64Pointer(0.4)),
		demoDeploymentEvidence("性能影响 · 用户行为流式同步 · 部署前后各 24 小时"),
	)
	drift := buildConfigDrift(pipelineID, "dep-events-23", "v23", DeploymentEnvironmentProduction, []ConfigDriftItem{
		demoDriftItem("spec.parallelism", "并行度", ConfigCategoryParallelism, "12", "16", DriftDrifted, "实际并行度 16 高于控制面定义值 12：可能来自手动扩容或上一版本残留的 Slot 配置。"),
		demoDriftItem("spec.checkpoint.interval", "Checkpoint 间隔", ConfigCategoryCheckpoint, "8s", "8s", DriftMatches, "Checkpoint 间隔一致。"),
		demoDriftItem("spec.source.connection", "数据源连接", ConfigCategorySource, "kafka://lakeview-events:9092/topic=user_events", "kafka://lakeview-events:9092/topic=user_events", DriftMatches, "Kafka 连接（不含凭据）一致。"),
		demoDriftItem("spec.source.authReference", "认证引用", ConfigCategoryAuth, "vault://lakeview/prod/kafka#credential=events-consumer-v2", "vault://lakeview/prod/kafka#credential=events-consumer-v2", DriftMatches, "只比较引用名，不读取密钥内容。"),
		demoDriftItem("spec.sink.table", "Sink 表", ConfigCategorySink, "lakeview.dwd.user_events", "lakeview.dwd.user_events", DriftMatches, "Sink 目标表一致。"),
		demoDriftItem("spec.taskManager.heapMb", "TaskManager 堆内存", ConfigCategoryResource, "8192", "", DriftNotCollected, "实际 JVM 堆参数未采集：没有实际值就不能判定一致或漂移。"),
	}, "发现 1 项漂移（并行度）、1 项未采集：漂移项需要先对齐控制面定义或回写声明，未采集项不能当作一致。", demoDeploymentEvidence("配置漂移 · 用户行为流式同步 · v23"))
	seeds := []demoDeploymentSeed{
		{
			ID: "dep-events-23", PipelineID: pipelineID, PipelineName: pipelineName, AssetID: assetID,
			Version: "v23", PreviousVersion: "v22",
			GitCommit:      "7d81c0a4e6b2953f8a1d0c7e4b6f2a9d5c3e8b17",
			Image:          "registry.lakeview.local/flink/events-sync:2.3.0-v23",
			Digest:         "sha256:8a3f1c7e0b5d9a2f4c6e8b0d1f3a5c7e9b2d4f6a8c0e1b3d5f7a9c2e4b6d8f01",
			Registry:       "registry.lakeview.local",
			Environment:    DeploymentEnvironmentProduction,
			DeployedBy:     "部署机器人 · lakeview-deployer",
			DeployedAgo:    26 * time.Hour,
			Approver:       "苏芮 · 用户增长域 Owner",
			ApprovedBefore: 35 * time.Minute,
			ChangeTicket:   "CHG-2026-1152",
			VerifiedAfter:  durationPointer(18 * time.Minute),
			VerifiedBy:     "质量守门人 · 埋点完整性校验",
			VerifiedNote:   "部署后验证通过：事件行数与埋点完整性在阈值内。",
			PlanNote:       "变更单 CHG-2026-1152 审批通过，并关联待审批 Schema 变更。",
			ApplyNote:      "作业已应用 v23 定义；实际并行度与定义不一致，已记录为漂移。",
			ConfigDiff: buildConfigDiff("v22", "v23", []ConfigDiffItem{
				demoConfigItem("spec.parallelism", "并行度", ConfigCategoryParallelism, ConfigChangeModified, "10", "12", ConfigRiskMedium, "并行度提升以承接埋点峰值；实际运行值随后漂移到 16。"),
				demoConfigItem("spec.checkpoint.interval", "Checkpoint 间隔", ConfigCategoryCheckpoint, ConfigChangeModified, "10s", "8s", ConfigRiskMedium, "降低 Checkpoint 间隔可能增加开销；部署后窗口未观察到关联退化。"),
				demoConfigItem("spec.sink.partitionStrategy", "Sink 分区策略", ConfigCategorySink, ConfigChangeAdded, "", "hash(user_id) · 16 buckets", ConfigRiskLow, "新增按用户哈希的分区策略，改善写入倾斜。"),
				demoConfigItem("spec.source.maxBatchBytes", "Source 批大小", ConfigCategorySource, ConfigChangeRemoved, "1048576", "", ConfigRiskLow, "移除显式批大小限制，改由连接器自适应。"),
			}, demoDeploymentEvidence("配置差异 · 用户行为流式同步 · v22 → v23")),
			DefinitionBefore: definitionV22,
			DefinitionAfter:  definitionV23,
			Performance:      eventsPerformance,
			Rollback: demoRollbackState(
				[]RollbackTarget{{
					DeploymentID:   "dep-events-22",
					Version:        "v22",
					GitCommitShort: "b52e940",
					ArtifactImage:  "registry.lakeview.local/flink/events-sync:2.3.0-v22",
					ArtifactDigest: "sha256:4c7e1a9d3b5f0c2e8a6d4b1f9c7e5a3d0b8f6c4e2a1d9b7f5c3e0a8d6b4f2c10",
					DeployedAt:     demoTime(now, -6*24*time.Hour),
					Verified:       true,
					Eligible:       true,
					Reason:         "该版本部署后验证已完成，Artifact 摘要可解析。",
				}},
				[]RollbackHistoryEntry{},
				impact,
				"当前没有历史回滚记录（未执行）；v22 可作为人工审批后的回滚目标。",
				"回滚证据 · 用户行为流式同步 · v23",
			),
			Drift: drift,
			SchemaChanges: []DeploymentSchemaChange{
				deploymentSchemaChangeFor(assets, schemas, assetID, "scr-user-events-page-url-required", "本次部署与待审批的 page_url 非空变更相关：部署本身不应用 Schema 变更。"),
			},
			Note: "当前部署存在 1 项配置漂移（实际并行度 16 > 定义 12），并且关联一条待审批 Schema 变更；关联不等于变更已应用。",
		},
		{
			ID: "dep-events-22", PipelineID: pipelineID, PipelineName: pipelineName, AssetID: assetID,
			Version: "v22", PreviousVersion: "v21",
			GitCommit:      "b52e9407c1d8a3f6e0b9d2c5a7f4e1b8d6c3a0f2",
			Image:          "registry.lakeview.local/flink/events-sync:2.3.0-v22",
			Digest:         "sha256:4c7e1a9d3b5f0c2e8a6d4b1f9c7e5a3d0b8f6c4e2a1d9b7f5c3e0a8d6b4f2c10",
			Registry:       "registry.lakeview.local",
			Environment:    DeploymentEnvironmentProduction,
			DeployedBy:     "部署机器人 · lakeview-deployer",
			DeployedAgo:    6 * 24 * time.Hour,
			Approver:       "苏芮 · 用户增长域 Owner",
			ApprovedBefore: 45 * time.Minute,
			ChangeTicket:   "CHG-2026-1088",
			VerifiedAfter:  durationPointer(20 * time.Minute),
			VerifiedBy:     "质量守门人 · 埋点完整性校验",
			VerifiedNote:   "部署后验证通过。",
			PlanNote:       "变更单 CHG-2026-1088 审批通过。",
			ApplyNote:      "窗口从 5 分钟调整为 3 分钟。",
			ConfigDiff: buildConfigDiff("v21", "v22", []ConfigDiffItem{
				demoConfigItem("spec.parallelism", "并行度", ConfigCategoryParallelism, ConfigChangeModified, "8", "10", ConfigRiskLow, "并行度提升用于消化新增埋点。"),
				demoConfigItem("spec.taskManager.heapMb", "TaskManager 堆内存", ConfigCategoryResource, ConfigChangeModified, "6144", "8192", ConfigRiskLow, "堆内存提升以承接状态增长。"),
			}, demoDeploymentEvidence("配置差异 · 用户行为流式同步 · v21 → v22")),
			DefinitionBefore: definitionV21,
			DefinitionAfter:  definitionV22,
			Performance:      demoHistoricalPerformance("性能影响 · 用户行为流式同步 · v22 · 历史未归档"),
			Rollback:         demoHistoricalRollback("回滚证据 · 用户行为流式同步 · v22 · 历史未采集"),
			Drift:            demoHistoricalDrift(pipelineID, "dep-events-22", "v22", DeploymentEnvironmentProduction),
			Note:             "历史部署：缩短事件时间窗口。",
		},
		{
			ID: "dep-events-21", PipelineID: pipelineID, PipelineName: pipelineName, AssetID: assetID,
			Version: "v21", PreviousVersion: "v20",
			GitCommit:      "e07b3d95a1c4f8e2b6d0a7c3f5e9b1d4a8c2e6f0",
			Image:          "registry.lakeview.local/flink/events-sync:2.3.0-v21",
			Digest:         "sha256:0d6b9f2a4c8e1b3d5f7a9c0e2b4d6f8a1c3e5b7d9f0a2c4e6b8d1f3a5c7e9b02",
			Registry:       "registry.lakeview.local",
			Environment:    DeploymentEnvironmentStaging,
			DeployedBy:     "部署机器人 · lakeview-deployer",
			DeployedAgo:    12 * 24 * time.Hour,
			Approver:       "苏芮 · 用户增长域 Owner",
			ApprovedBefore: time.Hour,
			ChangeTicket:   "CHG-2026-1012",
			VerifiedAfter:  durationPointer(25 * time.Minute),
			VerifiedBy:     "质量守门人 · 埋点完整性校验",
			VerifiedNote:   "预发验证通过后进入生产。",
			PlanNote:       "预发环境验证计划。",
			ApplyNote:      "预发环境部署完成。",
			ConfigDiff: buildConfigDiff("v20", "v21", []ConfigDiffItem{
				demoConfigItem("spec.sink.table", "Sink 表", ConfigCategorySink, ConfigChangeModified, "lakeview.dwd.user_events_v1", "lakeview.dwd.user_events", ConfigRiskMedium, "Sink 表切换到正式表：需要确认下游读取方已切换。"),
			}, demoDeploymentEvidence("配置差异 · 用户行为流式同步 · v20 → v21")),
			DefinitionBefore: definitionV21,
			DefinitionAfter:  definitionV21,
			Performance:      demoHistoricalPerformance("性能影响 · 用户行为流式同步 · v21 · 历史未归档"),
			Rollback:         demoHistoricalRollback("回滚证据 · 用户行为流式同步 · v21 · 历史未采集"),
			Drift:            demoHistoricalDrift(pipelineID, "dep-events-21", "v21", DeploymentEnvironmentStaging),
			Note:             "预发环境部署：没有定义文本变化。",
		},
	}
	return buildDemoDeployments(seeds, now)
}

func demoInventoryDeployments(assets []Asset, schemas map[string]AssetSchema, index *lineageIndex, now time.Time) []*Deployment {
	const pipelineID = "pl-inventory"
	const pipelineName = "库存变更镜像"
	const assetID = "inventory"
	definitionV5 := `INSERT INTO lakeview.dwd.inventory_snapshot
SELECT
  i.sku_id,
  i.warehouse_id,
  i.on_hand,
  i.reserved,
  i.updated_at
FROM lakeview.stg.inventory_cdc AS i`
	definitionV6 := `INSERT INTO lakeview.dwd.inventory_snapshot
SELECT
  i.sku_id,
  i.warehouse_id,
  CAST(i.on_hand AS BIGINT) AS on_hand,
  i.reserved,
  i.updated_at
FROM lakeview.stg.inventory_cdc AS i`
	definitionV7 := `INSERT INTO lakeview.dwd.inventory_snapshot
SELECT
  i.sku_id,
  i.warehouse_id,
  CAST(i.on_hand AS BIGINT) AS on_hand,
  i.reserved,
  i.updated_at
FROM lakeview.stg.inventory_cdc AS i
WHERE i.updated_at >= CURRENT_TIMESTAMP - INTERVAL '30' SECOND`
	impact := demoRollbackImpact(index, assetID, demoAssetName(assets, assetID), "回滚影响 · 库存变更镜像")
	inventoryPerformance := buildPerformanceImpact(
		demoPerformanceWindow("before", "部署前窗口", now.Add(-28*time.Hour).UTC(), now.Add(-4*time.Hour).UTC(), 144, float64Pointer(302), float64Pointer(12840), float64Pointer(0.4)),
		demoPerformanceWindow("after", "部署后窗口", now.Add(-4*time.Hour).UTC(), now.UTC(), 24, float64Pointer(512), float64Pointer(11290), float64Pointer(1.1)),
		demoDeploymentEvidence("性能影响 · 库存变更镜像 · 部署前后各 24 小时"),
	)
	drift := buildConfigDrift(pipelineID, "dep-inventory-7", "v7", DeploymentEnvironmentProduction, []ConfigDriftItem{
		demoDriftItem("spec.parallelism", "并行度", ConfigCategoryParallelism, "4", "4", DriftMatches, "并行度一致。"),
		demoDriftItem("spec.checkpoint.interval", "Checkpoint 间隔", ConfigCategoryCheckpoint, "10s", "10s", DriftMatches, "Checkpoint 间隔一致。"),
		demoDriftItem("spec.source.connection", "数据源连接", ConfigCategorySource, "mysql://inventory-cdc.lakeview.svc:3306/wms", "mysql://inventory-cdc.lakeview.svc:3306/wms", DriftMatches, "MySQL 连接（不含凭据）一致。"),
		demoDriftItem("spec.sink.table", "Sink 表", ConfigCategorySink, "starrocks://lakeview/inventory_snapshot", "starrocks://lakeview/inventory_snapshot", DriftMatches, "Sink 目标一致。"),
		demoDriftItem("spec.source.authReference", "认证引用", ConfigCategoryAuth, "ref://secret/lakeview/prod/inventory-mysql#credential=inventory-cdc-v1", "ref://lakeview/prod/inventory-mysql#credential=inventory-cdc-v1", DriftMatches, "引用名一致（只比较引用，不读取内容）。"),
	}, "全部 5 项一致；配置一致不代表性能没有退化，性能结论见部署详情。", demoDeploymentEvidence("配置漂移 · 库存变更镜像 · v7"))
	seeds := []demoDeploymentSeed{
		{
			ID: "dep-inventory-8", PipelineID: pipelineID, PipelineName: pipelineName, AssetID: assetID,
			Version: "v8", PreviousVersion: "v7",
			GitCommit:      "1a6c9e30b5d8f2a47c0e9b3d6f1a8c5e2b7d4f09",
			Image:          "registry.lakeview.local/flink/inventory-mirror:2.3.0-v8",
			Digest:         "sha256:9e4b7d1a3c6f0b2d5a8c1e4f7b0d3a6c9e2b5d8f1a4c7e0b3d6f9a2c5e8b1d04",
			Registry:       "registry.lakeview.local",
			Environment:    DeploymentEnvironmentProduction,
			DeployedBy:     "",
			DeployedAgo:    2 * time.Hour,
			Approver:       "沈黎 · 供应链数据域 Owner",
			ApprovedBefore: 0,
			ChangeTicket:   "CHG-2026-1189",
			PlannedOnly:    true,
			VerifiedAfter:  nil,
			PlanNote:       "变更单 CHG-2026-1189 尚未审批通过：只生成了部署计划。",
			ApplyNote:      "计划阶段：尚未应用；没有应用证据。",
			ConfigDiff: buildConfigDiff("v7", "v8", []ConfigDiffItem{
				demoConfigItem("spec.checkpoint.interval", "Checkpoint 间隔", ConfigCategoryCheckpoint, ConfigChangeModified, "10s", "15s", ConfigRiskLow, "放宽 Checkpoint 间隔以降低状态写入压力；需观察恢复时间。"),
			}, demoDeploymentEvidence("配置差异 · 库存变更镜像 · v7 → v8")),
			DefinitionBefore: definitionV7,
			DefinitionAfter:  definitionV7,
			Performance:      demoPlannedPerformance("性能影响 · 库存变更镜像 · v8 计划中 · 未采集"),
			Rollback:         demoPlannedRollback("回滚证据 · 库存变更镜像 · v8 计划中 · 未采集"),
			Drift:            demoPlannedDrift(pipelineID, "dep-inventory-8", "v8", DeploymentEnvironmentProduction),
			Note:             "该部署只有计划阶段：计划不等于已应用，因此没有性能与回滚证据。",
		},
		{
			ID: "dep-inventory-7", PipelineID: pipelineID, PipelineName: pipelineName, AssetID: assetID,
			Version: "v7", PreviousVersion: "v6",
			GitCommit:      "5c2f8a1d6e0b37c94f2a8e5d1b6c0f3a7d9e2b48",
			Image:          "registry.lakeview.local/flink/inventory-mirror:2.3.0-v7",
			Digest:         "sha256:3b8e1d6a9c2f5b0d4e7a1c8f3b6d9e2a5c0f4b7d1e8a3c6f9b2d5e0a7c4f1b06",
			Registry:       "registry.lakeview.local",
			Environment:    DeploymentEnvironmentProduction,
			DeployedBy:     "部署机器人 · lakeview-deployer",
			DeployedAgo:    4 * time.Hour,
			Approver:       "沈黎 · 供应链数据域 Owner",
			ApprovedBefore: 50 * time.Minute,
			ChangeTicket:   "CHG-2026-1181",
			VerifiedAfter:  durationPointer(15 * time.Minute),
			VerifiedBy:     "质量守门人 · 库存对账任务",
			VerifiedNote:   "部署后验证通过：库存行数一致，但 P95 延迟出现明显上升（见性能影响）。",
			PlanNote:       "变更单 CHG-2026-1181 审批通过。",
			ApplyNote:      "作业已应用 v7 定义；Checkpoint 间隔从 30 秒调整为 10 秒。",
			ConfigDiff: buildConfigDiff("v6", "v7", []ConfigDiffItem{
				demoConfigItem("spec.checkpoint.interval", "Checkpoint 间隔", ConfigCategoryCheckpoint, ConfigChangeModified, "30s", "10s", ConfigRiskMedium, "降低 Checkpoint 间隔可能增加状态后端与网络开销，并可能放大背压。"),
				demoConfigItem("spec.parallelism", "并行度", ConfigCategoryParallelism, ConfigChangeModified, "3", "4", ConfigRiskLow, "并行度提升以增加吞吐冗余。"),
				demoConfigItem("spec.sink.table", "Sink 表", ConfigCategorySink, ConfigChangeModified, "starrocks://lakeview/inventory_snapshot_v1", "starrocks://lakeview/inventory_snapshot", ConfigRiskMedium, "Sink 表切换：下游读取方必须同步切换，否则会读到旧表。"),
			}, demoDeploymentEvidence("配置差异 · 库存变更镜像 · v6 → v7")),
			DefinitionBefore: definitionV6,
			DefinitionAfter:  definitionV7,
			Performance:      inventoryPerformance,
			Rollback: demoRollbackState(
				[]RollbackTarget{{
					DeploymentID:   "dep-inventory-6",
					Version:        "v6",
					GitCommitShort: "a83d1f5",
					ArtifactImage:  "registry.lakeview.local/flink/inventory-mirror:2.3.0-v6",
					ArtifactDigest: "sha256:6f1c4a7e0b3d8f2a5c9e1b4d7f0a3c6e9b2d5f8a1c4e7b0d3f6a9c2e5b8d1f05",
					DeployedAt:     demoTime(now, -2*24*time.Hour),
					Verified:       true,
					Eligible:       true,
					Reason:         "该版本部署后验证已完成，Artifact 摘要可解析；回滚后需重新观察 P95。",
				}},
				[]RollbackHistoryEntry{},
				impact,
				"当前没有历史回滚记录（未执行）；如确认 P95 退化与本次 Checkpoint 调整相关，可提交回滚申请并由人工审批。",
				"回滚证据 · 库存变更镜像 · v7",
			),
			Drift:         drift,
			SchemaChanges: []DeploymentSchemaChange{},
			Note:          "部署后 P95 从 302ms 上升到 512ms（+69.5%），吞吐下降 12.1%，失败率上升 0.7 个百分点；判定为关联，但只是相关性观察。",
		},
		{
			ID: "dep-inventory-6", PipelineID: pipelineID, PipelineName: pipelineName, AssetID: assetID,
			Version: "v6", PreviousVersion: "v5",
			GitCommit:      "a83d1f5c9b2e64d07a5f3c8e1b4d6a9f2c0e7b51",
			Image:          "registry.lakeview.local/flink/inventory-mirror:2.3.0-v6",
			Digest:         "sha256:6f1c4a7e0b3d8f2a5c9e1b4d7f0a3c6e9b2d5f8a1c4e7b0d3f6a9c2e5b8d1f05",
			Registry:       "registry.lakeview.local",
			Environment:    DeploymentEnvironmentProduction,
			DeployedBy:     "部署机器人 · lakeview-deployer",
			DeployedAgo:    2 * 24 * time.Hour,
			Approver:       "沈黎 · 供应链数据域 Owner",
			ApprovedBefore: 30 * time.Minute,
			ChangeTicket:   "CHG-2026-1130",
			VerifiedAfter:  durationPointer(11 * time.Minute),
			VerifiedBy:     "质量守门人 · 库存对账任务",
			VerifiedNote:   "部署后验证通过。",
			PlanNote:       "变更单 CHG-2026-1130 审批通过。",
			ApplyNote:      "on_hand 类型收敛为 BIGINT。",
			ConfigDiff: buildConfigDiff("v5", "v6", []ConfigDiffItem{
				demoConfigItem("spec.taskManager.memoryMb", "TaskManager 内存", ConfigCategoryResource, ConfigChangeModified, "2048", "3072", ConfigRiskLow, "内存提升用于承接库存快照峰值。"),
			}, demoDeploymentEvidence("配置差异 · 库存变更镜像 · v5 → v6")),
			DefinitionBefore: definitionV5,
			DefinitionAfter:  definitionV6,
			Performance:      demoHistoricalPerformance("性能影响 · 库存变更镜像 · v6 · 历史未归档"),
			Rollback:         demoHistoricalRollback("回滚证据 · 库存变更镜像 · v6 · 历史未采集"),
			Drift:            demoHistoricalDrift(pipelineID, "dep-inventory-6", "v6", DeploymentEnvironmentProduction),
			Note:             "历史部署：字段类型收敛。",
		},
		{
			ID: "dep-inventory-5", PipelineID: pipelineID, PipelineName: pipelineName, AssetID: assetID,
			Version: "v5", PreviousVersion: "v4",
			GitCommit:      "f49a2b7d0c6e81f35a9d2b5e8c1f4a7d0b3e6c92",
			Image:          "registry.lakeview.local/flink/inventory-mirror:2.3.0-v5",
			Digest:         "sha256:2a7d0f3c6b9e1a4d7f0c3b6e9a2d5f8c1b4e7a0d3f6c9b2e5a8d1f4c7b0e3a08",
			Registry:       "registry.lakeview.local",
			Environment:    DeploymentEnvironmentProduction,
			DeployedBy:     "部署机器人 · lakeview-deployer",
			DeployedAgo:    8 * 24 * time.Hour,
			Approver:       "沈黎 · 供应链数据域 Owner",
			ApprovedBefore: time.Hour,
			ChangeTicket:   "CHG-2026-1035",
			VerifiedAfter:  durationPointer(14 * time.Minute),
			VerifiedBy:     "质量守门人 · 库存对账任务",
			VerifiedNote:   "部署后验证通过。",
			PlanNote:       "月度容量调整。",
			ApplyNote:      "完成首次增量镜像。",
			ConfigDiff: buildConfigDiff("v4", "v5", []ConfigDiffItem{
				demoConfigItem("spec.checkpoint.interval", "Checkpoint 间隔", ConfigCategoryCheckpoint, ConfigChangeModified, "60s", "30s", ConfigRiskLow, "缩短 Checkpoint 间隔。"),
			}, demoDeploymentEvidence("配置差异 · 库存变更镜像 · v4 → v5")),
			DefinitionBefore: definitionV5,
			DefinitionAfter:  definitionV5,
			Performance:      demoHistoricalPerformance("性能影响 · 库存变更镜像 · v5 · 历史未归档"),
			Rollback:         demoHistoricalRollback("回滚证据 · 库存变更镜像 · v5 · 历史未采集"),
			Drift:            demoHistoricalDrift(pipelineID, "dep-inventory-5", "v5", DeploymentEnvironmentProduction),
			Note:             "历史部署：没有定义文本变化。",
		},
	}
	return buildDemoDeployments(seeds, now)
}

func demoPaymentDeployments(assets []Asset, schemas map[string]AssetSchema, index *lineageIndex, now time.Time) []*Deployment {
	const pipelineID = "pl-payment"
	const pipelineName = "支付清结算宽表"
	const assetID = "payment"
	definitionV30 := `INSERT INTO lakeview.dws.payment_wide
SELECT
  p.payment_id,
  p.order_id,
  p.settled_at,
  p.amount,
  p.currency
FROM lakeview.stg.payment_cdc AS p
WHERE p.settled_at >= CURRENT_TIMESTAMP - INTERVAL '5' MINUTE`
	definitionV31 := `INSERT INTO lakeview.dws.payment_wide
SELECT
  p.payment_id,
  p.order_id,
  p.settled_at,
  p.amount,
  p.fee_amount,
  p.currency
FROM lakeview.stg.payment_cdc AS p
WHERE p.settled_at >= CURRENT_TIMESTAMP - INTERVAL '2' MINUTE`
	impact := demoRollbackImpact(index, assetID, demoAssetName(assets, assetID), "回滚影响 · 支付清结算宽表")
	paymentPerformance := buildPerformanceImpact(
		demoPerformanceWindow("before", "部署前窗口", now.Add(-24*time.Hour-30*time.Minute).UTC(), now.Add(-30*time.Minute).UTC(), 144, float64Pointer(196), float64Pointer(8640), float64Pointer(0.1)),
		demoPerformanceWindow("after", "部署后窗口", now.Add(-30*time.Minute).UTC(), now.UTC(), 3, float64Pointer(238), float64Pointer(7920), float64Pointer(0.2)),
		demoDeploymentEvidence("性能影响 · 支付清结算宽表 · 部署后样本不足"),
	)
	drift := buildConfigDrift(pipelineID, "dep-payment-31", "v31", DeploymentEnvironmentProduction, []ConfigDriftItem{
		demoDriftItem("spec.parallelism", "并行度", ConfigCategoryParallelism, "6", "6", DriftMatches, "并行度一致。"),
		demoDriftItem("spec.checkpoint.interval", "Checkpoint 间隔", ConfigCategoryCheckpoint, "10s", "10s", DriftMatches, "Checkpoint 间隔一致。"),
		demoDriftItem("spec.source.connection", "数据源连接", ConfigCategorySource, "kafka://lakeview-payment:9092/topic=payment_events", "kafka://lakeview-payment:9092/topic=payment_events", DriftMatches, "Kafka 连接（不含凭据）一致。"),
		demoDriftItem("spec.source.authReference", "认证引用", ConfigCategoryAuth, "ref://secret/lakeview/prod/payment-kafka#credential=payment-consumer-v4", "", DriftNotCollected, "连接器未暴露实际使用的凭证引用：未采集不能判定为一致。"),
		demoDriftItem("spec.sink.table", "Sink 表", ConfigCategorySink, "starrocks://lakeview/payment_wide", "", DriftNotCollected, "Sink 实际参数未采集。"),
		demoDriftItem("spec.taskManager.memoryMb", "TaskManager 内存", ConfigCategoryResource, "6144", "", DriftNotCollected, "资源配置实际值未采集。"),
	}, "3 项一致、3 项未采集：未采集项不能当作一致，也无法据此判断漂移。", demoDeploymentEvidence("配置漂移 · 支付清结算宽表 · v31"))
	seeds := []demoDeploymentSeed{
		{
			ID: "dep-payment-31", PipelineID: pipelineID, PipelineName: pipelineName, AssetID: assetID,
			Version: "v31", PreviousVersion: "v30",
			GitCommit:      "d0b7f4a1c8e52b936f0d3a6c9e1b4f7a2d5c8e03",
			Image:          "registry.lakeview.local/flink/payment-wide:2.3.0-v31",
			Digest:         "sha256:7f2c9e5a1d8b4f0c6a3e9d2b5f8c1a4e7d0b3f6c9a2e5d8b1f4c7a0e3d6b9f12",
			Registry:       "registry.lakeview.local",
			Environment:    DeploymentEnvironmentProduction,
			DeployedBy:     "部署机器人 · lakeview-deployer",
			DeployedAgo:    30 * time.Minute,
			Approver:       "秦溯 · 财务数据域 Owner",
			ApprovedBefore: 20 * time.Minute,
			ChangeTicket:   "CHG-2026-1191",
			VerifiedAfter:  nil,
			PlanNote:       "变更单 CHG-2026-1191 审批通过。",
			ApplyNote:      "作业已应用 v31 定义；部署后验证尚未执行。",
			ConfigDiff: buildConfigDiff("v30", "v31", []ConfigDiffItem{
				demoConfigItem("spec.checkpoint.interval", "Checkpoint 间隔", ConfigCategoryCheckpoint, ConfigChangeModified, "15s", "10s", ConfigRiskMedium, "降低 Checkpoint 间隔可能增加开销；当前还没有部署后性能样本。"),
			}, demoDeploymentEvidence("配置差异 · 支付清结算宽表 · v30 → v31")),
			DefinitionBefore: definitionV30,
			DefinitionAfter:  definitionV31,
			Performance:      paymentPerformance,
			Rollback: demoRollbackState(
				[]RollbackTarget{{
					DeploymentID:   "dep-payment-30",
					Version:        "v30",
					GitCommitShort: "8c15e2b",
					ArtifactImage:  "registry.lakeview.local/flink/payment-wide:2.3.0-v30",
					ArtifactDigest: "",
					DeployedAt:     demoTime(now, -2*24*time.Hour),
					Verified:       true,
					Eligible:       false,
					Reason:         "该版本的 Artifact 摘要未能在演示镜像仓库中解析：无法确认回滚后运行的是同一构建，因此不可作为回滚目标。",
				}},
				[]RollbackHistoryEntry{},
				impact,
				"当前部署不可回滚：唯一候选版本缺少可解析的 Artifact 摘要；回滚目标不可用不等于回滚已经执行。",
				"回滚证据 · 支付清结算宽表 · v31",
			),
			Drift: drift,
			SchemaChanges: []DeploymentSchemaChange{
				deploymentSchemaChangeFor(assets, schemas, assetID, "scr-payment-fee-amount", "本次部署与 fee_amount 字段变更申请相关：部署已应用，但 Schema 变更仍待审批。"),
			},
			Note: "该部署已应用但未验证：部署后验证证据未采集，性能窗口只有 2 个样本，回滚目标不可用。",
		},
		{
			ID: "dep-payment-30", PipelineID: pipelineID, PipelineName: pipelineName, AssetID: assetID,
			Version: "v30", PreviousVersion: "v29",
			GitCommit:      "8c15e2b7d4a90f31c6e5b8d2a7f0c3e9b1d4a6f8",
			Image:          "registry.lakeview.local/flink/payment-wide:2.3.0-v30",
			Digest:         "sha256:1c5f8a2d7b0e4f9c3a6d1b8f5c2e7a0d4f9b3e6c8a1d5f2b7e0c4a9d6f3b1e07",
			Registry:       "registry.lakeview.local",
			Environment:    DeploymentEnvironmentProduction,
			DeployedBy:     "部署机器人 · lakeview-deployer",
			DeployedAgo:    2 * 24 * time.Hour,
			Approver:       "秦溯 · 财务数据域 Owner",
			ApprovedBefore: 40 * time.Minute,
			ChangeTicket:   "CHG-2026-1122",
			VerifiedAfter:  durationPointer(22 * time.Minute),
			VerifiedBy:     "质量守门人 · 清结算对账任务",
			VerifiedNote:   "部署后验证通过：清结算对账无差异。",
			PlanNote:       "变更单 CHG-2026-1122 审批通过。",
			ApplyNote:      "结算窗口从 10 分钟调整为 5 分钟。",
			ConfigDiff: buildConfigDiff("v29", "v30", []ConfigDiffItem{
				demoConfigItem("spec.source.connection", "数据源连接", ConfigCategorySource, ConfigChangeModified, "kafka://lakeview-payment-1:9092/topic=payment_events", "kafka://lakeview-payment:9092/topic=payment_events", ConfigRiskMedium, "切换 Kafka 集群地址：需要确认消费位点迁移。"),
			}, demoDeploymentEvidence("配置差异 · 支付清结算宽表 · v29 → v30")),
			DefinitionBefore: definitionV30,
			DefinitionAfter:  definitionV30,
			Performance:      demoHistoricalPerformance("性能影响 · 支付清结算宽表 · v30 · 历史未归档"),
			Rollback:         demoHistoricalRollback("回滚证据 · 支付清结算宽表 · v30 · 历史未采集"),
			Drift:            demoHistoricalDrift(pipelineID, "dep-payment-30", "v30", DeploymentEnvironmentProduction),
			Note:             "历史部署：没有定义文本变化。",
		},
	}
	return buildDemoDeployments(seeds, now)
}

func demoArchiveDeployments(assets []Asset, schemas map[string]AssetSchema, index *lineageIndex, now time.Time) []*Deployment {
	const pipelineID = "pl-archive"
	const pipelineName = "历史订单归档"
	const assetID = "archive"
	definitionV18 := `INSERT INTO lakeview.ods.order_archive
SELECT
  o.order_id,
  o.event_time,
  o.customer_id,
  o.amount,
  o.order_day
FROM lakeview.ods.fact_orders AS o
WHERE o.order_day < DATE_ADD(CURRENT_DATE, INTERVAL -180 DAY)`
	definitionV19 := `INSERT INTO lakeview.ods.order_archive
SELECT
  o.order_id,
  o.event_time,
  o.customer_id,
  o.amount,
  o.order_day
FROM lakeview.ods.fact_orders AS o
WHERE o.order_day < DATE_ADD(CURRENT_DATE, INTERVAL -365 DAY)`
	definitionV17 := `INSERT INTO lakeview.ods.order_archive
SELECT
  o.order_id,
  o.event_time,
  o.customer_id,
  o.order_day
FROM lakeview.ods.fact_orders AS o
WHERE o.order_day < DATE_ADD(CURRENT_DATE, INTERVAL -180 DAY)`
	impact := demoRollbackImpact(index, assetID, "", "回滚影响 · 历史订单归档")
	archivePerformance := buildPerformanceImpact(
		demoPerformanceWindow("before", "部署前窗口", now.Add(-12*24*time.Hour).UTC(), now.Add(-11*24*time.Hour).UTC(), 144, float64Pointer(1240), float64Pointer(2400), float64Pointer(0)),
		demoPerformanceWindow("after", "部署后窗口", now.Add(-11*24*time.Hour).UTC(), now.UTC(), 0, nil, nil, nil),
		demoDeploymentEvidence("性能影响 · 历史订单归档 · 链路已暂停"),
	)
	drift := buildConfigDrift(pipelineID, "dep-archive-19", "v19", DeploymentEnvironmentProduction, []ConfigDriftItem{
		demoDriftItem("spec.parallelism", "并行度", ConfigCategoryParallelism, "2", "", DriftNotCollected, "链路已暂停：实际并行度未采集。"),
		demoDriftItem("spec.checkpoint.interval", "Checkpoint 间隔", ConfigCategoryCheckpoint, "60s", "", DriftNotCollected, "链路已暂停：实际 Checkpoint 间隔未采集。"),
		demoDriftItem("spec.source.connection", "数据源连接", ConfigCategorySource, "oracle://archive-db:1521/ORDERS", "", DriftNotCollected, "链路已暂停：实际连接未采集。"),
		demoDriftItem("spec.sink.table", "Sink 表", ConfigCategorySink, "iceberg://lakeview/ods/order_archive", "", DriftNotCollected, "链路已暂停：实际 Sink 参数未采集。"),
	}, "链路已暂停：实际运行值全部未采集，无法判定是否漂移；未采集不等于一致。", demoDeploymentEvidence("配置漂移 · 历史订单归档 · v19"))
	successAt := now.Add(-17 * 24 * time.Hour).UTC()
	failedRequested := now.Add(-2 * 24 * time.Hour).UTC()
	failedCompleted := failedRequested.Add(6 * time.Minute)
	history := []RollbackHistoryEntry{
		{
			RollbackID:       "rb-archive-2",
			Result:           RollbackResultFailed,
			ResultLabel:      RollbackResultLabel(RollbackResultFailed),
			RequestedAt:      &failedRequested,
			CompletedAt:      &failedCompleted,
			FromVersion:      "v19",
			ToVersion:        "v18",
			FromDeploymentID: "dep-archive-19",
			ToDeploymentID:   "dep-archive-18",
			Operator:         "平台值班工程师 · 周航",
			Approver:         "归档治理 Owner · 何敏",
			FailureReason:    "目标版本 Artifact 拉取失败（演示）：registry 返回 404，回滚未生效，当前仍运行 v19。",
			Note:             "回滚失败后未自动重试，需要先恢复镜像再重新提交申请。",
			Evidence:         demoDeploymentEvidence("回滚历史 · 历史订单归档 · 失败"),
		},
		{
			RollbackID:       "rb-archive-1",
			Result:           RollbackResultSucceeded,
			ResultLabel:      RollbackResultLabel(RollbackResultSucceeded),
			RequestedAt:      &successAt,
			CompletedAt:      demoTime(now, -17*24*time.Hour+4*time.Minute),
			FromVersion:      "v18",
			ToVersion:        "v17",
			FromDeploymentID: "dep-archive-18",
			ToDeploymentID:   "dep-archive-17",
			Operator:         "平台值班工程师 · 周航",
			Approver:         "归档治理 Owner · 何敏",
			Note:             "回滚成功：归档窗口从 365 天恢复到 180 天，并补跑缺失分区。",
			Evidence:         demoDeploymentEvidence("回滚历史 · 历史订单归档 · 成功"),
		},
	}
	seeds := []demoDeploymentSeed{
		{
			ID: "dep-archive-19", PipelineID: pipelineID, PipelineName: pipelineName, AssetID: assetID,
			Version: "v19", PreviousVersion: "v18",
			GitCommit:      "6e3a9f2c5b8d1a47e0c6b3f9a2d5e8c1b4f7a0d6",
			Image:          "registry.lakeview.local/flink/order-archive:2.3.0-v19",
			Digest:         "sha256:5b0e3c8a1d6f9b2e5c8a1d4f7b0e3c6a9d2f5b8e1c4a7d0f3b6e9c2a5d8f1b04",
			Registry:       "registry.lakeview.local",
			Environment:    DeploymentEnvironmentProduction,
			DeployedBy:     "部署机器人 · lakeview-deployer",
			DeployedAgo:    11 * 24 * time.Hour,
			Approver:       "何敏 · 归档治理 Owner",
			ApprovedBefore: 2 * time.Hour,
			ChangeTicket:   "CHG-2026-1105",
			VerifiedAfter:  durationPointer(40 * time.Minute),
			VerifiedBy:     "质量守门人 · 归档分区校验",
			VerifiedNote:   "部署后验证通过：归档分区覆盖与行数校验通过。",
			PlanNote:       "变更单 CHG-2026-1105 审批通过。",
			ApplyNote:      "归档窗口由 180 天调整为 365 天；随后链路进入暂停状态。",
			ConfigDiff: buildConfigDiff("v18", "v19", []ConfigDiffItem{
				demoConfigItem("spec.archive.windowDays", "归档窗口（天）", ConfigCategorySink, ConfigChangeModified, "180", "365", ConfigRiskHigh, "归档窗口翻倍会显著增加单次扫描与写入量，需要评估对象存储与 Oracle 读取配额。"),
				demoConfigItem("spec.parallelism", "并行度", ConfigCategoryParallelism, ConfigChangeModified, "4", "2", ConfigRiskMedium, "并行度下调会降低归档吞吐，运维窗口可能被拉长。"),
			}, demoDeploymentEvidence("配置差异 · 历史订单归档 · v18 → v19")),
			DefinitionBefore: definitionV18,
			DefinitionAfter:  definitionV19,
			Performance:      archivePerformance,
			Rollback: demoRollbackState(
				[]RollbackTarget{{
					DeploymentID:   "dep-archive-18",
					Version:        "v18",
					GitCommitShort: "2f7b0e4",
					ArtifactImage:  "registry.lakeview.local/flink/order-archive:2.3.0-v18",
					ArtifactDigest: "",
					DeployedAt:     demoTime(now, -18*24*time.Hour),
					Verified:       true,
					Eligible:       false,
					Reason:         "最近一次回滚到该版本失败：Artifact 摘要在演示仓库中缺失，需先恢复镜像再重新评估。",
				}},
				history,
				impact,
				"该链路有 2 条历史回滚记录（1 次成功、1 次失败）；最近一次回滚失败，当前没有可用回滚目标。",
				"回滚证据 · 历史订单归档 · v19",
			),
			Drift:         drift,
			SchemaChanges: []DeploymentSchemaChange{},
			Note:          "链路已暂停：性能窗口没有部署后样本，配置漂移全部未采集，回滚历史包含一次成功与一次失败。",
		},
		{
			ID: "dep-archive-18", PipelineID: pipelineID, PipelineName: pipelineName, AssetID: assetID,
			Version: "v18", PreviousVersion: "v17",
			GitCommit:      "2f7b0e4c9a1d6f3b8e5c2a7d0f4b9e6c3a8d1f57",
			Image:          "registry.lakeview.local/flink/order-archive:2.3.0-v18",
			Digest:         "sha256:8c1f4b7e0a3d6f9c2b5e8a1d4f7b0c3e6a9d2f5b8c1e4a7d0f3b6c9e2a5d8f10",
			Registry:       "registry.lakeview.local",
			Environment:    DeploymentEnvironmentProduction,
			DeployedBy:     "部署机器人 · lakeview-deployer",
			DeployedAgo:    18 * 24 * time.Hour,
			Approver:       "何敏 · 归档治理 Owner",
			ApprovedBefore: time.Hour,
			ChangeTicket:   "CHG-2026-1058",
			VerifiedAfter:  durationPointer(35 * time.Minute),
			VerifiedBy:     "质量守门人 · 归档分区校验",
			VerifiedNote:   "部署后验证通过。",
			PlanNote:       "变更单 CHG-2026-1058 审批通过。",
			ApplyNote:      "并行度由 2 提升到 4。",
			ConfigDiff: buildConfigDiff("v17", "v18", []ConfigDiffItem{
				demoConfigItem("spec.parallelism", "并行度", ConfigCategoryParallelism, ConfigChangeModified, "2", "4", ConfigRiskLow, "并行度提升以缩短归档窗口。"),
			}, demoDeploymentEvidence("配置差异 · 历史订单归档 · v17 → v18")),
			DefinitionBefore: definitionV17,
			DefinitionAfter:  definitionV18,
			Performance:      demoHistoricalPerformance("性能影响 · 历史订单归档 · v18 · 历史未归档"),
			Rollback:         demoHistoricalRollback("回滚证据 · 历史订单归档 · v18 · 历史未采集"),
			Drift:            demoHistoricalDrift(pipelineID, "dep-archive-18", "v18", DeploymentEnvironmentProduction),
			Note:             "历史部署：被一次成功回滚恢复到的版本。",
		},
		{
			ID: "dep-archive-17", PipelineID: pipelineID, PipelineName: pipelineName, AssetID: assetID,
			Version: "v17", PreviousVersion: "v16",
			GitCommit:      "b0e4d7a9c2f5b8e1d4a7c0f3b6e9d2a5c8f1b4e60",
			Image:          "registry.lakeview.local/flink/order-archive:2.3.0-v17",
			Digest:         "sha256:3d6a9c2f5b8e1a4d7f0c3b6e9a2d5f8c1b4e7a0d3f6c9b2e5a8d1f4c7b0e3a06",
			Registry:       "registry.lakeview.local",
			Environment:    DeploymentEnvironmentProduction,
			DeployedBy:     "部署机器人 · lakeview-deployer",
			DeployedAgo:    24 * 24 * time.Hour,
			Approver:       "何敏 · 归档治理 Owner",
			ApprovedBefore: 45 * time.Minute,
			ChangeTicket:   "CHG-2026-1002",
			VerifiedAfter:  durationPointer(30 * time.Minute),
			VerifiedBy:     "质量守门人 · 归档分区校验",
			VerifiedNote:   "部署后验证通过。",
			PlanNote:       "变更单 CHG-2026-1002 审批通过。",
			ApplyNote:      "增加 amount 列。",
			ConfigDiff: buildConfigDiff("v16", "v17", []ConfigDiffItem{
				demoConfigItem("spec.sink.table", "Sink 表", ConfigCategorySink, ConfigChangeModified, "iceberg://lakeview/ods/order_archive_v1", "iceberg://lakeview/ods/order_archive", ConfigRiskMedium, "Sink 表切换：下游读取方必须同步切换。"),
			}, demoDeploymentEvidence("配置差异 · 历史订单归档 · v16 → v17")),
			DefinitionBefore: definitionV17,
			DefinitionAfter:  definitionV17,
			Performance:      demoHistoricalPerformance("性能影响 · 历史订单归档 · v17 · 历史未归档"),
			Rollback:         demoHistoricalRollback("回滚证据 · 历史订单归档 · v17 · 历史未采集"),
			Drift:            demoHistoricalDrift(pipelineID, "dep-archive-17", "v17", DeploymentEnvironmentProduction),
			Note:             "历史部署：没有定义文本变化。",
		},
		{
			ID: "dep-archive-16", PipelineID: pipelineID, PipelineName: pipelineName, AssetID: assetID,
			Version: "v16", PreviousVersion: "v15",
			GitCommit:      "9a2c5e8b1d4f7a0c3e6b9d2f5a8c1e4b7d0f3a69",
			Image:          "registry.lakeview.local/flink/order-archive:2.3.0-v16",
			Digest:         "sha256:0f3b6e9c2a5d8f1b4e7a0c3d6f9b2e5a8c1d4f7b0e3a6c9d2f5b8e1a4c7d0f03",
			Registry:       "registry.lakeview.local",
			Environment:    DeploymentEnvironmentProduction,
			DeployedBy:     "部署机器人 · lakeview-deployer",
			DeployedAgo:    32 * 24 * time.Hour,
			Approver:       "何敏 · 归档治理 Owner",
			ApprovedBefore: time.Hour,
			ChangeTicket:   "CHG-2026-0944",
			VerifiedAfter:  durationPointer(20 * time.Minute),
			VerifiedBy:     "质量守门人 · 归档分区校验",
			VerifiedNote:   "部署后验证通过。",
			PlanNote:       "月度归档任务扩容。",
			ApplyNote:      "初始归档作业上线。",
			ConfigDiff: buildConfigDiff("v15", "v16", []ConfigDiffItem{
				demoConfigItem("spec.parallelism", "并行度", ConfigCategoryParallelism, ConfigChangeAdded, "", "2", ConfigRiskLow, "新增并行度设置。"),
			}, demoDeploymentEvidence("配置差异 · 历史订单归档 · v15 → v16")),
			DefinitionBefore: definitionV17,
			DefinitionAfter:  definitionV17,
			Performance:      demoHistoricalPerformance("性能影响 · 历史订单归档 · v16 · 历史未归档"),
			Rollback:         demoHistoricalRollback("回滚证据 · 历史订单归档 · v16 · 历史未采集"),
			Drift:            demoHistoricalDrift(pipelineID, "dep-archive-16", "v16", DeploymentEnvironmentProduction),
			Note:             "历史部署：没有定义文本变化。",
		},
	}
	return buildDemoDeployments(seeds, now)
}

func buildDemoDeployments(seeds []demoDeploymentSeed, now time.Time) []*Deployment {
	deployments := make([]*Deployment, 0, len(seeds))
	for _, seed := range seeds {
		deployments = append(deployments, buildDemoDeployment(seed, now))
	}
	return deployments
}

func durationPointer(value time.Duration) *time.Duration {
	return &value
}

// ---------------------------------------------------------------------------
// State 接口
// ---------------------------------------------------------------------------

// deploymentPipelineExistsLocked 判断链路是否存在于当前运行时快照（调用方必须已持有锁）。
// 它只用于区分「未知链路」与「已知但尚无部署历史」两种情况。
func (s *State) deploymentPipelineExistsLocked(pipelineID string) bool {
	for _, pipeline := range s.snapshot.Pipelines {
		if pipeline.ID == pipelineID {
			return true
		}
	}
	return false
}

// PipelineDeployments 返回单条链路的部署列表 Collection[DeploymentSummary]。
// limit 只截断列表；未知链路返回 ErrDeploymentPipelineUnknown（handler 映射为 404）。
func (s *State) PipelineDeployments(pipelineID string, limit int) (Collection[DeploymentSummary], error) {
	pipelineID = strings.TrimSpace(pipelineID)
	if limit < MinDeploymentLimit || limit > MaxDeploymentLimit {
		return Collection[DeploymentSummary]{}, fmt.Errorf("limit 必须是 %d 到 %d 之间的整数：%w", MinDeploymentLimit, MaxDeploymentLimit, ErrDeploymentQueryInvalid)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.deployments == nil {
		return Collection[DeploymentSummary]{}, ErrDeploymentPipelineUnknown
	}
	deployments, ok := s.deployments.byPipeline[pipelineID]
	if !ok || len(deployments) == 0 {
		if s.deploymentPipelineExistsLocked(pipelineID) {
			// 链路刚创建但还没有部署记录：空集合比 not-connected 更准确。
			collection := NewCollection([]DeploymentSummary{}, demoDeploymentEvidence("部署列表 · "+pipelineID+" · 空集合"))
			collection.Reason = "该链路当前还没有部署历史：创建链路不等于产生部署记录。"
			return collection, nil
		}
		return Collection[DeploymentSummary]{}, ErrDeploymentPipelineUnknown
	}
	if len(deployments) > limit {
		deployments = deployments[:limit]
	}
	items := make([]DeploymentSummary, 0, len(deployments))
	for _, deployment := range deployments {
		items = append(items, deployment.summary())
	}
	return NewCollection(items, demoDeploymentEvidence("部署列表 · "+deployments[0].PipelineName)), nil
}

// DeploymentDetailByID 返回单个部署的完整明细 Record[DeploymentDetail]。
func (s *State) DeploymentDetailByID(id string) (Record[DeploymentDetail], error) {
	id = strings.TrimSpace(id)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.deployments == nil {
		return Record[DeploymentDetail]{}, ErrDeploymentUnknown
	}
	deployment, ok := s.deployments.byID[id]
	if !ok {
		return Record[DeploymentDetail]{}, ErrDeploymentUnknown
	}
	detail := deployment.detail()
	return NewRecord(&detail, detail.Evidence), nil
}

// PipelineConfigDrift 返回链路当前已应用部署的配置漂移 Record[ConfigDrift]。
// 未知链路返回 ErrDeploymentPipelineUnknown；链路存在但没有已应用部署时返回 not-collected。
func (s *State) PipelineConfigDrift(pipelineID string) (Record[ConfigDrift], error) {
	pipelineID = strings.TrimSpace(pipelineID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.deployments == nil {
		return Record[ConfigDrift]{}, ErrDeploymentPipelineUnknown
	}
	deployments, ok := s.deployments.byPipeline[pipelineID]
	if !ok || len(deployments) == 0 {
		if s.deploymentPipelineExistsLocked(pipelineID) {
			record, err := NewMissingRecord[ConfigDrift](
				DataStateNotCollected,
				"该链路当前还没有部署历史：没有已应用部署，也没有实际运行值可对比。",
				demoDeploymentEvidence("配置漂移 · "+pipelineID+" · 没有部署历史"),
			)
			if err != nil {
				return Record[ConfigDrift]{}, err
			}
			return record, nil
		}
		return Record[ConfigDrift]{}, ErrDeploymentPipelineUnknown
	}
	for _, deployment := range deployments {
		if deployment.Status.Applied.State != DeploymentPhaseStateCompleted {
			continue
		}
		drift := cloneConfigDrift(deployment.Drift)
		if drift.State == DataStateCollected {
			return NewRecord(&drift, drift.Evidence), nil
		}
		record, err := NewMissingRecord[ConfigDrift](DataStateNotCollected, drift.Reason, drift.Evidence)
		if err != nil {
			return Record[ConfigDrift]{}, err
		}
		return record, nil
	}
	record, err := NewMissingRecord[ConfigDrift](
		DataStateNotCollected,
		"该链路当前没有已应用部署：没有实际运行值可对比，无法判断配置漂移。",
		demoDeploymentEvidence("配置漂移 · "+pipelineID+" · 没有已应用部署"),
	)
	if err != nil {
		return Record[ConfigDrift]{}, err
	}
	return record, nil
}

// DeploymentRollbackRequests 返回已登记的回滚申请副本，供测试与后续审批页使用。
func (s *State) DeploymentRollbackRequests() []DeploymentRollbackRequest {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.deployments == nil {
		return []DeploymentRollbackRequest{}
	}
	out := make([]DeploymentRollbackRequest, len(s.deployments.rollbackRequests))
	for index, request := range s.deployments.rollbackRequests {
		out[index] = cloneDeploymentRollbackRequest(request)
	}
	return out
}

// CreateDeploymentRollbackRequest 登记一条待审批回滚申请。
// 它不会执行回滚、不会切换 Artifact，也不会把 executed 置为 true。
func (s *State) CreateDeploymentRollbackRequest(id string, input DeploymentRollbackRequestInput) (DeploymentRollbackRequest, error) {
	id = strings.TrimSpace(id)
	input.TargetDeploymentID = strings.TrimSpace(input.TargetDeploymentID)
	input.Reason = strings.TrimSpace(input.Reason)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deployments == nil {
		return DeploymentRollbackRequest{}, ErrDeploymentUnknown
	}
	deployment, ok := s.deployments.byID[id]
	if !ok {
		return DeploymentRollbackRequest{}, ErrDeploymentUnknown
	}
	if input.TargetDeploymentID == "" {
		return DeploymentRollbackRequest{}, fmt.Errorf("targetDeploymentId 不能为空：%w", ErrDeploymentRequestInvalid)
	}
	if len([]rune(input.Reason)) > DeploymentMaxReasonRunes {
		return DeploymentRollbackRequest{}, fmt.Errorf("reason 不能超过 %d 个字符：%w", DeploymentMaxReasonRunes, ErrDeploymentRequestInvalid)
	}
	if input.TargetDeploymentID == deployment.ID {
		return DeploymentRollbackRequest{}, fmt.Errorf("目标部署 %q 与当前部署相同，无需回滚：%w", input.TargetDeploymentID, ErrDeploymentRequestInvalid)
	}
	// 新链路自增序号：申请 ID 必须稳定且可追溯。
	history := s.deployments.byPipeline[deployment.PipelineID]
	var target *Deployment
	for _, candidate := range history {
		if candidate.ID == input.TargetDeploymentID {
			target = candidate
			break
		}
	}
	if target == nil {
		return DeploymentRollbackRequest{}, fmt.Errorf("目标部署 %q 不在链路 %q 的部署历史中：%w", input.TargetDeploymentID, deployment.PipelineID, ErrDeploymentRequestInvalid)
	}
	if deployment.Status.Applied.State != DeploymentPhaseStateCompleted {
		return DeploymentRollbackRequest{}, fmt.Errorf("部署 %q 尚未应用（当前阶段 %q），不能登记回滚申请：%w", deployment.ID, deploymentStatusStageLabel(deployment.Status), ErrDeploymentRequestInvalid)
	}
	var rollbackTarget *RollbackTarget
	for index := range deployment.Rollback.Targets {
		if deployment.Rollback.Targets[index].DeploymentID == target.ID {
			rollbackTarget = &deployment.Rollback.Targets[index]
			break
		}
	}
	if rollbackTarget == nil {
		return DeploymentRollbackRequest{}, fmt.Errorf("目标部署 %q 不在部署 %q 的回滚目标清单中：%w", target.ID, deployment.ID, ErrDeploymentRequestInvalid)
	}
	if !rollbackTarget.Eligible {
		return DeploymentRollbackRequest{}, fmt.Errorf("目标部署 %q 当前不可回滚：%s：%w", target.ID, rollbackTarget.Reason, ErrDeploymentRequestInvalid)
	}
	if !deployment.Rollback.RequiresApproval {
		return DeploymentRollbackRequest{}, errors.New("回滚申请必须要求审批，当前部署的回滚证据被错误配置")
	}
	s.deployments.rollbackSeq++
	now := time.Now().UTC()
	request := DeploymentRollbackRequest{
		RequestID:          fmt.Sprintf("rbreq-%s-%d", deployment.ID, s.deployments.rollbackSeq),
		DeploymentID:       deployment.ID,
		PipelineID:         deployment.PipelineID,
		PipelineName:       deployment.PipelineName,
		CurrentVersion:     deployment.Version,
		TargetDeploymentID: target.ID,
		TargetVersion:      target.Version,
		Reason:             input.Reason,
		RequestedAt:        now,
		RequiresApproval:   true,
		Executed:           false,
		State:              DeploymentRollbackRequestPending,
		Impact:             cloneRollbackImpact(deployment.Rollback.Impact),
		RiskNotes:          deploymentRollbackRiskNotes(),
		Note:               DeploymentRollbackPendingNote,
		Evidence:           demoDeploymentEvidence(fmt.Sprintf("回滚申请 · %s · %s → %s", deployment.PipelineName, deployment.Version, target.Version)),
	}
	s.deployments.rollbackRequests = append(s.deployments.rollbackRequests, cloneDeploymentRollbackRequest(request))
	return cloneDeploymentRollbackRequest(request), nil
}

// deploymentStatusStageLabel 返回可读的阶段描述，用于 400 原因中说明当前阶段。
func deploymentStatusStageLabel(status DeploymentStatus) string {
	if !status.Stage.Valid() {
		return "未知阶段"
	}
	return DeploymentPhaseLabel(status.Stage)
}

func deploymentRollbackRiskNotes() []string {
	return []string{
		"只登记申请：不会执行回滚、不会切换 Artifact、不会回退配置或重启任务。",
		DeploymentRollbackRiskNote,
		"回滚会改变下游读到的数据版本与表结构；下游缓存、仪表盘与导出任务可能短时间读到新旧两个版本。",
		"回滚后必须重新做部署后验证；未验证的回滚仍按「已应用但未验证」展示。",
		"回滚失败不会自动重试：需要先修复 Artifact 或配置，再重新提交申请。",
	}
}

func cloneDeploymentRollbackRequest(in DeploymentRollbackRequest) DeploymentRollbackRequest {
	out := in
	out.Impact = cloneRollbackImpact(in.Impact)
	out.RiskNotes = append([]string{}, in.RiskNotes...)
	return out
}
