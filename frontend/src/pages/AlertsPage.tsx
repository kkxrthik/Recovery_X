import { useCallback, useEffect, useState } from 'react';
import { AlertTriangle, Bell, RefreshCw, ShieldAlert } from 'lucide-react';
import { extractApiError, failoverApi, platformApi } from '../api/client';
import type { FailureEvent, NotificationItem } from '../types';
import {
  DataTable,
  EmptyState,
  ErrorBanner,
  LoadingSkeleton,
  PageHeader,
  StatCard,
  StatusBadge,
} from '../components/ui';
import type { Column } from '../components/ui';

export function AlertsPage() {
  const [notifications, setNotifications] = useState<NotificationItem[]>([]);
  const [events, setEvents] = useState<FailureEvent[]>([]);
  const [severityFilter, setSeverityFilter] = useState<string>('ALL');
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      const [notifs, evts] = await Promise.all([
        platformApi.listNotifications(),
        failoverApi.listEvents(),
      ]);
      setNotifications(notifs);
      setEvents(evts);
      setError(null);
    } catch (err) {
      setError(extractApiError(err));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
    const id = setInterval(() => void load(), 10000);
    return () => clearInterval(id);
  }, [load]);

  const matchSeverity = (sev?: string) => {
    if (severityFilter === 'ALL') return true;
    return (sev || '').toLowerCase() === severityFilter.toLowerCase();
  };

  const filteredNotifications = notifications.filter((n) => matchSeverity(n.severity));
  const filteredEvents = events.filter((e) => matchSeverity(e.severity));

  const criticalCount =
    notifications.filter((n) => n.severity?.toLowerCase() === 'critical').length +
    events.filter((e) => e.severity?.toLowerCase() === 'critical').length;
  const warningCount =
    notifications.filter((n) => n.severity?.toLowerCase() === 'warning').length +
    events.filter((e) => e.severity?.toLowerCase() === 'warning').length;

  const notifColumns: Column<NotificationItem>[] = [
    {
      key: 'severity',
      header: 'Severity',
      render: (n) => <StatusBadge status={n.severity} />,
    },
    {
      key: 'type',
      header: 'Type',
      render: (n) => <code className="mono">{n.type}</code>,
    },
    {
      key: 'title',
      header: 'Title',
      render: (n) => <span style={{ fontWeight: 600 }}>{n.title}</span>,
    },
    {
      key: 'message',
      header: 'Message',
      render: (n) => n.message,
    },
    {
      key: 'created_at',
      header: 'Time',
      render: (n) => (n.created_at ? new Date(n.created_at).toLocaleString() : '—'),
    },
  ];

  const eventColumns: Column<FailureEvent>[] = [
    {
      key: 'severity',
      header: 'Severity',
      render: (e) => <StatusBadge status={e.severity} />,
    },
    {
      key: 'event_type',
      header: 'Event',
      render: (e) => <code className="mono">{e.event_type}</code>,
    },
    {
      key: 'node',
      header: 'Node',
      render: (e) => e.node_name || e.node_id || '—',
    },
    {
      key: 'details',
      header: 'Details',
      render: (e) => e.reason || e.details || '—',
    },
    {
      key: 'created_at',
      header: 'Detected',
      render: (e) => (e.created_at ? new Date(e.created_at).toLocaleString() : '—'),
    },
  ];

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <PageHeader
        title="Alerts &amp; Failure Events"
        subtitle="Real-time infrastructure notifications, failure detections, and severity filtering."
        actions={
          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <select
              className="select"
              aria-label="Filter by severity"
              value={severityFilter}
              onChange={(e) => setSeverityFilter(e.target.value)}
            >
              <option value="ALL">All Severities</option>
              <option value="critical">Critical</option>
              <option value="warning">Warning</option>
              <option value="info">Info</option>
            </select>
            <button type="button" className="btn btn-secondary" onClick={() => void load()}>
              <RefreshCw size={15} /> Refresh
            </button>
          </div>
        }
      />

      {error && <ErrorBanner message={error} onRetry={() => void load()} />}

      <div className="grid grid-4">
        <StatCard label="Notifications" value={notifications.length} icon={<Bell size={18} />} />
        <StatCard label="Failure Events" value={events.length} icon={<AlertTriangle size={18} />} />
        <StatCard label="Critical" value={criticalCount} tone="error" icon={<ShieldAlert size={18} />} />
        <StatCard label="Warnings" value={warningCount} tone="warning" icon={<AlertTriangle size={18} />} />
      </div>

      {loading ? (
        <LoadingSkeleton rows={5} />
      ) : (
        <>
          <div className="card">
            <div className="card-header">
              <h3 className="card-title">Notifications</h3>
            </div>
            {filteredNotifications.length === 0 ? (
              <EmptyState
                title="No Notifications"
                description="No notifications match the selected severity filter."
              />
            ) : (
              <DataTable<NotificationItem>
                rows={filteredNotifications}
                columns={notifColumns}
                rowKey={(n) => n.id}
                searchFilter={(n, q) =>
                  [n.title, n.message, n.type, n.severity].some((v) => v?.toLowerCase().includes(q))
                }
              />
            )}
          </div>

          <div className="card">
            <div className="card-header">
              <h3 className="card-title">Failure Detection Events</h3>
            </div>
            {filteredEvents.length === 0 ? (
              <EmptyState
                title="No Failure Events"
                description="No failure detection events match the selected severity filter."
              />
            ) : (
              <DataTable<FailureEvent>
                rows={filteredEvents}
                columns={eventColumns}
                rowKey={(e) => e.id}
                searchFilter={(e, q) =>
                  [e.event_type, e.reason, e.details, e.node_name, e.severity].some((v) => v?.toLowerCase().includes(q))
                }
              />
            )}
          </div>
        </>
      )}
    </div>
  );
}

export default AlertsPage;
