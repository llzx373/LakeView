package control

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// schemaEvidenceOf 收集一个资产 Schema 中所有证据块，便于统一断言“全部是 demo”。
func schemaEvidenceOf(schema AssetSchema) map[string]EvidenceMeta {
	evidences := map[string]EvidenceMeta{
		"asset":         schema.Evidence,
		"diff":          schema.Diff.Evidence,
		"compatibility": schema.Compatibility.Evidence,
		"constraints":   schema.Constraints.Evidence,
		"layout":        schema.Layout.Evidence,
		"contract":      schema.Contract.Evidence,
		"requests":      schema.PendingRequests.Evidence,
	}
	for _, version := range schema.History {
		evidences["version."+version.Version] = version.Evidence
	}
	for _, constraint := range schema.Constraints.Items {
		evidences["constraint."+constraint.ID] = constraint.Evidence
	}
	for _, violation := range schema.Contract.Violations {
		evidences["violation."+violation.ID] = violation.Evidence
	}
	for _, request := range schema.PendingRequests.Items {
		evidences["request."+request.ID] = request.Evidence
		if request.Deprecation != nil {
			evidences["request."+request.ID+".deprecation"] = request.Deprecation.Evidence
		}
	}
	return evidences
}

func demoSchemasForTest(t *testing.T) ([]Asset, func(string) (AssetSchema, bool)) {
	t.Helper()
	state := NewState()
	assets := state.Snapshot().Assets
	if len(assets) != 5 {
		t.Fatalf("演示目录应有 5 张资产，得到 %d", len(assets))
	}
	return assets, state.AssetSchemaByID
}

func columnNames(columns []SchemaColumn) []string {
	names := make([]string, len(columns))
	for index, column := range columns {
		names[index] = column.Name
	}
	return names
}

