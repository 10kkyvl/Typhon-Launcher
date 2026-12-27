import { get } from 'svelte/store';
import { locale } from '../i18n/locale';
import { Service } from '../../../bindings/typhon/internal/theme';
import type { Theme as BindingTheme } from '../../../bindings/typhon/internal/theme';
import { msg } from '../i18n';
import { desktopCall, requireDesktop } from './bridge';
import type { ThemeLayout } from '../theme/layout';

export type { BindingTheme };

export type ThemeBase = 'dark' | 'light';

export interface Theme {
  id: string;
  name: string;
  base: ThemeBase;
  tokens: Record<string, string>;
  css?: string;
  source?: string;
  layout?: ThemeLayout;
  // The stored CSS breaks a rule added after it was saved; the backend serves
  // the theme without it and keeps the text on disk.
  cssBlocked?: boolean;
  builtIn: boolean;
  updatedAt: string;
}

function cleanTokens(tokens: BindingTheme['tokens']): Record<string, string> {
  const clean: Record<string, string> = {};
  for (const [name, value] of Object.entries(tokens ?? {})) {
    if (name === '--ui-scale') continue;
    if (value !== undefined) clean[name] = value;
  }
  return clean;
}

export function toTheme(raw: BindingTheme): Theme {
  return {
    id: raw.id,
    name: raw.name,
    base: raw.base === 'light' ? 'light' : 'dark',
    tokens: cleanTokens(raw.tokens),
    css: raw.css,
    source: raw.source,
    layout: raw.layout ?? undefined,
    cssBlocked: raw.cssBlocked,
    builtIn: raw.builtIn,
    updatedAt: raw.updatedAt,
  };
}

function fromTheme(theme: Theme): BindingTheme {
  return {
    id: theme.id,
    name: theme.name,
    base: theme.base,
    tokens: theme.tokens,
    css: theme.css,
    layout: theme.layout,
    builtIn: theme.builtIn,
    updatedAt: theme.updatedAt,
  };
}

function fallbackTheme(): Theme {
  return {
    id: 'dark',
    name: msg('state.themeFallbackName'),
    base: 'dark',
    tokens: {},
    css: '',
    builtIn: true,
    updatedAt: new Date(0).toISOString(),
  };
}

export function listThemes(): Promise<Theme[]> {
  return desktopCall(
    async () => {
      const list = (await Service.List()) ?? [];
      return list.map(toTheme);
    },
    async () => [],
  );
}

export async function getTheme(id: string): Promise<Theme> {
  requireDesktop();
  return toTheme(await Service.Get(id));
}

export async function saveTheme(theme: Theme): Promise<Theme> {
  requireDesktop();
  return toTheme(await Service.Save(fromTheme({ ...theme, builtIn: false })));
}

export async function deleteTheme(id: string): Promise<void> {
  requireDesktop();
  await Service.Delete(id);
}

export async function applyTheme(id: string): Promise<void> {
  requireDesktop();
  await Service.Apply(id);
}

export async function confirmTheme(id: string): Promise<void> {
  requireDesktop();
  await Service.Confirm(id);
}

export function activeTheme(): Promise<Theme> {
  return desktopCall(async () => toTheme(await Service.Active()), async () => fallbackTheme());
}

export async function importTheme(path: string): Promise<Theme> {
  requireDesktop();
  return toTheme(await Service.Import(path));
}

export async function importThemeText(text: string, name: string): Promise<Theme> {
  requireDesktop();
  return toTheme(await Service.ImportText(text, name));
}

export async function exportTheme(id: string, path: string): Promise<void> {
  requireDesktop();
  await Service.Export(id, path);
}

export async function resetTheme(): Promise<void> {
  requireDesktop();
  await Service.Reset();
}

export function selectThemeFile(): Promise<string> {
  return desktopCall(async () => await Service.SelectThemeFile(get(locale)), async () => '');
}

export function selectExportPath(): Promise<string> {
  return desktopCall(async () => await Service.SelectExportPath(get(locale)), async () => '');
}

export function selectSkillFolder(): Promise<string> {
  return desktopCall(async () => await Service.SelectSkillFolder(get(locale)), async () => '');
}

export async function saveAISkill(dir: string): Promise<string> {
  requireDesktop();
  return await Service.SaveAISkill(dir);
}
