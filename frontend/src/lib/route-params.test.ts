import { describe, expect, it } from "vitest";
import {
  parseNonZeroIntegerParam,
  parsePositiveIntegerParam,
} from "./route-params";

const unsafe = Number.MAX_SAFE_INTEGER + 1;

describe("parsePositiveIntegerParam", () => {
  it("accepts positive integers as numbers and canonical strings", () => {
    expect(parsePositiveIntegerParam(7)).toBe(7);
    expect(parsePositiveIntegerParam("7")).toBe(7);
    expect(parsePositiveIntegerParam("120")).toBe(120);
    expect(parsePositiveIntegerParam(String(Number.MAX_SAFE_INTEGER))).toBe(
      Number.MAX_SAFE_INTEGER,
    );
  });

  it.each([
    0,
    -1,
    1.5,
    Number.NaN,
    Number.POSITIVE_INFINITY,
    unsafe,
    "0",
    "-1",
    "01",
    "+1",
    "1.5",
    "1e3",
    " 1",
    "1 ",
    "",
    "abc",
    String(unsafe),
    null,
    undefined,
    true,
    {},
    [1],
  ])("rejects %j", (value) => {
    expect(parsePositiveIntegerParam(value)).toBeNull();
  });
});

describe("parseNonZeroIntegerParam", () => {
  it("accepts positive and negative integers as numbers and canonical strings", () => {
    expect(parseNonZeroIntegerParam(7)).toBe(7);
    expect(parseNonZeroIntegerParam("7")).toBe(7);
    expect(parseNonZeroIntegerParam(-7)).toBe(-7);
    expect(parseNonZeroIntegerParam("-7")).toBe(-7);
    expect(parseNonZeroIntegerParam(String(-Number.MAX_SAFE_INTEGER))).toBe(
      -Number.MAX_SAFE_INTEGER,
    );
  });

  it.each([
    0,
    -0,
    1.5,
    -1.5,
    Number.NaN,
    Number.NEGATIVE_INFINITY,
    unsafe,
    -unsafe,
    "0",
    "-0",
    "01",
    "-01",
    "+1",
    "--1",
    "1.5",
    "-1.5",
    " 1",
    "-1 ",
    "",
    "-",
    "abc",
    String(unsafe),
    String(-unsafe),
    null,
    undefined,
    true,
    {},
    [-1],
  ])("rejects %j", (value) => {
    expect(parseNonZeroIntegerParam(value)).toBeNull();
  });
});
