package control

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// 本文件实现路线图 5.2.3「成本、预算与单位经济性」的控制面领域模型。
//
// 硬性边界（路线图 3.1、3.3、12.2）：
//   - 成本不是实时遥测：实际账单口径最长延迟 72 小时，估算与预测也会滞后。
//     所有接口都必须披露 dataDelayHours、来源与非实时声明。
//   - 三种口径严格分离：actual-billing、estimate、forecast 分别聚合、分别排序、
//     分别展示。只有显式 basis=all 时才同时返回三种口径，并设置 mixedBasis=true
//     与组成说明；任何卡片、图表与聚合都不会把不同口径相加成一个数。
//   - 成本异常只使用规则 / 阈值判定（环比阈值 + 最小绝对增额 + 最少样本天数），
//     不得声称是机器学习；样本不足时只给出观察值并明确标注「不生成确定结论」。
//   - 演示数据统一 origin=demo、source=内置成本演示数据、observedAt 为空、
//     isEstimate=true；即使 basis=actual-billing 也只是账单口径的演示编排，
//     不是真实账单。
//   - 所有成本接口都是按需 GET，不进入 2 秒一次的 SSE 快照。

// CostTelemetryNote 是所有成本区块必须展示的非实时声明。
const CostTelemetryNote = "成本不是实时遥测：实际账单口径最长延迟 72 小时，估算与预测也会滞后；本页展示的是成本治理视图，不是实时用量计费。"

// CostAvailableHistoryDays 是成本演示数据可查询的历史天数。
const CostAvailableHistoryDays = 90

// CostForecastHorizonDays 是预测口径向前覆盖的天数。
const CostForecastHorizonDays = 30

// ---------------------------------------------------------------------------
// 枚举：成本类别
// ---------------------------------------------------------------------------

// CostCategory 是成本类别。
type CostCategory string

const (
	CostCategoryStreamCompute      CostCategory = "stream-compute"
	CostCategoryBatchCompute       CostCategory = "batch-compute"
	CostCategorySQLWarehouse       CostCategory = "sql-warehouse"
	CostCategoryServerless         CostCategory = "serverless"
	CostCategoryStorage            CostCategory = "storage"
	CostCategoryTimeTravel         CostCategory = "time-travel"
	CostCategoryReclaimableStorage CostCategory = "reclaimable-storage"
	CostCategoryMetadata           CostCategory = "metadata"
	CostCategoryNetworkEgress      CostCategory = "network-egress"
	CostCategoryMaintenance        CostCategory = "maintenance"
	CostCategoryQualityChecks      CostCategory = "quality-checks"
	CostCategoryMonitoring         CostCategory = "monitoring"
	CostCategoryModelInference     CostCategory = "model-inference"
)

// CostCategories 按「计算 → 存储 → 网络 → 治理 → 模型」的顺序列出全部类别。
func CostCategories() []CostCategory {
	return []CostCategory{
		CostCategoryStreamCompute,
		CostCategoryBatchCompute,
		CostCategorySQLWarehouse,
		CostCategoryServerless,
		CostCategoryStorage,
		CostCategoryTimeTravel,
		CostCategoryReclaimableStorage,
		CostCategoryMetadata,
		CostCategoryNetworkEgress,
		CostCategoryMaintenance,
		CostCategoryQualityChecks,
		CostCategoryMonitoring,
		CostCategoryModelInference,
	}
}

// Valid 判断成本类别是否属于受支持枚举。
func (c CostCategory) Valid() bool {
	for _, candidate := range CostCategories() {
		if candidate == c {
			return true
		}
	}
	return false
}

// CostCategoryLabel 返回成本类别的中文标签；未知类别明确写「未知成本类别」。
func CostCategoryLabel(category CostCategory) string {
	switch category {
	case CostCategoryStreamCompute:
		return "流计算"
	case CostCategoryBatchCompute:
		return "批处理"
	case CostCategorySQLWarehouse:
		return "SQL Warehouse"
	case CostCategoryServerless:
		return "Serverless"
	case CostCategoryStorage:
		return "存储"
	case CostCategoryTimeTravel:
		return "时间旅行"
	case CostCategoryReclaimableStorage:
		return "可清理存储"
	case CostCategoryMetadata:
		return "元数据"
	case CostCategoryNetworkEgress:
		return "网络出口"
	case CostCategoryMaintenance:
		return "自动维护"
	case CostCategoryQualityChecks:
		return "质量检查"
	case CostCategoryMonitoring:
		return "监控自身开销"
	case CostCategoryModelInference:
		return "模型调用"
	default:
		return "未知成本类别"
	}
}

// CostCategoryEstimateDelayHours 是估算口径下该类别的合理数据延迟（小时）。
// 账单口径固定为 72 小时；估算也会随仓库元数据刷新而滞后，不能用 0 伪装实时。
func CostCategoryEstimateDelayHours(category CostCategory) int {
	switch category {
	case CostCategoryStreamCompute:
		return 2
	case CostCategoryBatchCompute:
		return 6
	case CostCategorySQLWarehouse:
		return 4
	case CostCategoryServerless:
		return 1
	case CostCategoryStorage:
		return 24
	case CostCategoryTimeTravel:
		return 24
	case CostCategoryReclaimableStorage:
		return 24
	case CostCategoryMetadata:
		return 12
	case CostCategoryNetworkEgress:
		return 12
	case CostCategoryMaintenance:
		return 6
	case CostCategoryQualityChecks:
		return 3
	case CostCategoryMonitoring:
		return 3
	case CostCategoryModelInference:
		return 1
	default:
		return 24
	}
}

// ---------------------------------------------------------------------------
// 枚举：三种成本口径
// ---------------------------------------------------------------------------

// CostBasisKind 是单条成本记录的口径。三种口径不可相加。
type CostBasisKind string

const (
	CostBasisActualBilling CostBasisKind = "actual-billing"
	CostBasisEstimate      CostBasisKind = "estimate"
	CostBasisForecast      CostBasisKind = "forecast"
)

// CostBasisKinds 按「实际账单 → 估算 → 预测」的顺序列出全部口径。
func CostBasisKinds() []CostBasisKind {
	return []CostBasisKind{CostBasisActualBilling, CostBasisEstimate, CostBasisForecast}
}

// Valid 判断口径是否属于受支持枚举。
func (b CostBasisKind) Valid() bool {
	for _, candidate := range CostBasisKinds() {
		if candidate == b {
			return true
		}
	}
	return false
}

// CostBasisLabel 返回口径的中文表达式。
func CostBasisLabel(basis CostBasisKind) string {
	switch basis {
	case CostBasisActualBilling:
		return "实际账单"
	case CostBasisEstimate:
		return "估算成本"
	case CostBasisForecast:
		return "预测成本"
	default:
		return "未知成本口径"
	}
}

// CostBasisDescription 说明该口径的含义与限制，前端与接口共用同一套文案。
func CostBasisDescription(basis CostBasisKind) string {
	switch basis {
	case CostBasisActualBilling:
		return "按账单口径编排；真实账单最长可能延迟 72 小时。演示数据不是真实账单。"
	case CostBasisEstimate:
		return "按用量与单价估算；随仓库元数据刷新而滞后，不是账单。"
	case CostBasisForecast:
		return "按最近趋势线性外推到周期末；是预测值，不是观测值，也不是账单。"
	default:
		return "口径未声明：不能与其他口径相加或比较。"
	}
}

// CostBasisDelayHours 返回给定口径与类别的数据延迟小时数。
// 实际账单固定 72；估算按类别；预测至少 24，强调其依赖延迟后的历史。
func CostBasisDelayHours(basis CostBasisKind, category CostCategory) int {
	switch basis {
	case CostBasisActualBilling:
		return 72
	case CostBasisForecast:
		delay := CostCategoryEstimateDelayHours(category)
		if delay < 24 {
			return 24
		}
		return delay
	default:
		return CostCategoryEstimateDelayHours(category)
	}
}

// CostBasisBillingStatus 返回口径的账单状态文案。所有演示值都明确标注非账单。
func CostBasisBillingStatus(basis CostBasisKind) string {
	switch basis {
	case CostBasisActualBilling:
		return "actual-billing-demo-not-bill"
	case CostBasisForecast:
		return "forecast-not-bill"
	default:
		return "estimate-not-bill"
	}
}

// CostBasisFilter 是 GET /api/v1/costs 的 basis 参数，all 表示同时返回三种口径。
type CostBasisFilter string

const (
	CostBasisFilterAll           CostBasisFilter = "all"
	CostBasisFilterActualBilling CostBasisFilter = "actual-billing"
	CostBasisFilterEstimate      CostBasisFilter = "estimate"
	CostBasisFilterForecast      CostBasisFilter = "forecast"
)

// CostBasisFilters 按查询参数顺序列出全部合法取值。
func CostBasisFilters() []CostBasisFilter {
	return []CostBasisFilter{
		CostBasisFilterAll,
		CostBasisFilterActualBilling,
		CostBasisFilterEstimate,
		CostBasisFilterForecast,
	}
}

// Valid 判断过滤口径是否合法。
func (f CostBasisFilter) Valid() bool {
	for _, candidate := range CostBasisFilters() {
		if candidate == f {
			return true
		}
	}
	return false
}

// CostBasisFilterLabel 返回过滤口径的中文标签。
func CostBasisFilterLabel(filter CostBasisFilter) string {
	switch filter {
	case CostBasisFilterAll:
		return "全部口径（分别列示）"
	case CostBasisFilterActualBilling:
		return "实际账单"
	case CostBasisFilterEstimate:
		return "估算成本"
	case CostBasisFilterForecast:
		return "预测成本"
	default:
		return "未知口径过滤"
	}
}

// Kinds 返回过滤口径对应的单一口径集合；all 返回全部三种。
func (f CostBasisFilter) Kinds() []CostBasisKind {
	if f == CostBasisFilterAll {
		return CostBasisKinds()
	}
	return []CostBasisKind{CostBasisKind(f)}
}

// ---------------------------------------------------------------------------
// 枚举：归集维度与时间窗口
// ---------------------------------------------------------------------------

// CostGroupBy 是成本归集维度。
type CostGroupBy string

const (
	CostGroupByCategory    CostGroupBy = "category"
	CostGroupByProject     CostGroupBy = "project"
	CostGroupByEnvironment CostGroupBy = "environment"
	CostGroupByDomain      CostGroupBy = "domain"
	CostGroupByOwner       CostGroupBy = "owner"
	CostGroupByPipeline    CostGroupBy = "pipeline"
	CostGroupByAsset       CostGroupBy = "asset"
)

