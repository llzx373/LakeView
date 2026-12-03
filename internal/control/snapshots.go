package control

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 本文件实现路线图 5.2.1「真实 Iceberg 快照与表维护信息」的控制面领域模型。
//
// 约定：
//   - 快照、分支/标签、回滚点、保留与时间旅行、文件健康、分区统计、元数据状态、
//     维护历史与自动维护全部通过独立 GET 返回 Record[T]，不进入 2 秒一次的 SSE 快照；
//   - 时间旅行范围必须由「快照列表 + 保留策略」推导，不能写死窗口；
//   - 文件健康（平均 / P50 / P95 / 小文件比例）与分区倾斜（最热分区占比、P95/P50）
//     都由演示采样计算，证据一律 origin=demo、source=内置快照演示数据、
//     observedAt 为空、isEstimate=true；
//   - 维护申请只登记待审批记录（requiresApproval=true、executed=false、state=pending），
//     绝不执行 optimize / compact / vacuum / expire-snapshots / rewrite-manifests / analyze
//     （路线图 12.3：保留窗口、影响对象、执行者、审批与风险必须随申请返回）；
//   - 视图类资产没有物理布局：相关区块返回 not-collected 并写明原因，不能把 0 当成已采集。

// ---------------------------------------------------------------------------
// 枚举
// ---------------------------------------------------------------------------

// SnapshotOperation 是 Iceberg 快照的提交操作类型。
// 注意：expire 是维护动作而不是写入提交；真实 Iceberg 的 expire_snapshots 不会产生新快照，
// 但 API 契约保留该取值以描述历史 / 外部目录回放数据，前端必须能展示而不是报未知。
type SnapshotOperation string

const (
	SnapshotOperationAppend    SnapshotOperation = "append"
	SnapshotOperationOverwrite SnapshotOperation = "overwrite"
	SnapshotOperationDelete    SnapshotOperation = "delete"
	SnapshotOperationReplace   SnapshotOperation = "replace"
	SnapshotOperationExpire    SnapshotOperation = "expire"
)

// SnapshotOperations 按写入到维护的顺序列出全部合法快照操作。
func SnapshotOperations() []SnapshotOperation {
	return []SnapshotOperation{
		SnapshotOperationAppend,
		SnapshotOperationOverwrite,
		SnapshotOperationDelete,
		SnapshotOperationReplace,
		SnapshotOperationExpire,
	}
}

// Valid 判断快照操作是否属于受支持枚举。
func (o SnapshotOperation) Valid() bool {
	for _, operation := range SnapshotOperations() {
		if operation == o {
			return true
		}
	}
	return false
}

// SnapshotRefType 是分支 / 标签引用类型。
type SnapshotRefType string

const (
	SnapshotRefBranch SnapshotRefType = "branch"
	SnapshotRefTag    SnapshotRefType = "tag"
)

// Valid 判断引用类型是否属于受支持枚举。
func (t SnapshotRefType) Valid() bool {
	return t == SnapshotRefBranch || t == SnapshotRefTag
}

// MaintenanceOperation 是表维护操作类型。
type MaintenanceOperation string

const (
	MaintenanceOptimize         MaintenanceOperation = "optimize"
	MaintenanceCompact          MaintenanceOperation = "compact"
	MaintenanceVacuum           MaintenanceOperation = "vacuum"
	MaintenanceExpireSnapshots  MaintenanceOperation = "expire-snapshots"
	MaintenanceRewriteManifests MaintenanceOperation = "rewrite-manifests"
	MaintenanceAnalyze          MaintenanceOperation = "analyze"
)

// MaintenanceOperations 按维护意图列出全部合法维护操作。
func MaintenanceOperations() []MaintenanceOperation {
	return []MaintenanceOperation{
		MaintenanceOptimize,
		MaintenanceCompact,
		MaintenanceVacuum,
		MaintenanceExpireSnapshots,
		MaintenanceRewriteManifests,
		MaintenanceAnalyze,
	}
}

// Valid 判断维护操作是否属于受支持枚举。
func (o MaintenanceOperation) Valid() bool {
	for _, operation := range MaintenanceOperations() {
		if operation == o {
			return true
		}
	}
	return false
}

// MaintenanceTrigger 说明维护由谁触发。
type MaintenanceTrigger string

const (
	MaintenanceTriggerAutomatic MaintenanceTrigger = "automatic"
	MaintenanceTriggerManual    MaintenanceTrigger = "manual"
	MaintenanceTriggerScheduled MaintenanceTrigger = "scheduled"
)

// Valid 判断触发方式是否属于受支持枚举。
func (t MaintenanceTrigger) Valid() bool {
	return t == MaintenanceTriggerAutomatic || t == MaintenanceTriggerManual || t == MaintenanceTriggerScheduled
}

// MaintenanceResult 是维护执行结果。skipped 必须带真实跳过原因，不能是空的“已跳过”。
type MaintenanceResult string

const (
	MaintenanceSucceeded MaintenanceResult = "succeeded"
	MaintenanceFailed    MaintenanceResult = "failed"
	MaintenanceSkipped   MaintenanceResult = "skipped"
)

// MaintenanceResults 按成功 → 失败 → 跳过的顺序列出全部结果。
func MaintenanceResults() []MaintenanceResult {
	return []MaintenanceResult{MaintenanceSucceeded, MaintenanceFailed, MaintenanceSkipped}
}

// Valid 判断维护结果是否属于受支持枚举。
func (r MaintenanceResult) Valid() bool {
	for _, result := range MaintenanceResults() {
		if result == r {
			return true
		}
	}
	return false
}

// MaintenanceSkipCategory 把跳过原因归类，便于前端分组与后续统计。
type MaintenanceSkipCategory string

const (
	// MaintenanceSkipConditionNotMet 表示没有满足阈值的对象（例如无小文件）。
	MaintenanceSkipConditionNotMet MaintenanceSkipCategory = "condition-not-met"
	// MaintenanceSkipRetention 表示保留窗口阻止了删除或过期。
	MaintenanceSkipRetention MaintenanceSkipCategory = "retention-window"
	// MaintenanceSkipPolicy 表示策略未启用或需要人工审批。
	MaintenanceSkipPolicy MaintenanceSkipCategory = "policy"
	// MaintenanceSkipDeferred 表示维护被写入 / 队列等运行时条件推迟。
	MaintenanceSkipDeferred MaintenanceSkipCategory = "deferred"
	// MaintenanceSkipNotApplicable 表示表布局不支持该操作（例如视图没有物理文件）。
	MaintenanceSkipNotApplicable MaintenanceSkipCategory = "not-applicable"
)

// MaintenanceSkipCategories 按“无对象 → 保留 → 策略 → 推迟 → 不适用”的顺序列出全部分类。
func MaintenanceSkipCategories() []MaintenanceSkipCategory {
	return []MaintenanceSkipCategory{
		MaintenanceSkipConditionNotMet,
		MaintenanceSkipRetention,
		MaintenanceSkipPolicy,
		MaintenanceSkipDeferred,
		MaintenanceSkipNotApplicable,
	}
}

// Valid 判断跳过原因分类是否属于受支持枚举。
func (c MaintenanceSkipCategory) Valid() bool {
	for _, category := range MaintenanceSkipCategories() {
		if category == c {
			return true
		}
	}
	return false
}

// MaintenanceSkipCode 是跳过原因的结构化编码：文案可以本地化，但编码与分类必须稳定。
type MaintenanceSkipCode string

const (
	MaintenanceSkipNoSmallFiles          MaintenanceSkipCode = "no-small-files"
	MaintenanceSkipNoOrphanFiles         MaintenanceSkipCode = "no-orphan-files"
	MaintenanceSkipNoExpiredSnapshots    MaintenanceSkipCode = "no-expired-snapshots"
	MaintenanceSkipNoDeleteFiles         MaintenanceSkipCode = "no-delete-files"
	MaintenanceSkipStatisticsFresh       MaintenanceSkipCode = "statistics-fresh"
	MaintenanceSkipRetentionWindow       MaintenanceSkipCode = "retention-window"
	MaintenanceSkipAutoMaintenanceOff    MaintenanceSkipCode = "auto-maintenance-disabled"
	MaintenanceSkipApprovalRequired      MaintenanceSkipCode = "approval-required"
	MaintenanceSkipWriteInProgress       MaintenanceSkipCode = "write-in-progress"
	MaintenanceSkipQueueSlotUnavailable  MaintenanceSkipCode = "queue-slot-unavailable"
	MaintenanceSkipNotApplicableToLayout MaintenanceSkipCode = "not-applicable"
)

// MaintenanceSkipCodes 列出全部受支持的跳过原因编码。
func MaintenanceSkipCodes() []MaintenanceSkipCode {
	return []MaintenanceSkipCode{
		MaintenanceSkipNoSmallFiles,
		MaintenanceSkipNoOrphanFiles,
		MaintenanceSkipNoExpiredSnapshots,
		MaintenanceSkipNoDeleteFiles,
		MaintenanceSkipStatisticsFresh,
		MaintenanceSkipRetentionWindow,
		MaintenanceSkipAutoMaintenanceOff,
		MaintenanceSkipApprovalRequired,
		MaintenanceSkipWriteInProgress,
		MaintenanceSkipQueueSlotUnavailable,
		MaintenanceSkipNotApplicableToLayout,
	}
}

// Valid 判断跳过原因编码是否属于受支持枚举。
func (c MaintenanceSkipCode) Valid() bool {
	for _, code := range MaintenanceSkipCodes() {
		if code == c {
			return true
		}
	}
	return false
}

// Category 把跳过原因编码归类；未知编码归为“无对象”，但调用方必须先校验 Valid。
func (c MaintenanceSkipCode) Category() MaintenanceSkipCategory {
	switch c {
	case MaintenanceSkipNoSmallFiles, MaintenanceSkipNoOrphanFiles,
		MaintenanceSkipNoExpiredSnapshots, MaintenanceSkipNoDeleteFiles,
		MaintenanceSkipStatisticsFresh:
		return MaintenanceSkipConditionNotMet
	case MaintenanceSkipRetentionWindow:
		return MaintenanceSkipRetention
	case MaintenanceSkipAutoMaintenanceOff, MaintenanceSkipApprovalRequired:
		return MaintenanceSkipPolicy
	case MaintenanceSkipWriteInProgress, MaintenanceSkipQueueSlotUnavailable:
		return MaintenanceSkipDeferred
	case MaintenanceSkipNotApplicableToLayout:
		return MaintenanceSkipNotApplicable
	default:
		return MaintenanceSkipConditionNotMet
	}
}

// DefaultText 返回跳过原因的标准中文说明；调用方可以补充更具体的实测原因。
func (c MaintenanceSkipCode) DefaultText() string {
	switch c {
	case MaintenanceSkipNoSmallFiles:
		return "无小文件达到阈值"
	case MaintenanceSkipNoOrphanFiles:
		return "未发现孤立文件"
	case MaintenanceSkipNoExpiredSnapshots:
		return "没有超出保留窗口的快照"
	case MaintenanceSkipNoDeleteFiles:
		return "没有需要重写的 Delete 文件"
	case MaintenanceSkipStatisticsFresh:
		return "统计信息仍在有效期"
	case MaintenanceSkipRetentionWindow:
		return "保留窗口内快照不可删除"
	case MaintenanceSkipAutoMaintenanceOff:
		return "表未启用自动维护"
	case MaintenanceSkipApprovalRequired:
		return "该操作需要人工审批，自动维护不会执行"
	case MaintenanceSkipWriteInProgress:
		return "正在写入的文件锁使维护窗口推迟"
	case MaintenanceSkipQueueSlotUnavailable:
		return "维护队列窗口已排满"
	case MaintenanceSkipNotApplicableToLayout:
		return "该操作不适用于当前表布局"
	default:
		return "跳过原因未归类"
	}
}

// AutoMaintenanceScope 是自动维护策略的继承层级：表 → 命名空间 → Catalog 默认。
type AutoMaintenanceScope string

const (
	AutoMaintenanceScopeTable          AutoMaintenanceScope = "table"
	AutoMaintenanceScopeNamespace      AutoMaintenanceScope = "namespace"
	AutoMaintenanceScopeCatalogDefault AutoMaintenanceScope = "catalog-default"
)

// Valid 判断继承层级是否属于受支持枚举。
func (s AutoMaintenanceScope) Valid() bool {
	return s == AutoMaintenanceScopeTable || s == AutoMaintenanceScopeNamespace || s == AutoMaintenanceScopeCatalogDefault
}

// MaintenanceRequestState 是维护申请状态；本步骤只会产生 pending。
type MaintenanceRequestState string

// MaintenanceRequestStatePending 表示申请已登记、等待人工审批，尚未执行。
const MaintenanceRequestStatePending MaintenanceRequestState = "pending"

// ---------------------------------------------------------------------------
// 通用区块包装：每块独立 collected 标记 + 证据
// ---------------------------------------------------------------------------

// SnapshotBlock 是快照 / 维护聚合中的单个区块。
// Collected=false 时 Value 必须为 nil，Reason 必须说明为什么没有采集，
// 不能用零值对象冒充已采集（视图资产尤其如此）。
type SnapshotBlock[T any] struct {
	Collected bool         `json:"collected"`
	Reason    string       `json:"reason,omitempty"`
	Value     *T           `json:"value"`
	Evidence  EvidenceMeta `json:"evidence"`
}

// Available 表示该区块是否真的带有可用数据。
func (b SnapshotBlock[T]) Available() bool {
	return b.Collected && b.Value != nil
}

func collectedSnapshotBlock[T any](value T, evidence EvidenceMeta) SnapshotBlock[T] {
	payload := value
	return SnapshotBlock[T]{Collected: true, Value: &payload, Evidence: evidence}
}

func missingSnapshotBlock[T any](reason string, evidence EvidenceMeta) SnapshotBlock[T] {
	return SnapshotBlock[T]{Collected: false, Reason: strings.TrimSpace(reason), Value: nil, Evidence: evidence}
}

// ---------------------------------------------------------------------------
// 领域模型：快照、分支与标签、回滚点
// ---------------------------------------------------------------------------

// SnapshotSummaryMetrics 是一次提交新增 / 删除的记录、文件与字节。
// DeletedBytes 只表示本次提交声明删除的文件字节，不一定等于可回收空间。
type SnapshotSummaryMetrics struct {
	AddedRecords   int64 `json:"addedRecords"`
	DeletedRecords int64 `json:"deletedRecords"`
	AddedFiles     int   `json:"addedFiles"`
	DeletedFiles   int   `json:"deletedFiles"`
	AddedBytes     int64 `json:"addedBytes"`
	DeletedBytes   int64 `json:"deletedBytes"`
}

// TableSnapshot 是一个 Iceberg 快照的提交摘要。
type TableSnapshot struct {
	SnapshotID       string                 `json:"snapshotId"`
	ParentSnapshotID string                 `json:"parentSnapshotId"`
	CommittedAt      *time.Time             `json:"committedAt"`
	CommittedBy      string                 `json:"committedBy"`
	Operation        SnapshotOperation      `json:"operation"`
	Summary          SnapshotSummaryMetrics `json:"summary"`
	ManifestCount    int                    `json:"manifestCount"`
	ManifestBytes    int64                  `json:"manifestBytes"`
	IsCurrent        bool                   `json:"isCurrent"`
}

// SnapshotRef 是分支或标签引用。
type SnapshotRef struct {
	Name            string          `json:"name"`
	Type            SnapshotRefType `json:"type"`
	SnapshotID      string          `json:"snapshotId"`
	RetentionPolicy string          `json:"retentionPolicy"`
	MaxRefAge       string          `json:"maxRefAge"`
}

// RollbackPoint 是可回滚的历史快照；WithinRetention 由时间旅行范围推导，
// false 表示该回滚点已超出可查询范围，不能直接用于 time travel。
type RollbackPoint struct {
	SnapshotID      string     `json:"snapshotId"`
	CommittedAt     *time.Time `json:"committedAt"`
	RefName         string     `json:"refName"`
	Reason          string     `json:"reason"`
	WithinRetention bool       `json:"withinRetention"`
}

// SnapshotRefs 是分支、标签、当前分支与回滚点清单。
type SnapshotRefs struct {
	Branches       []SnapshotRef   `json:"branches"`
	Tags           []SnapshotRef   `json:"tags"`
	RollbackPoints []RollbackPoint `json:"rollbackPoints"`
	CurrentBranch  string          `json:"currentBranch"`
	Note           string          `json:"note"`
}

// SnapshotActivityPoint 是按提交窗口聚合的快照活动；用于替换资产模型里
// 缺少真实快照支撑的紧凑活跃度数组。
type SnapshotActivityPoint struct {
	Index          int        `json:"index"`
	StartAt        *time.Time `json:"startAt"`
	EndAt          *time.Time `json:"endAt"`
	CommitCount    int        `json:"commitCount"`
	AddedRecords   int64      `json:"addedRecords"`
	DeletedRecords int64      `json:"deletedRecords"`
	AddedBytes     int64      `json:"addedBytes"`
}

// SnapshotList 是快照列表区块。Limit 由请求参数决定，返回数量不得超过 Limit；
// 保留与时间旅行始终基于完整列表推导，不受 limit 影响。
type SnapshotList struct {
	Limit                 int                     `json:"limit"`
	ReturnedCount         int                     `json:"returnedCount"`
	LifetimeSnapshotCount int                     `json:"lifetimeSnapshotCount"`
	RetainedSnapshotCount int                     `json:"retainedSnapshotCount"`
	ExpiredSnapshotCount  int                     `json:"expiredSnapshotCount"`
	Snapshots             []TableSnapshot         `json:"snapshots"`
	Activity              []SnapshotActivityPoint `json:"activity"`
	Note                  string                  `json:"note"`
}

// ---------------------------------------------------------------------------
// 保留与时间旅行
// ---------------------------------------------------------------------------

// SnapshotRetentionPolicy 是快照保留策略。Source 必须写明策略来源（表属性 / 命名空间 / Catalog 默认）。
type SnapshotRetentionPolicy struct {
	MaxSnapshotCount   int          `json:"maxSnapshotCount"`
	MaxSnapshotAgeDays int          `json:"maxSnapshotAgeDays"`
	MinSnapshotsToKeep int          `json:"minSnapshotsToKeep"`
	ExpiryWarningDays  int          `json:"expiryWarningDays"`
	Source             string       `json:"source"`
	Evidence           EvidenceMeta `json:"evidence"`
}

// Validate 校验保留策略的自洽性：至少有数量或天数限制，最少保留量不能超过数量上限。
func (p SnapshotRetentionPolicy) Validate() error {
	if p.MaxSnapshotCount < 0 || p.MaxSnapshotAgeDays < 0 || p.MinSnapshotsToKeep < 0 || p.ExpiryWarningDays < 0 {
		return errors.New("保留策略数值不能为负")
	}
	if p.MaxSnapshotCount == 0 && p.MaxSnapshotAgeDays == 0 {
		return errors.New("保留策略必须至少声明快照数量或保留天数")
	}
	if p.MaxSnapshotCount > 0 && p.MinSnapshotsToKeep > p.MaxSnapshotCount {
		return errors.New("最少保留快照数不能超过保留数量上限")
	}
	return nil
}

