import React, { useCallback, useMemo, useState } from "react";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "./ui/table";
import { Badge, Flex, IconButton } from "@radix-ui/themes";
import { useTranslation } from "react-i18next";
import { Link } from "react-router-dom";
import { ChevronRight, ChevronUp, ChevronDown } from "lucide-react";
import type { NodeBasicInfo } from "@/contexts/NodeListContext";
import type { LiveData, Record } from "../types/LiveData";
import { formatUptime } from "@/utils/timeFormat";
import { formatBytes } from "@/utils/unitHelper";
import UsageBar from "./UsageBar";
import Flag from "./Flag";
import PriceTags from "./PriceTags";
import Tips from "./ui/tips";
import { DetailsGrid } from "./DetailsGrid";
import MiniPingChart from "./MiniPingChart";
import { getOSImage } from "@/utils";
import { usePublicInfo } from "@/contexts/PublicInfoContext";
import { cn } from "@/lib/utils";
import { UNKNOWN_LIVE_RECORD, compareNullable, usagePercent } from "@/utils/liveData";

interface NodeTableProps {
  nodes: NodeBasicInfo[];
  liveData: LiveData;
  onlineSet: ReadonlySet<string>;
}

type SortField =
  | "name"
  | "os"
  | "status"
  | "cpu"
  | "ram"
  | "disk"
  | "price"
  | "networkUp"
  | "networkDown"
  | "totalUp"
  | "totalDown";
type SortOrder = "asc" | "desc" | "default";

interface SortState {
  field: SortField | null;
  order: SortOrder;
}

const COLUMNS: ReadonlyArray<{
  field: SortField;
  label: string;
  className?: string;
  centered?: boolean;
}> = [
  { field: "name", label: "nodeCard.name", className: "w-[200px] min-w-[150px]" },
  { field: "os", label: "nodeCard.os" },
  { field: "status", label: "common.status", className: "max-w-[128px]" },
  { field: "cpu", label: "admin.nodeDetail.cpu" },
  { field: "ram", label: "nodeCard.ram" },
  { field: "disk", label: "nodeCard.disk" },
  { field: "price", label: "admin.nodeTable.price" },
  { field: "networkUp", label: "nodeCard.networkUploadSpeed", centered: true },
  { field: "networkDown", label: "nodeCard.networkDownloadSpeed", centered: true },
  { field: "totalUp", label: "nodeCard.totalUpload", centered: true },
  { field: "totalDown", label: "nodeCard.totalDownload", centered: true },
];

