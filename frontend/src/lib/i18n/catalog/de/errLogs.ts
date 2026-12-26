export const errLogs = {
  'errLogs.uploadTimeout': 'Der Server reagierte nicht rechtzeitig auf den Protokoll-Upload. Versuchen Sie es später noch einmal.',
  'errLogs.uploadCancelled': 'Protokoll upload abgebrochen.',
  'errLogs.uploadTooLarge': 'Die Protokolle sind auch nach der Kompression zu groß — der Server hat das Archiv abgelehnt.',
  'errLogs.uploadRateLimited': 'Zu viele Uploads in Folge. Warten Sie ein bisschen und versuchen Sie es noch einmal.',
  'errLogs.uploadNetwork': 'Der Server konnte nicht erreicht werden. Überprüfen Sie Ihre Internetverbindung.',
  'errLogs.uploadUnavailable': 'Der Server akzeptiert keine Protokolle. Versuchen Sie es später noch einmal.',
  'errLogs.uploadRejected': 'Der Server hat dieses Log-Archiv nicht akzeptiert.',
  'errLogs.uploadFailed': 'Der Server lehnte die Protokolle ab.',
  'errLogs.uploadBusy': 'Ein Protokollupload ist bereits im Gange.',
  'errLogs.uploadFallback': 'Die Protokolle konnten nicht gesendet werden.',
} as const;
