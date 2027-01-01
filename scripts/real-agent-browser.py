#!/usr/bin/env python3
"""Opt-in real paid A1O agent UI acceptance; only disposable local DB.
Use a separately rebuilt binary with scripts/fixtures/live-agent-limit.patch.
"""
import argparse, getpass, sys, os, subprocess, tempfile, time, socket, secrets, sqlite3, json, urllib.request, re
from urllib.parse import urlparse
from playwright.sync_api import sync_playwright
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument('--run-live', action='store_true', required=True, help='Explicitly authorize real upstream charges')
parser.add_argument('--guarded-binary', required=True, help='Binary built with the isolated test guard patch')
parser.add_argument('--openai-base', required=True)
parser.add_argument('--anthropic-base', required=True)
parser.add_argument('--models', nargs=3, required=True, help='Two OpenAI-compatible and one Anthropic model, in that order')
parser.add_argument('--chromium', required=True)
args = parser.parse_args()
if not __debug__: raise RuntimeError('Assertions must be enabled')
with open(args.guarded_binary, 'rb') as binary:
    if b'test guard: context too large' not in binary.read():
        parser.error('Expected an isolated binary with the live-agent-limit.patch guard')
for base in [args.openai_base, args.anthropic_base]:
    parsed=urlparse(base)
    if parsed.scheme != 'https' or not parsed.hostname or parsed.username or parsed.password or parsed.query or parsed.fragment:
        parser.error('Upstream base URLs must be HTTPS without credentials/query/fragment')
