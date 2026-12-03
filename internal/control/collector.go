package control

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Container struct {
	Names []string `json:"Names"`
	State string   `json:"State"`
}

type Probe struct {
	Service   string
	Healthy   bool
	LatencyMS float64
}

type ResourceStat struct {
	Name       string `json:"name"`
	CPUPercent string `json:"cpu_percent"`
	MemPercent string `json:"mem_percent"`
	MemUsage   string `json:"mem_usage"`
}

type serviceResource struct {
	cpu    float64
	memory float64
	nodes  int
}

type Collector struct {
	state     *State
	client    *http.Client
	podman    string
	endpoints map[string]string
}

func NewCollector(state *State) *Collector {
	return &Collector{
		state:  state,
		client: &http.Client{Timeout: 1200 * time.Millisecond},
		podman: env("PODMAN_BIN", "podman"),
		endpoints: map[string]string{
			"flink":     env("FLINK_HEALTH_URL", "http://127.0.0.1:8081/config"),
			"starrocks": env("STARROCKS_HEALTH_URL", "http://127.0.0.1:8030"),
			"rustfs":    env("RUSTFS_HEALTH_URL", "http://127.0.0.1:19000/health"),
			"iceberg":   env("ICEBERG_HEALTH_URL", "http://127.0.0.1:8181/v1/config"),
		},
	}
}

func (c *Collector) Run(ctx context.Context) {
	c.Collect(ctx)
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.Collect(ctx)
		}
	}
}

func (c *Collector) Collect(ctx context.Context) {
	probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	containers := c.containers(probeCtx)
	resources := c.stats(probeCtx)
	probes := make(chan Probe, len(c.endpoints))
	var wg sync.WaitGroup
	for service, endpoint := range c.endpoints {
		wg.Add(1)
		go func() {
			defer wg.Done()
			started := time.Now()
			request, err := http.NewRequestWithContext(probeCtx, http.MethodGet, endpoint, nil)
			if err != nil {
				probes <- Probe{Service: service}
				return
			}
			response, err := c.client.Do(request)
			healthy := err == nil && response.StatusCode < 500
			if err == nil {
				_ = response.Body.Close()
			}
			probes <- Probe{Service: service, Healthy: healthy, LatencyMS: float64(time.Since(started).Microseconds()) / 1000}
		}()
	}
	wg.Wait()
	close(probes)
	health := map[string]Probe{}
	for probe := range probes {
		health[probe.Service] = probe
	}
	c.state.ApplyRuntime(containers, health, resources)
}

func (c *Collector) containers(ctx context.Context) []Container {
	command := exec.CommandContext(ctx, c.podman, "ps", "-a", "--filter", "name=lakeview-", "--format", "json")
	var stderr bytes.Buffer
	command.Stderr = &stderr
	output, err := command.Output()
	if err != nil || len(bytes.TrimSpace(output)) == 0 {
		return nil
	}
	var containers []Container
	if json.Unmarshal(output, &containers) == nil {
		return containers
	}
	lines := bytes.Split(bytes.TrimSpace(output), []byte("\n"))
	containers = make([]Container, 0, len(lines))
	for _, line := range lines {
		var container Container
		if json.Unmarshal(line, &container) == nil {
			containers = append(containers, container)
		}
	}
	return containers
}

func (c *Collector) stats(ctx context.Context) []ResourceStat {
	output, err := exec.CommandContext(ctx, c.podman, "stats", "--no-stream", "--format", "json").Output()
	if err != nil || len(bytes.TrimSpace(output)) == 0 {
		return nil
	}
	return parseResourceStats(output)
}

// parseResourceStats 兼容 podman stats 的 CamelCase 字段（CPUPerc、MemUsage 等）
// 与早期版本使用的 snake_case 字段。字段缺失时保留空字符串，不猜测用量。
func parseResourceStats(output []byte) []ResourceStat {
	var entries []map[string]any
	if json.Unmarshal(output, &entries) != nil {
		return nil
	}
	stats := make([]ResourceStat, 0, len(entries))
	for _, entry := range entries {
		stat := ResourceStat{
			Name:       firstString(entry, "Name", "name"),
			CPUPercent: firstString(entry, "CPUPerc", "cpu_percent", "CPU"),
			MemPercent: firstString(entry, "MemPerc", "mem_percent"),
			MemUsage:   firstString(entry, "MemUsage", "mem_usage"),
		}
		if stat.Name == "" {
			continue
		}
		stats = append(stats, stat)
	}
	if len(stats) == 0 {
		return nil
	}
	return stats
}

