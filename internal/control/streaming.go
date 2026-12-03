package control

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 本文件实现路线图 5.3.2「流处理正确性与可恢复性细节」的控制面领域模型。
// 约定：
//   - 全部区块都通过独立 GET/POST 返回 Record[T]，不进入 2 秒一次的 SSE 快照；
//   - 演示数据统一使用 origin=demo、source=内置流处理演示数据、observedAt 为空、
//     isEstimate=true，并在每一块的 window 中写明真实产生方式（未调用 Kafka AdminClient、
//     未读取 Flink 运行时、未连接 CDC 位点表），不得伪装成 API 采集；
//   - 配置意图（例如 offset 提交策略、两阶段提交）与已验证证据（是否做过端到端幂等验证、
//     最近验证时间与方式）在 ExactlyOnceCoverage 中分列，总判定绝不允许把配置当成已验证；
//   - 重放只做影响分析并登记待审批申请（requiresApproval=true、executed=false、state=pending），
//     不执行任何重放、不回写位点、不修改运行历史（路线图 3.3、3.5、12.3、10.4）；
//   - 每个区块带独立的 collected 标记与证据；paused 链路的区块必须写明未采集原因。

// ---------------------------------------------------------------------------
// 枚举
// ---------------------------------------------------------------------------

// StreamingOperationalState 是链路流处理形态的最小分类，便于前端选择提示语气。
type StreamingOperationalState string

const (
	StreamingStateHealthy        StreamingOperationalState = "healthy"
	StreamingStateLagRising      StreamingOperationalState = "lag-rising"
	StreamingStateWatermarkDelay StreamingOperationalState = "watermark-delay"
	StreamingStateBackpressure   StreamingOperationalState = "backpressure"
	StreamingStatePaused         StreamingOperationalState = "paused"
)

// Valid 判断流处理形态是否属于受支持枚举。
func (s StreamingOperationalState) Valid() bool {
	return oneOf(string(s),
		string(StreamingStateHealthy),
		string(StreamingStateLagRising),
		string(StreamingStateWatermarkDelay),
		string(StreamingStateBackpressure),
		string(StreamingStatePaused),
	)
}

// SourcePositionType 说明 CDC 位点类型；不同类型使用不同的位点字段。
type SourcePositionType string

const (
	SourcePositionPostgresWAL SourcePositionType = "postgres-wal"
	SourcePositionMySQLBinlog SourcePositionType = "mysql-binlog"
	SourcePositionKafkaOffset SourcePositionType = "kafka-offset"
)

// Valid 判断位点类型是否属于受支持枚举。
func (t SourcePositionType) Valid() bool {
	return t == SourcePositionPostgresWAL || t == SourcePositionMySQLBinlog || t == SourcePositionKafkaOffset
}

// CheckpointStatus 是 checkpoint 的状态机取值。
type CheckpointStatus string

const (
	CheckpointStatusCompleted  CheckpointStatus = "completed"
	CheckpointStatusFailed     CheckpointStatus = "failed"
	CheckpointStatusTimeout    CheckpointStatus = "timeout"
	CheckpointStatusAborted    CheckpointStatus = "aborted"
	CheckpointStatusInProgress CheckpointStatus = "in-progress"
)

// CheckpointStatuses 按“成功 → 进行中 → 失败 / 超时 / 放弃”的顺序列出全部状态。
func CheckpointStatuses() []CheckpointStatus {
	return []CheckpointStatus{
		CheckpointStatusCompleted,
		CheckpointStatusInProgress,
		CheckpointStatusFailed,
		CheckpointStatusTimeout,
		CheckpointStatusAborted,
	}
}

// Valid 判断 checkpoint 状态是否属于受支持枚举。
func (s CheckpointStatus) Valid() bool {
	for _, status := range CheckpointStatuses() {
		if status == s {
			return true
		}
	}
	return false
}

// Faulted 表示该 checkpoint 属于“失败类”状态：失败、超时或放弃。
// 进行中既不算成功也不算失败，因此不会打断连续失败计数，也不会把计数清零。
func (s CheckpointStatus) Faulted() bool {
	return s == CheckpointStatusFailed || s == CheckpointStatusTimeout || s == CheckpointStatusAborted
}

// ExactlyOnceStage 是 exactly-once 覆盖矩阵的链路段。
type ExactlyOnceStage string

const (
	ExactlyOnceStageSource   ExactlyOnceStage = "source"
	ExactlyOnceStageOperator ExactlyOnceStage = "operator"
	ExactlyOnceStageSink     ExactlyOnceStage = "sink"
)

// Valid 判断链路段是否属于受支持枚举。
func (s ExactlyOnceStage) Valid() bool {
	return s == ExactlyOnceStageSource || s == ExactlyOnceStageOperator || s == ExactlyOnceStageSink
}

// ExactlyOnceVerdict 是 exactly-once 覆盖的总判定。
// 四个状态严格区分“只有配置”和“已被验证”：
//   - verified：每一段都有配置意图且每一段都有验证证据；
//   - partial：至少一段有验证证据，但不是全部；
//   - configured-only：每一段都记录了配置意图，但没有任何验证证据；
//   - unverified：没有链路段，或存在既无配置意图也无验证证据的段。
type ExactlyOnceVerdict string

const (
	ExactlyOnceVerdictVerified       ExactlyOnceVerdict = "verified"
	ExactlyOnceVerdictPartial        ExactlyOnceVerdict = "partial"
	ExactlyOnceVerdictConfiguredOnly ExactlyOnceVerdict = "configured-only"
	ExactlyOnceVerdictUnverified     ExactlyOnceVerdict = "unverified"
)

// ExactlyOnceVerdicts 按从强到弱的顺序列出全部判定。
func ExactlyOnceVerdicts() []ExactlyOnceVerdict {
	return []ExactlyOnceVerdict{
		ExactlyOnceVerdictVerified,
		ExactlyOnceVerdictPartial,
		ExactlyOnceVerdictConfiguredOnly,
		ExactlyOnceVerdictUnverified,
	}
}

// Valid 判断判定是否属于受支持枚举。
func (v ExactlyOnceVerdict) Valid() bool {
	for _, verdict := range ExactlyOnceVerdicts() {
		if verdict == v {
			return true
		}
	}
	return false
}

// BackpressureLevel 是整体反压等级。
type BackpressureLevel string

const (
	BackpressureLevelOK       BackpressureLevel = "ok"
	BackpressureLevelLow      BackpressureLevel = "low"
	BackpressureLevelHigh     BackpressureLevel = "high"
	BackpressureLevelCritical BackpressureLevel = "critical"
)

// Valid 判断反压等级是否属于受支持枚举。
func (l BackpressureLevel) Valid() bool {
	return l == BackpressureLevelOK || l == BackpressureLevelLow || l == BackpressureLevelHigh || l == BackpressureLevelCritical
}

// ReplaySource 是重放起点类型；本步骤只登记申请，不执行重放。
type ReplaySource string

const (
	ReplaySourceOffset    ReplaySource = "offset"
	ReplaySourceSavepoint ReplaySource = "savepoint"
)

// ReplaySources 列出全部重放起点。
func ReplaySources() []ReplaySource {
	return []ReplaySource{ReplaySourceOffset, ReplaySourceSavepoint}
}

// Valid 判断重放起点是否属于受支持枚举。
func (s ReplaySource) Valid() bool {
	return s == ReplaySourceOffset || s == ReplaySourceSavepoint
}

// ReplayRequestState 是重放申请的状态；本步骤只会产生 pending。
type ReplayRequestState string

// ReplayRequestStatePending 表示申请已登记、等待人工审批，尚未执行。
const ReplayRequestStatePending ReplayRequestState = "pending"

// RestoreDrillResult 是恢复演练结果。
type RestoreDrillResult string

const (
	RestoreDrillSucceeded RestoreDrillResult = "succeeded"
	RestoreDrillFailed    RestoreDrillResult = "failed"
	RestoreDrillNotRun    RestoreDrillResult = "not-run"
)

// Valid 判断恢复演练结果是否属于受支持枚举。
func (r RestoreDrillResult) Valid() bool {
	return r == RestoreDrillSucceeded || r == RestoreDrillFailed || r == RestoreDrillNotRun
}

// DuplicateWriteRisk 是重放影响的重复写入风险等级。
type DuplicateWriteRisk string

const (
	DuplicateWriteRiskLow     DuplicateWriteRisk = "low"
	DuplicateWriteRiskMedium  DuplicateWriteRisk = "medium"
	DuplicateWriteRiskHigh    DuplicateWriteRisk = "high"
	DuplicateWriteRiskUnknown DuplicateWriteRisk = "unknown"
)

// ExactlyOnceStages 按 source → operator → sink 的顺序列出链路段。
func ExactlyOnceStages() []ExactlyOnceStage {
	return []ExactlyOnceStage{ExactlyOnceStageSource, ExactlyOnceStageOperator, ExactlyOnceStageSink}
}

// ---------------------------------------------------------------------------
// 区块包装：每块独立 collected 标记 + 证据
// ---------------------------------------------------------------------------

// StreamingBlock 是流处理正确性聚合中的单个区块。
// Collected=false 时 Value 必须为 nil，Reason 必须说明为什么没有采集，
// 不能用零值对象冒充已采集。
type StreamingBlock[T any] struct {
	Collected bool         `json:"collected"`
	Reason    string       `json:"reason,omitempty"`
	Value     *T           `json:"value"`
	Evidence  EvidenceMeta `json:"evidence"`
}

// Available 表示该区块是否真的带有可用数据。
func (b StreamingBlock[T]) Available() bool {
	return b.Collected && b.Value != nil
}

func collectedBlock[T any](value T, evidence EvidenceMeta) StreamingBlock[T] {
	payload := value
	return StreamingBlock[T]{Collected: true, Value: &payload, Evidence: evidence}
}

func missingBlock[T any](reason string, evidence EvidenceMeta) StreamingBlock[T] {
	return StreamingBlock[T]{Collected: false, Reason: strings.TrimSpace(reason), Value: nil, Evidence: evidence}
}

// ---------------------------------------------------------------------------
// 领域模型：lag、位点、watermark、checkpoint、savepoint、反压、EO、DLQ
// ---------------------------------------------------------------------------

// ConsumerLagPartition 是单个分区的位点与积压。
type ConsumerLagPartition struct {
	PartitionID     int   `json:"partitionId"`
	Offset          int64 `json:"offset"`
	CommittedOffset int64 `json:"committedOffset"`
	Lag             int64 `json:"lag"`
	IsMaxLag        bool  `json:"isMaxLag"`
}

// ConsumerLag 是按分区汇总的消费积压。
type ConsumerLag struct {
	Topic             string                 `json:"topic"`
	ConsumerGroup     string                 `json:"consumerGroup"`
	Partitions        []ConsumerLagPartition `json:"partitions"`
	TotalLag          int64                  `json:"totalLag"`
	MaxLagPartitionID *int                   `json:"maxLagPartitionId"`
	MaxLag            int64                  `json:"maxLag"`
	PeakLagAt         *time.Time             `json:"peakLagAt,omitempty"`
	CollectedAt       *time.Time             `json:"collectedAt"`
	LagTrend          string                 `json:"lagTrend"`
	TrendSamples      []int64                `json:"trendSamples"`
	SourceLabel       string                 `json:"sourceLabel"`
	Note              string                 `json:"note"`
	Evidence          EvidenceMeta           `json:"evidence"`
}

// SourceProgress 是 CDC / Kafka 源的已消费位点与位点延迟。
type SourceProgress struct {
	SourceType             SourcePositionType `json:"sourceType"`
	SourceName             string             `json:"sourceName"`
	LSN                    string             `json:"lsn,omitempty"`
	ConsumedLSN            string             `json:"consumedLsn,omitempty"`
	BinlogFile             string             `json:"binlogFile,omitempty"`
	BinlogPosition         int64              `json:"binlogPosition"`
	ConsumedBinlogFile     string             `json:"consumedBinlogFile,omitempty"`
	ConsumedBinlogPosition int64              `json:"consumedBinlogPosition"`
	Partition              int                `json:"partition"`
	SourceOffset           int64              `json:"sourceOffset"`
	ConsumedOffset         int64              `json:"consumedOffset"`
	LagSeconds             int64              `json:"lagSeconds"`
	CurrentPosition        string             `json:"currentPosition"`
	ConsumedPosition       string             `json:"consumedPosition"`
	PositionSource         string             `json:"positionSource"`
	Note                   string             `json:"note"`
	Evidence               EvidenceMeta       `json:"evidence"`
}

// WatermarkState 是事件时间进度与迟到数据情况。
// AllowedLatenessSeconds 是配置定义（CONFIG 语义），不是运行时验证结论；
// AllowedLatenessSource 必须写明它来自配置文案而不是运行时读取。
type WatermarkState struct {
	CurrentWatermark        *time.Time   `json:"currentWatermark,omitempty"`
	EventTimeLagSeconds     int64        `json:"eventTimeLagSeconds"`
	OutOfOrderRecords       int64        `json:"outOfOrderRecords"`
	LateRecords             int64        `json:"lateRecords"`
	AllowedLatenessSeconds  int64        `json:"allowedLatenessSeconds"`
	AllowedLatenessSource   string       `json:"allowedLatenessSource"`
	LastThresholdExceededAt *time.Time   `json:"lastThresholdExceededAt,omitempty"`
	ObservationWindow       string       `json:"observationWindow"`
	Note                    string       `json:"note"`
	Evidence                EvidenceMeta `json:"evidence"`
}