// CostGroupBys 按「类别 → 组织 → 执行 → 资产」的顺序列出全部维度。
func CostGroupBys() []CostGroupBy {
	return []CostGroupBy{
		CostGroupByCategory,
		CostGroupByProject,
		CostGroupByEnvironment,
		CostGroupByDomain,
		CostGroupByOwner,
		CostGroupByPipeline,
		CostGroupByAsset,
	}
}

// Valid 判断归集维度是否合法。
func (g CostGroupBy) Valid() bool {
	for _, candidate := range CostGroupBys() {
		if candidate == g {
			return true
		}
	}
	return false
}

// CostGroupByLabel 返回归集维度的中文标签。
func CostGroupByLabel(groupBy CostGroupBy) string {
	switch groupBy {
	case CostGroupByCategory:
		return "成本类别"
	case CostGroupByProject:
		return "项目"
	case CostGroupByEnvironment:
		return "环境"
	case CostGroupByDomain:
		return "数据域"
	case CostGroupByOwner:
		return "Owner"
	case CostGroupByPipeline:
		return "Pipeline"
	case CostGroupByAsset:
		return "表 / 资产"
	default:
		return "未知归集维度"
	}
}

// CostWindow 是单位经济性与异常检测使用的时间窗口。
type CostWindow string

const (
	CostWindow24h CostWindow = "24h"
	CostWindow7d  CostWindow = "7d"
	CostWindow30d CostWindow = "30d"
)

// CostWindows 按从短到长的顺序列出全部窗口。
func CostWindows() []CostWindow {
	return []CostWindow{CostWindow24h, CostWindow7d, CostWindow30d}
}

// Valid 判断窗口是否合法。
func (w CostWindow) Valid() bool {
	for _, candidate := range CostWindows() {
		if candidate == w {
			return true
		}
	}
	return false
}

// Duration 返回窗口长度。
func (w CostWindow) Duration() time.Duration {
	switch w {
	case CostWindow24h:
		return 24 * time.Hour
	case CostWindow30d:
		return 30 * 24 * time.Hour
	default:
		return 7 * 24 * time.Hour
	}
}

// Label 返回窗口的中文标签。
func (w CostWindow) Label() string {
	switch w {
	case CostWindow24h:
		return "最近 24 小时"
	case CostWindow30d:
		return "最近 30 天"
	default:
		return "最近 7 天"
	}
}

// ---------------------------------------------------------------------------
// 成本记录
// ---------------------------------------------------------------------------

// CostAttribution 是成本归集维度。PipelineID / AssetID 可为空（例如监控自身开销），
// 但项目、环境、数据域与 Owner 必须写明，避免出现无法归属的成本。
type CostAttribution struct {
	Project     string `json:"project"`
	Environment string `json:"environment"`
	Domain      string `json:"domain"`
	Owner       string `json:"owner"`
	PipelineID  string `json:"pipelineId"`
	AssetID     string `json:"assetId"`
	Warehouse   string `json:"warehouse"`
}

// Validate 校验归集维度。
func (a CostAttribution) Validate() error {
	required := map[string]string{
		"project":     a.Project,
		"environment": a.Environment,
		"domain":      a.Domain,
		"owner":       a.Owner,
	}
	for name, value := range required {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("成本归集缺少 %s", name)
		}
	}
	return nil
}

// CostRecord 是一条带口径、归集维度、时间窗口与证据的成本记录。
// IsEstimate 恒为 true：演示数据即使采用 actual-billing 口径也不是真实账单。
type CostRecord struct {
	ID             string          `json:"id"`
	Category       CostCategory    `json:"category"`
	CategoryLabel  string          `json:"categoryLabel"`
	Attribution    CostAttribution `json:"attribution"`
	From           time.Time       `json:"from"`
	To             time.Time       `json:"to"`
	WindowLabel    string          `json:"windowLabel"`
	Amount         float64         `json:"amount"`
	Currency       string          `json:"currency"`
	Basis          CostBasisKind   `json:"basis"`
	BasisLabel     string          `json:"basisLabel"`
	BillingStatus  string          `json:"billingStatus"`
	IsEstimate     bool            `json:"isEstimate"`
	DataDelayHours int             `json:"dataDelayHours"`
	DelayNote      string          `json:"delayNote"`
	Source         string          `json:"source"`
	Note           string          `json:"note"`
	Evidence       EvidenceMeta    `json:"evidence"`
}

// CostBasisSlice 是同一口径下的金额与样本数。不同口径的切片永远不合并。
type CostBasisSlice struct {
	Basis          CostBasisKind `json:"basis"`
	BasisLabel     string        `json:"basisLabel"`
	Amount         float64       `json:"amount"`
	Currency       string        `json:"currency"`
	RecordCount    int           `json:"recordCount"`
	IsEstimate     bool          `json:"isEstimate"`
	BillingStatus  string        `json:"billingStatus"`
	DataDelayHours int           `json:"dataDelayHours"`
}

// CostGroup 是一个归集维度的聚合结果。Amounts 按口径分别列示。
type CostGroup struct {
	Key             string           `json:"key"`
	Label           string           `json:"label"`
	Dimension       CostGroupBy      `json:"dimension"`
	Amounts         []CostBasisSlice `json:"amounts"`
	RecordCount     int              `json:"recordCount"`
	Currency        string           `json:"currency"`
	DataDelayHours  int              `json:"dataDelayHours"`
	Detail          []CostRecord     `json:"detail"`
	DetailTruncated bool             `json:"detailTruncated"`
	DetailNote      string           `json:"detailNote,omitempty"`
}

// CostSummary 是 GET /api/v1/costs 的载荷。
// Totals 按口径分别列示；MixedBasis 只在 basis=all 且确实包含多种口径时为 true。
type CostSummary struct {
	GroupBy          CostGroupBy      `json:"groupBy"`
	GroupByLabel     string           `json:"groupByLabel"`
	BasisFilter      CostBasisFilter  `json:"basisFilter"`
	BasisFilterLabel string           `json:"basisFilterLabel"`
	From             time.Time        `json:"from"`
	To               time.Time        `json:"to"`
	WindowLabel      string           `json:"windowLabel"`
	Currency         string           `json:"currency"`
	Groups           []CostGroup      `json:"groups"`
	Totals           []CostBasisSlice `json:"totals"`
	MixedBasis       bool             `json:"mixedBasis"`
	MixedBasisNote   string           `json:"mixedBasisNote"`
	RecordCount      int              `json:"recordCount"`
	DataDelayHours   int              `json:"dataDelayHours"`
	DelayNote        string           `json:"delayNote"`
	IsRealTime       bool             `json:"isRealTime"`
	TelemetryNote    string           `json:"telemetryNote"`
	Source           string           `json:"source"`
	Note             string           `json:"note"`
	Evidence         EvidenceMeta     `json:"evidence"`
}

// ---------------------------------------------------------------------------
// 预算
// ---------------------------------------------------------------------------

// BudgetScope 是预算作用域。
type BudgetScope string

const (
	BudgetScopeGlobal      BudgetScope = "global"
	BudgetScopeProject     BudgetScope = "project"
	BudgetScopeEnvironment BudgetScope = "environment"
	BudgetScopeDomain      BudgetScope = "domain"
	BudgetScopeOwner       BudgetScope = "owner"
	BudgetScopePipeline    BudgetScope = "pipeline"
)

// BudgetScopes 列出全部作用域。
func BudgetScopes() []BudgetScope {
	return []BudgetScope{
		BudgetScopeGlobal,
		BudgetScopeProject,
		BudgetScopeEnvironment,
		BudgetScopeDomain,
		BudgetScopeOwner,
		BudgetScopePipeline,
	}
}

// Valid 判断作用域是否合法。
func (s BudgetScope) Valid() bool {
	for _, candidate := range BudgetScopes() {
		if candidate == s {
			return true
		}
	}
	return false
}

// BudgetScopeLabel 返回作用域中文标签。
func BudgetScopeLabel(scope BudgetScope) string {
	switch scope {
	case BudgetScopeGlobal:
		return "全局"
	case BudgetScopeProject:
		return "项目"
	case BudgetScopeEnvironment:
		return "环境"
	case BudgetScopeDomain:
		return "数据域"
	case BudgetScopeOwner:
		return "Owner"
	case BudgetScopePipeline:
		return "Pipeline"
	default:
		return "未知作用域"
	}
}

// BudgetStatus 是预算状态。它由已消耗进度与预测超支共同推导，不使用机器学习。
type BudgetStatus string

const (
	BudgetStatusHealthy    BudgetStatus = "healthy"
	BudgetStatusNearLimit  BudgetStatus = "near-limit"
	BudgetStatusOverBudget BudgetStatus = "over-budget"
)

// BudgetStatusLabel 返回状态中文标签。
func BudgetStatusLabel(status BudgetStatus) string {
	switch status {
	case BudgetStatusNearLimit:
		return "接近超支"
	case BudgetStatusOverBudget:
		return "已超支"
	default:
		return "健康"
	}
}

// Budget 是预算、配额与预测超支的按需载荷。
// ConsumedActual 与 ConsumedEstimate 是同一周期的两种口径视图，不能相加；
// 周期末预测来自 forecast 口径，预测超支时间按线性外推计算（不是机器学习）。
type Budget struct {
	ID                      string        `json:"id"`
	Name                    string        `json:"name"`
	Scope                   BudgetScope   `json:"scope"`
	ScopeValue              string        `json:"scopeValue"`
	ScopeLabel              string        `json:"scopeLabel"`
	LimitAmount             float64       `json:"limitAmount"`
	Currency                string        `json:"currency"`
	Period                  string        `json:"period"`
	PeriodLabel             string        `json:"periodLabel"`
	PeriodStart             time.Time     `json:"periodStart"`
	PeriodEnd               time.Time     `json:"periodEnd"`
	ConsumedActual          float64       `json:"consumedActual"`
	ConsumedEstimate        float64       `json:"consumedEstimate"`
	ProgressActual          float64       `json:"progressActual"`
	ProgressEstimate        float64       `json:"progressEstimate"`
	ForecastBasis           CostBasisKind `json:"forecastBasis"`
	ForecastBasisLabel      string        `json:"forecastBasisLabel"`
	ForecastPeriodStart     time.Time     `json:"forecastPeriodStart"`
	ForecastPeriodEnd       time.Time     `json:"forecastPeriodEnd"`
	ForecastPeriodEndAmount float64       `json:"forecastPeriodEndAmount"`
	ForecastProgress        float64       `json:"forecastProgress"`
	ForecastOverageAt       *time.Time    `json:"forecastOverageAt,omitempty"`
	ForecastOverageNote     string        `json:"forecastOverageNote"`
	ForecastMethod          string        `json:"forecastMethod"`
	Status                  BudgetStatus  `json:"status"`
	StatusLabel             string        `json:"statusLabel"`
	StatusReason            string        `json:"statusReason"`
	AlertThreshold          float64       `json:"alertThreshold"`
	HardLimit               bool          `json:"hardLimit"`
	QuotaEnforced           bool          `json:"quotaEnforced"`
	DataDelayHours          int           `json:"dataDelayHours"`
	DelayNote               string        `json:"delayNote"`
	Note                    string        `json:"note"`
	Evidence                EvidenceMeta  `json:"evidence"`
}

