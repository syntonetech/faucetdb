import test from 'node:test';
import assert from 'node:assert/strict';
import { publicMCPEndpoint } from '../mcp-endpoint.ts';

test('MCP endpoint preserves the browser origin scheme for HTTP and HTTPS', () => {
  assert.equal(publicMCPEndpoint('http://127.0.0.1:8080'), 'http://127.0.0.1:8080/mcp');
  assert.equal(publicMCPEndpoint('https://faucet.example.test'), 'https://faucet.example.test/mcp');
});