func TestSchemaCompatibilityTableDriven(t *testing.T) {
	cases := []struct {
		name         string
		change       SchemaChange
		wantVerdict  CompatibilityVerdict
		wantBackward bool
		wantForward  bool
		wantBreak    bool
		wantApproval bool
	}{
		{
			name:         "新增可空列完全兼容",
			change:       SchemaChange{Type: SchemaChangeAddColumn, Column: "warehouse_id", After: "LONG NULL", Nullable: true},
			wantVerdict:  CompatibilityFull,
			wantBackward: true,
			wantForward:  true,
		},
		{
			name:         "新增有默认值列完全兼容",
			change:       SchemaChange{Type: SchemaChangeAddColumn, Column: "status", After: "STRING NOT NULL DEFAULT 'created'", Nullable: false, HasDefault: true},
			wantVerdict:  CompatibilityFull,
			wantBackward: true,
			wantForward:  true,
		},
		{
			name:         "新增非空无默认列破坏兼容并要求审批",
			change:       SchemaChange{Type: SchemaChangeAddColumn, Column: "fee_amount", After: "DECIMAL(18,2) NOT NULL"},
			wantVerdict:  CompatibilityBreaking,
			wantBackward: false,
			wantForward:  true,
			wantBreak:    true,
			wantApproval: true,
		},
		{
			name:         "删除列破坏兼容",
			change:       SchemaChange{Type: SchemaChangeDropColumn, Column: "email_hash", Before: "STRING NULL"},
			wantVerdict:  CompatibilityBreaking,
			wantBackward: true,
			wantForward:  false,
			wantBreak:    true,
			wantApproval: true,
		},
		{
			name:         "登记别名的重命名完全兼容",
			change:       SchemaChange{Type: SchemaChangeRenameColumn, Column: "membership_tier", Before: "tier", After: "membership_tier", RenameAlias: true},
			wantVerdict:  CompatibilityFull,
			wantBackward: true,
			wantForward:  true,
		},
		{
			name:         "未登记别名的重命名破坏兼容",
			change:       SchemaChange{Type: SchemaChangeRenameColumn, Column: "membership_tier", Before: "tier", After: "membership_tier"},
			wantVerdict:  CompatibilityBreaking,
			wantBackward: false,
			wantForward:  false,
			wantBreak:    true,
			wantApproval: true,
		},
		{
			name:         "类型放宽向后兼容",
			change:       SchemaChange{Type: SchemaChangeWidenType, Column: "on_hand", Before: "INT", After: "LONG"},
			wantVerdict:  CompatibilityBackward,
			wantBackward: true,
			wantForward:  false,
		},
		{
			name:         "类型收窄破坏兼容",
			change:       SchemaChange{Type: SchemaChangeNarrowType, Column: "amount", Before: "DECIMAL(18,2)", After: "DECIMAL(12,2)"},
			wantVerdict:  CompatibilityBreaking,
			wantBackward: false,
			wantForward:  true,
			wantBreak:    true,
			wantApproval: true,
		},
		{
			name:         "可空放宽需要契约审批但不算破坏",
			change:       SchemaChange{Type: SchemaChangeNullability, Column: "channel", Before: "NOT NULL", After: "NULL", Nullable: true, BeforeNullable: false},
			wantVerdict:  CompatibilityBackward,
			wantBackward: true,
			wantForward:  false,
			wantApproval: true,
		},
		{
			name:         "非空收紧破坏兼容",
			change:       SchemaChange{Type: SchemaChangeNullability, Column: "page_url", Before: "NULL", After: "NOT NULL", Nullable: false, BeforeNullable: true},
			wantVerdict:  CompatibilityBreaking,
			wantBackward: false,
			wantForward:  true,
			wantBreak:    true,
			wantApproval: true,
		},
		{
			name:         "默认值变化完全可读但需要审批",
			change:       SchemaChange{Type: SchemaChangeDefault, Column: "status", Before: "无默认值", After: "'created'", HasDefault: true},
			wantVerdict:  CompatibilityFull,
			wantBackward: true,
			wantForward:  true,
			wantApproval: true,
		},
		{
			name:         "未知变更类型保守判为破坏",
			change:       SchemaChange{Type: SchemaChangeType("reorder-columns"), Column: "order_id"},
			wantVerdict:  CompatibilityBreaking,
			wantBackward: false,
			wantForward:  false,
			wantBreak:    true,
			wantApproval: true,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			assessment := AssessCompatibility([]SchemaChange{testCase.change})
			if assessment.Verdict != testCase.wantVerdict {
				t.Fatalf("verdict = %q，期望 %q（理由：%v）", assessment.Verdict, testCase.wantVerdict, assessment.Reasons)
			}
			if assessment.BackwardCompatible != testCase.wantBackward {
				t.Errorf("backwardCompatible = %v，期望 %v", assessment.BackwardCompatible, testCase.wantBackward)
			}
			if assessment.ForwardCompatible != testCase.wantForward {
				t.Errorf("forwardCompatible = %v，期望 %v", assessment.ForwardCompatible, testCase.wantForward)
			}
			if assessment.Changes[0].Destructive != testCase.wantBreak {
				t.Errorf("destructive = %v，期望 %v", assessment.Changes[0].Destructive, testCase.wantBreak)
			}
			if assessment.RequiresContractApproval != testCase.wantApproval {
				t.Errorf("requiresContractApproval = %v，期望 %v", assessment.RequiresContractApproval, testCase.wantApproval)
			}
			if len(assessment.Reasons) != 1 || strings.TrimSpace(assessment.Reasons[0]) == "" {
				t.Fatalf("每条变更都必须有可读中文理由：%v", assessment.Reasons)
			}
		})
	}
}

func TestCompatibilityVerdictCoversEveryDirection(t *testing.T) {
	cases := []struct {
		destructive bool
		backward    bool
		forward     bool
		want        CompatibilityVerdict
	}{
		{destructive: false, backward: true, forward: true, want: CompatibilityFull},
		{destructive: false, backward: true, forward: false, want: CompatibilityBackward},
		{destructive: false, backward: false, forward: true, want: CompatibilityForward},
		{destructive: false, backward: false, forward: false, want: CompatibilityBreaking},
		{destructive: true, backward: true, forward: true, want: CompatibilityBreaking},
	}
	for _, testCase := range cases {
		got := compatibilityVerdict(testCase.destructive, testCase.backward, testCase.forward)
		if got != testCase.want {
			t.Errorf("compatibilityVerdict(%v, %v, %v) = %q，期望 %q",
				testCase.destructive, testCase.backward, testCase.forward, got, testCase.want)
		}
	}
}

