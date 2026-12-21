import { Service as AccountService } from '../../../bindings/typhon/internal/account';
import { requireDesktop } from './bridge';
import { AccountError, toAccountError } from './account';

export async function uploadProfileCover(encoded: string): Promise<string> {
  requireDesktop(() => new AccountError('unauthenticated'));
  try {
    return (await AccountService.UploadCover(encoded)).coverUrl;
  } catch (error) { throw toAccountError(error); }
}