// CheckpointEntry 是一次 checkpoint 记录。
// ConsecutiveFailures 表示“截至该次 checkpoint 的连续失败/超时/放弃次数”。
type CheckpointEntry struct {
	CheckpointID        string           `json:"checkpointId"`
	TriggeredAt         *time.Time       `json:"triggeredAt,omitempty"`
	DurationMs          int64            `json:"durationMs"`
	SizeBytes           int64            `json:"sizeBytes"`
	Status              CheckpointStatus `json:"status"`
	FailureReason       string           `json:"failureReason,omitempty"`
	ConsecutiveFailures int              `json:"consecutiveFailures"`
}

// StateSizeSample 是 state backend 大小的一个采样点。
// 演示数据没有真实采样时刻，因此只用 SampleIndex 标识顺序，时间窗口与采样间隔写在
// StateSizeTrend 上。
type StateSizeSample struct {
	SampleIndex int   `json:"sampleIndex"`
	SizeBytes   int64 `json:"sizeBytes"`
}

// StateSizeTrend 是 state backend 状态大小增长序列。
type StateSizeTrend struct {
	Window                string            `json:"window"`
	SampleIntervalSeconds int64             `json:"sampleIntervalSeconds"`
	Samples               []StateSizeSample `json:"samples"`
	Note                  string            `json:"note"`
	Evidence              EvidenceMeta      `json:"evidence"`
}

// CheckpointHistory 是 checkpoint 历史、连续失败与 state 大小趋势。
type CheckpointHistory struct {
	Checkpoints         []CheckpointEntry `json:"checkpoints"`
	LatestCheckpointID  string            `json:"latestCheckpointId"`
	ConsecutiveFailures int               `json:"consecutiveFailures"`
	FailedCount         int               `json:"failedCount"`
	TimeoutCount        int               `json:"timeoutCount"`
	AbortedCount        int               `json:"abortedCount"`
	LastFailureReason   string            `json:"lastFailureReason"`
	StateBackend        string            `json:"stateBackend"`
	StateSizeTrend      StateSizeTrend    `json:"stateSizeTrend"`
	Note                string            `json:"note"`
	Evidence            EvidenceMeta      `json:"evidence"`
}

// RestorePoint 是一个可恢复点（savepoint 或已保留的 checkpoint）。
type RestorePoint struct {
	SavepointID string     `json:"savepointId"`
	CreatedAt   *time.Time `json:"createdAt,omitempty"`
	SizeBytes   int64      `json:"sizeBytes"`
	Trigger     string     `json:"trigger"`
	Resumable   bool       `json:"resumable"`
	Note        string     `json:"note,omitempty"`
}

// RestoreDrill 是最近一次从可恢复点恢复的演练记录。
type RestoreDrill struct {
	DrilledAt    *time.Time         `json:"drilledAt,omitempty"`
	Result       RestoreDrillResult `json:"result"`
	DurationMs   int64              `json:"durationMs"`
	RestoredFrom string             `json:"restoredFrom"`
	Note         string             `json:"note"`
}

// RecoveryEstimate 是从可恢复点恢复的预计影响。
type RecoveryEstimate struct {
	AffectedPartitions   []string           `json:"affectedPartitions"`
	DuplicateWriteRisk   DuplicateWriteRisk `json:"duplicateWriteRisk"`
	DuplicateWriteNote   string             `json:"duplicateWriteNote"`
	EstimatedRows        int64              `json:"estimatedRows"`
	DownstreamAssetCount int                `json:"downstreamAssetCount"`
	Note                 string             `json:"note"`
}

// SavepointState 是可恢复点清单与恢复演练状态。
type SavepointState struct {
	LatestSavepoint  *RestorePoint    `json:"latestSavepoint,omitempty"`
	RestorePoints    []RestorePoint   `json:"restorePoints"`
	LastDrill        *RestoreDrill    `json:"lastDrill,omitempty"`
	RecoveryEstimate RecoveryEstimate `json:"recoveryEstimate"`
	Note             string           `json:"note"`
	Evidence         EvidenceMeta     `json:"evidence"`
}

// SubtaskLoad 是单个 subtask 的 busy 时间占比。
type SubtaskLoad struct {
	SubtaskIndex int     `json:"subtaskIndex"`
	BusyPercent  float64 `json:"busyPercent"`
}

// BackpressureState 是整体反压与 subtask 倾斜。
// SkewRatio 为 0 表示存在 0 负载 subtask，倾斜比不可计算；
// BusiestSubtask / IdlestSubtask 为空表示没有 subtask 采样。
type BackpressureState struct {
	Level          BackpressureLevel `json:"level"`
	BusyPercent    float64           `json:"busyPercent"`
	IdlePercent    float64           `json:"idlePercent"`
	Subtasks       []SubtaskLoad     `json:"subtasks"`
	BusiestSubtask *int              `json:"busiestSubtask"`
	IdlestSubtask  *int              `json:"idlestSubtask"`
	SkewRatio      float64           `json:"skewRatio"`
	Window         string            `json:"window"`
	Note           string            `json:"note"`
	Evidence       EvidenceMeta      `json:"evidence"`
}

// ExactlyOnceSegment 是 exactly-once 覆盖矩阵中的一段。
// ConfigIntent 描述“配置意图”，Verified / VerificationMethod / VerificationNote /
// LastVerifiedAt 描述“已验证证据”，两者必须分开渲染（路线图 3.3）。
type ExactlyOnceSegment struct {
	Stage              ExactlyOnceStage `json:"stage"`
	Name               string           `json:"name"`
	ConfigIntent       string           `json:"configIntent"`
	ConfigSource       string           `json:"configSource"`
	Verified           bool             `json:"verified"`
	VerificationMethod string           `json:"verificationMethod"`
	VerificationNote   string           `json:"verificationNote"`
	LastVerifiedAt     *time.Time       `json:"lastVerifiedAt,omitempty"`
}

// ExactlyOnceCoverage 按 source → operator → sink 分解 exactly-once 覆盖。
type ExactlyOnceCoverage struct {
	Segments             []ExactlyOnceSegment `json:"segments"`
	Verdict              ExactlyOnceVerdict   `json:"verdict"`
	ConfigIntentCount    int                  `json:"configIntentCount"`
	VerifiedSegmentCount int                  `json:"verifiedSegmentCount"`
	Note                 string               `json:"note"`
	Evidence             EvidenceMeta         `json:"evidence"`
}

// DeadLetterSample 是一条脱敏后的毒消息样例。
type DeadLetterSample struct {
	SampleID      string     `json:"sampleId"`
	FailureKind   string     `json:"failureKind"`
	RecordedAt    *time.Time `json:"recordedAt,omitempty"`
	MaskedMessage string     `json:"maskedMessage"`
	MaskedFields  []string   `json:"maskedFields"`
	MaskApplied   bool       `json:"maskApplied"`
	Note          string     `json:"note,omitempty"`
}

// DeadLetterRecords 是 DLQ 计数、毒消息样例与处理建议。
// HandlingSuggestions 只是建议，本步骤不会执行任何修复、清理或重放动作。
type DeadLetterRecords struct {
	Topic                   string             `json:"topic"`
	RecordCount             int64              `json:"recordCount"`
	SchemaIncompatibleCount int64              `json:"schemaIncompatibleCount"`
	LastRecordAt            *time.Time         `json:"lastRecordAt,omitempty"`
	Samples                 []DeadLetterSample `json:"samples"`
	HandlingSuggestions     []string           `json:"handlingSuggestions"`
	Note                    string             `json:"note"`
	Evidence                EvidenceMeta       `json:"evidence"`
}

// StreamingCorrectness 是 GET /api/v1/pipelines/{id}/streaming 的聚合载荷。
type StreamingCorrectness struct {
	PipelineID       string                              `json:"pipelineId"`
	PipelineName     string                              `json:"pipelineName"`
	PipelineStatus   string                              `json:"pipelineStatus"`
	OperationalState StreamingOperationalState           `json:"operationalState"`
	Summary          string                              `json:"summary"`
	ConsumerLag      StreamingBlock[ConsumerLag]         `json:"consumerLag"`
	SourceProgress   StreamingBlock[SourceProgress]      `json:"sourceProgress"`
	Watermark        StreamingBlock[WatermarkState]      `json:"watermark"`
	Checkpoints      StreamingBlock[CheckpointHistory]   `json:"checkpoints"`
	Savepoints       StreamingBlock[SavepointState]      `json:"savepoints"`
	Backpressure     StreamingBlock[BackpressureState]   `json:"backpressure"`
	ExactlyOnce      StreamingBlock[ExactlyOnceCoverage] `json:"exactlyOnce"`
	DeadLetter       StreamingBlock[DeadLetterRecords]   `json:"deadLetter"`
	Note             string                              `json:"note"`
	Evidence         EvidenceMeta                        `json:"evidence"`
}

// ---------------------------------------------------------------------------
// 重放影响与重放申请
// ---------------------------------------------------------------------------

// ReplayImpact 是从 offset 或 savepoint 重放的影响分析。
// RequiresApproval 恒为 true、Executed 恒为 false：本步骤只分析、不执行。
type ReplayImpact struct {
	PipelineID             string             `json:"pipelineId"`
	Source                 ReplaySource       `json:"source"`
	Target                 string             `json:"target"`
	CheckpointID           string             `json:"checkpointId,omitempty"`
	Offset                 *int64             `json:"offset,omitempty"`
	PartitionID            *int               `json:"partitionId,omitempty"`
	AffectedPartitions     []string           `json:"affectedPartitions"`
	AffectedPartitionCount int                `json:"affectedPartitionCount"`
	DuplicateWriteRisk     DuplicateWriteRisk `json:"duplicateWriteRisk"`
	DuplicateWriteNote     string             `json:"duplicateWriteNote"`
	OutputSnapshot         string             `json:"outputSnapshot"`
	OutputSnapshotNote     string             `json:"outputSnapshotNote"`
	DownstreamAssetCount   int                `json:"downstreamAssetCount"`
	DownstreamAssets       []string           `json:"downstreamAssets"`
	MaskedDownstreamCount  int                `json:"maskedDownstreamCount"`
	ImpactEvaluated        bool               `json:"impactEvaluated"`
	ImpactNote             string             `json:"impactNote"`
	EstimatedRows          int64              `json:"estimatedRows"`
	EstimateNote           string             `json:"estimateNote"`
	RequiresApproval       bool               `json:"requiresApproval"`
	Executed               bool               `json:"executed"`
	Note                   string             `json:"note"`
	Evidence               EvidenceMeta       `json:"evidence"`
}

// ReplayRequestInput 是 POST /api/v1/pipelines/{id}/streaming/replay-requests 的请求体。
// checkpointId 在 source=savepoint 时表示可恢复点 ID（savepointId），可省略取最近一个；
// source=offset 时必须提供 offset 且不能带 checkpointId。
type ReplayRequestInput struct {
	Source       ReplaySource `json:"source"`
	CheckpointID string       `json:"checkpointId"`
	Offset       *int64       `json:"offset"`
	Reason       string       `json:"reason"`
}

// ReplayRequest 是被登记下来的待审批重放申请。
// 本步骤只会返回 executed=false、state=pending、requiresApproval=true 的记录。
type ReplayRequest struct {
	RequestID        string             `json:"requestId"`
	PipelineID       string             `json:"pipelineId"`
	Source           ReplaySource       `json:"source"`
	CheckpointID     string             `json:"checkpointId,omitempty"`
	Offset           *int64             `json:"offset,omitempty"`
	Reason           string             `json:"reason"`
	RequestedAt      time.Time          `json:"requestedAt"`
	RequiresApproval bool               `json:"requiresApproval"`
	Executed         bool               `json:"executed"`
	State            ReplayRequestState `json:"state"`
	Impact           ReplayImpact       `json:"impact"`
	Note             string             `json:"note"`
	Evidence         EvidenceMeta       `json:"evidence"`
}

const replayRequestPendingNote = "当前未连接 Flink 重放通道：本次仅登记待审批申请（state=pending、executed=false），未执行任何重放、位点回退或状态恢复动作。"

// ReplayQuery 是 GET /api/v1/pipelines/{id}/streaming/replay 的解析后查询参数。
type ReplayQuery struct {
	Source       ReplaySource
	CheckpointID string
	Offset       *int64
}

// ParseReplayQuery 解析重放影响分析的查询参数。
// 全部为空时默认分析“最近一个 savepoint”；非法组合必须返回可读原因（handler 映射为 400）。
func ParseReplayQuery(sourceRaw, checkpointRaw, offsetRaw string) (ReplayQuery, error) {
	sourceValue := strings.TrimSpace(sourceRaw)
	checkpoint := strings.TrimSpace(checkpointRaw)
	offsetValue := strings.TrimSpace(offsetRaw)
	if sourceValue == "" {
		if checkpoint != "" || offsetValue != "" {
			return ReplayQuery{}, fmt.Errorf("指定 checkpointId 或 offset 时必须同时声明 source=savepoint|offset")
		}
		return ReplayQuery{Source: ReplaySourceSavepoint}, nil
	}
	source := ReplaySource(sourceValue)
	if !source.Valid() {
		return ReplayQuery{}, fmt.Errorf("source 必须是 %s 之一，收到 %q", joinReplaySources(), sourceValue)
	}
	if offsetValue != "" {
		offset, err := parseReplayOffset(offsetValue)
		if err != nil {
			return ReplayQuery{}, err
		}
		if source != ReplaySourceOffset {
			return ReplayQuery{}, fmt.Errorf("只有 source=offset 才能指定 offset")
		}
		if checkpoint != "" {
			return ReplayQuery{}, errors.New("source=offset 时不能同时指定 checkpointId")
		}
		return ReplayQuery{Source: source, Offset: &offset}, nil
	}
	if source == ReplaySourceOffset {
		return ReplayQuery{}, errors.New("source=offset 时必须提供非负整数 offset")
	}
	if strings.ContainsAny(checkpoint, " \t\n\r") {
		return ReplayQuery{}, errors.New("checkpointId 不能包含空白字符")
	}
	return ReplayQuery{Source: source, CheckpointID: checkpoint}, nil
}

