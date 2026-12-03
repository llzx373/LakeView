package control

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// 辅助函数
// ---------------------------------------------------------------------------

func assertDemoRunsEvidence(t *testing.T, name string, meta EvidenceMeta) {
	t.Helper()
	if !meta.Valid() || meta.Origin != OriginDemo {
		t.Errorf("%s 必须是合法的 demo 证据：%+v", name, meta)
	}
	if meta.Source != "内置运行演示数据" {
		t.Errorf("%s 的 source 必须写明内置运行演示数据，得到 %q", name, meta.Source)
	}
	if meta.ObservedAt != nil {
		t.Errorf("%s 是演示数据，不能声明观测时间：%v", name, meta.ObservedAt)
	}
	if !meta.IsEstimate {
		t.Errorf("%s 的 isEstimate 必须为 true", name)
	}
	if strings.TrimSpace(meta.Window) == "" || strings.TrimSpace(meta.Retention) == "" {
		t.Errorf("%s 必须写明统计窗口与保留范围：%+v", name, meta)
	}
}

func runForTest(t *testing.T, state *State, runID string) PipelineRun {
	t.Helper()
	detail, err := state.RunDetail(runID)
	if err != nil {
		t.Fatalf("运行 %q 应存在：%v", runID, err)
	}
	return detail.Run
}

