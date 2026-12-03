package control

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// 本文件实现路线图 5.1.5「完整 Schema、数据契约与兼容性」的控制面领域模型。
// 约定：
//   - 全部明细都通过 GET /api/v1/assets/{id}/schema 按需返回 Record[AssetSchema]，
//     不进入 2 秒一次的 SSE 快照；
//   - 所有演示数据一律使用 origin=demo、source=内置演示目录、observedAt 为空、
//     isEstimate=true，说明口径写在每条证据的 window 里；
//   - 数据缺失一律保留零值或空集合，并配合 *_Collected 标记说明“未采集”，
//     不能把空列表伪装成“确认没有”。

// ---------------------------------------------------------------------------
// 字段定义
// ---------------------------------------------------------------------------

// SchemaColumn 是单个字段的完整定义，支持嵌套类型：
//   - STRUCT：Children 是该结构的子字段；
//   - ARRAY<T>：Children 只有一个条目，Name 固定为 "element"，Type 是元素类型；
//   - MAP<K,V>：Children 是 "key" 与 "value" 两个条目。
//
// Type 保留声明原文（例如 STRUCT<…>、MAP<STRING, STRING>），嵌套细节由 Children 表达，
// 前端按层级拍平渲染。类型、注释、默认值缺失时保持零值，由前端显示“未采集”。
type SchemaColumn struct {
	Name         string `json:"name"`
	Type         string `json:"type"`
	Comment      string `json:"comment,omitempty"`
	Nullable     bool   `json:"nullable"`
	HasDefault   bool   `json:"hasDefault"`
	DefaultValue string `json:"defaultValue,omitempty"`
	// PartitionKey 标记该列是分区字段的源列，与 SchemaLayout.PartitionFields 对应。
	PartitionKey bool `json:"partitionKey"`
	// HasStatistics 表示采集到列级统计信息；StatisticsNote 说明统计口径。
	// 统计信息本身由质量/快照步骤提供，本步骤只保留“有/无”与来源说明。
	HasStatistics  bool           `json:"hasStatistics"`
	StatisticsNote string         `json:"statisticsNote,omitempty"`
	Children       []SchemaColumn `json:"children"`
}

func schemaField(name, typeName string, nullable bool, comment string) SchemaColumn {
	return SchemaColumn{Name: name, Type: typeName, Nullable: nullable, Comment: comment, Children: []SchemaColumn{}}
}

func withChildren(column SchemaColumn, children ...SchemaColumn) SchemaColumn {
	if children == nil {
		children = []SchemaColumn{}
	}
	column.Children = children
	return column
}

func withPartitionKey(column SchemaColumn) SchemaColumn {
	column.PartitionKey = true
	return column
}

func withStatistics(column SchemaColumn, note string) SchemaColumn {
	column.HasStatistics = true
	column.StatisticsNote = note
	return column
}

// formatSchemaColumnDefinition 把列定义渲染成一行可读文本，用于变更前后值。
func formatSchemaColumnDefinition(column SchemaColumn) string {
	definition := strings.TrimSpace(column.Type + " " + nullabilityLabel(column.Nullable))
	if column.HasDefault {
		definition += " DEFAULT " + column.DefaultValue
	}
	return definition
}

func nullabilityLabel(nullable bool) string {
	if nullable {
		return "NULL"
	}
	return "NOT NULL"
}

// ---------------------------------------------------------------------------
// 约束
// ---------------------------------------------------------------------------

// SchemaConstraintKind 是路线图 5.1.5 要求的约束类型。
type SchemaConstraintKind string

const (
	ConstraintPrimaryKey SchemaConstraintKind = "primary-key"
	ConstraintForeignKey SchemaConstraintKind = "foreign-key"
	ConstraintUnique     SchemaConstraintKind = "unique"
	ConstraintCheck      SchemaConstraintKind = "check"
)

// SchemaConstraintKinds 列出全部受支持的约束类型。
func SchemaConstraintKinds() []SchemaConstraintKind {
	return []SchemaConstraintKind{ConstraintPrimaryKey, ConstraintForeignKey, ConstraintUnique, ConstraintCheck}
}

// Valid 判断约束类型是否属于受支持枚举。
func (k SchemaConstraintKind) Valid() bool {
	for _, kind := range SchemaConstraintKinds() {
		if k == kind {
			return true
		}
	}
	return false
}

// SchemaConstraint 是表级约束声明。
// Enforced 必须诚实反映引擎是否真正强制执行：Iceberg 等开放表格式通常只登记
// 主键/外键/唯一/检查约束，不负责强制；前端必须把“已声明 · 未强制”与“已强制”分开显示。
type SchemaConstraint struct {
	ID                string               `json:"id"`
	Kind              SchemaConstraintKind `json:"kind"`
	Columns           []string             `json:"columns"`
	ReferencedTable   string               `json:"referencedTable,omitempty"`
	ReferencedColumns []string             `json:"referencedColumns,omitempty"`
	Enforced          bool                 `json:"enforced"`
	// EnforcementNote 说明谁在什么时候真正校验该约束，或者为什么没有强制。
	EnforcementNote string       `json:"enforcementNote,omitempty"`
	Evidence        EvidenceMeta `json:"evidence"`
}

// SchemaConstraintBlock 是约束区块：Collected=false 表示上游没有返回约束定义，
// 此时 Items 必须为空，前端显示“未采集”，而不是“确认没有约束”。
type SchemaConstraintBlock struct {
	Collected bool               `json:"collected"`
	Items     []SchemaConstraint `json:"items"`
	Note      string             `json:"note,omitempty"`
	Evidence  EvidenceMeta       `json:"evidence"`
}

// ---------------------------------------------------------------------------
// 分区、聚簇与排序
// ---------------------------------------------------------------------------

// PartitionTransform 是分区/布局转换。
type PartitionTransform string

const (
	TransformIdentity PartitionTransform = "identity"
	TransformBucket   PartitionTransform = "bucket"
	TransformTruncate PartitionTransform = "truncate"
	TransformYear     PartitionTransform = "year"
	TransformMonth    PartitionTransform = "month"
	TransformDay      PartitionTransform = "day"
	TransformHour     PartitionTransform = "hour"
)

// PartitionTransforms 列出全部受支持的转换。
func PartitionTransforms() []PartitionTransform {
	return []PartitionTransform{
		TransformIdentity, TransformBucket, TransformTruncate,
		TransformYear, TransformMonth, TransformDay, TransformHour,
	}
}

// Valid 判断转换是否属于受支持枚举。
func (t PartitionTransform) Valid() bool {
	for _, transform := range PartitionTransforms() {
		if t == transform {
			return true
		}
	}
	return false
}

// RequiresParameter 表示该转换必须携带参数 N（bucket[N] / truncate[N]）。
func (t PartitionTransform) RequiresParameter() bool {
	return t == TransformBucket || t == TransformTruncate
}

// PartitionFieldKind 说明布局字段的角色：分区裁剪用 partition，聚簇加速用 cluster。
// 两者都可能带转换，但用途不同，不能混在一起展示。
type PartitionFieldKind string

const (
	LayoutPartition PartitionFieldKind = "partition"
	LayoutCluster   PartitionFieldKind = "cluster"
)

// Valid 判断布局角色是否属于受支持枚举。
func (k PartitionFieldKind) Valid() bool {
	return k == LayoutPartition || k == LayoutCluster
}

// PartitionField 是一个分区或聚簇布局字段。
type PartitionField struct {
	SourceColumn       string             `json:"sourceColumn"`
	Transform          PartitionTransform `json:"transform"`
	TransformParameter int                `json:"transformParameter,omitempty"`
	Kind               PartitionFieldKind `json:"kind"`
}

// SchemaSortDirection 是排序键方向。
type SchemaSortDirection string

const (
	SortAscending  SchemaSortDirection = "asc"
	SortDescending SchemaSortDirection = "desc"
)

// Valid 判断排序方向是否属于受支持枚举。
func (d SchemaSortDirection) Valid() bool {
	return d == SortAscending || d == SortDescending
}

// SchemaNullOrder 是排序键的 NULL 顺序。
type SchemaNullOrder string

const (
	NullsFirst SchemaNullOrder = "nulls-first"
	NullsLast  SchemaNullOrder = "nulls-last"
)

// Valid 判断 NULL 顺序是否属于受支持枚举。
func (n SchemaNullOrder) Valid() bool {
	return n == NullsFirst || n == NullsLast
}

// SchemaSortOrder 是一个排序键。
type SchemaSortOrder struct {
	Column    string              `json:"column"`
	Direction SchemaSortDirection `json:"direction"`
	NullOrder SchemaNullOrder     `json:"nullOrder"`
}

// SchemaLayout 是分区、聚簇与排序布局。
// Collected=false 表示上游没有返回布局定义（例如逻辑视图没有物理布局，
// 或外部目录没有暴露布局），前端显示“未采集”并展示 Note。
type SchemaLayout struct {
	Collected       bool              `json:"collected"`
	PartitionFields []PartitionField  `json:"partitionFields"`
	ClusterKeys     []string          `json:"clusterKeys"`
	SortOrders      []SchemaSortOrder `json:"sortOrders"`
	Note            string            `json:"note,omitempty"`
	Evidence        EvidenceMeta      `json:"evidence"`
}

// ---------------------------------------------------------------------------
// 版本与变更
// ---------------------------------------------------------------------------

// ContractStatus 描述某个 Schema 版本是否纳入数据契约审批。
type ContractStatus string

const (
	ContractStatusApproved   ContractStatus = "approved"
	ContractStatusPending    ContractStatus = "pending"
	ContractStatusNotCovered ContractStatus = "not-covered"
)

