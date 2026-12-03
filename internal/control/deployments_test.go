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

func deploymentDetailForTest(t *testing.T, state *State, id string) DeploymentDetail {
	t.Helper()
	record, err := state.DeploymentDetailByID(id)
	if err != nil {
		t.Fatalf("DeploymentDetailByID(%q) 失败：%v", id, err)
	}
	if record.State != DataStateCollected || record.Value == nil {
		t.Fatalf("部署 %q 的详情必须是 collected：%+v", id, record)
	}
	return *record.Value
}

func deploymentListForTest(t *testing.T, state *State, pipelineID string) []DeploymentSummary {
	t.Helper()
	collection, err := state.PipelineDeployments(pipelineID, MaxDeploymentLimit)
	if err != nil {
		t.Fatalf("PipelineDeployments(%q) 失败：%v", pipelineID, err)
	}
	if collection.State != DataStateCollected || len(collection.Items) == 0 {
		t.Fatalf("链路 %q 的部署列表必须是 collected 且非空：%+v", pipelineID, collection)
	}
	return collection.Items
}

func assertDemoDeploymentEvidence(t *testing.T, name string, meta EvidenceMeta) {
	t.Helper()
	if !meta.Valid() || meta.Origin != OriginDemo {
		t.Errorf("%s 必须是合法的 demo 证据：%+v", name, meta)
	}
	if meta.Source != DeploymentDemoSource {
		t.Errorf("%s 的 source 必须是 %q，得到 %q", name, DeploymentDemoSource, meta.Source)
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

// assertDemoDeploymentEvidenceTree 递归校验载荷中的每一个证据对象。
func assertDemoDeploymentEvidenceTree(t *testing.T, label string, value any) int {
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
					t.Errorf("%s.origin = %q，部署演示域必须是 demo", path, origin)
				}
				if source != DeploymentDemoSource {
					t.Errorf("%s.source = %q，期望 %q", path, source, DeploymentDemoSource)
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

func deploymentGetJSON(t *testing.T, server *httptest.Server, path string, target any) (int, []byte) {
	t.Helper()
	response, err := http.Get(server.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	payload := make([]byte, 0)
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
			t.Fatalf("解析 %s 失败：%v · %s", path, err, string(payload))
		}
	}
	return response.StatusCode, payload
}

func deploymentPostJSON(t *testing.T, server *httptest.Server, path, body string) (*http.Response, []byte) {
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
	payload := make([]byte, 0)
	buffer := make([]byte, 4096)
	for {
		n, readErr := response.Body.Read(buffer)
		payload = append(payload, buffer[:n]...)
		if readErr != nil {
			break
		}
	}
	return response, payload
}

func deploymentFindDriftItem(drift ConfigDrift, field string) (ConfigDriftItem, bool) {
	for _, item := range drift.Items {
		if item.Field == field {
			return item, true
		}
	}
	return ConfigDriftItem{}, false
}

func deploymentFindConfigItem(diff ConfigDiff, field string) (ConfigDiffItem, bool) {
	for _, item := range diff.Items {
		if item.Field == field {
			return item, true
		}
	}
	return ConfigDiffItem{}, false
}

// ---------------------------------------------------------------------------
// 演示覆盖与证据口径
// ---------------------------------------------------------------------------

func TestDeploymentDemoCoverageAndEvidence(t *testing.T) {
	state := NewState()
	pipelines := []string{"pl-orders", "pl-events", "pl-inventory", "pl-payment", "pl-archive"}
	totalDeployments := 0
	for _, pipelineID := range pipelines {
		items := deploymentListForTest(t, state, pipelineID)
		totalDeployments += len(items)
		if len(items) < 2 {
			t.Errorf("链路 %q 至少需要 2 条部署历史，得到 %d", pipelineID, len(items))
		}
		for _, item := range items {
			detail := deploymentDetailForTest(t, state, item.ID)
			for _, meta := range []EvidenceMeta{item.Evidence, detail.Evidence, item.Status.Evidence, detail.ConfigDiff.Evidence, detail.DefinitionDiff.Evidence, detail.PerformanceImpact.Evidence, detail.Rollback.Evidence, detail.Drift.Evidence} {
				assertDemoDeploymentEvidence(t, item.ID, meta)
			}
			if detail.Deployment.ID != item.ID {
				t.Errorf("详情与摘要 id 不一致：%q / %q", detail.Deployment.ID, item.ID)
			}
		}
	}
	if totalDeployments < 15 {
		t.Errorf("五条链路的部署历史总数偏少：%d", totalDeployments)
	}

	// pl-orders：全部部署已验证，且当前部署没有漂移。
	orders := deploymentListForTest(t, state, "pl-orders")
	for _, item := range orders {
		if item.Status.Stage != DeploymentPhaseVerified || item.Status.AppliedNotVerified {
			t.Errorf("pl-orders 的部署 %q 必须全部已验证，得到 %+v", item.ID, item.Status)
		}
	}
	ordersDetail := deploymentDetailForTest(t, state, "dep-orders-42")
	if ordersDetail.Drift.DriftedCount != 0 || ordersDetail.Drift.DriftDetected {
		t.Errorf("pl-orders 当前部署不应有漂移：%+v", ordersDetail.Drift)
	}
	if ordersDetail.Drift.MatchedCount != len(ordersDetail.Drift.Items) || ordersDetail.Drift.MatchedCount == 0 {
		t.Errorf("pl-orders 当前部署的漂移项必须全部一致：%+v", ordersDetail.Drift)
	}

	// pl-events：存在配置漂移（实际并行度高于定义），并关联步骤 04 的 Schema 变更。
	eventsDetail := deploymentDetailForTest(t, state, "dep-events-23")
	parallelism, ok := deploymentFindDriftItem(eventsDetail.Drift, "spec.parallelism")
	if !ok || parallelism.State != DriftDrifted || parallelism.DefinedValue != "12" || parallelism.ActualValue != "16" {
		t.Fatalf("pl-events 必须存在实际并行度高于定义的漂移：%+v", eventsDetail.Drift)
	}
	if len(eventsDetail.SchemaChanges) != 1 || eventsDetail.SchemaChanges[0].State != DataStateCollected {
		t.Fatalf("pl-events 部署必须关联一条 Schema 变更：%+v", eventsDetail.SchemaChanges)
	}
	if eventsDetail.SchemaChanges[0].ChangeRequestID != "scr-user-events-page-url-required" {
		t.Errorf("Schema 变更 ID 必须复用步骤 04 的演示变更申请，得到 %q", eventsDetail.SchemaChanges[0].ChangeRequestID)
	}
	if strings.TrimSpace(eventsDetail.SchemaChanges[0].ChangeRequestTitle) == "" || !eventsDetail.SchemaChanges[0].Status.Valid() {
		t.Errorf("Schema 变更关联必须带标题与状态：%+v", eventsDetail.SchemaChanges[0])
	}

	// pl-inventory：最近已应用部署出现 P95 退化并被判定为关联；另有一条计划中部署。
	inventory := deploymentListForTest(t, state, "pl-inventory")
	if inventory[0].ID != "dep-inventory-8" || inventory[0].Status.Stage != DeploymentPhasePlanned || inventory[0].Status.AppliedNotVerified {
		t.Fatalf("pl-inventory 最新的部署必须是计划中：%+v", inventory[0])
	}
	inventoryDetail := deploymentDetailForTest(t, state, "dep-inventory-7")
	if inventoryDetail.PerformanceImpact.Verdict != PerformanceAssociated {
		t.Fatalf("pl-inventory 的部署必须给出关联判定：%+v", inventoryDetail.PerformanceImpact)
	}
	if inventoryDetail.PerformanceImpact.State != DataStateCollected || inventoryDetail.PerformanceImpact.Before.SampleCount < DeploymentPerformanceMinSamples || inventoryDetail.PerformanceImpact.After.SampleCount < DeploymentPerformanceMinSamples {
		t.Errorf("pl-inventory 的性能窗口样本必须充足：%+v", inventoryDetail.PerformanceImpact)
	}

	// pl-payment：已应用但未验证 + 性能样本不足 + 回滚不可用。
	paymentDetail := deploymentDetailForTest(t, state, "dep-payment-31")
	if !paymentDetail.Deployment.Status.AppliedNotVerified || paymentDetail.Deployment.Status.Stage != DeploymentPhaseApplied {
		t.Fatalf("pl-payment 必须明确「已应用但未验证」：%+v", paymentDetail.Deployment.Status)
	}
	if paymentDetail.PerformanceImpact.Verdict != PerformanceInsufficientSamples {
		t.Fatalf("pl-payment 必须是样本不足：%+v", paymentDetail.PerformanceImpact)
	}
	if paymentDetail.Deployment.DriftState != DriftNotCollected || paymentDetail.Deployment.DriftDetected {
		t.Errorf("pl-payment 存在未采集项时列表状态不能显示为一致：%+v", paymentDetail.Deployment)
	}
	if paymentDetail.Rollback.Rollbackable || strings.TrimSpace(paymentDetail.Rollback.RollbackableReason) == "" {
		t.Fatalf("pl-payment 必须不可回滚并说明原因：%+v", paymentDetail.Rollback)
	}
	if len(paymentDetail.SchemaChanges) != 1 || paymentDetail.SchemaChanges[0].ChangeRequestID != "scr-payment-fee-amount" {
		t.Errorf("pl-payment 部署必须关联 fee_amount 变更申请：%+v", paymentDetail.SchemaChanges)
	}

	// pl-archive：历史回滚成功与失败各一条，性能样本不足，漂移全部未采集。
	archiveDetail := deploymentDetailForTest(t, state, "dep-archive-19")
	results := map[RollbackResult]int{}
	for _, entry := range archiveDetail.Rollback.History {
		results[entry.Result]++
	}
	if results[RollbackResultSucceeded] != 1 || results[RollbackResultFailed] != 1 {
		t.Fatalf("pl-archive 必须有一次回滚成功与一次回滚失败：%+v", archiveDetail.Rollback.History)
	}
	if archiveDetail.Rollback.LastRollback == nil || archiveDetail.Rollback.LastRollback.Result != RollbackResultFailed || strings.TrimSpace(archiveDetail.Rollback.LastRollback.FailureReason) == "" {
		t.Fatalf("pl-archive 最近一次回滚必须是失败并带原因：%+v", archiveDetail.Rollback.LastRollback)
	}
	if archiveDetail.PerformanceImpact.Verdict != PerformanceInsufficientSamples || archiveDetail.PerformanceImpact.After.SampleCount != 0 {
		t.Fatalf("pl-archive 的部署后窗口必须没有样本：%+v", archiveDetail.PerformanceImpact)
	}
	if archiveDetail.Drift.MatchedCount != 0 || archiveDetail.Drift.NotCollectedCount == 0 {
		t.Fatalf("pl-archive 的漂移项必须全部未采集：%+v", archiveDetail.Drift)
	}

	// 全量证据树校验 + 部署域不变式校验。
	evidenceCount := 0
	for _, pipelineID := range pipelines {
		for _, item := range deploymentListForTest(t, state, pipelineID) {
			detail := deploymentDetailForTest(t, state, item.ID)
			evidenceCount += assertDemoDeploymentEvidenceTree(t, item.ID, detail)
			var deployment Deployment
			// 用详情重建内部模型不可行；改为直接读取演示域做校验。
			record, err := state.DeploymentDetailByID(item.ID)
			if err != nil || record.Value == nil {
				t.Fatalf("读取部署 %q 失败：%v", item.ID, err)
			}
			deployment = *internalDeploymentForTest(t, state, item.ID)
			if err := ValidateDeployment(deployment); err != nil {
				t.Errorf("部署 %q 未通过不变式校验：%v", item.ID, err)
			}
		}
	}
	if evidenceCount < 50 {
		t.Errorf("部署域证据对象数量偏少：%d", evidenceCount)
	}
}

// internalDeploymentForTest 读取演示域中的内部部署模型（只读副本）。
func internalDeploymentForTest(t *testing.T, state *State, id string) *Deployment {
	t.Helper()
	state.mu.RLock()
	defer state.mu.RUnlock()
	if state.deployments == nil {
		t.Fatal("部署演示域未初始化")
	}
	deployment, ok := state.deployments.byID[id]
	if !ok {
		t.Fatalf("部署 %q 不在演示域中", id)
	}
	return cloneDeploymentForTest(deployment)
}

func cloneDeploymentForTest(in *Deployment) *Deployment {
	out := *in
	out.Artifact = cloneDeploymentArtifact(in.Artifact)
	out.Status = cloneDeploymentStatus(in.Status)
	out.ConfigDiff = cloneConfigDiff(in.ConfigDiff)
	out.DefinitionDiff = cloneDefinitionDiff(in.DefinitionDiff)
	out.PerformanceImpact = clonePerformanceImpact(in.PerformanceImpact)
	out.Rollback = cloneRollbackState(in.Rollback)
	out.Drift = cloneConfigDrift(in.Drift)
	out.SchemaChanges = cloneDeploymentSchemaChanges(in.SchemaChanges)
	out.DeployedAt = cloneTimePtr(in.DeployedAt)
	out.ApprovedAt = cloneTimePtr(in.ApprovedAt)
	return &out
}

// ---------------------------------------------------------------------------
// 三状态分离
// ---------------------------------------------------------------------------

func TestDeploymentPhaseSeparation(t *testing.T) {
	state := NewState()
	verified := deploymentDetailForTest(t, state, "dep-orders-42").Deployment.Status
	if verified.Stage != DeploymentPhaseVerified || verified.AppliedNotVerified {
		t.Fatalf("dep-orders-42 必须是已验证：%+v", verified)
	}
	for _, phase := range []DeploymentPhaseRecord{verified.Planned, verified.Applied, verified.Verified} {
		if phase.State != DeploymentPhaseStateCompleted || phase.At == nil || strings.TrimSpace(phase.Evidence.Window) == "" {
			t.Errorf("已验证部署的 %q 阶段必须有状态、时间与证据：%+v", phase.Phase, phase)
		}
	}
	if !strings.HasPrefix(verified.Summary, "已验证") {
		t.Errorf("已验证部署的摘要必须明确已验证：%q", verified.Summary)
	}

	unverified := deploymentDetailForTest(t, state, "dep-payment-31").Deployment.Status
	if unverified.Stage != DeploymentPhaseApplied || !unverified.AppliedNotVerified {
		t.Fatalf("dep-payment-31 必须是「已应用但未验证」：%+v", unverified)
	}
	if unverified.Applied.State != DeploymentPhaseStateCompleted || unverified.Applied.At == nil {
		t.Errorf("已应用阶段必须有完成状态与时间：%+v", unverified.Applied)
	}
	if unverified.Verified.State == DeploymentPhaseStateCompleted || unverified.Verified.At != nil {
		t.Errorf("未验证部署的已验证阶段不能是完成状态：%+v", unverified.Verified)
	}
	if !strings.HasPrefix(unverified.Summary, "已应用但未验证") {
		t.Errorf("未验证部署的摘要必须以「已应用但未验证」开头：%q", unverified.Summary)
	}
	if strings.Contains(unverified.Summary, "已验证：") {
		t.Errorf("未验证部署的摘要不能声称已验证：%q", unverified.Summary)
	}

	planned := deploymentDetailForTest(t, state, "dep-inventory-8").Deployment.Status
	if planned.Stage != DeploymentPhasePlanned || planned.AppliedNotVerified {
		t.Fatalf("dep-inventory-8 必须停留在计划阶段：%+v", planned)
	}
	if planned.Applied.State == DeploymentPhaseStateCompleted || planned.Applied.At != nil {
		t.Errorf("计划中部署不能有应用时间：%+v", planned.Applied)
	}
	if !strings.HasPrefix(planned.Summary, "计划中") {
		t.Errorf("计划中部署的摘要必须明确计划中：%q", planned.Summary)
	}

	// 纯函数：阶段顺序不完整时绝不能升级为已验证。
	plannedRecord := DeploymentPhaseRecord{Phase: DeploymentPhasePlanned, State: DeploymentPhaseStatePending}
	appliedRecord := DeploymentPhaseRecord{Phase: DeploymentPhaseApplied, State: DeploymentPhaseStateCompleted, At: demoTime(time.Now(), -time.Hour)}
	verifiedRecord := DeploymentPhaseRecord{Phase: DeploymentPhaseVerified, State: DeploymentPhaseStateCompleted, At: demoTime(time.Now(), -30*time.Minute)}
	broken := NewDeploymentStatus(plannedRecord, appliedRecord, verifiedRecord, demoDeploymentEvidence("测试状态派生"))
	if !broken.AppliedNotVerified || broken.Stage == DeploymentPhaseVerified && !broken.AppliedNotVerified {
		t.Errorf("缺少计划记录时必须按已应用未验证展示：%+v", broken)
	}
	if err := validateDeploymentStatus("test", broken); err == nil {
		t.Error("缺少计划记录的状态必须被不变式校验拒绝")
	}
}

// ---------------------------------------------------------------------------
// 配置差异与密钥边界
// ---------------------------------------------------------------------------

func TestDeploymentConfigDiffAndRisk(t *testing.T) {
	state := NewState()
	detail := deploymentDetailForTest(t, state, "dep-orders-42")
	diff := detail.ConfigDiff
	if diff.State != DataStateCollected || diff.ChangedCount != len(diff.Items) || diff.ChangedCount < 6 {
		t.Fatalf("配置差异必须收集到六类变化：%+v", diff)
	}
	categories := map[ConfigCategory]bool{}
	for _, item := range diff.Items {
		categories[item.Category] = true
		if item.CategoryLabel == "" || item.ChangeTypeLabel == "" || item.RiskLabel == "" || strings.TrimSpace(item.RiskNote) == "" {
			t.Errorf("配置差异条目必须带分类、变更类型、风险与说明：%+v", item)
		}
		if item.Evidence.Source != DeploymentDemoSource {
			t.Errorf("配置差异条目证据来源必须是演示数据：%+v", item.Evidence)
		}
	}
	for _, category := range ConfigCategories() {
		if !categories[category] {
			t.Errorf("配置差异必须覆盖分类 %q", category)
		}
	}
	checkpoint, ok := deploymentFindConfigItem(diff, "spec.checkpoint.interval")
	if !ok || checkpoint.ChangeType != ConfigChangeModified || checkpoint.Before != "10s" || checkpoint.After != "5s" {
		t.Fatalf("Checkpoint 间隔差异不正确：%+v", checkpoint)
	}
	if checkpoint.Risk != ConfigRiskMedium || !strings.Contains(checkpoint.RiskNote, "开销") {
		t.Errorf("降低 Checkpoint 间隔必须标注开销风险：%+v", checkpoint)
	}
	sink, ok := deploymentFindConfigItem(diff, "spec.sink.commitIntervalMs")
	if !ok || sink.ChangeType != ConfigChangeAdded || sink.Before != "" || sink.After != "60000" {
		t.Errorf("新增 Sink 配置必须没有前值：%+v", sink)
	}
	auth, ok := deploymentFindConfigItem(diff, "spec.source.authReference")
	if !ok || !auth.Sensitive || strings.TrimSpace(auth.SecretReference) == "" {
		t.Fatalf("认证引用必须是敏感条目并给出引用名：%+v", auth)
	}
	if !strings.Contains(auth.Before, "ref://") || !strings.Contains(auth.After, "ref://") || !strings.Contains(auth.After, "orders-cdc-v3") {
		t.Errorf("认证引用条目只能出现密钥引用：%+v", auth)
	}

	// 全量部署的配置差异都不得出现明文密钥。
	for _, pipelineID := range []string{"pl-orders", "pl-events", "pl-inventory", "pl-payment", "pl-archive"} {
		for _, item := range deploymentListForTest(t, state, pipelineID) {
			deployment := deploymentDetailForTest(t, state, item.ID)
			for _, configItem := range deployment.ConfigDiff.Items {
				if deploymentValueHasPlaintextSecret(configItem.Before) || deploymentValueHasPlaintextSecret(configItem.After) {
					t.Errorf("部署 %q 的配置差异 %q 出现明文密钥", item.ID, configItem.Field)
				}
			}
		}
	}

	// 不变式校验会拒绝明文密钥与无引用名的敏感条目。
	badDiff := buildConfigDiff("v1", "v2", []ConfigDiffItem{
		demoSensitiveConfigItem("spec.source.authReference", "认证引用", ConfigChangeModified, "ref://secret/a", "ref://secret/b", "secret-b", ConfigRiskLow, "轮换。"),
	}, demoDeploymentEvidence("测试配置差异"))
	badDiff.Items[0].After = "password=hunter2"
	if err := validateConfigDiff("test", badDiff); err == nil {
		t.Error("配置差异出现明文密钥时必须被拒绝")
	}
	badDiff.Items[0].After = "ref://secret/b"
	badDiff.Items[0].SecretReference = ""
	if err := validateConfigDiff("test", badDiff); err == nil {
		t.Error("敏感条目缺少引用名时必须被拒绝")
	}
}

// ---------------------------------------------------------------------------
// 定义文本差异
// ---------------------------------------------------------------------------

func TestDeploymentDefinitionDiffLineCounts(t *testing.T) {
	before := "SELECT a\nFROM t\nWHERE x = 1"
	after := "SELECT a\nSELECT b\nFROM t\nWHERE x = 2"
	diff := BuildDefinitionDiff("v1", "v2", before, after, demoDeploymentEvidence("测试定义差异"))
	if diff.State != DataStateCollected {
		t.Fatalf("定义差异必须已采集：%+v", diff)
	}
	if diff.AddedLines != 2 || diff.RemovedLines != 1 || diff.ChangedLines != 3 {
		t.Fatalf("定义差异行数不正确：%+v", diff)
	}
	if diff.BeforeText != before || diff.AfterText != after {
		t.Error("定义差异必须保留真实前后文本")
	}
	added, removed, context := 0, 0, 0
	for _, line := range diff.Lines {
		switch line.Kind {
		case DefinitionLineAdded:
			added++
			if line.AfterLineNumber == nil || line.BeforeLineNumber != nil || !strings.Contains(line.Summary, "新增") {
				t.Errorf("新增行必须只有后值行号并带新增摘要：%+v", line)
			}
		case DefinitionLineRemoved:
			removed++
			if line.BeforeLineNumber == nil || line.AfterLineNumber != nil || !strings.Contains(line.Summary, "删除") {
				t.Errorf("删除行必须只有前值行号并带删除摘要：%+v", line)
			}
		case DefinitionLineContext:
			context++
		default:
			t.Errorf("未知行类型：%+v", line)
		}
	}
	if added != diff.AddedLines || removed != diff.RemovedLines || context == 0 {
		t.Errorf("差异行统计与计数不一致：added=%d removed=%d context=%d %+v", added, removed, context, diff)
	}

	noChange := BuildDefinitionDiff("v1", "v2", before, before, demoDeploymentEvidence("测试无差异"))
	if noChange.State != DataStateCollected || noChange.ChangedLines != 0 || !strings.Contains(noChange.Summary, "没有定义变化") {
		t.Errorf("无差异定义必须明确 0 行变更：%+v", noChange)
	}
	firstVersion := BuildDefinitionDiff("", "v1", "", before, demoDeploymentEvidence("测试首版"))
	if firstVersion.State != DataStateNotCollected || strings.TrimSpace(firstVersion.Reason) == "" || firstVersion.AfterText != before {
		t.Errorf("首版定义必须是 not-collected + 原因，并保留后值文本：%+v", firstVersion)
	}

	// 演示数据：pl-orders v42 相对 v41 必须有真实增删行。
	demo := deploymentDetailForTest(t, NewState(), "dep-orders-42")
	demoDiff := demo.DefinitionDiff
	if demoDiff.ChangedLines != demoDiff.AddedLines+demoDiff.RemovedLines || demoDiff.AddedLines == 0 || demoDiff.RemovedLines == 0 {
		t.Fatalf("pl-orders v42 的定义差异必须同时包含新增与删除：%+v", demoDiff)
	}
	if !strings.Contains(demoDiff.AfterText, "settlement_currency") || !strings.Contains(demoDiff.BeforeText, "fact_orders") {
		t.Errorf("pl-orders 定义差异必须保留真实 SQL 前后文本：%+v", demoDiff)
	}
}

// ---------------------------------------------------------------------------
// 性能关联判定
// ---------------------------------------------------------------------------

func TestDeploymentPerformanceVerdicts(t *testing.T) {
	from := time.Now().Add(-48 * time.Hour).UTC()
	to := time.Now().Add(-24 * time.Hour).UTC()
	sufficientBefore := demoPerformanceWindow("before", "部署前窗口", from, to, 144, float64Pointer(200), float64Pointer(1000), float64Pointer(0.2))
	regressed := demoPerformanceWindow("after", "部署后窗口", to, to.Add(24*time.Hour), 144, float64Pointer(300), float64Pointer(900), float64Pointer(0.3))
	associated := buildPerformanceImpact(sufficientBefore, regressed, demoDeploymentEvidence("测试关联"))
	if associated.Verdict != PerformanceAssociated {
		t.Fatalf("P95 上升 50%% 必须判定为关联：%+v", associated)
	}
	if associated.P95ChangePercent == nil || *associated.P95ChangePercent != 50 {
		t.Errorf("P95 变化百分比计算错误：%+v", associated.P95ChangePercent)
	}
	if !strings.Contains(associated.CausalityNote, "非因果") {
		t.Errorf("性能影响必须声明非因果：%q", associated.CausalityNote)
	}

	stable := buildPerformanceImpact(sufficientBefore, demoPerformanceWindow("after", "部署后窗口", to, to.Add(24*time.Hour), 144, float64Pointer(205), float64Pointer(990), float64Pointer(0.2)), demoDeploymentEvidence("测试不关联"))
	if stable.Verdict != PerformanceNotAssociated {
		t.Fatalf("小幅变化必须判定为不关联：%+v", stable)
	}

	tooFew := buildPerformanceImpact(sufficientBefore, demoPerformanceWindow("after", "部署后窗口", time.Now().Add(-30*time.Minute).UTC(), time.Now().UTC(), 3, float64Pointer(400), float64Pointer(400), float64Pointer(3)), demoDeploymentEvidence("测试样本不足"))
	if tooFew.Verdict != PerformanceInsufficientSamples || strings.TrimSpace(tooFew.Reason) == "" {
		t.Fatalf("样本不足必须给出 insufficient-samples 与原因：%+v", tooFew)
	}
	if !strings.Contains(tooFew.Reason, "低于最低要求") {
		t.Errorf("样本不足原因必须说明最低样本要求：%q", tooFew.Reason)
	}

	empty := buildPerformanceImpact(
		demoPerformanceWindow("before", "部署前窗口", from, to, 0, nil, nil, nil),
		demoPerformanceWindow("after", "部署后窗口", to, to.Add(time.Hour), 0, nil, nil, nil),
		demoDeploymentEvidence("测试空窗口"),
	)
	if empty.State != DataStateNotCollected || empty.Verdict != PerformanceInsufficientSamples {
		t.Fatalf("两个窗口都没有样本时必须 not-collected：%+v", empty)
	}

	// 演示数据：inventory 关联、orders 不关联、payment / archive 样本不足且都带绝对窗口。
	state := NewState()
	associatedDemo := deploymentDetailForTest(t, state, "dep-inventory-7").PerformanceImpact
	if associatedDemo.Verdict != PerformanceAssociated {
		t.Errorf("pl-inventory 必须判定为关联：%+v", associatedDemo)
	}
	for _, impact := range []PerformanceImpact{
		associatedDemo,
		deploymentDetailForTest(t, state, "dep-orders-42").PerformanceImpact,
		deploymentDetailForTest(t, state, "dep-events-23").PerformanceImpact,
	} {
		if impact.Before.From == nil || impact.Before.To == nil || impact.After.From == nil || impact.After.To == nil {
			t.Errorf("性能窗口必须写明绝对时间范围：%+v", impact)
		}
		if impact.Before.SampleCount <= 0 || impact.After.SampleCount <= 0 {
			t.Errorf("性能窗口必须写明样本数：%+v", impact)
		}
		if !strings.Contains(impact.CausalityNote, "非因果") || !strings.Contains(impact.AssociationNote, "样本数均 ≥") {
			t.Errorf("性能影响必须公开判定规则与非因果声明：%+v", impact)
		}
	}
	ordersDemo := deploymentDetailForTest(t, state, "dep-orders-42").PerformanceImpact
	if ordersDemo.Verdict != PerformanceNotAssociated {
		t.Errorf("pl-orders 的部署后窗口不应判定为关联：%+v", ordersDemo)
	}
	paymentDemo := deploymentDetailForTest(t, state, "dep-payment-31").PerformanceImpact
	if paymentDemo.Verdict != PerformanceInsufficientSamples || paymentDemo.After.SampleCount >= DeploymentPerformanceMinSamples {
		t.Errorf("pl-payment 必须是样本不足：%+v", paymentDemo)
	}
	archiveDemo := deploymentDetailForTest(t, state, "dep-archive-19").PerformanceImpact
	if archiveDemo.Verdict != PerformanceInsufficientSamples || archiveDemo.After.SampleCount != 0 {
		t.Errorf("pl-archive 的部署后窗口必须没有样本：%+v", archiveDemo)
	}
}

// ---------------------------------------------------------------------------
// 配置漂移三态
// ---------------------------------------------------------------------------

func TestDeploymentConfigDriftStates(t *testing.T) {
	state := NewState()
	orders, err := state.PipelineConfigDrift("pl-orders")
	if err != nil || orders.State != DataStateCollected || orders.Value == nil {
		t.Fatalf("pl-orders 的漂移必须是 collected：%v %+v", err, orders)
	}
	if orders.Value.DriftDetected || orders.Value.DriftedCount != 0 {
		t.Errorf("pl-orders 不应检测到漂移：%+v", orders.Value)
	}
	if orders.Value.MatchedCount != len(orders.Value.Items) {
		t.Errorf("pl-orders 的所有项都应为一致：%+v", orders.Value)
	}

	events, err := state.PipelineConfigDrift("pl-events")
	if err != nil || events.Value == nil {
		t.Fatalf("读取 pl-events 漂移失败：%v", err)
	}
	if !events.Value.DriftDetected || events.Value.DriftedCount != 1 {
		t.Fatalf("pl-events 必须检测到 1 项漂移：%+v", events.Value)
	}
	parallelism, ok := deploymentFindDriftItem(*events.Value, "spec.parallelism")
	if !ok || parallelism.State != DriftDrifted || parallelism.StateLabel != "已漂移" {
		t.Fatalf("pl-events 的并行度必须标记为已漂移：%+v", parallelism)
	}
	if !strings.Contains(parallelism.Note, "高于") {
		t.Errorf("漂移说明必须指出实际值高于定义值：%q", parallelism.Note)
	}
	if events.Value.NotCollectedCount == 0 {
		t.Errorf("pl-events 必须包含未采集项（不能把未采集当一致）：%+v", events.Value)
	}

	archive, err := state.PipelineConfigDrift("pl-archive")
	if err != nil || archive.Value == nil {
		t.Fatalf("读取 pl-archive 漂移失败：%v", err)
	}
	if archive.Value.MatchedCount != 0 || archive.Value.NotCollectedCount != len(archive.Value.Items) {
		t.Errorf("pl-archive 的漂移项必须全部未采集：%+v", archive.Value)
	}
	if archive.Value.DriftDetected {
		t.Errorf("未采集不能被判定为漂移：%+v", archive.Value)
	}
	if !strings.Contains(archive.Value.Summary, "无法判定") {
		t.Errorf("全部未采集时摘要必须说明无法判定：%q", archive.Value.Summary)
	}

	// 漂移只评估最近已应用部署：pl-inventory 的最新一条是计划中部署。
	inventory, err := state.PipelineConfigDrift("pl-inventory")
	if err != nil || inventory.Value == nil {
		t.Fatalf("读取 pl-inventory 漂移失败：%v", err)
	}
	if inventory.Value.DeploymentID != "dep-inventory-7" {
		t.Errorf("漂移必须评估最近已应用部署，得到 %q", inventory.Value.DeploymentID)
	}
	for _, record := range []Record[ConfigDrift]{orders, events, archive, inventory} {
		if strings.TrimSpace(record.Value.ActualSourceNote) == "" || !strings.Contains(record.Value.ActualSourceNote, DeploymentDemoSource) {
			t.Errorf("漂移必须写明实际运行值来源：%+v", record.Value)
		}
	}
}

// ---------------------------------------------------------------------------
// 回滚证据
// ---------------------------------------------------------------------------

func TestDeploymentRollbackEvidence(t *testing.T) {
	state := NewState()
	orders := deploymentDetailForTest(t, state, "dep-orders-42").Rollback
	if !orders.RequiresApproval {
		t.Error("回滚证据必须固定 requiresApproval=true")
	}
	if !orders.Rollbackable || orders.RecommendedTarget == nil || orders.RecommendedTarget.Version != "v41" || orders.RecommendedTarget.DeploymentID != "dep-orders-41" {
		t.Fatalf("pl-orders 必须可回滚到 v41：%+v", orders)
	}
	if !strings.Contains(orders.RollbackableReason, "验证") || strings.TrimSpace(orders.ExecutionBoundary) == "" {
		t.Errorf("可回滚必须说明依据与执行边界：%+v", orders)
	}
	if !strings.Contains(orders.ExecutionBoundary, "绝不执行") {
		t.Errorf("回滚执行边界必须说明绝不执行：%q", orders.ExecutionBoundary)
	}
	if orders.LastRollback != nil {
		t.Errorf("没有历史回滚时 lastRollback 必须为空：%+v", orders.LastRollback)
	}
	if orders.Impact.State != DataStateCollected || orders.Impact.DownstreamCount <= 0 || len(orders.Impact.ConsumerNames) == 0 {
		t.Errorf("pl-orders 的回滚影响必须复用血缘下游：%+v", orders.Impact)
	}

	archive := deploymentDetailForTest(t, state, "dep-archive-19").Rollback
	if archive.Rollbackable {
		t.Errorf("pl-archive 当前不可回滚：%+v", archive)
	}
	if archive.LastRollback == nil || archive.LastRollback.Result != RollbackResultFailed {
		t.Fatalf("pl-archive 最近一次回滚必须是失败：%+v", archive.LastRollback)
	}
	if !strings.Contains(archive.LastRollback.FailureReason, "404") {
		t.Errorf("失败回滚必须记录失败原因：%q", archive.LastRollback.FailureReason)
	}
	if len(archive.History) != 2 || archive.History[0].Result != RollbackResultFailed || archive.History[1].Result != RollbackResultSucceeded {
		t.Errorf("回滚历史必须按时间从新到旧且包含成功与失败：%+v", archive.History)
	}
	if archive.Impact.State != DataStateNotCollected || strings.TrimSpace(archive.Impact.Reason) == "" {
		t.Errorf("归档链路的目标资产不在血缘图中时影响必须未采集：%+v", archive.Impact)
	}

	payment := deploymentDetailForTest(t, state, "dep-payment-31").Rollback
	if payment.Rollbackable || payment.RecommendedTarget != nil {
		t.Errorf("pl-payment 没有可用回滚目标：%+v", payment)
	}
	if len(payment.Targets) != 1 || payment.Targets[0].Eligible || strings.TrimSpace(payment.Targets[0].Reason) == "" {
		t.Errorf("不可回滚目标必须给出原因：%+v", payment.Targets)
	}
}

// ---------------------------------------------------------------------------
// 回滚申请校验与「永不执行」
// ---------------------------------------------------------------------------

func TestDeploymentRollbackRequestValidationAndNeverExecuted(t *testing.T) {
	state := NewState()
	request, err := state.CreateDeploymentRollbackRequest("dep-orders-42", DeploymentRollbackRequestInput{TargetDeploymentID: "dep-orders-41", Reason: "P95 退化排查：先回到 v41 观察"})
	if err != nil {
		t.Fatalf("登记回滚申请失败：%v", err)
	}
	if !request.RequiresApproval || request.Executed || request.State != DeploymentRollbackRequestPending {
		t.Fatalf("回滚申请必须 requiresApproval=true、executed=false、state=pending：%+v", request)
	}
	if request.TargetDeploymentID != "dep-orders-41" || request.TargetVersion != "v41" || request.CurrentVersion != "v42" {
		t.Errorf("回滚申请版本信息不正确：%+v", request)
	}
	if len(request.RiskNotes) < 3 || strings.TrimSpace(request.Note) == "" || request.Impact.DownstreamCount != deploymentDetailForTest(t, state, "dep-orders-42").Rollback.Impact.DownstreamCount {
		t.Errorf("回滚申请必须带影响范围、风险提示与未执行说明：%+v", request)
	}
	stored := state.DeploymentRollbackRequests()
	if len(stored) != 1 || stored[0].RequestID != request.RequestID {
		t.Errorf("回滚申请必须登记到演示域：%+v", stored)
	}

	invalid := []struct {
		name  string
		id    string
		input DeploymentRollbackRequestInput
	}{
		{"空目标", "dep-orders-42", DeploymentRollbackRequestInput{}},
		{"目标与当前相同", "dep-orders-42", DeploymentRollbackRequestInput{TargetDeploymentID: "dep-orders-42"}},
		{"目标不存在", "dep-orders-42", DeploymentRollbackRequestInput{TargetDeploymentID: "dep-orders-99"}},
		{"目标属于其他链路", "dep-orders-42", DeploymentRollbackRequestInput{TargetDeploymentID: "dep-events-22"}},
		{"目标不可回滚", "dep-payment-31", DeploymentRollbackRequestInput{TargetDeploymentID: "dep-payment-30"}},
		{"原因过长", "dep-orders-42", DeploymentRollbackRequestInput{TargetDeploymentID: "dep-orders-41", Reason: strings.Repeat("回", DeploymentMaxReasonRunes+1)}},
		{"计划中部署", "dep-inventory-8", DeploymentRollbackRequestInput{TargetDeploymentID: "dep-inventory-7"}},
	}
	for _, item := range invalid {
		if _, err := state.CreateDeploymentRollbackRequest(item.id, item.input); !errors.Is(err, ErrDeploymentRequestInvalid) {
			t.Errorf("%s 必须返回 ErrDeploymentRequestInvalid，得到 %v", item.name, err)
		}
	}
	if _, err := state.CreateDeploymentRollbackRequest("dep-does-not-exist", DeploymentRollbackRequestInput{TargetDeploymentID: "dep-orders-41"}); !errors.Is(err, ErrDeploymentUnknown) {
		t.Errorf("未知部署必须返回 ErrDeploymentUnknown，得到 %v", err)
	}
	// 失败的申请不能写入演示域。
	if len(state.DeploymentRollbackRequests()) != 1 {
		t.Errorf("非法申请不应登记：%+v", state.DeploymentRollbackRequests())
	}

	// HTTP 层：201 + not-executed 响应头 + pending 记录。
	server := httptest.NewServer(NewHandler(state, ""))
	defer server.Close()
	response, payload := deploymentPostJSON(t, server, "/api/v1/deployments/dep-events-23/rollback-requests", `{"targetDeploymentId":"dep-events-22","reason":"漂移复核"}`)
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("回滚申请必须返回 201，得到 %d · %s", response.StatusCode, string(payload))
	}
	if response.Header.Get("X-LakeView-Execution") != "not-executed" {
		t.Errorf("回滚申请响应头必须是 not-executed，得到 %q", response.Header.Get("X-LakeView-Execution"))
	}
	var record Record[DeploymentRollbackRequest]
	if err := json.Unmarshal(payload, &record); err != nil {
		t.Fatal(err)
	}
	if record.State != DataStateCollected || record.Value == nil || record.Value.Executed || !record.Value.RequiresApproval || record.Value.State != DeploymentRollbackRequestPending {
		t.Fatalf("回滚申请记录不正确：%+v", record)
	}
	if record.Value.TargetVersion != "v22" {
		t.Errorf("回滚申请目标版本不正确：%+v", record.Value)
	}

	badStatus, _ := deploymentPostJSON(t, server, "/api/v1/deployments/dep-orders-42/rollback-requests", `{"targetDeploymentId":"dep-orders-42"}`)
	if badStatus.StatusCode != http.StatusBadRequest {
		t.Errorf("非法回滚申请必须返回 400，得到 %d", badStatus.StatusCode)
	}
	unknownStatus, _ := deploymentPostJSON(t, server, "/api/v1/deployments/dep-missing/rollback-requests", `{"targetDeploymentId":"dep-orders-41"}`)
	if unknownStatus.StatusCode != http.StatusNotFound {
		t.Errorf("未知部署的回滚申请必须返回 404，得到 %d", unknownStatus.StatusCode)
	}
	var missingRecord Record[DeploymentRollbackRequest]
	if _, payload := deploymentGetJSON(t, server, "/api/v1/deployments/dep-missing", &missingRecord); len(payload) == 0 {
		t.Fatal("未知部署详情必须返回载荷")
	}
	if missingRecord.State != DataStateNotConnected {
		t.Errorf("未知部署详情必须是 not-connected：%+v", missingRecord)
	}
	extraField, _ := deploymentPostJSON(t, server, "/api/v1/deployments/dep-orders-42/rollback-requests", `{"targetDeploymentId":"dep-orders-41","executed":true}`)
	if extraField.StatusCode != http.StatusBadRequest {
		t.Errorf("客户端提交 executed 字段必须被拒绝，得到 %d", extraField.StatusCode)
	}
}

// ---------------------------------------------------------------------------
// 接口状态码与数据状态
// ---------------------------------------------------------------------------

func TestDeploymentEndpointsStatusAndStates(t *testing.T) {
	state := NewState()
	server := httptest.NewServer(NewHandler(state, ""))
	defer server.Close()

	var list Collection[DeploymentSummary]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/pipelines/pl-orders/deployments", &list); status != http.StatusOK {
		t.Fatalf("部署列表必须返回 200，得到 %d", status)
	}
	if list.State != DataStateCollected || len(list.Items) != 4 {
		t.Fatalf("pl-orders 的部署列表不正确：%+v", list)
	}
	var limited Collection[DeploymentSummary]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/pipelines/pl-orders/deployments?limit=2", &limited); status != http.StatusOK || len(limited.Items) != 2 {
		t.Fatalf("limit=2 的部署列表不正确：%d %+v", status, limited)
	}
	for _, limit := range []string{"0", "51", "abc", "-1"} {
		if status, _ := deploymentGetJSON(t, server, "/api/v1/pipelines/pl-orders/deployments?limit="+limit, nil); status != http.StatusBadRequest {
			t.Errorf("limit=%s 必须返回 400，得到 %d", limit, status)
		}
	}
	var missingList Collection[DeploymentSummary]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/pipelines/pl-missing/deployments", &missingList); status != http.StatusNotFound {
		t.Fatalf("未知链路的部署列表必须返回 404，得到 %d", status)
	}
	if missingList.State != DataStateNotConnected || strings.TrimSpace(missingList.Reason) == "" {
		t.Errorf("未知链路的部署列表必须是 not-connected + 原因：%+v", missingList)
	}

	// 已创建但尚无部署历史的链路：返回空集合 / not-collected，而不是 404。
	snapshot, err := state.CreatePipeline(PipelineDraft{Name: "新链路部署空状态", Source: "Kafka", Target: "Iceberg", Parallelism: 4, Checkpoint: "10s"})
	if err != nil {
		t.Fatalf("创建链路失败：%v", err)
	}
	customID := snapshot.Pipelines[0].ID
	var customList Collection[DeploymentSummary]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/pipelines/"+customID+"/deployments", &customList); status != http.StatusOK {
		t.Fatalf("新建链路的部署列表必须返回 200，得到 %d", status)
	}
	if customList.State != DataStateEmpty || len(customList.Items) != 0 || strings.TrimSpace(customList.Reason) == "" {
		t.Errorf("新建链路的部署列表必须是 empty + 原因：%+v", customList)
	}
	var customDrift Record[ConfigDrift]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/pipelines/"+customID+"/config-drift", &customDrift); status != http.StatusOK {
		t.Fatalf("新建链路的配置漂移必须返回 200，得到 %d", status)
	}
	if customDrift.State != DataStateNotCollected || strings.TrimSpace(customDrift.Reason) == "" {
		t.Errorf("新建链路的配置漂移必须是 not-collected + 原因：%+v", customDrift)
	}

	var detail Record[DeploymentDetail]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/deployments/dep-inventory-7", &detail); status != http.StatusOK {
		t.Fatalf("部署详情必须返回 200，得到 %d", status)
	}
	if detail.State != DataStateCollected || detail.Value == nil || detail.Value.Deployment.Version != "v7" {
		t.Fatalf("部署详情载荷不正确：%+v", detail)
	}
	if detail.Value.Artifact.Digest == "" || detail.Value.ConfigDiff.ChangedCount == 0 {
		t.Errorf("部署详情必须包含 Artifact 摘要与配置差异：%+v", detail.Value)
	}
	var missingDetail Record[DeploymentDetail]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/deployments/dep-missing", &missingDetail); status != http.StatusNotFound {
		t.Fatalf("未知部署必须返回 404，得到 %d", status)
	}
	if missingDetail.State != DataStateNotConnected || missingDetail.Value != nil {
		t.Errorf("未知部署必须是 404 + not-connected + 空值：%+v", missingDetail)
	}

	var drift Record[ConfigDrift]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/pipelines/pl-events/config-drift", &drift); status != http.StatusOK {
		t.Fatalf("配置漂移必须返回 200，得到 %d", status)
	}
	if drift.State != DataStateCollected || drift.Value == nil || drift.Value.DriftedCount != 1 {
		t.Fatalf("配置漂移载荷不正确：%+v", drift)
	}
	var missingDrift Record[ConfigDrift]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/pipelines/pl-missing/config-drift", &missingDrift); status != http.StatusNotFound {
		t.Fatalf("未知链路的配置漂移必须返回 404，得到 %d", status)
	}
	if missingDrift.State != DataStateNotConnected {
		t.Errorf("未知链路的配置漂移必须是 not-connected：%+v", missingDrift)
	}
}

