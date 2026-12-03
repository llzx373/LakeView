package control

// 步骤 23：全域总览升级与治理指标下钻（路线图 7、11、13）。
//
// 本文件只做「组合与下钻」：所有指标都调用各域已有的计算函数或 State 访问方法，
// 不在这里重新定义业务口径。两条硬边界：
//  1. 未采集、未接入、权限受限、空集合与样本不足必须显式区分；没有数据时 value=null，
//     绝不返回 0 冒充「没有风险」。
//  2. 筛选必须真正作用到可筛选的域；无法按某个维度过滤的指标必须标注
//     filterApplied=false 并写明原因，不能假装已经过滤。
//
// 两个接口都不进入 2 秒 SSE 快照：
//
//	GET /api/v1/governance?environment=&domain=&owner=&window= → Record[GovernanceSnapshot]
//	GET /api/v1/governance/filters                              → Record[GovernanceFilterOptions]

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// 枚举
// ---------------------------------------------------------------------------

// GovernanceMetricState 是治理指标的可信状态。
// 它在 DataState 的基础上增加 insufficient-samples：样本不足时指标仍可能可读，
// 但不能据此下确定性结论（路线图 12.2）。
type GovernanceMetricState string

const (
	GovernanceStateCollected           GovernanceMetricState = "collected"
	GovernanceStateEmpty               GovernanceMetricState = "empty"
	GovernanceStateNotCollected        GovernanceMetricState = "not-collected"
	GovernanceStateNotConnected        GovernanceMetricState = "not-connected"
	GovernanceStatePermissionDenied    GovernanceMetricState = "permission-denied"
	GovernanceStateCollectionFailed    GovernanceMetricState = "collection-failed"
	GovernanceStateInsufficientSamples GovernanceMetricState = "insufficient-samples"
)

// GovernanceMetricStates 按「可用 → 样本不足 → 未采集 → 失败」的顺序列出全部状态。
func GovernanceMetricStates() []GovernanceMetricState {
	return []GovernanceMetricState{
		GovernanceStateCollected,
		GovernanceStateInsufficientSamples,
		GovernanceStateEmpty,
		GovernanceStateNotCollected,
		GovernanceStateNotConnected,
		GovernanceStatePermissionDenied,
		GovernanceStateCollectionFailed,
	}
}

// Valid 判断状态是否属于受支持枚举。
func (s GovernanceMetricState) Valid() bool {
	for _, candidate := range GovernanceMetricStates() {
		if candidate == s {
			return true
		}
	}
	return false
}

// HasValue 表示该状态下的 value 是否可以展示。样本不足仍保留可读值，
// 但必须同时展示 reason。
func (s GovernanceMetricState) HasValue() bool {
	return s == GovernanceStateCollected || s == GovernanceStateInsufficientSamples
}

// GovernanceWindow 是治理指标的时间窗口。
type GovernanceWindow string

const (
	GovernanceWindow24h GovernanceWindow = "24h"
	GovernanceWindow7d  GovernanceWindow = "7d"
	GovernanceWindow30d GovernanceWindow = "30d"
)

// GovernanceWindows 按从短到长列出全部窗口。
func GovernanceWindows() []GovernanceWindow {
	return []GovernanceWindow{GovernanceWindow24h, GovernanceWindow7d, GovernanceWindow30d}
}

// Valid 判断窗口是否受支持。
func (w GovernanceWindow) Valid() bool {
	for _, candidate := range GovernanceWindows() {
		if candidate == w {
			return true
		}
	}
	return false
}

// Duration 返回窗口长度。
func (w GovernanceWindow) Duration() time.Duration {
	switch w {
	case GovernanceWindow7d:
		return 7 * 24 * time.Hour
	case GovernanceWindow30d:
		return 30 * 24 * time.Hour
	default:
		return 24 * time.Hour
	}
}

// Label 返回窗口的中文标签。
func (w GovernanceWindow) Label() string {
	switch w {
	case GovernanceWindow7d:
		return "最近 7 天"
	case GovernanceWindow30d:
		return "最近 30 天"
	default:
		return "最近 24 小时"
	}
}

// DefaultGovernanceWindow 是未显式传 window 时的默认窗口。
const DefaultGovernanceWindow = GovernanceWindow24h

// ErrGovernanceQueryInvalid 表示治理查询参数非法（handler 映射为 400）。
var ErrGovernanceQueryInvalid = errors.New("治理查询参数无效")

// GovernanceQuery 是解析后的治理筛选条件。
// *Requested 表示该维度是否由调用方显式指定：默认窗口不参与 filterApplied 判定。
type GovernanceQuery struct {
	Environment string
	Domain      string
	Owner       string
	Window      GovernanceWindow

	WindowRequested bool
}

// RequestedDimensions 返回显式请求的筛选维度（用于提示与测试）。
func (q GovernanceQuery) RequestedDimensions() []string {
	dimensions := make([]string, 0, 4)
	if strings.TrimSpace(q.Environment) != "" {
		dimensions = append(dimensions, "environment")
	}
	if strings.TrimSpace(q.Domain) != "" {
		dimensions = append(dimensions, "domain")
	}
	if strings.TrimSpace(q.Owner) != "" {
		dimensions = append(dimensions, "owner")
	}
	if q.WindowRequested {
		dimensions = append(dimensions, "window")
	}
	return dimensions
}

// ParseGovernanceQuery 解析 environment / domain / owner / window。
// 这里只做格式校验；取值是否存在由 State.ValidateGovernanceQuery 用真实聚合的选项判定。
func ParseGovernanceQuery(environmentRaw, domainRaw, ownerRaw, windowRaw string) (GovernanceQuery, error) {
	query := GovernanceQuery{
		Environment: strings.TrimSpace(environmentRaw),
		Domain:      strings.TrimSpace(domainRaw),
		Owner:       strings.TrimSpace(ownerRaw),
		Window:      DefaultGovernanceWindow,
	}
	for name, value := range map[string]string{
		"environment": query.Environment,
		"domain":      query.Domain,
		"owner":       query.Owner,
	} {
		if strings.ContainsAny(value, "\r\n\t") {
			return GovernanceQuery{}, fmt.Errorf("%s 不能包含换行或制表符：%w", name, ErrGovernanceQueryInvalid)
		}
		if len([]rune(value)) > 200 {
			return GovernanceQuery{}, fmt.Errorf("%s 不能超过 200 个字符：%w", name, ErrGovernanceQueryInvalid)
		}
	}
	raw := strings.TrimSpace(windowRaw)
	if raw == "" {
		return query, nil
	}
	window := GovernanceWindow(raw)
	if !window.Valid() {
		return GovernanceQuery{}, fmt.Errorf("window 必须是 %s 之一，收到 %q：%w",
			strings.Join(governanceWindowStrings(), " / "), windowRaw, ErrGovernanceQueryInvalid)
	}
	query.Window = window
	query.WindowRequested = true
	return query, nil
}

func governanceWindowStrings() []string {
	windows := GovernanceWindows()
	out := make([]string, 0, len(windows))
	for _, window := range windows {
		out = append(out, string(window))
	}
	return out
}

// ---------------------------------------------------------------------------
// 载荷模型
// ---------------------------------------------------------------------------

// GovernanceQueryParam 是一个下钻查询参数；键名必须与目标页面真实使用的 URL 参数一致。
type GovernanceQueryParam struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// GovernanceDrilldown 是下钻目标：页面标识 + 该页真实使用的查询参数。
// Page 只允许既有主导航页面（路线图 12.6：不为治理总览新增导航）。
type GovernanceDrilldown struct {
	Page   string                 `json:"page"`
	Label  string                 `json:"label"`
	Params []GovernanceQueryParam `json:"params"`
}

// GovernanceContributor 是异常贡献者或预算条目的摘要。
// Share 是百分比（0–100），Amount 只在有金额口径时出现。
type GovernanceContributor struct {
	Label     string   `json:"label"`
	Dimension string   `json:"dimension"`
	Amount    *float64 `json:"amount,omitempty"`
	Share     *float64 `json:"share,omitempty"`
	Currency  string   `json:"currency,omitempty"`
	Note      string   `json:"note,omitempty"`
}

// GovernanceMetric 是治理快照中的一项指标。
//   - Value 为空时只能配合 not-collected / not-connected / permission-denied / empty
//     等状态展示，前端不得写成 0；
//   - State=insufficient-samples 时 Value 可以保留，但必须展示 Reason；
//   - FilterApplied=false 表示至少一个显式筛选维度没有作用到该指标，FilterNote 说明原因；
//   - Drilldown 指向可复查该指标原始证据的既有页面与页签。
type GovernanceMetric struct {
	ID             string                  `json:"id"`
	Label          string                  `json:"label"`
	Description    string                  `json:"description,omitempty"`
	Value          *float64                `json:"value"`
	Unit           string                  `json:"unit"`
	Display        string                  `json:"display,omitempty"`
	State          GovernanceMetricState   `json:"state"`
	Reason         string                  `json:"reason,omitempty"`
	Evidence       EvidenceMeta            `json:"evidence"`
	Source         string                  `json:"source"`
	FilterApplied  bool                    `json:"filterApplied"`
	FilterNote     string                  `json:"filterNote,omitempty"`
	AppliedFilters []string                `json:"appliedFilters"`
	Drilldown      GovernanceDrilldown     `json:"drilldown"`
	Contributors   []GovernanceContributor `json:"contributors"`
	Numerator      *float64                `json:"numerator,omitempty"`
	Denominator    *float64                `json:"denominator,omitempty"`
}

// GovernanceGroup 是九个治理分组之一。
type GovernanceGroup struct {
	ID          string             `json:"id"`
	Label       string             `json:"label"`
	Description string             `json:"description,omitempty"`
	Note        string             `json:"note,omitempty"`
	Metrics     []GovernanceMetric `json:"metrics"`
}

// GovernanceAppliedFilters 是本次快照实际生效的筛选条件描述。
type GovernanceAppliedFilters struct {
	Environment string   `json:"environment"`
	Domain      string   `json:"domain"`
	Owner       string   `json:"owner"`
	Window      string   `json:"window"`
	WindowLabel string   `json:"windowLabel"`
	Requested   []string `json:"requested"`
	Summary     string   `json:"summary"`
}

// GovernanceSnapshot 是 GET /api/v1/governance 的载荷。
type GovernanceSnapshot struct {
	GeneratedAt time.Time                `json:"generatedAt"`
	Filters     GovernanceAppliedFilters `json:"filters"`
	Groups      []GovernanceGroup        `json:"groups"`
	Notes       []string                 `json:"notes"`
	Evidence    EvidenceMeta             `json:"evidence"`
}

// GovernanceFilterOption 是一个筛选可选项；Count 与 Sources 来自各域真实聚合。
type GovernanceFilterOption struct {
	Value   string   `json:"value"`
	Label   string   `json:"label"`
	Count   int      `json:"count"`
	Sources []string `json:"sources"`
}

// GovernanceFilterOptions 是 GET /api/v1/governance/filters 的载荷。
type GovernanceFilterOptions struct {
	Environments  []GovernanceFilterOption `json:"environments"`
	Domains       []GovernanceFilterOption `json:"domains"`
	Owners        []GovernanceFilterOption `json:"owners"`
	Windows       []GovernanceFilterOption `json:"windows"`
	DefaultWindow string                   `json:"defaultWindow"`
	Note          string                   `json:"note"`
	Evidence      EvidenceMeta             `json:"evidence"`
}

// ---------------------------------------------------------------------------
// 证据
// ---------------------------------------------------------------------------

// governanceEvidence 是治理总览自身的证据：它是各域摘要的组合，不新增采集。
func governanceEvidence(window string) EvidenceMeta {
	return DemoEvidence(
		"治理总览 · 组合既有各域摘要",
		window,
		WithRetention("仅在演示环境有效 · 复用各域演示数据，不新增采集器"),
	)
}

// ---------------------------------------------------------------------------
// 筛选与状态辅助
// ---------------------------------------------------------------------------

// governanceFilterSupport 描述某项指标支持哪些筛选维度。
// Reason 解释为什么不支持某个维度，会写进 FilterNote。
type governanceFilterSupport struct {
	Environment bool
	Domain      bool
	Owner       bool
	Window      bool
	Reason      string
}

// governanceFilterUsage 是某项指标的筛选应用结果。
type governanceFilterUsage struct {
	Applied        bool
	AppliedFilters []string
	Missing        []string
	Note           string
}

// evaluateFilters 检查显式请求的筛选维度是否都被该指标支持。
// 没有显式请求任何筛选时，filterApplied 为 true（没有需要应用的筛选）。
func (q GovernanceQuery) evaluateFilters(support governanceFilterSupport) governanceFilterUsage {
	usage := governanceFilterUsage{AppliedFilters: []string{}}
	missing := make([]string, 0, 4)
	if q.Environment != "" {
		if support.Environment {
			usage.AppliedFilters = append(usage.AppliedFilters, "environment")
		} else {
			missing = append(missing, "环境")
		}
	}
	if q.Domain != "" {
		if support.Domain {
			usage.AppliedFilters = append(usage.AppliedFilters, "domain")
		} else {
			missing = append(missing, "数据域")
		}
	}
	if q.Owner != "" {
		if support.Owner {
			usage.AppliedFilters = append(usage.AppliedFilters, "owner")
		} else {
			missing = append(missing, "Owner")
		}
	}
	if q.WindowRequested {
		if support.Window {
			usage.AppliedFilters = append(usage.AppliedFilters, "window")
		} else {
			missing = append(missing, "时间窗口")
		}
	}
	usage.Applied = len(missing) == 0
	if len(missing) > 0 {
		usage.Missing = missing
		reason := strings.TrimSpace(support.Reason)
		if reason == "" {
			reason = "该指标的来源域没有提供对应维度。"
		}
		usage.Note = fmt.Sprintf("未应用筛选：%s。%s", strings.Join(missing, "、"), reason)
	}
	return usage
}

// governanceStateFromDataState 把领域集合状态映射为治理指标状态。
func governanceStateFromDataState(state DataState) GovernanceMetricState {
	switch state {
	case DataStateCollected:
		return GovernanceStateCollected
	case DataStateEmpty:
		return GovernanceStateEmpty
	case DataStateNotConnected:
		return GovernanceStateNotConnected
	case DataStatePermissionDenied:
		return GovernanceStatePermissionDenied
	case DataStateCollectionFailed:
		return GovernanceStateCollectionFailed
	default:
		return GovernanceStateNotCollected
	}
}

func governanceFloat(value float64) *float64 {
	v := value
	return &v
}

func governanceInt(value int) *float64 {
	return governanceFloat(float64(value))
}

// ---------------------------------------------------------------------------
// 下钻构造
// ---------------------------------------------------------------------------

// 下钻使用的 URL 参数名必须与各页面实现一致：
//   - observability: qtab（见 web/src/observabilityTabs.ts）
//   - infrastructure: itab（见 web/src/infrastructureTabs.ts）
//   - pipelines: ptab + pipeline（见 web/src/pipelineTabs.ts）
//   - assets: asset + atab（见 web/src/assetTabs.ts / pageNavigation.ts）
const (
	governancePageAssets         = "assets"
	governancePagePipelines      = "pipelines"
	governancePageObservability  = "observability"
	governancePageInfrastructure = "infrastructure"
)

