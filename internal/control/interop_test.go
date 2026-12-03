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

func interopBoundaryForTest(t *testing.T, state *State, connectionID string) InteropBoundary {
	t.Helper()
	result, err := state.ConnectionInterop(connectionID)
	if err != nil {
		t.Fatalf("连接 %q 的互操作载荷应存在：%v", connectionID, err)
	}
	if result.State != DataStateCollected {
		t.Fatalf("连接 %q 的互操作载荷应为 collected，得到 %q（%s）", connectionID, result.State, result.Reason)
	}
	return result.Boundary
}

func assertDemoInteropEvidence(t *testing.T, name string, meta EvidenceMeta) {
	t.Helper()
	if !meta.Valid() || meta.Origin != OriginDemo {
		t.Errorf("%s 必须是合法的 demo 证据：%+v", name, meta)
	}
	if meta.Source != "内置互操作演示数据" {
		t.Errorf("%s 的 source 必须写明内置互操作演示数据，得到 %q", name, meta.Source)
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

// interopBlocks 把聚合载荷的八个区块统一成可断言的视图。
func interopBlocks(boundary InteropBoundary) map[string]struct {
	Collected bool
	Reason    string
	HasValue  bool
	Evidence  EvidenceMeta
} {
	blocks := make(map[string]struct {
		Collected bool
		Reason    string
		HasValue  bool
		Evidence  EvidenceMeta
	}, 8)
	add := func(name string, collected bool, reason string, hasValue bool, evidence EvidenceMeta) {
		blocks[name] = struct {
			Collected bool
			Reason    string
			HasValue  bool
			Evidence  EvidenceMeta
		}{collected, reason, hasValue, evidence}
	}
	add("catalogOwnership", boundary.CatalogOwnership.Collected, boundary.CatalogOwnership.Reason, boundary.CatalogOwnership.Value != nil, boundary.CatalogOwnership.Evidence)
	add("storageBoundary", boundary.StorageBoundary.Collected, boundary.StorageBoundary.Reason, boundary.StorageBoundary.Value != nil, boundary.StorageBoundary.Evidence)
	add("engineAccess", boundary.EngineAccess.Collected, boundary.EngineAccess.Reason, boundary.EngineAccess.Value != nil, boundary.EngineAccess.Evidence)
	add("tableTypes", boundary.TableTypes.Collected, boundary.TableTypes.Reason, boundary.TableTypes.Value != nil, boundary.TableTypes.Evidence)
	add("catalogSync", boundary.CatalogSync.Collected, boundary.CatalogSync.Reason, boundary.CatalogSync.Value != nil, boundary.CatalogSync.Evidence)
	add("writeConflicts", boundary.WriteConflicts.Collected, boundary.WriteConflicts.Reason, boundary.WriteConflicts.Value != nil, boundary.WriteConflicts.Evidence)
	add("costEgress", boundary.CostEgress.Collected, boundary.CostEgress.Reason, boundary.CostEgress.Value != nil, boundary.CostEgress.Evidence)
	add("responsibilityMatrix", boundary.ResponsibilityMatrix.Collected, boundary.ResponsibilityMatrix.Reason, boundary.ResponsibilityMatrix.Value != nil, boundary.ResponsibilityMatrix.Evidence)
	return blocks
}

// ---------------------------------------------------------------------------
// 演示数据整体不变量
// ---------------------------------------------------------------------------

func TestInteropDemoBoundariesAreValidDemoEvidence(t *testing.T) {
	state := NewState()
	connections := state.Snapshot().Federation.Connections
	if len(connections) != 3 {
		t.Fatalf("互操作演示依赖既有三个连接，当前 %d 个", len(connections))
	}
	for _, connection := range connections {
		boundary := interopBoundaryForTest(t, state, connection.ID)
		if err := boundary.Validate(); err != nil {
			t.Fatalf("连接 %q 的互操作载荷不自洽：%v", connection.ID, err)
		}
		if boundary.ConnectionID != connection.ID || boundary.ConnectionName != connection.Name || boundary.ConnectionKind != connection.Kind {
			t.Errorf("连接元数据必须来自快照本身：%+v vs %+v", boundary, connection)
		}
		if boundary.Access != connection.Access {
			t.Errorf("连接 %q 的访问模式必须沿用 FederationConnection.access：%q vs %q", connection.ID, boundary.Access, connection.Access)
		}
		if boundary.ReadOnlyIntentVerified {
			t.Errorf("连接 %q 是演示数据，只读意图不能被声明为远端已验证", connection.ID)
		}
		if strings.TrimSpace(boundary.AccessNote) == "" || strings.TrimSpace(boundary.Note) == "" {
			t.Errorf("连接 %q 必须写明访问意图与载荷边界说明", connection.ID)
		}
		assertDemoInteropEvidence(t, connection.ID+".record", boundary.Evidence)
		for name, block := range interopBlocks(boundary) {
			assertDemoInteropEvidence(t, connection.ID+"."+name, block.Evidence)
			if block.Collected && !block.HasValue {
				t.Errorf("%s.%s 声明 collected=true 但 value 为空", connection.ID, name)
			}
			if !block.Collected {
				if block.HasValue {
					t.Errorf("%s.%s 未采集时 value 必须为空", connection.ID, name)
				}
				if strings.TrimSpace(block.Reason) == "" {
					t.Errorf("%s.%s 未采集时必须写明原因", connection.ID, name)
				}
			}
		}
	}
}

func TestInteropThreeConnectionsHaveDifferentShapes(t *testing.T) {
	state := NewState()
	managed := interopBoundaryForTest(t, state, "lakeview-iceberg-config")
	external := interopBoundaryForTest(t, state, "glue-orders-demo")
	fdw := interopBoundaryForTest(t, state, "pg-orders-demo")

	// 完全托管：八个区块全部已采集，责任矩阵完整。
	for name, block := range interopBlocks(managed) {
		if !block.Collected {
			t.Errorf("托管连接 `%s` 区块 %s 应为已采集：%s", managed.ConnectionName, name, block.Reason)
		}
	}
	if managed.ResponsibilityMatrix.Value == nil || managed.ResponsibilityMatrix.Value.UndefinedCount != 0 {
		t.Errorf("托管连接的完整责任矩阵不应有未界定项：%+v", managed.ResponsibilityMatrix.Value)
	}
	if managed.CatalogOwnership.Value == nil || managed.CatalogOwnership.Value.MetadataPointerManager != MetadataPointerLocalCatalog {
		t.Errorf("托管连接的 metadata pointer 必须由本地 Catalog 管理：%+v", managed.CatalogOwnership.Value)
	}
	if managed.StorageBoundary.Value == nil || managed.StorageBoundary.Value.StorageSystem != StorageSystemRustFS || !managed.StorageBoundary.Value.ManagedStorage {
		t.Errorf("托管连接必须使用本地 RustFS 托管存储：%+v", managed.StorageBoundary.Value)
	}

	// 外部目录表：远端 REST Catalog、外部 S3、跨账户、跨区域 egress、备份责任未界定。
	for name, block := range interopBlocks(external) {
		if !block.Collected {
			t.Errorf("外部目录表连接区块 %s 应为已采集：%s", name, block.Reason)
		}
	}
	if external.CatalogOwnership.Value == nil || external.CatalogOwnership.Value.MetadataPointerManager != MetadataPointerRemoteRESTCatalog {
		t.Errorf("外部目录表连接的 metadata pointer 必须由远端 REST Catalog 管理：%+v", external.CatalogOwnership.Value)
	}
	if external.StorageBoundary.Value == nil || !external.StorageBoundary.Value.CrossAccount || external.StorageBoundary.Value.ManagedStorage {
		t.Errorf("外部目录表连接必须是跨账户外部存储：%+v", external.StorageBoundary.Value)
	}
	if external.CostEgress.Value == nil || external.CostEgress.Value.Egress.Level != EgressRiskMedium || !external.CostEgress.Value.Egress.RequiresApproval {
		t.Errorf("外部目录表连接必须有中等 egress 风险并需要审批：%+v", external.CostEgress.Value)
	}
	backup, ok := external.ResponsibilityMatrix.Value.OwnerFor(ResponsibilityBackup)
	if !ok || backup.Owner != OwnerUndefined || !backup.Undefined {
		t.Errorf("外部目录表连接的备份责任必须显式未界定：%+v", backup)
	}

	// FDW：多数区块未采集，并说明不管理表格式生命周期。
	missing := 0
	for name, block := range interopBlocks(fdw) {
		if block.Collected {
			continue
		}
		missing++
		if !strings.Contains(block.Reason, "FDW 连接不管理表格式生命周期") {
			t.Errorf("FDW 连接未采集区块 %s 必须说明不管理表格式生命周期，得到 %q", name, block.Reason)
		}
	}
	if missing <= 4 {
		t.Errorf("FDW 连接应有多数区块未采集，当前 %d / 8", missing)
	}
	if fdw.EngineAccess.Value == nil || len(fdw.EngineAccess.Value.Engines) != 1 || fdw.EngineAccess.Value.Engines[0].AccessPath != AccessPathFDW {
		t.Errorf("FDW 连接只应提供一条 fdw 只读访问路径：%+v", fdw.EngineAccess.Value)
	}
}

// ---------------------------------------------------------------------------
// 责任矩阵
// ---------------------------------------------------------------------------

func TestInteropResponsibilityMatrixDoesNotDefaultUndefined(t *testing.T) {
	if got := NormalizeResponsibilityOwner(""); got != OwnerUndefined {
		t.Fatalf("空归属必须判为未界定，得到 %q", got)
	}
	if got := NormalizeResponsibilityOwner("platform"); got != OwnerUndefined {
		t.Fatalf("未知归属不能默认写成平台，得到 %q", got)
	}
	if got := NormalizeResponsibilityOwner(" local-platform "); got != OwnerLocalPlatform {
		t.Fatalf("已知归属应保留，得到 %q", got)
	}

	// 缺失责任维度必须补成显式的未界定行，而不是省略或默认归给平台。
	partial := BuildResponsibilityMatrix([]ResponsibilityItem{
		{Area: ResponsibilityCatalogMetadata, Owner: OwnerLocalPlatform, Detail: "本地目录"},
		{Area: ResponsibilityBackup, Owner: "", Detail: ""},
		{Area: ResponsibilityPermissionPolicy, Owner: "unknown-owner", Detail: ""},
	}, "部分责任项未界定")
	if err := partial.Validate(); err != nil {
		t.Fatalf("构造出的责任矩阵应自洽：%v", err)
	}
	if partial.UndefinedCount != 6 || partial.DefinedCount != 1 {
		t.Fatalf("未界定项统计错误：%+v", partial)
	}
	for _, area := range []ResponsibilityArea{ResponsibilityBackup, ResponsibilityPermissionPolicy} {
		row, ok := partial.OwnerFor(area)
		if !ok || row.Owner != OwnerUndefined || !row.Undefined {
			t.Fatalf("责任维度 %s 必须显式未界定：%+v", area, row)
		}
		if strings.TrimSpace(row.Detail) == "" {
			t.Fatalf("未界定行必须写明说明：%+v", row)
		}
	}
	if partial.Items[0].Area != ResponsibilityCatalogMetadata {
		t.Fatalf("责任矩阵必须按路线图顺序排列：%+v", partial.Items)
	}

	// 手工矩阵若把未界定伪装成本地平台，必须被拒绝。
	disguised := partial
	disguised.Items = append([]ResponsibilityItem{}, partial.Items...)
	for index := range disguised.Items {
		if disguised.Items[index].Area == ResponsibilityBackup {
			disguised.Items[index].Owner = OwnerLocalPlatform
			disguised.Items[index].OwnerNote = "本地平台"
			disguised.Items[index].Undefined = true
		}
	}
	if err := disguised.Validate(); err == nil {
		t.Fatal("未界定标记与归属不一致的责任矩阵必须被拒绝")
	}

	// 缺少维度同样被拒绝，不能只展示已界定的部分。
	truncated := partial
	truncated.Items = append([]ResponsibilityItem{}, partial.Items[1:]...)
	if err := truncated.Validate(); err == nil {
		t.Fatal("缺少责任维度的矩阵必须被拒绝")
	}

	// 演示数据：托管连接无未界定项，外部目录表连接恰好备份未界定。
	state := NewState()
	managed := interopBoundaryForTest(t, state, "lakeview-iceberg-config")
	if managed.ResponsibilityMatrix.Value.UndefinedCount != 0 {
		t.Errorf("托管连接责任矩阵不应有未界定项：%+v", managed.ResponsibilityMatrix.Value)
	}
	external := interopBoundaryForTest(t, state, "glue-orders-demo")
	if external.ResponsibilityMatrix.Value.UndefinedCount != 1 {
		t.Errorf("外部目录表连接应只有备份一项未界定：%+v", external.ResponsibilityMatrix.Value)
	}
}

// ---------------------------------------------------------------------------
// 同步三态
// ---------------------------------------------------------------------------

func TestInteropCatalogSyncDistinguishesStates(t *testing.T) {
	states := CatalogSyncStates()
	if len(states) != 4 {
		t.Fatalf("同步状态应为四态：%+v", states)
	}
	for _, state := range states {
		if !state.Valid() {
			t.Fatalf("同步状态 %q 应合法", state)
		}
	}
	if SyncStateNotConfigured == SyncStateFailed || SyncStateFailed == SyncStateNotCollected || SyncStateNotConfigured == SyncStateNotCollected {
		t.Fatal("未配置、失败与未采集必须是不同取值")
	}
	if SyncStateSynchronized.Configured() != true || SyncStateFailed.Configured() != true {
		t.Fatal("同步正常与同步失败都表示已配置同步")
	}
	if SyncStateNotConfigured.Configured() || SyncStateNotCollected.Configured() {
		t.Fatal("未配置与未采集都不能被当作已配置同步")
	}
	if !SyncStateFailed.NeedsAttention() || SyncStateNotConfigured.NeedsAttention() {
		t.Fatal("只有同步失败需要人工复核")
	}

	state := NewState()
	managed := interopBoundaryForTest(t, state, "lakeview-iceberg-config").CatalogSync.Value
	if managed == nil || managed.State != SyncStateSynchronized || len(managed.Errors) != 0 || managed.LastRefreshAt == nil || managed.LagSeconds == nil || managed.Cursor == "" {
		t.Fatalf("托管连接应为同步正常：%+v", managed)
	}
	external := interopBoundaryForTest(t, state, "glue-orders-demo").CatalogSync.Value
	if external == nil || external.State != SyncStateFailed || len(external.Errors) == 0 || external.Cursor == "" {
		t.Fatalf("外部目录表连接应为同步失败并带错误清单与游标：%+v", external)
	}
	fdw := interopBoundaryForTest(t, state, "pg-orders-demo").CatalogSync.Value
	if fdw == nil || fdw.State != SyncStateNotConfigured || fdw.Mode != SyncModeNone || fdw.IntervalSeconds != nil || fdw.LastRefreshAt != nil || len(fdw.Errors) != 0 {
		t.Fatalf("FDW 连接应为已确认的未配置同步：%+v", fdw)
	}

	// 互斥字段混用必须被拒绝：未配置不能携带错误，失败必须携带错误，未采集不能带游标或刷新时间。
	interval := 300
	refreshed := time.Now()
	base := CatalogSync{Mode: SyncModeNone, State: SyncStateNotConfigured, StateReason: "未配置"}
	invalid := []struct {
		name string
		sync CatalogSync
	}{
		{"未配置带错误", CatalogSync{Mode: SyncModeNone, State: SyncStateNotConfigured, StateReason: "未配置", Errors: []CatalogSyncError{{Code: "boom", Message: "不应出现"}}}},
		{"未配置带游标", CatalogSync{Mode: SyncModeNone, State: SyncStateNotConfigured, StateReason: "未配置", Cursor: "cursor"}},
		{"未配置带间隔", CatalogSync{Mode: SyncModeNone, State: SyncStateNotConfigured, StateReason: "未配置", IntervalSeconds: &interval}},
		{"失败无错误", CatalogSync{Mode: SyncModePolling, State: SyncStateFailed, StateReason: "失败"}},
		{"失败声明为 none", CatalogSync{Mode: SyncModeNone, State: SyncStateFailed, StateReason: "失败", Errors: []CatalogSyncError{{Code: "boom", Message: "失败"}}}},
		{"未采集带刷新时间", CatalogSync{Mode: SyncModePolling, State: SyncStateNotCollected, StateReason: "未采集", LastRefreshAt: &refreshed}},
		{"同步正常带错误", CatalogSync{Mode: SyncModePolling, State: SyncStateSynchronized, StateReason: "正常", LastRefreshAt: &refreshed, LagSeconds: &interval, Cursor: "c", Errors: []CatalogSyncError{{Code: "boom", Message: "不应出现"}}}},
		{"缺少原因", CatalogSync{Mode: SyncModeNone, State: SyncStateNotConfigured}},
	}
	if err := base.Validate(); err != nil {
		t.Fatalf("合法的未配置同步应通过校验：%v", err)
	}
	for _, test := range invalid {
		if err := test.sync.Validate(); err == nil {
			t.Errorf("同步状态用例 %q 必须被拒绝：%+v", test.name, test.sync)
		}
	}
}

// ---------------------------------------------------------------------------
// 引擎读写矩阵与凭证下发
// ---------------------------------------------------------------------------

func TestInteropEngineMatrixReadWriteAndCredentials(t *testing.T) {
	state := NewState()
	managed := interopBoundaryForTest(t, state, "lakeview-iceberg-config").EngineAccess.Value
	if managed == nil {
		t.Fatal("托管连接必须有引擎矩阵")
	}
	writable := make([]string, 0, len(managed.Engines))
	for _, engine := range managed.Engines {
		if !engine.Readable {
			t.Errorf("托管连接演示引擎 %s 应可读", engine.EngineID)
		}
		if engine.Writable {
			writable = append(writable, engine.EngineID)
			continue
		}
		if len(nonEmptyStrings(engine.WriteConstraints)) == 0 {
			t.Errorf("不可写引擎 %s 必须写明写入约束", engine.EngineID)
		}
	}
	if len(writable) != 1 || writable[0] != "flink" {
		t.Fatalf("托管连接只应有 Flink 可写，得到 %+v", writable)
	}
	credentialModes := make(map[string]CredentialMode, len(managed.Engines))
	for _, engine := range managed.Engines {
		credentialModes[engine.EngineID] = engine.CredentialMode
		if !engine.CredentialMode.Valid() {
			t.Errorf("引擎 %s 的凭证模式非法：%q", engine.EngineID, engine.CredentialMode)
		}
	}
	if credentialModes["flink"] != CredentialVended {
		t.Errorf("Flink 应通过凭证下发访问：%q", credentialModes["flink"])
	}
	if credentialModes["bi-engine"] != CredentialNone {
		t.Errorf("外部 BI 不应持有对象存储凭证：%q", credentialModes["bi-engine"])
	}

	external := interopBoundaryForTest(t, state, "glue-orders-demo").EngineAccess.Value
	for _, engine := range external.Engines {
		if engine.Writable {
			t.Errorf("外部目录表连接的引擎 %s 不应声明可写", engine.EngineID)
		}
		if len(nonEmptyStrings(engine.WriteConstraints)) == 0 {
			t.Errorf("外部目录表连接的不可写引擎 %s 必须写明写入约束", engine.EngineID)
		}
	}
	fdw := interopBoundaryForTest(t, state, "pg-orders-demo").EngineAccess.Value
	if len(fdw.Engines) != 1 || !fdw.Engines[0].Readable || fdw.Engines[0].Writable || fdw.Engines[0].AccessPath != AccessPathFDW {
		t.Fatalf("FDW 连接只应有只读 fdw 路径：%+v", fdw.Engines)
	}

	// 校验：不可写却没有写入约束、未知凭证模式与空矩阵都必须被拒绝。
	if err := (EngineAccessMatrix{Engines: []EngineAccess{{EngineID: "x", EngineName: "X", AccessPath: AccessPathNative, Readable: true, CredentialMode: CredentialNone}}}).Validate(); err == nil {
		t.Fatal("不可写但未写约束的引擎必须被拒绝")
	}
	if err := (EngineAccessMatrix{Engines: []EngineAccess{{EngineID: "x", EngineName: "X", AccessPath: "gateway", Readable: true, CredentialMode: CredentialNone, WriteConstraints: []string{"只读"}}}}).Validate(); err == nil {
		t.Fatal("未知访问路径必须被拒绝")
	}
	if err := (EngineAccessMatrix{Engines: []EngineAccess{{EngineID: "x", EngineName: "X", AccessPath: AccessPathNative, Readable: true, CredentialMode: "password", WriteConstraints: []string{"只读"}}}}).Validate(); err == nil {
		t.Fatal("未知凭证模式必须被拒绝")
	}
	if err := (EngineAccessMatrix{}).Validate(); err == nil {
		t.Fatal("空引擎矩阵必须被拒绝")
	}
}

// ---------------------------------------------------------------------------
// 表类型责任与本地资产对齐
// ---------------------------------------------------------------------------

func TestInteropTableTypesAlignWithLocalAssetCatalog(t *testing.T) {
	state := NewState()
	managed := interopBoundaryForTest(t, state, "lakeview-iceberg-config")
	summary := managed.TableTypes.Value
	if summary == nil {
		t.Fatal("托管连接必须有表类型责任表")
	}

	localCounts := make(map[AssetTableType]int)
	for _, asset := range state.Snapshot().Assets {
		profile, ok := state.AssetProfileByID(asset.ID)
		if !ok {
			continue
		}
		localCounts[profile.TableType]++
	}
	// 逐行核对：登记的本地资产必须存在，且表类型与本地资产画像完全一致。
	for _, row := range summary.Tables {
		if !row.TableType.Valid() {
			t.Fatalf("表类型必须复用本地 AssetTableType 枚举，得到 %q", row.TableType)
		}
		if len(row.LocalAssetIDs) > row.Count {
			t.Fatalf("表类型 %s 登记的本地资产数量超过总数：%+v", row.TableType, row)
		}
		for _, assetID := range row.LocalAssetIDs {
			profile, ok := state.AssetProfileByID(assetID)
			if !ok {
				t.Fatalf("表类型 %s 引用了本地目录不存在的资产 %q", row.TableType, assetID)
			}
			if profile.TableType != row.TableType {
				t.Fatalf("资产 %q 在本地目录是 %q，与互操作声明的 %q 矛盾", assetID, profile.TableType, row.TableType)
			}
		}
	}
	managedRow, ok := summary.Row(TableTypeManaged)
	if !ok || managedRow.Count != 1 || len(managedRow.LocalAssetIDs) != 1 || managedRow.LocalAssetIDs[0] != "orders" {
		t.Fatalf("托管表行必须与本地 orders 资产一致：%+v", managedRow)
	}
	externalRow, ok := summary.Row(TableTypeExternal)
	if !ok || externalRow.Count != 1 || len(externalRow.LocalAssetIDs) != 1 || externalRow.LocalAssetIDs[0] != "events" {
		t.Fatalf("外部表行必须与本地 events 资产一致：%+v", externalRow)
	}
	catalogRow, ok := summary.Row(TableTypeExternalCatalog)
	if !ok || catalogRow.Count != 0 || len(catalogRow.LocalAssetIDs) != 0 {
		t.Fatalf("托管连接不应声明外部目录表：%+v", catalogRow)
	}

	// 托管连接声明的本地资产集合必须等于本地目录中 managed + external 资产集合。
	managedLocal := make(map[string]bool)
	for _, row := range summary.Tables {
		if row.TableType != TableTypeManaged && row.TableType != TableTypeExternal {
			continue
		}
		for _, assetID := range row.LocalAssetIDs {
			managedLocal[assetID] = true
		}
		if row.Count != len(row.LocalAssetIDs) {
			t.Errorf("本地目录内的表类型 %s 数量必须与登记资产数一致：%d vs %d", row.TableType, row.Count, len(row.LocalAssetIDs))
		}
	}
	for _, asset := range state.Snapshot().Assets {
		profile, ok := state.AssetProfileByID(asset.ID)
		if !ok {
			continue
		}
		if profile.TableType == TableTypeManaged || profile.TableType == TableTypeExternal {
			if !managedLocal[asset.ID] {
				t.Errorf("本地 %s 资产 %q 必须在托管连接的表类型责任表中出现", profile.TableType, asset.ID)
			}
		}
	}
	for assetID := range managedLocal {
		profile, _ := state.AssetProfileByID(assetID)
		if profile.TableType != TableTypeManaged && profile.TableType != TableTypeExternal {
			t.Errorf("托管连接声明了非托管 / 非外部类型的本地资产 %q（%s）", assetID, profile.TableType)
		}
	}

	// 本地外部目录表（inventory）由远端连接承载，不能被托管连接认领。
	inventory, ok := state.AssetProfileByID("inventory")
	if !ok || inventory.TableType != TableTypeExternalCatalog {
		t.Fatalf("本地资产 inventory 应为外部目录表：%+v", inventory)
	}
	if managedLocal["inventory"] {
		t.Error("外部目录表不能同时出现在托管连接的表类型责任表中")
	}
	remote := interopBoundaryForTest(t, state, "glue-orders-demo").TableTypes.Value
	remoteRow, ok := remote.Row(TableTypeExternalCatalog)
	if !ok || remoteRow.Count == 0 {
		t.Fatalf("远端连接必须披露外部目录表数量：%+v", remoteRow)
	}
	if len(remoteRow.LocalAssetIDs) != 0 {
		t.Errorf("远端表不在本地资产目录中，不能登记本地资产 ID：%+v", remoteRow)
	}

	// 页码：本地 managed + external + external-catalog 资产都必须出现在本地类型分布中，
	// 这里用本地分布作为“不被互操作声明覆盖”的基准，避免两边各自漂移。
	if localCounts[TableTypeManaged] == 0 || localCounts[TableTypeExternal] == 0 || localCounts[TableTypeExternalCatalog] == 0 {
		t.Fatalf("本地演示目录缺少表类型基准：%+v", localCounts)
	}
}

// ---------------------------------------------------------------------------
// Egress 风险等级
// ---------------------------------------------------------------------------

func TestInteropEgressRiskLevelsAndApproval(t *testing.T) {
	state := NewState()
	managed := interopBoundaryForTest(t, state, "lakeview-iceberg-config").CostEgress.Value
	if managed == nil || managed.Egress.Level != EgressRiskNone || managed.Egress.RequiresApproval {
		t.Fatalf("托管连接应无 egress 风险：%+v", managed)
	}
	external := interopBoundaryForTest(t, state, "glue-orders-demo").CostEgress.Value
	if external == nil || external.Egress.Level != EgressRiskMedium || !external.Egress.RequiresApproval || !external.Egress.CrossRegion {
		t.Fatalf("外部目录表连接应为中等跨区域 egress 风险且需要审批：%+v", external)
	}
	fdw := interopBoundaryForTest(t, state, "pg-orders-demo").CostEgress.Value
	if fdw == nil || fdw.Egress.Level != EgressRiskLow || fdw.Egress.CrossRegion || fdw.Egress.PublicInternet {
		t.Fatalf("FDW 连接应为内网低风险：%+v", fdw)
	}

	for _, level := range EgressRiskLevels() {
		if !level.Valid() {
			t.Fatalf("风险等级 %q 应合法", level)
		}
	}
	if !EgressRiskMedium.RequiresApprovalByDefault() || !EgressRiskHigh.RequiresApprovalByDefault() {
		t.Fatal("中 / 高等级都应按默认要求审批")
	}
	if EgressRiskNone.RequiresApprovalByDefault() || EgressRiskLow.RequiresApprovalByDefault() {
		t.Fatal("无 / 低等级不应默认要求审批")
	}

	invalid := []EgressRisk{
		{Level: "critical", Description: "未知等级"},
		{Level: EgressRiskNone, CrossRegion: true, Description: "无风险却声明跨区域"},
		{Level: EgressRiskNone, PublicInternet: true, Description: "无风险却声明公网"},
		{Level: EgressRiskLow, RequiresApproval: true, Description: "低风险却声明需要审批"},
		{Level: EgressRiskMedium, Description: ""},
	}
	for _, risk := range invalid {
		if err := risk.Validate(); err == nil {
			t.Errorf("Egress 风险用例必须被拒绝：%+v", risk)
		}
	}
}

// ---------------------------------------------------------------------------
// HTTP 契约：未知连接 404、camelCase、SSE 隔离
// ---------------------------------------------------------------------------

func TestInteropUnknownConnectionReturnsNotFound(t *testing.T) {
	state := NewState()
	server := httptest.NewServer(NewHandler(state, ""))
	defer server.Close()

	response, err := http.Get(server.URL + "/api/v1/federation/connections/not-a-connection/interop")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("未知连接应返回 404，得到 %d", response.StatusCode)
	}
	var missing Record[InteropBoundary]
	if err := json.NewDecoder(response.Body).Decode(&missing); err != nil {
		t.Fatal(err)
	}
	if missing.State != DataStateNotConnected || missing.Value != nil || strings.TrimSpace(missing.Reason) == "" {
		t.Fatalf("未知连接必须是 not-connected 且 value 为空：%+v", missing)
	}
	assertDemoInteropEvidence(t, "unknown.record", missing.Evidence)

	ok, err := http.Get(server.URL + "/api/v1/federation/connections/lakeview-iceberg-config/interop")
	if err != nil {
		t.Fatal(err)
	}
	defer ok.Body.Close()
	if ok.StatusCode != http.StatusOK {
		t.Fatalf("已知连接应返回 200，得到 %d", ok.StatusCode)
	}
	var record Record[InteropBoundary]
	if err := json.NewDecoder(ok.Body).Decode(&record); err != nil {
		t.Fatal(err)
	}
	if record.State != DataStateCollected || record.Value == nil || record.Value.ConnectionID != "lakeview-iceberg-config" {
		t.Fatalf("已知连接应返回已采集的互操作载荷：%+v", record)
	}
}

func TestInteropKnownConnectionWithoutDemoDataIsNotCollected(t *testing.T) {
	state := NewState()
	// 只在内存中追加一个没有互操作演示数据的连接，验证「连接存在但未编排」的状态语义。
	state.mu.Lock()
	state.snapshot.Federation.Connections = append(state.snapshot.Federation.Connections, FederationConnection{
		ID: "unmapped-demo", Name: "未编排连接", Kind: "catalog", Provider: "Iceberg REST",
		Origin: "demo", Status: "unverified", Access: "unverified", Capabilities: []string{}, Health: []FederationHealth{}, Mappings: []FederationMapping{},
	})
	state.mu.Unlock()

	server := httptest.NewServer(NewHandler(state, ""))
	defer server.Close()
	response, err := http.Get(server.URL + "/api/v1/federation/connections/unmapped-demo/interop")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("连接存在但未编排时应返回 200 + not-collected，得到 %d", response.StatusCode)
	}
	var record Record[InteropBoundary]
	if err := json.NewDecoder(response.Body).Decode(&record); err != nil {
		t.Fatal(err)
	}
	if record.State != DataStateNotCollected || record.Value != nil || strings.TrimSpace(record.Reason) == "" {
		t.Fatalf("未编排的连接必须是 not-collected：%+v", record)
	}
}

