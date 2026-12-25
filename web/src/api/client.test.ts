import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  ApiError,
  fetchAPI,
  getAccessToken,
  onUnauthorized,
  setAccessToken,
  shouldRetryQuery,
} from './client';

let fetchMock: ReturnType<typeof vi.fn>;

function jsonResponse(data: unknown, status = 200): Response {
  return new Response(JSON.stringify(data), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

function unauthorized(): Response {
  return jsonResponse({ code: 'unauthorized', message: 'A valid bearer token is required' }, 401);
}

function requestHeaders(call = 0): Record<string, string> {
  return (fetchMock.mock.calls[call]?.[1] as RequestInit).headers as Record<string, string>;
}

beforeEach(() => {
  fetchMock = vi.fn(async () => jsonResponse({}));
  vi.stubGlobal('fetch', fetchMock);
  window.sessionStorage.clear();
});

afterEach(() => {
  window.sessionStorage.clear();
  vi.unstubAllGlobals();
});

describe('client', () => {
  it('refuses a path that leaves this origin, so the token never goes off-site', async () => {
    setAccessToken('server-token');

    await expect(fetchAPI('//elsewhere.example/api/coding/status')).rejects.toThrow(
      'API path leaves this origin: //elsewhere.example/api/coding/status'
    );
    await expect(fetchAPI('https://elsewhere.example/api/coding/status')).rejects.toThrow(
      'API path leaves this origin'
    );

    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('sends no Authorization header without an access token', async () => {
    await fetchAPI('/api/coding/status');

    expect(requestHeaders()).toEqual({ 'Content-Type': 'application/json' });
  });

  it('sends the access token as a bearer on every request once set', async () => {
    setAccessToken('  server-token  ');

    await fetchAPI('/api/coding/status');
    await fetchAPI('/api/coding/facets');

    expect(getAccessToken()).toBe('server-token');
    expect(fetchMock).toHaveBeenCalledTimes(2);
    for (const call of [0, 1]) {
      expect(requestHeaders(call)).toMatchObject({ Authorization: 'Bearer server-token' });
    }
  });

  it('reports a 401 without a token as a missing token', async () => {
    const listener = vi.fn();
    const unsubscribe = onUnauthorized(listener);
    fetchMock.mockResolvedValue(unauthorized());

    await expect(fetchAPI('/api/coding/status')).rejects.toMatchObject({
      status: 401,
      code: 'unauthorized',
    });

    expect(listener.mock.calls).toEqual([[false]]);
    unsubscribe();
  });

  it('drops a token the server rejects and reports it as rejected', async () => {
    const listener = vi.fn();
    const unsubscribe = onUnauthorized(listener);
    setAccessToken('wrong-token');
    fetchMock.mockResolvedValue(unauthorized());

    await expect(fetchAPI('/api/coding/status')).rejects.toBeInstanceOf(ApiError);

    expect(listener.mock.calls).toEqual([[true]]);
    expect(getAccessToken()).toBeNull();
    unsubscribe();
  });

  it('ignores a 401 for a token the user has replaced since the request went out', async () => {
    const listener = vi.fn();
    const unsubscribe = onUnauthorized(listener);
    setAccessToken('old-token');
    let answer: (response: Response) => void = () => {};
    fetchMock.mockReturnValue(new Promise<Response>((resolve) => (answer = resolve)));

    const request = fetchAPI('/api/coding/status');
    setAccessToken('new-token');
    answer(unauthorized());
    await expect(request).rejects.toBeInstanceOf(ApiError);

    expect(listener).not.toHaveBeenCalled();
    expect(getAccessToken()).toBe('new-token');
    unsubscribe();
  });

  it('stops calling a listener after it unsubscribes', async () => {
    const listener = vi.fn();
    onUnauthorized(listener)();
    fetchMock.mockResolvedValue(unauthorized());

    await expect(fetchAPI('/api/coding/status')).rejects.toBeInstanceOf(ApiError);

    expect(listener).not.toHaveBeenCalled();
  });

  it('retries server and network failures but never a 4xx answer', () => {
    expect(shouldRetryQuery(0, new ApiError(404, 'not_found', 'Resource not found'))).toBe(false);
    expect(shouldRetryQuery(0, new ApiError(400, 'invalid_request', 'Bad id'))).toBe(false);
    expect(shouldRetryQuery(0, new ApiError(401, 'unauthorized', 'A valid bearer token is required'))).toBe(false);
    expect(shouldRetryQuery(0, new ApiError(503, 'error', 'Unavailable'))).toBe(true);
    expect(shouldRetryQuery(0, new TypeError('Failed to fetch'))).toBe(true);
    expect(shouldRetryQuery(3, new TypeError('Failed to fetch'))).toBe(false);
  });

  it('keeps the code, message and detail of a JSON error answer', async () => {
    fetchMock.mockResolvedValue(
      jsonResponse({ code: 'too_large', message: 'Too many', detail: { max: 5 } }, 422)
    );

    await expect(fetchAPI('/api/coding/status')).rejects.toMatchObject({
      status: 422,
      code: 'too_large',
      message: 'Too many',
      detail: { max: 5 },
    });
  });

  it('reports the text of a plain-text error answer, trimmed and limited', async () => {
    const reason = 'The proxy did not take this address';
    fetchMock.mockResolvedValueOnce(
      new Response(`${reason}\n`, { status: 400, headers: { 'Content-Type': 'text/plain' } })
    );
    fetchMock.mockResolvedValueOnce(
      new Response('x'.repeat(500), { status: 500, headers: { 'Content-Type': 'text/plain' } })
    );

    await expect(fetchAPI('/api/coding/findings/x')).rejects.toMatchObject({
      status: 400,
      message: reason,
    });
    await expect(fetchAPI('/api/coding/status')).rejects.toMatchObject({
      status: 500,
      message: `${'x'.repeat(200)}…`,
    });
  });

  it('reports the status of an error answer with no text or an HTML page', async () => {
    fetchMock.mockResolvedValueOnce(new Response('', { status: 502, statusText: 'Bad Gateway' }));
    fetchMock.mockResolvedValueOnce(
      new Response('<html><body>Proxy error</body></html>', {
        status: 503,
        headers: { 'Content-Type': 'text/html' },
      })
    );

    await expect(fetchAPI('/api/coding/status')).rejects.toMatchObject({
      status: 502,
      message: 'HTTP 502 Bad Gateway',
    });
    await expect(fetchAPI('/api/coding/status')).rejects.toMatchObject({
      status: 503,
      message: 'HTTP 503',
    });
  });
});