// ContractStatuses 列出全部契约状态。
func ContractStatuses() []ContractStatus {
	return []ContractStatus{ContractStatusApproved, ContractStatusPending, ContractStatusNotCovered}
}

// Valid 判断契约状态是否属于受支持枚举。
func (s ContractStatus) Valid() bool {
	for _, status := range ContractStatuses() {
		if s == status {
			return true
		}
	}
	return false
}

// SchemaRename 显式登记一次列重命名。
// 字段快照本身无法区分“改名”与“删除 + 新增”，因此必须在引入该版本的
// SchemaVersion.Renames 里登记；Aliased 表示是否保留旧列名别名。
type SchemaRename struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Aliased bool   `json:"aliased"`
}

// SchemaVersion 是一个 Schema 版本的完整快照与变更元数据。
// EffectiveAt 为空表示生效时间未采集；ChangeTask/ChangedBy/ChangeReason 为空表示未登记，
// 前端必须显示“未采集”而不是编造任务或人员。
type SchemaVersion struct {
	Version        string         `json:"version"`
	EffectiveAt    *time.Time     `json:"effectiveAt"`
	ChangeTask     string         `json:"changeTask"`
	ChangedBy      string         `json:"changedBy"`
	ChangeReason   string         `json:"changeReason"`
	ContractStatus ContractStatus `json:"contractStatus"`
	// DefaultsCollected 表示该版本的默认值定义是否被采集；
	// 外部目录通常不返回默认值定义，此时不能把“没采集”展示成“没有默认值”。
	DefaultsCollected bool `json:"defaultsCollected"`
	// StatisticsCollected 表示该版本的列统计信息是否已采集。
	StatisticsCollected bool           `json:"statisticsCollected"`
	Columns             []SchemaColumn `json:"columns"`
	Renames             []SchemaRename `json:"renames"`
	Evidence            EvidenceMeta   `json:"evidence"`
}

// SchemaChangeType 是路线图 5.1.5 要求的字段变更类型。
type SchemaChangeType string

const (
	SchemaChangeAddColumn    SchemaChangeType = "add-column"
	SchemaChangeDropColumn   SchemaChangeType = "drop-column"
	SchemaChangeRenameColumn SchemaChangeType = "rename-column"
	SchemaChangeWidenType    SchemaChangeType = "widen-type"
	SchemaChangeNarrowType   SchemaChangeType = "narrow-type"
	SchemaChangeNullability  SchemaChangeType = "change-nullability"
	SchemaChangeDefault      SchemaChangeType = "change-default"
)

// SchemaChangeTypes 列出全部受支持的变更类型。
func SchemaChangeTypes() []SchemaChangeType {
	return []SchemaChangeType{
		SchemaChangeAddColumn, SchemaChangeDropColumn, SchemaChangeRenameColumn,
		SchemaChangeWidenType, SchemaChangeNarrowType, SchemaChangeNullability, SchemaChangeDefault,
	}
}

// Valid 判断变更类型是否属于受支持枚举。
func (t SchemaChangeType) Valid() bool {
	for _, changeType := range SchemaChangeTypes() {
		if t == changeType {
			return true
		}
	}
	return false
}

// SchemaChange 描述一条字段变更。
//
// 字段语义：
//   - Column 是“变更后”的列名；rename-column 时 Before 记录旧列名、After 记录新列名；
//   - Before / After 是用于展示的前后值文本（类型、可空性、默认值或列名）；
//   - Nullable / BeforeNullable 只在 add-column 与 change-nullability 参与判定；
//   - HasDefault 只在 add-column 参与判定；
//   - RenameAlias 只在 rename-column 参与判定；
//   - Destructive 是判定结果，不是输入：由 ClassifySchemaChange / AssessCompatibility 回填，
//     手工构造演示数据时填写的值会被覆盖。
type SchemaChange struct {
	Type           SchemaChangeType `json:"type"`
	Column         string           `json:"column"`
	Before         string           `json:"before"`
	After          string           `json:"after"`
	Nullable       bool             `json:"nullable"`
	BeforeNullable bool             `json:"beforeNullable"`
	HasDefault     bool             `json:"hasDefault"`
	RenameAlias    bool             `json:"renameAlias"`
	Destructive    bool             `json:"destructive"`
}

// SchemaVersionDiff 是当前版本相对上一版本的差异。
// FromVersion 为空表示没有可比的上一版本（首版），此时 Changes 为空、Note 说明原因。
type SchemaVersionDiff struct {
	FromVersion string         `json:"fromVersion"`
	ToVersion   string         `json:"toVersion"`
	Changes     []SchemaChange `json:"changes"`
	Note        string         `json:"note,omitempty"`
	Evidence    EvidenceMeta   `json:"evidence"`
}

// ---------------------------------------------------------------------------
// 兼容性判定（纯函数）
// ---------------------------------------------------------------------------

// CompatibilityVerdict 是兼容性结论。
type CompatibilityVerdict string

const (
	CompatibilityFull     CompatibilityVerdict = "full"
	CompatibilityBackward CompatibilityVerdict = "backward"
	CompatibilityForward  CompatibilityVerdict = "forward"
	CompatibilityBreaking CompatibilityVerdict = "breaking"
)

// CompatibilityVerdicts 列出全部兼容性结论。
func CompatibilityVerdicts() []CompatibilityVerdict {
	return []CompatibilityVerdict{CompatibilityFull, CompatibilityBackward, CompatibilityForward, CompatibilityBreaking}
}

// Valid 判断兼容性结论是否属于受支持枚举。
func (v CompatibilityVerdict) Valid() bool {
	for _, verdict := range CompatibilityVerdicts() {
		if v == verdict {
			return true
		}
	}
	return false
}

// SchemaChangeDecision 是单条变更的兼容性判定。
//
// 方向语义固定，代码注释与前端展示必须保持一致：
//   - Backward=true 表示“新 Schema 能读旧数据”（旧数据 vs 新 Schema）；
//   - Forward=true 表示“旧 Schema 能读新数据”（新数据 vs 旧 Schema）；
//   - Destructive=true 表示至少一个方向不可读，必须走契约审批才能应用；
//   - RequiresContractApproval=true 表示即便读写可用，也需要下游确认（例如默认值变化）。
type SchemaChangeDecision struct {
	Backward                 bool
	Forward                  bool
	Destructive              bool
	RequiresContractApproval bool
	Reason                   string
}

// ClassifySchemaChange 是单条变更的判定函数，纯函数：只依赖入参，不读取时钟或外部状态。
//
// 规则表（方向见 SchemaChangeDecision 注释）：
//
//	变更类型             条件                      Backward  Forward  Destructive  需审批
//	add-column           可空或有默认值              true      true     false        false
//	add-column           非空且无默认值              false     true     true         true
//	drop-column          任意                        true      false    true         true
//	rename-column        登记别名                    true      true     false        false
//	rename-column        未登记别名                  false     false    true         true
//	widen-type           任意（如 INT→LONG）         true      false    false        false
//	narrow-type          任意                        false     true     true         true
//	change-nullability   非空 → 可空                 true      false    false        true
//	change-nullability   可空 → 非空                 false     true     true         true
//	change-default       任意                        true      true     false        true
//	未知类型             任意                        false     false    true         true
//
// 类型放宽被保守地视为“旧读取器读取新数据可能溢出”，因此不向前兼容；
// 无法证明是安全放宽的类型变化一律按收窄处理（见 classifyTypeEvolution）。
func ClassifySchemaChange(change SchemaChange) SchemaChangeDecision {
	switch change.Type {
	case SchemaChangeAddColumn:
		if change.Nullable || change.HasDefault {
			fill := "NULL"
			if change.HasDefault {
				fill = "声明的默认值"
			}
			return SchemaChangeDecision{
				Backward: true,
				Forward:  true,
				Reason: fmt.Sprintf(
					"新增列 %s（%s）：旧数据缺少该列时按%s补齐，新 Schema 可读旧数据；旧读取器忽略新列，旧 Schema 可读新数据。",
					change.Column, strings.TrimSpace(change.After), fill),
			}
		}
		return SchemaChangeDecision{
			Backward:                 false,
			Forward:                  true,
			Destructive:              true,
			RequiresContractApproval: true,
			Reason: fmt.Sprintf(
				"新增非空且无默认值的列 %s（%s）：旧数据无法满足非空约束，必须回填后才能应用；属于破坏性变更，需要契约审批。",
				change.Column, strings.TrimSpace(change.After)),
		}
	case SchemaChangeDropColumn:
		return SchemaChangeDecision{
			Backward:                 true,
			Forward:                  false,
			Destructive:              true,
			RequiresContractApproval: true,
			Reason: fmt.Sprintf(
				"删除列 %s：新写入的数据不再包含该列，旧读取器无法读取该列；属于破坏性变更，需要契约审批。",
				change.Column),
		}
	case SchemaChangeRenameColumn:
		if change.RenameAlias {
			return SchemaChangeDecision{
				Backward: true,
				Forward:  true,
				Reason: fmt.Sprintf(
					"重命名列 %s → %s 并登记别名：新旧读取器都能解析该列。",
					strings.TrimSpace(change.Before), strings.TrimSpace(change.After)),
			}
		}
		return SchemaChangeDecision{
			Backward:                 false,
			Forward:                  false,
			Destructive:              true,
			RequiresContractApproval: true,
			Reason: fmt.Sprintf(
				"重命名列 %s → %s 且未登记别名：旧读取器与旧数据都无法解析该列；属于破坏性变更，需要契约审批。",
				strings.TrimSpace(change.Before), strings.TrimSpace(change.After)),
		}
	case SchemaChangeWidenType:
		return SchemaChangeDecision{
			Backward: true,
			Forward:  false,
			Reason: fmt.Sprintf(
				"类型放宽 %s：%s → %s：旧数据可被新类型读取（向后兼容），但旧读取器读取新数据时可能溢出（不向前兼容）。",
				change.Column, strings.TrimSpace(change.Before), strings.TrimSpace(change.After)),
		}
	case SchemaChangeNarrowType:
		return SchemaChangeDecision{
			Backward:                 false,
			Forward:                  true,
			Destructive:              true,
			RequiresContractApproval: true,
			Reason: fmt.Sprintf(
				"类型收窄 %s：%s → %s：旧数据可能超出新类型范围；属于破坏性变更，需要契约审批。",
				change.Column, strings.TrimSpace(change.Before), strings.TrimSpace(change.After)),
		}
	case SchemaChangeNullability:
		if change.Nullable {
			return SchemaChangeDecision{
				Backward:                 true,
				Forward:                  false,
				RequiresContractApproval: true,
				Reason: fmt.Sprintf(
					"列 %s 由非空放宽为可空：旧数据仍可被新 Schema 读取，但旧读取器读取新数据时可能遇到 NULL，需要契约审批。",
					change.Column),
			}
		}
		return SchemaChangeDecision{
			Backward:                 false,
			Forward:                  true,
			Destructive:              true,
			RequiresContractApproval: true,
			Reason: fmt.Sprintf(
				"列 %s 由可空收紧为非空：旧数据可能包含 NULL，新 Schema 无法读取；属于破坏性变更，需要契约审批。",
				change.Column),
		}
	case SchemaChangeDefault:
		return SchemaChangeDecision{
			Backward:                 true,
			Forward:                  true,
			RequiresContractApproval: true,
			Reason: fmt.Sprintf(
				"列 %s 的默认值由 %s 变为 %s：已写入数据不受影响，但新写入记录的取值会改变，需要契约审批。",
				change.Column, defaultValueLabel(change.Before), defaultValueLabel(change.After)),
		}
	default:
		return SchemaChangeDecision{
			Backward:                 false,
			Forward:                  false,
			Destructive:              true,
			RequiresContractApproval: true,
			Reason: fmt.Sprintf(
				"无法识别的变更类型 %q：按破坏性变更处理，需要契约审批。",
				string(change.Type)),
		}
	}
}

