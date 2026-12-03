package control

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// 辅助函数
// ---------------------------------------------------------------------------

func usageForTest(t *testing.T, state *State, assetID string) AssetUsage {
	t.Helper()
	record, err := state.AssetUsage(assetID)
	if err != nil {
		t.Fatalf("读取资产 %q 的使用与共享失败：%v", assetID, err)
	}
	if record.State != DataStateCollected || record.Value == nil {
		t.Fatalf("资产 %q 的使用与共享必须是 collected 且带 value：%+v", assetID, record)
	}
	return *record.Value
}

func usageSharingForTest(t *testing.T, state *State, assetID string) []SharingObject {
	t.Helper()
	collection, err := state.AssetSharing(assetID)
	if err != nil {
		t.Fatalf("读取资产 %q 的共享对象失败：%v", assetID, err)
	}
	if collection.State != DataStateCollected || len(collection.Items) == 0 {
		t.Fatalf("资产 %q 的共享对象必须是 collected 且非空：%+v", assetID, collection)
	}
	return collection.Items
}

func usageRisksForTest(t *testing.T, state *State, thresholdDays int) []RiskAsset {
	t.Helper()
	collection, err := state.UsageRisks(thresholdDays)
	if err != nil {
		t.Fatalf("读取风险资产失败：%v", err)
	}
	if collection.State != DataStateCollected || len(collection.Items) == 0 {
		t.Fatalf("风险资产集合必须是 collected 且非空：%+v", collection)
	}
	return collection.Items
}

func usageFindRisk(t *testing.T, items []RiskAsset, assetID string) RiskAsset {
	t.Helper()
	for _, item := range items {
		if item.AssetID == assetID {
			return item
		}
	}
	t.Fatalf("风险资产中未找到 %q", assetID)
	return RiskAsset{}
}

func usageHasRisk(risk RiskAsset, want RiskType) bool {
	for _, item := range risk.Risks {
		if item == want {
			return true
		}
	}
	return false
}

func usageInt64Ptr(value int64) *int64 {
	return &value
}

func usageTimePtr(value time.Time) *time.Time {
	return &value
}

