"use client";

import * as React from "react";
import { useTranslation } from "react-i18next";
import * as RechartsPrimitive from "recharts";

import { cn } from "@/lib/utils";

// Format: { THEME_NAME: CSS_SELECTOR }
const THEMES = { light: "", dark: ".dark" } as const;

export type ChartConfig = {
  [k in string]: {
    label?: React.ReactNode;
    icon?: React.ComponentType;
  } & (
    | { color?: string; theme?: never }
    | { color?: never; theme: Record<keyof typeof THEMES, string> }
  );
};

// The point the keyboard is on, counted from 0, and what a screen reader is told about it.
type ChartReading = { point: number; text: string };

type ChartContextProps = {
  config: ChartConfig;
  chartId: string;
  setReading: (reading: ChartReading) => void;
};

const ChartContext = React.createContext<ChartContextProps | null>(null);

function useChart() {
  const context = React.useContext(ChartContext);

  if (!context) {
    throw new Error("useChart must be used within a <ChartContainer />");
  }

  return context;
}

function ChartContainer({
  id,
  className,
  children,
  config,
  "aria-label": ariaLabel,
  ...props
}: React.ComponentProps<"div"> & {
  config: ChartConfig;
  children: React.ComponentProps<
    typeof RechartsPrimitive.ResponsiveContainer
  >["children"];
}) {
  const { t } = useTranslation();
  const uniqueId = React.useId();
  const [reading, setReading] = React.useState<ChartReading | null>(null);
  const visited = React.useRef(false);
  const chartId = `chart-${id || uniqueId.replace(/:/g, "")}`;
  const seriesTitle = Object.values(config)
    .map((item) => item.label)
    .filter((label): label is string => typeof label === "string")
    .join(", ");
  // The arrow keys move along the points, which makes the plot a slider: screen readers
  // hand it those keys wherever the user comes from and read its value after each one.
  // As an `application`, which Recharts makes it, Orca says nothing when it gets the focus
  // and keeps the arrow keys to itself.
  const plot = React.isValidElement<
    React.SVGProps<SVGSVGElement> & { data?: readonly unknown[]; desc?: string }
  >(children)
    ? children
    : null;
  const lastPoint = Math.max((plot?.props.data?.length ?? 1) - 1, 0);
  const chart = plot
    ? React.cloneElement(plot, {
        role: "slider",
        "aria-roledescription": t("nodeCard.chart"),
        "aria-label":
          [...new Set([ariaLabel, seriesTitle])].filter(Boolean).join(": ") || undefined,
        "aria-valuemin": 0,
        "aria-valuemax": lastPoint,
        "aria-valuenow": Math.min(reading?.point ?? 0, lastPoint),
        "aria-valuetext": reading?.text,
        desc: t("chart.keyboardHint"),
      })
    : children;

  return (
    <ChartContext.Provider value={{ config, chartId, setReading }}>
      <div
        data-slot="chart"
        data-chart={chartId}
        onFocus={(event) => {
          // Recharts shows a point only when the plot gets the focus for the first time.
          // Later its Enter key brings back the one that was left.
          if (visited.current && event.target.matches(":focus-visible")) {
            event.target.dispatchEvent(
              new KeyboardEvent("keydown", { key: "Enter", bubbles: true })
            );
          }
          visited.current = true;
        }}
        onBlur={() => setReading(null)}
        className={cn(
          "km-ui-chart",
          "[&_.recharts-cartesian-axis-tick_text]:fill-muted-foreground [&_.recharts-cartesian-grid_line[stroke='#ccc']]:stroke-border/50 [&_.recharts-curve.recharts-tooltip-cursor]:stroke-border [&_.recharts-polar-grid_[stroke='#ccc']]:stroke-border [&_.recharts-radial-bar-background-sector]:fill-muted [&_.recharts-rectangle.recharts-tooltip-cursor]:fill-muted [&_.recharts-reference-line_[stroke='#ccc']]:stroke-border flex aspect-video justify-center text-xs [&_.recharts-dot[stroke='#fff']]:stroke-transparent [&_.recharts-layer]:outline-hidden [&_.recharts-sector]:outline-hidden [&_.recharts-sector[stroke='#fff']]:stroke-transparent [&_.recharts-surface:focus-visible]:outline-2 [&_.recharts-surface:focus-visible]:outline-offset-2 [&_.recharts-surface:focus-visible]:outline-ring",
          className
        )}
        {...props}
      >
        <ChartStyle id={chartId} config={config} />
        <RechartsPrimitive.ResponsiveContainer className="km-ui-chart-wrapper">
          {chart}
        </RechartsPrimitive.ResponsiveContainer>
      </div>
    </ChartContext.Provider>
  );
}

