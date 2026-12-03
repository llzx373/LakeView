package control

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// 辅助函数
// ---------------------------------------------------------------------------

// warehouseDetailForTest 读取详情并断言已采集。
func warehouseDetailForTest(t *testing.T, state *State, id string) WarehouseDetail {
	t.Helper()
	detail, err := state.WarehouseDetailByID(id)
	if err != nil {
		t.Fatalf("WarehouseDetailByID(%q) 失败：%v", id, err)
	}
	if detail.Warehouse.ID != id {
		t.Fatalf("详情 Warehouse.ID = %q，期望 %q", detail.Warehouse.ID, id)
	}
	return detail
}

// assertDemoWarehouseEvidence 校验单条证据符合步骤 15 的演示口径。
func assertDemoWarehouseEvidence(t *testing.T, name string, meta EvidenceMeta) {
	t.Helper()
	if !meta.Valid() || meta.Origin != OriginDemo {
		t.Errorf("%s 必须是合法的 demo 证据：%+v", name, meta)
	}
	if meta.Source != WarehouseDemoSource {
		t.Errorf("%s 的 source 必须是 %q，得到 %q", name, WarehouseDemoSource, meta.Source)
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

// assertDemoWarehouseEvidenceTree 递归校验载荷中的每一个证据对象。
// 用 JSON 树而不是逐个字段，可以覆盖新增区块而不遗漏。
func assertDemoWarehouseEvidenceTree(t *testing.T, label string, value any) int {
	t.Helper()
	payload, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("%s JSON 序列化失败：%v", label, err)
	}
	var decoded any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("%s JSON 反序列化失败：%v", label, err)
	}
	count := 0
	var walk func(node any, path string)
	walk = func(node any, path string) {
		switch typed := node.(type) {
		case map[string]any:
			if rawOrigin, ok := typed["origin"]; ok {
				count++
				origin, _ := rawOrigin.(string)
				source, _ := typed["source"].(string)
				window, _ := typed["window"].(string)
				retention, _ := typed["retention"].(string)
				isEstimate, _ := typed["isEstimate"].(bool)
				if origin != string(OriginDemo) {
					t.Errorf("%s.origin = %q，演示域必须是 demo", path, origin)
				}
				if source != WarehouseDemoSource {
					t.Errorf("%s.source = %q，期望 %q", path, source, WarehouseDemoSource)
				}
				if typed["observedAt"] != nil {
					t.Errorf("%s 不能声明 observedAt：%v", path, typed["observedAt"])
				}
				if !isEstimate {
					t.Errorf("%s.isEstimate 必须为 true", path)
				}
				if strings.TrimSpace(window) == "" || strings.TrimSpace(retention) == "" {
					t.Errorf("%s 缺少 window / retention：%v", path, typed)
				}
			}
			for key, child := range typed {
				walk(child, path+"."+key)
			}
		case []any:
			for index, child := range typed {
				walk(child, fmt.Sprintf("%s[%d]", path, index))
			}
		}
	}
	walk(decoded, label)
	return count
}

// warehouseBlockStates 列出详情内全部区块的状态（容量区块可能只采集配置口径）。
func warehouseBlockStates(detail WarehouseDetail) map[string]DataState {
	return map[string]DataState{
		"autoScale":       detail.AutoScale.State,
		"slots":           detail.Slots.State,
		"resources":       detail.Resources.State,
		"objectStorage":   detail.ObjectStorage.State,
		"capacity":        detail.Capacity.State,
		"workloadGroups":  detail.WorkloadGroups.State,
		"recommendations": detail.Recommendations.State,
	}
}

// warehouseBlockReasons 列出详情内全部区块的未采集原因。
func warehouseBlockReasons(detail WarehouseDetail) map[string]string {
	return map[string]string{
		"autoScale":       detail.AutoScale.Reason,
		"slots":           detail.Slots.Reason,
		"resources":       detail.Resources.Reason,
		"objectStorage":   detail.ObjectStorage.Reason,
		"workloadGroups":  detail.WorkloadGroups.Reason,
		"recommendations": detail.Recommendations.Reason,
	}
}

func warehouseContains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func warehouseRecommendationTypeSet(items []CapacityRecommendation) map[CapacityRecommendationType]bool {
	set := make(map[CapacityRecommendationType]bool, len(items))
	for _, item := range items {
		set[item.Type] = true
	}
	return set
}

// ---------------------------------------------------------------------------
// 演示数据覆盖与证据
// ---------------------------------------------------------------------------

func TestWarehouseDemoCoverageAndEvidence(t *testing.T) {
	state := NewState()
	collection := state.Warehouses()
	if collection.State != DataStateCollected || len(collection.Items) < 4 {
		t.Fatalf("Warehouse 列表应至少返回 4 个已采集条目：%+v", collection)
	}
	assertDemoWarehouseEvidence(t, "Warehouse 列表证据", collection.Evidence)

	statuses := map[WarehouseStatus]int{}
	healthy := 0
	saturated := 0
	lowUtilization := 0
	suspended := 0
	spillPressure := 0
	overQuota := 0
	for _, summary := range collection.Items {
		statuses[summary.Status]++
		if strings.TrimSpace(summary.TimeBasis) == "" {
			t.Errorf("Warehouse %q 必须写明演示时间轴口径", summary.ID)
		}
		if summary.LastActivityAt == nil {
			t.Errorf("Warehouse %q 必须给出最近活动时间（演示时间轴）", summary.ID)
		}
		detail := warehouseDetailForTest(t, state, summary.ID)
		if detail.Warehouse.Name != summary.Name || detail.Warehouse.Owner != summary.Owner {
			t.Errorf("列表行与详情不一致：%+v vs %+v", summary, detail.Warehouse)
		}
		if count := assertDemoWarehouseEvidenceTree(t, "detail:"+summary.ID, detail); count < 10 {
			t.Errorf("Warehouse %q 的证据对象只有 %d 个，疑似遗漏证据", summary.ID, count)
		}
		if hasOverQuotaGroup(detail.WorkloadGroups.Groups) {
			overQuota++
		}
		if warehouseContains(detail.Resources.Flags, "spill-high") {
			spillPressure++
		}
		switch {
		case summary.Status == WarehouseStatusSuspended:
			suspended++
			notCollected := 0
			for block, blockState := range warehouseBlockStates(detail) {
				if blockState != DataStateNotCollected {
					continue
				}
				notCollected++
				if strings.TrimSpace(warehouseBlockReasons(detail)[block]) == "" {
					t.Errorf("挂起 Warehouse %q 的区块 %q 必须说明未采集原因", summary.ID, block)
				}
			}
			if notCollected < 5 {
				t.Errorf("挂起 Warehouse %q 应至少有 5 个区块 not-collected，得到 %d", summary.ID, notCollected)
			}
			if detail.Capacity.Configured.Value <= 0 {
				t.Errorf("挂起 Warehouse %q 仍应保留配置容量", summary.ID)
			}
			if detail.Capacity.Used != nil || detail.Capacity.Available != nil {
				t.Errorf("挂起 Warehouse %q 不应伪造已用 / 可用容量：%+v", summary.ID, detail.Capacity)
			}
		case summary.QueuedQueries == 0 && cpuUtilizationOf(detail.Resources) <= 0.3 && len(detail.Resources.Flags) == 0:
			healthy++
		case summary.QueuedQueries > 0 && detail.AutoScale.InProgress && len(detail.AutoScale.Events) >= 3:
			saturated++
		}
		if types := warehouseRecommendationTypeSet(detail.Recommendations.Items); types[RecommendationLongTermLowUtilization] {
			lowUtilization++
		}
	}
	if statuses[WarehouseStatusRunning] < 1 || statuses[WarehouseStatusResizing] < 1 || statuses[WarehouseStatusSuspended] < 1 {
		t.Errorf("演示数据应覆盖运行中 / 扩缩容中 / 已挂起三种状态，得到 %+v", statuses)
	}
	if healthy < 1 {
		t.Error("演示数据缺少健康低负载 Warehouse")
	}
	if saturated < 1 {
		t.Error("演示数据缺少持续饱和且排队严重（含扩缩容事件）的 Warehouse")
	}
	if lowUtilization < 1 {
		t.Error("演示数据缺少长期低利用 Warehouse")
	}
	if suspended < 1 {
		t.Error("演示数据缺少已挂起 Warehouse")
	}
	if spillPressure < 1 {
		t.Error("演示数据至少需要一个 Warehouse 出现 Spill 压力")
	}
	if overQuota < 1 {
		t.Error("演示数据至少需要一个超配额的工作负载组")
	}
}

