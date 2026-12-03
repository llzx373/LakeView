package control

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// =============================================================================
// 步骤 10 · 长期历史、降采样、保留期、数据缺口与跨组件因果证据的测试
// =============================================================================

// fakeClock 是可推进的测试时钟，避免测试依赖真实时间与长 sleep。
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock(at time.Time) *fakeClock {
	return &fakeClock{now: at.UTC()}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Set(at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = at.UTC()
}

func quietLogger(string, ...any) {}

func newTestHistoryStore(t *testing.T, options HistoryStoreOptions) *HistoryStore {
	t.Helper()
	if options.Dir == "" {
		options.Dir = t.TempDir()
	}
	if options.Logger == nil {
		options.Logger = quietLogger
	}
	store := NewHistoryStore(options)
	if err := store.Load(); err != nil {
		t.Fatalf("加载历史存储失败：%v", err)
	}
	return store
}

// fillMinute 用真实的 2 秒采样填满一个分钟桶（count 最大 30）。
func fillMinute(t *testing.T, store *HistoryStore, metric string, start time.Time, count int, value float64) {
	t.Helper()
	for index := 0; index < count; index++ {
		at := start.Add(time.Duration(index) * HistoryRawInterval)
		tick := at.UnixMilli() / int64(HistoryRawInterval/time.Millisecond)
		if err := store.RecordMetricSample(metric, at, tick, value, OriginSimulation); err != nil {
			t.Fatalf("写入样本失败：%v", err)
		}
	}
}

// fillHour 用 60 个满分钟桶填满一个小时。
func fillHour(t *testing.T, store *HistoryStore, metric string, start time.Time, value float64) {
	t.Helper()
	for minute := 0; minute < 60; minute++ {
		fillMinute(t, store, metric, start.Add(time.Duration(minute)*time.Minute), expectedSamples(HistoryGranularityMinute), value)
	}
}

func queryHistory(t *testing.T, store *HistoryStore, metric string, granularity HistoryGranularity, from, to, now time.Time) (Record[HistorySeries], error) {
	t.Helper()
	return store.Query(HistoryRequest{Metric: metric, Granularity: granularity, From: from, To: to}, now)
}

func mustQueryHistory(t *testing.T, store *HistoryStore, metric string, granularity HistoryGranularity, from, to, now time.Time) HistorySeries {
	t.Helper()
	record, err := queryHistory(t, store, metric, granularity, from, to, now)
	if err != nil {
		t.Fatalf("查询历史失败：%v", err)
	}
	if record.Value == nil {
		t.Fatalf("查询历史必须返回序列载荷，state=%s reason=%s", record.State, record.Reason)
	}
	return *record.Value
}

func pointAt(series HistorySeries, at time.Time) (HistoryPoint, bool) {
	for _, point := range series.Points {
		if point.Timestamp.Equal(at) {
			return point, true
		}
	}
	return HistoryPoint{}, false
}

// -----------------------------------------------------------------------------
// 落盘与重载
// -----------------------------------------------------------------------------

// 服务重启后长期历史不能丢：落盘 → 重新 Load → 数据点仍在（路线图 9.1 验收标准）。
func TestHistoryStorePersistsPointsAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	base := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	clock := newFakeClock(base.Add(2 * time.Minute))
	store := newTestHistoryStore(t, HistoryStoreOptions{Dir: dir, Now: clock.Now})

	fillMinute(t, store, "throughput", base, expectedSamples(HistoryGranularityMinute), 100)
	fillMinute(t, store, "throughput", base.Add(time.Minute), expectedSamples(HistoryGranularityMinute), 200)
	if err := store.Flush(); err != nil {
		t.Fatalf("落盘失败：%v", err)
	}

	shards, err := filepath.Glob(filepath.Join(dir, "throughput", "minute", "*.jsonl"))
	if err != nil || len(shards) != 1 {
		t.Fatalf("应写入 1 个月分钟分片，得到 %v（err=%v）", shards, err)
	}
	if info, err := os.Stat(shards[0]); err != nil || info.Size() == 0 {
		t.Fatalf("分钟分片不能为空：%+v err=%v", info, err)
	}

	reloaded := newTestHistoryStore(t, HistoryStoreOptions{Dir: dir, Now: clock.Now})
	series := mustQueryHistory(t, reloaded, "throughput", HistoryGranularityMinute, base, base.Add(2*time.Minute), clock.Now())
	if series.Stats.Points != 2 || series.Stats.GapMarkers != 0 {
		t.Fatalf("重启后应恢复 2 个数据点、无缺口，得到 %+v", series.Stats)
	}
	first, ok := pointAt(series, base)
	if !ok || first.Value == nil || *first.Value != 100 {
		t.Fatalf("重启后第一个点应保持 100，得到 %+v", first)
	}
	second, ok := pointAt(series, base.Add(time.Minute))
	if !ok || second.Value == nil || *second.Value != 200 {
		t.Fatalf("重启后第二个点应保持 200，得到 %+v", second)
	}
	if series.Evidence.Origin != OriginSimulation || !series.Evidence.IsEstimate {
		t.Fatalf("实时历史的来源必须是 simulation 且标注估算：%+v", series.Evidence)
	}
	if series.TimestampSource != HistoryTimestampGenerator {
		t.Fatalf("实时历史的时间戳来源必须是生成器时间，得到 %q", series.TimestampSource)
	}
}

// 原子写入：临时文件 + rename，失败时不破坏已有分片，也不残留临时文件。
func TestHistoryShardWriteIsAtomicAndLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "shard.jsonl")
	if err := writeFileAtomic(path, []byte("first\n")); err != nil {
		t.Fatalf("原子写入失败：%v", err)
	}
	if content, err := os.ReadFile(path); err != nil || string(content) != "first\n" {
		t.Fatalf("原子写入内容错误：%q err=%v", content, err)
	}
	if err := writeFileAtomic(path, []byte("second\n")); err != nil {
		t.Fatalf("覆盖写入失败：%v", err)
	}
	if content, _ := os.ReadFile(path); string(content) != "second\n" {
		t.Fatalf("覆盖写入必须整体替换，得到 %q", content)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), historyTempMark) {
			t.Fatalf("原子写入不得残留临时文件：%s", entry.Name())
		}
	}
	// 目标被目录占用时必须返回错误而不是 panic，并且不影响其它分片。
	blocked := filepath.Join(dir, "blocked.jsonl")
	if err := os.MkdirAll(blocked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(blocked, []byte("x")); err == nil {
		t.Fatal("写入被目录占用的路径必须失败")
	}
	if content, _ := os.ReadFile(path); string(content) != "second\n" {
		t.Fatalf("写入失败不得破坏已有分片，得到 %q", content)
	}
}

// -----------------------------------------------------------------------------
// 聚合与降采样
// -----------------------------------------------------------------------------

