package control

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// 辅助函数
// ---------------------------------------------------------------------------

func costSummaryForTest(t *testing.T, state *State, groupBy, basis string, from, to time.Time) CostSummary {
	t.Helper()
	query, err := ParseCostQuery(from.Format(time.RFC3339), to.Format(time.RFC3339), groupBy, basis, time.Now())
	if err != nil {
		t.Fatalf("ParseCostQuery(%s, %s) 失败：%v", groupBy, basis, err)
	}
	record := state.CostSummary(query)
	if record.State != DataStateCollected || record.Value == nil {
		t.Fatalf("成本汇总应为 collected：%+v", record)
	}
	return *record.Value
}

func assertDemoCostEvidence(t *testing.T, name string, meta EvidenceMeta) {
	t.Helper()
	if !meta.Valid() || meta.Origin != OriginDemo {
		t.Errorf("%s 必须是合法的 demo 证据：%+v", name, meta)
	}
	if meta.Source != "内置成本演示数据" {
		t.Errorf("%s 的 source 必须写明内置成本演示数据，得到 %q", name, meta.Source)
	}
	if meta.ObservedAt != nil {
		t.Errorf("%s 是演示数据，不能声明观测时间：%v", name, meta.ObservedAt)
	}
	if !meta.IsEstimate {
		t.Errorf("%s 的 isEstimate 必须为 true", name)
	}
	if meta.Unit != "CNY" {
		t.Errorf("%s 的单位必须是 CNY，得到 %q", name, meta.Unit)
	}
	if strings.TrimSpace(meta.Window) == "" || strings.TrimSpace(meta.Retention) == "" {
		t.Errorf("%s 必须写明统计窗口与保留范围：%+v", name, meta)
	}
}

func costGroupByKey(groups []CostGroup, key string) (CostGroup, bool) {
	for _, group := range groups {
		if group.Key == key {
			return group, true
		}
	}
	return CostGroup{}, false
}

// ---------------------------------------------------------------------------
// 演示数据覆盖与证据
// ---------------------------------------------------------------------------

func TestCostDemoCoversCategoriesDimensionsAndEvidence(t *testing.T) {
	state := NewState()
	now := time.Now()
	from := now.Add(-30 * 24 * time.Hour)

	summary := costSummaryForTest(t, state, "category", "estimate", from, now)
	if len(summary.Groups) != len(CostCategories()) {
		t.Fatalf("类别归集应覆盖 %d 个类别，得到 %d", len(CostCategories()), len(summary.Groups))
	}
	for _, category := range CostCategories() {
		group, ok := costGroupByKey(summary.Groups, string(category))
		if !ok {
			t.Errorf("缺少成本类别 %q", category)
			continue
		}
		if group.Label != CostCategoryLabel(category) {
			t.Errorf("类别 %q 的标签应为 %q，得到 %q", category, CostCategoryLabel(category), group.Label)
		}
		if len(group.Amounts) != 1 || group.Amounts[0].Basis != CostBasisEstimate {
			t.Errorf("basis=estimate 的类别 %q 只能有估算口径：%+v", category, group.Amounts)
		}
		if group.Amounts[0].Amount <= 0 {
			t.Errorf("类别 %q 的估算金额应为正：%+v", category, group.Amounts)
		}
	}

	for groupBy, want := range map[CostGroupBy]int{
		CostGroupByProject:     4,
		CostGroupByEnvironment: 3,
		CostGroupByOwner:       5,
		CostGroupByPipeline:    5,
		CostGroupByAsset:       5,
	} {
		dimensionSummary := costSummaryForTest(t, state, string(groupBy), "estimate", from, now)
		if len(dimensionSummary.Groups) < want {
			t.Errorf("%s 维度应至少覆盖 %d 个分组，得到 %d", groupBy, want, len(dimensionSummary.Groups))
		}
	}

	state.mu.RLock()
	records := append([]CostRecord(nil), state.costs.records...)
	state.mu.RUnlock()
	if len(records) == 0 {
		t.Fatal("成本演示数据不能为空")
	}
	basesByCategory := map[CostCategory]map[CostBasisKind]bool{}
	for _, record := range records {
		if err := record.Attribution.Validate(); err != nil {
			t.Errorf("记录 %q 的归集维度非法：%v", record.ID, err)
		}
		if record.Currency != "CNY" {
			t.Errorf("记录 %q 的币种应为 CNY，得到 %q", record.ID, record.Currency)
		}
		if record.DataDelayHours <= 0 {
			t.Errorf("记录 %q 必须写明成本延迟小时数：%+v", record.ID, record)
		}
		if record.Basis == CostBasisActualBilling && record.DataDelayHours != 72 {
			t.Errorf("实际账单口径必须披露 72 小时延迟，记录 %q 得到 %d", record.ID, record.DataDelayHours)
		}
		if record.Basis == CostBasisEstimate {
			if want := CostCategoryEstimateDelayHours(record.Category); record.DataDelayHours != want {
				t.Errorf("估算记录 %q（%s）的延迟应为 %d 小时，得到 %d", record.ID, record.Category, want, record.DataDelayHours)
			}
		}
		if record.Basis == CostBasisForecast && record.DataDelayHours < 24 {
			t.Errorf("预测记录 %q 的延迟不应小于 24 小时，得到 %d", record.ID, record.DataDelayHours)
		}
		if !record.IsEstimate {
			t.Errorf("演示成本记录 %q 的 isEstimate 必须为 true", record.ID)
		}
		if !strings.Contains(record.BillingStatus, "not-bill") {
			t.Errorf("记录 %q 必须标注非账单：%q", record.ID, record.BillingStatus)
		}
		if record.Note == "" || record.Source != "内置成本演示数据" {
			t.Errorf("记录 %q 必须写明来源与口径说明：%+v", record.ID, record)
		}
		assertDemoCostEvidence(t, record.ID, record.Evidence)
		if basesByCategory[record.Category] == nil {
			basesByCategory[record.Category] = map[CostBasisKind]bool{}
		}
		basesByCategory[record.Category][record.Basis] = true
	}
	if len(basesByCategory[CostCategoryModelInference]) != 1 || !basesByCategory[CostCategoryModelInference][CostBasisEstimate] {
		t.Errorf("模型调用只允许估算口径，得到 %+v", basesByCategory[CostCategoryModelInference])
	}
	for _, record := range records {
		if record.Category == CostCategoryModelInference && !strings.Contains(record.Note, "尚未接入真实模型调用") {
			t.Errorf("模型调用记录必须说明未接入真实调用：%q", record.Note)
		}
	}
	assertDemoCostEvidence(t, "summary", summary.Evidence)
}

