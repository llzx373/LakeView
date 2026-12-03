package control

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

type State struct {
	mu               sync.RWMutex
	snapshot         Snapshot
	sequence         int
	generator        *MonitorGenerator
	manualStatuses   map[string]string
	observedServices map[string]Service
	observedMode     string
	observedRuntime  string
}

func NewState() *State {
	now := time.Now()
	state := &State{manualStatuses: map[string]string{}, generator: NewMonitorGenerator(), snapshot: Snapshot{
		Timestamp: now, Mode: "simulation", Runtime: "SIMULATION · GO CONTROL PLANE ONLINE",
		Metrics: []Metric{
			{ID: "throughput", Label: "实时摄取吞吐", Value: "128.46", Unit: "K evt/s", Delta: "+12.8%", Trend: "up", Hint: "运行链路求和 · 2 秒采样", Evidence: initialMetricEvidence("K evt/s")},
			{ID: "latency", Label: "端到端延迟 P95", Value: "238", Unit: "ms", Delta: "-18.2%", Trend: "down", Hint: "链路 P95 峰值 · 2 秒采样", Evidence: initialMetricEvidence("ms")},
			{ID: "storage", Label: "湖仓数据总量", Value: "2.84", Unit: "PB", Delta: "+64.2 TB", Trend: "up", Hint: "按 2 KiB / 事件推算 · 会话累计", Evidence: initialMetricEvidence("PB")},
			{ID: "jobs", Label: "活跃同步链路", Value: "42", Unit: "/ 45", Delta: "99.99%", Trend: "neutral", Hint: "与当前链路状态一致", Evidence: initialMetricEvidence("/ 45")},
		},
		Capacity:           DeclaredClusterCapacity(),
		ThroughputSeries:   []float64{},
		ThroughputBaseline: []float64{},
		LatencySeries:      []float64{},
		StorageSeries:      []float64{},
		JobsSeries:         []float64{},
		Services: []Service{
			{ID: "flink", Kind: "cluster", Name: "Apache Flink", Role: "STREAM COMPUTE", Status: "offline", Version: "2.3.0", Nodes: 3, CPU: 0, Memory: 0, Latency: 0, Description: "实时计算引擎 · Exactly-once 状态一致性", Endpoint: "jobmanager:8081", URL: "http://localhost:8081"},
			{ID: "starrocks", Kind: "cluster", Name: "StarRocks", Role: "REALTIME OLAP", Status: "offline", Version: "4.0", Nodes: 4, CPU: 0, Memory: 0, Latency: 0, Description: "实时分析引擎 · 3 BE + 1 FE", Endpoint: "frontend:9030", URL: "http://localhost:8030"},
			{ID: "rustfs", Kind: "cluster", Name: "RustFS", Role: "OBJECT STORAGE", Status: "offline", Version: "1.0.0", Nodes: 4, CPU: 0, Memory: 0, Latency: 0, Description: "S3 兼容对象存储 · 分布式 Erasure Coding", Endpoint: "s3:9000", URL: "http://localhost:19001"},
			{ID: "iceberg", Kind: "definition", Name: "Apache Iceberg", Role: "OPEN TABLE FORMAT", Status: "offline", Version: "1.12", Nodes: 1, CPU: 0, Memory: 0, Latency: 0, Description: "开放表格式 · ACID / Schema Evolution", Endpoint: "catalog:8181"},
		},
		Pipelines: []Pipeline{
			{ID: "pl-orders", Name: "交易订单实时入湖", Source: "PostgreSQL", Target: "Iceberg / orders", Status: "running", Throughput: 42860, Latency: 184, Parallelism: 8, Checkpoint: "12 秒前", UpdatedAt: now},
			{ID: "pl-events", Name: "用户行为流式同步", Source: "Kafka", Target: "Iceberg / events", Status: "running", Throughput: 68420, Latency: 216, Parallelism: 12, Checkpoint: "8 秒前", UpdatedAt: now},
			{ID: "pl-inventory", Name: "库存变更镜像", Source: "MySQL", Target: "StarRocks / inventory", Status: "running", Throughput: 12840, Latency: 302, Parallelism: 4, Checkpoint: "21 秒前", UpdatedAt: now},
			{ID: "pl-payment", Name: "支付清结算宽表", Source: "Kafka", Target: "StarRocks / payment", Status: "running", Throughput: 8640, Latency: 196, Parallelism: 6, Checkpoint: "16 秒前", UpdatedAt: now},
			{ID: "pl-archive", Name: "历史订单归档", Source: "Oracle", Target: "Iceberg / archive", Status: "paused", Throughput: 0, Latency: 0, Parallelism: 2, Checkpoint: "2 小时前", UpdatedAt: now},
		},
		Assets: []Asset{
			{ID: "orders", Name: "fact_orders", Namespace: "lakeview.ods", Format: "ICEBERG v2", Rows: "18.42 亿", Size: "428.6 TB", Snapshots: 1284, Freshness: "4 秒前", Owner: "交易数据域", Quality: 99.8},
			{ID: "events", Name: "user_events", Namespace: "lakeview.dwd", Format: "ICEBERG v2", Rows: "96.18 亿", Size: "816.2 TB", Snapshots: 3286, Freshness: "2 秒前", Owner: "用户增长域", Quality: 99.9},
			{ID: "inventory", Name: "inventory_snapshot", Namespace: "lakeview.dwd", Format: "ICEBERG v2", Rows: "2.86 亿", Size: "48.3 TB", Snapshots: 846, Freshness: "12 秒前", Owner: "供应链域", Quality: 99.6},
			{ID: "payment", Name: "payment_wide", Namespace: "lakeview.dws", Format: "ICEBERG v2", Rows: "12.68 亿", Size: "286.4 TB", Snapshots: 1642, Freshness: "7 秒前", Owner: "财务数据域", Quality: 99.7},
			{ID: "customer", Name: "customer_360", Namespace: "lakeview.ads", Format: "ICEBERG v2", Rows: "8,426 万", Size: "18.9 TB", Snapshots: 426, Freshness: "36 秒前", Owner: "客户数据域", Quality: 99.9},
		},
		Events: []Event{
			{ID: "e1", Time: now.Format("15:04:05"), Type: "commit", Title: "Iceberg 快照已提交", Detail: "fact_orders · snapshot 841902761"},
			{ID: "e2", Time: now.Add(-4 * time.Second).Format("15:04:05"), Type: "checkpoint", Title: "Checkpoint 完成", Detail: "用户行为流式同步 · 68.4 MB · 1.8s"},
			{ID: "e3", Time: now.Add(-8 * time.Second).Format("15:04:05"), Type: "query", Title: "StarRocks 查询加速", Detail: "payment_wide · 18ms · 命中物化视图"},
			{ID: "e4", Time: now.Add(-15 * time.Second).Format("15:04:05"), Type: "schema", Title: "Schema 演进已应用", Detail: "customer_360 · ADD COLUMN membership_tier"},
			{ID: "e5", Time: now.Add(-22 * time.Second).Format("15:04:05"), Type: "system", Title: "RustFS 分片校验通过", Detail: "4 / 4 节点 · 128 / 128 数据块"},
		},
		Federation: NewFederationWorkspace(),
	}}
	state.observedServices = make(map[string]Service, len(state.snapshot.Services))
	for _, service := range state.snapshot.Services {
		state.observedServices[service.ID] = service
	}
	state.observedMode = state.snapshot.Mode
	state.observedRuntime = state.snapshot.Runtime
	state.generator.Generate(&state.snapshot, now, state.manualStatuses)
	return state
}

