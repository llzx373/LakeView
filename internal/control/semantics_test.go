package control

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// 辅助函数
// ---------------------------------------------------------------------------

func semanticsForTest(t *testing.T) *State {
	t.Helper()
	state := NewState()
	if state.semantics == nil {
		t.Fatal("控制面必须初始化语义演示域")
	}
	return state
}

func semanticMetricsForTest(t *testing.T, state *State) []MetricDefinitionSummary {
	t.Helper()
	collection, err := state.SemanticMetrics()
	if err != nil {
		t.Fatalf("读取指标注册表失败：%v", err)
	}
	if collection.State != DataStateCollected || len(collection.Items) == 0 {
		t.Fatalf("指标注册表必须是 collected 且非空：%+v", collection)
	}
	return collection.Items
}

func semanticMetricForTest(t *testing.T, state *State, id string) MetricDefinitionDetail {
	t.Helper()
	record, err := state.SemanticMetric(id)
	if err != nil {
		t.Fatalf("读取指标 %q 失败：%v", id, err)
	}
	if record.State != DataStateCollected || record.Value == nil {
		t.Fatalf("指标 %q 必须是 collected 且带 value：%+v", id, record)
	}
	return *record.Value
}

func semanticAssetForTest(t *testing.T, state *State, assetID string) AssetSemantics {
	t.Helper()
	record, err := state.AssetSemantics(assetID)
	if err != nil {
		t.Fatalf("读取资产 %q 的语义定义失败：%v", assetID, err)
	}
	if record.State != DataStateCollected || record.Value == nil {
		t.Fatalf("资产 %q 的语义定义必须是 collected 且带 value：%+v", assetID, record)
	}
	return *record.Value
}

func assertDemoSemanticsEvidence(t *testing.T, label string, meta EvidenceMeta) {
	t.Helper()
	if !meta.Valid() || meta.Origin != OriginDemo {
		t.Errorf("%s 必须是合法的 demo 证据：%+v", label, meta)
	}
	if meta.Source != SemanticsDemoSource {
		t.Errorf("%s 的 source 必须是 %q，得到 %q", label, SemanticsDemoSource, meta.Source)
	}
	if meta.ObservedAt != nil {
		t.Errorf("%s 是演示数据，不能声明观测时间：%v", label, meta.ObservedAt)
	}
	if !meta.IsEstimate {
		t.Errorf("%s 的 isEstimate 必须为 true：%+v", label, meta)
	}
	if strings.TrimSpace(meta.Window) == "" || strings.TrimSpace(meta.Retention) == "" {
		t.Errorf("%s 必须写明统计窗口与保留范围：%+v", label, meta)
	}
}

// ---------------------------------------------------------------------------
// 定义校验
// ---------------------------------------------------------------------------

func TestSemanticDemoDefinitionsValidate(t *testing.T) {
	state := semanticsForTest(t)
	domain := state.semantics

	for _, entityID := range domain.entityOrder {
		entity := domain.entities[entityID]
		if err := ValidateSemanticEntity(entity); err != nil {
			t.Errorf("实体 %s 定义非法：%v", entityID, err)
		}
		assertDemoSemanticsEvidence(t, "实体 "+entityID, entity.Evidence)
	}
	for _, relationshipID := range domain.relationshipOrder {
		relationship := domain.relationships[relationshipID]
		if err := ValidateEntityRelationship(relationship, domain.entities); err != nil {
			t.Errorf("关系 %s 定义非法：%v", relationshipID, err)
		}
		assertDemoSemanticsEvidence(t, "关系 "+relationshipID, relationship.Evidence)
	}
	for _, metricID := range domain.metricOrder {
		definition := domain.metrics[metricID]
		if err := ValidateMetricDefinition(definition); err != nil {
			t.Errorf("指标 %s 定义非法：%v", metricID, err)
		}
		assertDemoSemanticsEvidence(t, "指标 "+metricID, definition.Evidence)
		for _, consumer := range definition.Consumers {
			assertDemoSemanticsEvidence(t, "指标 "+metricID+" 消费者 "+consumer.ID, consumer.Evidence)
		}
	}
}

