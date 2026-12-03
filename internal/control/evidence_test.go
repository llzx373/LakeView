package control

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestEvidenceBuildersRecordHonestOrigins(t *testing.T) {
	observed := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name         string
		build        func() EvidenceMeta
		wantOrigin   EvidenceOrigin
		wantObserved *time.Time
		wantEstimate bool
	}{
		{
			name: "runtime",
			build: func() EvidenceMeta {
				return RuntimeEvidence(observed, "podman stats", "最近一次采样", WithUnit("MiB"))
			},
			wantOrigin:   OriginRuntime,
			wantObserved: &observed,
		},
		{
			name:       "configuration",
			build:      func() EvidenceMeta { return ConfigurationEvidence("deploy/start.sh", "静态声明") },
			wantOrigin: OriginConfiguration,
		},
		{
			name:         "simulation",
			build:        func() EvidenceMeta { return SimulationEvidence(observed, "monitor-generator", "2 秒采样窗口") },
			wantOrigin:   OriginSimulation,
			wantObserved: &observed,
			wantEstimate: true,
		},
		{
			name:         "demo",
			build:        func() EvidenceMeta { return DemoEvidence("fixtures/demo.json", "手工演示数据") },
			wantOrigin:   OriginDemo,
			wantEstimate: true,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			meta := testCase.build()
			if meta.Origin != testCase.wantOrigin {
				t.Fatalf("origin = %q, want %q", meta.Origin, testCase.wantOrigin)
			}
			if !meta.Valid() {
				t.Fatalf("builder produced invalid evidence: %+v", meta)
			}
			if testCase.wantObserved == nil && meta.ObservedAt != nil {
				t.Fatalf("%s must not claim an observation time: %+v", testCase.name, meta)
			}
			if testCase.wantObserved != nil && (meta.ObservedAt == nil || !meta.ObservedAt.Equal(*testCase.wantObserved)) {
				t.Fatalf("%s observedAt = %v, want %v", testCase.name, meta.ObservedAt, *testCase.wantObserved)
			}
			if meta.IsEstimate != testCase.wantEstimate {
				t.Fatalf("%s isEstimate = %v, want %v", testCase.name, meta.IsEstimate, testCase.wantEstimate)
			}
			if meta.Source == "" || meta.Window == "" {
				t.Fatalf("%s must record a source and a window: %+v", testCase.name, meta)
			}
		})
	}
}

func TestEvidenceOptionsCanOverrideDefaults(t *testing.T) {
	meta := SimulationEvidence(time.Now(), "monitor-generator", "2 秒采样窗口",
		WithUnit(" ms "),
		WithRetention(" 仅当前会话 "),
		WithEstimate(false),
	)
	if meta.Unit != "ms" || meta.Retention != "仅当前会话" {
		t.Fatalf("options must be trimmed and applied: %+v", meta)
	}
	if meta.IsEstimate {
		t.Fatalf("explicit option must override the default estimate flag: %+v", meta)
	}
	observed := time.Now()
	overridden := ConfigurationEvidence("deploy/start.sh", "静态声明", WithObservedAt(observed))
	if overridden.ObservedAt == nil || !overridden.ObservedAt.Equal(observed) {
		t.Fatalf("WithObservedAt was not applied: %+v", overridden)
	}
}

func TestEvidenceValidRejectsUnknownOrigins(t *testing.T) {
	for _, origin := range EvidenceOrigins() {
		if !origin.Valid() {
			t.Fatalf("origin %q should be valid", origin)
		}
		if !(EvidenceMeta{Origin: origin}).Valid() {
			t.Fatalf("evidence with origin %q should be valid", origin)
		}
	}
	for _, origin := range []EvidenceOrigin{"", "unknown", "REALTIME", "local"} {
		if origin.Valid() {
			t.Fatalf("origin %q must be rejected", origin)
		}
	}
	if (EvidenceMeta{}).Valid() {
		t.Fatal("zero-value evidence must be invalid")
	}
}

func TestEvidenceAge(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	if _, ok := (EvidenceMeta{Origin: OriginConfiguration}).Age(now); ok {
		t.Fatal("configuration evidence has no observation time")
	}
	observed := now.Add(-90 * time.Second)
	age, ok := RuntimeEvidence(observed, "podman stats", "最近一次采样").Age(now)
	if !ok || age != 90*time.Second {
		t.Fatalf("age = %v, ok = %v, want 90s", age, ok)
	}
	future := now.Add(30 * time.Second)
	negativeAge, ok := RuntimeEvidence(future, "podman stats", "最近一次采样").Age(now)
	if !ok || negativeAge != -30*time.Second {
		t.Fatalf("negative age = %v, ok = %v, want -30s", negativeAge, ok)
	}
}