// 重复写入同一分钟不得重复累加：同一个 2 秒采样槽只计一次样本。
func TestHistoryMinuteAggregationIsIdempotent(t *testing.T) {
	base := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	clock := newFakeClock(base.Add(2 * time.Minute))
	store := newTestHistoryStore(t, HistoryStoreOptions{Dir: t.TempDir(), Now: clock.Now})

	tick := base.UnixMilli() / int64(HistoryRawInterval/time.Millisecond)
	for repeat := 0; repeat < 3; repeat++ {
		if err := store.RecordMetricSample("throughput", base, tick, 100, OriginSimulation); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.RecordMetricSample("throughput", base.Add(2*time.Second), tick+1, 120, OriginSimulation); err != nil {
		t.Fatal(err)
	}
	series := mustQueryHistory(t, store, "throughput", HistoryGranularityMinute, base, base.Add(time.Minute), clock.Now())
	if len(series.Points) != 1 {
		t.Fatalf("同一分钟应只有一个点，得到 %d", len(series.Points))
	}
	point := series.Points[0]
	if point.Samples != 2 {
		t.Fatalf("重复写入同一个采样槽只能计 1 个样本，加第二个槽后应为 2，得到 %d", point.Samples)
	}
	if point.Value == nil || *point.Value != 110 {
		t.Fatalf("分钟均值应为 (100+120)/2=110，得到 %v", point.Value)
	}
	if point.MinValue == nil || *point.MinValue != 100 || point.MaxValue == nil || *point.MaxValue != 120 {
		t.Fatalf("分钟桶必须保留最小值与最大值：min=%v max=%v", point.MinValue, point.MaxValue)
	}
	if point.Expected != expectedSamples(HistoryGranularityMinute) {
		t.Fatalf("分钟桶期望样本数应为 %d，得到 %d", expectedSamples(HistoryGranularityMinute), point.Expected)
	}
}

// 降采样规则：小时/天级按样本数加权求均值，并传播极值。
func TestHistoryDownsampleUsesWeightedMeanAndPropagatesBounds(t *testing.T) {
	base := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	clock := newFakeClock(base.Add(30 * time.Minute))
	store := newTestHistoryStore(t, HistoryStoreOptions{Dir: t.TempDir(), Now: clock.Now})

	// 10:00 只有 10 个样本（值 100），10:01 有 20 个样本（值 200）。
	fillMinute(t, store, "throughput", base, 10, 100)
	fillMinute(t, store, "throughput", base.Add(time.Minute), 20, 200)
	if err := store.Flush(); err != nil {
		t.Fatal(err)
	}

	hourly := mustQueryHistory(t, store, "throughput", HistoryGranularityHour, base, base.Add(time.Hour), clock.Now())
	if len(hourly.Points) != 1 {
		t.Fatalf("小时级应只有 1 个点，得到 %d", len(hourly.Points))
	}
	hour := hourly.Points[0]
	if hour.Samples != 30 {
		t.Fatalf("小时级样本数应为 10+20=30，得到 %d", hour.Samples)
	}
	expectedMean := (100*10 + 200*20) / 30.0
	if hour.Value == nil || *hour.Value != roundTo(expectedMean, 4) {
		t.Fatalf("小时级必须按样本数加权求均值 %.4f，得到 %v", expectedMean, hour.Value)
	}
	if hour.MinValue == nil || *hour.MinValue != 100 || hour.MaxValue == nil || *hour.MaxValue != 200 {
		t.Fatalf("小时级必须传播极值：min=%v max=%v", hour.MinValue, hour.MaxValue)
	}
	if hour.Expected != expectedSamples(HistoryGranularityHour) {
		t.Fatalf("小时级期望样本数应为 %d，得到 %d", expectedSamples(HistoryGranularityHour), hour.Expected)
	}
	if hour.Coverage == nil || *hour.Coverage <= 0 || *hour.Coverage >= 1 {
		t.Fatalf("小时级覆盖率应反映 30/1800，得到 %v", hour.Coverage)
	}

	daily := mustQueryHistory(t, store, "throughput", HistoryGranularityDay, base.Truncate(24*time.Hour), base.Truncate(24*time.Hour).Add(24*time.Hour), clock.Now())
	if len(daily.Points) != 1 {
		t.Fatalf("天级应只有 1 个点，得到 %d", len(daily.Points))
	}
	day := daily.Points[0]
	if day.Samples != 30 || day.Value == nil || *day.Value != roundTo(expectedMean, 4) {
		t.Fatalf("天级必须由小时级加权汇总：samples=%d value=%v", day.Samples, day.Value)
	}

	// 规则文本必须写清均值/极值/样本数的取舍。
	if !strings.Contains(daily.Downsample.Value, "加权") || !strings.Contains(daily.Downsample.MinMax, "最大") {
		t.Fatalf("降采样规则必须说明加权均值与极值传播：%+v", daily.Downsample)
	}
	if daily.Retention.Label == "" || daily.Sampling.ExpectedSamplesPerBucket != expectedSamples(HistoryGranularityDay) {
		t.Fatalf("序列必须披露保留期与采样口径：%+v %+v", daily.Retention, daily.Sampling)
	}
}

// 重复落盘（重复降采样）不会重复累加：小时/天级的样本数保持不变。
func TestHistoryDownsampleRecomputeIsIdempotent(t *testing.T) {
	base := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	clock := newFakeClock(base.Add(30 * time.Minute))
	store := newTestHistoryStore(t, HistoryStoreOptions{Dir: t.TempDir(), Now: clock.Now})
	fillMinute(t, store, "throughput", base, 30, 100)
	for round := 0; round < 4; round++ {
		if err := store.Flush(); err != nil {
			t.Fatal(err)
		}
	}
	hourly := mustQueryHistory(t, store, "throughput", HistoryGranularityHour, base, base.Add(time.Hour), clock.Now())
	if len(hourly.Points) != 1 || hourly.Points[0].Samples != 30 {
		t.Fatalf("重复降采样不得重复累加：%+v", hourly.Points)
	}
	if hourly.Points[0].Value == nil || *hourly.Points[0].Value != 100 {
		t.Fatalf("重复降采样不得改变均值：%v", hourly.Points[0].Value)
	}

	// 同一分钟新增样本后，小时级被重算为新值而不是叠加。
	if err := store.RecordMetricSample("throughput", base.Add(40*time.Second), 1, 130, OriginSimulation); err != nil {
		t.Fatal(err)
	}
	if err := store.Flush(); err != nil {
		t.Fatal(err)
	}
	hourly = mustQueryHistory(t, store, "throughput", HistoryGranularityHour, base, base.Add(time.Hour), clock.Now())
	if hourly.Points[0].Samples != 31 {
		t.Fatalf("新增 1 个样本后小时级样本数应为 31，得到 %d", hourly.Points[0].Samples)
	}
	expandedMean := (100*30 + 130) / 31.0
	if hourly.Points[0].Value == nil || *hourly.Points[0].Value != roundTo(expandedMean, 4) {
		t.Fatalf("小时级应整体重算为 %.4f，得到 %v", expandedMean, hourly.Points[0].Value)
	}
}

// -----------------------------------------------------------------------------
// 缺口与不回填
// -----------------------------------------------------------------------------

// 采集中断必须留下缺口标记；没有数据的区间不得插值或补 0。
func TestHistoryGapsAreMarkedAndNeverInterpolated(t *testing.T) {
	base := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	clock := newFakeClock(base.Add(6 * time.Minute))
	store := newTestHistoryStore(t, HistoryStoreOptions{Dir: t.TempDir(), Now: clock.Now})

	fillMinute(t, store, "throughput", base, expectedSamples(HistoryGranularityMinute), 100)
	fillMinute(t, store, "throughput", base.Add(5*time.Minute), expectedSamples(HistoryGranularityMinute), 140)

	series := mustQueryHistory(t, store, "throughput", HistoryGranularityMinute, base, base.Add(6*time.Minute), clock.Now())
	if series.Stats.Points != 2 || series.Stats.GapMarkers != 4 {
		t.Fatalf("应有 2 个真实点与 4 个缺口标记，得到 %+v", series.Stats)
	}
	if len(series.Points) != 6 {
		t.Fatalf("窗口内应有 6 个桶（含缺口），得到 %d", len(series.Points))
	}
	for _, point := range series.Points {
		if point.Timestamp.Equal(base) || point.Timestamp.Equal(base.Add(5*time.Minute)) {
			if point.Gap || point.Value == nil {
				t.Fatalf("有数据的桶不能被标成缺口：%+v", point)
			}
			continue
		}
		if !point.Gap || point.Value != nil {
			t.Fatalf("缺口桶必须没有数值（不得插值或补 0）：%+v", point)
		}
		if !strings.Contains(point.GapReason, "采集中断") {
			t.Fatalf("缺口必须写明原因，得到 %q", point.GapReason)
		}
	}
	if len(series.Gaps) != 1 {
		t.Fatalf("连续缺口应合并成 1 段，得到 %+v", series.Gaps)
	}
	gap := series.Gaps[0]
	if !gap.From.Equal(base.Add(time.Minute)) || !gap.To.Equal(base.Add(5*time.Minute)) || gap.MissingBuckets != 4 {
		t.Fatalf("缺口区间应为 10:01–10:05 共 4 个桶，得到 %+v", gap)
	}

	// 窗口内只有缺口：empty 而不是 collected，也不是 not-collected。
	emptyWindow := mustQueryHistory(t, store, "throughput", HistoryGranularityMinute, base.Add(time.Minute), base.Add(5*time.Minute), clock.Now())
	record, err := queryHistory(t, store, "throughput", HistoryGranularityMinute, base.Add(time.Minute), base.Add(5*time.Minute), clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if record.State != DataStateEmpty {
		t.Fatalf("只有缺口的窗口应为 empty，得到 %s", record.State)
	}
	if emptyWindow.Stats.Points != 0 || emptyWindow.Stats.GapMarkers != 4 {
		t.Fatalf("空窗口不应出现任何数值点：%+v", emptyWindow.Stats)
	}

	// 早于积累起点的窗口：not-collected，而不是编造曲线。
	before := base.Add(-2 * time.Hour)
	record, err = queryHistory(t, store, "throughput", HistoryGranularityMinute, before, before.Add(30*time.Minute), clock.Now())
	if err != nil {
		t.Fatalf("早于积累起点的窗口不应报错：%v", err)
	}
	if record.State != DataStateNotCollected {
		t.Fatalf("早于积累起点应为 not-collected，得到 %s", record.State)
	}
	if !strings.Contains(record.Reason, "早于") {
		t.Fatalf("not-collected 必须说明原因，得到 %q", record.Reason)
	}

	// 完全没有历史：明确“尚无历史 · 尚未积累”。
	fresh := newTestHistoryStore(t, HistoryStoreOptions{Dir: t.TempDir(), Now: clock.Now})
	record, err = queryHistory(t, fresh, "throughput", HistoryGranularityMinute, base, base.Add(time.Hour), clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if record.State != DataStateNotCollected || !strings.Contains(record.Reason, "尚无历史") {
		t.Fatalf("没有历史时必须说明“尚无历史 · 尚未积累”，得到 %s / %q", record.State, record.Reason)
	}
	if record.Value == nil || len(record.Value.Points) != 0 {
		t.Fatalf("没有历史时不得返回任何数据点：%+v", record.Value)
	}
	if record.Value.Retention.Label == "" || record.Value.Sampling.ExpectedSamplesPerBucket == 0 {
		t.Fatalf("没有历史时仍必须披露保留期与采样口径：%+v", record.Value)
	}
}

// 写入失败/损坏文件：跳过并登记为数据缺口，进程不崩溃。
func TestHistoryStoreSkipsCorruptShardAndRecordsGap(t *testing.T) {
	dir := t.TempDir()
	base := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	shardDir := filepath.Join(dir, "throughput", "minute")
	if err := os.MkdirAll(shardDir, 0o755); err != nil {
		t.Fatal(err)
	}
	first := HistoryPoint{Timestamp: base, Value: floatPtr(100), Samples: 30, Expected: 30, Origin: OriginSimulation}
	last := HistoryPoint{Timestamp: base.Add(59 * time.Minute), Value: floatPtr(120), Samples: 30, Expected: 30, Origin: OriginSimulation}
	firstLine, _ := json.Marshal(first)
	lastLine, _ := json.Marshal(last)
	content := "{\"corrupt\": tru\n" + string(firstLine) + "\nnot-json-at-all\n" + string(lastLine) + "\n"
	if err := os.WriteFile(filepath.Join(shardDir, "2026-12-03T10.jsonl"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	clock := newFakeClock(base.Add(70 * time.Minute))
	store := newTestHistoryStore(t, HistoryStoreOptions{Dir: dir, Now: clock.Now})
	if len(store.CorruptFiles()) == 0 {
		t.Fatal("损坏分片必须被记录")
	}
	series := mustQueryHistory(t, store, "throughput", HistoryGranularityMinute, base, base.Add(time.Hour), clock.Now())
	if series.Stats.Points != 2 {
		t.Fatalf("损坏行被跳过，仍应载入 2 个有效点，得到 %+v", series.Stats)
	}
	if series.Stats.GapMarkers != 58 {
		t.Fatalf("损坏分片覆盖的缺失桶应登记为缺口，得到 %+v", series.Stats)
	}
	found := false
	for _, gap := range series.Gaps {
		if strings.Contains(gap.Reason, "损坏") {
			found = true
		}
	}
	if !found {
		t.Fatalf("缺口原因必须写明分片损坏：%+v", series.Gaps)
	}
}

// -----------------------------------------------------------------------------
// 滚动与容量上限
// -----------------------------------------------------------------------------

// 分片数量上限：超出时按最旧优先清理并留痕，小时级汇总仍然保留。
func TestHistoryShardCountCapPrunesOldestShardAndKeepsCoarser(t *testing.T) {
	dir := t.TempDir()
	base := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	clock := newFakeClock(base.Add(3*time.Hour + 10*time.Minute))
	store := newTestHistoryStore(t, HistoryStoreOptions{
		Dir: dir,
		Now: clock.Now,
		Limits: HistoryLimits{
			MaxShardsPerSeries: 2,
		},
	})
	for hour := 0; hour < 3; hour++ {
		fillMinute(t, store, "throughput", base.Add(time.Duration(hour)*time.Hour), 30, 100+float64(hour))
	}
	if err := store.Flush(); err != nil {
		t.Fatal(err)
	}
	shards, err := filepath.Glob(filepath.Join(dir, "throughput", "minute", "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if len(shards) != 2 {
		t.Fatalf("分钟级分片数量必须被限制在 2 个，得到 %v", shards)
	}
	if _, err := os.Stat(filepath.Join(dir, "throughput", "minute", "2026-12-03T10.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("最旧分片应被删除，err=%v", err)
	}
	problems := strings.Join(store.Problems(), " ")
	if !strings.Contains(problems, "分片数量超过上限") {
		t.Fatalf("清理必须留痕：%q", problems)
	}
	// 被清理区间应登记为缺口记录。
	foundGap := false
	for _, record := range store.gaps["throughput"][HistoryGranularityMinute] {
		if strings.Contains(record.Reason, "上限") {
			foundGap = true
		}
	}
	if !foundGap {
		t.Fatalf("容量上限导致的数据丢失必须登记为缺口：%+v", store.gaps["throughput"][HistoryGranularityMinute])
	}
	// 小时级汇总在分钟分片被清理后仍然保留。
	hourly := mustQueryHistory(t, store, "throughput", HistoryGranularityHour, base, base.Add(time.Hour), clock.Now())
	if len(hourly.Points) != 1 || hourly.Points[0].Value == nil || *hourly.Points[0].Value != 100 {
		t.Fatalf("小时级汇总不应随分钟分片清理而丢失：%+v", hourly.Points)
	}
}

// 文件大小上限：单个分片超过上限时保留最新数据，并记录问题。
func TestHistoryShardSizeCapKeepsNewestPoints(t *testing.T) {
	dir := t.TempDir()
	base := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	clock := newFakeClock(base.Add(6 * time.Minute))
	store := newTestHistoryStore(t, HistoryStoreOptions{
		Dir: dir,
		Now: clock.Now,
		Limits: HistoryLimits{
			MaxShardBytes: 320,
		},
	})
	for minute := 0; minute < 5; minute++ {
		fillMinute(t, store, "throughput", base.Add(time.Duration(minute)*time.Minute), 30, 100+float64(minute))
	}
	if err := store.Flush(); err != nil {
		t.Fatal(err)
	}
	if problems := strings.Join(store.Problems(), " "); !strings.Contains(problems, "字节上限") {
		t.Fatalf("超过大小上限必须记录问题：%q", problems)
	}
	reloaded := newTestHistoryStore(t, HistoryStoreOptions{Dir: dir, Now: clock.Now})
	series := mustQueryHistory(t, reloaded, "throughput", HistoryGranularityMinute, base, base.Add(5*time.Minute), clock.Now())
	if len(series.Points) >= 5 || len(series.Points) == 0 {
		t.Fatalf("分片应只保留最新的一部分点，得到 %d 个", len(series.Points))
	}
	if series.Points[len(series.Points)-1].Value == nil || *series.Points[len(series.Points)-1].Value != 104 {
		t.Fatalf("必须保留最新的点：%+v", series.Points[len(series.Points)-1])
	}
}

// -----------------------------------------------------------------------------
// 保留期
// -----------------------------------------------------------------------------

// 过期数据自动清理：分钟/小时/天级各自按保留期删除，落盘分片一并删除。
func TestHistoryRetentionPrunesExpiredData(t *testing.T) {
	dir := t.TempDir()
	base := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	clock := newFakeClock(base.Add(30 * time.Minute))
	store := newTestHistoryStore(t, HistoryStoreOptions{
		Dir: dir,
		Now: clock.Now,
		Retention: map[HistoryGranularity]time.Duration{
			HistoryGranularityMinute: time.Hour,
			HistoryGranularityHour:   2 * time.Hour,
			HistoryGranularityDay:    72 * time.Hour,
		},
	})
	fillMinute(t, store, "throughput", base, 30, 100)
	if err := store.Flush(); err != nil {
		t.Fatal(err)
	}
	oldShard := filepath.Join(dir, "throughput", "minute", "2026-12-03T10.jsonl")
	if _, err := os.Stat(oldShard); err != nil {
		t.Fatalf("分钟分片应已落盘：%v", err)
	}

	// 4 小时后：分钟级（1h）与小时级（2h）的旧数据过期，天级（72h）仍保留。
	clock.Set(base.Add(4 * time.Hour))
	fillMinute(t, store, "throughput", base.Add(4*time.Hour), 30, 160)
	if err := store.Flush(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(oldShard); !os.IsNotExist(err) {
		t.Fatalf("过期的分钟分片必须被删除，err=%v", err)
	}
	record, err := queryHistory(t, store, "throughput", HistoryGranularityMinute, base, base.Add(time.Minute), clock.Now())
	if err == nil {
		t.Fatalf("超出分钟级保留期的查询必须报错，得到 %+v", record.State)
	}
	if !errorsIs(err, ErrHistoryRangeExpired) {
		t.Fatalf("应返回 ErrHistoryRangeExpired，得到 %v", err)
	}
	if _, err := queryHistory(t, store, "throughput", HistoryGranularityHour, base, base.Add(time.Hour), clock.Now()); !errorsIs(err, ErrHistoryRangeExpired) {
		t.Fatalf("超出小时级保留期的查询必须报错，得到 %v", err)
	}

	// 天级仍在保留期内：数据保留（天级由小时级汇总，包含 10:00 与 14:00 两个小时），
	// 且没有被清成 0 或插值。
	dayStart := base.Truncate(24 * time.Hour)
	daily := mustQueryHistory(t, store, "throughput", HistoryGranularityDay, dayStart, dayStart.Add(24*time.Hour), clock.Now())
	if len(daily.Points) != 1 || daily.Points[0].Value == nil {
		t.Fatalf("天级数据应在 72h 保留期内保留，得到 %+v", daily.Points)
	}
	if expectedDay := (100.0*30 + 160.0*30) / 60.0; *daily.Points[0].Value != roundTo(expectedDay, 4) {
		t.Fatalf("天级应按样本数加权为 %.4f，得到 %v", expectedDay, *daily.Points[0].Value)
	}
	if daily.Points[0].Samples != 60 {
		t.Fatalf("天级样本数应为 60，得到 %d", daily.Points[0].Samples)
	}
}

// errorsIs 是 errors.Is 的薄包装，避免测试文件与生产代码重复导入 errors 造成歧义。
func errorsIs(err, target error) bool {
	return errors.Is(err, target)
}

// mustMarshal 序列化为 JSON，用于断言“载荷中不出现某个字段”。
func mustMarshal(t *testing.T, value any) []byte {
	t.Helper()
	payload, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

// -----------------------------------------------------------------------------
// 基线比较
// -----------------------------------------------------------------------------

// 前序等长窗口、环比、同比都必须给出对比窗口的绝对时间范围与可用样本数。
func TestHistoryComparisonReportsWindowsAndChanges(t *testing.T) {
	base := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	clock := newFakeClock(base.Add(4 * time.Hour))
	store := newTestHistoryStore(t, HistoryStoreOptions{Dir: t.TempDir(), Now: clock.Now})
	values := map[int]float64{0: 100, 1: 110, 2: 120, 3: 130}
	for hour, value := range values {
		fillHour(t, store, "throughput", base.Add(time.Duration(hour)*time.Hour), value)
	}
	if err := store.Flush(); err != nil {
		t.Fatal(err)
	}
	series := mustQueryHistory(t, store, "throughput", HistoryGranularityHour, base.Add(2*time.Hour), base.Add(4*time.Hour), clock.Now())
	if len(series.Comparison.Comparisons) != 3 {
		t.Fatalf("必须提供 3 类基线比较，得到 %d", len(series.Comparison.Comparisons))
	}
	previous := series.Comparison.Comparisons[0]
	if previous.Kind != "previous-equal-window" || previous.State != HistoryComparisonSufficient {
		t.Fatalf("前序等长窗口应可判定，得到 %+v", previous)
	}
	if !previous.Current.From.Equal(base.Add(2*time.Hour)) || !previous.Current.To.Equal(base.Add(4*time.Hour)) {
		t.Fatalf("当前窗口范围错误：%+v", previous.Current)
	}
	if !previous.Baseline.From.Equal(base) || !previous.Baseline.To.Equal(base.Add(2*time.Hour)) {
		t.Fatalf("前序等长窗口范围应为 10:00–12:00，得到 %+v", previous.Baseline)
	}
	if previous.Current.Samples != 3600 || previous.Baseline.Samples != 3600 {
		t.Fatalf("必须披露两个窗口的可用样本数：current=%d baseline=%d", previous.Current.Samples, previous.Baseline.Samples)
	}
	if previous.Change == nil || previous.Change.Percent == nil {
		t.Fatalf("样本充分时必须给出变化率：%+v", previous.Change)
	}
	if got := *previous.Change.Percent; got < 19 || got > 20 {
		t.Fatalf("当前均值 125 对比基线 105 应约 +19%%，得到 %v", got)
	}

	sequential := series.Comparison.Comparisons[1]
	if sequential.Kind != "previous-period" || sequential.State != HistoryComparisonSufficient {
		t.Fatalf("环比应可判定，得到 %+v", sequential)
	}
	if sequential.Change == nil || sequential.Change.Percent == nil || *sequential.Change.Percent < 8 || *sequential.Change.Percent > 9 {
		t.Fatalf("环比应为 120 → 130（约 +8.3%%）：%+v", sequential.Change)
	}

	yearOverYear := series.Comparison.Comparisons[2]
	if yearOverYear.Kind != "same-period-shift" || yearOverYear.State != HistoryComparisonNotCollected {
		t.Fatalf("同比窗口没有样本时必须返回 not-collected，得到 %+v", yearOverYear)
	}
	if yearOverYear.Baseline.From.IsZero() || yearOverYear.Baseline.To.IsZero() {
		t.Fatalf("同比必须给出对比窗口的绝对时间范围：%+v", yearOverYear.Baseline)
	}
	if series.Comparison.MinimumSamples != HistoryComparisonMinimumSamples {
		t.Fatalf("必须披露最小样本阈值：%d", series.Comparison.MinimumSamples)
	}
}

// 样本不足时返回 insufficient-samples，不计算确定变化率（路线图 12.2）。
func TestHistoryComparisonRefusesConclusionsWithInsufficientSamples(t *testing.T) {
	base := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	clock := newFakeClock(base.Add(2 * time.Minute))
	store := newTestHistoryStore(t, HistoryStoreOptions{Dir: t.TempDir(), Now: clock.Now})
	// 当前分钟只有 1 个样本，前一个分钟只有 2 个样本：两个窗口都够不上最小样本数。
	if err := store.RecordMetricSample("throughput", base.Add(-time.Minute), 100, 90, OriginSimulation); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordMetricSample("throughput", base.Add(-time.Minute).Add(2*time.Second), 101, 92, OriginSimulation); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordMetricSample("throughput", base, 1, 100, OriginSimulation); err != nil {
		t.Fatal(err)
	}
	series := mustQueryHistory(t, store, "throughput", HistoryGranularityMinute, base, base.Add(time.Minute), clock.Now())
	for _, comparison := range series.Comparison.Comparisons {
		if comparison.State == HistoryComparisonSufficient || comparison.Change != nil {
			t.Fatalf("样本不足时不得给出变化率：%+v", comparison)
		}
	}
	if series.Comparison.Comparisons[0].State != HistoryComparisonInsufficient {
		t.Fatalf("应返回 insufficient-samples，得到 %s", series.Comparison.Comparisons[0].State)
	}
	if !strings.Contains(series.Comparison.Comparisons[0].Reason, "样本不足") {
		t.Fatalf("必须说明样本不足：%q", series.Comparison.Comparisons[0].Reason)
	}

	// 覆盖率过低（4 小时窗口里只有 1 小时有数据）同样不判定。
	huge := newFakeClock(base.Add(4 * time.Hour))
	sparse := newTestHistoryStore(t, HistoryStoreOptions{Dir: t.TempDir(), Now: huge.Now})
	fillHour(t, sparse, "throughput", base.Add(-2*time.Hour), 100)
	fillHour(t, sparse, "throughput", base.Add(time.Hour), 120)
	if err := sparse.Flush(); err != nil {
		t.Fatal(err)
	}
	series = mustQueryHistory(t, sparse, "throughput", HistoryGranularityHour, base, base.Add(4*time.Hour), huge.Now())
	if series.Comparison.Comparisons[0].State != HistoryComparisonInsufficient {
		t.Fatalf("覆盖率过低时应为 insufficient-samples，得到 %+v", series.Comparison.Comparisons[0])
	}
	if !strings.Contains(series.Comparison.Comparisons[0].Reason, "覆盖率") {
		t.Fatalf("必须说明覆盖率不足：%q", series.Comparison.Comparisons[0].Reason)
	}
	if series.Comparison.Comparisons[0].Change != nil {
		t.Fatalf("覆盖率不足时不得给出变化率：%+v", series.Comparison.Comparisons[0].Change)
	}
}

// 基线均值为 0 时不能给出百分比变化。
func TestHistoryComparisonZeroBaseline(t *testing.T) {
	base := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	clock := newFakeClock(base.Add(3 * time.Hour))
	store := newTestHistoryStore(t, HistoryStoreOptions{Dir: t.TempDir(), Now: clock.Now})
	fillHour(t, store, "throughput", base, 0)
	fillHour(t, store, "throughput", base.Add(time.Hour), 50)
	if err := store.Flush(); err != nil {
		t.Fatal(err)
	}
	series := mustQueryHistory(t, store, "throughput", HistoryGranularityHour, base.Add(time.Hour), base.Add(2*time.Hour), clock.Now())
	entry := series.Comparison.Comparisons[0]
	if entry.State != HistoryComparisonZeroBaseline {
		t.Fatalf("基线均值为 0 时应为 zero-baseline，得到 %+v", entry)
	}
	if entry.Change == nil || entry.Change.Percent != nil {
		t.Fatalf("基线为 0 时不得给出百分比：%+v", entry.Change)
	}
}

// -----------------------------------------------------------------------------
// 跨组件关联链
// -----------------------------------------------------------------------------

// 关联链必须是字段匹配，不是分布式 Trace；载荷中不得出现 traceId。
func TestHistoryCorrelationChainIsFieldMatchNotDistributedTrace(t *testing.T) {
	state := NewState()
	record, err := state.CorrelationChain(CorrelationQuery{RunID: "run-events-20261203-1720"})
	if err != nil {
		t.Fatalf("关联链查询失败：%v", err)
	}
	if record.State != DataStateCollected || record.Value == nil {
		t.Fatalf("已知 runId 必须返回 collected：%s %s", record.State, record.Reason)
	}
	chain := *record.Value
	if chain.TraceState != TraceStateFieldMatch {
		t.Fatalf("traceState 必须是 field-match，得到 %q", chain.TraceState)
	}
	if TraceStateFieldMatch != "field-match" {
		t.Fatalf("traceState 常量值必须固定为 field-match，得到 %q", TraceStateFieldMatch)
	}
	if chain.DistributedTrace {
		t.Fatal("没有接入分布式追踪时 distributedTrace 必须为 false")
	}
	if !strings.Contains(chain.TraceStateLabel, "非分布式 Trace") || !strings.Contains(chain.TraceExplanation, "没有接入分布式追踪") {
		t.Fatalf("必须显式说明字段匹配不等于分布式 Trace：%q / %q", chain.TraceStateLabel, chain.TraceExplanation)
	}
	payload, err := json.Marshal(chain)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload), `"traceId"`) {
		t.Fatalf("没有真实分布式追踪时载荷中不得出现 traceId：%s", payload)
	}
	if len(chain.Nodes) == 0 {
		t.Fatal("关联链必须包含节点")
	}
	kinds := map[CorrelationNodeKind]bool{}
	for _, node := range chain.Nodes {
		kinds[node.Kind] = true
		if strings.Contains(string(mustMarshal(t, node)), `"traceId"`) {
			t.Fatalf("节点不得携带 traceId：%+v", node)
		}
	}
	if !kinds[CorrelationNodeRun] {
		t.Fatalf("按 runId 关联必须包含运行节点：%+v", kinds)
	}
	if !kinds[CorrelationNodePipeline] || !kinds[CorrelationNodeAssetSnapshot] {
		t.Fatalf("关联链应补出链路口径与资产当前快照：%+v", kinds)
	}
	// 节点必须按时间升序（空时间排在最后）。
	for index := 1; index < len(chain.Nodes); index++ {
		previous, current := chain.Nodes[index-1], chain.Nodes[index]
		if previous.At == nil || current.At == nil {
			continue
		}
		if previous.At.After(*current.At) {
			t.Fatalf("节点必须按时间排序：%v 在 %v 之前", previous.At, current.At)
		}
	}
	if chain.Identifiers[0].Kind != "runId" || !chain.Identifiers[0].Resolved {
		t.Fatalf("必须回显标识解析结果：%+v", chain.Identifiers)
	}

	// 按 queryId 关联时，应能带出步骤 05 血缘 producerId 命中的边。
	queryRecord, err := state.CorrelationChain(CorrelationQuery{QueryID: "q-payment-materialize"})
	if err != nil {
		t.Fatalf("按 queryId 关联失败：%v", err)
	}
	if queryRecord.State != DataStateCollected || queryRecord.Value == nil {
		t.Fatalf("已知 queryId 必须返回 collected：%s", queryRecord.State)
	}
	hasLineage := false
	for _, node := range queryRecord.Value.Nodes {
		if node.Kind == CorrelationNodeLineageEdge && strings.Contains(node.MatchField, "producerId") {
			hasLineage = true
		}
	}
	if !hasLineage {
		t.Fatalf("queryId 关联必须包含血缘 producerId 命中的节点：%+v", queryRecord.Value.Nodes)
	}

	// 不存在的标识：404 语义的 not-connected，而不是空链条冒充成功。
	missing, err := state.CorrelationChain(CorrelationQuery{RunID: "run-does-not-exist"})
	if err != nil {
		t.Fatal(err)
	}
	if missing.State != DataStateNotConnected || missing.Value != nil {
		t.Fatalf("未命中的标识必须是 not-connected 且无载荷：%s %+v", missing.State, missing.Value)
	}
}

// ParseCorrelationQuery / ParseHistoryRequest 的非法参数处理。
func TestHistoryRequestParsingRejectsInvalidInput(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name        string
		metric      string
		granularity string
		from        string
		to          string
		want        error
	}{
		{"缺少 metric", "", "hour", "", "", ErrHistoryMetricUnknown},
		{"未知 metric", "cpu", "hour", "", "", ErrHistoryMetricUnknown},
		{"非法粒度", "throughput", "week", "", "", ErrHistoryGranularityInvalid},
		{"非法时间", "throughput", "hour", "yesterday", "", ErrHistoryRangeInvalid},
		{"from 晚于 to", "throughput", "hour", "2026-12-03T10:00:00Z", "2026-12-03T09:00:00Z", ErrHistoryRangeInvalid},
	}
	for _, testCase := range cases {
		_, err := ParseHistoryRequest(testCase.metric, testCase.granularity, testCase.from, testCase.to, now)
		if !errorsIs(err, testCase.want) {
			t.Fatalf("%s：应返回 %v，得到 %v", testCase.name, testCase.want, err)
		}
	}

	parsed, err := ParseHistoryRequest("throughput", "", "", "2026-12-03T10:00:00Z", now)
	if err != nil {
		t.Fatalf("合法请求不应报错：%v", err)
	}
	if parsed.Granularity != HistoryGranularityHour {
		t.Fatalf("缺省粒度应为小时级，得到 %s", parsed.Granularity)
	}
	if !parsed.Defaulted || parsed.From.After(parsed.To) {
		t.Fatalf("缺省窗口必须落在 to 之前：%+v", parsed)
	}

	if _, err := ParseCorrelationQuery("", "", "", "", ""); err == nil {
		t.Fatal("没有任何标识时必须报错")
	}
	if _, err := ParseCorrelationQuery(strings.Repeat("a", 201), "", "", "", ""); err == nil {
		t.Fatal("标识过长时必须报错")
	}
	if _, err := ParseCorrelationQuery("run\u0000bad", "", "", "", ""); err == nil {
		t.Fatal("标识含控制字符时必须报错")
	}
	correlation, err := ParseCorrelationQuery(" run-a ", "", "", "orders", "")
	if err != nil {
		t.Fatalf("合法关联参数不应报错：%v", err)
	}
	if correlation.RunID != "run-a" || correlation.AssetID != "orders" || len(correlation.Identifiers()) != 2 {
		t.Fatalf("关联参数必须做去空格与标识回显：%+v", correlation)
	}
}

// -----------------------------------------------------------------------------
// 演示种子
// -----------------------------------------------------------------------------

// LAKEVIEW_HISTORY_SEED=demo 默认关闭；关闭时不得编造任何历史，
// 开启时数据必须标注 origin=demo 并写明“演示种子，非真实历史”。
func TestHistoryDemoSeedIsOptInAndClearlyLabelled(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	clock := newFakeClock(now)
	retention := map[HistoryGranularity]time.Duration{
		HistoryGranularityMinute: time.Hour,
		HistoryGranularityHour:   2 * time.Hour,
		HistoryGranularityDay:    3 * 24 * time.Hour,
	}

	// 关闭（默认）：没有任何数据，返回 not-collected。
	off := newTestHistoryStore(t, HistoryStoreOptions{Dir: t.TempDir(), Now: clock.Now, Retention: retention})
	record, err := queryHistory(t, off, "throughput", HistoryGranularityMinute, now.Add(-time.Hour), now, now)
	if err != nil {
		t.Fatal(err)
	}
	if record.State != DataStateNotCollected {
		t.Fatalf("演示种子默认关闭时必须返回 not-collected，得到 %s", record.State)
	}
	if record.Value == nil || len(record.Value.Points) != 0 {
		t.Fatalf("演示种子关闭时不得生成任何点：%+v", record.Value)
	}

	// 开启：确定性演示种子，全部标注 origin=demo。
	dir := t.TempDir()
	seedOptions := HistoryStoreOptions{Dir: dir, Now: clock.Now, Retention: retention, SeedDemo: true}
	seeded := newTestHistoryStore(t, seedOptions)
	series := mustQueryHistory(t, seeded, "throughput", HistoryGranularityMinute, now.Add(-time.Hour), now, now)
	if series.Stats.Points == 0 || series.Stats.DemoPoints != series.Stats.Points {
		t.Fatalf("演示种子的所有点都必须是 demo 来源：%+v", series.Stats)
	}
	if !series.DemoSeed || series.TimestampSource != HistoryTimestampDemoSeed {
		t.Fatalf("演示种子必须标注 demoSeed 与 demo-seed 时间戳来源：%+v / %s", series.DemoSeed, series.TimestampSource)
	}
	if series.Evidence.Origin != OriginDemo || !series.Evidence.IsEstimate {
		t.Fatalf("演示种子的证据来源必须是 demo 且标注估算：%+v", series.Evidence)
	}
	if !strings.Contains(series.Evidence.Source, "演示种子，非真实历史") {
		t.Fatalf("证据里必须写明“演示种子，非真实历史”：%q", series.Evidence.Source)
	}

	// 确定性：重新加载同一目录得到同样的值。
	firstValue := *series.Points[len(series.Points)-1].Value
	reloaded := newTestHistoryStore(t, seedOptions)
	again := mustQueryHistory(t, reloaded, "throughput", HistoryGranularityMinute, now.Add(-time.Hour), now, now)
	if value := *again.Points[len(again.Points)-1].Value; value != firstValue {
		t.Fatalf("演示种子必须是确定性的：%v != %v", value, firstValue)
	}

	// 演示种子不得覆盖真实数据。
	liveDir := t.TempDir()
	live := newTestHistoryStore(t, HistoryStoreOptions{Dir: liveDir, Now: clock.Now, Retention: retention})
	fillMinute(t, live, "throughput", now.Add(-time.Minute), 30, 128)
	if err := live.Flush(); err != nil {
		t.Fatal(err)
	}
	liveWithSeed := newTestHistoryStore(t, HistoryStoreOptions{Dir: liveDir, Now: clock.Now, Retention: retention, SeedDemo: true})
	liveSeries := mustQueryHistory(t, liveWithSeed, "throughput", HistoryGranularityMinute, now.Add(-2*time.Minute), now, now)
	if liveSeries.Stats.DemoPoints != 0 || liveSeries.DemoSeed {
		t.Fatalf("已有真实历史时演示种子不得写入 demo 点：%+v", liveSeries.Stats)
	}
	if liveSeries.Stats.Points == 0 {
		t.Fatal("已有真实历史必须保留")
	}
}

// -----------------------------------------------------------------------------
// State 接线与记录协程
// -----------------------------------------------------------------------------

// State.HistorySample 只读最近一次快照，不推进生成器（不影响 SSE 推进频率）。
func TestStateHistorySampleDoesNotAdvanceGenerator(t *testing.T) {
	state := NewState()
	before := state.Snapshot().Timestamp
	sample, ok := state.HistorySample()
	if !ok {
		t.Fatal("初始化后的快照必须能提供历史样本")
	}
	if !sample.At.Equal(before) {
		t.Fatalf("历史样本时间必须来自快照时间戳：%v != %v", sample.At, before)
	}
	for _, metric := range []string{"throughput", "latency", "storage", "jobs"} {
		if _, exists := sample.Values[metric]; !exists {
			t.Fatalf("历史样本缺少指标 %q：%+v", metric, sample.Values)
		}
	}
	if sample.Origin != OriginSimulation || sample.Source != HistoryTimestampGenerator {
		t.Fatalf("monitor-generator 的样本必须标注 simulation + 生成器时间：%+v", sample)
	}
	if after := state.Snapshot().Timestamp; !after.Equal(before) {
		t.Fatalf("读取历史样本不得推进快照：%v != %v", after, before)
	}
}

// 记录协程：定期采样、停机时 flush，历史写盘不依赖 SSE。
func TestHistoryRecorderWritesSamplesAndFlushesOnShutdown(t *testing.T) {
	dir := t.TempDir()
	store := newTestHistoryStore(t, HistoryStoreOptions{Dir: dir, Now: time.Now})
	sampler := &fakeHistorySampler{start: time.Now().UTC().Add(-time.Minute)}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		RunHistoryRecorder(ctx, sampler, store, 10*time.Millisecond)
		close(done)
	}()
	deadline := time.Now().Add(3 * time.Second)
	for sampler.Count() < 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("记录协程必须在 ctx 取消后退出")
	}
	if sampler.Count() < 3 {
		t.Fatalf("记录协程应至少采样 3 次，得到 %d", sampler.Count())
	}
	shards, err := filepath.Glob(filepath.Join(dir, "throughput", "minute", "*.jsonl"))
	if err != nil || len(shards) == 0 {
		t.Fatalf("记录协程必须落盘分钟分片：%v err=%v", shards, err)
	}
	now := time.Now().UTC()
	record, err := store.Query(HistoryRequest{Metric: "throughput", Granularity: HistoryGranularityMinute, From: now.Add(-5 * time.Minute), To: now}, now)
	if err != nil {
		t.Fatal(err)
	}
	if record.State != DataStateCollected || record.Value == nil || record.Value.Stats.Points == 0 {
		t.Fatalf("落盘后应能读到历史：%s %s", record.State, record.Reason)
	}
}

type fakeHistorySampler struct {
	mu    sync.Mutex
	start time.Time
	count int
}

func (s *fakeHistorySampler) Count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.count
}

func (s *fakeHistorySampler) HistorySample() (HistorySample, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.count++
	at := s.start.Add(time.Duration(s.count) * HistoryRawInterval)
	return HistorySample{
		At:     at,
		Tick:   at.UnixMilli() / int64(HistoryRawInterval/time.Millisecond),
		Source: HistoryTimestampGenerator,
		Origin: OriginSimulation,
		Values: map[string]float64{"throughput": 120 + float64(s.count)},
	}, true
}

// -----------------------------------------------------------------------------
// HTTP 接口
// -----------------------------------------------------------------------------

func httpGetHistoryJSON(t *testing.T, server *httptest.Server, path string) (int, []byte) {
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

func TestHistoryHandlersExposeEnvelopesAndRejectBadInput(t *testing.T) {
	state := NewState()
	store := newTestHistoryStore(t, HistoryStoreOptions{Dir: t.TempDir(), Now: time.Now})
	state.SetHistoryStore(store)
	server := httptest.NewServer(NewHandler(state, ""))
	defer server.Close()

	now := time.Now().UTC()
	recentFrom := now.Add(-30 * time.Minute).Format(time.RFC3339)
	recentTo := now.Format(time.RFC3339)

	for _, path := range []string{
		"/api/v1/history",
		"/api/v1/history?metric=cpu",
		"/api/v1/history?metric=throughput&granularity=week",
		"/api/v1/history?metric=throughput&from=yesterday",
		"/api/v1/history?metric=throughput&from=" + recentTo + "&to=" + recentFrom,
		"/api/v1/history?metric=throughput&granularity=minute&from=2019-01-01T00:00:00Z&to=2019-01-02T00:00:00Z",
		"/api/v1/history/correlation",
		"/api/v1/history/correlation?runId=" + strings.Repeat("a", 201),
	} {
		status, body := httpGetHistoryJSON(t, server, path)
		if status != http.StatusBadRequest {
			t.Fatalf("%s 应返回 400，得到 %d：%s", path, status, body)
		}
	}

	status, body := httpGetHistoryJSON(t, server, "/api/v1/history?metric=throughput&granularity=minute&from="+recentFrom+"&to="+recentTo)
	if status != http.StatusOK {
		t.Fatalf("合法历史查询应返回 200，得到 %d：%s", status, body)
	}
	var record Record[HistorySeries]
	if err := json.Unmarshal(body, &record); err != nil {
		t.Fatal(err)
	}
	if record.State != DataStateNotCollected {
		t.Fatalf("尚无数据时应返回 not-collected，得到 %s", record.State)
	}
	if record.Value == nil || record.Value.Retention.Label == "" || record.Value.Sampling.ExpectedSamplesPerBucket == 0 {
		t.Fatalf("空历史也必须披露保留期与采样口径：%+v", record.Value)
	}
	if record.Value.Comparison.MinimumSamples != HistoryComparisonMinimumSamples {
		t.Fatalf("必须披露比较的最小样本阈值：%+v", record.Value.Comparison)
	}

	status, body = httpGetHistoryJSON(t, server, "/api/v1/history/metrics")
	if status != http.StatusOK {
		t.Fatalf("指标目录应返回 200，得到 %d：%s", status, body)
	}
	var collection Collection[HistoryMetricInfo]
	if err := json.Unmarshal(body, &collection); err != nil {
		t.Fatal(err)
	}
	if collection.State != DataStateCollected || len(collection.Items) != len(historyMetricDefinitions()) {
		t.Fatalf("指标目录应返回全部指标：%+v", collection)
	}
	first := collection.Items[0]
	if len(first.Granularities) != 3 || first.Retention[HistoryGranularityMinute].Hours != HistoryMinuteRetention.Hours() {
		t.Fatalf("指标目录必须披露三个粒度与保留期：%+v", first)
	}
	if first.Retention[HistoryGranularityDay].Hours != HistoryDayRetention.Hours() {
		t.Fatalf("天级保留期应为 400 天：%+v", first.Retention[HistoryGranularityDay])
	}

	status, body = httpGetHistoryJSON(t, server, "/api/v1/history/correlation?runId=run-does-not-exist")
	if status != http.StatusNotFound {
		t.Fatalf("未命中的关联链应返回 404，得到 %d：%s", status, body)
	}
	status, body = httpGetHistoryJSON(t, server, "/api/v1/history/correlation?runId=run-events-20261203-1720&pipelineId=pl-events")
	if status != http.StatusOK {
		t.Fatalf("已知标识的关联链应返回 200，得到 %d：%s", status, body)
	}
	var chain Record[CorrelationChain]
	if err := json.Unmarshal(body, &chain); err != nil {
		t.Fatal(err)
	}
	if chain.State != DataStateCollected || chain.Value == nil || chain.Value.TraceState != "field-match" {
		t.Fatalf("关联链必须是 collected 且 traceState=field-match：%+v", chain)
	}
	if strings.Contains(string(body), `"traceId"`) {
		t.Fatalf("关联链接口不得输出 traceId：%s", body)
	}
}

// 未挂载历史存储时接口必须给出 not-connected，而不是 500 或空集合。
func TestHistoryHandlersWithoutStoreReportNotConnected(t *testing.T) {
	server := httptest.NewServer(NewHandler(NewState(), ""))
	defer server.Close()

	status, body := httpGetHistoryJSON(t, server, "/api/v1/history?metric=throughput")
	if status != http.StatusOK {
		t.Fatalf("未挂载历史存储时应返回 200 + not-connected，得到 %d：%s", status, body)
	}
	var record Record[HistorySeries]
	if err := json.Unmarshal(body, &record); err != nil {
		t.Fatal(err)
	}
	if record.State != DataStateNotConnected || record.Value != nil {
		t.Fatalf("未挂载历史存储必须返回 not-connected：%+v", record)
	}
	status, body = httpGetHistoryJSON(t, server, "/api/v1/history/metrics")
	if status != http.StatusOK {
		t.Fatalf("指标目录应返回 200，得到 %d：%s", status, body)
	}
	var collection Collection[HistoryMetricInfo]
	if err := json.Unmarshal(body, &collection); err != nil {
		t.Fatal(err)
	}
	if collection.State != DataStateNotConnected {
		t.Fatalf("未挂载历史存储时指标目录必须是 not-connected，得到 %s", collection.State)
	}
}