// ---------------------------------------------------------------------------
// 三种口径分离
// ---------------------------------------------------------------------------

func TestCostBasisSeparationAndMixedBasis(t *testing.T) {
	state := NewState()
	now := time.Now()
	from := now.Add(-30 * 24 * time.Hour)
	to := now.Add(CostForecastHorizonDays * 24 * time.Hour)

	all := costSummaryForTest(t, state, "category", "all", from, to)
	if !all.MixedBasis {
		t.Fatalf("basis=all 且包含三种口径时必须标记 mixedBasis：%+v", all.Totals)
	}
	if all.BasisFilter != CostBasisFilterAll || all.BasisFilterLabel != CostBasisFilterLabel(CostBasisFilterAll) {
		t.Fatalf("口径过滤标签不一致：%+v", all)
	}
	if len(all.Totals) != 3 {
		t.Fatalf("basis=all 必须分别返回三种口径，得到 %d 个切片", len(all.Totals))
	}
	wantOrder := []CostBasisKind{CostBasisActualBilling, CostBasisEstimate, CostBasisForecast}
	for index, slice := range all.Totals {
		if slice.Basis != wantOrder[index] {
			t.Errorf("总计切片顺序应为 actual-billing → estimate → forecast，第 %d 项为 %q", index, slice.Basis)
		}
		if slice.Amount <= 0 || slice.RecordCount == 0 {
			t.Errorf("口径 %q 应有正金额与样本数：%+v", slice.Basis, slice)
		}
		if !slice.IsEstimate || !strings.Contains(slice.BillingStatus, "not-bill") {
			t.Errorf("演示口径 %q 必须标注估算与非账单：%+v", slice.Basis, slice)
		}
	}
	for _, token := range []string{"实际账单", "估算成本", "预测成本", "禁止相加"} {
		if !strings.Contains(all.MixedBasisNote, token) {
			t.Errorf("混合口径说明必须包含 %q：%s", token, all.MixedBasisNote)
		}
	}
	// 每种口径的分组金额合计必须等于对应总计；不同口径之间不能求和。
	for _, slice := range all.Totals {
		sum := 0.0
		for _, group := range all.Groups {
			for _, groupSlice := range group.Amounts {
				if groupSlice.Basis == slice.Basis {
					sum += groupSlice.Amount
				}
			}
		}
		if math.Abs(sum-slice.Amount) > 0.05 {
			t.Errorf("口径 %q 的分组合计 %.2f 与总计 %.2f 不一致", slice.Basis, sum, slice.Amount)
		}
	}
	payload, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"combinedTotal", "totalAmount", "grandTotal", "mixedTotal"} {
		if strings.Contains(string(payload), `"`+forbidden+`"`) {
			t.Errorf("成本汇总不得提供跨口径合计字段 %q", forbidden)
		}
	}

	estimate := costSummaryForTest(t, state, "category", "estimate", from, now)
	if estimate.MixedBasis || len(estimate.Totals) != 1 || estimate.Totals[0].Basis != CostBasisEstimate {
		t.Fatalf("单一口径不应标记 mixedBasis：%+v", estimate)
	}
	actual := costSummaryForTest(t, state, "category", "actual-billing", from, now)
	if actual.MixedBasis || len(actual.Totals) != 1 || actual.Totals[0].Basis != CostBasisActualBilling {
		t.Fatalf("actual-billing 只能返回账单口径：%+v", actual.Totals)
	}
	forecast := costSummaryForTest(t, state, "category", "forecast", now, to)
	if forecast.MixedBasis || len(forecast.Totals) != 1 || forecast.Totals[0].Basis != CostBasisForecast {
		t.Fatalf("forecast 只能返回预测口径：%+v", forecast.Totals)
	}
	// 同一分组不得出现跨口径合并字段。
	for _, group := range all.Groups {
		if len(group.Amounts) == 0 {
			t.Errorf("分组 %q 缺少口径切片", group.Key)
		}
	}
}

