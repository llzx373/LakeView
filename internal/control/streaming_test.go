package control

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// 辅助函数
// ---------------------------------------------------------------------------

func assertDemoStreamingEvidence(t *testing.T, name string, meta EvidenceMeta) {
	t.Helper()
	if !meta.Valid() || meta.Origin != OriginDemo {
		t.Errorf("%s 必须是合法的 demo 证据：%+v", name, meta)
	}
	if meta.Source != "内置流处理演示数据" {
		t.Errorf("%s 的 source 必须写明内置流处理演示数据，得到 %q", name, meta.Source)
	}
	if meta.ObservedAt != nil {
		t.Errorf("%s 是演示数据，不能声明观测时间：%v", name, meta.ObservedAt)
	}
	if !meta.IsEstimate {
		t.Errorf("%s 的 isEstimate 必须为 true", name)
	}
	if strings.TrimSpace(meta.Window) == "" || strings.TrimSpace(meta.Retention) == "" {
		t.Errorf("%s 必须写明统计窗口与保留范围：%+v", name, meta)
	}
}

// assertStreamingBlockEvidence 校验单个区块（含未采集区块）的证据与空值语义。
func assertStreamingBlockEvidence(t *testing.T, name string, collected bool, reason string, hasValue bool, meta EvidenceMeta) {
	t.Helper()
	assertDemoStreamingEvidence(t, name, meta)
	if collected && !hasValue {
		t.Errorf("%s 声明 collected=true 但 value 为 nil", name)
	}
	if !collected {
		if hasValue {
			t.Errorf("%s 未采集时 value 必须为 nil", name)
		}
		if strings.TrimSpace(reason) == "" {
			t.Errorf("%s 未采集时必须写明原因", name)
		}
	}
}

func streamingForTest(t *testing.T, state *State, pipelineID string) StreamingCorrectness {
	t.Helper()
	result, err := state.PipelineStreaming(pipelineID)
	if err != nil {
		t.Fatalf("链路 %q 的流处理正确性应存在：%v", pipelineID, err)
	}
	if result.State != DataStateCollected {
		t.Fatalf("链路 %q 应为 collected，得到 %s：%s", pipelineID, result.State, result.Reason)
	}
	return result.Correctness
}

// ---------------------------------------------------------------------------
// 演示数据形态：5 条链路互不相同
// ---------------------------------------------------------------------------

func TestStreamingDemoShapes(t *testing.T) {
	state := NewState()
	if len(state.streaming) != 5 {
		t.Fatalf("应有 5 条链路的流处理演示数据，得到 %d", len(state.streaming))
	}

	orders := streamingForTest(t, state, "pl-orders")
	if orders.OperationalState != StreamingStateHealthy {
		t.Errorf("pl-orders 应为 healthy，得到 %q", orders.OperationalState)
	}
	for name, block := range map[string]struct {
		collected bool
		value     any
	}{
		"consumerLag":    {orders.ConsumerLag.Available(), orders.ConsumerLag.Value},
		"sourceProgress": {orders.SourceProgress.Available(), orders.SourceProgress.Value},
		"watermark":      {orders.Watermark.Available(), orders.Watermark.Value},
		"checkpoints":    {orders.Checkpoints.Available(), orders.Checkpoints.Value},
		"savepoints":     {orders.Savepoints.Available(), orders.Savepoints.Value},
		"backpressure":   {orders.Backpressure.Available(), orders.Backpressure.Value},
		"exactlyOnce":    {orders.ExactlyOnce.Available(), orders.ExactlyOnce.Value},
		"deadLetter":     {orders.DeadLetter.Available(), orders.DeadLetter.Value},
	} {
		if !block.collected || block.value == nil {
			t.Errorf("健康链路 pl-orders 的 %s 区块应为 collected", name)
		}
	}
	if orders.ExactlyOnce.Value.Verdict != ExactlyOnceVerdictVerified {
		t.Errorf("pl-orders 的 exactly-once 判定应为 verified，得到 %q", orders.ExactlyOnce.Value.Verdict)
	}
	if orders.Checkpoints.Value.ConsecutiveFailures != 0 {
		t.Errorf("pl-orders 不应有连续失败，得到 %d", orders.Checkpoints.Value.ConsecutiveFailures)
	}

	events := streamingForTest(t, state, "pl-events")
	if events.OperationalState != StreamingStateLagRising {
		t.Errorf("pl-events 应为 lag-rising，得到 %q", events.OperationalState)
	}
	if !events.ConsumerLag.Available() || events.ConsumerLag.Value.LagTrend != "rising" {
		t.Fatalf("pl-events 必须采集到持续升高的 lag：%+v", events.ConsumerLag.Value)
	}
	if events.ConsumerLag.Value.TotalLag < 1_000_000 {
		t.Errorf("pl-events 的总 lag 应达到百万级，得到 %d", events.ConsumerLag.Value.TotalLag)
	}
	if events.ConsumerLag.Value.TotalLag != 1_842_600 {
		t.Errorf("pl-events 的演示总 lag 与摘要口径不一致：%d", events.ConsumerLag.Value.TotalLag)
	}
	trend := events.ConsumerLag.Value.TrendSamples
	if len(trend) == 0 || trend[len(trend)-1] != events.ConsumerLag.Value.TotalLag {
		t.Errorf("pl-events 的最新 lag 采样必须等于当前总 lag：samples=%v total=%d", trend, events.ConsumerLag.Value.TotalLag)
	}
	if !strings.Contains(events.Summary, "184.3 万") {
		t.Errorf("pl-events 的摘要必须与总 lag 一致：%q", events.Summary)
	}
	if !events.Checkpoints.Available() || events.Checkpoints.Value.ConsecutiveFailures != 3 {
		t.Fatalf("pl-events 应有连续 3 次 checkpoint 失败/超时：%+v", events.Checkpoints.Value)
	}
	if events.ExactlyOnce.Value.Verdict != ExactlyOnceVerdictPartial {
		t.Errorf("pl-events 的 exactly-once 判定应为 partial，得到 %q", events.ExactlyOnce.Value.Verdict)
	}

	inventory := streamingForTest(t, state, "pl-inventory")
	if inventory.OperationalState != StreamingStateWatermarkDelay {
		t.Errorf("pl-inventory 应为 watermark-delay，得到 %q", inventory.OperationalState)
	}
	if !inventory.Watermark.Available() {
		t.Fatal("pl-inventory 必须采集 watermark")
	}
	if inventory.Watermark.Value.EventTimeLagSeconds < 1800 || inventory.Watermark.Value.LateRecords < 10_000 {
		t.Errorf("pl-inventory 应有大 watermark 延迟与 late data：%+v", inventory.Watermark.Value)
	}
	if inventory.Watermark.Value.LastThresholdExceededAt == nil {
		t.Error("pl-inventory 必须记录最近一次超过允许延迟的时间")
	}
	if inventory.ExactlyOnce.Value.Verdict != ExactlyOnceVerdictConfiguredOnly {
		t.Errorf("pl-inventory 的 exactly-once 判定应为 configured-only，得到 %q", inventory.ExactlyOnce.Value.Verdict)
	}

	payment := streamingForTest(t, state, "pl-payment")
	if payment.OperationalState != StreamingStateBackpressure {
		t.Errorf("pl-payment 应为 backpressure，得到 %q", payment.OperationalState)
	}
	if !payment.Backpressure.Available() || payment.Backpressure.Value.Level != BackpressureLevelCritical {
		t.Fatalf("pl-payment 应有严重反压：%+v", payment.Backpressure.Value)
	}
	if payment.Backpressure.Value.SkewRatio <= 2 {
		t.Errorf("pl-payment 的 subtask 倾斜比应大于 2，得到 %v", payment.Backpressure.Value.SkewRatio)
	}
	if payment.ExactlyOnce.Value.Verdict != ExactlyOnceVerdictUnverified {
		t.Errorf("pl-payment 的 exactly-once 判定应为 unverified，得到 %q", payment.ExactlyOnce.Value.Verdict)
	}
	if !payment.Savepoints.Available() || payment.Savepoints.Value.LastDrill == nil || payment.Savepoints.Value.LastDrill.Result != RestoreDrillFailed {
		t.Errorf("pl-payment 的最近恢复演练应为失败：%+v", payment.Savepoints.Value)
	}

	archive := streamingForTest(t, state, "pl-archive")
	if archive.OperationalState != StreamingStatePaused {
		t.Errorf("pl-archive 应为 paused，得到 %q", archive.OperationalState)
	}
	if archive.PipelineStatus != "paused" {
		t.Errorf("pl-archive 的 pipelineStatus 应为 paused，得到 %q", archive.PipelineStatus)
	}
	missing := 0
	for name, block := range map[string]struct {
		collected bool
		reason    string
	}{
		"consumerLag":    {archive.ConsumerLag.Collected, archive.ConsumerLag.Reason},
		"sourceProgress": {archive.SourceProgress.Collected, archive.SourceProgress.Reason},
		"watermark":      {archive.Watermark.Collected, archive.Watermark.Reason},
		"checkpoints":    {archive.Checkpoints.Collected, archive.Checkpoints.Reason},
		"backpressure":   {archive.Backpressure.Collected, archive.Backpressure.Reason},
		"exactlyOnce":    {archive.ExactlyOnce.Collected, archive.ExactlyOnce.Reason},
	} {
		if block.collected {
			t.Errorf("paused 链路的 %s 区块不应被标记为 collected", name)
			continue
		}
		missing++
		if !strings.Contains(block.reason, "暂停") {
			t.Errorf("paused 链路 %s 区块的原因必须说明暂停：%q", name, block.reason)
		}
	}
	if missing < 6 {
		t.Fatalf("paused 链路应至少有 6 个区块未采集，得到 %d", missing)
	}
	if !archive.Savepoints.Available() || !archive.DeadLetter.Available() {
		t.Error("paused 链路仍应保留可恢复点与 DLQ 存量证据")
	}
	if !strings.Contains(archive.Summary, "已暂停") {
		t.Errorf("paused 链路的摘要必须说明已暂停：%q", archive.Summary)
	}
}