func TestSchemaChangeEnumsAndEmptyAssessment(t *testing.T) {
	for _, changeType := range SchemaChangeTypes() {
		if !changeType.Valid() {
			t.Errorf("变更类型 %q 必须合法", changeType)
		}
	}
	for _, kind := range []SchemaConstraintKind{ConstraintPrimaryKey, ConstraintForeignKey, ConstraintUnique, ConstraintCheck} {
		if !kind.Valid() {
			t.Errorf("约束类型 %q 必须合法", kind)
		}
	}
	for _, transform := range PartitionTransforms() {
		if !transform.Valid() {
			t.Errorf("分区转换 %q 必须合法", transform)
		}
	}
	for _, mode := range ContractEnforceModes() {
		if !mode.Valid() {
			t.Errorf("契约执行模式 %q 必须合法", mode)
		}
	}
	for _, status := range ChangeRequestStatuses() {
		if !status.Valid() {
			t.Errorf("审批状态 %q 必须合法", status)
		}
	}
	for _, verdict := range CompatibilityVerdicts() {
		if !verdict.Valid() {
			t.Errorf("兼容性结论 %q 必须合法", verdict)
		}
	}
	if SchemaConstraintKind("index").Valid() || PartitionTransform("week").Valid() ||
		ContractEnforceMode("block").Valid() || CompatibilityVerdict("unknown").Valid() ||
		SchemaChangeType("reorder").Valid() || ChangeRequestStatus("archived").Valid() {
		t.Fatal("非法枚举值必须被判定为无效")
	}

	empty := AssessCompatibility(nil)
	if empty.Verdict != CompatibilityFull || !empty.BackwardCompatible || !empty.ForwardCompatible {
		t.Fatalf("没有变更时两个方向都应可读：%+v", empty)
	}
	if len(empty.Reasons) != 1 || empty.Reasons[0] == "" {
		t.Fatalf("没有变更时必须给出一条可读理由：%v", empty.Reasons)
	}
}

func TestDiffSchemaColumnsDetectsEveryChangeKind(t *testing.T) {
	previous := []SchemaColumn{
		schemaField("a", "INT", false, ""),
		schemaField("b", "STRING", true, ""),
		schemaField("c", "LONG", true, ""),
		schemaField("d", "STRING", true, ""),
		schemaField("old_name", "STRING", true, ""),
	}
	current := []SchemaColumn{
		schemaField("a", "LONG", false, ""),
		schemaField("b", "STRING", false, ""),
		schemaField("c", "LONG", false, ""),
		schemaField("e", "STRING", true, ""),
		schemaField("new_name", "STRING", true, ""),
	}
	current[2].HasDefault = true
	current[2].DefaultValue = "0"
	changes := DiffSchemaColumns(previous, current, []SchemaRename{{From: "old_name", To: "new_name"}})
	seen := map[SchemaChangeType][]SchemaChange{}
	for _, change := range changes {
		seen[change.Type] = append(seen[change.Type], change)
	}
	for _, want := range []SchemaChangeType{
		SchemaChangeAddColumn, SchemaChangeDropColumn, SchemaChangeRenameColumn,
		SchemaChangeWidenType, SchemaChangeNullability, SchemaChangeDefault,
	} {
		if _, ok := seen[want]; !ok {
			t.Fatalf("差异缺少 %q 变更：%+v", want, changes)
		}
	}
	if got := seen[SchemaChangeAddColumn][0]; got.Column != "e" || got.After == "" {
		t.Errorf("新增列记录不完整：%+v", got)
	}
	if got := seen[SchemaChangeDropColumn][0]; got.Column != "d" || got.Before == "" {
		t.Errorf("删除列记录不完整：%+v", got)
	}
	if got := seen[SchemaChangeRenameColumn][0]; got.Before != "old_name" || got.After != "new_name" {
		t.Errorf("重命名记录不完整：%+v", got)
	}
	if got := seen[SchemaChangeWidenType][0]; got.Column != "a" {
		t.Errorf("类型放宽记录不正确：%+v", got)
	}
	nullabilityByColumn := map[string]SchemaChange{}
	for _, change := range seen[SchemaChangeNullability] {
		nullabilityByColumn[change.Column] = change
	}
	if got, ok := nullabilityByColumn["b"]; !ok || got.Nullable {
		t.Errorf("可空性收紧记录不正确：%+v", nullabilityByColumn)
	}
	if got := seen[SchemaChangeDefault][0]; got.Column != "c" || !got.HasDefault {
		t.Errorf("默认值变更记录不正确：%+v", got)
	}

	assessment := AssessCompatibility(changes)
	if assessment.Verdict != CompatibilityBreaking {
		t.Fatalf("混合变更包含删除与收紧，必须判为不兼容：%+v", assessment)
	}
	for _, change := range assessment.Changes {
		if change.Type == SchemaChangeDropColumn || change.Type == SchemaChangeRenameColumn || change.Type == SchemaChangeNullability {
			if !change.Destructive {
				t.Errorf("破坏性变更必须回填 destructive：%+v", change)
			}
		}
	}
}

