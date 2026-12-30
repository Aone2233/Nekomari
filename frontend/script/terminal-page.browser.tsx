import { createRoot } from "react-dom/client";
import { I18nextProvider } from "react-i18next";
import { RPC2Context } from "../src/contexts/RPC2Context";
import type { RPC2Client } from "../src/lib/rpc2";
import TerminalPage from "../src/pages/terminal";
import { Toaster } from "../src/components/ui/sonner";
import i18n, { initI18n, ensureLanguage } from "../src/i18n/config";
import "@radix-ui/themes/styles.css";
import "../src/global.css";

/** The whole terminal page. The spec answers its requests and its terminal connections. */

await initI18n();
await ensureLanguage("en");
await i18n.changeLanguage("en");

const client = { call: async () => [] } as unknown as RPC2Client;

createRoot(document.getElementById("root")!).render(
  <I18nextProvider i18n={i18n}>
    <RPC2Context.Provider value={{
      client, connectionState: "connected", isConnected: true,
      error: null, connect: async () => {}, disconnect: () => {},
    }}>
      <TerminalPage />
      <Toaster />
    </RPC2Context.Provider>
  </I18nextProvider>,
);
