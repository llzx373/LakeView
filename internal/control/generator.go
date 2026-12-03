package control

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

type GeneratorFault struct {
	Target string `json:"target"`
	Kind   string `json:"kind"`
}

type GeneratorConfig struct {
	Enabled    bool             `json:"enabled"`
	Scenario   string           `json:"scenario"`
	Traffic    float64          `json:"traffic"`
	Volatility float64          `json:"volatility"`
	Faults     []GeneratorFault `json:"faults"`
}

type MonitorGenerator struct {
	config      GeneratorConfig
	storageTB   float64
	lastTick    int64
	lastTraffic float64
}

func NewMonitorGenerator() *MonitorGenerator {
	return &MonitorGenerator{
		config:    GeneratorConfig{Enabled: true, Scenario: "normal", Traffic: 1, Volatility: .14, Faults: []GeneratorFault{}},
		storageTB: 2840,
	}
}

func ScenarioConfig(name string) (GeneratorConfig, error) {
	config := GeneratorConfig{Enabled: true, Scenario: name, Faults: []GeneratorFault{}}
	switch name {
	case "normal":
		config.Traffic, config.Volatility = 1, .14
	case "burst":
		config.Traffic, config.Volatility = 2.2, .28
	case "stress":
		config.Traffic, config.Volatility = 4, .42
	case "fault":
		config.Traffic, config.Volatility = 1.6, .3
		config.Faults = []GeneratorFault{
			{Target: "rustfs", Kind: "degraded"},
			{Target: "starrocks", Kind: "overload"},
			{Target: "pl-events", Kind: "failed"},
		}
	default:
		return GeneratorConfig{}, errors.New("未知场景，仅支持 normal、burst、stress 或 fault")
	}
	return config, nil
}

func (g *MonitorGenerator) Config() GeneratorConfig {
	config := g.config
	config.Faults = append([]GeneratorFault{}, g.config.Faults...)
	return config
}

func (g *MonitorGenerator) SetConfig(config GeneratorConfig) error {
	if config.Scenario == "" {
		config.Scenario = "custom"
	}
	if !oneOf(config.Scenario, "normal", "burst", "stress", "fault", "custom") {
		return errors.New("scenario 必须是 normal、burst、stress、fault 或 custom")
	}
	if math.IsNaN(config.Traffic) || math.IsInf(config.Traffic, 0) || config.Traffic < 0 || config.Traffic > 20 {
		return errors.New("traffic 必须在 0 到 20 之间")
	}
	if math.IsNaN(config.Volatility) || math.IsInf(config.Volatility, 0) || config.Volatility < 0 || config.Volatility > 1 {
		return errors.New("volatility 必须在 0 到 1 之间")
	}
	for index := range config.Faults {
		config.Faults[index].Target = strings.TrimSpace(config.Faults[index].Target)
		config.Faults[index].Kind = strings.TrimSpace(config.Faults[index].Kind)
		if err := validateFault(config.Faults[index]); err != nil {
			return err
		}
	}
	config.Faults = append([]GeneratorFault{}, config.Faults...)
	g.config = config
	return nil
}

func (g *MonitorGenerator) SetFault(fault GeneratorFault, active bool) error {
	fault.Target = strings.TrimSpace(fault.Target)
	fault.Kind = strings.TrimSpace(fault.Kind)
	if err := validateFault(fault); err != nil {
		return err
	}
	faults := make([]GeneratorFault, 0, len(g.config.Faults)+1)
	for _, current := range g.config.Faults {
		if current.Target != fault.Target || current.Kind != fault.Kind {
			faults = append(faults, current)
		}
	}
	if active {
		faults = append(faults, fault)
	}
	g.config.Enabled = true
	g.config.Scenario = "custom"
	g.config.Faults = faults
	return nil
}

func (g *MonitorGenerator) ClearFaults() {
	g.config.Scenario = "custom"
	g.config.Faults = []GeneratorFault{}
}

func validateFault(fault GeneratorFault) error {
	if oneOf(fault.Target, "flink", "starrocks", "rustfs") {
		if !oneOf(fault.Kind, "offline", "degraded", "overload") {
			return errors.New("集群故障仅支持 offline、degraded 或 overload")
		}
		return nil
	}
	if strings.HasPrefix(fault.Target, "pl-") && fault.Kind == "failed" {
		return nil
	}
	return errors.New("故障目标必须是 flink、starrocks、rustfs 或链路 ID；链路仅支持 failed")
}

