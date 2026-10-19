"use client";

import { useEffect, useState, type CSSProperties } from "react";
import { avatarPalette, initials } from "@/lib/avatar";
import { useSession } from "@/lib/session";

// A player's face. The ring around it carries the rank medal on the podium and
// the board (`.ring--gold` etc.), and the avatar inside is the real image when
// there is one, otherwise the player's initials on their derived colour.
//
// D75: the image is login-only. `GET /api/users/{id}/avatar` needs a bearer
// token, and an <img> tag cannot send one, so a signed-in visitor's browser
// fetches the bytes itself and shows a blob URL. A signed-out visitor makes no
// request at all and sees the initials — the public board still shows a face,
// just not the uploaded one.
//
// The board draws the same player in more than one place (podium, band row,
// pinned own row), so blob URLs are memoised for the page load: one request per
// player, not one per slot. Only successful images are cached; a 404 or a
// network failure falls back to initials and is retried on the next mount.
const blobs = new Map<string, string>();
const pending = new Map<string, Promise<string | null>>();

function loadAvatar(key: string, src: string, token: string): Promise<string | null> {
  const cached = blobs.get(key);
  if (cached) return Promise.resolve(cached);
  const inFlight = pending.get(key);
  if (inFlight) return inFlight;
  const p = fetch(src, { headers: { Authorization: `Bearer ${token}` } })
    .then(async (res) => {
      if (!res.ok) return null;
      const url = URL.createObjectURL(await res.blob());
      blobs.set(key, url);
      return url;
    })
    .catch(() => null)
    .finally(() => pending.delete(key));
  pending.set(key, p);
  return p;
}

export function Avatar(props: {
  name: string;
  src?: string | null;
  size?: number;
  ring?: "gold" | "silver" | "bronze";
  medal?: string | number;
}) {
  const { name, src, size = 48, ring, medal } = props;
  const { token } = useSession();
  // The resolved blob, tagged with the image it belongs to. Deriving the shown
  // URL from the key (rather than resetting it in an effect) means a changed
  // `src` — the profile page bumps it after an upload — never shows the old
  // face for a frame.
  const [result, setResult] = useState<{ key: string; url: string | null } | null>(null);
  const key = src && token ? `${token}\n${src}` : null;

  // The server, and the first client render before hydration, have no token:
  // both draw the initials, which keeps hydration clean.
  useEffect(() => {
    if (!src || !token) return;
    const request = `${token}\n${src}`;
    if (blobs.has(request)) return;
    let live = true;
    loadAvatar(request, src, token).then((url) => {
      if (live) setResult({ key: request, url });
    });
    return () => {
      live = false;
    };
  }, [src, token]);

  const url = key ? blobs.get(key) ?? (result?.key === key ? result.url : null) : null;

  const { a, b } = avatarPalette(name);
  return (
    <span
      className={ring ? `ring ring--${ring}` : "ring"}
      style={{ "--sz": `${size}px` } as CSSProperties}
    >
      <span className="avatar" style={{ "--a": a, "--b": b } as CSSProperties}>
        {url ? (
          // eslint-disable-next-line @next/next/no-img-element
          <img src={url} alt="" />
        ) : (
          initials(name)
        )}
      </span>
      {medal != null && <span className="medal">{medal}</span>}
    </span>
  );
}
