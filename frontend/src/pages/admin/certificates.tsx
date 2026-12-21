import React from "react";
import { Button, Card, Flex, Select, Text } from "@radix-ui/themes";
import { RefreshCw } from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  Table,
  TableHeader,
  TableBody,
  TableRow,
  TableHead,
  TableCell,
} from "@/components/ui/table";
import { useRPC2Call } from "@/contexts/RPC2Context";
import { formatTime } from "@/components/status/slaFormat";

type CertificateRow = {
  task_id: number;
  task_name: string;
  target: string;
  client: string;
  client_name: string;
  days_left: number;
  observed_at: string;
  tier: string;
};

type CertificateResponse = {
  rows: CertificateRow[] | null;
  tiers: number[];
  lookback_hours: number;
};

type Filter = "all" | "expired" | "1" | "3" | "7";

/**
 * 证书资产视图。
 *
 * 数据来自既有的 http.tls_expiry_days 指标，这个页面只把它按证书聚合起来读，
 * 不做判断，也不重算剩余天数 —— 那个数字是探针在校验过证书链之后给出的，
 * 这里再算一遍只会产生第二个答案。
 */
export default function CertificatesPage() {
  const { t, i18n } = useTranslation();
  const { call } = useRPC2Call();
  // The request result and the revision it belongs to live together, so "loading"
  // is derived rather than set at the start of an effect: a state write there would
  // paint an extra frame and the React Compiler rejects the shape outright.
  type Snapshot = { revision: number; data: CertificateResponse | null; error: string | null };
  const [snapshot, setSnapshot] = React.useState<Snapshot | null>(null);
  const [filter, setFilter] = React.useState<Filter>("all");
  const [revision, setRevision] = React.useState(0);

  React.useEffect(() => {
    let active = true;
    call<Record<string, never>, CertificateResponse>("admin:listCertificateExpiry", {}, { timeout: 30000 })
      .then((response) => {
        if (!active) return;
        setSnapshot({ revision, data: response ?? null, error: null });
      })
      .catch((cause: unknown) => {
        if (!active) return;
        setSnapshot({ revision, data: null, error: cause instanceof Error ? cause.message : String(cause) });
      });
    return () => { active = false; };
  }, [call, revision]);

  const current = snapshot?.revision === revision ? snapshot : null;
  const loading = current === null;
  const data = current?.data ?? null;
  const error = current?.error ?? null;

  const rows = data?.rows ?? [];
  const visible = rows.filter((row) => filter === "all" || row.tier === filter);
  const counts = {
    expired: rows.filter((row) => row.tier === "expired").length,
    critical: rows.filter((row) => row.tier === "1").length,
    soon: rows.filter((row) => row.tier === "3").length,
    watch: rows.filter((row) => row.tier === "7").length,
  };

  const tierLabel = (row: CertificateRow) => {
    if (row.tier === "expired") return t("certificates.expired");
    if (row.tier === "ok") return t("certificates.ok");
    return t("certificates.daysLeft", { days: Math.ceil(row.days_left) });
  };
  const tierClass = (row: CertificateRow) => {
    switch (row.tier) {
      case "expired":
      case "1":
        return "text-red-600 font-bold";
      case "3":
        return "text-orange-600 font-bold";
      case "7":
        return "text-yellow-600";
      default:
        return "text-muted-foreground";
    }
  };

  return (
    <Flex direction="column" gap="4" className="km-admin-certificates w-full max-w-[1100px] p-4">
      <div>
        <Text as="div" size="6" weight="bold">{t("certificates.title")}</Text>
        <Text as="div" size="2" color="gray">{t("certificates.description")}</Text>
      </div>

      <Card>
        <Flex gap="3" wrap="wrap" align="center" justify="between">
          <Flex gap="4" wrap="wrap" align="center">
            <Text size="2" color="red">{t("certificates.countExpired", { count: counts.expired })}</Text>
            <Text size="2" color="orange">{t("certificates.countCritical", { count: counts.critical })}</Text>
            <Text size="2" color="gray">{t("certificates.countSoon", { count: counts.soon + counts.watch })}</Text>
          </Flex>
          <Flex gap="3" align="center" wrap="wrap">
            <Select.Root value={filter} onValueChange={(value) => setFilter(value as Filter)}>
              <Select.Trigger aria-label={t("certificates.filter")} />
              <Select.Content>
                <Select.Item value="all">{t("certificates.filterAll")}</Select.Item>
                <Select.Item value="expired">{t("certificates.filterExpired")}</Select.Item>
                <Select.Item value="1">{t("certificates.filterCritical")}</Select.Item>
                <Select.Item value="3">{t("certificates.filterSoon")}</Select.Item>
                <Select.Item value="7">{t("certificates.filterWatch")}</Select.Item>
              </Select.Content>
            </Select.Root>
            <Button variant="soft" onClick={() => setRevision((value) => value + 1)} disabled={loading}>
              <RefreshCw size={14} className={loading ? "animate-spin" : undefined} />
              {t("certificates.refresh")}
            </Button>
          </Flex>
        </Flex>
      </Card>

      {error && (
        <Card>
          <Text size="2" color="red">{t("certificates.error")}: {error}</Text>
        </Card>
      )}

      <Card>
        {loading ? (
          <Text size="2" color="gray">{t("certificates.loading")}</Text>
        ) : visible.length === 0 ? (
          <Text size="2" color="gray">{t("certificates.noData")}</Text>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t("certificates.node")}</TableHead>
                <TableHead>{t("certificates.task")}</TableHead>
                <TableHead>{t("certificates.target")}</TableHead>
                <TableHead>{t("certificates.remaining")}</TableHead>
                <TableHead>{t("certificates.observedAt")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {visible.map((row) => (
                <TableRow key={`${row.client}:${row.task_id}`}>
                  <TableCell>{row.client_name || row.client}</TableCell>
                  <TableCell>{row.task_name || `#${row.task_id}`}</TableCell>
                  <TableCell className="font-mono text-xs break-all">{row.target}</TableCell>
                  <TableCell className={tierClass(row)}>{tierLabel(row)}</TableCell>
                  <TableCell className="text-xs">{formatTime(row.observed_at, i18n.language)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </Card>

      <Text size="1" color="gray">
        {t("certificates.note", { hours: data?.lookback_hours ?? 24 })}
      </Text>
    </Flex>
  );
}
