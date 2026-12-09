// Types mirror the JSON contract in api/internal/analysis/types.go and the
// response wrappers in api/internal/httpapi. Keep them in sync with
// endpoints.md; the API is the source of truth for every number shown.

export type RadarAxisName =
  | "attack"
  | "defence"
  | "opening"
  | "endgame"
  | "time_management"
  | "resilience";

export interface Player {
  username: string;
  display_username: string;
  player_id: number;
  title: string | null;
  avatar_url: string | null;
  country_code: string | null;
  status: string;
  profile_url: string;
  joined_at: string;
}

export interface AnalysisWindow {
  time_class: string;
  from: string;
  to: string;
  games_analyzed: number;
  months_covered: number;
  games_by_time_class: Record<string, number>;
}

export interface Confidence {
  level: string;
  games: number;
}

export interface Insight {
  key: string;
  label: string;
  evidence: Record<string, number>;
}

export interface CardSummary {
  ovr: number;
  atk: number;
  def: number;
  mnt: number;
  archetype: string;
  secondary_archetype: string;
  provisional: boolean;
  tier: string;
  strength: Insight;
  weakness: Insight;
}

export interface RadarAxis {
  axis: RadarAxisName;
  value: number;
  available: boolean;
  n: number;
}

export interface Metric {
  value: number;
  n: number;
}

export interface Ratings {
  current: number;
  peak: number;
}

export interface InsightItem {
  text: string;
  metric_keys: string[];
}

export interface Insights {
  summary: string;
  playstyle: string;
  strengths: InsightItem[];
  weaknesses: InsightItem[];
  training_tips: InsightItem[];
  ai_generated: boolean;
  model?: string;
  prompt_version?: string;
  generated_at?: string;
}

export interface PlayerAnalysis {
  schema_version: number;
  scoring_version: number;
  player: Player;
  window: AnalysisWindow;
  as_of: string;
  data_through: string;
  confidence: Confidence;
  card: CardSummary;
  radar: RadarAxis[];
  metrics: Record<string, Metric>;
  ratings: Ratings;
  insights: Insights | null;
  /** Response-only freshness fields. */
  stale?: boolean;
  can_refresh_at?: string | null;
}

export interface JobProgress {
  phase?: string;
  months_done?: number;
  months_total?: number;
  games_total?: number;
  games_processed?: number;
  message?: string;
}

export interface Job {
  id: number;
  kind: string;
  status: "queued" | "running" | "succeeded" | "failed" | string;
  attempts: number;
  max_attempts: number;
  progress: JobProgress;
  result?: unknown;
  error?: string;
  created_at: string;
  updated_at: string;
}

export interface ChatMessage {
  role: "user" | "assistant";
  content: string;
}

export interface ApiErrorBody {
  code: string;
  message: string;
  details?: Record<string, unknown>;
}

/** A second analysis used by the compare screen. */
export interface Comparison {
  a: PlayerAnalysis;
  b: PlayerAnalysis;
}
