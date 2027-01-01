import React, { useState } from 'react';
import { Alert, Button, Checkbox, Input, Modal, Space, Typography } from 'antd';
import { useTranslation } from 'react-i18next';
import { API, showError, showSuccess } from '../helpers';

type Snapshot = { version: number; options: Record<string, unknown>; channels?: unknown[] };
type Preview = { revision: string; changes: {key:string;before:unknown;after:unknown}[]; drafts: {name:string;type:number;models:string}[] };
type Result = { previous: Snapshot; created_channel_ids: number[] | null; updated_options:number };

function downloadSnapshot(snapshot: Snapshot, name: string) {
  const blob = new Blob([JSON.stringify(snapshot,null,2)], {type:'application/json'});
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a'); a.href=url; a.download=name; a.click();
  window.setTimeout(()=>URL.revokeObjectURL(url),1000);
}

export default function ConfigurationSnapshot() {
  const { t } = useTranslation();
  const [text,setText] = useState('');
  const [includeChannels,setIncludeChannels] = useState(false);
  const [preview,setPreview] = useState<Preview>();
  const [result,setResult] = useState<Result>();
  const [busy,setBusy] = useState(false);
  const strings = {
    heading: t('setting.snapshot.heading',{defaultValue:'Configuration snapshot'}),
    readWarning: t('setting.snapshot.readWarning',{defaultValue:'Exports model prices, capabilities and channel metadata only. API keys, endpoint URLs, subscription credentials and system prompts are excluded. This is not a full data backup.'}),
    importWarning: t('setting.snapshot.importWarning',{defaultValue:'Importing replaces included price tables. Stop traffic and other configuration writes before applying. Export the current snapshot first. Any new channels are disabled drafts without credentials.'}),
  };
  const exportCurrent = async () => {
    setBusy(true);
    try {
      const {data} = await API.get('/api/option/snapshot');
      if (!data.success) throw new Error(data.message);
      downloadSnapshot(data.data,'a1o-configuration.json');
    }catch(error){showError(error);} finally {setBusy(false);}
  };
  const getInput = () => ({snapshot:JSON.parse(text),include_channels:includeChannels});
  const getPreview = async () => {
    setBusy(true);setPreview(undefined);
    try{
      const payload=getInput();
      const {data}=await API.post('/api/option/snapshot/preview',payload);
      if(!data.success) throw new Error(data.message);
      setPreview(data.data);
    }catch(error){showError(error);}finally{setBusy(false);}
  };
  const apply = () => {
    if (!preview) return;
    const payload={...getInput(),revision:preview.revision,confirm:true};
    Modal.confirm({
      title:t('setting.snapshot.applyTitle',{defaultValue:'Apply reviewed configuration?'}),
      content:strings.importWarning,
      okText:t('setting.snapshot.apply',{defaultValue:'Apply changes'}),
      onOk: async() => {
        setBusy(true);
        try{
          const {data}=await API.post('/api/option/snapshot/apply',payload);
          if(!data.success) throw new Error(data.message);
          setResult(data.data);setPreview(undefined);
          showSuccess(t('setting.snapshot.applied',{defaultValue:'Configuration applied.'}));
        }catch(error){showError(error);throw error;}finally{setBusy(false);}
      },
    });
  };

  return <Space direction='vertical' size='middle' style={{width:'100%'}}>
    <Typography.Title level={4}>{strings.heading}</Typography.Title>
    <Alert type='info' message={strings.readWarning} />
    <Button type='primary' loading={busy} onClick={()=>void exportCurrent()}>{t('setting.snapshot.export',{defaultValue:'Download current snapshot'})}</Button>
    <Alert type='warning' message={strings.importWarning} />
    <Input.TextArea rows={8} value={text} placeholder={t('setting.snapshot.paste',{defaultValue:'Paste exported JSON to preview'})} onChange={(e)=>{setText(e.target.value);setPreview(undefined);}} disabled={busy}/>
    <input type='file' accept='.json,application/json' aria-label='Select JSON file' disabled={busy} onChange={(e)=>{
      const file=e.target.files?.[0];
      if(file&&file.size<=2*1024*1024){void file.text().then(value=>{setText(value);setPreview(undefined);}).catch(error=>showError(error));}
      else if(file){showError(t('setting.snapshot.tooLarge',{defaultValue:'Snapshot exceeds 2 MiB.'}));}
      e.target.value='';
    }}/>
    <Checkbox checked={includeChannels} disabled={busy} onChange={(e)=>{setIncludeChannels(e.target.checked);setPreview(undefined);}}>{t('setting.snapshot.drafts',{defaultValue:'Also create missing channel names as disabled drafts'})}</Checkbox>
    <Space>
      <Button loading={busy} disabled={!text.trim()} onClick={()=>void getPreview()}>{t('setting.snapshot.preview',{defaultValue:'Preview changes'})}</Button>
      <Button danger type='primary' disabled={!preview || (!preview.changes.length&&!preview.drafts.length)} loading={busy} onClick={apply}>{t('setting.snapshot.apply',{defaultValue:'Apply changes'})}</Button>
    </Space>
    {preview&&<>
      <Typography.Text>{t('setting.snapshot.diff',{defaultValue:'Changed options: {{options}} · New disabled drafts: {{drafts}}',options:preview.changes.length,drafts:preview.drafts.length})}</Typography.Text>
      {preview.changes.map(change=><details key={change.key}><summary>{change.key}</summary>
        <Typography.Text type='secondary'>{t('setting.snapshot.before',{defaultValue:'Before'})}</Typography.Text><pre style={{maxHeight:280,overflow:'auto'}}>{JSON.stringify(change.before,null,2)}</pre>
        <Typography.Text type='secondary'>{t('setting.snapshot.after',{defaultValue:'After'})}</Typography.Text><pre style={{maxHeight:280,overflow:'auto'}}>{JSON.stringify(change.after,null,2)}</pre>
      </details>)}
      {preview.drafts.map(channel=><Typography.Text key={channel.type+':'+channel.name}>{channel.name} ({channel.models})</Typography.Text>)}
    </>}
    {result&&<Alert type='success'
      message={t('setting.snapshot.result',{defaultValue:'Updated {{options}} options; created {{drafts}} disabled drafts.',options:result.updated_options,drafts:result.created_channel_ids?.length||0})}
      description={<Space direction='vertical'>
        <Button onClick={()=>downloadSnapshot(result.previous,'a1o-configuration-before-import.json')}>{t('setting.snapshot.downloadPrevious',{defaultValue:'Download previous configuration (rollback)'})}</Button>
        <Typography.Text type='secondary'>{t('setting.snapshot.rollbackHint',{defaultValue:'To roll back pricing, preview and import the previous configuration with channel creation unchecked. New disabled drafts can be deleted separately.'})}</Typography.Text>
      </Space>}
    />}
  </Space>;
}
