import { render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { analysisFixture } from "@/lib/test-fixtures";
import { MetricsTable } from "./MetricsTable";

describe("MetricsTable", () => {
  afterEach(() => {
    window.history.replaceState(null, "", "/");
  });

  it("opens itself when an evidence chip targets a metric", () => {
    window.history.replaceState(null, "", "#metric-aggression_index");
    render(<MetricsTable analysis={analysisFixture()} />);

    const row = screen.getByText("Aggression index").closest("tr");
    const details = row?.closest("details");
    expect(details).not.toBeNull();
    expect(details?.open).toBe(true);
    expect(row).toHaveTextContent("2.566");
  });

  it("stays collapsed without a metric hash", () => {
    render(<MetricsTable analysis={analysisFixture()} />);
    const details = screen
      .getByText("The numbers behind the card")
      .closest("details");
    expect(details?.open).toBe(false);
  });
});
