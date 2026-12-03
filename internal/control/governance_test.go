package control

import (
	"encoding/json"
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

func governanceSnapshotForTest(t *testing.T, state *State, query GovernanceQuery) GovernanceSnapshot {
	t.Helper()
	record := state.GovernanceSnapshot(query)
	if record.State != DataStateCollected || record.Value == nil {
		t.Fatalf("治理快照必须是 collected：%+v", record)
	}
	if len(record.Value.Groups) == 0 {
		t.Fatalf("治理快照必须包含分组：%+v", record)
	}
	return *record.Value
}

func governanceDefaultQuery() GovernanceQuery {
	return GovernanceQuery{Window: DefaultGovernanceWindow}
}

func governanceAllMetrics(t *testing.T, snapshot GovernanceSnapshot) []GovernanceMetric {
	t.Helper()
	metrics := make([]GovernanceMetric, 0, 48)
	for _, group := range snapshot.Groups {
		metrics = append(metrics, group.Metrics...)
	}
	return metrics
}

func governanceMetricByID(t *testing.T, snapshot GovernanceSnapshot, id string) GovernanceMetric {
	t.Helper()
	for _, group := range snapshot.Groups {
		for _, metric := range group.Metrics {
			if metric.ID == id {
				return metric
			}
		}
	}
	t.Fatalf("治理快照缺少指标 %q", id)
	return GovernanceMetric{}
}

func governanceAssertCamelCaseKeys(t *testing.T, label string, value any) {
	t.Helper()
	payload, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("%s JSON 序列化失败：%v", label, err)
	}
	var decoded any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("%s JSON 反序列化失败：%v", label, err)
	}
	var walk func(node any, path string)
	walk = func(node any, path string) {
		switch typed := node.(type) {
		case map[string]any:
			for key, child := range typed {
				if strings.Contains(key, "_") {
					t.Errorf("%s 的键 %s 必须是 camelCase，不能包含下划线", path, key)
				}
				walk(child, path+"."+key)
			}
		case []any:
			for index, child := range typed {
				walk(child, fmt.Sprintf("%s[%d]", path, index))
			}
		}
	}
	walk(decoded, label)
}

