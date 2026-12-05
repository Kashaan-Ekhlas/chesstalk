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
            <div className="flex items-center gap-4 text-sm">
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
              Scores are heuristics for insight and fun, not engine-grade
              evaluations.
            </p>
          </div>
        </footer>
      </body>
    </html>
  );
}
