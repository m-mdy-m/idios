import { useEffect, useState } from 'react';
import { useNavigate } from 'react-router';
import { Bell, BellRing, CheckCheck, Clock3, Info, RefreshCw, ShieldAlert, TriangleAlert } from 'lucide-react';
import { api } from '@/lib/api';
import { useWorkspaceStore } from '@/store/workspace-store';
import { Badge, Button, Card, EmptyState, PageHeading } from '@/design-system';
import { formatRelative } from '@/lib/format-relative';
import { stopPlanReminderSequence } from '@/lib/notification-sound';

const levelIcon: Record<string, typeof Info> = { info: Info, warning: TriangleAlert, error: ShieldAlert };
const deliveryLabel: Record<string, string> = {
  not_requested: 'No desktop delivery',
  pending: 'Desktop queued',
  delivering: 'Desktop sending',
  delivered: 'Desktop delivered',
  failed: 'Desktop delivery failed',
};
const deliveryTone: Record<string, 'neutral' | 'blue' | 'amber' | 'green' | 'red'> = {
  not_requested: 'neutral',
  pending: 'blue',
  delivering: 'amber',
  delivered: 'green',
  failed: 'red',
};

export function NotificationsPage() {
  const { dashboard, load } = useWorkspaceStore();
  const navigate = useNavigate();
  const [busy, setBusy] = useState(false);
  const [retryingDelivery, setRetryingDelivery] = useState('');
  const [error, setError] = useState('');
  const [notifications, setNotifications] = useState(dashboard?.notifications ?? []);
  const unread = notifications.filter((item) => !item.read_at).length;

  useEffect(() => {
    let active = true;
    void api.notifications().then((items) => {
      if (active) setNotifications(items);
    }).catch((err: unknown) => {
      if (active) setError(err instanceof Error ? err.message : 'Unable to load notifications.');
    });
    return () => { active = false; };
  }, []);

  async function refreshNotifications() {
    setNotifications(await api.notifications());
  }

  async function markRead() {
    setBusy(true);
    setError('');
    try {
      await api.markNotificationsRead();
      await Promise.all([load(true), refreshNotifications()]);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to mark notifications as read.');
    } finally {
      setBusy(false);
    }
  }

  async function retryDesktopDelivery(id: string) {
    setRetryingDelivery(id);
    setError('');
    try {
      await api.retryDesktopNotificationDelivery(id);
      await refreshNotifications();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to queue this desktop notification again.');
    } finally {
      setRetryingDelivery('');
    }
  }

  return <div className="page-stack">
    <PageHeading
      eyebrow="WORKSPACE SIGNAL"
      title="Notifications"
      description="Important changes and reminders from the IDIOS Engine, collected in one place."
      actions={<Button variant="secondary" onClick={() => void markRead()} loading={busy} disabled={!unread}><CheckCheck size={15} /> Mark all read</Button>}
    />
    <div className="notification-overview">
      <span className="notification-overview__icon"><BellRing size={19} /></span>
      <div>
        <strong>{unread ? `${unread} unread notification${unread === 1 ? '' : 's'}` : 'You’re all caught up'}</strong>
        <p>{unread ? 'A few things may need your attention.' : 'We’ll keep useful workflow updates here as they happen.'}</p>
      </div>
      <Badge tone={unread ? 'blue' : 'green'}>{unread ? 'Needs attention' : 'Up to date'}</Badge>
    </div>

    {error && <div className="notice notice--error" role="alert">{error}</div>}

    <Card className="notification-list-card">
      <div className="section-heading">
        <div><p className="eyebrow">INBOX</p><h2>Recent updates</h2></div>
        <span className="table-secondary">Latest {notifications.length}</span>
      </div>
      {notifications.length ? <div className="notification-list">
        {notifications.map((notification) => {
          const Icon = levelIcon[notification.level] || Info;
          const opensPlan = notification.related_entity_type === 'plan-date' && Boolean(notification.related_entity_id);
          const open = () => {
            if (opensPlan) {
              stopPlanReminderSequence();
              navigate(`/plans?date=${encodeURIComponent(notification.related_entity_id ?? '')}`);
            }
          };
          return <article
            className={`notification-row ${notification.read_at ? '' : 'notification-row--unread'} ${opensPlan ? 'notification-row--actionable' : ''}`}
            key={notification.id}
            role={opensPlan ? 'button' : undefined}
            tabIndex={opensPlan ? 0 : undefined}
            onClick={opensPlan ? open : undefined}
            onKeyDown={opensPlan ? (event) => {
              if (event.key === 'Enter' || event.key === ' ') {
                event.preventDefault();
                open();
              }
            } : undefined}
          >
            <span className={`notification-row__icon notification-row__icon--${notification.level}`}><Icon size={17} /></span>
            <div className="notification-row__copy">
              <div className="notification-row__title">
                <h3>{notification.title}</h3>
                {!notification.read_at && <span className="unread-pill">NEW</span>}
              </div>
              <p>{notification.body || 'A workspace event has been recorded.'}</p>
              <div className="notification-row__meta">
                <time><Clock3 size={12} />{formatRelative(notification.created_at)}</time>
                <Badge tone={notification.level === 'error' ? 'red' : notification.level === 'warning' ? 'amber' : 'neutral'}>{notification.level || 'info'}</Badge>
                {opensPlan && <span className="notification-row__open-hint">Open today’s plans ↗</span>}
                {notification.desktop_delivery_status && <Badge tone={deliveryTone[notification.desktop_delivery_status] || 'neutral'}>{deliveryLabel[notification.desktop_delivery_status] || notification.desktop_delivery_status}</Badge>}
                {notification.desktop_delivery_attempts > 0 && <small className="notification-row__delivery-attempts">{notification.desktop_delivery_attempts} total attempt{notification.desktop_delivery_attempts === 1 ? '' : 's'}</small>}
                {notification.desktop_delivery_acknowledged_at && <small className="notification-row__delivery-attempts">Acknowledged {formatRelative(notification.desktop_delivery_acknowledged_at)}</small>}
                {notification.desktop_delivery_next_attempt_at && <small className="notification-row__delivery-attempts">Next retry {formatRelative(notification.desktop_delivery_next_attempt_at)}</small>}
              </div>

              {notification.desktop_delivery_error && <p className="notification-row__delivery-error" role="status">{notification.desktop_delivery_error}</p>}

              {(notification.desktop_delivery_history?.length ?? 0) > 0 && <div className="notification-row__delivery-history" aria-label="Desktop delivery attempt history">
                <strong>Delivery attempts</strong>
                {notification.desktop_delivery_history?.map((attempt) => <div className="notification-row__delivery-history-item" key={attempt.id}>
                  <span>#{attempt.attempt_number} · {attempt.outcome}</span>
                  <time>{formatRelative(attempt.started_at)}</time>
                  {attempt.error && <small>{attempt.error}</small>}
                </div>)}
              </div>}

              {notification.desktop_delivery_status === 'failed' && <div className="notification-row__delivery-actions">
                <Button
                  variant="secondary"
                  disabled={Boolean(retryingDelivery)}
                  loading={retryingDelivery === notification.id}
                  onClick={(event) => {
                    event.stopPropagation();
                    void retryDesktopDelivery(notification.id);
                  }}
                >
                  <RefreshCw size={14} /> Retry desktop delivery
                </Button>
              </div>}
            </div>
          </article>;
        })}
      </div> : <EmptyState title="No notifications yet" body="When IDIOS has a useful reminder or workflow update, you’ll find it here." icon={<Bell size={22} />} />}
    </Card>
  </div>;
}