func parseReplayOffset(raw string) (int64, error) {
	offset, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || offset < 0 {
		return 0, fmt.Errorf("offset 必须是非负整数，收到 %q", raw)
	}
	return offset, nil
}

func joinReplaySources() string {
	labels := make([]string, 0, len(ReplaySources()))
	for _, source := range ReplaySources() {
		labels = append(labels, string(source))
	}
	return strings.Join(labels, "、")
}

// ---------------------------------------------------------------------------
// 错误
// ---------------------------------------------------------------------------

var (
	// ErrStreamingPipelineUnknown 表示链路不在当前流处理演示数据中（handler 映射为 404）。
	ErrStreamingPipelineUnknown = errors.New("链路不在当前流处理演示数据中")
	// ErrReplayRequestInvalid 表示重放申请参数非法（handler 映射为 400）。
	ErrReplayRequestInvalid = errors.New("重放申请参数无效")
	// ErrReplayTargetUnknown 表示重放目标（savepoint / offset）不在当前演示数据中（handler 映射为 400）。
	ErrReplayTargetUnknown = errors.New("重放目标不在当前演示数据中")
)

// ---------------------------------------------------------------------------
// State 上的流处理正确性接口
// ---------------------------------------------------------------------------

// StreamingCorrectnessResult 让 handler 区分“链路不存在”和“链路存在但未采集流处理数据”。
type StreamingCorrectnessResult struct {
	Correctness StreamingCorrectness
	State       DataState
	Reason      string
}

// ReplayImpactResult 让 handler 区分“链路不存在”和“链路存在但无法分析重放影响”。
type ReplayImpactResult struct {
	Impact ReplayImpact
	State  DataState
	Reason string
}

// PipelineStreaming 返回链路的流处理正确性聚合。
// 未知链路返回 ErrStreamingPipelineUnknown；链路存在但不在演示数据覆盖范围内时返回 not-collected，
// 不能用“全部健康”的空结构冒充已采集。
func (s *State) PipelineStreaming(pipelineID string) (StreamingCorrectnessResult, error) {
	pipelineID = strings.TrimSpace(pipelineID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	demo, ok := s.streaming[pipelineID]
	if !ok {
		if pipeline := s.pipelineByIDLocked(pipelineID); pipeline != nil {
			return StreamingCorrectnessResult{
				State:  DataStateNotCollected,
				Reason: fmt.Sprintf("链路 %q 已存在，但尚未采集流处理正确性数据（内置演示数据仅覆盖 5 条链路）", pipeline.Name),
			}, nil
		}
		return StreamingCorrectnessResult{}, fmt.Errorf("链路 %q：%w", pipelineID, ErrStreamingPipelineUnknown)
	}
	correctness := *demo
	if pipeline := s.pipelineByIDLocked(pipelineID); pipeline != nil {
		correctness.PipelineName = pipeline.Name
		correctness.PipelineStatus = pipeline.Status
	}
	return StreamingCorrectnessResult{Correctness: correctness, State: DataStateCollected}, nil
}

// PipelineReplayImpact 只分析重放影响，不执行重放。
func (s *State) PipelineReplayImpact(pipelineID string, query ReplayQuery) (ReplayImpactResult, error) {
	pipelineID = strings.TrimSpace(pipelineID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	demo, ok := s.streaming[pipelineID]
	if !ok {
		if pipeline := s.pipelineByIDLocked(pipelineID); pipeline != nil {
			return ReplayImpactResult{
				State:  DataStateNotCollected,
				Reason: fmt.Sprintf("链路 %q 已存在，但尚未采集流处理正确性数据，无法分析重放影响", pipeline.Name),
			}, nil
		}
		return ReplayImpactResult{}, fmt.Errorf("链路 %q：%w", pipelineID, ErrStreamingPipelineUnknown)
	}
	impact, err := s.replayImpactLocked(pipelineID, demo, query)
	if err != nil {
		return ReplayImpactResult{}, err
	}
	return ReplayImpactResult{Impact: impact, State: DataStateCollected}, nil
}

// ReplayRequests 返回已登记的重放申请副本，供测试与后续审批页使用。
func (s *State) ReplayRequests() []ReplayRequest {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]ReplayRequest, len(s.replayRequests))
	copy(out, s.replayRequests)
	return out
}

// CreateReplayRequest 登记一条待审批的重放申请。
// 它不会调用 Flink、不会回退 offset、不会修改运行历史，也不会把 executed 置为 true。
func (s *State) CreateReplayRequest(pipelineID string, input ReplayRequestInput) (ReplayRequest, error) {
	pipelineID = strings.TrimSpace(pipelineID)
	s.mu.Lock()
	defer s.mu.Unlock()
	demo, ok := s.streaming[pipelineID]
	if !ok {
		if s.pipelineByIDLocked(pipelineID) != nil {
			return ReplayRequest{}, fmt.Errorf("链路 %q 尚未采集流处理正确性数据，无法登记重放申请：%w", pipelineID, ErrReplayRequestInvalid)
		}
		return ReplayRequest{}, fmt.Errorf("链路 %q：%w", pipelineID, ErrStreamingPipelineUnknown)
	}
	draft, err := parseReplayRequestInput(input, demo.Savepoints)
	if err != nil {
		return ReplayRequest{}, err
	}
	impact, err := s.replayImpactLocked(pipelineID, demo, ReplayQuery{
		Source:       draft.Source,
		CheckpointID: draft.CheckpointID,
		Offset:       draft.Offset,
	})
	if err != nil {
		return ReplayRequest{}, err
	}
	now := time.Now()
	s.replayRequestSeq++
	request := ReplayRequest{
		RequestID:        fmt.Sprintf("replayreq-%s-%d", pipelineID, s.replayRequestSeq),
		PipelineID:       pipelineID,
		Source:           draft.Source,
		CheckpointID:     draft.CheckpointID,
		Offset:           draft.Offset,
		Reason:           draft.Reason,
		RequestedAt:      now.UTC(),
		RequiresApproval: true,
		Executed:         false,
		State:            ReplayRequestStatePending,
		Impact:           impact,
		Note:             replayRequestPendingNote,
		Evidence:         demoStreamingEvidence(fmt.Sprintf("重放申请登记 · %s · %s", pipelineID, draft.Source)),
	}
	s.replayRequests = append(s.replayRequests, request)
	return request, nil
}

func (s *State) pipelineByIDLocked(pipelineID string) *Pipeline {
	for index := range s.snapshot.Pipelines {
		if s.snapshot.Pipelines[index].ID == pipelineID {
			return &s.snapshot.Pipelines[index]
		}
	}
	return nil
}

// replayRequestDraft 是校验并归一化后的重放申请参数。
type replayRequestDraft struct {
	Source       ReplaySource
	CheckpointID string
	Offset       *int64
	Reason       string
}

// parseReplayRequestInput 校验重放申请：
// offset 与 savepoint 二选一，reason 必填，savepoint 必须落在已采集的可恢复点清单中。
func parseReplayRequestInput(input ReplayRequestInput, savepoints StreamingBlock[SavepointState]) (replayRequestDraft, error) {
	source := ReplaySource(strings.TrimSpace(string(input.Source)))
	if !source.Valid() {
		return replayRequestDraft{}, fmt.Errorf("source 必须是 %s 之一，收到 %q：%w", joinReplaySources(), string(input.Source), ErrReplayRequestInvalid)
	}
	reason := strings.TrimSpace(input.Reason)
	if reason == "" {
		return replayRequestDraft{}, fmt.Errorf("必须填写重放原因（reason）：%w", ErrReplayRequestInvalid)
	}
	if len([]rune(reason)) > 500 {
		return replayRequestDraft{}, fmt.Errorf("重放原因不能超过 500 个字符：%w", ErrReplayRequestInvalid)
	}
	checkpointID := strings.TrimSpace(input.CheckpointID)
	switch source {
	case ReplaySourceOffset:
		if input.Offset == nil {
			return replayRequestDraft{}, fmt.Errorf("source=offset 时必须提供 offset：%w", ErrReplayRequestInvalid)
		}
		if *input.Offset < 0 {
			return replayRequestDraft{}, fmt.Errorf("offset 不能为负数：%w", ErrReplayRequestInvalid)
		}
		if checkpointID != "" {
			return replayRequestDraft{}, fmt.Errorf("source=offset 时不能同时指定 checkpointId：%w", ErrReplayRequestInvalid)
		}
		offset := *input.Offset
		return replayRequestDraft{Source: source, Offset: &offset, Reason: reason}, nil
	case ReplaySourceSavepoint:
		if input.Offset != nil {
			return replayRequestDraft{}, fmt.Errorf("source=savepoint 时不能指定 offset：%w", ErrReplayRequestInvalid)
		}
		if !savepoints.Available() || savepoints.Value == nil || len(savepoints.Value.RestorePoints) == 0 {
			return replayRequestDraft{}, fmt.Errorf("该链路未采集可恢复点，无法登记 savepoint 重放申请：%w", ErrReplayTargetUnknown)
		}
		if checkpointID == "" {
			checkpoint := savepoints.Value.RestorePoints[0].SavepointID
			return replayRequestDraft{Source: source, CheckpointID: checkpoint, Reason: reason}, nil
		}
		for _, point := range savepoints.Value.RestorePoints {
			if point.SavepointID == checkpointID {
				return replayRequestDraft{Source: source, CheckpointID: checkpointID, Reason: reason}, nil
			}
		}
		return replayRequestDraft{}, fmt.Errorf("可恢复点 %q 不在当前演示数据的可恢复点清单中：%w", checkpointID, ErrReplayTargetUnknown)
	}
	return replayRequestDraft{}, fmt.Errorf("source 必须是 %s 之一：%w", joinReplaySources(), ErrReplayRequestInvalid)
}

// ---------------------------------------------------------------------------
// 重放影响分析
// ---------------------------------------------------------------------------

// replayImpactLocked 计算重放影响。调用方必须持有读锁或写锁。
func (s *State) replayImpactLocked(pipelineID string, demo *StreamingCorrectness, query ReplayQuery) (ReplayImpact, error) {
	source := query.Source
	if source == "" {
		source = ReplaySourceSavepoint
	}
	if !source.Valid() {
		return ReplayImpact{}, fmt.Errorf("source 必须是 %s 之一：%w", joinReplaySources(), ErrReplayRequestInvalid)
	}
	impact := ReplayImpact{
		PipelineID:         pipelineID,
		Source:             source,
		AffectedPartitions: []string{},
		DownstreamAssets:   []string{},
		RequiresApproval:   true,
		Executed:           false,
		Note:               "仅影响分析，未执行任何重放；从 offset 或 savepoint 重放必须经人工审批（路线图 12.3、10.4）。",
		Evidence:           demoStreamingEvidence(fmt.Sprintf("重放影响分析 · %s · %s", pipelineID, source)),
	}
	partitionNames := replayPartitionNames(demo.ConsumerLag)
	switch source {
	case ReplaySourceSavepoint:
		savepoints := demo.Savepoints
		if !savepoints.Available() || savepoints.Value == nil || len(savepoints.Value.RestorePoints) == 0 {
			return ReplayImpact{}, fmt.Errorf("链路 %q 未采集可恢复点，无法分析从 savepoint 重放的影响：%w", pipelineID, ErrReplayTargetUnknown)
		}
		target := strings.TrimSpace(query.CheckpointID)
		if target == "" {
			target = savepoints.Value.RestorePoints[0].SavepointID
		}
		found := false
		for _, point := range savepoints.Value.RestorePoints {
			if point.SavepointID == target {
				found = true
				impact.CheckpointID = point.SavepointID
				break
			}
		}
		if !found {
			return ReplayImpact{}, fmt.Errorf("可恢复点 %q 不在当前演示数据的可恢复点清单中：%w", target, ErrReplayTargetUnknown)
		}
		impact.Target = "savepoint " + target
		impact.AffectedPartitions = cloneRunStrings(partitionNames)
		if len(partitionNames) == 0 {
			impact.ImpactNote = "分区位点未采集：无法列出受影响分区，0 不代表没有分区受影响。"
		} else {
			impact.ImpactNote = "从 savepoint 重放会回退该链路全部分区的消费位点，影响范围为已采集的全部分区。"
		}
	case ReplaySourceOffset:
		if query.Offset == nil {
			return ReplayImpact{}, fmt.Errorf("source=offset 时必须提供 offset：%w", ErrReplayRequestInvalid)
		}
		offset := *query.Offset
		if offset < 0 {
			return ReplayImpact{}, fmt.Errorf("offset 不能为负数：%w", ErrReplayRequestInvalid)
		}
		impact.Offset = &offset
		impact.Target = fmt.Sprintf("offset %d", offset)
		if demo.ConsumerLag.Available() && demo.ConsumerLag.Value != nil {
			lag := demo.ConsumerLag.Value
			if partition, ok := replayPartitionForOffset(lag, offset); ok {
				name := topicPartitionName(lag.Topic, partition.PartitionID)
				impact.PartitionID = &partition.PartitionID
				impact.AffectedPartitions = []string{name}
				impact.Target = fmt.Sprintf("offset %d · %s", offset, name)
				impact.ImpactNote = fmt.Sprintf("指定 offset 落在分区 %d 的已采集位点区间内；只影响该分区，但仍需要人工确认下游幂等性。", partition.PartitionID)
			} else {
				return ReplayImpact{}, fmt.Errorf("offset %d 不在任何已采集分区的位点区间内（全局范围 [%d, %d]）：%w", offset, replayMinCommitted(lag), replayMaxOffset(lag), ErrReplayRequestInvalid)
			}
		} else {
			return ReplayImpact{}, fmt.Errorf("链路 %q 未采集分区位点，无法校验 offset 落点，暂不受理从 offset 重放：%w", pipelineID, ErrReplayTargetUnknown)
		}
	}
	impact.AffectedPartitionCount = len(impact.AffectedPartitions)
	impact.DuplicateWriteRisk, impact.DuplicateWriteNote = replayDuplicateWriteRisk(demo.ExactlyOnce)

	outputAssetID, outputSnapshot, latestRows, hasRun := s.latestRunOutputLocked(pipelineID)
	impact.OutputSnapshot = outputSnapshot
	impact.OutputSnapshotNote = "重放成功后通常会生成新的输出快照；这里展示的是当前已知输出快照，不是重放结果。"
	impact.EstimatedRows = latestRows
	impact.EstimateNote = "按最近一次运行的输出行数作为上界估算；实际重放行数需要执行后以运行结果复核。"
	if !hasRun {
		impact.OutputSnapshot = ""
		impact.OutputSnapshotNote = "当前链路没有已采集的运行历史，输出快照未采集。"
		impact.EstimateNote = "当前链路没有已采集的运行历史，预计处理行数未采集；0 不代表没有数据。"
	}
	if s.lineage != nil && outputAssetID != "" {
		if analysis, err := s.lineage.impactFor(outputAssetID, ""); err == nil {
			impact.ImpactEvaluated = true
			impact.DownstreamAssetCount = analysis.ImpactedCount
			impact.MaskedDownstreamCount = analysis.MaskedCount
			for _, consumer := range analysis.Consumers {
				if consumer.Masked {
					continue
				}
				impact.DownstreamAssets = append(impact.DownstreamAssets, consumer.Name)
			}
			impact.ImpactNote = joinImpactNotes(impact.ImpactNote, "下游资产数基于内置演示血缘图评估。")
		} else {
			impact.ImpactNote = joinImpactNotes(impact.ImpactNote, "输出资产不在当前演示血缘图内，下游影响无法评估；0 不代表没有下游。")
		}
	} else {
		impact.ImpactNote = joinImpactNotes(impact.ImpactNote, "缺少输出资产映射或演示血缘图，下游影响无法评估；0 不代表没有下游。")
	}
	return impact, nil
}

