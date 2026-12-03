package control

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// 辅助函数
// ---------------------------------------------------------------------------

func aiAssetsForTest(t *testing.T) *State {
	t.Helper()
	state := NewState()
	if state.aiAssets == nil {
		t.Fatal("控制面必须初始化 AI 资产演示域")
	}
	return state
}

func aiAssetForTest(t *testing.T, state *State, id string) AIAssetDetail {
	t.Helper()
	record, err := state.AIAssetDetail(id)
	if err != nil {
		t.Fatalf("读取 AI 资产 %q 失败：%v", id, err)
	}
	if record.State != DataStateCollected || record.Value == nil {
		t.Fatalf("AI 资产 %q 必须是 collected 且带 value：%+v", id, record)
	}
	return *record.Value
}

func aiAssetSummariesForTest(t *testing.T, state *State) []AIAssetSummary {
	t.Helper()
	collection, err := state.AIAssets(AIAssetFilter{})
	if err != nil {
		t.Fatalf("读取 AI 资产注册表失败：%v", err)
	}
	if collection.State != DataStateCollected || len(collection.Items) == 0 {
		t.Fatalf("AI 资产注册表必须是 collected 且非空：%+v", collection)
	}
	return collection.Items
}

func assertDemoAIEvidence(t *testing.T, label string, meta EvidenceMeta) {
	t.Helper()
	if !meta.Valid() || meta.Origin != OriginDemo {
		t.Errorf("%s 必须是合法的 demo 证据：%+v", label, meta)
	}
	if meta.Source != AIAssetsDemoSource {
		t.Errorf("%s 的 source 必须是 %q，得到 %q", label, AIAssetsDemoSource, meta.Source)
	}
	if meta.ObservedAt != nil {
		t.Errorf("%s 是演示数据，不能声明观测时间：%v", label, meta.ObservedAt)
	}
	if !meta.IsEstimate {
		t.Errorf("%s 的 isEstimate 必须为 true：%+v", label, meta)
	}
	if strings.TrimSpace(meta.Window) == "" || strings.TrimSpace(meta.Retention) == "" {
		t.Errorf("%s 必须写明统计窗口与保留范围：%+v", label, meta)
	}
}

// ---------------------------------------------------------------------------
// 演示定义校验
// ---------------------------------------------------------------------------

func TestAIAssetDemoDefinitionsValidate(t *testing.T) {
	state := aiAssetsForTest(t)
	domain := state.aiAssets

	if len(domain.order) != 6 {
		t.Fatalf("演示 AI 资产必须是 6 个，得到 %d", len(domain.order))
	}
	for _, id := range domain.order {
		detail, ok := domain.assets[id]
		if !ok {
			t.Fatalf("AI 资产 %q 未登记", id)
		}
		if err := detail.Validate(); err != nil {
			t.Errorf("AI 资产 %s 定义非法：%v", id, err)
		}
		assertDemoAIEvidence(t, "AI 资产 "+id, detail.Evidence)
		assertDemoAIEvidence(t, "AI 资产 "+id+" 调用分块", detail.Calls.Evidence)
		assertDemoAIEvidence(t, "AI 资产 "+id+" 敏感暴露", detail.Exposure.Evidence)
		assertDemoAIEvidence(t, "AI 资产 "+id+" 执行 Trace", detail.Trace.Evidence)
		assertDemoAIEvidence(t, "AI 资产 "+id+" 端到端血缘", detail.Lineage.Evidence)
		if detail.Calls.Tokens != nil {
			if err := detail.Calls.Tokens.Validate(); err != nil {
				t.Errorf("AI 资产 %s 的 Token 合计非法：%v", id, err)
			}
		}
		if detail.Calls.Cost != nil {
			assertDemoAIEvidence(t, "AI 资产 "+id+" 成本估算", detail.Calls.Cost.Evidence)
			if err := detail.Calls.Cost.Validate(); err != nil {
				t.Errorf("AI 资产 %s 的成本估算非法：%v", id, err)
			}
		}
		for _, dependency := range detail.DataDependencies {
			assertDemoAIEvidence(t, "AI 资产 "+id+" 数据依赖 "+dependency.AssetID, dependency.Evidence)
		}
		for _, source := range detail.FeatureSources {
			assertDemoAIEvidence(t, "AI 资产 "+id+" 特征来源 "+source.NodeID, source.Evidence)
		}
		for _, view := range detail.SemanticViews {
			assertDemoAIEvidence(t, "AI 资产 "+id+" 语义视图 "+view.MetricID, view.Evidence)
		}
		for _, tool := range detail.Tools {
			assertDemoAIEvidence(t, "AI 资产 "+id+" 工具 "+tool.ID, tool.Evidence)
		}
		for _, change := range detail.ConfigChanges {
			assertDemoAIEvidence(t, "AI 资产 "+id+" 配置变更 "+change.ID, change.Evidence)
		}
		for _, node := range detail.Trace.Nodes {
			assertDemoAIEvidence(t, "AI 资产 "+id+" 执行节点 "+node.ID, node.Evidence)
		}
		for _, node := range detail.Lineage.Nodes {
			assertDemoAIEvidence(t, "AI 资产 "+id+" 链路节点 "+node.NodeID, node.Evidence)
		}
		for _, edge := range detail.Lineage.Edges {
			assertDemoAIEvidence(t, "AI 资产 "+id+" 链路边 "+edge.FromNodeID+"→"+edge.ToNodeID, edge.Evidence)
		}
		if err := ValidateAIChainAgainstLineage(detail.Lineage, domain.lineage); err != nil {
			t.Errorf("AI 资产 %s 的端到端链路与血缘图矛盾：%v", id, err)
		}
	}
}

func TestAIAssetDemoCoversSixGovernanceShapes(t *testing.T) {
	state := aiAssetsForTest(t)
	kindCounts := map[AIAssetKind]int{}
	statusCounts := map[AIAssetStatus]int{}
	riskCounts := map[AIRiskLevel]int{}
	coverageCounts := map[AIPolicyCoverage]int{}
	sampleCounts := map[AISampleState]int{}
	deprecatedStillCalled := 0
	for _, summary := range aiAssetSummariesForTest(t, state) {
		kindCounts[summary.Kind]++
		statusCounts[summary.Status]++
		riskCounts[summary.ExposureRisk]++
		coverageCounts[summary.PolicyCoverage]++
		sampleCounts[summary.CallSampleState]++
		if summary.Status == AIAssetDeprecated && summary.CallCount != nil && *summary.CallCount > 0 {
			deprecatedStillCalled++
		}
	}
	if kindCounts[AIAssetModel] != 2 || kindCounts[AIAssetAgent] != 2 ||
		kindCounts[AIAssetVectorIndex] != 1 || kindCounts[AIAssetEndpoint] != 1 {
		t.Errorf("演示 AI 资产类型分布必须是 2 模型 / 2 Agent / 1 向量索引 / 1 端点，得到 %+v", kindCounts)
	}
	if statusCounts[AIAssetActive] == 0 || statusCounts[AIAssetDeprecated] == 0 {
		t.Errorf("演示资产必须同时覆盖 active 与 deprecated，得到 %+v", statusCounts)
	}
	if riskCounts[AIRiskLow] == 0 || riskCounts[AIRiskMedium] == 0 || riskCounts[AIRiskHigh] == 0 || riskCounts[AIRiskUndetermined] == 0 {
		t.Errorf("演示资产必须覆盖低 / 中 / 高 / 无法判定四种风险，得到 %+v", riskCounts)
	}
	if coverageCounts[AIPolicyCovered] == 0 || coverageCounts[AIPolicyPartial] == 0 ||
		coverageCounts[AIPolicyUncovered] == 0 || coverageCounts[AIPolicyNotCollected] == 0 {
		t.Errorf("演示资产必须覆盖策略覆盖四态，得到 %+v", coverageCounts)
	}
	if sampleCounts[AISampleSufficient] == 0 || sampleCounts[AISampleInsufficient] == 0 {
		t.Errorf("演示资产必须同时覆盖样本充足与样本不足，得到 %+v", sampleCounts)
	}
	if deprecatedStillCalled != 1 {
		t.Errorf("必须恰好有 1 个已弃用但仍被调用的资产，得到 %d", deprecatedStillCalled)
	}
}