func defaultValueLabel(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "无默认值"
	}
	return trimmed
}

// CompatibilityAssessment 是一次变更集合的兼容性结论。
//
// 方向语义：
//   - BackwardCompatible：新 Schema 能读取旧数据（old data vs new schema）；
//   - ForwardCompatible：旧 Schema 能读取新数据（new data vs old schema）；
//   - 完全兼容（full）：两个方向都成立且没有破坏性变更；
//   - 向后兼容（backward）：只有新 Schema 能读旧数据；
//   - 向前兼容（forward）：只有旧 Schema 能读新数据；
//   - 不兼容（breaking）：任一方向不可读，或存在破坏性变更。
type CompatibilityAssessment struct {
	Verdict                  CompatibilityVerdict `json:"verdict"`
	BackwardCompatible       bool                 `json:"backwardCompatible"`
	ForwardCompatible        bool                 `json:"forwardCompatible"`
	RequiresContractApproval bool                 `json:"requiresContractApproval"`
	Reasons                  []string             `json:"reasons"`
	Changes                  []SchemaChange       `json:"changes"`
	Evidence                 EvidenceMeta         `json:"evidence"`
}

// AssessCompatibility 判定一组变更的兼容性，纯函数：只依赖入参。
// 返回的 Changes 会回填 Destructive，Reasons 按输入顺序逐条给出中文理由。
func AssessCompatibility(changes []SchemaChange) CompatibilityAssessment {
	assessment := CompatibilityAssessment{
		BackwardCompatible: true,
		ForwardCompatible:  true,
		Reasons:            []string{},
		Changes:            make([]SchemaChange, len(changes)),
	}
	destructive := false
	for index, change := range changes {
		decision := ClassifySchemaChange(change)
		change.Destructive = decision.Destructive
		assessment.Changes[index] = change
		assessment.BackwardCompatible = assessment.BackwardCompatible && decision.Backward
		assessment.ForwardCompatible = assessment.ForwardCompatible && decision.Forward
		assessment.RequiresContractApproval = assessment.RequiresContractApproval || decision.RequiresContractApproval
		destructive = destructive || decision.Destructive
		if decision.Reason != "" {
			assessment.Reasons = append(assessment.Reasons, decision.Reason)
		}
	}
	assessment.Verdict = compatibilityVerdict(destructive, assessment.BackwardCompatible, assessment.ForwardCompatible)
	if len(changes) == 0 {
		assessment.Reasons = append(assessment.Reasons, "本次比较没有字段差异：新 Schema 与旧 Schema 互为兼容。")
	}
	return assessment
}

// compatibilityVerdict 由方向可读性与破坏性标记推导最终判定，顺序固定：
//  1. 任一变更被标记为破坏性 → breaking；
//  2. 两个方向都可读 → full；
//  3. 只有新 Schema 能读旧数据 → backward；
//  4. 只有旧 Schema 能读新数据 → forward；
//  5. 其余（两个方向都不可读）→ breaking。
//
// 当前规则集中所有“只有旧 Schema 能读新数据”的变更（新增非空无默认列、类型收窄）
// 都会标记为破坏性，最终回落到 breaking；forward 取值保留给后续非破坏性的单向变更，
// 并由表驱动测试直接覆盖判定函数本身。
func compatibilityVerdict(destructive, backward, forward bool) CompatibilityVerdict {
	switch {
	case destructive:
		return CompatibilityBreaking
	case backward && forward:
		return CompatibilityFull
	case backward:
		return CompatibilityBackward
	case forward:
		return CompatibilityForward
	default:
		return CompatibilityBreaking
	}
}

var (
	integerTypeRanks = map[string]int{
		"BYTE": 1, "TINYINT": 1,
		"SHORT": 2, "SMALLINT": 2,
		"INT": 3, "INTEGER": 3,
		"LONG": 4, "BIGINT": 4,
	}
	decimalTypePattern = regexp.MustCompile(`^DECIMAL\((\d+),(\d+)\)$`)
	varcharTypePattern = regexp.MustCompile(`^(?:VARCHAR|CHAR)\((\d+)\)$`)
)

// normalizeSchemaType 归一化类型文本，便于比较：去除空白并转大写。
func normalizeSchemaType(value string) string {
	return strings.ToUpper(strings.Join(strings.Fields(value), ""))
}

// classifyTypeEvolution 判断一次类型变化是放宽还是收窄。
// 只有能证明“新类型值域包含旧类型值域”的变化才算放宽：
//   - 整数类型按 BYTE/SHORT/INT/LONG 阶梯升序；
//   - FLOAT → DOUBLE；
//   - DECIMAL(P,S) 精度与小数位同时不减少；
//   - VARCHAR/CHAR 长度不减少。
//
// 其他组合（包括结构类型）无法证明安全，一律按收窄处理，避免把破坏性变更误判为兼容。
func classifyTypeEvolution(before, after string) SchemaChangeType {
	normalizedBefore := normalizeSchemaType(before)
	normalizedAfter := normalizeSchemaType(after)
	if afterRank, ok := integerTypeRanks[normalizedAfter]; ok {
		if beforeRank, ok := integerTypeRanks[normalizedBefore]; ok && afterRank > beforeRank {
			return SchemaChangeWidenType
		}
		return SchemaChangeNarrowType
	}
	if normalizedAfter == "DOUBLE" && normalizedBefore == "FLOAT" {
		return SchemaChangeWidenType
	}
	if afterPrecision, afterScale, ok := parseDecimalType(normalizedAfter); ok {
		if beforePrecision, beforeScale, ok := parseDecimalType(normalizedBefore); ok &&
			afterPrecision >= beforePrecision && afterScale >= beforeScale {
			return SchemaChangeWidenType
		}
		return SchemaChangeNarrowType
	}
	if afterLength, ok := parseVarcharType(normalizedAfter); ok {
		if beforeLength, ok := parseVarcharType(normalizedBefore); ok && afterLength >= beforeLength {
			return SchemaChangeWidenType
		}
		return SchemaChangeNarrowType
	}
	return SchemaChangeNarrowType
}

func parseDecimalType(value string) (precision, scale int, ok bool) {
	match := decimalTypePattern.FindStringSubmatch(value)
	if match == nil {
		return 0, 0, false
	}
	precision, err := strconv.Atoi(match[1])
	if err != nil {
		return 0, 0, false
	}
	scale, err = strconv.Atoi(match[2])
	if err != nil {
		return 0, 0, false
	}
	return precision, scale, true
}

func parseVarcharType(value string) (length int, ok bool) {
	match := varcharTypePattern.FindStringSubmatch(value)
	if match == nil {
		return 0, false
	}
	length, err := strconv.Atoi(match[1])
	if err != nil {
		return 0, false
	}
	return length, true
}

// ---------------------------------------------------------------------------
// 版本差异
// ---------------------------------------------------------------------------

