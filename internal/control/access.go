package control

import (
	"errors"
	"fmt"
	"math"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 本文件实现路线图 5.1.4「实际权限、敏感数据与访问审计」的控制面领域模型。
//
// 约定：
//   - 有效权限、策略、敏感分类、访问记录、权限变更、凭证与网络边界全部走按需 GET，
//     绝不进入 2 秒一次的 SSE 快照；
//   - 「未配置策略」与「未采集策略」必须是不同状态；未配置是已确认的事实，
//     未采集表示没有采集结果，二者都不能被当成「没有风险」；
//   - 「只读意图」不等于远端已强制只读：连接访问摘要把意图与远端实际生效权限并排，
//     无法验证时给出 unverified 与原因（路线图 3.3）；
//   - 低置信度自动分类只能作为「建议」，不能当作确定结论；
//   - Secret 只保存引用，任何明文密钥都不得出现在载荷与前端。
//
// 演示数据统一 origin=demo、source=内置权限演示数据、observedAt 为空、isEstimate=true。

// ---------------------------------------------------------------------------
// 枚举：主体、对象层级、权限与来源
// ---------------------------------------------------------------------------

// GranteeType 是权限主体类型。
type GranteeType string

const (
	GranteeUser           GranteeType = "user"
	GranteeGroup          GranteeType = "group"
	GranteeRole           GranteeType = "role"
	GranteeServiceAccount GranteeType = "service-account"
)

// GranteeTypes 按用户 → 服务账号的顺序列出全部合法主体类型。
func GranteeTypes() []GranteeType {
	return []GranteeType{GranteeUser, GranteeGroup, GranteeRole, GranteeServiceAccount}
}

// Valid 判断主体类型是否属于受支持枚举。
func (t GranteeType) Valid() bool {
	for _, candidate := range GranteeTypes() {
		if candidate == t {
			return true
		}
	}
	return false
}

// AccessObjectLevel 是授权对象层级。
type AccessObjectLevel string

const (
	AccessLevelCatalog AccessObjectLevel = "catalog"
	AccessLevelSchema  AccessObjectLevel = "schema"
	AccessLevelTable   AccessObjectLevel = "table"
	AccessLevelColumn  AccessObjectLevel = "column"
)

// AccessObjectLevels 按从粗到细的顺序列出全部对象层级。
func AccessObjectLevels() []AccessObjectLevel {
	return []AccessObjectLevel{AccessLevelCatalog, AccessLevelSchema, AccessLevelTable, AccessLevelColumn}
}

// Valid 判断对象层级是否属于受支持枚举。
func (l AccessObjectLevel) Valid() bool {
	for _, candidate := range AccessObjectLevels() {
		if candidate == l {
			return true
		}
	}
	return false
}

// accessLevelOrder 返回对象层级的展示顺序；未知层级排到最后。
func accessLevelOrder(level AccessObjectLevel) int {
	for index, candidate := range AccessObjectLevels() {
		if candidate == level {
			return index
		}
	}
	return len(AccessObjectLevels())
}

// AccessPrivilege 是权限枚举。all 表示覆盖全部具体权限，解析有效权限时会展开为具体权限，
// 避免出现「允许 all 但 select 被 deny」这种无法解释的合并结果。
type AccessPrivilege string

const (
	PrivilegeSelect AccessPrivilege = "select"
	PrivilegeInsert AccessPrivilege = "insert"
	PrivilegeUpdate AccessPrivilege = "update"
	PrivilegeDelete AccessPrivilege = "delete"
	PrivilegeCreate AccessPrivilege = "create"
	PrivilegeDrop   AccessPrivilege = "drop"
	PrivilegeAlter  AccessPrivilege = "alter"
	PrivilegeAll    AccessPrivilege = "all"
)

// AccessPrivileges 列出全部具体权限（不含 all）。
func AccessPrivileges() []AccessPrivilege {
	return []AccessPrivilege{
		PrivilegeSelect,
		PrivilegeInsert,
		PrivilegeUpdate,
		PrivilegeDelete,
		PrivilegeCreate,
		PrivilegeDrop,
		PrivilegeAlter,
	}
}

// AccessPrivilegesWithAll 列出包含 all 的全部权限枚举。
func AccessPrivilegesWithAll() []AccessPrivilege {
	return append(AccessPrivileges(), PrivilegeAll)
}

// Valid 判断权限是否属于受支持枚举。
func (p AccessPrivilege) Valid() bool {
	return oneOf(string(p),
		"select", "insert", "update", "delete", "create", "drop", "alter", "all",
	)
}

// WriteCapable 判断权限是否允许写入（用于连接实际权限的读写判定）。
func (p AccessPrivilege) WriteCapable() bool {
	switch p {
	case PrivilegeInsert, PrivilegeUpdate, PrivilegeDelete, PrivilegeCreate, PrivilegeDrop, PrivilegeAlter:
		return true
	default:
		return false
	}
}

// ExpandAccessPrivileges 把 all 展开成全部具体权限；未知权限返回 nil。
func ExpandAccessPrivileges(privilege AccessPrivilege) []AccessPrivilege {
	if !privilege.Valid() {
		return nil
	}
	if privilege == PrivilegeAll {
		return AccessPrivileges()
	}
	return []AccessPrivilege{privilege}
}

// accessPrivilegeOrder 返回权限的展示顺序；未知权限排到最后。
func accessPrivilegeOrder(privilege AccessPrivilege) int {
	for index, candidate := range AccessPrivilegesWithAll() {
		if candidate == privilege {
			return index
		}
	}
	return len(AccessPrivilegesWithAll())
}

// AccessGrantSource 描述一条授权实际到达主体的路径。
type AccessGrantSource string

const (
	GrantSourceDirect    AccessGrantSource = "direct"
	GrantSourceGroup     AccessGrantSource = "group"
	GrantSourceRole      AccessGrantSource = "role"
	GrantSourceTagPolicy AccessGrantSource = "tag-policy"
)

// AccessGrantSources 按 direct → tag-policy 的顺序列出全部来源。
func AccessGrantSources() []AccessGrantSource {
	return []AccessGrantSource{GrantSourceDirect, GrantSourceGroup, GrantSourceRole, GrantSourceTagPolicy}
}

// Valid 判断来源是否属于受支持枚举。
func (s AccessGrantSource) Valid() bool {
	for _, candidate := range AccessGrantSources() {
		if candidate == s {
			return true
		}
	}
	return false
}

// grantSourceRank 决定合并后展示的主来源：direct 优先，其次 role / group，tag-policy 最后。
func grantSourceRank(source AccessGrantSource) int {
	switch source {
	case GrantSourceDirect:
		return 0
	case GrantSourceRole:
		return 1
	case GrantSourceGroup:
		return 2
	case GrantSourceTagPolicy:
		return 3
	default:
		return 4
	}
}

// ---------------------------------------------------------------------------
// 主体与授权指令
// ---------------------------------------------------------------------------

// Grantee 是权限主体：用户、组、角色或服务账号。
type Grantee struct {
	Type GranteeType `json:"type"`
	Name string      `json:"name"`
}

// String 返回稳定标识，例如 "user:zhang.wei" 或 "group:trade-analysts"。
func (g Grantee) String() string {
	return string(g.Type) + ":" + strings.TrimSpace(g.Name)
}

// Validate 校验主体：类型必须合法，名称不能为空。
func (g Grantee) Validate() error {
	if !g.Type.Valid() {
		return fmt.Errorf("主体类型非法：%q", g.Type)
	}
	if strings.TrimSpace(g.Name) == "" {
		return errors.New("主体名称不能为空")
	}
	return nil
}

// Equal 判断两个主体是否完全相同。
func (g Grantee) Equal(other Grantee) bool {
	return g.Type == other.Type && strings.TrimSpace(g.Name) == strings.TrimSpace(other.Name)
}

// AccessSubject 是解析有效权限的主体，MemberOf 给出继承的组与角色链。
// 组与角色本身也可以作为主体解析（例如评估某个共享角色实际能做什么）。
type AccessSubject struct {
	Grantee  Grantee   `json:"grantee"`
	MemberOf []Grantee `json:"memberOf"`
}

// Validate 校验主体及其继承链。
func (s AccessSubject) Validate() error {
	if err := s.Grantee.Validate(); err != nil {
		return fmt.Errorf("主体：%w", err)
	}
	for _, member := range s.MemberOf {
		if err := member.Validate(); err != nil {
			return fmt.Errorf("继承链：%w", err)
		}
	}
	return nil
}

// GrantDirective 是一条原始授权记录（allow 或 deny）。
// Source=tag-policy 时必须带 Tag，表示该授权由标签策略（ABAC）下发。
type GrantDirective struct {
	Grantee     Grantee           `json:"grantee"`
	ObjectLevel AccessObjectLevel `json:"objectLevel"`
	Object      string            `json:"object"`
	Privilege   AccessPrivilege   `json:"privilege"`
	Deny        bool              `json:"deny"`
	Source      AccessGrantSource `json:"source"`
	Tag         string            `json:"tag,omitempty"`
	GrantedBy   string            `json:"grantedBy"`
	GrantedAt   *time.Time        `json:"grantedAt"`
	Note        string            `json:"note,omitempty"`
}

// Validate 校验一条授权指令：枚举、对象与来源路径必须自洽。
func (d GrantDirective) Validate() error {
	if err := d.Grantee.Validate(); err != nil {
		return err
	}
	if !d.ObjectLevel.Valid() {
		return fmt.Errorf("对象层级非法：%q", d.ObjectLevel)
	}
	if strings.TrimSpace(d.Object) == "" {
		return errors.New("授权对象不能为空")
	}
	if !d.Privilege.Valid() {
		return fmt.Errorf("权限非法：%q", d.Privilege)
	}
	if !d.Source.Valid() {
		return fmt.Errorf("授权来源非法：%q", d.Source)
	}
	if d.Source == GrantSourceTagPolicy && strings.TrimSpace(d.Tag) == "" {
		return errors.New("标签策略授权必须写明标签")
	}
	if strings.TrimSpace(d.GrantedBy) == "" {
		return errors.New("授权人不能为空")
	}
	return nil
}

// GrantOrigin 是合并结果中的一条来源记录。
type GrantOrigin struct {
	Source    AccessGrantSource `json:"source"`
	Path      []string          `json:"path"`
	GrantedBy string            `json:"grantedBy"`
	GrantedAt *time.Time        `json:"grantedAt"`
	Deny      bool              `json:"deny"`
	Tag       string            `json:"tag,omitempty"`
	Note      string            `json:"note,omitempty"`
}

// EffectiveGrant 是一个主体在某个对象上实际生效的权限。
// 同名权限的多条来源会合并成一行：Allowed 只在该权限没有任何 deny 时为 true，
// Sources 保留全部 allow / deny 来源，便于解释「为什么是现在这个结果」。
type EffectiveGrant struct {
	Grantee      Grantee           `json:"grantee"`
	ObjectLevel  AccessObjectLevel `json:"objectLevel"`
	Object       string            `json:"object"`
	Privilege    AccessPrivilege   `json:"privilege"`
	Allowed      bool              `json:"allowed"`
	ExplicitDeny bool              `json:"explicitDeny"`
	Source       AccessGrantSource `json:"source"`
	SourcePath   []string          `json:"sourcePath"`
	Sources      []GrantOrigin     `json:"sources"`
	GrantedBy    string            `json:"grantedBy"`
	GrantedAt    *time.Time        `json:"grantedAt"`
	Note         string            `json:"note,omitempty"`
}

// Validate 校验单条有效权限：合并结果必须与来源清单一致。
func (g EffectiveGrant) Validate() error {
	if err := g.Grantee.Validate(); err != nil {
		return err
	}
	if !g.ObjectLevel.Valid() {
		return fmt.Errorf("有效权限的对象层级非法：%q", g.ObjectLevel)
	}
	if strings.TrimSpace(g.Object) == "" {
		return errors.New("有效权限必须带对象名")
	}
	if !g.Privilege.Valid() || g.Privilege == PrivilegeAll {
		return fmt.Errorf("有效权限必须是具体权限，得到 %q", g.Privilege)
	}
	if len(g.Sources) == 0 {
		return errors.New("有效权限必须保留至少一条来源")
	}
	hasAllow, hasDeny := false, false
	for _, origin := range g.Sources {
		if !origin.Source.Valid() {
			return fmt.Errorf("有效权限来源非法：%q", origin.Source)
		}
		if len(origin.Path) == 0 {
			return errors.New("有效权限来源必须带路径")
		}
		if strings.TrimSpace(origin.GrantedBy) == "" {
			return errors.New("有效权限来源必须带授予人")
		}
		if origin.Deny {
			hasDeny = true
		} else {
			hasAllow = true
		}
	}
	if g.ExplicitDeny != hasDeny {
		return errors.New("有效权限的 explicitDeny 与来源清单不一致")
	}
	if g.Allowed != (hasAllow && !hasDeny) {
		return errors.New("有效权限的 allowed 与来源清单不一致：deny 必须优先")
	}
	if !hasAllow && !hasDeny {
		return errors.New("有效权限必须有 allow 或 deny 来源")
	}
	if len(g.SourcePath) == 0 {
		return errors.New("有效权限必须带主来源路径")
	}
	return nil
}

// accessGrantKey 是合并键：对象层级 + 对象 + 具体权限。
func accessGrantKey(level AccessObjectLevel, object string, privilege AccessPrivilege) string {
	return string(level) + "\x00" + object + "\x00" + string(privilege)
}

// grantPath 构造从授权主体到实际主体的路径。
// tag-policy 会额外带上 "tag:<标签>"，说明这条授权是由哪个标签策略广播的。
func grantPath(grantee, subject Grantee, tag string) []string {
	path := make([]string, 0, 3)
	if strings.TrimSpace(tag) != "" {
		path = append(path, "tag:"+strings.TrimSpace(tag))
	}
	path = append(path, grantee.String())
	if !grantee.Equal(subject) {
		path = append(path, subject.String())
	}
	return path
}

// matchGrantOrigin 判断一条授权指令是否到达该主体，并给出实际到达路径。
// 规则：
//   - 授权主体与主体完全相同 → direct；
//   - 授权主体在主体的 MemberOf 中 → group / role；
//   - 指令声明 tag-policy → 来源标记为 tag-policy，但主体仍必须通过授权主体命中；
//   - 其余情况不匹配。
func matchGrantOrigin(subject AccessSubject, directive GrantDirective) (GrantOrigin, bool) {
	if err := subject.Validate(); err != nil {
		return GrantOrigin{}, false
	}
	if err := directive.Grantee.Validate(); err != nil {
		return GrantOrigin{}, false
	}
	matched := directive.Grantee.Equal(subject.Grantee)
	if !matched {
		for _, member := range subject.MemberOf {
			if directive.Grantee.Equal(member) {
				matched = true
				break
			}
		}
	}
	if !matched {
		return GrantOrigin{}, false
	}
	source := GrantSourceDirect
	if !directive.Grantee.Equal(subject.Grantee) {
		switch directive.Grantee.Type {
		case GranteeGroup:
			source = GrantSourceGroup
		case GranteeRole:
			source = GrantSourceRole
		default:
			// 服务账号不应作为继承组 / 角色出现；按 direct 之外的来源处理会造成误读。
			return GrantOrigin{}, false
		}
	}
	if directive.Source == GrantSourceTagPolicy {
		source = GrantSourceTagPolicy
	}
	return GrantOrigin{
		Source:    source,
		Path:      grantPath(directive.Grantee, subject.Grantee, directive.Tag),
		GrantedBy: strings.TrimSpace(directive.GrantedBy),
		GrantedAt: cloneAccessTime(directive.GrantedAt),
		Deny:      directive.Deny,
		Tag:       strings.TrimSpace(directive.Tag),
		Note:      strings.TrimSpace(directive.Note),
	}, true
}

// ResolveEffectiveGrants 解析一个主体的实际生效权限。
//
// 规则：
//  1. 沿 MemberOf 的组 / 角色继承匹配授权；
//  2. all 展开为具体权限，合并键为「对象层级 + 对象 + 权限」；
//  3. deny 优先于 allow：只要任一来源是 deny，该权限的 ExplicitDeny=true 且 Allowed=false；
//  4. 多条 allow / deny 合并为一行，并保留完整来源清单；
//  5. 结果按对象层级、对象名与权限顺序稳定排序。
func ResolveEffectiveGrants(subject AccessSubject, directives []GrantDirective) []EffectiveGrant {
	if subject.Validate() != nil {
		return []EffectiveGrant{}
	}
	merged := make(map[string]*EffectiveGrant)
	for _, directive := range directives {
		if directive.Validate() != nil {
			continue
		}
		origin, matched := matchGrantOrigin(subject, directive)
		if !matched {
			continue
		}
		for _, privilege := range ExpandAccessPrivileges(directive.Privilege) {
			key := accessGrantKey(directive.ObjectLevel, strings.TrimSpace(directive.Object), privilege)
			grant, ok := merged[key]
			if !ok {
				grant = &EffectiveGrant{
					Grantee:     subject.Grantee,
					ObjectLevel: directive.ObjectLevel,
					Object:      strings.TrimSpace(directive.Object),
					Privilege:   privilege,
					Sources:     []GrantOrigin{},
				}
				merged[key] = grant
			}
			grant.Sources = append(grant.Sources, origin)
		}
	}
	grants := make([]EffectiveGrant, 0, len(merged))
	for _, grant := range merged {
		hasAllow := false
		hasDeny := false
		for _, origin := range grant.Sources {
			if origin.Deny {
				hasDeny = true
			} else {
				hasAllow = true
			}
		}
		grant.ExplicitDeny = hasDeny
		grant.Allowed = hasAllow && !hasDeny
		sortGrantOrigins(grant.Sources)
		dominant := dominantGrantOrigin(grant.Sources, hasDeny)
		grant.Source = dominant.Source
		grant.SourcePath = append([]string{}, dominant.Path...)
		grant.GrantedBy = dominant.GrantedBy
		grant.GrantedAt = dominant.GrantedAt
		if hasDeny {
			grant.Note = "显式 DENY 覆盖同一权限上的全部 allow：deny 优先于 allow。"
		}
		grants = append(grants, *grant)
	}
	sortEffectiveGrants(grants)
	return grants
}

// sortGrantOrigins 按来源优先级、授权时间与授权人稳定排序来源清单。
func sortGrantOrigins(origins []GrantOrigin) {
	sort.SliceStable(origins, func(i, j int) bool {
		left, right := origins[i], origins[j]
		if grantSourceRank(left.Source) != grantSourceRank(right.Source) {
			return grantSourceRank(left.Source) < grantSourceRank(right.Source)
		}
		if left.Deny != right.Deny {
			return left.Deny
		}
		if (left.GrantedAt == nil) != (right.GrantedAt == nil) {
			return left.GrantedAt != nil
		}
		if left.GrantedAt != nil && !left.GrantedAt.Equal(*right.GrantedAt) {
			return left.GrantedAt.Before(*right.GrantedAt)
		}
		return left.GrantedBy < right.GrantedBy
	})
}

// dominantGrantOrigin 选择展示用的主来源：有 deny 时优先展示 deny 的来源。
func dominantGrantOrigin(origins []GrantOrigin, hasDeny bool) GrantOrigin {
	candidates := origins
	if hasDeny {
		denyOrigins := make([]GrantOrigin, 0, len(origins))
		for _, origin := range origins {
			if origin.Deny {
				denyOrigins = append(denyOrigins, origin)
			}
		}
		if len(denyOrigins) > 0 {
			candidates = denyOrigins
		}
	}
	return candidates[0]
}

// sortEffectiveGrants 按对象层级、对象、权限与主体稳定排序，保证契约可复现。
func sortEffectiveGrants(grants []EffectiveGrant) {
	sort.SliceStable(grants, func(i, j int) bool {
		left, right := grants[i], grants[j]
		if accessLevelOrder(left.ObjectLevel) != accessLevelOrder(right.ObjectLevel) {
			return accessLevelOrder(left.ObjectLevel) < accessLevelOrder(right.ObjectLevel)
		}
		if left.Object != right.Object {
			return left.Object < right.Object
		}
		if accessPrivilegeOrder(left.Privilege) != accessPrivilegeOrder(right.Privilege) {
			return accessPrivilegeOrder(left.Privilege) < accessPrivilegeOrder(right.Privilege)
		}
		if left.Grantee.Type != right.Grantee.Type {
			return left.Grantee.Type < right.Grantee.Type
		}
		return left.Grantee.Name < right.Grantee.Name
	})
}

// cloneAccessTime 复制时间指针，避免共享演示状态被调用方修改。
func cloneAccessTime(in *time.Time) *time.Time {
	if in == nil {
		return nil
	}
	value := *in
	return &value
}

// ---------------------------------------------------------------------------
// 策略：行过滤、列脱敏、标签策略与投影限制
// ---------------------------------------------------------------------------

// PolicyState 是策略配置状态。
// configured 表示已配置（items 非空）；not-configured 表示已确认没有配置；
// not-collected 表示没有采集到策略结果。后两者绝不能互相替代。
type PolicyState string

const (
	PolicyConfigured    PolicyState = "configured"
	PolicyNotConfigured PolicyState = "not-configured"
	PolicyNotCollected  PolicyState = "not-collected"
)

// PolicyStates 按 configured → not-collected 的顺序列出全部状态。
func PolicyStates() []PolicyState {
	return []PolicyState{PolicyConfigured, PolicyNotConfigured, PolicyNotCollected}
}

// Valid 判断策略状态是否属于受支持枚举。
func (s PolicyState) Valid() bool {
	for _, candidate := range PolicyStates() {
		if candidate == s {
			return true
		}
	}
	return false
}

// PolicyDisplayState 是策略在界面上的四态展示：已强制 / 已声明 / 未配置 / 未采集。
type PolicyDisplayState string

const (
	PolicyDisplayEnforced      PolicyDisplayState = "enforced"
	PolicyDisplayDeclared      PolicyDisplayState = "declared"
	PolicyDisplayNotConfigured PolicyDisplayState = "not-configured"
	PolicyDisplayNotCollected  PolicyDisplayState = "not-collected"
)

// PolicyDisplayStates 按已强制 → 未采集的顺序列出全部展示状态。
func PolicyDisplayStates() []PolicyDisplayState {
	return []PolicyDisplayState{
		PolicyDisplayEnforced,
		PolicyDisplayDeclared,
		PolicyDisplayNotConfigured,
		PolicyDisplayNotCollected,
	}
}

// Valid 判断展示状态是否属于受支持枚举。
func (s PolicyDisplayState) Valid() bool {
	for _, candidate := range PolicyDisplayStates() {
		if candidate == s {
			return true
		}
	}
	return false
}

// policyItem 由四类策略共享，用于统计「已强制 / 已声明」条目数。
type policyItem interface {
	policyEnforced() bool
}

// PolicyFamily 是一类策略的集合。State=configured 时 Items 必须非空，
// Enforced 表示该类策略是否全部真正强制执行；否则界面只能显示「已声明」。
type PolicyFamily[T any] struct {
	State    PolicyState  `json:"state"`
	Reason   string       `json:"reason,omitempty"`
	Enforced bool         `json:"enforced"`
	Items    []T          `json:"items"`
	Evidence EvidenceMeta `json:"evidence"`
}

// policyDisplayState 计算一类策略的界面四态。
func policyDisplayState[T any](family PolicyFamily[T]) PolicyDisplayState {
	switch family.State {
	case PolicyConfigured:
		if family.Enforced {
			return PolicyDisplayEnforced
		}
		return PolicyDisplayDeclared
	case PolicyNotConfigured:
		return PolicyDisplayNotConfigured
	case PolicyNotCollected:
		return PolicyDisplayNotCollected
	default:
		return PolicyDisplayNotCollected
	}
}

// PolicyDisplayStateOf 返回一类策略的界面四态；未知状态按未采集处理。
func PolicyDisplayStateOf[T any](family PolicyFamily[T]) PolicyDisplayState {
	return policyDisplayState(family)
}

// RowFilterPolicy 是行访问策略。
type RowFilterPolicy struct {
	Name       string   `json:"name"`
	Expression string   `json:"expression"`
	Scope      string   `json:"scope"`
	AppliesTo  []string `json:"appliesTo"`
	Enabled    bool     `json:"enabled"`
	Enforced   bool     `json:"enforced"`
	Note       string   `json:"note,omitempty"`
}

func (p RowFilterPolicy) policyEnforced() bool { return p.Enforced }

// ColumnMasking 是列脱敏方式。
type ColumnMasking string

const (
	MaskingFull    ColumnMasking = "full"
	MaskingPartial ColumnMasking = "partial"
	MaskingHash    ColumnMasking = "hash"
	MaskingNull    ColumnMasking = "null"
)

// ColumnMaskings 列出全部脱敏方式。
func ColumnMaskings() []ColumnMasking {
	return []ColumnMasking{MaskingFull, MaskingPartial, MaskingHash, MaskingNull}
}

// Valid 判断脱敏方式是否属于受支持枚举。
func (m ColumnMasking) Valid() bool {
	for _, candidate := range ColumnMaskings() {
		if candidate == m {
			return true
		}
	}
	return false
}

// ColumnMaskPolicy 是列脱敏策略。
type ColumnMaskPolicy struct {
	Name      string        `json:"name"`
	Column    string        `json:"column"`
	Masking   ColumnMasking `json:"masking"`
	AppliesTo []string      `json:"appliesTo"`
	Enabled   bool          `json:"enabled"`
	Enforced  bool          `json:"enforced"`
	Note      string        `json:"note,omitempty"`
}

func (p ColumnMaskPolicy) policyEnforced() bool { return p.Enforced }

// TagPolicyEffect 是标签策略的作用方式。
type TagPolicyEffect string

const (
	TagEffectAllow     TagPolicyEffect = "allow"
	TagEffectDeny      TagPolicyEffect = "deny"
	TagEffectMask      TagPolicyEffect = "mask"
	TagEffectRowFilter TagPolicyEffect = "row-filter"
)

// TagPolicyEffects 列出全部标签策略作用方式。
func TagPolicyEffects() []TagPolicyEffect {
	return []TagPolicyEffect{TagEffectAllow, TagEffectDeny, TagEffectMask, TagEffectRowFilter}
}

// Valid 判断标签策略作用方式是否属于受支持枚举。
func (e TagPolicyEffect) Valid() bool {
	for _, candidate := range TagPolicyEffects() {
		if candidate == e {
			return true
		}
	}
	return false
}

// TagPolicy 是标签 → 策略映射（ABAC）。
type TagPolicy struct {
	Name       string            `json:"name"`
	Tag        string            `json:"tag"`
	Effect     TagPolicyEffect   `json:"effect"`
	AppliesTo  string            `json:"appliesTo"`
	Privileges []AccessPrivilege `json:"privileges"`
	Enabled    bool              `json:"enabled"`
	Enforced   bool              `json:"enforced"`
	Note       string            `json:"note,omitempty"`
}

func (p TagPolicy) policyEnforced() bool { return p.Enforced }

// ProjectionRestriction 是投影或聚合限制。
type ProjectionRestriction struct {
	Name                string   `json:"name"`
	Restriction         string   `json:"restriction"`
	MaxColumns          *int     `json:"maxColumns"`
	AllowedAggregations []string `json:"allowedAggregations"`
	AppliesTo           []string `json:"appliesTo"`
	Enabled             bool     `json:"enabled"`
	Enforced            bool     `json:"enforced"`
	Note                string   `json:"note,omitempty"`
}

func (p ProjectionRestriction) policyEnforced() bool { return p.Enforced }

// AccessPolicies 是四类策略族。
type AccessPolicies struct {
	RowFilters             PolicyFamily[RowFilterPolicy]       `json:"rowFilters"`
	ColumnMasks            PolicyFamily[ColumnMaskPolicy]      `json:"columnMasks"`
	TagPolicies            PolicyFamily[TagPolicy]             `json:"tagPolicies"`
	ProjectionRestrictions PolicyFamily[ProjectionRestriction] `json:"projectionRestrictions"`
}

// PolicySummary 是四类策略族的展示状态汇总。
type PolicySummary struct {
	Families      int `json:"families"`
	Enforced      int `json:"enforced"`
	Declared      int `json:"declared"`
	NotConfigured int `json:"notConfigured"`
	NotCollected  int `json:"notCollected"`
	EnforcedItems int `json:"enforcedItems"`
	DeclaredItems int `json:"declaredItems"`
}

// PolicySummaryFor 计算策略状态汇总。未配置与未采集分别计数，不能合并成「无策略」。
func PolicySummaryFor(policies AccessPolicies) PolicySummary {
	summary := PolicySummary{}
	summarizePolicyFamily(&summary, policies.RowFilters)
	summarizePolicyFamily(&summary, policies.ColumnMasks)
	summarizePolicyFamily(&summary, policies.TagPolicies)
	summarizePolicyFamily(&summary, policies.ProjectionRestrictions)
	return summary
}

func summarizePolicyFamily[T policyItem](summary *PolicySummary, family PolicyFamily[T]) {
	summary.Families++
	for _, item := range family.Items {
		if item.policyEnforced() {
			summary.EnforcedItems++
		} else {
			summary.DeclaredItems++
		}
	}
	switch policyDisplayState(family) {
	case PolicyDisplayEnforced:
		summary.Enforced++
	case PolicyDisplayDeclared:
		summary.Declared++
	case PolicyDisplayNotConfigured:
		summary.NotConfigured++
	case PolicyDisplayNotCollected:
		summary.NotCollected++
	}
}

// newConfiguredPolicyFamily 构造已配置策略族，并按条目自动推导是否全部强制。
func newConfiguredPolicyFamily[T policyItem](items []T, evidence EvidenceMeta) PolicyFamily[T] {
	enforced := len(items) > 0
	for _, item := range items {
		if !item.policyEnforced() {
			enforced = false
		}
	}
	return PolicyFamily[T]{State: PolicyConfigured, Enforced: enforced, Items: items, Evidence: evidence}
}

// newNotConfiguredPolicyFamily 构造已确认「未配置」的策略族：没有条目，必须写明原因。
func newNotConfiguredPolicyFamily[T any](reason string, evidence EvidenceMeta) PolicyFamily[T] {
	return PolicyFamily[T]{State: PolicyNotConfigured, Reason: strings.TrimSpace(reason), Items: []T{}, Evidence: evidence}
}

// newNotCollectedPolicyFamily 构造「未采集」策略族：没有条目，必须写明原因。
func newNotCollectedPolicyFamily[T any](reason string, evidence EvidenceMeta) PolicyFamily[T] {
	return PolicyFamily[T]{State: PolicyNotCollected, Reason: strings.TrimSpace(reason), Items: []T{}, Evidence: evidence}
}

// validatePolicyFamily 校验策略族的三态语义与展示状态一致性。
func validatePolicyFamily[T policyItem](name string, family PolicyFamily[T]) error {
	if !family.Evidence.Valid() {
		return fmt.Errorf("%s 的证据非法：%+v", name, family.Evidence)
	}
	if family.Items == nil {
		return fmt.Errorf("%s 的 items 必须是数组而不是 null", name)
	}
	switch family.State {
	case PolicyConfigured:
		if len(family.Items) == 0 {
			return fmt.Errorf("%s 声明 configured 但没有任何策略条目", name)
		}
		allEnforced := true
		for _, item := range family.Items {
			if !item.policyEnforced() {
				allEnforced = false
			}
		}
		if family.Enforced != allEnforced {
			return fmt.Errorf("%s 的 enforced 标记与条目不一致", name)
		}
	case PolicyNotConfigured, PolicyNotCollected:
		if len(family.Items) != 0 {
			return fmt.Errorf("%s 在 %s 状态下不能携带策略条目", name, family.State)
		}
		if strings.TrimSpace(family.Reason) == "" {
			return fmt.Errorf("%s 在 %s 状态下必须写明原因", name, family.State)
		}
		if family.Enforced {
			return fmt.Errorf("%s 在 %s 状态下不能声明 enforced=true", name, family.State)
		}
	default:
		return fmt.Errorf("%s 的策略状态非法：%q", name, family.State)
	}
	return nil
}

// ---------------------------------------------------------------------------
// 敏感分类
// ---------------------------------------------------------------------------

// SensitiveTag 是敏感分类标签。
type SensitiveTag string

const (
	SensitivePII       SensitiveTag = "pii"
	SensitiveFinancial SensitiveTag = "financial"
	SensitiveContact   SensitiveTag = "contact"
	SensitiveSecret    SensitiveTag = "secret"
)

// SensitiveTags 列出全部受支持的敏感标签。
func SensitiveTags() []SensitiveTag {
	return []SensitiveTag{SensitivePII, SensitiveFinancial, SensitiveContact, SensitiveSecret}
}

// Valid 判断敏感标签是否属于受支持枚举。
func (t SensitiveTag) Valid() bool {
	for _, candidate := range SensitiveTags() {
		if candidate == t {
			return true
		}
	}
	return false
}

// ClassificationSource 是敏感分类的来源。
type ClassificationSource string

const (
	ClassificationManual               ClassificationSource = "manual"
	ClassificationAutomatedScanner     ClassificationSource = "automated-scanner"
	ClassificationInheritedFromLineage ClassificationSource = "inherited-from-lineage"
)

// ClassificationSources 按人工 → 血缘继承的顺序列出全部来源。
func ClassificationSources() []ClassificationSource {
	return []ClassificationSource{
		ClassificationManual,
		ClassificationAutomatedScanner,
		ClassificationInheritedFromLineage,
	}
}

// Valid 判断分类来源是否属于受支持枚举。
func (s ClassificationSource) Valid() bool {
	for _, candidate := range ClassificationSources() {
		if candidate == s {
			return true
		}
	}
	return false
}

// DefaultSensitivityThreshold 是低置信度判定的默认阈值。
// 置信度 >= 阈值视为确定结论；低于阈值只能作为「低置信度建议」。
const DefaultSensitivityThreshold = 0.7

// NormalizeSensitivityThreshold 把非法阈值（NaN、<=0、>1）归一为默认阈值。
func NormalizeSensitivityThreshold(threshold float64) float64 {
	if math.IsNaN(threshold) || math.IsInf(threshold, 0) || threshold <= 0 || threshold > 1 {
		return DefaultSensitivityThreshold
	}
	return threshold
}

// IsLowConfidence 判断置信度是否低于阈值。
// 非法置信度（NaN / Inf / 越界）一律按低置信度处理，不能当作确定结论。
func IsLowConfidence(confidence, threshold float64) bool {
	normalized := NormalizeSensitivityThreshold(threshold)
	if math.IsNaN(confidence) || math.IsInf(confidence, 0) || confidence < 0 || confidence > 1 {
		return true
	}
	return confidence < normalized
}

// SensitiveClassification 是单个列的敏感分类。
type SensitiveClassification struct {
	Column        string               `json:"column"`
	Tag           SensitiveTag         `json:"tag"`
	Source        ClassificationSource `json:"source"`
	Confidence    float64              `json:"confidence"`
	LastScannedAt *time.Time           `json:"lastScannedAt"`
	Note          string               `json:"note,omitempty"`
	// LowConfidence 由阈值计算得出：true 时界面必须标注「低置信度建议」。
	LowConfidence bool `json:"lowConfidence"`
}

// Validate 校验分类字段；阈值只影响 LowConfidence 标注，不改变分类本身。
func (c SensitiveClassification) Validate() error {
	if strings.TrimSpace(c.Column) == "" {
		return errors.New("敏感分类必须带列名")
	}
	if !c.Tag.Valid() {
		return fmt.Errorf("敏感标签非法：%q", c.Tag)
	}
	if !c.Source.Valid() {
		return fmt.Errorf("分类来源非法：%q", c.Source)
	}
	if math.IsNaN(c.Confidence) || math.IsInf(c.Confidence, 0) || c.Confidence < 0 || c.Confidence > 1 {
		return fmt.Errorf("置信度必须在 0–1 之间，得到 %v", c.Confidence)
	}
	return nil
}

// ApplySensitivityThreshold 复制分类并按阈值标注 LowConfidence。
// 返回应用后的分类与归一化阈值；输入切片不会被修改。
func ApplySensitivityThreshold(items []SensitiveClassification, threshold float64) ([]SensitiveClassification, float64) {
	normalized := NormalizeSensitivityThreshold(threshold)
	applied := make([]SensitiveClassification, len(items))
	for index, item := range items {
		item.LowConfidence = IsLowConfidence(item.Confidence, normalized)
		applied[index] = item
	}
	return applied, normalized
}

// CountLowConfidence 统计低置信度分类数量。
func CountLowConfidence(items []SensitiveClassification) int {
	count := 0
	for _, item := range items {
		if item.LowConfidence {
			count++
		}
	}
	return count
}

// SensitivityScan 是敏感分类采集结果。State=not-collected 时必须写明原因，
// 不能把「没有扫描」展示成「没有敏感字段」。
type SensitivityScan struct {
	State              DataState                 `json:"state"`
	Reason             string                    `json:"reason,omitempty"`
	Threshold          float64                   `json:"threshold"`
	Classifications    []SensitiveClassification `json:"classifications"`
	LowConfidenceCount int                       `json:"lowConfidenceCount"`
	Note               string                    `json:"note,omitempty"`
	Evidence           EvidenceMeta              `json:"evidence"`
}

// validateSensitivityScan 校验分类采集块的采集状态与阈值标注。
func validateSensitivityScan(scan SensitivityScan) error {
	if !scan.Evidence.Valid() {
		return fmt.Errorf("敏感分类证据非法：%+v", scan.Evidence)
	}
	if scan.Classifications == nil {
		return errors.New("敏感分类的 classifications 必须是数组而不是 null")
	}
	if scan.Threshold <= 0 || scan.Threshold > 1 || math.IsNaN(scan.Threshold) {
		return fmt.Errorf("敏感分类阈值必须在 (0, 1] 之间，得到 %v", scan.Threshold)
	}
	switch scan.State {
	case DataStateCollected:
		if strings.TrimSpace(scan.Reason) != "" {
			return errors.New("敏感分类已采集时不应带未采集原因")
		}
	case DataStateEmpty:
		if len(scan.Classifications) != 0 {
			return errors.New("敏感分类为空集合时不能携带分类条目")
		}
	case DataStateNotCollected, DataStatePermissionDenied, DataStateCollectionFailed:
		if len(scan.Classifications) != 0 {
			return fmt.Errorf("敏感分类在 %s 状态下不能携带分类条目", scan.State)
		}
		if strings.TrimSpace(scan.Reason) == "" {
			return fmt.Errorf("敏感分类在 %s 状态下必须写明原因", scan.State)
		}
	default:
		return fmt.Errorf("敏感分类状态非法：%q", scan.State)
	}
	for _, item := range scan.Classifications {
		if err := item.Validate(); err != nil {
			return err
		}
		if item.LowConfidence != IsLowConfidence(item.Confidence, scan.Threshold) {
			return fmt.Errorf("列 %s 的低置信度标注与阈值不一致", item.Column)
		}
	}
	if scan.LowConfidenceCount != CountLowConfidence(scan.Classifications) {
		return errors.New("低置信度计数与分类条目不匹配")
	}
	return nil
}

// ---------------------------------------------------------------------------
// 权限变更历史
// ---------------------------------------------------------------------------

// PermissionChangeType 是权限变更类型。
type PermissionChangeType string

const (
	PermissionChangeGrant      PermissionChangeType = "grant"
	PermissionChangeRevoke     PermissionChangeType = "revoke"
	PermissionChangeDeny       PermissionChangeType = "deny"
	PermissionChangeRevokeDeny PermissionChangeType = "revoke-deny"
	PermissionChangeModify     PermissionChangeType = "modify"
)

// PermissionChangeTypes 按授予 → 修改的顺序列出全部变更类型。
func PermissionChangeTypes() []PermissionChangeType {
	return []PermissionChangeType{
		PermissionChangeGrant,
		PermissionChangeRevoke,
		PermissionChangeDeny,
		PermissionChangeRevokeDeny,
		PermissionChangeModify,
	}
}

// Valid 判断变更类型是否属于受支持枚举。
func (t PermissionChangeType) Valid() bool {
	for _, candidate := range PermissionChangeTypes() {
		if candidate == t {
			return true
		}
	}
	return false
}

// PermissionChange 是一条权限变更记录。before / after 是变更前后的权限集合，
// 前后差异由 DiffPermissionChange 计算，界面必须逐项展示新增与移除。
type PermissionChange struct {
	ID          string               `json:"id"`
	ChangedAt   *time.Time           `json:"changedAt"`
	ChangedBy   string               `json:"changedBy"`
	Grantee     Grantee              `json:"grantee"`
	ObjectLevel AccessObjectLevel    `json:"objectLevel"`
	Object      string               `json:"object"`
	Before      []AccessPrivilege    `json:"before"`
	After       []AccessPrivilege    `json:"after"`
	ChangeType  PermissionChangeType `json:"changeType"`
	Reason      string               `json:"reason"`
	Evidence    EvidenceMeta         `json:"evidence"`
}

// Validate 校验权限变更记录。
func (c PermissionChange) Validate() error {
	if strings.TrimSpace(c.ID) == "" {
		return errors.New("权限变更必须带 id")
	}
	if c.ChangedAt == nil {
		return errors.New("权限变更必须带变更时间")
	}
	if strings.TrimSpace(c.ChangedBy) == "" {
		return errors.New("权限变更必须带变更人")
	}
	if err := c.Grantee.Validate(); err != nil {
		return err
	}
	if !c.ObjectLevel.Valid() {
		return fmt.Errorf("权限变更的对象层级非法：%q", c.ObjectLevel)
	}
	if strings.TrimSpace(c.Object) == "" {
		return errors.New("权限变更必须带对象名")
	}
	if !c.ChangeType.Valid() {
		return fmt.Errorf("权限变更类型非法：%q", c.ChangeType)
	}
	if c.Before == nil || c.After == nil {
		return errors.New("权限变更的 before / after 必须是数组而不是 null")
	}
	if strings.TrimSpace(c.Reason) == "" {
		return errors.New("权限变更必须写明原因")
	}
	if !c.Evidence.Valid() {
		return fmt.Errorf("权限变更证据非法：%+v", c.Evidence)
	}
	for _, privilege := range append(append([]AccessPrivilege{}, c.Before...), c.After...) {
		if !privilege.Valid() {
			return fmt.Errorf("权限变更包含非法权限：%q", privilege)
		}
	}
	return nil
}

// PermissionChangeDiff 是一条变更的前后差异。
type PermissionChangeDiff struct {
	Added     []AccessPrivilege `json:"added"`
	Removed   []AccessPrivilege `json:"removed"`
	Unchanged []AccessPrivilege `json:"unchanged"`
}

// DiffPrivilegeSets 计算两个权限集合的差异，结果按权限展示顺序稳定排序。
func DiffPrivilegeSets(before, after []AccessPrivilege) PermissionChangeDiff {
	beforeSet := make(map[AccessPrivilege]bool, len(before))
	afterSet := make(map[AccessPrivilege]bool, len(after))
	for _, privilege := range before {
		beforeSet[privilege] = true
	}
	for _, privilege := range after {
		afterSet[privilege] = true
	}
	diff := PermissionChangeDiff{Added: []AccessPrivilege{}, Removed: []AccessPrivilege{}, Unchanged: []AccessPrivilege{}}
	for _, privilege := range AccessPrivilegesWithAll() {
		inBefore, inAfter := beforeSet[privilege], afterSet[privilege]
		switch {
		case inAfter && !inBefore:
			diff.Added = append(diff.Added, privilege)
		case inBefore && !inAfter:
			diff.Removed = append(diff.Removed, privilege)
		case inBefore && inAfter:
			diff.Unchanged = append(diff.Unchanged, privilege)
		}
	}
	return diff
}

// DiffPermissionChange 计算一条权限变更的前后差异。
func DiffPermissionChange(change PermissionChange) PermissionChangeDiff {
	return DiffPrivilegeSets(change.Before, change.After)
}

// SortPermissionChanges 按变更时间从新到旧排序；时间相同时按 id 稳定排序。
func SortPermissionChanges(changes []PermissionChange) {
	sort.SliceStable(changes, func(i, j int) bool {
		left, right := changes[i], changes[j]
		if (left.ChangedAt == nil) != (right.ChangedAt == nil) {
			return left.ChangedAt != nil
		}
		if left.ChangedAt != nil && !left.ChangedAt.Equal(*right.ChangedAt) {
			return left.ChangedAt.After(*right.ChangedAt)
		}
		return left.ID < right.ID
	})
}

// ---------------------------------------------------------------------------
// 访问记录
// ---------------------------------------------------------------------------

// AccessAction 是访问动作。
type AccessAction string

const (
	AccessActionSelect AccessAction = "select"
	AccessActionExport AccessAction = "export"
)

// AccessActions 列出全部访问动作。
func AccessActions() []AccessAction {
	return []AccessAction{AccessActionSelect, AccessActionExport}
}

// Valid 判断访问动作是否属于受支持枚举。
func (a AccessAction) Valid() bool {
	for _, candidate := range AccessActions() {
		if candidate == a {
			return true
		}
	}
	return false
}

// AccessOutcome 是访问结果。
type AccessOutcome string

const (
	AccessOutcomeAllowed AccessOutcome = "allowed"
	AccessOutcomeDenied  AccessOutcome = "denied"
)

// AccessOutcomes 列出全部访问结果。
func AccessOutcomes() []AccessOutcome {
	return []AccessOutcome{AccessOutcomeAllowed, AccessOutcomeDenied}
}

// Valid 判断访问结果是否属于受支持枚举。
func (o AccessOutcome) Valid() bool {
	for _, candidate := range AccessOutcomes() {
		if candidate == o {
			return true
		}
	}
	return false
}

// AccessRecord 是一次访问审计记录。denied 记录必须写明拒绝原因；
// ResultRows 为空表示结果规模未采集，不能当作 0 行。
type AccessRecord struct {
	ID           string        `json:"id"`
	Actor        string        `json:"actor"`
	ActorRole    string        `json:"actorRole"`
	Object       string        `json:"object"`
	Columns      []string      `json:"columns"`
	AccessedAt   *time.Time    `json:"accessedAt"`
	SourceApp    string        `json:"sourceApp"`
	ResultRows   *int64        `json:"resultRows"`
	Action       AccessAction  `json:"action"`
	Outcome      AccessOutcome `json:"outcome"`
	DenialReason string        `json:"denialReason,omitempty"`
	Evidence     EvidenceMeta  `json:"evidence"`
}

// Validate 校验访问记录：拒绝必须带原因，允许不能携带拒绝原因。
func (r AccessRecord) Validate() error {
	if strings.TrimSpace(r.ID) == "" {
		return errors.New("访问记录必须带 id")
	}
	if strings.TrimSpace(r.Actor) == "" {
		return errors.New("访问记录必须带访问者")
	}
	if strings.TrimSpace(r.Object) == "" {
		return errors.New("访问记录必须带对象名")
	}
	if r.AccessedAt == nil {
		return errors.New("访问记录必须带访问时间")
	}
	if !r.Action.Valid() {
		return fmt.Errorf("访问动作非法：%q", r.Action)
	}
	if !r.Outcome.Valid() {
		return fmt.Errorf("访问结果非法：%q", r.Outcome)
	}
	if r.ResultRows != nil && *r.ResultRows < 0 {
		return errors.New("结果规模不能为负")
	}
	if r.Outcome == AccessOutcomeDenied && strings.TrimSpace(r.DenialReason) == "" {
		return errors.New("denied 访问记录必须写明拒绝原因")
	}
	if r.Outcome == AccessOutcomeAllowed && strings.TrimSpace(r.DenialReason) != "" {
		return errors.New("allowed 访问记录不能携带拒绝原因")
	}
	if !r.Evidence.Valid() {
		return fmt.Errorf("访问记录证据非法：%+v", r.Evidence)
	}
	if r.Columns == nil {
		return errors.New("访问记录的 columns 必须是数组而不是 null")
	}
	return nil
}

// AccessRecordFilter 是访问记录查询条件。Outcome / Action 为空表示不过滤。
type AccessRecordFilter struct {
	Limit   int
	Outcome AccessOutcome
	Action  AccessAction
}

// Validate 校验过滤条件。
func (f AccessRecordFilter) Validate() error {
	if f.Limit < MinAccessRecordsLimit || f.Limit > MaxAccessRecordsLimit {
		return fmt.Errorf("limit 必须在 %d 到 %d 之间", MinAccessRecordsLimit, MaxAccessRecordsLimit)
	}
	if f.Outcome != "" && !f.Outcome.Valid() {
		return fmt.Errorf("outcome 必须是 allowed 或 denied，得到 %q", f.Outcome)
	}
	if f.Action != "" && !f.Action.Valid() {
		return fmt.Errorf("action 必须是 select 或 export，得到 %q", f.Action)
	}
	return nil
}

// FilterAccessRecords 按条件筛选访问记录，并按访问时间从新到旧截断到 limit。
func FilterAccessRecords(records []AccessRecord, filter AccessRecordFilter) []AccessRecord {
	limit := filter.Limit
	if limit <= 0 || limit > MaxAccessRecordsLimit {
		limit = DefaultAccessRecordsLimit
	}
	matched := make([]AccessRecord, 0, len(records))
	for _, record := range records {
		if filter.Outcome != "" && record.Outcome != filter.Outcome {
			continue
		}
		if filter.Action != "" && record.Action != filter.Action {
			continue
		}
		matched = append(matched, record)
	}
	sort.SliceStable(matched, func(i, j int) bool {
		left, right := matched[i], matched[j]
		if (left.AccessedAt == nil) != (right.AccessedAt == nil) {
			return left.AccessedAt != nil
		}
		if left.AccessedAt != nil && !left.AccessedAt.Equal(*right.AccessedAt) {
			return left.AccessedAt.After(*right.AccessedAt)
		}
		return left.ID > right.ID
	})
	if len(matched) > limit {
		matched = matched[:limit]
	}
	return matched
}

// ---------------------------------------------------------------------------
// 凭证与网络边界
// ---------------------------------------------------------------------------

// CredentialType 是凭证类型。
type CredentialType string

const (
	CredentialTypeVended           CredentialType = "vended"
	CredentialTypeStaticSecretRef  CredentialType = "static-secret-ref"
	CredentialTypeWorkloadIdentity CredentialType = "workload-identity"
)

// CredentialTypes 列出全部凭证类型。
func CredentialTypes() []CredentialType {
	return []CredentialType{CredentialTypeVended, CredentialTypeStaticSecretRef, CredentialTypeWorkloadIdentity}
}

// Valid 判断凭证类型是否属于受支持枚举。
func (t CredentialType) Valid() bool {
	for _, candidate := range CredentialTypes() {
		if candidate == t {
			return true
		}
	}
	return false
}

// secretReferencePrefixes 是允许的 Secret 引用前缀。
// 任何明文密钥都不应以这些前缀之外的形态出现在载荷中。
var secretReferencePrefixes = []string{
	"secret://",
	"vault://",
	"k8s://",
	"arn:aws:secretsmanager:",
	"projects/", // GCP Secret Manager resource name
}

// ValidateSecretReference 校验 Secret 引用。
// 只允许引用形式，拒绝空白、等号与明显的明文赋值。
func ValidateSecretReference(ref string) error {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return errors.New("Secret 引用不能为空")
	}
	allowed := false
	for _, prefix := range secretReferencePrefixes {
		if strings.HasPrefix(trimmed, prefix) {
			allowed = true
			break
		}
	}
	if !allowed {
		return fmt.Errorf("Secret 必须使用引用前缀（secret://、vault://、k8s://、arn:aws:secretsmanager: 或 projects/），得到 %q", trimmed)
	}
	if strings.ContainsAny(trimmed, " \t\r\n=") {
		return errors.New("Secret 引用不能包含空白或等号：怀疑是明文密钥而非引用")
	}
	lowered := strings.ToLower(trimmed)
	for _, forbidden := range []string{"password", "passwd", "private_key", "privatekey", "begin rsa", "begin private"} {
		if strings.Contains(lowered, forbidden) {
			return fmt.Errorf("Secret 引用包含疑似明文密钥片段 %q", forbidden)
		}
	}
	return nil
}

