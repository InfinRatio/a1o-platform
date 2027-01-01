#!/usr/bin/env python3
"""Opt-in real paid API acceptance; uses disposable loopback A1O and tmpfs SQLite.

Invoke with built binary and supply provider key via hidden terminal input or stdin.
Never run as part of ordinary CI. The three explicitly configured provider models
are tested once on each of the two protocol wires by default; --stream-only
exercises one Streaming SSE request per wire.
"""
import getpass
import signal
import json, os, sys, tempfile, subprocess, time, socket, secrets, urllib.request as u, urllib.error, http.cookies
from pathlib import Path
if len(sys.argv) not in (2,3) or (len(sys.argv)==3 and sys.argv[2] != '--stream-only') or not __debug__:
 raise SystemExit('usage: python scripts/live-external.py /path/to/a1o [--stream-only] (assertions enabled)')
stream_only=len(sys.argv)==3
def deadline(*_):
 raise TimeoutError('request wall deadline')
signal.signal(signal.SIGALRM,deadline)
key=(getpass.getpass('Opt-in paid test provider key: ') if sys.stdin.isatty() else sys.stdin.readline()).strip()
assert key.startswith('sk-sp-')
models=['deepseek-v4-flash-0731','qwen3.8-flash','deepseek-v4.1-flash-1017']
aliases=['anthropic-'+m for m in models]
class NoRedirect(u.HTTPRedirectHandler):
 def redirect_request(self,*a,**kw): return None
op=u.build_opener(u.ProxyHandler({}),NoRedirect())
password=secrets.token_hex(8); setup=secrets.token_hex(16)
class Client:
 def __init__(self): self.cookie=''
 def request(self,path,payload=None,method=None,headers=None,timeout=100):
  h={'Content-Type':'application/json'}
  if self.cookie: h['Cookie']=self.cookie
  if headers: h.update(headers)
  req=u.Request(origin+path,data=None if payload is None else json.dumps(payload).encode(),headers=h,method=method)
  try:
   with op.open(req,timeout=timeout) as r:
    if r.headers.get('Set-Cookie'):
     c=http.cookies.SimpleCookie(r.headers['Set-Cookie']); self.cookie='session='+c['session'].value
    return r.status,json.load(r)
  except urllib.error.HTTPError as e:
   body=e.read();
   try: out=json.loads(body)
   except: out={'error':{'message':'non-JSON upstream error'}}
   return e.code,out
 def stream(self,path,payload,headers):
  request=u.Request(origin+path,data=json.dumps(payload).encode(),headers={'Content-Type':'application/json',**headers})
  with op.open(request,timeout=95) as response:
   assert response.status==200 and 'text/event-stream' in response.headers['Content-Type']
   for line in response:
    if line.startswith(b'data:'):
     data=line[5:].strip()
     if data == b'[DONE]': return
     if data: yield json.loads(data)
 def api(self,path,payload=None,method=None):
  status,d=self.request('/api/'+path,payload,method,timeout=15)
  if not d.get('success'):
   raise RuntimeError(f'{path}: {status}; {str(d.get("message",""))[:160].replace(key,"[REDACTED]")}')
  return d.get('data')
