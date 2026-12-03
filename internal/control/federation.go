package control

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

type FederationHealth struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Status string `json:"status"`
	Detail string `json:"detail"`
	Origin string `json:"origin"`
}

type FederationMapping struct {
	ID             string `json:"id"`
	RemoteName     string `json:"remoteName"`
	LocalName      string `json:"localName"`
	RemoteType     string `json:"remoteType"`
	LocalType      string `json:"localType"`
	Status         string `json:"status"`
	Detail         string `json:"detail"`
	RemoteSnapshot string `json:"remoteSnapshot,omitempty"`
	LocalSnapshot  string `json:"localSnapshot,omitempty"`
}

type FederationQueryStage struct {
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	Location  string   `json:"location"`
	LatencyMS *float64 `json:"latencyMs"`
	Rows      *int64   `json:"rows"`
	Bytes     *int64   `json:"bytes"`
	Status    string   `json:"status"`
	Detail    string   `json:"detail"`
}

type FederationQueryEvidence struct {
	ID             string                 `json:"id"`
	Name           string                 `json:"name"`
	SQL            string                 `json:"sql"`
	Origin         string                 `json:"origin"`
	TotalLatencyMS *float64               `json:"totalLatencyMs"`
	RowsReturned   *int64                 `json:"rowsReturned"`
	BytesReturned  *int64                 `json:"bytesReturned"`
	Stages         []FederationQueryStage `json:"stages"`
}

type FederationConnection struct {
	ID           string                   `json:"id"`
	Name         string                   `json:"name"`
	Kind         string                   `json:"kind"`
	Provider     string                   `json:"provider"`
	Description  string                   `json:"description"`
	Origin       string                   `json:"origin"`
	Status       string                   `json:"status"`
	Access       string                   `json:"access"`
	Endpoint     string                   `json:"endpoint"`
	LocalName    string                   `json:"localName"`
	Owner        string                   `json:"owner"`
	SyncScope    string                   `json:"syncScope"`
	Capabilities []string                 `json:"capabilities"`
	Health       []FederationHealth       `json:"health"`
	Mappings     []FederationMapping      `json:"mappings"`
	Query        *FederationQueryEvidence `json:"query,omitempty"`
}

type FederationPlanStep struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Status string `json:"status"`
}

type FederationPlan struct {
	ID               string               `json:"id"`
	Name             string               `json:"name"`
	Kind             string               `json:"kind"`
	Provider         string               `json:"provider"`
	Intent           string               `json:"intent"`
	Endpoint         string               `json:"endpoint"`
	Database         string               `json:"database"`
	Access           string               `json:"access"`
	ExcludeSensitive bool                 `json:"excludeSensitive"`
	Status           string               `json:"status"`
	Origin           string               `json:"origin"`
	SQL              string               `json:"sql"`
	Steps            []FederationPlanStep `json:"steps"`
	Warnings         []string             `json:"warnings"`
	CreatedAt        time.Time            `json:"createdAt"`
}

type FederationWorkspace struct {
	Connections []FederationConnection `json:"connections"`
	Plans       []FederationPlan       `json:"plans"`
}

type FederationPlanDraft struct {
	Intent           string `json:"intent"`
	Kind             string `json:"kind"`
	Provider         string `json:"provider"`
	Name             string `json:"name"`
	Endpoint         string `json:"endpoint"`
	Database         string `json:"database"`
	Access           string `json:"access"`
	ExcludeSensitive bool   `json:"excludeSensitive"`
}

func federationFloat(value float64) *float64 { return &value }
func federationInt(value int64) *int64       { return &value }

