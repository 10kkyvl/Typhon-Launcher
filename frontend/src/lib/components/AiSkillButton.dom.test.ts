import { screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import { selectSkillFolder } from '../services/theme';
import { renderDom } from '../testing/dom';
import AiSkillButton from './AiSkillButton.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/theme', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/theme')>()),
  selectSkillFolder: vi.fn(),
  saveAISkill: vi.fn(),
}));

describe('AiSkillButton while it saves', () => {
  it('stays focused and busy, and a second press asks for no second folder', async () => {
    let choose: (dir: string) => void = () => {};
    vi.mocked(selectSkillFolder).mockReturnValue(new Promise<string>((done) => (choose = done)));
    const { user } = renderDom(AiSkillButton, { label: 'Save the skill' });
    const button = screen.getByRole('button', { name: 'Save the skill' });
    button.focus();

    await user.keyboard('{Enter}');

    expect(button.getAttribute('aria-busy')).toBe('true');
    expect((button as HTMLButtonElement).disabled).toBe(false);
    expect(document.activeElement).toBe(button);
    expect(button.textContent).toContain(msg('settings.aiSkillSaving'));
    await user.keyboard('{Enter}');
    expect(selectSkillFolder).toHaveBeenCalledTimes(1);
    choose('');
  });
});
