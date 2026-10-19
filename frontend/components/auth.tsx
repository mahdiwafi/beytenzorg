"use client";

// The sign-in, sign-up and reset screens share one shape (the mockups in
// frontend/public): the brand panel on the left, the form on the right — and on
// a phone the panel collapses to a slim banner above the form, so the field
// somebody came for is the first thing on screen. People sign up at the venue,
// on a phone, in a queue (D63).

import { CSSProperties, ReactNode, useEffect, useState } from "react";
import Link from "next/link";
import { leaderboard, LeaderboardPlayer } from "@/lib/api";
import { Avatar } from "@/components/avatar";
import { localeTag, useT } from "@/lib/i18n";

export function AuthLayout(props: {
  title: ReactNode;
  sub?: string;
  asideTitle: ReactNode;
  asideSub?: string;
  /** Optional numbered list for the brand panel (sign-up's three steps). */
  steps?: [string, string][];
  children: ReactNode;
  /** The right-hand column only, on screens that have no brand panel. */
  solo?: boolean;
  foot?: ReactNode;
}) {
  const { t } = useT();
  if (props.solo) {
    return (
      <main className="auth-panel">
        <div className="auth-form auth-form--solo rise">
          <div className="row" style={{ justifyContent: "center" }}>
            <Link href="/">
              {/* eslint-disable-next-line @next/next/no-img-element */}
              <img
                src="/btz-badge.png"
                alt="Beytenzorg"
                width={52}
                height={52}
                style={{ filter: "drop-shadow(0 0 16px rgba(189,214,49,.45))" }}
              />
            </Link>
          </div>
          <h1 className="h2" style={{ textAlign: "center" }}>
            {props.title}
          </h1>
          {props.sub && (
            <p className="muted" style={{ textAlign: "center", fontSize: 13.5, marginTop: -4 }}>
              {props.sub}
            </p>
          )}
          {props.children}
        </div>
      </main>
    );
  }

  return (
    <div className="auth-split">
      <aside className="auth-aside">
        <div className="aside-head">
          <Link className="aside-logo" href="/">
            {/* eslint-disable-next-line @next/next/no-img-element */}
            <img src="/btz-badge.png" alt="" />
            <span>Beytenzorg</span>
          </Link>
          <h1 className="aside-title">{props.asideTitle}</h1>
          {props.asideSub && <p className="aside-sub">{props.asideSub}</p>}
        </div>

        {props.steps ? <AuthSteps steps={props.steps} /> : <TopThree />}

        <p className="faint auth-footnote" style={{ fontSize: 12 }}>
          {t("Beyblade X · Rank Points reset each season")}
        </p>
      </aside>

      <main className="auth-panel">
        <div className="auth-form rise" style={{ animationDelay: "40ms" }}>
          <h1 className="h2">{props.title}</h1>
          {props.sub && (
            <p className="muted" style={{ fontSize: 13.5, marginTop: -6 }}>
              {props.sub}
            </p>
          )}
          {props.children}
          {props.foot && (
            <p className="faint" style={{ textAlign: "center", fontSize: 12.5 }}>
              {props.foot}
            </p>
          )}
        </div>
      </main>
    </div>
  );
}

function AuthSteps({ steps }: { steps: [string, string][] }) {
  return (
    <ol className="stack auth-steps" style={{ listStyle: "none", gap: 14 }}>
      {steps.map(([head, body], i) => (
        <li
          className="row rise"
          key={head}
          style={stepStyle(i)}
        >
          <span className="mini-av" style={stepBadgeStyle}>
            {i + 1}
          </span>
          <span>
            <b>{head}</b>
            <br />
            <span className="muted" style={{ fontSize: 13 }}>
              {body}
            </span>
          </span>
        </li>
      ))}
    </ol>
  );
}

// The numbered badge and the stagger are the only two places the steps need
// inline values, so they live here rather than in a style prop per item.
const stepBadgeStyle = { "--a": "#dcec74", "--b": "#8ac541", width: 30, height: 30, fontSize: 12 } as CSSProperties;

function stepStyle(i: number): CSSProperties {
  return { gap: 14, alignItems: "flex-start", "--d": `${150 + i * 70}ms` } as CSSProperties;
}

// The top of the board, live — the same three names the visitor just saw, so the
// sign-up screen belongs to the app rather than floating beside it. Nothing is
// invented here: if the board cannot be read, the panel simply shows nothing.
function TopThree() {
  const { locale, t } = useT();
  const [players, setPlayers] = useState<LeaderboardPlayer[] | null>(null);
  const [season, setSeason] = useState("");

  useEffect(() => {
    let alive = true;
    leaderboard()
      .then((b) => {
        if (!alive) return;
        setSeason(b.season?.name ?? "");
        setPlayers(b.bands.flatMap((band) => band.players).slice(0, 3));
      })
      .catch(() => {
        /* no board yet — the aside is decoration, not information */
      });
    return () => {
      alive = false;
    };
  }, []);

  if (!players || players.length === 0) return null;

  return (
    <div className="mini rise" style={{ animationDelay: "120ms" }}>
      <div className="mini-head">
        <span className="kicker">{season || t("This season")}</span>
        <span className="chip chip--lime">{t("Top 3")}</span>
      </div>
      {players.map((p) => (
        <div className="mini-row" key={p.user_id}>
          <span className="mini-rk">{p.rank}</span>
          <span className="mini-who">
            <Avatar name={p.username} size={24} />
            <span>{p.username}</span>
          </span>
          <span className="mini-pts">{p.rating.toLocaleString(localeTag(locale))}</span>
        </div>
      ))}
    </div>
  );
}

// One field, with the label above it — every auth field looks like this.
export function Field(props: {
  label: string;
  hint?: ReactNode;
  children: ReactNode;
}) {
  return (
    <label className="field">
      {props.label}
      {props.children}
      {props.hint}
    </label>
  );
}
