package control

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// 步骤 21 · 语义层、指标层与认证指标（路线图 5.1.7、7.1、8）。
//
// 本文件提供三组按需接口的数据模型与演示数据，三者都不进入 2 秒一次的 SSE 快照：
//   - GET /api/v1/semantics/metrics       → Collection[MetricDefinitionSummary]
//   - GET /api/v1/semantics/metrics/{id}  → Record[MetricDefinitionDetail]
//   - GET /api/v1/assets/{id}/semantics   → Record[AssetSemantics]
//
// 语义边界（路线图 3.1 / 3.3 / 5.1.7 / 7.2 / 12.6）：
//   - 证据先于结论：全部数据来自内置语义演示数据，origin=demo、observedAt 为空、
//     isEstimate=true；未采集的验证样本显示「未采集」，不得编造成已验证问题；
//   - 认证状态是定义而不是验证结果：certified 只说明指标定义经过业务与数据 Owner 评审，
//     不代表当期数值已与账单或业务系统核对；
//   - 只有同时具备问题、SQL、验证人与验证时间的自然语言问题才算「已验证」；
//   - fan-out 与防重复计数规则必须显式披露：一对多 / 多对多关系在连接明细后聚合时
//     必须先去重，标记风险时还必须给出处理方式；
//   - 「口径是否唯一」必须能被回答：存在历史冲突时给出冲突说明、采纳口径与采纳理由，
//     未决时把 GrainUnique 置为 false 并写明原因，而不是假装口径已统一；
//   - 不建立独立 AI 页面（路线图 7.2）：Agent 只在指标消费者里登记标识与类型，
//     模型 / Agent / 调用量 / 敏感暴露 / Trace 等治理细节留给步骤 22。

// ---------------------------------------------------------------------------
// 常量
// ---------------------------------------------------------------------------

const (
	// SemanticsDemoSource 是本步骤全部演示数据的固定来源标签。
	SemanticsDemoSource = "内置语义演示数据"
	// SemanticsCertificationNote 说明认证状态的语义边界。
	SemanticsCertificationNote = "认证状态描述指标定义是否经过业务与数据 Owner 评审，不代表该指标在当前数据上已被验证；数值验证必须另行采集。"
	// SemanticsVerificationNote 说明已验证样本的判定条件。
	SemanticsVerificationNote = "只有同时登记问题、SQL、验证人与验证时间的自然语言问题才算已验证；未采集时显示未采集，不编造样本。"
	// SemanticsFanOutNote 说明 fan-out 标记的含义。
	SemanticsFanOutNote = "一对多与多对多关系在连接到事实明细后聚合时必须先去重；fan-out 标记表示当前指标依赖了会被放大的连接。"
	// SemanticsAgentScopeNote 说明本步骤对 Agent 消费者的处理边界。
	SemanticsAgentScopeNote = "本步骤只登记指标被哪些 Agent 消费；Agent 的模型、调用量、Token、敏感暴露与执行 Trace 治理属于步骤 22。"
	// SemanticsAssetNotModeledReason 说明资产尚未纳入语义层时的原因。
	SemanticsAssetNotModeledReason = "该资产尚未纳入内置演示语义模型：语义层当前只覆盖 fact_orders、payment_wide、customer_360 与 inventory_snapshot。"
)

// ---------------------------------------------------------------------------
// 枚举
// ---------------------------------------------------------------------------

// MetricCertification 是指标定义的认证状态。它是定义状态，不是验证结果。
type MetricCertification string

const (
	MetricCertificationCertified     MetricCertification = "certified"
	MetricCertificationDraft         MetricCertification = "draft"
	MetricCertificationDeprecated    MetricCertification = "deprecated"
	MetricCertificationPendingReview MetricCertification = "pending-review"
)

// MetricCertifications 按展示顺序列出全部认证状态。
func MetricCertifications() []MetricCertification {
	return []MetricCertification{
		MetricCertificationCertified,
		MetricCertificationDraft,
		MetricCertificationDeprecated,
		MetricCertificationPendingReview,
	}
}

// Valid 判断认证状态是否属于受支持枚举。
func (c MetricCertification) Valid() bool {
	for _, candidate := range MetricCertifications() {
		if candidate == c {
			return true
		}
	}
	return false
}

// MetricAggregation 是指标的聚合方式。
type MetricAggregation string

const (
	MetricAggregationSum           MetricAggregation = "sum"
	MetricAggregationCount         MetricAggregation = "count"
	MetricAggregationDistinctCount MetricAggregation = "distinct-count"
	MetricAggregationAvg           MetricAggregation = "avg"
	MetricAggregationRatio         MetricAggregation = "ratio"
	MetricAggregationCustom        MetricAggregation = "custom"
)

// MetricAggregations 按展示顺序列出全部聚合方式。
func MetricAggregations() []MetricAggregation {
	return []MetricAggregation{
		MetricAggregationSum,
		MetricAggregationCount,
		MetricAggregationDistinctCount,
		MetricAggregationAvg,
		MetricAggregationRatio,
		MetricAggregationCustom,
	}
}

// Valid 判断聚合方式是否属于受支持枚举。
func (a MetricAggregation) Valid() bool {
	for _, candidate := range MetricAggregations() {
		if candidate == a {
			return true
		}
	}
	return false
}

// MetricTimeBasis 是指标的时间语义基线：事件时间还是处理时间。
type MetricTimeBasis string

const (
	MetricTimeEventTime      MetricTimeBasis = "event-time"
	MetricTimeProcessingTime MetricTimeBasis = "processing-time"
)

// MetricTimeBases 按展示顺序列出全部时间语义。
func MetricTimeBases() []MetricTimeBasis {
	return []MetricTimeBasis{MetricTimeEventTime, MetricTimeProcessingTime}
}

// Valid 判断时间语义是否属于受支持枚举。
func (b MetricTimeBasis) Valid() bool {
	return b == MetricTimeEventTime || b == MetricTimeProcessingTime
}

// EntityCardinality 是语义实体关系的基数。
type EntityCardinality string

const (
	CardinalityOneToOne   EntityCardinality = "one-to-one"
	CardinalityOneToMany  EntityCardinality = "one-to-many"
	CardinalityManyToOne  EntityCardinality = "many-to-one"
	CardinalityManyToMany EntityCardinality = "many-to-many"
)

// EntityCardinalities 按展示顺序列出全部关系基数。
func EntityCardinalities() []EntityCardinality {
	return []EntityCardinality{
		CardinalityOneToOne,
		CardinalityOneToMany,
		CardinalityManyToOne,
		CardinalityManyToMany,
	}
}

// Valid 判断基数是否属于受支持枚举。
func (c EntityCardinality) Valid() bool {
	for _, candidate := range EntityCardinalities() {
		if candidate == c {
			return true
		}
	}
	return false
}

// RequiresDedupRule 判断该基数在连接到明细后聚合左侧实体时是否必须给出防重复计数规则。
// 多对多必然放大行数；一对多在对「一」侧聚合时同样会放大，因此都要求显式规则。
func (c EntityCardinality) RequiresDedupRule() bool {
	return c == CardinalityOneToMany || c == CardinalityManyToMany
}

// FanOutRequired 是 fan-out 判定：声明的基数是否必然在聚合时放大行数。
func FanOutRequired(cardinality EntityCardinality) bool {
	return cardinality.RequiresDedupRule()
}

// SemanticConsumerKind 是指标消费者类型。Agent 只登记标识与类型（步骤 22 负责治理细节）。
type SemanticConsumerKind string

const (
	SemanticConsumerDashboard SemanticConsumerKind = "dashboard"
	SemanticConsumerBI        SemanticConsumerKind = "bi"
	SemanticConsumerAlert     SemanticConsumerKind = "alert"
	SemanticConsumerAgent     SemanticConsumerKind = "agent"
)

// SemanticConsumerKinds 按展示顺序列出全部消费者类型。
func SemanticConsumerKinds() []SemanticConsumerKind {
	return []SemanticConsumerKind{
		SemanticConsumerDashboard,
		SemanticConsumerBI,
		SemanticConsumerAlert,
		SemanticConsumerAgent,
	}
}

// Valid 判断消费者类型是否属于受支持枚举。
func (k SemanticConsumerKind) Valid() bool {
	for _, candidate := range SemanticConsumerKinds() {
		if candidate == k {
			return true
		}
	}
	return false
}

// SemanticEntityKind 是实体在语义层中的类别。
type SemanticEntityKind string

const (
	SemanticEntityFact      SemanticEntityKind = "fact"
	SemanticEntityDimension SemanticEntityKind = "dimension"
)

// SemanticEntityKinds 列出全部实体类别。
func SemanticEntityKinds() []SemanticEntityKind {
	return []SemanticEntityKind{SemanticEntityFact, SemanticEntityDimension}
}

// Valid 判断实体类别是否属于受支持枚举。
func (k SemanticEntityKind) Valid() bool {
	return k == SemanticEntityFact || k == SemanticEntityDimension
}

// SemanticAssetRole 是资产在语义层中的角色。
type SemanticAssetRole string

const (
	SemanticAssetRoleFact      SemanticAssetRole = "fact"
	SemanticAssetRoleDimension SemanticAssetRole = "dimension"
	SemanticAssetRoleBridge    SemanticAssetRole = "bridge"
)

// SemanticAssetRoles 列出全部资产语义角色。
func SemanticAssetRoles() []SemanticAssetRole {
	return []SemanticAssetRole{SemanticAssetRoleFact, SemanticAssetRoleDimension, SemanticAssetRoleBridge}
}

