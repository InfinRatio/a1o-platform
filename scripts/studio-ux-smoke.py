#!/usr/bin/env python3
"""Optional browser smoke for the Studio build using synthetic API fixtures.

Run npm run build --prefix web/studio, install Python Playwright & Chromium,
then run python scripts/studio-ux-smoke.py. No upstream or actual account needed.
"""
from functools import partial
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import threading
import os
from urllib.parse import urlparse, parse_qs

from playwright.sync_api import sync_playwright, expect

DIST = Path(__file__).resolve().parents[1] / 'web' / 'build' / 'studio'
assert (DIST / 'index.html').is_file(), 'Build Studio first'

class SPA(SimpleHTTPRequestHandler):
    def do_GET(self):
        candidate = DIST / urlparse(self.path).path.lstrip('/')
        if not candidate.is_file():
            self.path = '/index.html'
        return super().do_GET()

    def log_message(self, *_):
        pass

server = ThreadingHTTPServer(('127.0.0.1', 0), partial(SPA, directory=str(DIST)))
threading.Thread(target=server.serve_forever, daemon=True).start()
session = dict(id=1, title='Fixture conversation', model='fixture', system_prompt='', temperature=None,
               top_p=None, max_tokens=1024, sandbox_enabled=False, context_budget=0, skill_ids=[],
               agent_version_id=0, updated_time=1000, pinned=False, archived=False, project='')
calls = []
uploaded = []

def route_api(route):
    req = route.request
    url = urlparse(req.url)
    path, method = url.path, req.method
    if path == '/api/status':
        data = dict(initialized=True, system_name='Fixture', display_in_currency=True, quota_per_unit=500000)
    elif path == '/api/user/self':
        data = dict(id=12, username='fixture', role=1, quota=1000000)
    elif path == '/api/user/available_models':
        data = ['fixture']
    elif path == '/api/studio/models':
        data = dict(group='default', models=[dict(name='fixture', category='chat', usable=True, groups=['default'], price=dict(input=1000, output=2000))])
    elif path == '/api/chat/sessions' and method == 'GET':
        calls.append(('search', parse_qs(url.query).get('q', [''])[0]))
        data = [session]
    elif path == '/api/chat/sessions/1' and method == 'PUT':
        payload = req.post_data_json
        session.update(payload.get('organization', {}))
        calls.append(('organize', payload))
        data = session
    elif path == '/api/chat/sessions/1/messages':
        data = [dict(id=1, session_id=1, role='user', content='fixture content', created_time=1),
                dict(id=2, session_id=1, role='assistant', content='fixture response', created_time=2)]
    elif path == '/api/chat/bootstrap':
        data = dict(max_file_bytes=1<<20, max_text_file_bytes=256<<10, max_tool_iterations=8, budget=0)
    elif path == '/api/chat/files' and method == 'POST':
        name = f'upload{len(uploaded)+1}.txt'
        data = dict(id=len(uploaded)+10, name=name, kind='text', size=5)
        uploaded.append(data)
    elif path == '/api/chat/files':
        data = uploaded
    elif path.startswith('/api/agents'):
        data = dict(builtin=[], mine=[])
    elif path == '/api/studio/runs' and method == 'POST':
        calls.append(('createWork', req.post_data_json))
        data = dict(run=dict(task_id=9), task=dict(id=9))
    elif path == '/api/studio/tasks/9':
        data = dict(task=dict(id=9,title='Synthetic task',created_time=1,status='active'),runs=[])
    else:
        data = []
    route.fulfill(json={'success': True, 'data': data})

try:
    with sync_playwright() as pw:
        browser = pw.chromium.launch(executable_path=os.environ.get('CHROMIUM_PATH'), args=['--no-sandbox'])
        page = browser.new_page(viewport={'width': 390, 'height': 844}, locale='en-US', has_touch=True, is_mobile=True)
        page.route('**/api/**', route_api)
        page.goto(f'http://127.0.0.1:{server.server_port}/?lng=en')
        page.locator('#home-draft').fill('Review this question')
        page.get_by_role('button', name='Start chat', exact=True).click()
        expect(page.locator('textarea').first).to_have_value('Review this question')
        page.get_by_role('button', name='Conversation history').first.click()
        expect(page.get_by_role('dialog')).to_be_visible()
        page.get_by_role('searchbox').last.fill('fixture content')
        expect(page.get_by_role('button', name='Fixture conversation').last).to_be_visible()
        assert ('search', 'fixture content') in calls
        page.get_by_role('button', name='Fixture conversation').last.click()
        expect(page.get_by_text('fixture response')).to_be_visible()
        page.locator('input[type=file]').set_input_files([
            {'name':'first.txt','mimeType':'text/plain','buffer':b'first'},
            {'name':'second.txt','mimeType':'text/plain','buffer':b'second'},
        ])
        expect(page.get_by_text('upload1.txt')).to_be_visible()
        expect(page.get_by_text('upload2.txt')).to_be_visible()
        assert len(uploaded) == 2
        page.get_by_role('button', name='Conversation history').first.click()
        page.get_by_role('button', name='Conversation actions').last.click()
        page.get_by_role('menuitem', name='Pin', exact=True).click()
        expect(page.get_by_role('button', name='Fixture conversation').last).to_be_visible()
        assert session['pinned'] is True
        page.goto(f'http://127.0.0.1:{server.server_port}/?lng=en')
        page.locator('#home-draft').fill('Run a task')
        page.get_by_role('button', name='Run a background task', exact=True).click()
        expect(page.locator('#work-goal')).to_have_value('Run a task')
        page.locator('#work-token-budget').fill('1000')
        page.locator('#work-quota-budget').fill('0.2')
        page.locator('[data-slot=dialog-footer] button').click()
        page.wait_for_url('**/work/9')
        payload = next(p for k,p in calls if k=='createWork')
        assert payload['model_token_budget'] == 1000 and payload['model_quota_budget'] == 100000
        browser.close()
        print('Studio mobile chat, home draft, search, attachments, pin and Work budget smoke passed')
finally:
    server.shutdown()
