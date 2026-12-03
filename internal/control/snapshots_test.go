package control

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// 辅助函数
// ---------------------------------------------------------------------------

func assertDemoSnapshotEvidence(t *testing.T, name string, meta EvidenceMeta) {
	t.Helper()
	if !meta.Valid() || meta.Origin != OriginDemo {
		t.Errorf("%s 必须是合法的 demo 证据：%+v", name, meta)
	}
	if meta.Source != "内置快照演示数据" {
		t.Errorf("%s 的 source 必须写明内置快照演示数据，得到 %q", name, meta.Source)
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

func assertSnapshotBlockEvidence(t *testing.T, name string, collected bool, reason string, hasValue bool, meta EvidenceMeta) {
	t.Helper()
	assertDemoSnapshotEvidence(t, name, meta)
	if collected && !hasValue {
		t.Errorf("%s 声明 collected=true 但 value 为 nil", name)
	}
	if !collected {
		if hasValue {
			t.Errorf("%s 未采集时 value 必须为 nil", name)
		}
		if strings.TrimSpace(reason) == "" {
			t.Errorf("%s 未采集时必须写明原因", name)
		}
	}
}

func snapshotDetailForTest(t *testing.T, state *State, assetID string) SnapshotDetail {
	t.Helper()
	detail, err := state.AssetSnapshots(assetID, MaxSnapshotsLimit)
	if err != nil {
		t.Fatalf("资产 %q 的快照明细应存在：%v", assetID, err)
	}
	return detail
}

func maintenanceDetailForTest(t *testing.T, state *State, assetID string) MaintenanceDetail {
	t.Helper()
	detail, err := state.AssetMaintenance(assetID)
	if err != nil {
		t.Fatalf("资产 %q 的维护明细应存在：%v", assetID, err)
	}
	return detail
}

func assetByID(t *testing.T, state *State, assetID string) Asset {
	t.Helper()
	for _, asset := range state.Snapshot().Assets {
		if asset.ID == assetID {
			return asset
		}
	}
	t.Fatalf("演示目录中不存在资产 %q", assetID)
	return Asset{}
}

func snapshotIDSet(list []TableSnapshot) map[string]TableSnapshot {
	out := make(map[string]TableSnapshot, len(list))
	for _, snapshot := range list {
		out[snapshot.SnapshotID] = snapshot
	}
	return out
}

// ---------------------------------------------------------------------------
// 演示数据形态：5 张资产互不相同
// ---------------------------------------------------------------------------

func TestSnapshotDemoShapes(t *testing.T) {
	state := NewState()
	for _, assetID := range []string{"orders", "events", "inventory", "payment"} {
		asset := assetByID(t, state, assetID)
		detail := snapshotDetailForTest(t, state, assetID)
		if !detail.HasPhysicalLayout {
			t.Fatalf("%s 应有物理布局", assetID)
		}
		if !detail.Snapshots.Available() || len(detail.Snapshots.Value.Snapshots) < 8 {
			t.Fatalf("%s 至少需要 8 个快照：%+v", assetID, detail.Snapshots)
		}
		current := detail.CurrentSnapshot
		if current == nil || !current.IsCurrent || current.SnapshotID != asset.CurrentSnapshotID {
			t.Fatalf("%s 的当前快照必须与 Asset.currentSnapshotId 一致：%+v vs %s", assetID, current, asset.CurrentSnapshotID)
		}
		if asset.SnapshotCommittedAt == nil || current.CommittedAt == nil || !current.CommittedAt.Equal(*asset.SnapshotCommittedAt) {
			t.Fatalf("%s 的当前快照提交时间必须与 Asset.snapshotCommittedAt 一致", assetID)
		}
		if detail.Snapshots.Value.LifetimeSnapshotCount != asset.Snapshots {
			t.Fatalf("%s 的生命周期快照数必须与 Asset.snapshots 一致：%d vs %d", assetID, detail.Snapshots.Value.LifetimeSnapshotCount, asset.Snapshots)
		}
		if len(detail.Snapshots.Value.Activity) != len(asset.SnapshotActivity) {
			t.Fatalf("%s 的快照活跃度窗口数必须与 Asset.snapshotActivity 一致：%d vs %d", assetID, len(detail.Snapshots.Value.Activity), len(asset.SnapshotActivity))
		}
		if detail.FileFormat != asset.FileFormat || detail.Compression != asset.Compression {
			t.Fatalf("%s 的文件格式 / 压缩必须与 Asset 保持一致：%q/%q vs %q/%q", assetID, detail.FileFormat, detail.Compression, asset.FileFormat, asset.Compression)
		}
		if !detail.Refs.Available() || len(detail.Refs.Value.Branches) == 0 || len(detail.Refs.Value.Tags) == 0 || len(detail.Refs.Value.RollbackPoints) == 0 {
			t.Fatalf("%s 必须有分支、标签与回滚点：%+v", assetID, detail.Refs.Value)
		}
		for _, block := range []SnapshotBlock[SnapshotList]{detail.Snapshots} {
			if !block.Available() || len(block.Value.Snapshots) == 0 {
				t.Fatalf("%s 的快照列表区块必须已采集", assetID)
			}
		}
		if !detail.Retention.Available() || detail.Retention.Value.TimeTravel.EarliestSnapshotID == "" {
			t.Fatalf("%s 必须推导出时间旅行范围：%+v", assetID, detail.Retention.Value.TimeTravel)
		}
		if !detail.FileHealth.Available() || detail.FileHealth.Value.DataFileCount == 0 {
			t.Fatalf("%s 必须有文件健康数据", assetID)
		}
		if !detail.Partitions.Available() || detail.Partitions.Value.Hottest == nil {
			t.Fatalf("%s 必须有分区统计与最热分区", assetID)
		}
		if !detail.Metadata.Available() || detail.Metadata.Value.MetadataFileLocation == "" {
			t.Fatalf("%s 必须有元数据状态", assetID)
		}
		maintenance := maintenanceDetailForTest(t, state, assetID)
		if !maintenance.History.Available() || len(maintenance.History.Value.Runs) == 0 {
			t.Fatalf("%s 必须有维护历史", assetID)
		}
		if maintenance.History.Value.FailedCount+maintenance.History.Value.SkippedCount == 0 {
			t.Fatalf("%s 至少需要一条失败或跳过的维护记录", assetID)
		}
		for _, run := range maintenance.History.Value.Runs {
			if err := run.Validate(); err != nil {
				t.Errorf("%s 的维护记录非法：%v", assetID, err)
			}
		}
		if !maintenance.AutoMaintenance.Available() {
			t.Fatalf("%s 必须有自动维护状态", assetID)
		}
		if err := maintenance.AutoMaintenance.Value.Validate(); err != nil {
			t.Errorf("%s 的自动维护状态非法：%v", assetID, err)
		}
	}

	view := snapshotDetailForTest(t, state, "customer")
	if view.HasPhysicalLayout || view.CurrentSnapshot != nil {
		t.Fatalf("视图资产不能声明物理布局或当前快照：%+v", view)
	}
	customer := assetByID(t, state, "customer")
	if customer.CurrentSnapshotID != "" || customer.SnapshotCommittedAt != nil || customer.Snapshots != 0 ||
		len(customer.SnapshotActivity) != 0 || customer.FileFormat != "" || customer.Compression != "" {
		t.Fatalf("视图资产的目录元数据不得声称物理快照 / 文件格式：%+v", customer)
	}
	if view.FileFormat != customer.FileFormat || view.Compression != customer.Compression {
		t.Fatalf("视图快照明细必须与 Asset 的未采集格式字段保持一致：%q/%q", view.FileFormat, view.Compression)
	}
	if view.TableType != TableTypeView {
		t.Fatalf("customer 的表类型应为 view，得到 %q", view.TableType)
	}
	blocks := []struct {
		name      string
		collected bool
		reason    string
		value     bool
		evidence  EvidenceMeta
	}{
		{"snapshots", view.Snapshots.Collected, view.Snapshots.Reason, view.Snapshots.Value != nil, view.Snapshots.Evidence},
		{"refs", view.Refs.Collected, view.Refs.Reason, view.Refs.Value != nil, view.Refs.Evidence},
		{"retention", view.Retention.Collected, view.Retention.Reason, view.Retention.Value != nil, view.Retention.Evidence},
		{"fileHealth", view.FileHealth.Collected, view.FileHealth.Reason, view.FileHealth.Value != nil, view.FileHealth.Evidence},
		{"partitions", view.Partitions.Collected, view.Partitions.Reason, view.Partitions.Value != nil, view.Partitions.Evidence},
		{"metadata", view.Metadata.Collected, view.Metadata.Reason, view.Metadata.Value != nil, view.Metadata.Evidence},
	}
	for _, block := range blocks {
		assertSnapshotBlockEvidence(t, "customer."+block.name, block.collected, block.reason, block.value, block.evidence)
		if !strings.Contains(block.reason, "物理布局") {
			t.Errorf("customer.%s 的未采集原因必须说明没有物理布局，得到 %q", block.name, block.reason)
		}
	}
	viewMaintenance := maintenanceDetailForTest(t, state, "customer")
	if !viewMaintenance.History.Available() || len(viewMaintenance.History.Value.Runs) == 0 {
		t.Fatal("视图资产仍应展示跳过记录")
	}
	for _, run := range viewMaintenance.History.Value.Runs {
		if run.Result != MaintenanceSkipped || run.Skip == nil {
			t.Fatalf("视图资产只能有跳过记录：%+v", run)
		}
	}
	if !viewMaintenance.AutoMaintenance.Available() || viewMaintenance.AutoMaintenance.Value.Enabled {
		t.Fatal("视图资产的自动维护必须未启用")
	}
	if viewMaintenance.AutoMaintenance.Value.NextScheduledAt != nil {
		t.Fatal("未启用自动维护时不能给出下次计划时间")
	}
	for _, option := range viewMaintenance.Operations {
		if option.Applicable || !strings.Contains(option.ApplicabilityReason, "物理布局") {
			t.Fatalf("视图资产的维护操作必须标记为不适用并说明原因：%+v", option)
		}
	}
}

func TestSnapshotDemoDistinctShapes(t *testing.T) {
	state := NewState()
	orders := snapshotDetailForTest(t, state, "orders")
	ordersFiles := orders.FileHealth.Value
	ordersMaintenance := maintenanceDetailForTest(t, state, "orders")
	if ordersFiles.SmallFileRatio >= ordersFiles.SmallFileRatioWarnThreshold {
		t.Fatalf("orders 应为健康表：小文件占比 %v 不应超过阈值 %v", ordersFiles.SmallFileRatio, ordersFiles.SmallFileRatioWarnThreshold)
	}
	if ordersFiles.OrphanFileCount != 0 || ordersFiles.ReclaimableBytes != 0 {
		t.Fatalf("orders 不应有孤立文件：%+v", ordersFiles)
	}
	if orders.Metadata.Value.StatisticsStale {
		t.Fatal("orders 的统计信息应为新鲜")
	}
	if !ordersMaintenance.AutoMaintenance.Value.Enabled || ordersMaintenance.History.Value.SucceededCount == 0 {
		t.Fatal("orders 的自动维护应启用且上次成功")
	}

	events := snapshotDetailForTest(t, state, "events")
	eventsFiles := events.FileHealth.Value
	if eventsFiles.SmallFileRatio <= eventsFiles.SmallFileRatioWarnThreshold {
		t.Fatalf("events 应为小文件热点：%v vs %v", eventsFiles.SmallFileRatio, eventsFiles.SmallFileRatioWarnThreshold)
	}
	if eventsFiles.P50FileBytes >= 8<<20 {
		t.Fatalf("events 的 P50 文件大小应很小，得到 %d", eventsFiles.P50FileBytes)
	}
	eventsAuto := maintenanceDetailForTest(t, state, "events").AutoMaintenance.Value
	optimizeQueued := false
	for _, skip := range eventsAuto.SkippedOperations {
		if skip.Operation == MaintenanceOptimize {
			optimizeQueued = true
		}
	}
	if !optimizeQueued {
		t.Fatal("events 的自动 optimize 必须显示排队 / 跳过原因")
	}

	inventory := snapshotDetailForTest(t, state, "inventory")
	deleteFiles := inventory.FileHealth.Value.DeleteFiles
	if deleteFiles.PositionDeleteFileCount == 0 || deleteFiles.EqualityDeleteFileCount == 0 {
		t.Fatalf("inventory 必须有 Position Delete 与 Equality Delete 文件：%+v", deleteFiles)
	}
	if inventory.FileHealth.Value.OrphanFileCount == 0 || inventory.FileHealth.Value.OrphanBytes == 0 {
		t.Fatal("inventory 必须有孤立文件与可清理字节")
	}
	if !inventory.Partitions.Value.Skew.Exceeded {
		t.Fatalf("inventory 必须超过分区倾斜阈值：%+v", inventory.Partitions.Value.Skew)
	}

	payment := snapshotDetailForTest(t, state, "payment")
	if payment.Snapshots.Value.ExpiredSnapshotCount == 0 {
		t.Fatal("payment 必须有超出保留窗口的快照")
	}
	if payment.FileHealth.Value.ReclaimableBytes == 0 {
		t.Fatal("payment 必须有可清理字节")
	}
	if !payment.Metadata.Value.StatisticsStale {
		t.Fatal("payment 的统计信息必须过期")
	}
	if len(payment.Retention.Value.Expiring) == 0 {
		t.Fatal("payment 必须给出即将过期快照")
	}
	if days := payment.Retention.Value.Expiring[0].DaysUntilExpiry; days == nil || *days > 7 {
		t.Fatalf("payment 的即将过期快照必须落在告警窗口内：%+v", payment.Retention.Value.Expiring[0])
	}

	customer := snapshotDetailForTest(t, state, "customer")
	if customer.HasPhysicalLayout {
		t.Fatal("customer 必须是视图且没有物理布局")
	}

	statuses := map[string]bool{}
	for _, asset := range state.Snapshot().Assets {
		detail := snapshotDetailForTest(t, state, asset.ID)
		maintenance := maintenanceDetailForTest(t, state, asset.ID)
		status := deriveMaintenanceStatus(detail, maintenance)
		if status != asset.MaintenanceStatus {
			t.Fatalf("%s 派生的维护状态 %q 必须与 Asset.maintenanceStatus %q 一致", asset.ID, status, asset.MaintenanceStatus)
		}
		statuses[status] = true
	}
	if len(statuses) != 5 {
		t.Fatalf("5 张资产应覆盖 5 种维护状态，得到 %v", statuses)
	}
}

// ---------------------------------------------------------------------------
// 文件大小分位数与小文件比例
// ---------------------------------------------------------------------------

func TestFileSizeDistributionQuantilesAndAverage(t *testing.T) {
	distribution := computeFileSizeDistribution([]FileSizeSample{
		{SizeBytes: 100, FileCount: 1},
		{SizeBytes: 200, FileCount: 2},
		{SizeBytes: 300, FileCount: 1},
	}, 150)
	if distribution.TotalFiles != 4 || distribution.TotalBytes != 800 {
		t.Fatalf("总文件 / 字节计算错误：%+v", distribution)
	}
	if distribution.AverageBytes != 200 {
		t.Fatalf("平均文件大小应为 200，得到 %d", distribution.AverageBytes)
	}
	if distribution.P50Bytes != 200 || distribution.P95Bytes != 300 {
		t.Fatalf("P50/P95 计算错误：%d/%d", distribution.P50Bytes, distribution.P95Bytes)
	}
	if distribution.SmallFileCount != 1 || distribution.SmallFileRatio != 0.25 {
		t.Fatalf("小文件比例计算错误：%+v", distribution)
	}
	var bucketFiles int64
	for _, bucket := range distribution.FileSizeBuckets {
		bucketFiles += bucket.FileCount
	}
	if bucketFiles != distribution.TotalFiles {
		t.Fatalf("分桶文件数之和必须等于总数：%d vs %d", bucketFiles, distribution.TotalFiles)
	}
	if len(distribution.FileSizeBuckets) != 5 {
		t.Fatalf("文件大小分布必须有 5 个分桶，得到 %d", len(distribution.FileSizeBuckets))
	}

	weighted := computeFileSizeDistribution([]FileSizeSample{
		{SizeBytes: 100, FileCount: 3},
		{SizeBytes: 400, FileCount: 1},
	}, 0)
	if weighted.P50Bytes != 100 || weighted.P95Bytes != 400 || weighted.AverageBytes != 175 {
		t.Fatalf("加权分位数计算错误：%+v", weighted)
	}

	empty := computeFileSizeDistribution(nil, 64<<20)
	if empty.TotalFiles != 0 || empty.P50Bytes != 0 || empty.P95Bytes != 0 || empty.AverageBytes != 0 || empty.SmallFileRatio != 0 {
		t.Fatalf("空采样必须返回零值而不是猜测：%+v", empty)
	}
	if len(empty.FileSizeBuckets) != 5 {
		t.Fatal("空采样仍应返回完整分桶结构")
	}

	invalid := computeFileSizeDistribution([]FileSizeSample{{SizeBytes: -1, FileCount: 3}, {SizeBytes: 100, FileCount: 0}}, 64<<20)
	if invalid.TotalFiles != 0 {
		t.Fatalf("负大小与非正数量必须被忽略：%+v", invalid)
	}

	single := computeFileSizeDistribution([]FileSizeSample{{SizeBytes: 1 << 20, FileCount: 1}}, 2<<20)
	if single.P50Bytes != 1<<20 || single.P95Bytes != 1<<20 || single.SmallFileRatio != 1 {
		t.Fatalf("单文件分布计算错误：%+v", single)
	}
}

func TestSmallFileRatioBoundary(t *testing.T) {
	// 恰好等于阈值的文件不算小文件。
	distribution := computeFileSizeDistribution([]FileSizeSample{
		{SizeBytes: 100, FileCount: 1},
		{SizeBytes: 101, FileCount: 1},
	}, 101)
	if distribution.SmallFileCount != 1 || distribution.SmallFileRatio != 0.5 {
		t.Fatalf("阈值边界错误：%+v", distribution)
	}
	// 阈值 <= 0 表示未配置：不计算小文件比例，而不是把全部文件算作小文件。
	unconfigured := computeFileSizeDistribution([]FileSizeSample{{SizeBytes: 10, FileCount: 2}}, 0)
	if unconfigured.SmallFileCount != 0 || unconfigured.SmallFileRatio != 0 || unconfigured.SmallFileThreshold != 0 {
		t.Fatalf("未配置阈值时应为 0：%+v", unconfigured)
	}

	half := computeFileSizeDistribution([]FileSizeSample{
		{SizeBytes: 1 << 20, FileCount: 1},
		{SizeBytes: 64 << 20, FileCount: 1},
	}, 1<<20)
	if half.SmallFileCount != 0 {
		t.Fatalf("等于阈值的文件不应计入小文件：%+v", half)
	}
}

// ---------------------------------------------------------------------------
// 分区倾斜度量与阈值
// ---------------------------------------------------------------------------

func TestPartitionSkewMeasureAndThreshold(t *testing.T) {
	threshold := demoSkewThreshold()
	balanced := computePartitionStats("event_time", 4, []PartitionFileStat{
		{Partition: "d1", FileCount: 10, Bytes: 100},
		{Partition: "d2", FileCount: 10, Bytes: 90},
		{Partition: "d3", FileCount: 10, Bytes: 80},
		{Partition: "d4", FileCount: 10, Bytes: 70},
	}, threshold)
	if balanced.Skew.Exceeded {
		t.Fatalf("均匀分区不应判定倾斜：%+v", balanced.Skew)
	}
	if balanced.Skew.HottestShare != 0.25 || balanced.Skew.P95P50Ratio != 1 {
		t.Fatalf("均匀分区度量错误：%+v", balanced.Skew)
	}
	if balanced.Hottest == nil || balanced.Hottest.Partition != "d1" {
		t.Fatalf("最热分区选择错误：%+v", balanced.Hottest)
	}

	skewed := computePartitionStats("warehouse_id", 4, []PartitionFileStat{
		{Partition: "w17", FileCount: 40, Bytes: 400},
		{Partition: "w08", FileCount: 5, Bytes: 50},
		{Partition: "w22", FileCount: 5, Bytes: 40},
		{Partition: "w03", FileCount: 5, Bytes: 30},
	}, threshold)
	if !skewed.Skew.Exceeded || skewed.Skew.HottestShare <= threshold.HottestShareMax || skewed.Skew.P95P50Ratio <= threshold.P95P50RatioMax {
		t.Fatalf("倾斜分区必须超过阈值：%+v", skewed.Skew)
	}
	if !strings.Contains(skewed.Skew.Measure, "阈值") {
		t.Fatalf("倾斜度量必须写明阈值：%q", skewed.Skew.Measure)
	}

	// 恰好等于阈值不算超过（使用严格大于）。
	boundary := computePartitionStats("p", 5, []PartitionFileStat{
		{Partition: "a", FileCount: 35},
		{Partition: "b", FileCount: 27},
		{Partition: "c", FileCount: 19},
		{Partition: "d", FileCount: 15},
		{Partition: "e", FileCount: 4},
	}, threshold)
	if boundary.Skew.HottestShare != 0.35 || boundary.Skew.Exceeded {
		t.Fatalf("阈值边界不应判定倾斜：%+v", boundary.Skew)
	}

	empty := computePartitionStats("p", 0, nil, threshold)
	if empty.Hottest != nil || !strings.Contains(empty.Skew.Measure, "无法计算") {
		t.Fatalf("空分区必须说明无法计算：%+v", empty.Skew)
	}

	zero := computePartitionStats("p", 2, []PartitionFileStat{{Partition: "a"}, {Partition: "b"}}, threshold)
	if zero.Skew.P95P50Ratio != 0 || zero.Skew.Exceeded || !strings.Contains(zero.Skew.Measure, "P50=0") {
		t.Fatalf("P50=0 时不能计算比值：%+v", zero.Skew)
	}
}

// ---------------------------------------------------------------------------
// 保留策略、时间旅行与即将过期快照
// ---------------------------------------------------------------------------

func testSnapshotAt(now time.Time, id string, age time.Duration) TableSnapshot {
	committed := now.Add(-age).UTC()
	return TableSnapshot{SnapshotID: id, CommittedAt: &committed, IsCurrent: age == 0}
}

func TestTimeTravelRangeDerivedFromRetention(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	snapshots := []TableSnapshot{
		testSnapshotAt(now, "s5", 0),
		testSnapshotAt(now, "s4", day),
		testSnapshotAt(now, "s3", 5*day),
		testSnapshotAt(now, "s2", 10*day),
		testSnapshotAt(now, "s1", 20*day),
	}

	countBound := deriveSnapshotRetention(snapshots, demoRetentionPolicy("test", 3, 30, 1, 3), now)
	if countBound.TimeTravel.RetainedSnapshotCount != 3 || countBound.TimeTravel.ExcludedSnapshotCount != 2 {
		t.Fatalf("按数量保留推导错误：%+v", countBound.TimeTravel)
	}
	if countBound.TimeTravel.EarliestSnapshotID != "s3" || countBound.TimeTravel.LatestSnapshotID != "s5" {
		t.Fatalf("时间旅行最早 / 最晚快照错误：%+v", countBound.TimeTravel)
	}
	if !strings.Contains(countBound.TimeTravel.Basis, "保留策略") {
		t.Fatalf("时间旅行范围必须写明推导依据：%q", countBound.TimeTravel.Basis)
	}

	ageBound := deriveSnapshotRetention(snapshots, demoRetentionPolicy("test", 0, 10, 2, 3), now)
	if ageBound.TimeTravel.RetainedSnapshotCount != 4 || ageBound.TimeTravel.EarliestSnapshotID != "s2" {
		t.Fatalf("按天数保留推导错误：%+v", ageBound.TimeTravel)
	}

	minKeep := deriveSnapshotRetention(snapshots, demoRetentionPolicy("test", 1, 1, 3, 3), now)
	if minKeep.TimeTravel.RetainedSnapshotCount != 3 || minKeep.TimeTravel.EarliestSnapshotID != "s3" {
		t.Fatalf("最少保留数量必须覆盖天数限制：%+v", minKeep.TimeTravel)
	}

	noSnapshots := deriveSnapshotRetention(nil, demoRetentionPolicy("test", 3, 30, 1, 3), now)
	if noSnapshots.TimeTravel.RetainedSnapshotCount != 0 || noSnapshots.TimeTravel.EarliestAt != nil {
		t.Fatalf("没有快照时不能伪造时间旅行范围：%+v", noSnapshots.TimeTravel)
	}
	if !strings.Contains(noSnapshots.TimeTravel.Note, "无法") {
		t.Fatalf("没有快照时必须说明无法时间旅行：%q", noSnapshots.TimeTravel.Note)
	}

	if err := (SnapshotRetentionPolicy{MaxSnapshotCount: 0, MaxSnapshotAgeDays: 0, Source: "x"}).Validate(); err == nil {
		t.Fatal("既没有数量也没有天数限制的保留策略必须被拒绝")
	}
	if err := (SnapshotRetentionPolicy{MaxSnapshotCount: 3, MinSnapshotsToKeep: 4}).Validate(); err == nil {
		t.Fatal("最少保留数量超过数量上限必须被拒绝")
	}
}

func TestExpiringSnapshotDetection(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	snapshots := []TableSnapshot{
		testSnapshotAt(now, "s5", 0),
		testSnapshotAt(now, "s4", 7*day),
		testSnapshotAt(now, "s3", 8*day),
		testSnapshotAt(now, "s2", 9*day+12*time.Hour),
		testSnapshotAt(now, "s1", 11*day),
	}
	retention := deriveSnapshotRetention(snapshots, demoRetentionPolicy("test", 10, 10, 1, 3), now)
	if len(retention.Expiring) != 3 {
		t.Fatalf("应有 3 个快照落在 3 天告警窗口内：%+v", retention.Expiring)
	}
	expectedDays := []int{1, 2, 3}
	for index, item := range retention.Expiring {
		if item.DaysUntilExpiry == nil || *item.DaysUntilExpiry != expectedDays[index] {
			t.Fatalf("即将过期快照排序或天数错误：%+v", retention.Expiring)
		}
		if item.Trigger != "retention-age" || item.ExpiresAt == nil {
			t.Fatalf("即将过期快照必须给出过期时间：%+v", item)
		}
	}
	// 超出保留天数的快照不应出现在“即将过期”里，而应计入 excluded。
	if retention.TimeTravel.ExcludedSnapshotCount != 1 {
		t.Fatalf("超出保留天数的快照应计入 excluded：%+v", retention.TimeTravel)
	}

	countOnly := deriveSnapshotRetention(snapshots, demoRetentionPolicy("test", 3, 0, 1, 3), now)
	if len(countOnly.Expiring) != 1 || countOnly.Expiring[0].Trigger != "retention-count" {
		t.Fatalf("仅按数量保留时必须标出数量边界快照：%+v", countOnly.Expiring)
	}
	if countOnly.Expiring[0].DaysUntilExpiry != nil || countOnly.Expiring[0].ExpiresAt != nil {
		t.Fatalf("数量边界的过期时间未知，不能伪造具体时间：%+v", countOnly.Expiring[0])
	}

	wideWindow := deriveSnapshotRetention([]TableSnapshot{
		testSnapshotAt(now, "n2", 0),
		testSnapshotAt(now, "n1", day),
	}, demoRetentionPolicy("test", 10, 30, 1, 3), now)
	if len(wideWindow.Expiring) != 0 {
		t.Fatalf("远离保留窗口的快照不应被标记为即将过期：%+v", wideWindow.Expiring)
	}
}

func TestSnapshotActivityBuckets(t *testing.T) {
	state := NewState()
	asset := assetByID(t, state, "orders")
	detail := snapshotDetailForTest(t, state, "orders")
	activity := detail.Snapshots.Value.Activity
	if len(activity) != len(asset.SnapshotActivity) || len(activity) != 8 {
		t.Fatalf("活跃度窗口数应与资产模型一致：%d vs %d", len(activity), len(asset.SnapshotActivity))
	}
	total := 0
	for index, point := range activity {
		if point.Index != index || point.StartAt == nil || point.EndAt == nil {
			t.Fatalf("活跃度窗口结构错误：%+v", point)
		}
		if point.CommitCount <= 0 {
			t.Fatalf("演示资产的每个时间窗口都应至少有一次提交：%+v", point)
		}
		total += point.CommitCount
	}
	if total != len(detail.Snapshots.Value.Snapshots) {
		t.Fatalf("活跃度提交数之和必须等于列表中的快照数：%d vs %d", total, len(detail.Snapshots.Value.Snapshots))
	}
	if empty := deriveSnapshotActivity(nil, 8); len(empty) != 0 {
		t.Fatalf("没有快照时活跃度必须为空：%+v", empty)
	}
	single := deriveSnapshotActivity([]TableSnapshot{testSnapshotAt(time.Now(), "only", 0)}, 8)
	if len(single) != 8 || single[0].CommitCount != 1 {
		t.Fatalf("单快照也必须返回固定桶数：%+v", single)
	}
}

// ---------------------------------------------------------------------------
// 孤立文件与 Delete 文件
// ---------------------------------------------------------------------------

func TestOrphanAndDeleteFileSeparation(t *testing.T) {
	state := NewState()
	inventory := snapshotDetailForTest(t, state, "inventory")
	files := inventory.FileHealth.Value
	if files.DeleteFiles.PositionDeleteFileCount != 84_000 || files.DeleteFiles.EqualityDeleteFileCount != 1_200 {
		t.Fatalf("Position / Equality Delete 文件必须分开计数：%+v", files.DeleteFiles)
	}
	if files.OrphanFileCount != 1_842 || files.OrphanBytes == 0 {
		t.Fatalf("孤立文件统计错误：%+v", files)
	}
	if files.ActiveBytes != files.DataBytes+files.DeleteFiles.PositionDeleteBytes+files.DeleteFiles.EqualityDeleteBytes {
		t.Fatalf("Active Bytes 只应包含仍被引用的数据与 Delete 文件：%+v", files)
	}
	if files.ReclaimableBytes != files.OrphanBytes+files.DeleteFiles.DanglingDeleteBytes {
		t.Fatalf("可清理字节必须等于孤立文件 + 悬空 Delete 文件：%+v", files)
	}
	if files.MetadataBytes < inventory.Metadata.Value.ManifestBytes {
		t.Fatalf("元数据字节必须覆盖 Manifest 字节：%d vs %d", files.MetadataBytes, inventory.Metadata.Value.ManifestBytes)
	}
	if files.DeleteFiles.DanglingDeleteFileCount == 0 || files.DeleteFiles.DanglingDeleteBytes == 0 {
		t.Fatal("inventory 应演示悬空 Delete 文件")
	}

	orders := snapshotDetailForTest(t, state, "orders").FileHealth.Value
	if orders.DeleteFiles.PositionDeleteFileCount != 0 || orders.OrphanFileCount != 0 || orders.ReclaimableBytes != 0 {
		t.Fatalf("orders 不应有 Delete 文件或孤立文件：%+v", orders)
	}
}

// ---------------------------------------------------------------------------
// 维护跳过原因、记录校验与状态派生
// ---------------------------------------------------------------------------

func TestMaintenanceSkipReasonCategorization(t *testing.T) {
	expected := map[MaintenanceSkipCode]MaintenanceSkipCategory{
		MaintenanceSkipNoSmallFiles:          MaintenanceSkipConditionNotMet,
		MaintenanceSkipNoOrphanFiles:         MaintenanceSkipConditionNotMet,
		MaintenanceSkipNoExpiredSnapshots:    MaintenanceSkipConditionNotMet,
		MaintenanceSkipNoDeleteFiles:         MaintenanceSkipConditionNotMet,
		MaintenanceSkipStatisticsFresh:       MaintenanceSkipConditionNotMet,
		MaintenanceSkipRetentionWindow:       MaintenanceSkipRetention,
		MaintenanceSkipAutoMaintenanceOff:    MaintenanceSkipPolicy,
		MaintenanceSkipApprovalRequired:      MaintenanceSkipPolicy,
		MaintenanceSkipWriteInProgress:       MaintenanceSkipDeferred,
		MaintenanceSkipQueueSlotUnavailable:  MaintenanceSkipDeferred,
		MaintenanceSkipNotApplicableToLayout: MaintenanceSkipNotApplicable,
	}
	if len(expected) != len(MaintenanceSkipCodes()) {
		t.Fatalf("跳过原因测试必须覆盖全部编码：%d vs %d", len(expected), len(MaintenanceSkipCodes()))
	}
	for code, category := range expected {
		if !code.Valid() {
			t.Errorf("跳过编码 %q 应合法", code)
		}
		if code.Category() != category {
			t.Errorf("跳过编码 %q 的分类应为 %q，得到 %q", code, category, code.Category())
		}
		if !code.Category().Valid() {
			t.Errorf("跳过分类 %q 应合法", code.Category())
		}
		if strings.TrimSpace(code.DefaultText()) == "" {
			t.Errorf("跳过编码 %q 必须有标准文案", code)
		}
	}
	if MaintenanceSkipCode("bogus").Valid() {
		t.Fatal("未知跳过编码不应合法")
	}
	if MaintenanceSkipCategory("bogus").Valid() {
		t.Fatal("未知跳过分类不应合法")
	}
	skip := newMaintenanceSkip(MaintenanceSkipNoSmallFiles, "")
	if skip.Reason == "" || skip.Category != MaintenanceSkipConditionNotMet {
		t.Fatalf("空原因必须回落到标准文案：%+v", skip)
	}
}

func TestMaintenanceRunValidation(t *testing.T) {
	now := time.Now().UTC()
	finished := now.Add(time.Minute)
	base := MaintenanceRun{
		RunID:         "maint-test-01",
		Operation:     MaintenanceAnalyze,
		Trigger:       MaintenanceTriggerManual,
		StartedAt:     &now,
		FinishedAt:    &finished,
		DurationMs:    60_000,
		Result:        MaintenanceSucceeded,
		EstimatedCost: estimateMaintenanceCost(1024, 0),
		Evidence:      demoSnapshotEvidence("维护记录校验"),
	}
	if err := base.Validate(); err != nil {
		t.Fatalf("合法记录不应失败：%v", err)
	}
	cases := []struct {
		name string
		run  MaintenanceRun
	}{
		{"succeeded-with-skip", func() MaintenanceRun {
			run := base
			run.Skip = newMaintenanceSkip(MaintenanceSkipNoSmallFiles, "x")
			return run
		}()},
		{"failed-without-error", func() MaintenanceRun {
			run := base
			run.Result = MaintenanceFailed
			return run
		}()},
		{"skipped-without-skip", func() MaintenanceRun {
			run := base
			run.Result = MaintenanceSkipped
			return run
		}()},
		{"skipped-invalid-code", func() MaintenanceRun {
			run := base
			run.Result = MaintenanceSkipped
			run.Skip = &MaintenanceSkip{Code: "bogus", Category: MaintenanceSkipConditionNotMet, Reason: "x"}
			return run
		}()},
		{"skipped-category-mismatch", func() MaintenanceRun {
			run := base
			run.Result = MaintenanceSkipped
			run.Skip = &MaintenanceSkip{Code: MaintenanceSkipNoSmallFiles, Category: MaintenanceSkipRetention, Reason: "x"}
			return run
		}()},
		{"negative-bytes", func() MaintenanceRun {
			run := base
			run.ScannedBytes = -1
			return run
		}()},
		{"missing-start", func() MaintenanceRun {
			run := base
			run.StartedAt = nil
			return run
		}()},
		{"invalid-operation", func() MaintenanceRun {
			run := base
			run.Operation = "rewrite-data"
			return run
		}()},
	}
	for _, item := range cases {
		if err := item.run.Validate(); err == nil {
			t.Errorf("%s 应被拒绝", item.name)
		}
	}
}

func TestMaintenanceDetailOperationsAndAuto(t *testing.T) {
	state := NewState()
	scopes := map[AutoMaintenanceScope]bool{}
	for _, assetID := range []string{"orders", "events", "inventory", "payment"} {
		maintenance := maintenanceDetailForTest(t, state, assetID)
		if len(maintenance.Operations) != len(MaintenanceOperations()) {
			t.Fatalf("%s 必须列出全部 %d 项维护操作：%d", assetID, len(MaintenanceOperations()), len(maintenance.Operations))
		}
		for index, option := range maintenance.Operations {
			if option.Operation != MaintenanceOperations()[index] {
				t.Fatalf("%s 的操作顺序必须与枚举一致：%+v", assetID, maintenance.Operations)
			}
			if !option.Operation.Valid() || !option.Applicable {
				t.Fatalf("%s 的物理表操作必须可用：%+v", assetID, option)
			}
			if option.ApplicabilityReason != "" {
				t.Fatalf("可用操作不应带不适用原因：%+v", option)
			}
			if strings.TrimSpace(option.Threshold) == "" || strings.TrimSpace(option.RetentionWindow) == "" || strings.TrimSpace(option.ImpactScope) == "" {
				t.Fatalf("%s 的操作必须写明阈值、保留窗口与影响范围：%+v", assetID, option)
			}
			if len(option.Risks) == 0 || strings.TrimSpace(option.RiskLevel) == "" {
				t.Fatalf("%s 的操作必须给出风险：%+v", assetID, option)
			}
		}
		auto := maintenance.AutoMaintenance.Value
		if !auto.Enabled {
			t.Fatalf("%s 的演示自动维护应启用", assetID)
		}
		scopes[auto.InheritedFrom] = true
		if auto.NextScheduledAt == nil {
			t.Fatalf("%s 启用自动维护必须有下次计划时间", assetID)
		}
		if len(auto.SkippedOperations) == 0 {
			t.Fatalf("%s 的自动维护必须展示跳过项与原因", assetID)
		}
		for _, skip := range auto.SkippedOperations {
			if !skip.Code.Valid() || skip.Category != skip.Code.Category() || strings.TrimSpace(skip.Reason) == "" {
				t.Fatalf("%s 的自动维护跳过项非法：%+v", assetID, skip)
			}
		}
	}
	if !scopes[AutoMaintenanceScopeTable] || !scopes[AutoMaintenanceScopeNamespace] || !scopes[AutoMaintenanceScopeCatalogDefault] {
		t.Fatalf("自动维护必须覆盖表 / 命名空间 / Catalog 默认三种继承层级：%v", scopes)
	}

	events := maintenanceDetailForTest(t, state, "events").AutoMaintenance.Value
	foundWriteLock := false
	for _, skip := range events.SkippedOperations {
		if skip.Code == MaintenanceSkipWriteInProgress {
			foundWriteLock = true
		}
	}
	if !foundWriteLock {
		t.Fatal("events 必须展示写入锁导致的跳过原因")
	}

	payment := maintenanceDetailForTest(t, state, "payment")
	foundRetention := false
	for _, run := range payment.History.Value.Runs {
		if run.Skip != nil && run.Skip.Code == MaintenanceSkipRetentionWindow {
			foundRetention = true
		}
	}
	if !foundRetention {
		t.Fatal("payment 必须展示『保留窗口内快照不可删除』的维护记录")
	}
	if payment.History.Value.FailedCount == 0 {
		t.Fatal("payment 必须有失败记录（统计信息重算失败）")
	}
	for _, option := range payment.Operations {
		if option.Operation == MaintenanceExpireSnapshots && !strings.Contains(option.ImpactScope, "6 个超出保留窗口的快照") {
			t.Fatalf("过期操作必须给出具体受影响快照数：%q", option.ImpactScope)
		}
	}
	inventory := maintenanceDetailForTest(t, state, "inventory")
	for _, option := range inventory.Operations {
		if option.Operation == MaintenanceVacuum && !strings.Contains(option.ImpactScope, "1842 个") {
			t.Fatalf("vacuum 操作必须给出具体孤立文件数：%q", option.ImpactScope)
		}
	}
}

// ---------------------------------------------------------------------------
// 维护申请：只登记、不执行
// ---------------------------------------------------------------------------

func TestCreateMaintenanceRequestNeverExecutes(t *testing.T) {
	state := NewState()
	before := maintenanceDetailForTest(t, state, "inventory")
	beforeSnapshot := snapshotDetailForTest(t, state, "inventory")
	request, err := state.CreateMaintenanceRequest("inventory", MaintenanceRequestInput{
		Operation: MaintenanceVacuum,
		Reason:    "清理演示环境中的孤立文件",
		DryRun:    true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !request.RequiresApproval || request.Executed || request.State != MaintenanceRequestStatePending {
		t.Fatalf("维护申请必须是待审批且未执行：%+v", request)
	}
	if !request.DryRun {
		t.Fatal("dryRun 标记必须回显")
	}
	if request.Operation != MaintenanceVacuum || strings.TrimSpace(request.Reason) == "" {
		t.Fatalf("申请必须保留操作与原因：%+v", request)
	}
	if request.Impact.AffectedOrphanFileCount == 0 || request.Impact.EstimatedReclaimedBytes == 0 {
		t.Fatalf("vacuum 申请必须返回影响对象与预计释放量：%+v", request.Impact)
	}
	if request.Impact.RetentionWindow == "" || len(request.Risks) == 0 {
		t.Fatalf("申请必须返回保留窗口与风险：%+v", request)
	}
	if !request.Approval.Required || request.Approval.State != "pending" || request.Approval.Executor == "" || request.Approval.RequestedBy == "" || len(request.Approval.Approvers) == 0 {
		t.Fatalf("申请必须展示执行者与审批状态：%+v", request.Approval)
	}
	assertDemoSnapshotEvidence(t, "maintenanceRequest", request.Evidence)
	if len(state.MaintenanceRequests()) != 1 {
		t.Fatal("维护申请必须被登记")
	}
	after := maintenanceDetailForTest(t, state, "inventory")
	if len(after.History.Value.Runs) != len(before.History.Value.Runs) {
		t.Fatal("登记维护申请不得修改维护历史")
	}
	afterSnapshot := snapshotDetailForTest(t, state, "inventory")
	if afterSnapshot.CurrentSnapshot == nil || afterSnapshot.CurrentSnapshot.SnapshotID != beforeSnapshot.CurrentSnapshot.SnapshotID {
		t.Fatal("登记维护申请不得产生新快照")
	}
	if afterSnapshot.Snapshots.Value.ExpiredSnapshotCount != beforeSnapshot.Snapshots.Value.ExpiredSnapshotCount {
		t.Fatal("登记维护申请不得过期任何快照")
	}

	payment, err := state.CreateMaintenanceRequest("payment", MaintenanceRequestInput{
		Operation: MaintenanceExpireSnapshots,
		Reason:    "清理超出保留窗口的旧快照",
	})
	if err != nil {
		t.Fatal(err)
	}
	if payment.Impact.AffectedSnapshotCount != 6 || len(payment.Impact.AffectedSnapshots) != 6 {
		t.Fatalf("payment 应有 6 个超出保留窗口的快照：%+v", payment.Impact)
	}
	if !strings.Contains(payment.Impact.RetentionWindow, "保留最近 10") {
		t.Fatalf("影响必须展示保留窗口：%q", payment.Impact.RetentionWindow)
	}
	if payment.Impact.TimeTravelEarliestBefore == nil {
		t.Fatal("过期申请必须返回时间旅行最早范围")
	}
	riskFound := false
	for _, risk := range payment.Risks {
		if strings.Contains(risk, "时间旅行") {
			riskFound = true
		}
	}
	if !riskFound {
		t.Fatalf("过期申请必须提示时间旅行范围风险：%v", payment.Risks)
	}

	invalidOperation := MaintenanceRequestInput{Operation: "rewrite-data", Reason: "x"}
	if _, err := state.CreateMaintenanceRequest("inventory", invalidOperation); !errors.Is(err, ErrMaintenanceRequestInvalid) {
		t.Fatalf("未知操作必须返回 ErrMaintenanceRequestInvalid，得到 %v", err)
	}
	longReason := MaintenanceRequestInput{Operation: MaintenanceAnalyze, Reason: strings.Repeat("长", 501)}
	if _, err := state.CreateMaintenanceRequest("inventory", longReason); !errors.Is(err, ErrMaintenanceRequestInvalid) {
		t.Fatalf("超长原因必须被拒绝，得到 %v", err)
	}
	if _, err := state.CreateMaintenanceRequest("customer", MaintenanceRequestInput{Operation: MaintenanceAnalyze, Reason: "x"}); !errors.Is(err, ErrMaintenanceRequestInvalid) {
		t.Fatalf("视图资产不能登记维护申请，得到 %v", err)
	}
	if _, err := state.CreateMaintenanceRequest("missing", MaintenanceRequestInput{Operation: MaintenanceAnalyze, Reason: "x"}); !errors.Is(err, ErrSnapshotAssetUnknown) {
		t.Fatalf("未知资产必须返回 ErrSnapshotAssetUnknown，得到 %v", err)
	}
	if len(state.MaintenanceRequests()) != 2 {
		t.Fatalf("被拒绝的申请不得写入登记表，当前 %d 条", len(state.MaintenanceRequests()))
	}
}

func TestParseSnapshotsLimit(t *testing.T) {
	if limit, err := ParseSnapshotsLimit(""); err != nil || limit != DefaultSnapshotsLimit {
		t.Fatalf("空值应取默认值：%d %v", limit, err)
	}
	if limit, err := ParseSnapshotsLimit(" 25 "); err != nil || limit != 25 {
		t.Fatalf("空格应被忽略：%d %v", limit, err)
	}
	if limit, err := ParseSnapshotsLimit("1"); err != nil || limit != 1 {
		t.Fatalf("下界 1 应合法：%d %v", limit, err)
	}
	if limit, err := ParseSnapshotsLimit("50"); err != nil || limit != 50 {
		t.Fatalf("上界 50 应合法：%d %v", limit, err)
	}
	for _, raw := range []string{"0", "51", "-1", "abc", "1.5"} {
		if _, err := ParseSnapshotsLimit(raw); !errors.Is(err, ErrSnapshotQueryInvalid) {
			t.Errorf("limit=%q 应返回 ErrSnapshotQueryInvalid，得到 %v", raw, err)
		}
	}
}

// ---------------------------------------------------------------------------
// HTTP 接口
// ---------------------------------------------------------------------------

func TestSnapshotHandlersReturnEnvelopes(t *testing.T) {
	state := NewState()
	server := httptest.NewServer(NewHandler(state, ""))
	defer server.Close()

	status, body := httpGetRunJSON(t, server, "/api/v1/assets/orders/snapshots?limit=3")
	if status != http.StatusOK {
		t.Fatalf("合法快照请求应返回 200，得到 %d：%s", status, body)
	}
	var record Record[SnapshotDetail]
	if err := json.Unmarshal(body, &record); err != nil {
		t.Fatal(err)
	}
	if record.State != DataStateCollected || record.Value == nil {
		t.Fatalf("快照明细应为 collected：%s", body)
	}
	if record.ObservedAt != nil {
		t.Fatal("演示快照数据不得声明观测时间")
	}
	if record.Value.Snapshots.Value.Limit != 3 || record.Value.Snapshots.Value.ReturnedCount != 3 || len(record.Value.Snapshots.Value.Snapshots) != 3 {
		t.Fatalf("limit=3 应只截断列表：%+v", record.Value.Snapshots.Value)
	}
	assertDemoSnapshotEvidence(t, "snapshotRecord.evidence", record.Evidence)

	_, fullBody := httpGetRunJSON(t, server, "/api/v1/assets/orders/snapshots")
	var fullRecord Record[SnapshotDetail]
	if err := json.Unmarshal(fullBody, &fullRecord); err != nil {
		t.Fatal(err)
	}
	if fullRecord.Value.Snapshots.Value.Limit != DefaultSnapshotsLimit || fullRecord.Value.Snapshots.Value.ReturnedCount != DefaultSnapshotsLimit {
		t.Fatalf("默认 limit 应为 %d：%+v", DefaultSnapshotsLimit, fullRecord.Value.Snapshots.Value)
	}
	if fullRecord.Value.Retention.Value.TimeTravel.EarliestSnapshotID != record.Value.Retention.Value.TimeTravel.EarliestSnapshotID {
		t.Fatal("limit 不得影响时间旅行范围推导")
	}

	for _, path := range []string{
		"/api/v1/assets/orders/snapshots?limit=0",
		"/api/v1/assets/orders/snapshots?limit=51",
		"/api/v1/assets/orders/snapshots?limit=abc",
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

	status, body = httpGetRunJSON(t, server, "/api/v1/assets/missing/snapshots")
	if status != http.StatusNotFound {
		t.Fatalf("未知资产的快照应返回 404，得到 %d：%s", status, body)
	}
	var missing Record[SnapshotDetail]
	if err := json.Unmarshal(body, &missing); err != nil {
		t.Fatal(err)
	}
	if missing.State != DataStateNotConnected || missing.Value != nil || strings.TrimSpace(missing.Reason) == "" {
		t.Fatalf("未知资产必须是 not-connected 且 value 为 null：%s", body)
	}
	assertDemoSnapshotEvidence(t, "missingSnapshot.evidence", missing.Evidence)

	status, body = httpGetRunJSON(t, server, "/api/v1/assets/customer/snapshots")
	if status != http.StatusOK {
		t.Fatalf("视图资产的快照应返回 200，得到 %d：%s", status, body)
	}
	var viewRecord Record[SnapshotDetail]
	if err := json.Unmarshal(body, &viewRecord); err != nil {
		t.Fatal(err)
	}
	if viewRecord.State != DataStateCollected || viewRecord.Value == nil || viewRecord.Value.HasPhysicalLayout {
		t.Fatalf("视图资产必须返回可解释的未采集区块：%s", body)
	}
	if viewRecord.Value.Snapshots.Collected || viewRecord.Value.Snapshots.Reason == "" {
		t.Fatalf("视图资产的快照区块必须 not-collected 并说明原因：%s", body)
	}

	status, body = httpGetRunJSON(t, server, "/api/v1/assets/orders/maintenance")
	if status != http.StatusOK {
		t.Fatalf("合法维护请求应返回 200，得到 %d：%s", status, body)
	}
	var maintenanceRecord Record[MaintenanceDetail]
	if err := json.Unmarshal(body, &maintenanceRecord); err != nil {
		t.Fatal(err)
	}
	if maintenanceRecord.State != DataStateCollected || maintenanceRecord.Value == nil {
		t.Fatalf("维护明细应为 collected：%s", body)
	}
	if len(maintenanceRecord.Value.Operations) != 6 || !maintenanceRecord.Value.History.Available() {
		t.Fatalf("维护明细必须包含操作清单与历史：%s", body)
	}
	status, body = httpGetRunJSON(t, server, "/api/v1/assets/missing/maintenance")
	if status != http.StatusNotFound {
		t.Fatalf("未知资产的维护明细应返回 404，得到 %d：%s", status, body)
	}
	var missingMaintenance Record[MaintenanceDetail]
	if err := json.Unmarshal(body, &missingMaintenance); err != nil {
		t.Fatal(err)
	}
	if missingMaintenance.State != DataStateNotConnected || missingMaintenance.Value != nil {
		t.Fatalf("未知资产维护明细必须是 not-connected：%s", body)
	}

	response, body := httpPostRunJSON(t, server, "/api/v1/assets/payment/maintenance/requests",
		`{"operation":"expire-snapshots","reason":"清理超出保留窗口的旧快照","dryRun":false}`)
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("合法维护申请应返回 201，得到 %d：%s", response.StatusCode, body)
	}
	if got := response.Header.Get("X-LakeView-Execution"); got != "not-executed" {
		t.Errorf("维护申请必须声明未执行，得到 X-LakeView-Execution=%q", got)
	}
	var requestRecord Record[MaintenanceRequest]
	if err := json.Unmarshal(body, &requestRecord); err != nil {
		t.Fatal(err)
	}
	if requestRecord.State != DataStateCollected || requestRecord.Value == nil {
		t.Fatalf("维护申请登记应返回 collected：%s", body)
	}
	request := requestRecord.Value
	if !request.RequiresApproval || request.Executed || request.State != MaintenanceRequestStatePending {
		t.Fatalf("维护申请状态不正确：%+v", request)
	}
	if request.Impact.AffectedSnapshotCount != 6 || request.Impact.RetentionWindow == "" {
		t.Fatalf("维护申请必须返回影响范围与保留窗口：%+v", request.Impact)
	}
	if request.Approval.Executor == "" || request.Approval.State != "pending" {
		t.Fatalf("维护申请必须返回执行者与审批状态：%+v", request.Approval)
	}
	assertDemoSnapshotEvidence(t, "maintenanceRequestRecord.evidence", request.Evidence)

	response, body = httpPostRunJSON(t, server, "/api/v1/assets/orders/maintenance/requests",
		`{"operation":"analyze","reason":"重算统计信息","dryRun":true}`)
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("dryRun 申请也应登记为待审批：%d %s", response.StatusCode, body)
	}
	var dryRunRecord Record[MaintenanceRequest]
	if err := json.Unmarshal(body, &dryRunRecord); err != nil {
		t.Fatal(err)
	}
	if dryRunRecord.Value == nil || !dryRunRecord.Value.DryRun || dryRunRecord.Value.Executed {
		t.Fatalf("dryRun 标记必须回显且仍未执行：%+v", dryRunRecord.Value)
	}

	badRequests := []string{
		`{"operation":"rewrite-data","reason":"x"}`,
		`{"operation":"analyze","reason":"x","executed":true}`,
		`{"operation":"analyze","executed":true}`,
		`{"reason":"缺少 operation"}`,
		`{"operation":"analyze","reason":"` + strings.Repeat("长", 501) + `"}`,
	}
	for _, payload := range badRequests {
		response, body := httpPostRunJSON(t, server, "/api/v1/assets/orders/maintenance/requests", payload)
		if response.StatusCode != http.StatusBadRequest {
			t.Errorf("%s 应返回 400，得到 %d：%s", payload, response.StatusCode, body)
		}
	}
	response, body = httpPostRunJSON(t, server, "/api/v1/assets/customer/maintenance/requests", `{"operation":"analyze","reason":"x"}`)
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("视图资产维护申请应返回 400，得到 %d：%s", response.StatusCode, body)
	}
	response, body = httpPostRunJSON(t, server, "/api/v1/assets/missing/maintenance/requests", `{"operation":"analyze","reason":"x"}`)
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("未知资产维护申请应返回 404，得到 %d：%s", response.StatusCode, body)
	}
	var missingRequest Record[MaintenanceRequest]
	if err := json.Unmarshal(body, &missingRequest); err != nil {
		t.Fatal(err)
	}
	if missingRequest.State != DataStateNotConnected || missingRequest.Value != nil {
		t.Fatalf("未知资产维护申请必须是 not-connected：%s", body)
	}
	if got := len(state.MaintenanceRequests()); got != 2 {
		t.Fatalf("被拒绝的申请不得写入登记表，当前 %d 条", got)
	}
}

// ---------------------------------------------------------------------------
// camelCase 契约与 SSE 隔离
// ---------------------------------------------------------------------------

func TestSnapshotJSONUsesCamelCaseContract(t *testing.T) {
	state := NewState()
	detail := snapshotDetailForTest(t, state, "payment")
	payload, err := json.Marshal(detail)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "snapshotDetail",
		"assetId", "tableName", "tableType", "fileFormat", "compression", "hasPhysicalLayout",
		"currentSnapshot", "snapshots", "refs", "retention", "fileHealth", "partitions", "metadata",
		"note", "evidence",
	)
	current, _ := decoded["currentSnapshot"].(map[string]any)
	requireJSONKeys(t, current, "snapshotDetail.currentSnapshot",
		"snapshotId", "parentSnapshotId", "committedAt", "committedBy", "operation", "summary",
		"manifestCount", "manifestBytes", "isCurrent",
	)
	summary, _ := current["summary"].(map[string]any)
	requireJSONKeys(t, summary, "snapshotDetail.currentSnapshot.summary",
		"addedRecords", "deletedRecords", "addedFiles", "deletedFiles", "addedBytes", "deletedBytes",
	)
	snapshotsBlock, _ := decoded["snapshots"].(map[string]any)
	requireJSONKeys(t, snapshotsBlock, "snapshotDetail.snapshots", "collected", "value", "evidence")
	snapshots, _ := snapshotsBlock["value"].(map[string]any)
	requireJSONKeys(t, snapshots, "snapshotDetail.snapshots.value",
		"limit", "returnedCount", "lifetimeSnapshotCount", "retainedSnapshotCount",
		"expiredSnapshotCount", "snapshots", "activity", "note",
	)
	firstSnapshot, _ := snapshots["snapshots"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstSnapshot, "snapshotDetail.snapshots.value.snapshots[]",
		"snapshotId", "parentSnapshotId", "committedAt", "committedBy", "operation", "summary",
		"manifestCount", "manifestBytes", "isCurrent",
	)
	refsBlock, _ := decoded["refs"].(map[string]any)
	refs, _ := refsBlock["value"].(map[string]any)
	requireJSONKeys(t, refs, "snapshotDetail.refs.value",
		"branches", "tags", "rollbackPoints", "currentBranch", "note",
	)
	firstBranch, _ := refs["branches"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstBranch, "snapshotDetail.refs.value.branches[]",
		"name", "type", "snapshotId", "retentionPolicy", "maxRefAge",
	)
	firstRollback, _ := refs["rollbackPoints"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstRollback, "snapshotDetail.refs.value.rollbackPoints[]",
		"snapshotId", "committedAt", "refName", "reason", "withinRetention",
	)
	retentionBlock, _ := decoded["retention"].(map[string]any)
	retention, _ := retentionBlock["value"].(map[string]any)
	requireJSONKeys(t, retention, "snapshotDetail.retention.value", "policy", "timeTravel", "expiring", "note")
	policy, _ := retention["policy"].(map[string]any)
	requireJSONKeys(t, policy, "snapshotDetail.retention.value.policy",
		"maxSnapshotCount", "maxSnapshotAgeDays", "minSnapshotsToKeep", "expiryWarningDays", "source", "evidence",
	)
	timeTravel, _ := retention["timeTravel"].(map[string]any)
	requireJSONKeys(t, timeTravel, "snapshotDetail.retention.value.timeTravel",
		"earliestAt", "earliestSnapshotId", "latestAt", "latestSnapshotId",
		"retainedSnapshotCount", "excludedSnapshotCount", "basis", "note",
	)
	firstExpiring, _ := retention["expiring"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstExpiring, "snapshotDetail.retention.value.expiring[]",
		"snapshotId", "committedAt", "expiresAt", "daysUntilExpiry", "trigger", "reason",
	)
	filesBlock, _ := decoded["fileHealth"].(map[string]any)
	files, _ := filesBlock["value"].(map[string]any)
	requireJSONKeys(t, files, "snapshotDetail.fileHealth.value",
		"dataFileCount", "dataBytes", "averageFileBytes", "p50FileBytes", "p95FileBytes",
		"smallFileThresholdBytes", "smallFileRatioWarnThreshold", "smallFileCount", "smallFileRatio",
		"fileSizeBuckets", "deleteFiles", "orphanFileCount", "orphanBytes", "activeBytes",
		"reclaimableBytes", "metadataBytes", "note", "evidence",
	)
	deleteFiles, _ := files["deleteFiles"].(map[string]any)
	requireJSONKeys(t, deleteFiles, "snapshotDetail.fileHealth.value.deleteFiles",
		"positionDeleteFileCount", "positionDeleteBytes", "equalityDeleteFileCount",
		"equalityDeleteBytes", "danglingDeleteFileCount", "danglingDeleteBytes",
	)
	firstBucket, _ := files["fileSizeBuckets"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstBucket, "snapshotDetail.fileHealth.value.fileSizeBuckets[]",
		"label", "lowerBytes", "upperBytes", "fileCount", "bytes",
	)
	partitionsBlock, _ := decoded["partitions"].(map[string]any)
	partitions, _ := partitionsBlock["value"].(map[string]any)
	requireJSONKeys(t, partitions, "snapshotDetail.partitions.value",
		"partitionCount", "partitionField", "listedPartitionCount", "partitions", "hottest", "skew", "note", "evidence",
	)
	skew, _ := partitions["skew"].(map[string]any)
	requireJSONKeys(t, skew, "snapshotDetail.partitions.value.skew",
		"hottestShare", "p95P50Ratio", "threshold", "exceeded", "measure",
	)
	metadataBlock, _ := decoded["metadata"].(map[string]any)
	metadata, _ := metadataBlock["value"].(map[string]any)
	requireJSONKeys(t, metadata, "snapshotDetail.metadata.value",
		"metadataFileLocation", "manifestCount", "manifestBytes", "oldMetadataFileCount",
		"statisticsComputedAt", "statisticsAgeHours", "statisticsStaleAfterHours",
		"statisticsStale", "statisticsColumnCount", "note", "evidence",
	)
	assertNoSnakeCaseKeys(t, decoded, "snapshotDetail")

	maintenance := maintenanceDetailForTest(t, state, "payment")
	maintenancePayload, err := json.Marshal(maintenance)
	if err != nil {
		t.Fatal(err)
	}
	var maintenanceDecoded map[string]any
	if err := json.Unmarshal(maintenancePayload, &maintenanceDecoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, maintenanceDecoded, "maintenanceDetail",
		"assetId", "tableName", "tableType", "hasPhysicalLayout", "history", "autoMaintenance", "operations", "note", "evidence",
	)
	history, _ := maintenanceDecoded["history"].(map[string]any)
	historyValue, _ := history["value"].(map[string]any)
	requireJSONKeys(t, historyValue, "maintenanceDetail.history.value",
		"runs", "succeededCount", "failedCount", "skippedCount", "lastSucceededAt", "note",
	)
	firstRun, _ := historyValue["runs"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstRun, "maintenanceDetail.history.value.runs[]",
		"runId", "operation", "trigger", "startedAt", "finishedAt", "durationMs",
		"scannedBytes", "reclaimedBytes", "affectedFiles", "affectedSnapshots",
		"estimatedCost", "result", "note", "evidence",
	)
	cost, _ := firstRun["estimatedCost"].(map[string]any)
	requireJSONKeys(t, cost, "maintenanceDetail.history.value.runs[].estimatedCost",
		"amount", "currency", "basis", "isEstimate", "owner", "note",
	)
	autoBlock, _ := maintenanceDecoded["autoMaintenance"].(map[string]any)
	auto, _ := autoBlock["value"].(map[string]any)
	requireJSONKeys(t, auto, "maintenanceDetail.autoMaintenance.value",
		"enabled", "inheritedFrom", "scopeName", "effectivePolicy", "skippedOperations", "nextScheduledAt", "note", "evidence",
	)
	firstOption, _ := maintenanceDecoded["operations"].([]any)[0].(map[string]any)
	requireJSONKeys(t, firstOption, "maintenanceDetail.operations[]",
		"operation", "label", "description", "applicable", "threshold", "retentionWindow",
		"impactScope", "riskLevel", "risks",
	)
	assertNoSnakeCaseKeys(t, maintenanceDecoded, "maintenanceDetail")

	request, err := state.CreateMaintenanceRequest("payment", MaintenanceRequestInput{Operation: MaintenanceAnalyze, Reason: "契约测试"})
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
	requireJSONKeys(t, requestDecoded, "maintenanceRequest",
		"requestId", "assetId", "operation", "reason", "requestedAt", "dryRun",
		"requiresApproval", "executed", "state", "impact", "approval", "risks", "note", "evidence",
	)
	impact, _ := requestDecoded["impact"].(map[string]any)
	requireJSONKeys(t, impact, "maintenanceRequest.impact",
		"affectedSnapshotCount", "affectedSnapshots", "affectedFileCount", "affectedOrphanFileCount",
		"affectedManifestCount", "retentionWindow", "estimatedReclaimedBytes", "estimatedScannedBytes",
		"timeTravelEarliestBefore", "timeTravelEarliestAfter", "note", "evidence",
	)
	approval, _ := requestDecoded["approval"].(map[string]any)
	requireJSONKeys(t, approval, "maintenanceRequest.approval",
		"required", "state", "approvers", "requestedBy", "executor", "note",
	)
	assertNoSnakeCaseKeys(t, requestDecoded, "maintenanceRequest")
}

