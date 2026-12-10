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

  it("keeps the drawing decorative and exposes values in the data table", () => {
    const analysis = analysisFixture();
    const { container } = render(<RadarChart axes={analysis.radar} nameA="erik" />);

    // Interactive markers inside a role="img" cannot be reached, so the SVG is
    // decorative and the values live in the table below it.
    expect(container.querySelector("svg[aria-hidden='true']")).not.toBeNull();
    const table = screen.getByRole("table", {
      name: /radar values and sample sizes/i,
    });
    expect(within(table).getByRole("rowheader", { name: "Attack" })).toBeInTheDocument();
    expect(within(table).getAllByRole("cell").length).toBeGreaterThan(0);
  });
});
