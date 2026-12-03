# 实时数据基础设施 Dashboard 设计调研

> 调研日期：2026-12-02  
> 调研对象：与 LakeView 相近的可观测性、基础设施监控、实时拓扑与运维控制台  
> 样本数量：14 个产品，分为激进设计、口碑、企业采用、小团队精致设计四组  
> 网络：页面与图片通过 `127.0.0.1:7890` 代理获取  
> 图片：均为官方产品截图或官方文档示例，已保存到本地 `assets/`，界面可能随版本更新

## 1. 结论先行

LakeView 不属于通用 BI，而是**实时数据基础设施控制台**：核心对象是集群、节点、链路、事件与遥测，Helios 又进一步用太阳系、球面运镜和发光链路表达空间关系。因此，最值得研究的不是财务、电商或营销 Dashboard，而是以下四种能力：

1. **从异常直接走向解释**：Honeycomb 的“选择集与基线对比”是本次调研中最值得 LakeView 吸收的交互。
2. **让拓扑服务于排障，而不只是展示**：Hubble、Datadog、Coroot 都把节点、边、状态与下钻证据放在同一工作流中。
3. **高密度与低噪声可以共存**：Better Stack、Beszel 证明精致感主要来自对齐、节奏、克制色彩和清楚的信息分组，而非玻璃拟态本身。
4. **三维适合建立全局心智模型，二维更适合长期运维**：LakeView 最合理的方向不是继续堆叠三维特效，而是让三维总览、二维运维和异常工作台共享数据与上下文。

### 最值得优先借鉴的六个想法

| 优先级 | 来源 | 出众想法 | 对 LakeView 的直接价值 |
| --- | --- | --- | --- |
| P0 | Honeycomb | 框选异常后，自动比较选择集与基线的全部维度 | 把“看见峰值”升级为“知道哪个集群、链路或节点更异常” |
| P0 | Coroot | 拓扑、自动巡检、证据面板形成闭环 | 让行星和链路不只是状态图标，而是排障入口 |
| P0 | Hubble | 服务图与实时流量事件同屏 | 为光路增加可核查的事件证据，避免只有动画没有含义 |
| P1 | Grafana Canvas | 图形、连接、颜色、文本都由数据驱动 | 为 Helios 建立可配置场景，而不是硬编码的唯一星图 |
| P1 | Better Stack | 分区、统一变量、统一时间范围、模板化图表 | 降低非总览页面的视觉碎片化 |
| P1 | Beszel | 表格本身就是高密度总览 | 改进二维备用视图、移动端和日常运维模式 |

---

## 2. LakeView 的设计基线

当前 Helios 已具备鲜明的差异化：明亮 Liquid Glass、太阳系层级、真实集群与节点映射、链路流光、球面聚焦运镜，以及双主题和二维备用视图。它同时坚持“数据真实”，明确区分已接入指标、推导指标和未接入指标。

![LakeView Helios 数据链路聚焦视图](assets/00-lakeview-helios.png)

*当前 LakeView Helios 数据链路聚焦视图，项目本地截图。*

### 本次调研采用的设计判断标准

- **信息效率**：能否快速找到异常对象，而非只能浏览指标。
- **解释能力**：能否从状态进一步看到原因、关联对象与原始证据。
- **拓扑可用性**：节点增多后是否仍能聚焦、过滤和阅读。
- **长时间使用**：对比度、密度、动效和视觉噪声是否适合运维。
- **与 LakeView 的适配度**：能否复用现有 SSE、集群模型和链路数据，不伪造遥测。

### 分类口径

- “最激进”指交互或信息模型有明显突破，不等于视觉最夸张。
- “好评最多”指评分与评论样本量综合突出；评分针对整个平台，不是 Dashboard 单项评分。
- “大厂使用最多”在公开资料中无法形成严格全球排名，本文采用**大型企业客户案例最充分**作为可验证口径。
- “小厂”按新兴公司、小团队或独立开源项目理解，不推断未公开的员工人数。
- 本报告是公开网络样本研究，不是穷尽全网或实测所有付费产品的性能评测。

---

## 3. 总览：14 个方案各自最出众的地方