// joinImpactNotes 组合分区范围与下游影响说明，避免后写的一段覆盖前一段。
func joinImpactNotes(existing, addition string) string {
	existing = strings.TrimSpace(existing)
	addition = strings.TrimSpace(addition)
	switch {
	case existing == "":
		return addition
	case addition == "":
		return existing
	case strings.Contains(existing, addition):
		return existing
	default:
		return existing + " " + addition
	}
}

// replayDuplicateWriteRisk 把 exactly-once 覆盖判定映射为重复写入风险。
// 配置意图不足以降低风险：只有“已验证”才会得到 low。
func replayDuplicateWriteRisk(coverage StreamingBlock[ExactlyOnceCoverage]) (DuplicateWriteRisk, string) {
	if !coverage.Available() || coverage.Value == nil {
		return DuplicateWriteRiskUnknown, "未采集 exactly-once 覆盖证据，无法评估重复写入风险；按最高风险对待。"
	}
	switch coverage.Value.Verdict {
	case ExactlyOnceVerdictVerified:
		return DuplicateWriteRiskLow, "端到端幂等验证已存在（详见 exactly-once 覆盖矩阵）；仍需人工确认重放窗口与下游缓存。"
	case ExactlyOnceVerdictPartial:
		return DuplicateWriteRiskMedium, "只有部分链路段有验证证据；未验证段的重复写入风险仍然存在。"
	case ExactlyOnceVerdictConfiguredOnly:
		return DuplicateWriteRiskHigh, "全部链路段只有配置意图、没有验证证据，不能据此判断重放不会重复写入。"
	case ExactlyOnceVerdictUnverified:
		return DuplicateWriteRiskHigh, "exactly-once 覆盖未验证，且存在缺失配置意图的链路段；按最高风险对待。"
	default:
		return DuplicateWriteRiskUnknown, "exactly-once 判定无法识别，按最高风险对待。"
	}
}

func replayPartitionNames(block StreamingBlock[ConsumerLag]) []string {
	if !block.Available() || block.Value == nil {
		return nil
	}
	names := make([]string, 0, len(block.Value.Partitions))
	for _, partition := range block.Value.Partitions {
		names = append(names, topicPartitionName(block.Value.Topic, partition.PartitionID))
	}
	return names
}

func replayPartitionForOffset(lag *ConsumerLag, offset int64) (ConsumerLagPartition, bool) {
	var candidate ConsumerLagPartition
	found := false
	for _, partition := range lag.Partitions {
		if offset < partition.CommittedOffset || offset > partition.Offset {
			continue
		}
		if !found || partition.Lag > candidate.Lag {
			candidate = partition
			found = true
		}
	}
	return candidate, found
}

func replayMinCommitted(lag *ConsumerLag) int64 {
	if len(lag.Partitions) == 0 {
		return 0
	}
	minimum := lag.Partitions[0].CommittedOffset
	for _, partition := range lag.Partitions[1:] {
		if partition.CommittedOffset < minimum {
			minimum = partition.CommittedOffset
		}
	}
	return minimum
}

func replayMaxOffset(lag *ConsumerLag) int64 {
	if len(lag.Partitions) == 0 {
		return 0
	}
	maximum := lag.Partitions[0].Offset
	for _, partition := range lag.Partitions[1:] {
		if partition.Offset > maximum {
			maximum = partition.Offset
		}
	}
	return maximum
}

// latestRunOutputLocked 返回链路最近一次运行的输出资产、输出快照与输出行数。
func (s *State) latestRunOutputLocked(pipelineID string) (outputAssetID, outputSnapshot string, rows int64, ok bool) {
	history, exists := s.runs[pipelineID]
	if !exists || len(history.Runs) == 0 {
		return "", "", 0, false
	}
	run := history.Runs[0]
	return history.OutputAssetID, run.OutputSnapshot, run.OutputRows, true
}

// ---------------------------------------------------------------------------
// 聚合构造辅助
// ---------------------------------------------------------------------------

func topicPartitionName(topic string, partitionID int) string {
	return fmt.Sprintf("%s-%d", topic, partitionID)
}

// lagPartition 用已提交位点与 lag 构造分区行；Offset 由二者相加得到。
func lagPartition(partitionID int, committedOffset, lag int64) ConsumerLagPartition {
	if lag < 0 {
		lag = 0
	}
	return ConsumerLagPartition{
		PartitionID:     partitionID,
		Offset:          committedOffset + lag,
		CommittedOffset: committedOffset,
		Lag:             lag,
	}
}

// buildConsumerLag 聚合分区 lag：总 lag、最大 lag 分区与高亮标记都在这里计算，
// 演示数据只提供原始 offset，不手写聚合结果，避免出现前后矛盾的汇总。
func buildConsumerLag(topic, group string, partitions []ConsumerLagPartition, peakLagAt *time.Time, trend string, trendSamples []int64, sourceLabel, note string) ConsumerLag {
	ordered := append([]ConsumerLagPartition(nil), partitions...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].PartitionID < ordered[j].PartitionID })
	var total int64
	maxIndex := -1
	for index := range ordered {
		lag := ordered[index].Offset - ordered[index].CommittedOffset
		if lag < 0 {
			lag = 0
		}
		ordered[index].Lag = lag
		ordered[index].IsMaxLag = false
		total += lag
		if maxIndex < 0 || lag > ordered[maxIndex].Lag {
			maxIndex = index
		}
	}
	lag := ConsumerLag{
		Topic:         topic,
		ConsumerGroup: group,
		Partitions:    ordered,
		TotalLag:      total,
		LagTrend:      trend,
		TrendSamples:  append([]int64(nil), trendSamples...),
		PeakLagAt:     peakLagAt,
		SourceLabel:   sourceLabel,
		Note:          note,
	}
	if maxIndex >= 0 {
		ordered[maxIndex].IsMaxLag = true
		maxPartitionID := ordered[maxIndex].PartitionID
		maxLag := ordered[maxIndex].Lag
		lag.MaxLagPartitionID = &maxPartitionID
		lag.MaxLag = maxLag
	}
	return lag
}

// buildCheckpointHistory 由新→旧的 checkpoint 列表计算连续失败、超时与放弃计数。
func buildCheckpointHistory(stateBackend string, checkpoints []CheckpointEntry, trend StateSizeTrend, note string) CheckpointHistory {
	ordered := append([]CheckpointEntry(nil), checkpoints...)
	sort.SliceStable(ordered, func(i, j int) bool {
		return checkpointSortKey(ordered[i]) > checkpointSortKey(ordered[j])
	})
	streak := 0
	history := CheckpointHistory{
		Checkpoints:    ordered,
		StateBackend:   stateBackend,
		StateSizeTrend: trend,
		Note:           note,
	}
	for index := len(ordered) - 1; index >= 0; index-- {
		entry := &ordered[index]
		if entry.Status.Faulted() {
			streak++
		} else if entry.Status == CheckpointStatusCompleted {
			streak = 0
		}
		entry.ConsecutiveFailures = streak
		switch entry.Status {
		case CheckpointStatusFailed:
			history.FailedCount++
		case CheckpointStatusTimeout:
			history.TimeoutCount++
		case CheckpointStatusAborted:
			history.AbortedCount++
		}
	}
	history.ConsecutiveFailures = streak
	for _, entry := range ordered {
		if entry.Status.Faulted() {
			history.LastFailureReason = entry.FailureReason
			break
		}
	}
	if len(ordered) > 0 {
		history.LatestCheckpointID = ordered[0].CheckpointID
	}
	return history
}

// checkpointSortKey 用触发时间排序；没有触发时间的演示记录按 ID 顺序退化处理。
func checkpointSortKey(entry CheckpointEntry) int64 {
	if entry.TriggeredAt == nil {
		return 0
	}
	return entry.TriggeredAt.UnixMilli()
}

func buildStateSizeTrend(window string, intervalSeconds int64, sizes []int64, note string) StateSizeTrend {
	samples := make([]StateSizeSample, 0, len(sizes))
	for index, size := range sizes {
		samples = append(samples, StateSizeSample{SampleIndex: index + 1, SizeBytes: size})
	}
	return StateSizeTrend{
		Window:                window,
		SampleIntervalSeconds: intervalSeconds,
		Samples:               samples,
		Note:                  note,
		Evidence:              demoStreamingEvidence("State Backend 大小采样 · " + window),
	}
}

// buildExactlyOnceCoverage 由链路段计算总判定与计数。
func buildExactlyOnceCoverage(segments []ExactlyOnceSegment, note string) ExactlyOnceCoverage {
	ordered := make([]ExactlyOnceSegment, 0, len(segments))
	for _, stage := range ExactlyOnceStages() {
		for _, segment := range segments {
			if segment.Stage == stage {
				ordered = append(ordered, segment)
			}
		}
	}
	coverage := ExactlyOnceCoverage{
		Segments: ordered,
		Verdict:  resolveExactlyOnceVerdict(ordered),
		Note:     note,
		Evidence: demoStreamingEvidence("Exactly-once 覆盖矩阵 · 配置意图与验证证据分列"),
	}
	for _, segment := range ordered {
		if strings.TrimSpace(segment.ConfigIntent) != "" {
			coverage.ConfigIntentCount++
		}
		if segment.Verified {
			coverage.VerifiedSegmentCount++
		}
	}
	return coverage
}

// resolveExactlyOnceVerdict 是 exactly-once 总判定的唯一实现。
// 规则（路线图 3.3）：
//  1. 全部链路段都有验证证据 → verified；
//  2. 至少一段有验证证据，但不是全部 → partial；
//  3. 没有任何验证证据，但全部链路段都记录了配置意图 → configured-only；
//  4. 其余（无链路段、或存在既无配置意图也无验证证据的段）→ unverified。
func resolveExactlyOnceVerdict(segments []ExactlyOnceSegment) ExactlyOnceVerdict {
	if len(segments) == 0 {
		return ExactlyOnceVerdictUnverified
	}
	configured := 0
	verified := 0
	for _, segment := range segments {
		if strings.TrimSpace(segment.ConfigIntent) != "" {
			configured++
		}
		if segment.Verified {
			verified++
		}
	}
	if verified == len(segments) {
		return ExactlyOnceVerdictVerified
	}
	if verified > 0 {
		return ExactlyOnceVerdictPartial
	}
	if configured == len(segments) {
		return ExactlyOnceVerdictConfiguredOnly
	}
	return ExactlyOnceVerdictUnverified
}