func TestSemanticMetricRequiresFormulaAggregationAndTimeSemantics(t *testing.T) {
	state := semanticsForTest(t)
	base := semanticMetricForTest(t, state, "metric-net-revenue")

	missingFormula := cloneMetricDefinition(base)
	missingFormula.Formula = "   "
	if err := ValidateMetricDefinition(missingFormula); err == nil || !strings.Contains(err.Error(), "计算公式") {
		t.Errorf("缺少公式必须被拒绝，得到 %v", err)
	}

	badAggregation := cloneMetricDefinition(base)
	badAggregation.Aggregation = MetricAggregation("median")
	if err := ValidateMetricDefinition(badAggregation); err == nil {
		t.Error("未知聚合方式必须被拒绝")
	}

	missingTimezone := cloneMetricDefinition(base)
	missingTimezone.TimeSemantics.Timezone = ""
	if err := ValidateMetricDefinition(missingTimezone); err == nil || !strings.Contains(err.Error(), "时区") {
		t.Errorf("缺少时区必须被拒绝，得到 %v", err)
	}

	missingPeriod := cloneMetricDefinition(base)
	missingPeriod.TimeSemantics.Period = ""
	if err := ValidateMetricDefinition(missingPeriod); err == nil || !strings.Contains(err.Error(), "期间") {
		t.Errorf("缺少期间定义必须被拒绝，得到 %v", err)
	}

	eventTimeWithoutField := cloneMetricDefinition(base)
	eventTimeWithoutField.TimeSemantics.EventTimeField = ""
	if err := ValidateMetricDefinition(eventTimeWithoutField); err == nil || !strings.Contains(err.Error(), "事件时间字段") {
		t.Errorf("事件时间缺少字段必须被拒绝，得到 %v", err)
	}

	processingTimeWithField := cloneMetricDefinition(base)
	processingTimeWithField.TimeSemantics.Basis = MetricTimeProcessingTime
	if err := ValidateMetricDefinition(processingTimeWithField); err == nil || !strings.Contains(err.Error(), "处理时间") {
		t.Errorf("处理时间不能声明事件时间字段，得到 %v", err)
	}

	// 演示数据里必须同时存在事件时间与处理时间两种口径。
	bases := map[MetricTimeBasis]int{}
	for _, metricID := range state.semantics.metricOrder {
		bases[state.semantics.metrics[metricID].TimeSemantics.Basis]++
	}
	for _, basis := range MetricTimeBases() {
		if bases[basis] == 0 {
			t.Errorf("演示指标必须覆盖时间语义 %q", basis)
		}
	}
	// 处理时间口径不得凭空声明事件时间字段。
	inventory := semanticMetricForTest(t, state, "metric-inventory-turnover")
	if inventory.TimeSemantics.Basis != MetricTimeProcessingTime || inventory.TimeSemantics.EventTimeField != "" {
		t.Errorf("库存周转必须使用处理时间且不声明事件时间字段：%+v", inventory.TimeSemantics)
	}
}

func TestSemanticManyToManyRequiresDedupRule(t *testing.T) {
	state := semanticsForTest(t)
	var manyToMany EntityRelationship
	found := false
	for _, relationshipID := range state.semantics.relationshipOrder {
		relationship := state.semantics.relationships[relationshipID]
		if relationship.Cardinality == CardinalityManyToMany {
			manyToMany = relationship
			found = true
			break
		}
	}
	if !found {
		t.Fatal("演示关系必须至少包含一条多对多关系")
	}
	if strings.TrimSpace(manyToMany.DedupRule) == "" {
		t.Errorf("多对多关系 %s 必须给出防重复计数规则", manyToMany.ID)
	}
	if !manyToMany.FanOutRisk || strings.TrimSpace(manyToMany.FanOutNote) == "" {
		t.Errorf("多对多关系 %s 必须标记 fan-out 风险并说明原因：%+v", manyToMany.ID, manyToMany)
	}

	missingDedup := manyToMany
	missingDedup.DedupRule = ""
	if err := ValidateEntityRelationship(missingDedup, state.semantics.entities); err == nil || !strings.Contains(err.Error(), "防重复计数规则") {
		t.Errorf("多对多关系缺少防重复规则必须被拒绝，得到 %v", err)
	}

	missingRisk := manyToMany
	missingRisk.FanOutRisk = false
	missingRisk.FanOutNote = ""
	if err := ValidateEntityRelationship(missingRisk, state.semantics.entities); err == nil {
		t.Error("多对多关系未标记 fan-out 风险必须被拒绝")
	}

	oneToMany := state.semantics.relationships["rel-order-payment"]
	oneToManyNoDedup := oneToMany
	oneToManyNoDedup.DedupRule = ""
	if err := ValidateEntityRelationship(oneToManyNoDedup, state.semantics.entities); err == nil {
		t.Error("一对多关系缺少防重复规则必须被拒绝")
	}
	// 多对一不需要强制去重规则，但演示数据仍给出可读说明。
	manyToOne := state.semantics.relationships["rel-order-customer"]
	if manyToOne.Cardinality != CardinalityManyToOne {
		t.Fatalf("订单归属客户应为多对一，得到 %q", manyToOne.Cardinality)
	}
	if err := ValidateEntityRelationship(manyToOne, state.semantics.entities); err != nil {
		t.Errorf("多对一关系本身应合法：%v", err)
	}
	if strings.TrimSpace(manyToOne.FanOutNote) == "" {
		t.Error("即使不标记 fan-out，也必须说明为何不会放大")
	}
}

