// The replay rule of the standard road (spec §4.0), found by the review of the WordPress plugin on 2026-12-29: the
// record was made from the header's text, kept for less time than a signature can pass, and not made for reads.
import { expect, test } from "bun:test";
import { done, Identity, KEMKey, MemorySessions, OpenActionServer, SIG_KEEP_S, SIG_WINDOW_S, signRequest } from "../src/index.ts";

const me = Identity.generate(false);
const agent = "https://agent.example/.well-known/open-action.json";
const door = "https://shop.example/dcp";

function shop() {
  const rows = new Map<string, number>();
  let ran = 0;
  const say = (data: unknown) => ({ structuredContent: done("", data) });
  const s = new OpenActionServer({
    name: "shop", endpoint: door, host: "shop.example", pq: "preferred", identity: Identity.generate(false), signKid: "s1", kems: { k1: KEMKey.generate(false) },
    agents: (url: string) => (url === agent ? { sign: me.public(), pq: "preferred", hybrid: false } : null),
    sessions: new MemorySessions(),
    replay: { seen: async (who: string, id: string, ttl: number) => { const k = `${who}|${id}`; if (rows.has(k)) return true; rows.set(k, ttl); return false; } },
    tools: [
      { name: "products.search", meta: { public: true, read: true }, handle: async () => say({ n: 1 }) },
      { name: "orders.mine", meta: { read: true }, handle: async () => say({ orders: ["private"] }) },
      { name: "cart.add", meta: {}, handle: async () => say({ ran: ++ran }) },
    ],
  } as never);
  const ask = async (body: string, h: Record<string, string>) => (await s.fetch(new Request(door, { method: "POST", body, headers: h }))).status;
  return { ask, rows, ran: () => ran };
}
const call = (tool: string, id = 1) => JSON.stringify({ jsonrpc: "2.0", id, method: "tools/call", params: { name: tool, arguments: {} } });
const sign = (body: string) => signRequest("POST", door, body, me, agent, { "content-type": "application/json" });

test("what anybody may ask is answered again; a question about a person and a write are not", async () => {
  const { ask, rows, ran } = shop();
  let b = call("products.search"), h = await sign(b);
  expect([await ask(b, h), await ask(b, h), rows.size]).toEqual([200, 200, 0]);
  b = call("orders.mine"); h = await sign(b);
  expect([await ask(b, h), await ask(b, h)]).toEqual([200, 401]);
  b = call("cart.add"); h = await sign(b);
  expect([await ask(b, h), await ask(b, h), ran()]).toEqual([200, 401, 1]);
  expect(Math.min(...rows.values())).toBe(SIG_KEEP_S);
  expect(SIG_KEEP_S).toBeGreaterThanOrEqual(2 * SIG_WINDOW_S + 5);
});

test("a signature written another way is the same signature", async () => {
  const { ask, ran } = shop();
  const b = call("cart.add"), h = await sign(b);
  expect(await ask(b, h)).toBe(200);
  const s = h.signature!, end = s.lastIndexOf("==:"), abc = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
  const loose = s.slice(0, end - 1) + abc[abc.indexOf(s[end - 1]!) ^ 1] + s.slice(end);
  for (const v of [loose, `${s}, x=:AAAA:`, `x=:AAAA:, ${s}`, `${s};a=1`]) expect(await ask(b, { ...h, signature: v })).toBe(401);
  expect(ran()).toBe(1);
});
