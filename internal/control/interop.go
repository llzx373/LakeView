package control

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// 本文件实现路线图 5.2.6「开放表格式互操作与责任边界」的控制面领域模型。
//
// 约定：
//   - Catalog 所有权、存储边界、引擎读写矩阵、表类型责任、Catalog 同步、
//     跨引擎写冲突、成本口径 / Egress 风险与责任矩阵都通过独立 GET
//     （GET /api/v1/federation/connections/{id}/interop）返回 Record[InteropBoundary]，
//     绝不进入 2 秒一次的 SSE 快照；
//   - 每个区块独立 collected + 证据：未采集必须写清原因，不能用零值对象冒充「没有风险」；
//   - 责任矩阵中的「未界定」必须保持为未界定，任何缺省、未知枚举或缺失项都不能默认归给平台；
//   - 同步状态必须区分「未配置」「同步失败」「未采集」与「同步正常」：未配置是已确认的事实，
//     失败表示有错误记录，未采集表示没有结果，三者不能互相替代；
//   - 「只读意图」不等于远端已强制只读：access 沿用 FederationConnection.access 语义，
//     readOnlyIntentVerified 在演示数据中恒为 false；
//   - 成本区块只披露调用量口径与费用归属，成本域（预算、归集与单位经济性）由步骤 14 承担，
//     所有估算值 isEstimate=true，且明确标注不是账单。

// ---------------------------------------------------------------------------
// 枚举
// ---------------------------------------------------------------------------

// CatalogType 是 Catalog 类型枚举。
type CatalogType string

const (
	CatalogTypeIcebergREST   CatalogType = "iceberg-rest"
	CatalogTypeHiveMetastore CatalogType = "hive-metastore"
	CatalogTypeAWSGlue       CatalogType = "aws-glue"
	CatalogTypeSelfHosted    CatalogType = "self-hosted"
)

// CatalogTypes 列出全部受支持的 Catalog 类型。
func CatalogTypes() []CatalogType {
	return []CatalogType{CatalogTypeIcebergREST, CatalogTypeHiveMetastore, CatalogTypeAWSGlue, CatalogTypeSelfHosted}
}

// Valid 判断 Catalog 类型是否属于受支持枚举。
func (t CatalogType) Valid() bool {
	for _, candidate := range CatalogTypes() {
		if candidate == t {
			return true
		}
	}
	return false
}

// MetadataPointerManager 说明当前 metadata pointer 由谁管理。
// not-collected 表示尚未采集，不能被当作「本地目录管理」的默认值。
type MetadataPointerManager string

const (
	MetadataPointerLocalCatalog      MetadataPointerManager = "local-catalog"
	MetadataPointerRemoteRESTCatalog MetadataPointerManager = "remote-rest-catalog"
	MetadataPointerTableOwner        MetadataPointerManager = "table-owner"
	MetadataPointerNotCollected      MetadataPointerManager = "not-collected"
)

// MetadataPointerManagers 列出全部合法取值。
func MetadataPointerManagers() []MetadataPointerManager {
	return []MetadataPointerManager{
		MetadataPointerLocalCatalog,
		MetadataPointerRemoteRESTCatalog,
		MetadataPointerTableOwner,
		MetadataPointerNotCollected,
	}
}

// Valid 判断 metadata pointer 管理者是否属于受支持枚举。
func (m MetadataPointerManager) Valid() bool {
	for _, candidate := range MetadataPointerManagers() {
		if candidate == m {
			return true
		}
	}
	return false
}

// StorageSystem 是数据与元数据文件所在的存储系统。
type StorageSystem string

const (
	StorageSystemRustFS              StorageSystem = "rustfs"
	StorageSystemS3                  StorageSystem = "s3"
	StorageSystemExternalObjectStore StorageSystem = "external-object-storage"
)

// StorageSystems 列出全部受支持的存储系统。
func StorageSystems() []StorageSystem {
	return []StorageSystem{StorageSystemRustFS, StorageSystemS3, StorageSystemExternalObjectStore}
}

// Valid 判断存储系统是否属于受支持枚举。
func (s StorageSystem) Valid() bool {
	for _, candidate := range StorageSystems() {
		if candidate == s {
			return true
		}
	}
	return false
}

// EngineAccessPath 是引擎访问开放表格式的路径。
type EngineAccessPath string

const (
	AccessPathNative          EngineAccessPath = "native"
	AccessPathRESTCatalog     EngineAccessPath = "rest-catalog"
	AccessPathExternalCatalog EngineAccessPath = "external-catalog"
	AccessPathFDW             EngineAccessPath = "fdw"
)

// EngineAccessPaths 列出全部受支持的访问路径。
func EngineAccessPaths() []EngineAccessPath {
	return []EngineAccessPath{AccessPathNative, AccessPathRESTCatalog, AccessPathExternalCatalog, AccessPathFDW}
}

// Valid 判断访问路径是否属于受支持枚举。
func (p EngineAccessPath) Valid() bool {
	for _, candidate := range EngineAccessPaths() {
		if candidate == p {
			return true
		}
	}
	return false
}

// CredentialMode 说明引擎访问是否经过凭证下发。
// vended-credentials 表示由 Catalog 换取短时凭证；static-key-reference 表示引用静态密钥；
// none 表示不持有对象存储凭证；not-collected 表示尚未采集。
type CredentialMode string

const (
	CredentialVended       CredentialMode = "vended-credentials"
	CredentialStaticKeyRef CredentialMode = "static-key-reference"
	CredentialNone         CredentialMode = "none"
	CredentialNotCollected CredentialMode = "not-collected"
)

// CredentialModes 列出全部受支持的凭证模式。
func CredentialModes() []CredentialMode {
	return []CredentialMode{CredentialVended, CredentialStaticKeyRef, CredentialNone, CredentialNotCollected}
}

// Valid 判断凭证模式是否属于受支持枚举。
func (m CredentialMode) Valid() bool {
	for _, candidate := range CredentialModes() {
		if candidate == m {
			return true
		}
	}
	return false
}

// CatalogSyncMode 是 Catalog 元数据同步方式。
type CatalogSyncMode string

const (
	SyncModePolling           CatalogSyncMode = "polling"
	SyncModeRESTCatalogEvents CatalogSyncMode = "rest-catalog-events"
	SyncModeNone              CatalogSyncMode = "none"
)

// CatalogSyncModes 列出全部受支持的同步方式。
func CatalogSyncModes() []CatalogSyncMode {
	return []CatalogSyncMode{SyncModePolling, SyncModeRESTCatalogEvents, SyncModeNone}
}

// Valid 判断同步方式是否属于受支持枚举。
func (m CatalogSyncMode) Valid() bool {
	for _, candidate := range CatalogSyncModes() {
		if candidate == m {
			return true
		}
	}
	return false
}

// CatalogSyncState 是 Catalog 同步状态。
// 三态必须严格区分：not-configured（已确认没有配置同步）、failed（已配置但失败）、
// not-collected（没有采集到同步结果）。synchronized 表示最近一次同步成功。
type CatalogSyncState string

const (
	SyncStateSynchronized  CatalogSyncState = "synchronized"
	SyncStateNotConfigured CatalogSyncState = "not-configured"
	SyncStateFailed        CatalogSyncState = "failed"
	SyncStateNotCollected  CatalogSyncState = "not-collected"
)

// CatalogSyncStates 按「正常 → 未配置 → 失败 → 未采集」的顺序列出全部状态。
func CatalogSyncStates() []CatalogSyncState {
	return []CatalogSyncState{SyncStateSynchronized, SyncStateNotConfigured, SyncStateFailed, SyncStateNotCollected}
}

// Valid 判断同步状态是否属于受支持枚举。
func (s CatalogSyncState) Valid() bool {
	for _, candidate := range CatalogSyncStates() {
		if candidate == s {
			return true
		}
	}
	return false
}

// Configured 表示该状态是否意味着确实配置了同步（成功或失败）。
func (s CatalogSyncState) Configured() bool {
	return s == SyncStateSynchronized || s == SyncStateFailed
}

// NeedsAttention 表示该状态是否要求人工复核（只有失败）。
func (s CatalogSyncState) NeedsAttention() bool {
	return s == SyncStateFailed
}

// EgressRiskLevel 是跨云 / 跨区域读取与公网 egress 的风险等级。
type EgressRiskLevel string

const (
	EgressRiskNone   EgressRiskLevel = "none"
	EgressRiskLow    EgressRiskLevel = "low"
	EgressRiskMedium EgressRiskLevel = "medium"
	EgressRiskHigh   EgressRiskLevel = "high"
)

// EgressRiskLevels 按「无 → 低 → 中 → 高」的顺序列出全部等级。
func EgressRiskLevels() []EgressRiskLevel {
	return []EgressRiskLevel{EgressRiskNone, EgressRiskLow, EgressRiskMedium, EgressRiskHigh}
}

// Valid 判断风险等级是否属于受支持枚举。
func (l EgressRiskLevel) Valid() bool {
	for _, candidate := range EgressRiskLevels() {
		if candidate == l {
			return true
		}
	}
	return false
}

