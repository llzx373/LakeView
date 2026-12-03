package control

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// =============================================================================
// 步骤 10 · 长期历史的本地文件存储
//
// 存储介质：本地文件 + 标准库，不引入 SQLite / ORM。
//
//   <LAKEVIEW_DATA_DIR>/history/<metric>/<granularity>/<shard>.jsonl   数据点
//   <LAKEVIEW_DATA_DIR>/history/<metric>/gaps.jsonl                    缺口区间
//
// 分片规则（分片数量因此有上界）：
//   - 分钟级按小时分片  2026-12-03T10  → 24 小时保留期最多 25 个分片；
//   - 小时级按天分片    2026-12-03     → 90 天保留期最多 91 个分片；
//   - 天级按自然月分片  2026-12         → 400 天保留期最多 14 个分片。
//
// 写入策略：内存索引 + 脏分片整体重写（临时文件 + rename），单文件大小受
// MaxShardBytes 约束，超过时保留最新数据；分片数量受 MaxShardsPerSeries 约束。
// 读取策略：任何一行损坏都只跳过该行并登记缺口，绝不让进程崩溃。
// =============================================================================

const (
	historyGapsFile = "gaps.jsonl"
	historyFileExt  = ".jsonl"
	historyTempMark = ".tmp-"
)

// HistoryLimits 是存储上限与滚动策略。
type HistoryLimits struct {
	// MaxShardBytes 限制单个分片文件大小；超过时保留最新的数据点。
	MaxShardBytes int64
	// MaxShardsPerSeries 限制每个序列（指标 × 粒度）的分片文件数量。
	MaxShardsPerSeries int
	// FlushInterval 是内存索引落盘的最小间隔。
	FlushInterval time.Duration
	// MaxGapRecords 限制每个序列保留的缺口区间数量。
	MaxGapRecords int
}

// DefaultHistoryLimits 返回默认上限。
func DefaultHistoryLimits() HistoryLimits {
	return HistoryLimits{
		MaxShardBytes:      4 << 20, // 4 MiB
		MaxShardsPerSeries: 160,
		FlushInterval:      30 * time.Second,
		MaxGapRecords:      500,
	}
}

// DefaultHistoryDataDir 返回长期历史默认目录：<LAKEVIEW_DATA_DIR>/history，默认 data/history。
func DefaultHistoryDataDir() string {
	if value := strings.TrimSpace(os.Getenv("LAKEVIEW_DATA_DIR")); value != "" {
		return filepath.Join(value, "history")
	}
	return filepath.Join("data", "history")
}

// HistoryStoreOptions 是存储构造参数。
type HistoryStoreOptions struct {
	Dir       string
	Now       func() time.Time
	Retention map[HistoryGranularity]time.Duration
	Limits    HistoryLimits
	// SeedDemo 只在 LAKEVIEW_HISTORY_SEED=demo 时开启，默认关闭。
	SeedDemo bool
	Logger   func(format string, args ...any)
}

// HistoryStoreOptionsFromEnv 从环境变量构造选项：
//   - LAKEVIEW_DATA_DIR：数据目录（默认 data）；
//   - LAKEVIEW_HISTORY_SEED=demo：可选演示种子，默认关闭；
//   - LAKEVIEW_HISTORY_RETENTION_MINUTE / _HOUR / _DAY：保留期覆盖（Go duration 语法）。
func HistoryStoreOptionsFromEnv() HistoryStoreOptions {
	options := HistoryStoreOptions{
		Dir:      DefaultHistoryDataDir(),
		SeedDemo: strings.EqualFold(strings.TrimSpace(os.Getenv("LAKEVIEW_HISTORY_SEED")), "demo"),
	}
	overrides := map[HistoryGranularity]string{
		HistoryGranularityMinute: strings.TrimSpace(os.Getenv("LAKEVIEW_HISTORY_RETENTION_MINUTE")),
		HistoryGranularityHour:   strings.TrimSpace(os.Getenv("LAKEVIEW_HISTORY_RETENTION_HOUR")),
		HistoryGranularityDay:    strings.TrimSpace(os.Getenv("LAKEVIEW_HISTORY_RETENTION_DAY")),
	}
	for granularity, raw := range overrides {
		if raw == "" {
			continue
		}
		parsed, err := time.ParseDuration(raw)
		if err != nil || parsed <= 0 {
			log.Printf("history: 忽略非法的 %s 保留期覆盖值 %q", granularity.Label(), raw)
			continue
		}
		if options.Retention == nil {
			options.Retention = DefaultRetention()
		}
		options.Retention[granularity] = parsed
	}
	return options
}

// HistoryStore 是长期历史的本地文件存储。
// 所有公开方法都是并发安全的；Query 只读内存索引，不触碰磁盘。
type HistoryStore struct {
	mu        sync.Mutex
	dir       string
	now       func() time.Time
	retention map[HistoryGranularity]time.Duration
	limits    HistoryLimits
	seedDemo  bool
	logger    func(format string, args ...any)

	metrics map[string]*historyMetricStore
	// gaps 是落盘的缺口区间；detected 是加载期发现的损坏分片缺口（不落盘，避免重复）。
	gaps     map[string]map[HistoryGranularity][]HistoryGapRecord
	detected map[string]map[HistoryGranularity][]HistoryGapRecord
	// lastSample 记录每个指标最近一次样本时间，用于识别进程停机造成的采集中断。
	lastSample    map[string]time.Time
	loadedAt      time.Time
	lastFlush     time.Time
	seedApplied   bool
	corruptFiles  []string
	problems      []string
	flushFailures int
}

type historyMetricStore struct {
	definition HistoryMetricDefinition
	series     map[HistoryGranularity]*historySeriesIndex
	dirtyHours map[int64]struct{}
	dirtyDays  map[int64]struct{}
}

type historySeriesIndex struct {
	granularity HistoryGranularity
	points      map[int64]HistoryPoint
	dirtyShards map[string]struct{}
}

