import { describe, expect, it } from 'vitest';
import { en } from '../../lib/i18n/catalog/en';
import { ru, type MessageKey } from '../../lib/i18n/catalog/ru';
import { blocks, body, declared, LEAST_WINDOWS, pageAt, pageStepApplies, read, rem, style, under, widestWindow } from '../../lib/testing/shellGeometry';

/**
 * The Downloads screen on a page narrower than the old 1100 px floor gave: the least window at every
 * interface scale, up to 1099 px at the default scale with the rail and up to 1267 px with the full
 * sidebar. Under the step the header's controls take a line of their own under the title and its
 * summary, at its end, and a part of the summary (a count, the speeds) never breaks inside: "56.0" stays
 * with "MB/s". The panel of a download under way keeps its narrow form (graph under the panel) and the
 * rows keep their title room. The steps are container queries on the page column (AppShell.svelte), in
 * rem: widths are read from the styles in rem and the page's width comes from shellGeometry.ts.
 * A button's width is an estimate, not a measurement: its longest label in ru and en at 0.6em a letter,
 * above the average of the interface font. jsdom lays nothing out: this is a tripwire, the frame is for
 * a browser.
 */

const sizeQueries = (css: string) => blocks(css).filter((b) => /width|height/.test(b.query)).map((b) => b.query);

function letters(key: MessageKey): number {
  return Math.max(
    ...[ru[key], en[key]].map((text) => {
      expect(text, key).toBeTypeOf('string');
      return (text as string).length;
    }),
  );
}

