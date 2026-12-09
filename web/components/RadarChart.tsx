"use client";

import { AXES } from "@/lib/archetypes";
import type { RadarAxis, RadarAxisName } from "@/lib/types";

interface RadarChartProps {
  axes: RadarAxis[];
  compareAxes?: RadarAxis[];
  nameA?: string;
  nameB?: string;
  className?: string;
}

const CX = 220;
const CY = 170;
const RADIUS = 104;
const LABEL_RADIUS = 132;
const VIEW_WIDTH = 440;
const VIEW_HEIGHT = 360;
const MAX_VALUE = 99;

function pointFor(index: number, radius: number) {
  const angle = ((-90 + index * 60) * Math.PI) / 180;
  return {
    x: CX + Math.cos(angle) * radius,
    y: CY + Math.sin(angle) * radius,
  };
}

function ringPoints(ratio: number) {
  return AXES.map((_, index) => {
    const { x, y } = pointFor(index, RADIUS * ratio);
    return `${x.toFixed(2)},${y.toFixed(2)}`;
  }).join(" ");
}

function seriesPoints(
  values: Map<RadarAxisName, RadarAxis>,
): { points: string; vertices: { axis: RadarAxis; x: number; y: number }[] } {
  const vertices: { axis: RadarAxis; x: number; y: number }[] = [];
  for (const [index, meta] of AXES.entries()) {
    const axis = values.get(meta.key);
    if (!axis || !axis.available) continue;
    const clamped = Math.max(0, Math.min(MAX_VALUE, axis.value));
    const { x, y } = pointFor(index, (clamped / MAX_VALUE) * RADIUS);
    vertices.push({ axis, x, y });
  }
  return {
    points: vertices.map((v) => `${v.x.toFixed(2)},${v.y.toFixed(2)}`).join(" "),
    vertices,
  };
}

function axisMap(axes: RadarAxis[]): Map<RadarAxisName, RadarAxis> {
  const map = new Map<RadarAxisName, RadarAxis>();
  for (const axis of axes) map.set(axis.axis, axis);
  return map;
}

function Marker({
  x,
  y,
  variant,
}: {
  x: number;
  y: number;
  variant: "a" | "b";
}) {
  if (variant === "b") {
    return <rect x={x - 4} y={y - 4} width={8} height={8} fill="var(--egghead)" />;
  }
  return (
    <circle
      cx={x}
      cy={y}
      r={4}
      fill="var(--glaze)"
      stroke="var(--egghead)"
      strokeWidth={2}
    />
  );
}

