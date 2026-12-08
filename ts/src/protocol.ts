// Open Action v1 over MCP 2026-07-28 (spec §3, §5 to §8): discovery, the envelope, identities, the change feed,
// notices, and a business endpoint as a fetch handler (Request → Response), so it mounts in Hono, Bun.serve or
// any runtime with the Fetch API. Same wire as the Go SDK's package oa.
import { canonicalOf, canonicalWithout } from "./canon.ts";
import {
  acceptSession,
  b64,
  Identity,
  KEMKey,
  MAX_SKEW_S,
  needHybrid,
  OAError,
  PublicIdentity,
  type OpenRequest,
  type PQ,
  type ReplayGuard,
  Session,
  type StoredSession,
  unb64,
} from "./crypto.ts";

export const EXTENSION = "io.github.sefiddev/open-action";
export const COMMERCE = "io.github.sefiddev/open-action-commerce";
export const MCP_VERSION = "2026-07-28";
export const META_IDENTITY = "io.github.sefiddev/open-action-identity";
export const META_GUEST = "io.github.sefiddev/open-action-guest";
export const WELL_KNOWN = "/.well-known/open-action.json";
export const SEALED_TYPE = "application/oa-sealed";
export const MAX_BODY = 1 << 20;
const MAX_IDENTITY_S = 300;

export const Code = { parse: -32700, invalidRequest: -32600, noMethod: -32601, invalidParams: -32602, internal: -32603, sessionNeeded: -32010, sessionUnknown: -32011, refused: -32012, headerMismatch: -32020, unsupportedVersion: -32022 } as const;

// MCP's own _meta keys (2026-07-28, basic/versioning): every request of MCP's methods carries the first two
export const META_PROTOCOL_VERSION = "io.modelcontextprotocol/protocolVersion";
export const META_CLIENT_CAPABILITIES = "io.modelcontextprotocol/clientCapabilities";
export const META_CLIENT_INFO = "io.modelcontextprotocol/clientInfo";
export const META_SERVER_INFO = "io.modelcontextprotocol/serverInfo";
/** Older MCP revisions a plain client may still speak (initialize first, no per-request _meta); they reach only plain MCP. */
export const LEGACY_VERSIONS = ["2025-11-25", "2025-06-18", "2025-03-26"];
const MCP_METHODS = new Set(["server/discover", "tools/list", "tools/call", "resources/list", "resources/read"]);

// ---- envelope (spec §6)

export type Status = "done" | "needs" | "refused";
export interface Reason {
  code: string;
  text?: string;
  lang?: string;
  field?: string;
  retryAfter?: number;
}
export interface CachePolicy {
  mode: "none" | "ttl" | "until-changed";
  ttl?: number;
  version?: string;
  scope?: "public" | "private";
}
export interface Envelope {
  oa: "1";
  status: Status;
  type?: string;
  data?: unknown;
  reason?: Reason;
  cache?: CachePolicy;
  notModified?: boolean;
}
export interface ToolMeta {
  when?: string;
  confirm?: "none" | "yes";
  signin?: "no" | "yes";
  public?: boolean;
  read?: boolean;
  out?: string;
  lang?: string;
}
export interface InputRequest {
  method: "elicitation/create";
  params: { mode: "form"; message: string; requestedSchema: unknown };
}
export interface CallResult {
  resultType?: "complete" | "input_required";
  content?: { type: "text"; text: string }[];
  structuredContent?: Envelope;
  isError?: boolean;
  inputRequests?: Record<string, InputRequest>;
  requestState?: string;
}

export const done = (type: string, data: unknown, cache?: CachePolicy): Envelope => ({ oa: "1", status: "done", type, data, ...(cache ? { cache } : {}) });
export const limited = (type: string, data: unknown, text: string): Envelope => ({ oa: "1", status: "done", type, data, reason: { code: "limited", text } });
export const needs = (code: "signin" | "confirm" | "choice", text: string, data?: unknown): Envelope => ({ oa: "1", status: "needs", reason: { code, text }, ...(data === undefined ? {} : { data }) });
export const refused = (code: string, text: string, extra: Partial<Reason> = {}): Envelope => ({ oa: "1", status: "refused", reason: { code, text, ...extra } });
export const notModified = (): Envelope => ({ oa: "1", status: "done", notModified: true });

