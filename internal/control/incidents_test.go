package control

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// 辅助函数
// ---------------------------------------------------------------------------

func incidentSummariesForTest(t *testing.T, state *State) []IncidentSummary {
	t.Helper()
	items := state.IncidentSummaries()
	if len(items) == 0 {
		t.Fatal("事故演示数据不能为空")
	}
	return items
}

func incidentDetailForTest(t *testing.T, state *State, id string) IncidentDetail {
	t.Helper()
	record, err := state.IncidentDetailByID(id)
	if err != nil {
		t.Fatalf("IncidentDetailByID(%q) 失败：%v", id, err)
	}
	if record.State != DataStateCollected || record.Value == nil {
		t.Fatalf("事故 %q 的详情必须是 collected：%+v", id, record)
	}
	return *record.Value
}

func sliListForTest(t *testing.T, state *State) []SLI {
	t.Helper()
	collection := state.SLIs()
	if collection.State != DataStateCollected || len(collection.Items) == 0 {
		t.Fatalf("SLI 集合必须是 collected 且非空：%+v", collection)
	}
	return collection.Items
}

func alertListForTest(t *testing.T, state *State) []AlertRule {
	t.Helper()
	collection := state.AlertRules()
	if collection.State != DataStateCollected || len(collection.Items) == 0 {
		t.Fatalf("告警集合必须是 collected 且非空：%+v", collection)
	}
	return collection.Items
}

func findSLI(t *testing.T, items []SLI, id string) SLI {
	t.Helper()
	for _, item := range items {
		if item.ID == id {
			return item
		}
	}
	t.Fatalf("未找到 SLI %q", id)
	return SLI{}
}

func findAlert(t *testing.T, items []AlertRule, id string) AlertRule {
	t.Helper()
	for _, item := range items {
		if item.ID == id {
			return item
		}
	}
	t.Fatalf("未找到告警规则 %q", id)
	return AlertRule{}
}

func findIncidentSummary(t *testing.T, items []IncidentSummary, id string) IncidentSummary {
	t.Helper()
	for _, item := range items {
		if item.ID == id {
			return item
		}
	}
	t.Fatalf("未找到事故 %q", id)
	return IncidentSummary{}
}

func assertDemoIncidentEvidence(t *testing.T, name string, meta EvidenceMeta) {
	t.Helper()
	if !meta.Valid() || meta.Origin != OriginDemo {
		t.Errorf("%s 必须是合法的 demo 证据：%+v", name, meta)
	}
	if meta.Source != IncidentDemoSource {
		t.Errorf("%s 的 source 必须是 %q，得到 %q", name, IncidentDemoSource, meta.Source)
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

// assertDemoIncidentEvidenceTree 递归校验载荷中的每一个证据对象。
func assertDemoIncidentEvidenceTree(t *testing.T, label string, value any) int {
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
					t.Errorf("%s.origin = %q，事故演示域必须是 demo", path, origin)
				}
				if source != IncidentDemoSource {
					t.Errorf("%s.source = %q，期望 %q", path, source, IncidentDemoSource)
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
				walk(child, path+"["+strconv.Itoa(index)+"]")
			}
		}
	}
	walk(decoded, label)
	return count
}

func incidentGetJSON(t *testing.T, server *httptest.Server, path string, target any) (int, []byte) {
	t.Helper()
	return deploymentGetJSON(t, server, path, target)
}

func incidentPostJSON(t *testing.T, server *httptest.Server, path, body string) (*http.Response, []byte) {
	t.Helper()
	return deploymentPostJSON(t, server, path, body)
}

// ---------------------------------------------------------------------------
// 演示覆盖与证据口径
// ---------------------------------------------------------------------------

func TestIncidentDemoCoverageAndEvidence(t *testing.T) {
	state := NewState()

	slis := sliListForTest(t, state)
	if len(slis) < 4 {
		t.Fatalf("至少需要 4 条 SLI，得到 %d", len(slis))
	}
	statuses := map[SLIStatus]int{}
	budgetStates := map[ErrorBudgetState]int{}
	evidenceCount := 0
	for _, sli := range slis {
		assertDemoIncidentEvidence(t, sli.ID, sli.Evidence)
		assertDemoIncidentEvidence(t, sli.ID+".errorBudget", sli.Budget.Evidence)
		evidenceCount += assertDemoIncidentEvidenceTree(t, "sli:"+sli.ID, sli)
		statuses[sli.Status]++
		budgetStates[sli.Budget.State]++
	}
	for _, want := range []SLIStatus{SLIStatusMet, SLIStatusAtRisk, SLIStatusNotCollected} {
		if statuses[want] == 0 {
			t.Errorf("演示 SLI 至少需要一条状态为 %q，当前分布 %v", want, statuses)
		}
	}
	for _, want := range []ErrorBudgetState{ErrorBudgetCalculated, ErrorBudgetInsufficientSample, ErrorBudgetNotCollected} {
		if budgetStates[want] == 0 {
			t.Errorf("演示错误预算至少需要一条状态为 %q，当前分布 %v", want, budgetStates)
		}
	}

	alerts := alertListForTest(t, state)
	if len(alerts) < 6 {
		t.Fatalf("至少需要 6 条告警规则，得到 %d", len(alerts))
	}
	alertStatuses := map[AlertStatus]int{}
	notificationStates := map[AlertNotificationState]int{}
	silencedWithReason := 0
	for _, rule := range alerts {
		assertDemoIncidentEvidence(t, rule.ID, rule.Evidence)
		evidenceCount += assertDemoIncidentEvidenceTree(t, "alert:"+rule.ID, rule)
		alertStatuses[rule.Status]++
		if rule.Status == AlertStatusSilenced && len(rule.SilencedBy) > 0 && strings.TrimSpace(rule.SilencedBy[0].Reason) != "" {
			silencedWithReason++
		}
		for _, notification := range rule.Notifications {
			notificationStates[notification.State]++
			if err := ValidAlertNotification(notification); err != nil {
				t.Errorf("告警规则 %q 的通知不自洽：%v", rule.ID, err)
			}
		}
	}
	for _, want := range []AlertStatus{AlertStatusFiring, AlertStatusSilenced, AlertStatusPending} {
		if alertStatuses[want] == 0 {
			t.Errorf("演示告警至少需要一条状态为 %q，当前分布 %v", want, alertStatuses)
		}
	}
	if alertStatuses[AlertStatusSilenced] > 0 && silencedWithReason != alertStatuses[AlertStatusSilenced] {
		t.Errorf("silenced 告警必须给出抑制来源与原因：%d / %d", silencedWithReason, alertStatuses[AlertStatusSilenced])
	}
	for _, want := range []AlertNotificationState{AlertNotificationDelivered, AlertNotificationFailed, AlertNotificationPending, AlertNotificationNotConfigured} {
		if notificationStates[want] == 0 {
			t.Errorf("演示通知至少需要一条状态为 %q，当前分布 %v", want, notificationStates)
		}
	}

	incidents := incidentSummariesForTest(t, state)
	if len(incidents) < 5 {
		t.Fatalf("至少需要 5 起事故，得到 %d", len(incidents))
	}
	incidentStatuses := map[IncidentStatus]int{}
	resolvedWithMTTR := 0
	resolvedWithRecurrence := 0
	unacknowledgedOpen := 0
	confirmedLinkIncidents := 0
	temporalLinkIncidents := 0
	seenKinds := map[IncidentEvidenceKind]bool{}
	for _, summary := range incidents {
		detail := incidentDetailForTest(t, state, summary.ID)
		evidenceCount += assertDemoIncidentEvidenceTree(t, "incident:"+summary.ID, detail)
		incidentStatuses[summary.Status]++
		if summary.Status == IncidentStatusResolved {
			if detail.MTTR.State != IncidentMTTRCalculated || detail.MTTR.Seconds == nil {
				t.Errorf("已解决事故 %q 必须能算出 MTTR：%+v", summary.ID, detail.MTTR)
			} else {
				resolvedWithMTTR++
			}
			if detail.Recurrence.Count > 1 {
				resolvedWithRecurrence++
			}
		} else if summary.MTTRSeconds != nil {
			t.Errorf("未解决事故 %q 不能给出 mttrSeconds：%v", summary.ID, *summary.MTTRSeconds)
		}
		if summary.Status == IncidentStatusOpen && !summary.Ack.Acknowledged {
			unacknowledgedOpen++
		}
		if CountIncidentEvidenceConfidence(detail.EvidenceLinks, IncidentEvidenceConfirmed) > 0 {
			confirmedLinkIncidents++
		}
		if CountIncidentEvidenceConfidence(detail.EvidenceLinks, IncidentEvidenceTemporal) > 0 {
			temporalLinkIncidents++
		}
		for _, link := range detail.EvidenceLinks {
			seenKinds[link.Kind] = true
		}
		// 时间线必须覆盖发现 → 告警通知 → Ack → 处理 → 缓解 → 恢复 → 事后复盘。
		if len(detail.Timeline) != len(IncidentTimelineStages()) {
			t.Errorf("事故 %q 的时间线节点数必须是 %d，得到 %d", summary.ID, len(IncidentTimelineStages()), len(detail.Timeline))
		}
		for index, stage := range IncidentTimelineStages() {
			if detail.Timeline[index].Stage != stage {
				t.Errorf("事故 %q 的时间线第 %d 个节点应为 %q，得到 %q", summary.ID, index, stage, detail.Timeline[index].Stage)
			}
		}
		if detail.Runbook.Executed || len(detail.Runbook.Steps) == 0 {
			t.Errorf("事故 %q 的 Runbook 必须包含步骤且不标记为已执行：%+v", summary.ID, detail.Runbook)
		}
		for _, step := range detail.Runbook.Steps {
			if step.Executed {
				t.Errorf("事故 %q 的 Runbook 步骤不能标记为已执行", summary.ID)
			}
		}
		for _, action := range detail.ActionItems {
			if action.Executed {
				t.Errorf("事故 %q 的行动项 %q 不能标记为已执行：本步骤不执行任何修复动作", summary.ID, action.ID)
			}
		}
		if strings.TrimSpace(detail.RootCause) == "" {
			t.Errorf("事故 %q 必须给出根因（演示推断）", summary.ID)
		}
	}
	for _, want := range []IncidentStatus{IncidentStatusOpen, IncidentStatusAcknowledged, IncidentStatusMitigating, IncidentStatusResolved} {
		if incidentStatuses[want] == 0 {
			t.Errorf("演示事故至少需要一条状态为 %q，当前分布 %v", want, incidentStatuses)
		}
	}
	if unacknowledgedOpen == 0 {
		t.Error("演示事故至少需要一条 open 且未 Ack 的记录")
	}
	if resolvedWithMTTR < 1 {
		t.Error("演示事故至少需要一条已解决且 MTTR 可算的记录")
	}
	if resolvedWithRecurrence < 1 {
		t.Error("演示事故至少需要一条已解决且复发次数 > 1 的记录")
	}
	if confirmedLinkIncidents == 0 || temporalLinkIncidents == 0 {
		t.Errorf("演示事故必须同时包含已关联证据与仅同时段关联：confirmed=%d temporal=%d", confirmedLinkIncidents, temporalLinkIncidents)
	}
	for _, kind := range IncidentEvidenceKinds() {
		if !seenKinds[kind] {
			t.Errorf("演示事故没有覆盖关联证据类型 %q", kind)
		}
	}
	if evidenceCount == 0 {
		t.Error("事故演示域必须包含证据元数据")
	}
}