func cpuUtilizationOf(resources ResourceUsage) float64 {
	value, _ := metricUtilization(resources.Metrics, ResourceKindCPU)
	return value
}

func hasOverQuotaGroup(groups []WorkloadGroup) bool {
	for _, group := range groups {
		if group.OverQuota {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Slot 口径
// ---------------------------------------------------------------------------

func TestWarehouseSlotUtilizationAndConsistency(t *testing.T) {
	state := NewState()
	checked := 0
	for _, summary := range state.Warehouses().Items {
		detail := warehouseDetailForTest(t, state, summary.ID)
		slots := detail.Slots
		if slots.State != DataStateCollected {
			continue
		}
		checked++
		if slots.Configured < slots.Allocated || slots.Allocated < slots.Utilized {
			t.Errorf("Warehouse %q 违反 已配置 ≥ 已分配 ≥ 实际利用：%+v", summary.ID, slots)
		}
		if slots.Idle != slots.Configured-slots.Allocated {
			t.Errorf("Warehouse %q 的空闲 slot 应等于 已配置 − 已分配：%+v", summary.ID, slots)
		}
		if slots.Utilized+slots.Idle > slots.Configured {
			t.Errorf("Warehouse %q 的实际利用 + 空闲不能超过已配置：%+v", summary.ID, slots)
		}
		want := round4(float64(slots.Utilized) / float64(slots.Configured))
		if slots.Utilization != want {
			t.Errorf("Warehouse %q 利用率应为 实际利用/已配置 = %.4f，得到 %.4f", summary.ID, want, slots.Utilization)
		}
		if !strings.Contains(slots.UtilizationNote, "实际利用 / 已配置") {
			t.Errorf("Warehouse %q 必须说明利用率公式：%q", summary.ID, slots.UtilizationNote)
		}
		assertDemoWarehouseEvidence(t, "slots:"+summary.ID, slots.Evidence)
	}
	if checked < 3 {
		t.Fatalf("应有至少 3 个 Warehouse 带已采集 Slot 口径，得到 %d", checked)
	}

	clamped := buildSlotState(10, 12, 14)
	if clamped.Configured != 10 || clamped.Allocated != 10 || clamped.Utilized != 10 || clamped.Idle != 0 {
		t.Fatalf("越界输入必须按 实际利用 ≤ 已分配 ≤ 已配置 修正：%+v", clamped)
	}
	if !strings.Contains(clamped.ConsistencyNote, "修正") {
		t.Errorf("被修正的 Slot 必须写明修正说明：%q", clamped.ConsistencyNote)
	}
	zero := buildSlotState(0, 0, 0)
	if zero.Utilization != 0 || !strings.Contains(zero.UtilizationNote, "不可计算") {
		t.Errorf("零配置时利用率必须为 0 且写明不可计算：%+v", zero)
	}
}

// ---------------------------------------------------------------------------
// Auto-scale
// ---------------------------------------------------------------------------

func TestWarehouseAutoScaleEventsSorted(t *testing.T) {
	state := NewState()
	withEvents := 0
	for _, summary := range state.Warehouses().Items {
		detail := warehouseDetailForTest(t, state, summary.ID)
		if detail.AutoScale.State != DataStateCollected {
			continue
		}
		events := detail.AutoScale.Events
		if detail.AutoScale.EventCount != len(events) {
			t.Errorf("Warehouse %q 的 EventCount = %d，实际事件 %d 条", summary.ID, detail.AutoScale.EventCount, len(events))
		}
		if detail.AutoScale.MinClusters > detail.AutoScale.MaxClusters {
			t.Errorf("Warehouse %q 的最小集群数不能大于最大集群数：%+v", summary.ID, detail.AutoScale)
		}
		if detail.AutoScale.CurrentClusters < detail.AutoScale.MinClusters || detail.AutoScale.CurrentClusters > detail.AutoScale.MaxClusters {
			t.Errorf("Warehouse %q 的当前集群数必须落在范围内：%+v", summary.ID, detail.AutoScale)
		}
		if len(events) == 0 {
			continue
		}
		withEvents++
		for index, event := range events {
			if !event.Direction.Valid() {
				t.Errorf("Warehouse %q 的事件方向非法：%q", summary.ID, event.Direction)
			}
			if event.DurationMs <= 0 {
				t.Errorf("Warehouse %q 的扩缩容事件必须写明耗时：%+v", summary.ID, event)
			}
			if event.ClustersFrom <= 0 || event.ClustersTo <= 0 {
				t.Errorf("Warehouse %q 的扩缩容事件必须写明前后集群数：%+v", summary.ID, event)
			}
			if index == 0 {
				continue
			}
			if events[index-1].At.Before(event.At) {
				t.Fatalf("Warehouse %q 的扩缩容事件必须按时间倒序：%s < %s", summary.ID, events[index-1].At, event.At)
			}
		}
		assertDemoWarehouseEvidence(t, "autoScale:"+summary.ID, detail.AutoScale.Evidence)
	}
	if withEvents < 3 {
		t.Fatalf("至少 3 个 Warehouse 应有扩缩容事件，得到 %d", withEvents)
	}
	if detail := warehouseDetailForTest(t, state, "wh-analytics-large"); !detail.AutoScale.InProgress || detail.AutoScale.TargetClusters <= detail.AutoScale.CurrentClusters {
		t.Fatalf("饱和 Warehouse 应在扩缩容中且目标集群数更大：%+v", detail.AutoScale)
	}
}

// ---------------------------------------------------------------------------
// 容量三分
// ---------------------------------------------------------------------------

func TestWarehouseCapacityBreakdownKeepsThreeFigures(t *testing.T) {
	state := NewState()
	collected := 0
	for _, summary := range state.Warehouses().Items {
		detail := warehouseDetailForTest(t, state, summary.ID)
		capacity := detail.Capacity
		if capacity.State != DataStateCollected {
			continue
		}
		collected++
		assertDemoWarehouseEvidence(t, "capacityConfigured:"+summary.ID, capacity.Configured.Evidence)
		if capacity.Used == nil || capacity.Available == nil {
			if summary.Status == WarehouseStatusSuspended {
				continue
			}
			t.Errorf("Warehouse %q 的已用与可用容量应分别给出：%+v", summary.ID, capacity)
			continue
		}
		assertDemoWarehouseEvidence(t, "capacityUsed:"+summary.ID, capacity.Used.Evidence)
		assertDemoWarehouseEvidence(t, "capacityAvailable:"+summary.ID, capacity.Available.Evidence)
		sum := capacity.Used.Value + capacity.Available.Value
		if mathAbs(sum-capacity.Configured.Value) > 0.01 {
			t.Errorf("Warehouse %q 的 已用 + 可用 应等于配置容量：%.2f + %.2f != %.2f", summary.ID, capacity.Used.Value, capacity.Available.Value, capacity.Configured.Value)
		}
		wantUtilization := round4(capacity.Used.Value / capacity.Configured.Value)
		if capacity.Utilization != wantUtilization {
			t.Errorf("Warehouse %q 的容量利用率应为 已用/配置 = %.4f，得到 %.4f", summary.ID, wantUtilization, capacity.Utilization)
		}
		if capacity.Used.Unit != capacity.Configured.Unit || capacity.Available.Unit != capacity.Configured.Unit {
			t.Errorf("Warehouse %q 的三个容量口径必须使用同一单位：%+v", summary.ID, capacity)
		}
	}
	if collected < 4 {
		t.Fatalf("应有至少 4 个 Warehouse 带容量口径，得到 %d", collected)
	}

	// 契约层不得出现“合并后的总量”字段：配置 / 可用 / 已用只能是三个独立字段。
	detail := warehouseDetailForTest(t, state, "wh-analytics-large")
	payload, err := json.Marshal(detail.Capacity)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"total", "totalCapacity", "merged", "mergedCapacity", "capacityTotal"} {
		if _, ok := decoded[forbidden]; ok {
			t.Fatalf("容量载荷不能包含合并字段 %q：%s", forbidden, payload)
		}
	}
	if !strings.Contains(detail.Capacity.SeparationNote, "禁止") {
		t.Errorf("容量三分必须写明禁止合并：%q", detail.Capacity.SeparationNote)
	}

	suspended := warehouseDetailForTest(t, state, "wh-serverless-scan")
	if suspended.Capacity.Used != nil || suspended.Capacity.Available != nil {
		t.Fatalf("挂起 Warehouse 不应给出已用 / 可用容量：%+v", suspended.Capacity)
	}
	if !strings.Contains(suspended.Capacity.Reason, "未采集") {
		t.Errorf("挂起 Warehouse 的容量区块必须说明未采集原因：%q", suspended.Capacity.Reason)
	}
}

func mathAbs(value float64) float64 {
	if value < 0 {
		return -value
	}
	return value
}

// ---------------------------------------------------------------------------
// 资源联合分析与对象存储
// ---------------------------------------------------------------------------

func TestWarehouseResourceJointFlags(t *testing.T) {
	state := NewState()
	saturated := warehouseDetailForTest(t, state, "wh-analytics-large")
	if saturated.Resources.State != DataStateCollected {
		t.Fatalf("饱和 Warehouse 的资源应已采集：%+v", saturated.Resources)
	}
	for _, flag := range []string{"cpu-high", "memory-high", "spill-high", "cpu-spill", "memory-spill"} {
		if !warehouseContains(saturated.Resources.Flags, flag) {
			t.Errorf("饱和 Warehouse 应包含资源标记 %q，得到 %v", flag, saturated.Resources.Flags)
		}
	}
	activeCombos := 0
	for _, combination := range saturated.Resources.Combinations {
		if combination.Active {
			activeCombos++
		}
		if !combination.Active && len(combination.Metrics) == 0 {
			t.Errorf("资源组合 %q 必须声明参与判定的资源维度", combination.ID)
		}
	}
	if activeCombos < 2 {
		t.Errorf("饱和 Warehouse 应至少激活 2 个资源组合，得到 %d", activeCombos)
	}
	spill := metricByKind(t, saturated.Resources.Metrics, ResourceKindSpill)
	if spill.AbsoluteValue <= 0 || spill.AbsoluteUnit == "" || spill.CapacityValue <= 0 {
		t.Errorf("Spill 必须同时给出绝对量与容量：%+v", spill)
	}
	assertDemoWarehouseEvidence(t, "resources:"+saturated.Warehouse.ID, saturated.Resources.Evidence)

	healthy := warehouseDetailForTest(t, state, "wh-bi-small")
	if len(healthy.Resources.Flags) != 0 {
		t.Errorf("健康 Warehouse 不应有资源标记：%v", healthy.Resources.Flags)
	}
	for _, combination := range healthy.Resources.Combinations {
		if combination.Active {
			t.Errorf("健康 Warehouse 不应激活资源组合：%+v", combination)
		}
	}

	// 纯阈值判定：单一 CPU 高不构成组合结论，加上 Spill 高才激活 cpu-spill。
	cpuOnly := []ResourceMetric{{Kind: ResourceKindCPU, Utilization: 0.9}}
	for _, combination := range evaluateResourceCombinations(cpuOnly) {
		if combination.Active {
			t.Errorf("只有 CPU 高时不应激活组合 %q", combination.ID)
		}
	}
	if flags := resourceFlags(cpuOnly, evaluateResourceCombinations(cpuOnly)); len(flags) != 1 || flags[0] != "cpu-high" {
		t.Errorf("单一 CPU 高只应产生 cpu-high，得到 %v", flags)
	}
	withSpill := append(cpuOnly, ResourceMetric{Kind: ResourceKindSpill, Utilization: 0.25})
	flags := resourceFlags(withSpill, evaluateResourceCombinations(withSpill))
	if !warehouseContains(flags, "cpu-high") || !warehouseContains(flags, "spill-high") || !warehouseContains(flags, "cpu-spill") {
		t.Errorf("CPU 与 Spill 同时高必须产生 cpu-spill 组合标记：%v", flags)
	}
}

func metricByKind(t *testing.T, metrics []ResourceMetric, kind ResourceKind) ResourceMetric {
	t.Helper()
	for _, metric := range metrics {
		if metric.Kind == kind {
			return metric
		}
	}
	t.Fatalf("缺少资源维度 %q", kind)
	return ResourceMetric{}
}

func TestWarehouseObjectStorageRates(t *testing.T) {
	state := NewState()
	detail := warehouseDetailForTest(t, state, "wh-analytics-large")
	storage := detail.ObjectStorage
	if storage.State != DataStateCollected {
		t.Fatalf("对象存储口径应已采集：%+v", storage)
	}
	wantErrorRate := round6(float64(storage.ErrorCount) / float64(storage.RequestCount))
	if storage.ErrorRate != wantErrorRate {
		t.Errorf("错误率应为 ErrorCount/RequestCount = %.6f，得到 %.6f", wantErrorRate, storage.ErrorRate)
	}
	wantThrottleRate := round6(float64(storage.ThrottledCount) / float64(storage.RequestCount))
	if storage.ThrottleRate != wantThrottleRate {
		t.Errorf("限流率应为 ThrottledCount/RequestCount = %.6f，得到 %.6f", wantThrottleRate, storage.ThrottleRate)
	}
	if storage.ThrottledCount <= 0 || storage.ThrottleRate <= 0 {
		t.Errorf("饱和 Warehouse 应出现限流：%+v", storage)
	}
	if storage.ReadLatencyP50Ms > storage.ReadLatencyP95Ms || storage.WriteLatencyP50Ms > storage.WriteLatencyP95Ms {
		t.Errorf("P50 延迟不能大于 P95：%+v", storage)
	}
	if !strings.Contains(storage.SourceDescription, "RustFS") || !strings.Contains(storage.Provider, "RustFS") {
		t.Errorf("对象存储口径必须写明 RustFS / S3 兼容来源：%+v", storage)
	}
	assertDemoWarehouseEvidence(t, "storage:"+detail.Warehouse.ID, storage.Evidence)

	healthy := warehouseDetailForTest(t, state, "wh-bi-small")
	if healthy.ObjectStorage.ErrorRate <= 0 || healthy.ObjectStorage.ThrottledCount != 0 {
		t.Errorf("健康 Warehouse 的错误率应大于 0 且没有限流：%+v", healthy.ObjectStorage)
	}
	suspended := warehouseDetailForTest(t, state, "wh-serverless-scan")
	if suspended.ObjectStorage.State != DataStateNotCollected {
		t.Errorf("挂起 Warehouse 的对象存储区块必须是 not-collected：%+v", suspended.ObjectStorage)
	}
	if suspended.ObjectStorage.RequestCount != 0 || suspended.ObjectStorage.ErrorRate != 0 {
		t.Errorf("挂起 Warehouse 不能把未采集填成 0 冒充数据：%+v", suspended.ObjectStorage)
	}
}

// ---------------------------------------------------------------------------
// 容量建议
// ---------------------------------------------------------------------------

func TestWarehouseRecommendationsAreSuggestionsOnly(t *testing.T) {
	state := NewState()
	types := map[CapacityRecommendationType]bool{}
	for _, summary := range state.Warehouses().Items {
		detail := warehouseDetailForTest(t, state, summary.ID)
		block := detail.Recommendations
		if block.State != DataStateCollected {
			if summary.Status != WarehouseStatusSuspended {
				t.Errorf("Warehouse %q 的建议区块应已采集：%+v", summary.ID, block)
			}
			continue
		}
		if !block.NoChangesExecuted {
			t.Errorf("Warehouse %q 的建议区块必须声明未执行任何变更", summary.ID)
		}
		if !strings.Contains(block.Declaration, "未执行") {
			t.Errorf("Warehouse %q 的建议声明必须写明未执行：%q", summary.ID, block.Declaration)
		}
		for _, item := range block.Items {
			types[item.Type] = true
			if !item.Type.Valid() {
				t.Errorf("Warehouse %q 的建议类型非法：%q", summary.ID, item.Type)
			}
			if item.Executed {
				t.Errorf("Warehouse %q 的建议 %q 不能标记为已执行", summary.ID, item.ID)
			}
			if !item.RequiresApproval {
				t.Errorf("Warehouse %q 的建议 %q 必须要求审批", summary.ID, item.ID)
			}
			if !strings.Contains(item.Declaration, "仅建议") || !strings.Contains(item.Declaration, "未执行") {
				t.Errorf("Warehouse %q 的建议 %q 必须显式声明仅建议未执行：%q", summary.ID, item.ID, item.Declaration)
			}
			if len(item.DataBasis) == 0 || item.Rationale == "" || item.Action == "" {
				t.Errorf("Warehouse %q 的建议 %q 缺少依据或动作：%+v", summary.ID, item.ID, item)
			}
			if strings.TrimSpace(item.Approver) == "" || strings.TrimSpace(item.ApprovalNote) == "" {
				t.Errorf("Warehouse %q 的建议 %q 必须写明审批人：%+v", summary.ID, item.ID, item)
			}
			assertDemoWarehouseEvidence(t, "recommendation:"+item.ID, item.Evidence)
		}
	}
	for _, want := range CapacityRecommendationTypes() {
		if !types[want] {
			t.Errorf("演示数据应覆盖建议类型 %q，实际只有 %v", want, types)
		}
	}

	finance := warehouseDetailForTest(t, state, "wh-finance-small")
	var sizeMismatch *CapacityRecommendation
	for index := range finance.Recommendations.Items {
		if finance.Recommendations.Items[index].Type == RecommendationSizeMismatch {
			sizeMismatch = &finance.Recommendations.Items[index]
		}
	}
	if sizeMismatch == nil {
		t.Fatal("长期低利用 Warehouse 应生成规格不匹配建议")
	}
	if !strings.Contains(sizeMismatch.Action, "降档") {
		t.Errorf("规格不匹配建议的动作应包含降档：%q", sizeMismatch.Action)
	}
	if sizeMismatch.Severity != "warning" && sizeMismatch.Severity != "critical" {
		t.Errorf("建议必须有严重程度：%+v", sizeMismatch)
	}

	// 排序：严重程度高的在前。
	for _, summary := range state.Warehouses().Items {
		items := warehouseDetailForTest(t, state, summary.ID).Recommendations.Items
		for index := 1; index < len(items); index++ {
			if capacityRecommendationSeverityRank(items[index-1].Severity) > capacityRecommendationSeverityRank(items[index].Severity) {
				t.Errorf("Warehouse %q 的建议必须按严重程度排序：%+v", summary.ID, items)
			}
		}
	}

	suspended := warehouseDetailForTest(t, state, "wh-serverless-scan")
	if suspended.Recommendations.State != DataStateNotCollected || len(suspended.Recommendations.Items) != 0 {
		t.Errorf("挂起 Warehouse 的数据不足以生成建议，必须 not-collected：%+v", suspended.Recommendations)
	}
	if !suspended.Recommendations.NoChangesExecuted {
		t.Error("即使未采集，建议区块也必须声明未执行任何变更")
	}
	healthy := warehouseDetailForTest(t, state, "wh-bi-small")
	if healthy.Recommendations.State != DataStateCollected || len(healthy.Recommendations.Items) != 0 {
		t.Errorf("健康 Warehouse 不应生成容量建议，但必须保持已采集：%+v", healthy.Recommendations)
	}
}

// ---------------------------------------------------------------------------
// 时间线
// ---------------------------------------------------------------------------

func TestWarehouseTimelineMergeAndSources(t *testing.T) {
	state := NewState()
	now := time.Now()
	query, err := ParseWarehouseTimelineQuery("", "", now)
	if err != nil {
		t.Fatal(err)
	}
	record, err := state.WarehouseTimeline("wh-analytics-large", query)
	if err != nil {
		t.Fatal(err)
	}
	if record.State != DataStateCollected || record.Value == nil {
		t.Fatalf("时间线应返回已采集载荷：%+v", record)
	}
	timeline := *record.Value
	if len(timeline.Points) == 0 {
		t.Fatal("时间线不能为空")
	}
	if len(timeline.Events) == 0 || len(timeline.Performance) == 0 {
		t.Fatalf("时间线两侧数据都必须存在：events=%d performance=%d", len(timeline.Events), len(timeline.Performance))
	}
	if len(timeline.Points) != len(timeline.Events)+len(timeline.Performance) {
		t.Errorf("合并行数应等于两侧数据之和：points=%d events=%d performance=%d", len(timeline.Points), len(timeline.Events), len(timeline.Performance))
	}
	sawEvent, sawSample := false, false
	for index, point := range timeline.Points {
		if index > 0 && timeline.Points[index-1].At.After(point.At) {
			t.Fatalf("合并时间线必须按时间升序：%s > %s", timeline.Points[index-1].At, point.At)
		}
		if point.Source != TimelineSourceDemo {
			t.Errorf("演示时间线的来源必须是 demo，得到 %q", point.Source)
		}
		if point.SourceLabel == "" {
			t.Error("合并行必须带来源标签")
		}
		assertDemoWarehouseEvidence(t, "timelinePoint", point.Evidence)
		switch point.Kind {
		case TimelinePointResourceEvent:
			sawEvent = true
			if point.EventKind == "" || !point.EventKind.Valid() {
				t.Errorf("资源变更行必须带合法的事件类型：%+v", point)
			}
		case TimelinePointPerformanceSample:
			sawSample = true
			if point.P95LatencyMs == nil || point.AverageQueueMs == nil {
				t.Errorf("性能采样行必须同时给出 P95 延迟与排队时长：%+v", point)
			}
		default:
			t.Errorf("未知的合并行类型：%q", point.Kind)
		}
	}
	if !sawEvent || !sawSample {
		t.Error("叠加时间线必须同时包含资源变更与性能采样")
	}
	if timeline.IsRealTime {
		t.Error("演示时间线不能标成实时")
	}
	if timeline.PerformanceSource.Kind != TimelineSourceDemo || timeline.PerformanceSource.IsRealTime {
		t.Errorf("性能来源必须是 demo 且非实时：%+v", timeline.PerformanceSource)
	}
	if timeline.PerformanceSource.CoverageStart == nil || timeline.PerformanceSource.CoverageEnd == nil {
		t.Errorf("性能来源必须给出覆盖窗口：%+v", timeline.PerformanceSource)
	}
	if timeline.PerformanceSource.Granularity == "" || timeline.PerformanceSource.Retention == "" {
		t.Errorf("性能来源必须给出粒度与保留期：%+v", timeline.PerformanceSource)
	}
	if !strings.Contains(timeline.CoverageNote, "性能采样覆盖窗口") || !strings.Contains(timeline.CoverageNote, "演示") {
		t.Errorf("覆盖窗口说明必须写明演示口径：%q", timeline.CoverageNote)
	}
	if !strings.Contains(timeline.PerformanceSource.Note, "不是 runtime") {
		t.Errorf("来源说明必须明确不是 runtime：%q", timeline.PerformanceSource.Note)
	}
	for _, sample := range timeline.Performance {
		if sample.At.IsZero() {
			t.Error("性能采样必须有时间戳")
		}
		assertDemoWarehouseEvidence(t, "timelinePerformance", sample.Evidence)
	}
	for _, event := range timeline.Events {
		if event.At.IsZero() || event.SourceLabel == "" {
			t.Errorf("资源事件必须有时间戳与来源：%+v", event)
		}
		assertDemoWarehouseEvidence(t, "timelineEvent", event.Evidence)
	}
	assertDemoWarehouseEvidence(t, "timelineRecord", timeline.Evidence)

	// 更长的窗口应命中更多采样点。
	wideQuery, err := ParseWarehouseTimelineQuery(now.Add(-7*24*time.Hour).Format(time.RFC3339), now.Format(time.RFC3339), now)
	if err != nil {
		t.Fatal(err)
	}
	wideRecord, err := state.WarehouseTimeline("wh-analytics-large", wideQuery)
	if err != nil || wideRecord.Value == nil {
		t.Fatalf("7 天窗口应返回时间线：%v %+v", err, wideRecord)
	}
	if len(wideRecord.Value.Points) <= len(timeline.Points) {
		t.Errorf("7 天窗口的采样点应多于 24 小时窗口：%d <= %d", len(wideRecord.Value.Points), len(timeline.Points))
	}

	// 合并排序：同一时刻资源事件必须在性能采样之前。
	at := time.Now().UTC()
	events := []ResourceTimelineEvent{{ID: "e1", At: at, Kind: TimelineEventScaleOut, Title: "扩容", Source: TimelineSourceDemo, SourceLabel: "演示数据"}}
	performance := []TimelinePerformancePoint{{At: at, P95LatencyMs: 100, AverageQueueMs: 10, Source: TimelineSourceDemo, SourceLabel: "演示数据"}}
	merged := mergeWarehouseTimeline(events, performance)
	if len(merged) != 2 || merged[0].Kind != TimelinePointResourceEvent || merged[1].Kind != TimelinePointPerformanceSample {
		t.Fatalf("同一时刻必须先资源事件再性能采样：%+v", merged)
	}

	// 演示时间线应覆盖“规格调整”事件类型，并带上调整前后的规格。
	wideWindow, err := ParseWarehouseTimelineQuery(now.Add(-14*24*time.Hour).Format(time.RFC3339), now.Format(time.RFC3339), now)
	if err != nil {
		t.Fatal(err)
	}
	resizeEvents := 0
	for _, summary := range state.Warehouses().Items {
		record, err := state.WarehouseTimeline(summary.ID, wideWindow)
		if err != nil || record.Value == nil {
			continue
		}
		for _, event := range record.Value.Events {
			if event.Kind == TimelineEventResize && strings.TrimSpace(event.SizeFrom) != "" && strings.TrimSpace(event.SizeTo) != "" {
				resizeEvents++
			}
		}
	}
	if resizeEvents < 1 {
		t.Error("演示时间线应至少包含 1 个规格调整事件（resize），并写明调整前后的规格")
	}
}

func TestWarehouseTimelineQueryValidation(t *testing.T) {
	now := time.Now()
	defaultQuery, err := ParseWarehouseTimelineQuery("", "", now)
	if err != nil {
		t.Fatalf("默认窗口不应报错：%v", err)
	}
	if got := defaultQuery.To.Sub(defaultQuery.From); got != WarehouseTimelineDefaultRange {
		t.Errorf("默认窗口应为 %s，得到 %s", WarehouseTimelineDefaultRange, got)
	}
	cases := []struct {
		name string
		from string
		to   string
	}{
		{"只给 from", now.Add(-time.Hour).Format(time.RFC3339), ""},
		{"只给 to", "", now.Format(time.RFC3339)},
		{"格式非法", "yesterday", now.Format(time.RFC3339)},
		{"from 等于 to", now.Format(time.RFC3339), now.Format(time.RFC3339)},
		{"from 晚于 to", now.Format(time.RFC3339), now.Add(-time.Hour).Format(time.RFC3339)},
		{"窗口超过 90 天", now.Add(-100 * 24 * time.Hour).Format(time.RFC3339), now.Format(time.RFC3339)},
		{"窗口完全在未来", now.Add(24 * time.Hour).Format(time.RFC3339), now.Add(25 * time.Hour).Format(time.RFC3339)},
	}
	for _, testCase := range cases {
		if _, err := ParseWarehouseTimelineQuery(testCase.from, testCase.to, now); !errors.Is(err, ErrWarehouseTimelineQueryInvalid) {
			t.Errorf("%s 应返回 ErrWarehouseTimelineQueryInvalid，得到 %v", testCase.name, err)
		}
	}
	dateOnly, err := ParseWarehouseTimelineQuery(now.Add(-48*time.Hour).Format("2006-01-02"), now.Format("2006-01-02"), now)
	if err != nil {
		t.Errorf("日期格式应被接受：%v", err)
	}
	if !dateOnly.From.Before(dateOnly.To) {
		t.Errorf("日期格式解析后 from 应早于 to：%+v", dateOnly)
	}
}

// ---------------------------------------------------------------------------
// 接口状态码与载荷
// ---------------------------------------------------------------------------

func TestWarehouseEndpointsStatusAndStates(t *testing.T) {
	state := NewState()
	server := httptest.NewServer(NewHandler(state, ""))
	defer server.Close()

	getJSON := func(t *testing.T, path string, target any) (int, []byte) {
		t.Helper()
		response, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body := make([]byte, 0)
		buffer := make([]byte, 4096)
		for {
			n, readErr := response.Body.Read(buffer)
			body = append(body, buffer[:n]...)
			if readErr != nil {
				break
			}
		}
		if target != nil {
			if err := json.Unmarshal(body, target); err != nil {
				t.Fatalf("解析 %s 失败：%v", path, err)
			}
		}
		return response.StatusCode, body
	}

	var list Collection[WarehouseSummary]
	status, body := getJSON(t, "/api/v1/warehouses", &list)
	if status != http.StatusOK || list.State != DataStateCollected || len(list.Items) < 4 {
		t.Fatalf("Warehouse 列表应返回 200 + 已采集：%d %+v", status, list)
	}
	if strings.Contains(string(body), `"autoScale"`) || strings.Contains(string(body), `"workloadGroups"`) {
		t.Error("Warehouse 列表不应携带详情区块（Auto-scale / 工作负载组）")
	}

	var detail Record[WarehouseDetail]
	if status, _ := getJSON(t, "/api/v1/warehouses/wh-analytics-large", &detail); status != http.StatusOK {
		t.Fatalf("Warehouse 详情应返回 200，得到 %d", status)
	}
	if detail.State != DataStateCollected || detail.Value == nil || detail.Value.AutoScale.EventCount == 0 {
		t.Fatalf("Warehouse 详情载荷不正确：%+v", detail)
	}

	var missing Record[WarehouseDetail]
	if status, _ := getJSON(t, "/api/v1/warehouses/wh-does-not-exist", &missing); status != http.StatusNotFound {
		t.Fatalf("未知 Warehouse 应返回 404，得到 %d", status)
	}
	if missing.State != DataStateNotConnected || missing.Value != nil || strings.TrimSpace(missing.Reason) == "" {
		t.Fatalf("未知 Warehouse 必须是 404 + not-connected + 原因：%+v", missing)
	}

	var timeline Record[ResourceTimeline]
	if status, _ := getJSON(t, "/api/v1/warehouses/wh-analytics-large/timeline", &timeline); status != http.StatusOK {
		t.Fatalf("时间线应返回 200，得到 %d", status)
	}
	if timeline.State != DataStateCollected || timeline.Value == nil || len(timeline.Value.Points) == 0 {
		t.Fatalf("时间线载荷不正确：%+v", timeline)
	}

	var missingTimeline Record[ResourceTimeline]
	if status, _ := getJSON(t, "/api/v1/warehouses/wh-does-not-exist/timeline", &missingTimeline); status != http.StatusNotFound {
		t.Fatalf("未知 Warehouse 的时间线应返回 404，得到 %d", status)
	}
	if missingTimeline.State != DataStateNotConnected {
		t.Fatalf("未知 Warehouse 的时间线必须是 not-connected：%+v", missingTimeline)
	}

	now := time.Now().UTC()
	badQueries := []string{
		"/api/v1/warehouses/wh-analytics-large/timeline?from=" + now.Add(-time.Hour).Format(time.RFC3339),
		"/api/v1/warehouses/wh-analytics-large/timeline?to=" + now.Format(time.RFC3339),
		"/api/v1/warehouses/wh-analytics-large/timeline?from=not-a-time&to=" + now.Format(time.RFC3339),
		"/api/v1/warehouses/wh-analytics-large/timeline?from=" + now.Format(time.RFC3339) + "&to=" + now.Add(-time.Hour).Format(time.RFC3339),
		"/api/v1/warehouses/wh-analytics-large/timeline?from=" + now.Add(-100*24*time.Hour).Format(time.RFC3339) + "&to=" + now.Format(time.RFC3339),
	}
	for _, path := range badQueries {
		if status, _ := getJSON(t, path, nil); status != http.StatusBadRequest {
			t.Errorf("%s 应返回 400，得到 %d", path, status)
		}
	}

	var suspended Record[ResourceTimeline]
	if status, _ := getJSON(t, "/api/v1/warehouses/wh-serverless-scan/timeline", &suspended); status != http.StatusOK {
		t.Fatalf("挂起 Warehouse 的时间线应返回 200，得到 %d", status)
	}
	if suspended.State != DataStateNotCollected || suspended.Value != nil || strings.TrimSpace(suspended.Reason) == "" {
		t.Fatalf("挂起 Warehouse 的时间线必须是 not-collected + 原因：%+v", suspended)
	}

	var empty Record[ResourceTimeline]
	emptyFrom := now.Add(-80 * 24 * time.Hour).Format(time.RFC3339)
	emptyTo := now.Add(-70 * 24 * time.Hour).Format(time.RFC3339)
	if status, _ := getJSON(t, "/api/v1/warehouses/wh-analytics-large/timeline?from="+emptyFrom+"&to="+emptyTo, &empty); status != http.StatusOK {
		t.Fatalf("窗口外的时间线应返回 200，得到 %d", status)
	}
	if empty.State != DataStateEmpty || empty.Value != nil {
		t.Fatalf("窗口外没有数据时应返回 empty 而不是零值时间线：%+v", empty)
	}
}

// ---------------------------------------------------------------------------
// camelCase 契约与 SSE 隔离
// ---------------------------------------------------------------------------

func TestWarehouseJSONUsesCamelCaseContract(t *testing.T) {
	state := NewState()
	now := time.Now()
	summary := state.Warehouses().Items[1]
	summaryPayload, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	var decodedSummary map[string]any
	if err := json.Unmarshal(summaryPayload, &decodedSummary); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decodedSummary, "warehouseSummary",
		"id", "name", "size", "sizeLabel", "vcpuPerCluster", "memoryGiBPerCluster", "owner",
		"environment", "status", "statusLabel", "runningQueries", "queuedQueries", "maxConcurrency",
		"averageQueueMs", "lastActivityAt", "timeBasis", "note", "evidence",
	)
	assertNoSnakeCaseKeys(t, decodedSummary, "warehouseSummary")

	detail := warehouseDetailForTest(t, state, "wh-analytics-large")
	detailPayload, err := json.Marshal(detail)
	if err != nil {
		t.Fatal(err)
	}
	var decodedDetail map[string]any
	if err := json.Unmarshal(detailPayload, &decodedDetail); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decodedDetail, "warehouseDetail",
		"warehouse", "autoScale", "slots", "resources", "objectStorage", "capacity",
		"workloadGroups", "recommendations", "costLink", "note", "evidence",
	)
	assertNoSnakeCaseKeys(t, decodedDetail, "warehouseDetail")

	autoScale, _ := decodedDetail["autoScale"].(map[string]any)
	requireJSONKeys(t, autoScale, "warehouseDetail.autoScale",
		"state", "currentClusters", "targetClusters", "minClusters", "maxClusters",
		"inProgress", "stateLabel", "events", "eventCount", "note", "evidence",
	)
	firstEvent, _ := autoScale["events"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstEvent, "warehouseDetail.autoScale.events[]",
		"id", "at", "direction", "directionLabel", "reason", "durationMs",
		"clustersFrom", "clustersTo", "evidence",
	)
	slots, _ := decodedDetail["slots"].(map[string]any)
	requireJSONKeys(t, slots, "warehouseDetail.slots",
		"state", "unit", "configured", "allocated", "utilized", "idle", "utilization",
		"utilizationNote", "consistencyNote", "evidence",
	)
	resources, _ := decodedDetail["resources"].(map[string]any)
	requireJSONKeys(t, resources, "warehouseDetail.resources",
		"state", "metrics", "combinations", "flags", "jointNote", "evidence",
	)
	firstMetric, _ := resources["metrics"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstMetric, "warehouseDetail.resources.metrics[]",
		"kind", "label", "utilization", "threshold", "criticalThreshold", "signal",
		"signalLabel", "absoluteValue", "absoluteUnit", "capacityValue", "capacityUnit",
		"note", "evidence",
	)
	firstCombination, _ := resources["combinations"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstCombination, "warehouseDetail.resources.combinations[]",
		"id", "label", "active", "severity", "metrics", "detail",
	)
	capacity, _ := decodedDetail["capacity"].(map[string]any)
	requireJSONKeys(t, capacity, "warehouseDetail.capacity",
		"state", "dimension", "configured", "available", "used", "utilization",
		"separationNote", "note", "evidence",
	)
	groups, _ := decodedDetail["workloadGroups"].(map[string]any)
	requireJSONKeys(t, groups, "warehouseDetail.workloadGroups", "state", "groups", "note", "evidence")
	firstGroup, _ := groups["groups"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstGroup, "warehouseDetail.workloadGroups.groups[]",
		"name", "priority", "priorityLabel", "quotaSlots", "usedSlots", "quotaConcurrency",
		"usedConcurrency", "usageRatio", "overQuota", "overQuotaNote", "note", "evidence",
	)
	recommendations, _ := decodedDetail["recommendations"].(map[string]any)
	requireJSONKeys(t, recommendations, "warehouseDetail.recommendations",
		"state", "items", "noChangesExecuted", "declaration", "note", "evidence",
	)
	firstRecommendation, _ := recommendations["items"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstRecommendation, "warehouseDetail.recommendations.items[]",
		"id", "type", "typeLabel", "severity", "title", "dataBasis", "rationale", "action",
		"expectedImpact", "executed", "requiresApproval", "approver", "approvalNote",
		"declaration", "note", "evidence",
	)

	query, err := ParseWarehouseTimelineQuery("", "", now)
	if err != nil {
		t.Fatal(err)
	}
	timelineRecord, err := state.WarehouseTimeline("wh-analytics-large", query)
	if err != nil || timelineRecord.Value == nil {
		t.Fatalf("读取时间线失败：%v", err)
	}
	timelinePayload, err := json.Marshal(timelineRecord.Value)
	if err != nil {
		t.Fatal(err)
	}
	var decodedTimeline map[string]any
	if err := json.Unmarshal(timelinePayload, &decodedTimeline); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decodedTimeline, "resourceTimeline",
		"warehouseId", "warehouseName", "from", "to", "windowLabel", "events", "performance",
		"points", "eventSource", "performanceSource", "coverageNote", "mergeNote",
		"isRealTime", "telemetryNote", "source", "note", "evidence",
	)
	firstPoint, _ := decodedTimeline["points"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstPoint, "resourceTimeline.points[]",
		"at", "kind", "kindLabel", "title", "detail", "source", "sourceLabel", "evidence",
	)
	firstSample, _ := decodedTimeline["performance"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstSample, "resourceTimeline.performance[]",
		"at", "p95LatencyMs", "averageQueueMs", "sampleCount", "source", "sourceLabel", "evidence",
	)
	performanceSource, _ := decodedTimeline["performanceSource"].(map[string]any)
	requireJSONKeys(t, performanceSource, "resourceTimeline.performanceSource",
		"kind", "label", "window", "granularity", "retention", "coverageStart", "coverageEnd",
		"isRealTime", "note", "evidence",
	)
	assertNoSnakeCaseKeys(t, decodedTimeline, "resourceTimeline")
}

