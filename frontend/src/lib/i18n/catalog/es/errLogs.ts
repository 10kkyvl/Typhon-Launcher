export const errLogs = {
  'errLogs.uploadTimeout': 'El servidor no respondió a la carga del registro a tiempo. Intente de nuevo más tarde.',
  'errLogs.uploadCancelled': 'Carga de registros cancelada.',
  'errLogs.uploadTooLarge': 'Los registros son demasiado grandes incluso después de la compresión — el servidor rechazó el archivo.',
  'errLogs.uploadRateLimited': 'Demasiados cargados en una fila. Espere un poco y intente de nuevo.',
  'errLogs.uploadNetwork': 'No se pudo llegar al servidor. Comprueba tu conexión a Internet.',
  'errLogs.uploadUnavailable': 'El servidor no está aceptando registros ahora mismo. Intente de nuevo más tarde.',
  'errLogs.uploadRejected': 'El servidor no aceptó este archivo de registro.',
  'errLogs.uploadFailed': 'El servidor rechazó los registros.',
  'errLogs.uploadBusy': 'Ya está en proceso la carga de un registro.',
  'errLogs.uploadFallback': 'No se han enviado los registros.',
} as const;
