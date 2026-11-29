import { useCallback, useEffect, useRef, useState } from 'react';
import { extractApiError } from '../api/client';

export interface UsePollingResult<T> {
  data: T | null;
  loading: boolean;
  refreshing: boolean;
  error: string | null;
  lastUpdated: Date | null;
  refresh: () => Promise<void>;
}

export function usePolling<T>(
  fetcher: () => Promise<T>,
  intervalMs = 10000,
  enabled = true
): UsePollingResult<T> {
  const [data, setData] = useState<T | null>(null);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [lastUpdated, setLastUpdated] = useState<Date | null>(null);
  const fetcherRef = useRef(fetcher);
  fetcherRef.current = fetcher;

  const run = useCallback(async (isInitial: boolean) => {
    if (!enabled) return;
    if (isInitial) {
      setLoading(true);
    } else {
      setRefreshing(true);
    }
    try {
      const result = await fetcherRef.current();
      setData(result);
      setError(null);
      setLastUpdated(new Date());
    } catch (err) {
      setError(extractApiError(err, 'Failed to load data'));
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, [enabled]);

  useEffect(() => {
    if (!enabled) {
      setLoading(false);
      return;
    }
    void run(true);
    if (intervalMs <= 0) return;
    const id = window.setInterval(() => {
      void run(false);
    }, intervalMs);
    return () => window.clearInterval(id);
  }, [run, intervalMs, enabled]);

  const refresh = useCallback(async () => {
    await run(false);
  }, [run]);

  return { data, loading, refreshing, error, lastUpdated, refresh };
}