// TimeTravelRange 是可时间旅行查询的推导范围。
// Basis 必须写明推导依据，不得出现“固定 7 天”这类写死结论。
type TimeTravelRange struct {
	EarliestAt            *time.Time `json:"earliestAt"`
	EarliestSnapshotID    string     `json:"earliestSnapshotId"`
	LatestAt              *time.Time `json:"latestAt"`
	LatestSnapshotID      string     `json:"latestSnapshotId"`
	RetainedSnapshotCount int        `json:"retainedSnapshotCount"`
	ExcludedSnapshotCount int        `json:"excludedSnapshotCount"`
	Basis                 string     `json:"basis"`
	Note                  string     `json:"note"`
}

// ExpiringSnapshot 是即将超出保留窗口的快照。
type ExpiringSnapshot struct {
	SnapshotID      string     `json:"snapshotId"`
	CommittedAt     *time.Time `json:"committedAt"`
	ExpiresAt       *time.Time `json:"expiresAt"`
	DaysUntilExpiry *int       `json:"daysUntilExpiry"`
	Trigger         string     `json:"trigger"`
	Reason          string     `json:"reason"`
}

// SnapshotRetention 是保留策略、时间旅行范围与即将过期快照清单。
type SnapshotRetention struct {
	Policy     SnapshotRetentionPolicy `json:"policy"`
	TimeTravel TimeTravelRange         `json:"timeTravel"`
	Expiring   []ExpiringSnapshot      `json:"expiring"`
	Note       string                  `json:"note"`
}

// ---------------------------------------------------------------------------
// 文件健康与分区统计
// ---------------------------------------------------------------------------

// FileSizeSample 是加权文件大小采样：(SizeBytes, FileCount) 表示有多少个文件处于该大小。
// 用加权采样而不是逐文件列表，既能让演示数据覆盖数万文件，也保持可计算的真实统计口径。
type FileSizeSample struct {
	SizeBytes int64 `json:"sizeBytes"`
	FileCount int64 `json:"fileCount"`
}

// FileSizeBucket 是文件大小分布的一个分桶。
type FileSizeBucket struct {
	Label      string `json:"label"`
	LowerBytes int64  `json:"lowerBytes"`
	UpperBytes *int64 `json:"upperBytes"`
	FileCount  int64  `json:"fileCount"`
	Bytes      int64  `json:"bytes"`
}

// DeleteFileStats 区分 Position Delete / Equality Delete / 悬空 Delete 文件。
// 悬空 Delete 文件不可被任何 Manifest 引用，属于可清理对象，不计入 Active Bytes。
type DeleteFileStats struct {
	PositionDeleteFileCount int64 `json:"positionDeleteFileCount"`
	PositionDeleteBytes     int64 `json:"positionDeleteBytes"`
	EqualityDeleteFileCount int64 `json:"equalityDeleteFileCount"`
	EqualityDeleteBytes     int64 `json:"equalityDeleteBytes"`
	DanglingDeleteFileCount int64 `json:"danglingDeleteFileCount"`
	DanglingDeleteBytes     int64 `json:"danglingDeleteBytes"`
}

// FileSizeDistribution 是数据文件大小统计（含分位数与小文件比例）。
type FileSizeDistribution struct {
	TotalFiles         int64            `json:"totalFiles"`
	TotalBytes         int64            `json:"totalBytes"`
	AverageBytes       int64            `json:"averageBytes"`
	P50Bytes           int64            `json:"p50Bytes"`
	P95Bytes           int64            `json:"p95Bytes"`
	SmallFileThreshold int64            `json:"smallFileThreshold"`
	SmallFileCount     int64            `json:"smallFileCount"`
	SmallFileRatio     float64          `json:"smallFileRatio"`
	FileSizeBuckets    []FileSizeBucket `json:"fileSizeBuckets"`
	Note               string           `json:"note"`
}

// TableFileStats 是一张表的文件健康。
// ActiveBytes = 数据文件字节 + Position Delete 字节 + Equality Delete 字节；
// ReclaimableBytes = 孤立文件字节 + 悬空 Delete 文件字节；
// MetadataBytes = Manifest 与 metadata.json 等元数据字节（由元数据区块提供）。
type TableFileStats struct {
	DataFileCount               int64            `json:"dataFileCount"`
	DataBytes                   int64            `json:"dataBytes"`
	AverageFileBytes            int64            `json:"averageFileBytes"`
	P50FileBytes                int64            `json:"p50FileBytes"`
	P95FileBytes                int64            `json:"p95FileBytes"`
	SmallFileThresholdBytes     int64            `json:"smallFileThresholdBytes"`
	SmallFileRatioWarnThreshold float64          `json:"smallFileRatioWarnThreshold"`
	SmallFileCount              int64            `json:"smallFileCount"`
	SmallFileRatio              float64          `json:"smallFileRatio"`
	FileSizeBuckets             []FileSizeBucket `json:"fileSizeBuckets"`
	DeleteFiles                 DeleteFileStats  `json:"deleteFiles"`
	OrphanFileCount             int64            `json:"orphanFileCount"`
	OrphanBytes                 int64            `json:"orphanBytes"`
	ActiveBytes                 int64            `json:"activeBytes"`
	ReclaimableBytes            int64            `json:"reclaimableBytes"`
	MetadataBytes               int64            `json:"metadataBytes"`
	Note                        string           `json:"note"`
	Evidence                    EvidenceMeta     `json:"evidence"`
}

// PartitionFileStat 是单个分区的文件分布。
type PartitionFileStat struct {
	Partition   string `json:"partition"`
	FileCount   int    `json:"fileCount"`
	Bytes       int64  `json:"bytes"`
	RecordCount int64  `json:"recordCount"`
	IsHottest   bool   `json:"isHottest"`
}

// SkewThreshold 是分区倾斜判定阈值：最热分区文件占比上限与 P95/P50 比上限。
// 两个条件任一超过即判定倾斜；阈值本身随数据返回，前端不能写死。
type SkewThreshold struct {
	HottestShareMax float64 `json:"hottestShareMax"`
	P95P50RatioMax  float64 `json:"p95P50RatioMax"`
	Source          string  `json:"source"`
}

// Validate 校验倾斜阈值范围。
func (t SkewThreshold) Validate() error {
	if t.HottestShareMax <= 0 || t.HottestShareMax > 1 {
		return errors.New("最热分区占比阈值必须在 (0, 1] 区间")
	}
	if t.P95P50RatioMax < 1 {
		return errors.New("P95/P50 阈值必须 >= 1")
	}
	return nil
}

// PartitionSkew 是分区倾斜度量结果。
type PartitionSkew struct {
	HottestShare float64       `json:"hottestShare"`
	P95P50Ratio  float64       `json:"p95P50Ratio"`
	Threshold    SkewThreshold `json:"threshold"`
	Exceeded     bool          `json:"exceeded"`
	Measure      string        `json:"measure"`
}

// TablePartitionStats 是分区数量、热点分区与倾斜度量。
// PartitionCount 是表的分区总数；Partitions 可以只列出文件数最高的若干分区，
// ListedPartitionCount 与 Note 必须说明这一差异，避免把 top-N 当成全量分布。
type TablePartitionStats struct {
	PartitionCount       int                 `json:"partitionCount"`
	PartitionField       string              `json:"partitionField"`
	ListedPartitionCount int                 `json:"listedPartitionCount"`
	Partitions           []PartitionFileStat `json:"partitions"`
	Hottest              *PartitionFileStat  `json:"hottest"`
	Skew                 PartitionSkew       `json:"skew"`
	Note                 string              `json:"note"`
	Evidence             EvidenceMeta        `json:"evidence"`
}

// ---------------------------------------------------------------------------
// 元数据状态
// ---------------------------------------------------------------------------

// MetadataState 是当前 metadata.json、Manifest 与统计信息的状态。
// StatisticsAgeHours = -1 表示没有采集到统计信息计算时间，不能当作“新鲜”。
type MetadataState struct {
	MetadataFileLocation      string       `json:"metadataFileLocation"`
	ManifestCount             int          `json:"manifestCount"`
	ManifestBytes             int64        `json:"manifestBytes"`
	OldMetadataFileCount      int          `json:"oldMetadataFileCount"`
	StatisticsComputedAt      *time.Time   `json:"statisticsComputedAt"`
	StatisticsAgeHours        int          `json:"statisticsAgeHours"`
	StatisticsStaleAfterHours int          `json:"statisticsStaleAfterHours"`
	StatisticsStale           bool         `json:"statisticsStale"`
	StatisticsColumnCount     int          `json:"statisticsColumnCount"`
	Note                      string       `json:"note"`
	Evidence                  EvidenceMeta `json:"evidence"`
}

// ---------------------------------------------------------------------------
// 维护历史、成本估算与自动维护
// ---------------------------------------------------------------------------

// MaintenanceSkip 是结构化跳过原因；Result=skipped 时必须存在且 Reason 非空。
type MaintenanceSkip struct {
	Code     MaintenanceSkipCode     `json:"code"`
	Category MaintenanceSkipCategory `json:"category"`
	Reason   string                  `json:"reason"`
}

// newMaintenanceSkip 构造跳过原因并自动填充分类；reason 为空时退回标准文案。
func newMaintenanceSkip(code MaintenanceSkipCode, reason string) *MaintenanceSkip {
	text := strings.TrimSpace(reason)
	if text == "" {
		text = code.DefaultText()
	}
	return &MaintenanceSkip{Code: code, Category: code.Category(), Reason: text}
}

// MaintenanceCostEstimate 是维护成本估算。成本域（预算、归集与单位经济性）由步骤 14 承担，
// 这里只提供带口径的估算值，IsEstimate 恒为 true。
type MaintenanceCostEstimate struct {
	Amount     float64 `json:"amount"`
	Currency   string  `json:"currency"`
	Basis      string  `json:"basis"`
	IsEstimate bool    `json:"isEstimate"`
	Owner      string  `json:"owner"`
	Note       string  `json:"note"`
}

// MaintenanceRun 是一次维护执行记录。
type MaintenanceRun struct {
	RunID             string                  `json:"runId"`
	Operation         MaintenanceOperation    `json:"operation"`
	Trigger           MaintenanceTrigger      `json:"trigger"`
	StartedAt         *time.Time              `json:"startedAt"`
	FinishedAt        *time.Time              `json:"finishedAt"`
	DurationMs        int64                   `json:"durationMs"`
	ScannedBytes      int64                   `json:"scannedBytes"`
	ReclaimedBytes    int64                   `json:"reclaimedBytes"`
	AffectedFiles     int                     `json:"affectedFiles"`
	AffectedSnapshots int                     `json:"affectedSnapshots"`
	EstimatedCost     MaintenanceCostEstimate `json:"estimatedCost"`
	Result            MaintenanceResult       `json:"result"`
	Skip              *MaintenanceSkip        `json:"skip,omitempty"`
	Error             string                  `json:"error,omitempty"`
	Note              string                  `json:"note"`
	Evidence          EvidenceMeta            `json:"evidence"`
}

// Validate 校验一条维护记录的自洽性：
//   - 成功必须已结束且不能带跳过原因或错误；
//   - 失败必须写明错误原因；
//   - 跳过必须带合法跳过编码与可读原因；
//   - 所有记录都必须有开始时间与耗时口径。
func (r MaintenanceRun) Validate() error {
	if strings.TrimSpace(r.RunID) == "" {
		return errors.New("维护记录必须带 runId")
	}
	if !r.Operation.Valid() {
		return fmt.Errorf("维护记录 %s 的操作非法：%q", r.RunID, r.Operation)
	}
	if !r.Trigger.Valid() {
		return fmt.Errorf("维护记录 %s 的触发方式非法：%q", r.RunID, r.Trigger)
	}
	if !r.Result.Valid() {
		return fmt.Errorf("维护记录 %s 的结果非法：%q", r.RunID, r.Result)
	}
	if r.StartedAt == nil {
		return fmt.Errorf("维护记录 %s 缺少开始时间", r.RunID)
	}
	if r.DurationMs < 0 || r.ScannedBytes < 0 || r.ReclaimedBytes < 0 || r.AffectedFiles < 0 || r.AffectedSnapshots < 0 {
		return fmt.Errorf("维护记录 %s 的耗时与容量指标不能为负", r.RunID)
	}
	switch r.Result {
	case MaintenanceSucceeded:
		if r.FinishedAt == nil {
			return fmt.Errorf("成功的维护记录 %s 缺少结束时间", r.RunID)
		}
		if r.Skip != nil {
			return fmt.Errorf("成功的维护记录 %s 不能带跳过原因", r.RunID)
		}
		if strings.TrimSpace(r.Error) != "" {
			return fmt.Errorf("成功的维护记录 %s 不能带错误信息", r.RunID)
		}
	case MaintenanceFailed:
		if r.FinishedAt == nil {
			return fmt.Errorf("失败的维护记录 %s 缺少结束时间", r.RunID)
		}
		if strings.TrimSpace(r.Error) == "" {
			return fmt.Errorf("失败的维护记录 %s 必须写明错误原因", r.RunID)
		}
		if r.Skip != nil {
			return fmt.Errorf("失败的维护记录 %s 不能同时声明跳过原因", r.RunID)
		}
	case MaintenanceSkipped:
		if r.Skip == nil {
			return fmt.Errorf("跳过的维护记录 %s 必须写明真实跳过原因", r.RunID)
		}
		if !r.Skip.Code.Valid() {
			return fmt.Errorf("跳过的维护记录 %s 的跳过编码非法：%q", r.RunID, r.Skip.Code)
		}
		if strings.TrimSpace(r.Skip.Reason) == "" {
			return fmt.Errorf("跳过的维护记录 %s 的跳过原因不能为空", r.RunID)
		}
		if r.Skip.Category != r.Skip.Code.Category() {
			return fmt.Errorf("跳过的维护记录 %s 的跳过分类与编码不一致", r.RunID)
		}
	}
	return nil
}

// MaintenanceHistory 是一张表的维护历史摘要。
type MaintenanceHistory struct {
	Runs            []MaintenanceRun `json:"runs"`
	SucceededCount  int              `json:"succeededCount"`
	FailedCount     int              `json:"failedCount"`
	SkippedCount    int              `json:"skippedCount"`
	LastSucceededAt *time.Time       `json:"lastSucceededAt"`
	Note            string           `json:"note"`
}

// AutoMaintenancePolicy 是自动维护的生效策略（已按继承层级合并后的结果）。
type AutoMaintenancePolicy struct {
	OptimizeIntervalHours  int   `json:"optimizeIntervalHours"`
	CompactThresholdBytes  int64 `json:"compactThresholdBytes"`
	SnapshotRetentionDays  int   `json:"snapshotRetentionDays"`
	StatisticsRefreshHours int   `json:"statisticsRefreshHours"`
	VacuumGracePeriodHours int   `json:"vacuumGracePeriodHours"`
}

// AutoMaintenanceSkip 是自动维护中某个操作被跳过的原因。
type AutoMaintenanceSkip struct {
	Operation MaintenanceOperation    `json:"operation"`
	Code      MaintenanceSkipCode     `json:"code"`
	Category  MaintenanceSkipCategory `json:"category"`
	Reason    string                  `json:"reason"`
	Since     *time.Time              `json:"since"`
}

// AutoMaintenance 是自动维护状态：是否启用、继承层级、生效策略、跳过项与下次计划。
type AutoMaintenance struct {
	Enabled           bool                  `json:"enabled"`
	InheritedFrom     AutoMaintenanceScope  `json:"inheritedFrom"`
	ScopeName         string                `json:"scopeName"`
	EffectivePolicy   AutoMaintenancePolicy `json:"effectivePolicy"`
	SkippedOperations []AutoMaintenanceSkip `json:"skippedOperations"`
	NextScheduledAt   *time.Time            `json:"nextScheduledAt"`
	Note              string                `json:"note"`
	Evidence          EvidenceMeta          `json:"evidence"`
}

// Validate 校验自动维护状态：启用时必须有下次计划，跳过项必须带合法编码与分类。
func (a AutoMaintenance) Validate() error {
	if !a.InheritedFrom.Valid() {
		return fmt.Errorf("自动维护继承层级非法：%q", a.InheritedFrom)
	}
	if a.Enabled && a.NextScheduledAt == nil {
		return errors.New("启用自动维护时必须给出下次计划时间")
	}
	if !a.Enabled && a.NextScheduledAt != nil {
		return errors.New("未启用自动维护时不能给出下次计划时间")
	}
	for _, skip := range a.SkippedOperations {
		if !skip.Operation.Valid() {
			return fmt.Errorf("自动维护跳过项的操作非法：%q", skip.Operation)
		}
		if !skip.Code.Valid() {
			return fmt.Errorf("自动维护跳过项的编码非法：%q", skip.Code)
		}
		if strings.TrimSpace(skip.Reason) == "" {
			return errors.New("自动维护跳过项必须写明原因")
		}
		if skip.Category != skip.Code.Category() {
			return fmt.Errorf("自动维护跳过项 %s 的分类与编码不一致", skip.Operation)
		}
	}
	return nil
}

// MaintenanceOperationOption 是「可执行操作清单」的一项：阈值、保留窗口、影响范围与风险。
// Applicable=false 时必须说明原因（例如视图没有物理布局），不能只把按钮置灰。
type MaintenanceOperationOption struct {
	Operation           MaintenanceOperation `json:"operation"`
	Label               string               `json:"label"`
	Description         string               `json:"description"`
	Applicable          bool                 `json:"applicable"`
	ApplicabilityReason string               `json:"applicabilityReason,omitempty"`
	Threshold           string               `json:"threshold"`
	RetentionWindow     string               `json:"retentionWindow"`
	ImpactScope         string               `json:"impactScope"`
	RiskLevel           string               `json:"riskLevel"`
	Risks               []string             `json:"risks"`
}

// ---------------------------------------------------------------------------
// 接口载荷
// ---------------------------------------------------------------------------

// SnapshotDetail 是 GET /api/v1/assets/{id}/snapshots 的单对象载荷。
type SnapshotDetail struct {
	AssetID           string                             `json:"assetId"`
	TableName         string                             `json:"tableName"`
	TableType         AssetTableType                     `json:"tableType"`
	FileFormat        string                             `json:"fileFormat"`
	Compression       string                             `json:"compression"`
	HasPhysicalLayout bool                               `json:"hasPhysicalLayout"`
	CurrentSnapshot   *TableSnapshot                     `json:"currentSnapshot"`
	Snapshots         SnapshotBlock[SnapshotList]        `json:"snapshots"`
	Refs              SnapshotBlock[SnapshotRefs]        `json:"refs"`
	Retention         SnapshotBlock[SnapshotRetention]   `json:"retention"`
	FileHealth        SnapshotBlock[TableFileStats]      `json:"fileHealth"`
	Partitions        SnapshotBlock[TablePartitionStats] `json:"partitions"`
	Metadata          SnapshotBlock[MetadataState]       `json:"metadata"`
	Note              string                             `json:"note"`
	Evidence          EvidenceMeta                       `json:"evidence"`
}

