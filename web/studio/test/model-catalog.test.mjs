import { test } from 'node:test';
import assert from 'node:assert/strict';
import { modelMatchesPurpose, filterModelIds, matchModel } from '../src/helpers/modelCatalog.ts';

const model = (name, category = 'unknown', fields = {}) => ({ name, category, usable: true, groups: ['default'], ...fields });

test('unknown or missing metadata retains legacy choices, without guessing names', () => {
  const ids = ['gpt-image-guess', 'chat-fallback', 'gpt-image-guess'];
  assert.deepEqual(filterModelIds(ids, undefined, 'chat'), ['gpt-image-guess', 'chat-fallback']);
  const catalog = { group: 'default', models: [model('gpt-image-guess'), model('chat-fallback')] };
  assert.deepEqual(filterModelIds(ids, catalog, 'chat'), ['gpt-image-guess', 'chat-fallback']);
});

test('filter removes unavailable and explicitly incompatible models and recommends eligible models first', () => {
  const ids = ['legacy', 'restricted', 'stale', 'image-only', 'denied', 'multi', 'recommended'];
  const catalog = { group: 'default', models: [
    model('legacy'), model('restricted', 'chat', { usable: false }), model('image-only', 'image'),
    model('denied', 'chat', { capabilities: { chat: false } }),
    model('multi', 'image', { capabilities: { chat: true } }),
    model('recommended', 'chat', { recommended: true }),
    model('not-on-endpoint', 'chat', { recommended: true }),
  ] };
  assert.deepEqual(filterModelIds(ids, catalog, 'chat'), ['recommended', 'legacy', 'multi']);
});

test('audio mode uses explicit capabilities and keeps unknown legacy routes selectable', () => {
  assert.equal(modelMatchesPurpose(model('transcriber', 'audio', { capabilities: { speech: false } }), 'audio', 'speech'), false);
  assert.equal(modelMatchesPurpose(model('multimodal', 'chat', { capabilities: { speech: true } }), 'audio', 'speech'), true);
  assert.equal(modelMatchesPurpose(model('unknown'), 'audio', 'translation'), true);
  assert.equal(modelMatchesPurpose(model('video', 'video'), 'audio', 'translation'), false);
});

test('model search matches public ID, display name, aliases and description', () => {
  const row = model('public-id', 'chat', { display_name: 'Helpful Assistant', aliases: ['Writer'], description: 'Custom model' });
  for (const query of ['PUBLIC', ' helpful ', 'WRITER', 'Custom', '']) assert.equal(matchModel(row, query), true);
  assert.equal(matchModel(row, 'unrelated'), false);
});
