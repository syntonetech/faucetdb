export type PermissionTemplate = 'read' | 'ai_sql' | 'maintenance' | 'full' | 'knowledge_editor' | 'knowledge_manager';

export interface TemplateAccess {
  service_name: string;
  component: string;
  verb_mask: number;
  requestor_mask: number;
  permission_id?: string;
}

const GET = 1;
const ALL = 31;
const KNOWLEDGE_CAPABILITIES = {
  editor: ['knowledge.read_unpublished', 'knowledge.key_namespace', 'knowledge.create', 'knowledge.update', 'knowledge.import', 'knowledge.export'],
  manager: ['knowledge.read_unpublished', 'knowledge.key_namespace', 'knowledge.create', 'knowledge.update', 'knowledge.import', 'knowledge.export', 'knowledge.publish', 'knowledge.revoke', 'knowledge.delete', 'knowledge.audit'],
} as const;

/** Build only rules supported by Faucet's current RBAC component matcher. */
export function buildTemplateAccess(template: PermissionTemplate, services: string[]): TemplateAccess[] {
  const rules: TemplateAccess[] = [];
  for (const service_name of services) {
    if (template === 'full') {
      rules.push({ service_name, component: '*', verb_mask: ALL, requestor_mask: 1 });
      continue;
    }
    if (template === 'knowledge_editor' || template === 'knowledge_manager') {
      // Knowledge-maintenance templates always target one concrete data source.
      if (!service_name || service_name === '*' || service_name.endsWith('*')) continue;
      rules.push({ service_name, component: '_table/*', verb_mask: GET, requestor_mask: 1 });
      rules.push({ service_name, component: '_schema/*', verb_mask: GET, requestor_mask: 1 });
      // Published knowledge keeps its existing GET-only RBAC mapping.
      rules.push({ service_name, component: '_knowledge', verb_mask: GET, requestor_mask: 1 });
      rules.push({ service_name, component: '_knowledge/*', verb_mask: GET, requestor_mask: 1 });
      const capabilities = template === 'knowledge_manager' ? KNOWLEDGE_CAPABILITIES.manager : KNOWLEDGE_CAPABILITIES.editor;
      for (const permission_id of capabilities) {
        rules.push({ service_name, component: '_knowledge/*', verb_mask: 0, requestor_mask: 1, permission_id });
      }
      continue;
    }
    rules.push({ service_name, component: '_table/*', verb_mask: template === 'maintenance' ? ALL : GET, requestor_mask: 1 });
    rules.push({ service_name, component: '_schema/*', verb_mask: GET, requestor_mask: 1 });
    // Keep the database read-only template able to search published knowledge.
    // MCP also checks _schema GET for every related object.
    if (template === 'read') {
      rules.push({ service_name, component: '_knowledge', verb_mask: GET, requestor_mask: 1 });
      rules.push({ service_name, component: '_knowledge/*', verb_mask: GET, requestor_mask: 1 });
    }
    if (template === 'ai_sql') rules.push({ service_name, component: '_sql', verb_mask: ALL, requestor_mask: 1 });
  }
  return rules;
}
