import { useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import i18next from "i18next";
import { I18nextProvider } from "react-i18next";
import { CartesianGrid, Line, LineChart, XAxis, YAxis } from "recharts";
import en from "../src/i18n/locales/en.json";
import {
  ChartContainer,
  ChartLegend,
  ChartLegendContent,
  ChartTooltip,
  ChartTooltipContent,
  type ChartConfig,
} from "../src/components/ui/chart";
import "../src/global.css";

function DecorativeSeriesIcon() {
  return (
    <svg role="img" aria-label="Decorative marker" viewBox="0 0 10 10">
      <circle cx="5" cy="5" r="4" fill="currentColor" />
    </svg>
  );
}

const config: ChartConfig = {
  visits: {
    label: "Visits",
    theme: { light: "#c2410c", dark: "#fdba74" },
  },
  sales: {
    label: "Sales",
    icon: DecorativeSeriesIcon,
    theme: { light: "#0369a1", dark: "#7dd3fc" },
  },
};
const first = [
  { time: "Mon", visits: 8, sales: 3 },
  { time: "Tue", visits: 12, sales: 6 },
  { time: "Wed", visits: 5, sales: 9 },
];
const updated = [
  { time: "Mon", visits: 2, sales: 8 },
  { time: "Tue", visits: 7, sales: 4 },
  { time: "Wed", visits: 14, sales: 3 },
];
const gap = [first[0], { time: "Tue", visits: null, sales: null }, first[2]];

export function Fixture() {
  const [dark, setDark] = useState(false);
  const [changed, setChanged] = useState(false);
  const [missing, setMissing] = useState(false);
  const [labelled, setLabelled] = useState(true);
  useEffect(() => {
    document.documentElement.classList.toggle("dark", dark);
  }, [dark]);
  return (
    <main style={{ padding: 24 }}>
      <button type="button" onClick={() => setDark((value) => !value)}>
        Toggle theme
      </button>
      <button type="button" onClick={() => setChanged((value) => !value)}>
        Update series
      </button>
      <button type="button" onClick={() => setMissing((value) => !value)}>
        Toggle gap
      </button>
      <ChartContainer
        id="browser-fixture"
        config={config}
        aria-label={labelled ? "Weekly visits and sales" : undefined}
        style={{ width: 500, height: 280 }}
      >
        <LineChart data={missing ? gap : changed ? updated : first} accessibilityLayer>
          <CartesianGrid vertical={false} />
          <XAxis dataKey="time" />
          <YAxis />
          <ChartTooltip content={<ChartTooltipContent />} />
          <ChartLegend content={<ChartLegendContent />} />
          <Line
            dataKey="visits"
            stroke="var(--color-visits)"
            isAnimationActive
            animationDuration={180}
          />
          <Line
            dataKey="sales"
            stroke="var(--color-sales)"
            isAnimationActive
            animationDuration={180}
          />
        </LineChart>
      </ChartContainer>
      <button type="button" onClick={() => setLabelled((value) => !value)}>
        Toggle explicit label
      </button>
    </main>
  );
}

const i18n = i18next.createInstance();
await i18n.init({ lng: "en", resources: { en: { translation: en } } });
createRoot(document.getElementById("root")!).render(
  <I18nextProvider i18n={i18n}>
    <Fixture />
  </I18nextProvider>,
);
