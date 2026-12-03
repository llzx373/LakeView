package control

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// 集群容量口径：配置、观测、已用和模拟必须分开表达，不能用一个固定展示值冒充全部。
//
// deploy/start.sh 中真实声明的容器内存上限（MiB）如下，capacity_test.go 会读取该脚本
// 校验这组镜像值，避免配置漂移：
//
//	rustfs           4 × 512 MiB  = 2048 MiB
//	iceberg-rest     1 × 640 MiB  =  640 MiB
//	flink-jobmanager 1 × 1000 MiB = 1000 MiB
//	flink-taskmanager 2 × 2300 MiB = 4600 MiB
//	starrocks-fe     1 × 1280 MiB = 1280 MiB
//	starrocks-be     3 × 900 MiB  = 2700 MiB
//	lakeview-console 1 × 256 MiB  =  256 MiB
//	合计 13 个容器 · 12524 MiB
const (
	// DeclaredConfigSource 是配置容量字段唯一的证据来源。
	DeclaredConfigSource = "deploy/start.sh"
	// DeclaredContainerMemoryMiB 是 deploy/start.sh 声明的全部容器内存上限合计。
	DeclaredContainerMemoryMiB = 12524
	// DeclaredContainerCount 是 deploy/start.sh 声明的容器数量合计。
	DeclaredContainerCount = 13
)

// declaredServiceMemoryMiB 把服务 ID 映射到 deploy/start.sh 中该服务的声明内存合计。
// 只用于把模拟利用率换算成可读的模拟容量，不是独立事实来源。
var declaredServiceMemoryMiB = map[string]float64{
	"flink":     5600,
	"starrocks": 3980,
	"rustfs":    2048,
	"iceberg":   640,
}

// CapacityFigure 是一个带证据的容量数值。
type CapacityFigure struct {
	Value    float64      `json:"value"`
	Unit     string       `json:"unit"`
	Evidence EvidenceMeta `json:"evidence"`
}

// Capacity 汇总同一资源维度（当前为容器内存）在不同口径下的容量。
// 观测值与模拟值缺失时保持 nil，前端必须显示“未采集”而不是 0 或沿用配置值。
type Capacity struct {
	Configured CapacityFigure  `json:"configured"`
	Observed   *CapacityFigure `json:"observed,omitempty"`
	Used       *CapacityFigure `json:"used,omitempty"`
	Simulated  *CapacityFigure `json:"simulated,omitempty"`
	Available  *CapacityFigure `json:"available,omitempty"`
}

// DeclaredClusterCapacity 只根据 deploy/start.sh 的静态声明装配配置容量。
// 配置证据没有观测时间，`observedAt` 为空是关键信号：这段容量从未被实际测量。
func DeclaredClusterCapacity() Capacity {
	configured := CapacityFigure{
		Value: DeclaredContainerMemoryMiB,
		Unit:  "MiB",
		Evidence: ConfigurationEvidence(
			DeclaredConfigSource,
			fmt.Sprintf("--memory 声明合计 · %d 个容器 · 静态配置无采样窗口", DeclaredContainerCount),
			WithUnit("MiB"),
			WithRetention("随部署配置版本（部署脚本变更后需同步镜像常量）"),
		),
	}
	return Capacity{Configured: configured}
}

// AssembleClusterCapacity 是集群容量的唯一装配入口：配置值恒定来自 deploy/start.sh，
// 观测、已用、可用与模拟值只在确有对应证据时传入，nil 表示“该项未采集”。
func AssembleClusterCapacity(observed, used, available, simulated *CapacityFigure) Capacity {
	capacity := DeclaredClusterCapacity()
	capacity.Observed = observed
	capacity.Used = used
	capacity.Available = available
	capacity.Simulated = simulated
	return capacity
}

// SimulatedCapacity 由生成器的模拟利用率换算模拟容量，仅用于演示与压测场景。
func SimulatedCapacity(now time.Time, valueMiB float64) *CapacityFigure {
	return &CapacityFigure{
		Value: round2(valueMiB),
		Unit:  "MiB",
		Evidence: SimulationEvidence(
			now,
			"monitor-generator",
			"2 秒采样窗口 · 声明内存 × 模拟利用率",
			WithUnit("MiB"),
			WithRetention("仅当前会话 · 最近 48 个 2 秒样本"),
		),
	}
}