func cloneObservability(in Observability) Observability {
	out := in
	out.Stages = append([]PerformanceStage(nil), in.Stages...)
	out.SLOs = append([]ServiceLevelObjective(nil), in.SLOs...)
	return out
}

// initialMetricEvidence 标记初始快照里的静态占位值：
// 它们不是任何真实采集结果，首个 2 秒采样后会被 monitor-generator 覆盖。
func initialMetricEvidence(unit string) EvidenceMeta {
	return DemoEvidence(
		"control/state.go 初始快照",
		"静态初始值 · 首个 2 秒采样后由 monitor-generator 覆盖",
		WithUnit(unit),
		WithRetention("仅在首次采样前有效"),
	)
}

func (s *State) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneSnapshot(s.snapshot)
}

func cloneSnapshot(in Snapshot) Snapshot {
	out := in
	out.Generator.Faults = append([]GeneratorFault{}, in.Generator.Faults...)
	out.Metrics = append([]Metric(nil), in.Metrics...)
	out.ThroughputSeries = append([]float64(nil), in.ThroughputSeries...)
	out.ThroughputBaseline = append([]float64(nil), in.ThroughputBaseline...)
	out.LatencySeries = append([]float64(nil), in.LatencySeries...)
	out.StorageSeries = append([]float64(nil), in.StorageSeries...)
	out.JobsSeries = append([]float64(nil), in.JobsSeries...)
	out.Services = append([]Service(nil), in.Services...)
	out.Pipelines = append([]Pipeline(nil), in.Pipelines...)
	out.Assets = append([]Asset(nil), in.Assets...)
	out.Events = append([]Event(nil), in.Events...)
	out.Observability = cloneObservability(in.Observability)
	out.Capacity = cloneCapacity(in.Capacity)
	out.Federation = cloneFederation(in.Federation)
	return out
}

