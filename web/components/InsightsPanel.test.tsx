import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { InsightsPanel } from "./InsightsPanel";
import { analysisFixture } from "@/lib/test-fixtures";

describe("InsightsPanel", () => {
  it("explains why an older card has no scouting report", () => {
    render(<InsightsPanel analysis={analysisFixture({ insights: null })} />);

    expect(screen.getByText(/no scouting report yet/i)).toBeInTheDocument();
    expect(screen.getByText(/older or interrupted analysis/i)).toBeInTheDocument();
    expect(screen.getByText(/refresh the card/i)).toBeInTheDocument();
  });

  it("does not show the model or prompt version", () => {
    render(<InsightsPanel analysis={analysisFixture()} />);

    expect(screen.queryByText(/gemini/i)).not.toBeInTheDocument();
    expect(screen.queryByText(/insights-v/i)).not.toBeInTheDocument();
  });
});