// RequiresApprovalByDefault 说明该等级是否默认需要审批（中 / 高等级）。
func (l EgressRiskLevel) RequiresApprovalByDefault() bool {
	return l == EgressRiskMedium || l == EgressRiskHigh
}

// ResponsibilityOwner 是责任归属。
// undefined 是显式的「未界定」：任何缺省、未知或无法确认的归属都必须落到这里，
// 不能默认写成 local-platform。
type ResponsibilityOwner string

const (
	OwnerLocalPlatform   ResponsibilityOwner = "local-platform"
	OwnerRemoteCatalog   ResponsibilityOwner = "remote-catalog"
	OwnerStorageProvider ResponsibilityOwner = "storage-provider"
	OwnerDataOwner       ResponsibilityOwner = "data-owner"
	OwnerUndefined       ResponsibilityOwner = "undefined"
)

// ResponsibilityOwners 列出全部受支持的责任归属。
func ResponsibilityOwners() []ResponsibilityOwner {
	return []ResponsibilityOwner{OwnerLocalPlatform, OwnerRemoteCatalog, OwnerStorageProvider, OwnerDataOwner, OwnerUndefined}
}

// Valid 判断责任归属是否属于受支持枚举。
func (o ResponsibilityOwner) Valid() bool {
	for _, candidate := range ResponsibilityOwners() {
		if candidate == o {
			return true
		}
	}
	return false
}

// NormalizeResponsibilityOwner 把任意输入归一为受支持的责任归属：
// 空值、未知枚举与空白字符串一律判为 undefined，绝不回落到 local-platform。
func NormalizeResponsibilityOwner(value string) ResponsibilityOwner {
	owner := ResponsibilityOwner(strings.TrimSpace(value))
	if owner.Valid() {
		return owner
	}
	return OwnerUndefined
}

// ResponsibilityArea 是责任矩阵的维度（路线图 5.2.6 要求的逐项责任）。
type ResponsibilityArea string

const (
	ResponsibilityCatalogMetadata  ResponsibilityArea = "catalog-metadata"
	ResponsibilityDataFiles        ResponsibilityArea = "data-files"
	ResponsibilityPermissionPolicy ResponsibilityArea = "permission-policy"
	ResponsibilityBackup           ResponsibilityArea = "backup"
	ResponsibilityFailSafe         ResponsibilityArea = "fail-safe"
	ResponsibilityRecovery         ResponsibilityArea = "recovery"
	ResponsibilityMaintenance      ResponsibilityArea = "maintenance"
)

// ResponsibilityAreas 按路线图顺序列出全部责任维度。
func ResponsibilityAreas() []ResponsibilityArea {
	return []ResponsibilityArea{
		ResponsibilityCatalogMetadata,
		ResponsibilityDataFiles,
		ResponsibilityPermissionPolicy,
		ResponsibilityBackup,
		ResponsibilityFailSafe,
		ResponsibilityRecovery,
		ResponsibilityMaintenance,
	}
}

