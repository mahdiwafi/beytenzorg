import { redirect } from "next/navigation";

// D63: the board is the site root. This URL was the board's home before that, so
// it keeps working as a redirect rather than 404ing on a link already written
// down somewhere.
export default function LeaderboardRedirect() {
  redirect("/");
}
