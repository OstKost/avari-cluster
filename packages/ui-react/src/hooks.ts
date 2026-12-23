import { useCallback, useEffect, useRef, useState } from 'react';
import type { Profile } from '@avari/client-sdk';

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

export function profileState(profile: Profile): 'active' | 'pending' | 'draft' | 'archived' {
  if (profile.status === 'Draft') return 'draft';
  if (profile.status === 'Pending') return 'pending';
  if (profile.status === 'Revoked' || profile.status === 'Blocked') return 'archived';
  return 'active';
}

export function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : 'Неизвестная ошибка';
}
