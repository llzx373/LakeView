package control

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// =============================================================================
// 步骤 10 · 长期历史、降采样、保留期、数据缺口与跨组件因果证据
//
// 设计边界（路线图 3.4 / 5.3.4 / 8.2 / 9.1 / 12.2）：
//   - 2 秒 SSE 快照与会话序列只承担实时观测；本文件描述的分钟/小时/天级历史
//     是独立落盘的长期数据，不从 SSE 回填，也不回填进程启动前不存在的样本；
//   - 历史从进程首次运行开始积累，窗口早于积累起点时必须返回 not-collected，
//     而不是编造曲线；
//   - 字段匹配关联（runId / queryId / snapshotId / assetId / pipelineId 相等）
//     不是分布式 Trace：本控制面没有接入任何探测器，因此 traceState 恒为
//     field-match，traceId 永远不会出现在载荷中。
// =============================================================================

// HistoryGranularity 是长期历史的粒度。
type HistoryGranularity string

const (
	HistoryGranularityMinute HistoryGranularity = "minute"
	HistoryGranularityHour   HistoryGranularity = "hour"
	HistoryGranularityDay    HistoryGranularity = "day"
)

// HistoryGranularities 按从细到粗列出全部粒度。
func HistoryGranularities() []HistoryGranularity {
	return []HistoryGranularity{HistoryGranularityMinute, HistoryGranularityHour, HistoryGranularityDay}
}

// Valid 判断粒度是否受支持。
func (g HistoryGranularity) Valid() bool {
	return oneOf(string(g), string(HistoryGranularityMinute), string(HistoryGranularityHour), string(HistoryGranularityDay))
}

// BucketSize 返回一个粒度桶的时长。
func (g HistoryGranularity) BucketSize() time.Duration {
	switch g {
	case HistoryGranularityMinute:
		return time.Minute
	case HistoryGranularityHour:
		return time.Hour
	case HistoryGranularityDay:
		return 24 * time.Hour
	default:
		return 0
	}
}

// Label 返回中文名称，用于接口披露与前端展示。
func (g HistoryGranularity) Label() string {
	switch g {
	case HistoryGranularityMinute:
		return "分钟"
	case HistoryGranularityHour:
		return "小时"
	case HistoryGranularityDay:
		return "天"
	default:
		return string(g)
	}
}

// bucketStart 把时间对齐到粒度桶起点（UTC）。
func (g HistoryGranularity) bucketStart(at time.Time) time.Time {
	at = at.UTC()
	switch g {
	case HistoryGranularityMinute:
		return at.Truncate(time.Minute)
	case HistoryGranularityHour:
		return at.Truncate(time.Hour)
	case HistoryGranularityDay:
		year, month, day := at.Date()
		return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	default:
		return at
	}
}

// 保留期限默认值：分钟级 24 小时、小时级 90 天、天级 400 天。
// 它们可以被 HistoryStoreOptions.Retention（或 LAKEVIEW_HISTORY_RETENTION_* 环境变量）
// 覆盖，但接口一律按实际生效值披露（HistoryRetention）。
const (
	HistoryMinuteRetention = 24 * time.Hour
	HistoryHourRetention   = 90 * 24 * time.Hour
	HistoryDayRetention    = 400 * 24 * time.Hour
)

// HistoryRawInterval 是既有 monitor-generator 的采样间隔（2 秒）。
const HistoryRawInterval = 2 * time.Second

// HistoryRecorderInterval 是历史落盘协程的采样间隔，与 SSE 推进频率保持一致，
// 但二者是不同的协程：历史写盘不会阻塞 2 秒一次的快照推进。
const HistoryRecorderInterval = 2 * time.Second

// HistoryComparisonMinimumSamples 是比较窗口可判定变化率所需的最小原始样本数。
// 低于该值时返回 insufficient-samples，而不是给出确定的变化率（路线图 12.2）。
const HistoryComparisonMinimumSamples = 3

// HistoryComparisonMinimumCoverage 是比较窗口可判定变化率所需的最小覆盖率。
// 即使样本数够，若窗口内大量时间桶缺失（覆盖率过低），也只会返回 insufficient-samples。
const HistoryComparisonMinimumCoverage = .5

// DefaultRetention 返回各粒度的默认保留期。
func DefaultRetention() map[HistoryGranularity]time.Duration {
	return map[HistoryGranularity]time.Duration{
		HistoryGranularityMinute: HistoryMinuteRetention,
		HistoryGranularityHour:   HistoryHourRetention,
		HistoryGranularityDay:    HistoryDayRetention,
	}
}

// HistoryTimestampSource 说明时间戳来自哪里：本地时钟、生成器时间或演示种子。
// 前端必须原样披露，不能把演示种子的时间戳说成真实采集时间。
type HistoryTimestampSource string

const (
	HistoryTimestampLocalClock HistoryTimestampSource = "local-clock"
	HistoryTimestampGenerator  HistoryTimestampSource = "generator-time"
	HistoryTimestampDemoSeed   HistoryTimestampSource = "demo-seed"
)

// Label 返回时间戳来源的中文说明。
func (s HistoryTimestampSource) Label() string {
	switch s {
	case HistoryTimestampLocalClock:
		return "本地时钟"
	case HistoryTimestampGenerator:
		return "生成器时间"
	case HistoryTimestampDemoSeed:
		return "演示种子时间"
	default:
		return "未声明"
	}
}

// HistoryMetricDefinition 是长期历史指标的定义。
// 目前只有 monitor-generator 产出的 4 个实时序列具备 2 秒采样来源；
// 其余指标（成本、审计、事故）属于后续步骤，不在这里伪造。
type HistoryMetricDefinition struct {
	ID          string
	Label       string
	Unit        string
	Description string
	// SeedBase / SeedSwing 只用于可选演示种子（LAKEVIEW_HISTORY_SEED=demo），
	// 默认关闭；开启时数据一律标注 origin=demo。
	SeedBase  float64
	SeedSwing float64
}

// historyMetricDefinitions 按前端展示顺序返回可查询的指标。
func historyMetricDefinitions() []HistoryMetricDefinition {
	return []HistoryMetricDefinition{
		{ID: "throughput", Label: "实时摄取吞吐", Unit: "K evt/s", Description: "运行链路 2 秒采样的吞吐求和，按桶取均值", SeedBase: 128.4, SeedSwing: .18},
		{ID: "latency", Label: "端到端延迟 P95", Unit: "ms", Description: "运行链路 P95 峰值的 2 秒采样，按桶取均值", SeedBase: 238, SeedSwing: .22},
		{ID: "storage", Label: "湖仓数据总量", Unit: "PB", Description: "按 2 KiB / 事件推算的累计容量，按桶取均值", SeedBase: 2.84, SeedSwing: .06},
		{ID: "jobs", Label: "活跃同步链路", Unit: "条", Description: "当前快照中运行中的链路数量，按桶取均值", SeedBase: 4, SeedSwing: .12},
	}
}

func historyMetricDefinition(metric string) (HistoryMetricDefinition, bool) {
	for _, definition := range historyMetricDefinitions() {
		if definition.ID == metric {
			return definition, true
		}
	}
	return HistoryMetricDefinition{}, false
}

// expectedSamples 返回一个粒度桶在 2 秒采样下的期望样本数。
func expectedSamples(granularity HistoryGranularity) int {
	switch granularity {
	case HistoryGranularityMinute:
		return int(time.Minute / HistoryRawInterval)
	case HistoryGranularityHour:
		return int(time.Hour / HistoryRawInterval)
	case HistoryGranularityDay:
		return int(24 * time.Hour / HistoryRawInterval)
	default:
		return 0
	}
}

// =============================================================================
// 数据模型
// =============================================================================

// HistoryRetention 是某一粒度的保留期披露。
type HistoryRetention struct {
	Granularity HistoryGranularity `json:"granularity"`
	Label       string             `json:"label"`
	Hours       float64            `json:"hours"`
	Note        string             `json:"note"`
}