func TestSemanticFanOutJudgement(t *testing.T) {
	cases := []struct {
		cardinality EntityCardinality
		dedup       bool
		fanOut      bool
	}{
		{CardinalityOneToOne, false, false},
		{CardinalityManyToOne, false, false},
		{CardinalityOneToMany, true, true},
		{CardinalityManyToMany, true, true},
	}
	for _, testCase := range cases {
		if got := testCase.cardinality.RequiresDedupRule(); got != testCase.dedup {
			t.Errorf("基数 %q 的 RequiresDedupRule 应为 %v，得到 %v", testCase.cardinality, testCase.dedup, got)
		}
		if got := FanOutRequired(testCase.cardinality); got != testCase.fanOut {
			t.Errorf("基数 %q 的 FanOutRequired 应为 %v，得到 %v", testCase.cardinality, testCase.fanOut, got)
		}
	}

	state := semanticsForTest(t)
	fanOutMetrics := 0
	for _, metricID := range state.semantics.metricOrder {
		definition := state.semantics.metrics[metricID]
		if definition.FanOut.Risk {
			fanOutMetrics++
			if strings.TrimSpace(definition.FanOut.Source) == "" || strings.TrimSpace(definition.FanOut.Handling) == "" {
				t.Errorf("指标 %s 标记 fan-out 风险时必须给出来源与处理方式：%+v", metricID, definition.FanOut)
			}
		} else if strings.TrimSpace(definition.FanOut.Handling) == "" {
			t.Errorf("指标 %s 未标记 fan-out 风险时也必须说明为何不会被放大", metricID)
		}
		// 依赖了需要去重的关系时，关系副本必须带防重复规则。
		for _, relationship := range definition.Relationships {
			if relationship.Cardinality.RequiresDedupRule() && strings.TrimSpace(relationship.DedupRule) == "" {
				t.Errorf("指标 %s 依赖关系 %s 必须带防重复计数规则", metricID, relationship.RelationshipID)
			}
			source, ok := state.semantics.relationships[relationship.RelationshipID]
			if !ok {
				t.Errorf("指标 %s 依赖了不存在的关系 %s", metricID, relationship.RelationshipID)
				continue
			}
			// 指标侧的关系副本由关系注册表派生，基数、规则与风险标记不得漂移。
			if relationship.Cardinality != source.Cardinality || relationship.DedupRule != source.DedupRule || relationship.FanOutRisk != source.FanOutRisk {
				t.Errorf("指标 %s 的关系副本 %s 与注册表不一致：%+v vs %+v", metricID, relationship.RelationshipID, relationship, source)
			}
		}
	}
	if fanOutMetrics == 0 {
		t.Fatal("演示指标必须至少有一个被标记 fan-out 风险")
	}
	// 标记风险的指标必须真的引用了会放大的关系。
	revenue := semanticMetricForTest(t, state, "metric-net-revenue")
	if !revenue.FanOut.Risk || revenue.FanOut.Source == "" {
		t.Errorf("净收入必须标记 fan-out 风险并给出来源：%+v", revenue.FanOut)
	}
}

func TestSemanticChangeLogOrdering(t *testing.T) {
	state := semanticsForTest(t)
	base := semanticMetricForTest(t, state, "metric-net-revenue")

	unordered := cloneMetricDefinition(base)
	unordered.ChangeLog[0], unordered.ChangeLog[1] = unordered.ChangeLog[1], unordered.ChangeLog[0]
	if err := ValidateMetricDefinition(unordered); err == nil || !strings.Contains(err.Error(), "升序") {
		t.Errorf("变更记录乱序必须被拒绝，得到 %v", err)
	}

	versionMismatch := cloneMetricDefinition(base)
	versionMismatch.Version = "v9"
	if err := ValidateMetricDefinition(versionMismatch); err == nil || !strings.Contains(err.Error(), "最后一条") {
		t.Errorf("当前版本与变更记录最后一条不一致必须被拒绝，得到 %v", err)
	}

	emptyLog := cloneMetricDefinition(base)
	emptyLog.ChangeLog = nil
	if err := ValidateMetricDefinition(emptyLog); err == nil || !strings.Contains(err.Error(), "变更记录") {
		t.Errorf("没有变更记录必须被拒绝，得到 %v", err)
	}

	// 演示数据的每条变更记录都必须完整且按时间升序。
	for _, metricID := range state.semantics.metricOrder {
		definition := state.semantics.metrics[metricID]
		var previous time.Time
		for index, entry := range definition.ChangeLog {
			if entry.ChangedAt.IsZero() || strings.TrimSpace(entry.ChangedBy) == "" || strings.TrimSpace(entry.Summary) == "" {
				t.Errorf("指标 %s 的第 %d 条变更记录不完整：%+v", metricID, index+1, entry)
			}
			if index > 0 && entry.ChangedAt.Before(previous) {
				t.Errorf("指标 %s 的变更记录未按时间升序", metricID)
			}
			previous = entry.ChangedAt
		}
		if last := definition.ChangeLog[len(definition.ChangeLog)-1].Version; last != definition.Version {
			t.Errorf("指标 %s 的当前版本 %q 与最后一条记录 %q 不一致", metricID, definition.Version, last)
		}
	}
}

