import test from 'node:test';
import assert from 'node:assert/strict';
import { apiErrorDisplayMessage } from '../api-error-message.ts';

const messages = {
  network: '无法连接到 Faucet。',
  httpStatus: (status) => `请求失败（HTTP ${status}）。`,
  unknown: '发生错误。',
};

test('English UI keeps the API diagnostic message', () => {
  assert.equal(apiErrorDisplayMessage(409, 'Role must be inactive before permanent deletion', 'en-US', 'Could not delete role.', messages), 'Role must be inactive before permanent deletion');
});

test('Chinese UI uses its contextual fallback instead of backend English', () => {
  assert.equal(apiErrorDisplayMessage(409, 'Role must be inactive before permanent deletion', 'zh-CN', '角色必须停用后才能删除。', messages), '角色必须停用后才能删除。');
});

test('Chinese UI localizes unknown API failures without changing the response body', () => {
  assert.equal(apiErrorDisplayMessage(403, 'administrator session required', 'zh-CN', undefined, messages), '请求失败（HTTP 403）。');
});

test('Chinese UI localizes network failures', () => {
  assert.equal(apiErrorDisplayMessage(0, 'Faucet is not reachable.', 'zh-CN', undefined, messages), '无法连接到 Faucet。');
});
