package control

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 本文件实现路线图 5.1.2「列级血缘与变更影响分析」的控制面领域模型。
// 约定：
//   - 表级/列级血缘、影响分析都通过独立 GET 返回 Record[T]，不进入 2 秒一次的 SSE 快照；
//   - 演示血缘全部使用 origin=demo、source=内置演示血缘图、observedAt 为空、isEstimate=true；
//   - 权限受限节点必须保留遮罩原因与隐藏下游计数，不能退化成「无下游」；
//   - 外部系统节点必须显式标记 external，并出现在 unsupported 里说明「未接入采集」。

// ---------------------------------------------------------------------------
// 枚举
// ---------------------------------------------------------------------------

// LineageNodeKind 是路线图 5.1.2 要求的节点类型。
// 前端 web/src/lineageGraph.ts 中的标签与分组顺序按这里的枚举逐项映射。
type LineageNodeKind string

const (
	LineageKindTable            LineageNodeKind = "table"
	LineageKindView             LineageNodeKind = "view"
	LineageKindMaterializedView LineageNodeKind = "materialized-view"
	LineageKindDynamicTable     LineageNodeKind = "dynamic-table"
	LineageKindDashboard        LineageNodeKind = "dashboard"
	LineageKindModel            LineageNodeKind = "model"
	LineageKindFeature          LineageNodeKind = "feature"
	LineageKindAgent            LineageNodeKind = "agent"
	LineageKindExternalReport   LineageNodeKind = "external-report"
)

// LineageNodeKinds 按影响分析分组顺序列出全部节点类型。
func LineageNodeKinds() []LineageNodeKind {
	return []LineageNodeKind{
		LineageKindTable,
		LineageKindView,
		LineageKindMaterializedView,
		LineageKindDynamicTable,
		LineageKindDashboard,
		LineageKindModel,
		LineageKindFeature,
		LineageKindAgent,
		LineageKindExternalReport,
	}
}

// Valid 判断节点类型是否属于受支持枚举。
func (k LineageNodeKind) Valid() bool {
	for _, kind := range LineageNodeKinds() {
		if k == kind {
			return true
		}
	}
	return false
}

func lineageKindOrder(kind LineageNodeKind) int {
	for index, known := range LineageNodeKinds() {
		if known == kind {
			return index
		}
	}
	return len(LineageNodeKinds())
}

// LineageVisibility 区分可见节点与被权限遮罩的节点。
type LineageVisibility string

const (
	LineageVisibilityVisible LineageVisibility = "visible"
	LineageVisibilityMasked  LineageVisibility = "masked"
)

// Valid 判断可见性枚举。
func (v LineageVisibility) Valid() bool {
	return v == LineageVisibilityVisible || v == LineageVisibilityMasked
}

// LineageDirection 是血缘展开方向。
type LineageDirection string

const (
	LineageDirectionUpstream   LineageDirection = "upstream"
	LineageDirectionDownstream LineageDirection = "downstream"
	LineageDirectionBoth       LineageDirection = "both"
)

// LineageDirections 列出全部合法方向。
func LineageDirections() []LineageDirection {
	return []LineageDirection{LineageDirectionUpstream, LineageDirectionDownstream, LineageDirectionBoth}
}

// Valid 判断方向枚举。
func (d LineageDirection) Valid() bool {
	for _, direction := range LineageDirections() {
		if d == direction {
			return true
		}
	}
	return false
}

func (d LineageDirection) label() string {
	switch d {
	case LineageDirectionUpstream:
		return "上游"
	case LineageDirectionDownstream:
		return "下游"
	default:
		return "双向"
	}
}

// LineageLevel 区分表级与列级血缘边。
type LineageLevel string

const (
	LineageLevelTable  LineageLevel = "table"
	LineageLevelColumn LineageLevel = "column"
)

// Valid 判断层级枚举。
func (l LineageLevel) Valid() bool {
	return l == LineageLevelTable || l == LineageLevelColumn
}

func (l LineageLevel) label() string {
	if l == LineageLevelColumn {
		return "列级"
	}
	return "表级"
}

// LineageProducer 是产生血缘关系的执行证据类型。
type LineageProducer string

const (
	LineageProducerSQL       LineageProducer = "sql"
	LineageProducerPipeline  LineageProducer = "pipeline"
	LineageProducerQuery     LineageProducer = "query"
	LineageProducerProcedure LineageProducer = "procedure"
)

// LineageProducers 列出全部合法执行证据类型。
func LineageProducers() []LineageProducer {
	return []LineageProducer{LineageProducerSQL, LineageProducerPipeline, LineageProducerQuery, LineageProducerProcedure}
}

// Valid 判断执行证据类型。
func (p LineageProducer) Valid() bool {
	for _, producer := range LineageProducers() {
		if p == producer {
			return true
		}
	}
	return false
}

// LineageUnsupportedKind 说明某个节点为什么无法继续展开。
type LineageUnsupportedKind string

const (
	LineageUnsupportedDepthLimit   LineageUnsupportedKind = "depth-limit"
	LineageUnsupportedPermission   LineageUnsupportedKind = "permission-masked"
	LineageUnsupportedExternal     LineageUnsupportedKind = "external-not-connected"
	LineageUnsupportedNotCollected LineageUnsupportedKind = "not-collected"
)

// Valid 判断未展开原因枚举。
func (k LineageUnsupportedKind) Valid() bool {
	switch k {
	case LineageUnsupportedDepthLimit, LineageUnsupportedPermission, LineageUnsupportedExternal, LineageUnsupportedNotCollected:
		return true
	default:
		return false
	}
}

// ---------------------------------------------------------------------------
// 领域模型
// ---------------------------------------------------------------------------

// LineageNode 是血缘图中的一个节点。
// 列级节点的 ID 固定为 "assetId::column"，并保留所属资产的完整元数据；
// 被遮罩节点不得携带真实名称、Owner 或下游明细。
type LineageNode struct {
	ID             string            `json:"id"`
	Kind           LineageNodeKind   `json:"kind"`
	Name           string            `json:"name"`
	Namespace      string            `json:"namespace"`
	AssetID        string            `json:"assetId"`
	Column         string            `json:"column,omitempty"`
	Owner          string            `json:"owner"`
	Visibility     LineageVisibility `json:"visibility"`
	MaskReason     string            `json:"maskReason,omitempty"`
	HiddenChildren int               `json:"hiddenChildren"`
	// External 标记外部系统节点（PostgreSQL、Kafka、Power BI、Tableau 等）。
	// 外部系统只保留配置或演示元数据，不表示已接入采集。
	External       bool         `json:"external"`
	LastActivityAt *time.Time   `json:"lastActivityAt,omitempty"`
	LastWriteTask  string       `json:"lastWriteTask"`
	LastReadQuery  string       `json:"lastReadQuery"`
	SensitiveTags  []string     `json:"sensitiveTags"`
	Evidence       EvidenceMeta `json:"evidence"`
}

// LineageEdge 是表级或列级的血缘边，并携带产生关系的执行证据。
type LineageEdge struct {
	FromNodeID  string          `json:"fromNodeId"`
	ToNodeID    string          `json:"toNodeId"`
	Level       LineageLevel    `json:"level"`
	FromColumns []string        `json:"fromColumns"`
	ToColumns   []string        `json:"toColumns"`
	ProducedBy  LineageProducer `json:"producedBy"`
	ProducerID  string          `json:"producerId"`
	SQLText     string          `json:"sqlText"`
	FirstSeenAt *time.Time      `json:"firstSeenAt,omitempty"`
	LastSeenAt  *time.Time      `json:"lastSeenAt,omitempty"`
	Evidence    EvidenceMeta    `json:"evidence"`
}

// LineageRoot 描述本次展开的根节点与参数语义。
type LineageRoot struct {
	NodeID    string           `json:"nodeId"`
	AssetID   string           `json:"assetId"`
	Column    string           `json:"column,omitempty"`
	Level     LineageLevel     `json:"level"`
	Direction LineageDirection `json:"direction"`
	Depth     int              `json:"depth"`
}

// LineageUnsupported 记录无法继续展开的节点与可读原因。
type LineageUnsupported struct {
	NodeID         string                 `json:"nodeId"`
	Kind           LineageUnsupportedKind `json:"kind"`
	Reason         string                 `json:"reason"`
	HiddenChildren int                    `json:"hiddenChildren,omitempty"`
}

// LineageGraph 是 GET /api/v1/assets/{id}/lineage 的返回载荷。
type LineageGraph struct {
	Root        LineageRoot          `json:"root"`
	Nodes       []LineageNode        `json:"nodes"`
	Edges       []LineageEdge        `json:"edges"`
	Unsupported []LineageUnsupported `json:"unsupported"`
	Evidence    EvidenceMeta         `json:"evidence"`
}