func (g *MonitorGenerator) hasFault(target, kind string) bool {
	if !g.config.Enabled {
		return false
	}
	for _, fault := range g.config.Faults {
		if fault.Target == target && fault.Kind == kind {
			return true
		}
	}
	return false
}

func (g *MonitorGenerator) Generate(snapshot *Snapshot, now time.Time, manualStatuses map[string]string) {
	tick := now.UnixMilli() / 2000
	phase := float64(tick)
	if g.config.Enabled {
		g.applyServices(snapshot, phase)
		snapshot.Mode = "simulation"
		snapshot.Runtime = fmt.Sprintf("TEST DATA STREAM · %s · ×%.2f", strings.ToUpper(g.config.Scenario), g.config.Traffic)
	}

	totalThroughput := 0.0
	baselineThroughput := 0.0
	peakLatency := 0.0
	running := 0
	for index := range snapshot.Pipelines {
		pipeline := &snapshot.Pipelines[index]
		baseThroughput, baseLatency := pipelineBaseline(*pipeline, index)
		status := pipeline.Status
		if manual, ok := manualStatuses[pipeline.ID]; ok {
			status = manual
		} else if status == "failed" || status == "" {
			status = "running"
		}
		pipeline.UpdatedAt = now
		if status != "running" {
			pipeline.Status = status
			pipeline.Throughput = 0
			pipeline.Latency = 0
			continue
		}
		baselineThroughput += baseThroughput
		failure, throughputFactor, latencyFactor := g.pipelineImpact(snapshot, *pipeline)
		if failure != "" {
			pipeline.Status = "failed"
			pipeline.Throughput = 0
			pipeline.Latency = 0
			pipeline.Checkpoint = failure
			continue
		}
		pipeline.Status = "running"
		running++
		wave := math.Sin((phase+float64(index)*3)*.41)*.72 + math.Cos((phase+float64(index))*.17)*.38
		congestion := math.Max(0, g.config.Traffic-1.5)
		capacityFactor := 1 + congestion*.28
		flow := math.Max(0, baseThroughput*g.config.Traffic*(1+wave*g.config.Volatility)/capacityFactor*throughputFactor)
		latencyWave := math.Abs(math.Sin((phase + float64(index)) * .29))
		latency := baseLatency * (1 + g.config.Traffic*.12 + congestion*congestion*.06 + latencyWave*g.config.Volatility*1.4) * latencyFactor
		if flow < .01 {
			latency = 0
		}
		pipeline.Throughput = round2(flow)
		pipeline.Latency = round2(latency)
		pipeline.Checkpoint = "刚刚"
		totalThroughput += pipeline.Throughput
		peakLatency = math.Max(peakLatency, pipeline.Latency)
	}

	newSample := tick != g.lastTick
	previousThroughput := g.lastTraffic
	storageDelta := 0.0
	if newSample {
		storageDelta = totalThroughput * 2 * 2048 / 1e9
		g.storageTB += storageDelta
		g.lastTick = tick
		g.lastTraffic = totalThroughput / 1000
	}
	snapshot.Metrics = generatorMetrics(snapshot.Metrics, totalThroughput, previousThroughput, peakLatency, g.storageTB, storageDelta, running, len(snapshot.Pipelines), g.config, now)
	if g.config.Enabled {
		snapshot.Capacity.Simulated = SimulatedCapacity(now, simulatedMemoryMiB(snapshot.Services))
	} else {
		// 关闭生成器后不再保留模拟容量，避免模拟值被误读为观测结果。
		snapshot.Capacity.Simulated = nil
	}
	snapshot.ThroughputSeries = appendMetric(snapshot.ThroughputSeries, totalThroughput/1000, newSample)
	snapshot.ThroughputBaseline = appendMetric(snapshot.ThroughputBaseline, baselineThroughput/1000, newSample)
	snapshot.LatencySeries = appendMetric(snapshot.LatencySeries, peakLatency, newSample)
	snapshot.StorageSeries = appendMetric(snapshot.StorageSeries, g.storageTB, newSample)
	snapshot.JobsSeries = appendMetric(snapshot.JobsSeries, float64(running), newSample)
	snapshot.Observability = g.observability(snapshot, peakLatency)
	snapshot.Generator = g.Config()
	g.applyEvents(snapshot, now, totalThroughput, tick)
	snapshot.Timestamp = now
}

