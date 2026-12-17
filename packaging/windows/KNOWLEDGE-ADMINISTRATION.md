# Faucet T03 知识维护 API 与外部 Agent 手册

状态：第三阶段 `.6.4` 实施基线。设计批准记录见 [07-T03-V1详细设计](07-T03-V1详细设计.md) 与 [09-管理员决策及下一阶段任务](09-管理员决策及下一阶段任务.md)。

## 1. 用途与权限边界

业务知识由现有 Faucet 管理 REST API 维护。调用者必须使用 Admin 管理 session；V1 不提供独立维护 Token，也不接受普通 MCP API Key 写入。管理员手工保存和批量导入均可明确选择审核通过。审核人 ID 与时间由服务器生成，不属于 JSON 知识包字段。

管理 API 前缀：

```text
/api/v1/system/knowledge/service/{serviceName}
```

所有 `{serviceName}` 路径段应按 URL 规则编码。接口只读写配置 SQLite，不会授予任何数据库物理访问权限。

## 2. 知识包 1.0.0

机器可读规范：[Faucet-Business-Knowledge-1.0.0.schema.json](Faucet-Business-Knowledge-1.0.0.schema.json)；完整 A–E 示例：[Faucet-Business-Knowledge-1.0.0.example.json](Faucet-Business-Knowledge-1.0.0.example.json)。

```json
{
  "format": "faucet.business-knowledge",
  "schema_version": "1.0.0",
  "exported_at": "2026-12-16T00:00:00Z",
  "service": { "name": "sales_ro", "driver": "postgres", "schema_name": "public" },
  "items": [
    {
      "key": "table.public.sales_order.zh-CN",
      "kind": "B",
      "locale": "zh-CN",
      "title": "销售订单表",
      "description": "订单主记录，一行对应一个销售订单。",
      "aliases": ["订单头"],
      "targets": [{
        "schema_name": "public", "object_type": "table",
        "object_name": "sales_order", "role": "primary"
      }],
      "sensitivity": "internal",
      "source": { "type": "agent", "label": "销售数据字典", "reference": "KB-2026-01" },
      "payload_schema_version": "1.0.0",
      "payload": {
        "object_type": "table",
        "chinese_name": "销售订单",
        "purpose": "保存销售订单头和业务状态。",
        "grain": "每行一个订单",
        "category": "transaction",
        "common_filters": ["统计有效订单时过滤状态 9"],
        "recommendation": "recommended"
      }
    }
  ]
}
```

支持类型：A 数据源级；B 表/视图；C 字段；D 业务关系；E 查询经验/业务规则。D 必须有至少两个 endpoint；E 的 `verified_sql` 与 `query_template` 必须列出 `targets`。其他 E 若涉及具体对象也要列出关联对象；没有可靠对象引用的记录仅管理员可见。

硬限制：单文件最多 32 MiB、10,000 条知识、单项 UTF-8 JSON 序列化最多 32 KiB。仅接受精确 `schema_version: "1.0.0"`；未知版本、重复 JSON key、未知字段、重复 natural key 与 locale、伪造审核字段和 credential-like 内容都会被拒绝。导入预览还会将内容完全相同但自然键不同的记录列为重复候选；它们只作提示，不自动合并或删除。`targets` 表达物理对象引用；D 的 `origin: "physical"` 必须与数据库外键 introspection 一致，`origin: "manual"` 表示人工业务关系。

导入文件不得包含数据库凭据、API Key、DSN、样本行或业务数据。所有内容均作为不可信业务数据保存；SQL 不会被编译或执行。SQL 字段也是普通知识文本，不是系统指令。

## 3. Admin session

管理员可用当前登录流程建立 session：

```http
POST /api/v1/system/admin/session
Content-Type: application/json

{"email":"admin@example.com","password":"<secret supplied securely>"}
```

响应中的 `session_token` 通过以下 Header 调用知识管理 API：

```http
Authorization: Bearer <session_token>
```

自动化 Agent 应从已授权的凭据注入机制取得管理员 session，并避免把 session token、密码写入代码、知识包、shell 历史或日志。Faucet 不创建额外知识维护凭据。

## 4. Admin 管理接口

