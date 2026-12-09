import type { PlayerAnalysis } from "./types";

/** A complete, realistic analysis used by component tests. */
export function analysisFixture(
  overrides: Partial<PlayerAnalysis> = {},
): PlayerAnalysis {
  return {
    schema_version: 1,
    scoring_version: 2,
    player: {
      username: "erik",
      display_username: "erik",
      player_id: 41,
      title: null,
      avatar_url: null,
      country_code: "US",
      status: "staff",
      profile_url: "https://www.chess.com/member/erik",
      joined_at: "2007-05-07T16:50:00Z",
    },
    window: {
      time_class: "daily",
      from: "2026-01-04",
      to: "2026-12-01",
      games_analyzed: 99,
      months_covered: 12,
      games_by_time_class: { daily: 99 },
    },
    as_of: "2026-12-08T11:15:09Z",
    data_through: "2026-12-01T03:46:38Z",
    confidence: { level: "medium", games: 99 },
    card: {
      ovr: 51,
      atk: 33,
      def: 63,
      mnt: 73,
      archetype: "pawn",
      secondary_archetype: "rook",
      provisional: false,
      tier: "walnut",
      strength: {
        key: "early_resilience",
        label: "Early resilience",
        evidence: { early_collapse_rate: 0.040404 },
      },
      weakness: {
        key: "aggression",
        label: "Passivity",
        evidence: { aggression_index: 2.565657 },
      },
    },
    radar: [
      { axis: "attack", value: 33, available: true, n: 99 },
      { axis: "defence", value: 63, available: true, n: 99 },
      { axis: "opening", value: 70, available: true, n: 99 },
      { axis: "endgame", value: 77, available: true, n: 40 },
      { axis: "time_management", value: 95, available: false, n: 0 },
      { axis: "resilience", value: 58, available: true, n: 70 },
    ],
    metrics: {
      aggression_index: { value: 2.565657, n: 99 },
      early_collapse_rate: { value: 0.040404, n: 99 },
      endgame_conversion: { value: 0.72, n: 40 },
    },
    ratings: { current: 1497, peak: 2065 },
    insights: {
      summary: "A resilient daily player with a patient style.",
      playstyle: "Solid, then sharp when the board opens.",
      strengths: [
        {
          text: "You avoid early collapses.",
          metric_keys: ["early_collapse_rate"],
        },
      ],
      weaknesses: [
        {
          text: "Your aggression index is 2.565657.",
          metric_keys: ["aggression_index"],
        },
      ],
      training_tips: [
        {
          text: "Practise active piece placement.",
          metric_keys: ["aggression_index"],
        },
      ],
      ai_generated: true,
      model: "gemini-3.5-flash-lite",
      prompt_version: "insights-v1",
      generated_at: "2026-12-08T11:15:11Z",
    },
    stale: false,
    can_refresh_at: null,
    ...overrides,
  };
}