func governanceParams(pairs ...string) []GovernanceQueryParam {
	params := make([]GovernanceQueryParam, 0, len(pairs)/2)
	for index := 0; index+1 < len(pairs); index += 2 {
		if strings.TrimSpace(pairs[index]) == "" || strings.TrimSpace(pairs[index+1]) == "" {
			continue
		}
		params = append(params, GovernanceQueryParam{Key: pairs[index], Value: pairs[index+1]})
	}
	return params
}

func governanceDrilldownAssets(label string) GovernanceDrilldown {
	return GovernanceDrilldown{Page: governancePageAssets, Label: label, Params: []GovernanceQueryParam{}}
}

func governanceDrilldownAsset(assetID, tab, label string) GovernanceDrilldown {
	return GovernanceDrilldown{
		Page:   governancePageAssets,
		Label:  label,
		Params: governanceParams("asset", assetID, "atab", tab),
	}
}

func governanceDrilldownObservability(tab, label string) GovernanceDrilldown {
	return GovernanceDrilldown{
		Page:   governancePageObservability,
		Label:  label,
		Params: governanceParams("qtab", tab),
	}
}

func governanceDrilldownInfrastructure(tab, label string) GovernanceDrilldown {
	return GovernanceDrilldown{
		Page:   governancePageInfrastructure,
		Label:  label,
		Params: governanceParams("itab", tab),
	}
}

func governanceDrilldownPipeline(pipelineID, tab, label string) GovernanceDrilldown {
	params := governanceParams("pipeline", pipelineID, "ptab", tab)
	if pipelineID == "" {
		params = governanceParams("ptab", tab)
	}
	return GovernanceDrilldown{Page: governancePagePipelines, Label: label, Params: params}
}

// ---------------------------------------------------------------------------
// State 接口
// ---------------------------------------------------------------------------

// governanceAvailability 是各域的挂载状态，用于把「未接入 / 未采集」而不是 0 传给总览。
type governanceAvailability struct {
	quality     bool
	access      bool
	lineage     bool
	snapshots   bool
	runs        bool
	queries     bool
	incidents   bool
	recovery    bool
	deployments bool
	semantics   bool
	ai          bool
	costs       bool
	usage       bool
}

func (s *State) governanceAvailability() governanceAvailability {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return governanceAvailability{
		quality:     s.quality != nil,
		access:      s.access != nil,
		lineage:     s.lineage != nil,
		snapshots:   s.tableSnapshots != nil,
		runs:        s.runs != nil,
		queries:     s.queries != nil,
		incidents:   s.incidents != nil,
		recovery:    s.recovery != nil,
		deployments: s.deployments != nil,
		semantics:   s.semantics != nil,
		ai:          s.aiAssets != nil,
		costs:       s.costs != nil,
		usage:       s.usage != nil,
	}
}

// governanceCostData 复制成本记录与预算，供治理聚合按筛选条件过滤后
// 再交给成本域已有的 buildCostSummary / buildCostAnomalies 计算。
func (s *State) governanceCostData() ([]CostRecord, []Budget, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.costs == nil {
		return nil, nil, false
	}
	return append([]CostRecord(nil), s.costs.records...), cloneBudgets(s.costs.budgets), true
}

// GovernanceFilterOptions 返回由各域真实聚合出的筛选选项。
func (s *State) GovernanceFilterOptions() Record[GovernanceFilterOptions] {
	return NewRecord(s.governanceFilterOptionsValue(), governanceEvidence("筛选项 · 环境 / 数据域 / Owner 由各域真实聚合"))
}

// governanceFilterOptionsValue 构造筛选选项。它不伪造任何选项：
// 每个 Value 都来自至少一个域的真实对象，Count 与 Sources 说明来源数量。
func (s *State) governanceFilterOptionsValue() *GovernanceFilterOptions {
	snapshot := s.Snapshot()
	options := &GovernanceFilterOptions{
		Environments:  []GovernanceFilterOption{},
		Domains:       []GovernanceFilterOption{},
		Owners:        []GovernanceFilterOption{},
		Windows:       []GovernanceFilterOption{},
		DefaultWindow: string(DefaultGovernanceWindow),
		Note:          "环境来自数据产品与成本归集；数据域来自资产目录与成本归集；Owner 来自数据产品、事故、成本归集、语义指标与 AI 资产。选项来自各域真实聚合，未命中任何对象的维度不会出现在列表里。Count 是该取值在来源域中出现的记录数（资产 / 数据产品 / 成本记录 / 事故 / 指标 / AI 资产），不是去重对象数。",
		Evidence:      governanceEvidence("筛选项 · 由资产目录、成本、事故、语义与 AI 域聚合"),
	}

	domainCounts := map[string]int{}
	domainSources := map[string]map[string]bool{}
	environmentCounts := map[string]int{}
	environmentSources := map[string]map[string]bool{}
	ownerCounts := map[string]int{}
	ownerSources := map[string]map[string]bool{}

	addOption := func(counts map[string]int, sources map[string]map[string]bool, value, source string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		counts[value]++
		if sources[value] == nil {
			sources[value] = map[string]bool{}
		}
		sources[value][source] = true
	}

	for _, asset := range snapshot.Assets {
		addOption(domainCounts, domainSources, asset.Owner, "资产目录")
		profile, ok := s.AssetProfileByID(asset.ID)
		if !ok {
			continue
		}
		product := profile.DataProduct
		addOption(environmentCounts, environmentSources, product.Environment, "数据产品")
		addOption(ownerCounts, ownerSources, product.Owner, "数据产品")
	}

	incidents := s.IncidentSummaries()
	for _, incident := range incidents {
		addOption(ownerCounts, ownerSources, incident.Owner, "事故")
	}

	if records, _, ok := s.governanceCostData(); ok {
		for _, record := range records {
			addOption(environmentCounts, environmentSources, record.Attribution.Environment, "成本归集")
			addOption(domainCounts, domainSources, record.Attribution.Domain, "成本归集")
			addOption(ownerCounts, ownerSources, record.Attribution.Owner, "成本归集")
		}
	}

	if metrics, err := s.SemanticMetrics(); err == nil {
		for _, metric := range metrics.Items {
			addOption(ownerCounts, ownerSources, metric.Owner, "语义指标")
		}
	}
	if assets, err := s.AIAssets(AIAssetFilter{}); err == nil {
		for _, asset := range assets.Items {
			addOption(ownerCounts, ownerSources, asset.Owner, "AI 资产")
		}
	}

	buildOptions := func(counts map[string]int, sources map[string]map[string]bool, label func(string) string) []GovernanceFilterOption {
		values := make([]string, 0, len(counts))
		for value := range counts {
			values = append(values, value)
		}
		sort.Strings(values)
		out := make([]GovernanceFilterOption, 0, len(values))
		for _, value := range values {
			src := make([]string, 0, len(sources[value]))
			for source := range sources[value] {
				src = append(src, source)
			}
			sort.Strings(src)
			out = append(out, GovernanceFilterOption{
				Value:   value,
				Label:   label(value),
				Count:   counts[value],
				Sources: src,
			})
		}
		return out
	}

	options.Domains = buildOptions(domainCounts, domainSources, func(value string) string { return value })
	options.Environments = buildOptions(environmentCounts, environmentSources, func(value string) string { return value })
	options.Owners = buildOptions(ownerCounts, ownerSources, func(value string) string { return value })
	for _, window := range GovernanceWindows() {
		options.Windows = append(options.Windows, GovernanceFilterOption{
			Value:   string(window),
			Label:   window.Label(),
			Count:   0,
			Sources: []string{"治理快照窗口"},
		})
	}
	return options
}

// ValidateGovernanceQuery 校验筛选取值确实出现在真实聚合的选项里；
// 未知环境 / 数据域 / Owner 返回 ErrGovernanceQueryInvalid（handler 映射为 400）。
func (s *State) ValidateGovernanceQuery(query GovernanceQuery) error {
	options := s.governanceFilterOptionsValue()
	hasValue := func(items []GovernanceFilterOption, value string) bool {
		for _, item := range items {
			if item.Value == value {
				return true
			}
		}
		return false
	}
	if query.Environment != "" && !hasValue(options.Environments, query.Environment) {
		return fmt.Errorf("未知 environment %q：可选值由数据产品与成本归集真实聚合：%w", query.Environment, ErrGovernanceQueryInvalid)
	}
	if query.Domain != "" && !hasValue(options.Domains, query.Domain) {
		return fmt.Errorf("未知 domain %q：可选值由资产目录与成本归集真实聚合：%w", query.Domain, ErrGovernanceQueryInvalid)
	}
	if query.Owner != "" && !hasValue(options.Owners, query.Owner) {
		return fmt.Errorf("未知 owner %q：可选值由数据产品、事故、成本、语义与 AI 资产真实聚合：%w", query.Owner, ErrGovernanceQueryInvalid)
	}
	return nil
}

// GovernanceSnapshot 返回九组治理指标快照 Record[GovernanceSnapshot]。
// 快照按请求现场聚合，不写入任何状态，也不进入 2 秒 SSE 快照。
func (s *State) GovernanceSnapshot(query GovernanceQuery) Record[GovernanceSnapshot] {
	builder := &governanceBuilder{
		state:           s,
		now:             time.Now(),
		query:           query,
		snapshot:        s.Snapshot(),
		supportOverride: map[string]governanceFilterSupport{},
	}
	snapshot := builder.build()
	return NewRecord(&snapshot, snapshot.Evidence)
}

// ---------------------------------------------------------------------------
// 聚合器
// ---------------------------------------------------------------------------

type governanceBuilder struct {
	state    *State
	now      time.Time
	query    GovernanceQuery
	snapshot Snapshot

	filteredAssets  []Asset
	profiles        map[string]AssetProfile
	availability    governanceAvailability
	supportOverride map[string]governanceFilterSupport

	assetByID map[string]Asset
}

func (b *governanceBuilder) build() GovernanceSnapshot {
	b.availability = b.state.governanceAvailability()
	b.assetByID = make(map[string]Asset, len(b.snapshot.Assets))
	for _, asset := range b.snapshot.Assets {
		b.assetByID[asset.ID] = asset
	}
	b.filteredAssets = make([]Asset, 0, len(b.snapshot.Assets))
	for _, asset := range b.snapshot.Assets {
		if b.query.Domain != "" && asset.Owner != b.query.Domain {
			continue
		}
		b.filteredAssets = append(b.filteredAssets, asset)
	}
	b.profiles = make(map[string]AssetProfile, len(b.filteredAssets))
	for _, asset := range b.filteredAssets {
		if profile, ok := b.state.AssetProfileByID(asset.ID); ok {
			b.profiles[asset.ID] = profile
		}
	}

	groups := []GovernanceGroup{
		b.buildProductsGroup(),
		b.buildQualityGroup(),
		b.buildAccessGroup(),
		b.buildLineageGroup(),
		b.buildOperationsGroup(),
		b.buildStorageGroup(),
		b.buildCostsGroup(),
		b.buildDeliveryGroup(),
		b.buildSemanticAIGroup(),
	}
	filters := GovernanceAppliedFilters{
		Environment: b.query.Environment,
		Domain:      b.query.Domain,
		Owner:       b.query.Owner,
		Window:      string(b.query.Window),
		WindowLabel: b.query.Window.Label(),
		Requested:   b.query.RequestedDimensions(),
	}
	filters.Summary = governanceFilterSummary(filters)
	return GovernanceSnapshot{
		GeneratedAt: b.now,
		Filters:     filters,
		Groups:      groups,
		Notes: []string{
			"治理总览只组合并下钻既有各域摘要，不复制业务口径，也不新增主导航页面（路线图 7、11、12.6）。",
			"未采集、未接入、权限受限、空集合与样本不足严格区分：没有数据时 value=null，不显示 0。",
			"显式筛选无法作用到某项指标时，该项 filterApplied=false 并在 filterNote 写明原因，不假装已经过滤。",
			"成本按实际账单 / 估算 / 预测三种口径分别列示，禁止相加；演示成本不是真实账单。",
			"AI Token 与模型调用成本均为估算值，不是计量账单；策略未采集不等于没有敏感暴露。",
		},
		Evidence: governanceEvidence("治理总览 · " + filters.Summary),
	}
}

func governanceFilterSummary(filters GovernanceAppliedFilters) string {
	conditions := make([]string, 0, 4)
	if filters.Environment != "" {
		conditions = append(conditions, "环境 "+filters.Environment)
	}
	if filters.Domain != "" {
		conditions = append(conditions, "数据域 "+filters.Domain)
	}
	if filters.Owner != "" {
		conditions = append(conditions, "Owner "+filters.Owner)
	}
	conditions = append(conditions, filters.WindowLabel)
	return strings.Join(conditions, " · ")
}

// metric 组装一项指标并计算筛选应用状态。
func (b *governanceBuilder) metric(spec GovernanceMetric) GovernanceMetric {
	support, ok := b.supportOverride[spec.ID]
	if !ok {
		support = governanceSupportByMetricID[spec.ID]
	}
	usage := b.query.evaluateFilters(support)
	spec.FilterApplied = usage.Applied
	spec.FilterNote = usage.Note
	if spec.AppliedFilters == nil {
		spec.AppliedFilters = []string{}
	}
	if len(usage.AppliedFilters) > 0 {
		spec.AppliedFilters = usage.AppliedFilters
	}
	if spec.Contributors == nil {
		spec.Contributors = []GovernanceContributor{}
	}
	if spec.Drilldown.Page == "" {
		spec.Drilldown = governanceDrilldownAssets("查看湖仓资产目录")
	}
	if !spec.State.Valid() {
		spec.State = GovernanceStateNotCollected
	}
	if !spec.State.HasValue() {
		spec.Value = nil
		spec.Numerator = nil
		spec.Denominator = nil
	}
	return spec
}