// ---------------------------------------------------------------------------
// 策略覆盖四态
// ---------------------------------------------------------------------------

func TestAIPolicyCoverageFourStates(t *testing.T) {
	cases := []struct {
		name   string
		states []PolicyDisplayState
		want   AIPolicyCoverage
	}{
		{"全部强制", []PolicyDisplayState{PolicyDisplayEnforced, PolicyDisplayEnforced, PolicyDisplayEnforced, PolicyDisplayEnforced}, AIPolicyCovered},
		{"声明与强制混合", []PolicyDisplayState{PolicyDisplayEnforced, PolicyDisplayDeclared, PolicyDisplayNotConfigured, PolicyDisplayEnforced}, AIPolicyPartial},
		{"全部未配置", []PolicyDisplayState{PolicyDisplayNotConfigured, PolicyDisplayNotConfigured, PolicyDisplayNotConfigured, PolicyDisplayNotConfigured}, AIPolicyUncovered},
		{"任一未采集", []PolicyDisplayState{PolicyDisplayEnforced, PolicyDisplayNotCollected, PolicyDisplayEnforced, PolicyDisplayEnforced}, AIPolicyNotCollected},
		{"未知状态", []PolicyDisplayState{PolicyDisplayEnforced, PolicyDisplayState("unknown")}, AIPolicyNotCollected},
		{"空输入", nil, AIPolicyNotCollected},
	}
	for _, testCase := range cases {
		if got := EvaluateAIPolicyCoverage(testCase.states...); got != testCase.want {
			t.Errorf("%s：策略覆盖应为 %q，得到 %q", testCase.name, testCase.want, got)
		}
	}
	for _, coverage := range AIPolicyCoverages() {
		if strings.TrimSpace(AIPolicyCoverageNote(coverage)) == "" {
			t.Errorf("策略覆盖 %q 必须有固定说明", coverage)
		}
	}
	if !strings.Contains(AIPolicyCoverageNote(AIPolicyNotCollected), "不能视为已安全") {
		t.Error("策略未采集的说明必须写明「不能视为已安全」")
	}
	// 演示资产必须真的覆盖四态。
	state := aiAssetsForTest(t)
	seen := map[AIPolicyCoverage]bool{}
	for _, id := range state.aiAssets.order {
		seen[state.aiAssets.assets[id].Exposure.PolicyCoverage] = true
	}
	for _, coverage := range AIPolicyCoverages() {
		if !seen[coverage] {
			t.Errorf("演示 AI 资产必须覆盖策略覆盖状态 %q", coverage)
		}
	}
}

// ---------------------------------------------------------------------------
// 敏感暴露等级
// ---------------------------------------------------------------------------

func aiExposureInput(scanState DataState, columns []AISensitiveColumn, policies aiPolicyStates) SensitiveExposureInput {
	return policies.apply(SensitiveExposureInput{
		ScanState: scanState, Threshold: DefaultSensitivityThreshold, Columns: columns,
		SensitiveAccessCount7d: aiInt64(12), AccessWindow: "近 7 天", Note: AISensitiveExposureNote,
	})
}

func aiTestColumn(column string, tag SensitiveTag, confidence float64) AISensitiveColumn {
	return AISensitiveColumn{
		AssetID: "orders", AssetName: "fact_orders",
		Classification: SensitiveClassification{Column: column, Tag: tag, Source: ClassificationManual, Confidence: confidence},
	}
}

func TestAISensitiveExposureRiskLevels(t *testing.T) {
	evidence := demoAIEvidence("测试敏感暴露")

	covered, err := BuildSensitiveExposure(aiExposureInput(DataStateCollected,
		[]AISensitiveColumn{aiTestColumn("customer_id", SensitivePII, 0.98)}, aiAllEnforcedPolicies), evidence)
	if err != nil {
		t.Fatal(err)
	}
	if covered.RiskLevel != AIRiskLow || !covered.AccessesSensitive || covered.PolicyCoverage != AIPolicyCovered {
		t.Errorf("高置信度敏感列被完整覆盖应为低风险：%+v", covered)
	}

	partial, err := BuildSensitiveExposure(aiExposureInput(DataStateCollected,
		[]AISensitiveColumn{aiTestColumn("customer_id", SensitivePII, 0.98)}, aiPartialPolicies), evidence)
	if err != nil {
		t.Fatal(err)
	}
	if partial.RiskLevel != AIRiskMedium || partial.PolicyCoverage != AIPolicyPartial {
		t.Errorf("敏感列只被部分覆盖应为中风险：%+v", partial)
	}

	uncovered, err := BuildSensitiveExposure(aiExposureInput(DataStateCollected,
		[]AISensitiveColumn{aiTestColumn("customer_id", SensitivePII, 0.98)}, aiNoPolicies), evidence)
	if err != nil {
		t.Fatal(err)
	}
	if uncovered.PolicyCoverage != AIPolicyUncovered || uncovered.RiskLevel != AIRiskCritical {
		t.Errorf("高置信度敏感列完全无策略应为 critical：%+v", uncovered)
	}

	lowOnly, err := BuildSensitiveExposure(aiExposureInput(DataStateCollected,
		[]AISensitiveColumn{aiTestColumn("payload", SensitiveFinancial, 0.55)}, aiNoPolicies), evidence)
	if err != nil {
		t.Fatal(err)
	}
	if lowOnly.RiskLevel != AIRiskHigh || lowOnly.LowConfidenceCount != 1 {
		t.Errorf("只有低置信度分类且无策略必须是高风险建议：%+v", lowOnly)
	}
	if !strings.Contains(strings.Join(lowOnly.RiskReasons, " "), "建议") {
		t.Error("低置信度分类的风险依据必须写明这是建议而不是结论")
	}

	lowCovered, err := BuildSensitiveExposure(aiExposureInput(DataStateCollected,
		[]AISensitiveColumn{aiTestColumn("payload", SensitiveFinancial, 0.55)}, aiAllEnforcedPolicies), evidence)
	if err != nil {
		t.Fatal(err)
	}
	if lowCovered.RiskLevel != AIRiskMedium {
		t.Errorf("低置信度分类即使被策略覆盖也应保留复核建议（中风险）：%+v", lowCovered)
	}

	notCollected, err := BuildSensitiveExposure(aiExposureInput(DataStateCollected,
		[]AISensitiveColumn{aiTestColumn("customer_id", SensitivePII, 0.98)}, aiNotCollectedPolicies), evidence)
	if err != nil {
		t.Fatal(err)
	}
	if notCollected.PolicyCoverage != AIPolicyNotCollected || notCollected.RiskLevel != AIRiskUndetermined {
		t.Errorf("策略未采集时风险必须是 undetermined，不能视为已安全：%+v", notCollected)
	}
	if !strings.Contains(strings.Join(notCollected.RiskReasons, " "), "不能视为已安全") {
		t.Error("策略未采集的风险依据必须写明「不能视为已安全」")
	}

	scanMissing, err := BuildSensitiveExposure(SensitiveExposureInput{
		ScanState: DataStateNotCollected, ScanReason: "敏感分类采集任务未接入",
		Threshold:      DefaultSensitivityThreshold,
		RowFilterState: PolicyDisplayEnforced, ColumnMaskState: PolicyDisplayEnforced,
		TagPolicyState: PolicyDisplayEnforced, ProjectionState: PolicyDisplayEnforced,
		AccessWindow: "近 7 天",
	}, evidence)
	if err != nil {
		t.Fatal(err)
	}
	if scanMissing.RiskLevel != AIRiskUndetermined || scanMissing.AccessesSensitive {
		t.Errorf("敏感分类未采集时风险必须是 undetermined，且不能声明访问敏感数据：%+v", scanMissing)
	}

	emptyScan, err := BuildSensitiveExposure(aiExposureInput(DataStateEmpty, []AISensitiveColumn{}, aiAllEnforcedPolicies), evidence)
	if err != nil {
		t.Fatal(err)
	}
	if emptyScan.RiskLevel != AIRiskLow || emptyScan.AccessesSensitive {
		t.Errorf("已采集且没有敏感列时风险为低且不访问敏感数据：%+v", emptyScan)
	}

	// 低置信度标记必须按阈值重算，不能信任调用方传入的 false。
	trusted := AISensitiveColumn{
		AssetID: "orders", AssetName: "fact_orders",
		Classification: SensitiveClassification{Column: "payload", Tag: SensitiveFinancial, Source: ClassificationAutomatedScanner, Confidence: 0.42},
	}
	recomputed, err := BuildSensitiveExposure(aiExposureInput(DataStateCollected, []AISensitiveColumn{trusted}, aiNoPolicies), evidence)
	if err != nil {
		t.Fatal(err)
	}
	if !recomputed.Columns[0].LowConfidence || recomputed.LowConfidenceCount != 1 {
		t.Errorf("低置信度必须按阈值重算：%+v", recomputed.Columns[0])
	}

	// 非法输入必须被拒绝。
	if _, err := BuildSensitiveExposure(aiExposureInput(DataStateCollected, []AISensitiveColumn{aiTestColumn("x", SensitiveTag("unknown"), 0.9)}, aiAllEnforcedPolicies), evidence); err == nil {
		t.Error("未知敏感标签必须被拒绝")
	}
	if _, err := BuildSensitiveExposure(aiExposureInput(DataStateCollected, []AISensitiveColumn{aiTestColumn("x", SensitivePII, 1.4)}, aiAllEnforcedPolicies), evidence); err == nil {
		t.Error("越界置信度必须被拒绝")
	}
}