// ---------------------------------------------------------------------------
// lag 聚合与最大分区
// ---------------------------------------------------------------------------

func TestConsumerLagAggregation(t *testing.T) {
	state := NewState()
	for pipelineID, demo := range state.streaming {
		if !demo.ConsumerLag.Available() {
			continue
		}
		lag := demo.ConsumerLag.Value
		if len(lag.Partitions) == 0 {
			t.Errorf("%s 采集到 lag 但没有分区行：%+v", pipelineID, lag)
			continue
		}
		var total int64
		maxLag := int64(-1)
		maxRows := 0
		maxPartitionID := -1
		for index, partition := range lag.Partitions {
			if partition.Offset < partition.CommittedOffset {
				t.Errorf("%s 分区 %d 的 offset 小于 committed offset", pipelineID, partition.PartitionID)
			}
			if partition.Lag != partition.Offset-partition.CommittedOffset {
				t.Errorf("%s 分区 %d 的 lag 与 offset 差值不一致：%+v", pipelineID, partition.PartitionID, partition)
			}
			total += partition.Lag
			if partition.IsMaxLag {
				maxRows++
				maxPartitionID = partition.PartitionID
			}
			if partition.Lag > maxLag {
				maxLag = partition.Lag
			}
			if index > 0 && lag.Partitions[index-1].PartitionID >= partition.PartitionID {
				t.Errorf("%s 的分区必须按 ID 升序排列：%+v", pipelineID, lag.Partitions)
			}
		}
		if lag.TotalLag != total {
			t.Errorf("%s 的 TotalLag=%d 与分区求和 %d 不一致", pipelineID, lag.TotalLag, total)
		}
		if lag.MaxLag != maxLag {
			t.Errorf("%s 的 MaxLag=%d 与分区最大值 %d 不一致", pipelineID, lag.MaxLag, maxLag)
		}
		if maxRows != 1 {
			t.Errorf("%s 必须且只能有一个最大 lag 分区，得到 %d", pipelineID, maxRows)
		}
		if lag.MaxLagPartitionID == nil || *lag.MaxLagPartitionID != maxPartitionID {
			t.Errorf("%s 的最大 lag 分区标记与 MaxLagPartitionID 不一致：%+v", pipelineID, lag)
		}
		if lag.LagTrend == "" {
			t.Errorf("%s 必须记录 lag 趋势", pipelineID)
		}
		if lag.CollectedAt != nil {
			t.Errorf("%s 是演示数据，采集时间必须为空：%v", pipelineID, lag.CollectedAt)
		}
		if !strings.Contains(lag.SourceLabel, "未调用 Kafka AdminClient") {
			t.Errorf("%s 的数据源标签必须说明没有调用 Kafka API：%q", pipelineID, lag.SourceLabel)
		}
	}
}

// ---------------------------------------------------------------------------
// CDC 位点与 lag 分区的内部一致性
// ---------------------------------------------------------------------------

func TestSourceProgressMatchesLagPartitions(t *testing.T) {
	state := NewState()
	for _, pipelineID := range []string{"pl-events", "pl-payment"} {
		correctness := streamingForTest(t, state, pipelineID)
		if !correctness.SourceProgress.Available() || !correctness.ConsumerLag.Available() {
			t.Fatalf("%s 必须同时采集位点与分区 lag", pipelineID)
		}
		source := correctness.SourceProgress.Value
		if source.SourceType != SourcePositionKafkaOffset {
			t.Fatalf("%s 的源位点类型应为 kafka-offset，得到 %q", pipelineID, source.SourceType)
		}
		var matched bool
		for _, partition := range correctness.ConsumerLag.Value.Partitions {
			if partition.PartitionID != source.Partition {
				continue
			}
			matched = true
			if source.SourceOffset != partition.Offset {
				t.Errorf("%s 的 sourceOffset=%d 必须等于分区 %d 的 offset=%d", pipelineID, source.SourceOffset, partition.PartitionID, partition.Offset)
			}
			if source.ConsumedOffset != partition.CommittedOffset {
				t.Errorf("%s 的 consumedOffset=%d 必须等于分区 %d 的 committedOffset=%d", pipelineID, source.ConsumedOffset, partition.PartitionID, partition.CommittedOffset)
			}
		}
		if !matched {
			t.Errorf("%s 的位点分区 %d 不在 lag 分区列表中", pipelineID, source.Partition)
		}
		if source.LagSeconds <= 0 {
			t.Errorf("%s 的位点延迟必须为正数：%d", pipelineID, source.LagSeconds)
		}
		if !strings.Contains(source.CurrentPosition, "offset") || !strings.Contains(source.PositionSource, "未") {
			t.Errorf("%s 的位点文案必须可读且说明未读取运行时：%+v", pipelineID, source)
		}
	}

	orders := streamingForTest(t, state, "pl-orders").SourceProgress.Value
	if orders.SourceType != SourcePositionPostgresWAL || orders.LSN == "" || orders.ConsumedLSN == "" {
		t.Errorf("pl-orders 必须给出 PostgreSQL WAL 的 LSN 位点：%+v", orders)
	}
	inventory := streamingForTest(t, state, "pl-inventory").SourceProgress.Value
	if inventory.SourceType != SourcePositionMySQLBinlog || inventory.BinlogFile == "" || inventory.BinlogPosition <= 0 ||
		inventory.ConsumedBinlogFile == "" || inventory.ConsumedBinlogPosition <= 0 {
		t.Errorf("pl-inventory 必须给出 MySQL binlog file + position：%+v", inventory)
	}
}

