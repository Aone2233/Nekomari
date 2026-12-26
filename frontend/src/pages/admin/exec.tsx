import { useState, useRef, useEffect, useLayoutEffect, useMemo, type CSSProperties, type KeyboardEvent } from "react";
import Loading from "@/components/loading";
import { useNodeDetails } from "@/contexts/NodeDetailsContext";
import { NodeDetailsProvider } from "@/contexts/NodeDetailsProvider";
import { useTranslation } from "react-i18next";
import {
    Button,
    Card,
    Flex,
    Text,
    Separator,
    Badge,
    TextField
} from "@radix-ui/themes";
import { Play, AlertCircle, CheckCircle2, Copy, Clock } from "lucide-react";
import { toast } from "sonner";
import NodeSelector from "@/components/NodeSelector";
import { SettingCardCollapse } from "@/components/admin/SettingCard";
import ExecHistory from "./ExecHistory";
import { isApiSuccess } from "@/lib/apiResponse";

interface TaskResult {
    task_id: string;
    client: string;
    client_info: {
        uuid: string;
        name: string;
        [key: string]: any;
    };
    result: string;
    exit_code: number | null;
    finished_at: string | null;
    created_at: string;
    /**
     * 轮询被本地超时停掉了，而服务端【没有】说这个任务已经结束。
     *
     * 这个字段存在是因为以前那条超时分支会伪造数据：它给一个还没结束的任务写上
     * `finished_at: now` 与 `exit_code: -1`，再把 `result` 覆盖成超时标记。
     * 于是界面上出现一个服务端从未报告过的完成时间，和一个看起来像真实退出码的 -1，
     * 而任务真实的输出被丢掉了 —— 这是在「用来对全队执行命令」的页面上写数据，
     * 不只是写 UI 状态。
     */
    polling_stopped?: boolean;
}

interface ExecResponse {
    success?: boolean;
    task_id?: string;
    clients?: string[];
    message?: string;
    // 新的响应格式
    status?: string;
    data?: {
        task_id: string;
    };
}

interface TaskResultResponse {
    success?: boolean;
    results?: TaskResult[];
    message?: string;
    // 新的响应格式
    status?: string;
    data?: TaskResult[];
}

const COMMAND_EDITOR_ID = "remote-exec-command-editor";
const COMMAND_EDITOR_COLLAPSED_LINES = 3;
const COMMAND_EDITOR_LINE_HEIGHT_VAR = "--command-editor-line-height";
const COMMAND_EDITOR_VERTICAL_PADDING_VAR = "--command-editor-vertical-padding";
const COMMAND_EDITOR_COLLAPSED_HEIGHT = `calc(${COMMAND_EDITOR_COLLAPSED_LINES} * var(${COMMAND_EDITOR_LINE_HEIGHT_VAR}) + var(${COMMAND_EDITOR_VERTICAL_PADDING_VAR}))`;
const COMMAND_EDITOR_LINE_NUMBER_LIMIT = 500;

const parsePixelValue = (value: string) => {
    const parsedValue = Number.parseFloat(value);
    return Number.isFinite(parsedValue) ? parsedValue : 0;
};

const getCommandEditorBorderHeight = (element: HTMLElement | null) => {
    if (!element) {
        return 0;
    }

    const style = window.getComputedStyle(element);
    return parsePixelValue(style.borderTopWidth) + parsePixelValue(style.borderBottomWidth);
};

const getCommandEditorCollapsedHeight = (textarea: HTMLTextAreaElement, editor: HTMLElement | null) => {
    const style = window.getComputedStyle(textarea);
    const lineHeight = parsePixelValue(style.lineHeight);
    const verticalPadding = parsePixelValue(style.paddingTop) + parsePixelValue(style.paddingBottom);

    return COMMAND_EDITOR_COLLAPSED_LINES * lineHeight + verticalPadding + getCommandEditorBorderHeight(editor);
};

const ExecPage = () => {
    return (
        <NodeDetailsProvider>
            <ExecContent />
        </NodeDetailsProvider>
    );
};

