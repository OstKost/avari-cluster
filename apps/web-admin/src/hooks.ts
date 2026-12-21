import { useCallback, useEffect, useRef, useState } from 'react';
import { isAvariError, type ApiErrorKind } from '@avari/client-sdk';

export interface AsyncState<T> {
  loading: boolean;
  data?: T;
  error?: unknown;
}

export function useAsyncData<T>(loader: () => Promise<T>, deps: unknown[]) {
  const [state, setState] = useState<AsyncState<T>>({ loading: true });
  const [tick, setTick] = useState(0);
  const loaderRef = useRef(loader);
  loaderRef.current = loader;

  useEffect(() => {
    let active = true;
    setState((previous) => ({ loading: true, data: previous.data, error: undefined }));
    loaderRef.current().then(
      (data) => {
        if (active) setState({ loading: false, data });
      },
      (error) => {
        if (active) setState({ loading: false, error });
      },
    );
    return () => {
      active = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, tick]);

  const reload = useCallback(() => setTick((value) => value + 1), []);
  const setData = useCallback((data: T) => setState({ loading: false, data }), []);
  return { ...state, reload, setData };
}

export function describeError(error: unknown): { kind: ApiErrorKind | 'unknown'; message: string; forbidden: boolean } {
  if (isAvariError(error)) {
    return {
      kind: error.kind,
      message: error.message,
      forbidden: error.kind === 'forbidden' || error.kind === 'stale-trust' || error.kind === 'unauthorized',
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
