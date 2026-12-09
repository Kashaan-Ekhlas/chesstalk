"use client";

import { StatePanel } from "@/components/StatePanel";

export default function GlobalError({
  reset,
}: {
  error: Error & { digest?: string };
  reset: () => void;
}) {
  return (
    <div className="mx-auto max-w-content px-4 py-16 sm:px-6">
      <StatePanel
        kind="generic"
        message="The page could not be rendered. Trying again usually finds the missing piece."
        action={
          <button
            type="button"
            onClick={reset}
            className="inline-flex min-h-11 items-center rounded-panel border-2 border-liquorice bg-glaze px-5 font-semibold text-liquorice shadow-key transition active:translate-y-[3px] active:shadow-none"
          >
            Try again
          </button>
        }
      />
    </div>
  );
}
