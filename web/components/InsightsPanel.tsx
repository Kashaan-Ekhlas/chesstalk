import { metricLabel } from "@/lib/archetypes";
import { formatMetricValue } from "@/lib/format";
import type { Metric, PlayerAnalysis } from "@/lib/types";

function EvidenceChip({
  metricKey,
  metrics,
}: {
  metricKey: string;
  metrics: Record<string, Metric>;
}) {
  const metric = metrics[metricKey];
  return (
    <a
      href={`#metric-${metricKey}`}
      className="inline-flex items-center gap-1 rounded border border-brass/60 bg-white/35 px-1.5 py-0.5 font-mono text-[0.66rem] text-liquorice/85 no-underline hover:border-liquorice hover:text-liquorice"
      title={
        metric
          ? `${metricLabel(metricKey)}: ${formatMetricValue(metric.value)} from ${metric.n} games`
          : metricLabel(metricKey)
      }
    >
      <span aria-hidden="true">◆</span>
      {metricLabel(metricKey)}
      {metric ? (
        <span className="font-semibold">{formatMetricValue(metric.value)}</span>
      ) : null}
      {metric ? <span className="opacity-70">n={metric.n}</span> : null}
    </a>
  );
}

function ItemList({
  title,
  items,
  metrics,
}: {
  title: string;
  items: { text: string; metric_keys: string[] }[];
  metrics: Record<string, Metric>;
}) {
  if (items.length === 0) return null;
  return (
    <section>
      <h3 className="font-display text-base tracking-wide text-brass">{title}</h3>
      <ul className="mt-2 space-y-2.5">
        {items.map((item, index) => (
          <li key={`${title}-${index}`} className="text-[0.95rem] leading-relaxed">
            <span className="mr-1.5 text-brass" aria-hidden="true">
              {title === "Training tips" ? "→" : "•"}
            </span>
            {item.text}
            {item.metric_keys.length > 0 ? (
              <span className="mt-1.5 flex flex-wrap gap-1.5">
                {item.metric_keys.map((key) => (
                  <EvidenceChip key={key} metricKey={key} metrics={metrics} />
                ))}
              </span>
            ) : null}
          </li>
        ))}
      </ul>
    </section>
  );
}

export function InsightsPanel({ analysis }: { analysis: PlayerAnalysis }) {
  const insights = analysis.insights;
  if (!insights) return null;

  return (
    <section
      aria-labelledby="insights-heading"
      className="panel p-5 sm:p-6"
    >
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h2
          id="insights-heading"
          className="font-display text-2xl tracking-wide text-liquorice"
        >
          The scouting report
        </h2>
        <span className="rounded border border-brass/60 px-2 py-0.5 font-mono text-[0.68rem] uppercase tracking-wide text-brass">
          {insights.ai_generated
            ? "AI-generated, may be imperfect"
            : "Generated from stats"}
        </span>
      </div>

      <p className="mt-4 max-w-prose text-lg leading-relaxed">{insights.summary}</p>
      <p className="mt-2 max-w-prose text-[0.95rem] leading-relaxed text-liquorice/85">
        {insights.playstyle}
      </p>

      <div className="mt-5 grid gap-5 sm:grid-cols-2">
        <ItemList
          title="Strengths"
          items={insights.strengths}
          metrics={analysis.metrics}
        />
        <ItemList
          title="Weaknesses"
          items={insights.weaknesses}
          metrics={analysis.metrics}
        />
      </div>
      <div className="mt-5">
        <ItemList
          title="Training tips"
          items={insights.training_tips}
          metrics={analysis.metrics}
        />
      </div>

      {insights.ai_generated && insights.model ? (
        <p className="mt-5 border-t border-brass/40 pt-3 font-mono text-[0.68rem] text-brass">
          Model {insights.model}
          {insights.prompt_version ? ` · ${insights.prompt_version}` : ""}
        </p>
      ) : null}
    </section>
  );
}

export function MetricsTable({ analysis }: { analysis: PlayerAnalysis }) {
  const entries = Object.entries(analysis.metrics).sort(([a], [b]) =>
    a.localeCompare(b),
  );
  if (entries.length === 0) return null;
  return (
    <details className="panel p-5 sm:p-6">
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
