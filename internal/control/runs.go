package control

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 本文件实现路线图 5.3.1「批流统一的运行历史与任务 DAG」的控制面领域模型。
// 约定：
//   - 运行历史、任务 DAG、Attempt、回填与重跑/回填申请都通过独立 GET/POST 返回
//     Record/Collection，不进入 2 秒一次的 SSE 快照；
//   - 演示运行历史全部使用 origin=demo、source=内置运行演示数据、observedAt 为空、
//     isEstimate=true，窗口与保留范围必须写明；
//   - 重跑与回填只登记待审批申请（requiresApproval=true、executed=false、state=pending），
//     绝不执行任何真实重跑、回填或调度器调用；
//   - 没有运行历史、没有任务、依赖缺项、依赖成环必须各自显式降级，
//     不能伪装成“全部成功”或“没有下游”。

// ---------------------------------------------------------------------------
// 枚举
// ---------------------------------------------------------------------------

// RunTrigger 是一次 Pipeline Run 的触发方式。
// 前端 web/src/pipelineRuns.ts 中的文案与语气按这里的枚举逐项映射。
type RunTrigger string

const (
	RunTriggerManual   RunTrigger = "manual"
	RunTriggerSchedule RunTrigger = "schedule"
	RunTriggerAPI      RunTrigger = "api"
	RunTriggerEvent    RunTrigger = "event"
)

// RunTriggers 按前端展示顺序列出全部触发方式。
func RunTriggers() []RunTrigger {
	return []RunTrigger{RunTriggerManual, RunTriggerSchedule, RunTriggerAPI, RunTriggerEvent}
}

// Valid 判断触发方式是否属于受支持枚举。
func (t RunTrigger) Valid() bool {
	for _, trigger := range RunTriggers() {
		if trigger == t {
			return true
		}
	}
	return false
}

// RunStatus 是 Pipeline Run、Task Run 与 Attempt 共用的状态枚举。
// skipped 只出现在任务实例上：上游失败或人工取消后，任务没有被执行。
type RunStatus string

const (
	RunStatusQueued    RunStatus = "queued"
	RunStatusRunning   RunStatus = "running"
	RunStatusSucceeded RunStatus = "succeeded"
	RunStatusFailed    RunStatus = "failed"
	RunStatusCancelled RunStatus = "cancelled"
	RunStatusSkipped   RunStatus = "skipped"
)

// RunStatuses 按前端展示顺序列出全部状态。
func RunStatuses() []RunStatus {
	return []RunStatus{
		RunStatusQueued,
		RunStatusRunning,
		RunStatusSucceeded,
		RunStatusFailed,
		RunStatusCancelled,
		RunStatusSkipped,
	}
}

// Valid 判断状态是否属于受支持枚举。
func (s RunStatus) Valid() bool {
	for _, status := range RunStatuses() {
		if status == s {
			return true
		}
	}
	return false
}

// Terminal 表示该状态已经结束，不会再变化。
func (s RunStatus) Terminal() bool {
	switch s {
	case RunStatusSucceeded, RunStatusFailed, RunStatusCancelled, RunStatusSkipped:
		return true
	default:
		return false
	}
}

// BackfillStatus 是回填任务的状态机取值。
type BackfillStatus string

const (
	BackfillStatusPending          BackfillStatus = "pending"
	BackfillStatusAwaitingApproval BackfillStatus = "awaiting-approval"
	BackfillStatusRunning          BackfillStatus = "running"
	BackfillStatusCompleted        BackfillStatus = "completed"
	BackfillStatusRejected         BackfillStatus = "rejected"
)

// BackfillStatuses 列出全部回填状态。
func BackfillStatuses() []BackfillStatus {
	return []BackfillStatus{
		BackfillStatusPending,
		BackfillStatusAwaitingApproval,
		BackfillStatusRunning,
		BackfillStatusCompleted,
		BackfillStatusRejected,
	}
}

// Valid 判断回填状态是否属于受支持枚举。
func (s BackfillStatus) Valid() bool {
	for _, status := range BackfillStatuses() {
		if status == s {
			return true
		}
	}
	return false
}

// BackfillWriteMode 说明回填写入方式；覆盖与追加的重复写入防护完全不同。
type BackfillWriteMode string

const (
	BackfillWriteOverwrite BackfillWriteMode = "overwrite"
	BackfillWriteAppend    BackfillWriteMode = "append"
)

// Valid 判断写入方式是否属于受支持枚举。
func (m BackfillWriteMode) Valid() bool {
	return m == BackfillWriteOverwrite || m == BackfillWriteAppend
}

// TaskDAGState 描述任务依赖图的构建结果。
type TaskDAGState string

const (
	TaskDAGStateComplete      TaskDAGState = "complete"
	TaskDAGStateEmpty         TaskDAGState = "empty"
	TaskDAGStateCycleDetected TaskDAGState = "cycle-detected"
)

// Valid 判断 DAG 状态枚举。
func (s TaskDAGState) Valid() bool {
	return s == TaskDAGStateComplete || s == TaskDAGStateEmpty || s == TaskDAGStateCycleDetected
}

// RunRequestKind 是运行申请的两种类型；本步骤两者都只登记、不执行。
type RunRequestKind string

const (
	RunRequestKindRerun    RunRequestKind = "rerun"
	RunRequestKindBackfill RunRequestKind = "backfill"
)

// Valid 判断申请类型枚举。
func (k RunRequestKind) Valid() bool {
	return k == RunRequestKindRerun || k == RunRequestKindBackfill
}

// RunRequestState 是运行申请的状态；本步骤只会产生 pending。
type RunRequestState string

const (
	RunRequestStatePending RunRequestState = "pending"
)

// RunScheduleState 说明链路的调度状态；paused 链路不会产生下次运行时间。
type RunScheduleState string

const (
	RunScheduleScheduled RunScheduleState = "scheduled"
	RunSchedulePaused    RunScheduleState = "paused"
)

// ---------------------------------------------------------------------------
// 领域模型：运行、Attempt、任务、回填
// ---------------------------------------------------------------------------

// RunResourceUsage 是一次运行占用的资源口径。
// 成本归集属于步骤 14 的成本域，本步骤只记录资源用量，不展示费用估算。
type RunResourceUsage struct {
	Parallelism    int          `json:"parallelism"`
	SlotSeconds    int64        `json:"slotSeconds"`
	CPUCoreSeconds float64      `json:"cpuCoreSeconds"`
	PeakMemoryMiB  int64        `json:"peakMemoryMiB"`
	ShuffleBytes   int64        `json:"shuffleBytes"`
	Note           string       `json:"note"`
	Evidence       EvidenceMeta `json:"evidence"`
}

// RunAttempt 是一次运行的 Attempt 记录。
// RetryReason 必须明确写出“为什么重试”，ErrorCode/ErrorMessage 只在失败时出现。
type RunAttempt struct {
	AttemptID    string       `json:"attemptId"`
	Index        int          `json:"index"`
	Status       RunStatus    `json:"status"`
	RetryReason  string       `json:"retryReason"`
	StartedAt    *time.Time   `json:"startedAt,omitempty"`
	FinishedAt   *time.Time   `json:"finishedAt,omitempty"`
	DurationMs   int64        `json:"durationMs"`
	ErrorCode    string       `json:"errorCode,omitempty"`
	ErrorMessage string       `json:"errorMessage,omitempty"`
	LogExcerpt   []string     `json:"logExcerpt"`
	Evidence     EvidenceMeta `json:"evidence"`
}

// TaskRun 是任务 DAG 中的一个任务实例。
// DependsOn 构成 DAG 边；缺失依赖与依赖环由 BuildTaskDAG 显式降级。
type TaskRun struct {
	TaskID     string       `json:"taskId"`
	Name       string       `json:"name"`
	Status     RunStatus    `json:"status"`
	StartedAt  *time.Time   `json:"startedAt,omitempty"`
	FinishedAt *time.Time   `json:"finishedAt,omitempty"`
	DurationMs int64        `json:"durationMs"`
	Input      string       `json:"input"`
	Output     string       `json:"output"`
	InputRows  int64        `json:"inputRows"`
	OutputRows int64        `json:"outputRows"`
	DependsOn  []string     `json:"dependsOn"`
	Attempt    int          `json:"attempt"`
	FailureLog []string     `json:"failureLog"`
	SkipReason string       `json:"skipReason,omitempty"`
	Evidence   EvidenceMeta `json:"evidence"`
}

// BackfillProgress 是回填覆盖进度。分区总数来自窗口生成，不是估算比例。
type BackfillProgress struct {
	CoveredPartitionCount int     `json:"coveredPartitionCount"`
	TotalPartitionCount   int     `json:"totalPartitionCount"`
	CoveredRows           int64   `json:"coveredRows"`
	EstimatedTotalRows    int64   `json:"estimatedTotalRows"`
	Percent               float64 `json:"percent"`
}

// BackfillGuard 记录重复写入防护：幂等键、覆盖还是追加、去重列。
type BackfillGuard struct {
	IdempotencyKey         string            `json:"idempotencyKey"`
	WriteMode              BackfillWriteMode `json:"writeMode"`
	WriteModeLabel         string            `json:"writeModeLabel"`
	DedupeColumns          []string          `json:"dedupeColumns"`
	DuplicateWritesBlocked bool              `json:"duplicateWritesBlocked"`
	Description            string            `json:"description"`
}

// Backfill 是带时间窗口的回填记录。
type Backfill struct {
	BackfillID            string            `json:"backfillId"`
	PipelineID            string            `json:"pipelineId"`
	RunID                 string            `json:"runId,omitempty"`
	WindowStart           *time.Time        `json:"windowStart,omitempty"`
	WindowEnd             *time.Time        `json:"windowEnd,omitempty"`
	InputParameters       map[string]string `json:"inputParameters"`
	Progress              BackfillProgress  `json:"progress"`
	CoveredPartitions     []string          `json:"coveredPartitions"`
	PendingPartitions     []string          `json:"pendingPartitions"`
	Guard                 BackfillGuard     `json:"guard"`
	EstimatedAffectedRows int64             `json:"estimatedAffectedRows"`
	Status                BackfillStatus    `json:"status"`
	Note                  string            `json:"note"`
	Evidence              EvidenceMeta      `json:"evidence"`
}

// PipelineRun 是批流统一的运行记录。
// LastSuccessAt / ConsecutiveFailures / NextRunAt 表示“截至该次运行结束时”的链路健康口径，
// 便于在历史列表中还原当时的判断依据，而不是把当前值贴到每一条历史上。
type PipelineRun struct {
	RunID               string           `json:"runId"`
	PipelineID          string           `json:"pipelineId"`
	PipelineName        string           `json:"pipelineName"`
	OutputAssetID       string           `json:"outputAssetId"`
	Trigger             RunTrigger       `json:"trigger"`
	Status              RunStatus        `json:"status"`
	ScheduleState       RunScheduleState `json:"scheduleState"`
	QueuedAt            *time.Time       `json:"queuedAt,omitempty"`
	StartedAt           *time.Time       `json:"startedAt,omitempty"`
	FinishedAt          *time.Time       `json:"finishedAt,omitempty"`
	DurationMs          int64            `json:"durationMs"`
	InputRows           int64            `json:"inputRows"`
	OutputRows          int64            `json:"outputRows"`
	InputBytes          int64            `json:"inputBytes"`
	OutputBytes         int64            `json:"outputBytes"`
	InputSnapshot       string           `json:"inputSnapshot"`
	OutputSnapshot      string           `json:"outputSnapshot"`
	Partitions          []string         `json:"partitions"`
	AttemptCount        int              `json:"attemptCount"`
	LastSuccessAt       *time.Time       `json:"lastSuccessAt,omitempty"`
	ConsecutiveFailures int              `json:"consecutiveFailures"`
	NextRunAt           *time.Time       `json:"nextRunAt,omitempty"`
	FailureSummary      string           `json:"failureSummary"`
	Resources           RunResourceUsage `json:"resources"`
	Attempts            []RunAttempt     `json:"attempts"`
	TaskRuns            []TaskRun        `json:"taskRuns"`
	Backfill            *Backfill        `json:"backfill,omitempty"`
	Evidence            EvidenceMeta     `json:"evidence"`
}

