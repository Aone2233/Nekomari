import { createRoot } from "react-dom/client";
import { I18nextProvider } from "react-i18next";
import { Theme } from "@radix-ui/themes";
import SiteSettings from "../src/pages/admin/settings/site";
import { Toaster } from "../src/components/ui/sonner";
import { AccountContext } from "../src/contexts/AccountContext";
import i18n, { initI18n, ensureLanguage } from "../src/i18n/config";
import "@radix-ui/themes/styles.css";
import "../src/global.css";

/** Mounted site settings. The downloads the page opens and the uploads it starts are recorded. */

const twoFactor = new URLSearchParams(location.search).get("twoFactor") === "1";
await initI18n();
await ensureLanguage("en");
await i18n.changeLanguage("en");

const opened: string[] = [];
const uploads: { path: string; code: string | null }[] = [];
Object.assign(window, { __opened: opened, __uploads: uploads });

window.open = (url) => {
  opened.push(String(url));
  return null;
};
const nativeFetch = window.fetch.bind(window);
window.fetch = async (input, init) => {
  const { pathname } = new URL(String(input), location.href);
  const answer = (status: number, body: unknown) =>
    new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
  if (pathname === "/api/admin/settings") {
    return answer(200, { status: "success", message: "", data: { sitename: "fixture" } });
  }
  if (pathname.startsWith("/api/admin/upload/")) {
    uploads.push({ path: pathname, code: new Headers(init?.headers).get("X-2FA-Code") });
    return answer(400, { status: "error", message: "refused by the fixture" });
  }
  return nativeFetch(input, init);
};

const account = {
  logged_in: true, username: "signed-in", uuid: "00000000-0000-4000-9000-00000000000a",
  sso_id: "", sso_type: "", "2fa_enabled": twoFactor, role: "admin" as const,
};

createRoot(document.getElementById("root")!).render(
  <I18nextProvider i18n={i18n}>
    <Theme>
      <AccountContext.Provider value={{ account, loading: false, error: null, refresh: () => {} }}>
        <SiteSettings />
        <Toaster />
      </AccountContext.Provider>
    </Theme>
  </I18nextProvider>,
);