// buildBackpressure 由 subtask busy 率计算整体 busy/idle 占比、最忙/最闲 subtask 与倾斜比。
// 倾斜比 = 最忙 busy 率 / 最闲 busy 率；存在 0 负载 subtask 时返回 0（不可计算）。
func buildBackpressure(level BackpressureLevel, subtasks []SubtaskLoad, window, note string) BackpressureState {
	ordered := append([]SubtaskLoad(nil), subtasks...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].SubtaskIndex < ordered[j].SubtaskIndex })
	state := BackpressureState{
		Level:    level,
		Subtasks: ordered,
		Window:   window,
		Note:     note,
	}
	if len(ordered) == 0 {
		return state
	}
	busiestIndex := 0
	idlestIndex := 0
	var sum float64
	for index := range ordered {
		sum += ordered[index].BusyPercent
		if ordered[index].BusyPercent > ordered[busiestIndex].BusyPercent {
			busiestIndex = index
		}
		if ordered[index].BusyPercent < ordered[idlestIndex].BusyPercent {
			idlestIndex = index
		}
	}
	busiest := ordered[busiestIndex]
	idlest := ordered[idlestIndex]
	state.BusyPercent = roundOneDecimal(sum / float64(len(ordered)))
	state.IdlePercent = roundOneDecimal(100 - state.BusyPercent)
	state.BusiestSubtask = &busiest.SubtaskIndex
	state.IdlestSubtask = &idlest.SubtaskIndex
	switch {
	case busiest.BusyPercent <= 0:
		state.SkewRatio = 1
	case idlest.BusyPercent <= 0:
		state.SkewRatio = 0
	default:
		state.SkewRatio = roundTwoDecimals(busiest.BusyPercent / idlest.BusyPercent)
	}
	return state
}

func roundOneDecimal(value float64) float64 {
	return float64(int64(value*10+0.5)) / 10
}

func roundTwoDecimals(value float64) float64 {
	return float64(int64(value*100+0.5)) / 100
}

func buildSavepointState(points []RestorePoint, drill *RestoreDrill, estimate RecoveryEstimate, note string) SavepointState {
	ordered := append([]RestorePoint(nil), points...)
	sort.SliceStable(ordered, func(i, j int) bool {
		left, right := ordered[i].CreatedAt, ordered[j].CreatedAt
		if left == nil || right == nil {
			return false
		}
		return left.After(*right)
	})
	state := SavepointState{
		RestorePoints:    ordered,
		LastDrill:        drill,
		RecoveryEstimate: estimate,
		Note:             note,
		Evidence:         demoStreamingEvidence("Savepoint 与恢复演练 · 演示编排"),
	}
	if len(ordered) > 0 {
		latest := ordered[0]
		state.LatestSavepoint = &latest
	}
	return state
}

func buildConsumerLagBlock(value ConsumerLag) StreamingBlock[ConsumerLag] {
	evidence := demoStreamingEvidence("分区 lag 汇总 · " + value.Topic + " · 演示编排 · 未调用 Kafka AdminClient（非 Kafka API 采集）")
	value.Evidence = evidence
	return collectedBlock(value, evidence)
}

func buildSourceProgressBlock(value SourceProgress) StreamingBlock[SourceProgress] {
	evidence := demoStreamingEvidence(fmt.Sprintf("CDC 位点 · %s · 演示编排 · 未读取复制槽 / binlog 位点表（非源库 API 采集）", value.SourceType))
	value.Evidence = evidence
	return collectedBlock(value, evidence)
}

func buildWatermarkBlock(value WatermarkState) StreamingBlock[WatermarkState] {
	evidence := demoStreamingEvidence("事件时间 watermark 与 late data · " + value.ObservationWindow + " · 演示编排 · 未读取 Flink 运行时指标")
	value.Evidence = evidence
	return collectedBlock(value, evidence)
}

func buildCheckpointBlock(value CheckpointHistory) StreamingBlock[CheckpointHistory] {
	evidence := demoStreamingEvidence("Checkpoint 历史 · " + value.StateBackend + " · 演示编排 · 未读取 Flink Checkpoint API")
	value.Evidence = evidence
	return collectedBlock(value, evidence)
}

func buildSavepointBlock(value SavepointState) StreamingBlock[SavepointState] {
	return collectedBlock(value, value.Evidence)
}

func buildBackpressureBlock(value BackpressureState) StreamingBlock[BackpressureState] {
	evidence := demoStreamingEvidence("Backpressure 与 subtask 倾斜 · " + value.Window + " · 演示编排 · 未读取 Flink Backpressure API")
	value.Evidence = evidence
	return collectedBlock(value, evidence)
}

func buildExactlyOnceBlock(value ExactlyOnceCoverage) StreamingBlock[ExactlyOnceCoverage] {
	return collectedBlock(value, value.Evidence)
}

func buildDeadLetterBlock(value DeadLetterRecords) StreamingBlock[DeadLetterRecords] {
	evidence := demoStreamingEvidence("DLQ 与毒消息 · " + value.Topic + " · 演示编排 · 未读取 Kafka 主题（非 Kafka API 采集）")
	value.Evidence = evidence
	return collectedBlock(value, evidence)
}

// ---------------------------------------------------------------------------
// 演示证据与通用工具
// ---------------------------------------------------------------------------

// demoStreamingEvidence 构造流处理域统一证据：来源固定为内置流处理演示数据，
// 没有真实观测时间，全部标记为估算，并写明保留范围。
func demoStreamingEvidence(window string) EvidenceMeta {
	return DemoEvidence(
		"内置流处理演示数据",
		window,
		WithRetention("仅在演示环境有效 · 未连接 Kafka、Flink 与 CDC 运行时"),
	)
}

func streamingAt(now time.Time, offset time.Duration) *time.Time {
	value := now.Add(-offset).UTC()
	return &value
}

func streamingMissingEvidence(label string) EvidenceMeta {
	return demoStreamingEvidence(label + " · 未采集")
}

// downstreamSummary 复用内置演示血缘图计算输出资产的下游影响。
func downstreamSummary(lineage *lineageIndex, outputAssetID string) (count, masked int, names []string, evaluated bool) {
	names = []string{}
	if lineage == nil || strings.TrimSpace(outputAssetID) == "" {
		return 0, 0, names, false
	}
	analysis, err := lineage.impactFor(outputAssetID, "")
	if err != nil {
		return 0, 0, names, false
	}
	for _, consumer := range analysis.Consumers {
		if consumer.Masked {
			continue
		}
		names = append(names, consumer.Name)
	}
	return analysis.ImpactedCount, analysis.MaskedCount, names, true
}

// ---------------------------------------------------------------------------
// 演示流处理数据
//
// 5 条演示链路的形态互不相同（路线图 5.3.2）：
//   - pl-orders：lag 健康，checkpoint 全部完成，exactly-once 端到端已验证；
//   - pl-events：分区 lag 持续升高，checkpoint 连续超时/失败，EO 仅部分验证；
//   - pl-inventory：watermark 落后 31 分钟且存在大量 late data，EO 仅有配置意图；
//   - pl-payment：反压严重、subtask 倾斜 2.4 倍，EO 未验证；
//   - pl-archive：链路 paused，多数区块 not-collected，只保留可恢复点与 DLQ 存量。
// ---------------------------------------------------------------------------

func demoStreaming(now time.Time, lineage *lineageIndex, runs map[string]*pipelineRunHistory) map[string]*StreamingCorrectness {
	demos := []*StreamingCorrectness{
		demoOrderStreaming(now, lineage, runs),
		demoEventStreaming(now, lineage, runs),
		demoInventoryStreaming(now, lineage, runs),
		demoPaymentStreaming(now, lineage, runs),
		demoArchiveStreaming(now, lineage, runs),
	}
	out := make(map[string]*StreamingCorrectness, len(demos))
	for _, demo := range demos {
		out[demo.PipelineID] = demo
	}
	return out
}

const (
	streamingNoteDefault = "演示数据 · 未连接 Kafka / Flink / CDC 运行时；配置意图与验证证据分列，不会把配置当成已验证语义。"
	streamingLagSource   = "内置流处理演示数据 · 演示编排 · 未调用 Kafka AdminClient（非 Kafka API 采集）"
)

func demoOrderStreaming(now time.Time, lineage *lineageIndex, runs map[string]*pipelineRunHistory) *StreamingCorrectness {
	const pipelineID = "pl-orders"
	lag := buildConsumerLag(
		"orders-cdc",
		"lakeview-orders-ingest",
		[]ConsumerLagPartition{
			lagPartition(0, 8_842_186, 4),
			lagPartition(1, 7_912_472, 8),
			lagPartition(2, 8_104_204, 7),
			lagPartition(3, 6_884_118, 7),
			lagPartition(4, 8_008_431, 11),
			lagPartition(5, 9_214_712, 94),
			lagPartition(6, 7_602_330, 8),
			lagPartition(7, 8_311_003, 6),
		},
		streamingAt(now, 38*time.Minute),
		"stable",
		[]int64{96, 118, 104, 132, 145, 138, 151, 145},
		streamingLagSource,
		"健康链路：2 分钟窗口内总 lag 稳定在两位数，最大 lag 分区为 orders-cdc-5。",
	)
	lag.CollectedAt = nil

	source := SourceProgress{
		SourceType:       SourcePositionPostgresWAL,
		SourceName:       "postgres_trade.public.orders（复制槽 lv_orders_slot）",
		LSN:              "0/3A8F2C10",
		ConsumedLSN:      "0/3A8F1B88",
		Partition:        0,
		LagSeconds:       2,
		CurrentPosition:  "LSN 0/3A8F2C10",
		ConsumedPosition: "LSN 0/3A8F1B88",
		PositionSource:   "演示编排 · 未读取 pg_replication_slots / pg_stat_replication",
		Note:             "WAL 位点延迟 2 秒，处于健康范围。",
	}

	watermark := WatermarkState{
		CurrentWatermark:       streamingAt(now, 3*time.Second),
		EventTimeLagSeconds:    3,
		OutOfOrderRecords:      12,
		LateRecords:            0,
		AllowedLatenessSeconds: 30,
		AllowedLatenessSource:  "Flink job 配置定义 · allowedLateness=30s（CONFIG 语义，未读取运行时生效值）",
		ObservationWindow:      "最近 15 分钟",
		Note:                   "事件时间仅落后 3 秒，没有 late data。",
	}

	checkpoints := buildCheckpointHistory(
		"RocksDB · 增量 checkpoint · S3（RustFS）",
		[]CheckpointEntry{
			{CheckpointID: "cp-orders-1192", TriggeredAt: streamingAt(now, 40*time.Second), DurationMs: 2_400, SizeBytes: 39_640_000_000, Status: CheckpointStatusCompleted},
			{CheckpointID: "cp-orders-1191", TriggeredAt: streamingAt(now, 2*time.Minute), DurationMs: 2_600, SizeBytes: 39_520_000_000, Status: CheckpointStatusCompleted},
			{CheckpointID: "cp-orders-1190", TriggeredAt: streamingAt(now, 4*time.Minute), DurationMs: 2_300, SizeBytes: 39_410_000_000, Status: CheckpointStatusCompleted},
			{CheckpointID: "cp-orders-1189", TriggeredAt: streamingAt(now, 6*time.Minute), DurationMs: 3_100, SizeBytes: 39_280_000_000, Status: CheckpointStatusCompleted},
			{CheckpointID: "cp-orders-1188", TriggeredAt: streamingAt(now, 8*time.Minute), DurationMs: 2_500, SizeBytes: 39_150_000_000, Status: CheckpointStatusCompleted},
			{CheckpointID: "cp-orders-1187", TriggeredAt: streamingAt(now, 10*time.Minute), DurationMs: 2_200, SizeBytes: 39_020_000_000, Status: CheckpointStatusCompleted},
			{CheckpointID: "cp-orders-1186", TriggeredAt: streamingAt(now, 12*time.Minute), DurationMs: 2_700, SizeBytes: 38_930_000_000, Status: CheckpointStatusCompleted},
			{CheckpointID: "cp-orders-1185", TriggeredAt: streamingAt(now, 14*time.Minute), DurationMs: 2_400, SizeBytes: 38_842_000_000, Status: CheckpointStatusCompleted},
		},
		buildStateSizeTrend(
			"最近 40 分钟 · 每 5 分钟采样",
			300,
			[]int64{38_842_000_000, 38_930_000_000, 39_020_000_000, 39_150_000_000, 39_280_000_000, 39_410_000_000, 39_520_000_000, 39_640_000_000},
			"state 大小随订单去重状态缓慢增长，8 个采样点没有异常跳变。",
		),
		"全部 checkpoint 完成，连续失败 0 次。",
	)

	downstreamCount, _, _, _ := downstreamSummary(lineage, "orders")
	rows := latestRunRows(runs, pipelineID)
	savepoints := buildSavepointState(
		[]RestorePoint{
			{SavepointID: "sp-orders-20261203-1700", CreatedAt: streamingAt(now, time.Hour), SizeBytes: 39_480_000_000, Trigger: "manual", Resumable: true, Note: "发布前手动 savepoint"},
			{SavepointID: "sp-orders-20261202-2200", CreatedAt: streamingAt(now, 20*time.Hour), SizeBytes: 38_120_000_000, Trigger: "periodic", Resumable: true},
			{SavepointID: "sp-orders-20261201-1400", CreatedAt: streamingAt(now, 2*24*time.Hour), SizeBytes: 37_260_000_000, Trigger: "periodic", Resumable: true},
		},
		&RestoreDrill{
			DrilledAt:    streamingAt(now, 8*time.Hour),
			Result:       RestoreDrillSucceeded,
			DurationMs:   96_000,
			RestoredFrom: "sp-orders-20261202-2200",
			Note:         "在影子作业从 savepoint 恢复，行数与 watermark 与主作业一致。",
		},
		RecoveryEstimate{
			AffectedPartitions:   []string{"orders-cdc-0", "orders-cdc-1", "orders-cdc-2", "orders-cdc-3", "orders-cdc-4", "orders-cdc-5", "orders-cdc-6", "orders-cdc-7"},
			DuplicateWriteRisk:   "low",
			DuplicateWriteNote:   "orders 端到端幂等已验证（1 小时对账 0 重复），但仍需人工确认重放窗口。",
			EstimatedRows:        rows,
			DownstreamAssetCount: downstreamCount,
			Note:                 "从 savepoint 恢复会回退全部 8 个分区；演练已验证恢复路径。",
		},
		"最近一次恢复演练成功；可恢复点保留 3 个。",
	)

	backpressure := buildBackpressure(
		BackpressureLevelOK,
		[]SubtaskLoad{
			{SubtaskIndex: 0, BusyPercent: 38.4},
			{SubtaskIndex: 1, BusyPercent: 41.2},
			{SubtaskIndex: 2, BusyPercent: 45.1},
			{SubtaskIndex: 3, BusyPercent: 42.6},
			{SubtaskIndex: 4, BusyPercent: 47.3},
			{SubtaskIndex: 5, BusyPercent: 39.8},
			{SubtaskIndex: 6, BusyPercent: 44.0},
			{SubtaskIndex: 7, BusyPercent: 43.2},
		},
		"最近 5 分钟 busy / idle 采样",
		"没有反压：最忙与最闲 subtask 的 busy 率接近。",
	)

	exactlyOnce := buildExactlyOnceCoverage(
		[]ExactlyOnceSegment{
			{
				Stage:              ExactlyOnceStageSource,
				Name:               "PostgreSQL WAL source（orders）",
				ConfigIntent:       "checkpoint 完成时提交 WAL 位点（LSN），启用幂等读取。",
				ConfigSource:       "Flink job 定义 · 演示（CONFIG 语义，不是运行证据）",
				Verified:           true,
				VerificationMethod: "端到端对账：重放最近 1 小时 WAL，比较 Iceberg 行数与订单主键去重计数。",
				VerificationNote:   "1 小时窗口 0 重复、0 丢失。",
				LastVerifiedAt:     streamingAt(now, 30*time.Hour),
			},
			{
				Stage:              ExactlyOnceStageOperator,
				Name:               "Flink 有状态去重算子",
				ConfigIntent:       "checkpoint exactly-once + keyed state（按 order_id 去重，TTL 24h）。",
				ConfigSource:       "Flink job 定义 · 演示（CONFIG 语义）",
				Verified:           true,
				VerificationMethod: "savepoint 恢复演练：对比恢复前后状态键数、watermark 与输出摘要。",
				VerificationNote:   "影子作业恢复后状态摘要一致。",
				LastVerifiedAt:     streamingAt(now, 8*time.Hour),
			},
			{
				Stage:              ExactlyOnceStageSink,
				Name:               "Iceberg sink（lakeview.ods.fact_orders）",
				ConfigIntent:       "两阶段提交：checkpoint 完成时提交 Iceberg 事务；按 order_id 幂等 merge。",
				ConfigSource:       "Flink job 定义 · 演示（CONFIG 语义）",
				Verified:           true,
				VerificationMethod: "端到端幂等验证：注入 1,000,000 条重复订单事件，检查 Iceberg 快照行数与主键唯一性。",
				VerificationNote:   "重复注入后行数不变，0 重复主键。",
				LastVerifiedAt:     streamingAt(now, 30*time.Hour),
			},
		},
		"全部链路段都有验证证据；配置意图与验证证据分列（路线图 3.3）。",
	)

	deadLetter := DeadLetterRecords{
		Topic:                   "orders-dlq",
		RecordCount:             0,
		SchemaIncompatibleCount: 0,
		LastRecordAt:            nil,
		Samples:                 []DeadLetterSample{},
		HandlingSuggestions: []string{
			"仅建议：当前窗口没有毒消息，保持 DLQ 监控即可，不需要清理动作。",
		},
		Note: "最近 15 分钟 DLQ 为空；本步骤不执行任何清理或重放。",
	}

	return &StreamingCorrectness{
		PipelineID:       pipelineID,
		PipelineName:     "交易订单实时入湖",
		OperationalState: StreamingStateHealthy,
		Summary:          "lag 健康（总 lag 145）、checkpoint 全部完成、exactly-once 端到端已验证。",
		ConsumerLag:      buildConsumerLagBlock(lag),
		SourceProgress:   buildSourceProgressBlock(source),
		Watermark:        buildWatermarkBlock(watermark),
		Checkpoints:      buildCheckpointBlock(checkpoints),
		Savepoints:       buildSavepointBlock(savepoints),
		Backpressure:     buildBackpressureBlock(backpressure),
		ExactlyOnce:      buildExactlyOnceBlock(exactlyOnce),
		DeadLetter:       buildDeadLetterBlock(deadLetter),
		Note:             streamingNoteDefault,
		Evidence:         demoStreamingEvidence("流处理正确性聚合 · 交易订单实时入湖 · 演示编排"),
	}
}