// ImpactConsumer 是影响分析中的一个下游消费者。
// 被遮罩的消费者只保留类型、距离、遮罩原因与隐藏下游数量。
type ImpactConsumer struct {
	NodeID               string          `json:"nodeId"`
	Kind                 LineageNodeKind `json:"kind"`
	Name                 string          `json:"name"`
	Namespace            string          `json:"namespace"`
	Owner                string          `json:"owner"`
	Distance             int             `json:"distance"`
	Masked               bool            `json:"masked"`
	MaskReason           string          `json:"maskReason,omitempty"`
	HiddenChildren       int             `json:"hiddenChildren"`
	External             bool            `json:"external"`
	RequiresNotification bool            `json:"requiresNotification"`
}

// ImpactRecommendation 是变更影响建议；本步骤只给建议，不执行任何动作。
type ImpactRecommendation struct {
	ID               string `json:"id"`
	Title            string `json:"title"`
	Detail           string `json:"detail"`
	RequiresApproval bool   `json:"requiresApproval"`
	Executed         bool   `json:"executed"`
}

// ImpactAnalysis 是 GET /api/v1/assets/{id}/impact 的返回载荷。
type ImpactAnalysis struct {
	AssetID                 string                 `json:"assetId"`
	Column                  string                 `json:"column,omitempty"`
	Level                   LineageLevel           `json:"level"`
	Consumers               []ImpactConsumer       `json:"consumers"`
	ImpactedCount           int                    `json:"impactedCount"`
	VisibleCount            int                    `json:"visibleCount"`
	MaskedCount             int                    `json:"maskedCount"`
	NotifiableConsumerCount int                    `json:"notifiableConsumerCount"`
	NotificationOwnerCount  int                    `json:"notificationOwnerCount"`
	MaskedHiddenChildren    int                    `json:"maskedHiddenChildren"`
	MaxDistance             int                    `json:"maxDistance"`
	Recommendations         []ImpactRecommendation `json:"recommendations"`
	Note                    string                 `json:"note"`
	Evidence                EvidenceMeta           `json:"evidence"`
}

// LineageRequest 是解析后的血缘查询参数。
type LineageRequest struct {
	Direction LineageDirection
	Depth     int
	Column    string
}

const (
	// DefaultLineageDepth 是未显式传 depth 时的默认展开深度。
	DefaultLineageDepth = 2
	// MinLineageDepth / MaxLineageDepth 是 API 允许的深度范围。
	MinLineageDepth = 1
	MaxLineageDepth = 4
)

// ErrLineageAssetUnknown 表示资产不在当前演示血缘图中（handler 映射为 404）。
var ErrLineageAssetUnknown = errors.New("资产不在当前演示血缘图中")

// ErrLineageColumnUnknown 表示列不在资产 Schema 中（handler 映射为 400）。
var ErrLineageColumnUnknown = errors.New("列不存在列级血缘节点")

// ParseLineageRequest 解析并校验 direction / depth / column。
// 非法参数必须返回可读原因，不能静默纠正。
func ParseLineageRequest(directionRaw, depthRaw, columnRaw string) (LineageRequest, error) {
	request := LineageRequest{
		Direction: LineageDirectionBoth,
		Depth:     DefaultLineageDepth,
		Column:    strings.TrimSpace(columnRaw),
	}
	if raw := strings.TrimSpace(directionRaw); raw != "" {
		direction := LineageDirection(raw)
		if !direction.Valid() {
			return LineageRequest{}, fmt.Errorf("direction 必须是 upstream、downstream 或 both，收到 %q", raw)
		}
		request.Direction = direction
	}
	if raw := strings.TrimSpace(depthRaw); raw != "" {
		depth, err := strconv.Atoi(raw)
		if err != nil || depth < MinLineageDepth || depth > MaxLineageDepth {
			return LineageRequest{}, fmt.Errorf("depth 必须是 %d 到 %d 之间的整数，收到 %q", MinLineageDepth, MaxLineageDepth, raw)
		}
		request.Depth = depth
	}
	return request, nil
}

// ---------------------------------------------------------------------------
// 内部索引与遍历
// ---------------------------------------------------------------------------

type lineageStep struct {
	NodeID   string
	Distance int
}

type lineageTraversal struct {
	nodes       map[string]LineageNode
	edges       map[string]LineageEdge
	unsupported map[string]LineageUnsupported
}

func newLineageTraversal() lineageTraversal {
	return lineageTraversal{
		nodes:       map[string]LineageNode{},
		edges:       map[string]LineageEdge{},
		unsupported: map[string]LineageUnsupported{},
	}
}

func (t *lineageTraversal) addNode(node LineageNode) {
	if node.ID == "" {
		return
	}
	if existing, ok := t.nodes[node.ID]; ok {
		existing.SensitiveTags = mergeLineageTags(existing.SensitiveTags, node.SensitiveTags)
		t.nodes[node.ID] = existing
		return
	}
	t.nodes[node.ID] = cloneLineageNode(node)
}

func (t *lineageTraversal) addEdge(edge LineageEdge) {
	if edge.FromNodeID == "" || edge.ToNodeID == "" {
		return
	}
	t.edges[lineageEdgeKey(edge)] = cloneLineageEdge(edge)
}

func (t *lineageTraversal) addUnsupported(entry LineageUnsupported) {
	if entry.NodeID == "" || !entry.Kind.Valid() {
		return
	}
	t.unsupported[string(entry.Kind)+"|"+entry.NodeID] = entry
}

func mergeLineageTraversals(traversals ...lineageTraversal) lineageTraversal {
	merged := newLineageTraversal()
	for _, traversal := range traversals {
		for id, node := range traversal.nodes {
			merged.nodes[id] = node
		}
		for key, edge := range traversal.edges {
			merged.edges[key] = edge
		}
		for key, entry := range traversal.unsupported {
			merged.unsupported[key] = entry
		}
	}
	return merged
}

type lineageIndex struct {
	nodes           map[string]LineageNode
	tableEdges      []LineageEdge
	columnEdges     []LineageEdge
	tableOut        map[string][]int
	tableIn         map[string][]int
	columnOut       map[string][]int
	columnIn        map[string][]int
	tableEdgeByPair map[string][]int
	schemaColumns   map[string]map[string]bool
}

func newLineageIndex(nodes []LineageNode, tableEdges, columnEdges []LineageEdge, schemaColumns map[string]map[string]bool) *lineageIndex {
	index := &lineageIndex{
		nodes:           map[string]LineageNode{},
		tableEdges:      make([]LineageEdge, 0, len(tableEdges)),
		columnEdges:     make([]LineageEdge, 0, len(columnEdges)),
		tableOut:        map[string][]int{},
		tableIn:         map[string][]int{},
		columnOut:       map[string][]int{},
		columnIn:        map[string][]int{},
		tableEdgeByPair: map[string][]int{},
		schemaColumns:   schemaColumns,
	}
	for _, node := range nodes {
		if node.ID == "" {
			continue
		}
		if existing, ok := index.nodes[node.ID]; ok {
			existing.SensitiveTags = mergeLineageTags(existing.SensitiveTags, node.SensitiveTags)
			index.nodes[node.ID] = existing
			continue
		}
		node.SensitiveTags = sortLineageTags(node.SensitiveTags)
		index.nodes[node.ID] = node
	}
	tableSeen := map[string]int{}
	for _, edge := range tableEdges {
		key := lineageEdgeKey(edge)
		if existing, ok := tableSeen[key]; ok {
			index.tableEdges[existing] = mergeLineageEdge(index.tableEdges[existing], edge)
			continue
		}
		tableSeen[key] = len(index.tableEdges)
		index.tableEdges = append(index.tableEdges, cloneLineageEdge(edge))
	}
	columnSeen := map[string]int{}
	for _, edge := range columnEdges {
		key := lineageEdgeKey(edge)
		if existing, ok := columnSeen[key]; ok {
			index.columnEdges[existing] = mergeLineageEdge(index.columnEdges[existing], edge)
			continue
		}
		columnSeen[key] = len(index.columnEdges)
		index.columnEdges = append(index.columnEdges, cloneLineageEdge(edge))
	}
	for position, edge := range index.tableEdges {
		index.tableOut[edge.FromNodeID] = append(index.tableOut[edge.FromNodeID], position)
		index.tableIn[edge.ToNodeID] = append(index.tableIn[edge.ToNodeID], position)
		pair := edge.FromNodeID + "->" + edge.ToNodeID
		index.tableEdgeByPair[pair] = append(index.tableEdgeByPair[pair], position)
	}
	for position, edge := range index.columnEdges {
		index.columnOut[edge.FromNodeID] = append(index.columnOut[edge.FromNodeID], position)
		index.columnIn[edge.ToNodeID] = append(index.columnIn[edge.ToNodeID], position)
	}
	return index
}

