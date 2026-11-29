import axios from 'axios';
import { HealthResponse, ClusterNode } from '../types';

export const apiClient = axios.create({
  baseURL: '/api/v1',
  timeout: 10000,
  headers: {
    'Content-Type': 'application/json',
  },
});

export const getHealth = async (): Promise<HealthResponse> => {
  const response = await apiClient.get<HealthResponse>('/health');
  return response.data;
};

export const getClusterNodes = async (): Promise<ClusterNode[]> => {
  try {
    const response = await apiClient.get<{ nodes: ClusterNode[]; count: number }>('/cluster/nodes');
    if (Array.isArray(response.data)) {
      return response.data;
    }
    return response.data?.nodes || [];
  } catch {
    return [];
  }
};

export default apiClient;
