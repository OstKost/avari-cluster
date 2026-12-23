import { isAvariError, type ApiErrorKind } from '@avari/client-sdk';

export function describeError(error: unknown): { kind: ApiErrorKind | 'unknown'; message: string; forbidden: boolean } {
  if (isAvariError(error)) {
    return {
      kind: error.kind,
      message: error.message,
      forbidden: error.kind === 'forbidden' || error.kind === 'stale-trust',
    };
  }
  return { kind: 'unknown', message: error instanceof Error ? error.message : 'Неизвестная ошибка', forbidden: false };
}

export function formatDate(value?: string | null): string {
  if (!value) return '—';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleString('ru-RU', { day: '2-digit', month: 'short', hour: '2-digit', minute: '2-digit' });
}

export function formatTime(value?: string | null): string {
  if (!value) return '—';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit', second: '2-digit' });
}
