package control

import (
	"math"
	"strconv"
	"testing"
)

func TestGeneratorScenariosProduceConsistentMetrics(t *testing.T) {
	state := NewState()
	for _, scenario := range []string{"normal", "burst", "stress", "fault"} {
		t.Run(scenario, func(t *testing.T) {
			snapshot, err := state.SetGeneratorScenario(scenario)
			if err != nil {
				t.Fatal(err)
			}
			assertSnapshotConsistent(t, snapshot)
		})
	}
}

func TestGeneratorFaultPropagationAndRecovery(t *testing.T) {
	state := NewState()
	normal, err := state.SetGeneratorScenario("normal")
	if err != nil {
		t.Fatal(err)
	}
	before := findPipeline(t, normal, "pl-payment")

	overloaded, err := state.SetGeneratorFault(GeneratorFault{Target: "starrocks", Kind: "overload"}, true)
	if err != nil {
		t.Fatal(err)
	}
	after := findPipeline(t, overloaded, "pl-payment")
	if after.Status != "running" || after.Throughput >= before.Throughput || after.Latency <= before.Latency {
		t.Fatalf("overload was not propagated: before=%+v after=%+v", before, after)
	}

	offline, err := state.SetGeneratorFault(GeneratorFault{Target: "flink", Kind: "offline"}, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, pipeline := range offline.Pipelines {
		if pipeline.ID == "pl-archive" {
			continue
		}
		if pipeline.Status != "failed" || pipeline.Throughput != 0 || pipeline.Latency != 0 {
			t.Fatalf("pipeline should fail when Flink is offline: %+v", pipeline)
		}
	}

	recovered := state.ClearGeneratorFaults()
	for _, pipeline := range recovered.Pipelines {
		expected := "running"
		if pipeline.ID == "pl-archive" {
			expected = "paused"
		}
		if pipeline.Status != expected {
			t.Fatalf("pipeline %s status = %s, want %s", pipeline.ID, pipeline.Status, expected)
		}
	}
	assertSnapshotConsistent(t, recovered)
}

func TestGeneratorRejectsInvalidConfiguration(t *testing.T) {
	state := NewState()
	if _, err := state.SetGeneratorScenario("unknown"); err == nil {
		t.Fatal("expected an unknown scenario to be rejected")
	}
	if _, err := state.SetGeneratorConfig(GeneratorConfig{Traffic: 21, Volatility: .2}); err == nil {
		t.Fatal("expected traffic above 20 to be rejected")
	}
	if _, err := state.SetGeneratorConfig(GeneratorConfig{Traffic: 1, Volatility: 2}); err == nil {
		t.Fatal("expected volatility above 1 to be rejected")
	}
}

func assertSnapshotConsistent(t *testing.T, snapshot Snapshot) {
	t.Helper()
	if snapshot.Generator.Faults == nil {
		t.Fatal("fault list must be encoded as an array")
	}
	for _, service := range snapshot.Services {
		if service.CPU < 0 || service.CPU > 100 || service.Memory < 0 || service.Memory > 100 || service.Latency < 0 {
			t.Fatalf("service metrics out of bounds: %+v", service)
		}
		if service.HealthyNodes < 0 || service.HealthyNodes > service.Nodes {
			t.Fatalf("service node count out of bounds: %+v", service)
		}
		if service.Status == "offline" && (service.CPU != 0 || service.Memory != 0 || service.HealthyNodes != 0) {
			t.Fatalf("offline service still reports load: %+v", service)
		}
	}
	throughput := 0.0
	peakLatency := 0.0
	running := 0
	for _, pipeline := range snapshot.Pipelines {
		if pipeline.Throughput < 0 || pipeline.Latency < 0 || math.IsNaN(pipeline.Throughput) || math.IsNaN(pipeline.Latency) {
			t.Fatalf("pipeline metrics out of bounds: %+v", pipeline)
		}
		if pipeline.Status != "running" && (pipeline.Throughput != 0 || pipeline.Latency != 0) {
			t.Fatalf("inactive pipeline still reports traffic: %+v", pipeline)
		}
		if pipeline.Status == "running" {
			throughput += pipeline.Throughput
			peakLatency = math.Max(peakLatency, pipeline.Latency)
			running++
		}
	}
	metrics := make(map[string]Metric, len(snapshot.Metrics))
	for _, metric := range snapshot.Metrics {
		metrics[metric.ID] = metric
	}
	assertMetricValue(t, metrics["throughput"], throughput/1000)
	assertMetricValue(t, metrics["latency"], peakLatency)
	assertMetricValue(t, metrics["jobs"], float64(running))
	seriesLengths := []int{len(snapshot.ThroughputSeries), len(snapshot.ThroughputBaseline), len(snapshot.LatencySeries), len(snapshot.StorageSeries), len(snapshot.JobsSeries)}
	for _, length := range seriesLengths {
		if length == 0 || length > 48 {
			t.Fatalf("unexpected series lengths: %v", seriesLengths)
		}
	}
	if peakLatency > 0 {
		stageTotal := 0.0
		for _, stage := range snapshot.Observability.Stages {
			if stage.Latency < 0 || stage.Share < 0 || stage.Share > 100 {
				t.Fatalf("stage metrics out of bounds: %+v", stage)
			}
			stageTotal += stage.Latency
		}
		if math.Abs(stageTotal-peakLatency) > .1 {
			t.Fatalf("stage total %.2f does not match peak latency %.2f", stageTotal, peakLatency)
		}
	}
	for _, slo := range snapshot.Observability.SLOs {
		if slo.Value < 0 || slo.Value > 100 {
			t.Fatalf("SLO out of bounds: %+v", slo)
		}
	}
}

func assertMetricValue(t *testing.T, metric Metric, expected float64) {
	t.Helper()
	actual, err := strconv.ParseFloat(metric.Value, 64)
	if err != nil {
		t.Fatalf("invalid metric %s: %v", metric.ID, err)
	}
	if math.Abs(actual-expected) > .51 {
		t.Fatalf("metric %s = %.2f, want %.2f", metric.ID, actual, expected)
	}
}

func findPipeline(t *testing.T, snapshot Snapshot, id string) Pipeline {
	t.Helper()
	for _, pipeline := range snapshot.Pipelines {
		if pipeline.ID == id {
			return pipeline
		}
	}
	t.Fatalf("pipeline %s not found", id)
	return Pipeline{}
}