func assertDemoUsageEvidence(t *testing.T, label string, meta EvidenceMeta) {
	t.Helper()
	if !meta.Valid() || meta.Origin != OriginDemo {
		t.Errorf("%s 必须是合法的 demo 证据：%+v", label, meta)
	}
	if meta.Source != UsageDemoSource {
		t.Errorf("%s 的 source 必须是 %q，得到 %q", label, UsageDemoSource, meta.Source)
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
// 热度聚合、趋势与消费者排序
// ---------------------------------------------------------------------------

func TestUsageAggregationDeduplicatesUsersAndBuildsTrend(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	evidence := demoUsageEvidence("聚合测试")
	events := []UsageEvent{
		{ConsumerKind: ConsumerKindUser, ConsumerName: "alice", Actor: "alice", ActorRole: "analyst", OccurredAt: now.Add(-3 * time.Hour), Count: 5, ResultRows: usageInt64Ptr(100)},
		{ConsumerKind: ConsumerKindUser, ConsumerName: "alice", Actor: "alice", ActorRole: "analyst", OccurredAt: now.Add(-2 * time.Hour), Count: 7, ResultRows: usageInt64Ptr(200)},
		{ConsumerKind: ConsumerKindRole, ConsumerName: "finance-analyst", Actor: "bob", ActorRole: "finance-analyst", OccurredAt: now.Add(-30 * time.Minute), Count: 3},
		// 零次数、零时间的事件没有发生事实，不能产生访问量。
		{ConsumerKind: ConsumerKindQuery, ConsumerName: "q-zero", Actor: "nobody", ActorRole: "none", OccurredAt: now, Count: 0},
		{ConsumerKind: ConsumerKindQuery, ConsumerName: "q-zero-time", Actor: "nobody", ActorRole: "none", Count: 9},
	}
	aggregation := AggregateUsageEvents(events, evidence)
	if aggregation.QueryCount != 15 {
		t.Errorf("查询次数应为 5+7+3=15，得到 %d", aggregation.QueryCount)
	}
	if aggregation.UniqueUserCount != 2 {
		t.Errorf("独立用户必须按 actor 去重为 2，得到 %d", aggregation.UniqueUserCount)
	}
	if aggregation.UniqueRoleCount != 2 {
		t.Errorf("独立角色应为 2，得到 %d", aggregation.UniqueRoleCount)
	}
	if aggregation.LastAccessedAt == nil || !aggregation.LastAccessedAt.Equal(now.Add(-30*time.Minute)) {
		t.Errorf("最近访问时间应为最后一个事件时间，得到 %v", aggregation.LastAccessedAt)
	}
	if aggregation.ResultRows != 300 {
		t.Errorf("结果规模应聚合为 300，得到 %d", aggregation.ResultRows)
	}
	if len(aggregation.PeakHours) != 24 {
		t.Fatalf("高峰时段必须固定为 24 个小时桶，得到 %d", len(aggregation.PeakHours))
	}
	if got := aggregation.PeakHours[9].QueryCount; got != 5 {
		t.Errorf("09:00 桶应有 5 次访问，得到 %d", got)
	}
	if got := aggregation.PeakHours[10].QueryCount; got != 7 {
		t.Errorf("10:00 桶应有 7 次访问，得到 %d", got)
	}
	if got := aggregation.PeakHours[11].QueryCount; got != 3 {
		t.Errorf("11:00 桶应有 3 次访问，得到 %d", got)
	}
	if got := aggregation.PeakHours[9].UniqueUsers; got != 1 {
		t.Errorf("09:00 桶独立用户应为 1，得到 %d", got)
	}
	if len(aggregation.TopConsumers) != 2 {
		t.Fatalf("Top 消费者应按类型 + 名称聚合为 2 条，得到 %d", len(aggregation.TopConsumers))
	}
	if aggregation.TopConsumers[0].Name != "alice" || aggregation.TopConsumers[0].QueryCount != 12 {
		t.Errorf("最高频消费者应为 alice 12 次：%+v", aggregation.TopConsumers[0])
	}
	if aggregation.TopConsumers[0].ResultRows == nil || *aggregation.TopConsumers[0].ResultRows != 300 {
		t.Errorf("alice 的结果规模应为 300：%+v", aggregation.TopConsumers[0])
	}
	if aggregation.TopConsumers[1].ResultRows != nil {
		t.Errorf("没有结果规模的消费者必须保持 nil，不能当作 0 行：%+v", aggregation.TopConsumers[1])
	}

	// 趋势窗口：点数、总数、采样间隔、覆盖范围与窗口边界。
	points := []UsageTrendPoint{
		{Label: "12-01", StartAt: now.Add(-48 * time.Hour), EndAt: now.Add(-24 * time.Hour), QueryCount: 10},
		{Label: "12-02", StartAt: now.Add(-24 * time.Hour), EndAt: now, QueryCount: 20},
	}
	trend := BuildUsageTrend(points, "24h", "最近 2 天 · 每日一个窗口", evidence)
	if trend.PointCount != 2 || trend.TotalQueryCount != 30 {
		t.Errorf("趋势点数与总数不符：%+v", trend)
	}
	if trend.SamplingInterval != "24h" || trend.Coverage != "最近 2 天 · 每日一个窗口" {
		t.Errorf("趋势必须保留采样间隔与覆盖范围：%+v", trend)
	}
	if !strings.Contains(trend.Window, "2026-12-01") || !strings.Contains(trend.Window, "2026-12-03") {
		t.Errorf("趋势窗口必须写明起止时间，得到 %q", trend.Window)
	}
	empty := BuildUsageTrend(nil, "24h", "最近 0 天", evidence)
	if empty.PointCount != 0 || empty.TotalQueryCount != 0 || empty.Window != "" {
		t.Errorf("没有可用窗口时不能伪造点数、总数或窗口：%+v", empty)
	}
	if empty.Points == nil {
		t.Error("空趋势的 points 必须是空数组而不是 null")
	}
}

func TestUsageTopConsumerOrdering(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	evidence := demoUsageEvidence("排序测试")
	events := []UsageEvent{
		// 次数相同时：最近访问更晚的在前。
		{ConsumerKind: ConsumerKindUser, ConsumerName: "old-user", Actor: "old", ActorRole: "analyst", OccurredAt: now.Add(-5 * time.Hour), Count: 10},
		{ConsumerKind: ConsumerKindUser, ConsumerName: "new-user", Actor: "new", ActorRole: "analyst", OccurredAt: now.Add(-1 * time.Hour), Count: 10},
		// 次数与时间都相同时：按类型顺序（user < role < query < dashboard < application）。
		{ConsumerKind: ConsumerKindApplication, ConsumerName: "app-first", Actor: "svc", ActorRole: "svc", OccurredAt: now.Add(-1 * time.Hour), Count: 10},
		{ConsumerKind: ConsumerKindDashboard, ConsumerName: "dash-first", Actor: "svc", ActorRole: "svc", OccurredAt: now.Add(-1 * time.Hour), Count: 10},
		{ConsumerKind: ConsumerKindQuery, ConsumerName: "query-first", Actor: "svc", ActorRole: "svc", OccurredAt: now.Add(-1 * time.Hour), Count: 10},
		{ConsumerKind: ConsumerKindRole, ConsumerName: "role-first", Actor: "svc", ActorRole: "svc", OccurredAt: now.Add(-1 * time.Hour), Count: 10},
	}
	aggregation := AggregateUsageEvents(events, evidence)
	names := make([]string, len(aggregation.TopConsumers))
	for index, consumer := range aggregation.TopConsumers {
		names[index] = consumer.Name
	}
	want := []string{"new-user", "role-first", "query-first", "dash-first", "app-first", "old-user"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("TopConsumer 排序应为 %v，得到 %v", want, names)
	}
}

// ---------------------------------------------------------------------------
// 风险判定
// ---------------------------------------------------------------------------

func TestUsageRiskThresholdAndCombinations(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	evidence := demoUsageEvidence("风险判定测试")
	base := func() RiskEvaluationInput {
		return RiskEvaluationInput{
			AssetID:                 "orders",
			AssetName:               "fact_orders",
			Owner:                   "李明",
			QualityRuleCount:        6,
			EnabledQualityRuleCount: 6,
			LastReadAt:              usageTimePtr(now.Add(-2 * time.Hour)),
			SharingObjectCount:      2,
			ActiveSubscriberCount:   3,
			Now:                     now,
			ThresholdDays:           30,
			Evidence:                evidence,
		}
	}

	healthy := EvaluateRiskAsset(base())
	if len(healthy.Risks) != 0 || healthy.LongUnused {
		t.Errorf("健康资产不应命中任何风险：%+v", healthy)
	}
	if !strings.Contains(healthy.Note, "不等于资产安全") {
		t.Errorf("无命中时必须说明不等于安全，得到 %q", healthy.Note)
	}

	// 阈值边界：恰好 30 天不算长期无读取，31 天才算。
	atThreshold := base()
	atThreshold.LastReadAt = usageTimePtr(now.Add(-30 * 24 * time.Hour))
	if risk := EvaluateRiskAsset(atThreshold); risk.LongUnused {
		t.Errorf("恰好等于阈值不应判定 long-unused：%+v", risk)
	}
	beyondThreshold := base()
	beyondThreshold.LastReadAt = usageTimePtr(now.Add(-31 * 24 * time.Hour))
	beyond := EvaluateRiskAsset(beyondThreshold)
	if !beyond.LongUnused || !usageHasRisk(beyond, RiskTypeLongUnused) {
		t.Errorf("超过阈值必须判定 long-unused：%+v", beyond)
	}
	if beyond.Severity != RiskLevelMedium {
		t.Errorf("长期无读取 + 活跃共享的风险应为中，得到 %q", beyond.Severity)
	}
	// 最近读取时间未采集：不能推断为长期无读取。
	unknown := base()
	unknown.LastReadAt = nil
	if risk := EvaluateRiskAsset(unknown); risk.LongUnused || risk.IdleDays != 0 {
		t.Errorf("未采集最近读取时间时不能判定 long-unused：%+v", risk)
	}
	// 没有活跃共享时 long-unused 不加共享分。
	unshared := beyondThreshold
	unshared.ActiveSubscriberCount = 0
	if risk := EvaluateRiskAsset(unshared); risk.Severity != RiskLevelLow {
		t.Errorf("无活跃共享的 long-unused 应为低，得到 %q", risk.Severity)
	}

	// 全部风险叠加：long-unused + no-owner + no-quality-rules + deprecated-with-consumers。
	all := base()
	all.Owner = ""
	all.OwnerNote = "使用与共享登记缺少责任人"
	all.QualityRuleCount = 0
	all.EnabledQualityRuleCount = 0
	all.LastReadAt = usageTimePtr(now.Add(-90 * 24 * time.Hour))
	all.Deprecated = true
	all.ConsumerCount = 5
	all.UnconfirmedConsumerCount = 3
	all.DownstreamConsumerCount = 2
	combined := EvaluateRiskAsset(all)
	wantRisks := []RiskType{RiskTypeLongUnused, RiskTypeNoOwner, RiskTypeNoQualityRules, RiskTypeDeprecatedWithConsumers}
	if len(combined.Risks) != len(wantRisks) {
		t.Fatalf("全部风险叠加应有 4 项风险，得到 %v", combined.Risks)
	}
	for index, want := range wantRisks {
		if combined.Risks[index] != want {
			t.Errorf("风险顺序应按固定顺序，第 %d 项应为 %q，得到 %q", index, want, combined.Risks[index])
		}
	}
	if combined.Severity != RiskLevelHigh {
		t.Errorf("全部风险叠加应为高等级，得到 %q", combined.Severity)
	}
	if !strings.Contains(combined.Note, "风险分") || !strings.Contains(combined.Note, "Owner 缺失说明") {
		t.Errorf("风险说明必须可解释评分与 Owner 缺口：%q", combined.Note)
	}
	// 已弃用但没有消费者时不构成 deprecated-with-consumers。
	deprecatedOnly := base()
	deprecatedOnly.Deprecated = true
	if risk := EvaluateRiskAsset(deprecatedOnly); usageHasRisk(risk, RiskTypeDeprecatedWithConsumers) {
		t.Errorf("没有消费者的弃用不能判定 deprecated-with-consumers：%+v", risk)
	}
}

func TestUsageRiskAggregationAcrossDemoAssets(t *testing.T) {
	state := NewState()
	items := usageRisksForTest(t, state, DefaultUsageRiskThresholdDays)
	if len(items) != 3 {
		t.Fatalf("演示目录应有 3 张风险资产（events / inventory / customer），得到 %d：%+v", len(items), items)
	}

	events := usageFindRisk(t, items, "events")
	if !events.OwnerMissing || !usageHasRisk(events, RiskTypeNoOwner) {
		t.Errorf("events 必须命中 no-owner：%+v", events)
	}
	if events.HasQualityRules || !usageHasRisk(events, RiskTypeNoQualityRules) {
		t.Errorf("events 没有任何质量规则，必须命中 no-quality-rules：%+v", events)
	}
	if len(events.Risks) < 2 {
		t.Errorf("events 必须是多重风险资产：%+v", events.Risks)
	}
	if events.Severity != RiskLevelHigh {
		t.Errorf("events 的多重风险应为高等级，得到 %q", events.Severity)
	}
	if !strings.Contains(events.OwnerNote, "陈然") {
		t.Errorf("events 的 Owner 缺口必须保留目录中的业务联系人，不能静默丢弃：%q", events.OwnerNote)
	}

	inventory := usageFindRisk(t, items, "inventory")
	if !inventory.LongUnused || inventory.LastReadAt == nil {
		t.Errorf("inventory 必须是长期无读取：%+v", inventory)
	}
	if inventory.ActiveSubscriberCount == 0 || !usageHasRisk(inventory, RiskTypeLongUnused) {
		t.Errorf("inventory 长期无读取但仍被共享，必须带上活跃订阅数与 long-unused：%+v", inventory)
	}
	if inventory.Severity != RiskLevelMedium {
		t.Errorf("inventory 风险等级应为中，得到 %q", inventory.Severity)
	}
	if inventory.UnusedThresholdDays != DefaultUsageRiskThresholdDays {
		t.Errorf("风险条目必须披露阈值，得到 %d", inventory.UnusedThresholdDays)
	}

	customer := usageFindRisk(t, items, "customer")
	if !usageHasRisk(customer, RiskTypeDeprecatedWithConsumers) {
		t.Errorf("customer 必须命中 deprecated-with-consumers：%+v", customer)
	}
	if customer.UnconfirmedConsumerCount != 3 {
		t.Errorf("customer 应有 3 名未确认消费者，得到 %d", customer.UnconfirmedConsumerCount)
	}
	if customer.Severity != RiskLevelHigh {
		t.Errorf("弃用且存在未确认消费者应为高等级，得到 %q", customer.Severity)
	}

	for _, item := range items {
		if !item.Severity.Valid() {
			t.Errorf("%s 的风险等级非法：%q", item.AssetID, item.Severity)
		}
		for _, risk := range item.Risks {
			if !risk.Valid() {
				t.Errorf("%s 的风险类型非法：%q", item.AssetID, risk)
			}
		}
		assertDemoUsageEvidence(t, "风险资产 "+item.AssetID, item.Evidence)
	}

	// 阈值可配置：365 天下 inventory 不再 long-unused，也不再是风险资产；
	// 其他风险不受影响（这是阈值披露的直接结果，不是数据丢失）。
	relaxed := usageRisksForTest(t, state, MaxUsageRiskThresholdDays)
	if len(relaxed) != 2 {
		t.Errorf("阈值放宽到 365 天后应只剩 events 与 customer 两张风险资产，得到 %d", len(relaxed))
	}
	for _, item := range relaxed {
		if item.AssetID == "inventory" {
			t.Errorf("阈值放宽后 inventory 不应再是 long-unused 风险资产：%+v", item)
		}
	}
	if !usageHasRisk(usageFindRisk(t, relaxed, "customer"), RiskTypeDeprecatedWithConsumers) {
		t.Error("阈值调整不应影响弃用风险")
	}
	if !usageHasRisk(usageFindRisk(t, relaxed, "events"), RiskTypeNoOwner) {
		t.Error("阈值调整不应影响 Owner 风险")
	}
	// 阈值收紧到 1 天：orders / payment 最近有读取，仍不应出现 long-unused。
	tight := usageRisksForTest(t, state, MinUsageRiskThresholdDays)
	for _, item := range tight {
		if item.AssetID == "orders" || item.AssetID == "payment" {
			t.Errorf("%s 最近仍有读取，收紧阈值不应把近期访问误判为 long-unused：%+v", item.AssetID, item)
		}
	}
	if got := usageFindRisk(t, tight, "inventory").UnusedThresholdDays; got != MinUsageRiskThresholdDays {
		t.Errorf("风险条目必须披露实际使用的阈值，得到 %d", got)
	}
}

// ---------------------------------------------------------------------------
// 共享刷新五态
// ---------------------------------------------------------------------------

func TestUsageSharingRefreshStates(t *testing.T) {
	state := NewState()
	assets := state.Snapshot().Assets
	objects := make([]SharingObject, 0)
	for _, asset := range assets {
		objects = append(objects, usageSharingForTest(t, state, asset.ID)...)
	}
	if len(objects) != 6 {
		t.Fatalf("演示数据应有 6 个共享对象，得到 %d", len(objects))
	}
	states := map[SharingRefreshState]int{}
	kinds := map[SharingObjectKind]int{}
	for _, object := range objects {
		if !object.Kind.Valid() {
			t.Errorf("共享对象 %q 类型非法：%q", object.ID, object.Kind)
		}
		kinds[object.Kind]++
		if !object.Scope.Valid() {
			t.Errorf("共享对象 %q 范围非法：%q", object.ID, object.Scope)
		}
		if !object.Intent.Valid() {
			t.Errorf("共享对象 %q 权限意图非法：%q", object.ID, object.Intent)
		}
		if !object.RefreshState.Valid() {
			t.Errorf("共享对象 %q 刷新状态非法：%q", object.ID, object.RefreshState)
		}
		states[object.RefreshState]++
		if object.RefreshState.HasFailureEvidence() && strings.TrimSpace(object.RefreshReason) == "" {
			t.Errorf("刷新状态 %q 必须写明原因：%+v", object.RefreshState, object)
		}
		if object.SubscriberCount != len(object.Subscribers) {
			t.Errorf("共享对象 %q 订阅者计数不一致：%d vs %d", object.ID, object.SubscriberCount, len(object.Subscribers))
		}
		active := 0
		for _, subscriber := range object.Subscribers {
			if !subscriber.Status.Valid() {
				t.Errorf("共享对象 %q 订阅者状态非法：%q", object.ID, subscriber.Status)
			}
			if strings.TrimSpace(subscriber.AccountID) == "" {
				t.Errorf("订阅者必须带账户或组织标识：%+v", subscriber)
			}
			if subscriber.Status == SharingSubscriberActive {
				active++
			}
		}
		if object.ActiveSubscriberCount != active {
			t.Errorf("共享对象 %q 活跃订阅者计数不一致：%d vs %d", object.ID, object.ActiveSubscriberCount, active)
		}
		if object.Intent == SharingIntentReadOnly && !strings.Contains(object.Note, "只读") {
			t.Errorf("只读意图必须显式说明不等于已强制只读：%+v", object)
		}
		assertDemoUsageEvidence(t, "共享对象 "+object.ID, object.Evidence)
	}
	for _, kind := range SharingObjectKinds() {
		if kinds[kind] == 0 {
			t.Errorf("演示数据缺少共享对象类型 %q", kind)
		}
	}
	for _, refresh := range SharingRefreshStates() {
		if states[refresh] == 0 {
			t.Errorf("演示数据必须覆盖刷新状态 %q", refresh)
		}
	}
	if _, err := state.AssetSharing("missing"); err == nil {
		t.Error("未知资产必须返回 ErrUsageAssetUnknown")
	}
}

// ---------------------------------------------------------------------------
// 弃用状态机与未确认消费者计数
// ---------------------------------------------------------------------------

func TestUsageDeprecationStateMachineAndCounts(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	notice := now.Add(-10 * 24 * time.Hour)
	future := now.Add(20 * 24 * time.Hour)
	past := now.Add(-20 * 24 * time.Hour)
	cases := []struct {
		name       string
		notice     *time.Time
		confirmed  int
		unconfirm  int
		deprecated *time.Time
		want       DeprecationStatus
	}{
		{"未通知未确认", nil, 0, 0, nil, DeprecationActive},
		{"已通知但没有确认", &notice, 0, 3, nil, DeprecationNoticeSent},
		{"部分确认", &notice, 2, 3, nil, DeprecationAwaitingConfirmation},
		{"全部确认但弃用日期未到", &notice, 3, 0, &future, DeprecationConfirmed},
		{"全部确认且弃用日期已过", &notice, 3, 0, &past, DeprecationDeprecated},
	}
	for _, item := range cases {
		if got := DeprecationStatusFrom(item.notice, item.confirmed, item.unconfirm, item.deprecated, now); got != item.want {
			t.Errorf("%s：状态应为 %q，得到 %q", item.name, item.want, got)
		}
	}
	for _, status := range DeprecationStatuses() {
		action := DeprecationNextAction(status)
		if strings.TrimSpace(action) == "" {
			t.Errorf("状态 %q 必须给出下一步建议", status)
		}
		if !strings.HasPrefix(action, "建议：") {
			t.Errorf("下一步动作必须是建议而不是已执行：%q", action)
		}
	}

	state := NewState()
	customer := usageForTest(t, state, "customer")
	deprecation := customer.Deprecation
	if deprecation.Status != DeprecationAwaitingConfirmation {
		t.Errorf("customer 已弃用但存在未确认消费者，流程状态应为 awaiting-confirmation，得到 %q", deprecation.Status)
	}
	if !deprecation.CatalogDeprecated {
		t.Error("customer 必须保留资产目录的已弃用登记，不能因流程未完成而隐藏")
	}
	if deprecation.DeprecatedAt == nil || deprecation.NoticeSentAt == nil {
		t.Errorf("customer 必须带弃用日期与通知时间：%+v", deprecation)
	}
	if deprecation.ReplacementAssetID != "customer_360_v2" {
		t.Errorf("customer 的替代资产应为 customer_360_v2，得到 %q", deprecation.ReplacementAssetID)
	}
	if len(deprecation.Consumers) != 5 || deprecation.ConfirmedCount != 2 || deprecation.UnconfirmedCount != 3 {
		t.Errorf("customer 消费者计数应为 5 / 2 / 3：%+v", deprecation)
	}
	if deprecation.ConfirmedCount+deprecation.UnconfirmedCount != len(deprecation.Consumers) {
		t.Error("已确认 + 未确认必须等于消费者总数")
	}
	if deprecation.NextActionExecuted {
		t.Error("下一步动作只能建议，nextActionExecuted 必须为 false")
	}
	if !strings.Contains(deprecation.NextAction, "未确认前不得下线") {
		t.Errorf("未确认消费者存在时下一步建议必须禁止下线：%q", deprecation.NextAction)
	}
	for _, consumer := range deprecation.Consumers {
		if !consumer.Confirmed && consumer.ConfirmedAt != nil {
			t.Errorf("未确认消费者不能带确认时间：%+v", consumer)
		}
		if consumer.Confirmed && consumer.ConfirmedAt == nil {
			t.Errorf("已确认消费者必须带确认时间：%+v", consumer)
		}
		if consumer.NotifiedAt == nil {
			t.Errorf("已通知消费者必须带通知时间：%+v", consumer)
		}
	}
	assertDemoUsageEvidence(t, "customer 弃用流程", deprecation.Evidence)

	// 目录一致性：使用与共享的弃用日期必须与步骤 03 的目录弃用信息一致。
	profile, ok := state.AssetProfileByID("customer")
	if !ok || profile.Deprecation.DeprecatedAt == nil {
		t.Fatal("customer 必须带目录弃用信息")
	}
	if deprecation.DeprecatedAt == nil || !deprecation.DeprecatedAt.Equal(*profile.Deprecation.DeprecatedAt) {
		t.Errorf("弃用日期必须与目录一致：使用=%v 目录=%v", deprecation.DeprecatedAt, profile.Deprecation.DeprecatedAt)
	}
	if profile.Deprecation.ReplacementAssetID != deprecation.ReplacementAssetID {
		t.Errorf("替代资产必须与目录一致：使用=%q 目录=%q", deprecation.ReplacementAssetID, profile.Deprecation.ReplacementAssetID)
	}
	// 其余资产未登记弃用：状态 active，且没有消费者与日期。
	for _, assetID := range []string{"orders", "events", "inventory", "payment"} {
		usage := usageForTest(t, state, assetID)
		if usage.Deprecation.Status != DeprecationActive || usage.Deprecation.DeprecatedAt != nil || len(usage.Deprecation.Consumers) != 0 {
			t.Errorf("%s 未登记弃用，状态应为 active 且没有消费者：%+v", assetID, usage.Deprecation)
		}
	}
}

// ---------------------------------------------------------------------------
// 与血缘 / 质量 / 目录的一致性
// ---------------------------------------------------------------------------

func TestUsageLineageQualityAndCatalogConsistency(t *testing.T) {
	state := NewState()
	assets := state.Snapshot().Assets
	risks := usageRisksForTest(t, state, DefaultUsageRiskThresholdDays)
	for _, asset := range assets {
		usage := usageForTest(t, state, asset.ID)
		// 最近访问时间不得早于任一 Top 消费者：摘要与明细必须来自同一次编排。
		for _, consumer := range usage.TopConsumers {
			if consumer.LastAccessedAt == nil {
				continue
			}
			if usage.Summary.LastAccessedAt == nil || consumer.LastAccessedAt.After(*usage.Summary.LastAccessedAt) {
				t.Errorf("%s 的摘要最近访问时间 %v 早于消费者 %q 的 %v", asset.ID, usage.Summary.LastAccessedAt, consumer.Name, consumer.LastAccessedAt)
			}
		}
		impact, err := state.AssetImpactAnalysis(asset.ID, "")
		if err != nil {
			t.Fatalf("%s 影响分析失败：%v", asset.ID, err)
		}
		direct := map[string]ImpactConsumer{}
		masked := 0
		for _, consumer := range impact.Consumers {
			if consumer.Distance != 1 {
				continue
			}
			if consumer.Masked {
				masked++
				continue
			}
			direct[consumer.Name] = consumer
		}
		teamConsumers := map[string]ImpactConsumer{}
		for _, team := range usage.Downstream.Teams {
			for _, name := range team.Consumers {
				if _, exists := teamConsumers[name]; exists {
					t.Errorf("%s 的消费者 %q 出现在多个团队中", asset.ID, name)
				}
				teamConsumers[name] = direct[name]
			}
			if team.AssetCount != len(team.Consumers) {
				t.Errorf("%s 团队 %q 的资产数与清单不一致：%d vs %d", asset.ID, team.Team, team.AssetCount, len(team.Consumers))
			}
			if strings.TrimSpace(team.Team) == "" {
				t.Errorf("%s 的团队名不能为空", asset.ID)
			}
		}
		if usage.Downstream.MaskedCount != masked {
			t.Errorf("%s 的遮罩下游计数与影响分析不一致：%d vs %d", asset.ID, usage.Downstream.MaskedCount, masked)
		}
		if len(teamConsumers) != len(direct) {
			t.Errorf("%s 的直接下游团队清单与影响分析不一致：%d vs %d", asset.ID, len(teamConsumers), len(direct))
		}
		for name, consumer := range teamConsumers {
			if consumer.Name == "" {
				t.Errorf("%s 的消费者 %q 不在影响分析的直接下游中", asset.ID, name)
			}
		}
		// 团队归属必须与血缘节点的 Owner 一致。
		for _, team := range usage.Downstream.Teams {
			for _, name := range team.Consumers {
				if owner := direct[name].Owner; owner != team.Team && !(owner == "" && team.Team == "Owner 未登记") {
					t.Errorf("%s 的消费者 %q Owner=%q 与团队 %q 不一致", asset.ID, name, owner, team.Team)
				}
			}
		}
		// 上游写入方必须能在血缘入边中找到同一 producerId。
		writerCount := 0
		for _, item := range usage.Upstream.Items {
			if item.Role != "writer" {
				continue
			}
			writerCount++
			found := false
			for _, position := range state.lineage.tableIn[asset.ID] {
				if state.lineage.tableEdges[position].ProducerID == item.ID {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("%s 的写入方 %q 不在血缘入边中", asset.ID, item.ID)
			}
		}
		hasInbound := len(state.lineage.tableIn[asset.ID]) > 0
		if hasInbound && (usage.Upstream.State != DataStateCollected || writerCount == 0) {
			t.Errorf("%s 有血缘入边，写入方不能被标记为未采集：%+v", asset.ID, usage.Upstream)
		}
		if !hasInbound && usage.Upstream.State != DataStateNotCollected {
			t.Errorf("%s 没有血缘入边，写入方必须是 not-collected 而不是空集合：%+v", asset.ID, usage.Upstream)
		}
		// 质量规则数与质量域一致：只对进入风险集合的资产断言（无风险资产不返回 RiskAsset）。
		quality := state.quality[asset.ID]
		for _, risk := range risks {
			if risk.AssetID != asset.ID {
				continue
			}
			if risk.QualityRuleCount != len(quality.Rules) {
				t.Errorf("%s 的风险资产质量规则数与质量域不一致：%d vs %d", asset.ID, risk.QualityRuleCount, len(quality.Rules))
			}
			if risk.OwnerMissing != (strings.TrimSpace(risk.Owner) == "") {
				t.Errorf("%s 的 ownerMissing 与 owner 字段不一致：%+v", asset.ID, risk)
			}
		}
	}
	// customer 的弃用消费者必须覆盖血缘直接下游，不能漏掉真实消费者。
	customer := usageForTest(t, state, "customer")
	deprecationNames := map[string]bool{}
	for _, consumer := range customer.Deprecation.Consumers {
		deprecationNames[consumer.Name] = true
	}
	for _, team := range customer.Downstream.Teams {
		for _, name := range team.Consumers {
			if !deprecationNames[name] {
				t.Errorf("customer 的弃用消费者清单漏掉血缘直接下游 %q", name)
			}
		}
	}
	// 目录一致性：除刻意构造 Owner 缺口的 events 外，风险 Owner 必须来自数据产品目录。
	profiles := map[string]AssetProfile{}
	for _, asset := range assets {
		if profile, ok := state.AssetProfileByID(asset.ID); ok {
			profiles[asset.ID] = profile
		}
	}
	for _, risk := range usageRisksForTest(t, state, DefaultUsageRiskThresholdDays) {
		profile := profiles[risk.AssetID]
		if risk.AssetID == "events" {
			if risk.OwnerMissing {
				if !strings.Contains(risk.OwnerNote, profile.DataProduct.Owner) {
					t.Errorf("events 的 Owner 缺口说明必须保留目录业务负责人 %q：%q", profile.DataProduct.Owner, risk.OwnerNote)
				}
			}
			continue
		}
		if risk.Owner != profile.DataProduct.Owner {
			t.Errorf("%s 的风险 Owner 与目录数据产品 Owner 不一致：%q vs %q", risk.AssetID, risk.Owner, profile.DataProduct.Owner)
		}
	}
}

// ---------------------------------------------------------------------------
// 接口状态、申请校验与「永不执行」
// ---------------------------------------------------------------------------

func TestUsageEndpointsAndDeprecationRequestSafety(t *testing.T) {
	state := NewState()
	server := httptest.NewServer(NewHandler(state, ""))
	defer server.Close()

	var usageRecord Record[AssetUsage]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/assets/orders/usage", &usageRecord); status != http.StatusOK {
		t.Fatalf("资产使用接口必须返回 200，得到 %d", status)
	}
	if usageRecord.State != DataStateCollected || usageRecord.Value == nil || usageRecord.Value.AssetID != "orders" {
		t.Fatalf("资产使用必须是 collected 且带 orders：%+v", usageRecord)
	}
	if usageRecord.Value.Summary.QueryCount <= 0 || usageRecord.Value.Summary.LastAccessedAt == nil {
		t.Errorf("orders 必须有查询次数与最近访问时间：%+v", usageRecord.Value.Summary)
	}

	var usageMissing Record[AssetUsage]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/assets/missing/usage", &usageMissing); status != http.StatusNotFound {
		t.Errorf("未知资产使用接口必须返回 404，得到 %d", status)
	}
	if usageMissing.State != DataStateNotConnected || usageMissing.Value != nil {
		t.Errorf("未知资产必须返回 not-connected 且 value=null：%+v", usageMissing)
	}

	var sharing Collection[SharingObject]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/assets/orders/sharing", &sharing); status != http.StatusOK {
		t.Fatalf("共享对象接口必须返回 200，得到 %d", status)
	}
	if sharing.State != DataStateCollected || len(sharing.Items) != 2 {
		t.Fatalf("orders 应有 2 个共享对象：%+v", sharing)
	}
	var sharingMissing Collection[SharingObject]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/assets/missing/sharing", &sharingMissing); status != http.StatusNotFound {
		t.Errorf("未知资产共享接口必须返回 404，得到 %d", status)
	}
	if sharingMissing.State != DataStateNotConnected || len(sharingMissing.Items) != 0 {
		t.Errorf("未知资产必须返回 not-connected 与空 items：%+v", sharingMissing)
	}

	var risks Collection[RiskAsset]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/usage/risk", &risks); status != http.StatusOK {
		t.Fatalf("风险资产接口必须返回 200，得到 %d", status)
	}
	if risks.State != DataStateCollected || len(risks.Items) != 3 {
		t.Fatalf("默认阈值下应有 3 张风险资产：%+v", risks)
	}
	for _, path := range []string{
		"/api/v1/usage/risk?unusedDays=0",
		"/api/v1/usage/risk?unusedDays=366",
		"/api/v1/usage/risk?unusedDays=-1",
		"/api/v1/usage/risk?unusedDays=abc",
	} {
		if status, _ := deploymentGetJSON(t, server, path, nil); status != http.StatusBadRequest {
			t.Errorf("%s 必须返回 400，得到 %d", path, status)
		}
	}
	var relaxed Collection[RiskAsset]
	if status, _ := deploymentGetJSON(t, server, "/api/v1/usage/risk?unusedDays=365", &relaxed); status != http.StatusOK {
		t.Fatalf("合法阈值必须返回 200，得到 %d", status)
	}
	for _, item := range relaxed.Items {
		if item.UnusedThresholdDays != 365 {
			t.Errorf("风险条目必须披露实际阈值 365，得到 %d", item.UnusedThresholdDays)
		}
	}

	// 申请前快照：申请不得改变共享或弃用状态。
	beforeUsage := usageForTest(t, state, "customer")
	beforeSharing := usageSharingForTest(t, state, "customer")

	response, payload := deploymentPostJSON(t, server, "/api/v1/assets/customer/deprecation-requests",
		`{"action":"notify-consumers","reason":"迁移期重新通知未确认消费者。"}`)
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("弃用申请必须返回 201，得到 %d · %s", response.StatusCode, string(payload))
	}
	if got := response.Header.Get("X-LakeView-Execution"); got != UsageExecutionHeader {
		t.Errorf("弃用申请响应头必须是 %q，得到 %q", UsageExecutionHeader, got)
	}
	var requestRecord Record[DeprecationRequest]
	if err := json.Unmarshal(payload, &requestRecord); err != nil {
		t.Fatalf("解析弃用申请响应失败：%v · %s", err, string(payload))
	}
	if requestRecord.State != DataStateCollected || requestRecord.Value == nil {
		t.Fatalf("弃用申请必须是 collected 且带 value：%+v", requestRecord)
	}
	request := *requestRecord.Value
	if !request.RequiresApproval || request.Executed || request.State != DeprecationRequestPending {
		t.Errorf("弃用申请必须固定 requiresApproval=true、executed=false、state=pending：%+v", request)
	}
	if request.Action != DeprecationActionNotifyConsumers || request.AssetID != "customer" {
		t.Errorf("申请必须带正确动作与资产：%+v", request)
	}
	if request.Impact.ConsumerCount != 5 || request.Impact.UnconfirmedConsumerCount != 3 || request.Impact.ActiveSubscriberCount != 0 {
		t.Errorf("申请影响范围必须带消费者与订阅计数：%+v", request.Impact)
	}
	if request.Impact.DownstreamAssetCount != 1 || request.Impact.SharingObjectCount != 1 {
		t.Errorf("申请影响范围必须带下游资产与共享对象数：%+v", request.Impact)
	}
	if request.Impact.ReplacementAssetID != "customer_360_v2" || request.Impact.PlannedDeprecationAt == nil {
		t.Errorf("申请影响范围必须带替代资产与弃用日期：%+v", request.Impact)
	}
	if len(request.RiskNotes) < 2 || strings.TrimSpace(request.ExecutionNote) == "" {
		t.Errorf("申请必须带风险提示与执行边界：%+v", request)
	}
	for _, note := range request.RiskNotes {
		if strings.Contains(note, "已执行") && !strings.Contains(note, "不等于") {
			t.Errorf("风险提示不能声称已经执行：%q", note)
		}
	}
	assertDemoUsageEvidence(t, "弃用申请", request.Evidence)
	assertDemoUsageEvidence(t, "弃用申请影响", request.Impact.Evidence)

	if requests := state.DeprecationRequests(); len(requests) != 1 {
		t.Errorf("控制面必须登记 1 条申请，得到 %d", len(requests))
	}
	afterUsage := usageForTest(t, state, "customer")
	afterSharing := usageSharingForTest(t, state, "customer")
	if afterUsage.Deprecation.Status != beforeUsage.Deprecation.Status ||
		afterUsage.Deprecation.ConfirmedCount != beforeUsage.Deprecation.ConfirmedCount ||
		afterUsage.Deprecation.UnconfirmedCount != beforeUsage.Deprecation.UnconfirmedCount {
		t.Errorf("弃用申请不能改变弃用状态：before=%+v after=%+v", beforeUsage.Deprecation, afterUsage.Deprecation)
	}
	if len(afterSharing) != len(beforeSharing) || afterSharing[0].RefreshState != beforeSharing[0].RefreshState ||
		afterSharing[0].SubscriberCount != beforeSharing[0].SubscriberCount {
		t.Errorf("弃用申请不能改变共享状态：before=%+v after=%+v", beforeSharing, afterSharing)
	}

	// 未知资产：404 + not-connected。
	response, payload = deploymentPostJSON(t, server, "/api/v1/assets/missing/deprecation-requests", `{"action":"notify-consumers"}`)
	if response.StatusCode != http.StatusNotFound {
		t.Errorf("未知资产的弃用申请必须返回 404，得到 %d", response.StatusCode)
	}
	var missingRequest Record[DeprecationRequest]
	if err := json.Unmarshal(payload, &missingRequest); err != nil {
		t.Fatalf("解析未知资产响应失败：%v · %s", err, string(payload))
	}
	if missingRequest.State != DataStateNotConnected || missingRequest.Value != nil {
		t.Errorf("未知资产申请必须返回 not-connected 且 value=null：%+v", missingRequest)
	}

	// 非法申请必须 400 且不能登记。
	beforeInvalid := len(state.DeprecationRequests())
	for _, body := range []string{
		`{}`,
		`{"action":""}`,
		`{"action":"delete"}`,
		`{"action":"notify-consumers","reason":"` + strings.Repeat("注", UsageMaxReasonRunes+1) + `"}`,
		`{"action":"notify-consumers","executed":true}`,
		`{"action":"notify-consumers","state":"pending"}`,
		`not-json`,
	} {
		response, _ := deploymentPostJSON(t, server, "/api/v1/assets/customer/deprecation-requests", body)
		if response.StatusCode != http.StatusBadRequest {
			t.Errorf("非法弃用申请 %q 必须返回 400，得到 %d", body, response.StatusCode)
		}
	}
	if afterInvalid := len(state.DeprecationRequests()); afterInvalid != beforeInvalid {
		t.Errorf("非法申请不能登记：%d → %d", beforeInvalid, afterInvalid)
	}
	// 原因长度边界：恰好 200 字允许；request-deprecation 动作合法。
	if err := ValidateDeprecationRequest(DeprecationRequestInput{Action: DeprecationActionNotifyConsumers, Reason: strings.Repeat("注", UsageMaxReasonRunes)}); err != nil {
		t.Errorf("200 字原因应该合法：%v", err)
	}
	response, _ = deploymentPostJSON(t, server, "/api/v1/assets/payment/deprecation-requests", `{"action":"request-deprecation"}`)
	if response.StatusCode != http.StatusCreated {
		t.Errorf("request-deprecation 申请必须返回 201，得到 %d", response.StatusCode)
	}
	if requests := state.DeprecationRequests(); len(requests) != 2 {
		t.Errorf("合法申请应累计为 2 条，得到 %d", len(requests))
	}
}

