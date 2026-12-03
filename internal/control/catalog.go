package control

import (
	"strings"
	"time"
)

// CertificationStatus 描述数据产品的认证与生命周期状态（路线图 5.1.1）。
// 前端 web/src/assetProfile.ts 中的标签与语气按这里的枚举逐项映射。
type CertificationStatus string

const (
	CertificationCertified     CertificationStatus = "certified"
	CertificationDraft         CertificationStatus = "draft"
	CertificationDeprecated    CertificationStatus = "deprecated"
	CertificationRetired       CertificationStatus = "retired"
	CertificationPendingReview CertificationStatus = "pending-review"
)

// CertificationStatuses 按“可生产使用 → 已废弃”的顺序列出全部合法状态。
func CertificationStatuses() []CertificationStatus {
	return []CertificationStatus{
		CertificationCertified,
		CertificationDraft,
		CertificationPendingReview,
		CertificationDeprecated,
		CertificationRetired,
	}
}

// Valid 判断认证状态是否属于受支持的枚举值。
func (s CertificationStatus) Valid() bool {
	for _, status := range CertificationStatuses() {
		if s == status {
			return true
		}
	}
	return false
}

// AssetTableType 是路线图 5.1.1 要求的表类型枚举。
type AssetTableType string

const (
	TableTypeManaged         AssetTableType = "managed"
	TableTypeExternal        AssetTableType = "external"
	TableTypeExternalCatalog AssetTableType = "external-catalog"
	TableTypeView            AssetTableType = "view"
	TableTypeMaterialized    AssetTableType = "materialized-view"
	TableTypeDynamic         AssetTableType = "dynamic-table"
)

// AssetTableTypes 列出全部受支持的表类型。
func AssetTableTypes() []AssetTableType {
	return []AssetTableType{
		TableTypeManaged,
		TableTypeExternal,
		TableTypeExternalCatalog,
		TableTypeView,
		TableTypeMaterialized,
		TableTypeDynamic,
	}
}

// Valid 判断表类型是否属于受支持的枚举值。
func (t AssetTableType) Valid() bool {
	for _, tableType := range AssetTableTypes() {
		if t == tableType {
			return true
		}
	}
	return false
}

// DataProduct 是路线图 8 中的 DataProduct 对象：业务域、责任、认证、生命周期、
// 服务等级与消费者。它不塞进 2 秒一次的 SSE 快照，而是随资产画像按需返回。
type DataProduct struct {
	ID                  string              `json:"id"`
	BusinessName        string              `json:"businessName"`
	BusinessDescription string              `json:"businessDescription"`
	Domain              string              `json:"domain"`
	Subdomain           string              `json:"subdomain"`
	Owner               string              `json:"owner"`
	Steward             string              `json:"steward"`
	TechnicalContact    string              `json:"technicalContact"`
	Certification       CertificationStatus `json:"certification"`
	BusinessTags        []string            `json:"businessTags"`
	GovernanceTags      []string            `json:"governanceTags"`
	Project             string              `json:"project"`
	Environment         string              `json:"environment"`
	CostCenter          string              `json:"costCenter"`
	Service             string              `json:"service"`
	Consumers           []string            `json:"consumers"`
	ServiceLevel        string              `json:"serviceLevel"`
	ComplianceLevel     string              `json:"complianceLevel"`
	Retention           string              `json:"retention"`
	DeprecatedAt        *time.Time          `json:"deprecatedAt"`
	ReplacementAssetID  string              `json:"replacementAssetId"`
	// Evidence 标记整块数据产品元数据的来源。没有真实 Catalog 时必须为 demo。
	Evidence EvidenceMeta `json:"evidence"`
}

// AssetDeprecation 是弃用信息。未弃用时日期与替代资产为空，由前端区分
// “未登记弃用”与“弃用日期未采集”，不猜测生命周期结论。
type AssetDeprecation struct {
	DeprecatedAt       *time.Time   `json:"deprecatedAt"`
	ReplacementAssetID string       `json:"replacementAssetId"`
	Reason             string       `json:"reason"`
	Evidence           EvidenceMeta `json:"evidence"`
}