// ---------------------------------------------------------------------------
// camelCase 契约与 SSE 隔离
// ---------------------------------------------------------------------------

func TestDeploymentJSONUsesCamelCaseContract(t *testing.T) {
	state := NewState()
	list := deploymentListForTest(t, state, "pl-orders")
	payload, err := json.Marshal(list[0])
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "deploymentSummary",
		"id", "pipelineId", "pipelineName", "assetId", "version", "gitCommit", "gitCommitShort",
		"artifactImage", "artifactDigest", "environment", "environmentLabel", "deployedBy", "deployedAt",
		"approver", "approvedAt", "changeTicket", "status", "driftState", "driftLabel", "driftDetected",
		"configChangedCount", "definitionChangedLines", "performanceVerdict", "performanceVerdictLabel",
		"rollbackable", "schemaChangeCount", "note", "evidence",
	)
	assertNoSnakeCaseKeys(t, decoded, "deploymentSummary")
	status, _ := decoded["status"].(map[string]any)
	requireJSONKeys(t, status, "deploymentSummary.status",
		"planned", "applied", "verified", "stage", "stageLabel", "appliedNotVerified", "summary", "note", "evidence",
	)
	planned, _ := status["planned"].(map[string]any)
	requireJSONKeys(t, planned, "deploymentSummary.status.planned",
		"phase", "phaseLabel", "state", "stateLabel", "at", "by", "note", "evidence",
	)

	detail := deploymentDetailForTest(t, state, "dep-orders-42")
	detailPayload, err := json.Marshal(detail)
	if err != nil {
		t.Fatal(err)
	}
	var decodedDetail map[string]any
	if err := json.Unmarshal(detailPayload, &decodedDetail); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decodedDetail, "deploymentDetail",
		"deployment", "artifact", "configDiff", "definitionDiff", "performanceImpact",
		"rollback", "drift", "schemaChanges", "separationNote", "note", "evidence",
	)
	assertNoSnakeCaseKeys(t, decodedDetail, "deploymentDetail")
	configDiff, _ := decodedDetail["configDiff"].(map[string]any)
	requireJSONKeys(t, configDiff, "deploymentDetail.configDiff",
		"state", "fromVersion", "toVersion", "items", "changedCount", "riskCount",
		"highestRisk", "highestRiskLabel", "secretHandlingNote", "evidence",
	)
	items, _ := configDiff["items"].([]any)
	if len(items) == 0 {
		t.Fatal("配置差异条目不能为空")
	}
	firstItem, _ := items[0].(map[string]any)
	requireJSONKeys(t, firstItem, "deploymentDetail.configDiff.items[0]",
		"field", "label", "category", "categoryLabel", "changeType", "changeTypeLabel",
		"before", "after", "sensitive", "risk", "riskLabel", "riskNote", "evidence",
	)
	definitionDiff, _ := decodedDetail["definitionDiff"].(map[string]any)
	requireJSONKeys(t, definitionDiff, "deploymentDetail.definitionDiff",
		"state", "fromVersion", "toVersion", "beforeText", "afterText", "lines",
		"addedLines", "removedLines", "changedLines", "summary", "note", "evidence",
	)
	lines, _ := definitionDiff["lines"].([]any)
	if len(lines) == 0 {
		t.Fatal("定义差异行不能为空")
	}
	firstLine, _ := lines[0].(map[string]any)
	requireJSONKeys(t, firstLine, "deploymentDetail.definitionDiff.lines[0]",
		"kind", "kindLabel", "beforeLineNumber", "afterLineNumber", "before", "after", "summary",
	)
	performance, _ := decodedDetail["performanceImpact"].(map[string]any)
	requireJSONKeys(t, performance, "deploymentDetail.performanceImpact",
		"state", "verdict", "verdictLabel", "before", "after", "p95ChangePercent",
		"throughputChangePercent", "failureRateChangePoints", "minSamplesPerWindow",
		"p95RegressionThresholdPercent", "throughputDropThresholdPercent",
		"failureRateRiseThresholdPoints", "associationNote", "causalityNote", "evidence",
	)
	window, _ := performance["before"].(map[string]any)
	requireJSONKeys(t, window, "deploymentDetail.performanceImpact.before",
		"label", "labelText", "from", "to", "durationMinutes", "sampleCount",
		"samplingIntervalMinutes", "p95LatencyMs", "throughputPerSecond", "failureRatePercent",
		"window", "evidence",
	)
	rollback, _ := decodedDetail["rollback"].(map[string]any)
	requireJSONKeys(t, rollback, "deploymentDetail.rollback",
		"state", "rollbackable", "rollbackableReason", "requiresApproval", "approvalNote",
		"targets", "recommendedTarget", "history", "impact", "executionBoundary", "note", "evidence",
	)
	drift, _ := decodedDetail["drift"].(map[string]any)
	requireJSONKeys(t, drift, "deploymentDetail.drift",
		"state", "pipelineId", "deploymentId", "version", "environment", "items",
		"matchedCount", "driftedCount", "notCollectedCount", "driftDetected",
		"summary", "actualSourceNote", "note", "evidence",
	)

	request, err := state.CreateDeploymentRollbackRequest("dep-orders-42", DeploymentRollbackRequestInput{TargetDeploymentID: "dep-orders-41", Reason: "契约校验"})
	if err != nil {
		t.Fatal(err)
	}
	requestPayload, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	var decodedRequest map[string]any
	if err := json.Unmarshal(requestPayload, &decodedRequest); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decodedRequest, "deploymentRollbackRequest",
		"requestId", "deploymentId", "pipelineId", "pipelineName", "currentVersion",
		"targetDeploymentId", "targetVersion", "reason", "requestedAt", "requiresApproval",
		"executed", "state", "impact", "riskNotes", "note", "evidence",
	)
	assertNoSnakeCaseKeys(t, decodedRequest, "deploymentRollbackRequest")
}

