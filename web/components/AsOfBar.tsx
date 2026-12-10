"use client";

import { useEffect, useState } from "react";
import { formatDate, formatTime } from "@/lib/format";
import type { PlayerAnalysis } from "@/lib/types";

export function AsOfBar({
  analysis,
  refreshing,
  notice,
  onRefresh,
  disabled,
}: {
  analysis: PlayerAnalysis;
  refreshing: boolean;
  notice?: string;
  onRefresh: () => void;
  disabled?: boolean;
}) {
  // Start at zero so the server and first client render agree; the effect
  // immediately supplies the real clock before any cooldown label is needed.
  const [now, setNow] = useState(0);

  useEffect(() => {
    const update = () => setNow(Date.now());
    update();
    const timer = window.setInterval(update, 30_000);
    return () => window.clearInterval(timer);
  }, []);

  const refreshAt = analysis.can_refresh_at
    ? new Date(analysis.can_refresh_at)
    : null;
  const cooldownActive =
    refreshAt !== null &&
    !Number.isNaN(refreshAt.getTime()) &&
    refreshAt.getTime() > now;
  const blocked = refreshing || disabled || cooldownActive;

  const label = refreshing
    ? "Refreshing…"
    : cooldownActive && refreshAt
      ? `Available at ${formatTime(refreshAt.toISOString())} UTC`
      : "Refresh";

  return (
    <div className="flex flex-wrap items-center justify-between gap-3 rounded-panel border-2 border-brass bg-liquorice-soft px-4 py-3">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-sm">
        <span className="flex items-center gap-2 font-mono text-egghead">
          <span aria-hidden="true" className="text-glaze-bright">
            ◷
          </span>
          As of {formatDate(analysis.as_of)}
        </span>
        {analysis.stale ? (
          <span className="rounded border border-glaze px-2 py-0.5 font-mono text-[0.68rem] uppercase tracking-wide text-glaze-bright">
            May be stale
          </span>
        ) : null}
        {notice ? (
          <span className="text-egghead-dim" role="status">
            {notice}
          </span>
        ) : null}
      </div>
      <button
        type="button"
        onClick={onRefresh}
        disabled={blocked}
        className="min-h-11 rounded-panel border-2 border-liquorice bg-glaze px-4 font-semibold text-liquorice shadow-key transition active:translate-y-[3px] active:shadow-none disabled:cursor-not-allowed disabled:opacity-60 disabled:shadow-none"
      >
        {label}
      </button>
    </div>
  );
}

export function Toast({
  message,
  onDismiss,
}: {
  message: string;
  onDismiss: () => void;
}) {
  useEffect(() => {
    const timer = window.setTimeout(onDismiss, 6000);
    return () => window.clearTimeout(timer);
  }, [message, onDismiss]);

  return (
    <div
      role="status"
      className="fixed right-4 top-20 z-50 flex max-w-sm items-start gap-3 rounded-panel border-2 border-brass bg-egghead p-4 text-liquorice shadow-panel"
    >
      <span aria-hidden="true" className="text-brass">
        ♟
      </span>
      <p className="flex-1 text-sm">{message}</p>
      <button
        type="button"
        onClick={onDismiss}
        className="min-h-6 min-w-6 rounded border border-brass/50 px-1 text-sm leading-none"
        aria-label="Dismiss notification"
      >
        ×
      </button>
    </div>
  );
}
