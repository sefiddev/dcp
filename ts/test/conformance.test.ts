// The Go SDK made these vectors; the TypeScript SDK must read the same keys, verify the same signatures, accept the
// same handshake with the same session id, and open the same sealed messages.
import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { acceptSession, canonical, Identity, KEMKey, MemoryGuard, PublicIdentity, Session, type OpenRequest } from "../src/index.ts";

const V = JSON.parse(readFileSync(join(import.meta.dir, "../../conformance/vectors.json"), "utf8"));
const hex = (s: string) => new Uint8Array(Buffer.from(s, "hex"));

describe("identities", () => {
  for (const v of V.identities)
    test(v.alg, () => {
      const id = Identity.fromSeed(hex(v.seed));
      expect(id.public().encode()).toBe(v.pub);
      const pub = PublicIdentity.parse(v.alg, v.pub);
      pub.verify(v.purpose, v.payload, v.sig);
      expect(() => pub.verify(v.purpose, v.payload + " ", v.sig)).toThrow();
      expect(() => pub.verify("notice", v.payload, v.sig)).toThrow();
      pub.verify(v.purpose, v.payload, id.sign(v.purpose, v.payload));
      if (pub.hybrid) expect(() => pub.verify(v.purpose, v.payload, "oa1c." + v.sig.split(".")[1])).toThrow();
    });
});

describe("sessions", () => {
  for (const v of V.sessions)
    test(v.hybrid ? "hybrid" : "classic", async () => {
      const kem = KEMKey.fromSeed(hex(v.kemSeed));
      expect(kem.public()).toEqual({ alg: v.kemAlg, pub: v.kemPub });
      const biz = Identity.fromSeed(hex(v.businessSeed));
      const agent = PublicIdentity.parse(v.agentAlg, v.agentPub);
      const { session, answer } = acceptSession(biz, kem, v.request as OpenRequest, agent, v.hybrid, v.time);
      expect(answer.sid).toBe(v.sid);
      const guard = new MemoryGuard();
      const m = { session: v.sid, nonce: v.sealed.nonce, time: v.sealed.time, body: hex(v.sealed.body) };
      expect(await session.open(v.sealed.method, v.sealed.path, m, guard, v.time)).toBe(v.sealed.plain);
      expect(session.open(v.sealed.method, v.sealed.path, m, guard, v.time)).rejects.toThrow("seen before");
      expect(session.open(v.sealed.method, "/other", { ...m, nonce: v.answer.nonce }, null, v.time)).rejects.toThrow();
      // the agent's side (kept by Go) opens what the TypeScript business seals, and Go's own answer
      const agentSide = Session.load(v.agentStore, v.time);
      expect(await agentSide.open("POST", v.sealed.path, { session: v.sid, nonce: v.answer.nonce, time: v.answer.time, body: hex(v.answer.body) }, null, v.time)).toBe(v.answer.plain);
      const back = session.seal("POST", v.sealed.path, "hello", v.time);
      expect(await agentSide.open("POST", v.sealed.path, back, null, v.time)).toBe("hello");
      // a flipped algorithm breaks the agent's signature
      expect(() => acceptSession(biz, kem, { ...v.request, alg: v.hybrid ? "x25519" : "x25519+mlkem768" }, agent, false, v.time)).toThrow();
      if (v.hybrid) expect(() => acceptSession(biz, kem, { ...v.request }, agent, true, v.time + 400)).toThrow("too far");
    });
});

test("canonical JSON", () => {
  for (const [input, want] of Object.entries(V.canonical as Record<string, string>)) expect(canonical(input)).toBe(want);
});
