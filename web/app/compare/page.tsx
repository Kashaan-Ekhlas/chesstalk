import { Suspense } from "react";
import { CompareView } from "./CompareView";

export const metadata = {
  title: "Compare players · Chesstalk",
};

export default function ComparePage() {
  return (
    <Suspense
      fallback={
        <div className="mx-auto max-w-content px-4 py-12 sm:px-6" aria-busy="true">
          <div className="h-10 w-72 animate-pulse rounded bg-egghead/20" />
          <div className="mt-6 h-24 animate-pulse rounded-panel bg-egghead/15" />
        </div>
      }
    >
      <CompareView />
    </Suspense>
  );
}
