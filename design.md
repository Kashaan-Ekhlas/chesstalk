# design.md: Chess Profile Analyzer Design System

**Vibe:** a candlelit chess club. A dark wooden chessboard fills the page; information sits on warm parchment panels and felt-green surfaces; player cards feel like collectible trading cards carved from wood, brass and ivory. Chess-themed, but always readable.

**Rule zero: readability beats atmosphere.** The board is scenery behind opaque panels. Text never sits directly on the board pattern.

**Brand rule:** nothing here may imitate Chess.com's board colours, piece designs, logos or sounds. Our board uses our own palette; piece icons are original or permissively licensed (record the license in `context.md`).

---

## 1. Color

Source palette (from the supplied reference). These five are the source of truth:

| Token | Name | Hex | Primary roles |
|---|---|---|---|
| `--liquorice` | Scandinavian Liquorice | `#1a0f0a` | Page base, body text on light surfaces, borders, shadows |
| `--brass` | Antique Brass | `#6b4423` | Frames, dividers, secondary buttons, dark board squares (dimmed) |
| `--glaze` | Brown Sugar Glaze | `#c77b4a` | Primary accent, primary buttons, radar fill, active states |
| `--egghead` | Egghead | `#e8c9a0` | Parchment panels, light board squares, text on dark surfaces |
| `--midori` | Midori | `#2d5a3d` | Felt-green surfaces, success, the top card tier, secondary data series |

You may derive a few tints and shades (hover, pressed, subtle borders) with a small script; name them (`--liquorice-soft`, `--egghead-dim`, `--midori-deep`, `--glaze-bright`) and verify contrast. Do not introduce new hues. Add a distinct warm red for errors only if required, and always pair it with an icon and text.

**Approved text pairings (verify every pair with a contrast checker; target WCAG AA, 4.5:1 for body text, 3:1 for large text and UI components):**
- Liquorice on Egghead (parchment panels, the primary reading surface)
- Egghead on Liquorice (dark panels, nav, footer)
- Egghead on Midori (felt panels, emerald card)
- Egghead on Brass (frames, badges)
- Liquorice on Glaze (primary buttons)

Avoid Glaze text on Egghead, Brass text on Liquorice, and Midori text on Liquorice for body copy unless the contrast check passes. Never use pure `#000` or `#fff`. Single theme only; there is no light/dark toggle.

---

## 2. The Wooden Chessboard Background

A fixed, full-viewport chessboard rendered with CSS only (no large image assets), dimmed so it reads as scenery.

```css
.board {
  position: fixed; inset: 0; z-index: -1;
  background-color: var(--glaze);
  background-image:
    conic-gradient(var(--egghead) 25%, var(--glaze) 0 50%, var(--egghead) 0 75%, var(--glaze) 0);
  background-size: 192px 192px;           /* 2x2 squares, 96px each; scale with clamp() on small screens */
}
.board::before {                           /* dim the board so panels and text dominate */
  content: ""; position: absolute; inset: 0;
  background: color-mix(in srgb, var(--liquorice) 68%, transparent);
}
.board::after {                            /* vignette + subtle wood grain */
  content: ""; position: absolute; inset: 0;
  background:
    radial-gradient(ellipse at center, transparent 35%, color-mix(in srgb, var(--liquorice) 85%, transparent) 100%),
    url("data:image/svg+xml;utf8,<svg xmlns='http://www.w3.org/2000/svg' width='300' height='300'><filter id='g'><feTurbulence type='fractalNoise' baseFrequency='0.012 0.4' numOctaves='2' seed='4'/><feColorMatrix values='0 0 0 0 0.1  0 0 0 0 0.06  0 0 0 0 0.04  0 0 0 0.35 0'/></filter><rect width='100%' height='100%' filter='url(%23g)'/></svg>");
  mix-blend-mode: multiply;
}
@media (prefers-reduced-motion: no-preference) {
  .board { animation: drift 90s linear infinite; }   /* very slow background drift, optional */
}
@keyframes drift { to { background-position: 192px 192px; } }
```