// NewHistoryStore 构造存储；不会立即访问磁盘，Load 才读取已有历史。
func NewHistoryStore(options HistoryStoreOptions) *HistoryStore {
	dir := strings.TrimSpace(options.Dir)
	if dir == "" {
		dir = DefaultHistoryDataDir()
	}
	now := options.Now
	if now == nil {
		now = time.Now
	}
	retention := DefaultRetention()
	for granularity, duration := range options.Retention {
		if duration > 0 {
			retention[granularity] = duration
		}
	}
	limits := DefaultHistoryLimits()
	if options.Limits.MaxShardBytes > 0 {
		limits.MaxShardBytes = options.Limits.MaxShardBytes
	}
	if options.Limits.MaxShardsPerSeries > 0 {
		limits.MaxShardsPerSeries = options.Limits.MaxShardsPerSeries
	}
	if options.Limits.FlushInterval > 0 {
		limits.FlushInterval = options.Limits.FlushInterval
	}
	if options.Limits.MaxGapRecords > 0 {
		limits.MaxGapRecords = options.Limits.MaxGapRecords
	}
	logger := options.Logger
	if logger == nil {
		logger = log.Printf
	}
	store := &HistoryStore{
		dir:        dir,
		now:        now,
		retention:  retention,
		limits:     limits,
		seedDemo:   options.SeedDemo,
		logger:     logger,
		metrics:    map[string]*historyMetricStore{},
		gaps:       map[string]map[HistoryGranularity][]HistoryGapRecord{},
		detected:   map[string]map[HistoryGranularity][]HistoryGapRecord{},
		lastSample: map[string]time.Time{},
	}
	for _, definition := range historyMetricDefinitions() {
		metric := &historyMetricStore{
			definition: definition,
			series:     map[HistoryGranularity]*historySeriesIndex{},
			dirtyHours: map[int64]struct{}{},
			dirtyDays:  map[int64]struct{}{},
		}
		for _, granularity := range HistoryGranularities() {
			metric.series[granularity] = &historySeriesIndex{
				granularity: granularity,
				points:      map[int64]HistoryPoint{},
				dirtyShards: map[string]struct{}{},
			}
		}
		store.metrics[definition.ID] = metric
		store.gaps[definition.ID] = map[HistoryGranularity][]HistoryGapRecord{}
		store.detected[definition.ID] = map[HistoryGranularity][]HistoryGapRecord{}
	}
	return store
}

// Dir 返回历史数据目录，便于日志与验证脚本确认落盘位置。
func (s *HistoryStore) Dir() string {
	return s.dir
}

// Problems 返回加载/写入过程中遇到的非致命问题，供 /history/metrics 的证据披露。
func (s *HistoryStore) Problems() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.problems...)
}

// CorruptFiles 返回加载时跳过的损坏文件。
func (s *HistoryStore) CorruptFiles() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.corruptFiles...)
}

func (s *HistoryStore) addProblemLocked(format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	s.problems = append(s.problems, message)
	if len(s.problems) > 50 {
		s.problems = s.problems[len(s.problems)-50:]
	}
	s.logger("history: %s", message)
}

// Load 读取已有历史分片并按需生成演示种子。
// 只有目录无法创建时才返回错误；损坏的分片/行会被跳过并登记为数据缺口。
func (s *HistoryStore) Load() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return fmt.Errorf("创建长期历史目录失败: %w", err)
	}
	for _, definition := range historyMetricDefinitions() {
		metric := s.metrics[definition.ID]
		for _, granularity := range HistoryGranularities() {
			s.loadSeriesLocked(metric, granularity)
		}
		s.loadGapsLocked(metric)
	}
	if s.seedDemo && !s.hasHistoryLocked() {
		s.seedDemoLocked()
	}
	s.loadedAt = s.now()
	return nil
}

// loadSeriesLocked 读取一个序列的全部分片。
func (s *HistoryStore) loadSeriesLocked(metric *historyMetricStore, granularity HistoryGranularity) {
	index := metric.series[granularity]
	dir := filepath.Join(s.dir, metric.definition.ID, string(granularity))
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !os.IsNotExist(err) {
			s.addProblemLocked("读取历史目录失败 %s：%v", dir, err)
		}
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, historyFileExt) || name == historyGapsFile {
			continue
		}
		path := filepath.Join(dir, name)
		shardKey := strings.TrimSuffix(name, historyFileExt)
		shardStart, shardEnd, ok := parseHistoryShardKey(granularity, shardKey)
		if !ok {
			s.addProblemLocked("忽略无法识别的历史分片文件：%s", path)
			continue
		}
		corruptLines, _ := s.readShardLocked(index, path, granularity)
		if corruptLines > 0 {
			if len(s.corruptFiles) < 20 {
				s.corruptFiles = append(s.corruptFiles, path)
			}
			s.detected[metric.definition.ID][granularity] = append(
				s.detected[metric.definition.ID][granularity],
				HistoryGapRecord{
					Granularity: granularity,
					From:        shardStart,
					To:          shardEnd,
					Reason:      fmt.Sprintf("历史分片损坏，已跳过 %d 行：%s", corruptLines, filepath.Base(path)),
					Origin:      OriginRuntime,
					RecordedAt:  s.now(),
				},
			)
		}
	}
	// 记录该序列最近一次样本时间：重启后第一次采样据此识别停机缺口。
	latest := time.Time{}
	for _, point := range index.points {
		if !point.HasValue() {
			continue
		}
		if latest.IsZero() || point.Timestamp.After(latest) {
			latest = point.Timestamp
		}
	}
	if !latest.IsZero() {
		last := s.lastSample[metric.definition.ID]
		if last.IsZero() || latest.After(last) {
			s.lastSample[metric.definition.ID] = latest
		}
	}
}

// readShardLocked 读取单个分片文件；返回损坏行数与成功载入行数。
func (s *HistoryStore) readShardLocked(index *historySeriesIndex, path string, granularity HistoryGranularity) (int, int) {
	file, err := os.Open(path)
	if err != nil {
		s.addProblemLocked("跳过无法打开的历史分片 %s：%v", path, err)
		return 1, 0
	}
	defer file.Close()
	corrupt, loaded := 0, 0
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var point HistoryPoint
		if err := json.Unmarshal([]byte(line), &point); err != nil || point.Timestamp.IsZero() || point.Gap {
			corrupt++
			continue
		}
		point.Timestamp = granularity.bucketStart(point.Timestamp)
		point.Expected = expectedSamples(granularity)
		index.points[point.Timestamp.Unix()] = point
		loaded++
	}
	if err := scanner.Err(); err != nil {
		s.addProblemLocked("读取历史分片 %s 时中断：%v", path, err)
		corrupt++
	}
	return corrupt, loaded
}

// loadGapsLocked 读取缺口记录。
func (s *HistoryStore) loadGapsLocked(metric *historyMetricStore) {
	path := filepath.Join(s.dir, metric.definition.ID, historyGapsFile)
	file, err := os.Open(path)
	if err != nil {
		if !os.IsNotExist(err) {
			s.addProblemLocked("读取缺口记录失败 %s：%v", path, err)
		}
		return
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var record HistoryGapRecord
		if err := json.Unmarshal([]byte(line), &record); err != nil || record.From.IsZero() || !record.To.After(record.From) {
			s.addProblemLocked("跳过无法解析的缺口记录：%s", filepath.Base(path))
			continue
		}
		if !record.Granularity.Valid() {
			record.Granularity = HistoryGranularityMinute
		}
		s.gaps[metric.definition.ID][record.Granularity] = append(s.gaps[metric.definition.ID][record.Granularity], record)
	}
	if err := scanner.Err(); err != nil {
		s.addProblemLocked("读取缺口记录 %s 时中断：%v", path, err)
	}
}

