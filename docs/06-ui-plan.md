# 06 · 桌面 UI 计划（mygo 原生界面）

| 项目 | 内容 |
| --- | --- |
| 文档编号 | DOC-06 |
| 版本 | v1.0 |
| 日期 | 2026-11-07 |
| 上游 | [01 §3](01-requirements.md) · [05 契约](05-api-contract.md) |
| 代码位置 | `ui/` |

---

## 1. 技术约束

- **Go 自绘，无 webview、无前端构建**（`github.com/egoist/mygo` v0.10.0 +
  [Onevra](https://oneo-me.github.io/onevra/docs/components) 组件库 v0.2026.19）；
- **桌面壳在窗口创建前绑定网关端口**（`app.ListenScanning` + `go app.Serve`，
  退出时 `Shutdown`）：`app.New` 只准备不监听，壳负责接线；端口被占用时自动 +1
  重试（最多 20 个），状态条/托盘/引导卡一律展示**实际绑定地址**，端口漂移时 flash 提示；
- 窗口 `TitleBarHiddenInset`，标题条自绘 44px，可拖动，避开窗口控件；
- 页面状态集中在 `uiState`（主线程读），后台工作通过 `Window.Update` 回投；
- 无窗口测试用 `ui.NewTester`（`view_test.go`）；`RENDER_UI=1 go test ./ui -run
  'TestRenderPages|TestRenderNarrowPages'` 会把每一页与 720 / 1000 两个断点的截图写到
  `build/ui/`，用于「界面看起来不对」时直接看，而不是猜；
- 发布构建带 `-tags mygo_noinspector`，开发构建自动带原生 UI 检查器。

## 2. 信息架构

窗口自左而右、自上而下：**自绘标题条**（36 DIP，命令面板入口 + 主题开关）→
**导航轨**（铺在窗底上）+ **workspace 纸卡**（页头 + 页面 + 状态条，右/下各内缩 8 DIP）。

- **标题条**只放命令面板入口与主题开关：它是拖动窗口的把手，状态数字放在这里会
  跟着鼠标动；品牌落在导航轨顶部，与纸卡里的页头标题大致齐平。
- **状态条**（30 DIP，在纸卡底部、页体之下、一条发丝线之上）承载一切「报告型」信息：
  左起 **网关运行中 · 服务地址 · 在途 / 运行时长**，右侧 **适配器数 · 版本**。
- **托盘**常驻：左键唤出窗口；菜单为 打开管理界面 / 复制服务地址 / 退出。

界面要同时表达「多家供应商」与「一个网关」，因此分为**三组**：

```
监控
  ├── 总览          /                 流量、错误、成本、供应商健康度
  ├── 请求日志      /logs             实时尾巴 + 多维过滤
  ├── 用量统计      /usage            按天/每日模型/模型/供应商/客户端密钥
  └── 账号用量      /accounts         按凭据的额度窗口（仅 CC 等有 Quota 的适配器）
网关
  ├── 供应商        /providers        列表 + 详情抽屉（含适配器动态配置与状态面板）
  ├── 模型          /models           模型目录与可路由性
  ├── 路由模型      /route-models     跨供应商模型聚合，对外只暴露一个 ID
  ├── 凭据          /credentials      上游密钥/账号池
  ├── 客户端密钥    /keys             sk-prune-* 与额度
  └── 对话测试      /chat             供应商 → 模型选择，直接试聊一轮
设置
  ├── 端点          /endpoints        自定义入口（内置三条只读）
  ├── 设备指纹      /fingerprints     仅当存在需要指纹的适配器时显示
  ├── 设置          /settings        服务/协议/日志参数
  └── 关于          /about          版本、数据目录、运行状态
```

### 2.1 自适应导航

- 侧栏默认 **200 DIP**，可**收起为图标轨**（56 DIP，仅图标 + 悬停名称；底部开关或
  `Ctrl/Cmd + \`），折叠状态持久化到 `settings`（`ui.sidebarCollapsed`），重启保持；
- `/accounts` 仅当**至少一个适配器 `Capabilities.AccountUsage=true`** 时显示；
- `/fingerprints` 仅当**至少一个适配器 `Capabilities.Fingerprint=true`** 时显示；
- `/route-models` 是独立的侧栏页（见 §3.6.1）：它发布的是另一种对外模型 ID；
- 侧栏分组可折叠，状态持久化到 `settings`（`ui.collapsedGroups`）。

> 这一条是「通用化」在 UI 上的直接体现：**界面由适配器能力驱动，而不是写死 Command Code。**

## 3. 页面规格

### 3.1 总览 `/`

首启（无供应商）时，KPI 行上方展示**三步接入引导卡**（见 §7），主按钮直接打开新建供应商弹窗。

四块：

1. **指标带**（5 格）：今日请求、成功率、输入 token、输出 token、费用；
   数字用等宽大字、单位小一号，在途数放在状态条，避免与页面状态重复。
2. **24 小时流量柱状图**：请求数柱；错误段用危险色叠加在柱顶；带「请求 / 错误」图例；
   每根柱悬停显示 时间 · 请求 · 错误 · 费用；峰值高亮 + 合计/峰值摘要。
3. **供应商健康度表**：供应商 / 类型 / 凭据（可用/总数）/ 模型（可路由/总数）/
   最近探活 / 状态药丸（正常 / 无可用凭据 / 已停用 / 适配器告警）。
   **整行可点击** → 跳 `/providers` 并选中该行。不可路由原因在界面层中文名显示，
   完整原因随药丸 tooltip。
4. **服务信息双栏**：监听地址、数据目录、keep-alive、在途上限、存储降级状态、版本。

### 3.2 请求日志 `/logs`

- 过滤条：端点、状态段（2xx/4xx/5xx）；右侧「实时刷新」开关与「已显示 / 总数」计数。
  供应商/模型/密钥/时间范围筛选走同一 `LogsQuery` 契约，UI 后续补齐；
- **实时尾巴**：5 秒轮询（非 SSE）；开关打开时 `/logs` 页随轮询刷新，
  关闭后表格只在手动刷新时移动，方便读一行；
- 表格列：时间 / 模型 / 状态 / TTFT / 耗时 / tok/s（生成速度，口径见 05 §2.9）/ 费用；
  **选中行跨轮询保留**（按请求 ID 匹配，行被刷出窗口才取消选中）；
- **分页组件**：表格下方是「首页 / 上一页 / 第 X / Y 页 / 下一页 / 末页」，
  右侧「每页 [20▾] · 共 N 条」，可选 20 / 50 / 100 / 200，**默认 20 条**；
  更换每页条数回到第 1 页；筛选变更重置回第 1 页；历史页（非第 1 页）暂停实时
  轮询，回到第 1 页恢复；日志被清理导致页码越界时自动收敛到最后一页；
- 行详情：点击请求从右侧滑出模态抽屉（任意窗宽一致，覆盖在列表之上而不是排在表格下方；关闭按钮 / Esc /
  遮罩点击退出，选中行仍高亮并跨轮询保留）；内容含请求 id、入站协议、供应商、客户端密钥、凭据 id、
  耗时/TTFT、token 三项、生成速度 tok/s、费用、finish_reason、错误类型、客户端断开药丸。

> 流式请求的 TTFT 列是关键可观测项，直接对应「哪些供应商首字慢」。

### 3.3 用量统计 `/usage`

- 分组切换：按天 / 每日模型（每日 × 每模型一行，日期+模型双列，日期倒序）/ 按模型 / 按供应商 / 按客户端密钥；
- 时间范围：近 7 天 / 近 30 天（默认）/ 全部；范围同时约束汇总、趋势与明细；
- **Token 汇总六块**：请求（附平均每请求 token）、输入、输出、缓存（附占输入比例）、
  合计（输入 + 输出）、费用；
- **Token 趋势**：按天堆叠柱状图，输入（强调色）在下、输出（警示色）在上；
  7 / 30 天视图补齐无用量日期（基线短柱），全部视图只画最近 60 天；
  趋势下方给合计 / 峰值与首尾日期；缓存 token 另计，不叠加进柱子；
- 明细表：请求 / 输入 / 输出 / 缓存 / **合计**（每行输入 + 输出）/ 费用。
  缓存列是输入的子集，合计只算输入 + 输出，避免把缓存重复计入。

### 3.4 账号用量 `/accounts`

- 仅对 `AccountUsage` 适配器显示；**按供应商分组**，组内每凭据一张卡片；
- 卡片内容：额度条（按剩余比例变色）、重置倒计时、信用三池（月度/购买/赠送）、
  期账迷你指标（请求数、成功率、费用、token）；
- 操作：单卡刷新、全部刷新、切换承接（pin）；
- 无数据：展示「尚未刷新」与刷新按钮，不展示 0 值误导。

### 3.5 供应商 `/providers`

**列表**：名称 / **类型** / **协议** / 凭据数 / 模型数 / 可路由；点一行从右侧滑出详情抽屉
（与请求日志同一形态，任意窗宽覆盖在列表之上；关闭按钮 / Esc / 遮罩点击退出）。
类型是接入方式徽标：`反代`（强调色）/ `API`（中性色），由适配器派生
（`accessMode`：`command_code` → 反代，其余 → API），不入库、不可编辑。

**新建 / 编辑弹窗**（Onevra `components.Dialog`，Esc 或点遮罩关闭）。新建先选**类型**，再在类型内选择。
布局：名称与类型同行（编辑时无类型，名称独占一排；类型列宽 150，不小于
下拉控件的 140 最小宽度，避免溢出弹窗）；**协议/适配器、BaseURL、
网络代理、上游密钥、自定义 Header 各独占一排**，长字段有完整的输入宽度；
底部操作按钮整行居右，取消在左、保存在右：

| 字段 | 说明 |
| :--- | :--- |
| 名称 | 唯一；默认对外名的来源 |
| 类型 | `API` / `反代`（新建必选，默认 API；编辑时由 kind 派生不可改） |
| 协议 / 适配器 | API 下按协议选：`Anthropic Messages` / `OpenAI Chat` / `OpenAI Responses`；反代下从注册表选适配器（当前只有 `Command Code`） |
| BaseURL | 上游根地址 |
| 上游密钥 | 新建必填；编辑时显示当前掩码，留空或回填掩码表示不修改 |
| 网络代理 | http / https / socks5，可带 `user:pass@`；留空直连 |
| 自定义 Header | 多行 `Key: Value`，随每次上游请求发送 |
| 启用 | 新建默认开 |

API 类的协议与适配器映射由网关决定，界面不暴露 kind：

| 协议 | 适配器 | 记录方式 |
| :--- | :--- | :--- |
| Anthropic Messages | `anthropic` | 由 kind 决定 |
| OpenAI Chat | `openai_compatible` | `adapter_config.protocol = openai_chat` |
| OpenAI Responses | `openai_compatible` | `adapter_config.protocol = openai_responses` |

反代类没有三协议概念：直接选适配器（kind 即选择结果），协议列显示适配器标签；
`adapter_config` 留空走适配器默认值。

编辑时协议的可改范围：OpenAI 两种协议之间可以互切（同一适配器）；
跨适配器的切换不允许，因为它会让已建模型的协议失去意义。

保存语义：新建 = 建供应商 + 首枚凭据；编辑 = 改字段，密钥有值时才写凭据。

**编辑对象按 id 锁定，不跟随表格选择。** 行内「更多 → 编辑」不需要先选中该行，
且刷新可能重排列表，因此表单记住 `formProviderID`，协议/适配器行与保存都按 id
回查当前列表：既不会编辑到选中行，也不会因后台刷新改错对象；供应商在表单打开
期间被删掉时，协议行退化为一行提示而不是读空指针。

**详情**：类型行、适配器能力徽标、基础地址、协议版本，以及 编辑 / 探活 / 启用停用 / 删除。

### 3.6 模型 `/models`

**卡片网格展示**（三次修订：表格 → 卡片）。`ui.Grid` 三列等宽；视宽 <900 时两列
（720 的最小窗里三列会把价格裁成 `$0....`，两列后价格与上下文可整行读完），每张卡片：

- 标题为对外名（默认 `{供应商名}/{上游名}`，即客户端请求里的模型 ID），副标题为上游名；
  标题行右侧「复制」按钮把对外名写入系统剪贴板（`ui.Context.WriteClipboard`），
  flash 提示「已复制到剪贴板」；
- 供应商 · 上游协议一行；能力徽标（流式 / 工具 / 视觉）；
- 价格（输入/输出，每百万 token）与上下文 / 最大输出一行；
- 底部：可路由药丸（不可路由时附原因）+ 启停药丸 + 「更多」下拉（编辑/启用/停用/删除），
  与表格页同一交互模型（菜单是窗口覆盖层，不撑卡片）；删除被路由模型引用时
  服务端返回 409，界面以红色 flash 呈现原因。

编辑弹窗与添加弹窗共用同一个表单：供应商在上游协议只读，可改上游名、显示名、
上下文 / 最大输出、输入 / 缓存 / 输出价格（每百万 token），以及「支持识图」
「支持工具调用」「启用」开关；对外模型 ID 保持创建时的值，不随上游名改名。

过滤：关键字（对外名 / 上游名），**本地过滤**——页面整表加载一次，
输入即时过滤内存数据，不触发请求与 spinner。顶部操作：**添加模型** + **从上游拉取**。

**添加弹窗**（Onevra `components.Dialog`，Esc / 点遮罩关闭）：

1. 供应商下拉（全部供应商，默认选中第一个）；
2. 上游模型名与显示名（显示名留空取上游名）；
3. 另起一行展示将对外提供的模型 ID：`{供应商名}/{上游名}`，右侧「复制 ID」
   按钮写入系统剪贴板（上游名为空时禁用），与卡片标题的「复制」同一语义；
4. 「保存」→ `admin.Service.CreateModel`：`publicName` 留空由服务端按契约生成
   `{供应商名}/{上游名}`，上游协议取该供应商当前协议（无协议时回退
   `vendor_native`）；成功后关闭弹窗、flash 提示并刷新卡片网格。

**发现弹窗**（Onevra `components.Dialog`，Esc / 点遮罩关闭）：

1. 供应商下拉：只列适配器 `Capabilities.ModelDiscovery=true` 的供应商；
2. 「拉取模型列表」→ `admin.Service.DiscoverModels`（OpenAI 兼容适配器即
   `GET {baseURL}/v1/models`），后台执行、弹窗内显示进度与错误；
3. 结果列表：每行一个复选框 + 上游名，行尾灰字预览导入后的对外名
   （`{供应商名}/{上游名}`）；已存在的模型标记「已导入」且不可再选；
   支持全选（只影响未导入项）；
4. 「导入所选」→ `admin.Service.ImportModels`：上游协议取该供应商当前协议
   （表单之外的适配器回退 `vendor_native`），公开名留空按契约生成
   `{供应商名}/{上游名}`；
   完成后显示 新建 / 跳过 / 失败 计数并刷新卡片网格。

### 3.6.1 路由模型 `/route-models`

侧栏「网关」组新增独立页（不再折叠在模型页里），因为它是对外发布的另一种模型 ID：

- **卡片网格**（两列）：标题为路由模型 ID `name`，右侧「复制」与「更多」下拉；
  副标题是 `优先级（主备） · N 个成员`，有备注则再加一行；
  成员逐行列出 `供应商 · 对外模型 ID · P{优先级}`，成员停用时附「成员停用」药丸；
  底部是可路由 / 启停药丸；路由启用但成员全不可路由时给出原因提示；
- **更多**：编辑 / 启用停用 / 删除；删除后成员关系随级联消失；
- **新建 / 编辑弹窗**（Onevra `components.Dialog`）：路由模型 ID、备注、启停开关、策略（只读：
  新建为「优先级（主备）」，编辑沿用已存策略）、成员清单；
- **成员清单**：列出**所有供应商的所有模型**（不分组、可滚动），每行复选框 +
  供应商名，勾选后出现优先级输入框（数字越大越先尝试）；提供「全选 / 清空」，
  标题旁显示「已选 N」；至少选一个成员才能保存；
- 保存走 `admin.Service.CreateRouteModel` / `UpdateRouteModel`（成员整体替换）；
  编辑时保留成员的 `enabled` 与 `weight`，桌面端不提供单成员停用；
- 路由模型 ID **不能与已有模型的 `publicName` 相同**，服务端以 409 拒绝，
  弹窗内用红色错误条展示；数据面 `/v1/models` 会把可路由的路由模型一并列出，
  客户端只需拿这一个 ID。

> 契约见 [05 §2.6 / §3.4](05-api-contract.md)。

### 3.7 凭据 `/credentials`

- 按供应商分组的表格：名称 / 密钥（掩码）/ 状态 / 优先级 / 最近使用 / 绑定客户端密钥数 / 操作；
- 状态药丸：`active`（绿）/ `disabled`（灰）/ `exhausted`（橙，附「重置」按钮）；
- 批量导入：多行文本域，`名称,密钥` 或仅密钥；实时统计「将导入 N 枚，重复 M 枚」；
- 一键导入 CLI（CC）：检测 `~/.commandcode/auth.json`，显示掩码预览后导入；
- 固定路由：行内「固定」开关（全局只有一个，互斥）。

### 3.8 客户端密钥 `/keys`

- 表格：名称 / 前缀 / 启用 / 允许模型数 / 允许 IP / 额度（已用/上限）/ 过期 / 最近使用；
- 创建后弹出**明文提示条**（可复制）；从其他页面（如总览引导）创建时先跳到
  `/keys`，保证提示条出现在用户眼前；
  提示条右侧放「复制」与「关闭」按钮：复制经 `ui.Context.WriteClipboard` 写入系统剪贴板
  并用 flash 提示「已复制到剪贴板」，关闭立即清空提示条；
  **离开 `/keys` 页面也自动清空提示条**，明文不会滞留在界面上；轮换产生的新明文走同一提示条；
  明文加密存储、控制面可取回（见 01 §密钥），行菜单「复制」经**二次确认**后再次复制，
  界面文案不得宣称「只显示一次」；
- 轮换：二次确认 → 返回新明文；
- 额度进度条（`quotaTokens>0` 时显示）。

### 3.8.1 对话测试 `/chat`

面向「配好了，能不能用」的验证页，而不是第二个聊天客户端：

- **左侧供应商 → 模型树**：左右两栏是 `ui.Split`，拖动分隔条可加宽选择器；会话头
  最左的折叠按钮把整栏收走，窄窗（< 1000）默认自动收起并以「选择模型」按钮留出口，
  手动展开/收起后以操作者的选择为准。顶部是 `ui.SearchField`（带清除按钮与 Esc，
  匹配展示名 / 对外 ID / 上游名 / 供应商名；供应商名命中时保留整组，命中结果自动展开）；
  每个供应商一行（适配器首字母、
  名称、模型数、可路由圆点），箭头只负责折叠/展开，名称是供应商级选择（展开并选其
  第一个可路由模型，当前模型属于该供应商时保持不变）。展开后按目录顺序列出其模型：
  展示名 + 等宽对外 ID，右侧固定一列 **可路由圆点 + 上下文窗口**（128K / 200K / 1M），
  选中项以强调色行标出并留 3px 品牌条。底部固定当前选择摘要（供应商 / 对外 ID /
  每百万价格 / 能力），不用回树里确认。首屏优先选中第一个可路由模型；刷新后保留
  仍存在的选择，模型消失时回退到可路由 → 启用 → 第一个；
- **右侧会话区**：空态分两种——有模型时给「直接发一条消息试试」与三个示例 prompt
  （点一下填进输入框）；没有供应商或没有可路由模型时，说明原因并给出「前往模型页 /
  新建供应商」的出口。有消息后 `ui.List` 跟随末端，离开末端时输入卡片上方出现
  「回到最新」，点一下回到末尾并恢复跟随；正文收进 **760px 居中阅读栏**：
  首条（以及跨天处）有一条日期分隔线「今天 11:18 · 新会话」；用户消息右对齐气泡
  （右下角时间），回答按正文 12 的 Provider / 模型名 / 时间 / 状态药丸分行显示，
  右上角常驻 **复制** 与 **重试**，正文缩进到名字下方（26px）。回答正文按 Markdown
  渲染（`ui/markdown`：流式用 `Stream`、完成后用 `View`；粗体、列表、表格、链接与
  代码块按语义显示，代码块自带复制按钮），正文下方给出输入 / 输出 / 缓存 / 费用 /
  首字 / 耗时 / finish_reason。生成中的一轮显示「生成中」药丸、已接收字数与已用时长；
  窄窗（按聊天栏实际可用宽度判定，选择器展开时更早触发）自动收起会话头的标题、
  轮次、模型 ID 与键盘提示，清空收成图标，回答头只留模型名（供应商名让位），
  复制 / 重试收成图标；发送中键盘提示让位给等待状态；
- **输入卡片（Onevra `chat.GlassComposer`）**：用 Onevra chat 的玻璃输入框
  （`github.com/oneo-me/onevra/source/components/chat`）替代手绘边框：`GlassComposer`
  提供圆角玻璃卡面、`Lines(1, 10)` 多行编辑器（Enter 发送、Shift+Enter 换行，输入法
  合成期间的 Enter 不提交）和右下角的「发送消息 / 停止生成」胶囊动作（空文本 / 无模型
  时禁用，有内容时强调色填充）。编辑器下方的 `Accessory` 槽位放 `供应商 / 模型` 芯片 +
  **温度 / 最大 tokens** 两个下拉 chip（温度 0 / 0.3 / 0.7 / 1，最大 模型默认 / 1K / 2K /
  4K / 8K）；`Trailing` 在宽窗放 Onevra `ContextMeter` 环形水位（点开面板显示
  `约 T / 128K tokens · N 条 · P%`，口径同前——按最近一次响应实测的输入 + 输出估算，
  含此前成功完成的轮次），窄窗收起；窄窗（<860）且模型选择器展开时 Accessory 只留模型
  芯片（留足名字），温度 / 最大 tokens chips 等选择器收起后回来；`Footer` 是卡外说明行「发送会写入
  `/ui/chat-test` · 失败或停止的一轮不进上下文」，草稿非空时右端补 token 估算。
  **无模型时输入框一并禁用**，占位改「先选择模型，再输入测试消息」，页头的 Enter
  提示也隐藏；发送中空草稿时动作位为「停止生成」，首字前显示等待状态；发送中仍有
  非空草稿时动作位是「发送消息」，按下会取消当前轮（标为已停止、不进上下文）并在
  其 finish 落地后自动发出新草稿；
- **真实数据面**：发送走 `app.TestChat`（`ChatParams` 携带温度与 max_tokens，
  未设置的字段不进请求体），在进程内直接调用 `gateway.Relay`，
  与 `/v1/chat/completions` 共用路由、能力校验、凭据轮换、请求日志与用量记账；
  温度 / max_tokens、模型名、turns、stream 在发送时一起快照，在途请求不随后续 chip
  修改而漂移；生成中「清空」立即取消并释放发送态，迟到的旧 finish 不再影响新一轮；
  `stream=true` 时解析 Relay 编码出的 OpenAI SSE 增量逐字上屏，`stream=false`
  一次性返回。日志端点记为 `/ui/chat-test`，便于在请求日志中区分手动测试；
- **四个状态**（配套稿见画布「10 对话测试 · 状态集」）：空态指路、未选模型禁用输入、
  流式生成中可中断（部分文本 + 生成中药丸 + 已接收字数 / 时长 + 停止）、
  失败带状态码与错误类型 + 重试，并写入
  错误 toast；失败与停止都保留在界面上但不进入下一次请求的上下文，只有成功完成的
  user/assistant 对才携带。

> 发送不经 HTTP 客户端、不要求客户端密钥：桌面端没有 `sk-prune-*`，直接进入
> Relay 才能测到「供应商 + 模型 + 凭据」这条真实链路，同时不额外开鉴权后门。

### 3.9 端点 `/endpoints`

- 内置三条置顶只读行（灰底，`builtin` 徽标，不可编辑/删除）；
- 自定义端点表格 + 编辑抽屉：路径、入站协议、目标（模型/路由模型选择器）、
  是否要求鉴权、限流、超时、启停。

### 3.10 设备指纹 `/fingerprints`

- 顶部「设备档案」：平台/架构/系统版本/伪项目目录/slug/指纹盐是否自定义；
- 每个凭据一张身份卡：thumbmark、machineIdHash、网卡哈希数、osUserHash、hostnameHash、
  gitEmailHash、CPU/核心/内存/时区、下次上报时间、上报结果药丸（指纹 / 生命周期）；
- 说明文字：**同一凭据永远得到同一台设备**，重启不变（决定论派生）。

### 3.11 设置 `/settings`

**左右布局**：左侧是分类列表（服务 / 协议 / 看门狗 / 日志，环境仅在存在被
钉住的键时出现），右侧显示所选分类的明细，保存/重新载入固定在右侧顶部。

| 分类 | 项 |
| :--- | :--- |
| 服务 | 监听地址、端口（改动需重启）、keep-alive、在途上限 |
| 协议 | 请求体上限、流式/非流式空闲超时、默认模型、允许匿名 |
| 看门狗 | 流式空闲超时（秒）、非流式空闲超时（秒）——**界面可编辑，保存后立即对新的上游请求生效**（relay 每次调用读取当前配置快照，无需重启） |
| 日志 | 日志文件、级别、保留天数 |
| 上游 | 模型目录刷新间隔、账号用量刷新间隔、漂移检测间隔 |
| 环境 | 被 ENV 钉住的键（只读展示，来自 `envPinned`） |
| 数据 | 数据目录（只读）、密钥文件状态、导出/导入配置 |

交互细节：

- **脏状态**：任一字段变更即在操作行显示「未保存」药丸；「重新载入」清空脏状态；
- **保存前校验**：端口 1–65535、监听地址非空、在途上限 ≥0、保留天数 ≥1、
  两个看门狗超时 1–3600 秒；校验失败在页面内显示错误条、不提交（不再静默沿用旧值）；
- 保存成功清除脏状态；需重启的键（host/port）照旧以 flash 提示。

### 3.12 关于 `/about`

版本、构建 commit、数据目录、存储降级状态、运行中的适配器清单（含 capability 徽标）、
开源许可与派生声明。

## 4. 组件与设计语言

基础组件见 `ui/components.go`。外观与交互语义优先用 Onevra 的官方控件
（`github.com/oneo-me/onevra/source/components`），本项目只保留薄包装以统一变体、
文案和尺寸：按钮、输入框、下拉、开关、复选、徽标、菜单、弹窗、页签、侧栏行都从
Onevra 进入；MyGo 的 `ui.Table`、图表绘制、KPI 带与页面结构仍由本项目自绘。

| 组件 | 用途 |
| :--- | :--- |
| `surface(children)` / `surfaceWidth(w, children)` | 无内边距面板（Onevra 暖纸 + 1px 发丝线，8 DIP 圆角，无投影）；定宽变体给侧栏式面板 |
| `panelHeader(title, caption, actions)` / `panelBody` / `panelFooter` | 面板三段式：发丝线表头（标题 + 说明 + 右侧动作）、带内边距的主体、发丝线页脚 |
| `dataRow(children)` / `dataRowLast` | 满宽列表行（上下 9 DIP、行间发丝线）；`Last` 去掉末条线 |
| `card(children)` / `panel(title, children)` | 带内边距的内容面（表格外的整块内容） |
| `kpiStrip(cells)` | 一整块表面 + 1px 间隙形成的发丝分隔指标带，窄窗均衡换行 |
| `pill(text, fg, bg)` / `tag` / `outlineTag` | `components.Badge` 的语义色映射：状态药丸 / 标签 / 等宽描边标签；选中行的药丸改用 `AccentText` 半透明底 |
| `statusDot(tone, label)` / `statusBadge(tone, label)` | 一个点 + tooltip 的紧凑状态 / 带底色文字的 Badge |
| `capChip` / `facetChip` | 能力两态 chip（✓/× + 文字）/ 可选 facet；模型能力筛选保留轻量自绘 |
| `secondaryButton` / `primaryButton` / `outlineButton` | Onevra `components.Button` 的 Secondary / Primary / Outline 变体包装 |
| `iconButton` / `primaryIconButton` / `dangerIconButton` / `ghostButton` / `linkButton` | Onevra 按钮变体 + Lucide 图标（`Label` 保留可访问名）；文字链接用 `ButtonLink` |
| `glyphButton(svg, name, tip)` | Onevra `components.IconButton`（Plain）；名称同时是 tooltip 与可访问名 |
| `textField` / `textAreaField` / `selectField` | Onevra `components.TextBox` / `components.Select` 包装（触发器和选项列表都带主题外观） |
| `rowActions` | Onevra `components.IconButton`（省略号）+ `components.MenuButton` + `components.Menu` |
| `emptyState` / `emptyPanel(glyph, …)` / `dashedAction` | 文案空态 / 虚线空态盘（图标 + 原因 + 动作）/ 虚线「再加一个」瓷砖 |
| `noticeLine(tone, text)` / `warnLine(tone, text)` | 行内通知条 / 带图标的警示条（页面错误、表单错误、区块说明） |
| `dialogHeader` / `dialogFooter` | 弹窗的标题行（标题 + 一句说明）与动作行（发丝线 + 右对齐按钮） |
| `errorLine()` | 页面顶部错误条 |
| **`providerForm` / `modelDialog` / `routeDialog` / `keyDialog` / `discoverDialog`** | 五个写操作弹窗，共用 `dialogHeader` / `dialogFooter` / `fieldWith` |

- 间距刻度 4 DIP；正文 13、标签 12、徽标 11（11 只给徽标与 kicker）；
- **图标**：Onevra `icons/lucide` 的 Lucide 集合（`icons.go` 只做稳定命名包装；
  `currentColor` 随文字色，共享 SVG 惰性解析）。侧栏、命令面板、页头与动作按钮同用
  一套 24×24 描边；按钮内嵌图标用 `iconButton` / `primaryIconButton`（Onevra 空标签 +
  Children，并补 `Label`），只有图标的控件用 `glyphButton`（`IconButton`，带名称）；
  图标为装饰件，读屏依靠旁边的文字标签；颜色统一走主题 `Success/Warning/Danger/TextMuted`；
- 表格统一 `ui.Table` + 固定列宽（避免数字变化时抖动）；
- **弹窗**：`components.Dialog` / `components.AlertDialog` 自带淡入缩放（180ms，遵循
  Reduced Motion）、焦点陷阱与 Esc 关闭；删除/轮换确认的按钮结果由 `DialogResult` 给出；
- **加载态**：`components.Spinner(SpinnerRing)`，带「加载中」可访问名；
- 所有异步动作必须有 `loading` 与 `error` 两条路径，失败不吞错。

### 4.1 Onevra 设计 token（2026-12 UI 优化）

视觉系统唯一来源是 `ui/theme.go`：它直接取 `theme.Palette(dark)`（Onevra 的暖纸、
暖炭与陶土强调色），只把控制台的 `FontSize` 固定回 13、`Spacing` 4、滚动条 8。浅色 /
深色是同一结构，只换 token；与 Onevra 官方控件同源，所以手绘 chrome 不会出现第二套配色。

| Token | 浅色 | 深色 | 用途 |
| :--- | :--- | :--- | :--- |
| Background（窗底） | `#FCFBF9` | `#211F1C` | 窗口底、导航轨 |
| Surface（纸面） | `#FEFEFD` | `#2B2925` | workspace 卡片 / 面板 / 表格 |
| SurfaceHover | `#ECEAE4` | `#36332E` | 悬停面、内嵌价格带 |
| SurfacePressed | `#D9D7D2` | `#403C36` | 按下态 |
| Border（发丝线） | `#DEDED5` | `#504B43` | 1px 分层；静态面不叠投影 |
| Text / TextMuted | `#33332F` / `#72726A` | `#EEEAE2` / `#BDB6AA` | 正文 / 标签元信息 |
| Accent（填充） | `#BD481B` | `#ED986E` | 主按钮、选中行整行填充 |
| AccentText | `#FFFFFF` | `#291B14` | 填充之上的文字（深色主题用深字） |
| `accentInk` | `Accent` 本身 | `Accent` 本身 | Onevra 已给深/浅两套可读的强调色：链接、选中图标 |
| `accentWash` | `Background.Mix(Accent, .12)` | 同公式 | 选中 chip、空状态图标底、Badge accent 底 |
| Success / Warning / Danger | `#059669` / `#B45309` / `#B4444C` | `#79BEA1` / `#E6B567` / `#E58F95` | 语义色 |
| Radius | 8 | 8 | 控件圆角；弹窗面板 `Radius × 2` |
| selection / focus | accent 22% / 55% | accent 24% / 80% | 选中文字底 / 焦点环 |

派生色：`railActive = Text.Alpha(.10)`（选中侧栏行的中性洗色，与 Onevra `SidebarItem`
一致）；`textSecondary = Text.Mix(TextMuted, .45)`；`textFaint = TextMuted.Alpha(.70)`；
`infoTone = Accent`（Onevra 调色板的四个语义色里没有 info 槽，流式/SSE 信息 chip
借用强调色，避免再引一套蓝）。

**填充与墨水分开**：`ui.Table` 用 `Accent` 整行填充选中行，单元格必须用 `AccentText`，
浅色主题的 Accent 是陶土深色、AccentText 白；深色主题的 Accent 提亮、AccentText 反转为
深砖色。选中行的文字、药丸都走 `rowColors` / `pillTone` 的 AccentText 分支。

- **字阶（11px 下限，只给徽标与 kicker）**：KPI 数值 22、页头标题 14、卡片标题 13、
  正文 13、标签 12、徽标与表头说明 11（等宽用于 ID / 时间 / 金额 / 时长）；
- **间距** 4 的倍数（4/8/12/16/24/32）；**圆角**：面板与 workspace 卡片 8、Onevra 控件 8、
  Onevra 弹窗面板 16；
- **外壳**：自绘标题条（36px，只放命令面板入口与主题开关）→ 导航轨（铺在窗底上）
  + **workspace 纸卡**（右/下内缩 8px、8px 圆角、1px 发丝线，内含页头 + 页体 + 状态条）；
- **组件族**（`ui/components.go`）：
  - `surface` / `surfaceWidth` —— 无内边距的面板：自带发丝线表头、列表行、页脚；
  - `panelHeader(title, caption, actions)` / `panelBody` / `panelFooter` —— 面板三段式；
  - `dataRow` —— 满宽列表行（上下 9px、行间发丝线），`dataRowLast` 去掉最后一条线；
  - `kpiStrip` —— **一整块表面 + 1px 间隙**形成发丝分隔的指标带（不再是一排独立卡片）；
  - `statusBadge` / `pill` / `tag` / `outlineTag` → `components.Badge`；`capChip` / `facetChip`；
  - `statusDot`（一个点 + tooltip 承载理由）/ `sectionKicker`（小写字母间距的大写标签）/
    `noticeLine` / `warnLine` / `emptyPanel`（虚线空态盘）/ `dashedAction`；
- **表格**：行高 44（两行主列 + 次行），主列 13/600 + 次行 11（展示名 / 对外 ID），
  数字列等宽右对齐；日志表 7 列（时间 / 模型 / 状态 / TTFT / 耗时 / tok/s / 费用），
  端点、token、流式等细节留给右侧详情抽屉；表格在面板内滚动，翻页条始终可见；
  选中行沿用 `ui.Table` 的「强调色整行填充 + AccentText」，详情抽屉跟随选中行；
- **KPI 带**：一整块表面，每格标签 12 / 数值 22 等宽 / 对比行 11 语义色；
  窄窗按**均衡行**换行（5 → 3+2、4 → 2+2、6 → 3+3），不会留下一个被拉长的单元格；
- **页头**：紧凑单行（标题 14 + 副标题 12 + 右侧动作 + 刷新），不用大字报式 hero；
- **侧栏** 200（折叠 56）：品牌在轨顶、分组标题 11、行高 30，选中行用中性 `railActive`
  胶囊 + `accentInk` 图标（不做品牌色填充；展开态的行是 `components.SidebarItemWithSlots`，
  折叠态保留 30px 自绘图标行）；请求日志 / 供应商 / 模型 /
  路由模型 的计数右对齐；底部是地址芯片 + 存储 / 运行时长；
- **反馈分级**：成功 = 右下角 toast 3 秒自动消失；失败 = toast 常驻直到关闭
  （`uiState.flash`）；页面级错误用 `noticeLine`，字段级错误用 `settingsField` 的行内提示；
- **页签**：用量统计的分组维度用 Onevra `components.Tabs`（`TabsHighlight`）；设置分类
  仍用自绘的带计数左列表（需要竖向排布，Onevra Tabs 只横向）。
- **弹窗与抽屉动效**：Onevra `Dialog` 入场 180ms（淡入 + 0.96 scale + 8px 上移）；详情
  抽屉同样 180ms 淡入 + 右侧滑入（`modalDrawer`，Esc / 遮罩 / ✕ 关闭，焦点陷阱交给
  `Modal`）。截图脚本在打开后 `tt.Advance(250ms)` 等它 settle，关闭后也要推进一次让
  退场层消失再拍下一张；`TestFieldHintShowsAsTooltip` 在悬停前同样等入场动画结束。
- **响应式**：最小窗宽 720；视宽 <1000 时侧栏自动折叠为 56 图标轨道（用户偏好仍决定
  宽窗形态）；KPI 带在 <1000 时按 3 / 2 均衡折行，6 格读数要 <1280 才单行（否则「平均
  1,655 token / 次」提示被裁）；总览 / 关于双列在 <1100 改单列（1000 宽的 3/5 列只剩
  ~420px，最近请求表的模型名会被裁）；请求日志与供应商的详情抽屉覆盖在任意
  窗宽的列表之上（不占列宽）、日志 <1040 收成 时间 / 模型 / 状态 / 费用 四列；模型卡片
  <900 时改两列、模型筛选行在 <1100 时拆成
  「搜索 + 能力 facet」/「供应商 + 可路由计数」两行（此前 720 宽会把 facet 挤成省略号）；
  对话页 <1000 收起会话头的
  模型 ID 与键盘提示、供应商名与上下文摘要。手机 393 稿与设计稿「下轮」项（账号用量、
  设备指纹、端点新建表单、日志服务端筛选、客户端密钥编辑）推迟。
- **页面滚动互不继承**：`pageScroll` 的 `gui.Scroll` 以当前页路径为 Key，切页从顶部开始。
  没有这层身份时，上一页的 Scroll 偏移会带到下一页：720 宽的密钥页曾因模型页的滚动
  偏移，把「2 可路由 / 2」的残影画在 `codex-local` 行上。
- **总览·最近请求** 的表格高度按 32px 表头 + 整行 44px 计算，上限 5 行（252px）；旧
  260px 上限按 38px 行高写，44px 行只露出 4 行半。

### 4.2 Onevra 接入范围（2026-12）

参考 [Onevra Components](https://oneo-me.github.io/onevra/docs/components)，本轮把
`github.com/oneo-me/onevra/source`（v0.2026.19）作为 UI 的组件与主题来源，并把
`github.com/egoist/mygo` 从 v0.7.4 升到 v0.10.0（Onevra 要求）。选它的理由：与现有
MyGo 原生界面同栈、无需 webview、纯 Go（依赖仍无 CGO），可以直接替换控件而不改数据层。

| UI 需要 | 采用 | 说明 |
| :--- | :--- | :--- |
| 配色、圆角、语义色 | `theme.Palette(dark)` | 浅色暖纸 / 深色暖炭 / 陶土强调；`ui/theme.go` 只保留字号 13、Spacing 4、滚动条 8 |
| 按钮 | `components.Button` 的 Primary/Secondary/Outline/Ghost/Link | 全部旧 `gui.Button` / `gui.PrimaryButton` 已替换 |
| 图标按钮 | `components.IconButton`（Plain / Compact） | 页头刷新、主题切换、行内 "更多"、路由成员上下移/移出、聊天折叠与清空 |
| 文本输入 | `components.TextBox` | 单行 `textField` / 多行 `textAreaField`，沿用 MyGo 的 Placeholder/Lines/Label 链式属性 |
| 对话输入 | `components/chat.GlassComposer` + `ComposerOptions` 插槽 | Accessory 放模型 / 采样 chips，Trailing 放 `chat.ContextMeter`，Footer 放说明行；见 §3.8.1 |
| 下拉选择 | `components.Select` | `selectField`：Onevra 触发器 + 主题化 Popup 项；日志端点/状态/每页、模型筛选、供应商表单、设置日志级别、用量区间 |
| 开关、复选 | `components.Switch` / `components.Checkbox` | 表单与实时刷新/聊天流式；聊天与页头用 Compact 开关 |
| 徽标 | `components.Badge` | `pill`/`tag`/`outlineTag`/`statusBadge`/`countBadge` 统一用 Badge 的语义色，字号与内边距交给库 |
| 菜单 | `components.MenuButton` + `components.Menu` | 行操作和聊天温度/最大 token 预设；菜单项 API 与原 `gui.Menu` 一致，删除项仍走确认 |
| 弹窗 | `components.Dialog` / `components.AlertDialog` | 六个写操作弹窗 + 确认框；自带玻璃面板、焦点陷阱、Esc/遮罩关闭与 180ms 入场/退场 |
| 页签 | `components.Tabs`（`TabsHighlight`） | 用量统计的按天/每日模型/按模型/按供应商/按密钥 |
| 侧栏行 | `components.SidebarItemWithSlots` | 展开态导航行（选中态 + leading 图标 + trailing 计数）；折叠轨保留自绘图标行 |
| 加载态 | `components.Spinner`（`SpinnerRing`） | 页头刷新中、聊天等待上游、模型发现 |
| 图标 | `icons/lucide` | `icons.go` 的 24 个图标改为 Lucide 访问器；主题图标按明暗返回 Moon/Sun |

未交给 Onevra 的部分与原因：`ui.Table`（需要既有选中行整行 Accent 与列宽行为）、
仪表带/柱状图/KPI 数字（产品化构图）、`noticeLine`/`emptyPanel` 等页面骨架
（无对应 Onevra 组件）；`capChip` 与 `facetChip` 是轻量过滤片，保留自绘。它们都从
同一套 Onevra token 取色，视觉上仍属于同一系统。

行为变化：Dialog 有入场/退场动画，自动化测试在打开后要 `tt.Advance(250ms)` 再找小目标
（`TestFieldHintShowsAsTooltip`）；旧自绘圆按钮的两条测试随 `chat.GlassComposer` 接入退役，
改由 `TestChatComposerUsesOnevraActionRow` / `TestChatComposerEnterSendsShiftEnterNewlines`
覆盖；`TestSelectedRowPalette` 改用 `appTheme(false)` 并锁定 Onevra 调色板
（新增 `TestAppThemeComesFromOnevra`）。数据面、API 契约与 `internal/` 无变化。

## 5. 状态与刷新

- `uiState` 持有每个页面的数据与选择态（`logs/logList/logSelected`…）；
- 页面切换时**按需加载**（首次进入拉数据，之后用缓存 + 手动刷新按钮）；
- 全局「刷新」按钮在页头右上，刷新当前页；
- 总览与账号用量有后台轮询（`reloadQuiet`，不显示 loading，避免闪烁）；
  `/logs` 的轮询受「实时刷新」开关控制（§3.2）；
- 写操作成功后局部重取（不整页刷新）；
- **后台加载带请求序号**：只应用最新一次结果，慢返回不会覆盖新筛选；
  适配器目录随 `fetched` 回传、在主线程落地（无数据竞争）；
- 模型搜索是本地过滤（§3.6），不打存储。

### 5.1 表格操作列与详情抽屉（三次修订）

**操作收进每行的下拉菜单。** 三个表格管理页（供应商 / 凭据 / 客户端密钥）
的表格最后一列是固定的「操作」列，每行一个紧凑的 Onevra `IconButton`
（省略号图标，可访问名「更多」）+ `MenuButton` 菜单。菜单由 Onevra Popover 画成
窗口覆盖层，不占行内布局，因此不会撑高或裁剪行。模型页是卡片网格（§3.6），
每张卡片底部放同样的「更多」下拉。

```
筛选/工具栏
表格（只读列 + 操作列[更多 ▾]）
点击行 → 右侧滑出模态详情抽屉（请求日志接同一形态）
抽屉: 状态徽标 + 信息行 + 固定页脚动作；✕ / Esc / 遮罩关闭
```

- 供应商：编辑 / 探活 / 启用停用 / 删除；
- 模型：启用停用；
- 凭据：固定到路由首选项 / 重置为可用 / 停用 / 删除；
- 客户端密钥：轮换 / 删除。

**详情改为统一的模态抽屉。** 供应商与请求日志不再各占一段列宽或落到表下，而是点行后
从右侧滑出的同一个 `modalDrawer`（`ui/drawer.go`，请求 360 / 供应商 400 DIP）：暗色
遮罩 + `Overlay` 层的 `Modal` 面板，`RoleDialog` 以标题命名，焦点陷阱与焦点归还由 MyGo
负责；标题栏 ✕、`Esc`、点遮罩走同一个 `OnClose`，面板内部点击不关闭。正文滚动、页脚
固定：请求详情保留「复制请求 ID」，供应商详情保留 编辑 / 探活 / 启停 / 删除。列表在
抽屉下保持全宽，选中行仍高亮；打开期间 `dialogOpen()` 让窗口快捷键让位。选中行跨刷新
按 id 保留（日志原本如此，供应商本轮补上）：刷新或列表重排后抽屉仍指着同一个对象，
对象被删（如删除当前供应商）即关闭，而不会滑到下一行。任意窗宽同一形态，720 宽也
覆盖在列表上，不占用也不下推表格。

**危险操作二次确认。** 删除供应商 / 模型 / 路由模型 / 凭据 / 客户端密钥，以及轮换
客户端密钥，一律先弹 Onevra `components.AlertDialog`（见 `ui/chrome.go`）：标题点名对象，正文写影响
范围与「不可撤销」，按钮「取消 / <动作>」，默认焦点在确认键。Esc 或取消丢弃动作；
服务端的删除守卫（启用模型、路由成员引用）仍会拦截并给出原因。

**选中行的对比度。** `ui.Table` 选中行整行填充主题 `Accent`（浅色暖陶土 / 深色浅陶土），
单元格文字若仍用 `Text`/`TextMuted` 会看不清。因此单元格回调一律用
`rowColors(c, selected)` 取色：选中行主/次文字都转为 `AccentText`（浅色主题白字、
深色主题深字），状态 Badge 用 `pillTone` 转为 AccentText + 半透明 AccentText 底。
日志页的状态色同理。

### 5.2 标题栏避让（实现后修订）

窗口使用 `TitleBarHiddenInset`，系统窗口按钮浮在自绘图层的右上角。
标题栏必须按 `c.TitleBar()` 的 `Left/Right` 内边距布内容，否则「刷新」之类的控件
会画到关闭按钮下面（实测截图里刷新按钮与 ✕ 重叠）。

现在：标题栏只放品牌与运行状态；「刷新」移到页头右侧；
右侧预留 `bar.Right + spM`。

### 5.3 表单描述：图标 + tooltip（五次修订）

字段的备注/描述不再占一行灰字：标签右侧放一个 12px 的 info SVG 图标
（`ui.Icon`，随文字色渲染为 `TextMuted`），描述文字经 `Element.Tooltip`
在悬停或键盘聚焦时显示。`fieldWith` 统一实现，设置页与供应商表单都遵守；
弹窗级别的说明（如「先选类型再选协议或适配器…」）收进标题旁的同款图标。
图标带 `Label("<字段名>说明")`，读屏与测试都能定位。

## 6. 导航与快捷键

| 快捷键 | 动作 |
| :--- | :--- |
| `Ctrl/Cmd + K` | 命令面板（`palette.go`：搜索页面、新建供应商/模型/密钥、刷新当前页） |
| `Ctrl/Cmd + R` | 刷新当前页 |
| `Ctrl/Cmd + 1..9` | 跳转到第 N 个导航项 |
| `Ctrl/Cmd + \` | 收起/展开侧栏（避开文本编辑器的 emacs 键位，`Cmd+B` 是光标左移） |
| `Esc` | 关闭弹窗/确认框/命令面板 |

- 命令面板是导航之外的统一入口：一个搜索框按子串过滤页面与动作，条目 =
  「跳转 · 页面」+ 全局动作；任何弹窗打开时这些快捷键都让位，不会作用于下层页面；
- 侧栏行可聚焦，**Enter / Space 与点击等效**；可点击的行（健康度、面板条目）
  使用指针光标提示。

## 7. 空状态与首次使用

首次启动（无供应商）时，总览页展示**引导卡**：

```
三步接入
 1. 新建供应商：选类型 → 填基础地址 → 加上游密钥
 2. 拉取或新建模型，确认它可路由
 3. 创建客户端密钥，把下游工具的 Base URL 指向 http://127.0.0.1:3050
[ 新建供应商 ]  [ 创建客户端密钥 ]  [ 复制服务地址 ]
```

主按钮直接打开新建供应商弹窗；另两个分别跳 `/keys` 与复制服务地址。

每个列表页的空状态都必须给出**下一步动作**，而不是只显示「暂无数据」：
供应商/路由模型页空状态内嵌主按钮，模型页内嵌「添加模型 / 从上游拉取」，
凭据页给出「前往供应商页」；搜索无结果时与「目录为空」区分文案。

## 8. 未来：如果要做 Web UI

本期不做。若未来需要，方案已预留在 [02 §8](02-architecture.md)：

- `web/`（React + Vite）构建产物 `embed.FS` 内嵌进 `prune-server`；
- 控制面沿用 [05](05-api-contract.md) 同一套 `/admin/api/*`，UI 只是另一个消费者；
- 桌面原生 UI 与 Web UI 并存，共用业务层（`internal/admin`）。

## 9. 验收

1. 供应商向导由 `/admin/api/adapters` 驱动：后端加一个假适配器，界面自动出现新卡片与动态表单；
2. 无可用凭据的供应商，在总览健康度表与模型可路由列**同时**可见原因；
3. 日志实时尾巴可开可关，断开后自动重连（3 次退避）；
4. 账号用量页在无 `AccountUsage` 适配器时**整个导航项消失**；
5. 所有写操作失败都有错误条，且不清空用户已填内容；
6. `ui.NewTester` 覆盖：导航切换、空状态、错误条、表格行渲染、向导步骤前进/后退。