// simulatedMemoryMiB 把各服务当前模拟内存利用率换算成 MiB 占用。
func simulatedMemoryMiB(services []Service) float64 {
	total := 0.0
	for _, service := range services {
		declared, ok := declaredServiceMemoryMiB[service.ID]
		if !ok || service.Status == "offline" {
			continue
		}
		total += declared * service.Memory / 100
	}
	return total
}

// cloneCapacity 深拷贝容量指针字段，避免快照克隆后共享同一份证据。
func cloneCapacity(in Capacity) Capacity {
	out := in
	out.Observed = cloneCapacityFigure(in.Observed)
	out.Used = cloneCapacityFigure(in.Used)
	out.Simulated = cloneCapacityFigure(in.Simulated)
	out.Available = cloneCapacityFigure(in.Available)
	return out
}

func cloneCapacityFigure(in *CapacityFigure) *CapacityFigure {
	if in == nil {
		return nil
	}
	figure := *in
	return &figure
}

// observedCapacityFromStats 只在 podman stats 真正给出内存用量时返回观测容量。
// 拿不到统计时全部返回 nil，让上层继续显示“未采集”。
func observedCapacityFromStats(stats []ResourceStat, now time.Time) (*CapacityFigure, *CapacityFigure, *CapacityFigure) {
	usedMiB := 0.0
	limitMiB := 0.0
	samples := 0
	for _, stat := range stats {
		if !strings.Contains(stat.Name, "lakeview-") {
			continue
		}
		used, limit, ok := parseMemUsageMiB(stat.MemUsage)
		if !ok {
			continue
		}
		usedMiB += used
		limitMiB += limit
		samples++
	}
	if samples == 0 || limitMiB <= 0 {
		return nil, nil, nil
	}
	evidence := RuntimeEvidence(
		now,
		"podman stats",
		fmt.Sprintf("最近一次 podman stats 快照 · %d 个容器 · 10 秒轮询", samples),
		WithUnit("MiB"),
		WithRetention("仅最近一次采样（每 10 秒覆盖）"),
	)
	observed := &CapacityFigure{Value: round2(limitMiB), Unit: "MiB", Evidence: evidence}
	used := &CapacityFigure{Value: round2(usedMiB), Unit: "MiB", Evidence: evidence}
	available := &CapacityFigure{Value: round2(max(0, limitMiB-usedMiB)), Unit: "MiB", Evidence: evidence}
	return observed, used, available
}

var memUsagePattern = regexp.MustCompile(`^\s*([0-9]+(?:\.[0-9]+)?)\s*([KMGTP]?i?B)\s*/\s*([0-9]+(?:\.[0-9]+)?)\s*([KMGTP]?i?B)\s*$`)

var unitToMiB = map[string]float64{
	"B":   1.0 / (1024 * 1024),
	"kB":  1000.0 / (1024 * 1024),
	"KB":  1000.0 / (1024 * 1024),
	"KiB": 1.0 / 1024,
	"MB":  1000.0 * 1000.0 / (1024 * 1024),
	"MiB": 1,
	"GB":  1000.0 * 1000.0 * 1000.0 / (1024 * 1024),
	"GiB": 1024,
	"TB":  1000.0 * 1000.0 * 1000.0 * 1000.0 / (1024 * 1024),
	"TiB": 1024 * 1024,
}

// parseMemUsageMiB 解析 podman stats 的 MemUsage 字段（形如 "12.5MB / 512MB"）。
func parseMemUsageMiB(value string) (float64, float64, bool) {
	match := memUsagePattern.FindStringSubmatch(strings.TrimSpace(value))
	if match == nil {
		return 0, 0, false
	}
	usedValue, err := strconv.ParseFloat(match[1], 64)
	if err != nil {
		return 0, 0, false
	}
	limitValue, err := strconv.ParseFloat(match[3], 64)
	if err != nil {
		return 0, 0, false
	}
	usedUnit, usedOK := unitToMiB[match[2]]
	limitUnit, limitOK := unitToMiB[match[4]]
	if !usedOK || !limitOK {
		return 0, 0, false
	}
	return usedValue * usedUnit, limitValue * limitUnit, true
}
