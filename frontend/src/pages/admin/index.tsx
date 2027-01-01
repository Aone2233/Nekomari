import { useEffect, useMemo, useState } from "react";
import { useNodeDetails } from "@/contexts/NodeDetailsContext";
import { NodeDetailsProvider } from "@/contexts/NodeDetailsProvider";
import { Flex } from "@radix-ui/themes";
import Loading from "@/components/loading";
import { useSettings } from "@/lib/api";
import { NodeTable } from "./nodeTable/NodeTable";
import { EmptyNodesGuide } from "./autoDiscovery/EmptyNodesGuide";
import { Header } from "./autoDiscovery/Header";
import { BulkEntry } from "@/components/bulk/BulkEntry";

/**
 * The admin node list.
 *
 * This file used to be 3055 lines and held the whole page: the table, the
 * dialogs behind each row, the two install-command generators, the auto-discovery
 * panel and the header. Roadmap A1 called it the single worst compound-risk item,
 * so a mounted fixture came first (`script/admin-node-table.browser.spec.py`,
 * which mounts `Layout` below) and then the pieces moved out — see the
 * `nodeTable/` and `autoDiscovery/` directories.
 *
 * What is left is the wiring only this page owns: the node-list provider, the 5 s
 * poll, the search filter, the weight sort, the selection, and the choice between
 * the empty-state guide and the table.
 */
const NodeDetailsPage = () => {
  return (
    <NodeDetailsProvider>
      <Layout />
    </NodeDetailsProvider>
  );
};

// Exported for the mounted regression in script/admin-node-table.browser.tsx.
// The page owns the state the fixture has to observe — the poll interval, the
// search filter, the sort, and the selection — and NodeTable owns only part of
// it, so mounting NodeTable alone would test the wrong wiring. Exporting the
// component is a visibility change: no behaviour depends on it.
export const Layout = () => {
  const { nodeDetail, isLoading, error, refresh } = useNodeDetails();
  const { settings, loading: settingsLoading } = useSettings();
  const [searchTerm, setSearchTerm] = useState("");
  const [selectedNodes, setSelectedNodes] = useState<string[]>([]);
  // Trimmed once for both uses: what filters the list is also what blocks reordering.
  const query = searchTerm.trim().toLowerCase();
  // 必须 useMemo：以前这里是内联的 filter+sort，每次渲染都产生一个新数组，
  // 而 NodeTable 用引用比较来同步它的本地副本（`if (syncedNodes !== nodes)`），
  // 于是每 5 秒轮询都会触发一次渲染期的 setState 和第二次渲染 ——
  // 这恰好抵消了 NodeListProvider 为保持列表引用稳定所做的工作。
  const filteredNodes = useMemo(
    () =>
      Array.isArray(nodeDetail)
        ? nodeDetail
            .filter((node) => node.name.toLowerCase().includes(query))
            .sort((a, b) => a.weight - b.weight)
        : [],
    [nodeDetail, query]
  );

  useEffect(() => {
    let timer: number | undefined;
    function stopPolling() {
      window.clearInterval(timer);
      timer = undefined;
    }
    function onVisibilityChange() {
      if (document.hidden) {
        stopPolling();
      } else if (timer === undefined) {
        refresh();
        timer = window.setInterval(refresh, 5000);
      }
    }
    if (!document.hidden) timer = window.setInterval(refresh, 5000);
    document.addEventListener("visibilitychange", onVisibilityChange);
    return () => {
      stopPolling();
      document.removeEventListener("visibilitychange", onVisibilityChange);
    };
  }, [refresh]);

  if (isLoading) return <Loading text="" />;
  if (error) return <div>{error}</div>;

  const isEmpty = Array.isArray(nodeDetail) && nodeDetail.length === 0;

  return (
    <Flex direction="column" gap="4" p="4" className="km-page-admin-index">
      <Header
        searchTerm={searchTerm}
        setSearchTerm={setSearchTerm}
        selectedNodes={selectedNodes}
        settings={settings}
        settingsLoading={settingsLoading}
      />

      {/* 勾选后出现的入口。选择是 uuid 列表而不是行号，所以 5 秒轮询换掉整个列表、搜索过滤
          或重新排序都不会把勾选移到别的节点上；已经不在列表里的 uuid 由批量页自己的
          present-node 过滤丢掉（BulkEditPage 的 effectiveSelection），不会被应用到别的节点。 */}
      <BulkEntry selectedNodes={selectedNodes} />

      {isEmpty ? (
        <EmptyNodesGuide />
      ) : (
        <NodeTable
          nodes={filteredNodes}
          filtered={query !== ""}
          selectedNodes={selectedNodes}
          setSelectedNodes={setSelectedNodes}
          settings={settings}
        />
      )}
    </Flex>
  );
};

export default NodeDetailsPage;