// hasHistoryLocked 判断是否已经有任何历史数据点。
func (s *HistoryStore) hasHistoryLocked() bool {
	for _, metric := range s.metrics {
		for _, granularity := range HistoryGranularities() {
			if len(metric.series[granularity].points) > 0 {
				return true
			}
		}
	}
	return false
}

// seedDemoLocked 生成确定性演示种子。
// 只填充空桶，不覆盖真实数据；每个点都标注 origin=demo，接口会写明“演示种子，非真实历史”。
func (s *HistoryStore) seedDemoLocked() {
	now := s.now().UTC()
	for _, definition := range historyMetricDefinitions() {
		metric := s.metrics[definition.ID]
		for _, granularity := range HistoryGranularities() {
			retention := s.retention[granularity]
			start := granularity.bucketStart(now.Add(-retention))
			index := metric.series[granularity]
			for bucket := start; !bucket.After(now); bucket = bucket.Add(granularity.BucketSize()) {
				if _, exists := index.points[bucket.Unix()]; exists {
					continue
				}
				value := demoSeedValue(definition, bucket, granularity)
				samples := expectedSamples(granularity)
				index.points[bucket.Unix()] = HistoryPoint{
					Timestamp: bucket,
					Value:     floatPtr(value),
					Samples:   samples,
					Expected:  samples,
					Coverage:  floatPtr(1),
					MinValue:  floatPtr(roundTo(value*.94, 4)),
					MaxValue:  floatPtr(roundTo(value*1.06, 4)),
					Origin:    OriginDemo,
				}
				index.dirtyShards[historyShardKey(granularity, bucket)] = struct{}{}
			}
		}
	}
	s.seedApplied = true
	// 演示种子直接落盘，避免进程再次重启时被当成“没有历史”重新生成不同的值。
	for _, metric := range s.metrics {
		for _, granularity := range HistoryGranularities() {
			_ = s.writeSeriesLocked(metric, granularity)
		}
	}
}

// demoSeedValue 用确定性波形生成演示值：同一 (指标, 粒度, 时间桶) 永远得到同一个值。
// 它不使用随机数，因此重启后重新生成的种子与之前一致。
func demoSeedValue(definition HistoryMetricDefinition, bucket time.Time, granularity HistoryGranularity) float64 {
	index := 0
	for position, candidate := range historyMetricDefinitions() {
		if candidate.ID == definition.ID {
			index = position
		}
	}
	phase := float64(bucket.Unix()) / float64(int64(granularity.BucketSize()/time.Second))
	wave := math.Sin(phase*.37+float64(index)*1.7)*.6 + math.Sin(phase*.11+float64(index))*.4
	noise := deterministicNoise(bucket.Unix(), index)
	value := definition.SeedBase * (1 + definition.SeedSwing*wave + definition.SeedSwing*.35*noise)
	if definition.ID == "storage" {
		// 容量单调缓慢增长，仍标注 origin=demo。
		days := float64(bucket.Unix()-demoSeedEpoch.Unix()) / 86400
		value = definition.SeedBase + days*.0006
	}
	return roundTo(math.Max(0, value), 4)
}

var demoSeedEpoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// deterministicNoise 返回 [-1, 1) 的确定性伪随机数（整数哈希，不使用随机源）。
func deterministicNoise(seed int64, salt int) float64 {
	value := uint64(seed)*6364136223846793005 + uint64(salt+1)*1442695040888963407
	value ^= value >> 33
	value *= 0xff51afd7ed558ccd
	value ^= value >> 33
	return float64(value%2000)/1000 - 1
}

// =============================================================================
// 写入
// =============================================================================

// RecordSample 记录一次原始采样（通常每 2 秒一次）。
// 同一采样槽重复写入是幂等的；过期样本会被丢弃；样本间隔过大时自动登记缺口。
func (s *HistoryStore) RecordSample(sample HistorySample) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := sample.At.UTC()
	if at.IsZero() {
		return errors.New("历史采样缺少时间戳")
	}
	tick := sample.Tick
	if tick == 0 {
		tick = at.UnixMilli() / int64(HistoryRawInterval/time.Millisecond)
	}
	origin := sample.Origin
	if origin == "" {
		origin = OriginSimulation
	}
	var firstErr error
	for _, definition := range historyMetricDefinitions() {
		value, ok := sample.Values[definition.ID]
		if !ok || math.IsNaN(value) || math.IsInf(value, 0) {
			continue
		}
		if err := s.recordMetricSampleLocked(definition.ID, at, tick, value, origin); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// RecordMetricSample 记录单个指标的一次采样，主要供测试和后续接入其它采样源使用。
func (s *HistoryStore) RecordMetricSample(metric string, at time.Time, tick int64, value float64, origin EvidenceOrigin) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.recordMetricSampleLocked(metric, at, tick, value, origin)
}

func (s *HistoryStore) recordMetricSampleLocked(metricID string, at time.Time, tick int64, value float64, origin EvidenceOrigin) error {
	metric, ok := s.metrics[metricID]
	if !ok {
		return fmt.Errorf("%w：%q", ErrHistoryMetricUnknown, metricID)
	}
	at = at.UTC()
	if origin == "" {
		origin = OriginSimulation
	}
	minuteRetention := s.retention[HistoryGranularityMinute]
	now := s.now().UTC()
	// 采集中断：把上一次样本到本次样本之间的空档登记为缺口（不插值）。
	if last, exists := s.lastSample[metricID]; exists && !last.IsZero() {
		if gap := at.Sub(last); gap > 3*HistoryRecorderInterval {
			s.addGapLocked(metricID, last.Add(HistoryRecorderInterval), at,
				fmt.Sprintf("采集中断：两次样本间隔 %s，超过 3 个采样周期", gap.Round(time.Second)), OriginRuntime)
		}
	}
	if last := s.lastSample[metricID]; at.After(last) {
		s.lastSample[metricID] = at
	}
	if at.Before(now.Add(-minuteRetention)) {
		// 超出分钟级保留期的样本不再写入；它不是缺口，因为保留期就是明确的边界。
		return nil
	}
	minuteStart := HistoryGranularityMinute.bucketStart(at)
	index := metric.series[HistoryGranularityMinute]
	key := minuteStart.Unix()
	bucket := historyBucketFromPoint(index.points[key])
	if !bucket.Add(value, tick, origin) {
		return nil // 同一采样槽已经计入：幂等
	}
	point := bucket.Point(minuteStart, HistoryGranularityMinute)
	// ticks 只保存在内存中，用于识别重复采样槽；不进入 JSON、不落盘。
	point.ticks = bucket.Ticks
	index.points[key] = point
	index.dirtyShards[historyShardKey(HistoryGranularityMinute, minuteStart)] = struct{}{}
	metric.dirtyHours[HistoryGranularityHour.bucketStart(minuteStart).Unix()] = struct{}{}
	return nil
}

