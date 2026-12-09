import Link from "next/link";

export const metadata = {
  title: "About · Chesstalk",
  description:
    "How Chesstalk turns public Chess.com games into a player card, and what the scores mean.",
};

export default function AboutPage() {
  return (
    <div className="mx-auto max-w-prose px-4 py-12 sm:px-6">
      <p className="font-mono text-xs uppercase tracking-[0.2em] text-glaze-bright">
        About the club
      </p>
      <h1 className="mt-2 font-display text-4xl text-egghead">
        How the card is built
      </h1>

      <div className="panel mt-6 space-y-5 p-6 text-[1.02rem] leading-relaxed">
        <section>
          <h2 className="font-display text-2xl text-liquorice">
            Public data, deterministic scores
          </h2>
          <p className="mt-2">
            We read a player&apos;s public Chess.com profile, ratings and monthly
            game archives. Every number on the card is computed by our own Go
            engine from those games: no vibes, no scraped screenshots, no hidden
            model doing arithmetic.
          </p>
        </section>

        <section>
          <h2 className="font-display text-2xl text-liquorice">
            What the axes mean
          </h2>
          <ul className="mt-2 list-disc space-y-2 pl-5">
            <li>
              <strong>Attack</strong> rewards decisive, forcing play: conversions,
              quick wins and opposite-side castling.
            </li>
            <li>
              <strong>Defence</strong> measures how well you hold difficult
              positions and avoid early collapses.
            </li>
            <li>
              <strong>Opening</strong> looks at results and consistency in the
              openings you actually play.
            </li>
            <li>
              <strong>Endgame</strong> is conversion and holding in simplified
              positions.
            </li>
            <li>
              <strong>Time management</strong> watches flags, time trouble and
              clock discipline when clock data exists.
            </li>
            <li>
              <strong>Resilience</strong> rewards comebacks, recovery after losses
              and steady monthly form.
            </li>
          </ul>
          <p className="mt-3">
            Scores are shrunk toward a neutral baseline when the sample is small,
            so a handful of games cannot mint a spectacular card. Axes with no
            usable data are shown as <em>n/a</em>, never as zero.
          </p>
        </section>

        <section>
          <h2 className="font-display text-2xl text-liquorice">
            Heuristics, not a verdict
          </h2>
          <p className="mt-2">
            The OVR, tiers, archetypes, strengths and weaknesses are heuristics
            for insight and fun. They are not an official rating, a scouting
            report, or a judgement about a person. Small samples are labelled
            provisional, and the coach is instructed to stay within the supplied
            numbers.
          </p>
        </section>

        <section>
          <h2 className="font-display text-2xl text-liquorice">
            Attribution and removal
          </h2>
          <p className="mt-2">
            Game and profile data come from the{" "}
            <a
              className="underline decoration-glaze underline-offset-4"
              href="https://www.chess.com/news/view/published-data-api"
            >
              Chess.com Published-Data API
            </a>
            . Chesstalk is not affiliated with, endorsed by, or sponsored by
            Chess.com. Piece icons and the board are original work for this
            project.
          </p>
          <p className="mt-2">
            If you own a profile and want its card removed, contact the operator
            of this instance with the username. We do not speculate about
            cheating, honesty or a player&apos;s character.
          </p>
        </section>
      </div>

      <div className="mt-8 flex flex-wrap gap-3">
        <Link
          href="/"
          className="inline-flex min-h-11 items-center rounded-panel border-2 border-liquorice bg-glaze px-5 font-semibold text-liquorice shadow-key transition active:translate-y-[3px] active:shadow-none"
        >
          Build a card
        </Link>
        <Link
          href="/compare"
          className="inline-flex min-h-11 items-center rounded-panel border-2 border-brass px-5 text-egghead hover:border-glaze"
        >
          Compare players
        </Link>
      </div>
    </div>
  );
}