| 分类 | 产品 | 最值得研究的方案 | 与 LakeView 的适配度 | 主要代价或风险 |
| --- | --- | --- | --- | --- |
| 激进 | Honeycomb | BubbleUp 选择集与基线的全维度对比 | 很高 | 需要可用的维度数据和明确基线 |
| 激进 | Netdata | 秒级数据、每张图的异常率带、边缘侧分析 | 高 | 没有真实异常算法时不能模仿外观 |
| 激进 | Cilium Hubble | 实时服务依赖图与网络流事件联动 | 很高 | 网络流模型不能直接套成数据链路指标 |
| 口碑 | Dynatrace | Dashboard、Notebook、分析器与告警共用工作流 | 高 | 企业平台复杂度高，学习成本也高 |
| 口碑 | Datadog | 服务图、健康状态、遥测和团队上下文互联 | 很高 | 信息架构容易随功能扩张而膨胀 |
| 口碑 | New Relic | 按关系深度与健康状态收敛服务图 | 很高 | 深色高密度图需要严格控制层级 |
| 企业采用 | Grafana | 自由 Canvas、数据源生态、模板与配置即代码 | 很高 | 自由度若无模板约束会造成质量不齐 |
| 企业采用 | Elastic | 库存热力格、分组、指标叠加与下钻 | 高 | 适合资源清单，不适合直接替代关系图 |
| 企业采用 | Splunk | 服务图、Tag Spotlight、Trace Analyzer 连续下钻 | 很高 | 界面与概念体系较重型 |
| 小团队 | Coroot | 自动发现拓扑与预置巡检，把“哪里有错”前置 | 很高 | 依赖自动采集能力，不能只复制 UI |
| 小团队 | SigNoz | 开源一体化遥测与统一查询上下文 | 高 | 完整平台范围大，LakeView 应选择性借鉴 |
| 小团队 | Better Stack | 低噪声分区 Dashboard 与模板体系 | 很高 | 高级美感依赖严格的内容规范 |
| 小团队 | Beszel | 极高信息效率的轻量服务器总览 | 高 | 产品范围窄，复杂关系表达有限 |
| 小团队 | Dash0 | 键盘优先、侧栏检查器、开放标准与 Agent 工作流 | 高 | AI 结论必须有证据链，不能生成“看似合理”的指标 |

---

## 4. 最激进：不是多一张图，而是改变排障方式

### 4.1 Honeycomb BubbleUp —— 把“异常点”变成“维度解释”

**核心方案**：用户在热力图或趋势图中框选一组异常事件，BubbleUp 将选择集与其余基线数据比较，逐字段展示差异。新的 BubbleUp Insights 还会把显著差异整理成带严重程度的有序表格。

![Honeycomb 选择集与基线对比](assets/01-honeycomb-bubbleup.png)

![Honeycomb BubbleUp Insights](assets/01-honeycomb-insights.png)

*官方示例：选择集与基线使用两种固定颜色；Insights 将差异按字段、解释和强度排列。*

**为什么出众**

- 不是要求用户预先知道该看哪个维度，而是让系统扫描维度并给出候选解释。
- 选择、比较、过滤、分组和分享都处于同一个分析上下文。
- 结果仍然保留字段、比例和样本语义，不只是不可验证的 AI 文本。

**LakeView 可以借鉴**

在集群趋势或链路 P95 中框选异常时段，生成“异常透镜”：比较该窗口与前后基线在集群、节点、链路、源端、目标端和状态上的分布差异。例如：“失败事件 82% 集中在 Flink → RustFS；基线仅 14%”。没有对应维度数据时，应显示“无法判断”，不能补全结论。

**不要照搬**

Honeycomb 的高基数事件模型不等于 LakeView 当前的数据模型。第一版可以只做已有字段的确定性对比，不必立即引入 AI。

