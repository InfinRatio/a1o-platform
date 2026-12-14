const assert = require('node:assert/strict');
const { chromium } = require('playwright');
const origin = process.argv[2];
assert.match(origin, /^http:\/\/127\.0\.0\.1:\d+$/);

(async () => {
  const provider = require('node:http').createServer(async (req, res) => {
    let raw = '';
    for await (const chunk of req) raw += chunk;
    const input = JSON.parse(raw);
    if (req.url.endsWith('/responses') && input.model === 'gpt-4o') {
      const response = {
        id: 'resp_fixture',
        object: 'response',
        status: 'completed',
        model: input.model,
        output: [
          {
            type: 'message',
            id: 'msg_1',
            status: 'completed',
            role: 'assistant',
            content: [
              { type: 'output_text', text: 'fixture-ok', annotations: [] },
            ],
          },
        ],
        usage: { input_tokens: 12, output_tokens: 4 },
      };
      res.writeHead(200, { 'Content-Type': 'text/event-stream' });
      res.end(
        'data: ' +
          JSON.stringify({ type: 'response.completed', response }) +
          '\n\n',
      );
      return;
    }
    if (!req.url.endsWith('/chat/completions') || input.model !== 'gpt-4o') {
      res.writeHead(400).end();
      return;
    }
    if (input.messages[0].content === 'fail') {
      res.writeHead(429, { 'Content-Type': 'application/json' }).end(
        JSON.stringify({
          error: { message: 'fixture error', type: 'rate_limit_error' },
        }),
      );
      return;
    }
    const output = { role: 'assistant', content: 'fixture-ok' };
    const body = {
      id: 'chatcmpl-fixture',
      model: 'gpt-4o',
      created: 123456,
      object: input.stream ? 'chat.completion.chunk' : 'chat.completion',
      choices: [
        {
          index: 0,
          [input.stream ? 'delta' : 'message']: output,
          finish_reason: 'stop',
        },
      ],
      usage: { prompt_tokens: 12, completion_tokens: 4, total_tokens: 16 },
    };
    if (input.stream) {
      res.writeHead(200, { 'Content-Type': 'text/event-stream' });
      res.end('data: ' + JSON.stringify(body) + '\n\ndata: [DONE]\n\n');
    } else
      res
        .writeHead(200, { 'Content-Type': 'application/json' })
        .end(JSON.stringify(body));
  });
  const browser = await chromium.launch({
    executablePath: process.env.CHROME_BIN,
    chromiumSandbox: true,
  });
  try {
    await new Promise((resolve) => provider.listen(0, '127.0.0.1', resolve));
    const page = await browser.newPage({
      locale: 'zh-CN',
      viewport: { width: 1366, height: 800 },
    });
    page.setDefaultTimeout(9000);
    const errors = [];
    page.on('pageerror', (e) => errors.push(e.message));
    await page.route('**/*', (route) =>
      new URL(route.request().url()).origin === origin
        ? route.continue()
        : route.abort(),
    );
    const visit = (path) => page.goto(origin + path);
    const visible = (text) =>
      page.getByText(text, { exact: true }).first().waitFor();
    const snap = async (name) => {
      if (process.env.SCREENSHOTS)
        await page.screenshot({
          path: process.env.SCREENSHOTS + '/' + name + '.png',
        });
    };
    await visit('/admin/setup');
    for (const [field, value] of Object.entries({
      code: process.env.SETUP_CODE,
      username: 'owner',
      password: process.env.TEST_PASSWORD,
      confirm: process.env.TEST_PASSWORD,
    }))
      await page.locator('#' + field).fill(value);
    await page.locator('button[type=submit]').click();
    await page.waitForURL('**/admin/dashboard');
    await visible('首次调用指南');
    await snap('overview');
    await visit('/admin/setting');
    await page.getByRole('tab', { name: '运行诊断' }).click();
    await page
      .getByText(/sqlite/)
      .first()
      .waitFor();
    await snap('checks');
    await visit('/');
    await page.getByText(/站点尚无已启用的模型/).waitFor();
    await snap('home');
    await visit('/chat');
    await page.getByText(/当前分组没有可用模型/).waitFor();
    assert.equal(
      await page.getByRole('button', { name: '新建会话' }).first().isDisabled(),
      true,
    );
    for (const key of ['ModelRatio', 'CompletionRatio']) {
      const updated = await page.evaluate(
        async (key) =>
          (
            await fetch('/api/option/', {
              method: 'PUT',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({
                key,
                value: JSON.stringify({ 'gpt-4o': 1 }),
              }),
            })
          ).json(),
        key,
      );
      assert.equal(updated.success, true);
    }
    await visit('/admin/channel/add');
    await page.getByPlaceholder('请输入名称', { exact: true }).fill('fixture');
    await page
      .getByPlaceholder(/第三方上游/)
      .fill('http://127.0.0.1:' + provider.address().port);
    await page.getByPlaceholder('输入自定义模型名称').fill('gpt-4o');
    await page.getByPlaceholder('输入自定义模型名称').press('Enter');
    await page.getByPlaceholder('请输入渠道对应的鉴权密钥').fill('fixture');
    const saved = page.waitForResponse(
      (r) =>
        r.url() === origin + '/api/channel/' && r.request().method() === 'POST',
    );
    await page.getByRole('button', { name: /提\s*交/ }).click();
    assert.equal((await (await saved).json()).success, true);
    await visit('/admin/channel');
    await visible('fixture');
    await snap('channels');
    await visit('/models');
    await visible('gpt-4o');
    await visit('/account');
    await page.getByRole('button', { name: '新建密钥' }).click();
    await page.locator('#token-name').fill('desktop-test');
    const created = page.waitForResponse(
      (r) =>
        r.url() === origin + '/api/token/' && r.request().method() === 'POST',
    );
    await page.getByRole('button', { name: '保存' }).click();
    const token = (await (await created).json()).data;
    const balance = async () =>
      page.evaluate(
        async () => (await (await fetch('/api/user/self')).json()).data.quota,
      );
    const before = await balance();
    for (const mode of ['sync', 'stream', 'fail']) {
      const result = await page.request.post(origin + '/v1/chat/completions', {
        headers: { Authorization: 'Bearer sk-' + token.key },
        data: {
          model: 'gpt-4o',
          messages: [{ role: 'user', content: mode }],
          stream: mode === 'stream',
          max_tokens: 32,
        },
      });
      const body = await result.text();
      assert.equal(result.status(), mode === 'fail' ? 429 : 200, body);
      if (mode !== 'fail') assert.match(body, /fixture-ok/);
      if (mode === 'stream') assert.match(body, /\[DONE\]/);
      assert.equal(before - (await balance()), mode === 'sync' ? 16 : 32);
    }
    await page.getByText('desktop-test').first().waitFor();
    await visit('/chat');
    const start = page.getByRole('button', { name: '新建会话' }).last();
    await start.waitFor();
    await page.waitForFunction(() =>
      Array.from(document.querySelectorAll('button')).some(
        (button) => button.textContent.includes('新建会话') && !button.disabled,
      ),
    );
    await snap('welcome');
    await start.click();
    await page.waitForURL(/session=\d+/);
    await page.locator('textarea').first().waitFor();
    await snap('chat');
    await page.locator('textarea').first().fill('hello');
    await page.locator('textarea').first().press('Enter');
    try {
      await page.getByText('fixture-ok').first().waitFor();
    } catch (error) {
      await snap('chat-error');
      throw error;
    }
    await snap('answer');
    await visit('/chat');
    await page.getByRole('button', { name: '新建会话' }).last().waitFor();
    await page.waitForFunction(() =>
      Array.from(document.querySelectorAll('button')).some(
        (button) => button.textContent.includes('新建会话') && !button.disabled,
      ),
    );
    await page.locator('textarea').first().fill('first message');
    await page.locator('textarea').first().press('Enter');
    await page.waitForURL(/session=\d+/);
    await page.getByText('fixture-ok').first().waitFor();
    assert.deepEqual(errors, []);
    console.log(
      'Desktop bootstrap, diagnostics, channel, catalog, key, sync, SSE, failure accounting and chat session passed',
    );
  } finally {
    provider.close();
    await browser.close();
  }
})().catch((err) => {
  console.error(err);
  process.exitCode = 1;
});
