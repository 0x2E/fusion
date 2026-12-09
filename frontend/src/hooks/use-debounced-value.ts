import { useEffect, useState } from "react";

// Keeps the previous value until `delay` has passed without a change. The
// first value is returned immediately so mounted editors do not wait.
export function useDebouncedValue<T>(value: T, delay: number): T {
  const [debounced, setDebounced] = useState(value);

  useEffect(() => {
    if (Object.is(value, debounced)) return;

    const timer = window.setTimeout(() => setDebounced(value), delay);
    return () => window.clearTimeout(timer);
  }, [value, debounced, delay]);

  return debounced;
}
