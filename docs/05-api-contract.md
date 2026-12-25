# 05 · 接口契约（唯一事实源）

| 项目 | 内容 |
| --- | --- |
| 文档编号 | DOC-05 |
| 版本 | v1.0 |
| 日期 | 2026-11-07 |
| 上游 | [01](01-requirements.md) · [02](02-architecture.md) · [03](03-provider-adapter.md) · [04](04-protocol-conversion.md) |
| 约定 | **改接口先改本文档**；控制面使用统一响应包；数据面遵循协议官方格式 |

---

## 1. 通用约定

### 1.1 控制面响应包

保持简单：不引入业务码包。

```json
{ "ok": true, "data": { } }
```

错误：

```json
{ "error": "provider name already exists", "code": "conflict", "field": "name" }
```

| 字段 | 说明 |
| :--- | :--- |
| `error` | 人类可读消息（英文，稳定，客户端可匹配） |
| `code` | 机器可读：`bad_request` / `unauthorized` / `forbidden` / `not_found` / `conflict` / `internal` |
| `field` | 可选，表单字段名，便于 UI 高亮 |

HTTP 状态：`400 / 401 / 403 / 404 / 409 / 500`。
分页：`{ "rows": [], "total": 0, "limit": 20, "offset": 0 }`。

### 1.2 数据面响应

- **成功**：按入站协议返回官方响应体（`application/json` 或 `text/event-stream`），不包响应包；
- **失败**：各协议自己的错误体（`{"error":{"message","type","code?"}}`），HTTP 状态按 [03 §8](03-provider-adapter.md)；
- 响应头回填：`X-Request-ID`、`X-Adapter-Kind`、`X-Provider`、`X-Model`、`X-Usage-Tokens`（非流式）；转换降级时另有 `X-Prune-Warnings`（P34）。

### 1.3 鉴权

| 面 | 凭据 | 免鉴权 |
| :--- | :--- | :--- |
| 控制面 `/admin/api/*` | `Authorization: Bearer <PRUNE_ADMIN_TOKEN>`（仅请求头，URL 参数不接受） | 未设 token 时放行，但仅限回环监听且 `Host` 在白名单内；非回环监听且未设 token 时服务拒绝启动 |
| 数据面 `/v1/*` | `Authorization: Bearer sk-prune-*` 或 `x-api-key` | `endpoint.auth_required=false` 或 `allowAnonymous=true` |

- 控制面所有请求校验 `Host` 白名单：回环地址、`localhost`（含 `*.localhost`）或显式配置的监听主机名/IP；不在白名单且未携带有效 token 的请求返回 403（防 DNS rebinding：恶意域名解析到本机时 `Origin` 与 `Host` 仍同源，只有白名单能拦）。携带有效 token 的请求不受白名单限制（跨站页面无法伪造 `Authorization` 头）；
- 控制面请求校验 `Origin` 与 `Host` 同源（所有方法，含 GET/HEAD）；`Sec-Fetch-Site: cross-site` 一律拒绝，写操作另拒绝 `same-site`；
- token 只接受 `Authorization: Bearer` 请求头，不接受 URL 参数（避免进日志/历史记录）；比较使用常数时间比较；
- 数据面 Key 校验顺序：**格式 → hash 命中 → 启用 → 未过期 → IP 白名单 → 模型许可 → 额度**；
  任一步失败统一返回，不泄漏具体失败点（除 429 额度外）。

## 2. 控制面接口

### 2.1 概览

#### `GET /admin/api/overview`

```json
{
  "version": "0.3.0",
  "startedAt": 1793500000000,
  "uptimeSec": 3600,
  "host": "127.0.0.1",
  "port": 3050,
  "degraded": false,
  "inflight": 2,
  "providers": { "total": 2, "enabled": 2, "routable": 2 },
  "credentials": { "total": 5, "active": 4, "exhausted": 1 },
  "models": { "total": 18, "enabled": 17, "routable": 15 },
  "clientKeys": { "total": 3, "active": 3 },
  "today": { "requests": 120, "errors": 2, "inputTokens": 41000, "outputTokens": 9000, "cachedTokens": 12000, "cost": 0.82 },
  "last24h": { "points": [{ "ts": 1793496400000, "requests": 5, "inputTokens": 800, "outputTokens": 200 }], "peak": 12, "total": 120 },
  "adapters": [
    { "kind": "command_code", "capabilities": { "stream": true, "tools": true, "vision": true, "fingerprint": true, "quota": true, "protocolVersion": "1.53.1" } }
  ]
}
```

### 2.2 适配器元信息

#### `GET /admin/api/adapters`

控制面渲染「新建供应商」表单用，**完全由注册表驱动**。