// DiffSchemaColumns 比较两份字段快照，产出新增/删除/改名/类型/可空性/默认值变更。
//
// 重命名无法从快照推断，必须由 renames 显式登记；未登记的重命名会表现为
// “删除 + 新增”，从而被保守地判定为破坏性变更，而不是被误判为安全演进。
// 差异只覆盖顶层字段；嵌套 Children 的结构变化需要后续步骤单独登记。
func DiffSchemaColumns(previous, current []SchemaColumn, renames []SchemaRename) []SchemaChange {
	changes := make([]SchemaChange, 0)
	previousByName := make(map[string]SchemaColumn, len(previous))
	for _, column := range previous {
		previousByName[column.Name] = column
	}
	currentByName := make(map[string]SchemaColumn, len(current))
	for _, column := range current {
		currentByName[column.Name] = column
	}
	renameByCurrent := make(map[string]SchemaRename, len(renames))
	for _, rename := range renames {
		from := strings.TrimSpace(rename.From)
		to := strings.TrimSpace(rename.To)
		if from == "" || to == "" {
			continue
		}
		if _, ok := previousByName[from]; !ok {
			continue
		}
		if _, ok := currentByName[to]; !ok {
			continue
		}
		renameByCurrent[to] = SchemaRename{From: from, To: to, Aliased: rename.Aliased}
	}
	matchedPrevious := make(map[string]bool, len(previous))
	for _, column := range current {
		if rename, ok := renameByCurrent[column.Name]; ok {
			matchedPrevious[rename.From] = true
			changes = append(changes, SchemaChange{
				Type:           SchemaChangeRenameColumn,
				Column:         column.Name,
				Before:         rename.From,
				After:          column.Name,
				Nullable:       column.Nullable,
				BeforeNullable: previousByName[rename.From].Nullable,
				HasDefault:     column.HasDefault,
				RenameAlias:    rename.Aliased,
			})
			changes = append(changes, diffSchemaColumnAttributes(previousByName[rename.From], column)...)
			continue
		}
		before, ok := previousByName[column.Name]
		if !ok {
			changes = append(changes, SchemaChange{
				Type:       SchemaChangeAddColumn,
				Column:     column.Name,
				After:      formatSchemaColumnDefinition(column),
				Nullable:   column.Nullable,
				HasDefault: column.HasDefault,
			})
			continue
		}
		matchedPrevious[column.Name] = true
		changes = append(changes, diffSchemaColumnAttributes(before, column)...)
	}
	for _, column := range previous {
		if matchedPrevious[column.Name] {
			continue
		}
		changes = append(changes, SchemaChange{
			Type:           SchemaChangeDropColumn,
			Column:         column.Name,
			Before:         formatSchemaColumnDefinition(column),
			BeforeNullable: column.Nullable,
		})
	}
	return changes
}

func diffSchemaColumnAttributes(before, after SchemaColumn) []SchemaChange {
	changes := make([]SchemaChange, 0, 3)
	if normalizeSchemaType(before.Type) != normalizeSchemaType(after.Type) {
		changes = append(changes, SchemaChange{
			Type:           classifyTypeEvolution(before.Type, after.Type),
			Column:         after.Name,
			Before:         before.Type,
			After:          after.Type,
			Nullable:       after.Nullable,
			BeforeNullable: before.Nullable,
			HasDefault:     after.HasDefault,
		})
	}
	if before.Nullable != after.Nullable {
		changes = append(changes, SchemaChange{
			Type:           SchemaChangeNullability,
			Column:         after.Name,
			Before:         nullabilityLabel(before.Nullable),
			After:          nullabilityLabel(after.Nullable),
			Nullable:       after.Nullable,
			BeforeNullable: before.Nullable,
			HasDefault:     after.HasDefault,
		})
	}
	if before.HasDefault != after.HasDefault || strings.TrimSpace(before.DefaultValue) != strings.TrimSpace(after.DefaultValue) {
		changes = append(changes, SchemaChange{
			Type:           SchemaChangeDefault,
			Column:         after.Name,
			Before:         defaultValueLabel(before.DefaultValue),
			After:          defaultValueLabel(after.DefaultValue),
			Nullable:       after.Nullable,
			BeforeNullable: before.Nullable,
			HasDefault:     after.HasDefault,
		})
	}
	return changes
}

// BuildSchemaVersionDiff 计算当前版本相对上一版本的差异。
// previous 为空时说明这是首个可追溯版本，不猜测更早的差异。
func BuildSchemaVersionDiff(previous *SchemaVersion, current SchemaVersion) SchemaVersionDiff {
	diff := SchemaVersionDiff{
		ToVersion: current.Version,
		Changes:   []SchemaChange{},
	}
	if previous == nil || strings.TrimSpace(previous.Version) == "" {
		diff.Note = "当前演示目录没有更早的 Schema 版本，无法计算版本差异"
		return diff
	}
	diff.FromVersion = previous.Version
	diff.Changes = DiffSchemaColumns(previous.Columns, current.Columns, current.Renames)
	if len(diff.Changes) == 0 {
		diff.Note = fmt.Sprintf("%s 与 %s 的字段定义没有差异", previous.Version, current.Version)
	}
	return diff
}

// ---------------------------------------------------------------------------
// 数据契约
// ---------------------------------------------------------------------------

// ContractEnforceMode 是契约违反的执行模式。
type ContractEnforceMode string

const (
	ContractModeWarn       ContractEnforceMode = "warn"
	ContractModeReject     ContractEnforceMode = "reject"
	ContractModeQuarantine ContractEnforceMode = "quarantine"
)

// ContractEnforceModes 列出全部执行模式。
func ContractEnforceModes() []ContractEnforceMode {
	return []ContractEnforceMode{ContractModeWarn, ContractModeReject, ContractModeQuarantine}
}

// Valid 判断执行模式是否属于受支持枚举。
func (m ContractEnforceMode) Valid() bool {
	for _, mode := range ContractEnforceModes() {
		if m == mode {
			return true
		}
	}
	return false
}

// ContractPolicy 是数据契约的执行策略。
// SampleViolation 是脱敏后的样例违反；SampleRedaction 必须写清脱敏边界，
// 不能把真实 PII 或支付凭据放进演示数据。
type ContractPolicy struct {
	EnforceMode      ContractEnforceMode `json:"enforceMode"`
	Owner            string              `json:"owner"`
	ViolationsLast7d int                 `json:"violationsLast7d"`
	RejectedRecords  int                 `json:"rejectedRecords"`
	SampleViolation  string              `json:"sampleViolation"`
	SampleRedaction  string              `json:"sampleRedaction"`
}

// ContractViolation 是一条契约违反记录。
//
// QualityIncidentID / PipelineFailureID 是与质量事故（步骤 06）和链路失败（步骤 05/10）
// 的稳定关联标识。本步骤只保留字段与演示关联，不实现质量规则或事故闭环。
type ContractViolation struct {
	ID                string       `json:"id"`
	Rule              string       `json:"rule"`
	Column            string       `json:"column"`
	OccurredAt        *time.Time   `json:"occurredAt"`
	RecordCount       int          `json:"recordCount"`
	Sample            string       `json:"sample"`
	SampleRedacted    bool         `json:"sampleRedacted"`
	QualityIncidentID string       `json:"qualityIncidentId"`
	PipelineFailureID string       `json:"pipelineFailureId"`
	Evidence          EvidenceMeta `json:"evidence"`
}

// DataContract 是数据契约区块：Collected=false 表示上游没有返回契约定义，
// 此时策略与违反记录都不可信，前端显示“未采集”。
type DataContract struct {
	Collected  bool                `json:"collected"`
	Policy     ContractPolicy      `json:"policy"`
	Violations []ContractViolation `json:"violations"`
	Note       string              `json:"note,omitempty"`
	Evidence   EvidenceMeta        `json:"evidence"`
}

// ---------------------------------------------------------------------------
// 变更审批与弃用
// ---------------------------------------------------------------------------

// ChangeRequestStatus 是变更申请的审批状态。
type ChangeRequestStatus string

const (
	RequestPending   ChangeRequestStatus = "pending"
	RequestApproved  ChangeRequestStatus = "approved"
	RequestRejected  ChangeRequestStatus = "rejected"
	RequestWithdrawn ChangeRequestStatus = "withdrawn"
)

// ChangeRequestStatuses 列出全部审批状态。
func ChangeRequestStatuses() []ChangeRequestStatus {
	return []ChangeRequestStatus{RequestPending, RequestApproved, RequestRejected, RequestWithdrawn}
}

// Valid 判断审批状态是否属于受支持枚举。
func (s ChangeRequestStatus) Valid() bool {
	for _, status := range ChangeRequestStatuses() {
		if s == status {
			return true
		}
	}
	return false
}

// DeprecationWindow 是变更申请关联的弃用周期。
type DeprecationWindow struct {
	Start    *time.Time   `json:"start"`
	End      *time.Time   `json:"end"`
	Note     string       `json:"note,omitempty"`
	Evidence EvidenceMeta `json:"evidence"`
}

// SchemaChangeRequest 是一次 Schema 变更申请。
// DownstreamTotal=0 表示下游清单未登记，不能显示成“0 / 0 已全部确认”。
type SchemaChangeRequest struct {
	ID                      string              `json:"id"`
	Title                   string              `json:"title"`
	Requester               string              `json:"requester"`
	SubmittedAt             *time.Time          `json:"submittedAt"`
	Status                  ChangeRequestStatus `json:"status"`
	Changes                 []SchemaChange      `json:"changes"`
	DownstreamConfirmations int                 `json:"downstreamConfirmations"`
	DownstreamTotal         int                 `json:"downstreamTotal"`
	Deprecation             *DeprecationWindow  `json:"deprecation"`
	Evidence                EvidenceMeta        `json:"evidence"`
}

// SchemaChangeRequestBlock 是待审批变更区块。
type SchemaChangeRequestBlock struct {
	Collected bool                  `json:"collected"`
	Items     []SchemaChangeRequest `json:"items"`
	Note      string                `json:"note,omitempty"`
	Evidence  EvidenceMeta          `json:"evidence"`
}

