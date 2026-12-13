import { useLayoutEffect, useRef } from "react";
import {
  countdownRemainingMs,
  type AutoMarkReadCountdown,
} from "@/hooks/use-auto-mark-read";

// Same geometry as lucide's Circle, so the ring sits exactly where the
// unread icon was and turns into CircleCheck without a jump.
const RADIUS = 10;
const CIRCUMFERENCE = 2 * Math.PI * RADIUS;

/**
 * Unread icon that fills clockwise as the auto mark-read countdown runs.
 *
 * The countdown only reports status changes, so the browser interpolates
 * from the current progress to full over the remaining time instead of
 * React re-rendering every frame. A paused countdown holds its progress.
 */
export function ReadCountdownIcon({
  countdown,
}: {
  countdown: AutoMarkReadCountdown;
}) {
  const arcRef = useRef<SVGCircleElement>(null);

  useLayoutEffect(() => {
    const arc = arcRef.current;
    if (!arc) return;
    const remaining = countdownRemainingMs(countdown, Date.now());
    const offset = (CIRCUMFERENCE * remaining) / countdown.totalMs;
    if (countdown.status === "paused" || remaining === 0) {
      arc.style.strokeDashoffset = String(offset);
      return;
    }
    const animation = arc.animate(
      [{ strokeDashoffset: offset }, { strokeDashoffset: 0 }],
      { duration: remaining, easing: "linear", fill: "forwards" },
    );
    return () => animation.cancel();
  }, [countdown]);

  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={2}
      strokeLinecap="round"
      aria-hidden="true"
      className="h-4 w-4"
    >
      <circle cx={12} cy={12} r={RADIUS} className="text-muted-foreground/35" />
      <circle
        ref={arcRef}
        cx={12}
        cy={12}
        r={RADIUS}
        className="text-primary"
        strokeDasharray={CIRCUMFERENCE}
        strokeDashoffset={CIRCUMFERENCE}
        transform="rotate(-90 12 12)"
      />
    </svg>
  );
}