func historyRetentionOf(granularity HistoryGranularity, duration time.Duration) HistoryRetention {
	return HistoryRetention{
		Granularity: granularity,
		Label:       fmt.Sprintf("%s级保留 %s", granularity.Label(), describeHistoryDuration(duration)),
		Hours:       duration.Hours(),
		Note:        fmt.Sprintf("%s级数据超过 %s 后由控制面自动清理，清理是删除而不是插值或补零", granularity.Label(), describeHistoryDuration(duration)),
	}
}

// describeHistoryDuration 把时长写成中文可读形式（小时/天）。
func describeHistoryDuration(duration time.Duration) string {
	if duration <= 0 {
		return "未声明"
	}
	if duration%(24*time.Hour) == 0 {
		return fmt.Sprintf("%d 天", int(duration/(24*time.Hour)))
	}
	if duration >= 48*time.Hour {
		return fmt.Sprintf("%.1f 天", duration.Hours()/24)
	}
	if duration%time.Hour == 0 {
		return fmt.Sprintf("%d 小时", int(duration/time.Hour))
	}
	return fmt.Sprintf("%.1f 小时", duration.Hours())
}

// HistorySampling 披露采样口径。
type HistorySampling struct {
	RawIntervalSeconds       int   `json:"rawIntervalSeconds"`
	RecorderIntervalSeconds  int   `json:"recorderIntervalSeconds"`
	BucketSeconds            int64 `json:"bucketSeconds"`
	ExpectedSamplesPerBucket int   `json:"expectedSamplesPerBucket"`
}

func historySamplingOf(granularity HistoryGranularity) HistorySampling {
	return HistorySampling{
		RawIntervalSeconds:       int(HistoryRawInterval / time.Second),
		RecorderIntervalSeconds:  int(HistoryRecorderInterval / time.Second),
		BucketSeconds:            int64(granularity.BucketSize() / time.Second),
		ExpectedSamplesPerBucket: expectedSamples(granularity),
	}
}

// HistoryDownsampleRule 披露降采样规则：均值/最大值/最小值的取舍与样本数。
type HistoryDownsampleRule struct {
	Input      string `json:"input"`
	Output     string `json:"output"`
	Value      string `json:"value"`
	MinMax     string `json:"minMax"`
	Samples    string `json:"samples"`
	GapPolicy  string `json:"gapPolicy"`
	Idempotent string `json:"idempotent"`
	Summary    string `json:"summary"`
}

func historyDownsampleRuleOf(granularity HistoryGranularity) HistoryDownsampleRule {
	switch granularity {
	case HistoryGranularityMinute:
		return HistoryDownsampleRule{
			Input:      "monitor-generator 每 2 秒一次的原始采样",
			Output:     "分钟桶（桶起点对齐 UTC 整分）",
			Value:      "取桶内全部原始样本的算术均值作为点值",
			MinMax:     "同时保留桶内最小值与最大值（minValue / maxValue），均值不会掩盖尖峰",
			Samples:    "samples 记录桶内真实参与计算的原始样本数，expectedSamples=30 用于计算覆盖率",
			GapPolicy:  "桶内没有任何原始样本时不生成数值；缺口单独记录，不插值也不补 0",
			Idempotent: "同一 2 秒采样槽重复写入只计一次样本",
			Summary:    "2s → 1m：均值 + 最小/最大值 + 样本数",
		}
	case HistoryGranularityHour:
		return HistoryDownsampleRule{
			Input:      "分钟桶",
			Output:     "小时桶（桶起点对齐 UTC 整点）",
			Value:      "按样本数加权求均值：Σ(分钟均值×分钟样本数)/Σ分钟样本数，等价于对原始样本求均值",
			MinMax:     "最大值取分钟最大值中的最大者，最小值取分钟最小值中的最小者",
			Samples:    "samples 为分钟内样本数之和；expectedSamples=1800",
			GapPolicy:  "分钟桶缺失不生成数值，缺口在查询时以断点披露",
			Idempotent: "按分钟桶起点整体重算，重复降采样不会重复累加",
			Summary:    "1m → 1h：样本数加权均值 + 极值传播",
		}
	default:
		return HistoryDownsampleRule{
			Input:      "小时桶",
			Output:     "天桶（桶起点对齐 UTC 零点）",
			Value:      "按样本数加权求均值：Σ(小时均值×小时样本数)/Σ小时样本数",
			MinMax:     "最大值取小时最大值中的最大者，最小值取小时最小值中的最小者",
			Samples:    "samples 为小时内样本数之和；expectedSamples=43200",
			GapPolicy:  "小时桶缺失不生成数值，缺口在查询时以断点披露",
			Idempotent: "按小时桶起点整体重算，重复降采样不会重复累加",
			Summary:    "1h → 1d：样本数加权均值 + 极值传播",
		}
	}
}

// HistoryPoint 是一个历史数据点，也是缺口标记。
// 缺口点没有数值（Value=nil），前端必须据此断开曲线，而不是连成假趋势。
type HistoryPoint struct {
	Timestamp time.Time      `json:"timestamp"`
	Value     *float64       `json:"value,omitempty"`
	Samples   int            `json:"samples"`
	Expected  int            `json:"expectedSamples"`
	Coverage  *float64       `json:"coverage,omitempty"`
	MinValue  *float64       `json:"minValue,omitempty"`
	MaxValue  *float64       `json:"maxValue,omitempty"`
	Gap       bool           `json:"gap"`
	GapReason string         `json:"gapReason,omitempty"`
	Origin    EvidenceOrigin `json:"origin"`

	// ticks 记录已计入的原始采样槽，用于幂等写入；不落盘、不进入 JSON。
	ticks map[int64]struct{}
}

// HasValue 表示该点是否真的带数值。
func (p HistoryPoint) HasValue() bool {
	return !p.Gap && p.Value != nil
}

// historyBucket 是写入侧的聚合累加器：保存均值所需的 sum/samples 与极值。
type historyBucket struct {
	Sum      float64
	Samples  int
	Min      float64
	Max      float64
	HasValue bool
	Origin   EvidenceOrigin
	Ticks    map[int64]struct{}
}

// Add 把一次原始采样累加进桶。
// 返回 false 表示该采样槽已经计入（幂等），调用方不需要再更新任何聚合。
func (b *historyBucket) Add(value float64, tick int64, origin EvidenceOrigin) bool {
	if b.Ticks == nil {
		b.Ticks = make(map[int64]struct{}, 32)
	}
	if _, seen := b.Ticks[tick]; seen {
		return false
	}
	b.Ticks[tick] = struct{}{}
	if !b.HasValue {
		b.Min, b.Max, b.HasValue = value, value, true
	} else {
		b.Min = math.Min(b.Min, value)
		b.Max = math.Max(b.Max, value)
	}
	b.Sum += value
	b.Samples++
	if b.Origin == "" {
		b.Origin = origin
	} else if b.Origin != origin {
		// 一个桶里混入不同来源时，按最弱来源披露（demo 优先），避免把演示数据说成实测。
		b.Origin = weakerEvidenceOrigin(b.Origin, origin)
	}
	return true
}

// Mean 返回桶内均值。
func (b *historyBucket) Mean() float64 {
	if b.Samples == 0 {
		return 0
	}
	return b.Sum / float64(b.Samples)
}

// Point 把累加器转换为可落盘的数据点。
func (b *historyBucket) Point(start time.Time, granularity HistoryGranularity) HistoryPoint {
	point := HistoryPoint{
		Timestamp: start.UTC(),
		Expected:  expectedSamples(granularity),
		Origin:    b.Origin,
	}
	if !b.HasValue || b.Samples == 0 {
		point.Gap = true
		point.GapReason = "该时间桶没有采集到原始样本"
		return point
	}
	mean := roundTo(b.Mean(), 4)
	point.Value = floatPtr(mean)
	point.Samples = b.Samples
	point.MinValue = floatPtr(roundTo(b.Min, 4))
	point.MaxValue = floatPtr(roundTo(b.Max, 4))
	coverage := 1.0
	if expected := point.Expected; expected > 0 {
		coverage = math.Min(1, float64(b.Samples)/float64(expected))
	}
	point.Coverage = floatPtr(roundTo(coverage, 4))
	return point
}

