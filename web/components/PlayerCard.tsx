"use client";

import { useRef } from "react";
import { archetypeFor } from "@/lib/archetypes";
import { formatDate, formatCount, titleCase } from "@/lib/format";
import type { CardSummary, PlayerAnalysis } from "@/lib/types";
import { PieceIcon } from "./PieceIcon";

function countryFlag(code: string | null): string | null {
  if (!code) return null;
  const letters = code.trim().toUpperCase();
  if (!/^[A-Z]{2}$/.test(letters)) return null;
  return String.fromCodePoint(
    ...[...letters].map((letter) => 127397 + letter.charCodeAt(0)),
  );
}

const CARD_TIERS = ["walnut", "brass", "ivory", "emerald"] as const;

/** Keeps an unexpected server value from producing an unstyled card. */
function safeTier(tier: string): (typeof CARD_TIERS)[number] {
  return CARD_TIERS.includes(tier as (typeof CARD_TIERS)[number])
    ? (tier as (typeof CARD_TIERS)[number])
    : "walnut";
}

function Stat({
  label,
  value,
}: {
  label: string;
  value: number;
}) {
  const width = Math.max(0, Math.min(99, value));
  return (
    <div className="min-w-0 text-center">
      <div className="font-mono text-lg font-semibold leading-none sm:text-xl">
        {value}
      </div>
      <div className="mt-1 font-display text-[0.6rem] tracking-[0.18em] opacity-80">
        {label}
      </div>
      <div
        className="mt-1.5 h-1.5 w-full overflow-hidden rounded-full bg-black/30"
        role="presentation"
      >
        <div
          className="h-full rounded-full bg-glaze"
          style={{ width: `${width}%` }}
        />
      </div>
    </div>
  );
}

function InsightLine({
  kind,
  label,
}: {
  kind: "strength" | "weakness";
  label: string;
}) {
  return (
    <div className="flex items-start gap-2 text-left text-[0.72rem] leading-snug">
      <span
        aria-hidden="true"
        className="mt-px font-mono text-sm font-bold text-glaze"
      >
        {kind === "strength" ? "+" : "−"}
      </span>
      <span>
        <span className="font-semibold capitalize">{kind}:</span>{" "}
        <span className="opacity-95">{label}</span>
      </span>
    </div>
  );
}

interface PlayerCardProps {
  analysis: PlayerAnalysis;
  className?: string;
}

/**
 * The collectible 5:7 player card. Every number comes verbatim from the API.
 */