// governanceSupportByMetricID 是每项指标的筛选能力矩阵。
// 无法过滤的维度必须在 Reason 里说明真实原因（路线图 11、12.4）。
var governanceSupportByMetricID = map[string]governanceFilterSupport{
	// 数据产品与治理：数据产品有环境 / Owner；数据域通过关联资产反查。
	"products.core":             {Environment: true, Domain: true, Owner: true, Reason: "数据产品没有时间窗口字段；覆盖率是当前元数据口径。"},
	"products.certified":        {Environment: true, Domain: true, Owner: true, Reason: "认证状态是当前定义，不支持时间窗口。"},
	"products.owner":            {Environment: true, Domain: true, Owner: true, Reason: "Owner 完整率是当前元数据口径，不支持时间窗口。"},
	"usage.risk-assets":         {Domain: true, Reason: "风险资产按资产聚合；Owner 字段在风险条目中可能缺失，环境未提供。时间窗口使用固定的闲置阈值而非治理窗口。"},
	"usage.deprecation-pending": {Domain: true, Reason: "弃用流程按资产聚合；没有环境与责任人维度。时间窗口不改变待确认状态。"},

	// 质量：按资产数据域可过滤；资产目录没有环境与责任人字段。
	"quality.rule-coverage": {Domain: true, Reason: "资产目录的 owner 记录的是数据域，没有环境或责任人 ID；覆盖率是当前快照口径。"},
	"quality.failed-rules":  {Domain: true, Reason: "失败规则数来自当前质量结果快照；资产目录没有环境或责任人字段。"},
	"quality.incidents":     {Domain: true, Reason: "质量事故是当前未解决口径；不支持环境、责任人与时间窗口筛选。"},

	// 敏感与访问
	"access.sensitive-coverage": {Domain: true, Reason: "敏感分类按资产聚合；资产目录没有环境或责任人字段；覆盖率是当前扫描口径。"},
	"access.policy-coverage":    {Domain: true, Reason: "行列策略按资产聚合；资产目录没有环境或责任人字段；覆盖率是当前策略口径。"},
	"access.denied":             {Domain: true, Window: true, Reason: "访问记录没有环境维度；资产目录的 owner 是数据域而不是责任人。"},

	// 血缘与变更
	"lineage.coverage":        {Domain: true, Reason: "血缘图按资产聚合；没有环境或责任人维度；覆盖率是当前图口径。"},
	"lineage.no-downstream":   {Domain: true, Reason: "无下游判定来自当前血缘图；没有环境或责任人维度。"},
	"lineage.pending-changes": {Domain: true, Reason: "变更申请按资产聚合；没有环境或责任人维度；待确认数是当前审批状态。"},

	// 运行与查询
	"runs.failed":       {Window: true, Reason: "运行历史按链路聚合，没有环境 / 数据域 / Owner 字段。"},
	"queries.slow":      {Window: true, Reason: "查询排行榜按用户 / 角色 / Warehouse / Database 聚合，没有环境 / 数据域 / Owner 归集字段。"},
	"slo.violations":    {Reason: "SLI 使用各自定义窗口与全局服务目标，没有环境 / 数据域 / Owner 维度，也不随治理时间窗口过滤。"},
	"incidents.unacked": {Owner: true, Reason: "事故摘要提供 Owner，但没有环境与数据域字段；未 Ack 是当前状态，不按时间窗口过滤。"},

	// 存储与维护
	"storage.small-files":    {Domain: true, Reason: "快照与文件健康按资产聚合；没有环境或责任人维度；小文件统计是当前快照口径。"},
	"storage.stale-stats":    {Domain: true, Reason: "统计信息新鲜度是当前元数据口径；没有环境或责任人维度。"},
	"storage.retention-risk": {Domain: true, Reason: "保留风险由当前快照与保留策略推导；没有环境或责任人维度。"},
	"storage.reclaimable":    {Domain: true, Reason: "可清理字节是当前文件清单口径；没有环境或责任人维度。"},

	// 成本
	"costs.actual-billing": {Environment: true, Domain: true, Owner: true, Window: true},
	"costs.estimate":       {Environment: true, Domain: true, Owner: true, Window: true},
	"costs.forecast":       {Environment: true, Domain: true, Owner: true, Reason: "预测成本固定使用未来 30 天口径，不随治理时间窗口调整。"},
	"costs.budget":         {Environment: true, Domain: true, Owner: true, Reason: "预算按滚动周期登记，不随治理时间窗口调整；只有作用域与筛选一致时才会命中。"},
	"costs.anomalies":      {Environment: true, Domain: true, Owner: true, Window: true},

	// 交付与恢复
	"deployments.recent":             {Environment: true, Domain: true, Window: true, Reason: "部署记录没有责任人字段。"},
	"deployments.applied-unverified": {Environment: true, Domain: true, Window: true, Reason: "部署记录没有责任人字段。"},
	"deployments.drift":              {Environment: true, Domain: true, Window: true, Reason: "配置漂移按部署记录聚合，没有责任人字段。"},
	"recovery.objectives":            {Reason: "RPO / RTO 是全局恢复目标，没有环境 / 数据域 / Owner 维度；实测值来自演练或真实故障，不随治理窗口过滤。"},
	"recovery.replication":           {Reason: "复制目标是全局容灾单元，没有环境 / 数据域 / Owner 维度。"},
	"recovery.immutability":          {Reason: "不可变备份按策略登记，没有环境 / 数据域 / Owner 维度。"},
	"recovery.failover":              {Reason: "Failover 状态是全局容灾单元状态，没有环境 / 数据域 / Owner 维度。"},
	"recovery.last-drill":            {Reason: "演练记录是全局范围，没有环境 / 数据域 / Owner 维度。"},

	// 语义与 AI
	"semantics.certification": {Domain: true, Owner: true, Reason: "指标认证是定义评审口径；没有环境维度，也不随时间窗口变化。"},
	"semantics.fan-out":       {Domain: true, Owner: true, Reason: "fan-out 风险来自指标定义与实体关系；没有环境维度。"},
	"semantics.verification":  {Domain: true, Owner: true, Reason: "验证样本状态是当前定义口径；没有环境维度。"},
	"semantics.conflicts":     {Domain: true, Owner: true, Reason: "口径冲突是当前定义口径；没有环境维度。"},
	"ai.sensitive-exposure":   {Owner: true, Reason: "AI 资产摘要提供 Owner，但没有数据域与环境字段；时间窗口不改变治理标记。"},
	"ai.policy-not-collected": {Owner: true, Reason: "策略采集状态是当前口径；AI 资产摘要没有数据域与环境字段。"},
	"ai.tokens":               {Owner: true, Reason: "Token 是调用样本的估算合计；AI 资产摘要没有数据域与环境字段。"},
	"ai.estimated-cost":       {Owner: true, Reason: "模型调用成本是估算值而非账单；AI 资产摘要没有数据域与环境字段。"},
}

// ---------------------------------------------------------------------------
// 指标构造辅助
// ---------------------------------------------------------------------------

func (b *governanceBuilder) valueMetric(id, label, description string, value float64, unit string, evidence EvidenceMeta, source string, drilldown GovernanceDrilldown) GovernanceMetric {
	return b.metric(GovernanceMetric{
		ID:          id,
		Label:       label,
		Description: description,
		Value:       governanceFloat(value),
		Unit:        unit,
		State:       GovernanceStateCollected,
		Evidence:    evidence,
		Source:      source,
		Drilldown:   drilldown,
	})
}

func (b *governanceBuilder) ratioMetric(id, label, description string, numerator, denominator float64, evidence EvidenceMeta, source string, drilldown GovernanceDrilldown) GovernanceMetric {
	value := 0.0
	if denominator > 0 {
		value = numerator / denominator
	}
	metric := b.metric(GovernanceMetric{
		ID:          id,
		Label:       label,
		Description: description,
		Value:       governanceFloat(value),
		Unit:        "ratio",
		State:       GovernanceStateCollected,
		Evidence:    evidence,
		Source:      source,
		Drilldown:   drilldown,
		Numerator:   governanceFloat(numerator),
		Denominator: governanceFloat(denominator),
	})
	return metric
}

func (b *governanceBuilder) missingMetric(id, label, description, unit string, state GovernanceMetricState, reason string, evidence EvidenceMeta, source string, drilldown GovernanceDrilldown) GovernanceMetric {
	return b.metric(GovernanceMetric{
		ID:          id,
		Label:       label,
		Description: description,
		Unit:        unit,
		State:       state,
		Reason:      reason,
		Evidence:    evidence,
		Source:      source,
		Drilldown:   drilldown,
	})
}

func (b *governanceBuilder) assetDrilldown(assetID, tab, label string) GovernanceDrilldown {
	if assetID == "" {
		return governanceDrilldownAssets(label)
	}
	return governanceDrilldownAsset(assetID, tab, label)
}

// ---------------------------------------------------------------------------
// 组 1：数据产品与治理（含使用与共享域的风险资产 / 弃用待确认）
// ---------------------------------------------------------------------------

func (b *governanceBuilder) buildProductsGroup() GovernanceGroup {
	group := GovernanceGroup{
		ID:          "products",
		Label:       "数据产品与治理",
		Description: "核心数据产品数量、认证覆盖、Owner 完整率，以及使用域的风险资产与弃用待确认。",
		Note:        "认证覆盖率 = 已认证数据产品 ÷ 数据产品总数；Owner 完整率只统计 Owner 字段非空率，不推断 Steward 或技术联系人是否完整。",
	}
	products := b.filteredProducts()
	evidence := demoCatalogEvidenceFor("治理总览 · 数据产品与认证 · 按筛选条件聚合")
	catalogSource := "数据产品域 · 内置演示目录（catalog.go）"
	if len(products) > 0 {
		evidence = products[0].Evidence
	}

	if len(products) == 0 {
		reason := "筛选范围内没有任何数据产品：数据产品通过关联资产反查数据域；空集合不代表认证或责任信息合格。"
		group.Metrics = append(group.Metrics,
			b.missingMetric("products.core", "核心数据产品数量", "筛选范围内关联到资产的数据产品数量。", "count", GovernanceStateEmpty, reason, evidence, catalogSource, governanceDrilldownAssets("查看湖仓资产目录")),
			b.missingMetric("products.certified", "认证覆盖率", "已认证数据产品 ÷ 数据产品总数。", "ratio", GovernanceStateEmpty, reason, evidence, catalogSource, governanceDrilldownAssets("查看湖仓资产目录")),
			b.missingMetric("products.owner", "Owner 完整率", "Owner 字段非空的数据产品 ÷ 数据产品总数。", "ratio", GovernanceStateEmpty, reason, evidence, catalogSource, governanceDrilldownAssets("查看湖仓资产目录")),
		)
	} else {
		certified, ownerComplete := 0, 0
		for _, product := range products {
			if product.Certification == CertificationCertified {
				certified++
			}
			if strings.TrimSpace(product.Owner) != "" {
				ownerComplete++
			}
		}
		total := float64(len(products))
		core := b.valueMetric("products.core", "核心数据产品数量", "筛选范围内关联到资产的数据产品数量。", total, "count", evidence, catalogSource, governanceDrilldownAssets("查看湖仓资产目录"))
		core.Reason = fmt.Sprintf("其中已认证 %d 个，待复核 / 草稿 / 弃用 %d 个。", certified, len(products)-certified)
		group.Metrics = append(group.Metrics, core)
		certifiedMetric := b.ratioMetric("products.certified", "认证覆盖率", "已认证数据产品 ÷ 数据产品总数；认证是定义评审，不等于数据已验证。", float64(certified), total, evidence, catalogSource, governanceDrilldownAssets("查看湖仓资产目录"))
		group.Metrics = append(group.Metrics, certifiedMetric)
		ownerMetric := b.ratioMetric("products.owner", "Owner 完整率", "Owner 字段非空的数据产品 ÷ 数据产品总数。", float64(ownerComplete), total, evidence, catalogSource, governanceDrilldownAssets("查看湖仓资产目录"))
		group.Metrics = append(group.Metrics, ownerMetric)
	}

	// 使用与共享域：风险资产与弃用待确认。
	risks, riskErr := b.state.UsageRisks(DefaultUsageRiskThresholdDays)
	riskEvidence := demoUsageEvidence(fmt.Sprintf("风险资产 · 阈值 %d 天 · 治理总览组合", DefaultUsageRiskThresholdDays))
	riskSource := "使用与共享域 · GET /api/v1/usage/risk · State.UsageRisks"
	riskDrilldown := governanceDrilldownAssets("查看湖仓资产 · 使用与共享页签")
	riskCount := 0
	firstRiskAsset := ""
	if b.availability.usage && riskErr == nil {
		filtered := make(map[string]bool, len(b.filteredAssets))
		for _, asset := range b.filteredAssets {
			filtered[asset.ID] = true
		}
		for _, risk := range risks.Items {
			if !filtered[risk.AssetID] {
				continue
			}
			riskCount++
			if firstRiskAsset == "" {
				firstRiskAsset = risk.AssetID
			}
		}
		riskEvidence = risks.Evidence
		riskDrilldown = b.assetDrilldown(firstRiskAsset, "usage", "查看风险资产的使用与共享页签")
		if risks.State == DataStateCollected {
			riskMetric := b.valueMetric("usage.risk-assets", "风险资产数", fmt.Sprintf("按闲置阈值 %d 天命中的风险资产数量；风险规则来自使用与共享域。", DefaultUsageRiskThresholdDays), float64(riskCount), "count", riskEvidence, riskSource, riskDrilldown)
			riskMetric.Reason = fmt.Sprintf("已采集风险规则结果：命中 %d 个资产；未命中的资产不代表没有其它风险。", riskCount)
			group.Metrics = append(group.Metrics, riskMetric)
		} else {
			group.Metrics = append(group.Metrics, b.missingMetric("usage.risk-assets", "风险资产数", "命中使用域风险规则的资产数量。", "count", governanceStateFromDataState(risks.State), risks.Reason, riskEvidence, riskSource, riskDrilldown))
		}
	} else {
		reason := "使用与共享域未接入或风险接口不可用，无法给出风险资产数量。"
		if riskErr != nil {
			reason = riskErr.Error()
		}
		group.Metrics = append(group.Metrics, b.missingMetric("usage.risk-assets", "风险资产数", "命中使用域风险规则的资产数量。", "count", GovernanceStateNotCollected, reason, riskEvidence, riskSource, riskDrilldown))
	}

	usageAvailable, usageCollected, usageAttempts := false, 0, 0
	usageEvidence := demoUsageEvidence("弃用待确认 · 使用与共享域聚合")
	usageSource := "使用与共享域 · GET /api/v1/assets/{id}/usage · AssetUsage.Deprecation"
	firstDeprecationAsset := ""
	for _, asset := range b.filteredAssets {
		usageAttempts++
		record, err := b.state.AssetUsage(asset.ID)
		if err != nil || record.State != DataStateCollected || record.Value == nil {
			continue
		}
		usageAvailable = true
		usageEvidence = record.Value.Evidence
		usageCollected++
		if record.Value.Deprecation.UnconfirmedCount <= 0 {
			continue
		}
		if firstDeprecationAsset == "" {
			firstDeprecationAsset = asset.ID
		}
	}
	unconfirmed := 0
	for _, asset := range b.filteredAssets {
		record, err := b.state.AssetUsage(asset.ID)
		if err != nil || record.State != DataStateCollected || record.Value == nil {
			continue
		}
		unconfirmed += record.Value.Deprecation.UnconfirmedCount
	}
	deprecationDrilldown := b.assetDrilldown(firstDeprecationAsset, "usage", "查看弃用待确认消费者的使用与共享页签")
	if !b.availability.usage {
		group.Metrics = append(group.Metrics, b.missingMetric("usage.deprecation-pending", "弃用待确认消费者数", "弃用流程中尚未确认的消费者数量。", "count", GovernanceStateNotCollected, "使用与共享演示域尚未初始化。", usageEvidence, usageSource, deprecationDrilldown))
	} else if !usageAvailable {
		group.Metrics = append(group.Metrics, b.missingMetric("usage.deprecation-pending", "弃用待确认消费者数", "弃用流程中尚未确认的消费者数量。", "count", GovernanceStateNotCollected, "筛选范围内的资产都没有可用的使用与共享记录。", usageEvidence, usageSource, deprecationDrilldown))
	} else {
		deprecationMetric := b.valueMetric("usage.deprecation-pending", "弃用待确认消费者数", "弃用流程中尚未确认的消费者数量；只统计已登记的弃用流程。", float64(unconfirmed), "count", usageEvidence, usageSource, deprecationDrilldown)
		deprecationMetric.Reason = fmt.Sprintf("已成功读取 %d / %d 张资产的使用与共享记录；未确认消费者需要在弃用流程中逐一确认。", usageCollected, usageAttempts)
		group.Metrics = append(group.Metrics, deprecationMetric)
	}
	return group
}

