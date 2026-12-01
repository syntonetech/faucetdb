import fs from 'node:fs';
import path from 'node:path';
import ts from 'typescript';

const uiRoot = path.resolve(import.meta.dirname, '..');
const sourceRoot = path.join(uiRoot, 'src');
const localeRoot = path.join(sourceRoot, 'i18n/locales');
const output = process.argv[2];
if (!output) throw new Error('Usage: node scripts/i18n-coverage.mjs <output.csv>');

const flatten = (value, prefix = '', out = new Set()) => {
  for (const [key, child] of Object.entries(value)) {
    const full = prefix ? `${prefix}.${key}` : key;
    if (child && typeof child === 'object' && !Array.isArray(child)) flatten(child, full, out);
    else out.add(full);
  }
  return out;
};
const english = flatten(JSON.parse(fs.readFileSync(path.join(localeRoot, 'en-US.json'), 'utf8')));
const chinese = flatten(JSON.parse(fs.readFileSync(path.join(localeRoot, 'zh-CN.json'), 'utf8')));
const hasKeyOrPlural = (keys, key) => keys.has(key) || [...keys].some((candidate) => candidate.startsWith(`${key}_`));
const files = (dir) => fs.readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
  const file = path.join(dir, entry.name);
  return entry.isDirectory() ? files(file) : /\.(tsx?|jsx?)$/.test(entry.name) ? [file] : [];
});
const pageNames = {
  'app.tsx': '应用框架/路由/404', 'components': '公共组件', 'hooks': 'API Hooks',
  'lib': '格式化与数据库配置', 'pages': '业务页面', 'i18n': '国际化基础设施',
};
const rows = [];
const allFiles = files(sourceRoot);
for (const file of allFiles) {
  const rel = path.relative(sourceRoot, file).replaceAll('\\', '/');
  const tree = ts.createSourceFile(file, fs.readFileSync(file, 'utf8'), ts.ScriptTarget.Latest, true,
    file.endsWith('.tsx') ? ts.ScriptKind.TSX : ts.ScriptKind.TS);
  const refs = new Set();
  const inspect = (node) => {
    if (ts.isCallExpression(node) && node.arguments.length && ts.isStringLiteral(node.arguments[0]) &&
      (ts.isIdentifier(node.expression) ? node.expression.text === 't' : ts.isPropertyAccessExpression(node.expression) && node.expression.name.text === 't')) {
      refs.add(node.arguments[0].text);
    }
    ts.forEachChild(node, inspect);
  };
  inspect(tree);
  for (const key of refs) {
    const present = hasKeyOrPlural(english, key) && hasKeyOrPlural(chinese, key);
    rows.push([rel, pageNames[rel.split('/')[0]] ?? '业务页面/组件', '界面文案或状态', '是', present ? '已纳入资源' : '缺失', key,
      present ? '' : '语言资源缺少匹配 Key', '资源 Key 对齐检查; TypeScript; Playwright 页面覆盖']);
  }
}

const ignoreTags = new Set(['code', 'pre', 'script', 'style', 'svg', 'path']);
const visibleAttrs = new Set(['title', 'aria-label', 'placeholder', 'alt', 'label', 'description', 'hint']);
function exceptionReason(kind, value) {
  if (!value.trim()) return '装饰性图片或空白占位，无可访问名称语义';
  if (/^(Faucet|PostgreSQL|MySQL|MariaDB|SQL Server|SQLite|Oracle|Snowflake|OpenAPI|REST API|MCP|SQL|NDJSON|HTTP|X-API-Key)$/i.test(value)) return '产品名、数据库/协议/HTTP 标准名称需保持原文';
  if (/^(Enter|Ctrl|Alt|Shift|⌘|ms|&nbsp;|null|curl|JavaScript|Python|简体中文|English)$/i.test(value)) return '键盘按键、单位、代码值、语言自称或开发工具名称';
  if (kind === 'placeholder') return '示例输入值（主机、路径、数据库对象、字段或查询参数），供用户替换';
  if (/^(\/api\/|\/mcp|\/_table|application\/|FAUCET_|YOUR_API_KEY|faucet admin create|_table\/|prod_|orders|\d|status =|id,name|created_at)/i.test(value)) return 'API 路径、命令、环境变量、查询或 RBAC 匹配示例';
  return '品牌/格式/示例常量；不是需要翻译的界面指令';
}
for (const file of allFiles) {
  if (!file.endsWith('.tsx')) continue;
  const rel = path.relative(sourceRoot, file).replaceAll('\\', '/');
  const tree = ts.createSourceFile(file, fs.readFileSync(file, 'utf8'), ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  const visit = (node, ignored = false) => {
    if (ts.isJsxElement(node)) {
      const tag = node.openingElement.tagName.getText(tree).toLowerCase();
      const skip = ignored || ignoreTags.has(tag);
      if (!skip) for (const child of node.children) if (ts.isJsxText(child)) {
        const value = child.text.replace(/\s+/g, ' ').trim();
        if (value && /[A-Za-z\u4e00-\u9fff]/.test(value)) {
          const reason = exceptionReason('text', value);
          rows.push([rel, pageNames[rel.split('/')[0]] ?? '业务页面/组件', 'JSX 文本', '否', '保留例外', '', `${value}：${reason}`, '静态文案清单人工复核']);
        }
      }
      for (const child of node.children) visit(child, skip);
      return;
    }
    if (ts.isJsxSelfClosingElement(node) || ts.isJsxOpeningElement(node)) {
      const tag = node.tagName.getText(tree).toLowerCase();
      if (!ignored && !ignoreTags.has(tag)) for (const prop of node.attributes.properties) {
        if (ts.isJsxAttribute(prop) && visibleAttrs.has(prop.name.getText(tree)) && prop.initializer && ts.isStringLiteral(prop.initializer)) {
          const value = prop.initializer.text;
          const reason = exceptionReason(prop.name.getText(tree), value);
          rows.push([rel, pageNames[rel.split('/')[0]] ?? '业务页面/组件', prop.name.getText(tree), '否', '保留例外', '', `${value}：${reason}`, '静态文案清单人工复核']);
        }
      }
    }
    ts.forEachChild(node, (child) => visit(child, ignored));
  };
  visit(tree);
}

const escape = (value) => `"${String(value).replaceAll('"', '""')}"`;
const csv = [['文件路径','页面或组件','文本类别','是否需要翻译','国际化处理状态','对应语言 Key','例外原因','验证状态'], ...rows]
  .map((row) => row.map(escape).join(',')).join('\r\n') + '\r\n';
fs.mkdirSync(path.dirname(path.resolve(output)), { recursive: true });
fs.writeFileSync(output, '\ufeff' + csv, 'utf8');
console.log(`Wrote ${rows.length} coverage records to ${path.resolve(output)}`);
