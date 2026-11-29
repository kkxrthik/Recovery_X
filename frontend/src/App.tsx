import React from 'react';
import { Navigate, Route, Routes } from 'react-router-dom';
import { AuthProvider } from './context/AuthContext';
import { AppShell } from './components/AppShell';
import { ProtectedRoute } from './components/ProtectedRoute';
import { LoginPage } from './pages/LoginPage';
import { RegisterPage } from './pages/RegisterPage';
import { OrganizationsPage } from './pages/OrganizationsPage';
import { OverviewPage } from './pages/OverviewPage';
import { ClustersPage } from './pages/ClustersPage';
import { TopologyPage } from './pages/TopologyPage';
import Dashboard from './pages/Dashboard';
import Health from './pages/Health';
import Cluster from './pages/Cluster';
import Failover from './pages/Failover';

const ShellRoute: React.FC<{ children: React.ReactNode }> = ({ children }) => (
  <ProtectedRoute>
    <AppShell>{children}</AppShell>
  </ProtectedRoute>
);

export const App: React.FC = () => {
  return (
    <AuthProvider>
      <Routes>
        <Route path="/login" element={<LoginPage />} />
        <Route path="/register" element={<RegisterPage />} />

        <Route path="/" element={<ShellRoute><OverviewPage /></ShellRoute>} />
        <Route path="/organizations" element={<ShellRoute><OrganizationsPage /></ShellRoute>} />
        <Route path="/clusters" element={<ShellRoute><ClustersPage /></ShellRoute>} />
        <Route path="/topology" element={<ShellRoute><TopologyPage /></ShellRoute>} />
        <Route path="/nodes" element={<ShellRoute><Health /></ShellRoute>} />
        <Route path="/replication" element={<ShellRoute><Cluster /></ShellRoute>} />
        <Route path="/wal" element={<ShellRoute><Cluster /></ShellRoute>} />
        <Route path="/failover" element={<ShellRoute><Failover /></ShellRoute>} />
        <Route path="/backups" element={<ShellRoute><Dashboard /></ShellRoute>} />
        <Route path="/pitr" element={<ShellRoute><Dashboard /></ShellRoute>} />
        <Route path="/recovery" element={<ShellRoute><Dashboard /></ShellRoute>} />
        <Route path="/consistency" element={<ShellRoute><Dashboard /></ShellRoute>} />
        <Route path="/reliability" element={<ShellRoute><Dashboard /></ShellRoute>} />
        <Route path="/chaos" element={<ShellRoute><Dashboard /></ShellRoute>} />
        <Route path="/alerts" element={<ShellRoute><Dashboard /></ShellRoute>} />
        <Route path="/users" element={<ShellRoute><OrganizationsPage /></ShellRoute>} />
        <Route path="/settings" element={<ShellRoute><OrganizationsPage /></ShellRoute>} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </AuthProvider>
  );
};

export default App;
