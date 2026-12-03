package control

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func assertDemoLineageEvidence(t *testing.T, name string, meta EvidenceMeta) {
	t.Helper()
	if !meta.Valid() || meta.Origin != OriginDemo {
		t.Errorf("%s 必须是合法的 demo 证据：%+v", name, meta)
	}
	if meta.Source != "内置演示血缘图" {
		t.Errorf("%s 的 source 必须写明内置演示血缘图，得到 %q", name, meta.Source)
	}
	if meta.ObservedAt != nil {
		t.Errorf("%s 是演示血缘数据，不能声明观测时间：%v", name, meta.ObservedAt)
	}
	if !meta.IsEstimate {
		t.Errorf("%s 的 isEstimate 必须为 true", name)
	}
	if strings.TrimSpace(meta.Window) == "" || strings.TrimSpace(meta.Retention) == "" {
		t.Errorf("%s 必须写明统计窗口与保留范围：%+v", name, meta)
	}
}

func lineageNodeIDs(graph LineageGraph) map[string]bool {
	ids := make(map[string]bool, len(graph.Nodes))
	for _, node := range graph.Nodes {
		ids[node.ID] = true
	}
	return ids
}

func lineageEdgeKeys(graph LineageGraph) map[string]bool {
	keys := make(map[string]bool, len(graph.Edges))
	for _, edge := range graph.Edges {
		keys[lineageEdgeKey(edge)] = true
	}
	return keys
}

func findLineageNodeInGraph(graph LineageGraph, id string) (LineageNode, bool) {
	for _, node := range graph.Nodes {
		if node.ID == id {
			return node, true
		}
	}
	return LineageNode{}, false
}

func findImpactConsumer(analysis ImpactAnalysis, id string) (ImpactConsumer, bool) {
	for _, consumer := range analysis.Consumers {
		if consumer.NodeID == id {
			return consumer, true
		}
	}
	return ImpactConsumer{}, false
}