/** The plain text MCP clients see (MCP asks a tool with structuredContent to give the same JSON as text). */
export function envelopeText(e: Envelope): string {
  if (e.notModified) return "not modified";
  const parts = [e.reason?.text, e.status === "done" && e.data !== undefined ? JSON.stringify(e.data) : undefined].filter(Boolean);
  return parts.length ? parts.join("\n") : e.status;
}
/** A tools/call result around an envelope, with the plain text MCP clients read. */
export function answer(e: Envelope): CallResult {
  return { resultType: "complete", content: [{ type: "text", text: envelopeText(e) }], structuredContent: e, ...(e.status === "refused" ? { isError: true } : {}) };
}
/** The missing-input answer: a flat form of only the missing fields (spec §6.3). */
export function needInput(key: string, message: string, schema: unknown): CallResult {
  return { resultType: "input_required", inputRequests: { [key]: { method: "elicitation/create", params: { mode: "form", message, requestedSchema: schema } } } };
}

// ---- discovery (spec §3)

export interface Key {
  kid: string;
  alg: string;
  pub: string;
}
export interface DiscoveryDoc {
  openAction: "1";
  name: string;
  endpoint?: string;
  mcp?: string[];
  pq: PQ;
  keys: { sign: Key[]; kem?: Key[] };
  notices?: string;
  profiles?: string[];
  issued: string;
  sig?: string;
  [extra: string]: unknown;
}

export function signDocument(d: Omit<DiscoveryDoc, "openAction" | "issued" | "sig"> & { issued?: string }, id: Identity): DiscoveryDoc {
  const doc = { ...d, openAction: "1", issued: d.issued ?? new Date().toISOString().replace(/\.\d+Z$/, "Z") } as DiscoveryDoc;
  delete doc.sig;
  return { ...doc, sig: id.sign("discovery", canonicalOf(doc)) };
}

export function verifyDocument(text: string, pinned?: PublicIdentity): DiscoveryDoc {
  const d = JSON.parse(text) as DiscoveryDoc;
  if (d.openAction !== "1") throw new Error("open action: discovery version");
  const first = d.keys?.sign?.[0];
  if (!first) throw new Error("open action: document has no sign key");
  (pinned ?? PublicIdentity.parse(first.alg, first.pub)).verify("discovery", canonicalWithout(d, "sig"), String(d.sig ?? ""));
  if (!["required", "preferred", "none"].includes(d.pq)) throw new Error("open action: discovery pq");
  return d;
}

/** Whether a document lists hybrid keys for signing and sessions. */
export function hybridKeys(d: DiscoveryDoc): boolean {
  const sign = d.keys.sign.some((k) => k.alg === "ed25519+mldsa65");
  const kem = !d.keys.kem?.length || d.keys.kem.some((k) => k.alg === "x25519+mlkem768");
  return sign && kem;
}

// ---- the person an agent acts for (spec §4.7)

export interface Claims {
  sub?: string;
  phone?: string;
  email?: string;
  via?: "business" | "messenger";
  iat: number;
  exp: number;
  aud: string;
  sig?: string;
}

export function verifyClaims(c: Claims, agent: PublicIdentity, aud: string, now = Math.floor(Date.now() / 1000)): Claims {
  agent.verify("identity", canonicalWithout(c as unknown as Record<string, unknown>, "sig"), String(c.sig ?? ""));
  const life = c.exp - c.iat;
  if (c.aud !== aud || life <= 0 || life > MAX_IDENTITY_S || now > c.exp || now + MAX_SKEW_S < c.iat) throw new OAError("bad-signature", "identity refused");
  if (!c.sub && !c.phone && !c.email) throw new OAError("bad-signature", "identity names no one");
  return c;
}

export function signClaims(c: Omit<Claims, "iat" | "exp" | "aud" | "sig">, agent: Identity, aud: string, now = Math.floor(Date.now() / 1000)): Claims {
  const body: Claims = { ...c, aud, iat: now, exp: now + MAX_IDENTITY_S };
  return { ...body, sig: agent.sign("identity", canonicalOf(body)) };
}

// ---- change feed and notices (spec §8)

export interface Change {
  id: string;
  version: string;
  op: "upsert" | "delete";
}
export interface ChangesPage {
  changes: Change[];
  cursor: string;
  more: boolean;
}
export interface Feed {
  changes(cursor: string, limit: number): Promise<ChangesPage> | ChangesPage;
}

