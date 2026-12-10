"use client";

import { useEffect, useState } from "react";
import type { JobProgress } from "@/lib/types";
import { PieceIcon } from "./PieceIcon";

const TIPS = [
  "A knight on the rim is dim. We are fetching the rest of the board.",
  "Counting material is easy. Counting tempi is the trick.",
  "Every sample size tells you how loudly to listen.",
  "The best time to learn from a loss is while it is still fresh.",
  "Castle early, calculate late.",
  "A heuristic is a candle, not a courtroom verdict.",
];

export function AnalyzingPanel({
  username,
  progress,
  onCancel,
}: {
  username: string;
  progress: JobProgress;
  onCancel: () => void;
}) {
  const [tipIndex, setTipIndex] = useState(0);

  useEffect(() => {
    const timer = window.setInterval(
      () => setTipIndex((index) => (index + 1) % TIPS.length),
      6000,
    );
    return () => window.clearInterval(timer);
  }, []);

  const monthsTotal = progress.months_total ?? 0;
  const monthsDone = progress.months_done ?? 0;
  const gamesProcessed = progress.games_processed ?? 0;
  const gamesTotal = progress.games_total ?? 0;

  let readout = "Setting up the board";
  if (monthsTotal > 0) {
    readout = `Month ${Math.min(Math.max(monthsDone, 1), monthsTotal)} of ${monthsTotal}`;
  } else if (gamesTotal > 0) {
    readout = `${gamesProcessed} of ${gamesTotal} games read`;
  }

  const percent =
    gamesTotal > 0
      ? Math.min(100, Math.round((gamesProcessed / gamesTotal) * 100))
      : monthsTotal > 0
        ? Math.min(100, Math.round((monthsDone / monthsTotal) * 100))
        : 8;

  return (
    <>
      <p className="sr-only" role="status" aria-live="polite">
        {readout}. {progress.message ?? ""}
      </p>
      <section
        className="felt mx-auto max-w-xl overflow-hidden p-6 text-center sm:p-8"
        aria-busy="true"
      >
        <div className="relative mx-auto h-40 w-40 overflow-hidden rounded border-2 border-brass/70 bg-egghead/10">
          <div className="analyzing-squares" aria-hidden="true" />
          <div className="analyzing-knight" aria-hidden="true">
            <PieceIcon piece="knight" size={38} />
          </div>
        </div>

        <h1 className="mt-5 font-display text-2xl text-egghead">
          Reading {username}&apos;s games
        </h1>
        <p
          aria-hidden="true"
          className="mt-2 font-mono text-sm uppercase tracking-[0.14em] text-egghead"
        >
          {readout}
        </p>

        <div
          className="mx-auto mt-4 h-2 w-full max-w-sm overflow-hidden rounded-full bg-liquorice/60"
          role="progressbar"
          aria-valuemin={0}
          aria-valuemax={100}
          aria-valuenow={percent}
          aria-label="Analysis progress"
        >
          <div
            className="h-full rounded-full bg-glaze transition-[width] duration-500"
            style={{ width: `${Math.max(percent, 4)}%` }}
          />
        </div>

        <p className="mt-4 min-h-[3rem] text-egghead">{TIPS[tipIndex]}</p>
        <p className="mt-1 text-sm text-egghead/90">
          {progress.message ?? "This can take a minute on a fresh profile."}
        </p>

        <button
          type="button"
          onClick={onCancel}
          className="mt-5 min-h-11 rounded-panel border-2 border-egghead/60 px-5 text-egghead hover:border-egghead"
        >
          Back to the club
        </button>
      </section>
    </>
  );
}
