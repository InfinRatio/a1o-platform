import React from 'react';
import { useNavigate } from 'react-router-dom';
import { MessageCircle, AudioLines, Image as ImageIcon, Bot, Wrench, FolderOpen, CircleUserRound, ArrowRight, Boxes } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { ModelAccess } from '@/components/ModelAccess';
import { useUser } from '@/context/User';
import { studioRequest } from '@/helpers/studioRequest';
import { ListError, ListLoading } from '@/components/StudioList';
import { Textarea } from '@/components/ui/textarea';
import { Button } from '@/components/ui/button';
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card';
import { getSystemName } from '@/helpers/utils';

// The overview is the entry point: each card opens one live studio area.
const Home: React.FC = () => {
  const { t } = useTranslation();
  const navigate = useNavigate();

  const { user } = useUser();
  const [draft, setDraft] = React.useState('');
  const openDraft = (mode: 'chat' | 'work') => {
    if (!draft.trim()) return;
    navigate('/' + mode, { state: { studioDraft: draft.trim() } });
  };
  const [attempt, retry] = React.useReducer((n: number) => n + 1, 0);
  const [catalog, setCatalog] = React.useState<{ usable: boolean }[] | null>();
  React.useEffect(() => {
    setCatalog(undefined);
    if (!user) return;
    const request = new AbortController();
    studioRequest<{models: {usable: boolean}[]}>('/api/studio/models', {signal: request.signal, cache: 'no-store'}, false)
      .then(data => { if (!request.signal.aborted) setCatalog(data.models); })
      .catch(() => { if (!request.signal.aborted) setCatalog(null); });
    return () => request.abort();
  }, [user, attempt]);

  const entries = [
    { key: 'chat', icon: MessageCircle, onClick: () => navigate('/chat') },
    { key: 'work', icon: Wrench, onClick: () => navigate('/work') },
    { key: 'agent', icon: Bot, onClick: () => navigate('/agents') },
    { key: 'workspace', icon: FolderOpen, onClick: () => navigate('/workspace') },
    { key: 'image', icon: ImageIcon, onClick: () => navigate('/images') },
    { key: 'audio', icon: AudioLines, onClick: () => navigate('/audio') },
    { key: 'models', icon: Boxes, onClick: () => navigate('/models') },
    { key: 'account', icon: CircleUserRound, onClick: () => navigate('/account') },
  ];

  return (
    <div className='mx-auto w-full max-w-6xl px-4 py-12'>
      <div className='mb-6 rounded-xl border bg-gradient-to-r from-cyan-50 to-transparent p-5 sm:p-8 dark:from-cyan-950'>
        <h1 className='text-3xl font-semibold tracking-tight'>{getSystemName()}</h1>
        <p className='text-muted-foreground mt-2 max-w-xl text-sm'>
          {t('studio.home.tagline')}
        </p>
        {user ? (
          <form className='mt-6 grid max-w-3xl gap-3' onSubmit={(event) => { event.preventDefault(); openDraft('chat'); }}>
            <label htmlFor='home-draft' className='text-lg font-medium'>{t('studio.home.ask')}</label>
            <Textarea id='home-draft' value={draft} onChange={(event) => setDraft(event.target.value)} rows={4} placeholder={t('studio.home.askPlaceholder')} maxLength={32768} />
            <div className='flex flex-wrap gap-2'>
              <Button type='submit' disabled={!draft.trim()}><MessageCircle /> {t('studio.home.startChat')}</Button>
              <Button type='button' variant='outline' disabled={!draft.trim()} onClick={() => openDraft('work')}><Wrench /> {t('studio.home.startWork')}</Button>
            </div>
            <p className='text-muted-foreground text-xs'>{t('studio.home.draftHint')}</p>
          </form>
        ) : <Button className='mt-5' onClick={() => navigate('/login')}>{t('auth.login.button')} <ArrowRight /></Button>}
      </div>
      <div className='mb-5'>
        {user && (catalog === undefined ? <ListLoading /> : catalog === null ? <ListError retry={retry} /> :
          <ModelAccess empty={!catalog.length} restricted={!catalog.some(m => m.usable)} quota={user.quota} />)}
      </div>
      <div className='grid gap-4 sm:grid-cols-2 lg:grid-cols-4'>
        {entries.map(({ key, icon: Icon, onClick }) => (
          <Card
            key={key}
            className='transition-colors hover:border-foreground/30'
          >
            <CardHeader>
              <CardTitle className='flex items-center gap-2'>
                <Icon className='size-5 text-cyan-700' />
                {t(`studio.home.${key}.title`)}
              </CardTitle>
              <CardDescription>{t(`studio.home.${key}.description`)}</CardDescription>
            </CardHeader>
            <CardContent className='mt-auto'>
              <Button size='sm' variant='outline' onClick={onClick}>
                {t(`studio.home.${key}.cta`, { defaultValue: t('studio.home.enter') })}{' '}
                <ArrowRight className='rtl:rotate-180' />
              </Button>
            </CardContent>
          </Card>
        ))}
      </div>
    </div>
  );
};

export default Home;
