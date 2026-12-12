import { screen } from '@testing-library/svelte';
import { createRawSnippet } from 'svelte';
import { describe, expect, it, vi } from 'vitest';
import { ruleBody, styleOf } from '../testing/css';
import { renderDom } from '../testing/dom';
import { description, hintOnFocus } from '../testing/hints';
import TextLinkHarness from '../testing/TextLinkHarness.svelte';
import TextLink from './TextLink.svelte';
import source from './TextLink.svelte?raw';

describe('TextLink given an address', () => {
  it('is a real link to it, named by its text, with the attributes it was given', () => {
    renderDom(TextLinkHarness, { onforgot: vi.fn() });
    const link = screen.getByRole('link', { name: 'guide' });
    expect(link.tagName).toBe('A');
    expect(link.getAttribute('href')).toBe('https://example.com/guide');
    expect(link.getAttribute('target')).toBe('_blank');
    expect(link.getAttribute('rel')).toBe('noopener noreferrer');
    expect(link.closest('p')?.textContent).toBe('Read the guide first.');
  });
});

describe('TextLink given an action', () => {
  it('wears the muted tone only when asked', () => {
    renderDom(TextLinkHarness, { onforgot: vi.fn() });
    expect(screen.getByRole('link', { name: 'Library' }).classList.contains('muted')).toBe(true);
    expect(screen.getByRole('link', { name: 'guide' }).classList.contains('muted')).toBe(false);
  });

  it('is a button that submits no form, named by its text, and runs the action on a press', async () => {
    const onforgot = vi.fn();
    const { user } = renderDom(TextLinkHarness, { onforgot });
    const action = screen.getByRole('button', { name: 'Reset it' });
    expect(action.tagName).toBe('BUTTON');
    expect(action.getAttribute('type')).toBe('button');
    expect(action.getAttribute('data-kind')).toBe('forgot');
    expect(screen.queryByRole('link', { name: 'Reset it' })).toBeNull();

    await user.click(action);

    expect(onforgot).toHaveBeenCalledTimes(1);
  });

  it('Tab reaches it in the order of the text; Enter and Space run the action', async () => {
    const onforgot = vi.fn();
    const { user } = renderDom(TextLinkHarness, { onforgot });
    await user.tab();
    expect(document.activeElement).toBe(screen.getByRole('link', { name: 'guide' }));
    await user.tab();
    const action = screen.getByRole('button', { name: 'Reset it' });
    expect(document.activeElement).toBe(action);

    await user.keyboard('{Enter}');
    await user.keyboard(' ');

    expect(onforgot).toHaveBeenCalledTimes(2);
  });

  it('disabled, runs nothing and is passed over by Tab', async () => {
    const onforgot = vi.fn();
    const { user } = renderDom(TextLinkHarness, { onforgot, disabled: true });
    const action = screen.getByRole('button', { name: 'Reset it' }) as HTMLButtonElement;
    expect(action.disabled).toBe(true);

    await user.click(action);
    await user.tab();
    await user.tab();

    expect(onforgot).not.toHaveBeenCalled();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'After' }));
  });
});