/** A coalescing in-process feed: each id keeps only its newest change; the cursor is a sequence number. */
export class MemoryFeed implements Feed {
  private seq = 0;
  private byId = new Map<string, Change & { seq: number }>();
  put(id: string, version: string, op: Change["op"] = "upsert"): string {
    this.seq++;
    this.byId.delete(id); // re-inserted at the end, so the map stays in seq order
    this.byId.set(id, { id, version, op, seq: this.seq });
    return String(this.seq);
  }
  cursor(): string {
    return String(this.seq);
  }
  changes(cursor: string, limit: number): ChangesPage {
    const after = Number.parseInt(cursor || "0", 10) || 0;
    const max = limit > 0 && limit <= 1000 ? limit : 1000;
    const page: ChangesPage = { changes: [], cursor: String(after), more: false };
    for (const c of this.byId.values()) {
      if (c.seq <= after) continue;
      if (page.changes.length === max) {
        page.more = true;
        break;
      }
      page.changes.push({ id: c.id, version: c.version, op: c.op });
      page.cursor = String(c.seq);
    }
    return page;
  }
}

export interface Notice {
  site: string;
  cursor: string;
  count: number;
  sig?: string;
}

export function signNotice(n: Omit<Notice, "sig">, id: Identity): Notice {
  const body = { site: n.site, cursor: n.cursor, count: n.count };
  return { ...body, sig: id.sign("notice", canonicalOf(body)) };
}

// ---- the business endpoint

export interface Call {
  name: string;
  args: Record<string, unknown>;
  inputs?: Record<string, unknown>; // by the keys of the InputRequiredResult: {action, content}
  state?: string; // the requestState it came with
  identity?: Claims;
  guest?: string;
  ifVersion?: string;
  agent?: string;
  meta: Record<string, unknown>;
}
export interface Tool {
  name: string;
  title?: string;
  description?: string;
  inputSchema?: unknown;
  meta: ToolMeta;
  handle(call: Call): Promise<CallResult> | CallResult;
}
export interface Resource {
  uri: string;
  name: string;
  mimeType?: string;
  _meta?: Record<string, unknown>;
}
export interface Knowledge {
  list(cursor: string): Promise<{ resources: Resource[]; nextCursor?: string }>;
  read(uri: string, ifVersion: string, agent: string): Promise<{ contents?: { uri: string; mimeType?: string; text: string; _meta?: Record<string, unknown> }[]; notModified?: boolean } | null>;
}
export interface AgentInfo {
  sign: PublicIdentity;
  pq: PQ;
  hybrid: boolean;
  notices?: string;
}
export interface Sessions {
  put(st: StoredSession, agent: string): Promise<void> | void;
  get(sid: string): Promise<{ st: StoredSession; agent: string } | null> | { st: StoredSession; agent: string } | null;
}
export class MemorySessions implements Sessions {
  m = new Map<string, { st: StoredSession; agent: string }>();
  put(st: StoredSession, agent: string) {
    const now = Date.now() / 1000;
    for (const [k, v] of this.m) if (v.st.expires < now) this.m.delete(k);
    this.m.set(st.id, { st, agent });
  }
  get(sid: string) {
    return this.m.get(sid) ?? null;
  }
}

export interface ServerOptions {
  name: string;
  endpoint: string; // the public URL of the endpoint
  host: string; // this business's host, the aud of identities
  pq?: PQ;
  notices?: string;
  profiles?: string[];
  version?: string;
  identity: Identity;
  signKid: string;
  kems: Record<string, KEMKey>;
  agents: (url: string) => Promise<AgentInfo | null> | AgentInfo | null;
  sessions: Sessions;
  replay: ReplayGuard;
  tools: Tool[];
  knowledge?: Knowledge;
  feed?: Feed;
  log?: (level: "warn" | "error", msg: string, extra?: Record<string, unknown>) => void;
  /** Browser origins allowed to call (MCP: a present, unknown Origin is refused with 403). */
  allowOrigins?: string[];
}

type RPC = { jsonrpc: "2.0"; id?: unknown; result?: unknown; error?: { code: number; message: string; data?: unknown } };
const rpcErr = (id: unknown, code: number, message: string, data?: unknown): RPC => ({ jsonrpc: "2.0", id: id ?? null, error: { code, message, ...(data === undefined ? {} : { data }) } });
const BAD_REQUEST = new Set<number>([Code.parse, Code.invalidRequest, Code.invalidParams, Code.headerMismatch, Code.unsupportedVersion]);

