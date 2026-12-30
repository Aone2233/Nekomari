import { useTranslation } from "react-i18next";

type ChartSummaryProps = {
  title: string;
  rows: ReadonlyArray<Record<string, unknown>>;
  series: ReadonlyArray<{ key: string; label: string; format: (value: number) => string }>;
};

const average = (values: number[]) =>
  values.reduce((sum, value) => sum + value, 0) / values.length;

/**
 * What a glance at the lines tells, as a table for people who cannot see them. The figures
 * are those of the plotted points, which the caption says: a point is often the average of
 * many readings, so its maximum is not the highest reading there was.
 *
 * It belongs after the chart and not inside it, where the arrow keys are the chart's.
 */
export const ChartSummary = ({ title, rows, series }: ChartSummaryProps) => {
  const { t } = useTranslation();
  const lines = series.flatMap(({ key, label, format }) => {
    const values = rows
      .map((row) => row[key])
      .filter((value): value is number => typeof value === "number" && Number.isFinite(value));
    if (values.length === 0) return [];
    const figures = [
      values[values.length - 1],
      Math.min(...values),
      Math.max(...values),
      average(values),
    ];
    return [{ key, label, figures: figures.map(format) }];
  });
  if (lines.length === 0) return null;

  return (
    <div className="sr-only">
      <table>
        <caption>{t("chart.plotted", { title })}</caption>
        <thead>
          <tr>
            <td />
            <th scope="col">{t("chart.latest")}</th>
            <th scope="col">{t("chart.min")}</th>
            <th scope="col">{t("chart.max")}</th>
            <th scope="col">{t("chart.avg")}</th>
          </tr>
        </thead>
        <tbody>
          {lines.map(({ key, label, figures }) => (
            <tr key={key}>
              <th scope="row">{label}</th>
              {figures.map((figure, index) => (
                <td key={index}>{figure}</td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
};