// weakerEvidenceOrigin 选择更弱的证据来源：demo < simulation < runtime。
// 混桶时宁可把来源说得更弱，也不能把演示或模拟数据说成运行时采集。
func weakerEvidenceOrigin(left, right EvidenceOrigin) EvidenceOrigin {
	rank := func(origin EvidenceOrigin) int {
		switch origin {
		case OriginRuntime:
			return 3
		case OriginLocalPlanner, OriginConfiguration:
			return 2
		case OriginSimulation:
			return 1
		case OriginDemo:
			return 0
		default:
			return 0
		}
	}
	if rank(right) < rank(left) {
		return right
	}
	return left
}

// aggregateHistoryPoints 把一组子桶数据点聚合为父桶数据点。
// 规则与 historyDownsampleRuleOf 一致：样本数加权均值 + 极值传播 + 样本数求和。
// 子桶里没有任何真实数值时返回 ok=false（不生成数值点）。
func aggregateHistoryPoints(start time.Time, granularity HistoryGranularity, children []HistoryPoint) (HistoryPoint, bool) {
	bucket := &historyBucket{}
	for _, child := range children {
		if !child.HasValue() {
			continue
		}
		weight := child.Samples
		if weight <= 0 {
			weight = 1
		}
		bucket.Sum += *child.Value * float64(weight)
		bucket.Samples += weight
		if !bucket.HasValue {
			bucket.Min = historyPointBound(child, true)
			bucket.Max = historyPointBound(child, false)
			bucket.HasValue = true
		} else {
			bucket.Min = math.Min(bucket.Min, historyPointBound(child, true))
			bucket.Max = math.Max(bucket.Max, historyPointBound(child, false))
		}
		if bucket.Origin == "" {
			bucket.Origin = child.Origin
		} else if child.Origin != "" {
			bucket.Origin = weakerEvidenceOrigin(bucket.Origin, child.Origin)
		}
	}
	if !bucket.HasValue {
		return HistoryPoint{}, false
	}
	return bucket.Point(start, granularity), true
}

// historyPointBound 返回子桶的最小或最大值；缺失时退回点值。
func historyPointBound(point HistoryPoint, minimum bool) float64 {
	if minimum {
		if point.MinValue != nil {
			return *point.MinValue
		}
	} else if point.MaxValue != nil {
		return *point.MaxValue
	}
	if point.Value != nil {
		return *point.Value
	}
	return 0
}

// HistoryGap 是查询返回的缺口区间。
type HistoryGap struct {
	From           time.Time      `json:"from"`
	To             time.Time      `json:"to"`
	Reason         string         `json:"reason"`
	MissingBuckets int            `json:"missingBuckets"`
	Origin         EvidenceOrigin `json:"origin"`
}

// HistoryGapRecord 是落盘的缺口记录（区间形式，避免停机时间很长时写入海量标记点）。
type HistoryGapRecord struct {
	Granularity HistoryGranularity `json:"granularity"`
	From        time.Time          `json:"from"`
	To          time.Time          `json:"to"`
	Reason      string             `json:"reason"`
	Origin      EvidenceOrigin     `json:"origin"`
	RecordedAt  time.Time          `json:"recordedAt"`
}

// HistoryRange 描述某一粒度当前已积累的历史范围。
type HistoryRange struct {
	From       *time.Time     `json:"from,omitempty"`
	To         *time.Time     `json:"to,omitempty"`
	Points     int            `json:"points"`
	Gaps       int            `json:"gaps"`
	Buckets    int            `json:"buckets"`
	Origin     EvidenceOrigin `json:"origin"`
	DemoPoints int            `json:"demoPoints"`
}

// HasData 表示该粒度是否已经积累了真实数据点。
func (r HistoryRange) HasData() bool {
	return r.Points > 0 && r.From != nil && r.To != nil
}

// HistorySeriesStats 是本次窗口的统计摘要。
type HistorySeriesStats struct {
	Points          int        `json:"points"`
	GapMarkers      int        `json:"gapMarkers"`
	Samples         int        `json:"samples"`
	ExpectedSamples int        `json:"expectedSamples"`
	Coverage        *float64   `json:"coverage,omitempty"`
	DemoPoints      int        `json:"demoPoints"`
	LivePoints      int        `json:"livePoints"`
	FirstPoint      *time.Time `json:"firstPoint,omitempty"`
	LastPoint       *time.Time `json:"lastPoint,omitempty"`
}

// HistoryRequestedRange 是本次查询的绝对时间范围。
type HistoryRequestedRange struct {
	From        time.Time `json:"from"`
	To          time.Time `json:"to"`
	RequestedTo time.Time `json:"requestedTo"`
	Defaulted   bool      `json:"defaulted"`
	Clamped     bool      `json:"clamped"`
	Note        string    `json:"note,omitempty"`
}

// HistorySeries 是 GET /api/v1/history 返回的单个序列。
type HistorySeries struct {
	Metric               string                 `json:"metric"`
	MetricLabel          string                 `json:"metricLabel"`
	Granularity          HistoryGranularity     `json:"granularity"`
	Unit                 string                 `json:"unit"`
	Points               []HistoryPoint         `json:"points"`
	Gaps                 []HistoryGap           `json:"gaps"`
	Range                HistoryRequestedRange  `json:"range"`
	Available            HistoryRange           `json:"available"`
	Retention            HistoryRetention       `json:"retention"`
	Sampling             HistorySampling        `json:"sampling"`
	Downsample           HistoryDownsampleRule  `json:"downsample"`
	Comparison           HistoryComparison      `json:"comparison"`
	TimestampSource      HistoryTimestampSource `json:"timestampSource"`
	TimestampSourceLabel string                 `json:"timestampSourceLabel"`
	Stats                HistorySeriesStats     `json:"stats"`
	DemoSeed             bool                   `json:"demoSeed"`
	Evidence             EvidenceMeta           `json:"evidence"`
}

// HistoryMetricInfo 是 GET /api/v1/history/metrics 的元素：可查询的指标、
// 粒度、保留期与已有历史范围。
type HistoryMetricInfo struct {
	ID            string                                       `json:"id"`
	Label         string                                       `json:"label"`
	Unit          string                                       `json:"unit"`
	Description   string                                       `json:"description"`
	Granularities []HistoryGranularity                         `json:"granularities"`
	Retention     map[HistoryGranularity]HistoryRetention      `json:"retention"`
	Sampling      map[HistoryGranularity]HistorySampling       `json:"sampling"`
	Downsample    map[HistoryGranularity]HistoryDownsampleRule `json:"downsample"`
	Available     map[HistoryGranularity]HistoryRange          `json:"available"`
	Evidence      EvidenceMeta                                 `json:"evidence"`
}

// =============================================================================
// 请求解析与校验
// =============================================================================

var (
	// ErrHistoryMetricUnknown 表示 metric 不在可查询目录中。
	ErrHistoryMetricUnknown = errors.New("未知的历史指标")
	// ErrHistoryGranularityInvalid 表示 granularity 非法。
	ErrHistoryGranularityInvalid = errors.New("历史粒度非法")
	// ErrHistoryRangeInvalid 表示 from / to 缺失、无法解析或顺序错误。
	ErrHistoryRangeInvalid = errors.New("历史时间窗口非法")
	// ErrHistoryRangeExpired 表示窗口落在保留期之外。
	ErrHistoryRangeExpired = errors.New("历史时间窗口超出保留期")
)

// HistoryRequest 是解析后的历史查询。
type HistoryRequest struct {
	Metric      string
	Granularity HistoryGranularity
	From        time.Time
	To          time.Time
	Defaulted   bool
}