// ---------------------------------------------------------------------------
// 维度归集、排序与下钻
// ---------------------------------------------------------------------------

func TestCostGroupingSortingAndDrilldown(t *testing.T) {
	state := NewState()
	now := time.Now()
	from := now.Add(-30 * 24 * time.Hour)

	pipelines := costSummaryForTest(t, state, "pipeline", "estimate", from, now)
	eventsGroup, ok := costGroupByKey(pipelines.Groups, "pl-events")
	if !ok {
		t.Fatalf("pipeline 维度必须包含 pl-events：%+v", pipelines.Groups)
	}
	if eventsGroup.Label != "用户行为流式同步" {
		t.Errorf("pl-events 的标签应来自快照链路名，得到 %q", eventsGroup.Label)
	}
	if len(eventsGroup.Detail) != costGroupDetailLimit || !eventsGroup.DetailTruncated {
		t.Errorf("pl-events 的明细应按上限截断：len=%d truncated=%v", len(eventsGroup.Detail), eventsGroup.DetailTruncated)
	}
	if eventsGroup.DetailNote == "" {
		t.Error("截断的明细必须写明说明")
	}
	for _, record := range eventsGroup.Detail {
		if record.Attribution.PipelineID != "pl-events" {
			t.Errorf("pl-events 明细混入了其他链路：%+v", record.Attribution)
		}
	}
	for index := 1; index < len(pipelines.Groups); index++ {
		previous, _ := costGroupAmount(pipelines.Groups[index-1], CostBasisEstimate)
		current, _ := costGroupAmount(pipelines.Groups[index], CostBasisEstimate)
		if current > previous+0.001 {
			t.Errorf("分组应按估算金额降序：%q=%.2f 排在 %q=%.2f 之后", pipelines.Groups[index-1].Key, previous, pipelines.Groups[index].Key, current)
		}
	}

	assets := costSummaryForTest(t, state, "asset", "estimate", from, now)
	orders, ok := costGroupByKey(assets.Groups, "orders")
	if !ok || orders.Label != "fact_orders" {
		t.Errorf("asset 维度应按资产 ID 归集并使用快照展示名：%+v", orders)
	}
	unattributed, ok := costGroupByKey(assets.Groups, "unattributed-asset")
	if !ok || unattributed.Label != "未归集" {
		t.Errorf("资产维度必须显式列出未归集成本：%+v", assets.Groups)
	}

	owners := costSummaryForTest(t, state, "owner", "estimate", from, now)
	if len(owners.Groups) < 5 {
		t.Errorf("Owner 维度应至少覆盖 5 个 Owner，得到 %d", len(owners.Groups))
	}
}

// ---------------------------------------------------------------------------
// 预算与预测超支
// ---------------------------------------------------------------------------