// ---------------------------------------------------------------------------
// SLI 四要素
// ---------------------------------------------------------------------------

func TestSLIElementsRequiredForCollection(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	base := SLIInput{
		ID:           "sli-test",
		Name:         "测试 SLI",
		Formula:      "errors ÷ total",
		Source:       "演示指标源",
		Window:       "滚动 28 天",
		Exclusions:   "排除计划维护窗口",
		Unit:         "%",
		Direction:    SLIDirectionHigher,
		CurrentValue: floatPtr(99.5),
		Target:       floatPtr(99.9),
		Budget: ErrorBudgetInput{
			Total: 100, Consumed: 10, WindowUnits: 0,
			WindowDuration: time.Hour, PeriodDuration: 28 * 24 * time.Hour,
			MinSamples: 6, AvailableSamples: 24, Now: now,
		},
	}

	complete := BuildSLI(base, now)
	if !complete.Complete || complete.Status == SLIStatusNotCollected {
		t.Fatalf("四要素齐全的 SLI 不应降级：%+v", complete)
	}
	if complete.CurrentValue == nil || *complete.CurrentValue != 99.5 {
		t.Errorf("四要素齐全时必须展示当前值：%+v", complete.CurrentValue)
	}

	cases := []struct {
		name    string
		mutate  func(input *SLIInput)
		missing string
		label   string
	}{
		{name: "缺公式", mutate: func(input *SLIInput) { input.Formula = "   " }, missing: "formula", label: "公式"},
		{name: "缺数据来源", mutate: func(input *SLIInput) { input.Source = "" }, missing: "source", label: "数据来源"},
		{name: "缺统计窗口", mutate: func(input *SLIInput) { input.Window = "" }, missing: "window", label: "统计窗口"},
		{name: "缺排除条件", mutate: func(input *SLIInput) { input.Exclusions = "" }, missing: "exclusions", label: "排除条件"},
	}
	for _, test := range cases {
		input := base
		test.mutate(&input)
		sli := BuildSLI(input, now)
		if sli.Complete {
			t.Errorf("%s：缺要素时 complete 必须为 false", test.name)
		}
		if sli.Status != SLIStatusNotCollected || sli.StatusLabel != "未采集" {
			t.Errorf("%s：状态必须是 not-collected，得到 %q", test.name, sli.Status)
		}
		if sli.CurrentValue != nil {
			t.Errorf("%s：未采集时不能展示当前值", test.name)
		}
		if sli.Budget.State != ErrorBudgetNotCollected || sli.Budget.BurnRate != nil || sli.Budget.ExhaustionEta != nil {
			t.Errorf("%s：未采集 SLI 的错误预算必须同为未采集：%+v", test.name, sli.Budget)
		}
		if len(sli.MissingElements) != 1 || sli.MissingElements[0] != test.missing {
			t.Errorf("%s：missingElements 必须是 [%q]，得到 %v", test.name, test.missing, sli.MissingElements)
		}
		if !strings.Contains(sli.Note, test.label) {
			t.Errorf("%s：note 必须说明缺了哪一项 %q：%q", test.name, test.label, sli.Note)
		}
	}

	// 多项缺失时按固定顺序列出，并全部写进说明。
	multi := base
	multi.Formula = ""
	multi.Exclusions = ""
	broken := BuildSLI(multi, now)
	labels := SLIMissingElementLabels(broken.MissingElements)
	if len(broken.MissingElements) != 2 || broken.MissingElements[0] != "formula" || broken.MissingElements[1] != "exclusions" {
		t.Fatalf("多项缺失必须按固定顺序记录：%v", broken.MissingElements)
	}
	if len(labels) != 2 || labels[0] != "公式" || labels[1] != "排除条件" {
		t.Errorf("缺失要素的中文标签不正确：%v", labels)
	}
	if !strings.Contains(broken.Note, "公式") || !strings.Contains(broken.Note, "排除条件") {
		t.Errorf("多项缺失必须全部写进说明：%q", broken.Note)
	}

	// 演示数据里必须有一条按此规则降级的 SLI。
	demo := findSLI(t, sliListForTest(t, NewState()), "sli-customer-query-latency")
	if demo.Complete || demo.Status != SLIStatusNotCollected || demo.CurrentValue != nil {
		t.Errorf("演示 SLI 缺公式时必须降级为未采集：%+v", demo)
	}
	if len(demo.MissingElements) != 2 {
		t.Errorf("演示 SLI 应缺公式与排除条件两项：%v", demo.MissingElements)
	}
}

// ---------------------------------------------------------------------------
// 错误预算
// ---------------------------------------------------------------------------