func TestDemoLineageStoryCoversRequiredNodesProducersAndEvidence(t *testing.T) {
	state := NewState()
	assets := state.Snapshot().Assets
	allGraphs := make([]LineageGraph, 0, len(assets))
	for _, asset := range assets {
		graph, err := state.AssetLineageGraph(asset.ID, LineageRequest{Direction: LineageDirectionBoth, Depth: MaxLineageDepth})
		if err != nil {
			t.Fatalf("资产 %q 血缘图构建失败：%v", asset.ID, err)
		}
		allGraphs = append(allGraphs, graph)
	}

	nodeKinds := map[LineageNodeKind]bool{}
	producers := map[LineageProducer]bool{}
	pipelineIDs := map[string]bool{}
	for _, pipeline := range state.Snapshot().Pipelines {
		pipelineIDs[pipeline.ID] = true
	}
	procedureEdges := 0
	queryEdges := 0
	sqlEdges := 0
	pipelineEdges := 0
	for _, graph := range allGraphs {
		assertDemoLineageEvidence(t, "graph", graph.Evidence)
		for _, node := range graph.Nodes {
			assertDemoLineageEvidence(t, "node "+node.ID, node.Evidence)
			if !node.Kind.Valid() {
				t.Fatalf("节点 %q 的类型非法：%q", node.ID, node.Kind)
			}
			nodeKinds[node.Kind] = true
			if node.Visibility != LineageVisibilityVisible && node.Visibility != LineageVisibilityMasked {
				t.Fatalf("节点 %q 的可见性非法：%q", node.ID, node.Visibility)
			}
		}
		for _, edge := range graph.Edges {
			assertDemoLineageEvidence(t, "edge "+lineageEdgeKey(edge), edge.Evidence)
			if !edge.ProducedBy.Valid() {
				t.Fatalf("血缘边 %q 的执行证据类型非法：%q", lineageEdgeKey(edge), edge.ProducedBy)
			}
			if edge.ProducerID == "" {
				t.Fatalf("血缘边 %q 缺少 producerId", lineageEdgeKey(edge))
			}
			producers[edge.ProducedBy] = true
			switch edge.ProducedBy {
			case LineageProducerPipeline:
				pipelineEdges++
				if !pipelineIDs[edge.ProducerID] {
					t.Fatalf("Pipeline 血缘边的 producerId %q 无法回查既有 pipelines", edge.ProducerID)
				}
			case LineageProducerProcedure:
				procedureEdges++
			case LineageProducerQuery:
				queryEdges++
			case LineageProducerSQL:
				sqlEdges++
			}
			if edge.SQLText == "" && edge.ToNodeID != "masked-7f3a" {
				t.Fatalf("可见血缘边 %q 缺少 SQL 文本", lineageEdgeKey(edge))
			}
		}
	}

	for _, kind := range LineageNodeKinds() {
		if !nodeKinds[kind] {
			t.Errorf("演示血缘未覆盖节点类型 %q", kind)
		}
	}
	for _, producer := range LineageProducers() {
		if !producers[producer] {
			t.Errorf("演示血缘未覆盖执行证据类型 %q", producer)
		}
	}
	if pipelineEdges == 0 || queryEdges == 0 || sqlEdges == 0 || procedureEdges == 0 {
		t.Fatalf("Pipeline / SQL / 查询 / 存储过程血缘边不能为空：pipeline=%d sql=%d query=%d procedure=%d", pipelineEdges, sqlEdges, queryEdges, procedureEdges)
	}

	ordersGraph, err := state.AssetLineageGraph("orders", LineageRequest{Direction: LineageDirectionBoth, Depth: MaxLineageDepth})
	if err != nil {
		t.Fatal(err)
	}
	orderNodeIDs := lineageNodeIDs(ordersGraph)
	for _, want := range []string{"orders", "src-postgres-orders", "v-order-payment", "payment", "starrocks-payment", "dash-orders-daily", "rpt-order-region-tableau", "masked-7f3a"} {
		if !orderNodeIDs[want] {
			t.Errorf("orders 血缘图缺少节点 %q，当前节点：%v", want, orderNodeIDs)
		}
	}
	paymentNode, ok := findLineageNodeInGraph(ordersGraph, "payment")
	if !ok {
		t.Fatal("orders 血缘图缺少 payment")
	}
	if paymentNode.Kind != LineageKindMaterializedView {
		t.Fatalf("payment 应为物化视图，得到 %q", paymentNode.Kind)
	}
	if len(paymentNode.SensitiveTags) == 0 {
		t.Fatal("payment 必须继承上游敏感标签")
	}
	externalUnsupported := 0
	for _, entry := range ordersGraph.Unsupported {
		if entry.Kind == LineageUnsupportedExternal {
			externalUnsupported++
		}
	}
	if externalUnsupported == 0 {
		t.Fatal("外部系统节点必须给出 external-not-connected 未展开原因")
	}

	eventsGraph, err := state.AssetLineageGraph("events", LineageRequest{Direction: LineageDirectionDownstream, Depth: 3})
	if err != nil {
		t.Fatal(err)
	}
	eventNodeIDs := lineageNodeIDs(eventsGraph)
	for _, want := range []string{"events", "dt-growth-funnel", "dash-growth-funnel", "model-churn-propensity", "feature-utm-attribution", "agent-growth-copilot"} {
		if !eventNodeIDs[want] {
			t.Errorf("events 血缘图缺少节点 %q，当前节点：%v", want, eventNodeIDs)
		}
	}
	funnelNode, ok := findLineageNodeInGraph(eventsGraph, "dt-growth-funnel")
	if !ok {
		t.Fatal("events 血缘图缺少 dt-growth-funnel")
	}
	if !containsString(funnelNode.SensitiveTags, "PII-中敏") {
		t.Fatalf("dt-growth-funnel 必须继承 PII-中敏 标签，得到 %v", funnelNode.SensitiveTags)
	}
	for _, tag := range funnelNode.SensitiveTags {
		if lineageTagOrder(tag) >= len(demoSensitiveTagOrder) {
			t.Fatalf("敏感标签 %q 不在步骤 03 的治理标签词汇中", tag)
		}
	}
	if funnelNode.External {
		t.Fatal("dt-growth-funnel 是本地动态表，不应标记为外部系统")
	}

	customerGraph, err := state.AssetLineageGraph("customer", LineageRequest{Direction: LineageDirectionDownstream, Depth: 1})
	if err != nil {
		t.Fatal(err)
	}
	if !lineageNodeIDs(customerGraph)["customer-360-daily"] {
		t.Fatal("customer 血缘图必须包含存储过程产出的 customer_360_daily")
	}
}

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