// CredentialInfo 描述凭证类型、Secret 引用、轮换与到期信息。
// SecretRef 只能放引用，不能放任何密钥值。
type CredentialInfo struct {
	Type          CredentialType `json:"type"`
	SecretRef     string         `json:"secretRef"`
	LastRotatedAt *time.Time     `json:"lastRotatedAt"`
	ExpiresAt     *time.Time     `json:"expiresAt"`
	RotationOwner string         `json:"rotationOwner"`
	Note          string         `json:"note,omitempty"`
	Evidence      EvidenceMeta   `json:"evidence"`
}

// Validate 校验凭证信息：类型、Secret 引用与证据必须合法。
func (c CredentialInfo) Validate() error {
	if !c.Type.Valid() {
		return fmt.Errorf("凭证类型非法：%q", c.Type)
	}
	if err := ValidateSecretReference(c.SecretRef); err != nil {
		return err
	}
	if !c.Evidence.Valid() {
		return fmt.Errorf("凭证证据非法：%+v", c.Evidence)
	}
	return nil
}

// DefaultCredentialWarningDays 是凭证到期预警窗口（天）。
const DefaultCredentialWarningDays = 14

// CredentialExpiryState 是凭证到期状态。
type CredentialExpiryState string

const (
	CredentialExpiryNoExpiry CredentialExpiryState = "no-expiry"
	CredentialExpiryHealthy  CredentialExpiryState = "healthy"
	CredentialExpirySoon     CredentialExpiryState = "expiring"
	CredentialExpiryExpired  CredentialExpiryState = "expired"
	CredentialExpiryUnknown  CredentialExpiryState = "unknown"
)