// PipelineRunSummary 是运行列表行：只保留列表需要的字段，不携带任务与 Attempt 明细。
type PipelineRunSummary struct {
	RunID          string     `json:"runId"`
	PipelineID     string     `json:"pipelineId"`
	PipelineName   string     `json:"pipelineName"`
	Trigger        RunTrigger `json:"trigger"`
	Status         RunStatus  `json:"status"`
	QueuedAt       *time.Time `json:"queuedAt,omitempty"`
	StartedAt      *time.Time `json:"startedAt,omitempty"`
	FinishedAt     *time.Time `json:"finishedAt,omitempty"`
	DurationMs     int64      `json:"durationMs"`
	InputRows      int64      `json:"inputRows"`
	OutputRows     int64      `json:"outputRows"`
	AttemptCount   int        `json:"attemptCount"`
	TaskCount      int        `json:"taskCount"`
	FailureSummary string     `json:"failureSummary"`
	HasBackfill    bool       `json:"hasBackfill"`
}

// RunRelatedAsset 是运行关联资产；本步骤只关联输出资产。
type RunRelatedAsset struct {
	AssetID    string `json:"assetId"`
	Name       string `json:"name"`
	Namespace  string `json:"namespace"`
	Role       string `json:"role"`
	SnapshotID string `json:"snapshotId"`
}

// RunDownstreamImpact 是输出资产的下游影响数，复用步骤 05 的演示血缘图。
// Evaluated=false 表示无法评估（资产不在演示血缘图内），此时 0 不代表“没有下游”。
type RunDownstreamImpact struct {
	OutputAssetID         string       `json:"outputAssetId"`
	DownstreamAssetCount  int          `json:"downstreamAssetCount"`
	MaskedDownstreamCount int          `json:"maskedDownstreamCount"`
	DownstreamAssets      []string     `json:"downstreamAssets"`
	Evaluated             bool         `json:"evaluated"`
	Note                  string       `json:"note"`
	Evidence              EvidenceMeta `json:"evidence"`
}

// RunFailureLog 是运行详情中的失败日志条目（来自 Attempt 或任务实例）。
type RunFailureLog struct {
	Scope     string       `json:"scope"`
	AttemptID string       `json:"attemptId,omitempty"`
	TaskID    string       `json:"taskId,omitempty"`
	Level     string       `json:"level"`
	Message   string       `json:"message"`
	Lines     []string     `json:"lines"`
	Evidence  EvidenceMeta `json:"evidence"`
}

// PipelineRunDetail 是单次运行的完整明细。
type PipelineRunDetail struct {
	Run              PipelineRun         `json:"run"`
	DAG              TaskDAG             `json:"dag"`
	FailureLogs      []RunFailureLog     `json:"failureLogs"`
	RelatedAssets    []RunRelatedAsset   `json:"relatedAssets"`
	DownstreamImpact RunDownstreamImpact `json:"downstreamImpact"`
	Note             string              `json:"note"`
	Evidence         EvidenceMeta        `json:"evidence"`
}

// ---------------------------------------------------------------------------
// 任务 DAG 与关键路径
// ---------------------------------------------------------------------------

// TaskDAGNode 是 DAG 节点；Level 为 -1 表示因依赖环无法确定层级。
type TaskDAGNode struct {
	TaskID     string    `json:"taskId"`
	Name       string    `json:"name"`
	Status     RunStatus `json:"status"`
	Level      int       `json:"level"`
	DurationMs int64     `json:"durationMs"`
	DependsOn  []string  `json:"dependsOn"`
	Critical   bool      `json:"critical"`
}

// TaskDAGEdge 是从依赖任务指向后继任务的边。
type TaskDAGEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// TaskDependencyGap 记录一个引用不存在任务的依赖；缺依赖必须暴露而不是丢弃。
type TaskDependencyGap struct {
	TaskID            string `json:"taskId"`
	MissingDependency string `json:"missingDependency"`
}

// TaskDAG 是任务依赖图与关键路径的完整结果。
type TaskDAG struct {
	State                  TaskDAGState        `json:"state"`
	Nodes                  []TaskDAGNode       `json:"nodes"`
	Edges                  []TaskDAGEdge       `json:"edges"`
	Levels                 [][]string          `json:"levels"`
	CriticalPath           []string            `json:"criticalPath"`
	CriticalPathDurationMs int64               `json:"criticalPathDurationMs"`
	ParallelBranches       [][]string          `json:"parallelBranches"`
	MaxLevel               int                 `json:"maxLevel"`
	MissingDependencies    []TaskDependencyGap `json:"missingDependencies"`
	CycleNodes             []string            `json:"cycleNodes"`
	Degraded               bool                `json:"degraded"`
	Reason                 string              `json:"reason,omitempty"`
}

// BuildTaskDAG 构建任务依赖图、分层、并行分支与关键路径。
// 关键路径按任务耗时（running 使用已耗时）求和的最长路径计算；
// 缺少依赖会记录在 MissingDependencies 并标记 Degraded；
// 依赖成环时 TaskDAGStateCycleDetected，关键路径留空，层级只保留可确定部分。
func BuildTaskDAG(tasks []TaskRun) TaskDAG {
	dag := TaskDAG{
		State:               TaskDAGStateEmpty,
		Nodes:               make([]TaskDAGNode, 0),
		Edges:               make([]TaskDAGEdge, 0),
		Levels:              make([][]string, 0),
		CriticalPath:        make([]string, 0),
		ParallelBranches:    make([][]string, 0),
		MissingDependencies: make([]TaskDependencyGap, 0),
		CycleNodes:          make([]string, 0),
	}
	index := map[string]TaskRun{}
	ids := make([]string, 0, len(tasks))
	for _, task := range tasks {
		id := strings.TrimSpace(task.TaskID)
		if id == "" {
			continue
		}
		if _, exists := index[id]; exists {
			// 重复任务 ID 只保留首个，避免重复节点污染层级与关键路径。
			continue
		}
		index[id] = task
		ids = append(ids, id)
	}
	if len(index) == 0 {
		dag.Reason = "该运行没有任务实例，无法构建依赖 DAG"
		return dag
	}
	sort.Strings(ids)

	inDegree := map[string]int{}
	outEdges := map[string][]string{}
	inEdges := map[string][]string{}
	for _, id := range ids {
		inDegree[id] = 0
	}
	for _, id := range ids {
		for _, dependency := range dedupeRunIDs(index[id].DependsOn) {
			if _, ok := index[dependency]; !ok {
				dag.MissingDependencies = append(dag.MissingDependencies, TaskDependencyGap{TaskID: id, MissingDependency: dependency})
				continue
			}
			outEdges[dependency] = append(outEdges[dependency], id)
			inEdges[id] = append(inEdges[id], dependency)
			inDegree[id]++
			dag.Edges = append(dag.Edges, TaskDAGEdge{From: dependency, To: id})
		}
	}
	sort.Slice(dag.Edges, func(i, j int) bool {
		if dag.Edges[i].From != dag.Edges[j].From {
			return dag.Edges[i].From < dag.Edges[j].From
		}
		return dag.Edges[i].To < dag.Edges[j].To
	})

	// Kahn 分层：每层收集当前入度为 0 的任务，层内按 ID 排序保证稳定。
	remaining := map[string]int{}
	level := map[string]int{}
	current := make([]string, 0, len(ids))
	for _, id := range ids {
		remaining[id] = inDegree[id]
		if inDegree[id] == 0 {
			current = append(current, id)
			level[id] = 0
		}
	}
	processed := 0
	for len(current) > 0 {
		sort.Strings(current)
		dag.Levels = append(dag.Levels, append([]string{}, current...))
		processed += len(current)
		next := make([]string, 0)
		for _, id := range current {
			for _, child := range outEdges[id] {
				remaining[child]--
				if remaining[child] == 0 {
					level[child] = len(dag.Levels)
					next = append(next, child)
				}
			}
		}
		current = next
	}

	for _, id := range ids {
		if _, ok := level[id]; !ok {
			dag.CycleNodes = append(dag.CycleNodes, id)
		}
	}
	if len(dag.CycleNodes) > 0 {
		dag.State = TaskDAGStateCycleDetected
		dag.Degraded = true
		dag.Reason = fmt.Sprintf("任务依赖存在环（%s）：关键路径无法计算，仅展示可确定的层级与依赖", strings.Join(dag.CycleNodes, "、"))
	} else {
		dag.State = TaskDAGStateComplete
	}
	if len(dag.MissingDependencies) > 0 {
		dag.Degraded = true
		gaps := make([]string, 0, len(dag.MissingDependencies))
		for _, gap := range dag.MissingDependencies {
			gaps = append(gaps, fmt.Sprintf("%s→%s", gap.MissingDependency, gap.TaskID))
		}
		gapNote := fmt.Sprintf("存在未声明的上游依赖（%s），这些边已跳过", strings.Join(gaps, "、"))
		if dag.Reason != "" {
			dag.Reason += "；" + gapNote
		} else {
			dag.Reason = gapNote
		}
	}

	// 节点：层级可确定的在前，层级未知（环内节点）排在最后。
	dag.Nodes = make([]TaskDAGNode, 0, len(ids))
	for _, id := range ids {
		task := index[id]
		nodeLevel := -1
		if value, ok := level[id]; ok {
			nodeLevel = value
		}
		dag.Nodes = append(dag.Nodes, TaskDAGNode{
			TaskID:     id,
			Name:       task.Name,
			Status:     task.Status,
			Level:      nodeLevel,
			DurationMs: task.DurationMs,
			DependsOn:  dedupeRunIDs(task.DependsOn),
			Critical:   false,
		})
	}
	sort.Slice(dag.Nodes, func(i, j int) bool {
		left, right := dag.Nodes[i].Level, dag.Nodes[j].Level
		if left < 0 {
			left = len(ids)
		}
		if right < 0 {
			right = len(ids)
		}
		if left != right {
			return left < right
		}
		return dag.Nodes[i].TaskID < dag.Nodes[j].TaskID
	})

	if len(dag.Levels) > 0 {
		dag.MaxLevel = len(dag.Levels) - 1
	}
	for _, tasksAtLevel := range dag.Levels {
		if len(tasksAtLevel) > 1 {
			dag.ParallelBranches = append(dag.ParallelBranches, append([]string{}, tasksAtLevel...))
		}
	}
	if dag.State == TaskDAGStateComplete {
		criticalPath, criticalDuration := longestTaskPath(index, dag.Levels, inEdges)
		dag.CriticalPath = criticalPath
		dag.CriticalPathDurationMs = criticalDuration
		onPath := map[string]bool{}
		for _, id := range criticalPath {
			onPath[id] = true
		}
		for i := range dag.Nodes {
			dag.Nodes[i].Critical = onPath[dag.Nodes[i].TaskID]
		}
	}
	return dag
}

// longestTaskPath 在拓扑序上做最长路径 DP；并列时选择字典序更小的路径，保证结果可复现。
func longestTaskPath(index map[string]TaskRun, levels [][]string, inEdges map[string][]string) ([]string, int64) {
	bestSum := map[string]int64{}
	bestPath := map[string][]string{}
	for _, levelTasks := range levels {
		for _, id := range levelTasks {
			task := index[id]
			var chosen []string
			var chosenSum int64
			for _, predecessor := range inEdges[id] {
				path, ok := bestPath[predecessor]
				if !ok {
					continue
				}
				sum := bestSum[predecessor]
				if chosen == nil || sum > chosenSum || (sum == chosenSum && compareRunPath(path, chosen) < 0) {
					chosen = path
					chosenSum = sum
				}
			}
			if chosen == nil {
				bestPath[id] = []string{id}
				bestSum[id] = task.DurationMs
				continue
			}
			path := append(append([]string{}, chosen...), id)
			bestPath[id] = path
			bestSum[id] = chosenSum + task.DurationMs
		}
	}
	var best []string
	var bestValue int64
	for _, levelTasks := range levels {
		for _, id := range levelTasks {
			path := bestPath[id]
			if path == nil {
				continue
			}
			if best == nil || bestSum[id] > bestValue || (bestSum[id] == bestValue && compareRunPath(path, best) < 0) {
				best = path
				bestValue = bestSum[id]
			}
		}
	}
	if best == nil {
		return []string{}, 0
	}
	return append([]string{}, best...), bestValue
}

func compareRunPath(left, right []string) int {
	for i := 0; i < len(left) && i < len(right); i++ {
		if left[i] != right[i] {
			if left[i] < right[i] {
				return -1
			}
			return 1
		}
	}
	return len(left) - len(right)
}

