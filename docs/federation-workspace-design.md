# LakeView 连接与联邦工作区设计规范

状态：已实现并完成端到端验收；边界与验收口径见文末记录

适用范围：外部 Catalog、FDW/DBLink、接入方案、元数据映射与联邦查询

技术边界：React 19 + TypeScript + CSS + Three.js + Go 控制面；沿用 Helios / Eclipse 双主题

## 1. 设计评审

### Summary

本工作区只承担一个任务：**让人分清远端定义、本地映射与实际查询，并能从差异直接抵达可核查证据。** 签名元素是“同步膜”——左侧为远端定义，右侧为本地映射，中间按发现、Schema、快照或查询阶段展示关系，而不是再复制一套星球或连接器卡片。

Web 控制台采用 Apple 的可访问性、材料、层级、反馈和 AI 透明原则，不照搬原生导航。普通内容使用不透明标准材料；玻璃只用于导航、浮动控制和模态层。

### Critical

- **不能把演示遥测当成真实远端状态。** 每条连接、健康检查和查询样本必须携带 `origin`：`demo`、`configuration` 或 `runtime`。本轮只有前两类和本地规则规划器；没有 `runtime` 数据时明确显示“未采集”。
  - 依据：`generative-ai.md › Transparency`：“Set clear expectations about what your AI-powered feature can and can’t do.”
  - 实现：演示数据在连接清单、场景、检查器和 X-Ray 中重复标识；规则规划器明确“不调用模型、不发送输入、未连接外部系统”。
- **三维不能成为唯一信息通道。** 所有映射、错误、状态和动作必须有等价 DOM 清单与键盘路径。
  - 依据：`accessibility.md › Vision`：“Convey information with more than color alone.”；`accessibility.md › Mobility`：“Offer alternatives to gestures.”
  - 实现：Three.js 标签是可聚焦按钮；下方对象映射表提供同样选择和详情；状态同时使用文字、线型与图标。
- **Intent 不得自动执行外部变更。** 生成、保存和执行是三个不同状态；保存方案只写控制面快照，不访问远端。
  - 依据：`generative-ai.md › Inputs`：“Consider consequences and get permission before performing irreversible or potentially problematic tasks.”
  - 实现：先生成可编辑计划，再经用户明确点击“保存待执行方案”；可删除本地方案；SQL 中不填写真实密码。

### Improvements

- **High — 连接健康不能只有一个绿点。** 分为可达性、元数据发现、对象映射、快照刷新和查询五个平面；不适用显示“不适用”，未知显示“未采集”。
- **High — 引用、按需查询和持续同步必须采用不同连线。** Catalog 用细线/虚线，FDW 仅在实际查询证据中出现双向阶段，Flink 继续使用已有实时光路。
- **Medium — 高密度信息优先使用列表。** 依据 `lists-and-tables.md › Best practices`：“Prefer displaying text in a list or table.” 三维用于关系，表格用于比较和复核。
- **Medium — 反馈靠近操作。** 依据 `feedback.md › Best practices`：“Consider integrating status feedback into your interface.” 映射错误、凭证边界和保存结果都在当前上下文显示，不使用连续弹窗。

### Craft notes

大胆只花在同步膜和双界空间关系上。连接清单、健康检查、SQL、映射表和计划步骤保持安静；不增加第二套品牌色，不使用无信息粒子、循环扫描或多个渐变主按钮。

字体继续使用现有系统正文与等宽数据字体，依据 `typography.md › Conveying hierarchy` 通过字重、尺寸和颜色建立层级，不引入展示字体。正文 14px，表格和工具栏 12–13px，区块标题 18–20px，页面标题 29–30px；新增 CSS 不出现低于 12px 的文字。

### What works

保留 Helios 太阳系、Eclipse 原貌、统一 SSE 快照、标准内容材料、命令面板、链路证据、URL 恢复和二维降级路径。新页面复用这些基础，不复制业务状态。

### Platform notes

桌面是指针与键盘工作区；窄屏是同一对象模型的单列表达，不删除健康、证据或计划步骤。布局按可用宽度响应，遵循 `layout.md › Adaptability`：“Keep functionality the same as size classes change.” 触屏关键目标至少 44px；200% 文本缩放允许换行、堆叠和纵向滚动。

---

## 2. 调研转化