func (b *governanceBuilder) filteredProducts() []DataProduct {
	seen := make(map[string]bool, len(b.filteredAssets))
	products := make([]DataProduct, 0, len(b.filteredAssets))
	for _, asset := range b.filteredAssets {
		profile, ok := b.profiles[asset.ID]
		if !ok {
			continue
		}
		product := profile.DataProduct
		if strings.TrimSpace(product.ID) == "" || seen[product.ID] {
			continue
		}
		if b.query.Owner != "" && product.Owner != b.query.Owner {
			continue
		}
		if b.query.Environment != "" && product.Environment != b.query.Environment {
			continue
		}
		seen[product.ID] = true
		products = append(products, product)
	}
	return products
}

// ---------------------------------------------------------------------------
// 组 2：质量
// ---------------------------------------------------------------------------

func (b *governanceBuilder) buildQualityGroup() GovernanceGroup {
	group := GovernanceGroup{
		ID:          "quality",
		Label:       "质量",
		Description: "核心表质量规则覆盖率、失败规则数与未解决质量事故。",
		Note:        "覆盖率回答「多少核心表有规则」，不代表质量已经合格；失败规则只统计 fail 结果，事故数只统计未解决事故。",
	}
	coverage := b.state.QualityCoverageSnapshot()
	evidence := demoQualityEvidence("治理总览 · 质量覆盖率 · 按筛选条件组合")
	source := "质量域 · GET /api/v1/quality/coverage · buildQualityCoverage"
	drilldown := governanceDrilldownAssets("查看湖仓资产 · 质量页签")
	if !b.availability.quality {
		for _, spec := range []struct {
			id, label, description, unit string
		}{
			{"quality.rule-coverage", "核心表质量规则覆盖率", "有质量规则的核心表 ÷ 核心表数量。", "ratio"},
			{"quality.failed-rules", "失败规则数", "当前结果为 fail 的启用规则数量。", "count"},
			{"quality.incidents", "质量事故数", "当前未解决的质量事故数量。", "count"},
		} {
			group.Metrics = append(group.Metrics, b.missingMetric(spec.id, spec.label, spec.description, spec.unit, GovernanceStateNotCollected, "质量演示域尚未初始化。", evidence, source, drilldown))
		}
		return group
	}
	if len(b.filteredAssets) == 0 {
		reason := "筛选范围内没有核心表：质量覆盖率没有分母，不能显示为 0%。"
		for _, spec := range []struct {
			id, label, description, unit string
		}{
			{"quality.rule-coverage", "核心表质量规则覆盖率", "有质量规则的核心表 ÷ 核心表数量。", "ratio"},
			{"quality.failed-rules", "失败规则数", "当前结果为 fail 的启用规则数量。", "count"},
			{"quality.incidents", "质量事故数", "当前未解决的质量事故数量。", "count"},
		} {
			group.Metrics = append(group.Metrics, b.missingMetric(spec.id, spec.label, spec.description, spec.unit, GovernanceStateEmpty, reason, evidence, source, drilldown))
		}
		return group
	}

	qualities := make(map[string]AssetQuality, len(b.filteredAssets))
	for _, asset := range b.filteredAssets {
		quality, ok := b.state.AssetQualityByID(asset.ID)
		if ok {
			qualities[asset.ID] = quality
		}
	}
	if len(qualities) == 0 {
		reason := "筛选范围内的资产都没有质量域明细：未采集，不能当作没有规则或没有失败。"
		for _, spec := range []struct {
			id, label, description, unit string
		}{
			{"quality.rule-coverage", "核心表质量规则覆盖率", "有质量规则的核心表 ÷ 核心表数量。", "ratio"},
			{"quality.failed-rules", "失败规则数", "当前结果为 fail 的启用规则数量。", "count"},
			{"quality.incidents", "质量事故数", "当前未解决的质量事故数量。", "count"},
		} {
			group.Metrics = append(group.Metrics, b.missingMetric(spec.id, spec.label, spec.description, spec.unit, GovernanceStateNotCollected, reason, evidence, source, drilldown))
		}
		return group
	}

	coverage = buildQualityCoverage(b.filteredAssets, qualities, b.profiles)
	evidence = coverage.Evidence
	firstFailed := ""
	firstIncident := ""
	for _, asset := range b.filteredAssets {
		quality, ok := qualities[asset.ID]
		if !ok {
			continue
		}
		if firstFailed == "" && quality.Coverage.FailedRuleCount > 0 {
			firstFailed = asset.ID
		}
		if firstIncident == "" {
			for _, incident := range quality.Incidents {
				if incident.Status != QualityIncidentResolved {
					firstIncident = asset.ID
					break
				}
			}
		}
	}
	coverageMetric := b.ratioMetric(
		"quality.rule-coverage",
		"核心表质量规则覆盖率",
		"有质量规则的核心表 ÷ 核心表数量；没有规则不等于质量合格。",
		float64(coverage.TablesWithRules),
		float64(coverage.CoreTableTotal),
		evidence,
		source,
		b.assetDrilldown(firstFailed, "quality", "查看失败规则所在资产的质量页签"),
	)
	coverageMetric.Reason = coverage.CoverageFormula + "；缺失规则的表：" + governanceAssetList(coverage.AssetsWithoutRules)
	group.Metrics = append(group.Metrics, coverageMetric)

	failedMetric := b.valueMetric(
		"quality.failed-rules",
		"失败规则数",
		"当前结果为 fail 的启用规则数量；失败规则数不等于受影响数据量。",
		float64(coverage.FailedRuleCount),
		"count",
		evidence,
		source,
		b.assetDrilldown(firstFailed, "quality", "查看失败规则所在资产的质量页签"),
	)
	failedMetric.Reason = fmt.Sprintf("已执行规则 %d 条，其中通过 %d、告警 %d、失败 %d、未运行 %d。",
		coverage.EvaluatedRuleCount, coverage.PassingRuleCount, coverage.WarningRuleCount, coverage.FailedRuleCount, coverage.NotRunRuleCount)
	group.Metrics = append(group.Metrics, failedMetric)

	incidentMetric := b.valueMetric(
		"quality.incidents",
		"质量事故数",
		"当前未解决的质量事故数量（含未 Ack）。",
		float64(coverage.OpenIncidentCount),
		"count",
		evidence,
		source,
		b.assetDrilldown(firstIncident, "quality", "查看质量事故所在资产的质量页签"),
	)
	incidentMetric.Reason = fmt.Sprintf("其中未 Ack %d 起；受影响数据产品数 %d。",
		coverage.UnacknowledgedIncidentCount, coverage.AffectedProductCount)
	group.Metrics = append(group.Metrics, incidentMetric)
	return group
}

func governanceAssetList(gaps []QualityCoverageGap) string {
	if len(gaps) == 0 {
		return "无"
	}
	names := make([]string, 0, len(gaps))
	for _, gap := range gaps {
		names = append(names, gap.AssetName)
	}
	return strings.Join(names, "、")
}

// ---------------------------------------------------------------------------
// 组 3：敏感与访问
// ---------------------------------------------------------------------------

func (b *governanceBuilder) buildAccessGroup() GovernanceGroup {
	group := GovernanceGroup{
		ID:          "access",
		Label:       "敏感与访问",
		Description: "敏感资产分类覆盖率、行列策略覆盖率与窗口内被拒绝的访问记录。",
		Note:        "敏感分类覆盖只统计已采集且存在非低置信度分类的资产；行列策略覆盖只统计已强制（enforced）的行过滤或列脱敏。未采集与未配置严格分开。",
	}
	evidence := demoAccessEvidence("治理总览 · 敏感分类与行列策略 · 按筛选条件聚合")
	source := "权限与访问域 · GET /api/v1/assets/{id}/access · AssetAccess.PolicySummary"
	drilldown := governanceDrilldownAssets("查看湖仓资产 · 权限与访问页签")
	if !b.availability.access {
		for _, spec := range []struct {
			id, label, description, unit string
		}{
			{"access.sensitive-coverage", "敏感资产分类覆盖率", "已采集且存在非低置信度分类的资产 ÷ 核心表数量。", "ratio"},
			{"access.policy-coverage", "行列策略覆盖率", "已强制行过滤或列脱敏的资产 ÷ 核心表数量。", "ratio"},
			{"access.denied", "拒绝访问数", "窗口内 outcome=denied 的访问记录数量。", "count"},
		} {
			group.Metrics = append(group.Metrics, b.missingMetric(spec.id, spec.label, spec.description, spec.unit, GovernanceStateNotCollected, "权限与访问演示域尚未初始化。", evidence, source, drilldown))
		}
		return group
	}
	if len(b.filteredAssets) == 0 {
		reason := "筛选范围内没有核心表：覆盖率没有分母，不能显示为 0%。"
		group.Metrics = append(group.Metrics,
			b.missingMetric("access.sensitive-coverage", "敏感资产分类覆盖率", "已采集且存在非低置信度分类的资产 ÷ 核心表数量。", "ratio", GovernanceStateEmpty, reason, evidence, source, drilldown),
			b.missingMetric("access.policy-coverage", "行列策略覆盖率", "已强制行过滤或列脱敏的资产 ÷ 核心表数量。", "ratio", GovernanceStateEmpty, reason, evidence, source, drilldown),
			b.missingMetric("access.denied", "拒绝访问数", "窗口内 outcome=denied 的访问记录数量。", "count", GovernanceStateEmpty, reason, evidence, source, drilldown),
		)
		return group
	}

	classified := 0
	policyCovered := 0
	notCollectedClassification := 0
	notCollectedPolicy := 0
	firstNeedsClassification := ""
	firstNeedsPolicy := ""
	for _, asset := range b.filteredAssets {
		access, ok := b.state.AssetAccessByID(asset.ID)
		if !ok {
			notCollectedClassification++
			notCollectedPolicy++
			continue
		}
		evidence = access.Evidence
		if access.Sensitivity.State == DataStateCollected {
			confirmed := 0
			for _, item := range access.Sensitivity.Classifications {
				if !item.LowConfidence {
					confirmed++
				}
			}
			if confirmed > 0 {
				classified++
			} else if firstNeedsClassification == "" {
				firstNeedsClassification = asset.ID
			}
		} else {
			notCollectedClassification++
			if firstNeedsClassification == "" {
				firstNeedsClassification = asset.ID
			}
		}
		if access.Policies.RowFilters.State == PolicyNotCollected && access.Policies.ColumnMasks.State == PolicyNotCollected {
			notCollectedPolicy++
			if firstNeedsPolicy == "" {
				firstNeedsPolicy = asset.ID
			}
		} else {
			if access.Policies.RowFilters.Enforced || access.Policies.ColumnMasks.Enforced {
				policyCovered++
			} else if firstNeedsPolicy == "" {
				firstNeedsPolicy = asset.ID
			}
		}
	}

	denominator := float64(len(b.filteredAssets))
	classificationDrilldown := b.assetDrilldown(firstNeedsClassification, "access", "查看敏感分类覆盖缺口资产的权限与访问页签")
	policyDrilldown := b.assetDrilldown(firstNeedsPolicy, "access", "查看行列策略缺口资产的权限与访问页签")

	if notCollectedClassification == len(b.filteredAssets) {
		group.Metrics = append(group.Metrics, b.missingMetric("access.sensitive-coverage", "敏感资产分类覆盖率", "已采集且存在非低置信度分类的资产 ÷ 核心表数量。", "ratio", GovernanceStateNotCollected, "筛选范围内没有任何资产的敏感分类被采集：未采集不等于没有敏感字段。", evidence, source, classificationDrilldown))
	} else {
		metric := b.ratioMetric("access.sensitive-coverage", "敏感资产分类覆盖率", "已采集且存在非低置信度分类的资产 ÷ 核心表数量。", float64(classified), denominator, evidence, source, classificationDrilldown)
		metric.Reason = fmt.Sprintf("有分类结果的资产 %d / %d；其中 %d 个资产只有低置信度建议或未采集，未计入已覆盖。", classified, len(b.filteredAssets), notCollectedClassification)
		group.Metrics = append(group.Metrics, metric)
	}
	if notCollectedPolicy == len(b.filteredAssets) {
		group.Metrics = append(group.Metrics, b.missingMetric("access.policy-coverage", "行列策略覆盖率", "已强制行过滤或列脱敏的资产 ÷ 核心表数量。", "ratio", GovernanceStateNotCollected, "筛选范围内没有任何资产的行列策略被采集：未采集不等于未配置。", evidence, source, policyDrilldown))
	} else {
		metric := b.ratioMetric("access.policy-coverage", "行列策略覆盖率", "已强制行过滤或列脱敏的资产 ÷ 核心表数量。", float64(policyCovered), denominator, evidence, source, policyDrilldown)
		metric.Reason = fmt.Sprintf("已强制的资产 %d / %d；策略未采集的资产 %d 个，不计入已覆盖；已声明但未强制的策略也不计入。", policyCovered, len(b.filteredAssets), notCollectedPolicy)
		group.Metrics = append(group.Metrics, metric)
	}

	// 拒绝访问：按访问记录时间窗口统计。
	cutoff := b.now.Add(-b.query.Window.Duration())
	denied := 0
	recordUnavailable := 0
	firstDenied := ""
	for _, asset := range b.filteredAssets {
		records, err := b.state.AssetAccessRecords(asset.ID, AccessRecordFilter{
			Limit:   MaxAccessRecordsLimit,
			Outcome: AccessOutcomeDenied,
		})
		if err != nil || (records.State != DataStateCollected && records.State != DataStateEmpty) {
			recordUnavailable++
			continue
		}
		if records.State == DataStateCollected {
			evidence = records.Evidence
		}
		for _, record := range records.Items {
			if record.AccessedAt == nil || record.AccessedAt.Before(cutoff) || record.AccessedAt.After(b.now) {
				continue
			}
			denied++
			if firstDenied == "" {
				firstDenied = asset.ID
			}
		}
	}
	deniedDrilldown := b.assetDrilldown(firstDenied, "access", "查看被拒绝访问记录的权限与访问页签")
	if recordUnavailable == len(b.filteredAssets) {
		group.Metrics = append(group.Metrics, b.missingMetric("access.denied", "拒绝访问数", "窗口内 outcome=denied 的访问记录数量。", "count", GovernanceStateNotCollected, "筛选范围内没有任何资产的访问记录被采集：未采集不代表没有异常访问。", evidence, source, deniedDrilldown))
	} else {
		metric := b.valueMetric("access.denied", "拒绝访问数", "窗口内 outcome=denied 的访问记录数量；拒绝是策略生效或权限缺口的两面证据，需要逐条复核。", float64(denied), "count", evidence, source, deniedDrilldown)
		metric.Reason = fmt.Sprintf("统计窗口：%s；每张资产最多读取 %d 条拒绝记录。%d 张资产的访问记录不可用。", b.query.Window.Label(), MaxAccessRecordsLimit, recordUnavailable)
		group.Metrics = append(group.Metrics, metric)
	}
	return group
}

// ---------------------------------------------------------------------------
// 组 4：血缘与变更
// ---------------------------------------------------------------------------