func TestErrorBudgetBurnRateAndExhaustion(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	window := time.Hour
	period := 28 * 24 * time.Hour
	base := ErrorBudgetInput{
		Total: 100, Consumed: 50, WindowUnits: 1,
		WindowDuration: window, PeriodDuration: period,
		MinSamples: 6, AvailableSamples: 60, Now: now,
	}

	// 正常路径：预期 = 100 × (1h / 672h) ≈ 0.1488；burn rate = 1 ÷ 0.1488 ≈ 6.72。
	burning := ComputeErrorBudget(base)
	if burning.State != ErrorBudgetCalculated {
		t.Fatalf("样本充足时必须计算：%+v", burning)
	}
	if burning.BurnRate == nil || *burning.BurnRate != 6.72 {
		t.Errorf("burn rate 计算不正确：%v", burning.BurnRate)
	}
	if burning.RemainingPercent == nil || *burning.RemainingPercent != 50 {
		t.Errorf("剩余百分比计算不正确：%v", burning.RemainingPercent)
	}
	if burning.ExhaustionEta == nil {
		t.Fatalf("burn rate > 1 且未耗尽时必须给出预计耗尽时间：%+v", burning)
	}
	wantSeconds := 50.0 / (1.0 / window.Seconds())
	wantEta := now.Add(time.Duration(wantSeconds * float64(time.Second))).UTC().Truncate(time.Minute)
	if !burning.ExhaustionEta.Equal(wantEta) {
		t.Errorf("预计耗尽时间不正确：want %s got %s", wantEta, burning.ExhaustionEta)
	}
	if strings.TrimSpace(burning.Note) == "" || strings.TrimSpace(burning.ExhaustionNote) == "" {
		t.Errorf("给出耗尽时间时必须同时说明口径：%+v", burning)
	}
	if !strings.Contains(burning.BurnRateFormula, "burnRate") || !strings.Contains(burning.BurnRateWindow, "1 小时") {
		t.Errorf("burn rate 口径必须可读：%q / %q", burning.BurnRateFormula, burning.BurnRateWindow)
	}

	// 零消耗：burn rate 为 0，且必须说明没有燃尽风险，不给耗尽时间。
	idle := base
	idle.WindowUnits = 0
	idleResult := ComputeErrorBudget(idle)
	if idleResult.State != ErrorBudgetCalculated {
		t.Errorf("零消耗仍应给出已计算状态：%+v", idleResult)
	}
	if idleResult.BurnRate == nil || *idleResult.BurnRate != 0 {
		t.Errorf("零消耗的 burn rate 必须是 0：%v", idleResult.BurnRate)
	}
	if idleResult.ExhaustionEta != nil {
		t.Errorf("零消耗不能给出预计耗尽时间：%v", idleResult.ExhaustionEta)
	}
	if !strings.Contains(idleResult.Note, "燃尽风险") || !strings.Contains(idleResult.ExhaustionNote, "燃尽风险") {
		t.Errorf("零消耗必须在说明里写清没有燃尽风险：%q / %q", idleResult.Note, idleResult.ExhaustionNote)
	}
	if strings.TrimSpace(idleResult.ExhaustionFormula) == "" {
		t.Error("预计耗尽时间必须给出公式口径")
	}

	// burn rate ≤ 1：不给耗尽时间，但说明是按可持续速度消耗。
	sustainable := base
	sustainable.WindowUnits = 0.05
	sustainableResult := ComputeErrorBudget(sustainable)
	if sustainableResult.BurnRate == nil || *sustainableResult.BurnRate > 1 {
		t.Fatalf("可持续消耗路径的 burn rate 应 ≤ 1：%v", sustainableResult.BurnRate)
	}
	if sustainableResult.ExhaustionEta != nil {
		t.Errorf("burn rate ≤ 1 不应给出预计耗尽时间：%v", sustainableResult.ExhaustionEta)
	}
	if !strings.Contains(sustainableResult.Note, "不会耗尽") {
		t.Errorf("可持续消耗必须在说明里写清原因：%q", sustainableResult.Note)
	}

	// 样本不足：必须返回 insufficient-samples，且不给 burn rate 与耗尽时间。
	sparse := base
	sparse.AvailableSamples = 3
	sparseResult := ComputeErrorBudget(sparse)
	if sparseResult.State != ErrorBudgetInsufficientSample {
		t.Fatalf("样本不足时必须返回 insufficient-samples：%+v", sparseResult)
	}
	if sparseResult.BurnRate != nil || sparseResult.ExhaustionEta != nil {
		t.Errorf("样本不足时不能给出 burn rate 或耗尽时间：%+v", sparseResult)
	}
	if !strings.Contains(sparseResult.Note, "3") || !strings.Contains(sparseResult.Note, "6") {
		t.Errorf("样本不足必须写清可用与所需采样数：%q", sparseResult.Note)
	}

	// 已耗尽：状态是 exhausted，不给耗尽时间。
	exhausted := base
	exhausted.Consumed = 100
	exhaustedResult := ComputeErrorBudget(exhausted)
	if exhaustedResult.State != ErrorBudgetExhausted {
		t.Fatalf("已消耗完必须返回 exhausted：%+v", exhaustedResult)
	}
	if exhaustedResult.RemainingPercent == nil || *exhaustedResult.RemainingPercent != 0 {
		t.Errorf("已耗尽时剩余百分比必须是 0：%v", exhaustedResult.RemainingPercent)
	}
	if exhaustedResult.ExhaustionEta != nil {
		t.Errorf("已耗尽不能再给出预计耗尽时间：%v", exhaustedResult.ExhaustionEta)
	}

	// 总额未定义：not-collected。
	if zero := ComputeErrorBudget(ErrorBudgetInput{Now: now}); zero.State != ErrorBudgetNotCollected {
		t.Errorf("总额未定义时必须返回 not-collected：%+v", zero)
	}

	// 演示数据：预算紧张的一条必须给出预计耗尽时间；样本不足的一条必须拒绝外推。
	slis := sliListForTest(t, NewState())
	tight := findSLI(t, slis, "sli-payment-settlement-success")
	if tight.Status != SLIStatusAtRisk {
		t.Errorf("演示 SLI 预算紧张应为 at-risk：%+v", tight.Status)
	}
	if tight.Budget.RemainingPercent == nil || *tight.Budget.RemainingPercent >= SLIAtRiskBudgetPercent {
		t.Errorf("预算紧张 SLI 的剩余预算必须低于 %v%%：%v", SLIAtRiskBudgetPercent, tight.Budget.RemainingPercent)
	}
	if tight.Budget.ExhaustionEta == nil {
		t.Errorf("预算紧张 SLI 必须给出预计耗尽时间：%+v", tight.Budget)
	}
	if tight.Budget.BurnRate == nil || *tight.Budget.BurnRate <= 1 {
		t.Errorf("预算紧张 SLI 的 burn rate 必须 > 1：%v", tight.Budget.BurnRate)
	}
	sparseSLI := findSLI(t, slis, "sli-events-consumer-lag")
	if sparseSLI.Budget.State != ErrorBudgetInsufficientSample || sparseSLI.Budget.ExhaustionEta != nil {
		t.Errorf("演示 SLI 样本不足时必须拒绝外推：%+v", sparseSLI.Budget)
	}
	idleSLI := findSLI(t, slis, "sli-orders-ingest-freshness")
	if idleSLI.Status != SLIStatusMet || idleSLI.Budget.ExhaustionEta != nil {
		t.Errorf("演示 SLI 达标且零消耗时不应给出耗尽时间：%+v", idleSLI)
	}
	if breached := findSLI(t, slis, "sli-payment-settlement-lag"); breached.Status != SLIStatusBreached {
		t.Errorf("演示 SLI 未达标应为 breached：%+v", breached.Status)
	}
}

// ---------------------------------------------------------------------------
// 告警通知与抑制
// ---------------------------------------------------------------------------