// ---------------------------------------------------------------------------
// 资产 Schema 汇总
// ---------------------------------------------------------------------------

// AssetSchema 是一张表在 Schema 页签上的完整明细，由独立 GET 接口按需返回。
// 字段之间的一致性由 demoSchemas 构造与测试保证：
// History[0] 必须等于 CurrentVersion，Diff 必须能由 History[0]/History[1] 重新计算。
type AssetSchema struct {
	AssetID         string                   `json:"assetId"`
	CurrentVersion  SchemaVersion            `json:"currentVersion"`
	History         []SchemaVersion          `json:"history"`
	Diff            SchemaVersionDiff        `json:"diff"`
	Compatibility   CompatibilityAssessment  `json:"compatibility"`
	Constraints     SchemaConstraintBlock    `json:"constraints"`
	Layout          SchemaLayout             `json:"layout"`
	Contract        DataContract             `json:"contract"`
	PendingRequests SchemaChangeRequestBlock `json:"pendingRequests"`
	Note            string                   `json:"note,omitempty"`
	Evidence        EvidenceMeta             `json:"evidence"`
}

// AssetSchemaByID 按资产 ID 返回 Schema 明细；未知 ID 返回 false，由 handler 决定 404 语义。
func (s *State) AssetSchemaByID(id string) (AssetSchema, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	schema, ok := s.schemas[strings.TrimSpace(id)]
	if !ok {
		return AssetSchema{}, false
	}
	return cloneAssetSchema(schema), true
}

// ---------------------------------------------------------------------------
// 克隆
// ---------------------------------------------------------------------------

func cloneTimePtr(in *time.Time) *time.Time {
	if in == nil {
		return nil
	}
	value := *in
	return &value
}

func cloneSchemaColumn(in SchemaColumn) SchemaColumn {
	out := in
	out.Children = make([]SchemaColumn, len(in.Children))
	for index, child := range in.Children {
		out.Children[index] = cloneSchemaColumn(child)
	}
	return out
}

func cloneSchemaColumns(in []SchemaColumn) []SchemaColumn {
	out := make([]SchemaColumn, len(in))
	for index, column := range in {
		out[index] = cloneSchemaColumn(column)
	}
	return out
}

func cloneSchemaVersion(in SchemaVersion) SchemaVersion {
	out := in
	out.EffectiveAt = cloneTimePtr(in.EffectiveAt)
	out.Columns = cloneSchemaColumns(in.Columns)
	out.Renames = append([]SchemaRename{}, in.Renames...)
	return out
}

func cloneSchemaConstraint(in SchemaConstraint) SchemaConstraint {
	out := in
	out.Columns = append([]string{}, in.Columns...)
	out.ReferencedColumns = append([]string{}, in.ReferencedColumns...)
	return out
}

func cloneConstraintBlock(in SchemaConstraintBlock) SchemaConstraintBlock {
	out := in
	out.Items = make([]SchemaConstraint, len(in.Items))
	for index, constraint := range in.Items {
		out.Items[index] = cloneSchemaConstraint(constraint)
	}
	return out
}

func cloneLayout(in SchemaLayout) SchemaLayout {
	out := in
	out.PartitionFields = append([]PartitionField{}, in.PartitionFields...)
	out.ClusterKeys = append([]string{}, in.ClusterKeys...)
	out.SortOrders = append([]SchemaSortOrder{}, in.SortOrders...)
	return out
}

func cloneDataContract(in DataContract) DataContract {
	out := in
	out.Violations = make([]ContractViolation, len(in.Violations))
	for index, violation := range in.Violations {
		out.Violations[index] = violation
		out.Violations[index].OccurredAt = cloneTimePtr(violation.OccurredAt)
	}
	return out
}

func cloneChangeRequestBlock(in SchemaChangeRequestBlock) SchemaChangeRequestBlock {
	out := in
	out.Items = make([]SchemaChangeRequest, len(in.Items))
	for index, request := range in.Items {
		cloned := request
		cloned.SubmittedAt = cloneTimePtr(request.SubmittedAt)
		cloned.Changes = append([]SchemaChange{}, request.Changes...)
		if request.Deprecation != nil {
			window := *request.Deprecation
			window.Start = cloneTimePtr(request.Deprecation.Start)
			window.End = cloneTimePtr(request.Deprecation.End)
			cloned.Deprecation = &window
		}
		out.Items[index] = cloned
	}
	return out
}

func cloneAssetSchema(in AssetSchema) AssetSchema {
	out := in
	out.CurrentVersion = cloneSchemaVersion(in.CurrentVersion)
	out.History = make([]SchemaVersion, len(in.History))
	for index, version := range in.History {
		out.History[index] = cloneSchemaVersion(version)
	}
	out.Diff.Changes = append([]SchemaChange{}, in.Diff.Changes...)
	out.Compatibility.Reasons = append([]string{}, in.Compatibility.Reasons...)
	out.Compatibility.Changes = append([]SchemaChange{}, in.Compatibility.Changes...)
	out.Constraints = cloneConstraintBlock(in.Constraints)
	out.Layout = cloneLayout(in.Layout)
	out.Contract = cloneDataContract(in.Contract)
	out.PendingRequests = cloneChangeRequestBlock(in.PendingRequests)
	return out
}

// ---------------------------------------------------------------------------
// 演示数据
// ---------------------------------------------------------------------------

// demoSchemaSpec 是手工编排的单资产 Schema 明细；versions 必须按“新 → 旧”排列，
// versions[0] 是当前版本，versions[1] 是计算当前差异的上一版本。
type demoSchemaSpec struct {
	versions    []SchemaVersion
	constraints SchemaConstraintBlock
	layout      SchemaLayout
	contract    DataContract
	requests    SchemaChangeRequestBlock
	note        string
}

// demoSchemaEvidence 统一构造 Schema 区块的演示证据。
func demoSchemaEvidence(window string) EvidenceMeta {
	return demoCatalogEvidenceFor("Schema 明细 · " + window)
}

// demoSchemas 为 5 张演示表构造互不相同的 Schema 明细。
// 约束：
//   - 当前版本顶层字段名必须与资产模型 schemaFields 完全一致（顺序也一致），
//     避免概览页字段摘要与 Schema 页签互相矛盾；
//   - 所有证据块使用 demo 来源、空观测时间、isEstimate=true。
func demoSchemas(assets []Asset, now time.Time) map[string]AssetSchema {
	specs := demoSchemaSpecs(now)
	schemas := make(map[string]AssetSchema, len(assets))
	for _, asset := range assets {
		spec, ok := specs[asset.ID]
		if !ok || len(spec.versions) == 0 {
			continue
		}
		current := spec.versions[0]
		history := cloneSchemaVersions(spec.versions)
		previous := versionAt(spec.versions, 1)
		diff := BuildSchemaVersionDiff(previous, current)
		diff.Evidence = demoSchemaEvidence(fmt.Sprintf("%s 版本差异 · %s ← %s", asset.Name, current.Version, diffFromLabel(diff.FromVersion)))
		assessment := AssessCompatibility(diff.Changes)
		assessment.Evidence = demoSchemaEvidence(fmt.Sprintf("%s 兼容性判定 · %s", asset.Name, current.Version))
		schemas[asset.ID] = AssetSchema{
			AssetID:         asset.ID,
			CurrentVersion:  cloneSchemaVersion(current),
			History:         history,
			Diff:            diff,
			Compatibility:   assessment,
			Constraints:     cloneConstraintBlock(spec.constraints),
			Layout:          cloneLayout(spec.layout),
			Contract:        cloneDataContract(spec.contract),
			PendingRequests: cloneChangeRequestBlock(spec.requests),
			Note:            spec.note,
			Evidence:        demoSchemaEvidence(fmt.Sprintf("%s 完整 Schema", asset.Name)),
		}
	}
	return schemas
}

func versionAt(versions []SchemaVersion, index int) *SchemaVersion {
	if index < 0 || index >= len(versions) {
		return nil
	}
	version := versions[index]
	return &version
}

func cloneSchemaVersions(in []SchemaVersion) []SchemaVersion {
	out := make([]SchemaVersion, len(in))
	for index, version := range in {
		out[index] = cloneSchemaVersion(version)
	}
	return out
}

func diffFromLabel(fromVersion string) string {
	if strings.TrimSpace(fromVersion) == "" {
		return "首版"
	}
	return fromVersion
}

func demoSchemaSpecs(now time.Time) map[string]demoSchemaSpec {
	return map[string]demoSchemaSpec{
		"orders":    demoOrdersSchema(now),
		"events":    demoEventsSchema(now),
		"inventory": demoInventorySchema(now),
		"payment":   demoPaymentSchema(now),
		"customer":  demoCustomerSchema(now),
	}
}

