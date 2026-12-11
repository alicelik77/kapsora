import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { createKapsoraClient } from '../client';
import { createOperations } from '../operations';
import { createMockServer } from './node';

const BASE = 'http://mock.test:5181';
const URL = `${BASE}/api/v1/session/login`;
const GOOD = JSON.stringify({ username: 'admin.a', password: 'demo parola 2026 kapsora' });
const { api, server } = createMockServer();

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
afterEach(() => api.reset());
afterAll(() => server.close());

function login(
  body: string,
  headers: Record<string, string> = { 'Content-Type': 'application/json' },
) {
  // Byte bodies let the tests exercise absent Content-Type; fetch assigns text/plain to strings.
  return fetch(URL, { method: 'POST', headers, body: new TextEncoder().encode(body) });
}

async function code(response: Response): Promise<string> {
  return ((await response.json()) as { code: string }).code;
}

describe('mock login request integrity', () => {
  it.each([
    ['absent', {}, 415, 'UNSUPPORTED_MEDIA_TYPE'],
    ['text JSON', { 'Content-Type': 'text/plain' }, 415, 'UNSUPPORTED_MEDIA_TYPE'],
    [
      'form',
      { 'Content-Type': 'application/x-www-form-urlencoded' },
      415,
      'UNSUPPORTED_MEDIA_TYPE',
    ],
    [
      'multiple',
      { 'Content-Type': 'application/json, application/json' },
      415,
      'UNSUPPORTED_MEDIA_TYPE',
    ],
    [
      'wrong charset',
      { 'Content-Type': 'application/json; charset=iso-8859-1' },
      415,
      'UNSUPPORTED_MEDIA_TYPE',
    ],
    ['unknown field', { 'Content-Type': 'application/json' }, 400, 'INVALID_REQUEST_BODY'],
  ] as const)(
    'refuses %s without replacing the current session',
    async (name, headers, status, expected) => {
      api.signIn('both.ab');
      const oldSession = api.session;
      const body =
        name === 'unknown field'
          ? '{"username":"admin.a","password":"demo parola 2026 kapsora","extra":1}'
          : GOOD;
      const response = await login(body, headers);
      expect(response.status).toBe(status);
      expect(await code(response)).toBe(expected);
      expect(api.session).toBe(oldSession);
    },
  );

  it.each([
    '',
    'null',
    '[]',
    '{}',
    '{',
    `${GOOD} {}`,
    `${GOOD} garbage`,
    `${GOOD}${' '.repeat(4097)}`,
  ])('rejects malformed, non-object or trailing input while preserving a session', async (body) => {
    api.signIn('both.ab');
    const oldSession = api.session;
    const response = await login(body);
    expect(response.status).toBe(400);
    expect(await code(response)).toBe('INVALID_REQUEST_BODY');
    expect(api.session).toBe(oldSession);
  });

  it.each([
    ['foreign', 'https://foreign.test', 'same-origin'],
    ['sibling', 'http://sibling.mock.test:5181', 'same-site'],
    ['wrong port', 'http://mock.test:5182', 'same-site'],
    ['null', 'null', 'cross-site'],
    ['multiple', `${BASE}, ${BASE}`, 'same-origin'],
    ['path', `${BASE}/path`, 'same-origin'],
    ['malformed', 'http://[', 'same-origin'],
    ['empty port', 'http://mock.test:', 'same-origin'],
    ['contradictory', BASE, 'cross-site'],
  ])('refuses %s origin metadata before session replacement', async (_, origin, fetchSite) => {
    api.signIn('both.ab');
    const oldSession = api.session;
    const response = await login(GOOD, {
      'Content-Type': 'application/json',
      Origin: origin,
      'Sec-Fetch-Site': fetchSite,
    });
    expect(response.status).toBe(403);
    expect(await code(response)).toBe('LOGIN_ORIGIN_REJECTED');
    expect(api.session).toBe(oldSession);
  });

  it.each([
    ['Unicode hostname', 'http://xn--bcher-kva.test:5181', 'http://bücher.test:5181'],
    ['IPv4 shorthand', 'http://127.0.0.1:5181', 'http://127.1:5181'],
  ])('rejects %s before URL canonicalization', async (_, requestOrigin, suppliedOrigin) => {
    api.signIn('both.ab');
    const oldSession = api.session;
    const response = await fetch(`${requestOrigin}/api/v1/session/login`, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        Origin: suppliedOrigin,
        'Sec-Fetch-Site': 'same-origin',
      },
      body: GOOD,
    });
    expect(response.status).toBe(403);
    expect(await code(response)).toBe('LOGIN_ORIGIN_REJECTED');
    expect(api.session).toBe(oldSession);
  });

  it.each(['same-site', 'cross-site'])('rejects %s Fetch Metadata without Origin', async (site) => {
    api.signIn('both.ab');
    const oldSession = api.session;
    const response = await login(GOOD, {
      'Content-Type': 'application/json',
      'Sec-Fetch-Site': site,
      'X-Forwarded-Host': 'mock.test:5181',
      'X-Forwarded-Proto': 'http',
    });
    expect(response.status).toBe(403);
    expect(await code(response)).toBe('LOGIN_ORIGIN_REJECTED');
    expect(api.session).toBe(oldSession);
  });

  it('accepts same-origin metadata, charset, whitespace, and rotates the session', async () => {
    api.signIn('both.ab');
    const oldSession = api.session!;
    oldSession.stepUpExpiresAt = '2099-01-01T00:00:00Z';
    const response = await login(`  ${GOOD} \n`, {
      'Content-Type': 'application/json; charset=utf-8',
      Origin: BASE,
      'Sec-Fetch-Site': 'same-origin',
      'X-Forwarded-Host': 'foreign.test',
      'X-Forwarded-Proto': 'https',
    });
    expect(response.status).toBe(200);
    expect(api.session).not.toBe(oldSession);
    expect(api.session?.account.username).toBe('admin.a');
    expect(api.session?.csrfToken).not.toBe(oldSession.csrfToken);
    expect(api.session?.stepUpExpiresAt).toBeNull();
  });

  it('allows native JSON without Origin and preserves a session after bad credentials', async () => {
    api.signIn('both.ab');
    const oldSession = api.session;
    const bad = await login('{"username":"admin.a","password":"wrong"}');
    expect(bad.status).toBe(401);
    expect(api.session).toBe(oldSession);
    expect((await fetch(`${BASE}/api/v1/session`)).status).toBe(200);
    expect((await login(GOOD)).status).toBe(200);
  });

  it('keeps the shared browser client on same-origin credentials and JSON without synthetic Origin', async () => {
    let captured: Request | undefined;
    const fetchImpl: typeof fetch = async (input, init) => {
      captured = new Request(input, init);
      return new Response(JSON.stringify({ csrfToken: 'csrf-demo' }), {
        headers: { 'Content-Type': 'application/json' },
      });
    };
    const client = createKapsoraClient({ baseUrl: BASE, fetch: fetchImpl });
    await createOperations(client).session.login('admin.a', 'demo parola 2026 kapsora');
    expect(captured?.credentials).toBe('same-origin');
    expect(captured?.headers.get('Content-Type')).toContain('application/json');
    expect(captured?.headers.has('Origin')).toBe(false);
  });
});