// CredentialEvaluation 是凭证到期计算结果。
type CredentialEvaluation struct {
	State           CredentialExpiryState `json:"state"`
	DaysUntilExpiry *int                  `json:"daysUntilExpiry"`
	WarningDays     int                   `json:"warningDays"`
	Expired         bool                  `json:"expired"`
	ExpiringSoon    bool                  `json:"expiringSoon"`
}

// EvaluateCredentialExpiry 计算凭证到期状态与剩余天数。
// 剩余天数向下取整：6 天 20 小时显示为还有 6 天；到期后为负值。
func EvaluateCredentialExpiry(expiresAt *time.Time, now time.Time, warningDays int) CredentialEvaluation {
	if warningDays <= 0 {
		warningDays = DefaultCredentialWarningDays
	}
	evaluation := CredentialEvaluation{State: CredentialExpiryNoExpiry, WarningDays: warningDays}
	if expiresAt == nil {
		return evaluation
	}
	remaining := expiresAt.Sub(now)
	days := int(math.Floor(remaining.Hours() / 24))
	evaluation.DaysUntilExpiry = &days
	if remaining <= 0 {
		evaluation.State = CredentialExpiryExpired
		evaluation.Expired = true
		evaluation.ExpiringSoon = true
		return evaluation
	}
	if days <= warningDays {
		evaluation.State = CredentialExpirySoon
		evaluation.ExpiringSoon = true
		return evaluation
	}
	evaluation.State = CredentialExpiryHealthy
	return evaluation
}

