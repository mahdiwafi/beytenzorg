// Runtime proxy for /api/* -> Go backend.
// Unlike next.config rewrites (baked at build time), this reads
// BACKEND_INTERNAL_URL from the environment on every request, so the
// container-app env var controls where API calls go. Falls back to
// http://localhost:8080 for local development.
import { NextResponse } from "next/server";

export const runtime = "nodejs";
export const dynamic = "force-dynamic";
// The backend may be a free-tier host that sleeps when idle, so the first
// request after a spin-down can take 30-60s to wake. Hobby allows up to 60s;
// without this the proxy would return a platform timeout instead of waiting.
export const maxDuration = 60;

const backend = process.env.BACKEND_INTERNAL_URL || "http://localhost:8080";

// The backend caps images at 5 MB and JSON at 1 MB. This proxy reads the whole
// body into memory before forwarding, so it must refuse an oversized upload
// itself — otherwise one client could exhaust the Next process's heap before
// the backend ever sees the request.
const MAX_BODY_BYTES = 6 << 20;

type Ctx = { params: Promise<{ path: string[] }> };

async function proxy(request: Request, path: string[]) {
  // The catch-all can hand us `..` as a segment, and URL parsing would then
  // resolve it away — turning /api/../healthz into a call outside the /api tree.
  if (path.some((p) => p === ".." || p === "." || p.includes("\\"))) {
    return NextResponse.json({ error: "not found" }, { status: 404 });
  }
  const declared = Number(request.headers.get("content-length") ?? 0);
  if (declared > MAX_BODY_BYTES) {
    return NextResponse.json({ error: "request body too large" }, { status: 413 });
  }
  const { search } = new URL(request.url);
  const dest = `${backend}/api/${path.join("/")}${search}`;

  // Forward only the headers the backend cares about (host is re-derived,
  // content-length is recomputed by fetch from the body).
  //
  // x-forwarded-for is forwarded so the backend's per-IP rate limit (R1.8) sees
  // the real caller: without it every request would arrive from this proxy, and
  // one busy minute would lock out the whole club. The platform's edge puts the
  // client address on the incoming request; the backend reads the last entry.
  // if-none-match / if-modified-since are forwarded so the backend's strong
  // ETag on the board (D59) can answer 304 even through this proxy. Dropping
  // them turned every revalidation into a full board render — the opposite of
  // what the ETag is for, and exactly what a scraper wants.
  const fwdHeaders = [
    "authorization",
    "content-type",
    "x-requested-with",
    "x-forwarded-for",
    "if-none-match",
    "if-modified-since",
  ];
  const headers = new Headers();
  for (const name of fwdHeaders) {
    const v = request.headers.get(name);
    if (v) headers.set(name, v);
  }

  const init: RequestInit = { method: request.method, headers };
  if (request.method !== "GET" && request.method !== "HEAD") {
    init.body = await request.arrayBuffer();
  }

  const upstream = await fetch(dest, init);

  const outHeaders = new Headers();
  const ct = upstream.headers.get("content-type");
  if (ct) outHeaders.set("content-type", ct);
  const sc = upstream.headers.get("set-cookie");
  if (sc) outHeaders.set("set-cookie", sc);
  // Caching is the backend's call: it owns the board snapshot and its ETag
  // (D59) and marks avatars private (D75). Without these the proxy's own
  // defaults applied and every board poll paid for a fresh render.
  //
  // retry-after is forwarded for the rate-limited doors (R1.10/D111): the
  // sign-in form quotes those seconds back to the reader, and a proxy that
  // dropped the header would leave every throttled attempt guessing.
  for (const name of ["etag", "cache-control", "last-modified", "vary", "retry-after"]) {
    const v = upstream.headers.get(name);
    if (v) outHeaders.set(name, v);
  }

  return new NextResponse(await upstream.arrayBuffer(), {
    status: upstream.status,
    headers: outHeaders,
  });
}

export async function GET(request: Request, ctx: Ctx) {
  const { path } = await ctx.params;
  return proxy(request, path);
}

export async function POST(request: Request, ctx: Ctx) {
  const { path } = await ctx.params;
  return proxy(request, path);
}

export async function PUT(request: Request, ctx: Ctx) {
  const { path } = await ctx.params;
  return proxy(request, path);
}

export async function PATCH(request: Request, ctx: Ctx) {
  const { path } = await ctx.params;
  return proxy(request, path);
}

export async function DELETE(request: Request, ctx: Ctx) {
  const { path } = await ctx.params;
  return proxy(request, path);
}

export async function OPTIONS(request: Request, ctx: Ctx) {
  const { path } = await ctx.params;
  return proxy(request, path);
}