```json
{
  "rows": [
    {
      "kind": "command_code",
      "label": "Command Code",
      "accessMode": "reverse_proxy",
      "capabilities": { "stream": true, "tools": true, "vision": true,
                        "modelDiscovery": true, "accountUsage": true,
                        "fingerprint": true, "sessionAffinity": true,
                        "quota": true, "protocolVersion": "1.53.1" },
      "configSchema": [
        { "key": "apiBase", "label": "API 根地址", "type": "string",
          "default": "https://api.commandcode.ai", "required": true,
          "description": "留空则使用供应商 BaseURL" },
        { "key": "cliMode", "label": "CLI 模式", "type": "select",
          "default": "agent", "options": ["agent", "chat"], "required": false },
        { "key": "projectDir", "label": "伪工作目录", "type": "string",
          "default": "C:\\Users\\dev\\projects\\app", "required": false,
          "description": "决定指纹与项目 slug，改动会改变设备身份" }
      ]
    },
    { "kind": "openai_compatible", "label": "OpenAI 兼容", "accessMode": "api", "capabilities": { "...": true }, "configSchema": [] }
  ]
}
```

`accessMode` 是接入方式分类：`api`（持密钥直连供应商 API）/ `reverse_proxy`
（经逆向的客户端/服务中转）。它是适配器的固有属性，由注册表派生，**只读**；
未声明的适配器默认 `api`。

### 2.3 供应商

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| GET | `/admin/api/providers?limit&offset&enabled&kind` | 列表（`credentialCount`、`modelCount`、`routable`、`lastProbe`） |
| GET | `/admin/api/providers/{id}` | 详情（含 `adapterConfig` 与 `status` 摘要） |
| POST | `/admin/api/providers` | 创建 |
| PUT | `/admin/api/providers/{id}` | 更新（`adapterConfig` 整体替换） |
| DELETE | `/admin/api/providers/{id}` | 删除（有启用模型 → 409） |
| POST | `/admin/api/providers/{id}/probe` | 连通性测试 |
| GET | `/admin/api/providers/{id}/status` | 适配器运行时状态（`StatusProvider`） |
| POST | `/admin/api/providers/{id}/discover-models` | 拉取上游模型目录（`ModelDiscovery`） |
| POST | `/admin/api/providers/{id}/refresh` | 触发适配器刷新（CC：模型目录 + 账号用量） |

创建/更新 body：

```json
{
  "name": "Command Code 主号",
  "kind": "command_code",
  "baseUrl": "https://api.commandcode.ai",
  "enabled": true,
  "weight": 1,
  "timeoutMs": 0,
  "proxyUrl": "",
  "allowPrivateUpstream": false,
  "extraHeaders": { "x-custom": "1" },
  "adapterConfig": { "cliMode": "agent", "projectDir": "C:\\Users\\dev\\projects\\app" },
  "remark": ""
}
```

响应（详情）：

```json
{
  "id": 1, "name": "Command Code 主号", "kind": "command_code", "accessMode": "reverse_proxy",
  "baseUrl": "https://api.commandcode.ai", "enabled": true, "weight": 1,
  "timeoutMs": 0, "proxyUrl": "", "allowPrivateUpstream": false, "extraHeaders": {}, "adapterConfig": { "cliMode": "agent" },
  "remark": "", "createdAt": 1793500000000, "updatedAt": 1793500000000,
  "credentialCount": 3, "activeCredentialCount": 2, "modelCount": 12, "enabledModelCount": 12,
  "routable": true, "routableReason": "",
  "status": {
    "protocolVersion": "1.53.1",
    "drift": { "lastCheckedAt": 1793500000000, "latestVersion": "1.58.1", "changed": true, "lastError": null },
    "fingerprintsReportedAt": 1793500000000,
    "accountUsageFetchedAt": 1793500000000
  }
}
```

供应商出参的 `accessMode` 与适配器目录同源（随 kind 派生、只读）；
创建/更新 body **不接受**该字段，kind 不可变意味着分类也不可变。

`allowPrivateUpstream`（P35，默认 `false`）是供应商级显式开关：为 `false` 时
上游出网拒绝回环/私网/链路本地地址（域名解析结果一并校验，防 DNS rebinding
指向内网），BaseURL 字面量为私网地址时创建/更新直接 400；本地模型等确需
本机/LAN 上游时置 `true`（桌面表单有对应开关）。云元数据地址
（`169.254.169.254`、`fd00:ec2::254`、`100.100.100.200`、`metadata.google.internal`）
**恒拒绝**，开关打开也不放行。旧库迁移时，BaseURL 已是私网字面量的既有
供应商自动置 `true` 保可用，界面上可见、可关。上游重定向只跟随同主机
GET/HEAD（最多 5 跳，剥离 `Cookie`），跨主机或非 GET 的 3xx 原样返回给
调用方，鉴权头与自定义 Header 不跨主机发送。probe 的 `detail` 只回状态类
摘要，不回显上游响应体原文。

`weight` 是供应商级权重（P25 起真正生效）：只在 `weighted` 路由模型里作为
成员权重的乘数（见 §2.6），不影响 `priority` 路由与普通模型。取值范围
`0..10000`，`<=0` 按 1 计；桌面供应商表单不暴露该字段（经 API 设置时，
路由模型卡片会标注乘数），避免与成员权重两处都能改、语义打架。

