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

// declarativeSummaryForTest 读取对象清单并断言已采集。
func declarativeSummaryForTest(t *testing.T, state *State, id string) DeclarativeObjectSummary {
	t.Helper()
	collection := state.DeclarativeObjects()
	if collection.State != DataStateCollected {
		t.Fatalf("声明式对象列表必须是 collected：%+v", collection)
	}
	for _, item := range collection.Items {
		if item.ID == id {
			return item
		}
	}
	t.Fatalf("对象列表中没有 %q", id)
	return DeclarativeObjectSummary{}
}

// declarativeDetailForTest 读取详情并断言已采集。
func declarativeDetailForTest(t *testing.T, state *State, id string) DeclarativeDetail {
	t.Helper()
	record, err := state.DeclarativeObjectDetail(id)
	if err != nil {
		t.Fatalf("DeclarativeObjectDetail(%q) 失败：%v", id, err)
	}
	if record.State != DataStateCollected || record.Value == nil {
		t.Fatalf("对象 %q 的详情必须是 collected：%+v", id, record)
	}
	return *record.Value
}

// assertDemoDeclarativeEvidence 校验单条证据符合步骤 16 的演示口径。
func assertDemoDeclarativeEvidence(t *testing.T, name string, meta EvidenceMeta) {
	t.Helper()
	if !meta.Valid() || meta.Origin != OriginDemo {
		t.Errorf("%s 必须是合法的 demo 证据：%+v", name, meta)
	}
	if meta.Source != DeclarativeDemoSource {
		t.Errorf("%s 的 source 必须是 %q，得到 %q", name, DeclarativeDemoSource, meta.Source)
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

// assertDemoDeclarativeEvidenceTree 递归校验载荷中的每一个证据对象。
func assertDemoDeclarativeEvidenceTree(t *testing.T, label string, value any) int {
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
				if source != DeclarativeDemoSource {
					t.Errorf("%s.source = %q，期望 %q", path, source, DeclarativeDemoSource)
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

func declarativeDetailBlockStates(detail DeclarativeDetail) map[string]DataState {
	return map[string]DataState{
		"schedule":       detail.Schedule.State,
		"failure":        detail.Failure.State,
		"consistency":    detail.Consistency.State,
		"freezeBackfill": detail.FreezeBackfill.State,
		"costs":          detail.Costs.State,
		"refreshes":      detail.RefreshSummary.State,
	}
}

func declarativeStringContains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func declarativePostJSON(t *testing.T, server *httptest.Server, path, body string) (*http.Response, []byte) {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, server.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	buffer := make([]byte, 4096)
	payload := make([]byte, 0)
	for {
		n, readErr := response.Body.Read(buffer)
		payload = append(payload, buffer[:n]...)
		if readErr != nil {
			break
		}
	}
	return response, payload
}

func declarativeGetJSON(t *testing.T, server *httptest.Server, path string, target any) (int, []byte) {
	t.Helper()
	response, err := http.Get(server.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	buffer := make([]byte, 4096)
	payload := make([]byte, 0)
	for {
		n, readErr := response.Body.Read(buffer)
		payload = append(payload, buffer[:n]...)
		if readErr != nil {
			break
		}
	}
	if target != nil {
		if err := json.Unmarshal(payload, target); err != nil {
			t.Fatalf("解析 %s 失败：%v：%s", path, err, payload)
		}
	}
	return response.StatusCode, payload
}

// ---------------------------------------------------------------------------
// 演示数据覆盖与证据
// ---------------------------------------------------------------------------

func TestDeclarativeDemoCoverageAndEvidence(t *testing.T) {
	state := NewState()
	collection := state.DeclarativeObjects()
	if collection.State != DataStateCollected || len(collection.Items) < 6 {
		t.Fatalf("声明式对象列表应至少有 6 个已采集对象：%+v", collection)
	}
	assertDemoDeclarativeEvidence(t, "声明式对象列表证据", collection.Evidence)

	types := map[DeclarativeObjectType]int{}
	modes := map[RefreshMode]int{}
	statuses := map[DeclarativeStatus]int{}
	triggers := map[RefreshTrigger]bool{}
	results := map[RefreshResult]bool{}
	for _, summary := range collection.Items {
		types[summary.Type]++
		modes[summary.RefreshMode]++
		statuses[summary.Status]++
		for _, run := range state.declaratives.byID[summary.ID].Refreshes {
			triggers[run.Trigger] = true
			results[run.Result] = true
		}
		if strings.TrimSpace(summary.TargetLagText) == "" || strings.TrimSpace(summary.TargetLagSource) == "" {
			t.Errorf("对象 %q 必须给出 Target Lag 与配置来源：%+v", summary.ID, summary)
		}
		if summary.TargetLag != "" && summary.TargetLag != summary.TargetLagText {
			t.Errorf("对象 %q 的 targetLag 与 targetLagText 不一致：%q vs %q", summary.ID, summary.TargetLag, summary.TargetLagText)
		}
		if !summary.LineageNodeKind.Valid() {
			t.Errorf("对象 %q 的血缘节点类型非法：%q", summary.ID, summary.LineageNodeKind)
		}
		detail := declarativeDetailForTest(t, state, summary.ID)
		if detail.Definition.TargetLag != "" && detail.Definition.TargetLag != detail.Definition.TargetLagText {
			t.Errorf("对象 %q 的定义 targetLag 与 targetLagText 不一致", summary.ID)
		}
		if count := assertDemoDeclarativeEvidenceTree(t, "detail:"+summary.ID, detail); count < 12 {
			t.Errorf("对象 %q 的证据对象只有 %d 个，疑似遗漏证据", summary.ID, count)
		}
		if err := ValidateDeclarativeObject(*state.declaratives.byID[summary.ID]); err != nil {
			t.Errorf("对象 %q 未通过声明式校验：%v", summary.ID, err)
		}
	}
	for _, wantType := range DeclarativeObjectTypes() {
		if types[wantType] == 0 {
			t.Errorf("演示数据缺少对象类型 %q", wantType)
		}
	}
	for _, wantMode := range RefreshModes() {
		if modes[wantMode] == 0 {
			t.Errorf("演示数据缺少刷新模式 %q", wantMode)
		}
	}
	for _, wantTrigger := range RefreshTriggers() {
		if !triggers[wantTrigger] {
			t.Errorf("刷新历史缺少触发方式 %q 的示例", wantTrigger)
		}
	}
	for _, wantResult := range RefreshResults() {
		if !results[wantResult] {
			t.Errorf("刷新历史缺少结果 %q 的示例", wantResult)
		}
	}
	if statuses[DeclarativeStatusPaused] == 0 {
		t.Error("演示数据必须包含一个 paused 对象")
	}

	// 新鲜度违约 + 最近失败对象。
	starrocks := declarativeDetailForTest(t, state, "starrocks-payment")
	if !starrocks.Object.FreshnessViolated {
		t.Fatalf("starrocks-payment 必须新鲜度违约：%+v", starrocks.Object)
	}
	if !starrocks.Failure.HasFailure || strings.TrimSpace(starrocks.Failure.Reason) == "" || strings.TrimSpace(starrocks.Failure.ErrorExcerpt) == "" {
		t.Fatalf("starrocks-payment 必须给出最近失败原因与错误摘录：%+v", starrocks.Failure)
	}

	// 暂停对象：多数区块未采集。
	customer := declarativeDetailForTest(t, state, "customer-360-daily")
	if customer.Object.Status != DeclarativeStatusPaused {
		t.Fatalf("customer-360-daily 必须是 paused：%+v", customer.Object)
	}
	notCollected := 0
	for block, blockState := range declarativeDetailBlockStates(customer) {
		if blockState != DataStateNotCollected {
			t.Errorf("暂停对象 customer-360-daily 的区块 %q 必须是 not-collected，得到 %q", block, blockState)
			continue
		}
		notCollected++
	}
	if notCollected < 5 {
		t.Fatalf("暂停对象应至少有 5 个区块 not-collected，得到 %d", notCollected)
	}

	// 上游 Schema 变更导致全量重新初始化。
	inventory := declarativeDetailForTest(t, state, "inventory")
	if !inventory.RefreshMode.Reinitialized || !strings.Contains(inventory.RefreshMode.ReinitializeReason, "Schema 变更") {
		t.Fatalf("inventory 必须记录上游 Schema 变更导致的重新初始化：%+v", inventory.RefreshMode)
	}
	reinitRuns := 0
	for _, run := range state.declaratives.byID["inventory"].Refreshes {
		if run.Reinitialized {
			reinitRuns++
			if run.Mode != RefreshModeFull {
				t.Errorf("重新初始化的刷新必须是全量模式：%+v", run)
			}
		}
	}
	if reinitRuns == 0 {
		t.Error("inventory 的刷新历史必须包含一次重新初始化")
	}

	// 回填待审批。
	orders := declarativeDetailForTest(t, state, "orders")
	if orders.FreezeBackfill.Status != DeclarativeBackfillPendingApproval {
		t.Fatalf("orders 的回填必须是 pending-approval：%+v", orders.FreezeBackfill)
	}
	if orders.FreezeBackfill.ProgressPercent == nil || *orders.FreezeBackfill.ProgressPercent != 0 {
		t.Fatalf("待审批回填进度必须是 0：%+v", orders.FreezeBackfill)
	}
	if orders.FreezeBackfill.TotalPartitions <= 0 || len(orders.FreezeBackfill.Range.Partitions) != orders.FreezeBackfill.TotalPartitions {
		t.Fatalf("回填分区清单必须与总数一致：%+v", orders.FreezeBackfill)
	}
}

// ---------------------------------------------------------------------------
// 新鲜度与违约
// ---------------------------------------------------------------------------

func TestDeclarativeFreshnessDerivationAndViolation(t *testing.T) {
	state := NewState()
	dt := declarativeDetailForTest(t, state, "dt-growth-funnel")
	if dt.Object.FreshnessState != DataStateCollected || dt.Object.ActualLagSeconds == nil {
		t.Fatalf("dt-growth-funnel 必须已采集实际新鲜度：%+v", dt.Object)
	}
	if dt.Object.ActualLagSource != DeclarativeFreshnessDerivation || !strings.Contains(dt.Object.ActualLagSource, "最近一次成功刷新结束时间") {
		t.Fatalf("实际新鲜度必须公开推导口径：%q", dt.Object.ActualLagSource)
	}
	if dt.Object.FreshnessViolated {
		t.Errorf("dt-growth-funnel 的实际新鲜度应在目标之内：%+v", dt.Object)
	}
	if !strings.Contains(dt.Object.FreshnessThresholdText, "≤") {
		t.Errorf("未违约时必须写明阈值与比较符：%q", dt.Object.FreshnessThresholdText)
	}
	// actualLagSeconds 必须由最近一次成功刷新结束时间推导。
	object := state.declaratives.byID["dt-growth-funnel"]
	if object.LastSuccessfulAt == nil {
		t.Fatal("dt-growth-funnel 缺少最近成功刷新时间")
	}
	elapsed := int64(time.Since(*object.LastSuccessfulAt).Seconds())
	actual := *dt.Object.ActualLagSeconds
	if actual < elapsed-15 || actual > elapsed+15 {
		t.Fatalf("actualLagSeconds=%d 与最近成功刷新时间推导值 %d 不一致", actual, elapsed)
	}
	if dt.Freshness.LastSuccessfulRefreshAt == nil {
		t.Error("详情必须保留最近成功刷新时间，供前端解释推导口径")
	}

	starrocks := declarativeDetailForTest(t, state, "starrocks-payment")
	if !starrocks.Object.FreshnessViolated {
		t.Fatalf("starrocks-payment 必须违约：%+v", starrocks.Object)
	}
	if starrocks.Object.ActualLagSeconds == nil || *starrocks.Object.ActualLagSeconds <= starrocks.Object.TargetLagSeconds {
		t.Fatalf("违约对象的实际新鲜度必须大于目标：%+v", starrocks.Object)
	}
	if !strings.Contains(starrocks.Object.FreshnessThresholdText, ">") {
		t.Errorf("违约时必须写明超过阈值：%q", starrocks.Object.FreshnessThresholdText)
	}
	// 对象摘要与详情的新鲜度必须一致。
	if declarativeSummaryForTest(t, state, "starrocks-payment").FreshnessViolated != starrocks.Object.FreshnessViolated {
		t.Error("对象列表与详情的新鲜度违约判定不一致")
	}

	customer := declarativeDetailForTest(t, state, "customer-360-daily")
	if customer.Object.FreshnessState != DataStateNotCollected || customer.Object.ActualLagSeconds != nil {
		t.Fatalf("暂停对象不能伪造实际新鲜度：%+v", customer.Object)
	}
	if customer.Object.FreshnessViolated {
		t.Error("未采集实际新鲜度时不能判定违约")
	}
	if !strings.Contains(customer.Object.FreshnessThresholdText, "未采集") {
		t.Errorf("未采集时必须说明不作违约判定：%q", customer.Object.FreshnessThresholdText)
	}
}

// ---------------------------------------------------------------------------
// 模式与原因校验
// ---------------------------------------------------------------------------

func TestDeclarativeModesRequireReasons(t *testing.T) {
	state := NewState()
	for _, object := range state.declaratives.objects {
		if err := ValidateDeclarativeObject(*object); err != nil {
			t.Errorf("演示对象 %q 未通过校验：%v", object.ID, err)
		}
	}

	dt := cloneDeclarativeObject(state.declaratives.byID["dt-growth-funnel"])
	dt.RefreshMode.Reason = "   "
	if err := ValidateDeclarativeObject(dt); err == nil || !strings.Contains(err.Error(), "为什么选择刷新模式") {
		t.Fatalf("模式原因必填校验失败：%v", err)
	}

	full := cloneDeclarativeObject(state.declaratives.byID["dt-growth-funnel"])
	full.RefreshMode.Mode = RefreshModeFull
	full.RefreshMode.ModeLabel = RefreshModeLabel(RefreshModeFull)
	full.RefreshMode.FullRefreshReason = ""
	if err := ValidateDeclarativeObject(full); err == nil || !strings.Contains(err.Error(), "全量刷新原因") {
		t.Fatalf("全量刷新原因必填校验失败：%v", err)
	}

	reinit := cloneDeclarativeObject(state.declaratives.byID["dt-growth-funnel"])
	reinit.RefreshMode.Reinitialized = true
	reinit.RefreshMode.ReinitializeReason = ""
	if err := ValidateDeclarativeObject(reinit); err == nil || !strings.Contains(err.Error(), "重新初始化") {
		t.Fatalf("重新初始化原因必填校验失败：%v", err)
	}

	missingBase := cloneDeclarativeObject(state.declaratives.byID["dt-growth-funnel"])
	missingBase.Dependencies.BaseTables = append(missingBase.Dependencies.BaseTables, DeclarativeDependency{Role: "base", Name: "unknown"})
	if err := ValidateDeclarativeObject(missingBase); err == nil || !strings.Contains(err.Error(), "assetId") {
		t.Fatalf("基表依赖来源校验失败：%v", err)
	}

	badFullRun := cloneDeclarativeObject(state.declaratives.byID["payment"])
	for index := range badFullRun.Refreshes {
		if badFullRun.Refreshes[index].Mode == RefreshModeFull {
			badFullRun.Refreshes[index].TriggerReason = " "
			break
		}
	}
	if err := ValidateDeclarativeObject(badFullRun); err == nil || !strings.Contains(err.Error(), "触发原因") {
		t.Fatalf("全量刷新记录的触发原因必填校验失败：%v", err)
	}

	badSkip := cloneDeclarativeObject(state.declaratives.byID["dt-growth-funnel"])
	for index := range badSkip.Refreshes {
		if badSkip.Refreshes[index].Result == RefreshResultSkipped {
			badSkip.Refreshes[index].SkipReason = " "
			break
		}
	}
	if err := ValidateDeclarativeObject(badSkip); err == nil || !strings.Contains(err.Error(), "跳过原因") {
		t.Fatalf("跳过原因必填校验失败：%v", err)
	}

	badFailure := cloneDeclarativeObject(state.declaratives.byID["starrocks-payment"])
	for index := range badFailure.Refreshes {
		if badFailure.Refreshes[index].Result == RefreshResultFailed {
			badFailure.Refreshes[index].ErrorExcerpt = " "
			break
		}
	}
	if err := ValidateDeclarativeObject(badFailure); err == nil || !strings.Contains(err.Error(), "错误摘录") {
		t.Fatalf("失败错误摘录必填校验失败：%v", err)
	}
}

// ---------------------------------------------------------------------------
// 一致性快照三态
// ---------------------------------------------------------------------------

func TestDeclarativeConsistencyGroupStates(t *testing.T) {
	state := NewState()
	dt := declarativeDetailForTest(t, state, "dt-growth-funnel")
	if dt.Consistency.GroupID != "cg-hourly-realtime" || dt.Consistency.MemberCount != 3 {
		t.Fatalf("整点实时一致快照组必须有 3 个成员：%+v", dt.Consistency)
	}
	if dt.Consistency.Status != ConsistencyStatusConsistent || dt.Consistency.ConsistentSnapshotAt == nil {
		t.Fatalf("整点实时一致快照组必须达成一致性：%+v", dt.Consistency)
	}
	if dt.Consistency.ConsistentCount != 3 || dt.Consistency.LaggingCount != 0 || dt.Consistency.MissingCount != 0 {
		t.Fatalf("达成一致时成员计数不正确：%+v", dt.Consistency)
	}
	if dt.Consistency.StatusLabel != "组内一致性已达成" {
		t.Errorf("一致性状态标签不正确：%q", dt.Consistency.StatusLabel)
	}
	for _, member := range dt.Consistency.Members {
		if member.State != ConsistencyMemberConsistent || member.LastRefreshAt == nil {
			t.Errorf("达成组内成员 %q 必须一致且有刷新时间：%+v", member.ObjectID, member)
		}
		if member.LastRefreshAt != nil && !member.LastRefreshAt.Equal(*dt.Consistency.ConsistentSnapshotAt) {
			t.Errorf("成员 %q 的刷新时间未对齐一致快照：%v vs %v", member.ObjectID, member.LastRefreshAt, dt.Consistency.ConsistentSnapshotAt)
		}
	}

	payment := declarativeDetailForTest(t, state, "payment")
	if payment.Consistency.GroupID != "cg-serving-layer" || payment.Consistency.MemberCount != 3 {
		t.Fatalf("分析服务层一致快照组必须有 3 个成员：%+v", payment.Consistency)
	}
	if payment.Consistency.Status != ConsistencyStatusPartial || payment.Consistency.ConsistentSnapshotAt != nil {
		t.Fatalf("分析服务层一致快照组必须是部分落后：%+v", payment.Consistency)
	}
	if payment.Consistency.ConsistentCount != 1 || payment.Consistency.LaggingCount != 1 || payment.Consistency.MissingCount != 1 {
		t.Fatalf("部分落后组的成员计数不正确：%+v", payment.Consistency)
	}
	if payment.Consistency.TargetSnapshotAt == nil {
		t.Error("部分落后组必须给出目标快照时间")
	}

	customer := declarativeDetailForTest(t, state, "customer-360-daily")
	if customer.Consistency.State != DataStateNotCollected || customer.Consistency.Status != ConsistencyStatusNotCollected {
		t.Fatalf("暂停对象自身的一致性必须是未采集：%+v", customer.Consistency)
	}
	if declarativeSummaryForTest(t, state, "customer-360-daily").ConsistencyStatus != ConsistencyStatusNotCollected {
		t.Error("暂停对象的列表一致性状态必须是 not-collected")
	}
}

// ---------------------------------------------------------------------------
// 刷新历史聚合与成本
// ---------------------------------------------------------------------------

func TestDeclarativeRefreshHistoryAggregationAndCost(t *testing.T) {
	state := NewState()
	warehouseIDs := map[string]bool{}
	for _, warehouse := range state.Warehouses().Items {
		warehouseIDs[warehouse.ID] = true
	}
	for _, object := range state.declaratives.objects {
		if object.Status == DeclarativeStatusPaused {
			if object.RefreshSummary.State != DataStateNotCollected || len(object.Refreshes) != 0 {
				t.Errorf("暂停对象 %q 的刷新历史必须是未采集：%+v", object.ID, object.RefreshSummary)
			}
			if object.Costs.State != DataStateNotCollected {
				t.Errorf("暂停对象 %q 的成本必须是未采集", object.ID)
			}
			continue
		}
		summary := object.RefreshSummary
		if summary.State != DataStateCollected || summary.RunCount != len(object.Refreshes) {
			t.Fatalf("对象 %q 的刷新历史聚合不正确：%+v", object.ID, summary)
		}
		if count := assertDemoDeclarativeEvidenceTree(t, "runs:"+object.ID, object.Refreshes); count < len(object.Refreshes) {
			t.Errorf("对象 %q 的刷新记录证据不足：%d < %d", object.ID, count, len(object.Refreshes))
		}
		var rows, bytes int64
		var cost float64
		counts := map[RefreshResult]int{}
		for index, run := range object.Refreshes {
			counts[run.Result]++
			rows += run.RowsProcessed
			bytes += run.BytesProcessed
			cost += run.EstimatedCost
			if index > 0 && run.StartedAt.After(object.Refreshes[index-1].StartedAt) {
				t.Errorf("对象 %q 的刷新历史必须按时间从新到旧排列", object.ID)
			}
			if !warehouseIDs[run.WarehouseID] {
				t.Errorf("刷新 %q 引用了不存在的 Warehouse %q", run.RefreshID, run.WarehouseID)
			}
			if run.CostBasis != CostBasisEstimate || run.BillingStatus != CostBasisBillingStatus(CostBasisEstimate) || !run.IsEstimate {
				t.Errorf("刷新成本必须是估算口径且非账单：%+v", run)
			}
			if strings.TrimSpace(run.ModeReason) == "" || strings.TrimSpace(run.TriggerReason) == "" {
				t.Errorf("刷新 %q 必须说明模式原因与触发原因", run.RefreshID)
			}
			if strings.TrimSpace(run.InputSnapshot) == "" || strings.TrimSpace(run.OutputSnapshot) == "" {
				t.Errorf("刷新 %q 必须记录输入与输出 snapshot", run.RefreshID)
			}
			if run.Result == RefreshResultSkipped {
				if run.EstimatedCost != 0 || run.RowsProcessed != 0 || strings.TrimSpace(run.SkipReason) == "" {
					t.Errorf("跳过的刷新必须是零成本并说明原因：%+v", run)
				}
			}
			if run.Result == RefreshResultFailed && strings.TrimSpace(run.ErrorExcerpt) == "" {
				t.Errorf("失败刷新必须带错误摘录：%+v", run)
			}
		}
		if summary.SucceededRuns != counts[RefreshResultSucceeded] || summary.FailedRuns != counts[RefreshResultFailed] || summary.SkippedRuns != counts[RefreshResultSkipped] {
			t.Errorf("对象 %q 的结果计数不正确：%+v vs %+v", object.ID, summary, counts)
		}
		if summary.TotalRowsProcessed != rows || summary.TotalBytesProcessed != bytes {
			t.Errorf("对象 %q 的行数 / 字节聚合不正确：%+v", object.ID, summary)
		}
		costs := object.Costs
		if costs.State != DataStateCollected {
			t.Fatalf("对象 %q 的成本必须已采集：%+v", object.ID, costs)
		}
		if costs.TotalEstimatedCost != cost {
			t.Errorf("对象 %q 的总成本 %v 不等于逐次求和 %v", object.ID, costs.TotalEstimatedCost, cost)
		}
		if costs.RunCount != summary.RunCount {
			t.Errorf("对象 %q 的成本刷新次数与历史不一致", object.ID)
		}
		if costs.RunCount > 0 && costs.AverageEstimatedCost != cost/float64(costs.RunCount) {
			t.Errorf("对象 %q 的平均成本不正确：%v", object.ID, costs.AverageEstimatedCost)
		}
		if costs.CostBasis != CostBasisEstimate || costs.BillingStatus != CostBasisBillingStatus(CostBasisEstimate) || !costs.IsEstimate {
			t.Errorf("对象 %q 的成本必须是估算口径且非账单：%+v", object.ID, costs)
		}
		if err := costs.Attribution.Validate(); err != nil {
			t.Errorf("对象 %q 的成本归集不完整：%v", object.ID, err)
		}
	}

	// payment 的全量刷新与成本聚合。
	payment := declarativeDetailForTest(t, state, "payment")
	if payment.RefreshSummary.FailedRuns != 0 || payment.RefreshSummary.SucceededRuns < 3 {
		t.Errorf("payment 的刷新历史不正确：%+v", payment.RefreshSummary)
	}
	if payment.Costs.TotalEstimatedCost <= 0 || payment.Costs.LastRefreshCost <= 0 {
		t.Errorf("payment 的全量刷新必须有成本：%+v", payment.Costs)
	}
	if payment.RefreshMode.FullRefreshReason == "" {
		t.Error("全量模式必须给出全量原因")
	}

	// 刷新历史 limit 与未知对象。
	collection, err := state.DeclarativeRefreshes("dt-growth-funnel", 2)
	if err != nil || collection.State != DataStateCollected || len(collection.Items) != 2 {
		t.Fatalf("limit=2 必须只返回 2 条：%+v %v", collection, err)
	}
	if _, err := state.DeclarativeRefreshes("dt-growth-funnel", 0); !errors.Is(err, ErrDeclarativeQueryInvalid) {
		t.Errorf("limit=0 必须返回查询错误：%v", err)
	}
}

// ---------------------------------------------------------------------------
// 冻结与回填状态机
// ---------------------------------------------------------------------------

func TestDeclarativeBackfillStateMachine(t *testing.T) {
	valid := [][2]DeclarativeBackfillStatus{
		{DeclarativeBackfillNone, DeclarativeBackfillPendingApproval},
		{DeclarativeBackfillPendingApproval, DeclarativeBackfillRunning},
		{DeclarativeBackfillPendingApproval, DeclarativeBackfillRejected},
		{DeclarativeBackfillRunning, DeclarativeBackfillCompleted},
	}
	for _, pair := range valid {
		if !ValidDeclarativeBackfillTransition(pair[0], pair[1]) {
			t.Errorf("合法回填转换被拒绝：%s → %s", pair[0], pair[1])
		}
	}
	invalid := [][2]DeclarativeBackfillStatus{
		{DeclarativeBackfillNone, DeclarativeBackfillRunning},
		{DeclarativeBackfillNone, DeclarativeBackfillCompleted},
		{DeclarativeBackfillPendingApproval, DeclarativeBackfillCompleted},
		{DeclarativeBackfillRunning, DeclarativeBackfillRejected},
		{DeclarativeBackfillCompleted, DeclarativeBackfillRunning},
		{DeclarativeBackfillRejected, DeclarativeBackfillPendingApproval},
	}
	for _, pair := range invalid {
		if ValidDeclarativeBackfillTransition(pair[0], pair[1]) {
			t.Errorf("非法回填转换被接受：%s → %s", pair[0], pair[1])
		}
	}

	state := NewState()
	orders := declarativeDetailForTest(t, state, "orders")
	if orders.FreezeBackfill.Status != DeclarativeBackfillPendingApproval {
		t.Fatalf("orders 必须是待审批回填：%+v", orders.FreezeBackfill)
	}
	if orders.FreezeBackfill.ProcessedPartitions != 0 || orders.FreezeBackfill.TotalPartitions <= 0 {
		t.Errorf("待审批回填进度不正确：%+v", orders.FreezeBackfill)
	}
	if orders.FreezeBackfill.Range.Kind == "" || strings.TrimSpace(orders.FreezeBackfill.Range.Text) == "" {
		t.Errorf("冻结范围必须写明口径：%+v", orders.FreezeBackfill.Range)
	}
	if strings.TrimSpace(orders.FreezeBackfill.IdempotencyNote) == "" {
		t.Error("回填必须给出幂等说明")
	}
	payment := declarativeDetailForTest(t, state, "payment")
	if payment.FreezeBackfill.Status != DeclarativeBackfillCompleted || payment.FreezeBackfill.ProgressPercent == nil || *payment.FreezeBackfill.ProgressPercent != 100 {
		t.Errorf("payment 的已完成回填状态不正确：%+v", payment.FreezeBackfill)
	}
	customer := declarativeDetailForTest(t, state, "customer-360-daily")
	if customer.FreezeBackfill.State != DataStateNotCollected {
		t.Errorf("暂停对象的冻结与回填必须是未采集：%+v", customer.FreezeBackfill)
	}
}

// ---------------------------------------------------------------------------
// 申请校验与「永不执行」
// ---------------------------------------------------------------------------

func TestDeclarativeRequestValidationAndNeverExecuted(t *testing.T) {
	state := NewState()
	server := httptest.NewServer(NewHandler(state, ""))
	defer server.Close()

	before := declarativeDetailForTest(t, state, "dt-growth-funnel")
	beforeRunCount := len(state.declaratives.byID["dt-growth-funnel"].Refreshes)
	beforeInventory := declarativeDetailForTest(t, state, "inventory")

	response, body := declarativePostJSON(t, server, "/api/v1/declarative/dt-growth-funnel/requests", `{"action":"refresh","reason":"核对漏斗口径"}`)
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("合法刷新申请必须返回 201：%d %s", response.StatusCode, body)
	}
	if got := response.Header.Get("X-LakeView-Execution"); got != "not-executed" {
		t.Errorf("申请必须声明未执行，得到 X-LakeView-Execution=%q", got)
	}
	var refreshRecord Record[DeclarativeRequest]
	if err := json.Unmarshal(body, &refreshRecord); err != nil {
		t.Fatal(err)
	}
	if refreshRecord.State != DataStateCollected || refreshRecord.Value == nil {
		t.Fatalf("申请登记应返回 collected：%s", body)
	}
	refreshRequest := refreshRecord.Value
	if !refreshRequest.RequiresApproval || refreshRequest.Executed || refreshRequest.State != DeclarativeRequestStatePending {
		t.Fatalf("刷新申请状态不正确：%+v", refreshRequest)
	}
	if refreshRequest.Impact.DownstreamCount != 4 || refreshRequest.Impact.EstimatedCost == nil {
		t.Fatalf("刷新申请影响范围不正确：%+v", refreshRequest.Impact)
	}
	if len(refreshRequest.RiskNotes) < 3 {
		t.Errorf("刷新申请必须给出风险提示：%+v", refreshRequest.RiskNotes)
	}
	assertDemoDeclarativeEvidence(t, "refreshRequest.evidence", refreshRequest.Evidence)

	response, body = declarativePostJSON(t, server, "/api/v1/declarative/dt-growth-funnel/requests", `{"action":"pause","reason":"上游埋点版本切换"}`)
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("合法暂停申请必须返回 201：%d %s", response.StatusCode, body)
	}
	if got := response.Header.Get("X-LakeView-Execution"); got != "not-executed" {
		t.Errorf("暂停申请必须声明未执行，得到 %q", got)
	}

	response, body = declarativePostJSON(t, server, "/api/v1/declarative/customer-360-daily/requests", `{"action":"resume","reason":"客户 360 恢复日更"}`)
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("合法恢复申请必须返回 201：%d %s", response.StatusCode, body)
	}
	var resumeRecord Record[DeclarativeRequest]
	if err := json.Unmarshal(body, &resumeRecord); err != nil {
		t.Fatal(err)
	}
	if resumeRecord.Value == nil || resumeRecord.Value.Impact.EstimatedCost != nil {
		t.Fatalf("暂停对象未采集成本时，申请成本估算必须为 null：%+v", resumeRecord.Value)
	}
	if resumeRecord.Value.Impact.DownstreamCount != 1 {
		t.Errorf("暂停对象的下游影响数不正确：%+v", resumeRecord.Value.Impact)
	}

	badRequests := []struct {
		path string
		body string
	}{
		{"/api/v1/declarative/dt-growth-funnel/requests", `{"action":"rewind","reason":"x"}`},
		{"/api/v1/declarative/dt-growth-funnel/requests", `{"action":"refresh","reason":"x","executed":true}`},
		{"/api/v1/declarative/customer-360-daily/requests", `{"action":"refresh","reason":"x"}`},
		{"/api/v1/declarative/dt-growth-funnel/requests", `{"action":"resume","reason":"x"}`},
		{"/api/v1/declarative/customer-360-daily/requests", `{"action":"pause","reason":"x"}`},
		{"/api/v1/declarative/inventory/requests", `{"action":"refresh","reason":"x"}`},
		{"/api/v1/declarative/dt-growth-funnel/requests", `{"action":"pause","reason":"` + strings.Repeat("x", DeclarativeMaxReasonRunes+1) + `"}`},
		{"/api/v1/declarative/missing/requests", `{"action":"refresh","reason":"x"}`},
	}
	for _, bad := range badRequests {
		response, body := declarativePostJSON(t, server, bad.path, bad.body)
		if strings.Contains(bad.path, "missing") {
			if response.StatusCode != http.StatusNotFound {
				t.Errorf("未知对象的申请应返回 404，得到 %d：%s", response.StatusCode, body)
			}
			continue
		}
		if response.StatusCode != http.StatusBadRequest {
			t.Errorf("%s 的非法申请应返回 400，得到 %d：%s", bad.body, response.StatusCode, body)
		}
	}

	// 申请只登记，不改变对象状态或刷新历史。
	after := declarativeDetailForTest(t, state, "dt-growth-funnel")
	if after.Object.Status != before.Object.Status {
		t.Errorf("申请改变了对象状态：%q → %q", before.Object.Status, after.Object.Status)
	}
	if after.Schedule.LastRefreshAt == nil || before.Schedule.LastRefreshAt == nil || !after.Schedule.LastRefreshAt.Equal(*before.Schedule.LastRefreshAt) {
		t.Error("申请改变了上次刷新时间")
	}
	if len(state.declaratives.byID["dt-growth-funnel"].Refreshes) != beforeRunCount {
		t.Error("申请改变了刷新历史")
	}
	if !declarativeDetailForTest(t, state, "inventory").Schedule.RefreshInProgress || !beforeInventory.Schedule.RefreshInProgress {
		t.Error("申请改变了 inventory 的刷新进行中状态")
	}
	requests := state.DeclarativeRequests()
	if len(requests) != 3 {
		t.Fatalf("应只登记 3 条合法申请，得到 %d", len(requests))
	}
	for _, request := range requests {
		if request.Executed || !request.RequiresApproval || request.State != DeclarativeRequestStatePending {
			t.Errorf("已登记申请必须是 pending + 未执行：%+v", request)
		}
		if request.Impact.ImpactEvaluated != true {
			t.Errorf("申请影响必须已评估：%+v", request.Impact)
		}
	}
}

// ---------------------------------------------------------------------------
// 与既有血缘节点一致性
// ---------------------------------------------------------------------------

func TestDeclarativeLineageConsistency(t *testing.T) {
	state := NewState()
	if state.lineage == nil {
		t.Fatal("测试前置条件不满足：需要演示血缘图")
	}
	for _, object := range state.declaratives.objects {
		node, ok := state.lineage.nodes[object.ID]
		if !ok {
			t.Errorf("声明式对象 %q 在演示血缘图中没有节点", object.ID)
			continue
		}
		wantKind := declarativeLineageKindFor(object.Type)
		if node.Kind != wantKind {
			t.Errorf("对象 %q 类型 %q 对应的血缘类型应为 %q，得到 %q", object.ID, object.Type, wantKind, node.Kind)
		}
		if object.Type == DeclarativeTypeDynamicTable && node.Kind != LineageKindDynamicTable {
			t.Errorf("动态表 %q 必须与血缘 dynamic-table 节点一致", object.ID)
		}
		if object.Type == DeclarativeTypeMaterializedView && node.Kind != LineageKindMaterializedView {
			t.Errorf("物化视图 %q 必须与血缘 materialized-view 节点一致", object.ID)
		}
		// 基表依赖必须对应真实的入边。
		for _, dependency := range object.Dependencies.BaseTables {
			if dependency.AssetID == "" && dependency.ExternalTable == "" {
				t.Errorf("对象 %q 的基表依赖 %q 缺少 assetId 或外部表名", object.ID, dependency.ID)
			}
			// 没有血缘类型的依赖是 SQL 引用但未进入演示血缘图的外部表；跳过边校验。
			if dependency.LineageNodeKind == "" {
				continue
			}
			if _, exists := state.lineage.nodes[dependency.ID]; !exists {
				t.Errorf("对象 %q 的基表依赖 %q 不在演示血缘图中", object.ID, dependency.ID)
				continue
			}
			found := false
			for _, edgeIndex := range state.lineage.tableOut[dependency.ID] {
				if state.lineage.tableEdges[edgeIndex].ToNodeID == object.ID {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("对象 %q 的基表依赖 %q 在血缘图中没有指向该对象的边", object.ID, dependency.ID)
			}
		}
		// 下游依赖必须对应真实的出边。
		for _, dependency := range object.Dependencies.Downstream {
			if dependency.LineageNodeKind == "" || dependency.ID == "" {
				t.Errorf("对象 %q 的下游依赖缺少血缘节点：%+v", object.ID, dependency)
				continue
			}
			found := false
			for _, edgeIndex := range state.lineage.tableOut[object.ID] {
				if state.lineage.tableEdges[edgeIndex].ToNodeID == dependency.ID {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("对象 %q 在血缘图中没有指向下游 %q 的边", object.ID, dependency.ID)
			}
		}
		if object.ID == "starrocks-payment" && object.Type != DeclarativeTypeStreamingTable {
			t.Errorf("starrocks-payment 应为 streaming-table")
		}
	}
	payment := declarativeDetailForTest(t, state, "payment")
	if payment.Dependencies.MaskedDownstreamCount != 1 {
		t.Errorf("payment 必须保留 1 个被遮罩下游：%+v", payment.Dependencies)
	}
	masked := false
	for _, dependency := range payment.Dependencies.Downstream {
		if dependency.Masked {
			masked = true
			if dependency.Name == "权限受限节点" && dependency.MaskReason == "" {
				t.Error("遮罩下游必须说明原因")
			}
		}
	}
	if !masked {
		t.Error("payment 的下游必须包含权限遮罩节点")
	}
	dt := declarativeDetailForTest(t, state, "dt-growth-funnel")
	if dt.Dependencies.DownstreamCount != 4 {
		t.Errorf("dt-growth-funnel 必须有 4 个直接下游：%+v", dt.Dependencies)
	}
	for _, kind := range []LineageNodeKind{LineageKindDashboard, LineageKindModel, LineageKindFeature, LineageKindAgent} {
		found := false
		for _, dependency := range dt.Dependencies.Downstream {
			if dependency.LineageNodeKind == kind {
				found = true
			}
		}
		if !found {
			t.Errorf("dt-growth-funnel 缺少 %q 类型下游", kind)
		}
	}
}

// ---------------------------------------------------------------------------
// 接口状态码与载荷
// ---------------------------------------------------------------------------

func TestDeclarativeEndpointsStatusAndStates(t *testing.T) {
	state := NewState()
	server := httptest.NewServer(NewHandler(state, ""))
	defer server.Close()

	var list Collection[DeclarativeObjectSummary]
	if status, _ := declarativeGetJSON(t, server, "/api/v1/declarative", &list); status != http.StatusOK {
		t.Fatalf("对象列表必须返回 200，得到 %d", status)
	}
	if list.State != DataStateCollected || len(list.Items) < 6 {
		t.Fatalf("对象列表载荷不正确：%+v", list)
	}

	var detail Record[DeclarativeDetail]
	if status, _ := declarativeGetJSON(t, server, "/api/v1/declarative/payment", &detail); status != http.StatusOK {
		t.Fatalf("对象详情必须返回 200，得到 %d", status)
	}
	if detail.State != DataStateCollected || detail.Value == nil || detail.Value.Definition.SQL == "" {
		t.Fatalf("对象详情载荷不正确：%+v", detail)
	}

	var missing Record[DeclarativeDetail]
	if status, _ := declarativeGetJSON(t, server, "/api/v1/declarative/does-not-exist", &missing); status != http.StatusNotFound {
		t.Fatalf("未知对象必须返回 404，得到 %d", status)
	}
	if missing.State != DataStateNotConnected || missing.Value != nil || strings.TrimSpace(missing.Reason) == "" {
		t.Fatalf("未知对象必须是 404 + not-connected + 原因：%+v", missing)
	}

	var runs Collection[RefreshRun]
	if status, _ := declarativeGetJSON(t, server, "/api/v1/declarative/dt-growth-funnel/refreshes?limit=2", &runs); status != http.StatusOK {
		t.Fatalf("刷新历史必须返回 200，得到 %d", status)
	}
	if runs.State != DataStateCollected || len(runs.Items) != 2 {
		t.Fatalf("limit=2 的刷新历史不正确：%+v", runs)
	}
	for _, limit := range []string{"0", "51", "abc", "-1"} {
		if status, _ := declarativeGetJSON(t, server, "/api/v1/declarative/dt-growth-funnel/refreshes?limit="+limit, nil); status != http.StatusBadRequest {
			t.Errorf("limit=%s 必须返回 400，得到 %d", limit, status)
		}
	}
	var missingRuns Collection[RefreshRun]
	if status, _ := declarativeGetJSON(t, server, "/api/v1/declarative/does-not-exist/refreshes", &missingRuns); status != http.StatusNotFound {
		t.Fatalf("未知对象的刷新历史必须返回 404，得到 %d", status)
	}
	if missingRuns.State != DataStateNotConnected {
		t.Fatalf("未知对象的刷新历史必须是 not-connected：%+v", missingRuns)
	}
	var pausedRuns Collection[RefreshRun]
	if status, _ := declarativeGetJSON(t, server, "/api/v1/declarative/customer-360-daily/refreshes", &pausedRuns); status != http.StatusOK {
		t.Fatalf("暂停对象的刷新历史必须返回 200，得到 %d", status)
	}
	if pausedRuns.State != DataStateNotCollected || len(pausedRuns.Items) != 0 || strings.TrimSpace(pausedRuns.Reason) == "" {
		t.Fatalf("暂停对象的刷新历史必须是 not-collected + 原因：%+v", pausedRuns)
	}
}

// ---------------------------------------------------------------------------
// camelCase 契约与 SSE 隔离
// ---------------------------------------------------------------------------

func TestDeclarativeJSONUsesCamelCaseContract(t *testing.T) {
	state := NewState()
	summary := declarativeSummaryForTest(t, state, "dt-growth-funnel")
	summaryPayload, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	var decodedSummary map[string]any
	if err := json.Unmarshal(summaryPayload, &decodedSummary); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decodedSummary, "declarativeObjectSummary",
		"id", "name", "type", "typeLabel", "namespace", "owner", "environment", "status", "statusLabel",
		"targetLagSeconds", "targetLagText", "targetLag", "targetLagSource", "actualLagSeconds", "actualLagSource",
		"freshnessState", "freshnessViolated", "freshnessThresholdText", "refreshMode", "refreshModeLabel",
		"consistencyGroupId", "consistencyGroupName", "consistencyStatus", "lastRefreshAt", "nextRefreshAt",
		"refreshInProgress", "lineageNodeId", "lineageNodeKind", "note", "evidence",
	)
	assertNoSnakeCaseKeys(t, decodedSummary, "declarativeObjectSummary")

	detail := declarativeDetailForTest(t, state, "payment")
	detailPayload, err := json.Marshal(detail)
	if err != nil {
		t.Fatal(err)
	}
	var decodedDetail map[string]any
	if err := json.Unmarshal(detailPayload, &decodedDetail); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decodedDetail, "declarativeDetail",
		"object", "freshness", "definition", "dependencies", "refreshMode", "schedule", "failure",
		"consistency", "freezeBackfill", "costs", "refreshSummary", "note", "evidence",
	)
	assertNoSnakeCaseKeys(t, decodedDetail, "declarativeDetail")

	freshness, _ := decodedDetail["freshness"].(map[string]any)
	requireJSONKeys(t, freshness, "declarativeDetail.freshness",
		"state", "targetLagSeconds", "targetLagText", "targetLagSource", "actualLagSeconds",
		"actualLagSource", "violated", "thresholdText", "lastSuccessfulRefreshAt", "note", "evidence",
	)
	refreshMode, _ := decodedDetail["refreshMode"].(map[string]any)
	requireJSONKeys(t, refreshMode, "declarativeDetail.refreshMode",
		"mode", "modeLabel", "reason", "fullRefreshReason", "reinitialized", "lastFullRefreshAt", "note", "evidence",
	)
	schedule, _ := decodedDetail["schedule"].(map[string]any)
	requireJSONKeys(t, schedule, "declarativeDetail.schedule",
		"state", "lastRefreshAt", "lastRefreshResult", "lastRefreshResultLabel", "lastDurationMs",
		"nextRefreshAt", "nextRefreshSource", "refreshInProgress", "currentRefreshNote", "note", "evidence",
	)
	consistency, _ := decodedDetail["consistency"].(map[string]any)
	requireJSONKeys(t, consistency, "declarativeDetail.consistency",
		"state", "groupId", "groupName", "status", "statusLabel", "consistentSnapshotAt", "targetSnapshotAt",
		"members", "memberCount", "consistentCount", "laggingCount", "missingCount", "snapshotSource", "note", "evidence",
	)
	backfill, _ := decodedDetail["freezeBackfill"].(map[string]any)
	requireJSONKeys(t, backfill, "declarativeDetail.freezeBackfill",
		"state", "status", "statusLabel", "range", "progressPercent", "processedPartitions",
		"totalPartitions", "idempotencyNote", "note", "evidence",
	)
	costs, _ := decodedDetail["costs"].(map[string]any)
	requireJSONKeys(t, costs, "declarativeDetail.costs",
		"state", "currency", "totalEstimatedCost", "averageEstimatedCost", "lastRefreshCost", "runCount",
		"rowsProcessed", "bytesProcessed", "costBasis", "costBasisLabel", "billingStatus", "isEstimate",
		"attribution", "window", "note", "evidence",
	)

	collection, err := state.DeclarativeRefreshes("dt-growth-funnel", 1)
	if err != nil || len(collection.Items) != 1 {
		t.Fatalf("读取刷新历史失败：%v %+v", err, collection)
	}
	runPayload, err := json.Marshal(collection.Items[0])
	if err != nil {
		t.Fatal(err)
	}
	var decodedRun map[string]any
	if err := json.Unmarshal(runPayload, &decodedRun); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decodedRun, "refreshRun",
		"refreshId", "objectId", "mode", "modeLabel", "modeReason", "trigger", "triggerLabel", "triggerReason",
		"startedAt", "endedAt", "durationMs", "rowsProcessed", "bytesProcessed", "warehouseId", "warehouseName",
		"estimatedCost", "currency", "costBasis", "costBasisLabel", "billingStatus", "isEstimate",
		"costEstimateNote", "result", "resultLabel", "inputSnapshot", "outputSnapshot", "reinitialized", "evidence",
	)
	assertNoSnakeCaseKeys(t, decodedRun, "refreshRun")

	requestRecord, err := state.CreateDeclarativeRequest("dt-growth-funnel", DeclarativeRequestInput{Action: DeclarativeRequestRefresh, Reason: "口径复核"})
	if err != nil {
		t.Fatal(err)
	}
	requestPayload, err := json.Marshal(requestRecord)
	if err != nil {
		t.Fatal(err)
	}
	var decodedRequest map[string]any
	if err := json.Unmarshal(requestPayload, &decodedRequest); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decodedRequest, "declarativeRequest",
		"requestId", "objectId", "objectName", "action", "actionLabel", "reason", "requestedAt",
		"requiresApproval", "executed", "state", "impact", "riskNotes", "note", "evidence",
	)
	impact, _ := decodedRequest["impact"].(map[string]any)
	requireJSONKeys(t, impact, "declarativeRequest.impact",
		"action", "actionLabel", "downstreamCount", "downstreamNames", "maskedDownstreamCount",
		"nextRefreshAt", "nextRefreshNote", "estimatedCost", "estimatedRows", "estimatedDurationMs",
		"costNote", "impactEvaluated", "impactNote", "evidence",
	)
	assertNoSnakeCaseKeys(t, decodedRequest, "declarativeRequest")
}