func TestCostBudgetProgressAndForecastOverage(t *testing.T) {
	state := NewState()
	collection := state.CostBudgets()
	if collection.State != DataStateCollected || len(collection.Items) < 3 {
		t.Fatalf("预算集合应至少包含 3 个预算：%+v", collection)
	}
	assertDemoCostEvidence(t, "budgets", collection.Evidence)
	byID := map[string]Budget{}
	for _, budget := range collection.Items {
		byID[budget.ID] = budget
		if budget.LimitAmount <= 0 || budget.Currency != "CNY" {
			t.Errorf("预算 %q 的限额或币种非法：%+v", budget.ID, budget)
		}
		if budget.ConsumedActual < 0 || budget.ConsumedEstimate <= 0 {
			t.Errorf("预算 %q 必须分别给出实际与估算消耗：%+v", budget.ID, budget)
		}
		if budget.DataDelayHours != 72 || !strings.Contains(budget.DelayNote, "72") {
			t.Errorf("预算 %q 必须披露 72 小时账单延迟：%+v", budget.ID, budget)
		}
		if budget.ForecastBasis != CostBasisForecast || !strings.Contains(budget.ForecastMethod, "不是机器学习") {
			t.Errorf("预算 %q 的预测口径与方法必须写明：%+v", budget.ID, budget)
		}
		if !budget.Evidence.Valid() {
			t.Errorf("预算 %q 缺少合法证据", budget.ID)
		}
	}

	over, ok := byID["budget-finance-owner"]
	if !ok {
		t.Fatal("缺少已超支演示预算 budget-finance-owner")
	}
	if over.Status != BudgetStatusOverBudget || over.StatusLabel != BudgetStatusLabel(BudgetStatusOverBudget) {
		t.Errorf("budget-finance-owner 应为已超支：%+v", over)
	}
	if over.ProgressEstimate < 100 || over.ConsumedEstimate <= over.LimitAmount {
		t.Errorf("已超支预算的估算进度必须 ≥ 100%%：%+v", over)
	}
	if over.ConsumedActual <= 0 || over.ProgressActual >= over.ProgressEstimate {
		t.Errorf("实际账单口径应低于估算口径（账单延迟），且不能为零：%+v", over)
	}
	if over.ForecastOverageAt == nil {
		t.Fatalf("已超支预算必须给出预测超支时间：%+v", over)
	}
	if over.ForecastOverageAt.Before(time.Now()) || over.ForecastOverageAt.After(time.Now().Add(31*24*time.Hour)) {
		t.Errorf("预测超支时间应落在未来 30 天预测周期内：%v", over.ForecastOverageAt)
	}
	if !over.HardLimit || !over.QuotaEnforced {
		t.Errorf("已超支预算应演示硬限制与配额：%+v", over)
	}

	near, ok := byID["budget-growth-project"]
	if !ok {
		t.Fatal("缺少接近超支演示预算 budget-growth-project")
	}
	if near.Status != BudgetStatusNearLimit || near.ProgressEstimate < 80 || near.ProgressEstimate >= 100 {
		t.Errorf("budget-growth-project 应为接近超支：%+v", near)
	}

	healthy, ok := byID["budget-dev-environment"]
	if !ok {
		t.Fatal("缺少健康演示预算 budget-dev-environment")
	}
	if healthy.Status != BudgetStatusHealthy || healthy.ProgressEstimate >= 80 {
		t.Errorf("budget-dev-environment 应为健康：%+v", healthy)
	}
	if healthy.ForecastOverageAt != nil {
		t.Errorf("健康预算不应给出预测超支时间：%+v", healthy.ForecastOverageAt)
	}

	payload, err := json.Marshal(collection.Items)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"consumedTotal", "combinedConsumed", "totalConsumed"} {
		if strings.Contains(string(payload), `"`+forbidden+`"`) {
			t.Errorf("预算不得把实际与估算消耗合并成 %q", forbidden)
		}
	}
}

// ---------------------------------------------------------------------------
// 单位经济性与分母为 0
// ---------------------------------------------------------------------------

func TestCostUnitEconomicsNotApplicableAndBasis(t *testing.T) {
	state := NewState()
	record := state.CostUnitEconomics(CostWindow7d)
	if record.State != DataStateCollected || record.Value == nil {
		t.Fatalf("单位经济性应为 collected：%+v", record)
	}
	units := record.Value
	if units.NumeratorBasis != CostBasisEstimate || !strings.Contains(units.Note, "避免把实际账单与估算相加") {
		t.Errorf("单位经济性必须只使用估算口径作为分子：%+v", units)
	}
	if len(units.Metrics) != 4 {
		t.Fatalf("单位经济性必须包含 4 个指标，得到 %d", len(units.Metrics))
	}
	byID := map[string]UnitMetric{}
	for _, metric := range units.Metrics {
		byID[metric.ID] = metric
		if metric.NumeratorAmount <= 0 {
			t.Errorf("指标 %q 的估算分子应为正：%+v", metric.ID, metric)
		}
		if metric.NumeratorBasis != CostBasisEstimate {
			t.Errorf("指标 %q 的分子口径必须是 estimate：%+v", metric.ID, metric)
		}
		if metric.Window == "" || metric.DenominatorLabel == "" || metric.DenominatorSource == "" {
			t.Errorf("指标 %q 必须写明窗口、分母口径与来源：%+v", metric.ID, metric)
		}
		assertDemoCostEvidence(t, "unit."+metric.ID, metric.Evidence)
	}

	consumer, ok := byID["per-consumer"]
	if !ok {
		t.Fatal("缺少 per-consumer 指标")
	}
	if consumer.Denominator != 0 || consumer.State != UnitMetricNotApplicable || consumer.Value != nil {
		t.Fatalf("per-consumer 的分母为 0 时必须返回 not-applicable 且 value=null：%+v", consumer)
	}
	if !strings.Contains(consumer.Reason, "分母为 0") {
		t.Errorf("not-applicable 必须写明分母为 0 的原因：%q", consumer.Reason)
	}
	payload, err := json.Marshal(consumer)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(payload), `"value":null`) || !strings.Contains(string(payload), `"state":"not-applicable"`) {
		t.Errorf("not-applicable 指标的 JSON 必须是 value=null / state=not-applicable：%s", payload)
	}

	for _, id := range []string{"per-million-events", "per-successful-run", "per-core-table"} {
		metric, ok := byID[id]
		if !ok {
			t.Errorf("缺少指标 %q", id)
			continue
		}
		if metric.State != UnitMetricOK || metric.Value == nil || metric.Denominator <= 0 {
			t.Errorf("指标 %q 应有有效分母与数值：%+v", id, metric)
		}
	}
	if byID["per-core-table"].Denominator != float64(len(NewState().Snapshot().Assets)) {
		t.Errorf("每张核心表成本的分母应为目录核心表数：%+v", byID["per-core-table"])
	}
}

