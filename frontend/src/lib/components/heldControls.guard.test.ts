import { describe, expect, expectTypeOf, it } from 'vitest';
import { parse, type AST } from 'svelte/compiler';
import { frontendSources } from '../testing/sources';
import type { MenuTriggerProps } from './menu';
import type { PopoverTriggerProps } from './Popover.svelte';

// A temporary refusal needs words. Check the markup on every surface,
// including Big Picture and the showcase. Allow the showcase's explicit
// demonstrations of native disabled controls, and nothing else.
const PINNED: Record<string, { count: number; why: string }> = {
  'routes/showcase/ShowcaseActions.svelte': { count: 1, why: 'Disabled button beside a button with a reason' },
  'routes/showcase/ShowcaseFields.svelte': { count: 3, why: 'Native disabled examples for Toggle, Select and TextField' },
};

const controls = new Set(['Button', 'IconButton', 'Toggle', 'Select', 'TextField']);
type Expr = AST.ExpressionTag['expression'];
type Constants = Map<string, Expr>;

// Follow simple local constants only. Computed words still need a DOM
// test for each condition that can hold the control.
function canSay(expr: Expr, constants: Constants, depth = 0): boolean {
  if (depth > 8) return false;
  const says = (value: Expr) => canSay(value, constants, depth + 1);
  switch (expr.type) {
    case 'Literal': return typeof expr.value === 'string' && Boolean(expr.value.trim());
    case 'Identifier': {
      const value = constants.get(expr.name);
      return value ? says(value) : expr.name !== 'undefined';
    }
    case 'ConditionalExpression': return says(expr.consequent) || says(expr.alternate);
    case 'LogicalExpression': return says(expr.right) || (expr.operator !== '&&' && says(expr.left));
    case 'TemplateLiteral': return expr.quasis.some((q) => q.value.raw.trim()) || expr.expressions.some(says);
    default: return true;
  }
}

function missing(control: AST.Component, constants: Constants, trigger: boolean, path: string): boolean {
  const key = control.name === 'TextField' ? 'disabledReason' : 'reason';
  let disabled = false;
  let reason = false;
  // An unknown spread might carry disabled or overwrite an earlier
  // reason. Trigger snippets only supply the two typed contracts below.
  function spread(expr: Expr, depth = 0) {
    if (depth < 8 && expr.type === 'Identifier') {
      if (trigger && expr.name === 'props') return;
      if (path === 'lib/components/GameListRow.svelte' && expr.name === 'trigger') return;
      const value = constants.get(expr.name);
      if (value) return spread(value, depth + 1);
    }
    if (path === 'routes/installed/InstalledGrid.svelte' && expr.type === 'CallExpression'
      && expr.callee.type === 'Identifier' && expr.callee.name === 'moreMenu') return;
    if (expr.type !== 'ObjectExpression' || depth >= 8) {
      disabled = true;
      reason = false;
      return;
    }
    for (const prop of expr.properties) {
      if (prop.type === 'SpreadElement') {
        spread(prop.argument, depth + 1);
        continue;
      }
      const name = prop.key.type === 'Literal' ? prop.key.value : !prop.computed && prop.key.type === 'Identifier' ? prop.key.name : null;
      if (name == null || name === 'disabled') disabled = true;
      if (name == null) reason = false;
      if (name === key) reason = canSay(prop.value as Expr, constants);
    }
  }
  for (const attr of control.attributes) {
    if (attr.type === 'SpreadAttribute') spread(attr.expression);
    if (attr.type !== 'Attribute') continue;
    if (attr.name === 'disabled') disabled = true;
    if (attr.name !== key) continue;
    const parts = attr.value === true ? [] : Array.isArray(attr.value) ? attr.value : [attr.value];
    reason = parts.some((part) => part.type === 'Text' ? part.data.trim() : canSay(part.expression, constants));
  }
  return disabled && !reason;
}

function unheld(text: string, path = ''): number {
  const gamepad = path.startsWith('lib/bigpicture/') || path === 'lib/components/BigPictureShell.svelte';
  if (!gamepad && !/<(?:Button|IconButton|Toggle|Select|TextField)\b/.test(text)) return 0;
  const ast = parse(text, { modern: true });
  const constants: Constants = new Map();
  for (const statement of ast.instance?.content.body ?? []) {
    if (statement.type !== 'VariableDeclaration' || statement.kind !== 'const') continue;
    for (const { id, init } of statement.declarations) {
      if (id.type === 'Identifier' && init) constants.set(id.name, init);
    }
  }
  let count = 0;
  function visit(value: unknown, parent = '', trigger = false) {
    if (!value || typeof value !== 'object') return;
    const node = value as AST.TemplateNode;
    // Native disabled drops gamepad focus even if the button stays on screen.
    if (gamepad && node.type === 'RegularElement' && node.name === 'button'
      && node.attributes.some((attr) => attr.type === 'Attribute' && attr.name === 'disabled')) count++;
    if (node.type === 'Component') {
      if (controls.has(node.name) && missing(node, constants, trigger, path)) count++;
      visit(node.fragment, node.name, trigger);
      return;
    }
    if (node.type === 'SnippetBlock') {
      const menu = ['DropdownMenu', 'Popover', 'ReactionPicker'].includes(parent);
      visit(node.body, parent, menu && node.expression.name === 'trigger');
      return;
    }
    for (const [key, child] of Object.entries(value)) {
      if (!['metadata', 'loc', 'attributes', 'expression'].includes(key)) visit(child, parent, trigger);
    }
  }
  visit(ast.fragment);
  return count;
}