func demoOrdersSchema(now time.Time) demoSchemaSpec {
	currentColumns := []SchemaColumn{
		withStatistics(schemaField("order_id", "LONG", false, "订单主键"), "null 比例 0 · distinct 约 18.42 亿（演示统计）"),
		withPartitionKey(withStatistics(schemaField("event_time", "TIMESTAMPTZ", false, "事件时间"), "按天分区 · 最近提交 4 秒前（演示）")),
		withPartitionKey(schemaField("customer_id", "LONG", true, "下单客户")),
		schemaField("warehouse_id", "LONG", true, "履约仓"),
		withChildren(
			schemaField("payload", "STRUCT<…>", true, "订单明细结构"),
			schemaField("channel", "STRING", true, "下单渠道"),
			schemaField("total_amount", "DECIMAL(18,2)", false, "订单总金额"),
			withChildren(
				schemaField("items", "ARRAY<STRUCT<item_id STRING, qty INT>>", true, "订单明细行"),
				withChildren(
					schemaField("element", "STRUCT<item_id STRING, qty INT>", false, "数组元素"),
					schemaField("item_id", "STRING", false, "商品编码"),
					schemaField("qty", "INT", false, "购买数量"),
				),
			),
		),
	}
	withWarehouse := cloneSchemaColumns(currentColumns)
	withoutWarehouse := omitSchemaColumns(currentColumns, "warehouse_id")
	withoutWarehouseOrPayload := omitSchemaColumns(currentColumns, "warehouse_id", "payload")
	return demoSchemaSpec{
		versions: []SchemaVersion{
			{
				Version:             "v18",
				EffectiveAt:         demoTime(now, -3*time.Hour),
				ChangeTask:          "job-orders-schema-apply-20261203-1145",
				ChangedBy:           "李明",
				ChangeReason:        "新增 warehouse_id，用于履约仓分派分析",
				ContractStatus:      ContractStatusApproved,
				DefaultsCollected:   true,
				StatisticsCollected: true,
				Columns:             withWarehouse,
				Renames:             []SchemaRename{},
				Evidence:            demoSchemaEvidence("fact_orders v18 字段快照"),
			},
			{
				Version:             "v17",
				EffectiveAt:         demoTime(now, -9*24*time.Hour),
				ChangeTask:          "job-orders-schema-apply-20261124-0200",
				ChangedBy:           "李明",
				ChangeReason:        "payload 增加 items 数组，支持订单行明细",
				ContractStatus:      ContractStatusApproved,
				DefaultsCollected:   true,
				StatisticsCollected: true,
				Columns:             withoutWarehouse,
				Renames:             []SchemaRename{},
				Evidence:            demoSchemaEvidence("fact_orders v17 字段快照"),
			},
			{
				Version:             "v16",
				EffectiveAt:         demoTime(now, -240*24*time.Hour),
				ChangeTask:          "job-orders-bootstrap-20260407-0100",
				ChangedBy:           "数据平台 · 订单链路值班组",
				ChangeReason:        "创建 fact_orders 并写入首批订单数据",
				ContractStatus:      ContractStatusApproved,
				DefaultsCollected:   true,
				StatisticsCollected: true,
				Columns:             withoutWarehouseOrPayload,
				Renames:             []SchemaRename{},
				Evidence:            demoSchemaEvidence("fact_orders v16 字段快照"),
			},
		},
		constraints: SchemaConstraintBlock{
			Collected: true,
			Items: []SchemaConstraint{
				{
					ID:              "pk-fact-orders",
					Kind:            ConstraintPrimaryKey,
					Columns:         []string{"order_id"},
					Enforced:        true,
					EnforcementNote: "目录登记主键；写入链路按 order_id 去重（演示说明）",
					Evidence:        demoSchemaEvidence("fact_orders 主键约束"),
				},
				{
					ID:                "fk-fact-orders-customer",
					Kind:              ConstraintForeignKey,
					Columns:           []string{"customer_id"},
					ReferencedTable:   "lakeview.ads.customer_360",
					ReferencedColumns: []string{"customer_id"},
					Enforced:          false,
					EnforcementNote:   "仅登记引用关系，Iceberg 不强制外键；当前由入湖链路在应用侧校验",
					Evidence:          demoSchemaEvidence("fact_orders 外键约束"),
				},
			},
			Evidence: demoSchemaEvidence("fact_orders 约束集合"),
		},
		layout: SchemaLayout{
			Collected: true,
			PartitionFields: []PartitionField{
				{SourceColumn: "event_time", Transform: TransformDay, Kind: LayoutPartition},
				{SourceColumn: "customer_id", Transform: TransformBucket, TransformParameter: 16, Kind: LayoutPartition},
			},
			ClusterKeys: []string{"warehouse_id"},
			SortOrders: []SchemaSortOrder{
				{Column: "event_time", Direction: SortDescending, NullOrder: NullsLast},
			},
			Evidence: demoSchemaEvidence("fact_orders 分区与布局"),
		},
		contract: DataContract{
			Collected: true,
			Policy: ContractPolicy{
				EnforceMode:      ContractModeReject,
				Owner:            "李明（交易数据域负责人）",
				ViolationsLast7d: 0,
				RejectedRecords:  0,
				SampleViolation:  "",
				SampleRedaction:  "最近 7 天没有契约违反记录，因此没有样例可展示（演示目录）",
			},
			Violations: []ContractViolation{},
			Note:       "演示目录登记 0 条违反；真实拒绝次数需要步骤 06 的质量与链路证据",
			Evidence:   demoSchemaEvidence("fact_orders 数据契约"),
		},
		requests: SchemaChangeRequestBlock{
			Collected: true,
			Items:     []SchemaChangeRequest{},
			Note:      "演示目录未登记待审批变更",
			Evidence:  demoSchemaEvidence("fact_orders 变更审批"),
		},
	}
}

func demoEventsSchema(now time.Time) demoSchemaSpec {
	currentColumns := []SchemaColumn{
		withStatistics(schemaField("event_id", "STRING", false, "事件主键"), "distinct 约 96.18 亿（演示统计）"),
		withPartitionKey(withStatistics(schemaField("event_time", "TIMESTAMPTZ", false, "事件时间"), "按小时分区（演示）")),
		schemaField("user_id", "LONG", false, "匿名用户标识"),
		schemaField("page_url", "STRING", true, "页面地址"),
		withChildren(
			schemaField("device", "STRUCT<…>", true, "设备信息"),
			schemaField("os", "STRING", true, "操作系统"),
			schemaField("app", "STRING", true, "应用标识"),
			schemaField("app_version", "STRING", true, "应用版本"),
		),
		withChildren(
			schemaField("properties", "MAP<STRING, STRING>", true, "自定义属性"),
			schemaField("key", "STRING", false, "属性键"),
			schemaField("value", "STRING", true, "属性值"),
		),
	}
	withoutProperties := omitSchemaColumns(currentColumns, "properties")
	withoutPageURL := omitSchemaColumns(currentColumns, "page_url", "properties")
	return demoSchemaSpec{
		versions: []SchemaVersion{
			{
				Version:             "v23",
				EffectiveAt:         demoTime(now, -40*time.Minute),
				ChangeTask:          "job-events-schema-apply-20261203-1501",
				ChangedBy:           "陈然",
				ChangeReason:        "新增 properties MAP，承载埋点自定义属性",
				ContractStatus:      ContractStatusApproved,
				DefaultsCollected:   true,
				StatisticsCollected: false,
				Columns:             cloneSchemaColumns(currentColumns),
				Renames:             []SchemaRename{},
				Evidence:            demoSchemaEvidence("user_events v23 字段快照"),
			},
			{
				Version:             "v22",
				EffectiveAt:         demoTime(now, -6*24*time.Hour),
				ChangeTask:          "job-events-schema-apply-20261127-1400",
				ChangedBy:           "",
				ChangeReason:        "新增 page_url，记录事件发生的页面地址",
				ContractStatus:      ContractStatusPending,
				DefaultsCollected:   true,
				StatisticsCollected: false,
				Columns:             withoutProperties,
				Renames:             []SchemaRename{},
				Evidence:            demoSchemaEvidence("user_events v22 字段快照"),
			},
			{
				Version:             "v21",
				EffectiveAt:         demoTime(now, -60*24*time.Hour),
				ChangeTask:          "job-events-schema-apply-20261004-0900",
				ChangedBy:           "",
				ChangeReason:        "",
				ContractStatus:      ContractStatusNotCovered,
				DefaultsCollected:   true,
				StatisticsCollected: false,
				Columns:             withoutPageURL,
				Renames:             []SchemaRename{},
				Evidence:            demoSchemaEvidence("user_events v21 字段快照"),
			},
		},
		constraints: SchemaConstraintBlock{
			Collected: true,
			Items: []SchemaConstraint{
				{
					ID:              "uq-user-events-event-id",
					Kind:            ConstraintUnique,
					Columns:         []string{"event_id"},
					Enforced:        false,
					EnforcementNote: "外部表只登记唯一性声明；Kafka 写入链路没有去重，重复事件由下游查询自行处理",
					Evidence:        demoSchemaEvidence("user_events 唯一约束"),
				},
			},
			Evidence: demoSchemaEvidence("user_events 约束集合"),
		},
		layout: SchemaLayout{
			Collected: true,
			PartitionFields: []PartitionField{
				{SourceColumn: "event_time", Transform: TransformHour, Kind: LayoutPartition},
				{SourceColumn: "user_id", Transform: TransformBucket, TransformParameter: 8, Kind: LayoutCluster},
			},
			ClusterKeys: []string{"user_id"},
			SortOrders:  []SchemaSortOrder{},
			Evidence:    demoSchemaEvidence("user_events 分区与布局"),
		},
		contract: DataContract{
			Collected: true,
			Policy: ContractPolicy{
				EnforceMode:      ContractModeWarn,
				Owner:            "陈然（用户增长域负责人）",
				ViolationsLast7d: 3,
				RejectedRecords:  0,
				SampleViolation:  "device.os 缺失 3 条 · 样例 app=***（已脱敏）",
				SampleRedaction:  "仅保留应用标识平台段，用户标识与页面 URL 已移除",
			},
			Violations: []ContractViolation{
				{
					ID:                "cv-user-events-device-os",
					Rule:              "required(device.os)",
					Column:            "device.os",
					OccurredAt:        demoTime(now, -2*24*time.Hour),
					RecordCount:       3,
					Sample:            "device = {app: ***, os: null}",
					SampleRedacted:    true,
					QualityIncidentID: "",
					PipelineFailureID: "",
					Evidence:          demoSchemaEvidence("user_events 契约违反记录"),
				},
			},
			Note:     "warn 模式仅记录不拒绝；质量事故与链路失败仍未关联（步骤 06 提供）",
			Evidence: demoSchemaEvidence("user_events 数据契约"),
		},
		requests: SchemaChangeRequestBlock{
			Collected: true,
			Items: []SchemaChangeRequest{
				normalizeDemoRequest(SchemaChangeRequest{
					ID:          "scr-user-events-page-url-required",
					Title:       "将 page_url 收紧为非空以支持页面级漏斗",
					Requester:   "增长平台 · 埋点治理组",
					SubmittedAt: demoTime(now, -26*time.Hour),
					Status:      RequestPending,
					Changes: []SchemaChange{
						{
							Type:           SchemaChangeNullability,
							Column:         "page_url",
							Before:         "NULL",
							After:          "NOT NULL",
							Nullable:       false,
							BeforeNullable: true,
						},
					},
					DownstreamConfirmations: 0,
					DownstreamTotal:         2,
					Evidence:                demoSchemaEvidence("user_events 变更申请"),
				}),
			},
			Note:     "下游确认 0 / 2，尚未进入审批",
			Evidence: demoSchemaEvidence("user_events 变更审批"),
		},
	}
}

