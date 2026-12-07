import { describe, expect, it } from 'vitest';
import { en } from '../../lib/i18n/catalog/en';
import { ru, type MessageKey } from '../../lib/i18n/catalog/ru';

/**
 * The Downloads screen in a window from 960 px up to the old 1100 px floor. Under the step the
 * header's controls take a line of their own under the title and its summary, at its end, and a part of
 * the summary (a count, the speeds) never breaks inside: "56.0" stays with "MB/s". The panel of a
 * download under way keeps its narrow form (graph under the panel) and the rows keep their title room
 * at 960. Widths are read from the styles, in rem at the default interface scale (1rem = 10px);
 * windows in px. A button's width is estimated from its longest label in ru and en at 0.6em a letter,
 * above the average of the interface font. jsdom lays nothing out: this is a tripwire, the frame is for
 * a browser.
 */

type Fs = { readFileSync(path: URL, encoding: 'utf8'): string };
const fs = (globalThis as unknown as { process: { getBuiltinModule(id: 'node:fs'): Fs } }).process.getBuiltinModule('node:fs');
const SRC = new URL('../../', import.meta.url);
const read = (path: string) => fs.readFileSync(new URL(path, SRC), 'utf8');
const style = (source: string) => (/<style>([\s\S]*?)<\/style>/.exec(source)?.[1] ?? '').replace(/\/\*[\s\S]*?\*\//g, '');

function declared(css: string, name: string): string {
  const value = new RegExp(`(?:^|[;{\\s])${name}\\s*:\\s*([^;]+);`).exec(css)?.[1];
  expect(value, name).toBeTypeOf('string');
  return (value as string).trim();
}

function body(css: string, selector: string): string {
  const rule = new RegExp(`(?:^|\\n)\\s*${selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')} \\{([^}]*)\\}`).exec(css)?.[1];
  expect(rule, selector).toBeTypeOf('string');
  return rule as string;
}

// rem of a length made of rem, px (10px to the rem), var() references and calc() with + - *.
function rem(expr: string, vars: Record<string, string>): number {
  const js = expr
    .replace(/var\((--[\w-]+)\)/g, (_, name: string) => {
      expect(vars[name], name).toBeTypeOf('string');
      return `(${rem(vars[name], vars)})`;
    })
    .replace(/calc\(/g, '(')
    .replace(/(\d*\.?\d+)rem/g, '$1')
    .replace(/(\d*\.?\d+)px/g, '($1 / 10)');
  expect(js).toMatch(/^[\d.\s()+\-*/]+$/);
  return Function(`return ${js}`)() as number;
}

/** Every `@media` and `@container` block of a stylesheet: its query and its rules. */
function blocks(css: string): { query: string; rules: string }[] {
  return [...css.matchAll(/@(?:media|container)([^{]*)\{((?:[^{}]*\{[^{}]*\})*)\s*\}/g)].map(([, query, rules]) => ({
    query: query.trim(),
    rules,
  }));
}

const sizeQueries = (css: string) => blocks(css).filter((b) => /width|height/.test(b.query)).map((b) => b.query);
const under = (css: string, query: string) => blocks(css).find((b) => b.query === query)?.rules ?? '';

function letters(key: MessageKey): number {
  return Math.max(
    ...[ru[key], en[key]].map((text) => {
      expect(text, key).toBeTypeOf('string');
      return (text as string).length;
    }),
  );
}

describe('the Downloads screen from 960 px up to the old 1100 px floor', () => {
  const tokens = read('styles/tokens.css');
  const shell = read('styles/shell.css');
  const global = read('styles/global.css');
  const appShell = read('lib/components/AppShell.svelte');
  const pageHeader = style(read('lib/components/PageHeader.svelte'));
  const button = style(read('lib/components/Button.svelte'));
  const iconButton = style(read('lib/components/IconButton.svelte'));
  const speedGraph = style(read('lib/components/SpeedGraph.svelte'));
  const panel = style(read('lib/components/DownloadItem.svelte'));
  const actions = style(read('routes/downloads/DownloadsActions.svelte'));
  const summarySource = read('routes/downloads/DownloadsSummary.svelte');
  const summary = style(summarySource);
  const queueRow = style(read('routes/downloads/QueueRow.svelte'));
  const completedRow = style(read('routes/downloads/CompletedRow.svelte'));
  const failedList = style(read('routes/downloads/FailedList.svelte'));

  const vars: Record<string, string> = {};
  for (const name of ['--space-1', '--space-2', '--space-3', '--space-4', '--space-5', '--space-6', '--page-x', '--island-gap', '--control-sm', '--control-md', '--font-sm', '--font-md'])
    vars[name] = declared(tokens, name);
  for (const name of ['--sidebar-rail-w', '--control-border-w']) vars[name] = declared(shell, name);
  const len = (expr: string) => rem(expr, vars);

  const railNow = len(/@media \(max-width: 1140px\) \{[\s\S]*?--sidebar-now:\s*([^;]+);/.exec(appShell)?.[1] ?? '');
  const scrollbar = len(declared(body(global, '::-webkit-scrollbar'), 'width'));
  // The page's inner width in a window of `px`: the window less the rail and its gap, the page's
  // scrollbar and its insets.
  const inner = (px: number) => px / 10 - railNow - scrollbar - 2 * len('var(--page-x)');
  const STEP = '(max-width: 1099px)';
  const WINDOWS = [960, 1099];

  // A small button of the kit: padding, stroke, an icon and its gap when it has one, and its label.
  const small = body(button, '.sm');
  const LETTER = 0.6;
  const smallButton = (key: MessageKey, icon = 0) =>
    2 * len(declared(small, 'padding').split(/\s+/)[1]) +
    2 * len('var(--control-border-w)') +
    (icon ? icon + len(declared(body(button, '.btn'), 'gap')) : 0) +
    letters(key) * LETTER * len(declared(small, 'font-size'));
  const smallIcon = len(declared(body(iconButton, '.sm'), 'width'));

  it('reads a sane geometry', () => {
    expect(railNow).toBeCloseTo(7.2);
    expect(scrollbar).toBe(1);
    expect(inner(960)).toBeCloseTo(81.4);
    expect(inner(1099)).toBeCloseTo(95.3);
    expect(smallIcon).toBe(3.2);
    expect(smallButton('downloads.queue.toTop', 1.4)).toBeCloseTo(2.4 + 0.2 + 2.2 + 8 * 0.78);
  });

  describe('the header', () => {
    const text = body(pageHeader, '.text');
    const textBasis = len(declared(text, 'flex').split(/\s+/)[2]);
    const columnGap = len(declared(body(pageHeader, '.page-header'), 'gap').split(/\s+/)[1]);
    const narrow = under(actions, STEP);

    it('holds one width step in the controls and in the summary, under the old floor, and none by height', () => {
      expect(sizeQueries(actions)).toEqual([STEP]);
      expect(sizeQueries(summary)).toEqual([STEP]);
    });

    it('keeps the controls beside the title from 1100 px up: their base rule sets no width', () => {
      const base = body(actions, '.controls');
      expect(base).not.toMatch(/(?:^|[\s;])(?:min-|max-)?width\s*:/);
      expect(declared(base, 'justify-content')).toBe('flex-end');
      expect(declared(base, 'flex-wrap')).toBe('wrap');
    });

    // The header's row breaks when the title's basis, the gap and the actions' hypothetical width pass
    // the line. Under the step the controls ask for the whole window (100vw), the header's actions
    // hold them to the line (max-width: 100%), so the title and the controls never share a line.
    it('asks for the whole line under the step, held to it, so the controls go under the title', () => {
      expect(declared(body(narrow, '.controls'), 'width')).toBe('100vw');
      expect(declared(body(narrow, '.controls'), 'max-width')).toBe('100%');
      expect(declared(body(pageHeader, '.actions'), 'max-width')).toBe('100%');
      expect(declared(body(pageHeader, '.page-header'), 'flex-wrap')).toBe('wrap');
      expect(declared(text, 'min-width')).toBe('0');
      for (const px of WINDOWS) {
        const asked = Math.min(px / 10, inner(px));
        expect(asked, `${px}px`).toBeCloseTo(inner(px));
        expect(textBasis + columnGap + asked, `${px}px`).toBeGreaterThan(inner(px));
      }
    });

    it('fits the controls on their own line at 960 px: the limit, the concurrency, settings and add', () => {
      const medium = (key: MessageKey, icons: number[]) =>
        2 * len(declared(body(button, '.btn'), 'padding').split(/\s+/)[1]) +
        2 * len('var(--control-border-w)') +
        icons.reduce((sum, icon) => sum + icon + len(declared(body(button, '.btn'), 'gap')), 0) +
        letters(key) * LETTER * len('var(--font-md)');
      // The labels are counted as templates, a placeholder as its own letters; the limit button gets 8
      // more for its value ("100 MB/s").
      const limit = medium('downloads.page.limitButton', [1.5, 1.4]) + 8 * LETTER * 1.4;
      const concurrency = medium('transfers.downloadsConcurrency', [1.4]);
      const add = medium('transfers.downloadsAddAction', [1.5]);
      const gap = len(declared(body(actions, '.controls'), 'gap').split(/\s+/)[1]);
      const line = limit + concurrency + len('var(--control-md)') + add + 3 * gap;
      expect(line, `${line.toFixed(1)}rem in ${inner(960).toFixed(1)}rem`).toBeLessThanOrEqual(inner(960));
    });

    it('keeps each part of the summary whole under the step, and nothing else of it', () => {
      expect(summarySource).toMatch(/<span class="part">\s*<Reading text=\{part\} \/>\s*<\/span>/);
      expect(declared(body(under(summary, STEP), '.part'), 'white-space')).toBe('nowrap');
      expect(summary.replace(/@media[\s\S]*$/, '')).not.toMatch(/white-space/);
    });
  });

  describe('the panel of a download under way (DownloadItem, mounted only by this screen)', () => {
    const base = body(panel, '.item');
    const narrow = under(panel, '(max-width: 1100px)');
    const pad = len(declared(base, 'padding'));
    const edge = len(/^(\S+) solid/.exec(declared(base, 'border'))?.[1] ?? 'none');
    const gap = len(declared(base, 'gap'));
    const box = (px: number) => inner(px) - 2 * edge - 2 * pad;

    it('keeps its one window step at the old floor itself and none by height', () => {
      expect(sizeQueries(panel)).toEqual(['(max-width: 1100px)']);
    });

    it('puts the graph under the panel in a narrow window and leaves the text column room', () => {
      const tracks = declared(body(narrow, '.item'), 'grid-template-columns').split(/\s+(?![^(]*\))/);
      expect(tracks).toHaveLength(2);
      const [cover, main] = tracks;
      expect(main).toBe('minmax(0, 1fr)');
      expect(declared(body(narrow, '.graph'), 'grid-column')).toBe('1 / -1');
      for (const px of WINDOWS) {
        const text = box(px) - len(cover) - gap;
        expect(text, `${px}px`).toBeGreaterThanOrEqual(60);
      }
      expect(box(960)).toBeCloseTo(77.2);
    });

    it('leaves the graph a plot beside its gutter at 960 px', () => {
      const gutter = len(/var\(--graph-gutter, ([^)]+)\)/.exec(declared(body(speedGraph, '.frame'), 'grid-template-columns'))?.[1] ?? '');
      expect(gutter).toBe(6.4);
      expect(box(960) - gutter).toBeGreaterThanOrEqual(60);
      expect(sizeQueries(speedGraph)).toEqual([]);
    });

    it('keeps the paused form small in a narrow window: its two-class rule outranks the step', () => {
      expect(declared(body(panel, '.item.compact'), 'grid-template-columns')).toBe('6.4rem minmax(0, 1fr)');
      expect(body(narrow, '.item')).not.toMatch(/!important/);
    });

    it('wraps the stats line and the actions instead of pushing them out', () => {
      expect(declared(body(panel, '.stats'), 'flex-wrap')).toBe('wrap');
      expect(declared(body(panel, '.rest'), 'flex-wrap')).toBe('wrap');
      expect(declared(body(panel, '.actions'), 'flex-wrap')).toBe('wrap');
      expect(declared(body(panel, '.title'), 'overflow-wrap')).toBe('anywhere');
    });
  });

  // Each row keeps its title, cover and actions on one line at 960 px: the actions at their widest
  // (both languages, every button a row can show at once) still leave the title 30rem, about 35
  // letters of a row title a line. The rules these files keep below 960 px never apply.
  describe('the rows', () => {
    const TITLE_ROOM = 30;

    it('a queued row', () => {
      const row = body(queueRow, '.row');
      const padX = len(declared(row, 'padding').split(/\s+/)[1]);
      const gap = len(declared(row, 'gap'));
      expect(declared(row, 'grid-template-columns')).toBe('auto 3.6rem minmax(0, 1fr) auto');
      const grip = len(declared(body(queueRow, '.grip,\n  .grip-space'), 'width'));
      const buttons =
        smallButton('transfers.downloadNow', 1.4) + smallButton('downloads.queue.toTop', 1.4) + 2 * smallIcon + 3 * len(declared(body(queueRow, '.actions'), 'gap'));
      const title = inner(960) - 2 * padX - grip - 3.6 - 3 * gap - buttons;
      expect(title, `${title.toFixed(1)}rem`).toBeGreaterThanOrEqual(TITLE_ROOM);
      expect(body(queueRow, '.actions')).not.toMatch(/width/);
      expect(sizeQueries(queueRow)).toEqual(['(max-width: 760px)']);
    });

    it('a completed row', () => {
      const row = body(completedRow, '.row');
      const padX = len(declared(row, 'padding').split(/\s+/)[1]);
      const gap = len(declared(row, 'gap'));
      const [cover] = declared(row, 'grid-template-columns').split(/\s+/);
      const leads: MessageKey[] = [
        'downloads.done.installDetails',
        'downloads.done.continue',
        'downloads.done.retry',
        'downloads.done.installAgain',
        'downloads.done.install',
        'downloads.done.play',
        'downloads.done.running',
      ];
      const lead = Math.max(...leads.map((key) => smallButton(key)));
      const title = inner(960) - 2 * padX - len(cover) - 2 * gap - lead - smallIcon - len(declared(body(completedRow, '.actions'), 'gap'));
      expect(title, `${title.toFixed(1)}rem`).toBeGreaterThanOrEqual(TITLE_ROOM);
      expect(body(completedRow, '.actions')).not.toMatch(/width/);
      expect(sizeQueries(completedRow)).toEqual(['(max-width: 560px)']);
    });

    it('a failed row', () => {
      const row = body(failedList, '.row');
      const padX = len(declared(row, 'padding').split(/\s+/)[1]);
      const edge = len(/^(\S+) solid/.exec(declared(row, 'border'))?.[1] ?? 'none');
      const gap = len(declared(row, 'gap'));
      const thumb = len(declared(body(failedList, '.thumb'), 'width'));
      const buttons =
        smallButton('common.retry', 1.4) + smallButton('downloads.queue.details') + smallIcon + 2 * len(declared(body(failedList, '.row-actions'), 'gap'));
      const title = inner(960) - 2 * edge - 2 * padX - thumb - 2 * gap - buttons;
      expect(title, `${title.toFixed(1)}rem`).toBeGreaterThanOrEqual(TITLE_ROOM);
      expect(body(failedList, '.row-actions')).not.toMatch(/width/);
      expect(sizeQueries(failedList)).toEqual([]);
    });
  });
});
