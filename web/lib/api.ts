import type {
  ApiErrorBody,
  ChatMessage,
  Comparison,
  Job,
  PlayerAnalysis,
} from "./types";

// The browser always talks to the same origin. next.config.ts rewrites
// /api/* to the Go API, so deployment and local development share one path
// and no CORS behaviour is required in the browser.
const API_ROOT = "/api/v1";

export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly details?: Record<string, unknown>;
  readonly retryAfterSeconds?: number;

  constructor(
    status: number,
    body: Partial<ApiErrorBody> | undefined,
    retryAfterSeconds?: number,
  ) {
    super(body?.message ?? "Something went wrong. Please try again.");
    this.name = "ApiError";
    this.status = status;
    this.code = body?.code ?? "internal_error";
    this.details = body?.details;
    this.retryAfterSeconds = retryAfterSeconds;
  }
}

interface RequestOptions {
  method?: "GET" | "POST";
  body?: unknown;
  signal?: AbortSignal;
}

function parseRetryAfter(value: string | null): number | undefined {
  if (!value) return undefined;
  const seconds = Number(value);
  if (Number.isFinite(seconds)) return Math.max(0, Math.ceil(seconds));
  const date = Date.parse(value);
  if (Number.isNaN(date)) return undefined;
  return Math.max(0, Math.ceil((date - Date.now()) / 1000));
}

async function request<T>(
  path: string,
  { method = "GET", body, signal }: RequestOptions = {},
): Promise<T> {
  const headers: Record<string, string> = { Accept: "application/json" };
  if (body !== undefined) headers["Content-Type"] = "application/json";

  const response = await fetch(`${API_ROOT}${path}`, {
    method,
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
    cache: "no-store",
    signal,
  });

  if (!response.ok) {
    let parsed: ApiErrorBody | undefined;
    try {
      const decoded = (await response.json()) as { error?: ApiErrorBody };
      parsed = decoded.error;
    } catch {
      // Non-JSON errors (a proxy 502 page, for example) still get a status.
    }
    throw new ApiError(
      response.status,
      parsed,
      parseRetryAfter(response.headers.get("Retry-After")),
    );
  }

  return (await response.json()) as T;
}

function isMissingAnalysis(error: unknown): boolean {
  return (
    error instanceof ApiError &&
    error.status === 404 &&
    (error.code === "analysis_not_found" || error.code === "player_not_found")
  );
}

/** Returns null when the player has no published analysis yet. */
export async function getAnalysis(
  username: string,
  timeClass?: string,
  signal?: AbortSignal,
): Promise<PlayerAnalysis | null> {
  try {
    return await request<PlayerAnalysis>(
      `/players/${encodeURIComponent(username)}/analysis${timeClassQuery(timeClass)}`,
      { signal },
    );
  } catch (error) {
    if (isMissingAnalysis(error)) return null;
    throw error;
  }
}

function timeClassQuery(timeClass?: string): string {
  return timeClass ? `?time_class=${encodeURIComponent(timeClass)}` : "";
}

export type AnalyzeResponse =
  | { kind: "analysis"; analysis: PlayerAnalysis }
  | { kind: "job"; job: Job };

/** Returns a current analysis or starts a background job. */
export async function analyze(
  username: string,
  timeClass?: string,
  signal?: AbortSignal,
): Promise<AnalyzeResponse> {
  const response = await fetch(
    `${API_ROOT}/players/${encodeURIComponent(username)}/analyze${timeClassQuery(timeClass)}`,
    { method: "POST", headers: { Accept: "application/json" }, signal },
  );

  if (response.status === 200) {
    return {
      kind: "analysis",
      analysis: (await response.json()) as PlayerAnalysis,
    };
  }
  if (response.status === 202) {
    return { kind: "job", job: (await response.json()) as Job };
  }

  let parsed: ApiErrorBody | undefined;
  try {
    const decoded = (await response.json()) as { error?: ApiErrorBody };
    parsed = decoded.error;
  } catch {
    // Ignore a non-JSON body.
  }
  throw new ApiError(
    response.status,
    parsed,
    parseRetryAfter(response.headers.get("Retry-After")),
  );
}

export function getJob(id: number, signal?: AbortSignal): Promise<Job> {
  return request<Job>(`/jobs/${id}`, { signal });
}

export type RefreshResponse =
  | { kind: "up_to_date"; can_refresh_at?: string | null }
  | { kind: "job"; job: Job };

export async function refresh(
  username: string,
  timeClass?: string,
  signal?: AbortSignal,
): Promise<RefreshResponse> {
  const response = await fetch(
    `${API_ROOT}/players/${encodeURIComponent(username)}/refresh${timeClassQuery(timeClass)}`,
    { method: "POST", headers: { Accept: "application/json" }, signal },
  );

  if (response.status === 200) {
    const decoded = (await response.json()) as {
      status?: string;
      can_refresh_at?: string | null;
    };
    return { kind: "up_to_date", can_refresh_at: decoded.can_refresh_at };
  }
  if (response.status === 202) {
    return { kind: "job", job: (await response.json()) as Job };
  }

  let parsed: ApiErrorBody | undefined;
  try {
    const decoded = (await response.json()) as { error?: ApiErrorBody };
    parsed = decoded.error;
  } catch {
    // Ignore a non-JSON body.
  }
  throw new ApiError(
    response.status,
    parsed,
    parseRetryAfter(response.headers.get("Retry-After")),
  );
}

