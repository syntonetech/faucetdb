import fs from 'node:fs';
import path from 'node:path';
import ts from 'typescript';

const root = path.resolve(process.cwd(), 'src');
const visibleAttributes = new Set(['title', 'aria-label', 'placeholder', 'alt', 'label', 'description', 'hint']);
const ignoredTags = new Set(['code', 'pre', 'script', 'style', 'svg', 'path']);
const results = [];
function files(dir) {
  return fs.readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const file = path.join(dir, entry.name);
    return entry.isDirectory() ? files(file) : /\.(tsx?|jsx?)$/.test(entry.name) ? [file] : [];
  });
}
for (const file of files(root)) {
  const source = fs.readFileSync(file, 'utf8');
  const tree = ts.createSourceFile(file, source, ts.ScriptTarget.Latest, true, file.endsWith('.tsx') ? ts.ScriptKind.TSX : ts.ScriptKind.TS);
  const visit = (node, inIgnored = false) => {
    if (ts.isJsxElement(node)) {
      const tag = node.openingElement.tagName.getText(tree).toLowerCase();
      const ignored = inIgnored || ignoredTags.has(tag);
      if (!ignored) visit(node.openingElement, false);
      if (!ignored) for (const child of node.children) {
        if (ts.isJsxText(child)) {
          const value = child.text.replace(/\s+/g, ' ').trim();
          if (value && /[A-Za-z\u4e00-\u9fff]/.test(value)) results.push({ file: path.relative(root, file).replaceAll('\\', '/'), line: tree.getLineAndCharacterOfPosition(child.getStart(tree)).line + 1, kind: 'text', value });
        }
      }
      for (const child of node.children) visit(child, ignored);
      return;
    }
    if (ts.isJsxSelfClosingElement(node) || ts.isJsxOpeningElement(node)) {
      const tag = node.tagName.getText(tree).toLowerCase();
      if (!inIgnored && !ignoredTags.has(tag)) for (const prop of node.attributes.properties) {
        if (ts.isJsxAttribute(prop) && visibleAttributes.has(prop.name.getText(tree)) && prop.initializer && ts.isStringLiteral(prop.initializer)) {
          results.push({ file: path.relative(root, file).replaceAll('\\', '/'), line: tree.getLineAndCharacterOfPosition(prop.getStart(tree)).line + 1, kind: prop.name.getText(tree), value: prop.initializer.text });
        }
      }
    }
    ts.forEachChild(node, (child) => visit(child, inIgnored));
  };
  visit(tree);
}
const groups = Map.groupBy(results, (item) => item.file);
if (process.argv.includes('--details')) {
  console.log(JSON.stringify(results, null, 2));
  process.exit(0);
}
for (const [file, entries] of groups) console.log(`${file}\t${entries.length}`);
console.log(`Total potential hard-coded user-visible strings: ${results.length}`);