// historyBucketFromPoint 从已有点恢复累加器。
// ticks 不落盘，因此重启后同一分钟内重复写入的样本只能在内存中识别；
// 记录协程总是按当前时间采样，不会重放历史采样槽。
func historyBucketFromPoint(point HistoryPoint) *historyBucket {
	bucket := &historyBucket{}
	if point.Value == nil || point.Samples <= 0 {
		return bucket
	}
	bucket.Sum = *point.Value * float64(point.Samples)
	bucket.Samples = point.Samples
	bucket.HasValue = true
	bucket.Min = *point.Value
	if point.MinValue != nil {
		bucket.Min = *point.MinValue
	}
	bucket.Max = *point.Value
	if point.MaxValue != nil {
		bucket.Max = *point.MaxValue
	}
	bucket.Origin = point.Origin
	if point.ticks != nil {
		bucket.Ticks = point.ticks
	}
	return bucket
}

// RecordGap 为所有指标的三个粒度登记同一段缺口。
func (s *HistoryStore) RecordGap(notice HistoryGapNotice) {
	s.mu.Lock()
	defer s.mu.Unlock()
	from, to := notice.From.UTC(), notice.To.UTC()
	if from.IsZero() || !to.After(from) {
		return
	}
	reason := strings.TrimSpace(notice.Reason)
	if reason == "" {
		reason = "采集中断，原因未记录"
	}
	for _, definition := range historyMetricDefinitions() {
		s.addGapLocked(definition.ID, from, to, reason, OriginRuntime)
	}
}

// addGapLocked 记录一个缺口区间；同一区间重复登记会被合并。
func (s *HistoryStore) addGapLocked(metricID string, from, to time.Time, reason string, origin EvidenceOrigin) {
	metric, ok := s.metrics[metricID]
	if !ok {
		return
	}
	for granularity := range metric.series {
		cutoff := s.now().UTC().Add(-s.retention[granularity])
		if !to.After(cutoff) {
			continue
		}
		start := from
		if start.Before(cutoff) {
			start = cutoff
		}
		if !to.After(start) {
			continue
		}
		record := HistoryGapRecord{
			Granularity: granularity,
			From:        start,
			To:          to,
			Reason:      reason,
			Origin:      origin,
			RecordedAt:  s.now().UTC(),
		}
		existing := s.gaps[metricID][granularity]
		duplicate := false
		for _, candidate := range existing {
			if candidate.From.Equal(record.From) && candidate.To.Equal(record.To) {
				duplicate = true
				break
			}
		}
		if duplicate {
			continue
		}
		existing = append(existing, record)
		if len(existing) > s.limits.MaxGapRecords {
			existing = existing[len(existing)-s.limits.MaxGapRecords:]
		}
		s.gaps[metricID][granularity] = existing
	}
}

// =============================================================================
// 落盘
// =============================================================================

// Flush 把内存索引写入磁盘：先重算小时/天级聚合，再执行保留期清理与分片写入。
func (s *HistoryStore) Flush() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.flushLocked(s.now().UTC())
}

// FlushIfDue 按 FlushInterval 节流落盘。
func (s *HistoryStore) FlushIfDue(now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now = now.UTC()
	if s.limits.FlushInterval > 0 && !s.lastFlush.IsZero() && now.Sub(s.lastFlush) < s.limits.FlushInterval {
		return nil
	}
	return s.flushLocked(now)
}

func (s *HistoryStore) flushLocked(now time.Time) error {
	var firstErr error
	for _, metric := range s.metrics {
		s.rebuildAggregatesLocked(metric, now)
	}
	s.pruneLocked(now)
	for _, metric := range s.metrics {
		for _, granularity := range HistoryGranularities() {
			if err := s.writeSeriesLocked(metric, granularity); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				s.flushFailures++
			}
		}
		if err := s.writeGapsLocked(metric); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	s.lastFlush = now
	return firstErr
}

// rebuildAggregatesLocked 重算小时级与天级降采样。
// 重算按桶起点整体覆盖，因此重复执行不会重复累加（幂等）。
func (s *HistoryStore) rebuildAggregatesLocked(metric *historyMetricStore, now time.Time) {
	if len(metric.dirtyHours) == 0 && len(metric.dirtyDays) == 0 {
		return
	}
	minuteIndex := metric.series[HistoryGranularityMinute]
	hourIndex := metric.series[HistoryGranularityHour]
	dayIndex := metric.series[HistoryGranularityDay]
	dirtyHours := make([]int64, 0, len(metric.dirtyHours))
	for key := range metric.dirtyHours {
		dirtyHours = append(dirtyHours, key)
	}
	sort.Slice(dirtyHours, func(i, j int) bool { return dirtyHours[i] < dirtyHours[j] })
	for _, hourUnix := range dirtyHours {
		start := time.Unix(hourUnix, 0).UTC()
		children := collectHistoryPoints(minuteIndex.points, start, start.Add(time.Hour))
		point, ok := aggregateHistoryPoints(start, HistoryGranularityHour, children)
		if !ok {
			continue
		}
		hourIndex.points[hourUnix] = point
		hourIndex.dirtyShards[historyShardKey(HistoryGranularityHour, start)] = struct{}{}
		metric.dirtyDays[HistoryGranularityDay.bucketStart(start).Unix()] = struct{}{}
	}
	dirtyDays := make([]int64, 0, len(metric.dirtyDays))
	for key := range metric.dirtyDays {
		dirtyDays = append(dirtyDays, key)
	}
	sort.Slice(dirtyDays, func(i, j int) bool { return dirtyDays[i] < dirtyDays[j] })
	for _, dayUnix := range dirtyDays {
		start := time.Unix(dayUnix, 0).UTC()
		children := collectHistoryPoints(hourIndex.points, start, start.Add(24*time.Hour))
		point, ok := aggregateHistoryPoints(start, HistoryGranularityDay, children)
		if !ok {
			continue
		}
		dayIndex.points[dayUnix] = point
		dayIndex.dirtyShards[historyShardKey(HistoryGranularityDay, start)] = struct{}{}
	}
	clear(metric.dirtyHours)
	clear(metric.dirtyDays)
}

// pruneLocked 按保留期清理过期点与过期缺口记录。
func (s *HistoryStore) pruneLocked(now time.Time) {
	for _, metric := range s.metrics {
		for _, granularity := range HistoryGranularities() {
			index := metric.series[granularity]
			cutoff := now.Add(-s.retention[granularity])
			for key, point := range index.points {
				if point.Timestamp.Add(granularity.BucketSize()).After(cutoff) {
					continue
				}
				delete(index.points, key)
				index.dirtyShards[historyShardKey(granularity, point.Timestamp)] = struct{}{}
			}
			records := s.gaps[metric.definition.ID][granularity]
			kept := records[:0]
			for _, record := range records {
				if record.To.After(cutoff) {
					kept = append(kept, record)
				}
			}
			s.gaps[metric.definition.ID][granularity] = kept
			detected := s.detected[metric.definition.ID][granularity]
			keptDetected := detected[:0]
			for _, record := range detected {
				if record.To.After(cutoff) {
					keptDetected = append(keptDetected, record)
				}
			}
			s.detected[metric.definition.ID][granularity] = keptDetected
		}
	}
}