// AssetFieldGuide 是字段说明入口。本步骤只提供摘要与后续页签标识，
// 完整字段、约束、分区与数据契约由步骤 04 的 Schema 页签承载。
type AssetFieldGuide struct {
	Summary    string       `json:"summary"`
	FieldCount int          `json:"fieldCount"`
	DetailTab  string       `json:"detailTab"`
	Evidence   EvidenceMeta `json:"evidence"`
}

// AssetQueryExample 是可直接复制的查询示例；SQL 为演示目录中编排的真实文本。
type AssetQueryExample struct {
	Title    string       `json:"title"`
	SQL      string       `json:"sql"`
	Evidence EvidenceMeta `json:"evidence"`
}

// AssetSample 是少量演示数据行。Columns 必须与资产模型的 schemaFields 对齐，
// 列名不一致时前端按“样本列未对齐”降级展示，而不是凭空补列。
type AssetSample struct {
	Columns   []string     `json:"columns"`
	Rows      [][]string   `json:"rows"`
	Truncated bool         `json:"truncated"`
	Note      string       `json:"note"`
	Evidence  EvidenceMeta `json:"evidence"`
}

// AssetProfile 是路线图 8 中的 AssetProfile：一张表的完整画像，
// 覆盖 5.1.1 的数据产品、认证与生命周期、治理属性、变更信息、
// 字段说明入口、使用说明、查询示例、数据样本与数据产品关系。
type AssetProfile struct {
	AssetID             string            `json:"assetId"`
	TableType           AssetTableType    `json:"tableType"`
	BusinessDescription string            `json:"businessDescription"`
	CreatedAt           *time.Time        `json:"createdAt"`
	UpdatedAt           *time.Time        `json:"updatedAt"`
	LastChangedBy       string            `json:"lastChangedBy"`
	ChangeReason        string            `json:"changeReason"`
	Retention           string            `json:"retention"`
	ComplianceLevel     string            `json:"complianceLevel"`
	Deprecation         AssetDeprecation  `json:"deprecation"`
	UsageNotes          string            `json:"usageNotes"`
	QueryExample        AssetQueryExample `json:"queryExample"`
	FieldGuide          AssetFieldGuide   `json:"fieldGuide"`
	Sample              AssetSample       `json:"sample"`
	// ProductID 是“所属 DataProduct ID + 消费者列表”的关系入口；
	// DataProduct 携带完整数据产品元数据，使用者无需再发第二个请求。
	ProductID   string       `json:"productId"`
	DataProduct DataProduct  `json:"dataProduct"`
	Evidence    EvidenceMeta `json:"evidence"`
}

// demoCatalogEvidenceFor 构造演示目录证据块。控制面没有连接真实 Iceberg Catalog，
// 所以来源固定为 demo、观测时间为空、isEstimate=true，并写明具体窗口。
func demoCatalogEvidenceFor(window string) EvidenceMeta {
	return DemoEvidence(
		"内置演示目录",
		window,
		WithRetention("仅在演示环境有效"),
	)
}

// demoProfileSpec 是手工编排的画像数据；样本行按资产 Schema 字段顺序排列。
type demoProfileSpec struct {
	tableType           AssetTableType
	businessDescription string
	createdAt           *time.Time
	updatedAt           *time.Time
	lastChangedBy       string
	changeReason        string
	retention           string
	complianceLevel     string
	deprecation         AssetDeprecation
	usageNotes          string
	queryTitle          string
	querySQL            string
	fieldGuideSummary   string
	detailTab           string
	sampleRows          [][]string
	productID           string
}

func demoTime(now time.Time, offset time.Duration) *time.Time {
	value := now.Add(offset).UTC()
	return &value
}

