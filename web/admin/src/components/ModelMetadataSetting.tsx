import { useCallback, useEffect, useMemo, useState } from 'react';
import { Alert, Button, Checkbox, Input, InputNumber, Select, Space, Table, Tag, Typography } from 'antd';
import { useTranslation } from 'react-i18next';
import { API, showError, showSuccess } from '../helpers';

const categories = ['unknown', 'chat', 'image', 'video', 'audio', 'retrieval', 'other'] as const;
const capabilities = ['vision', 'documents', 'tools', 'streaming', 'reasoning', 'structured_output', 'audio_input', 'video_input', 'chat', 'image_generation', 'video_generation', 'speech', 'transcription', 'translation'] as const;
type Capability = typeof capabilities[number];
type Metadata = {
  display_name?: string;
  description?: string;
  aliases?: string[];
  category?: typeof categories[number];
  context_tokens?: number;
  max_output_tokens?: number;
  recommended?: boolean;
  capabilities?: Partial<Record<Capability, boolean>>;
};
type Registry = Record<string, Metadata>;
const optionName = 'ModelMetadata';

export default function ModelMetadataSetting() {
  const { t } = useTranslation();
  const [registry, setRegistry] = useState<Registry>({});
  const [available, setAvailable] = useState<string[]>([]);
  const [original, setOriginal] = useState('{}');
  const [selected, setSelected] = useState('');
  const [customName, setCustomName] = useState('');
  const [draft, setDraft] = useState<Metadata>({});
  const [query, setQuery] = useState('');
  const [loading, setLoading] = useState(true);
  const [failed, setFailed] = useState(false);
  const [saving, setSaving] = useState(false);
  const key = (name: string) => `modelMetadata.${name}`;
  const load = useCallback(async () => {
    setLoading(true);
    setFailed(false);
    try {
      const [options, catalog] = await Promise.all([API.get('/api/option/'), API.get('/api/studio/models')]);
      if (!options.data?.success || !catalog.data?.success) throw new Error(t('modelMetadata.loadFailed'));
      const row = (options.data.data as { key: string; value: string }[]).find((candidate) => candidate.key === optionName);
      const parsed = JSON.parse(row?.value || '{}') as Registry;
      setRegistry(parsed);
      setOriginal(JSON.stringify(parsed));
      setAvailable((catalog.data.data.models as { name: string }[]).map((model) => model.name));
      setSelected('');
      setDraft({});
    } catch {
      setFailed(true);
    } finally { setLoading(false); }
  }, [t]);
  useEffect(() => { void load(); }, [load]);

  const options = useMemo(() => [...new Set([...available, ...Object.keys(registry)])].sort(), [available, registry]);
  const dirty = JSON.stringify(registry) !== original;
  const edit = (name: string) => { setSelected(name); setDraft({ ...(Object.hasOwn(registry, name) ? registry[name] : {}) }); };
  const update = (patch: Partial<Metadata>) => setDraft((current) => ({ ...current, ...patch }));
  const stage = () => {
    if (!selected) return;
    const entry = { ...draft };
    if (!entry.display_name?.trim()) delete entry.display_name;
    if (!entry.description?.trim()) delete entry.description;
    if (!entry.aliases?.length) delete entry.aliases;
    if (!entry.context_tokens) delete entry.context_tokens;
    if (!entry.max_output_tokens) delete entry.max_output_tokens;
    if (!entry.recommended) delete entry.recommended;
    if (!Object.keys(entry.capabilities || {}).length) delete entry.capabilities;
    if ((entry.context_tokens || 0) > 0 && (entry.max_output_tokens || 0) > (entry.context_tokens || 0)) { showError(t(key('invalidTokens'))); return; }
    setRegistry((current) => ({ ...current, [selected]: entry }));
    setSelected('');
    setDraft({});
  };
  const save = async () => {
    setSaving(true);
    try {
      // Do not silently overwrite another operator's edits made since load.
      const options = await API.get('/api/option/');
      if (!options.data?.success) throw new Error(t(key('loadFailed')));
      const row = (options.data.data as { key: string; value: string }[]).find((candidate) => candidate.key === optionName);
      if (JSON.stringify(JSON.parse(row?.value || '{}')) !== original) {
        showError(t(key('conflict')));
        return;
      }
      const response = await API.put('/api/option/', { key: optionName, value: JSON.stringify(registry) });
      if (!response.data?.success) { showError(response.data?.message || t(key('saveFailed'))); return; }
      setOriginal(JSON.stringify(registry));
      showSuccess(t(key('saved')));
    } catch { showError(t(key('saveFailed'))); }
    finally { setSaving(false); }
  };

  if (failed) return <Alert type='error' message={t(key('loadFailed'))} action={<Button onClick={() => void load()}>{t(key('reload'))}</Button>} />;
  return (
    <div style={{ maxWidth: 1000, display: 'grid', gap: 16 }}>
      <Alert type='info' message={t(key('hint'))} description={t(key('securityHint'))} />
      <Space wrap>
        <Select showSearch style={{ minWidth: 240 }} aria-label={t(key('model'))} value={selected || undefined} placeholder={t(key('select'))} options={options.map((name) => ({ value: name }))} onChange={edit} disabled={loading || saving} />
        <Input aria-label={t(key('customModel'))} value={customName} onChange={(event) => setCustomName(event.target.value)} placeholder={t(key('customModel'))} maxLength={256} style={{ maxWidth: 260 }} />
        <Button onClick={() => { edit(customName.trim()); setCustomName(''); }} disabled={loading || saving || !customName.trim()}>{t(key('add'))}</Button>
      </Space>
      {selected && <div style={{ border: '1px solid var(--ant-color-border, #d9d9d9)', padding: 16, borderRadius: 8 }}>
        <Typography.Title level={5} style={{ marginTop: 0 }}>{selected}</Typography.Title>
        <div style={{ display: 'grid', gap: 12, gridTemplateColumns: 'repeat(auto-fit, minmax(200px, 1fr))' }}>
          <label>{t(key('displayName'))}<Input value={draft.display_name || ''} maxLength={128} onChange={(e) => update({ display_name: e.target.value })} /></label>
          <label>{t(key('category'))}<Select style={{ display: 'block' }} value={draft.category || 'unknown'} options={categories.map((category) => ({ value: category, label: t(key(`categories.${category}`)) }))} onChange={(category) => update({ category })} /></label>
          <label>{t(key('context'))}<InputNumber style={{ display: 'block', width: '100%' }} min={0} max={1_000_000_000} precision={0} value={draft.context_tokens || null} onChange={(value) => update({ context_tokens: value || 0 })} /></label>
          <label>{t(key('maxOutput'))}<InputNumber style={{ display: 'block', width: '100%' }} min={0} max={1_000_000_000} precision={0} value={draft.max_output_tokens || null} onChange={(value) => update({ max_output_tokens: value || 0 })} /></label>
          <label style={{ gridColumn: '1 / -1' }}>{t(key('aliases'))}<Select mode='tags' style={{ display: 'block' }} maxCount={32} placeholder={t(key('aliasesHint'))} tokenSeparators={[',']} value={draft.aliases || []} onChange={(aliases) => update({ aliases })} /></label>
          <label style={{ gridColumn: '1 / -1' }}>{t(key('description'))}<Input.TextArea rows={2} maxLength={500} value={draft.description || ''} onChange={(e) => update({ description: e.target.value })} /></label>
          <Checkbox checked={draft.recommended || false} onChange={(event) => update({ recommended: event.target.checked })}>{t(key('recommended'))}</Checkbox>
        </div>
        <Typography.Title level={5}>{t(key('capability'))}</Typography.Title>
        <div style={{ display: 'grid', gap: 12, gridTemplateColumns: 'repeat(auto-fit, minmax(180px, 1fr))' }}>
          {capabilities.map((name) => <label key={name}>{t(key(`capabilities.${name}`))}
            <Select style={{ display: 'block' }} value={draft.capabilities?.[name] === undefined ? 'unknown' : String(draft.capabilities[name])} options={['unknown', 'true', 'false'].map((value) => ({ value, label: t(key(`states.${value}`)) }))} onChange={(value) => {
              const next = { ...draft.capabilities };
              if (value === 'unknown') delete next[name]; else next[name] = value === 'true';
              update({ capabilities: next });
            }} />
          </label>)}
        </div>
        <Space style={{ marginTop: 16 }}><Button type='primary' disabled={saving} onClick={stage}>{t(key('stage'))}</Button><Button onClick={() => setSelected('')}>{t(key('cancel'))}</Button></Space>
      </div>}
      <Input.Search style={{ maxWidth: 360 }} placeholder={t(key('search'))} value={query} onChange={(event) => setQuery(event.target.value)} allowClear />
      <Table rowKey='name' size='small' scroll={{ x: 650 }} loading={loading} dataSource={options.filter((name) => [name, registry[name]?.display_name, ...(registry[name]?.aliases || [])].some((value) => value?.toLowerCase().includes(query.toLowerCase()))).map((name) => ({ name, metadata: Object.hasOwn(registry, name) ? registry[name] : undefined }))} columns={[
        { title: t(key('model')), dataIndex: 'name', render: (name: string, row) => <div><Typography.Text strong>{row.metadata?.display_name || name}</Typography.Text>{row.metadata?.display_name && <div><Typography.Text type='secondary'>{name}</Typography.Text></div>}</div> },
        { title: t(key('category')), render: (_, row) => t(key(`categories.${row.metadata?.category || 'unknown'}`)) },
        { title: t(key('status')), render: (_, row) => <Space wrap><Tag color={row.metadata ? 'green' : 'default'}>{t(key(row.metadata ? 'configured' : 'unconfigured'))}</Tag>{row.metadata?.recommended && <Tag color='blue'>{t(key('recommended'))}</Tag>}</Space> },
        { title: t(key('actions')), render: (_, row) => <Space><Button size='small' onClick={() => edit(row.name)} disabled={saving}>{t(key('edit'))}</Button>{row.metadata && <Button danger size='small' disabled={saving} onClick={() => setRegistry((current) => { const next = { ...current }; delete next[row.name]; return next; })}>{t(key('remove'))}</Button>}</Space> },
      ]} />
      <Space wrap><Button type='primary' disabled={!dirty || loading || !!selected} loading={saving} onClick={() => void save()}>{t(key('save'))}</Button><Button disabled={saving || loading} onClick={() => void load()}>{t(key('reload'))}</Button>{dirty && <Typography.Text type='warning'>{t(key('unsaved'))}</Typography.Text>}</Space>
    </div>
  );
}
