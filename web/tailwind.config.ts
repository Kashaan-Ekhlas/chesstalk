import type { Config } from "tailwindcss";

const config: Config = {
  content: [
    "./app/**/*.{ts,tsx}",
    "./components/**/*.{ts,tsx}",
    "./lib/**/*.{ts,tsx}",
  ],
  theme: {
    extend: {
      colors: {
        liquorice: "#1a0f0a",
        brass: "#6b4423",
        glaze: "#c77b4a",
        egghead: "#e8c9a0",
        midori: "#2d5a3d",
        "liquorice-soft": "#2a1a12",
        "egghead-dim": "#d8b485",
        "midori-deep": "#1e3d29",
        "midori-light": "#4f8060",
        "glaze-bright": "#d98f5f",
        danger: "#a33a2a",
      },
      fontFamily: {
        display: ["var(--font-cinzel)", "serif"],
        sans: ["var(--font-inter)", "system-ui", "sans-serif"],
        mono: ["var(--font-jetbrains)", "ui-monospace", "monospace"],
      },
      borderRadius: {
        panel: "12px",
        card: "16px",
      },
      boxShadow: {
        key: "0 4px 0 #6b4423",
        panel: "0 10px 30px rgba(26,15,10,.45)",
        inset: "inset 0 1px 2px rgba(26,15,10,.25)",
      },
      maxWidth: {
        content: "1200px",
        prose: "720px",
      },
      keyframes: {
        "knight-hop": {
          "0%, 100%": { transform: "translate(0, 0)" },
          "25%": { transform: "translate(36px, -36px)" },
          "50%": { transform: "translate(72px, 0)" },
          "75%": { transform: "translate(108px, -36px)" },
        },
        "cursor-blink": {
          "0%, 49%": { opacity: "1" },
          "50%, 100%": { opacity: "0" },
        },
      },
      animation: {
        "knight-hop": "knight-hop 1.8s ease-in-out infinite",
        "cursor-blink": "cursor-blink 1s step-end infinite",
      },
    },
  },
  plugins: [],
};

export default config;
