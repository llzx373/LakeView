package control

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// qualityEvidencesOf 收集一个资产质量明细中的全部证据块，便于统一断言“全部是 demo”。
func qualityEvidencesOf(quality AssetQuality) map[string]EvidenceMeta {
	evidences := map[string]EvidenceMeta{
		"asset": quality.Evidence,
		"score": quality.Score.ScoreEvidence,
		"trend": quality.Trend.Evidence,
		"drift": quality.Drift.Evidence,
	}
	for _, rule := range quality.Rules {
		evidences["rule."+rule.ID] = rule.Evidence
	}
	for _, result := range quality.Results {
		evidences["result."+result.RuleID] = result.Evidence
		evidences["sample."+result.RuleID] = result.Samples.Evidence
	}
	for _, incident := range quality.Incidents {
		evidences["incident."+incident.ID] = incident.Evidence
	}
	return evidences
}

func assertDemoQualityEvidence(t *testing.T, name string, meta EvidenceMeta) {
	t.Helper()
	if !meta.Valid() || meta.Origin != OriginDemo {
		t.Errorf("%s 必须是合法的 demo 证据：%+v", name, meta)
	}
	if meta.Source != "内置质量演示数据" {
		t.Errorf("%s 的 source 必须写明内置质量演示数据，得到 %q", name, meta.Source)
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

func demoQualityForTest(t *testing.T) (*State, []Asset, func(string) (AssetQuality, bool)) {
	t.Helper()
	state := NewState()
	assets := state.Snapshot().Assets
	if len(assets) != 5 {
		t.Fatalf("演示目录应有 5 张资产，得到 %d", len(assets))
	}
	return state, assets, state.AssetQualityByID
}

func qualityResultForRule(t *testing.T, quality AssetQuality, ruleID string) QualityCheckResult {
	t.Helper()
	for _, result := range quality.Results {
		if result.RuleID == ruleID {
			return result
		}
	}
	t.Fatalf("规则 %q 没有最近结果", ruleID)
	return QualityCheckResult{}
}

func TestQualityScoreFormulaAndDegradation(t *testing.T) {
	scoreInput := func(enabled bool, status QualityResultStatus) QualityRuleScoreInput {
		return QualityRuleScoreInput{RuleID: "r", Enabled: enabled, Status: status}
	}
	cases := []struct {
		name        string
		inputs      []QualityRuleScoreInput
		wantState   QualityScoreState
		wantValue   *float64
		wantEval    int
		wantPartial bool
		wantPass    int
		wantWarn    int
		wantFail    int
		wantNotRun  int
	}{
		{
			name:      "没有任何规则时未采集且不返回分数",
			inputs:    nil,
			wantState: QualityScoreNotCollected,
		},
		{
			name:       "有规则但全部未运行时为未运行且不返回分数",
			inputs:     []QualityRuleScoreInput{scoreInput(true, QualityResultNotRun), scoreInput(true, QualityResultNotRun)},
			wantState:  QualityScoreNotRun,
			wantNotRun: 2,
		},
		{
			name:      "全部规则停用同样视为未运行",
			inputs:    []QualityRuleScoreInput{scoreInput(false, QualityResultPass)},
			wantState: QualityScoreNotRun,
		},
		{
			name:      "全部通过得到 100",
			inputs:    []QualityRuleScoreInput{scoreInput(true, QualityResultPass), scoreInput(true, QualityResultPass), scoreInput(true, QualityResultPass)},
			wantState: QualityScoreCalculated,
			wantValue: floatPtr(100),
			wantEval:  3,
			wantPass:  3,
		},
		{
			name:      "通过加警告按权重得到 75",
			inputs:    []QualityRuleScoreInput{scoreInput(true, QualityResultPass), scoreInput(true, QualityResultWarn)},
			wantState: QualityScoreCalculated,
			wantValue: floatPtr(75),
			wantEval:  2,
			wantPass:  1,
			wantWarn:  1,
		},
		{
			name:      "全部失败得到 0 而不是省略分数",
			inputs:    []QualityRuleScoreInput{scoreInput(true, QualityResultFail), scoreInput(true, QualityResultFail)},
			wantState: QualityScoreCalculated,
			wantValue: floatPtr(0),
			wantEval:  2,
			wantFail:  2,
		},
		{
			name: "未运行规则不计入分母但标记 partial",
			inputs: []QualityRuleScoreInput{
				scoreInput(true, QualityResultPass),
				scoreInput(true, QualityResultPass),
				scoreInput(true, QualityResultWarn),
				scoreInput(true, QualityResultFail),
				scoreInput(true, QualityResultNotRun),
			},
			wantState:   QualityScoreCalculated,
			wantValue:   floatPtr(62.5),
			wantEval:    4,
			wantPartial: true,
			wantPass:    2,
			wantWarn:    1,
			wantFail:    1,
			wantNotRun:  1,
		},
		{
			name:      "权重结果保留一位小数",
			inputs:    []QualityRuleScoreInput{scoreInput(true, QualityResultPass), scoreInput(true, QualityResultWarn), scoreInput(true, QualityResultWarn)},
			wantState: QualityScoreCalculated,
			wantValue: floatPtr(66.7),
			wantEval:  3,
			wantPass:  1,
			wantWarn:  2,
		},
		{
			name:        "未知状态按未运行处理",
			inputs:      []QualityRuleScoreInput{scoreInput(true, QualityResultPass), scoreInput(true, QualityResultStatus("unknown"))},
			wantState:   QualityScoreCalculated,
			wantValue:   floatPtr(100),
			wantEval:    1,
			wantPartial: true,
			wantPass:    1,
			wantNotRun:  1,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			score := ComputeQualityScore(testCase.inputs)
			if score.ScoreState != testCase.wantState {
				t.Fatalf("state = %q，期望 %q", score.ScoreState, testCase.wantState)
			}
			if testCase.wantValue == nil {
				if score.Value != nil {
					t.Fatalf("该状态下不得返回分数，得到 %v", *score.Value)
				}
			} else {
				if score.Value == nil || math.Abs(*score.Value-*testCase.wantValue) > 0.001 {
					t.Fatalf("score = %v，期望 %v", score.Value, *testCase.wantValue)
				}
				if !score.IsEstimate {
					t.Fatal("计算出的质量分必须标记 isEstimate=true")
				}
			}
			if score.EvaluatedRuleCount != testCase.wantEval {
				t.Errorf("evaluatedRuleCount = %d，期望 %d", score.EvaluatedRuleCount, testCase.wantEval)
			}
			if score.Partial != testCase.wantPartial {
				t.Errorf("partial = %v，期望 %v", score.Partial, testCase.wantPartial)
			}
			if score.PassingRuleCount != testCase.wantPass || score.WarningRuleCount != testCase.wantWarn ||
				score.FailingRuleCount != testCase.wantFail || score.NotRunRuleCount != testCase.wantNotRun {
				t.Errorf("规则计数不匹配：%+v", score)
			}
			if score.ScoreFormula != QualityScoreFormula {
				t.Errorf("scoreFormula 必须来自统一常量：%q", score.ScoreFormula)
			}
			if len(score.Weights) != 4 {
				t.Fatalf("接口必须公开 4 个状态权重，得到 %d", len(score.Weights))
			}
			if score.Weights[0].Status != QualityResultPass || score.Weights[0].Weight != 1 {
				t.Errorf("pass 权重必须为 1：%+v", score.Weights[0])
			}
			if score.Weights[1].Status != QualityResultWarn || score.Weights[1].Weight != 0.5 {
				t.Errorf("warn 权重必须为 0.5：%+v", score.Weights[1])
			}
			if score.Weights[2].Weight != 0 || score.Weights[3].Weight != 0 {
				t.Errorf("fail / not-run 权重必须为 0：%+v", score.Weights)
			}
			assertDemoQualityEvidence(t, "scoreEvidence", score.ScoreEvidence)
		})
	}
}

func TestDemoQualityAssetsCoverRequiredStates(t *testing.T) {
	state, assets, qualityFor := demoQualityForTest(t)
	wantStates := map[string]QualityScoreState{
		"orders":    QualityScoreCalculated,
		"events":    QualityScoreNotCollected,
		"inventory": QualityScoreNotRun,
		"payment":   QualityScoreCalculated,
		"customer":  QualityScoreCalculated,
	}
	wantScores := map[string]float64{
		"orders":   100,
		"payment":  75,
		"customer": 83.3,
	}
	for _, asset := range assets {
		quality, ok := qualityFor(asset.ID)
		if !ok {
			t.Fatalf("资产 %s 缺少质量明细", asset.ID)
		}
		if quality.AssetID != asset.ID || quality.AssetName != asset.Name {
			t.Errorf("质量明细与资产不匹配：%+v", quality)
		}
		if quality.Score.ScoreState != wantStates[asset.ID] {
			t.Errorf("%s 的质量分状态 = %q，期望 %q", asset.ID, quality.Score.ScoreState, wantStates[asset.ID])
		}
		wantScore, hasScore := wantScores[asset.ID]
		if hasScore {
			if quality.Score.Value == nil || math.Abs(*quality.Score.Value-wantScore) > 0.001 {
				t.Errorf("%s 的质量分 = %v，期望 %v", asset.ID, quality.Score.Value, wantScore)
			}
		} else if quality.Score.Value != nil {
			t.Errorf("%s 在没有可用规则结果时不得返回分数：%v", asset.ID, *quality.Score.Value)
		}
		if len(quality.Dimensions) != len(QualityDimensions()) {
			t.Errorf("%s 的六维度矩阵应有 %d 行，得到 %d", asset.ID, len(QualityDimensions()), len(quality.Dimensions))
		}
		for _, dimension := range quality.Dimensions {
			if !dimension.Dimension.Valid() {
				t.Errorf("%s 出现未知维度 %q", asset.ID, dimension.Dimension)
			}
			if dimension.RuleCount > 0 && !dimension.Covered {
				t.Errorf("%s 的维度 %q 有规则却未标记覆盖", asset.ID, dimension.Dimension)
			}
		}
		if len(quality.Rules) != len(quality.Results) {
			t.Errorf("%s 的规则数 %d 与结果数 %d 不一致", asset.ID, len(quality.Rules), len(quality.Results))
		}
		for _, rule := range quality.Rules {
			if rule.AssetID != asset.ID {
				t.Errorf("规则 %s 的 assetId = %q，期望 %q", rule.ID, rule.AssetID, asset.ID)
			}
			if !rule.Dimension.Valid() || !rule.Scope.Kind.Valid() || !rule.Threshold.Comparison.Valid() {
				t.Errorf("规则 %s 的枚举不合法：%+v", rule.ID, rule)
			}
			if strings.TrimSpace(rule.Expression) == "" || strings.TrimSpace(rule.Owner) == "" || strings.TrimSpace(rule.Schedule) == "" {
				t.Errorf("规则 %s 缺少表达式、Owner 或调度频率", rule.ID)
			}
			result := qualityResultForRule(t, quality, rule.ID)
			if !result.Status.Valid() {
				t.Errorf("规则 %s 的结果状态不合法：%q", rule.ID, result.Status)
			}
		}
		// SSE 快照里的资产摘要必须与独立质量接口一致。
		summary := asset.Quality
		if summary.ScoreState != quality.Score.ScoreState || summary.RuleCount != len(quality.Rules) {
			t.Errorf("%s 的资产摘要与质量明细不一致：%+v vs %+v", asset.ID, summary, quality.Score)
		}
		for name, evidence := range qualityEvidencesOf(quality) {
			assertDemoQualityEvidence(t, asset.ID+"."+name, evidence)
		}
	}
	if len(state.Snapshot().Assets) != 5 {
		t.Fatal("质量演示不应改变资产数量")
	}

	orders, _ := qualityFor("orders")
	for _, result := range orders.Results {
		if result.Status != QualityResultPass {
			t.Errorf("orders 应全部通过，规则 %s 得到 %q", result.RuleID, result.Status)
		}
	}
	payment, _ := qualityFor("payment")
	failed := 0
	for _, result := range payment.Results {
		if result.Status == QualityResultFail {
			failed++
		}
	}
	if failed != 1 {
		t.Errorf("payment 应有 1 条失败规则，得到 %d", failed)
	}
	foundUnacked := false
	for _, incident := range payment.Incidents {
		if incident.AckStatus == QualityAckPending && incident.Status != QualityIncidentResolved {
			foundUnacked = true
		}
	}
	if !foundUnacked {
		t.Error("payment 必须关联一条未 Ack 的未解决质量事故")
	}
	inventory, _ := qualityFor("inventory")
	if len(inventory.Rules) == 0 {
		t.Fatal("inventory 应有规则但全部停用")
	}
	for _, rule := range inventory.Rules {
		if rule.Enabled {
			t.Errorf("inventory 的规则 %s 应处于停用状态", rule.ID)
		}
	}
	for _, result := range inventory.Results {
		if result.Status != QualityResultNotRun {
			t.Errorf("inventory 的规则 %s 应为 not-run，得到 %q", result.RuleID, result.Status)
		}
	}
	events, _ := qualityFor("events")
	if len(events.Rules) != 0 {
		t.Errorf("events 必须完全没有规则，得到 %d", len(events.Rules))
	}
	for _, dimension := range events.Dimensions {
		if dimension.Covered {
			t.Errorf("events 的维度 %q 不应标记覆盖", dimension.Dimension)
		}
	}
	customer, _ := qualityFor("customer")
	if customer.Drift.State != QualityDriftInsufficientSample {
		t.Errorf("customer 的漂移状态必须为 insufficient-samples，得到 %q", customer.Drift.State)
	}
	if customer.Trend.BaselineState != QualityBaselineInsufficientSamples {
		t.Errorf("customer 的趋势基线必须为 insufficient-samples，得到 %q", customer.Trend.BaselineState)
	}
	if customer.Trend.AvailableSamples >= customer.Trend.MinSamples {
		t.Errorf("customer 的可用样本 %d 必须少于最低要求 %d", customer.Trend.AvailableSamples, customer.Trend.MinSamples)
	}
}

func TestQualityCoverageAggregatesAndDeduplicates(t *testing.T) {
	state, assets, _ := demoQualityForTest(t)
	coverage := state.QualityCoverageSnapshot()
	if coverage.CoreTableTotal != len(assets) {
		t.Errorf("coreTableTotal = %d，期望 %d", coverage.CoreTableTotal, len(assets))
	}
	if coverage.TablesWithRules != 4 {
		t.Errorf("tablesWithRules = %d，期望 4", coverage.TablesWithRules)
	}
	if math.Abs(coverage.RuleCoverageRatio-0.8) > 0.0001 {
		t.Errorf("ruleCoverageRatio = %f，期望 0.8", coverage.RuleCoverageRatio)
	}
	if len(coverage.AssetsWithoutRules) != 1 || coverage.AssetsWithoutRules[0].AssetID != "events" {
		t.Fatalf("无规则资产清单必须只包含 events：%+v", coverage.AssetsWithoutRules)
	}
	if coverage.AssetsWithoutRules[0].ProductID != "dp-growth-events" {
		t.Errorf("覆盖率缺口必须带数据产品标识：%+v", coverage.AssetsWithoutRules[0])
	}
	if coverage.TotalRuleCount != 18 || coverage.EnabledRuleCount != 15 || coverage.EvaluatedRuleCount != 15 || coverage.NotRunRuleCount != 3 {
		t.Errorf("规则计数不匹配：%+v", coverage)
	}
	if coverage.PassingRuleCount != 12 || coverage.WarningRuleCount != 2 || coverage.FailedRuleCount != 1 {
		t.Errorf("结果计数不匹配：%+v", coverage)
	}
	if coverage.OpenIncidentCount != 2 || coverage.UnacknowledgedIncidentCount != 1 {
		t.Errorf("事故计数不匹配：open=%d unacked=%d", coverage.OpenIncidentCount, coverage.UnacknowledgedIncidentCount)
	}
	if coverage.AffectedProductCount != 2 || len(coverage.AffectedProducts) != 2 {
		t.Fatalf("受影响数据产品应为 2 个：%+v", coverage.AffectedProducts)
	}
	seen := map[string]bool{}
	for _, product := range coverage.AffectedProducts {
		if seen[product.ID] {
			t.Errorf("受影响产品 %s 重复", product.ID)
		}
		seen[product.ID] = true
		if !strings.HasPrefix(product.ID, "dp-") || strings.TrimSpace(product.BusinessName) == "" {
			t.Errorf("受影响产品必须复用 catalog 数据产品标识：%+v", product)
		}
		if _, ok := state.DataProductByID(product.ID); !ok {
			t.Errorf("受影响产品 %s 不在数据产品目录中", product.ID)
		}
	}
	for _, id := range []string{"dp-finance-settlement", "dp-customer-profile"} {
		if !seen[id] {
			t.Errorf("受影响产品缺少 %s", id)
		}
	}
	if coverage.ScoreFormula != QualityScoreFormula || strings.TrimSpace(coverage.CoverageFormula) == "" {
		t.Errorf("覆盖率必须同时给出分数与覆盖率公式：%+v", coverage)
	}
	assertDemoQualityEvidence(t, "coverage", coverage.Evidence)
}

func TestQualityIncidentStateMachineFields(t *testing.T) {
	state, _, qualityFor := demoQualityForTest(t)
	payment, _ := qualityFor("payment")
	if len(payment.Incidents) != 1 {
		t.Fatalf("payment 应有 1 条质量事故，得到 %d", len(payment.Incidents))
	}
	openIncident := payment.Incidents[0]
	if openIncident.Status != QualityIncidentOpen || openIncident.AckStatus != QualityAckPending {
		t.Errorf("payment 事故必须处于 open + pending：%+v", openIncident)
	}
	if openIncident.AcknowledgedAt != nil || openIncident.AcknowledgedBy != "" {
		t.Errorf("未 Ack 事故不得伪造确认时间或确认人：%+v", openIncident)
	}
	if strings.TrimSpace(openIncident.RootCause) == "" || len(openIncident.FollowUps) == 0 {
		t.Errorf("事故必须包含根因与后续行动：%+v", openIncident)
	}
	if len(openIncident.PipelineRunIDs) == 0 || len(openIncident.QueryIDs) == 0 {
		t.Errorf("事故应保留关联 Pipeline Run / Query 标识：%+v", openIncident)
	}
	if openIncident.SchemaChangeIDs == nil {
		t.Error("schemaChangeIds 字段必须存在（允许为空切片）")
	}
	for _, followUp := range openIncident.FollowUps {
		if followUp.Executed {
			t.Errorf("事故后续行动不得标记为已执行：%+v", followUp)
		}
		if !followUp.Status.Valid() {
			t.Errorf("后续行动状态不合法：%+v", followUp)
		}
	}
	if !strings.Contains(openIncident.Note, "未执行") {
		t.Errorf("事故必须明确标注未执行任何处理动作：%q", openIncident.Note)
	}
	if len(openIncident.AffectedDataProducts) == 0 {
		t.Fatal("事故必须关联受影响数据产品")
	}
	for _, product := range openIncident.AffectedDataProducts {
		catalogProduct, ok := state.DataProductByID(product.ID)
		if !ok {
			t.Errorf("事故数据产品 %s 不在目录中", product.ID)
			continue
		}
		if catalogProduct.BusinessName != product.BusinessName {
			t.Errorf("事故数据产品 %s 的名称与目录不一致", product.ID)
		}
	}

	// 时间线必须完整覆盖 发现 → Ack → 处理 → 恢复，未发生阶段保留 pending 语义。
	if len(openIncident.Timeline) != 4 {
		t.Fatalf("时间线应有 4 个阶段，得到 %d", len(openIncident.Timeline))
	}
	for index, stage := range QualityTimelineStages() {
		event := openIncident.Timeline[index]
		if event.Stage != stage {
			t.Errorf("时间线第 %d 阶段 = %q，期望 %q", index, event.Stage, stage)
		}
		wantCompleted := index == 0
		if event.Completed != wantCompleted {
			t.Errorf("阶段 %q completed = %v，期望 %v", stage, event.Completed, wantCompleted)
		}
		if wantCompleted && event.At == nil {
			t.Errorf("已完成阶段 %q 必须有时间", stage)
		}
		if !wantCompleted && event.At != nil {
			t.Errorf("未完成阶段 %q 不得伪造时间", stage)
		}
	}

	customer, _ := qualityFor("customer")
	if len(customer.Incidents) != 1 {
		t.Fatalf("customer 应有 1 条质量事故")
	}
	mitigating := customer.Incidents[0]
	if mitigating.Status != QualityIncidentMitigating || mitigating.AckStatus != QualityAckAcknowledged {
		t.Errorf("customer 事故必须处于处理中且已 Ack：%+v", mitigating)
	}
	if !mitigating.Timeline[2].Completed || mitigating.Timeline[3].Completed {
		t.Error("customer 事故时间线应完成处理中、未完成恢复")
	}

	orders, _ := qualityFor("orders")
	if len(orders.Incidents) != 1 {
		t.Fatalf("orders 应保留 1 条已解决历史事故")
	}
	resolved := orders.Incidents[0]
	if resolved.Status != QualityIncidentResolved || resolved.AckStatus != QualityAckAcknowledged || resolved.ResolvedAt == nil {
		t.Errorf("orders 事故必须为已解决且已 Ack：%+v", resolved)
	}
	for _, event := range resolved.Timeline {
		if !event.Completed {
			t.Errorf("已解决事故的阶段 %q 必须已完成", event.Stage)
		}
	}
}

func TestQualityTrendWindowsAndInsufficientSamples(t *testing.T) {
	_, _, qualityFor := demoQualityForTest(t)
	payment, _ := qualityFor("payment")
	if payment.Trend.Window == "" || payment.Trend.SampleInterval != "24 小时" {
		t.Errorf("趋势必须带窗口与采样间隔口径：%+v", payment.Trend)
	}
	if len(payment.Trend.Points) != 7 || payment.Trend.AvailableSamples != 7 {
		t.Errorf("payment 趋势应有 7 个窗口：%+v", payment.Trend)
	}
	if payment.Trend.BaselineState != QualityBaselineSufficient {
		t.Errorf("payment 趋势基线应充足，得到 %q", payment.Trend.BaselineState)
	}
	for _, point := range payment.Trend.Points {
		if point.Label == "" || point.WindowStart == nil || point.PassRate == nil {
			t.Errorf("趋势点必须带窗口标签、开始时间与通过率：%+v", point)
		}
	}
	if payment.Drift.State != QualityDriftStable {
		t.Errorf("payment 演示趋势无变化，漂移应为 stable，得到 %q", payment.Drift.State)
	}
	if payment.Drift.State == QualityDriftInsufficientSample && payment.Drift.Note == "" {
		t.Error("样本不足时必须写明原因")
	}

	customer, _ := qualityFor("customer")
	if len(customer.Trend.Points) != 2 {
		t.Errorf("customer 只有 2 个窗口，得到 %d", len(customer.Trend.Points))
	}
	if customer.Trend.BaselineState != QualityBaselineInsufficientSamples || customer.Drift.State != QualityDriftInsufficientSample {
		t.Errorf("customer 必须是样本不足状态：trend=%q drift=%q", customer.Trend.BaselineState, customer.Drift.State)
	}
	if customer.Drift.CurrentValue != nil || customer.Drift.BaselineValue != nil || customer.Drift.DeviationPoints != nil {
		t.Errorf("样本不足时不得给出漂移数值结论：%+v", customer.Drift)
	}
	if !strings.Contains(customer.Drift.Note, "样本不足") {
		t.Errorf("样本不足说明必须明确：%q", customer.Drift.Note)
	}

	events, _ := qualityFor("events")
	if events.Trend.BaselineState != QualityBaselineNotCollected {
		t.Errorf("events 没有规则，趋势基线应为 not-collected，得到 %q", events.Trend.BaselineState)
	}
	if events.Drift.State != QualityDriftNotEvaluated {
		t.Errorf("events 没有规则，漂移应为 not-evaluated，得到 %q", events.Drift.State)
	}

	// 纯函数边界：样本不足 / 稳定 / 偏差。
	rate := func(value float64) *float64 { return &value }
	points := func(values ...float64) []QualityTrendPoint {
		out := make([]QualityTrendPoint, len(values))
		for index, value := range values {
			out[index] = QualityTrendPoint{Label: "D", PassRate: rate(value)}
		}
		return out
	}
	insufficient := AssessQualityDrift(points(90, 90, 90, 90), 5, 2)
	if insufficient.State != QualityDriftInsufficientSample || insufficient.AvailableSamples != 4 {
		t.Errorf("4 个窗口必须判为样本不足：%+v", insufficient)
	}
	if insufficient.CurrentValue != nil || insufficient.BaselineValue != nil {
		t.Error("样本不足时不得返回当前值或基线值")
	}
	stable := AssessQualityDrift(points(90, 90, 90, 90, 90, 90), 5, 2)
	if stable.State != QualityDriftStable || stable.CurrentValue == nil || stable.BaselineValue == nil {
		t.Errorf("偏差低于阈值应判为 stable：%+v", stable)
	}
	deviation := AssessQualityDrift(points(90, 90, 90, 90, 90, 80), 5, 2)
	if deviation.State != QualityDriftDeviation {
		t.Errorf("偏差达到阈值应判为 deviation：%+v", deviation)
	}
	if deviation.DeviationPoints == nil || math.Abs(*deviation.DeviationPoints-(-10)) > 0.0001 {
		t.Errorf("偏差应为 -10 个百分点：%v", deviation.DeviationPoints)
	}
	withNil := AssessQualityDrift([]QualityTrendPoint{{Label: "D", PassRate: nil}}, 1, 2)
	if withNil.State != QualityDriftInsufficientSample || withNil.AvailableSamples != 0 {
		t.Errorf("没有通过率的窗口不能计入样本：%+v", withNil)
	}
}

func TestQualityFailureSamplesAreRedacted(t *testing.T) {
	_, _, qualityFor := demoQualityForTest(t)
	payment, _ := qualityFor("payment")
	failure := qualityResultForRule(t, payment, "payment-id-uniqueness")
	if failure.Status != QualityResultFail {
		t.Fatalf("payment_id 唯一性应为失败：%q", failure.Status)
	}
	if failure.FailedRows != 128 || failure.TotalRows != 4216880 {
		t.Errorf("失败行数与总行数不匹配：%d / %d", failure.FailedRows, failure.TotalRows)
	}
	if failure.FailedRatio == nil || math.Abs(*failure.FailedRatio-(128.0/4216880.0)) > 1e-12 {
		t.Errorf("失败比例不匹配：%v", failure.FailedRatio)
	}
	if failure.ConsecutiveFailures != 3 {
		t.Errorf("连续失败次数 = %d，期望 3", failure.ConsecutiveFailures)
	}
	if failure.LastRecoveredAt != nil {
		t.Error("仍在失败中的规则不得伪造最近恢复时间")
	}
	if !failure.Samples.Collected || !failure.Samples.Redacted || len(failure.Samples.Rows) == 0 {
		t.Fatal("失败规则必须提供已脱敏的失败样本")
	}
	if strings.TrimSpace(failure.Samples.Redaction) == "" || !strings.Contains(failure.Samples.Redaction, "脱敏") {
		t.Errorf("失败样本必须写明脱敏边界：%q", failure.Samples.Redaction)
	}
	if !strings.Contains(failure.Samples.Redaction, "payment_id") || !strings.Contains(failure.Samples.Redaction, "amount") {
		t.Errorf("脱敏边界必须说明被遮罩的列：%q", failure.Samples.Redaction)
	}
	for _, row := range failure.Samples.Rows {
		if len(row) != len(failure.Samples.Columns) {
			t.Errorf("样本行列数 %d 与列定义 %d 不一致", len(row), len(failure.Samples.Columns))
		}
		joined := strings.Join(row, "|")
		if strings.Contains(joined, "@") {
			t.Errorf("失败样本不得包含邮箱或真实身份：%q", joined)
		}
		if !strings.Contains(joined, "*") && !strings.Contains(joined, "脱敏") {
			t.Errorf("失败样本必须是脱敏后的演示值：%q", joined)
		}
	}
	if !failure.Samples.Evidence.IsEstimate || failure.Samples.Evidence.Origin != OriginDemo {
		t.Errorf("失败样本证据必须标记 demo 与估算：%+v", failure.Samples.Evidence)
	}

	customer, _ := qualityFor("customer")
	warning := qualityResultForRule(t, customer, "customer-ltv-non-negative")
	if warning.Status != QualityResultWarn {
		t.Errorf("customer LTV 规则应为警告：%q", warning.Status)
	}
	if !warning.Samples.Collected || !warning.Samples.Redacted || !strings.Contains(warning.Samples.Redaction, "脱敏") {
		t.Errorf("警告规则同样必须提供脱敏样本与边界：%+v", warning.Samples)
	}
}

func TestQualityHandlersReturnRecordEnvelope(t *testing.T) {
	server := httptest.NewServer(NewHandler(NewState(), ""))
	defer server.Close()

	response, err := http.Get(server.URL + "/api/v1/assets/orders/quality")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("已知资产质量接口应返回 200，得到 %d", response.StatusCode)
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	var record Record[AssetQuality]
	if err := json.Unmarshal(body, &record); err != nil {
		t.Fatal(err)
	}
	if record.State != DataStateCollected || !record.HasData() || record.Value == nil {
		t.Fatalf("已知资产应返回 collected 质量明细：%s", body)
	}
	if record.Value.AssetID != "orders" || len(record.Value.Rules) != 6 || record.Value.Score.Value == nil {
		t.Fatalf("质量明细内容与 orders 不匹配：%+v", record.Value)
	}
	if record.Evidence.Origin != OriginDemo || record.Evidence.Source != "内置质量演示数据" || record.ObservedAt != nil {
		t.Fatalf("质量明细证据必须标注内置质量演示数据：%+v", record.Evidence)
	}

	emptyResponse, err := http.Get(server.URL + "/api/v1/assets/events/quality")
	if err != nil {
		t.Fatal(err)
	}
	defer emptyResponse.Body.Close()
	if emptyResponse.StatusCode != http.StatusOK {
		t.Fatalf("没有规则的资产仍应返回 200 已采集的质量明细，得到 %d", emptyResponse.StatusCode)
	}
	emptyBody, err := io.ReadAll(emptyResponse.Body)
	if err != nil {
		t.Fatal(err)
	}
	var emptyRecord Record[AssetQuality]
	if err := json.Unmarshal(emptyBody, &emptyRecord); err != nil {
		t.Fatal(err)
	}
	if emptyRecord.State != DataStateCollected || emptyRecord.Value == nil {
		t.Fatalf("没有规则不等于未接入：%s", emptyBody)
	}
	if len(emptyRecord.Value.Rules) != 0 || emptyRecord.Value.Score.ScoreState != QualityScoreNotCollected || emptyRecord.Value.Score.Value != nil {
		t.Fatalf("events 必须显式返回无规则与未采集分数：%+v", emptyRecord.Value.Score)
	}

	coverageResponse, err := http.Get(server.URL + "/api/v1/quality/coverage")
	if err != nil {
		t.Fatal(err)
	}
	defer coverageResponse.Body.Close()
	if coverageResponse.StatusCode != http.StatusOK {
		t.Fatalf("覆盖率接口应返回 200，得到 %d", coverageResponse.StatusCode)
	}
	coverageBody, err := io.ReadAll(coverageResponse.Body)
	if err != nil {
		t.Fatal(err)
	}
	var coverageRecord Record[QualityCoverage]
	if err := json.Unmarshal(coverageBody, &coverageRecord); err != nil {
		t.Fatal(err)
	}
	if coverageRecord.State != DataStateCollected || coverageRecord.Value == nil {
		t.Fatalf("覆盖率必须返回 collected：%s", coverageBody)
	}
	if coverageRecord.Value.CoreTableTotal != 5 || coverageRecord.Value.TablesWithRules != 4 || coverageRecord.Value.FailedRuleCount != 1 {
		t.Fatalf("覆盖率聚合不匹配：%+v", coverageRecord.Value)
	}
	assertDemoQualityEvidence(t, "coverage.record", coverageRecord.Evidence)
}

func TestQualityHandlerMarksUnknownAssetNotConnected(t *testing.T) {
	server := httptest.NewServer(NewHandler(NewState(), ""))
	defer server.Close()

	response, err := http.Get(server.URL + "/api/v1/assets/missing/quality")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("未知资产应返回 404，得到 %d", response.StatusCode)
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	var record Record[AssetQuality]
	if err := json.Unmarshal(body, &record); err != nil {
		t.Fatal(err)
	}
	if record.State != DataStateNotConnected {
		t.Fatalf("未知资产必须是 not-connected，得到 %q：%s", record.State, body)
	}
	if record.Value != nil || record.HasData() {
		t.Fatalf("未知资产不得返回质量明细：%s", body)
	}
	if !strings.Contains(record.Reason, "missing") || !strings.Contains(record.Reason, "当前目录") {
		t.Fatalf("404 原因必须说明该资产不在当前目录：%q", record.Reason)
	}
	assertDemoQualityEvidence(t, "unknown.record", record.Evidence)
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatal(err)
	}
	if raw["value"] != nil {
		t.Fatalf("未知资产的 value 必须显式为 null：%s", body)
	}
}