func TestAIAssetSensitiveExposureShape(t *testing.T) {
	state := aiAssetsForTest(t)
	for _, id := range state.aiAssets.order {
		detail := aiAssetForTest(t, state, id)
		exposure := detail.Exposure
		if exposure.Columns == nil || exposure.RiskReasons == nil {
			t.Errorf("AI 资产 %s 的敏感暴露必须是数组而不是 null", id)
		}
		if strings.TrimSpace(exposure.AccessWindow) == "" {
			t.Errorf("AI 资产 %s 的敏感暴露必须声明访问统计窗口", id)
		}
		if exposure.PolicyCoverage == AIPolicyNotCollected && exposure.RiskLevel != AIRiskUndetermined {
			t.Errorf("AI 资产 %s 的策略未采集时不能给出 %q 风险", id, exposure.RiskLevel)
		}
		if exposure.ScanState != DataStateCollected && exposure.ScanState != DataStateEmpty && exposure.RiskLevel != AIRiskUndetermined {
			t.Errorf("AI 资产 %s 的分类未采集时不能给出 %q 风险", id, exposure.RiskLevel)
		}
	}
	// 低置信度建议必须出现在演示数据里，并被标注为低置信度。
	growth := aiAssetForTest(t, state, "agent-growth-copilot")
	if growth.Exposure.LowConfidenceCount == 0 || growth.Exposure.RiskLevel != AIRiskHigh {
		t.Errorf("growth_copilot_agent 必须是「只有低置信度分类且无策略」的高风险建议：%+v", growth.Exposure)
	}
	for _, column := range growth.Exposure.Columns {
		if !column.LowConfidence {
			t.Errorf("growth_copilot_agent 的分类必须全部标记为低置信度：%+v", column)
		}
	}
	// 策略未采集不得显示为低风险。
	support := aiAssetForTest(t, state, "agent-support-triage")
	if support.Exposure.PolicyCoverage != AIPolicyNotCollected || support.Exposure.RiskLevel != AIRiskUndetermined {
		t.Errorf("support_triage_agent 必须是策略未采集 + undetermined：%+v", support.Exposure)
	}
}

// ---------------------------------------------------------------------------
// 调用、Token 与成本
// ---------------------------------------------------------------------------

func TestAICallMetricsInsufficientSamples(t *testing.T) {
	state := aiAssetsForTest(t)
	index := aiAssetForTest(t, state, "vidx-customer-segments")
	if index.Calls.SampleState != AISampleInsufficient {
		t.Fatalf("customer_segment_index 必须是样本不足：%+v", index.Calls)
	}
	if index.Calls.ErrorRate != nil || index.Calls.Cost != nil {
		t.Errorf("样本不足时不能给出错误率与成本：%+v", index.Calls)
	}
	if index.Calls.CallCount == nil || *index.Calls.CallCount >= MinAIAssetCallSamples {
		t.Errorf("样本不足资产的调用量必须小于最小样本量：%+v", index.Calls.CallCount)
	}
	if strings.TrimSpace(index.Calls.Reason) == "" {
		t.Error("样本不足必须写明原因")
	}

	insufficient, err := state.AIAssets(AIAssetFilter{Kind: AIAssetVectorIndex})
	if err != nil || insufficient.State != DataStateCollected || len(insufficient.Items) != 1 {
		t.Fatalf("按类型筛选向量索引失败：%+v", insufficient)
	}
	summary := insufficient.Items[0]
	if summary.CallSampleState != AISampleInsufficient || summary.EstimatedCostCNY != nil {
		t.Errorf("样本不足的摘要不能给出成本：%+v", summary)
	}
	if summary.CallCount == nil || *summary.CallCount != 312 {
		t.Errorf("样本不足时仍应给出已采集的调用量：%+v", summary.CallCount)
	}

	// 零调用：是已采集的零值 + 样本不足，不是「未采集」。
	zero := AICallMetrics{
		State: DataStateCollected, SampleState: AISampleInsufficient, Window: "近 7 天",
		CallCount: aiInt64(0), MinSamples: MinAIAssetCallSamples, Reason: AIInsufficientSamplesNote,
		Note: "零调用", Evidence: demoAIEvidence("零调用测试"),
	}
	if err := zero.Validate(); err != nil {
		t.Errorf("零调用 + 样本不足应当合法：%v", err)
	}

	// 样本不足不得编造错误率与成本；样本充足不得缺少成本。
	invalid := zero
	invalid.ErrorRate = aiFloat64(0.01)
	if err := invalid.Validate(); err == nil || !strings.Contains(err.Error(), "错误率") {
		t.Errorf("样本不足携带错误率必须被拒绝，得到 %v", err)
	}
	invalidCost := zero
	invalidCost.Cost = ptrAICost(demoAICostEstimate(AITokenUsage{InputTokens: 10, TotalTokens: 10}, 0.04, 0.12, "测试"))
	if err := invalidCost.Validate(); err == nil || !strings.Contains(err.Error(), "成本") {
		t.Errorf("样本不足携带成本必须被拒绝，得到 %v", err)
	}
	sufficientWithoutCost := AICallMetrics{
		State: DataStateCollected, SampleState: AISampleSufficient, Window: "近 7 天",
		CallCount: aiInt64(MinAIAssetCallSamples), MinSamples: MinAIAssetCallSamples,
		ErrorRate: aiFloat64(0.01), Note: "测试", Evidence: demoAIEvidence("样本充足测试"),
	}
	if err := sufficientWithoutCost.Validate(); err == nil || !strings.Contains(err.Error(), "成本") {
		t.Errorf("样本充足缺少成本估算必须被拒绝，得到 %v", err)
	}
	notCollected := AICallMetrics{
		State: DataStateNotCollected, SampleState: AISampleNotCollected, Reason: "调用计量未接入",
		Window: "近 7 天", Note: "未采集", Evidence: demoAIEvidence("未采集测试"),
	}
	if err := notCollected.Validate(); err != nil {
		t.Errorf("调用未采集的分块应当合法：%v", err)
	}
	if notCollected.CallCount != nil {
		t.Error("调用未采集时调用量必须是 null")
	}
}