func demoInventorySchema(now time.Time) demoSchemaSpec {
	currentColumns := []SchemaColumn{
		schemaField("sku_id", "STRING", false, "商品编码"),
		withPartitionKey(schemaField("warehouse_id", "LONG", false, "仓库编号")),
		schemaField("on_hand", "LONG", false, "在库数量"),
		schemaField("reserved", "LONG", true, "锁定数量"),
		schemaField("updated_at", "TIMESTAMPTZ", true, "库存更新时间"),
	}
	previousColumns := replaceSchemaColumnType(cloneSchemaColumns(currentColumns), "on_hand", "INT")
	oldestColumns := omitSchemaColumns(previousColumns, "updated_at")
	return demoSchemaSpec{
		versions: []SchemaVersion{
			{
				Version:             "v7",
				EffectiveAt:         demoTime(now, -12*time.Minute),
				ChangeTask:          "",
				ChangedBy:           "",
				ChangeReason:        "外部目录同步：on_hand 提升为 LONG",
				ContractStatus:      ContractStatusNotCovered,
				DefaultsCollected:   false,
				StatisticsCollected: false,
				Columns:             cloneSchemaColumns(currentColumns),
				Renames:             []SchemaRename{},
				Evidence:            demoSchemaEvidence("inventory_snapshot v7 字段快照"),
			},
			{
				Version:             "v6",
				EffectiveAt:         demoTime(now, -45*24*time.Hour),
				ChangeTask:          "",
				ChangedBy:           "",
				ChangeReason:        "",
				ContractStatus:      ContractStatusNotCovered,
				DefaultsCollected:   false,
				StatisticsCollected: false,
				Columns:             previousColumns,
				Renames:             []SchemaRename{},
				Evidence:            demoSchemaEvidence("inventory_snapshot v6 字段快照"),
			},
			{
				Version:             "v5",
				EffectiveAt:         demoTime(now, -120*24*time.Hour),
				ChangeTask:          "",
				ChangedBy:           "",
				ChangeReason:        "",
				ContractStatus:      ContractStatusNotCovered,
				DefaultsCollected:   false,
				StatisticsCollected: false,
				Columns:             oldestColumns,
				Renames:             []SchemaRename{},
				Evidence:            demoSchemaEvidence("inventory_snapshot v5 字段快照"),
			},
		},
		constraints: SchemaConstraintBlock{
			Collected: false,
			Items:     []SchemaConstraint{},
			Note:      "外部 Iceberg REST 目录没有返回约束定义，本步骤不推断主键或唯一性",
			Evidence:  demoSchemaEvidence("inventory_snapshot 约束集合"),
		},
		layout: SchemaLayout{
			Collected: true,
			PartitionFields: []PartitionField{
				{SourceColumn: "warehouse_id", Transform: TransformIdentity, Kind: LayoutPartition},
				{SourceColumn: "sku_id", Transform: TransformBucket, TransformParameter: 32, Kind: LayoutPartition},
			},
			ClusterKeys: []string{},
			SortOrders:  []SchemaSortOrder{},
			Evidence:    demoSchemaEvidence("inventory_snapshot 分区与布局"),
		},
		contract: DataContract{
			Collected:  false,
			Policy:     ContractPolicy{},
			Violations: []ContractViolation{},
			Note:       "外部目录未返回数据契约，本步骤不推断执行模式与违反记录",
			Evidence:   demoSchemaEvidence("inventory_snapshot 数据契约"),
		},
		requests: SchemaChangeRequestBlock{
			Collected: false,
			Items:     []SchemaChangeRequest{},
			Note:      "外部目录未返回变更申请，本步骤不推断审批状态",
			Evidence:  demoSchemaEvidence("inventory_snapshot 变更审批"),
		},
		note: "Schema 来自外部 Iceberg REST 目录的演示快照；创建时间、变更人、默认值与列统计由外部系统持有，当前未采集。",
	}
}

func demoPaymentSchema(now time.Time) demoSchemaSpec {
	currentColumns := []SchemaColumn{
		withStatistics(schemaField("payment_id", "STRING", false, "支付单号"), "distinct 约 12.68 亿（演示统计）"),
		schemaField("order_id", "LONG", false, "关联订单"),
		withPartitionKey(schemaField("settled_at", "TIMESTAMPTZ", false, "清算时间")),
		schemaField("amount", "DECIMAL(18,2)", false, "清算金额"),
		withPartitionKey(schemaField("currency", "STRING", false, "币种")),
		schemaField("channel", "STRING", true, "支付渠道"),
	}
	withoutChannel := omitSchemaColumns(currentColumns, "channel")
	narrowAmount := replaceSchemaColumnType(cloneSchemaColumns(withoutChannel), "amount", "DECIMAL(12,2)")
	return demoSchemaSpec{
		versions: []SchemaVersion{
			{
				Version:             "v31",
				EffectiveAt:         demoTime(now, -25*time.Minute),
				ChangeTask:          "job-payment-schema-apply-20261203-1517",
				ChangedBy:           "林可",
				ChangeReason:        "补充 channel 字段，支持渠道成本分摊",
				ContractStatus:      ContractStatusApproved,
				DefaultsCollected:   true,
				StatisticsCollected: false,
				Columns:             cloneSchemaColumns(currentColumns),
				Renames:             []SchemaRename{},
				Evidence:            demoSchemaEvidence("payment_wide v31 字段快照"),
			},
			{
				Version:             "v30",
				EffectiveAt:         demoTime(now, -12*24*time.Hour),
				ChangeTask:          "job-payment-schema-apply-20261121-0200",
				ChangedBy:           "林可",
				ChangeReason:        "amount 精度从 DECIMAL(12,2) 提升到 DECIMAL(18,2)",
				ContractStatus:      ContractStatusApproved,
				DefaultsCollected:   true,
				StatisticsCollected: false,
				Columns:             withoutChannel,
				Renames:             []SchemaRename{},
				Evidence:            demoSchemaEvidence("payment_wide v30 字段快照"),
			},
			{
				Version:             "v29",
				EffectiveAt:         demoTime(now, -90*24*time.Hour),
				ChangeTask:          "job-payment-schema-apply-20260904-0200",
				ChangedBy:           "何清",
				ChangeReason:        "创建支付清结算宽表",
				ContractStatus:      ContractStatusNotCovered,
				DefaultsCollected:   true,
				StatisticsCollected: false,
				Columns:             narrowAmount,
				Renames:             []SchemaRename{},
				Evidence:            demoSchemaEvidence("payment_wide v29 字段快照"),
			},
		},
		constraints: SchemaConstraintBlock{
			Collected: true,
			Items: []SchemaConstraint{
				{
					ID:              "pk-payment-wide",
					Kind:            ConstraintPrimaryKey,
					Columns:         []string{"payment_id"},
					Enforced:        true,
					EnforcementNote: "物化视图按 payment_id 唯一输出（演示说明）",
					Evidence:        demoSchemaEvidence("payment_wide 主键约束"),
				},
				{
					ID:              "ck-payment-amount",
					Kind:            ConstraintCheck,
					Columns:         []string{"amount"},
					Enforced:        false,
					EnforcementNote: "检查约束只登记表达式 amount >= 0，物化视图不执行约束校验",
					Evidence:        demoSchemaEvidence("payment_wide 检查约束"),
				},
			},
			Evidence: demoSchemaEvidence("payment_wide 约束集合"),
		},
		layout: SchemaLayout{
			Collected: true,
			PartitionFields: []PartitionField{
				{SourceColumn: "settled_at", Transform: TransformMonth, Kind: LayoutPartition},
				{SourceColumn: "currency", Transform: TransformIdentity, Kind: LayoutCluster},
			},
			ClusterKeys: []string{"currency"},
			SortOrders: []SchemaSortOrder{
				{Column: "settled_at", Direction: SortDescending, NullOrder: NullsLast},
			},
			Evidence: demoSchemaEvidence("payment_wide 分区与布局"),
		},
		contract: DataContract{
			Collected: true,
			Policy: ContractPolicy{
				EnforceMode:      ContractModeReject,
				Owner:            "林可（财务域数据管家）",
				ViolationsLast7d: 128,
				RejectedRecords:  96,
				SampleViolation:  "channel IS NULL 共 128 条 · 样例 PAY-2026***-8841（已脱敏）",
				SampleRedaction:  "支付单号中段脱敏，移除客户标识、卡号与金额明细；样例仅用于说明违反形态",
			},
			Violations: []ContractViolation{
				{
					ID:                "cv-payment-channel-null",
					Rule:              "not-null(channel)",
					Column:            "channel",
					OccurredAt:        demoTime(now, -5*24*time.Hour),
					RecordCount:       128,
					Sample:            "PAY-2026***-8841 · channel = NULL",
					SampleRedacted:    true,
					QualityIncidentID: "qi-payment-channel-null-20261128",
					PipelineFailureID: "pl-payment-failure-20261128",
					Evidence:          demoSchemaEvidence("payment_wide 契约违反记录"),
				},
			},
			Note:     "reject 模式拒绝了 96 条记录，其余 32 条由 warn 窗口保留；关联 ID 指向演示用质量事故与链路失败标识",
			Evidence: demoSchemaEvidence("payment_wide 数据契约"),
		},
		requests: SchemaChangeRequestBlock{
			Collected: true,
			Items: []SchemaChangeRequest{
				normalizeDemoRequest(SchemaChangeRequest{
					ID:          "scr-payment-fee-amount",
					Title:       "新增 fee_amount 非空列以支持渠道成本分摊",
					Requester:   "财务数据平台 · 结算链路",
					SubmittedAt: demoTime(now, -2*24*time.Hour),
					Status:      RequestPending,
					Changes: []SchemaChange{
						{
							Type:     SchemaChangeAddColumn,
							Column:   "fee_amount",
							After:    "DECIMAL(18,2) NOT NULL",
							Nullable: false,
						},
					},
					DownstreamConfirmations: 1,
					DownstreamTotal:         3,
					Evidence:                demoSchemaEvidence("payment_wide 变更申请"),
				}),
			},
			Note:     "新增非空列需要历史数据回填与 3 个下游确认，当前 1 / 3",
			Evidence: demoSchemaEvidence("payment_wide 变更审批"),
		},
	}
}