func TestAlertNotificationChannelConfiguration(t *testing.T) {
	alerts := alertListForTest(t, NewState())

	// 渠道未配置只能是 not-configured。
	unconfigured := findAlert(t, alerts, "alert-customer-ltv-negative")
	var unconfiguredNotification *AlertNotification
	for index := range unconfigured.Notifications {
		if unconfigured.Notifications[index].State == AlertNotificationNotConfigured {
			unconfiguredNotification = &unconfigured.Notifications[index]
		}
	}
	if unconfiguredNotification == nil {
		t.Fatalf("该规则必须包含一条渠道未配置的通知：%+v", unconfigured.Notifications)
	}
	if unconfiguredNotification.ChannelConfigured || unconfiguredNotification.DeliveredAt != nil || unconfiguredNotification.Attempts != 0 {
		t.Errorf("未配置渠道不能有送达时间或发送次数：%+v", unconfiguredNotification)
	}
	if unconfiguredNotification.StateLabel != "渠道未配置" {
		t.Errorf("未配置渠道的标签必须明确：%q", unconfiguredNotification.StateLabel)
	}

	// 校验函数必须拒绝「未配置却声明已送达」。
	deliveredOnUnconfigured := AlertNotification{
		ID:                "ntf-bad",
		Channel:           AlertChannelIM,
		ChannelConfigured: false,
		State:             AlertNotificationDelivered,
		DeliveredAt:       demoTime(time.Now(), 0),
		Attempts:          1,
	}
	if err := ValidAlertNotification(deliveredOnUnconfigured); err == nil {
		t.Error("未配置渠道被标记为 delivered 时必须报错")
	}
	// 已配置却是 not-configured 同样自相矛盾。
	configuredButUnconfiguredState := AlertNotification{
		ID: "ntf-bad-2", Channel: AlertChannelEmail, ChannelConfigured: true, State: AlertNotificationNotConfigured,
	}
	if err := ValidAlertNotification(configuredButUnconfiguredState); err == nil {
		t.Error("已配置渠道不能声明 not-configured")
	}
	// 已送达必须有送达时间。
	if err := ValidAlertNotification(AlertNotification{ID: "ntf-bad-3", Channel: AlertChannelEmail, ChannelConfigured: true, State: AlertNotificationDelivered}); err == nil {
		t.Error("delivered 缺少送达时间必须报错")
	}
	// 失败必须有失败原因。
	if err := ValidAlertNotification(AlertNotification{ID: "ntf-bad-4", Channel: AlertChannelWebhook, ChannelConfigured: true, State: AlertNotificationFailed}); err == nil {
		t.Error("failed 缺少失败原因必须报错")
	}
	// 归一化会把未配置渠道强行纠正为 not-configured，并清空送达时间。
	normalized := NormalizeAlertNotifications([]AlertNotification{deliveredOnUnconfigured})
	if normalized[0].State != AlertNotificationNotConfigured || normalized[0].DeliveredAt != nil || normalized[0].Attempts != 0 {
		t.Errorf("归一化必须把未配置渠道纠正为 not-configured：%+v", normalized[0])
	}
	if err := ValidAlertNotification(normalized[0]); err != nil {
		t.Errorf("归一化后的通知必须自洽：%v", err)
	}

	// 通知失败必须有原因与尝试次数；演示中至少有一条 failed。
	failing := findAlert(t, alerts, "alert-inventory-spill-pressure")
	if len(failing.Notifications) != 1 {
		t.Fatalf("该规则应只有一条 Webhook 通知：%+v", failing.Notifications)
	}
	failed := failing.Notifications[0]
	if failed.State != AlertNotificationFailed || failed.Attempts < 1 || strings.TrimSpace(failed.FailureReason) == "" {
		t.Errorf("失败通知必须写清尝试次数与原因：%+v", failed)
	}
	if failed.DeliveredAt != nil {
		t.Errorf("失败通知不能同时有送达时间：%+v", failed)
	}

	// 抑制关系：silenced 规则必须给出抑制来源与原因，且有规则主动抑制下游规则。
	silenced := findAlert(t, alerts, "alert-orders-ingest-freshness")
	if silenced.Status != AlertStatusSilenced || len(silenced.SilencedBy) == 0 || strings.TrimSpace(silenced.SilencedBy[0].Reason) == "" {
		t.Errorf("silenced 规则必须给出抑制来源与原因：%+v", silenced)
	}
	critical := findAlert(t, alerts, "alert-payment-settlement-lag")
	if len(critical.Suppresses) == 0 || strings.TrimSpace(critical.Suppresses[0].Reason) == "" {
		t.Errorf("critical 规则必须写明它抑制了哪些规则与原因：%+v", critical.Suppresses)
	}

	// 每条规则都必须通过自洽校验，且 pending 规则不会宣称已发送。
	for _, rule := range alerts {
		if err := ValidAlertRule(rule); err != nil {
			t.Errorf("告警规则 %q 不自洽：%v", rule.ID, err)
		}
		if rule.Status == AlertStatusPending {
			for _, notification := range rule.Notifications {
				if notification.State == AlertNotificationDelivered {
					t.Errorf("pending 规则 %q 不能有已送达通知", rule.ID)
				}
			}
		}
	}

	// 非法规则：silenced 却没有抑制来源。
	bad := AlertRule{ID: "alert-bad", Name: "坏规则", Condition: "x > 1", Threshold: "> 1", For: "1m", ForSeconds: 60,
		Severity: AlertSeverityWarning, Status: AlertStatusSilenced}
	if err := ValidAlertRule(bad); err == nil {
		t.Error("silenced 规则缺少抑制来源时必须报错")
	}
	if err := ValidAlertRule(AlertRule{ID: "alert-bad-2", Name: "坏规则", Condition: "x", Threshold: "1",
		For: "1m", ForSeconds: 60, Severity: AlertSeverityWarning, Status: AlertStatusFiring}); err == nil {
		t.Error("firing 规则缺少最近触发时间时必须报错")
	}
}

// ---------------------------------------------------------------------------
// 事故状态机与本地 Ack
// ---------------------------------------------------------------------------

func TestIncidentStateMachineAndLocalAck(t *testing.T) {
	state := NewState()

	// 请求体校验：空操作人、未知操作人、超长备注都必须拒绝。
	for _, input := range []IncidentAckInput{
		{By: "   "},
		{By: "陌生人"},
		{By: "李明", Note: strings.Repeat("注", IncidentMaxAckNoteRunes+1)},
	} {
		if err := ValidateIncidentAck(input); !errors.Is(err, ErrIncidentAckInvalid) {
			t.Errorf("非法 Ack 请求 %+v 必须返回 ErrIncidentAckInvalid：%v", input, err)
		}
	}
	if err := ValidateIncidentAck(IncidentAckInput{By: "李明", Note: strings.Repeat("注", IncidentMaxAckNoteRunes)}); err != nil {
		t.Errorf("边界长度的备注必须被接受：%v", err)
	}

	// 未知事故。
	if _, err := state.AcknowledgeIncident("inc-missing", IncidentAckInput{By: "李明"}); !errors.Is(err, ErrIncidentUnknown) {
		t.Errorf("未知事故的 Ack 必须返回 ErrIncidentUnknown：%v", err)
	}

	// open 且未 Ack 的事故：Ack 后状态变为 acknowledged，且只在本地登记。
	before := findIncidentSummary(t, incidentSummariesForTest(t, state), "inc-payment-settlement-lag")
	if before.Status != IncidentStatusOpen || before.Ack.Acknowledged || before.Ack.Status != IncidentAckPending {
		t.Fatalf("该事故初始状态必须是 open + 待 Ack：%+v", before)
	}
	summary, err := state.AcknowledgeIncident("inc-payment-settlement-lag", IncidentAckInput{By: "李明", Note: "已确认，先核对重放批次。"})
	if err != nil {
		t.Fatalf("Ack 失败：%v", err)
	}
	if summary.Status != IncidentStatusAcknowledged || summary.StatusLabel != "已确认" {
		t.Errorf("Ack 后状态必须是 acknowledged：%+v", summary)
	}
	if !summary.Ack.Acknowledged || summary.Ack.Status != IncidentAckAcknowledged || summary.Ack.By != "李明" || summary.Ack.At == nil {
		t.Errorf("Ack 信息不完整：%+v", summary.Ack)
	}
	if !summary.Ack.LocalOnly || !strings.Contains(summary.Ack.SyncNote, "未同步到外部告警系统") {
		t.Errorf("Ack 必须声明只存在于本地控制面：%+v", summary.Ack)
	}
	if !summary.LocalOnly || !strings.Contains(summary.ExecutionNote, IncidentAckLocalNote) {
		t.Errorf("Ack 返回值必须带 localOnly=true 与同步说明：%+v", summary)
	}
	if summary.MTTRSeconds != nil {
		t.Errorf("未解决事故不能因为 Ack 就产生 MTTR：%v", *summary.MTTRSeconds)
	}

	// 时间线：Ack 节点被补全，执行人、时间与证据齐全。
	detail := incidentDetailForTest(t, state, "inc-payment-settlement-lag")
	var ackEvent *IncidentTimelineEvent
	for index := range detail.Timeline {
		if detail.Timeline[index].Stage == IncidentStageAcknowledged {
			ackEvent = &detail.Timeline[index]
		}
	}
	if ackEvent == nil {
		t.Fatal("时间线必须包含 Ack 节点")
	}
	if !ackEvent.Completed || ackEvent.At == nil || !strings.Contains(ackEvent.Actor, "李明") {
		t.Errorf("Ack 节点必须补全执行人与时间：%+v", ackEvent)
	}
	if !strings.Contains(ackEvent.Detail, "本地控制面登记") || !strings.Contains(ackEvent.Detail, "未同步到外部告警系统") {
		t.Errorf("Ack 节点必须说明这是本地登记：%q", ackEvent.Detail)
	}
	if ackEvent.Evidence.Origin != OriginDemo || ackEvent.Evidence.ObservedAt != nil {
		t.Errorf("Ack 节点的证据仍必须是 demo 且没有观测时间：%+v", ackEvent.Evidence)
	}
	if detail.AckBoundary == "" || !strings.Contains(detail.AckBoundary, "唯一允许") {
		t.Errorf("详情必须声明 Ack 是唯一允许的状态变更：%q", detail.AckBoundary)
	}

	// 重复 Ack 必须被拒绝。
	if _, err := state.AcknowledgeIncident("inc-payment-settlement-lag", IncidentAckInput{By: "林可"}); !errors.Is(err, ErrIncidentAlreadyAcknowledged) {
		t.Errorf("重复 Ack 必须返回 ErrIncidentAlreadyAcknowledged：%v", err)
	}

	// 已解决事故不能再 Ack。
	if _, err := state.AcknowledgeIncident("inc-events-checkpoint-recovery", IncidentAckInput{By: "陈然"}); !errors.Is(err, ErrIncidentAlreadyResolved) {
		t.Errorf("已解决事故的 Ack 必须返回 ErrIncidentAlreadyResolved：%v", err)
	}

	// 已 Ack 但未解决的事故：Ack 不改变处理状态（acknowledged / mitigating 保持不变）。
	if _, err := state.AcknowledgeIncident("inc-orders-ingest-latency", IncidentAckInput{By: "李明"}); !errors.Is(err, ErrIncidentAlreadyAcknowledged) {
		t.Errorf("已 Ack 事故重复 Ack 必须失败：%v", err)
	}
	current := findIncidentSummary(t, incidentSummariesForTest(t, state), "inc-orders-ingest-latency")
	if current.Status != IncidentStatusAcknowledged {
		t.Errorf("Ack 不应改变已有的处理状态：%+v", current)
	}

	// 状态机不允许本步骤提供「修复 / 回滚 / 重放」：只存在 Ack 一个变更入口。
	if _, err := state.AcknowledgeIncident("inc-customer-negative-ltv", IncidentAckInput{By: "沈悦"}); !errors.Is(err, ErrIncidentAlreadyAcknowledged) {
		t.Errorf("已 Ack 的 mitigating 事故重复 Ack 必须失败：%v", err)
	}
}