Notes: use a fixed pseudo-layer (not `background-attachment: fixed`, which stutters on mobile). Keep the pattern's alignment square. Optional decorative accents at the page edges: a brass frame strip, corner studs, a faint ghosted piece silhouette (knight, bishop) at low opacity, away from text. The home hero may add one large knight silhouette.

---

## 3. Typography

| Role | Font (via `next/font/google`) | Use |
|---|---|---|
| Display | **Cinzel** | Headings, card name plate, OVR numeral, section titles. Classical engraved-capitals feel |
| Body and UI | **Inter** | Paragraphs, forms, buttons, chat. Highly readable |
| Notation and numbers | **JetBrains Mono** | Stats, ratings, dates, move lists, "1. e4" flourishes |

Scale (large and calm): base body 17 to 18px, line-height 1.6; small text never below 14px; H1 40 to 48px, H2 30px, H3 22px (Cinzel, with slight letter-spacing); card numerals 28 to 40px; OVR numeral 56 to 64px. Max line length about 70 characters. Use sentence case for body, Cinzel capitals for titles.

---

## 4. Surfaces and Layout

- **Parchment panel (default content surface):** `--egghead` background, `--liquorice` text, 2px `--brass` border, 12px radius, soft inner shadow, generous padding (24px). Optional brass "corner studs" via small pseudo-elements.
- **Felt panel:** `--midori` background, `--egghead` text, for the radar chart, stats and the chat area.
- **Dark panel:** `--liquorice` background with `--egghead` text for nav, footer and modals.
- **Spacing:** 8px grid, comfortable gaps, content max-width about 1200px, readable text blocks about 720px.
- **Nav:** dark panel top bar, Cinzel wordmark with a small knight glyph, search input always reachable. On mobile it collapses to a chunky menu button.
- **Footer (required):** "Data from the Chess.com Published-Data API", a link to the player's Chess.com profile where relevant, "Not affiliated with Chess.com", and a note that scores are heuristics for insight and fun.
- Responsive from 360px; one column on mobile; touch targets at least 44x44px.

---

## 5. The Player Card (the hero component)

Trading-card proportions **5:7** (base 320 x 448, scale fluidly with container queries; must fit at 320px wide).

```
+----------------------------------+
| 87  [piece]              [flag]  |   OVR (Cinzel, large) | archetype piece icon | country flag
|     KNIGHT                       |   archetype name in small Cinzel caps
|                                  |
|        .------------.            |
|        |  avatar    |            |   framed pfp (arched or round, brass frame)
|        '------------'            |
|   ~~~~ PLAYER NAME ~~~~          |   name plate banner; truncates with ellipsis, title badge (GM, IM...)
|   The Tactician                  |   archetype tagline
|                                  |
|   ATK 84   DEF 71   MNT 66       |   three stat columns, JetBrains Mono numerals + thin bars
|  ------------------------------  |
|   + Strength: Endgame conversion |   one line each, icon + label
|   - Weakness: Time pressure      |
|                                  |
|  As of 5 Dec 2026  | Blitz | n=1,204 |  footer: as-of date, time class, games analysed
+----------------------------------+
```