func TestDeploymentStaysOutOfRealtimeSnapshot(t *testing.T) {
	payload, err := json.Marshal(NewState().Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, leaked := range []string{
		`"deployments"`, `"gitCommit"`, `"configDiff"`, `"definitionDiff"`,
		`"performanceImpact"`, `"rollbackable"`, `"driftState"`, `"appliedNotVerified"`,
		`"rollbackRequests"`, `"artifactDigest"`,
	} {
		if strings.Contains(text, leaked) {
			t.Fatalf("2 秒 SSE 快照不应携带部署域字段 %s", leaked)
		}
	}
}

// ---------------------------------------------------------------------------
// 深拷贝
// ---------------------------------------------------------------------------

func TestDeploymentDeepCopyProtectsDemoState(t *testing.T) {
	state := NewState()
	first := deploymentDetailForTest(t, state, "dep-orders-42")
	first.ConfigDiff.Items[0].After = "mutated"
	first.DefinitionDiff.Lines[0].After = "mutated"
	first.PerformanceImpact.Before.SampleCount = 0
	first.Rollback.Targets[0].Version = "mutated"
	first.Rollback.Impact.ConsumerNames = append(first.Rollback.Impact.ConsumerNames, "mutated")
	first.Drift.Items[0].ActualValue = "mutated"
	if first.SchemaChanges != nil {
		first.SchemaChanges = append(first.SchemaChanges, DeploymentSchemaChange{ChangeRequestID: "mutated"})
	}
	second := deploymentDetailForTest(t, state, "dep-orders-42")
	if second.ConfigDiff.Items[0].After == "mutated" ||
		second.DefinitionDiff.Lines[0].After == "mutated" ||
		second.PerformanceImpact.Before.SampleCount == 0 ||
		second.Rollback.Targets[0].Version == "mutated" ||
		second.Drift.Items[0].ActualValue == "mutated" ||
		len(second.Rollback.Impact.ConsumerNames) != len(first.Rollback.Impact.ConsumerNames)-1 {
		t.Error("部署详情读取必须返回深拷贝")
	}

	list := deploymentListForTest(t, state, "pl-orders")
	list[0].Status.Planned.Note = "mutated"
	again := deploymentListForTest(t, state, "pl-orders")
	if again[0].Status.Planned.Note == "mutated" {
		t.Error("部署列表读取必须返回副本")
	}
}