func firstString(entry map[string]any, keys ...string) string {
	for _, key := range keys {
		value, ok := entry[key]
		if !ok {
			continue
		}
		switch typed := value.(type) {
		case string:
			return strings.TrimSpace(typed)
		case float64:
			return strconv.FormatFloat(typed, 'f', -1, 64)
		}
	}
	return ""
}

func (s *State) ApplyRuntime(containers []Container, probes map[string]Probe, stats []ResourceStat) {
	s.mu.Lock()
	defer s.mu.Unlock()
	running := map[string]int{}
	total := map[string]int{}
	for _, container := range containers {
		for _, name := range container.Names {
			for _, service := range []string{"flink", "starrocks", "rustfs"} {
				if strings.Contains(name, "lakeview-"+service) {
					total[service]++
					if strings.EqualFold(container.State, "running") {
						running[service]++
					}
				}
			}
		}
	}
	resourceByService := map[string]serviceResource{}
	for _, stat := range stats {
		for _, service := range []string{"flink", "starrocks", "rustfs", "iceberg"} {
			if !strings.Contains(stat.Name, "lakeview-"+service) {
				continue
			}
			resource := resourceByService[service]
			resource.cpu += percent(stat.CPUPercent)
			resource.memory += percent(stat.MemPercent)
			resource.nodes++
			resourceByService[service] = resource
		}
	}
	for service, resource := range resourceByService {
		if resource.nodes > 0 {
			resource.memory /= float64(resource.nodes)
		}
		resource.cpu = min(resource.cpu, 100)
		resourceByService[service] = resource
	}
	anyLive := false
	allCoreLive := true
	for i := range s.snapshot.Services {
		service := &s.snapshot.Services[i]
		if service.ID == "iceberg" {
			continue
		}
		probe := probes[service.ID]
		healthyNodes := running[service.ID]
		if total[service.ID] > 0 {
			service.Nodes = total[service.ID]
		}
		service.HealthyNodes = healthyNodes
		service.Status = "offline"
		if probe.Healthy && healthyNodes > 0 {
			service.Status = "healthy"
			anyLive = true
		} else if healthyNodes > 0 {
			service.Status = "degraded"
			anyLive = true
		} else {
			allCoreLive = false
		}
		if service.Status != "healthy" {
			allCoreLive = false
		}
		service.Latency = mathRound(probe.LatencyMS)
		resource := resourceByService[service.ID]
		service.CPU, service.Memory = mathRound(resource.cpu), mathRound(resource.memory)
	}
	for i := range s.snapshot.Services {
		service := &s.snapshot.Services[i]
		if service.ID != "iceberg" {
			continue
		}
		if probes["iceberg"].Healthy && probes["flink"].Healthy && probes["rustfs"].Healthy {
			service.Status, service.HealthyNodes = "healthy", 1
			service.Latency = mathRound(probes["iceberg"].LatencyMS)
			resource := resourceByService["iceberg"]
			service.CPU, service.Memory = mathRound(resource.cpu), mathRound(resource.memory)
			anyLive = true
		} else {
			service.Status, service.HealthyNodes = "degraded", 0
			allCoreLive = false
		}
	}
	if anyLive {
		s.snapshot.Mode = "live"
		s.snapshot.Runtime = "PODMAN LAKEVIEW · LIVE SERVICE HEALTH"
		if !allCoreLive {
			s.snapshot.Runtime += " · PARTIAL CLUSTER"
		}
	} else {
		s.snapshot.Mode = "simulation"
		s.snapshot.Runtime = "SIMULATION · NO LAKEVIEW CONTAINERS DETECTED"
		for i := range s.snapshot.Services {
			s.snapshot.Services[i].HealthyNodes = 0
			s.snapshot.Services[i].Status = "offline"
			s.snapshot.Services[i].CPU, s.snapshot.Services[i].Memory = 0, 0
		}
	}
	s.observedServices = make(map[string]Service, len(s.snapshot.Services))
	for _, service := range s.snapshot.Services {
		s.observedServices[service.ID] = service
	}
	s.observedMode = s.snapshot.Mode
	s.observedRuntime = s.snapshot.Runtime
	// 只有真正拿到 podman stats 才写入观测容量；否则保持 nil，让前端显示“未采集”。
	now := time.Now()
	observed, used, available := observedCapacityFromStats(stats, now)
	s.snapshot.Capacity = AssembleClusterCapacity(observed, used, available, s.snapshot.Capacity.Simulated)
	s.generator.ApplyServices(&s.snapshot, now)
}

func percent(value string) float64 {
	parsed, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(value), "%"), 64)
	if err != nil {
		return 0
	}
	return parsed
}

func mathRound(value float64) float64 {
	return float64(int(value*100+.5)) / 100
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