`GET /providers/{id}/status` 返回适配器自定义结构（CC 示例）：

```json
{
  "protocolVersion": "1.53.1",
  "drift": { "lastCheckedAt": 0, "latestVersion": null, "changed": false, "lastError": null },
  "credentials": [
    { "credentialId": 1, "name": "主号", "thumbmark": "ab12…",
      "nextInitAt": 1793532800000,
      "fingerprintReport": { "ts": 1793500000000, "ok": true },
      "lifecycleReport":    { "ts": 1793500000000, "ok": true },
      "window": { "blocked": false, "source": null, "window": null, "until": null } }
  ],
  "modelCatalog": { "source": "dynamic", "count": 74, "fetchedAt": 1793500000000 }
}
```

`POST /providers/{id}/probe` 响应：

```json
{ "ok": true, "status": 200, "durationMs": 231, "detail": "{\"ok\":true,...}", "models": 74 }
```

`POST /providers/{id}/discover-models` 响应（候选，不落库）：

```json
{ "source": "dynamic", "rows": [ { "id": "deepseek/deepseek-v4-flash", "name": "DeepSeek V4 Flash", "plan": "go", "exists": true } ] }
```

### 2.4 凭据

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| GET | `/admin/api/credentials?providerId&status` | 列表（`secret` 恒掩码） |
| POST | `/admin/api/credentials` | 创建 `{providerId,name,secret,priority,expiresAt,remark}` |
| PUT | `/admin/api/credentials/{id}` | 更新（`secret` 传掩码/空 → 不改） |
| DELETE | `/admin/api/credentials/{id}` | 删除（若被 pin 固定则一并清除 pin） |
| POST | `/admin/api/credentials/{id}/status` | `{status: "active"|"disabled"|"exhausted"}` |
| POST | `/admin/api/credentials/{id}/test` | 单凭据探活（CC：whoami） |
| POST | `/admin/api/credentials/batch` | `{providerId,text}` 批量导入 |
| POST | `/admin/api/credentials/import-cli` | 从 `~/.commandcode/auth.json` 导入（CC） |
| GET | `/admin/api/credentials/{id}/usage` | 账号用量（CC，缓存读） |
| POST | `/admin/api/credentials/{id}/usage/refresh` | 强制刷新单个 |
| POST | `/admin/api/credentials/usage/refresh` | 强制刷新全部 |
| POST | `/admin/api/credentials/pin` | `{id|null}` 固定用于路由的凭据 |

凭据行：

```json
{ "id": 1, "providerId": 1, "providerName": "Command Code 主号", "providerKind": "command_code",
  "name": "主号", "secret": "user_abc1…wxyz", "masked": true,
  "enabled": true, "status": "active", "priority": 0, "pinned": false,
  "cooldownUntil": 1793500030000,
  "expiresAt": null, "lastUsedAt": 1793500000000, "createdAt": 1793500000000 }
```

`cooldownUntil`（P25）仅在凭据处于短冷却时出现：Unix 毫秒的冷却结束时刻，
内存态、不落库、重启即清。它与 `status=exhausted`（信用耗尽，落库、需人工
重置）及额度窗口阻塞（适配器判定、内存态、到窗口重置）是三件不同的事：
冷却由瞬时限速（429/529 类判定）或连续网络错误触发，指数退避 30 秒起、
5 分钟封顶（细则见 §3.7）；冷却中的凭据在有其他可用凭据时被路由跳过，
全部冷却时数据面返回 429（`Retry-After` 为最早冷却剩余秒数），不静默
改用冷却中的凭据、也不降级成功。凭据页据此显示冷却剩余。

批量导入结果：

```json
{ "created": [ { "id": 5, "name": "account-5" } ], "existing": [ { "id": 2, "name": "account-2" } ], "unmatchedLines": 0 }
```

账号用量行（CC）：

```json
{ "credentialId": 1, "name": "主号", "status": "active", "fetchedAt": 1793500000000, "error": null,
  "pinned": false,
  "data": {
    "whoami": { "userName": "u", "email": "u@example.com", "orgId": "org_1" },
    "plan": { "id": "individual-go", "name": "Go", "status": "active", "daysRemaining": 12, "monthlyTotal": 10 },
    "credits": { "monthly": 3.2, "purchased": 0, "free": 0, "totalRemaining": 3.2, "belowThreshold": false },
    "period": { "totalCount": 210, "successRate": 0.98, "totalCost": 6.8, "totalTokens": 1200000 }
  } }
```

### 2.5 模型

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| GET | `/admin/api/models?providerId&enabled&q&limit&offset` | 列表 |
| GET | `/admin/api/models/{id}` | 详情 |
| POST | `/admin/api/models` | 创建 |
| PUT | `/admin/api/models/{id}` | 更新 |
| DELETE | `/admin/api/models/{id}` | 删除（被引用 → 409） |
| POST | `/admin/api/models/import` | `{providerId, rows:[{upstreamName,displayName?,protocol?,prices?}]}` 批量导入 |

