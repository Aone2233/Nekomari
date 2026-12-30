import { createRoot } from "react-dom/client";
import i18next from "i18next";
import { I18nextProvider } from "react-i18next";
import { Theme } from "@radix-ui/themes";
import { DetailsGrid } from "../src/components/DetailsGrid";
import { NodeTrafficCycle } from "../src/components/NodeTrafficCycle";
import { AccountContext, type Account } from "../src/contexts/AccountContext";
import type { NodeBasicInfo } from "../src/contexts/NodeListContext";
import { RPC2Context, type RPC2ContextType } from "../src/contexts/RPC2Context";
import type { Record as LiveRecord } from "../src/types/LiveData";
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

const GB = 1024 ** 3;
/** What the node counted since it started, which is more than its billing cycle holds. */
const live = {
  ram: { used: GB, total: 2 * GB }, swap: { used: 0, total: GB }, disk: { used: 9 * GB, total: 40 * GB },
  network: { up: 1024, down: 2048, totalUp: 50 * GB, totalDown: 200 * GB }, uptime: 5_000_000, updated_at: "2026-12-29T09:30:00Z",
} as LiveRecord;
const nodeOf = (uuid: string, settings: Partial<NodeBasicInfo>) => ({
  uuid, name: uuid, cpu_name: "Virtual CPU", cpu_cores: 2, arch: "amd64", virtualization: "kvm", gpu_name: "None",
  os: "Debian GNU/Linux 13 (trixie)", kernel_version: "6.12.0", updated_at: "2026-12-29T09:30:00Z", ...settings,
}) as NodeBasicInfo;

let account = accountOf(query.get("as"));
let node = nodeOf("node-a", { cycle_mode: "monthly", cycle_reset_day: 24, cycle_timezone: "Europe/Berlin" });
const root = createRoot(document.getElementById("root")!);
// The card as pages/instance shows it.
const render = () => root.render(
  <I18nextProvider i18n={i18n}>
    <Theme appearance={query.get("theme") === "dark" ? "dark" : "light"}>
      <RPC2Context.Provider value={rpc}>
        <AccountContext.Provider value={{ account, loading: !account, error: null, refresh: () => {} }}>
          <main className="flex flex-col items-center p-4">
            <div className="km-instance-header flex flex-col gap-1 md:p-4 p-3 border-0 rounded-md">
              <DetailsGrid box align="center" uuid={node.uuid} node={node} liveRecord={live}>
                <NodeTrafficCycle node={node} />
              </DetailsGrid>
            </div>
          </main>
        </AccountContext.Provider>
      </RPC2Context.Provider>
    </Theme>
  </I18nextProvider>,
);
Object.assign(window, {
  fixture: {
    calls,
    signIn: (who: string) => { account = accountOf(who); render(); },
    openNode: (uuid: string, settings: Partial<NodeBasicInfo>) => { node = nodeOf(uuid, settings); render(); },
  },
});
render();