// ---------------------------------------------------------------------------
// 演示数据形态
// ---------------------------------------------------------------------------

func TestUsageTopConsumersCoverAllFiveKinds(t *testing.T) {
	state := NewState()
	kinds := map[ConsumerKind]bool{}
	for _, asset := range state.Snapshot().Assets {
		usage := usageForTest(t, state, asset.ID)
		previousCount := 0
		for index, consumer := range usage.TopConsumers {
			kinds[consumer.Kind] = true
			if !consumer.Kind.Valid() {
				t.Errorf("%s 的消费者类型非法：%q", asset.ID, consumer.Kind)
			}
			if strings.TrimSpace(consumer.Name) == "" || consumer.QueryCount <= 0 {
				t.Errorf("%s 的消费者必须带名称与正次数：%+v", asset.ID, consumer)
			}
			if index > 0 && consumer.QueryCount > previousCount {
				t.Errorf("%s 的 Top 消费者必须按次数降序：%+v", asset.ID, usage.TopConsumers)
			}
			previousCount = consumer.QueryCount
			assertDemoUsageEvidence(t, asset.ID+" 消费者 "+consumer.Name, consumer.Evidence)
		}
	}
	for _, kind := range ConsumerKinds() {
		if !kinds[kind] {
			t.Errorf("演示数据必须覆盖消费者类型 %q", kind)
		}
	}
	// 单张资产也覆盖五类，保证页签表格有完整形态可展示。
	ordersKinds := map[ConsumerKind]bool{}
	for _, consumer := range usageForTest(t, state, "orders").TopConsumers {
		ordersKinds[consumer.Kind] = true
	}
	if len(ordersKinds) != len(ConsumerKinds()) {
		t.Errorf("orders 应覆盖全部五类消费者，得到 %v", ordersKinds)
	}
}

