import { createRoot } from "react-dom/client";
import { I18nextProvider } from "react-i18next";
import { Theme } from "@radix-ui/themes";
import GeneralSettings from "../src/pages/admin/settings/general";
import SiteSettings from "../src/pages/admin/settings/site";
import { Toaster } from "../src/components/ui/sonner";
import { AccountContext } from "../src/contexts/AccountContext";
import i18n, { initI18n, ensureLanguage } from "../src/i18n/config";
import "@radix-ui/themes/styles.css";
import "../src/global.css";

/** Mounted general or site settings. What the page saves is recorded and is what it reads next. */

const page = new URLSearchParams(location.search).get("page");
await initI18n();
await ensureLanguage("en");
await i18n.changeLanguage("en");

const saved: Record<string, unknown>[] = [];
Object.assign(window, { __saved: saved });

let settings: Record<string, unknown> = { auto_discovery_key: "the-key-of-before" };
const nativeFetch = window.fetch.bind(window);
window.fetch = async (input, init) => {
  const { pathname } = new URL(String(input), location.href);
  if (pathname !== "/api/admin/settings") return nativeFetch(input, init);
  if (init?.method === "POST") {
    const patch = JSON.parse(String(init.body));
    saved.push(patch);
    settings = { ...settings, ...patch };
  }
  return new Response(JSON.stringify({ status: "success", message: "", data: settings }), {
    status: 200, headers: { "Content-Type": "application/json" },
  });
};

createRoot(document.getElementById("root")!).render(
  <I18nextProvider i18n={i18n}>
    <Theme>
      <AccountContext.Provider value={{ account: null, loading: false, error: null, refresh: () => {} }}>
        {page === "site" ? <SiteSettings /> : <GeneralSettings />}
        <Toaster />
      </AccountContext.Provider>
    </Theme>
  </I18nextProvider>,
);