func (b *governanceBuilder) buildLineageGroup() GovernanceGroup {
	group := GovernanceGroup{
		ID:          "lineage",
		Label:       "血缘与变更",
		Description: "血缘覆盖率、无下游资产数与待确认的 Schema 变更申请。",
		Note:        "血缘覆盖 = 至少有一条表级上下游边的核心表 ÷ 核心表；无下游包含被权限遮罩的下游（遮罩不等于没有）。变更待确认只统计 status=pending 的申请。",
	}
	evidence := demoLineageEvidence("治理总览 · 血缘覆盖率 · 按筛选条件组合")
	source := "血缘域 · GET /api/v1/assets/{id}/lineage · AssetLineageGraph"
	drilldown := governanceDrilldownAssets("查看湖仓资产 · 血缘页签")
	if !b.availability.lineage {
		for _, spec := range []struct {
			id, label, description, unit string
		}{
			{"lineage.coverage", "血缘覆盖率", "至少有一条表级上下游边的核心表 ÷ 核心表数量。", "ratio"},
			{"lineage.no-downstream", "无下游资产数", "没有任何下游表级消费者的核心表数量。", "count"},
			{"lineage.pending-changes", "变更待确认数", "status=pending 的 Schema 变更申请数量。", "count"},
		} {
			group.Metrics = append(group.Metrics, b.missingMetric(spec.id, spec.label, spec.description, spec.unit, GovernanceStateNotCollected, "血缘演示域尚未初始化。", evidence, source, drilldown))
		}
		return group
	}
	if len(b.filteredAssets) == 0 {
		reason := "筛选范围内没有核心表：覆盖率没有分母，不能显示为 0%。"
		for _, spec := range []struct {
			id, label, description, unit string
		}{
			{"lineage.coverage", "血缘覆盖率", "至少有一条表级上下游边的核心表 ÷ 核心表数量。", "ratio"},
			{"lineage.no-downstream", "无下游资产数", "没有任何下游表级消费者的核心表数量。", "count"},
			{"lineage.pending-changes", "变更待确认数", "status=pending 的 Schema 变更申请数量。", "count"},
		} {
			group.Metrics = append(group.Metrics, b.missingMetric(spec.id, spec.label, spec.description, spec.unit, GovernanceStateEmpty, reason, evidence, source, drilldown))
		}
		return group
	}

	covered := 0
	noDownstream := 0
	graphUnavailable := 0
	pending := 0
	pendingUnavailable := 0
	firstLineageAsset := ""
	firstNoDownstream := ""
	firstPending := ""
	for _, asset := range b.filteredAssets {
		graph, err := b.state.AssetLineageGraph(asset.ID, LineageRequest{Direction: LineageDirectionBoth, Depth: 1})
		if err != nil {
			graphUnavailable++
		} else {
			evidence = graph.Evidence
			if len(graph.Edges) > 0 {
				covered++
				if firstLineageAsset == "" {
					firstLineageAsset = asset.ID
				}
			}
			hasDownstream := false
			for _, edge := range graph.Edges {
				if edge.FromNodeID == asset.ID && edge.ToNodeID != asset.ID {
					hasDownstream = true
					break
				}
			}
			if !hasDownstream {
				noDownstream++
				if firstNoDownstream == "" {
					firstNoDownstream = asset.ID
				}
			}
		}
		schema, ok := b.state.AssetSchemaByID(asset.ID)
		if !ok || !schema.PendingRequests.Collected {
			pendingUnavailable++
			continue
		}
		for _, request := range schema.PendingRequests.Items {
			if request.Status == RequestPending {
				pending++
				if firstPending == "" {
					firstPending = asset.ID
				}
			}
		}
	}
	denominator := float64(len(b.filteredAssets))
	if graphUnavailable == len(b.filteredAssets) {
		group.Metrics = append(group.Metrics, b.missingMetric("lineage.coverage", "血缘覆盖率", "至少有一条表级上下游边的核心表 ÷ 核心表数量。", "ratio", GovernanceStateNotCollected, "筛选范围内没有任何资产的血缘图可用：未采集不等于没有血缘。", evidence, source, b.assetDrilldown("", "lineage", "查看湖仓资产 · 血缘页签")))
	} else {
		metric := b.ratioMetric("lineage.coverage", "血缘覆盖率", "至少有一条表级上下游边的核心表 ÷ 核心表数量。", float64(covered), denominator, evidence, source, b.assetDrilldown(firstLineageAsset, "lineage", "查看血缘覆盖资产的页签"))
		metric.Reason = fmt.Sprintf("有上下游边的资产 %d / %d；%d 个资产的血缘图不可用，不计入已覆盖。", covered, len(b.filteredAssets), graphUnavailable)
		group.Metrics = append(group.Metrics, metric)
	}
	noDownstreamMetric := func(state GovernanceMetricState, reason string) GovernanceMetric {
		return b.missingMetric("lineage.no-downstream", "无下游资产数", "没有任何下游表级消费者的核心表数量；被遮罩的下游也会被计入，遮罩不等于没有。", "count", state, reason, evidence, source, b.assetDrilldown(firstNoDownstream, "lineage", "查看无下游资产的血缘页签"))
	}
	if graphUnavailable == len(b.filteredAssets) {
		group.Metrics = append(group.Metrics, noDownstreamMetric(GovernanceStateNotCollected, "筛选范围内没有任何资产的血缘图可用：下游情况未知，不能显示为 0。"))
	} else {
		metric := b.valueMetric("lineage.no-downstream", "无下游资产数", "没有任何下游表级消费者的核心表数量；被遮罩的下游也会被计入，遮罩不等于没有。", float64(noDownstream), "count", evidence, source, b.assetDrilldown(firstNoDownstream, "lineage", "查看无下游资产的血缘页签"))
		metric.Reason = fmt.Sprintf("血缘图不可用 %d 个资产；它们的下游情况未知，不能算作无下游。", graphUnavailable)
		group.Metrics = append(group.Metrics, metric)
	}

	if pendingUnavailable == len(b.filteredAssets) {
		group.Metrics = append(group.Metrics, b.missingMetric("lineage.pending-changes", "变更待确认数", "status=pending 的 Schema 变更申请数量。", "count", GovernanceStateNotCollected, "筛选范围内没有任何资产的 Schema 变更区块被采集。", evidence, "Schema 域 · GET /api/v1/assets/{id}/schema · PendingRequests", b.assetDrilldown("", "schema", "查看湖仓资产 · Schema 页签")))
	} else {
		pendingMetric := b.valueMetric("lineage.pending-changes", "变更待确认数", "status=pending 的 Schema 变更申请数量；待确认不等于已批准或已执行。", float64(pending), "count", evidence, "Schema 域 · GET /api/v1/assets/{id}/schema · PendingRequests", b.assetDrilldown(firstPending, "schema", "查看待确认变更所在资产的 Schema 页签"))
		pendingMetric.Reason = fmt.Sprintf("%d 个资产的 Schema 变更区块不可用；它们的待确认数量未知，不能算作 0。", pendingUnavailable)
		group.Metrics = append(group.Metrics, pendingMetric)
	}
	return group
}

// ---------------------------------------------------------------------------
// 组 5：运行与查询
// ---------------------------------------------------------------------------

func (b *governanceBuilder) buildOperationsGroup() GovernanceGroup {
	group := GovernanceGroup{
		ID:          "operations",
		Label:       "运行与查询",
		Description: "窗口内失败 Run、慢查询数、SLO 违约数与未 Ack 事故数。",
		Note:        "失败 Run 与慢查询按所选时间窗口统计；SLO 与事故是当前状态口径，不按窗口过滤（避免旧告警被窗口隐藏）。",
	}

	// 失败 Run：逐链路调用运行域接口，再按时间窗口统计。
	runsEvidence := demoRunsEvidence("治理总览 · 失败 Run · 按链路聚合")
	runsSource := "运行域 · GET /api/v1/pipelines/{id}/runs · State.PipelineRuns"
	runsDrilldown := governanceDrilldownPipeline("", "runs", "查看数据链路 · 运行历史")
	failedRuns := 0
	runUnknown := 0
	firstFailedPipeline := ""
	cutoff := b.now.Add(-b.query.Window.Duration())
	if !b.availability.runs {
		group.Metrics = append(group.Metrics, b.missingMetric("runs.failed", "失败 Run", "窗口内 status=failed 的运行数量。", "count", GovernanceStateNotCollected, "运行历史演示域尚未初始化。", runsEvidence, runsSource, runsDrilldown))
	} else {
		for _, pipeline := range b.snapshot.Pipelines {
			collection, err := b.state.PipelineRuns(pipeline.ID, RunsQuery{Limit: MaxRunsLimit, Statuses: []RunStatus{RunStatusFailed}})
			if err != nil || collection.State != DataStateCollected {
				runUnknown++
				continue
			}
			runsEvidence = collection.Evidence
			for _, run := range collection.Items {
				at := run.FinishedAt
				if at == nil {
					at = run.StartedAt
				}
				if at == nil {
					continue
				}
				if at.Before(cutoff) || at.After(b.now) {
					continue
				}
				failedRuns++
				if firstFailedPipeline == "" {
					firstFailedPipeline = pipeline.ID
				}
			}
		}
		if firstFailedPipeline != "" {
			runsDrilldown = governanceDrilldownPipeline(firstFailedPipeline, "runs", "查看失败 Run 所在链路的运行历史")
		}
		if runUnknown == len(b.snapshot.Pipelines) {
			group.Metrics = append(group.Metrics, b.missingMetric("runs.failed", "失败 Run", "窗口内 status=failed 的运行数量。", "count", GovernanceStateNotCollected, "所有链路都没有可用的运行历史：未采集不等于没有失败运行。", runsEvidence, runsSource, runsDrilldown))
		} else {
			metric := b.valueMetric("runs.failed", "失败 Run", "窗口内 status=failed 的运行数量；每链路最多读取 50 条失败运行。", float64(failedRuns), "count", runsEvidence, runsSource, runsDrilldown)
			metric.Reason = fmt.Sprintf("统计窗口：%s；%d 条链路没有可用运行历史。", b.query.Window.Label(), runUnknown)
			group.Metrics = append(group.Metrics, metric)
		}
	}

	// 慢查询：查询排行榜的样本数（窗口内慢查询候选数）。
	queryWindow := QueryLeaderboardWindow(string(b.query.Window))
	queryWindowApplied := true
	if !queryWindow.Valid() {
		queryWindow = QueryLeaderboard7d
		queryWindowApplied = false
	}
	board := b.state.QueryLeaderboard(queryWindow)
	b.supportOverride["queries.slow"] = governanceFilterSupport{
		Window: queryWindowApplied,
		Reason: "查询排行榜按用户 / 角色 / Warehouse / Database 聚合，没有环境 / 数据域 / Owner 归集字段。",
	}
	slowMetric := func(state GovernanceMetricState, reason string) GovernanceMetric {
		return b.missingMetric("queries.slow", "慢查询榜单条目数", "排行榜窗口内按耗时排序的慢查询条目数（最多 10 条）；不是全部慢查询计数。", "count", state, reason, board.Slow.Evidence, "查询域 · GET /api/v1/queries/leaderboard · QueryLeaderboard.Slow.Items", governanceDrilldownObservability("queries", "查看运维观测 · 查询工作负载"))
	}
	if !b.availability.queries {
		group.Metrics = append(group.Metrics, slowMetric(GovernanceStateNotCollected, "查询历史演示域尚未初始化。"))
	} else {
		metric := b.valueMetric("queries.slow", "慢查询榜单条目数", "排行榜窗口内按耗时排序的慢查询条目数（最多 10 条）；不是全部慢查询计数。", float64(len(board.Slow.Items)), "count", board.Slow.Evidence, "查询域 · GET /api/v1/queries/leaderboard · QueryLeaderboard.Slow.Items", governanceDrilldownObservability("queries", "查看运维观测 · 查询工作负载"))
		metric.Reason = fmt.Sprintf("榜单返回 %d 条（窗口内可比较查询样本 %d 条）；%s", len(board.Slow.Items), board.Slow.SampleSize, board.Slow.Note)
		if !queryWindowApplied {
			metric.Reason += " 查询排行榜最长支持 7 天，本次按 7 天统计。"
		}
		if board.Slow.InsufficientSample {
			metric.Reason = fmt.Sprintf("%s（样本不足：%s）", metric.Reason, board.Slow.Reason)
		}
		group.Metrics = append(group.Metrics, metric)
	}

	// SLO 违约：SLI 状态为 breached 的数量。
	slis := b.state.SLIs()
	sliDrilldown := governanceDrilldownObservability("incidents", "查看运维观测 · 事故与 SLO")
	if slis.State != DataStateCollected {
		group.Metrics = append(group.Metrics, b.missingMetric("slo.violations", "SLO 违约数", "状态为 breached 的 SLI 数量。", "count", governanceStateFromDataState(slis.State), slis.Reason, slis.Evidence, "事故域 · GET /api/v1/slos · State.SLIs", sliDrilldown))
	} else {
		breached, atRisk, notCollected := 0, 0, 0
		for _, sli := range slis.Items {
			switch sli.Status {
			case SLIStatusBreached:
				breached++
			case SLIStatusAtRisk:
				atRisk++
			case SLIStatusNotCollected:
				notCollected++
			}
		}
		metric := b.valueMetric("slo.violations", "SLO 违约数", "状态为 breached 的 SLI 数量；SLI 使用各自定义窗口。", float64(breached), "count", slis.Evidence, "事故域 · GET /api/v1/slos · State.SLIs", sliDrilldown)
		metric.Reason = fmt.Sprintf("紧张 %d 条，未采集 %d 条；未采集的 SLI 不计入违约，也不代表达标。", atRisk, notCollected)
		group.Metrics = append(group.Metrics, metric)
	}

	// 未 Ack 事故：未解决且 Ack 状态为 pending。
	incidents := b.state.IncidentSummaries()
	incidentDrilldown := governanceDrilldownObservability("incidents", "查看运维观测 · 事故与 SLO")
	if !b.availability.incidents {
		group.Metrics = append(group.Metrics, b.missingMetric("incidents.unacked", "未 Ack 事故数", "未解决且没有 Ack 记录的事故数量。", "count", GovernanceStateNotCollected, "事故演示域尚未初始化。", demoIncidentEvidence("治理总览 · 未 Ack 事故"), "事故域 · GET /api/v1/incidents · State.IncidentSummaries", incidentDrilldown))
	} else {
		filtered := make([]IncidentSummary, 0, len(incidents))
		for _, incident := range incidents {
			if b.query.Owner != "" && incident.Owner != b.query.Owner {
				continue
			}
			filtered = append(filtered, incident)
		}
		unacked := 0
		evidence := demoIncidentEvidence("治理总览 · 未 Ack 事故 · 当前状态")
		firstIncident := ""
		for _, incident := range filtered {
			if incident.Ack.Acknowledged || incident.Status == IncidentStatusResolved {
				continue
			}
			unacked++
			if firstIncident == "" {
				firstIncident = incident.ID
			}
		}
		if len(filtered) > 0 {
			evidence = filtered[0].Evidence
		}
		if firstIncident != "" {
			incidentDrilldown = GovernanceDrilldown{Page: governancePageObservability, Label: "查看未 Ack 事故清单", Params: governanceParams("qtab", "incidents")}
		}
		if len(filtered) == 0 && len(incidents) > 0 {
			group.Metrics = append(group.Metrics, b.missingMetric("incidents.unacked", "未 Ack 事故数", "未解决且没有 Ack 记录的事故数量。", "count", GovernanceStateEmpty, "当前 Owner 筛选下没有事故记录：空集合不代表事故已清零。", evidence, "事故域 · GET /api/v1/incidents · State.IncidentSummaries", incidentDrilldown))
		} else {
			metric := b.valueMetric("incidents.unacked", "未 Ack 事故数", "未解决且没有 Ack 记录的事故数量；Ack 只登记在本地控制面，不回写外部告警系统。", float64(unacked), "count", evidence, "事故域 · GET /api/v1/incidents · State.IncidentSummaries", incidentDrilldown)
			metric.Reason = fmt.Sprintf("当前状态口径：共 %d 起事故（筛选后），其中未解决且未 Ack %d 起。", len(filtered), unacked)
			group.Metrics = append(group.Metrics, metric)
		}
	}
	return group
}