/** MCP 2026-07-28's per-request rules: the version and the client's capabilities in _meta, the header agreeing. */
function checkMeta(id: unknown, params: Record<string, unknown>, header: string): RPC | null {
  const m = (params._meta ?? {}) as Record<string, unknown>;
  const version = m[META_PROTOCOL_VERSION];
  if (typeof version !== "string" || !version) {
    // an older MCP client (initialize first, no per-request _meta) is served as such
    if (!header || LEGACY_VERSIONS.includes(header)) return null;
    return rpcErr(id, Code.invalidParams, `_meta needs ${META_PROTOCOL_VERSION}`);
  }
  const caps = m[META_CLIENT_CAPABILITIES];
  if (!caps || typeof caps !== "object" || Array.isArray(caps)) return rpcErr(id, Code.invalidParams, `_meta needs ${META_CLIENT_CAPABILITIES}`);
  if (header && header !== version) return rpcErr(id, Code.headerMismatch, "MCP-Protocol-Version differs from _meta");
  if (version !== MCP_VERSION) return rpcErr(id, Code.unsupportedVersion, "unsupported protocol version", { supported: [MCP_VERSION], requested: version });
  return null;
}
const ok = (id: unknown, result: unknown): RPC => ({ jsonrpc: "2.0", id: id ?? null, result });
const json = (v: unknown, status = 200) => new Response(JSON.stringify(v), { status, headers: { "content-type": "application/json", "cache-control": "no-store" } });

export class OpenActionServer {
  readonly doc: DiscoveryDoc;
  private readonly docText: string;
  private readonly tools = new Map<string, Tool>();
  private readonly pq: PQ;

  constructor(private readonly o: ServerOptions) {
    this.pq = o.pq ?? "preferred";
    for (const t of o.tools) this.tools.set(t.name, t);
    const kem = Object.keys(o.kems)
      .sort()
      .map((kid) => ({ kid, ...o.kems[kid]!.public() }));
    this.doc = signDocument(
      {
        name: o.name,
        endpoint: o.endpoint,
        mcp: [MCP_VERSION],
        pq: this.pq,
        keys: { sign: [{ kid: o.signKid, alg: o.identity.public().alg, pub: o.identity.public().encode() }], kem },
        ...(o.notices ? { notices: o.notices } : {}),
        ...(o.profiles ? { profiles: o.profiles } : {}),
      },
      o.identity,
    );
    this.docText = JSON.stringify(this.doc);
  }

  /** The discovery document to serve at WELL_KNOWN. */
  discovery(): Response {
    return new Response(this.docText, { headers: { "content-type": "application/json", "cache-control": "public, max-age=3600" } });
  }

  private log(level: "warn" | "error", msg: string, extra?: Record<string, unknown>) {
    this.o.log?.(level, msg, extra);
  }

  /** The endpoint: plain JSON-RPC for discovery, the handshake and public tools; sealed for the rest. */
  async fetch(req: Request): Promise<Response> {
    if (req.method !== "POST") return new Response("POST only", { status: 405, headers: { allow: "POST" } });
    const buf = new Uint8Array(await req.arrayBuffer());
    if (buf.length > MAX_BODY) return new Response("too large", { status: 413 });
    const path = new URL(req.url).pathname;
    const origin = req.headers.get("origin");
    if (origin && !(this.o.allowOrigins ?? []).includes(origin)) return new Response("origin not allowed", { status: 403 });
    if (req.headers.get("content-type") !== SEALED_TYPE) {
      const text = new TextDecoder().decode(buf);
      try {
        const probe = JSON.parse(text);
        if (probe && probe.id === undefined && typeof probe.method === "string" && probe.method.startsWith("notifications/")) return new Response(null, { status: 202 });
      } catch {
        /* the handler answers the parse error */
      }
      const out = await this.handle(text, null, "", req.headers.get("mcp-protocol-version") ?? "");
      return json(out, out.error && BAD_REQUEST.has(out.error.code) ? 400 : 200);
    }
    const sid = req.headers.get("oa-session") ?? "";
    const got = await this.o.sessions.get(sid);
    let sess: Session;
    try {
      if (!got) throw new Error("unknown");
      sess = Session.load(got.st);
    } catch {
      return json(rpcErr(null, Code.sessionUnknown, "session unknown or expired"));
    }
    let plain: string;
    try {
      plain = await sess.open("POST", path, { session: sid, nonce: req.headers.get("oa-nonce") ?? "", time: Number(req.headers.get("oa-time")), body: buf }, this.o.replay);
    } catch (e) {
      this.log("warn", "open action: sealed message refused", { err: String(e) });
      return json(rpcErr(null, Code.sessionUnknown, "message refused"));
    }
    const out = await this.handle(plain, sess, got.agent, "");
    const m = sess.seal("POST", path, JSON.stringify(out));
    return new Response(m.body, { headers: { "content-type": SEALED_TYPE, "oa-session": m.session, "oa-nonce": m.nonce, "oa-time": String(m.time), "cache-control": "no-store" } });
  }

