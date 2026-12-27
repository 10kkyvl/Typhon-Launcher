import { screen } from '@testing-library/svelte';
import { expect, it, vi } from 'vitest';
import { locale } from '../i18n';
import { renderDom } from '../testing/dom';
import ScreenKeyboard from './components/ScreenKeyboard.svelte';

it('shows the next layout and keeps input when cycling from Spanish to German', async () => {
  locale.set('es');
  try {
    const { user } = renderDom(ScreenKeyboard, { request: { title: 'Buscar' }, ondone: vi.fn() });
    await user.click(screen.getByRole('button', { name: 'ñ' }));
    await user.click(screen.getByRole('button', { name: 'ES → DE' }));
    await user.click(screen.getByRole('button', { name: 'ß' }));
    expect((screen.getByRole('textbox') as HTMLInputElement).value).toBe('ñß');
    expect(screen.getByRole('button', { name: 'DE → EN' })).toBeTruthy();
  } finally {
    locale.set('ru');
  }
});
