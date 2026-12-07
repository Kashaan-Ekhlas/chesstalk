# Scoring Calibration

Generated: 2026-12-06T08:47:58Z  
Rebuilt: 2026-12-06T08:51:31Z from the captured sample, rescored with the current `scoring.json`  
Command: `go run ./cmd/calibrate -seed 20261206 -window 6 -max-games 300 -min-games 30`

Sampled from Chess.com leaderboards, titled lists and country player lists.
Every score below comes from the deterministic Go engine over real published games.
Upstream calls were serial and used the configured contact User-Agent.

- candidates discovered: 5076
- players attempted: 231
- players skipped (inactive, too few games, errors): 81
- players analysed: 150
- window: 6 months, max 300 games per player, minimum 30 analysed games

## Rating bands and OVR

| Band | Players | Mean OVR | Mean ATK | Mean DEF | Mean MNT |
| --- | ---: | ---: | ---: | ---: | ---: |
| < 800 | 89 | 26.7 | 50.8 | 40.3 | 56.8 |
| 800-1199 | 18 | 37.1 | 43.1 | 49.4 | 58.5 |
| 1200-1599 | 9 | 44.4 | 33.8 | 54.9 | 56.1 |
| 1600-1999 | 4 | 56.8 | 31.8 | 71.2 | 53.5 |
| 2000-2399 | 7 | 64.9 | 31.1 | 69.7 | 52.9 |
| 2400+ | 23 | 73.1 | 30.6 | 74.9 | 53.0 |

OVR percentile 5/50/95: 19 / 32 / 76. Pearson correlation between rating and OVR: 0.974. Mean OVR is monotonically non-decreasing across populated bands.

### Tier and archetype mix

| Tier | Count |
| --- | ---: |
| brass | 14 |
| emerald | 1 |
| ivory | 17 |
| walnut | 118 |

| Archetype | Count |
| --- | ---: |
| bishop | 4 |
| king | 17 |
| knight | 4 |
| pawn | 116 |
| rook | 9 |

## Component bounds

Suggested bounds are the 5th and 95th percentiles of the observed distribution for players meeting the component's `min_n`; a metric with fewer than 10 usable players keeps its current bounds. `higher_better` is unchanged.

| Metric | Used by | n | Current [lo, hi] | Observed p05 / p50 / p95 | Suggested [lo, hi] |
| --- | --- | ---: | --- | --- | --- |
| `aggression_index` | attack | 150 | [2.69, 5.24] | 2.69 / 3.84 / 5.24 | [2.69, 5.24] |
| `avg_loss_length` | defence | 150 | [39.2, 91.3] | 39.2 / 61.6 / 91.3 | [39.2, 91.3] |
| `comeback_rate` | resilience | 150 | [0.203, 0.567] | 0.203 / 0.414 / 0.567 | [0.203, 0.567] |
| `early_collapse_rate` | defence | 150 | [0.011, 0.303] | 0.011 / 0.098 / 0.303 | [0.011, 0.303] |
| `early_parity_rate` | opening | 150 | [0.226, 0.937] | 0.226 / 0.652 / 0.937 | [0.226, 0.937] |
| `endgame_conversion` | endgame | 149 | [0.303, 0.599] | 0.303 / 0.468 / 0.599 | [0.303, 0.599] |
| `endgame_hold` | endgame | 149 | [0.389, 0.755] | 0.389 / 0.559 / 0.755 | [0.389, 0.755] |
| `endgame_score` | endgame | 149 | [0.382, 0.654] | 0.382 / 0.512 / 0.654 | [0.382, 0.654] |
| `mate_win_share` | attack | 150 | [0.142, 0.602] | 0.142 / 0.333 / 0.602 | [0.142, 0.602] |
| `monthly_consistency` | resilience | 141 | [0.695, 0.985] | 0.695 / 0.916 / 0.985 | [0.695, 0.985] |
| `opening_concentration` | opening | 150 | [0.035, 0.319] | 0.035 / 0.102 / 0.319 | [0.035, 0.319] |
| `opposite_castling_rate` | attack | 136 | [0.049, 0.34] | 0.049 / 0.16 / 0.34 | [0.049, 0.34] |
| `post_loss_score` | resilience | 140 | [0.307, 0.709] | 0.307 / 0.5 / 0.709 | [0.307, 0.709] |
| `quick_win_share` | attack | 150 | [0.053, 0.658] | 0.053 / 0.275 / 0.658 | [0.053, 0.658] |
| `save_rate` | defence | 150 | [0.298, 0.645] | 0.298 / 0.475 / 0.645 | [0.298, 0.645] |
| `score_black` | defence | 150 | [0.37, 0.652] | 0.37 / 0.5 / 0.652 | [0.37, 0.652] |
| `score_most_played_openings` | opening | 110 | [0.342, 0.719] | 0.342 / 0.523 / 0.719 | [0.342, 0.719] |
| `score_vs_higher` | defence | 147 | [0.019, 0.39] | 0.019 / 0.163 / 0.39 | [0.019, 0.39] |
| `score_white` | attack | 150 | [0.381, 0.705] | 0.381 / 0.542 / 0.705 | [0.381, 0.705] |
| `time_trouble_rate` | time_management | 149 | [0, 0.546] | 0 / 0.174 / 0.546 | [0, 0.546] |
| `timeout_loss_rate` | time_management | 150 | [0, 0.302] | 0 / 0.049 / 0.302 | [0, 0.302] |

