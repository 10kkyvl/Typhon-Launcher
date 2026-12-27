import type { DownloadAction } from '../downloads/actions';
import { requestDownloadAction } from '../stores/downloads';

// Both pages show failures in place and keep Retry next to the affected download.
// Join the desktop's in-flight request, including the ordering of queue moves.
export async function downloadCommand(id: string, action: Exclude<DownloadAction, 'moveTo'>): Promise<void> {
  const outcome = await requestDownloadAction(id, action, { toast: false });
  if (!outcome.ok) throw outcome.error;
}