  private async handle(text: string, sess: Session | null, agent: string, header: string): Promise<RPC> {
    let req: { jsonrpc?: string; id?: unknown; method?: string; params?: Record<string, unknown> };
    try {
      req = JSON.parse(text);
    } catch {
      return rpcErr(null, Code.parse, "parse error");
    }
    if (req.jsonrpc !== "2.0" || !req.method) return rpcErr(req.id, Code.invalidRequest, "invalid request");
    const p = req.params ?? {};
    if (MCP_METHODS.has(req.method)) {
      const bad = checkMeta(req.id, p, header);
      if (bad) return bad;
    }
    const done = (v: object) => ok(req.id, { resultType: "complete", ...v });
    try {
      switch (req.method) {
        case "ping":
          return ok(req.id, {});
        case "initialize": {
          // older MCP revisions begin with initialize; answer in the client's revision when it is one we know
          const asked = String(p.protocolVersion ?? "");
          const v = LEGACY_VERSIONS.includes(asked) || asked === MCP_VERSION ? asked : LEGACY_VERSIONS[0];
          return ok(req.id, {
            protocolVersion: v,
            capabilities: { tools: {}, resources: {}, extensions: { [EXTENSION]: { version: "1", profiles: this.o.profiles ?? [], pq: this.pq, changes: !!this.o.feed } } },
            serverInfo: { name: this.o.name, version: this.o.version ?? "1" },
          });
        }
        case "server/discover":
          return done({
            supportedVersions: [MCP_VERSION],
            capabilities: { tools: {}, resources: {}, extensions: { [EXTENSION]: { version: "1", profiles: this.o.profiles ?? [], pq: this.pq, changes: !!this.o.feed } } },
            _meta: { [META_SERVER_INFO]: { name: this.o.name, version: this.o.version ?? "1" } },
            ttlMs: 3_600_000,
            cacheScope: "public",
          });
        case "oa/session.open":
          return await this.sessionOpen(req.id, p as unknown as OpenRequest);
        case "tools/list":
          return done({
            tools: [...this.tools.values()].map((t) => ({
              name: t.name,
              ...(t.title ? { title: t.title } : {}),
              ...(t.description ? { description: t.description } : {}),
              inputSchema: t.inputSchema ?? { type: "object" },
              _meta: { [EXTENSION]: t.meta },
            })),
            ttlMs: 3_600_000,
            cacheScope: "public",
          });
        case "tools/call":
          return await this.call(req.id, p, sess !== null, agent);
        case "resources/list":
          if (!this.o.knowledge) return rpcErr(req.id, Code.noMethod, "no knowledge");
          return done(await this.o.knowledge.list(String(p.cursor ?? "")));
        case "resources/read": {
          if (!this.o.knowledge) return rpcErr(req.id, Code.noMethod, "no knowledge");
          const r = await this.o.knowledge.read(String(p.uri ?? ""), ifVersionOf(p._meta), agent);
          return r ? done(r) : rpcErr(req.id, Code.invalidParams, "no such resource");
        }
        case "oa/changes":
          if (!this.o.feed) return rpcErr(req.id, Code.noMethod, "no change feed");
          if (!sess) return rpcErr(req.id, Code.sessionNeeded, "the change feed needs a sealed session");
          return done(await this.o.feed.changes(String(p.cursor ?? ""), Number(p.limit ?? 1000)));
      }
      return rpcErr(req.id, Code.noMethod, "method not found");
    } catch (e) {
      this.log("error", "open action: handler failed", { method: req.method, err: String(e) });
      return rpcErr(req.id, Code.internal, "internal error");
    }
  }