// ---------------------------------------------------------------------------
// Attempt 状态机
// ---------------------------------------------------------------------------

// RunAttemptTransitions 返回某个 Attempt 状态允许迁移到的状态集合。
// 失败后允许回到 queued 表示“重试”，这是 Attempt 状态机的唯一回路。
func RunAttemptTransitions(status RunStatus) []RunStatus {
	switch status {
	case RunStatusQueued:
		return []RunStatus{RunStatusRunning, RunStatusCancelled}
	case RunStatusRunning:
		return []RunStatus{RunStatusSucceeded, RunStatusFailed, RunStatusCancelled}
	case RunStatusFailed:
		return []RunStatus{RunStatusQueued}
	default:
		return []RunStatus{}
	}
}

// CanTransitionRunAttempt 判断一次状态迁移是否合法。
func CanTransitionRunAttempt(from, to RunStatus) bool {
	for _, allowed := range RunAttemptTransitions(from) {
		if allowed == to {
			return true
		}
	}
	return false
}

// ValidateRunAttempts 校验一次运行的 Attempt 序列：
// 序号从 1 连续递增、失败尝试必须带错误信息、重试尝试必须写明原因、
// 且最后一次 Attempt 状态必须与运行状态一致。
func ValidateRunAttempts(run PipelineRun) error {
	if len(run.Attempts) == 0 {
		if run.Status == RunStatusQueued {
			return nil
		}
		return fmt.Errorf("运行 %q 状态为 %s，但没有任何 Attempt 记录", run.RunID, run.Status)
	}
	if run.AttemptCount != 0 && run.AttemptCount != len(run.Attempts) {
		return fmt.Errorf("运行 %q 的 attemptCount=%d 与 Attempt 记录数 %d 不一致", run.RunID, run.AttemptCount, len(run.Attempts))
	}
	seen := map[string]bool{}
	for i, attempt := range run.Attempts {
		if strings.TrimSpace(attempt.AttemptID) == "" {
			return fmt.Errorf("运行 %q 的第 %d 个 Attempt 缺少 attemptId", run.RunID, i+1)
		}
		if seen[attempt.AttemptID] {
			return fmt.Errorf("运行 %q 的 Attempt ID %q 重复", run.RunID, attempt.AttemptID)
		}
		seen[attempt.AttemptID] = true
		if attempt.Index != i+1 {
			return fmt.Errorf("运行 %q 的 Attempt 序号必须从 1 连续递增，第 %d 个记录的序号是 %d", run.RunID, i+1, attempt.Index)
		}
		if !attempt.Status.Valid() {
			return fmt.Errorf("运行 %q 的 Attempt %q 状态非法：%q", run.RunID, attempt.AttemptID, attempt.Status)
		}
		if attempt.Status == RunStatusSkipped {
			return fmt.Errorf("运行 %q 的 Attempt %q 不能是 skipped：跳过只用于任务实例", run.RunID, attempt.AttemptID)
		}
		if i > 0 {
			previous := run.Attempts[i-1]
			if previous.Status != RunStatusFailed {
				return fmt.Errorf("运行 %q 的 Attempt %q 之前的状态是 %s：只有失败后才能重试", run.RunID, attempt.AttemptID, previous.Status)
			}
			if strings.TrimSpace(attempt.RetryReason) == "" {
				return fmt.Errorf("运行 %q 的 Attempt %q 是重试，必须写明重试原因", run.RunID, attempt.AttemptID)
			}
		}
		if attempt.Status == RunStatusFailed && strings.TrimSpace(attempt.ErrorMessage) == "" && strings.TrimSpace(attempt.ErrorCode) == "" {
			return fmt.Errorf("运行 %q 的 Attempt %q 失败但缺少错误码与错误信息", run.RunID, attempt.AttemptID)
		}
	}
	last := run.Attempts[len(run.Attempts)-1]
	if last.Status != run.Status {
		return fmt.Errorf("运行 %q 的状态是 %s，但最后一次 Attempt 状态是 %s", run.RunID, run.Status, last.Status)
	}
	return nil
}

// ---------------------------------------------------------------------------
// 运行健康摘要
// ---------------------------------------------------------------------------

// BackfillSummary 是健康摘要中的最近一次回填状态。
type BackfillSummary struct {
	BackfillID      string         `json:"backfillId"`
	Status          BackfillStatus `json:"status"`
	WindowStart     *time.Time     `json:"windowStart,omitempty"`
	WindowEnd       *time.Time     `json:"windowEnd,omitempty"`
	ProgressPercent float64        `json:"progressPercent"`
	Note            string         `json:"note"`
	Evidence        EvidenceMeta   `json:"evidence"`
}

// PipelineRunHealth 是 GET /api/v1/pipelines/{id}/runs/summary 的载荷。
// SuccessRate 为空表示没有可判定的运行样本；此时前端必须显示“未采集”而不是 0%。
type PipelineRunHealth struct {
	PipelineID          string           `json:"pipelineId"`
	PipelineName        string           `json:"pipelineName"`
	ScheduleState       RunScheduleState `json:"scheduleState"`
	LastSuccessAt       *time.Time       `json:"lastSuccessAt,omitempty"`
	ConsecutiveFailures int              `json:"consecutiveFailures"`
	NextRunAt           *time.Time       `json:"nextRunAt,omitempty"`
	SuccessRate         *float64         `json:"successRate"`
	SuccessRateSample   int              `json:"successRateSample"`
	SuccessRateWindow   string           `json:"successRateWindow"`
	RunsLast24h         int              `json:"runsLast24h"`
	TotalRuns           int              `json:"totalRuns"`
	LastBackfill        *BackfillSummary `json:"lastBackfill,omitempty"`
	Note                string           `json:"note"`
	Evidence            EvidenceMeta     `json:"evidence"`
}

// PipelineRunHealthResult 让 handler 区分“链路不存在”和“链路存在但未采集运行历史”。
type PipelineRunHealthResult struct {
	Health PipelineRunHealth
	State  DataState
	Reason string
}

// SuccessRateWindow 说明成功率的分母口径。
const runSuccessRateWindow = "最近 7 天 · 仅统计已判定的成功与失败运行（取消与跳过不计入分母）"

// ---------------------------------------------------------------------------
// 重跑 / 回填申请
// ---------------------------------------------------------------------------

// RunRequestInput 是 POST /api/v1/pipelines/{id}/runs/requests 的请求体。
// 不包含 executed/state/requiresApproval：这些字段由服务端固定，
// 客户端即使提交也会因为未知字段被拒绝（decodeJSON 使用 DisallowUnknownFields）。
type RunRequestInput struct {
	Kind            RunRequestKind `json:"kind"`
	RunID           string         `json:"runId"`
	WindowStart     string         `json:"windowStart"`
	WindowEnd       string         `json:"windowEnd"`
	PartitionFilter string         `json:"partitionFilter"`
}

// RunRequestImpact 是申请登记时记录的影响范围。
type RunRequestImpact struct {
	AffectedPartitions     []string     `json:"affectedPartitions"`
	AffectedPartitionCount int          `json:"affectedPartitionCount"`
	OutputSnapshot         string       `json:"outputSnapshot"`
	OutputSnapshotNote     string       `json:"outputSnapshotNote"`
	DownstreamAssetCount   int          `json:"downstreamAssetCount"`
	DownstreamAssets       []string     `json:"downstreamAssets"`
	MaskedDownstreamCount  int          `json:"maskedDownstreamCount"`
	EstimatedAffectedRows  int64        `json:"estimatedAffectedRows"`
	EstimateNote           string       `json:"estimateNote"`
	ImpactEvaluated        bool         `json:"impactEvaluated"`
	ImpactNote             string       `json:"impactNote"`
	Evidence               EvidenceMeta `json:"evidence"`
}

// RunRequest 是被登记下来的待审批申请。
// 本步骤只会返回 executed=false、state=pending、requiresApproval=true 的记录。
type RunRequest struct {
	RequestID        string           `json:"requestId"`
	PipelineID       string           `json:"pipelineId"`
	Kind             RunRequestKind   `json:"kind"`
	TargetRunID      string           `json:"targetRunId,omitempty"`
	WindowStart      *time.Time       `json:"windowStart,omitempty"`
	WindowEnd        *time.Time       `json:"windowEnd,omitempty"`
	PartitionFilter  string           `json:"partitionFilter,omitempty"`
	RequestedAt      time.Time        `json:"requestedAt"`
	RequiresApproval bool             `json:"requiresApproval"`
	Executed         bool             `json:"executed"`
	State            RunRequestState  `json:"state"`
	Impact           RunRequestImpact `json:"impact"`
	Note             string           `json:"note"`
	Evidence         EvidenceMeta     `json:"evidence"`
}

const runRequestPendingNote = "当前未连接调度器：本次仅登记待审批申请（state=pending、executed=false），未执行任何重跑或回填动作。"

// ---------------------------------------------------------------------------
// 列表查询参数
// ---------------------------------------------------------------------------

const (
	// DefaultRunsLimit 是未显式传 limit 时的默认返回条数。
	DefaultRunsLimit = 20
	// MinRunsLimit / MaxRunsLimit 是 API 允许的 limit 范围。
	MinRunsLimit = 1
	MaxRunsLimit = 50
	// MaxBackfillWindow 是单次回填申请允许的最大时间窗口。
	MaxBackfillWindow = 31 * 24 * time.Hour
)

// RunsQuery 是解析后的运行列表查询参数。
type RunsQuery struct {
	Limit    int
	Statuses []RunStatus
}

// ParseRunsQuery 解析 limit 与 status；status 支持逗号分隔多值，空值与 all 表示全部。
// 非法 limit 或未知状态必须返回可读原因，不能静默纠正。
func ParseRunsQuery(limitRaw, statusRaw string) (RunsQuery, error) {
	query := RunsQuery{Limit: DefaultRunsLimit, Statuses: []RunStatus{}}
	if raw := strings.TrimSpace(limitRaw); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < MinRunsLimit || limit > MaxRunsLimit {
			return RunsQuery{}, fmt.Errorf("limit 必须是 %d 到 %d 之间的整数，收到 %q", MinRunsLimit, MaxRunsLimit, raw)
		}
		query.Limit = limit
	}
	rawStatuses := strings.TrimSpace(statusRaw)
	if rawStatuses == "" || rawStatuses == "all" {
		return query, nil
	}
	seen := map[RunStatus]bool{}
	for _, part := range strings.Split(rawStatuses, ",") {
		value := RunStatus(strings.TrimSpace(part))
		if value == "" {
			continue
		}
		if !value.Valid() {
			return RunsQuery{}, fmt.Errorf("status 必须是 %s 之一，收到 %q", joinRunStatuses(), value)
		}
		if seen[value] {
			continue
		}
		seen[value] = true
		query.Statuses = append(query.Statuses, value)
	}
	return query, nil
}

func joinRunStatuses() string {
	labels := make([]string, 0, len(RunStatuses()))
	for _, status := range RunStatuses() {
		labels = append(labels, string(status))
	}
	return strings.Join(labels, "、")
}

// ---------------------------------------------------------------------------
// 错误
// ---------------------------------------------------------------------------

var (
	// ErrRunPipelineUnknown 表示链路不在当前运行历史演示数据中（handler 映射为 404）。
	ErrRunPipelineUnknown = errors.New("链路不在当前运行历史演示数据中")
	// ErrRunUnknown 表示运行不在当前运行历史演示数据中（handler 映射为 404）。
	ErrRunUnknown = errors.New("运行不在当前运行历史演示数据中")
	// ErrRunRequestInvalid 表示申请参数非法（handler 映射为 400）。
	ErrRunRequestInvalid = errors.New("运行申请参数无效")
)

// ---------------------------------------------------------------------------
// State 上的运行历史接口
// ---------------------------------------------------------------------------

// pipelineRunHistory 是一条链路的运行历史（新→旧）。
type pipelineRunHistory struct {
	PipelineID    string
	PipelineName  string
	OutputAssetID string
	ScheduleState RunScheduleState
	NextRunAt     *time.Time
	Runs          []PipelineRun
}

