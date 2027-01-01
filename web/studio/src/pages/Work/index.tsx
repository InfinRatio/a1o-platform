import { ListError, ListLoading, ListPages, useStudioPage } from '@/components/StudioList';
import React, { useEffect, useRef, useState } from 'react';
import { useNavigate, useSearchParams, useLocation } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Bot, Paperclip, Plus, RefreshCw } from 'lucide-react';

import { getQuotaPerUnitRaw, formatStudioDate } from '@/helpers/render';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import ModelPicker, { filterModelIds, useModelCatalog } from '@/components/ModelPicker';
import { Textarea } from '@/components/ui/textarea';
import { agentsApi, type AgentView } from '@/pages/Agents/agentsApi';
import { chatApi, type ChatFile } from '@/pages/Chat/chatApi';
import { newIdempotencyKey, statusBadgeVariant, workApi } from './workApi';

// Work task list (R3): the minimal entry over /api/studio/tasks — creation
// queues a run, the detail page follows progress and collects results.
// R4: /work?agent=<id> deep links from the plaza and pins the agent version.
const Work: React.FC = () => {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const location = useLocation();
  const [continuingTask, setContinuingTask] = useState<number>();
  const [tokenBudget, setTokenBudget] = useState('');
  const [quotaBudget, setQuotaBudget] = useState('');
  const [uploading, setUploading] = useState(false);
  const [files, setFiles] = useState<ChatFile[]>([]);
  const [modelError, setModelError] = useState(false);
  const [uploadError, setUploadError] = useState('');
  const fileInput = useRef<HTMLInputElement>(null);
  const pendingRequest = useRef<{ payload: string; key: string } | null>(null);
  const tokenBudgetValue = Number(tokenBudget || 0);
  const quotaBudgetValue = Math.round(Number(quotaBudget || 0) * getQuotaPerUnitRaw());
  const budgetsValid = Number.isSafeInteger(tokenBudgetValue) && tokenBudgetValue >= 0 && tokenBudgetValue <= 1_000_000_000 &&
    Number.isFinite(Number(quotaBudget || 0)) && Number(quotaBudget || 0) >= 0 &&
    Number.isSafeInteger(quotaBudgetValue) && quotaBudgetValue >= 0 && quotaBudgetValue <= 1_000_000_000_000 &&
    (Number(quotaBudget || 0) === 0 || quotaBudgetValue > 0);

  const [createOpen, setCreateOpen] = useState(false);
  const [title, setTitle] = useState('');
  const [referenceImage, setReferenceImage] = useState<ChatFile>();
  const [goal, setGoal] = useState('');
  const [model, setModel] = useState('');
  const [rawModels, setModels] = useState<string[]>([]);
  const { result: modelCatalog } = useModelCatalog();
  const models = React.useMemo(() => filterModelIds(rawModels, modelCatalog, 'chat'), [rawModels, modelCatalog]);
  React.useEffect(() => {
    if (!createOpen || modelCatalog === undefined || models.length === 0) return;
    setModel(current => models.includes(current) ? current : models[0] || '');
  }, [createOpen, models, modelCatalog]);
  const [boundAgent, setBoundAgent] = useState<AgentView | null>(null);
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    const state = location.state as { studioDraft?: unknown; continueTaskId?: unknown; continueModel?: unknown } | null;
    if (typeof state?.studioDraft === 'string') { setGoal(state.studioDraft); setCreateOpen(true); }
    if (typeof state?.continueTaskId === 'number' && state.continueTaskId > 0) {
      setContinuingTask(state.continueTaskId);
      if (typeof state.continueModel === 'string') setModel(state.continueModel);
      setCreateOpen(true);
    }
    if (state) void navigate(location.pathname + location.search, { replace: true, state: null });
  }, [location.state, location.pathname, location.search, navigate]);

  const taskList = useStudioPage(workApi.listTasks);
  const tasks = taskList.items;

  // Deep link from the agent plaza: prefill the create dialog with the
  // agent's frozen model and pin its latest version on the created run.
  const agentParam = searchParams.get('agent');
  useEffect(() => {
    if (!agentParam) return;
    agentsApi
      .getDetail(Number(agentParam))
      .then((agent) => {
        setBoundAgent(agent);
        if (agent.spec?.model) setModel(agent.spec.model);
        setCreateOpen(true);
        setSearchParams({}, { replace: true });
      })
      .catch(() => setSearchParams({}, { replace: true }));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [agentParam]);

  const attachmentParam = Number(searchParams.get('attachment'));
  useEffect(() => {
    if (!attachmentParam) return;
    let cancelled = false;
    void chatApi.listFiles().then((files) => {
      if (cancelled) return;
      const image = files.find((file) => file.id === attachmentParam);
      if (image) {
        setReferenceImage(image);
        setCreateOpen(true);
      }
      setSearchParams((previous) => {
        const next = new URLSearchParams(previous);
        next.delete('attachment');
        return next;
      }, { replace: true });
    }).catch(() => undefined);
    return () => { cancelled = true; };
  }, [attachmentParam, setSearchParams]);

  useEffect(() => {
    if (!createOpen) return;
    setModelError(false);
    void chatApi.listFiles().then(setFiles).catch(() => undefined);
    workApi
      .listModels()
      .then((data) => {
        const list = data || [];
        setModels(list);

      })
      .catch(() => setModelError(true));
  }, [createOpen]);

  const submit = async () => {
    if (!goal.trim() || !models.includes(model) || modelCatalog === undefined || submitting || uploading || !budgetsValid) return;
    setSubmitting(true);
    try {
      const payload = {
        title: title.trim(),
        input: goal.trim(),
        model,
        agent_version_id: boundAgent?.latest.id,
        reference_file_id: referenceImage?.id,
        task_id: continuingTask,
        model_token_budget: tokenBudgetValue,
        model_quota_budget: quotaBudgetValue,
      };
      const signature = JSON.stringify(payload);
      if (pendingRequest.current?.payload !== signature) pendingRequest.current = { payload: signature, key: newIdempotencyKey() };
      const result = await workApi.createRun(payload, pendingRequest.current.key);
      pendingRequest.current = null;
      setCreateOpen(false);
      setTitle('');
      setGoal('');
      setReferenceImage(undefined);
      setBoundAgent(null);
      setContinuingTask(undefined);
      setTokenBudget('');
      setQuotaBudget('');
      navigate(`/work/${result.task?.id ?? result.run.task_id}`);
    } catch {
      // toast already surfaced
    } finally {
      setSubmitting(false);
    }
  };

  const uploadReference = async (file: File) => {
    if (uploading || submitting) return;
    setUploading(true);
    setUploadError('');
    try {
      const result = await chatApi.uploadFile(file);
      setFiles(current => [result, ...current]);
      setReferenceImage(result);
    } catch (error) { setUploadError(error instanceof Error ? error.message : t('studio.errors.uploadRead')); }
    finally { setUploading(false); }
  };

  return (
    <div className='mx-auto w-full max-w-6xl px-4 py-10'>
      <div className='mb-8 flex items-center justify-between'>
        <div>
          <h1 className='text-2xl font-semibold tracking-tight'>{t('work.title')}</h1>
          <p className='text-muted-foreground mt-1 text-sm'>{t('work.tagline')}</p>
        </div>
        <div className='flex items-center gap-2'>
          <Button variant='ghost' size='icon' onClick={taskList.reload} title={t('work.refresh')}>
            <RefreshCw />
          </Button>
          <Dialog open={createOpen} onOpenChange={setCreateOpen}>
            <DialogTrigger asChild>
              <Button size='sm'>
                <Plus /> {t('work.create')}
              </Button>
            </DialogTrigger>
            <DialogContent className='max-h-[90dvh] overflow-y-auto sm:max-w-lg'>
              <DialogHeader>
                <DialogTitle>{t(continuingTask ? 'work.continueTask' : 'work.create')}</DialogTitle>
                <DialogDescription>{t('work.createHint')}</DialogDescription>
              </DialogHeader>
              <div className='grid gap-4 py-2'>
                {boundAgent && (
                  <div className='flex items-center gap-2 rounded-md border px-3 py-2 text-sm'>
                    <Bot className='size-4' />
                    <span className='font-medium'>{boundAgent.name}</span>
                    <Badge variant='secondary'>v{boundAgent.current_version}</Badge>
                  </div>
                )}
                {!continuingTask && <div className='grid gap-2'>
                  <Label htmlFor='work-title'>{t('work.titleLabel')}</Label>
                  <Input
                    id='work-title'
                    value={title}
                    onChange={(event) => setTitle(event.target.value)}
                    placeholder={t('work.titlePlaceholder')}
                  />
                </div>}
                <div className='grid gap-2'>
                  {referenceImage && (
                    <div className='flex flex-wrap items-center gap-2'>
                      <Badge variant='secondary'>{referenceImage.name}</Badge>
                      <Button size='sm' variant='ghost' disabled={submitting} onClick={() => setReferenceImage(undefined)}>
                        {t('images.removeReference')}
                      </Button>
                    </div>
                  )}
                  <div className='flex flex-wrap gap-2 items-center'>
                    <input type='file' ref={fileInput} hidden accept='image/*,text/*,.txt,.md,.csv,.pdf,.docx,.xlsx,.pptx' disabled={uploading || submitting}
                      onChange={event => { if (event.target.files?.[0]) void uploadReference(event.target.files[0]); event.target.value = ''; }} />
                    <Button type='button' variant='outline' size='sm' disabled={uploading || submitting} onClick={() => fileInput.current?.click()}><Paperclip /> {t(uploading ? 'chat.uploading' : 'chat.attachFile')}</Button>
                    {!!files.length && <select className='min-w-0 max-w-full rounded-md border bg-background p-1 text-sm' aria-label={t('work.chooseReference')} value='' disabled={uploading || submitting}
                      onChange={event => setReferenceImage(files.find(file => file.id === Number(event.target.value)))}>
                      <option value=''>{t('work.chooseReference')}</option>
                      {files.map(file => <option key={file.id} value={file.id}>{file.name}</option>)}
                    </select>}
                  </div>
                  {!!uploadError && <p className='text-xs text-destructive' role='alert'>{uploadError}</p>}
                  <Label htmlFor='work-goal'>{t('work.goalLabel')}</Label>
                  <Textarea
                    id='work-goal'
                    value={goal}
                    onChange={(event) => setGoal(event.target.value)}
                    placeholder={t('work.goalPlaceholder')}
                    rows={5}
                  />
                </div>
                <div className='grid gap-2'>
                  <Label htmlFor='work-model'>{t('work.modelLabel')}</Label>
                  <ModelPicker id='work-model' value={model} onValueChange={setModel} models={models} purpose='chat' placeholder={t('work.modelPlaceholder')} />
                  {modelError && <p className='text-xs text-destructive' role='alert'>{t('studio.list.failed')}</p>}

                </div>
                <div className='grid gap-2'>
                  <Label htmlFor='work-token-budget'>{t('work.tokenBudget')}</Label>
                  <Input id='work-token-budget' type='number' inputMode='numeric' min={0} max={1000000000} step={1} placeholder='0' value={tokenBudget} onChange={event => setTokenBudget(event.target.value)} />
                  <Label htmlFor='work-quota-budget'>{t('work.quotaBudget')}</Label>
                  <Input id='work-quota-budget' type='number' inputMode='decimal' min={0} step='any' placeholder='0' value={quotaBudget} onChange={event => setQuotaBudget(event.target.value)} />
                  <p className='text-muted-foreground text-xs'>{t('work.budgetHint')}</p>
                </div>
              </div>
              <DialogFooter>
                <Button onClick={submit} disabled={!goal.trim() || !models.includes(model) || modelCatalog === undefined || submitting || uploading || !budgetsValid}>
                  {t('work.submit')}
                </Button>
              </DialogFooter>
            </DialogContent>
          </Dialog>
        </div>
      </div>

      {taskList.loading ? (
        <ListLoading cards />
      ) : taskList.failed ? (
        <ListError retry={taskList.reload} />
      ) : tasks.length === 0 ? (
        <p className='text-muted-foreground text-sm'>{t('work.empty')}</p>
      ) : (
        <div className='grid gap-4 sm:grid-cols-2 lg:grid-cols-3'>
          {tasks.map((task) => (
            <Card
              key={task.id}
              className='cursor-pointer transition-colors hover:border-foreground/30'
              onClick={() => navigate(`/work/${task.id}`)}
            >
              <CardHeader>
                <CardTitle className='line-clamp-2 text-base'>{task.title}</CardTitle>
                <CardDescription>
                  {task.updated_time
                    ? formatStudioDate(task.updated_time)
                    : ''}
                </CardDescription>
                <CardAction>
                  {task.latest_run ? (
                    <Badge variant={statusBadgeVariant(task.latest_run.status)}>
                      {t(`work.status.${task.latest_run.status}`)}
                    </Badge>
                  ) : null}
                </CardAction>
              </CardHeader>
              {task.summary ? (
                <CardContent>
                  <p className='text-muted-foreground line-clamp-3 text-sm'>{task.summary}</p>
                </CardContent>
              ) : null}
            </Card>
          ))}
        </div>
      )}
      {!taskList.loading && !taskList.failed && <ListPages page={taskList.page} more={taskList.more} onPage={taskList.setPage} />}
    </div>
  );
};


export default Work;
