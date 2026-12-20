import { vi } from "vitest";

/**
 * Installs an in-memory `localStorage` on the test runtime, which runs in
 * Node by default and has none. Modules that read or persist to it (the
 * preferences store and everything importing it) need the stub in place
 * before they are imported, so call this at the top of the test file and
 * load those modules with `await import(...)` afterwards.
 *
 * Returns the backing map so tests can seed and inspect stored values.
 */
export function stubLocalStorage(): Map<string, string> {
  const storage = new Map<string, string>();
  vi.stubGlobal("localStorage", {
    getItem: (key: string) => storage.get(key) ?? null,
    setItem: (key: string, value: string) => void storage.set(key, value),
    removeItem: (key: string) => void storage.delete(key),
    clear: () => storage.clear(),
    key: (index: number) => [...storage.keys()][index] ?? null,
    get length() {
      return storage.size;
    },
  });
  return storage;
}