func TestDemoLineageGraphDeduplicatesNodesAndEdges(t *testing.T) {
	state := NewState()
	graph, err := state.AssetLineageGraph("orders", LineageRequest{Direction: LineageDirectionBoth, Depth: MaxLineageDepth})
	if err != nil {
		t.Fatal(err)
	}
	nodeIDs := lineageNodeIDs(graph)
	if len(nodeIDs) != len(graph.Nodes) {
		t.Fatalf("血缘图节点必须去重：%d 个 id / %d 个节点", len(nodeIDs), len(graph.Nodes))
	}
	edgeKeys := lineageEdgeKeys(graph)
	if len(edgeKeys) != len(graph.Edges) {
		t.Fatalf("血缘图边必须去重：%d 个 key / %d 条边", len(edgeKeys), len(graph.Edges))
	}

	nodes := []LineageNode{
		{ID: "a", Kind: LineageKindTable, Name: "a", Visibility: LineageVisibilityVisible, SensitiveTags: []string{"核心资产"}},
		{ID: "a", Kind: LineageKindTable, Name: "a", Visibility: LineageVisibilityVisible, SensitiveTags: []string{"PII-低敏"}},
	}
	edges := []LineageEdge{{
		FromNodeID: "a", ToNodeID: "b", Level: LineageLevelTable, ProducedBy: LineageProducerQuery, ProducerID: "q-test",
	}}
	index := newLineageIndex(nodes, append(edges, edges[0]), nil, map[string]map[string]bool{"a": {"x": true}})
	if len(index.nodes) != 1 {
		t.Fatalf("重复节点必须合并，得到 %d", len(index.nodes))
	}
	if len(index.nodes["a"].SensitiveTags) != 2 {
		t.Fatalf("重复节点必须合并敏感标签，得到 %v", index.nodes["a"].SensitiveTags)
	}
	if len(index.tableEdges) != 1 {
		t.Fatalf("重复边必须合并，得到 %d", len(index.tableEdges))
	}
}

func TestLineageGraphTrimsByDirectionAndDepth(t *testing.T) {
	state := NewState()
	downstream, err := state.AssetLineageGraph("orders", LineageRequest{Direction: LineageDirectionDownstream, Depth: 1})
	if err != nil {
		t.Fatal(err)
	}
	downstreamIDs := lineageNodeIDs(downstream)
	for _, want := range []string{"orders", "v-order-payment", "dash-orders-daily", "rpt-order-region-tableau"} {
		if !downstreamIDs[want] {
			t.Errorf("下游 1 跳应包含 %q，当前：%v", want, downstreamIDs)
		}
	}
	for _, unwanted := range []string{"payment", "src-postgres-orders", "starrocks-payment"} {
		if downstreamIDs[unwanted] {
			t.Errorf("下游 1 跳不应包含 %q", unwanted)
		}
	}
	depthLimited := false
	for _, entry := range downstream.Unsupported {
		if entry.Kind == LineageUnsupportedDepthLimit && entry.NodeID == "v-order-payment" {
			depthLimited = true
		}
	}
	if !depthLimited {
		t.Fatal("达到深度上限时必须在 v-order-payment 上给出 depth-limit 原因")
	}

	upstream, err := state.AssetLineageGraph("orders", LineageRequest{Direction: LineageDirectionUpstream, Depth: 1})
	if err != nil {
		t.Fatal(err)
	}
	upstreamIDs := lineageNodeIDs(upstream)
	if !upstreamIDs["orders"] || !upstreamIDs["src-postgres-orders"] {
		t.Fatalf("上游 1 跳应包含 orders 与 src-postgres-orders，当前：%v", upstreamIDs)
	}
	if upstreamIDs["v-order-payment"] || upstreamIDs["dash-orders-daily"] {
		t.Fatal("上游方向不应包含下游节点")
	}

	paymentUpstream, err := state.AssetLineageGraph("payment", LineageRequest{Direction: LineageDirectionUpstream, Depth: 1})
	if err != nil {
		t.Fatal(err)
	}
	paymentIDs := lineageNodeIDs(paymentUpstream)
	if !paymentIDs["payment"] || !paymentIDs["v-order-payment"] {
		t.Fatalf("payment 上游 1 跳应包含 payment 与 v-order-payment，当前：%v", paymentIDs)
	}
	if paymentIDs["starrocks-payment"] {
		t.Fatal("上游方向不应包含 starrocks-payment")
	}

	both, err := state.AssetLineageGraph("orders", LineageRequest{Direction: LineageDirectionBoth, Depth: 2})
	if err != nil {
		t.Fatal(err)
	}
	bothIDs := lineageNodeIDs(both)
	if !bothIDs["src-postgres-orders"] || !bothIDs["v-order-payment"] || !bothIDs["payment"] {
		t.Fatalf("双向 2 跳应同时包含上下游节点，当前：%v", bothIDs)
	}
	if bothIDs["starrocks-payment"] {
		t.Fatal("双向 2 跳不应包含 3 跳的 starrocks-payment")
	}
}

