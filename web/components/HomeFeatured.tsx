"use client";

import { useEffect, useState } from "react";
import { getAnalysis } from "@/lib/api";
import type { PlayerAnalysis } from "@/lib/types";
import { MiniCard } from "./PlayerCard";

const FEATURED = ["erik", "hikaru", "magnuscarlsen"];

export function HomeFeatured() {
  const [players, setPlayers] = useState<PlayerAnalysis[] | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    void Promise.allSettled(
      FEATURED.map((username) => getAnalysis(username, "", controller.signal)),
    ).then((results) => {
      if (controller.signal.aborted) return;
      const available: PlayerAnalysis[] = [];
      for (const result of results) {
        if (result.status === "fulfilled" && result.value) {
          available.push(result.value);
        }
      }
      available.sort((a, b) => b.card.ovr - a.card.ovr);
      setPlayers(available);
    });
    return () => controller.abort();
  }, []);

  if (players === null) {
    return (
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3" aria-busy="true">
        {[0, 1, 2].map((index) => (
          <div
            key={index}
            className="h-36 animate-pulse rounded-card bg-liquorice-soft motion-reduce:animate-none"
          />
        ))}
      </div>
    );
  }

  if (players.length === 0) {
    return (
      <p className="rounded-panel border-2 border-brass bg-liquorice-soft p-5 text-egghead-dim">
        No cards on the board yet. Be the first: enter a username above and we
        will build one.
      </p>
    );
  }

  return (
    <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
      {players.map((analysis) => (
        <MiniCard
          key={analysis.player.username}
          analysis={analysis}
          href={`/player?username=${encodeURIComponent(analysis.player.username)}`}
        />
      ))}
    </div>
  );
}