// ---------------------------------------------------------------------------
// 单位经济性
// ---------------------------------------------------------------------------

// UnitMetricState 是单位成本指标的状态。
type UnitMetricState string

const (
	UnitMetricOK            UnitMetricState = "ok"
	UnitMetricNotApplicable UnitMetricState = "not-applicable"
)

// UnitMetric 是一个单位成本指标。Denominator 为 0 时 Value 为 nil、State=not-applicable，
// 绝不返回 0 或 +Inf。
type UnitMetric struct {
	ID                      string          `json:"id"`
	Label                   string          `json:"label"`
	NumeratorAmount         float64         `json:"numeratorAmount"`
	NumeratorBasis          CostBasisKind   `json:"numeratorBasis"`
	NumeratorBasisLabel     string          `json:"numeratorBasisLabel"`
	NumeratorCategories     []CostCategory  `json:"numeratorCategories"`
	NumeratorCategoryLabels []string        `json:"numeratorCategoryLabels"`
	Currency                string          `json:"currency"`
	Denominator             float64         `json:"denominator"`
	DenominatorUnit         string          `json:"denominatorUnit"`
	DenominatorLabel        string          `json:"denominatorLabel"`
	DenominatorSource       string          `json:"denominatorSource"`
	Value                   *float64        `json:"value"`
	State                   UnitMetricState `json:"state"`
	Reason                  string          `json:"reason"`
	Window                  string          `json:"window"`
	Note                    string          `json:"note"`
	DataDelayHours          int             `json:"dataDelayHours"`
	Evidence                EvidenceMeta    `json:"evidence"`
}

// UnitEconomics 是 GET /api/v1/costs/units 的载荷。
type UnitEconomics struct {
	Window              CostWindow    `json:"window"`
	WindowLabel         string        `json:"windowLabel"`
	From                time.Time     `json:"from"`
	To                  time.Time     `json:"to"`
	Currency            string        `json:"currency"`
	NumeratorBasis      CostBasisKind `json:"numeratorBasis"`
	NumeratorBasisLabel string        `json:"numeratorBasisLabel"`
	Metrics             []UnitMetric  `json:"metrics"`
	DataDelayHours      int           `json:"dataDelayHours"`
	DelayNote           string        `json:"delayNote"`
	IsRealTime          bool          `json:"isRealTime"`
	TelemetryNote       string        `json:"telemetryNote"`
	Source              string        `json:"source"`
	Note                string        `json:"note"`
	Evidence            EvidenceMeta  `json:"evidence"`
}

// ---------------------------------------------------------------------------
// 成本异常
// ---------------------------------------------------------------------------

// CostAnomalyContributor 是异常贡献者。Share 是占「正向增额合计」的百分比。
type CostAnomalyContributor struct {
	Dimension      CostGroupBy `json:"dimension"`
	Key            string      `json:"key"`
	Label          string      `json:"label"`
	CurrentAmount  float64     `json:"currentAmount"`
	BaselineAmount float64     `json:"baselineAmount"`
	Delta          float64     `json:"delta"`
	Share          float64     `json:"share"`
	Currency       string      `json:"currency"`
}

// CostAnomaly 是规则判定的成本异常，不是机器学习结论。
type CostAnomaly struct {
	ID                string                   `json:"id"`
	Category          CostCategory             `json:"category"`
	CategoryLabel     string                   `json:"categoryLabel"`
	Scope             string                   `json:"scope"`
	Window            CostWindow               `json:"window"`
	WindowLabel       string                   `json:"windowLabel"`
	From              time.Time                `json:"from"`
	To                time.Time                `json:"to"`
	BaselineFrom      time.Time                `json:"baselineFrom"`
	BaselineTo        time.Time                `json:"baselineTo"`
	Basis             CostBasisKind            `json:"basis"`
	BasisLabel        string                   `json:"basisLabel"`
	CurrentAmount     float64                  `json:"currentAmount"`
	BaselineAmount    float64                  `json:"baselineAmount"`
	Delta             float64                  `json:"delta"`
	ChangeRate        *float64                 `json:"changeRate"`
	Currency          string                   `json:"currency"`
	Rule              string                   `json:"rule"`
	RuleType          string                   `json:"ruleType"`
	ThresholdPercent  float64                  `json:"thresholdPercent"`
	MinimumDelta      float64                  `json:"minimumDelta"`
	IsMachineLearning bool                     `json:"isMachineLearning"`
	Method            string                   `json:"method"`
	Contributors      []CostAnomalyContributor `json:"contributors"`
	ContributorCount  int                      `json:"contributorCount"`
	SampleSize        int                      `json:"sampleSize"`
	MinimumSample     int                      `json:"minimumSample"`
	SampleSufficient  bool                     `json:"sampleSufficient"`
	Conclusion        string                   `json:"conclusion"`
	DataDelayHours    int                      `json:"dataDelayHours"`
	DelayNote         string                   `json:"delayNote"`
	Note              string                   `json:"note"`
	Evidence          EvidenceMeta             `json:"evidence"`
}

// ---------------------------------------------------------------------------
// 查询参数
// ---------------------------------------------------------------------------

var (
	// ErrCostQueryInvalid 表示成本查询参数非法（handler 映射为 400）。
	ErrCostQueryInvalid = errors.New("成本查询参数无效")
)

// CostQuery 是解析后的成本汇总查询。
type CostQuery struct {
	From    time.Time
	To      time.Time
	GroupBy CostGroupBy
	Basis   CostBasisFilter
}

// ParseCostQuery 解析 from / to / groupBy / basis。
// from 与 to 必须同时提供；都为空时按口径给出默认窗口：
//   - actual-billing / estimate：最近 30 天
//   - forecast：未来 30 天
//   - all：最近 30 天到未来 30 天
//
// 可用范围是最近 90 天到未来 30 天；越界或 from >= to 返回 ErrCostQueryInvalid。
func ParseCostQuery(fromRaw, toRaw, groupByRaw, basisRaw string, now time.Time) (CostQuery, error) {
	groupBy := CostGroupByCategory
	if raw := strings.TrimSpace(groupByRaw); raw != "" {
		groupBy = CostGroupBy(raw)
		if !groupBy.Valid() {
			return CostQuery{}, fmt.Errorf("未知 groupBy %q：仅支持 category / project / environment / domain / owner / pipeline / asset：%w", raw, ErrCostQueryInvalid)
		}
	}
	basis := CostBasisFilterAll
	if raw := strings.TrimSpace(basisRaw); raw != "" {
		basis = CostBasisFilter(raw)
		if !basis.Valid() {
			return CostQuery{}, fmt.Errorf("未知 basis %q：仅支持 all / actual-billing / estimate / forecast：%w", raw, ErrCostQueryInvalid)
		}
	}
	fromRaw = strings.TrimSpace(fromRaw)
	toRaw = strings.TrimSpace(toRaw)
	var from, to time.Time
	if fromRaw == "" && toRaw == "" {
		from, to = defaultCostRange(basis, now)
	} else {
		if fromRaw == "" || toRaw == "" {
			return CostQuery{}, fmt.Errorf("from 与 to 必须同时提供：%w", ErrCostQueryInvalid)
		}
		parsedFrom, err := parseCostTime(fromRaw)
		if err != nil {
			return CostQuery{}, fmt.Errorf("from 格式非法：%v：%w", err, ErrCostQueryInvalid)
		}
		parsedTo, err := parseCostTime(toRaw)
		if err != nil {
			return CostQuery{}, fmt.Errorf("to 格式非法：%v：%w", err, ErrCostQueryInvalid)
		}
		from, to = parsedFrom, parsedTo
	}
	earliest := now.Add(-CostAvailableHistoryDays * 24 * time.Hour)
	latest := now.Add(CostForecastHorizonDays * 24 * time.Hour)
	if from.Before(earliest) || to.After(latest) {
		return CostQuery{}, fmt.Errorf("查询窗口超出可用范围：仅支持最近 %d 天到未来 %d 天：%w", CostAvailableHistoryDays, CostForecastHorizonDays, ErrCostQueryInvalid)
	}
	if !from.Before(to) {
		return CostQuery{}, fmt.Errorf("from 必须早于 to：%w", ErrCostQueryInvalid)
	}
	return CostQuery{From: from, To: to, GroupBy: groupBy, Basis: basis}, nil
}

// parseCostTime 接受 RFC3339 或日期（2006-01-02）。
func parseCostTime(raw string) (time.Time, error) {
	if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
		return parsed, nil
	}
	if parsed, err := time.Parse("2006-01-02", raw); err == nil {
		return parsed, nil
	}
	return time.Time{}, fmt.Errorf("时间 %q 必须是 RFC3339 或 YYYY-MM-DD", raw)
}

// defaultCostRange 返回未显式传 from / to 时的默认查询窗口。
func defaultCostRange(basis CostBasisFilter, now time.Time) (time.Time, time.Time) {
	switch basis {
	case CostBasisFilterForecast:
		return now, now.Add(CostForecastHorizonDays * 24 * time.Hour)
	case CostBasisFilterActualBilling, CostBasisFilterEstimate:
		return now.Add(-30 * 24 * time.Hour), now
	default:
		return now.Add(-30 * 24 * time.Hour), now.Add(CostForecastHorizonDays * 24 * time.Hour)
	}
}

// ParseCostWindow 解析 24h / 7d / 30d；空值默认 7d。
func ParseCostWindow(raw string) (CostWindow, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return CostWindow7d, nil
	}
	window := CostWindow(value)
	if !window.Valid() {
		return "", fmt.Errorf("未知 window %q：仅支持 24h / 7d / 30d：%w", raw, ErrCostQueryInvalid)
	}
	return window, nil
}