func (s *State) Advance() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.generator.Generate(&s.snapshot, time.Now(), s.manualStatuses)
	return cloneSnapshot(s.snapshot)
}

func (s *State) CreatePipeline(draft PipelineDraft) (Snapshot, error) {
	draft.Name = strings.TrimSpace(draft.Name)
	if draft.Name == "" || len([]rune(draft.Name)) > 80 {
		return Snapshot{}, errors.New("链路名称不能为空且不能超过 80 个字符")
	}
	if !oneOf(draft.Source, "PostgreSQL", "Kafka", "MySQL", "Oracle") || !oneOf(draft.Target, "Iceberg", "StarRocks") {
		return Snapshot{}, errors.New("不支持的数据源或目标引擎")
	}
	if draft.Parallelism < 1 || draft.Parallelism > 16 || !oneOf(draft.Checkpoint, "5s", "10s", "30s", "60s") {
		return Snapshot{}, errors.New("并行度或 Checkpoint 配置无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sequence++
	now := time.Now()
	id := fmt.Sprintf("pl-custom-%d", now.UnixMilli())
	pipeline := Pipeline{ID: id, Name: draft.Name, Source: draft.Source, Target: draft.Target + " / streaming_sink", Status: "running", Throughput: 1280, Latency: 240, Parallelism: draft.Parallelism, Checkpoint: "刚刚", UpdatedAt: now}
	s.snapshot.Pipelines = append([]Pipeline{pipeline}, s.snapshot.Pipelines...)
	s.snapshot.Events = append([]Event{{ID: "event-" + id, Time: now.Format("15:04:05"), Type: "system", Title: "新同步链路已进入运行态", Detail: fmt.Sprintf("%s · %s → %s · parallelism=%d", draft.Name, draft.Source, draft.Target, draft.Parallelism)}}, s.snapshot.Events...)
	s.snapshot.Timestamp = now
	s.generator.Generate(&s.snapshot, now, s.manualStatuses)
	return cloneSnapshot(s.snapshot), nil
}

func (s *State) SetPipelineStatus(id, action string) (Snapshot, error) {
	if !oneOf(action, "pause", "resume") {
		return Snapshot{}, errors.New("仅支持 pause 或 resume 操作")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.snapshot.Pipelines {
		if s.snapshot.Pipelines[i].ID != id {
			continue
		}
		now := time.Now()
		if action == "pause" {
			s.snapshot.Pipelines[i].Status = "paused"
			s.snapshot.Pipelines[i].Throughput = 0
			s.snapshot.Pipelines[i].Checkpoint = "刚刚"
		} else {
			s.snapshot.Pipelines[i].Status = "running"
			s.snapshot.Pipelines[i].Throughput = 1280
			s.snapshot.Pipelines[i].Latency = 240
		}
		s.snapshot.Pipelines[i].UpdatedAt = now
		s.manualStatuses[id] = map[string]string{"pause": "paused", "resume": "running"}[action]
		s.snapshot.Events = append([]Event{{ID: fmt.Sprintf("event-%d", now.UnixNano()), Time: now.Format("15:04:05"), Type: "system", Title: map[string]string{"pause": "链路已安全暂停", "resume": "链路已恢复运行"}[action], Detail: s.snapshot.Pipelines[i].Name + " · 控制面操作已确认"}}, s.snapshot.Events...)
		s.snapshot.Timestamp = now
		s.generator.Generate(&s.snapshot, now, s.manualStatuses)
		return cloneSnapshot(s.snapshot), nil
	}
	return Snapshot{}, errors.New("未找到指定链路")
}

func (s *State) SaveFederationPlan(draft FederationPlanDraft) (Snapshot, error) {
	now := time.Now()
	plan, err := BuildFederationPlan(draft, now)
	if err != nil {
		return Snapshot{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snapshot.Federation.Plans = append([]FederationPlan{plan}, s.snapshot.Federation.Plans...)
	s.snapshot.Events = append([]Event{{
		ID: "event-" + plan.ID, Time: now.Format("15:04:05"), Type: "system", Level: "INFO", Source: "federation-planner",
		Title: "接入方案已保存，等待人工执行", Detail: plan.Name + " · 本地规则规划器 · 未访问外部系统",
	}}, s.snapshot.Events...)
	s.snapshot.Timestamp = now
	s.generator.Generate(&s.snapshot, now, s.manualStatuses)
	return cloneSnapshot(s.snapshot), nil
}

func (s *State) DeleteFederationPlan(id string) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for index, plan := range s.snapshot.Federation.Plans {
		if plan.ID != id {
			continue
		}
		s.snapshot.Federation.Plans = append(s.snapshot.Federation.Plans[:index], s.snapshot.Federation.Plans[index+1:]...)
		now := time.Now()
		s.snapshot.Events = append([]Event{{
			ID: fmt.Sprintf("event-delete-%d", now.UnixNano()), Time: now.Format("15:04:05"), Type: "system", Level: "INFO", Source: "federation-planner",
			Title: "本地接入方案已删除", Detail: plan.Name + " · 未对外部系统执行任何操作",
		}}, s.snapshot.Events...)
		s.snapshot.Timestamp = now
		s.generator.Generate(&s.snapshot, now, s.manualStatuses)
		return cloneSnapshot(s.snapshot), nil
	}
	return Snapshot{}, errors.New("未找到指定接入方案")
}

func (s *State) GeneratorConfig() GeneratorConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.generator.Config()
}

func (s *State) SetGeneratorConfig(config GeneratorConfig) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.generator.SetConfig(config); err != nil {
		return Snapshot{}, err
	}
	if !config.Enabled {
		s.restoreObservedServices()
	}
	s.generator.Generate(&s.snapshot, time.Now(), s.manualStatuses)
	return cloneSnapshot(s.snapshot), nil
}

func (s *State) SetGeneratorScenario(name string) (Snapshot, error) {
	config, err := ScenarioConfig(name)
	if err != nil {
		return Snapshot{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.generator.SetConfig(config); err != nil {
		return Snapshot{}, err
	}
	s.generator.Generate(&s.snapshot, time.Now(), s.manualStatuses)
	return cloneSnapshot(s.snapshot), nil
}

func (s *State) SetGeneratorFault(fault GeneratorFault, active bool) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.generator.SetFault(fault, active); err != nil {
		return Snapshot{}, err
	}
	s.generator.Generate(&s.snapshot, time.Now(), s.manualStatuses)
	return cloneSnapshot(s.snapshot), nil
}

func (s *State) ClearGeneratorFaults() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.generator.ClearFaults()
	s.generator.Generate(&s.snapshot, time.Now(), s.manualStatuses)
	return cloneSnapshot(s.snapshot)
}

func (s *State) restoreObservedServices() {
	if s.observedServices == nil {
		return
	}
	for index := range s.snapshot.Services {
		if observed, ok := s.observedServices[s.snapshot.Services[index].ID]; ok {
			s.snapshot.Services[index] = observed
		}
	}
	s.snapshot.Mode = s.observedMode
	s.snapshot.Runtime = s.observedRuntime
}

func oneOf(value string, allowed ...string) bool {
	for _, item := range allowed {
		if value == item {
			return true
		}
	}
	return false
}