- **Tier frames** (from OVR; thresholds come from the API's `tier` field):
  - `walnut`: dark liquorice-to-brass wood gradient face, brass border, Egghead text
  - `brass`: Antique Brass face, Glaze trim, Egghead text
  - `ivory`: Egghead face, brass border, Liquorice text
  - `emerald`: Midori face, Egghead text, brass trim and a subtle sheen
- **Avatar:** player's Chess.com avatar when present; otherwise an archetype-piece silhouette. Always `alt` text. Never stretch; `object-fit: cover`.
- **Sheen effect:** a soft diagonal highlight that follows pointer or tilt on hover/focus; disabled under `prefers-reduced-motion`.
- **Provisional / low confidence:** show a small "Provisional" ribbon and a confidence note; never present low-sample cards as certain.
- **Text safety:** long names truncate, numerals never wrap, minimum font sizes are respected, and layout does not shift while data loads (skeleton card of the same size).
- **Stat bars:** a thin bar under each number in Glaze on a Liquorice track, with the number as text so meaning is never colour-only.
- **Export (P1):** the card is a self-contained component that can be rendered to PNG client-side.

---

## 6. Radar (Spider) Chart

- **Six axes, fixed order clockwise from the top:** Attack, Defence, Opening, Endgame, Time Management, Resilience. Scale 0 to 99 with rings at 20, 40, 60, 80.
- **Single player:** polygon fill Glaze at about 35% opacity with a solid Egghead stroke (2px) and round vertex markers; rings and spokes in thin Egghead at low opacity on a felt (Midori) panel.
- **Compare mode:** player A as above; player B as a dashed Egghead stroke with square markers and a lighter Midori fill. The two series differ by **shape and dash, not only colour**. A legend with names sits above the chart.
- **Unavailable axes** (for example no clock data) render as a hollow dashed spoke labelled "n/a"; never plot zero.
- **Labels:** at least 14px, never overlapping the polygon; on narrow screens shorten to Atk, Def, Open, End, Time, Res with a full-name legend.
- **Interaction:** hover or focus a vertex to see "Endgame 72 (n=210 games)". Keyboard focusable.
- **Accessibility:** include a visually hidden data table with every axis, value and sample size, and an `aria-label` summarising the shape.
- Implementation: Recharts `RadarChart` or hand-rolled SVG; either way, themed exactly as above.

---

## 7. Archetypes and Piece Icons

| Archetype | Piece | Tagline | Icon notes |
|---|---|---|---|
| The Tactician | Knight | Forks, sacrifices, sharp play | Knight head profile |
| The Theorist | Bishop | Opening depth, long-range plans | Bishop with mitre slash |
| The Technician | Rook | Endgame precision | Rook tower |
| The Fortress | King | Hard to crack | King with cross |
| The Grinder | Pawn | Patient, resilient, steady clock | Pawn |
| The Sovereign | Queen | Strong and balanced | Queen with crown points |

- Icons are simple, bold, single-colour SVGs using `currentColor`, designed on a 24px grid with 2px strokes; sizes 20, 40, 96px. Must be original work or from a permissively licensed set; **do not copy Chess.com piece art**. Record source and license in `context.md`.
- Each piece also appears as a large, faint silhouette watermark on its card face.
- A `secondary_archetype` appears as a small second icon with text ("with Rook tendencies").

---

## 8. Components (shadcn re-themed)

Restyle every shadcn component to these tokens; do not ship defaults.

- **Buttons:** primary = Glaze fill, Liquorice text, 2px Liquorice border, chunky bottom shadow in Brass (`0 4px 0`), pressing lowers the shadow and moves the button down 3px like a physical key. Secondary = Egghead outline on dark / Brass outline on parchment. Destructive uses the error colour plus an icon. Min height 44px, text 17px.
- **Inputs and search:** large (56px for the main username search), Egghead fill, 2px Brass border, Liquorice text, persistent visible labels, clear error text with an icon, inline "player not found" message.
- **Tabs and nav:** Cinzel labels; the active tab gets a Glaze underline block.
- **Badges:** square-ish chips for title (GM, IM...), time class, confidence, "As of" date.
- **"As of" badge:** a prominent clock-face glyph plus "As of 5 Dec 2026" and a Refresh button (disabled with "available at HH:MM" during cooldown; shows "Already up to date" after a no-op refresh).
- **Dialogs and drawers:** dark panel with brass border; trap focus; Escape closes.
- **Toasts:** parchment, top-right, readable, auto-dismiss at 6s or more, dismissible.
- **Skeletons:** flat parchment blocks, same dimensions as the real content.

### Ask the Coach (chat drawer)
- Slides in from the right; header "Ask the Coach" with the player's mini card chip.
- Coach messages on parchment, user messages on Glaze; monospace for any numbers or notation.
- Streaming shows a blinking block cursor; stop button while streaming; clear "AI-generated, may be imperfect" note.
- Starter chips derived from the deterministic weakness label (for example "How do I improve my endgame conversion?").
- Error and rate-limit messages are friendly and say when to retry.

### Insights block
Parchment panel with the AI summary, playstyle, strengths, weaknesses, training tips; each item shows small "evidence" chips linking to the metric it cites. If the AI is unavailable, show the deterministic text with a small "Generated from stats" label.

---

## 9. Screens

1. **Home:** wooden board hero with a large knight silhouette, one big username search, a row of featured player mini-cards, a short "how it works" strip (Fetch, Analyse, Collect your card).
2. **Analysing:** centred felt panel, an animated knight hopping in an L-shape across a mini board (static under reduced motion), a chess-clock style readout "Month 4 of 12", a short rotating tip line, cancellable navigation.
3. **Player page:** card left (sticky on desktop), right column with the radar, strengths and weaknesses, insights, "As of" bar, and the Coach drawer trigger. Mobile stacks card, then radar, then insights.
4. **Compare:** two cards, overlay radar between or below, and a delta table with up/down arrows plus text ("+12 Attack"), not colour alone.
5. **States:** not found ("No such player on this board."), closed account (neutral notice, no speculation), rate-limited ("Zugzwang. Try again in 3 minutes."), upstream unavailable, generic error. Each has an icon, a plain sentence, and a clear next action.
6. **About and attribution:** how scores work in plain language, the heuristic disclaimer, data attribution, a removal-request note.

---

## 10. Motion

- Snappy: 120 to 200ms ease-out for hovers and presses; the knight-hop loader and card sheen are the only decorative animations.
- Optional very slow board drift on the home page only.
- **Everything decorative stops under `prefers-reduced-motion`.** No parallax, no autoplaying distractions, no sound.

---

## 11. Accessibility Checklist

- AA contrast verified for every text and UI pairing used.
- Visible focus on every interactive element using a double ring that works on both dark and parchment surfaces: `outline: 3px solid var(--liquorice); outline-offset: 2px; box-shadow: 0 0 0 5px var(--egghead);`.
- Full keyboard operation, logical tab order, skip-to-content link, focus returned after drawers and dialogs close.
- Semantic landmarks and headings, labelled inputs, ARIA only where needed.
- Charts have a text alternative; the card has an accessible summary (name, archetype, OVR, ATK, DEF, MNT, strength, weakness, as-of date).
- Never rely on colour alone (arrows, labels, dashes, icons accompany colour).
- Works at 200% zoom and from 360px width.

---

## 12. Tokens (starting point)

```ts
// tailwind.config.ts (extend)
colors: {
  liquorice: "#1a0f0a",
  brass: "#6b4423",
  glaze: "#c77b4a",
  egghead: "#e8c9a0",
  midori: "#2d5a3d",
},
fontFamily: {
  display: ["var(--font-cinzel)", "serif"],
  sans: ["var(--font-inter)", "system-ui", "sans-serif"],
  mono: ["var(--font-jetbrains)", "ui-monospace", "monospace"],
},
borderRadius: { panel: "12px", card: "16px" },
boxShadow: {
  key: "0 4px 0 #6b4423",
  panel: "0 10px 30px rgba(26,15,10,.45)",
},
```

Keep the CSS variables (`--liquorice`, `--brass`, `--glaze`, `--egghead`, `--midori`) as the single source and reference them from Tailwind.

---

## 13. Do and Don't

**Do:** use opaque parchment or felt panels for all text; keep large, calm type; let the board be dim scenery; show sample size and confidence; pair colour with text, icons or shape; keep copy chess-flavoured but clear (light puns only).

**Don't:** put text on the raw board; use pure black or white; use gradient text; use more than the three specified fonts; copy Chess.com visuals; imply Chess.com endorsement; show a card as certain when the sample is small; speculate about a player's honesty or character.