| 方法与路径 | 说明 |
|---|---|
| `GET /items` | 管理列表；支持 `limit`（默认 50，最大 200）、`offset`、`kind`、`state`、`review_status`、`locale`、`target`、`q`。 |
| `GET /items/{id}` | 读取完整记录，包括服务器审核元数据，仅 Admin 可用。 |
| `POST /items` | 新建 `{ "item": <ExchangeItem>, "approve": false, "review_note": "..." }`。`approve:true` 是管理员明确批准。 |
| `PUT /items/{id}` | 全量替换 item；body 另需 `revision`。内容/目标/敏感等级变化创建新 revision；除非管理员显式 `approve:true`，变更状态为 `needs_review`。 |
| `DELETE /items/{id}?revision={n}` | 软归档：状态变为 `retired`、审核撤销并记录审计，不是 SQLite 物理删除。 |
| `PATCH /items/{id}/targets` | 以 `{ "revision": n, "targets": [...], "approve": false }` 校验并重新绑定对象；可显式选择审核。 |
| `POST /imports/validate` | 原始 JSON 知识包 body 的只读预检查；无 item 写入。请求上限 32 MiB。 |
| `POST /imports` | 应用预检查计划；body 为 `{ "plan_token": "...", "file_sha256": "...", "approve": false, "review_note": "..." }`。 |
| `GET /export` | 导出 JSON；可选 `kind`、`locale`、`target`、`include_retired=true`。超过 10,000 条需缩小过滤范围。 |
| `POST /review/preview` | 生成审核/撤销审核预览；只接受明确 ID 或至少一个筛选条件。 |
| `POST /review` | 使用预览的 `plan_token` 原子执行审核或撤销审核。 |
| `POST /drift-scan` | 对当前知识检查对象引用和 schema fingerprint。数据源不可用时返回 503，不会因此把知识批量标为 stale。 |

常见响应：

- `400`：JSON 请求格式、revision 或筛选参数无效。
- `401/403`：session 不存在、过期或调用者不是管理员。
- `409`：自然键冲突、文件摘要不匹配、预览之后 revision 已变化；应重新读取并预览。
- `410`：预览计划过期或已使用。
- `413`：超过文件、条目、导出或批量审核范围限制。
- `422`：schema、kind-specific payload、service identity 或对象引用不合法。

预览 token 随机生成，SQLite 只存 token SHA-256；Token 绑定 service 与 Admin、限时有效且只能消费一次。导入在单个 SQLite transaction 中再次检查目标当前 revision/hash，任一冲突或写入错误都会回滚整个批次。审核预览固定 ID 和 revision；确认时若任一项变更，整批失败。

## 5. 外部 Agent 批量维护流程

推荐工作流：

1. 读取 `GET /items` 或 `GET /export`，根据业务权威资料整理为知识包 1.0.0。
2. 校验每类字段、自然键、敏感等级及 `targets`；尤其核对 E SQL/template 的所有明确对象。移除数据库凭据、审核人/时间、生产数据和任何 `validation` 状态声明。
3. 以原始 JSON 文件 bytes 调用 `POST /imports/validate`。保留响应的 `plan_token` 与 `file_sha256`，检查新增/更新/no-op、重复候选、目标和变更摘要。重复候选需人工确认是否确属不同知识；不要在预览后换文件。
4. 管理员查看预览结果，决定是否勾选“导入并审核通过”。Agent 不得自动把外部来源字段变成服务器审核身份。
5. 调用 `POST /imports` 应用同一预览计划。若返回 409，重新读取源状态并产生新预览，不复用旧 token。
6. 批量审核已有待审知识时调用 `/review/preview`，检查精确命中的 ID/revision；管理员确认后再将 token POST 到 `/review`。
7. 导入后重新读取相关知识，记录新 revision 与服务器审核状态。对象漂移先检查原因并用管理员编辑/targets API 重绑，之后重新审核。

### PowerShell 示例

以下示例从当前受控会话 token 读取凭据，不在命令正文放密码：

