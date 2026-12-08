// Canonical JSON (spec §4.6, RFC 8785 JCS): keys sorted by UTF-16 code units, no whitespace, numbers in their
// shortest round-trip form (what JSON.stringify already writes), strings with only the escapes JCS requires.
// Both sides sign and verify these exact bytes, so this must match the Go SDK byte for byte.

export type JSONValue = null | boolean | number | string | JSONValue[] | { [k: string]: JSONValue };

function str(s: string): string {
  let out = '"';
  for (let i = 0; i < s.length; i++) {
    const c = s.charCodeAt(i);
    if (c === 0x22) out += '\\"';
    else if (c === 0x5c) out += "\\\\";
    else if (c === 0x08) out += "\\b";
    else if (c === 0x0c) out += "\\f";
    else if (c === 0x0a) out += "\\n";
    else if (c === 0x0d) out += "\\r";
    else if (c === 0x09) out += "\\t";
    else if (c < 0x20) out += "\\u" + c.toString(16).padStart(4, "0");
    else out += s[i];
  }
  return out + '"';
}

/** The canonical form of a value. */
export function canonicalOf(v: unknown): string {
  if (v === null || v === undefined) return "null";
  switch (typeof v) {
    case "boolean":
      return v ? "true" : "false";
    case "number":
      if (!Number.isFinite(v)) throw new Error("open action: number out of range");
      return Object.is(v, -0) ? "0" : JSON.stringify(v);
    case "string":
      return str(v);
    case "object": {
      if (Array.isArray(v)) return "[" + v.map(canonicalOf).join(",") + "]";
      const o = v as Record<string, unknown>;
      // plain string comparison is by UTF-16 code units, as JCS wants; undefined fields are left out, as in JSON
      const keys = Object.keys(o).filter((k) => o[k] !== undefined).sort();
      return "{" + keys.map((k) => str(k) + ":" + canonicalOf(o[k])).join(",") + "}";
    }
  }
  throw new Error("open action: not JSON");
}

/** The canonical form of JSON text. */
export function canonical(text: string): string {
  return canonicalOf(JSON.parse(text));
}

/** The canonical form of a JSON object without one top-level field: what a signature field signs. */
export function canonicalWithout(obj: Record<string, unknown>, field: string): string {
  const { [field]: _drop, ...rest } = obj;
  return canonicalOf(rest);
}
