import ts from 'typescript';

interface Subscription {
  file: string;
  name: string;
  generated: boolean;
  via: 'call' | 'table' | 'loop';
}

/** Resolve direct subscriptions and the event tables iterated by stores, including in Svelte scripts. */
export function eventSubscriptions(file: string, text: string, generated: ReadonlyMap<string, string>): Subscription[] {
  if (!/\b(?:Events\.(?:On|Once)|on|onOverlayEvent)\s*\(|\w+Events\s*=/.test(text)) return [];
  const code = file.endsWith('.svelte') ? [...text.matchAll(/<script\b[^>]*>([\s\S]*?)<\/script>/g)].map((m) => m[1]).join('\n') : text;
  const tree = ts.createSourceFile(file, code, ts.ScriptTarget.Latest, false, ts.ScriptKind.TS);
  const namespaces = new Set<string>();
  const tables = new Map<string, ts.Expression>();
  const found: Subscription[] = [];

  function collect(node: ts.Expression, via: Subscription['via']) {
    if (ts.isStringLiteralLike(node) && node.text.includes(':')) {
      found.push({ file, name: node.text, via, generated: false });
    } else if (ts.isPropertyAccessExpression(node) && namespaces.has(node.expression.getText(tree))) {
      found.push({ file, name: generated.get(node.name.text) ?? node.getText(tree), via, generated: true });
    } else if (ts.isAsExpression(node) || ts.isSatisfiesExpression(node) || ts.isParenthesizedExpression(node)) {
      collect(node.expression, via);
    } else if (ts.isArrayLiteralExpression(node)) {
      for (const item of node.elements) collect(item, via);
    } else if (ts.isObjectLiteralExpression(node)) {
      for (const property of node.properties) if (ts.isPropertyAssignment(property)) collect(property.initializer, via);
    }
  }

  function visit(node: ts.Node, loop?: { variable: string; values: ts.Expression }) {
    if (ts.isImportDeclaration(node) && ts.isStringLiteral(node.moduleSpecifier) && node.moduleSpecifier.text.endsWith('/events')) {
      const imports = node.importClause?.namedBindings;
      if (imports && ts.isNamespaceImport(imports) && node.moduleSpecifier.text.endsWith('/bindings/events')) {
        namespaces.add(imports.name.text);
      } else if (imports && ts.isNamedImports(imports)) {
        for (const binding of imports.elements) {
          if ((binding.propertyName ?? binding.name).text === 'AppEvents') namespaces.add(binding.name.text);
        }
      }
    }
    if (ts.isVariableDeclaration(node) && ts.isIdentifier(node.name) && node.initializer) {
      tables.set(node.name.text, node.initializer);
      if (node.name.text.endsWith('Events')) collect(node.initializer, 'table');
    }
    if (ts.isCallExpression(node) && ts.isPropertyAccessExpression(node.expression) && node.expression.name.text === 'map') {
      const source = node.expression.expression;
      const callback = node.arguments[0];
      const values = ts.isIdentifier(source) ? tables.get(source.text) : source;
      if (values && callback && (ts.isArrowFunction(callback) || ts.isFunctionExpression(callback))) {
        const variable = callback.parameters[0]?.name;
        if (variable && ts.isIdentifier(variable)) {
          visit(callback.body, { variable: variable.text, values });
          return;
        }
      }
    }
    if (ts.isForOfStatement(node) && ts.isVariableDeclarationList(node.initializer)) {
      const variable = node.initializer.declarations[0]?.name;
      const source = node.expression;
      const holder = ts.isCallExpression(source) && source.expression.getText(tree) === 'Object.values' ? source.arguments[0] : source;
      const values = ts.isIdentifier(holder) ? tables.get(holder.text) : holder;
      if (variable && ts.isIdentifier(variable) && values) {
        visit(node.statement, { variable: variable.text, values });
        return;
      }
    }
    if (ts.isCallExpression(node) && /^(?:Events\.(?:On|Once)|on|onOverlayEvent)$/.test(node.expression.getText(tree))) {
      const first = node.arguments[0];
      if (!first) return;
      if (loop && ts.isIdentifier(first) && first.text === loop.variable) collect(loop.values, 'loop');
      else collect(first, 'call');
    }
    ts.forEachChild(node, (child) => visit(child, loop));
  }
  visit(tree);
  return found;
}