// ParseHistoryRequest 校验并规范化查询参数。
// 未知 metric、非法粒度、无法解析的时间、from 晚于 to 一律返回可读错误（HTTP 400），
// 保留期判定留给 HistoryStore.Query —— 它才知道实际生效的保留期。
func ParseHistoryRequest(metric, granularity, from, to string, now time.Time) (HistoryRequest, error) {
	now = now.UTC()
	metric = strings.TrimSpace(metric)
	if metric == "" {
		return HistoryRequest{}, fmt.Errorf("%w：metric 必须显式指定，可用值见 /api/v1/history/metrics", ErrHistoryMetricUnknown)
	}
	if _, ok := historyMetricDefinition(metric); !ok {
		return HistoryRequest{}, fmt.Errorf("%w：%q", ErrHistoryMetricUnknown, metric)
	}
	granularityValue := strings.TrimSpace(granularity)
	if granularityValue == "" {
		granularityValue = string(HistoryGranularityHour)
	}
	parsed := HistoryGranularity(granularityValue)
	if !parsed.Valid() {
		return HistoryRequest{}, fmt.Errorf("%w：%q，仅支持 minute、hour 或 day", ErrHistoryGranularityInvalid, granularityValue)
	}
	fromValue, fromDefault, err := parseHistoryTime(from, "from", now)
	if err != nil {
		return HistoryRequest{}, err
	}
	toValue, toDefault, err := parseHistoryTime(to, "to", now)
	if err != nil {
		return HistoryRequest{}, err
	}
	defaulted := fromDefault || toDefault
	switch {
	case fromDefault && toDefault:
		fromValue = toValue.Add(-defaultHistoryWindow(parsed))
	case fromDefault:
		fromValue = toValue.Add(-defaultHistoryWindow(parsed))
	}
	if toValue.Before(fromValue) {
		return HistoryRequest{}, fmt.Errorf("%w：from (%s) 晚于 to (%s)", ErrHistoryRangeInvalid, fromValue.Format(time.RFC3339), toValue.Format(time.RFC3339))
	}
	if fromValue.Before(time.Unix(0, 0).UTC().AddDate(20, 0, 0)) && fromValue.Year() < 1970 {
		return HistoryRequest{}, fmt.Errorf("%w：from 早于 1970 年", ErrHistoryRangeInvalid)
	}
	return HistoryRequest{Metric: metric, Granularity: parsed, From: fromValue.UTC(), To: toValue.UTC(), Defaulted: defaulted}, nil
}

// parseHistoryTime 解析 RFC3339 时间；空值回退到 now，并标记为默认值。
func parseHistoryTime(value, field string, now time.Time) (time.Time, bool, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return now, true, nil
	}
	parsed, err := time.Parse(time.RFC3339, trimmed)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("%w：%s 必须是 RFC3339 时间（例如 2026-12-01T00:00:00Z），收到 %q", ErrHistoryRangeInvalid, field, trimmed)
	}
	return parsed.UTC(), false, nil
}

// defaultHistoryWindow 返回缺省窗口长度：分钟/小时看最近 24 小时，天级看最近 30 天。
func defaultHistoryWindow(granularity HistoryGranularity) time.Duration {
	if granularity == HistoryGranularityDay {
		return 30 * 24 * time.Hour
	}
	return 24 * time.Hour
}

// =============================================================================
// 基线比较
// =============================================================================

// HistoryComparisonState 是比较结论的可用性状态。
type HistoryComparisonState string

const (
	HistoryComparisonSufficient   HistoryComparisonState = "sufficient"
	HistoryComparisonInsufficient HistoryComparisonState = "insufficient-samples"
	HistoryComparisonNotCollected HistoryComparisonState = "not-collected"
	HistoryComparisonZeroBaseline HistoryComparisonState = "zero-baseline"
)

// HistoryComparisonWindow 描述比较窗口的范围与可用样本。
type HistoryComparisonWindow struct {
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
	Points   int       `json:"points"`
	Samples  int       `json:"samples"`
	Gaps     int       `json:"gaps"`
	Mean     *float64  `json:"mean,omitempty"`
	Min      *float64  `json:"min,omitempty"`
	Max      *float64  `json:"max,omitempty"`
	Coverage *float64  `json:"coverage,omitempty"`
}

// HistoryChange 是变化率；Percent 为空表示基线无法计算百分比（例如均值为 0）。
type HistoryChange struct {
	Absolute  float64  `json:"absolute"`
	Percent   *float64 `json:"percent,omitempty"`
	Direction string   `json:"direction"`
}

// HistoryComparisonEntry 是单个基线比较。
type HistoryComparisonEntry struct {
	Kind     string                  `json:"kind"`
	Label    string                  `json:"label"`
	State    HistoryComparisonState  `json:"state"`
	Reason   string                  `json:"reason,omitempty"`
	Current  HistoryComparisonWindow `json:"current"`
	Baseline HistoryComparisonWindow `json:"baseline"`
	Change   *HistoryChange          `json:"change,omitempty"`
}

// HistoryComparison 汇总三类基线比较：前序等长窗口、环比、同比。
type HistoryComparison struct {
	Granularity    HistoryGranularity       `json:"granularity"`
	MinimumSamples int                      `json:"minimumSamples"`
	Comparisons    []HistoryComparisonEntry `json:"comparisons"`
	Note           string                   `json:"note"`
}

// compareWindow 计算两个窗口的均值变化率。
// 样本不足或覆盖不足时返回 insufficient-samples，绝不在样本不足的情况下给出确定变化率。
func compareWindow(kind, label string, current, baseline HistoryComparisonWindow, minimum int) HistoryComparisonEntry {
	entry := HistoryComparisonEntry{Kind: kind, Label: label, Current: current, Baseline: baseline}
	switch {
	case current.Points == 0 || baseline.Points == 0:
		entry.State = HistoryComparisonNotCollected
		entry.Reason = fmt.Sprintf("对比窗口没有可用样本（当前 %d 个时间桶 / 基线 %d 个时间桶）", current.Points, baseline.Points)
		return entry
	case current.Samples < minimum || baseline.Samples < minimum:
		entry.State = HistoryComparisonInsufficient
		entry.Reason = fmt.Sprintf("样本不足：需要至少 %d 个原始样本，当前窗口 %d、对比窗口 %d", minimum, current.Samples, baseline.Samples)
		return entry
	case belowCoverage(current) || belowCoverage(baseline):
		entry.State = HistoryComparisonInsufficient
		entry.Reason = fmt.Sprintf("样本不足：窗口覆盖率低于 %.0f%%，缺口过大时不能给出确定变化率", HistoryComparisonMinimumCoverage*100)
		return entry
	case current.Mean == nil || baseline.Mean == nil:
		entry.State = HistoryComparisonInsufficient
		entry.Reason = "样本不足：窗口均值不可用"
		return entry
	}
	change := HistoryChange{Absolute: roundTo(*current.Mean-*baseline.Mean, 4)}
	switch {
	case *baseline.Mean == 0:
		change.Direction = "flat"
		entry.Change = &change
		entry.State = HistoryComparisonZeroBaseline
		entry.Reason = "对比窗口均值为 0，无法计算变化率百分比"
		return entry
	default:
		percent := roundTo((*current.Mean-*baseline.Mean)/math.Abs(*baseline.Mean)*100, 2)
		change.Percent = floatPtr(percent)
		switch {
		case percent > .01:
			change.Direction = "up"
		case percent < -.01:
			change.Direction = "down"
		default:
			change.Direction = "flat"
		}
	}
	entry.Change = &change
	entry.State = HistoryComparisonSufficient
	return entry
}

// belowCoverage 判断窗口覆盖率是否低于可判定阈值。
func belowCoverage(window HistoryComparisonWindow) bool {
	return window.Coverage != nil && *window.Coverage < HistoryComparisonMinimumCoverage
}

