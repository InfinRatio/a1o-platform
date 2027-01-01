import React, { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Check, Copy, KeyRound, Loader2, Plus, RefreshCw } from 'lucide-react';

import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { formatStudioDate, getQuotaPerUnitRaw, renderQuota } from '@/helpers/render';
import { showError, showSuccess } from '@/helpers/utils';
import {
  accountApi,
  TOKEN_STATUS_DISABLED,
  TOKEN_STATUS_ENABLED,
  TOKEN_STATUS_EXPIRED,
  TOKEN_STATUS_EXHAUSTED,
  displayKey,
  type TokenPayload,
  type TokenView,
} from './accountApi';

const NEVER_EXPIRE = -1;
const DAY_SECONDS = 86400;

interface TokenFormState {
  id: number;
  name: string;
  neverExpires: boolean;
  expiresInDays: number;
  unlimited: boolean;
  quotaUsd: string;
  models: string;
  subnet: string;
  rpm: string;
  originalQuotaInput?: string;
  originalExpiry?: number;
  originalDays?: number;
  originalUnlimited?: boolean;
}

const emptyForm = (): TokenFormState => ({
  id: 0,
  name: '',
  neverExpires: false,
  expiresInDays: 30,
  unlimited: false,
  quotaUsd: '5',
  models: '',
  subnet: '',
  rpm: '0',
});

const statusVariant = (status: number): 'default' | 'secondary' | 'destructive' | 'outline' => {
  switch (status) {
    case TOKEN_STATUS_ENABLED:
      return 'default';
    case TOKEN_STATUS_DISABLED:
      return 'outline';
    case TOKEN_STATUS_EXPIRED:
    case TOKEN_STATUS_EXHAUSTED:
      return 'destructive';
    default:
      return 'secondary';
  }
};

const formatDate = (ts: number, t: (key: string) => string) => {
  if (ts === NEVER_EXPIRE || ts <= 0) return t('studio.account.tokens.never');
  return formatStudioDate(ts, true);
};