func TestAITokenTotalConsistency(t *testing.T) {
	state := aiAssetsForTest(t)
	for _, id := range state.aiAssets.order {
		detail := aiAssetForTest(t, state, id)
		if detail.Calls.Tokens == nil {
			t.Errorf("AI 资产 %s 必须给出 Token 分项", id)
			continue
		}
		tokens := *detail.Calls.Tokens
		if tokens.TotalTokens != tokens.InputTokens+tokens.OutputTokens {
			t.Errorf("AI 资产 %s 的 Token 合计 %d 不等于 %d + %d", id, tokens.TotalTokens, tokens.InputTokens, tokens.OutputTokens)
		}
		if summary := detail.Summary(); summary.TotalTokens == nil || *summary.TotalTokens != tokens.TotalTokens {
			t.Errorf("AI 资产 %s 的摘要 Token 合计必须来自明细：%+v", id, summary.TotalTokens)
		}
	}
	if err := (AITokenUsage{InputTokens: 100, OutputTokens: 20, TotalTokens: 130}).Validate(); err == nil {
		t.Error("Token 合计不一致必须被拒绝")
	}
	if err := (AITokenUsage{InputTokens: -1, OutputTokens: 0, TotalTokens: -1}).Validate(); err == nil {
		t.Error("Token 分项为负必须被拒绝")
	}
}

func TestAICostEstimateUsesModelInferenceEstimateBasis(t *testing.T) {
	state := aiAssetsForTest(t)
	for _, id := range state.aiAssets.order {
		detail := aiAssetForTest(t, state, id)
		if detail.Calls.SampleState == AISampleInsufficient {
			if detail.Calls.Cost != nil {
				t.Errorf("AI 资产 %s 样本不足时不能给出成本", id)
			}
			continue
		}
		cost := detail.Calls.Cost
		if cost == nil {
			t.Errorf("AI 资产 %s 样本充足时必须给出成本估算", id)
			continue
		}
		if cost.Category != CostCategoryModelInference || cost.Basis != CostBasisEstimate {
			t.Errorf("AI 资产 %s 的成本类别 / 口径错误：%+v", id, cost)
		}
		if !cost.IsEstimate || cost.IsBill {
			t.Errorf("AI 资产 %s 的成本必须是估算且不是账单：%+v", id, cost)
		}
		if cost.DelayHours != CostCategoryEstimateDelayHours(CostCategoryModelInference) {
			t.Errorf("AI 资产 %s 的成本延迟必须是 model-inference 的估算延迟：%d", id, cost.DelayHours)
		}
		if strings.TrimSpace(cost.PricingBasis) == "" || strings.TrimSpace(cost.NonBillingNote) == "" {
			t.Errorf("AI 资产 %s 的成本必须声明单价依据与非账单口径", id)
		}
		// 成本金额必须与 Token 和单价一致（演示域与测试共用同一估算函数）。
		want := estimateAIInferenceCost(*detail.Calls.Tokens, 0.04, 0.12)
		switch id {
		case "agent-growth-copilot":
			want = estimateAIInferenceCost(*detail.Calls.Tokens, 0.08, 0.24)
		case "agent-support-triage":
			want = estimateAIInferenceCost(*detail.Calls.Tokens, 0.06, 0.18)
		}
		if cost.AmountCNY != want {
			t.Errorf("AI 资产 %s 的成本金额 %v 与 Token × 单价估算 %v 不一致", id, cost.AmountCNY, want)
		}
	}

	invalid := demoAICostEstimate(AITokenUsage{InputTokens: 10, TotalTokens: 10}, 0.04, 0.12, "测试")
	invalid.IsBill = true
	if err := invalid.Validate(); err == nil || !strings.Contains(err.Error(), "isBill") {
		t.Errorf("成本不能标记为账单，得到 %v", err)
	}
	invalidCategory := demoAICostEstimate(AITokenUsage{InputTokens: 10, TotalTokens: 10}, 0.04, 0.12, "测试")
	invalidCategory.Category = CostCategorySQLWarehouse
	if err := invalidCategory.Validate(); err == nil {
		t.Error("成本类别必须是 model-inference")
	}
}

// ---------------------------------------------------------------------------
// 配置变更差异
// ---------------------------------------------------------------------------

func TestAIConfigChangeDiff(t *testing.T) {
	state := aiAssetsForTest(t)
	growth := aiAssetForTest(t, state, "agent-growth-copilot")
	if len(growth.ConfigChanges) < 2 {
		t.Fatalf("growth_copilot_agent 必须有配置变更历史：%d", len(growth.ConfigChanges))
	}
	change := growth.ConfigChanges[0]
	diff := DiffAIConfigChangeItems(change.Items)
	if len(diff.Changed) == 0 {
		t.Error("配置变更必须至少有 1 个变更项")
	}
	if !strings.Contains(diff.Text, "→") {
		t.Errorf("差异摘要必须展示前后值：%q", diff.Text)
	}
	if change.Summary != diff.Text {
		t.Errorf("配置变更摘要必须由差异函数生成：%q vs %q", change.Summary, diff.Text)
	}
	unchangedItems := []AIConfigChangeItem{
		aiConfigChangeItem(AIConfigModelVersion, "模型版本", "v3", "v3"),
	}
	if got := DiffAIConfigChangeItems(unchangedItems); len(got.Changed) != 0 || !strings.Contains(got.Text, "未发生配置变更") {
		t.Errorf("前后相同的配置项必须记为未变更：%+v", got)
	}
	if unchangedItems[0].Changed {
		t.Error("前后相同的配置项不能标记 changed")
	}

	invalid := change
	invalid.Items = []AIConfigChangeItem{aiConfigChangeItem(AIConfigToolSet, "工具集", "a", "a")}
	if err := invalid.Validate(); err == nil {
		t.Error("没有任何真实变更的配置记录必须被拒绝")
	}
	missingOperator := change
	missingOperator.ChangedBy = ""
	if err := missingOperator.Validate(); err == nil || !strings.Contains(err.Error(), "操作人") {
		t.Errorf("配置变更缺少操作人必须被拒绝，得到 %v", err)
	}
	// 至少一个模型有配置变更历史。
	churn := aiAssetForTest(t, state, "model-churn-propensity")
	if churn.ConfigChangeState != DataStateCollected || len(churn.ConfigChanges) == 0 {
		t.Error("churn_propensity_v3 必须有配置变更历史")
	}
	// 未采集配置变更的资产必须解释原因，不能显示成「没有变更」。
	support := aiAssetForTest(t, state, "agent-support-triage")
	if support.ConfigChangeState != DataStateNotCollected || strings.TrimSpace(support.ConfigChangeNote) == "" {
		t.Errorf("support_triage_agent 的配置变更必须显式未采集并说明原因：%+v", support.ConfigChangeState)
	}
}

