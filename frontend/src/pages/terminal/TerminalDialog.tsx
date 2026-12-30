import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from "react";
import * as Dialog from "@radix-ui/react-dialog";
import { useTranslation } from "react-i18next";

import { focusTrail, focusWhileReading, restoreFocus } from "./dialogFocus";
import { shouldSubmitOnEnter } from "./dialogKeys";

const dialogSurface =
  "w-full rounded-[6px] border border-[#454545] bg-[#252526] text-[#cccccc] shadow-2xl";
// An outline, because it also shows in forced colours (Windows high contrast), which
// replace the colours of borders and backgrounds.
const focusRing =
  "focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-[#55a7e0]";
const secondaryButton =
  `inline-flex h-7 items-center justify-center rounded-[4px] border border-[#3c3c3c] bg-transparent px-3 text-xs text-[#cccccc] hover:bg-[#2a2d2e] ${focusRing}`;
const dangerButton =
  `inline-flex h-7 items-center justify-center rounded-[4px] border-0 bg-[#a1260d] px-3 text-xs text-white hover:bg-[#c42b1c] aria-disabled:opacity-60 ${focusRing}`;
const primaryButton =
  `inline-flex h-7 items-center justify-center rounded-[4px] border-0 bg-[#007acc] px-3 text-xs text-white hover:bg-[#0062a3] aria-disabled:opacity-60 ${focusRing}`;

export interface DialogField {
  key: string;
  label?: string;
  placeholder?: string;
  value: string;
  /** Makes the field a combobox. `null` while the list is not known yet, which is not an empty list. */
  suggestions?: string[] | null;
  /** What is wrong with the value, if anything. Asked when the dialog is confirmed. */
  validate?: (value: string) => string | undefined;
  onChange: (value: string) => void;
  onSelectSuggestion?: (value: string) => void;
}

export interface TerminalDialogProps {
  open: boolean;
  title: string;
  description?: string;
  fields?: DialogField[];
  secondaryLabel?: string;
  confirmLabel?: string;
  cancelLabel?: string;
  destructive?: boolean;
  submitting?: boolean;
  selectSubmits?: boolean;
  autoHighlight?: boolean;
  onSecondary?: () => void;
  onSubmit: () => void;
  onCancel: () => void;
  onCloseAutoFocus?: (event: Event) => void;
}

/** The message once it has stayed the same for a moment, so that typing is not talked over. */
function useSettled(message: string) {
  const [settled, setSettled] = useState("");
  useEffect(() => {
    const timer = window.setTimeout(() => setSettled(message), 500);
    return () => window.clearTimeout(timer);
  }, [message]);
  return settled;
}

