package control

import (
	"encoding/json"
	"fmt"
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

func recoveryOverviewForTest(t *testing.T, state *State) RecoveryOverview {
	t.Helper()
	record := state.RecoveryOverview()
	if record.State != DataStateCollected || record.Value == nil {
		t.Fatalf("恢复概览必须是 collected 且带 value：%+v", record)
	}
	return *record.Value
}

func recoveryDrillsForTest(t *testing.T, state *State) []RecoveryDrill {
	t.Helper()
	collection, err := state.RecoveryDrills(MaxRecoveryDrillLimit)
	if err != nil {
		t.Fatalf("读取恢复演练列表失败：%v", err)
	}
	if collection.State != DataStateCollected || len(collection.Items) == 0 {
		t.Fatalf("恢复演练集合必须是 collected 且非空：%+v", collection)
	}
	return collection.Items
}

func recoveryFindPolicy(t *testing.T, overview RecoveryOverview, id string) BackupPolicy {
	t.Helper()
	if !overview.Backup.Available() {
		t.Fatal("备份区块必须是已采集状态")
	}
	policy, ok := overview.Backup.Value.Policy(id)
	if !ok {
		t.Fatalf("未找到备份策略 %q", id)
	}
	return policy
}

func recoveryFindTarget(t *testing.T, overview RecoveryOverview, id string) ReplicationTarget {
	t.Helper()
	if !overview.Replication.Available() {
		t.Fatal("复制区块必须是已采集状态")
	}
	target, ok := overview.Replication.Value.Target(id)
	if !ok {
		t.Fatalf("未找到复制目标 %q", id)
	}
	return target
}

func recoveryFindObjective(t *testing.T, overview RecoveryOverview, id string) RecoveryObjective {
	t.Helper()
	if !overview.Objectives.Available() {
		t.Fatal("RPO / RTO 区块必须是已采集状态")
	}
	for _, objective := range overview.Objectives.Value.Objectives {
		if objective.ID == id {
			return objective
		}
	}
	t.Fatalf("未找到恢复目标 %q", id)
	return RecoveryObjective{}
}

func recoveryFindImmutability(t *testing.T, overview RecoveryOverview, id string) ImmutabilityState {
	t.Helper()
	if !overview.Immutability.Available() {
		t.Fatal("不可变备份区块必须是已采集状态")
	}
	for _, state := range overview.Immutability.Value.States {
		if state.ID == id {
			return state
		}
	}
	t.Fatalf("未找到不可变备份状态 %q", id)
	return ImmutabilityState{}
}

func recoveryFindFailover(t *testing.T, overview RecoveryOverview, id string) FailoverState {
	t.Helper()
	if !overview.Failover.Available() {
		t.Fatal("Failover 区块必须是已采集状态")
	}
	state, ok := overview.Failover.Value.State(id)
	if !ok {
		t.Fatalf("未找到灾备单元 %q", id)
	}
	return state
}

func recoveryFindDrill(t *testing.T, drills []RecoveryDrill, id string) RecoveryDrill {
	t.Helper()
	for _, drill := range drills {
		if drill.ID == id {
			return drill
		}
	}
	t.Fatalf("未找到恢复演练 %q", id)
	return RecoveryDrill{}
}

func assertDemoRecoveryEvidence(t *testing.T, name string, meta EvidenceMeta) {
	t.Helper()
	if !meta.Valid() || meta.Origin != OriginDemo {
		t.Errorf("%s 必须是合法的 demo 证据：%+v", name, meta)
	}
	if meta.Source != RecoveryDemoSource {
		t.Errorf("%s 的 source 必须是 %q，得到 %q", name, RecoveryDemoSource, meta.Source)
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

// assertDemoRecoveryEvidenceTree 递归校验载荷中的每一个证据对象。
func assertDemoRecoveryEvidenceTree(t *testing.T, label string, value any) int {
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
					t.Errorf("%s.origin = %q，恢复演示域必须是 demo", path, origin)
				}
				if source != RecoveryDemoSource {
					t.Errorf("%s.source = %q，期望 %q", path, source, RecoveryDemoSource)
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

func recoveryGetJSON(t *testing.T, server *httptest.Server, path string, target any) (int, []byte) {
	t.Helper()
	return deploymentGetJSON(t, server, path, target)
}

func recoveryPostJSON(t *testing.T, server *httptest.Server, path, body string) (*http.Response, []byte) {
	t.Helper()
	return deploymentPostJSON(t, server, path, body)
}

// ---------------------------------------------------------------------------
// RPO / RTO 判定
// ---------------------------------------------------------------------------

func TestRecoveryVerdictRules(t *testing.T) {
	cases := []struct {
		name   string
		target *int64
		actual *int64
		want   RecoveryVerdict
	}{
		{"目标与实测都缺失", nil, nil, RecoveryVerdictNotMeasured},
		{"只有目标", recoveryInt64Ptr(900), nil, RecoveryVerdictNotMeasured},
		{"只有实测", nil, recoveryInt64Ptr(300), RecoveryVerdictNotMeasured},
		{"零目标", recoveryInt64Ptr(0), recoveryInt64Ptr(0), RecoveryVerdictNotMeasured},
		{"负实测", recoveryInt64Ptr(900), recoveryInt64Ptr(-1), RecoveryVerdictNotMeasured},
		{"实测 240 / 目标 900 达标", recoveryInt64Ptr(900), recoveryInt64Ptr(240), RecoveryVerdictMet},
		{"实测等于目标 80% 仍达标", recoveryInt64Ptr(900), recoveryInt64Ptr(720), RecoveryVerdictMet},
		{"实测 800 / 目标 900 余量不足", recoveryInt64Ptr(900), recoveryInt64Ptr(800), RecoveryVerdictAtRisk},
		{"实测等于目标 余量不足", recoveryInt64Ptr(900), recoveryInt64Ptr(900), RecoveryVerdictAtRisk},
		{"实测超过目标 违约", recoveryInt64Ptr(900), recoveryInt64Ptr(901), RecoveryVerdictBreached},
	}
	for _, c := range cases {
		if got := RecoveryVerdictFor(c.target, c.actual); got != c.want {
			t.Errorf("%s：RecoveryVerdictFor = %q，期望 %q", c.name, got, c.want)
		}
	}

	if RecoveryVerdictLabel(RecoveryVerdictNotMeasured) != "未测量" {
		t.Errorf("未测量的标签必须写明未测量，得到 %q", RecoveryVerdictLabel(RecoveryVerdictNotMeasured))
	}
	if RecoveryVerdictLabel(RecoveryVerdictNotMeasured) == RecoveryVerdictLabel(RecoveryVerdictMet) {
		t.Error("未测量不能与达标共用标签")
	}
	for _, verdict := range RecoveryVerdicts() {
		if !verdict.Valid() || strings.TrimSpace(RecoveryVerdictLabel(verdict)) == "" {
			t.Errorf("判定 %q 缺少标签或枚举非法", verdict)
		}
	}

	state := NewState()
	overview := recoveryOverviewForTest(t, state)
	if err := overview.Validate(); err != nil {
		t.Fatalf("演示恢复概览必须自洽：%v", err)
	}
	met := recoveryFindObjective(t, overview, "objective-managed-lakehouse")
	if met.RPOVerdict != RecoveryVerdictMet || met.RTOVerdict != RecoveryVerdictMet {
		t.Errorf("托管湖仓目标必须 RPO / RTO 全部达标：%+v", met)
	}
	if met.MeasurementSource != RecoveryMeasurementDrill || strings.TrimSpace(met.MeasurementRefID) == "" {
		t.Errorf("达标目标必须写明实测值来源：%+v", met)
	}

	breached := recoveryFindObjective(t, overview, "objective-external-trade-lake")
	if breached.RPOVerdict != RecoveryVerdictBreached {
		t.Errorf("复制延迟场景的 RPO 必须违约：%+v", breached)
	}

	notMeasured := recoveryFindObjective(t, overview, "objective-customer-analytics")
	if notMeasured.RPOVerdict != RecoveryVerdictMet {
		t.Errorf("客户分析域的 RPO 必须达标：%+v", notMeasured)
	}
	if notMeasured.RTOVerdict != RecoveryVerdictNotMeasured || notMeasured.RTOActualSeconds != nil {
		t.Errorf("客户分析域的 RTO 必须未测量且没有实测值：%+v", notMeasured)
	}
	if !strings.Contains(notMeasured.MeasurementNote, "未测量") {
		t.Errorf("未测量的 RTO 必须写明原因：%q", notMeasured.MeasurementNote)
	}

	// 判定不能由调用方自行声明：实测超目标却写 met 必须被拒绝。
	faked := met
	faked.RPOActualSeconds = recoveryInt64Ptr(9999)
	if err := faked.Validate(); err == nil || !strings.Contains(err.Error(), "RPO 判定") {
		t.Errorf("伪造达标必须被拒绝，得到 %v", err)
	}

	// 未测量时来源必须是 not-measured；有实测值时不能声明 not-measured。
	unmeasured := RecoveryObjective{
		ID: "objective-test", Name: "测试目标", Scope: "测试范围", StorageKind: RecoveryStorageManaged,
		RPOTargetSeconds:  recoveryInt64Ptr(900),
		RTOTargetSeconds:  recoveryInt64Ptr(3600),
		MeasurementSource: RecoveryMeasurementNotMeasured,
		MeasurementNote:   "从未演练。",
		Evidence:          demoRecoveryEvidence("测试"),
	}
	unmeasured.RPOVerdict = RecoveryVerdictFor(unmeasured.RPOTargetSeconds, unmeasured.RPOActualSeconds)
	unmeasured.RTOVerdict = RecoveryVerdictFor(unmeasured.RTOTargetSeconds, unmeasured.RTOActualSeconds)
	if err := unmeasured.Validate(); err != nil {
		t.Errorf("未测量目标本身应该合法：%v", err)
	}
	fakedSource := unmeasured
	fakedSource.MeasurementSource = RecoveryMeasurementDrill
	if err := fakedSource.Validate(); err == nil || !strings.Contains(err.Error(), "来源必须是 not-measured") {
		t.Errorf("没有实测值却声明 drill 来源必须被拒绝，得到 %v", err)
	}
	measuredButUnmeasuredSource := met
	measuredButUnmeasuredSource.MeasurementSource = RecoveryMeasurementNotMeasured
	if err := measuredButUnmeasuredSource.Validate(); err == nil {
		t.Error("有实测值却声明 not-measured 来源必须被拒绝")
	}
}

// ---------------------------------------------------------------------------
// 复制五态
// ---------------------------------------------------------------------------

func TestReplicationStatusFiveStates(t *testing.T) {
	want := []ReplicationStatus{
		ReplicationHealthy,
		ReplicationLagging,
		ReplicationFailed,
		ReplicationNotConfigured,
		ReplicationNotCollected,
	}
	if fmt.Sprint(ReplicationStatuses()) != fmt.Sprint(want) {
		t.Fatalf("复制状态枚举不完整：%v", ReplicationStatuses())
	}
	for _, status := range ReplicationStatuses() {
		if !status.Valid() || strings.TrimSpace(ReplicationStatusLabel(status)) == "" {
			t.Errorf("复制状态 %q 非法或缺少标签", status)
		}
		if status.Configured() == (status == ReplicationNotConfigured || status == ReplicationNotCollected) {
			t.Errorf("复制状态 %q 的 Configured 语义错误", status)
		}
		if status.NeedsAttention() != (status == ReplicationLagging || status == ReplicationFailed) {
			t.Errorf("复制状态 %q 的 NeedsAttention 语义错误", status)
		}
	}
	if ReplicationStatus("unknown").Valid() {
		t.Error("未知复制状态不能被判定为合法")
	}

	state := NewState()
	overview := recoveryOverviewForTest(t, state)

	healthy := recoveryFindTarget(t, overview, "replication-managed-cross-region")
	if healthy.Status != ReplicationHealthy {
		t.Errorf("托管跨区域复制必须是 healthy：%+v", healthy)
	}
	if healthy.LagSeconds == nil || healthy.LastError != "" {
		t.Errorf("healthy 没有延迟或带错误：%+v", healthy)
	}

	lagging := recoveryFindTarget(t, overview, "replication-external-trade-lake")
	if lagging.Status != ReplicationLagging {
		t.Errorf("外部交易域复制必须是 lagging：%+v", lagging)
	}
	if len(lagging.LagSamples) < 2 {
		t.Fatalf("lagging 必须有至少两个采样：%+v", lagging)
	}
	if lagging.LagSamples[len(lagging.LagSamples)-1].LagSeconds <= lagging.LagSamples[0].LagSeconds {
		t.Errorf("lagging 的延迟采样必须持续增长：%+v", lagging.LagSamples)
	}
	if strings.TrimSpace(lagging.LastError) == "" || lagging.LastErrorAt == nil {
		t.Errorf("lagging 场景必须带最近错误：%+v", lagging)
	}

	if target := recoveryFindTarget(t, overview, "replication-customer-not-configured"); target.Status != ReplicationNotConfigured || target.Mode != ReplicationModeNone || target.LagSeconds != nil {
		t.Errorf("未配置复制的目标形态错误：%+v", target)
	}
	if target := recoveryFindTarget(t, overview, "replication-finance-not-collected"); target.Status != ReplicationNotCollected || target.LastSyncAt != nil {
		t.Errorf("未采集复制的目标形态错误：%+v", target)
	}

	// 五态语义的互斥校验。
	brokenHealthy := healthy
	brokenHealthy.LastError = "出现了错误"
	if err := brokenHealthy.Validate(); err == nil {
		t.Error("healthy 同时携带错误必须被拒绝")
	}
	brokenNotConfigured := healthy
	brokenNotConfigured.Status = ReplicationNotConfigured
	brokenNotConfigured.Mode = ReplicationModeNone
	if err := brokenNotConfigured.Validate(); err == nil {
		t.Error("not-configured 携带延迟与最近同步时间必须被拒绝")
	}
	brokenLagging := lagging
	brokenLagging.LagSamples = []ReplicationLagSample{
		{At: time.Now().Add(-2 * time.Minute), LagSeconds: 800},
		{At: time.Now().Add(-time.Minute), LagSeconds: 800},
	}
	brokenLagging.LagSeconds = recoveryInt64Ptr(800)
	if err := brokenLagging.Validate(); err == nil || !strings.Contains(err.Error(), "持续增长") {
		t.Errorf("lagging 但采样没有增长必须被拒绝，得到 %v", err)
	}
	brokenFailed := healthy
	brokenFailed.Status = ReplicationFailed
	brokenFailed.LastError = ""
	if err := brokenFailed.Validate(); err == nil {
		t.Error("failed 没有错误原因必须被拒绝")
	}
	brokenFailed.LastError = "复制任务失败"
	brokenFailed.LastErrorAt = recoveryTime(time.Now(), -time.Hour)
	if err := brokenFailed.Validate(); err != nil {
		t.Errorf("failed 带错误原因与时间应该合法：%v", err)
	}
	brokenNotCollected := healthy
	brokenNotCollected.Status = ReplicationNotCollected
	brokenNotCollected.Mode = ReplicationModeNone
	if err := brokenNotCollected.Validate(); err == nil {
		t.Error("not-collected 携带延迟与同步时间必须被拒绝")
	}
	brokenUnknown := healthy
	brokenUnknown.Status = ReplicationStatus("paused")
	if err := brokenUnknown.Validate(); err == nil {
		t.Error("未知复制状态必须被拒绝")
	}
}

// ---------------------------------------------------------------------------
// 备份覆盖矩阵
// ---------------------------------------------------------------------------

func TestBackupScopeMatrixDistinguishesUnknownAndExcluded(t *testing.T) {
	state := NewState()
	overview := recoveryOverviewForTest(t, state)

	managed := recoveryFindPolicy(t, overview, "backup-managed-lakehouse")
	if managed.IncludedCount != len(RecoveryScopeItems()) || managed.ExcludedCount != 0 || managed.UnknownCount != 0 {
		t.Errorf("托管备份必须覆盖全部类别：%+v", managed)
	}
	if managed.LastSuccessAt == nil || managed.LastSuccessSizeBytes == nil || managed.LastSuccessObjectCount == nil {
		t.Errorf("托管备份必须带最近成功备份与对象规模：%+v", managed)
	}

	external := recoveryFindPolicy(t, overview, "backup-external-trade-lake")
	if external.UnknownCount != 3 {
		t.Errorf("外部备份必须有 3 个未界定类别，得到 %d：%+v", external.UnknownCount, external.Scope)
	}
	if external.ExcludedCount != 3 {
		t.Errorf("外部备份必须有 3 个有意排除类别，得到 %d：%+v", external.ExcludedCount, external.Scope)
	}
	if external.IncludedCount != 1 {
		t.Errorf("外部备份只有 Pipeline 配置纳入，得到 %d：%+v", external.IncludedCount, external.Scope)
	}
	for _, item := range []RecoveryScopeItem{RecoveryScopeDataFiles, RecoveryScopeCatalogMetadata, RecoveryScopeSnapshotManifest} {
		entry, ok := ScopeEntryFor(external.Scope, item)
		if !ok || entry.State != RecoveryCoverageUnknown {
			t.Errorf("外部备份的 %s 必须是 unknown：%+v", item, entry)
		}
		if strings.TrimSpace(entry.Note) == "" {
			t.Errorf("unknown 类别 %s 必须写明原因", item)
		}
		if entry.State == RecoveryCoverageExcluded {
			t.Errorf("unknown 不能与 excluded 混淆：%s", item)
		}
	}
	for _, item := range []RecoveryScopeItem{RecoveryScopePermissionPolicy, RecoveryScopeQualityRules, RecoveryScopeLineage} {
		entry, ok := ScopeEntryFor(external.Scope, item)
		if !ok || entry.State != RecoveryCoverageExcluded {
			t.Errorf("外部备份的 %s 必须是有意排除：%+v", item, entry)
		}
		if strings.TrimSpace(entry.Note) == "" {
			t.Errorf("excluded 类别 %s 必须写明原因", item)
		}
	}
	if external.LastSuccessAt != nil || strings.TrimSpace(external.LastSuccessNote) == "" {
		t.Errorf("没有成功备份的外部策略必须写明原因：%+v", external)
	}
	if external.LastFailureAt == nil || strings.TrimSpace(external.LastFailureReason) == "" {
		t.Errorf("外部策略必须带最近失败与原因：%+v", external)
	}

	if RecoveryCoverageStateLabel(RecoveryCoverageUnknown) == RecoveryCoverageStateLabel(RecoveryCoverageExcluded) {
		t.Error("unknown 与 excluded 的标签必须不同")
	}
	if RecoveryCoverageStateLabel(RecoveryCoverageUnknown) != "未界定" {
		t.Errorf("unknown 必须写成未界定，得到 %q", RecoveryCoverageStateLabel(RecoveryCoverageUnknown))
	}
	if RecoveryCoverageStateLabel(RecoveryCoverageExcluded) != "已排除" {
		t.Errorf("excluded 必须写成已排除，得到 %q", RecoveryCoverageStateLabel(RecoveryCoverageExcluded))
	}

	included, excluded, unknown := CoverageCounts(managed.Scope)
	if included != 7 || excluded != 0 || unknown != 0 {
		t.Errorf("托管覆盖计数错误：%d/%d/%d", included, excluded, unknown)
	}
	included, excluded, unknown = CoverageCounts(external.Scope)
	if included != 1 || excluded != 3 || unknown != 3 {
		t.Errorf("外部覆盖计数错误：%d/%d/%d", included, excluded, unknown)
	}

	// 矩阵完整性：缺项、重复、非法状态与缺少原因都必须被拒绝。
	missing := append([]RecoveryScopeEntry{}, managed.Scope[:len(managed.Scope)-1]...)
	if _, err := NormalizeRecoveryScope(missing); err == nil {
		t.Error("缺少覆盖类别的矩阵必须被拒绝")
	}
	duplicated := append(append([]RecoveryScopeEntry{}, managed.Scope...), RecoveryScopeEntry{Item: RecoveryScopeDataFiles, State: RecoveryCoverageIncluded})
	if _, err := NormalizeRecoveryScope(duplicated); err == nil {
		t.Error("重复覆盖类别必须被拒绝")
	}
	unknownNoNote := []RecoveryScopeEntry{{Item: RecoveryScopeDataFiles, State: RecoveryCoverageUnknown}}
	if _, err := NormalizeRecoveryScope(unknownNoNote); err == nil {
		t.Error("unknown 没有原因必须被拒绝")
	}
	excludedNoNote := []RecoveryScopeEntry{{Item: RecoveryScopeDataFiles, State: RecoveryCoverageExcluded}}
	if _, err := NormalizeRecoveryScope(excludedNoNote); err == nil {
		t.Error("excluded 没有原因必须被拒绝")
	}
	invalidState := []RecoveryScopeEntry{{Item: RecoveryScopeDataFiles, State: RecoveryCoverageState("maybe")}}
	if _, err := NormalizeRecoveryScope(invalidState); err == nil {
		t.Error("非法覆盖状态必须被拒绝")
	}

	brokenCounts := managed
	brokenCounts.UnknownCount = 1
	if err := brokenCounts.Validate(); err == nil || !strings.Contains(err.Error(), "覆盖计数") {
		t.Errorf("覆盖计数与矩阵不一致必须被拒绝，得到 %v", err)
	}
	brokenSuccess := managed
	brokenSuccess.LastSuccessSizeBytes = nil
	if err := brokenSuccess.Validate(); err == nil {
		t.Error("有成功备份却没有对象规模必须被拒绝")
	}
	brokenFailure := managed
	brokenFailure.LastFailureAt = recoveryTime(time.Now(), -time.Hour)
	if err := brokenFailure.Validate(); err == nil {
		t.Error("有失败备份却没有原因必须被拒绝")
	}
}

// ---------------------------------------------------------------------------
// 不可变备份与风险
// ---------------------------------------------------------------------------

func TestImmutabilityRiskFlags(t *testing.T) {
	state := NewState()
	overview := recoveryOverviewForTest(t, state)
	if !overview.Immutability.Available() {
		t.Fatal("不可变备份区块必须已采集")
	}
	coverage := *overview.Immutability.Value
	if coverage.EnabledCount != 1 || coverage.DisabledCount != 1 {
		t.Errorf("不可变备份计数错误：%+v", coverage)
	}

	enabled := recoveryFindImmutability(t, overview, "immutability-managed-lakehouse")
	if !enabled.Enabled || !enabled.Verified {
		t.Errorf("托管备份必须启用并验证不可变备份：%+v", enabled)
	}
	if enabled.LockUntil == nil || strings.TrimSpace(enabled.Provider) == "" || strings.TrimSpace(enabled.Verification) == "" {
		t.Errorf("启用状态必须带锁定截止、提供方与验证证据：%+v", enabled)
	}
	if enabled.RiskLevel != ImmutabilityRiskNone || strings.TrimSpace(enabled.RiskNote) != "" {
		t.Errorf("已验证的不可变备份不应显示风险：%+v", enabled)
	}

	disabled := recoveryFindImmutability(t, overview, "immutability-external-trade-lake")
	if disabled.Enabled {
		t.Errorf("外部存储不可变备份必须未启用：%+v", disabled)
	}
	if disabled.RiskLevel != ImmutabilityRiskHigh {
		t.Errorf("未启用不可变备份必须显示高风险：%+v", disabled)
	}
	if strings.TrimSpace(disabled.RiskNote) == "" {
		t.Error("未启用不可变备份必须写明风险说明")
	}
	if disabled.LockUntil != nil || disabled.Provider != "" {
		t.Errorf("未启用状态不能给出锁定截止或提供方：%+v", disabled)
	}
	if !strings.Contains(disabled.RiskNote, "误删或覆盖") {
		t.Errorf("风险说明必须写清误删 / 覆盖风险：%q", disabled.RiskNote)
	}

	// 未启用风险不能被抹掉，启用状态也不能缺证据或偷偷带风险。
	noRisk := disabled
	noRisk.RiskLevel = ImmutabilityRiskNone
	if err := noRisk.Validate(); err == nil {
		t.Error("未启用却声明无风险必须被拒绝")
	}
	emptyRiskNote := disabled
	emptyRiskNote.RiskNote = ""
	if err := emptyRiskNote.Validate(); err == nil {
		t.Error("未启用却没有风险说明必须被拒绝")
	}
	noProvider := enabled
	noProvider.Provider = ""
	if err := noProvider.Validate(); err == nil {
		t.Error("启用却没有提供方必须被拒绝")
	}
	noLock := enabled
	noLock.LockUntil = nil
	if err := noLock.Validate(); err == nil {
		t.Error("启用却没有锁定截止时间必须被拒绝")
	}
	noVerification := enabled
	noVerification.Verification = ""
	if err := noVerification.Validate(); err == nil {
		t.Error("启用却没有验证证据必须被拒绝")
	}
	verifiedWithRisk := enabled
	verifiedWithRisk.RiskLevel = ImmutabilityRiskHigh
	verifiedWithRisk.RiskNote = "仍有余量风险"
	if err := verifiedWithRisk.Validate(); err == nil {
		t.Error("已验证却声明风险必须被拒绝")
	}
	unverifiedWithoutRisk := enabled
	unverifiedWithoutRisk.Verified = false
	unverifiedWithoutRisk.RiskLevel = ImmutabilityRiskNone
	if err := unverifiedWithoutRisk.Validate(); err == nil {
		t.Error("未验证却没有风险说明必须被拒绝")
	}
	brokenCoverage := coverage
	brokenCoverage.DisabledCount = 0
	if err := brokenCoverage.Validate(); err == nil {
		t.Error("不可变备份计数与状态不一致必须被拒绝")
	}
}

// ---------------------------------------------------------------------------
// Failover / Failback 状态机
// ---------------------------------------------------------------------------

func TestFailoverStateMachine(t *testing.T) {
	for _, status := range FailoverStatuses() {
		if !status.Valid() || strings.TrimSpace(FailoverStatusLabel(status)) == "" {
			t.Errorf("Failover 状态 %q 非法或缺少标签", status)
		}
	}
	if FailoverStatus("switching").Valid() {
		t.Error("未知 Failover 状态不能被判定为合法")
	}

	state := NewState()
	overview := recoveryOverviewForTest(t, state)
	if !overview.Failover.Available() {
		t.Fatal("Failover 区块必须已采集")
	}

	standby := recoveryFindFailover(t, overview, "failover-managed-primary")
	if standby.Status != FailoverStandbyReady {
		t.Errorf("托管主集群必须是 standby-ready：%+v", standby)
	}
	if standby.LastFailoverAt != nil || standby.LastFailbackAt != nil || standby.ExecutedBy != "" || standby.Result != FailoverResultNotRun {
		t.Errorf("standby-ready 不能带切换记录：%+v", standby)
	}

	failedBack := recoveryFindFailover(t, overview, "failover-external-trade-lake")
	if failedBack.Status != FailoverFailedBack {
		t.Errorf("外部交易域必须是 failed-back：%+v", failedBack)
	}
	if failedBack.LastFailoverAt == nil || failedBack.LastFailbackAt == nil {
		t.Errorf("failed-back 必须同时有 Failover 与 Failback 时间：%+v", failedBack)
	}
	if !failedBack.LastFailbackAt.After(*failedBack.LastFailoverAt) {
		t.Errorf("Failback 必须晚于 Failover：%+v", failedBack)
	}
	if strings.TrimSpace(failedBack.ExecutedBy) == "" || failedBack.Result != FailoverResultSucceeded {
		t.Errorf("failed-back 必须带执行人与结果：%+v", failedBack)
	}

	// 状态机迁移：standby-ready → failed-over → failed-back。
	failedOver := standby
	failedOver.Status = FailoverFailedOver
	failedOver.LastFailoverAt = recoveryTime(time.Now(), -time.Hour)
	failedOver.ExecutedBy = "秦溯"
	failedOver.Result = FailoverResultSucceeded
	if err := failedOver.Validate(); err != nil {
		t.Errorf("failed-over 带切换时间 / 执行人 / 结果应该合法：%v", err)
	}
	notConfigured := standby
	notConfigured.Status = FailoverNotConfigured
	notConfigured.StandbyRegion = ""
	notConfigured.Result = FailoverResultNotRun
	if err := notConfigured.Validate(); err != nil {
		t.Errorf("not-configured 不带任何切换记录应该合法：%v", err)
	}
	failedOverWithFailback := failedOver
	failedOverWithFailback.LastFailbackAt = recoveryTime(time.Now(), -30*time.Minute)
	if err := failedOverWithFailback.Validate(); err == nil {
		t.Error("failed-over 带 Failback 时间必须被拒绝")
	}
	backward := failedBack
	backward.LastFailbackAt = recoveryTime(time.Now(), -16*24*time.Hour)
	if err := backward.Validate(); err == nil || !strings.Contains(err.Error(), "Failback") {
		t.Errorf("Failback 早于 Failover 必须被拒绝，得到 %v", err)
	}
	notConfiguredWithEvent := standby
	notConfiguredWithEvent.Status = FailoverNotConfigured
	notConfiguredWithEvent.LastFailoverAt = recoveryTime(time.Now(), -time.Hour)
	if err := notConfiguredWithEvent.Validate(); err == nil {
		t.Error("not-configured 带切换时间必须被拒绝")
	}
	standbyWithResult := standby
	standbyWithResult.Result = FailoverResultSucceeded
	if err := standbyWithResult.Validate(); err == nil {
		t.Error("standby-ready 声明执行成功必须被拒绝")
	}
	failedBackWithoutOperator := failedBack
	failedBackWithoutOperator.ExecutedBy = ""
	if err := failedBackWithoutOperator.Validate(); err == nil {
		t.Error("failed-back 缺少执行人必须被拒绝")
	}
}

// ---------------------------------------------------------------------------
// 恢复演练
// ---------------------------------------------------------------------------

func TestRecoveryDrillOutcomesAndVerification(t *testing.T) {
	state := NewState()
	drills := recoveryDrillsForTest(t, state)
	if len(drills) != 4 {
		t.Fatalf("演示必须有 4 次恢复演练，得到 %d", len(drills))
	}
	byResult := map[RecoveryDrillResult]int{}
	for _, drill := range drills {
		if err := drill.Validate(); err != nil {
			t.Errorf("演练 %s 必须自洽：%v", drill.ID, err)
		}
		byResult[drill.Result]++
		if drill.PlannedAt == nil {
			t.Errorf("演练 %s 必须给出计划时间", drill.ID)
		}
		if drill.Evidence.Origin != OriginDemo {
			t.Errorf("演练 %s 的证据必须是 demo", drill.ID)
		}
	}
	for _, result := range RecoveryDrillResults() {
		if byResult[result] != 1 {
			t.Errorf("结果 %q 必须恰好出现一次，得到 %d", result, byResult[result])
		}
	}

	succeeded := recoveryFindDrill(t, drills, "drill-managed-full")
	if !succeeded.RecoveryCompleted || succeeded.VerificationFailed != 0 {
		t.Errorf("成功演练必须完成且没有未通过项：%+v", succeeded)
	}
	if succeeded.VerificationPassed != len(succeeded.Verification) {
		t.Errorf("成功演练的全部验证项必须通过：%+v", succeeded)
	}
	if succeeded.DurationSeconds == nil || *succeeded.DurationSeconds != 1560 {
		t.Errorf("成功演练耗时必须是 1560 秒：%+v", succeeded.DurationSeconds)
	}
	if succeeded.MeasuredRPOSeconds == nil || succeeded.MeasuredRTOSeconds == nil {
		t.Error("成功演练必须带实测 RPO / RTO")
	}

	partial := recoveryFindDrill(t, drills, "drill-managed-partial")
	if !partial.RecoveryCompleted || partial.VerificationFailed == 0 || partial.VerificationPassed == 0 {
		t.Errorf("部分成功演练必须完成且同时有通过与未通过项：%+v", partial)
	}
	if len(partial.Issues) == 0 {
		t.Error("部分成功演练必须列出问题清单")
	}
	if !partial.ProductionImpact || strings.TrimSpace(partial.SideEffectNote) == "" {
		t.Errorf("声明生产影响的演练必须写明副作用：%+v", partial)
	}
	if partial.DurationSeconds == nil || *partial.DurationSeconds != 2100 {
		t.Errorf("部分成功演练耗时必须是 2100 秒：%+v", partial.DurationSeconds)
	}
	failedVerification := 0
	for _, step := range partial.Verification {
		if step.Status == RecoveryVerificationFailed {
			failedVerification++
			if strings.TrimSpace(step.Detail) == "" {
				t.Errorf("未通过的验证项必须写明原因：%+v", step)
			}
		}
	}
	if failedVerification != partial.VerificationFailed {
		t.Errorf("未通过验证项计数不一致：%d vs %d", failedVerification, partial.VerificationFailed)
	}

	failed := recoveryFindDrill(t, drills, "drill-finance-failed")
	if failed.RecoveryCompleted {
		t.Errorf("失败演练不能声明恢复完成：%+v", failed)
	}
	if failed.VerificationFailed != 3 || len(failed.Issues) == 0 {
		t.Errorf("失败演练必须有 3 个未通过项与问题清单：%+v", failed)
	}
	if failed.MeasuredRPOSeconds == nil || failed.MeasuredRTOSeconds == nil || failed.DurationSeconds == nil {
		t.Error("失败演练同样必须带实测 RPO / RTO 与耗时")
	}

	notRun := recoveryFindDrill(t, drills, "drill-external-scope-not-run")
	if notRun.Result != RecoveryDrillNotRun {
		t.Errorf("未执行演练结果错误：%+v", notRun)
	}
	if notRun.StartedAt != nil || notRun.CompletedAt != nil || notRun.DurationSeconds != nil {
		t.Errorf("未执行演练不能有执行时间或耗时：%+v", notRun)
	}
	if notRun.MeasuredRPOSeconds != nil || notRun.MeasuredRTOSeconds != nil {
		t.Errorf("未执行演练不能有实测 RPO / RTO：%+v", notRun)
	}
	for _, step := range notRun.Verification {
		if step.Status != RecoveryVerificationNotRun {
			t.Errorf("未执行演练的验证项必须全部未执行：%+v", step)
		}
	}
	if !strings.Contains(notRun.Note, "责任未界定") {
		t.Errorf("未执行演练必须写明责任原因：%q", notRun.Note)
	}

	// 结果与验证项 / 时间 / 恢复规模必须自洽。
	brokenSucceeded := cloneRecoveryDrill(succeeded)
	brokenSucceeded.Verification[0].Status = RecoveryVerificationFailed
	brokenSucceeded.VerificationFailed = 1
	brokenSucceeded.VerificationPassed = len(succeeded.Verification) - 1
	if err := brokenSucceeded.Validate(); err == nil {
		t.Error("成功演练带未通过项必须被拒绝")
	}
	partialWithoutIssues := cloneRecoveryDrill(partial)
	partialWithoutIssues.Issues = []RecoveryDrillIssue{}
	if err := partialWithoutIssues.Validate(); err == nil {
		t.Error("部分成功演练没有问题清单必须被拒绝")
	}
	failedButCompleted := cloneRecoveryDrill(failed)
	failedButCompleted.RecoveryCompleted = true
	if err := failedButCompleted.Validate(); err == nil {
		t.Error("失败演练声明恢复完成必须被拒绝")
	}
	notRunWithDuration := cloneRecoveryDrill(notRun)
	notRunWithDuration.DurationSeconds = recoveryInt64Ptr(60)
	if err := notRunWithDuration.Validate(); err == nil {
		t.Error("未执行演练带耗时必须被拒绝")
	}
	brokenDuration := cloneRecoveryDrill(succeeded)
	brokenDuration.DurationSeconds = recoveryInt64Ptr(10)
	if err := brokenDuration.Validate(); err == nil || !strings.Contains(err.Error(), "耗时") {
		t.Errorf("耗时与起止时间不一致必须被拒绝，得到 %v", err)
	}
	brokenCounts := cloneRecoveryDrill(succeeded)
	brokenCounts.VerificationPassed = 0
	if err := brokenCounts.Validate(); err == nil {
		t.Error("验证项计数与内容不一致必须被拒绝")
	}
}

// ---------------------------------------------------------------------------
// 责任边界与步骤 12 一致性
// ---------------------------------------------------------------------------

func TestStorageResponsibilityMatchesStep12Matrix(t *testing.T) {
	state := NewState()
	overview := recoveryOverviewForTest(t, state)
	if !overview.Responsibility.Available() {
		t.Fatalf("存储责任边界必须已采集：%+v", overview.Responsibility)
	}
	responsibility := *overview.Responsibility.Value
	if err := responsibility.Validate(); err != nil {
		t.Fatalf("存储责任边界必须自洽：%v", err)
	}
	if len(responsibility.Rows) != 6 {
		t.Fatalf("存储责任边界必须是 2 种存储 × 3 个维度 = 6 行，得到 %d", len(responsibility.Rows))
	}
	if responsibility.DefinedCount != 5 || responsibility.UndefinedCount != 1 {
		t.Errorf("责任计数错误：defined=%d undefined=%d", responsibility.DefinedCount, responsibility.UndefinedCount)
	}
	if responsibility.ManagedSourceConnectionID != "lakeview-iceberg-config" || responsibility.ExternalSourceConnectionID != "glue-orders-demo" {
		t.Errorf("责任边界必须写明来源连接：%+v", responsibility)
	}

	managedBackup, _ := responsibility.RowFor(RecoveryStorageManaged, ResponsibilityBackup)
	managedFailSafe, _ := responsibility.RowFor(RecoveryStorageManaged, ResponsibilityFailSafe)
	managedRecovery, _ := responsibility.RowFor(RecoveryStorageManaged, ResponsibilityRecovery)
	for _, row := range []StorageResponsibilityRow{managedBackup, managedFailSafe, managedRecovery} {
		if row.Owner != OwnerLocalPlatform || row.Undefined {
			t.Errorf("托管存储的 %s 必须归平台且已界定：%+v", row.Area, row)
		}
		if strings.TrimSpace(row.Detail) == "" {
			t.Errorf("托管存储的 %s 必须写明责任说明", row.Area)
		}
	}

	externalBackup, _ := responsibility.RowFor(RecoveryStorageExternal, ResponsibilityBackup)
	if externalBackup.Owner != OwnerUndefined || !externalBackup.Undefined {
		t.Errorf("外部存储的备份责任必须保持未界定：%+v", externalBackup)
	}
	if strings.TrimSpace(externalBackup.OwnerNote) == "" || !strings.Contains(externalBackup.Detail, "不能默认归给本地平台") {
		t.Errorf("未界定责任必须写明原因与默认边界：%+v", externalBackup)
	}
	externalFailSafe, _ := responsibility.RowFor(RecoveryStorageExternal, ResponsibilityFailSafe)
	externalRecovery, _ := responsibility.RowFor(RecoveryStorageExternal, ResponsibilityRecovery)
	for _, row := range []StorageResponsibilityRow{externalFailSafe, externalRecovery} {
		if row.Owner != OwnerRemoteCatalog || row.Undefined {
			t.Errorf("外部存储的 %s 必须归远端 Catalog 且已界定：%+v", row.Area, row)
		}
	}
	// 未界定不能被默认写成平台。
	for _, row := range responsibility.Rows {
		if row.Undefined && row.Owner == OwnerLocalPlatform {
			t.Errorf("未界定责任不能默认归给平台：%+v", row)
		}
	}

	// 直接与步骤 12 的互操作责任矩阵逐项对账：两处归属必须完全一致。
	consistency := []struct {
		connectionID string
		kind         RecoveryStorageKind
	}{
		{"lakeview-iceberg-config", RecoveryStorageManaged},
		{"glue-orders-demo", RecoveryStorageExternal},
	}
	for _, item := range consistency {
		result, err := state.ConnectionInterop(item.connectionID)
		if err != nil || result.State != DataStateCollected || result.Boundary.ResponsibilityMatrix.Value == nil {
			t.Fatalf("步骤 12 的连接 %q 责任矩阵必须可读：%v · %+v", item.connectionID, err, result)
		}
		matrix := *result.Boundary.ResponsibilityMatrix.Value
		for _, area := range RecoveryResponsibilityAreas() {
			interopItem, ok := matrix.OwnerFor(area)
			if !ok {
				t.Fatalf("步骤 12 责任矩阵缺少维度 %s", area)
			}
			row, ok := responsibility.RowFor(item.kind, area)
			if !ok {
				t.Fatalf("恢复责任边界缺少 %s/%s", item.kind, area)
			}
			if row.Owner != interopItem.Owner {
				t.Errorf("%s 的 %s 责任归属与步骤 12 不一致：恢复=%q 互操作=%q", item.kind, area, row.Owner, interopItem.Owner)
			}
			if row.Undefined != (interopItem.Owner == OwnerUndefined) {
				t.Errorf("%s 的 %s 未界定标记与步骤 12 不一致", item.kind, area)
			}
		}
	}

	// 缺少来源矩阵时责任区块必须未采集，而不是默认归平台。
	domain := demoRecovery(map[string]*InteropBoundary{}, time.Now())
	if domain.overview.Responsibility.Collected || domain.overview.Responsibility.Value != nil {
		t.Error("缺少步骤 12 责任矩阵时责任区块必须未采集")
	}
	if strings.TrimSpace(domain.overview.Responsibility.Reason) == "" {
		t.Error("责任区块未采集时必须写明原因")
	}

	// 非法矩阵必须被拒绝。
	if _, err := BuildStorageResponsibility("a", ResponsibilityMatrix{}, "b", ResponsibilityMatrix{}, demoRecoveryEvidence("测试")); err == nil {
		t.Error("无效责任矩阵必须被拒绝")
	}
}

// ---------------------------------------------------------------------------
// 接口状态、申请校验与「永不执行」
// ---------------------------------------------------------------------------

func TestRecoveryEndpointsAndDrillRequestSafety(t *testing.T) {
	state := NewState()
	server := httptest.NewServer(NewHandler(state, ""))
	defer server.Close()

	var overview Record[RecoveryOverview]
	if status, _ := recoveryGetJSON(t, server, "/api/v1/recovery", &overview); status != http.StatusOK {
		t.Fatalf("恢复概览必须返回 200，得到 %d", status)
	}
	if overview.State != DataStateCollected || overview.Value == nil {
		t.Fatalf("恢复概览必须是 collected 且带 value：%+v", overview)
	}
	for name, available := range map[string]bool{
		"backup":         overview.Value.Backup.Available(),
		"replication":    overview.Value.Replication.Available(),
		"objectives":     overview.Value.Objectives.Available(),
		"immutability":   overview.Value.Immutability.Available(),
		"failover":       overview.Value.Failover.Available(),
		"responsibility": overview.Value.Responsibility.Available(),
	} {
		if !available {
			t.Errorf("区块 %s 必须已采集", name)
		}
	}

	var drills Collection[RecoveryDrill]
	if status, _ := recoveryGetJSON(t, server, "/api/v1/recovery/drills", &drills); status != http.StatusOK {
		t.Fatalf("演练列表必须返回 200，得到 %d", status)
	}
	if drills.State != DataStateCollected || len(drills.Items) != 4 {
		t.Fatalf("演练列表必须是 4 条 collected：%+v", drills)
	}

	var limited Collection[RecoveryDrill]
	if status, _ := recoveryGetJSON(t, server, "/api/v1/recovery/drills?limit=1", &limited); status != http.StatusOK || len(limited.Items) != 1 {
		t.Fatalf("limit=1 必须只返回 1 条，得到 %d · %d", status, len(limited.Items))
	}
	var full Collection[RecoveryDrill]
	if status, _ := recoveryGetJSON(t, server, "/api/v1/recovery/drills?limit=50", &full); status != http.StatusOK || len(full.Items) != 4 {
		t.Fatalf("limit=50 必须返回全部 4 条，得到 %d · %d", status, len(full.Items))
	}
	for _, path := range []string{
		"/api/v1/recovery/drills?limit=0",
		"/api/v1/recovery/drills?limit=51",
		"/api/v1/recovery/drills?limit=abc",
	} {
		if status, _ := recoveryGetJSON(t, server, path, nil); status != http.StatusBadRequest {
			t.Errorf("%s 必须返回 400，得到 %d", path, status)
		}
	}

	// 合法申请：201 + 固定状态 + not-executed 响应头。
	response, payload := recoveryPostJSON(t, server, "/api/v1/recovery/drill-requests", `{"scope":"full","reason":"季度灾备演练，验证外部存储责任边界。"}`)
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("演练申请必须返回 201，得到 %d · %s", response.StatusCode, string(payload))
	}
	if got := response.Header.Get("X-LakeView-Execution"); got != RecoveryExecutionHeader {
		t.Errorf("演练申请响应头必须是 %q，得到 %q", RecoveryExecutionHeader, got)
	}
	var requestRecord Record[RecoveryDrillRequest]
	if err := json.Unmarshal(payload, &requestRecord); err != nil {
		t.Fatalf("解析演练申请响应失败：%v · %s", err, string(payload))
	}
	if requestRecord.State != DataStateCollected || requestRecord.Value == nil {
		t.Fatalf("演练申请必须是 collected 且带 value：%+v", requestRecord)
	}
	request := *requestRecord.Value
	if !request.RequiresApproval || request.Executed || request.State != RecoveryRequestPending {
		t.Errorf("演练申请必须固定 requiresApproval=true、executed=false、state=pending：%+v", request)
	}
	if request.Scope != RecoveryDrillScopeFull || request.ScopeLabel == "" {
		t.Errorf("演练申请必须带范围与标签：%+v", request)
	}
	if len(request.RiskNotes) == 0 || strings.TrimSpace(request.ExecutionNote) == "" {
		t.Errorf("演练申请必须带风险提示与执行边界：%+v", request)
	}
	if !request.Impact.IncludesManagedStorage || !request.Impact.IncludesExternalStorage {
		t.Errorf("全量演练必须声明托管与外部存储都在范围内：%+v", request.Impact)
	}
	if strings.TrimSpace(request.Impact.ProductionImpactRisk) == "" || len(request.Impact.AffectedSystems) == 0 {
		t.Errorf("演练申请必须带影响范围与风险：%+v", request.Impact)
	}
	for _, note := range request.RiskNotes {
		if strings.Contains(note, "已执行") && !strings.Contains(note, "不等于") {
			t.Errorf("风险提示不能声称已经执行：%q", note)
		}
	}

	// 只登记不执行：申请数量增加，但演练清单不变。
	if requests := state.RecoveryDrillRequests(); len(requests) != 1 {
		t.Errorf("控制面必须登记 1 条申请，得到 %d", len(requests))
	}
	after, err := state.RecoveryDrills(MaxRecoveryDrillLimit)
	if err != nil || len(after.Items) != 4 {
		t.Errorf("登记申请不能新增或改变任何演练记录：%v · %d", err, len(after.Items))
	}
	for _, drill := range after.Items {
		if drill.StartedAt != nil && drill.StartedAt.After(request.RequestedAt) {
			t.Errorf("登记申请后不应出现新的演练开始时间：%+v", drill)
		}
	}

	// 合法但无 note 的申请也允许。
	if response, _ := recoveryPostJSON(t, server, "/api/v1/recovery/drill-requests", `{"scope":"permission-policy"}`); response.StatusCode != http.StatusCreated {
		t.Errorf("不带 reason 的合法申请必须返回 201，得到 %d", response.StatusCode)
	}

	// 非法参数必须 400，且不能登记任何申请。
	before := len(state.RecoveryDrillRequests())
	for _, body := range []string{
		`{"scope":"unknown"}`,
		`{}`,
		`{"scope":""}`,
		`{"scope":"full","reason":"` + strings.Repeat("注", RecoveryMaxReasonRunes+1) + `"}`,
		`{"scope":"full","executed":true}`,
		`{"scope":"full","state":"pending"}`,
		`not-json`,
	} {
		response, _ := recoveryPostJSON(t, server, "/api/v1/recovery/drill-requests", body)
		if response.StatusCode != http.StatusBadRequest {
			t.Errorf("非法演练申请 %q 必须返回 400，得到 %d", body, response.StatusCode)
		}
	}
	if afterInvalid := len(state.RecoveryDrillRequests()); afterInvalid != before {
		t.Errorf("非法申请不能登记：%d → %d", before, afterInvalid)
	}

	// 申请原因长度边界：恰好 200 字允许。
	if err := ValidateRecoveryDrillRequest(RecoveryDrillRequestInput{Scope: RecoveryDrillScopeDataFiles, Reason: strings.Repeat("注", RecoveryMaxReasonRunes)}); err != nil {
		t.Errorf("200 字原因应该合法：%v", err)
	}
	// 每个范围都能登记且都能形成影响说明。
	for _, scope := range RecoveryDrillScopes() {
		request, err := state.CreateRecoveryDrillRequest(RecoveryDrillRequestInput{Scope: scope})
		if err != nil {
			t.Errorf("范围 %q 的申请应该合法：%v", scope, err)
			continue
		}
		if request.Executed || request.State != RecoveryRequestPending {
			t.Errorf("范围 %q 的申请不能被执行：%+v", scope, request)
		}
		if strings.TrimSpace(request.Impact.ProductionImpactRisk) == "" {
			t.Errorf("范围 %q 必须给出生产影响风险", scope)
		}
	}
}

// ---------------------------------------------------------------------------
// camelCase 契约与 SSE 隔离
// ---------------------------------------------------------------------------

func TestRecoveryJSONUsesCamelCaseContract(t *testing.T) {
	state := NewState()
	overview := recoveryOverviewForTest(t, state)

	payload, err := json.Marshal(overview)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "recoveryOverview",
		"backup", "replication", "objectives", "immutability", "failover", "responsibility", "note", "evidence",
	)
	for _, block := range []string{"backup", "replication", "objectives", "immutability", "failover", "responsibility"} {
		raw, _ := decoded[block].(map[string]any)
		requireJSONKeys(t, raw, "recoveryOverview."+block, "collected", "value", "evidence")
	}
	backup, _ := decoded["backup"].(map[string]any)
	backupValue, _ := backup["value"].(map[string]any)
	requireJSONKeys(t, backupValue, "recoveryOverview.backup.value", "policies", "note")
	policies, _ := backupValue["policies"].([]any)
	if len(policies) == 0 {
		t.Fatal("备份区块必须包含策略")
	}
	policy, _ := policies[0].(map[string]any)
	requireJSONKeys(t, policy, "recoveryOverview.backup.value.policies[0]",
		"id", "name", "storageKind", "storageKindLabel", "storageLocation", "schedule",
		"intervalSeconds", "retentionDays", "retentionNote", "scope", "includedCount",
		"excludedCount", "unknownCount", "lastSuccessAt", "lastSuccessSizeBytes",
		"lastSuccessObjectCount", "lastSuccessNote", "lastFailureAt", "lastFailureReason",
		"note", "evidence",
	)
	scope, _ := policy["scope"].([]any)
	if len(scope) == 0 {
		t.Fatal("备份策略必须包含覆盖矩阵")
	}
	scopeEntry, _ := scope[0].(map[string]any)
	requireJSONKeys(t, scopeEntry, "recoveryOverview.backup.value.policies[0].scope[0]", "item", "label", "state", "note")

	replicationValue, _ := decoded["replication"].(map[string]any)["value"].(map[string]any)
	targets, _ := replicationValue["targets"].([]any)
	if len(targets) == 0 {
		t.Fatal("复制区块必须包含目标")
	}
	target, _ := targets[0].(map[string]any)
	requireJSONKeys(t, target, "recoveryOverview.replication.value.targets[0]",
		"id", "name", "storageKind", "storageKindLabel", "scope", "targetRegion", "targetCloud",
		"mode", "modeLabel", "status", "statusLabel", "statusReason", "lagSeconds",
		"lagSamples", "lastError", "lastErrorAt", "lastSyncAt", "note", "evidence",
	)
	samples, _ := target["lagSamples"].([]any)
	if len(samples) == 0 {
		t.Fatal("复制目标必须包含延迟采样")
	}
	sample, _ := samples[0].(map[string]any)
	requireJSONKeys(t, sample, "recoveryOverview.replication.value.targets[0].lagSamples[0]", "at", "lagSeconds")

	objectivesValue, _ := decoded["objectives"].(map[string]any)["value"].(map[string]any)
	objectives, _ := objectivesValue["objectives"].([]any)
	if len(objectives) == 0 {
		t.Fatal("RPO / RTO 区块必须包含目标")
	}
	objective, _ := objectives[0].(map[string]any)
	requireJSONKeys(t, objective, "recoveryOverview.objectives.value.objectives[0]",
		"id", "name", "scope", "storageKind", "storageKindLabel", "rpoTargetSeconds",
		"rpoActualSeconds", "rpoVerdict", "rpoVerdictLabel", "rtoTargetSeconds",
		"rtoActualSeconds", "rtoVerdict", "rtoVerdictLabel", "measurementSource",
		"measurementSourceLabel", "measurementRefId", "measurementNote", "note", "evidence",
	)

	immutabilityValue, _ := decoded["immutability"].(map[string]any)["value"].(map[string]any)
	states, _ := immutabilityValue["states"].([]any)
	if len(states) == 0 {
		t.Fatal("不可变备份区块必须包含状态")
	}
	immutability, _ := states[0].(map[string]any)
	requireJSONKeys(t, immutability, "recoveryOverview.immutability.value.states[0]",
		"id", "policyId", "policyName", "storageKind", "storageKindLabel", "enabled",
		"provider", "mode", "lockUntil", "verification", "verified", "riskLevel",
		"riskLevelLabel", "riskNote", "note", "evidence",
	)

	failoverValue, _ := decoded["failover"].(map[string]any)["value"].(map[string]any)
	failoverStates, _ := failoverValue["states"].([]any)
	if len(failoverStates) == 0 {
		t.Fatal("Failover 区块必须包含状态")
	}
	failover, _ := failoverStates[0].(map[string]any)
	requireJSONKeys(t, failover, "recoveryOverview.failover.value.states[0]",
		"id", "name", "storageKind", "storageKindLabel", "status", "statusLabel",
		"statusReason", "primaryRegion", "standbyRegion", "lastFailoverAt", "lastFailbackAt",
		"executedBy", "result", "resultLabel", "resultNote", "note", "evidence",
	)

	responsibilityValue, _ := decoded["responsibility"].(map[string]any)["value"].(map[string]any)
	requireJSONKeys(t, responsibilityValue, "recoveryOverview.responsibility.value",
		"rows", "definedCount", "undefinedCount", "managedSourceConnectionId",
		"externalSourceConnectionId", "note", "evidence",
	)
	rows, _ := responsibilityValue["rows"].([]any)
	if len(rows) == 0 {
		t.Fatal("责任边界必须包含行")
	}
	row, _ := rows[0].(map[string]any)
	requireJSONKeys(t, row, "recoveryOverview.responsibility.value.rows[0]",
		"storageKind", "storageKindLabel", "area", "areaLabel", "owner", "ownerNote", "undefined", "detail",
	)

	drill := recoveryFindDrill(t, recoveryDrillsForTest(t, state), "drill-managed-partial")
	payload, err = json.Marshal(drill)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "recoveryDrill",
		"id", "name", "scope", "scopeLabel", "scopeNote", "plannedAt", "startedAt", "completedAt",
		"durationSeconds", "result", "resultLabel", "recoveryCompleted", "executedBy",
		"recoveredObjects", "recoveredObjectCount", "recoveredDataBytes", "verification",
		"verificationPassed", "verificationFailed", "issues", "measuredRpoSeconds",
		"measuredRtoSeconds", "sideEffects", "productionImpact", "sideEffectNote", "note", "evidence",
	)
	assertNoSnakeCaseKeys(t, decoded, "recoveryDrill")
	steps, _ := decoded["verification"].([]any)
	if len(steps) == 0 {
		t.Fatal("演练必须包含验证项")
	}
	step, _ := steps[0].(map[string]any)
	requireJSONKeys(t, step, "recoveryDrill.verification[0]", "id", "order", "name", "status", "statusLabel", "detail", "checkedBy")
	issues, _ := decoded["issues"].([]any)
	if len(issues) == 0 {
		t.Fatal("部分成功演练必须包含问题清单")
	}
	issue, _ := issues[0].(map[string]any)
	requireJSONKeys(t, issue, "recoveryDrill.issues[0]", "id", "severity", "severityLabel", "description", "owner", "followUp")
	objects, _ := decoded["recoveredObjects"].([]any)
	if len(objects) == 0 {
		t.Fatal("演练必须包含恢复对象")
	}
	object, _ := objects[0].(map[string]any)
	requireJSONKeys(t, object, "recoveryDrill.recoveredObjects[0]", "kind", "name", "sizeBytes")

	request, err := state.CreateRecoveryDrillRequest(RecoveryDrillRequestInput{Scope: RecoveryDrillScopeFull, Reason: "契约测试"})
	if err != nil {
		t.Fatal(err)
	}
	payload, err = json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "recoveryDrillRequest",
		"requestId", "scope", "scopeLabel", "reason", "requestedAt", "requiresApproval",
		"executed", "state", "impact", "riskNotes", "executionNote", "note", "evidence",
	)
	assertNoSnakeCaseKeys(t, decoded, "recoveryDrillRequest")
	impact, _ := decoded["impact"].(map[string]any)
	requireJSONKeys(t, impact, "recoveryDrillRequest.impact",
		"scope", "scopeLabel", "includesManagedStorage", "includesExternalStorage",
		"affectedSystems", "productionImpactRisk", "estimatedDurationNote",
		"executionBoundary", "impactNote", "evidence",
	)
}

