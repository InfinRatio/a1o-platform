import React from 'react';
import { Link, useSearchParams, useLocation, useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Archive, Bot, Folder, Menu, MessageSquarePlus, MoreHorizontal, PanelLeftClose, Pencil, Pin, Save, Search, Settings2, Trash2, Wrench } from 'lucide-react';

import ModelPicker, { filterModelIds, useModelCatalog } from '@/components/ModelPicker';
import { ModelAccess } from '@/components/ModelAccess';
import { API } from '@/helpers/api';
import { isChatImage, uploadSize } from '@/helpers/uploadLimits';
import { useUser } from '@/context/User';
import { renderQuota } from '@/helpers/render';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Textarea } from '@/components/ui/textarea';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import ChatMessageList, { type DisplayMessage } from './ChatMessageList';
import ChatComposer from './ChatComposer';
import ChatSettingsModal, { type ChatSettingsValue } from './ChatSettingsModal';
import ChatToolsModal from './ChatToolsModal';
import ChatPlayground from './ChatPlayground';
import SettlementDetails from './SettlementDetails';
import { waitForSettlement, type SettledUsage } from './settlementApi';
import { agentsApi, type AgentView } from '@/pages/Agents/agentsApi';
import { knowledgeApi, type KnowledgeLibrary } from '@/pages/Workspace/knowledgeApi';
import {
  chatApi,
  runTurn,
  type ChatBootstrap,
  type ChatEvent,
  type ChatFile,
  type ChatSession,
  type ChatSkill,
} from './chatApi';

function latestUser(messages: DisplayMessage[]) {
  for (let index = messages.length - 1; index >= 0; index--) {
    const message = messages[index];
    if (message.role === 'user' && message.id > 0) return message;
  }
}