// PipelineRuns 返回链路运行列表。
// 未知链路返回 ErrRunPipelineUnknown；链路存在但没有运行历史时返回 not-collected 集合，
// 不能与“筛选后为空”或“未接入”混为一谈。
func (s *State) PipelineRuns(pipelineID string, query RunsQuery) (Collection[PipelineRunSummary], error) {
	pipelineID = strings.TrimSpace(pipelineID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	history, ok := s.runs[pipelineID]
	if !ok {
		if s.pipelineExistsLocked(pipelineID) {
			return NewMissingCollection[PipelineRunSummary](
				DataStateNotCollected,
				fmt.Sprintf("链路 %q 已存在，但尚未采集任何运行历史", pipelineID),
				demoRunsEvidence("运行列表 · 未采集"),
			)
		}
		return Collection[PipelineRunSummary]{}, fmt.Errorf("链路 %q：%w", pipelineID, ErrRunPipelineUnknown)
	}
	items := history.summaries(query)
	return NewCollection(items, demoRunsEvidence(fmt.Sprintf("运行列表 · %s · limit=%d · status=%s", history.PipelineName, query.Limit, describeStatusFilter(query.Statuses)))), nil
}

// RunDetail 返回单次运行的完整明细。
func (s *State) RunDetail(runID string) (PipelineRunDetail, error) {
	runID = strings.TrimSpace(runID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, history := range s.runs {
		for _, run := range history.Runs {
			if run.RunID == runID {
				return s.runDetailLocked(history, run), nil
			}
		}
	}
	return PipelineRunDetail{}, fmt.Errorf("运行 %q：%w", runID, ErrRunUnknown)
}

// PipelineRunsHealth 返回链路运行健康摘要。
func (s *State) PipelineRunsHealth(pipelineID string) (PipelineRunHealthResult, error) {
	pipelineID = strings.TrimSpace(pipelineID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	history, ok := s.runs[pipelineID]
	if !ok {
		if s.pipelineExistsLocked(pipelineID) {
			return PipelineRunHealthResult{
				State:  DataStateNotCollected,
				Reason: fmt.Sprintf("链路 %q 已存在，但尚未采集任何运行历史", pipelineID),
			}, nil
		}
		return PipelineRunHealthResult{}, fmt.Errorf("链路 %q：%w", pipelineID, ErrRunPipelineUnknown)
	}
	return PipelineRunHealthResult{Health: history.health(time.Now()), State: DataStateCollected}, nil
}

// RunRequests 返回已登记的运行申请副本，供测试与后续审批页使用。
func (s *State) RunRequests() []RunRequest {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]RunRequest, len(s.runRequests))
	copy(out, s.runRequests)
	return out
}

// CreateRunRequest 登记一条待审批的重跑或回填申请。
// 它不会调用任何调度器、不会修改运行历史，也不会把 executed 置为 true。
func (s *State) CreateRunRequest(pipelineID string, input RunRequestInput) (RunRequest, error) {
	pipelineID = strings.TrimSpace(pipelineID)
	s.mu.Lock()
	defer s.mu.Unlock()
	history, ok := s.runs[pipelineID]
	if !ok {
		if s.pipelineExistsLocked(pipelineID) {
			return RunRequest{}, fmt.Errorf("链路 %q 尚未采集运行历史，无法登记运行申请：%w", pipelineID, ErrRunRequestInvalid)
		}
		return RunRequest{}, fmt.Errorf("链路 %q：%w", pipelineID, ErrRunPipelineUnknown)
	}
	now := time.Now()
	draft, err := parseRunRequestInput(input, history.Runs)
	if err != nil {
		return RunRequest{}, err
	}
	s.runRequestSeq++
	request := RunRequest{
		RequestID:        fmt.Sprintf("runreq-%s-%d", pipelineID, s.runRequestSeq),
		PipelineID:       pipelineID,
		Kind:             draft.Kind,
		TargetRunID:      draft.RunID,
		WindowStart:      draft.WindowStart,
		WindowEnd:        draft.WindowEnd,
		PartitionFilter:  draft.PartitionFilter,
		RequestedAt:      now.UTC(),
		RequiresApproval: true,
		Executed:         false,
		State:            RunRequestStatePending,
		Impact:           s.runRequestImpactLocked(history, draft),
		Note:             runRequestPendingNote,
		Evidence:         demoRunsEvidence(fmt.Sprintf("运行申请登记 · %s · %s", history.PipelineName, draft.Kind)),
	}
	s.runRequests = append(s.runRequests, request)
	return request, nil
}

func (s *State) pipelineExistsLocked(pipelineID string) bool {
	for _, pipeline := range s.snapshot.Pipelines {
		if pipeline.ID == pipelineID {
			return true
		}
	}
	return false
}

func (s *State) runDetailLocked(history *pipelineRunHistory, run PipelineRun) PipelineRunDetail {
	detail := PipelineRunDetail{
		Run:           run,
		DAG:           BuildTaskDAG(run.TaskRuns),
		FailureLogs:   runFailureLogs(run),
		RelatedAssets: s.runRelatedAssetsLocked(history, run),
		Note:          "演示运行历史 · 未连接真实调度器；重跑与回填只登记待审批申请，未执行任何动作。",
		Evidence:      demoRunsEvidence(fmt.Sprintf("运行详情 · %s", run.RunID)),
	}
	detail.DownstreamImpact = s.runDownstreamImpactLocked(history, run)
	return detail
}

func (s *State) runRelatedAssetsLocked(history *pipelineRunHistory, run PipelineRun) []RunRelatedAsset {
	out := make([]RunRelatedAsset, 0, 1)
	if history.OutputAssetID == "" {
		return out
	}
	for _, asset := range s.snapshot.Assets {
		if asset.ID != history.OutputAssetID {
			continue
		}
		out = append(out, RunRelatedAsset{
			AssetID:    asset.ID,
			Name:       asset.Name,
			Namespace:  asset.Namespace,
			Role:       "output",
			SnapshotID: run.OutputSnapshot,
		})
	}
	return out
}

func (s *State) runDownstreamImpactLocked(history *pipelineRunHistory, run PipelineRun) RunDownstreamImpact {
	impact := RunDownstreamImpact{
		OutputAssetID:    history.OutputAssetID,
		DownstreamAssets: []string{},
		Note:             "输出资产不在当前演示血缘图内，无法评估下游影响；0 不代表没有下游。",
		Evidence:         demoRunsEvidence(fmt.Sprintf("下游影响 · %s", run.RunID)),
	}
	if s.lineage == nil || history.OutputAssetID == "" {
		return impact
	}
	analysis, err := s.lineage.impactFor(history.OutputAssetID, "")
	if err != nil {
		return impact
	}
	impact.Evaluated = true
	impact.DownstreamAssetCount = analysis.ImpactedCount
	impact.MaskedDownstreamCount = analysis.MaskedCount
	for _, consumer := range analysis.Consumers {
		if consumer.Masked {
			continue
		}
		impact.DownstreamAssets = append(impact.DownstreamAssets, consumer.Name)
	}
	impact.Note = "基于内置演示血缘图评估；重跑/回填只登记申请，不会自动通知或刷新下游。"
	return impact
}

func (s *State) runRequestImpactLocked(history *pipelineRunHistory, draft runRequestDraft) RunRequestImpact {
	impact := RunRequestImpact{
		AffectedPartitions:     cloneRunStrings(draft.Partitions),
		AffectedPartitionCount: len(draft.Partitions),
		OutputSnapshot:         draft.OutputSnapshot,
		OutputSnapshotNote:     draft.OutputSnapshotNote,
		EstimatedAffectedRows:  draft.EstimatedRows,
		EstimateNote:           draft.EstimateNote,
		DownstreamAssets:       []string{},
		ImpactNote:             "基于内置演示血缘图评估；仅登记待审批申请，未执行任何动作。",
		Evidence:               demoRunsEvidence(fmt.Sprintf("申请影响范围 · %s", history.PipelineName)),
	}
	if len(draft.Partitions) == 0 {
		impact.ImpactNote += " 该运行没有记录输出分区，受影响分区为空。"
	}
	if s.lineage != nil && history.OutputAssetID != "" {
		if analysis, err := s.lineage.impactFor(history.OutputAssetID, ""); err == nil {
			impact.ImpactEvaluated = true
			impact.DownstreamAssetCount = analysis.ImpactedCount
			impact.MaskedDownstreamCount = analysis.MaskedCount
			for _, consumer := range analysis.Consumers {
				if consumer.Masked {
					continue
				}
				impact.DownstreamAssets = append(impact.DownstreamAssets, consumer.Name)
			}
		} else {
			impact.ImpactNote = fmt.Sprintf("输出资产 %q 不在当前演示血缘图内，下游影响无法评估；仅登记申请，未执行任何动作。", history.OutputAssetID)
		}
	}
	return impact
}

// ---------------------------------------------------------------------------
// 申请参数解析与校验
// ---------------------------------------------------------------------------

type runRequestDraft struct {
	Kind               RunRequestKind
	RunID              string
	WindowStart        *time.Time
	WindowEnd          *time.Time
	PartitionFilter    string
	OutputSnapshot     string
	OutputSnapshotNote string
	Partitions         []string
	EstimatedRows      int64
	EstimateNote       string
}

// parseRunRequestInput 校验并归一化申请参数。
// kind=rerun 必须有 runId 且不能带窗口；kind=backfill 必须有合法窗口且不能带 runId。
func parseRunRequestInput(input RunRequestInput, runs []PipelineRun) (runRequestDraft, error) {
	kind := RunRequestKind(strings.TrimSpace(string(input.Kind)))
	if !kind.Valid() {
		return runRequestDraft{}, fmt.Errorf("kind 必须是 rerun 或 backfill，收到 %q：%w", string(input.Kind), ErrRunRequestInvalid)
	}
	runID := strings.TrimSpace(input.RunID)
	windowStartRaw := strings.TrimSpace(input.WindowStart)
	windowEndRaw := strings.TrimSpace(input.WindowEnd)
	partitionFilter := strings.TrimSpace(input.PartitionFilter)
	if len([]rune(partitionFilter)) > 200 {
		return runRequestDraft{}, fmt.Errorf("partitionFilter 不能超过 200 个字符：%w", ErrRunRequestInvalid)
	}
	switch kind {
	case RunRequestKindRerun:
		if runID == "" {
			return runRequestDraft{}, fmt.Errorf("rerun 申请必须指定 runId：%w", ErrRunRequestInvalid)
		}
		if windowStartRaw != "" || windowEndRaw != "" {
			return runRequestDraft{}, fmt.Errorf("rerun 申请按目标运行重跑，不需要时间窗口：%w", ErrRunRequestInvalid)
		}
		run, ok := findRunByID(runs, runID)
		if !ok {
			return runRequestDraft{}, fmt.Errorf("运行 %q 不在当前链路的演示运行历史中：%w", runID, ErrRunUnknown)
		}
		return runRequestDraft{
			Kind:               kind,
			RunID:              run.RunID,
			Partitions:         cloneRunStrings(run.Partitions),
			OutputSnapshot:     run.OutputSnapshot,
			OutputSnapshotNote: "重跑成功后会生成新的输出快照；当前记录的是被重跑运行的原快照。",
			EstimatedRows:      run.OutputRows,
			EstimateNote:       "按被重跑运行的输出行数估算。",
		}, nil
	case RunRequestKindBackfill:
		if runID != "" {
			return runRequestDraft{}, fmt.Errorf("backfill 申请按时间窗口回填，不能指定 runId：%w", ErrRunRequestInvalid)
		}
		if windowStartRaw == "" || windowEndRaw == "" {
			return runRequestDraft{}, fmt.Errorf("backfill 申请必须同时提供 windowStart 与 windowEnd：%w", ErrRunRequestInvalid)
		}
		windowStart, err := parseRunWindowTime(windowStartRaw)
		if err != nil {
			return runRequestDraft{}, fmt.Errorf("windowStart 必须使用 RFC3339 时间（例如 2026-12-01T00:00:00Z），收到 %q：%w", windowStartRaw, ErrRunRequestInvalid)
		}
		windowEnd, err := parseRunWindowTime(windowEndRaw)
		if err != nil {
			return runRequestDraft{}, fmt.Errorf("windowEnd 必须使用 RFC3339 时间（例如 2026-12-02T00:00:00Z），收到 %q：%w", windowEndRaw, ErrRunRequestInvalid)
		}
		if !windowEnd.After(windowStart) {
			return runRequestDraft{}, fmt.Errorf("windowEnd 必须晚于 windowStart：%w", ErrRunRequestInvalid)
		}
		if windowEnd.Sub(windowStart) > MaxBackfillWindow {
			return runRequestDraft{}, fmt.Errorf("回填窗口不能超过 %d 天：%w", int(MaxBackfillWindow/(24*time.Hour)), ErrRunRequestInvalid)
		}
		if len(runs) == 0 {
			return runRequestDraft{}, fmt.Errorf("该链路尚未采集运行历史，无法估算回填影响：%w", ErrRunRequestInvalid)
		}
		latest := runs[0]
		return runRequestDraft{
			Kind:               kind,
			WindowStart:        &windowStart,
			WindowEnd:          &windowEnd,
			PartitionFilter:    partitionFilter,
			Partitions:         runPartitionNames(windowStart, windowEnd),
			OutputSnapshot:     latest.OutputSnapshot,
			OutputSnapshotNote: "回填执行后会生成新的输出快照；当前记录的是最近一次已知快照。",
			EstimatedRows:      latest.OutputRows,
			EstimateNote:       "按最近一次运行的输出行数估算，实际回填行数需执行后确认。",
		}, nil
	default:
		return runRequestDraft{}, fmt.Errorf("kind 必须是 rerun 或 backfill：%w", ErrRunRequestInvalid)
	}
}

func parseRunWindowTime(raw string) (time.Time, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return time.Time{}, errors.New("时间不能为空")
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, err
	}
	return parsed.UTC(), nil
}