// ---------------------------------------------------------------------------
// 执行 Trace
// ---------------------------------------------------------------------------

func TestAIExecutionTraceIsFieldMatchWithoutTraceID(t *testing.T) {
	state := aiAssetsForTest(t)
	for _, id := range state.aiAssets.order {
		detail := aiAssetForTest(t, state, id)
		trace := detail.Trace
		if trace.State != DataStateCollected {
			t.Errorf("AI 资产 %s 的执行 Trace 必须已编排：%+v", id, trace)
			continue
		}
		if trace.TraceState != TraceStateFieldMatch {
			t.Errorf("AI 资产 %s 的 traceState 必须是 %q，得到 %q", id, TraceStateFieldMatch, trace.TraceState)
		}
		if trace.TraceStateLabel != TraceStateLabel {
			t.Errorf("AI 资产 %s 的 traceStateLabel 必须是 %q", id, TraceStateLabel)
		}
		if trace.DistributedTrace {
			t.Errorf("AI 资产 %s 不能声明分布式追踪", id)
		}
		if len(trace.MatchFields) == 0 {
			t.Errorf("AI 资产 %s 必须声明字段匹配依据", id)
		}
		if len(trace.Nodes) == 0 {
			t.Errorf("AI 资产 %s 的执行 Trace 必须有节点", id)
		}
		for index := 1; index < len(trace.Nodes); index++ {
			if trace.Nodes[index].StartedAt.Before(trace.Nodes[index-1].StartedAt) {
				t.Errorf("AI 资产 %s 的执行节点必须按时间升序排列", id)
			}
		}
		for _, node := range trace.Nodes {
			if node.EndedAt.Before(node.StartedAt) {
				t.Errorf("AI 资产 %s 的节点 %s 结束时间早于开始时间", id, node.ID)
			}
			if node.ConfidenceLabel == "" || node.ConfidenceNote == "" {
				t.Errorf("AI 资产 %s 的节点 %s 必须标注关联置信度", id, node.ID)
			}
			// 节点只能按字段相等匹配，不能出现伪造的 traceId。
			if strings.Contains(strings.ToLower(node.MatchField), "traceid") {
				t.Errorf("AI 资产 %s 的节点 %s 匹配字段不能是 traceId", id, node.ID)
			}
		}
		payload, err := json.Marshal(detail)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(payload), `"traceId"`) {
			t.Errorf("AI 资产 %s 的载荷不能出现 traceId 字段", id)
		}
	}

	// 节点乱序必须被拒绝。
	detail := aiAssetForTest(t, state, "model-churn-propensity")
	unsorted := cloneAIAssetDetail(detail)
	unsorted.Trace.Nodes[0], unsorted.Trace.Nodes[1] = unsorted.Trace.Nodes[1], unsorted.Trace.Nodes[0]
	if err := unsorted.Trace.Validate(); err == nil || !strings.Contains(err.Error(), "时间升序") {
		t.Errorf("乱序的执行节点必须被拒绝，得到 %v", err)
	}
	distributed := detail.Trace
	distributed.DistributedTrace = true
	if err := distributed.Validate(); err == nil || !strings.Contains(err.Error(), "分布式追踪") {
		t.Errorf("声明分布式追踪必须被拒绝，得到 %v", err)
	}
	badState := detail.Trace
	badState.TraceState = "distributed"
	if err := badState.Validate(); err == nil {
		t.Error("非 field-match 的 traceState 必须被拒绝")
	}
}

// ---------------------------------------------------------------------------
// 端到端血缘
// ---------------------------------------------------------------------------

func TestAIEndToEndLineageConsistency(t *testing.T) {
	state := aiAssetsForTest(t)
	domain := state.aiAssets
	chainWithFeatureAndVector := 0
	declaredEdges := 0
	servingEdges := 0
	lineageEdges := 0
	for _, id := range domain.order {
		detail := aiAssetForTest(t, state, id)
		chain := detail.Lineage
		if chain.State != DataStateCollected {
			t.Errorf("AI 资产 %s 的端到端链路必须已编排：%s", id, chain.Reason)
			continue
		}
		if err := chain.Validate(); err != nil {
			t.Errorf("AI 资产 %s 的端到端链路非法：%v", id, err)
		}
		if err := ValidateAIChainAgainstLineage(chain, domain.lineage); err != nil {
			t.Errorf("AI 资产 %s 的端到端链路与血缘图矛盾：%v", id, err)
		}
		hasFeature := false
		hasVector := false
		for _, node := range chain.Nodes {
			if node.InLineage {
				lineageNode, ok := domain.lineage.nodes[node.NodeID]
				if !ok {
					t.Errorf("AI 资产 %s 的链路节点 %s 声明来自血缘图但不存在", id, node.NodeID)
					continue
				}
				if lineageNode.Kind != node.Kind || lineageNode.Name != node.Name {
					t.Errorf("AI 资产 %s 的链路节点 %s 与血缘图不一致：%q/%q vs %q/%q",
						id, node.NodeID, node.Kind, node.Name, lineageNode.Kind, lineageNode.Name)
				}
			}
			if node.Kind == LineageKindFeature {
				hasFeature = true
			}
			if node.AssetKind == AIAssetVectorIndex {
				hasVector = true
			}
		}
		if hasFeature && hasVector {
			chainWithFeatureAndVector++
		}
		for _, edge := range chain.Edges {
			switch edge.Source {
			case AIChainEdgeLineage:
				lineageEdges++
				positions, ok := domain.lineage.tableEdgeByPair[edge.FromNodeID+"->"+edge.ToNodeID]
				if !ok || len(positions) == 0 {
					t.Errorf("AI 资产 %s 的血缘边 %s → %s 不存在", id, edge.FromNodeID, edge.ToNodeID)
					continue
				}
				if positions[0] >= len(domain.lineage.tableEdges) || domain.lineage.tableEdges[positions[0]].ProducerID != edge.ProducerID {
					t.Errorf("AI 资产 %s 的血缘边 %s → %s 的 producerId 不一致", id, edge.FromNodeID, edge.ToNodeID)
				}
			case AIChainEdgeDeclaredDependency:
				declaredEdges++
				target, ok := domain.assets[edge.ToNodeID]
				if !ok {
					t.Errorf("声明依赖边 %s → %s 的终点不是 AI 资产", edge.FromNodeID, edge.ToNodeID)
					continue
				}
				backed := false
				for _, dependency := range target.DataDependencies {
					if dependency.AssetID == edge.FromNodeID {
						backed = true
					}
				}
				for _, source := range target.FeatureSources {
					if source.NodeID == edge.FromNodeID {
						backed = true
					}
				}
				if !backed {
					t.Errorf("声明依赖边 %s → %s 没有对应的依赖登记", edge.FromNodeID, edge.ToNodeID)
				}
			case AIChainEdgeServing:
				servingEdges++
				source, ok := domain.assets[edge.FromNodeID]
				if !ok {
					t.Errorf("服务关系边 %s → %s 的起点不是 AI 资产", edge.FromNodeID, edge.ToNodeID)
					continue
				}
				target, ok := domain.assets[edge.ToNodeID]
				if !ok || target.Kind != AIAssetEndpoint {
					t.Errorf("服务关系边 %s → %s 的终点必须是服务端点", edge.FromNodeID, edge.ToNodeID)
					continue
				}
				if source.Kind != AIAssetModel && source.Kind != AIAssetAgent && source.Kind != AIAssetFunction {
					t.Errorf("服务关系边 %s → %s 的起点必须是模型 / Agent / 函数，得到 %q", edge.FromNodeID, edge.ToNodeID, source.Kind)
				}
			}
		}
	}
	if chainWithFeatureAndVector == 0 {
		t.Error("必须至少有一条端到端链路同时包含特征表与向量索引")
	}
	if lineageEdges == 0 || declaredEdges == 0 || servingEdges == 0 {
		t.Errorf("链路必须同时包含血缘边、声明依赖边与服务关系边：lineage=%d declared=%d serving=%d", lineageEdges, declaredEdges, servingEdges)
	}
	// 与血缘图矛盾必须被识别出来。
	churn := aiAssetForTest(t, state, "model-churn-propensity")
	tampered := churn.Lineage
	tampered.Nodes = append([]AIChainNode{}, churn.Lineage.Nodes...)
	for index := range tampered.Nodes {
		if tampered.Nodes[index].InLineage {
			tampered.Nodes[index].Name = "被篡改的名称"
			break
		}
	}
	if err := ValidateAIChainAgainstLineage(tampered, domain.lineage); err == nil {
		t.Error("与血缘图不一致的节点名称必须被拒绝")
	}
}