// demoCatalog 构造演示目录的数据产品与资产画像。
// profiles 以资产 ID 为键、products 以数据产品 ID 为键，二者保持一致的引用关系。
func demoCatalog(assets []Asset, now time.Time) (map[string]AssetProfile, map[string]DataProduct) {
	products := demoDataProducts(now)
	specs := demoProfileSpecs(now)
	profiles := make(map[string]AssetProfile, len(assets))
	for _, asset := range assets {
		spec, ok := specs[asset.ID]
		if !ok {
			continue
		}
		product, ok := products[spec.productID]
		if !ok {
			continue
		}
		columns := make([]string, len(asset.SchemaFields))
		for index, field := range asset.SchemaFields {
			columns[index] = field.Name
		}
		// 未登记弃用的资产同样需要证据：空值必须能回答“这是没采集，还是确认未弃用”。
		deprecation := spec.deprecation
		if !deprecation.Evidence.Valid() {
			deprecation.Evidence = demoCatalogEvidenceFor("弃用信息 · 演示目录未登记弃用")
		}
		profiles[asset.ID] = AssetProfile{
			AssetID:             asset.ID,
			TableType:           spec.tableType,
			BusinessDescription: spec.businessDescription,
			CreatedAt:           spec.createdAt,
			UpdatedAt:           spec.updatedAt,
			LastChangedBy:       spec.lastChangedBy,
			ChangeReason:        spec.changeReason,
			Retention:           spec.retention,
			ComplianceLevel:     spec.complianceLevel,
			Deprecation:         deprecation,
			UsageNotes:          spec.usageNotes,
			QueryExample: AssetQueryExample{
				Title:    spec.queryTitle,
				SQL:      spec.querySQL,
				Evidence: demoCatalogEvidenceFor("查询示例 · 演示目录手工编排 SQL"),
			},
			FieldGuide: AssetFieldGuide{
				Summary:    spec.fieldGuideSummary,
				FieldCount: len(columns),
				DetailTab:  spec.detailTab,
				Evidence:   demoCatalogEvidenceFor("字段说明入口 · 资产 Schema 字段摘要"),
			},
			Sample: AssetSample{
				Columns:   columns,
				Rows:      alignDemoSampleRows(spec.sampleRows, len(columns)),
				Truncated: true,
				Note:      "仅展示少量手工编排的演示样本，不代表真实数据；列名与资产 schemaFields 对齐。",
				Evidence:  demoCatalogEvidenceFor("数据样本 · 手工编排的演示行"),
			},
			ProductID:   product.ID,
			DataProduct: cloneDataProduct(product),
			Evidence:    demoCatalogEvidenceFor("资产画像 · 控制面启动时加载的静态演示目录"),
		}
	}
	return profiles, products
}

// alignDemoSampleRows 把演示样本行补齐或裁剪到字段数量，保证样本列与 Schema 对齐。
// 缺失值用空字符串表达，前端按“未采集”展示，而不是猜测内容。
func alignDemoSampleRows(rows [][]string, width int) [][]string {
	if width <= 0 {
		return [][]string{}
	}
	aligned := make([][]string, len(rows))
	for index, row := range rows {
		values := make([]string, width)
		copy(values, row)
		aligned[index] = values
	}
	return aligned
}