const Chat = () => {
  const { t } = useTranslation();
  const { user } = useUser();
  const [searchParams, setSearchParams] = useSearchParams();
  const location = useLocation();
  const navigate = useNavigate();
  const [sidebarOpen, setSidebarOpen] = React.useState(false);
  const [sidebarCollapsed, setSidebarCollapsed] = React.useState(false);
  const [searchText, setSearchText] = React.useState('');
  const [searchRows, setSearchRows] = React.useState<ChatSession[] | null>();
  const [archiveView, setArchiveView] = React.useState(false);
  const [projectFilter, setProjectFilter] = React.useState('');
  const [projectTarget, setProjectTarget] = React.useState<ChatSession | null>(null);
  const [projectName, setProjectName] = React.useState('');
  const [editMessage, setEditMessage] = React.useState<DisplayMessage | null>(null);
  const [editedContent, setEditedContent] = React.useState('');
  const [uploading, setUploading] = React.useState(false);
  const uploadingRef = React.useRef(false);
  const { result: modelCatalog } = useModelCatalog();

  const [sessions, setSessions] = React.useState<ChatSession[]>([]);
  const [activeSession, setActiveSession] = React.useState<ChatSession | null>(null);
  const [agents, setAgents] = React.useState<AgentView[]>([]);
  const [messages, setMessages] = React.useState<DisplayMessage[]>([]);
  const [input, setInput] = React.useState('');
  React.useEffect(() => {
    const draft = (location.state as { studioDraft?: unknown } | null)?.studioDraft;
    if (typeof draft === 'string') {
      setInput(draft);
      void navigate(location.pathname + location.search, { replace: true, state: null });
    }
  }, [location.state, location.pathname, location.search, navigate]);

  const [files, setFiles] = React.useState<ChatFile[]>([]);
  const [libraries, setLibraries] = React.useState<KnowledgeLibrary[]>([]);
  const [libraryListFailed, setLibraryListFailed] = React.useState(false);
  const [settingLibrary, setSettingLibrary] = React.useState(false);
  const [selectedFileIds, setSelectedFileIds] = React.useState<number[]>([]);
  const [skills, setSkills] = React.useState<ChatSkill[]>([]);
  const [selectedSkillIds, setSelectedSkillIds] = React.useState<number[]>([]);
  const [pinnedSkills, setPinnedSkills] = React.useState<{ sessionId: number; ids: number[] }>();
  const [rawModels, setModels] = React.useState<string[]>([]);
  const models = React.useMemo(() => filterModelIds(rawModels, modelCatalog, 'chat'), [rawModels, modelCatalog]);
  const prices = React.useMemo(() => Object.fromEntries((modelCatalog?.models ?? []).filter(m => m.usable && m.price).map(m => [m.name, m.price!])), [modelCatalog]);
  const [creatingSession, setCreatingSession] = React.useState(false);
  const [modelState, setModelState] = React.useState<'loading' | 'ready' | 'error'>('loading');
  const reloadModels = React.useCallback(() => {
    setModelState('loading');
    void chatApi.listModels().then(rows => {
      setModels((rows ?? []).filter(Boolean));
      setModelState('ready');
    }).catch(() => setModelState('error'));
  }, []);
  // The model for the next created session; existing sessions carry their
  // own model, which the header picker rewrites directly.
  const [defaultModel, setDefaultModel] = React.useState('');
  const [bootstrap, setBootstrap] = React.useState<ChatBootstrap | null>(null);
  const [streaming, setStreaming] = React.useState(false);
  const [streamError, setStreamError] = React.useState('');
  const [turnFailed, setTurnFailed] = React.useState(false);
  const [settingsOpen, setSettingsOpen] = React.useState(false);
  const [saveAgentOpen, setSaveAgentOpen] = React.useState(false);
  const [saveAgentName, setSaveAgentName] = React.useState('');
  const [saveAgentDesc, setSaveAgentDesc] = React.useState('');
  const [savingAgent, setSavingAgent] = React.useState(false);
  const [toolsOpen, setToolsOpen] = React.useState(false);
  const [renameTarget, setRenameTarget] = React.useState<ChatSession | null>(null);
  const [renameValue, setRenameValue] = React.useState('');
  const [deleteTarget, setDeleteTarget] = React.useState<ChatSession | null>(null);
  const [quota, setQuota] = React.useState(Number(user?.quota) || 0);
  const [turnSettlement, setTurnSettlement] = React.useState<{
    sessionId: number;
    runId: number;
    state: 'pending' | 'unavailable' | 'settled';
    usage?: SettledUsage;
  }>();
  const [branching, setBranching] = React.useState(false);
  const [confirmBranch, setConfirmBranch] = React.useState(false);
  const abortRef = React.useRef<AbortController | null>(null);
  const settlementRef = React.useRef<AbortController | null>(null);
  const quotaRequest = React.useRef(0);
  const creating = React.useRef(false);
  const activeSessionRef = React.useRef(0);
  const lastUser = latestUser(messages);
  React.useEffect(() => () => {
    abortRef.current?.abort();
    settlementRef.current?.abort();
  }, []);

  // Chat spends the same balance as the API, so show it where the user is
  // rather than making them open a separate page to find out.
  const loadQuota = React.useCallback(async () => {
    const request = ++quotaRequest.current;
    try {
      const res = await API.get('/api/user/self');
      const { success, data } = res.data;
      if (request === quotaRequest.current && success && data) {
        setQuota(data.quota ?? 0);
      }
    } catch {
      // the interceptor toasts the error
    }
  }, []);

  React.useEffect(() => { void loadQuota(); }, [loadQuota]);

  const reloadLibraries = React.useCallback(() => {
    setLibraryListFailed(false);
    void knowledgeApi.list().then(setLibraries).catch(() => setLibraryListFailed(true));
  }, []);

  const reloadSessions = React.useCallback(async () => {
    try {
      setSessions((await chatApi.listSessions()) ?? []);
    } catch {
      // chatApi toasts the error
    }
  }, []);

  React.useEffect(() => {
    const query = searchText.trim();
    if (!query) { setSearchRows(undefined); return; }
    setSearchRows(undefined);
    const request = new AbortController();
    const timer = setTimeout(() => {
      chatApi.listSessions(query, request.signal).then((rows) => {
        if (!request.signal.aborted) setSearchRows(rows ?? []);
      }).catch(() => { if (!request.signal.aborted) setSearchRows(null); });
    }, 250);
    return () => { clearTimeout(timer); request.abort(); };
  }, [searchText, sessions]);

  const loadMessages = React.useCallback(async (sessionId: number) => {
    const rows = await chatApi.listMessages(sessionId);
    return rows.map((row) => ({
      id: row.id,
      role: row.role,
      content: row.content,
      sources: row.sources,
      fileIds: (() => { try { const parts = JSON.parse(row.parts || '[]') as { file_id?: number }[]; return parts.flatMap(part => part.file_id ? [part.file_id] : []); } catch { return []; } })(),
      toolResult:
        row.role === 'tool'
          ? { id: row.tool_call_id || '', name: row.name || '', content: row.content, isError: false }
          : undefined,
    }));
  }, []);

  const openSession = React.useCallback(
    async (session: ChatSession) => {
      if (abortRef.current || creating.current || uploadingRef.current) return;
      setSidebarOpen(false);
      activeSessionRef.current = session.id;
      setActiveSession(session);
      setMessages([]);
      setSelectedSkillIds(session.skill_ids || []);
      setSelectedFileIds([]);
      setStreamError('');
      setTurnFailed(false);
      try {
        const rows = await loadMessages(session.id);
        if (activeSessionRef.current === session.id) setMessages(rows);
      } catch {
        // chatApi toasts the error
      }
    },
    [loadMessages]
  );

  React.useEffect(() => {
    reloadSessions();
    chatApi
      .bootstrap()
      .then(setBootstrap)
      .catch(() => undefined);
    chatApi
      .listFiles()
      .then(setFiles)
      .catch(() => undefined);
    reloadLibraries();
    chatApi
      .listSkills()
      .then(setSkills)
      .catch(() => undefined);
    reloadModels();
    agentsApi
      .listPlaza()
      .then((data) => setAgents([...(data.builtin || []), ...(data.mine || [])]))
      .catch(() => undefined);
  }, [reloadLibraries, reloadSessions, reloadModels]);

  // Deep link from the agent plaza: /chat?agent=<id> creates a session
  // pinned to the agent's latest immutable version, then clears the query.
  const agentParam = searchParams.get('agent');
  React.useEffect(() => {
    if (!agentParam || modelState !== 'ready' || !models.length || modelCatalog === undefined) return;
    let cancelled = false;
    agentsApi
      .getDetail(Number(agentParam))
      .then(async (agent) => {
        if (cancelled) return;
        const fallback = models.includes(defaultModel) ? defaultModel : models[0];
        const session = await chatApi.createSession({
          model: agent.spec?.model && models.includes(agent.spec.model) ? agent.spec.model : fallback,
          agent_version_id: agent.latest.id,
        });
        if (cancelled) return;
        setSearchParams({ session: String(session.id) }, { replace: true });
        await reloadSessions();
        activeSessionRef.current = session.id;
        setActiveSession(session);
        setMessages([]);
        setSelectedSkillIds(session.skill_ids || []);
        setSelectedFileIds([]);
      })
      .catch(() => {
        if (!cancelled) setSearchParams({}, { replace: true });
      });
    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [agentParam, modelState, modelCatalog, models]);

  // Deep link from the workspace history: /chat?session=<id> opens it.
  const sessionParam = searchParams.get('session');
  React.useEffect(() => {
    if (!sessionParam || sessions.length === 0) return;
    const target = sessions.find((item) => item.id === Number(sessionParam));
    if (target) {
      if (activeSessionRef.current !== target.id) void openSession(target);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [sessionParam, sessions]);

  const createSession = React.useCallback(async (attachmentId?: number) => {
    if (abortRef.current || creating.current || uploadingRef.current || !models.length || modelCatalog === undefined) return false;
    setSidebarOpen(false);
    creating.current = true;
    setCreatingSession(true);
    const fallback = models.includes(defaultModel) ? defaultModel : models[0];
    try {
      const session = await chatApi.createSession({ model: fallback });
      await reloadSessions();
      activeSessionRef.current = session.id;
      setActiveSession(session);
      setStreamError('');
      setMessages([]);
      if (activeSession || attachmentId) {
        setSelectedSkillIds([]);
        setSelectedFileIds(attachmentId ? [attachmentId] : []);
      }
      setSearchParams({ session: String(session.id) }, { replace: true });
      return session;
    } catch {
      return false;
    } finally {
      creating.current = false;
      setCreatingSession(false);
    }
  }, [activeSession, defaultModel, models, reloadSessions, setSearchParams, modelCatalog]);

  const attachmentParam = Number(searchParams.get('attachment'));
  const openedAttachment = React.useRef(0);
  React.useEffect(() => {
    if (!attachmentParam || openedAttachment.current === attachmentParam || !models.length || modelCatalog === undefined ||
      !files.some((file) => file.id === attachmentParam)) return;
    openedAttachment.current = attachmentParam;
    void createSession(attachmentParam).then((created) => {
      if (created) {
        setSearchParams((previous) => {
          const next = new URLSearchParams(previous);
          next.delete('attachment');
          return next;
        }, { replace: true });
      }
    });
  }, [attachmentParam, files, models, createSession, setSearchParams, modelCatalog]);

  const toggleFile = (id: number) => {
    setSelectedFileIds((current) =>
      current.includes(id) ? current.filter((item) => item !== id) : [...current, id]
    );
  };

  const toggleSkill = (id: number) => {
    setSelectedSkillIds((current) =>
      current.includes(id) ? current.filter((item) => item !== id) : [...current, id]
    );
  };

  const uploadFiles = async (incoming: File[]) => {
    if (uploadingRef.current || abortRef.current || creating.current) return;
    uploadingRef.current = true;
    setUploading(true);
    setStreamError('');
    const fileLimit = bootstrap?.max_file_bytes ?? 20 * 1024 * 1024;
    const textLimit = bootstrap?.max_text_file_bytes ?? 256 * 1024;
    const failures: string[] = [];
    // Upload sequentially: one rejected file shouldn't drop the other valid
    // selections, and the send button remains disabled until all are ready.
    try {
      for (const file of incoming) {
        try {
          if (file.size > fileLimit) throw new Error(t('studio.errors.fileLimit', { limit: uploadSize(fileLimit) }));
          const extractable = /\.(pdf|docx|xlsx|pptx)$/i.test(file.name);
          if (!extractable && file.size > textLimit && !(await isChatImage(file)))
            throw new Error(t('studio.errors.textFileLimit', { limit: uploadSize(textLimit) }));
          const stored = await chatApi.uploadFile(file);
          setFiles((current) => [stored, ...current]);
          setSelectedFileIds((current) => [...current, stored.id]);
        } catch (error) {
          failures.push(file.name + ': ' + (error instanceof Error ? error.message : t('studio.errors.uploadRead')));
        }
      }
      if (failures.length) setStreamError(failures.join('\n'));
    } finally { uploadingRef.current = false; setUploading(false); }
  };

  const saveSettings = async (value: ChatSettingsValue) => {
    if (!activeSession) return;
    // The update endpoint validates the full payload, so submit the merged
    // session rather than a sparse patch.
    const updated = await chatApi.updateSession(activeSession.id, {
      ...activeSession,
      ...value,
    });
    setActiveSession(updated);
    setSelectedSkillIds(value.skill_ids);
    await reloadSessions();
  };

  const loadTurnSettlement = async (sessionId: number, runId: number, signal: AbortSignal) => {
    setTurnSettlement({ sessionId, runId, state: 'pending' });
    const usage = await waitForSettlement(
      `/api/chat/sessions/${sessionId}/runs/${runId}/settlement`, signal, 202,
    ).catch(() => undefined);
    if (signal.aborted) return;
    if (usage === undefined) {
      setTurnSettlement({ sessionId, runId, state: 'unavailable' });
      return;
    }
    setTurnSettlement(usage ? { sessionId, runId, state: 'settled', usage } : undefined);
    await loadQuota();
  };

  const streamTurn = async (
    sessionId: number, content: string, fileIds: number[],
    options: { previousUserId?: number; retryMessageId?: number; skillIds: number[] },
  ) => {
    const { previousUserId, retryMessageId, skillIds } = options;
    setStreaming(true);
    setStreamError('');
    setTurnFailed(false);
    setTurnSettlement(undefined);
    settlementRef.current?.abort();
    const controller = new AbortController();
    const settlement = new AbortController();
    abortRef.current = controller;
    settlementRef.current = settlement;
    let failed = false;
    let runId: number | undefined;
    try {
      await runTurn(sessionId, content, fileIds, skillIds, handleEvent, controller.signal, retryMessageId, (id) => {
        runId = id;
      });
    } catch (error) {
      if (!controller.signal.aborted) {
        failed = true;
        setTurnFailed(true);
        setStreamError(error instanceof Error ? error.message : t('chat.requestFailed'));
      }
    }
    if (settlement.signal.aborted) return;
    if (runId) void loadTurnSettlement(sessionId, runId, settlement.signal);
    else void loadQuota();
    try {
      const rows = await loadMessages(sessionId);
      if (activeSessionRef.current === sessionId) {
        setMessages(rows);
        const latest = latestUser(rows);
        if (failed && !retryMessageId && latest?.id === previousUserId) {
          setTurnFailed(false);
          setInput((draft) => draft || content);
          setSelectedFileIds((draft) => draft.length ? draft : fileIds);
        }
      }
    } catch {
      // Preserve the visible answer when the follow-up history read fails.
      setMessages((current) => current.map((message) => message.streaming ? { ...message, streaming: false } : message));
    }
    setStreaming(false);
    abortRef.current = null;
    void reloadSessions();
    void chatApi.listSkills().then(setSkills).catch(() => undefined);
  };

  const send = async () => {
    if (abortRef.current || branching || settingLibrary || creating.current || uploadingRef.current) return;
    const content = input.trim();
    if (!content && selectedFileIds.length === 0) return;
    const target = activeSession || await createSession();
    if (!target) return;
    const attachments = selectedFileIds
      .map((id) => files.find((file) => file.id === id))
      .filter((file): file is ChatFile => !!file);
    setMessages((current) => [...current, {
      id: -Date.now(), role: 'user', content,
      attachments: attachments.map((file) => ({ id: file.id, name: file.name, kind: file.kind })),
    }]);
    setInput('');
    setSelectedFileIds([]);
    await streamTurn(target.id, content, selectedFileIds, {
      previousUserId: lastUser?.id,
      skillIds: selectedSkillIds,
    });
  };

  const regenerate = async () => {
    const branchFrom = editMessage || lastUser;
    if (!activeSession || !branchFrom || abortRef.current || branching || uploadingRef.current) return;
    if (editMessage && !editedContent.trim()) return;
    setBranching(true);
    setStreamError('');
    try {
      const baseTitle = [...(activeSession.title || t('chat.untitled'))].slice(0, 45).join('');
      const result = await chatApi.branch(activeSession.id, branchFrom.id, t('chat.branchTitle', { title: baseTitle }), editMessage ? editedContent.trim() : undefined);
      activeSessionRef.current = result.session.id;
      setActiveSession(result.session);
      setSelectedFileIds([]);
      setMessages([]);
      try { setMessages(await loadMessages(result.session.id)); } catch { /* Branch exists; stream reloads history. */ }
      setEditMessage(null);
      setSearchParams({ session: String(result.session.id) }, { replace: true });
      setConfirmBranch(false);
      await streamTurn(result.session.id, '', [], { retryMessageId: result.message_id, skillIds: selectedSkillIds });
    } catch (error) {
      setConfirmBranch(false);
      setEditMessage(null);
      setStreamError(error instanceof Error ? error.message : t('chat.requestFailed'));
    } finally {
      setBranching(false);
    }
  };

  const selectLibrary = async (libraryId: number) => {
    if (!activeSession || settingLibrary || streaming) return;
    const sessionId = activeSession.id;
    setSettingLibrary(true);
    setStreamError('');
    try {
      await knowledgeApi.selectForChat(sessionId, libraryId);
      const applyLibrary = (session: ChatSession) => session.id === sessionId
        ? { ...session, knowledge_library_id: libraryId }
        : session;
      setActiveSession((current) => current ? applyLibrary(current) : current);
      setSessions((current) => current.map(applyLibrary));
    } catch (error) {
      setStreamError(error instanceof Error ? error.message : String(error));
    } finally {
      setSettingLibrary(false);
    }
  };

  const handleEvent = (event: ChatEvent) => {
    const payload = event.payload || {};
    if (event.type === 'run.failed') {
      console.error('Chat run failed', event.run_id);
      setTurnFailed(true);
      setStreamError(t('chat.requestFailed'));
    }
    setMessages((current) => {
      const next = [...current];
      const last = next[next.length - 1];
      switch (event.type) {
        case 'message.started':
          next.push({
            id: payload.message_id || -Date.now(),
            role: 'assistant',
            content: '',
            streaming: true,
          });
          break;
        case 'response.output_text.delta':
          if (last && last.role === 'assistant' && last.streaming) {
            next[next.length - 1] = { ...last, content: last.content + (payload.delta || '') };
          }
          break;
        case 'tool.called':
          if (last && last.role === 'assistant') {
            next[next.length - 1] = {
              ...last,
              streaming: false,
              toolCalls: [
                ...(last.toolCalls || []),
                {
                  id: payload.tool_call_id || '',
                  name: payload.name || '',
                  arguments: payload.arguments || '',
                },
              ],
            };
          }
          break;
        case 'tool.result':
          next.push({
            id: -(Date.now() + next.length),
            role: 'tool',
            content: payload.content || '',
            toolResult: {
              id: payload.tool_call_id || '',
              name: payload.name || '',
              content: payload.content || '',
              isError: !!payload.is_error,
            },
          });
          break;
        case 'context.compacted':
          next.push({
            id: -(Date.now() + next.length),
            role: 'assistant',
            content: '',
            compacted: true,
          });
          break;
        case 'run.failed':
          if (last && last.role === 'assistant') {
            next[next.length - 1] = { ...last, streaming: false };
          }
          break;
        case 'run.completed':
          if (last && last.role === 'assistant') {
            next[next.length - 1] = { ...last, streaming: false };
          }
          break;
        default:
          break;
      }
      return next;
    });
  };

  const changeModel = async (model: string) => {
    if (!model || streaming || uploadingRef.current || branching) return;
    if (!activeSession) {
      setDefaultModel(model);
      return;
    }
    try {
      // The turn runner reads the session model fresh from the database, so
      // rewriting it here takes effect on the very next message.
      const updated = await chatApi.updateSession(activeSession.id, {
        ...activeSession,
        model,
      });
      setActiveSession(updated);
      await reloadSessions();
    } catch {
      // chatApi toasts the error
    }
  };

  const stop = () => {
    abortRef.current?.abort();
  };

  // The pinned agent's frozen version id resolves through the plaza list;
  // sessions bound to an older version simply show no badge.
  const activeAgent = activeSession?.agent_version_id
    ? agents.find((agent) => agent.latest?.id === activeSession.agent_version_id)
    : undefined;
  const lookupPinnedSkills = !activeAgent && activeSession?.agent_version_id ? activeSession.id : undefined;
  React.useEffect(() => {
    if (!lookupPinnedSkills) return;
    let cancelled = false;
    void chatApi.getSession(lookupPinnedSkills).then(
      (session) => {
        if (!cancelled && session.agent_skill_ids !== undefined) {
          setPinnedSkills({ sessionId: session.id, ids: session.agent_skill_ids ?? [] });
        }
      },
      () => { /* The server still validates the scope on each turn. */ },
    );
    return () => { cancelled = true; };
  }, [lookupPinnedSkills]);
  const fetchedIds = pinnedSkills?.sessionId === activeSession?.id ? pinnedSkills?.ids : undefined;
  const boundSkillIds = activeAgent?.spec?.skill_ids ?? fetchedIds ?? activeSession?.skill_ids ?? [];
  const sessionSkills = activeSession?.agent_version_id
    ? skills.filter((skill) => boundSkillIds.includes(skill.id))
    : skills;
  const emptyHint =
    activeAgent?.spec?.opening_hint || t('chat.emptyHint');

  const rename = async () => {
    if (!renameTarget) return;
    try {
      await chatApi.updateSession(renameTarget.id, {
        ...renameTarget,
        title: renameValue,
        skill_ids: renameTarget.skill_ids || [],
      });
      await reloadSessions();
      if (activeSession?.id === renameTarget.id) {
        setActiveSession({ ...activeSession, title: renameValue });
      }
    } catch {
      // chatApi toasts the error
    }
    setRenameTarget(null);
  };

  const removeSession = async () => {
    if (!deleteTarget) return;
    try {
      await chatApi.deleteSession(deleteTarget.id);
      if (activeSession?.id === deleteTarget.id) {
        activeSessionRef.current = 0;
        setSearchParams({}, { replace: true });
        setActiveSession(null);
        setMessages([]);
      }
      await reloadSessions();
    } catch {
      // chatApi toasts the error
    }
    setDeleteTarget(null);
  };

  // Save the active session's settings as a reusable personal agent draft
  // (P2a): model, system prompt, sampling, skills and sandbox carry over;
  // the agent starts as chat-only and version 1.
  const saveSessionAsAgent = async () => {
    if (!activeSession || savingAgent) return;
    setSavingAgent(true);
    try {
      await agentsApi.create({
        name: saveAgentName.trim() || activeSession.title || t('chat.saveAgentDefaultName'),
        description: saveAgentDesc.trim(),
        instructions: activeSession.system_prompt || '',
        model: activeSession.model,
        temperature: activeSession.temperature,
        top_p: activeSession.top_p,
        max_tokens: activeSession.max_tokens,
        skill_ids: selectedSkillIds,
        file_ids: [],
        sandbox_enabled: activeSession.sandbox_enabled,
        modes: ['chat'],
        opening_hint: '',
      });
      setSaveAgentOpen(false);
      setSaveAgentName('');
      setSaveAgentDesc('');
    } catch {
      // toast already surfaced by the client helper
    } finally {
      setSavingAgent(false);
    }
  };

  const organize = async (session: ChatSession, organization: Pick<Partial<ChatSession>, 'pinned' | 'archived' | 'project'>) => {
    try {
      const updated = await chatApi.organizeSession(session.id, organization);
      setSessions(current => current.map(s => s.id === session.id ? updated : s));
      setActiveSession(current => current?.id === session.id ? updated : current);
    } catch { /* The request already surfaces its failure. */ }
  };
  const allProjects = [...new Set(sessions.map(s => s.project).filter((value): value is string => !!value))].sort();
  const filteredSessions = (searchText.trim() ? searchRows ?? [] : sessions)
    .filter(session => Boolean(session.archived) === archiveView && (!projectFilter || projectFilter === session.project))
    .sort((a, b) => Number(!!b.pinned) - Number(!!a.pinned) || b.updated_time - a.updated_time);
  const activeModel = activeSession?.model || (models.includes(defaultModel) ? defaultModel : models[0]) || '';
  const price = prices[activeModel];
  const displayMessages = React.useMemo(() => messages.map(message => message.fileIds?.length ? {
    ...message, attachments: message.fileIds.map(id => {
      const file = files.find(item => item.id === id);
      return {id, name: file?.name ?? ('#' + id), kind: file?.kind ?? 'text'} as const;
    }),
  } : message), [messages, files]);

  const sidebar = (
    <>
      <div className='space-y-2 p-2.5'>
        <Button className='w-full' disabled={!models.length || modelCatalog === undefined || streaming || uploading || branching} onClick={() => { void createSession(); }}>
          <MessageSquarePlus /> {t('chat.newChat')}
        </Button>
        <div className='relative'>
          <Search className='absolute start-2.5 top-2.5 size-4 text-muted-foreground' />
          <Input className='ps-8' maxLength={100} type='search' value={searchText} onChange={(event) => setSearchText(event.target.value)} placeholder={t('chat.searchHistory')} aria-label={t('chat.searchHistory')} />
        </div>
        <div className='flex gap-1'>
          <Button size='sm' className='flex-1' variant={archiveView ? 'outline' : 'secondary'} onClick={() => setArchiveView(false)}>{t('chat.activeHistory')}</Button>
          <Button size='sm' className='flex-1' variant={archiveView ? 'secondary' : 'outline'} onClick={() => setArchiveView(true)}><Archive /> {t('chat.archiveHistory')}</Button>
        </div>
        {!!allProjects.length && <select className='w-full min-w-0 rounded-md border bg-background px-2 py-1 text-sm' aria-label={t('chat.projects')} value={projectFilter} onChange={event => setProjectFilter(event.target.value)}>
          <option value=''>{t('chat.allProjects')}</option>
          {allProjects.map(project => <option key={project} value={project}>{project}</option>)}
        </select>}
      </div>
      <div className='min-h-0 flex-1 overflow-y-auto px-2'>
        {searchText.trim() && searchRows === undefined && <p className='text-muted-foreground p-2 text-xs' role='status'>{t('studio.list.loading')}</p>}
        {searchText.trim() && searchRows === null && <p className='text-destructive p-2 text-xs' role='alert'>{t('studio.list.failed')}</p>}
        {filteredSessions.length === 0 && (!searchText.trim() || Array.isArray(searchRows)) && <p className='text-muted-foreground p-2 text-xs'>{t('chat.noHistory')}</p>}
        {filteredSessions.map(session => (
          <div key={session.id} className={'mb-0.5 flex min-w-0 items-center rounded-md text-sm ' + (activeSession?.id === session.id ? 'bg-accent' : 'hover:bg-accent/60')}>
            <button type='button' className='min-w-0 flex-1 px-2 py-2 text-start' disabled={streaming || branching || uploading}
              aria-current={activeSession?.id === session.id ? 'page' : undefined}
              onClick={() => { setSearchParams({ session: String(session.id) }, { replace: true }); void openSession(session); }}>
              <span className='flex min-w-0 items-center gap-1'>
                {session.pinned && <Pin className='size-3 shrink-0' />}
                <span className='truncate'>{session.title || t('chat.untitled')}</span>
              </span>
              {session.project && <span className='text-muted-foreground block truncate text-xs'>{session.project}</span>}
            </button>
            <DropdownMenu>
              <DropdownMenuTrigger asChild><Button variant='ghost' size='icon-sm' className='shrink-0' aria-label={t('chat.sessionActions')} disabled={streaming || branching || uploading}><MoreHorizontal /></Button></DropdownMenuTrigger>
              <DropdownMenuContent align='end'>
                <DropdownMenuItem onClick={() => { setRenameTarget(session); setRenameValue(session.title); }}><Pencil /> {t('chat.rename')}</DropdownMenuItem>
                <DropdownMenuItem onClick={() => void organize(session, { pinned: !session.pinned })}><Pin /> {t(session.pinned ? 'chat.unpin' : 'chat.pin')}</DropdownMenuItem>
                <DropdownMenuItem onClick={() => void organize(session, { archived: !session.archived })}><Archive /> {t(session.archived ? 'chat.unarchive' : 'chat.archive')}</DropdownMenuItem>
                <DropdownMenuItem onClick={() => { setProjectTarget(session); setProjectName(session.project ?? ''); }}><Folder /> {t('chat.setProject')}</DropdownMenuItem>
                <DropdownMenuItem variant='destructive' onClick={() => setDeleteTarget(session)}><Trash2 /> {t('chat.delete')}</DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        ))}
      </div>
      <div className='text-muted-foreground flex items-center justify-between border-t px-3 py-2 text-xs'><span>{t('chat.balance')}</span><span>{renderQuota(quota, t)}</span></div>
      <div className='flex gap-1.5 border-t p-2.5'>
        <Button variant='outline' size='sm' className='flex-1' onClick={() => { setSidebarOpen(false); setToolsOpen(true); }}><Wrench /> {t('chat.toolsManager')}</Button>
        <Button variant='outline' size='icon-sm' disabled={!activeSession} onClick={() => { setSidebarOpen(false); setSaveAgentName(activeSession?.title || ''); setSaveAgentDesc(''); setSaveAgentOpen(true); }} title={t('chat.saveAgent')} aria-label={t('chat.saveAgent')}><Save /></Button>
        <Button variant='outline' size='icon-sm' disabled={!activeSession || streaming} onClick={() => { setSidebarOpen(false); setSettingsOpen(true); }} title={t('chat.settings')} aria-label={t('chat.settings')}><Settings2 /></Button>
      </div>
    </>
  );

  return (
    <div className='mx-auto w-full max-w-7xl px-1 py-1 sm:px-4 sm:py-4'>
      <div className='flex h-[calc(100dvh-6.25rem)] min-h-[240px] overflow-hidden rounded-xl border sm:h-[calc(100dvh-7rem)]'>
        {!sidebarCollapsed && <aside className='hidden w-64 shrink-0 flex-col border-e bg-muted/40 md:flex'>{sidebar}</aside>}
        <Dialog open={sidebarOpen} onOpenChange={setSidebarOpen}>
          <DialogContent className='max-h-[90dvh] h-[min(90dvh,42rem)] flex flex-col gap-0 overflow-hidden p-2 pt-10 sm:max-w-sm'>
            <DialogTitle className='sr-only'>{t('chat.history')}</DialogTitle>
            <DialogDescription className='sr-only'>{t('chat.searchHistory')}</DialogDescription>
            {sidebar}
          </DialogContent>
        </Dialog>
        <div className='flex min-w-0 flex-1 flex-col'>
          <div className='flex flex-wrap items-center justify-between gap-2 border-b px-2 sm:px-4 py-2'>
            <div className='flex min-w-0 items-center gap-2'>
              <Button variant='ghost' size='icon' className='size-9 md:hidden' title={t('chat.history')} aria-label={t('chat.history')} onClick={() => setSidebarOpen(true)}><Menu /></Button>
              <Button variant='ghost' size='icon-sm' className='hidden md:inline-flex' title={t('chat.history')} aria-label={t('chat.history')} aria-expanded={!sidebarCollapsed} onClick={() => setSidebarCollapsed(value => !value)}>{sidebarCollapsed ? <Menu /> : <PanelLeftClose />}</Button>
              <strong className='truncate text-sm'>{activeSession?.title || t('chat.title')}</strong>
              {activeAgent && (
                <Badge variant='secondary' className='gap-1'>
                  <Bot className='size-3' />
                  {activeAgent.name}
                </Badge>
              )}
            </div>
            <div className='flex min-w-0 items-center gap-2'>
              <ChatPlayground
                onSettled={loadQuota}
                models={models}
                currentModel={activeSession?.model || defaultModel}
                session={activeSession}
                input={input}
              />
              <ModelPicker value={activeModel} onValueChange={changeModel} models={models} purpose='chat'
                disabled={!models.length || streaming || branching || uploading} placeholder={t('chat.model')} className='w-44 sm:w-64' />

            </div>
          </div>
          {modelState === 'error' && <Button variant='outline' onClick={reloadModels}>{t('studio.list.retry')}</Button>}
          {modelState === 'ready' && <ModelAccess empty={false} restricted={!models.length} quota={quota} />}
          {!activeSession ? (
            <div className='flex flex-1 flex-col items-center justify-center gap-5'>
              <h2 className='text-xl font-semibold'>{t('studio.home.chat.title')}</h2>
              <div className='flex flex-wrap justify-center gap-2'>
                <Button onClick={() => void createSession()} disabled={!models.length}><MessageSquarePlus />{t('chat.newChat')}</Button>
                <Button variant='outline' asChild><Link to='/workspace'>{t('studio.home.workspace.title')}</Link></Button>
                <Button variant='outline' asChild><Link to='/agents'>{t('studio.home.agent.title')}</Link></Button>
                <Button variant='outline' asChild><Link to='/work'>{t('studio.home.work.title')}</Link></Button>
              </div>
            </div>
          ) : <ChatMessageList key={activeSession.id} messages={displayMessages} emptyHint={emptyHint} onEdit={streaming || branching || uploading ? undefined : (message) => { setEditMessage(message); setEditedContent(message.content); setConfirmBranch(true); }} />}
          {turnSettlement && turnSettlement.sessionId === activeSession?.id && (
            <div className='text-muted-foreground flex flex-wrap items-center gap-x-3 px-4 py-1 text-xs' role='status'>
              {turnSettlement.usage ? <SettlementDetails usage={turnSettlement.usage} /> : (
                <span>{t(turnSettlement.state === 'pending' ? 'playground.checkingUsage' : 'playground.usageUnavailable')}</span>
              )}
              {turnSettlement.state === 'unavailable' && (
                <Button variant='ghost' size='sm' onClick={() => {
                  const settlement = new AbortController();
                  settlementRef.current?.abort();
                  settlementRef.current = settlement;
                  void loadTurnSettlement(turnSettlement.sessionId, turnSettlement.runId, settlement.signal);
                }}>{t('studio.list.retry')}</Button>
              )}
            </div>
          )}
          {streamError && (
            <div className='flex flex-wrap gap-3 px-4 py-2 text-sm text-destructive' role='alert'>
              {streamError}
              {turnFailed && <Link className='underline' to='/models'>{t('studio.home.models.title')}</Link>}
              {turnFailed && <Link className='underline' to='/account?tab=usage'>{t('studio.account.tabs.usage')}</Link>}
            </div>
          )}
          {activeSession && lastUser && !streaming && (
            <div className='px-4 py-1'>
              <Button variant='ghost' size='sm' disabled={branching || settingLibrary} onClick={() => { setEditMessage(null); setConfirmBranch(true); }}>
                {t(turnFailed ? 'chat.retryTurn' : 'chat.regenerate')}
              </Button>
            </div>
          )}
          {activeSession && (
            <div className='flex flex-wrap items-center gap-2 px-4 py-1 text-xs'>
              <Label htmlFor='chat-knowledge-library' className='text-xs'>{t('knowledge.title')}</Label>
              {libraryListFailed ? (
                <span className='inline-flex items-center gap-2' role='alert'>
                  {t('studio.list.failed')}
                  <Button variant='ghost' size='sm' onClick={reloadLibraries}>{t('studio.list.retry')}</Button>
                </span>
              ) : libraries.length > 0 ? (
                <Select
                  value={String(activeSession.knowledge_library_id || 0)}
                  onValueChange={(value) => { void selectLibrary(Number(value)); }}
                  disabled={streaming || settingLibrary}
                >
                  <SelectTrigger id='chat-knowledge-library' size='sm' className='max-w-full'>
                    <SelectValue placeholder={t('knowledge.noLibrary')} />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value='0'>{t('knowledge.noLibrary')}</SelectItem>
                    {libraries.map((library) => <SelectItem key={library.id} value={String(library.id)}>{library.name}</SelectItem>)}
                  </SelectContent>
                </Select>
              ) : (
                <Link to='/workspace' className='text-primary underline underline-offset-2'>{t('knowledge.manage')}</Link>
              )}
            </div>
          )}
          {!!price && !!input.trim() && <p className='text-muted-foreground px-3 py-1 text-xs' title={t('chat.estimateHint')}>
            {t('chat.estimateInput', { amount: renderQuota(Math.ceil(new TextEncoder().encode(input).length * price.input / 1_000_000), t, 6), output: renderQuota(Math.ceil((activeSession?.max_tokens || 4096) * price.output / 1_000_000), t, 6) })} · {t('chat.estimateHint')}
          </p>}
          <ChatComposer
            busy={creatingSession || uploading}
            disabled={!activeModel || !models.includes(activeModel) || modelCatalog === undefined || quota <= 0 || branching || settingLibrary}
            value={input}
            onChange={setInput}
            onSend={send}
            onStop={stop}
            streaming={streaming}
            files={files}
            selectedFileIds={selectedFileIds}
            onToggleFile={toggleFile}
            onUpload={uploadFiles}
            skills={sessionSkills}
            selectedSkillIds={selectedSkillIds}
            onToggleSkill={toggleSkill}
          />
        </div>
      </div>
      <Dialog open={confirmBranch} onOpenChange={(open) => { if (!branching) { setConfirmBranch(open); if (!open) setEditMessage(null); } }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t(editMessage ? 'chat.editMessage' : turnFailed ? 'chat.retryTurn' : 'chat.regenerate')}</DialogTitle>
            <DialogDescription>{t('chat.branchDescription')}</DialogDescription>
            {editMessage && <Textarea aria-label={t('chat.editMessage')} rows={6} value={editedContent} maxLength={32768} onChange={event => setEditedContent(event.target.value)} />}
          </DialogHeader>
          <DialogFooter>
            <Button variant='outline' disabled={branching} onClick={() => { setConfirmBranch(false); setEditMessage(null); }}>{t('chat.cancel')}</Button>
            <Button disabled={branching || !!editMessage && !editedContent.trim()} onClick={() => void regenerate()}>{t('chat.branchConfirm')}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <Dialog open={!!projectTarget} onOpenChange={open => { if (!open) setProjectTarget(null); }}>
        <DialogContent className='sm:max-w-sm'>
          <DialogHeader><DialogTitle>{t('chat.setProject')}</DialogTitle><DialogDescription>{t('chat.projectHint')}</DialogDescription></DialogHeader>
          <Input value={projectName} maxLength={63} onChange={event => setProjectName(event.target.value)} aria-label={t('chat.projects')} />
          <DialogFooter><Button variant='outline' onClick={() => setProjectTarget(null)}>{t('chat.cancel')}</Button>
            <Button onClick={() => { if (projectTarget) void organize(projectTarget, { project: projectName.trim() }); setProjectTarget(null); }}>{t('chat.save')}</Button></DialogFooter>
        </DialogContent>
      </Dialog>
      <ChatSettingsModal
        open={settingsOpen}
        onClose={() => setSettingsOpen(false)}
        session={activeSession}
        models={models}
        skills={sessionSkills}
        bootstrap={bootstrap}
        onSave={saveSettings}
      />
      <ChatToolsModal open={toolsOpen} onClose={() => setToolsOpen(false)} />
      <Dialog open={!!renameTarget} onOpenChange={(next) => (!next ? setRenameTarget(null) : undefined)}>
        <DialogContent className='sm:max-w-sm'>
          <DialogHeader>
            <DialogTitle>{t('chat.rename')}</DialogTitle>
          </DialogHeader>
          <Input value={renameValue} onChange={(event) => setRenameValue(event.target.value)} />
          <DialogFooter>
            <Button variant='outline' onClick={() => setRenameTarget(null)}>
              {t('chat.cancel')}
            </Button>
            <Button onClick={rename}>{t('chat.save')}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <Dialog open={!!deleteTarget} onOpenChange={(next) => (!next ? setDeleteTarget(null) : undefined)}>
        <DialogContent className='sm:max-w-sm'>
          <DialogHeader>
            <DialogTitle>{t('chat.deleteConfirm')}</DialogTitle>
            <DialogDescription>{t('studio.privacy.retentionChat')}</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant='outline' onClick={() => setDeleteTarget(null)}>
              {t('chat.cancel')}
            </Button>
            <Button variant='destructive' onClick={removeSession}>
              {t('chat.delete')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <Dialog open={saveAgentOpen} onOpenChange={setSaveAgentOpen}>
        <DialogContent className='sm:max-w-md'>
          <DialogHeader>
            <DialogTitle>{t('chat.saveAgentTitle')}</DialogTitle>
            <DialogDescription>{t('chat.saveAgentHint')}</DialogDescription>
          </DialogHeader>
          <div className='grid gap-4 py-2'>
            <div className='grid gap-2'>
              <Label htmlFor='save-agent-name'>{t('agents.nameLabel')}</Label>
              <Input
                id='save-agent-name'
                value={saveAgentName}
                onChange={(event) => setSaveAgentName(event.target.value)}
                placeholder={t('agents.namePlaceholder')}
              />
            </div>
            <div className='grid gap-2'>
              <Label htmlFor='save-agent-desc'>{t('agents.descLabel')}</Label>
              <Input
                id='save-agent-desc'
                value={saveAgentDesc}
                onChange={(event) => setSaveAgentDesc(event.target.value)}
                placeholder={t('agents.descPlaceholder')}
              />
            </div>
          </div>
          <DialogFooter>
            <Button variant='outline' onClick={() => setSaveAgentOpen(false)}>
              {t('chat.cancel')}
            </Button>
            <Button onClick={saveSessionAsAgent} disabled={savingAgent}>
              <Bot /> {t('chat.saveAgentSubmit')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
};

export default Chat;