// ---------------------------------------------------------------------------
// 组 6：存储与维护
// ---------------------------------------------------------------------------

func (b *governanceBuilder) buildStorageGroup() GovernanceGroup {
	group := GovernanceGroup{
		ID:          "storage",
		Label:       "存储与维护",
		Description: "小文件热点、统计信息过期、快照保留风险与可清理存储字节。",
		Note:        "小文件热点 = 表的小文件比例超过该表告警阈值；统计信息过期与保留风险直接取自快照域的 StatisticsStale 与 Expiring 判定。视图资产没有物理布局时会显示未采集，而不是 0。",
	}
	evidence := demoSnapshotEvidence("治理总览 · 快照文件健康 · 按筛选条件组合")
	source := "快照与维护域 · GET /api/v1/assets/{id}/snapshots · SnapshotDetail.FileHealth / Metadata / Retention"
	drilldown := governanceDrilldownAssets("查看湖仓资产 · 快照与维护页签")
	if !b.availability.snapshots {
		for _, spec := range []struct {
			id, label, description, unit string
		}{
			{"storage.small-files", "小文件热点表数", "小文件比例超过告警阈值的表数量。", "count"},
			{"storage.stale-stats", "统计信息过期表数", "统计信息年龄超过阈值的表数量。", "count"},
			{"storage.retention-risk", "快照保留风险表数", "存在即将超出保留窗口快照的表数量。", "count"},
			{"storage.reclaimable", "可清理存储字节", "孤立文件与悬空 Delete 文件的字节合计。", "bytes"},
		} {
			group.Metrics = append(group.Metrics, b.missingMetric(spec.id, spec.label, spec.description, spec.unit, GovernanceStateNotCollected, "快照与维护演示域尚未初始化。", evidence, source, drilldown))
		}
		return group
	}
	if len(b.filteredAssets) == 0 {
		reason := "筛选范围内没有核心表：没有可统计的快照文件指标。"
		for _, spec := range []struct {
			id, label, description, unit string
		}{
			{"storage.small-files", "小文件热点表数", "小文件比例超过告警阈值的表数量。", "count"},
			{"storage.stale-stats", "统计信息过期表数", "统计信息年龄超过阈值的表数量。", "count"},
			{"storage.retention-risk", "快照保留风险表数", "存在即将超出保留窗口快照的表数量。", "count"},
			{"storage.reclaimable", "可清理存储字节", "孤立文件与悬空 Delete 文件的字节合计。", "bytes"},
		} {
			group.Metrics = append(group.Metrics, b.missingMetric(spec.id, spec.label, spec.description, spec.unit, GovernanceStateEmpty, reason, evidence, source, drilldown))
		}
		return group
	}

	smallFiles := 0
	staleStats := 0
	retentionRisk := 0
	reclaimable := int64(0)
	fileAvailable := 0
	metadataAvailable := 0
	retentionAvailable := 0
	firstSmallFile := ""
	firstStale := ""
	firstRetention := ""
	for _, asset := range b.filteredAssets {
		detail, err := b.state.AssetSnapshots(asset.ID, MinSnapshotsLimit)
		if err != nil {
			continue
		}
		if detail.FileHealth.Available() {
			fileAvailable++
			evidence = detail.FileHealth.Evidence
			files := detail.FileHealth.Value
			if files.SmallFileRatioWarnThreshold > 0 && files.SmallFileRatio > files.SmallFileRatioWarnThreshold {
				smallFiles++
				if firstSmallFile == "" {
					firstSmallFile = asset.ID
				}
			}
			reclaimable += files.ReclaimableBytes
		}
		if detail.Metadata.Available() {
			metadataAvailable++
			if detail.Metadata.Value.StatisticsStale {
				staleStats++
				if firstStale == "" {
					firstStale = asset.ID
				}
			}
		}
		if detail.Retention.Available() {
			retentionAvailable++
			if len(detail.Retention.Value.Expiring) > 0 {
				retentionRisk++
				if firstRetention == "" {
					firstRetention = asset.ID
				}
			}
		}
	}
	total := len(b.filteredAssets)
	if fileAvailable == 0 {
		group.Metrics = append(group.Metrics,
			b.missingMetric("storage.small-files", "小文件热点表数", "小文件比例超过告警阈值的表数量。", "count", GovernanceStateNotCollected, "筛选范围内没有任何表具备物理文件布局（视图资产）：未采集，不能当作没有小文件。", evidence, source, drilldown),
			b.missingMetric("storage.reclaimable", "可清理存储字节", "孤立文件与悬空 Delete 文件的字节合计。", "bytes", GovernanceStateNotCollected, "筛选范围内没有任何表的文件清单可读：未采集，不能当作 0 字节。", evidence, source, drilldown),
		)
	} else {
		smallMetric := b.valueMetric("storage.small-files", "小文件热点表数", "小文件比例超过该表告警阈值的表数量。", float64(smallFiles), "count", evidence, source, b.assetDrilldown(firstSmallFile, "snapshots", "查看小文件热点表的快照与维护页签"))
		smallMetric.Reason = fmt.Sprintf("可统计文件的表 %d / %d；%d 张表没有物理布局或文件健康未采集。", fileAvailable, total, total-fileAvailable)
		group.Metrics = append(group.Metrics, smallMetric)
		reclaimMetric := b.valueMetric("storage.reclaimable", "可清理存储字节", "孤立文件与悬空 Delete 文件的字节合计；不等于可以立即删除的空间。", float64(reclaimable), "bytes", evidence, source, b.assetDrilldown(firstSmallFile, "snapshots", "查看可清理字节的快照与维护页签"))
		reclaimMetric.Reason = fmt.Sprintf("按 %d 张具备文件清单的表求和；清理需要人工审批（路线图 12.3）。", fileAvailable)
		group.Metrics = append(group.Metrics, reclaimMetric)
	}
	if metadataAvailable == 0 {
		group.Metrics = append(group.Metrics, b.missingMetric("storage.stale-stats", "统计信息过期表数", "统计信息年龄超过阈值的表数量。", "count", GovernanceStateNotCollected, "筛选范围内没有任何表的统计信息状态可读：未采集，不能当作统计信息新鲜。", evidence, source, drilldown))
	} else {
		metric := b.valueMetric("storage.stale-stats", "统计信息过期表数", "统计信息年龄超过阈值的表数量。", float64(staleStats), "count", evidence, source, b.assetDrilldown(firstStale, "snapshots", "查看统计信息过期表的快照与维护页签"))
		metric.Reason = fmt.Sprintf("可读统计信息状态的表 %d / %d。", metadataAvailable, total)
		group.Metrics = append(group.Metrics, metric)
	}
	if retentionAvailable == 0 {
		group.Metrics = append(group.Metrics, b.missingMetric("storage.retention-risk", "快照保留风险表数", "存在即将超出保留窗口快照的表数量。", "count", GovernanceStateNotCollected, "筛选范围内没有任何表的保留策略可读：未采集，不能当作没有保留风险。", evidence, source, drilldown))
	} else {
		metric := b.valueMetric("storage.retention-risk", "快照保留风险表数", "存在即将超出保留窗口快照的表数量。", float64(retentionRisk), "count", evidence, source, b.assetDrilldown(firstRetention, "snapshots", "查看保留风险表的快照与维护页签"))
		metric.Reason = fmt.Sprintf("可读保留策略的表 %d / %d；保留风险不等于已过期。", retentionAvailable, total)
		group.Metrics = append(group.Metrics, metric)
	}
	return group
}

// ---------------------------------------------------------------------------
// 组 7：成本
// ---------------------------------------------------------------------------

func (b *governanceBuilder) buildCostsGroup() GovernanceGroup {
	group := GovernanceGroup{
		ID:          "costs",
		Label:       "成本",
		Description: "当前成本（实际账单 / 估算 / 预测分列）、预算消耗与规则判定的异常贡献者。",
		Note:        "三种口径分别列示，禁止相加；演示成本不是真实账单。实际账单最长延迟 72 小时，窗口内没有记录时返回空集合而不是 0。",
	}
	records, budgets, ok := b.state.governanceCostData()
	if !ok {
		for _, spec := range []struct {
			id, label, description, unit string
		}{
			{"costs.actual-billing", "当前成本 · 实际账单", "选定窗口内 actual-billing 口径的成本金额。", "CNY"},
			{"costs.estimate", "当前成本 · 估算", "选定窗口内 estimate 口径的成本金额。", "CNY"},
			{"costs.forecast", "预测成本", "未来 30 天 forecast 口径的成本金额。", "CNY"},
			{"costs.budget", "预算消耗（最高进度）", "命中预算的最高估算消耗进度。", "ratio"},
			{"costs.anomalies", "异常贡献者", "规则判定且样本充足的异常数量与贡献者。", "count"},
		} {
			group.Metrics = append(group.Metrics, b.missingMetric(spec.id, spec.label, spec.description, spec.unit, GovernanceStateNotCollected, "成本演示域尚未初始化。", demoCostEvidence("治理总览 · 成本域未初始化"), "成本域 · GET /api/v1/costs", governanceDrilldownInfrastructure("costs", "查看计算与存储 · 成本与预算")))
		}
		return group
	}
	filtered := make([]CostRecord, 0, len(records))
	for _, record := range records {
		if b.query.Environment != "" && record.Attribution.Environment != b.query.Environment {
			continue
		}
		if b.query.Domain != "" && record.Attribution.Domain != b.query.Domain {
			continue
		}
		if b.query.Owner != "" && record.Attribution.Owner != b.query.Owner {
			continue
		}
		filtered = append(filtered, record)
	}
	names := costNameIndex(b.snapshot)
	windowFrom := b.now.Add(-b.query.Window.Duration())
	drilldown := governanceDrilldownInfrastructure("costs", "查看计算与存储 · 成本与预算")

	costMetric := func(id, label, description string, query CostQuery, basis CostBasisKind) GovernanceMetric {
		summary := buildCostSummary(filtered, query, names)
		source := "成本域 · GET /api/v1/costs · buildCostSummary"
		if summary.RecordCount == 0 {
			return b.missingMetric(id, label, description, "CNY", GovernanceStateEmpty, fmt.Sprintf("窗口 %s 内没有 %s 口径的成本记录；空集合不代表成本为 0。", summary.WindowLabel, CostBasisLabel(basis)), summary.Evidence, source, drilldown)
		}
		var amount float64
		found := false
		for _, slice := range summary.Totals {
			if slice.Basis == basis {
				amount = slice.Amount
				found = true
				break
			}
		}
		if !found {
			return b.missingMetric(id, label, description, "CNY", GovernanceStateNotCollected, "成本汇总没有返回该口径的金额切片。", summary.Evidence, source, drilldown)
		}
		metric := b.valueMetric(id, label, description, amount, "CNY", summary.Evidence, source, drilldown)
		metric.Reason = fmt.Sprintf("%s · %s；%s", summary.WindowLabel, CostBasisLabel(basis), summary.DelayNote)
		return metric
	}

	group.Metrics = append(group.Metrics,
		costMetric("costs.actual-billing", "当前成本 · 实际账单", "选定窗口内 actual-billing 口径的成本金额；真实账单最长延迟 72 小时，演示数据不是账单。", CostQuery{From: windowFrom, To: b.now, GroupBy: CostGroupByCategory, Basis: CostBasisFilterActualBilling}, CostBasisActualBilling),
		costMetric("costs.estimate", "当前成本 · 估算", "选定窗口内 estimate 口径的成本金额；估算不是账单，不能与实际账单相加。", CostQuery{From: windowFrom, To: b.now, GroupBy: CostGroupByCategory, Basis: CostBasisFilterEstimate}, CostBasisEstimate),
	)
	forecastQuery, forecastErr := ParseCostQuery("", "", string(CostGroupByCategory), string(CostBasisFilterForecast), b.now)
	if forecastErr != nil {
		group.Metrics = append(group.Metrics, b.missingMetric("costs.forecast", "预测成本", "未来 30 天 forecast 口径的成本金额。", "CNY", GovernanceStateCollectionFailed, forecastErr.Error(), demoCostEvidence("治理总览 · 预测成本查询失败"), "成本域 · GET /api/v1/costs · ParseCostQuery", drilldown))
	} else {
		group.Metrics = append(group.Metrics, costMetric("costs.forecast", "预测成本", "未来 30 天 forecast 口径的成本金额；按最近趋势线性外推，不是观测值，也不是账单。", forecastQuery, CostBasisForecast))
	}

	// 预算：只命中作用域与筛选一致的预算，不把项目 / 全局预算摊到某个数据域。
	matchingBudgets := make([]Budget, 0, len(budgets))
	for _, budget := range budgets {
		if b.query.Environment != "" && !(budget.Scope == BudgetScopeEnvironment && budget.ScopeValue == b.query.Environment) {
			continue
		}
		if b.query.Domain != "" && !(budget.Scope == BudgetScopeDomain && budget.ScopeValue == b.query.Domain) {
			continue
		}
		if b.query.Owner != "" && !(budget.Scope == BudgetScopeOwner && budget.ScopeValue == b.query.Owner) {
			continue
		}
		matchingBudgets = append(matchingBudgets, budget)
	}
	budgetEvidence := demoCostEvidence("治理总览 · 预算 · 滚动 30 天周期")
	budgetSource := "成本域 · GET /api/v1/costs/budgets · Budget.ProgressEstimate"
	if len(matchingBudgets) == 0 {
		reason := "当前筛选范围内没有预算定义：预算按作用域登记，不能把项目 / 全局预算摊到某个环境、数据域或 Owner。"
		group.Metrics = append(group.Metrics, b.missingMetric("costs.budget", "预算消耗（最高进度）", "命中预算的最高估算消耗进度。", "ratio", GovernanceStateEmpty, reason, budgetEvidence, budgetSource, drilldown))
	} else {
		worst := matchingBudgets[0]
		for _, budget := range matchingBudgets[1:] {
			if budget.ProgressEstimate > worst.ProgressEstimate {
				worst = budget
			}
		}
		budgetEvidence = worst.Evidence
		contributors := make([]GovernanceContributor, 0, len(matchingBudgets))
		sort.SliceStable(matchingBudgets, func(i, j int) bool {
			return matchingBudgets[i].ProgressEstimate > matchingBudgets[j].ProgressEstimate
		})
		for _, budget := range matchingBudgets {
			limit := budget.LimitAmount
			amount := budget.ConsumedEstimate
			share := budget.ProgressEstimate
			contributors = append(contributors, GovernanceContributor{
				Label:     budget.Name,
				Dimension: string(budget.Scope),
				Amount:    governanceFloat(amount),
				Share:     governanceFloat(share),
				Currency:  budget.Currency,
				Note:      fmt.Sprintf("%s · 限额 %.2f · %s", budget.StatusLabel, limit, budget.ScopeLabel),
			})
		}
		metric := b.metric(GovernanceMetric{
			ID:           "costs.budget",
			Label:        "预算消耗（最高进度）",
			Description:  "命中预算的最高估算消耗进度；预算周期为滚动 30 天，不随治理窗口调整。",
			Value:        governanceFloat(worst.ProgressEstimate),
			Unit:         "percent",
			Display:      fmt.Sprintf("%s · %s", worst.Name, worst.StatusLabel),
			State:        GovernanceStateCollected,
			Reason:       fmt.Sprintf("预算按作用域分别统计，不与其它预算相加；命中 %d 个预算。", len(matchingBudgets)),
			Evidence:     budgetEvidence,
			Source:       budgetSource,
			Drilldown:    drilldown,
			Contributors: contributors,
		})
		group.Metrics = append(group.Metrics, metric)
	}

	// 异常贡献者：先按筛选条件过滤成本记录，再交给成本域规则判定。
	costWindow := CostWindow(b.query.Window)
	anomalies := buildCostAnomalies(filtered, costWindow, b.now, names)
	anomalyEvidence := demoCostEvidence("治理总览 · 成本异常 · " + costWindow.Label())
	anomalySource := "成本域 · GET /api/v1/costs/anomalies · buildCostAnomalies"
	if len(anomalies) == 0 {
		group.Metrics = append(group.Metrics, b.missingMetric("costs.anomalies", "异常贡献者", "规则判定且样本充足的异常数量与贡献者。", "count", GovernanceStateEmpty, fmt.Sprintf("窗口 %s 内没有命中成本异常规则：不等于没有成本风险。", costWindow.Label()), anomalyEvidence, anomalySource, drilldown))
	} else {
		sufficient := 0
		insufficient := 0
		contributors := make([]GovernanceContributor, 0)
		first := anomalies[0]
		for _, anomaly := range anomalies {
			if !anomaly.SampleSufficient {
				insufficient++
				continue
			}
			sufficient++
			anomalyEvidence = anomaly.Evidence
			first = anomaly
			for _, contributor := range anomaly.Contributors {
				if contributor.Delta <= 0 {
					continue
				}
				contributors = append(contributors, GovernanceContributor{
					Label:     fmt.Sprintf("%s · %s", anomaly.CategoryLabel, contributor.Label),
					Dimension: string(contributor.Dimension),
					Amount:    governanceFloat(contributor.Delta),
					Share:     governanceFloat(contributor.Share),
					Currency:  contributor.Currency,
					Note:      fmt.Sprintf("%s 口径 · 增额 %.2f", anomaly.BasisLabel, contributor.Delta),
				})
			}
		}
		sort.SliceStable(contributors, func(i, j int) bool {
			left, right := 0.0, 0.0
			if contributors[i].Share != nil {
				left = *contributors[i].Share
			}
			if contributors[j].Share != nil {
				right = *contributors[j].Share
			}
			return left > right
		})
		if len(contributors) > 5 {
			contributors = contributors[:5]
		}
		if sufficient == 0 {
			group.Metrics = append(group.Metrics, b.missingMetric("costs.anomalies", "异常贡献者", "规则判定且样本充足的异常数量与贡献者。", "count", GovernanceStateInsufficientSamples, fmt.Sprintf("窗口内只有 %d 条样本不足的观察项：不生成异常贡献结论。", insufficient), first.Evidence, anomalySource, drilldown))
		} else {
			metric := b.metric(GovernanceMetric{
				ID:           "costs.anomalies",
				Label:        "异常贡献者",
				Description:  "规则判定且样本充足的异常数量，贡献者按正向增额占比排序；不是机器学习结论。",
				Value:        governanceInt(sufficient),
				Unit:         "count",
				State:        GovernanceStateCollected,
				Reason:       fmt.Sprintf("规则判定异常 %d 条，另有 %d 条样本不足观察项未计入；异常规则为环比上升 ≥25%%、增额 ≥¥500、样本 ≥7 天。", sufficient, insufficient),
				Evidence:     anomalyEvidence,
				Source:       anomalySource,
				Drilldown:    drilldown,
				Contributors: contributors,
			})
			group.Metrics = append(group.Metrics, metric)
		}
	}
	return group
}

