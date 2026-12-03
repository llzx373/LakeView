package control

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func fieldSignature(fields []AssetField) string {
	parts := make([]string, len(fields))
	for index, field := range fields {
		parts[index] = fmt.Sprintf("%s:%s:%t", field.Name, field.Type, field.Nullable)
	}
	return strings.Join(parts, ",")
}

// 不同资产不得再共享固定 Schema、固定快照号和固定格式结论（路线图 6、9.1）。
func TestDemoAssetsPublishDistinctCatalogMetadata(t *testing.T) {
	assets := NewState().Snapshot().Assets
	if len(assets) != 5 {
		t.Fatalf("unexpected demo asset count: %d", len(assets))
	}
	seen := map[string]map[string]string{
		"currentSnapshotId": {},
		"schemaVersion":     {},
		"schemaFields":      {},
		"snapshotCommitted": {},
		"compression":       {},
		"maintenanceStatus": {},
		"snapshotActivity":  {},
	}
	for _, asset := range assets {
		if asset.SchemaVersion == "" || asset.MaintenanceStatus == "" {
			t.Fatalf("asset %s is missing catalog metadata: %+v", asset.ID, asset)
		}
		if len(asset.SchemaFields) == 0 {
			t.Fatalf("asset %s must publish its own schema fields", asset.ID)
		}
		// customer_360 是逻辑视图：步骤 11 起不再声明物理快照 / 文件格式，
		// 避免概览页把目录占位值当成真实快照证据。
		if asset.ID == "customer" {
			if asset.CurrentSnapshotID != "" || asset.SnapshotCommittedAt != nil ||
				len(asset.SnapshotActivity) != 0 || asset.Snapshots != 0 ||
				asset.FileFormat != "" || asset.Compression != "" {
				t.Fatalf("view asset %s must not claim physical snapshot metadata: %+v", asset.ID, asset)
			}
		} else {
			if asset.CurrentSnapshotID == "" || asset.FileFormat == "" || asset.Compression == "" {
				t.Fatalf("asset %s is missing catalog metadata: %+v", asset.ID, asset)
			}
			if len(asset.SnapshotActivity) != 8 {
				t.Fatalf("asset %s snapshot activity must drive 8 bars, got %d", asset.ID, len(asset.SnapshotActivity))
			}
			for _, value := range asset.SnapshotActivity {
				if value <= 0 {
					t.Fatalf("asset %s snapshot activity must stay positive, got %v", asset.ID, asset.SnapshotActivity)
				}
			}
			if asset.SnapshotCommittedAt == nil {
				t.Fatalf("asset %s must publish its snapshot commit time", asset.ID)
			}
		}
		keys := map[string]string{
			"schemaVersion":     asset.SchemaVersion,
			"schemaFields":      fieldSignature(asset.SchemaFields),
			"maintenanceStatus": asset.MaintenanceStatus,
		}
		if asset.ID != "customer" {
			keys["currentSnapshotId"] = asset.CurrentSnapshotID
			keys["snapshotCommitted"] = asset.SnapshotCommittedAt.Format(time.RFC3339Nano)
			keys["compression"] = asset.Compression
			keys["snapshotActivity"] = fmt.Sprint(asset.SnapshotActivity)
		}
		for group, key := range keys {
			if previous, exists := seen[group][key]; exists {
				t.Fatalf("asset %s shares %s %q with %s", asset.ID, group, key, previous)
			}
			seen[group][key] = asset.ID
		}
	}
}