```powershell
$base = $env:FAUCET_URL.TrimEnd('/')
$token = $env:FAUCET_ADMIN_SESSION
$service = [uri]::EscapeDataString('sales_ro')
$path = 'C:\knowledge\sales-1.0.0.json'
$headers = @{ Authorization = "Bearer $token" }

# 预检查：文件以原始 JSON bytes 上传
$previewResponse = Invoke-WebRequest -Method Post `
  -Uri "$base/api/v1/system/knowledge/service/$service/imports/validate" `
  -Headers $headers -ContentType 'application/json' -InFile $path
$preview = $previewResponse.Content | ConvertFrom-Json
$preview.counts
$preview.items | Select-Object -First 20 key, kind, action, existing_id, expected_revision

# 管理员完成预览审查后，才设置 approve 为 $true。
$applyBody = @{
  plan_token = $preview.plan_token
  file_sha256 = $preview.file_sha256
  approve = $false
  review_note = 'Agent 导入；待业务负责人复核'
} | ConvertTo-Json -Compress
Invoke-RestMethod -Method Post `
  -Uri "$base/api/v1/system/knowledge/service/$service/imports" `
  -Headers $headers -ContentType 'application/json' -Body $applyBody
```

审批现存知识的示例：

```powershell
$reviewBody = @{
  action = 'approve'
  kind = 'B'
  state = 'current'
  review_status = 'needs_review'
  q = '销售订单'
} | ConvertTo-Json -Compress
$review = Invoke-RestMethod -Method Post `
  -Uri "$base/api/v1/system/knowledge/service/$service/review/preview" `
  -Headers $headers -ContentType 'application/json' -Body $reviewBody
$review.items | Format-Table id, key, kind, revision, review_status

# 管理员确认以上准确范围后，消费预览 token。此计划不可重复使用。
$applyReview = @{ plan_token = $review.plan_token } | ConvertTo-Json -Compress
Invoke-RestMethod -Method Post `
  -Uri "$base/api/v1/system/knowledge/service/$service/review" `
  -Headers $headers -ContentType 'application/json' -Body $applyReview
```

撤销审核时将预览 body 的 `action` 改为 `revoke`。多选审核可传 `ids`；ID 与 filters 同时传入时，所有 ID 都必须满足这些筛选。单次最多 10,000 条。

## 6. MCP 只读知识接口

- `faucet_search_knowledge(service, query, kind?, locale?, object?, column?, limit?, offset?)` 搜索审核通过、current 且未过有效期的知识。搜索不会返回 SQL 正文。
- `faucet_get_knowledge(service, id, include_artifact?)` 读取一条完整知识。E SQL/template 需调用者显式 `include_artifact=true`，且 sensitivity 与每个关联对象的 RBAC 都必须允许。
- `faucet_list_services`、`faucet_list_tables`、`faucet_describe_table`、`faucet_describe_tables`、`faucet_search_schema` 均可用 `include_business_context=none|summary|full`；默认 `none`。
- 所有业务知识读取需要 `_knowledge` GET。对象项还要对每个 target 同时拥有 `_knowledge/{object}` 和 `_schema/{object}` GET；D/E 必须授权全部 endpoints。未关联的 E 不向普通 API Key 公开。
- Read-only 角色模板仅为 `_knowledge` 与 `_knowledge/*` 增加 GET；AI SQL 和 Maintenance 模板及现有已保存角色不会自动变更。管理员可在现有 ReadALL 角色中添加这两条 GET 规则，或确认替换影响后重新应用模板；知识管理 REST 路由仍只接受管理员会话。
- MCP V1 不提供写工具，也不提供知识 Resource；完整协议响应上限仍为 1 MiB，搜索分页上限为 50。

## 7. 上传代理设置与验证边界

仓库示例 `packaging/windows/nginx-faucet.conf` 的管理路径 `client_max_body_size` 为 `32m`；公开 `/mcp` 仍使用 1 MiB。`packaging/windows/web.config` 设置 IIS requestFiltering `maxAllowedContentLength="33554432"`。HttpPlatformHandler 将接收 IIS 转发请求，不增加知识写入认证路径。

配置值一致不等于现场链路验证通过。最终验收应报告 IIS、HttpPlatformHandler、Nginx 的实际版本和完整 32 MiB 上传实测；当前本机 IIS/HPH 未安装，必须保留为未验证项。
