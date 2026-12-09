import Link from "next/link";
import { HomeFeatured } from "@/components/HomeFeatured";
import { PieceIcon } from "@/components/PieceIcon";
import { SearchForm } from "@/components/SearchForm";

const STEPS = [
  {
    title: "Fetch",
    body: "We read public Chess.com profile, rating and game archives with a courteous, serial client.",
  },
  {
    title: "Analyse",
    body: "Every metric is computed in Go from real games: openings, tactics, endgames, clock and resilience.",
  },
  {
    title: "Collect",
    body: "You get a card, a six-axis radar, plain-language strengths and a coach who stays inside the numbers.",
  },
];

export default function HomePage() {
  return (
    <div className="mx-auto max-w-content px-4 sm:px-6">
      <section className="relative overflow-hidden py-14 sm:py-20">
        <div
          className="pointer-events-none absolute -right-16 top-0 hidden text-egghead opacity-[0.07] sm:block"
          aria-hidden="true"
        >
          <PieceIcon piece="knight" size={340} />
        </div>
        <div className="relative max-w-2xl">
          <p className="font-mono text-sm uppercase tracking-[0.2em] text-glaze-bright">
            A candlelit chess club
          </p>
          <h1 className="mt-3 font-display text-4xl leading-tight text-egghead sm:text-5xl">
            Collect your Chess.com player card
          </h1>
          <p className="mt-4 max-w-prose text-lg text-egghead-dim">
            Search a public username. We read the games, score the shape of your
            play, and turn it into a card worth keeping.
          </p>
          <div className="mt-8 max-w-2xl">
            <SearchForm buttonLabel="Build my card" />
          </div>
          <p className="mt-3 text-sm text-egghead-dim">
            No login. Public data only. Scores are heuristics for insight and fun.
          </p>
        </div>
      </section>

      <section aria-labelledby="featured-heading" className="pb-4">
        <div className="flex flex-wrap items-end justify-between gap-3">
          <div>
            <h2
              id="featured-heading"
              className="font-display text-2xl tracking-wide text-egghead"
            >
              Featured cards
            </h2>
            <p className="text-sm text-egghead-dim">
              Cards already built on this board.
            </p>
          </div>
          <Link
            href="/compare"
            className="min-h-11 py-2 text-sm text-glaze-bright underline underline-offset-4 hover:text-egghead"
          >
            Compare two players
          </Link>
        </div>
        <div className="mt-4">
          <HomeFeatured />
        </div>
      </section>

      <section aria-labelledby="how-heading" className="py-14">
        <h2
          id="how-heading"
          className="font-display text-2xl tracking-wide text-egghead"
        >
          How it works
        </h2>
        <ol className="mt-4 grid gap-4 md:grid-cols-3">
          {STEPS.map((step, index) => (
            <li key={step.title} className="panel p-5">
              <span className="font-mono text-sm text-brass">
                {String(index + 1).padStart(2, "0")}
              </span>
              <h3 className="mt-1 font-display text-xl text-liquorice">
                {step.title}
              </h3>
              <p className="mt-1 text-[0.95rem] leading-relaxed text-liquorice/85">
                {step.body}
              </p>
            </li>
          ))}
        </ol>
      </section>
    </div>
  );
}