// windowStats 汇总一组数据点在给定窗口内的统计量。
// coverage = 实际样本数 / (窗口应有时长桶数 × 每桶期望样本数)，
// 因此“窗口只有零星几个桶有数据”也会被识别为覆盖不足。
func windowStats(points []HistoryPoint, from, to time.Time, granularity HistoryGranularity) HistoryComparisonWindow {
	window := HistoryComparisonWindow{From: from.UTC(), To: to.UTC()}
	sum := 0.0
	samples := 0
	hasValue := false
	minimum, maximum := 0.0, 0.0
	for _, point := range points {
		if point.Timestamp.Before(from) || !point.Timestamp.Before(to) {
			continue
		}
		if !point.HasValue() {
			window.Gaps++
			continue
		}
		weight := point.Samples
		if weight <= 0 {
			weight = 1
		}
		window.Points++
		window.Samples += point.Samples
		sum += *point.Value * float64(weight)
		samples += weight
		low, high := historyPointBound(point, true), historyPointBound(point, false)
		if !hasValue {
			minimum, maximum = low, high
			hasValue = true
		} else {
			minimum = math.Min(minimum, low)
			maximum = math.Max(maximum, high)
		}
	}
	if hasValue && samples > 0 {
		window.Mean = floatPtr(roundTo(sum/float64(samples), 4))
		window.Min = floatPtr(roundTo(minimum, 4))
		window.Max = floatPtr(roundTo(maximum, 4))
	}
	bucket := granularity.BucketSize()
	if bucket > 0 {
		buckets := int(to.Sub(from) / bucket)
		if expected := buckets * expectedSamples(granularity); expected > 0 {
			window.Coverage = floatPtr(roundTo(math.Min(1, float64(window.Samples)/float64(expected)), 4))
		}
	}
	return window
}

// =============================================================================
// 采样与记录协程
// =============================================================================

// HistorySample 是一次可用于长期历史的原始采样。
type HistorySample struct {
	At     time.Time
	Tick   int64
	Source HistoryTimestampSource
	Origin EvidenceOrigin
	Values map[string]float64
}

// HistorySampler 是记录协程依赖的最小读取接口，便于测试用假实现替换 State。
type HistorySampler interface {
	HistorySample() (HistorySample, bool)
}

// State.HistorySample 从最近一次快照读取长期历史样本。
// 它只做一次只读快照访问，不推进生成器、不写入快照，因此不会影响
// 2 秒一次的 SSE 推进频率，也不会让历史写盘阻塞 SSE。
func (s *State) HistorySample() (HistorySample, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return historySampleFromSnapshot(s.snapshot)
}

func historySampleFromSnapshot(snapshot Snapshot) (HistorySample, bool) {
	at := snapshot.Timestamp
	if at.IsZero() {
		return HistorySample{}, false
	}
	last := func(series []float64) (float64, bool) {
		if len(series) == 0 {
			return 0, false
		}
		return series[len(series)-1], true
	}
	values := make(map[string]float64, 4)
	if value, ok := last(snapshot.ThroughputSeries); ok {
		values["throughput"] = value
	}
	if value, ok := last(snapshot.LatencySeries); ok {
		values["latency"] = value
	}
	if value, ok := last(snapshot.StorageSeries); ok {
		values["storage"] = value
	}
	if value, ok := last(snapshot.JobsSeries); ok {
		values["jobs"] = value
	}
	if len(values) == 0 {
		return HistorySample{}, false
	}
	// 这些序列由 monitor-generator 计算，即使关闭生成器也只是停止重新施加服务故障，
	// 数值仍来自模拟公式，因此来源固定为 simulation，不伪装成 runtime 采集。
	return HistorySample{
		At:     at.UTC(),
		Tick:   at.UnixMilli() / int64(HistoryRawInterval/time.Millisecond),
		Source: HistoryTimestampGenerator,
		Origin: OriginSimulation,
		Values: values,
	}, true
}

