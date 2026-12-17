export interface ApiErrorMessages {
  network: string;
  httpStatus: (status: number) => string;
  unknown: string;
}

/**
 * Chooses text for UI presentation without changing the server's API message.
 * English keeps the diagnostic detail. Chinese uses the caller's localized
 * operation fallback, or a localized status message when no fallback exists.
 */
export function apiErrorDisplayMessage(
  status: number,
  serverMessage: string,
  locale: string | undefined,
  fallback: string | undefined,
  messages: ApiErrorMessages
): string {
  if (locale === 'zh-CN') {
    if (fallback) return fallback;
    if (status === 0) return messages.network;
    return messages.httpStatus(status);
  }
  return serverMessage || fallback || messages.unknown;
}
