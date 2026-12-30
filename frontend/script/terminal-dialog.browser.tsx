import { useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import i18next from "i18next";
import { I18nextProvider } from "react-i18next";
import TerminalDialog from "../src/pages/terminal/TerminalDialog";
import "../src/global.css";

// The real strings, in the language that ?lang= names.
const lng = new URLSearchParams(location.search).get("lang") ?? "en";
const { default: translation } = await import(`../src/i18n/locales/${lng}.json`);
const i18n = i18next.createInstance();
await i18n.init({ lng, resources: { [lng]: { translation } }, interpolation: { escapeValue: false } });

// Without a place where a line could break.
const longPath = `/srv/${"averylongname".repeat(16)}`;
/** What the quick open dialog suggests for a value. `null` stands for a list that is still on its way. */
const suggestionsFor = (value: string) => {
  if (value === "loading") return null;
  if (value === "none") return [];
  if (value === "long") return [longPath];
  return value.startsWith("many") ? Array.from({ length: 24 }, (_, index) => `file-${index}`) : ["alpha.txt", "beta.txt"];
};
const mustBeNumber = (value: string) => /^\d+$/.test(value) ? undefined : "Enter a number.";

export function Fixture() {
  const [kind, setKind] = useState<
    "quick" | "delete" | "nested" | "removed" | "unmount" | "transfer" | "permissions" | "save" | null
  >(null);
  const [mode, setMode] = useState("0644");
  const [owner, setOwner] = useState("1000");
  const [child, setChild] = useState(false);
  const [immediateChild, setImmediateChild] = useState(false);
  const [triggerVisible, setTriggerVisible] = useState(true);
  const [busy, setBusy] = useState(false);
  const [live, setLive] = useState(true);
  const [value, setValue] = useState("");
  const [selected, setSelected] = useState("");
  const [submitted, setSubmitted] = useState(0);
  const [cancelled, setCancelled] = useState(0);
  const [closed, setClosed] = useState(0);
  const [outerEscape, setOuterEscape] = useState(0);
  useEffect(() => {
    const handler = (event: KeyboardEvent) => {
      if (event.key === "Escape") setOuterEscape((count) => count + 1);
    };
    window.addEventListener("keydown", handler);
    return () => window.removeEventListener("keydown", handler);
  }, []);
  useEffect(() => {
    const finish = () => { setBusy(false); setKind(null); };
    window.addEventListener("fixture-saved", finish);
    return () => window.removeEventListener("fixture-saved", finish);
  }, []);
  const close = () => { setCancelled((count) => count + 1); setKind(null); };

  return (
    <main>
      <button type="button" data-testid="outside" onClick={() => setKind("quick")}>Open quick</button>
      <button type="button" data-testid="delete" onClick={() => setKind("delete")}>Open delete</button>
      <button type="button" data-testid="nested" onClick={() => setKind("nested")}>Open nested</button>
      <button type="button" data-testid="transfer" onClick={() => setKind("transfer")}>Open transfer</button>
      <button type="button" data-testid="transfer-target">Post-submit target</button>
      <section aria-label="Files" tabIndex={-1}>
        {triggerVisible && (
          <button type="button" data-testid="removed" onClick={() => setKind("removed")}>
            Open and remove trigger on close
          </button>
        )}
      </section>
      <button type="button" data-testid="permissions" onClick={() => setKind("permissions")}>Open permissions</button>
      <button type="button" data-testid="save" onClick={() => setKind("save")}>Open save</button>
      <button type="button" data-testid="unmount" onClick={() => setKind("unmount")}>Open unmount dialog</button>
      <button type="button" data-testid="busy" onClick={() => setBusy((current) => !current)}>Toggle busy</button>
      <output data-testid="results" data-submit={submitted} data-cancel={cancelled} data-selected={selected} data-outer-escape={outerEscape} data-closed={closed} />
      <TerminalDialog
        open={kind === "quick"}
        title="Quick open"
        description="Choose a file"
        fields={[{
          key: "path", placeholder: "File path", value, onChange: setValue,
          suggestions: suggestionsFor(value), onSelectSuggestion: setSelected,
          validate: (current) => current.endsWith("/") ? "Choose a file." : undefined,
        }]}
        autoHighlight
        selectSubmits
        submitting={busy}
        onSubmit={() => setSubmitted((count) => count + 1)}
        onCancel={close}
        onCloseAutoFocus={() => setClosed((count) => count + 1)}
      />
      <TerminalDialog
        open={kind === "delete" || kind === "removed"}
        title="Delete item"
        description="This cannot be undone."
        destructive
        confirmLabel="Delete"
        submitting={busy}
        onSubmit={() => { setSubmitted((count) => count + 1); setKind(null); }}
        onCancel={() => { if (kind === "removed") setTriggerVisible(false); close(); }}
      />
      <TerminalDialog
        open={kind === "permissions"}
        title="Permissions"
        description={`Path: ${longPath}`}
        fields={[
          { key: "mode", label: "Mode", value: mode, onChange: setMode, validate: mustBeNumber },
          { key: "owner", label: "Owner", value: owner, onChange: setOwner, validate: mustBeNumber },
          { key: "group", placeholder: "Group name", value: "", onChange: () => {} },
          { key: "note", value: "", onChange: () => {} },
        ]}
        onSubmit={() => setSubmitted((count) => count + 1)}
        onCancel={close}
      />
      <TerminalDialog
        open={kind === "save"}
        title="Save changes?"
        secondaryLabel={i18n.t("file_manager.editor.dont_save")}
        confirmLabel={i18n.t("file_manager.editor.save_all")}
        submitting={busy}
        onSecondary={() => setSelected("discarded")}
        onSubmit={() => { setSubmitted((count) => count + 1); setBusy(true); }}
        onCancel={close}
      />
      <TerminalDialog
        open={kind === "nested"}
        title="Parent dialog"
        secondaryLabel="Open child"
        onSecondary={() => { setChild(true); setImmediateChild(true); }}
        onSubmit={() => setSubmitted((count) => count + 1)}
        onCancel={() => {
          if (immediateChild) {
            setSubmitted((count) => count + 100);
            return;
          }
          close();
        }}
      />
      <TerminalDialog
        open={child}
        title="Child dialog"
        destructive
        onSubmit={() => setSubmitted((count) => count + 1)}
        onCancel={() => { setImmediateChild(false); setChild(false); }}
      />
      {live && (
        <TerminalDialog
          open={kind === "unmount"}
          title="Unmount on confirm"
          onSubmit={() => setLive(false)}
          onCancel={() => setKind(null)}
        />
      )}
      <TerminalDialog
        open={kind === "transfer"}
        title="Submit and focus another control"
        onSubmit={() => {
          setKind(null);
          setTimeout(() => document.querySelector<HTMLElement>('[data-testid="transfer-target"]')?.focus(), 0);
        }}
        onCancel={close}
      />
    </main>
  );
}

createRoot(document.getElementById("root")!).render(<I18nextProvider i18n={i18n}><Fixture /></I18nextProvider>);
