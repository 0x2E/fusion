import { describe, expect, it } from "vitest";
import {
  countdownRemainingMs,
  type AutoMarkReadCountdown,
} from "./use-auto-mark-read";

const snapshot = (
  status: AutoMarkReadCountdown["status"],
): AutoMarkReadCountdown => ({
  status,
  totalMs: 10_000,
  remainingMs: 6_000,
  measuredAt: 1_000,
});

describe("countdownRemainingMs", () => {
  it("counts down from the snapshot while running", () => {
    expect(countdownRemainingMs(snapshot("running"), 3_500)).toBe(3_500);
  });

  it("never goes below zero past the deadline", () => {
    // The fire can lag the deadline (pending-mutation retry), and the ring
    // must stay full rather than compute a negative progress.
    expect(countdownRemainingMs(snapshot("running"), 60_000)).toBe(0);
  });

  it("holds the snapshot while paused", () => {
    // Hidden time does not count toward the delay, so the display must not
    // advance while the document is hidden.
    expect(countdownRemainingMs(snapshot("paused"), 60_000)).toBe(6_000);
  });
});