// 演示目录必须如实标记为 demo：source 写明真实产生者，且不冒充观测时间。
func TestDemoAssetsDeclareDemoEvidence(t *testing.T) {
	for _, asset := range NewState().Snapshot().Assets {
		evidence := asset.Evidence
		if !evidence.Valid() {
			t.Fatalf("asset %s carries invalid evidence: %+v", asset.ID, evidence)
		}
		if evidence.Origin != OriginDemo {
			t.Fatalf("asset %s must be demo evidence, got %q", asset.ID, evidence.Origin)
		}
		if evidence.Source != "内置演示目录" {
			t.Fatalf("asset %s must name the real producer, got %q", asset.ID, evidence.Source)
		}
		if evidence.Window == "" || !evidence.IsEstimate {
			t.Fatalf("asset %s evidence must record a window and the estimate flag: %+v", asset.ID, evidence)
		}
		if evidence.ObservedAt != nil {
			t.Fatalf("asset %s must not claim an observation time: %+v", asset.ID, evidence)
		}
	}
}

// 克隆快照不得与内部缓存共享 Schema 字段、快照活跃度或提交时间指针。
func TestSnapshotCloneDeepCopiesAssetMetadata(t *testing.T) {
	state := NewState()
	first := state.Snapshot()
	if len(first.Assets) == 0 {
		t.Fatal("expected demo assets")
	}
	asset := first.Assets[0]
	if len(asset.SchemaFields) == 0 || len(asset.SnapshotActivity) == 0 || asset.SnapshotCommittedAt == nil {
		t.Fatalf("demo asset is missing catalog metadata: %+v", asset)
	}
	first.Assets[0].SchemaFields[0].Name = "mutated_column"
	first.Assets[0].SnapshotActivity[0] = -1
	*first.Assets[0].SnapshotCommittedAt = time.Time{}

	second := state.Snapshot()
	if second.Assets[0].SchemaFields[0].Name != "order_id" {
		t.Fatalf("clone shares schema field backing array: %+v", second.Assets[0].SchemaFields[0])
	}
	if second.Assets[0].SnapshotActivity[0] <= 0 {
		t.Fatalf("clone shares snapshot activity backing array: %v", second.Assets[0].SnapshotActivity)
	}
	if second.Assets[0].SnapshotCommittedAt == nil || second.Assets[0].SnapshotCommittedAt.IsZero() {
		t.Fatalf("clone shares the committed-at pointer: %v", second.Assets[0].SnapshotCommittedAt)
	}
	if second.Assets[0].SnapshotCommittedAt == first.Assets[0].SnapshotCommittedAt {
		t.Fatal("clone must allocate a new committed-at pointer")
	}
}

// 提交流水必须引用资产模型中的当前快照，而不是另一处硬编码的快照号。
func TestCommitEventReferencesAssetSnapshot(t *testing.T) {
	snapshot := NewState().Snapshot()
	var orders *Asset
	for index := range snapshot.Assets {
		if snapshot.Assets[index].ID == "orders" {
			orders = &snapshot.Assets[index]
		}
	}
	if orders == nil {
		t.Fatal("demo catalog must contain the orders asset")
	}
	found := false
	for _, event := range snapshot.Events {
		if event.Type != "commit" {
			continue
		}
		found = true
		if !strings.Contains(event.Detail, orders.Name) || !strings.Contains(event.Detail, orders.CurrentSnapshotID) {
			t.Fatalf("commit event must reference the asset snapshot, got %q", event.Detail)
		}
	}
	if !found {
		t.Fatal("expected a commit event in the initial snapshot")
	}
}

// 新增目录字段必须通过 camelCase JSON 暴露给前端，供深链接与证据展示复用。
func TestAssetJSONExposesCatalogMetadata(t *testing.T) {
	payload, err := json.Marshal(NewState().Snapshot().Assets[0])
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, key := range []string{
		`"schemaVersion"`, `"schemaFields"`, `"name"`, `"type"`, `"nullable"`,
		`"currentSnapshotId"`, `"snapshotCommittedAt"`, `"compression"`, `"fileFormat"`,
		`"maintenanceStatus"`, `"snapshotActivity"`, `"evidence"`, `"origin":"demo"`,
	} {
		if !strings.Contains(text, key) {
			t.Fatalf("asset JSON missing %s: %s", key, text)
		}
	}
}