func TestDiffSchemaColumnsWithoutRenameHintIsConservative(t *testing.T) {
	previous := []SchemaColumn{schemaField("tier", "STRING", true, "")}
	current := []SchemaColumn{schemaField("membership_tier", "STRING", true, "")}
	changes := DiffSchemaColumns(previous, current, nil)
	types := map[SchemaChangeType]bool{}
	for _, change := range changes {
		types[change.Type] = true
	}
	if types[SchemaChangeRenameColumn] {
		t.Fatal("没有别名登记时不能推断为重命名")
	}
	if !types[SchemaChangeAddColumn] || !types[SchemaChangeDropColumn] {
		t.Fatalf("未登记的重命名必须表现为删除 + 新增：%+v", changes)
	}
	if AssessCompatibility(changes).Verdict != CompatibilityBreaking {
		t.Fatal("未登记的重命名必须被保守判为不兼容")
	}
}

func TestClassifyTypeEvolutionIsConservative(t *testing.T) {
	cases := []struct {
		before string
		after  string
		want   SchemaChangeType
	}{
		{"INT", "LONG", SchemaChangeWidenType},
		{"BIGINT", "INT", SchemaChangeNarrowType},
		{"INT", "INT", SchemaChangeNarrowType},
		{"FLOAT", "DOUBLE", SchemaChangeWidenType},
		{"DOUBLE", "FLOAT", SchemaChangeNarrowType},
		{"DECIMAL(12,2)", "DECIMAL(18,2)", SchemaChangeWidenType},
		{"DECIMAL(18,2)", "DECIMAL(18,1)", SchemaChangeNarrowType},
		{"DECIMAL(18,2)", "DECIMAL(12,2)", SchemaChangeNarrowType},
		{"VARCHAR(10)", "VARCHAR(20)", SchemaChangeWidenType},
		{"VARCHAR(20)", "VARCHAR(10)", SchemaChangeNarrowType},
		{"STRING", "LONG", SchemaChangeNarrowType},
		{"STRUCT<…>", "STRUCT<…>", SchemaChangeNarrowType},
		{"LONG", "DECIMAL(18,2)", SchemaChangeNarrowType},
	}
	for _, testCase := range cases {
		if got := classifyTypeEvolution(testCase.before, testCase.after); got != testCase.want {
			t.Errorf("classifyTypeEvolution(%q, %q) = %q，期望 %q", testCase.before, testCase.after, got, testCase.want)
		}
	}
}