// ---------------------------------------------------------------------------
// MTTR 与复发
// ---------------------------------------------------------------------------

func TestIncidentMTTRCalculation(t *testing.T) {
	if FormatMTTRSeconds(90) != "1 分钟 30 秒" {
		t.Errorf("MTTR 格式化不正确：%q", FormatMTTRSeconds(90))
	}
	if FormatMTTRSeconds(4800) != "1 小时 20 分钟" {
		t.Errorf("MTTR 格式化不正确：%q", FormatMTTRSeconds(4800))
	}
	if FormatMTTRSeconds(0) != "小于 1 秒" || FormatMTTRSeconds(-1) != "时间线异常" {
		t.Errorf("零值与负值必须显式降级：%q / %q", FormatMTTRSeconds(0), FormatMTTRSeconds(-1))
	}

	detected := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	resolved := detected.Add(80 * time.Minute)

	calculated := ComputeMTTR(&detected, &resolved)
	if calculated.State != IncidentMTTRCalculated || calculated.Seconds == nil || *calculated.Seconds != 4800 {
		t.Errorf("已解决事故必须算出 4800 秒：%+v", calculated)
	}
	if calculated.StateLabel != "已计算" || calculated.Display != "1 小时 20 分钟" {
		t.Errorf("MTTR 展示字段不正确：%+v", calculated)
	}
	if !strings.Contains(calculated.Formula, "resolvedAt") {
		t.Errorf("MTTR 必须给出公式：%q", calculated.Formula)
	}

	unresolved := ComputeMTTR(&detected, nil)
	if unresolved.State != IncidentMTTRNotResolved || unresolved.Seconds != nil || unresolved.Display != "未解决" {
		t.Errorf("未解决事故不能给出 MTTR：%+v", unresolved)
	}
	if !strings.Contains(unresolved.Note, "尚未解决") {
		t.Errorf("未解决必须给出原因：%q", unresolved.Note)
	}

	invalid := ComputeMTTR(&resolved, &detected)
	if invalid.State != IncidentMTTRInvalid || invalid.Seconds != nil {
		t.Errorf("解决时间早于发现时间必须拒绝计算：%+v", invalid)
	}
	if missing := ComputeMTTR(nil, &resolved); missing.State != IncidentMTTRInvalid {
		t.Errorf("缺少发现时间必须拒绝计算：%+v", missing)
	}

	// 列表展示：未解决写「未解决」，已解决写实际时长。
	if IncidentMTTRDisplay(IncidentStatusMitigating, unresolved) != "未解决" {
		t.Error("未解决事故的展示文案必须是「未解决」")
	}
	if IncidentMTTRDisplay(IncidentStatusResolved, calculated) != "1 小时 20 分钟" {
		t.Error("已解决事故的展示文案必须是实际时长")
	}

	state := NewState()
	recovered := incidentDetailForTest(t, state, "inc-events-checkpoint-recovery")
	if recovered.MTTR.State != IncidentMTTRCalculated || recovered.MTTR.Seconds == nil || *recovered.MTTR.Seconds != 4800 {
		t.Errorf("演示事故 inc-events-checkpoint-recovery 的 MTTR 应为 4800 秒：%+v", recovered.MTTR)
	}
	if recovered.Incident.MTTRSeconds == nil || *recovered.Incident.MTTRSeconds != 4800 {
		t.Errorf("摘要里的 mttrSeconds 必须与详情一致：%v", recovered.Incident.MTTRSeconds)
	}
	spill := incidentDetailForTest(t, state, "inc-warehouse-spill-pressure")
	if spill.MTTR.Seconds == nil || *spill.MTTR.Seconds != 7200 {
		t.Errorf("演示事故的 MTTR 应为 7200 秒：%+v", spill.MTTR)
	}
	open := incidentDetailForTest(t, state, "inc-payment-settlement-lag")
	if open.MTTR.Seconds != nil || open.MTTR.State != IncidentMTTRNotResolved {
		t.Errorf("open 事故不能有 MTTR：%+v", open.MTTR)
	}
}