func NewFederationWorkspace() FederationWorkspace {
	return FederationWorkspace{
		Connections: []FederationConnection{
			{
				ID: "glue-orders-demo", Name: "订单域 · Glue / Iceberg", Kind: "catalog", Provider: "AWS Glue + Iceberg REST",
				Description: "外部表定义映射到本地湖仓；连线表示元数据关系，不表示持续数据复制。", Origin: "demo", Status: "warning", Access: "read-only",
				Endpoint: "glue.us-east-1.amazonaws.com", LocalName: "lakeview_orders", Owner: "交易数据域", SyncScope: "orders / customers / payments（演示范围）",
				Capabilities: []string{"Iceberg REST", "自动发现（演示）", "快照对齐（演示）"},
				Health: []FederationHealth{
					{ID: "reachability", Label: "远端可达", Status: "healthy", Detail: "演示状态：目录端点可访问；未发起网络请求。", Origin: "demo"},
					{ID: "discovery", Label: "元数据发现", Status: "healthy", Detail: "演示状态：4 个命名空间进入映射范围。", Origin: "demo"},
					{ID: "mapping", Label: "对象映射", Status: "warning", Detail: "演示状态：1 个类型差异、1 个待映射对象。", Origin: "demo"},
					{ID: "refresh", Label: "快照刷新", Status: "healthy", Detail: "演示状态：已映射对象的快照标识已对齐。", Origin: "demo"},
					{ID: "query", Label: "联邦查询", Status: "not-applicable", Detail: "Catalog 关系不表示查询流量。", Origin: "demo"},
				},
				Mappings: []FederationMapping{
					{ID: "glue-orders", RemoteName: "orders.public.orders", LocalName: "lakeview_orders.ods.orders", RemoteType: "order_id BIGINT · amount DECIMAL(14,2)", LocalType: "order_id BIGINT · amount DECIMAL(14,2)", Status: "synced", Detail: "演示映射：字段类型一致，快照标识相同。", RemoteSnapshot: "891762430", LocalSnapshot: "891762430"},
					{ID: "glue-items", RemoteName: "orders.public.order_items", LocalName: "lakeview_orders.ods.order_items", RemoteType: "amount DECIMAL(14,2) · sku STRING", LocalType: "amount DECIMAL(12,2) · sku STRING", Status: "drifted", Detail: "演示差异：远端 amount 精度为 14，本地仍为 12；需要人工确认转换风险。", RemoteSnapshot: "891762511", LocalSnapshot: "891761902"},
					{ID: "glue-customers", RemoteName: "customers.core.profiles", LocalName: "lakeview_orders.dwd.customers", RemoteType: "customer_id BIGINT · segment STRING", LocalType: "customer_id BIGINT · segment STRING", Status: "synced", Detail: "演示映射：只读元数据关系，未复制远端数据。", RemoteSnapshot: "447120983", LocalSnapshot: "447120983"},
					{ID: "glue-payments", RemoteName: "payments.ledger.settlements", LocalName: "尚未建立本地映射", RemoteType: "settlement_id STRING · amount DECIMAL(18,2)", LocalType: "未采集", Status: "pending", Detail: "演示状态：对象已发现，但本地映射尚未创建。", RemoteSnapshot: "771023461"},
				},
			},
			{
				ID: "pg-orders-demo", Name: "订单库 · postgres_fdw", Kind: "fdw", Provider: "PostgreSQL FDW",
				Description: "查询发生时访问远端；健康与执行数值来自录制演示，不是实时远端遥测。", Origin: "demo", Status: "healthy", Access: "read-only",
				Endpoint: "postgres.internal:5432", LocalName: "orders_fdw", Owner: "交易平台组", SyncScope: "public.orders / public.customers（演示范围）",
				Capabilities: []string{"谓词下推（演示）", "只读意图", "remote estimate（演示）"},
				Health: []FederationHealth{
					{ID: "reachability", Label: "远端可达", Status: "healthy", Detail: "演示状态：未发起真实 socket 连接。", Origin: "demo"},
					{ID: "discovery", Label: "元数据发现", Status: "healthy", Detail: "演示状态：外部表字段定义已载入。", Origin: "demo"},
					{ID: "mapping", Label: "对象映射", Status: "healthy", Detail: "演示状态：2 张外部表具有一致字段定义。", Origin: "demo"},
					{ID: "refresh", Label: "按需元数据", Status: "not-applicable", Detail: "FDW 不维护持续快照刷新。", Origin: "demo"},
					{ID: "query", Label: "最近查询", Status: "healthy", Detail: "录制演示：一次只读联邦查询，非当前会话结果。", Origin: "demo"},
				},
				Mappings: []FederationMapping{
					{ID: "pg-orders", RemoteName: "public.orders", LocalName: "orders_fdw.orders", RemoteType: "order_id BIGINT · customer_id BIGINT · amount NUMERIC", LocalType: "order_id BIGINT · customer_id BIGINT · amount NUMERIC", Status: "synced", Detail: "演示映射：Foreign Table 指向远端对象，数据仍留在远端。"},
					{ID: "pg-customers", RemoteName: "public.customers", LocalName: "orders_fdw.customers", RemoteType: "customer_id BIGINT · region TEXT", LocalType: "customer_id BIGINT · region TEXT", Status: "synced", Detail: "演示映射：只读访问意图仍需远端角色共同保证。"},
				},
				Query: &FederationQueryEvidence{
					ID: "pg-query-demo", Name: "订单区域聚合 · 录制演示", Origin: "demo",
					SQL:            "SELECT c.region, sum(o.amount) AS revenue\nFROM orders_fdw.orders o\nJOIN orders_fdw.customers c ON c.customer_id = o.customer_id\nWHERE o.created_at >= TIMESTAMP '2026-01-01'\nGROUP BY c.region;",
					TotalLatencyMS: federationFloat(186.4), RowsReturned: federationInt(12840), BytesReturned: federationInt(4821606),
					Stages: []FederationQueryStage{
						{ID: "parse", Label: "本地解析与权限", Location: "LOCAL", LatencyMS: federationFloat(18.2), Status: "healthy", Detail: "演示阶段：解析 Foreign Table、检查本地权限与连接定义。"},
						{ID: "pushdown", Label: "生成远端查询", Location: "FDW", LatencyMS: federationFloat(12.6), Status: "healthy", Detail: "演示阶段：时间谓词与聚合候选下推；实际覆盖需由 EXPLAIN 验证。"},
						{ID: "remote", Label: "远端扫描与 Join", Location: "REMOTE", LatencyMS: federationFloat(96.8), Rows: federationInt(12840), Status: "healthy", Detail: "演示阶段：远端执行扫描、Join 和聚合。"},
						{ID: "network", Label: "结果返回", Location: "NETWORK", LatencyMS: federationFloat(34.1), Rows: federationInt(12840), Bytes: federationInt(4821606), Status: "healthy", Detail: "演示阶段：返回结果集；不是持续同步吞吐。"},
						{ID: "local", Label: "本地结果整形", Location: "LOCAL", LatencyMS: federationFloat(24.7), Rows: federationInt(12840), Status: "healthy", Detail: "演示阶段：本地完成最终结果整形。"},
					},
				},
			},
			{
				ID: "lakeview-iceberg-config", Name: "lakeview_iceberg · 部署定义", Kind: "catalog", Provider: "StarRocks Iceberg External Catalog",
				Description: "对象名称和端点来自项目部署定义；控制面尚未执行远端发现或表级验证。", Origin: "configuration", Status: "unverified", Access: "unverified",
				Endpoint: "iceberg-rest:8181", LocalName: "lakeview_iceberg", Owner: "本地部署", SyncScope: "warehouse/lakeview（配置声明）",
				Capabilities: []string{"Iceberg REST", "StarRocks External Catalog", "远端发现未执行"},
				Health: []FederationHealth{
					{ID: "reachability", Label: "目录端点", Status: "unverified", Detail: "仅有部署定义；此工作区未执行 Catalog 探测。", Origin: "configuration"},
					{ID: "discovery", Label: "元数据发现", Status: "unverified", Detail: "尚未获取远端命名空间和表清单。", Origin: "configuration"},
					{ID: "mapping", Label: "对象映射", Status: "unverified", Detail: "没有可核查的远端/本地对象映射。", Origin: "configuration"},
					{ID: "refresh", Label: "快照刷新", Status: "unverified", Detail: "未采集远端或本地 Snapshot。", Origin: "configuration"},
					{ID: "query", Label: "读取验证", Status: "unverified", Detail: "未在此工作区执行 StarRocks 查询。", Origin: "configuration"},
				},
				Mappings: []FederationMapping{},
			},
		},
		Plans: []FederationPlan{},
	}
}

