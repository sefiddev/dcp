// The TypeScript client (a business acting as an agent, spec §3.1) against the Go server, on the real wire.
import { afterAll, beforeAll, expect, test } from "bun:test";
import { spawn, spawnSync } from "node:child_process";
import { join } from "node:path";
import { Identity, MemoryPins, OpenActionClient } from "../src/index.ts";

const goDir = join(import.meta.dir, "../../go");
const bin = join(import.meta.dir, "../.oa-testserver");
let proc: ReturnType<typeof spawn>;
let base = "";
const me = Identity.generate(true);
const myURL = "https://shop.example/.well-known/open-action.json";

beforeAll(async () => {
  const b = spawnSync("go", ["build", "-o", bin, "./cmd/oa-testserver"], { cwd: goDir });
  if (b.status !== 0) throw new Error("go build: " + b.stderr);
  proc = spawn(bin, [], { env: { ...process.env, OA_AGENT_URL: myURL, OA_AGENT_ALG: me.public().alg, OA_AGENT_PUB: me.public().encode() } });
  base = await new Promise<string>((ok) => proc.stdout!.on("data", (d) => ok(`http://127.0.0.1:${String(d).match(/PORT (\d+)/)![1]}`)));
});
afterAll(() => proc?.kill());

test("a business calls its agent's tool over a sealed session, and the key is pinned", async () => {
  const pins = new MemoryPins();
  const c = new OpenActionClient({ identity: me, agentURL: myURL, pins });
  const r = await c.call(`${base}/.well-known/open-action.json`, "payment.result", { orderId: "1001", status: "paid" });
  expect(r.structuredContent?.status).toBe("done");
  expect(r.structuredContent?.data).toEqual({ tool: "payment.result", args: { orderId: "1001", status: "paid" }, agent: myURL });
  expect(pins.get(`${base}/.well-known/open-action.json`)?.alg).toBe("ed25519+mldsa65");
  // the same session again, and a second tool
  const n = await c.call(`${base}/.well-known/open-action.json`, "notify", { phone: "09120000000", title: "سلام" });
  expect((n.structuredContent?.data as { args: { title: string } }).args.title).toBe("سلام");
});

test("an unknown business is refused a session", async () => {
  const c = new OpenActionClient({ identity: Identity.generate(true), agentURL: "https://evil.example/x.json", pins: new MemoryPins() });
  expect(c.call(`${base}/.well-known/open-action.json`, "notify", {})).rejects.toThrow("-32012");
});

test("an input_required answer goes back with the person's answer (inputResponses)", async () => {
  const c = new OpenActionClient({ identity: me, agentURL: myURL, pins: new MemoryPins() });
  const doc = `${base}/.well-known/open-action.json`;
  const first = await c.call(doc, "ask.postcode", {});
  expect(first.resultType).toBe("input_required");
  const second = await c.call(doc, "ask.postcode", {}, {}, { inputs: { postcode: { action: "accept", content: { postcode: "12345" } } } });
  expect(second.structuredContent?.status).toBe("done");
  expect(JSON.stringify(second.structuredContent?.data)).toContain("12345");
});

test("a business's sign-in proof holds for its agent and person only (§4.7.2)", async () => {
  const { issueProof, checkProof } = await import("../src/protocol.ts");
  const key = new TextEncoder().encode("k-0123456789abcdef");
  const c = { sub: "u-1", phone: "0912", iat: 0, exp: 0, aud: "" };
  const proof = issueProof(key, "https://agent.example/oa.json", c, 1800000000);
  expect(proof.startsWith("p1.1802592000.")).toBe(true);
  expect(checkProof(key, "https://agent.example/oa.json", { ...c, proof }, 1800000000)).toBe(true);
  expect(checkProof(key, "https://other.example/oa.json", { ...c, proof }, 1800000000)).toBe(false);
  expect(checkProof(key, "https://agent.example/oa.json", { ...c, phone: "0913", proof }, 1800000000)).toBe(false);
});