func demoEventStreaming(now time.Time, lineage *lineageIndex, runs map[string]*pipelineRunHistory) *StreamingCorrectness {
	const pipelineID = "pl-events"
	lags := []int64{84_000, 62_400, 118_600, 96_800, 142_400, 176_200, 208_400, 486_200, 104_600, 138_800, 88_200, 136_000}
	partitions := make([]ConsumerLagPartition, 0, len(lags))
	for index, lag := range lags {
		partitions = append(partitions, lagPartition(index, 8_800_000+int64(index)*10_000, lag))
	}
	lag := buildConsumerLag(
		"events_raw",
		"lv-events",
		partitions,
		streamingAt(now, 4*time.Minute),
		"rising",
		[]int64{1_182_400, 1_320_800, 1_458_200, 1_612_900, 1_742_500, 1_842_600},
		streamingLagSource,
		"总 lag 在最近 6 个采样点单调升高（118.2 万 → 184.3 万），最大 lag 分区为 events_raw-7。",
	)

	source := SourceProgress{
		SourceType:       SourcePositionKafkaOffset,
		SourceName:       "Kafka events_raw · consumer group lv-events",
		Partition:        7,
		SourceOffset:     9_356_200,
		ConsumedOffset:   8_870_000,
		LagSeconds:       428,
		CurrentPosition:  "partition 7 · offset 9,356,200",
		ConsumedPosition: "partition 7 · offset 8,870,000",
		PositionSource:   "演示编排 · 未调用 Kafka AdminClient / listOffsets",
		Note:             "位点延迟 428 秒，且 lag 仍在升高。",
	}

	watermark := WatermarkState{
		CurrentWatermark:       streamingAt(now, 6*time.Second),
		EventTimeLagSeconds:    6,
		OutOfOrderRecords:      1_204,
		LateRecords:            0,
		AllowedLatenessSeconds: 60,
		AllowedLatenessSource:  "Flink job 配置定义 · allowedLateness=60s（CONFIG 语义）",
		ObservationWindow:      "最近 15 分钟",
		Note:                   "事件时间延迟正常；当前问题在消费积压与 checkpoint。",
	}

	checkpoints := buildCheckpointHistory(
		"RocksDB · 全量 checkpoint · S3（RustFS）",
		[]CheckpointEntry{
			{CheckpointID: "cp-events-128", TriggeredAt: streamingAt(now, 18*time.Second), DurationMs: 18_000, SizeBytes: 47_480_000_000, Status: CheckpointStatusInProgress},
			{CheckpointID: "cp-events-127", TriggeredAt: streamingAt(now, 8*time.Minute), DurationMs: 600_000, SizeBytes: 47_020_000_000, Status: CheckpointStatusTimeout, FailureReason: "Checkpoint 超过 10 分钟超时阈值：State 大小 43.8 GiB，S3 上传耗时 612 秒"},
			{CheckpointID: "cp-events-126", TriggeredAt: streamingAt(now, 16*time.Minute), DurationMs: 320_000, SizeBytes: 46_640_000_000, Status: CheckpointStatusFailed, FailureReason: "S3 多段上传被中断：rustfs-3 连接重置（EOF）"},
			{CheckpointID: "cp-events-125", TriggeredAt: streamingAt(now, 24*time.Minute), DurationMs: 600_000, SizeBytes: 46_310_000_000, Status: CheckpointStatusTimeout, FailureReason: "Checkpoint 超时：增量状态 43.1 GiB，超过 checkpointTimeout=10min"},
			{CheckpointID: "cp-events-124", TriggeredAt: streamingAt(now, 32*time.Minute), DurationMs: 180_000, SizeBytes: 45_980_000_000, Status: CheckpointStatusCompleted},
			{CheckpointID: "cp-events-123", TriggeredAt: streamingAt(now, 40*time.Minute), DurationMs: 172_000, SizeBytes: 45_720_000_000, Status: CheckpointStatusCompleted},
			{CheckpointID: "cp-events-122", TriggeredAt: streamingAt(now, 48*time.Minute), DurationMs: 0, SizeBytes: 0, Status: CheckpointStatusAborted, FailureReason: "作业重启导致 checkpoint 被放弃"},
		},
		buildStateSizeTrend(
			"最近 40 分钟 · 每 5 分钟采样",
			300,
			[]int64{33_420_000_000, 35_180_000_000, 37_260_000_000, 39_640_000_000, 41_920_000_000, 44_180_000_000, 46_310_000_000, 47_480_000_000},
			"state 在 40 分钟内从 31.1 GiB 增长到 44.2 GiB；checkpoint 连续超时与状态膨胀同时出现。",
		),
		"连续 3 次 checkpoint 超时/失败，最新一次仍在进行中；最近失败原因是 S3 上传超时。",
	)

	downstreamCount, _, _, _ := downstreamSummary(lineage, "events")
	rows := latestRunRows(runs, pipelineID)
	lagBlock := buildConsumerLagBlock(lag)
	savepoints := buildSavepointState(
		[]RestorePoint{
			{SavepointID: "sp-events-20261203-0900", CreatedAt: streamingAt(now, 2*time.Hour), SizeBytes: 40_210_000_000, Trigger: "manual", Resumable: true, Note: "故障前手动 savepoint"},
			{SavepointID: "sp-events-20261202-1200", CreatedAt: streamingAt(now, 24*time.Hour), SizeBytes: 31_240_000_000, Trigger: "periodic", Resumable: true},
		},
		&RestoreDrill{
			DrilledAt:    streamingAt(now, 3*24*time.Hour),
			Result:       RestoreDrillSucceeded,
			DurationMs:   240_000,
			RestoredFrom: "sp-events-20261202-1200",
			Note:         "演练在 state 规模较小时完成，未覆盖当前 44.2 GiB 规模。",
		},
		RecoveryEstimate{
			AffectedPartitions:   replayPartitionNames(lagBlock),
			DuplicateWriteRisk:   "medium",
			DuplicateWriteNote:   "Kafka source 段已验证 offset 提交，但 Iceberg sink 没有端到端幂等验证；重放可能重复写入。",
			EstimatedRows:        rows,
			DownstreamAssetCount: downstreamCount,
			Note:                 "从 savepoint 恢复会回退 12 个分区；当前 state 规模已超过演练时的 1.5 倍。",
		},
		"最近一次恢复演练成功，但演练规模显著小于当前 state。",
	)

	backpressure := buildBackpressure(
		BackpressureLevelLow,
		[]SubtaskLoad{
			{SubtaskIndex: 0, BusyPercent: 52.4},
			{SubtaskIndex: 1, BusyPercent: 58.2},
			{SubtaskIndex: 2, BusyPercent: 61.4},
			{SubtaskIndex: 3, BusyPercent: 64.8},
			{SubtaskIndex: 4, BusyPercent: 59.6},
			{SubtaskIndex: 5, BusyPercent: 55.2},
			{SubtaskIndex: 6, BusyPercent: 62.0},
			{SubtaskIndex: 7, BusyPercent: 66.5},
			{SubtaskIndex: 8, BusyPercent: 57.3},
			{SubtaskIndex: 9, BusyPercent: 60.1},
			{SubtaskIndex: 10, BusyPercent: 53.8},
			{SubtaskIndex: 11, BusyPercent: 58.9},
		},
		"最近 5 分钟 busy / idle 采样",
		"轻度反压：subtask busy 率整体偏高但倾斜有限。",
	)

	exactlyOnce := buildExactlyOnceCoverage(
		[]ExactlyOnceSegment{
			{
				Stage:              ExactlyOnceStageSource,
				Name:               "Kafka source（events_raw）",
				ConfigIntent:       "checkpoint 完成时提交 consumer offset（Flink KafkaSource 幂等位点提交）。",
				ConfigSource:       "Flink job 定义 · 演示（CONFIG 语义）",
				Verified:           true,
				VerificationMethod: "重放校验：从 savepoint 恢复后比对 committed offset 与 Iceberg 行数。",
				VerificationNote:   "source 段 offset 提交与恢复一致。",
				LastVerifiedAt:     streamingAt(now, 3*24*time.Hour),
			},
			{
				Stage:              ExactlyOnceStageOperator,
				Name:               "Flink 有状态去重算子",
				ConfigIntent:       "checkpoint exactly-once + keyed state（event_id 去重，TTL 24h）。",
				ConfigSource:       "Flink job 定义 · 演示（CONFIG 语义）",
				Verified:           true,
				VerificationMethod: "savepoint 恢复演练：比对状态键数与 watermark 摘要。",
				VerificationNote:   "仅验证状态一致性，未覆盖 sink 事务。",
				LastVerifiedAt:     streamingAt(now, 3*24*time.Hour),
			},
			{
				Stage:              ExactlyOnceStageSink,
				Name:               "Iceberg sink（lakeview.dwd.user_events）",
				ConfigIntent:       "两阶段提交：checkpoint 完成时提交 Iceberg 事务。",
				ConfigSource:       "Flink job 定义 · 演示（CONFIG 语义）",
				Verified:           false,
				VerificationMethod: "无端到端幂等验证",
				VerificationNote:   "Checkpoint 127/126 超时后存在未提交事务；尚未验证重放是否重复写入。",
			},
		},
		"source 与 operator 有验证证据，sink 仅有配置意图：判定为部分验证。",
	)

	deadLetter := DeadLetterRecords{
		Topic:                   "events-dlq",
		RecordCount:             1_284,
		SchemaIncompatibleCount: 312,
		LastRecordAt:            streamingAt(now, 6*time.Minute),
		Samples: []DeadLetterSample{
			{
				SampleID:      "dlq-events-8842",
				FailureKind:   "schema-incompatible",
				RecordedAt:    streamingAt(now, 6*time.Minute),
				MaskedMessage: `{"event_id":"evt_****","user_id":"u_****","page_url":"https://****/checkout","device":{"fingerprint":"****"},"schema_version":24}`,
				MaskedFields:  []string{"user_id", "page_url", "device.fingerprint"},
				MaskApplied:   true,
				Note:          "schema v24 新增必填字段 device.fingerprint，旧客户端未上报。",
			},
			{
				SampleID:      "dlq-events-8841",
				FailureKind:   "deserialization",
				RecordedAt:    streamingAt(now, 11*time.Minute),
				MaskedMessage: `{"event_id":"evt_****","payload":"<<无法解析的 base64 已脱敏>>"}`,
				MaskedFields:  []string{"event_id", "payload"},
				MaskApplied:   true,
				Note:          "Avro 反序列化失败：magic byte 与 schema registry 版本不匹配。",
			},
		},
		HandlingSuggestions: []string{
			"仅建议：先确认 schema v24 的兼容性回退策略，再决定是否重放这 312 条不兼容记录。",
			"仅建议：重放前抽样核对 schema_version=23 的客户端版本分布。",
			"仅建议：不要直接清空 DLQ；本步骤没有执行任何修复、清理或重放动作。",
		},
		Note: "DLQ 记录时间与计数均来自内置演示数据；处理建议未执行。",
	}

	return &StreamingCorrectness{
		PipelineID:       pipelineID,
		PipelineName:     "用户行为流式同步",
		OperationalState: StreamingStateLagRising,
		Summary:          "分区 lag 持续升高（总 lag 184.3 万），checkpoint 连续 3 次超时/失败，exactly-once 仅部分验证。",
		ConsumerLag:      lagBlock,
		SourceProgress:   buildSourceProgressBlock(source),
		Watermark:        buildWatermarkBlock(watermark),
		Checkpoints:      buildCheckpointBlock(checkpoints),
		Savepoints:       buildSavepointBlock(savepoints),
		Backpressure:     buildBackpressureBlock(backpressure),
		ExactlyOnce:      buildExactlyOnceBlock(exactlyOnce),
		DeadLetter:       buildDeadLetterBlock(deadLetter),
		Note:             streamingNoteDefault,
		Evidence:         demoStreamingEvidence("流处理正确性聚合 · 用户行为流式同步 · 演示编排"),
	}
}

