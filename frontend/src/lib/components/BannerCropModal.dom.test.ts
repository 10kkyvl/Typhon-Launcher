import { fireEvent, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import { renderDom } from '../testing/dom';
import { description, tabbable } from '../testing/hints';
import BannerCropModal from './BannerCropModal.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());

beforeEach(() => {
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  );
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

// jsdom lays nothing out and draws nothing: the stage gets a width, the picture its size, and the
// canvas a context whose encoding never answers, so the save stays running.
function loadedPicture() {
  const stage = screen.getByRole('group', { name: msg('profile.cropTitle') });
  Object.defineProperty(stage, 'clientWidth', { configurable: true, value: 800 });
  const image = stage.querySelector('img') as HTMLImageElement;
  Object.defineProperty(image, 'naturalWidth', { configurable: true, value: 1600 });
  Object.defineProperty(image, 'naturalHeight', { configurable: true, value: 400 });
  return fireEvent.load(image);
}

describe('BannerCropModal while the crop is saved', () => {
  it('holds Cancel and the zoom buttons with a reason, and a press closes nothing', async () => {
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({ drawImage: () => {} } as unknown as RenderingContext);
    vi.spyOn(HTMLCanvasElement.prototype, 'toBlob').mockImplementation(() => {});
    const onsave = vi.fn();
    const { user } = renderDom(BannerCropModal, { open: true, src: 'data:image/png;base64,AA', onsave });
    await loadedPicture();

    await user.click(screen.getByRole('button', { name: msg('profile.applyCrop') }));

    const cancel = screen.getByRole('button', { name: msg('common.cancel') });
    for (const button of [cancel, screen.getByRole('button', { name: msg('modals.avatarCropZoomIn') })]) {
      expect(tabbable(button)).toBe(true);
      expect(button.getAttribute('aria-disabled')).toBe('true');
      expect(description(button)).toBe(msg('modals.actionRunning'));
    }
    await user.click(cancel);
    expect(screen.getByRole('dialog')).toBeTruthy();
    expect(onsave).not.toHaveBeenCalled();
  });
});

describe('BannerCropModal at the ends of the zoom', () => {
  it('holds Zoom out at the least zoom and says why, and zooming in frees it', async () => {
    const { user } = renderDom(BannerCropModal, { open: true, src: 'data:image/png;base64,AA', onsave: vi.fn() });
    await loadedPicture();

    const out = screen.getByRole('button', { name: msg('modals.avatarCropZoomOut') });
    expect(tabbable(out)).toBe(true);
    expect(out.getAttribute('aria-disabled')).toBe('true');
    expect(description(out)).toBe(msg('modals.avatarCropZoomAtMin'));

    await user.click(screen.getByRole('button', { name: msg('modals.avatarCropZoomIn') }));
    expect(out.hasAttribute('aria-disabled')).toBe(false);
  });
});