func TestInteropJSONUsesCamelCaseContract(t *testing.T) {
	state := NewState()
	boundary := interopBoundaryForTest(t, state, "glue-orders-demo")
	payload, err := json.Marshal(boundary)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "interopBoundary",
		"connectionId", "connectionName", "connectionKind", "access", "readOnlyIntentVerified", "accessNote",
		"catalogOwnership", "storageBoundary", "engineAccess", "tableTypes", "catalogSync",
		"writeConflicts", "costEgress", "responsibilityMatrix", "note", "evidence",
	)
	ownership, _ := decoded["catalogOwnership"].(map[string]any)
	requireJSONKeys(t, ownership, "interopBoundary.catalogOwnership", "collected", "value", "evidence")
	ownershipValue, _ := ownership["value"].(map[string]any)
	requireJSONKeys(t, ownershipValue, "interopBoundary.catalogOwnership.value",
		"catalogType", "catalogOwner", "metadataPointerManager", "databaseCount", "tableCount", "scopeNote", "note")
	syncBlock, _ := decoded["catalogSync"].(map[string]any)
	syncValue, _ := syncBlock["value"].(map[string]any)
	requireJSONKeys(t, syncValue, "interopBoundary.catalogSync.value",
		"mode", "state", "stateReason", "intervalSeconds", "lastRefreshAt", "lagSeconds", "cursor", "errors", "note")
	firstError, _ := syncValue["errors"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstError, "interopBoundary.catalogSync.value.errors[]", "code", "message", "occurredAt", "retryable")
	engineBlock, _ := decoded["engineAccess"].(map[string]any)
	engineValue, _ := engineBlock["value"].(map[string]any)
	firstEngine, _ := engineValue["engines"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstEngine, "interopBoundary.engineAccess.value.engines[]",
		"engineId", "engineName", "accessPath", "readable", "writable", "credentialMode", "writeConstraints", "note")
	tableBlock, _ := decoded["tableTypes"].(map[string]any)
	tableValue, _ := tableBlock["value"].(map[string]any)
	firstTable, _ := tableValue["tables"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstTable, "interopBoundary.tableTypes.value.tables[]",
		"tableType", "count", "localAssetIds", "storageOwner", "metadataOwner", "deleteOwner", "difference", "note")
	costBlock, _ := decoded["costEgress"].(map[string]any)
	costValue, _ := costBlock["value"].(map[string]any)
	requireJSONKeys(t, costValue, "interopBoundary.costEgress.value", "refreshCost", "queryCost", "egress", "billingNote")
	egress, _ := costValue["egress"].(map[string]any)
	requireJSONKeys(t, egress, "interopBoundary.costEgress.value.egress",
		"level", "crossCloud", "crossRegion", "publicInternet", "requiresApproval", "description", "note")
	matrixBlock, _ := decoded["responsibilityMatrix"].(map[string]any)
	matrixValue, _ := matrixBlock["value"].(map[string]any)
	requireJSONKeys(t, matrixValue, "interopBoundary.responsibilityMatrix.value", "items", "definedCount", "undefinedCount", "note")
	firstItem, _ := matrixValue["items"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstItem, "interopBoundary.responsibilityMatrix.value.items[]", "area", "owner", "ownerNote", "detail", "undefined")
	conflictBlock, _ := decoded["writeConflicts"].(map[string]any)
	conflictValue, _ := conflictBlock["value"].(map[string]any)
	requireJSONKeys(t, conflictValue, "interopBoundary.writeConflicts.value",
		"conflictCount", "lastConflictAt", "commitFailureCount", "failureReasons", "engines", "advisory", "advisoryOnly", "note")
	assertNoSnakeCaseKeys(t, decoded, "interopBoundary")
}