// ---------------------------------------------------------------------------
// 异常规则、贡献者与样本不足
// ---------------------------------------------------------------------------

func TestCostAnomaliesContributorsAndSampleInsufficient(t *testing.T) {
	state := NewState()
	collection := state.CostAnomalies(CostWindow7d)
	if collection.State != DataStateCollected || len(collection.Items) < 2 {
		t.Fatalf("最近 7 天应至少返回 2 个成本异常：%+v", collection)
	}
	assertDemoCostEvidence(t, "anomalies", collection.Evidence)

	var stream *CostAnomaly
	var insufficient *CostAnomaly
	for index := range collection.Items {
		item := &collection.Items[index]
		if item.IsMachineLearning {
			t.Errorf("成本异常不得声称机器学习：%+v", item)
		}
		if !strings.Contains(item.Method, "不是机器学习") || !strings.Contains(item.Rule, "阈值") {
			t.Errorf("异常必须写明规则 / 阈值判定：%+v", item)
		}
		if item.DataDelayHours <= 0 || item.DelayNote == "" {
			t.Errorf("异常必须披露成本延迟：%+v", item)
		}
		if item.SampleSufficient {
			if item.Category == CostCategoryStreamCompute {
				stream = item
			}
		} else if item.Category == CostCategoryModelInference {
			insufficient = item
		}
	}
	if stream == nil {
		t.Fatalf("缺少环比上升的流计算异常：%+v", collection.Items)
	}
	if stream.ChangeRate == nil || *stream.ChangeRate < costAnomalyThresholdPercent {
		t.Errorf("流计算异常必须满足环比阈值：%+v", stream)
	}
	if stream.Delta < costAnomalyMinimumDelta {
		t.Errorf("流计算异常必须满足最小增额：%+v", stream)
	}
	if len(stream.Contributors) == 0 || stream.ContributorCount != len(stream.Contributors) {
		t.Fatalf("异常必须给出贡献者清单：%+v", stream)
	}
	shareSum := 0.0
	for index, contributor := range stream.Contributors {
		if contributor.Delta > 0 {
			shareSum += contributor.Share
		}
		if index > 0 && contributor.Delta > stream.Contributors[index-1].Delta {
			t.Errorf("贡献者必须按增额降序：%+v", stream.Contributors)
		}
		if contributor.Dimension != CostGroupByPipeline {
			t.Errorf("贡献者维度应为 pipeline：%+v", contributor)
		}
	}
	if math.Abs(shareSum-100) > 0.05 {
		t.Errorf("正增额贡献者占比之和应为 100%%，得到 %.2f", shareSum)
	}
	if stream.Contributors[0].Key != "pl-events" || stream.Contributors[0].Label != "用户行为流式同步" {
		t.Errorf("流计算异常的首要贡献者应为 pl-events：%+v", stream.Contributors[0])
	}

	if insufficient == nil {
		t.Fatalf("缺少样本不足的模型调用异常：%+v", collection.Items)
	}
	if insufficient.ChangeRate != nil {
		t.Errorf("样本不足时不应给出确定环比：%+v", insufficient.ChangeRate)
	}
	if insufficient.SampleSize >= insufficient.MinimumSample {
		t.Errorf("样本不足记录必须低于最小样本：%+v", insufficient)
	}
	if !strings.Contains(insufficient.Conclusion, "样本不足") || !strings.Contains(insufficient.Conclusion, "不生成确定异常结论") {
		t.Errorf("样本不足必须明确不生成确定结论：%q", insufficient.Conclusion)
	}

	monthly := state.CostAnomalies(CostWindow30d)
	foundNetwork := false
	for _, item := range monthly.Items {
		if item.SampleSufficient && item.Category == CostCategoryNetworkEgress {
			foundNetwork = true
			if item.ChangeRate == nil || *item.ChangeRate < costAnomalyThresholdPercent {
				t.Errorf("30 天网络出口异常必须满足阈值：%+v", item)
			}
		}
	}
	if !foundNetwork {
		t.Errorf("30 天窗口应包含网络出口异常：%+v", monthly.Items)
	}

	daily := state.CostAnomalies(CostWindow24h)
	if len(daily.Items) < 2 {
		t.Fatalf("24 小时窗口也应保留至少 2 个观察项：%+v", daily)
	}
	for _, item := range daily.Items {
		if item.SampleSufficient {
			t.Errorf("24 小时窗口的样本不足以给出确定异常：%+v", item)
		}
	}
}