with tempfile.TemporaryDirectory(prefix='a1o-external-live-',dir='/tmp') as tmp:
 work=Path(tmp); fd=socket.socket();fd.bind(('127.0.0.1',0));port=fd.getsockname()[1];fd.close();origin=f'http://127.0.0.1:{port}'
 env=dict(PATH=os.environ['PATH'],HOME=tmp,LISTEN_HOST='127.0.0.1',PORT=str(port),SQLITE_PATH=str(work/'live.db'),SESSION_SECRET=secrets.token_hex(32),SETUP_CODE=setup,MODEL_CONTEXT_LIMITS=json.dumps({m:4096 for m in models+aliases}),GIN_MODE='release')
 for name in ('HTTP_PROXY','HTTPS_PROXY','NO_PROXY','http_proxy','https_proxy','no_proxy','SSL_CERT_FILE','SSL_CERT_DIR'):
  if name in os.environ: env[name]=os.environ[name]
 with open(work/'a1o.log','wb') as log:
  proc=subprocess.Popen([sys.argv[1]],cwd=tmp,env=env,stdout=log,stderr=log)
  try:
   a=Client();user=Client();external=Client()
   for i in range(150):
    if proc.poll() is not None: raise RuntimeError('server exited')
    try: a.api('status');break
    except OSError: time.sleep(.2)
   else: raise TimeoutError('server startup')
   a.api('setup',dict(code=setup,username='owner',password=password));a.api('user/login',dict(username='owner',password=password))
   for opt,val in [('ModelRatio',json.dumps({m:1 for m in models+aliases})),('CompletionRatio',json.dumps({m:1 for m in models+aliases})),('RetryTimes','0')]:a.api('option/',{'key':opt,'value':val},'PUT')
   a.api('channel/',dict(type=1,key=key,name='live-openai',models=','.join(models),base_url='https://token-plan.cn-beijing.maas.aliyuncs.com/compatible-mode/v1',group='default',config='{}'))
   a.api('channel/',dict(type=14,key=key,name='live-anthropic',models=','.join(aliases),model_mapping=json.dumps(dict(zip(aliases,models))),base_url='https://token-plan.cn-beijing.maas.aliyuncs.com/apps/anthropic',group='default',config='{}'))
   a.api('user/',dict(username='tester',password=password,role=1));usr=user.api('user/login',dict(username='tester',password=password));assert usr['role']==1
   a.api('topup',dict(user_id=usr['id'],quota=1000000,remark='Disposable live acceptance credit'))
   token=user.api('token/',dict(name='external-live',expired_time=-1,remain_quota=500000,unlimited_quota=False,models=','.join(models+aliases)))
   raw=token['key']; id=token['id']; header={'Authorization':'Bearer sk-'+raw};assert raw
   status, listed=external.request('/v1/models',headers=header);assert status==200 and set(models+aliases).issubset({m['id'] for m in listed['data']})
   listing=user.api('token/');assert not any(t.get('key')==raw for t in listing)
   start=user.api('user/self')['quota']; print('Admin settings, normal-user account, issued key, model discovery passed; secret omitted from listing',flush=True)
   failures=[]; attempts=0; total=0
   for protocol in (() if stream_only else ('openai','anthropic')):
    for i,model in enumerate(models):
     # Bounded deterministic text tasks; second/third tests exercise multi-turn history.
     source=[{'role':'user','content':'I bought 4 books for 7 dollars each and a pencil for 3 dollars. Return only the total, in decimal digits.'}]
     expected='31'
     if i==1: source=[{'role':'user','content':'Remember the shipment reference BLUE-17.'},{'role':'assistant','content':'Noted.'},{'role':'user','content':'Return just the shipment reference.'}];expected='BLUE-17'
     elif i==2: source=[{'role':'user','content':'Given alpha=5 and beta=9, return the value of 2*alpha+beta, digits only.'}];expected='19'
     if protocol=='openai':
      p=dict(model=model,messages=source,max_tokens=512,reasoning_effort='low',stream=False); path='/v1/chat/completions';h=header
     else:
      p=dict(model=aliases[i],messages=source,max_tokens=512,output_config={'effort':'low'},stream=False);path='/v1/messages';h={'x-api-key':'sk-'+raw,'anthropic-version':'2023-06-01'}
     assert len(json.dumps(p).encode())+512 <10000
     begin=time.monotonic();attempts+=1
     try:
      signal.alarm(120)
      status,result=external.request(path,p,headers=h,timeout=95)
      if status!=200:
       msg=str(result.get('error',{}).get('message','')).replace(key,'[REDACTED]').replace(raw,'[REDACTED]')[:260];raise RuntimeError('HTTP '+str(status)+' '+msg)
      usage=result['usage']; inp=usage['prompt_tokens'] if protocol=='openai' else usage['input_tokens']; out=usage['completion_tokens'] if protocol=='openai' else usage['output_tokens'];total+=inp+out
      answer=result['choices'][0]['message']['content'] if protocol=='openai' else ''.join(item.get('text','') for item in result['content'] if item.get('type')=='text')
      assert inp+out<=10000 and expected in answer and inp>0 and out>0
      print(f'PASS {protocol} {model} {inp}+{out} tokens {time.monotonic()-begin:.2f}s expected={expected}',flush=True)
     except Exception as exc:
      print(f'FAIL {protocol} {model} {type(exc).__name__} {str(exc).replace(key,"[REDACTED]").replace(raw,"[REDACTED]")[:300]}',flush=True);failures.append((protocol,model))
     finally: signal.alarm(0)
   if stream_only:
    for protocol,i in [('openai',0),('anthropic',1)]:
     model=models[i]; source=[{'role':'user','content':'A test inventory has 18 units. Sell 5, receive 9, then sell 3. Return only the resulting count.'}]
     if protocol=='openai':
      p=dict(model=model,messages=source,max_tokens=512,reasoning_effort='low',stream=True,stream_options={'include_usage':True});path='/v1/chat/completions';h=header
     else:
      p=dict(model=aliases[i],messages=source,max_tokens=512,output_config={'effort':'low'},stream=True);path='/v1/messages';h={'x-api-key':'sk-'+raw,'anthropic-version':'2023-06-01'}
     assert len(json.dumps(p).encode())+512<10000
     begin=time.monotonic();attempts+=1;inp=out=0;answer='';ended=False
     try:
      signal.alarm(120)
      for event in external.stream(path,p,h):
       if protocol=='openai':
        if event.get('usage'): inp=event['usage']['prompt_tokens'];out=event['usage']['completion_tokens']
        for choice in event.get('choices',[]):
         answer+=choice.get('delta',{}).get('content') or '';ended=ended or bool(choice.get('finish_reason'))
       elif event.get('type')=='message_start': inp=event['message']['usage']['input_tokens']
       elif event.get('type')=='content_block_delta': answer+=event.get('delta',{}).get('text','')
       elif event.get('type')=='message_delta': out=event['usage']['output_tokens']
       elif event.get('type')=='message_stop': ended=True
      total+=inp+out;assert ended and inp>0 and out>0 and inp+out<=10000 and '19' in answer
      print(f'PASS stream {protocol} {model} {inp}+{out} tokens {time.monotonic()-begin:.2f}s expected=19',flush=True)
     except Exception as exc:
      print(f'FAIL stream {protocol} {model} {type(exc).__name__} {str(exc).replace(key,"[REDACTED]").replace(raw,"[REDACTED]")[:300]}',flush=True);failures.append((protocol,model))
     finally: signal.alarm(0)
   end=user.api('user/self')['quota']; token_after=user.api(f'token/{id}');print(f'Settlement user quota decrease={start-end}; token used quota={token_after["used_quota"]}; total provider tokens={total}; attempts={attempts}',flush=True)
   assert total>0 and start-end==token_after['used_quota']==total
   rotated=user.api(f'token/{id}/rotate',{});status,_=external.request('/v1/models',headers=header);assert status in (401,403);status,_=external.request('/v1/models',headers={'Authorization':'Bearer sk-'+rotated['key']});assert status==200
   print('PASS old key revoked, rotated key authenticates; no upstream call for auth checks',flush=True)
   if failures: raise RuntimeError(f'{len(failures)} live cases failed')
  finally:
   proc.terminate();proc.wait(timeout=10)
