import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../../lib/i18n';
import type { Source } from '../../lib/services/sources';
import { sourceErrorText } from '../../lib/sources/sourceErrors';
import { sourceProgress } from '../../lib/stores/sourceProgress';
import { refreshingAll, sources, sourcesLoaded } from '../../lib/stores/sources';
import { ruleBody, styleOf } from '../../lib/testing/css';
import { user } from '../../lib/testing/dom';
import { describedControls, hintOnFocus } from '../../lib/testing/hints';
import Sources from './Sources.svelte';
import row from './SourceRow.svelte?raw';
import page from './Sources.svelte?raw';

vi.mock('@wailsio/runtime', async () => (await import('../../lib/testing/dom')).wailsRuntime());
vi.mock('../../lib/services/backend', () => ({ inWails: false }));

function source(over: Partial<Source>): Source {
  return {
    id: 's1', name: 'Main feed', type: 'json', url: 'https://example.invalid/feed.json', enabled: true, status: 'active', health: 'healthy',
    lastUpdatedAt: null, lastError: '', fingerprint: '', feedVersion: 1, entries: 10, invalid: 0, matched: 7, review: 2, unmatched: 1, createdAt: '',
    ...over,
  } as Source;
}

let app: HTMLDivElement;

beforeEach(() => {
  // jsdom has no ResizeObserver; the status filter measures its plate with one.
  vi.stubGlobal('ResizeObserver', class {
    observe() {}
    unobserve() {}
    disconnect() {}
  });
  sourcesLoaded.set(true);
  app = document.createElement('div');
  app.id = 'app';
  document.body.append(app);
});

afterEach(() => {
  vi.unstubAllGlobals();
  sources.set([]);
  sourcesLoaded.set(false);
  document.body.replaceChildren();
});

// Every hint of a source row reaches a keyboard and a screen-reader user: it is the description of a
// control in the Tab order, and keyboard focus on that control shows it.
async function expectReachable(text: string) {
  const controls = describedControls(document, text);
  expect(controls, text).toHaveLength(1);
  expect(await hintOnFocus(controls[0])).toBe(text);
}

describe('Sources: row hints without a mouse', () => {
  it('the insecure-source warning is the description of the source button', async () => {
    sources.set([source({ url: 'http://example.invalid/feed.json', insecure: true })]);
    render(Sources, { target: app, props: {} });
    await expectReachable(msg('transfers.sourcesInsecureTooltip'));
    const [control] = describedControls(document, msg('transfers.sourcesInsecureTooltip'));
    expect(control.textContent).toContain('Main feed');
  });

  it('the reason a source fails is reachable from its status', async () => {
    sources.set([source({ status: 'error', lastError: 'feed answered 503' })]);
    render(Sources, { target: app, props: {} });
    const reason = sourceErrorText('feed answered 503');
    await expectReachable(reason);
    expect(screen.getByRole('button', { name: msg('common.error'), description: reason })).toBeTruthy();
  });

  it('the warnings of a source are reachable from its health mark', async () => {
    sources.set([source({ health: 'warning', warnings: ['duplicate entries'] })]);
    render(Sources, { target: app, props: {} });
    const text = msg('transfers.sourcesHealthHint', { label: msg('transfers.sourcesHealthWarning'), warnings: 'duplicate entries' });
    await expectReachable(text);
    expect(screen.getByRole('button', { name: msg('transfers.sourcesHealthWarning') })).toBeTruthy();
  });

  it('the match breakdown, unmatched count included, is reachable from the counts', async () => {
    sources.set([source({})]);
    render(Sources, { target: app, props: {} });
    await expectReachable(msg('transfers.sourcesMatchTooltip', { matched: '7', review: '2', unmatched: '1' }));
  });

  it('the counts are a text link named in words, not by their digits', async () => {
    sources.set([source({}), source({ id: 's2', name: 'Old feed', matched: 3, review: 0 })]);
    render(Sources, { target: app, props: {} });

    const withReview = screen.getByRole('button', { name: msg('transfers.sourcesMatchReviewName', { matched: '7', review: '2' }) });
    expect(withReview.textContent).toContain('+2');
    expect(withReview.classList.contains('text-link')).toBe(true);
    screen.getByRole('button', { name: msg('transfers.sourcesMatchName', { matched: '3' }) }).focus();

    await user().keyboard('{Enter}');

    expect(await screen.findByRole('dialog')).toBeTruthy();
  });
});