// ---------------------------------------------------------------------------
// 组 8：交付与恢复
// ---------------------------------------------------------------------------

func (b *governanceBuilder) buildDeliveryGroup() GovernanceGroup {
	group := GovernanceGroup{
		ID:          "delivery",
		Label:       "交付与恢复",
		Description: "窗口内部署、已应用未验证、配置漂移，以及 RPO / RTO、复制、不可变备份、Failover 与恢复演练。",
		Note:        "已应用未验证与配置漂移直接取自部署域三状态与漂移判定；恢复域指标为当前状态口径，演练结果保留未通过验证项。",
	}

	deployments := make([]DeploymentSummary, 0)
	deploymentsAvailable := 0
	deploymentEvidence := demoDeploymentEvidence("治理总览 · 部署与漂移 · 按筛选条件组合")
	deploymentSource := "部署域 · GET /api/v1/pipelines/{id}/deployments · DeploymentSummary"
	firstIssuePipeline := ""
	cutoff := b.now.Add(-b.query.Window.Duration())
	if b.availability.deployments {
		for _, pipeline := range b.snapshot.Pipelines {
			collection, err := b.state.PipelineDeployments(pipeline.ID, MaxDeploymentLimit)
			if err != nil || collection.State == DataStateNotCollected || collection.State == DataStateNotConnected {
				continue
			}
			deploymentsAvailable++
			if collection.State == DataStateCollected {
				deploymentEvidence = collection.Evidence
			}
			for _, deployment := range collection.Items {
				if deployment.DeployedAt == nil || deployment.DeployedAt.Before(cutoff) || deployment.DeployedAt.After(b.now) {
					continue
				}
				if b.query.Environment != "" && string(deployment.Environment) != b.query.Environment {
					continue
				}
				if b.query.Domain != "" {
					asset, ok := b.assetByID[deployment.AssetID]
					if !ok || asset.Owner != b.query.Domain {
						continue
					}
				}
				deployments = append(deployments, deployment)
				if firstIssuePipeline == "" && (deployment.Status.AppliedNotVerified || deployment.DriftDetected) {
					firstIssuePipeline = pipeline.ID
				}
			}
		}
	}
	drilldown := governanceDrilldownPipeline(firstIssuePipeline, "deployments", "查看数据链路 · 部署版本")
	missingDeployment := func(id, label, description string, state GovernanceMetricState, reason string) GovernanceMetric {
		return b.missingMetric(id, label, description, "count", state, reason, deploymentEvidence, deploymentSource, drilldown)
	}
	if !b.availability.deployments {
		group.Metrics = append(group.Metrics,
			missingDeployment("deployments.recent", "最近部署数", "窗口内的部署记录数量。", GovernanceStateNotCollected, "部署演示域尚未初始化。"),
			missingDeployment("deployments.applied-unverified", "已应用未验证部署数", "状态为已应用但未验证的部署数量。", GovernanceStateNotCollected, "部署演示域尚未初始化。"),
			missingDeployment("deployments.drift", "配置漂移数", "配置漂移已确认的部署数量。", GovernanceStateNotCollected, "部署演示域尚未初始化。"),
		)
	} else if len(deployments) == 0 {
		reason := fmt.Sprintf("窗口 %s 内没有部署记录：空集合不代表没有部署历史，也不代表配置没有漂移。", b.query.Window.Label())
		group.Metrics = append(group.Metrics,
			missingDeployment("deployments.recent", "最近部署数", "窗口内的部署记录数量。", GovernanceStateEmpty, reason),
			missingDeployment("deployments.applied-unverified", "已应用未验证部署数", "状态为已应用但未验证的部署数量。", GovernanceStateEmpty, reason),
			missingDeployment("deployments.drift", "配置漂移数", "配置漂移已确认的部署数量。", GovernanceStateEmpty, reason),
		)
	} else {
		appliedNotVerified, drifted := 0, 0
		for _, deployment := range deployments {
			if deployment.Status.AppliedNotVerified {
				appliedNotVerified++
			}
			if deployment.DriftDetected {
				drifted++
			}
		}
		recent := b.valueMetric("deployments.recent", "最近部署数", "窗口内的部署记录数量。", float64(len(deployments)), "count", deploymentEvidence, deploymentSource, drilldown)
		recent.Reason = fmt.Sprintf("统计窗口：%s；%d 条链路有可读部署历史。", b.query.Window.Label(), deploymentsAvailable)
		group.Metrics = append(group.Metrics, recent)
		unverified := b.valueMetric("deployments.applied-unverified", "已应用未验证部署数", "已应用但未验证的部署数量；已应用不等于已验证。", float64(appliedNotVerified), "count", deploymentEvidence, deploymentSource, drilldown)
		unverified.Reason = "验证需要独立运行证据；未验证的部署不能显示成已验证。"
		group.Metrics = append(group.Metrics, unverified)
		drift := b.valueMetric("deployments.drift", "配置漂移数", "控制面定义与实际运行值不一致的部署数量。", float64(drifted), "count", deploymentEvidence, deploymentSource, drilldown)
		drift.Reason = "漂移只比较已采集的实际运行值；未采集不等于一致。"
		group.Metrics = append(group.Metrics, drift)
	}

	// 恢复域：RPO / RTO、复制、不可变、Failover、最近演练。
	overview := b.state.RecoveryOverview()
	recoveryDrilldown := governanceDrilldownObservability("recovery", "查看运维观测 · 恢复与容灾")
	missingRecovery := func(id, label, description, unit string, state GovernanceMetricState, reason string, evidence EvidenceMeta, source string) GovernanceMetric {
		return b.missingMetric(id, label, description, unit, state, reason, evidence, source, recoveryDrilldown)
	}
	if overview.State != DataStateCollected || overview.Value == nil {
		reason := overview.Reason
		if strings.TrimSpace(reason) == "" {
			reason = "恢复与容灾概览不可用：无法给出 RPO / RTO、复制、不可变与 Failover 结论。"
		}
		recoveryState := governanceStateFromDataState(overview.State)
		group.Metrics = append(group.Metrics,
			missingRecovery("recovery.objectives", "RPO / RTO 违约数", "RPO 或 RTO 判定为 breached 的恢复目标数量。", "count", recoveryState, reason, overview.Evidence, "恢复域 · GET /api/v1/recovery · RecoveryObjectives"),
			missingRecovery("recovery.replication", "复制异常数", "复制状态为延迟增长或失败的复制目标数量。", "count", recoveryState, reason, overview.Evidence, "恢复域 · GET /api/v1/recovery · ReplicationState"),
			missingRecovery("recovery.immutability", "不可变备份未验证数", "未启用或未验证的不可变备份状态数量。", "count", recoveryState, reason, overview.Evidence, "恢复域 · GET /api/v1/recovery · ImmutabilityCoverage"),
			missingRecovery("recovery.failover", "已切换容灾单元数", "当前处于已切换未切回状态的容灾单元数量。", "count", recoveryState, reason, overview.Evidence, "恢复域 · GET /api/v1/recovery · FailoverCoverage"),
			missingRecovery("recovery.last-drill", "最近恢复演练未通过验证项", "最近一次已完成恢复演练中未通过的验证项数量。", "count", recoveryState, reason, overview.Evidence, "恢复域 · GET /api/v1/recovery/drills · RecoveryDrill.VerificationFailed"),
		)
		return group
	}

	recovery := overview.Value
	if block := recovery.Objectives; block.Available() {
		violations, unmeasured := 0, 0
		for _, objective := range block.Value.Objectives {
			if objective.RPOVerdict == RecoveryVerdictBreached || objective.RTOVerdict == RecoveryVerdictBreached {
				violations++
			}
			if objective.RPOVerdict == RecoveryVerdictNotMeasured || objective.RTOVerdict == RecoveryVerdictNotMeasured {
				unmeasured++
			}
		}
		metric := b.valueMetric("recovery.objectives", "RPO / RTO 违约数", "RPO 或 RTO 判定为 breached 的恢复目标数量。", float64(violations), "count", block.Evidence, "恢复域 · GET /api/v1/recovery · RecoveryObjectives", recoveryDrilldown)
		metric.Reason = fmt.Sprintf("共 %d 个恢复目标，其中未测量 %d 个；未测量不等于达标。", len(block.Value.Objectives), unmeasured)
		group.Metrics = append(group.Metrics, metric)
	} else {
		group.Metrics = append(group.Metrics, missingRecovery("recovery.objectives", "RPO / RTO 违约数", "RPO 或 RTO 判定为 breached 的恢复目标数量。", "count", GovernanceStateNotCollected, block.Reason, block.Evidence, "恢复域 · GET /api/v1/recovery · RecoveryObjectives"))
	}
	if block := recovery.Replication; block.Available() {
		issues := 0
		for _, target := range block.Value.Targets {
			if target.Status.NeedsAttention() {
				issues++
			}
		}
		metric := b.valueMetric("recovery.replication", "复制异常数", "复制状态为延迟增长或失败的复制目标数量。", float64(issues), "count", block.Evidence, "恢复域 · GET /api/v1/recovery · ReplicationState", recoveryDrilldown)
		metric.Reason = fmt.Sprintf("共 %d 个复制目标；未配置与未采集不计入异常，也不代表复制正常。", len(block.Value.Targets))
		group.Metrics = append(group.Metrics, metric)
	} else {
		group.Metrics = append(group.Metrics, missingRecovery("recovery.replication", "复制异常数", "复制状态为延迟增长或失败的复制目标数量。", "count", GovernanceStateNotCollected, block.Reason, block.Evidence, "恢复域 · GET /api/v1/recovery · ReplicationState"))
	}
	if block := recovery.Immutability; block.Available() {
		unverified := 0
		for _, state := range block.Value.States {
			if !state.Verified {
				unverified++
			}
		}
		metric := b.valueMetric("recovery.immutability", "不可变备份未验证数", "未启用或未验证的不可变备份状态数量。", float64(unverified), "count", block.Evidence, "恢复域 · GET /api/v1/recovery · ImmutabilityCoverage", recoveryDrilldown)
		metric.Reason = fmt.Sprintf("共 %d 项不可变备份状态；未启用与未验证都按风险展示。", len(block.Value.States))
		group.Metrics = append(group.Metrics, metric)
	} else {
		group.Metrics = append(group.Metrics, missingRecovery("recovery.immutability", "不可变备份未验证数", "未启用或未验证的不可变备份状态数量。", "count", GovernanceStateNotCollected, block.Reason, block.Evidence, "恢复域 · GET /api/v1/recovery · ImmutabilityCoverage"))
	}
	if block := recovery.Failover; block.Available() {
		failedOver := 0
		statuses := make([]string, 0, len(block.Value.States))
		for _, state := range block.Value.States {
			if state.Status == FailoverFailedOver {
				failedOver++
			}
			statuses = append(statuses, state.Name+"："+state.StatusLabel)
		}
		metric := b.valueMetric("recovery.failover", "已切换容灾单元数", "当前处于已切换未切回状态的容灾单元数量。", float64(failedOver), "count", block.Evidence, "恢复域 · GET /api/v1/recovery · FailoverCoverage", recoveryDrilldown)
		metric.Display = strings.Join(statuses, " · ")
		metric.Reason = "Failover 状态是当前状态口径；已切换不等于业务已恢复。"
		group.Metrics = append(group.Metrics, metric)
	} else {
		group.Metrics = append(group.Metrics, missingRecovery("recovery.failover", "已切换容灾单元数", "当前处于已切换未切回状态的容灾单元数量。", "count", GovernanceStateNotCollected, block.Reason, block.Evidence, "恢复域 · GET /api/v1/recovery · FailoverCoverage"))
	}

	drills, drillsErr := b.state.RecoveryDrills(10)
	if drillsErr != nil || drills.State != DataStateCollected {
		reason := "没有可用的恢复演练记录。"
		if drillsErr != nil {
			reason = drillsErr.Error()
		}
		group.Metrics = append(group.Metrics, missingRecovery("recovery.last-drill", "最近恢复演练未通过验证项", "最近一次已完成恢复演练中未通过的验证项数量。", "count", governanceStateFromDataState(drills.State), reason, drills.Evidence, "恢复域 · GET /api/v1/recovery/drills · RecoveryDrill.VerificationFailed"))
	} else {
		var latest *RecoveryDrill
		for index := range drills.Items {
			drill := drills.Items[index]
			if drill.CompletedAt == nil {
				continue
			}
			if latest == nil || drill.CompletedAt.After(*latest.CompletedAt) {
				copy := drill
				latest = &copy
			}
		}
		if latest == nil {
			group.Metrics = append(group.Metrics, missingRecovery("recovery.last-drill", "最近恢复演练未通过验证项", "最近一次已完成恢复演练中未通过的验证项数量。", "count", GovernanceStateEmpty, "没有任何已完成的恢复演练：未执行不等于演练通过。", drills.Evidence, "恢复域 · GET /api/v1/recovery/drills · RecoveryDrill.VerificationFailed"))
		} else {
			metric := b.valueMetric("recovery.last-drill", "最近恢复演练未通过验证项", "最近一次已完成恢复演练中未通过的验证项数量。", float64(latest.VerificationFailed), "count", latest.Evidence, "恢复域 · GET /api/v1/recovery/drills · RecoveryDrill.VerificationFailed", recoveryDrilldown)
			metric.Display = fmt.Sprintf("%s · %s · 验证通过 %d 项", latest.Name, latest.ResultLabel, latest.VerificationPassed)
			metric.Reason = latest.Note
			group.Metrics = append(group.Metrics, metric)
		}
	}
	return group
}