  private async sessionOpen(id: unknown, open: OpenRequest): Promise<RPC> {
    const kem = this.o.kems[open.kid];
    if (!kem) return rpcErr(id, Code.refused, "unknown kid");
    const a = await this.o.agents(String(open.agent ?? ""));
    if (!a) return rpcErr(id, Code.refused, "unknown agent");
    try {
      const must = needHybrid(this.pq, this.o.identity.hybrid && kem.hybrid, a.pq, a.hybrid);
      const { session, answer } = acceptSession(this.o.identity, kem, open, a.sign, must);
      await this.o.sessions.put(session.store(), open.agent);
      return ok(id, answer);
    } catch (e) {
      this.log("warn", "open action: session refused", { agent: open.agent, err: String(e) });
      return rpcErr(id, Code.refused, "session refused");
    }
  }

  private async call(id: unknown, p: Record<string, unknown>, sealed: boolean, agent: string): Promise<RPC> {
    const t = this.tools.get(String(p.name ?? ""));
    if (!t) return rpcErr(id, Code.invalidParams, "unknown tool");
    if (!sealed && !t.meta.public) return rpcErr(id, Code.sessionNeeded, "this tool needs a sealed session");
    const meta = (p._meta ?? {}) as Record<string, unknown>;
    const call: Call = {
      name: t.name,
      args: (p.arguments ?? {}) as Record<string, unknown>,
      inputs: p.inputResponses as Record<string, unknown> | undefined,
      state: typeof p.requestState === "string" ? p.requestState : undefined,
      agent: agent || undefined,
      ifVersion: ifVersionOf(meta) || undefined,
      meta,
    };
    if (typeof meta[META_GUEST] === "string") call.guest = meta[META_GUEST] as string;
    if (meta[META_IDENTITY]) {
      if (!sealed) return rpcErr(id, Code.sessionNeeded, "an identity travels only sealed");
      const a = await this.o.agents(agent);
      if (!a) return rpcErr(id, Code.refused, "unknown agent");
      try {
        call.identity = verifyClaims(meta[META_IDENTITY] as Claims, a.sign, this.o.host);
      } catch {
        return ok(id, answer(needs("signin", "The sign-in is not valid any more; sign in again.")));
      }
    }
    if (t.meta.signin === "yes" && !call.identity) return ok(id, answer(needs("signin", "Sign in first.")));
    let res: CallResult;
    try {
      res = await t.handle(call);
    } catch (e) {
      this.log("error", "open action: tool failed", { tool: t.name, err: String(e) });
      res = answer(refused("busy", "The shop did not answer; try again in a moment.", { retryAfter: 5 }));
    }
    if (res.structuredContent && !res.content) res = answer(res.structuredContent);
    return ok(id, { resultType: "complete", ...res });
  }
}

function ifVersionOf(meta: unknown): string {
  const m = (meta as Record<string, { ifVersion?: unknown }> | undefined)?.[EXTENSION];
  return typeof m?.ifVersion === "string" ? m.ifVersion : "";
}

/** Sends coalesced notices, at most one per agent per interval (spec §8.2): sealed when a session is open, else signed. */
export class Notifier {
  private pending = new Map<string, { cursor: string; count: number }>();
  constructor(
    private readonly site: string,
    private readonly identity: Identity,
    private readonly sessionFor?: (noticesURL: string) => Session | null | Promise<Session | null>,
  ) {}
  moved(noticesURL: string, cursor: string, count = 1) {
    const p = this.pending.get(noticesURL);
    this.pending.set(noticesURL, { cursor, count: (p?.count ?? 0) + count });
  }
  async flush(): Promise<number> {
    const batch = this.pending;
    this.pending = new Map();
    let sent = 0;
    for (const [to, n] of batch) {
      const notice = { site: this.site, cursor: n.cursor, count: n.count };
      try {
        const sess = this.sessionFor ? await this.sessionFor(to) : null;
        let init: RequestInit;
        if (sess) {
          const m = sess.seal("POST", new URL(to).pathname, JSON.stringify(notice));
          init = { method: "POST", body: m.body, headers: { "content-type": SEALED_TYPE, "oa-session": m.session, "oa-nonce": m.nonce, "oa-time": String(m.time) } };
        } else init = { method: "POST", body: JSON.stringify(signNotice(notice, this.identity)), headers: { "content-type": "application/json" } };
        const r = await fetch(to, { ...init, signal: AbortSignal.timeout(10_000) });
        if (r.ok) sent++;
      } catch {
        // the agent's cursor catches up at its next read; a lost notice never loses a change
      }
    }
    return sent;
  }
}

export { b64, unb64 };
