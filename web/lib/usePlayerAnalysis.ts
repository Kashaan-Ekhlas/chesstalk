"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import {
  ApiError,
  analyze,
  friendlyError,
  getAnalysis,
  getJob,
  refresh,
} from "./api";
import type { ErrorKind } from "@/components/StatePanel";
import type { Job, PlayerAnalysis } from "./types";

export type PlayerPhase = "idle" | "loading" | "analyzing" | "ready" | "error";

interface PlayerState {
  phase: PlayerPhase;
  analysis: PlayerAnalysis | null;
  job: Job | null;
  error: string | null;
  errorKind: ErrorKind;
  notice: string | null;
  refreshing: boolean;
}

const INITIAL: PlayerState = {
  phase: "idle",
  analysis: null,
  job: null,
  error: null,
  errorKind: "generic",
  notice: null,
  refreshing: false,
};

function sleep(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal.aborted) {
      reject(new DOMException("aborted", "AbortError"));
      return;
    }
    const timer = window.setTimeout(() => {
      signal.removeEventListener("abort", onAbort);
      resolve();
    }, ms);
    const onAbort = () => {
      window.clearTimeout(timer);
      reject(new DOMException("aborted", "AbortError"));
    };
    signal.addEventListener("abort", onAbort, { once: true });
  });
}

function jobErrorKind(message: string | undefined): ErrorKind {
  const text = (message ?? "").toLowerCase();
  if (text.includes("not found") || text.includes("404")) return "not_found";
  if (text.includes("closed") || text.includes("410")) return "closed";
  if (text.includes("rate") || text.includes("429") || text.includes("limit")) {
    return "rate_limited";
  }
  if (
    text.includes("upstream") ||
    text.includes("chess.com") ||
    text.includes("timeout") ||
    text.includes("502") ||
    text.includes("503")
  ) {
    return "upstream";
  }
  return "generic";
}

function apiErrorKind(error: unknown): ErrorKind {
  if (error instanceof ApiError) {
    if (error.status === 410) return "closed";
    if (error.status === 429) return "rate_limited";
    if (error.status === 502 || error.status === 503) return "upstream";
    if (error.status === 400 || error.status === 404) return "not_found";
  }
  return "generic";
}

export function usePlayerAnalysis(username: string, timeClass = "") {
  const [state, setState] = useState<PlayerState>(INITIAL);
  const abortRef = useRef<AbortController | null>(null);

  // A refresh or retry can replace the controller owned by the username
  // effect, so make sure the last one is cancelled when this view unmounts.
  useEffect(() => () => abortRef.current?.abort(), []);

  const poll = useCallback(
    async (job: Job, signal: AbortSignal, classPinned: string): Promise<PlayerAnalysis> => {
      let current = job;
      const started = Date.now();
      // A cold profile can take a few minutes; this is a backstop, not a
      // typical wait.
      while (Date.now() - started < 15 * 60 * 1000) {
        if (current.status === "succeeded") {
          const analysis = await getAnalysis(username, classPinned, signal);
          if (!analysis) {
            throw new ApiError(404, {
              code: "analysis_not_found",
              message: "The analysis finished but no card was published.",
            });
          }
          return analysis;
        }
        if (current.status === "failed") {
          throw new Error(current.error ?? "The analysis failed.");
        }
        await sleep(1500, signal);
        current = await getJob(current.id, signal);
        setState((previous) =>
          previous.phase === "analyzing" || previous.refreshing
            ? { ...previous, job: current }
            : previous,
        );
      }
      throw new Error("The analysis is taking longer than expected. Try again.");
    },
    [username],
  );

  const run = useCallback(
    async (signal: AbortSignal) => {
      setState({ ...INITIAL, phase: "loading" });
      try {
        const existing = await getAnalysis(username, timeClass, signal);
        if (signal.aborted) return;
        if (existing) {
          setState({ ...INITIAL, phase: "ready", analysis: existing });
          return;
        }

        const started = await analyze(username, timeClass, signal);
        if (signal.aborted) return;
        if (started.kind === "analysis") {
          setState({ ...INITIAL, phase: "ready", analysis: started.analysis });
          return;
        }

        setState({
          ...INITIAL,
          phase: "analyzing",
          job: started.job,
        });
        const analysis = await poll(started.job, signal, timeClass);
        if (signal.aborted) return;
        setState({ ...INITIAL, phase: "ready", analysis });
      } catch (error) {
        if (signal.aborted) return;
        if (error instanceof DOMException && error.name === "AbortError") return;
        setState((previous) => ({
          ...previous,
          phase: "error",
          error:
            error instanceof ApiError ? error.message : friendlyError(error),
          errorKind:
            error instanceof ApiError
              ? apiErrorKind(error)
              : jobErrorKind(error instanceof Error ? error.message : undefined),
          refreshing: false,
        }));
      }
    },
    [poll, username, timeClass],
  );

  useEffect(() => {
    if (!username) {
      setState(INITIAL);
      return;
    }
    abortRef.current?.abort();
    const controller = new AbortController();
    abortRef.current = controller;
    void run(controller.signal);
    return () => controller.abort();
  }, [username, run]);

  const retry = useCallback(() => {
    const controller = new AbortController();
    abortRef.current?.abort();
    abortRef.current = controller;
    void run(controller.signal);
  }, [run]);

  const visibleClass = state.analysis?.window.time_class ?? "";

  const doRefresh = useCallback(async () => {
    if (!username) return;
    // A page opened without an explicit class still shows one card. Pin the
    // refresh and its poll to that card's class so the automatic selector
    // cannot swap the reader to a different pool mid-refresh.
    const classPinned = timeClass || visibleClass;
    const controller = new AbortController();
    abortRef.current?.abort();
    abortRef.current = controller;
    setState((previous) => ({
      ...previous,
      refreshing: true,
      notice: null,
    }));
    try {
      const result = await refresh(username, classPinned, controller.signal);
      if (result.kind === "up_to_date") {
        setState((previous) => ({
          ...previous,
          refreshing: false,
          notice: "Already up to date.",
          error: null,
          errorKind: "generic",
        }));
        return;
      }
      const analysis = await poll(result.job, controller.signal, classPinned);
      setState({
        ...INITIAL,
        phase: "ready",
        analysis,
        notice: "Fresh games added.",
      });
    } catch (error) {
      if (error instanceof DOMException && error.name === "AbortError") return;
      setState((previous) => ({
        ...previous,
        refreshing: false,
        error:
          error instanceof ApiError ? error.message : friendlyError(error),
        errorKind: apiErrorKind(error),
        phase: previous.analysis ? "ready" : "error",
      }));
    }
  }, [poll, username, timeClass, visibleClass]);

  return { ...state, retry, refresh: doRefresh };
}