describe('Sources: the error and health marks of a row', () => {
  it('are base icon buttons that the keyboard presses to open the source', async () => {
    sources.set([
      source({ id: 's1', name: 'Main feed', status: 'error', lastError: 'feed answered 503' }),
      source({ id: 's2', name: 'Old feed', health: 'warning', warnings: ['duplicate entries'] }),
    ]);
    render(Sources, { target: app, props: {} });
    const error = screen.getByRole('button', { name: msg('common.error'), description: sourceErrorText('feed answered 503') });
    const health = screen.getByRole('button', { name: msg('transfers.sourcesHealthWarning') });
    expect([error, health].map((mark) => mark.classList.contains('icon-btn'))).toEqual([true, true]);
    error.focus();

    await user().keyboard('{Enter}');

    expect(await screen.findByRole('dialog')).toBeTruthy();
  });

  // A status colour painted by the row's own stylesheet is one the status-surface guard can see.
  it('take their status colour from the row’s stylesheet, not from a prop on the icon', () => {
    sources.set([
      source({ id: 's1', name: 'Main feed', status: 'error', lastError: 'feed answered 503' }),
      source({ id: 's2', name: 'Old feed', health: 'warning', warnings: ['duplicate entries'] }),
      source({ id: 's3', name: 'Broken feed', health: 'error' }),
    ]);
    render(Sources, { target: app, props: {} });
    const marks = [
      [screen.getByRole('button', { name: msg('common.error') }), 'danger'],
      [screen.getByRole('button', { name: msg('transfers.sourcesHealthWarning') }), 'warning'],
      [screen.getByRole('button', { name: msg('transfers.sourcesHealthError') }), 'danger'],
    ] as const;
    const css = styleOf(row, 'SourceRow');

    for (const [button, kind] of marks) {
      const icon = button.querySelector(`.mark.${kind} svg`);
      expect(icon, kind).not.toBeNull();
      expect(icon?.getAttribute('stroke')).toBe('currentColor');
      expect(ruleBody(css, `.mark.${kind}`).color).toBe(`var(--${kind})`);
    }
  });
});

describe('Sources: the status filter', () => {
  it('is a named radio group with a count on every choice, and choosing one filters the list', async () => {
    sources.set([
      source({ id: 's1', name: 'Main feed', status: 'active' }),
      source({ id: 's2', name: 'Old feed', status: 'disabled', enabled: false }),
    ]);
    render(Sources, { target: app, props: {} });

    const filter = screen.getByRole('radiogroup', { name: msg('transfers.sourcesStatusFilterLabel') });
    const all = within(filter).getByRole('radio', { name: `${msg('transfers.sourcesTabAll')} 2` });
    expect(all.getAttribute('aria-checked')).toBe('true');
    expect(screen.queryByRole('tablist')).toBeNull();
    expect(screen.getByText('Main feed')).toBeTruthy();
    expect(screen.getByText('Old feed')).toBeTruthy();

    const disabled = within(filter).getByRole('radio', { name: `${msg('transfers.sourcesTabDisabled')} 1` });
    await user().click(disabled);

    expect(disabled.getAttribute('aria-checked')).toBe('true');
    expect(all.getAttribute('aria-checked')).toBe('false');
    expect(screen.queryByText('Main feed')).toBeNull();
    expect(screen.getByText('Old feed')).toBeTruthy();
  });
});

describe('Sources: where sources are fetched', () => {
  it('is a standing fact of the page on the base notice, read in its flow and not announced', () => {
    render(Sources, { target: app, props: {} });

    const text = screen.getByText(msg('transfers.sourcesNotice'));
    const notice = text.closest('.notice');
    expect(notice?.getAttribute('data-tone')).toBe('info');
    expect(notice?.querySelector('[role="status"], [role="alert"]')).toBeNull();
  });
});

describe('Sources: an empty list', () => {
  it('says so in a heading right under the page title', () => {
    render(Sources, { target: app, props: {} });

    expect(screen.getByRole('heading', { level: 1, name: msg('transfers.sourcesTitle') })).toBeTruthy();
    expect(screen.getByRole('heading', { level: 2, name: msg('transfers.sourcesEmptyTitle') })).toBeTruthy();
  });

  it('with sources filtered away, says so at the same level', async () => {
    sources.set([source({})]);
    render(Sources, { target: app, props: {} });
    await fireEvent.click(screen.getByRole('radio', { name: (name) => name.startsWith(msg('transfers.sourcesTabDisabled')) }));

    expect(screen.getByRole('heading', { level: 2, name: msg('transfers.sourcesEmptyFilteredTitle') })).toBeTruthy();
  });
});

