import Link from "next/link";
import type { ReactNode } from "react";

export const metadata = {
  title: "About · Chesstalk",
  description:
    "The full Chesstalk engine: how games become facts, metrics, six axes, ATK, DEF, MNT, OVR, tiers and archetypes.",
};

const METRICS: { name: string; definition: string; n: string }[] = [
  {
    name: "Score",
    definition:
      "One point per win, half per draw, zero per loss, divided by games. This is the base result rate.",
    n: "games",
  },
  {
    name: "Win, draw, loss rate",
    definition: "Each result count divided by games.",
    n: "games",
  },
  {
    name: "Score as White / Black",
    definition: "The same score formula, split by the colour you played.",
    n: "games in that colour",
  },
  {
    name: "Score vs higher rated",
    definition:
      "Score in games where the opponent's rating was above yours.",
    n: "games against higher-rated opponents",
  },
  {
    name: "Performance rating",
    definition:
      "Mean opponent rating + 400 × log10(p / (1 − p)), where p is your score in rated games clamped between 1% and 99%. It is an Elo-style estimate, not an official rating.",
    n: "rated games with both ratings",
  },
  {
    name: "Mate win share",
    definition: "Wins by checkmate divided by wins.",
    n: "wins",
  },
  {
    name: "Quick win share",
    definition: "Wins finished in 40 plies or fewer divided by wins.",
    n: "wins",
  },
  {
    name: "Aggression index",
    definition:
      "Average number of captures plus checks you made in the first 30 plies of each game.",
    n: "games",
  },
  {
    name: "Opposite castling rate",
    definition:
      "Games where you and your opponent castled on opposite sides, divided by games where you castled.",
    n: "games where you castled",
  },
  {
    name: "Save rate",
    definition:
      "Games where you were at least three pawns down and still drew or won, divided by games where you were at least three pawns down.",
    n: "games with a three-pawn deficit",
  },
  {
    name: "Average loss length",
    definition: "Mean number of plies in games you lost.",
    n: "losses",
  },
  {
    name: "Early collapse rate",
    definition: "Losses in 40 plies or fewer divided by all games.",
    n: "games",
  },
  {
    name: "Comeback rate",
    definition:
      "Wins after being at least three pawns down, divided by games where you were at least three pawns down.",
    n: "games with a three-pawn deficit",
  },
  {
    name: "Blown win rate",
    definition:
      "Games where you were at least three pawns up but did not win, divided by games where you were at least three pawns up.",
    n: "games with a three-pawn advantage",
  },
  {
    name: "Timeout loss rate",
    definition: "Losses on time divided by all games.",
    n: "games",
  },
  {
    name: "Time trouble rate",
    definition:
      "Live games where your lowest remaining clock was at or below 10% of the starting clock, divided by live games with usable clock data. Daily games are excluded because their clock counts down over days.",
    n: "live games with clock data",
  },
  {
    name: "Opening concentration",
    definition:
      "Herfindahl index of how often you repeat each opening, calculated per colour and averaged over the colours you played. A value near 1 means one opening dominates; lower means a wider repertoire.",
    n: "games with an ECO code or opening name",
  },
  {
    name: "Opening breadth",
    definition:
      "Normalised Shannon entropy of your opening choices per colour, averaged over colours. Higher means more different openings.",
    n: "games with an ECO code or opening name",
  },
  {
    name: "Score in main openings",
    definition:
      "Your score in the opening you played most often as White and the one you played most often as Black, pooled.",
    n: "games in those two openings",
  },
  {
    name: "Early parity rate",
    definition:
      "Games where the material balance at ply 20 was within one pawn of level, divided by games that reached ply 20.",
    n: "games reaching ply 20",
  },
  {
    name: "Endgame conversion",
    definition: "Endgames won divided by endgames reached.",
    n: "endgames",
  },
  {
    name: "Endgame hold",
    definition: "Endgames drawn or won divided by endgames reached.",
    n: "endgames",
  },
  {
    name: "Endgame score",
    definition: "Score in games that reached an endgame.",
    n: "endgames",
  },
  {
    name: "Score after a loss",
    definition:
      "Score in the next game started within 30 minutes of a loss. Games after a longer break are ignored so a fresh session is not counted as tilt.",
    n: "games following a loss in the same session",
  },
  {
    name: "Monthly consistency",
    definition:
      "One minus the standard deviation of your monthly score. Higher means your results varied less from month to month.",
    n: "months with games",
  },
];

