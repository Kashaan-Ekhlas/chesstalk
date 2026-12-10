"use client";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { useCallback, useEffect, useState } from "react";
import { AnalyzingPanel } from "@/components/AnalyzingPanel";
import { AsOfBar, Toast } from "@/components/AsOfBar";
import { CoachDrawer } from "@/components/CoachDrawer";
import { InsightsPanel } from "@/components/InsightsPanel";
import { MetricsTable } from "@/components/MetricsTable";
import { PieceIcon } from "@/components/PieceIcon";
import { PlayerCard } from "@/components/PlayerCard";
import { RadarChart } from "@/components/RadarChart";
import { SearchForm } from "@/components/SearchForm";
import { StatePanel } from "@/components/StatePanel";
import { archetypeFor } from "@/lib/archetypes";
import { formatCount, titleCase } from "@/lib/format";
import { usePlayerAnalysis } from "@/lib/usePlayerAnalysis";

const TIME_CLASSES = [
  { key: "bullet", label: "Bullet" },
  { key: "blitz", label: "Blitz" },
  { key: "rapid", label: "Rapid" },
  { key: "daily", label: "Daily" },
] as const;

type TimeClass = (typeof TIME_CLASSES)[number]["key"];

function parseTimeClass(value: string | null): TimeClass | "" {
  const found = TIME_CLASSES.find((item) => item.key === value);
  return found ? found.key : "";
}

function PlayerSkeleton() {
  return (
    <div className="grid gap-6 lg:grid-cols-[minmax(0,360px)_1fr]" aria-hidden="true">
      <div className="panel h-[28rem] w-full max-w-[360px] animate-pulse bg-egghead/80" />
      <div className="space-y-4">
        <div className="felt h-80 animate-pulse bg-midori-deep" />
        <div className="panel h-56 animate-pulse bg-egghead/80" />
      </div>
    </div>
  );
}

function LayoutSkeleton() {
  return (
    <div
      className="mx-auto max-w-content px-4 py-10 sm:px-6"
      aria-busy="true"
      aria-live="polite"
    >
      <div className="h-10 w-64 animate-pulse rounded bg-egghead/20" />
      <div className="mt-2 h-5 w-80 animate-pulse rounded bg-egghead/10" />
      <div className="mt-6">
        <PlayerSkeleton />
      </div>
      <span className="sr-only">Loading the player card</span>
    </div>
  );
}

function TimeClassPicker({
  active,
  counts,
  onSelect,
}: {
  active: string;
  counts: Record<string, number>;
  onSelect: (timeClass: string) => void;
}) {
  return (
    <nav
      aria-label="Time class"
      className="flex flex-wrap items-center gap-2 rounded-panel border border-brass/50 bg-liquorice-soft/70 p-2"
    >
      <span className="px-1 font-mono text-xs uppercase tracking-[0.16em] text-egghead-dim">
        Time class
      </span>
      {TIME_CLASSES.map((item) => {
        const count = counts[item.key] ?? 0;
        const selected = item.key === active;
        const disabled = !selected && count === 0;
        return (
          <button
            key={item.key}
            type="button"
            aria-pressed={selected}
            disabled={disabled}
            title={
              disabled
                ? `No ${item.key} games in the analysed window`
                : `Analyse ${item.key} games`
            }
            onClick={() => onSelect(item.key)}
            className={`inline-flex min-h-9 items-center gap-2 rounded border px-3 text-sm transition ${
              selected
                ? "border-glaze bg-glaze font-semibold text-liquorice"
                : "border-brass/60 text-egghead hover:border-glaze disabled:cursor-not-allowed disabled:border-brass/30 disabled:text-egghead-dim/60"
            }`}
          >
            {item.label}
            {count > 0 ? (
              <span
                className={`font-mono text-[0.68rem] ${selected ? "text-liquorice/80" : "text-egghead-dim"}`}
              >
                {formatCount(count)}
              </span>
            ) : null}
          </button>
        );
      })}
    </nav>
  );
}

