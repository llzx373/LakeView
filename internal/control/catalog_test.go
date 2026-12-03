package control

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func requireJSONKeys(t *testing.T, object map[string]any, prefix string, keys ...string) {
	t.Helper()
	for _, key := range keys {
		if _, ok := object[key]; !ok {
			t.Errorf("%s 缺少字段 %q", prefix, key)
		}
	}
}

func assertNoSnakeCaseKeys(t *testing.T, value any, path string) {
	t.Helper()
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			if strings.Contains(key, "_") {
				t.Errorf("%s.%s 不是 camelCase 字段名", path, key)
			}
			assertNoSnakeCaseKeys(t, child, path+"."+key)
		}
	case []any:
		for _, child := range typed {
			assertNoSnakeCaseKeys(t, child, path+"[]")
		}
	}
}

func assertDemoCatalogEvidence(t *testing.T, name string, meta EvidenceMeta) {
	t.Helper()
	if !meta.Valid() || meta.Origin != OriginDemo {
		t.Errorf("%s 必须是合法的 demo 证据：%+v", name, meta)
	}
	if meta.Source != "内置演示目录" {
		t.Errorf("%s 的 source 必须写明内置演示目录，得到 %q", name, meta.Source)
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

func profileEvidences(profile AssetProfile) map[string]EvidenceMeta {
	return map[string]EvidenceMeta{
		"profile":      profile.Evidence,
		"dataProduct":  profile.DataProduct.Evidence,
		"deprecation":  profile.Deprecation.Evidence,
		"queryExample": profile.QueryExample.Evidence,
		"fieldGuide":   profile.FieldGuide.Evidence,
		"sample":       profile.Sample.Evidence,
	}
}

func demoAssetProfiles(t *testing.T) ([]Asset, func(string) (AssetProfile, bool)) {
	t.Helper()
	state := NewState()
	assets := state.Snapshot().Assets
	if len(assets) != 5 {
		t.Fatalf("演示目录应有 5 张资产，得到 %d", len(assets))
	}
	return assets, state.AssetProfileByID
}

func TestDemoAssetProfilesCoverEveryRoadmapField(t *testing.T) {
	assets, profileFor := demoAssetProfiles(t)
	profileKeys := []string{
		"assetId", "tableType", "businessDescription", "createdAt", "updatedAt",
		"lastChangedBy", "changeReason", "retention", "complianceLevel", "deprecation",
		"usageNotes", "queryExample", "fieldGuide", "sample", "productId", "dataProduct", "evidence",
	}
	productKeys := []string{
		"id", "businessName", "businessDescription", "domain", "subdomain", "owner", "steward",
		"technicalContact", "certification", "businessTags", "governanceTags", "project",
		"environment", "costCenter", "service", "consumers", "serviceLevel",
		"complianceLevel", "retention", "deprecatedAt", "replacementAssetId", "evidence",
	}
	for _, asset := range assets {
		profile, ok := profileFor(asset.ID)
		if !ok {
			t.Fatalf("资产 %q 缺少画像", asset.ID)
		}
		if profile.AssetID != asset.ID {
			t.Fatalf("画像 assetId = %q, want %q", profile.AssetID, asset.ID)
		}
		if !profile.TableType.Valid() {
			t.Fatalf("资产 %q 的表类型非法：%q", asset.ID, profile.TableType)
		}
		if profile.BusinessDescription == "" {
			t.Fatalf("资产 %q 缺少业务描述", asset.ID)
		}
		if profile.UpdatedAt == nil {
			t.Fatalf("资产 %q 缺少更新时间", asset.ID)
		}
		if profile.Retention == "" {
			t.Fatalf("资产 %q 缺少保留期限", asset.ID)
		}
		if profile.UsageNotes == "" || profile.QueryExample.SQL == "" || profile.QueryExample.Title == "" {
			t.Fatalf("资产 %q 缺少使用说明或查询示例", asset.ID)
		}
		if profile.FieldGuide.Summary == "" || profile.FieldGuide.DetailTab != "schema" ||
			profile.FieldGuide.FieldCount != len(asset.SchemaFields) {
			t.Fatalf("资产 %q 的字段说明入口不完整：%+v", asset.ID, profile.FieldGuide)
		}
		if len(profile.Sample.Columns) == 0 || len(profile.Sample.Rows) == 0 || profile.Sample.Note == "" {
			t.Fatalf("资产 %q 缺少数据样本", asset.ID)
		}
		if profile.ProductID == "" || profile.ProductID != profile.DataProduct.ID {
			t.Fatalf("资产 %q 的数据产品关系不一致：%q / %q", asset.ID, profile.ProductID, profile.DataProduct.ID)
		}
		if profile.DataProduct.BusinessName == "" || profile.DataProduct.BusinessDescription == "" ||
			profile.DataProduct.Domain == "" || profile.DataProduct.Subdomain == "" ||
			profile.DataProduct.Owner == "" || profile.DataProduct.TechnicalContact == "" ||
			profile.DataProduct.Project == "" || profile.DataProduct.Environment == "" ||
			profile.DataProduct.CostCenter == "" || profile.DataProduct.Service == "" ||
			profile.DataProduct.Retention == "" {
			t.Fatalf("资产 %q 的数据产品元数据不完整：%+v", asset.ID, profile.DataProduct)
		}
		if !profile.DataProduct.Certification.Valid() {
			t.Fatalf("资产 %q 的认证状态非法：%q", asset.ID, profile.DataProduct.Certification)
		}
		if len(profile.DataProduct.BusinessTags) == 0 || len(profile.DataProduct.GovernanceTags) == 0 {
			t.Fatalf("资产 %q 缺少业务标签或治理标签", asset.ID)
		}

		payload, err := json.Marshal(profile)
		if err != nil {
			t.Fatal(err)
		}
		var decoded map[string]any
		if err := json.Unmarshal(payload, &decoded); err != nil {
			t.Fatal(err)
		}
		requireJSONKeys(t, decoded, "profile", profileKeys...)
		product, ok := decoded["dataProduct"].(map[string]any)
		if !ok {
			t.Fatalf("资产 %q 的 dataProduct 不是对象：%T", asset.ID, decoded["dataProduct"])
		}
		requireJSONKeys(t, product, "profile.dataProduct", productKeys...)
		deprecation, _ := decoded["deprecation"].(map[string]any)
		requireJSONKeys(t, deprecation, "profile.deprecation", "deprecatedAt", "replacementAssetId", "reason", "evidence")
		query, _ := decoded["queryExample"].(map[string]any)
		requireJSONKeys(t, query, "profile.queryExample", "title", "sql", "evidence")
		guide, _ := decoded["fieldGuide"].(map[string]any)
		requireJSONKeys(t, guide, "profile.fieldGuide", "summary", "fieldCount", "detailTab", "evidence")
		sample, _ := decoded["sample"].(map[string]any)
		requireJSONKeys(t, sample, "profile.sample", "columns", "rows", "truncated", "note", "evidence")

		for name, evidence := range profileEvidences(profile) {
			assertDemoCatalogEvidence(t, asset.ID+"."+name, evidence)
		}
	}
}

func TestDemoAssetProfilesStayDistinct(t *testing.T) {
	assets, profileFor := demoAssetProfiles(t)
	fingerprints := map[string]string{}
	tableTypes := map[AssetTableType]string{}
	descriptions := map[string]string{}
	products := map[string]string{}
	queries := map[string]string{}
	samples := map[string]string{}
	updatedAt := map[string]string{}
	for _, asset := range assets {
		profile, ok := profileFor(asset.ID)
		if !ok {
			t.Fatalf("资产 %q 缺少画像", asset.ID)
		}
		payload, err := json.Marshal(profile)
		if err != nil {
			t.Fatal(err)
		}
		fingerprints[string(payload)] = asset.ID
		tableTypes[profile.TableType] = asset.ID
		descriptions[profile.BusinessDescription] = asset.ID
		products[profile.ProductID] = asset.ID
		queries[profile.QueryExample.SQL] = asset.ID
		samples[strings.Join(profile.Sample.Columns, ",")+"|"+profile.Sample.Rows[0][0]] = asset.ID
		updatedAtKey := "未采集"
		if profile.UpdatedAt != nil {
			updatedAtKey = profile.UpdatedAt.Format(time.RFC3339Nano)
		}
		updatedAt[updatedAtKey] = asset.ID
	}
	for name, seen := range map[string]map[string]string{
		"完整画像": fingerprints,
		"业务描述": descriptions,
		"数据产品": products,
		"查询示例": queries,
		"数据样本": samples,
		"更新时间": updatedAt,
	} {
		if len(seen) != len(assets) {
			t.Fatalf("%s 必须 5 张资产互不相同，得到 %d 个不同值：%v", name, len(seen), seen)
		}
	}
	if len(tableTypes) != len(assets) {
		t.Fatalf("表类型必须 5 张资产互不相同，得到 %v", tableTypes)
	}
}

func TestDemoAssetTableTypesCoverRequiredValues(t *testing.T) {
	assets, profileFor := demoAssetProfiles(t)
	seen := map[AssetTableType]bool{}
	for _, asset := range assets {
		profile, ok := profileFor(asset.ID)
		if !ok {
			t.Fatalf("资产 %q 缺少画像", asset.ID)
		}
		if !profile.TableType.Valid() {
			t.Fatalf("表类型 %q 不在受支持枚举内", profile.TableType)
		}
		seen[profile.TableType] = true
	}
	for _, want := range []AssetTableType{
		TableTypeManaged,
		TableTypeExternal,
		TableTypeExternalCatalog,
		TableTypeView,
		TableTypeMaterialized,
	} {
		if !seen[want] {
			t.Errorf("演示目录未覆盖表类型 %q，当前覆盖 %v", want, seen)
		}
	}
	if len(seen) < 4 {
		t.Fatalf("表类型不应全部相同，当前覆盖 %v", seen)
	}
}

func TestDemoAssetSamplesAlignWithSchemaFields(t *testing.T) {
	assets, profileFor := demoAssetProfiles(t)
	for _, asset := range assets {
		profile, ok := profileFor(asset.ID)
		if !ok {
			t.Fatalf("资产 %q 缺少画像", asset.ID)
		}
		fieldNames := make([]string, len(asset.SchemaFields))
		for index, field := range asset.SchemaFields {
			fieldNames[index] = field.Name
		}
		if strings.Join(profile.Sample.Columns, ",") != strings.Join(fieldNames, ",") {
			t.Fatalf("资产 %q 的样本列 %v 与 schemaFields %v 未对齐", asset.ID, profile.Sample.Columns, fieldNames)
		}
		for rowIndex, row := range profile.Sample.Rows {
			if len(row) != len(fieldNames) {
				t.Fatalf("资产 %q 第 %d 行有 %d 个值，期望 %d 个", asset.ID, rowIndex, len(row), len(fieldNames))
			}
		}
	}
}

func TestDemoAssetProfilesUseEmptyValuesInsteadOfFabrication(t *testing.T) {
	state := NewState()
	events, ok := state.AssetProfileByID("events")
	if !ok {
		t.Fatal("events 缺少画像")
	}
	if events.ComplianceLevel != "" || events.DataProduct.ComplianceLevel != "" {
		t.Fatalf("events 的合规级别未配置，必须用空值表达：%q / %q", events.ComplianceLevel, events.DataProduct.ComplianceLevel)
	}
	if events.LastChangedBy != "" || events.ChangeReason != "" {
		t.Fatalf("events 的变更人与变更原因未登记，必须用空值表达：%q / %q", events.LastChangedBy, events.ChangeReason)
	}

	inventory, ok := state.AssetProfileByID("inventory")
	if !ok {
		t.Fatal("inventory 缺少画像")
	}
	if inventory.CreatedAt != nil {
		t.Fatalf("外部目录表未提供创建时间，不能编造：%v", inventory.CreatedAt)
	}
	if inventory.LastChangedBy != "" || inventory.ChangeReason != "" {
		t.Fatalf("外部目录未登记变更人，必须用空值表达：%q / %q", inventory.LastChangedBy, inventory.ChangeReason)
	}
	if inventory.DataProduct.Steward != "" || inventory.DataProduct.ServiceLevel != "" || len(inventory.DataProduct.Consumers) != 0 {
		t.Fatalf("inventory 的管家、服务等级与消费者未采集，不能用占位值填充：%+v", inventory.DataProduct)
	}
	inventoryJSON, err := json.Marshal(inventory.DataProduct)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(inventoryJSON), `"consumers":[]`) {
		t.Fatalf("未采集的消费者应编码为空数组而不是 null：%s", inventoryJSON)
	}

	customer, ok := state.AssetProfileByID("customer")
	if !ok {
		t.Fatal("customer 缺少画像")
	}
	if customer.DataProduct.Certification != CertificationDeprecated {
		t.Fatalf("customer 应为弃用状态，得到 %q", customer.DataProduct.Certification)
	}
	if customer.Deprecation.DeprecatedAt == nil || customer.Deprecation.ReplacementAssetID != "customer_360_v2" {
		t.Fatalf("customer 的弃用信息不完整：%+v", customer.Deprecation)
	}
	if customer.DataProduct.ReplacementAssetID != customer.Deprecation.ReplacementAssetID {
		t.Fatalf("数据产品与画像的替代资产不一致：%q / %q", customer.DataProduct.ReplacementAssetID, customer.Deprecation.ReplacementAssetID)
	}
	if _, ok := state.AssetProfileByID("missing"); ok {
		t.Fatal("未知资产不能返回画像")
	}
}

func TestAssetProfileJSONUsesCamelCase(t *testing.T) {
	state := NewState()
	profile, ok := state.AssetProfileByID("payment")
	if !ok {
		t.Fatal("payment 缺少画像")
	}
	payload, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, want := range []string{
		`"tableType":"materialized-view"`,
		`"businessName":"支付清结算数据集"`,
		`"lastChangedBy":"林可"`,
		`"productId":"dp-finance-settlement"`,
		`"detailTab":"schema"`,
		`"replacementAssetId":""`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("画像 JSON 缺少 %s：%s", want, text)
		}
	}
	var decoded any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	assertNoSnakeCaseKeys(t, decoded, "profile")
}