// MaintenanceDetail 是 GET /api/v1/assets/{id}/maintenance 的单对象载荷。
type MaintenanceDetail struct {
	AssetID           string                            `json:"assetId"`
	TableName         string                            `json:"tableName"`
	TableType         AssetTableType                    `json:"tableType"`
	HasPhysicalLayout bool                              `json:"hasPhysicalLayout"`
	History           SnapshotBlock[MaintenanceHistory] `json:"history"`
	AutoMaintenance   SnapshotBlock[AutoMaintenance]    `json:"autoMaintenance"`
	Operations        []MaintenanceOperationOption      `json:"operations"`
	Note              string                            `json:"note"`
	Evidence          EvidenceMeta                      `json:"evidence"`
}

// MaintenanceRequestInput 是 POST /api/v1/assets/{id}/maintenance/requests 的请求体。
// 不包含 executed/state/requiresApproval：这些字段由服务端固定，
// 客户端即使提交也会因为未知字段被拒绝（decodeJSON 使用 DisallowUnknownFields）。
type MaintenanceRequestInput struct {
	Operation MaintenanceOperation `json:"operation"`
	Reason    string               `json:"reason"`
	DryRun    bool                 `json:"dryRun"`
}

// MaintenanceImpact 是申请登记时记录的影响范围（估算值必须说明口径）。
type MaintenanceImpact struct {
	AffectedSnapshotCount    int          `json:"affectedSnapshotCount"`
	AffectedSnapshots        []string     `json:"affectedSnapshots"`
	AffectedFileCount        int          `json:"affectedFileCount"`
	AffectedOrphanFileCount  int          `json:"affectedOrphanFileCount"`
	AffectedManifestCount    int          `json:"affectedManifestCount"`
	RetentionWindow          string       `json:"retentionWindow"`
	EstimatedReclaimedBytes  int64        `json:"estimatedReclaimedBytes"`
	EstimatedScannedBytes    int64        `json:"estimatedScannedBytes"`
	TimeTravelEarliestBefore *time.Time   `json:"timeTravelEarliestBefore"`
	TimeTravelEarliestAfter  *time.Time   `json:"timeTravelEarliestAfter"`
	Note                     string       `json:"note"`
	Evidence                 EvidenceMeta `json:"evidence"`
}

// MaintenanceApproval 是审批路径。执行者与审批状态必须随申请返回（路线图 12.3）。
type MaintenanceApproval struct {
	Required    bool     `json:"required"`
	State       string   `json:"state"`
	Approvers   []string `json:"approvers"`
	RequestedBy string   `json:"requestedBy"`
	Executor    string   `json:"executor"`
	Note        string   `json:"note"`
}

// MaintenanceRequest 是被登记下来的待审批维护申请。
// 本步骤只会返回 executed=false、state=pending、requiresApproval=true 的记录。
type MaintenanceRequest struct {
	RequestID        string                  `json:"requestId"`
	AssetID          string                  `json:"assetId"`
	Operation        MaintenanceOperation    `json:"operation"`
	Reason           string                  `json:"reason"`
	RequestedAt      time.Time               `json:"requestedAt"`
	DryRun           bool                    `json:"dryRun"`
	RequiresApproval bool                    `json:"requiresApproval"`
	Executed         bool                    `json:"executed"`
	State            MaintenanceRequestState `json:"state"`
	Impact           MaintenanceImpact       `json:"impact"`
	Approval         MaintenanceApproval     `json:"approval"`
	Risks            []string                `json:"risks"`
	Note             string                  `json:"note"`
	Evidence         EvidenceMeta            `json:"evidence"`
}

const maintenanceRequestPendingNote = "当前未连接维护执行器：本次仅登记待审批申请（state=pending、executed=false），未执行任何 optimize / compact / vacuum / expire / rewrite-manifests / analyze 动作。"

// ---------------------------------------------------------------------------
// 错误与参数解析
// ---------------------------------------------------------------------------

var (
	// ErrSnapshotAssetUnknown 表示资产不在当前目录中（handler 映射为 404 + not-connected）。
	ErrSnapshotAssetUnknown = errors.New("资产不在当前快照演示目录中")
	// ErrSnapshotQueryInvalid 表示快照查询参数非法（handler 映射为 400）。
	ErrSnapshotQueryInvalid = errors.New("快照查询参数无效")
	// ErrMaintenanceRequestInvalid 表示维护申请参数非法或当前表不支持该操作（handler 映射为 400）。
	ErrMaintenanceRequestInvalid = errors.New("维护申请参数无效")
)

const (
	// DefaultSnapshotsLimit 是未显式传 limit 时的默认快照返回条数。
	DefaultSnapshotsLimit = 10
	// MinSnapshotsLimit / MaxSnapshotsLimit 是 API 允许的 limit 范围。
	MinSnapshotsLimit = 1
	MaxSnapshotsLimit = 50
)

// ParseSnapshotsLimit 解析快照列表 limit；空值取默认值，越界或非整数必须返回可读原因。
func ParseSnapshotsLimit(raw string) (int, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return DefaultSnapshotsLimit, nil
	}
	limit, err := strconv.Atoi(value)
	if err != nil || limit < MinSnapshotsLimit || limit > MaxSnapshotsLimit {
		return 0, fmt.Errorf("limit 必须是 %d 到 %d 之间的整数，收到 %q：%w", MinSnapshotsLimit, MaxSnapshotsLimit, raw, ErrSnapshotQueryInvalid)
	}
	return limit, nil
}

// ---------------------------------------------------------------------------
// 统计计算：分位数、文件大小分布、小文件比例与分区倾斜
// ---------------------------------------------------------------------------

// nearestRankPercentile 用最近秩法计算分位数：rank = ceil(q * n)，取升序第 rank 个值。
// 空切片返回 0；q 会夹到 (0, 1] 区间。
func nearestRankPercentile(sortedValues []int64, percentile float64) int64 {
	if len(sortedValues) == 0 {
		return 0
	}
	q := percentile
	if q <= 0 {
		return sortedValues[0]
	}
	if q > 1 {
		return sortedValues[len(sortedValues)-1]
	}
	rank := int(math.Ceil(q * float64(len(sortedValues))))
	if rank < 1 {
		rank = 1
	}
	if rank > len(sortedValues) {
		rank = len(sortedValues)
	}
	return sortedValues[rank-1]
}

// weightedNearestRank 在加权采样上计算分位数：按文件累计数量找到最近秩对应的文件大小。
func weightedNearestRank(sortedSamples []FileSizeSample, totalFiles int64, percentile float64) int64 {
	if len(sortedSamples) == 0 || totalFiles <= 0 {
		return 0
	}
	q := percentile
	if q <= 0 {
		return sortedSamples[0].SizeBytes
	}
	if q > 1 {
		return sortedSamples[len(sortedSamples)-1].SizeBytes
	}
	rank := int64(math.Ceil(q * float64(totalFiles)))
	if rank < 1 {
		rank = 1
	}
	var cumulative int64
	for _, sample := range sortedSamples {
		cumulative += sample.FileCount
		if cumulative >= rank {
			return sample.SizeBytes
		}
	}
	return sortedSamples[len(sortedSamples)-1].SizeBytes
}

type fileSizeBucketRange struct {
	lower int64
	upper int64 // 0 表示无上界
	label string
}

var fileSizeBucketRanges = []fileSizeBucketRange{
	{lower: 0, upper: 1 << 20, label: "< 1 MiB"},
	{lower: 1 << 20, upper: 16 << 20, label: "1–16 MiB"},
	{lower: 16 << 20, upper: 64 << 20, label: "16–64 MiB"},
	{lower: 64 << 20, upper: 256 << 20, label: "64–256 MiB"},
	{lower: 256 << 20, upper: 0, label: "≥ 256 MiB"},
}

// computeFileSizeDistribution 根据加权采样计算数据文件大小分布。
// 负大小与非正数量会被忽略；小文件阈值 <= 0 时视为未配置，不计算小文件比例。
func computeFileSizeDistribution(samples []FileSizeSample, smallFileThreshold int64) FileSizeDistribution {
	cleaned := make([]FileSizeSample, 0, len(samples))
	for _, sample := range samples {
		if sample.SizeBytes < 0 || sample.FileCount <= 0 {
			continue
		}
		cleaned = append(cleaned, sample)
	}
	sort.SliceStable(cleaned, func(i, j int) bool { return cleaned[i].SizeBytes < cleaned[j].SizeBytes })
	distribution := FileSizeDistribution{
		SmallFileThreshold: smallFileThreshold,
		FileSizeBuckets:    make([]FileSizeBucket, 0, len(fileSizeBucketRanges)),
	}
	for _, bucket := range fileSizeBucketRanges {
		upper := bucket.upper
		var upperPtr *int64
		if upper > 0 {
			value := upper
			upperPtr = &value
		}
		distribution.FileSizeBuckets = append(distribution.FileSizeBuckets, FileSizeBucket{
			Label:      bucket.label,
			LowerBytes: bucket.lower,
			UpperBytes: upperPtr,
		})
	}
	if len(cleaned) == 0 {
		return distribution
	}
	var totalFiles, totalBytes int64
	for _, sample := range cleaned {
		totalFiles += sample.FileCount
		totalBytes += sample.SizeBytes * sample.FileCount
	}
	distribution.TotalFiles = totalFiles
	distribution.TotalBytes = totalBytes
	distribution.AverageBytes = int64(math.Round(float64(totalBytes) / float64(totalFiles)))
	distribution.P50Bytes = weightedNearestRank(cleaned, totalFiles, 0.50)
	distribution.P95Bytes = weightedNearestRank(cleaned, totalFiles, 0.95)
	if smallFileThreshold > 0 {
		var smallCount int64
		for _, sample := range cleaned {
			if sample.SizeBytes < smallFileThreshold {
				smallCount += sample.FileCount
			}
		}
		distribution.SmallFileCount = smallCount
		distribution.SmallFileRatio = float64(smallCount) / float64(totalFiles)
	}
	for _, sample := range cleaned {
		index := len(fileSizeBucketRanges) - 1
		for candidate, bucket := range fileSizeBucketRanges {
			if bucket.upper == 0 || sample.SizeBytes < bucket.upper {
				index = candidate
				break
			}
		}
		distribution.FileSizeBuckets[index].FileCount += sample.FileCount
		distribution.FileSizeBuckets[index].Bytes += sample.SizeBytes * sample.FileCount
	}
	return distribution
}

func nonNegative(value int64) int64 {
	if value < 0 {
		return 0
	}
	return value
}

// computeTableFileStats 汇总数据文件、Delete 文件、孤立文件与可清理字节。
func computeTableFileStats(dataSamples []FileSizeSample, smallFileThreshold int64, smallFileRatioWarnThreshold float64, deleteFiles DeleteFileStats, orphanFileCount, orphanBytes, metadataBytes int64) TableFileStats {
	distribution := computeFileSizeDistribution(dataSamples, smallFileThreshold)
	positionCount := nonNegative(deleteFiles.PositionDeleteFileCount)
	positionBytes := nonNegative(deleteFiles.PositionDeleteBytes)
	equalityCount := nonNegative(deleteFiles.EqualityDeleteFileCount)
	equalityBytes := nonNegative(deleteFiles.EqualityDeleteBytes)
	danglingCount := nonNegative(deleteFiles.DanglingDeleteFileCount)
	danglingBytes := nonNegative(deleteFiles.DanglingDeleteBytes)
	orphanCount := nonNegative(orphanFileCount)
	orphanBytes = nonNegative(orphanBytes)
	return TableFileStats{
		DataFileCount:               distribution.TotalFiles,
		DataBytes:                   distribution.TotalBytes,
		AverageFileBytes:            distribution.AverageBytes,
		P50FileBytes:                distribution.P50Bytes,
		P95FileBytes:                distribution.P95Bytes,
		SmallFileThresholdBytes:     smallFileThreshold,
		SmallFileRatioWarnThreshold: smallFileRatioWarnThreshold,
		SmallFileCount:              distribution.SmallFileCount,
		SmallFileRatio:              distribution.SmallFileRatio,
		FileSizeBuckets:             distribution.FileSizeBuckets,
		DeleteFiles: DeleteFileStats{
			PositionDeleteFileCount: positionCount,
			PositionDeleteBytes:     positionBytes,
			EqualityDeleteFileCount: equalityCount,
			EqualityDeleteBytes:     equalityBytes,
			DanglingDeleteFileCount: danglingCount,
			DanglingDeleteBytes:     danglingBytes,
		},
		OrphanFileCount:  orphanCount,
		OrphanBytes:      orphanBytes,
		ActiveBytes:      distribution.TotalBytes + positionBytes + equalityBytes,
		ReclaimableBytes: orphanBytes + danglingBytes,
		MetadataBytes:    nonNegative(metadataBytes),
		Note:             "数据文件与 Delete 文件分开统计；Active Bytes 只含仍被 Manifest 引用的文件，孤立文件与悬空 Delete 计入可清理字节。",
	}
}

// computePartitionStats 计算最热分区、最热占比与 P95/P50 比，并按阈值判定倾斜。
// Partitions 会按文件数降序重排并标记 IsHottest；PartitionCount 小于列出数量时以列出数量为准。
func computePartitionStats(partitionField string, totalPartitionCount int, partitions []PartitionFileStat, threshold SkewThreshold) TablePartitionStats {
	listed := append([]PartitionFileStat(nil), partitions...)
	sort.SliceStable(listed, func(i, j int) bool {
		if listed[i].FileCount != listed[j].FileCount {
			return listed[i].FileCount > listed[j].FileCount
		}
		if listed[i].Bytes != listed[j].Bytes {
			return listed[i].Bytes > listed[j].Bytes
		}
		return listed[i].Partition < listed[j].Partition
	})
	if totalPartitionCount < len(listed) {
		totalPartitionCount = len(listed)
	}
	stats := TablePartitionStats{
		PartitionCount:       totalPartitionCount,
		PartitionField:       partitionField,
		ListedPartitionCount: len(listed),
		Partitions:           listed,
		Skew:                 PartitionSkew{Threshold: threshold},
	}
	if len(listed) == 0 {
		stats.Skew.Measure = "没有可用的分区文件分布，无法计算倾斜"
		return stats
	}
	hottest := listed[0]
	hottest.IsHottest = true
	stats.Partitions[0] = hottest
	stats.Hottest = &hottest
	var totalFiles int64
	counts := make([]int64, 0, len(listed))
	for _, partition := range listed {
		totalFiles += int64(partition.FileCount)
		counts = append(counts, int64(partition.FileCount))
	}
	sort.Slice(counts, func(i, j int) bool { return counts[i] < counts[j] })
	p50 := nearestRankPercentile(counts, 0.50)
	p95 := nearestRankPercentile(counts, 0.95)
	var hottestShare float64
	if totalFiles > 0 {
		hottestShare = float64(hottest.FileCount) / float64(totalFiles)
	}
	var ratio float64
	if p50 > 0 {
		ratio = float64(p95) / float64(p50)
	}
	stats.Skew.HottestShare = hottestShare
	stats.Skew.P95P50Ratio = ratio
	stats.Skew.Exceeded = hottestShare > threshold.HottestShareMax || (p50 > 0 && ratio > threshold.P95P50RatioMax)
	if p50 > 0 {
		stats.Skew.Measure = fmt.Sprintf("最热分区文件占比 %.1f%%（阈值 %.1f%%）；分区文件数 P95/P50 = %.2f（阈值 %.2f）",
			hottestShare*100, threshold.HottestShareMax*100, ratio, threshold.P95P50RatioMax)
	} else {
		stats.Skew.Measure = fmt.Sprintf("最热分区文件占比 %.1f%%（阈值 %.1f%%）；分区文件数 P50=0，P95/P50 不可计算",
			hottestShare*100, threshold.HottestShareMax*100)
	}
	if totalPartitionCount > len(listed) {
		stats.Note = fmt.Sprintf("共 %d 个分区，仅列出文件数最高的 %d 个；倾斜度量基于列出的分区分布。", totalPartitionCount, len(listed))
	} else {
		stats.Note = "分区文件分布来自演示采样，倾斜度量基于全部列出的分区。"
	}
	return stats
}

// ---------------------------------------------------------------------------
// 保留与时间旅行推导
// ---------------------------------------------------------------------------

// sortSnapshotsNewestFirst 按提交时间倒序返回快照副本；同一时刻按 snapshotId 倒序稳定排序。
func sortSnapshotsNewestFirst(snapshots []TableSnapshot) []TableSnapshot {
	out := append([]TableSnapshot(nil), snapshots...)
	sort.SliceStable(out, func(i, j int) bool {
		left, right := out[i], out[j]
		if left.CommittedAt == nil && right.CommittedAt == nil {
			return left.SnapshotID > right.SnapshotID
		}
		if left.CommittedAt == nil {
			return false
		}
		if right.CommittedAt == nil {
			return true
		}
		if left.CommittedAt.Equal(*right.CommittedAt) {
			return left.SnapshotID > right.SnapshotID
		}
		return left.CommittedAt.After(*right.CommittedAt)
	})
	return out
}

// retentionKeepFlags 计算每个快照是否仍落在保留窗口内。
// 至少保留 MinSnapshotsToKeep 个最新快照；其余快照必须同时满足数量上限与保留天数。
// 缺少提交时间的快照无法证明已过期，因此保留但在备注中说明。
func retentionKeepFlags(newestFirst []TableSnapshot, policy SnapshotRetentionPolicy, now time.Time) []bool {
	flags := make([]bool, len(newestFirst))
	maxAge := time.Duration(policy.MaxSnapshotAgeDays) * 24 * time.Hour
	for index, snapshot := range newestFirst {
		mustKeep := index < policy.MinSnapshotsToKeep
		withinCount := policy.MaxSnapshotCount <= 0 || index < policy.MaxSnapshotCount
		withinAge := true
		if policy.MaxSnapshotAgeDays > 0 && snapshot.CommittedAt != nil {
			withinAge = now.Sub(*snapshot.CommittedAt) <= maxAge
		}
		flags[index] = mustKeep || (withinCount && withinAge)
	}
	return flags
}