export function PlayerView() {
  const params = useSearchParams();
  const router = useRouter();
  const username = (params.get("username") ?? "").trim();
  const timeClass = parseTimeClass(params.get("time_class"));
  const { phase, analysis, job, error, errorKind, notice, refreshing, retry, refresh } =
    usePlayerAnalysis(username, timeClass);
  const [coachOpen, setCoachOpen] = useState(false);
  const [toast, setToast] = useState<string | null>(null);

  useEffect(() => {
    if (notice) setToast(notice);
  }, [notice]);

  useEffect(() => {
    if (phase === "ready" && error && !refreshing) setToast(error);
  }, [phase, error, refreshing]);

  const dismissToast = useCallback(() => setToast(null), []);
  const closeCoach = useCallback(() => setCoachOpen(false), []);
  const selectTimeClass = useCallback(
    (next: string) => {
      if (next === analysis?.window.time_class) return;
      const query = new URLSearchParams({ username });
      query.set("time_class", next);
      router.push(`/player?${query.toString()}`);
    },
    [analysis?.window.time_class, router, username],
  );

  if (!username) {
    return (
      <div className="mx-auto max-w-content px-4 py-14 sm:px-6">
        <h1 className="font-display text-4xl text-egghead">Find a player</h1>
        <p className="mt-2 max-w-prose text-egghead-dim">
          Enter a public Chess.com username to build their card.
        </p>
        <div className="mt-6 max-w-2xl">
          <SearchForm />
        </div>
      </div>
    );
  }

  if (phase === "loading" || phase === "idle") {
    return <LayoutSkeleton />;
  }

  if (phase === "analyzing") {
    return (
      <div className="mx-auto max-w-content px-4 py-12 sm:px-6">
        <AnalyzingPanel
          username={username}
          progress={job?.progress ?? {}}
          onCancel={() => router.push("/")}
        />
      </div>
    );
  }

  if (phase === "error" || !analysis) {
    const action =
      errorKind === "rate_limited" ? (
        <button
          type="button"
          onClick={retry}
          className="inline-flex min-h-11 items-center rounded-panel border-2 border-liquorice bg-glaze px-5 font-semibold text-liquorice shadow-key transition active:translate-y-[3px] active:shadow-none"
        >
          Try again
        </button>
      ) : errorKind === "not_found" ? (
        <Link
          href="/"
          className="inline-flex min-h-11 items-center rounded-panel border-2 border-liquorice bg-glaze px-5 font-semibold text-liquorice shadow-key transition active:translate-y-[3px] active:shadow-none"
        >
          Search again
        </Link>
      ) : (
        <button
          type="button"
          onClick={retry}
          className="inline-flex min-h-11 items-center rounded-panel border-2 border-liquorice bg-glaze px-5 font-semibold text-liquorice shadow-key transition active:translate-y-[3px] active:shadow-none"
        >
          Try again
        </button>
      );
    return (
      <div className="mx-auto max-w-content px-4 py-12 sm:px-6">
        <StatePanel kind={errorKind} message={error ?? undefined} action={action} />
      </div>
    );
  }

  const analysisData = analysis;
  const archetype = archetypeFor(analysisData.card.archetype);
  const sample = analysisData.window;

  return (
    <div className="mx-auto max-w-content px-4 py-8 sm:px-6">
      {toast ? <Toast message={toast} onDismiss={dismissToast} /> : null}

      <header className="mb-5 flex flex-wrap items-end justify-between gap-4">
        <div>
          <p className="font-mono text-xs uppercase tracking-[0.2em] text-glaze-bright">
            {titleCase(sample.time_class)} profile
          </p>
          <h1 className="mt-1 flex flex-wrap items-baseline gap-x-3 gap-y-1 font-display text-4xl text-egghead sm:text-5xl">
            {analysisData.player.display_username}
            {analysisData.player.title ? (
              <span className="rounded border border-glaze px-2 py-0.5 align-middle font-mono text-base text-glaze-bright">
                {analysisData.player.title}
              </span>
            ) : null}
          </h1>
          <p className="mt-1 text-egghead-dim">
            {archetype.name} · {archetype.tagline}
          </p>
        </div>
        <dl className="flex gap-6 font-mono text-sm">
          <div>
            <dt className="text-xs uppercase tracking-wide text-egghead-dim">
              Rating
            </dt>
            <dd className="text-xl text-egghead">{analysisData.ratings.current}</dd>
          </div>
          <div>
            <dt className="text-xs uppercase tracking-wide text-egghead-dim">
              Peak
            </dt>
            <dd className="text-xl text-egghead">{analysisData.ratings.peak}</dd>
          </div>
          <div>
            <dt className="text-xs uppercase tracking-wide text-egghead-dim">
              Games
            </dt>
            <dd className="text-xl text-egghead">
              {formatCount(analysisData.window.games_analyzed)}
            </dd>
          </div>
        </dl>
      </header>

      <AsOfBar
        analysis={analysisData}
        refreshing={refreshing}
        notice={notice ?? undefined}
        onRefresh={() => void refresh()}
      />

      <div className="mt-4">
        <TimeClassPicker
          active={sample.time_class}
          counts={sample.games_by_time_class}
          onSelect={selectTimeClass}
        />
      </div>

      <div className="mt-6 grid gap-6 lg:grid-cols-[minmax(0,360px)_1fr] lg:items-start">
        <div className="mx-auto w-full max-w-[360px] lg:sticky lg:top-6 lg:mx-0">
          <PlayerCard analysis={analysisData} />
          <div className="mt-4 space-y-3">
            <button
              type="button"
              onClick={() => setCoachOpen(true)}
              className="flex min-h-12 w-full items-center justify-center gap-2 rounded-panel border-2 border-liquorice bg-glaze px-4 font-semibold text-liquorice shadow-key transition active:translate-y-[3px] active:shadow-none"
            >
              <PieceIcon piece={archetype.piece} size={20} />
              Ask the Coach
            </button>
            <p className="text-center text-sm text-egghead-dim">
              {analysisData.card.provisional
                ? analysisData.confidence.level === "low"
                  ? `Provisional read: only ${formatCount(analysisData.confidence.games)} games. Treat it as a hint, not a verdict.`
                  : "Provisional read: no single axis dominates, so the archetype is a guess. The numbers still hold."
                : `${titleCase(analysisData.confidence.level)} confidence from ${formatCount(analysisData.confidence.games)} games. Scores are heuristics for insight and fun.`}
            </p>
            <p className="text-center text-sm">
              <a
                href={analysisData.player.profile_url}
                className="text-glaze-bright underline underline-offset-4 hover:text-egghead"
                rel="noreferrer noopener"
                target="_blank"
              >
                {analysisData.player.display_username} on Chess.com ↗
              </a>
            </p>
          </div>
        </div>

        <div className="space-y-5">
          <section className="felt p-5 sm:p-6" aria-labelledby="radar-heading">
            <h2
              id="radar-heading"
              className="font-display text-2xl tracking-wide text-egghead"
            >
              The shape of the game
            </h2>
            <p className="mt-1 text-sm text-egghead">
              Six axes, each scored 0–99. Unavailable axes are labelled n/a, never
              plotted as zero.
            </p>
            <RadarChart
              axes={analysisData.radar}
              nameA={analysisData.player.display_username}
              className="mt-3"
            />
          </section>

          <InsightsPanel analysis={analysisData} />
          <MetricsTable analysis={analysisData} />
        </div>
      </div>

      <CoachDrawer
        analysis={analysisData}
        open={coachOpen}
        onClose={closeCoach}
      />
    </div>
  );
}