// ---------------------------------------------------------------------------
// 参数校验
// ---------------------------------------------------------------------------

func TestCostQueryValidation(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name           string
		from, to       string
		groupBy, basis string
	}{
		{name: "unknown groupBy", groupBy: "warehouse", basis: "all"},
		{name: "unknown basis", groupBy: "category", basis: "blended"},
		{name: "from after to", from: now.Format(time.RFC3339), to: now.Add(-time.Hour).Format(time.RFC3339)},
		{name: "out of range", from: now.Add(-200 * 24 * time.Hour).Format(time.RFC3339), to: now.Add(-199 * 24 * time.Hour).Format(time.RFC3339)},
		{name: "only from", from: now.Add(-time.Hour).Format(time.RFC3339)},
		{name: "invalid time", from: "yesterday", to: now.Format(time.RFC3339)},
		{name: "future too far", from: now.Format(time.RFC3339), to: now.Add(60 * 24 * time.Hour).Format(time.RFC3339)},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := ParseCostQuery(testCase.from, testCase.to, testCase.groupBy, testCase.basis, now); !errors.Is(err, ErrCostQueryInvalid) {
				t.Fatalf("应返回 ErrCostQueryInvalid，得到 %v", err)
			}
		})
	}

	all, err := ParseCostQuery("", "", "", "", now)
	if err != nil {
		t.Fatal(err)
	}
	if all.GroupBy != CostGroupByCategory || all.Basis != CostBasisFilterAll {
		t.Errorf("默认查询应为 category / all：%+v", all)
	}
	if !all.From.Before(now) || !all.To.After(now) {
		t.Errorf("basis=all 的默认窗口应同时覆盖历史与预测：%+v", all)
	}
	forecast, err := ParseCostQuery("", "", "", "forecast", now)
	if err != nil {
		t.Fatal(err)
	}
	if forecast.From.Before(now.Add(-time.Minute)) || forecast.To.Before(now.Add(29*24*time.Hour)) {
		t.Errorf("forecast 的默认窗口应指向未来 30 天：%+v", forecast)
	}

	if window, err := ParseCostWindow(""); err != nil || window != CostWindow7d {
		t.Errorf("空 window 应默认 7d，得到 %q / %v", window, err)
	}
	for _, raw := range []string{"24h", "7d", "30d"} {
		if _, err := ParseCostWindow(raw); err != nil {
			t.Errorf("window=%q 应合法：%v", raw, err)
		}
	}
	for _, raw := range []string{"1h", "90d", "abc", "7"} {
		if _, err := ParseCostWindow(raw); !errors.Is(err, ErrCostQueryInvalid) {
			t.Errorf("window=%q 应返回 ErrCostQueryInvalid，得到 %v", raw, err)
		}
	}
}

// ---------------------------------------------------------------------------
// 接口状态码与载荷
// ---------------------------------------------------------------------------

