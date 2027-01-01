import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Download, Loader2 } from 'lucide-react';
import { studioFetch } from '@/helpers/studioRequest';
import { showError } from '@/helpers/utils';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';

import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { formatStudioDate, renderQuota, renderNumber } from '@/helpers/render';
import { accountApi, type LogStatistic, type UsageLog } from './accountApi';

// Personal usage tab: the caller's spend, the last seven days by day and by
// model, and the recent consume log. Data comes from the same endpoints the
// admin console's log views use, scoped to the session user server-side.
const UsageTab: React.FC = () => {
  const { t } = useTranslation();
  const [loading, setLoading] = useState(true);
  const [usedQuota, setUsedQuota] = useState<number | null>(null);
  const [stats, setStats] = useState<LogStatistic[]>([]);
  const [logs, setLogs] = useState<UsageLog[]>([]);
  const [page, setPage] = useState(0);
  const [failed, setFailed] = useState(false);
  const [exporting, setExporting] = useState(false);
  const [controls, setControls] = useState({model:'',token:'',start:'',end:''});
  const [filters, setFilters] = useState<URLSearchParams>(new URLSearchParams());

  const applyFilters = () => {
    if (controls.start && controls.end && controls.start > controls.end) {
      showError(t('studio.account.usage.invalidRange',{defaultValue:'End date must be on or after start date.'}));
      return;
    }
    const query = new URLSearchParams();
    if (controls.model.trim()) query.set('model_name',controls.model.trim());
    if (controls.token.trim()) query.set('token_name',controls.token.trim());
    if (controls.start) query.set('start_timestamp',String(Math.floor(new Date(controls.start+'T00:00:00').getTime()/1000)));
    if (controls.end) query.set('end_timestamp',String(Math.floor(new Date(controls.end+'T23:59:59').getTime()/1000)));
    setFilters(query);
  };
  const exportCSV = async () => {
    setExporting(true);
    try {
      const response = await studioFetch('/api/log/self/export?' + filters);
      if (response.status === 413) throw new Error(t('studio.account.usage.exportLimit',{defaultValue:'Export exceeds 10,000 rows. Narrow the date or model filter.'}));
      if (!response.ok || !(response.headers.get('Content-Type') || '').startsWith('text/csv')) throw new Error(t('studio.account.usage.exportFailed',{defaultValue:'Export failed.'}));
      const link = document.createElement('a');
      const url = URL.createObjectURL(await response.blob());
      link.href = url; link.download = 'a1o-usage.csv';
      link.click(); window.setTimeout(() => URL.revokeObjectURL(url),1000);
    } catch (error) { showError(error); }
    finally { setExporting(false); }
  };

  const reload = useCallback(
    async (targetPage: number) => {
      setLoading(true);
      setFailed(false);
      try {
        const [quota, dashboard, logRows] = await Promise.all([
          accountApi.getUsedQuota(),
          accountApi.getDashboard(),
          accountApi.listLogs(targetPage,filters),
        ]);
        setUsedQuota(quota.quota);
        setStats(dashboard);
        setLogs(logRows);
        setPage(targetPage);
      } catch {
        setFailed(true);
      } finally {
        setLoading(false);
      }
    },
    [filters]
  );

  useEffect(() => {
    void reload(0);
  }, [reload]);

  const byDay = useMemo(() => {
    const map = new Map<string, number>();
    for (const row of stats) {
      map.set(row.day, (map.get(row.day) ?? 0) + row.quota);
    }
    return [...map.entries()].sort(([a], [b]) => a.localeCompare(b));
  }, [stats]);

  const byModel = useMemo(() => {
    const map = new Map<string, { quota: number; count: number }>();
    for (const row of stats) {
      const entry = map.get(row.model_name) ?? { quota: 0, count: 0 };
      entry.quota += row.quota;
      entry.count += row.request_count;
      map.set(row.model_name, entry);
    }
    return [...map.entries()].sort(([, a], [, b]) => b.quota - a.quota).slice(0, 8);
  }, [stats]);

  const maxDayQuota = Math.max(1, ...byDay.map(([, quota]) => quota));
  const maxModelQuota = Math.max(1, ...byModel.map(([, entry]) => entry.quota));

  return (
    <div className='space-y-4'>
      <Card>
        <CardHeader>
          <CardTitle>{t('studio.account.usage.title')}</CardTitle>
          <CardDescription>{t('studio.account.usage.description')}</CardDescription>
        </CardHeader>
        <CardContent>
          {loading ? (
            <div className='text-muted-foreground flex items-center justify-center py-10'>
              <Loader2 className='size-4 animate-spin' />
            </div>
          ) : failed ? (
            <Button variant='outline' onClick={() => void reload(page)}>{t('studio.list.retry')}</Button>
          ) : (
            <div className='space-y-6'>
              <div className='grid gap-4 sm:grid-cols-2'>
                <div className='rounded-lg border p-4'>
                  <p className='text-muted-foreground text-xs'>{t('studio.account.usage.totalSpend')}</p>
                  <p className='mt-1 text-2xl font-semibold'>
                    {usedQuota === null ? '—' : renderQuota(usedQuota, t)}
                  </p>
                </div>
                <div className='rounded-lg border p-4'>
                  <p className='text-muted-foreground text-xs'>{t('studio.account.usage.recentRequests')}</p>
                  <p className='mt-1 text-2xl font-semibold'>
                    {renderNumber(stats.reduce((sum, row) => sum + row.request_count, 0))}
                  </p>
                  <p className='text-muted-foreground mt-1 text-xs'>
                    {t('studio.account.usage.recentWindow')}
                  </p>
                </div>
              </div>

              <div>
                <h3 className='mb-2 text-sm font-medium'>{t('studio.account.usage.daily')}</h3>
                {byDay.length === 0 ? (
                  <p className='text-muted-foreground text-sm'>{t('studio.account.usage.noData')}</p>
                ) : (
                  <div className='space-y-1.5'>
                    {byDay.map(([day, quota]) => (
                      <div key={day} className='flex items-center gap-2 text-xs'>
                        <span className='text-muted-foreground w-24 shrink-0'>{day}</span>
                        <div className='bg-secondary h-2.5 flex-1 rounded-full'>
                          <div
                            className='bg-primary h-2.5 rounded-full'
                            style={{ width: `${Math.max(2, (quota / maxDayQuota) * 100)}%` }}
                          />
                        </div>
                        <span className='w-24 shrink-0 text-end'>{renderQuota(quota, t)}</span>
                      </div>
                    ))}
                  </div>
                )}
              </div>

              <div>
                <h3 className='mb-2 text-sm font-medium'>{t('studio.account.usage.byModel')}</h3>
                {byModel.length === 0 ? (
                  <p className='text-muted-foreground text-sm'>{t('studio.account.usage.noData')}</p>
                ) : (
                  <div className='space-y-1.5'>
                    {byModel.map(([model, entry]) => (
                      <div key={model} className='flex items-center gap-2 text-xs'>
                        <span className='w-40 shrink-0 truncate font-mono'>{model}</span>
                        <div className='bg-secondary h-2.5 flex-1 rounded-full'>
                          <div
                            className='bg-primary h-2.5 rounded-full'
                            style={{ width: `${Math.max(2, (entry.quota / maxModelQuota) * 100)}%` }}
                          />
                        </div>
                        <span className='w-24 shrink-0 text-end'>{renderQuota(entry.quota, t)}</span>
                        <span className='text-muted-foreground w-14 shrink-0 text-end'>
                          {t('studio.account.usage.requestCount', { count: entry.count })}
                        </span>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            </div>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <CardTitle className='text-base'>{t('studio.account.usage.logsTitle')}</CardTitle>
            <Button size='sm' variant='outline' disabled={exporting || loading} onClick={() => void exportCSV()}><Download />{t('studio.account.usage.exportCSV',{defaultValue:'Export filtered CSV'})}</Button>
          </div>
          <CardDescription>{t('studio.account.usage.logNote',{defaultValue:'Recorded consumption only. Charges can be estimates when upstream usage is unavailable. Totals may differ from account balances when logs are disabled or purged.'})}</CardDescription>
        </CardHeader>
        <CardContent>
          <div className='mb-4 grid gap-2 sm:grid-cols-2 lg:grid-cols-4'>
            <div className='space-y-1'><Label htmlFor='usage-model'>{t('studio.account.usage.filterModel',{defaultValue:'Model (exact)'})}</Label><Input id='usage-model' value={controls.model} onChange={(e) => setControls({...controls,model:e.target.value})} /></div>
            <div className='space-y-1'><Label htmlFor='usage-token'>{t('studio.account.usage.filterKey',{defaultValue:'Key name (exact)'})}</Label><Input id='usage-token' value={controls.token} onChange={(e) => setControls({...controls,token:e.target.value})} /></div>
            <div className='space-y-1'><Label htmlFor='usage-start'>{t('studio.account.usage.fromDate',{defaultValue:'From'})}</Label><Input id='usage-start' type='date' value={controls.start} onChange={(e)=>setControls({...controls,start:e.target.value})} /></div>
            <div className='space-y-1'><Label htmlFor='usage-end'>{t('studio.account.usage.toDate',{defaultValue:'Through'})}</Label><Input id='usage-end' type='date' value={controls.end} onChange={(e)=>setControls({...controls,end:e.target.value})} /></div>
            <Button size='sm' variant='outline' disabled={loading} onClick={applyFilters}>{t('studio.account.usage.applyFilters',{defaultValue:'Apply filters'})}</Button>
            <Button size='sm' variant='ghost' disabled={loading} onClick={()=>{setControls({model:'',token:'',start:'',end:''});setFilters(new URLSearchParams());}}>{t('studio.account.usage.resetFilters',{defaultValue:'Reset filters'})}</Button>
          </div>
          {loading ? (<p className='text-muted-foreground text-sm'>{t('auth.session.checking')}</p>) : failed ? (
            <Button variant='outline' onClick={() => void reload(page)}>{t('studio.list.retry')}</Button>
          ) : logs.length === 0 ? (
            <p className='text-muted-foreground py-6 text-center text-sm'>
              {t('studio.account.usage.logsEmpty')}
            </p>
          ) : (
            <>
              <div className='overflow-x-auto'>
                <table className='w-full text-sm'>
                  <thead>
                    <tr className='text-muted-foreground border-b text-start'>
                      <th className='py-2 pe-3 font-medium'>{t('studio.account.usage.time')}</th>
                      <th className='py-2 pe-3 font-medium'>{t('studio.account.usage.model')}</th>
                      <th className='py-2 pe-3 font-medium'>{t('studio.account.usage.tokens')}</th>
                      <th className='py-2 font-medium'>{t('studio.account.usage.spend')}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {logs.map((log,index) => (
                      <tr key={log.request_id ? log.request_id+'-'+index : log.id+'-'+index} className='border-b last:border-0'>
                        <td className='text-muted-foreground py-2 pe-3 whitespace-nowrap'>
                          {formatStudioDate(log.created_at)}
                        </td>
                        <td className='py-2 pe-3 font-mono text-xs'>
                          {log.model_name || '—'}
                          {log.token_name ? (
                            <span className='text-muted-foreground ms-2'>({log.token_name})</span>
                          ) : null}
                        </td>
                        <td className='py-2 pe-3 whitespace-nowrap'>
                          {renderNumber(log.prompt_tokens)} / {renderNumber(log.completion_tokens)}
                          {!!((log.cache_read_tokens || 0)+(log.cache_write_tokens || 0)) && (
                            <span className='block text-xs text-muted-foreground'>{t('studio.account.usage.cacheTokens',{defaultValue:'Cache read / write: {{read}} / {{write}}',read:renderNumber(log.cache_read_tokens || 0),write:renderNumber(log.cache_write_tokens || 0)})}</span>
                          )}
                        </td>
                        <td className='py-2 whitespace-nowrap'>
                          {renderQuota(log.quota, t, 6)}
                          {(log.charge_basis || log.usage_state) && <span className='block text-xs text-muted-foreground'>{[log.charge_basis,log.usage_state].filter(Boolean).join(' · ')}</span>}
                          {log.request_id && <span title={log.request_id} className='block max-w-36 truncate text-xs text-muted-foreground'>{log.request_id}</span>}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              <div className='mt-3 flex items-center justify-end gap-2'>
                <Button
                  variant='outline'
                  size='sm'
                  disabled={page === 0}
                  onClick={() => void reload(page - 1)}
                >
                  {t('studio.account.usage.prevPage')}
                </Button>
                <Button
                  variant='outline'
                  size='sm'
                  disabled={logs.length < 10 || loading}
                  onClick={() => void reload(page + 1)}
                >
                  {t('studio.account.usage.nextPage')}
                </Button>
              </div>
            </>
          )}
          {!loading && !failed && logs.length === 0 && page > 0 && <Button variant='outline' size='sm' onClick={()=>void reload(page-1)}>{t('studio.account.usage.prevPage')}</Button>}
        </CardContent>
      </Card>
    </div>
  );
};

export default UsageTab;