// ---------------------------------------------------------------------------
// checkpoint 连续失败与超时归类
// ---------------------------------------------------------------------------

func TestCheckpointHistoryStreaksAndTimeouts(t *testing.T) {
	events := streamingForTest(t, NewState(), "pl-events")
	history := events.Checkpoints.Value
	if history.ConsecutiveFailures != 3 {
		t.Fatalf("pl-events 的连续失败应为 3，得到 %d", history.ConsecutiveFailures)
	}
	if history.TimeoutCount != 2 || history.FailedCount != 1 || history.AbortedCount != 1 {
		t.Fatalf("pl-events 的失败归类不正确：timeout=%d failed=%d aborted=%d", history.TimeoutCount, history.FailedCount, history.AbortedCount)
	}
	if history.LatestCheckpointID != "cp-events-128" {
		t.Errorf("最新 checkpoint 应为 cp-events-128，得到 %q", history.LatestCheckpointID)
	}
	if !strings.Contains(history.LastFailureReason, "超时") {
		t.Errorf("最近失败原因应说明超时：%q", history.LastFailureReason)
	}
	inProgress := 0
	for _, entry := range history.Checkpoints {
		if entry.Status == CheckpointStatusInProgress {
			inProgress++
			if entry.ConsecutiveFailures != 3 {
				t.Errorf("进行中的 checkpoint 应保留之前的连续失败计数 3，得到 %d", entry.ConsecutiveFailures)
			}
		}
		if entry.Status.Faulted() && strings.TrimSpace(entry.FailureReason) == "" {
			t.Errorf("失败/超时/放弃的 checkpoint 必须写明原因：%+v", entry)
		}
		if entry.Status.Valid() == false {
			t.Errorf("checkpoint 状态必须是受支持枚举：%q", entry.Status)
		}
	}
	if inProgress != 1 {
		t.Errorf("pl-events 应恰有 1 个进行中的 checkpoint，得到 %d", inProgress)
	}
	if len(history.StateSizeTrend.Samples) < 3 {
		t.Fatalf("pl-events 的 state 增长序列应至少 3 个采样，得到 %d", len(history.StateSizeTrend.Samples))
	}
	if history.StateSizeTrend.SampleIntervalSeconds <= 0 || strings.TrimSpace(history.StateSizeTrend.Window) == "" {
		t.Errorf("state 增长序列必须写明窗口与采样间隔：%+v", history.StateSizeTrend)
	}
	first := history.StateSizeTrend.Samples[0]
	last := history.StateSizeTrend.Samples[len(history.StateSizeTrend.Samples)-1]
	if last.SizeBytes <= first.SizeBytes {
		t.Errorf("pl-events 的 state 应呈增长趋势：first=%d last=%d", first.SizeBytes, last.SizeBytes)
	}
	assertDemoStreamingEvidence(t, "checkpoints.trend", history.StateSizeTrend.Evidence)

	orders := streamingForTest(t, NewState(), "pl-orders")
	if orders.Checkpoints.Value.ConsecutiveFailures != 0 {
		t.Errorf("pl-orders 的连续失败必须为 0，得到 %d", orders.Checkpoints.Value.ConsecutiveFailures)
	}
}

// ---------------------------------------------------------------------------
// exactly-once 覆盖判定：四态
// ---------------------------------------------------------------------------

func TestExactlyOnceVerdicts(t *testing.T) {
	cases := []struct {
		name     string
		segments []ExactlyOnceSegment
		want     ExactlyOnceVerdict
	}{
		{
			name: "全部段已验证",
			segments: []ExactlyOnceSegment{
				{Stage: ExactlyOnceStageSource, ConfigIntent: "offset 提交", Verified: true},
				{Stage: ExactlyOnceStageOperator, ConfigIntent: "checkpoint", Verified: true},
				{Stage: ExactlyOnceStageSink, ConfigIntent: "两阶段提交", Verified: true},
			},
			want: ExactlyOnceVerdictVerified,
		},
		{
			name: "部分段已验证",
			segments: []ExactlyOnceSegment{
				{Stage: ExactlyOnceStageSource, ConfigIntent: "offset 提交", Verified: true},
				{Stage: ExactlyOnceStageOperator, ConfigIntent: "checkpoint"},
				{Stage: ExactlyOnceStageSink, ConfigIntent: "两阶段提交"},
			},
			want: ExactlyOnceVerdictPartial,
		},
		{
			name: "全部段仅配置",
			segments: []ExactlyOnceSegment{
				{Stage: ExactlyOnceStageSource, ConfigIntent: "offset 提交"},
				{Stage: ExactlyOnceStageOperator, ConfigIntent: "checkpoint"},
				{Stage: ExactlyOnceStageSink, ConfigIntent: "两阶段提交"},
			},
			want: ExactlyOnceVerdictConfiguredOnly,
		},
		{
			name: "存在无配置意图的段",
			segments: []ExactlyOnceSegment{
				{Stage: ExactlyOnceStageSource, ConfigIntent: "offset 提交"},
				{Stage: ExactlyOnceStageOperator},
				{Stage: ExactlyOnceStageSink, ConfigIntent: "两阶段提交"},
			},
			want: ExactlyOnceVerdictUnverified,
		},
		{
			name:     "没有链路段",
			segments: nil,
			want:     ExactlyOnceVerdictUnverified,
		},
	}
	for _, test := range cases {
		if got := resolveExactlyOnceVerdict(test.segments); got != test.want {
			t.Errorf("%s：期望 %q，得到 %q", test.name, test.want, got)
		}
		if !test.want.Valid() {
			t.Errorf("%s：判定 %q 必须是受支持枚举", test.name, test.want)
		}
	}

	state := NewState()
	wantByPipeline := map[string]ExactlyOnceVerdict{
		"pl-orders":    ExactlyOnceVerdictVerified,
		"pl-events":    ExactlyOnceVerdictPartial,
		"pl-inventory": ExactlyOnceVerdictConfiguredOnly,
		"pl-payment":   ExactlyOnceVerdictUnverified,
	}
	for pipelineID, want := range wantByPipeline {
		coverage := streamingForTest(t, state, pipelineID).ExactlyOnce
		if !coverage.Available() {
			t.Fatalf("%s 必须采集 exactly-once 覆盖", pipelineID)
		}
		if coverage.Value.Verdict != want {
			t.Errorf("%s 的 exactly-once 判定应为 %q，得到 %q", pipelineID, want, coverage.Value.Verdict)
		}
		configured := 0
		verified := 0
		for _, segment := range coverage.Value.Segments {
			if strings.TrimSpace(segment.ConfigIntent) != "" {
				configured++
			}
			if segment.Verified {
				verified++
				if strings.TrimSpace(segment.VerificationMethod) == "" || segment.LastVerifiedAt == nil {
					t.Errorf("%s 的已验证段必须写明验证方式与最近验证时间：%+v", pipelineID, segment)
				}
			} else if segment.LastVerifiedAt != nil {
				t.Errorf("%s 的未验证段不能带最近验证时间：%+v", pipelineID, segment)
			}
			if strings.TrimSpace(segment.ConfigSource) == "" {
				t.Errorf("%s 的链路段必须说明配置来源：%+v", pipelineID, segment)
			}
		}
		if coverage.Value.ConfigIntentCount != configured || coverage.Value.VerifiedSegmentCount != verified {
			t.Errorf("%s 的覆盖计数与链路段不一致：%+v", pipelineID, coverage.Value)
		}
		if !strings.Contains(coverage.Value.Note, "配置") && !strings.Contains(coverage.Value.Note, "验证") {
			t.Errorf("%s 的覆盖说明必须解释配置与验证的关系：%q", pipelineID, coverage.Value.Note)
		}
	}
}

