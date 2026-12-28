import { expect, test } from "bun:test";

import { MAX_OWN_SCHEMA, MAX_OWN_WHEN, ownTool } from "../src/index.ts";

const handle = () => ({ resultType: "complete" }) as never;

test("an own tool: writes confirm, reads do not; limits refused", () => {
  const w = ownTool({ name: "booking.reserve", when: "When the patient wants a time with a doctor.", writes: true, handle });
  expect(w.meta).toEqual({ when: "When the patient wants a time with a doctor.", confirm: "yes", read: false });
  const r = ownTool({ name: "hours", when: "When someone asks the opening hours.", writes: false, handle });
  expect([r.meta.confirm, r.meta.read, r.inputSchema]).toEqual(["none", true, { type: "object" }]);
  expect(() => ownTool({ name: "orders.track", when: "x", writes: true, handle })).toThrow();
  expect(() => ownTool({ name: "x", when: "a".repeat(MAX_OWN_WHEN + 1), writes: false, handle })).toThrow();
  expect(() => ownTool({ name: "x", when: "", writes: false, handle })).toThrow();
  expect(() => ownTool({ name: "x", when: "ok", inputSchema: { d: "a".repeat(MAX_OWN_SCHEMA) }, writes: false, handle })).toThrow();
});
