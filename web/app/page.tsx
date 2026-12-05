import Link from "next/link";

export default function HomePage() {
  return (
    <div className="mx-auto max-w-content px-4 py-16 sm:px-6">
      <section className="max-w-prose">
        <p className="font-mono text-sm uppercase tracking-[0.2em] text-glaze-bright">
          A candlelit chess club
        </p>
        <h1 className="mt-3 font-display text-4xl leading-tight text-egghead sm:text-5xl">
          Collect your Chess.com player card
        </h1>
        <p className="mt-4 text-lg text-egghead-dim">
          Search a public username. We analyse real games and deal you a card
          with OVR, ATK, DEF, MNT, a radar, honest strengths and weaknesses, and
          a coach who knows the numbers.
        </p>
        <form action="/player" className="mt-8 flex flex-col gap-3 sm:flex-row">
          <label htmlFor="username" className="sr-only">
            Chess.com username
          </label>
          <input
            id="username"
            name="username"
            required
            autoComplete="off"
            spellCheck={false}
            maxLength={50}
            placeholder="Chess.com username"
            className="h-14 flex-1 rounded-panel border-2 border-brass bg-egghead px-4 text-liquorice placeholder:text-brass/70 focus:border-liquorice"
          />
          <button
            type="submit"
            className="h-14 rounded-panel border-2 border-liquorice bg-glaze px-8 font-semibold text-liquorice shadow-key transition active:translate-y-[3px] active:shadow-none"
          >
            Analyse
          </button>
        </form>
        <p className="mt-4 text-sm text-egghead-dim">
          No login. Public data only. Scores are heuristics, not engine
          analysis.
        </p>
      </section>
      <section
        aria-labelledby="featured-heading"
        className="mt-16 rounded-panel border-2 border-brass bg-liquorice-soft p-6"
      >
        <h2
          id="featured-heading"
          className="font-display text-2xl tracking-wide text-egghead"
        >
          Featured players
        </h2>
        <p className="mt-2 text-egghead-dim">
          Analysed players will appear here. Start with{" "}
          <Link
            className="text-glaze-bright underline underline-offset-4"
            href="/player?username=erik"
          >
            erik
          </Link>
          .
        </p>
      </section>
    </div>
  );
}