func TestDemoAssetSchemasCoverEveryRoadmapField(t *testing.T) {
	assets, schemaFor := demoSchemasForTest(t)
	for _, asset := range assets {
		schema, ok := schemaFor(asset.ID)
		if !ok {
			t.Fatalf("资产 %q 缺少 Schema 明细", asset.ID)
		}
		if schema.AssetID != asset.ID {
			t.Fatalf("schema.assetId = %q，期望 %q", schema.AssetID, asset.ID)
		}
		if schema.CurrentVersion.Version == "" || len(schema.CurrentVersion.Columns) == 0 {
			t.Fatalf("资产 %q 缺少当前版本或字段快照：%+v", asset.ID, schema.CurrentVersion)
		}
		if len(schema.History) < 2 {
			t.Fatalf("资产 %q 的历史版本不足以计算差异：%+v", asset.ID, schema.History)
		}
		if schema.History[0].Version != schema.CurrentVersion.Version {
			t.Fatalf("历史版本首项必须等于当前版本：%q / %q", schema.History[0].Version, schema.CurrentVersion.Version)
		}
		if schema.Diff.ToVersion != schema.CurrentVersion.Version {
			t.Fatalf("差异目标版本必须是当前版本：%q / %q", schema.Diff.ToVersion, schema.CurrentVersion.Version)
		}
		if schema.Diff.FromVersion != schema.History[1].Version {
			t.Fatalf("差异基线版本必须是上一版本：%q / %q", schema.Diff.FromVersion, schema.History[1].Version)
		}
		if len(schema.Diff.Changes) == 0 {
			t.Fatalf("资产 %q 的当前版本必须有可展示的差异", asset.ID)
		}
		if !schema.Compatibility.Verdict.Valid() {
			t.Fatalf("资产 %q 的兼容性结论非法：%q", asset.ID, schema.Compatibility.Verdict)
		}
		if len(schema.Compatibility.Changes) != len(schema.Diff.Changes) {
			t.Fatalf("资产 %q 的兼容性判定必须覆盖全部差异：%d / %d",
				asset.ID, len(schema.Compatibility.Changes), len(schema.Diff.Changes))
		}
		for index, reason := range schema.Compatibility.Reasons {
			if strings.TrimSpace(reason) == "" {
				t.Fatalf("资产 %q 的第 %d 条兼容性理由为空", asset.ID, index)
			}
		}

		for _, constraint := range schema.Constraints.Items {
			if !constraint.Kind.Valid() {
				t.Errorf("资产 %q 的约束类型非法：%q", asset.ID, constraint.Kind)
			}
			if len(constraint.Columns) == 0 {
				t.Errorf("资产 %q 的约束缺少列：%+v", asset.ID, constraint)
			}
			if constraint.Kind == ConstraintForeignKey && (constraint.ReferencedTable == "" || len(constraint.ReferencedColumns) == 0) {
				t.Errorf("资产 %q 的外键约束缺少被引用表/列：%+v", asset.ID, constraint)
			}
		}
		for _, field := range schema.Layout.PartitionFields {
			if !field.Transform.Valid() || !field.Kind.Valid() || strings.TrimSpace(field.SourceColumn) == "" {
				t.Errorf("资产 %q 的布局字段非法：%+v", asset.ID, field)
			}
			if field.Transform.RequiresParameter() && field.TransformParameter <= 0 {
				t.Errorf("资产 %q 的 %q 转换缺少参数：%+v", asset.ID, field.Transform, field)
			}
			if !field.Transform.RequiresParameter() && field.TransformParameter != 0 {
				t.Errorf("资产 %q 的 %q 转换不应带参数：%+v", asset.ID, field.Transform, field)
			}
		}
		for _, order := range schema.Layout.SortOrders {
			if !order.Direction.Valid() || !order.NullOrder.Valid() || strings.TrimSpace(order.Column) == "" {
				t.Errorf("资产 %q 的排序键非法：%+v", asset.ID, order)
			}
		}
		if schema.Contract.Collected {
			if !schema.Contract.Policy.EnforceMode.Valid() {
				t.Errorf("资产 %q 的契约执行模式非法：%q", asset.ID, schema.Contract.Policy.EnforceMode)
			}
			if schema.Contract.Policy.Owner == "" {
				t.Errorf("资产 %q 的契约缺少负责人", asset.ID)
			}
		} else if len(schema.Contract.Violations) != 0 {
			t.Errorf("资产 %q 未采集契约时不能自带违反记录", asset.ID)
		}
		for _, violation := range schema.Contract.Violations {
			if violation.ID == "" || violation.Rule == "" || violation.Column == "" {
				t.Errorf("资产 %q 的违反记录不完整：%+v", asset.ID, violation)
			}
			if !violation.SampleRedacted {
				t.Errorf("资产 %q 的违反样例外泄风险：样例必须标记脱敏", asset.ID)
			}
		}
		for _, request := range schema.PendingRequests.Items {
			if !request.Status.Valid() {
				t.Errorf("资产 %q 的变更申请状态非法：%q", asset.ID, request.Status)
			}
			if request.DownstreamTotal > 0 && request.DownstreamConfirmations > request.DownstreamTotal {
				t.Errorf("资产 %q 的下游确认数超过总数：%+v", asset.ID, request)
			}
			if request.Deprecation != nil && (request.Deprecation.Start == nil || request.Deprecation.End == nil) {
				t.Errorf("资产 %q 的弃用周期缺少起止时间：%+v", asset.ID, request.Deprecation)
			}
			for _, change := range request.Changes {
				if !change.Type.Valid() {
					t.Errorf("资产 %q 的变更申请包含非法变更类型：%q", asset.ID, change.Type)
				}
			}
		}

		for name, evidence := range schemaEvidenceOf(schema) {
			assertDemoCatalogEvidence(t, asset.ID+"."+name, evidence)
		}

		payload, err := json.Marshal(schema)
		if err != nil {
			t.Fatal(err)
		}
		var decoded map[string]any
		if err := json.Unmarshal(payload, &decoded); err != nil {
			t.Fatal(err)
		}
		requireJSONKeys(t, decoded, "schema", "assetId", "currentVersion", "history", "diff", "compatibility",
			"constraints", "layout", "contract", "pendingRequests", "evidence")
		current, _ := decoded["currentVersion"].(map[string]any)
		requireJSONKeys(t, current, "schema.currentVersion", "version", "effectiveAt", "changeTask", "changedBy",
			"changeReason", "contractStatus", "defaultsCollected", "statisticsCollected", "columns", "renames", "evidence")
		diff, _ := decoded["diff"].(map[string]any)
		requireJSONKeys(t, diff, "schema.diff", "fromVersion", "toVersion", "changes", "evidence")
		compatibility, _ := decoded["compatibility"].(map[string]any)
		requireJSONKeys(t, compatibility, "schema.compatibility", "verdict", "backwardCompatible", "forwardCompatible",
			"requiresContractApproval", "reasons", "changes", "evidence")
		constraints, _ := decoded["constraints"].(map[string]any)
		requireJSONKeys(t, constraints, "schema.constraints", "collected", "items", "evidence")
		layout, _ := decoded["layout"].(map[string]any)
		requireJSONKeys(t, layout, "schema.layout", "collected", "partitionFields", "clusterKeys", "sortOrders", "evidence")
		contract, _ := decoded["contract"].(map[string]any)
		requireJSONKeys(t, contract, "schema.contract", "collected", "policy", "violations", "evidence")
		policy, _ := contract["policy"].(map[string]any)
		requireJSONKeys(t, policy, "schema.contract.policy", "enforceMode", "owner", "violationsLast7d",
			"rejectedRecords", "sampleViolation", "sampleRedaction")
		requests, _ := decoded["pendingRequests"].(map[string]any)
		requireJSONKeys(t, requests, "schema.pendingRequests", "collected", "items", "evidence")
	}
}