func TestRecoveryStaysOutOfRealtimeSnapshot(t *testing.T) {
	payload, err := json.Marshal(NewState().Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, leaked := range []string{
		`"rpoTargetSeconds"`, `"measuredRtoSeconds"`, `"lagSamples"`, `"verificationPassed"`,
		`"backupPolicies"`, `"storageResponsibility"`, `"drillRequests"`, `"immutability"`,
		`"failoverStates"`, `"replicationTargets"`, `"recoveryDrills"`,
	} {
		if strings.Contains(text, leaked) {
			t.Fatalf("2 秒 SSE 快照不应携带恢复域字段 %s", leaked)
		}
	}
}

// ---------------------------------------------------------------------------
// 深拷贝
// ---------------------------------------------------------------------------

func TestRecoveryDeepCopyProtectsDemoState(t *testing.T) {
	state := NewState()

	first := recoveryOverviewForTest(t, state)
	first.Backup.Value.Policies[0].Scope[0].State = RecoveryCoverageUnknown
	*first.Backup.Value.Policies[0].LastSuccessSizeBytes = -1
	first.Backup.Value.Policies[1].Scope[0].Note = "mutated"
	first.Replication.Value.Targets[0].LagSamples[0].LagSeconds = -1
	*first.Objectives.Value.Objectives[0].RPOActualSeconds = -1
	*first.Immutability.Value.States[0].LockUntil = time.Time{}
	first.Failover.Value.States[1].ExecutedBy = "mutated"
	first.Responsibility.Value.Rows[0].Owner = OwnerDataOwner
	second := recoveryOverviewForTest(t, state)
	if second.Backup.Value.Policies[0].Scope[0].State == RecoveryCoverageUnknown {
		t.Error("恢复概览读取必须返回深拷贝（覆盖状态被改写）")
	}
	if second.Backup.Value.Policies[0].LastSuccessSizeBytes != nil && *second.Backup.Value.Policies[0].LastSuccessSizeBytes == -1 {
		t.Error("恢复概览读取必须返回深拷贝（对象规模被改写）")
	}
	if second.Backup.Value.Policies[1].Scope[0].Note == "mutated" {
		t.Error("恢复概览读取必须返回深拷贝（覆盖原因被改写）")
	}
	if second.Replication.Value.Targets[0].LagSamples[0].LagSeconds == -1 {
		t.Error("恢复概览读取必须返回深拷贝（延迟采样被改写）")
	}
	if second.Objectives.Value.Objectives[0].RPOActualSeconds != nil && *second.Objectives.Value.Objectives[0].RPOActualSeconds == -1 {
		t.Error("恢复概览读取必须返回深拷贝（实测 RPO 被改写）")
	}
	if second.Immutability.Value.States[0].LockUntil == nil || second.Immutability.Value.States[0].LockUntil.IsZero() {
		t.Error("恢复概览读取必须返回深拷贝（锁定截止时间被改写）")
	}
	if second.Failover.Value.States[1].ExecutedBy == "mutated" {
		t.Error("恢复概览读取必须返回深拷贝（执行人被改写）")
	}
	if second.Responsibility.Value.Rows[0].Owner == OwnerDataOwner {
		t.Error("恢复概览读取必须返回深拷贝（责任归属被改写）")
	}

	drills := recoveryDrillsForTest(t, state)
	drills[0].Verification[0].Detail = "mutated"
	drills[0].Issues = append(drills[0].Issues, RecoveryDrillIssue{Description: "mutated"})
	drills[0].SideEffects[0] = "mutated"
	*drills[0].DurationSeconds = -1
	drills[0].RecoveredObjects[0].Name = "mutated"
	again := recoveryDrillsForTest(t, state)
	if again[0].Verification[0].Detail == "mutated" || again[0].SideEffects[0] == "mutated" {
		t.Error("演练列表读取必须返回深拷贝（验证项或副作用被改写）")
	}
	if *again[0].DurationSeconds == -1 {
		t.Error("演练列表读取必须返回深拷贝（耗时被改写）")
	}
	if again[0].RecoveredObjects[0].Name == "mutated" {
		t.Error("演练列表读取必须返回深拷贝（恢复对象被改写）")
	}
	for _, issue := range again[0].Issues {
		if issue.Description == "mutated" {
			t.Error("演练列表读取必须返回深拷贝（问题清单被追加）")
		}
	}

	request, err := state.CreateRecoveryDrillRequest(RecoveryDrillRequestInput{Scope: RecoveryDrillScopeDataFiles})
	if err != nil {
		t.Fatal(err)
	}
	request.RiskNotes[0] = "mutated"
	request.Impact.AffectedSystems[0] = "mutated"
	stored := state.RecoveryDrillRequests()
	if stored[0].RiskNotes[0] == "mutated" || stored[0].Impact.AffectedSystems[0] == "mutated" {
		t.Error("演练申请读取必须返回深拷贝")
	}
}

// ---------------------------------------------------------------------------
// 演示证据口径
// ---------------------------------------------------------------------------

func TestRecoveryDemoEvidenceIsDemo(t *testing.T) {
	state := NewState()
	overview := recoveryOverviewForTest(t, state)
	assertDemoRecoveryEvidence(t, "恢复概览", overview.Evidence)
	for name, meta := range map[string]EvidenceMeta{
		"backup":         overview.Backup.Evidence,
		"replication":    overview.Replication.Evidence,
		"objectives":     overview.Objectives.Evidence,
		"immutability":   overview.Immutability.Evidence,
		"failover":       overview.Failover.Evidence,
		"responsibility": overview.Responsibility.Evidence,
	} {
		assertDemoRecoveryEvidence(t, "区块 "+name, meta)
	}
	if count := assertDemoRecoveryEvidenceTree(t, "recoveryOverview", overview); count < 10 {
		t.Errorf("恢复概览的证据对象过少：%d", count)
	}

	drills := recoveryDrillsForTest(t, state)
	if count := assertDemoRecoveryEvidenceTree(t, "recoveryDrills", drills); count < len(drills) {
		t.Errorf("每条演练都必须带 demo 证据：证据数 %d / 演练数 %d", count, len(drills))
	}

	request, err := state.CreateRecoveryDrillRequest(RecoveryDrillRequestInput{Scope: RecoveryDrillScopeFull, Reason: "证据口径测试"})
	if err != nil {
		t.Fatal(err)
	}
	assertDemoRecoveryEvidence(t, "演练申请", request.Evidence)
	assertDemoRecoveryEvidence(t, "演练申请影响", request.Impact.Evidence)
	if count := assertDemoRecoveryEvidenceTree(t, "recoveryDrillRequest", request); count < 2 {
		t.Errorf("演练申请必须带 demo 证据：%d", count)
	}
}