// deriveTimeTravelRange 由保留后的快照集合推导最早 / 最晚可查询时间与快照。
func deriveTimeTravelRange(newestFirst []TableSnapshot, keep []bool, excluded int, policy SnapshotRetentionPolicy) TimeTravelRange {
	running := TimeTravelRange{
		RetainedSnapshotCount: len(newestFirst) - excluded,
		ExcludedSnapshotCount: excluded,
		Basis: fmt.Sprintf("由 %d 个快照与保留策略（最近 %d 个 / %d 天 / 至少保留 %d 个）推导",
			len(newestFirst), policy.MaxSnapshotCount, policy.MaxSnapshotAgeDays, policy.MinSnapshotsToKeep),
	}
	if len(newestFirst) == 0 || running.RetainedSnapshotCount <= 0 {
		running.Note = "没有落在保留窗口内的快照，无法进行时间旅行查询。"
		return running
	}
	for index := 0; index < len(newestFirst); index++ {
		if keep[index] {
			running.LatestAt = newestFirst[index].CommittedAt
			running.LatestSnapshotID = newestFirst[index].SnapshotID
			break
		}
	}
	for index := len(newestFirst) - 1; index >= 0; index-- {
		if keep[index] {
			running.EarliestAt = newestFirst[index].CommittedAt
			running.EarliestSnapshotID = newestFirst[index].SnapshotID
			break
		}
	}
	if running.EarliestAt == nil || running.LatestAt == nil {
		running.Note = "部分快照缺少提交时间，时间旅行范围只能给出快照 ID。"
	} else {
		running.Note = "最早可查询时间由仍保留的最旧快照决定；执行 expire-snapshots 后会向后推进，不能当作固定窗口。"
	}
	return running
}

// expiringSnapshots 找出即将超出保留天数的快照（warningDays 内），
// 并在没有天数限制时给出“下一次提交后会被数量上限挤出”的边界快照。
func expiringSnapshots(newestFirst []TableSnapshot, keep []bool, policy SnapshotRetentionPolicy, now time.Time) []ExpiringSnapshot {
	expiring := make([]ExpiringSnapshot, 0)
	if policy.MaxSnapshotAgeDays > 0 {
		maxAge := time.Duration(policy.MaxSnapshotAgeDays) * 24 * time.Hour
		for index, snapshot := range newestFirst {
			if !keep[index] || snapshot.CommittedAt == nil {
				continue
			}
			expiresAt := snapshot.CommittedAt.Add(maxAge)
			remaining := expiresAt.Sub(now)
			days := int(math.Ceil(remaining.Hours() / 24))
			if days > policy.ExpiryWarningDays {
				continue
			}
			reason := fmt.Sprintf("还有 %d 天超出保留天数（%d 天）", days, policy.MaxSnapshotAgeDays)
			if days <= 0 {
				reason = fmt.Sprintf("已超出保留天数（%d 天），仅因最少保留快照继续可查询", policy.MaxSnapshotAgeDays)
			}
			value := expiresAt
			daysCopy := days
			expiring = append(expiring, ExpiringSnapshot{
				SnapshotID:      snapshot.SnapshotID,
				CommittedAt:     snapshot.CommittedAt,
				ExpiresAt:       &value,
				DaysUntilExpiry: &daysCopy,
				Trigger:         "retention-age",
				Reason:          reason,
			})
		}
	}
	if policy.MaxSnapshotCount > 0 {
		boundary := policy.MaxSnapshotCount - 1
		if boundary >= 0 && boundary < len(newestFirst) && keep[boundary] {
			already := false
			for _, item := range expiring {
				if item.SnapshotID == newestFirst[boundary].SnapshotID {
					already = true
					break
				}
			}
			if !already {
				expiring = append(expiring, ExpiringSnapshot{
					SnapshotID:  newestFirst[boundary].SnapshotID,
					CommittedAt: newestFirst[boundary].CommittedAt,
					Trigger:     "retention-count",
					Reason:      "下一次提交后将被保留数量上限挤出，时间旅行最早范围会推进",
				})
			}
		}
	}
	sort.SliceStable(expiring, func(i, j int) bool {
		left, right := expiring[i], expiring[j]
		if left.DaysUntilExpiry == nil && right.DaysUntilExpiry == nil {
			return left.SnapshotID > right.SnapshotID
		}
		if left.DaysUntilExpiry == nil {
			return false
		}
		if right.DaysUntilExpiry == nil {
			return true
		}
		if *left.DaysUntilExpiry != *right.DaysUntilExpiry {
			return *left.DaysUntilExpiry < *right.DaysUntilExpiry
		}
		return left.SnapshotID > right.SnapshotID
	})
	return expiring
}

// deriveSnapshotRetention 是保留策略、时间旅行范围与即将过期清单的统一推导入口。
func deriveSnapshotRetention(snapshots []TableSnapshot, policy SnapshotRetentionPolicy, now time.Time) SnapshotRetention {
	newestFirst := sortSnapshotsNewestFirst(snapshots)
	keep := retentionKeepFlags(newestFirst, policy, now)
	excluded := 0
	for _, kept := range keep {
		if !kept {
			excluded++
		}
	}
	return SnapshotRetention{
		Policy:     policy,
		TimeTravel: deriveTimeTravelRange(newestFirst, keep, excluded, policy),
		Expiring:   expiringSnapshots(newestFirst, keep, policy, now),
		Note:       "时间旅行范围不是固定窗口：它由快照提交时间、保留天数、保留数量与最少保留数共同推导。",
	}
}

// deriveSnapshotActivity 把快照提交聚合为固定数量的时间窗口；用于解释快照活跃度。
// 少于 2 个快照时仍返回固定桶数（全部集中在第一个桶），便于前端稳定绘制时间条。
func deriveSnapshotActivity(snapshots []TableSnapshot, bucketCount int) []SnapshotActivityPoint {
	if bucketCount <= 0 {
		bucketCount = 8
	}
	committed := make([]TableSnapshot, 0, len(snapshots))
	for _, snapshot := range snapshots {
		if snapshot.CommittedAt != nil {
			committed = append(committed, snapshot)
		}
	}
	if len(committed) == 0 {
		return []SnapshotActivityPoint{}
	}
	sort.SliceStable(committed, func(i, j int) bool {
		return committed[i].CommittedAt.Before(*committed[j].CommittedAt)
	})
	start := *committed[0].CommittedAt
	end := *committed[len(committed)-1].CommittedAt
	span := end.Sub(start)
	if span <= 0 {
		span = time.Second
	}
	width := span / time.Duration(bucketCount)
	if width <= 0 {
		width = time.Second
	}
	points := make([]SnapshotActivityPoint, bucketCount)
	for index := 0; index < bucketCount; index++ {
		startAt := start.Add(time.Duration(index) * width)
		endAt := startAt.Add(width)
		points[index] = SnapshotActivityPoint{Index: index, StartAt: &startAt, EndAt: &endAt}
	}
	for _, snapshot := range committed {
		offset := snapshot.CommittedAt.Sub(start)
		index := int(offset / width)
		if index < 0 {
			index = 0
		}
		if index >= bucketCount {
			index = bucketCount - 1
		}
		points[index].CommitCount++
		points[index].AddedRecords += snapshot.Summary.AddedRecords
		points[index].DeletedRecords += snapshot.Summary.DeletedRecords
		points[index].AddedBytes += snapshot.Summary.AddedBytes
	}
	return points
}

// computeMetadataState 计算统计信息年龄与是否过期；缺观测时间时 AgeHours=-1，不冒充新鲜。
func computeMetadataState(state MetadataState, now time.Time) MetadataState {
	out := state
	if out.StatisticsComputedAt == nil {
		out.StatisticsAgeHours = -1
		out.StatisticsStale = false
		return out
	}
	age := now.Sub(*out.StatisticsComputedAt)
	if age < 0 {
		age = 0
	}
	out.StatisticsAgeHours = int(age.Hours())
	out.StatisticsStale = out.StatisticsStaleAfterHours > 0 && age > time.Duration(out.StatisticsStaleAfterHours)*time.Hour
	return out
}

// ---------------------------------------------------------------------------
// 维护状态派生：与步骤 02 的 Asset.maintenanceStatus 保持一致
// ---------------------------------------------------------------------------

const (
	// MaintenanceStatusOptimized 表示没有待处理的小文件或统计信息问题。
	MaintenanceStatusOptimized = "OPTIMIZED"
	// MaintenanceStatusCompactionPending 表示小文件比例超过阈值，需要压缩。
	MaintenanceStatusCompactionPending = "COMPACTION_PENDING"
	// MaintenanceStatusOptimizeQueued 表示优化已进入队列但尚未执行。
	MaintenanceStatusOptimizeQueued = "OPTIMIZE_QUEUED"
	// MaintenanceStatusStatsStale 表示统计信息已过期。
	MaintenanceStatusStatsStale = "STATS_STALE"
	// MaintenanceStatusManualReview 表示没有物理布局或需要人工确认。
	MaintenanceStatusManualReview = "MANUAL_REVIEW"
)

// deriveMaintenanceStatus 从快照与维护证据推导资产维护状态，
// 用于断言步骤 02 的静态标签已经被真实维护历史替换。
func deriveMaintenanceStatus(snapshot SnapshotDetail, maintenance MaintenanceDetail) string {
	if !snapshot.HasPhysicalLayout {
		return MaintenanceStatusManualReview
	}
	if snapshot.Metadata.Available() && snapshot.Metadata.Value.StatisticsStale {
		return MaintenanceStatusStatsStale
	}
	if snapshot.FileHealth.Available() {
		files := snapshot.FileHealth.Value
		threshold := files.SmallFileRatioWarnThreshold
		if threshold > 0 && files.SmallFileRatio > threshold {
			return MaintenanceStatusCompactionPending
		}
	}
	if maintenance.AutoMaintenance.Available() {
		for _, skip := range maintenance.AutoMaintenance.Value.SkippedOperations {
			if skip.Operation == MaintenanceOptimize {
				return MaintenanceStatusOptimizeQueued
			}
		}
	}
	return MaintenanceStatusOptimized
}

// ---------------------------------------------------------------------------
// State 上的快照与维护接口
// ---------------------------------------------------------------------------

// tableSnapshotDomain 是一张表的快照 + 维护演示聚合（启动时构造一次，读取时深拷贝）。
type tableSnapshotDomain struct {
	Snapshot    SnapshotDetail
	Maintenance MaintenanceDetail
}

// AssetSnapshots 返回资产的快照明细；limit 只截断列表，不影响保留与时间旅行推导。
func (s *State) AssetSnapshots(assetID string, limit int) (SnapshotDetail, error) {
	assetID = strings.TrimSpace(assetID)
	if limit < MinSnapshotsLimit || limit > MaxSnapshotsLimit {
		return SnapshotDetail{}, fmt.Errorf("limit 必须是 %d 到 %d 之间的整数，收到 %d：%w", MinSnapshotsLimit, MaxSnapshotsLimit, limit, ErrSnapshotQueryInvalid)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	domain, ok := s.tableSnapshots[assetID]
	if !ok {
		return SnapshotDetail{}, fmt.Errorf("资产 %q：%w", assetID, ErrSnapshotAssetUnknown)
	}
	detail := cloneSnapshotDetail(domain.Snapshot)
	stampSnapshotLimit(&detail, limit)
	return detail, nil
}

// AssetMaintenance 返回资产的维护历史、自动维护状态与可执行操作清单。
func (s *State) AssetMaintenance(assetID string) (MaintenanceDetail, error) {
	assetID = strings.TrimSpace(assetID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	domain, ok := s.tableSnapshots[assetID]
	if !ok {
		return MaintenanceDetail{}, fmt.Errorf("资产 %q：%w", assetID, ErrSnapshotAssetUnknown)
	}
	return cloneMaintenanceDetail(domain.Maintenance), nil
}

// MaintenanceRequests 返回已登记的维护申请副本，供测试与后续审批页使用。
func (s *State) MaintenanceRequests() []MaintenanceRequest {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]MaintenanceRequest, len(s.maintenanceRequests))
	copy(out, s.maintenanceRequests)
	return out
}