// writeSeriesLocked 把脏分片整体重写；空分片直接删除（这就是保留期清理的落盘部分）。
func (s *HistoryStore) writeSeriesLocked(metric *historyMetricStore, granularity HistoryGranularity) error {
	index := metric.series[granularity]
	if len(index.dirtyShards) == 0 {
		return nil
	}
	dir := filepath.Join(s.dir, metric.definition.ID, string(granularity))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		s.addProblemLocked("创建历史分片目录失败 %s：%v", dir, err)
		return err
	}
	shardKeys := make([]string, 0, len(index.dirtyShards))
	for key := range index.dirtyShards {
		shardKeys = append(shardKeys, key)
	}
	sort.Strings(shardKeys)
	var firstErr error
	for _, shardKey := range shardKeys {
		start, end, ok := parseHistoryShardKey(granularity, shardKey)
		if !ok {
			delete(index.dirtyShards, shardKey)
			continue
		}
		path := filepath.Join(dir, shardKey+historyFileExt)
		points := collectHistoryPoints(index.points, start, end)
		if len(points) == 0 {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) && firstErr == nil {
				firstErr = err
			}
			delete(index.dirtyShards, shardKey)
			continue
		}
		data, dropped := encodeHistoryPoints(points, s.limits.MaxShardBytes)
		if dropped > 0 {
			s.addProblemLocked("历史分片 %s 超过 %d 字节上限，已丢弃最旧的 %d 个数据点", path, s.limits.MaxShardBytes, dropped)
		}
		if err := writeFileAtomic(path, data); err != nil {
			s.addProblemLocked("写入历史分片失败 %s：%v", path, err)
			s.addGapLocked(metric.definition.ID, start, end, "历史写入失败："+err.Error(), OriginRuntime)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		delete(index.dirtyShards, shardKey)
	}
	if err := s.enforceShardLimitLocked(metric, granularity, dir); err != nil && firstErr == nil {
		firstErr = err
	}
	return firstErr
}

// enforceShardLimitLocked 保证序列的分片数量不超过 MaxShardsPerSeries。
// 超出时按“最旧优先”删除分片，并把被删除的区间登记为数据缺口：
// 因为容量上限而丢掉数据必须留痕，不能静默消失。
func (s *HistoryStore) enforceShardLimitLocked(metric *historyMetricStore, granularity HistoryGranularity, dir string) error {
	limit := s.limits.MaxShardsPerSeries
	if limit <= 0 {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	keys := make([]string, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, historyFileExt) || name == historyGapsFile {
			continue
		}
		keys = append(keys, strings.TrimSuffix(name, historyFileExt))
	}
	if len(keys) <= limit {
		return nil
	}
	// 三种分片键（2006-01-02T15 / 2006-01-02 / 2006-01）都按字典序等于时间序。
	sort.Strings(keys)
	index := metric.series[granularity]
	var firstErr error
	for _, key := range keys[:len(keys)-limit] {
		start, end, ok := parseHistoryShardKey(granularity, key)
		if !ok {
			continue
		}
		path := filepath.Join(dir, key+historyFileExt)
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for pointKey, point := range index.points {
			if point.Timestamp.Before(start) || !point.Timestamp.Before(end) {
				continue
			}
			delete(index.points, pointKey)
		}
		delete(index.dirtyShards, key)
		s.addProblemLocked("历史分片数量超过上限 %d，已按最旧优先删除 %s", limit, filepath.Base(path))
		s.addGapLocked(metric.definition.ID, start, end, "历史分片数量超过上限，已按最旧优先清理", OriginRuntime)
	}
	return firstErr
}

// writeGapsLocked 原子重写缺口记录文件。
func (s *HistoryStore) writeGapsLocked(metric *historyMetricStore) error {
	records := make([]HistoryGapRecord, 0, 8)
	for _, granularity := range HistoryGranularities() {
		records = append(records, s.gaps[metric.definition.ID][granularity]...)
	}
	sort.SliceStable(records, func(i, j int) bool {
		if records[i].From.Equal(records[j].From) {
			return records[i].Granularity < records[j].Granularity
		}
		return records[i].From.Before(records[j].From)
	})
	path := filepath.Join(s.dir, metric.definition.ID, historyGapsFile)
	if len(records) == 0 {
		if _, err := os.Stat(path); err == nil {
			// 没有缺口时保留空文件，避免反复创建/删除。
			return writeFileAtomic(path, nil)
		}
		return nil
	}
	var builder strings.Builder
	for _, record := range records {
		encoded, err := json.Marshal(record)
		if err != nil {
			continue
		}
		builder.Write(encoded)
		builder.WriteByte('\n')
	}
	if err := writeFileAtomic(path, []byte(builder.String())); err != nil {
		s.addProblemLocked("写入缺口记录失败 %s：%v", path, err)
		return err
	}
	return nil
}

// encodeHistoryPoints 把数据点编码为 JSONL；超过大小上限时保留最新的点。
// 至少保留最后一行，避免出现“文件存在但没有任何数据”的情况。
func encodeHistoryPoints(points []HistoryPoint, maxBytes int64) ([]byte, int) {
	if len(points) == 0 {
		return nil, 0
	}
	lines := make([][]byte, 0, len(points))
	for _, point := range points {
		encoded, err := json.Marshal(point)
		if err != nil {
			continue
		}
		lines = append(lines, encoded)
	}
	if len(lines) == 0 {
		return nil, len(points)
	}
	start := len(lines) - 1
	total := int64(len(lines[start]) + 1)
	for index := start - 1; index >= 0; index-- {
		size := int64(len(lines[index]) + 1)
		if maxBytes > 0 && total+size > maxBytes {
			break
		}
		total += size
		start = index
	}
	var builder strings.Builder
	for _, line := range lines[start:] {
		builder.Write(line)
		builder.WriteByte('\n')
	}
	return []byte(builder.String()), start
}

// writeFileAtomic 用临时文件 + rename 原子写入，避免读到写了一半的分片。
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, "."+filepath.Base(path)+historyTempMark+"*")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	cleanup := func() {
		_ = temp.Close()
		_ = os.Remove(tempPath)
	}
	if _, err := temp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := temp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempPath)
		return err
	}
	if err := os.Rename(tempPath, path); err != nil {
		_ = os.Remove(tempPath)
		return err
	}
	return nil
}

// =============================================================================
// 分片命名
// =============================================================================