// API keys tab: the token CRUD the /v1 gateway authenticates against. The
// endpoints are owner-scoped server-side; a new credential is returned once
// at issuance/rotation and never retrieved from list or metadata endpoints.
const TokensTab: React.FC = () => {
  const { t } = useTranslation();
  const [tokens, setTokens] = useState<TokenView[]>([]);
  const [loading, setLoading] = useState(true);
  const [dialogOpen, setDialogOpen] = useState(false);
  const [editing, setEditing] = useState(false);
  const [form, setForm] = useState<TokenFormState>(emptyForm());
  const [saving, setSaving] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState<TokenView | null>(null);
  const [rotationTarget, setRotationTarget] = useState<TokenView | null>(null);
  const [issuedKey, setIssuedKey] = useState('');
  const [copied, setCopied] = useState(false);
  const [page, setPage] = useState(0);
  const [loadError, setLoadError] = useState(false);

  const reload = useCallback(async () => {
    setLoadError(false);
    setLoading(true);
    try {
      setTokens(await accountApi.listTokens(page));
    } catch {
      setLoadError(true);
    } finally {
      setLoading(false);
    }
  }, [page]);

  useEffect(() => {
    void reload();
  }, [reload]);

  const openCreate = () => {
    setForm(emptyForm());
    setEditing(false);
    setDialogOpen(true);
  };

  const openEdit = (token: TokenView) => {
    setForm({
      id: token.id,
      name: token.name,
      neverExpires: token.expired_time === NEVER_EXPIRE,
      expiresInDays: Math.max(
        1,
        Math.ceil((token.expired_time - Date.now() / 1000) / DAY_SECONDS) || 1
      ),
      unlimited: token.unlimited_quota,
      quotaUsd: String(token.remain_quota / getQuotaPerUnitRaw()),
      models: token.models ?? '',
      subnet: token.subnet ?? '',
      rpm: String(token.rate_limit_rpm ?? 0),
      originalQuotaInput: String(token.remain_quota / getQuotaPerUnitRaw()),
      originalUnlimited: token.unlimited_quota,
      originalExpiry: token.expired_time,
      originalDays: Math.max(1, Math.ceil((token.expired_time - Date.now() / 1000) / DAY_SECONDS) || 1),
    });
    setEditing(true);
    setDialogOpen(true);
  };

  const submit = async () => {
    if (!form.name.trim()) {
      showError(t('studio.account.tokens.nameRequired'));
      return;
    }
    const quota = Math.round(Number(form.quotaUsd) * getQuotaPerUnitRaw());
    const rpm = Number(form.rpm);
    if ((!form.unlimited && (!form.quotaUsd.trim() || !Number.isSafeInteger(quota) || quota < 0))
        || !form.rpm.trim() || !Number.isInteger(rpm) || rpm < 0 || rpm > 100000
        || (!form.neverExpires && (!Number.isInteger(form.expiresInDays) || form.expiresInDays < 1))) {
      showError(t('studio.account.tokens.invalidLimits', {defaultValue: 'Please enter valid quota, expiry and rate limits.'}));
      return;
    }
    const quotaUnchanged = editing && form.originalUnlimited === form.unlimited && form.originalQuotaInput === form.quotaUsd;
    const expiryUnchanged = editing && (form.originalExpiry === NEVER_EXPIRE) === form.neverExpires && form.originalDays === form.expiresInDays;
    const payload: TokenPayload = {
      name: form.name.trim(),
      expired_time: expiryUnchanged ? form.originalExpiry! : form.neverExpires
        ? NEVER_EXPIRE
        : Math.floor(Date.now() / 1000) + form.expiresInDays * DAY_SECONDS,
      ...(quotaUnchanged ? {} : {remain_quota: form.unlimited ? 0 : quota}),
      unlimited_quota: form.unlimited,
      models: form.models.trim() ? form.models.trim() : null,
      subnet: form.subnet.trim(),
      rate_limit_rpm: rpm,
    };
    setSaving(true);
    try {
      if (editing) {
        await accountApi.updateToken({ ...payload, id: form.id });
        showSuccess(t('studio.account.tokens.updateSuccess'));
      } else {
        const created = await accountApi.createToken(payload);
        if (created.key) { setIssuedKey(displayKey(created.key)); setCopied(false); }
        setPage(0);
        showSuccess(t('studio.account.tokens.createSuccess'));
      }
      setDialogOpen(false);
      await reload();
    } catch {
      // error toast already surfaced by the request helper
    } finally {
      setSaving(false);
    }
  };

  const toggleStatus = async (token: TokenView) => {
    const next = token.status === TOKEN_STATUS_ENABLED ? TOKEN_STATUS_DISABLED : TOKEN_STATUS_ENABLED;
    try { await accountApi.setTokenStatus({ id: token.id, status: next }); await reload(); } catch { /* reported by client */ }
  };

  const confirmDelete = async () => {
    if (!deleteTarget) return;
    try { await accountApi.deleteToken(deleteTarget.id); setDeleteTarget(null); await reload(); } catch { /* reported by client */ }
  };

  const copyKey = async () => {
    try {
      await navigator.clipboard.writeText(issuedKey);
      setCopied(true);
    } catch {
      showError(t('studio.account.tokens.copyFailed',{ defaultValue: 'Copy failed. Select and copy the key manually.' }));
    }
  };

  const confirmRotation = async () => {
    if (!rotationTarget) return;
    setSaving(true);
    try {
      const result = await accountApi.rotateToken(rotationTarget.id);
      if (result.key) { setIssuedKey(displayKey(result.key)); setCopied(false); }
      setRotationTarget(null);
      await reload();
    } catch { /* reported by client */ }
    finally { setSaving(false); }
  };

  return (
    <Card>
      <CardHeader>
        <CardTitle className='flex items-center justify-between'>
          <span className='flex items-center gap-2'>
            <KeyRound className='size-4' />
            {t('studio.account.tokens.title')}
          </span>
          <Button size='sm' onClick={openCreate}>
            <Plus className='size-4' />
            {t('studio.account.tokens.create')}
          </Button>
        </CardTitle>
        <CardDescription>{t('studio.account.tokens.descriptionSafe',{defaultValue:'Create a key and copy it immediately. Stored keys are masked; rotate to obtain a new one.'})}</CardDescription>
      </CardHeader>
      <CardContent>
        {loading ? (
          <div className='text-muted-foreground flex items-center justify-center py-10'>
            <Loader2 className='size-4 animate-spin' />
          </div>
        ) : loadError ? (
          <Button variant="outline" onClick={() => void reload()}>{t("studio.list.retry")}</Button>
        ) : tokens.length === 0 ? (
          <p className='text-muted-foreground py-10 text-center text-sm'>
            {t('studio.account.tokens.empty')}
          </p>
        ) : (
          <div className='overflow-x-auto'>
            <table className='w-full text-sm'>
              <thead>
                <tr className='text-muted-foreground border-b text-start'>
                  <th className='py-2 pe-3 font-medium'>{t('studio.account.tokens.name')}</th>
                  <th className='py-2 pe-3 font-medium'>Key</th>
                  <th className='py-2 pe-3 font-medium'>{t('studio.account.tokens.status')}</th>
                  <th className='py-2 pe-3 font-medium'>{t('studio.account.tokens.quota')}</th>
                  <th className='py-2 pe-3 font-medium'>{t('studio.account.tokens.expiry')}</th>
                  <th className='py-2 font-medium'>{t('studio.account.tokens.actions')}</th>
                </tr>
              </thead>
              <tbody>
                {tokens.map((token) => (
                  <tr key={token.id} className='border-b last:border-0'>
                    <td className='py-2 pe-3 font-medium'>{token.name}</td>
                    <td className='py-2 pe-3'>
                      <span className='font-mono text-xs'>{token.key_prefix ? displayKey(token.key_prefix) + '…' : '••••••••'}</span>
                    </td>
                    <td className='py-2 pe-3'>
                      <Badge variant={statusVariant(token.status)}>
                        {t(
                          token.status === TOKEN_STATUS_ENABLED
                            ? 'studio.account.tokens.statusEnabled'
                            : token.status === TOKEN_STATUS_DISABLED
                              ? 'studio.account.tokens.statusDisabled'
                              : token.status === TOKEN_STATUS_EXPIRED
                                ? 'studio.account.tokens.statusExpired'
                                : 'studio.account.tokens.statusExhausted'
                        )}
                      </Badge>
                    </td>
                    <td className='py-2 pe-3'>
                      {token.unlimited_quota
                        ? t('studio.account.tokens.unlimited')
                        : `${t('studio.account.tokens.remaining')} ${renderQuota(token.remain_quota, t)} · ${t('studio.account.tokens.used')} ${renderQuota(token.used_quota, t)}`}
                    </td>
                    <td className='text-muted-foreground py-2 pe-3'>
                      {formatDate(token.expired_time, t)}
                    </td>
                    <td className='py-2'>
                      <div className='flex flex-wrap items-center gap-1'>
                        <Button variant='ghost' size='sm' onClick={() => void toggleStatus(token)}>
                          {token.status === TOKEN_STATUS_ENABLED
                            ? t('studio.account.tokens.disable')
                            : t('studio.account.tokens.enable')}
                        </Button>
                        <Button variant='ghost' size='sm' onClick={() => setRotationTarget(token)}>
                          <RefreshCw className="size-3" />{t('studio.account.tokens.rotate',{defaultValue:'Rotate'})}
                        </Button>
                        <Button variant='ghost' size='sm' onClick={() => openEdit(token)}>
                          {t('studio.account.tokens.edit')}
                        </Button>
                        <Button
                          variant='ghost'
                          size='sm'
                          className='text-destructive'
                          onClick={() => setDeleteTarget(token)}
                        >
                          {t('studio.account.tokens.delete')}
                        </Button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        {!loading && !loadError && (page > 0 || tokens.length >= 10) && (
          <div className='mt-3 flex items-center justify-end gap-2'>
            <Button size='sm' variant='outline' disabled={page === 0} onClick={() => setPage(page-1)}>{t('studio.account.usage.prevPage')}</Button>
            <span className='text-sm'>{page+1}</span>
            <Button size='sm' variant='outline' disabled={tokens.length < 10} onClick={() => setPage(page+1)}>{t('studio.account.usage.nextPage')}</Button>
          </div>
        )}
      </CardContent>

      <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>
              {editing ? t('studio.account.tokens.editTitle') : t('studio.account.tokens.createTitle')}
            </DialogTitle>
            <DialogDescription>{t('studio.account.tokens.dialogDescription')}</DialogDescription>
          </DialogHeader>
          <div className='space-y-4'>
            <div className='space-y-1.5'>
              <Label htmlFor='token-name'>{t('studio.account.tokens.name')}</Label>
              <Input
                id='token-name'
                value={form.name}
                maxLength={30}
                placeholder={t('studio.account.tokens.namePlaceholder')}
                onChange={(e) => setForm({ ...form, name: e.target.value })}
              />
            </div>
            <div className='flex items-center justify-between'>
              <Label htmlFor='token-unlimited'>{t('studio.account.tokens.quotaUnlimited')}</Label>
              <Switch
                id='token-unlimited'
                checked={form.unlimited}
                onCheckedChange={(checked) => setForm({ ...form, unlimited: checked })}
              />
            </div>
            {!form.unlimited && (
              <div className='space-y-1.5'>
                <Label htmlFor='token-quota'>{t('studio.account.tokens.quotaLimit')}</Label>
                <Input
                  id='token-quota'
                  type='number'
                  min='0'
                  step='0.01'
                  value={form.quotaUsd}
                  onChange={(e) => setForm({ ...form, quotaUsd: e.target.value })}
                />
                <p className='text-muted-foreground text-xs'>
                  ≈ {renderQuota(Math.round(parseFloat(form.quotaUsd || '0') * getQuotaPerUnitRaw()), t)}
                </p>
              </div>
            )}
            <div className='flex items-center justify-between'>
              <Label htmlFor='token-never'>{t('studio.account.tokens.neverExpires')}</Label>
              <Switch
                id='token-never'
                checked={form.neverExpires}
                onCheckedChange={(checked) => setForm({ ...form, neverExpires: checked })}
              />
            </div>
            {!form.neverExpires && (
              <div className='space-y-1.5'>
                <Label htmlFor='token-days'>{t('studio.account.tokens.expiresInDays')}</Label>
                <Input
                  id='token-days'
                  type='number'
                  min='1'
                  value={form.expiresInDays}
                  onChange={(e) => setForm({ ...form, expiresInDays: Math.max(1, parseInt(e.target.value || '1', 10)) })}
                />
              </div>
            )}
            <div className='space-y-1.5'>
              <Label htmlFor='token-models'>{t('studio.account.tokens.models')}</Label>
              <Input
                id='token-models'
                value={form.models}
                placeholder={t('studio.account.tokens.modelsPlaceholder')}
                onChange={(e) => setForm({ ...form, models: e.target.value })}
              />
              <p className='text-muted-foreground text-xs'>{t('studio.account.tokens.modelsHint')}</p>
            </div>
            <div className='space-y-1.5'>
              <Label htmlFor='token-rpm'>{t('studio.account.tokens.rpm',{defaultValue:'Requests per minute'})}</Label>
              <Input id='token-rpm' type='number' min='0' max='100000' value={form.rpm} onChange={(e) => setForm({...form,rpm:e.target.value})} />
              <p className='text-muted-foreground text-xs'>{t('studio.account.tokens.rpmHint',{defaultValue:'0 inherits the site limit. The site may enforce a lower limit.'})}</p>
            </div>
            <div className='space-y-1.5'>
              <Label htmlFor='token-subnet'>{t('studio.account.tokens.subnet',{defaultValue:'Allowed IP subnets'})}</Label>
              <Input id='token-subnet' value={form.subnet} placeholder='192.0.2.0/24' onChange={(e) => setForm({...form,subnet:e.target.value})} />
              <p className='text-muted-foreground text-xs'>{t('studio.account.tokens.subnetHint',{defaultValue:'Leave empty for no IP restriction.'})}</p>
            </div>
          </div>
          <DialogFooter>
            <Button variant='outline' onClick={() => setDialogOpen(false)}>
              {t('studio.account.cancel')}
            </Button>
            <Button onClick={() => void submit()} disabled={saving}>
              {saving && <Loader2 className='size-4 animate-spin' />}
              {t('studio.account.save')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={!!issuedKey} onOpenChange={(open) => { if (!open) {setIssuedKey('');setCopied(false);} }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('studio.account.tokens.issuedTitle',{defaultValue:'Save your API key'})}</DialogTitle>
            <DialogDescription>{t('studio.account.tokens.issuedHint',{defaultValue:'This is the only time this key is available. If it is lost, rotate it.'})}</DialogDescription>
          </DialogHeader>
          <Input aria-label='API key' readOnly value={issuedKey} onFocus={(event) => event.target.select()} className='font-mono' />
          <DialogFooter>
            <Button variant='outline' onClick={() => void copyKey()}>{copied ? <Check /> : <Copy />}{t('studio.account.tokens.copy')}</Button>
            <Button onClick={() => {setIssuedKey('');setCopied(false);}}>{t('studio.account.cancel')}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <Dialog open={rotationTarget !== null} onOpenChange={(open) => {if (!open && !saving) setRotationTarget(null);}}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('studio.account.tokens.rotate',{defaultValue:'Rotate'})}</DialogTitle>
            <DialogDescription>{t('studio.account.tokens.rotateHint',{name:rotationTarget?.name,defaultValue:'Rotating {{name}} revokes the existing credential immediately. Update the clients that use it.'})}</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant='outline' disabled={saving} onClick={() => setRotationTarget(null)}>{t('studio.account.cancel')}</Button>
            <Button variant='destructive' disabled={saving} onClick={() => void confirmRotation()}>{t('studio.account.tokens.rotate',{defaultValue:'Rotate'})}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <Dialog open={deleteTarget !== null} onOpenChange={(open) => !open && setDeleteTarget(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('studio.account.tokens.deleteTitle')}</DialogTitle>
            <DialogDescription>
              {t('studio.account.tokens.deleteDescription', { name: deleteTarget?.name ?? '' })}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant='outline' onClick={() => setDeleteTarget(null)}>
              {t('studio.account.cancel')}
            </Button>
            <Button variant='destructive' onClick={() => void confirmDelete()}>
              {t('studio.account.tokens.delete')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </Card>
  );
};

export default TokensTab;