func TestIncidentRecurrenceAndEvidenceClassification(t *testing.T) {
	state := NewState()

	// 复发次数与最近发生时间。
	recurring := incidentDetailForTest(t, state, "inc-warehouse-spill-pressure")
	if recurring.Recurrence.Count != 3 {
		t.Errorf("该事故的复发次数应为 3：%+v", recurring.Recurrence)
	}
	if recurring.Recurrence.LastOccurredAt == nil {
		t.Error("复发统计必须给出最近发生时间")
	}
	if recurring.Incident.RecurrenceCount != 3 || recurring.Incident.LastOccurredAt == nil {
		t.Errorf("摘要必须与详情一致地给出复发次数与最近发生时间：%+v", recurring.Incident)
	}
	if !strings.Contains(recurring.Recurrence.Note, "3") || strings.TrimSpace(recurring.Recurrence.Window) == "" {
		t.Errorf("复发统计必须写清次数与窗口：%+v", recurring.Recurrence)
	}
	once := incidentDetailForTest(t, state, "inc-customer-negative-ltv")
	if once.Recurrence.Count != 1 {
		t.Errorf("首次事故的复发次数应为 1：%+v", once.Recurrence)
	}

	// 关联证据分组：两组固定返回，已关联证据在前。
	grouped := incidentDetailForTest(t, state, "inc-quality-payment-duplicates")
	groups := grouped.EvidenceGroups
	if len(groups) != 2 {
		t.Fatalf("关联证据必须固定分成两组：%+v", groups)
	}
	if groups[0].Confidence != IncidentEvidenceConfirmed || groups[0].ConfidenceLabel != IncidentEvidenceConfirmedLabel {
		t.Errorf("第一组必须是已关联证据：%+v", groups[0])
	}
	if groups[1].Confidence != IncidentEvidenceTemporal || groups[1].ConfidenceLabel != IncidentEvidenceTemporalLabel {
		t.Errorf("第二组必须是仅同时段、未证实因果：%+v", groups[1])
	}
	if groups[0].Count == 0 || groups[1].Count == 0 {
		t.Errorf("该事故两组都应有条目：%+v", groups)
	}
	if groups[0].Count+groups[1].Count != len(grouped.EvidenceLinks) {
		t.Errorf("分组计数之和必须等于关联总数：%d + %d != %d", groups[0].Count, groups[1].Count, len(grouped.EvidenceLinks))
	}
	if !strings.Contains(groups[1].ConfidenceNote, "没有任何对象级关联证据") {
		t.Errorf("仅同时段分组必须写明因果边界：%q", groups[1].ConfidenceNote)
	}
	for _, group := range groups {
		for _, link := range group.Items {
			if link.Confidence != group.Confidence {
				t.Errorf("分组内的条目置信度必须一致：%+v", link)
			}
			if link.KindLabel == "" || strings.TrimSpace(link.RefID) == "" || strings.TrimSpace(link.Detail) == "" {
				t.Errorf("关联证据必须给出类型标签、引用 ID 与说明：%+v", link)
			}
		}
	}

	// 六类关联证据都存在；并至少有一条明确标注「仅同时段、未证实因果」。
	seen := map[IncidentEvidenceKind]bool{}
	temporalSeen := false
	for _, summary := range incidentSummariesForTest(t, state) {
		detail := incidentDetailForTest(t, state, summary.ID)
		for _, link := range detail.EvidenceLinks {
			seen[link.Kind] = true
			if link.Confidence == IncidentEvidenceTemporal {
				temporalSeen = true
				if link.ConfidenceLabel != "仅同时段、未证实因果" {
					t.Errorf("temporal 关联的标签必须写明仅同时段：%q", link.ConfidenceLabel)
				}
			}
		}
	}
	for _, kind := range IncidentEvidenceKinds() {
		if !seen[kind] {
			t.Errorf("事故没有关联 %q 证据", kind)
		}
	}
	if !temporalSeen {
		t.Error("至少需要一条标注「仅同时段、未证实因果」的关联")
	}

	// 质量事故引用必须复用既有 QualityIncident 的标题与状态，而不是新造记录。
	qualityIncident := incidentDetailForTest(t, state, "inc-quality-payment-duplicates")
	var qualityLink *IncidentEvidenceLink
	for index := range qualityIncident.EvidenceLinks {
		if qualityIncident.EvidenceLinks[index].Kind == IncidentEvidenceQuality {
			qualityLink = &qualityIncident.EvidenceLinks[index]
		}
	}
	if qualityLink == nil {
		t.Fatal("该事故必须关联质量事故")
	}
	if qualityLink.RefID != "qi-payment-duplicate-ids" {
		t.Errorf("质量事故引用 ID 不正确：%q", qualityLink.RefID)
	}
	if !strings.Contains(qualityLink.Title, "payment_id 重复") {
		t.Errorf("质量事故引用必须复用既有事故标题：%q", qualityLink.Title)
	}
	if !strings.Contains(qualityLink.Detail, "不重复定义") {
		t.Errorf("质量事故引用必须说明只做引用：%q", qualityLink.Detail)
	}
	if counts := GroupIncidentEvidenceLinks(nil); len(counts) != 2 || counts[0].Count != 0 || counts[1].Count != 0 {
		t.Errorf("没有关联时也必须返回两个空分组：%+v", counts)
	}
}

// ---------------------------------------------------------------------------
// 过滤与 limit
// ---------------------------------------------------------------------------

func TestIncidentListFilteringAndLimit(t *testing.T) {
	state := NewState()
	all := incidentSummariesForTest(t, state)

	query := IncidentQuery{Limit: IncidentMaxLimit}
	filtered := FilterIncidentSummaries(all, query)
	if len(filtered) != len(all) {
		t.Errorf("无过滤条件时必须返回全部事故：%d != %d", len(filtered), len(all))
	}
	for index := 1; index < len(filtered); index++ {
		previous, current := filtered[index-1].DetectedAt, filtered[index].DetectedAt
		if previous != nil && current != nil && previous.Before(*current) {
			t.Errorf("事故列表必须按发现时间从新到旧排序：%d", index)
		}
	}

	resolved := FilterIncidentSummaries(all, IncidentQuery{Status: IncidentStatusResolved, Limit: IncidentMaxLimit})
	if len(resolved) == 0 {
		t.Fatal("演示数据必须包含已解决事故")
	}
	for _, item := range resolved {
		if item.Status != IncidentStatusResolved {
			t.Errorf("status=resolved 过滤混入了 %q", item.Status)
		}
	}

	critical := FilterIncidentSummaries(all, IncidentQuery{Severity: IncidentSeverityCritical, Limit: IncidentMaxLimit})
	if len(critical) == 0 {
		t.Fatal("演示数据必须包含严重事故")
	}
	for _, item := range critical {
		if item.Severity != IncidentSeverityCritical {
			t.Errorf("severity=critical 过滤混入了 %q", item.Severity)
		}
	}

	combined := FilterIncidentSummaries(all, IncidentQuery{Status: IncidentStatusResolved, Severity: IncidentSeverityCritical, Limit: IncidentMaxLimit})
	for _, item := range combined {
		if item.Status != IncidentStatusResolved || item.Severity != IncidentSeverityCritical {
			t.Errorf("组合过滤不正确：%+v", item)
		}
	}

	limited := FilterIncidentSummaries(all, IncidentQuery{Limit: 1})
	if len(limited) != 1 {
		t.Errorf("limit=1 必须只返回 1 条：%d", len(limited))
	}
	if zeroLimit := FilterIncidentSummaries(all, IncidentQuery{Limit: 0}); len(zeroLimit) != IncidentDefaultLimit && len(all) > IncidentDefaultLimit {
		t.Errorf("limit 未指定时必须使用默认值：%d", len(zeroLimit))
	}
	if empty := FilterIncidentSummaries(nil, IncidentQuery{Limit: 5}); len(empty) != 0 {
		t.Errorf("空输入必须返回空切片：%+v", empty)
	}

	collection := state.Incidents(IncidentQuery{Limit: 2})
	if collection.State != DataStateCollected || len(collection.Items) != 2 {
		t.Errorf("State.Incidents(limit=2) 结果不正确：%+v", collection)
	}
	emptyCollection := state.Incidents(IncidentQuery{Status: IncidentStatusResolved, Severity: IncidentSeverityWarning, Limit: 5})
	if emptyCollection.State != DataStateEmpty || emptyCollection.Reason == "" {
		t.Errorf("过滤后为空必须是 empty + 原因：%+v", emptyCollection)
	}

	// 参数解析。
	if _, err := ParseIncidentListQuery("unknown", "", ""); !errors.Is(err, ErrIncidentQueryInvalid) {
		t.Error("未知 status 必须报错")
	}
	if _, err := ParseIncidentListQuery("", "fatal", ""); !errors.Is(err, ErrIncidentQueryInvalid) {
		t.Error("未知 severity 必须报错")
	}
	for _, limit := range []string{"0", "51", "abc", "-3"} {
		if _, err := ParseIncidentListQuery("", "", limit); !errors.Is(err, ErrIncidentQueryInvalid) {
			t.Errorf("非法 limit %q 必须报错", limit)
		}
	}
	parsed, err := ParseIncidentListQuery(" open ", " critical ", " 5 ")
	if err != nil {
		t.Fatalf("合法参数必须被接受：%v", err)
	}
	if parsed.Status != IncidentStatusOpen || parsed.Severity != IncidentSeverityCritical || parsed.Limit != 5 {
		t.Errorf("解析结果不正确：%+v", parsed)
	}
}

// ---------------------------------------------------------------------------
// 接口状态码与数据状态
// ---------------------------------------------------------------------------