// ---------------------------------------------------------------------------
// 与语义 / 成本 / 血缘 / 目录的一致性
// ---------------------------------------------------------------------------

func TestAIAssetsConsistentWithSemanticsCostsLineageAndCatalog(t *testing.T) {
	state := aiAssetsForTest(t)
	schemas := demoAssetFields(state.Snapshot().Assets)
	kindCounts := map[AIAssetKind]int{}
	for _, id := range state.aiAssets.order {
		detail := aiAssetForTest(t, state, id)
		kindCounts[detail.Kind]++
		for _, dependency := range detail.DataDependencies {
			fields, ok := schemas[dependency.AssetID]
			if !ok {
				t.Errorf("AI 资产 %s 依赖了不存在的资产 %q", id, dependency.AssetID)
				continue
			}
			for _, column := range dependency.Columns {
				if !fields[column] {
					t.Errorf("AI 资产 %s 依赖的字段 %s.%s 不在演示目录 Schema 中", id, dependency.AssetID, column)
				}
			}
		}
		for _, view := range detail.SemanticViews {
			definition, ok := state.semantics.metrics[view.MetricID]
			if !ok {
				t.Errorf("AI 资产 %s 引用了语义层不存在的指标 %q", id, view.MetricID)
				continue
			}
			if view.DisplayName != definition.DisplayName {
				t.Errorf("AI 资产 %s 的语义视图显示名 %q 与语义层 %q 不一致", id, view.DisplayName, definition.DisplayName)
			}
		}
		for _, source := range detail.FeatureSources {
			if source.Kind != AIAssetFeatureTable && source.Kind != AIAssetVectorIndex {
				t.Errorf("AI 资产 %s 的特征来源 %s 类型非法：%q", id, source.NodeID, source.Kind)
			}
			if source.Kind == AIAssetVectorIndex {
				if _, ok := state.aiAssets.assets[source.NodeID]; !ok {
					t.Errorf("AI 资产 %s 的向量索引来源 %s 必须登记在 AI 资产域", id, source.NodeID)
				}
			}
		}
		if detail.Kind == AIAssetAgent && len(detail.Tools) < 2 {
			t.Errorf("Agent %s 必须登记至少 2 个工具，得到 %d", id, len(detail.Tools))
		}
		if detail.Kind == AIAssetModel && strings.TrimSpace(detail.Endpoint) == "" {
			t.Errorf("模型 %s 必须给出服务端点", id)
		}
	}
	if kindCounts[AIAssetModel] != 2 || kindCounts[AIAssetAgent] != 2 {
		t.Errorf("模型 / Agent 数量不符合要求：%+v", kindCounts)
	}
	growth := aiAssetForTest(t, state, "agent-growth-copilot")
	if len(growth.SemanticViews) == 0 || len(growth.Tools) < 2 {
		t.Errorf("growth_copilot_agent 必须使用语义指标并登记 2 个以上工具：views=%d tools=%d", len(growth.SemanticViews), len(growth.Tools))
	}
	usedMetrics := map[string]bool{}
	for _, view := range growth.SemanticViews {
		usedMetrics[view.MetricID] = true
	}
	if !usedMetrics["metric-net-revenue"] || !usedMetrics["metric-active-customers"] {
		t.Errorf("growth_copilot_agent 必须引用步骤 21 的净收入与活跃客户数指标：%+v", usedMetrics)
	}
	// 工具必须显式声明是否访问敏感数据，且列名来自真实字段。
	for _, tool := range growth.Tools {
		if tool.AccessesSensitiveData && len(tool.SensitiveColumns) == 0 {
			t.Errorf("工具 %s 声明访问敏感数据但没有列出敏感列", tool.ID)
		}
	}
	// 血缘图必须存在 Agent 节点，避免链路凭空生成。
	if node, ok := state.lineage.nodes["agent-growth-copilot"]; !ok || node.Kind != LineageKindAgent {
		t.Error("演示血缘图必须存在 agent-growth-copilot 的 Agent 节点")
	}
	if node, ok := state.lineage.nodes["model-churn-propensity"]; !ok || node.Kind != LineageKindModel {
		t.Error("演示血缘图必须存在 model-churn-propensity 的模型节点")
	}
	// 血缘节点类型映射必须复用 lineage.go 的枚举。
	for _, kind := range AIAssetKinds() {
		lineageKind, note := LineageKindForAIAssetKind(kind)
		if !lineageKind.Valid() {
			t.Errorf("AI 资产类型 %q 映射到未知血缘节点类型 %q", kind, lineageKind)
		}
		if (kind == AIAssetVectorIndex || kind == AIAssetEndpoint) && strings.TrimSpace(note) == "" {
			t.Errorf("AI 资产类型 %q 的映射必须说明理由（血缘图没有对应节点类型）", kind)
		}
	}
}

// ---------------------------------------------------------------------------
// 治理标记与摘要
// ---------------------------------------------------------------------------

func TestAIAssetGovernanceFlags(t *testing.T) {
	state := aiAssetsForTest(t)
	endpoint := aiAssetForTest(t, state, "endpoint-ai-serving")
	flags := AIGovernanceFlagsFor(endpoint)
	if !containsAIGovernanceFlag(flags, AIGovernanceDeprecatedStillCalled) {
		t.Errorf("已弃用但仍被调用的端点必须带治理标记：%+v", flags)
	}
	support := aiAssetForTest(t, state, "agent-support-triage")
	flags = AIGovernanceFlagsFor(support)
	if !containsAIGovernanceFlag(flags, AIGovernancePolicyNotCollected) {
		t.Errorf("策略未采集的资产必须带治理标记：%+v", flags)
	}
	growth := aiAssetForTest(t, state, "agent-growth-copilot")
	flags = AIGovernanceFlagsFor(growth)
	if !containsAIGovernanceFlag(flags, AIGovernanceLowConfidenceOnly) {
		t.Errorf("只有低置信度分类且无策略的资产必须带治理标记：%+v", flags)
	}
	index := aiAssetForTest(t, state, "vidx-customer-segments")
	flags = AIGovernanceFlagsFor(index)
	if !containsAIGovernanceFlag(flags, AIGovernanceInsufficientSamples) {
		t.Errorf("样本不足的资产必须带治理标记：%+v", flags)
	}
	for _, flag := range AIGovernanceFlags() {
		if strings.TrimSpace(AIGovernanceFlagNote(flag)) == "" {
			t.Errorf("治理标记 %q 必须有固定说明", flag)
		}
	}
	// 摘要与明细必须一致。
	for _, id := range state.aiAssets.order {
		detail := aiAssetForTest(t, state, id)
		summary := detail.Summary()
		if summary.ExposureRisk != detail.Exposure.RiskLevel ||
			summary.PolicyCoverage != detail.Exposure.PolicyCoverage ||
			summary.TraceState != detail.Trace.TraceState {
			t.Errorf("AI 资产 %s 的摘要与明细不一致：%+v", id, summary)
		}
		if summary.GovernanceNote == "" {
			t.Errorf("AI 资产 %s 的摘要必须带治理说明", id)
		}
	}
}

