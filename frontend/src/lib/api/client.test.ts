import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api, APIError, setUnauthorizedCallback } from "./client";

const fetchMock = vi.fn<typeof fetch>();
const onUnauthorized = vi.fn();

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function lastCall(): [string, RequestInit] {
  const call = fetchMock.mock.lastCall;
  if (!call) throw new Error("fetch was not called");
  return [call[0] as string, call[1] ?? {}];
}

async function failure(promise: Promise<unknown>): Promise<APIError> {
  const error = await promise.then(
    () => null,
    (e: unknown) => e,
  );
  expect(error).toBeInstanceOf(APIError);
  return error as APIError;
}

beforeEach(() => {
  // A fresh Response per call: a body can only be read once.
  fetchMock.mockReset().mockImplementation(async () => jsonResponse({}));
  onUnauthorized.mockReset();
  vi.stubGlobal("fetch", fetchMock);
  setUnauthorizedCallback(onUnauthorized);
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("request shaping", () => {
  it("sends credentials and a JSON content type to the API base", async () => {
    await api.get("/feeds");

    const [url, init] = lastCall();
    expect(url).toBe("/api/feeds");
    expect(init).toMatchObject({
      method: "GET",
      credentials: "include",
      headers: { "Content-Type": "application/json" },
    });
    expect(init.body).toBeUndefined();
  });

  it("serializes the payload of post and patch as JSON", async () => {
    await api.post("/feeds", { link: "https://a.example/f", group_id: 2 });
    expect(lastCall()[1]).toMatchObject({
      method: "POST",
      body: '{"link":"https://a.example/f","group_id":2}',
    });

    await api.patch("/feeds/1", { name: "Renamed" });
    expect(lastCall()).toEqual([
      "/api/feeds/1",
      expect.objectContaining({ method: "PATCH", body: '{"name":"Renamed"}' }),
    ]);
  });

  it("sends no body for post and patch without a payload", async () => {
    await api.post("/feeds/refresh");
    expect(lastCall()[1].body).toBeUndefined();

    await api.patch("/feeds/1");
    expect(lastCall()[1].body).toBeUndefined();
  });

  it("uses DELETE without a body", async () => {
    await api.delete("/feeds/1");

    const [url, init] = lastCall();
    expect(url).toBe("/api/feeds/1");
    expect(init.method).toBe("DELETE");
    expect(init.body).toBeUndefined();
  });
});

describe("successful responses", () => {
  it("parses a JSON body", async () => {
    fetchMock.mockResolvedValue(jsonResponse({ data: [1, 2] }));

    await expect(api.get("/items")).resolves.toEqual({ data: [1, 2] });
  });

  it("parses a JSON body whose content type carries a charset", async () => {
    fetchMock.mockResolvedValue(
      new Response('{"ok":true}', {
        headers: { "Content-Type": "application/json; charset=utf-8" },
      }),
    );

    await expect(api.get("/x")).resolves.toEqual({ ok: true });
  });

  it.each([204, 205])("returns undefined for %i", async (status) => {
    fetchMock.mockResolvedValue(new Response(null, { status }));

    await expect(api.delete("/feeds/1")).resolves.toBeUndefined();
  });

  it("returns undefined for a body that is not JSON", async () => {
    fetchMock.mockResolvedValue(
      new Response("OK", { headers: { "Content-Type": "text/plain" } }),
    );

    await expect(api.post("/x")).resolves.toBeUndefined();
  });

  it("returns undefined for a response without a content type", async () => {
    fetchMock.mockResolvedValue(new Response(null, { status: 200 }));

    await expect(api.get("/x")).resolves.toBeUndefined();
  });

  it("returns undefined for an empty JSON body", async () => {
    fetchMock.mockResolvedValue(
      new Response("", { headers: { "Content-Type": "application/json" } }),
    );

    await expect(api.get("/x")).resolves.toBeUndefined();
  });
});

describe("error responses", () => {
  it("raises an APIError with the server's message", async () => {
    fetchMock.mockResolvedValue(jsonResponse({ error: "feed not found" }, 404));

    const error = await failure(api.get("/feeds/9"));

    expect(error.status).toBe(404);
    expect(error.message).toBe("feed not found");
    expect(error.name).toBe("APIError");
  });

  it("falls back to the status line when the JSON body has no message", async () => {
    fetchMock.mockResolvedValue(jsonResponse({ detail: "x" }, 500));

    const error = await failure(api.get("/x"));

    expect(error.status).toBe(500);
    expect(error.message).toBe("HTTP 500");
  });

  it.each([
    ["an HTML body", new Response("<h1>Bad Gateway</h1>", { status: 502 })],
    ["an empty body", new Response(null, { status: 502 })],
  ])("reports an unknown error for %s", async (_name, response) => {
    fetchMock.mockResolvedValue(response);

    const error = await failure(api.get("/x"));

    expect(error.status).toBe(502);
    expect(error.message).toBe("Unknown error");
  });

  it("does not call the unauthorized callback for other failures", async () => {
    for (const status of [400, 403, 404, 500]) {
      fetchMock.mockResolvedValue(jsonResponse({ error: "no" }, status));
      await failure(api.get("/x"));
    }

    expect(onUnauthorized).not.toHaveBeenCalled();
  });
});

describe("unauthorized handling", () => {
  it("notifies the callback and still raises the error", async () => {
    fetchMock.mockResolvedValue(jsonResponse({ error: "unauthorized" }, 401));

    const error = await failure(api.get("/feeds"));

    expect(onUnauthorized).toHaveBeenCalledTimes(1);
    expect(error.status).toBe(401);
    expect(error.message).toBe("unauthorized");
  });

  it("leaves a 401 from /sessions to its caller", async () => {
    fetchMock.mockResolvedValue(jsonResponse({ error: "wrong password" }, 401));

    const error = await failure(api.post("/sessions", { password: "x" }));

    expect(onUnauthorized).not.toHaveBeenCalled();
    expect(error.status).toBe(401);
    expect(error.message).toBe("wrong password");
  });

  it("only exempts the exact /sessions endpoint", async () => {
    fetchMock.mockResolvedValue(jsonResponse({ error: "unauthorized" }, 401));

    await failure(api.get("/sessions/current"));

    expect(onUnauthorized).toHaveBeenCalledTimes(1);
  });
});
