package control

import (
	"errors"
	"strings"
	"time"
)

// EvidenceOrigin 描述一条信息真实的产生方式。
// 前端 web/src/types.ts 中的 EvidenceOrigin 与这里严格镜像。
type EvidenceOrigin string

const (
	// OriginRuntime 表示来自真实运行时采集（例如 podman stats、健康探测）。
	OriginRuntime EvidenceOrigin = "runtime"
	// OriginConfiguration 表示来自部署或代码中声明的配置定义，不代表被观测到的事实。
	OriginConfiguration EvidenceOrigin = "configuration"
	// OriginDemo 表示手工编排的演示数据。
	OriginDemo EvidenceOrigin = "demo"
	// OriginSimulation 表示由本地生成器模拟产生的数据。
	OriginSimulation EvidenceOrigin = "simulation"
	// OriginLocalPlanner 表示由本地规则规划器推导、尚未在远端执行的结果。
	OriginLocalPlanner EvidenceOrigin = "local-planner"
)

// EvidenceOrigins 按前端展示顺序列出全部合法来源。
func EvidenceOrigins() []EvidenceOrigin {
	return []EvidenceOrigin{OriginRuntime, OriginConfiguration, OriginDemo, OriginSimulation, OriginLocalPlanner}
}

// Valid 判断来源是否属于受支持的枚举值。
func (o EvidenceOrigin) Valid() bool {
	return oneOf(string(o),
		string(OriginRuntime),
		string(OriginConfiguration),
		string(OriginDemo),
		string(OriginSimulation),
		string(OriginLocalPlanner),
	)
}

// EvidenceMeta 是所有指标与集合共用的证据元数据。
// JSON 字段名使用 camelCase，与 web/src/types.ts 中的 EvidenceMeta 严格对齐。
type EvidenceMeta struct {
	Origin     EvidenceOrigin `json:"origin"`
	ObservedAt *time.Time     `json:"observedAt,omitempty"`
	Source     string         `json:"source"`
	Window     string         `json:"window"`
	Unit       string         `json:"unit,omitempty"`
	IsEstimate bool           `json:"isEstimate"`
	Retention  string         `json:"retention,omitempty"`
}

// Valid 校验 origin 枚举；Source 与 Window 是否为空由调用方按语境判断。
func (m EvidenceMeta) Valid() bool {
	return m.Origin.Valid()
}

// Age 返回 observedAt 到 now 的时长。未观测（ObservedAt 为空）时返回 false。
// 负值表示观测时间晚于当前时钟，调用方应按“时钟不一致”展示而不是当作新鲜数据。
func (m EvidenceMeta) Age(now time.Time) (time.Duration, bool) {
	if m.ObservedAt == nil {
		return 0, false
	}
	return now.Sub(*m.ObservedAt), true
}

// EvidenceOption 用于补充构造证据元数据的可选字段。
type EvidenceOption func(*EvidenceMeta)

// WithUnit 记录口径单位。
func WithUnit(unit string) EvidenceOption {
	return func(meta *EvidenceMeta) { meta.Unit = strings.TrimSpace(unit) }
}

// WithRetention 记录保留期限或可用历史范围。
func WithRetention(retention string) EvidenceOption {
	return func(meta *EvidenceMeta) { meta.Retention = strings.TrimSpace(retention) }
}

// WithEstimate 标记该值是否为估算/推算值。
func WithEstimate(isEstimate bool) EvidenceOption {
	return func(meta *EvidenceMeta) { meta.IsEstimate = isEstimate }
}

// WithObservedAt 覆盖观测时间；仅用于确有观测时刻的场景。
func WithObservedAt(observedAt time.Time) EvidenceOption {
	return func(meta *EvidenceMeta) {
		observed := observedAt
		meta.ObservedAt = &observed
	}
}

func newEvidence(origin EvidenceOrigin, observedAt *time.Time, source, window string, options []EvidenceOption) EvidenceMeta {
	meta := EvidenceMeta{
		Origin:     origin,
		ObservedAt: observedAt,
		Source:     strings.TrimSpace(source),
		Window:     strings.TrimSpace(window),
	}
	for _, option := range options {
		option(&meta)
	}
	return meta
}

// RuntimeEvidence 构造运行时采集证据。observedAt 必须来自真实采集时刻。
func RuntimeEvidence(observedAt time.Time, source, window string, options ...EvidenceOption) EvidenceMeta {
	observed := observedAt
	return newEvidence(OriginRuntime, &observed, source, window, options)
}

// ConfigurationEvidence 构造配置定义证据；配置本身没有被观测，因此 observedAt 为空。
func ConfigurationEvidence(source, window string, options ...EvidenceOption) EvidenceMeta {
	return newEvidence(OriginConfiguration, nil, source, window, options)
}

// SimulationEvidence 构造模拟数据证据；模拟值一律视为非实测，默认标记为估算。
func SimulationEvidence(observedAt time.Time, source, window string, options ...EvidenceOption) EvidenceMeta {
	observed := observedAt
	return newEvidence(OriginSimulation, &observed, source, window, append([]EvidenceOption{WithEstimate(true)}, options...))
}