// ---------------------------------------------------------------------------
// camelCase 契约与 SSE 隔离
// ---------------------------------------------------------------------------

func TestUsageCamelCaseContract(t *testing.T) {
	state := NewState()
	usage := usageForTest(t, state, "orders")
	payload, err := json.Marshal(usage)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "assetUsage",
		"assetId", "assetName", "namespace", "summary", "topConsumers",
		"upstream", "downstream", "deprecation", "note", "evidence",
	)
	summary, _ := decoded["summary"].(map[string]any)
	requireJSONKeys(t, summary, "assetUsage.summary",
		"queryCount", "uniqueUserCount", "lastAccessedAt", "readBytes", "writtenBytes",
		"readRows", "peak", "trend", "note", "evidence",
	)
	trend, _ := summary["trend"].(map[string]any)
	requireJSONKeys(t, trend, "assetUsage.summary.trend",
		"points", "samplingInterval", "coverage", "window", "pointCount", "totalQueryCount", "note", "evidence",
	)
	peak, _ := summary["peak"].(map[string]any)
	requireJSONKeys(t, peak, "assetUsage.summary.peak", "window", "hours", "peakHour", "peakQueryCount", "note", "evidence")
	consumers, _ := decoded["topConsumers"].([]any)
	if len(consumers) == 0 {
		t.Fatal("orders 必须有高频消费者")
	}
	consumer, _ := consumers[0].(map[string]any)
	requireJSONKeys(t, consumer, "assetUsage.topConsumers[0]",
		"kind", "name", "queryCount", "lastAccessedAt", "resultRows", "note", "evidence",
	)
	upstream, _ := decoded["upstream"].(map[string]any)
	requireJSONKeys(t, upstream, "assetUsage.upstream", "items", "state", "note", "evidence")
	downstream, _ := decoded["downstream"].(map[string]any)
	requireJSONKeys(t, downstream, "assetUsage.downstream",
		"teams", "totalAssetCount", "maskedCount", "state", "note", "evidence",
	)
	deprecation, _ := decoded["deprecation"].(map[string]any)
	requireJSONKeys(t, deprecation, "assetUsage.deprecation",
		"status", "catalogDeprecated", "deprecatedAt", "noticeSentAt", "replacementAssetId",
		"consumers", "confirmedCount", "unconfirmedCount", "nextAction", "nextActionExecuted",
		"note", "evidence",
	)
	assertNoSnakeCaseKeys(t, decoded, "assetUsage")

	sharing := usageSharingForTest(t, state, "orders")[0]
	payload, err = json.Marshal(sharing)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "sharingObject",
		"id", "name", "kind", "scope", "intent", "refreshState", "lastSyncedAt",
		"refreshReason", "subscribers", "subscriberCount", "activeSubscriberCount", "note", "evidence",
	)
	assertNoSnakeCaseKeys(t, decoded, "sharingObject")

	risks := usageRisksForTest(t, state, DefaultUsageRiskThresholdDays)
	payload, err = json.Marshal(risks[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "riskAsset",
		"assetId", "assetName", "namespace", "owner", "ownerSource", "ownerMissing", "ownerNote",
		"hasQualityRules", "qualityRuleCount", "enabledQualityRuleCount", "lastReadAt", "idleDays",
		"longUnused", "unusedThresholdDays", "thresholdNote", "sharingObjectCount",
		"activeSubscriberCount", "deprecated", "unconfirmedConsumerCount", "risks", "severity",
		"note", "evidence",
	)
	assertNoSnakeCaseKeys(t, decoded, "riskAsset")

	request, err := state.CreateDeprecationRequest("customer", DeprecationRequestInput{Action: DeprecationActionRequestDeprecation, Reason: "契约测试"})
	if err != nil {
		t.Fatal(err)
	}
	payload, err = json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "deprecationRequest",
		"requestId", "assetId", "assetName", "action", "reason", "requestedAt",
		"requiresApproval", "executed", "state", "impact", "riskNotes", "executionNote",
		"note", "evidence",
	)
	assertNoSnakeCaseKeys(t, decoded, "deprecationRequest")
	impact, _ := decoded["impact"].(map[string]any)
	requireJSONKeys(t, impact, "deprecationRequest.impact",
		"deprecationStatus", "consumerCount", "confirmedConsumerCount", "unconfirmedConsumerCount",
		"downstreamAssetCount", "sharingObjectCount", "activeSubscriberCount",
		"plannedDeprecationAt", "replacementAssetId", "note", "evidence",
	)
}

