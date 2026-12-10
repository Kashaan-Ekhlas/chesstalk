import type { ReactNode } from "react";
import type { PieceName } from "@/lib/archetypes";

interface PieceIconProps {
  piece: PieceName;
  size?: number;
  className?: string;
  /** Omit for decorative icons; provide a name when the icon is meaningful. */
  title?: string;
}

const PATHS: Record<PieceName, ReactNode> = {
  knight: (
    <>
      <path d="M6 20.4h12V19h-1.6v-5.1c0-2.4-1.1-4.5-3-5.8l1.2-2.1-2-1.2-1.6 1.8-2.9.7-1.2 3.2 1.7 2.1-1.9 2.7c-.5.7-.8 1.6-.8 2.5v3.2H6v1.4Z" />
      <path d="M8.1 11.2 10 9.5l1.4 1.7" fill="none" strokeWidth="1.2" />
    </>
  ),
  bishop: (
    <>
      <circle cx="12" cy="3.4" r="1.2" />
      <path d="M12 5.6c-2.6 1-4.4 3.4-4.4 6 0 2.1 1.3 3.8 3.1 4.3l-.9 1.8h4.4l-.9-1.8c1.8-.5 3.1-2.2 3.1-4.3 0-2.6-1.8-5-4.4-6Z" />
      <path d="m13.6 7.4-3 4.2" fill="none" strokeWidth="1.2" />
      <path d="M7.6 17.7h8.8l1 2.7H6.6l1-2.7Z" />
    </>
  ),
  rook: (
    <>
      <path d="M6 4.2h3v2h2v-2h2v2h2v-2h3v5l-2 .8v7.4l2 .8v2.6H6v-2.6l2-.8V9L6 8.2v-4Z" />
      <path d="M9.5 11.5h5M9.5 14.5h5" fill="none" strokeWidth="1.2" />
    </>
  ),
  king: (
    <>
      <path d="M11.2 2h1.6v2.2H15v1.6h-2.2V9h-1.6V5.8H9V4.2h2.2V2Z" />
      <path d="M7.2 10.2h9.6l-.8 6.6H8L7.2 10.2Z" />
      <path d="M6.4 17.6h11.2l1 2.8H5.4l1-2.8Z" />
    </>
  ),
  pawn: (
    <>
      <circle cx="12" cy="5.4" r="2.7" />
      <path d="M9.5 8.9h5c0 2.3.6 4.4 1.7 6.5H7.8c1.1-2.1 1.7-4.2 1.7-6.5Z" />
      <path d="M7.4 16.3h9.2l1 3.7H6.4l1-3.7Z" />
    </>
  ),
  queen: (
    <>
      <path d="M5 8.2l2.6 2.5L10 5.2l2 5.1 2-5.1 2.4 5.5L19 8.2l-1.5 9.4h-11L5 8.2Z" />
      <path d="M6.3 18.4h11.4l1 2.4H5.3l1-2.4Z" />
    </>
  ),
};

/**
 * Original single-colour piece silhouettes drawn for this project on a 24px
 * grid. They are not derived from Chess.com's piece set.
 */
export function PieceIcon({
  piece,
  size = 24,
  className,
  title,
}: PieceIconProps) {
  return (
    <svg
      viewBox="0 0 24 24"
      width={size}
      height={size}
      fill="currentColor"
      stroke="currentColor"
      strokeLinejoin="round"
      strokeLinecap="round"
      className={className}
      role={title ? "img" : undefined}
      aria-hidden={title ? undefined : true}
      focusable="false"
    >
      {title ? <title>{title}</title> : null}
      {PATHS[piece]}
    </svg>
  );
}
