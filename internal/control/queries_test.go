package control

import (
	"encoding/json"
	"errors"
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

func assertDemoQueriesEvidence(t *testing.T, name string, meta EvidenceMeta) {
	t.Helper()
	if !meta.Valid() || meta.Origin != OriginDemo {
		t.Errorf("%s 必须是合法的 demo 证据：%+v", name, meta)
	}
	if meta.Source != "内置查询演示数据" {
		t.Errorf("%s 的 source 必须写明内置查询演示数据，得到 %q", name, meta.Source)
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

func queryDetailForTest(t *testing.T, state *State, queryID string) QueryRunDetail {
	t.Helper()
	detail, err := state.QueryRunDetail(queryID)
	if err != nil {
		t.Fatalf("查询 %q 应存在：%v", queryID, err)
	}
	return detail
}

func httpGetQueryJSON(t *testing.T, server *httptest.Server, path string) (int, []byte) {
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

func queryRunsByID(t *testing.T, state *State) map[string]QueryRun {
	t.Helper()
	out := make(map[string]QueryRun, len(state.queries.runs))
	for _, run := range state.queries.runs {
		out[run.QueryID] = run
	}
	return out
}

// ---------------------------------------------------------------------------
// SQL 归一化与指纹
// ---------------------------------------------------------------------------

func TestNormalizeQuerySQLAndFingerprint(t *testing.T) {
	left := `SELECT warehouse_id, COUNT(*) AS order_count
FROM lakeview.ods.fact_orders
WHERE event_time >= CURRENT_TIMESTAMP - INTERVAL '1' DAY
GROUP BY warehouse_id;`
	right := `select  WAREHOUSE_ID ,  count( * ) as ORDER_COUNT
from lakeview.ods.fact_orders
-- 仅换参数与空白，语义相同
where event_time >= CURRENT_TIMESTAMP - INTERVAL '30' DAY
group by warehouse_id`
	if NormalizeQuerySQL(left) != NormalizeQuerySQL(right) {
		t.Fatalf("同一条 SQL 换字面量与空白后必须归一化一致：\n%q\n%q", NormalizeQuerySQL(left), NormalizeQuerySQL(right))
	}
	if QueryFingerprint(left) == "" || QueryFingerprint(left) != QueryFingerprint(right) {
		t.Fatalf("同指纹 SQL 必须得到相同指纹：%q vs %q", QueryFingerprint(left), QueryFingerprint(right))
	}
	other := `SELECT warehouse_id, COUNT(*) AS order_count
FROM lakeview.ods.fact_orders
GROUP BY warehouse_id`
	if QueryFingerprint(other) == QueryFingerprint(left) {
		t.Fatal("去掉 WHERE 子句改变了 SQL 结构，指纹必须不同")
	}
	if QueryFingerprint("") != "" {
		t.Fatal("空 SQL 不应产生指纹")
	}
	normalized := NormalizeQuerySQL("/* block */ SELECT  1 AS x -- tail")
	if normalized != "select ? as x" {
		t.Fatalf("注释与数字字面量必须被归一化，得到 %q", normalized)
	}
}

// ---------------------------------------------------------------------------
// 参数解析
// ---------------------------------------------------------------------------

func TestParseQueriesQuery(t *testing.T) {
	query, err := ParseQueriesQuery("", "", "", "", "", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if query.Limit != DefaultQueriesLimit || query.Sort != QuerySortRecent || len(query.Statuses) != 0 {
		t.Fatalf("空参数必须使用默认值：%+v", query)
	}

	query, err = ParseQueriesQuery("100", "failed,timed-out,cancelled", "zhao.min", "finance_analyst", "wh-finance-small", "finance", "2026-11-30T00:00:00Z", "2026-12-03T00:00:00Z", "duration-desc")
	if err != nil {
		t.Fatal(err)
	}
	if query.Limit != 100 || len(query.Statuses) != 3 || query.User != "zhao.min" || query.Role != "finance_analyst" {
		t.Fatalf("合法参数解析不正确：%+v", query)
	}
	if query.Warehouse != "wh-finance-small" || query.Database != "finance" || query.Sort != QuerySortDurationDesc {
		t.Fatalf("合法参数解析不正确：%+v", query)
	}
	if query.From == nil || query.To == nil || !query.To.After(*query.From) {
		t.Fatalf("时间参数必须是 UTC 时间窗口：%+v", query)
	}

	for _, testCase := range []struct {
		name string
		args []string
	}{
		{"limit=0", []string{"0", "", "", "", "", "", "", "", ""}},
		{"limit=101", []string{"101", "", "", "", "", "", "", "", ""}},
		{"limit=abc", []string{"abc", "", "", "", "", "", "", "", ""}},
		{"unknown status", []string{"10", "done", "", "", "", "", "", "", ""}},
		{"unknown sort", []string{"10", "", "", "", "", "", "", "", "fastest"}},
		{"bad from", []string{"10", "", "", "", "", "", "yesterday", "", ""}},
		{"bad to", []string{"10", "", "", "", "", "", "", "2026-13-01T00:00:00Z", ""}},
		{"to before from", []string{"10", "", "", "", "", "", "2026-12-03T00:00:00Z", "2026-12-01T00:00:00Z", ""}},
	} {
		if _, err := ParseQueriesQuery(testCase.args[0], testCase.args[1], testCase.args[2], testCase.args[3], testCase.args[4], testCase.args[5], testCase.args[6], testCase.args[7], testCase.args[8]); err == nil {
			t.Errorf("%s 应返回可读错误，得到 nil", testCase.name)
		}
	}

	if window, err := ParseQueryLeaderboardWindow(""); err != nil || window != DefaultQueryLeaderboardWindow {
		t.Fatalf("空 window 必须使用默认 24h：%v %v", window, err)
	}
	if _, err := ParseQueryLeaderboardWindow("30m"); err == nil || !strings.Contains(err.Error(), "window 必须是") {
		t.Fatalf("未知 window 必须返回可读错误，得到 %v", err)
	}
}

// ---------------------------------------------------------------------------
// 列表：筛选、排序、分页
// ---------------------------------------------------------------------------

func TestQueryListFiltersSortAndLimit(t *testing.T) {
	state := NewState()
	if len(state.queries.runs) < 40 {
		t.Fatalf("演示查询历史必须至少 40 条，得到 %d", len(state.queries.runs))
	}

	defaultList := state.QueryRuns(QueriesQuery{Limit: DefaultQueriesLimit, Sort: QuerySortRecent})
	if defaultList.State != DataStateCollected || len(defaultList.Items) != DefaultQueriesLimit {
		t.Fatalf("默认列表应返回 collected 的 %d 条：%+v", DefaultQueriesLimit, defaultList)
	}
	assertDemoQueriesEvidence(t, "list.evidence", defaultList.Evidence)
	for index := 1; index < len(defaultList.Items); index++ {
		previous, current := defaultList.Items[index-1], defaultList.Items[index]
		if previous.StartedAt == nil || current.StartedAt == nil {
			continue
		}
		if current.StartedAt.After(*previous.StartedAt) {
			t.Fatalf("recent 排序必须新→旧：%s 晚于 %s", current.QueryID, previous.QueryID)
		}
	}

	limited := state.QueryRuns(QueriesQuery{Limit: 3, Sort: QuerySortRecent})
	if len(limited.Items) != 3 {
		t.Fatalf("limit=3 必须只返回 3 条，得到 %d", len(limited.Items))
	}

	failed := state.QueryRuns(QueriesQuery{Limit: MaxQueriesLimit, Statuses: []QueryStatus{QueryStatusFailed, QueryStatusTimedOut}})
	if len(failed.Items) < 5 {
		t.Fatalf("失败 + 超时查询应至少有 5 条，得到 %d", len(failed.Items))
	}
	for _, item := range failed.Items {
		if item.Status != QueryStatusFailed && item.Status != QueryStatusTimedOut {
			t.Fatalf("状态筛选返回了不匹配的查询：%+v", item)
		}
		if strings.TrimSpace(item.FailureNote) == "" {
			t.Fatalf("失败查询必须带失败摘要：%+v", item)
		}
	}

	byUser := state.QueryRuns(QueriesQuery{Limit: MaxQueriesLimit, User: "zhao.min"})
	if len(byUser.Items) == 0 {
		t.Fatal("按用户筛选必须能命中演示数据")
	}
	for _, item := range byUser.Items {
		if item.SubmittedBy != "zhao.min" {
			t.Fatalf("user 筛选返回了其它用户：%+v", item)
		}
	}

	byWarehouse := state.QueryRuns(QueriesQuery{Limit: MaxQueriesLimit, Warehouse: "wh-serverless-scan"})
	if len(byWarehouse.Items) < 3 {
		t.Fatalf("wh-serverless-scan 应至少有 3 条查询，得到 %d", len(byWarehouse.Items))
	}
	for _, item := range byWarehouse.Items {
		if item.Warehouse != "wh-serverless-scan" {
			t.Fatalf("warehouse 筛选返回了其它仓库：%+v", item)
		}
	}

	combined := state.QueryRuns(QueriesQuery{
		Limit: MaxQueriesLimit, User: "zhao.min", Database: "finance", Warehouse: "wh-finance-small",
		Statuses: []QueryStatus{QueryStatusSucceeded},
	})
	if len(combined.Items) == 0 {
		t.Fatal("组合筛选应命中财务成功查询")
	}
	for _, item := range combined.Items {
		if item.SubmittedBy != "zhao.min" || item.Database != "finance" || item.Warehouse != "wh-finance-small" || item.Status != QueryStatusSucceeded {
			t.Fatalf("组合筛选结果不匹配：%+v", item)
		}
	}

	empty := state.QueryRuns(QueriesQuery{Limit: 10, User: "nobody"})
	if empty.State != DataStateEmpty || len(empty.Items) != 0 {
		t.Fatalf("筛选后没有记录必须是 empty：%+v", empty)
	}

	durationSorted := state.QueryRuns(QueriesQuery{Limit: 10, Sort: QuerySortDurationDesc})
	for index := 1; index < len(durationSorted.Items); index++ {
		if durationSorted.Items[index].DurationMs > durationSorted.Items[index-1].DurationMs {
			t.Fatalf("duration-desc 排序错误：%+v", durationSorted.Items)
		}
	}
	scannedSorted := state.QueryRuns(QueriesQuery{Limit: 10, Sort: QuerySortScannedDesc})
	for index := 1; index < len(scannedSorted.Items); index++ {
		if scannedSorted.Items[index].ScannedBytes > scannedSorted.Items[index-1].ScannedBytes {
			t.Fatalf("scanned-desc 排序错误：%+v", scannedSorted.Items)
		}
	}

	from := time.Now().Add(-2 * time.Hour).UTC()
	recent := state.QueryRuns(QueriesQuery{Limit: MaxQueriesLimit, From: &from, Sort: QuerySortRecent})
	if len(recent.Items) == 0 {
		t.Fatal("最近 2 小时应至少有 1 条查询")
	}
	for _, item := range recent.Items {
		started := item.StartedAt
		if started == nil {
			started = item.QueuedAt
		}
		if started == nil || started.Before(from) {
			t.Fatalf("from 过滤返回了更早的查询：%+v", item)
		}
	}
}

// ---------------------------------------------------------------------------
// 指纹聚合与性能退化
// ---------------------------------------------------------------------------

func TestQueryFingerprintAggregationAndDegradation(t *testing.T) {
	state := NewState()
	latest := queryDetailForTest(t, state, "q-orders-daily")
	first := queryDetailForTest(t, state, "q-orders-daily-1126")
	if latest.Query.Fingerprint == "" || latest.Query.Fingerprint != first.Query.Fingerprint {
		t.Fatalf("同组 SQL 必须共享指纹：%q vs %q", latest.Query.Fingerprint, first.Query.Fingerprint)
	}
	stats := latest.Fingerprint
	if stats.ExecutionCount < 6 || stats.CompletedCount < 6 {
		t.Fatalf("orders-daily 指纹至少 6 次执行：%+v", stats)
	}
	if len(stats.Trend) != stats.ExecutionCount {
		t.Fatalf("趋势序列必须覆盖全部执行：%d vs %d", len(stats.Trend), stats.ExecutionCount)
	}
	for index := 1; index < len(stats.Trend); index++ {
		previous, current := stats.Trend[index-1].StartedAt, stats.Trend[index].StartedAt
		if previous != nil && current != nil && current.Before(*previous) {
			t.Fatal("趋势序列必须按开始时间升序")
		}
	}
	if !stats.Comparison.Available {
		t.Fatalf("6 次已完成执行足以做等长窗口对比：%+v", stats.Comparison)
	}
	if stats.Comparison.CurrentSampleCount != stats.Comparison.PreviousSampleCount || stats.Comparison.CurrentSampleCount < QueryFingerprintMinimumWindowSample {
		t.Fatalf("对比窗口必须等长且各有足够样本：%+v", stats.Comparison)
	}
	if stats.Comparison.ChangeRate < QueryFingerprintDegradeThreshold || !stats.Degraded {
		t.Fatalf("orders-daily 最近窗口必须明显变慢：rate=%.4f degraded=%v", stats.Comparison.ChangeRate, stats.Degraded)
	}
	if !strings.Contains(stats.Comparison.PreviousWindowLabel, "前序") || !strings.Contains(stats.Comparison.CurrentWindowLabel, "最近") {
		t.Fatalf("必须写明对比窗口：%+v", stats.Comparison)
	}
	if !strings.Contains(stats.DegradeNote, "扫描量") {
		t.Fatalf("性能退化必须给出可核查方向：%q", stats.DegradeNote)
	}
	if stats.SampleIntervalSec <= 0 || stats.TrendWindow == "" {
		t.Fatalf("趋势必须写明窗口与采样间隔：%+v", stats)
	}

	insufficient := queryDetailForTest(t, state, "q-customer-360-lookback").Fingerprint
	if insufficient.Comparison.Available || insufficient.Degraded {
		t.Fatalf("只有 2 次已完成执行时不得给出变化率：%+v", insufficient.Comparison)
	}
	if !strings.Contains(insufficient.Comparison.Note, "样本不足") || !strings.Contains(insufficient.Note, "样本不足") {
		t.Fatalf("样本不足必须显式标注：%+v", insufficient)
	}

	// queued 的同指纹执行不能污染已完成样本对比。
	queued := queryDetailForTest(t, state, "q-orders-daily-refresh")
	if !queued.Query.Status.Terminal() && queued.Fingerprint.CompletedCount == queued.Fingerprint.ExecutionCount {
		t.Fatalf("未结束的执行不应计入已完成样本：%+v", queued.Fingerprint)
	}
	if queued.Fingerprint.Comparison.CurrentSampleCount != stats.Comparison.CurrentSampleCount {
		t.Fatalf("未结束执行不应改变等长窗口样本数：%+v", queued.Fingerprint.Comparison)
	}

	groups := map[string]int{}
	for _, run := range state.queries.runs {
		groups[run.Fingerprint]++
	}
	repeated := 0
	for _, count := range groups {
		if count >= 2 {
			repeated++
		}
	}
	if repeated < 3 {
		t.Fatalf("至少需要 3 组同指纹 SQL，得到 %d 组", repeated)
	}
}

// ---------------------------------------------------------------------------
// 排行榜
// ---------------------------------------------------------------------------

func TestQueryLeaderboardOrderingAndInsufficientSample(t *testing.T) {
	state := NewState()

	board := state.QueryLeaderboard(QueryLeaderboard24h)
	if board.WindowLabel != "最近 24 小时" || board.MinimumSample != QueryLeaderboardMinimumSample {
		t.Fatalf("排行榜必须写明窗口与最小样本：%+v", board)
	}
	assertDemoQueriesEvidence(t, "leaderboard.evidence", board.Evidence)

	slow := board.Slow
	if slow.SampleSize < QueryLeaderboardMinimumSample || slow.InsufficientSample {
		t.Fatalf("24h 慢查询样本充足：%+v", slow)
	}
	if slow.SampleSize < len(slow.Items) {
		t.Fatalf("样本数不能小于返回条目数：%d < %d", slow.SampleSize, len(slow.Items))
	}
	for index, item := range slow.Items {
		if item.Rank != index+1 {
			t.Fatalf("样本充足时排名必须从 1 递增：%+v", slow.Items)
		}
		if index > 0 && slow.Items[index-1].DurationMs < item.DurationMs {
			t.Fatalf("慢查询必须按耗时降序：%+v", slow.Items)
		}
	}
	if !strings.Contains(slow.SortBasis, "耗时降序") || !strings.Contains(slow.WindowLabel, "24") {
		t.Fatalf("榜单必须给出排序依据与窗口：%+v", slow)
	}

	highScan := board.HighScan
	if highScan.SampleSize < QueryLeaderboardMinimumSample || highScan.InsufficientSample {
		t.Fatalf("24h 高扫描样本充足：%+v", highScan)
	}
	for index := 1; index < len(highScan.Items); index++ {
		if highScan.Items[index].ScannedBytes > highScan.Items[index-1].ScannedBytes {
			t.Fatalf("高扫描榜单必须按扫描字节降序：%+v", highScan.Items)
		}
	}
	for _, item := range highScan.Items {
		run := state.queries.byID[item.QueryID]
		if run.Status != QueryStatusSucceeded {
			t.Fatalf("高扫描榜单只统计成功查询：%+v", item)
		}
	}

	failed := board.Failed
	if failed.SampleSize < QueryLeaderboardMinimumSample || failed.InsufficientSample {
		t.Fatalf("24h 失败样本应充足：%+v", failed)
	}
	for _, item := range failed.Items {
		if item.Status != QueryStatusFailed && item.Status != QueryStatusTimedOut {
			t.Fatalf("失败榜单混入了其它状态：%+v", item)
		}
	}

	short := state.QueryLeaderboard(QueryLeaderboard1h)
	if !short.Failed.InsufficientSample {
		t.Fatalf("最近 1 小时没有失败查询，必须标注样本不足：%+v", short.Failed)
	}
	if short.Failed.SampleSize != 0 || !strings.Contains(short.Failed.Reason, "没有可比较") {
		t.Fatalf("空窗口必须说明没有可比较样本：%+v", short.Failed)
	}
	if short.Slow.InsufficientSample || short.Slow.SampleSize < QueryLeaderboardMinimumSample {
		t.Fatalf("最近 1 小时慢查询样本应充足：%+v", short.Slow)
	}

	// 直接构造 2 条样本：必须标注“少于阈值”，并且不给确定性排名。
	now := time.Now()
	runs := []QueryRun{
		{QueryID: "q-a", Status: QueryStatusSucceeded, DurationMs: 9000, ScannedBytes: 10, QueuedAt: demoTime(now, -10*time.Minute)},
		{QueryID: "q-b", Status: QueryStatusSucceeded, DurationMs: 3000, ScannedBytes: 20, QueuedAt: demoTime(now, -20*time.Minute)},
	}
	small := buildQueryLeaderboard(runs, QueryLeaderboard24h, now)
	if !small.Slow.InsufficientSample || small.Slow.SampleSize != 2 {
		t.Fatalf("两条样本必须标注样本不足：%+v", small.Slow)
	}
	if !strings.Contains(small.Slow.Reason, "少于") {
		t.Fatalf("样本不足原因必须说明阈值：%q", small.Slow.Reason)
	}
	for _, item := range small.Slow.Items {
		if item.Rank != 0 {
			t.Fatalf("样本不足时不得给出排名：%+v", item)
		}
	}
}

// ---------------------------------------------------------------------------
// 算子树与最耗时节点
// ---------------------------------------------------------------------------

func TestQueryOperatorTreeSlowestNode(t *testing.T) {
	roots := []QueryOperatorProfile{
		{
			NodeID: "op-output", Name: "Output", Type: QueryStageLimit, DurationMs: 100,
			Children: []QueryOperatorProfile{{
				NodeID: "op-join", Name: "HashJoin", Type: QueryStageJoin, DurationMs: 800,
				Children: []QueryOperatorProfile{
					{NodeID: "op-scan-a", Name: "TableScan（payment_wide）", Type: QueryStageScan, DurationMs: 4200},
					{
						NodeID: "op-agg", Name: "HashAggregate", Type: QueryStageAggregate, DurationMs: 700,
						Children: []QueryOperatorProfile{
							{NodeID: "op-scan-b", Name: "TableScan（fact_orders）", Type: QueryStageScan, DurationMs: 2100},
						},
					},
				},
			}},
		},
	}
	tree := BuildQueryOperatorTree(roots)
	if tree.NodeCount != 5 || tree.MaxDepth != 4 {
		t.Fatalf("算子树统计不正确：count=%d depth=%d", tree.NodeCount, tree.MaxDepth)
	}
	if tree.SlowestNodeID != "op-scan-a" || tree.SlowestNodeDurationMs != 4200 || tree.SlowestNodeDepth != 3 {
		t.Fatalf("最耗时节点必须是第 3 层 payment_wide 扫描：%+v", tree)
	}
	marked := 0
	for _, node := range FlattenQueryOperators(tree.Roots) {
		if node.Slowest {
			marked++
		}
	}
	if marked != 1 {
		t.Fatalf("必须且只能标记一个最耗时节点，得到 %d", marked)
	}
	if tree.TotalSelfDurationMs != 7900 {
		t.Fatalf("自耗时合计应为 7900，得到 %d", tree.TotalSelfDurationMs)
	}
	if tree.Degraded {
		t.Fatal("完整算子树不应降级")
	}

	tie := BuildQueryOperatorTree([]QueryOperatorProfile{
		{NodeID: "op-z", Name: "Scan Z", DurationMs: 500},
		{NodeID: "op-a", Name: "Scan A", DurationMs: 500},
	})
	if tie.SlowestNodeID != "op-a" {
		t.Fatalf("耗时并列时必须按节点 ID 升序取第一个，得到 %q", tie.SlowestNodeID)
	}

	empty := BuildQueryOperatorTree(nil)
	if !empty.Degraded || empty.SlowestNodeID != "" || len(empty.Roots) != 0 {
		t.Fatalf("空算子树必须降级且没有最耗时节点：%+v", empty)
	}
	zero := BuildQueryOperatorTree([]QueryOperatorProfile{{NodeID: "op-1", Name: "Scan", DurationMs: 0}})
	if !zero.Degraded {
		t.Fatalf("没有耗时数据时必须降级：%+v", zero)
	}

	stages := []QueryStage{
		{StageID: "stg-02", DurationMs: 900},
		{StageID: "stg-01", DurationMs: 900},
		{StageID: "stg-03", DurationMs: 300},
	}
	markedStages := MarkQueryStagesSlowest(stages)
	if markedStages[1].Slowest == false || markedStages[0].Slowest || markedStages[2].Slowest {
		t.Fatalf("阶段耗时并列时必须标记 StageID 更小者：%+v", markedStages)
	}
	if stages[0].Slowest || stages[1].Slowest {
		t.Fatal("MarkQueryStagesSlowest 不应修改原切片")
	}
}

// ---------------------------------------------------------------------------
// IO 比率边界
// ---------------------------------------------------------------------------

func TestQueryIORatesBoundary(t *testing.T) {
	cases := []struct {
		scanned, total int64
		want           float64
	}{
		{0, 100, 1},
		{100, 100, 0},
		{50, 100, 0.5},
		{0, 0, 0},
		{120, 100, 0},
		{-5, 100, 1},
	}
	for _, testCase := range cases {
		if got := QueryPruningRate(testCase.scanned, testCase.total); math.Abs(got-testCase.want) > 1e-9 {
			t.Errorf("QueryPruningRate(%d, %d) = %v，期望 %v", testCase.scanned, testCase.total, got, testCase.want)
		}
	}
	if QueryHitRate(0, 100) != 0 || QueryHitRate(100, 100) != 1 || QueryHitRate(0, 0) != 0 {
		t.Fatalf("命中率边界错误：0=%v 1=%v 空=%v", QueryHitRate(0, 100), QueryHitRate(100, 100), QueryHitRate(0, 0))
	}

	state := NewState()
	fullCache := queryDetailForTest(t, state, "q-payment-anomaly-probe")
	if fullCache.IO.CacheHitRate != 1 {
		t.Fatalf("缓存全命中的查询命中率必须是 1：%v", fullCache.IO.CacheHitRate)
	}
	noPruning := queryDetailForTest(t, state, "q-payment-slow-join")
	if noPruning.IO.PartitionPruningRate != 0 || noPruning.IO.FilePruningRate != 0 {
		t.Fatalf("全表扫描的分区/文件裁剪率必须是 0：%+v", noPruning.IO)
	}
	for _, run := range state.queries.runs {
		detail := queryDetailForTest(t, state, run.QueryID)
		for name, rate := range map[string]float64{
			"partitionPruningRate":    detail.IO.PartitionPruningRate,
			"filePruningRate":         detail.IO.FilePruningRate,
			"cacheHitRate":            detail.IO.CacheHitRate,
			"materializedViewHitRate": detail.IO.MaterializedViewHitRate,
		} {
			if rate < 0 || rate > 1 || math.IsNaN(rate) {
				t.Fatalf("%s 的 %s 必须在 [0,1]：%v", run.QueryID, name, rate)
			}
		}
	}
}

// ---------------------------------------------------------------------------
// 接口外壳、错误与查询详情
// ---------------------------------------------------------------------------

func TestQueryHandlersReturnEnvelopes(t *testing.T) {
	state := NewState()
	server := httptest.NewServer(NewHandler(state, ""))
	defer server.Close()

	status, body := httpGetQueryJSON(t, server, "/api/v1/queries?limit=5&status=succeeded&sort=duration-desc")
	if status != http.StatusOK {
		t.Fatalf("合法查询列表应返回 200，得到 %d：%s", status, body)
	}
	var list Collection[QueryRunSummary]
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}
	if list.State != DataStateCollected || len(list.Items) != 5 {
		t.Fatalf("查询列表应返回 collected 的 5 条：%s", body)
	}
	assertDemoQueriesEvidence(t, "list.evidence", list.Evidence)
	if list.ObservedAt != nil {
		t.Fatalf("演示查询列表不得声明观测时间：%v", list.ObservedAt)
	}

	for _, path := range []string{
		"/api/v1/queries?limit=0",
		"/api/v1/queries?limit=101",
		"/api/v1/queries?status=done",
		"/api/v1/queries?sort=fastest",
		"/api/v1/queries?from=yesterday",
		"/api/v1/queries?from=2026-12-03T00:00:00Z&to=2026-12-01T00:00:00Z",
		"/api/v1/queries/leaderboard?window=30m",
	} {
		status, body := httpGetQueryJSON(t, server, path)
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

	status, body = httpGetQueryJSON(t, server, "/api/v1/queries/leaderboard?window=7d")
	if status != http.StatusOK {
		t.Fatalf("排行榜应返回 200，得到 %d：%s", status, body)
	}
	var boardRecord Record[QueryLeaderboard]
	if err := json.Unmarshal(body, &boardRecord); err != nil {
		t.Fatal(err)
	}
	if boardRecord.State != DataStateCollected || boardRecord.Value == nil || boardRecord.Value.Window != QueryLeaderboard7d {
		t.Fatalf("排行榜应为 collected 且窗口为 7d：%s", body)
	}
	assertDemoQueriesEvidence(t, "leaderboard.evidence", boardRecord.Evidence)

	status, body = httpGetQueryJSON(t, server, "/api/v1/queries/filters")
	if status != http.StatusOK {
		t.Fatalf("过滤器接口应返回 200，得到 %d：%s", status, body)
	}
	var filtersRecord Record[QueryFilterOptions]
	if err := json.Unmarshal(body, &filtersRecord); err != nil {
		t.Fatal(err)
	}
	if filtersRecord.State != DataStateCollected || filtersRecord.Value == nil || len(filtersRecord.Value.Users) < 4 {
		t.Fatalf("过滤器选项应由数据聚合：%s", body)
	}

	status, body = httpGetQueryJSON(t, server, "/api/v1/queries/q-orders-daily")
	if status != http.StatusOK {
		t.Fatalf("合法查询详情应返回 200，得到 %d：%s", status, body)
	}
	var detailRecord Record[QueryRunDetail]
	if err := json.Unmarshal(body, &detailRecord); err != nil {
		t.Fatal(err)
	}
	if detailRecord.State != DataStateCollected || detailRecord.Value == nil {
		t.Fatalf("查询详情应为 collected：%s", body)
	}
	detail := detailRecord.Value
	if detail.Query.QueryID != "q-orders-daily" || len(detail.Stages) == 0 || len(detail.OperatorTree.Roots) == 0 {
		t.Fatalf("查询详情必须包含阶段与算子树：%+v", detail)
	}
	if detail.OperatorTree.SlowestNodeID == "" || detail.OperatorTree.SlowestNodeDurationMs <= 0 {
		t.Fatalf("查询详情必须能定位最耗时节点：%+v", detail.OperatorTree)
	}
	if len(detail.RelatedAssets) == 0 || detail.RelatedAssets[0].AssetID != "orders" {
		t.Fatalf("查询详情必须关联演示目录资产：%+v", detail.RelatedAssets)
	}
	if len(detail.LineageLinks) == 0 || detail.LineageLinks[0].ProducerID != "q-orders-daily" {
		t.Fatalf("查询详情必须带血缘 producerId 证据链：%+v", detail.LineageLinks)
	}
	if !detail.Cost.IsEstimate || detail.Cost.BillingStatus != "estimate-not-bill" || detail.Cost.DataDelayHours != QueryCostDataDelayHours {
		t.Fatalf("成本必须是估算并标注 72 小时延迟：%+v", detail.Cost)
	}
	if !strings.Contains(detail.Cost.DelayNote, "72 小时") || !strings.Contains(detail.Cost.CostDomainNote, "步骤 14") {
		t.Fatalf("成本说明必须写明延迟与成本域归属：%+v", detail.Cost)
	}
	assertDemoQueriesEvidence(t, "detail.record", detailRecord.Evidence)
	assertDemoQueriesEvidence(t, "detail.io", detail.IO.Evidence)
	assertDemoQueriesEvidence(t, "detail.resources", detail.Resources.Evidence)
	assertDemoQueriesEvidence(t, "detail.cost", detail.Cost.Evidence)
	assertDemoQueriesEvidence(t, "detail.fingerprint", detail.Fingerprint.Evidence)

	status, body = httpGetQueryJSON(t, server, "/api/v1/queries/q-payment-reconcile")
	if status != http.StatusOK {
		t.Fatalf("支付对账详情应返回 200，得到 %d：%s", status, body)
	}
	var paymentRecord Record[QueryRunDetail]
	if err := json.Unmarshal(body, &paymentRecord); err != nil {
		t.Fatal(err)
	}
	payment := paymentRecord.Value
	assets := map[string]bool{}
	for _, asset := range payment.RelatedAssets {
		assets[asset.AssetID] = true
	}
	if !assets["orders"] || !assets["payment"] {
		t.Fatalf("q-payment-reconcile 必须同时关联 fact_orders 与 payment_wide：%+v", payment.RelatedAssets)
	}
	if len(payment.Retries) != 2 || payment.Retries[0].Status != QueryStatusFailed || strings.TrimSpace(payment.Retries[0].Reason) == "" {
		t.Fatalf("重试查询必须记录失败的 Attempt 与重试原因：%+v", payment.Retries)
	}
	if payment.Retries[1].StartedAt == nil || payment.Retries[0].FinishedAt == nil || !payment.Retries[1].StartedAt.Equal(*payment.Retries[0].FinishedAt) {
		t.Fatalf("Attempt 时间必须连续：%+v", payment.Retries)
	}

	status, body = httpGetQueryJSON(t, server, "/api/v1/queries/q-payment-reconcile-1201")
	if status != http.StatusOK {
		t.Fatalf("失败查询详情应返回 200，得到 %d：%s", status, body)
	}
	var failedRecord Record[QueryRunDetail]
	if err := json.Unmarshal(body, &failedRecord); err != nil {
		t.Fatal(err)
	}
	if len(failedRecord.Value.Errors) == 0 || failedRecord.Value.Errors[0].Category != "execution" {
		t.Fatalf("失败查询必须带错误码与分类：%+v", failedRecord.Value.Errors)
	}

	status, body = httpGetQueryJSON(t, server, "/api/v1/queries/q-payment-reconcile-1202")
	if status != http.StatusOK {
		t.Fatalf("超时查询详情应返回 200，得到 %d：%s", status, body)
	}
	var timeoutRecord Record[QueryRunDetail]
	if err := json.Unmarshal(body, &timeoutRecord); err != nil {
		t.Fatal(err)
	}
	if len(timeoutRecord.Value.Errors) == 0 || timeoutRecord.Value.Errors[0].Category != "timeout" {
		t.Fatalf("超时查询必须带 timeout 分类：%+v", timeoutRecord.Value.Errors)
	}

	status, body = httpGetQueryJSON(t, server, "/api/v1/queries/q-orders-daily-refresh")
	if status != http.StatusOK {
		t.Fatalf("排队查询详情应返回 200，得到 %d：%s", status, body)
	}
	var queuedRecord Record[QueryRunDetail]
	if err := json.Unmarshal(body, &queuedRecord); err != nil {
		t.Fatal(err)
	}
	queued := queuedRecord.Value
	if len(queued.Stages) != 0 || len(queued.OperatorTree.Roots) != 0 || !queued.OperatorTree.Degraded {
		t.Fatalf("排队查询没有阶段与算子树，必须显式降级：%+v", queued.OperatorTree)
	}
	if queued.Cost.Available || queued.Cost.EstimatedCost != 0 || !strings.Contains(queued.Cost.BillingNote, "尚未结束") {
		t.Fatalf("排队查询不得给出成本估算：%+v", queued.Cost)
	}
	if len(queued.Retries) != 0 {
		t.Fatalf("排队查询不应有 Attempt：%+v", queued.Retries)
	}

	status, body = httpGetQueryJSON(t, server, "/api/v1/queries/q-missing")
	if status != http.StatusNotFound {
		t.Fatalf("未知查询应返回 404，得到 %d：%s", status, body)
	}
	var missing Record[QueryRunDetail]
	if err := json.Unmarshal(body, &missing); err != nil {
		t.Fatal(err)
	}
	if missing.State != DataStateNotConnected || missing.Value != nil {
		t.Fatalf("未知查询必须是 not-connected 且 value 为 null：%s", body)
	}
	if !strings.Contains(missing.Reason, "q-missing") {
		t.Fatalf("404 必须说明缺失的 queryId：%s", body)
	}

	if _, err := state.QueryRunDetail("q-missing"); !errors.Is(err, ErrQueryUnknown) {
		t.Fatalf("State 层未知查询必须返回 ErrQueryUnknown，得到 %v", err)
	}
}

// ---------------------------------------------------------------------------
// 成本估算口径
// ---------------------------------------------------------------------------

func TestQueryCostEstimateBasis(t *testing.T) {
	state := NewState()

	runtimeDetail := queryDetailForTest(t, state, "q-orders-daily")
	basis, price, _, _ := queryWarehousePricing("wh-bi-small")
	if runtimeDetail.Cost.Basis != QueryCostBasisRuntime || runtimeDetail.Cost.UnitPrice != price {
		t.Fatalf("非 serverless Warehouse 必须按运行时长计价：%+v", runtimeDetail.Cost)
	}
	wantQuantity := roundQueryFloat(float64(runtimeDetail.Query.DurationMs)/float64(time.Hour/time.Millisecond), 4)
	if runtimeDetail.Cost.Quantity != wantQuantity {
		t.Fatalf("运行时长用量不匹配：%v vs %v", runtimeDetail.Cost.Quantity, wantQuantity)
	}
	if wantCost := roundQueryFloat(price*wantQuantity, 2); runtimeDetail.Cost.EstimatedCost != wantCost {
		t.Fatalf("成本必须等于单价 × 用量：%v vs %v", runtimeDetail.Cost.EstimatedCost, wantCost)
	}
	if !strings.Contains(runtimeDetail.Cost.BasisLabel, "运行时长") {
		t.Fatalf("必须写明估算方式：%q", runtimeDetail.Cost.BasisLabel)
	}
	if basis != QueryCostBasisRuntime {
		t.Fatalf("wh-bi-small 的计价口径错误：%v", basis)
	}

	scannedDetail := queryDetailForTest(t, state, "q-orders-region-tableau")
	if scannedDetail.Cost.Basis != QueryCostBasisScannedBytes {
		t.Fatalf("serverless Warehouse 必须按扫描字节计价：%+v", scannedDetail.Cost)
	}
	wantScanned := roundQueryFloat(float64(scannedDetail.IO.ScannedBytes)/float64(int64(1)<<30), 2)
	if scannedDetail.Cost.Quantity != wantScanned {
		t.Fatalf("扫描用量不匹配：%v vs %v", scannedDetail.Cost.Quantity, wantScanned)
	}
	if !strings.Contains(scannedDetail.Cost.BasisLabel, "扫描字节") {
		t.Fatalf("必须写明扫描字节口径：%q", scannedDetail.Cost.BasisLabel)
	}
	if scannedDetail.Cost.EstimatedCost <= 0 {
		t.Fatalf("扫描类查询的估算成本应大于 0：%+v", scannedDetail.Cost)
	}
}

// ---------------------------------------------------------------------------
// 过滤器选项聚合
// ---------------------------------------------------------------------------

func TestQueryFilterOptionsAggregatedFromData(t *testing.T) {
	state := NewState()
	options := state.QueryFilterOptions()
	assertDemoQueriesEvidence(t, "filters.evidence", options.Evidence)
	if options.TotalQueries != len(state.queries.runs) {
		t.Fatalf("过滤器必须报告真实查询总数：%d vs %d", options.TotalQueries, len(state.queries.runs))
	}
	if len(options.Users) < 4 || len(options.Roles) < 4 || len(options.Warehouses) < 3 || len(options.Databases) < 2 {
		t.Fatalf("过滤器选项数量不足：%+v", options)
	}
	userCounts := map[string]int{}
	warehouseCounts := map[string]int{}
	statusCounts := map[string]int{}
	var earliest, latest time.Time
	for _, run := range state.queries.runs {
		userCounts[run.SubmittedBy]++
		warehouseCounts[run.Warehouse]++
		statusCounts[string(run.Status)]++
		started := queryStartTime(run)
		if started == nil {
			continue
		}
		if earliest.IsZero() || started.Before(earliest) {
			earliest = *started
		}
		if latest.IsZero() || started.After(latest) {
			latest = *started
		}
	}
	for _, option := range options.Users {
		if option.Count != userCounts[option.Value] || option.Value != option.Label {
			t.Fatalf("用户选项计数必须来自数据聚合：%+v", option)
		}
	}
	for _, option := range options.Warehouses {
		if option.Count != warehouseCounts[option.Value] {
			t.Fatalf("Warehouse 选项计数必须来自数据聚合：%+v", option)
		}
	}
	if len(options.Statuses) != 7 {
		t.Fatalf("演示数据应覆盖全部 7 种状态，得到 %d：%+v", len(options.Statuses), options.Statuses)
	}
	for _, option := range options.Statuses {
		if option.Count != statusCounts[option.Value] || strings.TrimSpace(option.Label) == "" {
			t.Fatalf("状态选项必须带真实计数与中文标签：%+v", option)
		}
	}
	if options.TimeRange.Earliest == nil || options.TimeRange.Latest == nil {
		t.Fatal("时间范围必须由数据聚合")
	}
	if !options.TimeRange.Earliest.Equal(earliest) || !options.TimeRange.Latest.Equal(latest) {
		t.Fatalf("时间范围不匹配：%+v vs [%s, %s]", options.TimeRange, earliest, latest)
	}
	if !strings.Contains(options.TimeRange.Note, "开始时间") {
		t.Fatalf("时间范围必须说明过滤口径：%q", options.TimeRange.Note)
	}
}

// ---------------------------------------------------------------------------
// 演示数据覆盖与证据
// ---------------------------------------------------------------------------

func TestDemoQueryCoverage(t *testing.T) {
	state := NewState()
	runs := state.queries.runs
	if len(runs) < 40 {
		t.Fatalf("演示查询至少 40 条，得到 %d", len(runs))
	}
	statuses := map[QueryStatus]int{}
	users := map[string]bool{}
	roles := map[string]bool{}
	warehouses := map[string]bool{}
	apps := map[QuerySourceApp]bool{}
	bothTables := 0
	for _, run := range runs {
		statuses[run.Status]++
		users[run.SubmittedBy] = true
		roles[run.Role] = true
		warehouses[run.Warehouse] = true
		apps[run.SourceApp] = true
		if !run.SourceApp.Valid() {
			t.Fatalf("来源应用必须是受支持枚举：%+v", run)
		}
		if !run.Status.Valid() {
			t.Fatalf("查询状态必须是受支持枚举：%+v", run)
		}
		if strings.TrimSpace(run.SQLText) == "" || run.Fingerprint == "" {
			t.Fatalf("查询必须带 SQL 与指纹：%+v", run)
		}
		assertDemoQueriesEvidence(t, run.QueryID, run.Evidence)
		detail := queryDetailForTest(t, state, run.QueryID)
		assertDemoQueriesEvidence(t, run.QueryID+".io", detail.IO.Evidence)
		assertDemoQueriesEvidence(t, run.QueryID+".resources", detail.Resources.Evidence)
		assertDemoQueriesEvidence(t, run.QueryID+".cost", detail.Cost.Evidence)
		assertDemoQueriesEvidence(t, run.QueryID+".fingerprint", detail.Fingerprint.Evidence)
		for _, queryError := range detail.Errors {
			assertDemoQueriesEvidence(t, run.QueryID+".error", queryError.Evidence)
			if !oneOf(queryError.Category, QueryErrorCategories()...) {
				t.Fatalf("错误分类必须受支持：%+v", queryError)
			}
		}
		for _, retry := range detail.Retries {
			assertDemoQueriesEvidence(t, run.QueryID+".retry", retry.Evidence)
		}
		if detail.Cost.IsEstimate != true || detail.Cost.DataDelayHours != QueryCostDataDelayHours {
			t.Fatalf("成本估算必须标记估算与延迟：%+v", detail.Cost)
		}
		hasOrders, hasPayment := false, false
		for _, table := range detail.IO.ScannedTables {
			if table.AssetID == "orders" {
				hasOrders = true
			}
			if table.AssetID == "payment" {
				hasPayment = true
			}
		}
		if hasOrders && hasPayment {
			bothTables++
		}
	}
	for _, status := range QueryStatuses() {
		if statuses[status] == 0 {
			t.Errorf("演示数据缺少状态 %q", status)
		}
	}
	if len(users) < 4 || len(roles) < 4 || len(warehouses) < 3 {
		t.Fatalf("演示数据维度不足：users=%d roles=%d warehouses=%d", len(users), len(roles), len(warehouses))
	}
	for _, app := range QuerySourceApps() {
		if !apps[app] {
			t.Errorf("演示数据缺少来源应用 %q", app)
		}
	}
	if bothTables == 0 {
		t.Fatal("至少需要一个查询同时扫描 fact_orders 与 payment_wide")
	}

	// 跨页证据链：至少一个查询 ID 与步骤 05 血缘的 producerId 一致。
	producerIDs := map[string]bool{}
	for _, edge := range state.lineage.tableEdges {
		producerIDs[edge.ProducerID] = true
	}
	linked := 0
	for _, run := range runs {
		if producerIDs[run.QueryID] {
			linked++
		}
	}
	if linked == 0 {
		t.Fatal("至少需要一个查询 ID 与血缘 producerId 一致，形成跨页证据链")
	}
	assertDemoQueriesEvidence(t, "filters.evidence", state.QueryFilterOptions().Evidence)
	board := state.QueryLeaderboard(QueryLeaderboard24h)
	assertDemoQueriesEvidence(t, "board.evidence", board.Evidence)
	for _, list := range []QueryLeaderboardList{board.Slow, board.Failed, board.HighScan} {
		assertDemoQueriesEvidence(t, "board."+list.Kind, list.Evidence)
	}
}

// ---------------------------------------------------------------------------
// camelCase 契约与 SSE 隔离
// ---------------------------------------------------------------------------

func TestQueriesJSONUsesCamelCaseContract(t *testing.T) {
	state := NewState()
	detail := queryDetailForTest(t, state, "q-payment-reconcile")
	payload, err := json.Marshal(detail)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "detail",
		"query", "io", "resources", "stages", "operatorTree", "cost", "fingerprint",
		"errors", "retries", "relatedAssets", "lineageLinks", "note", "evidence",
	)
	query, _ := decoded["query"].(map[string]any)
	requireJSONKeys(t, query, "detail.query",
		"queryId", "sqlText", "fingerprint", "status", "submittedBy", "role", "sourceApp", "sourceAppName",
		"database", "schema", "warehouse", "computeUnit", "queuedAt", "startedAt", "finishedAt",
		"queueMs", "compileMs", "executionMs", "durationMs", "returnedRows", "retryCount",
		"scannedBytes", "scannedTables", "evidence",
	)
	io, _ := decoded["io"].(map[string]any)
	requireJSONKeys(t, io, "detail.io",
		"scannedTables", "scannedPartitions", "totalPartitions", "scannedFiles", "totalFiles",
		"scannedBytes", "returnedBytes", "partitionPruningRate", "filePruningRate",
		"cacheHitRate", "materializedViewHitRate", "materializedViews", "note", "evidence",
	)
	stages, _ := decoded["stages"].([]any)
	if len(stages) == 0 {
		t.Fatal("查询详情必须包含阶段")
	}
	firstStage, _ := stages[0].(map[string]any)
	requireJSONKeys(t, firstStage, "detail.stages[]", "stageId", "name", "type", "durationMs", "rows", "bytes", "slowest")
	tree, _ := decoded["operatorTree"].(map[string]any)
	requireJSONKeys(t, tree, "detail.operatorTree",
		"roots", "slowestNodeId", "slowestNodeName", "slowestNodeDurationMs", "slowestNodeDepth",
		"totalSelfDurationMs", "maxDepth", "nodeCount", "degraded", "note",
	)
	roots, _ := tree["roots"].([]any)
	if len(roots) == 0 {
		t.Fatal("算子树必须有根节点")
	}
	root, _ := roots[0].(map[string]any)
	requireJSONKeys(t, root, "detail.operatorTree.roots[]", "nodeId", "name", "type", "durationMs", "rows", "outputBytes", "slowest", "children")
	cost, _ := decoded["cost"].(map[string]any)
	requireJSONKeys(t, cost, "detail.cost",
		"available", "currency", "estimatedCost", "basis", "basisLabel", "unitPrice", "unit",
		"quantity", "quantityUnit", "isEstimate", "billingStatus", "billingNote",
		"dataDelayHours", "delayNote", "costDomainNote", "note", "evidence",
	)
	fingerprint, _ := decoded["fingerprint"].(map[string]any)
	requireJSONKeys(t, fingerprint, "detail.fingerprint",
		"fingerprint", "normalizedSql", "executionCount", "completedCount", "averageDurationMs",
		"maxDurationMs", "latestDurationMs", "latestQueryId", "latestStartedAt",
		"trendWindow", "sampleIntervalSeconds", "trend", "comparison", "degraded", "degradeNote", "note", "evidence",
	)
	comparison, _ := fingerprint["comparison"].(map[string]any)
	requireJSONKeys(t, comparison, "detail.fingerprint.comparison",
		"available", "changeRate", "currentWindowLabel", "previousWindowLabel",
		"currentSampleCount", "previousSampleCount", "currentAverageMs", "previousAverageMs", "note",
	)
	retries, _ := decoded["retries"].([]any)
	if len(retries) == 0 {
		t.Fatal("重试查询必须包含 Attempt 记录")
	}
	firstRetry, _ := retries[0].(map[string]any)
	requireJSONKeys(t, firstRetry, "detail.retries[]", "attempt", "status", "durationMs", "reason", "errorCode", "evidence")

	// 血缘证据链：q-payment-reconcile 不是血缘 producerId，必须另行验证一个真正被引用的查询。
	linkedPayload, err := json.Marshal(queryDetailForTest(t, state, "q-orders-daily"))
	if err != nil {
		t.Fatal(err)
	}
	var linkedDecoded map[string]any
	if err := json.Unmarshal(linkedPayload, &linkedDecoded); err != nil {
		t.Fatal(err)
	}
	links, _ := linkedDecoded["lineageLinks"].([]any)
	if len(links) == 0 {
		t.Fatal("查询详情必须包含血缘证据链")
	}
	firstLink, _ := links[0].(map[string]any)
	requireJSONKeys(t, firstLink, "detail.lineageLinks[]", "producerId", "producerKind", "fromNodeId", "toNodeId", "fromName", "toName", "evidence")
	assertNoSnakeCaseKeys(t, linkedDecoded, "linkedDetail")
	assertNoSnakeCaseKeys(t, decoded, "detail")

	summaryPayload, err := json.Marshal(summarizeQueryRun(state.queries.byID["q-orders-daily"]))
	if err != nil {
		t.Fatal(err)
	}
	var summary map[string]any
	if err := json.Unmarshal(summaryPayload, &summary); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, summary, "summary",
		"queryId", "fingerprint", "status", "submittedBy", "role", "sourceApp", "sourceAppName",
		"database", "warehouse", "durationMs", "scannedBytes", "returnedRows", "retryCount",
		"scannedTables", "failureNote",
	)
	assertNoSnakeCaseKeys(t, summary, "summary")

	board := state.QueryLeaderboard(QueryLeaderboard24h)
	boardPayload, err := json.Marshal(board)
	if err != nil {
		t.Fatal(err)
	}
	var boardDecoded map[string]any
	if err := json.Unmarshal(boardPayload, &boardDecoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, boardDecoded, "board", "window", "windowLabel", "minimumSample", "slow", "failed", "highScan", "note", "evidence")
	slow, _ := boardDecoded["slow"].(map[string]any)
	requireJSONKeys(t, slow, "board.slow",
		"kind", "title", "window", "windowLabel", "sampleSize", "minimumSample",
		"sortBasis", "insufficientSample", "items", "note", "evidence",
	)
	assertNoSnakeCaseKeys(t, boardDecoded, "board")

	filtersPayload, err := json.Marshal(state.QueryFilterOptions())
	if err != nil {
		t.Fatal(err)
	}
	var filters map[string]any
	if err := json.Unmarshal(filtersPayload, &filters); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, filters, "filters", "users", "roles", "warehouses", "databases", "statuses", "timeRange", "totalQueries", "note", "evidence")
	assertNoSnakeCaseKeys(t, filters, "filters")
}

func TestQueriesStayOutOfRealtimeSnapshot(t *testing.T) {
	payload, err := json.Marshal(NewState().Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, leaked := range []string{
		`"queryId"`, `"sqlText"`, `"fingerprint"`, `"operatorTree"`, `"scannedTables"`,
		`"leaderboard"`, `"queryLeaderboard"`, `"queryRuns"`, `"partitionPruningRate"`,
		`"materializedViewHitRate"`, `"sampleIntervalSeconds"`,
	} {
		if strings.Contains(text, leaked) {
			t.Fatalf("2 秒 SSE 快照不应携带查询域字段 %s：%s", leaked, text)
		}
	}
}
