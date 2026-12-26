import { useCallback, useState } from 'react';
import { api, type MimiSession } from '@/lib/api';

/** Folder mode state for the Mimi chat. The grant and sessions live on the server. */
export function useMimiFolder() {
  const [active, setActive] = useState(false);
  const [loading, setLoading] = useState(false);
  const [root, setRoot] = useState('');
  const [error, setError] = useState('');
  const [allowCloud, setAllowCloud] = useState(false);
  const [sessions, setSessions] = useState<MimiSession[]>([]);
  // null follows the newest saved session, '' means a new one.
  const [sessionID, setSessionID] = useState<string | null>(null);

  const reloadSessions = useCallback(async () => {
    const list = await api.mimiSessions();
    setSessions(list);
    setSessionID((current) => (current === '' || list.some((item) => item.id === current) ? current : list[0]?.id ?? ''));
  }, []);

  const run = useCallback(async (action: () => Promise<string>) => {
    setLoading(true);
    setError('');
    try {
      const next = await action();
      setRoot(next);
      if (next) await reloadSessions();
      else {
        setSessions([]);
        setSessionID(null);
      }
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not update folder access.');
    } finally {
      setLoading(false);
    }
  }, [reloadSessions]);

  const refresh = useCallback(() => run(async () => {
    const state = await api.mimiWorkspace();
    return state.configured && state.read_enabled ? state.root ?? '' : '';
  }), [run]);

  const connect = useCallback((path: string) => run(async () => {
    const state = await api.configureMimiWorkspace({ path, confirm_read: true });
    setSessionID(null);
    return state.root ?? '';
  }), [run]);

  const revoke = useCallback(() => run(async () => {
    await api.revokeMimiWorkspace();
    return '';
  }), [run]);

  const deleteSession = useCallback((id: string) => run(async () => {
    await api.deleteMimiSession(id);
    setSessionID('');
    return root;
  }), [root, run]);

  const sessionStarted = useCallback((id: string) => {
    setSessionID(id);
    // The list is cosmetic here; a failure must not break the running answer.
    void reloadSessions().catch(() => undefined);
  }, [reloadSessions]);

  const newSession = useCallback(() => setSessionID(''), []);

  const toggle = useCallback(() => {
    setActive(!active);
    setAllowCloud(false);
    // The grant may have changed elsewhere, so reload it each time.
    if (!active) void refresh();
  }, [active, refresh]);

  return {
    active, loading, root, error, allowCloud, setAllowCloud, toggle, refresh, connect, revoke,
    sessions, sessionID: sessionID ?? '', setSessionID, sessionStarted, newSession, deleteSession,
  };
}

export type MimiFolder = ReturnType<typeof useMimiFolder>;