func TestEvidenceJSONUsesCamelCase(t *testing.T) {
	observed := time.Date(2026, 12, 3, 10, 30, 0, 0, time.UTC)
	meta := RuntimeEvidence(observed, "podman stats", "最近一次采样",
		WithUnit("MiB"),
		WithRetention("仅最近一次采样"),
	)
	payload, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, key := range []string{`"origin":"runtime"`, `"observedAt":"2026-12-03T10:30:00Z"`, `"source":"podman stats"`, `"window":"最近一次采样"`, `"unit":"MiB"`, `"isEstimate":false`, `"retention":"仅最近一次采样"`} {
		if !strings.Contains(text, key) {
			t.Fatalf("evidence JSON missing %s: %s", key, text)
		}
	}
	configurationJSON, err := json.Marshal(ConfigurationEvidence("deploy/start.sh", "静态声明"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(configurationJSON), "observedAt") {
		t.Fatalf("configuration evidence must omit observedAt: %s", configurationJSON)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["origin"] != "runtime" || decoded["isEstimate"] != false {
		t.Fatalf("unexpected decoded evidence: %+v", decoded)
	}
}

func TestCollectionStatesStayDistinguishable(t *testing.T) {
	evidence := RuntimeEvidence(time.Now(), "podman stats", "最近一次采样")
	filled := NewCollection([]string{"orders"}, evidence)
	if filled.State != DataStateCollected || !filled.HasData() {
		t.Fatalf("unexpected filled collection: %+v", filled)
	}
	empty := NewCollection([]string{}, evidence)
	if empty.State != DataStateEmpty || empty.HasData() {
		t.Fatalf("empty collection must not be reported as collected: %+v", empty)
	}
	nilItems := NewCollection[string](nil, evidence)
	if nilItems.State != DataStateEmpty || nilItems.Items == nil {
		t.Fatalf("nil items must become an encoded empty array: %+v", nilItems)
	}
	payload, err := json.Marshal(nilItems)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(payload), `"items":[]`) {
		t.Fatalf("empty collection must encode items as []: %s", payload)
	}
	for _, state := range []DataState{DataStateNotCollected, DataStateNotConnected, DataStatePermissionDenied, DataStateCollectionFailed} {
		collection, err := NewMissingCollection[string](state, "  接口尚未接入  ", evidence)
		if err != nil {
			t.Fatalf("state %q should be accepted: %v", state, err)
		}
		if collection.State != state || collection.Items == nil || collection.Reason != "接口尚未接入" {
			t.Fatalf("unexpected missing collection: %+v", collection)
		}
		if collection.HasData() {
			t.Fatalf("missing collection %q must not claim data", state)
		}
	}
	for _, state := range []DataState{DataStateCollected, DataStateEmpty, "unknown"} {
		if _, err := NewMissingCollection[string](state, "reason", evidence); err == nil {
			t.Fatalf("state %q must be rejected for a missing collection", state)
		}
	}
}

func TestDataStateClassification(t *testing.T) {
	for _, state := range DataStates() {
		if !state.Valid() {
			t.Fatalf("state %q should be valid", state)
		}
	}
	if (DataState("")).Valid() || DataState("no-data").Valid() {
		t.Fatal("unknown data states must be rejected")
	}
	if DataStateEmpty.HasData() || DataStateNotCollected.HasData() || !DataStateCollected.HasData() {
		t.Fatal("only collected may report data")
	}
}

func TestRecordNilValueSemantics(t *testing.T) {
	evidence := DemoEvidence("内置演示目录", "单对象测试窗口")
	value := AssetProfile{AssetID: "orders", TableType: TableTypeManaged}
	collected := NewRecord(&value, evidence)
	if collected.State != DataStateCollected || !collected.HasData() {
		t.Fatalf("unexpected collected record: %+v", collected)
	}
	if collected.Value == nil || collected.Value.AssetID != "orders" {
		t.Fatal("collected record must carry the value")
	}
	if collected.ObservedAt != nil {
		t.Fatal("demo record must not claim an observation time")
	}
	payload, err := json.Marshal(collected)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"state":"collected"`, `"value":{"assetId":"orders"`, `"evidence":{"origin":"demo"`} {
		if !strings.Contains(string(payload), key) {
			t.Fatalf("record JSON missing %s: %s", key, payload)
		}
	}

	empty := NewRecord[AssetProfile](nil, evidence)
	if empty.State != DataStateEmpty || empty.HasData() {
		t.Fatalf("nil value must be reported as empty: %+v", empty)
	}
	emptyPayload, err := json.Marshal(empty)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(emptyPayload), `"value":null`) {
		t.Fatalf("empty record must encode value as null: %s", emptyPayload)
	}

	for _, state := range []DataState{DataStateNotCollected, DataStateNotConnected, DataStatePermissionDenied, DataStateCollectionFailed} {
		record, err := NewMissingRecord[AssetProfile](state, "  当前目录中没有该资产  ", evidence)
		if err != nil {
			t.Fatalf("state %q should be accepted: %v", state, err)
		}
		if record.State != state || record.Value != nil || record.Reason != "当前目录中没有该资产" || record.HasData() {
			t.Fatalf("unexpected missing record: %+v", record)
		}
		missingPayload, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(missingPayload), `"value":null`) || !strings.Contains(string(missingPayload), `"state":"`+string(state)+`"`) {
			t.Fatalf("missing record JSON must expose state and null value: %s", missingPayload)
		}
	}
	for _, state := range []DataState{DataStateCollected, DataStateEmpty, "unknown"} {
		if _, err := NewMissingRecord[AssetProfile](state, "reason", evidence); err == nil {
			t.Fatalf("state %q must be rejected for a missing record", state)
		}
	}
}
