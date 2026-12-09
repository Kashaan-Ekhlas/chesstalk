import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { RadarChart } from "./RadarChart";
import { analysisFixture } from "@/lib/test-fixtures";

describe("RadarChart", () => {
  it("lists every axis and marks unavailable data as n/a", () => {
    const analysis = analysisFixture();
    render(<RadarChart axes={analysis.radar} nameA="erik" />);

    const table = screen.getByRole("table", {
      name: /radar values and sample sizes/i,
    });
    expect(within(table).getByText("Attack")).toBeInTheDocument();
    expect(within(table).getByText("33")).toBeInTheDocument();
    expect(within(table).getAllByText("not available")).toHaveLength(1);
    expect(screen.getAllByText("n/a").length).toBeGreaterThan(0);
  });

  it("renders a second series with names in the legend for compare mode", () => {
    const a = analysisFixture();
    const b = analysisFixture();
    render(
      <RadarChart
        axes={a.radar}
        compareAxes={b.radar}
        nameA="erik"
        nameB="opponent"
      />,
    );

    expect(screen.getAllByText("erik").length).toBeGreaterThan(0);
    expect(screen.getAllByText("opponent").length).toBeGreaterThan(0);
    const table = screen.getByRole("table", {
      name: /radar values and sample sizes/i,
    });
    expect(
      within(table).getByRole("columnheader", { name: "opponent" }),
    ).toBeInTheDocument();
  });

  it("exposes a focusable marker per available axis", () => {
    const analysis = analysisFixture();
    render(<RadarChart axes={analysis.radar} nameA="erik" />);
    const markers = screen
      .getAllByRole("img")
      .filter((node) => node.getAttribute("tabindex") === "0");
    expect(markers).toHaveLength(5);
    expect(
      markers.some((node) =>
        node.getAttribute("aria-label")?.includes("Attack 33 out of 99"),
      ),
    ).toBe(true);
  });
});