const NodeTable: React.FC<NodeTableProps> = ({ nodes, liveData, onlineSet }) => {
  const [t] = useTranslation();
  const { publicInfo } = usePublicInfo();
  const offlineServerPosition =
    publicInfo?.theme_settings?.offlineServerPosition;
  const [expandedRows, setExpandedRows] = useState<Set<string>>(new Set());
  const [sortState, setSortState] = useState<SortState>({
    field: null,
    order: "default",
  });

  const toggleRowExpansion = useCallback((uuid: string) => {
    setExpandedRows((prev) => {
      const newSet = new Set(prev);
      if (newSet.has(uuid)) {
        newSet.delete(uuid);
      } else {
        newSet.add(uuid);
      }
      return newSet;
    });
  }, []);

  const handleSort = useCallback((field: SortField) => {
    return (event: React.MouseEvent) => {
      event.preventDefault();

      setSortState((prev) => {
        if (prev.field === field) {
          // 循环切换：default -> asc -> desc -> default
          const nextOrder: SortOrder =
            prev.order === "default"
              ? "asc"
              : prev.order === "asc"
                ? "desc"
                : "default";
          return {
            field: nextOrder === "default" ? null : field,
            order: nextOrder,
          };
        } else {
          // 新字段，从正序开始
          return { field, order: "asc" };
        }
      });
    };
  }, []);

  const getSortIcon = useCallback((field: SortField) => {
    if (sortState.field !== field) return null;
    return sortState.order === "asc" ? (
      <ChevronUp size={14} />
    ) : (
      <ChevronDown size={14} />
    );
  }, [sortState.field, sortState.order]);

  const getNodeData = useCallback(
    (uuid: string): Record => liveData.data[uuid] || UNKNOWN_LIVE_RECORD,
    [liveData.data],
  );

  // 排序节点函数
  const sortedNodes = useMemo(() => [...nodes].sort((a, b) => {
    const aOnline = onlineSet.has(a.uuid);
    const bOnline = onlineSet.has(b.uuid);
    const aData = getNodeData(a.uuid);
    const bData = getNodeData(b.uuid);

    // 如果没有排序字段或为默认排序，使用原来的排序逻辑
    if (!sortState.field || sortState.order === "default") {
      // 遵循后台离线节点位置设置（First/Keep/Last），再按权重排序
      if (offlineServerPosition === "First") {
        if (!aOnline && bOnline) return -1;
        if (aOnline && !bOnline) return 1;
      } else if (offlineServerPosition !== "Keep") {
        if (aOnline && !bOnline) return -1;
        if (!aOnline && bOnline) return 1;
      }
      return a.weight - b.weight;
    }

    // 自定义排序逻辑
    // The switch has a `default`, so every path assigns before the read below and
    // an initial value here would be dead.
    let comparison: number;
    switch (sortState.field) {
      case "name": {
        comparison = a.name.localeCompare(b.name);
        break;
      }
      case "os": {
        comparison = a.os.localeCompare(b.os);
        break;
      }
      case "status": {
        comparison = Number(bOnline) - Number(aOnline); // 在线状态：true > false
        break;
      }
      case "cpu": {
        return compareNullable(aData.cpu.usage, bData.cpu.usage, sortState.order === "desc");
      }
      case "ram": {
        return compareNullable(usagePercent(aData.ram.used, aData.ram.total ?? a.mem_total),
          usagePercent(bData.ram.used, bData.ram.total ?? b.mem_total), sortState.order === "desc");
      }
      case "disk": {
        return compareNullable(usagePercent(aData.disk.used, aData.disk.total ?? a.disk_total),
          usagePercent(bData.disk.used, bData.disk.total ?? b.disk_total), sortState.order === "desc");
      }
      case "price": {
        comparison = a.price - b.price;
        break;
      }
      case "networkUp": {
        return compareNullable(aData.network.up, bData.network.up, sortState.order === "desc");
      }
      case "networkDown": {
        return compareNullable(aData.network.down, bData.network.down, sortState.order === "desc");
      }
      case "totalUp": {
        return compareNullable(aData.network.totalUp, bData.network.totalUp, sortState.order === "desc");
      }
      case "totalDown": {
        return compareNullable(aData.network.totalDown, bData.network.totalDown, sortState.order === "desc");
      }
      default:
        comparison = 0;
    }

    return sortState.order === "desc" ? -comparison : comparison;
  }), [nodes, onlineSet, getNodeData, offlineServerPosition, sortState]);

  return (
    <div className="km-node-table mx-4 overflow-x-auto rounded-xl node-table-container">
      <Table aria-label={t("common.serverList")}>
        <TableHeader className="km-node-table-header">
          <TableRow>
            <TableHead className="w-[24px]">
              <span className="sr-only">{t("common.details")}</span>
            </TableHead>
            {COLUMNS.map(({ field, label, className, centered }) => (
              <TableHead
                key={field}
                className={cn(
                  "cursor-pointer hover:bg-accent-2 select-none",
                  centered && "text-center min-w-[80px]",
                  className,
                )}
                onClick={handleSort(field)}
                title={t("nodeCard.sortTooltip")}
                aria-sort={
                  sortState.field !== field
                    ? undefined
                    : sortState.order === "asc"
                      ? "ascending"
                      : "descending"
                }
              >
                {/* For the keyboard: its click is the header's click. */}
                <button
                  type="button"
                  className={cn("flex w-full items-center gap-1", centered && "justify-center")}
                >
                  {t(label)}
                  {getSortIcon(field)}
                </button>
              </TableHead>
            ))}
          </TableRow>
        </TableHeader>
        <TableBody>
          {sortedNodes.map((node) => {
            const isOnline = onlineSet.has(node.uuid);
            const nodeData = getNodeData(node.uuid);
            const isExpanded = expandedRows.has(node.uuid);

            const memoryUsagePercent = usagePercent(nodeData.ram.used, nodeData.ram.total ?? node.mem_total);
            const diskUsagePercent = usagePercent(nodeData.disk.used, nodeData.disk.total ?? node.disk_total);

            return (
              <React.Fragment key={node.uuid}>
                <TableRow
                  className="km-node-table-row hover:bg-accent-2 transition-colors duration-200 table-row-hover"
                  onClick={() => toggleRowExpansion(node.uuid)}
                >
                  <TableCell>
                    <div className="flex justify-center items-center">
                      <IconButton
                        variant="ghost"
                        size="1"
                        className={`expand-button ${
                          isExpanded ? "expanded" : ""
                        }`}
                        aria-label={`${t("common.details")}: ${node.name}`}
                        aria-expanded={isExpanded}
                      >
                        <ChevronRight size={16} />
                      </IconButton>
                    </div>
                  </TableCell>
                  <TableCell role="rowheader" className="node-name-cell">
                    <Flex align="center" gap="1">
                      <Flag flag={node.region} />
                      {/* The uptime is under the link and not in it: it changes with every
                          report, and a focused link whose name changes is read out again. */}
                      <Flex direction="column" gap="0" className="relative">
                        <Link
                          to={`/instance/${node.uuid}`}
                          className="max-w-[150px] truncate text-lg font-bold hover:underline after:absolute after:inset-0"
                          onClick={(e) => e.stopPropagation()}
                        >
                          {node.name}
                        </Link>
                        {isOnline ? (
                          <label className="-mt-1 text-muted-foreground text-xs">
                            {formatUptime(nodeData.uptime, t)}
                          </label>
                        ) : (
                          <label className="-mt-1 text-muted-foreground">
                            -
                          </label>
                        )}
                      </Flex>
                    </Flex>
                  </TableCell>

                  <TableCell className="w-4">
                    <img
                      src={getOSImage(node.os)}
                      alt={node.os}
                      className="w-5 h-5 mr-2"
                    />
                  </TableCell>

                  <TableCell>
                    <Flex
                      direction="row"
                      justify="start"
                      align="center"
                      gap="1"
                    >
                      <div>
                        <Badge
                          color={isOnline ? "green" : "red"}
                          variant="soft"
                          size="1"
                        >
                          {isOnline
                            ? t("nodeCard.online")
                            : t("nodeCard.offline")}
                        </Badge>
                      </div>
                      {nodeData.message && (
                        <Tips
                          color="#CE282E"
                          ariaLabel={`${t("dashboard.health.warning")}: ${nodeData.message}`}
                          onClick={(e) => e.stopPropagation()}
                        >
                          {nodeData.message}
                        </Tips>
                      )}
                    </Flex>
                  </TableCell>

                  <TableCell>
                    <div className="w-[100px]">
                      <UsageBar label="" value={nodeData.cpu.usage} compact />
                    </div>
                  </TableCell>

                  <TableCell>
                    <div className="w-[100px]">
                      <UsageBar label="" value={memoryUsagePercent} compact />
                    </div>
                  </TableCell>

                  <TableCell>
                    <div className="w-[100px]">
                      <UsageBar label="" value={diskUsagePercent} compact />
                    </div>
                  </TableCell>
                  <TableCell>
                    <PriceTags
                      price={node.price}
                      billing_cycle={node.billing_cycle}
                      expired_at={node.expired_at}
                      currency={node.currency}
                      gap="1"
                      tags={node.tags || ""}
                    />
                  </TableCell>
                  <TableCell className="text-center min-w-[80px]">
                    <label>↑{formatBytes(nodeData.network.up)}/s</label>
                  </TableCell>
                  <TableCell className="text-center min-w-[80px]">
                    <label>↓{formatBytes(nodeData.network.down)}/s</label>
                  </TableCell>
                  <TableCell className="text-center min-w-[80px]">
                    <label>↑{formatBytes(nodeData.network.totalUp)}</label>
                  </TableCell>
                  <TableCell className="text-center min-w-[80px]">
                    <label>↓{formatBytes(nodeData.network.totalDown)}</label>
                  </TableCell>
                </TableRow>

                {/* 展开的详细信息行 */}
                {isExpanded && (
                  <TableRow className="expanded-row">
                    <TableCell colSpan={12} className="bg-accent-1">
                      <div className="expand-content">
                        <ExpandedNodeDetails node={node} nodeData={nodeData} />
                      </div>
                    </TableCell>
                  </TableRow>
                )}
              </React.Fragment>
            );
          })}
        </TableBody>
      </Table>
    </div>
  );
};

// 展开的节点详细信息组件
interface ExpandedNodeDetailsProps {
  node: NodeBasicInfo;
  nodeData: Record;
}

const ExpandedNodeDetails: React.FC<ExpandedNodeDetailsProps> = ({
  node,
  nodeData,
}) => {
  return (
    <div className="p-4 space-y-4">
      <DetailsGrid
        gap="0"
        uuid={node.uuid}
        node={node}
        liveRecord={nodeData}
      />
      <div>
        <MiniPingChart hours={24} uuid={node.uuid} />
      </div>
    </div>
  );
};

export default NodeTable;