describe('TextLink held with a reason', () => {
  const REASON = 'Sign in first';
  const label = createRawSnippet(() => ({ render: () => '<span>Reset it</span>' }));

  it('stays in the Tab order, says why, and neither a press, Enter nor Space runs the action', async () => {
    const onclick = vi.fn();
    const onkeydown = vi.fn();
    const { user } = renderDom(TextLink, { onclick, onkeydown, disabled: true, reason: REASON, children: label });
    const action = screen.getByRole('button', { name: 'Reset it' });

    await user.tab();
    expect(document.activeElement).toBe(action);
    expect(action.hasAttribute('disabled')).toBe(false);
    expect(action.getAttribute('aria-disabled')).toBe('true');
    expect(description(action)).toBe(REASON);

    await user.keyboard('{Enter}');
    await user.keyboard(' ');
    await user.click(action);

    expect(onclick).not.toHaveBeenCalled();
    expect(onkeydown).not.toHaveBeenCalled();
    expect(document.activeElement).toBe(action);
  });

  it('shows the reason as its hint on keyboard focus', async () => {
    renderDom(TextLink, { onclick: vi.fn(), disabled: true, reason: REASON, children: label });
    expect(await hintOnFocus(screen.getByRole('button', { name: 'Reset it' }))).toBe(REASON);
  });

  it('with an empty reason or not disabled, it runs as usual and says nothing more', async () => {
    const onclick = vi.fn();
    const { user, rerender } = renderDom(TextLink, { onclick, disabled: false, reason: '', children: label });
    const action = screen.getByRole('button', { name: 'Reset it' });
    expect(action.hasAttribute('aria-disabled')).toBe(false);
    expect(description(action)).toBe('');

    await user.click(action);
    expect(onclick).toHaveBeenCalledOnce();

    await rerender({ onclick, disabled: true, reason: '', children: label });
    expect((action as HTMLButtonElement).disabled).toBe(true);
  });
});

describe('TextLink with a mark beside its text', () => {
  it('draws the mark the caller passes on the side it names, hidden from the name', () => {
    renderDom(TextLinkHarness, { onforgot: vi.fn() });
    const wiki = screen.getByRole('link', { name: 'wiki' });
    const back = screen.getByRole('link', { name: 'Back to the library' });
    const mark = (link: HTMLElement, side: string) => link.querySelector(`.mark.${side}`);
    expect(mark(wiki, 'end')?.querySelector('svg')).toBeInstanceOf(SVGElement);
    expect(mark(wiki, 'end')?.getAttribute('aria-hidden')).toBe('true');
    expect(wiki.lastElementChild).toBe(mark(wiki, 'end'));
    expect(mark(back, 'start')?.querySelector('svg')).toBeInstanceOf(SVGElement);
    expect(back.firstElementChild).toBe(mark(back, 'start'));
    expect(mark(wiki, 'start')).toBeNull();
  });

  it('sizes, spaces and aligns the mark itself, so a caller passes a bare icon', () => {
    const css = styleOf(source, 'TextLink.svelte');
    expect(ruleBody(css, '.mark :global(svg)')).toMatchObject({ width: 'var(--link-icon)', height: 'var(--link-icon)' });
    expect(ruleBody(css, '.mark')).toMatchObject({ display: 'inline-block', 'vertical-align': 'var(--link-icon-drop)' });
    expect(ruleBody(css, '.mark.start')).toEqual({ 'margin-inline-end': 'var(--link-icon-gap)' });
    expect(ruleBody(css, '.mark.end')).toEqual({ 'margin-inline-start': 'var(--link-icon-gap)' });
  });
});

// jsdom lays nothing out: what keeps the line as it is and the one focus ring are read from the style.
describe('TextLink in a line of text', () => {
  const css = styleOf(source, 'TextLink.svelte');

  it('takes the font and the line height of the text around it and adds no box of its own', () => {
    const link = ruleBody(css, '.text-link');
    expect(link).toMatchObject({ display: 'inline', padding: '0', border: '0', font: 'inherit', 'line-height': 'inherit', 'vertical-align': 'baseline' });
    expect(Object.keys(link).some((prop) => /^(?:height|min-height|margin)/.test(prop))).toBe(false);
  });

  it('is told from the text by more than its colour, and keeps the focus ring every control has', () => {
    expect(ruleBody(css, '.text-link')['text-decoration-line']).toBe('underline');
    expect(css).not.toMatch(/\boutline\b/);
    expect(css).not.toMatch(/:focus/);
  });

  it('has a muted tone for a link that is part of the furniture (a breadcrumb), which still turns to the text colour on hover', () => {
    expect(ruleBody(css, '.text-link').color).toBe('var(--accent-text)');
    expect(ruleBody(css, '.text-link.muted').color).toBe('var(--text-2)');
    // Muted is a colour only: it keeps the underline, so even in a sentence it is told by more than colour.
    expect(Object.keys(ruleBody(css, '.text-link.muted'))).toEqual(['color']);
    expect(css.indexOf('.text-link.muted')).toBeLessThan(css.indexOf(".text-link:hover:not(:disabled, [aria-disabled='true'])"));
  });

  // A browser lays a <button> out as one box, whatever its display: the action form cannot break
  // across lines as the link form does. A long label wraps inside its own box instead of running
  // out of the line.
  it('as an action, keeps a long label inside the line it sits in', () => {
    expect(ruleBody(css, 'button.text-link')).toEqual({ 'max-width': '100%', 'overflow-wrap': 'anywhere', 'white-space': 'normal' });
  });

  it('has a hover and a disabled look, and a disabled one does not change on hover', () => {
    expect(ruleBody(css, ".text-link:hover:not(:disabled, [aria-disabled='true'])").color).toBe('var(--text)');
    expect(ruleBody(css, ".text-link:is(:disabled, [aria-disabled='true'])")).toMatchObject({ cursor: 'default' });
  });
});

