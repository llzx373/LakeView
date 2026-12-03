package control

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Handler struct {
	state *State
	hub   *TelemetryHub
	mux   *http.ServeMux
}

func NewHandler(state *State, uiDist string, hubs ...*TelemetryHub) http.Handler {
	var hub *TelemetryHub
	if len(hubs) > 0 {
		hub = hubs[0]
	}
	if hub == nil {
		hub = NewTelemetryHub(state.Snapshot())
	}
	handler := &Handler{state: state, hub: hub, mux: http.NewServeMux()}
	handler.mux.HandleFunc("GET /api/health", handler.health)
	handler.mux.HandleFunc("GET /api/v1/overview", handler.overview)
	handler.mux.HandleFunc("GET /api/v1/stream", handler.stream)
	handler.mux.HandleFunc("GET /api/v1/assets/{id}/profile", handler.assetProfile)
	handler.mux.HandleFunc("GET /api/v1/assets/{id}/schema", handler.assetSchema)
	handler.mux.HandleFunc("GET /api/v1/assets/{id}/lineage", handler.assetLineage)
	handler.mux.HandleFunc("GET /api/v1/assets/{id}/impact", handler.assetImpact)
	handler.mux.HandleFunc("GET /api/v1/assets/{id}/quality", handler.assetQuality)
	handler.mux.HandleFunc("GET /api/v1/quality/coverage", handler.qualityCoverage)
	// 步骤 11：真实 Iceberg 快照与表维护信息。两个 GET 与维护申请都走按需接口，
	// 不进入 2 秒 SSE 快照；维护申请只登记待审批记录，绝不执行维护动作（路线图 12.3）。
	handler.mux.HandleFunc("GET /api/v1/assets/{id}/snapshots", handler.assetSnapshots)
	handler.mux.HandleFunc("GET /api/v1/assets/{id}/maintenance", handler.assetMaintenance)
	handler.mux.HandleFunc("POST /api/v1/assets/{id}/maintenance/requests", handler.createMaintenanceRequest)
	handler.mux.HandleFunc("GET /api/v1/pipelines/{id}/runs", handler.pipelineRuns)
	handler.mux.HandleFunc("GET /api/v1/pipelines/{id}/runs/summary", handler.pipelineRunSummary)
	handler.mux.HandleFunc("POST /api/v1/pipelines/{id}/runs/requests", handler.createRunRequest)
	handler.mux.HandleFunc("GET /api/v1/pipelines/{id}/streaming", handler.pipelineStreaming)
	handler.mux.HandleFunc("GET /api/v1/pipelines/{id}/streaming/replay", handler.pipelineReplayImpact)
	handler.mux.HandleFunc("POST /api/v1/pipelines/{id}/streaming/replay-requests", handler.createReplayRequest)
	handler.mux.HandleFunc("GET /api/v1/runs/{runId}", handler.pipelineRunDetail)
	handler.mux.HandleFunc("GET /api/v1/queries", handler.queryRuns)
	handler.mux.HandleFunc("GET /api/v1/queries/leaderboard", handler.queryLeaderboard)
	handler.mux.HandleFunc("GET /api/v1/queries/filters", handler.queryFilters)
	handler.mux.HandleFunc("GET /api/v1/queries/{id}", handler.queryRunDetail)
	// 步骤 10：长期历史与跨组件关联链。三者都是按需 GET，不进入 2 秒 SSE 快照。
	handler.mux.HandleFunc("GET /api/v1/history", handler.historySeries)
	handler.mux.HandleFunc("GET /api/v1/history/metrics", handler.historyMetrics)
	handler.mux.HandleFunc("GET /api/v1/history/correlation", handler.historyCorrelation)
	handler.mux.HandleFunc("GET /api/v1/generator", handler.generatorConfig)
	handler.mux.HandleFunc("PUT /api/v1/generator", handler.updateGenerator)
	handler.mux.HandleFunc("PUT /api/v1/generator/scenario", handler.updateScenario)
	handler.mux.HandleFunc("POST /api/v1/generator/faults", handler.injectFault)
	handler.mux.HandleFunc("DELETE /api/v1/generator/faults", handler.clearFaults)
	handler.mux.HandleFunc("POST /api/v1/pipelines", handler.createPipeline)
	handler.mux.HandleFunc("PATCH /api/v1/pipelines/{id}", handler.updatePipeline)
	handler.mux.HandleFunc("POST /api/v1/federation/plans", handler.saveFederationPlan)
	handler.mux.HandleFunc("POST /api/v1/federation/plans/preview", handler.previewFederationPlan)
	handler.mux.HandleFunc("DELETE /api/v1/federation/plans/{id}", handler.deleteFederationPlan)
	// 步骤 12：开放表格式互操作与责任边界。按需 GET，不进入 2 秒 SSE 快照；
	// 未知连接 404 + state=not-connected，连接存在但未编排时 200 + not-collected。
	handler.mux.HandleFunc("GET /api/v1/federation/connections/{id}/interop", handler.connectionInterop)
	// 步骤 13：实际权限、敏感数据与访问审计。四个按需 GET，不进入 2 秒 SSE 快照；
	// 未知资产 / 连接 404 + not-connected，非法 limit / outcome / action 返回 400。
	handler.mux.HandleFunc("GET /api/v1/assets/{id}/access", handler.assetAccess)
	handler.mux.HandleFunc("GET /api/v1/assets/{id}/access/records", handler.assetAccessRecords)
	handler.mux.HandleFunc("GET /api/v1/assets/{id}/access/changes", handler.assetPermissionChanges)
	handler.mux.HandleFunc("GET /api/v1/federation/connections/{id}/access", handler.connectionAccess)
	// 步骤 14：成本、预算与单位经济性。四个按需 GET，不进入 2 秒 SSE 快照；
	// 三种口径严格分离，成本异常只做规则 / 阈值判定，所有区块披露数据延迟与来源。
	handler.mux.HandleFunc("GET /api/v1/costs", handler.costSummary)
	handler.mux.HandleFunc("GET /api/v1/costs/budgets", handler.costBudgets)
	handler.mux.HandleFunc("GET /api/v1/costs/units", handler.costUnits)
	handler.mux.HandleFunc("GET /api/v1/costs/anomalies", handler.costAnomalies)
	// 步骤 15：Warehouse、工作负载与容量管理。三个按需 GET，不进入 2 秒 SSE 快照；
	// 未知 Warehouse 404 + not-connected，非法 from / to 返回 400，
	// 已挂起的 Warehouse 返回 200 + not-collected 并说明原因。
	handler.mux.HandleFunc("GET /api/v1/warehouses", handler.warehouses)
	handler.mux.HandleFunc("GET /api/v1/warehouses/{id}", handler.warehouseDetail)
	handler.mux.HandleFunc("GET /api/v1/warehouses/{id}/timeline", handler.warehouseTimeline)
	// 步骤 16：动态表、物化视图与声明式刷新。三个按需 GET 不进入 2 秒 SSE 快照；
	// 未知对象 404 + not-connected，非法 limit 返回 400，暂停对象返回 200 + not-collected。
	// 刷新 / 暂停 / 恢复只登记待审批申请，绝不执行（路线图 12.3）。
	handler.mux.HandleFunc("GET /api/v1/declarative", handler.declarativeObjects)
	handler.mux.HandleFunc("GET /api/v1/declarative/{id}", handler.declarativeDetail)
	handler.mux.HandleFunc("GET /api/v1/declarative/{id}/refreshes", handler.declarativeRefreshes)
	handler.mux.HandleFunc("POST /api/v1/declarative/{id}/requests", handler.createDeclarativeRequest)
	// 步骤 17：部署版本、配置差异与回滚证据。三个按需 GET + 一个只登记不执行的回滚申请，
	// 都不进入 2 秒 SSE 快照；未知链路 / 部署 404 + not-connected，非法 limit / 申请 400。
	handler.mux.HandleFunc("GET /api/v1/pipelines/{id}/deployments", handler.pipelineDeployments)
	handler.mux.HandleFunc("GET /api/v1/deployments/{id}", handler.deploymentDetail)
	handler.mux.HandleFunc("GET /api/v1/pipelines/{id}/config-drift", handler.pipelineConfigDrift)
	handler.mux.HandleFunc("POST /api/v1/deployments/{id}/rollback-requests", handler.createDeploymentRollbackRequest)
	// 步骤 18：告警、事故与 SLO 的可执行信息（路线图 5.3.5）。五个接口全部按需返回，
	// 不进入 2 秒 SSE 快照；未知事故 404 + not-connected，非法 status / severity / limit
	// 与非法 Ack 参数返回 400。Ack 是本步骤唯一允许的本地状态变更，响应头固定声明
	// X-LakeView-Execution: local-registration，绝不执行修复、回滚或重放。
	handler.mux.HandleFunc("GET /api/v1/slos", handler.slos)
	handler.mux.HandleFunc("GET /api/v1/alerts", handler.alerts)
	handler.mux.HandleFunc("GET /api/v1/incidents", handler.incidents)
	handler.mux.HandleFunc("GET /api/v1/incidents/{id}", handler.incidentDetail)
	handler.mux.HandleFunc("POST /api/v1/incidents/{id}/ack", handler.acknowledgeIncident)
	// 步骤 19：备份、复制、容灾与恢复演练（路线图 5.3.6）。三个接口全部按需返回，
	// 不进入 2 秒 SSE 快照；非法 limit / scope / reason 返回 400。
	// 演练申请只登记（requiresApproval=true、executed=false、state=pending），响应头固定
	// X-LakeView-Execution: not-executed；绝不执行恢复、Failover、Failback 或数据回滚。
	handler.mux.HandleFunc("GET /api/v1/recovery", handler.recoveryOverview)
	handler.mux.HandleFunc("GET /api/v1/recovery/drills", handler.recoveryDrills)
	handler.mux.HandleFunc("POST /api/v1/recovery/drill-requests", handler.createRecoveryDrillRequest)
	// 步骤 20：数据使用热度、消费者与共享关系（路线图 5.1.6）。三个按需 GET + 一个只登记
	// 不执行的弃用申请，都不进入 2 秒 SSE 快照；未知资产 404 + not-connected，
	// 非法 unusedDays / action / reason 返回 400；申请响应头固定
	// X-LakeView-Execution: not-executed，绝不发送通知或改变共享 / 弃用状态。
	handler.mux.HandleFunc("GET /api/v1/assets/{id}/usage", handler.assetUsage)
	handler.mux.HandleFunc("GET /api/v1/assets/{id}/sharing", handler.assetSharing)
	handler.mux.HandleFunc("GET /api/v1/usage/risk", handler.usageRisks)
	handler.mux.HandleFunc("POST /api/v1/assets/{id}/deprecation-requests", handler.createDeprecationRequest)
	// 步骤 21：语义层、指标层与认证指标（路线图 5.1.7、7.1、8）。三个按需 GET，
	// 不进入 2 秒 SSE 快照；未知指标 / 未知资产 404 + not-connected，
	// 已知资产但尚未纳入语义模型时 200 + not-collected（不是空对象）。
	// 认证状态只描述定义评审，验证样本状态单独声明；Agent 只登记消费者标识与类型，
	// 治理细节留给步骤 22。
	handler.mux.HandleFunc("GET /api/v1/semantics/metrics", handler.semanticMetrics)
	handler.mux.HandleFunc("GET /api/v1/semantics/metrics/{id}", handler.semanticMetricDetail)
	handler.mux.HandleFunc("GET /api/v1/assets/{id}/semantics", handler.assetSemantics)
	// 步骤 22：AI 资产治理——模型、Agent、工具、调用、Token、敏感暴露、配置变更与
	// 端到端血缘（路线图 5.1.7、7.2、8）。三个按需 GET，不进入 2 秒 SSE 快照；
	// 未知 AI 资产 / 未知湖仓资产 404 + not-connected，非法 kind / status 返回 400；
	// 已知资产但没有 AI 消费者时 200 + not-collected。不新增独立 AI 导航页（路线图 7.2）。
	handler.mux.HandleFunc("GET /api/v1/ai/assets", handler.aiAssets)
	handler.mux.HandleFunc("GET /api/v1/ai/assets/{id}", handler.aiAssetDetail)
	handler.mux.HandleFunc("GET /api/v1/assets/{id}/ai", handler.assetAIContext)
	// 步骤 23：全域总览升级与治理指标下钻（路线图 7、11、13）。两个按需 GET，
	// 不进入 2 秒 SSE 快照；总览只组合各域已有函数与接口，不复制业务口径。
	// environment / domain / owner 的未知取值由真实聚合的筛选项判定并返回 400，
	// window 只接受 24h / 7d / 30d；没有数据的维度返回 value=null 而不是 0。
	handler.mux.HandleFunc("GET /api/v1/governance", handler.governanceSnapshot)
	handler.mux.HandleFunc("GET /api/v1/governance/filters", handler.governanceFilters)
	handler.mux.Handle("GET /", spaHandler(uiDist))
	return cors(handler.mux)
}