// historyShardKey 返回一个时间桶所属的分片键。
func historyShardKey(granularity HistoryGranularity, at time.Time) string {
	at = at.UTC()
	switch granularity {
	case HistoryGranularityMinute:
		return at.Format("2006-01-02T15")
	case HistoryGranularityHour:
		return at.Format("2006-01-02")
	default:
		return at.Format("2006-01")
	}
}

// parseHistoryShardKey 解析分片键，返回分片覆盖的时间区间。
func parseHistoryShardKey(granularity HistoryGranularity, key string) (time.Time, time.Time, bool) {
	switch granularity {
	case HistoryGranularityMinute:
		start, err := time.ParseInLocation("2006-01-02T15", key, time.UTC)
		if err != nil {
			return time.Time{}, time.Time{}, false
		}
		return start, start.Add(time.Hour), true
	case HistoryGranularityHour:
		start, err := time.ParseInLocation("2006-01-02", key, time.UTC)
		if err != nil {
			return time.Time{}, time.Time{}, false
		}
		return start, start.Add(24 * time.Hour), true
	case HistoryGranularityDay:
		start, err := time.ParseInLocation("2006-01", key, time.UTC)
		if err != nil {
			return time.Time{}, time.Time{}, false
		}
		return start, start.AddDate(0, 1, 0), true
	default:
		return time.Time{}, time.Time{}, false
	}
}

// collectHistoryPoints 返回 [from, to) 区间内按时间升序排列的数据点。
func collectHistoryPoints(points map[int64]HistoryPoint, from, to time.Time) []HistoryPoint {
	out := make([]HistoryPoint, 0, 16)
	for _, point := range points {
		if point.Timestamp.Before(from) || !point.Timestamp.Before(to) {
			continue
		}
		out = append(out, point)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Timestamp.Before(out[j].Timestamp) })
	return out
}

// =============================================================================
// 查询
// =============================================================================

// Query 返回单个指标 + 粒度的历史序列。
// 未知指标/粒度、非法窗口返回错误（HTTP 400）；窗口超出保留期返回 ErrHistoryRangeExpired。
// 窗口内没有任何已积累数据时返回 state=not-collected 的空壳序列：
// 保留期、采样间隔与降采样规则仍然随载荷返回，避免前端为了解释“为什么没有数据”而编造内容。
func (s *HistoryStore) Query(request HistoryRequest, now time.Time) (Record[HistorySeries], error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now = now.UTC()
	definition, ok := historyMetricDefinition(request.Metric)
	if !ok {
		return Record[HistorySeries]{}, fmt.Errorf("%w：%q", ErrHistoryMetricUnknown, request.Metric)
	}
	if !request.Granularity.Valid() {
		return Record[HistorySeries]{}, fmt.Errorf("%w：%q", ErrHistoryGranularityInvalid, request.Granularity)
	}
	metric := s.metrics[definition.ID]
	granularity := request.Granularity
	retention := s.retention[granularity]
	cutoff := now.Add(-retention)
	to := request.To.UTC()
	clamped := false
	if to.After(now) {
		to = now
		clamped = true
	}
	from := request.From.UTC()
	if from.Before(cutoff) {
		return Record[HistorySeries]{}, fmt.Errorf("%w：%s级保留期为 %s，起点 %s 早于保留期起点 %s",
			ErrHistoryRangeExpired, granularity.Label(), describeHistoryDuration(retention),
			from.Format(time.RFC3339), cutoff.Format(time.RFC3339))
	}
	if !to.After(from) {
		return Record[HistorySeries]{}, fmt.Errorf("%w：from 必须早于 to", ErrHistoryRangeInvalid)
	}
	available := s.rangeLocked(metric, granularity)
	points, gaps := s.buildPointsLocked(metric, granularity, from, to, available)
	stats := historyStats(points, granularity)
	latest := time.Time{}
	if available.HasData() {
		latest = *available.To
	}
	if stats.LastPoint != nil {
		latest = *stats.LastPoint
	}
	timestampSource := HistoryTimestampLocalClock
	switch {
	case stats.DemoPoints > 0 && stats.DemoPoints >= stats.Points:
		timestampSource = HistoryTimestampDemoSeed
	case stats.Points > 0:
		timestampSource = HistoryTimestampGenerator
	}
	comparison := s.comparisonLocked(metric, granularity, from, to, now)
	evidence := s.evidenceLocked(definition, granularity, stats, latest, retention)
	series := HistorySeries{
		Metric:               definition.ID,
		MetricLabel:          definition.Label,
		Granularity:          granularity,
		Unit:                 definition.Unit,
		Points:               points,
		Gaps:                 gaps,
		Range:                historyRequestedRange(request, from, to, clamped),
		Available:            available,
		Retention:            historyRetentionOf(granularity, retention),
		Sampling:             historySamplingOf(granularity),
		Downsample:           historyDownsampleRuleOf(granularity),
		Comparison:           comparison,
		TimestampSource:      timestampSource,
		TimestampSourceLabel: timestampSource.Label(),
		Stats:                stats,
		DemoSeed:             stats.DemoPoints > 0,
		Evidence:             evidence,
	}
	state, reason := historyWindowState(available, from, to, stats, granularity)
	record := Record[HistorySeries]{
		State:      state,
		Value:      &series,
		Evidence:   evidence,
		Reason:     reason,
		ObservedAt: evidence.ObservedAt,
	}
	return record, nil
}

// historyRequestedRange 记录本次查询实际生效的范围。
func historyRequestedRange(request HistoryRequest, from, to time.Time, clamped bool) HistoryRequestedRange {
	out := HistoryRequestedRange{From: from, To: to, RequestedTo: request.To.UTC(), Defaulted: request.Defaulted, Clamped: clamped}
	switch {
	case clamped && request.Defaulted:
		out.Note = "to 晚于当前时间，已截断到当前时刻；from 使用默认窗口"
	case clamped:
		out.Note = "to 晚于当前时间，已截断到当前时刻"
	case request.Defaulted:
		out.Note = "未提供完整 from/to，已使用该粒度的默认窗口"
	}
	return out
}

// historyWindowState 决定本次窗口的空状态：未积累 / 空窗口 / 已采集。
func historyWindowState(available HistoryRange, from, to time.Time, stats HistorySeriesStats, granularity HistoryGranularity) (DataState, string) {
	if !available.HasData() {
		return DataStateNotCollected, "尚无历史 · 尚未积累：长期历史从控制面首次运行开始积累，启动前的样本不会被回填，也不使用插值或 0 占位"
	}
	bucket := granularity.BucketSize()
	availableStart := *available.From
	availableEnd := available.To.Add(bucket)
	switch {
	case stats.Points > 0:
		return DataStateCollected, ""
	case !to.After(availableStart):
		return DataStateNotCollected, fmt.Sprintf("该窗口早于已积累历史起点 %s：更早的样本从未被采集，不会被回填",
			availableStart.Format(time.RFC3339))
	case !from.Before(availableEnd):
		return DataStateNotCollected, fmt.Sprintf("该窗口晚于最新样本 %s：这段时间的历史尚未积累",
			available.To.Format(time.RFC3339))
	default:
		return DataStateEmpty, "该窗口位于已积累历史范围内，但没有任何采样点：采集中断期间不会用插值或 0 填补"
	}
}

