import { useState, useEffect, useCallback, useRef } from 'react';
import axios from 'axios';
import { HealthResponse } from '../types';
import { getHealth } from '../api/client';

export interface UseHealthResult {
  data: HealthResponse | null;
  loading: boolean;
  error: string | null;
  lastChecked: Date | null;
  refresh: () => void;
}

export function useHealth(): UseHealthResult {
  const [data, setData] = useState<HealthResponse | null>(null);
  const [loading, setLoading] = useState<boolean>(true);
  const [error, setError] = useState<string | null>(null);
  const [lastChecked, setLastChecked] = useState<Date | null>(null);

  const isMountedRef = useRef<boolean>(true);

  const fetchHealth = useCallback(async (isInitial = false) => {
    if (isInitial) {
      setLoading(true);
    }
    try {
      const response = await getHealth();
      if (isMountedRef.current) {
        setData(response);
        setError(null);
        setLastChecked(new Date());
      }
    } catch (err: unknown) {
      if (isMountedRef.current) {
        let errorMessage = 'Failed to fetch health status';
        if (axios.isAxiosError(err)) {
          errorMessage = err.response?.data?.message || err.message || errorMessage;
        } else if (err instanceof Error) {
          errorMessage = err.message;
        }
        setError(errorMessage);
        setLastChecked(new Date());
      }
    } finally {
      if (isMountedRef.current && isInitial) {
        setLoading(false);
      }
    }
  }, []);

  const refresh = useCallback(() => {
    fetchHealth(false);
  }, [fetchHealth]);

  useEffect(() => {
    isMountedRef.current = true;
    fetchHealth(true);

    const intervalId = window.setInterval(() => {
      fetchHealth(false);
    }, 5000);

    return () => {
      isMountedRef.current = false;
      window.clearInterval(intervalId);
    };
  }, [fetchHealth]);

  return {
    data,
    loading,
    error,
    lastChecked,
    refresh,
  };
}
