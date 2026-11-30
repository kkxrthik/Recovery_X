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
import { NodesPage } from './pages/NodesPage';
import { ReplicationPage } from './pages/ReplicationPage';
import { WalPage } from './pages/WalPage';
import FailoverPage from './pages/FailoverPage';
import { BackupsPage } from './pages/BackupsPage';
import { PITRPage } from './pages/PITRPage';
import { RecoveryPage } from './pages/RecoveryPage';
import { ConsistencyPage } from './pages/ConsistencyPage';
import { ReliabilityPage } from './pages/ReliabilityPage';
import { ChaosPage } from './pages/ChaosPage';
import { AlertsPage } from './pages/AlertsPage';
import { UsersPage } from './pages/UsersPage';
import { SettingsPage } from './pages/SettingsPage';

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
        <Route path="/nodes" element={<ShellRoute><NodesPage /></ShellRoute>} />
        <Route path="/replication" element={<ShellRoute><ReplicationPage /></ShellRoute>} />
        <Route path="/wal" element={<ShellRoute><WalPage /></ShellRoute>} />
        <Route path="/failover" element={<ShellRoute><FailoverPage /></ShellRoute>} />
        <Route path="/backups" element={<ShellRoute><BackupsPage /></ShellRoute>} />
        <Route path="/pitr" element={<ShellRoute><PITRPage /></ShellRoute>} />
        <Route path="/recovery" element={<ShellRoute><RecoveryPage /></ShellRoute>} />
        <Route path="/consistency" element={<ShellRoute><ConsistencyPage /></ShellRoute>} />
        <Route path="/reliability" element={<ShellRoute><ReliabilityPage /></ShellRoute>} />
        <Route path="/chaos" element={<ShellRoute><ChaosPage /></ShellRoute>} />
        <Route path="/alerts" element={<ShellRoute><AlertsPage /></ShellRoute>} />
        <Route path="/users" element={<ShellRoute><UsersPage /></ShellRoute>} />
        <Route path="/settings" element={<ShellRoute><SettingsPage /></ShellRoute>} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </AuthProvider>
  );
};

export default App;
