import React, { useEffect, useState } from 'react';
import { Alert, Button, Card, Collapse, Input, InputNumber, Select, Space, Steps, Table, Tag, Typography } from 'antd';
import { PlusOutlined, DeleteOutlined, ReloadOutlined } from '@ant-design/icons';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import { API, isRoot, showError, showSuccess } from '../helpers';

function useLabels() {
  const { i18n } = useTranslation();
  const cn = i18n.resolvedLanguage?.startsWith('zh');
  return (en: string, zh: string) => cn ? zh : en;
}

const money = (micros: number | null | undefined) => micros == null ? '—' :
  (micros / 1e6).toLocaleString(undefined, { style: 'currency', currency: 'USD', maximumFractionDigits: 6 });
const paidMoney = (amount: number, currency: string) => {
  try { return (amount / 100).toLocaleString(undefined, { style: 'currency', currency: currency.toUpperCase() }); }
  catch { return (amount / 100).toFixed(2) + ' ' + currency; }
};

export interface CostStats {
  requests: number;
  cost_covered_requests: number;
  covered_revenue_micros: number;
  covered_cost_micros: number;
  estimated_gross_margin_micros: number | null;
}

type CashRow = { currency: string; amount: number; orders: number };

export function EconomicsSummary({ today, week, cashToday, cashWeek, cashAvailable, subscriptionCost }: {
  today: CostStats; week: CostStats; cashToday?: CashRow[]; cashWeek?: CashRow[]; cashAvailable: boolean; subscriptionCost?: {monthly_micros:number;configured:number;enabled_accounts:number};
}) {
  const l = useLabels();
  const stats = [{ interval: l('Today', '今日'), ...today, cash: cashToday }, { interval: l('Last 7 days', '最近七日'), ...week, cash: cashWeek }];
  return (
    <Card size='small' title={l('Cash and estimated variable-cost margin', '到账现金与估算可变成本毛利')} style={{ margin: '16px 0' }}>
      <Typography.Paragraph type='secondary'>
        {l('Paid-order gross amounts are separate from credited or consumed quota. Cost estimates apply only to settled token requests with complete reported usage and configured channel rates. Historical requests, fixed media charges, subscriptions, failed attempts, payment fees and refunds are not automatically priced. This does not represent net profit.',
          '支付到账总额与充值额度、消费额度分别统计。成本估算仅覆盖已配置渠道成本、用量完整的 Token 请求。不自动估算历史请求、固定媒体费用、订阅费用、失败尝试、支付手续费及退款，不等于净利润。')}
      </Typography.Paragraph>
      <Table rowKey='interval' dataSource={stats} size='small' pagination={false} scroll={{ x: 'max-content' }}
        columns={[
          { title: l('Period', '期间'), dataIndex: 'interval' },
          { title: l('Paid gross orders', '到账支付总额'), render: (_, r) => cashAvailable ? (r.cash?.length ? r.cash.map(v => <div key={v.currency}>{paidMoney(v.amount, v.currency)} ({v.orders})</div>) : l('None', '无')) : '—' },
          { title: l('Covered requests', '成本覆盖请求'), render: (_, r) => (r.cost_covered_requests ?? 0) + ' / ' + r.requests },
          { title: l('Consumed value (covered)', '覆盖请求消费额'), render: (_, r) => r.cost_covered_requests ? money(r.covered_revenue_micros) : '—' },
          { title: l('Estimated cost (covered)', '覆盖请求估算成本'), render: (_, r) => r.cost_covered_requests ? money(r.covered_cost_micros) : '—' },
          { title: l('Estimated margin (covered only)', '仅覆盖请求估算毛利'), render: (_, r) => money(r.estimated_gross_margin_micros) },
        ]} />
      <Typography.Paragraph style={{marginTop:12}} type='secondary'>
        {l('Configured monthly subscription overhead (not allocated to request margin): ', '已配置月订阅固定费用（不分摊至请求毛利）：')}
        {subscriptionCost && subscriptionCost.configured>0 ? money(subscriptionCost.monthly_micros) + ' · '+subscriptionCost.configured+'/'+subscriptionCost.enabled_accounts : '—'}
      </Typography.Paragraph>
    </Card>
  );
}