func TestSemanticConflictAndGrainUniqueness(t *testing.T) {
	state := semanticsForTest(t)
	conflictMetrics := 0
	for _, metricID := range state.semantics.metricOrder {
		definition := state.semantics.metrics[metricID]
		if len(definition.Conflicts) > 0 {
			conflictMetrics++
		}
		for _, conflict := range definition.Conflicts {
			if strings.TrimSpace(conflict.Decision) == "" || strings.TrimSpace(conflict.Rationale) == "" {
				t.Errorf("指标 %s 的口径冲突 %s 必须给出采纳口径与理由", metricID, conflict.ID)
			}
			if len(conflict.Alternatives) < 2 {
				t.Errorf("指标 %s 的口径冲突 %s 必须列出至少两个候选口径", metricID, conflict.ID)
			}
			if strings.TrimSpace(conflict.DecidedBy) == "" || conflict.DecidedAt.IsZero() {
				t.Errorf("指标 %s 的口径冲突 %s 必须有决策人与时间", metricID, conflict.ID)
			}
		}
		if !definition.GrainUnique && strings.TrimSpace(definition.GrainNote) == "" {
			t.Errorf("指标 %s 声明口径未唯一时必须说明原因", metricID)
		}
		if strings.TrimSpace(definition.GrainNote) == "" {
			t.Errorf("指标 %s 必须能回答口径是否唯一", metricID)
		}
	}
	if conflictMetrics < 2 {
		t.Errorf("演示指标至少要有 2 个存在历史口径冲突，得到 %d", conflictMetrics)
	}

	// 未决口径：口径不唯一且没有冲突记录也必须有说明。
	unresolved := semanticMetricForTest(t, state, "metric-payment-success-rate")
	if unresolved.GrainUnique {
		t.Error("支付成功率的口径尚未唯一，grainUnique 必须为 false")
	}
	if !strings.Contains(unresolved.GrainNote, "未唯一") {
		t.Errorf("未决口径必须明确说明未唯一：%q", unresolved.GrainNote)
	}
	if unresolved.VerificationState != DataStateNotCollected || len(unresolved.VerifiedQuestions) != 0 {
		t.Errorf("支付成功率没有验证样本，必须是 not-collected 且清单为空：%+v", unresolved)
	}

	missingRationale := cloneMetricDefinition(semanticMetricForTest(t, state, "metric-net-revenue"))
	missingRationale.Conflicts[0].Rationale = ""
	if err := ValidateMetricDefinition(missingRationale); err == nil || !strings.Contains(err.Error(), "采纳口径与理由") {
		t.Errorf("冲突缺少采用理由必须被拒绝，得到 %v", err)
	}
}

func TestSemanticVerifiedSamplesStayVerified(t *testing.T) {
	state := semanticsForTest(t)
	sampled := 0
	unsampled := 0
	totalQuestions := 0
	for _, metricID := range state.semantics.metricOrder {
		definition := state.semantics.metrics[metricID]
		if len(definition.VerifiedQuestions) == 0 {
			unsampled++
			if definition.VerificationState != DataStateNotCollected {
				t.Errorf("指标 %s 没有验证样本时必须是 not-collected，得到 %q", metricID, definition.VerificationState)
			}
			if strings.TrimSpace(definition.VerificationNote) == "" {
				t.Errorf("指标 %s 没有验证样本时必须说明未采集原因", metricID)
			}
			continue
		}
		sampled++
		if definition.VerificationState != DataStateCollected {
			t.Errorf("指标 %s 有验证样本时必须是 collected，得到 %q", metricID, definition.VerificationState)
		}
		for _, question := range definition.VerifiedQuestions {
			totalQuestions++
			if strings.TrimSpace(question.Question) == "" {
				t.Errorf("指标 %s 的验证样本 %s 缺少自然语言问题", metricID, question.ID)
			}
			if !strings.Contains(strings.ToUpper(question.SQL), "SELECT") {
				t.Errorf("指标 %s 的验证样本 %s 缺少 SQL", metricID, question.ID)
			}
			if strings.TrimSpace(question.VerifiedBy) == "" || question.VerifiedAt.IsZero() {
				t.Errorf("指标 %s 的验证样本 %s 缺少验证人或时间", metricID, question.ID)
			}
		}
	}
	if sampled < 5 {
		t.Errorf("至少 5 个指标应有已验证样本，得到 %d", sampled)
	}
	if unsampled < 1 {
		t.Error("至少 1 个指标必须没有验证样本，用来展示未采集而不是编造样本")
	}
	if totalQuestions < 6 {
		t.Errorf("已验证问题总数应不少于 6 条，得到 %d", totalQuestions)
	}

	// 有样本但没有验证人 / SQL 的条目必须被拒绝。
	base := semanticMetricForTest(t, state, "metric-order-count")
	noVerifier := cloneMetricDefinition(base)
	noVerifier.VerifiedQuestions[0].VerifiedBy = ""
	if err := ValidateMetricDefinition(noVerifier); err == nil {
		t.Error("验证样本缺少验证人必须被拒绝")
	}
	noSQL := cloneMetricDefinition(base)
	noSQL.VerifiedQuestions[0].SQL = ""
	if err := ValidateMetricDefinition(noSQL); err == nil {
		t.Error("验证样本缺少 SQL 必须被拒绝")
	}
	emptyButCollected := cloneMetricDefinition(base)
	emptyButCollected.VerifiedQuestions = nil
	if err := ValidateMetricDefinition(emptyButCollected); err == nil {
		t.Error("没有验证样本却声明 collected 必须被拒绝")
	}
}

