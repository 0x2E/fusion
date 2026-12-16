import { describe, expect, it } from "vitest";
import { isApplePlatform } from "./platform";

describe("isApplePlatform", () => {
  it.each(["MacIntel", "iPhone", "iPad", "iPod touch"])(
    "recognizes Apple platform %s",
    (platform) => {
      expect(isApplePlatform(platform)).toBe(true);
    },
  );

  it.each(["Win32", "Linux x86_64", "Linux armv81", ""])(
    "does not treat %s as Apple",
    (platform) => {
      expect(isApplePlatform(platform)).toBe(false);
    },
  );
});