func TestQualityJSONUsesCamelCaseContract(t *testing.T) {
	state := NewState()
	quality, ok := state.AssetQualityByID("payment")
	if !ok {
		t.Fatal("payment 缺少质量明细")
	}
	payload, err := json.Marshal(quality)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "quality",
		"assetId", "assetName", "score", "rules", "results", "trend", "drift", "dimensions", "incidents", "coverage", "note", "evidence",
	)
	score, _ := decoded["score"].(map[string]any)
	requireJSONKeys(t, score, "quality.Score",
		"scoreState", "value", "scoreFormula", "scoreEvidence", "isEstimate", "source", "enabledRuleCount",
		"evaluatedRuleCount", "notRunRuleCount", "passingRuleCount", "warningRuleCount", "failingRuleCount",
		"partial", "weights",
	)
	if score["scoreFormula"] != QualityScoreFormula {
		t.Errorf("scoreFormula 必须出现在接口中：%v", score["scoreFormula"])
	}
	rules, _ := decoded["rules"].([]any)
	if len(rules) == 0 {
		t.Fatal("质量明细必须包含规则")
	}
	firstRule, _ := rules[0].(map[string]any)
	requireJSONKeys(t, firstRule, "quality.rules[]",
		"id", "assetId", "name", "dimension", "expression", "owner", "enabled", "scope", "schedule", "threshold", "evidence",
	)
	scope, _ := firstRule["scope"].(map[string]any)
	requireJSONKeys(t, scope, "quality.rules[].scope", "kind", "columns", "description")
	threshold, _ := firstRule["threshold"].(map[string]any)
	requireJSONKeys(t, threshold, "quality.rules[].threshold", "comparison", "value", "lower", "upper", "unit", "display")
	results, _ := decoded["results"].([]any)
	firstResult, _ := results[0].(map[string]any)
	requireJSONKeys(t, firstResult, "quality.results[]",
		"id", "ruleId", "status", "actualValue", "expectedValue", "threshold", "executedAt", "durationMs",
		"dataWindow", "totalRows", "failedRows", "failedRatio", "samples", "consecutiveFailures", "lastRecoveredAt", "note", "evidence",
	)
	samples, _ := firstResult["samples"].(map[string]any)
	requireJSONKeys(t, samples, "quality.results[].samples", "collected", "redacted", "columns", "rows", "redaction", "note", "evidence")
	trend, _ := decoded["trend"].(map[string]any)
	requireJSONKeys(t, trend, "quality.trend", "window", "sampleInterval", "minSamples", "availableSamples", "baselineState", "note", "points", "evidence")
	drift, _ := decoded["drift"].(map[string]any)
	requireJSONKeys(t, drift, "quality.drift", "state", "metric", "currentValue", "baselineValue", "deviationPoints", "minSamples", "availableSamples", "thresholdPoints", "note", "evidence")
	incidents, _ := decoded["incidents"].([]any)
	if len(incidents) == 0 {
		t.Fatal("payment 必须包含质量事故")
	}
	firstIncident, _ := incidents[0].(map[string]any)
	requireJSONKeys(t, firstIncident, "quality.incidents[]",
		"id", "assetId", "title", "severity", "owner", "status", "ackStatus", "acknowledgedAt", "acknowledgedBy",
		"detectedAt", "resolvedAt", "timeline", "affectedAssetIds", "affectedDataProducts", "ruleIds",
		"pipelineRunIds", "queryIds", "schemaChangeIds", "rootCause", "followUps", "note", "evidence",
	)
	timeline, _ := firstIncident["timeline"].([]any)
	if len(timeline) != 4 {
		t.Fatalf("时间线必须包含 4 个阶段：%d", len(timeline))
	}
	firstEvent, _ := timeline[0].(map[string]any)
	requireJSONKeys(t, firstEvent, "quality.incidents[].timeline[]", "stage", "label", "at", "actor", "detail", "completed")
	coverage, _ := decoded["coverage"].(map[string]any)
	requireJSONKeys(t, coverage, "quality.coverage",
		"ruleCount", "enabledRuleCount", "evaluatedRuleCount", "passingRuleCount", "warningRuleCount",
		"failedRuleCount", "notRunRuleCount", "openIncidentCount", "unacknowledgedIncidentCount",
		"consecutiveFailures", "lastRecoveredAt", "affectedProducts",
	)
	for _, key := range []string{
		`"scoreFormula"`, `"scoreEvidence"`, `"failedRows"`, `"failedRatio"`, `"samples"`, `"redaction"`,
		`"consecutiveFailures"`, `"baselineState"`, `"ackStatus"`, `"pipelineRunIds"`, `"queryIds"`,
		`"schemaChangeIds"`, `"affectedDataProducts"`, `"timeline"`, `"rootCause"`, `"followUps"`,
	} {
		if !strings.Contains(string(payload), key) {
			t.Errorf("质量 JSON 缺少字段 %s", key)
		}
	}
	assertNoSnakeCaseKeys(t, decoded, "quality")

	coveragePayload, err := json.Marshal(state.QualityCoverageSnapshot())
	if err != nil {
		t.Fatal(err)
	}
	var coverageDecoded map[string]any
	if err := json.Unmarshal(coveragePayload, &coverageDecoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, coverageDecoded, "coverage",
		"coreTableTotal", "tablesWithRules", "ruleCoverageRatio", "assetsWithoutRules", "totalRuleCount",
		"enabledRuleCount", "evaluatedRuleCount", "notRunRuleCount", "passingRuleCount", "warningRuleCount",
		"failedRuleCount", "affectedProductCount", "affectedProducts", "openIncidentCount",
		"unacknowledgedIncidentCount", "coverageFormula", "scoreFormula", "note", "evidence",
	)
	assertNoSnakeCaseKeys(t, coverageDecoded, "coverage")
}