export function compare(
  a: string,
  b: string,
  signal?: AbortSignal,
): Promise<Comparison> {
  const query = new URLSearchParams({ a, b });
  return request<Comparison>(`/compare?${query.toString()}`, { signal });
}

export interface FeedbackInput {
  message: string;
  rating?: number;
}

export function sendFeedback(input: FeedbackInput): Promise<{ status: string }> {
  return request<{ status: string }>("/feedback", {
    method: "POST",
    body: input,
  });
}

export interface StreamChatOptions {
  messages: ChatMessage[];
  timeClass?: string;
  signal?: AbortSignal;
  onDelta: (text: string) => void;
  onError?: (message: string) => void;
  onDone?: () => void;
}

interface SseEvent {
  event: string;
  data: string;
}

function parseEvent(raw: string): SseEvent | null {
  let event = "message";
  const data: string[] = [];
  for (const line of raw.split("\n")) {
    if (line.startsWith("event:")) event = line.slice(6).trim();
    else if (line.startsWith("data:")) data.push(line.slice(5).trimStart());
  }
  if (data.length === 0 && event === "message") return null;
  return { event, data: data.join("\n") };
}

/**
 * Streams the coach answer over SSE. The server sends `delta`, `error` and
 * `done` events; unknown events (including heartbeats) are ignored.
 */
export async function streamChat(
  username: string,
  { messages, timeClass, signal, onDelta, onError, onDone }: StreamChatOptions,
): Promise<void> {
  const response = await fetch(
    `${API_ROOT}/players/${encodeURIComponent(username)}/chat${timeClassQuery(timeClass)}`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json", Accept: "text/event-stream" },
      body: JSON.stringify({ messages }),
      signal,
    },
  );

  if (!response.ok) {
    let parsed: ApiErrorBody | undefined;
    try {
      const decoded = (await response.json()) as { error?: ApiErrorBody };
      parsed = decoded.error;
    } catch {
      // Ignore a non-JSON body.
    }
    throw new ApiError(
      response.status,
      parsed,
      parseRetryAfter(response.headers.get("Retry-After")),
    );
  }
  if (!response.body) {
    throw new ApiError(502, {
      code: "provider_error",
      message: "The coach could not start an answer. Please try again.",
    });
  }

  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";

  const dispatch = (raw: string) => {
    const parsed = parseEvent(raw);
    if (!parsed) return;
    if (parsed.event === "delta") {
      try {
        const payload = JSON.parse(parsed.data) as { text?: string };
        if (payload.text) onDelta(payload.text);
      } catch {
        // A malformed delta is ignored rather than shown as garbage.
      }
      return;
    }
    if (parsed.event === "error") {
      let message = "The coach hit a problem. Please try again.";
      try {
        const payload = JSON.parse(parsed.data) as {
          code?: string;
          message?: string;
        };
        if (payload.message) message = payload.message;
        if (payload.code === "coach_timeout") {
          message =
            "The coach took too long to answer. Please try a shorter question.";
        }
      } catch {
        // Keep the friendly default.
      }
      onError?.(message);
      return;
    }
  };

  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true }).replace(/\r\n/g, "\n");
      let boundary = buffer.indexOf("\n\n");
      while (boundary !== -1) {
        const raw = buffer.slice(0, boundary);
        buffer = buffer.slice(boundary + 2);
        dispatch(raw);
        boundary = buffer.indexOf("\n\n");
      }
    }
    buffer += decoder.decode();
    if (buffer.trim()) dispatch(buffer);
    onDone?.();
  } finally {
    reader.releaseLock();
  }
}

/** Turns any thrown value into a sentence a person can act on. */
export function friendlyError(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.status === 429) {
      const seconds = error.retryAfterSeconds;
      if (typeof seconds === "number" && seconds > 0) {
        return `Zugzwang. Try again in ${formatRetry(seconds)}.`;
      }
      return "Zugzwang. You are asking a little too quickly. Try again soon.";
    }
    if (error.status === 503) {
      return "The upstream service is busy right now. Please try again in a minute.";
    }
    if (error.status === 502) {
      return "The analysis service could not be reached. Please try again.";
    }
    return error.message;
  }
  if (error instanceof DOMException && error.name === "AbortError") {
    return "Request cancelled.";
  }
  return "Something went wrong. Please try again.";
}

function formatRetry(seconds: number): string {
  if (seconds < 60) return `${seconds} second${seconds === 1 ? "" : "s"}`;
  const minutes = Math.ceil(seconds / 60);
  return `${minutes} minute${minutes === 1 ? "" : "s"}`;
}