func TestLineageColumnExpansionIncludesDownstreamColumnsAndTables(t *testing.T) {
	state := NewState()
	graph, err := state.AssetLineageGraph("orders", LineageRequest{
		Direction: LineageDirectionDownstream,
		Depth:     1,
		Column:    "customer_id",
	})
	if err != nil {
		t.Fatal(err)
	}
	if graph.Root.Level != LineageLevelColumn || graph.Root.Column != "customer_id" || graph.Root.NodeID != "orders::customer_id" {
		t.Fatalf("列级根节点不正确：%+v", graph.Root)
	}
	ids := lineageNodeIDs(graph)
	for _, want := range []string{
		"orders::customer_id",
		"v-order-payment::customer_id",
		"dash-orders-daily::customer_id",
		"orders",
		"v-order-payment",
		"dash-orders-daily",
	} {
		if !ids[want] {
			t.Errorf("列级展开缺少 %q，当前：%v", want, ids)
		}
	}
	columnEdges := 0
	tableEdges := 0
	for _, edge := range graph.Edges {
		switch edge.Level {
		case LineageLevelColumn:
			columnEdges++
			if len(edge.FromColumns) != 1 || len(edge.ToColumns) != 1 {
				t.Fatalf("列级边必须携带 fromColumns / toColumns：%+v", edge)
			}
		case LineageLevelTable:
			tableEdges++
		default:
			t.Fatalf("未知血缘层级：%q", edge.Level)
		}
	}
	if columnEdges < 2 || tableEdges < 2 {
		t.Fatalf("列级展开必须同时保留列级与表级关系：column=%d table=%d", columnEdges, tableEdges)
	}

	eventsGraph, err := state.AssetLineageGraph("events", LineageRequest{
		Direction: LineageDirectionDownstream,
		Depth:     2,
		Column:    "user_id",
	})
	if err != nil {
		t.Fatal(err)
	}
	eventIDs := lineageNodeIDs(eventsGraph)
	for _, want := range []string{
		"events::user_id",
		"dt-growth-funnel::user_id",
		"model-churn-propensity::user_id",
		"feature-utm-attribution::user_id",
		"agent-growth-copilot::user_id",
		"dash-growth-funnel::users",
	} {
		if !eventIDs[want] {
			t.Errorf("events 列级展开缺少 %q，当前：%v", want, eventIDs)
		}
	}

	upstream, err := state.AssetLineageGraph("orders", LineageRequest{
		Direction: LineageDirectionUpstream,
		Depth:     1,
		Column:    "customer_id",
	})
	if err != nil {
		t.Fatal(err)
	}
	upstreamIDs := lineageNodeIDs(upstream)
	if !upstreamIDs["src-postgres-orders::customer_id"] || !upstreamIDs["src-postgres-orders"] {
		t.Fatalf("列级上游必须包含外部源列与源表，当前：%v", upstreamIDs)
	}

	if _, err := state.AssetLineageGraph("orders", LineageRequest{Direction: LineageDirectionBoth, Depth: 2, Column: "not_a_column"}); !errors.Is(err, ErrLineageColumnUnknown) {
		t.Fatalf("未知列必须返回 ErrLineageColumnUnknown，得到 %v", err)
	}

	// 列级入口必须与步骤 04 的完整 Schema 对齐：Schema 里的每个顶层列都能展开，
	// 没有血缘时返回 not-collected 原因，而不是 400。
	for _, asset := range state.Snapshot().Assets {
		schema, ok := state.AssetSchemaByID(asset.ID)
		if !ok {
			t.Fatalf("资产 %q 缺少 Schema", asset.ID)
		}
		for _, column := range schema.CurrentVersion.Columns {
			if _, err := state.AssetLineageGraph(asset.ID, LineageRequest{Direction: LineageDirectionBoth, Depth: 2, Column: column.Name}); err != nil {
				t.Errorf("Schema 列 %s.%s 无法展开列级血缘：%v", asset.ID, column.Name, err)
			}
		}
	}
}

