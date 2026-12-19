import fs from 'node:fs';
import path from 'node:path';
import ts from 'typescript';

const root = path.resolve(import.meta.dirname, '..');
const localesDir = path.join(root, 'src/i18n/locales');
const sourceDir = path.join(root, 'src');
const locales = Object.fromEntries(['en-US', 'zh-CN'].map((lng) => [
  lng,
  JSON.parse(fs.readFileSync(path.join(localesDir, `${lng}.json`), 'utf8')),
]));

function flatten(value, prefix = '', out = new Map()) {
  for (const [key, child] of Object.entries(value)) {
    const full = prefix ? `${prefix}.${key}` : key;
    if (child && typeof child === 'object' && !Array.isArray(child)) flatten(child, full, out);
    else out.set(full, child);
  }
  return out;
}

function placeholders(value) {
  return [...String(value).matchAll(/{{\s*([^{}\s]+)\s*}}/g)].map((m) => m[1]).sort();
}

const flat = Object.fromEntries(Object.entries(locales).map(([lng, value]) => [lng, flatten(value)]));
const errors = [];
const permissionCategories = ['datasource', 'structure', 'query', 'knowledge', 'knowledge_read', 'knowledge_write', 'knowledge_manage', 'knowledge_publish', 'write', 'admin'];
const permissionCatalogKeys = [
  ...permissionCategories.map((category) => `roles.permissionCategory.${category}`),
  'roles.ruleReasonInvalidMapping',
  'roles.ruleReasonCatalogReadonly',
  'roles.ruleReasonAdvancedConstraints',
];
for (const key of permissionCatalogKeys) {
  for (const locale of ['en-US', 'zh-CN']) {
    const value = flat[locale].get(key);
    if (typeof value !== 'string' || !value.trim() || value === key || value.includes('roles.permissionCategory.')) {
      errors.push(`${locale} has no safe business label for ${key}`);
    }
  }
}
for (const [key, value] of flat['en-US']) {
  if (!flat['zh-CN'].has(key)) errors.push(`zh-CN is missing ${key}`);
  else if (JSON.stringify(placeholders(value)) !== JSON.stringify(placeholders(flat['zh-CN'].get(key)))) errors.push(`Interpolation mismatch: ${key}`);
  if (typeof value !== 'string' || !value.trim()) errors.push(`en-US has empty/non-string value: ${key}`);
}
for (const key of flat['zh-CN'].keys()) if (!flat['en-US'].has(key)) errors.push(`en-US is missing ${key}`);

function files(dir) {
  return fs.readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const file = path.join(dir, entry.name);
    return entry.isDirectory() ? files(file) : /\.(tsx?|jsx?)$/.test(entry.name) ? [file] : [];
  });
}

const used = new Set();
for (const file of files(sourceDir)) {
  const source = fs.readFileSync(file, 'utf8');
  const tree = ts.createSourceFile(file, source, ts.ScriptTarget.Latest, true, file.endsWith('.tsx') ? ts.ScriptKind.TSX : ts.ScriptKind.TS);
  const visit = (node) => {
    if (ts.isCallExpression(node) && node.arguments.length > 0 && ts.isStringLiteral(node.arguments[0])) {
      const callee = node.expression;
      if ((ts.isIdentifier(callee) && ['t', 'translate'].includes(callee.text)) || (ts.isPropertyAccessExpression(callee) && callee.name.text === 't')) used.add(node.arguments[0].text);
    }
    // Dynamic maps are used for MCP docs and HTTP status labels. Their keys
    // cannot be found by scanning only literal t('...') calls.
    if (ts.isVariableDeclaration(node) && ts.isIdentifier(node.name) && ['localizedToolDescriptions', 'localizedResourceDescriptions', 'STATUS_TEXT_KEY'].includes(node.name.text) && node.initializer && ts.isObjectLiteralExpression(node.initializer)) {
      for (const property of node.initializer.properties) {
        if (ts.isPropertyAssignment(property) && ts.isStringLiteral(property.initializer)) used.add(property.initializer.text);
      }
    }
    ts.forEachChild(node, visit);
  };
  visit(tree);
}
for (const key of used) {
  const pluralKey = [...flat['en-US'].keys()].some((candidate) => candidate.startsWith(`${key}_`));
  if (!key.includes('${') && !flat['en-US'].has(key) && !pluralKey) errors.push(`Referenced key is missing: ${key}`);
}

if (errors.length) {
  console.error(`i18n check failed (${errors.length}):\n${errors.map((e) => `- ${e}`).join('\n')}`);
  process.exitCode = 1;
} else {
  console.log(`i18n check passed: ${flat['en-US'].size} matching keys; ${used.size} literal references checked.`);
}