func demoDataProducts(now time.Time) map[string]DataProduct {
	evidence := func(window string) EvidenceMeta { return demoCatalogEvidenceFor(window) }
	customerDeprecatedAt := demoTime(now, -30*24*time.Hour)
	products := []DataProduct{
		{
			ID:                  "dp-trade-orders",
			BusinessName:        "交易订单全集",
			BusinessDescription: "覆盖下单、履约仓分派与订单明细的订单主数据，实时镜像自交易库，是经营分析与实时风控特征的上游。",
			Domain:              "交易",
			Subdomain:           "订单与履约",
			Owner:               "李明（交易数据域负责人）",
			Steward:             "王雪（交易域数据管家）",
			TechnicalContact:    "数据平台 · 订单链路值班组",
			Certification:       CertificationCertified,
			BusinessTags:        []string{"订单", "履约", "核心交易"},
			GovernanceTags:      []string{"核心资产", "PII-低敏", "SLA-P0"},
			Project:             "lakeview-trade",
			Environment:         "production",
			CostCenter:          "CC-1042 · 交易域",
			Service:             "交易订单实时入湖",
			Consumers:           []string{"经营分析看板 orders_daily", "实时风控特征 wide_features", "财务对账作业 reconcile_orders"},
			ServiceLevel:        "SLA 99.9% · 端到端 4 小时内新鲜度",
			ComplianceLevel:     "内部受控",
			Retention:           "7 年 · 财务审计要求",
			Evidence:            evidence("数据产品元数据 · 交易订单全集"),
		},
		{
			ID:                  "dp-growth-events",
			BusinessName:        "用户行为事件流",
			BusinessDescription: "移动端与 Web 端的匿名用户行为事件，保留页面、设备与自定义属性，供增长漏斗与推荐特征回填使用。",
			Domain:              "用户增长",
			Subdomain:           "行为分析",
			Owner:               "陈然（用户增长域负责人）",
			Steward:             "赵一（增长域数据管家）",
			TechnicalContact:    "增长平台 · 埋点治理组",
			Certification:       CertificationDraft,
			BusinessTags:        []string{"埋点", "行为", "漏斗"},
			GovernanceTags:      []string{"待认证", "PII-中敏", "埋点版本待复核"},
			Project:             "lakeview-growth",
			Environment:         "production",
			CostCenter:          "CC-2088 · 用户增长",
			Service:             "用户行为流式同步",
			Consumers:           []string{"增长漏斗看板 funnel_daily", "推荐特征回填 rec_backfill"},
			ServiceLevel:        "SLA 99.5% · 端到端 15 分钟内新鲜度",
			ComplianceLevel:     "",
			Retention:           "13 个月 · 原始事件",
			Evidence:            evidence("数据产品元数据 · 用户行为事件流"),
		},
		{
			ID:                  "dp-supply-inventory",
			BusinessName:        "库存健康数据集",
			BusinessDescription: "来自外部 Iceberg REST 目录的库存快照，按 SKU 与仓库记录在库、锁定与可用数量。",
			Domain:              "供应链",
			Subdomain:           "库存管理",
			Owner:               "周航（供应链域负责人）",
			Steward:             "",
			TechnicalContact:    "供应链数据服务组",
			Certification:       CertificationPendingReview,
			BusinessTags:        []string{"库存", "仓配", "缺货"},
			GovernanceTags:      []string{"外部目录", "待复核"},
			Project:             "lakeview-supply",
			Environment:         "production",
			CostCenter:          "CC-3310 · 供应链",
			Service:             "库存变更镜像",
			Consumers:           []string{},
			ServiceLevel:        "",
			ComplianceLevel:     "内部受控",
			Retention:           "3 年 · 库存快照",
			Evidence:            evidence("数据产品元数据 · 库存健康数据集"),
		},
		{
			ID:                  "dp-finance-settlement",
			BusinessName:        "支付清结算数据集",
			BusinessDescription: "支付清结算宽表，物化自支付事件与订单维度，供财务对账、月结与成本归集使用。",
			Domain:              "财务",
			Subdomain:           "清结算",
			Owner:               "何清（财务数据域负责人）",
			Steward:             "林可（财务域数据管家）",
			TechnicalContact:    "财务数据平台 · 结算链路",
			Certification:       CertificationCertified,
			BusinessTags:        []string{"支付", "清算", "结算"},
			GovernanceTags:      []string{"核心资产", "财务口径已复核", "SLA-P0"},
			Project:             "lakeview-finance",
			Environment:         "production",
			CostCenter:          "CC-4021 · 财务",
			Service:             "支付清结算宽表",
			Consumers:           []string{"结算对账服务 settlement_api", "财务月结报表 finance_close", "成本归集宽表 cost_wide"},
			ServiceLevel:        "SLA 99.95% · 日终 02:00 前完成清算",
			ComplianceLevel:     "财务敏感",
			Retention:           "10 年 · 监管与审计要求",
			Evidence:            evidence("数据产品元数据 · 支付清结算数据集"),
		},
		{
			ID:                  "dp-customer-profile",
			BusinessName:        "客户 360 数据集",
			BusinessDescription: "客户 360 视图，聚合会员等级、生命周期价值与客户标签；当前处于弃用迁移期，只保留只读访问。",
			Domain:              "客户",
			Subdomain:           "客户视图",
			Owner:               "沈悦（客户数据域负责人）",
			Steward:             "顾言（客户域数据管家）",
			TechnicalContact:    "CRM 数据组",
			Certification:       CertificationDeprecated,
			BusinessTags:        []string{"客户", "会员", "标签"},
			GovernanceTags:      []string{"已弃用", "PII-中敏", "替代资产待迁移"},
			Project:             "lakeview-customer",
			Environment:         "production",
			CostCenter:          "CC-5120 · 客户运营",
			Service:             "客户标签离线加工",
			Consumers:           []string{"CRM 客户视图（迁移中）", "会员权益实验平台"},
			ServiceLevel:        "降级 SLA 99.0% · 迁移期只修复阻断问题",
			ComplianceLevel:     "内部受控",
			Retention:           "迁移完成后 180 天清理",
			DeprecatedAt:        customerDeprecatedAt,
			ReplacementAssetID:  "customer_360_v2",
			Evidence:            evidence("数据产品元数据 · 客户 360 数据集"),
		},
	}
	byID := make(map[string]DataProduct, len(products))
	for _, product := range products {
		byID[product.ID] = product
	}
	return byID
}

