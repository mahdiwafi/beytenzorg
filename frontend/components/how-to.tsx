"use client";

// The new-player guide (R12/D71/D80). Split from the server page so the static
// content can follow the language toggle; the page above keeps the metadata.

import Link from "next/link";
import { useT } from "@/lib/i18n";

type Step = {
  n: string;
  title: string;
  body: string;
  link?: { href: string; label: string };
};

const STEPS: Step[] = [
  {
    n: "01",
    title: "Create your account",
    body: "Sign up with an email and password. Pick a username — it is the name the bracket and the leaderboard will show for you.",
    link: { href: "/register", label: "Create an account" },
  },
  {
    n: "02",
    title: "Join an event",
    body: "Open Events, or tap the join link or QR the organizer shares. The event's entry fee, if any, is paid at the desk — by QR or cash — when you check in. Your deck details are optional and can be filled in later.",
    link: { href: "/events", label: "Browse events" },
  },
  {
    n: "03",
    title: "Check in at the desk",
    body: "At the venue, open Registrations and show your desk QR. The desk scans it to verify you — or to mark you arriving late — and adds you to the event's Challonge bracket when it is linked. Your QR works without a deck.",
    link: { href: "/me/registrations", label: "Open my registrations" },
  },
  {
    n: "04",
    title: "Play your matches",
    body: "The event starts with a round-robin group stage, then a top cut for the qualifiers. Each game is first to 4 points. Results are recorded in the event's Challonge bracket as you play — the app syncs the finished bracket, so there is nothing to submit here.",
  },
  {
    n: "05",
    title: "Get your Rank Points",
    body: "When the bracket is finished and an admin syncs it, every played match becomes Rank Points, except a scoreless no-show. Your RP appears after 5 rated matches, tagged Provisional. The board's Everyone view places you alongside the whole field, clearly marked; Ranked only is the official board, and you join it at 15.",
  },
  {
    n: "06",
    title: "Follow your season",
    body: "Me shows your RP, win %, band and trend. Match history lists every game with its score and ±RP, newest first. Open any player on the board to see their card and history.",
    link: { href: "/me", label: "Open my profile" },
  },
];

const FAQ = [
  {
    q: "Why is my RP still hidden?",
    a: "Rank Points appear after 5 rated matches. Until then your profile shows how many games are left. RP also only moves once a finished bracket has been synced by an admin.",
  },
  {
    q: "Why does my card say Provisional?",
    a: "After 5 rated matches your RP is shown, but you are not officially ranked yet. A short run is still too noisy to compare with a full season, so the board marks you Provisional in its Everyone view — you can still see where you place against the field. Ranked only is the official board: at 15 rated matches the tag clears and you appear there too.",
  },
  {
    q: "Why is a 0–0 match missing?",
    a: "A scoreless result is treated as a no-show — someone left early or never came — so it is left out of Rank Points. A played match against someone who later left still counts.",
  },
  {
    q: "Do I have to fill in my deck?",
    a: "No. The deck list and photo are optional. Your registration and desk QR work without them, and you can add or change a deck until the desk verifies you at the event.",
  },
  {
    q: "How does the score affect my RP?",
    a: "A win is worth more when your opponent is rated above you, and a decisive 4–0 moves a little more than a close 4–3. Both players’ ratings move by the same amount in opposite directions.",
  },
  {
    q: "In what order are matches scored?",
    a: "Backwards. A sync grades the last game played first and works back to the first, by the time the bracket recorded each result — so an early game is measured against the rating your opponent finished the event with.",
  },
  {
    q: "How do I get into the bracket?",
    a: "Register on the Events page, then check in at the desk on tournament day. Verifying you at the desk adds you to the event's Challonge bracket — or, if no bracket is linked yet, the event's sync adds you once one is.",
  },
  {
    q: "I forgot my password.",
    a: "Use Forgot password on the sign-in page. An admin will issue you a one-time temporary password, which you can replace from Account after signing in.",
  },
  {
    q: "Can my RP drop to zero?",
    a: "No. RP has a floor of 1000, so no losing run can take you below it. There is no ceiling — the season reset is what keeps the numbers in check, not a cap.",
  },
  {
    q: "What are the bands?",
    a: "Ranked players are grouped into Top 20%, Top 60% and Participant by Rank Points. The board always shows where you stand this season.",
  },
];