func findRunByID(runs []PipelineRun, runID string) (PipelineRun, bool) {
	for _, run := range runs {
		if run.RunID == runID {
			return run, true
		}
	}
	return PipelineRun{}, false
}

// runPartitionNames 按窗口生成分区名：跨度不超过 48 小时按小时分区，否则按天分区。
// 窗口两端都对齐到分区粒度，保证“已覆盖分区 / 总分区”的分母稳定；
// 最多生成 200 个分区名，避免演示数据生成超大载荷。
func runPartitionNames(start, end time.Time) []string {
	names := make([]string, 0)
	start = start.UTC()
	end = end.UTC()
	if !end.After(start) {
		return names
	}
	const limit = 200
	step := 24 * time.Hour
	layout := "dt=20060102"
	if end.Sub(start) <= 48*time.Hour {
		step = time.Hour
		layout = "dt=20060102/hour=15"
		start = start.Truncate(time.Hour)
		end = end.Truncate(time.Hour)
	} else {
		start = time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)
		end = time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, time.UTC)
	}
	if !end.After(start) {
		// 窗口不足一个分区粒度时仍生成 1 个分区，避免分母为 0。
		end = start.Add(step)
	}
	for cursor := start; cursor.Before(end) && len(names) < limit; cursor = cursor.Add(step) {
		names = append(names, cursor.Format(layout))
	}
	return names
}

// ---------------------------------------------------------------------------
// 健康计算
// ---------------------------------------------------------------------------

func (h *pipelineRunHistory) health(now time.Time) PipelineRunHealth {
	lastSuccess, streak := runSuccessStats(h.Runs)
	health := PipelineRunHealth{
		PipelineID:          h.PipelineID,
		PipelineName:        h.PipelineName,
		ScheduleState:       h.ScheduleState,
		LastSuccessAt:       lastSuccess,
		ConsecutiveFailures: streak,
		NextRunAt:           cloneRunTime(h.NextRunAt),
		SuccessRateWindow:   runSuccessRateWindow,
		TotalRuns:           len(h.Runs),
		Note:                "基于内置演示运行历史聚合；没有可判定的运行样本时不展示成功率。",
		Evidence:            demoRunsEvidence(fmt.Sprintf("运行健康摘要 · %s", h.PipelineName)),
	}
	cutoff := now.Add(-7 * 24 * time.Hour)
	recent24hCutoff := now.Add(-24 * time.Hour)
	succeeded, judged := 0, 0
	for _, run := range h.Runs {
		startedAt := run.StartedAt
		if startedAt == nil {
			startedAt = run.QueuedAt
		}
		if startedAt != nil && !startedAt.Before(recent24hCutoff) {
			health.RunsLast24h++
		}
		if run.Status != RunStatusSucceeded && run.Status != RunStatusFailed {
			continue
		}
		finishedAt := run.FinishedAt
		if finishedAt == nil {
			finishedAt = startedAt
		}
		if finishedAt == nil || finishedAt.Before(cutoff) {
			continue
		}
		judged++
		if run.Status == RunStatusSucceeded {
			succeeded++
		}
	}
	health.SuccessRateSample = judged
	if judged > 0 {
		rate := float64(succeeded) / float64(judged)
		health.SuccessRate = &rate
	}
	for _, run := range h.Runs {
		if run.Backfill == nil {
			continue
		}
		health.LastBackfill = &BackfillSummary{
			BackfillID:      run.Backfill.BackfillID,
			Status:          run.Backfill.Status,
			WindowStart:     cloneRunTime(run.Backfill.WindowStart),
			WindowEnd:       cloneRunTime(run.Backfill.WindowEnd),
			ProgressPercent: run.Backfill.Progress.Percent,
			Note:            run.Backfill.Note,
			Evidence:        run.Backfill.Evidence,
		}
		break
	}
	return health
}

// runSuccessStats 计算“截至最新一次运行”的最近成功时间与连续失败次数。
// 规则：running / queued 不打断统计；succeeded 终止统计；cancelled / skipped 终止但不算失败。
func runSuccessStats(runs []PipelineRun) (*time.Time, int) {
	var lastSuccess *time.Time
	streak := 0
	counting := true
	for _, run := range runs {
		switch run.Status {
		case RunStatusSucceeded:
			if lastSuccess == nil && run.FinishedAt != nil {
				lastSuccess = cloneRunTime(run.FinishedAt)
			}
			counting = false
		case RunStatusFailed:
			if counting {
				streak++
			}
		case RunStatusCancelled, RunStatusSkipped:
			counting = false
		}
	}
	return lastSuccess, streak
}

