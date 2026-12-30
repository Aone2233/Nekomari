import { createRoot } from "react-dom/client";
import i18next from "i18next";
import { I18nextProvider } from "react-i18next";
import { Theme } from "@radix-ui/themes";
import { NodeEventTimeline } from "../src/components/NodeEventTimeline";
import { AccountContext, type Account } from "../src/contexts/AccountContext";
import { RPC2Context, type RPC2ContextType } from "../src/contexts/RPC2Context";
import en from "../src/i18n/locales/en.json";
import zhCN from "../src/i18n/locales/zh_CN.json";
import "@radix-ui/themes/styles.css";
import "../src/global.css";

const query = new URLSearchParams(location.search);
const i18n = i18next.createInstance();
await i18n.init({
  lng: query.get("lang") ?? "en",
  resources: { en: { translation: en }, zh_CN: { translation: zhCN } },
  interpolation: { escapeValue: false },
});

// Every call waits for the spec to answer it, so "still loading" and "an old answer arrives late"
// are states the spec holds rather than races it has to win.
const calls: Array<{
  method: string;
  params: unknown;
  resolve: (value: unknown) => void;
  reject: (reason: Error) => void;
}> = [];
const rpc: RPC2ContextType = {
  client: {
    call: (method: string, params: unknown) =>
      new Promise((resolve, reject) => calls.push({ method, params, resolve, reject })),
  } as unknown as RPC2ContextType["client"],
  connectionState: "connected",
  isConnected: true,
  error: null,
  connect: async () => {},
  disconnect: () => {},
};

/** What `/api/me` says. A guest has no role, and neither has an account on a panel older than roles. */
const accountOf = (who: string | null): Account | null => {
  if (!who) return null;
  const account: Account = {
    logged_in: who !== "guest", sso_id: "", sso_type: "", username: who, uuid: "", "2fa_enabled": false,
  };
  return who === "guest" || who === "legacy" ? account : { ...account, role: who as Account["role"] };
};

let account = accountOf(query.get("as"));
let uuid = "node-a";
const root = createRoot(document.getElementById("root")!);
const render = () => root.render(
  <I18nextProvider i18n={i18n}>
    <Theme appearance={query.get("theme") === "dark" ? "dark" : "light"}>
      <RPC2Context.Provider value={rpc}>
        <AccountContext.Provider value={{ account, loading: !account, error: null, refresh: () => {} }}>
          <main className="p-4"><NodeEventTimeline uuid={uuid} /></main>
        </AccountContext.Provider>
      </RPC2Context.Provider>
    </Theme>
  </I18nextProvider>,
);
Object.assign(window, {
  fixture: {
    calls,
    signIn: (who: string) => { account = accountOf(who); render(); },
    openNode: (next: string) => { uuid = next; render(); },
  },
});
render();