export function HowTo() {
  const { t } = useT();
  return (
    <main className="page-wrap guide">
      <header className="guide-head rise">
        <p className="eyebrow">
          <span className="pulse" />
          {t("New player guide")}
        </p>
        <h1>{t("How to play")}</h1>
        <p className="guide-sub">
          {t("Everything from your first account to your first Rank Points, in the order it happens on a tournament day.")}
        </p>
      </header>

      <ol className="guide-steps">
        {STEPS.map((s) => (
          <li key={s.n} className="card guide-step">
            <span className="guide-step__n">{s.n}</span>
            <div className="guide-step__body">
              <h2 className="card-title">{t(s.title)}</h2>
              <p>{t(s.body)}</p>
              {s.link && (
                <Link className="link" href={s.link.href}>
                  {t(s.link.label)} →
                </Link>
              )}
            </div>
          </li>
        ))}
      </ol>

      <section id="ratings" className="guide-section" style={{ scrollMarginTop: 90 }}>
        <div className="section-head">
          <h2 className="h2">{t("How Rank Points are scored")}</h2>
        </div>
        <div className="panel guide-rp">
          <p className="guide-rp__lead">
            {t("Everyone begins a season at {rp} RP. Every rated match compares you with your opponent and moves both ratings by the same amount, in opposite directions — one player’s gain is the other’s loss.", {
              rp: "1200",
            })}
          </p>

          <div className="guide-rp-grid">
            <div>
              <h3>{t("Who you beat")}</h3>
              <p>
                {t("A player 200 points above you is roughly a 76% favourite. Beating them earns more than beating someone below you; losing to them costs less.")}
              </p>
            </div>
            <div>
              <h3>{t("By the score difference")}</h3>
              <p>
                {t("It is the difference between the two scores that matters, not the score itself. Matches are first to 4, so the loser never scores more than 3; a multi-point finish can take the winner to 5 or 6 — so 6–3, 5–2 and 4–1 are all a three-point win.")}
              </p>
              <ul className="guide-margins">
                <li>
                  <span>
                    {t("1 point")}
                    <small>4–3</small>
                  </span>
                  <b>×0.625</b>
                </li>
                <li>
                  <span>
                    {t("2 points")}
                    <small>4–2 · 5–3</small>
                  </span>
                  <b>×0.75</b>
                </li>
                <li>
                  <span>
                    {t("3 points")}
                    <small>4–1 · 5–2 · 6–3</small>
                  </span>
                  <b>×0.875</b>
                </li>
                <li>
                  <span>
                    {t("4+ points")}
                    <small>4–0 · 5–0 · 5–1 · 6–0 · 6–1 · 6–2</small>
                  </span>
                  <b>×1</b>
                </li>
              </ul>
            </div>
            <div>
              <h3>{t("What counts")}</h3>
              <p>
                {t("Both players move together, so a match is zero-sum. A scoreless 0–0 is a no-show and is not rated. A match against someone without an account still counts, with them treated as a 1200-rated guest. RP can never fall below 1000 — a bad run is capped at the floor — and there is no ceiling.")}
              </p>
            </div>
          </div>

          <div className="guide-order">
            <p className="kicker">{t("Graded in reverse")}</p>
            <p>
              {t("When an event is synced, its matches are scored backwards: the last game played is graded first, then the one before it, all the way back to the first game of the event — by the time the bracket recorded each result. (The top cut is graded before the group stage for the same reason.) An early opponent is therefore measured against the rating they had after all their later games — the rating they finished the event with. Beat someone in the group stage who then went on a deep run, and that win is scored against the stronger player they became.")}
            </p>
          </div>

          <div className="guide-example">
            <p className="kicker">{t("A worked example")}</p>
            <p>
              {t("Two players at 1200. A 4–0 win moves the winner to 1212 and the loser to 1188. A 4–3 win moves them to 1207.5 and 1192.5, shown as 1208 / 1193 — the history’s ±RP reads +8 / −7 because each displayed rating is rounded on its own. The same rule reads a 6–3 as three points — the same margin as 4–1, and the same RP swing.")}
            </p>
          </div>

          <p className="guide-rp__note">
            {t("The engine uses a constant K of 24, so a first game is scored exactly like a fiftieth. Your first 5 rated matches reveal your RP and place you in the board’s Everyone view, marked Provisional; your first 15 put you on the official Ranked only board.")}
          </p>
        </div>
      </section>

      <section className="guide-section">
        <div className="section-head">
          <h2 className="h2">{t("Quick answers")}</h2>
        </div>
        <div className="panel guide-faq">
          {FAQ.map((f) => (
            <details key={f.q}>
              <summary>{t(f.q)}</summary>
              <p>{t(f.a)}</p>
            </details>
          ))}
        </div>
      </section>

      <section className="guide-cta">
        <div>
          <h2>{t("Ready for your first match?")}</h2>
          <p>{t("Make an account, join an event, and bring your QR to the desk.")}</p>
        </div>
        <div className="row" style={{ gap: 10 }}>
          <Link className="btn btn--primary" href="/register">
            {t("Create an account")}
          </Link>
          <Link className="btn btn--ghost" href="/">
            {t("See the leaderboard")}
          </Link>
        </div>
      </section>
    </main>
  );
}