func containsAIGovernanceFlag(flags []AIGovernanceFlag, target AIGovernanceFlag) bool {
	for _, flag := range flags {
		if flag == target {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// HTTP 接口：404 / 400 与状态码
// ---------------------------------------------------------------------------

func TestAIAssetHandlers(t *testing.T) {
	state := aiAssetsForTest(t)
	server := httptest.NewServer(NewHandler(state, ""))
	defer server.Close()

	var collection Collection[AIAssetSummary]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/ai/assets", &collection); status != http.StatusOK {
		t.Fatalf("AI 资产列表必须返回 200，得到 %d", status)
	}
	if collection.State != DataStateCollected || len(collection.Items) != 6 {
		t.Fatalf("AI 资产列表应返回 6 个资产：%+v", collection)
	}
	for _, summary := range collection.Items {
		if summary.TraceState != TraceStateFieldMatch {
			t.Errorf("列表中的 traceState 必须是 field-match：%+v", summary)
		}
		if summary.CostIsEstimate && summary.EstimatedCostCNY == nil {
			t.Errorf("标记为估算成本时必须给出金额：%+v", summary)
		}
	}

	var models Collection[AIAssetSummary]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/ai/assets?kind=model", &models); status != http.StatusOK {
		t.Fatalf("按类型筛选必须返回 200，得到 %d", status)
	}
	if len(models.Items) != 2 {
		t.Errorf("kind=model 应返回 2 个模型，得到 %d", len(models.Items))
	}

	var deprecated Collection[AIAssetSummary]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/ai/assets?status=deprecated", &deprecated); status != http.StatusOK {
		t.Fatalf("按状态筛选必须返回 200，得到 %d", status)
	}
	if len(deprecated.Items) != 1 || deprecated.Items[0].ID != "endpoint-ai-serving" {
		t.Errorf("status=deprecated 应只返回已弃用端点：%+v", deprecated.Items)
	}

	var empty Collection[AIAssetSummary]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/ai/assets?kind=function&status=active", &empty); status != http.StatusOK {
		t.Fatalf("无命中筛选必须返回 200，得到 %d", status)
	}
	if empty.State != DataStateEmpty || len(empty.Items) != 0 {
		t.Errorf("无命中的筛选结果必须是 empty，而不是 not-collected：%+v", empty)
	}

	for _, path := range []string{
		"/api/v1/ai/assets?kind=llm",
		"/api/v1/ai/assets?status=retired",
		"/api/v1/ai/assets?kind=model&status=unknown",
	} {
		var payload map[string]any
		status, _ := deploymentGetJSON(t, server, path, &payload)
		if status != http.StatusBadRequest {
			t.Errorf("%s 必须返回 400，得到 %d", path, status)
		}
		if message, _ := payload["error"].(string); !strings.Contains(message, "AI 资产查询参数非法") {
			t.Errorf("%s 的 400 响应必须说明参数非法，得到 %q", path, message)
		}
	}

	var detail Record[AIAssetDetail]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/ai/assets/model-churn-propensity", &detail); status != http.StatusOK {
		t.Fatalf("AI 资产明细必须返回 200，得到 %d", status)
	}
	if detail.State != DataStateCollected || detail.Value == nil {
		t.Fatalf("AI 资产明细必须是 collected：%+v", detail)
	}
	if detail.Value.Trace.TraceState != TraceStateFieldMatch {
		t.Errorf("AI 资产明细的 traceState 必须是 field-match：%+v", detail.Value.Trace)
	}

	var missingAI Record[AIAssetDetail]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/ai/assets/agent-unknown", &missingAI); status != http.StatusNotFound {
		t.Fatalf("未知 AI 资产必须返回 404，得到 %d", status)
	}
	if missingAI.State != DataStateNotConnected || missingAI.Value != nil {
		t.Errorf("未知 AI 资产必须返回 not-connected 且 value=null：%+v", missingAI)
	}

	var context Record[AssetAIContext]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/assets/orders/ai", &context); status != http.StatusOK {
		t.Fatalf("资产 AI 上下文必须返回 200，得到 %d", status)
	}
	if context.State != DataStateCollected || context.Value == nil {
		t.Fatalf("orders 必须有 AI 消费者：%+v", context)
	}
	if context.Value.Exposure.ConsumerCount != len(context.Value.Consumers) {
		t.Errorf("暴露摘要的消费者计数必须与清单一致：%+v", context.Value.Exposure)
	}
	if context.Value.Chain.State != DataStateCollected {
		t.Errorf("资产 AI 链路必须已编排：%s", context.Value.Chain.Reason)
	}
	if len(context.Value.Exposure.SensitiveColumns) == 0 {
		t.Errorf("orders 被多个 AI 资产访问，暴露摘要必须聚合敏感列：%+v", context.Value.Exposure)
	}
	for _, column := range context.Value.Exposure.SensitiveColumns {
		if !strings.Contains(column, ".") {
			t.Errorf("聚合敏感列必须写成 assetName.column，得到 %q", column)
		}
	}
	if err := ValidateAIChainAgainstLineage(context.Value.Chain, state.aiAssets.lineage); err != nil {
		t.Errorf("资产 AI 链路与血缘图矛盾：%v", err)
	}

	var noConsumers Record[AssetAIContext]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/assets/inventory/ai", &noConsumers); status != http.StatusOK {
		t.Fatalf("没有 AI 消费者的资产必须返回 200，得到 %d", status)
	}
	if noConsumers.State != DataStateNotCollected || noConsumers.Value != nil {
		t.Errorf("没有 AI 消费者时必须返回 not-collected 且 value=null：%+v", noConsumers)
	}
	if !strings.Contains(noConsumers.Reason, "没有") {
		t.Errorf("not-collected 必须说明原因，得到 %q", noConsumers.Reason)
	}

	var missingAsset Record[AssetAIContext]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/assets/unknown/ai", &missingAsset); status != http.StatusNotFound {
		t.Fatalf("未知资产必须返回 404，得到 %d", status)
	}
	if missingAsset.State != DataStateNotConnected || missingAsset.Value != nil {
		t.Errorf("未知资产必须返回 not-connected 且 value=null：%+v", missingAsset)
	}
}

// ---------------------------------------------------------------------------
// camelCase 契约与 SSE 隔离
// ---------------------------------------------------------------------------