// Valid 判断资产语义角色是否属于受支持枚举。
func (r SemanticAssetRole) Valid() bool {
	for _, candidate := range SemanticAssetRoles() {
		if candidate == r {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// 领域模型
// ---------------------------------------------------------------------------

// SemanticEntity 是语义层的业务实体：它把一个业务概念绑定到具体物理资产与主键。
type SemanticEntity struct {
	ID          string             `json:"id"`
	Name        string             `json:"name"`
	DisplayName string             `json:"displayName"`
	Description string             `json:"description"`
	Kind        SemanticEntityKind `json:"kind"`
	AssetID     string             `json:"assetId"`
	AssetName   string             `json:"assetName"`
	PrimaryKey  []string           `json:"primaryKey"`
	Grain       string             `json:"grain"`
	Dimensions  []string           `json:"dimensions"`
	Owner       string             `json:"owner"`
	Evidence    EvidenceMeta       `json:"evidence"`
}

// EntityRelationship 是语义实体之间的关系，携带真实可读的 Join 路径、
// 关系基数、防重复计数规则与 fan-out 风险标记。
type EntityRelationship struct {
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	LeftEntityID    string            `json:"leftEntityId"`
	LeftEntityName  string            `json:"leftEntityName"`
	RightEntityID   string            `json:"rightEntityId"`
	RightEntityName string            `json:"rightEntityName"`
	JoinPath        string            `json:"joinPath"`
	Cardinality     EntityCardinality `json:"cardinality"`
	DedupRule       string            `json:"dedupRule"`
	FanOutRisk      bool              `json:"fanOutRisk"`
	FanOutNote      string            `json:"fanOutNote"`
	Owner           string            `json:"owner"`
	Evidence        EvidenceMeta      `json:"evidence"`
}

// MetricTimeSemantics 是指标的时间语义：事件时间 / 处理时间、时区、期间定义与迟到数据策略。
type MetricTimeSemantics struct {
	Basis          MetricTimeBasis `json:"basis"`
	EventTimeField string          `json:"eventTimeField"`
	Timezone       string          `json:"timezone"`
	Period         string          `json:"period"`
	LateDataPolicy string          `json:"lateDataPolicy"`
	Note           string          `json:"note"`
}

// MetricUnit 是指标的单位与展示格式。
type MetricUnit struct {
	Unit        string `json:"unit"`
	DisplayUnit string `json:"displayUnit"`
	Decimals    int    `json:"decimals"`
	Format      string `json:"format"`
}

// MetricEntityDependency 是指标依赖的实体与字段。
type MetricEntityDependency struct {
	EntityID   string   `json:"entityId"`
	EntityName string   `json:"entityName"`
	AssetID    string   `json:"assetId"`
	AssetName  string   `json:"assetName"`
	Fields     []string `json:"fields"`
}

// MetricRelationshipDependency 是指标依赖的关系与基数。
// DedupRule 与 fanOutRisk 由语义关系派生，不能在指标侧单独改动。
type MetricRelationshipDependency struct {
	RelationshipID string            `json:"relationshipId"`
	Name           string            `json:"name"`
	Cardinality    EntityCardinality `json:"cardinality"`
	DedupRule      string            `json:"dedupRule"`
	FanOutRisk     bool              `json:"fanOutRisk"`
}

// MetricFanOut 描述指标的 fan-out 风险与处理方式。
type MetricFanOut struct {
	Risk     bool   `json:"risk"`
	Source   string `json:"source"`
	Handling string `json:"handling"`
	Note     string `json:"note"`
}

// MetricConsumer 是指标的消费者：仪表盘、BI 工具、告警或 Agent。
type MetricConsumer struct {
	Kind     SemanticConsumerKind `json:"kind"`
	ID       string               `json:"id"`
	Name     string               `json:"name"`
	Purpose  string               `json:"purpose"`
	Note     string               `json:"note"`
	Evidence EvidenceMeta         `json:"evidence"`
}

// VerifiedQuestion 是已验证的自然语言问题与 SQL 样本。
// 缺少验证人、验证时间或 SQL 的条目不得进入「已验证」清单。
type VerifiedQuestion struct {
	ID         string    `json:"id"`
	Question   string    `json:"question"`
	SQL        string    `json:"sql"`
	VerifiedBy string    `json:"verifiedBy"`
	VerifiedAt time.Time `json:"verifiedAt"`
	Note       string    `json:"note"`
}

// MetricConflict 是同一业务指标的历史口径冲突与最终采纳理由。
type MetricConflict struct {
	ID           string    `json:"id"`
	Label        string    `json:"label"`
	Description  string    `json:"description"`
	Alternatives []string  `json:"alternatives"`
	Decision     string    `json:"decision"`
	Rationale    string    `json:"rationale"`
	DecidedBy    string    `json:"decidedBy"`
	DecidedAt    time.Time `json:"decidedAt"`
}

// MetricChangeEntry 是指标版本变更记录的一条。
type MetricChangeEntry struct {
	Version   string    `json:"version"`
	ChangedAt time.Time `json:"changedAt"`
	ChangedBy string    `json:"changedBy"`
	Summary   string    `json:"summary"`
}

// MetricDefinitionDetail 是指标的完整定义（按需 GET 单对象返回）。
type MetricDefinitionDetail struct {
	ID            string              `json:"id"`
	Name          string              `json:"name"`
	DisplayName   string              `json:"displayName"`
	Description   string              `json:"description"`
	Synonyms      []string            `json:"synonyms"`
	Aggregation   MetricAggregation   `json:"aggregation"`
	Formula       string              `json:"formula"`
	Filters       []string            `json:"filters"`
	TimeSemantics MetricTimeSemantics `json:"timeSemantics"`
	Unit          MetricUnit          `json:"unit"`

	Version           string              `json:"version"`
	Owner             string              `json:"owner"`
	Certification     MetricCertification `json:"certification"`
	CertificationNote string              `json:"certificationNote"`
	ChangeLog         []MetricChangeEntry `json:"changeLog"`

	Dependencies  []MetricEntityDependency       `json:"dependencies"`
	Relationships []MetricRelationshipDependency `json:"relationships"`
	FanOut        MetricFanOut                   `json:"fanOut"`

	Consumers         []MetricConsumer   `json:"consumers"`
	VerifiedQuestions []VerifiedQuestion `json:"verifiedQuestions"`
	VerificationState DataState          `json:"verificationState"`
	VerificationNote  string             `json:"verificationNote"`

	Conflicts   []MetricConflict `json:"conflicts"`
	GrainUnique bool             `json:"grainUnique"`
	GrainNote   string           `json:"grainNote"`

	Note     string       `json:"note"`
	Evidence EvidenceMeta `json:"evidence"`
}

// MetricDefinitionSummary 是指标注册表条目：只含列表、筛选与认证覆盖统计需要的字段。
type MetricDefinitionSummary struct {
	ID                    string                 `json:"id"`
	Name                  string                 `json:"name"`
	DisplayName           string                 `json:"displayName"`
	Certification         MetricCertification    `json:"certification"`
	Owner                 string                 `json:"owner"`
	Version               string                 `json:"version"`
	Aggregation           MetricAggregation      `json:"aggregation"`
	Unit                  string                 `json:"unit"`
	TimeBasis             MetricTimeBasis        `json:"timeBasis"`
	DependencyAssetIDs    []string               `json:"dependencyAssetIds"`
	DependencyAssetNames  []string               `json:"dependencyAssetNames"`
	ConsumerCount         int                    `json:"consumerCount"`
	ConsumerKinds         []SemanticConsumerKind `json:"consumerKinds"`
	FanOutRisk            bool                   `json:"fanOutRisk"`
	VerifiedQuestionCount int                    `json:"verifiedQuestionCount"`
	HasVerifiedSamples    bool                   `json:"hasVerifiedSamples"`
	ConflictCount         int                    `json:"conflictCount"`
	GrainUnique           bool                   `json:"grainUnique"`
	Evidence              EvidenceMeta           `json:"evidence"`
}

// AssetSemantics 描述一个资产在语义层中的角色、相关实体、指标与关系。
type AssetSemantics struct {
	AssetID       string                    `json:"assetId"`
	AssetName     string                    `json:"assetName"`
	Namespace     string                    `json:"namespace"`
	Role          SemanticAssetRole         `json:"role"`
	RoleNote      string                    `json:"roleNote"`
	Entities      []SemanticEntity          `json:"entities"`
	Metrics       []MetricDefinitionSummary `json:"metrics"`
	Relationships []EntityRelationship      `json:"relationships"`
	Note          string                    `json:"note"`
	Evidence      EvidenceMeta              `json:"evidence"`
}

// Summary 从完整定义派生注册表条目，保证摘要与明细不会出现两套口径。
func (d MetricDefinitionDetail) Summary() MetricDefinitionSummary {
	assetIDs := make([]string, 0, len(d.Dependencies))
	assetNames := make([]string, 0, len(d.Dependencies))
	seenAsset := map[string]bool{}
	for _, dependency := range d.Dependencies {
		if dependency.AssetID == "" || seenAsset[dependency.AssetID] {
			continue
		}
		seenAsset[dependency.AssetID] = true
		assetIDs = append(assetIDs, dependency.AssetID)
		assetNames = append(assetNames, dependency.AssetName)
	}
	kinds := make([]SemanticConsumerKind, 0, len(d.Consumers))
	seenKind := map[SemanticConsumerKind]bool{}
	for _, consumer := range d.Consumers {
		if seenKind[consumer.Kind] {
			continue
		}
		seenKind[consumer.Kind] = true
		kinds = append(kinds, consumer.Kind)
	}
	unit := strings.TrimSpace(d.Unit.DisplayUnit)
	if unit == "" {
		unit = strings.TrimSpace(d.Unit.Unit)
	}
	return MetricDefinitionSummary{
		ID:                    d.ID,
		Name:                  d.Name,
		DisplayName:           d.DisplayName,
		Certification:         d.Certification,
		Owner:                 d.Owner,
		Version:               d.Version,
		Aggregation:           d.Aggregation,
		Unit:                  unit,
		TimeBasis:             d.TimeSemantics.Basis,
		DependencyAssetIDs:    assetIDs,
		DependencyAssetNames:  assetNames,
		ConsumerCount:         len(d.Consumers),
		ConsumerKinds:         kinds,
		FanOutRisk:            d.FanOut.Risk,
		VerifiedQuestionCount: len(d.VerifiedQuestions),
		HasVerifiedSamples:    len(d.VerifiedQuestions) > 0,
		ConflictCount:         len(d.Conflicts),
		GrainUnique:           d.GrainUnique,
		Evidence:              d.Evidence,
	}
}

// ---------------------------------------------------------------------------
// 校验
// ---------------------------------------------------------------------------

// ErrSemanticsAssetUnknown 表示语义层中不存在该资产（目录中也没有）。
var ErrSemanticsAssetUnknown = errors.New("当前目录中不存在该资产，无法提供语义定义")

// ErrSemanticsMetricUnknown 表示语义层中不存在该指标。
var ErrSemanticsMetricUnknown = errors.New("语义层中不存在该指标")

// ValidateSemanticEntity 校验实体与物理资产、主键字段的绑定关系。
func ValidateSemanticEntity(entity SemanticEntity) error {
	if strings.TrimSpace(entity.ID) == "" {
		return errors.New("实体 ID 不能为空")
	}
	if strings.TrimSpace(entity.Name) == "" || strings.TrimSpace(entity.DisplayName) == "" {
		return fmt.Errorf("实体 %s 必须同时具备业务实体名与显示名", entity.ID)
	}
	if strings.TrimSpace(entity.Description) == "" {
		return fmt.Errorf("实体 %s 必须有业务说明", entity.ID)
	}
	if !entity.Kind.Valid() {
		return fmt.Errorf("实体 %s 的类别非法：%q", entity.ID, entity.Kind)
	}
	if strings.TrimSpace(entity.AssetID) == "" || strings.TrimSpace(entity.AssetName) == "" {
		return fmt.Errorf("实体 %s 必须绑定物理资产", entity.ID)
	}
	if len(entity.PrimaryKey) == 0 {
		return fmt.Errorf("实体 %s 必须声明主键字段", entity.ID)
	}
	for _, key := range entity.PrimaryKey {
		if strings.TrimSpace(key) == "" {
			return fmt.Errorf("实体 %s 的主键字段不能为空", entity.ID)
		}
	}
	if strings.TrimSpace(entity.Grain) == "" {
		return fmt.Errorf("实体 %s 必须声明粒度", entity.ID)
	}
	if strings.TrimSpace(entity.Owner) == "" {
		return fmt.Errorf("实体 %s 必须有 Owner", entity.ID)
	}
	if !entity.Evidence.Valid() || entity.Evidence.Origin != OriginDemo {
		return fmt.Errorf("实体 %s 的证据必须是 demo 来源", entity.ID)
	}
	return nil
}

// ValidateEntityRelationship 校验关系定义。
// 一对多与多对多关系必须给出防重复计数规则；多对多还必须同时标记 fan-out 风险。
func ValidateEntityRelationship(relationship EntityRelationship, entities map[string]SemanticEntity) error {
	if strings.TrimSpace(relationship.ID) == "" || strings.TrimSpace(relationship.Name) == "" {
		return errors.New("关系必须同时具备 ID 与名称")
	}
	if _, ok := entities[relationship.LeftEntityID]; !ok {
		return fmt.Errorf("关系 %s 的左实体 %q 不存在", relationship.ID, relationship.LeftEntityID)
	}
	if _, ok := entities[relationship.RightEntityID]; !ok {
		return fmt.Errorf("关系 %s 的右实体 %q 不存在", relationship.ID, relationship.RightEntityID)
	}
	if !relationship.Cardinality.Valid() {
		return fmt.Errorf("关系 %s 的基数非法：%q", relationship.ID, relationship.Cardinality)
	}
	if !strings.Contains(relationship.JoinPath, "=") {
		return fmt.Errorf("关系 %s 的 Join 路径必须是可读的连接条件", relationship.ID)
	}
	if relationship.Cardinality.RequiresDedupRule() && strings.TrimSpace(relationship.DedupRule) == "" {
		return fmt.Errorf("关系 %s 的基数为 %q，必须给出防重复计数规则", relationship.ID, relationship.Cardinality)
	}
	if relationship.Cardinality == CardinalityManyToMany && !relationship.FanOutRisk {
		return fmt.Errorf("关系 %s 是多对多关系，必须标记 fan-out 风险", relationship.ID)
	}
	if relationship.FanOutRisk && strings.TrimSpace(relationship.FanOutNote) == "" {
		return fmt.Errorf("关系 %s 标记了 fan-out 风险，必须说明放大原因", relationship.ID)
	}
	if strings.TrimSpace(relationship.Owner) == "" {
		return fmt.Errorf("关系 %s 必须有 Owner", relationship.ID)
	}
	if !relationship.Evidence.Valid() || relationship.Evidence.Origin != OriginDemo {
		return fmt.Errorf("关系 %s 的证据必须是 demo 来源", relationship.ID)
	}
	return nil
}

// ValidateMetricDefinition 校验指标定义：公式与聚合必填、时间语义必填、
// 关系基数要求防重复规则、fan-out 处理、认证状态枚举、变更记录有序、
// 冲突口径说明与验证样本完备性。
func ValidateMetricDefinition(definition MetricDefinitionDetail) error {
	if strings.TrimSpace(definition.ID) == "" {
		return errors.New("指标 ID 不能为空")
	}
	if strings.TrimSpace(definition.Name) == "" || strings.TrimSpace(definition.DisplayName) == "" {
		return fmt.Errorf("指标 %s 必须同时具备名称与显示名", definition.ID)
	}
	if strings.TrimSpace(definition.Description) == "" {
		return fmt.Errorf("指标 %s 必须有业务说明", definition.ID)
	}
	if !definition.Aggregation.Valid() {
		return fmt.Errorf("指标 %s 的聚合方式非法：%q", definition.ID, definition.Aggregation)
	}
	if strings.TrimSpace(definition.Formula) == "" {
		return fmt.Errorf("指标 %s 必须给出可读的计算公式", definition.ID)
	}
	if err := validateMetricTimeSemantics(definition.ID, definition.TimeSemantics); err != nil {
		return err
	}
	if strings.TrimSpace(definition.Unit.Unit) == "" {
		return fmt.Errorf("指标 %s 必须声明单位", definition.ID)
	}
	if definition.Unit.Decimals < 0 || definition.Unit.Decimals > 6 {
		return fmt.Errorf("指标 %s 的小数位必须在 0–6 之间，得到 %d", definition.ID, definition.Unit.Decimals)
	}
	if strings.TrimSpace(definition.Unit.Format) == "" {
		return fmt.Errorf("指标 %s 必须声明展示格式", definition.ID)
	}
	if strings.TrimSpace(definition.Version) == "" || strings.TrimSpace(definition.Owner) == "" {
		return fmt.Errorf("指标 %s 必须有版本号与 Owner", definition.ID)
	}
	if !definition.Certification.Valid() {
		return fmt.Errorf("指标 %s 的认证状态非法：%q", definition.ID, definition.Certification)
	}
	if strings.TrimSpace(definition.CertificationNote) == "" {
		return fmt.Errorf("指标 %s 必须说明认证状态的边界（定义不等于验证）", definition.ID)
	}
	if err := validateMetricChangeLog(definition.ID, definition.Version, definition.ChangeLog); err != nil {
		return err
	}
	if len(definition.Dependencies) == 0 {
		return fmt.Errorf("指标 %s 必须声明依赖的实体与字段", definition.ID)
	}
	for _, dependency := range definition.Dependencies {
		if strings.TrimSpace(dependency.EntityID) == "" || strings.TrimSpace(dependency.AssetID) == "" {
			return fmt.Errorf("指标 %s 的依赖必须带实体与资产", definition.ID)
		}
		if len(dependency.Fields) == 0 {
			return fmt.Errorf("指标 %s 依赖的实体 %s 必须列出字段", definition.ID, dependency.EntityID)
		}
	}
	for _, relationship := range definition.Relationships {
		if strings.TrimSpace(relationship.RelationshipID) == "" {
			return fmt.Errorf("指标 %s 的依赖关系必须带关系 ID", definition.ID)
		}
		if !relationship.Cardinality.Valid() {
			return fmt.Errorf("指标 %s 依赖关系 %s 的基数非法：%q", definition.ID, relationship.RelationshipID, relationship.Cardinality)
		}
		if relationship.Cardinality.RequiresDedupRule() && strings.TrimSpace(relationship.DedupRule) == "" {
			return fmt.Errorf("指标 %s 依赖关系 %s 的基数为 %q，必须给出防重复计数规则", definition.ID, relationship.RelationshipID, relationship.Cardinality)
		}
	}
	if definition.FanOut.Risk {
		if strings.TrimSpace(definition.FanOut.Source) == "" || strings.TrimSpace(definition.FanOut.Handling) == "" {
			return fmt.Errorf("指标 %s 标记了 fan-out 风险，必须给出来源与处理方式", definition.ID)
		}
	} else if strings.TrimSpace(definition.FanOut.Handling) == "" {
		return fmt.Errorf("指标 %s 未标记 fan-out 风险时也必须说明为何不会被放大", definition.ID)
	}
	for _, consumer := range definition.Consumers {
		if !consumer.Kind.Valid() {
			return fmt.Errorf("指标 %s 的消费者类型非法：%q", definition.ID, consumer.Kind)
		}
		if strings.TrimSpace(consumer.ID) == "" || strings.TrimSpace(consumer.Name) == "" {
			return fmt.Errorf("指标 %s 的消费者必须带标识与名称", definition.ID)
		}
	}
	if err := validateMetricVerifiedQuestions(definition); err != nil {
		return err
	}
	for _, conflict := range definition.Conflicts {
		if strings.TrimSpace(conflict.Decision) == "" || strings.TrimSpace(conflict.Rationale) == "" {
			return fmt.Errorf("指标 %s 的口径冲突 %s 必须给出采纳口径与理由", definition.ID, conflict.ID)
		}
		if len(conflict.Alternatives) < 2 {
			return fmt.Errorf("指标 %s 的口径冲突 %s 必须列出至少两个候选口径", definition.ID, conflict.ID)
		}
		if strings.TrimSpace(conflict.DecidedBy) == "" || conflict.DecidedAt.IsZero() {
			return fmt.Errorf("指标 %s 的口径冲突 %s 必须有决策人与决策时间", definition.ID, conflict.ID)
		}
	}
	if !definition.GrainUnique && strings.TrimSpace(definition.GrainNote) == "" {
		return fmt.Errorf("指标 %s 声明口径未唯一时必须说明未决原因", definition.ID)
	}
	if strings.TrimSpace(definition.Note) == "" {
		return fmt.Errorf("指标 %s 必须给出语义说明", definition.ID)
	}
	if !definition.Evidence.Valid() || definition.Evidence.Origin != OriginDemo {
		return fmt.Errorf("指标 %s 的证据必须是 demo 来源", definition.ID)
	}
	if definition.Evidence.ObservedAt != nil {
		return fmt.Errorf("指标 %s 是演示定义，不能声明观测时间", definition.ID)
	}
	if !definition.Evidence.IsEstimate {
		return fmt.Errorf("指标 %s 的证据必须标记为估算", definition.ID)
	}
	return nil
}

func validateMetricTimeSemantics(metricID string, semantics MetricTimeSemantics) error {
	if !semantics.Basis.Valid() {
		return fmt.Errorf("指标 %s 的时间语义非法：%q", metricID, semantics.Basis)
	}
	if strings.TrimSpace(semantics.Timezone) == "" {
		return fmt.Errorf("指标 %s 的时间语义必须声明时区", metricID)
	}
	if strings.TrimSpace(semantics.Period) == "" {
		return fmt.Errorf("指标 %s 的时间语义必须声明期间定义", metricID)
	}
	if strings.TrimSpace(semantics.LateDataPolicy) == "" {
		return fmt.Errorf("指标 %s 的时间语义必须声明迟到数据策略", metricID)
	}
	if strings.TrimSpace(semantics.Note) == "" {
		return fmt.Errorf("指标 %s 的时间语义必须说明选择理由", metricID)
	}
	if semantics.Basis == MetricTimeEventTime && strings.TrimSpace(semantics.EventTimeField) == "" {
		return fmt.Errorf("指标 %s 使用事件时间，必须声明事件时间字段", metricID)
	}
	if semantics.Basis == MetricTimeProcessingTime && strings.TrimSpace(semantics.EventTimeField) != "" {
		return fmt.Errorf("指标 %s 使用处理时间，不能同时声明事件时间字段 %q", metricID, semantics.EventTimeField)
	}
	return nil
}

func validateMetricChangeLog(metricID, version string, entries []MetricChangeEntry) error {
	if len(entries) == 0 {
		return fmt.Errorf("指标 %s 必须有版本变更记录", metricID)
	}
	var previous time.Time
	for index, entry := range entries {
		if strings.TrimSpace(entry.Version) == "" || strings.TrimSpace(entry.ChangedBy) == "" || strings.TrimSpace(entry.Summary) == "" {
			return fmt.Errorf("指标 %s 的第 %d 条变更记录字段不完整", metricID, index+1)
		}
		if entry.ChangedAt.IsZero() {
			return fmt.Errorf("指标 %s 的第 %d 条变更记录缺少变更时间", metricID, index+1)
		}
		if index > 0 && entry.ChangedAt.Before(previous) {
			return fmt.Errorf("指标 %s 的变更记录必须按时间升序排列", metricID)
		}
		previous = entry.ChangedAt
	}
	if last := entries[len(entries)-1].Version; last != version {
		return fmt.Errorf("指标 %s 的当前版本 %q 必须与变更记录最后一条 %q 一致", metricID, version, last)
	}
	return nil
}

func validateMetricVerifiedQuestions(definition MetricDefinitionDetail) error {
	if len(definition.VerifiedQuestions) == 0 {
		if definition.VerificationState != DataStateNotCollected {
			return fmt.Errorf("指标 %s 没有验证样本时 verificationState 必须是 not-collected，得到 %q", definition.ID, definition.VerificationState)
		}
		if strings.TrimSpace(definition.VerificationNote) == "" {
			return fmt.Errorf("指标 %s 没有验证样本时必须说明未采集原因", definition.ID)
		}
		return nil
	}
	if definition.VerificationState != DataStateCollected {
		return fmt.Errorf("指标 %s 有验证样本时 verificationState 必须是 collected，得到 %q", definition.ID, definition.VerificationState)
	}
	for _, question := range definition.VerifiedQuestions {
		if strings.TrimSpace(question.ID) == "" || strings.TrimSpace(question.Question) == "" {
			return fmt.Errorf("指标 %s 的验证样本必须带 ID 与自然语言问题", definition.ID)
		}
		if !strings.Contains(strings.ToUpper(question.SQL), "SELECT") {
			return fmt.Errorf("指标 %s 的验证样本 %s 必须包含可执行 SQL", definition.ID, question.ID)
		}
		if strings.TrimSpace(question.VerifiedBy) == "" || question.VerifiedAt.IsZero() {
			return fmt.Errorf("指标 %s 的验证样本 %s 必须有验证人与验证时间", definition.ID, question.ID)
		}
	}
	return nil
}

// ValidateSemanticAssetCoverage 校验资产语义载荷与实体、指标、关系的一致性。
func ValidateSemanticAssetCoverage(semantics AssetSemantics) error {
	if strings.TrimSpace(semantics.AssetID) == "" || strings.TrimSpace(semantics.AssetName) == "" {
		return errors.New("资产语义必须带资产标识与名称")
	}
	if !semantics.Role.Valid() {
		return fmt.Errorf("资产 %s 的语义角色非法：%q", semantics.AssetID, semantics.Role)
	}
	if strings.TrimSpace(semantics.RoleNote) == "" {
		return fmt.Errorf("资产 %s 必须解释其在语义层中的角色", semantics.AssetID)
	}
	if len(semantics.Entities) == 0 && len(semantics.Metrics) == 0 {
		return fmt.Errorf("资产 %s 的语义载荷既没有实体也没有指标", semantics.AssetID)
	}
	for _, entity := range semantics.Entities {
		if entity.AssetID != semantics.AssetID {
			return fmt.Errorf("资产 %s 的实体 %s 绑定了别的资产 %s", semantics.AssetID, entity.ID, entity.AssetID)
		}
	}
	for _, metric := range semantics.Metrics {
		found := false
		for _, assetID := range metric.DependencyAssetIDs {
			if assetID == semantics.AssetID {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("资产 %s 的指标 %s 并未依赖该资产", semantics.AssetID, metric.ID)
		}
	}
	for _, relationship := range semantics.Relationships {
		if relationship.LeftEntityName == "" || relationship.RightEntityName == "" {
			return fmt.Errorf("资产 %s 的关系 %s 缺少实体名称", semantics.AssetID, relationship.ID)
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// 演示域
// ---------------------------------------------------------------------------

type semanticDomain struct {
	now                    time.Time
	metrics                map[string]MetricDefinitionDetail
	metricOrder            []string
	entities               map[string]SemanticEntity
	entityOrder            []string
	relationships          map[string]EntityRelationship
	relationshipOrder      []string
	assetRoles             map[string]SemanticAssetRole
	assetRoleNotes         map[string]string
	catalogAssetNames      map[string]string
	catalogAssetNamespaces map[string]string
	catalogAssetIDs        []string
}

func demoSemanticsEvidence(window string) EvidenceMeta {
	return DemoEvidence(
		SemanticsDemoSource,
		window,
		WithRetention("仅在演示环境有效 · 语义与指标定义为演示编排，未连接真实语义层"),
	)
}

// demoAssetFields 把演示目录的字段集合转成便于测试校验的集合。
func demoAssetFields(assets []Asset) map[string]map[string]bool {
	fields := map[string]map[string]bool{}
	for _, asset := range assets {
		set := map[string]bool{}
		for _, field := range asset.SchemaFields {
			set[field.Name] = true
		}
		fields[asset.ID] = set
	}
	return fields
}

// demoMetricEntityDependency 依据实体构造指标依赖，避免实体名 / 资产名在两处漂移。
func demoMetricEntityDependency(entities map[string]SemanticEntity, entityID string, fields ...string) MetricEntityDependency {
	entity := entities[entityID]
	return MetricEntityDependency{
		EntityID:   entity.ID,
		EntityName: entity.Name,
		AssetID:    entity.AssetID,
		AssetName:  entity.AssetName,
		Fields:     append([]string{}, fields...),
	}
}

// demoMetricRelationshipDependency 从关系注册表派生指标的关系依赖，
// 保证基数、防重复规则与 fan-out 标记只有一处定义。
func demoMetricRelationshipDependency(relationships map[string]EntityRelationship, relationshipID string) MetricRelationshipDependency {
	relationship := relationships[relationshipID]
	return MetricRelationshipDependency{
		RelationshipID: relationship.ID,
		Name:           relationship.Name,
		Cardinality:    relationship.Cardinality,
		DedupRule:      relationship.DedupRule,
		FanOutRisk:     relationship.FanOutRisk,
	}
}

func demoConsumer(kind SemanticConsumerKind, id, name, purpose, note string) MetricConsumer {
	return MetricConsumer{
		Kind:     kind,
		ID:       id,
		Name:     name,
		Purpose:  purpose,
		Note:     note,
		Evidence: demoSemanticsEvidence("指标消费者 · " + name),
	}
}

func demoVerifiedQuestion(id, question, sql, verifiedBy string, verifiedAt time.Time, note string) VerifiedQuestion {
	return VerifiedQuestion{
		ID:         id,
		Question:   question,
		SQL:        strings.TrimSpace(sql),
		VerifiedBy: verifiedBy,
		VerifiedAt: verifiedAt.UTC(),
		Note:       note,
	}
}

// demoEntities 返回演示实体。实体只引用演示目录中真实存在的资产与字段。
func demoEntities() []SemanticEntity {
	evidence := func(window string) EvidenceMeta {
		return demoSemanticsEvidence("语义实体 · " + window)
	}
	return []SemanticEntity{
		{
			ID: "entity-order", Name: "订单", DisplayName: "交易订单",
			Description: "用户下单形成的最小交易单元，一行一个订单；订单类指标一律以 order_id 为粒度。",
			Kind:        SemanticEntityFact, AssetID: "orders", AssetName: "fact_orders",
			PrimaryKey: []string{"order_id"},
			Grain:      "一行一个订单（order_id 唯一）",
			Dimensions: []string{"event_time 下单时间", "customer_id 下单客户", "warehouse_id 履约仓"},
			Owner:      "交易数据域 · 陈然",
			Evidence:   evidence("订单"),
		},
		{
			ID: "entity-customer", Name: "客户", DisplayName: "客户主数据",
			Description: "注册客户主数据，一行一个客户；会员等级与客户标签来自 customer_360。",
			Kind:        SemanticEntityDimension, AssetID: "customer", AssetName: "customer_360",
			PrimaryKey: []string{"customer_id"},
			Grain:      "一行一个客户（customer_id 唯一）",
			Dimensions: []string{"membership_tier 会员等级", "tags 客户标签"},
			Owner:      "客户数据域 · 顾妍",
			Evidence:   evidence("客户"),
		},
		{
			ID: "entity-payment", Name: "支付", DisplayName: "支付清算单",
			Description: "一次支付清算记录；同一订单可有多笔支付（重试、分次支付、退款），是订单金额类指标最主要的 fan-out 来源。",
			Kind:        SemanticEntityFact, AssetID: "payment", AssetName: "payment_wide",
			PrimaryKey: []string{"payment_id"},
			Grain:      "一行一笔支付清算记录（payment_id 唯一）",
			Dimensions: []string{"settled_at 清算时间", "channel 支付渠道", "currency 币种"},
			Owner:      "财务数据域 · 沈嘉",
			Evidence:   evidence("支付"),
		},
		{
			ID: "entity-product", Name: "商品", DisplayName: "SKU 商品",
			Description: "以 SKU 为粒度的商品维度，取自库存快照的 sku_id 去重结果；没有独立的商品主数据表。",
			Kind:        SemanticEntityDimension, AssetID: "inventory", AssetName: "inventory_snapshot",
			PrimaryKey: []string{"sku_id"},
			Grain:      "一行一个 SKU（跨仓去重后）",
			Dimensions: []string{"sku_id 商品编码"},
			Owner:      "供应链域 · 周航",
			Evidence:   evidence("商品"),
		},
		{
			ID: "entity-inventory", Name: "库存", DisplayName: "库存快照",
			Description: "按 SKU × 仓库记录的在库与锁定数量；该表是 CDC 镜像，updated_at 是处理时间而不是业务事件时间。",
			Kind:        SemanticEntityFact, AssetID: "inventory", AssetName: "inventory_snapshot",
			PrimaryKey: []string{"sku_id", "warehouse_id"},
			Grain:      "一行一个 SKU × 仓库",
			Dimensions: []string{"updated_at 镜像更新时间", "on_hand 在库数量（度量）", "reserved 锁定数量（度量）"},
			Owner:      "供应链域 · 周航",
			Evidence:   evidence("库存"),
		},
		{
			ID: "entity-warehouse", Name: "仓库", DisplayName: "履约仓",
			Description: "履约仓维度，取自库存快照与订单上的 warehouse_id；没有独立的仓库维表。",
			Kind:        SemanticEntityDimension, AssetID: "inventory", AssetName: "inventory_snapshot",
			PrimaryKey: []string{"warehouse_id"},
			Grain:      "一行一个仓库（跨 SKU 去重后）",
			Dimensions: []string{"warehouse_id 仓库编号"},
			Owner:      "供应链域 · 周航",
			Evidence:   evidence("仓库"),
		},
	}
}

func demoRelationships() []EntityRelationship {
	evidence := func(window string) EvidenceMeta {
		return demoSemanticsEvidence("语义关系 · " + window)
	}
	return []EntityRelationship{
		{
			ID: "rel-order-customer", Name: "订单归属客户",
			LeftEntityID: "entity-order", LeftEntityName: "订单",
			RightEntityID: "entity-customer", RightEntityName: "客户",
			JoinPath:    "fact_orders.customer_id = customer_360.customer_id",
			Cardinality: CardinalityManyToOne,
			DedupRule:   "",
			FanOutRisk:  false,
			FanOutNote:  "多对一连接不会放大订单行；客户数类指标仍需按 customer_id 去重，避免同一客户多单被重复计数。",
			Owner:       "交易数据域 · 陈然",
			Evidence:    evidence("订单归属客户"),
		},
		{
			ID: "rel-order-payment", Name: "订单支付明细",
			LeftEntityID: "entity-order", LeftEntityName: "订单",
			RightEntityID: "entity-payment", RightEntityName: "支付",
			JoinPath:    "payment_wide.order_id = fact_orders.order_id",
			Cardinality: CardinalityOneToMany,
			DedupRule:   "先按 payment_id 聚合到订单级（订单支付金额 = 该订单全部非退款支付之和），再按 order_id 计数或求平均；禁止在连接结果上直接按订单维度求值。",
			FanOutRisk:  true,
			FanOutNote:  "一单多次支付（重试、分次支付）会放大行数；计数类指标必须先按 order_id 去重。",
			Owner:       "财务数据域 · 沈嘉",
			Evidence:    evidence("订单支付明细"),
		},
		{
			ID: "rel-order-product", Name: "订单包含商品",
			LeftEntityID: "entity-order", LeftEntityName: "订单",
			RightEntityID: "entity-product", RightEntityName: "商品",
			JoinPath:    "FROM fact_orders o LATERAL VIEW explode(o.payload.items) item AS i JOIN inventory_snapshot inv ON inv.sku_id = i.sku_id",
			Cardinality: CardinalityManyToMany,
			DedupRule:   "商品维度先按 sku_id 去重再统计；订单维度必须先按 order_id 去重（COUNT(DISTINCT o.order_id) 或先去重再聚合），否则一单多商品会把订单数放大到明细行数。",
			FanOutRisk:  true,
			FanOutNote:  "订单明细展开是本语义模型最大的 fan-out 来源：展开后行数等于订单行数乘以商品件数。",
			Owner:       "交易数据域 · 陈然",
			Evidence:    evidence("订单包含商品"),
		},
		{
			ID: "rel-payment-customer", Name: "支付归属客户",
			LeftEntityID: "entity-payment", LeftEntityName: "支付",
			RightEntityID: "entity-customer", RightEntityName: "客户",
			JoinPath:    "payment_wide.order_id = fact_orders.order_id AND fact_orders.customer_id = customer_360.customer_id",
			Cardinality: CardinalityManyToOne,
			DedupRule:   "按 payment_id 去重后再归属客户；同一客户多笔支付不去重会高估客户维度的支付笔数。",
			FanOutRisk:  false,
			FanOutNote:  "两段多对一连接不会放大支付行；客户属性来自维表，不会被支付明细放大。",
			Owner:       "财务数据域 · 沈嘉",
			Evidence:    evidence("支付归属客户"),
		},
		{
			ID: "rel-product-inventory", Name: "商品库存分布",
			LeftEntityID: "entity-product", LeftEntityName: "商品",
			RightEntityID: "entity-inventory", RightEntityName: "库存",
			JoinPath:    "inventory_snapshot.sku_id = product.sku_id（同一物理表的两个粒度：SKU 与 SKU × 仓库）",
			Cardinality: CardinalityOneToMany,
			DedupRule:   "统计 SKU 级指标前先按 (sku_id, warehouse_id) 去重，避免同一 SKU 的多仓行重复计入商品数。",
			FanOutRisk:  true,
			FanOutNote:  "同一 SKU 在多个仓有多行；直接计数 SKU 会把仓库数当成商品数。",
			Owner:       "供应链域 · 周航",
			Evidence:    evidence("商品库存分布"),
		},
		{
			ID: "rel-inventory-warehouse", Name: "库存所属仓库",
			LeftEntityID: "entity-inventory", LeftEntityName: "库存",
			RightEntityID: "entity-warehouse", RightEntityName: "仓库",
			JoinPath:    "inventory_snapshot.warehouse_id = warehouse.warehouse_id",
			Cardinality: CardinalityManyToOne,
			DedupRule:   "",
			FanOutRisk:  false,
			FanOutNote:  "多对一连接不会放大库存行；仓库汇总时仍按 warehouse_id 分组，避免跨仓相加重复。",
			Owner:       "供应链域 · 周航",
			Evidence:    evidence("库存所属仓库"),
		},
	}
}

// demoMetrics 构造 6 个演示指标。认证状态覆盖 certified / draft / deprecated / pending-review，
// 其中 2 个指标登记了历史口径冲突，1 个指标明确没有验证样本（未采集）。
func demoMetrics(entities map[string]SemanticEntity, relationships map[string]EntityRelationship) []MetricDefinitionDetail {
	metricEvidence := func(name string) EvidenceMeta {
		return demoSemanticsEvidence("指标定义 · " + name)
	}
	return []MetricDefinitionDetail{
		{
			ID: "metric-net-revenue", Name: "net_revenue", DisplayName: "净收入",
			Description: "统计期内已清算支付金额扣除退款后的净额，按人民币口径归集；财务月结与经营看板共用。",
			Synonyms:    []string{"收入", "营收", "净营收", "net revenue"},
			Aggregation: MetricAggregationSum,
			Formula:     "SUM(payment_wide.amount WHERE channel <> 'refund') − SUM(payment_wide.amount WHERE channel = 'refund')，两侧均先按 payment_id 去重；结果按 currency 折算为 CNY。",
			Filters: []string{
				"payment_wide.currency = 'CNY'（外币渠道按月末汇率折算表并入，折算表未接入时排除）",
				"排除 channel = 'test' 的联调测试单",
				"退款按 refund 记录的 settled_at 归属期间",
			},
			TimeSemantics: MetricTimeSemantics{
				Basis:          MetricTimeEventTime,
				EventTimeField: "payment_wide.settled_at",
				Timezone:       "Asia/Shanghai",
				Period:         "自然月，按 settled_at 本地时区 [月初 00:00, 下月初 00:00) 左闭右开",
				LateDataPolicy: "允许 3 天迟到数据，T+3 重算上一个自然月；重算写入变更记录。",
				Note:           "选择清算时间而不是下单时间：收入确认以资金到账为准，与财务月结一致；处理时间会随重跑漂移，不能作为收入口径。",
			},
			Unit:    MetricUnit{Unit: "CNY", DisplayUnit: "万元", Decimals: 2, Format: "#,##0.00"},
			Version: "v4", Owner: "财务数据域 · 沈嘉",
			Certification:     MetricCertificationCertified,
			CertificationNote: "2026-11-20 由财务数据域与交易数据域联合评审通过；认证只说明定义已评审，当期数值仍需与月结账单核对。",
			ChangeLog: []MetricChangeEntry{
				{Version: "v1", ChangedAt: demoDate(2026, 6, 30), ChangedBy: "沈嘉", Summary: "初版：按支付成功时间统计含退款总额。"},
				{Version: "v2", ChangedAt: demoDate(2026, 8, 31), ChangedBy: "沈嘉", Summary: "改为按清算时间 settled_at 归属期间。"},
				{Version: "v3", ChangedAt: demoDate(2026, 10, 15), ChangedBy: "沈嘉", Summary: "扣除退款，口径由收入总额改为净收入。"},
				{Version: "v4", ChangedAt: demoDate(2026, 11, 20), ChangedBy: "陈然", Summary: "补充 3 天迟到数据重算与 payment_id 去重说明。"},
			},
			Dependencies: []MetricEntityDependency{
				demoMetricEntityDependency(entities, "entity-payment", "payment_id", "amount", "channel", "currency", "settled_at"),
				demoMetricEntityDependency(entities, "entity-order", "order_id"),
			},
			Relationships: []MetricRelationshipDependency{
				demoMetricRelationshipDependency(relationships, "rel-order-payment"),
			},
			FanOut: MetricFanOut{
				Risk:     true,
				Source:   "rel-order-payment（订单 1 : N 支付）",
				Handling: "净收入按 payment_id 去重后求和，不经过订单明细展开；需要订单维度切片时先按 order_id 聚合到订单级再连接。",
				Note:     SemanticsFanOutNote,
			},
			Consumers: []MetricConsumer{
				demoConsumer(SemanticConsumerDashboard, "dash-orders-daily", "orders_daily 经营分析看板", "经营日报的首屏收入卡片", "看板直接读取认证口径，未做二次加工。"),
				demoConsumer(SemanticConsumerBI, "rpt-finance-settlement", "财务清结算日报", "财务日结与月结对账", "BI 报表保留两位小数，与月结账单口径一致。"),
				demoConsumer(SemanticConsumerBI, "rpt-order-region-tableau", "订单区域收入看板（Tableau）", "区域收入同比与环比", "Tableau 直连视图，未在 BI 侧复写公式。"),
				demoConsumer(SemanticConsumerAlert, "alert-revenue-drop", "营收同比下滑告警", "月收入同比下降超过 15% 时告警", "告警只引用认证口径，阈值与静默窗口由告警系统维护。"),
				demoConsumer(SemanticConsumerAgent, "agent-growth-copilot", "growth_copilot_agent", "自然语言问数：本月收入与区域拆分", "只登记 Agent 标识与用途；调用量、Token 与敏感暴露治理属于步骤 22。"),
			},
			VerifiedQuestions: []VerifiedQuestion{
				demoVerifiedQuestion("vq-revenue-month", "上个月净收入是多少？",
					`SELECT SUM(CASE WHEN channel = 'refund' THEN -amount ELSE amount END) AS net_revenue
FROM payment_wide
WHERE currency = 'CNY'
  AND channel <> 'test'
  AND settled_at >= TIMESTAMP '2026-11-01 00:00:00+08'
  AND settled_at <  TIMESTAMP '2026-12-01 00:00:00+08';`,
					"沈嘉", demoDate(2026, 11, 21), "与 2026-11 月结账单核对，差异 0.3% 来自 T+3 迟到数据。"),
				demoVerifiedQuestion("vq-revenue-region-mom", "华东区 11 月净收入环比下降多少？",
					`WITH monthly AS (
  SELECT DATE_TRUNC('month', p.settled_at) AS period,
         SUM(CASE WHEN p.channel = 'refund' THEN -p.amount ELSE p.amount END) AS net_revenue
  FROM payment_wide p
  JOIN fact_orders o ON o.order_id = p.order_id
  WHERE p.currency = 'CNY' AND p.channel <> 'test' AND o.warehouse_id IN (101, 102)
  GROUP BY 1
)
SELECT period, net_revenue,
       net_revenue / LAG(net_revenue) OVER (ORDER BY period) - 1 AS mom
FROM monthly ORDER BY period DESC LIMIT 2;`,
					"陈然", demoDate(2026, 11, 25), "区域按履约仓映射；跨区调拨订单按履约仓归属。"),
			},
			VerificationState: DataStateCollected,
			VerificationNote:  SemanticsVerificationNote,
			Conflicts: []MetricConflict{
				{
					ID:          "conflict-revenue-refund",
					Label:       "含退款总额 vs 净收入",
					Description: "v2 及以前的口径把退款仍计入收入，退款率上升月份的收入比财务月结高 1.8%–2.4%。",
					Alternatives: []string{
						"含退款总额（历史口径，v2 及以前）：SUM(amount)，退款不扣减",
						"净收入（当前口径，v4）：支付金额 − 退款金额",
					},
					Decision:  "净收入（扣退款）",
					Rationale: "与财务月结口径一致；含退款口径在退款率上升时会高估收入，且无法与现金流对账。",
					DecidedBy: "财务数据域 · 沈嘉",
					DecidedAt: demoDate(2026, 10, 15),
				},
			},
			GrainUnique: true,
			GrainNote:   "当前只保留一个采纳口径；历史含退款口径只存在于 v2 及以前的版本记录中，看板与 BI 已全部切换。",
			Note:        "演示指标：定义与消费者均为内置语义演示数据，未连接真实语义层；认证状态只描述定义评审。",
			Evidence:    metricEvidence("净收入"),
		},
		{
			ID: "metric-active-customers", Name: "active_customers", DisplayName: "活跃客户数",
			Description: "统计期内至少有一笔非退款支付订单的客户数，按 customer_id 去重。",
			Synonyms:    []string{"活跃用户", "活跃客户", "active customers"},
			Aggregation: MetricAggregationDistinctCount,
			Formula:     "COUNT(DISTINCT fact_orders.customer_id)，并用 EXISTS 子查询要求该订单存在非退款支付；不使用支付明细连接，避免一单多支付放大。",
			Filters: []string{
				"排除 customer_id IS NULL 的散客订单",
				"排除 customer_360.tags 含 internal-test 的内部测试客户",
			},
			TimeSemantics: MetricTimeSemantics{
				Basis:          MetricTimeEventTime,
				EventTimeField: "fact_orders.event_time",
				Timezone:       "Asia/Shanghai",
				Period:         "自然月，按下单事件时间 [月初 00:00, 下月初 00:00) 归属",
				LateDataPolicy: "D+1 截止；迟到订单按下单事件时间归属月份，月末重算一次。",
				Note:           "选择下单事件时间而不是支付处理时间：活跃是行为口径，应按下单时刻归属，避免补数与重跑改变历史月份的活跃数。",
			},
			Unit:    MetricUnit{Unit: "人", DisplayUnit: "人", Decimals: 0, Format: "#,##0"},
			Version: "v2", Owner: "客户数据域 · 顾妍",
			Certification:     MetricCertificationCertified,
			CertificationNote: "2026-11-05 客户数据域评审通过；认证只说明定义已评审，活跃客户数尚未与 CRM 系统逐月核对。",
			ChangeLog: []MetricChangeEntry{
				{Version: "v1", ChangedAt: demoDate(2026, 7, 31), ChangedBy: "顾妍", Summary: "初版：按 customer_360.last_seen_at 落在近 30 天统计。"},
				{Version: "v2", ChangedAt: demoDate(2026, 11, 5), ChangedBy: "顾妍", Summary: "改为按当月下单行为统计，避免登录行为被爬虫污染。"},
			},
			Dependencies: []MetricEntityDependency{
				demoMetricEntityDependency(entities, "entity-order", "order_id", "customer_id", "event_time"),
				demoMetricEntityDependency(entities, "entity-customer", "customer_id", "tags"),
				demoMetricEntityDependency(entities, "entity-payment", "payment_id", "order_id", "channel"),
			},
			Relationships: []MetricRelationshipDependency{
				demoMetricRelationshipDependency(relationships, "rel-order-customer"),
			},
			FanOut: MetricFanOut{
				Risk:     false,
				Source:   "",
				Handling: "支付明细只出现在 EXISTS 子查询中，不参与行数放大；客户数最终按 customer_id 去重，因此不会被一单多支付放大。",
				Note:     SemanticsFanOutNote,
			},
			Consumers: []MetricConsumer{
				demoConsumer(SemanticConsumerDashboard, "dash-customer-360", "客户 360 运营看板", "客户运营的活跃客户趋势", "看板展示月度活跃客户数与环比。"),
				demoConsumer(SemanticConsumerBI, "bi-superset-growth", "增长自助分析（Superset）", "增长团队自助拆解活跃客户结构", "自助数据集直接引用语义层字段，未复写公式。"),
				demoConsumer(SemanticConsumerAlert, "alert-active-customers-drop", "活跃客户下滑告警", "月度活跃客户同比下降超过 10% 时告警", "告警阈值由增长团队维护。"),
				demoConsumer(SemanticConsumerAgent, "agent-growth-copilot", "growth_copilot_agent", "自然语言问数：本月活跃客户与会员等级拆解", SemanticsAgentScopeNote),
			},
			VerifiedQuestions: []VerifiedQuestion{
				demoVerifiedQuestion("vq-active-customers-month", "本月活跃客户数是多少？",
					`SELECT COUNT(DISTINCT o.customer_id) AS active_customers
FROM fact_orders o
JOIN customer_360 c ON c.customer_id = o.customer_id
WHERE o.customer_id IS NOT NULL
  AND COALESCE(array_contains(c.tags, 'internal-test'), false) = false
  AND o.event_time >= TIMESTAMP '2026-12-01 00:00:00+08'
  AND o.event_time <  TIMESTAMP '2027-01-01 00:00:00+08'
  AND EXISTS (
    SELECT 1 FROM payment_wide p
    WHERE p.order_id = o.order_id AND p.channel <> 'refund'
  );`,
					"顾妍", demoDate(2026, 11, 22), "与 CRM 月活报表抽样核对，差异来自散客订单。"),
			},
			VerificationState: DataStateCollected,
			VerificationNote:  SemanticsVerificationNote,
			Conflicts:         []MetricConflict{},
			GrainUnique:       true,
			GrainNote:         "采纳口径唯一；与同义词中的「MAU（按页面访问去重）」不是同一口径，已在同义词说明中标注。",
			Note:              "演示指标：定义与消费者均为内置语义演示数据。",
			Evidence:          metricEvidence("活跃客户数"),
		},
		{
			ID: "metric-order-count", Name: "order_count", DisplayName: "订单数",
			Description: "统计期内创建的订单数量，一行一单；商品明细展开后必须先按 order_id 去重再计数。",
			Synonyms:    []string{"订单量", "单量", "order count"},
			Aggregation: MetricAggregationCount,
			Formula:     "SELECT COUNT(1) FROM (SELECT DISTINCT order_id FROM fact_orders WHERE 下单时间落在统计期) t；禁止在订单明细展开后直接 COUNT(1)。",
			Filters: []string{
				"排除已取消订单（取消标记字段未接入时为 0 条排除，需在口径说明中披露）",
				"排除内部测试客户的下单",
			},
			TimeSemantics: MetricTimeSemantics{
				Basis:          MetricTimeEventTime,
				EventTimeField: "fact_orders.event_time",
				Timezone:       "Asia/Shanghai",
				Period:         "自然日与自然月两种期间，均按 event_time 本地时区左闭右开",
				LateDataPolicy: "允许 2 天迟到；迟到订单按 event_time 归属日期重算。",
				Note:           "订单数必须跟随业务下单时刻：使用处理时间会让夜间补数把昨天的订单算到今天。",
			},
			Unit:    MetricUnit{Unit: "单", DisplayUnit: "单", Decimals: 0, Format: "#,##0"},
			Version: "v3", Owner: "交易数据域 · 陈然",
			Certification:     MetricCertificationCertified,
			CertificationNote: "2026-11-18 交易数据域评审通过；认证只说明定义已评审，订单数尚未与上游订单库逐日核对。",
			ChangeLog: []MetricChangeEntry{
				{Version: "v1", ChangedAt: demoDate(2026, 5, 31), ChangedBy: "陈然", Summary: "初版：COUNT(1) 直接统计 fact_orders。"},
				{Version: "v2", ChangedAt: demoDate(2026, 9, 30), ChangedBy: "陈然", Summary: "增加取消订单排除条件。"},
				{Version: "v3", ChangedAt: demoDate(2026, 11, 18), ChangedBy: "陈然", Summary: "补充商品明细展开后的 order_id 去重要求。"},
			},
			Dependencies: []MetricEntityDependency{
				demoMetricEntityDependency(entities, "entity-order", "order_id", "event_time", "customer_id"),
				demoMetricEntityDependency(entities, "entity-product", "sku_id"),
			},
			Relationships: []MetricRelationshipDependency{
				demoMetricRelationshipDependency(relationships, "rel-order-product"),
			},
			FanOut: MetricFanOut{
				Risk:     true,
				Source:   "rel-order-product（订单 N : N 商品）",
				Handling: "先在子查询里按 order_id 去重，再在外层 COUNT(1)；按商品切片时先聚合到 order_id 粒度再计数。",
				Note:     SemanticsFanOutNote,
			},
			Consumers: []MetricConsumer{
				demoConsumer(SemanticConsumerDashboard, "dash-orders-daily", "orders_daily 经营分析看板", "经营日报的订单量趋势", "看板按日展示订单量。"),
				demoConsumer(SemanticConsumerBI, "rpt-order-region-tableau", "订单区域收入看板（Tableau）", "区域订单量拆分", "BI 侧使用语义层的订单数指标，未自行写 COUNT。"),
				demoConsumer(SemanticConsumerAlert, "alert-order-volume-anomaly", "订单量异常告警", "小时订单量偏离 7 日均值 3σ 时告警", "告警按小时窗口计算，与日粒度口径共享同一去重规则。"),
			},
			VerifiedQuestions: []VerifiedQuestion{
				demoVerifiedQuestion("vq-order-count-day", "昨天有多少订单？",
					`SELECT COUNT(1) AS order_count
FROM (SELECT DISTINCT order_id FROM fact_orders
      WHERE event_time >= TIMESTAMP '2026-12-02 00:00:00+08'
        AND event_time <  TIMESTAMP '2026-12-03 00:00:00+08') t;`,
					"陈然", demoDate(2026, 12, 1), "与上游订单库日终对账一致。"),
			},
			VerificationState: DataStateCollected,
			VerificationNote:  SemanticsVerificationNote,
			Conflicts:         []MetricConflict{},
			GrainUnique:       true,
			GrainNote:         "采纳口径唯一；与「订单行数（含商品明细）」不是同一口径，后者不得用于经营日报。",
			Note:              "演示指标：定义与消费者均为内置语义演示数据。",
			Evidence:          metricEvidence("订单数"),
		},
		{
			ID: "metric-payment-success-rate", Name: "payment_success_rate", DisplayName: "支付成功率",
			Description: "成功支付的笔数占支付尝试笔数的比例；支付渠道对账与失败回调尚未接入，口径仍在评审。",
			Synonyms:    []string{"支付通过率", "payment success rate"},
			Aggregation: MetricAggregationRatio,
			Formula:     "SUM(成功支付笔数) / SUM(支付尝试笔数)；当前成功由 channel <> 'refund' 且 amount > 0 判定，失败与撤销标记尚未接入。",
			Filters: []string{
				"排除 channel = 'test' 的联调测试单",
				"仅统计 currency = 'CNY' 的渠道（外币渠道对账未接入）",
			},
			TimeSemantics: MetricTimeSemantics{
				Basis:          MetricTimeEventTime,
				EventTimeField: "payment_wide.settled_at",
				Timezone:       "Asia/Shanghai",
				Period:         "自然日，T+1 出数",
				LateDataPolicy: "支付结果可能延迟回调；T+1 12:00 后不再重算（对账数据未接入，无法判定迟到补单）。",
				Note:           "使用清算时间而不是处理时间：处理时间会把跨日回调记到次日，导致日成功率抖动。",
			},
			Unit:    MetricUnit{Unit: "%", DisplayUnit: "%", Decimals: 2, Format: "0.00%"},
			Version: "v1", Owner: "财务数据域 · 沈嘉",
			Certification:     MetricCertificationPendingReview,
			CertificationNote: "评审中：失败与撤销标记未接入，认证前不得对外引用；待支付渠道对账数据接入后重新评审。",
			ChangeLog: []MetricChangeEntry{
				{Version: "v1", ChangedAt: demoDate(2026, 11, 28), ChangedBy: "沈嘉", Summary: "初版草稿：按 channel 标记推导成功率，提交评审。"},
			},
			Dependencies: []MetricEntityDependency{
				demoMetricEntityDependency(entities, "entity-payment", "payment_id", "channel", "amount", "currency", "settled_at"),
			},
			Relationships: []MetricRelationshipDependency{},
			FanOut: MetricFanOut{
				Risk:     false,
				Source:   "",
				Handling: "分子与分母都在 payment_wide 内按 payment_id 去重完成，不连接订单或商品明细；若叠加订单维度必须先按 order_id 去重。",
				Note:     SemanticsFanOutNote,
			},
			Consumers: []MetricConsumer{
				demoConsumer(SemanticConsumerDashboard, "dash-orders-daily", "orders_daily 经营分析看板", "支付成功率卡片（标注评审中）", "看板已标注「评审中口径」，不进入对外汇报。"),
				demoConsumer(SemanticConsumerAlert, "alert-payment-success-drop", "支付成功率下滑告警", "日成功率低于 96% 时告警", "告警只用于内部巡检；口径变更需同步调整阈值。"),
			},
			VerifiedQuestions: []VerifiedQuestion{},
			VerificationState: DataStateNotCollected,
			VerificationNote:  "未采集：支付渠道对账数据与失败回调未接入，尚未登记任何已验证的自然语言问题与 SQL，避免用草稿口径验证草稿口径。",
			Conflicts:         []MetricConflict{},
			GrainUnique:       false,
			GrainNote:         "口径未唯一：成功判定依赖尚未接入的渠道回调标记，评审期间不得作为对外口径，也不得与历史「支付通过率」报表直接对比。",
			Note:              "演示指标：定义与消费者均为内置语义演示数据；认证状态与验证样本状态严格分离。",
			Evidence:          metricEvidence("支付成功率"),
		},
		{
			ID: "metric-inventory-turnover", Name: "inventory_turnover", DisplayName: "库存周转天数",
			Description: "近 30 天出库件数与平均在库件数之比换算的周转天数；库存侧是 CDC 镜像，时间语义为处理时间。",
			Synonyms:    []string{"周转率", "库存周转", "inventory turnover", "DSI"},
			Aggregation: MetricAggregationRatio,
			Formula:     "30 ÷ (近 30 天出库件数 ÷ 平均在库件数)；出库件数 = SUM(item.qty) 来自 fact_orders.payload.items，平均在库件数 = AVG(inventory_snapshot.on_hand) 按 (sku_id, warehouse_id) 去重后的日均值。",
			Filters: []string{
				"排除 warehouse_id 不属于履约仓字典的记录（字典未接入时按当前快照全量统计）",
				"排除 reserved > on_hand 的异常快照行，并在口径说明中披露排除量",
			},
			TimeSemantics: MetricTimeSemantics{
				Basis:          MetricTimeProcessingTime,
				EventTimeField: "",
				Timezone:       "Asia/Shanghai",
				Period:         "滚动 30 天，库存侧按处理日期分桶，出库侧按订单事件时间归属",
				LateDataPolicy: "CDC 镜像延迟 5–15 分钟；两侧时间语义不同，已在口径中分别声明，不做跨语义插值。",
				Note:           "库存侧必须使用处理时间：inventory_snapshot 是 CDC 镜像，updated_at 是镜像写入时间而不是业务事件时间，用事件时间会得出不存在的历史库存。",
			},
			Unit:    MetricUnit{Unit: "天", DisplayUnit: "天", Decimals: 1, Format: "0.0"},
			Version: "v1", Owner: "供应链域 · 周航",
			Certification:     MetricCertificationDraft,
			CertificationNote: "草稿：出库件数字段（payload.items.qty）尚未纳入数据契约，认证前不得进入经营考核。",
			ChangeLog: []MetricChangeEntry{
				{Version: "v1", ChangedAt: demoDate(2026, 11, 30), ChangedBy: "周航", Summary: "初版草稿：补充处理时间语义与 (sku_id, warehouse_id) 去重规则。"},
			},
			Dependencies: []MetricEntityDependency{
				demoMetricEntityDependency(entities, "entity-inventory", "sku_id", "warehouse_id", "on_hand", "reserved", "updated_at"),
				demoMetricEntityDependency(entities, "entity-product", "sku_id"),
				demoMetricEntityDependency(entities, "entity-order", "order_id", "payload", "event_time"),
			},
			Relationships: []MetricRelationshipDependency{
				demoMetricRelationshipDependency(relationships, "rel-product-inventory"),
				demoMetricRelationshipDependency(relationships, "rel-order-product"),
			},
			FanOut: MetricFanOut{
				Risk:     true,
				Source:   "rel-product-inventory（商品 1 : N 库存）与 rel-order-product（订单 N : N 商品）",
				Handling: "先按 (sku_id, warehouse_id) 去重再求日均在库量；出库侧先按 order_id 去重后再展开商品，避免同一订单的重复出库件数。",
				Note:     SemanticsFanOutNote,
			},
			Consumers: []MetricConsumer{
				demoConsumer(SemanticConsumerDashboard, "dash-inventory-health", "库存健康看板 inventory_health", "库存周转与滞销预警", "看板标注草稿口径，不进入考核。"),
				demoConsumer(SemanticConsumerAlert, "alert-inventory-turnover-low", "库存周转恶化告警", "周转天数连续 7 天高于目标 30% 时告警", "告警只在内部群通知，未对外推送。"),
			},
			VerifiedQuestions: []VerifiedQuestion{
				demoVerifiedQuestion("vq-inventory-turnover-warehouse", "近 30 天 101 仓的库存周转天数是多少？",
					`WITH stock AS (
  SELECT sku_id, warehouse_id, AVG(on_hand) AS avg_on_hand
  FROM inventory_snapshot
  WHERE warehouse_id = 101 AND reserved <= on_hand
    AND updated_at >= CURRENT_TIMESTAMP - INTERVAL '30' DAY
  GROUP BY 1, 2
), outbound AS (
  SELECT SUM(i.qty) AS outbound_qty
  FROM fact_orders o LATERAL VIEW explode(o.payload.items) item AS i
  WHERE o.warehouse_id = 101
    AND o.event_time >= CURRENT_TIMESTAMP - INTERVAL '30' DAY
)
SELECT 30 / (o.outbound_qty / NULLIF(s.total_on_hand, 0)) AS turnover_days
FROM outbound o CROSS JOIN (SELECT SUM(avg_on_hand) AS total_on_hand FROM stock) s;`,
					"周航", demoDate(2026, 12, 1), "101 仓试点核对：与 WMS 出库报表差异 4%，来自异常快照排除。"),
			},
			VerificationState: DataStateCollected,
			VerificationNote:  SemanticsVerificationNote,
			Conflicts:         []MetricConflict{},
			GrainUnique:       true,
			GrainNote:         "采纳口径唯一；按仓加权与按 SKU 简单平均的差异已在 SQL 样本中固定为按仓汇总后再换算。",
			Note:              "演示指标：定义与消费者均为内置语义演示数据；处理时间语义是演示模型的关键差异点。",
			Evidence:          metricEvidence("库存周转天数"),
		},
		{
			ID: "metric-refund-rate", Name: "refund_rate", DisplayName: "退款率",
			Description: "退款单数占支付成功单数的比例；旧口径按金额计算，本指标已弃用并将由金额口径取代。",
			Synonyms:    []string{"退款比例", "退款率", "refund rate"},
			Aggregation: MetricAggregationRatio,
			Formula:     "COUNT(DISTINCT refund.payment_id) / COUNT(DISTINCT paid.payment_id)，refund 为 channel = 'refund' 的记录，paid 为非退款记录；两侧均先按 payment_id 去重。",
			Filters: []string{
				"排除 channel = 'test' 的联调测试单",
				"退款按 refund.settled_at 归属期间，不回改原支付月份",
			},
			TimeSemantics: MetricTimeSemantics{
				Basis:          MetricTimeEventTime,
				EventTimeField: "payment_wide.settled_at",
				Timezone:       "Asia/Shanghai",
				Period:         "自然月，按退款发生时间归属",
				LateDataPolicy: "退款可跨月发生；跨月退款计入退款发生月，不追溯修改历史月份。",
				Note:           "使用退款发生时间而不是原支付时间：退款率衡量的是当期退款压力，跨月归属到原支付月会掩盖当月问题。",
			},
			Unit:    MetricUnit{Unit: "%", DisplayUnit: "%", Decimals: 2, Format: "0.00%"},
			Version: "v5", Owner: "财务数据域 · 沈嘉",
			Certification:     MetricCertificationDeprecated,
			CertificationNote: "已弃用：按单数口径无法反映退款金额影响，财务将改用按金额口径；替代口径尚未认证，看板在替代口径认证前继续展示本指标并标注弃用。",
			ChangeLog: []MetricChangeEntry{
				{Version: "v1", ChangedAt: demoDate(2026, 3, 31), ChangedBy: "沈嘉", Summary: "初版：按退款金额 ÷ 支付金额。"},
				{Version: "v2", ChangedAt: demoDate(2026, 6, 30), ChangedBy: "沈嘉", Summary: "改为按单数计算，与客服工单口径对齐。"},
				{Version: "v3", ChangedAt: demoDate(2026, 9, 30), ChangedBy: "沈嘉", Summary: "增加跨月退款归属规则。"},
				{Version: "v4", ChangedAt: demoDate(2026, 10, 31), ChangedBy: "沈嘉", Summary: "补充 payment_id 去重，修复一单多退款导致的放大。"},
				{Version: "v5", ChangedAt: demoDate(2026, 11, 29), ChangedBy: "沈嘉", Summary: "标记弃用：准备切换到按金额口径 refund_amount_rate。"},
			},
			Dependencies: []MetricEntityDependency{
				demoMetricEntityDependency(entities, "entity-payment", "payment_id", "order_id", "channel", "amount", "settled_at"),
				demoMetricEntityDependency(entities, "entity-order", "order_id"),
			},
			Relationships: []MetricRelationshipDependency{
				demoMetricRelationshipDependency(relationships, "rel-order-payment"),
			},
			FanOut: MetricFanOut{
				Risk:     true,
				Source:   "rel-order-payment（订单 1 : N 支付，含退款记录）",
				Handling: "退款侧与支付侧都先按 payment_id 去重再计数；禁止按 order_id 计数后退款笔数被一单多退款放大。",
				Note:     SemanticsFanOutNote,
			},
			Consumers: []MetricConsumer{
				demoConsumer(SemanticConsumerDashboard, "dash-orders-daily", "orders_daily 经营分析看板", "退款率卡片（标注已弃用）", "看板保留该指标并标注弃用，替代口径认证后下线。"),
				demoConsumer(SemanticConsumerBI, "rpt-finance-settlement", "财务清结算日报", "退款率日报（迁移中）", "BI 报表仍使用按单数口径，迁移计划见弃用说明。"),
				demoConsumer(SemanticConsumerAlert, "alert-refund-rate-high", "退款率异常告警", "月退款率高于 3% 时告警", "告警依赖旧口径，替代口径认证后需同步迁移。"),
			},
			VerifiedQuestions: []VerifiedQuestion{
				demoVerifiedQuestion("vq-refund-rate-month", "11 月退款率是多少？",
					`SELECT
  COUNT(DISTINCT CASE WHEN channel = 'refund' THEN payment_id END) AS refund_orders,
  COUNT(DISTINCT CASE WHEN channel <> 'refund' THEN payment_id END) AS paid_orders,
  refund_orders / NULLIF(paid_orders, 0) AS refund_rate
FROM payment_wide
WHERE settled_at >= TIMESTAMP '2026-11-01 00:00:00+08'
  AND settled_at <  TIMESTAMP '2026-12-01 00:00:00+08'
  AND channel <> 'test';`,
					"沈嘉", demoDate(2026, 11, 29), "与客服退款工单月报核对，差异 0.15 个百分点。"),
			},
			VerificationState: DataStateCollected,
			VerificationNote:  SemanticsVerificationNote,
			Conflicts: []MetricConflict{
				{
					ID:          "conflict-refund-amount-vs-count",
					Label:       "按金额 vs 按单数",
					Description: "财务认为按金额口径更能反映收入影响，客服工单按单数统计，两套口径在 2026 年并行使用，月度差异 0.4–1.1 个百分点。",
					Alternatives: []string{
						"按金额：SUM(退款金额) ÷ SUM(支付金额)（v1 口径，即将重新启用）",
						"按单数：COUNT(退款单) ÷ COUNT(支付单)（v2–v5 口径，当前保留展示）",
					},
					Decision:  "按单数（仅作为过渡展示口径）",
					Rationale: "单数口径与客服工单一致、可比性最好；但财务需要金额口径衡量收入影响，因此本指标标记弃用而不是直接删除，避免看板断链，替代口径 refund_amount_rate 认证后切换。",
					DecidedBy: "财务数据域 · 沈嘉",
					DecidedAt: demoDate(2026, 11, 29),
				},
			},
			GrainUnique: true,
			GrainNote:   "当前展示口径唯一（按单数）；替代的按金额口径尚未认证，不进入对外口径清单。",
			Note:        "演示指标：定义与消费者均为内置语义演示数据；弃用不等于已下线，消费者仍在使用。",
			Evidence:    metricEvidence("退款率"),
		},
	}
}

// demoTime 固定演示数据里的业务时间戳，保证测试可重复。
func demoDate(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 9, 0, 0, 0, time.UTC)
}

// demoAssetRole 返回资产在语义层中的角色与解释。
func demoAssetRole(assetID string) (SemanticAssetRole, string) {
	switch assetID {
	case "orders":
		return SemanticAssetRoleFact, "订单事实表：语义层的核心事实实体，多数订单类指标以 order_id 为粒度。"
	case "payment":
		return SemanticAssetRoleFact, "支付事实表：金额类指标的来源，也是订单金额与退款率的主要 fan-out 来源。"
	case "customer":
		return SemanticAssetRoleDimension, "客户维度表：提供客户属性与标签，被订单与支付指标引用。"
	case "inventory":
		return SemanticAssetRoleBridge, "库存 bridge 表：同时承载库存事实与商品 / 仓库维度，粒度是 SKU × 仓库。"
	default:
		return SemanticAssetRoleFact, ""
	}
}

// demoSemantics 构造内置语义演示域。它只依赖演示目录（资产 ID / 名称 / 字段）。
func demoSemantics(assets []Asset, now time.Time) *semanticDomain {
	domain := &semanticDomain{
		now:                    now.UTC(),
		metrics:                map[string]MetricDefinitionDetail{},
		metricOrder:            []string{},
		entities:               map[string]SemanticEntity{},
		entityOrder:            []string{},
		relationships:          map[string]EntityRelationship{},
		relationshipOrder:      []string{},
		assetRoles:             map[string]SemanticAssetRole{},
		assetRoleNotes:         map[string]string{},
		catalogAssetNames:      map[string]string{},
		catalogAssetNamespaces: map[string]string{},
		catalogAssetIDs:        make([]string, 0, len(assets)),
	}
	for _, asset := range assets {
		domain.catalogAssetIDs = append(domain.catalogAssetIDs, asset.ID)
		domain.catalogAssetNames[asset.ID] = asset.Name
		domain.catalogAssetNamespaces[asset.ID] = asset.Namespace
		if role, note := demoAssetRole(asset.ID); note != "" {
			domain.assetRoles[asset.ID] = role
			domain.assetRoleNotes[asset.ID] = note
		}
	}
	for _, entity := range demoEntities() {
		if _, ok := domain.catalogAssetNames[entity.AssetID]; !ok {
			continue
		}
		domain.entities[entity.ID] = entity
		domain.entityOrder = append(domain.entityOrder, entity.ID)
	}
	for _, relationship := range demoRelationships() {
		domain.relationships[relationship.ID] = relationship
		domain.relationshipOrder = append(domain.relationshipOrder, relationship.ID)
	}
	for _, metric := range demoMetrics(domain.entities, domain.relationships) {
		domain.metrics[metric.ID] = metric
		domain.metricOrder = append(domain.metricOrder, metric.ID)
	}
	return domain
}

// ---------------------------------------------------------------------------
// 深拷贝
// ---------------------------------------------------------------------------

func cloneSemanticEntity(in SemanticEntity) SemanticEntity {
	out := in
	out.PrimaryKey = append([]string{}, in.PrimaryKey...)
	out.Dimensions = append([]string{}, in.Dimensions...)
	return out
}

func cloneEntityRelationship(in EntityRelationship) EntityRelationship {
	return in
}

func cloneMetricDefinition(in MetricDefinitionDetail) MetricDefinitionDetail {
	out := in
	out.Synonyms = append([]string{}, in.Synonyms...)
	out.Filters = append([]string{}, in.Filters...)
	out.ChangeLog = append([]MetricChangeEntry{}, in.ChangeLog...)
	out.Dependencies = append([]MetricEntityDependency{}, in.Dependencies...)
	for index := range out.Dependencies {
		out.Dependencies[index].Fields = append([]string{}, in.Dependencies[index].Fields...)
	}
	out.Relationships = append([]MetricRelationshipDependency{}, in.Relationships...)
	out.Consumers = append([]MetricConsumer{}, in.Consumers...)
	out.VerifiedQuestions = append([]VerifiedQuestion{}, in.VerifiedQuestions...)
	out.Conflicts = append([]MetricConflict{}, in.Conflicts...)
	for index := range out.Conflicts {
		out.Conflicts[index].Alternatives = append([]string{}, in.Conflicts[index].Alternatives...)
	}
	return out
}

func cloneMetricSummary(in MetricDefinitionSummary) MetricDefinitionSummary {
	out := in
	out.DependencyAssetIDs = append([]string{}, in.DependencyAssetIDs...)
	out.DependencyAssetNames = append([]string{}, in.DependencyAssetNames...)
	out.ConsumerKinds = append([]SemanticConsumerKind{}, in.ConsumerKinds...)
	return out
}

func (d *semanticDomain) clone() *semanticDomain {
	if d == nil {
		return nil
	}
	out := &semanticDomain{
		now:                    d.now,
		metrics:                make(map[string]MetricDefinitionDetail, len(d.metrics)),
		metricOrder:            append([]string{}, d.metricOrder...),
		entities:               make(map[string]SemanticEntity, len(d.entities)),
		entityOrder:            append([]string{}, d.entityOrder...),
		relationships:          make(map[string]EntityRelationship, len(d.relationships)),
		relationshipOrder:      append([]string{}, d.relationshipOrder...),
		assetRoles:             make(map[string]SemanticAssetRole, len(d.assetRoles)),
		assetRoleNotes:         make(map[string]string, len(d.assetRoleNotes)),
		catalogAssetNames:      make(map[string]string, len(d.catalogAssetNames)),
		catalogAssetNamespaces: make(map[string]string, len(d.catalogAssetNamespaces)),
		catalogAssetIDs:        append([]string{}, d.catalogAssetIDs...),
	}
	for key, value := range d.metrics {
		out.metrics[key] = cloneMetricDefinition(value)
	}
	for key, value := range d.entities {
		out.entities[key] = cloneSemanticEntity(value)
	}
	for key, value := range d.relationships {
		out.relationships[key] = cloneEntityRelationship(value)
	}
	for key, value := range d.assetRoles {
		out.assetRoles[key] = value
	}
	for key, value := range d.assetRoleNotes {
		out.assetRoleNotes[key] = value
	}
	for key, value := range d.catalogAssetNames {
		out.catalogAssetNames[key] = value
	}
	for key, value := range d.catalogAssetNamespaces {
		out.catalogAssetNamespaces[key] = value
	}
	return out
}

// ---------------------------------------------------------------------------
// State 接口
// ---------------------------------------------------------------------------

// SemanticMetrics 返回全量指标注册表 Collection[MetricDefinitionSummary]。
// 认证覆盖统计、fan-out 风险数与缺验证样本数由前端基于同一份摘要计算，
// 后端不额外提供一套可能与明细不一致的统计口径。
func (s *State) SemanticMetrics() (Collection[MetricDefinitionSummary], error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	evidence := demoSemanticsEvidence("指标注册表 · 全量演示指标")
	if s.semantics == nil {
		return NewMissingCollection[MetricDefinitionSummary](
			DataStateNotConnected,
			"语义演示域尚未初始化：控制面没有挂载指标定义",
			evidence,
		)
	}
	items := make([]MetricDefinitionSummary, 0, len(s.semantics.metricOrder))
	for _, metricID := range s.semantics.metricOrder {
		definition, ok := s.semantics.metrics[metricID]
		if !ok {
			continue
		}
		items = append(items, cloneMetricSummary(definition.Summary()))
	}
	return NewCollection(items, evidence), nil
}

// SemanticMetric 返回单个指标定义 Record[MetricDefinitionDetail]。
// 未知指标返回 ErrSemanticsMetricUnknown，由 handler 转成 404 + not-connected。
func (s *State) SemanticMetric(metricID string) (Record[MetricDefinitionDetail], error) {
	id := strings.TrimSpace(metricID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.semantics == nil {
		return NewMissingRecord[MetricDefinitionDetail](
			DataStateNotConnected,
			"语义演示域尚未初始化：控制面没有挂载指标定义",
			demoSemanticsEvidence("指标定义 · 演示域未初始化"),
		)
	}
	definition, ok := s.semantics.metrics[id]
	if !ok {
		return Record[MetricDefinitionDetail]{}, ErrSemanticsMetricUnknown
	}
	cloned := cloneMetricDefinition(definition)
	return NewRecord(&cloned, cloned.Evidence), nil
}

// AssetSemantics 返回资产在语义层中的角色、实体、指标与关系 Record[AssetSemantics]。
// 已知资产但尚未纳入语义模型时返回 not-collected（不是 404，也不是空对象）。
func (s *State) AssetSemantics(assetID string) (Record[AssetSemantics], error) {
	id := strings.TrimSpace(assetID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.semantics == nil {
		return NewMissingRecord[AssetSemantics](
			DataStateNotConnected,
			"语义演示域尚未初始化：控制面没有挂载语义定义",
			demoSemanticsEvidence("资产语义 · 演示域未初始化"),
		)
	}
	assetName, known := s.semantics.catalogAssetNames[id]
	if !known {
		return Record[AssetSemantics]{}, ErrSemanticsAssetUnknown
	}
	evidence := demoSemanticsEvidence("资产语义 · " + assetName)
	role, roleNote := s.semantics.assetRoles[id], s.semantics.assetRoleNotes[id]
	if roleNote == "" {
		return NewMissingRecord[AssetSemantics](DataStateNotCollected, SemanticsAssetNotModeledReason, evidence)
	}
	semantics := AssetSemantics{
		AssetID:       id,
		AssetName:     assetName,
		Namespace:     s.semantics.catalogAssetNamespaces[id],
		Role:          role,
		RoleNote:      roleNote,
		Entities:      []SemanticEntity{},
		Metrics:       []MetricDefinitionSummary{},
		Relationships: []EntityRelationship{},
		Note:          "演示语义层：实体、关系与指标均为内置演示编排；资产与字段引用当前演示目录，未连接真实语义层。",
		Evidence:      evidence,
	}
	for _, entityID := range s.semantics.entityOrder {
		entity := s.semantics.entities[entityID]
		if entity.AssetID == id {
			semantics.Entities = append(semantics.Entities, cloneSemanticEntity(entity))
		}
	}
	for _, metricID := range s.semantics.metricOrder {
		definition := s.semantics.metrics[metricID]
		summary := definition.Summary()
		for _, dependencyAssetID := range summary.DependencyAssetIDs {
			if dependencyAssetID == id {
				semantics.Metrics = append(semantics.Metrics, cloneMetricSummary(summary))
				break
			}
		}
	}
	entityIDs := map[string]bool{}
	for _, entity := range semantics.Entities {
		entityIDs[entity.ID] = true
	}
	for _, relationshipID := range s.semantics.relationshipOrder {
		relationship := s.semantics.relationships[relationshipID]
		if entityIDs[relationship.LeftEntityID] || entityIDs[relationship.RightEntityID] {
			semantics.Relationships = append(semantics.Relationships, cloneEntityRelationship(relationship))
		}
	}
	return NewRecord(&semantics, semantics.Evidence), nil
}