func (index *lineageIndex) isLocalAsset(assetID string) bool {
	_, ok := index.schemaColumns[assetID]
	return ok
}

func lineageEdgeKey(edge LineageEdge) string {
	return strings.Join([]string{
		edge.FromNodeID,
		edge.ToNodeID,
		string(edge.Level),
		string(edge.ProducedBy),
		edge.ProducerID,
		strings.Join(edge.FromColumns, ","),
		strings.Join(edge.ToColumns, ","),
	}, "|")
}

func mergeLineageEdge(existing, incoming LineageEdge) LineageEdge {
	out := existing
	out.FirstSeenAt = earliestLineageTime(existing.FirstSeenAt, incoming.FirstSeenAt)
	out.LastSeenAt = latestLineageTime(existing.LastSeenAt, incoming.LastSeenAt)
	return out
}

func earliestLineageTime(current, candidate *time.Time) *time.Time {
	if current == nil {
		return cloneLineageTime(candidate)
	}
	if candidate == nil {
		return cloneLineageTime(current)
	}
	if candidate.Before(*current) {
		return cloneLineageTime(candidate)
	}
	return cloneLineageTime(current)
}

func latestLineageTime(current, candidate *time.Time) *time.Time {
	if current == nil {
		return cloneLineageTime(candidate)
	}
	if candidate == nil {
		return cloneLineageTime(current)
	}
	if candidate.After(*current) {
		return cloneLineageTime(candidate)
	}
	return cloneLineageTime(current)
}

func cloneLineageTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func cloneLineageNode(in LineageNode) LineageNode {
	out := in
	out.LastActivityAt = cloneLineageTime(in.LastActivityAt)
	out.SensitiveTags = append([]string{}, in.SensitiveTags...)
	return out
}

func cloneLineageEdge(in LineageEdge) LineageEdge {
	out := in
	out.FromColumns = append([]string{}, in.FromColumns...)
	out.ToColumns = append([]string{}, in.ToColumns...)
	out.FirstSeenAt = cloneLineageTime(in.FirstSeenAt)
	out.LastSeenAt = cloneLineageTime(in.LastSeenAt)
	return out
}

func lineageBaseNodeID(nodeID string) string {
	if position := strings.Index(nodeID, "::"); position > 0 {
		return nodeID[:position]
	}
	return nodeID
}

// ---------------------------------------------------------------------------
// 图构建
// ---------------------------------------------------------------------------

// AssetLineageGraph 按方向、深度与可选列返回血缘图。
func (s *State) AssetLineageGraph(assetID string, request LineageRequest) (LineageGraph, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.lineage == nil {
		return LineageGraph{}, ErrLineageAssetUnknown
	}
	return s.lineage.graphFor(assetID, request)
}

func (index *lineageIndex) graphFor(assetID string, request LineageRequest) (LineageGraph, error) {
	assetID = strings.TrimSpace(assetID)
	if !index.isLocalAsset(assetID) {
		return LineageGraph{}, ErrLineageAssetUnknown
	}
	base, ok := index.nodes[assetID]
	if !ok {
		return LineageGraph{}, ErrLineageAssetUnknown
	}
	if request.Column == "" {
		return index.buildTableGraph(base, request), nil
	}
	columnID := assetID + "::" + request.Column
	rootNode, ok := index.nodes[columnID]
	extra := map[string]LineageNode(nil)
	if !ok {
		if !index.schemaColumns[assetID][request.Column] {
			return LineageGraph{}, fmt.Errorf("资产 %q 的列 %q %w", assetID, request.Column, ErrLineageColumnUnknown)
		}
		synthetic := lineageColumnNode(base, request.Column)
		rootNode = synthetic
		extra = map[string]LineageNode{synthetic.ID: synthetic}
	}
	return index.buildColumnGraph(rootNode, request, extra), nil
}

func (index *lineageIndex) buildTableGraph(root LineageNode, request LineageRequest) LineageGraph {
	traversals := make([]lineageTraversal, 0, 2)
	if request.Direction == LineageDirectionDownstream || request.Direction == LineageDirectionBoth {
		traversals = append(traversals, index.traverseTable(root.ID, LineageDirectionDownstream, request.Depth))
	}
	if request.Direction == LineageDirectionUpstream || request.Direction == LineageDirectionBoth {
		traversals = append(traversals, index.traverseTable(root.ID, LineageDirectionUpstream, request.Depth))
	}
	merged := mergeLineageTraversals(traversals...)
	merged.addNode(root)
	return LineageGraph{
		Root: LineageRoot{
			NodeID:    root.ID,
			AssetID:   root.AssetID,
			Level:     LineageLevelTable,
			Direction: request.Direction,
			Depth:     request.Depth,
		},
		Nodes:       sortedLineageNodes(merged.nodes),
		Edges:       sortedLineageEdges(merged.edges),
		Unsupported: sortedLineageUnsupported(merged.unsupported),
		Evidence:    demoLineageEvidence(fmt.Sprintf("资产血缘图 · 表级 · %s · 深度 %d", request.Direction.label(), request.Depth)),
	}
}

func (index *lineageIndex) buildColumnGraph(root LineageNode, request LineageRequest, extra map[string]LineageNode) LineageGraph {
	traversals := make([]lineageTraversal, 0, 2)
	if request.Direction == LineageDirectionDownstream || request.Direction == LineageDirectionBoth {
		traversals = append(traversals, index.traverseColumn(root.ID, LineageDirectionDownstream, request.Depth, extra))
	}
	if request.Direction == LineageDirectionUpstream || request.Direction == LineageDirectionBoth {
		traversals = append(traversals, index.traverseColumn(root.ID, LineageDirectionUpstream, request.Depth, extra))
	}
	merged := mergeLineageTraversals(traversals...)
	merged.addNode(root)
	baseID := lineageBaseNodeID(root.ID)
	if base, ok := index.nodes[baseID]; ok {
		merged.addNode(base)
	}
	if len(merged.edges) == 0 {
		merged.addUnsupported(LineageUnsupported{
			NodeID: root.ID,
			Kind:   LineageUnsupportedNotCollected,
			Reason: "该列当前没有已采集的上下游血缘关系",
		})
	}
	return LineageGraph{
		Root: LineageRoot{
			NodeID:    root.ID,
			AssetID:   baseID,
			Column:    root.Column,
			Level:     LineageLevelColumn,
			Direction: request.Direction,
			Depth:     request.Depth,
		},
		Nodes:       sortedLineageNodes(merged.nodes),
		Edges:       sortedLineageEdges(merged.edges),
		Unsupported: sortedLineageUnsupported(merged.unsupported),
		Evidence:    demoLineageEvidence(fmt.Sprintf("资产血缘图 · 列级 %s · %s · 深度 %d", root.Name, request.Direction.label(), request.Depth)),
	}
}

func (index *lineageIndex) traverseTable(rootID string, direction LineageDirection, depth int) lineageTraversal {
	traversal := newLineageTraversal()
	visited := map[string]int{rootID: 0}
	queue := []lineageStep{{NodeID: rootID, Distance: 0}}
	for len(queue) > 0 {
		step := queue[0]
		queue = queue[1:]
		node, ok := index.nodes[step.NodeID]
		if !ok {
			continue
		}
		traversal.addNode(node)
		if node.Visibility == LineageVisibilityMasked {
			traversal.addUnsupported(LineageUnsupported{
				NodeID:         node.ID,
				Kind:           LineageUnsupportedPermission,
				Reason:         node.MaskReason,
				HiddenChildren: node.HiddenChildren,
			})
			continue
		}
		if node.External {
			traversal.addUnsupported(LineageUnsupported{
				NodeID: node.ID,
				Kind:   LineageUnsupportedExternal,
				Reason: "外部系统 · 未接入采集（仅保留配置或演示元数据）",
			})
			continue
		}
		edgeIndexes := index.tableOut[step.NodeID]
		if direction == LineageDirectionUpstream {
			edgeIndexes = index.tableIn[step.NodeID]
		}
		hasFurther := false
		for _, edgeIndex := range edgeIndexes {
			edge := index.tableEdges[edgeIndex]
			farID := edge.ToNodeID
			if direction == LineageDirectionUpstream {
				farID = edge.FromNodeID
			}
			farNode, exists := index.nodes[farID]
			if !exists {
				continue
			}
			if seenDistance, seen := visited[farID]; seen && seenDistance <= step.Distance+1 {
				continue
			}
			hasFurther = true
			if step.Distance >= depth {
				continue
			}
			traversal.addEdge(edge)
			traversal.addNode(farNode)
			visited[farID] = step.Distance + 1
			queue = append(queue, lineageStep{NodeID: farID, Distance: step.Distance + 1})
		}
		if step.Distance >= depth && hasFurther {
			traversal.addUnsupported(LineageUnsupported{
				NodeID: step.NodeID,
				Kind:   LineageUnsupportedDepthLimit,
				Reason: fmt.Sprintf("已达到深度上限 %d 跳，仍有未展开的血缘关系", depth),
			})
		}
	}
	return traversal
}