模型行：

```json
{
  "id": 10,
  "providerId": 1, "providerName": "Command Code 主号", "providerKind": "command_code",
  "displayName": "DeepSeek V4 Flash",
  "publicName": "Command Code 主号/deepseek/deepseek-v4-flash",
  "upstreamName": "deepseek/deepseek-v4-flash",
  "upstreamProtocol": "vendor_native",
  "inputPrice": 0, "outputPrice": 0, "cachedInputPrice": 0,
  "contextWindow": 128000, "maxTokens": 64000,
  "supportsStream": true, "supportsTools": true, "supportsVision": true,
  "enabled": true, "sort": 0,
  "routable": true, "routableReason": ""
}
```

请求体（创建/更新）：

```json
{
  "providerId": 1, "displayName": "DeepSeek V4 Flash",
  "publicName": "", "upstreamName": "deepseek/deepseek-v4-flash",
  "upstreamProtocol": "vendor_native",
  "inputPrice": 0.5, "outputPrice": 1.5, "cachedInputPrice": 0.1,
  "contextWindow": 128000, "maxTokens": 64000,
  "supportsStream": true, "supportsTools": true, "supportsVision": true,
  "enabled": true, "sort": 0, "remark": ""
}
```

> `publicName` 留空时按 `{provider.name}/{upstreamName}` 生成；一旦被客户端密钥或路由模型引用，
> 修改 `publicName` 需二次确认。

### 2.6 路由模型（可选能力）

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| GET | `/admin/api/route-models` | 列表（含成员） |
| POST | `/admin/api/route-models` | `{name,strategy,members:[{modelId,priority,weight}]}` |
| PUT | `/admin/api/route-models/{id}` | 更新（成员整体替换） |
| DELETE | `/admin/api/route-models/{id}` | 删除 |

```json
{ "id": 1, "name": "fast", "strategy": "weighted", "enabled": true,
  "members": [ { "id": 1, "routeModelId": 1, "modelId": 10, "priority": 1, "weight": 3,
                 "enabled": true, "displayName": "DeepSeek V4 Flash",
                 "publicName": "OpenAI 主号/deepseek/deepseek-v4-flash",
                 "providerName": "OpenAI 主号", "providerKind": "openai_compatible",
                 "providerWeight": 1 } ] }
```

- `name` 是数据面对外 ID：客户端在 `model` 字段原样回传即可，无需知道成员模型。
  **不得与任何模型 `publicName` 相同**（数据面先解析普通模型，同名路由将不可达）；
  冲突返回 409，`field=name`。
- `strategy=priority`：成员按 `priority` 降序、同序按成员 id 升序依次尝试，
  取第一个有可用凭据的成员；某成员不可路由（供应商停用、无可用凭据、
  凭据全部额度窗口阻塞或冷却中）时自动跳到下一个。`weight` 不参与。
- `strategy=weighted`（P25 生效）：在**当前有可用凭据的成员**之间做平滑
  加权轮询（确定性序列，同一可用集合与权重下分布严格按比例交错，不用
  随机数）；成员有效权重 = `members[].weight × providerWeight`，两者
  `<=0` 均按 1 计。成员权重写入时 `<=0` 归一为 1、上限 10000（超限 400）。
  不可用成员不参与本轮轮询、也不消耗轮次；恢复后按原轮询状态继续。
  平滑轮询同分时以 `priority` 降序、成员 id 升序决胜。会话粘性命中时
  不推进轮询（见 §3.7）。
- `members[].enabled=false` 的成员不参与路由；路由模型本身 `enabled=false`
  时整个 ID 不可用。
- 成员可来自不同供应商；修改成员集合走 PUT（整体替换）。

### 2.7 客户端密钥

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| GET | `/admin/api/client-keys` | 列表 |
| POST | `/admin/api/client-keys` | 创建（响应含一次性明文 `token`） |
| PUT | `/admin/api/client-keys/{id}` | 更新（名称/白名单/IP/额度/过期） |
| DELETE | `/admin/api/client-keys/{id}` | 删除 |
| POST | `/admin/api/client-keys/{id}/rotate` | 轮换（返回新明文） |
| POST | `/admin/api/client-keys/{id}/reset-usage` | 用量归零 |

```json
{ "id": 1, "name": "codex-local", "keyPrefix": "sk-prune-abcd…",
  "enabled": true, "allowedModels": [], "allowedIps": ["127.0.0.1/32"],
  "quotaTokens": 0, "quotaUsed": 12000, "expiresAt": null,
  "lastUsedAt": 1793500000000, "createdAt": 1793500000000 }
```

创建响应额外含：`{ "token": "sk-prune-<32hex>" }`（**仅此一次**）。

### 2.8 端点

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| GET | `/admin/api/endpoints` | 列表（含内置三条只读项，`builtin: true`） |
| POST | `/admin/api/endpoints` | 创建 |
| PUT | `/admin/api/endpoints/{id}` | 更新 |
| DELETE | `/admin/api/endpoints/{id}` | 删除（内置不可删） |