func TestUsageStaysOutOfRealtimeSnapshot(t *testing.T) {
	payload, err := json.Marshal(NewState().Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, leaked := range []string{
		`"uniqueUserCount"`, `"topConsumers"`, `"sharingObjects"`, `"riskAssets"`,
		`"deprecationStatus"`, `"peakHours"`, `"longUnused"`, `"unconfirmedConsumerCount"`,
		`"refreshState"`, `"subscriberCount"`, `"readBytes"`, `"writtenBytes"`,
	} {
		if strings.Contains(text, leaked) {
			t.Fatalf("2 秒 SSE 快照不应携带使用与共享域字段 %s", leaked)
		}
	}
}

// ---------------------------------------------------------------------------
// 证据契约
// ---------------------------------------------------------------------------

func TestUsageEvidenceIsAlwaysDemo(t *testing.T) {
	state := NewState()
	assets := state.Snapshot().Assets
	for _, asset := range assets {
		usage := usageForTest(t, state, asset.ID)
		assertDemoUsageEvidence(t, asset.ID+" 使用与共享", usage.Evidence)
		assertDemoUsageEvidence(t, asset.ID+" 热度摘要", usage.Summary.Evidence)
		assertDemoUsageEvidence(t, asset.ID+" 趋势", usage.Summary.Trend.Evidence)
		assertDemoUsageEvidence(t, asset.ID+" 高峰时段", usage.Summary.Peak.Evidence)
		assertDemoUsageEvidence(t, asset.ID+" 上游依赖", usage.Upstream.Evidence)
		assertDemoUsageEvidence(t, asset.ID+" 下游团队", usage.Downstream.Evidence)
		assertDemoUsageEvidence(t, asset.ID+" 弃用状态", usage.Deprecation.Evidence)
		for _, consumer := range usage.TopConsumers {
			assertDemoUsageEvidence(t, asset.ID+" 消费者 "+consumer.Name, consumer.Evidence)
		}
		for _, team := range usage.Downstream.Teams {
			assertDemoUsageEvidence(t, asset.ID+" 团队 "+team.Team, team.Evidence)
		}
		for _, item := range usage.Upstream.Items {
			assertDemoUsageEvidence(t, asset.ID+" 上游 "+item.ID, item.Evidence)
		}
		for _, object := range usageSharingForTest(t, state, asset.ID) {
			assertDemoUsageEvidence(t, asset.ID+" 共享 "+object.ID, object.Evidence)
		}
	}
	for _, risk := range usageRisksForTest(t, state, DefaultUsageRiskThresholdDays) {
		assertDemoUsageEvidence(t, "风险资产 "+risk.AssetID, risk.Evidence)
	}
	request, err := state.CreateDeprecationRequest("orders", DeprecationRequestInput{Action: DeprecationActionNotifyConsumers})
	if err != nil {
		t.Fatal(err)
	}
	assertDemoUsageEvidence(t, "弃用申请", request.Evidence)
	assertDemoUsageEvidence(t, "弃用申请影响", request.Impact.Evidence)
	if request.Executed || !request.RequiresApproval || request.State != DeprecationRequestPending {
		t.Errorf("弃用申请固定字段错误：%+v", request)
	}
	if strings.Contains(request.ExecutionNote, "将发送通知") {
		t.Errorf("执行边界说明不能声称会发送通知：%q", request.ExecutionNote)
	}
}

// 保证测试辅助函数在编译期被使用（避免未来删除用例后留下未使用告警）。
var _ = fmt.Sprintf