func (index *lineageIndex) traverseColumn(rootID string, direction LineageDirection, depth int, extra map[string]LineageNode) lineageTraversal {
	lookup := func(id string) (LineageNode, bool) {
		if node, ok := extra[id]; ok {
			return node, true
		}
		node, ok := index.nodes[id]
		return node, ok
	}
	traversal := newLineageTraversal()
	visited := map[string]int{rootID: 0}
	queue := []lineageStep{{NodeID: rootID, Distance: 0}}
	for len(queue) > 0 {
		step := queue[0]
		queue = queue[1:]
		node, ok := lookup(step.NodeID)
		if !ok {
			continue
		}
		traversal.addNode(node)
		baseID := lineageBaseNodeID(step.NodeID)
		if base, ok := index.nodes[baseID]; ok {
			traversal.addNode(base)
		}
		if node.Visibility == LineageVisibilityMasked {
			traversal.addUnsupported(LineageUnsupported{
				NodeID:         node.ID,
				Kind:           LineageUnsupportedPermission,
				Reason:         node.MaskReason,
				HiddenChildren: node.HiddenChildren,
			})
			continue
		}
		if node.External {
			traversal.addUnsupported(LineageUnsupported{
				NodeID: node.ID,
				Kind:   LineageUnsupportedExternal,
				Reason: "外部系统 · 未接入采集（仅保留配置或演示元数据）",
			})
			continue
		}
		edgeIndexes := index.columnOut[step.NodeID]
		if direction == LineageDirectionUpstream {
			edgeIndexes = index.columnIn[step.NodeID]
		}
		hasFurther := false
		for _, edgeIndex := range edgeIndexes {
			edge := index.columnEdges[edgeIndex]
			farID := edge.ToNodeID
			if direction == LineageDirectionUpstream {
				farID = edge.FromNodeID
			}
			farNode, exists := lookup(farID)
			if !exists {
				continue
			}
			if seenDistance, seen := visited[farID]; seen && seenDistance <= step.Distance+1 {
				continue
			}
			hasFurther = true
			if step.Distance >= depth {
				continue
			}
			traversal.addEdge(edge)
			traversal.addNode(farNode)
			farBaseID := lineageBaseNodeID(farID)
			if farBase, ok := index.nodes[farBaseID]; ok {
				traversal.addNode(farBase)
			}
			// 列级展开同时保留表级关系，便于在图上看到列所属表与表间跳转。
			pair := lineageBaseNodeID(edge.FromNodeID) + "->" + lineageBaseNodeID(edge.ToNodeID)
			for _, tableEdgeIndex := range index.tableEdgeByPair[pair] {
				traversal.addEdge(index.tableEdges[tableEdgeIndex])
			}
			visited[farID] = step.Distance + 1
			queue = append(queue, lineageStep{NodeID: farID, Distance: step.Distance + 1})
		}
		if step.Distance >= depth && hasFurther {
			traversal.addUnsupported(LineageUnsupported{
				NodeID: step.NodeID,
				Kind:   LineageUnsupportedDepthLimit,
				Reason: fmt.Sprintf("已达到深度上限 %d 跳，仍有未展开的列级血缘关系", depth),
			})
		}
	}
	return traversal
}

// ---------------------------------------------------------------------------
// 影响分析
// ---------------------------------------------------------------------------

// AssetImpactAnalysis 返回给定资产或列的全部下游消费者与变更建议。
func (s *State) AssetImpactAnalysis(assetID, column string) (ImpactAnalysis, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.lineage == nil {
		return ImpactAnalysis{}, ErrLineageAssetUnknown
	}
	return s.lineage.impactFor(assetID, column)
}

func (index *lineageIndex) impactFor(assetID, column string) (ImpactAnalysis, error) {
	assetID = strings.TrimSpace(assetID)
	column = strings.TrimSpace(column)
	if !index.isLocalAsset(assetID) {
		return ImpactAnalysis{}, ErrLineageAssetUnknown
	}
	base, ok := index.nodes[assetID]
	if !ok {
		return ImpactAnalysis{}, ErrLineageAssetUnknown
	}
	level := LineageLevelTable
	rootID := assetID
	extra := map[string]LineageNode(nil)
	if column != "" {
		level = LineageLevelColumn
		rootID = assetID + "::" + column
		if _, ok := index.nodes[rootID]; !ok {
			if !index.schemaColumns[assetID][column] {
				return ImpactAnalysis{}, fmt.Errorf("资产 %q 的列 %q %w", assetID, column, ErrLineageColumnUnknown)
			}
			extra = map[string]LineageNode{rootID: lineageColumnNode(base, column)}
		}
	}
	lookup := func(id string) (LineageNode, bool) {
		if node, ok := extra[id]; ok {
			return node, true
		}
		node, ok := index.nodes[id]
		return node, ok
	}
	consumersByID := map[string]ImpactConsumer{}
	visited := map[string]int{rootID: 0}
	queue := []lineageStep{{NodeID: rootID, Distance: 0}}
	for len(queue) > 0 {
		step := queue[0]
		queue = queue[1:]
		node, ok := lookup(step.NodeID)
		if !ok {
			continue
		}
		if level == LineageLevelTable {
			if step.NodeID != rootID {
				consumersByID[step.NodeID] = chooseImpactConsumer(consumersByID[step.NodeID], impactConsumerFromNode(node, step.Distance))
			}
		} else if step.NodeID != rootID {
			consumerID := lineageBaseNodeID(step.NodeID)
			if consumerID != assetID {
				if consumerNode, ok := index.nodes[consumerID]; ok {
					consumersByID[consumerID] = chooseImpactConsumer(consumersByID[consumerID], impactConsumerFromNode(consumerNode, step.Distance))
				}
			}
		}
		if node.Visibility == LineageVisibilityMasked || node.External {
			continue
		}
		if level == LineageLevelTable {
			for _, edgeIndex := range index.tableOut[step.NodeID] {
				edge := index.tableEdges[edgeIndex]
				if _, seen := visited[edge.ToNodeID]; seen {
					continue
				}
				visited[edge.ToNodeID] = step.Distance + 1
				queue = append(queue, lineageStep{NodeID: edge.ToNodeID, Distance: step.Distance + 1})
			}
		} else {
			for _, edgeIndex := range index.columnOut[step.NodeID] {
				edge := index.columnEdges[edgeIndex]
				if _, seen := visited[edge.ToNodeID]; seen {
					continue
				}
				visited[edge.ToNodeID] = step.Distance + 1
				queue = append(queue, lineageStep{NodeID: edge.ToNodeID, Distance: step.Distance + 1})
			}
		}
	}
	consumers := make([]ImpactConsumer, 0, len(consumersByID))
	for _, consumer := range consumersByID {
		consumers = append(consumers, consumer)
	}
	sort.Slice(consumers, func(i, j int) bool {
		if consumers[i].Distance != consumers[j].Distance {
			return consumers[i].Distance < consumers[j].Distance
		}
		if left, right := lineageKindOrder(consumers[i].Kind), lineageKindOrder(consumers[j].Kind); left != right {
			return left < right
		}
		if consumers[i].Name != consumers[j].Name {
			return consumers[i].Name < consumers[j].Name
		}
		return consumers[i].NodeID < consumers[j].NodeID
	})

	visibleCount := 0
	maskedCount := 0
	maskedHiddenChildren := 0
	maxDistance := 0
	notifiableConsumers := 0
	notificationOwners := map[string]bool{}
	for _, consumer := range consumers {
		if consumer.Distance > maxDistance {
			maxDistance = consumer.Distance
		}
		if consumer.Masked {
			maskedCount++
			maskedHiddenChildren += consumer.HiddenChildren
			continue
		}
		visibleCount++
		if strings.TrimSpace(consumer.Owner) != "" {
			notifiableConsumers++
			notificationOwners[consumer.Owner] = true
		}
	}
	note := "仅建议，未执行任何动作；影响范围基于内置演示血缘图。"
	return ImpactAnalysis{
		AssetID:                 assetID,
		Column:                  column,
		Level:                   level,
		Consumers:               consumers,
		ImpactedCount:           len(consumers),
		VisibleCount:            visibleCount,
		MaskedCount:             maskedCount,
		NotifiableConsumerCount: notifiableConsumers,
		NotificationOwnerCount:  len(notificationOwners),
		MaskedHiddenChildren:    maskedHiddenChildren,
		MaxDistance:             maxDistance,
		Recommendations:         buildImpactRecommendations(consumers, notifiableConsumers),
		Note:                    note,
		Evidence:                demoLineageEvidence(fmt.Sprintf("影响分析 · %s · %s", lineageImpactSubject(base, column), level.label())),
	}, nil
}

