import { Suspense } from "react";
import { PlayerView } from "./PlayerView";

export const metadata = {
  title: "Player card · Chesstalk",
};

export default function PlayerPage() {
  return (
    <Suspense
      fallback={
        <div className="mx-auto max-w-content px-4 py-12 sm:px-6" aria-busy="true">
          <div className="h-10 w-64 animate-pulse rounded bg-egghead/20" />
          <div className="mt-6 grid gap-6 lg:grid-cols-[minmax(0,360px)_1fr]">
            <div className="h-[28rem] max-w-[360px] animate-pulse rounded-panel bg-egghead/15" />
            <div className="h-80 animate-pulse rounded-panel bg-midori-deep" />
          </div>
        </div>
      }
    >
      <PlayerView />
    </Suspense>
  );
}
