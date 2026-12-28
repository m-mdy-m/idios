import { useCallback, useEffect, useRef, useState } from 'react';
import { api, type MimiAgentEvent, type MimiSession, type MimiTranscriptTurn } from '@/lib/api';

export type MimiApprovalRequest = Extract<MimiAgentEvent, { type: 'approval' }>;
export type TrackedMimiApproval = { request: MimiApprovalRequest; sessionID: string };

const FOLDER_MODE_KEY = 'idios.mimi.folder-mode';

function readFolderMode(): boolean {
  try {
    return localStorage.getItem(FOLDER_MODE_KEY) === 'on';
  } catch {
    return false;
  }
}

/** Folder mode state for the Mimi chat. The grant and sessions live on the server. */
export function useMimiFolder() {
  const [active, setActive] = useState(readFolderMode);
  const [loading, setLoading] = useState(false);
  const [root, setRoot] = useState('');
  const [error, setError] = useState('');
  const [allowActions, setAllowActions] = useState(false);
  const [approvals, setApprovals] = useState<TrackedMimiApproval[]>([]);
  const [allowCloud, setAllowCloud] = useState(false);
  const [sessions, setSessions] = useState<MimiSession[]>([]);
  // null follows the newest saved session, '' means a new one.
  const [sessionID, setSessionID] = useState<string | null>(null);
  const sessionSelectionRevision = useRef(0);
  const sessionIDRef = useRef<string | null>(null);
  const [sessionRevision, setSessionRevision] = useState(0);
  const selectSession = useCallback((id: string | null) => {
    sessionSelectionRevision.current += 1;
    sessionIDRef.current = id;
    setSessionRevision(sessionSelectionRevision.current);
    setSessionID(id);
  }, []);
  const [loaded, setLoaded] = useState<{ id: string; turns: MimiTranscriptTurn[] }>({ id: '', turns: [] });
  // A session started from this chat is already on screen; loading it back would repeat it.
  const startedHere = useRef(new Set<string>());

  useEffect(() => {
    if (!active || !root || !sessionID || startedHere.current.has(sessionID)) return;
    let current = true;
    api.mimiSession(sessionID)
      .then((detail) => { if (current) setLoaded({ id: sessionID, turns: detail.turns }); })
      .catch(() => { if (current) setError('Could not load this session.'); });
    return () => { current = false; };
  }, [active, root, sessionID]);


  const reloadSessions = useCallback(async () => {
    const revisionAtStart = sessionSelectionRevision.current;
    const list = await api.mimiSessions();
    setSessions(list);
    // A slow list response must never replace a manual selection made while it
    // was in flight. Only repair the selection if it has not changed at all.
    if (sessionSelectionRevision.current !== revisionAtStart) return;
    const current = sessionIDRef.current;
    const next = current === '' || (current !== null && list.some((item) => item.id === current))
      ? current
      : list[0]?.id ?? '';
    if (next !== current) selectSession(next);
  }, [selectSession]);

  const run = useCallback(async (action: () => Promise<string>) => {
    setLoading(true);
    setError('');
    try {
      const next = await action();
      setRoot(next);
      if (next) await reloadSessions();
      else {
        setSessions([]);
        selectSession(null);
      }
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not update folder access.');
    } finally {
      setLoading(false);
    }
  }, [reloadSessions, selectSession]);

  const refresh = useCallback(() => run(async () => {
    const state = await api.mimiWorkspace();
    return state.configured && state.read_enabled ? state.root ?? '' : '';
  }), [run]);

  const connect = useCallback((path: string) => run(async () => {
    const state = await api.configureMimiWorkspace({ path, confirm_read: true });
    setAllowActions(false);
    setApprovals([]);
    selectSession(null);
    return state.root ?? '';
  }), [run, selectSession]);

  const revoke = useCallback(() => run(async () => {
    setAllowActions(false);
    await api.revokeMimiWorkspace();
    setApprovals([]);
    selectSession(null);
    return '';
  }), [run, selectSession]);

  const deleteSession = useCallback((id: string) => run(async () => {
    await api.deleteMimiSession(id);
    setApprovals((current) => current.filter((approval) => approval.sessionID !== id));
    selectSession('');
    return root;
  }), [root, run, selectSession]);

  const sessionStarted = useCallback((id: string, selectionAtStart: number) => {
    startedHere.current.add(id);
    if (sessionSelectionRevision.current === selectionAtStart) selectSession(id);
    // The list is cosmetic here; a failure must not break the running answer.
    void reloadSessions().catch(() => undefined);
  }, [reloadSessions, selectSession]);

  const newSession = useCallback(() => selectSession(''), [selectSession]);
  // Several folder sessions may run at once. Keep each approval independent so
  // one completed run cannot hide another session's pending decision.
  const setApproval = useCallback((request: MimiApprovalRequest, sessionID: string) => {
    setApprovals((current) => [...current.filter((item) => item.request.approval_id !== request.approval_id), { request, sessionID }]);
  }, []);
  const clearApproval = useCallback((id: string) => {
    setApprovals((current) => current.filter((item) => item.request.approval_id !== id));
  }, []);
  const clearSessionApprovals = useCallback((id: string) => {
    setApprovals((current) => current.filter((item) => item.sessionID !== id));
  }, []);
  const approvalAnswered = clearApproval;


  // Folder mode stays as it was left, so asking in chat needs no setup again.
  useEffect(() => {
    try {
      localStorage.setItem(FOLDER_MODE_KEY, active ? 'on' : 'off');
    } catch {
      // The choice then lasts only for this page.
    }
  }, [active]);
  const restored = useRef(active);
  useEffect(() => {
    if (restored.current) void refresh();
  }, [refresh]);

  const toggle = useCallback(() => {
    setActive(!active);
    setAllowActions(false);
    setAllowCloud(false);
    // The grant may have changed elsewhere, so reload it each time.
    if (!active) void refresh();
  }, [active, refresh]);

  return {
    active, loading, root, error, allowCloud, setAllowCloud, allowActions, setAllowActions, approvals, setApproval, clearApproval, approvalAnswered, toggle, refresh, connect, revoke,
    sessions, transcript: active && root && loaded.id === sessionID ? loaded.turns : [], sessionID: sessionID ?? '', setSessionID: selectSession,
    sessionRevision, sessionStarted, newSession, deleteSession, clearSessionApprovals,
  };
}

export type MimiFolder = ReturnType<typeof useMimiFolder>;