| 调研依据 | 转化为实现 |
| --- | --- |
| Databricks Connection / Foreign Catalog / 权限 / Query Profile / 分层血缘 | 连接与本地映射分离；查询下推成为 X-Ray 阶段；映射默认只展开当前连接 |
| Snowflake Link / Table Creation / Table Refresh 独立可观测性 | 五平面健康模型、对象级错误、最近快照和证据来源 |
| Starburst Catalog 与 Cluster 分离、只读标记、审计与指标页签 | Catalog 不作为运行集群；能力、Owner、访问模式进入检查器 |
| Dremio 允许范围、Metadata / Reflection / Privileges 分离 | 显示同步范围与策略；没有策略数据时显示未采集，不伪造默认刷新时间 |
| Fabric Shortcut / Mirroring / Replication 意图分流 | Intent 先选择“外部目录引用”或“按需联邦查询”，不混入 Flink 持续同步 |
| Supabase FDW 安全边界 | 检查器显示访问模式与敏感字段复核；不把只读意图宣称为远端已强制执行 |

官方来源沿用调研中的 Databricks、Snowflake、Starburst、Dremio、Microsoft Fabric 与 Supabase 文档；本规范不把产品截图当成可实现远程协议的证据。

---

## 3. 信息架构与对象模型

### 3.1 页面位置

主导航新增“连接与联邦”，位于“数据链路”之后、“湖仓资产”之前。命令面板可抵达页面；连接选择写入 URL `federation` 参数，刷新和分享可恢复。

### 3.2 对象关系

```text
FederationConnection
  ├─ origin / kind / provider / access / owner
  ├─ HealthCheck[]       可达 · 发现 · 映射 · 刷新 · 查询
  ├─ Mapping[]           远端对象 ↔ 本地对象
  │    └─ synced / drifted / error / pending / unverified
  └─ QueryEvidence?      SQL + Stage[] + origin + totals

FederationPlan
  ├─ 用户意图与结构化配置
  ├─ 本地规则生成的步骤、风险和 SQL 模板
  └─ ready / saved       从不表示远端已创建或已验证
```

Catalog、FDW/DBLink 与 Pipeline 不互相继承。运行服务的 CPU/内存不得复制到连接或定义型对象。

### 3.3 初始数据语义

- `glue-orders-demo`：完整 Catalog 交互演示，所有健康、映射和快照均为 `demo`。
- `pg-orders-demo`：FDW 与 X-Ray 录制演示，所有执行数值均为 `demo`。
- `lakeview-iceberg-config`：来自项目部署文件的对象定义，来源为 `configuration`；没有远端发现结果时保持 `unverified`。
- 新接入方案：由本地规则生成并保存到 Go 控制面快照；不会新增“已连接”对象。

---

## 4. 视觉系统

### 4.1 语义色与实测对比度

| 角色 | Helios | 对白色 | Eclipse | 对 `#0d171e` |
| --- | --- | --- | --- | --- |
| 远端定义 | `#326fa8` | 5.28:1 | `#7fc8ff` | 10.02:1 |
| 本地映射 | `#6754c7` | 5.72:1 | `#c0b4ff` | 9.68:1 |
| 对齐/同步 | `#167d6a` | 5.03:1 | `#73f1d1` | 13.15:1 |
| 主文字 | `#17233b` | 对 `#f7f9fd` 14.87:1 | `#d5e1e3` | 13.56:1 |
| 警告 | 既有 `#a86110` | 既有 AA 令牌 | 既有 `#ffb77b` | 既有语义 |
| 错误 | 既有 `#c44454` | 既有 AA 令牌 | 既有错误令牌 | 既有语义 |

颜色只辅助身份和状态。远端使用晶体/圆形，本地使用方形，映射状态还使用实线、斜纹、断线及文字。

### 4.2 材料

- 内容：连接清单、健康卡、映射表、X-Ray 阶段表、SQL、计划步骤均为 `var(--content-surface)` 或 `var(--content-raised)`。
- 功能：顶部导航、Mirror 工具栏、Intent 对话框可沿用玻璃；减少透明度时切换不透明表面。
- 场景：使用低亮网格和局部光场，不在文字后堆叠透明玻璃。

依据 `liquid-glass.md › The two layers`：内容层不使用 Liquid Glass，功能层才使用。

### 4.3 动效

Mirror 默认按需渲染，可旋转和缩放，不自动旋转。切换映射只强调相关曲线与节点。X-Ray 只有用户点击“播放演示”后按阶段推进；减少动态效果时立即展示全部阶段。依据 `motion.md › Best practices`，动效必须可取消、不能成为唯一信息载体。

---

## 5. 布局

### 5.1 宽屏

