import { Service as ExtlibService } from '../../../bindings/typhon/internal/extlib';
import { requireDesktop } from './bridge';

export interface ExtlibSkipped {
  title: string;
  reason: string;
}

export interface ExtlibProviderResult {
  provider: string;
  found: number;
  added: number;
  updated: number;
  skipped: ExtlibSkipped[] | null;
  notInstalled: boolean;
  error: string;
}

export interface ExtlibSummary {
  providers: ExtlibProviderResult[] | null;
  added: number;
  updated: number;
  metadataErrors: string[] | null;
}

export async function importExternalGames(): Promise<ExtlibSummary> {
  requireDesktop();
  return (await ExtlibService.Import()) as unknown as ExtlibSummary;
}
