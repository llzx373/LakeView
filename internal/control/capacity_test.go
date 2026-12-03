package control

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// deploy/start.sh 中的真实声明。镜像常量若与之不一致，下面测试必须失败。
var declaredContainers = []struct {
	name      string
	memoryMiB int
	replicas  int
	loop      string
}{
	{"lakeview-rustfs", 512, 4, "for i in 1 2 3 4; do"},
	{"lakeview-iceberg-rest", 640, 1, ""},
	{"lakeview-flink-jobmanager", 1000, 1, ""},
	{"lakeview-flink-taskmanager", 2300, 2, "for i in 1 2; do"},
	{"lakeview-starrocks-fe", 1280, 1, ""},
	{"lakeview-starrocks-be", 900, 3, "for i in 1 2 3; do"},
	{"lakeview-console", 256, 1, ""},
}

func readDeployScript(t *testing.T) string {
	t.Helper()
	path := filepath.Join("..", "..", "deploy", "start.sh")
	payload, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read deploy/start.sh: %v", err)
	}
	return string(payload)
}

func TestDeclaredCapacityMirrorsDeployScript(t *testing.T) {
	script := readDeployScript(t)
	memoryTotal := 0
	containerTotal := 0
	for _, container := range declaredContainers {
		declaration := "--memory " + strconv.Itoa(container.memoryMiB) + "m"
		if !strings.Contains(script, declaration) {
			t.Fatalf("%s must declare %q", container.name, declaration)
		}
		memoryTotal += container.memoryMiB * container.replicas
		containerTotal += container.replicas
		if container.replicas > 1 && !strings.Contains(script, container.loop) {
			t.Fatalf("%s should be replicated by %q", container.name, container.loop)
		}
	}
	found := regexp.MustCompile(`--memory\s+(\d+)m`).FindAllStringSubmatch(script, -1)
	if len(found) != len(declaredContainers) {
		t.Fatalf("deploy/start.sh declares %d --memory flags, mirror covers %d", len(found), len(declaredContainers))
	}
	if memoryTotal != DeclaredContainerMemoryMiB {
		t.Fatalf("declared memory total = %d MiB, mirror constant = %d MiB", memoryTotal, DeclaredContainerMemoryMiB)
	}
	if containerTotal != DeclaredContainerCount {
		t.Fatalf("declared container count = %d, mirror constant = %d", containerTotal, DeclaredContainerCount)
	}
}

func TestDeclaredClusterCapacityIsConfigurationEvidence(t *testing.T) {
	capacity := DeclaredClusterCapacity()
	if capacity.Configured.Unit != "MiB" {
		t.Fatalf("unexpected configured unit: %+v", capacity.Configured)
	}
	if capacity.Configured.Value != float64(DeclaredContainerMemoryMiB) {
		t.Fatalf("configured value = %v, want %d", capacity.Configured.Value, DeclaredContainerMemoryMiB)
	}
	evidence := capacity.Configured.Evidence
	if evidence.Origin != OriginConfiguration {
		t.Fatalf("configured capacity must be configuration evidence: %+v", evidence)
	}
	if evidence.ObservedAt != nil {
		t.Fatalf("configuration must not carry an observation time: %+v", evidence)
	}
	if evidence.Source != DeclaredConfigSource || evidence.Window == "" {
		t.Fatalf("configured capacity must name a real source and window: %+v", evidence)
	}
	if capacity.Observed != nil || capacity.Used != nil || capacity.Simulated != nil || capacity.Available != nil {
		t.Fatalf("declared capacity must not fabricate observed or simulated values: %+v", capacity)
	}
}

func TestAssembleClusterCapacityKeepsMissingFiguresEmpty(t *testing.T) {
	empty := AssembleClusterCapacity(nil, nil, nil, nil)
	if empty.Configured.Value != float64(DeclaredContainerMemoryMiB) || empty.Configured.Evidence.Origin != OriginConfiguration {
		t.Fatalf("configured capacity must always come from the deploy declaration: %+v", empty.Configured)
	}
	if empty.Observed != nil || empty.Used != nil || empty.Available != nil || empty.Simulated != nil {
		t.Fatalf("missing figures must stay nil: %+v", empty)
	}
	observed := &CapacityFigure{Value: 512, Unit: "MiB", Evidence: RuntimeEvidence(time.Now(), "podman stats", "最近一次采样")}
	simulated := SimulatedCapacity(time.Now(), 128)
	full := AssembleClusterCapacity(observed, nil, nil, simulated)
	if full.Observed != observed || full.Simulated != simulated || full.Used != nil {
		t.Fatalf("assembly must keep exactly the provided figures: %+v", full)
	}
}