const ChartStyle = ({ id, config }: { id: string; config: ChartConfig }) => {
  const colorConfig = Object.entries(config).filter(
    ([, config]) => config.theme || config.color
  );

  if (!colorConfig.length) {
    return null;
  }

  return (
    <style
      dangerouslySetInnerHTML={{
        __html: Object.entries(THEMES)
          .map(
            ([theme, prefix]) => `
${prefix} [data-chart=${id}] {
${colorConfig
  .map(([key, itemConfig]) => {
    const color =
      itemConfig.theme?.[theme as keyof typeof itemConfig.theme] ||
      itemConfig.color;
    return color ? `  --color-${key}: ${color};` : null;
  })
  .join("\n")}
}
`
          )
          .join("\n"),
      }}
    />
  );
};

const ChartTooltip = RechartsPrimitive.Tooltip;

// The text of what a label or value formatter returned.
function plainText(node: React.ReactNode): string {
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(plainText).join("");
  return React.isValidElement<{ children?: React.ReactNode }>(node)
    ? plainText(node.props.children)
    : "";
}

function ChartTooltipContent({
  active,
  activeIndex,
  payload,
  className,
  indicator = "dot",
  hideLabel = false,
  hideIndicator = false,
  label,
  labelFormatter,
  labelClassName,
  formatter,
  color,
  nameKey,
  labelKey,
}: React.ComponentProps<typeof RechartsPrimitive.Tooltip> &
  // v3 moved the state-derived fields out of TooltipProps; Tooltip still injects
  // them into a `content` element at render time, so they remain optional here.
  Partial<
    Pick<
      RechartsPrimitive.TooltipContentProps,
      "active" | "activeIndex" | "payload" | "label"
    >
  > &
  React.ComponentProps<"div"> & {
    hideLabel?: boolean;
    hideIndicator?: boolean;
    indicator?: "line" | "dot" | "dashed";
    nameKey?: string;
    labelKey?: string;
  }) {
  const { t } = useTranslation();
  const { config, chartId, setReading } = useChart();

  const tooltipLabel = React.useMemo(() => {
    if (hideLabel || !payload?.length) {
      return null;
    }

    const [item] = payload;
    const key = `${labelKey || item?.dataKey || item?.name || "value"}`;
    const itemConfig = getPayloadConfigFromPayload(config, item, key);
    const value =
      !labelKey && typeof label === "string"
        ? config[label as keyof typeof config]?.label || label
        : itemConfig?.label;

    if (labelFormatter) {
      return (
        <div className={cn("font-medium", labelClassName)}>
          {labelFormatter(value, payload)}
        </div>
      );
    }

    if (!value) {
      return null;
    }

    return <div className={cn("font-medium", labelClassName)}>{value}</div>;
  }, [
    label,
    labelFormatter,
    payload,
    hideLabel,
    labelClassName,
    config,
    labelKey,
  ]);

  const hasPayload = Boolean(active && payload?.length);
  const nestLabel = payload?.length === 1 && indicator !== "dot";
  const items = (hasPayload && payload ? payload : []).map((item, index) => {
    const key = `${nameKey || item.name || item.dataKey || "value"}`;
    const itemConfig = getPayloadConfigFromPayload(config, item, key);
    return {
      item,
      itemConfig,
      name: itemConfig?.label || item.name,
      value:
        item.value !== undefined && item.value !== null && formatter
          ? formatter(item.value, item.name ?? "", item, index, item.payload)
          : item.value,
    };
  });

  // The value of the plot changes with the point and not with the data: a chart that is
  // refreshed every second would never stop talking. A gap in the data is a value too.
  const point = active && activeIndex != null ? Number(activeIndex) : null;
  const lastPoint = React.useRef<number | null>(null);
  React.useEffect(() => {
    // The pointer may be over a chart that does not have the focus.
    const focused = document.activeElement?.closest(`[data-chart="${chartId}"]`);
    const next = focused ? point : null;
    if (next === lastPoint.current) return;
    lastPoint.current = next;
    if (next === null) return;
    const time = hasPayload ? tooltipLabel : labelFormatter ? labelFormatter(label, []) : label;
    const values = hasPayload
      ? items.map(({ name, value }) => `${plainText(name)} ${plainText(value)}`)
      : [t("dashboard.noData")];
    setReading({
      point: next,
      text: [plainText(time), ...values].filter(Boolean).join(", "),
    });
  });

  const tooltipBody = hasPayload ? (
    <>
      {!nestLabel ? tooltipLabel : null}
      <div className="grid gap-1.5">
        {items.map(({ item, itemConfig, name, value }, index) => {
          const indicatorColor = color || item.payload.fill || item.color;

          return (
            <div
              // v3 widened payload dataKey to include functions, so it is no longer a valid key.
              key={index}
              className={cn(
                "flex w-full flex-wrap items-stretch gap-2",
                indicator === "dot" && "items-center"
              )}
            >
              <>
                {itemConfig?.icon ? (
                  <span
                    aria-hidden="true"
                    className="text-muted-foreground inline-flex shrink-0 [&>svg]:h-2.5 [&>svg]:w-2.5"
                  >
                    <itemConfig.icon />
                  </span>
                ) : (
                  !hideIndicator && (
                    <div
                      aria-hidden="true"
                      className={cn(
                        "shrink-0 rounded-[2px] border-(--color-border) bg-(--color-bg)",
                        {
                          "h-2.5 w-2.5": indicator === "dot",
                          "w-1": indicator === "line",
                          "w-0 border-[1.5px] border-dashed bg-transparent":
                            indicator === "dashed",
                          "my-0.5": nestLabel && indicator === "dashed",
                        }
                      )}
                      style={
                        {
                          "--color-bg": indicatorColor,
                          "--color-border": indicatorColor,
                        } as React.CSSProperties
                      }
                    />
                  )
                )}
                <div
                  className={cn(
                    "flex flex-1 justify-between leading-none",
                    nestLabel ? "items-end" : "items-center"
                  )}
                >
                  <div className="grid gap-1.5">
                    {nestLabel ? tooltipLabel : null}
                    <span className="text-muted-foreground">{name}</span>
                  </div>
                  {item.value !== undefined && item.value !== null && (
                    <span className="text-foreground font-mono font-medium tabular-nums">
                      {value}
                    </span>
                  )}
                </div>
              </>
            </div>
          );
        })}
      </div>
    </>
  ) : null;

  return (
    hasPayload && (
      <div
        // The value of the plot says the same.
        aria-hidden="true"
        className={cn(
          "border-border/50 bg-background grid min-w-[8rem] items-start gap-1.5 rounded-lg border px-2.5 py-1.5 text-xs shadow-xl",
          className
        )}
      >
        {tooltipBody}
      </div>
    )
  );
}