// ---------------------------------------------------------------------------
// 聚合
// ---------------------------------------------------------------------------

// recordOverlapAmount 返回成本记录与查询窗口的交集金额。
// 跨窗口记录（例如 30 天预测）按重叠时长比例折算，避免把整段金额算进半段窗口。
func recordOverlapAmount(record CostRecord, from, to time.Time) (float64, bool) {
	if !record.To.After(record.From) || record.Amount <= 0 {
		return 0, false
	}
	start := record.From
	if from.After(start) {
		start = from
	}
	end := record.To
	if to.Before(end) {
		end = to
	}
	if !end.After(start) {
		return 0, false
	}
	fraction := end.Sub(start).Seconds() / record.To.Sub(record.From).Seconds()
	if fraction > 1 {
		fraction = 1
	}
	return record.Amount * fraction, true
}

// costGroupKey 返回一条记录在指定维度下的分组键与展示标签。
func costGroupKey(record CostRecord, groupBy CostGroupBy, names map[string]string) (string, string) {
	switch groupBy {
	case CostGroupByProject:
		return nonEmptyCostKey(record.Attribution.Project, "project"), displayCostKey(record.Attribution.Project)
	case CostGroupByEnvironment:
		return nonEmptyCostKey(record.Attribution.Environment, "environment"), displayCostKey(record.Attribution.Environment)
	case CostGroupByDomain:
		return nonEmptyCostKey(record.Attribution.Domain, "domain"), displayCostKey(record.Attribution.Domain)
	case CostGroupByOwner:
		return nonEmptyCostKey(record.Attribution.Owner, "owner"), displayCostKey(record.Attribution.Owner)
	case CostGroupByPipeline:
		id := nonEmptyCostKey(record.Attribution.PipelineID, "pipeline")
		return id, costLookupName(names, "pipeline", id)
	case CostGroupByAsset:
		id := nonEmptyCostKey(record.Attribution.AssetID, "asset")
		return id, costLookupName(names, "asset", id)
	default:
		return string(record.Category), CostCategoryLabel(record.Category)
	}
}

func nonEmptyCostKey(value, fallback string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed != "" {
		return trimmed
	}
	return "unattributed-" + fallback
}

func displayCostKey(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "未归集"
	}
	return trimmed
}

func costLookupName(names map[string]string, kind, id string) string {
	if strings.HasPrefix(id, "unattributed-") {
		return "未归集"
	}
	if name := strings.TrimSpace(names[kind+":"+id]); name != "" {
		return name
	}
	return id
}

// costNameIndex 从快照构造 Pipeline / Asset 的展示名索引。
func costNameIndex(snapshot Snapshot) map[string]string {
	names := make(map[string]string, len(snapshot.Pipelines)+len(snapshot.Assets))
	for _, pipeline := range snapshot.Pipelines {
		names["pipeline:"+pipeline.ID] = pipeline.Name
	}
	for _, asset := range snapshot.Assets {
		names["asset:"+asset.ID] = asset.Name
	}
	return names
}

// buildCostSummary 按查询条件聚合成本记录。三种口径分别累计，从不合并。
func buildCostSummary(records []CostRecord, query CostQuery, names map[string]string) CostSummary {
	allowed := map[CostBasisKind]bool{}
	for _, kind := range query.Basis.Kinds() {
		allowed[kind] = true
	}
	type accumulator struct {
		key         string
		label       string
		amounts     map[CostBasisKind]*CostBasisSlice
		recordCount int
		details     []CostRecord
		truncated   bool
	}
	groups := map[string]*accumulator{}
	totals := map[CostBasisKind]*CostBasisSlice{}
	maxDelay := 0
	recordCount := 0

	addSlice := func(target map[CostBasisKind]*CostBasisSlice, record CostRecord, amount float64) *CostBasisSlice {
		slice, ok := target[record.Basis]
		if !ok {
			slice = &CostBasisSlice{
				Basis:          record.Basis,
				BasisLabel:     CostBasisLabel(record.Basis),
				Currency:       record.Currency,
				IsEstimate:     true,
				BillingStatus:  record.BillingStatus,
				DataDelayHours: record.DataDelayHours,
			}
			target[record.Basis] = slice
		}
		slice.Amount += amount
		slice.RecordCount++
		if record.DataDelayHours > slice.DataDelayHours {
			slice.DataDelayHours = record.DataDelayHours
		}
		return slice
	}

	for _, record := range records {
		if !allowed[record.Basis] {
			continue
		}
		amount, ok := recordOverlapAmount(record, query.From, query.To)
		if !ok {
			continue
		}
		key, label := costGroupKey(record, query.GroupBy, names)
		group, exists := groups[key]
		if !exists {
			group = &accumulator{key: key, label: label, amounts: map[CostBasisKind]*CostBasisSlice{}}
			groups[key] = group
		}
		addSlice(group.amounts, record, amount)
		group.recordCount++
		if len(group.details) < costGroupDetailLimit {
			group.details = append(group.details, record)
		} else {
			group.truncated = true
		}
		addSlice(totals, record, amount)
		recordCount++
		if record.DataDelayHours > maxDelay {
			maxDelay = record.DataDelayHours
		}
	}

	groupList := make([]CostGroup, 0, len(groups))
	for _, group := range groups {
		slices := make([]CostBasisSlice, 0, len(group.amounts))
		for _, kind := range CostBasisKinds() {
			if slice, ok := group.amounts[kind]; ok {
				slice.Amount = roundTo(slice.Amount, 2)
				slices = append(slices, *slice)
			}
		}
		delay := 0
		for _, slice := range slices {
			if slice.DataDelayHours > delay {
				delay = slice.DataDelayHours
			}
		}
		detailNote := ""
		if group.truncated {
			detailNote = fmt.Sprintf("明细仅保留前 %d 条原始记录；分组金额按查询窗口交集折算。", costGroupDetailLimit)
		}
		groupList = append(groupList, CostGroup{
			Key:             group.key,
			Label:           group.label,
			Dimension:       query.GroupBy,
			Amounts:         slices,
			RecordCount:     group.recordCount,
			Currency:        "CNY",
			DataDelayHours:  delay,
			Detail:          group.details,
			DetailTruncated: group.truncated,
			DetailNote:      detailNote,
		})
	}
	sortCostGroups(groupList, query.Basis)

	totalSlices := make([]CostBasisSlice, 0, len(totals))
	for _, kind := range CostBasisKinds() {
		if slice, ok := totals[kind]; ok {
			slice.Amount = roundTo(slice.Amount, 2)
			totalSlices = append(totalSlices, *slice)
		}
	}
	mixed := len(totalSlices) > 1
	mixedNote := ""
	switch {
	case mixed:
		mixedNote = buildCostMixedBasisNote(totalSlices)
	case query.Basis == CostBasisFilterAll:
		mixedNote = "当前窗口仅包含一种口径，未发生口径混合。"
	}

	windowLabel := fmt.Sprintf("%s ~ %s", query.From.UTC().Format("2006-01-02 15:04"), query.To.UTC().Format("2006-01-02 15:04"))
	evidence := demoCostEvidence(fmt.Sprintf("成本汇总 · %s · groupBy=%s · basis=%s · 非实时", windowLabel, query.GroupBy, query.Basis))
	note := "三种口径分别列示，禁止相加。分组明细保留原始成本记录；分组金额按查询窗口交集折算。"
	if query.GroupBy == CostGroupByAsset && len(groupList) == 1 && groupList[0].Key == "unattributed-asset" {
		note += " 当前口径没有资产级归集，资产维度显示为未归集。"
	}
	return CostSummary{
		GroupBy:          query.GroupBy,
		GroupByLabel:     CostGroupByLabel(query.GroupBy),
		BasisFilter:      query.Basis,
		BasisFilterLabel: CostBasisFilterLabel(query.Basis),
		From:             query.From,
		To:               query.To,
		WindowLabel:      windowLabel,
		Currency:         "CNY",
		Groups:           groupList,
		Totals:           totalSlices,
		MixedBasis:       mixed,
		MixedBasisNote:   mixedNote,
		RecordCount:      recordCount,
		DataDelayHours:   maxDelay,
		DelayNote:        costDelayNote(maxDelay),
		IsRealTime:       false,
		TelemetryNote:    CostTelemetryNote,
		Source:           "内置成本演示数据",
		Note:             note,
		Evidence:         evidence,
	}
}

const costGroupDetailLimit = 12

// sortCostGroups 按单一口径金额从大到小排序；basis=all 时按 estimate 排序（不使用混合合计）。
func sortCostGroups(groups []CostGroup, filter CostBasisFilter) {
	sortKey := func(group CostGroup) float64 {
		preferred := CostBasisEstimate
		if filter != CostBasisFilterAll {
			preferred = CostBasisKind(filter)
		}
		if amount, ok := costGroupAmount(group, preferred); ok {
			return amount
		}
		for _, kind := range []CostBasisKind{CostBasisEstimate, CostBasisActualBilling, CostBasisForecast} {
			if amount, ok := costGroupAmount(group, kind); ok {
				return amount
			}
		}
		return 0
	}
	sort.SliceStable(groups, func(i, j int) bool {
		left, right := sortKey(groups[i]), sortKey(groups[j])
		if left != right {
			return left > right
		}
		return groups[i].Key < groups[j].Key
	})
}

// costGroupAmount 返回分组在某一口径下的金额；该口径不存在时返回 false。
func costGroupAmount(group CostGroup, basis CostBasisKind) (float64, bool) {
	for _, slice := range group.Amounts {
		if slice.Basis == basis {
			return slice.Amount, true
		}
	}
	return 0, false
}

// buildCostMixedBasisNote 生成混合口径组成说明。说明必须点明「禁止相加」。
func buildCostMixedBasisNote(totals []CostBasisSlice) string {
	parts := make([]string, 0, len(totals))
	for _, slice := range totals {
		parts = append(parts, fmt.Sprintf("%s %s（%d 条记录）", slice.BasisLabel, formatCostMoney(slice.Amount, slice.Currency), slice.RecordCount))
	}
	return "混合口径：" + strings.Join(parts, "；") + "。三种口径分别列示，禁止相加；任何卡片、图表或合计都不会把估算与实际账单合并成一个数。"
}