export function RadarChart({
  axes,
  compareAxes,
  nameA,
  nameB,
  className = "",
}: RadarChartProps) {
  const mapA = axisMap(axes);
  const mapB = compareAxes ? axisMap(compareAxes) : null;
  const seriesA = seriesPoints(mapA);
  const seriesB = mapB ? seriesPoints(mapB) : null;

  const labelFor = (name: string | undefined, fallback: string) =>
    name?.trim() || fallback;

  return (
    <div className={className}>
      <div className="mb-3 flex flex-wrap items-center gap-x-5 gap-y-2 text-sm">
        <span className="flex items-center gap-2">
          <svg width="26" height="10" aria-hidden="true">
            <line
              x1="1"
              y1="5"
              x2="25"
              y2="5"
              stroke="var(--egghead)"
              strokeWidth="2"
            />
            <circle cx="13" cy="5" r="3.5" fill="var(--glaze)" stroke="var(--egghead)" strokeWidth="1.5" />
          </svg>
          {labelFor(nameA, "This player")}
        </span>
        {mapB ? (
          <span className="flex items-center gap-2">
            <svg width="26" height="10" aria-hidden="true">
              <line
                x1="1"
                y1="5"
                x2="25"
                y2="5"
                stroke="var(--egghead)"
                strokeWidth="2"
                strokeDasharray="5 4"
              />
              <rect x="10" y="2" width="6" height="6" fill="var(--egghead)" />
            </svg>
            {labelFor(nameB, "Opponent")}
          </span>
        ) : null}
      </div>

      <svg
        viewBox={`0 0 ${VIEW_WIDTH} ${VIEW_HEIGHT}`}
        className="block h-auto w-full"
        role="img"
        aria-label={
          mapB
            ? "Radar comparison of both players across six axes. A data table follows."
            : "Radar chart of six axes. A data table follows."
        }
      >
        {[0.2, 0.4, 0.6, 0.8, 1].map((ratio) => (
          <polygon
            key={ratio}
            points={ringPoints(ratio)}
            fill="none"
            stroke="var(--egghead)"
            strokeOpacity={ratio === 1 ? 0.4 : 0.18}
            strokeWidth={1}
          />
        ))}

        {AXES.map((meta, index) => {
          const outer = pointFor(index, RADIUS);
          const label = pointFor(index, LABEL_RADIUS);
          const missing = !mapA.get(meta.key)?.available;
          return (
            <g key={meta.key}>
              <line
                x1={CX}
                y1={CY}
                x2={outer.x}
                y2={outer.y}
                stroke="var(--egghead)"
                strokeOpacity={missing ? 0.5 : 0.2}
                strokeWidth={1}
                strokeDasharray={missing ? "3 4" : undefined}
              />
              <text
                x={label.x}
                y={label.y}
                textAnchor={
                  index === 0 || index === 3
                    ? "middle"
                    : index < 3
                      ? "start"
                      : "end"
                }
                dominantBaseline={index === 0 ? "auto" : "middle"}
                fontSize={16}
                fill="var(--egghead)"
                fillOpacity={0.92}
                fontFamily="var(--font-inter), sans-serif"
              >
                {meta.short}
              </text>
              {missing ? (
                <text
                  x={label.x}
                  y={label.y + 16}
                  textAnchor={
                    index === 0 || index === 3
                      ? "middle"
                      : index < 3
                        ? "start"
                        : "end"
                  }
                  fontSize={12}
                  fill="var(--egghead)"
                  fillOpacity={0.65}
                  fontFamily="var(--font-jetbrains), monospace"
                >
                  n/a
                </text>
              ) : null}
            </g>
          );
        })}

        {seriesB && seriesB.vertices.length >= 3 ? (
          <polygon
            points={seriesB.points}
            fill="var(--midori-light)"
            fillOpacity={0.28}
            stroke="var(--egghead)"
            strokeWidth={2}
            strokeDasharray="7 5"
          />
        ) : null}
        {seriesB && seriesB.vertices.length === 2 ? (
          <polyline
            points={seriesB.points}
            fill="none"
            stroke="var(--egghead)"
            strokeWidth={2}
            strokeDasharray="7 5"
          />
        ) : null}

        {seriesA.vertices.length >= 3 ? (
          <polygon
            points={seriesA.points}
            fill="var(--glaze)"
            fillOpacity={0.35}
            stroke="var(--egghead)"
            strokeWidth={2}
          />
        ) : null}
        {seriesA.vertices.length === 2 ? (
          <polyline
            points={seriesA.points}
            fill="none"
            stroke="var(--egghead)"
            strokeWidth={2}
          />
        ) : null}

        {seriesA.vertices.map(({ axis, x, y }) => (
          <g
            key={`a-${axis.axis}`}
            tabIndex={0}
            role="img"
            aria-label={`${AXES.find((m) => m.key === axis.axis)?.label ?? axis.axis} ${axis.value} out of 99, ${axis.n} games`}
          >
            <title>
              {AXES.find((m) => m.key === axis.axis)?.label ?? axis.axis}:{" "}
              {axis.value} (n={axis.n})
            </title>
            <Marker x={x} y={y} variant="a" />
          </g>
        ))}

        {seriesB?.vertices.map(({ axis, x, y }) => (
          <g
            key={`b-${axis.axis}`}
            tabIndex={0}
            role="img"
            aria-label={`${labelFor(nameB, "Opponent")} ${
              AXES.find((m) => m.key === axis.axis)?.label ?? axis.axis
            } ${axis.value} out of 99, ${axis.n} games`}
          >
            <title>
              {AXES.find((m) => m.key === axis.axis)?.label ?? axis.axis}:{" "}
              {axis.value} (n={axis.n})
            </title>
            <Marker x={x} y={y} variant="b" />
          </g>
        ))}
      </svg>

      <div className="mt-2 grid grid-cols-2 gap-x-4 gap-y-1 text-xs opacity-85 sm:grid-cols-3">
        {AXES.map((meta) => {
          const axis = mapA.get(meta.key);
          return (
            <span key={meta.key} className="flex justify-between gap-2">
              <span>{meta.label}</span>
              <span className="font-mono">
                {axis?.available ? axis.value : "n/a"}
              </span>
            </span>
          );
        })}
      </div>

      <table className="sr-only">
        <caption>Radar values and sample sizes</caption>
        <thead>
          <tr>
            <th scope="col">Axis</th>
            <th scope="col">{labelFor(nameA, "Player A")}</th>
            {mapB ? <th scope="col">{labelFor(nameB, "Player B")}</th> : null}
            <th scope="col">Games</th>
          </tr>
        </thead>
        <tbody>
          {AXES.map((meta) => {
            const axisA = mapA.get(meta.key);
            const axisB = mapB?.get(meta.key);
            return (
              <tr key={meta.key}>
                <th scope="row">{meta.label}</th>
                <td>{axisA?.available ? axisA.value : "not available"}</td>
                {mapB ? (
                  <td>{axisB?.available ? axisB.value : "not available"}</td>
                ) : null}
                <td>
                  {[axisA?.n, axisB?.n].filter((n) => n !== undefined).join(" / ")}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