const ChartLegend = RechartsPrimitive.Legend;

function ChartLegendContent({
  className,
  hideIcon = false,
  payload,
  verticalAlign = "bottom",
  nameKey,
}: React.ComponentProps<"div"> &
  // v3 omits `payload` from LegendProps; the content element still receives it.
  Pick<
    RechartsPrimitive.DefaultLegendContentProps,
    "payload" | "verticalAlign"
  > & {
    hideIcon?: boolean;
    nameKey?: string;
  }) {
  const { config } = useChart();

  if (!payload?.length) {
    return null;
  }

  return (
    <div
      className={cn(
        "flex items-center justify-center gap-4",
        verticalAlign === "top" ? "pb-3" : "pt-3",
        className
      )}
    >
      {payload.map((item) => {
        const key = `${nameKey || item.dataKey || "value"}`;
        const itemConfig = getPayloadConfigFromPayload(config, item, key);

        return (
          <div
            key={item.value}
            className="flex items-center gap-1.5"
          >
            {itemConfig?.icon && !hideIcon ? (
              <span
                aria-hidden="true"
                className="text-muted-foreground inline-flex shrink-0 [&>svg]:h-3 [&>svg]:w-3"
              >
                <itemConfig.icon />
              </span>
            ) : (
              <div
                aria-hidden="true"
                className="h-2 w-2 shrink-0 rounded-[2px]"
                style={{
                  backgroundColor: item.color,
                }}
              />
            )}
            {itemConfig?.label}
          </div>
        );
      })}
    </div>
  );
}

// Helper to extract item config from a payload.
function getPayloadConfigFromPayload(
  config: ChartConfig,
  payload: unknown,
  key: string
) {
  if (typeof payload !== "object" || payload === null) {
    return undefined;
  }

  const payloadPayload =
    "payload" in payload &&
    typeof payload.payload === "object" &&
    payload.payload !== null
      ? payload.payload
      : undefined;

  let configLabelKey: string = key;

  if (
    key in payload &&
    typeof payload[key as keyof typeof payload] === "string"
  ) {
    configLabelKey = payload[key as keyof typeof payload] as string;
  } else if (
    payloadPayload &&
    key in payloadPayload &&
    typeof payloadPayload[key as keyof typeof payloadPayload] === "string"
  ) {
    configLabelKey = payloadPayload[
      key as keyof typeof payloadPayload
    ] as string;
  }

  return configLabelKey in config
    ? config[configLabelKey]
    : config[key as keyof typeof config];
}

export {
  ChartContainer,
  ChartTooltip,
  ChartTooltipContent,
  ChartLegend,
  ChartLegendContent,
  ChartStyle,
};