func governanceGetJSON(t *testing.T, server *httptest.Server, path string, target any) (int, []byte) {
	t.Helper()
	response, err := http.Get(server.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	payload := make([]byte, 0, 4096)
	buffer := make([]byte, 4096)
	for {
		n, readErr := response.Body.Read(buffer)
		payload = append(payload, buffer[:n]...)
		if readErr != nil {
			break
		}
	}
	if target != nil {
		if err := json.Unmarshal(payload, target); err != nil {
			t.Fatalf("解析 %s 响应失败：%v\n%s", path, err, string(payload))
		}
	}
	return response.StatusCode, payload
}

func governanceNearlyEqual(left, right, tolerance float64) bool {
	diff := left - right
	if diff < 0 {
		diff = -diff
	}
	return diff <= tolerance
}

// ---------------------------------------------------------------------------
// 分组完整性、指标契约与筛选能力矩阵
// ---------------------------------------------------------------------------

func TestGovernanceSnapshotCoversNineGroupsAndRequiredMetrics(t *testing.T) {
	state := NewState()
	snapshot := governanceSnapshotForTest(t, state, governanceDefaultQuery())

	expectedGroups := []struct {
		id      string
		metrics []string
	}{
		{"products", []string{"products.core", "products.certified", "products.owner", "usage.risk-assets", "usage.deprecation-pending"}},
		{"quality", []string{"quality.rule-coverage", "quality.failed-rules", "quality.incidents"}},
		{"access", []string{"access.sensitive-coverage", "access.policy-coverage", "access.denied"}},
		{"lineage", []string{"lineage.coverage", "lineage.no-downstream", "lineage.pending-changes"}},
		{"operations", []string{"runs.failed", "queries.slow", "slo.violations", "incidents.unacked"}},
		{"storage", []string{"storage.small-files", "storage.stale-stats", "storage.retention-risk", "storage.reclaimable"}},
		{"costs", []string{"costs.actual-billing", "costs.estimate", "costs.forecast", "costs.budget", "costs.anomalies"}},
		{"delivery", []string{"deployments.recent", "deployments.applied-unverified", "deployments.drift", "recovery.objectives", "recovery.replication", "recovery.immutability", "recovery.failover", "recovery.last-drill"}},
		{"semantic-ai", []string{"semantics.certification", "semantics.fan-out", "semantics.verification", "semantics.conflicts", "ai.sensitive-exposure", "ai.policy-not-collected", "ai.tokens", "ai.estimated-cost"}},
	}
	if len(snapshot.Groups) != len(expectedGroups) {
		t.Fatalf("治理快照必须包含 %d 个分组，得到 %d", len(expectedGroups), len(snapshot.Groups))
	}
	for index, expected := range expectedGroups {
		group := snapshot.Groups[index]
		if group.ID != expected.id {
			t.Errorf("第 %d 个分组应为 %q，得到 %q", index+1, expected.id, group.ID)
		}
		if strings.TrimSpace(group.Label) == "" || strings.TrimSpace(group.Description) == "" {
			t.Errorf("分组 %s 必须有标签与说明", group.ID)
		}
		if len(group.Metrics) < len(expected.metrics) {
			t.Errorf("分组 %s 至少需要 %d 项指标，得到 %d", group.ID, len(expected.metrics), len(group.Metrics))
		}
		seen := map[string]bool{}
		for _, metric := range group.Metrics {
			if seen[metric.ID] {
				t.Errorf("分组 %s 存在重复指标 %s", group.ID, metric.ID)
			}
			seen[metric.ID] = true
		}
		for _, id := range expected.metrics {
			if !seen[id] {
				t.Errorf("分组 %s 缺少指标 %s", group.ID, id)
			}
		}
	}

	seenIDs := map[string]bool{}
	for _, metric := range governanceAllMetrics(t, snapshot) {
		if seenIDs[metric.ID] {
			t.Errorf("治理快照存在跨分组重复指标 %s", metric.ID)
		}
		seenIDs[metric.ID] = true
		if strings.TrimSpace(metric.Label) == "" {
			t.Errorf("指标 %s 缺少标签", metric.ID)
		}
		if strings.TrimSpace(metric.Unit) == "" {
			t.Errorf("指标 %s 缺少单位", metric.ID)
		}
		if !metric.State.Valid() {
			t.Errorf("指标 %s 的状态非法：%q", metric.ID, metric.State)
		}
		if !metric.Evidence.Valid() {
			t.Errorf("指标 %s 的证据非法：%+v", metric.ID, metric.Evidence)
		}
		if strings.TrimSpace(metric.Source) == "" {
			t.Errorf("指标 %s 必须写出来源域与接口", metric.ID)
		}
		if metric.Contributors == nil || metric.AppliedFilters == nil {
			t.Errorf("指标 %s 的 contributors / appliedFilters 必须是数组而不是 null", metric.ID)
		}
		if !metric.State.HasValue() && metric.Value != nil {
			t.Errorf("指标 %s 在 %s 状态下不能有数值（不能把未采集 / 空集合显示为 0）", metric.ID, metric.State)
		}
		if metric.State == GovernanceStateInsufficientSamples && strings.TrimSpace(metric.Reason) == "" {
			t.Errorf("指标 %s 样本不足时必须写明原因", metric.ID)
		}
		if !metric.FilterApplied {
			if strings.TrimSpace(metric.FilterNote) == "" {
				t.Errorf("指标 %s 标注 filterApplied=false 时必须给出原因", metric.ID)
			}
		} else if metric.FilterNote != "" {
			t.Errorf("指标 %s 已应用全部筛选时不应带 filterNote：%q", metric.ID, metric.FilterNote)
		}
		if _, ok := governanceSupportByMetricID[metric.ID]; !ok {
			t.Errorf("指标 %s 缺少筛选能力矩阵条目", metric.ID)
		}
		if metric.Numerator != nil && metric.State == GovernanceStateCollected && metric.Denominator != nil && *metric.Denominator > 0 {
			if !governanceNearlyEqual(*metric.Value, *metric.Numerator / *metric.Denominator, 0.0001) {
				t.Errorf("指标 %s 的 value 与 numerator/denominator 不一致", metric.ID)
			}
		}
	}

	if len(snapshot.Filters.Requested) != 0 {
		t.Errorf("没有显式筛选时 requested 必须为空：%+v", snapshot.Filters.Requested)
	}
	if snapshot.Filters.Window != string(DefaultGovernanceWindow) {
		t.Errorf("默认窗口应为 %s，得到 %s", DefaultGovernanceWindow, snapshot.Filters.Window)
	}
	if !strings.Contains(snapshot.Filters.Summary, "最近 24 小时") {
		t.Errorf("筛选摘要必须包含窗口标签：%q", snapshot.Filters.Summary)
	}
	if len(snapshot.Notes) == 0 {
		t.Error("治理快照必须包含口径提示")
	}
}

// ---------------------------------------------------------------------------
// 与来源域口径一致（抽样比对）
// ---------------------------------------------------------------------------

func TestGovernanceMetricsMatchSourceDomains(t *testing.T) {
	state := NewState()
	snapshot := governanceSnapshotForTest(t, state, governanceDefaultQuery())

	// 质量：直接与质量域覆盖率比对。
	coverage := state.QualityCoverageSnapshot()
	ruleCoverage := governanceMetricByID(t, snapshot, "quality.rule-coverage")
	if !governanceNearlyEqual(*ruleCoverage.Value, coverage.RuleCoverageRatio, 0.000001) {
		t.Errorf("质量覆盖率与质量域不一致：%v vs %v", *ruleCoverage.Value, coverage.RuleCoverageRatio)
	}
	if ruleCoverage.Numerator == nil || *ruleCoverage.Numerator != float64(coverage.TablesWithRules) {
		t.Errorf("质量覆盖率分子应等于有规则表数 %d：%v", coverage.TablesWithRules, ruleCoverage.Numerator)
	}
	if ruleCoverage.Denominator == nil || *ruleCoverage.Denominator != float64(coverage.CoreTableTotal) {
		t.Errorf("质量覆盖率分母应等于核心表数 %d：%v", coverage.CoreTableTotal, ruleCoverage.Denominator)
	}
	if failed := governanceMetricByID(t, snapshot, "quality.failed-rules"); *failed.Value != float64(coverage.FailedRuleCount) {
		t.Errorf("失败规则数与质量域不一致：%v vs %d", *failed.Value, coverage.FailedRuleCount)
	}
	if incidents := governanceMetricByID(t, snapshot, "quality.incidents"); *incidents.Value != float64(coverage.OpenIncidentCount) {
		t.Errorf("质量事故数与质量域不一致：%v vs %d", *incidents.Value, coverage.OpenIncidentCount)
	}

	// 数据产品：直接由演示目录聚合。
	seenProducts := map[string]DataProduct{}
	for _, asset := range state.Snapshot().Assets {
		profile, ok := state.AssetProfileByID(asset.ID)
		if !ok {
			continue
		}
		seenProducts[profile.DataProduct.ID] = profile.DataProduct
	}
	certified, ownerComplete := 0, 0
	for _, product := range seenProducts {
		if product.Certification == CertificationCertified {
			certified++
		}
		if strings.TrimSpace(product.Owner) != "" {
			ownerComplete++
		}
	}
	if core := governanceMetricByID(t, snapshot, "products.core"); *core.Value != float64(len(seenProducts)) {
		t.Errorf("数据产品数量与目录不一致：%v vs %d", *core.Value, len(seenProducts))
	}
	if cert := governanceMetricByID(t, snapshot, "products.certified"); !governanceNearlyEqual(*cert.Value, float64(certified)/float64(len(seenProducts)), 0.000001) {
		t.Errorf("认证覆盖率与目录不一致：%v", *cert.Value)
	}
	if owner := governanceMetricByID(t, snapshot, "products.owner"); !governanceNearlyEqual(*owner.Value, float64(ownerComplete)/float64(len(seenProducts)), 0.000001) {
		t.Errorf("Owner 完整率与目录不一致：%v", *owner.Value)
	}

	// 存储：小文件热点阈值与快照域字段一致。
	smallFiles := 0
	for _, asset := range state.Snapshot().Assets {
		detail, err := state.AssetSnapshots(asset.ID, MinSnapshotsLimit)
		if err != nil || !detail.FileHealth.Available() {
			continue
		}
		files := detail.FileHealth.Value
		if files.SmallFileRatioWarnThreshold > 0 && files.SmallFileRatio > files.SmallFileRatioWarnThreshold {
			smallFiles++
		}
	}
	if metric := governanceMetricByID(t, snapshot, "storage.small-files"); *metric.Value != float64(smallFiles) {
		t.Errorf("小文件热点数与快照域不一致：%v vs %d", *metric.Value, smallFiles)
	}

	// 事故：未 Ack 数与事故域一致。
	unacked := 0
	for _, incident := range state.IncidentSummaries() {
		if incident.Ack.Acknowledged || incident.Status == IncidentStatusResolved {
			continue
		}
		unacked++
	}
	if metric := governanceMetricByID(t, snapshot, "incidents.unacked"); *metric.Value != float64(unacked) {
		t.Errorf("未 Ack 事故数与事故域不一致：%v vs %d", *metric.Value, unacked)
	}

	// AI Token：与 AI 资产注册表一致。
	aiAssets, err := state.AIAssets(AIAssetFilter{})
	if err != nil {
		t.Fatal(err)
	}
	tokens := int64(0)
	for _, asset := range aiAssets.Items {
		if asset.TotalTokens != nil {
			tokens += *asset.TotalTokens
		}
	}
	if metric := governanceMetricByID(t, snapshot, "ai.tokens"); *metric.Value != float64(tokens) {
		t.Errorf("Token 合计与 AI 资产注册表不一致：%v vs %d", *metric.Value, tokens)
	}
}

// ---------------------------------------------------------------------------
// 筛选生效与 filterApplied 语义
// ---------------------------------------------------------------------------

func TestGovernanceDomainFilterAppliesToAssetDomainsAndCosts(t *testing.T) {
	state := NewState()
	query, err := ParseGovernanceQuery("", "财务数据域", "", "7d")
	if err != nil {
		t.Fatal(err)
	}
	if err := state.ValidateGovernanceQuery(query); err != nil {
		t.Fatalf("财务数据域必须是合法筛选项：%v", err)
	}
	filtered := governanceSnapshotForTest(t, state, query)

	products := governanceMetricByID(t, filtered, "products.core")
	if products.Value == nil || *products.Value != 1 {
		t.Errorf("财务数据域应命中 1 个数据产品，得到 %v", products.Value)
	}
	if products.FilterApplied {
		t.Errorf("显式 window 超出数据产品支持范围时必须标注 filterApplied=false：%+v", products)
	}
	if len(products.AppliedFilters) != 1 || products.AppliedFilters[0] != "domain" {
		t.Errorf("数据产品的 appliedFilters 应只包含 domain：%+v", products.AppliedFilters)
	}
	if !strings.Contains(products.FilterNote, "时间窗口") {
		t.Errorf("数据产品的 filterNote 必须说明时间窗口未应用：%q", products.FilterNote)
	}
	coverage := governanceMetricByID(t, filtered, "quality.rule-coverage")
	if coverage.Denominator == nil || *coverage.Denominator != 1 {
		t.Errorf("财务数据域的质量覆盖率分母应为 1，得到 %v", coverage.Denominator)
	}
	if coverage.FilterApplied {
		t.Errorf("显式 window 超出质量域支持范围时必须标注 filterApplied=false：%+v", coverage)
	}
	if !strings.Contains(coverage.FilterNote, "时间窗口") {
		t.Errorf("质量指标的 filterNote 必须说明时间窗口未应用：%q", coverage.FilterNote)
	}
	// 不带 window 的查询：质量指标应完全应用数据域筛选。
	domainOnly, _ := ParseGovernanceQuery("", "财务数据域", "", "")
	domainSnapshot := governanceSnapshotForTest(t, state, domainOnly)
	if metric := governanceMetricByID(t, domainSnapshot, "quality.rule-coverage"); !metric.FilterApplied || metric.FilterNote != "" {
		t.Errorf("仅按数据域筛选时质量指标必须 filterApplied=true：%+v", metric)
	}

	costFiltered := governanceMetricByID(t, filtered, "costs.estimate")
	unfiltered7d, _ := ParseGovernanceQuery("", "", "", "7d")
	unfilteredSnapshot := governanceSnapshotForTest(t, state, unfiltered7d)
	costUnfiltered := governanceMetricByID(t, unfilteredSnapshot, "costs.estimate")
	if !costFiltered.FilterApplied {
		t.Errorf("成本指标必须完整应用环境 / 数据域 / Owner / 窗口筛选：%+v", costFiltered)
	}
	if costFiltered.Value == nil || costUnfiltered.Value == nil {
		t.Fatalf("成本估算应有数值：%v / %v", costFiltered.Value, costUnfiltered.Value)
	}
	if *costFiltered.Value >= *costUnfiltered.Value {
		t.Errorf("财务数据域筛选后的成本估算应小于全域：%v vs %v", *costFiltered.Value, *costUnfiltered.Value)
	}
}

func TestGovernanceOwnerFilterIsExplicitlyPartial(t *testing.T) {
	state := NewState()
	query, err := ParseGovernanceQuery("", "", "陈静", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := state.ValidateGovernanceQuery(query); err != nil {
		t.Fatalf("成本归集 Owner 必须是合法筛选项：%v", err)
	}
	snapshot := governanceSnapshotForTest(t, state, query)

	products := governanceMetricByID(t, snapshot, "products.core")
	if products.State != GovernanceStateEmpty || products.Value != nil {
		t.Errorf("陈静不是数据产品 Owner：数据产品应为空集合且 value=null，得到 %+v", products)
	}
	if !products.FilterApplied {
		t.Errorf("数据产品支持 Owner 筛选，空集合也应是 filterApplied=true：%+v", products)
	}
	quality := governanceMetricByID(t, snapshot, "quality.rule-coverage")
	if quality.FilterApplied {
		t.Errorf("质量域没有责任人字段，必须标注 filterApplied=false：%+v", quality)
	}
	if !strings.Contains(quality.FilterNote, "Owner") {
		t.Errorf("质量指标的 filterNote 必须说明 Owner 未应用：%q", quality.FilterNote)
	}
	cost := governanceMetricByID(t, snapshot, "costs.estimate")
	if !cost.FilterApplied {
		t.Errorf("成本指标必须支持 Owner 筛选：%+v", cost)
	}
	if cost.Value == nil || *cost.Value <= 0 {
		t.Errorf("陈静在成本归集中有记录，估算值必须大于 0：%v", cost.Value)
	}

	// 数据产品 Owner：筛选应命中 1 个产品。
	productQuery, _ := ParseGovernanceQuery("", "", "李明（交易数据域负责人）", "")
	productSnapshot := governanceSnapshotForTest(t, state, productQuery)
	if metric := governanceMetricByID(t, productSnapshot, "products.core"); metric.Value == nil || *metric.Value != 1 {
		t.Errorf("数据产品 Owner 应命中 1 个数据产品：%v", metric.Value)
	}
	if metric := governanceMetricByID(t, productSnapshot, "quality.rule-coverage"); metric.FilterApplied {
		t.Errorf("质量域仍必须标注 Owner 筛选未应用：%+v", metric)
	}
}

func TestGovernanceEnvironmentFilterOnlyAppliesToEnvironmentAwareDomains(t *testing.T) {
	state := NewState()
	query, err := ParseGovernanceQuery("staging", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := state.ValidateGovernanceQuery(query); err != nil {
		t.Fatalf("staging 必须是成本归集的合法环境值：%v", err)
	}
	snapshot := governanceSnapshotForTest(t, state, query)

	cost := governanceMetricByID(t, snapshot, "costs.estimate")
	if !cost.FilterApplied || cost.Value == nil || *cost.Value <= 0 {
		t.Errorf("staging 环境成本必须有值且 filterApplied=true：%+v", cost)
	}
	product := governanceMetricByID(t, snapshot, "products.core")
	if product.State != GovernanceStateEmpty {
		t.Errorf("数据产品环境都是 production，staging 筛选应为空集合：%+v", product)
	}
	quality := governanceMetricByID(t, snapshot, "quality.rule-coverage")
	if quality.FilterApplied || !strings.Contains(quality.FilterNote, "环境") {
		t.Errorf("质量域没有环境字段，必须标注环境筛选未应用：%+v", quality)
	}
}

// ---------------------------------------------------------------------------
// 未采集传播、空集合与无数据不返回 0
// ---------------------------------------------------------------------------

func TestGovernanceNotCollectedPropagatesInsteadOfZero(t *testing.T) {
	state := NewState()

	// 供应链域只有外部目录表 inventory：敏感分类未采集。
	supply, _ := ParseGovernanceQuery("", "供应链域", "", "")
	supplySnapshot := governanceSnapshotForTest(t, state, supply)
	sensitive := governanceMetricByID(t, supplySnapshot, "access.sensitive-coverage")
	if sensitive.State != GovernanceStateNotCollected || sensitive.Value != nil {
		t.Errorf("inventory 的敏感分类未采集时不能返回 0：%+v", sensitive)
	}
	if !strings.Contains(sensitive.Reason, "未采集") && !strings.Contains(sensitive.Reason, "没有") {
		t.Errorf("未采集指标必须写明原因：%q", sensitive.Reason)
	}

	// 客户域只有视图资产 customer_360：没有物理文件布局。
	customer, _ := ParseGovernanceQuery("", "客户数据域", "", "")
	customerSnapshot := governanceSnapshotForTest(t, state, customer)
	for _, id := range []string{"storage.small-files", "storage.reclaimable"} {
		metric := governanceMetricByID(t, customerSnapshot, id)
		if metric.State != GovernanceStateNotCollected || metric.Value != nil {
			t.Errorf("视图资产没有物理布局时 %s 必须是 not-collected 且 value=null：%+v", id, metric)
		}
	}

	for _, metric := range governanceAllMetrics(t, customerSnapshot) {
		if !metric.State.HasValue() && metric.Value != nil {
			t.Errorf("指标 %s 在 %s 状态下不能带 value", metric.ID, metric.State)
		}
	}
}

func TestGovernanceEmptyFilterResultsAreNullNotZero(t *testing.T) {
	state := NewState()
	// 张伟只出现在成本归集 Owner，不存在数据产品 Owner。
	query, _ := ParseGovernanceQuery("", "", "张伟", "")
	snapshot := governanceSnapshotForTest(t, state, query)
	for _, id := range []string{"products.core", "products.certified", "products.owner"} {
		metric := governanceMetricByID(t, snapshot, id)
		if metric.State != GovernanceStateEmpty || metric.Value != nil {
			t.Errorf("无匹配数据产品时 %s 必须是 empty 且 value=null：%+v", id, metric)
		}
	}

	// 财务数据域最近 24 小时没有实际账单记录（账单延迟 72 小时）。
	recent, _ := ParseGovernanceQuery("", "财务数据域", "", "24h")
	recentSnapshot := governanceSnapshotForTest(t, state, recent)
	actual := governanceMetricByID(t, recentSnapshot, "costs.actual-billing")
	if actual.State != GovernanceStateEmpty || actual.Value != nil {
		t.Errorf("窗口内没有实际账单记录时必须是 empty 且 value=null：%+v", actual)
	}
	if !strings.Contains(actual.Reason, "空集合") && !strings.Contains(actual.Reason, "没有") {
		t.Errorf("空集合必须说明原因：%q", actual.Reason)
	}
}

// ---------------------------------------------------------------------------
// 窗口与成本口径
// ---------------------------------------------------------------------------

func TestGovernanceWindowChangesTimeBoundMetrics(t *testing.T) {
	state := NewState()
	snapshot24h := governanceSnapshotForTest(t, state, GovernanceQuery{Window: GovernanceWindow24h, WindowRequested: true})
	snapshot30d := governanceSnapshotForTest(t, state, GovernanceQuery{Window: GovernanceWindow30d, WindowRequested: true})

	estimate24h := governanceMetricByID(t, snapshot24h, "costs.estimate")
	estimate30d := governanceMetricByID(t, snapshot30d, "costs.estimate")
	if estimate24h.Value == nil || estimate30d.Value == nil {
		t.Fatalf("成本估算必须有值：%v / %v", estimate24h.Value, estimate30d.Value)
	}
	if *estimate24h.Value >= *estimate30d.Value {
		t.Errorf("24h 估算应小于 30d 估算：%v vs %v", *estimate24h.Value, *estimate30d.Value)
	}
	actual30d := governanceMetricByID(t, snapshot30d, "costs.actual-billing")
	if actual30d.Value == nil || *actual30d.Value <= 0 {
		t.Errorf("30 天窗口应有实际账单记录：%+v", actual30d)
	}
	if estimate24h.FilterApplied == false || actual30d.FilterApplied == false {
		t.Errorf("成本指标必须完整应用窗口筛选：%+v / %+v", estimate24h, actual30d)
	}

	actual24h := governanceMetricByID(t, snapshot24h, "costs.actual-billing")
	if actual24h.State != GovernanceStateEmpty {
		t.Errorf("24h 窗口内因账单延迟没有实际账单记录，应为 empty：%+v", actual24h)
	}
}

// ---------------------------------------------------------------------------
// HTTP 契约、非法参数与 SSE 隔离
// ---------------------------------------------------------------------------

func TestGovernanceHTTPContractAndParameterValidation(t *testing.T) {
	state := NewState()
	server := httptest.NewServer(NewHandler(state, ""))
	defer server.Close()

	status, payload := governanceGetJSON(t, server, "/api/v1/governance", nil)
	if status != http.StatusOK {
		t.Fatalf("GET /api/v1/governance 应返回 200，得到 %d：%s", status, string(payload))
	}
	var record Record[GovernanceSnapshot]
	if err := json.Unmarshal(payload, &record); err != nil {
		t.Fatal(err)
	}
	if record.State != DataStateCollected || record.Value == nil {
		t.Fatalf("治理快照必须是 collected：%+v", record)
	}
	if len(record.Value.Groups) != 9 {
		t.Errorf("HTTP 载荷必须包含 9 个分组，得到 %d", len(record.Value.Groups))
	}
	text := string(payload)
	for _, expected := range []string{`"generatedAt"`, `"filterApplied"`, `"appliedFilters"`, `"drilldown"`, `"contributors"`, `"windowLabel"`} {
		if !strings.Contains(text, expected) {
			t.Errorf("治理载荷缺少 camelCase 字段 %s", expected)
		}
	}
	governanceAssertCamelCaseKeys(t, "governanceSnapshot", record)

	for _, path := range []string{
		"/api/v1/governance?window=1h",
		"/api/v1/governance?environment=nope",
		"/api/v1/governance?domain=nope",
		"/api/v1/governance?owner=nope",
	} {
		status, body := governanceGetJSON(t, server, path, nil)
		if status != http.StatusBadRequest {
			t.Errorf("%s 应返回 400，得到 %d：%s", path, status, string(body))
		}
	}

	status, filtersPayload := governanceGetJSON(t, server, "/api/v1/governance/filters", nil)
	if status != http.StatusOK {
		t.Fatalf("GET /api/v1/governance/filters 应返回 200，得到 %d", status)
	}
	var filtersRecord Record[GovernanceFilterOptions]
	if err := json.Unmarshal(filtersPayload, &filtersRecord); err != nil {
		t.Fatal(err)
	}
	if filtersRecord.State != DataStateCollected || filtersRecord.Value == nil {
		t.Fatalf("筛选项必须是 collected：%+v", filtersRecord)
	}
	options := filtersRecord.Value
	if len(options.Domains) != 5 {
		t.Errorf("演示目录应有 5 个数据域选项，得到 %d", len(options.Domains))
	}
	if len(options.Windows) != 3 || options.DefaultWindow != "24h" {
		t.Errorf("窗口选项必须是 24h / 7d / 30d 且默认 24h：%+v", options)
	}
	if !governanceContainsOption(options.Environments, "prod") || !governanceContainsOption(options.Environments, "staging") || !governanceContainsOption(options.Environments, "production") {
		t.Errorf("环境选项必须来自数据产品与成本归集的真实聚合：%+v", options.Environments)
	}
	if !governanceContainsOption(options.Owners, "陈静") || !governanceContainsOption(options.Owners, "李明（交易数据域负责人）") {
		t.Errorf("Owner 选项必须来自成本归集与数据产品的真实聚合：%+v", options.Owners)
	}
	for _, option := range options.Domains {
		if option.Count <= 0 || len(option.Sources) == 0 {
			t.Errorf("筛选项必须带真实计数与来源：%+v", option)
		}
	}
	governanceAssertCamelCaseKeys(t, "governanceFilters", filtersRecord)

	// 合法筛选组合。
	status, body := governanceGetJSON(t, server, "/api/v1/governance?domain=%E8%B4%A2%E5%8A%A1%E6%95%B0%E6%8D%AE%E5%9F%9F&window=7d", nil)
	if status != http.StatusOK {
		t.Errorf("合法筛选应返回 200，得到 %d：%s", status, string(body))
	}
}

func governanceContainsOption(options []GovernanceFilterOption, value string) bool {
	for _, option := range options {
		if option.Value == value {
			return true
		}
	}
	return false
}

func TestGovernanceDoesNotLeakIntoSSESnapshot(t *testing.T) {
	payload, err := json.Marshal(NewState().Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, leaked := range []string{`"governance"`, `"filterApplied"`, `"appliedFilters"`, `"drilldown"`, `"semantic-ai"`} {
		if strings.Contains(text, leaked) {
			t.Errorf("2 秒 SSE 快照不应携带治理域字段 %s：%s", leaked, text)
		}
	}
}

// ---------------------------------------------------------------------------
// 下钻矩阵
// ---------------------------------------------------------------------------

func TestGovernanceDrilldownUsesRealPageParameters(t *testing.T) {
	state := NewState()
	query, _ := ParseGovernanceQuery("", "", "", "7d")
	snapshot := governanceSnapshotForTest(t, state, query)
	allowed := map[string]map[string]bool{
		governancePageAssets:         {"asset": true, "atab": true},
		governancePagePipelines:      {"pipeline": true, "ptab": true},
		governancePageObservability:  {"qtab": true},
		governancePageInfrastructure: {"itab": true},
	}
	for _, metric := range governanceAllMetrics(t, snapshot) {
		drilldown := metric.Drilldown
		if strings.TrimSpace(drilldown.Label) == "" {
			t.Errorf("指标 %s 的下钻必须有可读标签", metric.ID)
		}
		keys, ok := allowed[drilldown.Page]
		if !ok {
			t.Errorf("指标 %s 的下钻页面 %q 不在既有主导航内", metric.ID, drilldown.Page)
			continue
		}
		for _, param := range drilldown.Params {
			if !keys[param.Key] {
				t.Errorf("指标 %s 在页面 %s 使用了未知参数 %q", metric.ID, drilldown.Page, param.Key)
			}
			if strings.TrimSpace(param.Value) == "" {
				t.Errorf("指标 %s 的下钻参数 %q 不能为空", metric.ID, param.Key)
			}
		}
	}

	cost := governanceMetricByID(t, snapshot, "costs.estimate")
	if cost.Drilldown.Page != governancePageInfrastructure || !governanceHasParam(cost.Drilldown, "itab", "costs") {
		t.Errorf("成本指标必须下钻到计算与存储 · 成本与预算：%+v", cost.Drilldown)
	}
	runs := governanceMetricByID(t, snapshot, "runs.failed")
	if runs.Drilldown.Page != governancePagePipelines || !governanceHasParam(runs.Drilldown, "ptab", "runs") {
		t.Errorf("失败 Run 必须下钻到数据链路 · 运行历史：%+v", runs.Drilldown)
	}
	slo := governanceMetricByID(t, snapshot, "slo.violations")
	if slo.Drilldown.Page != governancePageObservability || !governanceHasParam(slo.Drilldown, "qtab", "incidents") {
		t.Errorf("SLO 违约必须下钻到运维观测 · 事故与 SLO：%+v", slo.Drilldown)
	}
	storage := governanceMetricByID(t, snapshot, "storage.small-files")
	if storage.Drilldown.Page != governancePageAssets || !governanceHasParam(storage.Drilldown, "atab", "snapshots") {
		t.Errorf("存储指标必须下钻到资产快照与维护页签：%+v", storage.Drilldown)
	}
}

func governanceHasParam(drilldown GovernanceDrilldown, key, value string) bool {
	for _, param := range drilldown.Params {
		if param.Key == key && param.Value == value {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// 查询解析
// ---------------------------------------------------------------------------

func TestParseGovernanceQuery(t *testing.T) {
	query, err := ParseGovernanceQuery(" prod ", " 财务数据域 ", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if query.Environment != "prod" || query.Domain != "财务数据域" || query.Owner != "" {
		t.Errorf("筛选值必须 trim 后保存：%+v", query)
	}
	if query.Window != DefaultGovernanceWindow || query.WindowRequested {
		t.Errorf("空 window 应使用默认 24h 且不算显式请求：%+v", query)
	}
	explicit, err := ParseGovernanceQuery("", "", "", "30d")
	if err != nil {
		t.Fatal(err)
	}
	if explicit.Window != GovernanceWindow30d || !explicit.WindowRequested {
		t.Errorf("显式 window 必须保留：%+v", explicit)
	}
	if _, err := ParseGovernanceQuery("", "", "", "90d"); err == nil {
		t.Error("未知 window 必须返回错误")
	}
	if _, err := ParseGovernanceQuery("a\nb", "", "", ""); err == nil {
		t.Error("包含换行的筛选值必须返回错误")
	}
	if _, err := ParseGovernanceQuery(strings.Repeat("a", 201), "", "", ""); err == nil {
		t.Error("超长筛选值必须返回错误")
	}
}

// 保证测试里用到的窗口时长与标签稳定。
func TestGovernanceWindowMetadata(t *testing.T) {
	if GovernanceWindow24h.Duration() != 24*time.Hour {
		t.Error("24h 窗口时长应为 24 小时")
	}
	if GovernanceWindow7d.Duration() != 7*24*time.Hour {
		t.Error("7d 窗口时长应为 7 天")
	}
	if GovernanceWindow30d.Duration() != 30*24*time.Hour {
		t.Error("30d 窗口时长应为 30 天")
	}
	for _, window := range GovernanceWindows() {
		if strings.TrimSpace(window.Label()) == "" {
			t.Errorf("窗口 %s 缺少标签", window)
		}
	}
}
