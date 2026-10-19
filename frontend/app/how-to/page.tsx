import type { Metadata } from "next";
import { Navbar } from "@/components/navbar";
import { HowTo } from "@/components/how-to";

// R12/D71 — the new-player guide. Public on purpose: it is the instruction
// sheet for entering the club, so it has to be readable before someone has an
// account. The content is a client component so it follows the language
// toggle (D80); this page keeps the metadata.

export const metadata: Metadata = {
  title: "How to play — Beytenzorg",
  description:
    "Create an account, register for an event, check in at the desk and see how Rank Points work.",
};

export default function HowToPage() {
  return (
    <>
      <Navbar />
      <HowTo />
    </>
  );
}
