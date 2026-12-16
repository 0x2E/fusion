// The app accepts both Cmd and Ctrl shortcuts on every platform; labels name
// the modifier the current platform's keyboards have.
export function isApplePlatform(
  platform = typeof navigator === "undefined" ? "" : navigator.platform,
): boolean {
  return /Mac|iPhone|iPad|iPod/i.test(platform);
}
