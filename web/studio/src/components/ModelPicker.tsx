import { useEffect, useMemo, useState } from 'react';
import { Check, ChevronsUpDown } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { studioRequest } from '@/helpers/studioRequest';
import { renderQuota } from '@/helpers/render';
import { cn } from '@/lib/utils';

export const modelCategories = ['chat', 'image', 'video', 'audio', 'retrieval', 'other', 'unknown'] as const;
export type ModelCategory = typeof modelCategories[number];
export const modelCapabilities = ['vision', 'documents', 'tools', 'streaming', 'reasoning', 'structured_output', 'audio_input', 'video_input', 'chat', 'image_generation', 'video_generation', 'speech', 'transcription', 'translation'] as const;
export type ModelCapability = typeof modelCapabilities[number];

export interface CatalogModel {
  name: string;
  display_name?: string;
  description?: string;
  aliases?: string[];
  category: ModelCategory;
  capabilities?: Partial<Record<ModelCapability, boolean>>;
  metadata_configured?: boolean;
  recommended?: boolean;
  usable: boolean;
  groups: string[];
  context_tokens?: number;
  max_output_tokens?: number;
  pricing_status?: 'unknown' | 'restricted' | 'token' | 'operation' | 'variable';
  price?: { input: number; output: number; cache_read?: number; cache_write?: number; cache_write_1h?: number };
}

export type ModelCatalog = { group: string; models: CatalogModel[] };

export function useModelCatalog() {
  const [result, setResult] = useState<ModelCatalog | null>();
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    const request = new AbortController();
    void studioRequest<ModelCatalog>('/api/studio/models', { signal: request.signal, cache: 'no-store' }, false)
      .then((catalog) => { if (!request.signal.aborted) setResult(catalog); })
      .catch(() => { if (!request.signal.aborted) setResult(null); });
    return () => request.abort();
  }, [attempt]);
  return { result, retry: () => { setResult(undefined); setAttempt((current) => current + 1); } };
}

export function matchModel(model: CatalogModel, query: string) {
  const search = query.trim().toLowerCase();
  return [model.name, model.display_name, ...(model.aliases || []), model.description]
    .some((value) => value?.toLowerCase().includes(search));
}

export function modelMatchesPurpose(model: CatalogModel, purpose?: Exclude<ModelCategory, 'unknown' | 'other'>, requiredCapability?: ModelCapability) {
  const cap = requiredCapability || (purpose === 'chat' ? 'chat' : purpose === 'image' ? 'image_generation' : purpose === 'video' ? 'video_generation' : undefined);
  if (cap && model.capabilities?.[cap] !== undefined) return model.capabilities[cap] === true;
  return !purpose || model.category === purpose || model.category === 'unknown';
}

// Keep endpoint availability authoritative and preserve old selections when the
// metadata service is unavailable. On a successful catalog fetch, remove stale
// IDs and known incompatible models, with explicitly recommended models first.
export function filterModelIds(ids: string[], catalog: ModelCatalog | null | undefined, purpose?: Exclude<ModelCategory, 'unknown' | 'other'>, requiredCapability?: ModelCapability): string[] {
  const unique = [...new Set(ids)];
  if (!catalog) return unique;
  const byId = new Map(catalog.models.map((model) => [model.name, model]));
  return unique.filter((id) => {
    const model = byId.get(id);
    return !!model?.usable && modelMatchesPurpose(model, purpose, requiredCapability);
  }).sort((a, b) => Number(!!byId.get(b)?.recommended) - Number(!!byId.get(a)?.recommended));
}

export function ModelBadges({ model }: { model: CatalogModel }) {
  const { t } = useTranslation();
  const supported = modelCapabilities.filter((capability) => model.capabilities?.[capability] === true);
  return <div className='flex flex-wrap gap-1'>
    <Badge variant='secondary'>{t(`models.categories.${model.category || 'unknown'}`)}</Badge>
    {model.recommended && <Badge>{t('models.recommended')}</Badge>}
    {supported.map((capability) => <Badge key={capability} variant='outline'>{t(`models.capabilities.${capability}`)}</Badge>)}
  </div>;
}

