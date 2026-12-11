// The discovery document's ETag (decision 0251): the same tag as the Go SDK for the same bytes, 304 when the agent
// has it. Fails before the change: discovery() sent no ETag and took no request.
import { expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { docETag, etagMatch, Identity, KEMKey, MemoryGuard, MemorySessions, OpenActionServer } from "../src/index.ts";

test("a store answers 304 for its own tag and 200 for another", async () => {
  const srv = new OpenActionServer({
    name: "TS shop", endpoint: "https://shop.example/oa", host: "shop.example", identity: Identity.generate(true), signKid: "s1",
    kems: { k1: KEMKey.generate(true) }, agents: () => null, sessions: new MemorySessions(), replay: new MemoryGuard(), tools: [],
  });
  const first = srv.discovery(new Request("https://shop.example/.well-known/open-action.json"));
  const tag = first.headers.get("etag")!;
  const body = await first.text();
  expect(first.status).toBe(200);
  expect(tag).toBe(docETag(body));
  for (const inm of [tag, `"x", ${tag}`, `W/${tag}`, "*"]) {
    const r = srv.discovery(new Request("https://shop.example/.well-known/open-action.json", { headers: { "if-none-match": inm } }));
    expect(r.status).toBe(304);
    expect(await r.text()).toBe("");
  }
  expect(srv.discovery(new Request("https://shop.example/x", { headers: { "if-none-match": '"other"' } })).status).toBe(200);
  expect(srv.discovery().status).toBe(200); // the old call with no request still works
  expect(etagMatch("", tag)).toBe(false);
});

test("the tag is the Go SDK's for the same bytes (conformance vectors)", () => {
  const V = JSON.parse(readFileSync(join(import.meta.dir, "../../conformance/vectors.json"), "utf8"));
  const pairs = Object.entries(V.etag as Record<string, string>);
  expect(pairs.length).toBe(3);
  for (const [text, tag] of pairs) expect(docETag(text)).toBe(tag);
});