func TestSemanticConsumerGroupingAndSummary(t *testing.T) {
	state := semanticsForTest(t)
	multiKindMetrics := 0
	for _, metricID := range state.semantics.metricOrder {
		definition := state.semantics.metrics[metricID]
		groups := map[SemanticConsumerKind]int{}
		for _, consumer := range definition.Consumers {
			if !consumer.Kind.Valid() {
				t.Errorf("指标 %s 的消费者 %s 类型非法：%q", metricID, consumer.ID, consumer.Kind)
				continue
			}
			groups[consumer.Kind]++
		}
		total := 0
		for _, count := range groups {
			total += count
		}
		if total != len(definition.Consumers) {
			t.Errorf("指标 %s 的消费者分组之和 %d 与总数 %d 不一致", metricID, total, len(definition.Consumers))
		}
		if len(groups) >= 3 {
			multiKindMetrics++
		}
		summary := definition.Summary()
		if summary.ConsumerCount != len(definition.Consumers) {
			t.Errorf("指标 %s 的摘要消费者数必须与明细一致：%d vs %d", metricID, summary.ConsumerCount, len(definition.Consumers))
		}
		if len(summary.ConsumerKinds) != len(groups) {
			t.Errorf("指标 %s 的摘要消费者类型必须按类型去重：%v vs %v", metricID, summary.ConsumerKinds, groups)
		}
		for kind := range groups {
			found := false
			for _, summaryKind := range summary.ConsumerKinds {
				if summaryKind == kind {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("指标 %s 的摘要缺少消费者类型 %q", metricID, kind)
			}
		}
		// 摘要里的依赖资产必须按资产去重，且与明细中的资产集合一致。
		seenAssets := map[string]bool{}
		for _, dependency := range definition.Dependencies {
			seenAssets[dependency.AssetID] = true
		}
		if len(summary.DependencyAssetIDs) != len(seenAssets) {
			t.Errorf("指标 %s 的摘要依赖资产必须按资产去重：%v vs %v", metricID, summary.DependencyAssetIDs, seenAssets)
		}
	}
	if multiKindMetrics == 0 {
		t.Error("至少一个指标的消费者需要覆盖三类以上，才能展示分组价值")
	}
}

func TestSemanticDemoCoverage(t *testing.T) {
	state := semanticsForTest(t)
	domain := state.semantics

	if len(domain.metricOrder) < 6 {
		t.Fatalf("演示指标必须至少 6 个，得到 %d", len(domain.metricOrder))
	}
	if len(domain.entityOrder) < 5 {
		t.Fatalf("演示实体必须至少 5 个，得到 %d", len(domain.entityOrder))
	}
	if len(domain.relationshipOrder) < 6 {
		t.Fatalf("演示关系必须至少 6 条，得到 %d", len(domain.relationshipOrder))
	}

	certifications := map[MetricCertification]int{}
	kinds := map[SemanticConsumerKind]int{}
	entities := map[SemanticEntityKind]int{}
	cardinalities := map[EntityCardinality]int{}
	for _, metricID := range domain.metricOrder {
		certifications[domain.metrics[metricID].Certification]++
		for _, consumer := range domain.metrics[metricID].Consumers {
			kinds[consumer.Kind]++
		}
	}
	for _, entityID := range domain.entityOrder {
		entities[domain.entities[entityID].Kind]++
	}
	for _, relationshipID := range domain.relationshipOrder {
		cardinalities[domain.relationships[relationshipID].Cardinality]++
	}
	for _, certification := range MetricCertifications() {
		if certifications[certification] == 0 {
			t.Errorf("认证状态 %q 必须至少被一个演示指标覆盖", certification)
		}
	}
	for _, kind := range []SemanticConsumerKind{SemanticConsumerDashboard, SemanticConsumerBI, SemanticConsumerAlert} {
		if kinds[kind] == 0 {
			t.Errorf("消费者类型 %q 必须至少被一个演示指标覆盖", kind)
		}
	}
	if kinds[SemanticConsumerAgent] == 0 {
		t.Error("至少一个指标必须登记 Agent 消费者，供步骤 22 衔接")
	}
	if entities[SemanticEntityFact] == 0 || entities[SemanticEntityDimension] == 0 {
		t.Errorf("实体必须同时覆盖事实与维度两类：%v", entities)
	}
	if cardinalities[CardinalityManyToMany] == 0 {
		t.Error("演示关系必须至少有一条多对多")
	}
	if cardinalities[CardinalityOneToMany] == 0 || cardinalities[CardinalityManyToOne] == 0 {
		t.Errorf("演示关系必须覆盖一对多与多对一：%v", cardinalities)
	}

	// 指标清单必须覆盖收入、活跃客户、订单数、支付成功率、库存周转与退款率。
	for _, expected := range []string{
		"metric-net-revenue", "metric-active-customers", "metric-order-count",
		"metric-payment-success-rate", "metric-inventory-turnover", "metric-refund-rate",
	} {
		if _, ok := domain.metrics[expected]; !ok {
			t.Errorf("演示指标缺少 %q", expected)
		}
	}
	if deprecationCount := certifications[MetricCertificationDeprecated]; deprecationCount == 0 {
		t.Error("至少要有一个已弃用指标用于展示弃用状态")
	}
}

// ---------------------------------------------------------------------------
// 资产关联一致性
// ---------------------------------------------------------------------------

func TestSemanticModelAssetConsistency(t *testing.T) {
	state := semanticsForTest(t)
	catalog := map[string]Asset{}
	for _, asset := range state.Snapshot().Assets {
		catalog[asset.ID] = asset
	}
	fields := demoAssetFields(state.Snapshot().Assets)
	// 语义层引用的字段必须同时存在于步骤 04 的 Schema 域当前版本，
	// 否则语义定义会指向只在资产摘要里出现的“幽灵字段”。
	schemaFields := map[string]map[string]bool{}
	for assetID, schema := range state.schemas {
		set := map[string]bool{}
		for _, column := range schema.CurrentVersion.Columns {
			set[column.Name] = true
		}
		schemaFields[assetID] = set
	}
	domain := state.semantics

	for _, entityID := range domain.entityOrder {
		entity := domain.entities[entityID]
		asset, ok := catalog[entity.AssetID]
		if !ok {
			t.Errorf("实体 %s 绑定了不存在的资产 %q", entityID, entity.AssetID)
			continue
		}
		if asset.Name != entity.AssetName {
			t.Errorf("实体 %s 的资产名 %q 与目录 %q 不一致", entityID, entity.AssetName, asset.Name)
		}
		for _, key := range entity.PrimaryKey {
			if !fields[entity.AssetID][key] {
				t.Errorf("实体 %s 的主键字段 %q 不存在于资产 %s 的 Schema", entityID, key, entity.AssetID)
			}
			if !schemaFields[entity.AssetID][key] {
				t.Errorf("实体 %s 的主键字段 %q 不存在于资产 %s 的 Schema 域当前版本", entityID, key, entity.AssetID)
			}
		}
		// 实体所绑定的资产必须同时存在血缘节点（步骤 05），保证跨页证据链可恢复。
		node, ok := state.lineage.nodes[entity.AssetID]
		if !ok {
			t.Errorf("实体 %s 的资产 %q 在血缘图中不存在", entityID, entity.AssetID)
			continue
		}
		if node.AssetID != entity.AssetID {
			t.Errorf("血缘节点 %s 的 AssetID 不一致：%q", entity.AssetID, node.AssetID)
		}
	}

	for _, metricID := range domain.metricOrder {
		definition := domain.metrics[metricID]
		for _, dependency := range definition.Dependencies {
			entity, ok := domain.entities[dependency.EntityID]
			if !ok {
				t.Errorf("指标 %s 依赖了不存在的实体 %q", metricID, dependency.EntityID)
				continue
			}
			if dependency.AssetID != entity.AssetID {
				t.Errorf("指标 %s 依赖实体 %s 的资产 %q 与实体绑定 %q 不一致", metricID, dependency.EntityID, dependency.AssetID, entity.AssetID)
			}
			if _, ok := catalog[dependency.AssetID]; !ok {
				t.Errorf("指标 %s 依赖的资产 %q 不在目录中", metricID, dependency.AssetID)
				continue
			}
			for _, field := range dependency.Fields {
				if !fields[dependency.AssetID][field] {
					t.Errorf("指标 %s 依赖的字段 %s.%s 不存在于 Schema", metricID, dependency.AssetID, field)
				}
				if !schemaFields[dependency.AssetID][field] {
					t.Errorf("指标 %s 依赖的字段 %s.%s 不存在于 Schema 域当前版本", metricID, dependency.AssetID, field)
				}
			}
		}
	}
}

func TestSemanticAssetPayloadsAreConsistent(t *testing.T) {
	state := semanticsForTest(t)
	modeled := map[string]bool{}
	for _, asset := range state.Snapshot().Assets {
		record, err := state.AssetSemantics(asset.ID)
		if err != nil {
			t.Fatalf("读取资产 %q 的语义定义失败：%v", asset.ID, err)
		}
		if record.State == DataStateNotCollected {
			if asset.ID != "events" {
				t.Errorf("资产 %s 不应被标记为未建模：%+v", asset.ID, record)
			}
			if record.Value != nil {
				t.Error("未建模时不应返回 value")
			}
			if !strings.Contains(record.Reason, "尚未纳入") {
				t.Errorf("未建模必须说明原因，得到 %q", record.Reason)
			}
			continue
		}
		if record.State != DataStateCollected || record.Value == nil {
			t.Fatalf("资产 %q 的语义定义必须是 collected：%+v", asset.ID, record)
		}
		modeled[asset.ID] = true
		semantics := *record.Value
		if err := ValidateSemanticAssetCoverage(semantics); err != nil {
			t.Errorf("资产 %s 的语义载荷不一致：%v", asset.ID, err)
		}
		assertDemoSemanticsEvidence(t, "资产语义 "+asset.ID, semantics.Evidence)
		for _, entity := range semantics.Entities {
			assertDemoSemanticsEvidence(t, "资产语义 "+asset.ID+" 实体 "+entity.ID, entity.Evidence)
		}
		for _, relationship := range semantics.Relationships {
			assertDemoSemanticsEvidence(t, "资产语义 "+asset.ID+" 关系 "+relationship.ID, relationship.Evidence)
		}
		for _, metric := range semantics.Metrics {
			assertDemoSemanticsEvidence(t, "资产语义 "+asset.ID+" 指标 "+metric.ID, metric.Evidence)
		}
	}
	// 至少 4 张资产纳入语义模型，并且角色覆盖事实 / 维度 / bridge。
	roles := map[SemanticAssetRole]bool{}
	for assetID := range modeled {
		semantics := semanticAssetForTest(t, state, assetID)
		roles[semantics.Role] = true
	}
	for _, role := range SemanticAssetRoles() {
		if !roles[role] {
			t.Errorf("资产语义角色 %q 必须至少被一个资产覆盖", role)
		}
	}
	if len(modeled) < 4 {
		t.Errorf("至少 4 张资产应纳入语义模型，得到 %d", len(modeled))
	}

	orders := semanticAssetForTest(t, state, "orders")
	if len(orders.Entities) != 1 || orders.Entities[0].ID != "entity-order" {
		t.Errorf("orders 应只绑定订单实体：%+v", orders.Entities)
	}
	if len(orders.Metrics) < 4 {
		t.Errorf("orders 至少应有 4 个相关指标，得到 %d", len(orders.Metrics))
	}
	if len(orders.Relationships) < 3 {
		t.Errorf("orders 至少应有 3 条相关关系，得到 %d", len(orders.Relationships))
	}
	inventory := semanticAssetForTest(t, state, "inventory")
	if inventory.Role != SemanticAssetRoleBridge {
		t.Errorf("inventory 是 bridge 表，得到 %q", inventory.Role)
	}
	if len(inventory.Entities) < 3 {
		t.Errorf("inventory 应承载商品 / 库存 / 仓库三个实体，得到 %d", len(inventory.Entities))
	}
}

// ---------------------------------------------------------------------------
// HTTP 契约
// ---------------------------------------------------------------------------

func TestSemanticEndpointsReturnStatusAndStates(t *testing.T) {
	state := NewState()
	server := httptest.NewServer(NewHandler(state, ""))
	defer server.Close()

	var collection Collection[MetricDefinitionSummary]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/semantics/metrics", &collection); status != http.StatusOK {
		t.Fatalf("指标注册表必须返回 200，得到 %d", status)
	}
	if collection.State != DataStateCollected || len(collection.Items) != 6 {
		t.Fatalf("指标注册表应为 collected 且 6 条：%+v", collection)
	}
	for _, item := range collection.Items {
		if !item.Certification.Valid() {
			t.Errorf("摘要的认证状态非法：%+v", item)
		}
		if item.Version == "" || item.Owner == "" {
			t.Errorf("摘要必须带版本与 Owner：%+v", item)
		}
		if len(item.DependencyAssetIDs) == 0 {
			t.Errorf("摘要必须带依赖资产：%+v", item)
		}
		if item.HasVerifiedSamples != (item.VerifiedQuestionCount > 0) {
			t.Errorf("摘要的验证样本状态自相矛盾：%+v", item)
		}
	}

	var detail Record[MetricDefinitionDetail]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/semantics/metrics/metric-net-revenue", &detail); status != http.StatusOK {
		t.Fatalf("指标详情必须返回 200，得到 %d", status)
	}
	if detail.State != DataStateCollected || detail.Value == nil || detail.Value.ID != "metric-net-revenue" {
		t.Fatalf("指标详情必须是 collected 且带 metric-net-revenue：%+v", detail)
	}

	var missingMetric Record[MetricDefinitionDetail]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/semantics/metrics/metric-unknown", &missingMetric); status != http.StatusNotFound {
		t.Errorf("未知指标必须返回 404，得到 %d", status)
	}
	if missingMetric.State != DataStateNotConnected || missingMetric.Value != nil {
		t.Errorf("未知指标必须返回 not-connected 且 value=null：%+v", missingMetric)
	}

	var assetSemantics Record[AssetSemantics]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/assets/orders/semantics", &assetSemantics); status != http.StatusOK {
		t.Fatalf("资产语义必须返回 200，得到 %d", status)
	}
	if assetSemantics.State != DataStateCollected || assetSemantics.Value == nil || assetSemantics.Value.AssetID != "orders" {
		t.Fatalf("资产语义必须是 collected 且带 orders：%+v", assetSemantics)
	}

	// 已知但未建模的资产：200 + not-collected，而不是 404 或空对象。
	var eventsSemantics Record[AssetSemantics]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/assets/events/semantics", &eventsSemantics); status != http.StatusOK {
		t.Errorf("未建模资产必须返回 200，得到 %d", status)
	}
	if eventsSemantics.State != DataStateNotCollected || eventsSemantics.Value != nil {
		t.Errorf("未建模资产必须是 not-collected 且 value=null：%+v", eventsSemantics)
	}
	if strings.TrimSpace(eventsSemantics.Reason) == "" {
		t.Error("未建模资产必须给出原因")
	}

	var missingAsset Record[AssetSemantics]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/assets/missing/semantics", &missingAsset); status != http.StatusNotFound {
		t.Errorf("未知资产必须返回 404，得到 %d", status)
	}
	if missingAsset.State != DataStateNotConnected || missingAsset.Value != nil {
		t.Errorf("未知资产必须返回 not-connected 且 value=null：%+v", missingAsset)
	}
}