func TestDemoSchemaTopLevelColumnsMatchAssetModel(t *testing.T) {
	assets, schemaFor := demoSchemasForTest(t)
	for _, asset := range assets {
		schema, ok := schemaFor(asset.ID)
		if !ok {
			t.Fatalf("资产 %q 缺少 Schema 明细", asset.ID)
		}
		want := make([]string, len(asset.SchemaFields))
		for index, field := range asset.SchemaFields {
			want[index] = field.Name
		}
		got := columnNames(schema.CurrentVersion.Columns)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("资产 %q 的当前版本字段 %v 与资产模型 %v 不一致", asset.ID, got, want)
		}
		for index, column := range schema.CurrentVersion.Columns {
			if column.Type != asset.SchemaFields[index].Type {
				t.Errorf("资产 %q 字段 %q 的类型 %q 与资产模型 %q 不一致",
					asset.ID, column.Name, column.Type, asset.SchemaFields[index].Type)
			}
			if column.Nullable != asset.SchemaFields[index].Nullable {
				t.Errorf("资产 %q 字段 %q 的可空性与资产模型不一致", asset.ID, column.Name)
			}
		}
	}
}

func TestDemoAssetSchemasStayDistinct(t *testing.T) {
	assets, schemaFor := demoSchemasForTest(t)
	fingerprints := map[string]string{}
	versions := map[string]string{}
	nested := 0
	partitioned := 0
	unenforced := 0
	contractViolations := 0
	linkedIncidents := 0
	breaking := 0
	backward := 0
	uncollectedSections := 0
	for _, asset := range assets {
		schema, ok := schemaFor(asset.ID)
		if !ok {
			t.Fatalf("资产 %q 缺少 Schema 明细", asset.ID)
		}
		payload, err := json.Marshal(schema)
		if err != nil {
			t.Fatal(err)
		}
		fingerprints[string(payload)] = asset.ID
		versions[schema.CurrentVersion.Version] = asset.ID
		if schema.Compatibility.Verdict == CompatibilityBreaking {
			breaking++
		}
		if schema.Compatibility.Verdict == CompatibilityBackward {
			backward++
		}
		if !schema.Layout.Collected || !schema.Constraints.Collected || !schema.Contract.Collected || !schema.PendingRequests.Collected {
			uncollectedSections++
		}
		for _, column := range schema.CurrentVersion.Columns {
			if len(column.Children) > 0 {
				nested++
				for _, child := range column.Children {
					if len(child.Children) > 0 {
						nested++
					}
				}
			}
		}
		for _, field := range schema.Layout.PartitionFields {
			if field.Transform.RequiresParameter() {
				partitioned++
			}
		}
		for _, constraint := range schema.Constraints.Items {
			if !constraint.Enforced {
				unenforced++
			}
		}
		if len(schema.Contract.Violations) > 0 {
			contractViolations++
		}
		for _, violation := range schema.Contract.Violations {
			if violation.QualityIncidentID != "" || violation.PipelineFailureID != "" {
				linkedIncidents++
			}
		}
	}
	if len(fingerprints) != len(assets) {
		t.Fatalf("5 张资产的 Schema 必须互不相同：%v", fingerprints)
	}
	if len(versions) != len(assets) {
		t.Fatalf("5 张资产的 Schema 版本号必须互不相同：%v", versions)
	}
	if nested < 3 {
		t.Errorf("演示数据至少要有嵌套字段（含 ARRAY<STRUCT> 层级），当前 %d", nested)
	}
	if partitioned == 0 {
		t.Error("演示数据至少要有带参数的分区转换（bucket/truncate）")
	}
	if unenforced == 0 {
		t.Error("演示数据至少要有声明但未强制执行的约束")
	}
	if contractViolations == 0 {
		t.Error("演示数据至少要有契约违反记录")
	}
	if linkedIncidents == 0 {
		t.Error("演示数据至少要有一条违反记录关联质量事故或链路失败 ID")
	}
	if breaking == 0 || backward == 0 {
		t.Errorf("兼容性判定必须覆盖不兼容与向后兼容，当前 breaking=%d backward=%d", breaking, backward)
	}
	if uncollectedSections == 0 {
		t.Error("演示数据必须覆盖“未采集”区块（外部目录或视图）")
	}
}