// ---------------------------------------------------------------------------
// DLQ 计数与脱敏
// ---------------------------------------------------------------------------

func TestDeadLetterCountsAndMasking(t *testing.T) {
	state := NewState()
	events := streamingForTest(t, state, "pl-events")
	if !events.DeadLetter.Available() {
		t.Fatal("pl-events 必须采集 DLQ")
	}
	deadLetter := events.DeadLetter.Value
	if deadLetter.Topic != "events-dlq" {
		t.Errorf("pl-events 的 DLQ 主题不正确：%q", deadLetter.Topic)
	}
	if deadLetter.RecordCount != 1_284 || deadLetter.SchemaIncompatibleCount != 312 {
		t.Errorf("pl-events 的 DLQ 计数不正确：record=%d schemaIncompatible=%d", deadLetter.RecordCount, deadLetter.SchemaIncompatibleCount)
	}
	if deadLetter.SchemaIncompatibleCount > deadLetter.RecordCount {
		t.Error("Schema 不兼容记录数不能大于 DLQ 记录总数")
	}
	if len(deadLetter.Samples) == 0 || int64(len(deadLetter.Samples)) > deadLetter.RecordCount {
		t.Fatalf("毒消息样例数量必须大于 0 且不超过记录总数：%+v", deadLetter.Samples)
	}
	for _, sample := range deadLetter.Samples {
		if !sample.MaskApplied {
			t.Errorf("毒消息样例必须标记已脱敏：%+v", sample)
		}
		if len(sample.MaskedFields) == 0 {
			t.Errorf("毒消息样例必须列出脱敏字段：%+v", sample)
		}
		if !strings.Contains(sample.MaskedMessage, "****") {
			t.Errorf("毒消息样例必须包含脱敏标记：%q", sample.MaskedMessage)
		}
		if strings.TrimSpace(sample.FailureKind) == "" {
			t.Errorf("毒消息样例必须说明失败类型：%+v", sample)
		}
	}
	if len(deadLetter.HandlingSuggestions) == 0 {
		t.Fatal("DLQ 必须给出处理建议")
	}
	joined := strings.Join(deadLetter.HandlingSuggestions, " ")
	if !strings.Contains(joined, "仅建议") && !strings.Contains(joined, "未执行") {
		t.Errorf("DLQ 处理建议必须声明只是建议、未执行：%q", joined)
	}
	if deadLetter.LastRecordAt == nil {
		t.Error("pl-events 的 DLQ 必须记录最近记录时间")
	}
	assertDemoStreamingEvidence(t, "deadLetter", deadLetter.Evidence)
}

// ---------------------------------------------------------------------------
// 重放影响聚合
// ---------------------------------------------------------------------------

func TestReplayImpactAggregation(t *testing.T) {
	state := NewState()

	result, err := state.PipelineReplayImpact("pl-orders", ReplayQuery{Source: ReplaySourceSavepoint})
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DataStateCollected {
		t.Fatalf("pl-orders 的重放影响应为 collected：%+v", result)
	}
	impact := result.Impact
	if !impact.RequiresApproval {
		t.Error("重放影响必须 requiresApproval=true")
	}
	if impact.Executed {
		t.Error("重放影响必须 executed=false")
	}
	if impact.CheckpointID != "sp-orders-20261203-1700" {
		t.Errorf("默认应分析最近一个 savepoint，得到 %q", impact.CheckpointID)
	}
	if impact.AffectedPartitionCount != 8 || len(impact.AffectedPartitions) != 8 {
		t.Errorf("从 savepoint 重放应影响全部 8 个分区：%+v", impact.AffectedPartitions)
	}
	if impact.DuplicateWriteRisk != DuplicateWriteRiskLow {
		t.Errorf("已验证 exactly-once 的链路重复写入风险应为 low，得到 %q", impact.DuplicateWriteRisk)
	}
	if !strings.Contains(impact.ImpactNote, "全部分区") {
		t.Errorf("savepoint 重放的影响说明必须解释分区范围：%q", impact.ImpactNote)
	}
	if !impact.ImpactEvaluated || impact.DownstreamAssetCount <= 0 {
		t.Errorf("重放影响必须复用血缘下游分析：%+v", impact)
	}
	if impact.EstimatedRows <= 0 {
		t.Errorf("重放影响必须给出基于运行历史的行数上界：%d", impact.EstimatedRows)
	}
	if impact.OutputSnapshot == "" {
		t.Error("重放影响必须展示当前输出快照")
	}
	assertDemoStreamingEvidence(t, "replay.impact", impact.Evidence)

	offsetResult, err := state.PipelineReplayImpact("pl-events", ReplayQuery{Source: ReplaySourceOffset, Offset: int64Ptr(9_356_100)})
	if err != nil {
		t.Fatal(err)
	}
	offsetImpact := offsetResult.Impact
	if offsetImpact.PartitionID == nil || *offsetImpact.PartitionID != 7 {
		t.Errorf("offset 9,356,100 应落在 events_raw-7：%+v", offsetImpact)
	}
	if len(offsetImpact.AffectedPartitions) != 1 || offsetImpact.AffectedPartitions[0] != "events_raw-7" {
		t.Errorf("offset 重放应只影响所在分区：%+v", offsetImpact.AffectedPartitions)
	}
	if offsetImpact.DuplicateWriteRisk != DuplicateWriteRiskMedium {
		t.Errorf("部分验证链路的重复写入风险应为 medium，得到 %q", offsetImpact.DuplicateWriteRisk)
	}
	if !strings.Contains(offsetImpact.Target, "offset") || !strings.Contains(offsetImpact.Target, "events_raw-7") {
		t.Errorf("offset 重放目标必须可读：%q", offsetImpact.Target)
	}

	if _, err := state.PipelineReplayImpact("pl-orders", ReplayQuery{Source: ReplaySourceOffset, Offset: int64Ptr(9_999_999_999)}); !errors.Is(err, ErrReplayRequestInvalid) {
		t.Fatalf("超出位点范围的 offset 应返回 ErrReplayRequestInvalid，得到 %v", err)
	}
	if _, err := state.PipelineReplayImpact("pl-orders", ReplayQuery{Source: ReplaySourceSavepoint, CheckpointID: "sp-missing"}); !errors.Is(err, ErrReplayTargetUnknown) {
		t.Fatalf("未知 savepoint 应返回 ErrReplayTargetUnknown，得到 %v", err)
	}

	archiveResult, err := state.PipelineReplayImpact("pl-archive", ReplayQuery{Source: ReplaySourceSavepoint})
	if err != nil {
		t.Fatalf("paused 链路的 savepoint 仍应可分析：%v", err)
	}
	if archiveResult.Impact.AffectedPartitionCount != 0 {
		t.Errorf("paused 链路的分区未采集，受影响分区应为空而不是编造：%+v", archiveResult.Impact)
	}
	if archiveResult.Impact.DuplicateWriteRisk != DuplicateWriteRiskUnknown {
		t.Errorf("paused 链路缺少 exactly-once 证据时风险应为 unknown，得到 %q", archiveResult.Impact.DuplicateWriteRisk)
	}
	if !strings.Contains(archiveResult.Impact.ImpactNote, "未采集") {
		t.Errorf("paused 链路必须说明分区未采集：%q", archiveResult.Impact.ImpactNote)
	}
	if _, err := state.PipelineReplayImpact("pl-archive", ReplayQuery{Source: ReplaySourceOffset, Offset: int64Ptr(1)}); !errors.Is(err, ErrReplayTargetUnknown) {
		t.Fatalf("paused 链路未采集分区位点时必须拒绝 offset 重放分析，得到 %v", err)
	}

	if _, err := state.PipelineReplayImpact("missing", ReplayQuery{Source: ReplaySourceSavepoint}); !errors.Is(err, ErrStreamingPipelineUnknown) {
		t.Fatalf("未知链路应返回 ErrStreamingPipelineUnknown，得到 %v", err)
	}

	snapshot, err := state.CreatePipeline(PipelineDraft{Name: "无流处理数据链路", Source: "Kafka", Target: "Iceberg", Parallelism: 2, Checkpoint: "10s"})
	if err != nil {
		t.Fatal(err)
	}
	emptyResult, err := state.PipelineReplayImpact(snapshot.Pipelines[0].ID, ReplayQuery{Source: ReplaySourceSavepoint})
	if err != nil {
		t.Fatalf("已存在但未采集的链路不应报错：%v", err)
	}
	if emptyResult.State != DataStateNotCollected || !strings.Contains(emptyResult.Reason, "尚未采集") {
		t.Fatalf("已存在但未采集的链路必须是 not-collected：%+v", emptyResult)
	}
}

