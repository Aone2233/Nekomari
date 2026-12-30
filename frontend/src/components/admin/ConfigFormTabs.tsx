import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { Box, Button, Flex, Heading, Tabs, Text } from "@radix-ui/themes";
import { useTranslation } from "react-i18next";
import {
  SettingCard,
  SettingCardLongTextInput,
  SettingCardSelect,
  SettingCardShortTextInput,
  SettingCardSwitch,
} from "@/components/admin/SettingCard";
import SelectorDialog from "@/components/SelectorDialog";
import { useNodeList } from "@/contexts/NodeListContext";
import { useRPC2Call } from "@/contexts/RPC2Context";
import type { I18nText } from "@/utils/i18nText";
import { plainHtml } from "@/utils/plainHtml";

export interface ConfigFormItem {
  key?: string;
  name?: I18nText;
  help?: I18nText;
  type?: string;
  options?: string;
  default?: unknown;
  required?: boolean;
}

interface Group {
  title?: I18nText;
  items: ConfigFormItem[];
}

interface ConfigSelectionOption {
  id: string;
  name: string;
  weight?: number;
}

interface PingTaskResponse {
  id?: number;
  name?: string;
  weight?: number;
}

const MAX_SELECTED_NAMES_LENGTH = 50;

// The form writes a selection as JSON text; the panel answers with the array itself.
function parseSelectionValue(value: unknown): string[] {
  try {
    const source = typeof value === "string" ? JSON.parse(value) : value;
    if (!Array.isArray(source)) return [];
    return source
      .filter(
        (item): item is string | number =>
          typeof item === "string" || typeof item === "number",
      )
      .map(String);
  } catch {
    return [];
  }
}

function serializeSelectionValue(type: "nodes" | "pingtasks", ids: string[]) {
  if (type === "nodes") return JSON.stringify(ids);
  return JSON.stringify(ids.map(Number));
}

function truncateSelectedNames(value: string) {
  if (value.length <= MAX_SELECTED_NAMES_LENGTH) return value;
  return `${value.slice(0, MAX_SELECTED_NAMES_LENGTH - 3)}...`;
}

function ConfigSelectionField({
  title,
  description,
  value,
  onValueChange,
  options,
  buttonLabel,
  dialogTitle,
  listLabel,
  type,
}: {
  title?: string;
  description?: string;
  value: unknown;
  onValueChange: (value: string) => void;
  options: ConfigSelectionOption[];
  buttonLabel: string;
  dialogTitle: string;
  listLabel: string;
  type: "nodes" | "pingtasks";
}) {
  const selectedIds = parseSelectionValue(value);
  const names = new Map(options.map((option) => [option.id, option.name]));
  const selectedNames = truncateSelectedNames(
    selectedIds.map((id) => names.get(id) || id).join(","),
  );
  const fieldDescription =
    description || selectedNames ? (
      <>
        {description}
        {description && selectedNames ? <br /> : null}
        {selectedNames}
      </>
    ) : undefined;

  return (
    <SettingCard title={title} description={fieldDescription}>
      <SettingCard.Action>
        <SelectorDialog
          value={selectedIds}
          onChange={(ids) => onValueChange(serializeSelectionValue(type, ids))}
          items={options}
          getId={(option) => option.id}
          getLabel={(option) => option.name}
          sortItems={(left, right) => (left.weight ?? 0) - (right.weight ?? 0)}
          title={dialogTitle}
          headerLabel={listLabel}
          className="km-config-selector-dialog"
          trigger={<Button>{buttonLabel}</Button>}
        />
      </SettingCard.Action>
    </SettingCard>
  );
}

// Keeps the text as it was typed. "1.0" is the number 1, and writing "1" back into the
// field would turn 1.05 into 15.
function ConfigNumberField({
  title,
  description,
  value,
  onValueChange,
}: {
  title?: string;
  description?: string;
  value: unknown;
  onValueChange: (value: number | undefined) => void;
}) {
  const [text, setText] = useState("");
  const shown = value === undefined ? "" : String(value);
  return (
    <SettingCardShortTextInput
      title={title}
      description={description}
      type="number"
      showSaveButton={false}
      value={text !== "" && Number(text) === value ? text : shown}
      onChange={(e) => {
        setText(e.target.value);
        onValueChange(e.target.value === "" ? undefined : Number(e.target.value));
      }}
    />
  );
}