func TestCostEndpointsReturnStatusAndStates(t *testing.T) {
	state := NewState()
	server := httptest.NewServer(NewHandler(state, ""))
	defer server.Close()

	getJSON := func(t *testing.T, path string, target any) int {
		t.Helper()
		response, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if target != nil {
			if err := json.NewDecoder(response.Body).Decode(target); err != nil {
				t.Fatal(err)
			}
		}
		return response.StatusCode
	}

	var summary Record[CostSummary]
	if status := getJSON(t, "/api/v1/costs?groupBy=category&basis=all", &summary); status != http.StatusOK {
		t.Fatalf("成本汇总应返回 200，得到 %d", status)
	}
	if summary.State != DataStateCollected || summary.Value == nil || !summary.Value.MixedBasis {
		t.Fatalf("成本汇总应返回已采集的混合口径载荷：%+v", summary)
	}
	var budgets Collection[Budget]
	if status := getJSON(t, "/api/v1/costs/budgets", &budgets); status != http.StatusOK {
		t.Fatalf("预算接口应返回 200，得到 %d", status)
	}
	if budgets.State != DataStateCollected || len(budgets.Items) < 3 {
		t.Fatalf("预算接口应返回至少 3 个预算：%+v", budgets)
	}
	var units Record[UnitEconomics]
	if status := getJSON(t, "/api/v1/costs/units?window=24h", &units); status != http.StatusOK {
		t.Fatalf("单位经济性应返回 200，得到 %d", status)
	}
	if units.State != DataStateCollected || units.Value == nil || units.Value.Window != CostWindow24h {
		t.Fatalf("单位经济性载荷不正确：%+v", units)
	}
	var anomalies Collection[CostAnomaly]
	if status := getJSON(t, "/api/v1/costs/anomalies?window=7d", &anomalies); status != http.StatusOK {
		t.Fatalf("成本异常应返回 200，得到 %d", status)
	}
	if anomalies.State != DataStateCollected || len(anomalies.Items) < 2 {
		t.Fatalf("成本异常应返回至少 2 条：%+v", anomalies)
	}

	now := time.Now()
	badQueries := []string{
		"/api/v1/costs?groupBy=warehouse",
		"/api/v1/costs?basis=blended",
		"/api/v1/costs?from=" + now.Format(time.RFC3339) + "&to=" + now.Add(-time.Hour).Format(time.RFC3339),
		"/api/v1/costs?from=" + now.Add(-200*24*time.Hour).Format(time.RFC3339) + "&to=" + now.Add(-199*24*time.Hour).Format(time.RFC3339),
		"/api/v1/costs/units?window=1h",
		"/api/v1/costs/units?window=abc",
		"/api/v1/costs/anomalies?window=90d",
	}
	for _, path := range badQueries {
		if status := getJSON(t, path, nil); status != http.StatusBadRequest {
			t.Errorf("%s 应返回 400，得到 %d", path, status)
		}
	}
}

// ---------------------------------------------------------------------------
// camelCase 契约与 SSE 隔离
// ---------------------------------------------------------------------------

func TestCostJSONUsesCamelCaseContract(t *testing.T) {
	state := NewState()
	now := time.Now()
	summary := costSummaryForTest(t, state, "category", "all", now.Add(-30*24*time.Hour), now.Add(CostForecastHorizonDays*24*time.Hour))
	payload, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "costSummary",
		"groupBy", "groupByLabel", "basisFilter", "basisFilterLabel", "from", "to", "windowLabel",
		"currency", "groups", "totals", "mixedBasis", "mixedBasisNote", "recordCount",
		"dataDelayHours", "delayNote", "isRealTime", "telemetryNote", "source", "note", "evidence",
	)
	firstGroup, _ := decoded["groups"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstGroup, "costSummary.groups[]",
		"key", "label", "dimension", "amounts", "recordCount", "currency", "dataDelayHours",
		"detail", "detailTruncated",
	)
	firstAmount, _ := firstGroup["amounts"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstAmount, "costSummary.groups[].amounts[]",
		"basis", "basisLabel", "amount", "currency", "recordCount", "isEstimate", "billingStatus", "dataDelayHours",
	)
	firstDetail, _ := firstGroup["detail"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstDetail, "costSummary.groups[].detail[]",
		"id", "category", "categoryLabel", "attribution", "from", "to", "windowLabel", "amount",
		"currency", "basis", "basisLabel", "billingStatus", "isEstimate", "dataDelayHours",
		"delayNote", "source", "note", "evidence",
	)
	attribution, _ := firstDetail["attribution"].(map[string]any)
	requireJSONKeys(t, attribution, "costSummary.groups[].detail[].attribution",
		"project", "environment", "domain", "owner", "pipelineId", "assetId", "warehouse",
	)
	assertNoSnakeCaseKeys(t, decoded, "costSummary")

	budgets := state.CostBudgets()
	budgetPayload, err := json.Marshal(budgets.Items[0])
	if err != nil {
		t.Fatal(err)
	}
	var decodedBudget map[string]any
	if err := json.Unmarshal(budgetPayload, &decodedBudget); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decodedBudget, "budget",
		"id", "name", "scope", "scopeValue", "scopeLabel", "limitAmount", "currency", "period",
		"periodLabel", "periodStart", "periodEnd", "consumedActual", "consumedEstimate",
		"progressActual", "progressEstimate", "forecastBasis", "forecastBasisLabel",
		"forecastPeriodStart", "forecastPeriodEnd", "forecastPeriodEndAmount", "forecastProgress",
		"forecastOverageNote", "forecastMethod", "status", "statusLabel", "statusReason",
		"alertThreshold", "hardLimit", "quotaEnforced", "dataDelayHours", "delayNote", "note", "evidence",
	)
	assertNoSnakeCaseKeys(t, decodedBudget, "budget")

	units := state.CostUnitEconomics(CostWindow7d)
	unitPayload, err := json.Marshal(units.Value)
	if err != nil {
		t.Fatal(err)
	}
	var decodedUnits map[string]any
	if err := json.Unmarshal(unitPayload, &decodedUnits); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decodedUnits, "unitEconomics",
		"window", "windowLabel", "from", "to", "currency", "numeratorBasis", "numeratorBasisLabel",
		"metrics", "dataDelayHours", "delayNote", "isRealTime", "telemetryNote", "source", "note", "evidence",
	)
	firstMetric, _ := decodedUnits["metrics"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstMetric, "unitEconomics.metrics[]",
		"id", "label", "numeratorAmount", "numeratorBasis", "numeratorBasisLabel",
		"numeratorCategories", "numeratorCategoryLabels", "currency", "denominator",
		"denominatorUnit", "denominatorLabel", "denominatorSource", "value", "state",
		"reason", "window", "note", "dataDelayHours", "evidence",
	)
	assertNoSnakeCaseKeys(t, decodedUnits, "unitEconomics")

	anomalies := state.CostAnomalies(CostWindow7d)
	anomalyPayload, err := json.Marshal(anomalies.Items[0])
	if err != nil {
		t.Fatal(err)
	}
	var decodedAnomaly map[string]any
	if err := json.Unmarshal(anomalyPayload, &decodedAnomaly); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decodedAnomaly, "costAnomaly",
		"id", "category", "categoryLabel", "scope", "window", "windowLabel", "from", "to",
		"baselineFrom", "baselineTo", "basis", "basisLabel", "currentAmount", "baselineAmount",
		"delta", "changeRate", "currency", "rule", "ruleType", "thresholdPercent", "minimumDelta",
		"isMachineLearning", "method", "contributors", "contributorCount", "sampleSize",
		"minimumSample", "sampleSufficient", "conclusion", "dataDelayHours", "delayNote", "note", "evidence",
	)
	firstContributor, _ := decodedAnomaly["contributors"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstContributor, "costAnomaly.contributors[]",
		"dimension", "key", "label", "currentAmount", "baselineAmount", "delta", "share", "currency",
	)
	assertNoSnakeCaseKeys(t, decodedAnomaly, "costAnomaly")
}