// Valid 判断责任维度是否属于受支持枚举。
func (a ResponsibilityArea) Valid() bool {
	for _, candidate := range ResponsibilityAreas() {
		if candidate == a {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// 区块包装：每块独立 collected + 证据
// ---------------------------------------------------------------------------

// InteropBlock 是互操作聚合中的单个区块。
// Collected=false 时 Value 必须为 nil，Reason 必须说明为什么没有采集，
// 不能用零值对象把「未采集」展示成「没有风险」。
type InteropBlock[T any] struct {
	Collected bool         `json:"collected"`
	Reason    string       `json:"reason,omitempty"`
	Value     *T           `json:"value"`
	Evidence  EvidenceMeta `json:"evidence"`
}

// Available 表示该区块是否真的带有可用数据。
func (b InteropBlock[T]) Available() bool {
	return b.Collected && b.Value != nil
}

func collectedInteropBlock[T any](value T, evidence EvidenceMeta) InteropBlock[T] {
	payload := value
	return InteropBlock[T]{Collected: true, Value: &payload, Evidence: evidence}
}

func missingInteropBlock[T any](reason string, evidence EvidenceMeta) InteropBlock[T] {
	return InteropBlock[T]{Collected: false, Reason: strings.TrimSpace(reason), Value: nil, Evidence: evidence}
}

func validateInteropBlock[T any](name string, block InteropBlock[T]) error {
	if !block.Evidence.Valid() {
		return fmt.Errorf("%s 的证据非法：%+v", name, block.Evidence)
	}
	if block.Collected {
		if block.Value == nil {
			return fmt.Errorf("%s 声明 collected=true 但 value 为空", name)
		}
		if strings.TrimSpace(block.Reason) != "" {
			return fmt.Errorf("%s 已采集时不应再带未采集原因", name)
		}
		return nil
	}
	if block.Value != nil {
		return fmt.Errorf("%s 未采集时 value 必须为空", name)
	}
	if strings.TrimSpace(block.Reason) == "" {
		return fmt.Errorf("%s 未采集时必须写明原因", name)
	}
	return nil
}

// ---------------------------------------------------------------------------
// 领域模型
// ---------------------------------------------------------------------------

// CatalogOwnership 描述 Catalog 类型、Owner、metadata pointer 管理者与管理范围。
type CatalogOwnership struct {
	CatalogType            CatalogType            `json:"catalogType"`
	CatalogOwner           string                 `json:"catalogOwner"`
	MetadataPointerManager MetadataPointerManager `json:"metadataPointerManager"`
	DatabaseCount          int                    `json:"databaseCount"`
	TableCount             int                    `json:"tableCount"`
	ScopeNote              string                 `json:"scopeNote"`
	Note                   string                 `json:"note"`
}

// Validate 校验 Catalog 所有权区块的自洽性。
func (c CatalogOwnership) Validate() error {
	if !c.CatalogType.Valid() {
		return fmt.Errorf("Catalog 类型非法：%q", c.CatalogType)
	}
	if strings.TrimSpace(c.CatalogOwner) == "" {
		return errors.New("Catalog Owner 不能为空")
	}
	if !c.MetadataPointerManager.Valid() {
		return fmt.Errorf("metadata pointer 管理者非法：%q", c.MetadataPointerManager)
	}
	if c.DatabaseCount < 0 || c.TableCount < 0 {
		return errors.New("数据库与表数量不能为负")
	}
	return nil
}

// StorageBoundary 描述数据文件、元数据文件位置与存储边界。
type StorageBoundary struct {
	DataLocationPrefix     string        `json:"dataLocationPrefix"`
	MetadataLocationPrefix string        `json:"metadataLocationPrefix"`
	StorageSystem          StorageSystem `json:"storageSystem"`
	StorageOwner           string        `json:"storageOwner"`
	CrossAccount           bool          `json:"crossAccount"`
	ManagedStorage         bool          `json:"managedStorage"`
	BoundaryNote           string        `json:"boundaryNote"`
	Note                   string        `json:"note"`
}

// Validate 校验存储边界区块：位置、Owner 与边界说明都不能为空。
func (s StorageBoundary) Validate() error {
	if strings.TrimSpace(s.DataLocationPrefix) == "" || strings.TrimSpace(s.MetadataLocationPrefix) == "" {
		return errors.New("数据与元数据文件位置前缀不能为空")
	}
	if !s.StorageSystem.Valid() {
		return fmt.Errorf("存储系统非法：%q", s.StorageSystem)
	}
	if strings.TrimSpace(s.StorageOwner) == "" {
		return errors.New("存储 Owner 不能为空")
	}
	if strings.TrimSpace(s.BoundaryNote) == "" {
		return errors.New("必须写明托管 / 外部存储边界说明")
	}
	return nil
}

// EngineAccess 是单个引擎的读写与凭证信息。
// 不可写（Writable=false）时必须写明写入约束，不能只给一个“不可写”的布尔值。
type EngineAccess struct {
	EngineID         string           `json:"engineId"`
	EngineName       string           `json:"engineName"`
	AccessPath       EngineAccessPath `json:"accessPath"`
	Readable         bool             `json:"readable"`
	Writable         bool             `json:"writable"`
	CredentialMode   CredentialMode   `json:"credentialMode"`
	WriteConstraints []string         `json:"writeConstraints"`
	Note             string           `json:"note"`
}

// Validate 校验单个引擎条目。
func (e EngineAccess) Validate() error {
	if strings.TrimSpace(e.EngineID) == "" || strings.TrimSpace(e.EngineName) == "" {
		return errors.New("引擎必须带 engineId 与 engineName")
	}
	if !e.AccessPath.Valid() {
		return fmt.Errorf("引擎 %s 的访问路径非法：%q", e.EngineID, e.AccessPath)
	}
	if !e.CredentialMode.Valid() {
		return fmt.Errorf("引擎 %s 的凭证模式非法：%q", e.EngineID, e.CredentialMode)
	}
	if !e.Writable && len(nonEmptyStrings(e.WriteConstraints)) == 0 {
		return fmt.Errorf("引擎 %s 不可写时必须写明写入约束", e.EngineID)
	}
	if !e.Readable && !e.Writable {
		return fmt.Errorf("引擎 %s 既不可读也不可写，必须补充说明", e.EngineID)
	}
	return nil
}

// EngineAccessMatrix 是引擎读写矩阵。
type EngineAccessMatrix struct {
	Engines []EngineAccess `json:"engines"`
	Note    string         `json:"note"`
}

// Validate 校验引擎矩阵：至少一个引擎，且每个引擎自身合法。
func (m EngineAccessMatrix) Validate() error {
	if len(m.Engines) == 0 {
		return errors.New("引擎读写矩阵至少需要一个引擎")
	}
	for _, engine := range m.Engines {
		if err := engine.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// TableTypeResponsibility 是某一种表类型在本连接中的数量与责任差异。
// LocalAssetIDs 只登记确实存在于本地资产目录中的对象；远端对象只披露数量。
type TableTypeResponsibility struct {
	TableType     AssetTableType      `json:"tableType"`
	Count         int                 `json:"count"`
	LocalAssetIDs []string            `json:"localAssetIds"`
	StorageOwner  ResponsibilityOwner `json:"storageOwner"`
	MetadataOwner ResponsibilityOwner `json:"metadataOwner"`
	DeleteOwner   ResponsibilityOwner `json:"deleteOwner"`
	Difference    string              `json:"difference"`
	Note          string              `json:"note"`
}

// Validate 校验单行表类型责任。
func (t TableTypeResponsibility) Validate() error {
	if !t.TableType.Valid() {
		return fmt.Errorf("表类型非法：%q", t.TableType)
	}
	if t.Count < 0 {
		return fmt.Errorf("表类型 %s 的数量不能为负", t.TableType)
	}
	if len(t.LocalAssetIDs) > t.Count {
		return fmt.Errorf("表类型 %s 登记的本地资产数量超过总数量", t.TableType)
	}
	for _, owner := range []ResponsibilityOwner{t.StorageOwner, t.MetadataOwner, t.DeleteOwner} {
		if !owner.Valid() {
			return fmt.Errorf("表类型 %s 的责任归属非法：%q", t.TableType, owner)
		}
	}
	if strings.TrimSpace(t.Difference) == "" {
		return fmt.Errorf("表类型 %s 必须写明责任差异", t.TableType)
	}
	return nil
}

// TableTypeSummary 是表类型责任表。
type TableTypeSummary struct {
	Tables []TableTypeResponsibility `json:"tables"`
	Note   string                    `json:"note"`
}

// Validate 校验表类型责任表：类型不能重复，每行自身合法。
func (t TableTypeSummary) Validate() error {
	if len(t.Tables) == 0 {
		return errors.New("表类型责任表至少需要一行")
	}
	seen := make(map[AssetTableType]bool, len(t.Tables))
	for _, row := range t.Tables {
		if err := row.Validate(); err != nil {
			return err
		}
		if seen[row.TableType] {
			return fmt.Errorf("表类型 %s 重复声明", row.TableType)
		}
		seen[row.TableType] = true
	}
	return nil
}

// Row 返回指定表类型的责任行；不存在时返回 false。
func (t TableTypeSummary) Row(tableType AssetTableType) (TableTypeResponsibility, bool) {
	for _, row := range t.Tables {
		if row.TableType == tableType {
			return row, true
		}
	}
	return TableTypeResponsibility{}, false
}

// CatalogSyncError 是一条同步错误记录。
type CatalogSyncError struct {
	Code       string     `json:"code"`
	Message    string     `json:"message"`
	OccurredAt *time.Time `json:"occurredAt"`
	Retryable  bool       `json:"retryable"`
}

// CatalogSync 是 Catalog 同步状态区块。
// synchronized / not-configured / failed / not-collected 四态互斥：
// 只有 failed 才能携带错误记录；not-configured 必须是 mode=none 且没有任何游标。
type CatalogSync struct {
	Mode            CatalogSyncMode    `json:"mode"`
	State           CatalogSyncState   `json:"state"`
	StateReason     string             `json:"stateReason"`
	IntervalSeconds *int               `json:"intervalSeconds"`
	LastRefreshAt   *time.Time         `json:"lastRefreshAt"`
	LagSeconds      *int               `json:"lagSeconds"`
	Cursor          string             `json:"cursor"`
	Errors          []CatalogSyncError `json:"errors"`
	Note            string             `json:"note"`
}

// Validate 校验同步状态四态语义，任何互斥字段混用都必须被拒绝。
func (c CatalogSync) Validate() error {
	if !c.Mode.Valid() {
		return fmt.Errorf("同步方式非法：%q", c.Mode)
	}
	if !c.State.Valid() {
		return fmt.Errorf("同步状态非法：%q", c.State)
	}
	if strings.TrimSpace(c.StateReason) == "" {
		return errors.New("同步状态必须写明原因")
	}
	if c.IntervalSeconds != nil && *c.IntervalSeconds <= 0 {
		return errors.New("同步间隔必须为正秒数")
	}
	if c.LagSeconds != nil && *c.LagSeconds < 0 {
		return errors.New("同步延迟不能为负")
	}
	for _, syncError := range c.Errors {
		if strings.TrimSpace(syncError.Code) == "" || strings.TrimSpace(syncError.Message) == "" {
			return errors.New("同步错误必须带 code 与可读说明")
		}
	}
	switch c.State {
	case SyncStateSynchronized:
		if c.Mode == SyncModeNone {
			return errors.New("同步正常时不能声明同步方式为 none")
		}
		if c.LastRefreshAt == nil || c.LagSeconds == nil {
			return errors.New("同步正常时必须给出最近刷新时间与同步延迟")
		}
		if strings.TrimSpace(c.Cursor) == "" {
			return errors.New("同步正常时必须给出同步游标")
		}
		if len(c.Errors) > 0 {
			return errors.New("同步正常时不能同时携带错误记录")
		}
	case SyncStateNotConfigured:
		if c.Mode != SyncModeNone {
			return errors.New("未配置同步时同步方式必须是 none")
		}
		if c.IntervalSeconds != nil || c.LastRefreshAt != nil || c.LagSeconds != nil {
			return errors.New("未配置同步时不能给出间隔、刷新时间或延迟")
		}
		if strings.TrimSpace(c.Cursor) != "" {
			return errors.New("未配置同步时不能给出同步游标")
		}
		if len(c.Errors) > 0 {
			return errors.New("未配置同步不是失败，不能携带错误记录")
		}
	case SyncStateFailed:
		if c.Mode == SyncModeNone {
			return errors.New("同步失败说明同步已配置，同步方式不能是 none")
		}
		if len(c.Errors) == 0 {
			return errors.New("同步失败时必须给出错误记录")
		}
	case SyncStateNotCollected:
		if c.LastRefreshAt != nil || c.LagSeconds != nil || c.IntervalSeconds != nil {
			return errors.New("未采集同步状态时不能给出间隔、刷新时间或延迟")
		}
		if strings.TrimSpace(c.Cursor) != "" {
			return errors.New("未采集同步状态时不能给出同步游标")
		}
		if len(c.Errors) > 0 {
			return errors.New("未采集同步状态时不能携带错误记录")
		}
	}
	return nil
}

// WriteConflictState 是跨引擎写冲突与提交失败区块。
// Advisory 只是建议：AdvisoryOnly 必须为 true，本面板不执行任何写入、回滚或重试。
type WriteConflictState struct {
	ConflictCount      int        `json:"conflictCount"`
	LastConflictAt     *time.Time `json:"lastConflictAt"`
	CommitFailureCount int        `json:"commitFailureCount"`
	FailureReasons     []string   `json:"failureReasons"`
	Engines            []string   `json:"engines"`
	Advisory           string     `json:"advisory"`
	AdvisoryOnly       bool       `json:"advisoryOnly"`
	Note               string     `json:"note"`
}

// Validate 校验写冲突区块：计数、时间与原因必须自洽，建议必须标记为仅建议。
func (w WriteConflictState) Validate() error {
	if w.ConflictCount < 0 || w.CommitFailureCount < 0 {
		return errors.New("写冲突与提交失败次数不能为负")
	}
	if w.ConflictCount > 0 && w.LastConflictAt == nil {
		return errors.New("存在跨引擎写冲突时必须给出最近冲突时间")
	}
	if w.ConflictCount == 0 && w.LastConflictAt != nil {
		return errors.New("没有跨引擎写冲突时不能给出最近冲突时间")
	}
	if w.CommitFailureCount > 0 {
		if len(nonEmptyStrings(w.FailureReasons)) == 0 {
			return errors.New("存在提交失败时必须写明失败原因")
		}
		if len(nonEmptyStrings(w.Engines)) == 0 {
			return errors.New("存在提交失败时必须写明涉及引擎")
		}
	}
	if w.CommitFailureCount == 0 && len(nonEmptyStrings(w.FailureReasons)) > 0 {
		return errors.New("没有提交失败时不能给出失败原因")
	}
	if strings.TrimSpace(w.Advisory) == "" {
		return errors.New("必须给出仅建议的处置建议")
	}
	if !w.AdvisoryOnly {
		return errors.New("写冲突建议必须标记 advisoryOnly=true：互操作面板不执行任何动作")
	}
	return nil
}

// CostBasis 是一条费用口径说明，只描述调用量、归属与估算方式，不构成账单。
type CostBasis struct {
	Basis       string `json:"basis"`
	CallsPerDay *int   `json:"callsPerDay"`
	CostOwner   string `json:"costOwner"`
	IsEstimate  bool   `json:"isEstimate"`
	Note        string `json:"note"`
}

// Validate 校验费用口径：口径与归属不能为空，且必须标记为估算。
func (c CostBasis) Validate() error {
	if strings.TrimSpace(c.Basis) == "" {
		return errors.New("费用口径说明不能为空")
	}
	if strings.TrimSpace(c.CostOwner) == "" {
		return errors.New("必须写明费用归属")
	}
	if c.CallsPerDay != nil && *c.CallsPerDay < 0 {
		return errors.New("估算调用量不能为负")
	}
	if !c.IsEstimate {
		return errors.New("互操作面板只披露估算口径，isEstimate 必须为 true")
	}
	return nil
}

// EgressRisk 是跨云 / 跨区域读取与公网 egress 风险。
// RequiresApproval=true 只在 medium / high 等级下成立；none 等级不能声明公网 egress。
type EgressRisk struct {
	Level            EgressRiskLevel `json:"level"`
	CrossCloud       bool            `json:"crossCloud"`
	CrossRegion      bool            `json:"crossRegion"`
	PublicInternet   bool            `json:"publicInternet"`
	RequiresApproval bool            `json:"requiresApproval"`
	Description      string          `json:"description"`
	Note             string          `json:"note"`
}

// Validate 校验 Egress 风险等级与审批要求的一致性。
func (e EgressRisk) Validate() error {
	if !e.Level.Valid() {
		return fmt.Errorf("Egress 风险等级非法：%q", e.Level)
	}
	if e.Level == EgressRiskNone && (e.CrossCloud || e.CrossRegion || e.PublicInternet) {
		return errors.New("声明无 egress 风险时不能同时声明跨云、跨区域或公网读取")
	}
	if e.RequiresApproval && !e.Level.RequiresApprovalByDefault() {
		return fmt.Errorf("等级 %q 与需要审批的声明不一致：只有中 / 高等级需要审批", e.Level)
	}
	if strings.TrimSpace(e.Description) == "" {
		return errors.New("必须写明 Egress 风险说明")
	}
	return nil
}

// CostAndEgressRisk 是自动刷新 / 外部查询费用归属与 Egress 风险区块。
// 成本域本身留给步骤 14，这里只做责任归属与风险披露。
type CostAndEgressRisk struct {
	RefreshCost CostBasis  `json:"refreshCost"`
	QueryCost   CostBasis  `json:"queryCost"`
	Egress      EgressRisk `json:"egress"`
	BillingNote string     `json:"billingNote"`
}

// Validate 校验成本与 Egress 区块。
func (c CostAndEgressRisk) Validate() error {
	if err := c.RefreshCost.Validate(); err != nil {
		return fmt.Errorf("自动刷新费用：%w", err)
	}
	if err := c.QueryCost.Validate(); err != nil {
		return fmt.Errorf("外部查询费用：%w", err)
	}
	if err := c.Egress.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(c.BillingNote) == "" {
		return errors.New("必须写明估算口径与非账单声明")
	}
	return nil
}

// ResponsibilityItem 是责任矩阵中的一行。
// Undefined 必须与 Owner=undefined 严格一致：未界定不能被默认覆盖成本地平台。
type ResponsibilityItem struct {
	Area      ResponsibilityArea  `json:"area"`
	Owner     ResponsibilityOwner `json:"owner"`
	OwnerNote string              `json:"ownerNote"`
	Detail    string              `json:"detail"`
	Undefined bool                `json:"undefined"`
}

// ResponsibilityMatrix 是逐项责任矩阵。
type ResponsibilityMatrix struct {
	Items          []ResponsibilityItem `json:"items"`
	DefinedCount   int                  `json:"definedCount"`
	UndefinedCount int                  `json:"undefinedCount"`
	Note           string               `json:"note"`
}

// BuildResponsibilityMatrix 由输入行构造责任矩阵：
//   - 未知或缺失的责任归属统一落到 undefined，并标记 Undefined=true；
//   - 缺少的责任维度补成显式的「未界定」行，而不是省略该行或默认归给平台；
//   - 行按路线图顺序排列，并重新计算已界定 / 未界定数量。
func BuildResponsibilityMatrix(items []ResponsibilityItem, note string) ResponsibilityMatrix {
	byArea := make(map[ResponsibilityArea]ResponsibilityItem, len(items))
	for _, item := range items {
		if !item.Area.Valid() {
			continue
		}
		normalized := item
		normalized.Owner = NormalizeResponsibilityOwner(string(item.Owner))
		normalized.Undefined = normalized.Owner == OwnerUndefined
		if normalized.Undefined {
			if strings.TrimSpace(normalized.OwnerNote) == "" {
				normalized.OwnerNote = "未界定"
			}
			if strings.TrimSpace(normalized.Detail) == "" {
				normalized.Detail = "该责任项尚未界定：没有采集到责任归属，不能默认归给本地平台。"
			}
		}
		byArea[item.Area] = normalized
	}
	rows := make([]ResponsibilityItem, 0, len(ResponsibilityAreas()))
	matrix := ResponsibilityMatrix{Note: note}
	for _, area := range ResponsibilityAreas() {
		row, ok := byArea[area]
		if !ok {
			row = ResponsibilityItem{
				Area:      area,
				Owner:     OwnerUndefined,
				OwnerNote: "未界定",
				Detail:    "该责任项尚未界定：没有采集到责任归属，不能默认归给本地平台。",
				Undefined: true,
			}
		}
		if row.Undefined {
			matrix.UndefinedCount++
		} else {
			matrix.DefinedCount++
		}
		rows = append(rows, row)
	}
	matrix.Items = rows
	return matrix
}

// Validate 校验责任矩阵：七个维度齐全且不重复，未界定标记与归属一致，计数与内容一致。
func (m ResponsibilityMatrix) Validate() error {
	if len(m.Items) != len(ResponsibilityAreas()) {
		return fmt.Errorf("责任矩阵必须覆盖 %d 个维度，当前 %d 行", len(ResponsibilityAreas()), len(m.Items))
	}
	seen := make(map[ResponsibilityArea]bool, len(m.Items))
	defined, undefined := 0, 0
	for _, item := range m.Items {
		if !item.Area.Valid() {
			return fmt.Errorf("责任维度非法：%q", item.Area)
		}
		if seen[item.Area] {
			return fmt.Errorf("责任维度 %s 重复声明", item.Area)
		}
		seen[item.Area] = true
		if !item.Owner.Valid() {
			return fmt.Errorf("责任维度 %s 的归属非法：%q", item.Area, item.Owner)
		}
		wantUndefined := item.Owner == OwnerUndefined
		if item.Undefined != wantUndefined {
			return fmt.Errorf("责任维度 %s 的 undefined 标记与归属不一致", item.Area)
		}
		if strings.TrimSpace(item.Detail) == "" {
			return fmt.Errorf("责任维度 %s 必须写明责任说明", item.Area)
		}
		if wantUndefined {
			undefined++
			if strings.TrimSpace(item.OwnerNote) == "" {
				return fmt.Errorf("责任维度 %s 未界定时必须写明 ownerNote", item.Area)
			}
		} else {
			defined++
		}
	}
	for _, area := range ResponsibilityAreas() {
		if !seen[area] {
			return fmt.Errorf("责任矩阵缺少维度 %s", area)
		}
	}
	if m.DefinedCount != defined || m.UndefinedCount != undefined {
		return fmt.Errorf("责任矩阵计数与内容不一致：defined=%d/%d undefined=%d/%d", m.DefinedCount, defined, m.UndefinedCount, undefined)
	}
	return nil
}

// OwnerFor 返回指定责任维度的行；不存在时返回 false。
func (m ResponsibilityMatrix) OwnerFor(area ResponsibilityArea) (ResponsibilityItem, bool) {
	for _, item := range m.Items {
		if item.Area == area {
			return item, true
		}
	}
	return ResponsibilityItem{}, false
}

// InteropBoundary 是 GET /api/v1/federation/connections/{id}/interop 的单对象载荷。
// 每个区块独立 collected + 证据；Access 沿用 FederationConnection.access，
// ReadOnlyIntentVerified 明确区分「只读意图」与「远端已强制只读」。
type InteropBoundary struct {
	ConnectionID           string                             `json:"connectionId"`
	ConnectionName         string                             `json:"connectionName"`
	ConnectionKind         string                             `json:"connectionKind"`
	Access                 string                             `json:"access"`
	ReadOnlyIntentVerified bool                               `json:"readOnlyIntentVerified"`
	AccessNote             string                             `json:"accessNote"`
	CatalogOwnership       InteropBlock[CatalogOwnership]     `json:"catalogOwnership"`
	StorageBoundary        InteropBlock[StorageBoundary]      `json:"storageBoundary"`
	EngineAccess           InteropBlock[EngineAccessMatrix]   `json:"engineAccess"`
	TableTypes             InteropBlock[TableTypeSummary]     `json:"tableTypes"`
	CatalogSync            InteropBlock[CatalogSync]          `json:"catalogSync"`
	WriteConflicts         InteropBlock[WriteConflictState]   `json:"writeConflicts"`
	CostEgress             InteropBlock[CostAndEgressRisk]    `json:"costEgress"`
	ResponsibilityMatrix   InteropBlock[ResponsibilityMatrix] `json:"responsibilityMatrix"`
	Note                   string                             `json:"note"`
	Evidence               EvidenceMeta                       `json:"evidence"`
}

// Validate 校验整个互操作载荷：区块包装、嵌套内容与顶置元数据。
func (b InteropBoundary) Validate() error {
	if strings.TrimSpace(b.ConnectionID) == "" || strings.TrimSpace(b.ConnectionName) == "" {
		return errors.New("互操作载荷必须带 connectionId 与 connectionName")
	}
	if !oneOf(b.ConnectionKind, "catalog", "fdw") {
		return fmt.Errorf("连接类型非法：%q", b.ConnectionKind)
	}
	if !oneOf(b.Access, "read-only", "read-write", "unverified") {
		return fmt.Errorf("访问模式必须沿用 FederationConnection.access 语义，得到 %q", b.Access)
	}
	if b.ReadOnlyIntentVerified && b.Access != "read-only" {
		return errors.New("只有只读连接才能声明远端已验证只读：意图与验证不能互相冒充")
	}
	if !b.Evidence.Valid() {
		return fmt.Errorf("互操作载荷的证据非法：%+v", b.Evidence)
	}
	for _, err := range []error{
		validateInteropBlock("catalogOwnership", b.CatalogOwnership),
		validateInteropBlock("storageBoundary", b.StorageBoundary),
		validateInteropBlock("engineAccess", b.EngineAccess),
		validateInteropBlock("tableTypes", b.TableTypes),
		validateInteropBlock("catalogSync", b.CatalogSync),
		validateInteropBlock("writeConflicts", b.WriteConflicts),
		validateInteropBlock("costEgress", b.CostEgress),
		validateInteropBlock("responsibilityMatrix", b.ResponsibilityMatrix),
	} {
		if err != nil {
			return err
		}
	}
	if b.CatalogOwnership.Value != nil {
		if err := b.CatalogOwnership.Value.Validate(); err != nil {
			return err
		}
	}
	if b.StorageBoundary.Value != nil {
		if err := b.StorageBoundary.Value.Validate(); err != nil {
			return err
		}
	}
	if b.EngineAccess.Value != nil {
		if err := b.EngineAccess.Value.Validate(); err != nil {
			return err
		}
	}
	if b.TableTypes.Value != nil {
		if err := b.TableTypes.Value.Validate(); err != nil {
			return err
		}
	}
	if b.CatalogSync.Value != nil {
		if err := b.CatalogSync.Value.Validate(); err != nil {
			return err
		}
	}
	if b.WriteConflicts.Value != nil {
		if err := b.WriteConflicts.Value.Validate(); err != nil {
			return err
		}
	}
	if b.CostEgress.Value != nil {
		if err := b.CostEgress.Value.Validate(); err != nil {
			return err
		}
	}
	if b.ResponsibilityMatrix.Value != nil {
		if err := b.ResponsibilityMatrix.Value.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// State 查询
// ---------------------------------------------------------------------------

// InteropResult 是互操作查询结果：State 说明是已采集还是未采集，Reason 说明原因。
type InteropResult struct {
	State    DataState
	Boundary InteropBoundary
	Reason   string
}

// ErrInteropConnectionUnknown 表示连接不在当前联邦演示目录中（handler 映射为 404 + not-connected）。
var ErrInteropConnectionUnknown = errors.New("连接不在当前联邦演示目录中")

// ConnectionInterop 按连接 ID 返回互操作与责任边界载荷。
//   - 未知连接返回 ErrInteropConnectionUnknown，由 handler 映射为 404 + not-connected；
//   - 连接存在但未编排互操作演示数据时返回 not-collected，不能冒充已采集。
func (s *State) ConnectionInterop(connectionID string) (InteropResult, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id := strings.TrimSpace(connectionID)
	known := false
	for _, connection := range s.snapshot.Federation.Connections {
		if connection.ID == id {
			known = true
			break
		}
	}
	if !known {
		return InteropResult{}, fmt.Errorf("%w：%q", ErrInteropConnectionUnknown, id)
	}
	boundary, ok := s.interop[id]
	if !ok {
		return InteropResult{State: DataStateNotCollected, Reason: "该连接的互操作与责任边界演示数据尚未编排"}, nil
	}
	return InteropResult{State: DataStateCollected, Boundary: cloneInteropBoundary(*boundary)}, nil
}

// cloneInteropBoundary 深拷贝互操作载荷，避免调用方修改共享演示状态。
func cloneInteropBoundary(in InteropBoundary) InteropBoundary {
	out := in
	if in.CatalogOwnership.Value != nil {
		value := *in.CatalogOwnership.Value
		out.CatalogOwnership.Value = &value
	}
	if in.StorageBoundary.Value != nil {
		value := *in.StorageBoundary.Value
		out.StorageBoundary.Value = &value
	}
	if in.EngineAccess.Value != nil {
		value := *in.EngineAccess.Value
		value.Engines = make([]EngineAccess, len(in.EngineAccess.Value.Engines))
		for index, engine := range in.EngineAccess.Value.Engines {
			engine.WriteConstraints = append([]string{}, engine.WriteConstraints...)
			value.Engines[index] = engine
		}
		out.EngineAccess.Value = &value
	}
	if in.TableTypes.Value != nil {
		value := *in.TableTypes.Value
		value.Tables = make([]TableTypeResponsibility, len(in.TableTypes.Value.Tables))
		for index, row := range in.TableTypes.Value.Tables {
			row.LocalAssetIDs = append([]string{}, row.LocalAssetIDs...)
			value.Tables[index] = row
		}
		out.TableTypes.Value = &value
	}
	if in.CatalogSync.Value != nil {
		value := *in.CatalogSync.Value
		value.Errors = make([]CatalogSyncError, len(in.CatalogSync.Value.Errors))
		for index, syncError := range in.CatalogSync.Value.Errors {
			if syncError.OccurredAt != nil {
				occurred := *syncError.OccurredAt
				syncError.OccurredAt = &occurred
			}
			value.Errors[index] = syncError
		}
		if in.CatalogSync.Value.LastRefreshAt != nil {
			refreshed := *in.CatalogSync.Value.LastRefreshAt
			value.LastRefreshAt = &refreshed
		}
		if in.CatalogSync.Value.IntervalSeconds != nil {
			interval := *in.CatalogSync.Value.IntervalSeconds
			value.IntervalSeconds = &interval
		}
		if in.CatalogSync.Value.LagSeconds != nil {
			lag := *in.CatalogSync.Value.LagSeconds
			value.LagSeconds = &lag
		}
		out.CatalogSync.Value = &value
	}
	if in.WriteConflicts.Value != nil {
		value := *in.WriteConflicts.Value
		value.FailureReasons = append([]string{}, in.WriteConflicts.Value.FailureReasons...)
		value.Engines = append([]string{}, in.WriteConflicts.Value.Engines...)
		if in.WriteConflicts.Value.LastConflictAt != nil {
			conflicted := *in.WriteConflicts.Value.LastConflictAt
			value.LastConflictAt = &conflicted
		}
		out.WriteConflicts.Value = &value
	}
	if in.CostEgress.Value != nil {
		value := *in.CostEgress.Value
		if in.CostEgress.Value.RefreshCost.CallsPerDay != nil {
			calls := *in.CostEgress.Value.RefreshCost.CallsPerDay
			value.RefreshCost.CallsPerDay = &calls
		}
		if in.CostEgress.Value.QueryCost.CallsPerDay != nil {
			calls := *in.CostEgress.Value.QueryCost.CallsPerDay
			value.QueryCost.CallsPerDay = &calls
		}
		out.CostEgress.Value = &value
	}
	if in.ResponsibilityMatrix.Value != nil {
		value := *in.ResponsibilityMatrix.Value
		value.Items = append([]ResponsibilityItem{}, in.ResponsibilityMatrix.Value.Items...)
		out.ResponsibilityMatrix.Value = &value
	}
	return out
}

// ---------------------------------------------------------------------------
// 演示数据
// ---------------------------------------------------------------------------

// demoInteropEvidence 构造互操作演示证据：
// 来源固定为内置互操作演示数据，观测时间为空，isEstimate=true。
func demoInteropEvidence(window string) EvidenceMeta {
	return DemoEvidence(
		"内置互操作演示数据",
		window,
		WithRetention("仅在演示环境有效"),
	)
}

func interopTime(now time.Time, offset time.Duration) *time.Time {
	at := now.Add(offset).UTC()
	return &at
}

func interopInt(value int) *int { return &value }

func nonEmptyStrings(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			out = append(out, value)
		}
	}
	return out
}

// demoInteropBoundaries 为既有三个演示连接编排互操作形态：
// lakeview-iceberg-config 是完全托管，glue-orders-demo 是外部目录表，
// pg-orders-demo 是只有只读查询路径的 FDW 连接。连接元数据来自快照本身，避免两处漂移。
func demoInteropBoundaries(workspace FederationWorkspace, now time.Time) map[string]*InteropBoundary {
	builders := map[string]func(FederationConnection, time.Time) InteropBoundary{
		"lakeview-iceberg-config": demoManagedInterop,
		"glue-orders-demo":        demoExternalCatalogInterop,
		"pg-orders-demo":          demoFDWInterop,
	}
	boundaries := make(map[string]*InteropBoundary, len(workspace.Connections))
	for _, connection := range workspace.Connections {
		builder, ok := builders[connection.ID]
		if !ok {
			continue
		}
		boundary := builder(connection, now)
		boundaries[connection.ID] = &boundary
	}
	return boundaries
}

func newInteropBoundary(connection FederationConnection, accessNote, note string) InteropBoundary {
	return InteropBoundary{
		ConnectionID:           connection.ID,
		ConnectionName:         connection.Name,
		ConnectionKind:         connection.Kind,
		Access:                 connection.Access,
		ReadOnlyIntentVerified: false,
		AccessNote:             accessNote,
		Note:                   note,
		Evidence:               demoInteropEvidence("互操作与责任边界 · " + connection.Name),
	}
}

// demoManagedInterop 完全托管：本地 Catalog 管 metadata pointer，RustFS 存数据，
// 自动同步正常，责任矩阵完整（没有未界定项）。
func demoManagedInterop(connection FederationConnection, now time.Time) InteropBoundary {
	boundary := newInteropBoundary(
		connection,
		"连接只有部署定义，访问模式未验证；引擎矩阵描述的是演示编排的访问路径，只读意图仍不等于远端已强制只读。",
		"互操作演示数据独立于连接定义状态：该连接仍是 CONFIG / 未验证，本页区块为 DEMO 编排，不代表真实采集。",
	)
	boundary.CatalogOwnership = collectedInteropBlock(CatalogOwnership{
		CatalogType:            CatalogTypeIcebergREST,
		CatalogOwner:           "LakeView 本地数据平台（本地部署）",
		MetadataPointerManager: MetadataPointerLocalCatalog,
		DatabaseCount:          3,
		TableCount:             12,
		ScopeNote:              "warehouse/lakeview：lakeview_ods / lakeview_dwd / lakeview_ads（演示范围）",
		Note:                   "本地 Catalog 持有 metadata pointer；控制面未执行真实 Catalog 探测，此区块为演示编排。",
	}, demoInteropEvidence("Catalog 所有权 · 本地托管 Catalog"))

	boundary.StorageBoundary = collectedInteropBlock(StorageBoundary{
		DataLocationPrefix:     "s3://rustfs/lakeview/warehouse/data/",
		MetadataLocationPrefix: "s3://rustfs/lakeview/warehouse/metadata/",
		StorageSystem:          StorageSystemRustFS,
		StorageOwner:           "LakeView 本地数据平台",
		CrossAccount:           false,
		ManagedStorage:         true,
		BoundaryNote:           "托管边界：数据文件与元数据都在本地 RustFS，平台负责存放、备份与清理。",
		Note:                   "存储为本地 RustFS；演示未发起真实 S3 请求。",
	}, demoInteropEvidence("存储边界 · 本地 RustFS 托管存储"))

	boundary.EngineAccess = collectedInteropBlock(EngineAccessMatrix{
		Engines: []EngineAccess{
			{
				EngineID: "flink", EngineName: "Apache Flink", AccessPath: AccessPathNative,
				Readable: true, Writable: true, CredentialMode: CredentialVended,
				WriteConstraints: []string{},
				Note:             "实时入湖写入引擎，经 Catalog 提交协议提交快照。",
			},
			{
				EngineID: "starrocks", EngineName: "StarRocks", AccessPath: AccessPathExternalCatalog,
				Readable: true, Writable: false, CredentialMode: CredentialStaticKeyRef,
				WriteConstraints: []string{"当前只配置外部 Catalog 读取，写入未开放", "只读意图需远端授权验证，演示未验证"},
				Note:             "分析查询经外部 Catalog 读取，不写入湖仓。",
			},
			{
				EngineID: "spark-demo", EngineName: "Spark 风格演示引擎", AccessPath: AccessPathNative,
				Readable: true, Writable: false, CredentialMode: CredentialVended,
				WriteConstraints: []string{"批校验演示引擎只读；写入需单独审批"},
				Note:             "用于批校验与重算，演示只读。",
			},
			{
				EngineID: "bi-engine", EngineName: "外部 BI 查询引擎", AccessPath: AccessPathExternalCatalog,
				Readable: true, Writable: false, CredentialMode: CredentialNone,
				WriteConstraints: []string{"BI 不直接持有对象存储凭证，通过 StarRocks 查询", "禁止写入"},
				Note:             "外部 BI 只读查询，凭证由 StarRocks 侧静态密钥引用承担。",
			},
		},
		Note: "可写引擎只有 Flink；其余引擎的只读是演示意图，未验证远端已强制只读。",
	}, demoInteropEvidence("引擎读写矩阵 · 本地托管 Catalog"))

	boundary.TableTypes = collectedInteropBlock(TableTypeSummary{
		Tables: []TableTypeResponsibility{
			{
				TableType: TableTypeManaged, Count: 1, LocalAssetIDs: []string{"orders"},
				StorageOwner: OwnerLocalPlatform, MetadataOwner: OwnerLocalPlatform, DeleteOwner: OwnerLocalPlatform,
				Difference: "托管表：存储与元数据都由本地 Catalog 与 RustFS 管理，删除表时平台同时回收数据文件。",
				Note:       "本地资产 orders 为托管表。",
			},
			{
				TableType: TableTypeExternal, Count: 1, LocalAssetIDs: []string{"events"},
				StorageOwner: OwnerDataOwner, MetadataOwner: OwnerLocalPlatform, DeleteOwner: OwnerDataOwner,
				Difference: "外部表：数据文件位于数据 Owner 指定前缀，平台只管理表元数据；删除表不会自动删除数据文件。",
				Note:       "本地资产 events 为外部表。",
			},
			{
				TableType: TableTypeExternalCatalog, Count: 0, LocalAssetIDs: []string{},
				StorageOwner: OwnerDataOwner, MetadataOwner: OwnerRemoteCatalog, DeleteOwner: OwnerDataOwner,
				Difference: "外部目录表：metadata pointer 在远端 Catalog，本地只保存引用；本连接没有此类表。",
				Note:       "外部目录表由 Glue 连接描述，不在本连接范围内。",
			},
		},
		Note: "表类型与本地资产目录对齐（orders=managed、events=external）；视图与物化视图不参与表格式责任划分。",
	}, demoInteropEvidence("表类型责任 · 本地托管 Catalog"))

	boundary.CatalogSync = collectedInteropBlock(CatalogSync{
		Mode:            SyncModePolling,
		State:           SyncStateSynchronized,
		StateReason:     "最近一次轮询成功，游标已推进到当前 metadata pointer。",
		IntervalSeconds: interopInt(300),
		LastRefreshAt:   interopTime(now, -64*time.Second),
		LagSeconds:      interopInt(42),
		Cursor:          "catalog-version=8841",
		Errors:          []CatalogSyncError{},
		Note:            "刷新时间为演示编排值，非真实采集。",
	}, demoInteropEvidence("Catalog 同步 · 本地托管 Catalog"))

	boundary.WriteConflicts = collectedInteropBlock(WriteConflictState{
		ConflictCount:      0,
		CommitFailureCount: 0,
		FailureReasons:     []string{},
		Engines:            []string{"flink"},
		Advisory:           "写入只经 Flink，未发现跨引擎并发提交；建议保持单一写入引擎。",
		AdvisoryOnly:       true,
		Note:               "演示数据，未连接真实提交日志。",
	}, demoInteropEvidence("写冲突与提交失败 · 本地托管 Catalog"))

	boundary.CostEgress = collectedInteropBlock(CostAndEgressRisk{
		RefreshCost: CostBasis{
			Basis:       "每 300 秒轮询一次 Iceberg REST metadata pointer，约 288 次/天",
			CallsPerDay: interopInt(288),
			CostOwner:   "LakeView 本地数据平台",
			IsEstimate:  true,
			Note:        "估算调用量，非账单。",
		},
		QueryCost: CostBasis{
			Basis:      "本地引擎查询，扫描与计算都在本地集群完成",
			CostOwner:  "LakeView 本地数据平台",
			IsEstimate: true,
			Note:       "外部查询费用归属本地平台。",
		},
		Egress: EgressRisk{
			Level:       EgressRiskNone,
			Description: "数据与查询都在本地 RustFS 与本地引擎，不产生跨云、跨区域或公网 egress。",
			Note:        "演示评估，未执行真实流量测量。",
		},
		BillingNote: "自动刷新调用量与查询费用均为估算口径，不是账单；成本域由步骤 14 承担，本区块只做责任归属与风险披露。",
	}, demoInteropEvidence("成本与 Egress 风险 · 本地托管 Catalog"))

	boundary.ResponsibilityMatrix = collectedInteropBlock(BuildResponsibilityMatrix([]ResponsibilityItem{
		{Area: ResponsibilityCatalogMetadata, Owner: OwnerLocalPlatform, OwnerNote: "LakeView 本地数据平台", Detail: "本地 Catalog 持有并维护 metadata pointer。"},
		{Area: ResponsibilityDataFiles, Owner: OwnerLocalPlatform, OwnerNote: "LakeView 本地数据平台", Detail: "数据文件存放在本地 RustFS，平台负责生命周期。"},
		{Area: ResponsibilityPermissionPolicy, Owner: OwnerLocalPlatform, OwnerNote: "LakeView 本地数据平台", Detail: "本地授权与角色策略由平台维护。"},
		{Area: ResponsibilityBackup, Owner: OwnerLocalPlatform, OwnerNote: "LakeView 本地数据平台", Detail: "备份策略由平台备份链路执行；本步骤不接管备份演练（留给步骤 19）。"},
		{Area: ResponsibilityFailSafe, Owner: OwnerLocalPlatform, OwnerNote: "LakeView 本地数据平台", Detail: "Fail-safe 快照保留属性由本地 Catalog 统一配置。"},
		{Area: ResponsibilityRecovery, Owner: OwnerLocalPlatform, OwnerNote: "LakeView 本地数据平台", Detail: "恢复流程由平台负责，恢复演练证据留给步骤 19。"},
		{Area: ResponsibilityMaintenance, Owner: OwnerLocalPlatform, OwnerNote: "LakeView 本地数据平台", Detail: "压缩、清理与快照过期由平台维护策略执行。"},
	}, "全部责任项已界定；备份、Fail-safe 与恢复的证据仍待步骤 19 补齐。"),
		demoInteropEvidence("责任矩阵 · 本地托管 Catalog"))

	return boundary
}

// demoExternalCatalogInterop 外部目录表形态：远端 REST Catalog 持有 metadata pointer，
// 数据在外部 S3、跨账户，跨区域 egress 中等风险，备份责任未界定。
func demoExternalCatalogInterop(connection FederationConnection, now time.Time) InteropBoundary {
	boundary := newInteropBoundary(
		connection,
		"只读意图来自本地连接定义；远端 Glue / Iceberg REST 角色是否强制只读未验证（演示）。",
		"外部目录表：metadata pointer 与数据文件都在远端账户；备份责任未界定，不能默认归给平台。",
	)
	boundary.CatalogOwnership = collectedInteropBlock(CatalogOwnership{
		CatalogType:            CatalogTypeAWSGlue,
		CatalogOwner:           "交易数据域（AWS 账户 2210 · us-east-1）",
		MetadataPointerManager: MetadataPointerRemoteRESTCatalog,
		DatabaseCount:          4,
		TableCount:             27,
		ScopeNote:              "orders / order_items / customers / payments（演示范围）",
		Note:                   "metadata pointer 由远端 REST Catalog 持有，本地只保存引用。",
	}, demoInteropEvidence("Catalog 所有权 · 远端 REST Catalog"))

	boundary.StorageBoundary = collectedInteropBlock(StorageBoundary{
		DataLocationPrefix:     "s3://trade-lake-prod-apse1/orders/data/",
		MetadataLocationPrefix: "s3://trade-lake-prod-apse1/orders/metadata/",
		StorageSystem:          StorageSystemS3,
		StorageOwner:           "交易数据域（AWS 账户 2210）",
		CrossAccount:           true,
		ManagedStorage:         false,
		BoundaryNote:           "外部存储边界：存储桶属于交易域独立账户，LakeView 账户只有只读引用；跨账户访问需存储桶策略与 KMS 授权。",
		Note:                   "演示未发起真实 S3 或 STS 请求。",
	}, demoInteropEvidence("存储边界 · 外部 S3 跨账户存储"))

	boundary.EngineAccess = collectedInteropBlock(EngineAccessMatrix{
		Engines: []EngineAccess{
			{
				EngineID: "flink", EngineName: "Apache Flink", AccessPath: AccessPathRESTCatalog,
				Readable: true, Writable: false, CredentialMode: CredentialVended,
				WriteConstraints: []string{"远端 Catalog 未授予写权限；写入需远端账户变更", "只读意图需远端角色共同保证"},
				Note:             "Flink 只读取外部目录，写入未开放。",
			},
			{
				EngineID: "starrocks", EngineName: "StarRocks", AccessPath: AccessPathExternalCatalog,
				Readable: true, Writable: false, CredentialMode: CredentialStaticKeyRef,
				WriteConstraints: []string{"StarRocks 外部 Catalog 只读", "静态密钥引用由远端账户管理，需定期轮换"},
				Note:             "分析查询读取外部目录表，不写入。",
			},
			{
				EngineID: "spark-demo", EngineName: "Spark 风格演示引擎", AccessPath: AccessPathRESTCatalog,
				Readable: true, Writable: false, CredentialMode: CredentialVended,
				WriteConstraints: []string{"演示引擎只读校验；写入会与远端写入方冲突"},
				Note:             "跨引擎写冲突演示来源之一，仅只读读取。",
			},
			{
				EngineID: "bi-engine", EngineName: "外部 BI 查询引擎", AccessPath: AccessPathExternalCatalog,
				Readable: true, Writable: false, CredentialMode: CredentialNone,
				WriteConstraints: []string{"BI 不直接持有对象存储凭证，通过 StarRocks 查询", "禁止写入"},
				Note:             "BI 只读；查询费用计入远端账户。",
			},
		},
		Note: "所有引擎都是只读：只读意图由本地定义与远端授权共同保证，演示未验证远端强制。",
	}, demoInteropEvidence("引擎读写矩阵 · 远端 REST Catalog"))

	boundary.TableTypes = collectedInteropBlock(TableTypeSummary{
		Tables: []TableTypeResponsibility{
			{
				TableType: TableTypeManaged, Count: 0, LocalAssetIDs: []string{},
				StorageOwner: OwnerDataOwner, MetadataOwner: OwnerRemoteCatalog, DeleteOwner: OwnerDataOwner,
				Difference: "托管表：本连接没有托管表；远端账户不提供由 LakeView 管理存储与元数据的表。",
				Note:       "数量 0 是已采集到的事实，不是未采集。",
			},
			{
				TableType: TableTypeExternal, Count: 0, LocalAssetIDs: []string{},
				StorageOwner: OwnerDataOwner, MetadataOwner: OwnerRemoteCatalog, DeleteOwner: OwnerDataOwner,
				Difference: "外部表：本连接没有以外部表登记的本地对象，远端对象只按数量披露。",
				Note:       "数量 0 是已采集到的事实，不是未采集。",
			},
			{
				TableType: TableTypeExternalCatalog, Count: 27, LocalAssetIDs: []string{},
				StorageOwner: OwnerDataOwner, MetadataOwner: OwnerRemoteCatalog, DeleteOwner: OwnerDataOwner,
				Difference: "外部目录表：metadata pointer 在远端 Catalog，数据文件在外部 S3；删除表不会释放远端数据文件，删除权限在远端账户。",
				Note:       "远端 27 张表未登记在本地资产目录中，只披露数量。",
			},
		},
		Note: "表类型使用与本地资产目录相同的 AssetTableType 枚举；本地资产目录没有该连接的登记对象。",
	}, demoInteropEvidence("表类型责任 · 远端 REST Catalog"))

	boundary.CatalogSync = collectedInteropBlock(CatalogSync{
		Mode:            SyncModeRESTCatalogEvents,
		State:           SyncStateFailed,
		StateReason:     "最近一次同步失败：跨账户临时凭证过期，游标停留在上次成功位置。",
		IntervalSeconds: interopInt(3600),
		LastRefreshAt:   interopTime(now, -2*time.Hour),
		LagSeconds:      interopInt(7320),
		Cursor:          "rest-cursor=2026-12-03T06:41Z/7f3a",
		Errors: []CatalogSyncError{
			{Code: "auth-expired", Message: "跨账户临时凭证过期，REST Catalog 返回 401", OccurredAt: interopTime(now, -2*time.Hour), Retryable: true},
			{Code: "cross-account-policy", Message: "存储桶策略未覆盖新增订单前缀，元数据读取被拒绝", OccurredAt: interopTime(now, -7*time.Hour), Retryable: false},
		},
		Note: "失败与未配置不同：这里已配置同步且存在错误记录，游标不会自动推进。",
	}, demoInteropEvidence("Catalog 同步 · 远端 REST Catalog"))

	boundary.WriteConflicts = collectedInteropBlock(WriteConflictState{
		ConflictCount:      2,
		LastConflictAt:     interopTime(now, -3*time.Hour),
		CommitFailureCount: 3,
		FailureReasons: []string{
			"并发提交冲突：远端 Catalog 乐观锁拒绝（commit conflicts）",
			"跨账户写入凭证过期导致提交失败",
		},
		Engines:      []string{"spark-demo", "flink"},
		Advisory:     "建议把写入收敛到单一引擎，并先核对远端 Catalog 的写权限与凭证有效期；本建议不执行任何写入、回滚或重试。",
		AdvisoryOnly: true,
		Note:         "写冲突来自演示编排的提交日志，未连接真实远端。",
	}, demoInteropEvidence("写冲突与提交失败 · 远端 REST Catalog"))

	boundary.CostEgress = collectedInteropBlock(CostAndEgressRisk{
		RefreshCost: CostBasis{
			Basis:       "REST Catalog 事件 + 每小时兜底轮询，约 24 次/天",
			CallsPerDay: interopInt(24),
			CostOwner:   "交易数据域（远端账户）",
			IsEstimate:  true,
			Note:        "估算调用量，非账单。",
		},
		QueryCost: CostBasis{
			Basis:      "外部引擎查询在远端账户执行，扫描与计算费用计入远端账户",
			CostOwner:  "交易数据域（远端账户）",
			IsEstimate: true,
			Note:       "LakeView 只读引用，不代付远端查询费用。",
		},
		Egress: EgressRisk{
			Level:            EgressRiskMedium,
			CrossRegion:      true,
			RequiresApproval: true,
			Description:      "跨区域（us-east-1 → ap-southeast-1）读取数据文件会产生云厂商跨区域 egress 费用；跨账户读取还受存储桶策略限制。",
			Note:             "风险等级为演示评估，未执行真实流量分析；跨区域读取需数据 Owner 审批。",
		},
		BillingNote: "调用量与跨区域流量均为估算口径，不是账单；成本域（预算、归集与单位经济性）由步骤 14 承担。",
	}, demoInteropEvidence("成本与 Egress 风险 · 远端 REST Catalog"))

	boundary.ResponsibilityMatrix = collectedInteropBlock(BuildResponsibilityMatrix([]ResponsibilityItem{
		{Area: ResponsibilityCatalogMetadata, Owner: OwnerRemoteCatalog, OwnerNote: "远端 REST Catalog 团队", Detail: "metadata pointer 由远端 Catalog 提交与维护。"},
		{Area: ResponsibilityDataFiles, Owner: OwnerDataOwner, OwnerNote: "交易数据域（AWS 账户 2210）", Detail: "数据文件由远端账户写入与清理主体负责。"},
		{Area: ResponsibilityPermissionPolicy, Owner: OwnerDataOwner, OwnerNote: "交易数据域（AWS 账户 2210）", Detail: "远端角色与存储桶策略由数据域维护；本地只读授权由平台补齐。"},
		{Area: ResponsibilityBackup, Owner: OwnerUndefined, OwnerNote: "未界定", Detail: "外部存储桶的备份与版本策略没有登记责任人：不能默认归给平台的备份链路。"},
		{Area: ResponsibilityFailSafe, Owner: OwnerRemoteCatalog, OwnerNote: "远端 REST Catalog 团队", Detail: "Fail-safe 快照保留属性由远端表属性管理。"},
		{Area: ResponsibilityRecovery, Owner: OwnerRemoteCatalog, OwnerNote: "远端 REST Catalog 团队", Detail: "恢复流程由远端目录团队负责；LakeView 只读引用不参与恢复执行。"},
		{Area: ResponsibilityMaintenance, Owner: OwnerRemoteCatalog, OwnerNote: "远端 REST Catalog 团队", Detail: "压缩、清理与快照过期由远端写入引擎与目录维护；本地维护器不对外部目录表执行动作。"},
	}, "备份责任未界定：外部存储桶的备份与版本策略没有登记责任人，不能默认归给平台。"),
		demoInteropEvidence("责任矩阵 · 远端 REST Catalog"))

	return boundary
}

// demoFDWInterop FDW 形态：没有 Catalog 所有权，只有只读查询路径，
// 多数区块 not-collected 并说明「FDW 连接不管理表格式生命周期」。
func demoFDWInterop(connection FederationConnection, now time.Time) InteropBoundary {
	boundary := newInteropBoundary(
		connection,
		"只读意图来自 FDW 用户映射；远端 PostgreSQL 角色是否只读未验证，且 FDW 连接不管理表格式生命周期。",
		"FDW 连接只提供只读查询路径：多数区块未采集，不能用「没有数据」推断为健康或零风险。",
	)
	boundary.CatalogOwnership = missingInteropBlock[CatalogOwnership](
		"FDW 连接不管理表格式生命周期：外部表定义没有 Catalog 所有权与 metadata pointer，无法提供 Catalog 归属。",
		demoInteropEvidence("Catalog 所有权 · FDW 不适用"),
	)
	boundary.StorageBoundary = missingInteropBlock[StorageBoundary](
		"FDW 连接不管理表格式生命周期：数据文件仍在远端 PostgreSQL 数据目录，LakeView 不管理数据或元数据文件位置。",
		demoInteropEvidence("存储边界 · FDW 不适用"),
	)
	boundary.EngineAccess = collectedInteropBlock(EngineAccessMatrix{
		Engines: []EngineAccess{
			{
				EngineID: "postgres-fdw", EngineName: "PostgreSQL postgres_fdw", AccessPath: AccessPathFDW,
				Readable: true, Writable: false, CredentialMode: CredentialStaticKeyRef,
				WriteConstraints: []string{"远端用户映射只授予 SELECT，写入未开放", "只读意图需远端角色与本地授权共同保证，演示未验证"},
				Note:             "按需查询，数据不落到本地湖仓。",
			},
		},
		Note: "FDW 只有查询访问路径；引擎矩阵之外的表格式生命周期不适用。",
	}, demoInteropEvidence("引擎读写矩阵 · FDW 只读查询路径"))
	boundary.TableTypes = missingInteropBlock[TableTypeSummary](
		"FDW 连接不管理表格式生命周期：Foreign Table 没有托管 / 外部 / 外部目录表归属。",
		demoInteropEvidence("表类型责任 · FDW 不适用"),
	)
	boundary.CatalogSync = collectedInteropBlock(CatalogSync{
		Mode:        SyncModeNone,
		State:       SyncStateNotConfigured,
		StateReason: "FDW 连接不管理表格式生命周期，未配置 Catalog 同步；这是已确认的未配置，不是采集失败。",
		Errors:      []CatalogSyncError{},
		Note:        "与「未采集」「同步失败」区分：没有任何自动同步任务。",
	}, demoInteropEvidence("Catalog 同步 · FDW 未配置同步"))
	boundary.WriteConflicts = missingInteropBlock[WriteConflictState](
		"FDW 连接不管理表格式生命周期：只读连接没有写入路径，跨引擎写冲突与提交失败不适用，未采集。",
		demoInteropEvidence("写冲突与提交失败 · FDW 不适用"),
	)
	boundary.CostEgress = collectedInteropBlock(CostAndEgressRisk{
		RefreshCost: CostBasis{
			Basis:      "无自动刷新：按需查询触发，不产生轮询调用量",
			CostOwner:  "交易平台组（远端 PostgreSQL）",
			IsEstimate: true,
			Note:       "自动刷新费用不适用。",
		},
		QueryCost: CostBasis{
			Basis:      "FDW 按需查询在远端 PostgreSQL 执行，扫描与计算费用归远端库 Owner",
			CostOwner:  "交易平台组（远端数据库）",
			IsEstimate: true,
			Note:       "LakeView 不代付远端数据库费用。",
		},
		Egress: EgressRisk{
			Level:       EgressRiskLow,
			Description: "只在内网读取查询结果集，无公网 egress；结果集回传量取决于查询范围，演示未量化。",
			Note:        "低风险来自内网路径，未执行真实网络测量。",
		},
		BillingNote: "查询费用与结果集回传量均为估算口径，不是账单；成本域由步骤 14 承担。",
	}, demoInteropEvidence("成本与 Egress 风险 · FDW 按需查询"))
	boundary.ResponsibilityMatrix = missingInteropBlock[ResponsibilityMatrix](
		"FDW 连接不管理表格式生命周期：责任矩阵未界定，需由远端数据库 Owner 与本地平台共同确认，不能默认归给平台。",
		demoInteropEvidence("责任矩阵 · FDW 未界定"),
	)
	return boundary
}
