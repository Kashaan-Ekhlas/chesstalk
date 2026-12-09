import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { ApiError } from "@/lib/api";
import { analysisFixture } from "@/lib/test-fixtures";

const streamChatMock = vi.hoisted(() => vi.fn());

vi.mock("@/lib/api", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/api")>();
  return { ...actual, streamChat: streamChatMock };
});

import { CoachDrawer } from "./CoachDrawer";

describe("CoachDrawer", () => {
  beforeEach(() => {
    streamChatMock.mockReset();
  });

  it("streams an answer into the conversation", async () => {
    streamChatMock.mockImplementation(
      async (
        _username: string,
        options: {
          onDelta: (text: string) => void;
          onDone?: () => void;
        },
      ) => {
        options.onDelta("Work on ");
        options.onDelta("active pieces.");
        options.onDone?.();
      },
    );

    render(
      <CoachDrawer analysis={analysisFixture()} open onClose={() => {}} />,
    );

    fireEvent.click(
      screen.getByRole("button", {
        name: /how do i improve my passivity\?/i,
      }),
    );

    await waitFor(() => {
      expect(screen.getByText("Work on active pieces.")).toBeInTheDocument();
    });
    expect(streamChatMock).toHaveBeenCalledTimes(1);
    const [, options] = streamChatMock.mock.calls[0]!;
    expect(options.messages[0]).toEqual({
      role: "user",
      content: "How do I improve my passivity?",
    });
  });

  it("shows a friendly message when the coach is unavailable", async () => {
    streamChatMock.mockRejectedValue(
      new ApiError(503, {
        code: "coach_unavailable",
        message: "not configured",
      }),
    );

    render(
      <CoachDrawer analysis={analysisFixture()} open onClose={() => {}} />,
    );

    fireEvent.change(screen.getByLabelText(/ask the coach a question/i), {
      target: { value: "What now?" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));

    await waitFor(() => {
      expect(
        screen.getByText(/coach is off duty on this instance/i),
      ).toBeInTheDocument();
    });
  });

  it("closes on Escape and restores the previous focus target", async () => {
    const onClose = vi.fn();
    const trigger = document.createElement("button");
    trigger.textContent = "Open coach";
    document.body.appendChild(trigger);
    trigger.focus();

    const { unmount } = render(
      <CoachDrawer analysis={analysisFixture()} open onClose={onClose} />,
    );
    fireEvent.keyDown(document, { key: "Escape" });
    expect(onClose).toHaveBeenCalled();
    unmount();
    expect(document.activeElement).toBe(trigger);
    trigger.remove();
  });
});
