// The shared vectors of the standard road (conformance/rfc9421-vectors.json) and of news (conformance/news-vectors.json).
import { afterEach, expect, setSystemTime, test } from "bun:test";
import { createHmac } from "node:crypto";
import { canonicalOf, PublicIdentity, verifyJWS, verifyRequest } from "../src/index.ts";

const road = await Bun.file(new URL("../../conformance/rfc9421-vectors.json", import.meta.url)).json();
const news = await Bun.file(new URL("../../conformance/news-vectors.json", import.meta.url)).json();
const enc = new TextEncoder();
afterEach(() => setSystemTime());

const agent = PublicIdentity.parse("ed25519", road.agent.jwk.x);
for (const c of road.cases) {
  test(`RFC 9421: ${c.name}`, async () => {
    setSystemTime(new Date(c.now * 1000));
    const r = c.request;
    const got = await verifyRequest(r.method, `https://${r.authority}${r.path}`, new Headers(r.headers), enc.encode(r.body), async (signer) => (signer === road.agent.url ? agent : null)).then(
      () => true,
      () => false,
    );
    expect(got).toBe(c.ok);
  });
}

const shop = PublicIdentity.parse("ed25519", news.business.jwk.x);
for (const c of news.envelopes) {
  test(`news: ${c.name}`, async () => {
    const { jws, ...rest } = c.envelope;
    const signed = new TextDecoder().decode(await verifyJWS(jws, shop, "dcp-news+jws"));
    expect(signed === canonicalOf(rest) && rest.from === news.business.from).toBe(c.ok);
  });
}

test("news: the plain webhook is read with an HMAC and nothing of DCP", () => {
  const { headers: h, body } = news.webhook;
  const key = Buffer.from(news.secret.slice("whsec_".length), "base64");
  const mac = createHmac("sha256", key).update(`${h["webhook-id"]}.${h["webhook-timestamp"]}.${body}`).digest("base64");
  expect(h["webhook-signature"]).toBe(`v1,${mac}`);
});