func TestAIAssetCamelCaseContract(t *testing.T) {
	state := aiAssetsForTest(t)
	var decoded map[string]any

	payload, err := json.Marshal(aiAssetSummariesForTest(t, state)[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "aiAssetSummary",
		"id", "name", "kind", "version", "owner", "status", "endpoint", "callCount",
		"callSampleState", "totalTokens", "exposureRisk", "policyCoverage", "sensitiveColumnCount",
		"lowConfidenceCount", "estimatedCostCny", "costIsEstimate", "traceState",
		"governanceFlags", "governanceNote", "evidence",
	)
	assertNoSnakeCaseKeys(t, decoded, "aiAssetSummary")

	detail := aiAssetForTest(t, state, "agent-growth-copilot")
	payload, err = json.Marshal(detail)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "aiAssetDetail",
		"id", "name", "namespace", "kind", "version", "owner", "status", "endpoint", "description",
		"dataDependencies", "featureSources", "semanticViews", "tools", "calls", "exposure",
		"configChanges", "configChangeState", "configChangeNote", "trace", "lineage", "note", "evidence",
	)
	assertNoSnakeCaseKeys(t, decoded, "aiAssetDetail")

	calls, _ := decoded["calls"].(map[string]any)
	requireJSONKeys(t, calls, "aiAssetDetail.calls",
		"state", "sampleState", "window", "callCount", "minSamples", "tokens",
		"latencyP50Ms", "latencyP95Ms", "errorRate", "cost", "note", "evidence",
	)
	tokens, _ := calls["tokens"].(map[string]any)
	requireJSONKeys(t, tokens, "aiAssetDetail.calls.tokens", "inputTokens", "outputTokens", "totalTokens")
	cost, _ := calls["cost"].(map[string]any)
	requireJSONKeys(t, cost, "aiAssetDetail.calls.cost",
		"category", "basis", "amountCny", "currency", "isEstimate", "isBill",
		"pricingBasis", "delayHours", "delayNote", "nonBillingNote", "evidence",
	)

	exposure, _ := decoded["exposure"].(map[string]any)
	requireJSONKeys(t, exposure, "aiAssetDetail.exposure",
		"accessesSensitive", "scanState", "threshold", "columns", "lowConfidenceCount",
		"policyCoverage", "policyNote", "rowFilterState", "columnMaskState", "tagPolicyState",
		"projectionState", "sensitiveAccessCount7d", "accessWindow", "riskLevel", "riskReasons",
		"note", "evidence",
	)
	columns, _ := exposure["columns"].([]any)
	if len(columns) == 0 {
		t.Fatal("growth_copilot_agent 必须有敏感列分类")
	}
	column, _ := columns[0].(map[string]any)
	requireJSONKeys(t, column, "aiAssetDetail.exposure.columns[0]",
		"assetId", "assetName", "column", "tag", "source", "confidence", "lowConfidence",
		"lastScannedAt", "note",
	)

	tools, _ := decoded["tools"].([]any)
	if len(tools) < 2 {
		t.Fatalf("growth_copilot_agent 必须登记 2 个以上工具，得到 %d", len(tools))
	}
	tool, _ := tools[0].(map[string]any)
	requireJSONKeys(t, tool, "aiAssetDetail.tools[0]",
		"id", "name", "purpose", "accessesSensitiveData", "sensitiveColumns", "callCount", "note", "evidence",
	)
	views, _ := decoded["semanticViews"].([]any)
	if len(views) == 0 {
		t.Fatal("growth_copilot_agent 必须引用语义指标")
	}
	view, _ := views[0].(map[string]any)
	requireJSONKeys(t, view, "aiAssetDetail.semanticViews[0]", "metricId", "displayName", "purpose", "evidence")

	changes, _ := decoded["configChanges"].([]any)
	if len(changes) == 0 {
		t.Fatal("growth_copilot_agent 必须有配置变更")
	}
	change, _ := changes[0].(map[string]any)
	requireJSONKeys(t, change, "aiAssetDetail.configChanges[0]", "id", "changedAt", "changedBy", "items", "summary", "evidence")
	items, _ := change["items"].([]any)
	item, _ := items[0].(map[string]any)
	requireJSONKeys(t, item, "aiAssetDetail.configChanges[0].items[0]", "kind", "label", "before", "after", "changed")

	trace, _ := decoded["trace"].(map[string]any)
	requireJSONKeys(t, trace, "aiAssetDetail.trace",
		"state", "traceState", "traceStateLabel", "explanation", "distributedTrace",
		"matchFields", "nodes", "note", "evidence",
	)
	if _, leaked := trace["traceId"]; leaked {
		t.Error("执行 Trace 不能携带 traceId 字段")
	}
	nodes, _ := trace["nodes"].([]any)
	if len(nodes) == 0 {
		t.Fatal("执行 Trace 必须有节点")
	}
	node, _ := nodes[0].(map[string]any)
	requireJSONKeys(t, node, "aiAssetDetail.trace.nodes[0]",
		"id", "kind", "label", "startedAt", "endedAt", "status", "detail",
		"matchField", "confidence", "confidenceLabel", "confidenceNote", "evidence",
	)

	lineage, _ := decoded["lineage"].(map[string]any)
	requireJSONKeys(t, lineage, "aiAssetDetail.lineage", "state", "rootNodeId", "nodes", "edges", "note", "evidence")
	lineageNodes, _ := lineage["nodes"].([]any)
	lineageNode, _ := lineageNodes[0].(map[string]any)
	requireJSONKeys(t, lineageNode, "aiAssetDetail.lineage.nodes[0]",
		"nodeId", "name", "kind", "assetKind", "assetId", "namespace", "owner",
		"source", "inLineage", "registered", "note", "evidence",
	)
	lineageEdges, _ := lineage["edges"].([]any)
	lineageEdge, _ := lineageEdges[0].(map[string]any)
	requireJSONKeys(t, lineageEdge, "aiAssetDetail.lineage.edges[0]",
		"fromNodeId", "toNodeId", "source", "purpose", "producerId", "confidence", "evidence",
	)

	context, err := state.AssetAIContext("orders")
	if err != nil || context.Value == nil {
		t.Fatalf("orders 必须有 AI 上下文：%v", err)
	}
	payload, err = json.Marshal(*context.Value)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "assetAIContext",
		"assetId", "assetName", "namespace", "consumers", "exposure", "chain", "note", "evidence",
	)
	assertNoSnakeCaseKeys(t, decoded, "assetAIContext")
	consumers, _ := decoded["consumers"].([]any)
	if len(consumers) == 0 {
		t.Fatal("orders 必须有 AI 消费者")
	}
	consumer, _ := consumers[0].(map[string]any)
	requireJSONKeys(t, consumer, "assetAIContext.consumers[0]",
		"assetId", "name", "kind", "version", "owner", "status", "purpose", "callCount",
		"sampleState", "totalTokens", "exposureRisk", "policyCoverage", "sensitiveColumnCount",
		"lowConfidenceCount", "traceState", "governanceFlags", "evidence",
	)
	summary, _ := decoded["exposure"].(map[string]any)
	requireJSONKeys(t, summary, "assetAIContext.exposure",
		"consumerCount", "sensitiveConsumerCount", "attentionCount", "maxRisk",
		"riskCounts", "coverageCounts", "sensitiveColumns", "lowConfidenceCount",
		"totalTokens", "note", "evidence",
	)
}

func TestAIAssetsStayOutOfRealtimeSnapshot(t *testing.T) {
	payload, err := json.Marshal(NewState().Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, leaked := range []string{
		`"aiAssets"`, `"exposureRisk"`, `"policyCoverage"`, `"governanceFlags"`,
		`"latencyP50Ms"`, `"estimatedCostCny"`, `"semanticViews"`, `"featureSources"`,
		`"traceState"`, `"sensitiveAccessCount7d"`, `"callSampleState"`,
	} {
		if strings.Contains(text, leaked) {
			t.Fatalf("2 秒 SSE 快照不应携带 AI 治理字段 %s", leaked)
		}
	}
}

// 保证测试不依赖时间漂移：演示 Trace 节点只使用相对偏移。
func TestAITraceTimesAreRelativeToStartup(t *testing.T) {
	state := aiAssetsForTest(t)
	detail := aiAssetForTest(t, state, "model-churn-propensity")
	first := detail.Trace.Nodes[0].StartedAt
	if first.After(time.Now().Add(time.Minute)) {
		t.Errorf("执行节点时间不能晚于当前时钟：%v", first)
	}
	if int64(len(detail.Trace.Nodes)) < 3 {
		t.Errorf("执行 Trace 至少应包含工具调用、数据读取、模型调用与返回中的多个节点：%d", len(detail.Trace.Nodes))
	}
}