describe('Sources: refreshing all', () => {
  afterEach(() => {
    refreshingAll.set(false);
    sourceProgress.set({});
  });

  // The button's text already says how far the refresh is; the bar inside only draws it.
  it('the refresh-all button is named by its text alone, the bar in it is hidden', () => {
    sources.set([source({ status: 'updating' })]);
    sourceProgress.set({ s1: { stage: 'match', done: 5, total: 10, startedAt: 0, sawMatch: true } });
    refreshingAll.set(true);
    render(Sources, { target: app, props: {} });

    expect(screen.getByRole('button', { name: msg('transfers.sourcesRefreshAllProgress', { percent: 55 }) })).toBeTruthy();
    expect(screen.getAllByRole('progressbar').map((bar) => bar.getAttribute('aria-label'))).toEqual(['Main feed']);
  });
});

// A text link is told from the text around it by its underline, and an underline does not draw on a
// box that is not inline (inline-flex, inline-block, flex, grid, block): whatever a link holds has to
// stay inline. Read from the source: jsdom applies no stylesheet.
describe('Sources: what its text links hold', () => {
  it('is inline, so the link\'s underline draws on it', () => {
    const style = /<style>([\s\S]*?)<\/style>/.exec(row)?.[1] ?? '';
    const boxed = new Set(
      [...style.matchAll(/([^{}]+)\{([^{}]*)\}/g)]
        .filter((rule) => /(^|;)\s*display\s*:\s*(?!inline\s*;|contents)/.test(rule[2]))
        .flatMap((rule) => [...rule[1].matchAll(/\.([\w-]+)/g)].map((m) => m[1])),
    );
    const links = [...row.matchAll(/<TextLink\b[\s\S]*?<\/TextLink>/g)].map((m) => m[0]);
    expect(links.length).toBeGreaterThan(0);
    const held = links.flatMap((link) => [...link.matchAll(/\bclass="([^"]*)"/g)].flatMap((m) => m[1].split(/\s+/)));
    expect(held.filter((name) => boxed.has(name))).toEqual([]);
  });
});

// R7: the screen's spacing comes from the scale, and no window width hides a part of a row: the
// smallest window (960 px) shows the counts too. Read from the source: jsdom lays nothing out.
describe('Sources: its stylesheets', () => {
  const sheets = { Sources: styleOf(page, 'Sources'), SourceRow: styleOf(row, 'SourceRow') };

  it('scales the status filters and source list together without shrinking the heading or notice', () => {
    sources.set([source({})]);
    render(Sources, { target: app, props: {} });

    const filter = screen.getByRole('radiogroup');
    const list = screen.getByRole('list', { name: msg('transfers.sourcesTitle') });
    for (const part of [filter, list]) expect(part.closest('.compact')).not.toBeNull();
    expect(screen.getByRole('heading', { level: 1 }).closest('.compact')).toBeNull();
    expect(screen.getByText(msg('transfers.sourcesNotice')).closest('.compact')).toBeNull();
    expect(ruleBody(sheets.Sources, '.compact').zoom).toBe('calc(2 / 3)');
  });

  it('R7: space parts with the spacing scale only', () => {
    const off = Object.entries(sheets).flatMap(([name, css]) =>
      [...css.matchAll(/(?:^|[;{\s])((?:gap|row-gap|column-gap|padding|margin)(?:-[a-z]+)?)\s*:\s*([^;}]+)/g)]
        .filter(([, , value]) => value.trim().split(/\s+/).some((part) => part !== '0' && part !== 'auto' && !/^var\(--space-\d+\)$/.test(part)))
        .map(([, prop, value]) => `${name}: ${prop}: ${value.trim()}`),
    );
    expect(off).toEqual([]);
  });

  it('R7: holds no rule by window width, and hides nothing', () => {
    for (const [name, css] of Object.entries(sheets)) {
      expect(css, name).not.toMatch(/@media/);
      expect(css, name).not.toMatch(/display\s*:\s*none/);
    }
  });
});