// SourceIPPolicy 是来源 IP 策略。
type SourceIPPolicy string

const (
	SourceIPAllowlist    SourceIPPolicy = "allowlist"
	SourceIPAny          SourceIPPolicy = "any"
	SourceIPNotCollected SourceIPPolicy = "not-collected"
)

// SourceIPPolicies 列出全部来源 IP 策略。
func SourceIPPolicies() []SourceIPPolicy {
	return []SourceIPPolicy{SourceIPAllowlist, SourceIPAny, SourceIPNotCollected}
}

// Valid 判断来源 IP 策略是否属于受支持枚举。
func (p SourceIPPolicy) Valid() bool {
	for _, candidate := range SourceIPPolicies() {
		if candidate == p {
			return true
		}
	}
	return false
}

// NetworkBoundary 描述网络路径与来源 IP 边界。
type NetworkBoundary struct {
	PrivateLink    bool           `json:"privateLink"`
	Proxy          string         `json:"proxy"`
	SourceIPPolicy SourceIPPolicy `json:"sourceIPPolicy"`
	AllowedCIDRs   []string       `json:"allowedCIDRs"`
	Note           string         `json:"note,omitempty"`
	Evidence       EvidenceMeta   `json:"evidence"`
}

// Validate 校验网络边界：CIDR 必须可解析，未采集策略时不能给出允许列表。
func (n NetworkBoundary) Validate() error {
	if !n.SourceIPPolicy.Valid() {
		return fmt.Errorf("来源 IP 策略非法：%q", n.SourceIPPolicy)
	}
	if !n.Evidence.Valid() {
		return fmt.Errorf("网络边界证据非法：%+v", n.Evidence)
	}
	if n.AllowedCIDRs == nil {
		return errors.New("allowedCIDRs 必须是数组而不是 null")
	}
	for _, cidr := range n.AllowedCIDRs {
		if _, _, err := net.ParseCIDR(strings.TrimSpace(cidr)); err != nil {
			return fmt.Errorf("允许 CIDR 非法：%q", cidr)
		}
	}
	if n.SourceIPPolicy == SourceIPNotCollected && len(n.AllowedCIDRs) != 0 {
		return errors.New("来源 IP 策略未采集时不能给出允许 CIDR 列表")
	}
	return nil
}

// NetworkRiskLevel 是网络策略风险等级。
type NetworkRiskLevel string

const (
	NetworkRiskLow     NetworkRiskLevel = "low"
	NetworkRiskMedium  NetworkRiskLevel = "medium"
	NetworkRiskHigh    NetworkRiskLevel = "high"
	NetworkRiskUnknown NetworkRiskLevel = "unknown"
)

// NetworkRisk 是网络策略风险评估结果。
type NetworkRisk struct {
	Level   NetworkRiskLevel `json:"level"`
	Reasons []string         `json:"reasons"`
}

// AssessNetworkRisk 评估网络策略风险。
// 规则：
//   - 来源 IP 策略未采集 / 非法 → unknown（不能当成低风险）；
//   - 来源 IP 任意地址 +2；允许列表为空 +1；未启用私网连接 +1；
//   - 总分 >= 2 → high，1 → medium，0 → low。
func AssessNetworkRisk(boundary NetworkBoundary) NetworkRisk {
	risk := NetworkRisk{Level: NetworkRiskUnknown, Reasons: []string{}}
	if !boundary.SourceIPPolicy.Valid() || boundary.SourceIPPolicy == SourceIPNotCollected {
		risk.Reasons = append(risk.Reasons, "来源 IP 策略未采集：不能据此判断为低风险。")
		if !boundary.PrivateLink {
			risk.Reasons = append(risk.Reasons, "未启用私网连接。")
		}
		return risk
	}
	score := 0
	if boundary.SourceIPPolicy == SourceIPAny {
		score += 2
		risk.Reasons = append(risk.Reasons, "来源 IP 策略为任意地址，未限制访问来源。")
	} else if len(boundary.AllowedCIDRs) == 0 {
		score++
		risk.Reasons = append(risk.Reasons, "来源 IP 策略声明为允许列表，但没有登记任何 CIDR。")
	}
	if !boundary.PrivateLink {
		score++
		risk.Reasons = append(risk.Reasons, "未启用私网连接：访问可能经过公网路径。")
	}
	switch {
	case score >= 2:
		risk.Level = NetworkRiskHigh
	case score == 1:
		risk.Level = NetworkRiskMedium
	default:
		risk.Level = NetworkRiskLow
		if len(risk.Reasons) == 0 {
			risk.Reasons = append(risk.Reasons, "已启用私网连接，且来源 IP 限制在允许 CIDR 内。")
		}
	}
	return risk
}

// ---------------------------------------------------------------------------
// 资产访问聚合
// ---------------------------------------------------------------------------

// AccessSection 是聚合中可独立缺失的分块：collected / empty / not-collected。
type AccessSection[T any] struct {
	State    DataState    `json:"state"`
	Reason   string       `json:"reason,omitempty"`
	Items    []T          `json:"items"`
	Evidence EvidenceMeta `json:"evidence"`
}

// validateAccessSection 校验分块状态与条目的一致性。
func validateAccessSection[T any](name string, section AccessSection[T]) error {
	if !section.Evidence.Valid() {
		return fmt.Errorf("%s 的证据非法：%+v", name, section.Evidence)
	}
	if section.Items == nil {
		return fmt.Errorf("%s 的 items 必须是数组而不是 null", name)
	}
	switch section.State {
	case DataStateCollected:
		if len(section.Items) == 0 {
			return fmt.Errorf("%s 声明 collected 但没有任何条目，请使用 empty", name)
		}
	case DataStateEmpty:
		if len(section.Items) != 0 {
			return fmt.Errorf("%s 声明 empty 却携带条目", name)
		}
	case DataStateNotCollected, DataStatePermissionDenied, DataStateCollectionFailed:
		if len(section.Items) != 0 {
			return fmt.Errorf("%s 在 %s 状态下不能携带条目", name, section.State)
		}
		if strings.TrimSpace(section.Reason) == "" {
			return fmt.Errorf("%s 在 %s 状态下必须写明原因", name, section.State)
		}
	default:
		return fmt.Errorf("%s 的状态非法：%q", name, section.State)
	}
	return nil
}

// AssetAccess 是 GET /api/v1/assets/{id}/access 的单对象载荷。
// 每个分块独立带采集状态与证据；策略区分已强制 / 已声明 / 未配置 / 未采集。
type AssetAccess struct {
	AssetID               string                        `json:"assetId"`
	AssetName             string                        `json:"assetName"`
	EffectiveGrants       AccessSection[EffectiveGrant] `json:"effectiveGrants"`
	Policies              AccessPolicies                `json:"policies"`
	PolicySummary         PolicySummary                 `json:"policySummary"`
	Sensitivity           SensitivityScan               `json:"sensitivity"`
	Credential            CredentialInfo                `json:"credential"`
	NetworkBoundary       NetworkBoundary               `json:"networkBoundary"`
	AccessRecordCount     int                           `json:"accessRecordCount"`
	DeniedRecordCount     int                           `json:"deniedRecordCount"`
	PermissionChangeCount int                           `json:"permissionChangeCount"`
	Note                  string                        `json:"note"`
	Evidence              EvidenceMeta                  `json:"evidence"`
}

// Validate 校验资产访问聚合的自洽性。
func (a AssetAccess) Validate() error {
	if strings.TrimSpace(a.AssetID) == "" || strings.TrimSpace(a.AssetName) == "" {
		return errors.New("资产访问载荷必须带 assetId 与 assetName")
	}
	if !a.Evidence.Valid() {
		return fmt.Errorf("资产访问证据非法：%+v", a.Evidence)
	}
	if err := validateAccessSection("effectiveGrants", a.EffectiveGrants); err != nil {
		return err
	}
	for _, grant := range a.EffectiveGrants.Items {
		if err := grant.Validate(); err != nil {
			return fmt.Errorf("有效权限：%w", err)
		}
	}
	if err := validatePolicyFamily("policies.rowFilters", a.Policies.RowFilters); err != nil {
		return err
	}
	if err := validatePolicyFamily("policies.columnMasks", a.Policies.ColumnMasks); err != nil {
		return err
	}
	if err := validatePolicyFamily("policies.tagPolicies", a.Policies.TagPolicies); err != nil {
		return err
	}
	if err := validatePolicyFamily("policies.projectionRestrictions", a.Policies.ProjectionRestrictions); err != nil {
		return err
	}
	if a.PolicySummary != PolicySummaryFor(a.Policies) {
		return fmt.Errorf("策略汇总与策略族不一致：%+v", a.PolicySummary)
	}
	if err := validateSensitivityScan(a.Sensitivity); err != nil {
		return err
	}
	if err := a.Credential.Validate(); err != nil {
		return fmt.Errorf("凭证：%w", err)
	}
	if err := a.NetworkBoundary.Validate(); err != nil {
		return fmt.Errorf("网络边界：%w", err)
	}
	if a.AccessRecordCount < 0 || a.DeniedRecordCount < 0 || a.PermissionChangeCount < 0 {
		return errors.New("访问记录与权限变更计数不能为负")
	}
	if a.DeniedRecordCount > a.AccessRecordCount {
		return errors.New("拒绝记录数不能大于访问记录总数")
	}
	return nil
}

// ---------------------------------------------------------------------------
// 连接访问摘要：意图 vs 实际生效权限
// ---------------------------------------------------------------------------

// AccessIntent 是连接定义中的访问意图。
type AccessIntent string

const (
	AccessIntentReadOnly   AccessIntent = "read-only"
	AccessIntentReadWrite  AccessIntent = "read-write"
	AccessIntentUnverified AccessIntent = "unverified"
)

// AccessIntents 按只读 → 未验证的顺序列出全部意图。
func AccessIntents() []AccessIntent {
	return []AccessIntent{AccessIntentReadOnly, AccessIntentReadWrite, AccessIntentUnverified}
}

// Valid 判断访问意图是否属于受支持枚举。
func (i AccessIntent) Valid() bool {
	for _, candidate := range AccessIntents() {
		if candidate == i {
			return true
		}
	}
	return false
}

// EffectiveAccessMode 是远端实际生效的访问模式。
// not-collected 表示没有采集到远端授权，不能据此判断只读或读写。
type EffectiveAccessMode string

const (
	EffectiveAccessReadOnly     EffectiveAccessMode = "read-only"
	EffectiveAccessReadWrite    EffectiveAccessMode = "read-write"
	EffectiveAccessNotCollected EffectiveAccessMode = "not-collected"
)

// EffectiveAccessModes 列出全部实际访问模式。
func EffectiveAccessModes() []EffectiveAccessMode {
	return []EffectiveAccessMode{EffectiveAccessReadOnly, EffectiveAccessReadWrite, EffectiveAccessNotCollected}
}

// Valid 判断实际访问模式是否属于受支持枚举。
func (m EffectiveAccessMode) Valid() bool {
	for _, candidate := range EffectiveAccessModes() {
		if candidate == m {
			return true
		}
	}
	return false
}

// AccessConsistency 是访问意图与实际生效权限的一致性判定。
type AccessConsistency string

const (
	AccessConsistent   AccessConsistency = "consistent"
	AccessInconsistent AccessConsistency = "inconsistent"
	AccessUnverified   AccessConsistency = "unverified"
)

// AccessConsistencies 按一致 → 未验证的顺序列出全部判定。
func AccessConsistencies() []AccessConsistency {
	return []AccessConsistency{AccessConsistent, AccessInconsistent, AccessUnverified}
}

// Valid 判断一致性判定是否属于受支持枚举。
func (c AccessConsistency) Valid() bool {
	for _, candidate := range AccessConsistencies() {
		if candidate == c {
			return true
		}
	}
	return false
}

// EffectiveAccess 是连接的远端实际生效权限。
type EffectiveAccess struct {
	Mode     EffectiveAccessMode `json:"mode"`
	Verified bool                `json:"verified"`
	Source   string              `json:"source"`
	Note     string              `json:"note"`
	Grantees []EffectiveGrant    `json:"grantees"`
}

