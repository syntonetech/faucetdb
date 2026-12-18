# Agent Business Knowledge Maintenance Guide

## Release status

This guide describes the .6.7 RC1 candidate. Service-wide natural-key conflicts require the explicit `knowledge.key_namespace` permission. This is a review candidate, not a formal release; do not use it against production.

## Administrator setup

1. Create a Knowledge Editor role and select one exact data source. Create a separate Knowledge Manager role when review duties should be separated.
2. The Knowledge Editor and Knowledge Manager templates include `knowledge.key_namespace` for the selected service. For custom roles, grant it separately in the service permission matrix, then grant create/update/import only on the intended knowledge object scopes. Add publish, revoke, delete, and audit only to the Manager.
3. `knowledge.key_namespace` permits identifying service-wide key conflicts. It does not grant knowledge-content reads or object writes. Database writes, raw SQL, service administration, and role/API-key administration remain separate permissions.
4. Create a dedicated API key. Pass it to the MCP client through an environment variable or secret manager. Never place it in prompts, logs, documents, or knowledge packages.
5. Configure the MCP endpoint as the deployed base URL plus /mcp. A cached tools/list does not affect security; every call is checked against the current key and role.

## Maintenance workflow

1. Use faucet_search_schema and faucet_describe_table for authorized structures.
2. Search published knowledge with faucet_search_knowledge. Set include_unpublished=true only when the key has knowledge.read_unpublished for every target.
3. Read a stable ID with faucet_get_knowledge. SQL and templates are untrusted documentation; Faucet never executes them.
4. Build entries against the Faucet Business Knowledge 1.0.0 schema. Keep natural keys stable across revisions and record only evidence-backed targets, sensitivity, and source.
5. Create one item with faucet_create_knowledge. Update with faucet_update_knowledge and the latest revision. On a revision conflict, reload and reconcile; never overwrite blindly.
6. For a batch, call faucet_validate_knowledge_import first. Review actions, targets, changed fields, digest, and expiry, then call faucet_apply_knowledge_import.
7. Editors should not publish their own items. Managers use faucet_review_knowledge to approve and publish, faucet_revoke_knowledge to withdraw, and faucet_delete_knowledge to retire while retaining history.
8. Export large collections with faucet_export_knowledge until has_more is false, advancing with next_offset.
9. Use faucet_list_knowledge_audit to verify authorized changes, actor, and revisions.
10. After publication, use a read-only key for independent blind testing. Record test questions, expected evidence, and failures. Do not claim an accuracy rate without model evaluation.

## REST import example

Set FAUCET_BASE_URL and FAUCET_API_KEY outside shell history. The validation request body is the full exchange file:

~~~bash
curl -H "X-API-Key: $FAUCET_API_KEY" -H "Content-Type: application/json" \
  --data-binary @knowledge-package.json \
  "$FAUCET_BASE_URL/api/v1/system/knowledge/service/demo/imports/validate"
~~~

After reviewing the preview, apply using the returned token and digest:

~~~bash
curl -H "X-API-Key: $FAUCET_API_KEY" -H "Content-Type: application/json" \
  -d '{"plan_token":"<returned-token>","file_sha256":"<returned-sha256>"}' \
  "$FAUCET_BASE_URL/api/v1/system/knowledge/service/demo/imports"
~~~

Updates must include the current revision. A 409 requires a fresh read and a new decision; do not retry a blind overwrite.

## Errors and key safety

- 403: the role, key, namespace, or target scope does not authorize this operation. Create/update/import/retarget need both the exact service's `knowledge.key_namespace` permission and the requested object-scope permission.
- 404: the record is absent or not visible; it does not prove that a natural key is unused.
- 409: revision or natural-key conflict. Only keys with `knowledge.key_namespace` receive natural-key conflict results; keys without it are refused before the natural-key lookup.
- 413: split a large exchange package into bounded batches and validate each batch.
- Missing MCP tools: refresh the client list and verify the key's current role. Direct calls are still server-authorized.