```json
{ "id": 4, "name": "Claude Code 入口", "path": "/cc/v1/messages",
  "inboundProtocol": "anthropic", "targetType": "model", "targetId": 10,
  "authRequired": true, "ratePerMin": 0, "timeoutMs": 0, "enabled": true, "builtin": false }
```

### 2.9 日志与用量

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| GET | `/admin/api/logs?limit&offset&endpoint&status&providerId&model&clientKeyId&from&to` | 分页 |
| GET | `/admin/api/logs/stream` | SSE 实时流 |
| GET | `/admin/api/usage?from&to&groupBy=day\|dayModel\|model\|provider\|clientKey` | 聚合；`from/to` 为本地日历日 `YYYY-MM-DD`（闭区间），`day` 桶同为本地日；`dayModel` 为每日 × 每模型一行（行同时带 `day` 与 `model`，按日期倒序、模型名升序） |
| GET | `/admin/api/usage/summary?from&to` | 汇总卡（请求数 / 成功率 / token / 费用），日界同上 |

日志行：

```json
{ "id": 9001, "ts": 1793500000000, "endpoint": "/v1/chat/completions",
  "inboundProtocol": "openai_chat", "providerId": 1, "providerKind": "command_code",
  "providerName": "Command Code 主号", "model": "deepseek/deepseek-v4-flash",
  "clientKeyId": 1, "clientKeyName": "codex-local", "credentialId": 2,
  "statusCode": 200, "stream": true, "durationMs": 4210, "ttftMs": 380,
  "inputTokens": 1200, "outputTokens": 300, "cachedTokens": 800,
  "tokensPerSecond": 78.07, "cost": 0.0009, "estimated": false,
  "finishReason": "stop", "errorType": null, "clientDisconnected": false,
  "privacy": { "action": "redact", "hits": { "email": 1, "common_secret": 2 } },
  "warnings": ["a tool definition had no name and was dropped"],
  "attempts": [
    { "seq": 1, "providerId": 1, "providerName": "Command Code 主号",
      "model": "deepseek/deepseek-v4-flash", "credentialId": 2,
      "outcome": "quota_credit", "errorType": "credit", "statusCode": 402,
      "durationMs": 312, "sticky": "", "rotated": true },
    { "seq": 2, "providerId": 1, "providerName": "Command Code 主号",
      "model": "deepseek/deepseek-v4-flash", "credentialId": 3,
      "outcome": "success", "errorType": "", "statusCode": 200,
      "durationMs": 4210, "sticky": "", "rotated": false }
  ] }
```

`privacy` 是隐私脱敏审计摘要（P24）：仅当该请求开启了脱敏且有命中时出现，
`action` 为 `redact|block|warn`，`hits` 为每类命中次数。**绝不包含原文、
占位符或映射关系**；未开启或零命中时该字段缺省。

`warnings`（P34）是该请求的转换降级告警全文数组，仅当有告警时出现；
与数据面响应头 `X-Prune-Warnings` 同源。告警只描述字段级降级，
不含请求正文与密钥。

`attempts`（P25）是该请求每次上游尝试的明细，按 `seq` 升序；没有打到
上游的请求（隐私拦截等）与 P25 之前的旧日志为空数组。每条含供应商
（id + 名称快照）、对外模型名、凭据 id、结果、状态码与该次尝试耗时
（末次尝试计到请求结束）。`outcome` 取值：`success`（成功）/
`quota_credit`（信用耗尽）/ `quota_window`（额度窗口到顶）/
`rate_limited`（瞬时限速 429/529 类）/ `network_error`（传输层失败或
响应读取超时）/ `upstream_error`（其余上游失败，含流截断、零输出）/
`client_disconnected`（客户端断开）。`errorType` 为额度判定种类或
网关错误类型，可空。`rotated=true` 表示这次尝试触发了额度轮转、
随后还有下一次尝试。`sticky` 为会话粘性标记：`hit`（命中既有绑定）/
`reselected`（绑定目标不可用、已重选）/ 空（无会话线索、粘性关闭或
尚无绑定）。**attempts 绝不包含请求/响应正文、错误消息原文与任何密钥。**

`tokensPerSecond` 是该请求的生成速度（派生字段，不落库）：`ttftMs` 为首个
输出 token（thinking / 文本 / 工具调用任一）到达时间。流式且
`outputTokens > 1` 且 `durationMs > ttftMs > 0` 时
`(outputTokens - 1) / ((durationMs - ttftMs) / 1000)`，即首 token 之后其余
输出（含 reasoning token）的产出速率；其余情况（非流式、无首 token 时间、
`outputTokens = 1`、`ttftMs >= durationMs`）回退
`outputTokens / (durationMs / 1000)`。无输出或耗时为 0 时为 `0`。

