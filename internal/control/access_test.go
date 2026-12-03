package control

import (
	"encoding/json"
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

func demoAccessDomainForTest(t *testing.T, state *State, assetID string) *assetAccessDomain {
	t.Helper()
	domain, ok := state.access[assetID]
	if !ok {
		t.Fatalf("资产 %q 的权限演示数据应存在", assetID)
	}
	return domain
}

func assertDemoAccessEvidence(t *testing.T, name string, meta EvidenceMeta) {
	t.Helper()
	if !meta.Valid() || meta.Origin != OriginDemo {
		t.Errorf("%s 必须是合法的 demo 证据：%+v", name, meta)
	}
	if meta.Source != "内置权限演示数据" {
		t.Errorf("%s 的 source 必须写明内置权限演示数据，得到 %q", name, meta.Source)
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

func accessGrantRow(grants []EffectiveGrant, level AccessObjectLevel, object string, privilege AccessPrivilege) (EffectiveGrant, bool) {
	for _, grant := range grants {
		if grant.ObjectLevel == level && grant.Object == object && grant.Privilege == privilege {
			return grant, true
		}
	}
	return EffectiveGrant{}, false
}

func accessTimeForTest(t *testing.T, raw string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		t.Fatalf("时间字面量非法：%v", err)
	}
	return parsed
}

// ---------------------------------------------------------------------------
// 有效权限解析
// ---------------------------------------------------------------------------

func TestResolveEffectiveGrantsInheritanceAndMerging(t *testing.T) {
	now := time.Now()
	user := accessGrantee(GranteeUser, "alice")
	subject := AccessSubject{Grantee: user, MemberOf: []Grantee{
		accessGrantee(GranteeGroup, "analysts"),
		accessGrantee(GranteeRole, "data-analyst"),
		accessGrantee(GranteeGroup, "pii-readers"),
	}}
	directive := func(grantee Grantee, level AccessObjectLevel, object string, privilege AccessPrivilege, source AccessGrantSource, deny bool, tag string) GrantDirective {
		return GrantDirective{
			Grantee: grantee, ObjectLevel: level, Object: object, Privilege: privilege,
			Source: source, Deny: deny, Tag: tag, GrantedBy: "授权人", GrantedAt: &now,
		}
	}

	t.Run("direct", func(t *testing.T) {
		grants := ResolveEffectiveGrants(subject, []GrantDirective{
			directive(user, AccessLevelTable, "lakeview.ods.orders", PrivilegeSelect, GrantSourceDirect, false, ""),
		})
		if len(grants) != 1 {
			t.Fatalf("直接授权应得到 1 行，得到 %d", len(grants))
		}
		grant := grants[0]
		if !grant.Allowed || grant.ExplicitDeny || grant.Source != GrantSourceDirect {
			t.Fatalf("直接授权应生效且来源为 direct：%+v", grant)
		}
		if len(grant.SourcePath) != 1 || grant.SourcePath[0] != "user:alice" {
			t.Fatalf("直接授权路径应只包含主体本身，得到 %v", grant.SourcePath)
		}
		if grant.GrantedBy != "授权人" || grant.GrantedAt == nil {
			t.Fatalf("有效权限必须保留授予人与授予时间：%+v", grant)
		}
	})

	t.Run("group and role inheritance", func(t *testing.T) {
		grants := ResolveEffectiveGrants(subject, []GrantDirective{
			directive(accessGrantee(GranteeGroup, "analysts"), AccessLevelTable, "lakeview.ods.orders", PrivilegeSelect, GrantSourceGroup, false, ""),
			directive(accessGrantee(GranteeRole, "data-analyst"), AccessLevelSchema, "lakeview.ods", PrivilegeSelect, GrantSourceRole, false, ""),
		})
		tableGrant, ok := accessGrantRow(grants, AccessLevelTable, "lakeview.ods.orders", PrivilegeSelect)
		if !ok || !tableGrant.Allowed || tableGrant.Source != GrantSourceGroup {
			t.Fatalf("组继承应解析为 group 来源：%+v", grants)
		}
		if len(tableGrant.SourcePath) != 2 || tableGrant.SourcePath[0] != "group:analysts" || tableGrant.SourcePath[1] != "user:alice" {
			t.Fatalf("组继承路径应从授权主体到实际主体，得到 %v", tableGrant.SourcePath)
		}
		schemaGrant, ok := accessGrantRow(grants, AccessLevelSchema, "lakeview.ods", PrivilegeSelect)
		if !ok || schemaGrant.Source != GrantSourceRole {
			t.Fatalf("角色继承应解析为 role 来源：%+v", grants)
		}
	})

	t.Run("tag policy", func(t *testing.T) {
		grants := ResolveEffectiveGrants(subject, []GrantDirective{
			directive(accessGrantee(GranteeGroup, "pii-readers"), AccessLevelColumn, "lakeview.ods.orders.customer_id", PrivilegeSelect, GrantSourceTagPolicy, false, "pii"),
		})
		grant, ok := accessGrantRow(grants, AccessLevelColumn, "lakeview.ods.orders.customer_id", PrivilegeSelect)
		if !ok || grant.Source != GrantSourceTagPolicy {
			t.Fatalf("标签策略授权应解析为 tag-policy 来源：%+v", grants)
		}
		if len(grant.SourcePath) != 3 || grant.SourcePath[0] != "tag:pii" || grant.SourcePath[1] != "group:pii-readers" || grant.SourcePath[2] != "user:alice" {
			t.Fatalf("标签策略路径应带标签与继承链，得到 %v", grant.SourcePath)
		}
		if grant.Sources[0].Tag != "pii" {
			t.Fatalf("来源清单必须保留标签，得到 %q", grant.Sources[0].Tag)
		}
	})

	t.Run("multiple sources merge into one row", func(t *testing.T) {
		grants := ResolveEffectiveGrants(subject, []GrantDirective{
			directive(accessGrantee(GranteeGroup, "analysts"), AccessLevelTable, "lakeview.ods.orders", PrivilegeSelect, GrantSourceGroup, false, ""),
			directive(accessGrantee(GranteeRole, "data-analyst"), AccessLevelTable, "lakeview.ods.orders", PrivilegeSelect, GrantSourceRole, false, ""),
		})
		if len(grants) != 1 {
			t.Fatalf("同名权限多来源必须合并为 1 行，得到 %d", len(grants))
		}
		grant := grants[0]
		if !grant.Allowed || len(grant.Sources) != 2 {
			t.Fatalf("合并结果应保留两条来源：%+v", grant)
		}
		if grant.Source != GrantSourceRole {
			t.Fatalf("合并后主来源应按 direct > role > group 选择，得到 %q", grant.Source)
		}
	})

	t.Run("deny wins over allow", func(t *testing.T) {
		grants := ResolveEffectiveGrants(subject, []GrantDirective{
			directive(accessGrantee(GranteeGroup, "analysts"), AccessLevelTable, "lakeview.ods.orders", PrivilegeAll, GrantSourceGroup, false, ""),
			directive(accessGrantee(GranteeRole, "data-analyst"), AccessLevelTable, "lakeview.ods.orders", PrivilegeSelect, GrantSourceRole, true, ""),
		})
		if len(grants) != len(AccessPrivileges()) {
			t.Fatalf("all 应展开为 %d 条具体权限，得到 %d", len(AccessPrivileges()), len(grants))
		}
		selectGrant, ok := accessGrantRow(grants, AccessLevelTable, "lakeview.ods.orders", PrivilegeSelect)
		if !ok {
			t.Fatal("展开后应包含 select")
		}
		if !selectGrant.ExplicitDeny || selectGrant.Allowed {
			t.Fatalf("deny 必须优先于 allow：%+v", selectGrant)
		}
		if len(selectGrant.Sources) != 2 {
			t.Fatalf("deny 行应保留 allow 与 deny 两条来源：%+v", selectGrant.Sources)
		}
		if selectGrant.Source != GrantSourceRole {
			t.Fatalf("存在 deny 时应展示 deny 来源，得到 %q", selectGrant.Source)
		}
		insertGrant, ok := accessGrantRow(grants, AccessLevelTable, "lakeview.ods.orders", PrivilegeInsert)
		if !ok || !insertGrant.Allowed || insertGrant.ExplicitDeny {
			t.Fatalf("未被 deny 的权限应保持生效：%+v", insertGrant)
		}
	})

	t.Run("unrelated and invalid directives are ignored", func(t *testing.T) {
		grants := ResolveEffectiveGrants(subject, []GrantDirective{
			directive(accessGrantee(GranteeGroup, "other-group"), AccessLevelTable, "lakeview.ods.orders", PrivilegeSelect, GrantSourceGroup, false, ""),
			directive(accessGrantee(GranteeRole, "data-analyst"), AccessLevelTable, "lakeview.ods.orders", AccessPrivilege("read"), GrantSourceRole, false, ""),
		})
		if len(grants) != 0 {
			t.Fatalf("无关主体与非法权限不应产生有效授权：%+v", grants)
		}
	})
}

func TestDemoEffectiveGrantsContainExplicitDenyAndInheritance(t *testing.T) {
	state := NewState()
	orders := demoAccessDomainForTest(t, state, "orders")
	grants := orders.access.EffectiveGrants.Items
	if orders.access.EffectiveGrants.State != DataStateCollected || len(grants) == 0 {
		t.Fatalf("orders 有效权限应为已采集：%+v", orders.access.EffectiveGrants)
	}
	deniedCount, tagPolicyCount := 0, 0
	for _, grant := range grants {
		if grant.ExplicitDeny {
			deniedCount++
		}
		for _, origin := range grant.Sources {
			if origin.Source == GrantSourceTagPolicy {
				tagPolicyCount++
			}
		}
	}
	if deniedCount == 0 {
		t.Fatal("orders 演示数据必须包含显式 deny")
	}
	if tagPolicyCount == 0 {
		t.Fatal("orders 演示数据必须包含标签策略来源")
	}
	customerGrant, ok := accessGrantRow(grants, AccessLevelColumn, "lakeview.ods.fact_orders.customer_id", PrivilegeSelect)
	if !ok {
		t.Fatal("orders 演示数据必须包含 customer_id 列级授权")
	}
	if !customerGrant.ExplicitDeny {
		t.Fatalf("orders 的 customer_id 列级 select 应被 deny 覆盖：%+v", customerGrant)
	}
}

// ---------------------------------------------------------------------------
// 策略三态
// ---------------------------------------------------------------------------

func TestPolicyStatesDistinguishNotConfiguredFromNotCollected(t *testing.T) {
	evidence := demoAccessEvidence("策略三态测试")
	configured := newConfiguredPolicyFamily([]RowFilterPolicy{{Name: "r", Enforced: true, AppliesTo: []string{}}}, evidence)
	declared := newConfiguredPolicyFamily([]RowFilterPolicy{{Name: "d", Enforced: false, AppliesTo: []string{}}}, evidence)
	notConfigured := newNotConfiguredPolicyFamily[RowFilterPolicy]("已确认未配置", evidence)
	notCollected := newNotCollectedPolicyFamily[RowFilterPolicy]("尚未采集", evidence)

	cases := []struct {
		name  string
		state PolicyDisplayState
	}{
		{"configured+enforced", PolicyDisplayEnforced},
		{"configured+declared", PolicyDisplayDeclared},
		{"not-configured", PolicyDisplayNotConfigured},
		{"not-collected", PolicyDisplayNotCollected},
	}
	for _, testCase := range cases {
		var family PolicyFamily[RowFilterPolicy]
		switch testCase.name {
		case "configured+enforced":
			family = configured
		case "configured+declared":
			family = declared
		case "not-configured":
			family = notConfigured
		case "not-collected":
			family = notCollected
		}
		if got := PolicyDisplayStateOf(family); got != testCase.state {
			t.Errorf("%s 的展示状态应为 %q，得到 %q", testCase.name, testCase.state, got)
		}
	}

	if err := validatePolicyFamily("configured", configured); err != nil {
		t.Fatalf("合法配置策略不应报错：%v", err)
	}
	emptyConfigured := newConfiguredPolicyFamily([]RowFilterPolicy{}, evidence)
	if err := validatePolicyFamily("emptyConfigured", emptyConfigured); err == nil {
		t.Fatal("configured 但没有任何条目必须被拒绝")
	}
	if err := validatePolicyFamily("notConfigured", notConfigured); err != nil {
		t.Fatalf("合法未配置策略不应报错：%v", err)
	}
	if err := validatePolicyFamily("notCollected", notCollected); err != nil {
		t.Fatalf("合法未采集策略不应报错：%v", err)
	}

	state := NewState()
	orders := PolicySummaryFor(demoAccessDomainForTest(t, state, "orders").access.Policies)
	if orders.Enforced != 4 || orders.Declared != 0 || orders.NotConfigured != 0 || orders.NotCollected != 0 {
		t.Fatalf("orders 四类策略应全部已强制：%+v", orders)
	}
	events := PolicySummaryFor(demoAccessDomainForTest(t, state, "events").access.Policies)
	if events.NotConfigured != 4 || events.NotCollected != 0 || events.Enforced != 0 {
		t.Fatalf("events 四类策略应全部未配置：%+v", events)
	}
	inventory := PolicySummaryFor(demoAccessDomainForTest(t, state, "inventory").access.Policies)
	if inventory.NotCollected != 4 || inventory.NotConfigured != 0 || inventory.Enforced != 0 {
		t.Fatalf("inventory 四类策略应全部未采集：%+v", inventory)
	}
	payment := PolicySummaryFor(demoAccessDomainForTest(t, state, "payment").access.Policies)
	if payment.Enforced != 2 || payment.Declared != 1 || payment.NotConfigured != 1 || payment.NotCollected != 0 {
		t.Fatalf("payment 应覆盖已强制、已声明与未配置三种状态：%+v", payment)
	}
}

func TestDemoAssetPoliciesAreSelfConsistent(t *testing.T) {
	state := NewState()
	for _, asset := range state.Snapshot().Assets {
		domain := demoAccessDomainForTest(t, state, asset.ID)
		if err := domain.access.Validate(); err != nil {
			t.Fatalf("资产 %q 的访问载荷不自洽：%v", asset.ID, err)
		}
		if summary := domain.access.PolicySummary; summary != PolicySummaryFor(domain.access.Policies) {
			t.Errorf("资产 %q 的策略汇总与策略族不一致：%+v", asset.ID, summary)
		}
		for _, family := range []struct {
			name  string
			state PolicyState
		}{
			{"rowFilters", domain.access.Policies.RowFilters.State},
			{"columnMasks", domain.access.Policies.ColumnMasks.State},
			{"tagPolicies", domain.access.Policies.TagPolicies.State},
			{"projectionRestrictions", domain.access.Policies.ProjectionRestrictions.State},
		} {
			if !family.state.Valid() {
				t.Errorf("资产 %q 的 %s 策略状态非法：%q", asset.ID, family.name, family.state)
			}
		}
	}
}

// ---------------------------------------------------------------------------
// 敏感分类与阈值
// ---------------------------------------------------------------------------

func TestSensitivityThresholdBoundaries(t *testing.T) {
	cases := []struct {
		name       string
		confidence float64
		threshold  float64
		wantLow    bool
	}{
		{"below threshold", 0.69, 0.7, true},
		{"equal threshold is confident", 0.7, 0.7, false},
		{"above threshold", 0.71, 0.7, false},
		{"custom threshold low", 0.49, 0.5, true},
		{"custom threshold boundary", 0.5, 0.5, false},
		{"NaN confidence is low", math.NaN(), 0.7, true},
		{"out of range confidence is low", 1.2, 0.7, true},
		{"negative confidence is low", -0.1, 0.7, true},
	}
	for _, testCase := range cases {
		if got := IsLowConfidence(testCase.confidence, testCase.threshold); got != testCase.wantLow {
			t.Errorf("%s：IsLowConfidence(%v, %v) = %v，期望 %v", testCase.name, testCase.confidence, testCase.threshold, got, testCase.wantLow)
		}
	}
	for _, invalid := range []float64{0, -0.2, 1.1, math.NaN(), math.Inf(1)} {
		if got := NormalizeSensitivityThreshold(invalid); got != DefaultSensitivityThreshold {
			t.Errorf("非法阈值 %v 应归一为默认值，得到 %v", invalid, got)
		}
	}
	if got := NormalizeSensitivityThreshold(0.55); got != 0.55 {
		t.Errorf("合法阈值不应被修改，得到 %v", got)
	}

	items, threshold := ApplySensitivityThreshold([]SensitiveClassification{
		{Column: "a", Tag: SensitivePII, Source: ClassificationManual, Confidence: 0.5},
		{Column: "b", Tag: SensitivePII, Source: ClassificationManual, Confidence: 0.8},
	}, 0.7)
	if threshold != 0.7 || !items[0].LowConfidence || items[1].LowConfidence || CountLowConfidence(items) != 1 {
		t.Fatalf("阈值应用结果不正确：%+v threshold=%v", items, threshold)
	}

	state := NewState()
	customer := demoAccessDomainForTest(t, state, "customer").access.Sensitivity
	if customer.State != DataStateCollected || len(customer.Classifications) != 4 {
		t.Fatalf("customer 应有 4 条低置信度自动分类：%+v", customer)
	}
	for _, item := range customer.Classifications {
		if !item.LowConfidence {
			t.Errorf("customer 的全部分类都应是低置信度建议：%+v", item)
		}
		if item.Source != ClassificationAutomatedScanner {
			t.Errorf("customer 的分类来源应全部是自动扫描：%+v", item)
		}
	}
	if customer.LowConfidenceCount != 4 || !strings.Contains(customer.Note, "建议") {
		t.Fatalf("customer 必须标注低置信度建议：%+v", customer)
	}
	orders := demoAccessDomainForTest(t, state, "orders").access.Sensitivity
	if orders.LowConfidenceCount != 0 {
		t.Fatalf("orders 的分类置信度均应达到阈值：%+v", orders.Classifications)
	}
	inventory := demoAccessDomainForTest(t, state, "inventory").access.Sensitivity
	if inventory.State != DataStateNotCollected || len(inventory.Classifications) != 0 || strings.TrimSpace(inventory.Reason) == "" {
		t.Fatalf("inventory 的敏感分类应为未采集：%+v", inventory)
	}
}

// ---------------------------------------------------------------------------
// 凭证与网络
// ---------------------------------------------------------------------------

func TestCredentialExpiryCalculation(t *testing.T) {
	now := accessTimeForTest(t, "2026-12-03T12:00:00Z")
	cases := []struct {
		name        string
		expiresAt   *time.Time
		warningDays int
		wantState   CredentialExpiryState
		wantDays    *int
		expired     bool
		soon        bool
	}{
		{"no expiry", nil, 14, CredentialExpiryNoExpiry, nil, false, false},
		{"expired", accessTime(now, -2*time.Hour), 14, CredentialExpiryExpired, accessInt(-1), true, true},
		{"six days", accessTime(now, 6*24*time.Hour), 14, CredentialExpirySoon, accessInt(6), false, true},
		{"exactly warning boundary", accessTime(now, 14*24*time.Hour), 14, CredentialExpirySoon, accessInt(14), false, true},
		{"fifteen days", accessTime(now, 15*24*time.Hour), 14, CredentialExpiryHealthy, accessInt(15), false, false},
		{"custom seven day warning", accessTime(now, 8*24*time.Hour), 7, CredentialExpiryHealthy, accessInt(8), false, false},
	}
	for _, testCase := range cases {
		evaluation := EvaluateCredentialExpiry(testCase.expiresAt, now, testCase.warningDays)
		if evaluation.State != testCase.wantState || evaluation.Expired != testCase.expired || evaluation.ExpiringSoon != testCase.soon {
			t.Errorf("%s：评估结果不正确：%+v", testCase.name, evaluation)
		}
		if testCase.wantDays == nil {
			if evaluation.DaysUntilExpiry != nil {
				t.Errorf("%s：没有到期时间时不应给出剩余天数：%+v", testCase.name, evaluation)
			}
		} else if evaluation.DaysUntilExpiry == nil || *evaluation.DaysUntilExpiry != *testCase.wantDays {
			t.Errorf("%s：剩余天数应为 %d，得到 %+v", testCase.name, *testCase.wantDays, evaluation.DaysUntilExpiry)
		}
	}

	state := NewState()
	payment := demoAccessDomainForTest(t, state, "payment").access
	evaluation := EvaluateCredentialExpiry(payment.Credential.ExpiresAt, time.Now(), DefaultCredentialWarningDays)
	if evaluation.State != CredentialExpirySoon || evaluation.DaysUntilExpiry == nil || *evaluation.DaysUntilExpiry > 6 {
		t.Fatalf("payment 凭证应即将到期：%+v", evaluation)
	}
	if strings.TrimSpace(payment.Credential.RotationOwner) != "" {
		t.Fatal("payment 应演示轮换责任人缺失")
	}
	if err := ValidateSecretReference("secret://lakeview/orders/catalog-vending"); err != nil {
		t.Fatalf("合法 Secret 引用被拒绝：%v", err)
	}
	for _, invalid := range []string{"", "plaintext-password-value", "secret://a b", "secret://key=value", "secret://db/password"} {
		if err := ValidateSecretReference(invalid); err == nil {
			t.Errorf("非法 Secret 引用应被拒绝：%q", invalid)
		}
	}
}

func TestNetworkPolicyRiskAssessment(t *testing.T) {
	evidence := demoAccessEvidence("网络策略风险测试")
	cases := []struct {
		name     string
		boundary NetworkBoundary
		want     NetworkRiskLevel
	}{
		{"private allowlist", NetworkBoundary{PrivateLink: true, SourceIPPolicy: SourceIPAllowlist, AllowedCIDRs: []string{"10.0.0.0/8"}, Evidence: evidence}, NetworkRiskLow},
		{"allowlist without cidrs", NetworkBoundary{PrivateLink: true, SourceIPPolicy: SourceIPAllowlist, AllowedCIDRs: []string{}, Evidence: evidence}, NetworkRiskMedium},
		{"any source", NetworkBoundary{PrivateLink: true, SourceIPPolicy: SourceIPAny, AllowedCIDRs: []string{}, Evidence: evidence}, NetworkRiskHigh},
		{"public allowlist", NetworkBoundary{PrivateLink: false, SourceIPPolicy: SourceIPAllowlist, AllowedCIDRs: []string{"10.0.0.0/8"}, Evidence: evidence}, NetworkRiskMedium},
		{"not collected", NetworkBoundary{PrivateLink: false, SourceIPPolicy: SourceIPNotCollected, AllowedCIDRs: []string{}, Evidence: evidence}, NetworkRiskUnknown},
	}
	for _, testCase := range cases {
		risk := AssessNetworkRisk(testCase.boundary)
		if risk.Level != testCase.want {
			t.Errorf("%s：风险等级应为 %q，得到 %+v", testCase.name, testCase.want, risk)
		}
		if len(risk.Reasons) == 0 {
			t.Errorf("%s：风险必须给出原因", testCase.name)
		}
	}
	state := NewState()
	expected := map[string]NetworkRiskLevel{
		"orders":    NetworkRiskLow,
		"events":    NetworkRiskMedium,
		"inventory": NetworkRiskLow,
		"payment":   NetworkRiskHigh,
		"customer":  NetworkRiskLow,
	}
	for assetID, want := range expected {
		boundary := demoAccessDomainForTest(t, state, assetID).access.NetworkBoundary
		if err := boundary.Validate(); err != nil {
			t.Fatalf("资产 %q 的网络边界非法：%v", assetID, err)
		}
		if got := AssessNetworkRisk(boundary).Level; got != want {
			t.Errorf("资产 %q 的网络风险应为 %q，得到 %q", assetID, want, got)
		}
	}
}

// ---------------------------------------------------------------------------
// 权限变更与访问记录
// ---------------------------------------------------------------------------

func TestPermissionChangeDiffAndDemoHistory(t *testing.T) {
	diff := DiffPrivilegeSets(
		[]AccessPrivilege{PrivilegeSelect, PrivilegeInsert},
		[]AccessPrivilege{PrivilegeInsert, PrivilegeUpdate},
	)
	if strings.Join(privilegesToStrings(diff.Added), ",") != "update" {
		t.Errorf("新增权限应为 update：%+v", diff.Added)
	}
	if strings.Join(privilegesToStrings(diff.Removed), ",") != "select" {
		t.Errorf("移除权限应为 select：%+v", diff.Removed)
	}
	if strings.Join(privilegesToStrings(diff.Unchanged), ",") != "insert" {
		t.Errorf("未变权限应为 insert：%+v", diff.Unchanged)
	}
	change := PermissionChange{Before: []AccessPrivilege{PrivilegeSelect}, After: []AccessPrivilege{}}
	if got := DiffPermissionChange(change); len(got.Removed) != 1 || got.Removed[0] != PrivilegeSelect {
		t.Fatalf("变更差异应识别 select 被移除：%+v", got)
	}

	state := NewState()
	total, denyCount, revokeCount := 0, 0, 0
	for _, asset := range state.Snapshot().Assets {
		domain := demoAccessDomainForTest(t, state, asset.ID)
		total += len(domain.changes)
		for _, item := range domain.changes {
			if err := item.Validate(); err != nil {
				t.Fatalf("资产 %q 的权限变更非法：%v", asset.ID, err)
			}
			if item.ChangeType == PermissionChangeDeny {
				denyCount++
			}
			if item.ChangeType == PermissionChangeRevoke {
				revokeCount++
			}
		}
	}
	if total < 6 {
		t.Fatalf("权限变更演示数据至少需要 6 条，当前 %d", total)
	}
	if denyCount == 0 || revokeCount == 0 {
		t.Fatalf("权限变更必须包含至少一次 deny 与一次撤销：deny=%d revoke=%d", denyCount, revokeCount)
	}
	changes, err := state.AssetPermissionChanges("orders")
	if err != nil {
		t.Fatal(err)
	}
	if changes.State != DataStateCollected || len(changes.Items) < 3 {
		t.Fatalf("orders 权限变更应为已采集：%+v", changes)
	}
	for index := 1; index < len(changes.Items); index++ {
		previous, current := changes.Items[index-1].ChangedAt, changes.Items[index].ChangedAt
		if previous != nil && current != nil && current.After(*previous) {
			t.Fatalf("权限变更必须按时间从新到旧排序：%v before %v", previous, current)
		}
	}
	empty, err := state.AssetPermissionChanges("inventory")
	if err != nil {
		t.Fatal(err)
	}
	if empty.State != DataStateEmpty || len(empty.Items) != 0 {
		t.Fatalf("inventory 没有变更记录时应为 empty，而不是未采集：%+v", empty)
	}
}

func privilegesToStrings(values []AccessPrivilege) []string {
	out := make([]string, len(values))
	for index, value := range values {
		out[index] = string(value)
	}
	return out
}

func TestAccessRecordFilteringAndDemoRecords(t *testing.T) {
	state := NewState()
	total, deniedTotal := 0, 0
	for _, asset := range state.Snapshot().Assets {
		domain := demoAccessDomainForTest(t, state, asset.ID)
		total += len(domain.records)
		for _, record := range domain.records {
			if err := record.Validate(); err != nil {
				t.Fatalf("资产 %q 的访问记录非法：%v", asset.ID, err)
			}
			if record.Outcome == AccessOutcomeDenied {
				deniedTotal++
			}
		}
	}
	if total < 12 {
		t.Fatalf("访问记录演示数据至少需要 12 条，当前 %d", total)
	}
	if deniedTotal == 0 {
		t.Fatal("访问记录必须包含 denied 记录")
	}

	denied, err := state.AssetAccessRecords("orders", AccessRecordFilter{Limit: 100, Outcome: AccessOutcomeDenied})
	if err != nil {
		t.Fatal(err)
	}
	if denied.State != DataStateCollected || len(denied.Items) != 2 {
		t.Fatalf("orders 应有 2 条 denied 访问记录：%+v", denied)
	}
	for _, record := range denied.Items {
		if strings.TrimSpace(record.DenialReason) == "" {
			t.Errorf("denied 记录必须带拒绝原因：%+v", record)
		}
	}
	exports, err := state.AssetAccessRecords("orders", AccessRecordFilter{Limit: 100, Action: AccessActionExport})
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range exports.Items {
		if record.Action != AccessActionExport {
			t.Errorf("action 过滤失效：%+v", record)
		}
	}
	limited, err := state.AssetAccessRecords("orders", AccessRecordFilter{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(limited.Items) != 1 {
		t.Fatalf("limit=1 应只返回 1 条，得到 %d", len(limited.Items))
	}
	if limited.Items[0].ID != "ar-orders-01" {
		t.Fatalf("limit 之前必须按访问时间从新到旧排序，得到 %q", limited.Items[0].ID)
	}
	empty, err := state.AssetAccessRecords("orders", AccessRecordFilter{Limit: 100, Outcome: AccessOutcomeAllowed, Action: AccessAction("insert")})
	if err == nil {
		t.Fatalf("非法 action 过滤应被拒绝：%+v", empty)
	}
}

// ---------------------------------------------------------------------------
// 连接意图 vs 实际权限
// ---------------------------------------------------------------------------

func TestConnectionAccessConsistencyJudgement(t *testing.T) {
	cases := []struct {
		name      string
		intent    AccessIntent
		effective EffectiveAccess
		want      AccessConsistency
	}{
		{"read-only consistent", AccessIntentReadOnly, EffectiveAccess{Mode: EffectiveAccessReadOnly, Verified: true}, AccessConsistent},
		{"read-only but writable", AccessIntentReadOnly, EffectiveAccess{Mode: EffectiveAccessReadWrite, Verified: true}, AccessInconsistent},
		{"read-write but read-only", AccessIntentReadWrite, EffectiveAccess{Mode: EffectiveAccessReadOnly, Verified: true}, AccessInconsistent},
		{"read-write consistent", AccessIntentReadWrite, EffectiveAccess{Mode: EffectiveAccessReadWrite, Verified: true}, AccessConsistent},
		{"not collected", AccessIntentReadOnly, EffectiveAccess{Mode: EffectiveAccessNotCollected, Verified: false}, AccessUnverified},
		{"not verified", AccessIntentReadOnly, EffectiveAccess{Mode: EffectiveAccessReadOnly, Verified: false}, AccessUnverified},
		{"intent unverified", AccessIntentUnverified, EffectiveAccess{Mode: EffectiveAccessReadOnly, Verified: true}, AccessUnverified},
		{"unknown intent", AccessIntent("read"), EffectiveAccess{Mode: EffectiveAccessReadOnly, Verified: true}, AccessUnverified},
	}
	for _, testCase := range cases {
		consistency, reason := JudgeAccessConsistency(testCase.intent, testCase.effective)
		if consistency != testCase.want {
			t.Errorf("%s：一致性应为 %q，得到 %q（%s）", testCase.name, testCase.want, consistency, reason)
		}
		if strings.TrimSpace(reason) == "" {
			t.Errorf("%s：一致性判定必须给出原因", testCase.name)
		}
	}

	readWriteGrants := []EffectiveGrant{
		{Privilege: PrivilegeSelect, Allowed: true},
		{Privilege: PrivilegeInsert, Allowed: true},
	}
	if got := EffectiveModeFromGrants(readWriteGrants); got != EffectiveAccessReadWrite {
		t.Errorf("包含生效写入权限时应为 read-write，得到 %q", got)
	}
	if got := EffectiveModeFromGrants([]EffectiveGrant{{Privilege: PrivilegeSelect, Allowed: true}}); got != EffectiveAccessReadOnly {
		t.Errorf("只有 select 时应为 read-only，得到 %q", got)
	}
	if got := EffectiveModeFromGrants(nil); got != EffectiveAccessNotCollected {
		t.Errorf("没有授权时应为 not-collected，得到 %q", got)
	}

	state := NewState()
	expected := map[string]AccessConsistency{
		"glue-orders-demo":        AccessInconsistent,
		"pg-orders-demo":          AccessConsistent,
		"lakeview-iceberg-config": AccessUnverified,
	}
	for connectionID, want := range expected {
		result, err := state.ConnectionAccessByID(connectionID)
		if err != nil {
			t.Fatalf("连接 %q 的访问摘要应存在：%v", connectionID, err)
		}
		if result.State != DataStateCollected {
			t.Fatalf("连接 %q 的访问摘要应为已采集：%+v", connectionID, result)
		}
		if err := result.Summary.Validate(); err != nil {
			t.Fatalf("连接 %q 的访问摘要不自洽：%v", connectionID, err)
		}
		if result.Summary.Consistency != want {
			t.Errorf("连接 %q 的一致性应为 %q，得到 %q（%s）", connectionID, want, result.Summary.Consistency, result.Summary.ConsistencyReason)
		}
	}
	glue, _ := state.ConnectionAccessByID("glue-orders-demo")
	if glue.Summary.Effective.Mode != EffectiveAccessReadWrite || !glue.Summary.Effective.Verified {
		t.Fatalf("Glue 连接应验证为实际可读写：%+v", glue.Summary.Effective)
	}
	if !strings.Contains(glue.Summary.ConsistencyReason, "只读意图") {
		t.Fatalf("不一致原因必须点明只读意图未在远端强制：%s", glue.Summary.ConsistencyReason)
	}
	config, _ := state.ConnectionAccessByID("lakeview-iceberg-config")
	if config.Summary.Effective.Mode != EffectiveAccessNotCollected || config.Summary.Effective.Verified {
		t.Fatalf("配置型连接的实际权限应为未采集且未验证：%+v", config.Summary.Effective)
	}
}

// ---------------------------------------------------------------------------
// 接口：404 / 400 / 200
// ---------------------------------------------------------------------------

func TestAccessEndpointsReturnStatusAndStates(t *testing.T) {
	state := NewState()
	server := httptest.NewServer(NewHandler(state, ""))
	defer server.Close()

	getJSON := func(t *testing.T, url string, target any) int {
		t.Helper()
		response, err := http.Get(url)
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

	status := getJSON(t, server.URL+"/api/v1/assets/unknown/access", &struct{}{})
	if status != http.StatusNotFound {
		t.Fatalf("未知资产 access 应返回 404，得到 %d", status)
	}
	var missingRecord Record[AssetAccess]
	getJSON(t, server.URL+"/api/v1/assets/unknown/access", &missingRecord)
	if missingRecord.State != DataStateNotConnected || missingRecord.Value != nil || strings.TrimSpace(missingRecord.Reason) == "" {
		t.Fatalf("未知资产 access 应为 not-connected：%+v", missingRecord)
	}
	assertDemoAccessEvidence(t, "unknown.access", missingRecord.Evidence)

	var missingRecords Collection[AccessRecord]
	if status := getJSON(t, server.URL+"/api/v1/assets/unknown/access/records", &missingRecords); status != http.StatusNotFound {
		t.Fatalf("未知资产 records 应返回 404，得到 %d", status)
	}
	if missingRecords.State != DataStateNotConnected || len(missingRecords.Items) != 0 {
		t.Fatalf("未知资产 records 应为 not-connected：%+v", missingRecords)
	}
	var missingChanges Collection[PermissionChange]
	if status := getJSON(t, server.URL+"/api/v1/assets/unknown/access/changes", &missingChanges); status != http.StatusNotFound {
		t.Fatalf("未知资产 changes 应返回 404，得到 %d", status)
	}
	if missingChanges.State != DataStateNotConnected || len(missingChanges.Items) != 0 {
		t.Fatalf("未知资产 changes 应为 not-connected：%+v", missingChanges)
	}
	var missingConnection Record[ConnectionAccessSummary]
	if status := getJSON(t, server.URL+"/api/v1/federation/connections/not-a-connection/access", &missingConnection); status != http.StatusNotFound {
		t.Fatalf("未知连接 access 应返回 404，得到 %d", status)
	}
	if missingConnection.State != DataStateNotConnected || missingConnection.Value != nil {
		t.Fatalf("未知连接 access 应为 not-connected：%+v", missingConnection)
	}

	for _, raw := range []string{"0", "101", "abc", "-1"} {
		if status := getJSON(t, server.URL+"/api/v1/assets/orders/access/records?limit="+raw, nil); status != http.StatusBadRequest {
			t.Errorf("limit=%q 应返回 400，得到 %d", raw, status)
		}
	}
	for _, query := range []string{"outcome=maybe", "action=drop"} {
		if status := getJSON(t, server.URL+"/api/v1/assets/orders/access/records?"+query, nil); status != http.StatusBadRequest {
			t.Errorf("%s 应返回 400，得到 %d", query, status)
		}
	}

	var access Record[AssetAccess]
	if status := getJSON(t, server.URL+"/api/v1/assets/orders/access", &access); status != http.StatusOK {
		t.Fatalf("orders access 应返回 200，得到 %d", status)
	}
	if access.State != DataStateCollected || access.Value == nil || access.Value.AssetID != "orders" {
		t.Fatalf("orders access 应返回已采集载荷：%+v", access)
	}
	var records Collection[AccessRecord]
	if status := getJSON(t, server.URL+"/api/v1/assets/orders/access/records?limit=2&outcome=allowed", &records); status != http.StatusOK {
		t.Fatalf("orders records 应返回 200，得到 %d", status)
	}
	if records.State != DataStateCollected || len(records.Items) != 2 {
		t.Fatalf("limit=2 应返回 2 条记录：%+v", records)
	}
	var changes Collection[PermissionChange]
	if status := getJSON(t, server.URL+"/api/v1/assets/orders/access/changes", &changes); status != http.StatusOK {
		t.Fatalf("orders changes 应返回 200，得到 %d", status)
	}
	if changes.State != DataStateCollected || len(changes.Items) == 0 {
		t.Fatalf("orders changes 应为已采集：%+v", changes)
	}
	var connectionAccess Record[ConnectionAccessSummary]
	if status := getJSON(t, server.URL+"/api/v1/federation/connections/glue-orders-demo/access", &connectionAccess); status != http.StatusOK {
		t.Fatalf("已知连接 access 应返回 200，得到 %d", status)
	}
	if connectionAccess.State != DataStateCollected || connectionAccess.Value == nil || connectionAccess.Value.Consistency != AccessInconsistent {
		t.Fatalf("Glue 连接应返回不一致的实际权限摘要：%+v", connectionAccess)
	}
}

func TestAccessKnownConnectionWithoutDemoDataIsNotCollected(t *testing.T) {
	state := NewState()
	state.mu.Lock()
	state.snapshot.Federation.Connections = append(state.snapshot.Federation.Connections, FederationConnection{
		ID: "access-unmapped", Name: "未编排权限连接", Kind: "catalog", Provider: "Iceberg REST",
		Origin: "demo", Status: "unverified", Access: "unverified", Capabilities: []string{}, Health: []FederationHealth{}, Mappings: []FederationMapping{},
	})
	state.mu.Unlock()

	server := httptest.NewServer(NewHandler(state, ""))
	defer server.Close()
	response, err := http.Get(server.URL + "/api/v1/federation/connections/access-unmapped/access")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("连接存在但未编排时应返回 200 + not-collected，得到 %d", response.StatusCode)
	}
	var record Record[ConnectionAccessSummary]
	if err := json.NewDecoder(response.Body).Decode(&record); err != nil {
		t.Fatal(err)
	}
	if record.State != DataStateNotCollected || record.Value != nil || strings.TrimSpace(record.Reason) == "" {
		t.Fatalf("未编排连接必须是 not-collected：%+v", record)
	}
}

// ---------------------------------------------------------------------------
// 契约与 SSE 隔离
// ---------------------------------------------------------------------------

func TestAccessJSONUsesCamelCaseContract(t *testing.T) {
	state := NewState()
	access, ok := state.AssetAccessByID("payment")
	if !ok {
		t.Fatal("payment 的访问聚合应存在")
	}
	payload, err := json.Marshal(access)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "assetAccess",
		"assetId", "assetName", "effectiveGrants", "policies", "policySummary", "sensitivity",
		"credential", "networkBoundary", "accessRecordCount", "deniedRecordCount", "permissionChangeCount",
		"note", "evidence",
	)
	grants, _ := decoded["effectiveGrants"].(map[string]any)
	requireJSONKeys(t, grants, "assetAccess.effectiveGrants", "state", "items", "evidence")
	firstGrant, _ := grants["items"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstGrant, "assetAccess.effectiveGrants.items[]",
		"grantee", "objectLevel", "object", "privilege", "allowed", "explicitDeny",
		"source", "sourcePath", "sources", "grantedBy", "grantedAt",
	)
	grantee, _ := firstGrant["grantee"].(map[string]any)
	requireJSONKeys(t, grantee, "assetAccess.effectiveGrants.items[].grantee", "type", "name")
	firstSource, _ := firstGrant["sources"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstSource, "assetAccess.effectiveGrants.items[].sources[]",
		"source", "path", "grantedBy", "grantedAt", "deny")

	policies, _ := decoded["policies"].(map[string]any)
	requireJSONKeys(t, policies, "assetAccess.policies",
		"rowFilters", "columnMasks", "tagPolicies", "projectionRestrictions")
	masks, _ := policies["columnMasks"].(map[string]any)
	requireJSONKeys(t, masks, "assetAccess.policies.columnMasks", "state", "enforced", "items", "evidence")
	firstMask, _ := masks["items"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstMask, "assetAccess.policies.columnMasks.items[]",
		"name", "column", "masking", "appliesTo", "enabled", "enforced", "note")
	summary, _ := decoded["policySummary"].(map[string]any)
	requireJSONKeys(t, summary, "assetAccess.policySummary",
		"families", "enforced", "declared", "notConfigured", "notCollected", "enforcedItems", "declaredItems")
	sensitivity, _ := decoded["sensitivity"].(map[string]any)
	requireJSONKeys(t, sensitivity, "assetAccess.sensitivity",
		"state", "threshold", "classifications", "lowConfidenceCount", "note", "evidence")
	firstClassification, _ := sensitivity["classifications"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstClassification, "assetAccess.sensitivity.classifications[]",
		"column", "tag", "source", "confidence", "lastScannedAt", "note", "lowConfidence")
	credential, _ := decoded["credential"].(map[string]any)
	requireJSONKeys(t, credential, "assetAccess.credential",
		"type", "secretRef", "lastRotatedAt", "expiresAt", "rotationOwner", "note", "evidence")
	network, _ := decoded["networkBoundary"].(map[string]any)
	requireJSONKeys(t, network, "assetAccess.networkBoundary",
		"privateLink", "proxy", "sourceIPPolicy", "allowedCIDRs", "note", "evidence")
	assertNoSnakeCaseKeys(t, decoded, "assetAccess")

	records, err := state.AssetAccessRecords("orders", AccessRecordFilter{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	recordPayload, err := json.Marshal(records.Items[0])
	if err != nil {
		t.Fatal(err)
	}
	var decodedRecord map[string]any
	if err := json.Unmarshal(recordPayload, &decodedRecord); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decodedRecord, "accessRecord",
		"id", "actor", "actorRole", "object", "columns", "accessedAt", "sourceApp", "resultRows",
		"action", "outcome", "evidence")
	assertNoSnakeCaseKeys(t, decodedRecord, "accessRecord")

	changes, err := state.AssetPermissionChanges("orders")
	if err != nil {
		t.Fatal(err)
	}
	changePayload, err := json.Marshal(changes.Items[0])
	if err != nil {
		t.Fatal(err)
	}
	var decodedChange map[string]any
	if err := json.Unmarshal(changePayload, &decodedChange); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decodedChange, "permissionChange",
		"id", "changedAt", "changedBy", "grantee", "objectLevel", "object", "before", "after",
		"changeType", "reason", "evidence")
	assertNoSnakeCaseKeys(t, decodedChange, "permissionChange")

	result, err := state.ConnectionAccessByID("glue-orders-demo")
	if err != nil {
		t.Fatal(err)
	}
	summaryPayload, err := json.Marshal(result.Summary)
	if err != nil {
		t.Fatal(err)
	}
	var decodedSummary map[string]any
	if err := json.Unmarshal(summaryPayload, &decodedSummary); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decodedSummary, "connectionAccess",
		"connectionId", "connectionName", "connectionKind", "intent", "intentNote", "effective",
		"consistency", "consistencyReason", "note", "evidence")
	effective, _ := decodedSummary["effective"].(map[string]any)
	requireJSONKeys(t, effective, "connectionAccess.effective", "mode", "verified", "source", "note", "grantees")
	assertNoSnakeCaseKeys(t, decodedSummary, "connectionAccess")
}

func TestAccessStaysOutOfRealtimeSnapshot(t *testing.T) {
	payload, err := json.Marshal(NewState().Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, leaked := range []string{
		`"effectiveGrants"`, `"rowFilters"`, `"columnMasks"`, `"tagPolicies"`, `"projectionRestrictions"`,
		`"policySummary"`, `"sensitivity"`, `"classifications"`, `"lowConfidence"`, `"secretRef"`,
		`"networkBoundary"`, `"accessRecordCount"`, `"deniedRecordCount"`, `"permissionChangeCount"`,
		`"consistencyReason"`, `"sourceIPPolicy"`,
	} {
		if strings.Contains(text, leaked) {
			t.Fatalf("2 秒 SSE 快照不应携带权限域字段 %s", leaked)
		}
	}
}

// ---------------------------------------------------------------------------
// 演示形态与证据
// ---------------------------------------------------------------------------

func TestDemoAssetAccessShapesAreDistinct(t *testing.T) {
	state := NewState()
	assets := state.Snapshot().Assets
	if len(assets) != 5 {
		t.Fatalf("演示目录应有 5 张资产，得到 %d", len(assets))
	}
	for _, asset := range assets {
		domain := demoAccessDomainForTest(t, state, asset.ID)
		if domain.access.AssetID != asset.ID || domain.access.AssetName != asset.Name {
			t.Errorf("资产 %q 的访问载荷必须对齐目录身份：%+v", asset.ID, domain.access)
		}
		if domain.access.AccessRecordCount != len(domain.records) || domain.access.PermissionChangeCount != len(domain.changes) {
			t.Errorf("资产 %q 的计数必须与实际记录一致：%+v", asset.ID, domain.access)
		}
	}

	orders := demoAccessDomainForTest(t, state, "orders").access
	if orders.PolicySummary.Enforced != 4 {
		t.Errorf("orders 应是策略齐备形态：%+v", orders.PolicySummary)
	}
	if len(orders.Sensitivity.Classifications) < 2 {
		t.Errorf("orders 应有敏感列分类：%+v", orders.Sensitivity)
	}
	if len(orders.EffectiveGrants.Items) == 0 {
		t.Error("orders 应有有效权限")
	}

	events := demoAccessDomainForTest(t, state, "events").access
	if events.PolicySummary.NotConfigured != 4 {
		t.Errorf("events 应是「没有策略」形态：%+v", events.PolicySummary)
	}
	if len(events.Sensitivity.Classifications) == 0 {
		t.Error("events 仍应有敏感分类（分类不等于策略覆盖）")
	}

	inventory := demoAccessDomainForTest(t, state, "inventory").access
	if inventory.EffectiveGrants.State != DataStateNotCollected {
		t.Errorf("inventory 的有效权限应是未采集：%+v", inventory.EffectiveGrants)
	}
	if inventory.PolicySummary.NotCollected != 4 {
		t.Errorf("inventory 应是「策略未采集」形态：%+v", inventory.PolicySummary)
	}
	if inventory.Sensitivity.State != DataStateNotCollected {
		t.Errorf("inventory 的敏感分类应是未采集：%+v", inventory.Sensitivity)
	}

	paymentDomain := demoAccessDomainForTest(t, state, "payment")
	payment := paymentDomain.access
	if payment.Credential.Type != CredentialTypeStaticSecretRef {
		t.Errorf("payment 应使用静态密钥引用：%+v", payment.Credential)
	}
	expiry := EvaluateCredentialExpiry(payment.Credential.ExpiresAt, time.Now(), DefaultCredentialWarningDays)
	if expiry.State != CredentialExpirySoon {
		t.Errorf("payment 凭证应即将到期：%+v", expiry)
	}
	if risk := AssessNetworkRisk(payment.NetworkBoundary); risk.Level != NetworkRiskHigh {
		t.Errorf("payment 网络策略应为高风险：%+v", risk)
	}
	denied := 0
	for _, record := range paymentDomain.records {
		if record.Outcome == AccessOutcomeDenied {
			denied++
		}
	}
	if denied == 0 {
		t.Error("payment 必须包含 denied 访问记录")
	}
	if payment.Policies.ColumnMasks.Enforced {
		t.Error("payment 的列脱敏应为已声明未强制")
	}

	customer := demoAccessDomainForTest(t, state, "customer").access
	if customer.PolicySummary.NotConfigured != 4 {
		t.Errorf("customer 应是「没有策略」形态：%+v", customer.PolicySummary)
	}
	if customer.Sensitivity.LowConfidenceCount != len(customer.Sensitivity.Classifications) || customer.Sensitivity.LowConfidenceCount == 0 {
		t.Errorf("customer 应只有低置信度自动分类：%+v", customer.Sensitivity)
	}
	for _, item := range customer.Sensitivity.Classifications {
		if item.Source != ClassificationAutomatedScanner {
			t.Errorf("customer 的分类来源应全部是自动扫描：%+v", item)
		}
	}
}

func TestDemoAccessEvidenceIsDemo(t *testing.T) {
	state := NewState()
	for _, asset := range state.Snapshot().Assets {
		domain := demoAccessDomainForTest(t, state, asset.ID)
		access := domain.access
		assertDemoAccessEvidence(t, asset.ID+".record", access.Evidence)
		assertDemoAccessEvidence(t, asset.ID+".effectiveGrants", access.EffectiveGrants.Evidence)
		assertDemoAccessEvidence(t, asset.ID+".rowFilters", access.Policies.RowFilters.Evidence)
		assertDemoAccessEvidence(t, asset.ID+".columnMasks", access.Policies.ColumnMasks.Evidence)
		assertDemoAccessEvidence(t, asset.ID+".tagPolicies", access.Policies.TagPolicies.Evidence)
		assertDemoAccessEvidence(t, asset.ID+".projectionRestrictions", access.Policies.ProjectionRestrictions.Evidence)
		assertDemoAccessEvidence(t, asset.ID+".sensitivity", access.Sensitivity.Evidence)
		assertDemoAccessEvidence(t, asset.ID+".credential", access.Credential.Evidence)
		assertDemoAccessEvidence(t, asset.ID+".network", access.NetworkBoundary.Evidence)
		for _, record := range domain.records {
			assertDemoAccessEvidence(t, asset.ID+".records."+record.ID, record.Evidence)
		}
		for _, change := range domain.changes {
			assertDemoAccessEvidence(t, asset.ID+".changes."+change.ID, change.Evidence)
		}
	}
	for _, connection := range state.Snapshot().Federation.Connections {
		result, err := state.ConnectionAccessByID(connection.ID)
		if err != nil || result.State != DataStateCollected {
			t.Fatalf("连接 %q 的访问摘要应存在：%v", connection.ID, err)
		}
		assertDemoAccessEvidence(t, connection.ID+".connectionAccess", result.Summary.Evidence)
	}
}

func TestAccessDeepCopyProtectsDemoState(t *testing.T) {
	state := NewState()
	first, ok := state.AssetAccessByID("orders")
	if !ok {
		t.Fatal("orders 访问聚合应存在")
	}
	first.EffectiveGrants.Items[0].SourcePath[0] = "mutated"
	first.EffectiveGrants.Items[0].Sources[0].Path[0] = "mutated"
	first.Policies.RowFilters.Items[0].AppliesTo[0] = "mutated"
	first.Sensitivity.Classifications[0].Column = "mutated"
	first.NetworkBoundary.AllowedCIDRs[0] = "mutated"
	second, _ := state.AssetAccessByID("orders")
	if second.EffectiveGrants.Items[0].SourcePath[0] == "mutated" ||
		second.EffectiveGrants.Items[0].Sources[0].Path[0] == "mutated" ||
		second.Policies.RowFilters.Items[0].AppliesTo[0] == "mutated" ||
		second.Sensitivity.Classifications[0].Column == "mutated" ||
		second.NetworkBoundary.AllowedCIDRs[0] == "mutated" {
		t.Fatal("访问聚合必须深拷贝，调用方不能修改共享演示状态")
	}
	result, _ := state.ConnectionAccessByID("glue-orders-demo")
	result.Summary.Effective.Grantees[0].SourcePath[0] = "mutated"
	again, _ := state.ConnectionAccessByID("glue-orders-demo")
	if again.Summary.Effective.Grantees[0].SourcePath[0] == "mutated" {
		t.Fatal("连接访问摘要必须深拷贝")
	}
}
