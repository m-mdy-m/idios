import { useCallback, useState } from 'react';
import { api } from '@/lib/api';

/** Folder mode state for the Mimi chat. The grant itself lives on the server. */
export function useMimiFolder() {
  const [active, setActive] = useState(false);
  const [loading, setLoading] = useState(false);
  const [root, setRoot] = useState('');
  const [error, setError] = useState('');
  const [allowCloud, setAllowCloud] = useState(false);

  const run = useCallback(async (action: () => Promise<string>) => {
    setLoading(true);
    setError('');
    try {
      setRoot(await action());
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not update folder access.');
    } finally {
      setLoading(false);
    }
  }, []);

  const refresh = useCallback(() => run(async () => {
    const state = await api.mimiWorkspace();
    return state.configured && state.read_enabled ? state.root ?? '' : '';
  }), [run]);

  const connect = useCallback((path: string) => run(async () => {
    const state = await api.configureMimiWorkspace({ path, confirm_read: true });
    return state.root ?? '';
  }), [run]);

  const revoke = useCallback(() => run(async () => {
    await api.revokeMimiWorkspace();
    return '';
  }), [run]);

  const toggle = useCallback(() => {
    setActive(!active);
    setAllowCloud(false);
    // The grant may have changed elsewhere, so reload it each time.
    if (!active) void refresh();
  }, [active, refresh]);

  return { active, loading, root, error, allowCloud, setAllowCloud, toggle, refresh, connect, revoke };
}

export type MimiFolder = ReturnType<typeof useMimiFolder>;