func TestLineageMaskedNodeKeepsHiddenChildren(t *testing.T) {
	state := NewState()
	graph, err := state.AssetLineageGraph("payment", LineageRequest{Direction: LineageDirectionDownstream, Depth: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(graph.Nodes) <= 1 {
		t.Fatal("被遮罩下游不能退化成空图")
	}
	masked, ok := findLineageNodeInGraph(graph, "masked-7f3a")
	if !ok {
		t.Fatal("payment 下游必须包含被遮罩节点")
	}
	if masked.Visibility != LineageVisibilityMasked {
		t.Fatalf("遮罩节点可见性必须为 masked，得到 %q", masked.Visibility)
	}
	if masked.MaskReason == "" || masked.HiddenChildren <= 0 {
		t.Fatalf("遮罩节点必须带原因与隐藏下游计数：%+v", masked)
	}
	if masked.Owner != "" || masked.Namespace != "" {
		t.Fatalf("遮罩节点不能泄露 Owner 或命名空间：%+v", masked)
	}
	permissionUnsupported := 0
	for _, entry := range graph.Unsupported {
		if entry.Kind == LineageUnsupportedPermission && entry.NodeID == masked.ID {
			permissionUnsupported++
			if entry.HiddenChildren != masked.HiddenChildren {
				t.Fatalf("未展开原因的隐藏下游计数不一致：%d / %d", entry.HiddenChildren, masked.HiddenChildren)
			}
		}
	}
	if permissionUnsupported != 1 {
		t.Fatalf("遮罩节点必须给出且只给出一条 permission-masked 原因，得到 %d", permissionUnsupported)
	}
	for _, edge := range graph.Edges {
		if edge.FromNodeID == masked.ID {
			t.Fatal("被遮罩节点不得继续展开下游")
		}
	}

	analysis, err := state.AssetImpactAnalysis("payment", "")
	if err != nil {
		t.Fatal(err)
	}
	consumer, ok := findImpactConsumer(analysis, masked.ID)
	if !ok {
		t.Fatal("影响分析必须保留被遮罩的消费者")
	}
	if !consumer.Masked || consumer.Owner != "" || consumer.RequiresNotification {
		t.Fatalf("被遮罩消费者不能携带 Owner 或通知要求：%+v", consumer)
	}
	if consumer.HiddenChildren != masked.HiddenChildren {
		t.Fatalf("影响分析的隐藏下游计数不一致：%d / %d", consumer.HiddenChildren, masked.HiddenChildren)
	}
	if analysis.MaskedCount != 1 || analysis.MaskedHiddenChildren != masked.HiddenChildren {
		t.Fatalf("影响分析必须区分遮罩数量：%+v", analysis)
	}
}

func TestImpactAnalysisSortsAndDeduplicates(t *testing.T) {
	state := NewState()
	analysis, err := state.AssetImpactAnalysis("orders", "")
	if err != nil {
		t.Fatal(err)
	}
	if analysis.Level != LineageLevelTable || analysis.Column != "" {
		t.Fatalf("表级影响分析层级不正确：%+v", analysis)
	}
	seen := map[string]bool{}
	lastDistance := -1
	for _, consumer := range analysis.Consumers {
		if consumer.NodeID == "orders" {
			t.Fatal("影响分析不能把根资产算作下游消费者")
		}
		if seen[consumer.NodeID] {
			t.Fatalf("影响分析消费者重复：%q", consumer.NodeID)
		}
		seen[consumer.NodeID] = true
		if consumer.Distance < lastDistance {
			t.Fatalf("影响分析必须按距离升序：%d 出现在 %d 之后", consumer.Distance, lastDistance)
		}
		lastDistance = consumer.Distance
	}
	for _, want := range []string{"v-order-payment", "payment", "starrocks-payment", "dash-orders-daily", "rpt-order-region-tableau", "rpt-finance-settlement", "masked-7f3a"} {
		if !seen[want] {
			t.Errorf("orders 影响分析缺少消费者 %q：%v", want, seen)
		}
	}
	if analysis.ImpactedCount != len(analysis.Consumers) {
		t.Fatalf("impactedCount 与消费者数量不一致：%d / %d", analysis.ImpactedCount, len(analysis.Consumers))
	}
	if analysis.MaskedCount != 1 || analysis.VisibleCount != analysis.ImpactedCount-analysis.MaskedCount {
		t.Fatalf("可见 / 遮罩计数不一致：%+v", analysis)
	}
	if analysis.NotifiableConsumerCount != 6 {
		t.Fatalf("orders 需要通知的消费者应为 6，得到 %d", analysis.NotifiableConsumerCount)
	}
	if analysis.NotificationOwnerCount != 4 {
		t.Fatalf("orders 受影响 Owner 去重后应为 4，得到 %d", analysis.NotificationOwnerCount)
	}
	if analysis.MaxDistance != 4 {
		t.Fatalf("orders 最深影响距离应为 4，得到 %d", analysis.MaxDistance)
	}
	if len(analysis.Recommendations) == 0 {
		t.Fatal("影响分析必须给出建议")
	}
	for _, recommendation := range analysis.Recommendations {
		if recommendation.Executed {
			t.Fatalf("影响建议只能建议、不能执行：%+v", recommendation)
		}
	}
	if !strings.Contains(analysis.Note, "仅建议") || !strings.Contains(analysis.Note, "未执行") {
		t.Fatalf("影响分析必须声明仅建议、未执行：%q", analysis.Note)
	}
	assertDemoLineageEvidence(t, "impact", analysis.Evidence)

	eventsAnalysis, err := state.AssetImpactAnalysis("events", "")
	if err != nil {
		t.Fatal(err)
	}
	eventDistances := map[string]int{}
	for _, consumer := range eventsAnalysis.Consumers {
		eventDistances[consumer.NodeID] = consumer.Distance
	}
	for nodeID, want := range map[string]int{
		"dt-growth-funnel":        1,
		"dash-growth-funnel":      2,
		"model-churn-propensity":  2,
		"feature-utm-attribution": 2,
		"agent-growth-copilot":    2,
	} {
		if eventDistances[nodeID] != want {
			t.Errorf("events 影响距离 %q = %d, want %d", nodeID, eventDistances[nodeID], want)
		}
	}

	columnAnalysis, err := state.AssetImpactAnalysis("orders", "customer_id")
	if err != nil {
		t.Fatal(err)
	}
	if columnAnalysis.Level != LineageLevelColumn || columnAnalysis.Column != "customer_id" {
		t.Fatalf("列级影响分析参数不正确：%+v", columnAnalysis)
	}
	columnSeen := map[string]bool{}
	for _, consumer := range columnAnalysis.Consumers {
		columnSeen[consumer.NodeID] = true
	}
	if !columnSeen["v-order-payment"] || !columnSeen["dash-orders-daily"] {
		t.Fatalf("customer_id 影响分析缺少下游资产：%v", columnSeen)
	}
	if columnSeen["payment"] || columnSeen["starrocks-payment"] {
		t.Fatalf("customer_id 未流向 payment，影响分析不能过度扩散：%v", columnSeen)
	}
	if _, err := state.AssetImpactAnalysis("orders", "not_a_column"); !errors.Is(err, ErrLineageColumnUnknown) {
		t.Fatalf("未知列影响分析必须返回 ErrLineageColumnUnknown，得到 %v", err)
	}
}

func TestLineageTraversalHandlesCycles(t *testing.T) {
	nodes := []LineageNode{
		{ID: "a", Kind: LineageKindTable, Name: "a", AssetID: "a", Visibility: LineageVisibilityVisible, SensitiveTags: []string{}},
		{ID: "b", Kind: LineageKindTable, Name: "b", AssetID: "b", Visibility: LineageVisibilityVisible, SensitiveTags: []string{}},
	}
	edges := []LineageEdge{
		{FromNodeID: "a", ToNodeID: "b", Level: LineageLevelTable, ProducedBy: LineageProducerQuery, ProducerID: "q-ab"},
		{FromNodeID: "b", ToNodeID: "a", Level: LineageLevelTable, ProducedBy: LineageProducerQuery, ProducerID: "q-ba"},
	}
	index := newLineageIndex(nodes, edges, nil, map[string]map[string]bool{"a": {"x": true}, "b": {"y": true}})
	graph, err := index.graphFor("a", LineageRequest{Direction: LineageDirectionBoth, Depth: MaxLineageDepth})
	if err != nil {
		t.Fatal(err)
	}
	if len(graph.Nodes) != 2 || len(graph.Edges) != 2 {
		t.Fatalf("有环图必须安全终止并保留两个节点、两条边：nodes=%d edges=%d", len(graph.Nodes), len(graph.Edges))
	}
	analysis, err := index.impactFor("a", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(analysis.Consumers) != 1 || analysis.Consumers[0].NodeID != "b" {
		t.Fatalf("有环影响分析必须去重且排除根节点：%+v", analysis.Consumers)
	}
}

func TestLineageSchemaColumnWithoutEdgesFallsBackToNotCollected(t *testing.T) {
	nodes := []LineageNode{
		{ID: "a", Kind: LineageKindTable, Name: "a", AssetID: "a", Visibility: LineageVisibilityVisible, SensitiveTags: []string{}},
	}
	index := newLineageIndex(nodes, nil, nil, map[string]map[string]bool{"a": {"x": true}})
	graph, err := index.graphFor("a", LineageRequest{Direction: LineageDirectionBoth, Depth: 2, Column: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if graph.Root.NodeID != "a::x" || len(graph.Edges) != 0 {
		t.Fatalf("无血缘列应返回空边列级图：%+v", graph)
	}
	found := false
	for _, entry := range graph.Unsupported {
		if entry.Kind == LineageUnsupportedNotCollected {
			found = true
		}
	}
	if !found {
		t.Fatal("无血缘列必须给出 not-collected 原因，而不是伪装成空集合结论")
	}
}

func TestParseLineageRequestValidatesParameters(t *testing.T) {
	defaults, err := ParseLineageRequest("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if defaults.Direction != LineageDirectionBoth || defaults.Depth != DefaultLineageDepth || defaults.Column != "" {
		t.Fatalf("默认参数不正确：%+v", defaults)
	}
	trimmed, err := ParseLineageRequest(" downstream ", " 3 ", " customer_id ")
	if err != nil {
		t.Fatal(err)
	}
	if trimmed.Direction != LineageDirectionDownstream || trimmed.Depth != 3 || trimmed.Column != "customer_id" {
		t.Fatalf("参数去空格不正确：%+v", trimmed)
	}
	for _, test := range []struct {
		direction string
		depth     string
		want      string
	}{
		{"sideways", "2", "direction"},
		{"both", "5", "depth"},
		{"both", "0", "depth"},
		{"both", "abc", "depth"},
		{"both", "2.5", "depth"},
	} {
		_, err := ParseLineageRequest(test.direction, test.depth, "")
		if err == nil {
			t.Fatalf("方向 %q 深度 %q 应被拒绝", test.direction, test.depth)
		}
		if !strings.Contains(err.Error(), test.want) {
			t.Fatalf("错误原因应包含 %q，得到 %q", test.want, err.Error())
		}
	}
}

func TestLineageHandlerReturnsRecordEnvelope(t *testing.T) {
	server := httptest.NewServer(NewHandler(NewState(), ""))
	defer server.Close()

	response, err := http.Get(server.URL + "/api/v1/assets/orders/lineage?direction=downstream&depth=1&column=customer_id")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("合法血缘请求应返回 200，得到 %d", response.StatusCode)
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	var record Record[LineageGraph]
	if err := json.Unmarshal(body, &record); err != nil {
		t.Fatal(err)
	}
	if record.State != DataStateCollected || !record.HasData() || record.Value == nil {
		t.Fatalf("合法血缘请求应返回 collected：%s", body)
	}
	if record.Value.Root.Level != LineageLevelColumn || record.Value.Root.Column != "customer_id" {
		t.Fatalf("列级血缘根节点不正确：%+v", record.Value.Root)
	}
	if record.ObservedAt != nil {
		t.Fatalf("演示血缘不得声明观测时间：%v", record.ObservedAt)
	}
	assertDemoLineageEvidence(t, "lineage.record", record.Evidence)
}

func TestLineageHandlersMarkUnknownAssetNotConnected(t *testing.T) {
	server := httptest.NewServer(NewHandler(NewState(), ""))
	defer server.Close()

	for _, path := range []string{
		"/api/v1/assets/missing/lineage",
		"/api/v1/assets/missing/impact",
		"/api/v1/assets/src-postgres-orders/lineage",
	} {
		response, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != http.StatusNotFound {
			t.Fatalf("%s 未知资产应返回 404，得到 %d：%s", path, response.StatusCode, body)
		}
		var raw struct {
			State    DataState    `json:"state"`
			Value    any          `json:"value"`
			Reason   string       `json:"reason"`
			Evidence EvidenceMeta `json:"evidence"`
		}
		if err := json.Unmarshal(body, &raw); err != nil {
			t.Fatal(err)
		}
		if raw.State != DataStateNotConnected {
			t.Fatalf("%s 未知资产必须是 not-connected，得到 %q：%s", path, raw.State, body)
		}
		if raw.Value != nil {
			t.Fatalf("%s 未知资产的 value 必须为 null：%s", path, body)
		}
		if !strings.Contains(raw.Reason, "当前目录") {
			t.Fatalf("%s 的 404 原因必须说明资产不在当前目录：%q", path, raw.Reason)
		}
		assertDemoLineageEvidence(t, path+".record", raw.Evidence)
	}
}

func TestLineageHandlerRejectsInvalidParameters(t *testing.T) {
	server := httptest.NewServer(NewHandler(NewState(), ""))
	defer server.Close()

	for _, path := range []string{
		"/api/v1/assets/orders/lineage?direction=sideways",
		"/api/v1/assets/orders/lineage?depth=5",
		"/api/v1/assets/orders/lineage?depth=0",
		"/api/v1/assets/orders/lineage?depth=abc",
		"/api/v1/assets/orders/lineage?column=not_a_column",
		"/api/v1/assets/orders/impact?column=not_a_column",
	} {
		response, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s 应返回 400，得到 %d：%s", path, response.StatusCode, body)
		}
		var payload map[string]string
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(payload["error"]) == "" {
			t.Fatalf("%s 必须返回可读错误原因：%s", path, body)
		}
	}
}

func TestLineageJSONUsesCamelCaseContract(t *testing.T) {
	state := NewState()
	graph, err := state.AssetLineageGraph("orders", LineageRequest{Direction: LineageDirectionBoth, Depth: 2})
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(graph)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, decoded, "graph", "root", "nodes", "edges", "unsupported", "evidence")
	root, _ := decoded["root"].(map[string]any)
	requireJSONKeys(t, root, "graph.root", "nodeId", "assetId", "level", "direction", "depth")
	nodes, _ := decoded["nodes"].([]any)
	if len(nodes) == 0 {
		t.Fatal("血缘图必须包含节点")
	}
	firstNode, _ := nodes[0].(map[string]any)
	requireJSONKeys(t, firstNode, "graph.nodes[]",
		"id", "kind", "name", "namespace", "assetId", "owner", "visibility", "hiddenChildren",
		"external", "lastWriteTask", "lastReadQuery", "sensitiveTags", "evidence",
	)
	edges, _ := decoded["edges"].([]any)
	if len(edges) == 0 {
		t.Fatal("血缘图必须包含边")
	}
	firstEdge, _ := edges[0].(map[string]any)
	requireJSONKeys(t, firstEdge, "graph.edges[]",
		"fromNodeId", "toNodeId", "level", "fromColumns", "toColumns", "producedBy", "producerId",
		"sqlText", "evidence",
	)
	for _, key := range []string{`"fromNodeId"`, `"toNodeId"`, `"producerId"`, `"sensitiveTags"`, `"hiddenChildren"`, `"external"`} {
		if !strings.Contains(string(payload), key) {
			t.Fatalf("血缘图 JSON 缺少 %s：%s", key, payload)
		}
	}
	assertNoSnakeCaseKeys(t, decoded, "graph")

	analysis, err := state.AssetImpactAnalysis("orders", "")
	if err != nil {
		t.Fatal(err)
	}
	impactPayload, err := json.Marshal(analysis)
	if err != nil {
		t.Fatal(err)
	}
	var impactDecoded map[string]any
	if err := json.Unmarshal(impactPayload, &impactDecoded); err != nil {
		t.Fatal(err)
	}
	requireJSONKeys(t, impactDecoded, "impact",
		"assetId", "level", "consumers", "impactedCount", "visibleCount", "maskedCount",
		"notifiableConsumerCount", "notificationOwnerCount", "maskedHiddenChildren", "maxDistance", "recommendations", "note", "evidence",
	)
	consumers, _ := impactDecoded["consumers"].([]any)
	if len(consumers) == 0 {
		t.Fatal("影响分析必须包含消费者")
	}
	firstConsumer, _ := consumers[0].(map[string]any)
	requireJSONKeys(t, firstConsumer, "impact.consumers[]",
		"nodeId", "kind", "name", "namespace", "owner", "distance", "masked", "hiddenChildren",
		"external", "requiresNotification",
	)
	recommendations, _ := impactDecoded["recommendations"].([]any)
	if len(recommendations) == 0 {
		t.Fatal("影响分析必须包含建议")
	}
	firstRecommendation, _ := recommendations[0].(map[string]any)
	requireJSONKeys(t, firstRecommendation, "impact.recommendations[]", "id", "title", "detail", "requiresApproval", "executed")
	assertNoSnakeCaseKeys(t, impactDecoded, "impact")
}

func TestLineageStaysOutOfRealtimeSnapshot(t *testing.T) {
	payload, err := json.Marshal(NewState().Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, leaked := range []string{
		`"lineage"`, `"fromNodeId"`, `"toNodeId"`, `"maskReason"`, `"hiddenChildren"`,
		`"sensitiveTags"`, `"impactedCount"`, `"requiresApproval"`, `"producerId"`,
	} {
		if strings.Contains(text, leaked) {
			t.Fatalf("2 秒 SSE 快照不应携带血缘明细字段 %s：%s", leaked, text)
		}
	}
}