func demoProfileSpecs(now time.Time) map[string]demoProfileSpec {
	customerDeprecatedAt := demoTime(now, -30*24*time.Hour)
	return map[string]demoProfileSpec{
		"orders": {
			tableType:           TableTypeManaged,
			businessDescription: "交易订单主数据，按订单粒度记录事件时间、客户、履约仓与订单明细结构。",
			createdAt:           demoTime(now, -900*24*time.Hour),
			updatedAt:           demoTime(now, -3*time.Hour),
			lastChangedBy:       "李明",
			changeReason:        "新增 warehouse_id，用于履约仓分派分析",
			retention:           "7 年 · 财务审计要求",
			complianceLevel:     "内部受控",
			usageNotes:          "订单事实表，适合按 event_time 做日粒度聚合。payload 为嵌套结构，统计金额时需展开 payload.total_amount；除 order_id 外不要假设唯一键。",
			queryTitle:          "按履约仓统计最近 24 小时订单与 GMV",
			querySQL:            "SELECT warehouse_id, COUNT(*) AS order_count, SUM(payload.total_amount) AS gmv\nFROM lakeview.ods.fact_orders\nWHERE event_time >= CURRENT_TIMESTAMP - INTERVAL '1' DAY\nGROUP BY warehouse_id\nORDER BY gmv DESC;",
			fieldGuideSummary:   "5 个字段：order_id / event_time / customer_id / warehouse_id / payload；payload 为嵌套结构，详细约束、分区与数据契约由 Schema 页签在步骤 04 提供。",
			detailTab:           "schema",
			sampleRows: [][]string{
				{"10004711", "2026-12-03 14:58:02", "882311", "17", "{channel: web, total_amount: 268.00, items: 3}"},
				{"10004712", "2026-12-03 14:58:09", "903744", "08", "{channel: app, total_amount: 89.50, items: 1}"},
			},
			productID: "dp-trade-orders",
		},
		"events": {
			tableType:           TableTypeExternal,
			businessDescription: "移动端与 Web 端的匿名用户行为事件，保留页面、设备与自定义属性。",
			createdAt:           demoTime(now, -420*24*time.Hour),
			updatedAt:           demoTime(now, -40*time.Minute),
			lastChangedBy:       "",
			changeReason:        "",
			retention:           "13 个月 · 原始事件",
			complianceLevel:     "",
			usageNotes:          "按 event_time 分区裁剪，避免全表扫描；properties 为 MAP，读取自定义属性前先确认埋点版本。",
			queryTitle:          "查询最近 1 小时 iOS 事件的 UTM 来源",
			querySQL:            "SELECT event_id, user_id, page_url, properties['utm_source'] AS utm_source\nFROM lakeview.dwd.user_events\nWHERE event_time >= CURRENT_TIMESTAMP - INTERVAL '1' HOUR\n  AND device['os'] = 'iOS'\nLIMIT 100;",
			fieldGuideSummary:   "6 个字段：事件主键、事件时间、匿名用户标识、页面地址、设备与自定义属性；device / properties 为嵌套类型，详细约束由 Schema 页签在步骤 04 提供。",
			detailTab:           "schema",
			sampleRows: [][]string{
				{"evt-9f2a71", "2026-12-03 15:01:12", "552013", "https://shop.example.com/item/8842", "{os: iOS, app: 8.4.1}", "{utm_source: cpc, experiment: growth-a}"},
				{"evt-9f2a72", "2026-12-03 15:01:13", "118204", "https://shop.example.com/cart", "{os: Android, app: 8.4.0}", "{utm_source: push, experiment: growth-b}"},
			},
			productID: "dp-growth-events",
		},
		"inventory": {
			tableType:           TableTypeExternalCatalog,
			businessDescription: "来自外部 Iceberg REST 目录的库存快照，按 SKU 与仓库记录在库与锁定数量。",
			createdAt:           nil,
			updatedAt:           demoTime(now, -12*time.Minute),
			lastChangedBy:       "",
			changeReason:        "",
			retention:           "3 年 · 库存快照",
			complianceLevel:     "内部受控",
			usageNotes:          "只读外部目录表，写入发生在 WMS；on_hand 与 reserved 的时点可能不同，计算可用量前需确认盘点批次。",
			queryTitle:          "筛选仓库 17 中可用量低于 10 的 SKU",
			querySQL:            "SELECT sku_id, warehouse_id, on_hand - reserved AS available\nFROM lakeview.dwd.inventory_snapshot\nWHERE warehouse_id = 17\n  AND on_hand - reserved < 10\nORDER BY available ASC;",
			fieldGuideSummary:   "5 个字段：SKU、仓库、在库、锁定与更新时间；创建时间与变更人由外部目录持有，当前未采集。详细约束由 Schema 页签在步骤 04 提供。",
			detailTab:           "schema",
			sampleRows: [][]string{
				{"SKU-88012", "17", "42", "6", "2026-12-03 14:59:31"},
				{"SKU-88013", "17", "8", "3", "2026-12-03 15:00:04"},
			},
			productID: "dp-supply-inventory",
		},
		"payment": {
			tableType:           TableTypeMaterialized,
			businessDescription: "支付清结算宽表，物化自支付事件与订单维度，供财务对账与成本归集使用。",
			createdAt:           demoTime(now, -360*24*time.Hour),
			updatedAt:           demoTime(now, -25*time.Minute),
			lastChangedBy:       "林可",
			changeReason:        "补充 channel 字段，支持渠道成本分摊",
			retention:           "10 年 · 监管与审计要求",
			complianceLevel:     "财务敏感",
			usageNotes:          "物化视图按 settled_at 刷新；amount 为结算币种金额，跨币种汇总前需先换算。",
			queryTitle:          "按渠道与币种汇总前一日清算金额",
			querySQL:            "SELECT channel, currency, COUNT(*) AS payments, SUM(amount) AS settled_amount\nFROM lakeview.dws.payment_wide\nWHERE settled_at >= DATE_TRUNC('day', CURRENT_TIMESTAMP - INTERVAL '1' DAY)\nGROUP BY channel, currency\nORDER BY settled_amount DESC;",
			fieldGuideSummary:   "6 个字段：支付单号、关联订单、清算时间、金额、币种与渠道；详细约束与刷新口径由 Schema 页签在步骤 04 提供。",
			detailTab:           "schema",
			sampleRows: [][]string{
				{"PAY-20261203-88401", "10004711", "2026-12-03 14:58:05", "268.00", "CNY", "wechat_pay"},
				{"PAY-20261203-88402", "10004698", "2026-12-03 14:57:41", "89.50", "CNY", "alipay"},
			},
			productID: "dp-finance-settlement",
		},
		"customer": {
			tableType:           TableTypeView,
			businessDescription: "客户 360 视图，聚合会员等级、生命周期价值与客户标签；当前处于弃用迁移期。",
			createdAt:           demoTime(now, -720*24*time.Hour),
			updatedAt:           demoTime(now, -14*24*time.Hour),
			lastChangedBy:       "顾言",
			changeReason:        "只保留迁移期必要的只读字段，停止新增下游依赖",
			retention:           "迁移完成后 180 天清理",
			complianceLevel:     "内部受控",
			deprecation: AssetDeprecation{
				DeprecatedAt:       customerDeprecatedAt,
				ReplacementAssetID: "customer_360_v2",
				Reason:             "由 customer_360_v2 统一客户画像替代，迁移窗口内保持只读",
				Evidence:           demoCatalogEvidenceFor("弃用信息 · 演示目录迁移登记"),
			},
			usageNotes:        "已弃用，请改用 customer_360_v2；本视图仅修复阻断问题，不再新增字段或调整口径。",
			queryTitle:        "迁移期抽查高价值客户",
			querySQL:          "SELECT customer_id, membership_tier, lifetime_value\nFROM lakeview.ads.customer_360\nWHERE last_seen_at >= CURRENT_DATE - INTERVAL '30' DAY\nORDER BY lifetime_value DESC\nLIMIT 200;",
			fieldGuideSummary: "5 个字段：客户主键、会员等级、生命周期价值、最近活跃时间与客户标签；详细约束与替代资产字段映射由 Schema 页签在步骤 04 提供。",
			detailTab:         "schema",
			sampleRows: [][]string{
				{"880011", "gold", "12840.50", "2026-12-03 09:12:44", "[高价值, 母婴]"},
				{"880012", "silver", "3260.00", "2026-12-02 21:40:18", "[流失预警]"},
			},
			productID: "dp-customer-profile",
		},
	}
}

