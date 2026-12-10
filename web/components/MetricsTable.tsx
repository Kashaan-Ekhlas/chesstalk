"use client";

import { useEffect, useRef } from "react";
import { metricLabel } from "@/lib/archetypes";
import { formatMetricValue } from "@/lib/format";
import type { PlayerAnalysis } from "@/lib/types";

/**
 * The metrics table is collapsed by default, but evidence chips elsewhere on
 * the page link to rows inside it. Opening on the hash keeps those links
 * useful instead of scrolling to a hidden element.
 */
export function MetricsTable({ analysis }: { analysis: PlayerAnalysis }) {
  const detailsRef = useRef<HTMLDetailsElement>(null);
  const entries = Object.entries(analysis.metrics).sort(([a], [b]) =>
    a.localeCompare(b),
  );

  useEffect(() => {
    const reveal = (id: string) => {
      const details = detailsRef.current;
      if (!details) return;
      details.open = true;
      window.requestAnimationFrame(() => {
        document.getElementById(id)?.scrollIntoView({ block: "center" });
      });
    };

    const revealFromHash = () => {
      const hash = window.location.hash;
      if (!hash.startsWith("#metric-")) return;
      reveal(hash.slice(1));
    };

    // A click handler is needed as well as `hashchange`: clicking the same
    // evidence chip twice does not fire `hashchange`, so the table would stay
    // closed if the reader had collapsed it in between.
    const onClick = (event: MouseEvent) => {
      const target = event.target as Element | null;
      const link = target?.closest<HTMLAnchorElement>('a[href^="#metric-"]');
      if (!link) return;
      const id = link.getAttribute("href")?.slice(1);
      if (id) reveal(id);
    };

    revealFromHash();
    window.addEventListener("hashchange", revealFromHash);
    document.addEventListener("click", onClick);
    return () => {
      window.removeEventListener("hashchange", revealFromHash);
      document.removeEventListener("click", onClick);
    };
  }, []);

  if (entries.length === 0) return null;

  return (
    <details ref={detailsRef} id="metrics-details" className="panel p-5 sm:p-6">
      <summary className="cursor-pointer font-display text-xl tracking-wide text-liquorice">
        The numbers behind the card
      </summary>
      <p className="mt-2 text-sm text-liquorice/75">
        Every figure is computed from public games. Sample sizes matter: a metric
        with a small n is a hint, not a verdict.
      </p>
      <div className="mt-4 overflow-x-auto">
        <table className="w-full min-w-[28rem] border-collapse text-left text-sm">
          <thead>
            <tr className="border-b-2 border-brass/60 font-display text-xs uppercase tracking-wide text-brass">
              <th scope="col" className="py-2 pr-3">
                Metric
              </th>
              <th scope="col" className="py-2 pr-3 text-right">
                Value
              </th>
              <th scope="col" className="py-2 text-right">
                Games
              </th>
            </tr>
          </thead>
          <tbody>
            {entries.map(([key, metric]) => (
              <tr
                key={key}
                id={`metric-${key}`}
                className="scroll-mt-24 border-b border-brass/25"
              >
                <th scope="row" className="py-1.5 pr-3 font-normal">
                  {metricLabel(key)}
                </th>
                <td className="py-1.5 pr-3 text-right font-mono">
                  {formatMetricValue(metric.value)}
                </td>
                <td className="py-1.5 text-right font-mono">{metric.n}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </details>
  );
}