func TestWarehouseStaysOutOfRealtimeSnapshot(t *testing.T) {
	payload, err := json.Marshal(NewState().Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, leaked := range []string{
		`"warehouses"`, `"autoScale"`, `"workloadGroups"`, `"objectStorage"`,
		`"performanceSource"`, `"vcpuPerCluster"`, `"averageQueueMs"`,
	} {
		if strings.Contains(text, leaked) {
			t.Fatalf("2 秒 SSE 快照不应携带 Warehouse 域字段 %s", leaked)
		}
	}
}

// ---------------------------------------------------------------------------
// 深拷贝
// ---------------------------------------------------------------------------

func TestWarehouseDeepCopyProtectsDemoState(t *testing.T) {
	state := NewState()
	first := warehouseDetailForTest(t, state, "wh-analytics-large")
	if len(first.AutoScale.Events) == 0 || len(first.Recommendations.Items) == 0 {
		t.Fatal("测试前置条件不满足：需要扩缩容事件与容量建议")
	}
	first.Warehouse.Name = "mutated"
	first.AutoScale.Events[0].Reason = "mutated"
	first.Resources.Flags = append(first.Resources.Flags, "mutated")
	first.Resources.Metrics[0].Utilization = -1
	first.Capacity.Used.Value = -1
	first.WorkloadGroups.Groups[0].Name = "mutated"
	first.Recommendations.Items[0].DataBasis[0] = "mutated"
	first.CostLink.AttributionKeys[0] = "mutated"
	if first.Warehouse.LastActivityAt != nil {
		*first.Warehouse.LastActivityAt = time.Time{}
	}
	second := warehouseDetailForTest(t, state, "wh-analytics-large")
	if second.Warehouse.Name == "mutated" || second.AutoScale.Events[0].Reason == "mutated" {
		t.Fatal("Warehouse 详情必须深拷贝，调用方不能修改共享演示状态")
	}
	if warehouseContains(second.Resources.Flags, "mutated") || second.Resources.Metrics[0].Utilization < 0 {
		t.Fatal("资源指标与 flags 必须深拷贝")
	}
	if second.Capacity.Used == nil || second.Capacity.Used.Value <= 0 {
		t.Fatal("容量数值必须深拷贝")
	}
	if second.WorkloadGroups.Groups[0].Name == "mutated" {
		t.Fatal("工作负载组必须深拷贝")
	}
	if second.Recommendations.Items[0].DataBasis[0] == "mutated" {
		t.Fatal("建议依据必须深拷贝")
	}
	if second.CostLink.AttributionKeys[0] == "mutated" {
		t.Fatal("成本归集键必须深拷贝")
	}
	if second.Warehouse.LastActivityAt == nil || second.Warehouse.LastActivityAt.IsZero() {
		t.Fatal("最近活动时间指针必须深拷贝")
	}

	now := time.Now()
	query, err := ParseWarehouseTimelineQuery("", "", now)
	if err != nil {
		t.Fatal(err)
	}
	timelineRecord, err := state.WarehouseTimeline("wh-analytics-large", query)
	if err != nil || timelineRecord.Value == nil {
		t.Fatalf("读取时间线失败：%v", err)
	}
	timeline := *timelineRecord.Value
	if len(timeline.Points) == 0 || timeline.Points[0].P95LatencyMs == nil {
		t.Fatal("测试前置条件不满足：需要带 P95 的合并行")
	}
	originalTitle := timeline.Points[0].Title
	timeline.Points[0].Title = "mutated"
	*timeline.Points[0].P95LatencyMs = -1
	timeline.Events[0].Title = "mutated"
	timeline.PerformanceSource.IsRealTime = true
	timelineAgain, err := state.WarehouseTimeline("wh-analytics-large", query)
	if err != nil || timelineAgain.Value == nil {
		t.Fatalf("再次读取时间线失败：%v", err)
	}
	if timelineAgain.Value.Points[0].Title != originalTitle || *timelineAgain.Value.Points[0].P95LatencyMs < 0 {
		t.Fatal("时间线合并行必须深拷贝")
	}
	if timelineAgain.Value.Events[0].Title == "mutated" {
		t.Fatal("时间线事件必须深拷贝")
	}
	if timelineAgain.Value.PerformanceSource.IsRealTime {
		t.Fatal("时间线来源元数据必须深拷贝")
	}
}
