/**
 * Client for the Crossrig API. A request carries the access token once the console has one.
 */

const ACCESS_TOKEN_STORAGE_KEY = 'crossrig_access_token';

/**
 * Called when the server answers 401. rejectedToken is true when the request
 * carried a token, so the server rejected it, and false when it carried none.
 */
export type UnauthorizedListener = (rejectedToken: boolean) => void;

const unauthorizedListeners = new Set<UnauthorizedListener>();

/**
 * The access token this browser tab sends. A server with CROSSRIG_AUTH_TOKEN
 * set needs it on every API call; a loopback server needs none. The token
 * lives in sessionStorage, so it ends with the tab.
 */
export function getAccessToken(): string | null {
  return window.sessionStorage.getItem(ACCESS_TOKEN_STORAGE_KEY);
}

export function setAccessToken(token: string): void {
  window.sessionStorage.setItem(ACCESS_TOKEN_STORAGE_KEY, token.trim());
}

/** Registers listener for 401 answers and returns its removal. */
export function onUnauthorized(listener: UnauthorizedListener): () => void {
  unauthorizedListeners.add(listener);
  return () => {
    unauthorizedListeners.delete(listener);
  };
}

function handleUnauthorized(sentToken: string | null): void {
  // The answer to a request sent before the user entered a new token says
  // nothing about the new token.
  if (sentToken !== getAccessToken()) {
    return;
  }
  if (sentToken !== null) {
    window.sessionStorage.removeItem(ACCESS_TOKEN_STORAGE_KEY);
  }
  unauthorizedListeners.forEach((listener) => listener(sentToken !== null));
}

/**
 * Custom error class for API errors.
 */
export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
    public detail?: unknown
  ) {
    super(message);
    this.name = 'ApiError';
  }
}

/**
 * Default React Query retry policy. A 4xx answer is final (what is missing stays missing).
 * Only server failures and network failures are retried.
 */
export function shouldRetryQuery(failureCount: number, error: Error): boolean {
  if (error instanceof ApiError && error.status >= 400 && error.status < 500) {
    return false;
  }
  return failureCount < 3;
}

export async function fetchAPI<T>(path: string, options: RequestInit = {}): Promise<T> {
  const response = await requestAPI(path, options);
  return response.json();
}

/** Sends a request and returns its successful response, with the body unread. */
export async function requestAPI(path: string, options: RequestInit = {}): Promise<Response> {
  const token = getAccessToken();
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    ...(options.headers as Record<string, string> | undefined),
  };
  if (token) {
    headers.Authorization = `Bearer ${token}`;
  }

  const response = await fetch(buildRequestUrl(path).toString(), {
    ...options,
    headers,
  });

  if (!response.ok) {
    if (response.status === 401) {
      handleUnauthorized(token);
    }
    if (response.status === 404) {
      throw new ApiError(404, 'not_found', 'Resource not found');
    }
    throw await readErrorResponse(response);
  }

  return response;
}

const MAX_ERROR_TEXT_LENGTH = 200;

interface ErrorBody {
  code?: string;
  message?: string;
  detail?: unknown;
}

/**
 * The error for a failed answer. API handlers answer JSON with a code and a
 * message. Another program on the way can answer plain text: then the message
 * is that text, or the status when the body is empty or an HTML page.
 */
async function readErrorResponse(response: Response): Promise<ApiError> {
  const text = (await response.text().catch(() => '')).trim();
  const body = parseErrorBody(text);
  if (body) {
    return new ApiError(
      response.status,
      body.code || 'error',
      body.message || 'Request failed',
      body.detail
    );
  }

  const isHtml = response.headers.get('Content-Type')?.includes('text/html') ?? false;
  if (!text || isHtml) {
    const status = `HTTP ${response.status} ${response.statusText}`.trim();
    return new ApiError(response.status, 'error', status);
  }
  const message =
    text.length > MAX_ERROR_TEXT_LENGTH ? `${text.slice(0, MAX_ERROR_TEXT_LENGTH)}…` : text;
  return new ApiError(response.status, 'error', message);
}

function parseErrorBody(text: string): ErrorBody | null {
  try {
    const value: unknown = JSON.parse(text);
    return typeof value === 'object' && value !== null ? (value as ErrorBody) : null;
  } catch {
    return null;
  }
}

function buildRequestUrl(path: string): URL {
  const url = new URL(path, window.location.origin);
  // A path such as //host/x resolves to another origin, and the request would
  // carry the access token there.
  if (url.origin !== window.location.origin) {
    throw new Error(`API path leaves this origin: ${path}`);
  }
  return url;
}
