import { describe, expect, it } from 'vitest';
import { resolveLocale } from './locale';
import { translator } from './index';

describe('resolveLocale', () => {
  it.each([
    ['es', 'es-MX', 'Biblioteca', 'Ajustes', '2 juegos'],
    ['de', 'de-AT', 'Bibliothek', 'Einstellungen', '2 Spiele'],
  ] as const)('uses %s across the launcher', (language, region, library, settings, games) => {
    expect(resolveLocale('system', region)).toBe(language);
    expect(resolveLocale(language, 'ru')).toBe(language);
    const t = translator(language);
    expect(t('ui.library')).toBe(library);
    expect(t('bp.settings.title')).toBe(settings);
    expect(t('profile.monthGames', { count: 2 })).toBe(games);
  });

  it('selects Brazilian Portuguese explicitly or via the OS', () => {
    expect(resolveLocale('pt-BR', 'ru-RU')).toBe('pt-BR');
    expect(resolveLocale('system', 'pt-BR')).toBe('pt-BR');
    expect(resolveLocale('system', 'pt-br')).toBe('pt-BR');
    expect(resolveLocale('system', 'pt')).toBe('pt-BR');
    expect(resolveLocale('en', 'pt-BR')).toBe('en');
  });

  it('renders Portuguese in desktop, Big Picture, and count labels', () => {
    const t = translator('pt-BR');
    expect(t('ui.library')).toBe('Biblioteca');
    expect(t('bp.settings.title')).toBe('Configurações');
    expect(t('profile.monthGames', { count: 1 })).toBe('1 jogo');
    expect(t('profile.monthGames', { count: 1234 })).toBe('1.234 jogos');
  });

  it('honours an explicit choice regardless of the system language', () => {
    expect(resolveLocale('ru', 'en-US')).toBe('ru');
    expect(resolveLocale('en', 'ru-RU')).toBe('en');
  });

  it('follows the system language when the setting is system', () => {
    expect(resolveLocale('system', 'ru-RU')).toBe('ru');
    expect(resolveLocale('system', 'ru')).toBe('ru');
    expect(resolveLocale('system', 'en-GB')).toBe('en');
    expect(resolveLocale('system', 'fr-FR')).toBe('en');
  });

  it('falls back to english when the system language is unknown', () => {
    expect(resolveLocale('system', '')).toBe('en');
    expect(resolveLocale('system', undefined)).toBe('en');
  });

  it('treats an unrecognised setting as system', () => {
    expect(resolveLocale('klingon', 'ru-RU')).toBe('ru');
    expect(resolveLocale('', 'en-US')).toBe('en');
  });
});