### 2.10 设置

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| GET | `/admin/api/settings` | 当前设置（密钥类只回 `has*` 布尔） |
| PUT | `/admin/api/settings` | 保存补丁（返回 `restartRequired` / `ignored`） |
| POST | `/admin/api/settings/reset` | 恢复默认（保留密钥） |
| POST | `/admin/api/security/rotate-master-key` | 轮换主密钥并重加密全部密文（P36） |
| GET/PUT | `/admin/api/security/client-key-reveal` | 客户端密钥「可再次复制」开关（P36） |

> `restartRequired` 覆盖 `host`、`port`、`maxBodyMB`、`maxInflight`、`keepAliveTimeoutMs`：
> 它们在进程启动时读取，保存后需重启才生效。

设置对象含 `privacy` 子对象（P24 隐私脱敏，规则版）：

```json
{
  "privacy": {
    "enabled": false,
    "action": "redact",
    "restore": true,
    "kinds": {
      "email": true, "phone": true, "payment_card": true,
      "common_secret": true, "ip_address": true, "local_path": true,
      "cn_id_card": true
    }
  }
}
```

- `enabled` 默认 `false`（opt-in，关闭时数据面行为与此前完全一致）；
- `action`：`redact`（替换为自然式占位符后转发，默认）/ `block`（命中即拒绝，
  不打上游）/ `warn`（原文放行，仅记审计）；
- `restore` 默认 `true`：把响应文本与工具调用参数中的占位符还原为原文
  （流式跨 chunk 拼接还原）；关闭后客户端看到占位符；
- `kinds` 每类开关默认全开；未知类别或非法 `action` 的补丁返回 400；
- 保存后立即对新请求生效，无需重启。占位符映射只存在于单请求内存，
  不落盘、不进日志；占位符由本地持久盐（secretbox 加密存 `settings`，
  不导出、不进 API 响应）派生，同一值跨请求、跨重启占位相同，
  保上游提示词前缀缓存。盐生成/解密失败时脱敏请求 fail-closed 拒绝转发。

设置对象另含 `routing` 子对象（P25 路由可靠性）：

```json
{
  "routing": { "sessionAffinity": true, "sessionTtlMinutes": 60 }
}
```

- `sessionAffinity` 默认 `true`：带会话线索的请求粘同一路由成员与凭据
  （细则见 §3.7）；无会话线索的请求行为与关闭时完全一致。关闭后不再
  新建/命中绑定（既有绑定自然过期，不再被读）。
- `sessionTtlMinutes` 默认 60，范围 1..1440，非法补丁返回 400；
  补丁可只给其中一个字段，另一个保留现值。
- 保存后立即对新请求生效，无需重启。

#### `POST /admin/api/privacy/dry-run`

试运行：对一段文本做检测，返回命中类型计数与脱敏后预览。纯本地计算，
不打上游；预览使用与真实请求相同的持久盐，占位符与真实请求一致
（盐本身不出现在响应中）。请求体上限同控制面。`kinds` 可选，缺省用已保存的类别
开关；传入时按传入值预览（未保存的表单状态也能试）。

```json
// 请求
{ "text": "联系 alice@corp.com，密钥 sk-...", "kinds": { "email": true } }
// 响应
{ "hits": { "email": 1, "common_secret": 1 },
  "preview": "联系 redacted-1a2b3c4d5e6f@private.invalid，密钥 sk-redacted-…" }
```

#### `POST /admin/api/privacy/reset-salt`

重置占位符持久盐：生成新盐并加密落盘，立即对新请求生效。重置后同一值
的占位符全部改变（上游提示词缓存冷一次，旧占位符与新占位符不可关联）。
响应不含盐本身：

```json
{ "reset": true }
```

### 2.10.1 密钥保护（P36）

- 密文格式 `v2.` 前缀：AES-256-GCM 的 AAD 绑定记录身份（凭据 =
  `credential:<providerId>:<name>`，客户端密钥 = `clientkey:<keyHash>`，
  占位符盐 = `setting:privacy_placeholder_salt`），密文被搬到另一行无法
  解开。旧格式（无前缀、无 AAD）仍可解，下次写入/轮换时升级为 v2。
- 主密钥文件 `.secret.key` 为带魔数头的新格式：Windows 上经 DPAPI
  （当前用户）包装，非 Windows 为 0600 文件；旧的 32 字节裸文件启动时
  自动迁移（日志明示）。轮换时先写「新+旧」双钥文件、再事务重加密全部
  密文、最后只留新钥，任一步崩溃都能用双钥解开；失败整体回滚。
  `POST /admin/api/security/rotate-master-key` 响应 `{ "rotated": true,
  "credentials": n, "clientKeys": n }`，不含密钥材料。
- 客户端密钥「可再次复制」默认开（兼容既有行为）：
  `PUT /admin/api/security/client-key-reveal` body `{ "enabled": false }`
  关闭时**立即擦除**全部已存的加密副本，此后新建/轮换只存 SHA-256
  哈希，`RevealClientKey` 返回不可恢复；重新打开只影响之后新建/轮换
  的密钥，已擦除的不可逆。GET 返回 `{ "enabled": bool }`。
- 导出仍不含明文密钥、主密钥与占位符盐。

