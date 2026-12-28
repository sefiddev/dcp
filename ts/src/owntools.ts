// A business's own tools (spec §5.1, 2026-12-15): one call to make one, with the limits an agent relies on and the
// common names of Appendix A.
import type { Call, CallResult, Tool } from "./protocol.ts";

export const MAX_OWN_TOOLS = 30;
export const MAX_OWN_SCHEMA = 4096;
export const MAX_OWN_WHEN = 400;

/** Appendix A's names (a list that only grows), each with whether it writes. */
export const COMMON_TOOLS: Readonly<Record<string, boolean>> = {
  "orders.track": false,
  "stock.notify": true,
  "refund.request": true,
  "return.start": true,
  "request.open": true,
  "request.mine": false,
  "request.add": true,
  "request.cancel": true,
  "request.guide": false,
  "booking.slots": false,
  "booking.reserve": true,
  "booking.cancel": true,
};

/** Writes the person asked for in so many words: a request, or a word more about it, is not read back once more (§5.2). */
export const ASKED_FOR: ReadonlySet<string> = new Set(["request.open", "request.add"]);

/** One own tool: a write carries confirm yes and read false; refuses what an agent would drop. */
export function ownTool(o: { name: string; when: string; inputSchema?: unknown; writes: boolean; handle: (call: Call) => Promise<CallResult> | CallResult }): Tool {
  if (!o.name) throw new Error("dcp: an own tool needs a name");
  const common = COMMON_TOOLS[o.name];
  if (common !== undefined && common !== o.writes) throw new Error(`dcp: ${o.name} is a common name and ${common ? "writes" : "only reads"}`);
  if (!o.when || [...o.when].length > MAX_OWN_WHEN) throw new Error(`dcp: when must be plain words under ${MAX_OWN_WHEN} characters`);
  const inputSchema = o.inputSchema ?? { type: "object" };
  if (new TextEncoder().encode(JSON.stringify(inputSchema)).length > MAX_OWN_SCHEMA) throw new Error(`dcp: the input schema must be under ${MAX_OWN_SCHEMA} bytes`);
  return { name: o.name, inputSchema, meta: { when: o.when, confirm: o.writes && !ASKED_FOR.has(o.name) ? "yes" : "none", read: !o.writes }, handle: o.handle };
}
