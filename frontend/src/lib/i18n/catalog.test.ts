import { describe, expect, it } from 'vitest';
import { ru } from './catalog/ru';
import { en } from './catalog/en';
import { es } from './catalog/es';
import { de } from './catalog/de';
import { ptBR } from './catalog/pt-BR';
import * as esNamespaces from './catalog/es';
import * as deNamespaces from './catalog/de';
import * as ruNamespaces from './catalog/ru';
import * as ptNamespaces from './catalog/pt-BR';
import * as enNamespaces from './catalog/en';
import type { Message } from './types';

const keys = Object.keys(ru) as (keyof typeof ru)[];

function placeholders(message: Message): string[] {
  const texts = typeof message === 'string' ? [message] : Object.values(message);
  const found = new Set<string>();
  for (const text of texts) {
    for (const match of (text ?? '').matchAll(/\{(\w+)\}/g)) found.add(match[1]);
  }
  return [...found].sort();
}

const cyrillic = /[а-яА-ЯёЁ]/;

function texts(message: Message): string[] {
  return typeof message === 'string' ? [message] : (Object.values(message) as string[]);
}

function duplicates(namespaces: Record<string, unknown>) {
  const seen = new Map<string, string>();
  const clashes: string[] = [];
  for (const [name, value] of Object.entries(namespaces)) {
    if (name === 'ru' || name === 'en' || name === 'ptBR' || name === 'es' || name === 'de' || typeof value !== 'object' || value === null) continue;
    for (const key of Object.keys(value)) {
      const owner = seen.get(key);
      if (owner) clashes.push(`${key}: ${owner} and ${name}`);
      else seen.set(key, name);
    }
  }
  return clashes;
}

describe('catalog', () => {
  it('defines every key in exactly one namespace', () => {
    expect(duplicates(ruNamespaces)).toEqual([]);
    expect(duplicates(enNamespaces)).toEqual([]);
    expect(duplicates(ptNamespaces)).toEqual([]);
    expect(duplicates(esNamespaces)).toEqual([]);
    expect(duplicates(deNamespaces)).toEqual([]);
  });

  it.each([['pt-BR', ptBR], ['es', es], ['de', de]] as const)('keeps %s complete, including parameters in each plural form', (_, catalog) => {
    expect(Object.keys(catalog).sort()).toEqual([...keys].sort());
    const broken = keys.filter((key) => {
      const message = catalog[key];
      const reference = en[key];
      if (texts(message).some((text) => cyrillic.test(text))) return true;
      if (typeof message === 'string' || typeof reference === 'string') {
        return typeof message !== typeof reference || placeholders(message).join() !== placeholders(reference).join();
      }
      return (['one', 'other'] as const).some((form) => {
        const value = message[form];
        return !value || placeholders(value).join() !== placeholders(reference[form] ?? '').join();
      });
    });
    expect(broken).toEqual([]);
  });

  it('covers every russian key in english', () => {
    const missing = keys.filter((key) => en[key] === undefined);
    expect(missing).toEqual([]);
  });

  it('carries no cyrillic in the english catalog', () => {
    const leaked = keys.filter((key) => texts(en[key]).some((text) => cyrillic.test(text)));
    expect(leaked).toEqual([]);
  });

  it('uses the same interpolation parameters in both languages', () => {
    const mismatched = keys
      .map((key) => ({ key, ru: placeholders(ru[key]), en: placeholders(en[key]) }))
      .filter((entry) => entry.ru.join() !== entry.en.join());
    expect(mismatched).toEqual([]);
  });

  it('gives russian plurals the one, few and many forms', () => {
    const incomplete = keys.filter((key) => {
      const message = ru[key];
      if (typeof message === 'string') return false;
      return !('one' in message && 'few' in message && 'many' in message);
    });
    expect(incomplete).toEqual([]);
  });

  it('gives english plurals the one and other forms', () => {
    const incomplete = keys.filter((key) => {
      const message = en[key];
      if (typeof message === 'string') return false;
      return !('one' in message && 'other' in message);
    });
    expect(incomplete).toEqual([]);
  });

  it('keeps a plural key plural in both languages', () => {
    const shapes = keys.filter((key) => typeof ru[key] !== typeof en[key]);
    expect(shapes).toEqual([]);
  });
});
