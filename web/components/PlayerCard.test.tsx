import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { PlayerCard } from "./PlayerCard";
import { analysisFixture } from "@/lib/test-fixtures";

describe("PlayerCard", () => {
  it("shows the API numbers and identity", () => {
    render(<PlayerCard analysis={analysisFixture()} />);

    expect(screen.getByText("erik")).toBeInTheDocument();
    expect(screen.getByText("51")).toBeInTheDocument();
    expect(screen.getByText("33")).toBeInTheDocument();
    expect(screen.getByText("63")).toBeInTheDocument();
    expect(screen.getByText("73")).toBeInTheDocument();
    expect(screen.getByText(/early resilience/i)).toBeInTheDocument();
    expect(screen.getByText(/passivity/i)).toBeInTheDocument();
    expect(screen.getByText("n=99")).toBeInTheDocument();
    expect(screen.getByText("As of 8 Dec 2026")).toBeInTheDocument();
  });

  it("marks a low-sample card as provisional", () => {
    render(
      <PlayerCard
        analysis={analysisFixture({
          confidence: { level: "low", games: 12 },
          card: {
            ...analysisFixture().card,
            provisional: true,
          },
        })}
      />,
    );

    expect(screen.getByText("Provisional")).toBeInTheDocument();
    expect(
      screen.getByRole("article", { name: /provisional card/i }),
    ).toBeInTheDocument();
  });

  it("does not claim a title when the player has none", () => {
    render(<PlayerCard analysis={analysisFixture()} />);
    expect(screen.queryByText("GM")).not.toBeInTheDocument();
  });
});
