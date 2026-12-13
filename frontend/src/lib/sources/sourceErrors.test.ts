import { afterEach, describe, expect, it } from 'vitest';
import { locale } from '../i18n';
import { sourceErrorText } from './sourceErrors';

const added = (cause: string) => new Error(`typhon:sources.added_refresh_failed: ${cause}`);

afterEach(() => locale.set('ru'));

describe('an add that saved its source and failed the first refresh', () => {
  it('says so, then the refresh’s own reason after a colon when that reason reads on', () => {
    expect(sourceErrorText(added('typhon:sources.feed_empty: GO TEXT'))).toBe('Источник добавлен, но обновить его не удалось: фид не содержит записей');
  });

  it('says a reason that opens a sentence of its own after a full stop', () => {
    expect(sourceErrorText(added('typhon:sources.feed_bad_status: GET https://feed.example/x: status 503'))).toBe(
      'Источник добавлен, но обновить его не удалось. Сервер источника вернул ошибку HTTP 503',
    );
    expect(sourceErrorText(added('typhon:sources.feed_bad_scheme: GO TEXT'))).toBe(
      'Источник добавлен, но обновить его не удалось. Недопустимая схема URL: разрешены только http и https',
    );
  });

  it('says only that when the refresh’s failure has no words of its own', () => {
    expect(sourceErrorText(added('Get "https://feed.example/x": dial tcp: lookup feed.example: no such host'))).toBe(
      'Источник добавлен, но обновить его не удалось',
    );
  });

  it('says it in English', () => {
    locale.set('en');
    expect(sourceErrorText(added('typhon:sources.feed_bad_status: status 503'))).toBe(
      'The source was added, but its first refresh failed. The source server returned HTTP 503',
    );
    expect(sourceErrorText(added('no code'))).toBe('The source was added, but its first refresh failed');
  });
});