// RunHistoryRecorder 是历史落盘协程：按 interval 从 sampler 取采样并写入 store，
// 检测采集中断并把缺口登记为缺口记录。ctx 取消时立即 Flush，避免丢最后一批数据。
func RunHistoryRecorder(ctx context.Context, sampler HistorySampler, store *HistoryStore, interval time.Duration) {
	if store == nil || sampler == nil {
		return
	}
	if interval <= 0 {
		interval = HistoryRecorderInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var last time.Time
	for {
		select {
		case <-ctx.Done():
			_ = store.Flush()
			return
		case <-ticker.C:
			sample, ok := sampler.HistorySample()
			if !ok {
				continue
			}
			if !last.IsZero() && sample.At.Sub(last) > 3*interval {
				store.RecordGap(HistoryGapNotice{
					From:   last.Add(interval),
					To:     sample.At,
					Reason: fmt.Sprintf("采集中断：两次样本间隔 %s，超过 3 个采样周期", sample.At.Sub(last).Round(time.Second)),
				})
			}
			_ = store.RecordSample(sample)
			last = sample.At
			_ = store.FlushIfDue(sample.At)
		}
	}
}

// HistoryGapNotice 是一条待登记的缺口事件。
type HistoryGapNotice struct {
	From   time.Time
	To     time.Time
	Reason string
}

// =============================================================================
// 跨组件关联链（字段匹配，不是分布式 Trace）
// =============================================================================

const (
	// TraceStateFieldMatch 是唯一会出现在载荷里的 traceState：
	// 控制面没有接入分布式追踪，节点之间只是字段相等，不代表因果传播。
	TraceStateFieldMatch = "field-match"
	// TraceStateLabel 是前端必须显著展示的标签。
	TraceStateLabel = "字段匹配关联 · 非分布式 Trace"
	// traceStateExplanation 说明关联语义，避免被误读成真实 Trace。
	traceStateExplanation = "本控制面没有接入分布式追踪，不产生 traceId，也不提供 span 与父子关系。" +
		"关联链中的节点按 runId / queryId / snapshotId / assetId / pipelineId 字段相等匹配，" +
		"时间顺序来自节点自身的记录时间，只表示“同一批标识被多个系统记录过”，不代表同一次请求的因果传播路径。"
)

// CorrelationNodeKind 是关联链节点类型。
type CorrelationNodeKind string

const (
	CorrelationNodeRun           CorrelationNodeKind = "run"
	CorrelationNodeQuery         CorrelationNodeKind = "query"
	CorrelationNodeLineageEdge   CorrelationNodeKind = "lineage-edge"
	CorrelationNodeAssetSnapshot CorrelationNodeKind = "asset-snapshot"
	CorrelationNodePipeline      CorrelationNodeKind = "pipeline"
)

// CorrelationNode 是关联链上的一个节点。
type CorrelationNode struct {
	ID         string              `json:"id"`
	Kind       CorrelationNodeKind `json:"kind"`
	At         *time.Time          `json:"at,omitempty"`
	Title      string              `json:"title"`
	Detail     string              `json:"detail"`
	MatchField string              `json:"matchField"`
	RunID      string              `json:"runId,omitempty"`
	QueryID    string              `json:"queryId,omitempty"`
	SnapshotID string              `json:"snapshotId,omitempty"`
	PipelineID string              `json:"pipelineId,omitempty"`
	AssetID    string              `json:"assetId,omitempty"`
	State      string              `json:"state,omitempty"`
	Evidence   EvidenceMeta        `json:"evidence"`
}

// CorrelationLink 描述两个节点之间的字段匹配关系。
type CorrelationLink struct {
	From       string `json:"from"`
	To         string `json:"to"`
	MatchField string `json:"matchField"`
	Detail     string `json:"detail"`
}

// CorrelationIdentifier 记录一个请求标识的解析结果。
type CorrelationIdentifier struct {
	Kind     string `json:"kind"`
	Value    string `json:"value"`
	Resolved bool   `json:"resolved"`
	Matches  int    `json:"matches"`
	Note     string `json:"note,omitempty"`
}

// CorrelationCoverage 汇总各来源命中的节点数量。
type CorrelationCoverage struct {
	Runs           int `json:"runs"`
	Queries        int `json:"queries"`
	LineageEdges   int `json:"lineageEdges"`
	AssetSnapshots int `json:"assetSnapshots"`
	Pipelines      int `json:"pipelines"`
}

// CorrelationChain 是 GET /api/v1/history/correlation 的返回对象。
// traceState 恒为 field-match，distributedTrace 恒为 false；载荷中不存在 traceId 字段。
type CorrelationChain struct {
	Query            CorrelationQuery        `json:"query"`
	TraceState       string                  `json:"traceState"`
	TraceStateLabel  string                  `json:"traceStateLabel"`
	TraceExplanation string                  `json:"traceExplanation"`
	DistributedTrace bool                    `json:"distributedTrace"`
	Identifiers      []CorrelationIdentifier `json:"identifiers"`
	Nodes            []CorrelationNode       `json:"nodes"`
	Links            []CorrelationLink       `json:"links"`
	Coverage         CorrelationCoverage     `json:"coverage"`
	Truncated        bool                    `json:"truncated"`
	TruncatedReason  string                  `json:"truncatedReason,omitempty"`
	Missing          []string                `json:"missing"`
	Evidence         EvidenceMeta            `json:"evidence"`
}

// CorrelationQuery 是关联链的请求标识集合；至少需要一个。
type CorrelationQuery struct {
	RunID      string `json:"runId,omitempty"`
	QueryID    string `json:"queryId,omitempty"`
	SnapshotID string `json:"snapshotId,omitempty"`
	AssetID    string `json:"assetId,omitempty"`
	PipelineID string `json:"pipelineId,omitempty"`
}

// Identifiers 按固定顺序返回已设置的标识。
func (q CorrelationQuery) Identifiers() []CorrelationIdentifier {
	out := make([]CorrelationIdentifier, 0, 5)
	appendIf := func(kind, value string) {
		if strings.TrimSpace(value) == "" {
			return
		}
		out = append(out, CorrelationIdentifier{Kind: kind, Value: strings.TrimSpace(value)})
	}
	appendIf("runId", q.RunID)
	appendIf("queryId", q.QueryID)
	appendIf("snapshotId", q.SnapshotID)
	appendIf("assetId", q.AssetID)
	appendIf("pipelineId", q.PipelineID)
	return out
}

// ParseCorrelationQuery 校验关联链请求：至少一个标识，单个标识不超过 200 字符，
// 且不能包含控制字符（避免把任意文本塞进关联链）。
func ParseCorrelationQuery(runID, queryID, snapshotID, assetID, pipelineID string) (CorrelationQuery, error) {
	query := CorrelationQuery{
		RunID:      strings.TrimSpace(runID),
		QueryID:    strings.TrimSpace(queryID),
		SnapshotID: strings.TrimSpace(snapshotID),
		AssetID:    strings.TrimSpace(assetID),
		PipelineID: strings.TrimSpace(pipelineID),
	}
	identifiers := query.Identifiers()
	if len(identifiers) == 0 {
		return CorrelationQuery{}, errors.New("关联链查询至少需要一个标识：runId、queryId、snapshotId、assetId 或 pipelineId")
	}
	for _, identifier := range identifiers {
		if len([]rune(identifier.Value)) > 200 {
			return CorrelationQuery{}, fmt.Errorf("%s 过长：最多 200 个字符", identifier.Kind)
		}
		if strings.ContainsFunc(identifier.Value, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
			return CorrelationQuery{}, fmt.Errorf("%s 不能包含控制字符", identifier.Kind)
		}
	}
	return query, nil
}

// correlationEvidence 描述关联链的证据口径。
func correlationEvidence(window string) EvidenceMeta {
	return ConfigurationEvidence(
		"control/history.go 关联链构建器",
		window,
		WithRetention("取决于各来源自身的保留范围：运行历史与查询历史为演示数据，资产快照为当前快照"),
	)
}

// CorrelationChain 按字段匹配构建跨组件关联链。
// 数据来源：步骤 07 运行历史、步骤 09 查询历史、步骤 05 血缘 producerId、资产当前快照。
func (s *State) CorrelationChain(query CorrelationQuery) (Record[CorrelationChain], error) {
	if len(query.Identifiers()) == 0 {
		return Record[CorrelationChain]{}, errors.New("关联链查询至少需要一个标识")
	}
	s.mu.RLock()
	chain := s.buildCorrelationChainLocked(query)
	s.mu.RUnlock()
	if len(chain.Nodes) == 0 {
		record, err := NewMissingRecord[CorrelationChain](
			DataStateNotConnected,
			correlationEmptyReason(query),
			correlationEvidence("关联链查找 · 未命中任何来源"),
		)
		if err != nil {
			return Record[CorrelationChain]{}, err
		}
		return record, nil
	}
	return NewRecord(&chain, chain.Evidence), nil
}

func correlationEmptyReason(query CorrelationQuery) string {
	parts := make([]string, 0, 5)
	for _, identifier := range query.Identifiers() {
		parts = append(parts, fmt.Sprintf("%s=%q", identifier.Kind, identifier.Value))
	}
	return fmt.Sprintf("当前运行历史、查询历史、血缘与资产目录中都没有匹配 %s 的记录，无法构建关联链", strings.Join(parts, " / "))
}

// buildCorrelationChainLocked 在持有读锁时汇总四类来源。
func (s *State) buildCorrelationChainLocked(query CorrelationQuery) CorrelationChain {
	const maxNodes = 40
	builder := &correlationBuilder{
		query: query,
		state: s,
		nodes: make([]CorrelationNode, 0, 8),
		seen:  map[string]struct{}{},
		links: make([]CorrelationLink, 0, 8),
	}
	builder.collectRuns()
	builder.collectQueries()
	builder.collectLineage()
	builder.collectAssetsAndPipelines()
	builder.finishIdentifiers()
	sort.SliceStable(builder.nodes, func(i, j int) bool {
		left, right := builder.nodes[i], builder.nodes[j]
		switch {
		case left.At == nil && right.At == nil:
			return left.ID < right.ID
		case left.At == nil:
			return false
		case right.At == nil:
			return true
		case left.At.Equal(*right.At):
			return left.ID < right.ID
		default:
			return left.At.Before(*right.At)
		}
	})
	truncated := false
	reason := ""
	if len(builder.nodes) > maxNodes {
		truncated = true
		reason = fmt.Sprintf("关联节点超过 %d 个，已按时间保留最近的 %d 个；请补充更精确的标识缩小范围", maxNodes, maxNodes)
		builder.nodes = builder.nodes[len(builder.nodes)-maxNodes:]
	}
	builder.buildLinks()
	chain := CorrelationChain{
		Query:            query,
		TraceState:       TraceStateFieldMatch,
		TraceStateLabel:  TraceStateLabel,
		TraceExplanation: traceStateExplanation,
		DistributedTrace: false,
		Identifiers:      builder.identifiers,
		Nodes:            builder.nodes,
		Links:            builder.links,
		Coverage:         builder.coverage,
		Truncated:        truncated,
		TruncatedReason:  reason,
		Missing:          builder.missing,
		Evidence: correlationEvidence(fmt.Sprintf(
			"字段匹配关联 · 节点 %d 个 · 运行 %d · 查询 %d · 血缘 %d · 资产快照 %d · 链路 %d",
			len(builder.nodes), builder.coverage.Runs, builder.coverage.Queries,
			builder.coverage.LineageEdges, builder.coverage.AssetSnapshots, builder.coverage.Pipelines,
		)),
	}
	return chain
}

// correlationBuilder 在单次请求内累积节点、标识解析结果与覆盖度。
type correlationBuilder struct {
	query              CorrelationQuery
	state              *State
	nodes              []CorrelationNode
	seen               map[string]struct{}
	links              []CorrelationLink
	identifiers        []CorrelationIdentifier
	coverage           CorrelationCoverage
	missing            []string
	runMatches         int
	queryMatches       int
	lineageMatches     int
	assetMatches       int
	pipelineMatches    int
	matchedAssetIDs    []string
	matchedPipelineIDs []string
}

func (b *correlationBuilder) addNode(node CorrelationNode) {
	if node.ID == "" {
		return
	}
	if _, exists := b.seen[node.ID]; exists {
		return
	}
	b.seen[node.ID] = struct{}{}
	b.nodes = append(b.nodes, node)
}

func (b *correlationBuilder) addMissing(source string) {
	for _, existing := range b.missing {
		if existing == source {
			return
		}
	}
	b.missing = append(b.missing, source)
}

// collectRuns 收集运行历史节点：runId 精确匹配、pipelineId 关联、assetId 输出关联、
// snapshotId 输入/输出关联。
func (b *correlationBuilder) collectRuns() {
	state := b.state
	if state.runs == nil {
		b.addMissing("运行历史（步骤 07）尚未接入")
		return
	}
	const perSourceCap = 8
	perSource := map[string]int{}
	pipelineIDs := make([]string, 0, len(state.runs))
	for pipelineID := range state.runs {
		pipelineIDs = append(pipelineIDs, pipelineID)
	}
	sort.Strings(pipelineIDs)
	for _, pipelineID := range pipelineIDs {
		history := state.runs[pipelineID]
		runs := append([]PipelineRun(nil), history.Runs...)
		sort.SliceStable(runs, func(i, j int) bool {
			left, right := runs[i], runs[j]
			switch {
			case left.StartedAt == nil:
				return false
			case right.StartedAt == nil:
				return true
			default:
				return left.StartedAt.After(*right.StartedAt)
			}
		})
		for _, run := range runs {
			matchField := ""
			switch {
			case b.query.RunID != "" && run.RunID == b.query.RunID:
				matchField = "runId"
			case b.query.PipelineID != "" && pipelineID == b.query.PipelineID:
				matchField = "pipelineId"
			case b.query.AssetID != "" && history.OutputAssetID == b.query.AssetID:
				matchField = "run.outputAssetId"
			case b.query.SnapshotID != "" && (run.OutputSnapshot == b.query.SnapshotID || run.InputSnapshot == b.query.SnapshotID):
				matchField = "snapshotId"
			default:
				continue
			}
			b.runMatches++
			if perSource[matchField] >= perSourceCap {
				continue
			}
			perSource[matchField]++
			at := run.StartedAt
			if at == nil {
				at = run.QueuedAt
			}
			b.addNode(CorrelationNode{
				ID:         "run:" + run.RunID,
				Kind:       CorrelationNodeRun,
				At:         at,
				Title:      fmt.Sprintf("%s · 运行 %s", history.PipelineName, run.RunID),
				Detail:     fmt.Sprintf("触发 %s · 状态 %s · 输出快照 %s", run.Trigger, run.Status, run.OutputSnapshot),
				MatchField: matchField,
				RunID:      run.RunID,
				PipelineID: pipelineID,
				AssetID:    history.OutputAssetID,
				SnapshotID: run.OutputSnapshot,
				State:      string(run.Status),
				Evidence:   run.Evidence,
			})
			if history.OutputAssetID != "" {
				b.matchedAssetIDs = append(b.matchedAssetIDs, history.OutputAssetID)
			}
			b.matchedPipelineIDs = append(b.matchedPipelineIDs, pipelineID)
		}
	}
	b.coverage.Runs = b.runMatches
}

// collectQueries 收集查询历史节点：queryId 精确匹配、assetId 命中扫描表。
func (b *correlationBuilder) collectQueries() {
	state := b.state
	if state.queries == nil {
		b.addMissing("查询历史（步骤 09）尚未接入")
		return
	}
	asset := b.assetByID(b.query.AssetID)
	const perSourceCap = 8
	perSource := 0
	for _, run := range state.queries.runs {
		matchField := ""
		switch {
		case b.query.QueryID != "" && run.QueryID == b.query.QueryID:
			matchField = "queryId"
		case asset != nil && queryScansAsset(run, *asset):
			matchField = "query.scannedTables"
		default:
			continue
		}
		b.queryMatches++
		if perSource >= perSourceCap {
			continue
		}
		perSource++
		b.addNode(CorrelationNode{
			ID:         "query:" + run.QueryID,
			Kind:       CorrelationNodeQuery,
			At:         run.StartedAt,
			Title:      fmt.Sprintf("查询 %s · %s", run.QueryID, describeQueryStatusShort(run.Status)),
			Detail:     fmt.Sprintf("提交者 %s · 耗时 %d ms · 扫描 %s", run.SubmittedBy, run.DurationMs, strings.Join(run.ScannedTables, "、")),
			MatchField: matchField,
			QueryID:    run.QueryID,
			State:      string(run.Status),
			Evidence:   run.Evidence,
		})
		for _, table := range run.ScannedTables {
			if id := b.assetIDForTableName(table); id != "" {
				b.matchedAssetIDs = append(b.matchedAssetIDs, id)
			}
		}
	}
	b.coverage.Queries = b.queryMatches
}

// collectLineage 收集血缘 producerId 命中的边：runId / queryId / pipelineId 任一相等，
// 或者边指向的资产正是本次查询的资产。
func (b *correlationBuilder) collectLineage() {
	state := b.state
	if state.lineage == nil {
		b.addMissing("字段血缘（步骤 05）尚未接入")
		return
	}
	asset := b.assetByID(b.query.AssetID)
	const perSourceCap = 12
	perSource := 0
	consider := func(edge LineageEdge) {
		matchField := ""
		switch {
		case b.query.RunID != "" && edge.ProducerID == b.query.RunID:
			matchField = "producerId=runId"
		case b.query.QueryID != "" && edge.ProducerID == b.query.QueryID:
			matchField = "producerId=queryId"
		case b.query.PipelineID != "" && edge.ProducerID == b.query.PipelineID:
			matchField = "producerId=pipelineId"
		case asset != nil && b.edgeTouchesAsset(edge, *asset):
			matchField = "lineageEdge.assetId"
		default:
			return
		}
		b.lineageMatches++
		if perSource >= perSourceCap {
			return
		}
		perSource++
		from := state.lineage.nodes[edge.FromNodeID]
		to := state.lineage.nodes[edge.ToNodeID]
		fromName, toName := from.Name, to.Name
		if fromName == "" {
			fromName = edge.FromNodeID
		}
		if toName == "" {
			toName = edge.ToNodeID
		}
		at := edge.LastSeenAt
		if at == nil {
			at = edge.FirstSeenAt
		}
		b.addNode(CorrelationNode{
			ID:         "lineage:" + edge.FromNodeID + "->" + edge.ToNodeID,
			Kind:       CorrelationNodeLineageEdge,
			At:         at,
			Title:      fmt.Sprintf("血缘 %s → %s", fromName, toName),
			Detail:     fmt.Sprintf("producerId=%s · 产生方式 %s", edge.ProducerID, edge.ProducedBy),
			MatchField: matchField,
			AssetID:    firstNonEmpty(to.AssetID, from.AssetID),
			SnapshotID: "",
			State:      string(edge.ProducedBy),
			Evidence:   edge.Evidence,
		})
		if to.AssetID != "" {
			b.matchedAssetIDs = append(b.matchedAssetIDs, to.AssetID)
		}
		if from.AssetID != "" {
			b.matchedAssetIDs = append(b.matchedAssetIDs, from.AssetID)
		}
	}
	for _, edge := range state.lineage.tableEdges {
		consider(edge)
	}
	for _, edge := range state.lineage.columnEdges {
		consider(edge)
	}
	b.coverage.LineageEdges = b.lineageMatches
}

// collectAssetsAndPipelines 收集资产当前快照与链路节点。
func (b *correlationBuilder) collectAssetsAndPipelines() {
	state := b.state
	snapshot := state.snapshot
	assetIDs := append([]string(nil), b.matchedAssetIDs...)
	if b.query.AssetID != "" {
		assetIDs = append(assetIDs, b.query.AssetID)
	}
	seenAsset := map[string]struct{}{}
	for _, assetID := range assetIDs {
		if assetID == "" {
			continue
		}
		if _, exists := seenAsset[assetID]; exists {
			continue
		}
		seenAsset[assetID] = struct{}{}
		for _, asset := range snapshot.Assets {
			if asset.ID != assetID {
				continue
			}
			b.assetMatches++
			if b.query.SnapshotID != "" && asset.CurrentSnapshotID != b.query.SnapshotID && b.query.AssetID == "" {
				continue
			}
			b.addNode(CorrelationNode{
				ID:         "asset:" + asset.ID,
				Kind:       CorrelationNodeAssetSnapshot,
				At:         asset.SnapshotCommittedAt,
				Title:      fmt.Sprintf("%s · 当前快照 %s", asset.Name, asset.CurrentSnapshotID),
				Detail:     fmt.Sprintf("%s · 快照数 %d · 新鲜度 %s", asset.Namespace, asset.Snapshots, asset.Freshness),
				MatchField: "assetId",
				AssetID:    asset.ID,
				SnapshotID: asset.CurrentSnapshotID,
				State:      asset.MaintenanceStatus,
				Evidence:   asset.Evidence,
			})
		}
	}
	b.coverage.AssetSnapshots = b.assetMatches

	pipelineIDs := append([]string(nil), b.matchedPipelineIDs...)
	if b.query.PipelineID != "" {
		pipelineIDs = append(pipelineIDs, b.query.PipelineID)
	}
	seenPipeline := map[string]struct{}{}
	for _, pipelineID := range pipelineIDs {
		if pipelineID == "" {
			continue
		}
		if _, exists := seenPipeline[pipelineID]; exists {
			continue
		}
		seenPipeline[pipelineID] = struct{}{}
		for _, pipeline := range snapshot.Pipelines {
			if pipeline.ID != pipelineID {
				continue
			}
			b.pipelineMatches++
			updated := pipeline.UpdatedAt
			b.addNode(CorrelationNode{
				ID:         "pipeline:" + pipeline.ID,
				Kind:       CorrelationNodePipeline,
				At:         &updated,
				Title:      fmt.Sprintf("%s · 链路", pipeline.Name),
				Detail:     fmt.Sprintf("%s → %s · 状态 %s", pipeline.Source, pipeline.Target, pipeline.Status),
				MatchField: "pipelineId",
				PipelineID: pipeline.ID,
				State:      pipeline.Status,
				Evidence:   RuntimeEvidence(updated, "控制面当前快照", "当前 2 秒快照中的链路状态"),
			})
		}
	}
	b.coverage.Pipelines = b.pipelineMatches
}

// finishIdentifiers 汇总每个请求标识的解析结果。
func (b *correlationBuilder) finishIdentifiers() {
	counts := map[string]int{
		"runId":      b.runMatches,
		"queryId":    b.queryMatches,
		"pipelineId": b.pipelineMatches,
	}
	for _, identifier := range b.query.Identifiers() {
		count := counts[identifier.Kind]
		if identifier.Kind == "assetId" {
			count = b.assetMatches
		}
		if identifier.Kind == "snapshotId" {
			count = b.snapshotMatches(identifier.Value)
		}
		identifier.Matches = count
		identifier.Resolved = count > 0
		if !identifier.Resolved {
			identifier.Note = b.unresolvedNote(identifier.Kind)
			b.addMissing(fmt.Sprintf("%s=%s 未命中", identifier.Kind, identifier.Value))
		}
		b.identifiers = append(b.identifiers, identifier)
	}
}

func (b *correlationBuilder) snapshotMatches(snapshotID string) int {
	if snapshotID == "" {
		return 0
	}
	count := 0
	for _, node := range b.nodes {
		if node.SnapshotID == snapshotID {
			count++
		}
	}
	return count
}

func (b *correlationBuilder) unresolvedNote(kind string) string {
	switch kind {
	case "runId":
		return "运行历史中没有该 runId；可能是演示数据之外的运行，或尚未采集"
	case "queryId":
		return "查询历史中没有该 queryId；查询域只覆盖演示查询集"
	case "snapshotId":
		return "资产当前快照、运行输入/输出快照都没有该 snapshotId"
	case "assetId":
		return "资产目录中没有该 assetId"
	case "pipelineId":
		return "当前快照与运行历史中都没有该 pipelineId"
	default:
		return "未命中"
	}
}

// buildLinks 依据节点之间相等的字段补出关联连线（全部是字段匹配）。
func (b *correlationBuilder) buildLinks() {
	seen := map[string]struct{}{}
	add := func(from, to, field, detail string) {
		if from == "" || to == "" || from == to {
			return
		}
		key := from + "|" + to + "|" + field
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		b.links = append(b.links, CorrelationLink{From: from, To: to, MatchField: field, Detail: detail})
	}
	for _, node := range b.nodes {
		switch node.Kind {
		case CorrelationNodeRun:
			add(node.ID, "pipeline:"+node.PipelineID, "pipelineId", "运行所属链路")
			add(node.ID, "asset:"+node.AssetID, "run.outputAssetId", "运行输出资产")
		case CorrelationNodeQuery:
			for _, other := range b.nodes {
				if other.Kind == CorrelationNodeLineageEdge && strings.HasPrefix(other.MatchField, "producerId") {
					add(node.ID, other.ID, "producerId", "查询 ID 与血缘 producerId 相等")
				}
				if other.Kind == CorrelationNodeAssetSnapshot {
					add(node.ID, other.ID, "query.scannedTables", "查询扫描的资产")
				}
			}
		case CorrelationNodeLineageEdge:
			add(node.ID, "asset:"+node.AssetID, "lineageEdge.assetId", "血缘边指向的资产")
		}
	}
	if len(b.links) > 60 {
		b.links = b.links[:60]
	}
}

func (b *correlationBuilder) assetByID(assetID string) *Asset {
	if strings.TrimSpace(assetID) == "" {
		return nil
	}
	for index := range b.state.snapshot.Assets {
		if b.state.snapshot.Assets[index].ID == assetID {
			return &b.state.snapshot.Assets[index]
		}
	}
	return nil
}

func (b *correlationBuilder) assetIDForTableName(table string) string {
	if table == "" {
		return ""
	}
	for _, asset := range b.state.snapshot.Assets {
		if table == asset.Name || strings.HasSuffix(table, "."+asset.Name) || table == asset.Namespace+"."+asset.Name {
			return asset.ID
		}
	}
	return ""
}

func (b *correlationBuilder) edgeTouchesAsset(edge LineageEdge, asset Asset) bool {
	if b.state.lineage == nil {
		return false
	}
	for _, nodeID := range []string{edge.FromNodeID, edge.ToNodeID} {
		node, ok := b.state.lineage.nodes[nodeID]
		if !ok {
			continue
		}
		if node.AssetID == asset.ID {
			return true
		}
	}
	return false
}

// queryScansAsset 判断一条查询是否扫描了该资产（表名后缀匹配命名空间+表名）。
func queryScansAsset(run QueryRun, asset Asset) bool {
	for _, table := range run.ScannedTables {
		if table == asset.Name || table == asset.Namespace+"."+asset.Name || strings.HasSuffix(table, "."+asset.Name) {
			return true
		}
	}
	return false
}

func describeQueryStatusShort(status QueryStatus) string {
	switch status {
	case QueryStatusSucceeded:
		return "成功"
	case QueryStatusFailed:
		return "失败"
	case QueryStatusRunning:
		return "运行中"
	case QueryStatusQueued:
		return "排队中"
	case QueryStatusCancelled:
		return "已取消"
	case QueryStatusTimedOut:
		return "已超时"
	default:
		return string(status)
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// roundTo 把浮点数保留到指定小数位，避免 JSON 里出现浮点噪声。
func roundTo(value float64, digits int) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0
	}
	factor := math.Pow(10, float64(digits))
	return math.Round(value*factor) / factor
}
