import type { Metadata } from "next";
import Link from "next/link";
import { Navbar } from "@/components/navbar";

// The new-player guide (R12/D71). Public on purpose: it is the instruction
// sheet for entering the club, so it has to be readable before someone has an
// account. It carries no player data — the board is still the only page that
// shows anyone else's numbers.

export const metadata: Metadata = {
  title: "How to play — Beytenzorg",
  description:
    "Create an account, register for an event, check in at the desk and see how Rank Points work.",
};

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
    body: "Sign up with an email and password, or with Google. Pick a username — it is the name the bracket and the leaderboard will show for you.",
    link: { href: "/register", label: "Create an account" },
  },
  {
    n: "02",
    title: "Join an event",
    body: "Open Events, or tap the join link or QR the organizer shares. Registration is free. Your deck details are optional and can be filled in later.",
    link: { href: "/events", label: "Browse events" },
  },
  {
    n: "03",
    title: "Check in at the desk",
    body: "At the venue, open Registrations and show your desk QR. The admin scans it to verify you — or to mark you arriving late — and pushes you into the bracket. Your QR works without a deck.",
    link: { href: "/me/registrations", label: "Open my registrations" },
  },
  {
    n: "04",
    title: "Play your matches",
    body: "The event starts with a round-robin group stage, then a top cut for the qualifiers. Each game is first to 4 rounds. Tell the admin the final score — the bracket keeps it.",
  },
  {
    n: "05",
    title: "Get your Rank Points",
    body: "When the bracket is finished and an admin syncs it, every played match becomes Rank Points. Your RP appears after 5 rated matches, tagged Provisional. The board's Everyone view places you alongside the whole field, clearly marked; Ranked only is the official board, and you join it at 15.",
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
    a: "Between 5 and 15 rated matches your RP is shown, but you are not officially ranked yet. A short run is still too noisy to compare with a full season, so the board marks you Provisional in its Everyone view — you can still see where you place against the field. Ranked only is the official board: at 15 rated matches the tag clears and you appear there too.",
  },
  {
    q: "Why is a 0–0 match missing?",
    a: "A scoreless result is treated as a no-show — someone left early or never came — so it is left out of Rank Points. A played match against someone who later left still counts.",
  },
  {
    q: "Do I have to fill in my deck?",
    a: "No. The deck list and photo are optional. Your registration and desk QR work without them, and you can add a deck whenever you want.",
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
    a: "Register on the Events page, then check in at the desk on tournament day. The admin builds the bracket from the players who checked in.",
  },
  {
    q: "I forgot my password.",
    a: "Use Forgot password on the sign-in page. An admin will issue a one-time temporary password, which you can replace from Account after signing in.",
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

export default function HowToPage() {
  return (
    <>
      <Navbar />
      <main className="page-wrap guide">
        <header className="guide-head rise">
          <p className="eyebrow">
            <span className="pulse" />
            New player guide
          </p>
          <h1>How to play</h1>
          <p className="guide-sub">
            Everything from your first account to your first Rank Points, in the
            order it happens on a tournament day.
          </p>
        </header>

        <ol className="guide-steps">
          {STEPS.map((s) => (
            <li key={s.n} className="card guide-step">
              <span className="guide-step__n">{s.n}</span>
              <div className="guide-step__body">
                <h2 className="card-title">{s.title}</h2>
                <p>{s.body}</p>
                {s.link && (
                  <Link className="link" href={s.link.href}>
                    {s.link.label} →
                  </Link>
                )}
              </div>
            </li>
          ))}
        </ol>

        <section className="guide-section">
          <div className="section-head">
            <h2 className="h2">How Rank Points are scored</h2>
          </div>
          <div className="panel guide-rp">
            <p className="guide-rp__lead">
              Everyone begins a season at <b>1200 RP</b>. Every rated match
              compares you with your opponent and moves both ratings by the same
              amount, in opposite directions — one player’s gain is the other’s
              loss.
            </p>

            <div className="guide-rp-grid">
              <div>
                <h3>Who you beat</h3>
                <p>
                  A player 200 points above you is roughly a 76% favourite. Beating
                  them earns more than beating someone below you; losing to them
                  costs less.
                </p>
              </div>
              <div>
                <h3>By the score difference</h3>
                <p>
                  It is the <b>difference</b> between the two scores that matters,
                  not the score itself. Matches are first to 4, but an extreme
                  finish can take the winner to 5 or 6 — so 6–3, 5–2 and 4–1 are
                  all a three-point win.
                </p>
                <ul className="guide-margins">
                  <li>
                    <span>
                      1 point
                      <small>4–3 · 5–4 · 6–5</small>
                    </span>
                    <b>×0.625</b>
                  </li>
                  <li>
                    <span>
                      2 points
                      <small>4–2 · 5–3 · 6–4</small>
                    </span>
                    <b>×0.75</b>
                  </li>
                  <li>
                    <span>
                      3 points
                      <small>4–1 · 5–2 · 6–3</small>
                    </span>
                    <b>×0.875</b>
                  </li>
                  <li>
                    <span>
                      4+ points
                      <small>4–0 · 5–1 · 6–2 · 6–0</small>
                    </span>
                    <b>×1</b>
                  </li>
                </ul>
              </div>
              <div>
                <h3>What counts</h3>
                <p>
                  Both players move together, so a match is zero-sum. A scoreless
                  0–0 is a no-show and is not rated. A match against someone
                  without an account still counts, with them treated as a
                  1200-rated guest. RP can never fall below <b>1000</b> — a bad
                  run is capped at the floor — and there is no ceiling.
                </p>
              </div>
            </div>

            <div className="guide-order">
              <p className="kicker">Graded in reverse</p>
              <p>
                When an event is synced, its matches are scored <b>backwards</b>:
                the <b>last game played is graded first</b>, then the one before
                it, all the way back to the <b>first game of the event</b> — by
                the time the bracket recorded each result. (The top cut is graded
                before the group stage for the same reason.) An early opponent is
                therefore measured against the rating they had <i>after</i> all
                their later games — the rating they finished the event with.
                Beat someone in the group stage who then went on a deep run, and
                that win is scored against the stronger player they became.
              </p>
            </div>

            <div className="guide-example">
              <p className="kicker">A worked example</p>
              <p>
                Two players at 1200. A <b>4–0</b> win moves the winner to{" "}
                <b>1212</b> and the loser to <b>1188</b>. A <b>4–3</b> win moves
                them to <b>1207.5</b> and <b>1192.5</b>, shown as{" "}
                <b>1208</b> / <b>1193</b> — the history’s ±RP reads{" "}
                <b>+8</b> / <b>−7</b> because each displayed rating is rounded on
                its own. The same rule reads a <b>6–3</b> as three points — the
                same margin as <b>4–1</b>, and the same RP swing.
              </p>
            </div>

            <p className="guide-rp__note">
              The engine uses a constant K of 24, so a first game is scored
              exactly like a fiftieth. Your first 5 rated matches reveal your
              RP and place you in the board&apos;s Everyone view, marked{' '}
              <b>Provisional</b>; your first 15 put you on the official Ranked
              only board.
            </p>
          </div>
        </section>

        <section className="guide-section">
          <div className="section-head">
            <h2 className="h2">Quick answers</h2>
          </div>
          <div className="panel guide-faq">
            {FAQ.map((f) => (
              <details key={f.q}>
                <summary>{f.q}</summary>
                <p>{f.a}</p>
              </details>
            ))}
          </div>
        </section>

        <section className="guide-cta">
          <div>
            <h2>Ready for your first match?</h2>
            <p>Make an account, join an event, and bring your QR to the desk.</p>
          </div>
          <div className="row" style={{ gap: 10 }}>
            <Link className="btn btn--primary" href="/register">
              Create an account
            </Link>
            <Link className="btn btn--ghost" href="/">
              See the leaderboard
            </Link>
          </div>
        </section>
      </main>
    </>
  );
}
