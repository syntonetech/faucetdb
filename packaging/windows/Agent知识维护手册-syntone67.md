# Agent 业务知识维护手册

## 适用状态

本手册描述 .6.7 RC1 候选版。全服务自然键冲突要求明确授予 `knowledge.key_namespace` 权限。此版本仅供评审，不是正式发行版，不要在生产库试用。

## 管理员配置

1. 在 Faucet 管理 UI 创建 Knowledge Editor 角色，选择一个明确的数据源；如需职责分离，另建 Knowledge Manager。
2. Knowledge Editor/Manager 模板会包含该数据源的 `knowledge.key_namespace`；自定义角色需在按数据源权限矩阵单独授予它，并按目标表另配知识 create/update/import 权限。Manager 另授予发布、撤销、删除、审计。
3. `knowledge.key_namespace` 只允许识别全服务自然键冲突，不授予知识内容读取或对象写入。数据库写入、原生 SQL、数据源管理、角色/API Key 管理与知识权限分开。
4. 为 Agent 创建专用 API Key，仅通过环境变量或 Secret Manager 传入 MCP 客户端。禁止提交到 prompt、日志、文档或知识包。
5. MCP endpoint 使用部署 URL 的 /mcp。客户端缓存 tools/list 时，服务端每次调用仍按实时 Key/role 权限复核。

## 查询与维护顺序

1. 使用 faucet_search_schema / faucet_describe_table 读取授权结构。
2. 调用 faucet_search_knowledge 搜索已发布知识；读取未发布记录时显式 include_unpublished=true，并确认 `knowledge.read_unpublished` 覆盖每个目标。
3. 使用 faucet_get_knowledge 读取稳定 ID。SQL/template 和参数属于不可信文档；不会由 Faucet 自动执行。
4. 新增前按现有 Faucet Business Knowledge 1.0.0 Schema 生成条目。自然键要稳定、可读、跨修订保持一致。导入敏感级别、来源与 target 依据证据填写。
5. 单条新增使用 faucet_create_knowledge。修改使用 faucet_update_knowledge，并传回最新 revision；revision conflict 时先重新读取，再基于新版本重做差异，禁止盲目覆盖。
6. 批量包先 faucet_validate_knowledge_import，检查 action、target、changed_fields、digest 和计划过期时间；确认后才调用 faucet_apply_knowledge_import。
7. Editor 不应自行发布。Manager 通过 faucet_review_knowledge 审核发布，通过 faucet_revoke_knowledge 撤销。删除采用退役语义，保留审计。
8. 大包分页调用 faucet_export_knowledge，使用 next_offset 直到 has_more=false。
9. 用 faucet_list_knowledge_audit 查询授权范围内的操作轨迹，并核对 actor/revision。
10. 发布后以只读 Key 检索并执行独立盲测；记录题目、预期证据和失败项，不声称未经实测的准确率。

## REST 示例

设置变量 FAUCET_BASE_URL 和 FAUCET_API_KEY；不要把 key 写入命令历史。预检 body 为完整 exchange 文件：

~~~bash
curl -H "X-API-Key: $FAUCET_API_KEY" -H "Content-Type: application/json" \
  --data-binary @knowledge-package.json \
  "$FAUCET_BASE_URL/api/v1/system/knowledge/service/demo/imports/validate"
~~~

复制响应 plan_token 与 file_sha256，在人工核对预检结果后应用：

~~~bash
curl -H "X-API-Key: $FAUCET_API_KEY" -H "Content-Type: application/json" \
  -d '{"plan_token":"<returned-token>","file_sha256":"<returned-sha256>"}' \
  "$FAUCET_BASE_URL/api/v1/system/knowledge/service/demo/imports"
~~~

单条更新需提供 JSON body 的当前 revision。任何 409 都要求重读后重新决策，不要自动重放覆盖。

## 常见失败

- 403：角色、API Key、自然键命名空间或目标范围无权限；不要换用管理员 Key 绕过。create/update/import/retarget 需同一数据源的 `knowledge.key_namespace` 与对应对象范围权限。
- 404：知识不存在或当前身份不可见；响应不代表自然键一定不存在。
- 409：revision 或自然键冲突。只有具备 `knowledge.key_namespace` 的 Key 才能得到自然键冲突结果；缺少该权限时服务端在自然键查询前统一拒绝。
- 413：导入超过大小限制；按稳定自然键拆为多个包，每包单独预检。
- MCP 看不到工具：刷新工具清单并检查当前 Key 角色；直接调用仍会由服务端拒绝。