func TestInteropStaysOutOfRealtimeSnapshot(t *testing.T) {
	payload, err := json.Marshal(NewState().Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, leaked := range []string{
		`"catalogOwnership"`, `"metadataPointerManager"`, `"storageBoundary"`, `"engineAccess"`,
		`"tableTypes"`, `"catalogSync"`, `"writeConflicts"`, `"costEgress"`,
		`"responsibilityMatrix"`, `"credentialMode"`, `"advisoryOnly"`, `"egress"`,
		`"interop"`, `"readOnlyIntentVerified"`,
	} {
		if strings.Contains(text, leaked) {
			t.Fatalf("2 秒 SSE 快照不应携带互操作域字段 %s：%s", leaked, leaked)
		}
	}
}

func TestInteropAccessIntentAndConnectionValidation(t *testing.T) {
	state := NewState()
	boundary := interopBoundaryForTest(t, state, "glue-orders-demo")
	if err := boundary.Validate(); err != nil {
		t.Fatalf("演示载荷应合法：%v", err)
	}
	verifiedReadWrite := boundary
	verifiedReadWrite.Access = "read-write"
	verifiedReadWrite.ReadOnlyIntentVerified = true
	if err := verifiedReadWrite.Validate(); err == nil {
		t.Fatal("读写连接不能声明远端已验证只读")
	}
	unknownAccess := boundary
	unknownAccess.Access = "read"
	if err := unknownAccess.Validate(); err == nil {
		t.Fatal("未知访问模式必须被拒绝")
	}
	unknownKind := boundary
	unknownKind.ConnectionKind = "stream"
	if err := unknownKind.Validate(); err == nil {
		t.Fatal("未知连接类型必须被拒绝")
	}
}

func TestInteropDeepCopyProtectsDemoState(t *testing.T) {
	state := NewState()
	first := interopBoundaryForTest(t, state, "glue-orders-demo")
	first.EngineAccess.Value.Engines[0].EngineName = "mutated"
	first.EngineAccess.Value.Engines[0].WriteConstraints[0] = "mutated"
	first.ResponsibilityMatrix.Value.Items[0].OwnerNote = "mutated"
	first.CatalogSync.Value.Errors[0].Message = "mutated"
	first.WriteConflicts.Value.FailureReasons[0] = "mutated"
	managed := interopBoundaryForTest(t, state, "lakeview-iceberg-config")
	managed.TableTypes.Value.Tables[1].LocalAssetIDs[0] = "mutated"
	second := interopBoundaryForTest(t, state, "glue-orders-demo")
	if second.EngineAccess.Value.Engines[0].EngineName == "mutated" ||
		second.EngineAccess.Value.Engines[0].WriteConstraints[0] == "mutated" ||
		second.ResponsibilityMatrix.Value.Items[0].OwnerNote == "mutated" ||
		second.CatalogSync.Value.Errors[0].Message == "mutated" ||
		second.WriteConflicts.Value.FailureReasons[0] == "mutated" {
		t.Fatal("互操作载荷必须深拷贝，调用方不能修改共享演示状态")
	}
	if got := interopBoundaryForTest(t, state, "lakeview-iceberg-config").TableTypes.Value.Tables[1].LocalAssetIDs[0]; got != "events" {
		t.Fatalf("表类型责任的本地资产切片必须深拷贝，得到 %q", got)
	}
}