const ExecContent = () => {
    const { t } = useTranslation();
    const { nodeDetail, isLoading, error } = useNodeDetails();
    const [command, setCommand] = useState("");
    const [selectedNodes, setSelectedNodes] = useState<string[]>([]);
    const [executing, setExecuting] = useState(false);
    const [results, setResults] = useState<TaskResult[]>([]);
    const [taskId, setTaskId] = useState<string | null>(null);
    const [polling, setPolling] = useState(false);
    const [commandFocused, setCommandFocused] = useState(false);
    const [twoFaEnabled, setTwoFaEnabled] = useState(false);
    const [twoFaCode, setTwoFaCode] = useState("");

    // 使用 useRef 来保存轮询相关的引用
    const pollingIntervalRef = useRef<ReturnType<typeof setInterval> | null>(null);
    const pollingTimeoutRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const commandTextareaRef = useRef<HTMLTextAreaElement | null>(null);
    const commandEditorRef = useRef<HTMLDivElement | null>(null);
    const commandLineGutterRef = useRef<HTMLDivElement | null>(null);

    const commandLineCount = useMemo(() => {
        return command === "" ? 1 : command.split("\n").length;
    }, [command]);

    const commandLineLabels = useMemo(() => {
        if (commandFocused) {
            const renderedLineCount = Math.min(commandLineCount, COMMAND_EDITOR_LINE_NUMBER_LIMIT);
            const labels = Array.from({ length: renderedLineCount }, (_, index) => String(index + 1));

            if (commandLineCount > renderedLineCount) {
                labels.push(`+${commandLineCount - renderedLineCount}`);
            }

            return labels;
        }

        if (commandLineCount <= COMMAND_EDITOR_COLLAPSED_LINES) {
            return Array.from({ length: commandLineCount }, (_, index) => String(index + 1));
        }

        const visibleNumberedLines = COMMAND_EDITOR_COLLAPSED_LINES - 1;
        const remainingLines = commandLineCount - visibleNumberedLines;
        return [
            ...Array.from({ length: visibleNumberedLines }, (_, index) => String(index + 1)),
            `+${remainingLines}`,
        ];
    }, [commandFocused, commandLineCount]);

    // The editor height is measured from the DOM, so it is written straight back
    // to the element below instead of round-tripping through React state.
    const commandEditorStyle = useMemo<CSSProperties>(() => ({
        [COMMAND_EDITOR_LINE_HEIGHT_VAR]: "1.5rem",
        [COMMAND_EDITOR_VERTICAL_PADDING_VAR]: "1.5rem",
        maxHeight: commandFocused ? "60vh" : COMMAND_EDITOR_COLLAPSED_HEIGHT,
    }), [commandFocused]);

    // 清理轮询的函数
    const clearPolling = () => {
        if (pollingIntervalRef.current) {
            clearInterval(pollingIntervalRef.current);
            pollingIntervalRef.current = null;
        }
        if (pollingTimeoutRef.current) {
            clearTimeout(pollingTimeoutRef.current);
            pollingTimeoutRef.current = null;
        }
        setPolling(false);
    };

    // 组件卸载时清理轮询
    useEffect(() => {
        return () => {
            clearPolling();
        };
    }, []);

    useEffect(() => {
        fetch("/api/me")
            .then((response) => response.json())
            .then((data) => {
                setTwoFaEnabled(Boolean(data?.["2fa_enabled"]));
            })
            .catch(() => {
                setTwoFaEnabled(false);
            });
    }, []);

    useLayoutEffect(() => {
        const textarea = commandTextareaRef.current;
        if (!textarea) {
            return;
        }

        const editor = commandEditorRef.current;

        if (!commandFocused) {
            textarea.scrollTop = 0;
            if (commandLineGutterRef.current) {
                commandLineGutterRef.current.scrollTop = 0;
            }
            if (editor) {
                editor.style.height = COMMAND_EDITOR_COLLAPSED_HEIGHT;
            }
            return;
        }

        textarea.style.height = "0px";

        const measuredHeight = textarea.scrollHeight + getCommandEditorBorderHeight(editor);
        const collapsedHeight = getCommandEditorCollapsedHeight(textarea, editor);

        if (editor) {
            editor.style.height = `${Math.max(collapsedHeight, measuredHeight)}px`;
        }
        textarea.style.height = "100%";
    }, [command, commandFocused]);

    if (isLoading) {
        return <Loading />;
    }

    if (error) {
        return <div className="text-red-500">{error}</div>;
    }

    // 轮询任务结果
    const pollTaskResult = async (taskId: string) => {
        try {
            const response = await fetch(`/api/admin/task/${taskId}/result`);
            if (!response.ok) {
                throw new Error(`HTTP error! status: ${response.status}`);
            }

            const data: TaskResultResponse = await response.json();
            let taskResults: TaskResult[] | undefined;

            // 支持旧格式和新格式
            if (data.success && data.results) {
                taskResults = data.results;
            } else if (isApiSuccess(response, data) && data.data) {
                taskResults = data.data;
            }

            if (taskResults) {
                setResults(taskResults);

                // 检查是否所有任务都已完成
                const allCompleted = taskResults.every(result => result.finished_at !== null);
                if (allCompleted) {
                    clearPolling();
                    toast.success(t("exec.allCompleted", "所有任务执行完成"));
                }
            }
        } catch (err) {
            console.error("轮询任务结果失败:", err);
            clearPolling();
        }
    };

    // 开始轮询
    const startPolling = (taskId: string) => {
        // 先清理之前的轮询
        clearPolling();

        setPolling(true);

        // 首次立即执行
        pollTaskResult(taskId);

        // 设置定时轮询
        pollingIntervalRef.current = setInterval(() => {
            pollTaskResult(taskId);
        }, 2000);

        // 60秒后停止轮询，并把「还没结束的任务」标成【轮询已停止】——
        // 不是「已完成」，也不是「超时失败」。服务端的 finished_at / exit_code / result
        // 一律不动：这个任务可能在第 70 秒成功结束，而界面不该在那一刻之前编出一个结果。
        pollingTimeoutRef.current = setTimeout(() => {
            setResults(prevResults =>
                prevResults.map(result =>
                    result.finished_at === null
                        ? { ...result, polling_stopped: true }
                        : result
                )
            );
            clearPolling();
            toast.warning(t("exec.pollingStopped", "已停止轮询：任务可能仍在运行"));
        }, 60000);
    };

    const executeCommand = async () => {
        if (!command.trim()) {
            toast.error(t("exec.errors.emptyCommand"));
            return;
        }

        if (selectedNodes.length === 0) {
            toast.error(t("exec.errors.noNodes"));
            return;
        }

        if (twoFaEnabled && !twoFaCode.trim()) {
            toast.error(t("account.otp_empty_error"));
            return;
        }

        // 清理之前的轮询
        clearPolling();

        setExecuting(true);
        setResults([]);
        setTaskId(null);

        try {
            const response = await fetch("/api/admin/task/exec", {
                method: "POST",
                headers: {
                    "Content-Type": "application/json",
                },
                body: JSON.stringify({
                    // Remote exec treats whitespace as script content, so preserve the user's exact input.
                    command,
                    clients: selectedNodes,
                    "2fa_code": twoFaCode,
                }),
            });

            if (!response.ok) {
                const errorData = await response.json().catch(() => ({}));
                throw new Error(errorData.message || `HTTP error! status: ${response.status}`);
            }

            const data: ExecResponse = await response.json();

            if (data.success && data.task_id) {
                setTaskId(data.task_id);
                setTwoFaCode("");
                toast.success(t("exec.taskStarted"));
                startPolling(data.task_id);
            } else if (isApiSuccess(response, data) && data.data?.task_id) {
                setTaskId(data.data.task_id);
                setTwoFaCode("");
                toast.success(t("exec.taskStarted"));
                startPolling(data.data.task_id);
            } else {
                throw new Error(data.message);
            }
        } catch (err) {
            const errorMessage = err instanceof Error ? err.message : t("common.unknownError");
            toast.error(errorMessage);
        } finally {
            setExecuting(false);
        }
    };

    const handleCommandKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
        if (event.key !== "Enter" || event.shiftKey || event.nativeEvent.isComposing) {
            return;
        }

        event.preventDefault();
        if (!executing) {
            executeCommand();
        }
    };

    const copyOutput = (output: string) => {
        navigator.clipboard.writeText(output);
        toast.success(t("common.success"));
    };

    const getSelectedNodeNames = () => {
        return selectedNodes.map(uuid => {
            const node = nodeDetail.find(n => n.uuid === uuid);
            return node ? node.name : uuid;
        }).join(", ");
    };

    // 超时不再是一个「结果」：轮询停下时我们只标 polling_stopped，服务端的
    // result / exit_code / finished_at 一律照原样显示。这里因此不再需要哨兵值。
    const displayResultText = (result: TaskResult) => result.result;

    const getTaskStatus = (result: TaskResult) => {
        if (result.finished_at === null && result.polling_stopped) {
            // 与「运行中」分开：轮询已经停了，所以界面不再刷新，但任务未必结束。
            return { status: "polling-stopped", color: "orange" as const, text: t("exec.status.pollingStopped", "轮询已停止") };
        }
        if (result.finished_at === null) {
            return { status: "running", color: "blue" as const, text: t("exec.status.running") };
        }
        if (result.exit_code === 0) {
            return { status: "success", color: "green" as const, text: t("common.success") };
        }
        return { status: "failed", color: "red" as const, text: t("common.error") };
    };

    return (
        <div className="km-page-admin-exec km-exec-header p-4 flex flex-col gap-3">
            {/* 页面标题 */}
            <div>
                <h1 className="text-2xl font-bold">{t("exec.title")}</h1>
                <Text size="2" color="gray" className="mt-1">
                    {t("exec.description")}
                </Text>
            </div>

            <Separator size="4" />

            {/* 命令输入区域 */}
            <Card className="km-exec-editor-card p-6">
                <Flex direction="column" gap="4">

                    <label htmlFor={COMMAND_EDITOR_ID} className="text-xl font-bold">
                        {t("exec.command")}
                    </label>
                    <div
                        ref={commandEditorRef}
                        className="grid grid-cols-[3.75rem_minmax(0,1fr)] overflow-hidden rounded-md border border-[var(--gray-a7)] bg-[var(--color-surface)] transition-[height,border-color,box-shadow] duration-200 focus-within:border-[var(--accent-8)] focus-within:shadow-[0_0_0_1px_var(--accent-8)]"
                        style={commandEditorStyle}
                    >
                        <div
                            ref={commandLineGutterRef}
                            aria-hidden="true"
                            className="km-exec-editor-gutter select-none overflow-hidden border-r border-[var(--gray-a5)] bg-[var(--gray-2)] px-2 text-right font-mono text-xs text-[var(--gray-11)] [line-height:var(--command-editor-line-height)] [padding-bottom:calc(var(--command-editor-vertical-padding)/2)] [padding-top:calc(var(--command-editor-vertical-padding)/2)]"
                        >
                            {commandLineLabels.map((label, index) => (
                                <div
                                    key={`${label}-${index}`}
                                    className={label.startsWith("+") ? "font-medium text-[var(--accent-11)]" : undefined}
                                >
                                    {label}
                                </div>
                            ))}
                        </div>
                        <textarea
                            id={COMMAND_EDITOR_ID}
                            ref={commandTextareaRef}
                            value={command}
                            onChange={(e) => setCommand(e.target.value)}
                            onFocus={() => setCommandFocused(true)}
                            onBlur={() => setCommandFocused(false)}
                            onKeyDown={handleCommandKeyDown}
                            onScroll={(event) => {
                                if (commandLineGutterRef.current) {
                                    commandLineGutterRef.current.scrollTop = event.currentTarget.scrollTop;
                                }
                            }}
                            placeholder={t("exec.commandPlaceholder")}
                            rows={COMMAND_EDITOR_COLLAPSED_LINES}
                            wrap="soft"
                            spellCheck={false}
                            className="km-exec-editor-input h-full w-full resize-none border-0 bg-transparent px-3 font-mono text-sm text-[var(--gray-12)] outline-none placeholder:text-[var(--gray-9)] [line-height:var(--command-editor-line-height)] [padding-bottom:calc(var(--command-editor-vertical-padding)/2)] [padding-top:calc(var(--command-editor-vertical-padding)/2)]"
                            style={{
                                maxHeight: commandFocused ? "60vh" : COMMAND_EDITOR_COLLAPSED_HEIGHT,
                                overflowY: commandFocused ? "auto" : "hidden",
                                overflowWrap: "break-word",
                                whiteSpace: "pre-wrap",
                            }}
                        />
                    </div>


                    <div>
                        <SettingCardCollapse title={t("exec.selectNodes")} defaultOpen>
                            <NodeSelector
                                value={selectedNodes}
                                onChange={setSelectedNodes}
                                className="min-h-[200px]"
                            />
                        </SettingCardCollapse>
                        {selectedNodes.length > 0 && (
                            <Text size="2" color="gray" className="mt-2">
                                {t("exec.selectedNodes", "已选择节点")}: {getSelectedNodeNames()}
                            </Text>
                        )}
                    </div>

                    <Flex justify="end" gap="2">
                        {twoFaEnabled ? (
                            <TextField.Root
                                className="w-32"
                                type="number"
                                placeholder="2FA"
                                value={twoFaCode}
                                onChange={(e) => setTwoFaCode((e.target as HTMLInputElement).value)}
                            />
                        ) : null}
                        <Button
                            onClick={executeCommand}
                            disabled={executing || !command.trim() || selectedNodes.length === 0 || (twoFaEnabled && !twoFaCode.trim())}
                        >
                            {executing ? (
                                <>
                                    <div className="animate-spin rounded-full h-4 w-4 border-2 border-current border-t-transparent" />
                                    {t("exec.executing")}
                                </>
                            ) : (
                                <>
                                    <Play size={16} />
                                    {t("exec.execute")}
                                </>
                            )}
                        </Button>
                    </Flex>
                </Flex>
            </Card>

            {/* 执行结果区域 */}
            {results.length > 0 && (
                <Card className="km-exec-output p-6">
                    <Flex direction="column" gap="4">
                        <Flex justify="between" align="center">
                            <Text size="4" weight="medium">
                                {t("exec.results", "执行结果")}
                            </Text>
                            {taskId && (
                                <Text size="2" color="gray">
                                    Task ID: {taskId}
                                </Text>
                            )}
                        </Flex>

                        <div className="space-y-4">
                            {results.map((result) => {
                                const status = getTaskStatus(result);
                                return (
                                    <Card key={result.client} className="p-4">
                                        <Flex direction="column" gap="3">
                                            {/* 节点信息和状态 */}
                                            <label className="text-xl font-medium">
                                                {nodeDetail.find(n => n.uuid === result.client)?.name || result.client}
                                            </label>
                                            <Flex justify="between" align="center">
                                                <Flex align="center" gap="2">
                                                    <Text weight="medium">{result.client_info.name}</Text>
                                                    <Badge
                                                        color={status.color}
                                                        variant="soft"
                                                    >
                                                        {status.status === "running" ? (
                                                            <>
                                                                <div className="animate-spin rounded-full h-3 w-3 border-2 border-current border-t-transparent" />
                                                                {status.text}
                                                            </>
                                                        ) : status.status === "success" ? (
                                                            <>
                                                                <CheckCircle2 size={12} />
                                                                {status.text}
                                                            </>
                                                        ) : status.status === "timeout" ? (
                                                            <>
                                                                <Clock size={12} />
                                                                {status.text}
                                                            </>
                                                        ) : (
                                                            <>
                                                                <AlertCircle size={12} />
                                                                {status.text}
                                                            </>
                                                        )}
                                                    </Badge>
                                                    {result.exit_code !== null && (
                                                        <Text size="1" color="gray">
                                                            Exit Code: {result.exit_code}
                                                        </Text>
                                                    )}
                                                </Flex>

                                                {result.result && (
                                                    <Button
                                                        variant="ghost"
                                                        size="1"
                                                        onClick={() => copyOutput(displayResultText(result))}
                                                        title={t("common.copy", "Copy")}
                                                        aria-label={t("common.copy", "Copy")}
                                                    >
                                                        <Copy size={14} />
                                                    </Button>
                                                )}
                                            </Flex>

                                            {/* 时间信息 */}
                                            {/* <Flex gap="4" className="text-sm text-gray-500">
                                                <Text size="1" color="gray">
                                                    创建时间: {new Date(result.created_at).toLocaleString()}
                                                </Text>
                                                {result.finished_at && (
                                                    <Text size="1" color="gray">
                                                        完成时间: {new Date(result.finished_at).toLocaleString()}
                                                    </Text>
                                                )}
                                            </Flex> */}

                                            {/* 输出内容 */}
                                            {result.result && (
                                                <div className="bg-[var(--gray-2)] rounded-md p-3 font-mono text-sm overflow-x-auto">
                                                    <pre className="whitespace-pre-wrap">{displayResultText(result)}</pre>
                                                </div>
                                            )}
                                        </Flex>
                                    </Card>
                                );
                            })}
                        </div>

                        {/* 轮询状态提示 */}
                        {polling && (
                            <Flex align="center" justify="between" className="text-sm text-gray-500">
                                <Flex align="center" gap="2">
                                    <div className="animate-spin rounded-full h-4 w-4 border-2 border-current border-t-transparent" />
                                    <Text size="2" color="gray">
                                        {t("exec.status.polling")}
                                    </Text>
                                </Flex>
                                <Button
                                    variant="soft"
                                    size="1"
                                    onClick={clearPolling}
                                >
                                    {t("exec.stopPolling")}
                                </Button>
                            </Flex>
                        )}

                        {/* 轮询已停但任务未必结束：给出恢复轮询的入口，而不是留一个假结果 */}
                        {!polling && taskId && results.some(r => r.polling_stopped) && (
                            <Flex align="center" justify="between" className="text-sm text-gray-500">
                                <Text size="2" color="gray">
                                    {t("exec.pollingStoppedHint", "轮询已停止，这些任务可能仍在运行")}
                                </Text>
                                <Button
                                    variant="soft"
                                    size="1"
                                    onClick={() => startPolling(taskId)}
                                >
                                    {t("exec.resumePolling", "继续轮询")}
                                </Button>
                            </Flex>
                        )}
                    </Flex>
                </Card>
            )}
            <ExecHistory />
        </div>
    );
};

export default ExecPage;