export function ModelDetails({ model }: { model: CatalogModel }) {
  const { t, i18n } = useTranslation();
  return <div className='space-y-1 text-xs text-muted-foreground'>
    <p>{t('access.context')} · {model.context_tokens?.toLocaleString(i18n.language) ?? t('access.unknown')}
      {model.max_output_tokens ? ` · ${t('models.maxOutput', { count: model.max_output_tokens, tokens: model.max_output_tokens.toLocaleString(i18n.language) })}` : ''}</p>
    {model.price ? <p className='font-medium tabular-nums text-foreground'>{t('models.tokenPrice', {
      input: renderQuota(model.price.input, t, 4), output: renderQuota(model.price.output, t, 4),
    })}</p> : model.usable && <p>{t(model.pricing_status === 'operation' ? 'models.operationPrice' : model.pricing_status === 'variable' ? 'models.variablePrice' : 'models.priceUnknown')}</p>}
    {model.price?.cache_read !== undefined && <p>{t('models.cacheRead', { value: renderQuota(model.price.cache_read, t, 4) })}</p>}
    {model.price?.cache_write !== undefined && <p>{t('models.cacheWrite', { value: renderQuota(model.price.cache_write, t, 4) })}</p>}
    {model.price?.cache_write_1h !== undefined && <p>{t('models.cacheWrite1h', { value: renderQuota(model.price.cache_write_1h, t, 4) })}</p>}
    {modelCapabilities.filter((capability) => model.capabilities?.[capability] === false).length > 0 && <p>{t('models.unsupported', { capabilities: modelCapabilities.filter((capability) => model.capabilities?.[capability] === false).map((capability) => t(`models.capabilities.${capability}`)).join(' · ') })}</p>}
    {!Object.keys(model.capabilities || {}).length && <p>{t('models.capUnknown')}</p>}
  </div>;
}

interface ModelPickerProps {
  value: string;
  onValueChange: (value: string) => void;
  // When supplied, restrict to this endpoint's actual allowed model IDs.
  // A metadata failure never blocks an otherwise available legacy picker.
  models?: string[];
  purpose?: Exclude<ModelCategory, 'unknown' | 'other'>;
  requiredCapability?: ModelCapability;
  disabled?: boolean;
  id?: string;
  className?: string;
  placeholder?: string;
  size?: 'sm' | 'default';
}

export default function ModelPicker({ value, onValueChange, models, purpose, requiredCapability, disabled, id, className, placeholder, size = 'default' }: ModelPickerProps) {
  const { t } = useTranslation();
  const { result, retry } = useModelCatalog();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const entries = useMemo(() => {
    const byId = new Map((result?.models || []).map((model) => [model.name, model]));
    const ids = filterModelIds(models || result?.models.map((model) => model.name) || [], result, purpose, requiredCapability);
    return ids.map((name): CatalogModel => byId.get(name) || {
      name, category: 'unknown', groups: [], usable: true, pricing_status: 'unknown',
    }).sort((a, b) => Number(!!b.recommended) - Number(!!a.recommended) || (a.display_name || a.name).localeCompare(b.display_name || b.name));
  }, [result, models, purpose, requiredCapability]);
  const selected = entries.find((entry) => entry.name === value);
  return (
    <Dialog open={open} onOpenChange={(next) => { setOpen(next); if (next) setQuery(''); }}>
      <DialogTrigger asChild>
        <Button type='button' id={id} size={size} variant='outline' disabled={disabled} className={cn('flex min-w-0 justify-between gap-2 font-normal', className)} aria-label={`${t('models.pick')}: ${selected?.display_name || value || placeholder || ''}`}>
          <span className='truncate'>{selected?.display_name || value || placeholder || t('models.pick')}</span>
          <ChevronsUpDown className='size-4 shrink-0 text-muted-foreground' />
        </Button>
      </DialogTrigger>
      <DialogContent className='sm:max-w-2xl max-h-[85dvh] flex flex-col overflow-hidden'>
        <DialogHeader>
          <DialogTitle>{t('models.pick')}</DialogTitle>
          <DialogDescription>{t('models.pickHint')}</DialogDescription>
        </DialogHeader>
        <Input type='search' aria-label={t('models.search')} placeholder={t('models.search')} value={query} onChange={(event) => setQuery(event.target.value)} />
        {result === null && <div role='status' className='flex flex-wrap items-center justify-between gap-1 rounded-lg bg-muted p-2 text-xs'>{t('models.metadataUnavailable')} <Button type='button' variant='outline' size='sm' onClick={retry}>{t('studio.list.retry')}</Button></div>}
        <div className='min-h-0 flex-1 space-y-2 overflow-y-auto pe-1'>
          {entries.filter((entry) => matchModel(entry, query)).map((entry) => (
            <button type='button' key={entry.name} aria-pressed={entry.name === value} onClick={() => { onValueChange(entry.name); setOpen(false); }} className='flex w-full items-start gap-3 rounded-lg border p-3 text-start hover:bg-accent focus-visible:outline-ring focus-visible:outline-2 aria-pressed:border-primary'>
              <div className='min-w-0 flex-1 space-y-1'>
                <p className='font-semibold break-all'>{entry.display_name || entry.name}</p>
                {entry.display_name && <p className='text-muted-foreground text-xs break-all'>{entry.name}</p>}
                <ModelBadges model={entry} />
                <ModelDetails model={entry} />
              </div>
              {entry.name === value && <Check className='size-4 shrink-0 text-primary' />}
            </button>
          ))}
          {entries.filter((entry) => matchModel(entry, query)).length === 0 && <p role='status' className='text-sm text-muted-foreground p-4 text-center'>{result === undefined && !models ? t('studio.list.loading') : t('models.empty')}</p>}
        </div>
      </DialogContent>
    </Dialog>
  );
}