func TestParseResourceStatsAcceptsBothFieldStyles(t *testing.T) {
	camel := []byte(`[{"Name":"lakeview-rustfs-1","CPUPerc":"1.20%","MemPerc":"12.5%","MemUsage":"64MiB / 512MiB"}]`)
	stats := parseResourceStats(camel)
	if len(stats) != 1 {
		t.Fatalf("camelCase stats were not parsed: %+v", stats)
	}
	if stats[0].Name != "lakeview-rustfs-1" || stats[0].CPUPercent != "1.20%" || stats[0].MemPercent != "12.5%" || stats[0].MemUsage != "64MiB / 512MiB" {
		t.Fatalf("unexpected camelCase stats: %+v", stats[0])
	}
	snake := []byte(`[{"name":"lakeview-flink-jobmanager","cpu_percent":"0.5","mem_percent":"30","mem_usage":"100MiB / 1000MiB"}]`)
	snakeStats := parseResourceStats(snake)
	if len(snakeStats) != 1 || snakeStats[0].MemUsage != "100MiB / 1000MiB" {
		t.Fatalf("snake_case stats were not parsed: %+v", snakeStats)
	}
	if parseResourceStats([]byte(`not json`)) != nil {
		t.Fatal("invalid stats payload must be ignored")
	}
	if parseResourceStats([]byte(`[{"MemUsage":"1MiB / 2MiB"}]`)) != nil {
		t.Fatal("entries without a container name must be ignored")
	}
}

func TestParseMemUsageMiB(t *testing.T) {
	cases := []struct {
		input     string
		wantUsed  float64
		wantLimit float64
		wantOK    bool
	}{
		{"64MiB / 512MiB", 64, 512, true},
		{"12.5MB / 512MB", 11.920928955078125, 488.28125, true},
		{"1GiB/2GiB", 1024, 2048, true},
		{"  0B / 1073741824B ", 0, 1024, true},
		{"", 0, 0, false},
		{"512MiB", 0, 0, false},
		{"not a size", 0, 0, false},
	}
	for _, testCase := range cases {
		used, limit, ok := parseMemUsageMiB(testCase.input)
		if ok != testCase.wantOK {
			t.Fatalf("parseMemUsageMiB(%q) ok = %v, want %v", testCase.input, ok, testCase.wantOK)
		}
		if !ok {
			continue
		}
		if used < testCase.wantUsed-.001 || used > testCase.wantUsed+.001 {
			t.Fatalf("parseMemUsageMiB(%q) used = %v, want %v", testCase.input, used, testCase.wantUsed)
		}
		if limit < testCase.wantLimit-.001 || limit > testCase.wantLimit+.001 {
			t.Fatalf("parseMemUsageMiB(%q) limit = %v, want %v", testCase.input, limit, testCase.wantLimit)
		}
	}
}

func TestObservedCapacityRequiresRealPodmanStats(t *testing.T) {
	if observed, used, available := observedCapacityFromStats(nil, time.Now()); observed != nil || used != nil || available != nil {
		t.Fatal("missing podman stats must leave observed capacity empty")
	}
	noUsage := []ResourceStat{{Name: "lakeview-rustfs-1", CPUPercent: "1%", MemPercent: "4%"}}
	if observed, _, _ := observedCapacityFromStats(noUsage, time.Now()); observed != nil {
		t.Fatal("stats without MemUsage must not fabricate observed capacity")
	}
	stats := []ResourceStat{
		{Name: "lakeview-rustfs-1", MemUsage: "64MiB / 512MiB"},
		{Name: "lakeview-flink-jobmanager", MemUsage: "100MiB / 1000MiB"},
		{Name: "unrelated-container", MemUsage: "8GiB / 16GiB"},
	}
	observed, used, available := observedCapacityFromStats(stats, time.Now())
	if observed == nil || used == nil || available == nil {
		t.Fatal("podman stats should produce observed, used and available capacity")
	}
	if observed.Value != 1512 || used.Value != 164 || available.Value != 1348 {
		t.Fatalf("unexpected observed capacity: observed=%v used=%v available=%v", observed.Value, used.Value, available.Value)
	}
	if observed.Evidence.Origin != OriginRuntime || observed.Evidence.Source != "podman stats" || observed.Evidence.ObservedAt == nil {
		t.Fatalf("observed capacity must be runtime evidence: %+v", observed.Evidence)
	}
}