// DemoEvidence 构造演示数据证据；演示值没有真实观测时刻，默认标记为估算。
func DemoEvidence(source, window string, options ...EvidenceOption) EvidenceMeta {
	return newEvidence(OriginDemo, nil, source, window, append([]EvidenceOption{WithEstimate(true)}, options...))
}

// DataState 是空状态分类，区分“没采集”“没接入”“权限不足”“空集合”和“采集失败”。
// 前端 web/src/dataState.ts 中的 DataState 与这里严格镜像。
type DataState string

const (
	DataStateCollected        DataState = "collected"
	DataStateNotCollected     DataState = "not-collected"
	DataStateNotConnected     DataState = "not-connected"
	DataStatePermissionDenied DataState = "permission-denied"
	DataStateEmpty            DataState = "empty"
	DataStateCollectionFailed DataState = "collection-failed"
)

// DataStates 按“从有数据到采集失败”的顺序列出全部状态。
func DataStates() []DataState {
	return []DataState{
		DataStateCollected,
		DataStateEmpty,
		DataStateNotCollected,
		DataStateNotConnected,
		DataStatePermissionDenied,
		DataStateCollectionFailed,
	}
}

// Valid 判断状态是否属于受支持的枚举值。
func (s DataState) Valid() bool {
	for _, state := range DataStates() {
		if s == state {
			return true
		}
	}
	return false
}

// HasData 表示该状态是否真的产生了可用数据。
func (s DataState) HasData() bool {
	return s == DataStateCollected
}

// Collection 是按需明细接口的统一返回包装。
// 后续步骤的资产、链路、查询等明细数据都通过独立 GET 接口返回 Collection[T]，
// 而不是塞进 2 秒一次的 SSE 快照。
type Collection[T any] struct {
	State      DataState    `json:"state"`
	Items      []T          `json:"items"`
	Evidence   EvidenceMeta `json:"evidence"`
	Reason     string       `json:"reason,omitempty"`
	ObservedAt *time.Time   `json:"observedAt,omitempty"`
}

// NewCollection 用已采集到的明细构造集合；空切片会得到 empty 状态而不是 collected。
func NewCollection[T any](items []T, evidence EvidenceMeta) Collection[T] {
	if items == nil {
		items = make([]T, 0)
	}
	state := DataStateCollected
	if len(items) == 0 {
		state = DataStateEmpty
	}
	return Collection[T]{
		State:      state,
		Items:      items,
		Evidence:   evidence,
		ObservedAt: evidence.ObservedAt,
	}
}

// NewMissingCollection 构造没有可用数据的集合。
// state 必须是 not-collected、not-connected、permission-denied 或 collection-failed，
// 避免把缺失或失败伪装成空集合。
func NewMissingCollection[T any](state DataState, reason string, evidence EvidenceMeta) (Collection[T], error) {
	if state == DataStateCollected || state == DataStateEmpty || !state.Valid() {
		return Collection[T]{}, errors.New("缺失集合状态必须是 not-collected、not-connected、permission-denied 或 collection-failed")
	}
	return Collection[T]{
		State:      state,
		Items:      make([]T, 0),
		Evidence:   evidence,
		Reason:     strings.TrimSpace(reason),
		ObservedAt: evidence.ObservedAt,
	}, nil
}

// HasData 表示集合是否真的带有可用明细。
func (c Collection[T]) HasData() bool {
	return c.State.HasData() && len(c.Items) > 0
}

// Record 是按需单对象明细接口的统一返回包装（例如资产画像）。
// 与 Collection[T] 使用同一套 DataState 与 EvidenceMeta，区别只在载荷是单个对象：
// Value 为空表示没有可用明细，此时 state 必须说明是“未采集 / 未接入 / 权限受限 / 空值”，
// 而不是返回一个零值对象冒充已采集。
type Record[T any] struct {
	State      DataState    `json:"state"`
	Value      *T           `json:"value"`
	Evidence   EvidenceMeta `json:"evidence"`
	Reason     string       `json:"reason,omitempty"`
	ObservedAt *time.Time   `json:"observedAt,omitempty"`
}

// NewRecord 用已采集到的单对象构造返回值；value 为空时得到 empty 状态。
func NewRecord[T any](value *T, evidence EvidenceMeta) Record[T] {
	state := DataStateCollected
	if value == nil {
		state = DataStateEmpty
	}
	return Record[T]{
		State:      state,
		Value:      value,
		Evidence:   evidence,
		ObservedAt: evidence.ObservedAt,
	}
}

// NewMissingRecord 构造没有可用对象的返回值。
// state 必须是 not-collected、not-connected、permission-denied 或 collection-failed，
// 避免把缺失、未接入或失败伪装成已采集或空对象。
func NewMissingRecord[T any](state DataState, reason string, evidence EvidenceMeta) (Record[T], error) {
	if state == DataStateCollected || state == DataStateEmpty || !state.Valid() {
		return Record[T]{}, errors.New("缺失对象状态必须是 not-collected、not-connected、permission-denied 或 collection-failed")
	}
	return Record[T]{
		State:      state,
		Value:      nil,
		Evidence:   evidence,
		Reason:     strings.TrimSpace(reason),
		ObservedAt: evidence.ObservedAt,
	}, nil
}

// HasData 表示单对象是否真的带有可用明细。
func (r Record[T]) HasData() bool {
	return r.State.HasData() && r.Value != nil
}
