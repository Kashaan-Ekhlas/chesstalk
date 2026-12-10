"use client";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError, compare, friendlyError } from "@/lib/api";
import { AXES } from "@/lib/archetypes";
import type { Comparison, PlayerAnalysis, RadarAxisName } from "@/lib/types";
import { PlayerCard } from "@/components/PlayerCard";
import { RadarChart } from "@/components/RadarChart";
import { StatePanel } from "@/components/StatePanel";

function radarValue(analysis: PlayerAnalysis, axis: RadarAxisName) {
  const found = analysis.radar.find((item) => item.axis === axis);
  return found?.available ? found.value : null;
}

function DeltaRow({
  label,
  a,
  b,
}: {
  label: string;
  a: number | null;
  b: number | null;
}) {
  if (a === null || b === null) {
    return (
      <tr className="border-b border-brass/40">
        <th scope="row" className="py-2 pr-4 text-left font-normal">
          {label}
        </th>
        <td className="py-2 pr-4 text-right font-mono">{a ?? "n/a"}</td>
        <td className="py-2 pr-4 text-right font-mono">{b ?? "n/a"}</td>
        <td className="py-2 text-right font-mono text-liquorice/70">
          n/a comparison
        </td>
      </tr>
    );
  }
  const delta = b - a;
  const direction = delta > 0 ? "up" : delta < 0 ? "down" : "level";
  const arrow = direction === "up" ? "▲" : direction === "down" ? "▼" : "◆";
  const signed = delta > 0 ? `+${delta}` : `${delta}`;
  return (
    <tr className="border-b border-brass/40">
      <th scope="row" className="py-2 pr-4 text-left font-normal">
        {label}
      </th>
      <td className="py-2 pr-4 text-right font-mono">{a}</td>
      <td className="py-2 pr-4 text-right font-mono">{b}</td>
      <td className="py-2 text-right font-mono">
        <span aria-hidden="true" className="mr-1">
          {arrow}
        </span>
        {delta === 0 ? "Level" : `${signed} ${label}`}
      </td>
    </tr>
  );
}

