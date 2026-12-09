import Link from "next/link";
import type { ReactNode } from "react";
import { PieceIcon } from "./PieceIcon";

export type ErrorKind =
  | "not_found"
  | "closed"
  | "rate_limited"
  | "upstream"
  | "generic"
  | "analysis_missing";

const COPY: Record<
  ErrorKind,
  { title: string; body: string; piece: "knight" | "pawn" | "rook" }
> = {
  not_found: {
    title: "No such player on this board.",
    body: "Check the spelling of the Chess.com username. Public profiles are case-insensitive.",
    piece: "knight",
  },
  closed: {
    title: "That account is closed.",
    body: "Chess.com reports this account as closed, so there is nothing public to analyse. No judgement implied.",
    piece: "pawn",
  },
  rate_limited: {
    title: "Zugzwang.",
    body: "You are moving a little too quickly. Wait a moment, then try again.",
    piece: "rook",
  },
  upstream: {
    title: "The board is unavailable.",
    body: "Chess.com is not answering right now. Your card will still be here when it is.",
    piece: "rook",
  },
  generic: {
    title: "A piece went missing.",
    body: "Something unexpected happened. Trying again usually finds it.",
    piece: "pawn",
  },
  analysis_missing: {
    title: "No card for this player yet.",
    body: "Start an analysis and we will build the card from their public games.",
    piece: "knight",
  },
};

export function StatePanel({
  kind,
  message,
  action,
}: {
  kind: ErrorKind;
  message?: string;
  action?: ReactNode;
}) {
  const copy = COPY[kind];
  return (
    <section
      className="dark-panel mx-auto max-w-xl p-6 text-center sm:p-8"
      role="alert"
      aria-live="polite"
    >
      <div className="mx-auto flex h-20 w-20 items-center justify-center rounded-full border-2 border-brass bg-liquorice-soft text-glaze">
        <PieceIcon piece={copy.piece} size={44} />
      </div>
      <h2 className="mt-4 font-display text-2xl text-egghead">{copy.title}</h2>
      <p className="mx-auto mt-2 max-w-prose text-egghead-dim">
        {message ?? copy.body}
      </p>
      <div className="mt-6 flex flex-wrap items-center justify-center gap-3">
        {action ?? (
          <Link
            href="/"
            className="inline-flex min-h-11 items-center rounded-panel border-2 border-liquorice bg-glaze px-5 font-semibold text-liquorice shadow-key transition active:translate-y-[3px] active:shadow-none"
          >
            Back to the club
          </Link>
        )}
      </div>
    </section>
  );
}


