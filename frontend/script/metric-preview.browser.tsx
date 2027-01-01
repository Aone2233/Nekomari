import { createRoot } from "react-dom/client";
import { Theme } from "@radix-ui/themes";
import i18next from "i18next";
import { I18nextProvider } from "react-i18next";
import { RPC2Context, type RPC2ContextType } from "../src/contexts/RPC2Context";
import { MiniMetricChart } from "../src/pages/admin/dashboard";
import { LocaleHint } from "../src/components/LocaleHint";
import Flag from "../src/components/Flag";
import { getOSImage } from "../src/utils/osImageHelper";
import "@radix-ui/themes/styles.css";
import "../src/global.css";

const keys = ["net.in.rate", "net.out.rate"];
const calls: string[] = [];
const rpc = {
  client: {
    call: async (method: string, request: { entity_id: string; fill_empty: boolean }) => {
      if (method !== "public:queryMetrics" || !request.fill_empty) throw new Error(method);
      const id = request.entity_id;
      calls.push(id);
      return {
        series: keys.map((metric_key, index) => ({
          entity_id: id, metric_key,
          points: [0, 4, null, 2, 3].map((value, i) => ({
            time: new Date(Date.UTC(2026, 0, 1, i)).toISOString(),
            value: id === "empty" || value === null ? null : (value + index) * 1024,
          })),
        })),
      };
    },
  },
} as unknown as RPC2ContextType;

const catalogs = import.meta.glob("../src/i18n/locales/*.json", { eager: true, import: "default" });
const hints = Object.values(catalogs).flatMap((catalog: any) => [
  catalog.common.tagsTips,
  catalog.admin.nodeTable.billingCycleTips,
  catalog.chart.cutPeak_tips,
  catalog.chart.samplingAlgorithmTips,
  catalog.notification.offline.tips,
]);
const i18n = i18next.createInstance();
await i18n.init({ lng: "en", resources: { en: { translation: {} } } });
createRoot(document.getElementById("root")!).render(
  <I18nextProvider i18n={i18n}>
    <Theme>
      <RPC2Context.Provider value={rpc}>
        <div id="filled"><MiniMetricChart uuid="filled" metricKeys={keys} name="Filled" /></div>
        <div id="empty"><MiniMetricChart uuid="empty" metricKeys={keys} name="Empty" /></div>
      </RPC2Context.Provider>
      <div id="icons"><Flag flag="🇸🇬" /><Flag flag="🌐" /><img alt="" src={getOSImage("Debian")} /></div>
      <div id="catalogs">{hints.map((text, i) => <LocaleHint text={text} key={i} />)}</div>
      <div id="unknown"><LocaleHint text={'<a href="https://example.org/">text</a><b class="other">bold</b>'} /></div>
    </Theme>
  </I18nextProvider>,
);

function verify() {
  const paths = [...document.querySelectorAll("#filled path.recharts-line-curve")];
  const images = [...document.querySelectorAll<HTMLImageElement>("#icons img")];
  const name = document.querySelector("#filled [role=slider]")?.getAttribute("aria-label");
  const checks = {
    requests: calls.sort().join() === "empty,filled",
    directions: name === "Filled: Download rate, Upload rate",
    gaps: paths.length === 2 && paths.every(p => p.getAttribute("d")?.match(/M/g)?.length === 2),
    noData: document.querySelector("#empty")?.textContent?.includes("No data") === true,
    icons: images.length === 3 && images.every(img => img.naturalWidth && img.getAttribute("src")?.startsWith(import.meta.env.BASE_URL + "assets/")),
    locales: hints.length >= 25 && [...document.querySelectorAll("#catalogs > span")].filter(x => x.textContent?.trim()).length === hints.length,
    link: document.querySelectorAll('#catalogs a[rel="noopener noreferrer"]').length === 5,
    formatting: !!document.querySelector("#catalogs strong") && !!document.querySelector("#catalogs br") && !!document.querySelector("#catalogs")?.textContent?.includes("<green>"),
    unknown: !document.querySelector("#unknown a, #unknown .other") && document.querySelector("#unknown")?.textContent === "textbold",
  };
  const pending = Object.entries(checks).filter(([, ok]) => !ok).map(([key]) => key);
  document.body.dataset.preview = pending.join(",") || "passed";
  if (pending.length) setTimeout(verify, 100);
}
verify();