func cloneDataProduct(in DataProduct) DataProduct {
	out := in
	out.BusinessTags = append([]string{}, in.BusinessTags...)
	out.GovernanceTags = append([]string{}, in.GovernanceTags...)
	out.Consumers = append([]string{}, in.Consumers...)
	if in.DeprecatedAt != nil {
		deprecatedAt := *in.DeprecatedAt
		out.DeprecatedAt = &deprecatedAt
	}
	return out
}

func cloneAssetProfile(in AssetProfile) AssetProfile {
	out := in
	if in.CreatedAt != nil {
		createdAt := *in.CreatedAt
		out.CreatedAt = &createdAt
	}
	if in.UpdatedAt != nil {
		updatedAt := *in.UpdatedAt
		out.UpdatedAt = &updatedAt
	}
	if in.Deprecation.DeprecatedAt != nil {
		deprecatedAt := *in.Deprecation.DeprecatedAt
		out.Deprecation.DeprecatedAt = &deprecatedAt
	}
	out.Sample.Columns = append([]string{}, in.Sample.Columns...)
	out.Sample.Rows = make([][]string, len(in.Sample.Rows))
	for index, row := range in.Sample.Rows {
		out.Sample.Rows[index] = append([]string(nil), row...)
	}
	out.DataProduct = cloneDataProduct(in.DataProduct)
	return out
}

// AssetProfileByID 按资产 ID 返回完整画像；未知 ID 返回 false，由 handler 决定 404 语义。
func (s *State) AssetProfileByID(id string) (AssetProfile, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	profile, ok := s.profiles[strings.TrimSpace(id)]
	if !ok {
		return AssetProfile{}, false
	}
	return cloneAssetProfile(profile), true
}

// DataProductByID 按数据产品 ID 返回元数据；后续步骤的资产页签可复用。
func (s *State) DataProductByID(id string) (DataProduct, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	product, ok := s.dataProducts[strings.TrimSpace(id)]
	if !ok {
		return DataProduct{}, false
	}
	return cloneDataProduct(product), true
}