func TestAssetSchemaJSONUsesCamelCase(t *testing.T) {
	_, schemaFor := demoSchemasForTest(t)
	schema, ok := schemaFor("payment")
	if !ok {
		t.Fatal("payment 缺少 Schema 明细")
	}
	payload, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, want := range []string{
		`"verdict":"full"`,
		`"backwardCompatible":true`,
		`"forwardCompatible":true`,
		`"requiresContractApproval":false`,
		`"enforceMode":"reject"`,
		`"qualityIncidentId":"qi-payment-channel-null-20261128"`,
		`"pipelineFailureId":"pl-payment-failure-20261128"`,
		`"sourceColumn":"settled_at"`,
		`"transform":"month"`,
		`"renames":[]`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("Schema JSON 缺少 %s：%s", want, text)
		}
	}
	var decoded any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	assertNoSnakeCaseKeys(t, decoded, "schema")
}

func TestAssetSchemaStaysOutOfRealtimeSnapshot(t *testing.T) {
	state := NewState()
	payload, err := json.Marshal(state.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, leaked := range []string{
		`"compatibility"`, `"constraints"`, `"partitionFields"`, `"clusterKeys"`,
		`"sortOrders"`, `"pendingRequests"`, `"enforceMode"`, `"referencedTable"`,
		`"sampleViolation"`, `"backwardCompatible"`,
	} {
		if strings.Contains(text, leaked) {
			t.Fatalf("2 秒 SSE 快照不应携带 Schema 明细字段 %s：%s", leaked, text)
		}
	}
}

func TestAssetSchemaHandlerReturnsRecordEnvelope(t *testing.T) {
	server := httptest.NewServer(NewHandler(NewState(), ""))
	defer server.Close()

	response, err := http.Get(server.URL + "/api/v1/assets/orders/schema")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("已知资产应返回 200，得到 %d", response.StatusCode)
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	var record Record[AssetSchema]
	if err := json.Unmarshal(body, &record); err != nil {
		t.Fatal(err)
	}
	if record.State != DataStateCollected || !record.HasData() || record.Value == nil {
		t.Fatalf("已知资产应返回 collected Schema：%s", body)
	}
	if record.Value.AssetID != "orders" || record.Value.CurrentVersion.Version != "v18" {
		t.Fatalf("Schema 内容与 orders 不匹配：%+v", record.Value)
	}
	if record.Value.Compatibility.Verdict != CompatibilityFull {
		t.Fatalf("orders 的新增可空列应为完全兼容：%+v", record.Value.Compatibility)
	}
	if record.Evidence.Origin != OriginDemo || record.Evidence.Source != "内置演示目录" {
		t.Fatalf("Schema 证据必须标注内置演示目录：%+v", record.Evidence)
	}
	if record.ObservedAt != nil {
		t.Fatalf("演示 Schema 不得声明观测时间：%v", record.ObservedAt)
	}
	if !strings.Contains(string(body), `"pendingRequests"`) || !strings.Contains(string(body), `"children"`) {
		t.Fatalf("Schema 响应必须包含待审批变更与嵌套字段：%s", body)
	}
}

func TestAssetSchemaHandlerMarksUnknownAssetNotConnected(t *testing.T) {
	server := httptest.NewServer(NewHandler(NewState(), ""))
	defer server.Close()

	response, err := http.Get(server.URL + "/api/v1/assets/missing/schema")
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
	var record Record[AssetSchema]
	if err := json.Unmarshal(body, &record); err != nil {
		t.Fatal(err)
	}
	if record.State != DataStateNotConnected {
		t.Fatalf("未知资产必须是 not-connected，得到 %q：%s", record.State, body)
	}
	if record.Value != nil || record.HasData() {
		t.Fatalf("未知资产不得返回 Schema 内容：%s", body)
	}
	if !strings.Contains(record.Reason, "missing") || !strings.Contains(record.Reason, "当前目录") {
		t.Fatalf("404 原因必须说明该资产不在当前目录：%q", record.Reason)
	}
	assertDemoCatalogEvidence(t, "unknown.schema", record.Evidence)
}

func TestAssetSchemaByIDReturnsClone(t *testing.T) {
	state := NewState()
	first, ok := state.AssetSchemaByID("orders")
	if !ok {
		t.Fatal("orders 缺少 Schema 明细")
	}
	first.CurrentVersion.Columns[0].Name = "hacked"
	first.History[1].Columns = nil
	first.Compatibility.Reasons = append(first.Compatibility.Reasons, "hacked")
	first.Constraints.Items[0].Columns[0] = "hacked"
	first.Contract.Violations = append(first.Contract.Violations, ContractViolation{ID: "hacked"})

	second, ok := state.AssetSchemaByID("orders")
	if !ok {
		t.Fatal("orders 缺少 Schema 明细")
	}
	if second.CurrentVersion.Columns[0].Name != "order_id" {
		t.Fatalf("返回的 Schema 必须深拷贝，当前列名被污染：%q", second.CurrentVersion.Columns[0].Name)
	}
	if len(second.History[1].Columns) == 0 {
		t.Fatal("历史版本字段快照必须深拷贝")
	}
	if len(second.Compatibility.Reasons) != 1 {
		t.Fatalf("兼容性理由必须深拷贝：%v", second.Compatibility.Reasons)
	}
	if second.Constraints.Items[0].Columns[0] != "order_id" {
		t.Fatalf("约束列必须深拷贝：%v", second.Constraints.Items[0].Columns)
	}
	if len(second.Contract.Violations) != 0 {
		t.Fatalf("违反记录必须深拷贝：%+v", second.Contract.Violations)
	}
	if _, ok := state.AssetSchemaByID("missing"); ok {
		t.Fatal("未知资产不能返回 Schema 明细")
	}
}