// costDelayNote 生成延迟披露文案。
func costDelayNote(hours int) string {
	if hours <= 0 {
		return "成本不是实时遥测：当前窗口没有可用的延迟样本；仍需按非实时成本视图解读。"
	}
	return fmt.Sprintf("成本不是实时遥测：当前窗口纳入记录的最大延迟为 %d 小时；实际账单口径最长 72 小时。", hours)
}

// formatCostMoney 生成稳定的金额文案，用于后端说明文字（前端有独立的格式化函数）。
func formatCostMoney(amount float64, currency string) string {
	symbol := ""
	if currency == "CNY" || currency == "" {
		symbol = "¥"
	}
	return fmt.Sprintf("%s%.2f", symbol, amount)
}

// ---------------------------------------------------------------------------
// 预算计算
// ---------------------------------------------------------------------------

// sumCostForScope 汇总指定作用域、周期与口径的成本。onlyBasis 为空表示所有口径，
// 但调用方每次只会传入一个口径，避免跨口径相加。
func sumCostForScope(records []CostRecord, scope BudgetScope, value string, from, to time.Time, basis CostBasisKind) float64 {
	total := 0.0
	for _, record := range records {
		if record.Basis != basis {
			continue
		}
		if !costAttributionMatches(record.Attribution, scope, value) {
			continue
		}
		if amount, ok := recordOverlapAmount(record, from, to); ok {
			total += amount
		}
	}
	return roundTo(total, 2)
}

// costAttributionMatches 判断成本归集是否落在预算作用域内。
func costAttributionMatches(attribution CostAttribution, scope BudgetScope, value string) bool {
	switch scope {
	case BudgetScopeGlobal:
		return true
	case BudgetScopeProject:
		return attribution.Project == value
	case BudgetScopeEnvironment:
		return attribution.Environment == value
	case BudgetScopeDomain:
		return attribution.Domain == value
	case BudgetScopeOwner:
		return attribution.Owner == value
	case BudgetScopePipeline:
		return attribution.PipelineID == value
	default:
		return false
	}
}

// buildDemoBudget 由预算定义与成本记录计算消耗、进度、状态与预测超支。
func buildDemoBudget(seed budgetSeed, records []CostRecord, now time.Time) Budget {
	periodStart := now.Add(-30 * 24 * time.Hour)
	periodEnd := now
	forecastStart := now
	forecastEnd := now.Add(CostForecastHorizonDays * 24 * time.Hour)
	consumedActual := sumCostForScope(records, seed.Scope, seed.ScopeValue, periodStart, periodEnd, CostBasisActualBilling)
	consumedEstimate := sumCostForScope(records, seed.Scope, seed.ScopeValue, periodStart, periodEnd, CostBasisEstimate)
	forecastAmount := sumCostForScope(records, seed.Scope, seed.ScopeValue, forecastStart, forecastEnd, CostBasisForecast)
	limit := seed.LimitAmount
	if limit <= 0 {
		// 由目标进度反推限额，确保演示预算分别落在健康 / 接近超支 / 已超支形态。
		if consumedEstimate > 0 && seed.TargetProgress > 0 {
			limit = math.Round((consumedEstimate/seed.TargetProgress)/100) * 100
		} else {
			limit = 1000
		}
	}
	progressActual := 0.0
	progressEstimate := 0.0
	if limit > 0 {
		progressActual = roundTo(consumedActual/limit*100, 2)
		progressEstimate = roundTo(consumedEstimate/limit*100, 2)
	}
	forecastProgress := 0.0
	if limit > 0 {
		forecastProgress = roundTo(forecastAmount/limit*100, 2)
	}
	status := BudgetStatusHealthy
	worst := math.Max(progressActual, progressEstimate)
	switch {
	case worst >= 100:
		status = BudgetStatusOverBudget
	case worst >= seed.AlertThreshold:
		status = BudgetStatusNearLimit
	}
	statusReason := fmt.Sprintf("估算口径已消耗 %.1f%%，实际账单口径已消耗 %.1f%%（账单最长延迟 72 小时）；判定阈值：≥ %.0f%% 接近超支，≥ 100%% 已超支。", progressEstimate, progressActual, seed.AlertThreshold)
	var overageAt *time.Time
	overageNote := "预测周期末未超支。"
	forecastMethod := "线性外推：按最近 30 天趋势与预测口径下一周期 30 天合计推导；规则外推，不是机器学习，也不是账单。"
	if forecastAmount > limit && limit > 0 {
		offset := time.Duration(float64(forecastEnd.Sub(forecastStart)) * (limit / forecastAmount))
		at := forecastStart.Add(offset).Truncate(time.Hour)
		if at.After(forecastEnd) {
			at = forecastEnd
		}
		overageAt = &at
		overageNote = fmt.Sprintf("按预测口径线性外推，预计下一周期 %s 超过限额；预测周期末金额 %s。", at.Format("2006-01-02 15:04"), formatCostMoney(forecastAmount, "CNY"))
	} else if forecastAmount > 0 {
		overageNote = fmt.Sprintf("预测下一周期末 %s，占限额 %.1f%%，未触发超支。", formatCostMoney(forecastAmount, "CNY"), forecastProgress)
	}
	delayNote := "实际账单口径最长延迟 72 小时；预算的「实际已消耗」可能低于估算已消耗，不能把两者相加。"
	return Budget{
		ID:                      seed.ID,
		Name:                    seed.Name,
		Scope:                   seed.Scope,
		ScopeValue:              seed.ScopeValue,
		ScopeLabel:              BudgetScopeLabel(seed.Scope),
		LimitAmount:             limit,
		Currency:                "CNY",
		Period:                  "rolling-30d",
		PeriodLabel:             "滚动 30 天（截至当前）",
		PeriodStart:             periodStart,
		PeriodEnd:               periodEnd,
		ConsumedActual:          consumedActual,
		ConsumedEstimate:        consumedEstimate,
		ProgressActual:          progressActual,
		ProgressEstimate:        progressEstimate,
		ForecastBasis:           CostBasisForecast,
		ForecastBasisLabel:      CostBasisLabel(CostBasisForecast),
		ForecastPeriodStart:     forecastStart,
		ForecastPeriodEnd:       forecastEnd,
		ForecastPeriodEndAmount: forecastAmount,
		ForecastProgress:        forecastProgress,
		ForecastOverageAt:       overageAt,
		ForecastOverageNote:     overageNote,
		ForecastMethod:          forecastMethod,
		Status:                  status,
		StatusLabel:             BudgetStatusLabel(status),
		StatusReason:            statusReason,
		AlertThreshold:          seed.AlertThreshold,
		HardLimit:               seed.HardLimit,
		QuotaEnforced:           seed.QuotaEnforced,
		DataDelayHours:          72,
		DelayNote:               delayNote,
		Note:                    seed.Note,
		Evidence:                demoCostEvidence("预算 · 滚动 30 天周期 · 实际账单延迟 72 小时"),
	}
}

// ---------------------------------------------------------------------------
// 单位经济性计算
// ---------------------------------------------------------------------------

// unitMetric 构造一个单位成本指标；denominator 为 0 时返回 not-applicable。
func unitMetric(id, label string, numerator float64, categories []CostCategory, denominator float64, denominatorUnit, denominatorLabel, denominatorSource, windowLabel, note string, delayHours int) UnitMetric {
	categoryLabels := make([]string, len(categories))
	for index, category := range categories {
		categoryLabels[index] = CostCategoryLabel(category)
	}
	metric := UnitMetric{
		ID:                      id,
		Label:                   label,
		NumeratorAmount:         roundTo(numerator, 2),
		NumeratorBasis:          CostBasisEstimate,
		NumeratorBasisLabel:     CostBasisLabel(CostBasisEstimate),
		NumeratorCategories:     append([]CostCategory{}, categories...),
		NumeratorCategoryLabels: categoryLabels,
		Currency:                "CNY",
		Denominator:             denominator,
		DenominatorUnit:         denominatorUnit,
		DenominatorLabel:        denominatorLabel,
		DenominatorSource:       denominatorSource,
		State:                   UnitMetricOK,
		Window:                  windowLabel,
		Note:                    note,
		DataDelayHours:          delayHours,
		Evidence:                demoCostEvidence(fmt.Sprintf("单位经济性 · %s · %s", label, windowLabel)),
	}
	if denominator <= 0 {
		metric.State = UnitMetricNotApplicable
		metric.Value = nil
		metric.Reason = "分母为 0：无法计算单位成本，返回 not-applicable，不返回 0 或无穷大。"
		return metric
	}
	value := numerator / denominator
	metric.Value = floatPtr(roundTo(value, 4))
	return metric
}

// sumEstimateForCategories 汇总指定类别的估算成本（只使用 estimate 口径）。
func sumEstimateForCategories(records []CostRecord, from, to time.Time, categories ...CostCategory) float64 {
	selected := map[CostCategory]bool{}
	for _, category := range categories {
		selected[category] = true
	}
	total := 0.0
	for _, record := range records {
		if record.Basis != CostBasisEstimate || !selected[record.Category] {
			continue
		}
		if amount, ok := recordOverlapAmount(record, from, to); ok {
			total += amount
		}
	}
	return roundTo(total, 2)
}

// maxEstimateDelayForCategories 返回一组类别的最大估算延迟。
func maxEstimateDelayForCategories(categories ...CostCategory) int {
	delay := 0
	for _, category := range categories {
		if candidate := CostCategoryEstimateDelayHours(category); candidate > delay {
			delay = candidate
		}
	}
	if delay == 0 {
		return 24
	}
	return delay
}

// ---------------------------------------------------------------------------
// 异常计算
// ---------------------------------------------------------------------------

const (
	costAnomalyThresholdPercent = 25.0
	costAnomalyMinimumDelta     = 500.0
	costAnomalyMinimumSample    = 7
)

// costAnomalyEvaluation 是一个成本类别在当前窗口与基线窗口的对比结果。
type costAnomalyEvaluation struct {
	category      CostCategory
	current       float64
	baseline      float64
	currentByPipe map[string]float64
	baseByPipe    map[string]float64
	sampleDays    map[time.Time]bool
}

