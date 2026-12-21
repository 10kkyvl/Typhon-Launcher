import { tick } from 'svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/svelte';
import ListboxHarness from '../testing/ListboxHarness.svelte';
import { dismissTopLayer, topLayer, topModalLayer } from './index';

afterEach(() => {
  document.documentElement.classList.remove('no-anim');
  document.body.replaceChildren();
});

function watch(root: HTMLElement) {
  const fade = Promise.withResolvers<void>();
  const animate = vi.fn(() => ({ finished: fade.promise }));
  Object.defineProperty(root, 'animate', { value: animate });
  return { animate, ...fade };
}

async function open() {
  render(ListboxHarness, { props: { inDialog: true } });
  const button = screen.getByRole('button', { name: 'Open settings' });
  button.focus();
  button.click();
  await tick();
  const dialog = topModalLayer()!;
  const trigger = screen.getByRole('button', { name: 'Russian' });
  trigger.focus();
  trigger.click();
  await tick();
  return { button, dialog, trigger, menu: topLayer()! };
}

describe('leaving layers', () => {
  it('fades a popup and a dialog without delaying focus, trapping keys or reusing ids', async () => {
    const { button, dialog, trigger, menu } = await open();
    const popup = watch(menu);
    const modal = watch(dialog);

    dismissTopLayer();
    await tick();
    expect(topLayer()).toBe(dialog);
    expect(document.activeElement).toBe(trigger);
    expect(popup.animate).toHaveBeenCalledOnce();
    expect(menu.isConnected && menu.inert).toBe(true);
    expect(menu.getAttribute('aria-hidden')).toBe('true');
    expect(screen.queryByRole('listbox')).toBeNull();

    dismissTopLayer();
    await tick();
    expect(topLayer()).toBeNull();
    expect(document.activeElement).toBe(button);
    expect(modal.animate).toHaveBeenCalledOnce();
    expect(dialog.isConnected && dialog.inert).toBe(true);
    expect(dialog.querySelector('[id]')).toBeNull();
    expect(screen.queryByRole('dialog')).toBeNull();

    button.click();
    await tick();
    const next = topLayer();
    expect(next).not.toBe(dialog);
    expect(next).toBeTruthy();
    popup.resolve();
    modal.reject(new DOMException('cancelled', 'AbortError'));
    await tick();
    expect(menu.isConnected || dialog.isConnected).toBe(false);
    expect(next?.contains(document.activeElement)).toBe(true);
  });

  it('removes both immediately with motion disabled', async () => {
    document.documentElement.classList.add('no-anim');
    const { dialog, menu } = await open();
    const popup = watch(menu);
    const modal = watch(dialog);
    dismissTopLayer();
    await tick();
    dismissTopLayer();
    await tick();
    expect(popup.animate).not.toHaveBeenCalled();
    expect(modal.animate).not.toHaveBeenCalled();
    expect(menu.isConnected || dialog.isConnected).toBe(false);
  });
});
