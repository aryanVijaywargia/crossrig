import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { App } from './App';
import { createSampleApi } from './pages/coding/fixture/sampleApi';

const SERVER_TOKEN = 'server-token';
const FIRST_VISIT = 'Read my sessions';

let requests: { path: string; authorization?: string }[];
/** The token the fake server requires; null serves every request (loopback). */
let serverToken: string | null;

async function fakeServer(input: RequestInfo | URL, init?: RequestInit) {
  const path = new URL(String(input), 'http://localhost').pathname;
  const authorization = (init?.headers as Record<string, string> | undefined)?.Authorization;
  requests.push({ path, authorization });
  const answer = (status: number, body: unknown) =>
    new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
  if (serverToken !== null && authorization !== `Bearer ${serverToken}`) {
    return answer(401, { code: 'unauthorized', message: 'A valid bearer token is required' });
  }
  if (path === '/api/coding/status') {
    return answer(200, await createSampleApi({ firstVisit: true }).getStatus());
  }
  return answer(404, { code: 'not_found', message: 'nothing here' });
}

function renderApp(path: string) {
  window.history.replaceState(null, '', path);
  return render(<App />);
}

beforeEach(() => {
  requests = [];
  serverToken = null;
  window.scrollTo = vi.fn();
  vi.stubGlobal('fetch', vi.fn(fakeServer));
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  window.history.replaceState(null, '', '/');
  window.sessionStorage.clear();
  window.localStorage.clear();
});

describe('App', () => {
  it('opens the pages at /, and asks for nothing but the status before the consent', async () => {
    renderApp('/');

    expect(await screen.findByRole('button', { name: FIRST_VISIT })).toBeInTheDocument();
    expect(window.location.pathname).toBe('/agents');
    expect(new Set(requests.map(({ path }) => path))).toEqual(new Set(['/api/coding/status']));
    expect(requests.every(({ authorization }) => authorization === undefined)).toBe(true);
    expect(screen.queryByRole('heading', { name: 'Enter access token' })).not.toBeInTheDocument();
  });

  it('asks for the access token on a 401 and makes no further API calls', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    serverToken = SERVER_TOKEN;
    renderApp('/agents');

    expect(await screen.findByRole('heading', { name: 'Enter access token' })).toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    const requestsAtPrompt = requests.length;
    await act(async () => {
      await vi.advanceTimersByTimeAsync(60_000);
    });
    expect(requests).toHaveLength(requestsAtPrompt);
  });

  it('asks again after a wrong token and sends the right one on every request', async () => {
    const user = userEvent.setup();
    serverToken = SERVER_TOKEN;
    renderApp('/agents');

    await user.type(await screen.findByLabelText('Access token'), 'wrong-token');
    await user.click(screen.getByRole('button', { name: 'Continue' }));

    expect(await screen.findByRole('alert')).toHaveTextContent('The server did not accept that token.');
    expect(window.sessionStorage.getItem('continua_access_token')).toBeNull();

    const before = requests.length;
    await user.type(screen.getByLabelText('Access token'), SERVER_TOKEN);
    await user.click(screen.getByRole('button', { name: 'Continue' }));

    expect(await screen.findByRole('button', { name: FIRST_VISIT })).toBeInTheDocument();
    expect(requests.length).toBeGreaterThan(before);
    expect(
      requests.slice(before).every(({ authorization }) => authorization === `Bearer ${SERVER_TOKEN}`)
    ).toBe(true);
  });

  it('shows the token screen when the server starts to refuse the polls', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    renderApp('/agents');
    expect(await screen.findByRole('button', { name: FIRST_VISIT })).toBeInTheDocument();

    serverToken = SERVER_TOKEN;
    await act(async () => {
      await vi.advanceTimersByTimeAsync(60_000);
    });
    await waitFor(() =>
      expect(screen.getByRole('heading', { name: 'Enter access token' })).toBeInTheDocument()
    );
  });
});