func TestCostStaysOutOfRealtimeSnapshot(t *testing.T) {
	payload, err := json.Marshal(NewState().Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, leaked := range []string{
		`"costs"`, `"budgets"`, `"mixedBasis"`, `"unitEconomics"`, `"costAnomaly"`,
		`"consumedEstimate"`, `"forecastOverageAt"`, `"telemetryNote"`, `"per-million-events"`,
	} {
		if strings.Contains(text, leaked) {
			t.Fatalf("2 秒 SSE 快照不应携带成本域字段 %s", leaked)
		}
	}
}

// ---------------------------------------------------------------------------
// 深拷贝
// ---------------------------------------------------------------------------

func TestCostDeepCopyProtectsDemoState(t *testing.T) {
	state := NewState()
	now := time.Now()
	query, err := ParseCostQuery(now.Add(-30*24*time.Hour).Format(time.RFC3339), now.Format(time.RFC3339), "category", "estimate", now)
	if err != nil {
		t.Fatal(err)
	}
	first := state.CostSummary(query)
	first.Value.Groups[0].Amounts[0].Amount = -1
	first.Value.Groups[0].Detail[0].Amount = -1
	first.Value.Groups[0].Detail[0].Attribution.Project = "mutated"
	second := state.CostSummary(query)
	if second.Value.Groups[0].Amounts[0].Amount <= 0 {
		t.Fatal("成本汇总必须深拷贝，调用方不能修改共享演示金额")
	}
	if second.Value.Groups[0].Detail[0].Attribution.Project == "mutated" {
		t.Fatal("成本明细必须深拷贝，调用方不能修改共享归集维度")
	}

	budgets := state.CostBudgets()
	budgets.Items[0].Name = "mutated"
	budgetsAgain := state.CostBudgets()
	if budgetsAgain.Items[0].Name == "mutated" {
		t.Fatal("预算集合必须深拷贝")
	}
	for index := range budgets.Items {
		if budgets.Items[index].ForecastOverageAt != nil {
			*budgets.Items[index].ForecastOverageAt = time.Time{}
			break
		}
	}
	third := state.CostBudgets()
	found := false
	for _, budget := range third.Items {
		if budget.ForecastOverageAt != nil && !budget.ForecastOverageAt.IsZero() {
			found = true
		}
	}
	if !found {
		t.Fatal("预算的预测超支时间指针必须深拷贝")
	}
}