function counts(): Record<string, number> {
  const out: Record<string, number> = {};
  for (const [path, text] of Object.entries(frontendSources)) {
    if (!path.endsWith('.svelte') || path.startsWith('lib/testing/')) continue;
    const found = unheld(text, path);
    if (found > 0) out[path] = found;
  }
  return out;
}

describe('held controls guard', () => {
  it('reads tags whole: multi-line, a `>` in braces, `{disabled}` and a bare `disabled`, and no aria-disabled', () => {
    expect(unheld('<Button\n  size="sm"\n  disabled={a > b}\n  onclick={go}\n>Go</Button>')).toBe(1);
    expect(unheld('<IconButton label="x" {disabled} />')).toBe(1);
    expect(unheld('<Button disabled>Go</Button>')).toBe(1);
    expect(unheld('<Button disabled={busy} reason={msg("modals.actionRunning")}>Go</Button>')).toBe(0);
    expect(unheld('<Button {disabled} {reason}>Go</Button>')).toBe(0);
    expect(unheld('<Button aria-disabled="true" data-disabled>Go</Button>')).toBe(0);
    expect(unheld('<ButtonGroup disabled />')).toBe(0);
    expect(unheld('<script>const x = "<Button disabled>";</script><p></p>')).toBe(0);
  });

  it('protects native gamepad targets on pages and in the shell', () => {
    for (const path of ['lib/bigpicture/components/Page.svelte', 'lib/components/BigPictureShell.svelte']) {
      expect(unheld('<button {disabled}></button><button disabled={busy}></button><button aria-disabled={held}></button>', path)).toBe(2);
    }
  });

  it('covers selectors, toggles and the text field’s own reason prop', () => {
    expect(unheld('<Toggle disabled /><Select {disabled} /><TextField disabled />')).toBe(3);
    expect(unheld('<Toggle disabled reason="Loading" /><Select {disabled} {reason} /><TextField disabled disabledReason="Loading" />')).toBe(0);
    expect(unheld('<TextField {disabled} reason="unused prop" />')).toBe(1);
    expect(unheld('<!-- <Button disabled /> --><Button onclick={() => log("disabled")} />')).toBe(0);
  });

  it('rejects a permanently empty reason and a bare reason attribute', () => {
    expect(unheld('<Button disabled reason="" /><IconButton disabled reason={" "}/><Toggle disabled reason />')).toBe(3);
    expect(unheld('<Select disabled reason={flag ? "" : null} />')).toBe(1);
    expect(unheld('<Button disabled={busy} reason={busy ? "Loading" : ""}/>')).toBe(0);
    expect(unheld('<script>const why = "";</script><Button disabled reason={why}/>')).toBe(1);
  });

  it('exempts only the typed props passed to menu and popover triggers', () => {
    expectTypeOf<Extract<'disabled' | 'reason', keyof MenuTriggerProps | keyof PopoverTriggerProps>>().toBeNever();
    expect(unheld('<DropdownMenu>{#snippet trigger({ props })}<IconButton {...props}/>{/snippet}</DropdownMenu>')).toBe(0);
    expect(unheld('<Other>{#snippet trigger({ props })}<IconButton {...props}/>{/snippet}</Other>')).toBe(1);
  });

  it('checks object spreads, including nested ones and props of unknown origin', () => {
    expect(unheld('<Button {...props}/>')).toBe(1);
    expect(unheld('<script>const props = { disabled: busy };</script><Toggle {...props}/>')).toBe(1);
    expect(unheld('<Button {...{ disabled: busy, reason: "Wait" }}/>')).toBe(0);
    expect(unheld('<Select {...{ ...other, disabled, reason: "" }}/>')).toBe(1);
    expect(unheld('<IconButton {...props} {reason}/>')).toBe(0);
    expect(unheld('<Button {...{ title: "disabled" }}/>')).toBe(0);
  });

  it('holds every file to its pin: none over it, none missing, no pin above its count', () => {
    const found = counts();
    const over = Object.entries(found)
      .filter(([path, count]) => count > (PINNED[path]?.count ?? 0))
      .map(([path, count]) => `${path}: ${count} natively disabled without a reason, pinned ${PINNED[path]?.count ?? 'nowhere'}`);
    const stale = Object.entries(PINNED)
      .filter(([path, pin]) => pin.count > (found[path] ?? 0))
      .map(([path, pin]) => `${path}: pinned ${pin.count}, found ${found[path] ?? 0}: lower the pin`);
    expect(over).toEqual([]);
    expect(stale).toEqual([]);
  });

  it('gives every pin a reason', () => {
    expect(Object.entries(PINNED).filter(([, pin]) => pin.count < 1 || !pin.why.trim())).toEqual([]);
  });
});