describe('the Downloads screen on a page narrower than the old 1100 px floor gave', () => {
  const tokens = read('styles/tokens.css');
  const shell = read('styles/shell.css');
  const global = read('styles/global.css');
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

  const scrollbar = len(declared(body(global, '::-webkit-scrollbar'), 'width'));
  // The page's inner width in a window `px` wide at `scale`: the page column less the page's scrollbar
  // and its insets, in rem.
  const inner = (px: number, scale = 1) => pageAt(px, scale) - scrollbar - 2 * len('var(--page-x)');
  const STEP = 'page (width < 102.8rem)';
  const PANEL_STEP = 'page (width <= 102.8rem)';
  // The windows the step covers: the least at every scale, the old floor’s edge with the rail, the
  // full sidebar from the rail’s edge up to its page at the old floor’s width.
  const WINDOWS: { px: number; scale: number }[] = [...LEAST_WINDOWS, { px: 1099, scale: 1 }, { px: 1141, scale: 1 }, { px: 1267, scale: 1 }];
  const at = (w: { px: number; scale: number }) => `${w.px}px at ${w.scale}`;
  // Every rem check below holds on the narrowest page the step covers.
  const narrowest = Math.min(...WINDOWS.map((w) => inner(w.px, w.scale)));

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
    expect(scrollbar).toBe(1);
    expect(inner(960)).toBeCloseTo(81.4);
    expect(inner(1099)).toBeCloseTo(95.3);
    expect(inner(1141)).toBeCloseTo(82.7);
    expect(narrowest).toBeCloseTo(81.4);
    expect(smallIcon).toBe(3.2);
    expect(smallButton('downloads.queue.toTop', 1.4)).toBeCloseTo(2.4 + 0.2 + 2.2 + 8 * 0.78);
  });

  it('switches where the window step did at the default scale with the rail (1099 / 1100 px), and over the full sidebar’s band up to 1267 px', () => {
    expect(widestWindow(STEP, 1, true)).toBe(1099);
    expect(widestWindow(STEP, 1, false)).toBe(1267);
    for (const w of WINDOWS) expect(pageStepApplies(STEP, pageAt(w.px, w.scale)), at(w)).toBe(true);
    for (const px of [1100, 1140, 1268, 1440]) expect(pageStepApplies(STEP, pageAt(px)), `${px}px`).toBe(false);
    // At the other scales it follows them: 1099 px × the scale with the rail.
    expect([0.9, 1.1, 1.25].map((scale) => widestWindow(STEP, scale, true))).toEqual([989, 1209, 1374]);
  });

  describe('the header', () => {
    const text = body(pageHeader, '.text');
    const textBasis = len(declared(text, 'flex').split(/\s+/)[2]);
    const columnGap = len(declared(body(pageHeader, '.page-header'), 'gap').split(/\s+/)[1]);
    const narrow = under(actions, STEP);

    it('holds one width step in the controls and in the summary, on the page column, and none by height', () => {
      expect(sizeQueries(actions)).toEqual([STEP]);
      expect(sizeQueries(summary)).toEqual([STEP]);
    });

    it('keeps the controls beside the title on a wider page: their base rule sets no width', () => {
      const base = body(actions, '.controls');
      expect(base).not.toMatch(/(?:^|[\s;])(?:min-|max-)?width\s*:/);
      expect(declared(base, 'justify-content')).toBe('flex-end');
      expect(declared(base, 'flex-wrap')).toBe('wrap');
    });

    // The header's row breaks when the title's basis, the gap and the actions' hypothetical width pass
    // the line. Under the step the controls ask for the whole page column (100cqi: the column is the
    // nearest inline-size container, nothing between it and the header is one), the header's actions
    // hold them to the line (max-width: 100%), so the title and the controls never share a line.
    it('asks for the whole page column under the step, held to the line, so the controls go under the title', () => {
      expect(declared(body(narrow, '.controls'), 'width')).toBe('100cqi');
      expect(declared(body(narrow, '.controls'), 'max-width')).toBe('100%');
      expect(declared(body(pageHeader, '.actions'), 'max-width')).toBe('100%');
      expect(declared(body(pageHeader, '.page-header'), 'flex-wrap')).toBe('wrap');
      expect(declared(text, 'min-width')).toBe('0');
      // Page.svelte's bleed is a container, but the header is not inside it: its .content counts.
      expect(body(style(read('lib/components/Page.svelte')), '.content')).not.toMatch(/container/);
      expect(body(style(read('lib/components/AppShell.svelte')), '.content')).not.toMatch(/container/);
      for (const path of ['lib/components/PageHeader.svelte', 'routes/downloads/Downloads.svelte']) expect(style(read(path)), path).not.toMatch(/container/);
      for (const w of WINDOWS) {
        const asked = pageAt(w.px, w.scale);
        expect(asked, at(w)).toBeGreaterThan(inner(w.px, w.scale));
        expect(textBasis + columnGap + Math.min(asked, inner(w.px, w.scale)), at(w)).toBeGreaterThan(inner(w.px, w.scale));
      }
    });

    it('fits the controls on their own line on the narrowest page, by an estimate: the limit, the concurrency, settings and add', () => {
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
      expect(line, `${line.toFixed(1)}rem in ${narrowest.toFixed(1)}rem`).toBeLessThanOrEqual(narrowest);
    });

    it('keeps each part of the summary whole under the step, and nothing else of it', () => {
      expect(summarySource).toMatch(/<span class="part">\s*<Reading text=\{part\} \/>\s*<\/span>/);
      // The step holds one rule, `.part { white-space: nowrap }`, and nothing outside it sets white-space.
      const rules = [...under(summary, STEP).matchAll(/([^{}]+)\{([^}]*)\}/g)].map((m) => ({ selector: m[1].trim(), decls: m[2].trim() }));
      expect(rules).toEqual([{ selector: '.part', decls: 'white-space: nowrap;' }]);
      expect(summary.replace(/@container[\s\S]*$/, '')).not.toMatch(/white-space/);
      expect(summary.slice(summary.indexOf('@container'))).toMatch(/^@container [^{]+\{[^{}]*\{[^}]*\}\s*\}\s*$/);
    });
  });

  describe('the panel of a download under way (DownloadItem, mounted only by this screen)', () => {
    const base = body(panel, '.item');
    const narrow = under(panel, PANEL_STEP);
    const pad = len(declared(base, 'padding'));
    const edge = len(/^(\S+) solid/.exec(declared(base, 'border'))?.[1] ?? 'none');
    const gap = len(declared(base, 'gap'));
    const box = (w: { px: number; scale: number }) => inner(w.px, w.scale) - 2 * edge - 2 * pad;
    const narrowBox = narrowest - 2 * edge - 2 * pad;

    it('keeps its one step at the old floor itself (1100 px at the default scale with the rail, 1268 px with the full sidebar) and none by height', () => {
      expect(sizeQueries(panel)).toEqual([PANEL_STEP]);
      expect(widestWindow(PANEL_STEP, 1, true)).toBe(1100);
      expect(widestWindow(PANEL_STEP, 1, false)).toBe(1268);
      expect(pageStepApplies(PANEL_STEP, pageAt(1101))).toBe(false);
    });

    it('puts the graph under the panel on a narrow page and leaves the text column room', () => {
      const tracks = declared(body(narrow, '.item'), 'grid-template-columns').split(/\s+(?![^(]*\))/);
      expect(tracks).toHaveLength(2);
      const [cover, main] = tracks;
      expect(main).toBe('minmax(0, 1fr)');
      expect(declared(body(narrow, '.graph'), 'grid-column')).toBe('1 / -1');
      for (const w of [...WINDOWS, { px: 1100, scale: 1 }, { px: 1268, scale: 1 }]) {
        expect(pageStepApplies(PANEL_STEP, pageAt(w.px, w.scale)), at(w)).toBe(true);
        const text = box(w) - len(cover) - gap;
        expect(text, at(w)).toBeGreaterThanOrEqual(60);
      }
      expect(narrowBox).toBeCloseTo(77.2);
    });

    it('leaves the graph a plot beside its gutter on the narrowest page', () => {
      const gutter = len(/var\(--graph-gutter, ([^)]+)\)/.exec(declared(body(speedGraph, '.frame'), 'grid-template-columns'))?.[1] ?? '');
      expect(gutter).toBe(6.4);
      expect(narrowBox - gutter).toBeGreaterThanOrEqual(60);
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

  // Each row keeps its title, cover and actions on one line on the narrowest page: the actions at their widest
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
      const title = narrowest - 2 * padX - grip - 3.6 - 3 * gap - buttons;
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
      const title = narrowest - 2 * padX - len(cover) - 2 * gap - lead - smallIcon - len(declared(body(completedRow, '.actions'), 'gap'));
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
      const title = narrowest - 2 * edge - 2 * padX - thumb - 2 * gap - buttons;
      expect(title, `${title.toFixed(1)}rem`).toBeGreaterThanOrEqual(TITLE_ROOM);
      expect(body(failedList, '.row-actions')).not.toMatch(/width/);
      expect(sizeQueries(failedList)).toEqual([]);
    });
  });
});