var federationIdentifier = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}$`)

func BuildFederationPlan(draft FederationPlanDraft, now time.Time) (FederationPlan, error) {
	draft.Intent = strings.TrimSpace(draft.Intent)
	draft.Kind = strings.TrimSpace(draft.Kind)
	draft.Provider = strings.TrimSpace(draft.Provider)
	draft.Name = strings.TrimSpace(draft.Name)
	draft.Endpoint = strings.TrimSpace(draft.Endpoint)
	draft.Database = strings.TrimSpace(draft.Database)
	draft.Access = strings.TrimSpace(draft.Access)
	if draft.Intent == "" || len([]rune(draft.Intent)) > 1000 {
		return FederationPlan{}, errors.New("接入目标不能为空且不能超过 1000 个字符")
	}
	if !federationIdentifier.MatchString(draft.Name) {
		return FederationPlan{}, errors.New("本地对象名须以字母开头，且只包含字母、数字和下划线，最长 64 字符")
	}
	if draft.Endpoint == "" || len([]rune(draft.Endpoint)) > 240 || strings.ContainsAny(draft.Endpoint, "\r\n") {
		return FederationPlan{}, errors.New("端点不能为空、不能换行且不能超过 240 个字符")
	}
	if draft.Database == "" || len([]rune(draft.Database)) > 240 || strings.ContainsAny(draft.Database, "\r\n") {
		return FederationPlan{}, errors.New("Warehouse 或数据库不能为空、不能换行且不能超过 240 个字符")
	}
	if !oneOf(draft.Access, "read-only", "read-write") {
		return FederationPlan{}, errors.New("访问模式必须是 read-only 或 read-write")
	}
	validProvider := (draft.Kind == "catalog" && draft.Provider == "iceberg-rest") ||
		(draft.Kind == "fdw" && oneOf(draft.Provider, "postgres", "oracle"))
	if !validProvider {
		return FederationPlan{}, errors.New("不支持的连接类型或提供方")
	}
	plan := FederationPlan{
		ID: fmt.Sprintf("fp-%d", now.UnixMilli()), Name: draft.Name, Kind: draft.Kind, Provider: draft.Provider,
		Intent: draft.Intent, Endpoint: draft.Endpoint, Database: draft.Database, Access: draft.Access,
		ExcludeSensitive: draft.ExcludeSensitive, Status: "saved", Origin: "local-planner", CreatedAt: now,
		Steps: []FederationPlanStep{
			{ID: "prepare", Title: "确认范围与凭证", Detail: "由执行者确认端点、最小权限角色和映射范围；方案不保存密码。", Status: "pending"},
			{ID: "define", Title: "执行连接定义", Detail: "在目标引擎审阅并执行生成的 SQL；保存方案不代表已经执行。", Status: "pending"},
			{ID: "map", Title: "复核对象映射", Detail: "检查远端对象、字段类型和本地命名；不自动推断敏感字段。", Status: "pending"},
			{ID: "verify", Title: "验证后接入遥测", Detail: "执行只读查询或目录发现，并以真实结果替换未验证状态。", Status: "pending"},
		},
		Warnings: []string{"本地规则规划器未调用模型，也未访问外部系统。"},
	}
	if draft.ExcludeSensitive {
		plan.Warnings = append(plan.Warnings, "敏感字段排除仅作为复核要求；执行前必须人工列出字段和策略。")
	}
	if draft.Access == "read-only" {
		plan.Warnings = append(plan.Warnings, "只读是配置意图，仍须由远端最小权限角色和本地授权共同保证。")
	}
	switch draft.Provider {
	case "iceberg-rest":
		plan.SQL = fmt.Sprintf("CREATE EXTERNAL CATALOG %s\nCOMMENT 'LakeView plan; remote validation pending'\nPROPERTIES (\n  'type' = 'iceberg',\n  'iceberg.catalog.type' = 'rest',\n  'iceberg.catalog.uri' = '%s',\n  'iceberg.catalog.warehouse' = '%s'\n);", draft.Name, federationSQLLiteral(draft.Endpoint), federationSQLLiteral(draft.Database))
		plan.Warnings = append(plan.Warnings, "对象存储凭证和网络策略必须在执行环境中单独配置。")
	case "postgres":
		plan.SQL = fmt.Sprintf("CREATE SCHEMA IF NOT EXISTS %s;\nCREATE SERVER %s_server\n  FOREIGN DATA WRAPPER postgres_fdw\n  OPTIONS (host '%s', dbname '%s', port '5432', updatable '%s');\n-- Create a user mapping at execution time; never store its password here.\n-- IMPORT FOREIGN SCHEMA public FROM SERVER %s_server INTO %s;", draft.Name, draft.Name, federationSQLLiteral(draft.Endpoint), federationSQLLiteral(draft.Database), map[string]string{"read-only": "false", "read-write": "true"}[draft.Access], draft.Name, draft.Name)
	case "oracle":
		plan.SQL = fmt.Sprintf("CREATE DATABASE LINK %s\n  CONNECT TO lakeview_reader IDENTIFIED BY \"<provided-at-execution>\"\n  USING '%s';\n-- Target service/schema: %s\n-- Use a least-privilege remote user; DBLink does not enforce this plan's access intent.", draft.Name, federationSQLLiteral(draft.Endpoint), federationSQLLiteral(draft.Database))
	}
	return plan, nil
}

func federationSQLLiteral(value string) string {
	return strings.ReplaceAll(value, "'", "''")
}

func cloneFederation(in FederationWorkspace) FederationWorkspace {
	out := FederationWorkspace{Connections: make([]FederationConnection, len(in.Connections)), Plans: make([]FederationPlan, len(in.Plans))}
	for index, connection := range in.Connections {
		out.Connections[index] = connection
		out.Connections[index].Capabilities = append([]string{}, connection.Capabilities...)
		out.Connections[index].Health = append([]FederationHealth{}, connection.Health...)
		out.Connections[index].Mappings = append([]FederationMapping{}, connection.Mappings...)
		if connection.Query != nil {
			query := *connection.Query
			query.Stages = append([]FederationQueryStage{}, connection.Query.Stages...)
			out.Connections[index].Query = &query
		}
	}
	for index, plan := range in.Plans {
		out.Plans[index] = plan
		out.Plans[index].Steps = append([]FederationPlanStep{}, plan.Steps...)
		out.Plans[index].Warnings = append([]string{}, plan.Warnings...)
	}
	return out
}