func demoCustomerSchema(now time.Time) demoSchemaSpec {
	currentColumns := []SchemaColumn{
		withStatistics(schemaField("customer_id", "LONG", false, "客户主键"), "null 比例 0（演示统计）"),
		schemaField("membership_tier", "STRING", true, "会员等级"),
		schemaField("lifetime_value", "DECIMAL(18,2)", true, "生命周期价值"),
		schemaField("last_seen_at", "TIMESTAMPTZ", true, "最近活跃时间"),
		schemaField("tags", "LIST<STRING>", true, "客户标签"),
	}
	previousColumns := []SchemaColumn{
		schemaField("customer_id", "LONG", false, "客户主键"),
		schemaField("tier", "STRING", true, "会员等级"),
		schemaField("email_hash", "STRING", true, "邮箱哈希"),
		schemaField("lifetime_value", "DECIMAL(18,2)", true, "生命周期价值"),
		schemaField("last_seen_at", "TIMESTAMPTZ", true, "最近活跃时间"),
		schemaField("tags", "LIST<STRING>", true, "客户标签"),
	}
	oldestColumns := omitSchemaColumns(cloneSchemaColumns(previousColumns), "tags")
	return demoSchemaSpec{
		versions: []SchemaVersion{
			{
				Version:             "v12",
				EffectiveAt:         demoTime(now, -14*24*time.Hour),
				ChangeTask:          "job-customer-schema-apply-20261119-0300",
				ChangedBy:           "顾言",
				ChangeReason:        "停用 email_hash，并把 tier 改名为 membership_tier 以对齐替代资产",
				ContractStatus:      ContractStatusPending,
				DefaultsCollected:   true,
				StatisticsCollected: false,
				Columns:             cloneSchemaColumns(currentColumns),
				Renames: []SchemaRename{
					{From: "tier", To: "membership_tier", Aliased: false},
				},
				Evidence: demoSchemaEvidence("customer_360 v12 字段快照"),
			},
			{
				Version:             "v11",
				EffectiveAt:         demoTime(now, -60*24*time.Hour),
				ChangeTask:          "job-customer-schema-apply-20261004-0300",
				ChangedBy:           "顾言",
				ChangeReason:        "新增 tags 客户标签",
				ContractStatus:      ContractStatusApproved,
				DefaultsCollected:   true,
				StatisticsCollected: false,
				Columns:             cloneSchemaColumns(previousColumns),
				Renames:             []SchemaRename{},
				Evidence:            demoSchemaEvidence("customer_360 v11 字段快照"),
			},
			{
				Version:             "v10",
				EffectiveAt:         demoTime(now, -200*24*time.Hour),
				ChangeTask:          "job-customer-bootstrap-20260517-0300",
				ChangedBy:           "沈悦",
				ChangeReason:        "创建 customer_360 视图",
				ContractStatus:      ContractStatusNotCovered,
				DefaultsCollected:   true,
				StatisticsCollected: false,
				Columns:             oldestColumns,
				Renames:             []SchemaRename{},
				Evidence:            demoSchemaEvidence("customer_360 v10 字段快照"),
			},
		},
		constraints: SchemaConstraintBlock{
			Collected: true,
			Items: []SchemaConstraint{
				{
					ID:              "uq-customer-360-customer-id",
					Kind:            ConstraintUnique,
					Columns:         []string{"customer_id"},
					Enforced:        false,
					EnforcementNote: "逻辑视图只声明唯一性，查询引擎不强制；唯一性由上游 customer_360_v2 保证",
					Evidence:        demoSchemaEvidence("customer_360 唯一约束"),
				},
			},
			Evidence: demoSchemaEvidence("customer_360 约束集合"),
		},
		layout: SchemaLayout{
			Collected:       false,
			PartitionFields: []PartitionField{},
			ClusterKeys:     []string{},
			SortOrders:      []SchemaSortOrder{},
			Note:            "customer_360 是逻辑视图，不物理存储数据，没有分区、聚簇或排序布局",
			Evidence:        demoSchemaEvidence("customer_360 分区与布局"),
		},
		contract: DataContract{
			Collected: true,
			Policy: ContractPolicy{
				EnforceMode:      ContractModeWarn,
				Owner:            "顾言（客户域数据管家）",
				ViolationsLast7d: 12,
				RejectedRecords:  0,
				SampleViolation:  "membership_tier 为空 12 条 · 样例 customer=***（已脱敏）",
				SampleRedaction:  "客户标识替换为 ***，不含邮箱、手机号或订单明细",
			},
			Violations: []ContractViolation{
				{
					ID:                "cv-customer-360-tier-null",
					Rule:              "not-null(membership_tier)",
					Column:            "membership_tier",
					OccurredAt:        demoTime(now, -7*24*time.Hour),
					RecordCount:       12,
					Sample:            "customer_id = *** · membership_tier = NULL",
					SampleRedacted:    true,
					QualityIncidentID: "",
					PipelineFailureID: "",
					Evidence:          demoSchemaEvidence("customer_360 契约违反记录"),
				},
			},
			Note:     "warn 模式仅记录；与质量事故、链路失败的关联 ID 留空，等待步骤 06 建立",
			Evidence: demoSchemaEvidence("customer_360 数据契约"),
		},
		requests: SchemaChangeRequestBlock{
			Collected: true,
			Items: []SchemaChangeRequest{
				normalizeDemoRequest(SchemaChangeRequest{
					ID:          "scr-customer-retire",
					Title:       "按迁移计划下线 customer_360，并停止新增下游依赖",
					Requester:   "客户数据域 · 沈悦",
					SubmittedAt: demoTime(now, -30*24*time.Hour),
					Status:      RequestPending,
					Changes: []SchemaChange{
						{
							Type:     SchemaChangeDropColumn,
							Column:   "membership_tier",
							Before:   "STRING NULL",
							Nullable: true,
						},
					},
					DownstreamConfirmations: 2,
					DownstreamTotal:         5,
					Deprecation: &DeprecationWindow{
						Start:    demoTime(now, -30*24*time.Hour),
						End:      demoTime(now, 60*24*time.Hour),
						Note:     "迁移窗口内保持只读，到期后下线并由 customer_360_v2 替代",
						Evidence: demoSchemaEvidence("customer_360 弃用周期"),
					},
					Evidence: demoSchemaEvidence("customer_360 变更申请"),
				}),
			},
			Note:     "下游确认 2 / 5，弃用周期自登记日起 90 天",
			Evidence: demoSchemaEvidence("customer_360 变更审批"),
		},
	}
}

// normalizeDemoRequest 用兼容性判定回填请求内变更的 Destructive 标记，
// 避免手工数据与判定规则脱节。
func normalizeDemoRequest(request SchemaChangeRequest) SchemaChangeRequest {
	assessment := AssessCompatibility(request.Changes)
	request.Changes = assessment.Changes
	if request.Changes == nil {
		request.Changes = []SchemaChange{}
	}
	return request
}

func omitSchemaColumns(columns []SchemaColumn, names ...string) []SchemaColumn {
	omitted := make(map[string]bool, len(names))
	for _, name := range names {
		omitted[name] = true
	}
	filtered := make([]SchemaColumn, 0, len(columns))
	for _, column := range columns {
		if omitted[column.Name] {
			continue
		}
		filtered = append(filtered, cloneSchemaColumn(column))
	}
	return filtered
}

func replaceSchemaColumnType(columns []SchemaColumn, name, typeName string) []SchemaColumn {
	replaced := make([]SchemaColumn, len(columns))
	for index, column := range columns {
		replaced[index] = cloneSchemaColumn(column)
		if replaced[index].Name == name {
			replaced[index].Type = typeName
		}
	}
	return replaced
}
