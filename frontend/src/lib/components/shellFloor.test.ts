import { describe, expect, it } from 'vitest';
import { SEPARATOR, SIDEBAR_DEFAULT_ORDER } from '../theme/layout';
import { topLevel } from '../testing/css';
import { blocks, fs, isRail, RAIL, read, SCALES, shellVars, SIDEBAR_NOW, SRC, style, under, WINDOW_FLOOR, windowFloorAt } from '../testing/shellGeometry';

/**
 * The smallest window the launcher allows is 960 × 600 CSS px at the default interface scale (main.go)
 * and the same 96 × 60rem at every other (the settings store moves the window's minimum). The shell,
 * its dialogs and its floating parts hold there by their styles alone, and jsdom applies no media or
 * container query, so these read the styles and do the arithmetic in rem. Windows are given in px at
 * the default scale (1rem = 10px). What it looks like is for a real browser.
 */

const FLOOR = WINDOW_FLOOR;

function declared(css: string, name: string): string {
  const value = new RegExp(`(?:^|[;{\\s])${name}\\s*:\\s*([^;]+);`).exec(css)?.[1];
  expect(value, name).toBeTypeOf('string');
  return (value as string).trim();
}

function body(source: string, selector: string): string {
  const rule = new RegExp(`\\n\\s*${selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')} \\{([^}]*)\\}`).exec(source)?.[1];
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

const tokens = read('styles/tokens.css');
const shell = read('styles/shell.css');
const appShell = read('lib/components/AppShell.svelte');
const sidebar = read('lib/components/Sidebar.svelte');
const status = read('lib/components/SidebarStatus.svelte');
const logoMark = read('lib/components/LogoMark.svelte');
const betaBadge = read('lib/components/BetaBadge.svelte');
const chip = read('lib/components/Chip.svelte');

const vars: Record<string, string> = {};
for (const name of ['--space-1', '--space-2', '--space-3', '--space-6', '--space-8', '--island-gap']) vars[name] = declared(tokens, name);
for (const name of ['--titlebar-h', '--activity-zone-h']) vars[name] = declared(shell, name);
const len = (expr: string) => rem(expr, vars);
// The four sides of a `padding` shorthand, in rem.
const sides = (value: string) => {
  const [top, right = top, bottom = top] = value.split(/\s+/).map(len);
  return { top, right, bottom };
};

describe('the shell at the smallest window', () => {
  it('lets the shell be as narrow as the window: its own floor is in rem, 960 px at the default scale', () => {
    const floor = declared(body(appShell, '.shell'), 'min-width');
    expect(floor).toMatch(/^[\d.]+rem$/);
    expect(len(floor) * 10).toBe(FLOOR.width);
  });

  it('is never wider than the window: at every scale the window’s least size is the floor in px', () => {
    const floor = len(declared(body(appShell, '.shell'), 'min-width'));
    for (const scale of SCALES) {
      const least = windowFloorAt(scale);
      expect(least.width, `scale ${scale}`).toBeGreaterThanOrEqual(floor * 10 * scale);
      expect(least.width, `scale ${scale}`).toBeLessThan(floor * 10 * scale + 1);
      expect(least.height / (10 * scale), `scale ${scale}`).toBeGreaterThanOrEqual(FLOOR.height / 10);
    }
  });
});

// The window's own steps (the rail, a short window) are container queries on the app root, which is
// as large as the window: their rem follows the interface scale, where a media query's would not.
describe('the window steps follow the interface scale', () => {
  const global = read('styles/global.css');
  const app = body(global.replace(/\/\*[\s\S]*?\*\//g, ''), '#app');

  it('the app root is a size container named window, as large as the window', () => {
    expect(declared(app, 'container')).toBe('window / size');
    expect(declared(app, 'height')).toBe('100%');
  });

  it.each([
    ['Sidebar', sidebar],
    ['SidebarStatus', status],
    ['ActivityWidget', read('lib/components/ActivityWidget.svelte')],
  ])('%s follows the sidebar width in rem, with no media query by size', (_, source) => {
    const css = style(source);
    expect(blocks(css).filter((b) => b.at === 'media' && /width|height/.test(b.query))).toEqual([]);
    expect(blocks(css).map(b => b.query)).toContain('sidebar (width < 10rem)');
    if (source === sidebar) {
      expect(declared(body(css, '.sidebar'), 'container')).toBe('sidebar / inline-size');
      expect(blocks(css).map(b => b.query)).toContain(`window (width <= ${RAIL.rem}rem)`);
    }
  });

  it('switches at 1140 / 1141 px at the default scale, as the window query did, and at 1140 px × the scale at the others', () => {
    expect(RAIL).toEqual({ rem: 114, inclusive: true });
    expect([isRail(1140), isRail(1141)]).toEqual([true, false]);
    for (const scale of SCALES) {
      const edge = Math.floor(1140 * scale);
      expect([isRail(edge, scale), isRail(edge + 1, scale)], `scale ${scale}`).toEqual([true, false]);
      // The least window is always a rail.
      expect(isRail(windowFloorAt(scale).width, scale), `scale ${scale}`).toBe(true);
    }
  });

  it('gives the shell’s floating parts the island’s width by the same step; the root keeps the window’s px step for Big Picture’s update card', () => {
    const css = style(appShell);
    const root = declared(body(css, ':global(:root)'), '--sidebar-now');
    const rootRail = declared(body(blocks(css).find((b) => b.query === '(max-width: 1140px)')?.rules ?? '', ':global(:root)'), '--sidebar-now');
    const geo = (expr: string) => rem(expr, { ...vars, ...shellVars() });
    expect([geo(root), geo(rootRail)]).toEqual([SIDEBAR_NOW.full, SIDEBAR_NOW.rail]);
    expect(SIDEBAR_NOW).toEqual({ full: 24, rail: 7.2 });
  });

  it('names the page column a container, so a page’s own steps follow its width in rem', () => {
    expect(declared(body(style(appShell), '.main'), 'container')).toBe('page / inline-size');
  });
});

describe('the sidebar in a short window', () => {
  const RAIL_QUERY = 'sidebar (width < 10rem)';
  const rail = under(style(sidebar), RAIL_QUERY);
  const railStatus = under(style(status), RAIL_QUERY);
  const shortBlock = blocks(style(sidebar)).find((b) => b.query.startsWith('window (height'));
  const shortEdge = /^window \(height < ([\d.]+)rem\)$/.exec(shortBlock?.query ?? '');
  // The tallest window the step applies to, in rem: under its edge.
  const SHORT_EDGE = Number(shortEdge?.[1]);

  const island = body(sidebar, '.sidebar');
  const pad = sides(declared(island, 'padding'));
  const edge = len(/^(\S+) solid/.exec(declared(island, 'border'))?.[1] ?? 'none');
  // What the island holds inside its padding in a window of the given height.
  const inside = (height: number) => height / 10 - len('var(--titlebar-h)') - 2 * len('var(--island-gap)') - pad.top - pad.bottom - 2 * edge;

  const item = len(declared(body(sidebar, '.nav-item'), 'height'));
  const itemGap = len(declared(body(sidebar, '.group'), 'gap'));
  const navGap = len(declared(body(sidebar, 'nav'), 'gap'));
  const separator = len(/^(\S+) solid/.exec(declared(body(sidebar, '.separator'), 'border-top'))?.[1] ?? 'none');
  const bottom = body(sidebar, '.bottom');
  const bottomGap = len(declared(bottom, 'gap'));
  const bottomMargin = len(declared(bottom, 'margin-top'));
  const zone = len(declared(body(sidebar, '.activity-zone'), 'height'));

  // The default list without the LAN item (it shows only while LAN sharing is on): two groups.
  const groups = SIDEBAR_DEFAULT_ORDER.filter((id) => id !== 'lan')
    .join(' ')
    .split(SEPARATOR)
    .map((group) => group.trim().split(/\s+/).length);
  const nav = groups.reduce((sum, n) => sum + n * item + (n - 1) * itemGap, 0) + (groups.length - 1) * (2 * navGap + separator);
  // Support and Settings; the showcase joins them in a development build.
  const foot = (items: number) => bottomMargin + items * item + (items - 1) * bottomGap;

  const mark = len(declared(body(logoMark, '.mark'), 'height'));
  // The beta badge is the kit's compact chip: as tall as the compact height, a fixed token.
  const badge = rem(declared(body(chip, '.chip.compact'), 'height'), { ...vars, '--chip-compact-h': declared(shell, '--chip-compact-h') });
  const railLogo = body(rail, '.logo');
  // The rail's brand at its tallest (the beta badge under the mark) and at its least.
  const railBrand = (beta: boolean) =>
    sides(declared(railLogo, 'padding')).top + mark + (beta ? len(declared(railLogo, 'gap')) + badge : 0) + len(declared(railLogo, 'margin-bottom'));
  const statusRow = body(status, '.status');
  const statusTop = len(declared(statusRow, 'margin-top'));
  // The rail stacks the cloud and the update line; at its tallest both are buttons.
  const railStatusMax = statusTop + 2 * len(declared(body(status, 'button.item'), 'min-height')) + len(declared(body(railStatus, '.status'), 'gap'));

  // The least window is 60rem tall at every scale (the window's minimum follows the scale), and the
  // step is in rem against the window: the arithmetic below holds at 0.9, 1, 1.1 and 1.25 alike.
  const leastHeights = SCALES.map((scale) => windowFloorAt(scale).height / scale);
  const short = () => under(style(sidebar), shortBlock?.query ?? 'none');
  const list = () => body(short(), 'nav');
  // A window the step applies to, at its tallest (749 px at the default scale).
  const edgeHeight = SHORT_EDGE * 10 - 1;

  it('measures the beta badge the rail draws: the compact chip, as tall as the badge was (1.8rem)', () => {
    expect(betaBadge).toMatch(/<Chip\b[^>]*\ssize="compact"/);
    expect(badge).toBe(1.8);
  });

  it('steps by the window’s height in rem, under the old floor (750 px at the default scale): at 750 px and more nothing changes', () => {
    expect(shortEdge, shortBlock?.query).not.toBeNull();
    expect(SHORT_EDGE).toBe(75);
    for (const height of leastHeights) expect(height / 10, `${height}`).toBeLessThan(SHORT_EDGE);
  });

  it(`cannot show every destination at ${FLOOR.height} px without smaller hit areas, so the list scrolls there, under the step`, () => {
    expect(groups).toEqual([6, 4]);
    const hitAreas = (groups[0] + groups[1] + 2) * item + zone;
    // Even with no gap, no brand and no status line, the items and the activity zone do not fit.
    for (const height of leastHeights) expect(hitAreas).toBeGreaterThan(inside(height));
    expect(declared(body(sidebar, 'nav'), 'overflow-y')).toBe('scroll');
    expect(declared(body(sidebar, 'nav'), 'min-height')).toBe('0');
    expect(list()).toContain('mask-image');
  });

  it(`keeps the brand, the foot, the activity zone and the status line whole at ${FLOOR.height} px, with room for the list, which alone gives way`, () => {
    const fixed = railBrand(true) + foot(3) + zone + railStatusMax;
    for (const height of leastHeights) expect(inside(height) - fixed).toBeGreaterThanOrEqual(3 * item);
    expect(declared(body(sidebar, 'nav'), 'flex')).toBe('1 1 0');
    expect(declared(body(sidebar, '.activity-zone'), 'flex')).toBe('none');
    expect(short()).not.toMatch(/\.logo|\.bottom|\.activity-zone|\.status/);
  });

  it('at the step’s own edge the default list still runs past the island, at its least: the step is needed up to there', () => {
    const least = railBrand(false) + nav + foot(2) + zone + statusTop;
    expect(least).toBeGreaterThan(inside(edgeHeight));
  });

  describe('below the step, the list says that it goes on', () => {
    const fade = () => declared(list(), '--nav-fade');
    // A gradient's stops as [colour, position], the positions without spaces.
    const stops = (mask: string) =>
      topLevel(/^linear-gradient\(([\s\S]*)\)$/.exec(mask.replaceAll(/\s+/g, ' '))?.[1] ?? '')
        .slice(1)
        .map((stop) => {
          const colour = /^(var\([^)]*\)|\S+) (.+)$/.exec(stop);
          expect(colour, stop).not.toBeNull();
          return [colour?.[1], colour?.[2].replaceAll(' ', '')] as [string, string];
        });

    it('fades both ends of its view over a token length, the bottom as the mirror of the top', () => {
      expect(fade()).toMatch(/^var\(--space-\d+\)$/);
      for (const prop of ['mask-image', '-webkit-mask-image']) {
        const mask = declared(list(), prop);
        expect(mask, prop).toMatch(/^linear-gradient\(180deg, /);
        const all = stops(mask);
        const half = all.length / 2;
        expect(Number.isInteger(half), prop).toBe(true);
        const top = all.slice(0, half);
        const bottom = all.slice(half).reverse();
        // Clear at the very edge, solid from the fade's length on.
        expect(top[0], prop).toEqual(['transparent', '0']);
        expect(top.at(-1), prop).toEqual(['var(--mask-solid)', 'var(--nav-fade)']);
        expect(top.length, prop).toBeGreaterThanOrEqual(3);
        expect(bottom.map(([c]) => c), prop).toEqual(top.map(([c]) => c));
        expect(bottom.map(([, at]) => at), prop).toEqual(top.map(([, at]) => (at === '0' ? '100%' : `calc(100%-${at.replace(/^calc\((.*)\)$/, '$1')})`)));
      }
    });

    it('the top fade lies over the brand’s empty margin, rail or full width: at rest nothing moves or dims', () => {
      expect(declared(list(), 'margin-top')).toBe('calc(-1 * var(--nav-fade))');
      expect(declared(list(), 'padding-top')).toBe('var(--nav-fade)');
      expect(len(fade())).toBeLessThanOrEqual(len(declared(railLogo, 'margin-bottom')));
      expect(len(fade())).toBeLessThanOrEqual(len(declared(body(sidebar, '.logo'), 'margin-bottom')));
    });

    it('the last item scrolls clear of the bottom fade, and a focused one is kept clear of both', () => {
      expect(declared(list(), 'padding-bottom')).toBe('var(--nav-fade)');
      expect(declared(list(), 'scroll-padding-block')).toBe('var(--nav-fade)');
    });

    it('changes only the list: the hit areas keep their size', () => {
      const inner = short();
      expect([...inner.matchAll(/(?:^|\n)\s*([^\n{]+) \{/g)].map((m) => m[1])).toEqual(['nav']);
      expect(inner).not.toMatch(/height\s*:/);
    });
  });
});

describe('a dialog in a short window', () => {
  // A dialog sits outside the app root, at the end of <body>: its short-window step is a container
  // query on its overlay, as tall as the window less the title bar while no toast asks for room, in rem.
  const SHORT_QUERY = /^dialog \(height < ([\d.]+)rem\)$/;
  const modal = read('lib/components/Modal.svelte');
  const iconButton = read('lib/components/IconButton.svelte');
  const button = read('lib/components/Button.svelte');
  const overlay = body(modal, '.overlay');
  const panel = body(modal, '.modal');
  const head = body(modal, '.head');
  const foot = body(modal, '.foot');
  const bodyRule = body(modal, '.body');

  const local: Record<string, string> = { ...vars };
  for (const name of ['--control-sm', '--control-md', '--font-lg', '--font-xs', '--space-4']) local[name] = declared(tokens, name);
  for (const name of ['--dialog-edge']) local[name] = declared(overlay, name);
  const size = (expr: string) => rem(expr, local);
  const line = (value: string) => len(/^(\S+) solid/.exec(value)?.[1] ?? 'none');
  // The panel's height limit in a window `height` px tall, nothing asked by the toast stack
  // (--dialog-clear is then --dialog-edge).
  const limit = (height: number) => {
    const expr = declared(panel, 'max-height').replace('100vh', `${height / 10}rem`).replace('var(--dialog-clear)', 'var(--dialog-edge)');
    return size(expr);
  };
  // What the panel's frame takes: its border, the head with the close button, the footer with a row of buttons.
  const pad = (rule: string) => sides(declared(rule, 'padding'));
  const headH = pad(head).top + Math.max(size(declared(body(iconButton, '.sm'), 'height')), size('var(--font-lg)') * 1.5) + pad(head).bottom + line(declared(head, 'border-bottom'));
  const footH = pad(foot).top + size(declared(body(button, '.btn'), 'height')) + pad(foot).bottom + line(declared(foot, 'border-top'));
  const frame = 2 * line(declared(panel, 'border')) + headH + footH;
  // The body's view: what one screen of it shows while it scrolls; its padding scrolls with it.
  const view = (height: number) => limit(height) - frame;
  const inside = (height: number) => view(height) - pad(bodyRule).top - pad(bodyRule).bottom;

  it(`keeps its head and footer on screen at ${FLOOR.height} px: the body alone scrolls, with a view of ${(view(FLOOR.height) * 10).toFixed(0)} px`, () => {
    expect(limit(FLOOR.height) * 10).toBe(480);
    expect(declared(panel, 'display')).toBe('flex');
    expect(declared(panel, 'flex-direction')).toBe('column');
    expect(declared(bodyRule, 'overflow-y')).toBe('auto');
    for (const rule of [head, foot]) expect(rule).not.toMatch(/(?:^|[;\s])(?:overflow[-\w]*|height|max-height|flex|flex-shrink)\s*:/);
    expect(view(FLOOR.height)).toBeCloseTo(34.6, 5);
  });

  it('shows the scroll it has: nothing hides the body’s scrollbar, which global.css draws in every window', () => {
    expect(modal).not.toMatch(/scrollbar-width|::-webkit-scrollbar/);
    expect(read('styles/global.css')).toMatch(/\n::-webkit-scrollbar \{\s*width: 1rem;/);
  });

  // A list or a block with its own scroll inside a dialog: the body brings it whole into its view.
  const DIALOGS = [
    ...fs.readdirSync(new URL('lib/components/', SRC)).filter((name) => name.endsWith('Modal.svelte')).map((name) => `lib/components/${name}`),
    ...fs
      .readdirSync(new URL('routes/', SRC))
      .flatMap((dir) => (dir.includes('.') ? [] : fs.readdirSync(new URL(`routes/${dir}/`, SRC)).filter((name) => name.endsWith('Modal.svelte')).map((name) => `routes/${dir}/${name}`))),
  ];
  const scrollers = DIALOGS.flatMap((path) =>
    [...read(path).matchAll(/([^{}]*)\{([^{}]*)\}/g)]
      .filter((m) => /overflow(?:-y)?\s*:\s*auto/.test(m[2]) && /max-height\s*:/.test(m[2]))
      .map((m) => ({ at: `${path.split('/').pop()} ${m[1].trim()}`, height: size(declared(m[2], 'max-height')) })),
  );

  it(`fits every scroller of its own into the body’s view at ${FLOOR.height} px`, () => {
    expect(scrollers.map((s) => s.at).sort()).toEqual([
      'AddDownloadModal.svelte .file-list',
      'CollectionModal.svelte .chips',
      'DownloadDetailsModal.svelte .file-list',
      'MetadataMatchModal.svelte .candidates',
      'ReleaseMatchModal.svelte .candidates',
      'SentDataModal.svelte .payload',
    ]);
    expect(scrollers.filter((s) => s.height > view(FLOOR.height)).map((s) => `${s.at} ${s.height}rem`)).toEqual([]);
  });

  describe('the avatar crop', () => {
    const crop = read('lib/components/AvatarCropModal.svelte');
    const stage = body(crop, '.stage');
    const zoom = body(crop, '.zoom');
    const gap = size(declared(body(crop, '.crop'), 'gap'));
    // The square is as wide as the body's content: the dialog's width (border-box) less the panel's
    // border and the body's sides.
    const width = len(/<Modal [^>]*width="([\d.]+rem)"/.exec(crop)?.[1] ?? 'none') - 2 * line(declared(panel, 'border')) - 2 * pad(bodyRule).right;
    // Under the square: the zoom row (an icon button and the slider's bar, the taller), and the hint,
    // which takes two lines of --font-xs in both languages.
    const slider = size(declared(body(read('lib/components/Slider.svelte'), '.bar'), 'min-height'));
    const zoomH = pad(zoom).top + Math.max(size(declared(body(iconButton, '.sm'), 'height')), slider) + pad(zoom).bottom + 2 * line(declared(zoom, 'border'));
    const hint = 2 * size('var(--font-xs)') * 1.5;
    const under = gap + zoomH + gap + hint;
    const step = blocks(style(crop)).find((b) => SHORT_QUERY.test(b.query));
    const short = () => step?.rules ?? '';
    // The tallest window the step applies to with no toast asking for room, in px at the default scale:
    // the overlay's edge plus the title bar above it, less a pixel.
    const edgeWindow = () => (Number(SHORT_QUERY.exec(step?.query ?? '')?.[1]) + len('var(--titlebar-h)')) * 10 - 1;
    // The square is sized from the box its step asks: the overlay's content box, the window less the title
    // bar while no toast asks for room (padding-bottom is then 0), less the room a toast takes when one does.
    const side = (height: number, toastRoom = 0) => {
      const value = declared(body(short(), '.stage'), 'width');
      const capped = /^min\(100%, (calc\(.+\))\)$/.exec(value)?.[1];
      expect(capped, value).toBeTypeOf('string');
      expect(capped, 'sized from the dialog container, not the viewport').not.toContain('vh');
      const edge = size('var(--dialog-edge)');
      const box = height / 10 - len('var(--titlebar-h)') - Math.max(0, toastRoom - edge);
      return Math.min(width, size((capped as string).replace('100cqh', `${box}rem`)));
    };

    it(`is a square wider than the body can show at ${FLOOR.height} px`, () => {
      expect(declared(stage, 'aspect-ratio')).toBe('1');
      expect(declared(stage, 'width')).toBe('100%');
      expect(width).toBeCloseTo(37, 5);
      expect(width).toBeGreaterThan(view(FLOOR.height));
    });

    it(`under 750 px of height shrinks so that the square, the zoom row and the hint show whole, at ${FLOOR.height} px and at the step’s edge`, () => {
      for (const height of [FLOOR.height, edgeWindow()]) expect(side(height) + under, `${height} px`).toBeLessThanOrEqual(inside(height) + 1e-9);
      expect(side(FLOOR.height) * 10).toBeGreaterThanOrEqual(190);
    });

    it('with no toast is the size it had when it was sized from the viewport: 192 px at 600 px, 341 px at 749 px', () => {
      expect(side(FLOOR.height) * 10).toBeCloseTo(192, 5);
      expect(side(edgeWindow()) * 10).toBeCloseTo(341, 5);
    });

    it('shrinks with the dialog while a toast asks for room, so the square, the zoom row and the hint still show whole', () => {
      const room = 12;
      expect(side(FLOOR.height, room)).toBeCloseTo(side(FLOOR.height) - (room - size('var(--dialog-edge)')), 5);
      expect(side(FLOOR.height, room) + under).toBeLessThanOrEqual(inside(FLOOR.height) - (room - size('var(--dialog-edge)')) + 1e-9);
    });

    it('the step sits under the old floor (750 px at the default scale, 75rem at any), on the overlay’s height, and changes only the square’s width', () => {
      expect(step, 'the crop’s step').toBeDefined();
      expect(edgeWindow()).toBe(749);
      expect(declared(overlay, 'container')).toBe('dialog / size');
      expect(declared(overlay, 'padding-top')).toBe('var(--titlebar-h)');
      expect(declared(overlay, 'padding-bottom')).toBe('calc(var(--dialog-clear) - var(--dialog-edge))');
      const inner = short();
      expect([...inner.matchAll(/(?:^|\n)\s*([^\n{]+) \{/g)].map((m) => m[1])).toEqual(['.stage']);
      expect(body(short(), '.stage').trim()).toMatch(/^width: [^;]+;$/);
    });
  });
});

describe('a menu, a list or a panel the window cuts short', () => {
  // anchorTo gives a floating part that does not fit a max-height (utils/position.ts): the part scrolls.
  it.each([
    ['lib/components/MenuList.svelte', '.menu'],
    ['lib/components/Popover.svelte', '.popover'],
    ['lib/components/Select.svelte', '.listbox'],
  ])('%s %s scrolls inside the room it is given', (path, selector) => {
    expect(declared(body(read(path), selector), 'overflow-y')).toBe('auto');
  });
});