### 2.11 运维

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| GET | `/health` | 纯文本 `OK`（探活，不鉴权） |
| GET | `/admin/api/status` | 运行态：连接池、内存窗口数、适配器状态、后台任务 |
| GET | `/admin/api/export` | 导出配置（**不含明文密钥**） |
| POST | `/admin/api/import` | 导入配置（合并语义） |

## 3. 数据面接口

### 3.1 端点一览

| 路径 | 入站协议 | 说明 |
| :--- | :--- | :--- |
| `POST /v1/chat/completions` | `openai_chat` | 透传或转换 |
| `POST /v1/responses` | `openai_responses` | 透传或转换 |
| `POST /v1/messages` | `anthropic` | 透传或转换 |
| `GET /v1/models` | — | 当前 Key 可见模型（`allowed_models` 过滤） |
| `GET /models` | — | 同上；根路径别名，便于只配 `{base}/{path}` 的客户端 |
| 自定义 `/{path}` | 由端点定义 | 别名/聚合/限流 |

### 3.2 请求处理顺序

```
1. 端点解析（内置 → 自定义最长前缀）
2. 准入（maxInflight，/health 与管理面豁免）
3. 客户端密钥校验（见 §1.3）
4. 读 body（限制 maxBodyMB，默认 100MB）
5. 入站 codec.DecodeRequest → IR；提取/覆盖 model
6. Router.Resolve(model, 会话线索) → {provider, credential, adapter, modelRef}
   - 模型不存在/停用 → 404 not_found
   - 供应商停用 / 无可用凭据（含全部冷却/窗口阻塞） → 429 upstream_unavailable
   - 策略选择（priority / weighted 平滑轮询）与会话粘性见 §3.7
7. 能力校验（stream/tools/vision × 适配器能力 × 模型能力）
8. 隐私脱敏（开启时）：对 IR 的 system/messages 文本与工具结果文本做规则检测；
   不碰工具定义 schema 与 thinking/signature 等不透明字段。
   `block` 命中 → 400 `privacy_blocked`（消息只含命中类型，不含原文），不打上游；
   脱敏处理异常 → 500 fail-closed，绝不转发原文
9. adapter.Do(...)：仅额度判定（信用耗尽/窗口到顶）可轮转下一凭据；
   非额度错误（限速、网络、5xx 等）**不在请求内重试或跨成员切换**，
   但会按 §3.7 给凭据记冷却、影响后续请求的选号
10. 回写（非流式聚合 / 流式透传转换）；`restore` 开启时先把响应文本与
    工具调用参数中的占位符还原（流式跨 chunk）
11. 记账（日志 + attempts 明细 + 日聚合 + 客户端密钥额度；日志含
    §2.9 的 `privacy` 摘要）；成功时建立/续期会话粘性绑定并清该凭据冷却
```

### 3.3 请求/响应头

| 方向 | 头 | 说明 |
| :--- | :--- | :--- |
| 入 | `Authorization: Bearer sk-prune-*` | 客户端密钥（Anthropic 亦可 `x-api-key`） |
| 入 | `x-session-id` / `x-claude-code-session-id` / `session_id` | 会话线索（透传适配器 + 路由粘性，见 §3.7） |
| 入 | 请求体 `prompt_cache_key`（或头 `x-prompt-cache-key`） | 会话线索兜底（无 session 头时用它粘性） |
| 入 | `x-cmd-zdr: 1` | ZDR（CC 适配器识别） |
| 入 | `X-Request-ID` | 可选，缺省生成 |
| 出 | `X-Request-ID` / `X-Provider` / `X-Model` | 回填 |
| 出 | `X-Usage-Tokens` | 非流式时 `{in,out,cached}` 简写 |
| 出 | `X-Prune-Warnings` | 仅当转换有降级告警时出现：`<条数>; <首条摘要>`（截断 200 字符）；全文见请求日志 `warnings` |

### 3.4 `GET /v1/models`

```json
{ "object": "list",
  "data": [ { "id": "Command Code 主号/deepseek/deepseek-v4-flash", "object": "model",
              "created": 1793500000, "owned_by": "command_code",
              "context_window": 128000, "capabilities": { "stream": true, "tools": true, "vision": true } } ] }
```

- `id` 即模型的 `publicName`（默认 `{provider.name}/{upstreamName}`，见 §2.5）
  或路由模型的 `name`（见 §2.6）；客户端在请求的 `model` 字段原样回传即可路由，
  网关不做拆分解析。
- `GET /models` 是 `/v1/models` 的别名，响应完全一致。
- 只列**可路由**且被当前 Key 允许的模型：普通模型在前（按 `sort` 再按 id），
  随后是**已启用且至少有一个可路由成员**的路由模型。
- 路由模型条目同样 `object=model`，`owned_by="route_model"`；能力取可路由成员的
  **交集**（`stream/tools/vision`），`context_window` 取可路由成员的最小值——
  故障转移可能落到任一成员，元数据按最保守的一档对外宣告。