func demoInventoryStreaming(now time.Time, lineage *lineageIndex, runs map[string]*pipelineRunHistory) *StreamingCorrectness {
	const pipelineID = "pl-inventory"
	lag := buildConsumerLag(
		"wms.inventory_cdc",
		"lakeview-inventory-binlog",
		[]ConsumerLagPartition{
			lagPartition(0, 2_104_200, 22),
			lagPartition(1, 2_097_480, 18),
			lagPartition(2, 2_112_030, 31),
			lagPartition(3, 2_089_760, 15),
		},
		streamingAt(now, 50*time.Minute),
		"stable",
		[]int64{74, 82, 68, 91, 86},
		streamingLagSource,
		"Kafka lag 正常（总 lag 86）；问题在事件时间与 binlog 位点延迟，而不是消费积压。",
	)

	source := SourceProgress{
		SourceType:             SourcePositionMySQLBinlog,
		SourceName:             "wms.inventory_snapshot（MySQL binlog）",
		BinlogFile:             "mysql-bin.000842",
		BinlogPosition:         152_340_021,
		ConsumedBinlogFile:     "mysql-bin.000842",
		ConsumedBinlogPosition: 151_998_004,
		Partition:              0,
		LagSeconds:             1_860,
		CurrentPosition:        "mysql-bin.000842:152,340,021",
		ConsumedPosition:       "mysql-bin.000842:151,998,004",
		PositionSource:         "演示编排 · 未执行 SHOW MASTER STATUS / SHOW REPLICA STATUS",
		Note:                   "binlog 位点延迟 31 分钟，与 watermark 延迟一致。",
	}

	watermark := WatermarkState{
		CurrentWatermark:        streamingAt(now, 31*time.Minute),
		EventTimeLagSeconds:     1_860,
		OutOfOrderRecords:       48_260,
		LateRecords:             12_480,
		AllowedLatenessSeconds:  300,
		AllowedLatenessSource:   "Flink job 配置定义 · allowedLateness=300s（CONFIG 语义，未读取运行时生效值）",
		LastThresholdExceededAt: streamingAt(now, 12*time.Minute),
		ObservationWindow:       "最近 30 分钟",
		Note:                    "watermark 落后 31 分钟，12,480 条 late data 已超过 300 秒允许延迟并进入侧输出，未写入主表。",
	}

	checkpoints := buildCheckpointHistory(
		"RocksDB · 增量 checkpoint · S3（RustFS）",
		[]CheckpointEntry{
			{CheckpointID: "cp-inventory-642", TriggeredAt: streamingAt(now, 35*time.Second), DurationMs: 3_200, SizeBytes: 8_420_000_000, Status: CheckpointStatusCompleted},
			{CheckpointID: "cp-inventory-641", TriggeredAt: streamingAt(now, 2*time.Minute), DurationMs: 3_600, SizeBytes: 8_380_000_000, Status: CheckpointStatusCompleted},
			{CheckpointID: "cp-inventory-640", TriggeredAt: streamingAt(now, 4*time.Minute), DurationMs: 3_400, SizeBytes: 8_310_000_000, Status: CheckpointStatusCompleted},
			{CheckpointID: "cp-inventory-639", TriggeredAt: streamingAt(now, 26*time.Minute), DurationMs: 120_000, SizeBytes: 8_260_000_000, Status: CheckpointStatusFailed, FailureReason: "侧输出缓冲区超过阈值，checkpoint 对齐阶段超时"},
			{CheckpointID: "cp-inventory-638", TriggeredAt: streamingAt(now, 34*time.Minute), DurationMs: 3_100, SizeBytes: 8_240_000_000, Status: CheckpointStatusCompleted},
			{CheckpointID: "cp-inventory-637", TriggeredAt: streamingAt(now, 36*time.Minute), DurationMs: 3_300, SizeBytes: 8_200_000_000, Status: CheckpointStatusCompleted},
		},
		buildStateSizeTrend(
			"最近 30 分钟 · 每 5 分钟采样",
			300,
			[]int64{8_090_000_000, 8_140_000_000, 8_200_000_000, 8_240_000_000, 8_310_000_000, 8_380_000_000, 8_420_000_000},
			"state 增长平稳；一次失败与 late data 阈值同时发生，但随后 checkpoint 恢复正常。",
		),
		"最新 checkpoint 完成，连续失败 0 次；最近 30 分钟内有 1 次失败。",
	)

	downstreamCount, _, _, _ := downstreamSummary(lineage, "inventory")
	rows := latestRunRows(runs, pipelineID)
	savepoints := buildSavepointState(
		[]RestorePoint{
			{SavepointID: "sp-inventory-20261203-1650", CreatedAt: streamingAt(now, time.Hour), SizeBytes: 8_360_000_000, Trigger: "manual", Resumable: true, Note: "处理 late data 前的手动 savepoint"},
			{SavepointID: "sp-inventory-20261202-1650", CreatedAt: streamingAt(now, 25*time.Hour), SizeBytes: 7_980_000_000, Trigger: "periodic", Resumable: true},
		},
		&RestoreDrill{
			DrilledAt:    streamingAt(now, 2*24*time.Hour),
			Result:       RestoreDrillSucceeded,
			DurationMs:   150_000,
			RestoredFrom: "sp-inventory-20261202-1650",
			Note:         "恢复演练成功，但未验证 late data 侧输出的重复写入。",
		},
		RecoveryEstimate{
			AffectedPartitions:   []string{"wms.inventory_cdc-0", "wms.inventory_cdc-1", "wms.inventory_cdc-2", "wms.inventory_cdc-3"},
			DuplicateWriteRisk:   "medium",
			DuplicateWriteNote:   "Iceberg upsert 的 merge 幂等性从未验证；late data 侧输出未纳入验证范围。",
			EstimatedRows:        rows,
			DownstreamAssetCount: downstreamCount,
			Note:                 "从 savepoint 恢复会回退 4 个分区；late data 侧输出需要单独核对。",
		},
		"最近一次恢复演练成功；late data 侧输出未纳入演练。",
	)

	backpressure := buildBackpressure(
		BackpressureLevelOK,
		[]SubtaskLoad{
			{SubtaskIndex: 0, BusyPercent: 46.2},
			{SubtaskIndex: 1, BusyPercent: 52.8},
			{SubtaskIndex: 2, BusyPercent: 49.4},
			{SubtaskIndex: 3, BusyPercent: 55.1},
		},
		"最近 5 分钟 busy / idle 采样",
		"没有反压；延迟来自 binlog 位点而不是计算压力。",
	)

	exactlyOnce := buildExactlyOnceCoverage(
		[]ExactlyOnceSegment{
			{
				Stage:              ExactlyOnceStageSource,
				Name:               "MySQL CDC source（inventory）",
				ConfigIntent:       "Flink CDC source 依赖 checkpoint 恢复 binlog 位点。",
				ConfigSource:       "Flink job 定义 · 演示（CONFIG 语义）",
				Verified:           false,
				VerificationMethod: "无位点恢复验证记录",
				VerificationNote:   "未做过从 savepoint 恢复并核对 binlog file+position 的演练。",
			},
			{
				Stage:              ExactlyOnceStageOperator,
				Name:               "Flink 有状态库存算子",
				ConfigIntent:       "checkpoint exactly-once，state backend = RocksDB 增量 checkpoint。",
				ConfigSource:       "Flink job 定义 · 演示（CONFIG 语义）",
				Verified:           false,
				VerificationMethod: "无状态一致性验证记录",
				VerificationNote:   "没有状态摘要比对或重放校验证据。",
			},
			{
				Stage:              ExactlyOnceStageSink,
				Name:               "Iceberg upsert sink（lakeview.dwd.inventory_snapshot）",
				ConfigIntent:       "按主键 merge 的 Iceberg 两阶段提交。",
				ConfigSource:       "Flink job 定义 · 演示（CONFIG 语义）",
				Verified:           false,
				VerificationMethod: "无端到端幂等验证记录",
				VerificationNote:   "未验证 merge 幂等性；late data 侧输出未纳入验证范围。",
			},
		},
		"三段都只有配置意图，没有任何验证证据：判定为仅配置。",
	)

	deadLetter := DeadLetterRecords{
		Topic:                   "inventory-dlq",
		RecordCount:             58,
		SchemaIncompatibleCount: 0,
		LastRecordAt:            streamingAt(now, 40*time.Minute),
		Samples: []DeadLetterSample{
			{
				SampleID:      "dlq-inventory-58",
				FailureKind:   "null-key",
				RecordedAt:    streamingAt(now, 40*time.Minute),
				MaskedMessage: `{"sku_id":"sku_****","warehouse_id":null,"op":"update"}`,
				MaskedFields:  []string{"sku_id"},
				MaskApplied:   true,
				Note:          "主键 warehouse_id 为空，无法执行 merge，已隔离到 DLQ。",
			},
		},
		HandlingSuggestions: []string{
			"仅建议：先核对上游 binlog 中 warehouse_id 的空值来源，再决定是否重放。",
			"仅建议：不要清空 DLQ；本步骤没有执行任何修复或重放动作。",
		},
		Note: "DLQ 计数与样例来自内置演示数据；处理建议未执行。",
	}

	return &StreamingCorrectness{
		PipelineID:       pipelineID,
		PipelineName:     "库存变更镜像",
		OperationalState: StreamingStateWatermarkDelay,
		Summary:          "watermark 落后 31 分钟、12,480 条 late data；exactly-once 仅有配置意图、没有验证证据。",
		ConsumerLag:      buildConsumerLagBlock(lag),
		SourceProgress:   buildSourceProgressBlock(source),
		Watermark:        buildWatermarkBlock(watermark),
		Checkpoints:      buildCheckpointBlock(checkpoints),
		Savepoints:       buildSavepointBlock(savepoints),
		Backpressure:     buildBackpressureBlock(backpressure),
		ExactlyOnce:      buildExactlyOnceBlock(exactlyOnce),
		DeadLetter:       buildDeadLetterBlock(deadLetter),
		Note:             streamingNoteDefault,
		Evidence:         demoStreamingEvidence("流处理正确性聚合 · 库存变更镜像 · 演示编排"),
	}
}