const AXES: {
  name: string;
  components: { metric: string; weight: string }[];
}[] = [
  {
    name: "Attack",
    components: [
      { metric: "Score as White", weight: "30%" },
      { metric: "Mate win share", weight: "15%" },
      { metric: "Quick win share", weight: "20%" },
      { metric: "Aggression index", weight: "20%" },
      { metric: "Opposite castling rate", weight: "15%" },
    ],
  },
  {
    name: "Defence",
    components: [
      { metric: "Score as Black", weight: "25%" },
      { metric: "Save rate", weight: "20%" },
      { metric: "Score vs higher rated", weight: "25%" },
      { metric: "Average loss length", weight: "15%" },
      { metric: "Early collapse rate (lower is better)", weight: "15%" },
    ],
  },
  {
    name: "Opening",
    components: [
      { metric: "Score in main openings", weight: "50%" },
      { metric: "Opening concentration", weight: "20%" },
      { metric: "Early parity rate", weight: "30%" },
    ],
  },
  {
    name: "Endgame",
    components: [
      { metric: "Endgame conversion", weight: "40%" },
      { metric: "Endgame hold", weight: "30%" },
      { metric: "Endgame score", weight: "30%" },
    ],
  },
  {
    name: "Time management",
    components: [
      { metric: "Timeout loss rate (lower is better)", weight: "45%" },
      { metric: "Time trouble rate (lower is better)", weight: "55%" },
    ],
  },
  {
    name: "Resilience",
    components: [
      { metric: "Comeback rate", weight: "35%" },
      { metric: "Score after a loss", weight: "35%" },
      { metric: "Monthly consistency", weight: "30%" },
    ],
  },
];

function Section({
  title,
  children,
}: {
  title: string;
  children: ReactNode;
}) {
  return (
    <section>
      <h2 className="font-display text-2xl text-liquorice">{title}</h2>
      {children}
    </section>
  );
}

