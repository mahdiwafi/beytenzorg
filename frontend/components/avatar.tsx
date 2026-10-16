import type { CSSProperties } from "react";
import { avatarPalette, initials } from "@/lib/avatar";

// A player's face. The ring around it carries the rank medal on the podium and
// the board (`.ring--gold` etc.), and the avatar inside is the real image when
// there is one — R11 serves it from `/api/users/{id}/avatar` — otherwise the
// player's initials on their derived colour.
export function Avatar(props: {
  name: string;
  src?: string | null;
  size?: number;
  ring?: "gold" | "silver" | "bronze";
  medal?: string | number;
}) {
  const { name, src, size = 48, ring, medal } = props;
  const { a, b } = avatarPalette(name);
  return (
    <span
      className={ring ? `ring ring--${ring}` : "ring"}
      style={{ "--sz": `${size}px` } as CSSProperties}
    >
      <span className="avatar" style={{ "--a": a, "--b": b } as CSSProperties}>
        {src ? (
          // eslint-disable-next-line @next/next/no-img-element
          <img src={src} alt="" loading="lazy" />
        ) : (
          initials(name)
        )}
      </span>
      {medal != null && <span className="medal">{medal}</span>}
    </span>
  );
}
