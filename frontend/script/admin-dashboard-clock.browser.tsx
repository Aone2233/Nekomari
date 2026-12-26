import { createRoot } from "react-dom/client";
import i18next from "i18next";
import { I18nextProvider } from "react-i18next";
import { Theme } from "@radix-ui/themes";
import Dashboard from "../src/pages/admin/dashboard";
import { NodeListContext, type NodeBasicInfo } from "../src/contexts/NodeListContext";
import { RPC2Context, type RPC2ContextType } from "../src/contexts/RPC2Context";
import { AccountContext } from "../src/contexts/AccountContext";
import { DAY_MS } from "../src/pages/admin/expiry";
import "../src/global.css";
import "@radix-ui/themes/styles.css";

const start = Date.UTC(2026, 8, 23, 12);
const node = (uuid: string, offset: number) => ({
  uuid,
  name: uuid,
  billing_cycle: 30,
  expired_at: new Date(start + offset).toISOString(),
}) as NodeBasicInfo;
const nodeList = [
  node("outside", 7 * DAY_MS + 30_000),
  node("three", 3 * DAY_MS + 30_000),
  node("expiring", 30_000),
];
let refreshCount = 0;
let rpcCount = 0;
const queryMetricsCalls: unknown[] = [];
const pingCase = new URLSearchParams(location.search).get("ping");
const legacy = { entity_id: "legacy", task_id: "2", total: 4, valid: 2, loss: 50 };
const pingStats = pingCase === "mixed" ? [
  { entity_id: "alpha", task_id: "1", family: "ipv6", protocol: "tcp", role: "primary",
    total: 2, valid: 2, loss: 0, attempt_loss_pct: 100 / 3, loss_pct: 20, attempts: 6, success: 4 },
  { entity_id: "beta", task_id: "1", total: 4, valid: 3, loss: 25, attempt_loss_pct: 25 },
  legacy,
] : pingCase === "legacy" ? [legacy] : [];
const rpc = {
  isConnected: false,
  client: {
    call: async (method: string, params?: unknown) => {
      rpcCount++;
      switch (method) {
        case "common:getNodesLatestStatus": return {};
        case "public:queryMetrics":
          queryMetricsCalls.push(params);
          return { series: [] };
        case "public:getPingMetricStats": return { stats: pingStats };
        case "public:getPublicPingTasks": return [];
        default: throw new Error(`Unexpected RPC: ${method}`);
      }
    },
  },
} as RPC2ContextType;

const i18n = i18next.createInstance();
await i18n.init({
  lng: "en",
  resources: { en: { translation: {
    "dashboard.expiringSoon": "Expiring soon",
    "dashboard.daysLeft": "{{days}} days left",
    "dashboard.noExpiring": "No servers expiring soon",
  } } },
});

const root = createRoot(document.getElementById("root")!);
root.render(
  <I18nextProvider i18n={i18n}>
    <Theme>
      <NodeListContext.Provider value={{
        nodeList, isLoading: false, error: null,
        refresh: () => { refreshCount++; },
      }}>
        <RPC2Context.Provider value={rpc}>
          {/* 仅时钟用例模拟管理员的数据库大小请求。 */}
          <AccountContext.Provider value={{
            account: { logged_in: true, username: "fixture", uuid: "fixture", sso_id: "", sso_type: "", "2fa_enabled": false, role: pingCase ? "viewer" : "admin" },
            loading: false, error: null, refresh: () => {},
          }}>
            <Dashboard />
          </AccountContext.Provider>
        </RPC2Context.Provider>
      </NodeListContext.Provider>
    </Theme>
  </I18nextProvider>,
);
Object.assign(window, {
  unmountDashboardClockFixture: () => root.unmount(),
  dashboardRequestCounts: () => ({ refreshCount, rpcCount }),
  dashboardQueryMetricsCalls: () => queryMetricsCalls,
});
