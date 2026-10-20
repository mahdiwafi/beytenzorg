"use client";

// /admin/accounts — the account switchboard (R1.6/R1.8) on its own page.
//
// It used to be the third card of the admin grid, which left it ~420px wide on
// a desktop and narrower still on a phone — not enough for an account's name,
// counts and three action buttons. A page of its own gives the list the full
// column, and the admin grid keeps the two forms that belong together.
//
// The role is enforced here as everywhere: a participant who types the URL is
// sent to their own profile, and the API refuses them regardless (R1.5).

import { useEffect } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { Navbar } from "@/components/navbar";
import { UsersCard } from "@/components/admin";
import { useT } from "@/lib/i18n";
import { useRequireAuth } from "@/lib/session";

export default function ManageAccountsPage() {
  const { token, account, ready } = useRequireAuth();
  const { t } = useT();
  const router = useRouter();
  const isAdmin = account?.role === "admin";

  // D87 — the account switchboard is superadmin-only; desk staff belong on
  // /admin, where their registration tools live.
  useEffect(() => {
    if (ready && token && account && !isAdmin) {
      router.replace(account.role === "staff" ? "/admin" : "/me");
    }
  }, [ready, token, account, isAdmin, router]);

  return (
    <>
      <Navbar />
      <main className="app">
        <div className="stack">
          <div className="section-head">
            <h1 className="h1">{t("Manage accounts")}</h1>
            <Link className="btn btn--ghost btn--sm" href="/admin">{t("← Admin tools")}</Link>
          </div>
          {token && account && isAdmin ? (
            <UsersCard token={token} />
          ) : (
            <p className="faint">{t("Signing you in…")}</p>
          )}
        </div>
      </main>
    </>
  );
}