func lineageImpactSubject(base LineageNode, column string) string {
	if column == "" {
		return base.Name
	}
	return base.Name + "." + column
}

func impactConsumerFromNode(node LineageNode, distance int) ImpactConsumer {
	if node.Visibility == LineageVisibilityMasked {
		return ImpactConsumer{
			NodeID:         node.ID,
			Kind:           node.Kind,
			Name:           "权限受限节点",
			Namespace:      "",
			Owner:          "",
			Distance:       distance,
			Masked:         true,
			MaskReason:     node.MaskReason,
			HiddenChildren: node.HiddenChildren,
			External:       node.External,
		}
	}
	return ImpactConsumer{
		NodeID:               node.ID,
		Kind:                 node.Kind,
		Name:                 node.Name,
		Namespace:            node.Namespace,
		Owner:                node.Owner,
		Distance:             distance,
		Masked:               false,
		HiddenChildren:       0,
		External:             node.External,
		RequiresNotification: strings.TrimSpace(node.Owner) != "",
	}
}

func chooseImpactConsumer(current, candidate ImpactConsumer) ImpactConsumer {
	if current.NodeID == "" {
		return candidate
	}
	if candidate.Distance < current.Distance {
		return candidate
	}
	return current
}

func buildImpactRecommendations(consumers []ImpactConsumer, notifiable int) []ImpactRecommendation {
	recommendations := make([]ImpactRecommendation, 0, 4)
	hasConsumers := len(consumers) > 0
	hasMasked := false
	hasExternalReport := false
	for _, consumer := range consumers {
		if consumer.Masked {
			hasMasked = true
		}
		if consumer.Kind == LineageKindExternalReport {
			hasExternalReport = true
		}
	}
	if hasConsumers {
		recommendations = append(recommendations,
			ImpactRecommendation{
				ID:               "impact-notify-owners",
				Title:            "通知受影响的消费者 Owner",
				Detail:           fmt.Sprintf("%d 个消费者需要确认字段变更影响；通知应在变更审批通过后发出。", notifiable),
				RequiresApproval: true,
				Executed:         false,
			},
			ImpactRecommendation{
				ID:               "impact-contract-approval",
				Title:            "提交数据契约变更审批",
				Detail:           fmt.Sprintf("影响 %d 个下游资产；审批完成前不应执行字段删除、改名或类型收窄。", len(consumers)),
				RequiresApproval: true,
				Executed:         false,
			},
		)
	}
	if hasMasked {
		recommendations = append(recommendations, ImpactRecommendation{
			ID:               "impact-access-approval",
			Title:            "为权限受限下游单独申请访问审批",
			Detail:           "存在被遮罩的下游节点；未取得授权前无法完成完整影响评估，隐藏下游不会自动展开。",
			RequiresApproval: true,
			Executed:         false,
		})
	}
	if hasExternalReport {
		recommendations = append(recommendations, ImpactRecommendation{
			ID:               "impact-external-refresh",
			Title:            "与外部报表所有者确认刷新与字段映射",
			Detail:           "Power BI、Tableau 等外部系统未接入采集；需要人工确认数据集刷新计划和字段映射。",
			RequiresApproval: false,
			Executed:         false,
		})
	}
	if !hasConsumers {
		recommendations = append(recommendations, ImpactRecommendation{
			ID:               "impact-confirm-coverage",
			Title:            "先确认血缘采集覆盖范围",
			Detail:           "当前没有采集到下游消费者；这不等于确认没有下游，建议先核对血缘采集覆盖。",
			RequiresApproval: false,
			Executed:         false,
		})
	}
	return recommendations
}

// ---------------------------------------------------------------------------
// 排序与克隆
// ---------------------------------------------------------------------------

func sortedLineageNodes(nodes map[string]LineageNode) []LineageNode {
	out := make([]LineageNode, 0, len(nodes))
	for _, node := range nodes {
		out = append(out, cloneLineageNode(node))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Column == "" && out[j].Column != "" {
			return true
		}
		if out[i].Column != "" && out[j].Column == "" {
			return false
		}
		if left, right := lineageKindOrder(out[i].Kind), lineageKindOrder(out[j].Kind); left != right {
			return left < right
		}
		if out[i].Visibility != out[j].Visibility {
			return out[i].Visibility == LineageVisibilityVisible
		}
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func sortedLineageEdges(edges map[string]LineageEdge) []LineageEdge {
	out := make([]LineageEdge, 0, len(edges))
	for _, edge := range edges {
		out = append(out, cloneLineageEdge(edge))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Level != out[j].Level {
			return out[i].Level == LineageLevelTable
		}
		if out[i].FromNodeID != out[j].FromNodeID {
			return out[i].FromNodeID < out[j].FromNodeID
		}
		if out[i].ToNodeID != out[j].ToNodeID {
			return out[i].ToNodeID < out[j].ToNodeID
		}
		if out[i].ProducerID != out[j].ProducerID {
			return out[i].ProducerID < out[j].ProducerID
		}
		return string(out[i].ProducedBy) < string(out[j].ProducedBy)
	})
	return out
}

func sortedLineageUnsupported(entries map[string]LineageUnsupported) []LineageUnsupported {
	out := make([]LineageUnsupported, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].NodeID < out[j].NodeID
	})
	return out
}

// ---------------------------------------------------------------------------
// 演示血缘图
// ---------------------------------------------------------------------------

// 演示敏感标签只消费步骤 03 已有的治理标签词汇，不重复实现敏感分类扫描。
var demoSensitiveTagOrder = []string{
	"PII-中敏",
	"PII-低敏",
	"核心资产",
	"财务口径已复核",
	"SLA-P0",
	"待认证",
	"埋点版本待复核",
	"外部目录",
	"待复核",
	"已弃用",
	"替代资产待迁移",
}

func sortLineageTags(tags []string) []string {
	unique := map[string]bool{}
	for _, tag := range tags {
		trimmed := strings.TrimSpace(tag)
		if trimmed != "" {
			unique[trimmed] = true
		}
	}
	out := make([]string, 0, len(unique))
	for tag := range unique {
		out = append(out, tag)
	}
	sort.Slice(out, func(i, j int) bool {
		left, right := lineageTagOrder(out[i]), lineageTagOrder(out[j])
		if left != right {
			return left < right
		}
		return out[i] < out[j]
	})
	return out
}

func lineageTagOrder(tag string) int {
	for index, known := range demoSensitiveTagOrder {
		if known == tag {
			return index
		}
	}
	return len(demoSensitiveTagOrder)
}

func mergeLineageTags(existing, incoming []string) []string {
	return sortLineageTags(append(append([]string{}, existing...), incoming...))
}