export function TerminalDialog({
  open,
  title,
  description,
  fields = [],
  secondaryLabel,
  confirmLabel,
  cancelLabel,
  destructive = false,
  submitting = false,
  selectSubmits = false,
  autoHighlight = false,
  onSecondary,
  onSubmit,
  onCancel,
  onCloseAutoFocus,
}: TerminalDialogProps) {
  const { t } = useTranslation();
  const firstInputRef = useRef<HTMLInputElement>(null);
  const confirmRef = useRef<HTMLButtonElement>(null);
  const cancelRef = useRef<HTMLButtonElement>(null);
  const contentRef = useRef<HTMLDivElement>(null);
  const returnTrailRef = useRef<HTMLElement[]>([]);
  // Whether a screen reader has taken the focus off a button of this dialog, see `onBlur`.
  const readerRef = useRef(false);
  const descriptionId = useId();
  const fieldId = useId();
  const [activeField, setActiveField] = useState<string | null>(null);
  const [activeSuggestion, setActiveSuggestion] = useState(-1);
  const [refusedField, setRefusedField] = useState<string | null>(null);
  const firstFieldKey = fields[0]?.key ?? null;
  // Sentinel for the open/field reset below. It starts at `null` (not at the
  // current values) because the effect's mount invocation was NOT a no-op: a
  // dialog can be mounted already open, and the state it seeds
  // (`activeField: null`, `activeSuggestion: -1`) only matches the effect's
  // write when there is no first field. `open` is part of the guard because it
  // is part of the effect's dependency set — closing and reopening the same
  // dialog must reset the selection again.
  const [resetKey, setResetKey] = useState<{ open: boolean; firstFieldKey: string | null } | null>(null);

  useLayoutEffect(() => {
    if (!open) return;
    const handleFocusedEscape = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || !(event.target instanceof Element) ||
        event.target.closest('[role="dialog"], [role="alertdialog"]') !== contentRef.current || !contentRef.current) return;
      event.stopPropagation();
      if (event.isComposing || event.defaultPrevented) return;
      event.preventDefault();
      onCancel();
    };
    window.addEventListener("keydown", handleFocusedEscape, true);
    return () => window.removeEventListener("keydown", handleFocusedEscape, true);
  }, [open, onCancel]);

  const activeSuggestions = useMemo(
    () => fields.find((item) => item.key === activeField)?.suggestions?.slice(0, 24) ?? null,
    [activeField, fields],
  );
  const suggestionCount = activeSuggestions?.length ?? 0;

  const selectedIndex = activeSuggestion >= 0 && activeSuggestion < suggestionCount
    ? activeSuggestion
    : autoHighlight && suggestionCount > 0 ? 0 : -1;

  // What a screen reader would miss, because it changes while the focus stays where it is.
  const status = useSettled(
    !open ? ""
      : submitting ? t("file_manager.working", "Working...")
        : activeSuggestions ? t("file_manager.search_results", {
          count: suggestionCount,
          defaultValue: `${suggestionCount} results`,
        }) : "",
  );

  // Reset the field selection while rendering when the dialog opens or its
  // field set changes. This is React's documented "adjust state during render"
  // pattern and replaces the synchronous setState the effect used to perform;
  // the only semantic difference is that the effect painted one frame with the
  // stale selection before its reset committed, and this removes that frame.
  // This also runs while the dialog is closed, where the effect returned early;
  // that is deliberate and unobservable, because closing and reopening runs this
  // reset again before anything can read the selection.
  if (resetKey === null || resetKey.open !== open || resetKey.firstFieldKey !== firstFieldKey) {
    setResetKey({ open, firstFieldKey });
    setActiveField(firstFieldKey);
    setActiveSuggestion(-1);
    setRefusedField(null);
  }

  const isInput = fields.length > 0;
  const hasPopup = fields.some((field) => field.suggestions !== undefined);

  const submit = () => {
    if (submitting) return;
    const refused = fields.findIndex((field) => field.validate?.(field.value));
    setRefusedField(fields[refused]?.key ?? null);
    if (refused < 0) onSubmit();
    else document.getElementById(`${fieldId}-${refused}`)?.focus();
  };

  return (
    <Dialog.Root open={open} onOpenChange={(nextOpen) => { if (!nextOpen) onCancel(); }}>
      <Dialog.Portal>
        {/* A click beside the dialog does not close it, so it must not take the focus out of it either. */}
        <Dialog.Overlay className="fixed inset-0 z-[100010] bg-black/60" onMouseDown={(event) => event.preventDefault()} />
        <Dialog.Content
          ref={contentRef}
          // The list of suggestions may reach beyond the dialog. Without one, the dialog
          // scrolls when the window is too low for it, for example at 400% zoom.
          className={`fixed left-1/2 top-[12vh] z-[100011] h-fit w-[calc(100%-2rem)] -translate-x-1/2 ${hasPopup ? "overflow-visible" : "max-h-[calc(88dvh-1rem)] scroll-py-3 overflow-y-auto overscroll-contain"} ${isInput ? "max-w-[440px]" : "max-w-[320px]"} ${dialogSurface} max-w-[92vw]`}
          role={isInput ? "dialog" : "alertdialog"}
          aria-modal="true"
          aria-describedby={description ? descriptionId : undefined}
          onEscapeKeyDown={(event) => {
            // Prevent the editor's document/window handlers from acting on the same Escape.
            event.stopImmediatePropagation();
          }}
          onOpenAutoFocus={(event) => {
            returnTrailRef.current = focusTrail(document.activeElement);
            readerRef.current = false;
            event.preventDefault();
            (isInput ? firstInputRef : destructive || submitting ? cancelRef : confirmRef).current?.focus();
          }}
          onCloseAutoFocus={(event) => {
            // An action or another dialog may have deliberately taken focus
            // before Radix's asynchronous close callback runs.
            const active = document.activeElement;
            if (active && active !== document.body && active !== document.documentElement && active.isConnected) {
              event.preventDefault();
            }
            onCloseAutoFocus?.(event);
            if (event.defaultPrevented) return;
            event.preventDefault();
            const trail = returnTrailRef.current;
            if (!readerRef.current) {
              restoreFocus(trail);
              return;
            }
            // Orca first deals with the dialog that has gone. Whatever has the focus by then counts
            // as having had it all along, and Orca does not say that you are back there.
            window.setTimeout(() => {
              if (document.activeElement === document.body) restoreFocus(trail);
            }, 100);
          }}
          onPointerDownOutside={(event) => event.preventDefault()}
          onFocus={({ target, relatedTarget }) => {
            // Radix moves the focus from the last control to the first without scrolling to it.
            // What is under the mouse stays there, or the click that gives the focus would miss it.
            if (relatedTarget && !target.matches(":hover")) target.scrollIntoView({ block: "nearest" });
            // The suggestions cover the buttons, so they go once the focus is no longer in a
            // field. On blur would be too early: Radix takes the focus when elements vanish
            // while nothing has it.
            if (!(target instanceof HTMLInputElement)) setActiveField(null);
          }}
          onBlur={({ target, relatedTarget }) => {
            // A menu hands the focus back to its button once it has faded out, and by then the
            // dialog has it. The dialog keeps it, but this is where it has to return it to.
            if (relatedTarget?.matches('[aria-haspopup="menu"]')) returnTrailRef.current = focusTrail(relatedTarget);
            // Orca moves its cursor to the text it reads, and the browser takes the focus off the
            // button for that. Enter would do nothing then, although Orca has just named the button.
            // Not for a field: closing the keyboard of a phone takes the focus off it as well.
            if (!relatedTarget && target instanceof HTMLButtonElement) {
              window.setTimeout(() => {
                if (document.activeElement !== document.body) return;
                readerRef.current = true;
                focusWhileReading(target);
              });
            }
          }}
          onKeyDown={(event) => {
            if (event.nativeEvent.isComposing) return;
            // A button's Enter belongs to that button, even when a suggestion is highlighted.
            const confirmKey = shouldSubmitOnEnter(event, { submitting, destructive });
            const input = event.target instanceof HTMLInputElement ? event.target : null;
            if (event.key === "Enter" && input && selectedIndex >= 0) {
              event.preventDefault();
              if (submitting) return;
              const field = fields.find((item) => item.key === activeField);
              const suggestion = activeSuggestions?.[selectedIndex];
              if (field && suggestion) {
                field.onChange(suggestion);
                field.onSelectSuggestion?.(suggestion);
                setActiveSuggestion(selectedIndex);
                if (selectSubmits) onSubmit();
              }
              return;
            }
            if (confirmKey) {
              event.preventDefault();
              submit();
              return;
            }
            if (input && !submitting && suggestionCount > 0 && (event.key === "ArrowDown" || event.key === "ArrowUp")) {
              event.preventDefault();
              const nextIndex = event.key === "ArrowDown"
                ? (selectedIndex + 1) % suggestionCount
                : (Math.max(0, selectedIndex) - 1 + suggestionCount) % suggestionCount;
              setActiveSuggestion(nextIndex);
              const listId = input.getAttribute("aria-controls");
              document.getElementById(`${listId}-${nextIndex}`)?.scrollIntoView({ block: "nearest" });
            }
          }}
        >
          <div className="px-4 pb-3 pt-4">
            <Dialog.Title className="text-sm font-medium text-[#eeeeee]">{title}</Dialog.Title>
            {description && (
              <Dialog.Description id={descriptionId} className="mt-2 text-xs leading-5 text-[#bdbdbd] wrap-anywhere">{description}</Dialog.Description>
            )}
            {fields.length > 0 && (
              <div className="mt-3 grid gap-3">
                {fields.map((field, fieldIndex) => {
                  const suggestions = activeField === field.key ? activeSuggestions ?? [] : [];
                  const inputId = `${fieldId}-${fieldIndex}`;
                  const listId = `${inputId}-suggestions`;
                  const errorId = `${inputId}-error`;
                  const name = field.label || field.placeholder || title;
                  const error = refusedField === field.key ? field.validate?.(field.value) : undefined;
                  const hasSuggestions = field.suggestions !== undefined;
                  const expanded = suggestions.length > 0;
                  return (
                    <div key={field.key} className="block text-xs text-[#bdbdbd]">
                      {field.label && <label htmlFor={inputId} className="mb-1 block">{field.label}</label>}
                      {/* Above the field, because the suggestions cover what is below it. */}
                      {error && <p id={errorId} role="alert" className="mb-1 text-[#f48771]">{error}</p>}
                      <div className="relative">
                        <input
                          id={inputId}
                          role={hasSuggestions ? "combobox" : undefined}
                          aria-label={field.label ? undefined : name}
                          aria-invalid={error ? true : undefined}
                          aria-describedby={error ? errorId : undefined}
                          aria-autocomplete={hasSuggestions ? "list" : undefined}
                          aria-controls={hasSuggestions ? listId : undefined}
                          aria-expanded={hasSuggestions ? expanded : undefined}
                          aria-activedescendant={expanded && selectedIndex >= 0 ? `${listId}-${selectedIndex}` : undefined}
                          ref={fieldIndex === 0 ? firstInputRef : undefined}
                          value={field.value}
                          placeholder={field.placeholder}
                          onFocus={() => {
                            setActiveField(field.key);
                            setActiveSuggestion(-1);
                          }}
                          onChange={(event) => {
                            field.onChange(event.target.value);
                            setActiveSuggestion(-1);
                          }}
                          className={`h-8 w-full rounded-[4px] border border-[#7a7a7a] bg-[#1e1e1e] px-2 text-xs text-[#eeeeee] ${focusRing}`}
                        />
                        {hasSuggestions && (
                          <div
                            id={listId}
                            role="listbox"
                            aria-label={name}
                            hidden={!expanded}
                            // The focus stays in the field. Browsers would let Tab stop at a list that
                            // scrolls, and a click move the focus to an option or the scrollbar.
                            tabIndex={-1}
                            onMouseDown={(event) => event.preventDefault()}
                            className="absolute inset-x-0 top-full z-10 mt-1 max-h-[min(55vh,480px,calc(88dvh-9rem))] overflow-y-auto overscroll-contain rounded-md border border-neutral-800 bg-[#161616] p-1 shadow-2xl"
                          >
                            {suggestions.map((suggestion, index) => (
                              <button
                                key={suggestion}
                                id={`${listId}-${index}`}
                                role="option"
                                aria-selected={index === selectedIndex}
                                tabIndex={-1}
                                type="button"
                                disabled={submitting}
                                className={`block w-full rounded-[4px] border-0 px-2 py-1.5 text-left text-xs transition-colors wrap-anywhere ${
                                  index === selectedIndex
                                    ? "bg-[#264f78] text-white outline-1 -outline-offset-1 outline-[#55a7e0]"
                                    : "bg-transparent text-neutral-200 hover:bg-neutral-800 hover:text-white"
                                }`}
                                // Not `onMouseEnter`: that also fires when the list appears or scrolls
                                // under a mouse nobody touches, and takes the highlight from the keyboard.
                                onMouseMove={(event) => {
                                  if (event.movementX || event.movementY) setActiveSuggestion(index);
                                }}
                                onClick={() => {
                                  field.onChange(suggestion);
                                  field.onSelectSuggestion?.(suggestion);
                                  setActiveSuggestion(-1);
                                  if (selectSubmits) onSubmit();
                                }}
                              >
                                {suggestion}
                              </button>
                            ))}
                          </div>
                        )}
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
          <div className="flex items-center justify-end gap-2 border-t border-[#2b2b2b] px-3 py-3">
            <button ref={cancelRef} type="button" className={secondaryButton} onClick={onCancel}>
              {cancelLabel ?? t("common.cancel", "Cancel")}
            </button>
            {/* `aria-disabled`, because a button that is disabled drops the focus it has. */}
            {secondaryLabel && onSecondary && (
              <button
                type="button"
                className={dangerButton}
                aria-disabled={submitting}
                onClick={submitting ? undefined : onSecondary}
              >
                {secondaryLabel}
              </button>
            )}
            <button
              ref={confirmRef}
              type="button"
              aria-disabled={submitting}
              className={destructive && !isInput && !onSecondary ? dangerButton : primaryButton}
              onClick={submit}
            >
              {confirmLabel ?? t("common.confirm", "Confirm")}
            </button>
          </div>
          <div role="status" className="sr-only">{status}</div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}

export default TerminalDialog;
