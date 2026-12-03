// Presentation helpers for the signed-in screens (events, registrations,
// admin, the desk) and the QR cards.
//
// Pure and dependency-free, so importing one costs nothing: the status maps
// used to live in two files with two different spellings of the same four
// states, and the date and price formatters in a third.

import { CLUB_ZONE } from "@/lib/club-time";

import type { CSSProperties } from "react";

// Every status the app shows, an event's and a registration's alike — the two
// sets are disjoint, so one map can carry both (R2.2/R3.4).
export const STATUS_LABEL: Record<string, string> = {
  draft: "Draft",
  open: "Open",
  closed: "Closed",
  completed: "Completed",
  registered: "Registered",
  submitted: "Deck submitted",
  confirmed: "Confirmed",
  added_to_bracket: "In bracket",
  cancelled: "Cancelled",
};

export const STATUS_COLOR: Record<string, string> = {
  draft: "#5c614c",
  open: "#8ac541",
  closed: "#bdd631",
  completed: "#d8ea6e",
  registered: "#6b7060",
  submitted: "#ffb020",
  confirmed: "#8ac541",
  added_to_bracket: "#bdd631",
  cancelled: "#ff4d5e",
};

// An unknown status is shown as itself rather than hidden — a state the client
// does not know about is the one worth seeing.
export function statusLabel(status: string): string {
  return STATUS_LABEL[status] ?? status;
}

export function statusColor(status: string): string {
  return STATUS_COLOR[status] ?? "#6b7060";
}

// "21 Oct 2026, 09.00 WIB" — medium date, in the club's own time. The caller
// passes the app's locale tag (D80) so the date follows the language toggle,
// and the zone (R2.11/D114) so it does not follow the device: an event at 18:00
// in Bogor is 18:00 WIB for everybody, labelled.
export function fmtDateTime(iso: string, locale?: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  return `${d.toLocaleString(locale, {
    dateStyle: "medium",
    timeStyle: "short",
    timeZone: CLUB_ZONE,
  })} WIB`;
}

// Rupiah, because every price the league charges is in rupiah (R2.2).
export function fmtPrice(n: number): string {
  return "Rp " + n.toLocaleString("id-ID");
}

// Staggered entrance: `--i` feeds the `.rise` animation delay.
export function stagger(i: number): CSSProperties {
  return { "--i": i } as CSSProperties;
}

// Status-pill colour arrives as the `--dot` custom property.
export function dot(color: string): CSSProperties {
  return { "--dot": color } as CSSProperties;
}