```text
页面标题 / 证据范围说明                         生成接入方案
连接摘要：全部 · Catalog · FDW · 待处理 · 已保存方案
┌──────────────┬──────────────────────────────────┬──────────────────┐
│ 连接清单     │ Mirror 工具栏：发现 / Schema / 快照 │ 连接检查器       │
│ 搜索与筛选   │                                  │ 五平面健康       │
│ DEMO / CONFIG│ 远端晶体  ──── 同步膜 ────  本地方块 │ 能力与访问边界   │
│              │                                  │ 快照或 X-Ray 入口│
│              ├──────────────────────────────────┤                  │
│              │ 对象映射表 / 选中差异详情           │                  │
└──────────────┴──────────────────────────────────┴──────────────────┘
已保存接入方案：步骤 · 风险 · SQL · 删除
```

### 5.2 中屏

连接清单变为横向可滚动选择带；Mirror 与检查器上下排列。对象清单始终保留。

### 5.3 紧凑屏

```text
标题与主操作
摘要横向滚动
连接选择带
Mirror / 二维映射切换
同步膜层选择
对象映射卡（远端 → 本地，状态与差异）
连接健康与动作
已保存方案
```

X-Ray 替换中央工作区但保留当前连接；返回 Mirror 不丢失选择。Intent 使用原生 `<dialog>`，窄屏全屏，焦点锁定和 Escape 关闭沿用 `useModalDialog`。

---

## 6. 核心交互

### 6.1 Mirror

1. 选择连接后恢复其选中映射与健康上下文。
2. 发现、Schema、快照三个膜层只改变关系证据，不伪造不同指标。
3. 点击三维节点、三维标签或映射表行，均选择同一 `mappingId`。
4. 选中项显示远端类型、本地类型、Snapshot、差异和证据来源。
5. WebGL 不可用时自动显示二维映射；用户也可主动切换。

### 6.2 Intent 本地规则规划器

1. 描述目标；提供 Iceberg Catalog、PostgreSQL FDW、Oracle DBLink 示例。
2. 规则只提取显式关键词；结构化表单始终可修改。名称、端点、数据库动态校验，密码不预填也不进入计划请求。
3. 生成计划包含：准备、连接定义、映射复核、权限边界、验证步骤；敏感字段只标记“需要人工复核”，不声称自动识别。
4. 用户审阅 SQL 与风险后保存；结果明确为“待执行”，并可通过删除方案撤销本地保存。

### 6.3 X-Ray

1. 仅对带查询证据的连接开放；没有证据时显示空状态。
2. SQL、来源、总耗时与阶段耗时同时展示；阶段合计必须可复算。
3. 播放只改变当前阶段高亮，不生成新样本。
4. 阶段支持点击和键盘选择；下方表格完整列出位置、耗时、行数、字节数和说明。
5. 估算与实测采用不同来源标签；本轮演示不声称实时执行。

---

## 7. 工程结构

```text
internal/control/
  federation.go            演示/配置模型、计划校验和 SQL 生成
  federation_test.go       来源语义、计划验证、快照深拷贝与 API
  types.go                 Federation 与 Snapshot 类型
  state.go                 初始化、保存/删除方案、克隆
  handler.go               POST/DELETE /api/v1/federation/plans

web/src/
  federation.ts            筛选、统计、映射与查询合计纯函数
  federationPlanner.ts     意图关键词和客户端动态校验
  components/federation/
    FederationPage.tsx     页面状态与连接清单
    MirrorScene.tsx        懒加载 Three.js 双界场景
    MirrorWorkspace.tsx    工具栏、二维映射、检查器
    IntentPlanner.tsx      原生对话框与计划流程
    QueryXray.tsx          阶段透视与可复核表
    Federation.css         双主题、响应式与降级
```

不新增运行时依赖。Three.js 使用现有版本；普通 UI 不引入状态管理、图表或 AI  SDK。

---

## 8. 完成定义

- 六个主导航项、命令面板和 URL 均可抵达并恢复连接上下文。
- Mirror 三维选择、二维选择、膜层切换、健康检查与映射详情一致。
- Catalog 与 FDW 使用不同语义，不出现虚假持续吞吐或运行资源。
- Intent 能校验、生成真实 SQL 模板、通过 Go API 保存/删除方案，SSE 同步；不会伪造远端成功。
- X-Ray 能选择阶段、播放演示、复核合计与原始 SQL；样本来源始终可见。
- 双主题、390×844、键盘、减少动态效果、减少透明度、WebGL 降级和 200% 文本缩放核心路径可用。
- 新增纯函数、语义和 Go API 测试通过；项目全部既有测试、前端生产构建、Go 测试与构建通过。
- 浏览器真实操作覆盖连接切换、映射选择、X-Ray、方案保存/删除、刷新恢复和移动端；验收截图保存在 `artifacts/federation-workspace/`。

---

## 9. 实施与验收记录

### 已交付

