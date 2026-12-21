import { Service as LegalService } from '../../../bindings/typhon/internal/legal';
import type { Document as RawDocument, Meta as RawMeta } from '../../../bindings/typhon/internal/legal/models';
import { get } from 'svelte/store';
import { requireDesktop } from './bridge';
import { locale } from '../i18n';
import { legalTitle } from './legalMessages';

export interface LegalMeta {
  id: string;
  title: string;
}

export interface LegalDocument {
  id: string;
  title: string;
  body: string;
}

function toMeta(raw: RawMeta): LegalMeta {
  return { id: raw.ID, title: legalTitle(raw.ID, raw.Title) };
}

function toDocument(raw: RawDocument): LegalDocument {
  return { id: raw.ID, title: legalTitle(raw.ID, raw.Title), body: raw.Body };
}

export async function listLegalDocuments(): Promise<LegalMeta[]> {
  requireDesktop();
  const raw = (await LegalService.List()) ?? [];
  return raw.map(toMeta);
}

export async function legalVersion(): Promise<string> {
  requireDesktop();
  return await LegalService.Version();
}

export async function getLegalDocument(id: string): Promise<LegalDocument> {
  requireDesktop();
  const raw = await LegalService.Get(id, get(locale));
  return toDocument(raw);
}