export function PlayerCard({ analysis, className = "" }: PlayerCardProps) {
  const { player, card, window: sample, confidence, as_of } = analysis;
  const primary = archetypeFor(card.archetype);
  const secondary = card.secondary_archetype
    ? archetypeFor(card.secondary_archetype)
    : null;
  const flag = countryFlag(player.country_code);
  const faceRef = useRef<HTMLDivElement>(null);

  const moveSheen = (event: React.PointerEvent<HTMLDivElement>) => {
    const node = faceRef.current;
    if (!node) return;
    const rect = node.getBoundingClientRect();
    node.style.setProperty("--sheen-x", `${event.clientX - rect.left}px`);
    node.style.setProperty("--sheen-y", `${event.clientY - rect.top}px`);
  };

  const tier = safeTier(card.tier);

  const summary = [
    `${player.display_username}, overall ${card.ovr} out of 99.`,
    `Archetype ${primary.name}.`,
    `Attack ${card.atk}, defence ${card.def}, mental ${card.mnt}.`,
    `Strength ${card.strength.label}. Weakness ${card.weakness.label}.`,
    `Based on ${formatCount(confidence.games)} ${sample.time_class} games, as of ${formatDate(as_of)}.`,
    confidence.level === "low" || card.provisional
      ? "Provisional card with a small sample."
      : "",
  ]
    .filter(Boolean)
    .join(" ");

  return (
    <article
      className={`player-card card-tier-${tier} ${className}`}
      data-tier={tier}
      onPointerMove={moveSheen}
    >
      <p className="sr-only">{summary}</p>
      <div ref={faceRef} className="player-card-face">
        <div className="card-sheen" aria-hidden="true" />
        <div className="card-watermark" aria-hidden="true">
          <PieceIcon piece={primary.piece} size={170} />
        </div>

        {card.provisional || confidence.level === "low" ? (
          <div className="card-ribbon">Provisional</div>
        ) : null}

        <header className="flex items-start justify-between gap-2">
          <div>
            <div className="font-display text-5xl font-bold leading-none tracking-tight sm:text-6xl">
              {card.ovr}
            </div>
            <div className="mt-1.5 flex items-center gap-1.5 font-display text-[0.68rem] tracking-[0.14em]">
              <PieceIcon
                piece={primary.piece}
                size={18}
                title={`${primary.name} piece`}
              />
              <span>{primary.name.replace(/^The /, "").toUpperCase()}</span>
            </div>
          </div>
          <div className="flex flex-col items-end gap-1.5">
            {flag ? (
              <span
                className="rounded border border-current/30 bg-black/15 px-2 py-1 text-base leading-none"
                title={player.country_code ?? undefined}
                aria-label={`Country ${player.country_code}`}
              >
                {flag}
              </span>
            ) : null}
            {player.title ? (
              <span className="rounded border border-current/40 px-1.5 py-0.5 font-mono text-[0.68rem] font-bold">
                {player.title}
              </span>
            ) : null}
          </div>
        </header>

        <div className="mt-3 flex justify-center">
          <div className="card-avatar">
            {player.avatar_url ? (
              // eslint-disable-next-line @next/next/no-img-element -- Chess.com avatar hosts vary.
              <img
                src={player.avatar_url}
                alt={`${player.display_username} avatar`}
                loading="lazy"
                referrerPolicy="no-referrer"
              />
            ) : (
              <PieceIcon
                piece={primary.piece}
                size={64}
                title={`${primary.name} silhouette`}
              />
            )}
          </div>
        </div>

        <div className="mt-3 text-center">
          <div className="name-plate">
            <span className="truncate">{player.display_username}</span>
          </div>
          <p className="mt-1.5 font-display text-[0.78rem] tracking-wide opacity-90">
            {primary.name}
          </p>
          <p className="text-[0.68rem] leading-tight opacity-75">
            {primary.tagline}
          </p>
          {secondary && secondary.piece !== primary.piece ? (
            <p className="mt-0.5 flex items-center justify-center gap-1 text-[0.65rem] opacity-70">
              <PieceIcon piece={secondary.piece} size={11} />
              with {secondary.name.replace(/^The /, "")} tendencies
            </p>
          ) : null}
        </div>

        <div className="mt-3 grid grid-cols-3 gap-2 border-y border-current/20 py-2.5">
          <Stat label="ATK" value={card.atk} />
          <Stat label="DEF" value={card.def} />
          <Stat label="MNT" value={card.mnt} />
        </div>

        <div className="mt-2.5 space-y-1.5">
          <InsightLine kind="strength" label={card.strength.label} />
          <InsightLine kind="weakness" label={card.weakness.label} />
        </div>

        <footer className="mt-auto flex flex-wrap items-center justify-center gap-x-2 gap-y-0.5 pt-2 text-center font-mono text-[0.62rem] opacity-75">
          <span>As of {formatDate(as_of)}</span>
          <span aria-hidden="true">·</span>
          <span>{titleCase(sample.time_class)}</span>
          <span aria-hidden="true">·</span>
          <span>n={formatCount(sample.games_analyzed)}</span>
        </footer>
      </div>
    </article>
  );
}

/** A compact card used by featured rows and compare headers. */
export function MiniCard({
  analysis,
  href,
}: {
  analysis: PlayerAnalysis;
  href: string;
}) {
  const primary = archetypeFor(analysis.card.archetype);
  const tier = safeTier(analysis.card.tier);
  return (
    <a
      href={href}
      className={`mini-card card-tier-${tier}`}
      data-tier={tier}
    >
      <div className="flex items-center justify-between gap-3">
        <div className="min-w-0">
          <div className="font-display text-3xl font-bold leading-none">
            {analysis.card.ovr}
          </div>
          <div className="mt-1 truncate font-display text-sm">
            {analysis.player.display_username}
          </div>
          <div className="truncate text-[0.7rem] opacity-75">
            {primary.name}
          </div>
        </div>
        <div className="shrink-0 opacity-90">
          {analysis.player.avatar_url ? (
            // eslint-disable-next-line @next/next/no-img-element -- Chess.com avatar hosts vary.
            <img
              src={analysis.player.avatar_url}
              alt=""
              className="h-12 w-12 rounded-full border border-current/40 object-cover"
              loading="lazy"
              referrerPolicy="no-referrer"
            />
          ) : (
            <PieceIcon piece={primary.piece} size={44} />
          )}
        </div>
      </div>
      <div className="mt-3 grid grid-cols-3 gap-1 border-t border-current/20 pt-2 text-center font-mono text-xs">
        <span>ATK {analysis.card.atk}</span>
        <span>DEF {analysis.card.def}</span>
        <span>MNT {analysis.card.mnt}</span>
      </div>
      <span className="sr-only">
        Open {analysis.player.display_username}&apos;s card
      </span>
    </a>
  );
}

export type { CardSummary };