func TestStateCapacityFollowsGeneratorAndCollector(t *testing.T) {
	state := NewState()
	snapshot := state.Snapshot()
	if snapshot.Capacity.Observed != nil {
		t.Fatal("observed capacity must stay empty until podman stats are collected")
	}
	if snapshot.Capacity.Simulated == nil {
		t.Fatal("enabled generator should publish simulated capacity")
	}
	if snapshot.Capacity.Simulated.Evidence.Origin != OriginSimulation || !snapshot.Capacity.Simulated.Evidence.IsEstimate {
		t.Fatalf("simulated capacity must be marked as simulation: %+v", snapshot.Capacity.Simulated.Evidence)
	}
	if snapshot.Capacity.Simulated.Value <= 0 {
		t.Fatalf("simulated capacity should be positive while services report load: %v", snapshot.Capacity.Simulated.Value)
	}

	disabled, err := state.SetGeneratorConfig(GeneratorConfig{Enabled: false, Scenario: "custom", Traffic: 1, Volatility: .1})
	if err != nil {
		t.Fatal(err)
	}
	if disabled.Capacity.Simulated != nil {
		t.Fatal("disabled generator must clear simulated capacity")
	}

	state.ApplyRuntime(nil, map[string]Probe{}, []ResourceStat{{Name: "lakeview-rustfs-1", MemUsage: "120MiB / 512MiB"}})
	observed := state.Snapshot().Capacity.Observed
	if observed == nil || observed.Value != 512 {
		t.Fatalf("podman stats should fill observed capacity: %+v", observed)
	}
	state.ApplyRuntime(nil, map[string]Probe{}, nil)
	if state.Snapshot().Capacity.Observed != nil {
		t.Fatal("losing podman stats must clear observed capacity again")
	}
}

func TestSnapshotCloneCopiesCapacity(t *testing.T) {
	state := NewState()
	first := state.Snapshot()
	if first.Capacity.Simulated == nil {
		t.Fatal("expected simulated capacity")
	}
	first.Capacity.Simulated.Value = -1
	second := state.Snapshot()
	if second.Capacity.Simulated.Value < 0 {
		t.Fatal("clone must not share simulated capacity with the snapshot cache")
	}
	if second.Capacity.Configured.Value != float64(DeclaredContainerMemoryMiB) {
		t.Fatal("unexpected configured capacity after cloning")
	}
}

func TestGeneratedMetricsCarrySimulationEvidence(t *testing.T) {
	snapshot := NewState().Snapshot()
	if len(snapshot.Metrics) != 4 {
		t.Fatalf("unexpected metric count: %d", len(snapshot.Metrics))
	}
	staleHints := []string{"较上一小时", "过去 15 分钟", "本月净增长"}
	for _, metric := range snapshot.Metrics {
		evidence := metric.Evidence
		if !evidence.Valid() {
			t.Fatalf("metric %s is missing evidence: %+v", metric.ID, metric)
		}
		if evidence.Origin != OriginSimulation {
			t.Fatalf("metric %s should be simulation evidence, got %q", metric.ID, evidence.Origin)
		}
		if evidence.ObservedAt == nil || evidence.Source != "monitor-generator" || evidence.Window == "" || evidence.Unit == "" {
			t.Fatalf("metric %s evidence is incomplete: %+v", metric.ID, evidence)
		}
		for _, stale := range staleHints {
			if strings.Contains(metric.Hint, stale) {
				t.Fatalf("metric %s hint %q claims a window that does not exist", metric.ID, metric.Hint)
			}
		}
	}
}
