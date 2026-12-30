import { useState } from "react";
import { createRoot } from "react-dom/client";
import i18next from "i18next";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter } from "react-router-dom";
import { Theme } from "@radix-ui/themes";
import { Toaster } from "sonner";
import InlineSvgIcon from "../src/components/InlineSvgIcon";
import ConfigFormTabs from "../src/components/admin/ConfigFormTabs";
import { AccountContext } from "../src/contexts/AccountContext";
import { AdminNavigationContext } from "../src/contexts/AdminNavigationContext";
import { NodeListContext, type NodeBasicInfo } from "../src/contexts/NodeListContext";
import { RPC2Context, type RPC2ContextType } from "../src/contexts/RPC2Context";
import PluginMarketPage from "../src/pages/admin/market/plugins";
import PluginConfigPage from "../src/pages/admin/plugin_config";
import PluginsPage from "../src/pages/admin/plugins";
import "@radix-ui/themes/styles.css";
import "../src/global.css";

// The part of the panel these pages talk to. The spec changes `plugins` and `answers`
// between steps, and `release` lets a configuration request finish that was held back.
const panel = {
  plugins: [] as Array<Record<string, unknown>>,
  configurations: {} as Record<string, unknown>,
  held: [] as string[],
  answers: {} as Record<string, { value?: unknown; error?: string; then?: Array<Record<string, unknown>> }>,
  icons: {} as Record<string, string>,
  values: {} as Record<string, unknown>,
  calls: [] as Array<{ method: string; params?: unknown }>,
  navigationRefreshes: 0,
  release: (short: string) => releases.get(short)?.(),
};
const releases = new Map<string, () => void>();
Object.assign(window, { panel });

/** Answers like the server and applies what the operation did to the installed plugins. */
const answer = (name: string) => {
  const planned = panel.answers[name];
  if (planned?.then) panel.plugins = planned.then;
  if (planned?.error) throw new Error(planned.error);
  return planned?.value ?? null;
};

const call = async (method: string, params?: { short?: string }) => {
  panel.calls.push({ method, params: structuredClone(params) });
  switch (method) {
    case "admin:listPlugins":
      return structuredClone(panel.plugins);
    case "common:getVersion":
      return { version: "1.8.33" };
    case "admin:getPluginConfiguration": {
      const short = params?.short ?? "";
      if (panel.held.includes(short)) {
        await new Promise<void>((resolve) => releases.set(short, resolve));
      }
      return structuredClone(panel.configurations[short]);
    }
    default:
      return answer(method);
  }
};

window.fetch = async (input) => {
  const path = new URL(String(input), location.href).pathname;
  const icon = panel.icons[path];
  if (icon !== undefined) return new Response(icon);
  const reply = (status: number, body: unknown) =>
    new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
  switch (path) {
    case "/api/admin/plugin/market/catalog":
      return reply(200, { status: "success", data: { sources: [], plugins: [{
        name: "Demo", short: "demo", version: "2.0.0", author: "Fixture", installable: true,
        download: "https://market.example/demo.zip", sha256: "00", source_id: "fixture", source_name: "Fixture",
      }] } });
    case "/api/admin/plugin/market/sources":
      return reply(200, { status: "success", data: [] });
    case "/api/admin/plugin/market/install":
      try {
        return reply(200, { status: "success", data: answer("install") });
      } catch (error) {
        return reply(400, { status: "error", message: (error as Error).message });
      }
    default:
      throw new Error(`Unexpected request: ${path}`);
  }
};

export function Form() {
  const [values, setValues] = useState<Record<string, unknown>>({ servers: ["uuid-1"], factor: undefined });
  return (
    <ConfigFormTabs
      items={[
        { key: "servers", name: "Servers", type: "nodes" },
        { key: "factor", name: "Factor", type: "number" },
      ]}
      runHtml={false}
      values={values}
      onValueChange={(key, value) => {
        setValues((old) => ({ ...old, [key]: value }));
        panel.values = { ...panel.values, [key]: value };
      }}
      resolveText={(text) => (typeof text === "string" ? text : undefined)}
    />
  );
}

const pages: Record<string, () => React.ReactNode> = {
  plugins: () => <PluginsPage />,
  market: () => <PluginMarketPage />,
  config: () => <PluginConfigPage />,
  form: () => <Form />,
  icon: () => Object.keys(panel.icons).map((src) => (
    <InlineSvgIcon key={src} src={src} alt={src} style={{ width: 32, height: 32 }} />
  )),
};

const i18n = i18next.createInstance();
await i18n.init({ lng: "en", resources: { en: { translation: {} } } });

/** The spec mounts a page after it has set the panel up. */
Object.assign(window, {
  mount: (page: string) =>
    createRoot(document.getElementById("root")!).render(
      <I18nextProvider i18n={i18n}>
        <Theme>
          <MemoryRouter>
            <AccountContext.Provider value={{
              account: { logged_in: true, username: "fixture", uuid: "fixture", sso_id: "", sso_type: "", "2fa_enabled": false },
              loading: false, error: null, refresh: () => {},
            }}>
              <AdminNavigationContext.Provider value={{
                refreshVersion: 0, refreshNavigation: () => { panel.navigationRefreshes++; },
              }}>
                <NodeListContext.Provider value={{
                  nodeList: [{ uuid: "uuid-1", name: "Tokyo", weight: 0 } as NodeBasicInfo],
                  isLoading: false, error: null, refresh: () => {},
                }}>
                  <RPC2Context.Provider value={{ isConnected: false, client: { call } } as unknown as RPC2ContextType}>
                    {pages[page]()}
                    <Toaster />
                  </RPC2Context.Provider>
                </NodeListContext.Provider>
              </AdminNavigationContext.Provider>
            </AccountContext.Provider>
          </MemoryRouter>
        </Theme>
      </I18nextProvider>,
    ),
});
