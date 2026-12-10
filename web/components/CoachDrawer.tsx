"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError, friendlyError, streamChat } from "@/lib/api";
import { archetypeFor } from "@/lib/archetypes";
import type { ChatMessage, PlayerAnalysis } from "@/lib/types";
import { PieceIcon } from "./PieceIcon";

interface CoachDrawerProps {
  analysis: PlayerAnalysis;
  open: boolean;
  onClose: () => void;
}

const MAX_TURNS = 12;
const MAX_CHARS = 2000;

function MessageText({ text }: { text: string }) {
  // Numbers and notation are easier to scan in the mono face; everything else
  // stays in the body face for comfortable reading.
  const parts = text.split(/(\d+(?:\.\d+)?%?)/g);
  return (
    <>
      {parts.map((part, index) =>
        /^\d/.test(part) ? (
          <span key={index} className="font-mono text-[0.92em]">
            {part}
          </span>
        ) : (
          <span key={index}>{part}</span>
        ),
      )}
    </>
  );
}

export function CoachDrawer({ analysis, open, onClose }: CoachDrawerProps) {
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [input, setInput] = useState("");
  const [streaming, setStreaming] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const drawerRef = useRef<HTMLDivElement>(null);
  const closeRef = useRef<HTMLButtonElement>(null);
  const inputRef = useRef<HTMLTextAreaElement>(null);
  const scrollRef = useRef<HTMLDivElement>(null);
  const abortRef = useRef<AbortController | null>(null);
  const stickRef = useRef(true);

  const stop = useCallback(() => {
    abortRef.current?.abort();
    abortRef.current = null;
    setStreaming(false);
  }, []);

  const close = useCallback(() => {
    stop();
    onClose();
  }, [onClose, stop]);

  useEffect(() => {
    if (!open) return;
    const previous = document.activeElement as HTMLElement | null;
    const previousOverflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    closeRef.current?.focus();

    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.preventDefault();
        close();
        return;
      }
      if (event.key !== "Tab" || !drawerRef.current) return;
      const focusable = drawerRef.current.querySelectorAll<HTMLElement>(
        'a[href], button:not([disabled]), textarea, input, select, [tabindex]:not([tabindex="-1"])',
      );
      if (focusable.length === 0) return;
      const first = focusable[0]!;
      const last = focusable[focusable.length - 1]!;
      if (event.shiftKey && document.activeElement === first) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && document.activeElement === last) {
        event.preventDefault();
        first.focus();
      }
    };

    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("keydown", onKeyDown);
      document.body.style.overflow = previousOverflow;
      previous?.focus();
    };
  }, [open, close]);

  useEffect(() => {
    return () => abortRef.current?.abort();
  }, []);

  useEffect(() => {
    const node = scrollRef.current;
    // Streaming can produce many deltas; only chase the bottom while the
    // reader is already there, otherwise they lose their place mid-answer.
    if (node && stickRef.current) node.scrollTop = node.scrollHeight;
  }, [messages, streaming]);

  const onScroll = () => {
    const node = scrollRef.current;
    if (!node) return;
    stickRef.current =
      node.scrollHeight - node.scrollTop - node.clientHeight < 80;
  };

  const send = async (text: string) => {
    const question = text.trim();
    if (!question || streaming) return;

    setError(null);
    setInput("");
    stickRef.current = true;
    const outgoing: ChatMessage[] = [
      ...messages,
      { role: "user" as const, content: question },
    ].slice(-MAX_TURNS);
    setMessages([...outgoing, { role: "assistant", content: "" }]);
    setStreaming(true);

    const controller = new AbortController();
    abortRef.current = controller;

    try {
      await streamChat(analysis.player.username, {
        messages: outgoing,
        timeClass: analysis.window.time_class,
        signal: controller.signal,
        onDelta: (delta) => {
          setMessages((current) => {
            const next = [...current];
            const last = next[next.length - 1];
            if (last && last.role === "assistant") {
              next[next.length - 1] = {
                ...last,
                content: last.content + delta,
              };
            }
            return next;
          });
        },
        onError: (message) => {
          setError(message);
        },
      });
    } catch (caught) {
      if (caught instanceof DOMException && caught.name === "AbortError") return;
      if (
        caught instanceof ApiError &&
        caught.code === "coach_unavailable"
      ) {
        setError(
          "The coach is off duty on this instance. The stats-based insights still work.",
        );
      } else if (
        caught instanceof ApiError &&
        (caught.code === "daily_cap_reached" || caught.code === "coach_busy")
      ) {
        setError(caught.message);
      } else {
        setError(friendlyError(caught));
      }
    } finally {
      abortRef.current = null;
      setStreaming(false);
      setMessages((current) => {
        // Drop an empty assistant bubble if the request failed immediately.
        const last = current[current.length - 1];
        if (last?.role === "assistant" && last.content === "") {
          return current.slice(0, -1);
        }
        return current;
      });
    }
  };

  if (!open) return null;

  const archetype = archetypeFor(analysis.card.archetype);
  const weakness = analysis.card.weakness.label.toLowerCase();
  const starters = [
    `How do I improve my ${weakness}?`,
    "What should I work on first?",
    "Give me a one-week training plan.",
  ];

  return (
    <div className="fixed inset-0 z-50">
      <button
        type="button"
        aria-label="Close the coach"
        className="absolute inset-0 h-full w-full cursor-default bg-liquorice/70"
        onClick={close}
        tabIndex={-1}
      />
      <div
        ref={drawerRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby="coach-title"
        className="coach-drawer absolute inset-y-0 right-0 flex w-full max-w-md flex-col border-l-2 border-brass bg-liquorice shadow-panel"
      >
        <header className="flex items-start justify-between gap-3 border-b border-brass/60 bg-liquorice-soft p-4">
          <div className="flex min-w-0 items-center gap-3">
            <div className="grid h-11 w-11 shrink-0 place-items-center rounded-full border border-brass bg-midori-deep text-egghead">
              <PieceIcon piece={archetype.piece} size={24} />
            </div>
            <div className="min-w-0">
              <h2
                id="coach-title"
                className="font-display text-lg tracking-wide text-egghead"
              >
                Ask the Coach
              </h2>
              <p className="truncate text-xs text-egghead-dim">
                {analysis.player.display_username} · OVR {analysis.card.ovr} ·{" "}
                {archetype.name}
              </p>
            </div>
          </div>
          <button
            ref={closeRef}
            type="button"
            onClick={close}
            className="min-h-11 min-w-11 rounded border border-brass px-2 text-lg text-egghead hover:border-glaze"
            aria-label="Close the coach"
          >
            ×
          </button>
        </header>

        <div
          ref={scrollRef}
          onScroll={onScroll}
          className="flex-1 space-y-3 overflow-y-auto p-4"
          aria-live="polite"
        >
          <p className="rounded border border-brass/50 bg-liquorice-soft p-3 text-xs text-egghead-dim">
            AI-generated, may be imperfect. The coach sees this card&apos;s
            numbers and must stay within them.
          </p>

          {messages.length === 0 ? (
            <div className="space-y-2 pt-2">
              <p className="text-sm text-egghead-dim">
                Pick a question or write your own:
              </p>
              {starters.map((starter) => (
                <button
                  key={starter}
                  type="button"
                  onClick={() => void send(starter)}
                  className="block w-full rounded-panel border border-brass bg-liquorice-soft px-3 py-2 text-left text-sm text-egghead hover:border-glaze"
                >
                  {starter}
                </button>
              ))}
            </div>
          ) : null}

          {messages.map((message, index) => {
            const isCoach = message.role === "assistant";
            const isLast = index === messages.length - 1;
            return (
              <div
                key={`${message.role}-${index}`}
                className={`max-w-[92%] rounded-panel border-2 px-3 py-2 text-[0.95rem] leading-relaxed ${
                  isCoach
                    ? "border-brass bg-egghead text-liquorice"
                    : "ml-auto border-liquorice bg-glaze text-liquorice"
                }`}
              >
                <span className="sr-only">
                  {isCoach ? "Coach: " : "You: "}
                </span>
                <MessageText text={message.content} />
                {isCoach && isLast && streaming ? (
                  <span
                    className="animate-cursor-blink ml-0.5 inline-block h-4 w-2 translate-y-0.5 bg-liquorice"
                    aria-hidden="true"
                  />
                ) : null}
              </div>
            );
          })}

          {error ? (
            <div
              role="alert"
              className="rounded-panel border-2 border-danger bg-liquorice-soft p-3 text-sm text-egghead"
            >
              <span aria-hidden="true" className="mr-2 text-glaze-bright">
                ⚠
              </span>
              {error}
            </div>
          ) : null}
        </div>

        <form
          className="border-t border-brass/60 bg-liquorice-soft p-3"
          onSubmit={(event) => {
            event.preventDefault();
            void send(input);
          }}
        >
          <label htmlFor="coach-input" className="sr-only">
            Ask the coach a question
          </label>
          <textarea
            ref={inputRef}
            id="coach-input"
            rows={2}
            maxLength={MAX_CHARS}
            value={input}
            onChange={(event) => setInput(event.target.value)}
            onKeyDown={(event) => {
              // Enter during IME composition confirms a candidate; it must not
              // send the message.
              if (event.nativeEvent.isComposing || event.keyCode === 229) return;
              if (event.key === "Enter" && !event.shiftKey) {
                event.preventDefault();
                void send(input);
              }
            }}
            placeholder="Ask about openings, endgames, time management…"
            className="w-full resize-none rounded-panel border-2 border-brass bg-egghead px-3 py-2 text-liquorice placeholder:text-brass/70 focus:border-liquorice"
          />
          <div className="mt-2 flex items-center justify-between gap-2">
            <span className="font-mono text-[0.68rem] text-egghead-dim">
              {input.length}/{MAX_CHARS}
            </span>
            <div className="flex gap-2">
              {streaming ? (
                <button
                  type="button"
                  onClick={stop}
                  className="min-h-11 rounded-panel border-2 border-egghead/70 px-4 text-sm text-egghead"
                >
                  Stop
                </button>
              ) : null}
              <button
                type="submit"
                disabled={streaming || input.trim().length === 0}
                className="min-h-11 rounded-panel border-2 border-liquorice bg-glaze px-4 text-sm font-semibold text-liquorice shadow-key transition active:translate-y-[3px] active:shadow-none disabled:cursor-not-allowed disabled:opacity-60 disabled:shadow-none"
              >
                Send
              </button>
            </div>
          </div>
        </form>
      </div>
    </div>
  );
}