// ---------------------------------------------------------------------------
// camelCase 契约与 SSE 隔离
// ---------------------------------------------------------------------------

func TestSemanticCamelCaseContract(t *testing.T) {
	state := semanticsForTest(t)
	var decoded map[string]any

	summary := semanticMetricsForTest(t, state)[0]
	payload, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "metricDefinitionSummary",
		"id", "name", "displayName", "certification", "owner", "version", "aggregation", "unit",
		"timeBasis", "dependencyAssetIds", "dependencyAssetNames", "consumerCount", "consumerKinds",
		"fanOutRisk", "verifiedQuestionCount", "hasVerifiedSamples", "conflictCount", "grainUnique", "evidence",
	)
	assertNoSnakeCaseKeys(t, decoded, "metricDefinitionSummary")

	detail := semanticMetricForTest(t, state, "metric-net-revenue")
	payload, err = json.Marshal(detail)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "metricDefinitionDetail",
		"id", "name", "displayName", "description", "synonyms", "aggregation", "formula", "filters",
		"timeSemantics", "unit", "version", "owner", "certification", "certificationNote", "changeLog",
		"dependencies", "relationships", "fanOut", "consumers", "verifiedQuestions", "verificationState",
		"verificationNote", "conflicts", "grainUnique", "grainNote", "note", "evidence",
	)
	assertNoSnakeCaseKeys(t, decoded, "metricDefinitionDetail")

	timeSemantics, _ := decoded["timeSemantics"].(map[string]any)
	requireJSONKeys(t, timeSemantics, "metricDefinitionDetail.timeSemantics",
		"basis", "eventTimeField", "timezone", "period", "lateDataPolicy", "note",
	)
	unit, _ := decoded["unit"].(map[string]any)
	requireJSONKeys(t, unit, "metricDefinitionDetail.unit", "unit", "displayUnit", "decimals", "format")
	fanOut, _ := decoded["fanOut"].(map[string]any)
	requireJSONKeys(t, fanOut, "metricDefinitionDetail.fanOut", "risk", "source", "handling", "note")
	changeLog, _ := decoded["changeLog"].([]any)
	if len(changeLog) == 0 {
		t.Fatal("指标必须有变更记录")
	}
	change, _ := changeLog[0].(map[string]any)
	requireJSONKeys(t, change, "metricDefinitionDetail.changeLog[0]", "version", "changedAt", "changedBy", "summary")
	dependencies, _ := decoded["dependencies"].([]any)
	if len(dependencies) == 0 {
		t.Fatal("指标必须有依赖")
	}
	dependency, _ := dependencies[0].(map[string]any)
	requireJSONKeys(t, dependency, "metricDefinitionDetail.dependencies[0]",
		"entityId", "entityName", "assetId", "assetName", "fields",
	)
	relationships, _ := decoded["relationships"].([]any)
	if len(relationships) == 0 {
		t.Fatal("净收入必须依赖关系")
	}
	relationship, _ := relationships[0].(map[string]any)
	requireJSONKeys(t, relationship, "metricDefinitionDetail.relationships[0]",
		"relationshipId", "name", "cardinality", "dedupRule", "fanOutRisk",
	)
	consumers, _ := decoded["consumers"].([]any)
	if len(consumers) == 0 {
		t.Fatal("净收入必须有消费者")
	}
	consumer, _ := consumers[0].(map[string]any)
	requireJSONKeys(t, consumer, "metricDefinitionDetail.consumers[0]",
		"kind", "id", "name", "purpose", "note", "evidence",
	)
	questions, _ := decoded["verifiedQuestions"].([]any)
	if len(questions) == 0 {
		t.Fatal("净收入必须有验证样本")
	}
	question, _ := questions[0].(map[string]any)
	requireJSONKeys(t, question, "metricDefinitionDetail.verifiedQuestions[0]",
		"id", "question", "sql", "verifiedBy", "verifiedAt", "note",
	)
	conflicts, _ := decoded["conflicts"].([]any)
	if len(conflicts) == 0 {
		t.Fatal("净收入必须有口径冲突记录")
	}
	conflict, _ := conflicts[0].(map[string]any)
	requireJSONKeys(t, conflict, "metricDefinitionDetail.conflicts[0]",
		"id", "label", "description", "alternatives", "decision", "rationale", "decidedBy", "decidedAt",
	)

	assetSemantics := semanticAssetForTest(t, state, "inventory")
	payload, err = json.Marshal(assetSemantics)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "assetSemantics",
		"assetId", "assetName", "namespace", "role", "roleNote", "entities", "metrics", "relationships", "note", "evidence",
	)
	assertNoSnakeCaseKeys(t, decoded, "assetSemantics")
	entities, _ := decoded["entities"].([]any)
	if len(entities) < 3 {
		t.Fatalf("inventory 应承载 3 个实体，得到 %d", len(entities))
	}
	entity, _ := entities[0].(map[string]any)
	requireJSONKeys(t, entity, "assetSemantics.entities[0]",
		"id", "name", "displayName", "description", "kind", "assetId", "assetName",
		"primaryKey", "grain", "dimensions", "owner", "evidence",
	)
	metricRelationships, _ := decoded["relationships"].([]any)
	if len(metricRelationships) == 0 {
		t.Fatal("inventory 应有关联关系")
	}
	relation, _ := metricRelationships[0].(map[string]any)
	requireJSONKeys(t, relation, "assetSemantics.relationships[0]",
		"id", "name", "leftEntityId", "leftEntityName", "rightEntityId", "rightEntityName",
		"joinPath", "cardinality", "dedupRule", "fanOutRisk", "fanOutNote", "owner", "evidence",
	)
}

func TestSemanticsStaysOutOfRealtimeSnapshot(t *testing.T) {
	payload, err := json.Marshal(NewState().Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, leaked := range []string{
		`"metricDefinitions"`, `"verifiedQuestions"`, `"grainUnique"`, `"joinPath"`,
		`"dedupRule"`, `"fanOutRisk"`, `"certificationNote"`, `"synonyms"`, `"timeSemantics"`,
		`"primaryKey"`, `"relationshipId"`, `"verificationState"`,
	} {
		if strings.Contains(text, leaked) {
			t.Fatalf("2 秒 SSE 快照不应携带语义层字段 %s", leaked)
		}
	}
}