describe('TextLink kept to one line', () => {
  const css = styleOf(source, 'TextLink.svelte');

  it('is still named by its whole text, as a link and as an action, and runs the action', async () => {
    const onforgot = vi.fn();
    const { user } = renderDom(TextLinkHarness, { onforgot });
    const link = screen.getByRole('link', { name: 'The Legend of Heroes: Trails in the Sky the 3rd' });
    const action = screen.getByRole('button', { name: 'A player with a very long display name' });
    expect(link.classList.contains('truncate')).toBe(true);
    expect(action.classList.contains('truncate')).toBe(true);
    expect(screen.getByRole('link', { name: 'guide' }).classList.contains('truncate')).toBe(false);

    action.focus();
    await user.keyboard('{Enter}');
    expect(onforgot).toHaveBeenCalledOnce();
  });

  // The rule wins over the action form's own wrapping (`button.text-link`): two classes against a tag
  // and a class.
  it('cuts its text with an ellipsis inside its own box, in either form, and leaves the focus ring alone', () => {
    const rule = ruleBody(css, '.text-link.truncate');
    expect(rule).toMatchObject({ display: 'inline-block', 'max-width': '100%', overflow: 'hidden', 'text-overflow': 'ellipsis', 'white-space': 'nowrap' });
    expect(Object.keys(rule).filter((prop) => prop.startsWith('outline'))).toEqual([]);
  });
});

describe('TextLink as a title that is itself the link', () => {
  const css = styleOf(source, 'TextLink.svelte');
  const title = createRawSnippet(() => ({ render: () => '<span>Hades</span>' }));

  it('wears the plain tone only when asked, and stays a button named by its text that runs the action', async () => {
    const onclick = vi.fn();
    const { user } = renderDom(TextLink, { onclick, tone: 'plain', children: title });
    const link = screen.getByRole('button', { name: 'Hades' });
    expect(link.classList.contains('plain')).toBe(true);
    expect(link.classList.contains('muted')).toBe(false);

    await user.click(link);
    expect(onclick).toHaveBeenCalledOnce();
  });

  // A heading over a picture takes the colour of the text it stands in, on hover too; it is not in a
  // sentence, so the underline shows under the pointer only.
  it('takes the colour of the text around it, at rest and hovered, and shows its underline on hover only', () => {
    expect(ruleBody(css, '.text-link.plain')).toEqual({ color: 'inherit', 'text-decoration-line': 'none' });
    expect(ruleBody(css, ".text-link.plain:hover:not(:disabled, [aria-disabled='true'])")).toEqual({ color: 'inherit', 'text-decoration-line': 'underline' });
    expect(css.indexOf(".text-link.plain:hover:not(:disabled, [aria-disabled='true'])")).toBeGreaterThan(css.indexOf(".text-link:hover:not(:disabled, [aria-disabled='true'])"));
  });
});
