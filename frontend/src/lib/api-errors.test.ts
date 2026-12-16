import { describe, expect, it } from "vitest";
import { APIError } from "@/lib/api";
import { isFeedLinkConflict, isGroupNameConflict } from "./api-errors";

describe("api conflict detection", () => {
  it("recognizes duplicate group name errors", () => {
    expect(
      isGroupNameConflict(new APIError(400, "group name already exists")),
    ).toBe(true);
    expect(isGroupNameConflict(new APIError(400, "invalid request"))).toBe(
      false,
    );
    expect(
      isGroupNameConflict(new APIError(500, "group name already exists")),
    ).toBe(false);
    expect(isGroupNameConflict(new Error("group name already exists"))).toBe(
      false,
    );
  });

  it("recognizes duplicate feed link errors", () => {
    expect(
      isFeedLinkConflict(new APIError(400, "feed link already exists")),
    ).toBe(true);
    expect(isFeedLinkConflict(new APIError(400, "invalid URL"))).toBe(false);
    expect(isFeedLinkConflict(new APIError(500, "feed link already exists"))).toBe(
      false,
    );
    expect(isFeedLinkConflict(new Error("feed link already exists"))).toBe(
      false,
    );
  });
});
