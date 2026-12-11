import { screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import { respondTelemetryConsent } from '../stores/telemetryConsent';
import { renderDom } from '../testing/dom';
import TelemetryConsentScreen from './TelemetryConsentScreen.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));
vi.mock('../stores/telemetryConsent', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../stores/telemetryConsent')>()),
  respondTelemetryConsent: vi.fn(),
}));

describe('TelemetryConsentScreen while the answer is saved', () => {
  it('keeps the pressed answer focused and both answers busy, and a second press sends nothing', async () => {
    let finish = () => {};
    vi.mocked(respondTelemetryConsent).mockReturnValue(new Promise<void>((done) => (finish = done)));
    const { user } = renderDom(TelemetryConsentScreen);
    const decline = screen.getByRole('button', { name: msg('modals.telemetryConsentDecline') });
    decline.focus();

    await user.keyboard('{Enter}');

    for (const button of screen.getAllByRole('button', { name: msg('modals.telemetryConsentSaving') })) {
      expect(button.getAttribute('aria-busy')).toBe('true');
      expect((button as HTMLButtonElement).disabled).toBe(false);
    }
    expect(document.activeElement).toBe(decline);
    await user.keyboard('{Enter}');
    expect(respondTelemetryConsent).toHaveBeenCalledTimes(1);
    finish();
  });
});