// EffectiveModeFromGrants 由有效权限推导实际访问模式：
// 任一写入权限生效 → read-write；否则有 select → read-only；没有任何授权 → not-collected。
func EffectiveModeFromGrants(grants []EffectiveGrant) EffectiveAccessMode {
	readable := false
	for _, grant := range grants {
		if !grant.Allowed {
			continue
		}
		if grant.Privilege.WriteCapable() {
			return EffectiveAccessReadWrite
		}
		if grant.Privilege == PrivilegeSelect {
			readable = true
		}
	}
	if readable {
		return EffectiveAccessReadOnly
	}
	return EffectiveAccessNotCollected
}

// JudgeAccessConsistency 判定「只读意图」与「实际生效权限」是否一致。
// 无法验证（意图未验证、实际权限未采集、或实际权限未经远端验证）时返回 unverified 与原因。
func JudgeAccessConsistency(intent AccessIntent, effective EffectiveAccess) (AccessConsistency, string) {
	if !intent.Valid() || intent == AccessIntentUnverified {
		return AccessUnverified, "连接只有访问意图（或意图未验证），没有可比较的只读 / 读写声明。"
	}
	if !effective.Mode.Valid() || effective.Mode == EffectiveAccessNotCollected {
		return AccessUnverified, "远端实际生效权限未采集：不能把只读意图当作已强制只读。"
	}
	if !effective.Verified {
		return AccessUnverified, "远端实际生效权限未经验证：意图与授权结果都可能变化，无法判定一致性。"
	}
	switch {
	case intent == AccessIntentReadOnly && effective.Mode == EffectiveAccessReadWrite:
		return AccessInconsistent, "本地意图为只读，但远端实际授予了写入权限：只读意图未在远端强制。"
	case intent == AccessIntentReadWrite && effective.Mode == EffectiveAccessReadOnly:
		return AccessInconsistent, "本地意图为读写，但远端实际只有读取权限：写入会在执行时失败。"
	case intent == AccessIntentReadOnly && effective.Mode == EffectiveAccessReadOnly:
		return AccessConsistent, "本地只读意图与远端实际只读权限一致。"
	case intent == AccessIntentReadWrite && effective.Mode == EffectiveAccessReadWrite:
		return AccessConsistent, "本地读写意图与远端实际读写权限一致。"
	default:
		return AccessUnverified, "意图与实际权限组合无法判定。"
	}
}

// ConnectionAccessSummary 是 GET /api/v1/federation/connections/{id}/access 的载荷。
type ConnectionAccessSummary struct {
	ConnectionID      string            `json:"connectionId"`
	ConnectionName    string            `json:"connectionName"`
	ConnectionKind    string            `json:"connectionKind"`
	Intent            AccessIntent      `json:"intent"`
	IntentNote        string            `json:"intentNote"`
	Effective         EffectiveAccess   `json:"effective"`
	Consistency       AccessConsistency `json:"consistency"`
	ConsistencyReason string            `json:"consistencyReason"`
	Note              string            `json:"note"`
	Evidence          EvidenceMeta      `json:"evidence"`
}

// Validate 校验连接访问摘要：意图、实际权限与一致性判定必须自洽。
func (c ConnectionAccessSummary) Validate() error {
	if strings.TrimSpace(c.ConnectionID) == "" || strings.TrimSpace(c.ConnectionName) == "" {
		return errors.New("连接访问摘要必须带 connectionId 与 connectionName")
	}
	if !oneOf(c.ConnectionKind, "catalog", "fdw") {
		return fmt.Errorf("连接类型非法：%q", c.ConnectionKind)
	}
	if !c.Intent.Valid() {
		return fmt.Errorf("访问意图非法：%q", c.Intent)
	}
	if !c.Effective.Mode.Valid() {
		return fmt.Errorf("实际访问模式非法：%q", c.Effective.Mode)
	}
	if !c.Consistency.Valid() {
		return fmt.Errorf("一致性判定非法：%q", c.Consistency)
	}
	if strings.TrimSpace(c.ConsistencyReason) == "" {
		return errors.New("一致性判定必须写明原因")
	}
	if !c.Evidence.Valid() {
		return fmt.Errorf("连接访问摘要证据非法：%+v", c.Evidence)
	}
	for _, grant := range c.Effective.Grantees {
		if err := grant.Validate(); err != nil {
			return fmt.Errorf("连接有效权限：%w", err)
		}
	}
	if consistency, _ := JudgeAccessConsistency(c.Intent, c.Effective); consistency != c.Consistency {
		return fmt.Errorf("一致性判定与意图 / 实际权限不一致：声明 %q，计算 %q", c.Consistency, consistency)
	}
	return nil
}

// ---------------------------------------------------------------------------
// 查询参数
// ---------------------------------------------------------------------------

const (
	// DefaultAccessRecordsLimit 是访问记录未显式传 limit 时的默认条数。
	DefaultAccessRecordsLimit = 20
	// MinAccessRecordsLimit / MaxAccessRecordsLimit 是 API 允许的 limit 范围。
	MinAccessRecordsLimit = 1
	MaxAccessRecordsLimit = 100
)

// ParseAccessRecordsLimit 解析访问记录 limit；空值取默认值，越界或非整数返回可读原因。
func ParseAccessRecordsLimit(raw string) (int, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return DefaultAccessRecordsLimit, nil
	}
	limit, err := strconv.Atoi(value)
	if err != nil || limit < MinAccessRecordsLimit || limit > MaxAccessRecordsLimit {
		return 0, fmt.Errorf("limit 必须是 %d 到 %d 之间的整数，收到 %q：%w", MinAccessRecordsLimit, MaxAccessRecordsLimit, raw, ErrAccessQueryInvalid)
	}
	return limit, nil
}

// ParseAccessRecordFilter 解析 limit / outcome / action；outcome 与 action 为空表示不过滤。
func ParseAccessRecordFilter(limitRaw, outcomeRaw, actionRaw string) (AccessRecordFilter, error) {
	limit, err := ParseAccessRecordsLimit(limitRaw)
	if err != nil {
		return AccessRecordFilter{}, err
	}
	filter := AccessRecordFilter{Limit: limit}
	if raw := strings.TrimSpace(outcomeRaw); raw != "" {
		outcome := AccessOutcome(raw)
		if !outcome.Valid() {
			return AccessRecordFilter{}, fmt.Errorf("outcome 必须是 allowed 或 denied，收到 %q：%w", raw, ErrAccessQueryInvalid)
		}
		filter.Outcome = outcome
	}
	if raw := strings.TrimSpace(actionRaw); raw != "" {
		action := AccessAction(raw)
		if !action.Valid() {
			return AccessRecordFilter{}, fmt.Errorf("action 必须是 select 或 export，收到 %q：%w", raw, ErrAccessQueryInvalid)
		}
		filter.Action = action
	}
	return filter, nil
}

// ---------------------------------------------------------------------------
// State 查询
// ---------------------------------------------------------------------------

var (
	// ErrAccessAssetUnknown 表示资产不在当前演示目录中（handler 映射为 404 + not-connected）。
	ErrAccessAssetUnknown = errors.New("资产不在当前权限演示目录中")
	// ErrAccessConnectionUnknown 表示连接不在当前联邦演示目录中（handler 映射为 404 + not-connected）。
	ErrAccessConnectionUnknown = errors.New("连接不在当前联邦演示目录中")
	// ErrAccessQueryInvalid 表示访问审计查询参数非法（handler 映射为 400）。
	ErrAccessQueryInvalid = errors.New("权限与访问查询参数无效")
)

// assetAccessDomain 是一张资产的权限演示数据：聚合、访问记录与变更历史。
type assetAccessDomain struct {
	access  AssetAccess
	records []AccessRecord
	changes []PermissionChange
}

// accessAssetExists 判断资产是否在当前演示目录中。
func (s *State) accessAssetExists(id string) bool {
	for _, asset := range s.snapshot.Assets {
		if asset.ID == id {
			return true
		}
	}
	return false
}

// AssetAccessByID 返回单资产权限与访问聚合；未知资产返回 false。
func (s *State) AssetAccessByID(id string) (AssetAccess, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	domain, ok := s.access[strings.TrimSpace(id)]
	if !ok {
		return AssetAccess{}, false
	}
	return cloneAssetAccess(domain.access), true
}

// AssetAccessRecords 返回资产的访问记录集合。
//   - 未知资产返回 ErrAccessAssetUnknown；
//   - 资产存在但访问记录未编排时返回 not-collected；
//   - 已采集但过滤后为空返回 empty，不能把「没有匹配记录」当成「没有访问」。
func (s *State) AssetAccessRecords(id string, filter AccessRecordFilter) (Collection[AccessRecord], error) {
	if err := filter.Validate(); err != nil {
		return Collection[AccessRecord]{}, fmt.Errorf("%w：%v", ErrAccessQueryInvalid, err)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	trimmed := strings.TrimSpace(id)
	if _, ok := s.access[trimmed]; !ok {
		if !s.accessAssetExists(trimmed) {
			return Collection[AccessRecord]{}, fmt.Errorf("%w：%q", ErrAccessAssetUnknown, trimmed)
		}
		return NewMissingCollection[AccessRecord](
			DataStateNotCollected,
			"该资产的访问记录演示数据尚未编排",
			demoAccessEvidence("访问记录 · 未采集"),
		)
	}
	records := FilterAccessRecords(s.access[trimmed].records, filter)
	evidence := demoAccessEvidence("访问记录 · 最近访问审计")
	return NewCollection(records, evidence), nil
}

// AssetPermissionChanges 返回资产的权限变更历史集合。
func (s *State) AssetPermissionChanges(id string) (Collection[PermissionChange], error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	trimmed := strings.TrimSpace(id)
	domain, ok := s.access[trimmed]
	if !ok {
		if !s.accessAssetExists(trimmed) {
			return Collection[PermissionChange]{}, fmt.Errorf("%w：%q", ErrAccessAssetUnknown, trimmed)
		}
		return NewMissingCollection[PermissionChange](
			DataStateNotCollected,
			"该资产的权限变更演示数据尚未编排",
			demoAccessEvidence("权限变更历史 · 未采集"),
		)
	}
	changes := make([]PermissionChange, len(domain.changes))
	copy(changes, domain.changes)
	SortPermissionChanges(changes)
	evidence := demoAccessEvidence("权限变更历史 · 授权与撤销记录")
	return NewCollection(changes, evidence), nil
}

// ConnectionAccessResult 是连接访问摘要的查询结果。
type ConnectionAccessResult struct {
	State   DataState
	Summary ConnectionAccessSummary
	Reason  string
}

// ConnectionAccessByID 按连接 ID 返回访问意图与实际生效权限摘要。
// 未知连接返回 ErrAccessConnectionUnknown；连接存在但未编排时返回 not-collected。
func (s *State) ConnectionAccessByID(connectionID string) (ConnectionAccessResult, error) {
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
		return ConnectionAccessResult{}, fmt.Errorf("%w：%q", ErrAccessConnectionUnknown, id)
	}
	summary, ok := s.connectionAccess[id]
	if !ok {
		return ConnectionAccessResult{State: DataStateNotCollected, Reason: "该连接的实际有效权限演示数据尚未编排"}, nil
	}
	return ConnectionAccessResult{State: DataStateCollected, Summary: cloneConnectionAccessSummary(*summary)}, nil
}

// cloneAssetAccess 深拷贝资产访问聚合，避免调用方修改共享演示状态。
func cloneAssetAccess(in AssetAccess) AssetAccess {
	out := in
	out.EffectiveGrants.Items = cloneEffectiveGrants(in.EffectiveGrants.Items)
	out.Policies.RowFilters = clonePolicyFamily(in.Policies.RowFilters, func(item RowFilterPolicy) RowFilterPolicy {
		item.AppliesTo = append([]string{}, item.AppliesTo...)
		return item
	})
	out.Policies.ColumnMasks = clonePolicyFamily(in.Policies.ColumnMasks, func(item ColumnMaskPolicy) ColumnMaskPolicy {
		item.AppliesTo = append([]string{}, item.AppliesTo...)
		return item
	})
	out.Policies.TagPolicies = clonePolicyFamily(in.Policies.TagPolicies, func(item TagPolicy) TagPolicy {
		item.Privileges = append([]AccessPrivilege{}, item.Privileges...)
		return item
	})
	out.Policies.ProjectionRestrictions = clonePolicyFamily(in.Policies.ProjectionRestrictions, func(item ProjectionRestriction) ProjectionRestriction {
		item.AllowedAggregations = append([]string{}, item.AllowedAggregations...)
		item.AppliesTo = append([]string{}, item.AppliesTo...)
		if item.MaxColumns != nil {
			maxColumns := *item.MaxColumns
			item.MaxColumns = &maxColumns
		}
		return item
	})
	out.Sensitivity.Classifications = make([]SensitiveClassification, len(in.Sensitivity.Classifications))
	for index, item := range in.Sensitivity.Classifications {
		item.LastScannedAt = cloneAccessTime(item.LastScannedAt)
		out.Sensitivity.Classifications[index] = item
	}
	out.Credential.LastRotatedAt = cloneAccessTime(in.Credential.LastRotatedAt)
	out.Credential.ExpiresAt = cloneAccessTime(in.Credential.ExpiresAt)
	out.NetworkBoundary.AllowedCIDRs = append([]string{}, in.NetworkBoundary.AllowedCIDRs...)
	return out
}

func clonePolicyFamily[T any](in PolicyFamily[T], cloneItem func(T) T) PolicyFamily[T] {
	out := in
	out.Items = make([]T, len(in.Items))
	for index, item := range in.Items {
		out.Items[index] = cloneItem(item)
	}
	return out
}

func cloneEffectiveGrants(in []EffectiveGrant) []EffectiveGrant {
	out := make([]EffectiveGrant, len(in))
	for index, grant := range in {
		grant.SourcePath = append([]string{}, grant.SourcePath...)
		sources := make([]GrantOrigin, len(grant.Sources))
		for sourceIndex, origin := range grant.Sources {
			origin.Path = append([]string{}, origin.Path...)
			origin.GrantedAt = cloneAccessTime(origin.GrantedAt)
			sources[sourceIndex] = origin
		}
		grant.Sources = sources
		grant.GrantedAt = cloneAccessTime(grant.GrantedAt)
		out[index] = grant
	}
	return out
}

func cloneConnectionAccessSummary(in ConnectionAccessSummary) ConnectionAccessSummary {
	out := in
	out.Effective.Grantees = cloneEffectiveGrants(in.Effective.Grantees)
	return out
}

// ---------------------------------------------------------------------------
// 演示数据
// ---------------------------------------------------------------------------

// demoAccessEvidence 构造权限演示证据：来源固定为内置权限演示数据，
// 观测时间为空，isEstimate=true。
func demoAccessEvidence(window string) EvidenceMeta {
	return DemoEvidence(
		"内置权限演示数据",
		window,
		WithRetention("仅在演示环境有效"),
	)
}

func accessTime(now time.Time, offset time.Duration) *time.Time {
	at := now.Add(offset).UTC()
	return &at
}

func accessInt64(value int64) *int64 { return &value }
func accessInt(value int) *int       { return &value }

func accessGrantee(granteeType GranteeType, name string) Grantee {
	return Grantee{Type: granteeType, Name: name}
}

// demoAccessDomains 为 5 张演示资产编排互不相同的权限形态：
//   - orders：策略齐备且敏感列有行列策略；
//   - events：已确认没有任何策略（not-configured）；
//   - inventory：外部目录表，策略未采集（not-collected）；
//   - payment：存在明文风险（凭证即将到期、来源 IP 策略宽松、有 denied 访问）；
//   - customer：只有低置信度自动分类，且没有任何策略。
func demoAccessDomains(assets []Asset, now time.Time) map[string]*assetAccessDomain {
	builders := map[string]func(time.Time) *assetAccessDomain{
		"orders":    demoOrdersAccessDomain,
		"events":    demoEventsAccessDomain,
		"inventory": demoInventoryAccessDomain,
		"payment":   demoPaymentAccessDomain,
		"customer":  demoCustomerAccessDomain,
	}
	domains := make(map[string]*assetAccessDomain, len(assets))
	for _, asset := range assets {
		builder, ok := builders[asset.ID]
		if !ok {
			continue
		}
		domain := builder(now)
		domain.access.AssetID = asset.ID
		domain.access.AssetName = asset.Name
		domain.access.AccessRecordCount = len(domain.records)
		denied := 0
		for _, record := range domain.records {
			if record.Outcome == AccessOutcomeDenied {
				denied++
			}
		}
		domain.access.DeniedRecordCount = denied
		domain.access.PermissionChangeCount = len(domain.changes)
		domains[asset.ID] = domain
	}
	return domains
}