func TestAssetProfileStaysOutOfRealtimeSnapshot(t *testing.T) {
	state := NewState()
	payload, err := json.Marshal(state.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, leaked := range []string{`"businessName"`, `"queryExample"`, `"fieldGuide"`, `"dataProduct"`, `"usageNotes"`} {
		if strings.Contains(text, leaked) {
			t.Fatalf("2 秒 SSE 快照不应携带画像明细字段 %s：%s", leaked, text)
		}
	}
}

func TestAssetProfileHandlerReturnsRecordEnvelope(t *testing.T) {
	server := httptest.NewServer(NewHandler(NewState(), ""))
	defer server.Close()

	response, err := http.Get(server.URL + "/api/v1/assets/orders/profile")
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
	var record Record[AssetProfile]
	if err := json.Unmarshal(body, &record); err != nil {
		t.Fatal(err)
	}
	if record.State != DataStateCollected || !record.HasData() || record.Value == nil {
		t.Fatalf("已知资产应返回 collected 画像：%s", body)
	}
	if record.Value.AssetID != "orders" || record.Value.DataProduct.Certification != CertificationCertified {
		t.Fatalf("画像内容与 orders 不匹配：%+v", record.Value)
	}
	if record.Evidence.Origin != OriginDemo || record.Evidence.Source != "内置演示目录" {
		t.Fatalf("画像证据必须标注内置演示目录：%+v", record.Evidence)
	}
	if record.ObservedAt != nil {
		t.Fatalf("演示画像不得声明观测时间：%v", record.ObservedAt)
	}
}

func TestAssetProfileHandlerMarksUnknownAssetNotConnected(t *testing.T) {
	server := httptest.NewServer(NewHandler(NewState(), ""))
	defer server.Close()

	response, err := http.Get(server.URL + "/api/v1/assets/missing/profile")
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
	var record Record[AssetProfile]
	if err := json.Unmarshal(body, &record); err != nil {
		t.Fatal(err)
	}
	if record.State != DataStateNotConnected {
		t.Fatalf("未知资产必须是 not-connected，得到 %q：%s", record.State, body)
	}
	if record.Value != nil || record.HasData() {
		t.Fatalf("未知资产不得返回画像内容：%s", body)
	}
	if !strings.Contains(record.Reason, "missing") || !strings.Contains(record.Reason, "当前目录") {
		t.Fatalf("404 原因必须说明该资产不在当前目录：%q", record.Reason)
	}
	assertDemoCatalogEvidence(t, "unknown.record", record.Evidence)
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatal(err)
	}
	if raw["value"] != nil {
		t.Fatalf("未知资产的 value 必须显式为 null：%s", body)
	}
}