func TestSnapshotsStayOutOfRealtimeSnapshot(t *testing.T) {
	payload, err := json.Marshal(NewState().Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, leaked := range []string{
		`"p50FileBytes"`, `"p95FileBytes"`, `"smallFileRatio"`, `"orphanFileCount"`,
		`"positionDeleteFileCount"`, `"reclaimableBytes"`, `"manifestCount"`, `"autoMaintenance"`,
		`"maintenanceRequests"`, `"timeTravel"`, `"rollbackPoints"`, `"expiring"`,
		`"estimatedReclaimedBytes"`, `"requiresApproval"`, `"retentionWindow"`,
	} {
		if strings.Contains(text, leaked) {
			t.Fatalf("2 秒 SSE 快照不应携带快照 / 维护域字段 %s：%s", leaked, text)
		}
	}
}

// ---------------------------------------------------------------------------
// 证据与引用一致性
// ---------------------------------------------------------------------------

func TestSnapshotEvidenceStaysDemo(t *testing.T) {
	state := NewState()
	for _, assetID := range []string{"orders", "events", "inventory", "payment", "customer"} {
		detail := snapshotDetailForTest(t, state, assetID)
		assertDemoSnapshotEvidence(t, assetID+".record", detail.Evidence)
		blocks := []struct {
			name      string
			collected bool
			reason    string
			hasValue  bool
			evidence  EvidenceMeta
		}{
			{"snapshots", detail.Snapshots.Collected, detail.Snapshots.Reason, detail.Snapshots.Value != nil, detail.Snapshots.Evidence},
			{"refs", detail.Refs.Collected, detail.Refs.Reason, detail.Refs.Value != nil, detail.Refs.Evidence},
			{"retention", detail.Retention.Collected, detail.Retention.Reason, detail.Retention.Value != nil, detail.Retention.Evidence},
			{"fileHealth", detail.FileHealth.Collected, detail.FileHealth.Reason, detail.FileHealth.Value != nil, detail.FileHealth.Evidence},
			{"partitions", detail.Partitions.Collected, detail.Partitions.Reason, detail.Partitions.Value != nil, detail.Partitions.Evidence},
			{"metadata", detail.Metadata.Collected, detail.Metadata.Reason, detail.Metadata.Value != nil, detail.Metadata.Evidence},
		}
		for _, block := range blocks {
			assertSnapshotBlockEvidence(t, assetID+"."+block.name, block.collected, block.reason, block.hasValue, block.evidence)
		}
		if detail.Retention.Available() {
			assertDemoSnapshotEvidence(t, assetID+".retention.policy", detail.Retention.Value.Policy.Evidence)
		}
		if detail.FileHealth.Available() {
			assertDemoSnapshotEvidence(t, assetID+".fileHealth.value", detail.FileHealth.Value.Evidence)
		}
		if detail.Partitions.Available() {
			assertDemoSnapshotEvidence(t, assetID+".partitions.value", detail.Partitions.Value.Evidence)
		}
		if detail.Metadata.Available() {
			assertDemoSnapshotEvidence(t, assetID+".metadata.value", detail.Metadata.Value.Evidence)
		}
		maintenance := maintenanceDetailForTest(t, state, assetID)
		assertDemoSnapshotEvidence(t, assetID+".maintenance", maintenance.Evidence)
		assertDemoSnapshotEvidence(t, assetID+".maintenance.history", maintenance.History.Evidence)
		if maintenance.History.Available() {
			for _, run := range maintenance.History.Value.Runs {
				assertDemoSnapshotEvidence(t, assetID+".run."+run.RunID, run.Evidence)
			}
		}
		assertDemoSnapshotEvidence(t, assetID+".autoMaintenance", maintenance.AutoMaintenance.Evidence)
	}
	request, err := state.CreateMaintenanceRequest("orders", MaintenanceRequestInput{Operation: MaintenanceOptimize, Reason: "证据测试"})
	if err != nil {
		t.Fatal(err)
	}
	assertDemoSnapshotEvidence(t, "maintenanceRequest", request.Evidence)
	assertDemoSnapshotEvidence(t, "maintenanceRequest.impact", request.Impact.Evidence)
}

func TestSnapshotRefsAndRollbackReferences(t *testing.T) {
	state := NewState()
	for _, assetID := range []string{"orders", "events", "inventory", "payment"} {
		detail := snapshotDetailForTest(t, state, assetID)
		snapshots := detail.Snapshots.Value.Snapshots
		byID := snapshotIDSet(snapshots)
		if len(byID) != len(snapshots) {
			t.Fatalf("%s 的快照 ID 必须唯一", assetID)
		}
		currentCount := 0
		for index, snapshot := range snapshots {
			if snapshot.IsCurrent {
				currentCount++
			}
			if index < len(snapshots)-1 && snapshot.ParentSnapshotID != snapshots[index+1].SnapshotID {
				t.Fatalf("%s 的快照父链断裂：%s -> %s", assetID, snapshot.SnapshotID, snapshot.ParentSnapshotID)
			}
			if index == len(snapshots)-1 && snapshot.ParentSnapshotID != "" {
				t.Fatalf("%s 的最旧快照不应有父快照", assetID)
			}
			if !snapshot.Operation.Valid() {
				t.Fatalf("%s 的快照操作非法：%q", assetID, snapshot.Operation)
			}
		}
		if currentCount != 1 {
			t.Fatalf("%s 必须恰好有一个当前快照，得到 %d", assetID, currentCount)
		}
		refs := detail.Refs.Value
		for _, ref := range append(append([]SnapshotRef{}, refs.Branches...), refs.Tags...) {
			if !ref.Type.Valid() {
				t.Fatalf("%s 的引用类型非法：%+v", assetID, ref)
			}
			if _, ok := byID[ref.SnapshotID]; !ok {
				t.Fatalf("%s 的引用 %s 指向不存在的快照 %s", assetID, ref.Name, ref.SnapshotID)
			}
			if strings.TrimSpace(ref.RetentionPolicy) == "" || strings.TrimSpace(ref.MaxRefAge) == "" {
				t.Fatalf("%s 的引用必须写明保留策略与最长引用期：%+v", assetID, ref)
			}
		}
		within := 0
		for _, point := range refs.RollbackPoints {
			if _, ok := byID[point.SnapshotID]; !ok {
				t.Fatalf("%s 的回滚点指向不存在的快照 %s", assetID, point.SnapshotID)
			}
			if point.WithinRetention {
				within++
			}
		}
		if within == 0 {
			t.Fatalf("%s 至少需要一个仍在时间旅行范围内的回滚点", assetID)
		}
		earliest := detail.Retention.Value.TimeTravel.EarliestSnapshotID
		if _, ok := byID[earliest]; !ok {
			t.Fatalf("%s 的时间旅行最早快照不在列表中：%s", assetID, earliest)
		}
		latest := detail.Retention.Value.TimeTravel.LatestSnapshotID
		if latest != detail.CurrentSnapshot.SnapshotID {
			t.Fatalf("%s 的时间旅行最晚快照必须是当前快照：%s vs %s", assetID, latest, detail.CurrentSnapshot.SnapshotID)
		}
	}

	payment := snapshotDetailForTest(t, state, "payment")
	outside := 0
	for _, point := range payment.Refs.Value.RollbackPoints {
		if !point.WithinRetention {
			outside++
		}
	}
	if outside == 0 {
		t.Fatal("payment 必须演示一个已超出时间旅行范围的旧回滚点")
	}

	// 返回值为深拷贝：修改一次读取结果不得影响下一次读取。
	mutated := snapshotDetailForTest(t, state, "orders")
	mutated.Snapshots.Value.Snapshots[0].CommittedBy = "被外部修改"
	fresh := snapshotDetailForTest(t, state, "orders")
	if fresh.Snapshots.Value.Snapshots[0].CommittedBy == "被外部修改" {
		t.Fatal("快照明细必须在读取时深拷贝，不能共享内部切片")
	}
}