if len(set(args.models)) != 3: parser.error('Supply exactly three distinct models')
KEY = (getpass.getpass('Upstream API key: ') if sys.stdin.isatty() else sys.stdin.readline()).strip()
if not KEY: parser.error('Missing API key')
models = args.models
with tempfile.TemporaryDirectory(prefix='a1o-live-',dir='/dev/shm') as td:
    with socket.socket() as sock:
        sock.bind(('127.0.0.1',0)); port=sock.getsockname()[1]
    origin=f'http://127.0.0.1:{port}'; password=secrets.token_hex(9); code=secrets.token_hex(20)
    # Never inherit SQL_DSN, Redis, live log DB or production credentials.
    inherited={k:os.environ[k] for k in ('PATH','HTTP_PROXY','HTTPS_PROXY','NO_PROXY','http_proxy','https_proxy','no_proxy','SSL_CERT_FILE','SSL_CERT_DIR') if k in os.environ}
    env=dict(inherited,PORT=str(port),LISTEN_HOST='127.0.0.1',SESSION_SECRET=secrets.token_hex(32),SETUP_CODE=code,SQLITE_PATH=td+'/a.db',AGENT_DEFAULT_REASONING_EFFORT='low',WORK_RUN_TIMEOUT_SECONDS='150',HOME=td)
    completed=False
    with open(td+'/server.log','w') as log:
        proc=subprocess.Popen([os.path.abspath(args.guarded_binary)],cwd=td,env=env,stdout=log,stderr=log)
        try:
            for i in range(200):
                try: urllib.request.urlopen(origin+'/api/status',timeout=1); break
                except OSError: time.sleep(.2)
            else: raise RuntimeError('server did not start')
            with sync_playwright() as pw:
                browser=pw.chromium.launch(executable_path=args.chromium,args=['--no-sandbox'])
                def page():
                    p=browser.new_page(locale='zh-CN',viewport={'width':1366,'height':900}); p.set_default_timeout(12000)
                    p.route('**/*',lambda r:r.continue_() if r.request.url.startswith(origin+'/') else r.abort());return p
                admin=page();admin.goto(origin+'/admin/setup')
                for f,v in [('code',code),('username','owner'),('password',password),('confirm',password)]: admin.locator('#'+f).fill(v)
                admin.locator('button[type=submit]').click();admin.wait_for_url('**/admin/dashboard'); print('admin bootstrap browser passed',flush=True)
                def api(p,path,data=None,method='POST',timeout=15000):
                    o=p.evaluate("""async ({path,data,method})=>{const r=await fetch(path,{method:data===null?'GET':method,headers:{'Content-Type':'application/json'},body:data===null?undefined:JSON.stringify(data)});return r.json()}""",dict(path=path,data=data,method=method))
                    if not o.get('success'):
                        raise RuntimeError(path + ': ' + str(o.get('message')).replace(KEY, '<redacted>')[:200])
                    return o.get('data')
                for k,v in [('ModelRatio',json.dumps(dict.fromkeys(models,1))),('CompletionRatio',json.dumps(dict.fromkeys(models,1))),('QuotaForNewUser','1000000'),('ChatContextBudgetTokens','3500')]: api(admin,'/api/option/',{'key':k,'value':v},'PUT')
                for name,endpoint,ms,anthropic in [('ali-openai',args.openai_base,[models[0],models[1]],False),('ali-anthropic',args.anthropic_base,[models[2]],True)]:
                    admin.goto(origin+'/admin/channel/add')
                    if anthropic:
                        admin.locator('.ant-select').first.click();admin.get_by_text('Anthropic',exact=True).last.click()
                    admin.get_by_placeholder('请输入名称',exact=True).fill(name)
                    admin.get_by_placeholder(re.compile('第三方上游')).fill(endpoint)
                    for m in ms:
                        p=admin.get_by_placeholder('输入自定义模型名称');p.fill(m);p.press('Enter')
                    admin.get_by_placeholder('请输入渠道对应的鉴权密钥').fill(KEY)
                    with admin.expect_response(lambda r:r.url==origin+'/api/channel/' and r.request.method=='POST') as saved:
                        admin.get_by_role('button',name=re.compile('提\\s*交')).click()
                    assert saved.value.json()['success']; print('browser channel saved',name,flush=True)
                user=page();user.goto(origin+'/login');api(user,'/api/user/register',dict(username='ordinary',password=password));user.goto(origin+'/login');user.locator('#username').fill('ordinary');user.locator('#password').fill(password);user.locator('button[type=submit]').click();user.wait_for_url(origin+'/chat'); self=api(user,'/api/user/self');assert self['role']==1;print('ordinary browser login',flush=True)
                available=api(user,'/api/user/available_models')
                assert set(available)==set(models)
                print('available models',available,flush=True)
                for model in models:
                    started=time.monotonic()
                    ses=api(user,'/api/chat/sessions',dict(model=model,title='Live '+model,max_tokens=256,context_budget=3500))
                    sid=ses['id'];user.goto(origin+'/chat?session='+str(sid));user.locator('textarea').first.fill('Calculate 13 plus 29. Reply exactly RESULT42.'); user.locator('textarea').first.press('Enter')
                    user.get_by_text('RESULT42',exact=True).last.wait_for(timeout=90000)
                    user.locator('textarea').first.fill('Now add 8 to the previous result. Reply exactly RESULT50.');user.locator('textarea').first.press('Enter');user.get_by_text('RESULT50',exact=True).last.wait_for(timeout=90000)
                    print('browser chat 2 turns passed',model,round(time.monotonic()-started,1),'seconds',flush=True)
                result=api(user,'/api/studio/runs',dict(kind='work',title='Small calculation',input='Sort the three names: Linus, Ada, Grace. Write the sorted names into the durable complete_task summary as Ada, Grace, Linus. Call complete_task to finish.',model=models[0],idempotency_key=secrets.token_hex(16),model_token_budget=3000)); rid=result['run']['id']; start=time.monotonic()
                while time.monotonic()-start<180:
                    r=api(user,f'/api/studio/runs/{rid}');st=r['run']['status']
                    if st in ['completed','failed','waiting_input','needs_reconciliation','cancelled']: break
                    time.sleep(1)
                print('work terminal',st,round(time.monotonic()-start,1),'seconds',r.get('prompt_tokens'),r.get('completion_tokens'),str(r.get('task',{}).get('summary'))[:300],flush=True);assert st=='completed'
                assert 'Ada, Grace, Linus' in r['task']['summary']
                browser.close()
                completed=True
        finally:
            try:
                if completed:
                    with sqlite3.connect(td+'/a.db') as db:
                        for row in db.execute('select model_name,upstream_protocol,status,finish_status,usage,consume_log_id,error from model_invocations order by id'):
                            print('invocation',str(row).replace(KEY,'<redacted>')[:500],flush=True)
                            if row[4]:
                                usage=json.loads(row[4]);assert usage['Input']+usage['Output']<=10000
                        rows=db.execute("select count(*) from model_invocations where status='succeeded' and finish_status='completed' and consume_log_id>0").fetchone()[0]
                        assert rows==7, f'Expected seven settled invocation rows, got {rows}'
                    with open(td+'/server.log') as server_log:
                        sizes=[(int(size),int(bound)) for size,bound in re.findall(r'live agent test guard: native bytes=(\d+) output bound=(\d+)',server_log.read())]
                    assert len(sizes)==7
                    assert all(size+bound+1024<=10000 for size,bound in sizes)
                    print('Max native body bytes:',max(size for size,_ in sizes),flush=True)
            finally:
                proc.terminate();proc.wait(timeout=10)