export interface AttemptRow {
  channel_id: number; model: string; attempts: number; success: number; failed: number;
  cancelled: number; rate_limited: number; timeout: number; retries: number;
  last_failure?: string; p95_latency_ms: number | null; p95_first_byte_ms: number | null; first_byte_samples: number;
}
export interface HealthReport { rows: AttemptRow[]; samples: number; truncated: boolean; }

export function ChannelTelemetry({ report, available, expiringAccounts, accountAvailable }: {
  report?: HealthReport; available: boolean; expiringAccounts?: number; accountAvailable: boolean;
}) {
  const l = useLabels();
  const [query, setQuery] = useState('');
  const latency = (ms: number | null) => ms == null ? '—' : ms.toLocaleString() + ' ms';
  const failureLabel: Record<string, string> = {
    timeout: l('Timeout', '超时'), rate_limited: '429', transport_error: l('Transport', '网络请求失败'),
    http_error: l('HTTP error', 'HTTP 错误'), protocol_error: l('Protocol error', '协议错误'), interrupted: l('Interrupted', '响应中断'),
  };
  return <Card size='small' title={l('Live upstream observations (last 24 hours)', '真实上游请求观测（最近24小时）')} style={{ margin: '16px 0' }}>
    {accountAvailable && !!expiringAccounts && <Alert type='warning' showIcon
      message={l('Subscription credentials expire within 24h: ', '24 小时内到期的订阅凭据：') + expiringAccounts}
      action={<Link to='/upstream_account'>{l('Manage', '管理')}</Link>} style={{ marginBottom: 8 }} />}
    {!available ? <Alert type='warning' showIcon message={l('Observations unavailable.', '观测数据暂不可用。')} /> : <>
      <Typography.Paragraph type='secondary'>
        {l('Actual dispatched attempts, including retries. Success rate excludes client cancellations; latency covers successful requests only. First-byte time is not first-token time. No additional provider calls are made. ', '统计实际发送到上游的请求，含重试。成功率排除客户端取消；延迟仅统计成功请求。首字节时间并非首 Token 时间。不会额外发起付费调用。')}
        {report?.truncated ? l('Showing the newest 10,000 attempts.', '仅统计最新 10,000 次尝试。') : l('Samples: ', '样本：') + (report?.samples ?? 0)}
      </Typography.Paragraph>
      <Input.Search allowClear placeholder={l('Search model or channel ID', '搜索模型或渠道 ID')} value={query} onChange={e => setQuery(e.target.value)} style={{ maxWidth: 340, marginBottom: 12 }} />
      <Table<AttemptRow> size='small' rowKey={r => JSON.stringify([r.channel_id, r.model])} scroll={{ x: 'max-content' }} pagination={{ pageSize: 10 }}
        locale={{ emptyText: l('No observed upstream attempts yet', '暂无已观测上游请求') }}
        dataSource={(report?.rows || []).filter(r => (r.channel_id + ' ' + r.model).toLowerCase().includes(query.toLowerCase()))}
        columns={[
          { title: l('Channel', '渠道'), dataIndex: 'channel_id', render: id => <Link to={'/channel/edit/' + id}>#{id}</Link> },
          { title: l('Mapped model', '映射后的模型'), dataIndex: 'model', ellipsis: true },
          { title: l('Attempts', '尝试'), dataIndex: 'attempts' },
          { title: l('Success', '成功率'), render: (_, r) => r.success + r.failed > 0 ? ((100 * r.success / (r.success + r.failed)).toFixed(1) + '%') : '—' },
          { title: l('Timeout / 429', '超时 / 429'), render: (_, r) => r.timeout + ' / ' + r.rate_limited },
          { title: l('Retry / cancel', '重试 / 取消'), render: (_, r) => r.retries + ' / ' + r.cancelled },
          { title: 'P95', dataIndex: 'p95_latency_ms', render: latency },
          { title: l('P95 first byte', 'P95 首字节'), render: (_, r) => <span title={l('Samples: ', '样本：') + r.first_byte_samples}>{latency(r.p95_first_byte_ms)}</span> },
          { title: l('Last failure', '最近失败'), dataIndex: 'last_failure', render: v => v ? <Tag color='orange'>{failureLabel[v] || v}</Tag> : '—' }
        ]} />
    </>}
  </Card>;
}

const costFields = ['input', 'output', 'cache_read', 'cache_write', 'cache_write_1h'] as const;
type CostField = typeof costFields[number];
type PriceDraft = { local: number; channel_id: number | null; model: string; rates: Record<CostField, string> };
let localID = 0;
const blankPrice = (): PriceDraft => ({ local: ++localID, channel_id: null, model: '', rates: { input: '', output: '', cache_read: '', cache_write: '', cache_write_1h: '' } });

function toMicros(value: string) {
  // Avoid floating-point rounding in the pricing editor.
  if (!/^\d{1,7}(\.\d{1,6})?$/.test(value)) throw new Error('Invalid price');
  const [whole, fraction=''] = value.split('.');
  const micros = Number(whole) * 1e6 + Number(fraction.padEnd(6, '0'));
  if (!Number.isSafeInteger(micros) || micros > 1e12) throw new Error('Invalid price');
  return micros;
}

function OperatorCostEditor() {
  const l = useLabels();
  const [rows, setRows] = useState<PriceDraft[]>([]);
  const [ready, setReady] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState(false);
  const load = async () => {
    setReady(false);
    setError(false);
    try {
      const { data } = await API.get('/api/option/');
      if (!data.success) throw new Error();
      const raw = data.data.find((o: { key: string }) => o.key === 'UpstreamCostPrices')?.value || '[]';
      const entries = JSON.parse(raw);
      setRows(entries.map(e => ({
        ...blankPrice(), channel_id: e.channel_id, model: e.model,
        rates: Object.fromEntries(costFields.map(k => [k, e[k] == null ? '' : String(e[k] / 1e6)])),
      })));
      setReady(true);
    } catch { setError(true); }
  };
  useEffect(() => { void load(); }, []);
  const update = (id: number, patch: Partial<PriceDraft>) => setRows(prev => prev.map(row => row.local === id ? { ...row, ...patch } : row));
  const save = async () => {
    setSaving(true);
    try {
      const seen = new Set<string>();
      const entries = rows.map(row => {
        if (!row.channel_id || !row.model.trim() || row.rates.input === '' || row.rates.output === '') throw new Error();
        const key = JSON.stringify([row.channel_id, row.model.trim()]);
        if (seen.has(key)) throw new Error();
        seen.add(key);
        return { channel_id: row.channel_id, model: row.model.trim(), ...Object.fromEntries(costFields.map(k => [k, row.rates[k] === '' ? undefined : toMicros(row.rates[k])])) };
      });
      const { data } = await API.put('/api/option/', { key: 'UpstreamCostPrices', value: JSON.stringify(entries) });
      if (!data.success) throw new Error(data.message);
      showSuccess(l('Upstream prices saved', '上游成本价格已保存'));
    } catch (e) { showError(e instanceof Error && e.message ? e.message : l('Enter valid unique channel/model rates', '请输入有效且不重复的渠道模型价格')); }
    finally { setSaving(false); }
  };
  const labels = [l('Input', '输入'), l('Output', '输出'), l('Cache read', '缓存读取'), l('Cache write', '缓存写入'), l('1h cache write', '1小时缓存写入')];
  return <Space direction='vertical' style={{ width:'100%' }}>
    <Alert type='info' showIcon message={l('Rates in USD per million tokens. Blank cache price means unknown; enter 0 only for confirmed free usage. Match the exact upstream model after mapping. Changes apply to future attempts only.',
      '按美元/百万 Token 定价。缓存价格留空表示未知，只有确认免费才填写 0。按映射后的真实上游模型填写，修改仅影响后续请求。')} />
    {error && <Alert type='error' message={l('Could not load configuration', '无法加载配置')} action={<Button onClick={load}>{l('Retry','重试')}</Button>} />}
    <Table<PriceDraft> dataSource={rows} rowKey='local' pagination={{ pageSize: 10 }} size='small' scroll={{ x: 'max-content' }} tableLayout='auto'
      columns={[
        { title: l('Channel ID','渠道 ID'), render: (_, row) => <InputNumber min={1} precision={0} value={row.channel_id} onChange={channel_id => update(row.local,{ channel_id })} style={{width:100}} /> },
        { title: l('Upstream model','上游模型'), render: (_, row) => <Input value={row.model} maxLength={255} onChange={e => update(row.local,{model:e.target.value})} style={{width:230}} /> },
        ...costFields.map((k,i) => ({ title: labels[i], render: (_: unknown,row: PriceDraft) => <Input inputMode='decimal' value={row.rates[k]} onChange={e=>update(row.local,{rates:{...row.rates,[k]:e.target.value}})} style={{width:100}} /> })),
        { title: '', render: (_, row) => <Button danger type='text' aria-label={l('Remove rate','移除价格')} icon={<DeleteOutlined />} onClick={() => setRows(prev => prev.filter(r => r.local!==row.local))} /> },
      ]} />
    <Space>
      <Button icon={<PlusOutlined />} disabled={!ready} onClick={() => setRows(prev=>[...prev,blankPrice()])}>{l('Add price','添加价格')}</Button>
      <Button type='primary' loading={saving} disabled={!ready} onClick={save}>{l('Save rates','保存价格')}</Button>
      <Button icon={<ReloadOutlined />} onClick={load}>{l('Reload','刷新')}</Button>
    </Space>
  </Space>;
}

type PackageRow = { local: number; id: string; name: string; amount: number | null; cny_amount: number | null; quota: number | null };
type PackageConfig = { packages: PackageRow[] | null; valid: boolean; override: boolean; providers: string[] };
const blankPackage = ():PackageRow => ({ local: ++localID,id:'',name:'',amount:0,cny_amount:0,quota:null });

function PaymentPackageEditor() {
  const l = useLabels();
  const [config, setConfig] = useState<PackageConfig>();
  const [rows,setRows] = useState<PackageRow[]>([]);
  const [saving,setSaving] = useState(false);
  const [error,setError] = useState(false);
  const load = async () => {
    setConfig(undefined); setError(false);
    try {
      const {data} = await API.get('/api/payments/admin/config');
      if(!data.success) throw new Error();
      setConfig(data.data); setRows((data.data.packages || []).map(p=>({...blankPackage(),...p})));
    } catch { setError(true); }
  };
  useEffect(()=>{void load();},[]);
  const save=async(reset=false)=>{
    setSaving(true);
    try {
      const payload = rows.map(({local,...r})=>({...r,amount:r.amount||0,cny_amount:r.cny_amount||0}));
      const {data}=await API.put('/api/option/',{key:'OnlinePaymentPackages',value:reset?'':JSON.stringify(payload)});
      if(!data.success) throw new Error(data.message);
      showSuccess(l('Payment packages saved','支付套餐已保存'));
      await load();
    } catch(e) {showError(e instanceof Error && e.message?e.message:l('Could not save packages','无法保存套餐'));}
    finally{setSaving(false);}
  };
  const update=(local:number,patch:Partial<PackageRow>)=>setRows(prev=>prev.map(r=>r.local===local?{...r,...patch}:r));
  return <Space direction='vertical' style={{width:'100%'}}>
    {error && <Alert type='error' message={l('Could not load packages','无法加载套餐')} action={<Button onClick={load}>{l('Retry','重试')}</Button>} />}
    {config && <>
      <Alert type={config.valid?'info':'warning'} message={config.override?l('Database package override active','数据库套餐覆盖已启用'):l('Environment package configuration','当前读取环境变量套餐')}
        description={l('Prices are in cents or fen; quota is integer credit units. Save an empty list to stop new orders. Existing payment orders preserve their original price and quota. Configure provider secrets and public HTTPS origin on the host. Pending orders are not cancelled by package changes.',
          '价格单位为美分或人民币分，额度为整数单位。保存空列表停止新订单；已有订单保持原始价格和额度。密钥及公网 HTTPS 地址仍由宿主机配置，修改套餐不会取消待付款订单。')} />
      <Typography.Text>{l('Enabled providers: ','已启用支付渠道：')}{config.providers?.join(', ') || '—'}{!config.valid && ' · '+l('Invalid runtime payment configuration','支付运行配置无效')}</Typography.Text>
    </>}
    <Table<PackageRow> dataSource={rows} rowKey='local' size='small' pagination={false} scroll={{ x: 'max-content' }} columns={[
      {title:'ID',render:(_,r)=><Input value={r.id} maxLength={128} style={{width:120}} onChange={e=>update(r.local,{id:e.target.value})}/>},
      {title:l('Name','名称'),render:(_,r)=><Input value={r.name} maxLength={100} style={{width:160}} onChange={e=>update(r.local,{name:e.target.value})}/>},
      ...([{key:'amount',label:'USD cents',max:99999999},{key:'cny_amount',label:'CNY fen',max:99999999},{key:'quota',label:l('Quota units','额度单位'),max:1e12}] as const).map(f=>({
        title:f.label,render:(_:unknown,r:PackageRow)=><InputNumber value={r[f.key]} onChange={v=>update(r.local,{[f.key]:v})} min={0} max={f.max} precision={0} style={{width:120}}/>
      })),
      {title:'',render:(_,r)=><Button danger type='text' icon={<DeleteOutlined/>} aria-label={l('Remove package','移除套餐')} onClick={()=>setRows(prev=>prev.filter(p=>p.local!==r.local))}/>}
    ]}/>
    <Space wrap>
      <Button disabled={!config||rows.length>=24} icon={<PlusOutlined/>} onClick={()=>setRows(prev=>[...prev,blankPackage()])}>{l('Add package','添加套餐')}</Button>
      <Button disabled={!config} loading={saving} type='primary' onClick={()=>save()}>{l('Save override','保存套餐覆盖')}</Button>
      <Button disabled={!config} loading={saving} onClick={()=>save(true)}>{l('Use environment','恢复环境变量')}</Button>
    </Space>
  </Space>;
}

interface PaymentOrder {
  id:string; user_id:number; package_name:string; provider:string; provider_id?:string;
  amount:number; currency:string; quota:number; state:string; created_at:number; credited_at:number;
}
function PaymentOrdersPanel() {
  const l=useLabels();
  const [rows,setRows]=useState<PaymentOrder[]>([]);
  const [total,setTotal]=useState(0);
  const [page,setPage]=useState(1);
  const [state,setState]=useState('');
  const [reference,setReference]=useState('');
  const [search,setSearch]=useState('');
  const [loading,setLoading]=useState(false);
  const [error,setError]=useState(false);
  const [revision,setRevision]=useState(0);
  useEffect(()=>{
    let active=true;setLoading(true);setError(false);
    API.get('/api/payments/admin/orders',{params:{page,state,reference:search}}).then(({data})=>{
      if(!active)return;
      if(!data.success){setError(true);return;}
      setRows(data.data.orders);setTotal(data.data.total);
    }).catch(()=>{if(active)setError(true);}).finally(()=>{if(active)setLoading(false);});
    return()=>{active=false;};
  },[page,state,search,revision]);
  return <Space direction='vertical' style={{width:'100%'}}>
    <Alert type='info' showIcon message={l('Provider-verified order history. Review mismatches in your payment provider dashboard; no manual credit, refund or capture is performed here.','支付渠道验证的订单历史。异常订单请在支付渠道后台核对；这里不进行手工到账、退款或扣款。')}/>
    {error&&<Alert type='error' message={l('Could not load orders','无法加载订单')}/>}
    <Space wrap>
      <Select value={state} style={{width:150}} onChange={s=>{setState(s);setPage(1);}}
        options={[{value:'',label:l('All states','全部状态')},...['pending','credited','review','failed','expired','cancelled'].map(value=>({value,label:value}))]}/>
      <Input.Search value={reference} allowClear placeholder={l('Exact order or provider ID','精确订单号/支付交易号')} onChange={e=>setReference(e.target.value)} onSearch={v=>{setSearch(v.trim());setPage(1);}}/>
      <Button icon={<ReloadOutlined/>} onClick={()=>setRevision(n=>n+1)}>{l('Refresh','刷新')}</Button>
    </Space>
    <Table<PaymentOrder> loading={loading} dataSource={rows} rowKey='id' size='small' scroll={{x:'max-content'}}
      pagination={{total,current:page,pageSize:50,showSizeChanger:false,onChange:setPage}} columns={[
        {title:l('Order / provider ID','订单号 / 交易号'),render:(_,r)=><div><Typography.Text copyable>{r.id}</Typography.Text><div>{r.provider_id&&<Typography.Text copyable type='secondary'>{r.provider_id}</Typography.Text>}</div></div>},
        {title:l('User','用户'),dataIndex:'user_id'},
        {title:l('Package','套餐'),dataIndex:'package_name'},
        {title:l('Provider','支付渠道'),dataIndex:'provider'},
        {title:l('Amount','金额'),render:(_,r)=>paidMoney(r.amount,r.currency)},
        {title:l('Quota','额度'),dataIndex:'quota'},
        {title:l('State','状态'),dataIndex:'state',render:v=><Tag color={v==='credited'?'green':v==='review'?'orange':undefined}>{v}</Tag>},
        {title:l('Created','创建时间'),dataIndex:'created_at',render:v=>v?new Date(v*1000).toLocaleString():'—'},
        {title:l('Credited','到账时间'),dataIndex:'credited_at',render:v=>v?new Date(v*1000).toLocaleString():'—'}
    ]}/>
  </Space>;
}

export function OperatorManagement() {
  const l=useLabels();
  const items = [{key:'orders',label:l('Payment order reconciliation','支付订单对账'),children:<PaymentOrdersPanel/>}, {key:'audit',label:l('Upstream attempt and cost audit','上游尝试与成本审计'),children:<UpstreamAuditPanel/>}];
  if(isRoot())items.push(
    {key:'rates',label:l('Upstream cost rates','上游成本价格'),children:<OperatorCostEditor/>},
    {key:'subscriptioncost',label:l('Monthly subscription overhead','月订阅固定费用'),children:<MonthlySubscriptionEditor/>},
    {key:'packages',label:l('Payment packages','支付套餐管理'),children:<PaymentPackageEditor/>});
  return <Collapse style={{margin:'16px 0'}} items={items}/>;
}

export function Onboarding({enabled,progress}: {enabled:number;progress?:{available:boolean;tested_channels:number;enabled_keys:number;requests:number}}){
  const l=useLabels();
  if(!progress?.available || progress.requests>0)return null;
  const items = [
    {title:l('Connect a provider','接入供应商'),description:<Link to='/channel/add'>{l('Add a channel','添加渠道')}</Link>},
    {title:l('Price and route models','配置模型价格与分组'),description:<Link to='/setting?tab=operation'>{l('Review pricing and groups','检查价格和分组')}</Link>},
    {title:l('Test a model','测试模型'),description:<Link to='/channel'>{l('Run a channel test (may incur cost)','渠道测试（可能产生费用）')}</Link>},
    {title:l('Create an API key','创建 API 密钥'),description:<a href='/account?tab=tokens'>{l('Studio keys','Studio 密钥')}</a>},
    {title:l('Send first request','发出首条请求'),description:<a href='/chat'>{l('Open Chat','打开聊天')}</a>}
  ];
  // Pricing is a manual review, not inferred from having one working model.
  const current = !enabled?0:!progress.tested_channels?1:!progress.enabled_keys?3:4;
  const statuses = [enabled ? 'finish':'wait','process',progress.tested_channels ? 'process':'wait',progress.enabled_keys?'finish':'wait','wait'] as const;
  return <Card size='small' title={l('First-use checklist','首次使用检查清单')} style={{marginBottom:16}}>
    <Steps current={current} items={items.map((item,i)=>({...item,status:statuses[i]}))} direction='vertical' size='small'/>
  </Card>;
}

type AuditRow = {
  id:number; channel_id:number; model_name:string; request_id:string; created_at:number; elapsed_time:number;
  attempt_status:number; attempt_outcome:string; attempt_retry:boolean; first_byte_ms:number|null;
  quota:number; revenue_micros:number|null; upstream_cost_micros:number|null;
};
function UpstreamAuditPanel() {
  const l = useLabels();
  const [kind,setKind]=useState('attempt');
  const [requestID,setRequestID]=useState('');
  const [filter,setFilter]=useState('');
  const [channel,setChannel]=useState<number|null>(null);
  const [page,setPage]=useState(1);
  const [rows,setRows]=useState<AuditRow[]>([]);
  const [total,setTotal]=useState(0);
  const [loading,setLoading]=useState(false);
  const [error,setError]=useState(false);
  const [revision,setRevision]=useState(0);
  useEffect(()=>{
    let active=true;setLoading(true);setError(false);
    API.get('/api/dashboard/upstream_audit',{params:{kind,request_id:filter,channel_id:channel || undefined,page}})
      .then(({data})=>{
        if(!active)return;
        if(!data.success){setError(true);return;}
        setRows(data.data.rows);setTotal(data.data.total);
      }).catch(()=>{if(active)setError(true);}).finally(()=>{if(active)setLoading(false);});
    return()=>{active=false;};
  },[kind,filter,channel,page,revision]);
  const columns = [
    {title:l('Time','时间'),dataIndex:'created_at',render:(v:number)=>new Date(v*1000).toLocaleString()},
    {title:l('Request ID','请求 ID'),dataIndex:'request_id',render:(v:string)=>v?<Typography.Text copyable>{v}</Typography.Text>:'—'},
    {title:l('Channel / model','渠道 / 模型'),render:(_:unknown,r:AuditRow)=><>{r.channel_id} · {r.model_name}</>},
    {title:l('Elapsed','耗时'),dataIndex:'elapsed_time',render:(v:number)=>v+' ms'},
    ...(kind==='cost'?[
      {title:l('Consumed quota','消费额度'),dataIndex:'quota'},
      {title:l('Consumed value','消费估值'),dataIndex:'revenue_micros',render:money},
      {title:l('Estimated cost','估算成本'),dataIndex:'upstream_cost_micros',render:money},
    ]:[
      {title:l('Outcome','结果'),render:(_:unknown,r:AuditRow)=><Tag color={r.attempt_outcome==='success'?'green':r.attempt_outcome==='cancelled'?undefined:'orange'}>{r.attempt_outcome}{r.attempt_status?' · '+r.attempt_status:''}</Tag>},
      {title:l('First byte','首字节'),dataIndex:'first_byte_ms',render:(v:number|null)=>v==null?'—':v+' ms'},
      {title:l('Retried','已重试'),dataIndex:'attempt_retry',render:(v:boolean)=>v?l('Yes','是'):l('No','否')},
    ]),
  ];
  return <Space direction='vertical' style={{width:'100%'}}>
    <Typography.Paragraph type='secondary'>{l('Filter the exact request ID to correlate attempts and the final settled call. Provider response content, request payloads and credentials are not included. Unknown costs are shown as —.','用完整请求 ID 关联路由尝试和最终结算。不返回上游响应原文、请求内容或凭据。未知成本以 — 表示。')}</Typography.Paragraph>
    {error&&<Alert type='error' message={l('Could not load audit rows','无法加载审计数据')}/>}
    <Space wrap>
      <Select value={kind} onChange={v=>{setKind(v);setPage(1);}} options={[{value:'attempt',label:l('Actual attempts','真实上游尝试')},{value:'cost',label:l('Settled requests','已结算请求')}]}/>
      <InputNumber min={1} precision={0} value={channel} onChange={n=>{setChannel(n);setPage(1);}} placeholder={l('Channel ID','渠道 ID')}/>
      <Input.Search allowClear value={requestID} onChange={e=>setRequestID(e.target.value)} onSearch={v=>{setFilter(v.trim());setPage(1);}} placeholder={l('Exact request ID','完整请求 ID')}/>
      <Button icon={<ReloadOutlined/>} onClick={()=>setRevision(n=>n+1)}>{l('Refresh','刷新')}</Button>
    </Space>
    <Table<AuditRow> loading={loading} dataSource={rows} rowKey='id' size='small' scroll={{x:'max-content'}}
      pagination={{total,current:page,pageSize:50,showSizeChanger:false,onChange:setPage}} columns={columns}/>
  </Space>;
}

function MonthlySubscriptionEditor(){
  const l=useLabels();
  type MonthlyRow={local:number;account_id:number|null;monthly:string};
  const [rows,setRows]=useState<MonthlyRow[]>([]);
  const [ready,setReady]=useState(false);
  const [loading,setLoading]=useState(false);
  const [error,setError]=useState(false);
  const load=async()=>{
    setReady(false);setError(false);
    try {
      const {data}=await API.get('/api/option/');
      if(!data.success)throw new Error();
      const raw=data.data.find((o:{key:string})=>o.key==='SubscriptionMonthlyCosts')?.value || '[]';
      setRows(JSON.parse(raw).map((r)=>({local:++localID,account_id:r.account_id,monthly:String(r.monthly_micros/1e6)})));
      setReady(true);
    }catch{setError(true);}
  };
  useEffect(()=>{void load();},[]);
  const update=(local:number,patch:Partial<MonthlyRow>)=>setRows(prev=>prev.map(r=>r.local===local?{...r,...patch}:r));
  const save=async()=>{
    setLoading(true);
    try{
      const payload=rows.map(r=>({account_id:r.account_id,monthly_micros:toMicros(r.monthly)}));
      const {data}=await API.put('/api/option/',{key:'SubscriptionMonthlyCosts',value:JSON.stringify(payload)});
      if(!data.success)throw new Error(data.message);
      showSuccess(l('Monthly fee estimates saved','月费估算已保存'));
    }catch(e){showError(e instanceof Error&&e.message?e.message:l('Could not save fees','无法保存费用'));}
    finally{setLoading(false);}
  };
  return <Space direction='vertical' style={{width:'100%'}}>
    <Alert type='info' message={l('Enter known recurring USD/month fees per subscription account. Only enabled accounts contribute to the dashboard estimate. These fees are not token costs and are not allocated to individual requests.','按订阅账号填写已知美元月费。仅启用的订阅账号纳入首页估算。不会把月费当作 Token 成本或分摊至单次请求。')}/>
    {error&&<Alert type='error' message={l('Could not load configuration','无法读取配置')} action={<Button onClick={load}>{l('Retry','重试')}</Button>}/>}
    <Table<MonthlyRow> size='small' dataSource={rows} rowKey='local' pagination={{pageSize:10}} columns={[
      {title:l('Subscription account ID','订阅账号 ID'),render:(_,r)=><InputNumber value={r.account_id} min={1} precision={0} onChange={v=>update(r.local,{account_id:v})}/>},
      {title:l('Monthly USD','美元月费'),render:(_,r)=><Input value={r.monthly} inputMode='decimal' onChange={e=>update(r.local,{monthly:e.target.value})}/>},
      {title:'',render:(_,r)=><Button danger type='text' aria-label={l('Remove fee','移除费用')} icon={<DeleteOutlined/>} onClick={()=>setRows(prev=>prev.filter(p=>p.local!==r.local))}/>}
    ]}/>
    <Space>
      <Button disabled={!ready} icon={<PlusOutlined/>} onClick={()=>setRows(prev=>[...prev,{local:++localID,account_id:null,monthly:''}])}>{l('Add fee','添加费用')}</Button>
      <Button type='primary' loading={loading} disabled={!ready} onClick={save}>{l('Save fees','保存费用')}</Button>
      <Button onClick={load}>{l('Reload','刷新')}</Button>
    </Space>
  </Space>;
}