// The theme or plugin supplies this text, and it may be a whole settings page in a frame.
function ConfigText({ html, runHtml }: { html: string; runHtml: boolean }) {
  const { t } = useTranslation();
  const plain = useMemo(() => (runHtml ? undefined : plainHtml(html)), [html, runHtml]);
  return (
    <>
      <Box
        className="km-config-textbox"
        dangerouslySetInnerHTML={{ __html: plain ? plain.html : html }}
      />
      {plain?.reduced && (
        <Text size="1" color="gray">
          {t(
            "plugin.config_text_reduced",
            "Shown without scripts, frames and styling, because the plugin is switched off or was not approved for them.",
          )}
        </Text>
      )}
    </>
  );
}

interface ConfigFormTabsProps {
  items: ConfigFormItem[];
  /** Whether HTML in the items may run, with the session of whoever opens the form. */
  runHtml: boolean;
  values: Record<string, any>;
  onValueChange: (key: string, value: any) => void;
  resolveText: (value?: I18nText) => string | undefined;
  /** titlearea 内容（页面标题 + 保存按钮），固定不动 */
  header?: ReactNode;
  /** scrollview 顶部提示（错误/空状态等） */
  notice?: ReactNode;
  /** scrollview 左侧栏（移动端在上方），随 scrollview 一起滚动 */
  sidebar?: ReactNode;
  /** scrollview 底部内容（如底部保存按钮） */
  footer?: ReactNode;
  className?: string;
  formClassName?: string;
  secretKeys?: ReadonlySet<string>;
}

const SPY_LINE_OFFSET = 16;

/**
 * main > titlearea + scrollview > configarea 结构：
 * - titlearea 固定不滚动，含 header 和分类 Tab（横向可滚动）
 * - scrollview 是独立滚动窗口，内部渲染 notice/sidebar/分组配置项/footer
 * - 滚动时自动高亮当前分组对应的 Tab
 */