func int64Ptr(value int64) *int64 {
	return &value
}

// ---------------------------------------------------------------------------
// 重放申请：校验与“永不执行”
// ---------------------------------------------------------------------------

func TestReplayRequestValidationAndNeverExecuted(t *testing.T) {
	state := NewState()

	request, err := state.CreateReplayRequest("pl-orders", ReplayRequestInput{
		Source: ReplaySourceSavepoint,
		Reason: "发布回滚后需要从最近可恢复点重放，先登记审批",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !request.RequiresApproval || request.Executed || request.State != ReplayRequestStatePending {
		t.Fatalf("重放申请必须 requiresApproval=true、executed=false、state=pending：%+v", request)
	}
	if request.CheckpointID != "sp-orders-20261203-1700" {
		t.Errorf("省略 checkpointId 时应默认最近可恢复点，得到 %q", request.CheckpointID)
	}
	if request.Impact.Source != ReplaySourceSavepoint || request.Impact.RequiresApproval != true || request.Impact.Executed {
		t.Errorf("申请内的影响必须与申请一致且未执行：%+v", request.Impact)
	}
	if strings.TrimSpace(request.Note) == "" || !strings.Contains(request.Note, "executed=false") {
		t.Errorf("申请必须写明未执行边界：%q", request.Note)
	}

	offsetRequest, err := state.CreateReplayRequest("pl-events", ReplayRequestInput{
		Source: ReplaySourceOffset,
		Offset: int64Ptr(9_356_100),
		Reason: "核对 events_raw-7 的重复写入",
	})
	if err != nil {
		t.Fatal(err)
	}
	if offsetRequest.Offset == nil || *offsetRequest.Offset != 9_356_100 {
		t.Errorf("offset 申请必须记录 offset：%+v", offsetRequest)
	}
	if offsetRequest.Executed {
		t.Error("offset 申请不得被标记为已执行")
	}

	invalid := []struct {
		name  string
		id    string
		input ReplayRequestInput
		want  error
	}{
		{"未知 source", "pl-orders", ReplayRequestInput{Source: "rewind", Reason: "x"}, ErrReplayRequestInvalid},
		{"缺少 reason", "pl-orders", ReplayRequestInput{Source: ReplaySourceSavepoint}, ErrReplayRequestInvalid},
		{"offset 为负", "pl-orders", ReplayRequestInput{Source: ReplaySourceOffset, Offset: int64Ptr(-1), Reason: "x"}, ErrReplayRequestInvalid},
		{"offset 缺失", "pl-orders", ReplayRequestInput{Source: ReplaySourceOffset, Reason: "x"}, ErrReplayRequestInvalid},
		{"offset 携带 checkpointId", "pl-orders", ReplayRequestInput{Source: ReplaySourceOffset, Offset: int64Ptr(100), CheckpointID: "sp-orders-20261203-1700", Reason: "x"}, ErrReplayRequestInvalid},
		{"savepoint 携带 offset", "pl-orders", ReplayRequestInput{Source: ReplaySourceSavepoint, Offset: int64Ptr(100), Reason: "x"}, ErrReplayRequestInvalid},
		{"未知 savepoint", "pl-orders", ReplayRequestInput{Source: ReplaySourceSavepoint, CheckpointID: "sp-missing", Reason: "x"}, ErrReplayTargetUnknown},
	}
	for _, test := range invalid {
		if _, err := state.CreateReplayRequest(test.id, test.input); !errors.Is(err, test.want) {
			t.Errorf("%s：期望 %v，得到 %v", test.name, test.want, err)
		}
	}
	if _, err := state.CreateReplayRequest("missing", ReplayRequestInput{Source: ReplaySourceSavepoint, Reason: "x"}); !errors.Is(err, ErrStreamingPipelineUnknown) {
		t.Fatalf("未知链路应返回 ErrStreamingPipelineUnknown，得到 %v", err)
	}

	if got := len(state.ReplayRequests()); got != 2 {
		t.Fatalf("被拒绝的申请不得写入登记表，当前 %d 条", got)
	}
	for _, stored := range state.ReplayRequests() {
		if stored.Executed || !stored.RequiresApproval || stored.State != ReplayRequestStatePending {
			t.Fatalf("登记表中的申请状态不正确：%+v", stored)
		}
	}

	snapshot, err := state.CreatePipeline(PipelineDraft{Name: "无流处理数据链路", Source: "Kafka", Target: "Iceberg", Parallelism: 2, Checkpoint: "10s"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := state.CreateReplayRequest(snapshot.Pipelines[0].ID, ReplayRequestInput{Source: ReplaySourceSavepoint, Reason: "x"}); !errors.Is(err, ErrReplayRequestInvalid) {
		t.Fatalf("已存在但未采集的链路应拒绝重放申请，得到 %v", err)
	}
}

func TestParseReplayQuery(t *testing.T) {
	cases := []struct {
		name               string
		source, checkpoint string
		offset             string
		wantSource         ReplaySource
		wantCheckpoint     string
		wantOffset         *int64
		wantErr            bool
	}{
		{name: "全部为空默认 savepoint", wantSource: ReplaySourceSavepoint},
		{name: "指定 savepoint", source: "savepoint", checkpoint: "sp-orders-20261203-1700", wantSource: ReplaySourceSavepoint, wantCheckpoint: "sp-orders-20261203-1700"},
		{name: "指定 offset", source: "offset", offset: "8842190", wantSource: ReplaySourceOffset, wantOffset: int64Ptr(8_842_190)},
		{name: "未知 source", source: "rewind", wantErr: true},
		{name: "offset 缺少数值", source: "offset", wantErr: true},
		{name: "offset 非数字", source: "offset", offset: "abc", wantErr: true},
		{name: "offset 为负", source: "offset", offset: "-1", wantErr: true},
		{name: "offset 与 checkpoint 同时出现", source: "offset", offset: "1", checkpoint: "sp-x", wantErr: true},
		{name: "checkpoint 未声明 source", checkpoint: "sp-x", wantErr: true},
		{name: "offset 未声明 source", offset: "1", wantErr: true},
		{name: "savepoint 携带 offset", source: "savepoint", offset: "1", wantErr: true},
	}
	for _, test := range cases {
		query, err := ParseReplayQuery(test.source, test.checkpoint, test.offset)
		if test.wantErr {
			if err == nil {
				t.Errorf("%s：期望错误，得到 %+v", test.name, query)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s：不应报错：%v", test.name, err)
			continue
		}
		if query.Source != test.wantSource {
			t.Errorf("%s：source 期望 %q，得到 %q", test.name, test.wantSource, query.Source)
		}
		if query.CheckpointID != test.wantCheckpoint {
			t.Errorf("%s：checkpointId 期望 %q，得到 %q", test.name, test.wantCheckpoint, query.CheckpointID)
		}
		if test.wantOffset == nil {
			if query.Offset != nil {
				t.Errorf("%s：不应有 offset，得到 %d", test.name, *query.Offset)
			}
		} else if query.Offset == nil || *query.Offset != *test.wantOffset {
			t.Errorf("%s：offset 期望 %d，得到 %+v", test.name, *test.wantOffset, query.Offset)
		}
	}
}

// ---------------------------------------------------------------------------
// HTTP 接口
// ---------------------------------------------------------------------------

func TestStreamingHandlersReturnEnvelopes(t *testing.T) {
	state := NewState()
	server := httptest.NewServer(NewHandler(state, ""))
	defer server.Close()

	status, body := httpGetRunJSON(t, server, "/api/v1/pipelines/pl-events/streaming")
	if status != http.StatusOK {
		t.Fatalf("合法流处理正确性请求应返回 200，得到 %d：%s", status, body)
	}
	var record Record[StreamingCorrectness]
	if err := json.Unmarshal(body, &record); err != nil {
		t.Fatal(err)
	}
	if record.State != DataStateCollected || record.Value == nil {
		t.Fatalf("流处理正确性应为 collected：%s", body)
	}
	if record.ObservedAt != nil {
		t.Fatalf("演示流处理数据不得声明观测时间：%v", record.ObservedAt)
	}
	if record.Value.OperationalState != StreamingStateLagRising {
		t.Errorf("pl-events 的形态应为 lag-rising：%+v", record.Value.OperationalState)
	}
	if !record.Value.ExactlyOnce.Available() || record.Value.ExactlyOnce.Value.Verdict != ExactlyOnceVerdictPartial {
		t.Errorf("pl-events 的 exactly-once 应为部分验证：%+v", record.Value.ExactlyOnce.Value)
	}
	assertDemoStreamingEvidence(t, "record.evidence", record.Evidence)

	status, body = httpGetRunJSON(t, server, "/api/v1/pipelines/missing/streaming")
	if status != http.StatusNotFound {
		t.Fatalf("未知链路的流处理正确性应返回 404，得到 %d：%s", status, body)
	}
	var missingRecord Record[StreamingCorrectness]
	if err := json.Unmarshal(body, &missingRecord); err != nil {
		t.Fatal(err)
	}
	if missingRecord.State != DataStateNotConnected || missingRecord.Value != nil || strings.TrimSpace(missingRecord.Reason) == "" {
		t.Fatalf("未知链路必须是 not-connected 且 value 为 null：%s", body)
	}

	snapshot, err := state.CreatePipeline(PipelineDraft{Name: "空流处理链路", Source: "Kafka", Target: "Iceberg", Parallelism: 2, Checkpoint: "10s"})
	if err != nil {
		t.Fatal(err)
	}
	customID := snapshot.Pipelines[0].ID
	status, body = httpGetRunJSON(t, server, "/api/v1/pipelines/"+customID+"/streaming")
	if status != http.StatusOK {
		t.Fatalf("已存在但未采集的链路应返回 200，得到 %d：%s", status, body)
	}
	var emptyRecord Record[StreamingCorrectness]
	if err := json.Unmarshal(body, &emptyRecord); err != nil {
		t.Fatal(err)
	}
	if emptyRecord.State != DataStateNotCollected || emptyRecord.Value != nil || !strings.Contains(emptyRecord.Reason, "尚未采集") {
		t.Fatalf("无流处理数据必须是 not-collected 且说明原因：%s", body)
	}

	status, body = httpGetRunJSON(t, server, "/api/v1/pipelines/pl-orders/streaming/replay")
	if status != http.StatusOK {
		t.Fatalf("默认重放影响分析应返回 200，得到 %d：%s", status, body)
	}
	var impactRecord Record[ReplayImpact]
	if err := json.Unmarshal(body, &impactRecord); err != nil {
		t.Fatal(err)
	}
	if impactRecord.State != DataStateCollected || impactRecord.Value == nil {
		t.Fatalf("重放影响应为 collected：%s", body)
	}
	if !impactRecord.Value.RequiresApproval || impactRecord.Value.Executed {
		t.Fatalf("重放影响必须 requiresApproval=true、executed=false：%+v", impactRecord.Value)
	}

	for _, path := range []string{
		"/api/v1/pipelines/pl-orders/streaming/replay?source=rewind",
		"/api/v1/pipelines/pl-orders/streaming/replay?source=offset",
		"/api/v1/pipelines/pl-orders/streaming/replay?source=offset&offset=abc",
		"/api/v1/pipelines/pl-orders/streaming/replay?source=offset&offset=999999999999",
		"/api/v1/pipelines/pl-orders/streaming/replay?checkpointId=sp-orders-20261203-1700",
	} {
		status, body := httpGetRunJSON(t, server, path)
		if status != http.StatusBadRequest {
			t.Fatalf("%s 应返回 400，得到 %d：%s", path, status, body)
		}
		var payload map[string]string
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(payload["error"]) == "" {
			t.Fatalf("%s 必须返回可读错误原因：%s", path, body)
		}
	}

	status, body = httpGetRunJSON(t, server, "/api/v1/pipelines/missing/streaming/replay")
	if status != http.StatusNotFound {
		t.Fatalf("未知链路的重放影响应返回 404，得到 %d：%s", status, body)
	}
	var missingImpact Record[ReplayImpact]
	if err := json.Unmarshal(body, &missingImpact); err != nil {
		t.Fatal(err)
	}
	if missingImpact.State != DataStateNotConnected || missingImpact.Value != nil {
		t.Fatalf("未知链路重放影响必须是 not-connected：%s", body)
	}

	response, body := httpPostRunJSON(t, server, "/api/v1/pipelines/pl-events/streaming/replay-requests", `{"source":"offset","offset":9356100,"reason":"核对 events_raw-7 是否重复写入"}`)
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("合法重放申请应返回 201，得到 %d：%s", response.StatusCode, body)
	}
	if got := response.Header.Get("X-LakeView-Execution"); got != "not-executed" {
		t.Errorf("重放申请必须声明未执行，得到 X-LakeView-Execution=%q", got)
	}
	var requestRecord Record[ReplayRequest]
	if err := json.Unmarshal(body, &requestRecord); err != nil {
		t.Fatal(err)
	}
	if requestRecord.State != DataStateCollected || requestRecord.Value == nil {
		t.Fatalf("重放申请登记应返回 collected：%s", body)
	}
	request := requestRecord.Value
	if !request.RequiresApproval || request.Executed || request.State != ReplayRequestStatePending {
		t.Fatalf("重放申请状态不正确：%+v", request)
	}
	if request.Impact.Executed || !request.Impact.RequiresApproval {
		t.Fatalf("重放申请的影响必须未执行：%+v", request.Impact)
	}
	assertDemoStreamingEvidence(t, "replayRequest.evidence", request.Evidence)

	badRequests := []string{
		`{"source":"savepoint"}`,
		`{"source":"rewind","reason":"x"}`,
		`{"source":"offset","reason":"x"}`,
		`{"source":"offset","offset":-5,"reason":"x"}`,
		`{"source":"offset","offset":100,"checkpointId":"sp-orders-20261203-1700","reason":"x"}`,
		`{"source":"savepoint","checkpointId":"sp-missing","reason":"x"}`,
		`{"source":"savepoint","reason":"x","executed":true}`,
	}
	for _, payload := range badRequests {
		response, body := httpPostRunJSON(t, server, "/api/v1/pipelines/pl-orders/streaming/replay-requests", payload)
		if response.StatusCode != http.StatusBadRequest {
			t.Errorf("%s 应返回 400，得到 %d：%s", payload, response.StatusCode, body)
		}
	}
	response, body = httpPostRunJSON(t, server, "/api/v1/pipelines/missing/streaming/replay-requests", `{"source":"savepoint","reason":"x"}`)
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("未知链路的重放申请应返回 404，得到 %d：%s", response.StatusCode, body)
	}
	var missingRequest Record[ReplayRequest]
	if err := json.Unmarshal(body, &missingRequest); err != nil {
		t.Fatal(err)
	}
	if missingRequest.State != DataStateNotConnected || missingRequest.Value != nil {
		t.Fatalf("未知链路重放申请必须是 not-connected：%s", body)
	}
	if got := len(state.ReplayRequests()); got != 1 {
		t.Fatalf("被拒绝的申请不得写入登记表，当前 %d 条", got)
	}
}

// ---------------------------------------------------------------------------
// camelCase 契约与 SSE 隔离
// ---------------------------------------------------------------------------

func TestStreamingJSONUsesCamelCaseContract(t *testing.T) {
	state := NewState()
	correctness := streamingForTest(t, state, "pl-events")
	payload, err := json.Marshal(correctness)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "streaming",
		"pipelineId", "pipelineName", "pipelineStatus", "operationalState", "summary",
		"consumerLag", "sourceProgress", "watermark", "checkpoints", "savepoints",
		"backpressure", "exactlyOnce", "deadLetter", "note", "evidence",
	)
	lagBlock, _ := decoded["consumerLag"].(map[string]any)
	requireJSONKeys(t, lagBlock, "streaming.consumerLag", "collected", "value", "evidence")
	lag, _ := lagBlock["value"].(map[string]any)
	requireJSONKeys(t, lag, "streaming.consumerLag.value",
		"topic", "consumerGroup", "partitions", "totalLag", "maxLagPartitionId", "maxLag",
		"peakLagAt", "collectedAt", "lagTrend", "trendSamples", "sourceLabel", "note", "evidence",
	)
	partitions, _ := lag["partitions"].([]any)
	if len(partitions) == 0 {
		t.Fatal("lag 必须包含分区")
	}
	firstPartition, _ := partitions[0].(map[string]any)
	requireJSONKeys(t, firstPartition, "streaming.consumerLag.value.partitions[]",
		"partitionId", "offset", "committedOffset", "lag", "isMaxLag",
	)
	sourceBlock, _ := decoded["sourceProgress"].(map[string]any)
	source, _ := sourceBlock["value"].(map[string]any)
	requireJSONKeys(t, source, "streaming.sourceProgress.value",
		"sourceType", "sourceName", "partition", "sourceOffset", "consumedOffset", "lagSeconds",
		"currentPosition", "consumedPosition", "positionSource", "note", "evidence",
	)
	watermarkBlock, _ := decoded["watermark"].(map[string]any)
	watermark, _ := watermarkBlock["value"].(map[string]any)
	requireJSONKeys(t, watermark, "streaming.watermark.value",
		"currentWatermark", "eventTimeLagSeconds", "outOfOrderRecords", "lateRecords",
		"allowedLatenessSeconds", "allowedLatenessSource", "observationWindow", "note", "evidence",
	)
	checkpointBlock, _ := decoded["checkpoints"].(map[string]any)
	checkpoints, _ := checkpointBlock["value"].(map[string]any)
	requireJSONKeys(t, checkpoints, "streaming.checkpoints.value",
		"checkpoints", "latestCheckpointId", "consecutiveFailures", "failedCount", "timeoutCount",
		"abortedCount", "lastFailureReason", "stateBackend", "stateSizeTrend", "note", "evidence",
	)
	checkpointRows, _ := checkpoints["checkpoints"].([]any)
	if len(checkpointRows) == 0 {
		t.Fatal("checkpoint 历史必须包含记录")
	}
	firstCheckpoint, _ := checkpointRows[0].(map[string]any)
	requireJSONKeys(t, firstCheckpoint, "streaming.checkpoints.value.checkpoints[]",
		"checkpointId", "triggeredAt", "durationMs", "sizeBytes", "status", "consecutiveFailures",
	)
	if !strings.Contains(string(payload), `"failureReason"`) {
		t.Fatal("失败/超时的 checkpoint 必须输出 failureReason")
	}
	trend, _ := checkpoints["stateSizeTrend"].(map[string]any)
	requireJSONKeys(t, trend, "streaming.checkpoints.value.stateSizeTrend",
		"window", "sampleIntervalSeconds", "samples", "note", "evidence",
	)
	backpressureBlock, _ := decoded["backpressure"].(map[string]any)
	backpressure, _ := backpressureBlock["value"].(map[string]any)
	requireJSONKeys(t, backpressure, "streaming.backpressure.value",
		"level", "busyPercent", "idlePercent", "subtasks", "busiestSubtask", "idlestSubtask",
		"skewRatio", "window", "note", "evidence",
	)
	eoBlock, _ := decoded["exactlyOnce"].(map[string]any)
	eo, _ := eoBlock["value"].(map[string]any)
	requireJSONKeys(t, eo, "streaming.exactlyOnce.value",
		"segments", "verdict", "configIntentCount", "verifiedSegmentCount", "note", "evidence",
	)
	segments, _ := eo["segments"].([]any)
	if len(segments) != 3 {
		t.Fatalf("exactly-once 覆盖应包含 source / operator / sink 三段，得到 %d", len(segments))
	}
	firstSegment, _ := segments[0].(map[string]any)
	requireJSONKeys(t, firstSegment, "streaming.exactlyOnce.value.segments[]",
		"stage", "name", "configIntent", "configSource", "verified", "verificationMethod", "verificationNote",
	)
	deadLetterBlock, _ := decoded["deadLetter"].(map[string]any)
	deadLetter, _ := deadLetterBlock["value"].(map[string]any)
	requireJSONKeys(t, deadLetter, "streaming.deadLetter.value",
		"topic", "recordCount", "schemaIncompatibleCount", "lastRecordAt", "samples",
		"handlingSuggestions", "note", "evidence",
	)
	firstSample, _ := deadLetter["samples"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstSample, "streaming.deadLetter.value.samples[]",
		"sampleId", "failureKind", "recordedAt", "maskedMessage", "maskedFields", "maskApplied",
	)
	assertNoSnakeCaseKeys(t, decoded, "streaming")

	impact := mustReplayImpact(t, state, "pl-orders", ReplayQuery{Source: ReplaySourceSavepoint})
	impactPayload, err := json.Marshal(impact)
	if err != nil {
		t.Fatal(err)
	}
	var impactDecoded map[string]any
	if err := json.Unmarshal(impactPayload, &impactDecoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, impactDecoded, "replayImpact",
		"pipelineId", "source", "target", "checkpointId", "affectedPartitions", "affectedPartitionCount",
		"duplicateWriteRisk", "duplicateWriteNote", "outputSnapshot", "outputSnapshotNote",
		"downstreamAssetCount", "downstreamAssets", "maskedDownstreamCount", "impactEvaluated",
		"impactNote", "estimatedRows", "estimateNote", "requiresApproval", "executed", "note", "evidence",
	)
	assertNoSnakeCaseKeys(t, impactDecoded, "replayImpact")

	request, err := state.CreateReplayRequest("pl-orders", ReplayRequestInput{Source: ReplaySourceSavepoint, Reason: "契约测试"})
	if err != nil {
		t.Fatal(err)
	}
	requestPayload, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	var requestDecoded map[string]any
	if err := json.Unmarshal(requestPayload, &requestDecoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, requestDecoded, "replayRequest",
		"requestId", "pipelineId", "source", "reason", "requestedAt",
		"requiresApproval", "executed", "state", "impact", "note", "evidence",
	)
	assertNoSnakeCaseKeys(t, requestDecoded, "replayRequest")
}

func mustReplayImpact(t *testing.T, state *State, pipelineID string, query ReplayQuery) ReplayImpact {
	t.Helper()
	result, err := state.PipelineReplayImpact(pipelineID, query)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DataStateCollected {
		t.Fatalf("%s 的重放影响应为 collected：%+v", pipelineID, result)
	}
	return result.Impact
}

func TestStreamingStayOutOfRealtimeSnapshot(t *testing.T) {
	payload, err := json.Marshal(NewState().Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, leaked := range []string{
		`"consumerLag"`, `"committedOffset"`, `"maxLagPartitionId"`, `"sourceProgress"`, `"binlogPosition"`,
		`"watermark"`, `"lateRecords"`, `"checkpoints"`, `"savepoints"`, `"savepointId"`,
		`"backpressure"`, `"skewRatio"`, `"exactlyOnce"`, `"replayRequests"`, `"replayRequestId"`,
		`"deadLetter"`, `"maskedMessage"`, `"requiresApproval"`, `"lagSeconds"`,
	} {
		if strings.Contains(text, leaked) {
			t.Fatalf("2 秒 SSE 快照不应携带流处理域字段 %s：%s", leaked, text)
		}
	}
}

// ---------------------------------------------------------------------------
// 证据一致性
// ---------------------------------------------------------------------------

func TestStreamingEvidenceStaysDemo(t *testing.T) {
	state := NewState()
	for pipelineID, demo := range state.streaming {
		assertDemoStreamingEvidence(t, pipelineID+".record", demo.Evidence)
		assertStreamingBlockEvidence(t, pipelineID+".consumerLag", demo.ConsumerLag.Collected, demo.ConsumerLag.Reason, demo.ConsumerLag.Value != nil, demo.ConsumerLag.Evidence)
		assertStreamingBlockEvidence(t, pipelineID+".sourceProgress", demo.SourceProgress.Collected, demo.SourceProgress.Reason, demo.SourceProgress.Value != nil, demo.SourceProgress.Evidence)
		assertStreamingBlockEvidence(t, pipelineID+".watermark", demo.Watermark.Collected, demo.Watermark.Reason, demo.Watermark.Value != nil, demo.Watermark.Evidence)
		assertStreamingBlockEvidence(t, pipelineID+".checkpoints", demo.Checkpoints.Collected, demo.Checkpoints.Reason, demo.Checkpoints.Value != nil, demo.Checkpoints.Evidence)
		assertStreamingBlockEvidence(t, pipelineID+".savepoints", demo.Savepoints.Collected, demo.Savepoints.Reason, demo.Savepoints.Value != nil, demo.Savepoints.Evidence)
		assertStreamingBlockEvidence(t, pipelineID+".backpressure", demo.Backpressure.Collected, demo.Backpressure.Reason, demo.Backpressure.Value != nil, demo.Backpressure.Evidence)
		assertStreamingBlockEvidence(t, pipelineID+".exactlyOnce", demo.ExactlyOnce.Collected, demo.ExactlyOnce.Reason, demo.ExactlyOnce.Value != nil, demo.ExactlyOnce.Evidence)
		assertStreamingBlockEvidence(t, pipelineID+".deadLetter", demo.DeadLetter.Collected, demo.DeadLetter.Reason, demo.DeadLetter.Value != nil, demo.DeadLetter.Evidence)
		if demo.ConsumerLag.Available() {
			assertDemoStreamingEvidence(t, pipelineID+".consumerLag.value", demo.ConsumerLag.Value.Evidence)
		}
		if demo.Checkpoints.Available() {
			assertDemoStreamingEvidence(t, pipelineID+".stateSizeTrend", demo.Checkpoints.Value.StateSizeTrend.Evidence)
			for _, entry := range demo.Checkpoints.Value.Checkpoints {
				if !entry.Status.Valid() {
					t.Errorf("%s 的 checkpoint 状态非法：%q", pipelineID, entry.Status)
				}
			}
		}
		if demo.Savepoints.Available() {
			assertDemoStreamingEvidence(t, pipelineID+".savepoints.value", demo.Savepoints.Value.Evidence)
			if demo.Savepoints.Value.LastDrill != nil && !demo.Savepoints.Value.LastDrill.Result.Valid() {
				t.Errorf("%s 的恢复演练结果非法：%q", pipelineID, demo.Savepoints.Value.LastDrill.Result)
			}
			for _, point := range demo.Savepoints.Value.RestorePoints {
				if strings.TrimSpace(point.SavepointID) == "" || point.SizeBytes <= 0 {
					t.Errorf("%s 的可恢复点必须带 ID 与大小：%+v", pipelineID, point)
				}
			}
		}
		if demo.ExactlyOnce.Available() && !demo.ExactlyOnce.Value.Verdict.Valid() {
			t.Errorf("%s 的 exactly-once 判定非法：%q", pipelineID, demo.ExactlyOnce.Value.Verdict)
		}
		if demo.Backpressure.Available() {
			value := demo.Backpressure.Value
			if !value.Level.Valid() {
				t.Errorf("%s 的反压等级非法：%q", pipelineID, value.Level)
			}
			if value.BusyPercent < 0 || value.BusyPercent > 100 || value.IdlePercent < 0 || value.IdlePercent > 100 {
				t.Errorf("%s 的 busy/idle 占比必须在 0-100：%+v", pipelineID, value)
			}
			if value.BusiestSubtask == nil || value.IdlestSubtask == nil {
				t.Errorf("%s 必须给出最忙/最闲 subtask：%+v", pipelineID, value)
			}
		}
		if demo.DeadLetter.Available() {
			for _, sample := range demo.DeadLetter.Value.Samples {
				if !sample.MaskApplied || len(sample.MaskedFields) == 0 {
					t.Errorf("%s 的毒消息样例必须脱敏并列出脱敏字段：%+v", pipelineID, sample)
				}
			}
		}
		if demo.OperationalState == StreamingStatePaused && demo.ExactlyOnce.Available() {
			t.Errorf("%s 是 paused 链路，exactly-once 区块不应被标记为已采集", pipelineID)
		}
	}

	impact := mustReplayImpact(t, state, "pl-orders", ReplayQuery{Source: ReplaySourceSavepoint})
	assertDemoStreamingEvidence(t, "replayImpact", impact.Evidence)
	request, err := state.CreateReplayRequest("pl-orders", ReplayRequestInput{Source: ReplaySourceSavepoint, Reason: "证据测试"})
	if err != nil {
		t.Fatal(err)
	}
	assertDemoStreamingEvidence(t, "replayRequest", request.Evidence)
	assertDemoStreamingEvidence(t, "replayRequest.impact", request.Impact.Evidence)
}
