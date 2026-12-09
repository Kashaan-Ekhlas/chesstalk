import type { Metadata } from "next";
import localFont from "next/font/local";
import Link from "next/link";
import "./globals.css";

// Fonts are bundled from the Google Fonts repository (SIL Open Font License)
// so builds work offline and in CI without fetching from fonts.googleapis.com.
const cinzel = localFont({
  src: "../fonts/cinzel.ttf",
  variable: "--font-cinzel",
  display: "swap",
  weight: "400 900",
});

const inter = localFont({
  src: "../fonts/inter.ttf",
  variable: "--font-inter",
  display: "swap",
  weight: "100 900",
});

const jetbrains = localFont({
  src: "../fonts/jetbrains-mono.ttf",
  variable: "--font-jetbrains",
  display: "swap",
  weight: "100 800",
});

export const metadata: Metadata = {
  title: "Chess Profile Analyzer",
  description:
    "Turn any public Chess.com player into a collectible card with a radar, strengths, weaknesses and a coach.",
};

export default function RootLayout({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  return (
    <html lang="en">
      <body
        className={`${cinzel.variable} ${inter.variable} ${jetbrains.variable} font-sans antialiased`}
      >
        <div className="board" aria-hidden="true" />
        <a href="#main" className="skip-link">
          Skip to content
        </a>
        <header className="border-b border-brass/70 bg-liquorice/95 backdrop-blur">
          <nav
            aria-label="Main"
            className="mx-auto flex max-w-content items-center justify-between gap-4 px-4 py-3 sm:px-6"
          >
            <Link
              href="/"
              className="font-display text-lg tracking-[0.12em] text-egghead"
            >
              <span aria-hidden="true" className="mr-2">
                ♞
              </span>
              CHESSTALK
            </Link>

            <div className="hidden items-center gap-4 text-sm sm:flex">
              <form action="/player" method="get" className="flex items-center">
                <label htmlFor="nav-username" className="sr-only">
                  Chess.com username
                </label>
                <input
                  id="nav-username"
                  name="username"
                  required
                  minLength={2}
                  maxLength={25}
                  pattern="[A-Za-z0-9_-]{2,25}"
                  placeholder="Chess.com username"
                  autoComplete="off"
                  spellCheck={false}
                  className="h-11 w-52 rounded-l-panel border-2 border-r-0 border-brass bg-egghead px-3 text-liquorice placeholder:text-brass/70 focus:border-liquorice"
                />
                <button
                  type="submit"
                  className="h-11 rounded-r-panel border-2 border-liquorice bg-glaze px-3 font-semibold text-liquorice"
                >
                  Analyse
                </button>
              </form>
              <Link
                href="/compare"
                className="min-h-11 px-2 py-2 hover:text-glaze-bright"
              >
                Compare
              </Link>
              <Link
                href="/about"
                className="min-h-11 px-2 py-2 hover:text-glaze-bright"
              >
                About
              </Link>
            </div>

            <details className="relative sm:hidden">
              <summary className="flex min-h-11 min-w-11 cursor-pointer list-none items-center justify-center rounded border-2 border-brass px-3 text-egghead [&::-webkit-details-marker]:hidden">
                <span aria-hidden="true" className="mr-1">
                  ☰
                </span>
                Menu
              </summary>
              <div className="absolute right-0 z-40 mt-2 w-72 rounded-panel border-2 border-brass bg-liquorice p-3 shadow-panel">
                <form
                  action="/player"
                  method="get"
                  className="flex flex-col gap-2"
                >
                  <label htmlFor="mobile-username" className="sr-only">
                    Chess.com username
                  </label>
                  <input
                    id="mobile-username"
                    name="username"
                    required
                    minLength={2}
                    maxLength={25}
                    pattern="[A-Za-z0-9_-]{2,25}"
                    placeholder="Chess.com username"
                    autoComplete="off"
                    spellCheck={false}
                    className="h-12 rounded-panel border-2 border-brass bg-egghead px-3 text-liquorice"
                  />
                  <button
                    type="submit"
                    className="h-12 rounded-panel border-2 border-liquorice bg-glaze font-semibold text-liquorice"
                  >
                    Analyse
                  </button>
                </form>
                <div className="mt-3 flex flex-col">
                  <Link
                    href="/compare"
                    className="min-h-11 border-t border-brass/40 py-2 text-egghead"
                  >
                    Compare
                  </Link>
                  <Link
                    href="/about"
                    className="min-h-11 border-t border-brass/40 py-2 text-egghead"
                  >
                    About
                  </Link>
                </div>
              </div>
            </details>
          </nav>
        </header>
        <main id="main">{children}</main>
        <footer className="mt-16 border-t border-brass/60 bg-liquorice/95 px-4 py-8 text-sm text-egghead-dim">
          <div className="mx-auto flex max-w-content flex-col gap-2">
            <p>
              Data from the{" "}
              <a
                className="underline decoration-glaze underline-offset-4 hover:text-egghead"
                href="https://www.chess.com/news/view/published-data-api"
              >
                Chess.com Published-Data API
              </a>
              . Not affiliated with Chess.com.
            </p>
            <p>
              Scores are heuristics for insight and fun, not an official rating
              or a judgement about a person.{" "}
              <Link
                href="/about"
                className="underline decoration-glaze underline-offset-4 hover:text-egghead"
              >
                How the card works
              </Link>
              .
            </p>
          </div>
        </footer>
      </body>
    </html>
  );
}
