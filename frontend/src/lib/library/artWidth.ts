import { createSubscriber } from 'svelte/reactivity';

/**
 * The widths Go keeps a stored picture at besides the original (internal/metadata/variants.go
 * `variantWidths`; artWidth.test.ts keeps the two lists equal).
 */
export const ART_WIDTHS = [128, 256, 384, 640, 960] as const;

const STORED = '/media/';

/**
 * The widest a cover card of a grid (library, catalog, installed) draws, in CSS px at interface scale
 * 100 %: columns are `minmax(--card-min, 1fr)`, so a card stays under two of its narrowest (the widest
 * step 18rem times the large cover scale 1.163) and a column gap (--space-5).
 */
export const GRID_CARD_MAX = 440;

/**
 * The URL to draw a picture `width` CSS px wide (at interface scale 100 %) with, at `density` device
 * pixels per such px: a stored picture (`/media/…`) is asked at the narrowest kept width that covers
 * it, and Go answers with the original when that is no wider. Without a width, drawn wider than the
 * widest kept width, or for a remote, data or already sized URL, the URL stays as it is.
 */
export function artAt(url: string, width: number | undefined, density: number): string {
  // Callers pass what the art stores hold, which is undefined before an answer.
  if (typeof url !== 'string' || !url.startsWith(STORED) || /[?#]/.test(url)) return url;
  if (width === undefined || !Number.isFinite(width) || width <= 0) return url;
  const needed = width * (Number.isFinite(density) && density > 0 ? density : 1);
  const kept = ART_WIDTHS.find((w) => w >= needed);
  return kept === undefined ? url : `${url}?w=${kept}`;
}

const interfaceScale = () => document.documentElement.style.getPropertyValue('--ui-scale');

// One observer for all mounted cards. A resolution query only reports when it stops matching,
// so arm the next query at the new pixel ratio on each switch between displays.
const watchDensity = createSubscriber((update) => {
  if (typeof window === 'undefined' || typeof document === 'undefined') return;
  let query: MediaQueryList | undefined;
  function listen() {
    query = window.matchMedia?.('(resolution: ' + (window.devicePixelRatio || 1) + 'dppx)');
    query?.addEventListener('change', changed);
  }
  function changed() {
    query?.removeEventListener('change', changed);
    listen();
    update();
  }
  listen();
  let scale = interfaceScale();
  const observer = new MutationObserver(() => {
    const next = interfaceScale();
    if (next === scale) return;
    scale = next;
    update();
  });
  observer.observe(document.documentElement, { attributes: true, attributeFilter: ['style'] });
  return () => {
    observer.disconnect();
    query?.removeEventListener('change', changed);
  };
});

/**
 * Device pixels per CSS px at interface scale 100 %: the screen's ratio times the interface scale the
 * settings put on the root (`--ui-scale`, stores/settings.ts). Read from the root's own style, not
 * measured.
 */
export function displayDensity(): number {
  watchDensity();
  const ratio = typeof window === 'undefined' ? 1 : window.devicePixelRatio || 1;
  const scale = typeof document === 'undefined' ? 1 : Number.parseFloat(interfaceScale());
  return ratio * (Number.isFinite(scale) && scale > 0 ? scale : 1);
}