// ---------------------------------------------------------------------------
// 组 9：语义与 AI
// ---------------------------------------------------------------------------

func (b *governanceBuilder) buildSemanticAIGroup() GovernanceGroup {
	group := GovernanceGroup{
		ID:          "semantic-ai",
		Label:       "语义与 AI",
		Description: "语义指标认证覆盖、fan-out 风险、缺验证样本、口径冲突，以及 AI 敏感暴露、策略未采集、Token 与估算成本。",
		Note:        "语义认证是定义评审，不等于验证样本；AI Token 与模型调用成本均为估算值，不是账单。策略未采集不能视为已安全。",
	}

	metricsCollection, err := b.state.SemanticMetrics()
	evidence := demoSemanticsEvidence("治理总览 · 语义指标 · 按筛选条件组合")
	source := "语义域 · GET /api/v1/semantics/metrics · MetricDefinitionSummary"
	drilldown := governanceDrilldownAssets("查看湖仓资产 · 语义页签")
	if err != nil || metricsCollection.State != DataStateCollected {
		reason := "语义指标注册表不可用。"
		if err != nil {
			reason = err.Error()
		}
		for _, spec := range []struct {
			id, label, description, unit string
		}{
			{"semantics.certification", "语义指标认证覆盖率", "已认证指标 ÷ 指标总数。", "ratio"},
			{"semantics.fan-out", "fan-out 风险指标数", "实体关系存在 fan-out 风险的指标数量。", "count"},
			{"semantics.verification", "缺验证样本指标数", "没有任何已验证问题样本的指标数量。", "count"},
			{"semantics.conflicts", "口径冲突指标数", "存在口径冲突记录的指标数量。", "count"},
		} {
			group.Metrics = append(group.Metrics, b.missingMetric(spec.id, spec.label, spec.description, spec.unit, governanceStateFromDataState(metricsCollection.State), reason, metricsCollection.Evidence, source, drilldown))
		}
	} else {
		filtered := make([]MetricDefinitionSummary, 0, len(metricsCollection.Items))
		for _, metric := range metricsCollection.Items {
			if b.query.Owner != "" && metric.Owner != b.query.Owner {
				continue
			}
			if b.query.Domain != "" && !b.metricTouchesDomain(metric) {
				continue
			}
			filtered = append(filtered, metric)
		}
		if len(filtered) == 0 {
			reason := "当前筛选下没有语义指标：空集合不代表认证或验证样本合格。"
			for _, spec := range []struct {
				id, label, description, unit string
			}{
				{"semantics.certification", "语义指标认证覆盖率", "已认证指标 ÷ 指标总数。", "ratio"},
				{"semantics.fan-out", "fan-out 风险指标数", "实体关系存在 fan-out 风险的指标数量。", "count"},
				{"semantics.verification", "缺验证样本指标数", "没有任何已验证问题样本的指标数量。", "count"},
				{"semantics.conflicts", "口径冲突指标数", "存在口径冲突记录的指标数量。", "count"},
			} {
				group.Metrics = append(group.Metrics, b.missingMetric(spec.id, spec.label, spec.description, spec.unit, GovernanceStateEmpty, reason, metricsCollection.Evidence, source, drilldown))
			}
		} else {
			evidence = metricsCollection.Evidence
			certified, fanOut, missingVerification, conflicts, conflictTotal := 0, 0, 0, 0, 0
			firstAsset := ""
			for _, metric := range filtered {
				if metric.Certification == MetricCertificationCertified {
					certified++
				}
				if metric.FanOutRisk {
					fanOut++
				}
				if !metric.HasVerifiedSamples {
					missingVerification++
				}
				if metric.ConflictCount > 0 {
					conflicts++
					conflictTotal += metric.ConflictCount
				}
				if firstAsset == "" {
					firstAsset = b.firstSemanticDependency(metric)
				}
			}
			if firstAsset != "" {
				drilldown = governanceDrilldownAsset(firstAsset, "semantics", "查看语义指标依赖资产的语义页签")
			}
			total := float64(len(filtered))
			certMetric := b.ratioMetric("semantics.certification", "语义指标认证覆盖率", "已认证指标 ÷ 指标总数；认证是定义评审，不等于验证样本已经采集。", float64(certified), total, evidence, source, drilldown)
			certMetric.Reason = fmt.Sprintf("已认证 %d / %d；认证状态不替代已验证问题样本。", certified, len(filtered))
			group.Metrics = append(group.Metrics, certMetric)
			group.Metrics = append(group.Metrics, b.valueMetric("semantics.fan-out", "fan-out 风险指标数", "实体关系存在 fan-out 风险的指标数量；风险来自语义域实体关系判定。", float64(fanOut), "count", evidence, source, drilldown))
			group.Metrics = append(group.Metrics, b.valueMetric("semantics.verification", "缺验证样本指标数", "没有任何已验证问题样本的指标数量。", float64(missingVerification), "count", evidence, source, drilldown))
			conflictMetric := b.valueMetric("semantics.conflicts", "口径冲突指标数", "存在口径冲突记录的指标数量。", float64(conflicts), "count", evidence, source, drilldown)
			conflictMetric.Reason = fmt.Sprintf("共 %d 条口径冲突记录；冲突数是定义问题，不是数据错误。", conflictTotal)
			group.Metrics = append(group.Metrics, conflictMetric)
		}
	}

	// AI 资产：敏感暴露、策略未采集、Token 与估算成本。
	aiCollection, aiErr := b.state.AIAssets(AIAssetFilter{})
	aiEvidence := demoAIEvidence("治理总览 · AI 资产治理 · 按筛选条件组合")
	aiSource := "AI 资产域 · GET /api/v1/ai/assets · AIAssetSummary"
	aiDrilldown := governanceDrilldownAssets("查看湖仓资产 · AI 与模型页签")
	if aiErr != nil || aiCollection.State != DataStateCollected {
		reason := "AI 资产注册表不可用。"
		if aiErr != nil {
			reason = aiErr.Error()
		}
		for _, spec := range []struct {
			id, label, description, unit string
		}{
			{"ai.sensitive-exposure", "AI 敏感暴露待处理数", "暴露风险需要关注或策略仅部分覆盖的 AI 资产数量。", "count"},
			{"ai.policy-not-collected", "AI 策略未采集数", "行 / 列策略未采集的 AI 资产数量。", "count"},
			{"ai.tokens", "Token 合计（估算）", "窗口内 AI 调用 Token 合计估算。", "count"},
			{"ai.estimated-cost", "模型调用成本（估算）", "AI 调用成本估算，非账单。", "CNY"},
		} {
			group.Metrics = append(group.Metrics, b.missingMetric(spec.id, spec.label, spec.description, spec.unit, governanceStateFromDataState(aiCollection.State), reason, aiCollection.Evidence, aiSource, aiDrilldown))
		}
		return group
	}
	aiFiltered := make([]AIAssetSummary, 0, len(aiCollection.Items))
	for _, asset := range aiCollection.Items {
		if b.query.Owner != "" && asset.Owner != b.query.Owner {
			continue
		}
		aiFiltered = append(aiFiltered, asset)
	}
	if len(aiFiltered) == 0 {
		reason := "当前筛选下没有 AI 资产：空集合不代表没有敏感暴露。"
		for _, spec := range []struct {
			id, label, description, unit string
		}{
			{"ai.sensitive-exposure", "AI 敏感暴露待处理数", "暴露风险需要关注或策略仅部分覆盖的 AI 资产数量。", "count"},
			{"ai.policy-not-collected", "AI 策略未采集数", "行 / 列策略未采集的 AI 资产数量。", "count"},
			{"ai.tokens", "Token 合计（估算）", "窗口内 AI 调用 Token 合计估算。", "count"},
			{"ai.estimated-cost", "模型调用成本（估算）", "AI 调用成本估算，非账单。", "CNY"},
		} {
			group.Metrics = append(group.Metrics, b.missingMetric(spec.id, spec.label, spec.description, spec.unit, GovernanceStateEmpty, reason, aiCollection.Evidence, aiSource, aiDrilldown))
		}
		return group
	}
	aiEvidence = aiCollection.Evidence
	attention, policyNotCollected := 0, 0
	tokens := int64(0)
	tokenAssets := 0
	cost := 0.0
	costAssets := 0
	insufficient := 0
	firstAIAsset := ""
	for _, asset := range aiFiltered {
		for _, flag := range asset.GovernanceFlags {
			if flag == AIGovernanceSensitiveExposure {
				attention++
				break
			}
		}
		for _, flag := range asset.GovernanceFlags {
			if flag == AIGovernancePolicyNotCollected {
				policyNotCollected++
				break
			}
		}
		if asset.CallSampleState == AISampleInsufficient {
			insufficient++
		}
		if asset.TotalTokens != nil {
			tokens += *asset.TotalTokens
			tokenAssets++
		}
		if asset.EstimatedCostCNY != nil {
			cost += *asset.EstimatedCostCNY
			costAssets++
		}
		if firstAIAsset == "" {
			if detail, detailErr := b.state.AIAssetDetail(asset.ID); detailErr == nil && detail.Value != nil && len(detail.Value.DataDependencies) > 0 {
				firstAIAsset = detail.Value.DataDependencies[0].AssetID
			}
		}
	}
	if firstAIAsset != "" {
		aiDrilldown = governanceDrilldownAsset(firstAIAsset, "ai", "查看 AI 消费者的 AI 与模型页签")
	}
	attentionMetric := b.valueMetric("ai.sensitive-exposure", "AI 敏感暴露待处理数", "暴露风险需要关注或策略仅部分覆盖的 AI 资产数量。", float64(attention), "count", aiEvidence, aiSource, aiDrilldown)
	attentionMetric.Reason = "治理标记来自 AI 资产域；策略未采集同样进入待处理，不能视为已安全。"
	group.Metrics = append(group.Metrics, attentionMetric)
	policyMetric := b.valueMetric("ai.policy-not-collected", "AI 策略未采集数", "行 / 列策略未采集的 AI 资产数量。", float64(policyNotCollected), "count", aiEvidence, aiSource, aiDrilldown)
	policyMetric.Reason = "未采集不等于未配置，也不等于已覆盖。"
	group.Metrics = append(group.Metrics, policyMetric)

	if tokenAssets == 0 {
		group.Metrics = append(group.Metrics, b.missingMetric("ai.tokens", "Token 合计（估算）", "AI 调用 Token 合计估算；不是计量账单。", "count", GovernanceStateNotCollected, "筛选范围内没有任何 AI 资产提供 Token 计量。", aiEvidence, aiSource, aiDrilldown))
	} else {
		tokenMetric := b.valueMetric("ai.tokens", "Token 合计（估算）", "AI 调用 Token 合计估算；不是计量账单。", float64(tokens), "count", aiEvidence, aiSource, aiDrilldown)
		tokenMetric.Reason = fmt.Sprintf("%d 个 AI 资产提供 Token 估算，其中 %d 个标注样本不足；Token 合计仅供参考，不是账单。", tokenAssets, insufficient)
		if insufficient > 0 && insufficient >= tokenAssets {
			tokenMetric.State = GovernanceStateInsufficientSamples
		}
		group.Metrics = append(group.Metrics, tokenMetric)
	}
	if costAssets == 0 {
		group.Metrics = append(group.Metrics, b.missingMetric("ai.estimated-cost", "模型调用成本（估算）", "AI 调用成本估算，非账单。", "CNY", GovernanceStateNotCollected, "筛选范围内没有任何 AI 资产提供成本估算。", aiEvidence, aiSource, aiDrilldown))
	} else {
		costMetric := b.valueMetric("ai.estimated-cost", "模型调用成本（估算）", "AI 调用成本估算，非账单；不属于实际账单口径。", cost, "CNY", aiEvidence, aiSource, aiDrilldown)
		costMetric.Reason = fmt.Sprintf("%d 个 AI 资产提供成本估算；估算·非账单，不能与实际账单相加。", costAssets)
		if insufficient > 0 && insufficient >= costAssets {
			costMetric.State = GovernanceStateInsufficientSamples
		}
		group.Metrics = append(group.Metrics, costMetric)
	}
	return group
}

// metricTouchesDomain 判断语义指标是否依赖该数据域的资产。
func (b *governanceBuilder) metricTouchesDomain(metric MetricDefinitionSummary) bool {
	for _, assetID := range metric.DependencyAssetIDs {
		asset, ok := b.assetByID[assetID]
		if ok && asset.Owner == b.query.Domain {
			return true
		}
	}
	return false
}

// firstSemanticDependency 选择语义指标的下钻资产：优先命中当前数据域筛选的依赖资产，
// 其次才是第一个依赖资产，避免下钻落回未筛选的数据域。
func (b *governanceBuilder) firstSemanticDependency(metric MetricDefinitionSummary) string {
	first := ""
	for _, assetID := range metric.DependencyAssetIDs {
		if first == "" {
			first = assetID
		}
		asset, ok := b.assetByID[assetID]
		if !ok {
			continue
		}
		if b.query.Domain == "" || asset.Owner == b.query.Domain {
			return assetID
		}
	}
	return first
}