func (g *MonitorGenerator) pipelineImpact(snapshot *Snapshot, pipeline Pipeline) (string, float64, float64) {
	if g.hasFault(pipeline.ID, "failed") {
		return "生成器注入链路失败", 0, 0
	}
	if !g.config.Enabled {
		return "", 1, 1
	}
	dependencies := []string{"flink"}
	target := strings.ToLower(pipeline.Target)
	if strings.Contains(target, "starrocks") {
		dependencies = append(dependencies, "starrocks")
	}
	if strings.Contains(target, "iceberg") || strings.Contains(target, "rustfs") {
		dependencies = append(dependencies, "rustfs")
	}
	throughputFactor, latencyFactor := 1.0, 1.0
	for _, id := range dependencies {
		service := findService(snapshot.Services, id)
		if service == nil {
			continue
		}
		if g.hasFault(id, "offline") || service.Status == "offline" {
			return service.Name + " 离线", 0, 0
		}
		if g.hasFault(id, "overload") {
			throughputFactor *= .58
			latencyFactor *= 3.2
		}
		if g.hasFault(id, "degraded") {
			throughputFactor *= .76
			latencyFactor *= 1.8
		}
	}
	return "", throughputFactor, latencyFactor
}

func findService(services []Service, id string) *Service {
	for index := range services {
		if services[index].ID == id {
			return &services[index]
		}
	}
	return nil
}

func (g *MonitorGenerator) ApplyServices(snapshot *Snapshot, now time.Time) {
	if !g.config.Enabled {
		return
	}
	g.applyServices(snapshot, float64(now.UnixMilli()/2000))
	snapshot.Mode = "simulation"
	snapshot.Runtime = fmt.Sprintf("TEST DATA STREAM · %s · ×%.2f", strings.ToUpper(g.config.Scenario), g.config.Traffic)
	snapshot.Generator = g.Config()
	g.applyEvents(snapshot, now, currentThroughput(snapshot.Pipelines), now.UnixMilli()/2000)
	snapshot.Timestamp = now
}

func (g *MonitorGenerator) applyServices(snapshot *Snapshot, tick float64) {
	for index := range snapshot.Services {
		service := &snapshot.Services[index]
		var baseCPU, baseMemory, baseLatency float64
		switch service.ID {
		case "flink":
			baseCPU, baseMemory, baseLatency = 46, 62, 42
		case "starrocks":
			baseCPU, baseMemory, baseLatency = 38, 54, 18
		case "rustfs":
			baseCPU, baseMemory, baseLatency = 24, 31, 8
		case "iceberg":
			baseCPU, baseMemory, baseLatency = 18, 22, 126
		default:
			continue
		}
		loadWave := math.Sin((tick+float64(index)*5)*.23) * g.config.Volatility * 18
		congestion := math.Max(0, g.config.Traffic-1.5)
		factor := .25 + g.config.Traffic*.75
		service.CPU = round2(clamp(baseCPU*factor+loadWave+congestion*4, 0, 99))
		service.Memory = round2(clamp(baseMemory*factor+loadWave*.8+congestion*3, 0, 99))
		service.Latency = round2(baseLatency * (1 + g.config.Traffic*.18 + congestion*congestion*.08 + math.Abs(loadWave)*.08))
		service.Status = "healthy"
		service.HealthyNodes = service.Nodes
		if g.hasFault(service.ID, "overload") {
			service.Status = "degraded"
			service.CPU = math.Max(service.CPU, 94)
			service.Memory = math.Max(service.Memory, 91)
			service.Latency = math.Max(service.Latency, 850)
		}
		if g.hasFault(service.ID, "degraded") {
			service.Status = "degraded"
			service.HealthyNodes = max(0, service.Nodes-1)
			service.CPU = math.Max(service.CPU, 68)
			service.Latency = round2(service.Latency * 1.8)
		}
		if g.hasFault(service.ID, "offline") {
			service.Status = "offline"
			service.HealthyNodes = 0
			service.CPU, service.Memory, service.Latency = 0, 0, 0
		}
	}
}