// buildCostAnomalies 按规则 / 阈值判定成本异常。
//   - 只使用 estimate 口径，当前窗口与前一同长窗口对比；
//   - 判定条件：环比上升 ≥ 25%、绝对增额 ≥ ¥500、当前窗口至少 7 天样本；
//   - 至少返回「一个满足阈值的异常」与「一个样本不足的观察项」（如数据存在）；
//   - 绝不声称机器学习。
func buildCostAnomalies(records []CostRecord, window CostWindow, now time.Time, names map[string]string) []CostAnomaly {
	duration := window.Duration()
	currentFrom := now.Add(-duration)
	baselineFrom := currentFrom.Add(-duration)
	evaluations := map[CostCategory]*costAnomalyEvaluation{}
	sampleDay := func(at time.Time) time.Time {
		return at.UTC().Truncate(24 * time.Hour)
	}
	getEvaluation := func(category CostCategory) *costAnomalyEvaluation {
		evaluation, ok := evaluations[category]
		if !ok {
			evaluation = &costAnomalyEvaluation{
				category:      category,
				currentByPipe: map[string]float64{},
				baseByPipe:    map[string]float64{},
				sampleDays:    map[time.Time]bool{},
			}
			evaluations[category] = evaluation
		}
		return evaluation
	}
	for _, record := range records {
		if record.Basis != CostBasisEstimate {
			continue
		}
		evaluation := getEvaluation(record.Category)
		pipelineID := nonEmptyCostKey(record.Attribution.PipelineID, "pipeline")
		if amount, ok := recordOverlapAmount(record, currentFrom, now); ok {
			evaluation.current += amount
			evaluation.currentByPipe[pipelineID] += amount
			evaluation.sampleDays[sampleDay(record.From)] = true
		}
		if amount, ok := recordOverlapAmount(record, baselineFrom, currentFrom); ok {
			evaluation.baseline += amount
			evaluation.baseByPipe[pipelineID] += amount
		}
	}
	type candidate struct {
		anomaly    CostAnomaly
		evaluation *costAnomalyEvaluation
	}
	sufficient := make([]candidate, 0)
	insufficient := make([]candidate, 0)
	for _, evaluation := range evaluations {
		sampleSize := len(evaluation.sampleDays)
		isSufficient := sampleSize >= costAnomalyMinimumSample && evaluation.baseline > 0 && evaluation.current > 0
		anomaly := newCostAnomaly(*evaluation, window, now, currentFrom, baselineFrom, names, sampleSize, isSufficient)
		if isSufficient {
			change := 0.0
			if anomaly.ChangeRate != nil {
				change = *anomaly.ChangeRate
			}
			if change >= costAnomalyThresholdPercent && evaluation.current-evaluation.baseline >= costAnomalyMinimumDelta {
				sufficient = append(sufficient, candidate{anomaly: anomaly, evaluation: evaluation})
			}
		} else {
			insufficient = append(insufficient, candidate{anomaly: anomaly, evaluation: evaluation})
		}
	}
	sort.SliceStable(sufficient, func(i, j int) bool {
		left, right := 0.0, 0.0
		if sufficient[i].anomaly.ChangeRate != nil {
			left = *sufficient[i].anomaly.ChangeRate
		}
		if sufficient[j].anomaly.ChangeRate != nil {
			right = *sufficient[j].anomaly.ChangeRate
		}
		return left > right
	})
	// 满足阈值的异常最多返回 2 个，避免演示数据制造噪声。
	if len(sufficient) > 2 {
		sufficient = sufficient[:2]
	}
	results := make([]CostAnomaly, 0, len(sufficient)+2)
	for _, item := range sufficient {
		results = append(results, item.anomaly)
	}
	// 样本不足项：优先模型调用（明确未接入真实调用），其次当前金额最高的类别。
	sort.SliceStable(insufficient, func(i, j int) bool {
		leftModel := insufficient[i].anomaly.Category == CostCategoryModelInference
		rightModel := insufficient[j].anomaly.Category == CostCategoryModelInference
		if leftModel != rightModel {
			return leftModel
		}
		return insufficient[i].evaluation.current > insufficient[j].evaluation.current
	})
	limit := 2
	if len(results) >= 2 {
		limit = 1
	}
	for index, item := range insufficient {
		if index >= limit {
			break
		}
		results = append(results, item.anomaly)
	}
	return results
}

// newCostAnomaly 由一次类别窗口对比构造异常载荷。sampleSufficient=false 时
// ChangeRate 为空，Conclusion 明确不生成确定异常结论。
func newCostAnomaly(evaluation costAnomalyEvaluation, window CostWindow, now, from, baselineFrom time.Time, names map[string]string, sampleSize int, sampleSufficient bool) CostAnomaly {
	current := roundTo(evaluation.current, 2)
	baseline := roundTo(evaluation.baseline, 2)
	delta := roundTo(current-baseline, 2)
	var changeRate *float64
	if baseline > 0 {
		rate := roundTo(delta/baseline*100, 2)
		changeRate = &rate
	}
	contributors := make([]CostAnomalyContributor, 0)
	positiveDelta := 0.0
	pipelineIDs := make([]string, 0, len(evaluation.currentByPipe))
	for pipelineID := range evaluation.currentByPipe {
		pipelineIDs = append(pipelineIDs, pipelineID)
	}
	sort.Strings(pipelineIDs)
	for _, pipelineID := range pipelineIDs {
		currentAmount := evaluation.currentByPipe[pipelineID]
		baselineAmount := evaluation.baseByPipe[pipelineID]
		itemDelta := currentAmount - baselineAmount
		if itemDelta > 0 {
			positiveDelta += itemDelta
		}
		contributors = append(contributors, CostAnomalyContributor{
			Dimension:      CostGroupByPipeline,
			Key:            pipelineID,
			Label:          costLookupName(names, "pipeline", pipelineID),
			CurrentAmount:  roundTo(currentAmount, 2),
			BaselineAmount: roundTo(baselineAmount, 2),
			Delta:          roundTo(itemDelta, 2),
			Currency:       "CNY",
		})
	}
	for index := range contributors {
		if positiveDelta > 0 && contributors[index].Delta > 0 {
			contributors[index].Share = roundTo(contributors[index].Delta/positiveDelta*100, 2)
		}
	}
	sort.SliceStable(contributors, func(i, j int) bool {
		if contributors[i].Delta != contributors[j].Delta {
			return contributors[i].Delta > contributors[j].Delta
		}
		return contributors[i].Key < contributors[j].Key
	})
	delay := CostCategoryEstimateDelayHours(evaluation.category)
	scope := "全部分组"
	rule := fmt.Sprintf("阈值规则：当前窗口估算成本相对前一同长窗口上升 ≥ %.0f%%，且绝对增额 ≥ %s。", costAnomalyThresholdPercent, formatCostMoney(costAnomalyMinimumDelta, "CNY"))
	method := fmt.Sprintf("规则 / 阈值判定（环比阈值 %.0f%% + 最小增额 %s + 最少 %d 天样本），不是机器学习。", costAnomalyThresholdPercent, formatCostMoney(costAnomalyMinimumDelta, "CNY"), costAnomalyMinimumSample)
	conclusion := ""
	note := ""
	if sampleSufficient {
		conclusion = fmt.Sprintf("按阈值规则判定为成本上升异常：当前 %s，基线 %s，环比 %+.2f%%。", formatCostMoney(current, "CNY"), formatCostMoney(baseline, "CNY"), *changeRate)
		note = fmt.Sprintf("窗口 %s 对比前一同长窗口；贡献者按 Pipeline 的增额排序，占比以正向增额合计为分母。成本数据延迟 %d 小时。", window.Label(), delay)
	} else {
		reason := "样本不足"
		if sampleSize < costAnomalyMinimumSample {
			reason = fmt.Sprintf("当前窗口仅有 %d 天样本，低于最少 %d 天", sampleSize, costAnomalyMinimumSample)
		} else if baseline <= 0 {
			reason = "前一同长窗口没有可用基线"
		}
		conclusion = fmt.Sprintf("样本不足：%s；不生成确定异常结论，仅保留观察值。", reason)
		note = fmt.Sprintf("窗口 %s 对比前一同长窗口；成本数据延迟 %d 小时。规则不声称机器学习；样本补齐后才会给出确定判定。", window.Label(), delay)
	}
	return CostAnomaly{
		ID:                fmt.Sprintf("cost-anomaly-%s-%s", evaluation.category, window),
		Category:          evaluation.category,
		CategoryLabel:     CostCategoryLabel(evaluation.category),
		Scope:             scope,
		Window:            window,
		WindowLabel:       window.Label(),
		From:              from,
		To:                now,
		BaselineFrom:      baselineFrom,
		BaselineTo:        from,
		Basis:             CostBasisEstimate,
		BasisLabel:        CostBasisLabel(CostBasisEstimate),
		CurrentAmount:     current,
		BaselineAmount:    baseline,
		Delta:             delta,
		ChangeRate:        changeRate,
		Currency:          "CNY",
		Rule:              rule,
		RuleType:          "relative-change-threshold",
		ThresholdPercent:  costAnomalyThresholdPercent,
		MinimumDelta:      costAnomalyMinimumDelta,
		IsMachineLearning: false,
		Method:            method,
		Contributors:      contributors,
		ContributorCount:  len(contributors),
		SampleSize:        sampleSize,
		MinimumSample:     costAnomalyMinimumSample,
		SampleSufficient:  sampleSufficient,
		Conclusion:        conclusion,
		DataDelayHours:    delay,
		DelayNote:         costDelayNote(delay),
		Note:              note,
		Evidence:          demoCostEvidence(fmt.Sprintf("成本异常 · %s · %s · 规则判定", CostCategoryLabel(evaluation.category), window.Label())),
	}
}

// ---------------------------------------------------------------------------
// 状态查询接口
// ---------------------------------------------------------------------------

// CostSummary 返回成本汇总。三种口径分别列示；basis=all 时给出 mixedBasis 与组成说明。
func (s *State) CostSummary(query CostQuery) Record[CostSummary] {
	s.mu.RLock()
	defer s.mu.RUnlock()
	names := costNameIndex(s.snapshot)
	summary := buildCostSummary(s.costs.records, query, names)
	return NewRecord(&summary, summary.Evidence)
}

// CostBudgets 返回预算集合。
func (s *State) CostBudgets() Collection[Budget] {
	s.mu.RLock()
	defer s.mu.RUnlock()
	budgets := cloneBudgets(s.costs.budgets)
	return NewCollection(budgets, demoCostEvidence("预算 · 滚动 30 天周期 · 实际账单延迟 72 小时"))
}