func TestAssetsCarryDerivedQualitySummary(t *testing.T) {
	state := NewState()
	assets := state.Snapshot().Assets
	byID := map[string]Asset{}
	for _, asset := range assets {
		byID[asset.ID] = asset
		if !asset.Quality.ScoreState.Valid() {
			t.Errorf("%s 的质量摘要状态不合法：%q", asset.ID, asset.Quality.ScoreState)
		}
		if asset.Quality.RuleCount == 0 && asset.Quality.Score != nil {
			t.Errorf("%s 没有规则却返回分数：%v", asset.ID, *asset.Quality.Score)
		}
		assertDemoQualityEvidence(t, asset.ID+".summary", asset.Quality.Evidence)
	}
	orders := byID["orders"]
	if orders.Quality.ScoreState != QualityScoreCalculated || orders.Quality.Score == nil || *orders.Quality.Score != 100 {
		t.Errorf("orders 的质量摘要必须是由规则计算的 100：%+v", orders.Quality)
	}
	events := byID["events"]
	if events.Quality.ScoreState != QualityScoreNotCollected || events.Quality.Score != nil || events.Quality.RuleCount != 0 {
		t.Errorf("events 的质量摘要必须是未采集且无分数：%+v", events.Quality)
	}
	inventory := byID["inventory"]
	if inventory.Quality.ScoreState != QualityScoreNotRun || inventory.Quality.Score != nil {
		t.Errorf("inventory 的质量摘要必须是未运行且无分数：%+v", inventory.Quality)
	}
	payment := byID["payment"]
	if payment.Quality.FailedRuleCount != 1 || payment.Quality.OpenIncidentCount != 1 {
		t.Errorf("payment 摘要必须解释失败规则与未处理事故：%+v", payment.Quality)
	}
	// 只检查质量摘要本身：整份快照里其它时变数值（例如 99.8 ms 延迟）可以合法包含同样的字符串。
	for _, asset := range state.Snapshot().Assets {
		summary, err := json.Marshal(asset.Quality)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(summary), "99.8") {
			t.Errorf("资产 %s 的质量摘要不得再携带固定的 99.8 质量分：%s", asset.ID, string(summary))
		}
	}
}

