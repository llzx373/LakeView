package control

import "time"

type Metric struct {
	ID       string       `json:"id"`
	Label    string       `json:"label"`
	Value    string       `json:"value"`
	Unit     string       `json:"unit"`
	Delta    string       `json:"delta"`
	Trend    string       `json:"trend"`
	Hint     string       `json:"hint"`
	Evidence EvidenceMeta `json:"evidence"`
}

type Service struct {
	ID           string  `json:"id"`
	Kind         string  `json:"kind,omitempty"`
	Name         string  `json:"name"`
	Role         string  `json:"role"`
	Status       string  `json:"status"`
	Version      string  `json:"version"`
	Nodes        int     `json:"nodes"`
	HealthyNodes int     `json:"healthyNodes"`
	CPU          float64 `json:"cpu"`
	Memory       float64 `json:"memory"`
	Latency      float64 `json:"latency"`
	Description  string  `json:"description"`
	Endpoint     string  `json:"endpoint"`
	URL          string  `json:"url,omitempty"`
}

type Pipeline struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Source      string    `json:"source"`
	Target      string    `json:"target"`
	Status      string    `json:"status"`
	Throughput  float64   `json:"throughput"`
	Latency     float64   `json:"latency"`
	Parallelism int       `json:"parallelism"`
	Checkpoint  string    `json:"checkpoint"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type Asset struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Namespace string  `json:"namespace"`
	Format    string  `json:"format"`
	Rows      string  `json:"rows"`
	Size      string  `json:"size"`
	Snapshots int     `json:"snapshots"`
	Freshness string  `json:"freshness"`
	Owner     string  `json:"owner"`
	Quality   float64 `json:"quality"`
}

type Event struct {
	ID     string `json:"id"`
	Time   string `json:"time"`
	Type   string `json:"type"`
	Level  string `json:"level"`
	Source string `json:"source"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

type PerformanceStage struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Latency float64 `json:"latency"`
	Share   float64 `json:"share"`
}

type ServiceLevelObjective struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Value  float64 `json:"value"`
	Target float64 `json:"target"`
	Window string  `json:"window"`
}

type Observability struct {
	Stages      []PerformanceStage      `json:"stages"`
	SLOs        []ServiceLevelObjective `json:"slos"`
	ErrorBudget float64                 `json:"errorBudget"`
}

type Snapshot struct {
	SampleID           uint64              `json:"sampleId"`
	Timestamp          time.Time           `json:"timestamp"`
	Mode               string              `json:"mode"`
	Runtime            string              `json:"runtime"`
	Generator          GeneratorConfig     `json:"generator"`
	Metrics            []Metric            `json:"metrics"`
	ThroughputSeries   []float64           `json:"throughputSeries"`
	ThroughputBaseline []float64           `json:"throughputBaseline"`
	LatencySeries      []float64           `json:"latencySeries"`
	StorageSeries      []float64           `json:"storageSeries"`
	JobsSeries         []float64           `json:"jobsSeries"`
	Services           []Service           `json:"services"`
	Pipelines          []Pipeline          `json:"pipelines"`
	Assets             []Asset             `json:"assets"`
	Events             []Event             `json:"events"`
	Observability      Observability       `json:"observability"`
	Capacity           Capacity            `json:"capacity"`
	Federation         FederationWorkspace `json:"federation"`
}

type PipelineDraft struct {
	Name        string `json:"name"`
	Source      string `json:"source"`
	Target      string `json:"target"`
	Parallelism int    `json:"parallelism"`
	Checkpoint  string `json:"checkpoint"`
}

type PipelineAction struct {
	Action string `json:"action"`
}
