export type PermissionTemplate = 'read' | 'ai_sql' | 'maintenance' | 'full';

export interface TemplateAccess {
  service_name: string;
  component: string;
  verb_mask: number;
  requestor_mask: number;
}

const GET = 1;
const ALL = 31;

/** Build only rules supported by Faucet's current RBAC component matcher. */
export function buildTemplateAccess(template: PermissionTemplate, services: string[]): TemplateAccess[] {
  const rules: TemplateAccess[] = [];
  for (const service_name of services) {
    if (template === 'full') {
      rules.push({ service_name, component: '*', verb_mask: ALL, requestor_mask: 1 });
      continue;
    }
    rules.push({ service_name, component: '_table/*', verb_mask: template === 'maintenance' ? ALL : GET, requestor_mask: 1 });
    rules.push({ service_name, component: '_schema/*', verb_mask: GET, requestor_mask: 1 });
    // Knowledge tools are read-only and still apply a separate _schema GET
    // check for every related object. Keep their service and object grants
    // read-only for database reader templates.
    rules.push({ service_name, component: '_knowledge', verb_mask: GET, requestor_mask: 1 });
    rules.push({ service_name, component: '_knowledge/*', verb_mask: GET, requestor_mask: 1 });
    if (template === 'ai_sql') rules.push({ service_name, component: '_sql', verb_mask: ALL, requestor_mask: 1 });
  }
  return rules;
}