// demoOrdersAccessDomain 策略齐备：行过滤、列脱敏、标签策略与投影限制全部强制。
func demoOrdersAccessDomain(now time.Time) *assetAccessDomain {
	evidence := func(window string) EvidenceMeta { return demoAccessEvidence(window) }
	directives := []GrantDirective{
		{Grantee: accessGrantee(GranteeGroup, "trade-analysts"), ObjectLevel: AccessLevelTable, Object: "lakeview.ods.fact_orders", Privilege: PrivilegeSelect, Source: GrantSourceGroup, GrantedBy: "李明（交易数据域负责人）", GrantedAt: accessTime(now, -120*24*time.Hour), Note: "分析组按仓库范围只读。"},
		{Grantee: accessGrantee(GranteeGroup, "trade-analysts"), ObjectLevel: AccessLevelColumn, Object: "lakeview.ods.fact_orders.customer_id", Privilege: PrivilegeSelect, Source: GrantSourceGroup, GrantedBy: "李明（交易数据域负责人）", GrantedAt: accessTime(now, -120*24*time.Hour)},
		{Grantee: accessGrantee(GranteeGroup, "pii-readers"), ObjectLevel: AccessLevelColumn, Object: "lakeview.ods.fact_orders.customer_id", Privilege: PrivilegeSelect, Source: GrantSourceTagPolicy, Tag: "pii", GrantedBy: "合规平台 · 标签策略", GrantedAt: accessTime(now, -45*24*time.Hour), Note: "pii 标签策略下发，仅允许脱敏查询。"},
		{Grantee: accessGrantee(GranteeRole, "data-analyst"), ObjectLevel: AccessLevelSchema, Object: "lakeview.ods", Privilege: PrivilegeSelect, Source: GrantSourceRole, GrantedBy: "数据平台 · 角色管理", GrantedAt: accessTime(now, -200*24*time.Hour)},
		{Grantee: accessGrantee(GranteeRole, "data-analyst"), ObjectLevel: AccessLevelColumn, Object: "lakeview.ods.fact_orders.customer_id", Privilege: PrivilegeSelect, Deny: true, Source: GrantSourceRole, GrantedBy: "合规平台 · 显式拒绝", GrantedAt: accessTime(now, -6*24*time.Hour), Note: "列级显式 DENY：覆盖组与标签策略的 allow。"},
		{Grantee: accessGrantee(GranteeRole, "finance-writer"), ObjectLevel: AccessLevelTable, Object: "lakeview.ods.fact_orders", Privilege: PrivilegeInsert, Source: GrantSourceRole, GrantedBy: "林可（财务域数据管家）", GrantedAt: accessTime(now, -90*24*time.Hour)},
		{Grantee: accessGrantee(GranteeRole, "finance-writer"), ObjectLevel: AccessLevelTable, Object: "lakeview.ods.fact_orders", Privilege: PrivilegeUpdate, Source: GrantSourceRole, GrantedBy: "林可（财务域数据管家）", GrantedAt: accessTime(now, -90*24*time.Hour)},
		{Grantee: accessGrantee(GranteeRole, "finance-writer"), ObjectLevel: AccessLevelTable, Object: "lakeview.ods.fact_orders", Privilege: PrivilegeDelete, Source: GrantSourceRole, GrantedBy: "林可（财务域数据管家）", GrantedAt: accessTime(now, -90*24*time.Hour)},
		{Grantee: accessGrantee(GranteeServiceAccount, "svc-reconciliation"), ObjectLevel: AccessLevelTable, Object: "lakeview.ods.fact_orders", Privilege: PrivilegeDelete, Deny: true, Source: GrantSourceDirect, GrantedBy: "李明（交易数据域负责人）", GrantedAt: accessTime(now, -24*time.Hour), Note: "直接 DENY 覆盖角色允许的 delete。"},
	}
	grants := append(
		ResolveEffectiveGrants(AccessSubject{Grantee: accessGrantee(GranteeUser, "zhang.wei"), MemberOf: []Grantee{accessGrantee(GranteeGroup, "trade-analysts"), accessGrantee(GranteeRole, "data-analyst"), accessGrantee(GranteeGroup, "pii-readers")}}, directives),
		ResolveEffectiveGrants(AccessSubject{Grantee: accessGrantee(GranteeServiceAccount, "svc-reconciliation"), MemberOf: []Grantee{accessGrantee(GranteeRole, "finance-writer")}}, directives)...,
	)
	grants = append(grants, ResolveEffectiveGrants(AccessSubject{Grantee: accessGrantee(GranteeGroup, "trade-analysts"), MemberOf: []Grantee{accessGrantee(GranteeRole, "data-analyst")}}, directives)...)
	sortEffectiveGrants(grants)

	classifications, threshold := ApplySensitivityThreshold([]SensitiveClassification{
		{Column: "customer_id", Tag: SensitivePII, Source: ClassificationManual, Confidence: 0.99, LastScannedAt: accessTime(now, -2*24*time.Hour), Note: "客户主键，人工确认属于个人信息。"},
		{Column: "payload", Tag: SensitiveFinancial, Source: ClassificationAutomatedScanner, Confidence: 0.86, LastScannedAt: accessTime(now, -2*24*time.Hour), Note: "订单明细结构包含金额字段。"},
		{Column: "event_time", Tag: SensitiveContact, Source: ClassificationInheritedFromLineage, Confidence: 0.71, LastScannedAt: accessTime(now, -3*24*time.Hour), Note: "来自上游交易库，沿血缘继承的弱分类。"},
	}, DefaultSensitivityThreshold)

	policies := AccessPolicies{
		RowFilters: newConfiguredPolicyFamily([]RowFilterPolicy{
			{Name: "analyst-warehouse-scope", Expression: "warehouse_id IN (SELECT warehouse_id FROM lakeview.ods.allowed_warehouses WHERE analyst = current_user())", Scope: "表级 SELECT · trade-analysts 组", AppliesTo: []string{"group:trade-analysts"}, Enabled: true, Enforced: true, Note: "分析组只能看到授权仓库的订单。"},
			{Name: "finance-7d-window", Expression: "event_time >= current_date - INTERVAL '7' DAY", Scope: "表级 SELECT · 财务对账角色", AppliesTo: []string{"role:finance-reader"}, Enabled: true, Enforced: true, Note: "财务角色只允许最近 7 天窗口。"},
		}, evidence("行过滤策略 · orders")),
		ColumnMasks: newConfiguredPolicyFamily([]ColumnMaskPolicy{
			{Name: "customer-id-partial", Column: "customer_id", Masking: MaskingPartial, AppliesTo: []string{"group:trade-analysts", "role:data-analyst"}, Enabled: true, Enforced: true, Note: "保留前 3 位，其余以 * 代替；导出同样生效。"},
		}, evidence("列脱敏策略 · orders")),
		TagPolicies: newConfiguredPolicyFamily([]TagPolicy{
			{Name: "pii-mask-analysts", Tag: "pii", Effect: TagEffectMask, AppliesTo: "tag:pii", Privileges: []AccessPrivilege{PrivilegeSelect}, Enabled: true, Enforced: true, Note: "pii 标签列一律脱敏后返回。"},
			{Name: "financial-row-scope", Tag: "financial", Effect: TagEffectRowFilter, AppliesTo: "tag:financial", Privileges: []AccessPrivilege{PrivilegeSelect}, Enabled: true, Enforced: true, Note: "财务标签列只能聚合并限定时间窗口。"},
		}, evidence("标签策略 · orders")),
		ProjectionRestrictions: newConfiguredPolicyFamily([]ProjectionRestriction{
			{Name: "bi-max-3-columns", Restriction: "SELECT * 被拒绝；单次查询最多投影 3 列", MaxColumns: accessInt(3), AllowedAggregations: []string{"count", "sum"}, AppliesTo: []string{"group:bi-readers"}, Enabled: true, Enforced: true, Note: "BI 只读组必须显式列投影。"},
			{Name: "finance-amount-aggregation", Restriction: "payload.total_amount 只允许聚合，不允许原值投影", AllowedAggregations: []string{"sum", "avg"}, AppliesTo: []string{"role:finance-reader"}, Enabled: true, Enforced: true, Note: "金额字段禁止逐行导出。"},
		}, evidence("投影与聚合限制 · orders")),
	}

	return &assetAccessDomain{
		access: AssetAccess{
			EffectiveGrants: AccessSection[EffectiveGrant]{State: DataStateCollected, Items: grants, Evidence: evidence("有效权限 · orders")},
			Policies:        policies,
			PolicySummary:   PolicySummaryFor(policies),
			Sensitivity: SensitivityScan{
				State:              DataStateCollected,
				Threshold:          threshold,
				Classifications:    classifications,
				LowConfidenceCount: CountLowConfidence(classifications),
				Note:               "分类包含人工确认、自动扫描与血缘继承三种来源；customer_id 有完整行列策略覆盖。",
				Evidence:           evidence("敏感分类 · orders"),
			},
			Credential: CredentialInfo{
				Type:          CredentialTypeVended,
				SecretRef:     "secret://lakeview/orders/catalog-vending",
				LastRotatedAt: accessTime(now, -1*time.Hour),
				ExpiresAt:     accessTime(now, 2*time.Hour),
				RotationOwner: "数据平台 · 凭证服务",
				Note:          "短时凭证由 Catalog 换发，不保存长期密钥。",
				Evidence:      evidence("凭证信息 · orders"),
			},
			NetworkBoundary: NetworkBoundary{
				PrivateLink:    true,
				Proxy:          "",
				SourceIPPolicy: SourceIPAllowlist,
				AllowedCIDRs:   []string{"10.42.0.0/16", "10.43.8.0/24", "10.44.0.0/16"},
				Note:           "经私网连接访问，来源限制在分析集群与调度集群网段。",
				Evidence:       evidence("网络边界 · orders"),
			},
			Note:     "orders 是策略齐备形态：四类策略全部强制，敏感列有行过滤与脱敏覆盖。",
			Evidence: evidence("权限与访问 · orders"),
		},
		records: demoOrdersRecords(now),
		changes: demoOrdersChanges(now),
	}
}

func demoOrdersRecords(now time.Time) []AccessRecord {
	evidence := func(window string) EvidenceMeta { return demoAccessEvidence(window) }
	return []AccessRecord{
		{ID: "ar-orders-01", Actor: "zhang.wei", ActorRole: "data-analyst", Object: "lakeview.ods.fact_orders", Columns: []string{"order_id", "event_time", "warehouse_id"}, AccessedAt: accessTime(now, -2*time.Hour), SourceApp: "经营分析看板 orders_daily", ResultRows: accessInt64(12840), Action: AccessActionSelect, Outcome: AccessOutcomeAllowed, Evidence: evidence("访问记录 · orders 分析看板")},
		{ID: "ar-orders-02", Actor: "svc-reconciliation", ActorRole: "finance-writer", Object: "lakeview.ods.fact_orders", Columns: []string{"order_id", "payload"}, AccessedAt: accessTime(now, -3*time.Hour), SourceApp: "财务对账作业 reconcile_orders", ResultRows: accessInt64(4800), Action: AccessActionSelect, Outcome: AccessOutcomeAllowed, Evidence: evidence("访问记录 · orders 财务对账")},
		{ID: "ar-orders-03", Actor: "intern.lu", ActorRole: "data-analyst", Object: "lakeview.ods.fact_orders", Columns: []string{"order_id", "customer_id"}, AccessedAt: accessTime(now, -5*time.Hour), SourceApp: "Ad-hoc SQL", Action: AccessActionSelect, Outcome: AccessOutcomeDenied, DenialReason: "缺少 trade-analysts 组成员资格，且 customer_id 列被角色级显式 DENY 覆盖。", Evidence: evidence("访问记录 · orders 拒绝")},
		{ID: "ar-orders-04", Actor: "li.ming", ActorRole: "trade-owner", Object: "lakeview.ods.fact_orders", Columns: []string{"order_id", "event_time"}, AccessedAt: accessTime(now, -26*time.Hour), SourceApp: "数据导出控制台", ResultRows: accessInt64(200000), Action: AccessActionExport, Outcome: AccessOutcomeAllowed, Evidence: evidence("访问记录 · orders 导出")},
		{ID: "ar-orders-05", Actor: "bi_reader", ActorRole: "bi-reader", Object: "lakeview.ods.fact_orders", Columns: []string{"order_id", "warehouse_id"}, AccessedAt: accessTime(now, -30*time.Hour), SourceApp: "BI 查询引擎", ResultRows: accessInt64(5120), Action: AccessActionSelect, Outcome: AccessOutcomeAllowed, Evidence: evidence("访问记录 · orders BI")},
		{ID: "ar-orders-06", Actor: "growth.analyst", ActorRole: "growth-analyst", Object: "lakeview.ods.fact_orders", Columns: []string{"order_id", "customer_id"}, AccessedAt: accessTime(now, -32*time.Hour), SourceApp: "数据导出控制台", Action: AccessActionExport, Outcome: AccessOutcomeDenied, DenialReason: "pii 标签策略禁止导出：customer_id 只允许脱敏查询，不允许原值导出。", Evidence: evidence("访问记录 · orders 导出拒绝")},
	}
}

func demoOrdersChanges(now time.Time) []PermissionChange {
	evidence := func(window string) EvidenceMeta { return demoAccessEvidence(window) }
	return []PermissionChange{
		{ID: "pc-orders-01", ChangedAt: accessTime(now, -120*24*time.Hour), ChangedBy: "李明（交易数据域负责人）", Grantee: accessGrantee(GranteeGroup, "trade-analysts"), ObjectLevel: AccessLevelTable, Object: "lakeview.ods.fact_orders", Before: []AccessPrivilege{}, After: []AccessPrivilege{PrivilegeSelect}, ChangeType: PermissionChangeGrant, Reason: "新分析组接入经营分析看板，授予表级只读。", Evidence: evidence("权限变更 · orders 授权")},
		{ID: "pc-orders-02", ChangedAt: accessTime(now, -6*24*time.Hour), ChangedBy: "合规平台 · 显式拒绝", Grantee: accessGrantee(GranteeRole, "data-analyst"), ObjectLevel: AccessLevelColumn, Object: "lakeview.ods.fact_orders.customer_id", Before: []AccessPrivilege{PrivilegeSelect}, After: []AccessPrivilege{}, ChangeType: PermissionChangeDeny, Reason: "引入列级显式 DENY：覆盖组与 pii 标签策略允许的查询。", Evidence: evidence("权限变更 · orders DENY")},
		{ID: "pc-orders-03", ChangedAt: accessTime(now, -24*time.Hour), ChangedBy: "李明（交易数据域负责人）", Grantee: accessGrantee(GranteeServiceAccount, "svc-reconciliation"), ObjectLevel: AccessLevelTable, Object: "lakeview.ods.fact_orders", Before: []AccessPrivilege{PrivilegeDelete}, After: []AccessPrivilege{}, ChangeType: PermissionChangeRevoke, Reason: "对账服务账号不再需要删除权限，撤销 delete。", Evidence: evidence("权限变更 · orders 撤销")},
	}
}