func (h *Handler) health(writer http.ResponseWriter, request *http.Request) {
	writeJSON(writer, http.StatusOK, map[string]any{"status": "ok", "service": "lakeview-control-plane", "time": time.Now(), "sampleId": h.hub.Sequence(), "streamClients": h.hub.SubscriberCount()})
}

func (h *Handler) overview(writer http.ResponseWriter, request *http.Request) {
	writeJSON(writer, http.StatusOK, h.hub.Latest())
}

func (h *Handler) stream(writer http.ResponseWriter, request *http.Request) {
	flusher, ok := writer.(http.Flusher)
	if !ok {
		writeError(writer, http.StatusInternalServerError, "当前服务器不支持流式响应")
		return
	}
	writer.Header().Set("Content-Type", "text/event-stream")
	writer.Header().Set("Cache-Control", "no-cache")
	writer.Header().Set("Connection", "keep-alive")
	writer.Header().Set("X-Accel-Buffering", "no")
	writer.WriteHeader(http.StatusOK)
	_, _ = writer.Write([]byte("retry: 3000\n\n"))
	flusher.Flush()
	latest, updates, cancel := h.hub.Subscribe()
	defer cancel()
	if !writeStreamSnapshot(writer, flusher, latest) {
		return
	}
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-request.Context().Done():
			return
		case snapshot := <-updates:
			if !writeStreamSnapshot(writer, flusher, snapshot) {
				return
			}
		case <-heartbeat.C:
			if _, err := writer.Write([]byte(": keep-alive\n\n")); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func writeStreamSnapshot(writer http.ResponseWriter, flusher http.Flusher, snapshot Snapshot) bool {
	payload, err := json.Marshal(snapshot)
	if err != nil {
		return false
	}
	if _, err := writer.Write([]byte(fmt.Sprintf("id: %d\nevent: snapshot\ndata: ", snapshot.SampleID))); err != nil {
		return false
	}
	if _, err := writer.Write(payload); err != nil {
		return false
	}
	if _, err := writer.Write([]byte("\n\n")); err != nil {
		return false
	}
	flusher.Flush()
	return true
}

// assetProfile 返回单对象画像 Record[AssetProfile]。
// 画像包含数据产品、生命周期、样本与查询示例，属于按需明细，不塞进 SSE 快照；
// 未知资产返回 404 且 state=not-connected，明确说明该资产不在当前目录。
func (h *Handler) assetProfile(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	profile, ok := h.state.AssetProfileByID(id)
	if !ok {
		record, err := NewMissingRecord[AssetProfile](
			DataStateNotConnected,
			fmt.Sprintf("当前目录中不存在 id 为 %q 的资产，无法提供画像", id),
			demoCatalogEvidenceFor("资产画像查找 · 未命中当前演示目录"),
		)
		if err != nil {
			writeError(writer, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(writer, http.StatusNotFound, record)
		return
	}
	writeJSON(writer, http.StatusOK, NewRecord(&profile, profile.Evidence))
}

// assetSchema 返回单对象 Schema 明细 Record[AssetSchema]。
// 完整字段、嵌套结构、约束、分区布局、版本差异、兼容性判定、数据契约与
// 待审批变更都属于按需明细，不塞进 SSE 快照；未知资产返回 404 且 state=not-connected。
func (h *Handler) assetSchema(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	schema, ok := h.state.AssetSchemaByID(id)
	if !ok {
		record, err := NewMissingRecord[AssetSchema](
			DataStateNotConnected,
			fmt.Sprintf("当前目录中不存在 id 为 %q 的资产，无法提供 Schema", id),
			demoCatalogEvidenceFor("Schema 查找 · 未命中当前演示目录"),
		)
		if err != nil {
			writeError(writer, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(writer, http.StatusNotFound, record)
		return
	}
	writeJSON(writer, http.StatusOK, NewRecord(&schema, schema.Evidence))
}

// assetLineage 返回单对象血缘图 Record[LineageGraph]。
// 支持 direction=upstream|downstream|both、depth=1..4 与可选 column；
// 非法参数返回 400 与可读原因，不静默纠正；未知资产返回 404 且 state=not-connected。
func (h *Handler) assetLineage(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	query := request.URL.Query()
	lineageRequest, err := ParseLineageRequest(query.Get("direction"), query.Get("depth"), query.Get("column"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	graph, err := h.state.AssetLineageGraph(id, lineageRequest)
	if err != nil {
		if errors.Is(err, ErrLineageAssetUnknown) {
			record, missingErr := NewMissingRecord[LineageGraph](
				DataStateNotConnected,
				fmt.Sprintf("当前目录中不存在 id 为 %q 的资产，无法提供血缘图", id),
				demoLineageEvidence("资产血缘查找 · 未命中当前演示目录"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, record)
			return
		}
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, NewRecord(&graph, graph.Evidence))
}

// assetImpact 返回单对象影响分析 Record[ImpactAnalysis]。
// column 为空时按表级分析；未知资产 404 + not-connected，未知列 400 且说明原因。
func (h *Handler) assetImpact(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	column := strings.TrimSpace(request.URL.Query().Get("column"))
	analysis, err := h.state.AssetImpactAnalysis(id, column)
	if err != nil {
		if errors.Is(err, ErrLineageAssetUnknown) {
			record, missingErr := NewMissingRecord[ImpactAnalysis](
				DataStateNotConnected,
				fmt.Sprintf("当前目录中不存在 id 为 %q 的资产，无法提供影响分析", id),
				demoLineageEvidence("资产影响分析查找 · 未命中当前演示目录"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, record)
			return
		}
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, NewRecord(&analysis, analysis.Evidence))
}

// assetQuality 返回单对象质量明细 Record[AssetQuality]。
// 规则、最近结果、趋势、失败样本、六维度覆盖与质量事故都属于按需明细，
// 不塞进 SSE 快照；未知资产返回 404 且 state=not-connected。
func (h *Handler) assetQuality(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	quality, ok := h.state.AssetQualityByID(id)
	if !ok {
		record, err := NewMissingRecord[AssetQuality](
			DataStateNotConnected,
			fmt.Sprintf("当前目录中不存在 id 为 %q 的资产，无法提供质量明细", id),
			demoQualityEvidence("资产质量查找 · 未命中当前演示目录"),
		)
		if err != nil {
			writeError(writer, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(writer, http.StatusNotFound, record)
		return
	}
	writeJSON(writer, http.StatusOK, NewRecord(&quality, quality.Evidence))
}

// qualityCoverage 返回全局质量覆盖率 Record[QualityCoverage]。
// 覆盖率用于步骤 23 的总览治理指标；它永远是已定义的聚合结果，
// 即使为 0 也是 collected，而不是用空集合冒充。
func (h *Handler) qualityCoverage(writer http.ResponseWriter, request *http.Request) {
	coverage := h.state.QualityCoverageSnapshot()
	writeJSON(writer, http.StatusOK, NewRecord(&coverage, coverage.Evidence))
}

// assetSnapshots 返回单对象快照明细 Record[SnapshotDetail]。
// limit 只截断列表（1..50），不影响保留与时间旅行推导；
// 未知资产返回 404 且 state=not-connected，非法 limit 返回 400 与可读原因。
func (h *Handler) assetSnapshots(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	limit, err := ParseSnapshotsLimit(request.URL.Query().Get("limit"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	detail, err := h.state.AssetSnapshots(id, limit)
	if err != nil {
		if errors.Is(err, ErrSnapshotAssetUnknown) {
			record, missingErr := NewMissingRecord[SnapshotDetail](
				DataStateNotConnected,
				fmt.Sprintf("当前目录中不存在 id 为 %q 的资产，无法提供快照与维护明细", id),
				demoSnapshotEvidence("快照查找 · 未命中当前演示目录"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, record)
			return
		}
		if errors.Is(err, ErrSnapshotQueryInvalid) {
			writeError(writer, http.StatusBadRequest, err.Error())
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, NewRecord(&detail, detail.Evidence))
}

// assetMaintenance 返回单对象表维护明细 Record[MaintenanceDetail]。
// 历史、自动维护继承层级与可执行操作清单都属于按需明细，不进入 SSE 快照。
func (h *Handler) assetMaintenance(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	detail, err := h.state.AssetMaintenance(id)
	if err != nil {
		if errors.Is(err, ErrSnapshotAssetUnknown) {
			record, missingErr := NewMissingRecord[MaintenanceDetail](
				DataStateNotConnected,
				fmt.Sprintf("当前目录中不存在 id 为 %q 的资产，无法提供表维护明细", id),
				demoSnapshotEvidence("表维护查找 · 未命中当前演示目录"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, record)
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, NewRecord(&detail, detail.Evidence))
}

// createMaintenanceRequest 登记一条待审批维护申请。
// 安全边界：本接口只会返回 requiresApproval=true、executed=false、state=pending 的记录，
// 不会调用维护执行器、不会压缩 / 清理 / 过期快照 / 重写 Manifest / 重算统计信息，
// 也不会把申请标记为已执行（路线图 12.3）。
func (h *Handler) createMaintenanceRequest(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	var input MaintenanceRequestInput
	if err := decodeJSON(writer, request, &input); err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	maintenanceRequest, err := h.state.CreateMaintenanceRequest(id, input)
	if err != nil {
		switch {
		case errors.Is(err, ErrSnapshotAssetUnknown):
			missing, missingErr := NewMissingRecord[MaintenanceRequest](
				DataStateNotConnected,
				fmt.Sprintf("当前目录中不存在 id 为 %q 的资产，无法登记维护申请", id),
				demoSnapshotEvidence("维护申请登记 · 未命中当前演示目录"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		case errors.Is(err, ErrMaintenanceRequestInvalid):
			writeError(writer, http.StatusBadRequest, err.Error())
			return
		default:
			writeError(writer, http.StatusInternalServerError, err.Error())
			return
		}
	}
	record := NewRecord(&maintenanceRequest, maintenanceRequest.Evidence)
	writer.Header().Set("X-LakeView-Execution", "not-executed")
	writeJSON(writer, http.StatusCreated, record)
}

// pipelineRuns 返回链路运行列表 Collection[PipelineRunSummary]。
// limit 与 status 非法返回 400；未知链路返回 404 + not-connected；
// 链路存在但尚未采集运行历史返回 200 + not-collected（与空集合区分）。
func (h *Handler) pipelineRuns(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	query, err := ParseRunsQuery(request.URL.Query().Get("limit"), request.URL.Query().Get("status"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	collection, err := h.state.PipelineRuns(id, query)
	if err != nil {
		if errors.Is(err, ErrRunPipelineUnknown) {
			missing, missingErr := NewMissingCollection[PipelineRunSummary](
				DataStateNotConnected,
				fmt.Sprintf("当前运行历史演示数据中不存在 id 为 %q 的链路，无法提供运行列表", id),
				demoRunsEvidence("运行列表查找 · 未命中当前演示数据"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, collection)
}

// pipelineRunDetail 返回单次运行的完整明细 Record[PipelineRunDetail]。
// 明细包含 Attempt、任务实例、DAG 与关键路径、失败日志、回填、关联资产与下游影响数。
func (h *Handler) pipelineRunDetail(writer http.ResponseWriter, request *http.Request) {
	runID := strings.TrimSpace(request.PathValue("runId"))
	detail, err := h.state.RunDetail(runID)
	if err != nil {
		if errors.Is(err, ErrRunUnknown) {
			missing, missingErr := NewMissingRecord[PipelineRunDetail](
				DataStateNotConnected,
				fmt.Sprintf("当前运行历史演示数据中不存在 runId 为 %q 的运行", runID),
				demoRunsEvidence("运行详情查找 · 未命中当前演示数据"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, NewRecord(&detail, detail.Evidence))
}

// pipelineRunSummary 返回运行健康摘要 Record[PipelineRunHealth]。
// 没有可判定的运行样本时不返回成功率（successRate=null），不能展示伪造的 100%。
func (h *Handler) pipelineRunSummary(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	result, err := h.state.PipelineRunsHealth(id)
	if err != nil {
		if errors.Is(err, ErrRunPipelineUnknown) {
			missing, missingErr := NewMissingRecord[PipelineRunHealth](
				DataStateNotConnected,
				fmt.Sprintf("当前运行历史演示数据中不存在 id 为 %q 的链路，无法提供运行摘要", id),
				demoRunsEvidence("运行摘要查找 · 未命中当前演示数据"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	if result.State != DataStateCollected {
		missing, missingErr := NewMissingRecord[PipelineRunHealth](
			result.State,
			result.Reason,
			demoRunsEvidence("运行健康摘要 · 未采集"),
		)
		if missingErr != nil {
			writeError(writer, http.StatusInternalServerError, missingErr.Error())
			return
		}
		writeJSON(writer, http.StatusOK, missing)
		return
	}
	health := result.Health
	writeJSON(writer, http.StatusOK, NewRecord(&health, health.Evidence))
}

// createRunRequest 登记一条待审批的重跑或回填申请。
// 安全边界：本接口只会返回 requiresApproval=true、executed=false、state=pending 的记录，
// 不会调用调度器、不会重跑、不会回填，也不会把申请标记为已执行。
func (h *Handler) createRunRequest(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	var input RunRequestInput
	if err := decodeJSON(writer, request, &input); err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	runRequest, err := h.state.CreateRunRequest(id, input)
	if err != nil {
		switch {
		case errors.Is(err, ErrRunPipelineUnknown):
			missing, missingErr := NewMissingRecord[RunRequest](
				DataStateNotConnected,
				fmt.Sprintf("当前运行历史演示数据中不存在 id 为 %q 的链路，无法登记运行申请", id),
				demoRunsEvidence("运行申请登记 · 未命中当前演示数据"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		case errors.Is(err, ErrRunUnknown):
			missing, missingErr := NewMissingRecord[RunRequest](
				DataStateNotConnected,
				err.Error(),
				demoRunsEvidence("运行申请登记 · 目标运行不存在"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		case errors.Is(err, ErrRunRequestInvalid):
			writeError(writer, http.StatusBadRequest, err.Error())
			return
		default:
			writeError(writer, http.StatusInternalServerError, err.Error())
			return
		}
	}
	record := NewRecord(&runRequest, runRequest.Evidence)
	writer.Header().Set("X-LakeView-Execution", "not-executed")
	writeJSON(writer, http.StatusCreated, record)
}

// pipelineStreaming 返回流处理正确性聚合 Record[StreamingCorrectness]。
// 聚合包含 lag、CDC 位点、watermark、checkpoint、savepoint、backpressure、
// exactly-once 覆盖与 DLQ，每块独立 collected 标记与证据；它是按需明细，
// 不进入 2 秒一次 SSE 快照。未知链路 404 + not-connected；
// 链路存在但未采集时返回 200 + not-collected，不能用“全部健康”的空结构冒充。
func (h *Handler) pipelineStreaming(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	result, err := h.state.PipelineStreaming(id)
	if err != nil {
		if errors.Is(err, ErrStreamingPipelineUnknown) {
			missing, missingErr := NewMissingRecord[StreamingCorrectness](
				DataStateNotConnected,
				fmt.Sprintf("当前流处理演示数据中不存在 id 为 %q 的链路，无法提供流处理正确性明细", id),
				demoStreamingEvidence("流处理正确性查找 · 未命中当前演示数据"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	if result.State != DataStateCollected {
		missing, missingErr := NewMissingRecord[StreamingCorrectness](
			result.State,
			result.Reason,
			demoStreamingEvidence("流处理正确性 · 未采集"),
		)
		if missingErr != nil {
			writeError(writer, http.StatusInternalServerError, missingErr.Error())
			return
		}
		writeJSON(writer, http.StatusOK, missing)
		return
	}
	value := result.Correctness
	writeJSON(writer, http.StatusOK, NewRecord(&value, value.Evidence))
}

// pipelineReplayImpact 只返回从 offset 或 savepoint 重放的影响分析，不执行重放。
// source / checkpointId / offset 非法返回 400；未知链路 404 + not-connected。
func (h *Handler) pipelineReplayImpact(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	query := request.URL.Query()
	replayQuery, err := ParseReplayQuery(query.Get("source"), query.Get("checkpointId"), query.Get("offset"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	result, err := h.state.PipelineReplayImpact(id, replayQuery)
	if err != nil {
		if errors.Is(err, ErrStreamingPipelineUnknown) {
			missing, missingErr := NewMissingRecord[ReplayImpact](
				DataStateNotConnected,
				fmt.Sprintf("当前流处理演示数据中不存在 id 为 %q 的链路，无法提供重放影响分析", id),
				demoStreamingEvidence("重放影响分析 · 未命中当前演示数据"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		}
		if errors.Is(err, ErrReplayRequestInvalid) || errors.Is(err, ErrReplayTargetUnknown) {
			writeError(writer, http.StatusBadRequest, err.Error())
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	if result.State != DataStateCollected {
		missing, missingErr := NewMissingRecord[ReplayImpact](
			result.State,
			result.Reason,
			demoStreamingEvidence("重放影响分析 · 未采集"),
		)
		if missingErr != nil {
			writeError(writer, http.StatusInternalServerError, missingErr.Error())
			return
		}
		writeJSON(writer, http.StatusOK, missing)
		return
	}
	impact := result.Impact
	writeJSON(writer, http.StatusOK, NewRecord(&impact, impact.Evidence))
}

// createReplayRequest 登记一条待审批的重放申请。
// 安全边界：本接口只会返回 requiresApproval=true、executed=false、state=pending 的记录，
// 不会调用 Flink、不会回退 offset、不会恢复状态，也不会把申请标记为已执行（路线图 12.3）。
func (h *Handler) createReplayRequest(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	var input ReplayRequestInput
	if err := decodeJSON(writer, request, &input); err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	replayRequest, err := h.state.CreateReplayRequest(id, input)
	if err != nil {
		switch {
		case errors.Is(err, ErrStreamingPipelineUnknown):
			missing, missingErr := NewMissingRecord[ReplayRequest](
				DataStateNotConnected,
				fmt.Sprintf("当前流处理演示数据中不存在 id 为 %q 的链路，无法登记重放申请", id),
				demoStreamingEvidence("重放申请登记 · 未命中当前演示数据"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		case errors.Is(err, ErrReplayRequestInvalid), errors.Is(err, ErrReplayTargetUnknown):
			writeError(writer, http.StatusBadRequest, err.Error())
			return
		default:
			writeError(writer, http.StatusInternalServerError, err.Error())
			return
		}
	}
	record := NewRecord(&replayRequest, replayRequest.Evidence)
	writer.Header().Set("X-LakeView-Execution", "not-executed")
	writeJSON(writer, http.StatusCreated, record)
}

// queryRuns 返回通用 SQL 查询历史列表 Collection[QueryRunSummary]。
// limit / status / user / role / warehouse / database / from / to / sort 非法返回 400 与可读原因；
// 查询历史属于按需明细，不进入 2 秒一次 SSE 快照。
func (h *Handler) queryRuns(writer http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	parsed, err := ParseQueriesQuery(
		query.Get("limit"), query.Get("status"),
		query.Get("user"), query.Get("role"), query.Get("warehouse"), query.Get("database"),
		query.Get("from"), query.Get("to"), query.Get("sort"),
	)
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, h.state.QueryRuns(parsed))
}

// queryRunDetail 返回单条查询的完整明细 Record[QueryRunDetail]。
// 包含 IO、资源、阶段、算子级 Query Profile、成本估算、指纹历史、错误与重试，
// 并附带当前演示目录资产与步骤 05 血缘 producerId 的跨页引用。
func (h *Handler) queryRunDetail(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	detail, err := h.state.QueryRunDetail(id)
	if err != nil {
		if errors.Is(err, ErrQueryUnknown) {
			missing, missingErr := NewMissingRecord[QueryRunDetail](
				DataStateNotConnected,
				fmt.Sprintf("当前查询演示数据中不存在 queryId 为 %q 的查询", id),
				demoQueriesEvidence("查询详情查找 · 未命中当前演示数据"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, NewRecord(&detail, detail.Evidence))
}

// queryLeaderboard 返回慢查询、失败查询与高扫描查询排行榜 Record[QueryLeaderboard]。
// window 只接受 1h / 24h / 7d，非法返回 400；样本不足的榜单在载荷里显式标注，不伪造排名。
func (h *Handler) queryLeaderboard(writer http.ResponseWriter, request *http.Request) {
	window, err := ParseQueryLeaderboardWindow(request.URL.Query().Get("window"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	board := h.state.QueryLeaderboard(window)
	writeJSON(writer, http.StatusOK, NewRecord(&board, board.Evidence))
}

// queryFilters 返回由演示查询数据真实聚合出的过滤器选项 Record[QueryFilterOptions]。
func (h *Handler) queryFilters(writer http.ResponseWriter, request *http.Request) {
	options := h.state.QueryFilterOptions()
	writeJSON(writer, http.StatusOK, NewRecord(&options, options.Evidence))
}

// historySeries 返回单个指标 + 粒度的长期历史 Record[HistorySeries]。
// 未知 metric / 粒度、from 晚于 to、超出保留期返回 400 与可读原因；
// 窗口尚未积累历史返回 200 + state=not-collected，同时保留保留期、采样与降采样披露。
func (h *Handler) historySeries(writer http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	parsed, err := ParseHistoryRequest(query.Get("metric"), query.Get("granularity"), query.Get("from"), query.Get("to"), time.Now())
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	store := h.state.HistoryStore()
	if store == nil {
		record, missingErr := NewMissingRecord[HistorySeries](
			DataStateNotConnected,
			"长期历史存储尚未初始化：控制面没有挂载历史记录器，因此无法读取或积累分钟/小时/天级历史",
			historyUnavailableEvidence(),
		)
		if missingErr != nil {
			writeError(writer, http.StatusInternalServerError, missingErr.Error())
			return
		}
		writeJSON(writer, http.StatusOK, record)
		return
	}
	record, err := store.Query(parsed, time.Now())
	if err != nil {
		if isHistoryQueryError(err) {
			writeError(writer, http.StatusBadRequest, err.Error())
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, record)
}

// historyMetrics 返回可查询指标目录 Collection[HistoryMetricInfo]：
// 每个指标的粒度、保留期、采样间隔、降采样规则与已积累历史范围。
func (h *Handler) historyMetrics(writer http.ResponseWriter, request *http.Request) {
	store := h.state.HistoryStore()
	if store == nil {
		collection, err := NewMissingCollection[HistoryMetricInfo](
			DataStateNotConnected,
			"长期历史存储尚未初始化：控制面没有挂载历史记录器",
			historyUnavailableEvidence(),
		)
		if err != nil {
			writeError(writer, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(writer, http.StatusOK, collection)
		return
	}
	writeJSON(writer, http.StatusOK, store.MetricInfo(time.Now()))
}

// historyCorrelation 返回跨组件关联链 Record[CorrelationChain]。
// 至少需要一个标识（runId / queryId / snapshotId / assetId / pipelineId）；
// 返回对象的 traceState 恒为 field-match：这是字段匹配关联，不是分布式 Trace。
func (h *Handler) historyCorrelation(writer http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	parsed, err := ParseCorrelationQuery(
		query.Get("runId"), query.Get("queryId"), query.Get("snapshotId"), query.Get("assetId"), query.Get("pipelineId"),
	)
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	record, err := h.state.CorrelationChain(parsed)
	if err != nil {
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	if record.State != DataStateCollected {
		writeJSON(writer, http.StatusNotFound, record)
		return
	}
	writeJSON(writer, http.StatusOK, record)
}

// isHistoryQueryError 判断是否为可由调用方修正的参数错误（HTTP 400）。
func isHistoryQueryError(err error) bool {
	return errors.Is(err, ErrHistoryMetricUnknown) ||
		errors.Is(err, ErrHistoryGranularityInvalid) ||
		errors.Is(err, ErrHistoryRangeInvalid) ||
		errors.Is(err, ErrHistoryRangeExpired)
}

// historyUnavailableEvidence 说明历史存储未挂载时的证据口径。
func historyUnavailableEvidence() EvidenceMeta {
	return ConfigurationEvidence(
		"control/history.go 长期历史存储",
		"历史记录器未挂载 · 未采集任何分钟/小时/天级历史",
		WithRetention("未启用"),
	)
}

func (h *Handler) generatorConfig(writer http.ResponseWriter, request *http.Request) {
	writeJSON(writer, http.StatusOK, h.state.GeneratorConfig())
}

func (h *Handler) updateGenerator(writer http.ResponseWriter, request *http.Request) {
	var config GeneratorConfig
	if err := decodeJSON(writer, request, &config); err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	snapshot, err := h.state.SetGeneratorConfig(config)
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, h.hub.Publish(snapshot))
}

func (h *Handler) updateScenario(writer http.ResponseWriter, request *http.Request) {
	var input struct {
		Scenario string `json:"scenario"`
	}
	if err := decodeJSON(writer, request, &input); err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	snapshot, err := h.state.SetGeneratorScenario(input.Scenario)
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, h.hub.Publish(snapshot))
}

func (h *Handler) injectFault(writer http.ResponseWriter, request *http.Request) {
	var input struct {
		GeneratorFault
		Active *bool `json:"active"`
	}
	if err := decodeJSON(writer, request, &input); err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	active := input.Active == nil || *input.Active
	snapshot, err := h.state.SetGeneratorFault(input.GeneratorFault, active)
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, h.hub.Publish(snapshot))
}

func (h *Handler) clearFaults(writer http.ResponseWriter, request *http.Request) {
	writeJSON(writer, http.StatusOK, h.hub.Publish(h.state.ClearGeneratorFaults()))
}

func (h *Handler) createPipeline(writer http.ResponseWriter, request *http.Request) {
	var draft PipelineDraft
	if err := decodeJSON(writer, request, &draft); err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	snapshot, err := h.state.CreatePipeline(draft)
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(writer, http.StatusCreated, h.hub.Publish(snapshot))
}

func (h *Handler) updatePipeline(writer http.ResponseWriter, request *http.Request) {
	var action PipelineAction
	if err := decodeJSON(writer, request, &action); err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	snapshot, err := h.state.SetPipelineStatus(request.PathValue("id"), action.Action)
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "未找到") {
			status = http.StatusNotFound
		}
		writeError(writer, status, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, h.hub.Publish(snapshot))
}

func (h *Handler) saveFederationPlan(writer http.ResponseWriter, request *http.Request) {
	var draft FederationPlanDraft
	if err := decodeJSON(writer, request, &draft); err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	snapshot, err := h.state.SaveFederationPlan(draft)
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(writer, http.StatusCreated, h.hub.Publish(snapshot))
}

func (h *Handler) previewFederationPlan(writer http.ResponseWriter, request *http.Request) {
	var draft FederationPlanDraft
	if err := decodeJSON(writer, request, &draft); err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	plan, err := BuildFederationPlan(draft, time.Now())
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	plan.Status = "preview"
	writeJSON(writer, http.StatusOK, plan)
}

func (h *Handler) deleteFederationPlan(writer http.ResponseWriter, request *http.Request) {
	snapshot, err := h.state.DeleteFederationPlan(request.PathValue("id"))
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "未找到") {
			status = http.StatusNotFound
		}
		writeError(writer, status, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, h.hub.Publish(snapshot))
}

// connectionInterop 返回单连接的互操作与责任边界 Record[InteropBoundary]。
// 聚合包含 Catalog 所有权、存储边界、引擎读写矩阵、表类型责任、Catalog 同步、
// 写冲突、成本 / Egress 风险与责任矩阵，每块独立 collected + 证据；
// 它是按需明细，不进入 2 秒一次 SSE 快照。未知连接 404 + not-connected；
// 连接存在但没有互操作演示数据时 200 + not-collected，不能冒充已采集。
func (h *Handler) connectionInterop(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	result, err := h.state.ConnectionInterop(id)
	if err != nil {
		if errors.Is(err, ErrInteropConnectionUnknown) {
			missing, missingErr := NewMissingRecord[InteropBoundary](
				DataStateNotConnected,
				fmt.Sprintf("当前联邦演示数据中不存在 id 为 %q 的连接，无法提供互操作与责任边界", id),
				demoInteropEvidence("互操作与责任边界 · 未命中当前演示连接"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	if result.State != DataStateCollected {
		missing, missingErr := NewMissingRecord[InteropBoundary](
			result.State,
			result.Reason,
			demoInteropEvidence("互操作与责任边界 · 未采集"),
		)
		if missingErr != nil {
			writeError(writer, http.StatusInternalServerError, missingErr.Error())
			return
		}
		writeJSON(writer, http.StatusOK, missing)
		return
	}
	boundary := result.Boundary
	writeJSON(writer, http.StatusOK, NewRecord(&boundary, boundary.Evidence))
}

// assetAccess 返回单资产权限与访问聚合 Record[AssetAccess]。
// 有效权限、四类策略、敏感分类、凭证与网络边界都是按需明细，不进入 SSE 快照；
// 未知资产返回 404 + not-connected，不能把「没有该资产」展示成「没有权限数据」。
func (h *Handler) assetAccess(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	access, ok := h.state.AssetAccessByID(id)
	if !ok {
		record, err := NewMissingRecord[AssetAccess](
			DataStateNotConnected,
			fmt.Sprintf("当前目录中不存在 id 为 %q 的资产，无法提供权限与访问明细", id),
			demoAccessEvidence("权限与访问 · 未命中当前演示目录"),
		)
		if err != nil {
			writeError(writer, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(writer, http.StatusNotFound, record)
		return
	}
	writeJSON(writer, http.StatusOK, NewRecord(&access, access.Evidence))
}

// assetAccessRecords 返回资产访问记录 Collection[AccessRecord]。
// limit 必须是 1..100，outcome / action 为空表示不过滤；非法参数返回 400，
// 未知资产返回 404 + not-connected，过滤后为空返回 empty（不是未采集）。
func (h *Handler) assetAccessRecords(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	query := request.URL.Query()
	filter, err := ParseAccessRecordFilter(query.Get("limit"), query.Get("outcome"), query.Get("action"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	collection, err := h.state.AssetAccessRecords(id, filter)
	if err != nil {
		if errors.Is(err, ErrAccessAssetUnknown) {
			missing, missingErr := NewMissingCollection[AccessRecord](
				DataStateNotConnected,
				fmt.Sprintf("当前目录中不存在 id 为 %q 的资产，无法提供访问记录", id),
				demoAccessEvidence("访问记录 · 未命中当前演示目录"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		}
		if errors.Is(err, ErrAccessQueryInvalid) {
			writeError(writer, http.StatusBadRequest, err.Error())
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, collection)
}

// assetPermissionChanges 返回资产权限变更历史 Collection[PermissionChange]。
// 变更记录按时间从新到旧返回；没有变更记录时是 empty，不是 not-collected。
func (h *Handler) assetPermissionChanges(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	collection, err := h.state.AssetPermissionChanges(id)
	if err != nil {
		if errors.Is(err, ErrAccessAssetUnknown) {
			missing, missingErr := NewMissingCollection[PermissionChange](
				DataStateNotConnected,
				fmt.Sprintf("当前目录中不存在 id 为 %q 的资产，无法提供权限变更历史", id),
				demoAccessEvidence("权限变更历史 · 未命中当前演示目录"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, collection)
}

// connectionAccess 返回单连接的访问意图与实际生效权限 Record[ConnectionAccessSummary]。
// 只读意图不等于远端已强制只读：无法验证时返回 unverified 与原因。
// 未知连接 404 + not-connected；连接存在但未编排时 200 + not-collected。
func (h *Handler) connectionAccess(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	result, err := h.state.ConnectionAccessByID(id)
	if err != nil {
		if errors.Is(err, ErrAccessConnectionUnknown) {
			missing, missingErr := NewMissingRecord[ConnectionAccessSummary](
				DataStateNotConnected,
				fmt.Sprintf("当前联邦演示数据中不存在 id 为 %q 的连接，无法提供实际有效权限", id),
				demoAccessEvidence("连接实际有效权限 · 未命中当前演示连接"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	if result.State != DataStateCollected {
		missing, missingErr := NewMissingRecord[ConnectionAccessSummary](
			result.State,
			result.Reason,
			demoAccessEvidence("连接实际有效权限 · 未采集"),
		)
		if missingErr != nil {
			writeError(writer, http.StatusInternalServerError, missingErr.Error())
			return
		}
		writeJSON(writer, http.StatusOK, missing)
		return
	}
	summary := result.Summary
	writeJSON(writer, http.StatusOK, NewRecord(&summary, summary.Evidence))
}

// costSummary 返回成本汇总 Record[CostSummary]。
// groupBy / basis / from / to 非法或超出可用范围返回 400；三种口径分别列示，
// basis=all 时 mixedBasis=true 并给出组成说明，不提供跨口径合计。
func (h *Handler) costSummary(writer http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	parsed, err := ParseCostQuery(query.Get("from"), query.Get("to"), query.Get("groupBy"), query.Get("basis"), time.Now())
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, h.state.CostSummary(parsed))
}

// costBudgets 返回预算集合 Collection[Budget]。
// 已消耗按实际账单与估算分别给出；预测超支时间按线性外推规则计算，不是机器学习。
func (h *Handler) costBudgets(writer http.ResponseWriter, request *http.Request) {
	writeJSON(writer, http.StatusOK, h.state.CostBudgets())
}

// costUnits 返回单位经济性 Record[UnitEconomics]。
// window 只接受 24h / 7d / 30d，非法返回 400；分母为 0 的指标返回 not-applicable。
func (h *Handler) costUnits(writer http.ResponseWriter, request *http.Request) {
	window, err := ParseCostWindow(request.URL.Query().Get("window"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, h.state.CostUnitEconomics(window))
}

// costAnomalies 返回规则判定的成本异常集合 Collection[CostAnomaly]。
// window 只接受 24h / 7d / 30d；样本不足的记录会保留 sampleSufficient=false 与原因。
func (h *Handler) costAnomalies(writer http.ResponseWriter, request *http.Request) {
	window, err := ParseCostWindow(request.URL.Query().Get("window"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, h.state.CostAnomalies(window))
}

// warehouses 返回 Warehouse 列表 Collection[WarehouseSummary]。
// 列表只给规格、Owner、环境、状态、运行 / 排队、最大并发与平均排队时长；
// Auto-scale、Slot、资源与建议等明细走独立 GET，不塞进列表载荷。
func (h *Handler) warehouses(writer http.ResponseWriter, request *http.Request) {
	writeJSON(writer, http.StatusOK, h.state.Warehouses())
}

// warehouseDetail 返回单个 Warehouse 的完整详情 Record[WarehouseDetail]。
// 未知 Warehouse 返回 404 且 state=not-connected；已挂起的 Warehouse 仍返回 200，
// 但由各区块自行声明 not-collected 与原因，避免把“未采集”伪装成零值。
func (h *Handler) warehouseDetail(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	detail, err := h.state.WarehouseDetailByID(id)
	if err != nil {
		if errors.Is(err, ErrWarehouseUnknown) {
			missing, missingErr := NewMissingRecord[WarehouseDetail](
				DataStateNotConnected,
				fmt.Sprintf("当前 Warehouse 演示数据中不存在 id 为 %q 的 Warehouse，无法提供容量详情", id),
				demoWarehouseEvidence("Warehouse 详情查找 · 未命中当前演示域", ""),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, NewRecord(&detail, detail.Evidence))
}

// warehouseTimeline 返回资源变更 × 查询性能叠加时间线 Record[ResourceTimeline]。
// from / to 非法或只给一个返回 400；未知 Warehouse 返回 404 + not-connected；
// 已挂起返回 200 + not-collected；窗口内没有数据返回 200 + empty。
func (h *Handler) warehouseTimeline(writer http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	parsed, err := ParseWarehouseTimelineQuery(query.Get("from"), query.Get("to"), time.Now())
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	id := strings.TrimSpace(request.PathValue("id"))
	record, err := h.state.WarehouseTimeline(id, parsed)
	if err != nil {
		if errors.Is(err, ErrWarehouseUnknown) {
			missing, missingErr := NewMissingRecord[ResourceTimeline](
				DataStateNotConnected,
				fmt.Sprintf("当前 Warehouse 演示数据中不存在 id 为 %q 的 Warehouse，无法提供时间线", id),
				demoWarehouseEvidence("Warehouse 时间线查找 · 未命中当前演示域", ""),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, record)
}

// declarativeObjects 返回声明式对象清单 Collection[DeclarativeObjectSummary]。
// 列表只给类型、命名空间、Owner、状态、目标 / 实际新鲜度、违约标记与刷新模式；
// 定义、依赖、刷新历史与一致性等明细走独立 GET，不塞进列表载荷，也不进入 SSE 快照。
func (h *Handler) declarativeObjects(writer http.ResponseWriter, request *http.Request) {
	writeJSON(writer, http.StatusOK, h.state.DeclarativeObjects())
}

// declarativeDetail 返回单个声明式对象详情 Record[DeclarativeDetail]。
// 未知对象返回 404 且 state=not-connected，不能把「没有该对象」显示成「没有刷新数据」。
func (h *Handler) declarativeDetail(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	record, err := h.state.DeclarativeObjectDetail(id)
	if err != nil {
		if errors.Is(err, ErrDeclarativeObjectUnknown) {
			missing, missingErr := NewMissingRecord[DeclarativeDetail](
				DataStateNotConnected,
				fmt.Sprintf("当前声明式刷新演示数据中不存在 id 为 %q 的对象，无法提供定义与刷新明细", id),
				demoDeclarativeEvidence("声明式对象详情查找 · 未命中当前演示数据"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, record)
}

// declarativeRefreshes 返回声明式对象的刷新历史 Collection[RefreshRun]。
// limit 必须是 1..50（默认 10）；非法 limit 返回 400；未知对象 404 + not-connected；
// 暂停对象返回 200 + not-collected 并说明原因，而不是空集合。
func (h *Handler) declarativeRefreshes(writer http.ResponseWriter, request *http.Request) {
	limit, err := ParseDeclarativeRefreshLimit(request.URL.Query().Get("limit"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	id := strings.TrimSpace(request.PathValue("id"))
	collection, err := h.state.DeclarativeRefreshes(id, limit)
	if err != nil {
		if errors.Is(err, ErrDeclarativeObjectUnknown) {
			missing, missingErr := NewMissingCollection[RefreshRun](
				DataStateNotConnected,
				fmt.Sprintf("当前声明式刷新演示数据中不存在 id 为 %q 的对象，无法提供刷新历史", id),
				demoDeclarativeEvidence("刷新历史查找 · 未命中当前演示数据"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		}
		if errors.Is(err, ErrDeclarativeQueryInvalid) {
			writeError(writer, http.StatusBadRequest, err.Error())
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, collection)
}

// createDeclarativeRequest 登记一条待审批的刷新 / 暂停 / 恢复申请。
// 安全边界：本接口只会返回 requiresApproval=true、executed=false、state=pending 的记录，
// 不会调用刷新执行器、不会改变对象状态、不会触发全量刷新或重新初始化，
// 也不会把申请标记为已执行（路线图 12.3）。响应头固定声明 X-LakeView-Execution: not-executed。
func (h *Handler) createDeclarativeRequest(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	var input DeclarativeRequestInput
	if err := decodeJSON(writer, request, &input); err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	declarativeRequest, err := h.state.CreateDeclarativeRequest(id, input)
	if err != nil {
		switch {
		case errors.Is(err, ErrDeclarativeObjectUnknown):
			missing, missingErr := NewMissingRecord[DeclarativeRequest](
				DataStateNotConnected,
				fmt.Sprintf("当前声明式刷新演示数据中不存在 id 为 %q 的对象，无法登记操作申请", id),
				demoDeclarativeEvidence("声明式刷新申请登记 · 未命中当前演示数据"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		case errors.Is(err, ErrDeclarativeRequestInvalid):
			writeError(writer, http.StatusBadRequest, err.Error())
			return
		default:
			writeError(writer, http.StatusInternalServerError, err.Error())
			return
		}
	}
	record := NewRecord(&declarativeRequest, declarativeRequest.Evidence)
	writer.Header().Set("X-LakeView-Execution", "not-executed")
	writeJSON(writer, http.StatusCreated, record)
}

// pipelineDeployments 返回单条链路的部署列表 Collection[DeploymentSummary]。
// limit 非法返回 400；未知链路 404 + not-connected；列表只给版本、Commit、环境、
// 部署人与审批人、三状态徽章与漂移标记，明细走独立 GET。
func (h *Handler) pipelineDeployments(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	limit, err := ParseDeploymentLimit(request.URL.Query().Get("limit"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	collection, err := h.state.PipelineDeployments(id, limit)
	if err != nil {
		if errors.Is(err, ErrDeploymentPipelineUnknown) {
			missing, missingErr := NewMissingCollection[DeploymentSummary](
				DataStateNotConnected,
				fmt.Sprintf("当前部署演示数据中不存在 id 为 %q 的链路，无法提供部署列表", id),
				demoDeploymentEvidence("部署列表查找 · 未命中当前演示数据"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		}
		if errors.Is(err, ErrDeploymentQueryInvalid) {
			writeError(writer, http.StatusBadRequest, err.Error())
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, collection)
}

// deploymentDetail 返回单个部署的完整明细 Record[DeploymentDetail]。
// 明细包含 Artifact、配置差异、定义文本差异、性能影响、回滚证据、配置漂移与
// Schema 变更关联；未知部署 404 + not-connected。
func (h *Handler) deploymentDetail(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	record, err := h.state.DeploymentDetailByID(id)
	if err != nil {
		if errors.Is(err, ErrDeploymentUnknown) {
			missing, missingErr := NewMissingRecord[DeploymentDetail](
				DataStateNotConnected,
				fmt.Sprintf("当前部署演示数据中不存在 id 为 %q 的部署", id),
				demoDeploymentEvidence("部署详情查找 · 未命中当前演示数据"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, record)
}

// pipelineConfigDrift 返回链路当前已应用部署的配置漂移 Record[ConfigDrift]。
// 未知链路 404 + not-connected；没有已应用部署时 200 + not-collected 并说明原因。
func (h *Handler) pipelineConfigDrift(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	record, err := h.state.PipelineConfigDrift(id)
	if err != nil {
		if errors.Is(err, ErrDeploymentPipelineUnknown) {
			missing, missingErr := NewMissingRecord[ConfigDrift](
				DataStateNotConnected,
				fmt.Sprintf("当前部署演示数据中不存在 id 为 %q 的链路，无法提供配置漂移", id),
				demoDeploymentEvidence("配置漂移查找 · 未命中当前演示数据"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, record)
}

// createDeploymentRollbackRequest 登记一条待审批回滚申请。
// 安全边界：本接口只会返回 requiresApproval=true、executed=false、state=pending 的记录，
// 不会执行回滚、不会切换 Artifact、不会回退配置或重启任务（路线图 12.3）。
// 响应头固定声明 X-LakeView-Execution: not-executed。
func (h *Handler) createDeploymentRollbackRequest(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	var input DeploymentRollbackRequestInput
	if err := decodeJSON(writer, request, &input); err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	rollbackRequest, err := h.state.CreateDeploymentRollbackRequest(id, input)
	if err != nil {
		switch {
		case errors.Is(err, ErrDeploymentUnknown):
			missing, missingErr := NewMissingRecord[DeploymentRollbackRequest](
				DataStateNotConnected,
				fmt.Sprintf("当前部署演示数据中不存在 id 为 %q 的部署，无法登记回滚申请", id),
				demoDeploymentEvidence("回滚申请登记 · 未命中当前演示数据"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		case errors.Is(err, ErrDeploymentRequestInvalid):
			writeError(writer, http.StatusBadRequest, err.Error())
			return
		default:
			writeError(writer, http.StatusInternalServerError, err.Error())
			return
		}
	}
	record := NewRecord(&rollbackRequest, rollbackRequest.Evidence)
	writer.Header().Set("X-LakeView-Execution", "not-executed")
	writeJSON(writer, http.StatusCreated, record)
}

// slos 返回 SLI 集合 Collection[SLI]（含错误预算）。
// SLI 的公式、数据来源、统计窗口与排除条件缺一不可：缺失的 SLI 自身状态是
// not-collected，但集合仍是 collected（演示定义确实采集到了，缺的是 SLI 要素）。
func (h *Handler) slos(writer http.ResponseWriter, request *http.Request) {
	writeJSON(writer, http.StatusOK, h.state.SLIs())
}

// alerts 返回告警规则集合 Collection[AlertRule]（含通知送达与抑制状态）。
// 未配置渠道固定展示为 not-configured，绝不显示成已送达。
func (h *Handler) alerts(writer http.ResponseWriter, request *http.Request) {
	writeJSON(writer, http.StatusOK, h.state.AlertRules())
}

// incidents 返回事故列表 Collection[IncidentSummary]。
// status / severity / limit 非法返回 400；过滤后为空是 empty，不是 not-collected。
func (h *Handler) incidents(writer http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	parsed, err := ParseIncidentListQuery(query.Get("status"), query.Get("severity"), query.Get("limit"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, h.state.Incidents(parsed))
}

// incidentDetail 返回单起事故的完整明细 Record[IncidentDetail]：
// 时间线、影响面、关联证据（区分已关联证据与仅同时段）、Runbook、根因、
// 行动项、复发次数与 MTTR。未知事故 404 + not-connected。
func (h *Handler) incidentDetail(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	record, err := h.state.IncidentDetailByID(id)
	if err != nil {
		if errors.Is(err, ErrIncidentUnknown) {
			missing, missingErr := NewMissingRecord[IncidentDetail](
				DataStateNotConnected,
				fmt.Sprintf("当前事故演示数据中不存在 id 为 %q 的事故，无法提供时间线、影响面与关联证据", id),
				demoIncidentEvidence("事故详情查找 · 未命中当前演示数据"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, record)
}

// acknowledgeIncident 在本地控制面登记一次 Ack。
// 安全边界：这是本步骤唯一允许产生状态变化的事故操作。响应固定带 localOnly=true
// 与「本地控制面登记，未同步到外部告警系统」，响应头固定 X-LakeView-Execution:
// local-registration；不发送通知、不回写外部告警系统，也不实现修复 / 回滚 / 重放。
func (h *Handler) acknowledgeIncident(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	var input IncidentAckInput
	if err := decodeJSON(writer, request, &input); err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	summary, err := h.state.AcknowledgeIncident(id, input)
	if err != nil {
		switch {
		case errors.Is(err, ErrIncidentUnknown):
			missing, missingErr := NewMissingRecord[IncidentSummary](
				DataStateNotConnected,
				fmt.Sprintf("当前事故演示数据中不存在 id 为 %q 的事故，无法登记 Ack", id),
				demoIncidentEvidence("事故 Ack 登记 · 未命中当前演示数据"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		case errors.Is(err, ErrIncidentAckInvalid),
			errors.Is(err, ErrIncidentAlreadyResolved),
			errors.Is(err, ErrIncidentAlreadyAcknowledged):
			writeError(writer, http.StatusBadRequest, err.Error())
			return
		default:
			writeError(writer, http.StatusInternalServerError, err.Error())
			return
		}
	}
	record := NewRecord(&summary, summary.Evidence)
	writer.Header().Set("X-LakeView-Execution", IncidentAckExecutionHeader)
	writeJSON(writer, http.StatusOK, record)
}

// recoveryOverview 返回恢复与容灾概览 Record[RecoveryOverview]。
// 聚合备份、复制、RPO / RTO、不可变备份、Failover / Failback 与存储责任边界，
// 每块独立 collected + 证据；它是按需明细，不进入 2 秒一次的 SSE 快照。
func (h *Handler) recoveryOverview(writer http.ResponseWriter, request *http.Request) {
	writeJSON(writer, http.StatusOK, h.state.RecoveryOverview())
}

// recoveryDrills 返回恢复演练列表 Collection[RecoveryDrill]。
// limit 必须是 1..50，非法返回 400 与可读原因；恢复域未初始化时返回 200 + not-connected。
func (h *Handler) recoveryDrills(writer http.ResponseWriter, request *http.Request) {
	limit, err := ParseRecoveryDrillLimit(request.URL.Query().Get("limit"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	collection, err := h.state.RecoveryDrills(limit)
	if err != nil {
		if errors.Is(err, ErrRecoveryQueryInvalid) {
			writeError(writer, http.StatusBadRequest, err.Error())
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, collection)
}

// createRecoveryDrillRequest 登记一条待审批的恢复演练申请。
// 安全边界：本接口只会返回 requiresApproval=true、executed=false、state=pending 的记录，
// 不会执行恢复、Failover、Failback 或数据回滚，也不会把申请标记为已执行（路线图 12.3）。
// 响应头固定声明 X-LakeView-Execution: not-executed。
func (h *Handler) createRecoveryDrillRequest(writer http.ResponseWriter, request *http.Request) {
	var input RecoveryDrillRequestInput
	if err := decodeJSON(writer, request, &input); err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	drillRequest, err := h.state.CreateRecoveryDrillRequest(input)
	if err != nil {
		if errors.Is(err, ErrRecoveryRequestInvalid) {
			writeError(writer, http.StatusBadRequest, err.Error())
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	record := NewRecord(&drillRequest, drillRequest.Evidence)
	writer.Header().Set("X-LakeView-Execution", RecoveryExecutionHeader)
	writeJSON(writer, http.StatusCreated, record)
}

// assetUsage 返回资产使用与共享单对象 Record[AssetUsage]。
// 未知资产返回 404 + not-connected；使用域未初始化时返回 200 + not-connected。
func (h *Handler) assetUsage(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	record, err := h.state.AssetUsage(id)
	if err != nil {
		if errors.Is(err, ErrUsageAssetUnknown) {
			missing, missingErr := NewMissingRecord[AssetUsage](
				DataStateNotConnected,
				fmt.Sprintf("当前目录中不存在 id 为 %q 的资产，无法提供使用与共享明细", id),
				demoUsageEvidence("使用与共享 · 未命中当前演示目录"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, record)
}

// assetSharing 返回资产共享对象 Collection[SharingObject]。
// 未知资产返回 404 + not-connected；没有共享对象时是 empty，不是未采集。
func (h *Handler) assetSharing(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	collection, err := h.state.AssetSharing(id)
	if err != nil {
		if errors.Is(err, ErrUsageAssetUnknown) {
			missing, missingErr := NewMissingCollection[SharingObject](
				DataStateNotConnected,
				fmt.Sprintf("当前目录中不存在 id 为 %q 的资产，无法提供共享对象", id),
				demoUsageEvidence("共享对象 · 未命中当前演示目录"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, collection)
}

// usageRisks 返回跨资产风险资产 Collection[RiskAsset]。
// unusedDays 必须是 1–365 的整数，非法返回 400；没有命中任何规则时是 empty。
func (h *Handler) usageRisks(writer http.ResponseWriter, request *http.Request) {
	threshold, err := ParseUsageRiskThreshold(request.URL.Query().Get("unusedDays"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	collection, err := h.state.UsageRisks(threshold)
	if err != nil {
		if errors.Is(err, ErrUsageQueryInvalid) {
			writeError(writer, http.StatusBadRequest, err.Error())
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, collection)
}

// createDeprecationRequest 登记一条待审批的弃用申请。
// 安全边界：本接口只会返回 requiresApproval=true、executed=false、state=pending 的记录，
// 不会发送任何真实通知、不会改变共享或弃用状态、不会回收权限或停止写入（路线图 10.5 / 12.3）。
// 响应头固定声明 X-LakeView-Execution: not-executed。
func (h *Handler) createDeprecationRequest(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	var input DeprecationRequestInput
	if err := decodeJSON(writer, request, &input); err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	deprecationRequest, err := h.state.CreateDeprecationRequest(id, input)
	if err != nil {
		if errors.Is(err, ErrUsageAssetUnknown) {
			missing, missingErr := NewMissingRecord[DeprecationRequest](
				DataStateNotConnected,
				fmt.Sprintf("当前目录中不存在 id 为 %q 的资产，无法登记弃用申请", id),
				demoUsageEvidence("弃用申请 · 未命中当前演示目录"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		}
		if errors.Is(err, ErrUsageRequestInvalid) {
			writeError(writer, http.StatusBadRequest, err.Error())
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	record := NewRecord(&deprecationRequest, deprecationRequest.Evidence)
	writer.Header().Set("X-LakeView-Execution", UsageExecutionHeader)
	writeJSON(writer, http.StatusCreated, record)
}

// semanticMetrics 返回全量指标注册表 Collection[MetricDefinitionSummary]。
// 语义演示域未初始化时返回 200 + not-connected。
func (h *Handler) semanticMetrics(writer http.ResponseWriter, request *http.Request) {
	collection, err := h.state.SemanticMetrics()
	if err != nil {
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, collection)
}

// semanticMetricDetail 返回单个指标定义 Record[MetricDefinitionDetail]。
// 未知指标返回 404 + not-connected，明确说明该指标不在当前语义演示域。
func (h *Handler) semanticMetricDetail(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	record, err := h.state.SemanticMetric(id)
	if err != nil {
		if errors.Is(err, ErrSemanticsMetricUnknown) {
			missing, missingErr := NewMissingRecord[MetricDefinitionDetail](
				DataStateNotConnected,
				fmt.Sprintf("语义层中不存在 id 为 %q 的指标，无法提供指标定义", id),
				demoSemanticsEvidence("指标定义 · 未命中当前语义演示域"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, record)
}

// assetSemantics 返回资产在语义层中的角色、实体、指标与关系 Record[AssetSemantics]。
// 未知资产返回 404 + not-connected；已知资产但未纳入语义模型时返回 200 + not-collected。
func (h *Handler) assetSemantics(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	record, err := h.state.AssetSemantics(id)
	if err != nil {
		if errors.Is(err, ErrSemanticsAssetUnknown) {
			missing, missingErr := NewMissingRecord[AssetSemantics](
				DataStateNotConnected,
				fmt.Sprintf("当前目录中不存在 id 为 %q 的资产，无法提供语义定义", id),
				demoSemanticsEvidence("资产语义 · 未命中当前演示目录"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, record)
}

// aiAssets 返回 AI 资产注册表 Collection[AIAssetSummary]。
// kind / status 为空表示不过滤，非法值返回 400 与可读原因；演示域未初始化时
// 返回 200 + not-connected。列表只给类型、版本、Owner、状态、调用量、敏感暴露等级、
// 策略覆盖、成本估算与 traceState，明细走独立 GET。
func (h *Handler) aiAssets(writer http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	filter, err := ParseAIAssetFilter(query.Get("kind"), query.Get("status"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	collection, err := h.state.AIAssets(filter)
	if err != nil {
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, collection)
}

// aiAssetDetail 返回单个 AI 资产的治理明细 Record[AIAssetDetail]：
// 数据依赖与字段、特征 / 向量索引来源、语义视图、工具、调用与成本、敏感暴露、
// 配置变更、执行 Trace（字段匹配，非分布式）与端到端血缘。
// 未知 AI 资产返回 404 + not-connected。
func (h *Handler) aiAssetDetail(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	record, err := h.state.AIAssetDetail(id)
	if err != nil {
		if errors.Is(err, ErrAIAssetUnknown) {
			missing, missingErr := NewMissingRecord[AIAssetDetail](
				DataStateNotConnected,
				fmt.Sprintf("当前 AI 资产演示数据中不存在 id 为 %q 的资产，无法提供治理明细", id),
				demoAIEvidence("AI 资产明细 · 未命中当前 AI 资产演示域"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, record)
}

// assetAIContext 返回资产被 AI 消费的治理上下文 Record[AssetAIContext]。
// 未知湖仓资产返回 404 + not-connected；已知资产但没有 AI 消费者时返回
// 200 + not-collected（已采集的空结果，不是空对象，也不是未接入）。
func (h *Handler) assetAIContext(writer http.ResponseWriter, request *http.Request) {
	id := strings.TrimSpace(request.PathValue("id"))
	record, err := h.state.AssetAIContext(id)
	if err != nil {
		if errors.Is(err, ErrAIAssetCatalogUnknown) {
			missing, missingErr := NewMissingRecord[AssetAIContext](
				DataStateNotConnected,
				fmt.Sprintf("当前目录中不存在 id 为 %q 的资产，无法提供 AI 治理上下文", id),
				demoAIEvidence("资产 AI 上下文 · 未命中当前演示目录"),
			)
			if missingErr != nil {
				writeError(writer, http.StatusInternalServerError, missingErr.Error())
				return
			}
			writeJSON(writer, http.StatusNotFound, missing)
			return
		}
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, record)
}

// governanceSnapshot 返回九组治理指标 Record[GovernanceSnapshot]。
// environment / domain / owner 必须是 /governance/filters 真实聚合出的取值，
// 否则返回 400；window 只接受 24h / 7d / 30d。
func (h *Handler) governanceSnapshot(writer http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	parsed, err := ParseGovernanceQuery(
		query.Get("environment"),
		query.Get("domain"),
		query.Get("owner"),
		query.Get("window"),
	)
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.state.ValidateGovernanceQuery(parsed); err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, h.state.GovernanceSnapshot(parsed))
}

// governanceFilters 返回由各域真实聚合出的筛选项 Record[GovernanceFilterOptions]。
// 它不进入 2 秒 SSE 快照，也不存在「默认选项」：没有对象的维度不会出现在列表里。
func (h *Handler) governanceFilters(writer http.ResponseWriter, request *http.Request) {
	writeJSON(writer, http.StatusOK, h.state.GovernanceFilterOptions())
}

func decodeJSON(writer http.ResponseWriter, request *http.Request, target any) error {
	defer request.Body.Close()
	decoder := json.NewDecoder(http.MaxBytesReader(writer, request.Body, 64<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return errors.New("请求 JSON 无效: " + err.Error())
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("请求只能包含一个 JSON 对象")
	}
	return nil
}

func cors(next http.Handler) http.Handler {
	origin := env("CORS_ORIGIN", "http://localhost:5173")
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Access-Control-Allow-Origin", origin)
		writer.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		writer.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		writer.Header().Set("Vary", "Origin")
		if request.Method == http.MethodOptions {
			writer.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(writer, request)
	})
}

func writeJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.WriteHeader(status)
	if err := json.NewEncoder(writer).Encode(value); err != nil {
		log.Printf("write response: %v", err)
	}
}

func writeError(writer http.ResponseWriter, status int, message string) {
	writeJSON(writer, status, map[string]string{"error": message})
}

func spaHandler(dist string) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if strings.HasPrefix(request.URL.Path, "/api/") {
			writeError(writer, http.StatusNotFound, "API endpoint not found")
			return
		}
		index := filepath.Join(dist, "index.html")
		if _, err := os.Stat(index); err != nil {
			writer.Header().Set("Content-Type", "text/plain; charset=utf-8")
			writer.WriteHeader(http.StatusServiceUnavailable)
			_, _ = writer.Write([]byte("LakeView UI 尚未构建。请运行 cd web && npm run build，或使用 Vite 开发服务器。"))
			return
		}
		cleanPath := filepath.Clean(strings.TrimPrefix(request.URL.Path, "/"))
		if cleanPath == ".." || strings.HasPrefix(cleanPath, ".."+string(filepath.Separator)) {
			writeError(writer, http.StatusBadRequest, "invalid resource path")
			return
		}
		candidate := filepath.Join(dist, cleanPath)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			if strings.HasPrefix(cleanPath, "assets"+string(filepath.Separator)) {
				writer.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			http.ServeFile(writer, request, candidate)
			return
		}
		http.ServeFile(writer, request, index)
	})
}