// buildPointsLocked 生成窗口内的数据点与缺口列表。
// 缺口的取法：窗口与已积累范围的重叠部分里，凡是索引中没有真实点的桶都生成缺口标记；
// 已积累范围之外的部分不会被说成“缺口”，因为那里从来没有采集过。
func (s *HistoryStore) buildPointsLocked(metric *historyMetricStore, granularity HistoryGranularity, from, to time.Time, available HistoryRange) ([]HistoryPoint, []HistoryGap) {
	index := metric.series[granularity]
	points := make([]HistoryPoint, 0, 24)
	// 从未采集过的序列不生成任何缺口标记：那里没有“缺口”，只有“尚未积累”。
	if !available.HasData() {
		return points, nil
	}
	spanFrom, spanTo := from, to
	if available.From.After(spanFrom) {
		spanFrom = *available.From
	}
	lastEnd := available.To.Add(granularity.BucketSize())
	if lastEnd.Before(spanTo) {
		spanTo = lastEnd
	}
	if !spanTo.After(spanFrom) {
		return points, nil
	}
	start := granularity.bucketStart(spanFrom)
	for bucket := start; bucket.Before(spanTo); bucket = bucket.Add(granularity.BucketSize()) {
		if point, ok := index.points[bucket.Unix()]; ok {
			points = append(points, point)
			continue
		}
		reason, origin := s.gapReasonLocked(metric.definition.ID, granularity, bucket)
		points = append(points, HistoryPoint{
			Timestamp: bucket,
			Expected:  expectedSamples(granularity),
			Gap:       true,
			GapReason: reason,
			Origin:    origin,
		})
	}
	return points, mergeHistoryGaps(points, granularity)
}

// gapReasonLocked 返回某个缺失桶的缺口原因：优先使用已登记的缺口区间，否则给出通用说明。
func (s *HistoryStore) gapReasonLocked(metricID string, granularity HistoryGranularity, bucket time.Time) (string, EvidenceOrigin) {
	end := bucket.Add(granularity.BucketSize())
	candidates := append([]HistoryGapRecord(nil), s.gaps[metricID][granularity]...)
	candidates = append(candidates, s.detected[metricID][granularity]...)
	best := ""
	origin := OriginRuntime
	for _, record := range candidates {
		if record.To.After(bucket) && record.From.Before(end) {
			if best == "" || len(record.Reason) > len(best) {
				best = record.Reason
				origin = record.Origin
			}
		}
	}
	if best != "" {
		return best, origin
	}
	return "该时间桶没有采集到样本（未登记具体原因）", OriginRuntime
}

// mergeHistoryGaps 把连续的缺口标记点合并为区间。
func mergeHistoryGaps(points []HistoryPoint, granularity HistoryGranularity) []HistoryGap {
	gaps := make([]HistoryGap, 0, 4)
	var current *HistoryGap
	flush := func() {
		if current != nil {
			gaps = append(gaps, *current)
			current = nil
		}
	}
	for _, point := range points {
		if !point.Gap {
			flush()
			continue
		}
		end := point.Timestamp.Add(granularity.BucketSize())
		if current != nil && current.To.Equal(point.Timestamp) && current.Reason == point.GapReason {
			current.To = end
			current.MissingBuckets++
			continue
		}
		flush()
		current = &HistoryGap{From: point.Timestamp, To: end, Reason: point.GapReason, MissingBuckets: 1, Origin: point.Origin}
	}
	flush()
	return gaps
}

// historyStats 汇总窗口内的统计量。
func historyStats(points []HistoryPoint, granularity HistoryGranularity) HistorySeriesStats {
	stats := HistorySeriesStats{}
	expected := 0
	for _, point := range points {
		if point.Gap {
			stats.GapMarkers++
			continue
		}
		if !point.HasValue() {
			continue
		}
		stats.Points++
		stats.Samples += point.Samples
		expected += point.Expected
		if point.Origin == OriginDemo {
			stats.DemoPoints++
		} else {
			stats.LivePoints++
		}
		timestamp := point.Timestamp
		if stats.FirstPoint == nil || timestamp.Before(*stats.FirstPoint) {
			copied := timestamp
			stats.FirstPoint = &copied
		}
		if stats.LastPoint == nil || timestamp.After(*stats.LastPoint) {
			copied := timestamp
			stats.LastPoint = &copied
		}
	}
	stats.ExpectedSamples = expected
	if expected > 0 {
		stats.Coverage = floatPtr(roundTo(math.Min(1, float64(stats.Samples)/float64(expected)), 4))
	}
	return stats
}

// rangeLocked 计算某一粒度当前已积累的范围。
func (s *HistoryStore) rangeLocked(metric *historyMetricStore, granularity HistoryGranularity) HistoryRange {
	index := metric.series[granularity]
	out := HistoryRange{Origin: OriginSimulation}
	var first, last time.Time
	points, demos := 0, 0
	hasRuntime, hasSimulation := false, false
	for _, point := range index.points {
		if !point.HasValue() {
			continue
		}
		points++
		switch point.Origin {
		case OriginDemo:
			demos++
		case OriginRuntime:
			hasRuntime = true
		case OriginSimulation:
			hasSimulation = true
		}
		if first.IsZero() || point.Timestamp.Before(first) {
			first = point.Timestamp
		}
		if last.IsZero() || point.Timestamp.After(last) {
			last = point.Timestamp
		}
	}
	out.Points = points
	out.DemoPoints = demos
	if points > 0 {
		out.From = &first
		out.To = &last
		buckets := int(last.Sub(first)/granularity.BucketSize()) + 1
		out.Buckets = buckets
		if buckets > points {
			out.Gaps = buckets - points
		}
		switch {
		case demos == points:
			out.Origin = OriginDemo
		case hasRuntime:
			out.Origin = OriginRuntime
		case hasSimulation:
			out.Origin = OriginSimulation
		}
	}
	return out
}

