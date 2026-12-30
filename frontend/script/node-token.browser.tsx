import { createRoot } from "react-dom/client";
import { MemoryRouter } from "react-router-dom";
import i18next from "i18next";
import { I18nextProvider } from "react-i18next";
import { Theme } from "@radix-ui/themes";
import { Toaster } from "sonner";
import { AccountContext, type Account } from "../src/contexts/AccountContext";
import { NodeDetailsContext, type NodeDetail } from "../src/contexts/NodeDetailsContext";
import { RPC2Context } from "../src/contexts/RPC2Context";
import { RPC2Client } from "../src/lib/rpc2";
import { RPC2ConnectionState } from "../src/types/rpc2";
import { ActionButtons } from "../src/pages/admin/nodeTable/NodeActions";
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

/**
 * What transport.go answers to admin:getClientToken; `?tfa=1` is an account with 2FA. The code
 * 999999 is one that comes after too many wrong ones.
 */
const answerTo = (code?: string) => {
  if (query.get("tfa") !== "1" || code === "123456") return { result: { token: "fixture-agent-token" } };
  if (code === "999999") {
    return { error: {
      code: -32029, message: "Too many 2FA attempts. Try again in 300 seconds.",
      data: { second_factor: "throttled", retry_after: 300 },
    } };
  }
  return { error: code
    ? { code: -32041, message: "Invalid 2FA code", data: { second_factor: "invalid" } }
    : { code: -32041, message: "2FA code is required", data: { second_factor: "required" } } };
};

const calls: Array<{ method: string; params: Record<string, string> }> = [];
let offline = false;
let gate: Promise<void> | undefined;
let release = () => {};
// The real RPC client runs on this, so the refusal is read from the error it really throws.
window.fetch = async (input, init) => {
  const url = String(input);
  if (url === "/api/version") return Response.json({ status: "success", data: { version: "v1.8.10" } });
  if (url !== "/api/rpc2") throw new Error(`Unexpected request: ${url}`);
  const { id, method, params } = JSON.parse(String(init?.body));
  calls.push({ method, params });
  if (offline) throw new TypeError("Failed to fetch");
  await gate;
  return Response.json({ jsonrpc: "2.0", id, ...answerTo(params["2fa_code"]) });
};
Object.assign(window, {
  fixture: {
    calls,
    setOffline: (value: boolean) => { offline = value; },
    hold: () => { gate = new Promise((resolve) => { release = resolve; }); },
    release: () => release(),
  },
});

const account: Account = {
  logged_in: true, username: "fixture", uuid: "fixture", sso_id: "", sso_type: "",
  "2fa_enabled": query.get("tfa") === "1", role: (query.get("as") ?? "admin") as Account["role"],
};
// The list no longer carries a token, so neither does this node.
const node = { uuid: "node-a", name: "Alpha", region: "SG", billing_cycle: 30 } as NodeDetail;
createRoot(document.getElementById("root")!).render(
  <I18nextProvider i18n={i18n}>
    <Theme appearance={query.get("theme") === "dark" ? "dark" : "light"}>
      <RPC2Context.Provider value={{
        client: new RPC2Client("/api/rpc2", { autoConnect: false }),
        connectionState: RPC2ConnectionState.DISCONNECTED,
        isConnected: false, error: null, connect: async () => {}, disconnect: () => {},
      }}>
        <AccountContext.Provider value={{ account, loading: false, error: null, refresh: () => {} }}>
          <NodeDetailsContext.Provider value={{ nodeDetail: [node], isLoading: false, error: null, refresh: () => {} }}>
            <MemoryRouter><ActionButtons node={node} settings={{ script_domain: "" }} /></MemoryRouter>
          </NodeDetailsContext.Provider>
        </AccountContext.Provider>
      </RPC2Context.Provider>
      <Toaster />
    </Theme>
  </I18nextProvider>,
);