func propagateLineageTags(nodes map[string]LineageNode, edges []LineageEdge) {
	for iteration := 0; iteration <= len(nodes); iteration++ {
		changed := false
		for _, edge := range edges {
			from, okFrom := nodes[edge.FromNodeID]
			to, okTo := nodes[edge.ToNodeID]
			if !okFrom || !okTo {
				continue
			}
			if from.Visibility == LineageVisibilityMasked || to.Visibility == LineageVisibilityMasked {
				continue
			}
			merged := mergeLineageTags(to.SensitiveTags, from.SensitiveTags)
			if len(merged) != len(to.SensitiveTags) {
				to.SensitiveTags = merged
				nodes[edge.ToNodeID] = to
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	for id, node := range nodes {
		node.SensitiveTags = sortLineageTags(node.SensitiveTags)
		nodes[id] = node
	}
}

func demoLineageEvidence(window string) EvidenceMeta {
	return DemoEvidence(
		"内置演示血缘图",
		window,
		WithRetention("仅在演示环境有效"),
	)
}

func demoLineageNodeEvidence(name string, external bool) EvidenceMeta {
	window := "节点元数据 · " + name
	if external {
		window += " · 外部系统 · 未接入采集"
	}
	return demoLineageEvidence(window)
}

func lineageKindForTableType(tableType AssetTableType) LineageNodeKind {
	switch tableType {
	case TableTypeView:
		return LineageKindView
	case TableTypeMaterialized:
		return LineageKindMaterializedView
	case TableTypeDynamic:
		return LineageKindDynamicTable
	default:
		return LineageKindTable
	}
}

func lineageColumnNode(base LineageNode, column string) LineageNode {
	node := cloneLineageNode(base)
	node.ID = base.ID + "::" + column
	node.Column = column
	node.Name = strings.TrimSpace(base.Name + "." + column)
	node.Evidence = demoLineageEvidence("列级节点元数据 · " + node.Name)
	return node
}

type lineageHop struct {
	From       string
	To         string
	ProducedBy LineageProducer
	ProducerID string
	SQL        string
	FirstSeen  time.Duration
	LastSeen   time.Duration
	Columns    [][2]string
	Redacted   bool
}

func demoLineage(assets []Asset, profiles map[string]AssetProfile, schemas map[string]AssetSchema, now time.Time) *lineageIndex {
	nodes := map[string]LineageNode{}
	schemaColumns := map[string]map[string]bool{}
	for _, asset := range assets {
		// 列名以步骤 04 的完整 Schema 为准；缺失时回退到资产模型的顶层字段。
		columns := map[string]bool{}
		if schema, ok := schemas[asset.ID]; ok {
			for _, column := range schema.CurrentVersion.Columns {
				columns[column.Name] = true
			}
		}
		if len(columns) == 0 {
			for _, field := range asset.SchemaFields {
				columns[field.Name] = true
			}
		}
		schemaColumns[asset.ID] = columns
		kind := LineageKindTable
		tags := []string{}
		if profile, ok := profiles[asset.ID]; ok {
			kind = lineageKindForTableType(profile.TableType)
			tags = append(tags, profile.DataProduct.GovernanceTags...)
		}
		lastWriteTask := map[string]string{
			"orders":    "pl-orders · 交易订单实时入湖",
			"events":    "pl-events · 用户行为流式同步",
			"inventory": "pl-inventory · 库存变更镜像",
			"payment":   "q-payment-materialize · 支付宽表物化",
			"customer":  "proc-customer-360-refresh · 客户 360 日快照",
		}[asset.ID]
		lastReadQuery := map[string]string{
			"orders":    "q-orders-daily",
			"events":    "q-growth-funnel",
			"inventory": "q-inventory-availability",
			"payment":   "q-finance-settlement-report",
			"customer":  "q-customer-360-lookback",
		}[asset.ID]
		nodes[asset.ID] = LineageNode{
			ID:             asset.ID,
			Kind:           kind,
			Name:           asset.Name,
			Namespace:      asset.Namespace,
			AssetID:        asset.ID,
			Owner:          asset.Owner,
			Visibility:     LineageVisibilityVisible,
			External:       false,
			LastActivityAt: asset.SnapshotCommittedAt,
			LastWriteTask:  lastWriteTask,
			LastReadQuery:  lastReadQuery,
			SensitiveTags:  tags,
			Evidence:       demoLineageNodeEvidence(asset.Name, false),
		}
	}

	derived := []LineageNode{
		{
			ID: "src-postgres-orders", Kind: LineageKindTable, Name: "trade.public.orders",
			Namespace: "PostgreSQL · 交易库", Owner: "交易平台组", Visibility: LineageVisibilityVisible,
			External: true, LastWriteTask: "", LastReadQuery: "",
			Evidence: demoLineageNodeEvidence("trade.public.orders", true),
		},
		{
			ID: "src-kafka-events", Kind: LineageKindTable, Name: "kafka.events_raw",
			Namespace: "Kafka · 用户增长", Owner: "增长平台组", Visibility: LineageVisibilityVisible,
			External: true, LastWriteTask: "", LastReadQuery: "",
			Evidence: demoLineageNodeEvidence("kafka.events_raw", true),
		},
		{
			ID: "src-mysql-inventory", Kind: LineageKindTable, Name: "wms.inventory_snapshot",
			Namespace: "MySQL · 供应链", Owner: "供应链数据服务组", Visibility: LineageVisibilityVisible,
			External: true, LastWriteTask: "", LastReadQuery: "",
			Evidence: demoLineageNodeEvidence("wms.inventory_snapshot", true),
		},
		{
			ID: "v-order-payment", Kind: LineageKindView, Name: "v_order_payment_daily",
			Namespace: "lakeview.dws", Owner: "财务数据域", Visibility: LineageVisibilityVisible,
			LastActivityAt: demoTime(now, -25*time.Minute), LastWriteTask: "sql-v-order-payment",
			LastReadQuery: "q-payment-materialize", SensitiveTags: []string{"财务口径已复核"},
			Evidence: demoLineageNodeEvidence("v_order_payment_daily", false),
		},
		{
			ID: "starrocks-payment", Kind: LineageKindTable, Name: "finance.payment_wide_olap",
			Namespace: "StarRocks · 实时分析", Owner: "财务数据平台", Visibility: LineageVisibilityVisible,
			LastActivityAt: demoTime(now, -7*time.Second), LastWriteTask: "pl-payment · 支付清结算宽表",
			LastReadQuery: "q-finance-settlement-report", SensitiveTags: []string{"核心资产", "财务口径已复核"},
			Evidence: demoLineageNodeEvidence("finance.payment_wide_olap", false),
		},
		{
			ID: "dash-orders-daily", Kind: LineageKindDashboard, Name: "orders_daily 经营分析看板",
			Namespace: "BI · 交易分析", Owner: "交易分析组", Visibility: LineageVisibilityVisible,
			LastActivityAt: demoTime(now, -3*time.Minute), LastReadQuery: "q-orders-daily",
			SensitiveTags: []string{"核心资产"}, Evidence: demoLineageNodeEvidence("orders_daily 经营分析看板", false),
		},
		{
			ID: "dt-growth-funnel", Kind: LineageKindDynamicTable, Name: "dt_growth_funnel_1h",
			Namespace: "lakeview.growth", Owner: "用户增长域", Visibility: LineageVisibilityVisible,
			LastActivityAt: demoTime(now, -90*time.Second), LastWriteTask: "q-growth-funnel",
			LastReadQuery: "q-growth-funnel-dashboard", SensitiveTags: []string{"待认证", "埋点版本待复核"},
			Evidence: demoLineageNodeEvidence("dt_growth_funnel_1h", false),
		},
		{
			ID: "dash-growth-funnel", Kind: LineageKindDashboard, Name: "增长漏斗看板 funnel_daily",
			Namespace: "BI · 增长分析", Owner: "增长分析组", Visibility: LineageVisibilityVisible,
			LastActivityAt: demoTime(now, -2*time.Minute), LastReadQuery: "q-growth-funnel-dashboard",
			SensitiveTags: []string{"待认证"}, Evidence: demoLineageNodeEvidence("增长漏斗看板 funnel_daily", false),
		},
		{
			ID: "model-churn-propensity", Kind: LineageKindModel, Name: "churn_propensity_v3",
			Namespace: "ML · 增长模型", Owner: "增长算法组", Visibility: LineageVisibilityVisible,
			LastActivityAt: demoTime(now, -6*time.Hour), LastReadQuery: "q-churn-training",
			SensitiveTags: []string{"待认证"}, Evidence: demoLineageNodeEvidence("churn_propensity_v3", false),
		},
		{
			ID: "feature-utm-attribution", Kind: LineageKindFeature, Name: "utm_attribution_v2",
			Namespace: "Feature Store · 增长", Owner: "增长算法组", Visibility: LineageVisibilityVisible,
			LastActivityAt: demoTime(now, -3*time.Hour), LastReadQuery: "q-utm-feature",
			SensitiveTags: []string{"待认证"}, Evidence: demoLineageNodeEvidence("utm_attribution_v2", false),
		},
		{
			ID: "agent-growth-copilot", Kind: LineageKindAgent, Name: "growth_copilot_agent",
			Namespace: "AI · 增长助手", Owner: "增长平台组", Visibility: LineageVisibilityVisible,
			LastActivityAt: demoTime(now, -10*time.Minute), LastReadQuery: "q-growth-agent-tool",
			SensitiveTags: []string{"待认证", "PII-中敏"}, Evidence: demoLineageNodeEvidence("growth_copilot_agent", false),
		},
		{
			ID: "customer-360-daily", Kind: LineageKindTable, Name: "customer_360_daily",
			Namespace: "lakeview.ads", Owner: "客户数据域", Visibility: LineageVisibilityVisible,
			LastActivityAt: demoTime(now, -14*24*time.Hour), LastWriteTask: "proc-customer-360-refresh",
			LastReadQuery: "q-customer-360-lookback", SensitiveTags: []string{"已弃用", "替代资产待迁移"},
			Evidence: demoLineageNodeEvidence("customer_360_daily", false),
		},
		{
			ID: "dash-customer-360", Kind: LineageKindDashboard, Name: "客户 360 运营看板",
			Namespace: "BI · 客户运营", Owner: "客户运营组", Visibility: LineageVisibilityVisible,
			LastActivityAt: demoTime(now, -20*time.Hour), LastReadQuery: "q-customer-360-lookback",
			SensitiveTags: []string{"已弃用"}, Evidence: demoLineageNodeEvidence("客户 360 运营看板", false),
		},
		{
			ID: "dash-inventory-health", Kind: LineageKindDashboard, Name: "库存健康看板 inventory_health",
			Namespace: "BI · 供应链", Owner: "供应链分析组", Visibility: LineageVisibilityVisible,
			LastActivityAt: demoTime(now, -8*time.Minute), LastReadQuery: "q-inventory-availability",
			SensitiveTags: []string{"外部目录", "待复核"}, Evidence: demoLineageNodeEvidence("库存健康看板 inventory_health", false),
		},
		{
			ID: "rpt-finance-settlement", Kind: LineageKindExternalReport, Name: "财务清结算日报",
			Namespace: "Power BI · 财务分析工作区", Owner: "财务分析组", Visibility: LineageVisibilityVisible,
			External: true, LastReadQuery: "q-finance-settlement-report",
			SensitiveTags: []string{"核心资产", "财务口径已复核"},
			Evidence:      demoLineageNodeEvidence("财务清结算日报", true),
		},
		{
			ID: "rpt-order-region-tableau", Kind: LineageKindExternalReport, Name: "订单区域收入看板",
			Namespace: "Tableau · 交易分析", Owner: "交易分析组", Visibility: LineageVisibilityVisible,
			External: true, LastReadQuery: "pg-query-demo",
			Evidence: demoLineageNodeEvidence("订单区域收入看板", true),
		},
		{
			ID: "masked-7f3a", Kind: LineageKindModel, Name: "权限受限节点",
			Namespace: "", Owner: "", Visibility: LineageVisibilityMasked,
			MaskReason: "无权限查看该数据域", HiddenChildren: 3,
			External: false, LastActivityAt: nil, LastWriteTask: "", LastReadQuery: "",
			SensitiveTags: []string{},
			Evidence:      demoLineageEvidence("节点元数据 · 权限受限节点（名称与下游明细已遮罩）"),
		},
	}
	for _, node := range derived {
		if node.SensitiveTags == nil {
			node.SensitiveTags = []string{}
		}
		nodes[node.ID] = node
	}

	hops := []lineageHop{
		{
			From: "src-postgres-orders", To: "orders", ProducedBy: LineageProducerPipeline, ProducerID: "pl-orders",
			SQL: `INSERT INTO lakeview.ods.fact_orders
SELECT order_id, event_time, customer_id, warehouse_id, payload
FROM postgres_trade.public.orders
WHERE event_time >= CURRENT_TIMESTAMP - INTERVAL '1' HOUR;`,
			FirstSeen: 180 * 24 * time.Hour, LastSeen: 4 * time.Second,
			Columns: [][2]string{{"order_id", "order_id"}, {"event_time", "event_time"}, {"customer_id", "customer_id"}, {"warehouse_id", "warehouse_id"}, {"amount", "payload"}},
		},
		{
			From: "src-kafka-events", To: "events", ProducedBy: LineageProducerPipeline, ProducerID: "pl-events",
			SQL: `INSERT INTO lakeview.dwd.user_events
SELECT event_id, event_time, user_id, page_url, device, properties
FROM kafka.events_raw
WHERE event_time >= CURRENT_TIMESTAMP - INTERVAL '15' MINUTE;`,
			FirstSeen: 120 * 24 * time.Hour, LastSeen: 2 * time.Second,
			Columns: [][2]string{{"event_id", "event_id"}, {"event_time", "event_time"}, {"user_id", "user_id"}, {"page_url", "page_url"}, {"device", "device"}, {"properties", "properties"}},
		},
		{
			From: "src-mysql-inventory", To: "inventory", ProducedBy: LineageProducerPipeline, ProducerID: "pl-inventory",
			SQL: `MERGE INTO lakeview.dwd.inventory_snapshot AS target
USING wms.inventory_snapshot AS source
ON target.sku_id = source.sku_id AND target.warehouse_id = source.warehouse_id
WHEN MATCHED THEN UPDATE SET on_hand = source.on_hand, reserved = source.reserved, updated_at = source.updated_at;`,
			FirstSeen: 90 * 24 * time.Hour, LastSeen: 12 * time.Second,
			Columns: [][2]string{{"sku_id", "sku_id"}, {"warehouse_id", "warehouse_id"}, {"on_hand", "on_hand"}, {"reserved", "reserved"}, {"updated_at", "updated_at"}},
		},
		{
			From: "orders", To: "v-order-payment", ProducedBy: LineageProducerSQL, ProducerID: "sql-v-order-payment",
			SQL: `CREATE OR REPLACE VIEW lakeview.dws.v_order_payment_daily AS
SELECT o.order_id,
       o.customer_id,
       date_trunc('day', o.event_time) AS order_day,
       sum(o.payload.total_amount) AS gmv
FROM lakeview.ods.fact_orders o
GROUP BY 1, 2, 3;`,
			FirstSeen: 120 * 24 * time.Hour, LastSeen: 25 * time.Minute,
			Columns: [][2]string{{"order_id", "order_id"}, {"customer_id", "customer_id"}, {"payload", "gmv"}, {"event_time", "order_day"}},
		},
		{
			From: "v-order-payment", To: "payment", ProducedBy: LineageProducerQuery, ProducerID: "q-payment-materialize",
			SQL: `INSERT INTO lakeview.dws.payment_wide
SELECT p.payment_id, d.order_id, p.settled_at, p.amount, p.currency, p.channel
FROM lakeview.ods.payment_events p
JOIN lakeview.dws.v_order_payment_daily d ON d.order_id = p.order_id;`,
			FirstSeen: 90 * 24 * time.Hour, LastSeen: 25 * time.Minute,
			Columns: [][2]string{{"order_id", "order_id"}, {"gmv", "amount"}},
		},
		{
			From: "payment", To: "starrocks-payment", ProducedBy: LineageProducerPipeline, ProducerID: "pl-payment",
			SQL: `INSERT INTO finance.payment_wide_olap
SELECT payment_id, order_id, settled_at, amount, currency, channel
FROM lakeview.dws.payment_wide;`,
			FirstSeen: 60 * 24 * time.Hour, LastSeen: 7 * time.Second,
			Columns: [][2]string{{"payment_id", "payment_id"}, {"order_id", "order_id"}, {"settled_at", "settled_at"}, {"amount", "amount"}, {"currency", "currency"}, {"channel", "channel"}},
		},
		{
			From: "orders", To: "dash-orders-daily", ProducedBy: LineageProducerQuery, ProducerID: "q-orders-daily",
			SQL: `SELECT warehouse_id, COUNT(*) AS order_count, SUM(payload.total_amount) AS gmv
FROM lakeview.ods.fact_orders
WHERE event_time >= CURRENT_TIMESTAMP - INTERVAL '1' DAY
GROUP BY warehouse_id
ORDER BY gmv DESC;`,
			FirstSeen: 200 * 24 * time.Hour, LastSeen: 3 * time.Minute,
			Columns: [][2]string{{"warehouse_id", "warehouse"}, {"payload", "gmv"}, {"customer_id", "customer_id"}},
		},
		{
			From: "src-postgres-orders", To: "rpt-order-region-tableau", ProducedBy: LineageProducerQuery, ProducerID: "pg-query-demo",
			SQL: `SELECT c.region, sum(o.amount) AS revenue
FROM orders_fdw.orders o
JOIN orders_fdw.customers c ON c.customer_id = o.customer_id
WHERE o.created_at >= TIMESTAMP '2026-01-01'
GROUP BY c.region;`,
			FirstSeen: 45 * 24 * time.Hour, LastSeen: 2 * time.Hour,
			Columns: [][2]string{{"customer_id", "region"}, {"amount", "revenue"}},
		},
		{
			From: "orders", To: "rpt-order-region-tableau", ProducedBy: LineageProducerQuery, ProducerID: "q-orders-region-tableau",
			SQL: `SELECT warehouse_id AS region, SUM(payload.total_amount) AS revenue
FROM lakeview.ods.fact_orders
WHERE event_time >= CURRENT_TIMESTAMP - INTERVAL '30' DAY
GROUP BY warehouse_id;`,
			FirstSeen: 40 * 24 * time.Hour, LastSeen: 90 * time.Minute,
			Columns: [][2]string{{"warehouse_id", "region"}, {"payload", "revenue"}},
		},
		{
			From: "events", To: "dt-growth-funnel", ProducedBy: LineageProducerQuery, ProducerID: "q-growth-funnel",
			SQL: `INSERT INTO lakeview.growth.dt_growth_funnel_1h
SELECT user_id, event_id, event_time, page_url,
       properties['utm_source'] AS utm_source,
       properties['experiment'] AS experiment
FROM lakeview.dwd.user_events
WHERE event_time >= CURRENT_TIMESTAMP - INTERVAL '1' HOUR;`,
			FirstSeen: 100 * 24 * time.Hour, LastSeen: 90 * time.Second,
			Columns: [][2]string{{"user_id", "user_id"}, {"event_id", "event_id"}, {"event_time", "event_time"}, {"page_url", "page_url"}, {"properties", "utm_source"}},
		},
		{
			From: "dt-growth-funnel", To: "dash-growth-funnel", ProducedBy: LineageProducerQuery, ProducerID: "q-growth-funnel-dashboard",
			SQL: `SELECT experiment, utm_source, COUNT(DISTINCT user_id) AS users,
       SUM(CASE WHEN page_url LIKE '%/cart%' THEN 1 ELSE 0 END) AS cart_events
FROM lakeview.growth.dt_growth_funnel_1h
GROUP BY experiment, utm_source;`,
			FirstSeen: 60 * 24 * time.Hour, LastSeen: 2 * time.Minute,
			Columns: [][2]string{{"user_id", "users"}, {"utm_source", "utm_source"}, {"experiment", "experiment"}},
		},
		{
			From: "dt-growth-funnel", To: "model-churn-propensity", ProducedBy: LineageProducerQuery, ProducerID: "q-churn-training",
			SQL: `SELECT user_id,
       AVG(CASE WHEN page_url LIKE '%/checkout%' THEN 1 ELSE 0 END) AS checkout_rate,
       COUNT(DISTINCT event_time) AS active_minutes
FROM lakeview.growth.dt_growth_funnel_1h
GROUP BY user_id;`,
			FirstSeen: 30 * 24 * time.Hour, LastSeen: 6 * time.Hour,
			Columns: [][2]string{{"user_id", "user_id"}},
		},
		{
			From: "dt-growth-funnel", To: "feature-utm-attribution", ProducedBy: LineageProducerQuery, ProducerID: "q-utm-feature",
			SQL: `SELECT user_id, utm_source, experiment
FROM lakeview.growth.dt_growth_funnel_1h
WHERE utm_source IS NOT NULL;`,
			FirstSeen: 30 * 24 * time.Hour, LastSeen: 3 * time.Hour,
			Columns: [][2]string{{"user_id", "user_id"}, {"utm_source", "utm_source"}},
		},
		{
			From: "dt-growth-funnel", To: "agent-growth-copilot", ProducedBy: LineageProducerQuery, ProducerID: "q-growth-agent-tool",
			SQL: `SELECT user_id, experiment, COUNT(*) AS events
FROM lakeview.growth.dt_growth_funnel_1h
WHERE event_time >= CURRENT_TIMESTAMP - INTERVAL '1' HOUR
GROUP BY user_id, experiment;`,
			FirstSeen: 14 * 24 * time.Hour, LastSeen: 10 * time.Minute,
			Columns: [][2]string{{"user_id", "user_id"}},
		},
		{
			From: "customer", To: "customer-360-daily", ProducedBy: LineageProducerProcedure, ProducerID: "proc-customer-360-refresh",
			SQL: `CREATE OR REPLACE PROCEDURE lakeview.ads.proc_customer_360_refresh()
LANGUAGE SQL
AS $$
INSERT OVERWRITE lakeview.ads.customer_360_daily
SELECT customer_id, membership_tier, lifetime_value, last_seen_at, tags
FROM lakeview.ads.customer_360;
$$;`,
			FirstSeen: 180 * 24 * time.Hour, LastSeen: 14 * 24 * time.Hour,
			Columns: [][2]string{{"customer_id", "customer_id"}, {"membership_tier", "membership_tier"}, {"lifetime_value", "lifetime_value"}, {"last_seen_at", "last_seen_at"}, {"tags", "tags"}},
		},
		{
			From: "customer-360-daily", To: "dash-customer-360", ProducedBy: LineageProducerQuery, ProducerID: "q-customer-360-lookback",
			SQL: `SELECT customer_id, membership_tier, lifetime_value
FROM lakeview.ads.customer_360_daily
WHERE last_seen_at >= CURRENT_DATE - INTERVAL '30' DAY
ORDER BY lifetime_value DESC
LIMIT 200;`,
			FirstSeen: 150 * 24 * time.Hour, LastSeen: 20 * time.Hour,
			Columns: [][2]string{{"customer_id", "customer_id"}, {"lifetime_value", "lifetime_value"}},
		},
		{
			From: "inventory", To: "dash-inventory-health", ProducedBy: LineageProducerQuery, ProducerID: "q-inventory-availability",
			SQL: `SELECT sku_id, warehouse_id, on_hand - reserved AS available
FROM lakeview.dwd.inventory_snapshot
WHERE warehouse_id = 17
  AND on_hand - reserved < 10
ORDER BY available ASC;`,
			FirstSeen: 30 * 24 * time.Hour, LastSeen: 8 * time.Minute,
			Columns: [][2]string{{"sku_id", "sku_id"}, {"warehouse_id", "warehouse"}, {"on_hand", "available"}},
		},
		{
			From: "payment", To: "masked-7f3a", ProducedBy: LineageProducerQuery, ProducerID: "q-restricted-7f3a",
			SQL: "", FirstSeen: 90 * 24 * time.Hour, LastSeen: 7 * 24 * time.Hour, Redacted: true,
		},
		{
			From: "starrocks-payment", To: "rpt-finance-settlement", ProducedBy: LineageProducerQuery, ProducerID: "q-finance-settlement-report",
			SQL: `SELECT channel, currency, COUNT(*) AS payments, SUM(amount) AS settled_amount
FROM finance.payment_wide_olap
WHERE settled_at >= DATE_TRUNC('day', CURRENT_TIMESTAMP - INTERVAL '1' DAY)
GROUP BY channel, currency;`,
			FirstSeen: 45 * 24 * time.Hour, LastSeen: 30 * time.Minute,
			Columns: [][2]string{{"amount", "settled_amount"}, {"channel", "channel"}, {"currency", "currency"}},
		},
	}

	tableEdges := make([]LineageEdge, 0, len(hops))
	for _, hop := range hops {
		evidenceWindow := "血缘边证据 · " + hop.ProducerID
		if hop.Redacted {
			evidenceWindow = "血缘边证据 · 权限受限（SQL 与下游明细已遮罩）"
		}
		tableEdges = append(tableEdges, LineageEdge{
			FromNodeID:  hop.From,
			ToNodeID:    hop.To,
			Level:       LineageLevelTable,
			FromColumns: []string{},
			ToColumns:   []string{},
			ProducedBy:  hop.ProducedBy,
			ProducerID:  hop.ProducerID,
			SQLText:     strings.TrimSpace(hop.SQL),
			FirstSeenAt: demoTime(now, -hop.FirstSeen),
			LastSeenAt:  demoTime(now, -hop.LastSeen),
			Evidence:    demoLineageEvidence(evidenceWindow),
		})
	}

	propagateLineageTags(nodes, tableEdges)

	columnEdges := []LineageEdge{}
	for _, hop := range hops {
		for _, mapping := range hop.Columns {
			fromID := ensureLineageColumnNode(nodes, hop.From, mapping[0])
			toID := ensureLineageColumnNode(nodes, hop.To, mapping[1])
			if fromID == "" || toID == "" {
				continue
			}
			evidenceWindow := "列级血缘边证据 · " + hop.ProducerID + " · " + mapping[0] + "→" + mapping[1]
			columnEdges = append(columnEdges, LineageEdge{
				FromNodeID:  fromID,
				ToNodeID:    toID,
				Level:       LineageLevelColumn,
				FromColumns: []string{mapping[0]},
				ToColumns:   []string{mapping[1]},
				ProducedBy:  hop.ProducedBy,
				ProducerID:  hop.ProducerID,
				SQLText:     strings.TrimSpace(hop.SQL),
				FirstSeenAt: demoTime(now, -hop.FirstSeen),
				LastSeenAt:  demoTime(now, -hop.LastSeen),
				Evidence:    demoLineageEvidence(evidenceWindow),
			})
		}
	}

	nodeList := make([]LineageNode, 0, len(nodes))
	for _, node := range nodes {
		nodeList = append(nodeList, node)
	}
	return newLineageIndex(nodeList, tableEdges, columnEdges, schemaColumns)
}

func ensureLineageColumnNode(nodes map[string]LineageNode, assetID, column string) string {
	column = strings.TrimSpace(column)
	if column == "" {
		return ""
	}
	base, ok := nodes[assetID]
	if !ok {
		return ""
	}
	columnNode := lineageColumnNode(base, column)
	nodes[columnNode.ID] = columnNode
	return columnNode.ID
}
