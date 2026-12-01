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
	Traffic    float64          `json:"traffic"`
	Volatility float64          `json:"volatility"`
	Faults     []GeneratorFault `json:"faults"`
}

type MonitorGenerator struct {
	config GeneratorConfig
}

func NewMonitorGenerator() *MonitorGenerator {
	return &MonitorGenerator{config: GeneratorConfig{Traffic: 1, Volatility: .18, Faults: []GeneratorFault{}}}
}

func (g *MonitorGenerator) Config() GeneratorConfig {
	config := g.config
	config.Faults = append([]GeneratorFault{}, g.config.Faults...)
	return config
}

func (g *MonitorGenerator) SetConfig(config GeneratorConfig) error {
	if math.IsNaN(config.Traffic) || math.IsInf(config.Traffic, 0) || config.Traffic < 0 || config.Traffic > 20 {
		return errors.New("traffic 必须在 0 到 20 之间")
	}
	if math.IsNaN(config.Volatility) || math.IsInf(config.Volatility, 0) || config.Volatility < 0 || config.Volatility > 1 {
		return errors.New("volatility 必须在 0 到 1 之间")
	}
	for _, fault := range config.Faults {
		if err := validateFault(fault); err != nil {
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
	g.config.Faults = faults
	return nil
}

func (g *MonitorGenerator) ClearFaults() {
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
	tick := float64(now.UnixMilli() / 2000)
	totalThroughput := 0.0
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
		failed := g.hasFault(pipeline.ID, "failed")
		if failed {
			status = "failed"
		}
		pipeline.Status = status
		pipeline.UpdatedAt = now
		if status != "running" {
			pipeline.Throughput = 0
			if failed {
				pipeline.Latency = 0
				pipeline.Checkpoint = "生成器故障注入"
			}
			continue
		}
		running++
		wave := math.Sin((tick+float64(index)*3)*.41)*.72 + math.Cos((tick+float64(index))*.17)*.38
		flow := math.Max(0, baseThroughput*g.config.Traffic*(1+wave*g.config.Volatility))
		latencyWave := math.Abs(math.Sin((tick + float64(index)) * .29))
		latency := baseLatency * (1 + g.config.Traffic*.18 + latencyWave*g.config.Volatility*1.6)
		pipeline.Throughput = math.Round(flow*100) / 100
		pipeline.Latency = math.Round(latency*100) / 100
		pipeline.Checkpoint = "刚刚"
		totalThroughput += pipeline.Throughput
		peakLatency = math.Max(peakLatency, pipeline.Latency)
	}
	snapshot.Metrics = generatorMetrics(snapshot.Metrics, totalThroughput, peakLatency, running, len(snapshot.Pipelines), g.config)
	snapshot.ThroughputSeries = appendMetric(snapshot.ThroughputSeries, totalThroughput/1000)
	snapshot.LatencySeries = appendMetric(snapshot.LatencySeries, peakLatency)
	if g.config.Enabled {
		g.applyServices(snapshot, tick)
		snapshot.Mode = "simulation"
		snapshot.Runtime = fmt.Sprintf("MONITOR GENERATOR · EXTERNAL CONTROL · ×%.2f", g.config.Traffic)
	}
	g.applyEvents(snapshot, now, totalThroughput)
	snapshot.Timestamp = now
}

func (g *MonitorGenerator) ApplyServices(snapshot *Snapshot, now time.Time) {
	if !g.config.Enabled {
		return
	}
	g.applyServices(snapshot, float64(now.UnixMilli()/2000))
	snapshot.Mode = "simulation"
	snapshot.Runtime = fmt.Sprintf("MONITOR GENERATOR · EXTERNAL CONTROL · ×%.2f", g.config.Traffic)
	g.applyEvents(snapshot, now, currentThroughput(snapshot.Pipelines))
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
		default:
			continue
		}
		loadWave := math.Sin((tick+float64(index)*5)*.23) * g.config.Volatility * 18
		factor := .25 + g.config.Traffic*.75
		service.CPU = mathRound(math.Max(0, math.Min(99, baseCPU*factor+loadWave)))
		service.Memory = mathRound(math.Max(0, math.Min(99, baseMemory*factor+loadWave*.8)))
		service.Latency = mathRound(baseLatency * (1 + g.config.Traffic*.3 + math.Abs(loadWave)*.08))
		service.Status = "healthy"
		service.HealthyNodes = service.Nodes
		if g.hasFault(service.ID, "overload") {
			service.CPU = math.Max(service.CPU, 94)
			service.Memory = math.Max(service.Memory, 96)
			service.Latency = math.Max(service.Latency, 1200)
		}
		if g.hasFault(service.ID, "degraded") {
			service.Status = "degraded"
			service.HealthyNodes = max(0, service.Nodes-1)
		}
		if g.hasFault(service.ID, "offline") {
			service.Status = "offline"
			service.HealthyNodes = 0
			service.CPU, service.Memory, service.Latency = 0, 0, 0
		}
	}
}

func (g *MonitorGenerator) applyEvents(snapshot *Snapshot, now time.Time, throughput float64) {
	events := make([]Event, 0, len(snapshot.Events)+len(g.config.Faults)+1)
	if g.config.Enabled {
		events = append(events, Event{ID: "monitor-generator-status", Time: now.Format("15:04:05"), Type: "system", Title: "监控生成器运行中", Detail: fmt.Sprintf("流量 ×%.2f · 波动 %.0f%% · 总吞吐 %.2fK evt/s", g.config.Traffic, g.config.Volatility*100, throughput/1000)})
		for _, fault := range g.config.Faults {
			events = append(events, Event{ID: "monitor-generator-" + fault.Target + "-" + fault.Kind, Time: now.Format("15:04:05"), Type: "system", Title: "已注入 " + fault.Target + " " + fault.Kind, Detail: "由外部生成器接口触发 · 清除故障后自动恢复"})
		}
	}
	for _, event := range snapshot.Events {
		if !strings.HasPrefix(event.ID, "monitor-generator-") {
			events = append(events, event)
		}
	}
	if len(events) > 24 {
		events = events[:24]
	}
	snapshot.Events = events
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

func generatorMetrics(metrics []Metric, throughput, latency float64, running, total int, config GeneratorConfig) []Metric {
	for index := range metrics {
		metric := &metrics[index]
		switch metric.ID {
		case "throughput":
			metric.Value = fmt.Sprintf("%.2f", throughput/1000)
			metric.Delta = fmt.Sprintf("×%.2f · ±%.0f%%", config.Traffic, config.Volatility*100)
			metric.Trend = "up"
			metric.Hint = "与运行链路求和一致"
		case "latency":
			metric.Value = fmt.Sprintf("%.0f", latency)
			metric.Delta = "MAX PIPELINE P95"
			metric.Trend = "neutral"
			metric.Hint = "与链路峰值一致"
		case "jobs":
			metric.Value = fmt.Sprintf("%d", running)
			metric.Unit = fmt.Sprintf("/ %d", total)
			metric.Hint = "与当前链路状态一致"
		}
	}
	return metrics
}

func appendMetric(values []float64, value float64) []float64 {
	if len(values) == 0 {
		values = make([]float64, 48)
	}
	if len(values) >= 48 {
		values = values[1:]
	}
	return append(values, math.Round(value*100)/100)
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