// demoEventsAccessDomain 已确认没有任何策略：四类策略全部 not-configured。
func demoEventsAccessDomain(now time.Time) *assetAccessDomain {
	evidence := func(window string) EvidenceMeta { return demoAccessEvidence(window) }
	directives := []GrantDirective{
		{Grantee: accessGrantee(GranteeGroup, "growth-analysts"), ObjectLevel: AccessLevelTable, Object: "lakeview.dwd.user_events", Privilege: PrivilegeSelect, Source: GrantSourceGroup, GrantedBy: "陈然（用户增长域负责人）", GrantedAt: accessTime(now, -60*24*time.Hour)},
		{Grantee: accessGrantee(GranteeRole, "data-analyst"), ObjectLevel: AccessLevelSchema, Object: "lakeview.dwd", Privilege: PrivilegeSelect, Source: GrantSourceRole, GrantedBy: "数据平台 · 角色管理", GrantedAt: accessTime(now, -180*24*time.Hour)},
		{Grantee: accessGrantee(GranteeRole, "growth-analyst"), ObjectLevel: AccessLevelTable, Object: "lakeview.dwd.user_events", Privilege: PrivilegeInsert, Source: GrantSourceRole, GrantedBy: "陈然（用户增长域负责人）", GrantedAt: accessTime(now, -60*24*time.Hour)},
	}
	grants := append(
		ResolveEffectiveGrants(AccessSubject{Grantee: accessGrantee(GranteeUser, "chen.ran"), MemberOf: []Grantee{accessGrantee(GranteeGroup, "growth-analysts"), accessGrantee(GranteeRole, "data-analyst")}}, directives),
		ResolveEffectiveGrants(AccessSubject{Grantee: accessGrantee(GranteeServiceAccount, "svc-growth-backfill"), MemberOf: []Grantee{accessGrantee(GranteeRole, "growth-analyst")}}, directives)...,
	)
	sortEffectiveGrants(grants)
	classifications, threshold := ApplySensitivityThreshold([]SensitiveClassification{
		{Column: "user_id", Tag: SensitivePII, Source: ClassificationAutomatedScanner, Confidence: 0.94, LastScannedAt: accessTime(now, -3*24*time.Hour), Note: "匿名用户标识，自动扫描高置信度。"},
		{Column: "page_url", Tag: SensitiveContact, Source: ClassificationAutomatedScanner, Confidence: 0.72, LastScannedAt: accessTime(now, -3*24*time.Hour), Note: "URL 可能包含联系信息参数。"},
		{Column: "device", Tag: SensitiveContact, Source: ClassificationInheritedFromLineage, Confidence: 0.81, LastScannedAt: accessTime(now, -4*24*time.Hour), Note: "设备信息沿血缘继承分类。"},
		{Column: "properties", Tag: SensitivePII, Source: ClassificationAutomatedScanner, Confidence: 0.74, LastScannedAt: accessTime(now, -3*24*time.Hour), Note: "自定义属性可能包含用户标识。"},
	}, DefaultSensitivityThreshold)
	notConfigured := func(window string) EvidenceMeta { return evidence(window) }
	policies := AccessPolicies{
		RowFilters:             newNotConfiguredPolicyFamily[RowFilterPolicy]("该资产未配置任何行过滤策略：这是已确认的未配置，不是采集失败。", notConfigured("行过滤策略 · events 未配置")),
		ColumnMasks:            newNotConfiguredPolicyFamily[ColumnMaskPolicy]("该资产未配置任何列脱敏策略：user_id 仍以原值返回。", notConfigured("列脱敏策略 · events 未配置")),
		TagPolicies:            newNotConfiguredPolicyFamily[TagPolicy]("该资产没有标签策略（ABAC）映射：敏感标签目前只用于分类，未驱动访问控制。", notConfigured("标签策略 · events 未配置")),
		ProjectionRestrictions: newNotConfiguredPolicyFamily[ProjectionRestriction]("该资产未配置投影或聚合限制：允许 SELECT *。", notConfigured("投影与聚合限制 · events 未配置")),
	}
	return &assetAccessDomain{
		access: AssetAccess{
			EffectiveGrants: AccessSection[EffectiveGrant]{State: DataStateCollected, Items: grants, Evidence: evidence("有效权限 · events")},
			Policies:        policies,
			PolicySummary:   PolicySummaryFor(policies),
			Sensitivity: SensitivityScan{
				State:              DataStateCollected,
				Threshold:          threshold,
				Classifications:    classifications,
				LowConfidenceCount: CountLowConfidence(classifications),
				Note:               "已扫描到敏感列，但没有任何策略覆盖：分类事实不等于访问控制已经生效。",
				Evidence:           evidence("敏感分类 · events"),
			},
			Credential: CredentialInfo{
				Type:          CredentialTypeWorkloadIdentity,
				SecretRef:     "k8s://lakeview/events/ingest-sa",
				LastRotatedAt: accessTime(now, -30*24*time.Hour),
				RotationOwner: "增长平台 · 埋点治理组",
				Note:          "工作负载身份不保存长期密钥；短期令牌由平台自动换发。",
				Evidence:      evidence("凭证信息 · events"),
			},
			NetworkBoundary: NetworkBoundary{
				PrivateLink:    false,
				Proxy:          "envoy.internal:3128",
				SourceIPPolicy: SourceIPAllowlist,
				AllowedCIDRs:   []string{"10.42.0.0/16", "10.45.12.0/24"},
				Note:           "通过企业代理出网，未启用私网连接；依赖来源 IP 允许列表收敛风险。",
				Evidence:       evidence("网络边界 · events"),
			},
			Note:     "events 是「已确认无策略」形态：敏感分类存在，但四类策略均为未配置。",
			Evidence: evidence("权限与访问 · events"),
		},
		records: demoEventsRecords(now),
		changes: demoEventsChanges(now),
	}
}

func demoEventsRecords(now time.Time) []AccessRecord {
	evidence := func(window string) EvidenceMeta { return demoAccessEvidence(window) }
	return []AccessRecord{
		{ID: "ar-events-01", Actor: "chen.ran", ActorRole: "data-analyst", Object: "lakeview.dwd.user_events", Columns: []string{"event_id", "event_time", "user_id"}, AccessedAt: accessTime(now, -40*time.Minute), SourceApp: "增长漏斗看板 funnel_daily", ResultRows: accessInt64(96000), Action: AccessActionSelect, Outcome: AccessOutcomeAllowed, Evidence: evidence("访问记录 · events 看板")},
		{ID: "ar-events-02", Actor: "growth.analyst", ActorRole: "growth-analyst", Object: "lakeview.dwd.user_events", Columns: []string{"event_id", "user_id"}, AccessedAt: accessTime(now, -2*time.Hour), SourceApp: "数据导出控制台", ResultRows: accessInt64(5000), Action: AccessActionExport, Outcome: AccessOutcomeAllowed, Evidence: evidence("访问记录 · events 导出")},
		{ID: "ar-events-03", Actor: "intern.lu", ActorRole: "intern", Object: "lakeview.dwd.user_events", Columns: []string{"user_id", "page_url"}, AccessedAt: accessTime(now, -6*time.Hour), SourceApp: "Ad-hoc SQL", Action: AccessActionSelect, Outcome: AccessOutcomeDenied, DenialReason: "角色 intern 未被授予 dwd 层查询权限。", Evidence: evidence("访问记录 · events 拒绝")},
		{ID: "ar-events-04", Actor: "svc-growth-backfill", ActorRole: "growth-analyst", Object: "lakeview.dwd.user_events", Columns: []string{"user_id", "properties"}, AccessedAt: accessTime(now, -8*time.Hour), SourceApp: "推荐特征回填 rec_backfill", ResultRows: accessInt64(300000), Action: AccessActionSelect, Outcome: AccessOutcomeAllowed, Evidence: evidence("访问记录 · events 回填")},
	}
}

func demoEventsChanges(now time.Time) []PermissionChange {
	evidence := func(window string) EvidenceMeta { return demoAccessEvidence(window) }
	return []PermissionChange{
		{ID: "pc-events-01", ChangedAt: accessTime(now, -60*24*time.Hour), ChangedBy: "陈然（用户增长域负责人）", Grantee: accessGrantee(GranteeGroup, "growth-analysts"), ObjectLevel: AccessLevelTable, Object: "lakeview.dwd.user_events", Before: []AccessPrivilege{}, After: []AccessPrivilege{PrivilegeSelect}, ChangeType: PermissionChangeGrant, Reason: "增长分析组接入漏斗看板，授予表级只读。", Evidence: evidence("权限变更 · events 授权")},
		{ID: "pc-events-02", ChangedAt: accessTime(now, -14*24*time.Hour), ChangedBy: "陈然（用户增长域负责人）", Grantee: accessGrantee(GranteeUser, "former.analyst"), ObjectLevel: AccessLevelTable, Object: "lakeview.dwd.user_events", Before: []AccessPrivilege{PrivilegeSelect}, After: []AccessPrivilege{}, ChangeType: PermissionChangeRevoke, Reason: "成员转岗，撤销其个人表级只读授权。", Evidence: evidence("权限变更 · events 撤销")},
	}
}

// demoInventoryAccessDomain 外部目录表：策略与分类均未采集，远端授权清单不可见。
func demoInventoryAccessDomain(now time.Time) *assetAccessDomain {
	evidence := func(window string) EvidenceMeta { return demoAccessEvidence(window) }
	notCollected := func(window string) EvidenceMeta { return evidence(window) }
	policies := AccessPolicies{
		RowFilters:             newNotCollectedPolicyFamily[RowFilterPolicy]("该外部目录表的行过滤策略尚未采集：远端 Catalog 未提供策略导出。", notCollected("行过滤策略 · inventory 未采集")),
		ColumnMasks:            newNotCollectedPolicyFamily[ColumnMaskPolicy]("该外部目录表的列脱敏策略尚未采集：不能据此判断没有脱敏。", notCollected("列脱敏策略 · inventory 未采集")),
		TagPolicies:            newNotCollectedPolicyFamily[TagPolicy]("该外部目录表的标签策略尚未采集：本地只有只读引用，没有策略清单。", notCollected("标签策略 · inventory 未采集")),
		ProjectionRestrictions: newNotCollectedPolicyFamily[ProjectionRestriction]("该外部目录表的投影限制尚未采集：远端未返回策略结果。", notCollected("投影与聚合限制 · inventory 未采集")),
	}
	return &assetAccessDomain{
		access: AssetAccess{
			EffectiveGrants: AccessSection[EffectiveGrant]{
				State:    DataStateNotCollected,
				Reason:   "外部 Iceberg REST 目录的远端授权清单尚未采集：本地只保存只读引用，无法列出实际生效权限。",
				Items:    []EffectiveGrant{},
				Evidence: evidence("有效权限 · inventory 未采集"),
			},
			Policies:      policies,
			PolicySummary: PolicySummaryFor(policies),
			Sensitivity: SensitivityScan{
				State:              DataStateNotCollected,
				Reason:             "尚未扫描外部目录表字段：没有分类结果，不能当作没有敏感列。",
				Threshold:          DefaultSensitivityThreshold,
				Classifications:    []SensitiveClassification{},
				LowConfidenceCount: 0,
				Evidence:           evidence("敏感分类 · inventory 未采集"),
			},
			Credential: CredentialInfo{
				Type:          CredentialTypeWorkloadIdentity,
				SecretRef:     "arn:aws:secretsmanager:us-east-1:2210:secret:lakeview/inventory/reader",
				LastRotatedAt: accessTime(now, -20*24*time.Hour),
				ExpiresAt:     accessTime(now, 25*24*time.Hour),
				RotationOwner: "供应链数据服务组",
				Note:          "跨账户只读凭证引用；Secret 值不在 LakeView 中保存。",
				Evidence:      evidence("凭证信息 · inventory"),
			},
			NetworkBoundary: NetworkBoundary{
				PrivateLink:    true,
				Proxy:          "",
				SourceIPPolicy: SourceIPAllowlist,
				AllowedCIDRs:   []string{"10.60.0.0/16"},
				Note:           "经私网连接访问外部账户，来源限制在供应链数据服务网段。",
				Evidence:       evidence("网络边界 · inventory"),
			},
			Note:     "inventory 是「策略未采集」形态：未采集不等于未配置，也不等于没有风险。",
			Evidence: evidence("权限与访问 · inventory"),
		},
		records: demoInventoryRecords(now),
		changes: []PermissionChange{},
	}
}

func demoInventoryRecords(now time.Time) []AccessRecord {
	evidence := func(window string) EvidenceMeta { return demoAccessEvidence(window) }
	return []AccessRecord{
		{ID: "ar-inventory-01", Actor: "svc-supply", ActorRole: "external-catalog-reader", Object: "lakeview.dwd.inventory_snapshot", Columns: []string{"sku_id", "warehouse_id", "on_hand", "reserved"}, AccessedAt: accessTime(now, -1*time.Hour), SourceApp: "库存健康看板 inventory_health", ResultRows: accessInt64(28600), Action: AccessActionSelect, Outcome: AccessOutcomeAllowed, Evidence: evidence("访问记录 · inventory 看板")},
		{ID: "ar-inventory-02", Actor: "zhou.hang", ActorRole: "supply-owner", Object: "lakeview.dwd.inventory_snapshot", Columns: []string{"sku_id", "on_hand"}, AccessedAt: accessTime(now, -4*time.Hour), SourceApp: "Ad-hoc SQL", Action: AccessActionSelect, Outcome: AccessOutcomeDenied, DenialReason: "远端 Catalog 返回 403：当前映射角色缺少 SELECT，本地目录无法代替远端授权。", Evidence: evidence("访问记录 · inventory 拒绝")},
	}
}

// demoPaymentAccessDomain 明文风险形态：凭证即将到期、来源 IP 策略宽松、有 denied 访问。
func demoPaymentAccessDomain(now time.Time) *assetAccessDomain {
	evidence := func(window string) EvidenceMeta { return demoAccessEvidence(window) }
	directives := []GrantDirective{
		{Grantee: accessGrantee(GranteeRole, "finance-reader"), ObjectLevel: AccessLevelTable, Object: "lakeview.dws.payment_wide", Privilege: PrivilegeSelect, Source: GrantSourceRole, GrantedBy: "何清（财务数据域负责人）", GrantedAt: accessTime(now, -90*24*time.Hour)},
		{Grantee: accessGrantee(GranteeGroup, "finance-analysts"), ObjectLevel: AccessLevelColumn, Object: "lakeview.dws.payment_wide.amount", Privilege: PrivilegeSelect, Source: GrantSourceGroup, GrantedBy: "何清（财务数据域负责人）", GrantedAt: accessTime(now, -90*24*time.Hour)},
		{Grantee: accessGrantee(GranteeServiceAccount, "settlement_api"), ObjectLevel: AccessLevelTable, Object: "lakeview.dws.payment_wide", Privilege: PrivilegeSelect, Source: GrantSourceDirect, GrantedBy: "林可（财务域数据管家）", GrantedAt: accessTime(now, -30*24*time.Hour)},
		{Grantee: accessGrantee(GranteeServiceAccount, "settlement_api"), ObjectLevel: AccessLevelTable, Object: "lakeview.dws.payment_wide", Privilege: PrivilegeUpdate, Deny: true, Source: GrantSourceDirect, GrantedBy: "合规平台 · 显式拒绝", GrantedAt: accessTime(now, -3*24*time.Hour), Note: "服务账号不得更新清算宽表。"},
	}
	grants := ResolveEffectiveGrants(
		AccessSubject{Grantee: accessGrantee(GranteeUser, "he.qing"), MemberOf: []Grantee{accessGrantee(GranteeRole, "finance-reader"), accessGrantee(GranteeGroup, "finance-analysts")}},
		directives,
	)
	grants = append(grants, ResolveEffectiveGrants(
		AccessSubject{Grantee: accessGrantee(GranteeServiceAccount, "settlement_api")},
		directives,
	)...)
	sortEffectiveGrants(grants)
	classifications, threshold := ApplySensitivityThreshold([]SensitiveClassification{
		{Column: "amount", Tag: SensitiveFinancial, Source: ClassificationManual, Confidence: 0.99, LastScannedAt: accessTime(now, -1*24*time.Hour), Note: "清算金额，人工确认财务敏感。"},
		{Column: "channel", Tag: SensitiveFinancial, Source: ClassificationAutomatedScanner, Confidence: 0.82, LastScannedAt: accessTime(now, -1*24*time.Hour), Note: "渠道信息用于成本归集。"},
		{Column: "payment_id", Tag: SensitiveContact, Source: ClassificationInheritedFromLineage, Confidence: 0.73, LastScannedAt: accessTime(now, -2*24*time.Hour), Note: "支付单号沿上游血缘继承。"},
	}, DefaultSensitivityThreshold)
	policies := AccessPolicies{
		RowFilters: newConfiguredPolicyFamily([]RowFilterPolicy{
			{Name: "finance-channel-scope", Expression: "channel IN ('wechat_pay', 'alipay', 'unionpay')", Scope: "表级 SELECT · 财务分析组", AppliesTo: []string{"group:finance-analysts"}, Enabled: true, Enforced: true, Note: "只允许已接入对账的支付渠道。"},
		}, evidence("行过滤策略 · payment")),
		ColumnMasks: newConfiguredPolicyFamily([]ColumnMaskPolicy{
			{Name: "amount-hash", Column: "amount", Masking: MaskingHash, AppliesTo: []string{"role:finance-reader"}, Enabled: true, Enforced: false, Note: "策略已声明，但远端 StarRocks 外部 Catalog 未启用脱敏：当前仅声明、未强制。"},
		}, evidence("列脱敏策略 · payment")),
		TagPolicies: newConfiguredPolicyFamily([]TagPolicy{
			{Name: "financial-deny-export", Tag: "financial", Effect: TagEffectDeny, AppliesTo: "tag:financial", Privileges: []AccessPrivilege{PrivilegeSelect}, Enabled: true, Enforced: true, Note: "财务标签列禁止通过导出通道读取原值。"},
		}, evidence("标签策略 · payment")),
		ProjectionRestrictions: newNotConfiguredPolicyFamily[ProjectionRestriction]("该资产未配置投影或聚合限制：允许对金额列做原值投影。", evidence("投影与聚合限制 · payment 未配置")),
	}
	return &assetAccessDomain{
		access: AssetAccess{
			EffectiveGrants: AccessSection[EffectiveGrant]{State: DataStateCollected, Items: grants, Evidence: evidence("有效权限 · payment")},
			Policies:        policies,
			PolicySummary:   PolicySummaryFor(policies),
			Sensitivity: SensitivityScan{
				State:              DataStateCollected,
				Threshold:          threshold,
				Classifications:    classifications,
				LowConfidenceCount: CountLowConfidence(classifications),
				Note:               "amount 属于财务敏感列，但列脱敏策略尚未真正强制。",
				Evidence:           evidence("敏感分类 · payment"),
			},
			Credential: CredentialInfo{
				Type:          CredentialTypeStaticSecretRef,
				SecretRef:     "vault://kv/lakeview/payment/starrocks-reader",
				LastRotatedAt: accessTime(now, -95*24*time.Hour),
				ExpiresAt:     accessTime(now, 6*24*time.Hour),
				RotationOwner: "",
				Note:          "静态密钥引用：6 天后到期且没有登记轮换责任人，需要立即补齐。",
				Evidence:      evidence("凭证信息 · payment"),
			},
			NetworkBoundary: NetworkBoundary{
				PrivateLink:    false,
				Proxy:          "",
				SourceIPPolicy: SourceIPAny,
				AllowedCIDRs:   []string{},
				Note:           "来源 IP 策略为任意地址，且未启用私网连接：任何人都可以尝试从公网访问。",
				Evidence:       evidence("网络边界 · payment"),
			},
			Note:     "payment 是明文风险形态：凭证 6 天后到期、来源 IP 任意、且存在被拒绝的导出访问记录。",
			Evidence: evidence("权限与访问 · payment"),
		},
		records: demoPaymentRecords(now),
		changes: demoPaymentChanges(now),
	}
}