// cloneBudgets 深拷贝预算中的时间指针，避免调用方修改共享演示状态。
func cloneBudgets(in []Budget) []Budget {
	out := make([]Budget, len(in))
	copy(out, in)
	for index := range out {
		if in[index].ForecastOverageAt != nil {
			at := *in[index].ForecastOverageAt
			out[index].ForecastOverageAt = &at
		}
	}
	return out
}

// CostUnitEconomics 返回指定窗口的单位经济性。分子只使用估算口径；分母为 0 时
// 对应指标返回 not-applicable。
func (s *State) CostUnitEconomics(window CostWindow) Record[UnitEconomics] {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now()
	from := now.Add(-window.Duration())
	events, successfulRuns := s.runDenominatorsLocked(from, now)
	tableCount := len(s.snapshot.Assets)
	computeCategories := []CostCategory{CostCategoryStreamCompute, CostCategoryBatchCompute}
	storageCategories := []CostCategory{CostCategoryStorage, CostCategoryMetadata, CostCategoryMaintenance}
	servingCategories := []CostCategory{CostCategorySQLWarehouse, CostCategoryServerless}

	computeCost := sumEstimateForCategories(s.costs.records, from, now, computeCategories...)
	storageCost := sumEstimateForCategories(s.costs.records, from, now, storageCategories...)
	servingCost := sumEstimateForCategories(s.costs.records, from, now, servingCategories...)

	computeDelay := maxEstimateDelayForCategories(computeCategories...)
	storageDelay := maxEstimateDelayForCategories(storageCategories...)
	servingDelay := maxEstimateDelayForCategories(servingCategories...)

	eventsDenominator := float64(events)
	millionEvents := eventsDenominator / 1_000_000
	metrics := []UnitMetric{
		unitMetric(
			"per-million-events", "每百万事件成本",
			computeCost, computeCategories,
			millionEvents, "百万事件", "窗口内成功运行处理的输入事件数",
			"步骤 07 运行历史 · 成功运行的 inputRows 汇总（估算窗口）",
			window.Label(), "分子只含流计算与批处理的估算成本；分母来自运行历史，无成功运行时分母为 0。", computeDelay,
		),
		unitMetric(
			"per-successful-run", "每次成功运行成本",
			computeCost, computeCategories,
			float64(successfulRuns), "次成功运行", "窗口内成功的运行次数",
			"步骤 07 运行历史 · status=succeeded 的运行计数",
			window.Label(), "分子只含流计算与批处理的估算成本；分母不含失败、取消与跳过的运行。", computeDelay,
		),
		unitMetric(
			"per-core-table", "每张核心表成本",
			storageCost, storageCategories,
			float64(tableCount), "张核心表", "当前演示目录中的核心表数量",
			"内置演示目录 · 核心表计数",
			window.Label(), "分子只含存储、元数据与自动维护的估算成本；分母是目录中的核心表数量。", storageDelay,
		),
		unitMetric(
			"per-consumer", "每个消费者成本",
			servingCost, servingCategories,
			0, "个消费者", "可归集的消费者数量",
			"内置成本演示数据 · 未按消费者归集归因（分母 0）",
			window.Label(), "演示成本数据没有把 SQL Warehouse 与 Serverless 成本归集到消费者，分母为 0，因此不产生单消费者成本结论。", servingDelay,
		),
	}
	maxDelay := 0
	for _, metric := range metrics {
		if metric.DataDelayHours > maxDelay {
			maxDelay = metric.DataDelayHours
		}
	}
	evidence := demoCostEvidence(fmt.Sprintf("单位经济性 · %s · 估算口径分子", window.Label()))
	result := UnitEconomics{
		Window:              window,
		WindowLabel:         window.Label(),
		From:                from,
		To:                  now,
		Currency:            "CNY",
		NumeratorBasis:      CostBasisEstimate,
		NumeratorBasisLabel: CostBasisLabel(CostBasisEstimate),
		Metrics:             metrics,
		DataDelayHours:      maxDelay,
		DelayNote:           costDelayNote(maxDelay),
		IsRealTime:          false,
		TelemetryNote:       CostTelemetryNote,
		Source:              "内置成本演示数据",
		Note:                "单位经济性只使用估算口径作为分子，避免把实际账单与估算相加；实际账单口径需要单独计算。分母为 0 的指标返回 not-applicable。",
		Evidence:            evidence,
	}
	return NewRecord(&result, evidence)
}

// runDenominatorsLocked 汇总窗口内成功运行的输入事件数与成功运行次数。
// 调用方必须已持有读锁。
func (s *State) runDenominatorsLocked(from, to time.Time) (int64, int) {
	var events int64
	successful := 0
	for _, history := range s.runs {
		if history == nil {
			continue
		}
		for _, run := range history.Runs {
			if run.Status != RunStatusSucceeded || run.StartedAt == nil {
				continue
			}
			started := *run.StartedAt
			if started.Before(from) || started.After(to) {
				continue
			}
			successful++
			events += run.InputRows
		}
	}
	return events, successful
}

// CostAnomalies 返回规则判定的成本异常集合。
func (s *State) CostAnomalies(window CostWindow) Collection[CostAnomaly] {
	s.mu.RLock()
	defer s.mu.RUnlock()
	names := costNameIndex(s.snapshot)
	now := time.Now()
	anomalies := buildCostAnomalies(s.costs.records, window, now, names)
	return NewCollection(anomalies, demoCostEvidence(fmt.Sprintf("成本异常 · %s · 规则 / 阈值判定，非机器学习", window.Label())))
}

// ---------------------------------------------------------------------------
// 演示数据
// ---------------------------------------------------------------------------

// costDomain 是成本演示域：成本记录与预算。不进入 2 秒 SSE 快照。
type costDomain struct {
	records []CostRecord
	budgets []Budget
}

// costSeed 是一条成本演示种子：按天生成 estimate / actual-billing 记录，
// 并生成一条未来 30 天的 forecast 记录。
type costSeed struct {
	category       CostCategory
	attribution    CostAttribution
	dailyEstimate  float64
	recentTrend    float64
	longTermTrend  float64
	forecastFactor float64
	historyDays    int
	bases          []CostBasisKind
	note           string
}

// budgetSeed 是预算演示种子；LimitAmount 为 0 时按 TargetProgress 反推限额。
type budgetSeed struct {
	ID             string
	Name           string
	Scope          BudgetScope
	ScopeValue     string
	TargetProgress float64
	LimitAmount    float64
	AlertThreshold float64
	HardLimit      bool
	QuotaEnforced  bool
	Note           string
}

// demoCostEvidence 构造成本演示证据：来源固定为内置成本演示数据，
// 观测时间为空，isEstimate=true，并披露可用范围。
func demoCostEvidence(window string) EvidenceMeta {
	return DemoEvidence(
		"内置成本演示数据",
		window,
		WithUnit("CNY"),
		WithRetention(fmt.Sprintf("最近 %d 天（演示数据）", CostAvailableHistoryDays)),
	)
}

// demoCosts 构造成本演示域：覆盖全部 13 个类别、5 个项目、3 个环境、5 个 Owner，
// 并生成健康 / 接近超支 / 已超支三类预算与预测超支时间。
func demoCosts(now time.Time) *costDomain {
	records := make([]CostRecord, 0, 27*90)
	for index, seed := range demoCostSeeds() {
		records = append(records, buildCostRecords(seed, index, now)...)
	}
	budgets := make([]Budget, 0, 4)
	for _, seed := range demoBudgetSeeds() {
		budgets = append(budgets, buildDemoBudget(seed, records, now))
	}
	return &costDomain{records: records, budgets: budgets}
}

// buildCostRecords 为一条种子生成历史估算 / 实际账单记录与未来预测记录。
func buildCostRecords(seed costSeed, seedIndex int, now time.Time) []CostRecord {
	historyDays := seed.historyDays
	if historyDays <= 0 {
		historyDays = CostAvailableHistoryDays - 30
	}
	bases := seed.bases
	if len(bases) == 0 {
		bases = CostBasisKinds()
	}
	include := func(kind CostBasisKind) bool {
		for _, candidate := range bases {
			if candidate == kind {
				return true
			}
		}
		return false
	}
	trendFor := func(daysAgo int) float64 {
		trend := 1.0
		if seed.longTermTrend > 0 && daysAgo < 30 {
			trend *= seed.longTermTrend
		}
		if seed.recentTrend > 0 && daysAgo < 7 {
			trend *= seed.recentTrend
		}
		return trend
	}
	variation := func(daysAgo int) float64 {
		return 1 + 0.04*math.Sin(float64(daysAgo)*0.83+float64(seedIndex)*1.7)
	}
	forecastFactor := seed.forecastFactor
	if forecastFactor <= 0 {
		forecastFactor = 1.18
	}
	records := make([]CostRecord, 0, historyDays*2+1)
	for daysAgo := historyDays - 1; daysAgo >= 0; daysAgo-- {
		end := now.Add(-time.Duration(daysAgo) * 24 * time.Hour)
		start := end.Add(-24 * time.Hour)
		estimate := seed.dailyEstimate * variation(daysAgo) * trendFor(daysAgo)
		if include(CostBasisEstimate) {
			records = append(records, newCostRecord(seed, seedIndex, CostBasisEstimate, start, end, estimate))
		}
		// 实际账单至少延迟 72 小时：最近 3 天只有估算，没有账单。
		if include(CostBasisActualBilling) && daysAgo >= 3 {
			records = append(records, newCostRecord(seed, seedIndex, CostBasisActualBilling, start, end, estimate*1.03))
		}
	}
	if include(CostBasisForecast) {
		start := now
		end := now.Add(CostForecastHorizonDays * 24 * time.Hour)
		amount := seed.dailyEstimate * float64(CostForecastHorizonDays) * forecastFactor
		records = append(records, newCostRecord(seed, seedIndex, CostBasisForecast, start, end, amount))
	}
	return records
}