func TestDeclarativeStaysOutOfRealtimeSnapshot(t *testing.T) {
	payload, err := json.Marshal(NewState().Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, leaked := range []string{
		`"declarative"`, `"actualLagSeconds"`, `"targetLag"`, `"consistencyGroup"`,
		`"refreshMode"`, `"refreshSummary"`, `"freezeBackfill"`, `"refreshes"`,
	} {
		if strings.Contains(text, leaked) {
			t.Fatalf("2 秒 SSE 快照不应携带声明式刷新域字段 %s", leaked)
		}
	}
}

// ---------------------------------------------------------------------------
// 深拷贝
// ---------------------------------------------------------------------------

func TestDeclarativeDeepCopyProtectsDemoState(t *testing.T) {
	state := NewState()
	first := declarativeDetailForTest(t, state, "payment")
	if len(first.Dependencies.BaseTables) == 0 || len(first.Consistency.Members) == 0 {
		t.Fatal("测试前置条件不满足：需要基表依赖与一致性成员")
	}
	first.Definition.SQL = "mutated"
	first.Dependencies.BaseTables[0].Name = "mutated"
	first.Consistency.Members[0].Name = "mutated"
	first.FreezeBackfill.Range.Partitions[0] = "mutated"
	if first.Costs.Attribution.Project != "" {
		first.Costs.Attribution.Project = "mutated"
	}
	second := declarativeDetailForTest(t, state, "payment")
	if second.Definition.SQL == "mutated" || second.Dependencies.BaseTables[0].Name == "mutated" || second.Consistency.Members[0].Name == "mutated" || second.FreezeBackfill.Range.Partitions[0] == "mutated" || second.Costs.Attribution.Project == "mutated" {
		t.Error("详情读取必须返回深拷贝")
	}

	runs, err := state.DeclarativeRefreshes("payment", 2)
	if err != nil || len(runs.Items) == 0 {
		t.Fatalf("读取刷新历史失败：%v", err)
	}
	runs.Items[0].ModeReason = "mutated"
	again, err := state.DeclarativeRefreshes("payment", 2)
	if err != nil || len(again.Items) == 0 {
		t.Fatalf("再次读取刷新历史失败：%v", err)
	}
	if again.Items[0].ModeReason == "mutated" {
		t.Error("刷新历史读取必须返回副本")
	}

	requests := state.DeclarativeRequests()
	if len(requests) > 0 {
		requests[0].Note = "mutated"
		if state.DeclarativeRequests()[0].Note == "mutated" {
			t.Error("申请读取必须返回副本")
		}
	}
	created, err := state.CreateDeclarativeRequest("dt-growth-funnel", DeclarativeRequestInput{Action: DeclarativeRequestRefresh, Reason: "深拷贝测试"})
	if err != nil {
		t.Fatalf("登记申请失败：%v", err)
	}
	created.RiskNotes[0] = "mutated"
	created.Impact.DownstreamNames[0] = "mutated"
	stored := state.DeclarativeRequests()
	if len(stored) == 0 || stored[0].RiskNotes[0] == "mutated" || stored[0].Impact.DownstreamNames[0] == "mutated" {
		t.Error("申请返回或读取必须深拷贝风险提示与下游名称")
	}
}
