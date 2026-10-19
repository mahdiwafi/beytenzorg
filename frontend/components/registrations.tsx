"use client";

// Your registrations and their desk cards (R4/R5) — the player-side twin of the
// desk page. The card itself lives in components/bey.tsx (it draws the QR and
// uploads the deck photo); this is only the list around it, and it is loaded on
// demand, so a visitor who never opens this page never downloads the renderer.

import dynamic from "next/dynamic";
import { RegistrationView } from "@/lib/api";
import { useT } from "@/lib/i18n";
import { stagger } from "@/lib/ui";

const ParticipantBeyCard = dynamic(
  () => import("@/components/bey").then((m) => m.ParticipantBeyCard),
  { ssr: false },
);

export function MyPanel(props: {
  registrations: RegistrationView[];
  token: string;
  onChanged: () => Promise<void>;
}) {
  const { t } = useT();
  if (props.registrations.length === 0) {
    return (
      <section>
        <h2 className="h2" style={{ marginBottom: 12 }}>{t("My registrations")}</h2>
        <p className="empty">{t("You haven't registered for any event yet.")}</p>
      </section>
    );
  }
  return (
    <section>
      <h2 className="h2" style={{ marginBottom: 12 }}>{t("My registrations")}</h2>
      <div className="card-grid">
        {props.registrations.map((r, idx) => (
          <ParticipantBeyCard
            key={r.id}
            reg={r}
            token={props.token}
            onChanged={props.onChanged}
            style={stagger(idx)}
          />
        ))}
      </div>
    </section>
  );
}