来源：[Honeycomb：Identify Outliers](https://docs.honeycomb.io/investigate/analyze/identify-outliers)、[Core Analysis Loop](https://docs.honeycomb.io/get-started/honeycomb/core-analysis-loop)

### 4.2 Netdata —— 异常不是一个独立页面，而是每张图的基础图层

**核心方案**：秒级采集与展示，并为指标实时计算异常位；异常率可以跟随任意时间窗口，图表上方的异常率带帮助用户先定位值得检查的时间片。

![Netdata 异常率带与秒级图表](assets/02-netdata-anomaly-ribbon.png)

*官方示例：图表顶部的 AR 异常率带与时间序列共用时间轴。*

**为什么出众**

- 将异常检测从“告警列表”前移到每一次浏览中。
- 时间轴、图表、节点分组和异常率共享上下文，适合处理瞬时尖峰。
- Agent 侧保留实时分析能力，Cloud 主要查询实时数据，架构上也强调低延迟。

**LakeView 可以借鉴**

为吞吐、负载和 P95 图增加统一的“异常时间带”，点击时间带后联动三维星图和事件列表。Helios 已有真实采样历史与断线规则，可以复用同一时间坐标。

**不要照搬**

异常带必须来自真实算法和样本。没有检测能力时，可以先做“阈值/状态事件带”，并明确命名为阈值，不要伪装成机器学习异常率。

来源：[Netdata Design](https://learn.netdata.cloud/docs/welcome-to-netdata/netdata-design)、[Metrics Tab](https://learn.netdata.cloud/docs/dashboards-and-charts/tabs/metrics)、[异常检测官方说明与截图](https://www.netdata.cloud/blog/how-netdatas-ml-based-anomaly-detection-works/)

### 4.3 Cilium Hubble UI —— 拓扑与流量证据同屏

**核心方案**：图形化服务依赖图展示命名空间内的工作负载关系，同时可以检查实时网络流、状态、源端、目标端和协议信息。

![Cilium Hubble UI 服务图与流量表](assets/03-hubble-service-map.png)

*官方 Hubble UI 示例：上半部分是依赖图，下半部分是可核查的流量记录。*

**为什么出众**

- 图负责回答“谁连接谁”，表负责回答“具体发生了什么”。
- 命名空间过滤和实时流量让拓扑成为操作界面，而不是架构插画。
- 状态与原始流记录之间距离很短，适合验证判断。

**LakeView 可以借鉴**

在数据链路页采用“光路图 + 同步事件流”的双视图：点击一条弧，只保留对应链路的吞吐、P95、暂停/失败事件和定义信息；三维流光仍表示聚合状态，表格提供证据。

**不要照搬**

网络流中的 verdict、协议和 Pod 身份不是 LakeView 原生概念，应映射为实际存在的数据链路字段。

来源：[Cilium：Service Map & Hubble UI](https://docs.cilium.io/en/stable/observability/hubble/hubble-ui/)、[Cilium 与 Hubble 概述](https://docs.cilium.io/en/stable/overview/intro/)、[Hubble UI 官方仓库](https://github.com/cilium/hubble-ui)

---

## 5. 好评最多：评分与样本量都较高的成熟工作流

### 口碑证据快照

| 产品 | 公开评价快照 | 口径说明 |
| --- | --- | --- |
| Dynatrace | G2 厂商产品合集 4.5/5，1,418 条已验证评论 | 样本量与评分综合最突出 |
| Datadog | G2 厂商产品合集 4.5/5，908 条已验证评论 | 统一调查与仪表板经常受到好评，成本与复杂度是常见争议 |
| New Relic | G2 厂商产品合集 4.4/5，611 条；Gartner Peer Insights 产品页 4.6/5，1,658 个评分 | 两个平台交叉参考，不把数字直接混算 |

这些数字是调研时的动态页面快照，且评价对象是整个平台，不代表其 Dashboard 单独获得同样分数。

### 5.1 Dynatrace —— Dashboard 与 Notebook 分工明确

**核心方案**：Dashboard 负责持续、实时监控；Notebook 负责探索和记录分析过程。图表可以配置分析器和告警设置，从展示进入行动。

![Dynatrace Dashboard 示例](assets/04-dynatrace-dashboard.png)

*官方 Dashboard 示例：标准网格、统一指标样式与密集但一致的图表系统。*

**最值得学习**

- “持续监控”和“临时调查”不是同一个页面强行承担，而是共享可视化能力的两种工作模式。
- 变量过滤、注释、共享、告警设置都围绕同一图表上下文。
- 视觉并不激进，但组件一致性和企业级可维护性强。

**LakeView 借鉴**：Helios 总览继续保持监控态；异常透镜应采用 Notebook 式调查态，保留时间范围、选择条件、证据和结论，而不是用模态框打断任务。

来源：[Dynatrace Dashboards](https://docs.dynatrace.com/docs/analyze-explore-automate/dashboards-and-notebooks/dashboards-new)、[Dashboard 与 Notebook 的区别](https://docs.dynatrace.com/docs/analyze-explore-automate/dashboards-and-notebooks/differences-dashboards-notebooks)、[G2 厂商评价](https://www.g2.com/sellers/dynatrace)

### 5.2 Datadog —— 任何对象都能成为跨遥测跳转的上下文

**核心方案**：Service Map 实时分解服务及依赖，节点健康整合异常、监控器和事件；检查节点后可以进入服务、日志、基础设施或其他关联视图。

![Datadog Service Map](assets/05-datadog-service-map.png)

*官方 Service Map：中央拓扑、健康色、右侧服务详情与关联遥测。*

**最值得学习**

- `service` 等统一标签贯穿图、日志、主机和业务指标，减少“跳页后上下文丢失”。
- 可按团队、应用、环境、时间和事件状态收敛拓扑。
- 节点点击后的检查器比单纯悬浮提示更适合深入调查。

**LakeView 借鉴**：统一 `cluster / node / pipeline` 上下文。用户从行星进入日志或事件后，时间窗口与选择对象应继续保留；从事件也能反向定位星体和光路。

来源：[Datadog Service Map](https://docs.datadoghq.com/tracing/services/services_map/)、[G2 厂商评价](https://www.g2.com/sellers/datadog)、[G2 Datadog 产品评论](https://www.g2.com/products/datadog/reviews)

### 5.3 New Relic —— 用“关系深度 + 仅看异常”治理大图

**核心方案**：Service Map 展示前端、服务、基础设施之间的关系，并允许从任一实体重新居中；可以按健康状态、时间、实体类型和关系深度过滤。

![New Relic Service Map](assets/06-newrelic-service-map.webp)

*官方 Service Map：实体按层级组织，右侧集中显示选中对象的健康与活动信息。*

**最值得学习**

- “从该实体生成地图”比全局静态布局更适合复杂系统。
- 在增加关系深度时，只显示远端异常实体，避免节点数量指数增长。
- 外部依赖聚合显示，减少无意义的重复节点。

**LakeView 借鉴**：未来集群和链路增多后，聚焦行星时默认只展开一度关系；二、三度关系优先显示异常或当前选中链路涉及的对象。

来源：[New Relic Service Maps](https://docs.newrelic.com/docs/new-relic-solutions/new-relic-one/ui-data/service-maps/service-maps/)、[G2 厂商评价](https://www.g2.com/sellers/new-relic)、[Gartner Peer Insights](https://www.gartner.com/reviews/product/newrelic)

---

## 6. 大厂使用最多：以可验证的大型企业采用案例为准

### 6.1 Grafana —— 最可扩展的“数据驱动场景”路线

**采用证据**：Grafana Labs 2025 年官方资料仍列出 25M+ 用户、5,000+ 客户，并点名 Bloomberg、Citigroup、Dell Technologies、Salesforce、TomTom；另有 JPMorgan Chase 创新案例和 Microsoft Azure 托管合作。

**核心方案**：标准网格 Dashboard 之外，Canvas 允许把文本、图标、形状、连接、背景与数据阈值绑定，形成网络图、工艺图和自定义运营场景。

![Grafana Canvas 网络气象图](assets/07-grafana-canvas.png)

*官方 Canvas 示例：节点图形、连接方向、百分比和状态色均由场景元素承载。*

**最值得学习**

- Canvas 是“数据驱动场景编辑器”，不是单纯换皮。
- 标准 Dashboard 与自由 Canvas 共存，让高密度监控和空间表达各取所长。
- 模板、变量和配置即代码适合跨环境复用。

**LakeView 借鉴**：把 Helios 的星体身份色、状态环、标签和光路逐步抽象成场景元素规范；运营模板负责约束默认质量，高级用户再扩展布局。

**主要风险**：自由度越高，越需要默认模板、对齐规则、颜色语义和可访问性检查，否则会演化成难以维护的“大屏拼贴”。

来源：[Grafana Canvas](https://grafana.com/docs/grafana/latest/visualizations/panels-visualizations/visualizations/canvas/)、[Grafana Dynamic Dashboards](https://grafana.com/docs/grafana/latest/whatsnew/whats-new-in-v13/whats-new-in-v13-0/)、[Microsoft Azure 合作与采用数据](https://grafana.com/about/press/2025/05/19/grafana-dashboards-coming-to-microsofts-azure-monitor/)、[JPMorgan Chase 案例](https://grafana.com/about/press/2020/12/02/grafana-labs-inducted-into-jpmorgan-chase-hall-of-innovation/)

### 6.2 Elastic Observability —— 用热力格管理大量资源

**采用证据**：Elastic 官方发布了 PepsiCo、Comcast、DISH Media 等企业的 Observability 案例；PepsiCo 案例报告 MTTR 降低 30%，DISH 明确提到广泛使用 Elastic 的 Dashboard 能力。

**核心方案**：Infrastructure Inventory 用分组热力格展示主机、容器或 Kubernetes 资源，每格可以映射 CPU 等指标，并继续进入元数据、日志、进程和异常。

![Elastic Infrastructure Inventory](assets/08-elastic-inventory.png)

*官方 Infrastructure Inventory：分组、热力格、指标选择和下方趋势共同表达资源状态。*

**最值得学习**

- 对大量同类资源，热力格比节点连线图更紧凑、更容易比较。
- 分组、排序、指标切换与下钻构成完整工作流。
- 视觉编码简单，适合长时间扫描。

**LakeView 借鉴**：节点数量增长后，集群详情可增加“节点热力格”视图；行星仍表示集群身份，热力格负责具体节点的批量比较。

来源：[Elastic Infrastructure Inventory](https://www.elastic.co/guide/en/observability/8.19/view-infrastructure-metrics.html)、[PepsiCo 案例](https://www.elastic.co/customers/pepsico)、[Comcast 案例](https://www.elastic.co/customers/comcast)、[DISH Media 案例](https://www.elastic.co/customers/dish-media)

### 6.3 Splunk Observability —— 从服务图连续进入标签分析和单条 Trace

**采用证据**：Splunk 官方提供 Tokyo Stock Exchange、Dun & Bradstreet、Irdeto 等企业案例；Tokyo Stock Exchange 案例明确描述混合云环境下可用性与故障可视化的需求。

**核心方案**：APM 首页负责健康总览，Service Map 负责依赖，Tag Spotlight 负责按标签聚合请求、错误和延迟，Trace Analyzer 再进入单条请求证据。

![Splunk APM Service Map](assets/09-splunk-service-map.png)

*官方 APM Service Map：服务依赖与选中服务的请求、错误、延迟面板联动。*

**最值得学习**

- 不是从拓扑直接跳到日志，而是先经过聚合分析，再进入单条证据。
- 服务、业务事务、环境和标签过滤器贯穿多个分析层级。
- 适合把“大系统总览”逐步缩小到“一个可验证问题”。

**LakeView 借鉴**：行星聚焦后可以形成三级路径：`集群健康 → 按链路/节点聚合对比 → 单事件证据`。这比把所有信息一次性塞进右侧检查器更可扩展。

来源：[Splunk APM 官方说明与截图](https://help.splunk.com/en/splunk-observability-cloud/monitor-application-performance/set-up-splunk-apm/learn-what-you-can-do-with-splunk-apm)、[Tokyo Stock Exchange 案例](https://www.splunk.com/en_us/customers/success-stories/tse-synthetic-monitoring.html)、[Dun & Bradstreet 案例](https://www.splunk.com/en_us/customers/success-stories/dun-and-bradstreet.html)

---

## 7. 小厂做得最精致：克制、聚焦和完整的小闭环

### 7.1 Coroot —— 自动巡检让拓扑直接回答问题

**核心方案**：利用 eBPF 自动发现服务与依赖，并通过预置 inspections 主动指出性能问题；Service Map、指标、日志、Trace 和 Profiling 围绕应用上下文组织。

![Coroot Service Map](assets/10-coroot-service-map.png)

*官方 Service Map：低饱和拓扑、清晰连线、节点悬浮摘要，视觉上非常克制。*

**最值得学习**

- 页面首先呈现“哪个应用有什么问题”，而不是让用户自己组装全部监控。
- 拓扑连线与节点详情保持足够留白，没有无意义的装饰性粒子。
- 自动巡检结果与拓扑对象天然绑定。

**LakeView 借鉴**：将活动异常改成可操作的“检查项”：说明对象、判断依据、影响范围、持续时间和下一步入口。例如“RustFS 离线：2 条上游链路受影响”，并链接到实际证据。

来源：[Coroot 官方仓库与截图](https://github.com/coroot/coroot)、[eBPF 与预置 Inspections](https://coroot.com/blog/minimizing-observability-tax/)、[共享数据库拓扑示例](https://docs.coroot.com/guides/shared-database/)

### 7.2 SigNoz —— 开源一体化，但保持统一的调查上下文

**核心方案**：在同一产品中组合 Traces、Metrics、Logs 和基础设施监控，支持从不同信号构建 Dashboard，并提供开源 Dashboard 模板。

![SigNoz APM Dashboard](assets/11-signoz-apm.png)

*官方 APM 示例：统一暗色导航、RED 指标、趋势与关键操作表。*

**最值得学习**

- APM 首屏只保留延迟、吞吐、错误和关键操作等核心问题。
- 模板降低空白页面的上手成本，同时保持开源和可修改。
- 不同信号共享过滤与时间语义，适合开放遥测体系。

**LakeView 借鉴**：为“计算与存储”“运维观测”提供少量官方模板，例如集群健康、链路健康、节点资源，而不是让每个页面采用不同的指标排列方式。

来源：[What is SigNoz](https://signoz.io/docs/what-is-signoz/)、[Dashboard Templates](https://signoz.io/docs/dashboards/dashboard-templates/overview/)、[SigNoz 官方仓库与截图](https://github.com/SigNoz/signoz)

### 7.3 Better Stack —— 用内容分组制造高级感，而不是堆叠材质

**核心方案**：Dashboard 将日志、指标和 Trace 组合到统一时间范围与变量下，使用清晰分区、图表模板和一致的卡片规格。

![Better Stack Collector Dashboard](assets/12-betterstack-dashboard.png)

*官方 Collector 模板截图，为便于阅读截取首屏；[查看完整长图](assets/12-betterstack-dashboard-full.png)。*

**最值得学习**

- `Collector instances`、`Buffers`、`Throughput by component` 等分区先建立阅读顺序。
- 同一行图表共享高度、标题层级和图例规则，密度高但不杂乱。
- 顶部预设、来源、主机和时间范围形成统一作用域。

**LakeView 借鉴**：Helios 普通数据页应进一步减少玻璃层叠，把标准材料、统一分区和严格对齐做到极致。玻璃只保留给导航、浮动工具与场景控制。

来源：[Better Stack Dashboard 入门](https://betterstack.com/docs/logs/dashboards/getting-started/)、[Collector 官方模板与截图](https://betterstack.com/dashboards/collector)、[SQL 查询](https://betterstack.com/docs/logs/dashboards/sql-queries/)

### 7.4 Beszel —— 表格就是总览，轻量不等于简陋

**核心方案**：多服务器状态以紧凑表格呈现，单机详情再展开历史图表、容器指标与告警。它专注服务器监控，历史数据、Docker 统计和告警形成小而完整的闭环。

![Beszel 多服务器与单机详情](assets/13-beszel-dashboard.png)

*官方组合截图：左侧是多系统总览，右侧是单机详情。*

**最值得学习**

- 多对象扫描时，表格比卡片矩阵更省空间，也更便于比较。
- 状态色只标记需要注意的单元格，不让整个界面变成彩色。
- 列表与详情是明显的“总览—聚焦”两级结构。

**LakeView 借鉴**：二维备用星图不应只是三维卡片的缩小版；可以增加“集群/节点表格总览”，让移动端、WebGL 降级和日常运维都获得更高信息效率。

来源：[What is Beszel](https://beszel.dev/guide/what-is-beszel)、[Beszel 官方仓库与截图](https://github.com/henrygd/beszel)

### 7.5 Dash0 —— 键盘优先与检查器驱动的高速工作流

**核心方案**：以 OpenTelemetry、PromQL、Perses 等开放标准为基础，强调键盘导航、过滤、探索和配置即代码；服务图、失败检查与右侧详情在同一视图中组合。

![Dash0 Service Map 与检查器](assets/14-dash0-service-map.webp)

*官方产品示例：左侧服务图、中央实体关系、右侧服务与失败检查详情。*

**最值得学习**

- 键盘不是附加快捷键，而是整个导航与过滤模型的一部分。
- 检查器集中承载摘要、请求指标、失败检查和后续动作。
- Agent0、Triage 等功能延续“从信号到解释”的方向，但仍需要保留证据。

**LakeView 借鉴**：扩展现有命令面板：输入集群或链路后可直接执行“聚焦、查看异常、对比前后窗口、复制证据链接”；数字键与方向键只是起点，下一步是统一动作语义。

来源：[Dash0 官方网站与截图](https://www.dash0.com/)、[Dash0 OpenTelemetry Native 说明](https://www.dash0.com/blog/opentelemetry-native-the-future-of-observability)

---

## 8. 横向比较：真正值得带走的七种设计机制

| 设计机制 | 代表产品 | 解决的问题 | LakeView 当前机会 |
| --- | --- | --- | --- |
| 选择集与基线对比 | Honeycomb、Dash0 | 看见异常但不知道哪个维度异常 | 在现有趋势图和事件模型上增加异常透镜 |
| 语义缩放 | New Relic、Datadog | 大图随关系深度迅速失控 | 聚焦后按关系度数和异常状态展开 |
| 图与证据同步 | Hubble、Splunk | 拓扑漂亮但无法验证 | 光路与事件、链路定义、实际指标联动 |
| 统一对象上下文 | Datadog、New Relic | 跳页后丢失时间、对象和过滤条件 | 统一 cluster、node、pipeline 上下文 |
| 高密度库存视图 | Elastic、Beszel | 大量同类资源不适合全部画成星球 | 集群详情增加热力格或表格模式 |
| 标准监控与自由场景分层 | Grafana、Dynatrace | 展示与运维相互干扰 | 保留 Helios 场景，同时强化标准运维视图 |
| 分区与模板 | Better Stack、SigNoz | 页面各自生长、指标排列不一致 | 建立少量官方页面模板和图表规范 |

### 视觉层面的共性

- 精致产品通常只有**一个主强调色 + 少量状态色**，不会让每张卡都拥有独立渐变。
- 真正清晰的拓扑依赖位置、层级、聚合和聚焦，而不是更亮的发光。
- 高密度页面需要固定标题、坐标轴、图例和卡片高度，不能只靠圆角统一。
- 暗色界面适合展示和短时分析；浅色标准材料通常更适合长时间阅读表格与日志。
- 动效最好表达状态变化、方向或空间连续性，不要让动效本身成为数据。

---

## 9. LakeView 的四种可选演进方案

### 方案 A：Helios 双态星图 —— 保留差异化，分离展示与运维

**结构**：同一数据模型提供“空间总览”和“运维总览”两态。空间总览保留太阳、行星、卫星与运镜；运维总览采用 Beszel 式表格、Elastic 式热力格和统一趋势。

**借鉴**：Grafana 的标准 Dashboard / Canvas 分工、Beszel、Elastic。  
**优点**：不牺牲现有品牌识别，同时显著提升高密度和移动端效率。  
**代价**：需要维护两种视图，但可共享对象、状态和动作，不能复制业务逻辑。  
**适合**：LakeView 同时承担日常运维与大屏展示的情况。

### 方案 B：Incident Lens 异常透镜 —— 把产品从“监控”推进到“解释”

**结构**：用户框选异常时段，右侧出现选择集与基线对比；按集群、节点、链路、状态排序，再进入相关事件。调查上下文可保存和分享。

**借鉴**：Honeycomb、Dynatrace Notebook、Splunk Tag Spotlight。  
**优点**：形成竞争对手难以仅靠视觉复制的核心工作流。  
**代价**：需要清晰的基线、样本量和“证据不足”语义；AI 只能作为后续增强。  
**适合**：希望强化排障价值，而不仅是控制台外观的情况。

### 方案 C：Flow Atlas 链路图谱 —— 让每条光路都有证据

**结构**：拓扑、事件表、链路定义和指标四者同步；点击对象后只显示一度关系，远端只展开异常对象。链路详情采用“聚合分析 → 单事件”的两级下钻。

**借鉴**：Hubble、Datadog、New Relic、Coroot。  
**优点**：最贴近 LakeView 的数据链路核心，能显著改善拓扑规模化和调查效率。  
**代价**：需要严格的关系聚合和布局策略，不能继续增加无差别连线。  
**适合**：未来集群、链路和外部数据源数量明显增长的情况。

### 方案 D：Quiet Operations 安静运维 —— 把精致感放回内容本身

**结构**：普通页面采用 Better Stack 式分区、统一变量、标准卡片与严格排版；玻璃只用于导航和浮动控制。总览下方面向不同角色提供少量模板。

**借鉴**：Better Stack、SigNoz、Beszel。  
**优点**：实现成本相对较低、可访问性和可维护性最好，长时间使用最舒适。  
**代价**：视觉传播力不如三维星图，需要 A/B/C 中的至少一项作为品牌差异化。  
**适合**：优先提升日常使用质量和交付稳定性的情况。

### 推荐组合

不建议四选一，而建议采用 **“A 的双态 + B 的异常透镜 + C 的拓扑证据 + D 的内容规范”**。其中：

1. **先做 D**：统一普通页面的分区、密度、颜色和图表规范，成本最低。
2. **再做 C**：补齐光路与证据的闭环，直接增强现有核心页面。
3. **随后做 B**：形成独特排障能力，避免产品只停留在可视化控制台。
4. **最后完善 A**：把三维展示与二维运维沉淀为同一对象模型的两种表达。

---

## 10. 可直接进入设计评审的清单

### 总览与拓扑

- 聚焦集群后，默认只展示一度关系；远端优先显示异常对象。
- 每条光路都能打开定义、聚合指标和实际事件，不存在只有动画的链路。
- 节点增多时提供表格或热力格，不继续缩小星球和文字。
- 三维模式与二维模式共享选中对象、时间窗口和过滤条件。

### 异常与调查

- 支持框选时间窗口并比较选择集与基线。
- 差异结论必须带样本量、字段、时间和证据入口。
- 数据不足时显示“无法判断”，不生成补全指标或确定性 AI 结论。
- 异常带与真实检测能力一致；阈值、推导和机器学习异常不得混称。

### 视觉与交互

- 普通数据页减少玻璃层叠，导航和浮动控制继续使用 Helios 材料。
- 状态色只承担固定语义，品牌色与健康色继续分离。
- 统一卡片标题、图表高度、图例、空状态和未接入状态。
- 键盘动作覆盖聚焦、过滤、比较、证据下钻和返回，而非仅切换页面。

### 验收指标建议

- 从发现异常到定位受影响链路所需点击数。
- 从拓扑进入有效证据所需时间。
- 50、200、1,000 个节点时的可读性与帧率。
- 跳转页面后时间和对象上下文的保留率。
- 二维、减少动态效果和 WebGL 降级路径是否具备同等核心能力。

---

## 11. 资料与图片说明

- 产品能力、客户案例与评分均在各条目后给出可点击来源。
- 所有产品截图仅用于内部设计研究与比较，商标和界面权利属于各自所有者。
- 为便于离线阅读，图片已保存到本目录 `assets/`；Better Stack 另保留完整长图。
- 评价平台数字会变化，企业客户案例也只能说明“有采用证据”，不能推导严格市场份额排名。
- 本报告未登录付费账户，未对私有租户进行性能、价格或安全性实测；设计评价属于基于公开界面与文档的分析。
