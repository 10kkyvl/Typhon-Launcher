import { AppEvents, on } from '../events';
import { Service as DiagnosticsService } from '../../../bindings/typhon/internal/diagnostics';
import { desktopListener, requireDesktop } from './bridge';

export interface SendLogsResult {
  id: string;
  dropped: string[];
}

export type LogUploadStatus = {
  state: 'preparing' | 'sending' | 'waiting' | 'success' | 'error';
  sentBytes?: number;
  totalBytes?: number;
};

export function onLogUploadStatus(handler: (status: LogUploadStatus) => void): () => void {
  return desktopListener(() => {
    return on(AppEvents.DiagnosticsLogsStatus, (event) => {
      const data = event.data;
      if (
        data.state === 'preparing' ||
        data.state === 'sending' ||
        data.state === 'waiting' ||
        data.state === 'success' ||
        data.state === 'error'
      ) {
        handler({
          state: data.state,
          sentBytes: typeof data.sentBytes === 'number' ? data.sentBytes : undefined,
          totalBytes: typeof data.totalBytes === 'number' ? data.totalBytes : undefined,
        });
      }
    });
  });
}

// sendLogs uploads exactly the bundle exportLogs() would save to disk (see
// internal/app/logs.go BuildLogUpload) — only ever on a direct button press,
// never automatically and never retried on failure.
export async function sendLogs(): Promise<SendLogsResult> {
  requireDesktop();
  const result = await DiagnosticsService.SendLogs();
  return { id: result.id, dropped: result.dropped ?? [] };
}