func (g *MonitorGenerator) observability(snapshot *Snapshot, peakLatency float64) Observability {
	failed := 0
	for _, pipeline := range snapshot.Pipelines {
		if pipeline.Status == "failed" {
			failed++
		}
	}
	degraded := 0
	offline := 0
	for _, service := range snapshot.Services {
		if !oneOf(service.ID, "flink", "starrocks", "rustfs") {
			continue
		}
		if service.Status == "degraded" {
			degraded++
		}
		if service.Status == "offline" {
			offline++
		}
	}
	availability := clamp(99.995-float64(failed)*.18-float64(degraded)*.06-float64(offline)*.35, 0, 100)
	integrity := clamp(100-float64(failed)*.025, 0, 100)
	latencyCompliance := clamp(100-math.Max(0, peakLatency-300)/30, 0, 100)
	const target = 99.9
	errorBudget := clamp((availability-target)/(100-target)*100, 0, 100)
	return Observability{
		Stages: g.performanceStages(peakLatency),
		SLOs: []ServiceLevelObjective{
			{ID: "availability", Name: "链路可用性", Value: round3(availability), Target: target, Window: "当前测试场景"},
			{ID: "integrity", Name: "数据完整性", Value: round3(integrity), Target: 99.9, Window: "当前测试场景"},
			{ID: "latency", Name: "延迟达标率", Value: round3(latencyCompliance), Target: 99.9, Window: "P95 ≤ 300 ms"},
		},
		ErrorBudget: round2(errorBudget),
	}
}

func (g *MonitorGenerator) performanceStages(peakLatency float64) []PerformanceStage {
	stages := []PerformanceStage{
		{ID: "cdc", Name: "CDC 摄取"},
		{ID: "flink", Name: "Flink 计算"},
		{ID: "s3", Name: "S3 提交"},
		{ID: "iceberg", Name: "Iceberg 快照"},
		{ID: "starrocks", Name: "StarRocks 可见"},
	}
	weights := []float64{.12, .34, .24, .18, .12}
	multipliers := []float64{1, 1, 1, 1, 1}
	if g.hasFault("flink", "degraded") {
		multipliers[1] = 1.8
	}
	if g.hasFault("flink", "overload") {
		multipliers[1] = 3.2
	}
	if g.hasFault("rustfs", "degraded") {
		multipliers[2] = 1.8
	}
	if g.hasFault("rustfs", "overload") {
		multipliers[2] = 3.2
	}
	if g.hasFault("starrocks", "degraded") {
		multipliers[4] = 1.8
	}
	if g.hasFault("starrocks", "overload") {
		multipliers[4] = 3.2
	}
	totalWeight := 0.0
	for index := range weights {
		weights[index] *= multipliers[index]
		totalWeight += weights[index]
	}
	for index := range stages {
		stages[index].Latency = round2(peakLatency * weights[index] / totalWeight)
		stages[index].Share = round2(weights[index] / totalWeight * 100)
	}
	return stages
}

func (g *MonitorGenerator) applyEvents(snapshot *Snapshot, now time.Time, throughput float64, tick int64) {
	events := make([]Event, 0, len(snapshot.Events)+len(g.config.Faults)+2)
	if g.config.Enabled {
		events = append(events, Event{ID: "monitor-generator-status", Time: now.Format("15:04:05"), Type: "system", Level: "INFO", Source: "lakeview-generator", Title: "测试数据流运行中", Detail: fmt.Sprintf("场景 %s · 流量 ×%.2f · 波动 %.0f%% · 总吞吐 %.2fK evt/s", g.config.Scenario, g.config.Traffic, g.config.Volatility*100, throughput/1000)})
		for _, fault := range g.config.Faults {
			level := "WARN"
			if fault.Kind == "offline" || fault.Kind == "failed" {
				level = "ERROR"
			}
			events = append(events, Event{ID: "monitor-generator-" + fault.Target + "-" + fault.Kind, Time: now.Format("15:04:05"), Type: "system", Level: level, Source: "fault-injector", Title: "已注入 " + fault.Target + " " + fault.Kind, Detail: "故障已传导至关联服务与链路指标 · 清除后自动恢复"})
		}
		if tick%3 == 0 {
			events = append(events, Event{ID: fmt.Sprintf("monitor-generator-sample-%d", tick), Time: now.Format("15:04:05"), Type: "checkpoint", Level: "DEBUG", Source: "telemetry-publisher", Title: "性能采样已发布", Detail: fmt.Sprintf("2 秒窗口 · %.2fK evt/s · %d 条运行链路", throughput/1000, countRunning(snapshot.Pipelines))})
		}
	}
	for _, event := range snapshot.Events {
		if !strings.HasPrefix(event.ID, "monitor-generator-") {
			if event.Level == "" {
				event.Level = "INFO"
			}
			if event.Source == "" {
				event.Source = "lakeview-control"
			}
			events = append(events, event)
		}
	}
	if len(events) > 24 {
		events = events[:24]
	}
	snapshot.Events = events
}