func TestIncidentEndpointsStatusAndStates(t *testing.T) {
	state := NewState()
	server := httptest.NewServer(NewHandler(state, ""))
	defer server.Close()

	var slos Collection[SLI]
	if status, _ := incidentGetJSON(t, server, "/api/v1/slos", &slos); status != http.StatusOK {
		t.Fatalf("SLI 接口必须返回 200，得到 %d", status)
	}
	if slos.State != DataStateCollected || len(slos.Items) < 4 {
		t.Fatalf("SLI 集合不正确：%+v", slos)
	}
	for _, sli := range slos.Items {
		if strings.TrimSpace(sli.Formula) == "" && sli.Status != SLIStatusNotCollected {
			t.Errorf("缺公式的 SLI 必须是 not-collected：%+v", sli)
		}
	}

	var alerts Collection[AlertRule]
	if status, _ := incidentGetJSON(t, server, "/api/v1/alerts", &alerts); status != http.StatusOK {
		t.Fatalf("告警接口必须返回 200，得到 %d", status)
	}
	if alerts.State != DataStateCollected || len(alerts.Items) < 6 {
		t.Fatalf("告警集合不正确：%+v", alerts)
	}

	var list Collection[IncidentSummary]
	if status, _ := incidentGetJSON(t, server, "/api/v1/incidents", &list); status != http.StatusOK {
		t.Fatalf("事故列表必须返回 200，得到 %d", status)
	}
	if list.State != DataStateCollected || len(list.Items) < 5 {
		t.Fatalf("事故列表不正确：%+v", list)
	}

	var resolved Collection[IncidentSummary]
	if status, _ := incidentGetJSON(t, server, "/api/v1/incidents?status=resolved&limit=10", &resolved); status != http.StatusOK {
		t.Fatalf("过滤后的列表必须返回 200，得到 %d", status)
	}
	for _, item := range resolved.Items {
		if item.Status != IncidentStatusResolved {
			t.Errorf("status=resolved 接口混入了 %q", item.Status)
		}
	}

	for _, path := range []string{
		"/api/v1/incidents?status=unknown",
		"/api/v1/incidents?severity=fatal",
		"/api/v1/incidents?limit=0",
		"/api/v1/incidents?limit=51",
		"/api/v1/incidents?limit=abc",
	} {
		if status, _ := incidentGetJSON(t, server, path, nil); status != http.StatusBadRequest {
			t.Errorf("%s 必须返回 400，得到 %d", path, status)
		}
	}

	var detail Record[IncidentDetail]
	if status, _ := incidentGetJSON(t, server, "/api/v1/incidents/inc-payment-settlement-lag", &detail); status != http.StatusOK {
		t.Fatalf("事故详情必须返回 200，得到 %d", status)
	}
	if detail.State != DataStateCollected || detail.Value == nil {
		t.Fatalf("事故详情载荷不正确：%+v", detail)
	}
	if detail.Value.Incident.ID != "inc-payment-settlement-lag" || len(detail.Value.Timeline) != len(IncidentTimelineStages()) {
		t.Errorf("事故详情必须包含完整时间线：%+v", detail.Value)
	}
	if len(detail.Value.EvidenceGroups) != 2 || detail.Value.AckBoundary == "" || detail.Value.EvidenceBoundary == "" {
		t.Errorf("事故详情必须包含分组证据与边界声明：%+v", detail.Value)
	}

	var missingDetail Record[IncidentDetail]
	if status, _ := incidentGetJSON(t, server, "/api/v1/incidents/inc-missing", &missingDetail); status != http.StatusNotFound {
		t.Fatalf("未知事故必须返回 404，得到 %d", status)
	}
	if missingDetail.State != DataStateNotConnected || missingDetail.Value != nil || strings.TrimSpace(missingDetail.Reason) == "" {
		t.Errorf("未知事故必须是 404 + not-connected + 原因：%+v", missingDetail)
	}

	// Ack：成功路径必须声明本地登记，并带响应头。
	response, payload := incidentPostJSON(t, server, "/api/v1/incidents/inc-payment-settlement-lag/ack", `{"by":"林可","note":"已确认：先核对重放批次。"}`)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("Ack 必须返回 200，得到 %d · %s", response.StatusCode, string(payload))
	}
	if got := response.Header.Get("X-LakeView-Execution"); got != IncidentAckExecutionHeader {
		t.Errorf("Ack 响应头必须是 %q，得到 %q", IncidentAckExecutionHeader, got)
	}
	var ackRecord Record[IncidentSummary]
	if err := json.Unmarshal(payload, &ackRecord); err != nil {
		t.Fatalf("解析 Ack 响应失败：%v · %s", err, string(payload))
	}
	if ackRecord.State != DataStateCollected || ackRecord.Value == nil {
		t.Fatalf("Ack 响应必须是 collected 且带 value：%+v", ackRecord)
	}
	if !ackRecord.Value.LocalOnly || ackRecord.Value.ExecutionNote != IncidentAckLocalNote {
		t.Errorf("Ack 响应必须带 localOnly=true 与说明：%+v", ackRecord.Value)
	}
	if ackRecord.Value.Status != IncidentStatusAcknowledged {
		t.Errorf("Ack 后状态必须是 acknowledged：%+v", ackRecord.Value)
	}
	if !strings.Contains(string(payload), `"localOnly":true`) {
		t.Errorf("Ack 响应 JSON 必须显式包含 localOnly=true：%s", string(payload))
	}

	// Ack 失败路径：未知事故 404 + not-connected。
	response, payload = incidentPostJSON(t, server, "/api/v1/incidents/inc-missing/ack", `{"by":"林可"}`)
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("未知事故的 Ack 必须返回 404，得到 %d", response.StatusCode)
	}
	var missingAck Record[IncidentSummary]
	if err := json.Unmarshal(payload, &missingAck); err != nil {
		t.Fatalf("解析 404 载荷失败：%v", err)
	}
	if missingAck.State != DataStateNotConnected || missingAck.Value != nil {
		t.Errorf("未知事故的 Ack 必须是 not-connected + 空值：%+v", missingAck)
	}

	// Ack 失败路径：非法参数 400。
	for _, body := range []string{
		`{"by":""}`,
		`{"by":"陌生人"}`,
		`{"by":"林可","note":"` + strings.Repeat("注", IncidentMaxAckNoteRunes+1) + `"}`,
		`{"by":"林可","synced":true}`,
		`not-json`,
	} {
		response, _ := incidentPostJSON(t, server, "/api/v1/incidents/inc-customer-negative-ltv/ack", body)
		if response.StatusCode != http.StatusBadRequest {
			t.Errorf("非法 Ack 请求 %q 必须返回 400，得到 %d", body, response.StatusCode)
		}
	}

	// 重复 Ack 与已解决事故 400。
	if response, _ := incidentPostJSON(t, server, "/api/v1/incidents/inc-payment-settlement-lag/ack", `{"by":"林可"}`); response.StatusCode != http.StatusBadRequest {
		t.Errorf("重复 Ack 必须返回 400，得到 %d", response.StatusCode)
	}
	if response, _ := incidentPostJSON(t, server, "/api/v1/incidents/inc-events-checkpoint-recovery/ack", `{"by":"陈然"}`); response.StatusCode != http.StatusBadRequest {
		t.Errorf("已解决事故的 Ack 必须返回 400，得到 %d", response.StatusCode)
	}

	// Ack 不会触发任何外部动作：行动项与 Runbook 依旧是未执行。
	var afterAck Record[IncidentDetail]
	incidentGetJSON(t, server, "/api/v1/incidents/inc-payment-settlement-lag", &afterAck)
	if afterAck.Value == nil {
		t.Fatal("Ack 后仍应能读取详情")
	}
	for _, action := range afterAck.Value.ActionItems {
		if action.Executed {
			t.Errorf("Ack 后行动项仍不能标记为已执行：%+v", action)
		}
	}
	if afterAck.Value.Runbook.Executed {
		t.Error("Ack 后 Runbook 仍不能标记为已执行")
	}
}

// ---------------------------------------------------------------------------
// camelCase 契约与 SSE 隔离
// ---------------------------------------------------------------------------

