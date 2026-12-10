"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { useEffect, useRef } from "react";

/**
 * The small-screen navigation. A <details> element gives us a no-JS baseline,
 * then this wrapper adds Escape/outside-click dismissal and closes the menu
 * after navigation so it never covers the next page.
 */
export function MobileMenu() {
  const detailsRef = useRef<HTMLDetailsElement>(null);
  const pathname = usePathname();

  const close = () => {
    if (detailsRef.current) detailsRef.current.open = false;
  };

  useEffect(() => {
    close();
  }, [pathname]);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      const node = detailsRef.current;
      if (!node?.open) return;
      event.preventDefault();
      node.open = false;
      node.querySelector("summary")?.focus();
    };
    const onPointerDown = (event: PointerEvent) => {
      const node = detailsRef.current;
      if (!node?.open) return;
      if (event.target instanceof Node && node.contains(event.target)) return;
      node.open = false;
    };
    document.addEventListener("keydown", onKeyDown);
    document.addEventListener("pointerdown", onPointerDown);
    return () => {
      document.removeEventListener("keydown", onKeyDown);
      document.removeEventListener("pointerdown", onPointerDown);
    };
  }, []);

  return (
    <details ref={detailsRef} className="relative sm:hidden">
      <summary className="flex min-h-11 min-w-11 cursor-pointer list-none items-center justify-center rounded border-2 border-brass px-3 text-egghead [&::-webkit-details-marker]:hidden">
        <span aria-hidden="true" className="mr-1">
          ☰
        </span>
        Menu
      </summary>
      <div className="absolute right-0 z-40 mt-2 w-72 rounded-panel border-2 border-brass bg-liquorice p-3 shadow-panel">
        <form action="/player" method="get" className="flex flex-col gap-2">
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
            className="h-12 rounded-panel border-2 border-brass bg-egghead px-3 text-liquorice focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-glaze-bright"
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
            onClick={close}
            className="min-h-11 border-t border-brass/40 py-2 text-egghead"
          >
            Compare
          </Link>
          <Link
            href="/about"
            onClick={close}
            className="min-h-11 border-t border-brass/40 py-2 text-egghead"
          >
            About
          </Link>
        </div>
      </div>
    </details>
  );
}
