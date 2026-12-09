import type { RadarAxisName } from "./types";

export interface Archetype {
  name: string;
  tagline: string;
  piece: PieceName;
}

export type PieceName =
  | "knight"
  | "bishop"
  | "rook"
  | "king"
  | "pawn"
  | "queen";

const ARCHETYPES: Record<string, Archetype> = {
  knight: {
    name: "The Tactician",
    tagline: "Forks, sacrifices, sharp play",
    piece: "knight",
  },
  bishop: {
    name: "The Theorist",
    tagline: "Opening depth, long-range plans",
    piece: "bishop",
  },
  rook: {
    name: "The Technician",
    tagline: "Endgame precision",
    piece: "rook",
  },
  king: {
    name: "The Fortress",
    tagline: "Hard to crack",
    piece: "king",
  },
  pawn: {
    name: "The Grinder",
    tagline: "Patient, resilient, steady clock",
    piece: "pawn",
  },
  queen: {
    name: "The Sovereign",
    tagline: "Strong and balanced",
    piece: "queen",
  },
};

export const PIECES: PieceName[] = [
  "knight",
  "bishop",
  "rook",
  "king",
  "pawn",
  "queen",
];

/** Resolves either a piece key ("rook") or a display name ("The Technician"). */
export function archetypeFor(value: string | null | undefined): Archetype {
  if (!value) return ARCHETYPES.knight!;
  const key = value.trim().toLowerCase();
  if (ARCHETYPES[key]) return ARCHETYPES[key]!;
  for (const archetype of Object.values(ARCHETYPES)) {
    if (archetype.name.toLowerCase() === key) return archetype;
  }
  return ARCHETYPES.knight!;
}

export interface AxisMeta {
  key: RadarAxisName;
  label: string;
  short: string;
}

/** Fixed clockwise order from the top, as specified in design.md. */
export const AXES: AxisMeta[] = [
  { key: "attack", label: "Attack", short: "Atk" },
  { key: "defence", label: "Defence", short: "Def" },
  { key: "opening", label: "Opening", short: "Open" },
  { key: "endgame", label: "Endgame", short: "End" },
  { key: "time_management", label: "Time Management", short: "Time" },
  { key: "resilience", label: "Resilience", short: "Res" },
];

const METRIC_NAMES: Record<string, string> = {
  aggression_index: "Aggression index",
  early_collapse_rate: "Early collapse rate",
  endgame_conversion: "Endgame conversion",
  endgame_hold: "Endgame hold",
  endgame_score: "Endgame score",
  save_rate: "Save rate",
  comeback_rate: "Comeback rate",
  timeout_loss_rate: "Timeout loss rate",
  time_trouble_rate: "Time trouble rate",
  score: "Score",
  score_white: "Score as White",
  score_black: "Score as Black",
  score_vs_higher: "Score vs higher rated",
  mate_win_share: "Mate win share",
  quick_win_share: "Quick win share",
  opposite_castling_rate: "Opposite castling rate",
  avg_loss_length: "Average loss length",
  opening_concentration: "Opening concentration",
  opening_breadth: "Opening breadth",
  score_most_played_openings: "Score in main openings",
  early_parity_rate: "Early parity rate",
  post_loss_score: "Score after a loss",
  monthly_consistency: "Monthly consistency",
  performance_rating: "Performance rating",
};

export function metricLabel(key: string): string {
  return (
    METRIC_NAMES[key] ??
    key
      .split("_")
      .map((part) => part.charAt(0).toUpperCase() + part.slice(1))
      .join(" ")
  );
}