- Key 的 `allowedModels` 白名单同时匹配普通模型的 `publicName` 与路由模型的 `name`。
- Anthropic 形态（`GET /v1/models` 且入站为 anthropic）额外返回 `{ "has_more": false, "first_id": ..., "last_id": ... }`。

### 3.5 错误体

**OpenAI Chat / Responses**：

```json
{ "error": { "message": "…", "type": "rate_limit_error", "code": "quota_exceeded", "param": null } }
```

**Anthropic**：

```json
{ "type": "error", "error": { "type": "rate_limit_error", "message": "…" } }
```

状态码与 `type` 的对应见 [03 §8](03-provider-adapter.md)。

### 3.6 流式

- `Content-Type: text/event-stream; charset=utf-8`、`Cache-Control: no-cache`、`X-Accel-Buffering: no`；
- 错误发生在**已开流之后**：在流内发一条错误帧后关闭，不再改 HTTP 状态；
- 客户端断开：立即取消上游请求，日志记 `client_disconnected=true`。

### 3.7 路由可靠性（P25）

**会话粘性。** 会话键取 `x-session-id` / `x-claude-code-session-id` /
`session_id` 头，缺失时取请求体 `prompt_cache_key`（或
`x-prompt-cache-key` 头）。绑定表只存会话键的 SHA-256 哈希（按客户端
密钥与所请求模型名分域），**不存原始会话 ID**；内存态、重启即清，
容量上限 10000 条、超限淘汰最久未续期的绑定。TTL 默认 60 分钟
（`routing.sessionTtlMinutes`），只有**成功**请求才建立/续期绑定。
命中时粘同一路由成员与同一凭据（优先于 weighted/priority 与人工
pin；额度轮转仍可在该成员内换凭据）。绑定目标不可用（成员/模型/
供应商停用、凭据耗尽/停用/过期、额度窗口阻塞或冷却中）时按策略
重选，attempt 标 `reselected`，重选成功后更新绑定；重选失败不改
旧绑定。绑定过期视同无绑定。无会话线索或 `sessionAffinity=false`
时行为与粘性引入前一致。普通模型同样粘凭据。

**凭据冷却。** 触发：瞬时限速判定（`rate_limited`，含 429/529 类与
适配器判定的 overloaded）立即冷却；传输层网络错误（连接/超时等，
客户端断开不计）连续 3 次（其间无成功）起冷却。冷却时长指数退避
30s → 60s → 120s → 240s → 封顶 300s；成功清零计数与冷却，30 分钟
无新失败计数衰减清零。冷却只影响**后续**选号：当前请求不因此重试、
不跨成员切换（红线不变）。信用耗尽与窗口阻塞不记冷却（不重复记账）。
冷却为内存态；凭据行以 `cooldownUntil` 暴露（§2.4）。

**attempt 记录。** 见 §2.9 `attempts`。额度轮转的每次尝试各记一条；
流式/非流式在回写阶段失败时，末次 attempt 的结果按最终失败改写
（含 2xx 体内错误事件的额度判定），不另造一条。

## 4. 事件流（控制面 SSE）

`GET /admin/api/logs/stream`：

```
: connected

data: {"id":9002,"ts":1793500001000,"endpoint":"/v1/messages","statusCode":200,...}

: ping
```

- 每 15s 一条注释心跳；
- 客户端断开即退订；
- 事件体与 `GET /admin/api/logs` 的行结构一致。

## 5. 环境变量

| 变量 | 说明 |
| :--- | :--- |
| `PRUNE_DATA_DIR` | 数据目录 |
| `PRUNE_ADMIN_TOKEN` | 管理面令牌；非回环监听时必填，否则拒绝启动 |
| `PRUNE_HOST` / `PRUNE_PORT` | 监听地址 |
| `PRUNE_MAX_INFLIGHT` | 全局在途上限 |
| `PRUNE_KEEPALIVE_TIMEOUT_MS` | keep-alive |
| `PRUNE_MAX_BODY_MB` | 请求体上限 |
| `PRUNE_STREAM_IDLE_MS` / `PRUNE_NONSTREAM_IDLE_MS` | 空闲看门狗 |
| `PRUNE_DISABLE_DRIFT` / `PRUNE_DISABLE_ACCOUNT_USAGE` | 关闭后台任务（测试用） |
| `PRUNE_LOG_LEVEL` / `PRUNE_LOG_FILE` | 日志级别与文件 |
| `HTTP_PROXY` / `HTTPS_PROXY` / `NO_PROXY` | 上游出网代理（供应商级 `proxyUrl` 优先） |

> 环境变量一律 `PRUNE_` 前缀，映射规则为路径大写下划线（`server.port` → `PRUNE_PORT`）。

## 6. 契约变更流程

1. 先改本文档（含示例 JSON）；
2. 再改 `internal/admin`（业务）与 `internal/api`（适配）；
3. 补 `internal/api/*_test.go` 的契约测试（断言状态码 + JSON 形状）；
4. 前端/桌面按文档开发，不读后端源码猜字段。