func demoPaymentRecords(now time.Time) []AccessRecord {
	evidence := func(window string) EvidenceMeta { return demoAccessEvidence(window) }
	return []AccessRecord{
		{ID: "ar-payment-01", Actor: "he.qing", ActorRole: "finance-reader", Object: "lakeview.dws.payment_wide", Columns: []string{"payment_id", "settled_at", "amount", "currency"}, AccessedAt: accessTime(now, -20*time.Minute), SourceApp: "财务月结报表 finance_close", ResultRows: accessInt64(126800), Action: AccessActionSelect, Outcome: AccessOutcomeAllowed, Evidence: evidence("访问记录 · payment 月结")},
		{ID: "ar-payment-02", Actor: "settlement_api", ActorRole: "settlement-service", Object: "lakeview.dws.payment_wide", Columns: []string{"payment_id", "amount"}, AccessedAt: accessTime(now, -1*time.Hour), SourceApp: "结算对账服务 settlement_api", Action: AccessActionExport, Outcome: AccessOutcomeDenied, DenialReason: "导出被拒绝：amount 列脱敏策略未强制执行，导出通道禁止明文金额。", Evidence: evidence("访问记录 · payment 导出拒绝")},
		{ID: "ar-payment-03", Actor: "cost_engine", ActorRole: "cost-analyst", Object: "lakeview.dws.payment_wide", Columns: []string{"channel", "currency", "amount"}, AccessedAt: accessTime(now, -3*time.Hour), SourceApp: "成本归集宽表 cost_wide", ResultRows: accessInt64(8640), Action: AccessActionSelect, Outcome: AccessOutcomeAllowed, Evidence: evidence("访问记录 · payment 成本")},
		{ID: "ar-payment-04", Actor: "contractor.wu", ActorRole: "external-contractor", Object: "lakeview.dws.payment_wide", Columns: []string{"payment_id", "amount"}, AccessedAt: accessTime(now, -9*time.Hour), SourceApp: "Ad-hoc SQL", Action: AccessActionSelect, Outcome: AccessOutcomeDenied, DenialReason: "外部承包商角色未被授予财务敏感列访问权限。", Evidence: evidence("访问记录 · payment 拒绝")},
	}
}

func demoPaymentChanges(now time.Time) []PermissionChange {
	evidence := func(window string) EvidenceMeta { return demoAccessEvidence(window) }
	return []PermissionChange{
		{ID: "pc-payment-01", ChangedAt: accessTime(now, -90*24*time.Hour), ChangedBy: "何清（财务数据域负责人）", Grantee: accessGrantee(GranteeRole, "finance-reader"), ObjectLevel: AccessLevelTable, Object: "lakeview.dws.payment_wide", Before: []AccessPrivilege{}, After: []AccessPrivilege{PrivilegeSelect}, ChangeType: PermissionChangeGrant, Reason: "财务分析角色接入清结算宽表，授予表级只读。", Evidence: evidence("权限变更 · payment 授权")},
		{ID: "pc-payment-02", ChangedAt: accessTime(now, -20*24*time.Hour), ChangedBy: "合规平台 · 显式拒绝", Grantee: accessGrantee(GranteeUser, "contractor.wu"), ObjectLevel: AccessLevelColumn, Object: "lakeview.dws.payment_wide.amount", Before: []AccessPrivilege{PrivilegeSelect}, After: []AccessPrivilege{}, ChangeType: PermissionChangeDeny, Reason: "外部承包商访问财务敏感列，追加显式 DENY。", Evidence: evidence("权限变更 · payment DENY")},
		{ID: "pc-payment-03", ChangedAt: accessTime(now, -10*24*time.Hour), ChangedBy: "林可（财务域数据管家）", Grantee: accessGrantee(GranteeGroup, "finance-analysts"), ObjectLevel: AccessLevelTable, Object: "lakeview.dws.payment_wide", Before: []AccessPrivilege{PrivilegeInsert}, After: []AccessPrivilege{}, ChangeType: PermissionChangeRevoke, Reason: "分析组不再通过手工写入修订清算数据，撤销 insert。", Evidence: evidence("权限变更 · payment 撤销")},
	}
}

// demoCustomerAccessDomain 只有低置信度自动分类，且没有任何策略。
func demoCustomerAccessDomain(now time.Time) *assetAccessDomain {
	evidence := func(window string) EvidenceMeta { return demoAccessEvidence(window) }
	directives := []GrantDirective{
		{Grantee: accessGrantee(GranteeGroup, "crm-viewers"), ObjectLevel: AccessLevelSchema, Object: "lakeview.ads", Privilege: PrivilegeSelect, Source: GrantSourceGroup, GrantedBy: "顾言（客户域数据管家）", GrantedAt: accessTime(now, -300*24*time.Hour)},
		{Grantee: accessGrantee(GranteeUser, "gu.yan"), ObjectLevel: AccessLevelTable, Object: "lakeview.ads.customer_360", Privilege: PrivilegeSelect, Source: GrantSourceDirect, GrantedBy: "沈悦（客户数据域负责人）", GrantedAt: accessTime(now, -300*24*time.Hour)},
		{Grantee: accessGrantee(GranteeUser, "former.crm"), ObjectLevel: AccessLevelColumn, Object: "lakeview.ads.customer_360.tags", Privilege: PrivilegeSelect, Deny: true, Source: GrantSourceDirect, GrantedBy: "合规平台 · 显式拒绝", GrantedAt: accessTime(now, -5*24*time.Hour), Note: "成员转岗后追加直接 DENY。"},
	}
	grants := append(
		ResolveEffectiveGrants(AccessSubject{Grantee: accessGrantee(GranteeUser, "gu.yan"), MemberOf: []Grantee{accessGrantee(GranteeGroup, "crm-viewers")}}, directives),
		ResolveEffectiveGrants(AccessSubject{Grantee: accessGrantee(GranteeGroup, "crm-viewers")}, directives)...,
	)
	sortEffectiveGrants(grants)
	classifications, threshold := ApplySensitivityThreshold([]SensitiveClassification{
		{Column: "customer_id", Tag: SensitivePII, Source: ClassificationAutomatedScanner, Confidence: 0.61, LastScannedAt: accessTime(now, -7*24*time.Hour), Note: "自动扫描置信度低于阈值，未人工复核。"},
		{Column: "membership_tier", Tag: SensitivePII, Source: ClassificationAutomatedScanner, Confidence: 0.67, LastScannedAt: accessTime(now, -7*24*time.Hour), Note: "自动扫描置信度低于阈值，未人工复核。"},
		{Column: "lifetime_value", Tag: SensitiveFinancial, Source: ClassificationAutomatedScanner, Confidence: 0.58, LastScannedAt: accessTime(now, -7*24*time.Hour), Note: "自动扫描置信度低于阈值，未人工复核。"},
		{Column: "tags", Tag: SensitiveContact, Source: ClassificationAutomatedScanner, Confidence: 0.49, LastScannedAt: accessTime(now, -7*24*time.Hour), Note: "自动扫描置信度低于阈值，未人工复核。"},
	}, DefaultSensitivityThreshold)
	policies := AccessPolicies{
		RowFilters:             newNotConfiguredPolicyFamily[RowFilterPolicy]("该资产未配置任何行过滤策略：这是已确认的未配置，不是采集失败。", evidence("行过滤策略 · customer 未配置")),
		ColumnMasks:            newNotConfiguredPolicyFamily[ColumnMaskPolicy]("该资产未配置任何列脱敏策略：lifetime_value 仍以原值返回。", evidence("列脱敏策略 · customer 未配置")),
		TagPolicies:            newNotConfiguredPolicyFamily[TagPolicy]("该资产没有标签策略（ABAC）映射：低置信度分类没有驱动任何访问控制。", evidence("标签策略 · customer 未配置")),
		ProjectionRestrictions: newNotConfiguredPolicyFamily[ProjectionRestriction]("该资产未配置投影或聚合限制：允许 SELECT *。", evidence("投影与聚合限制 · customer 未配置")),
	}
	return &assetAccessDomain{
		access: AssetAccess{
			EffectiveGrants: AccessSection[EffectiveGrant]{State: DataStateCollected, Items: grants, Evidence: evidence("有效权限 · customer")},
			Policies:        policies,
			PolicySummary:   PolicySummaryFor(policies),
			Sensitivity: SensitivityScan{
				State:              DataStateCollected,
				Threshold:          threshold,
				Classifications:    classifications,
				LowConfidenceCount: CountLowConfidence(classifications),
				Note:               "全部 4 条分类都是低于阈值的自动扫描建议，不能当作确定结论；且没有任何策略覆盖。",
				Evidence:           evidence("敏感分类 · customer"),
			},
			Credential: CredentialInfo{
				Type:          CredentialTypeVended,
				SecretRef:     "secret://lakeview/customer/viewer",
				LastRotatedAt: accessTime(now, -2*24*time.Hour),
				ExpiresAt:     accessTime(now, 1*time.Hour),
				RotationOwner: "CRM 数据组",
				Note:          "短时凭证由 Catalog 换发。",
				Evidence:      evidence("凭证信息 · customer"),
			},
			NetworkBoundary: NetworkBoundary{
				PrivateLink:    true,
				Proxy:          "",
				SourceIPPolicy: SourceIPAllowlist,
				AllowedCIDRs:   []string{"10.42.0.0/16"},
				Note:           "经私网连接访问，来源限制在分析集群网段。",
				Evidence:       evidence("网络边界 · customer"),
			},
			Note:     "customer 是低置信度自动分类形态：全部为建议，且四类策略均未配置。",
			Evidence: evidence("权限与访问 · customer"),
		},
		records: demoCustomerRecords(now),
		changes: demoCustomerChanges(now),
	}
}

func demoCustomerRecords(now time.Time) []AccessRecord {
	evidence := func(window string) EvidenceMeta { return demoAccessEvidence(window) }
	return []AccessRecord{
		{ID: "ar-customer-01", Actor: "gu.yan", ActorRole: "crm-steward", Object: "lakeview.ads.customer_360", Columns: []string{"customer_id", "membership_tier"}, AccessedAt: accessTime(now, -30*time.Minute), SourceApp: "CRM 客户视图", ResultRows: accessInt64(8426), Action: AccessActionSelect, Outcome: AccessOutcomeAllowed, Evidence: evidence("访问记录 · customer 视图")},
		{ID: "ar-customer-02", Actor: "campaign.bot", ActorRole: "marketing-automation", Object: "lakeview.ads.customer_360", Columns: []string{"customer_id", "lifetime_value", "tags"}, AccessedAt: accessTime(now, -2*time.Hour), SourceApp: "营销自动化任务", Action: AccessActionSelect, Outcome: AccessOutcomeDenied, DenialReason: "已弃用视图只允许迁移期只读访问：服务账号未登记在迁移白名单。", Evidence: evidence("访问记录 · customer 拒绝")},
	}
}

func demoCustomerChanges(now time.Time) []PermissionChange {
	evidence := func(window string) EvidenceMeta { return demoAccessEvidence(window) }
	return []PermissionChange{
		{ID: "pc-customer-01", ChangedAt: accessTime(now, -5*24*time.Hour), ChangedBy: "合规平台 · 显式拒绝", Grantee: accessGrantee(GranteeUser, "former.crm"), ObjectLevel: AccessLevelColumn, Object: "lakeview.ads.customer_360.tags", Before: []AccessPrivilege{PrivilegeSelect}, After: []AccessPrivilege{}, ChangeType: PermissionChangeDeny, Reason: "成员转岗后追加列级显式 DENY。", Evidence: evidence("权限变更 · customer DENY")},
	}
}

// demoConnectionAccess 为既有三个演示连接编排意图与实际权限：
//   - lakeview-iceberg-config：只有部署定义，实际权限未采集 → unverified；
//   - glue-orders-demo：只读意图，但远端实际授予写入 → inconsistent；
//   - pg-orders-demo：只读意图与远端只读权限一致 → consistent。
func demoConnectionAccess(workspace FederationWorkspace, now time.Time) map[string]*ConnectionAccessSummary {
	summaries := make(map[string]*ConnectionAccessSummary, len(workspace.Connections))
	for _, connection := range workspace.Connections {
		intent := AccessIntent(strings.TrimSpace(connection.Access))
		if !intent.Valid() {
			intent = AccessIntentUnverified
		}
		summary := ConnectionAccessSummary{
			ConnectionID:   connection.ID,
			ConnectionName: connection.Name,
			ConnectionKind: connection.Kind,
			Intent:         intent,
			IntentNote:     "意图来自本地连接定义，只代表希望采用的访问方式，不代表远端已强制。",
			Note:           "演示数据只编排权限结论，不代表已连接真实远端授权系统。",
			Evidence:       demoAccessEvidence("连接实际有效权限 · " + connection.Name),
		}
		switch connection.ID {
		case "glue-orders-demo":
			grants := ResolveEffectiveGrants(
				AccessSubject{Grantee: accessGrantee(GranteeServiceAccount, "glue-crawler-role")},
				[]GrantDirective{
					{Grantee: accessGrantee(GranteeServiceAccount, "glue-crawler-role"), ObjectLevel: AccessLevelTable, Object: "orders.public.orders", Privilege: PrivilegeSelect, Source: GrantSourceDirect, GrantedBy: "交易数据域（远端 Glue 角色）", GrantedAt: accessTime(now, -30*24*time.Hour)},
					{Grantee: accessGrantee(GranteeServiceAccount, "glue-crawler-role"), ObjectLevel: AccessLevelTable, Object: "orders.public.orders", Privilege: PrivilegeInsert, Source: GrantSourceDirect, GrantedBy: "交易数据域（远端 Glue 角色）", GrantedAt: accessTime(now, -7*24*time.Hour), Note: "远端角色仍带 INSERT：本地只读意图未在远端强制。"},
				},
			)
			summary.Effective = EffectiveAccess{
				Mode:     EffectiveModeFromGrants(grants),
				Verified: true,
				Source:   "远端 Glue 角色与存储桶策略（演示授权清单）",
				Note:     "远端授权清单显示该角色同时拥有 SELECT 与 INSERT，只读意图没有在远端强制。",
				Grantees: grants,
			}
		case "pg-orders-demo":
			grants := ResolveEffectiveGrants(
				AccessSubject{Grantee: accessGrantee(GranteeServiceAccount, "fdw_user_mapping")},
				[]GrantDirective{
					{Grantee: accessGrantee(GranteeServiceAccount, "fdw_user_mapping"), ObjectLevel: AccessLevelTable, Object: "public.orders", Privilege: PrivilegeSelect, Source: GrantSourceDirect, GrantedBy: "交易平台组（远端 PostgreSQL 角色）", GrantedAt: accessTime(now, -120*24*time.Hour)},
					{Grantee: accessGrantee(GranteeServiceAccount, "fdw_user_mapping"), ObjectLevel: AccessLevelTable, Object: "public.customers", Privilege: PrivilegeSelect, Source: GrantSourceDirect, GrantedBy: "交易平台组（远端 PostgreSQL 角色）", GrantedAt: accessTime(now, -120*24*time.Hour)},
				},
			)
			summary.Effective = EffectiveAccess{
				Mode:     EffectiveModeFromGrants(grants),
				Verified: true,
				Source:   "远端 PostgreSQL 用户映射授权（演示授权清单）",
				Note:     "远端角色只授予 SELECT，与本地只读意图一致。",
				Grantees: grants,
			}
		case "lakeview-iceberg-config":
			summary.Effective = EffectiveAccess{
				Mode:     EffectiveAccessNotCollected,
				Verified: false,
				Source:   "",
				Note:     "只有部署定义：控制面没有执行远端授权发现，无法判断实际生效权限。",
				Grantees: []EffectiveGrant{},
			}
		default:
			continue
		}
		summary.Consistency, summary.ConsistencyReason = JudgeAccessConsistency(summary.Intent, summary.Effective)
		summaries[connection.ID] = &summary
	}
	return summaries
}