func TestQualityStaysOutOfRealtimeSnapshot(t *testing.T) {
	payload, err := json.Marshal(NewState().Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, leaked := range []string{
		`"rules"`, `"results"`, `"scoreFormula"`, `"scoreEvidence"`, `"failedRows"`, `"failedRatio"`,
		`"samples"`, `"redaction"`, `"passRate"`, `"consecutiveFailures"`, `"baselineState"`, `"deviationPoints"`,
		`"timeline"`, `"rootCause"`, `"affectedDataProducts"`, `"pipelineRunIds"`, `"schemaChangeIds"`,
	} {
		if strings.Contains(text, leaked) {
			t.Fatalf("2 秒 SSE 快照不应携带质量明细字段 %s：%s", leaked, text)
		}
	}
	for _, present := range []string{
		`"quality":{"scoreState":"calculated"`,
		`"quality":{"scoreState":"not-collected"`,
		`"quality":{"scoreState":"not-run"`,
	} {
		if !strings.Contains(text, present) {
			t.Errorf("SSE 快照应保留可解释的质量摘要 %s：%s", present, text)
		}
	}
}

func TestQualityComparisonSupportsAllOperators(t *testing.T) {
	if got := len(QualityComparisons()); got != 5 {
		t.Fatalf("比较方式应覆盖 5 种枚举，得到 %d", got)
	}
	for _, comparison := range QualityComparisons() {
		if !comparison.Valid() {
			t.Errorf("比较方式 %q 未通过 Valid()", comparison)
		}
		threshold := qualityThresholdValue(comparison, 5, "个百分点")
		if threshold.Comparison != comparison || threshold.Display == "" {
			t.Errorf("比较方式 %q 缺少阈值文本：%+v", comparison, threshold)
		}
	}
	rangeThreshold := qualityThresholdRange(0, 300, "秒")
	if rangeThreshold.Comparison != QualityCompareBetween || rangeThreshold.Lower == nil || rangeThreshold.Upper == nil {
		t.Errorf("between 阈值必须保留上下界：%+v", rangeThreshold)
	}
	if !strings.Contains(rangeThreshold.Display, "between 0 和 300 秒") {
		t.Errorf("between 阈值文本不匹配：%q", rangeThreshold.Display)
	}
	anomaly := qualityThresholdValue(QualityCompareAnomaly, 5, "个百分点")
	if !strings.Contains(anomaly.Display, "异常检测") {
		t.Errorf("anomaly 阈值文本必须说明异常检测口径：%q", anomaly.Display)
	}
}