export function CompareView() {
  const params = useSearchParams();
  const router = useRouter();
  const [a, setA] = useState(params.get("a") ?? "");
  const [b, setB] = useState(params.get("b") ?? "");
  const [result, setResult] = useState<Comparison | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [missing, setMissing] = useState<string[]>([]);
  const abortRef = useRef<AbortController | null>(null);
  const requestRef = useRef(0);

  // Only the newest comparison may update the view. Aborting the previous
  // request also prevents a slower response from replacing a newer result.
  const run = useCallback(async (left: string, right: string) => {
    if (!left || !right) return;
    abortRef.current?.abort();
    const controller = new AbortController();
    abortRef.current = controller;
    const requestId = ++requestRef.current;

    setLoading(true);
    setError(null);
    setMissing([]);
    setResult(null);
    try {
      const next = await compare(left, right, controller.signal);
      if (requestId !== requestRef.current) return;
      setResult(next);
    } catch (caught) {
      if (requestId !== requestRef.current) return;
      if (caught instanceof DOMException && caught.name === "AbortError") return;
      if (caught instanceof ApiError && caught.code === "analysis_not_found") {
        const sides = caught.details?.missing;
        if (Array.isArray(sides)) {
          setMissing(sides.filter((side): side is string => typeof side === "string"));
        } else {
          setMissing(["a", "b"]);
        }
      } else {
        setError(friendlyError(caught));
      }
    } finally {
      if (requestId === requestRef.current) setLoading(false);
    }
  }, []);

  useEffect(() => () => abortRef.current?.abort(), []);

  useEffect(() => {
    const left = params.get("a") ?? "";
    const right = params.get("b") ?? "";
    setA(left);
    setB(right);
    if (left && right) void run(left, right);
  }, [params, run]);

  const onSubmit = (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const query = new URLSearchParams({ a: a.trim(), b: b.trim() });
    router.push(`/compare?${query.toString()}`);
  };

  const missingPlayer = (side: string) => (side === "a" ? a.trim() : b.trim());

  return (
    <div className="mx-auto max-w-content px-4 py-10 sm:px-6">
      <header className="max-w-2xl">
        <p className="font-mono text-xs uppercase tracking-[0.2em] text-glaze-bright">
          Head to head
        </p>
        <h1 className="mt-2 font-display text-4xl text-egghead sm:text-5xl">
          Compare two cards
        </h1>
        <p className="mt-2 text-egghead-dim">
          Both players must already have a card. The radar overlays their six
          axes; the table gives the plain difference.
        </p>
      </header>

      <form
        onSubmit={onSubmit}
        className="panel mt-6 grid gap-4 p-5 sm:grid-cols-[1fr_1fr_auto] sm:items-end"
      >
        <div>
          <label htmlFor="compare-a" className="mb-1 block font-display text-sm">
            Player A
          </label>
          <input
            id="compare-a"
            value={a}
            onChange={(event) => setA(event.target.value)}
            required
            maxLength={25}
            minLength={2}
            pattern="[A-Za-z0-9_-]{2,25}"
            autoComplete="off"
            spellCheck={false}
            className="h-12 w-full rounded-panel border-2 border-brass bg-white/60 px-3 text-liquorice focus:border-liquorice"
          />
        </div>
        <div>
          <label htmlFor="compare-b" className="mb-1 block font-display text-sm">
            Player B
          </label>
          <input
            id="compare-b"
            value={b}
            onChange={(event) => setB(event.target.value)}
            required
            maxLength={25}
            minLength={2}
            pattern="[A-Za-z0-9_-]{2,25}"
            autoComplete="off"
            spellCheck={false}
            className="h-12 w-full rounded-panel border-2 border-brass bg-white/60 px-3 text-liquorice focus:border-liquorice"
          />
        </div>
        <button
          type="submit"
          disabled={loading}
          className="h-12 rounded-panel border-2 border-liquorice bg-glaze px-6 font-semibold text-liquorice shadow-key transition active:translate-y-[3px] active:shadow-none disabled:opacity-60"
        >
          {loading ? "Comparing…" : "Compare"}
        </button>
      </form>

      {error ? (
        <div className="mt-6">
          <StatePanel
            kind="generic"
            message={error}
            action={
              <button
                type="button"
                onClick={() => void run(a, b)}
                className="inline-flex min-h-11 items-center rounded-panel border-2 border-liquorice bg-glaze px-5 font-semibold text-liquorice shadow-key transition active:translate-y-[3px] active:shadow-none"
              >
                Try again
              </button>
            }
          />
        </div>
      ) : null}

      {missing.length > 0 ? (
        <div className="mt-6">
          <StatePanel
            kind="analysis_missing"
            message={`No card yet for ${missing
              .map((side) => missingPlayer(side))
              .filter(Boolean)
              .join(" and ")}. Build it first, then compare.`}
            action={
              <div className="flex flex-wrap justify-center gap-3">
                {missing.map((side) => {
                  const username = missingPlayer(side);
                  return (
                    <Link
                      key={side}
                      href={`/player?username=${encodeURIComponent(username)}`}
                      className="inline-flex min-h-11 items-center rounded-panel border-2 border-liquorice bg-glaze px-5 font-semibold text-liquorice shadow-key transition active:translate-y-[3px] active:shadow-none"
                    >
                      Analyse {username}
                    </Link>
                  );
                })}
              </div>
            }
          />
        </div>
      ) : null}

      {result ? (
        <div className="mt-8 space-y-6">
          <div className="grid gap-6 lg:grid-cols-2">
            <div className="mx-auto w-full max-w-[360px]">
              <h2 className="mb-2 text-center font-display text-xl text-egghead">
                {result.a.player.display_username}
              </h2>
              <PlayerCard analysis={result.a} />
            </div>
            <div className="mx-auto w-full max-w-[360px]">
              <h2 className="mb-2 text-center font-display text-xl text-egghead">
                {result.b.player.display_username}
              </h2>
              <PlayerCard analysis={result.b} />
            </div>
          </div>

          <section className="felt p-5 sm:p-6" aria-labelledby="compare-radar">
            <h2
              id="compare-radar"
              className="font-display text-2xl tracking-wide text-egghead"
            >
              Shape against shape
            </h2>
            <RadarChart
              axes={result.a.radar}
              compareAxes={result.b.radar}
              nameA={result.a.player.display_username}
              nameB={result.b.player.display_username}
              className="mt-3"
            />
          </section>

          <section className="panel p-5 sm:p-6" aria-labelledby="delta-heading">
            <h2
              id="delta-heading"
              className="font-display text-2xl tracking-wide text-liquorice"
            >
              The difference
            </h2>
            <p className="mt-1 text-sm text-liquorice/75">
              Positive means player B is higher. Each row names its axis so colour
              is never the only signal.
            </p>
            <div className="mt-4 overflow-x-auto">
              <table className="w-full min-w-[30rem] border-collapse text-sm">
                <thead>
                  <tr className="border-b-2 border-brass/60 font-display text-xs uppercase tracking-wide text-brass">
                    <th scope="col" className="py-2 pr-4 text-left">
                      Axis
                    </th>
                    <th scope="col" className="py-2 pr-4 text-right">
                      {result.a.player.display_username}
                    </th>
                    <th scope="col" className="py-2 pr-4 text-right">
                      {result.b.player.display_username}
                    </th>
                    <th scope="col" className="py-2 text-right">
                      Difference
                    </th>
                  </tr>
                </thead>
                <tbody>
                  <DeltaRow
                    label="OVR"
                    a={result.a.card.ovr}
                    b={result.b.card.ovr}
                  />
                  {AXES.map((axis) => (
                    <DeltaRow
                      key={axis.key}
                      label={axis.label}
                      a={radarValue(result.a, axis.key)}
                      b={radarValue(result.b, axis.key)}
                    />
                  ))}
                </tbody>
              </table>
            </div>
          </section>
        </div>
      ) : null}

      {!result && !loading && missing.length === 0 && !error && (!a || !b) ? (
        <p className="mt-6 text-egghead-dim">
          Enter two usernames to see the overlay.
        </p>
      ) : null}
    </div>
  );
}