- 新增第六个主导航页面“连接与联邦”，命令面板可搜索抵达，`federation` URL 参数可恢复连接选择。
- Go 快照新增完整 Federation 对象模型，REST/SSE 共用；空集合始终编码为 `[]`，深拷贝不会把消费者修改写回控制面。
- Mirror 提供懒加载 Three.js 双界场景、可聚焦场景标签、二维清单、对象映射表、差异详情、五平面健康和访问边界。
- X-Ray 提供 SQL、样本披露、五阶段播放、键盘阶段选择、完整数据表与可复算合计。
- Intent 使用本地规则规划器，提供动态校验、只读预览 API、SQL/风险审阅、保存和二次确认删除；不调用模型，不访问远端。
- Helios / Eclipse、标准内容材料、减少透明度、增强对比度、强制颜色、键盘和触屏紧凑布局均已实现。
- 新增页面级错误边界，运行错误不再直接变成无诊断白屏。

### 自动化与真实 API

- 前端：78 项 Node 测试通过，覆盖既有功能、联邦纯函数、URL、双主题对比度、材料、Mirror/X-Ray/Intent 语义。
- 前端：TypeScript 与 Vite 生产构建通过；Mirror 场景独立分包，既有 Three.js 大包体积提示保留。
- Go：全部测试与 `go build ./...` 通过。
- 真实 HTTP：预览返回 4 个待执行步骤和 SQL，且不修改计划清单；保存新增本地计划但不新增连接；删除后 `plans=0`、`connections=3`。
- 浏览器完整表单：`browser_verify_catalog` 的端点、Warehouse、SQL 预览、保存、界面二次确认删除和后端归零均通过。

### 浏览器矩阵

| 场景 | 结果 |
| --- | --- |
| Helios 1920×1080 / 1440×900 | Mirror、映射、健康、X-Ray、Intent 通过 |
| Eclipse 1920×1080 | Mirror、身份色、状态、刷新恢复通过 |
| 390×844 触屏模拟 | 连接选择带、三维场景、空间/清单、映射卡、全屏 Intent、Escape 通过 |
| 720px 等效 200% CSS 视口 | 核心内容与动作可访问，无关键遮挡 |
| 键盘与命令面板 | 连接、X-Ray 阶段、Intent 全流程、Ctrl/⌘K 搜索、六个页面 SPA 导航通过 |
| 配置型 Catalog | 保持未验证和空映射；明确“未采集不是空目录” |

验收使用 DOM 元素和 Enter 完成关键动作。内置浏览器在高 DPR 模拟下的自动指针坐标出现偏移，未把这种工具现象认定为业务点击失败；键盘状态与 URL 已逐项核实。

### 截图

- `artifacts/federation-workspace/01-mirror-helios.png`
- `artifacts/federation-workspace/02-query-xray-helios.png`
- `artifacts/federation-workspace/03-intent-review-helios.png`
- `artifacts/federation-workspace/04-mirror-eclipse.png`
- `artifacts/federation-workspace/05-mobile-mappings-helios.png`
- `artifacts/federation-workspace/06-mobile-intent-helios.png`
- `artifacts/federation-workspace/07-mobile-mirror-helios.png`

### 边界与未伪装项

- 本轮是连接与联邦工作区及其本地计划协议，不是真实 Iceberg/PostgreSQL/Oracle 驱动集成。没有远端凭证和执行协议时，不生成 RUNTIME 状态。
- 计划保存在当前 Go 控制面内存快照，与现有链路控制状态一致；不是独立数据库持久化。
- 内置设备模拟不响应浏览器 Ctrl+/Ctrl−，因此 200% 使用等效 CSS 视口验收，不声称执行了真实浏览器 Zoom。
- WebGL 正常路径和等价 DOM 清单已验收；构造失败与 `webglcontextlost` 有降级实现，但本轮未在内置浏览器强制禁用 WebGL。
- 初始验收发现空映射在深拷贝后变为 `null` 导致页面崩溃，已修复并加入数组契约与深拷贝回归测试；后续 Helios、Eclipse、刷新和移动端均通过。

### 前后端版本兼容补充

用户环境复查发现 `go run` 父进程停止后遗留了旧编译子进程：旧 `/api/v1/overview` 没有 `federation`，而静态前端已更新，进入新页面时因此报错。已清理遗留进程并启动新版控制面，API 实测为 3 条连接、0 个计划。`snapshotCompatibility` 现在会为缺失或部分为 null 的 Federation 字段恢复数组契约，页面显示明确的后端版本提示而不是白屏；新增 2 项兼容性测试，当前共 78 项前端测试。实际 API 数据与模拟旧快照的完整 SSR 渲染均通过。