func demoPaymentStreaming(now time.Time, lineage *lineageIndex, runs map[string]*pipelineRunHistory) *StreamingCorrectness {
	const pipelineID = "pl-payment"
	lag := buildConsumerLag(
		"payment_raw",
		"lakeview-payment-settlement",
		[]ConsumerLagPartition{
			lagPartition(0, 4_820_000, 8_200),
			lagPartition(1, 4_828_000, 12_800),
			lagPartition(2, 4_836_000, 24_100),
			lagPartition(3, 4_844_000, 9_640),
			lagPartition(4, 4_852_000, 18_300),
			lagPartition(5, 4_860_000, 6_100),
		},
		streamingAt(now, 12*time.Minute),
		"rising",
		[]int64{62_400, 68_100, 72_800, 76_400, 79_140},
		streamingLagSource,
		"总 lag 7.9 万且持续升高；计算侧反压放大了消费积压。",
	)

	source := SourceProgress{
		SourceType:       SourcePositionKafkaOffset,
		SourceName:       "Kafka payment_raw · consumer group lakeview-payment-settlement",
		Partition:        2,
		SourceOffset:     4_860_100,
		ConsumedOffset:   4_836_000,
		LagSeconds:       168,
		CurrentPosition:  "partition 2 · offset 4,860,100",
		ConsumedPosition: "partition 2 · offset 4,836,000",
		PositionSource:   "演示编排 · 未调用 Kafka AdminClient / listOffsets",
		Note:             "位点延迟 168 秒，最大 lag 分区为 payment_raw-2。",
	}

	watermark := WatermarkState{
		CurrentWatermark:       streamingAt(now, 9*time.Second),
		EventTimeLagSeconds:    9,
		OutOfOrderRecords:      860,
		LateRecords:            24,
		AllowedLatenessSeconds: 60,
		AllowedLatenessSource:  "Flink job 配置定义 · allowedLateness=60s（CONFIG 语义）",
		ObservationWindow:      "最近 15 分钟",
		Note:                   "事件时间略有延迟，24 条 late data 在允许范围内。",
	}

	checkpoints := buildCheckpointHistory(
		"RocksDB · 增量 checkpoint · S3（RustFS）",
		[]CheckpointEntry{
			{CheckpointID: "cp-payment-524", TriggeredAt: streamingAt(now, 45*time.Second), DurationMs: 12_400, SizeBytes: 12_840_000_000, Status: CheckpointStatusCompleted},
			{CheckpointID: "cp-payment-523", TriggeredAt: streamingAt(now, 3*time.Minute), DurationMs: 13_800, SizeBytes: 12_760_000_000, Status: CheckpointStatusCompleted},
			{CheckpointID: "cp-payment-522", TriggeredAt: streamingAt(now, 5*time.Minute), DurationMs: 600_000, SizeBytes: 12_690_000_000, Status: CheckpointStatusFailed, FailureReason: "Sink 反压导致 checkpoint 对齐阶段超时"},
			{CheckpointID: "cp-payment-521", TriggeredAt: streamingAt(now, 7*time.Minute), DurationMs: 14_200, SizeBytes: 12_600_000_000, Status: CheckpointStatusCompleted},
			{CheckpointID: "cp-payment-520", TriggeredAt: streamingAt(now, 9*time.Minute), DurationMs: 13_100, SizeBytes: 12_520_000_000, Status: CheckpointStatusCompleted},
		},
		buildStateSizeTrend(
			"最近 20 分钟 · 每 5 分钟采样",
			300,
			[]int64{12_180_000_000, 12_340_000_000, 12_520_000_000, 12_690_000_000, 12_840_000_000},
			"state 平稳增长；checkpoint 失败由 Sink 反压触发，随后恢复。",
		),
		"最新 checkpoint 完成，连续失败 0 次；最近 20 分钟内有 1 次失败。",
	)

	downstreamCount, _, _, _ := downstreamSummary(lineage, "payment")
	rows := latestRunRows(runs, pipelineID)
	savepoints := buildSavepointState(
		[]RestorePoint{
			{SavepointID: "sp-payment-20261203-1600", CreatedAt: streamingAt(now, 2*time.Hour), SizeBytes: 12_740_000_000, Trigger: "manual", Resumable: true, Note: "反压恶化前的手动 savepoint"},
			{SavepointID: "sp-payment-20261202-0800", CreatedAt: streamingAt(now, 34*time.Hour), SizeBytes: 11_920_000_000, Trigger: "periodic", Resumable: true},
		},
		&RestoreDrill{
			DrilledAt:    streamingAt(now, 24*time.Hour),
			Result:       RestoreDrillFailed,
			DurationMs:   900_000,
			RestoredFrom: "sp-payment-20261202-0800",
			Note:         "恢复演练在 Sink 反压下超时，未完成状态校验。",
		},
		RecoveryEstimate{
			AffectedPartitions:   []string{"payment_raw-0", "payment_raw-1", "payment_raw-2", "payment_raw-3", "payment_raw-4", "payment_raw-5"},
			DuplicateWriteRisk:   "high",
			DuplicateWriteNote:   "exactly-once 未验证，source 使用非 checkpoint 对齐的手动 offset 提交；重放可能重复写入。",
			EstimatedRows:        rows,
			DownstreamAssetCount: downstreamCount,
			Note:                 "最近一次恢复演练失败；从该点恢复会影响全部 6 个分区。",
		},
		"最近一次恢复演练失败（超时）；恢复路径未验证。",
	)

	backpressure := buildBackpressure(
		BackpressureLevelCritical,
		[]SubtaskLoad{
			{SubtaskIndex: 0, BusyPercent: 99.8},
			{SubtaskIndex: 1, BusyPercent: 98.6},
			{SubtaskIndex: 2, BusyPercent: 96.2},
			{SubtaskIndex: 3, BusyPercent: 94.8},
			{SubtaskIndex: 4, BusyPercent: 88.0},
			{SubtaskIndex: 5, BusyPercent: 41.3},
		},
		"最近 5 分钟 busy / idle 采样",
		"subtask 0 与 subtask 5 的 busy 率相差 2.42 倍：payment_raw 分区键分布不均；建议先做 keyBy 重分布（仅建议，未执行）。",
	)

	exactlyOnce := buildExactlyOnceCoverage(
		[]ExactlyOnceSegment{
			{
				Stage:              ExactlyOnceStageSource,
				Name:               "Kafka source（payment_raw）",
				ConfigIntent:       "手动提交 offset（每 5 秒），未与 checkpoint 对齐。",
				ConfigSource:       "Flink job 定义 · 演示（CONFIG 语义）",
				Verified:           false,
				VerificationMethod: "无验证记录",
				VerificationNote:   "非 checkpoint 对齐的 offset 提交无法保证 exactly-once 起点。",
			},
			{
				Stage:              ExactlyOnceStageOperator,
				Name:               "Flink 清算宽表算子",
				ConfigIntent:       "",
				ConfigSource:       "未记录配置意图",
				Verified:           false,
				VerificationMethod: "无验证记录",
				VerificationNote:   "该段既没有配置意图，也没有验证证据。",
			},
			{
				Stage:              ExactlyOnceStageSink,
				Name:               "StarRocks stream load（payment_wide）",
				ConfigIntent:       "按 payment_id 幂等 upsert（配置声明）。",
				ConfigSource:       "StarRocks 表定义 · 演示（CONFIG 语义）",
				Verified:           false,
				VerificationMethod: "无验证记录",
				VerificationNote:   "未验证重复键冲突处理与事务边界。",
			},
		},
		"存在没有配置意图的链路段，且没有任何验证证据：判定为未验证。",
	)

	deadLetter := DeadLetterRecords{
		Topic:                   "payment-dlq",
		RecordCount:             862,
		SchemaIncompatibleCount: 0,
		LastRecordAt:            streamingAt(now, 20*time.Minute),
		Samples: []DeadLetterSample{
			{
				SampleID:      "dlq-payment-862",
				FailureKind:   "idempotency-conflict",
				RecordedAt:    streamingAt(now, 20*time.Minute),
				MaskedMessage: `{"payment_id":"pay_****","order_id":"ord_****","amount":"***","currency":"CNY","channel":"****","conflict":"duplicate settlement key"}`,
				MaskedFields:  []string{"payment_id", "order_id", "amount", "channel"},
				MaskApplied:   true,
				Note:          "同一 payment_id 出现两次清算事件，且金额不一致。",
			},
		},
		HandlingSuggestions: []string{
			"仅建议：先按 payment_id 聚合冲突记录，确认是否为上游重复投递。",
			"仅建议：在已验证的幂等策略确定前不要重放这批记录；本步骤未执行任何动作。",
		},
		Note: "DLQ 计数与样例来自内置演示数据；处理建议未执行。",
	}

	return &StreamingCorrectness{
		PipelineID:       pipelineID,
		PipelineName:     "支付清结算宽表",
		OperationalState: StreamingStateBackpressure,
		Summary:          "反压严重（subtask 倾斜 2.42 倍）、恢复演练失败、exactly-once 未验证。",
		ConsumerLag:      buildConsumerLagBlock(lag),
		SourceProgress:   buildSourceProgressBlock(source),
		Watermark:        buildWatermarkBlock(watermark),
		Checkpoints:      buildCheckpointBlock(checkpoints),
		Savepoints:       buildSavepointBlock(savepoints),
		Backpressure:     buildBackpressureBlock(backpressure),
		ExactlyOnce:      buildExactlyOnceBlock(exactlyOnce),
		DeadLetter:       buildDeadLetterBlock(deadLetter),
		Note:             streamingNoteDefault,
		Evidence:         demoStreamingEvidence("流处理正确性聚合 · 支付清结算宽表 · 演示编排"),
	}
}

func demoArchiveStreaming(now time.Time, lineage *lineageIndex, runs map[string]*pipelineRunHistory) *StreamingCorrectness {
	const pipelineID = "pl-archive"
	pausedReason := "链路已暂停（2 小时前人工暂停）：未采集该区块的实时数据，无法给出当前结论。"
	rows := latestRunRows(runs, pipelineID)
	savepoints := buildSavepointState(
		[]RestorePoint{
			{SavepointID: "sp-archive-20261130-0000", CreatedAt: streamingAt(now, 3*24*time.Hour), SizeBytes: 4_260_000_000, Trigger: "manual", Resumable: true, Note: "暂停前保存的恢复点"},
			{SavepointID: "sp-archive-20261128-0000", CreatedAt: streamingAt(now, 5*24*time.Hour), SizeBytes: 4_120_000_000, Trigger: "periodic", Resumable: true},
		},
		&RestoreDrill{
			DrilledAt:    streamingAt(now, 5*24*time.Hour),
			Result:       RestoreDrillSucceeded,
			DurationMs:   120_000,
			RestoredFrom: "sp-archive-20261128-0000",
			Note:         "在链路暂停前完成的恢复演练。",
		},
		RecoveryEstimate{
			AffectedPartitions:   []string{},
			DuplicateWriteRisk:   "unknown",
			DuplicateWriteNote:   "链路已暂停且未采集 exactly-once 证据，无法评估重复写入风险；按最高风险对待。",
			EstimatedRows:        rows,
			DownstreamAssetCount: 0,
			Note:                 "分区与下游影响未采集；0 不代表没有影响。",
		},
		"暂停后仍保留 2 个可恢复点；恢复演练结果来自暂停前。",
	)
	_, _, archiveNames, archiveEvaluated := downstreamSummary(lineage, "archive")
	savepoints.RecoveryEstimate.DownstreamAssetCount = len(archiveNames)
	if !archiveEvaluated {
		savepoints.RecoveryEstimate.Note = "输出资产不在演示血缘图内，下游影响无法评估；0 不代表没有影响。"
	}

	deadLetter := DeadLetterRecords{
		Topic:                   "archive-dlq",
		RecordCount:             12,
		SchemaIncompatibleCount: 0,
		LastRecordAt:            streamingAt(now, 2*time.Hour),
		Samples: []DeadLetterSample{
			{
				SampleID:      "dlq-archive-12",
				FailureKind:   "deserialization",
				RecordedAt:    streamingAt(now, 2*time.Hour),
				MaskedMessage: `{"archive_batch":"arc_****","oracle_rowid":"****","payload":"<<脱敏后的 Oracle 归档片段>>"}`,
				MaskedFields:  []string{"archive_batch", "oracle_rowid", "payload"},
				MaskApplied:   true,
				Note:          "Oracle 归档导出格式变更导致反序列化失败。",
			},
		},
		HandlingSuggestions: []string{
			"仅建议：链路恢复后先核对归档文件格式，再决定是否重放这 12 条记录。",
			"仅建议：暂停期间不要清理 DLQ；本步骤没有执行任何动作。",
		},
		Note: "暂停前的 DLQ 存量证据；本步骤不执行清理或重放。",
	}

	return &StreamingCorrectness{
		PipelineID:       pipelineID,
		PipelineName:     "历史订单归档",
		OperationalState: StreamingStatePaused,
		Summary:          "链路已暂停：8 个区块中 6 个未采集，仅保留可恢复点与 DLQ 存量证据。",
		ConsumerLag:      missingBlock[ConsumerLag](pausedReason, streamingMissingEvidence("分区 lag")),
		SourceProgress:   missingBlock[SourceProgress](pausedReason, streamingMissingEvidence("CDC 位点")),
		Watermark:        missingBlock[WatermarkState](pausedReason, streamingMissingEvidence("Watermark")),
		Checkpoints:      missingBlock[CheckpointHistory](pausedReason, streamingMissingEvidence("Checkpoint 历史")),
		Savepoints:       buildSavepointBlock(savepoints),
		Backpressure:     missingBlock[BackpressureState](pausedReason, streamingMissingEvidence("Backpressure")),
		ExactlyOnce:      missingBlock[ExactlyOnceCoverage](pausedReason, streamingMissingEvidence("Exactly-once 覆盖")),
		DeadLetter:       buildDeadLetterBlock(deadLetter),
		Note:             "链路已暂停：多数实时区块未采集；可恢复点与 DLQ 存量仍可用于恢复规划。" + streamingNoteDefault,
		Evidence:         demoStreamingEvidence("流处理正确性聚合 · 历史订单归档（paused）· 演示编排"),
	}
}

// latestRunRows 取链路最近一次运行的输出行数，作为重放行数的上界估算。
func latestRunRows(runs map[string]*pipelineRunHistory, pipelineID string) int64 {
	history, ok := runs[pipelineID]
	if !ok || len(history.Runs) == 0 {
		return 0
	}
	return history.Runs[0].OutputRows
}