func httpGetRunJSON(t *testing.T, server *httptest.Server, path string) (int, []byte) {
	t.Helper()
	response, err := http.Get(server.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, body
}

func httpPostRunJSON(t *testing.T, server *httptest.Server, path, payload string) (*http.Response, []byte) {
	t.Helper()
	response, err := http.Post(server.URL+path, "application/json", strings.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	return response, body
}

// ---------------------------------------------------------------------------
// 运行列表与 limit / status 筛选
// ---------------------------------------------------------------------------

func TestRunListFiltersAndLimit(t *testing.T) {
	state := NewState()

	orders, err := state.PipelineRuns("pl-orders", RunsQuery{Limit: 3})
	if err != nil {
		t.Fatal(err)
	}
	if orders.State != DataStateCollected || len(orders.Items) != 3 {
		t.Fatalf("pl-orders 应返回 collected 且有 3 条运行：%+v", orders)
	}
	if orders.Items[0].RunID != "run-orders-20261203-1730" {
		t.Errorf("运行列表必须按新→旧排序，首条应为 run-orders-20261203-1730，得到 %q", orders.Items[0].RunID)
	}
	for _, item := range orders.Items {
		if item.Status != RunStatusSucceeded {
			t.Errorf("pl-orders 的演示运行应全部成功，得到 %q：%s", item.Status, item.RunID)
		}
		if item.TaskCount < 4 {
			t.Errorf("首条路径应至少包含 4 个任务，%s 只有 %d 个", item.RunID, item.TaskCount)
		}
	}
	assertDemoRunsEvidence(t, "list.evidence", orders.Evidence)

	failed, err := state.PipelineRuns("pl-payment", RunsQuery{Limit: MaxRunsLimit, Statuses: []RunStatus{RunStatusFailed}})
	if err != nil {
		t.Fatal(err)
	}
	if len(failed.Items) != 2 {
		t.Fatalf("pl-payment 应有 2 条失败运行，得到 %d", len(failed.Items))
	}
	for _, item := range failed.Items {
		if item.Status != RunStatusFailed || strings.TrimSpace(item.FailureSummary) == "" {
			t.Errorf("失败运行必须带状态与失败摘要：%+v", item)
		}
	}

	cancelled, err := state.PipelineRuns("pl-payment", RunsQuery{Limit: 10, Statuses: []RunStatus{RunStatusCancelled}})
	if err != nil {
		t.Fatal(err)
	}
	if len(cancelled.Items) != 1 || cancelled.Items[0].RunID != "run-payment-20261203-1625" {
		t.Fatalf("pl-payment 应有一条取消运行：%+v", cancelled.Items)
	}
	cancelledDetail, err := state.RunDetail(cancelled.Items[0].RunID)
	if err != nil {
		t.Fatal(err)
	}
	skipped := 0
	for _, task := range cancelledDetail.Run.TaskRuns {
		if task.Status == RunStatusSkipped {
			skipped++
			if strings.TrimSpace(task.SkipReason) == "" {
				t.Errorf("跳过任务必须写明原因：%+v", task)
			}
		}
	}
	if skipped != 2 {
		t.Errorf("取消运行应包含 2 个跳过任务，得到 %d", skipped)
	}

	empty, err := state.PipelineRuns("pl-orders", RunsQuery{Limit: 10, Statuses: []RunStatus{RunStatusFailed}})
	if err != nil {
		t.Fatal(err)
	}
	if empty.State != DataStateEmpty || len(empty.Items) != 0 {
		t.Fatalf("筛选后没有记录必须是 empty 而不是 collected：%+v", empty)
	}

	if _, err := state.PipelineRuns("missing", RunsQuery{Limit: 10}); !errors.Is(err, ErrRunPipelineUnknown) {
		t.Fatalf("未知链路应返回 ErrRunPipelineUnknown，得到 %v", err)
	}

	snapshot, err := state.CreatePipeline(PipelineDraft{Name: "临时链路", Source: "Kafka", Target: "Iceberg", Parallelism: 2, Checkpoint: "10s"})
	if err != nil {
		t.Fatal(err)
	}
	customID := snapshot.Pipelines[0].ID
	custom, err := state.PipelineRuns(customID, RunsQuery{Limit: 10})
	if err != nil {
		t.Fatalf("已存在但无运行历史的链路不应报错：%v", err)
	}
	if custom.State != DataStateNotCollected {
		t.Fatalf("没有运行历史必须是 not-collected，得到 %q", custom.State)
	}
	if len(custom.Items) != 0 || !strings.Contains(custom.Reason, "尚未采集") {
		t.Fatalf("not-collected 必须说明原因：%+v", custom)
	}
}

func TestParseRunsQuery(t *testing.T) {
	query, err := ParseRunsQuery("", "")
	if err != nil || query.Limit != DefaultRunsLimit || len(query.Statuses) != 0 {
		t.Fatalf("默认查询应为 limit=%d 且无状态过滤：%+v %v", DefaultRunsLimit, query, err)
	}
	query, err = ParseRunsQuery("5", "failed,cancelled")
	if err != nil {
		t.Fatal(err)
	}
	if query.Limit != 5 || len(query.Statuses) != 2 || query.Statuses[0] != RunStatusFailed || query.Statuses[1] != RunStatusCancelled {
		t.Fatalf("合法筛选解析不正确：%+v", query)
	}
	query, err = ParseRunsQuery("50", "all")
	if err != nil || query.Limit != 50 || len(query.Statuses) != 0 {
		t.Fatalf("all 应表示全部状态：%+v %v", query, err)
	}
	for _, test := range []struct{ limit, status string }{
		{"0", ""},
		{"51", ""},
		{"-1", ""},
		{"abc", ""},
		{"2.5", ""},
		{"10", "unknown"},
		{"10", "running,unknown"},
	} {
		if _, err := ParseRunsQuery(test.limit, test.status); err == nil {
			t.Fatalf("limit=%q status=%q 应被拒绝", test.limit, test.status)
		} else if strings.TrimSpace(err.Error()) == "" {
			t.Fatalf("非法参数必须返回可读原因：%q", err)
		}
	}
}

// ---------------------------------------------------------------------------
// DAG 与关键路径
// ---------------------------------------------------------------------------

func TestRunDAGCriticalPathWithParallelBranches(t *testing.T) {
	state := NewState()
	detail, err := state.RunDetail("run-orders-20261203-1730")
	if err != nil {
		t.Fatal(err)
	}
	dag := detail.DAG
	if dag.State != TaskDAGStateComplete || dag.Degraded {
		t.Fatalf("订单运行 DAG 应为完整且未降级：%+v", dag)
	}
	if len(dag.Nodes) != 6 {
		t.Fatalf("订单运行应有 6 个任务节点，得到 %d", len(dag.Nodes))
	}
	if dag.MaxLevel != 4 || len(dag.Levels) != 5 {
		t.Fatalf("订单运行应有 5 层（0..4），得到 maxLevel=%d levels=%v", dag.MaxLevel, dag.Levels)
	}
	if len(dag.ParallelBranches) != 1 || len(dag.ParallelBranches[0]) != 2 {
		t.Fatalf("订单运行应有一个并行分支：%v", dag.ParallelBranches)
	}
	branch := map[string]bool{}
	for _, id := range dag.ParallelBranches[0] {
		branch[id] = true
	}
	if !branch["task-compact-files"] || !branch["task-publish-snapshot"] {
		t.Fatalf("并行分支应包含压缩与发布快照任务：%v", dag.ParallelBranches)
	}
	wantPath := []string{"task-extract-orders", "task-validate-schema", "task-write-iceberg", "task-compact-files", "task-update-catalog"}
	if strings.Join(dag.CriticalPath, "→") != strings.Join(wantPath, "→") {
		t.Fatalf("关键路径不正确：%v", dag.CriticalPath)
	}
	var wantDuration int64
	critical := map[string]bool{}
	for _, id := range dag.CriticalPath {
		critical[id] = true
	}
	for _, node := range dag.Nodes {
		if critical[node.TaskID] {
			wantDuration += node.DurationMs
		}
	}
	if dag.CriticalPathDurationMs != wantDuration || wantDuration <= 0 {
		t.Fatalf("关键路径时长应等于路径上任务耗时之和：%d != %d", dag.CriticalPathDurationMs, wantDuration)
	}
	for _, node := range dag.Nodes {
		if node.Critical != critical[node.TaskID] {
			t.Errorf("节点 %s 的关键路径标记不正确：%v", node.TaskID, node.Critical)
		}
	}
	for _, node := range dag.Nodes {
		if node.Level < 0 || node.Level > dag.MaxLevel {
			t.Errorf("节点 %s 的层级不合法：%d", node.TaskID, node.Level)
		}
	}

	running, err := state.RunDetail("run-inventory-20261203-1725")
	if err != nil {
		t.Fatal(err)
	}
	if running.DAG.State != TaskDAGStateComplete {
		t.Fatalf("运行中的 DAG 仍应可计算关键路径：%+v", running.DAG)
	}
	if len(running.DAG.CriticalPath) == 0 || running.DAG.CriticalPathDurationMs <= 0 {
		t.Fatalf("运行中的 DAG 必须给出关键路径：%+v", running.DAG)
	}
	hasRunningTask := false
	for _, node := range running.DAG.Nodes {
		if node.Status == RunStatusRunning {
			hasRunningTask = true
		}
	}
	if !hasRunningTask {
		t.Error("运行中的 DAG 应保留 running 任务")
	}
}

func TestRunDAGDegradesOnMissingDependencyAndCycle(t *testing.T) {
	missing := BuildTaskDAG([]TaskRun{
		{TaskID: "a", Name: "抽取", Status: RunStatusSucceeded, DurationMs: 1000},
		{TaskID: "b", Name: "写入", Status: RunStatusSucceeded, DurationMs: 2000, DependsOn: []string{"missing-task"}},
	})
	if missing.State != TaskDAGStateComplete {
		t.Fatalf("缺依赖不应把 DAG 判定为环：%+v", missing)
	}
	if !missing.Degraded || len(missing.MissingDependencies) != 1 {
		t.Fatalf("缺依赖必须记录并标记降级：%+v", missing)
	}
	if missing.MissingDependencies[0].TaskID != "b" || missing.MissingDependencies[0].MissingDependency != "missing-task" {
		t.Fatalf("缺依赖记录不正确：%+v", missing.MissingDependencies[0])
	}
	if len(missing.Edges) != 0 {
		t.Fatalf("缺失依赖的边必须跳过：%+v", missing.Edges)
	}
	if strings.Join(missing.CriticalPath, "→") != "b" || missing.CriticalPathDurationMs != 2000 {
		t.Fatalf("缺依赖时关键路径应按剩余节点计算：%v %d", missing.CriticalPath, missing.CriticalPathDurationMs)
	}
	if !strings.Contains(missing.Reason, "未声明的上游依赖") {
		t.Fatalf("降级原因必须可读：%q", missing.Reason)
	}

	cycle := BuildTaskDAG([]TaskRun{
		{TaskID: "a", Name: "A", Status: RunStatusSucceeded, DurationMs: 1000, DependsOn: []string{"b"}},
		{TaskID: "b", Name: "B", Status: RunStatusSucceeded, DurationMs: 1000, DependsOn: []string{"a"}},
	})
	if cycle.State != TaskDAGStateCycleDetected || !cycle.Degraded {
		t.Fatalf("依赖环必须降级为 cycle-detected：%+v", cycle)
	}
	if len(cycle.CriticalPath) != 0 || cycle.CriticalPathDurationMs != 0 {
		t.Fatalf("存在依赖环时不得计算关键路径：%+v", cycle)
	}
	if len(cycle.CycleNodes) != 2 || len(cycle.Levels) != 0 {
		t.Fatalf("环内节点必须显式记录且不进入层级：%+v", cycle)
	}
	for _, node := range cycle.Nodes {
		if node.Level != -1 {
			t.Errorf("环内节点层级应为 -1，%s 得到 %d", node.TaskID, node.Level)
		}
	}
	if !strings.Contains(cycle.Reason, "环") {
		t.Fatalf("环检测原因必须可读：%q", cycle.Reason)
	}

	empty := BuildTaskDAG(nil)
	if empty.State != TaskDAGStateEmpty || len(empty.Nodes) != 0 || !strings.Contains(empty.Reason, "没有任务实例") {
		t.Fatalf("没有任务时必须显式降级：%+v", empty)
	}
	if empty.Levels == nil || empty.CriticalPath == nil || empty.ParallelBranches == nil {
		t.Fatalf("空 DAG 的数组必须是非 nil 空切片：%+v", empty)
	}

	duplicated := BuildTaskDAG([]TaskRun{
		{TaskID: "task-a", Status: RunStatusSucceeded, DurationMs: 10},
		{TaskID: "task-a", Status: RunStatusFailed, DurationMs: 20},
	})
	if len(duplicated.Nodes) != 1 {
		t.Fatalf("重复任务 ID 只应保留首个节点：%+v", duplicated.Nodes)
	}
}

// ---------------------------------------------------------------------------
// 连续失败、最近成功与成功率
// ---------------------------------------------------------------------------

func TestRunHealthConsecutiveFailuresAndLastSuccess(t *testing.T) {
	state := NewState()

	paymentResult, err := state.PipelineRunsHealth("pl-payment")
	if err != nil {
		t.Fatal(err)
	}
	if paymentResult.State != DataStateCollected {
		t.Fatalf("pl-payment 应有健康摘要：%+v", paymentResult)
	}
	payment := paymentResult.Health
	if payment.ConsecutiveFailures != 2 {
		t.Fatalf("pl-payment 最近连续失败应为 2 次，得到 %d", payment.ConsecutiveFailures)
	}
	if payment.LastSuccessAt == nil {
		t.Fatal("pl-payment 应记录最近成功时间")
	}
	if payment.SuccessRate == nil || math.Abs(*payment.SuccessRate-1.0/3.0) > 1e-9 {
		t.Fatalf("pl-payment 成功率应为 1/3（失败 2 + 成功 1），得到 %v", payment.SuccessRate)
	}
	if payment.SuccessRateSample != 3 {
		t.Fatalf("成功率样本应为 3，得到 %d", payment.SuccessRateSample)
	}
	if payment.RunsLast24h != 3 {
		t.Fatalf("pl-payment 最近 24 小时运行数应为 3，得到 %d", payment.RunsLast24h)
	}
	if payment.LastBackfill == nil || payment.LastBackfill.Status != BackfillStatusAwaitingApproval {
		t.Fatalf("pl-payment 最近回填应处于待审批：%+v", payment.LastBackfill)
	}
	if !strings.Contains(payment.SuccessRateWindow, "取消与跳过不计入分母") {
		t.Fatalf("成功率必须写明分母口径：%q", payment.SuccessRateWindow)
	}
	assertDemoRunsEvidence(t, "payment.health", payment.Evidence)

	ordersResult, err := state.PipelineRunsHealth("pl-orders")
	if err != nil {
		t.Fatal(err)
	}
	if ordersResult.Health.ConsecutiveFailures != 0 || ordersResult.Health.SuccessRate == nil || *ordersResult.Health.SuccessRate != 1 {
		t.Fatalf("pl-orders 应全部成功：%+v", ordersResult.Health)
	}
	if ordersResult.Health.SuccessRateSample != 6 {
		t.Fatalf("pl-orders 成功率样本应为 6，得到 %d", ordersResult.Health.SuccessRateSample)
	}

	inventoryResult, err := state.PipelineRunsHealth("pl-inventory")
	if err != nil {
		t.Fatal(err)
	}
	if inventoryResult.Health.ConsecutiveFailures != 0 {
		t.Fatalf("运行中的最新运行不应打断连续失败统计：%+v", inventoryResult.Health)
	}
	if inventoryResult.Health.LastSuccessAt == nil {
		t.Fatal("pl-inventory 应记录最近成功时间")
	}

	archiveResult, err := state.PipelineRunsHealth("pl-archive")
	if err != nil {
		t.Fatal(err)
	}
	if archiveResult.Health.ScheduleState != RunSchedulePaused || archiveResult.Health.NextRunAt != nil {
		t.Fatalf("暂停链路不应有下次运行时间：%+v", archiveResult.Health)
	}
	if archiveResult.Health.RunsLast24h != 0 || archiveResult.Health.LastSuccessAt == nil {
		t.Fatalf("暂停链路只有历史成功运行：%+v", archiveResult.Health)
	}

	now := time.Now().UTC()
	earlier := now.Add(-time.Hour)
	older := now.Add(-2 * time.Hour)
	lastSuccess, streak := runSuccessStats([]PipelineRun{
		{Status: RunStatusRunning, StartedAt: &now},
		{Status: RunStatusFailed, FinishedAt: &now},
		{Status: RunStatusSucceeded, FinishedAt: &earlier},
		{Status: RunStatusFailed, FinishedAt: &older},
	})
	if streak != 1 || lastSuccess == nil || !lastSuccess.Equal(earlier) {
		t.Fatalf("running 不应打断连续失败统计：streak=%d last=%v", streak, lastSuccess)
	}
	_, streak = runSuccessStats([]PipelineRun{
		{Status: RunStatusCancelled, FinishedAt: &now},
		{Status: RunStatusFailed, FinishedAt: &now},
		{Status: RunStatusFailed, FinishedAt: &now},
	})
	if streak != 0 {
		t.Fatalf("取消运行应终止连续失败统计，得到 %d", streak)
	}

	emptyHistory := (&pipelineRunHistory{PipelineID: "pl-empty", PipelineName: "空链路", ScheduleState: RunScheduleScheduled}).health(now)
	if emptyHistory.SuccessRate != nil || emptyHistory.SuccessRateSample != 0 || emptyHistory.TotalRuns != 0 {
		t.Fatalf("没有运行样本时不得给出成功率：%+v", emptyHistory)
	}
	if emptyHistory.ConsecutiveFailures != 0 || emptyHistory.LastSuccessAt != nil {
		t.Fatalf("没有运行样本时不应伪造最近成功或连续失败：%+v", emptyHistory)
	}
}

// ---------------------------------------------------------------------------
// Attempt 状态机
// ---------------------------------------------------------------------------

func TestRunAttemptStateMachine(t *testing.T) {
	cases := []struct {
		from, to RunStatus
		want     bool
	}{
		{RunStatusQueued, RunStatusRunning, true},
		{RunStatusQueued, RunStatusCancelled, true},
		{RunStatusQueued, RunStatusSucceeded, false},
		{RunStatusRunning, RunStatusSucceeded, true},
		{RunStatusRunning, RunStatusFailed, true},
		{RunStatusRunning, RunStatusQueued, false},
		{RunStatusFailed, RunStatusQueued, true},
		{RunStatusFailed, RunStatusSucceeded, false},
		{RunStatusSucceeded, RunStatusQueued, false},
		{RunStatusCancelled, RunStatusQueued, false},
		{RunStatusSkipped, RunStatusRunning, false},
	}
	for _, test := range cases {
		if got := CanTransitionRunAttempt(test.from, test.to); got != test.want {
			t.Errorf("迁移 %s→%s 期望 %v，得到 %v", test.from, test.to, test.want, got)
		}
	}

	state := NewState()
	checked := 0
	for _, history := range state.runs {
		for _, run := range history.Runs {
			if err := ValidateRunAttempts(run); err != nil {
				t.Errorf("演示运行 %s 的 Attempt 序列应合法：%v", run.RunID, err)
			}
			checked++
		}
	}
	if checked < 15 {
		t.Fatalf("应校验全部演示运行的 Attempt，实际只有 %d 条", checked)
	}

	retryRun := runForTest(t, state, "run-events-20261203-1720")
	if retryRun.AttemptCount != 2 || len(retryRun.Attempts) != 2 {
		t.Fatalf("重试运行应包含 2 个 Attempt：%+v", retryRun.Attempts)
	}
	if retryRun.Attempts[0].Status != RunStatusFailed || retryRun.Attempts[1].Status != RunStatusSucceeded {
		t.Fatalf("重试运行应为失败后成功：%+v", retryRun.Attempts)
	}
	if strings.TrimSpace(retryRun.Attempts[1].RetryReason) == "" {
		t.Fatal("重试 Attempt 必须写明重试原因")
	}
	if retryRun.Attempts[0].ErrorMessage == "" || len(retryRun.Attempts[0].LogExcerpt) == 0 {
		t.Fatal("失败的 Attempt 必须带错误信息与日志摘录")
	}

	failedAttempt := func() RunAttempt {
		return RunAttempt{AttemptID: "a1", Index: 1, Status: RunStatusFailed, ErrorMessage: "boom"}
	}
	succeededAttempt := func() RunAttempt {
		return RunAttempt{AttemptID: "a1", Index: 1, Status: RunStatusSucceeded}
	}
	invalid := []struct {
		name string
		run  PipelineRun
		want string
	}{
		{
			name: "成功运行缺少 Attempt",
			run:  PipelineRun{RunID: "r", Status: RunStatusSucceeded},
			want: "没有任何 Attempt",
		},
		{
			name: "序号不连续",
			run: PipelineRun{RunID: "r", Status: RunStatusSucceeded, Attempts: []RunAttempt{
				{AttemptID: "a2", Index: 2, Status: RunStatusSucceeded},
			}},
			want: "序号必须从 1",
		},
		{
			name: "Attempt ID 重复",
			run: PipelineRun{RunID: "r", Status: RunStatusSucceeded, Attempts: []RunAttempt{
				{AttemptID: "a", Index: 1, Status: RunStatusSucceeded},
				{AttemptID: "a", Index: 2, Status: RunStatusSucceeded, RetryReason: "重试"},
			}},
			want: "重复",
		},
		{
			name: "重试缺少原因",
			run: PipelineRun{RunID: "r", Status: RunStatusSucceeded, Attempts: []RunAttempt{
				failedAttempt(),
				{AttemptID: "a2", Index: 2, Status: RunStatusSucceeded},
			}},
			want: "必须写明重试原因",
		},
		{
			name: "前一次成功不能再重试",
			run: PipelineRun{RunID: "r", Status: RunStatusSucceeded, Attempts: []RunAttempt{
				succeededAttempt(),
				{AttemptID: "a2", Index: 2, Status: RunStatusSucceeded, RetryReason: "重试"},
			}},
			want: "只有失败后才能重试",
		},
		{
			name: "失败缺少错误信息",
			run: PipelineRun{RunID: "r", Status: RunStatusFailed, Attempts: []RunAttempt{
				{AttemptID: "a1", Index: 1, Status: RunStatusFailed},
			}},
			want: "缺少错误码与错误信息",
		},
		{
			name: "Attempt 不能是 skipped",
			run: PipelineRun{RunID: "r", Status: RunStatusSkipped, Attempts: []RunAttempt{
				{AttemptID: "a1", Index: 1, Status: RunStatusSkipped},
			}},
			want: "不能是 skipped",
		},
		{
			name: "最后 Attempt 与运行状态不一致",
			run: PipelineRun{RunID: "r", Status: RunStatusFailed, Attempts: []RunAttempt{
				succeededAttempt(),
			}},
			want: "最后一次 Attempt",
		},
		{
			name: "attemptCount 不一致",
			run: PipelineRun{RunID: "r", Status: RunStatusSucceeded, AttemptCount: 3, Attempts: []RunAttempt{
				succeededAttempt(),
			}},
			want: "attemptCount",
		},
	}
	for _, test := range invalid {
		err := ValidateRunAttempts(test.run)
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s：错误原因应包含 %q，得到 %v", test.name, test.want, err)
		}
	}
}

// ---------------------------------------------------------------------------
// 回填进度与重复写入防护
// ---------------------------------------------------------------------------

func TestBackfillProgressAndIdempotency(t *testing.T) {
	state := NewState()
	cases := []struct {
		runID       string
		status      BackfillStatus
		covered     int
		total       int
		percent     float64
		wantMode    BackfillWriteMode
		minimumRows int64
	}{
		{"run-orders-20261201-backfill", BackfillStatusCompleted, 2, 2, 100, BackfillWriteOverwrite, 1},
		{"run-events-20261203-1705", BackfillStatusRunning, 12, 24, 50, BackfillWriteOverwrite, 1},
		{"run-payment-20261203-1710", BackfillStatusAwaitingApproval, 0, 24, 0, BackfillWriteOverwrite, 1},
		{"run-archive-20261116", BackfillStatusRejected, 0, 48, 0, BackfillWriteOverwrite, 1},
	}
	for _, test := range cases {
		run := runForTest(t, state, test.runID)
		if run.Backfill == nil {
			t.Fatalf("%s 应包含回填记录", test.runID)
		}
		backfill := run.Backfill
		if !backfill.Status.Valid() || backfill.Status != test.status {
			t.Errorf("%s 回填状态不正确：%q", test.runID, backfill.Status)
		}
		if backfill.Progress.CoveredPartitionCount != test.covered || backfill.Progress.TotalPartitionCount != test.total {
			t.Errorf("%s 回填进度应为 %d/%d，得到 %d/%d", test.runID, test.covered, test.total, backfill.Progress.CoveredPartitionCount, backfill.Progress.TotalPartitionCount)
		}
		if math.Abs(backfill.Progress.Percent-test.percent) > 1e-9 {
			t.Errorf("%s 回填百分比应为 %.1f，得到 %.1f", test.runID, test.percent, backfill.Progress.Percent)
		}
		if len(backfill.CoveredPartitions) != test.covered || len(backfill.PendingPartitions) != test.total-test.covered {
			t.Errorf("%s 覆盖/待处理分区清单长度不正确：%d / %d", test.runID, len(backfill.CoveredPartitions), len(backfill.PendingPartitions))
		}
		if backfill.WindowStart == nil || backfill.WindowEnd == nil || !backfill.WindowEnd.After(*backfill.WindowStart) {
			t.Errorf("%s 回填窗口必须完整且结束晚于开始：%+v", test.runID, backfill)
		}
		if backfill.EstimatedAffectedRows < test.minimumRows {
			t.Errorf("%s 预计影响行数必须为正：%d", test.runID, backfill.EstimatedAffectedRows)
		}
		guard := backfill.Guard
		if strings.TrimSpace(guard.IdempotencyKey) == "" || !guard.DuplicateWritesBlocked {
			t.Errorf("%s 重复写入防护必须包含幂等键并生效：%+v", test.runID, guard)
		}
		if !guard.WriteMode.Valid() || guard.WriteMode != test.wantMode {
			t.Errorf("%s 写入方式不正确：%q", test.runID, guard.WriteMode)
		}
		if strings.TrimSpace(guard.Description) == "" || len(guard.DedupeColumns) == 0 {
			t.Errorf("%s 回填防护说明与去重列不能为空：%+v", test.runID, guard)
		}
		if len(backfill.InputParameters) == 0 {
			t.Errorf("%s 回填必须记录输入参数：%+v", test.runID, backfill)
		}
		assertDemoRunsEvidence(t, test.runID+".backfill", backfill.Evidence)
	}

	ordersRun := runForTest(t, state, "run-orders-20261201-backfill")
	if !ordersRun.Backfill.Guard.DuplicateWritesBlocked || ordersRun.Backfill.Guard.WriteModeLabel != "覆盖写入" {
		t.Errorf("覆盖写入的回填必须说明覆盖语义：%+v", ordersRun.Backfill.Guard)
	}
}

// ---------------------------------------------------------------------------
// 运行申请：只登记、不执行
// ---------------------------------------------------------------------------

func TestRunRequestHandlers(t *testing.T) {
	state := NewState()
	server := httptest.NewServer(NewHandler(state, ""))
	defer server.Close()

	beforeRuns, err := state.PipelineRuns("pl-orders", RunsQuery{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}

	response, body := httpPostRunJSON(t, server, "/api/v1/pipelines/pl-orders/runs/requests",
		`{"kind":"rerun","runId":"run-orders-20261203-1730"}`)
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("合法重跑申请应返回 201，得到 %d：%s", response.StatusCode, body)
	}
	if got := response.Header.Get("X-LakeView-Execution"); got != "not-executed" {
		t.Fatalf("重跑申请必须声明未执行，得到 %q", got)
	}
	var rerunRecord Record[RunRequest]
	if err := json.Unmarshal(body, &rerunRecord); err != nil {
		t.Fatal(err)
	}
	if rerunRecord.State != DataStateCollected || rerunRecord.Value == nil {
		t.Fatalf("重跑申请应返回 collected 的 Record：%s", body)
	}
	rerun := rerunRecord.Value
	if rerun.Kind != RunRequestKindRerun || rerun.TargetRunID != "run-orders-20261203-1730" {
		t.Fatalf("重跑申请目标不正确：%+v", rerun)
	}
	if !rerun.RequiresApproval || rerun.Executed || rerun.State != RunRequestStatePending {
		t.Fatalf("重跑申请必须 requiresApproval=true、executed=false、state=pending：%+v", rerun)
	}
	if !strings.Contains(rerun.Note, "未执行") || !strings.Contains(rerun.Note, "待审批") {
		t.Fatalf("重跑申请必须明确未执行：%q", rerun.Note)
	}
	if len(rerun.Impact.AffectedPartitions) == 0 || rerun.Impact.OutputSnapshot == "" {
		t.Fatalf("重跑申请必须记录受影响分区与输出快照：%+v", rerun.Impact)
	}
	if !rerun.Impact.ImpactEvaluated || rerun.Impact.DownstreamAssetCount <= 0 {
		t.Fatalf("重跑申请应复用血缘影响分析：%+v", rerun.Impact)
	}
	if strings.TrimSpace(rerun.Impact.EstimateNote) == "" || rerun.Impact.EstimatedAffectedRows <= 0 {
		t.Fatalf("重跑申请必须写明估算口径：%+v", rerun.Impact)
	}
	assertDemoRunsEvidence(t, "rerun.record", rerunRecord.Evidence)
	assertDemoRunsEvidence(t, "rerun.impact", rerun.Impact.Evidence)

	windowStart := time.Now().Add(-3 * time.Hour).UTC().Format(time.RFC3339)
	windowEnd := time.Now().Add(-1 * time.Hour).UTC().Format(time.RFC3339)
	response, body = httpPostRunJSON(t, server, "/api/v1/pipelines/pl-orders/runs/requests",
		fmt.Sprintf(`{"kind":"backfill","windowStart":%q,"windowEnd":%q,"partitionFilter":"region=apac"}`, windowStart, windowEnd))
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("合法回填申请应返回 201，得到 %d：%s", response.StatusCode, body)
	}
	var backfillRecord Record[RunRequest]
	if err := json.Unmarshal(body, &backfillRecord); err != nil {
		t.Fatal(err)
	}
	backfill := backfillRecord.Value
	if backfill == nil || backfill.Kind != RunRequestKindBackfill {
		t.Fatalf("回填申请返回不正确：%s", body)
	}
	if backfill.Executed || backfill.State != RunRequestStatePending || backfill.PartitionFilter != "region=apac" {
		t.Fatalf("回填申请必须只登记不执行：%+v", backfill)
	}
	if backfill.WindowStart == nil || backfill.WindowEnd == nil || !backfill.WindowEnd.After(*backfill.WindowStart) {
		t.Fatalf("回填申请窗口不正确：%+v", backfill)
	}
	if len(backfill.Impact.AffectedPartitions) == 0 {
		t.Fatalf("回填申请必须列出受影响分区：%+v", backfill.Impact)
	}
	if backfill.Impact.OutputSnapshot == "" || strings.TrimSpace(backfill.Impact.OutputSnapshotNote) == "" {
		t.Fatalf("回填申请必须说明输出快照口径：%+v", backfill.Impact)
	}

	requests := state.RunRequests()
	if len(requests) != 2 {
		t.Fatalf("应登记 2 条申请，得到 %d", len(requests))
	}
	for _, request := range requests {
		if request.Executed || request.State != RunRequestStatePending || !request.RequiresApproval {
			t.Fatalf("任何申请都不得被标记为已执行：%+v", request)
		}
	}
	afterRuns, err := state.PipelineRuns("pl-orders", RunsQuery{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if len(afterRuns.Items) != len(beforeRuns.Items) {
		t.Fatalf("登记申请不得新增或删除运行历史：%d → %d", len(beforeRuns.Items), len(afterRuns.Items))
	}
	for index := range afterRuns.Items {
		if afterRuns.Items[index].Status != beforeRuns.Items[index].Status || afterRuns.Items[index].RunID != beforeRuns.Items[index].RunID {
			t.Fatalf("登记申请不得修改运行历史：%+v → %+v", beforeRuns.Items[index], afterRuns.Items[index])
		}
	}

	invalid := []struct {
		name string
		path string
		body string
		want int
	}{
		{"未知链路的重跑申请", "/api/v1/pipelines/missing/runs/requests", `{"kind":"rerun","runId":"run-orders-20261203-1730"}`, http.StatusNotFound},
		{"未知运行的重跑申请", "/api/v1/pipelines/pl-orders/runs/requests", `{"kind":"rerun","runId":"run-missing"}`, http.StatusNotFound},
		{"窗口结束早于开始", "/api/v1/pipelines/pl-orders/runs/requests", fmt.Sprintf(`{"kind":"backfill","windowStart":%q,"windowEnd":%q}`, windowEnd, windowStart), http.StatusBadRequest},
		{"窗口时间格式非法", "/api/v1/pipelines/pl-orders/runs/requests", `{"kind":"backfill","windowStart":"2026-12-01","windowEnd":"2026-12-02"}`, http.StatusBadRequest},
		{"缺少回填窗口", "/api/v1/pipelines/pl-orders/runs/requests", `{"kind":"backfill"}`, http.StatusBadRequest},
		{"重跑携带窗口", "/api/v1/pipelines/pl-orders/runs/requests", fmt.Sprintf(`{"kind":"rerun","runId":"run-orders-20261203-1730","windowStart":%q,"windowEnd":%q}`, windowStart, windowEnd), http.StatusBadRequest},
		{"回填携带运行 ID", "/api/v1/pipelines/pl-orders/runs/requests", fmt.Sprintf(`{"kind":"backfill","runId":"run-orders-20261203-1730","windowStart":%q,"windowEnd":%q}`, windowStart, windowEnd), http.StatusBadRequest},
		{"未知申请类型", "/api/v1/pipelines/pl-orders/runs/requests", `{"kind":"delete"}`, http.StatusBadRequest},
		{"试图直接声明已执行", "/api/v1/pipelines/pl-orders/runs/requests", `{"kind":"rerun","runId":"run-orders-20261203-1730","executed":true}`, http.StatusBadRequest},
	}
	for _, test := range invalid {
		response, body := httpPostRunJSON(t, server, test.path, test.body)
		if response.StatusCode != test.want {
			t.Fatalf("%s 应返回 %d，得到 %d：%s", test.name, test.want, response.StatusCode, body)
		}
		if test.want == http.StatusBadRequest {
			var payload map[string]string
			if err := json.Unmarshal(body, &payload); err != nil {
				t.Fatal(err)
			}
			if strings.TrimSpace(payload["error"]) == "" {
				t.Fatalf("%s 必须返回可读错误原因：%s", test.name, body)
			}
			continue
		}
		var missing Record[RunRequest]
		if err := json.Unmarshal(body, &missing); err != nil {
			t.Fatal(err)
		}
		if missing.State != DataStateNotConnected || missing.Value != nil {
			t.Fatalf("%s 必须返回 not-connected 且 value 为 null：%s", test.name, body)
		}
	}
	if len(state.RunRequests()) != 2 {
		t.Fatalf("被拒绝的申请不得写入登记表，当前 %d 条", len(state.RunRequests()))
	}
}

// ---------------------------------------------------------------------------
// 运行列表 / 详情 / 摘要接口
// ---------------------------------------------------------------------------

func TestRunHandlersReturnEnvelopes(t *testing.T) {
	state := NewState()
	server := httptest.NewServer(NewHandler(state, ""))
	defer server.Close()

	status, body := httpGetRunJSON(t, server, "/api/v1/pipelines/pl-events/runs?limit=2&status=succeeded")
	if status != http.StatusOK {
		t.Fatalf("合法运行列表应返回 200，得到 %d：%s", status, body)
	}
	var collection Collection[PipelineRunSummary]
	if err := json.Unmarshal(body, &collection); err != nil {
		t.Fatal(err)
	}
	if collection.State != DataStateCollected || len(collection.Items) != 2 {
		t.Fatalf("pl-events 应返回 2 条成功运行：%s", body)
	}
	if collection.ObservedAt != nil {
		t.Fatalf("演示运行列表不得声明观测时间：%v", collection.ObservedAt)
	}
	assertDemoRunsEvidence(t, "list.record", collection.Evidence)
	if collection.Items[0].Trigger != RunTriggerSchedule || collection.Items[0].AttemptCount != 2 {
		t.Fatalf("重试运行的摘要应暴露触发方式与 Attempt 数：%+v", collection.Items[0])
	}

	for _, path := range []string{
		"/api/v1/pipelines/pl-events/runs?limit=0",
		"/api/v1/pipelines/pl-events/runs?limit=51",
		"/api/v1/pipelines/pl-events/runs?status=unknown",
	} {
		status, body := httpGetRunJSON(t, server, path)
		if status != http.StatusBadRequest {
			t.Fatalf("%s 应返回 400，得到 %d：%s", path, status, body)
		}
		var payload map[string]string
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(payload["error"]) == "" {
			t.Fatalf("%s 必须返回可读错误原因：%s", path, body)
		}
	}

	status, body = httpGetRunJSON(t, server, "/api/v1/runs/run-events-20261203-1720")
	if status != http.StatusOK {
		t.Fatalf("合法运行详情应返回 200，得到 %d：%s", status, body)
	}
	var detailRecord Record[PipelineRunDetail]
	if err := json.Unmarshal(body, &detailRecord); err != nil {
		t.Fatal(err)
	}
	if detailRecord.State != DataStateCollected || detailRecord.Value == nil {
		t.Fatalf("运行详情应为 collected：%s", body)
	}
	detail := detailRecord.Value
	if detail.Run.RunID != "run-events-20261203-1720" || len(detail.Run.Attempts) != 2 {
		t.Fatalf("运行详情内容不正确：%+v", detail.Run)
	}
	if len(detail.FailureLogs) == 0 {
		t.Fatal("重试运行必须带失败日志")
	}
	if detail.DAG.State != TaskDAGStateComplete || len(detail.DAG.CriticalPath) == 0 {
		t.Fatalf("运行详情必须包含完整 DAG 与关键路径：%+v", detail.DAG)
	}
	if len(detail.RelatedAssets) != 1 || detail.RelatedAssets[0].AssetID != "events" || detail.RelatedAssets[0].Role != "output" {
		t.Fatalf("运行详情必须关联输出资产：%+v", detail.RelatedAssets)
	}
	if !detail.DownstreamImpact.Evaluated || detail.DownstreamImpact.DownstreamAssetCount <= 0 {
		t.Fatalf("运行详情必须给出下游影响数：%+v", detail.DownstreamImpact)
	}
	if strings.TrimSpace(detail.Note) == "" {
		t.Fatal("运行详情必须说明演示与未执行边界")
	}
	assertDemoRunsEvidence(t, "detail.record", detailRecord.Evidence)

	status, body = httpGetRunJSON(t, server, "/api/v1/runs/run-missing")
	if status != http.StatusNotFound {
		t.Fatalf("未知运行应返回 404，得到 %d：%s", status, body)
	}
	var missingDetail Record[PipelineRunDetail]
	if err := json.Unmarshal(body, &missingDetail); err != nil {
		t.Fatal(err)
	}
	if missingDetail.State != DataStateNotConnected || missingDetail.Value != nil {
		t.Fatalf("未知运行必须是 not-connected 且 value 为 null：%s", body)
	}

	status, body = httpGetRunJSON(t, server, "/api/v1/pipelines/pl-payment/runs/summary")
	if status != http.StatusOK {
		t.Fatalf("运行摘要应返回 200，得到 %d：%s", status, body)
	}
	var healthRecord Record[PipelineRunHealth]
	if err := json.Unmarshal(body, &healthRecord); err != nil {
		t.Fatal(err)
	}
	if healthRecord.State != DataStateCollected || healthRecord.Value == nil {
		t.Fatalf("运行摘要应为 collected：%s", body)
	}
	if healthRecord.Value.PipelineID != "pl-payment" || healthRecord.Value.ConsecutiveFailures != 2 {
		t.Fatalf("运行摘要内容不正确：%+v", healthRecord.Value)
	}
	if healthRecord.Value.SuccessRate == nil || healthRecord.Value.SuccessRateSample != 3 {
		t.Fatalf("运行摘要必须给出带样本的成功率：%+v", healthRecord.Value)
	}

	status, body = httpGetRunJSON(t, server, "/api/v1/pipelines/missing/runs/summary")
	if status != http.StatusNotFound {
		t.Fatalf("未知链路的摘要应返回 404，得到 %d：%s", status, body)
	}
	var missingHealth Record[PipelineRunHealth]
	if err := json.Unmarshal(body, &missingHealth); err != nil {
		t.Fatal(err)
	}
	if missingHealth.State != DataStateNotConnected || missingHealth.Value != nil {
		t.Fatalf("未知链路摘要必须是 not-connected：%s", body)
	}

	status, body = httpGetRunJSON(t, server, "/api/v1/pipelines/missing/runs")
	if status != http.StatusNotFound {
		t.Fatalf("未知链路的运行列表应返回 404，得到 %d：%s", status, body)
	}
	var missingList Collection[PipelineRunSummary]
	if err := json.Unmarshal(body, &missingList); err != nil {
		t.Fatal(err)
	}
	if missingList.State != DataStateNotConnected || len(missingList.Items) != 0 {
		t.Fatalf("未知链路列表必须是 not-connected 空集合：%s", body)
	}

	snapshot, err := state.CreatePipeline(PipelineDraft{Name: "空历史链路", Source: "Kafka", Target: "Iceberg", Parallelism: 2, Checkpoint: "10s"})
	if err != nil {
		t.Fatal(err)
	}
	customID := snapshot.Pipelines[0].ID
	status, body = httpGetRunJSON(t, server, "/api/v1/pipelines/"+customID+"/runs/summary")
	if status != http.StatusOK {
		t.Fatalf("已存在但无运行历史的链路摘要应返回 200，得到 %d：%s", status, body)
	}
	var emptyHealth Record[PipelineRunHealth]
	if err := json.Unmarshal(body, &emptyHealth); err != nil {
		t.Fatal(err)
	}
	if emptyHealth.State != DataStateNotCollected || emptyHealth.Value != nil || !strings.Contains(emptyHealth.Reason, "尚未采集") {
		t.Fatalf("无运行历史必须是 not-collected 且说明原因：%s", body)
	}
}

// ---------------------------------------------------------------------------
// 契约与隔离
// ---------------------------------------------------------------------------

func TestRunsJSONUsesCamelCaseContract(t *testing.T) {
	state := NewState()
	detail, err := state.RunDetail("run-payment-20261203-1710")
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(detail)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "detail",
		"run", "dag", "failureLogs", "relatedAssets", "downstreamImpact", "note", "evidence",
	)
	run, _ := decoded["run"].(map[string]any)
	requireJSONKeys(t, run, "detail.run",
		"runId", "pipelineId", "pipelineName", "outputAssetId", "trigger", "status", "scheduleState",
		"queuedAt", "startedAt", "finishedAt", "durationMs",
		"inputRows", "outputRows", "inputBytes", "outputBytes",
		"inputSnapshot", "outputSnapshot", "partitions", "attemptCount",
		"lastSuccessAt", "consecutiveFailures", "nextRunAt", "failureSummary",
		"resources", "attempts", "taskRuns", "evidence",
	)
	attempts, _ := run["attempts"].([]any)
	if len(attempts) == 0 {
		t.Fatal("运行详情必须包含 Attempt")
	}
	firstAttempt, _ := attempts[0].(map[string]any)
	requireJSONKeys(t, firstAttempt, "detail.run.attempts[]",
		"attemptId", "index", "status", "retryReason", "durationMs", "errorCode", "errorMessage", "logExcerpt", "evidence",
	)
	tasks, _ := run["taskRuns"].([]any)
	if len(tasks) == 0 {
		t.Fatal("运行详情必须包含任务实例")
	}
	firstTask, _ := tasks[0].(map[string]any)
	requireJSONKeys(t, firstTask, "detail.run.taskRuns[]",
		"taskId", "name", "status", "durationMs", "input", "output", "inputRows", "outputRows",
		"dependsOn", "attempt", "failureLog", "evidence",
	)
	dag, _ := decoded["dag"].(map[string]any)
	requireJSONKeys(t, dag, "detail.dag",
		"state", "nodes", "edges", "levels", "criticalPath", "criticalPathDurationMs",
		"parallelBranches", "maxLevel", "missingDependencies", "cycleNodes", "degraded",
	)
	nodes, _ := dag["nodes"].([]any)
	if len(nodes) == 0 {
		t.Fatal("DAG 必须包含节点")
	}
	firstNode, _ := nodes[0].(map[string]any)
	requireJSONKeys(t, firstNode, "detail.dag.nodes[]", "taskId", "name", "status", "level", "durationMs", "dependsOn", "critical")
	impact, _ := decoded["downstreamImpact"].(map[string]any)
	requireJSONKeys(t, impact, "detail.downstreamImpact",
		"outputAssetId", "downstreamAssetCount", "maskedDownstreamCount", "downstreamAssets", "evaluated", "note", "evidence",
	)
	related, _ := decoded["relatedAssets"].([]any)
	if len(related) == 0 {
		t.Fatal("运行详情必须包含关联资产")
	}
	firstRelated, _ := related[0].(map[string]any)
	requireJSONKeys(t, firstRelated, "detail.relatedAssets[]", "assetId", "name", "namespace", "role", "snapshotId")
	for _, key := range []string{`"runId"`, `"outputAssetId"`, `"criticalPathDurationMs"`, `"attemptCount"`, `"downstreamAssetCount"`, `"failureLogs"`} {
		if !strings.Contains(string(payload), key) {
			t.Fatalf("运行详情 JSON 缺少 %s：%s", key, payload)
		}
	}
	assertNoSnakeCaseKeys(t, decoded, "detail")

	summaryPayload, err := json.Marshal(PipelineRunSummary{
		RunID: "r", PipelineID: "p", PipelineName: "n", Trigger: RunTriggerSchedule, Status: RunStatusFailed,
		AttemptCount: 2, TaskCount: 3, FailureSummary: "x", HasBackfill: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	var summary map[string]any
	if err := json.Unmarshal(summaryPayload, &summary); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, summary, "summary",
		"runId", "pipelineId", "pipelineName", "trigger", "status", "durationMs",
		"inputRows", "outputRows", "attemptCount", "taskCount", "failureSummary", "hasBackfill",
	)
	assertNoSnakeCaseKeys(t, summary, "summary")

	healthResult, err := state.PipelineRunsHealth("pl-payment")
	if err != nil {
		t.Fatal(err)
	}
	healthPayload, err := json.Marshal(healthResult.Health)
	if err != nil {
		t.Fatal(err)
	}
	var health map[string]any
	if err := json.Unmarshal(healthPayload, &health); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, health, "health",
		"pipelineId", "pipelineName", "scheduleState", "lastSuccessAt", "consecutiveFailures",
		"nextRunAt", "successRate", "successRateSample", "successRateWindow",
		"runsLast24h", "totalRuns", "lastBackfill", "note", "evidence",
	)
	assertNoSnakeCaseKeys(t, health, "health")

	request, err := state.CreateRunRequest("pl-orders", RunRequestInput{Kind: RunRequestKindRerun, RunID: "run-orders-20261203-1730"})
	if err != nil {
		t.Fatal(err)
	}
	requestPayload, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	var requestDecoded map[string]any
	if err := json.Unmarshal(requestPayload, &requestDecoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, requestDecoded, "request",
		"requestId", "pipelineId", "kind", "targetRunId", "requestedAt",
		"requiresApproval", "executed", "state", "impact", "note", "evidence",
	)
	impactDecoded, _ := requestDecoded["impact"].(map[string]any)
	requireJSONKeys(t, impactDecoded, "request.impact",
		"affectedPartitions", "affectedPartitionCount", "outputSnapshot", "outputSnapshotNote",
		"downstreamAssetCount", "downstreamAssets", "maskedDownstreamCount",
		"estimatedAffectedRows", "estimateNote", "impactEvaluated", "impactNote", "evidence",
	)
	assertNoSnakeCaseKeys(t, requestDecoded, "request")
}

func TestRunsStayOutOfRealtimeSnapshot(t *testing.T) {
	payload, err := json.Marshal(NewState().Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, leaked := range []string{
		`"runId"`, `"runIds"`, `"taskRuns"`, `"attempts"`, `"attemptId"`, `"backfillId"`,
		`"criticalPath"`, `"downstreamImpact"`, `"successRate"`, `"runRequests"`, `"requiresApproval"`,
	} {
		if strings.Contains(text, leaked) {
			t.Fatalf("2 秒 SSE 快照不应携带运行域字段 %s：%s", leaked, text)
		}
	}
}

func TestRunDomainEvidenceStaysDemo(t *testing.T) {
	state := NewState()
	for pipelineID, history := range state.runs {
		for _, run := range history.Runs {
			assertDemoRunsEvidence(t, pipelineID+"."+run.RunID, run.Evidence)
			assertDemoRunsEvidence(t, pipelineID+"."+run.RunID+".resources", run.Resources.Evidence)
			for _, attempt := range run.Attempts {
				assertDemoRunsEvidence(t, pipelineID+"."+attempt.AttemptID, attempt.Evidence)
			}
			for _, task := range run.TaskRuns {
				assertDemoRunsEvidence(t, pipelineID+"."+task.TaskID, task.Evidence)
				if run.Status == RunStatusSucceeded && task.Status != RunStatusSucceeded {
					t.Errorf("成功运行 %s 的任务 %s 状态为 %s：成功运行不应包含未完成任务", run.RunID, task.TaskID, task.Status)
				}
			}
			if run.Backfill != nil {
				assertDemoRunsEvidence(t, pipelineID+"."+run.Backfill.BackfillID, run.Backfill.Evidence)
			}
			detail, err := state.RunDetail(run.RunID)
			if err != nil {
				t.Fatal(err)
			}
			for _, log := range detail.FailureLogs {
				assertDemoRunsEvidence(t, run.RunID+".failureLog", log.Evidence)
			}
			assertDemoRunsEvidence(t, run.RunID+".downstreamImpact", detail.DownstreamImpact.Evidence)
		}
	}
}

// TestDemoRunHistoryShapes 固化路线图 5.3.1 要求的 5 种运行历史形态，
// 避免后续步骤调整演示数据时退化成同一种“全部成功”。
func TestDemoRunHistoryShapes(t *testing.T) {
	state := NewState()
	if len(state.runs) != 5 {
		t.Fatalf("应有 5 条链路的演示运行历史，得到 %d", len(state.runs))
	}

	orders, ok := state.runs["pl-orders"]
	if !ok {
		t.Fatal("缺少 pl-orders 的运行历史")
	}
	scheduled := 0
	parallelDAG := false
	for _, run := range orders.Runs {
		if run.Status != RunStatusSucceeded {
			t.Errorf("pl-orders 的演示运行应全部成功，%s 是 %s", run.RunID, run.Status)
		}
		if run.Trigger == RunTriggerSchedule {
			scheduled++
		}
		if len(run.TaskRuns) > 4 {
			dag := BuildTaskDAG(run.TaskRuns)
			if len(dag.ParallelBranches) > 0 && len(dag.CriticalPath) > 0 {
				parallelDAG = true
			}
		}
	}
	if scheduled < 3 {
		t.Errorf("pl-orders 应包含多次自动调度，只有 %d 次", scheduled)
	}
	if !parallelDAG {
		t.Error("pl-orders 应至少有一条包含 4 个以上任务、并行分支与关键路径的 DAG")
	}

	events, ok := state.runs["pl-events"]
	if !ok {
		t.Fatal("缺少 pl-events 的运行历史")
	}
	retryRun := false
	failedRun := false
	for _, run := range events.Runs {
		if run.AttemptCount == 2 && len(run.Attempts) == 2 &&
			run.Attempts[0].Status == RunStatusFailed &&
			run.Attempts[1].Status == RunStatusSucceeded &&
			strings.TrimSpace(run.Attempts[1].RetryReason) != "" {
			retryRun = true
			if len(runFailureLogs(run)) == 0 {
				t.Error("失败后重试的运行必须带失败日志")
			}
		}
		if run.Status == RunStatusFailed {
			failedRun = true
		}
	}
	if !retryRun || !failedRun {
		t.Fatalf("pl-events 应同时包含失败后成功重试与失败运行：retry=%v failed=%v", retryRun, failedRun)
	}

	inventory, ok := state.runs["pl-inventory"]
	if !ok {
		t.Fatal("缺少 pl-inventory 的运行历史")
	}
	runningRun := false
	runningTask := false
	for _, run := range inventory.Runs {
		if run.Status != RunStatusRunning {
			continue
		}
		runningRun = true
		dag := BuildTaskDAG(run.TaskRuns)
		for _, node := range dag.Nodes {
			if node.Status == RunStatusRunning {
				runningTask = true
			}
		}
	}
	if !runningRun || !runningTask {
		t.Fatalf("pl-inventory 应有一条正在运行且包含运行中任务的运行：run=%v task=%v", runningRun, runningTask)
	}

	payment, ok := state.runs["pl-payment"]
	if !ok {
		t.Fatal("缺少 pl-payment 的运行历史")
	}
	cancelledWithSkips := false
	failedRuns := 0
	for _, run := range payment.Runs {
		if run.Status == RunStatusFailed {
			failedRuns++
		}
		if run.Status != RunStatusCancelled {
			continue
		}
		skipped := 0
		for _, task := range run.TaskRuns {
			if task.Status == RunStatusSkipped {
				skipped++
			}
		}
		if skipped >= 2 {
			cancelledWithSkips = true
		}
	}
	if !cancelledWithSkips || failedRuns < 2 {
		t.Fatalf("pl-payment 应包含带跳过任务的取消运行与连续失败：cancel=%v failed=%d", cancelledWithSkips, failedRuns)
	}

	archive, ok := state.runs["pl-archive"]
	if !ok {
		t.Fatal("缺少 pl-archive 的运行历史")
	}
	if archive.ScheduleState != RunSchedulePaused || archive.NextRunAt != nil {
		t.Fatalf("pl-archive 应为暂停链路：%+v", archive.ScheduleState)
	}
	for _, run := range archive.Runs {
		if run.Status != RunStatusSucceeded {
			t.Errorf("暂停链路只应有历史成功运行，%s 是 %s", run.RunID, run.Status)
		}
	}
}