// newCostRecord 装配一条带证据的成本记录。
func newCostRecord(seed costSeed, seedIndex int, basis CostBasisKind, from, to time.Time, amount float64) CostRecord {
	delay := CostBasisDelayHours(basis, seed.category)
	window := fmt.Sprintf("%s ~ %s", from.UTC().Format("2006-01-02 15:04"), to.UTC().Format("2006-01-02 15:04"))
	note := "演示成本记录：不是真实账单。"
	if basis == CostBasisActualBilling {
		note = "按账单口径编排的演示记录：不是真实账单；真实账单最长延迟 72 小时。"
	} else if basis == CostBasisForecast {
		note = "预测口径：按最近趋势线性外推，不是观测值，也不是账单。"
	}
	if seed.note != "" && seed.category == CostCategoryModelInference {
		note = seed.note
	}
	source := "内置成本演示数据"
	return CostRecord{
		ID:             fmt.Sprintf("cost-%02d-%s-%s-%s", seedIndex, seed.category, basis, from.UTC().Format("20060102T1504")),
		Category:       seed.category,
		CategoryLabel:  CostCategoryLabel(seed.category),
		Attribution:    seed.attribution,
		From:           from,
		To:             to,
		WindowLabel:    window,
		Amount:         roundTo(amount, 2),
		Currency:       "CNY",
		Basis:          basis,
		BasisLabel:     CostBasisLabel(basis),
		BillingStatus:  CostBasisBillingStatus(basis),
		IsEstimate:     true,
		DataDelayHours: delay,
		DelayNote:      costDelayNote(delay),
		Source:         source,
		Note:           note,
		Evidence:       demoCostEvidence(fmt.Sprintf("%s · %s · %s口径 · 非账单", CostCategoryLabel(seed.category), window, CostBasisLabel(basis))),
	}
}

// demoCostSeeds 返回覆盖全部成本类别与归集维度的演示种子。
// 最近 7 天的事件流成本有明显上升（用于规则异常），网络出口在最近 30 天持续上升；
// 模型调用只有 4 天估算数据且未接入真实调用（用于样本不足）。
func demoCostSeeds() []costSeed {
	return []costSeed{
		{category: CostCategoryStreamCompute, attribution: CostAttribution{Project: "lakeview-core", Environment: "prod", Domain: "交易数据域", Owner: "张伟", PipelineID: "pl-orders", AssetID: "orders", Warehouse: "flink-prod"}, dailyEstimate: 420, recentTrend: 1.08},
		{category: CostCategoryStreamCompute, attribution: CostAttribution{Project: "growth-analytics", Environment: "prod", Domain: "用户增长域", Owner: "李娜", PipelineID: "pl-events", AssetID: "events", Warehouse: "flink-prod"}, dailyEstimate: 610, recentTrend: 1.70},
		{category: CostCategoryStreamCompute, attribution: CostAttribution{Project: "supply-chain", Environment: "prod", Domain: "供应链域", Owner: "王强", PipelineID: "pl-inventory", AssetID: "inventory", Warehouse: "flink-prod"}, dailyEstimate: 180, recentTrend: 0.96},
		{category: CostCategoryStreamCompute, attribution: CostAttribution{Project: "finance-settlement", Environment: "staging", Domain: "财务数据域", Owner: "陈静", PipelineID: "pl-payment", AssetID: "payment", Warehouse: "flink-staging"}, dailyEstimate: 95},
		{category: CostCategoryBatchCompute, attribution: CostAttribution{Project: "lakeview-core", Environment: "prod", Domain: "交易数据域", Owner: "张伟", PipelineID: "pl-archive", Warehouse: "spark-batch"}, dailyEstimate: 260},
		{category: CostCategoryBatchCompute, attribution: CostAttribution{Project: "finance-settlement", Environment: "prod", Domain: "财务数据域", Owner: "陈静", PipelineID: "pl-payment", AssetID: "payment", Warehouse: "spark-batch"}, dailyEstimate: 340},
		{category: CostCategorySQLWarehouse, attribution: CostAttribution{Project: "growth-analytics", Environment: "prod", Domain: "用户增长域", Owner: "李娜", AssetID: "customer", Warehouse: "wh-analytics-m"}, dailyEstimate: 520},
		{category: CostCategorySQLWarehouse, attribution: CostAttribution{Project: "finance-settlement", Environment: "prod", Domain: "财务数据域", Owner: "陈静", AssetID: "payment", Warehouse: "wh-finance-l"}, dailyEstimate: 880},
		{category: CostCategorySQLWarehouse, attribution: CostAttribution{Project: "growth-analytics", Environment: "staging", Domain: "用户增长域", Owner: "李娜", AssetID: "events", Warehouse: "wh-analytics-s"}, dailyEstimate: 210},
		{category: CostCategoryServerless, attribution: CostAttribution{Project: "customer-platform", Environment: "prod", Domain: "客户数据域", Owner: "赵敏", AssetID: "customer", Warehouse: "serverless-analytics"}, dailyEstimate: 140},
		{category: CostCategoryStorage, attribution: CostAttribution{Project: "lakeview-core", Environment: "prod", Domain: "交易数据域", Owner: "张伟", AssetID: "orders", Warehouse: "rustfs"}, dailyEstimate: 730},
		{category: CostCategoryStorage, attribution: CostAttribution{Project: "growth-analytics", Environment: "prod", Domain: "用户增长域", Owner: "李娜", AssetID: "events", Warehouse: "rustfs"}, dailyEstimate: 940},
		{category: CostCategoryStorage, attribution: CostAttribution{Project: "supply-chain", Environment: "dev", Domain: "供应链域", Owner: "王强", AssetID: "inventory", Warehouse: "rustfs"}, dailyEstimate: 85},
		{category: CostCategoryStorage, attribution: CostAttribution{Project: "finance-settlement", Environment: "prod", Domain: "财务数据域", Owner: "陈静", AssetID: "payment", Warehouse: "rustfs"}, dailyEstimate: 510},
		{category: CostCategoryStorage, attribution: CostAttribution{Project: "customer-platform", Environment: "prod", Domain: "客户数据域", Owner: "赵敏", AssetID: "customer", Warehouse: "rustfs"}, dailyEstimate: 120},
		{category: CostCategoryTimeTravel, attribution: CostAttribution{Project: "lakeview-core", Environment: "staging", Domain: "交易数据域", Owner: "张伟", AssetID: "orders", Warehouse: "rustfs"}, dailyEstimate: 65},
		{category: CostCategoryReclaimableStorage, attribution: CostAttribution{Project: "growth-analytics", Environment: "prod", Domain: "用户增长域", Owner: "李娜", AssetID: "events", Warehouse: "rustfs"}, dailyEstimate: 58},
		{category: CostCategoryMetadata, attribution: CostAttribution{Project: "lakeview-core", Environment: "prod", Domain: "交易数据域", Owner: "张伟", AssetID: "events", Warehouse: "iceberg-catalog"}, dailyEstimate: 45},
		{category: CostCategoryNetworkEgress, attribution: CostAttribution{Project: "lakeview-core", Environment: "prod", Domain: "交易数据域", Owner: "张伟", PipelineID: "glue-orders-demo", AssetID: "orders", Warehouse: "glue-egress"}, dailyEstimate: 88, longTermTrend: 1.35},
		{category: CostCategoryNetworkEgress, attribution: CostAttribution{Project: "finance-settlement", Environment: "prod", Domain: "财务数据域", Owner: "陈静", AssetID: "payment", Warehouse: "cross-region-egress"}, dailyEstimate: 175, longTermTrend: 1.50},
		{category: CostCategoryMaintenance, attribution: CostAttribution{Project: "lakeview-core", Environment: "prod", Domain: "交易数据域", Owner: "张伟", AssetID: "orders", Warehouse: "iceberg-maintenance"}, dailyEstimate: 96},
		{category: CostCategoryMaintenance, attribution: CostAttribution{Project: "finance-settlement", Environment: "prod", Domain: "财务数据域", Owner: "陈静", AssetID: "payment", Warehouse: "iceberg-maintenance"}, dailyEstimate: 72},
		{category: CostCategoryQualityChecks, attribution: CostAttribution{Project: "growth-analytics", Environment: "prod", Domain: "用户增长域", Owner: "李娜", AssetID: "events", Warehouse: "quality-runner"}, dailyEstimate: 47},
		{category: CostCategoryQualityChecks, attribution: CostAttribution{Project: "customer-platform", Environment: "prod", Domain: "客户数据域", Owner: "赵敏", AssetID: "customer", Warehouse: "quality-runner"}, dailyEstimate: 31},
		{category: CostCategoryMonitoring, attribution: CostAttribution{Project: "lakeview-core", Environment: "prod", Domain: "交易数据域", Owner: "张伟", Warehouse: "monitor-generator"}, dailyEstimate: 120},
		{category: CostCategoryModelInference, attribution: CostAttribution{Project: "customer-platform", Environment: "prod", Domain: "客户数据域", Owner: "赵敏", AssetID: "customer", Warehouse: "model-gateway"}, dailyEstimate: 210, historyDays: 4, bases: []CostBasisKind{CostBasisEstimate}, note: "尚未接入真实模型调用：仅保留估算口径，未接入 token 计量或账单。"},
		{category: CostCategoryModelInference, attribution: CostAttribution{Project: "customer-platform", Environment: "staging", Domain: "客户数据域", Owner: "赵敏", AssetID: "customer", Warehouse: "model-gateway"}, dailyEstimate: 45, historyDays: 4, bases: []CostBasisKind{CostBasisEstimate}, note: "尚未接入真实模型调用：仅保留估算口径，未接入 token 计量或账单。"},
	}
}

// demoBudgetSeeds 返回 4 个预算：接近超支、已超支（含预测超支时间）、健康（环境）、健康（数据域）。
func demoBudgetSeeds() []budgetSeed {
	return []budgetSeed{
		{
			ID: "budget-growth-project", Name: "增长分析项目 · 成本预算", Scope: BudgetScopeProject, ScopeValue: "growth-analytics",
			TargetProgress: 0.93, AlertThreshold: 80,
			Note: "估算口径已接近限额；实际账单因 72 小时延迟尚未追上，两者不能相加。",
		},
		{
			ID: "budget-finance-owner", Name: "财务数据域 Owner · 成本硬限制", Scope: BudgetScopeOwner, ScopeValue: "陈静",
			TargetProgress: 1.18, AlertThreshold: 80, HardLimit: true, QuotaEnforced: true,
			Note: "已超支：估算口径超过限额；硬限制已开启，超出后新增查询需要审批。",
		},
		{
			ID: "budget-dev-environment", Name: "开发环境 · 成本预算", Scope: BudgetScopeEnvironment, ScopeValue: "dev",
			TargetProgress: 0.42, AlertThreshold: 80,
			Note: "健康：开发环境成本约为限额的 42%。",
		},
		{
			ID: "budget-growth-domain", Name: "用户增长域 · 成本预算", Scope: BudgetScopeDomain, ScopeValue: "用户增长域",
			TargetProgress: 0.58, AlertThreshold: 80,
			Note: "健康：数据域级预算约为限额的 58%。",
		},
	}
}