// comparisonLocked 计算三类基线比较。
func (s *HistoryStore) comparisonLocked(metric *historyMetricStore, granularity HistoryGranularity, from, to time.Time, now time.Time) HistoryComparison {
	index := metric.series[granularity]
	bucket := granularity.BucketSize()
	window := to.Sub(from)
	comparisons := make([]HistoryComparisonEntry, 0, 3)
	allPoints := make([]HistoryPoint, 0, len(index.points))
	for _, point := range index.points {
		allPoints = append(allPoints, point)
	}

	current := windowStats(allPoints, from, to, granularity)
	previousFrom := from.Add(-window)
	previous := windowStats(allPoints, previousFrom, from, granularity)
	comparisons = append(comparisons, compareWindow(
		"previous-equal-window", "前序等长窗口",
		current, previous, HistoryComparisonMinimumSamples,
	))

	// 环比：最近一个完整桶 vs 紧邻的上一个桶（点对点，避免与“前序等长窗口”重复）。
	lastComplete := granularity.bucketStart(to).Add(-bucket)
	sequentialCurrent := windowStats(allPoints, lastComplete, lastComplete.Add(bucket), granularity)
	sequentialBaseline := windowStats(allPoints, lastComplete.Add(-bucket), lastComplete, granularity)
	comparisons = append(comparisons, compareWindow(
		"previous-period", "环比（上一周期）",
		sequentialCurrent, sequentialBaseline, HistoryComparisonMinimumSamples,
	))

	// 同比：分钟级对比上一日同时段，小时/天级对比上一周同时段。
	shift := -7 * 24 * time.Hour
	label := "同比（上一周同时段）"
	if granularity == HistoryGranularityMinute {
		shift = -24 * time.Hour
		label = "同比（上一日同时段）"
	}
	yearOverYear := windowStats(allPoints, from.Add(shift), to.Add(shift), granularity)
	comparisons = append(comparisons, compareWindow(
		"same-period-shift", label,
		current, yearOverYear, HistoryComparisonMinimumSamples,
	))

	return HistoryComparison{
		Granularity:    granularity,
		MinimumSamples: HistoryComparisonMinimumSamples,
		Comparisons:    comparisons,
		Note: "前序等长窗口对比紧邻当前窗口的等长区间；环比对比最近一个完整桶与上一个桶；" +
			"同比按粒度回看一日（分钟级）或一周（小时/天级）。任一窗口样本少于 3 个或覆盖率低于 " +
			"50% 时只返回 insufficient-samples，不计算确定变化率。",
	}
}

// evidenceLocked 构造序列证据元数据。
func (s *HistoryStore) evidenceLocked(definition HistoryMetricDefinition, granularity HistoryGranularity, stats HistorySeriesStats, latest time.Time, retention time.Duration) EvidenceMeta {
	window := fmt.Sprintf("%s级历史 · 窗口 %d 点 · 样本 %d · 缺口标记 %d", granularity.Label(), stats.Points, stats.Samples, stats.GapMarkers)
	switch {
	case stats.Points == 0:
		return ConfigurationEvidence(
			"control/history.go 长期历史记录器",
			"尚未积累样本："+window,
			WithUnit(definition.Unit),
			WithRetention(describeHistoryDuration(retention)),
		)
	case stats.DemoPoints >= stats.Points:
		return DemoEvidence(
			"演示种子（LAKEVIEW_HISTORY_SEED=demo）· 演示种子，非真实历史",
			window,
			WithUnit(definition.Unit),
			WithRetention(describeHistoryDuration(retention)),
		)
	default:
		observed := latest
		if observed.IsZero() {
			observed = s.now().UTC()
		}
		return SimulationEvidence(
			observed,
			"monitor-generator 2 秒采样 → 分钟/小时/天聚合",
			window,
			WithUnit(definition.Unit),
			WithRetention(describeHistoryDuration(retention)),
		)
	}
}

// MetricInfo 返回可查询指标目录 Collection[HistoryMetricInfo]。
func (s *HistoryStore) MetricInfo(now time.Time) Collection[HistoryMetricInfo] {
	s.mu.Lock()
	defer s.mu.Unlock()
	now = now.UTC()
	items := make([]HistoryMetricInfo, 0, len(s.metrics))
	for _, definition := range historyMetricDefinitions() {
		metric := s.metrics[definition.ID]
		info := HistoryMetricInfo{
			ID:            definition.ID,
			Label:         definition.Label,
			Unit:          definition.Unit,
			Description:   definition.Description,
			Granularities: HistoryGranularities(),
			Retention:     map[HistoryGranularity]HistoryRetention{},
			Sampling:      map[HistoryGranularity]HistorySampling{},
			Downsample:    map[HistoryGranularity]HistoryDownsampleRule{},
			Available:     map[HistoryGranularity]HistoryRange{},
		}
		for _, granularity := range HistoryGranularities() {
			info.Retention[granularity] = historyRetentionOf(granularity, s.retention[granularity])
			info.Sampling[granularity] = historySamplingOf(granularity)
			info.Downsample[granularity] = historyDownsampleRuleOf(granularity)
			info.Available[granularity] = s.rangeLocked(metric, granularity)
		}
		info.Evidence = ConfigurationEvidence(
			"control/history.go 长期历史目录",
			fmt.Sprintf("%s · 粒度 %s", definition.Description, describeGranularityList(HistoryGranularities())),
			WithUnit(definition.Unit),
			WithRetention(describeGranularityRetention(s.retention)),
		)
		if available := info.Available[HistoryGranularityMinute]; available.HasData() {
			if available.Origin == OriginDemo {
				info.Evidence = DemoEvidence("演示种子（LAKEVIEW_HISTORY_SEED=demo）· 演示种子，非真实历史", definition.Description,
					WithUnit(definition.Unit),
					WithRetention(describeGranularityRetention(s.retention)))
			} else {
				info.Evidence = SimulationEvidence(*available.To, "monitor-generator 2 秒采样", definition.Description,
					WithUnit(definition.Unit),
					WithRetention(describeGranularityRetention(s.retention)))
			}
		}
		items = append(items, info)
	}
	evidence := ConfigurationEvidence(
		"control/history.go 长期历史目录",
		"可查询指标、粒度、保留期与已积累范围",
		WithRetention(describeGranularityRetention(s.retention)),
	)
	if problems := s.problems; len(problems) > 0 {
		evidence.Window = fmt.Sprintf("%s · 加载问题 %d 条", evidence.Window, len(problems))
	}
	collection := NewCollection(items, evidence)
	collection.ObservedAt = &now
	return collection
}

func describeGranularityList(granularities []HistoryGranularity) string {
	parts := make([]string, 0, len(granularities))
	for _, granularity := range granularities {
		parts = append(parts, granularity.Label())
	}
	return strings.Join(parts, " / ")
}

func describeGranularityRetention(retention map[HistoryGranularity]time.Duration) string {
	parts := make([]string, 0, len(retention))
	for _, granularity := range HistoryGranularities() {
		parts = append(parts, fmt.Sprintf("%s %s", granularity.Label(), describeHistoryDuration(retention[granularity])))
	}
	return strings.Join(parts, " · ")
}

// =============================================================================
// State 接线
// =============================================================================

// SetHistoryStore 挂载长期历史存储；HTTP 接口与记录协程都通过它访问同一实例。
func (s *State) SetHistoryStore(store *HistoryStore) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.history = store
}

// HistoryStore 返回已挂载的长期历史存储；未挂载时为 nil。
func (s *State) HistoryStore() *HistoryStore {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.history
}