func countRunning(pipelines []Pipeline) int {
	count := 0
	for _, pipeline := range pipelines {
		if pipeline.Status == "running" {
			count++
		}
	}
	return count
}

func pipelineBaseline(pipeline Pipeline, index int) (float64, float64) {
	switch pipeline.ID {
	case "pl-orders":
		return 42860, 184
	case "pl-events":
		return 68420, 216
	case "pl-inventory":
		return 12840, 302
	case "pl-payment":
		return 8640, 196
	case "pl-archive":
		return 7200, 380
	default:
		return 11000 + float64(index*12700), 240 + float64(index*25)
	}
}

func generatorMetrics(metrics []Metric, throughput, previousThroughput, latency, storageTB, storageDelta float64, running, total int, config GeneratorConfig, now time.Time) []Metric {
	for index := range metrics {
		metric := &metrics[index]
		switch metric.ID {
		case "throughput":
			current := throughput / 1000
			metric.Value = fmt.Sprintf("%.2f", current)
			metric.Delta = fmt.Sprintf("×%.2f · ±%.0f%%", config.Traffic, config.Volatility*100)
			metric.Trend = "neutral"
			if previousThroughput > 0 {
				delta := (current - previousThroughput) / previousThroughput * 100
				metric.Delta = fmt.Sprintf("%+.2f%%", delta)
				if delta > .01 {
					metric.Trend = "up"
				} else if delta < -.01 {
					metric.Trend = "down"
				}
			}
			metric.Hint = "运行链路求和 · 2 秒采样"
			metric.Evidence = SimulationEvidence(now, "monitor-generator", "2 秒采样窗口 · 运行链路吞吐求和",
				WithUnit("K evt/s"),
				WithRetention("仅当前会话 · 最近 48 个 2 秒样本"),
			)
		case "latency":
			metric.Value = fmt.Sprintf("%.0f", latency)
			metric.Delta = "MAX PIPELINE P95"
			metric.Trend = "neutral"
			if latency > 300 {
				metric.Trend = "up"
			}
			metric.Hint = "链路 P95 峰值 · 2 秒采样"
			metric.Evidence = SimulationEvidence(now, "monitor-generator", "2 秒采样窗口 · 运行链路 P95 峰值",
				WithUnit("ms"),
				WithRetention("仅当前会话 · 最近 48 个 2 秒样本"),
			)
		case "storage":
			metric.Value = fmt.Sprintf("%.2f", storageTB/1000)
			metric.Delta = fmt.Sprintf("+%.2f GB / 2s", storageDelta*1000)
			metric.Trend = "up"
			metric.Hint = "按 2 KiB / 事件推算 · 会话累计"
			metric.Evidence = SimulationEvidence(now, "monitor-generator", "2 秒采样窗口 · 按 2 KiB/事件推算",
				WithUnit("PB"),
				WithRetention("进程内会话累计 · 重启后重置"),
			)
		case "jobs":
			metric.Value = fmt.Sprintf("%d", running)
			metric.Unit = fmt.Sprintf("/ %d", total)
			availability := 0.0
			if total > 0 {
				availability = float64(running) / float64(total) * 100
			}
			metric.Delta = fmt.Sprintf("%.1f%%", availability)
			metric.Trend = "neutral"
			if running < total {
				metric.Trend = "down"
			}
			metric.Hint = "与当前链路状态一致"
			metric.Evidence = SimulationEvidence(now, "monitor-generator", "当前快照 · 链路运行状态计数",
				WithUnit("条"),
				WithRetention("仅当前快照"),
			)
		}
	}
	return metrics
}

func appendMetric(values []float64, value float64, newSample bool) []float64 {
	value = round2(value)
	if len(values) == 0 {
		values = make([]float64, 48)
		for index := range values {
			values[index] = value
		}
		return values
	}
	if !newSample {
		values[len(values)-1] = value
		return values
	}
	if len(values) >= 48 {
		values = values[1:]
	}
	return append(values, value)
}

func currentThroughput(pipelines []Pipeline) float64 {
	total := 0.0
	for _, pipeline := range pipelines {
		if pipeline.Status == "running" {
			total += pipeline.Throughput
		}
	}
	return total
}

func clamp(value, minimum, maximum float64) float64 {
	return math.Max(minimum, math.Min(maximum, value))
}

func round2(value float64) float64 {
	return math.Round(value*100) / 100
}

func round3(value float64) float64 {
	return math.Round(value*1000) / 1000
}