## Insight rule bounds

Strength/weakness rules reuse these metrics with their own `min_n`, so their distributions can differ from the radar components above.

| Rule | Metric | n | Current [lo, hi] | Observed p05 / p50 / p95 | Suggested [lo, hi] |
| --- | --- | ---: | --- | --- | --- |
| `aggression` | `aggression_index` | 150 | [2.69, 5.24] | 2.69 / 3.84 / 5.24 | [2.69, 5.24] |
| `comeback_ability` | `comeback_rate` | 150 | [0.203, 0.567] | 0.203 / 0.414 / 0.567 | [0.203, 0.567] |
| `early_resilience` | `early_collapse_rate` | 150 | [0.011, 0.303] | 0.011 / 0.098 / 0.303 | [0.011, 0.303] |
| `endgame_conversion` | `endgame_conversion` | 149 | [0.303, 0.599] | 0.303 / 0.468 / 0.599 | [0.303, 0.599] |
| `mate_finishing` | `mate_win_share` | 150 | [0.142, 0.602] | 0.142 / 0.333 / 0.602 | [0.142, 0.602] |
| `consistency` | `monthly_consistency` | 141 | [0.695, 0.985] | 0.695 / 0.916 / 0.985 | [0.695, 0.985] |
| `tilt_resistance` | `post_loss_score` | 140 | [0.307, 0.709] | 0.307 / 0.5 / 0.709 | [0.307, 0.709] |
| `sharp_finishing` | `quick_win_share` | 149 | [0.053, 0.646] | 0.053 / 0.274 / 0.646 | [0.053, 0.646] |
| `defensive_saves` | `save_rate` | 150 | [0.298, 0.645] | 0.298 / 0.475 / 0.645 | [0.298, 0.645] |
| `black_score` | `score_black` | 150 | [0.37, 0.652] | 0.37 / 0.5 / 0.652 | [0.37, 0.652] |
| `opening_prep` | `score_most_played_openings` | 110 | [0.342, 0.719] | 0.342 / 0.523 / 0.719 | [0.342, 0.719] |
| `time_management` | `time_trouble_rate` | 149 | [0, 0.546] | 0 / 0.174 / 0.546 | [0, 0.546] |

## Method notes

- Each candidate is analysed with the same pure engine used by the API; no LLM is involved.
- Players with fewer than 30 analysed games in the window are skipped.
- Rating bands use the primary time-class current rating at analysis time.
- Percentiles use linear interpolation between the two nearest order statistics.
- Scores are heuristics for insight and fun, not engine-grade evaluations.
