// R2.11/D114 — the club's clock is WIB (Bogor, UTC+7, no daylight saving).
//
// Timestamps cross the wire as instants (ISO 8601 in UTC), which is right: an
// instant is unambiguous. What was wrong was the browser reading and writing
// them in the *device's* zone. A member abroad saw a different hour from the
// one the club announced, and an admin whose laptop was still on another zone
// created events at the wrong instant — which also moved the late-mark window,
// because the server's rules are WIB.
//
// So every conversion to and from a person's wall clock goes through here, in
// one zone, whatever the device thinks its timezone is.

export const CLUB_ZONE = "Asia/Jakarta";
// WIB is a fixed +07:00 — no DST, ever — so a literal offset is exact and does
// not depend on the runtime carrying tzdata for a named zone.
const CLUB_OFFSET = "+07:00";

// The value a person types ("2026-11-13T18:00") means 18:00 in Bogor.
export function clubInputToISO(value: string): string {
  const trimmed = value.trim();
  // A datetime-local value has no offset; give it the club's. Anything that
  // already carries a zone is left to the platform's parser.
  const bare = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(:\d{2})?$/.test(trimmed);
  const d = new Date(bare ? `${trimmed}${CLUB_OFFSET}` : trimmed);
  return Number.isNaN(d.getTime()) ? "" : d.toISOString();
}

// A date-only value ("2026-11-13") from a date input is midnight in Bogor.
export function clubDateToISO(value: string, endOfDay = false): string {
  return clubInputToISO(`${value}T${endOfDay ? "23:59" : "00:00"}`);
}

// The reverse: an ISO instant back into the string a datetime-local input
// shows, in club time, so editing an event shows the hour it was created with.
export function isoToClubInput(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const parts = new Intl.DateTimeFormat("en-GB", {
    timeZone: CLUB_ZONE,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    // h23, explicitly: some engines render midnight as "24:00" in the default
    // 24-hour cycle, and "2026-11-14T24:00" is not a datetime-local value.
    hourCycle: "h23",
  }).formatToParts(d);
  const at = (type: string) => parts.find((p) => p.type === type)?.value ?? "";
  return `${at("year")}-${at("month")}-${at("day")}T${at("hour")}:${at("minute")}`;
}