func (h *pipelineRunHistory) summaries(query RunsQuery) []PipelineRunSummary {
	items := make([]PipelineRunSummary, 0, query.Limit)
	for _, run := range h.Runs {
		if len(query.Statuses) > 0 {
			matched := false
			for _, status := range query.Statuses {
				if run.Status == status {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		items = append(items, PipelineRunSummary{
			RunID:          run.RunID,
			PipelineID:     run.PipelineID,
			PipelineName:   run.PipelineName,
			Trigger:        run.Trigger,
			Status:         run.Status,
			QueuedAt:       cloneRunTime(run.QueuedAt),
			StartedAt:      cloneRunTime(run.StartedAt),
			FinishedAt:     cloneRunTime(run.FinishedAt),
			DurationMs:     run.DurationMs,
			InputRows:      run.InputRows,
			OutputRows:     run.OutputRows,
			AttemptCount:   run.AttemptCount,
			TaskCount:      len(run.TaskRuns),
			FailureSummary: run.FailureSummary,
			HasBackfill:    run.Backfill != nil,
		})
		if len(items) >= query.Limit {
			break
		}
	}
	return items
}

func describeStatusFilter(statuses []RunStatus) string {
	if len(statuses) == 0 {
		return "all"
	}
	labels := make([]string, 0, len(statuses))
	for _, status := range statuses {
		labels = append(labels, string(status))
	}
	return strings.Join(labels, ",")
}

// ---------------------------------------------------------------------------
// 失败日志
// ---------------------------------------------------------------------------

func runFailureLogs(run PipelineRun) []RunFailureLog {
	logs := make([]RunFailureLog, 0)
	for _, attempt := range run.Attempts {
		if attempt.Status != RunStatusFailed {
			continue
		}
		if strings.TrimSpace(attempt.ErrorMessage) == "" && len(attempt.LogExcerpt) == 0 {
			continue
		}
		logs = append(logs, RunFailureLog{
			Scope:     "attempt",
			AttemptID: attempt.AttemptID,
			Level:     "ERROR",
			Message:   strings.TrimSpace(attempt.ErrorCode + " " + attempt.ErrorMessage),
			Lines:     cloneRunStrings(attempt.LogExcerpt),
			Evidence:  demoRunsEvidence("失败日志 · " + attempt.AttemptID),
		})
	}
	for _, task := range run.TaskRuns {
		if len(task.FailureLog) == 0 {
			continue
		}
		logs = append(logs, RunFailureLog{
			Scope:    "task",
			TaskID:   task.TaskID,
			Level:    "ERROR",
			Message:  task.Name,
			Lines:    cloneRunStrings(task.FailureLog),
			Evidence: demoRunsEvidence("失败日志 · " + task.TaskID),
		})
	}
	return logs
}

// ---------------------------------------------------------------------------
// 工具函数
// ---------------------------------------------------------------------------

func dedupeRunIDs(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	return out
}

func cloneRunStrings(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	return append([]string{}, values...)
}

func cloneRunTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

// demoRunsEvidence 构造运行域统一证据：来源固定为内置运行演示数据，
// 没有真实观测时间，全部标记为估算，并写明保留范围。
func demoRunsEvidence(window string) EvidenceMeta {
	return DemoEvidence(
		"内置运行演示数据",
		window,
		WithRetention("仅在演示环境有效 · 未连接真实调度器"),
	)
}

// ---------------------------------------------------------------------------
// 演示运行历史
//
// 5 条既有链路各有运行历史，形态互不相同：
//   - pl-orders：全部成功，多次自动调度，含 6 任务 DAG（并行分支 + 关键路径）与已完成回填；
//   - pl-events：一次运行经历 Attempt 1 失败后 Attempt 2 成功，含失败日志与明确重试原因；
//   - pl-inventory：当前有 1 条 running 运行，任务部分完成，含回填进行中；
//   - pl-payment：最近连续 2 次失败，并有一条 cancelled 运行带 skipped 任务；
//   - pl-archive：已暂停链路，只有历史成功运行与一条被拒绝的回填。
// ---------------------------------------------------------------------------

// demoTaskSpec 是任务实例的声明式描述；开始/结束时间由依赖关系推导。
type demoTaskSpec struct {
	ID         string
	Name       string
	DependsOn  []string
	DurationMs int64
	Input      string
	Output     string
	InputRows  int64
	OutputRows int64
	Status     RunStatus
	Attempt    int
	SkipReason string
	FailureLog []string
}

// demoRunInput 是演示运行的声明式描述。
type demoRunInput struct {
	RunID          string
	Trigger        RunTrigger
	Status         RunStatus
	StartOffset    time.Duration
	DurationMs     int64
	InputRows      int64
	OutputRows     int64
	InputBytes     int64
	OutputBytes    int64
	InputSnapshot  string
	OutputSnapshot string
	Partitions     []string
	Tasks          []TaskRun
	Attempts       []RunAttempt
	Backfill       *Backfill
	Resources      RunResourceUsage
	FailureSummary string
}

func makeDemoRun(now time.Time, input demoRunInput) PipelineRun {
	start := now.Add(input.StartOffset).UTC()
	run := PipelineRun{
		RunID:          input.RunID,
		Trigger:        input.Trigger,
		Status:         input.Status,
		QueuedAt:       demoTime(now, input.StartOffset-8*time.Second),
		DurationMs:     input.DurationMs,
		InputRows:      input.InputRows,
		OutputRows:     input.OutputRows,
		InputBytes:     input.InputBytes,
		OutputBytes:    input.OutputBytes,
		InputSnapshot:  input.InputSnapshot,
		OutputSnapshot: input.OutputSnapshot,
		Partitions:     cloneRunStrings(input.Partitions),
		FailureSummary: input.FailureSummary,
		Resources:      input.Resources,
		Attempts:       input.Attempts,
		TaskRuns:       input.Tasks,
		Backfill:       input.Backfill,
		Evidence:       demoRunsEvidence("运行详情 · " + input.RunID),
	}
	if input.Status != RunStatusQueued {
		started := start
		run.StartedAt = &started
	}
	if input.Status.Terminal() {
		finished := start.Add(time.Duration(input.DurationMs) * time.Millisecond)
		run.FinishedAt = &finished
	}
	return run
}

func demoRunResources(parallelism int, slotSeconds, peakMemoryMiB int64, cpuCoreSeconds float64, shuffleBytes int64) RunResourceUsage {
	return RunResourceUsage{
		Parallelism:    parallelism,
		SlotSeconds:    slotSeconds,
		CPUCoreSeconds: cpuCoreSeconds,
		PeakMemoryMiB:  peakMemoryMiB,
		ShuffleBytes:   shuffleBytes,
		Note:           "资源用量来自内置演示编排；成本归集属于步骤 14，本步骤不展示费用估算。",
		Evidence:       demoRunsEvidence("资源用量 · 演示编排"),
	}
}

func demoRunAttempt(attemptID string, index int, status RunStatus, start time.Time, durationMs int64, retryReason, errorCode, errorMessage string, logExcerpt []string) RunAttempt {
	attempt := RunAttempt{
		AttemptID:    attemptID,
		Index:        index,
		Status:       status,
		RetryReason:  strings.TrimSpace(retryReason),
		DurationMs:   durationMs,
		ErrorCode:    errorCode,
		ErrorMessage: errorMessage,
		LogExcerpt:   cloneRunStrings(logExcerpt),
		Evidence:     demoRunsEvidence("Attempt 记录 · " + attemptID),
	}
	switch status {
	case RunStatusQueued:
	case RunStatusRunning:
		started := start
		attempt.StartedAt = &started
	default:
		started := start
		finished := start.Add(time.Duration(durationMs) * time.Millisecond)
		attempt.StartedAt = &started
		attempt.FinishedAt = &finished
	}
	return attempt
}

func buildDemoTasks(start time.Time, specs []demoTaskSpec, scale float64) []TaskRun {
	if scale <= 0 {
		scale = 1
	}
	tasks := make([]TaskRun, 0, len(specs))
	for _, spec := range specs {
		status := spec.Status
		if status == "" {
			status = RunStatusSucceeded
		}
		attempt := spec.Attempt
		if attempt <= 0 {
			attempt = 1
		}
		duration := int64(float64(spec.DurationMs) * scale)
		tasks = append(tasks, TaskRun{
			TaskID:     spec.ID,
			Name:       spec.Name,
			Status:     status,
			DurationMs: duration,
			Input:      spec.Input,
			Output:     spec.Output,
			InputRows:  spec.InputRows,
			OutputRows: spec.OutputRows,
			DependsOn:  cloneRunStrings(spec.DependsOn),
			Attempt:    attempt,
			FailureLog: cloneRunStrings(spec.FailureLog),
			SkipReason: spec.SkipReason,
			Evidence:   demoRunsEvidence("任务实例元数据 · " + spec.ID),
		})
	}
	return scheduleDemoTaskTimes(start, tasks)
}

// scheduleDemoTaskTimes 按依赖关系推导任务开始/结束时间：
// 任务开始 = 所有依赖结束时间的最大值，并行分支因此共享同一个开始时刻。
func scheduleDemoTaskTimes(base time.Time, tasks []TaskRun) []TaskRun {
	index := map[string]TaskRun{}
	for _, task := range tasks {
		index[task.TaskID] = task
	}
	ends := map[string]time.Time{}
	visiting := map[string]bool{}
	var resolve func(id string) time.Time
	resolve = func(id string) time.Time {
		if end, ok := ends[id]; ok {
			return end
		}
		task, ok := index[id]
		if !ok {
			return base
		}
		if visiting[id] {
			// 演示数据不应成环；防御性回退，避免无限递归。
			return base
		}
		visiting[id] = true
		start := base
		for _, dependency := range task.DependsOn {
			if dependencyEnd := resolve(dependency); dependencyEnd.After(start) {
				start = dependencyEnd
			}
		}
		delete(visiting, id)
		end := start
		if task.Status != RunStatusQueued && task.Status != RunStatusSkipped {
			started := start
			updated := index[id]
			updated.StartedAt = &started
			end = started.Add(time.Duration(task.DurationMs) * time.Millisecond)
			if task.Status != RunStatusRunning {
				finished := end
				updated.FinishedAt = &finished
			}
			index[id] = updated
		}
		ends[id] = end
		return end
	}
	for _, task := range tasks {
		resolve(task.TaskID)
	}
	out := make([]TaskRun, 0, len(tasks))
	for _, task := range tasks {
		out = append(out, index[task.TaskID])
	}
	return out
}

func decoratePipelineRunHistory(history *pipelineRunHistory) {
	for index := range history.Runs {
		run := &history.Runs[index]
		run.PipelineID = history.PipelineID
		run.PipelineName = history.PipelineName
		run.OutputAssetID = history.OutputAssetID
		run.ScheduleState = history.ScheduleState
		run.NextRunAt = cloneRunTime(history.NextRunAt)
		run.AttemptCount = len(run.Attempts)
		run.LastSuccessAt, run.ConsecutiveFailures = runSuccessStats(history.Runs[index:])
	}
}

func demoRunHistory(now time.Time) map[string]*pipelineRunHistory {
	histories := []*pipelineRunHistory{
		demoOrderRunHistory(now),
		demoEventRunHistory(now),
		demoInventoryRunHistory(now),
		demoPaymentRunHistory(now),
		demoArchiveRunHistory(now),
	}
	out := make(map[string]*pipelineRunHistory, len(histories))
	for _, history := range histories {
		decoratePipelineRunHistory(history)
		out[history.PipelineID] = history
	}
	return out
}

// --- 任务模板 -------------------------------------------------------------

func orderTaskRuns(start time.Time, scale float64, rows int64) []TaskRun {
	validated := rows - rows/1000
	return buildDemoTasks(start, []demoTaskSpec{
		{ID: "task-extract-orders", Name: "从 PostgreSQL 抽取订单变更", DurationMs: 12_000,
			Input: "postgres_trade.public.orders", Output: "staging.orders_extract", InputRows: rows, OutputRows: rows},
		{ID: "task-validate-schema", Name: "校验订单 Schema 兼容性", DependsOn: []string{"task-extract-orders"}, DurationMs: 6_000,
			Input: "staging.orders_extract", Output: "staging.orders_validated", InputRows: rows, OutputRows: validated},
		{ID: "task-write-iceberg", Name: "写入 Iceberg 订单表", DependsOn: []string{"task-validate-schema"}, DurationMs: 18_000,
			Input: "staging.orders_validated", Output: "lakeview.ods.fact_orders", InputRows: validated, OutputRows: validated - rows/100000},
		{ID: "task-compact-files", Name: "压缩 Iceberg 小文件", DependsOn: []string{"task-write-iceberg"}, DurationMs: 9_000,
			Input: "lakeview.ods.fact_orders", Output: "lakeview.ods.fact_orders（压缩后文件）"},
		{ID: "task-publish-snapshot", Name: "发布 Iceberg 快照", DependsOn: []string{"task-write-iceberg"}, DurationMs: 5_000,
			Input: "lakeview.ods.fact_orders", Output: "Iceberg snapshot 已提交"},
		{ID: "task-update-catalog", Name: "更新 Catalog 指针", DependsOn: []string{"task-compact-files", "task-publish-snapshot"}, DurationMs: 4_000,
			Input: "Iceberg snapshot", Output: "catalog.orders.current_snapshot"},
	}, scale)
}

func eventTaskRuns(start time.Time, scale float64, rows int64, variant string) []TaskRun {
	writeStatus := RunStatusSucceeded
	writeAttempt := 1
	writeFailure := []string{}
	registerStatus := RunStatusSucceeded
	registerSkip := ""
	switch variant {
	case "retry":
		writeAttempt = 2
		writeFailure = []string{
			"16:58:42 WARN  sink-events → Iceberg：Checkpoint 47 触发 30s 超时，事务未提交",
			"16:58:43 ERROR task-write-events：attempt 1 失败，回滚未提交的 Sink 事务",
			"16:59:02 INFO  task-write-events：attempt 2 使用相同 checkpoint 重试，offset 回退到 8_821_104",
		}
	case "failed":
		writeStatus = RunStatusFailed
		writeFailure = []string{
			"16:42:10 ERROR task-write-events：Kafka 分区 events_raw-3 在 30s 内未完成重平衡",
			"16:42:10 WARN  consumer-group lv-events 的订阅状态未知，已停止写入",
		}
		registerStatus = RunStatusSkipped
		registerSkip = "上游 task-write-events 失败，Schema 注册未执行"
	}
	return buildDemoTasks(start, []demoTaskSpec{
		{ID: "task-read-kafka", Name: "读取 Kafka 事件流", DurationMs: 10_000,
			Input: "kafka.events_raw", Output: "staging.events_raw", InputRows: rows, OutputRows: rows},
		{ID: "task-parse-events", Name: "解析事件 Schema", DependsOn: []string{"task-read-kafka"}, DurationMs: 7_000,
			Input: "staging.events_raw", Output: "staging.events_parsed", InputRows: rows, OutputRows: rows - rows/2000},
		{ID: "task-write-events", Name: "写入 Iceberg 事件表", DependsOn: []string{"task-parse-events"}, DurationMs: 18_000,
			Input: "staging.events_parsed", Output: "lakeview.dwd.user_events", InputRows: rows, OutputRows: rows - rows/2000,
			Status: writeStatus, Attempt: writeAttempt, FailureLog: writeFailure},
		{ID: "task-register-schema", Name: "注册事件 Schema 版本", DependsOn: []string{"task-write-events"}, DurationMs: 3_000,
			Input: "lakeview.dwd.user_events", Output: "schema-registry.user_events:v24",
			Status: registerStatus, SkipReason: registerSkip},
	}, scale)
}

func inventoryTaskRuns(start time.Time, runningElapsedMs int64, variant string) []TaskRun {
	mergeStatus := RunStatusRunning
	mergeDuration := runningElapsedMs
	computeStatus := RunStatusQueued
	computeDuration := int64(0)
	refreshStatus := RunStatusQueued
	refreshDuration := int64(0)
	if variant == "succeeded" {
		mergeStatus = RunStatusSucceeded
		mergeDuration = 22_000
		computeStatus = RunStatusSucceeded
		computeDuration = 5_000
		refreshStatus = RunStatusSucceeded
		refreshDuration = 7_000
	}
	return buildDemoTasks(start, []demoTaskSpec{
		{ID: "task-snapshot-mysql", Name: "读取 MySQL 库存快照", DurationMs: 6_000,
			Input: "wms.inventory_snapshot", Output: "staging.inventory_snapshot", InputRows: 318_000, OutputRows: 318_000},
		{ID: "task-validate-sku", Name: "校验 SKU 与仓库编码", DependsOn: []string{"task-snapshot-mysql"}, DurationMs: 4_000,
			Input: "staging.inventory_snapshot", Output: "staging.inventory_validated", InputRows: 318_000, OutputRows: 316_880},
		{ID: "task-merge-inventory", Name: "合并库存变更", DependsOn: []string{"task-validate-sku"}, DurationMs: mergeDuration,
			Input: "staging.inventory_validated", Output: "lakeview.dwd.inventory_snapshot", InputRows: 316_880, OutputRows: 302_400,
			Status: mergeStatus},
		{ID: "task-compute-reservations", Name: "计算仓库锁定数量", DependsOn: []string{"task-validate-sku"}, DurationMs: computeDuration,
			Input: "staging.inventory_validated", Output: "staging.inventory_reserved", InputRows: 316_880, OutputRows: 302_400,
			Status: computeStatus},
		{ID: "task-refresh-starrocks", Name: "刷新 StarRocks 库存表", DependsOn: []string{"task-merge-inventory", "task-compute-reservations"}, DurationMs: refreshDuration,
			Input: "lakeview.dwd.inventory_snapshot", Output: "starrocks.inventory_snapshot", InputRows: 302_400, OutputRows: 302_400,
			Status: refreshStatus},
	}, 1)
}

func paymentTaskRuns(start time.Time, scale float64, rows int64, variant string) []TaskRun {
	reconcileStatus := RunStatusSucceeded
	reconcileLog := []string{}
	skipPublish := ""
	skipNotify := ""
	publishStatus := RunStatusSucceeded
	notifyStatus := RunStatusSucceeded
	switch variant {
	case "failed":
		reconcileStatus = RunStatusFailed
		reconcileLog = []string{
			"16:56:12 ERROR task-reconcile-payment：StarRocks FE 拒绝写入 finance.payment_wide_olap",
			"16:56:12 WARN  FE 返回 STATS_STALE：统计信息过期期间禁止覆盖写入",
		}
		publishStatus = RunStatusSkipped
		notifyStatus = RunStatusSkipped
		skipPublish = "上游 task-reconcile-payment 失败，未执行"
		skipNotify = "对账失败，未向财务发送清结算通知"
	case "cancelled":
		reconcileStatus = RunStatusCancelled
		publishStatus = RunStatusSkipped
		notifyStatus = RunStatusSkipped
		skipPublish = "运行被人工取消，发布任务未执行"
		skipNotify = "对账差异 3 笔待财务确认，通知已暂缓"
	}
	return buildDemoTasks(start, []demoTaskSpec{
		{ID: "task-load-settlement", Name: "读取清结算文件", DurationMs: 18_000,
			Input: "s3://lakeview-settlement/settlement_20261203.parquet", Output: "staging.settlement", InputRows: rows, OutputRows: rows},
		{ID: "task-validate-settlement", Name: "校验清结算金额与币种", DependsOn: []string{"task-load-settlement"}, DurationMs: 9_000,
			Input: "staging.settlement", Output: "staging.settlement_validated", InputRows: rows, OutputRows: rows - rows/5000},
		{ID: "task-reconcile-payment", Name: "对账并生成支付宽表", DependsOn: []string{"task-validate-settlement"}, DurationMs: 36_000,
			Input: "staging.settlement_validated", Output: "lakeview.dws.payment_wide", InputRows: rows, OutputRows: rows - rows/5000,
			Status: reconcileStatus, FailureLog: reconcileLog},
		{ID: "task-publish-wide-table", Name: "发布 StarRocks 宽表", DependsOn: []string{"task-reconcile-payment"}, DurationMs: 7_000,
			Input: "lakeview.dws.payment_wide", Output: "starrocks.finance.payment_wide_olap", Status: publishStatus, SkipReason: skipPublish},
		{ID: "task-notify-finance", Name: "通知财务清结算结果", DependsOn: []string{"task-publish-wide-table"}, DurationMs: 2_000,
			Input: "starrocks.finance.payment_wide_olap", Output: "财务通知队列", Status: notifyStatus, SkipReason: skipNotify},
	}, scale)
}

func archiveTaskRuns(start time.Time, scale float64) []TaskRun {
	return buildDemoTasks(start, []demoTaskSpec{
		{ID: "task-scan-oracle", Name: "扫描 Oracle 历史订单", DurationMs: 120_000,
			Input: "oracle.orders_history", Output: "staging.archive_orders", InputRows: 42_800_000, OutputRows: 42_800_000},
		{ID: "task-write-archive", Name: "写入归档 Iceberg 表", DependsOn: []string{"task-scan-oracle"}, DurationMs: 85_000,
			Input: "staging.archive_orders", Output: "iceberg.archive.orders_history", InputRows: 42_800_000, OutputRows: 42_760_000},
		{ID: "task-verify-checksum", Name: "校验归档校验和", DependsOn: []string{"task-write-archive"}, DurationMs: 12_000,
			Input: "iceberg.archive.orders_history", Output: "checksum-report.json"},
	}, scale)
}

// --- 回填模板 -------------------------------------------------------------

func demoBackfill(backfillID, pipelineID, runID string, windowStart, windowEnd time.Time, status BackfillStatus, covered int, mode BackfillWriteMode, idempotencyKey string, estimatedRows int64, dedupeColumns []string, note string) *Backfill {
	partitions := runPartitionNames(windowStart, windowEnd)
	total := len(partitions)
	if covered > total {
		covered = total
	}
	if covered < 0 {
		covered = 0
	}
	coveredPartitions := partitions[:covered]
	pendingPartitions := partitions[covered:]
	percent := 0.0
	if total > 0 {
		percent = float64(covered) / float64(total) * 100
		percent = float64(int64(percent*10+0.5)) / 10
	}
	writtenRows := int64(0)
	if total > 0 {
		writtenRows = int64(float64(estimatedRows) * float64(covered) / float64(total))
	}
	modeLabel := "覆盖写入"
	description := "以幂等键 + 分区覆盖写入：同一分区重复回填会覆盖该分区，不会追加重复行。"
	if mode == BackfillWriteAppend {
		modeLabel = "追加写入"
		description = "以幂等键 + 去重列追加写入：重复提交会按键去重，仍可能产生重复行，需要下游去重。"
	}
	return &Backfill{
		BackfillID:  backfillID,
		PipelineID:  pipelineID,
		RunID:       runID,
		WindowStart: cloneRunTime(&windowStart),
		WindowEnd:   cloneRunTime(&windowEnd),
		InputParameters: map[string]string{
			"source":         "内置演示编排",
			"maxParallelism": "4",
			"retryOnFailure": "true",
			"dryRun":         "false",
		},
		Progress: BackfillProgress{
			CoveredPartitionCount: covered,
			TotalPartitionCount:   total,
			CoveredRows:           writtenRows,
			EstimatedTotalRows:    estimatedRows,
			Percent:               percent,
		},
		CoveredPartitions: coveredPartitions,
		PendingPartitions: pendingPartitions,
		Guard: BackfillGuard{
			IdempotencyKey:         idempotencyKey,
			WriteMode:              mode,
			WriteModeLabel:         modeLabel,
			DedupeColumns:          cloneRunStrings(dedupeColumns),
			DuplicateWritesBlocked: true,
			Description:            description,
		},
		EstimatedAffectedRows: estimatedRows,
		Status:                status,
		Note:                  note,
		Evidence:              demoRunsEvidence("回填记录 · " + backfillID),
	}
}

// --- 链路运行历史 ---------------------------------------------------------

func demoOrderRunHistory(now time.Time) *pipelineRunHistory {
	build := func(runID string, trigger RunTrigger, offset time.Duration, durationMs int64, rows, bytesIn, bytesOut int64, scale float64, outputSnapshot string, partitions []string, backfill *Backfill) PipelineRun {
		start := now.Add(offset).UTC()
		return makeDemoRun(now, demoRunInput{
			RunID: runID, Trigger: trigger, Status: RunStatusSucceeded,
			StartOffset: offset, DurationMs: durationMs,
			InputRows: rows, OutputRows: rows - rows/1000,
			InputBytes: bytesIn, OutputBytes: bytesOut,
			InputSnapshot:  "postgres_trade.public.orders@wal-8842136",
			OutputSnapshot: outputSnapshot,
			Partitions:     partitions,
			Tasks:          orderTaskRuns(start, scale, rows),
			Attempts: []RunAttempt{
				demoRunAttempt(runID+"-a1", 1, RunStatusSucceeded, start, durationMs, "", "", "", nil),
			},
			Backfill:  backfill,
			Resources: demoRunResources(8, 416, 18_432, 118.4, 2_684_000_000),
		})
	}
	backfillStart := now.Add(-50 * time.Hour).UTC()
	backfillEnd := now.Add(-48 * time.Hour).UTC()
	runs := []PipelineRun{
		build("run-orders-20261203-1730", RunTriggerSchedule, -14*time.Minute, 52_000, 4_281_600, 8_642_000_000, 7_915_000_000, 1.06,
			"lakeview.ods.fact_orders@841902761", []string{"dt=20261203/hour=17"}, nil),
		build("run-orders-20261203-1715", RunTriggerSchedule, -29*time.Minute, 44_000, 3_950_400, 7_980_000_000, 7_302_000_000, 0.9,
			"lakeview.ods.fact_orders@841902128", []string{"dt=20261203/hour=17"}, nil),
		build("run-orders-20261203-1700", RunTriggerAPI, -44*time.Minute, 47_000, 4_102_880, 8_281_000_000, 7_588_000_000, 0.96,
			"lakeview.ods.fact_orders@841901504", []string{"dt=20261203/hour=17"}, nil),
		build("run-orders-20261203-1645", RunTriggerSchedule, -59*time.Minute, 48_000, 3_884_120, 7_846_000_000, 7_184_000_000, 0.98,
			"lakeview.ods.fact_orders@841900886", []string{"dt=20261203/hour=16"}, nil),
		build("run-orders-20261203-1630", RunTriggerManual, -74*time.Minute, 41_000, 3_762_000, 7_604_000_000, 6_958_000_000, 0.84,
			"lakeview.ods.fact_orders@841900211", []string{"dt=20261203/hour=16"}, nil),
		build("run-orders-20261201-backfill", RunTriggerSchedule, -48*time.Hour, 3_420_000, 3_420_600, 6_910_000_000, 6_325_000_000, 1.0,
			"lakeview.ods.fact_orders@841764012", runPartitionNames(backfillStart, backfillEnd),
			demoBackfill("bf-orders-20261201", "pl-orders", "run-orders-20261201-backfill",
				backfillStart, backfillEnd, BackfillStatusCompleted, 2, BackfillWriteOverwrite,
				"bf-orders-20261201-epoch", 3_420_600, []string{"order_id", "event_time"},
				"回填最近两个小时的订单分区，已全部覆盖并提交新快照。")),
	}
	return &pipelineRunHistory{
		PipelineID:    "pl-orders",
		PipelineName:  "交易订单实时入湖",
		OutputAssetID: "orders",
		ScheduleState: RunScheduleScheduled,
		NextRunAt:     demoTime(now, 6*time.Minute),
		Runs:          runs,
	}
}

func demoEventRunHistory(now time.Time) *pipelineRunHistory {
	success := func(runID string, offset time.Duration, durationMs int64, rows, bytesIn, bytesOut int64, outputSnapshot string) PipelineRun {
		start := now.Add(offset).UTC()
		return makeDemoRun(now, demoRunInput{
			RunID: runID, Trigger: RunTriggerSchedule, Status: RunStatusSucceeded,
			StartOffset: offset, DurationMs: durationMs,
			InputRows: rows, OutputRows: rows - rows/2000,
			InputBytes: bytesIn, OutputBytes: bytesOut,
			InputSnapshot:  "kafka.events_raw@offset-8821104",
			OutputSnapshot: outputSnapshot,
			Partitions:     []string{"dt=20261203/hour=17"},
			Tasks:          eventTaskRuns(start, 1, rows, "normal"),
			Attempts: []RunAttempt{
				demoRunAttempt(runID+"-a1", 1, RunStatusSucceeded, start, durationMs, "", "", "", nil),
			},
			Resources: demoRunResources(12, 348, 26_624, 96.2, 1_842_000_000),
		})
	}
	retryStart := now.Add(-22 * time.Minute).UTC()
	retryRun := makeDemoRun(now, demoRunInput{
		RunID: "run-events-20261203-1720", Trigger: RunTriggerSchedule, Status: RunStatusSucceeded,
		StartOffset: -22 * time.Minute, DurationMs: 120_000,
		InputRows: 6_842_000, OutputRows: 6_838_579,
		InputBytes: 4_210_000_000, OutputBytes: 3_982_000_000,
		InputSnapshot:  "kafka.events_raw@offset-8821104",
		OutputSnapshot: "lakeview.dwd.user_events@903118472",
		Partitions:     []string{"dt=20261203/hour=17"},
		Tasks:          eventTaskRuns(retryStart, 1, 6_842_000, "retry"),
		Attempts: []RunAttempt{
			demoRunAttempt("run-events-20261203-1720-a1", 1, RunStatusFailed, retryStart, 60_000, "", "CHECKPOINT_TIMEOUT",
				"Checkpoint 47 在 30 秒超时阈值内未完成，Sink 事务未提交", []string{
					"16:58:42 WARN  checkpoint 47 触发 30s 超时",
					"16:58:43 ERROR attempt 1 失败：未提交的事务已回滚",
				}),
			demoRunAttempt("run-events-20261203-1720-a2", 2, RunStatusSucceeded, retryStart.Add(61*time.Second), 59_000,
				"Attempt 1 的 Checkpoint 超时导致状态未确认；按 exactly-once 保护回退到 offset 8_821_104 后重试",
				"", "", nil),
		},
		FailureSummary: "Attempt 1 Checkpoint 超时；Attempt 2 回退 offset 后重试成功",
		Resources:      demoRunResources(12, 612, 28_160, 172.8, 2_146_000_000),
	})
	failedStart := now.Add(-102 * time.Minute).UTC()
	failedRun := makeDemoRun(now, demoRunInput{
		RunID: "run-events-20261203-1600", Trigger: RunTriggerSchedule, Status: RunStatusFailed,
		StartOffset: -102 * time.Minute, DurationMs: 38_000,
		InputRows: 5_120_000, OutputRows: 0,
		InputBytes: 3_180_000_000, OutputBytes: 0,
		InputSnapshot:  "kafka.events_raw@offset-8809552",
		OutputSnapshot: "",
		Partitions:     []string{"dt=20261203/hour=16"},
		Tasks:          eventTaskRuns(failedStart, 1, 5_120_000, "failed"),
		Attempts: []RunAttempt{
			demoRunAttempt("run-events-20261203-1600-a1", 1, RunStatusFailed, failedStart, 38_000, "", "KAFKA_REBALANCE_TIMEOUT",
				"Kafka 分区 events_raw-3 在 30 秒内未完成重平衡，消费组状态未知", []string{
					"16:41:09 INFO  consumer-group lv-events 触发重平衡",
					"16:41:39 ERROR 分区 events_raw-3 未在 30s 内完成分配",
					"16:41:40 WARN  已停止写入，等待下一调度周期",
				}),
		},
		FailureSummary: "Kafka 重平衡超时，本次运行未写入任何数据",
		Resources:      demoRunResources(12, 142, 21_504, 38.4, 0),
	})
	runs := []PipelineRun{
		retryRun,
		success("run-events-20261203-1705", -37*time.Minute, 164_000, 6_120_400, 3_764_000_000, 3_561_000_000, "lakeview.dwd.user_events@903116904"),
		success("run-events-20261203-1650", -52*time.Minute, 158_000, 5_984_200, 3_681_000_000, 3_482_000_000, "lakeview.dwd.user_events@903115220"),
		failedRun,
	}
	runningBackfillStart := now.Add(-30 * time.Hour).UTC()
	runningBackfillEnd := now.Add(-6 * time.Hour).UTC()
	runs[1].Backfill = demoBackfill("bf-events-20261202", "pl-events", runs[1].RunID,
		runningBackfillStart, runningBackfillEnd, BackfillStatusRunning, 12, BackfillWriteOverwrite,
		"bf-events-20261202-epoch", 6_120_400, []string{"event_id"},
		"回填最近 24 小时的事件分区；已覆盖 12/24 小时，剩余分区仍在执行。")
	return &pipelineRunHistory{
		PipelineID:    "pl-events",
		PipelineName:  "用户行为流式同步",
		OutputAssetID: "events",
		ScheduleState: RunScheduleScheduled,
		NextRunAt:     demoTime(now, 3*time.Minute),
		Runs:          runs,
	}
}

func demoInventoryRunHistory(now time.Time) *pipelineRunHistory {
	success := func(runID string, trigger RunTrigger, offset time.Duration, durationMs int64, rows int64) PipelineRun {
		start := now.Add(offset).UTC()
		return makeDemoRun(now, demoRunInput{
			RunID: runID, Trigger: trigger, Status: RunStatusSucceeded,
			StartOffset: offset, DurationMs: durationMs,
			InputRows: rows, OutputRows: rows - 1_120,
			InputBytes: 742_000_000, OutputBytes: 712_000_000,
			InputSnapshot:  "wms.inventory_snapshot@binlog-2291044",
			OutputSnapshot: "lakeview.dwd.inventory_snapshot@772640115",
			Partitions:     []string{"dt=20261203/hour=17"},
			Tasks:          inventoryTaskRuns(start, 0, "succeeded"),
			Attempts: []RunAttempt{
				demoRunAttempt(runID+"-a1", 1, RunStatusSucceeded, start, durationMs, "", "", "", nil),
			},
			Resources: demoRunResources(4, 96, 8_192, 24.8, 214_000_000),
		})
	}
	runningStart := now.Add(-4 * time.Minute).UTC()
	running := makeDemoRun(now, demoRunInput{
		RunID: "run-inventory-20261203-1725", Trigger: RunTriggerEvent, Status: RunStatusRunning,
		StartOffset: -4 * time.Minute, DurationMs: 240_000,
		InputRows: 318_000, OutputRows: 302_400,
		InputBytes: 742_000_000, OutputBytes: 686_000_000,
		InputSnapshot:  "wms.inventory_snapshot@binlog-2292860",
		OutputSnapshot: "",
		Partitions:     []string{"dt=20261203/hour=18"},
		Tasks:          inventoryTaskRuns(runningStart, 230_000, "running"),
		Attempts: []RunAttempt{
			demoRunAttempt("run-inventory-20261203-1725-a1", 1, RunStatusRunning, runningStart, 240_000, "", "", "", nil),
		},
		FailureSummary: "",
		Resources:      demoRunResources(4, 420, 9_216, 61.2, 268_000_000),
	})
	runs := []PipelineRun{
		running,
		success("run-inventory-20261203-1718", RunTriggerSchedule, -12*time.Minute, 58_000, 316_200),
		success("run-inventory-20261203-1703", RunTriggerSchedule, -27*time.Minute, 61_000, 322_400),
		success("run-inventory-20261203-1648", RunTriggerEvent, -42*time.Minute, 54_000, 308_800),
	}
	return &pipelineRunHistory{
		PipelineID:    "pl-inventory",
		PipelineName:  "库存变更镜像",
		OutputAssetID: "inventory",
		ScheduleState: RunScheduleScheduled,
		NextRunAt:     demoTime(now, 3*time.Minute),
		Runs:          runs,
	}
}

func demoPaymentRunHistory(now time.Time) *pipelineRunHistory {
	failed := func(runID string, offset time.Duration, rows int64, errorCode, errorMessage, summary string, logExcerpt []string) PipelineRun {
		start := now.Add(offset).UTC()
		return makeDemoRun(now, demoRunInput{
			RunID: runID, Trigger: RunTriggerSchedule, Status: RunStatusFailed,
			StartOffset: offset, DurationMs: 74_000,
			InputRows: rows, OutputRows: 0,
			InputBytes: rows * 2_860, OutputBytes: 0,
			InputSnapshot:  "s3://lakeview-settlement/settlement_20261203.parquet",
			OutputSnapshot: "",
			Partitions:     []string{"dt=20261203/hour=16"},
			Tasks:          paymentTaskRuns(start, 1, rows, "failed"),
			Attempts: []RunAttempt{
				demoRunAttempt(runID+"-a1", 1, RunStatusFailed, start, 74_000, "", errorCode, errorMessage, logExcerpt),
			},
			FailureSummary: summary,
			Resources:      demoRunResources(6, 384, 12_288, 74.4, 486_000_000),
		})
	}
	cancelledStart := now.Add(-78 * time.Minute).UTC()
	cancelled := makeDemoRun(now, demoRunInput{
		RunID: "run-payment-20261203-1625", Trigger: RunTriggerManual, Status: RunStatusCancelled,
		StartOffset: -78 * time.Minute, DurationMs: 41_000,
		InputRows: 980_000, OutputRows: 640_000,
		InputBytes: 2_802_000_000, OutputBytes: 1_984_000_000,
		InputSnapshot:  "s3://lakeview-settlement/settlement_20261203_16.parquet",
		OutputSnapshot: "lakeview.dws.payment_wide@918736500",
		Partitions:     []string{"dt=20261203/hour=16"},
		Tasks:          paymentTaskRuns(cancelledStart, 1, 980_000, "cancelled"),
		Attempts: []RunAttempt{
			demoRunAttempt("run-payment-20261203-1625-a1", 1, RunStatusCancelled, cancelledStart, 41_000, "", "", "", nil),
		},
		FailureSummary: "人工取消：对账差异 3 笔待财务确认，发布与通知任务被跳过",
		Resources:      demoRunResources(6, 246, 11_264, 42.6, 318_000_000),
	})
	successStart := now.Add(-26 * time.Hour).UTC()
	succeeded := makeDemoRun(now, demoRunInput{
		RunID: "run-payment-20261202-1510", Trigger: RunTriggerSchedule, Status: RunStatusSucceeded,
		StartOffset: -26 * time.Hour, DurationMs: 132_000,
		InputRows: 1_842_000, OutputRows: 1_841_300,
		InputBytes: 5_210_000_000, OutputBytes: 4_982_000_000,
		InputSnapshot:  "s3://lakeview-settlement/settlement_20261202.parquet",
		OutputSnapshot: "lakeview.dws.payment_wide@918712044",
		Partitions:     []string{"dt=20261202/hour=15"},
		Tasks:          paymentTaskRuns(successStart, 1.4, 1_842_000, "success"),
		Attempts: []RunAttempt{
			demoRunAttempt("run-payment-20261202-1510-a1", 1, RunStatusSucceeded, successStart, 132_000, "", "", "", nil),
		},
		Resources: demoRunResources(6, 792, 12_800, 148.2, 912_000_000),
	})
	runs := []PipelineRun{
		failed("run-payment-20261203-1710", -32*time.Minute, 1_284_000, "STARROCKS_STATS_STALE",
			"StarRocks FE 拒绝覆盖写入：finance.payment_wide_olap 处于 STATS_STALE 统计恢复窗口",
			"StarRocks 写入被拒绝：宽表统计信息过期，已跳过发布与通知",
			[]string{
				"16:52:31 INFO  task-reconcile-payment 开始对账，输入 1,284,000 行",
				"16:56:12 ERROR FE 返回 STATS_STALE，覆盖写入被拒绝",
				"16:56:13 WARN  task-publish-wide-table 与 task-notify-finance 已跳过",
			}),
		failed("run-payment-20261203-1655", -47*time.Minute, 1_190_000, "SETTLEMENT_FILE_MISSING",
			"清算对账文件 settlement_20261203_16.parquet 未到达，无法开始对账",
			"清算对账文件缺失，本次运行在读取阶段失败",
			[]string{
				"16:37:02 INFO  等待 s3://lakeview-settlement/settlement_20261203_16.parquet",
				"16:37:44 ERROR 对象不存在：ListObjects 返回 0 个匹配前缀",
			}),
		cancelled,
		succeeded,
	}
	awaitingStart := now.Add(-50 * time.Hour).UTC()
	awaitingEnd := now.Add(-26 * time.Hour).UTC()
	runs[0].Backfill = demoBackfill("bf-payment-20261203", "pl-payment", runs[0].RunID,
		awaitingStart, awaitingEnd, BackfillStatusAwaitingApproval, 0, BackfillWriteOverwrite,
		"bf-payment-20261203-epoch", 1_284_000, []string{"payment_id"},
		"回填最近 24 小时的清结算分区；需要财务确认对账差异后才能审批执行。")
	return &pipelineRunHistory{
		PipelineID:    "pl-payment",
		PipelineName:  "支付清结算宽表",
		OutputAssetID: "payment",
		ScheduleState: RunScheduleScheduled,
		NextRunAt:     demoTime(now, 1*time.Minute),
		Runs:          runs,
	}
}

func demoArchiveRunHistory(now time.Time) *pipelineRunHistory {
	success := func(runID string, offset time.Duration, rows int64, outputSnapshot string) PipelineRun {
		start := now.Add(offset).UTC()
		return makeDemoRun(now, demoRunInput{
			RunID: runID, Trigger: RunTriggerSchedule, Status: RunStatusSucceeded,
			StartOffset: offset, DurationMs: 217_000,
			InputRows: rows, OutputRows: rows - 40_000,
			InputBytes: 128_400_000_000, OutputBytes: 121_900_000_000,
			InputSnapshot:  "oracle.orders_history@scn-99120441",
			OutputSnapshot: outputSnapshot,
			Partitions:     []string{"dt=20261130"},
			Tasks:          archiveTaskRuns(start, 1),
			Attempts: []RunAttempt{
				demoRunAttempt(runID+"-a1", 1, RunStatusSucceeded, start, 217_000, "", "", "", nil),
			},
			Resources: demoRunResources(2, 434, 16_384, 48.6, 842_000_000),
		})
	}
	runs := []PipelineRun{
		success("run-archive-20261130", -72*time.Hour, 42_800_000, "iceberg.archive.orders_history@220418"),
		success("run-archive-20261123", -240*time.Hour, 41_200_000, "iceberg.archive.orders_history@219884"),
		success("run-archive-20261116", -408*time.Hour, 40_600_000, "iceberg.archive.orders_history@219302"),
	}
	rejectedStart := now.Add(-480 * time.Hour).UTC()
	rejectedEnd := now.Add(-432 * time.Hour).UTC()
	runs[2].Backfill = demoBackfill("bf-archive-20261116", "pl-archive", runs[2].RunID,
		rejectedStart, rejectedEnd, BackfillStatusRejected, 0, BackfillWriteOverwrite,
		"bf-archive-20261116-epoch", 40_600_000, []string{"order_id"},
		"回填申请被拒绝：归档表保留策略禁止覆盖早于保留窗口的快照。")
	return &pipelineRunHistory{
		PipelineID:    "pl-archive",
		PipelineName:  "历史订单归档",
		OutputAssetID: "archive",
		ScheduleState: RunSchedulePaused,
		NextRunAt:     nil,
		Runs:          runs,
	}
}