export default function AboutPage() {
  return (
    <div className="mx-auto max-w-prose px-4 py-12 sm:px-6">
      <p className="font-mono text-xs uppercase tracking-[0.2em] text-glaze-bright">
        About the club
      </p>
      <h1 className="mt-2 font-display text-4xl text-egghead">
        How the card is built
      </h1>

      <div className="panel mt-6 space-y-6 p-6 text-[1.02rem] leading-relaxed">
        <Section title="Public data, deterministic scores">
          <p className="mt-2">
            We read a player&apos;s public Chess.com profile, ratings and monthly
            game archives. Every number on the card is computed by our own Go
            engine from those games: no vibes, no scraped screenshots, and no
            model doing arithmetic. This page documents the whole engine, from
            the sample we choose to the final OVR.
          </p>
        </Section>

        <Section title="The sample">
          <ul className="mt-2 list-disc space-y-2 pl-5">
            <li>
              Only rated standard-chess games with a replayable PGN are used.
              Variants, unrated games and games without a PGN are skipped.
            </li>
            <li>
              A card covers one time class: bullet, blitz, rapid or daily. When
              you do not pick a class, the engine chooses the class with the
              most games in the fetched window. An explicitly requested class is
              read even if another class is busier.
            </li>
            <li>
              The engine walks monthly archives from newest to oldest, then caps
              the sample at the newest games in the chosen class. The cap is
              applied inside that class, never across classes.
            </li>
            <li>
              Upstream requests are serial and conditional, with a contact
              User-Agent. We do not hammer the Chess.com API.
            </li>
            <li>
              Confidence is based on the number of analysed games: fewer than
              30 is low, 30 to 99 is medium, and 100 or more is high.
            </li>
          </ul>
        </Section>

        <Section title="From PGN to facts">
          <p className="mt-2">
            Each PGN is replayed from the starting position. For every move the
            engine records material balance using standard piece values. It then
            derives a compact fact record: result, colour, ratings, ECO and
            opening name, opening ply-20 balance, captures and checks in the
            first 30 plies, castling sides, maximum deficit and advantage,
            whether an endgame was reached, whether the game ended by mate or
            timeout, and, for live games, the lowest clock ratio.
          </p>
          <p className="mt-2">
            A three-pawn swing makes a comeback or a blown win possible. An
            endgame starts when both sides have 20 or fewer points of non-pawn
            material. Time trouble starts at 10% or less of the starting clock.
            These thresholds live in the same versioned scoring configuration as
            the axis weights.
          </p>
        </Section>

        <Section title="Every metric">
          <p className="mt-2">
            Rates always carry their own denominator as the sample size. A ratio
            with no eligible games is omitted rather than reported as zero.
          </p>
          <div className="mt-3 overflow-x-auto">
            <table className="w-full border-collapse text-left text-sm">
              <caption className="sr-only">
                Metric definitions and sample sizes
              </caption>
              <thead>
                <tr className="border-b border-liquorice/25">
                  <th scope="col" className="py-2 pr-3 font-display">
                    Metric
                  </th>
                  <th scope="col" className="py-2 pr-3 font-display">
                    Definition
                  </th>
                  <th scope="col" className="py-2 font-display">
                    n
                  </th>
                </tr>
              </thead>
              <tbody>
                {METRICS.map((metric) => (
                  <tr
                    key={metric.name}
                    className="border-b border-liquorice/10 align-top"
                  >
                    <th scope="row" className="py-2 pr-3 font-semibold">
                      {metric.name}
                    </th>
                    <td className="py-2 pr-3">{metric.definition}</td>
                    <td className="py-2 text-liquorice/75">{metric.n}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Section>

        <Section title="From metrics to the six axes">
          <p className="mt-2">
            Each axis is a weighted average of its components. A component is
            first scaled linearly between calibration bounds for that metric,
            with the direction flipped when lower is better. It is then shrunk
            toward a neutral 0.5 using the sample size:{" "}
            <code className="rounded bg-liquorice/10 px-1">
              (n × value + 8 × 0.5) / (n + 8)
            </code>
            . Shrinkage stops a handful of games from producing an extreme
            score. The weighted average is multiplied by 99 and rounded.
          </p>
          <p className="mt-2">
            Every component has a minimum sample size, between 2 and 15 games.
            Below that minimum the component is skipped and the remaining
            weights are renormalised. If no component on an axis has enough
            data, the axis is shown as <em>n/a</em>, never plotted as zero.
          </p>
          <div className="mt-3 space-y-3">
            {AXES.map((axis) => (
              <div
                key={axis.name}
                className="rounded border border-liquorice/15 p-3"
              >
                <h3 className="font-display text-lg">{axis.name}</h3>
                <ul className="mt-1 text-sm">
                  {axis.components.map((component) => (
                    <li key={component.metric} className="flex justify-between gap-3">
                      <span>{component.metric}</span>
                      <span className="font-mono text-liquorice/70">
                        {component.weight}
                      </span>
                    </li>
                  ))}
                </ul>
              </div>
            ))}
          </div>
        </Section>

        <Section title="ATK, DEF, MNT and OVR">
          <ul className="mt-2 list-disc space-y-2 pl-5">
            <li>
              <strong>ATK</strong> is the Attack axis score from 0 to 99.
            </li>
            <li>
              <strong>DEF</strong> is the Defence axis score from 0 to 99.
            </li>
            <li>
              <strong>MNT</strong> blends Time management (35%), Resilience
              (35%) and conversion (30%). Conversion is half blown-win avoidance
              and half endgame conversion. Missing parts are dropped and the
              remaining weights are renormalised.
            </li>
            <li>
              <strong>OVR</strong> is half rating and half shape of play. The
              rating score maps the primary time-class rating onto 400–2800 and
              scales it to 0–99. The shape score is the mean of the available
              ATK, DEF and MNT values. OVR is the rounded average of those two
              halves. If one half is unavailable, the other is used on its own;
              if neither exists, OVR is 0.
            </li>
          </ul>
          <p className="mt-3">
            Because OVR is half rating, two players with the same results can
            have different OVRs when their play shapes differ. Conversely, a
            high rating lifts OVR even before the axes are complete.
          </p>
        </Section>

        <Section title="Tiers and archetypes">
          <ul className="mt-2 list-disc space-y-2 pl-5">
            <li>
              Tiers: <strong>walnut</strong> 0–54, <strong>brass</strong> 55–69,{" "}
              <strong>ivory</strong> 70–84, <strong>emerald</strong> 85–99.
            </li>
            <li>
              The highest available axis picks the archetype: Attack is the
              Knight (Tactician), Defence the King (Fortress), Opening the
              Bishop (Theorist), Endgame the Rook (Technician), and Time
              management or Resilience the Pawn (Grinder).
            </li>
            <li>
              The second-highest axis becomes the secondary tendency. If OVR is
              at least 85 and the lowest axis is at least 65, the card becomes
              the Queen (Sovereign) instead.
            </li>
            <li>
              When the leading axis is less than 5 points ahead of the second,
              no single style dominates, so the card falls back to the Pawn and
              is marked provisional.
            </li>
            <li>
              A card is also provisional when the sample is below 30 games. The
              ribbon is a warning about evidence, not a downgrade.
            </li>
          </ul>
        </Section>

        <Section title="Strengths and weaknesses">
          <p className="mt-2">
            The engine keeps 12 calibrated insight rules, including endgame
            conversion, opening preparation, time management, tilt resistance,
            play as Black, sharp finishing, comeback ability, early resilience,
            defensive saves, consistency, aggression and mate finishing. Each
            rule has one metric, a direction and calibration bounds. The rule
            with the strongest normalised signal becomes the strength, and the
            weakest different rule becomes the weakness. Each rule also has a
            minimum sample size, so a thin metric cannot win.
          </p>
        </Section>

        <Section title="The scouting report and the coach">
          <p className="mt-2">
            The opening sentence is generated in Go from the sample and
            confidence. When an LLM is configured, it writes the playstyle and
            the bullet lists using only the numbers on the card; every number in
            its reply is checked against the supplied analysis. If the reply is
            invalid or the model is unavailable, deterministic template text is
            used instead. The coach chat sees the same card and is instructed to
            stay inside those numbers.
          </p>
        </Section>

        <Section title="Heuristics, not a verdict">
          <p className="mt-2">
            The scores are a consistent way to look at your games, not an
            official rating, a scouting report, or a judgement about a person.
            Small samples are labelled provisional, missing axes are labelled
            n/a, and the engine never speculates about cheating or character.
          </p>
        </Section>

        <Section title="Attribution and removal">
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
            of this instance with the username.
          </p>
        </Section>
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