const ConfigFormTabs = ({
  items,
  runHtml,
  values,
  onValueChange,
  resolveText,
  header,
  notice,
  sidebar,
  footer,
  className,
  formClassName,
  secretKeys,
}: ConfigFormTabsProps) => {
  const { t } = useTranslation();
  const { nodeList } = useNodeList();
  const { call } = useRPC2Call();
  const [pingTasks, setPingTasks] = useState<PingTaskResponse[]>([]);
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const sectionRefs = useRef<(HTMLDivElement | null)[]>([]);
  const rafRef = useRef<number | null>(null);
  const scrollEndTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const suppressSpyRef = useRef(false);

  const groups = useMemo(() => {
    const result: Group[] = [];
    let current: Group | null = null;
    let pendingTextboxes: ConfigFormItem[] = [];
    for (const item of items) {
      if (item.type === "title") {
        current = { title: item.name, items: pendingTextboxes };
        pendingTextboxes = [];
        result.push(current);
      } else if (item.type === "textbox" && !current) {
        pendingTextboxes.push(item);
      } else if (item.key || item.type === "textbox") {
        if (!current) {
          current = { title: undefined, items: pendingTextboxes };
          pendingTextboxes = [];
          result.push(current);
        }
        current.items.push(item);
      }
    }
    if (pendingTextboxes.length > 0) {
      if (result.length > 0) {
        result[0].items.unshift(...pendingTextboxes);
      } else {
        result.push({ title: undefined, items: pendingTextboxes });
      }
    }
    return result;
  }, [items]);
  const [tabSelection, setTabSelection] = useState<{
    groups: Group[];
    index: number;
  } | null>(null);
  const lastTabRef = useRef<{ groups: Group[]; index: number } | null>(null);

  const nodeOptions = useMemo<ConfigSelectionOption[]>(
    () =>
      (nodeList ?? []).map((node) => ({
        id: node.uuid,
        name: node.name,
        weight: node.weight,
      })),
    [nodeList],
  );
  const hasPingTaskFields = items.some((item) => item.type === "pingtasks");
  const pingTaskOptions = useMemo<ConfigSelectionOption[]>(
    () =>
      (hasPingTaskFields ? pingTasks : [])
        .filter((task) => task.id !== undefined)
        .map((task) => ({
          id: String(task.id),
          name: task.name || String(task.id),
          weight: task.weight,
        })),
    [pingTasks, hasPingTaskFields],
  );

  useEffect(() => {
    if (!hasPingTaskFields) return;
    let cancelled = false;
    void call<any, PingTaskResponse[]>("admin:getAllPingTasks")
      .then((result) => {
        if (!cancelled) setPingTasks(Array.isArray(result) ? result : []);
      })
      .catch(() => {
        if (!cancelled) setPingTasks([]);
      });
    return () => {
      cancelled = true;
    };
  }, [call, hasPingTaskFields]);

  useEffect(
    () => () => {
      if (rafRef.current !== null) cancelAnimationFrame(rafRef.current);
      if (scrollEndTimerRef.current !== null)
        clearTimeout(scrollEndTimerRef.current);
    },
    [],
  );

  const currentTab = Math.min(
    tabSelection?.groups === groups ? tabSelection.index : 0,
    Math.max(groups.length - 1, 0),
  );
  const hasTabs = groups.length > 1;

  const updateActiveFromScroll = useCallback(() => {
    const container = scrollRef.current;
    if (!container || groups.length === 0) return;
    const line = container.getBoundingClientRect().top + SPY_LINE_OFFSET;
    const sections = sectionRefs.current;
    let current = 0;
    for (let i = 0; i < sections.length; i++) {
      const el = sections[i];
      if (el && el.getBoundingClientRect().top <= line) current = i;
    }
    if (
      container.scrollTop + container.clientHeight >=
      container.scrollHeight - 2
    ) {
      current = sections.length - 1;
    }
    const previous =
      lastTabRef.current?.groups === groups ? lastTabRef.current.index : 0;
    if (current !== previous) {
      lastTabRef.current = { groups, index: current };
      setTabSelection({ groups, index: current });
    }
  }, [groups]);

  const resumeSpy = useCallback(() => {
    suppressSpyRef.current = false;
    updateActiveFromScroll();
  }, [updateActiveFromScroll]);

  const clearScrollEndTimer = () => {
    if (scrollEndTimerRef.current !== null) {
      clearTimeout(scrollEndTimerRef.current);
      scrollEndTimerRef.current = null;
    }
  };

  const handleScroll = useCallback(() => {
    if (suppressSpyRef.current) {
      clearScrollEndTimer();
      scrollEndTimerRef.current = setTimeout(resumeSpy, 120);
      return;
    }
    if (rafRef.current !== null) return;
    rafRef.current = requestAnimationFrame(() => {
      rafRef.current = null;
      updateActiveFromScroll();
    });
  }, [resumeSpy, updateActiveFromScroll]);

  const handleTabChange = (value: string) => {
    const index = Number(value);
    if (Number.isNaN(index)) return;
    suppressSpyRef.current = true;
    setTabSelection({ groups, index });
    lastTabRef.current = { groups, index };
    const el = sectionRefs.current[index];
    const container = scrollRef.current;
    if (el && container) {
      const containerRect = container.getBoundingClientRect();
      const elRect = el.getBoundingClientRect();
      container.scrollTo({
        top: container.scrollTop + (elRect.top - containerRect.top),
        behavior: "smooth",
      });
    }
    clearScrollEndTimer();
    scrollEndTimerRef.current = setTimeout(resumeSpy, 400);
  };

  const renderField = (item: ConfigFormItem, index: number) => {
    const title = resolveText(item.name);
    const description = resolveText(item.help);
    if (item.type === "textbox") {
      return <ConfigText key={`textbox-${index}`} html={title || ""} runHtml={runHtml} />;
    }

    const key = item.key!;
    const value = values[key];
    switch (item.type) {
      case "nodes":
        return (
          <Box key={key} id={key}>
            <ConfigSelectionField
              title={title}
              description={description}
              value={value}
              onValueChange={(nextValue) => onValueChange(key, nextValue)}
              options={nodeOptions}
              buttonLabel={t("common.select_nodes")}
              dialogTitle={title || t("common.select_nodes")}
              listLabel={t("common.server")}
              type="nodes"
            />
          </Box>
        );
      case "pingtasks":
        return (
          <Box key={key} id={key}>
            <ConfigSelectionField
              title={title}
              description={description}
              value={value}
              onValueChange={(nextValue) => onValueChange(key, nextValue)}
              options={pingTaskOptions}
              buttonLabel={t("common.select_ping_tasks")}
              dialogTitle={title || t("common.select_ping_tasks")}
              listLabel={t("common.name")}
              type="pingtasks"
            />
          </Box>
        );
      case "switch":
        return (
          <Box key={key} id={key}>
            <SettingCardSwitch
              title={title}
              description={description}
              defaultChecked={!!value}
              onChange={(checked) => onValueChange(key, checked)}
            />
          </Box>
        );
      case "select": {
        const options = (item.options || "")
          .split(",")
          .map((o) => o.trim())
          .filter(Boolean)
          .map((o) => ({ value: o }));
        return (
          <Box key={key} id={key}>
            <SettingCardSelect
              title={title}
              description={description}
              value={value}
              options={options}
              OnSave={(v) => onValueChange(key, v)}
              label={value !== undefined ? String(value) : t("common.select")}
            />
          </Box>
        );
      }
      case "number":
        return (
          <Box key={key} id={key}>
            <ConfigNumberField
              title={title}
              description={description}
              value={value}
              onValueChange={(nextValue) => onValueChange(key, nextValue)}
            />
          </Box>
        );
      case "richtext":
        return (
          <Box key={key} id={key}>
            <SettingCardLongTextInput
              title={title}
              description={description}
              defaultValue={value !== undefined ? String(value) : ""}
              showSaveButton={false}
              onChange={(e) => onValueChange(key, e.target.value)}
            />
          </Box>
        );
      case "string":
      default:
        return (
          <Box key={key} id={key}>
            <SettingCardShortTextInput
              title={title}
              description={description}
              type={secretKeys?.has(key) ? "password" : "text"}
              autoComplete={secretKeys?.has(key) ? "new-password" : undefined}
              value={value !== undefined ? String(value) : ""}
              required={item.required}
              showSaveButton={false}
              onChange={(e) => onValueChange(key, e.target.value)}
            />
          </Box>
        );
    }
  };

  const renderSections = () =>
    groups.map((group, index) => (
      <Box
        key={index}
        ref={(el) => {
          sectionRefs.current[index] = el;
        }}
      >
        {group.title && (
          <Heading size="3">
            {resolveText(group.title) || t("common.title")}
          </Heading>
        )}
        <Flex direction="column" gap="3" className="mt-5 mb-3">
          {group.items.map(renderField)}
        </Flex>
      </Box>
    ));

  return (
    <Flex direction="column" className={`h-full min-h-0 ${className}`}>
      {/* titlearea：固定顶部，不随滚动移动 */}
      <Box className="shrink-0 mb-5">
        <Flex direction="column" gap="3">
          {header}
          {hasTabs && (
            <Tabs.Root
              value={String(currentTab)}
              onValueChange={handleTabChange}
            >
              <Tabs.List className="km-config-form-tabs-list overflow-x-auto">
                {groups.map((group, index) => (
                  <Tabs.Trigger
                    key={index}
                    value={String(index)}
                    className="shrink-0 whitespace-nowrap"
                  >
                    {group.title
                      ? resolveText(group.title) || t("common.title")
                      : t("settings.general.title")}
                  </Tabs.Trigger>
                ))}
              </Tabs.List>
            </Tabs.Root>
          )}
        </Flex>
      </Box>

      {/* scrollview：独立滚动窗口，内容（configarea）在其中滚动 */}
      <Box
        ref={scrollRef}
        onScroll={handleScroll}
        className="min-h-0 flex-1 overflow-y-auto overscroll-contain"
      >
        {notice}
        {sidebar ? (
          <Flex
            direction={{ initial: "column", md: "row" }}
            gap="4"
            align="start"
          >
            <Box className="w-full shrink-0 md:w-64">{sidebar}</Box>
            <Flex
              direction="column"
              gap="3"
              className={`min-w-0 flex-1 ${formClassName}`}
            >
              {renderSections()}
            </Flex>
          </Flex>
        ) : (
          <Flex direction="column" gap="3" className={formClassName}>
            {renderSections()}
          </Flex>
        )}
        {footer}
      </Box>
    </Flex>
  );
};

export default ConfigFormTabs;