func TestIncidentJSONUsesCamelCaseContract(t *testing.T) {
	state := NewState()

	sli := findSLI(t, sliListForTest(t, state), "sli-payment-settlement-success")
	payload, err := json.Marshal(sli)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "sli",
		"id", "name", "formula", "source", "window", "exclusions", "unit", "direction", "directionLabel",
		"currentValue", "target", "status", "statusLabel", "complete", "missingElements", "errorBudget", "note", "evidence",
	)
	assertNoSnakeCaseKeys(t, decoded, "sli")
	budget, _ := decoded["errorBudget"].(map[string]any)
	requireJSONKeys(t, budget, "sli.errorBudget",
		"state", "stateLabel", "total", "consumed", "remaining", "remainingPercent", "burnRate",
		"burnRateWindow", "burnRateFormula", "exhaustionEta", "exhaustionFormula", "exhaustionNote",
		"minSamples", "availableSamples", "windowUnits", "note", "evidence",
	)

	alert := findAlert(t, alertListForTest(t, state), "alert-orders-ingest-freshness")
	payload, err = json.Marshal(alert)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "alertRule",
		"id", "name", "condition", "threshold", "for", "forSeconds", "severity", "severityLabel",
		"status", "statusLabel", "groupingKeys", "silencedBy", "suppresses", "lastFiredAt",
		"pendingSince", "sliIds", "notifications", "note", "evidence",
	)
	assertNoSnakeCaseKeys(t, decoded, "alertRule")
	notifications, _ := decoded["notifications"].([]any)
	if len(notifications) == 0 {
		t.Fatal("该规则必须包含通知记录")
	}
	first, _ := notifications[0].(map[string]any)
	requireJSONKeys(t, first, "alertRule.notifications[0]",
		"id", "channel", "channelLabel", "channelConfigured", "state", "stateLabel",
		"deliveredAt", "attempts", "note", "evidence",
	)

	detail := incidentDetailForTest(t, state, "inc-payment-settlement-lag")
	payload, err = json.Marshal(detail)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "incidentDetail",
		"incident", "timeline", "impact", "evidenceLinks", "evidenceGroups", "runbook",
		"rootCause", "actionItems", "recurrence", "mttr", "ackBoundary", "actionBoundary",
		"evidenceBoundary", "note", "evidence",
	)
	assertNoSnakeCaseKeys(t, decoded, "incidentDetail")
	summary, _ := decoded["incident"].(map[string]any)
	requireJSONKeys(t, summary, "incidentDetail.incident",
		"id", "title", "severity", "severityLabel", "owner", "status", "statusLabel", "ack",
		"detectedAt", "resolvedAt", "mttrSeconds", "mttrDisplay", "affectedAssetCount",
		"affectedProductCount", "affectedConsumerCount", "confirmedEvidenceCount",
		"temporalEvidenceCount", "recurrenceCount", "lastOccurredAt", "localOnly", "note", "evidence",
	)
	ack, _ := summary["ack"].(map[string]any)
	requireJSONKeys(t, ack, "incidentDetail.incident.ack",
		"status", "statusLabel", "acknowledged", "by", "at", "localOnly", "syncNote",
	)
	mttr, _ := decoded["mttr"].(map[string]any)
	requireJSONKeys(t, mttr, "incidentDetail.mttr", "state", "stateLabel", "seconds", "display", "formula", "note", "evidence")
	timeline, _ := decoded["timeline"].([]any)
	if len(timeline) != len(IncidentTimelineStages()) {
		t.Fatalf("时间线节点数不正确：%d", len(timeline))
	}
	event, _ := timeline[0].(map[string]any)
	requireJSONKeys(t, event, "incidentDetail.timeline[0]", "stage", "label", "at", "actor", "detail", "completed", "evidence")
	groups, _ := decoded["evidenceGroups"].([]any)
	if len(groups) != 2 {
		t.Fatalf("关联证据分组必须是两组：%d", len(groups))
	}
	group, _ := groups[0].(map[string]any)
	requireJSONKeys(t, group, "incidentDetail.evidenceGroups[0]", "confidence", "confidenceLabel", "confidenceNote", "count", "items")
	link, _ := group["items"].([]any)
	if len(link) == 0 {
		t.Fatal("已关联证据分组不能为空")
	}
	firstLink, _ := link[0].(map[string]any)
	requireJSONKeys(t, firstLink, "incidentDetail.evidenceGroups[0].items[0]",
		"id", "kind", "kindLabel", "refId", "title", "detail", "at", "confidence", "confidenceLabel", "confidenceNote", "evidence",
	)
	runbook, _ := decoded["runbook"].(map[string]any)
	requireJSONKeys(t, runbook, "incidentDetail.runbook", "id", "title", "url", "steps", "executed", "note", "evidence")
	recurrence, _ := decoded["recurrence"].(map[string]any)
	requireJSONKeys(t, recurrence, "incidentDetail.recurrence", "count", "lastOccurredAt", "window", "note", "evidence")
}

func TestIncidentStaysOutOfRealtimeSnapshot(t *testing.T) {
	payload, err := json.Marshal(NewState().Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, leaked := range []string{
		`"alertRules"`, `"burnRate"`, `"exhaustionEta"`, `"mttrSeconds"`, `"silencedBy"`,
		`"groupingKeys"`, `"confirmedEvidenceCount"`, `"evidenceGroups"`, `"runbook"`,
		`"recurrenceCount"`, `"incidents"`,
	} {
		if strings.Contains(text, leaked) {
			t.Fatalf("2 秒 SSE 快照不应携带事故域字段 %s", leaked)
		}
	}
}

// ---------------------------------------------------------------------------
// 深拷贝
// ---------------------------------------------------------------------------

func TestIncidentDeepCopyProtectsDemoState(t *testing.T) {
	state := NewState()

	first := sliListForTest(t, state)
	for _, sli := range first {
		if sli.Budget.BurnRate != nil {
			*sli.Budget.BurnRate = -999
		}
		if sli.CurrentValue != nil {
			*sli.CurrentValue = -1
		}
		sli.MissingElements = append(sli.MissingElements, "mutated")
	}
	second := sliListForTest(t, state)
	for _, sli := range second {
		if sli.Budget.BurnRate != nil && *sli.Budget.BurnRate == -999 {
			t.Error("SLI 列表读取必须返回深拷贝（burn rate 被改写）")
		}
		if sli.CurrentValue != nil && *sli.CurrentValue == -1 {
			t.Error("SLI 列表读取必须返回深拷贝（当前值被改写）")
		}
		for _, element := range sli.MissingElements {
			if element == "mutated" {
				t.Error("SLI 列表读取必须返回深拷贝（缺项被追加）")
			}
		}
	}

	alerts := alertListForTest(t, state)
	alerts[0].Suppresses[0].Reason = "mutated"
	alerts[0].GroupingKeys[0] = "mutated"
	alerts[0].Notifications[0].Note = "mutated"
	again := alertListForTest(t, state)
	if again[0].Suppresses[0].Reason == "mutated" || again[0].GroupingKeys[0] == "mutated" || again[0].Notifications[0].Note == "mutated" {
		t.Error("告警列表读取必须返回深拷贝")
	}

	detail := incidentDetailForTest(t, state, "inc-payment-settlement-lag")
	detail.Timeline[0].Detail = "mutated"
	detail.Impact.Assets[0].Name = "mutated"
	detail.EvidenceLinks[0].Title = "mutated"
	detail.ActionItems[0].Description = "mutated"
	detail.Runbook.Steps[0].Title = "mutated"
	if detail.Recurrence.LastOccurredAt != nil {
		*detail.Recurrence.LastOccurredAt = time.Time{}
	}
	secondDetail := incidentDetailForTest(t, state, "inc-payment-settlement-lag")
	if secondDetail.Timeline[0].Detail == "mutated" || secondDetail.Impact.Assets[0].Name == "mutated" ||
		secondDetail.EvidenceLinks[0].Title == "mutated" || secondDetail.ActionItems[0].Description == "mutated" ||
		secondDetail.Runbook.Steps[0].Title == "mutated" {
		t.Error("事故详情读取必须返回深拷贝")
	}
	if secondDetail.Recurrence.LastOccurredAt == nil || secondDetail.Recurrence.LastOccurredAt.IsZero() {
		t.Error("事故详情读取必须返回深拷贝（最近发生时间被改写）")
	}

	summaries := incidentSummariesForTest(t, state)
	summaries[0].Note = "mutated"
	if incidentSummariesForTest(t, state)[0].Note == "mutated" {
		t.Error("事故摘要读取必须返回副本")
	}
}