// CreateMaintenanceRequest 登记一条待审批的维护申请。
// 安全边界：它不会调用任何维护执行器、不会删除或重写文件、不会过期快照，
// 也不会把 executed 置为 true；返回记录恒为 executed=false、state=pending。
func (s *State) CreateMaintenanceRequest(assetID string, input MaintenanceRequestInput) (MaintenanceRequest, error) {
	assetID = strings.TrimSpace(assetID)
	operation := MaintenanceOperation(strings.TrimSpace(string(input.Operation)))
	if !operation.Valid() {
		return MaintenanceRequest{}, fmt.Errorf("operation 必须是 %s 之一，收到 %q：%w", joinMaintenanceOperations(), string(input.Operation), ErrMaintenanceRequestInvalid)
	}
	reason := strings.TrimSpace(input.Reason)
	if len([]rune(reason)) > 500 {
		return MaintenanceRequest{}, fmt.Errorf("维护原因不能超过 500 个字符：%w", ErrMaintenanceRequestInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	domain, ok := s.tableSnapshots[assetID]
	if !ok {
		return MaintenanceRequest{}, fmt.Errorf("资产 %q：%w", assetID, ErrSnapshotAssetUnknown)
	}
	if !domain.Snapshot.HasPhysicalLayout {
		return MaintenanceRequest{}, fmt.Errorf("资产 %q 是视图或没有物理布局，不能登记表维护申请：%w", assetID, ErrMaintenanceRequestInvalid)
	}
	impact, err := buildMaintenanceImpact(domain.Snapshot, operation)
	if err != nil {
		return MaintenanceRequest{}, err
	}
	now := time.Now()
	s.maintenanceRequestSeq++
	request := MaintenanceRequest{
		RequestID:        fmt.Sprintf("maintreq-%s-%d", assetID, s.maintenanceRequestSeq),
		AssetID:          assetID,
		Operation:        operation,
		Reason:           reason,
		RequestedAt:      now.UTC(),
		DryRun:           input.DryRun,
		RequiresApproval: true,
		Executed:         false,
		State:            MaintenanceRequestStatePending,
		Impact:           impact,
		Approval: MaintenanceApproval{
			Required:    true,
			State:       "pending",
			Approvers:   []string{"数据域负责人", "数据平台值班"},
			RequestedBy: "演示操作员（未接入身份系统）",
			Executor:    "未连接维护执行器（本步骤只登记申请）",
			Note:        "审批通过后仍需在具备维护执行器与对象存储权限的环境中人工执行；本次不会执行任何动作。",
		},
		Risks:    buildMaintenanceRisks(domain.Snapshot, operation),
		Note:     maintenanceRequestPendingNote,
		Evidence: demoSnapshotEvidence(fmt.Sprintf("维护申请登记 · %s · %s", assetID, operation)),
	}
	s.maintenanceRequests = append(s.maintenanceRequests, request)
	return request, nil
}

// stampSnapshotLimit 截断快照列表并写入 limit / returnedCount。
func stampSnapshotLimit(detail *SnapshotDetail, limit int) {
	if !detail.Snapshots.Available() {
		return
	}
	list := detail.Snapshots.Value
	list.Limit = limit
	if limit < len(list.Snapshots) {
		list.Snapshots = list.Snapshots[:limit]
	}
	list.ReturnedCount = len(list.Snapshots)
	detail.Snapshots.Value = list
}

// ---------------------------------------------------------------------------
// 维护申请影响与风险
// ---------------------------------------------------------------------------

// buildMaintenanceImpact 根据当前快照与文件状态计算申请影响范围。
// 所有容量都是估算值（isEstimate=true），估算口径写进 Note，成本域留给步骤 14。
func buildMaintenanceImpact(detail SnapshotDetail, operation MaintenanceOperation) (MaintenanceImpact, error) {
	impact := MaintenanceImpact{
		AffectedSnapshots: []string{},
		Evidence:          demoSnapshotEvidence(fmt.Sprintf("维护申请影响 · %s", operation)),
	}
	if !detail.HasPhysicalLayout {
		return MaintenanceImpact{}, fmt.Errorf("资产没有物理布局，无法计算维护影响：%w", ErrMaintenanceRequestInvalid)
	}
	if !detail.FileHealth.Available() || !detail.Metadata.Available() || !detail.Retention.Available() || !detail.Snapshots.Available() {
		return MaintenanceImpact{}, fmt.Errorf("快照 / 文件 / 保留信息未采集完整，无法计算维护影响：%w", ErrMaintenanceRequestInvalid)
	}
	files := detail.FileHealth.Value
	metadata := detail.Metadata.Value
	retention := detail.Retention.Value
	impact.RetentionWindow = describeRetentionWindow(retention.Policy)
	impact.TimeTravelEarliestBefore = retention.TimeTravel.EarliestAt
	impact.TimeTravelEarliestAfter = retention.TimeTravel.EarliestAt
	switch operation {
	case MaintenanceOptimize, MaintenanceCompact:
		impact.AffectedFileCount = int(files.SmallFileCount)
		impact.EstimatedScannedBytes = int64(impact.AffectedFileCount) * files.AverageFileBytes
		impact.Note = "按小文件数量 × 平均文件大小估算扫描量；压缩只重写文件，不直接释放空间，也不修改保留窗口。"
		if operation == MaintenanceCompact && files.SmallFileCount == 0 {
			impact.Note = "当前没有低于阈值的小文件；申请仍会登记，但执行时可能被跳过。"
		}
	case MaintenanceVacuum:
		impact.AffectedOrphanFileCount = int(files.OrphanFileCount)
		impact.AffectedFileCount = int(files.OrphanFileCount + files.DeleteFiles.DanglingDeleteFileCount)
		impact.EstimatedReclaimedBytes = files.ReclaimableBytes
		impact.Note = "按孤立文件字节 + 悬空 Delete 文件字节估算可清理空间；删除不可恢复，必须确认没有正在写入的作业引用这些文件。"
	case MaintenanceExpireSnapshots:
		for _, snapshot := range detail.Snapshots.Value.Snapshots {
			if retention.TimeTravel.EarliestAt != nil && snapshot.CommittedAt != nil && snapshot.CommittedAt.Before(*retention.TimeTravel.EarliestAt) {
				impact.AffectedSnapshots = append(impact.AffectedSnapshots, snapshot.SnapshotID)
				impact.EstimatedScannedBytes += snapshot.ManifestBytes
				impact.EstimatedReclaimedBytes += snapshot.Summary.AddedBytes
			}
		}
		impact.AffectedSnapshotCount = len(impact.AffectedSnapshots)
		impact.Note = "可释放字节按超出保留窗口快照的新增字节合计估算，未扣除与其他快照共享的文件；这些快照已经不在时间旅行范围内，因此本申请不会立即缩短可查询窗口；保留窗口继续推进的风险见『即将过期快照』。"
	case MaintenanceRewriteManifests:
		impact.AffectedManifestCount = metadata.ManifestCount
		impact.EstimatedScannedBytes = metadata.ManifestBytes
		impact.Note = "按当前 Manifest 总大小估算扫描量；重写主要降低元数据放大，不保证立即释放空间。"
	case MaintenanceAnalyze:
		impact.AffectedFileCount = int(files.DataFileCount)
		impact.EstimatedScannedBytes = files.DataBytes
		impact.Note = "按数据文件总量估算扫描量；统计信息过期会影响查询计划，但重算会占用计算资源。"
	default:
		return MaintenanceImpact{}, fmt.Errorf("未知维护操作 %q：%w", operation, ErrMaintenanceRequestInvalid)
	}
	return impact, nil
}

// buildMaintenanceRisks 返回与操作和当前表状态相关的风险提示。
func buildMaintenanceRisks(detail SnapshotDetail, operation MaintenanceOperation) []string {
	risks := []string{"本申请只登记、不执行；需要人工审批并在具备维护执行器的环境执行"}
	if detail.Retention.Available() && len(detail.Retention.Value.Expiring) > 0 {
		risks = append(risks, fmt.Sprintf("有 %d 个快照即将超出保留窗口；过期后时间旅行最早可查询时间会推进，历史回溯范围缩短", len(detail.Retention.Value.Expiring)))
	}
	switch operation {
	case MaintenanceVacuum:
		risks = append(risks, "孤立文件删除不可恢复；必须先确认没有正在写入或正在读取这些文件的任务")
	case MaintenanceExpireSnapshots:
		risks = append(risks, "快照过期不可恢复；保留窗口、分支与标签引用必须保留，否则会破坏回滚与时间旅行")
	case MaintenanceRewriteManifests:
		risks = append(risks, "重写 Manifest 会产生大量元数据读写，可能影响并发查询延迟")
	case MaintenanceOptimize, MaintenanceCompact:
		risks = append(risks, "压缩会重写数据文件并提交新快照，短期内增加对象存储 IO 与快照数量")
	case MaintenanceAnalyze:
		risks = append(risks, "统计信息重算占用计算资源；若执行失败，查询计划会继续使用过期统计")
	}
	if detail.Metadata.Available() && detail.Metadata.Value.StatisticsStale {
		risks = append(risks, "当前统计信息已过期，任何依赖列级统计的优化决策都应以重算后的结果复核")
	}
	if detail.Partitions.Available() && detail.Partitions.Value.Skew.Exceeded {
		risks = append(risks, "分区倾斜已超过阈值；仅压缩小文件不会消除倾斜，需要同时评估分区键与写入分布")
	}
	return risks
}

// describeRetentionWindow 生成可读的保留窗口文案。
func describeRetentionWindow(policy SnapshotRetentionPolicy) string {
	return fmt.Sprintf("保留最近 %d 个快照 / %d 天，至少保留 %d 个；%s", policy.MaxSnapshotCount, policy.MaxSnapshotAgeDays, policy.MinSnapshotsToKeep, policy.Source)
}

func joinMaintenanceOperations() string {
	labels := make([]string, 0, len(MaintenanceOperations()))
	for _, operation := range MaintenanceOperations() {
		labels = append(labels, string(operation))
	}
	return strings.Join(labels, "、")
}

// demoSnapshotEvidence 构造快照 / 维护演示证据：来源固定、观测时间为空、估算标记为 true。
func demoSnapshotEvidence(window string) EvidenceMeta {
	return DemoEvidence(
		"内置快照演示数据",
		window,
		WithRetention("仅在演示环境有效"),
	)
}

// ---------------------------------------------------------------------------
// 深拷贝
// ---------------------------------------------------------------------------

func cloneTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func cloneTableSnapshot(in TableSnapshot) TableSnapshot {
	out := in
	out.CommittedAt = cloneTime(in.CommittedAt)
	return out
}

func cloneSnapshotRefs(in SnapshotRefs) SnapshotRefs {
	out := in
	out.Branches = append([]SnapshotRef(nil), in.Branches...)
	out.Tags = append([]SnapshotRef(nil), in.Tags...)
	out.RollbackPoints = make([]RollbackPoint, len(in.RollbackPoints))
	for index, point := range in.RollbackPoints {
		out.RollbackPoints[index] = point
		out.RollbackPoints[index].CommittedAt = cloneTime(point.CommittedAt)
	}
	return out
}

func cloneSnapshotRetention(in SnapshotRetention) SnapshotRetention {
	out := in
	out.TimeTravel.EarliestAt = cloneTime(in.TimeTravel.EarliestAt)
	out.TimeTravel.LatestAt = cloneTime(in.TimeTravel.LatestAt)
	out.Expiring = make([]ExpiringSnapshot, len(in.Expiring))
	for index, item := range in.Expiring {
		out.Expiring[index] = item
		out.Expiring[index].CommittedAt = cloneTime(item.CommittedAt)
		out.Expiring[index].ExpiresAt = cloneTime(item.ExpiresAt)
		if item.DaysUntilExpiry != nil {
			days := *item.DaysUntilExpiry
			out.Expiring[index].DaysUntilExpiry = &days
		}
	}
	return out
}

func cloneFileStats(in TableFileStats) TableFileStats {
	out := in
	out.FileSizeBuckets = make([]FileSizeBucket, len(in.FileSizeBuckets))
	for index, bucket := range in.FileSizeBuckets {
		out.FileSizeBuckets[index] = bucket
		if bucket.UpperBytes != nil {
			upper := *bucket.UpperBytes
			out.FileSizeBuckets[index].UpperBytes = &upper
		}
	}
	return out
}

func clonePartitionStats(in TablePartitionStats) TablePartitionStats {
	out := in
	out.Partitions = append([]PartitionFileStat(nil), in.Partitions...)
	if in.Hottest != nil {
		hottest := *in.Hottest
		out.Hottest = &hottest
	}
	return out
}

func cloneMetadataState(in MetadataState) MetadataState {
	out := in
	out.StatisticsComputedAt = cloneTime(in.StatisticsComputedAt)
	return out
}

func cloneSnapshotList(in SnapshotList) SnapshotList {
	out := in
	out.Snapshots = make([]TableSnapshot, len(in.Snapshots))
	for index, snapshot := range in.Snapshots {
		out.Snapshots[index] = cloneTableSnapshot(snapshot)
	}
	out.Activity = make([]SnapshotActivityPoint, len(in.Activity))
	for index, point := range in.Activity {
		out.Activity[index] = point
		out.Activity[index].StartAt = cloneTime(point.StartAt)
		out.Activity[index].EndAt = cloneTime(point.EndAt)
	}
	return out
}

func cloneSnapshotBlock[T any](in SnapshotBlock[T], clone func(T) T) SnapshotBlock[T] {
	out := in
	if in.Value != nil {
		value := clone(*in.Value)
		out.Value = &value
	}
	return out
}

func cloneSnapshotDetail(in SnapshotDetail) SnapshotDetail {
	out := in
	if in.CurrentSnapshot != nil {
		current := cloneTableSnapshot(*in.CurrentSnapshot)
		out.CurrentSnapshot = &current
	}
	out.Snapshots = cloneSnapshotBlock(in.Snapshots, cloneSnapshotList)
	out.Refs = cloneSnapshotBlock(in.Refs, cloneSnapshotRefs)
	out.Retention = cloneSnapshotBlock(in.Retention, cloneSnapshotRetention)
	out.FileHealth = cloneSnapshotBlock(in.FileHealth, cloneFileStats)
	out.Partitions = cloneSnapshotBlock(in.Partitions, clonePartitionStats)
	out.Metadata = cloneSnapshotBlock(in.Metadata, cloneMetadataState)
	return out
}

func cloneMaintenanceRun(in MaintenanceRun) MaintenanceRun {
	out := in
	out.StartedAt = cloneTime(in.StartedAt)
	out.FinishedAt = cloneTime(in.FinishedAt)
	if in.Skip != nil {
		skip := *in.Skip
		out.Skip = &skip
	}
	return out
}

func cloneMaintenanceHistory(in MaintenanceHistory) MaintenanceHistory {
	out := in
	out.Runs = make([]MaintenanceRun, len(in.Runs))
	for index, run := range in.Runs {
		out.Runs[index] = cloneMaintenanceRun(run)
	}
	out.LastSucceededAt = cloneTime(in.LastSucceededAt)
	return out
}

func cloneAutoMaintenance(in AutoMaintenance) AutoMaintenance {
	out := in
	out.SkippedOperations = make([]AutoMaintenanceSkip, len(in.SkippedOperations))
	for index, skip := range in.SkippedOperations {
		out.SkippedOperations[index] = skip
		out.SkippedOperations[index].Since = cloneTime(skip.Since)
	}
	out.NextScheduledAt = cloneTime(in.NextScheduledAt)
	return out
}

func cloneMaintenanceDetail(in MaintenanceDetail) MaintenanceDetail {
	out := in
	out.History = cloneSnapshotBlock(in.History, cloneMaintenanceHistory)
	out.AutoMaintenance = cloneSnapshotBlock(in.AutoMaintenance, cloneAutoMaintenance)
	out.Operations = make([]MaintenanceOperationOption, len(in.Operations))
	for index, option := range in.Operations {
		out.Operations[index] = option
		out.Operations[index].Risks = append([]string(nil), option.Risks...)
	}
	return out
}

// ---------------------------------------------------------------------------
// 演示数据构造：快照序列、引用、维护记录与自动维护
// ---------------------------------------------------------------------------

// demoSnapshotSeed 是手工编排的一次快照提交；Age 是从当前快照提交时间向前的偏移。
type demoSnapshotSeed struct {
	Age            time.Duration
	Author         string
	Operation      SnapshotOperation
	AddedRecords   int64
	DeletedRecords int64
	AddedFiles     int
	DeletedFiles   int
	AddedBytes     int64
	DeletedBytes   int64
	ManifestCount  int
	ManifestBytes  int64
}

// demoRefSeed 用列表下标引用快照，避免在演示数据里手写互相矛盾的快照 ID。
type demoRefSeed struct {
	Name            string
	Index           int
	RetentionPolicy string
	MaxRefAge       string
}

// demoRollbackSeed 同样用列表下标引用快照。
type demoRollbackSeed struct {
	Index   int
	RefName string
	Reason  string
}

// demoPhysicalSpec 是一张有物理布局的表的完整编排参数。
type demoPhysicalSpec struct {
	asset           Asset
	profile         AssetProfile
	schema          AssetSchema
	seeds           []demoSnapshotSeed
	smallThreshold  int64
	smallRatioWarn  float64
	fileSamples     []FileSizeSample
	deleteFiles     DeleteFileStats
	orphanFileCount int64
	orphanBytes     int64
	metadata        MetadataState
	retention       SnapshotRetentionPolicy
	partitions      []PartitionFileStat
	partitionTotal  int
	partitionField  string
	skewThreshold   SkewThreshold
	branches        []demoRefSeed
	tags            []demoRefSeed
	rollbacks       []demoRollbackSeed
	runs            []MaintenanceRun
	auto            AutoMaintenance
}

// demoSnapshotID 生成稳定的数字快照 ID：当前快照保留资产模型里的 ID，历史快照依次递减。
func demoSnapshotID(base string, index int) string {
	if index <= 0 {
		return base
	}
	if value, err := strconv.ParseInt(base, 10, 64); err == nil {
		next := value - int64(index)*7919
		if next > 0 {
			return strconv.FormatInt(next, 10)
		}
	}
	return fmt.Sprintf("%s-%02d", base, index)
}

// buildDemoSnapshots 按 seed 顺序（新 → 旧）构造快照，并串起 parentSnapshotId。
func buildDemoSnapshots(asset Asset, seeds []demoSnapshotSeed, now time.Time) []TableSnapshot {
	anchor := now.UTC()
	if asset.SnapshotCommittedAt != nil {
		anchor = asset.SnapshotCommittedAt.UTC()
	}
	snapshots := make([]TableSnapshot, len(seeds))
	for index, seed := range seeds {
		committed := anchor.Add(-seed.Age)
		operation := seed.Operation
		if !operation.Valid() {
			operation = SnapshotOperationAppend
		}
		snapshots[index] = TableSnapshot{
			SnapshotID:    demoSnapshotID(asset.CurrentSnapshotID, index),
			CommittedAt:   &committed,
			CommittedBy:   seed.Author,
			Operation:     operation,
			ManifestCount: seed.ManifestCount,
			ManifestBytes: seed.ManifestBytes,
			IsCurrent:     index == 0,
			Summary: SnapshotSummaryMetrics{
				AddedRecords:   seed.AddedRecords,
				DeletedRecords: seed.DeletedRecords,
				AddedFiles:     seed.AddedFiles,
				DeletedFiles:   seed.DeletedFiles,
				AddedBytes:     seed.AddedBytes,
				DeletedBytes:   seed.DeletedBytes,
			},
		}
	}
	for index := 0; index < len(snapshots)-1; index++ {
		snapshots[index].ParentSnapshotID = snapshots[index+1].SnapshotID
	}
	return snapshots
}

// buildSnapshotSeeds 生成一组形态稳定、数值随资产变化的提交记录。
// 偏移、作者与操作由各资产显式给出；记录 / 文件 / 字节按基础值做 ±31% 的编排波动。
func buildSnapshotSeeds(offsets []time.Duration, authors []string, operations []SnapshotOperation, baseRecords, baseBytes int64, baseFiles, manifestBase int) []demoSnapshotSeed {
	seeds := make([]demoSnapshotSeed, len(offsets))
	for index, offset := range offsets {
		author := "Flink 写入作业"
		if len(authors) > 0 {
			author = authors[index%len(authors)]
		}
		operation := SnapshotOperationAppend
		if len(operations) > 0 {
			operation = operations[index%len(operations)]
		}
		factor := 0.69 + float64((index*37)%11)/16.0
		addedRecords := int64(float64(baseRecords) * factor)
		addedFiles := int(float64(baseFiles) * factor)
		addedBytes := int64(float64(baseBytes) * factor)
		deletedRecords, deletedFiles, deletedBytes := int64(0), 0, int64(0)
		switch operation {
		case SnapshotOperationOverwrite:
			deletedRecords = addedRecords / 8
			deletedFiles = addedFiles / 8
			deletedBytes = addedBytes / 8
		case SnapshotOperationDelete:
			deletedRecords = addedRecords / 12
			deletedFiles = addedFiles / 12
			deletedBytes = addedBytes / 12
			addedRecords = addedRecords / 20
			addedFiles = 1
			addedBytes = baseBytes / 40
		case SnapshotOperationReplace:
			deletedRecords = addedRecords / 20
			deletedFiles = addedFiles / 20
			deletedBytes = addedBytes / 20
		}
		manifestCount := manifestBase + ((index*5)%9 - 4)
		if manifestCount < 1 {
			manifestCount = 1
		}
		seeds[index] = demoSnapshotSeed{
			Age:            offset,
			Author:         author,
			Operation:      operation,
			AddedRecords:   addedRecords,
			DeletedRecords: deletedRecords,
			AddedFiles:     addedFiles,
			DeletedFiles:   deletedFiles,
			AddedBytes:     addedBytes,
			DeletedBytes:   deletedBytes,
			ManifestCount:  manifestCount,
			ManifestBytes:  int64(manifestCount) * (192 << 10),
		}
	}
	return seeds
}

// buildDemoRefs 构造分支、标签与回滚点，并按时间旅行范围标注回滚点是否仍可查询。
func buildDemoRefs(snapshots []TableSnapshot, branches, tags []demoRefSeed, rollbacks []demoRollbackSeed, retention SnapshotRetention) SnapshotRefs {
	refs := SnapshotRefs{
		Branches:       make([]SnapshotRef, 0, len(branches)),
		Tags:           make([]SnapshotRef, 0, len(tags)),
		RollbackPoints: make([]RollbackPoint, 0, len(rollbacks)),
		CurrentBranch:  "main",
		Note:           "分支与标签来自内置演示数据；标签不随快照过期自动删除，但引用的快照可能已超出时间旅行范围。",
	}
	refAt := func(seed demoRefSeed, refType SnapshotRefType) SnapshotRef {
		ref := SnapshotRef{
			Name:            seed.Name,
			Type:            refType,
			RetentionPolicy: seed.RetentionPolicy,
			MaxRefAge:       seed.MaxRefAge,
		}
		if seed.Index >= 0 && seed.Index < len(snapshots) {
			ref.SnapshotID = snapshots[seed.Index].SnapshotID
		}
		return ref
	}
	for _, seed := range branches {
		refs.Branches = append(refs.Branches, refAt(seed, SnapshotRefBranch))
	}
	if len(refs.Branches) > 0 && refs.Branches[0].Name != "" {
		refs.CurrentBranch = refs.Branches[0].Name
	}
	for _, seed := range tags {
		refs.Tags = append(refs.Tags, refAt(seed, SnapshotRefTag))
	}
	for _, seed := range rollbacks {
		point := RollbackPoint{RefName: seed.RefName, Reason: seed.Reason}
		if seed.Index >= 0 && seed.Index < len(snapshots) {
			snapshot := snapshots[seed.Index]
			point.SnapshotID = snapshot.SnapshotID
			point.CommittedAt = cloneTime(snapshot.CommittedAt)
			if snapshot.CommittedAt != nil && retention.TimeTravel.EarliestAt != nil && retention.TimeTravel.LatestAt != nil {
				point.WithinRetention = !snapshot.CommittedAt.Before(*retention.TimeTravel.EarliestAt) && !snapshot.CommittedAt.After(*retention.TimeTravel.LatestAt)
			}
		}
		refs.RollbackPoints = append(refs.RollbackPoints, point)
	}
	return refs
}

// demoDateText 把演示时间格式化为可读日期；缺失时明确写未采集。
func demoDateText(value *time.Time) string {
	if value == nil {
		return "未采集"
	}
	return value.UTC().Format("2006-01-02 15:04")
}

// humanizeDemoBytes 把字节格式化为可读文案（用于阈值说明，不用于主指标展示）。
func humanizeDemoBytes(bytes int64) string {
	if bytes <= 0 {
		return "0 B"
	}
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
	value := float64(bytes)
	unit := 0
	for value >= 1024 && unit < len(units)-1 {
		value /= 1024
		unit++
	}
	if value >= 10 {
		return fmt.Sprintf("%.1f %s", value, units[unit])
	}
	return fmt.Sprintf("%.2f %s", value, units[unit])
}

// describeSchemaPartition 从 Schema 布局推导分区字段文案，保证快照页与 Schema 页一致。
func describeSchemaPartition(schema AssetSchema) string {
	if !schema.Layout.Collected || len(schema.Layout.PartitionFields) == 0 {
		return "未声明分区字段"
	}
	parts := make([]string, 0, len(schema.Layout.PartitionFields))
	for _, field := range schema.Layout.PartitionFields {
		if field.Kind != LayoutPartition {
			continue
		}
		label := field.SourceColumn
		if field.Transform != "" {
			label += " · " + string(field.Transform)
		}
		if field.TransformParameter > 0 {
			label += fmt.Sprintf("(%d)", field.TransformParameter)
		}
		parts = append(parts, label)
	}
	if len(parts) == 0 {
		return "未声明分区字段"
	}
	return strings.Join(parts, " / ")
}

// estimateMaintenanceCost 按扫描字节估算维护成本；成本域（预算、归集、单位经济性）属于步骤 14。
func estimateMaintenanceCost(scannedBytes, reclaimedBytes int64) MaintenanceCostEstimate {
	const scanUSDPerGiB = 0.04
	amount := math.Round(float64(nonNegative(scannedBytes))/(1<<30)*scanUSDPerGiB*100) / 100
	return MaintenanceCostEstimate{
		Amount:     amount,
		Currency:   "USD",
		Basis:      "按扫描字节 × 演示单价 0.04 美元/GiB 估算；释放空间暂不折算收益",
		IsEstimate: true,
		Owner:      "步骤 14 · 成本与单位经济性",
		Note:       fmt.Sprintf("扫描 %s、释放 %s；成本为本地估算，未连接真实账单或计量系统。", humanizeDemoBytes(scannedBytes), humanizeDemoBytes(reclaimedBytes)),
	}
}

// demoRunSeed 是一条维护记录的编排参数。
type demoRunSeed struct {
	RunID             string
	Operation         MaintenanceOperation
	Trigger           MaintenanceTrigger
	StartedAt         time.Time
	Duration          time.Duration
	ScannedBytes      int64
	ReclaimedBytes    int64
	AffectedFiles     int
	AffectedSnapshots int
	Result            MaintenanceResult
	SkipCode          MaintenanceSkipCode
	SkipReason        string
	Error             string
	Note              string
}

// demoMaintenanceRun 把编排参数转换为带证据、耗时与成本估算的维护记录。
func demoMaintenanceRun(seed demoRunSeed) MaintenanceRun {
	started := seed.StartedAt.UTC()
	duration := seed.Duration
	if duration < 0 {
		duration = 0
	}
	finished := started.Add(duration)
	run := MaintenanceRun{
		RunID:             seed.RunID,
		Operation:         seed.Operation,
		Trigger:           seed.Trigger,
		StartedAt:         &started,
		FinishedAt:        &finished,
		DurationMs:        duration.Milliseconds(),
		ScannedBytes:      nonNegative(seed.ScannedBytes),
		ReclaimedBytes:    nonNegative(seed.ReclaimedBytes),
		AffectedFiles:     seed.AffectedFiles,
		AffectedSnapshots: seed.AffectedSnapshots,
		EstimatedCost:     estimateMaintenanceCost(seed.ScannedBytes, seed.ReclaimedBytes),
		Result:            seed.Result,
		Error:             strings.TrimSpace(seed.Error),
		Note:              strings.TrimSpace(seed.Note),
		Evidence:          demoSnapshotEvidence("维护历史 · " + seed.RunID),
	}
	if seed.Result == MaintenanceSkipped {
		run.Skip = newMaintenanceSkip(seed.SkipCode, seed.SkipReason)
		run.ScannedBytes = 0
		run.ReclaimedBytes = 0
		run.EstimatedCost = estimateMaintenanceCost(0, 0)
	}
	return run
}

// buildMaintenanceHistory 汇总维护历史计数与最近一次成功时间。
func buildMaintenanceHistory(runs []MaintenanceRun) MaintenanceHistory {
	history := MaintenanceHistory{
		Runs: append([]MaintenanceRun(nil), runs...),
		Note: "维护历史来自内置演示数据；每条记录都带扫描量、释放空间、估算成本与跳过原因，成本口径由步骤 14 接管。",
	}
	for index := range history.Runs {
		run := &history.Runs[index]
		switch run.Result {
		case MaintenanceSucceeded:
			history.SucceededCount++
			if run.FinishedAt != nil && (history.LastSucceededAt == nil || run.FinishedAt.After(*history.LastSucceededAt)) {
				history.LastSucceededAt = cloneTime(run.FinishedAt)
			}
		case MaintenanceFailed:
			history.FailedCount++
		case MaintenanceSkipped:
			history.SkippedCount++
		}
	}
	return history
}

// demoTableSnapshots 构造 5 张资产的快照与维护演示聚合。
func demoTableSnapshots(assets []Asset, profiles map[string]AssetProfile, schemas map[string]AssetSchema, now time.Time) map[string]*tableSnapshotDomain {
	out := make(map[string]*tableSnapshotDomain, len(assets))
	for _, asset := range assets {
		profile, ok := profiles[asset.ID]
		if !ok {
			continue
		}
		schema := schemas[asset.ID]
		var domain tableSnapshotDomain
		switch asset.ID {
		case "orders":
			domain = demoOrdersDomain(asset, profile, schema, now)
		case "events":
			domain = demoEventsDomain(asset, profile, schema, now)
		case "inventory":
			domain = demoInventoryDomain(asset, profile, schema, now)
		case "payment":
			domain = demoPaymentDomain(asset, profile, schema, now)
		case "customer":
			domain = demoCustomerViewDomain(asset, profile, now)
		default:
			continue
		}
		out[asset.ID] = &domain
	}
	return out
}

// ensureTableType 防止缺失画像时把表类型渲染成空字符串。
func ensureTableType(profile AssetProfile) AssetTableType {
	if profile.TableType.Valid() {
		return profile.TableType
	}
	return TableTypeManaged
}

// buildPhysicalDomain 组装一张有物理布局的表的快照与维护载荷。
func buildPhysicalDomain(spec demoPhysicalSpec, now time.Time) tableSnapshotDomain {
	asset := spec.asset
	tableType := ensureTableType(spec.profile)
	snapshots := buildDemoSnapshots(asset, spec.seeds, now)
	retention := deriveSnapshotRetention(snapshots, spec.retention, now)
	refs := buildDemoRefs(snapshots, spec.branches, spec.tags, spec.rollbacks, retention)
	metadata := computeMetadataState(spec.metadata, now)
	metadata.Evidence = demoSnapshotEvidence("元数据状态 · " + asset.Name)
	metadata.Note = fmt.Sprintf("Manifest 与 metadata.json 均来自演示编排；统计信息超过 %d 小时未重算即视为过期。", metadata.StatisticsStaleAfterHours)
	if metadata.StatisticsAgeHours < 0 {
		metadata.Note += " 当前未采集统计信息计算时间，不能视为新鲜。"
	}
	files := computeTableFileStats(spec.fileSamples, spec.smallThreshold, spec.smallRatioWarn, spec.deleteFiles, spec.orphanFileCount, spec.orphanBytes, metadata.ManifestBytes+int64(metadata.OldMetadataFileCount)*(128<<10))
	files.Evidence = demoSnapshotEvidence("文件健康 · " + asset.Name)
	files.Note = fmt.Sprintf("%s 小文件阈值 %s，小文件占比告警阈值 %.1f%%。",
		files.Note, humanizeDemoBytes(spec.smallThreshold), spec.smallRatioWarn*100)
	partitions := computePartitionStats(spec.partitionField, spec.partitionTotal, spec.partitions, spec.skewThreshold)
	partitions.Evidence = demoSnapshotEvidence("分区统计 · " + asset.Name)
	var current *TableSnapshot
	for index := range snapshots {
		if snapshots[index].IsCurrent {
			snapshot := snapshots[index]
			current = &snapshot
			break
		}
	}
	bucketCount := len(asset.SnapshotActivity)
	if bucketCount <= 0 {
		bucketCount = 8
	}
	list := SnapshotList{
		LifetimeSnapshotCount: asset.Snapshots,
		RetainedSnapshotCount: retention.TimeTravel.RetainedSnapshotCount,
		ExpiredSnapshotCount:  retention.TimeTravel.ExcludedSnapshotCount,
		Snapshots:             snapshots,
		Activity:              deriveSnapshotActivity(snapshots, bucketCount),
		Note:                  fmt.Sprintf("列表编排了 %d 个快照；生命周期累计 %d 个快照，已超出保留窗口的 %d 个仍留在演示元数据中，等待 expire-snapshots 清理。", len(snapshots), asset.Snapshots, retention.TimeTravel.ExcludedSnapshotCount),
	}
	detail := SnapshotDetail{
		AssetID:           asset.ID,
		TableName:         asset.Name,
		TableType:         tableType,
		FileFormat:        asset.FileFormat,
		Compression:       asset.Compression,
		HasPhysicalLayout: true,
		CurrentSnapshot:   current,
		Snapshots:         collectedSnapshotBlock(list, demoSnapshotEvidence("快照列表 · "+asset.Name)),
		Refs:              collectedSnapshotBlock(refs, demoSnapshotEvidence("分支与标签 · "+asset.Name)),
		Retention:         collectedSnapshotBlock(retention, demoSnapshotEvidence("保留与时间旅行 · "+asset.Name)),
		FileHealth:        collectedSnapshotBlock(files, demoSnapshotEvidence("文件健康 · "+asset.Name)),
		Partitions:        collectedSnapshotBlock(partitions, demoSnapshotEvidence("分区统计 · "+asset.Name)),
		Metadata:          collectedSnapshotBlock(metadata, demoSnapshotEvidence("元数据状态 · "+asset.Name)),
		Note:              "快照、保留、文件健康、分区与元数据均来自内置快照演示数据，不是 Iceberg Catalog API 采集结果；任何维护动作只登记待审批申请，绝不执行。",
		Evidence:          demoSnapshotEvidence("快照与维护 · " + asset.Name),
	}
	history := buildMaintenanceHistory(spec.runs)
	auto := spec.auto
	auto.Evidence = demoSnapshotEvidence("自动维护 · " + asset.Name)
	maintenance := MaintenanceDetail{
		AssetID:           asset.ID,
		TableName:         asset.Name,
		TableType:         tableType,
		HasPhysicalLayout: true,
		History:           collectedSnapshotBlock(history, demoSnapshotEvidence("维护历史 · "+asset.Name)),
		AutoMaintenance:   collectedSnapshotBlock(auto, demoSnapshotEvidence("自动维护 · "+asset.Name)),
		Operations:        demoMaintenanceOperations(detail),
		Note:              "维护入口只登记待审批申请：保留窗口、影响对象、执行者、审批状态与风险随申请返回，服务端不会执行任何维护动作（路线图 12.3）。",
		Evidence:          demoSnapshotEvidence("表维护 · " + asset.Name),
	}
	return tableSnapshotDomain{Snapshot: detail, Maintenance: maintenance}
}

// demoMaintenanceOperations 生成 6 项可执行操作的阈值、保留窗口与影响范围。
func demoMaintenanceOperations(detail SnapshotDetail) []MaintenanceOperationOption {
	files := detail.FileHealth.Value
	metadata := detail.Metadata.Value
	retention := detail.Retention.Value
	retentionWindow := "保留窗口不适用：视图没有物理快照"
	if retention != nil {
		retentionWindow = describeRetentionWindow(retention.Policy)
	}
	smallThreshold := "小文件阈值未配置"
	if files != nil {
		smallThreshold = humanizeDemoBytes(files.SmallFileThresholdBytes)
	}
	options := []MaintenanceOperationOption{
		{
			Operation:       MaintenanceOptimize,
			Label:           "Optimize",
			Description:     "重写小文件并合并 Manifest，改善扫描与查询计划；会产生新快照。",
			Applicable:      detail.HasPhysicalLayout,
			Threshold:       "小文件 < " + smallThreshold + "；最热分区文件数超过均衡阈值",
			RetentionWindow: "不修改保留窗口；当前策略：" + retentionWindow,
			ImpactScope:     "小文件与热点分区的数据文件",
			RiskLevel:       "medium",
			Risks:           []string{"会重写数据文件并提交新快照", "短时间内增加对象存储 IO"},
		},
		{
			Operation:       MaintenanceCompact,
			Label:           "Compact",
			Description:     "把低于阈值的文件合并到目标大小，减少小文件比例；不清理历史快照。",
			Applicable:      detail.HasPhysicalLayout,
			Threshold:       "小文件 < " + smallThreshold + "；占比告警阈值 20%",
			RetentionWindow: "不修改保留窗口；当前策略：" + retentionWindow,
			ImpactScope:     "小文件列表与所在分区",
			RiskLevel:       "medium",
			Risks:           []string{"压缩只重写文件，不释放空间", "需要为写入窗口预留 IO"},
		},
		{
			Operation:       MaintenanceVacuum,
			Label:           "Vacuum / 孤立文件清理",
			Description:     "删除不被任何 Manifest 引用的孤立文件与悬空 Delete 文件。",
			Applicable:      detail.HasPhysicalLayout,
			Threshold:       "发现窗口 72 小时；仅清理未被引用的文件",
			RetentionWindow: "删除前保留 72 小时宽限期；不影响快照保留策略",
			ImpactScope:     "孤立文件与悬空 Delete 文件",
			RiskLevel:       "high",
			Risks:           []string{"删除不可恢复", "必须确认没有正在写入或读取的作业引用这些文件"},
		},
		{
			Operation:       MaintenanceExpireSnapshots,
			Label:           "Expire Snapshots",
			Description:     "删除超出保留策略且没有被分支 / 标签引用的快照及其独占文件。",
			Applicable:      detail.HasPhysicalLayout,
			Threshold:       "超出保留数量或保留天数，且不被分支 / 标签引用",
			RetentionWindow: retentionWindow,
			ImpactScope:     "超出保留窗口的快照与 Manifest",
			RiskLevel:       "high",
			Risks:           []string{"过期快照不可恢复", "时间旅行最早可查询时间会推进", "分支与标签引用的快照必须保留"},
		},
		{
			Operation:       MaintenanceRewriteManifests,
			Label:           "Rewrite Manifests",
			Description:     "合并小 Manifest，减少元数据文件数量与查询计划开销。",
			Applicable:      detail.HasPhysicalLayout,
			Threshold:       "Manifest 平均大小低于 8 MiB 或数量超过 100",
			RetentionWindow: "不修改保留窗口；" + retentionWindow,
			ImpactScope:     "Manifest 与 metadata.json",
			RiskLevel:       "low",
			Risks:           []string{"重写期间元数据读写放大", "可能暂时增加并发查询延迟"},
		},
		{
			Operation:       MaintenanceAnalyze,
			Label:           "Analyze / 统计信息",
			Description:     "重算列级统计信息（Ndv、空值数、最小 / 最大值），改善查询计划。",
			Applicable:      detail.HasPhysicalLayout,
			Threshold:       "统计信息超过 24 小时未重算",
			RetentionWindow: "不修改保留窗口；当前策略：" + retentionWindow,
			ImpactScope:     "数据文件与列级统计信息",
			RiskLevel:       "low",
			Risks:           []string{"重算占用计算资源", "执行失败会继续使用过期统计"},
		},
	}
	if files != nil && detail.Partitions.Available() && detail.Partitions.Value.Hottest != nil {
		options[0].ImpactScope = fmt.Sprintf("小文件 %d 个，最热分区 %s（%d 个文件）",
			files.SmallFileCount, detail.Partitions.Value.Hottest.Partition, detail.Partitions.Value.Hottest.FileCount)
	}
	if files != nil {
		options[1].ImpactScope = fmt.Sprintf("小文件 %d 个 / 约 %s", files.SmallFileCount, humanizeDemoBytes(files.SmallFileCount*files.AverageFileBytes))
		options[2].ImpactScope = fmt.Sprintf("孤立文件 %d 个 / 可清理 %s；悬空 Delete %d 个",
			files.OrphanFileCount, humanizeDemoBytes(files.ReclaimableBytes), files.DeleteFiles.DanglingDeleteFileCount)
	}
	if retention != nil {
		options[3].ImpactScope = fmt.Sprintf("%d 个超出保留窗口的快照 / 最早可查询 %s",
			retention.TimeTravel.ExcludedSnapshotCount, demoDateText(retention.TimeTravel.EarliestAt))
	}
	if metadata != nil {
		options[4].ImpactScope = fmt.Sprintf("%d 个 Manifest / %s", metadata.ManifestCount, humanizeDemoBytes(metadata.ManifestBytes))
		options[5].ImpactScope = fmt.Sprintf("%d 个数据文件 / 列级统计 %d 列", files.DataFileCount, metadata.StatisticsColumnCount)
	}
	if !detail.HasPhysicalLayout {
		for index := range options {
			options[index].Applicable = false
			options[index].ApplicabilityReason = "视图没有物理布局：没有数据文件、Manifest、快照或列级统计可维护"
			options[index].Threshold = "不适用：视图没有物理布局"
			options[index].RetentionWindow = "不适用：视图没有快照保留窗口"
			options[index].ImpactScope = "无物理对象"
		}
	}
	return options
}

// demoCustomerViewDomain 构造视图资产：所有物理区块未采集，自动维护未启用，
// 维护历史只包含真实原因的跳过记录。
func demoCustomerViewDomain(asset Asset, profile AssetProfile, now time.Time) tableSnapshotDomain {
	tableType := ensureTableType(profile)
	if tableType != TableTypeView {
		tableType = TableTypeView
	}
	reason := "视图没有物理布局：没有 Iceberg 快照、Manifest、数据文件或列级统计可采集"
	detail := SnapshotDetail{
		AssetID:           asset.ID,
		TableName:         asset.Name,
		TableType:         tableType,
		FileFormat:        asset.FileFormat,
		Compression:       asset.Compression,
		HasPhysicalLayout: false,
		CurrentSnapshot:   nil,
		Snapshots:         missingSnapshotBlock[SnapshotList](reason, demoSnapshotEvidence("快照列表 · 视图没有物理布局")),
		Refs:              missingSnapshotBlock[SnapshotRefs](reason, demoSnapshotEvidence("分支与标签 · 视图没有物理布局")),
		Retention:         missingSnapshotBlock[SnapshotRetention](reason+"；因此没有保留策略或时间旅行范围", demoSnapshotEvidence("保留与时间旅行 · 视图没有物理布局")),
		FileHealth:        missingSnapshotBlock[TableFileStats](reason+"；不能把 0 个小文件当作健康", demoSnapshotEvidence("文件健康 · 视图没有物理布局")),
		Partitions:        missingSnapshotBlock[TablePartitionStats](reason+"；视图由下游查询实时计算", demoSnapshotEvidence("分区统计 · 视图没有物理布局")),
		Metadata:          missingSnapshotBlock[MetadataState](reason+"；metadata.json 与 Manifest 均不存在", demoSnapshotEvidence("元数据状态 · 视图没有物理布局")),
		Note:              "视图资产不维护物理文件；快照与维护页签在此只说明未采集原因与人工审批边界，不显示伪造的 0 值。",
		Evidence:          demoSnapshotEvidence("快照与维护 · " + asset.Name),
	}
	started := now.Add(-24 * time.Hour)
	runs := []MaintenanceRun{
		demoMaintenanceRun(demoRunSeed{
			RunID: "maint-customer-expire-01", Operation: MaintenanceExpireSnapshots, Trigger: MaintenanceTriggerAutomatic,
			StartedAt: started, Result: MaintenanceSkipped, SkipCode: MaintenanceSkipAutoMaintenanceOff,
			SkipReason: "Catalog 默认策略未对视图启用自动维护，也没有快照可过期",
		}),
		demoMaintenanceRun(demoRunSeed{
			RunID: "maint-customer-optimize-01", Operation: MaintenanceOptimize, Trigger: MaintenanceTriggerScheduled,
			StartedAt: started.Add(30 * time.Minute), Result: MaintenanceSkipped, SkipCode: MaintenanceSkipNotApplicableToLayout,
			SkipReason: "视图没有物理布局，没有小文件或 Manifest 可优化",
		}),
		demoMaintenanceRun(demoRunSeed{
			RunID: "maint-customer-analyze-01", Operation: MaintenanceAnalyze, Trigger: MaintenanceTriggerAutomatic,
			StartedAt: started.Add(time.Hour), Result: MaintenanceSkipped, SkipCode: MaintenanceSkipNotApplicableToLayout,
			SkipReason: "视图没有物理布局，没有列级统计信息可计算",
		}),
		demoMaintenanceRun(demoRunSeed{
			RunID: "maint-customer-rewrite-01", Operation: MaintenanceRewriteManifests, Trigger: MaintenanceTriggerManual,
			StartedAt: started.Add(2 * time.Hour), Result: MaintenanceSkipped, SkipCode: MaintenanceSkipAutoMaintenanceOff,
			SkipReason: "表未启用自动维护，且视图没有 Manifest 需要重写",
		}),
	}
	history := buildMaintenanceHistory(runs)
	auto := AutoMaintenance{
		Enabled:       false,
		InheritedFrom: AutoMaintenanceScopeCatalogDefault,
		ScopeName:     "lakeview.ads · view-default",
		EffectivePolicy: AutoMaintenancePolicy{
			OptimizeIntervalHours:  0,
			CompactThresholdBytes:  0,
			SnapshotRetentionDays:  0,
			StatisticsRefreshHours: 0,
			VacuumGracePeriodHours: 0,
		},
		SkippedOperations: []AutoMaintenanceSkip{
			{Operation: MaintenanceExpireSnapshots, Code: MaintenanceSkipAutoMaintenanceOff, Category: MaintenanceSkipAutoMaintenanceOff.Category(), Reason: "表未启用自动维护：Catalog 默认策略未覆盖视图", Since: &started},
			{Operation: MaintenanceOptimize, Code: MaintenanceSkipNotApplicableToLayout, Category: MaintenanceSkipNotApplicableToLayout.Category(), Reason: "视图没有物理布局，自动优化不适用", Since: &started},
		},
		NextScheduledAt: nil,
		Note:            "自动维护未启用；继承自 Catalog 默认策略（lakeview.ads · view-default），没有下次计划时间。",
		Evidence:        demoSnapshotEvidence("自动维护 · " + asset.Name),
	}
	maintenance := MaintenanceDetail{
		AssetID:           asset.ID,
		TableName:         asset.Name,
		TableType:         tableType,
		HasPhysicalLayout: false,
		History:           collectedSnapshotBlock(history, demoSnapshotEvidence("维护历史 · "+asset.Name)),
		AutoMaintenance:   collectedSnapshotBlock(auto, demoSnapshotEvidence("自动维护 · "+asset.Name)),
		Operations:        demoMaintenanceOperations(detail),
		Note:              "视图资产不能登记表维护申请；所有操作标记为不适用并说明原因，历史里只有跳过记录。",
		Evidence:          demoSnapshotEvidence("表维护 · " + asset.Name),
	}
	return tableSnapshotDomain{Snapshot: detail, Maintenance: maintenance}
}

// demoRetentionPolicy 构造带证据的保留策略。
func demoRetentionPolicy(source string, count, ageDays, minKeep, warningDays int) SnapshotRetentionPolicy {
	return SnapshotRetentionPolicy{
		MaxSnapshotCount:   count,
		MaxSnapshotAgeDays: ageDays,
		MinSnapshotsToKeep: minKeep,
		ExpiryWarningDays:  warningDays,
		Source:             source,
		Evidence:           demoSnapshotEvidence("保留策略 · " + source),
	}
}

// demoSkewThreshold 返回演示倾斜阈值；两个条件任一超过即判定倾斜。
func demoSkewThreshold() SkewThreshold {
	return SkewThreshold{
		HottestShareMax: 0.35,
		P95P50RatioMax:  2.5,
		Source:          "Catalog 默认分区倾斜阈值（演示）",
	}
}

// demoAutoPolicy 构造按继承层级合并后的自动维护策略。
func demoAutoPolicy(optimizeHours int, compactMiB int64, retentionDays, statisticsHours, vacuumHours int) AutoMaintenancePolicy {
	return AutoMaintenancePolicy{
		OptimizeIntervalHours:  optimizeHours,
		CompactThresholdBytes:  compactMiB << 20,
		SnapshotRetentionDays:  retentionDays,
		StatisticsRefreshHours: statisticsHours,
		VacuumGracePeriodHours: vacuumHours,
	}
}

// demoOrdersDomain：健康表。小文件比例低、无孤立文件、统计信息新鲜、
// 自动维护启用且上次成功，但 compact 因“无小文件达到阈值”被跳过。
func demoOrdersDomain(asset Asset, profile AssetProfile, schema AssetSchema, now time.Time) tableSnapshotDomain {
	day := 24 * time.Hour
	seeds := buildSnapshotSeeds(
		[]time.Duration{0, 3 * time.Hour, day, 3 * day, 6 * day, 9 * day, 12 * day, 16 * day, 20 * day, 25 * day, 30 * day, 36 * day},
		[]string{"Flink 作业 pl-orders（append）", "Flink 作业 pl-orders（append）", "Spark compact 作业", "人工回滚演练（replace）"},
		[]SnapshotOperation{
			SnapshotOperationAppend, SnapshotOperationAppend, SnapshotOperationOverwrite, SnapshotOperationAppend,
			SnapshotOperationDelete, SnapshotOperationAppend, SnapshotOperationReplace, SnapshotOperationAppend,
			SnapshotOperationAppend, SnapshotOperationAppend, SnapshotOperationOverwrite, SnapshotOperationAppend,
		},
		12_400_000, 3_200_000_000, 380, 42,
	)
	computedAt := demoTime(now, -2*time.Hour)
	reasonSince := demoTime(now, -30*time.Minute)
	return buildPhysicalDomain(demoPhysicalSpec{
		asset:          asset,
		profile:        profile,
		schema:         schema,
		seeds:          seeds,
		smallThreshold: 64 << 20,
		smallRatioWarn: 0.20,
		fileSamples: []FileSizeSample{
			{SizeBytes: 8 << 20, FileCount: 40},
			{SizeBytes: 32 << 20, FileCount: 120},
			{SizeBytes: 64 << 20, FileCount: 500},
			{SizeBytes: 96 << 20, FileCount: 900},
			{SizeBytes: 128 << 20, FileCount: 4200},
			{SizeBytes: 192 << 20, FileCount: 3100},
			{SizeBytes: 256 << 20, FileCount: 620},
			{SizeBytes: 512 << 20, FileCount: 40},
		},
		deleteFiles:     DeleteFileStats{},
		orphanFileCount: 0,
		orphanBytes:     0,
		metadata: MetadataState{
			MetadataFileLocation:      "s3://lakeview-prod/warehouse/lakeview/ods/fact_orders/metadata/v42.metadata.json",
			ManifestCount:             48,
			ManifestBytes:             24 << 20,
			OldMetadataFileCount:      3,
			StatisticsComputedAt:      computedAt,
			StatisticsStaleAfterHours: 24,
			StatisticsColumnCount:     5,
		},
		retention:      demoRetentionPolicy("表属性 history.expire.*（lakeview.ods.fact_orders）", 10, 30, 5, 7),
		partitionTotal: 48,
		partitionField: describeSchemaPartition(schema),
		skewThreshold:  demoSkewThreshold(),
		partitions: []PartitionFileStat{
			{Partition: "event_time=2026-12-03", FileCount: 512, Bytes: int64(82) << 30, RecordCount: 38_400_000},
			{Partition: "event_time=2026-12-02", FileCount: 508, Bytes: int64(81) << 30, RecordCount: 37_900_000},
			{Partition: "event_time=2026-12-01", FileCount: 505, Bytes: int64(80) << 30, RecordCount: 37_600_000},
			{Partition: "event_time=2026-11-30", FileCount: 502, Bytes: int64(80) << 30, RecordCount: 37_200_000},
			{Partition: "event_time=2026-11-29", FileCount: 498, Bytes: int64(79) << 30, RecordCount: 36_900_000},
			{Partition: "event_time=2026-11-28", FileCount: 495, Bytes: int64(79) << 30, RecordCount: 36_500_000},
			{Partition: "event_time=2026-11-27", FileCount: 492, Bytes: int64(78) << 30, RecordCount: 36_100_000},
			{Partition: "event_time=2026-11-26", FileCount: 488, Bytes: int64(77) << 30, RecordCount: 35_800_000},
		},
		branches: []demoRefSeed{
			{Name: "main", Index: 0, RetentionPolicy: "分支保留 30 天", MaxRefAge: "30 天"},
			{Name: "backfill-audit", Index: 4, RetentionPolicy: "审计分支保留 14 天", MaxRefAge: "14 天"},
		},
		tags: []demoRefSeed{
			{Name: "release-2026-11", Index: 6, RetentionPolicy: "发布标签保留 90 天", MaxRefAge: "90 天"},
			{Name: "reconcile-2026-11-30", Index: 8, RetentionPolicy: "对账标签保留 30 天", MaxRefAge: "30 天"},
		},
		rollbacks: []demoRollbackSeed{
			{Index: 2, RefName: "main", Reason: "季度对账复核点：可用于回滚到对账前状态"},
			{Index: 5, RefName: "release-2026-11", Reason: "Schema v18 变更前回滚点"},
		},
		runs: []MaintenanceRun{
			demoMaintenanceRun(demoRunSeed{
				RunID: "maint-orders-optimize-01", Operation: MaintenanceOptimize, Trigger: MaintenanceTriggerAutomatic,
				StartedAt: now.Add(-18 * time.Minute), Duration: 8 * time.Minute,
				ScannedBytes: 68 << 30, ReclaimedBytes: 2 << 30, AffectedFiles: 860,
				Result: MaintenanceSucceeded, Note: "合并 860 个 96 MiB 以下文件，最热分区未被重写",
			}),
			demoMaintenanceRun(demoRunSeed{
				RunID: "maint-orders-compact-01", Operation: MaintenanceCompact, Trigger: MaintenanceTriggerAutomatic,
				StartedAt: now.Add(-30 * time.Minute), Result: MaintenanceSkipped, SkipCode: MaintenanceSkipNoSmallFiles,
				SkipReason: "小文件占比 1.7%，低于 20.0% 告警阈值；低于 64 MiB 的文件只有 160 个",
			}),
			demoMaintenanceRun(demoRunSeed{
				RunID: "maint-orders-analyze-01", Operation: MaintenanceAnalyze, Trigger: MaintenanceTriggerScheduled,
				StartedAt: now.Add(-2 * time.Hour), Duration: 6 * time.Minute,
				ScannedBytes: 420 << 30, AffectedFiles: 9520, Result: MaintenanceSucceeded,
				Note: "重算 5 列 Ndv、空值数与最值统计",
			}),
			demoMaintenanceRun(demoRunSeed{
				RunID: "maint-orders-rewrite-01", Operation: MaintenanceRewriteManifests, Trigger: MaintenanceTriggerAutomatic,
				StartedAt: now.Add(-day), Duration: 12 * time.Minute,
				ScannedBytes: 24 << 20, ReclaimedBytes: 6 << 20, AffectedFiles: 48, Result: MaintenanceSucceeded,
			}),
			demoMaintenanceRun(demoRunSeed{
				RunID: "maint-orders-expire-01", Operation: MaintenanceExpireSnapshots, Trigger: MaintenanceTriggerScheduled,
				StartedAt: now.Add(-2 * day), Duration: 3 * time.Minute,
				AffectedSnapshots: 2, ReclaimedBytes: 1200 << 20, Result: MaintenanceSucceeded,
				Note: "过期 2 个超出 30 天保留窗口的快照；分支与标签引用未受影响",
			}),
		},
		auto: AutoMaintenance{
			Enabled:         true,
			InheritedFrom:   AutoMaintenanceScopeTable,
			ScopeName:       "lakeview.ods.fact_orders",
			EffectivePolicy: demoAutoPolicy(6, 64, 30, 24, 72),
			SkippedOperations: []AutoMaintenanceSkip{
				{Operation: MaintenanceCompact, Code: MaintenanceSkipNoSmallFiles, Category: MaintenanceSkipNoSmallFiles.Category(), Reason: "无小文件达到阈值：占比 1.7% < 20.0%", Since: reasonSince},
			},
			NextScheduledAt: demoTime(now, 30*time.Minute),
			Note:            "自动维护已启用，继承自表级策略；最近一次 optimize 成功。",
			Evidence:        demoSnapshotEvidence("自动维护 · " + asset.Name),
		},
	}, now)
}

// demoEventsDomain：小文件热点。P50 很小、小文件比例高，自动 optimize 已被排队但被写入锁推迟。
func demoEventsDomain(asset Asset, profile AssetProfile, schema AssetSchema, now time.Time) tableSnapshotDomain {
	day := 24 * time.Hour
	seeds := buildSnapshotSeeds(
		[]time.Duration{0, 4 * time.Hour, day, 2 * day, 4 * day, 6 * day, 9 * day, 12 * day, 16 * day, 21 * day, 27 * day, 34 * day},
		[]string{"Flink 作业 pl-events（append）", "Flink 作业 pl-events（append）", "Spark compact 作业", "Flink 作业 pl-events（overwrite）"},
		[]SnapshotOperation{
			SnapshotOperationAppend, SnapshotOperationAppend, SnapshotOperationOverwrite, SnapshotOperationAppend,
			SnapshotOperationDelete, SnapshotOperationAppend, SnapshotOperationReplace, SnapshotOperationAppend,
			SnapshotOperationAppend, SnapshotOperationAppend, SnapshotOperationOverwrite, SnapshotOperationAppend,
		},
		42_000_000, 6_800_000_000, 6400, 180,
	)
	computedAt := demoTime(now, -9*time.Hour)
	lockSince := demoTime(now, -35*time.Minute)
	return buildPhysicalDomain(demoPhysicalSpec{
		asset:          asset,
		profile:        profile,
		schema:         schema,
		seeds:          seeds,
		smallThreshold: 16 << 20,
		smallRatioWarn: 0.20,
		fileSamples: []FileSizeSample{
			{SizeBytes: 2 << 20, FileCount: 38_000},
			{SizeBytes: 4 << 20, FileCount: 22_000},
			{SizeBytes: 8 << 20, FileCount: 12_000},
			{SizeBytes: 16 << 20, FileCount: 4_000},
			{SizeBytes: 64 << 20, FileCount: 600},
			{SizeBytes: 128 << 20, FileCount: 200},
		},
		deleteFiles: DeleteFileStats{
			PositionDeleteFileCount: 12_000,
			PositionDeleteBytes:     1800 << 20,
			DanglingDeleteFileCount: 240,
			DanglingDeleteBytes:     36 << 20,
		},
		orphanFileCount: 0,
		orphanBytes:     0,
		metadata: MetadataState{
			MetadataFileLocation:      "s3://lakeview-prod/warehouse/lakeview/dwd/user_events/metadata/v87.metadata.json",
			ManifestCount:             214,
			ManifestBytes:             96 << 20,
			OldMetadataFileCount:      11,
			StatisticsComputedAt:      computedAt,
			StatisticsStaleAfterHours: 24,
			StatisticsColumnCount:     6,
		},
		retention:      demoRetentionPolicy("命名空间默认 history.expire.*（lakeview.dwd）", 20, 45, 5, 7),
		partitionTotal: 72,
		partitionField: describeSchemaPartition(schema),
		skewThreshold:  demoSkewThreshold(),
		partitions: []PartitionFileStat{
			{Partition: "event_time=2026-12-03-15", FileCount: 11_200, Bytes: int64(56) << 30, RecordCount: 5_800_000},
			{Partition: "event_time=2026-12-03-14", FileCount: 10_600, Bytes: int64(53) << 30, RecordCount: 5_500_000},
			{Partition: "event_time=2026-12-03-13", FileCount: 10_100, Bytes: int64(51) << 30, RecordCount: 5_300_000},
			{Partition: "event_time=2026-12-03-12", FileCount: 9_600, Bytes: int64(48) << 30, RecordCount: 5_000_000},
			{Partition: "event_time=2026-12-03-11", FileCount: 9_100, Bytes: int64(46) << 30, RecordCount: 4_800_000},
			{Partition: "event_time=2026-12-03-10", FileCount: 8_700, Bytes: int64(44) << 30, RecordCount: 4_600_000},
			{Partition: "event_time=2026-12-03-09", FileCount: 8_400, Bytes: int64(42) << 30, RecordCount: 4_400_000},
			{Partition: "event_time=2026-12-03-08", FileCount: 8_000, Bytes: int64(40) << 30, RecordCount: 4_200_000},
		},
		branches: []demoRefSeed{
			{Name: "main", Index: 0, RetentionPolicy: "分支保留 45 天", MaxRefAge: "45 天"},
			{Name: "replay-experiment", Index: 3, RetentionPolicy: "实验分支保留 7 天", MaxRefAge: "7 天"},
		},
		tags: []demoRefSeed{
			{Name: "hotfix-2026-11-20", Index: 5, RetentionPolicy: "修复标签保留 30 天", MaxRefAge: "30 天"},
			{Name: "audit-2026-10-31", Index: 9, RetentionPolicy: "审计标签保留 90 天", MaxRefAge: "90 天"},
		},
		rollbacks: []demoRollbackSeed{
			{Index: 2, RefName: "main", Reason: "埋点版本 8.4.0 上线前回滚点"},
			{Index: 7, RefName: "hotfix-2026-11-20", Reason: "字段类型修复前回滚点"},
		},
		runs: []MaintenanceRun{
			demoMaintenanceRun(demoRunSeed{
				RunID: "maint-events-compact-01", Operation: MaintenanceCompact, Trigger: MaintenanceTriggerAutomatic,
				StartedAt: now.Add(-22 * time.Minute), Result: MaintenanceSkipped, SkipCode: MaintenanceSkipWriteInProgress,
				SkipReason: "15:00 小时分区仍在被 Flink 写入，pending 文件持有写入锁；压缩推迟到下一个维护窗口",
			}),
			demoMaintenanceRun(demoRunSeed{
				RunID: "maint-events-optimize-01", Operation: MaintenanceOptimize, Trigger: MaintenanceTriggerAutomatic,
				StartedAt: now.Add(-3 * time.Hour), Duration: 45 * time.Minute,
				ScannedBytes: 120 << 30, AffectedFiles: 7200, Result: MaintenanceFailed,
				Error: "compact task 在 45 分钟后超时：单个任务处理的小文件数量超过演示上限，未提交新快照",
			}),
			demoMaintenanceRun(demoRunSeed{
				RunID: "maint-events-analyze-01", Operation: MaintenanceAnalyze, Trigger: MaintenanceTriggerScheduled,
				StartedAt: now.Add(-5 * time.Hour), Duration: 14 * time.Minute,
				ScannedBytes: 780 << 30, AffectedFiles: 76_800, Result: MaintenanceSucceeded,
			}),
			demoMaintenanceRun(demoRunSeed{
				RunID: "maint-events-rewrite-01", Operation: MaintenanceRewriteManifests, Trigger: MaintenanceTriggerAutomatic,
				StartedAt: now.Add(-day), Duration: 18 * time.Minute,
				ScannedBytes: 96 << 20, AffectedFiles: 214, Result: MaintenanceSucceeded,
			}),
			demoMaintenanceRun(demoRunSeed{
				RunID: "maint-events-expire-01", Operation: MaintenanceExpireSnapshots, Trigger: MaintenanceTriggerScheduled,
				StartedAt: now.Add(-3 * day), Duration: 5 * time.Minute,
				AffectedSnapshots: 3, ReclaimedBytes: 2200 << 20, Result: MaintenanceSucceeded,
			}),
		},
		auto: AutoMaintenance{
			Enabled:         true,
			InheritedFrom:   AutoMaintenanceScopeNamespace,
			ScopeName:       "lakeview.dwd",
			EffectivePolicy: demoAutoPolicy(2, 16, 45, 12, 72),
			SkippedOperations: []AutoMaintenanceSkip{
				{Operation: MaintenanceOptimize, Code: MaintenanceSkipQueueSlotUnavailable, Category: MaintenanceSkipQueueSlotUnavailable.Category(), Reason: "维护队列窗口已排满：上一个 optimize 超时后仍在重试排队", Since: lockSince},
				{Operation: MaintenanceCompact, Code: MaintenanceSkipWriteInProgress, Category: MaintenanceSkipWriteInProgress.Category(), Reason: "写入锁导致压缩窗口推迟", Since: lockSince},
			},
			NextScheduledAt: demoTime(now, 10*time.Minute),
			Note:            "自动维护已启用，继承自命名空间 lakeview.dwd；小文件热点尚未被压缩。",
			Evidence:        demoSnapshotEvidence("自动维护 · " + asset.Name),
		},
	}, now)
}

// demoInventoryDomain：孤立文件与 Position Delete 热点。分区严重倾斜，自动 optimize 排队。
func demoInventoryDomain(asset Asset, profile AssetProfile, schema AssetSchema, now time.Time) tableSnapshotDomain {
	day := 24 * time.Hour
	seeds := buildSnapshotSeeds(
		[]time.Duration{0, 2 * time.Hour, day, 3 * day, 5 * day, 7 * day, 10 * day, 13 * day, 17 * day, 22 * day, 28 * day, 33 * day},
		[]string{"Flink 作业 pl-inventory（append）", "WMS 同步作业（overwrite）", "Spark compact 作业", "Flink 作业 pl-inventory（append）"},
		[]SnapshotOperation{
			SnapshotOperationAppend, SnapshotOperationOverwrite, SnapshotOperationAppend, SnapshotOperationAppend,
			SnapshotOperationDelete, SnapshotOperationAppend, SnapshotOperationOverwrite, SnapshotOperationAppend,
			SnapshotOperationAppend, SnapshotOperationReplace, SnapshotOperationAppend, SnapshotOperationAppend,
		},
		900_000, 1_100_000_000, 96, 64,
	)
	computedAt := demoTime(now, -3*time.Hour)
	queueSince := demoTime(now, -40*time.Minute)
	approvalSince := demoTime(now, -6*time.Hour)
	return buildPhysicalDomain(demoPhysicalSpec{
		asset:          asset,
		profile:        profile,
		schema:         schema,
		seeds:          seeds,
		smallThreshold: 32 << 20,
		smallRatioWarn: 0.20,
		fileSamples: []FileSizeSample{
			{SizeBytes: 16 << 20, FileCount: 260},
			{SizeBytes: 64 << 20, FileCount: 2000},
			{SizeBytes: 96 << 20, FileCount: 900},
			{SizeBytes: 128 << 20, FileCount: 400},
		},
		deleteFiles: DeleteFileStats{
			PositionDeleteFileCount: 84_000,
			PositionDeleteBytes:     6200 << 20,
			EqualityDeleteFileCount: 1_200,
			EqualityDeleteBytes:     240 << 20,
			DanglingDeleteFileCount: 120,
			DanglingDeleteBytes:     2100 << 20,
		},
		orphanFileCount: 1_842,
		orphanBytes:     52_183_849_369,
		metadata: MetadataState{
			MetadataFileLocation:      "s3://lakeview-prod/warehouse/lakeview/dwd/inventory_snapshot/metadata/v31.metadata.json",
			ManifestCount:             72,
			ManifestBytes:             22 << 20,
			OldMetadataFileCount:      4,
			StatisticsComputedAt:      computedAt,
			StatisticsStaleAfterHours: 24,
			StatisticsColumnCount:     5,
		},
		retention:      demoRetentionPolicy("外部目录默认 history.expire.*（lakeview.dwd.inventory_snapshot）", 15, 60, 3, 5),
		partitionTotal: 12,
		partitionField: describeSchemaPartition(schema),
		skewThreshold:  demoSkewThreshold(),
		partitions: []PartitionFileStat{
			{Partition: "warehouse_id=17/sku_id=00", FileCount: 1_420, Bytes: int64(112) << 30, RecordCount: 82_000_000},
			{Partition: "warehouse_id=08/sku_id=00", FileCount: 180, Bytes: int64(14) << 30, RecordCount: 10_400_000},
			{Partition: "warehouse_id=22/sku_id=00", FileCount: 160, Bytes: int64(12) << 30, RecordCount: 9_200_000},
			{Partition: "warehouse_id=03/sku_id=00", FileCount: 140, Bytes: int64(11) << 30, RecordCount: 8_100_000},
			{Partition: "warehouse_id=11/sku_id=00", FileCount: 120, Bytes: int64(9) << 30, RecordCount: 7_000_000},
			{Partition: "warehouse_id=05/sku_id=00", FileCount: 100, Bytes: int64(8) << 30, RecordCount: 5_800_000},
			{Partition: "warehouse_id=29/sku_id=00", FileCount: 80, Bytes: int64(6) << 30, RecordCount: 4_600_000},
			{Partition: "warehouse_id=41/sku_id=00", FileCount: 60, Bytes: int64(5) << 30, RecordCount: 3_500_000},
		},
		branches: []demoRefSeed{
			{Name: "main", Index: 0, RetentionPolicy: "分支保留 60 天", MaxRefAge: "60 天"},
			{Name: "wms-sync", Index: 2, RetentionPolicy: "同步分支保留 14 天", MaxRefAge: "14 天"},
		},
		tags: []demoRefSeed{
			{Name: "inventory-audit-2026-11", Index: 4, RetentionPolicy: "盘点标签保留 90 天", MaxRefAge: "90 天"},
			{Name: "release-2026-11", Index: 8, RetentionPolicy: "发布标签保留 30 天", MaxRefAge: "30 天"},
		},
		rollbacks: []demoRollbackSeed{
			{Index: 3, RefName: "main", Reason: "盘点批次切换前回滚点"},
			{Index: 8, RefName: "wms-sync", Reason: "WMS 写入格式变更前回滚点"},
		},
		runs: []MaintenanceRun{
			demoMaintenanceRun(demoRunSeed{
				RunID: "maint-inventory-vacuum-01", Operation: MaintenanceVacuum, Trigger: MaintenanceTriggerAutomatic,
				StartedAt: now.Add(-1 * time.Hour), Duration: 7 * time.Minute,
				AffectedFiles: 1_842, Result: MaintenanceFailed,
				Error: "删除阶段被对象存储拒绝：当前演示环境未获得对象存储写权限，未删除任何文件",
			}),
			demoMaintenanceRun(demoRunSeed{
				RunID: "maint-inventory-optimize-01", Operation: MaintenanceOptimize, Trigger: MaintenanceTriggerAutomatic,
				StartedAt: now.Add(-40 * time.Minute), Result: MaintenanceSkipped, SkipCode: MaintenanceSkipQueueSlotUnavailable,
				SkipReason: "维护队列窗口已排满（预计 12 分钟后释放），本次未开始优化",
			}),
			demoMaintenanceRun(demoRunSeed{
				RunID: "maint-inventory-compact-01", Operation: MaintenanceCompact, Trigger: MaintenanceTriggerScheduled,
				StartedAt: now.Add(-2 * day), Duration: 9 * time.Minute,
				ScannedBytes: 36 << 30, AffectedFiles: 420, ReclaimedBytes: 0, Result: MaintenanceSucceeded,
				Note: "只重写 warehouse 17 的小文件，未释放空间",
			}),
			demoMaintenanceRun(demoRunSeed{
				RunID: "maint-inventory-analyze-01", Operation: MaintenanceAnalyze, Trigger: MaintenanceTriggerAutomatic,
				StartedAt: now.Add(-3 * time.Hour), Duration: 4 * time.Minute,
				ScannedBytes: 210 << 30, AffectedFiles: 3560, Result: MaintenanceSucceeded,
			}),
			demoMaintenanceRun(demoRunSeed{
				RunID: "maint-inventory-rewrite-01", Operation: MaintenanceRewriteManifests, Trigger: MaintenanceTriggerAutomatic,
				StartedAt: now.Add(-4 * day), Duration: 15 * time.Minute,
				ScannedBytes: 22 << 20, AffectedFiles: 72, Result: MaintenanceSucceeded,
			}),
			demoMaintenanceRun(demoRunSeed{
				RunID: "maint-inventory-expire-01", Operation: MaintenanceExpireSnapshots, Trigger: MaintenanceTriggerScheduled,
				StartedAt: now.Add(-5 * day), Duration: 2 * time.Minute,
				AffectedSnapshots: 4, ReclaimedBytes: 900 << 20, Result: MaintenanceSucceeded,
			}),
		},
		auto: AutoMaintenance{
			Enabled:         true,
			InheritedFrom:   AutoMaintenanceScopeNamespace,
			ScopeName:       "lakeview.dwd",
			EffectivePolicy: demoAutoPolicy(4, 32, 60, 24, 72),
			SkippedOperations: []AutoMaintenanceSkip{
				{Operation: MaintenanceOptimize, Code: MaintenanceSkipQueueSlotUnavailable, Category: MaintenanceSkipQueueSlotUnavailable.Category(), Reason: "维护队列窗口已排满，优化仍在排队", Since: queueSince},
				{Operation: MaintenanceVacuum, Code: MaintenanceSkipApprovalRequired, Category: MaintenanceSkipApprovalRequired.Category(), Reason: "孤立文件删除需要人工审批，自动维护不会执行删除", Since: approvalSince},
			},
			NextScheduledAt: demoTime(now, 12*time.Minute),
			Note:            "自动维护已启用，继承自命名空间；孤立文件删除被审批策略阻断，optimize 仍在排队。",
			Evidence:        demoSnapshotEvidence("自动维护 · " + asset.Name),
		},
	}, now)
}

// demoPaymentDomain：大量过期快照、统计信息过期、保留窗口阻止过期，时间旅行范围即将缩短。
func demoPaymentDomain(asset Asset, profile AssetProfile, schema AssetSchema, now time.Time) tableSnapshotDomain {
	day := 24 * time.Hour
	seeds := buildSnapshotSeeds(
		[]time.Duration{0, 2 * time.Hour, day, 2 * day, 4 * day, 7 * day, 10 * day, 14 * day, 18 * day, 23 * day, 27 * day, 31 * day, 35 * day, 40 * day, 45 * day, 50 * day},
		[]string{"Spark 清结算作业（append）", "Spark 清结算作业（append）", "Spark compact 作业", "财务回滚演练（replace）"},
		[]SnapshotOperation{
			SnapshotOperationAppend, SnapshotOperationAppend, SnapshotOperationOverwrite, SnapshotOperationAppend,
			SnapshotOperationDelete, SnapshotOperationAppend, SnapshotOperationReplace, SnapshotOperationAppend,
			SnapshotOperationAppend, SnapshotOperationAppend, SnapshotOperationOverwrite, SnapshotOperationAppend,
			SnapshotOperationDelete, SnapshotOperationAppend, SnapshotOperationOverwrite, SnapshotOperationAppend,
		},
		8_400_000, 4_600_000_000, 520, 96,
	)
	computedAt := demoTime(now, -6*day)
	expireSince := demoTime(now, -2*time.Hour)
	analyzeSince := demoTime(now, -4*time.Hour)
	return buildPhysicalDomain(demoPhysicalSpec{
		asset:          asset,
		profile:        profile,
		schema:         schema,
		seeds:          seeds,
		smallThreshold: 64 << 20,
		smallRatioWarn: 0.20,
		fileSamples: []FileSizeSample{
			{SizeBytes: 8 << 20, FileCount: 150},
			{SizeBytes: 64 << 20, FileCount: 400},
			{SizeBytes: 96 << 20, FileCount: 5200},
			{SizeBytes: 128 << 20, FileCount: 3800},
			{SizeBytes: 160 << 20, FileCount: 1400},
		},
		deleteFiles: DeleteFileStats{
			PositionDeleteFileCount: 6_000,
			PositionDeleteBytes:     3400 << 20,
			EqualityDeleteFileCount: 400,
			EqualityDeleteBytes:     96 << 20,
		},
		orphanFileCount: 320,
		orphanBytes:     13_743_895_347,
		metadata: MetadataState{
			MetadataFileLocation:      "s3://lakeview-prod/warehouse/lakeview/dws/payment_wide/metadata/v63.metadata.json",
			ManifestCount:             108,
			ManifestBytes:             38 << 20,
			OldMetadataFileCount:      18,
			StatisticsComputedAt:      computedAt,
			StatisticsStaleAfterHours: 24,
			StatisticsColumnCount:     6,
		},
		retention:      demoRetentionPolicy("Catalog 默认 history.expire.*（max-snapshot-age=30d）", 10, 30, 5, 7),
		partitionTotal: 24,
		partitionField: describeSchemaPartition(schema),
		skewThreshold:  demoSkewThreshold(),
		partitions: []PartitionFileStat{
			{Partition: "settled_at=2026-12", FileCount: 1_380, Bytes: int64(62) << 30, RecordCount: 41_000_000},
			{Partition: "settled_at=2026-11", FileCount: 1_320, Bytes: int64(59) << 30, RecordCount: 39_000_000},
			{Partition: "settled_at=2026-10", FileCount: 1_260, Bytes: int64(56) << 30, RecordCount: 37_000_000},
			{Partition: "settled_at=2026-09", FileCount: 1_180, Bytes: int64(53) << 30, RecordCount: 35_000_000},
			{Partition: "settled_at=2026-08", FileCount: 1_120, Bytes: int64(50) << 30, RecordCount: 33_000_000},
			{Partition: "settled_at=2026-07", FileCount: 1_060, Bytes: int64(47) << 30, RecordCount: 31_000_000},
			{Partition: "settled_at=2026-06", FileCount: 1_000, Bytes: int64(45) << 30, RecordCount: 30_000_000},
			{Partition: "settled_at=2026-05", FileCount: 900, Bytes: int64(40) << 30, RecordCount: 27_000_000},
		},
		branches: []demoRefSeed{
			{Name: "main", Index: 0, RetentionPolicy: "分支保留 30 天", MaxRefAge: "30 天"},
			{Name: "month-close", Index: 2, RetentionPolicy: "月结分支保留 30 天", MaxRefAge: "30 天"},
		},
		tags: []demoRefSeed{
			{Name: "finance-close-2026-11", Index: 5, RetentionPolicy: "月结标签保留 90 天", MaxRefAge: "90 天"},
			{Name: "audit-2026-10", Index: 8, RetentionPolicy: "审计标签保留 1 年", MaxRefAge: "365 天"},
		},
		rollbacks: []demoRollbackSeed{
			{Index: 2, RefName: "main", Reason: "月结前回滚点，仍在时间旅行范围内"},
			{Index: 12, RefName: "finance-close-2026-11", Reason: "旧月结回滚点，已超出当前时间旅行范围"},
		},
		runs: []MaintenanceRun{
			demoMaintenanceRun(demoRunSeed{
				RunID: "maint-payment-expire-01", Operation: MaintenanceExpireSnapshots, Trigger: MaintenanceTriggerAutomatic,
				StartedAt: now.Add(-2 * time.Hour), Result: MaintenanceSkipped, SkipCode: MaintenanceSkipRetentionWindow,
				SkipReason: "保留窗口内快照不可删除：至少要保留最近 5 个快照，且分支 main 保留 30 天",
			}),
			demoMaintenanceRun(demoRunSeed{
				RunID: "maint-payment-analyze-01", Operation: MaintenanceAnalyze, Trigger: MaintenanceTriggerAutomatic,
				StartedAt: now.Add(-6 * day), Duration: 21 * time.Minute,
				ScannedBytes: 920 << 30, AffectedFiles: 10_950, Result: MaintenanceFailed,
				Error: "统计信息重算失败：执行器内存不足（演示），列级 stats 保持上次结果",
			}),
			demoMaintenanceRun(demoRunSeed{
				RunID: "maint-payment-compact-01", Operation: MaintenanceCompact, Trigger: MaintenanceTriggerScheduled,
				StartedAt: now.Add(-day), Duration: 11 * time.Minute,
				ScannedBytes: 110 << 30, AffectedFiles: 980, Result: MaintenanceSucceeded,
			}),
			demoMaintenanceRun(demoRunSeed{
				RunID: "maint-payment-optimize-01", Operation: MaintenanceOptimize, Trigger: MaintenanceTriggerAutomatic,
				StartedAt: now.Add(-4 * day), Duration: 26 * time.Minute,
				ScannedBytes: 460 << 30, ReclaimedBytes: 8 << 30, AffectedFiles: 3200, Result: MaintenanceSucceeded,
			}),
			demoMaintenanceRun(demoRunSeed{
				RunID: "maint-payment-rewrite-01", Operation: MaintenanceRewriteManifests, Trigger: MaintenanceTriggerAutomatic,
				StartedAt: now.Add(-8 * day), Duration: 20 * time.Minute,
				ScannedBytes: 38 << 20, AffectedFiles: 108, Result: MaintenanceSucceeded,
			}),
			demoMaintenanceRun(demoRunSeed{
				RunID: "maint-payment-vacuum-01", Operation: MaintenanceVacuum, Trigger: MaintenanceTriggerAutomatic,
				StartedAt: now.Add(-12 * time.Hour), Result: MaintenanceSkipped, SkipCode: MaintenanceSkipApprovalRequired,
				SkipReason: "孤立文件删除需要人工审批（保留 72 小时宽限期），自动维护不会删除",
			}),
		},
		auto: AutoMaintenance{
			Enabled:         true,
			InheritedFrom:   AutoMaintenanceScopeCatalogDefault,
			ScopeName:       "lakeview catalog default",
			EffectivePolicy: demoAutoPolicy(8, 64, 30, 24, 72),
			SkippedOperations: []AutoMaintenanceSkip{
				{Operation: MaintenanceExpireSnapshots, Code: MaintenanceSkipRetentionWindow, Category: MaintenanceSkipRetentionWindow.Category(), Reason: "保留窗口内快照不可删除（至少保留 5 个，分支 main 保留 30 天）", Since: expireSince},
				{Operation: MaintenanceAnalyze, Code: MaintenanceSkipQueueSlotUnavailable, Category: MaintenanceSkipQueueSlotUnavailable.Category(), Reason: "统计信息重算排队中，上次执行失败后需要人工确认资源", Since: analyzeSince},
			},
			NextScheduledAt: demoTime(now, 2*time.Hour),
			Note:            "自动维护已启用，继承自 Catalog 默认策略；统计信息仍停留在 6 天前，过期快照等待保留窗口释放。",
			Evidence:        demoSnapshotEvidence("自动维护 · " + asset.Name),
		},
	}, now)
}
