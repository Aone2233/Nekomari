import type { TFunction } from "i18next";
import type { KeyboardEvent as ReactKeyboardEvent } from "react";

/**
 * What the right-click menus of the file manager and its editor need to work without a
 * mouse. It is apart from `FileContextMenu`, which draws them, so that `npm test` can
 * cover it without a browser.
 */

/** The part of a keyboard event that decides. */
export type MenuKeyStroke = {
  key: string;
  ctrlKey?: boolean;
  altKey?: boolean;
  metaKey?: boolean;
  shiftKey?: boolean;
};

/**
 * Whether a key asks for what a right click opens: the menu key, or Shift+F10 on a keyboard
 * without one. Browsers send a `contextmenu` event for both, but not on macOS.
 */
export function isMenuKey({ key, ctrlKey, altKey, metaKey, shiftKey }: MenuKeyStroke): boolean {
  if (ctrlKey || altKey || metaKey) return false;
  return shiftKey ? key === "F10" : key === "ContextMenu";
}

/**
 * The entry a key moves to in a menu, or -1 if the key is not for moving. `labels` are the
 * entries that can be chosen; `current` is the one that has the focus, or -1 while the menu
 * itself has it.
 */
export function nextMenuEntry(stroke: MenuKeyStroke, current: number, labels: readonly string[]): number {
  const last = labels.length - 1;
  if (last < 0) return -1;
  switch (stroke.key) {
    case "ArrowDown":
      return current < last ? current + 1 : 0;
    case "ArrowUp":
      return current > 0 ? current - 1 : last;
    case "Home":
      return 0;
    case "End":
      return last;
  }
  // A character moves on to the next entry that starts with it. A space chooses the entry.
  if (stroke.key.length !== 1 || stroke.key === " " || stroke.ctrlKey || stroke.altKey || stroke.metaKey) return -1;
  const character = stroke.key.toLowerCase();
  for (let step = 1; step <= labels.length; step += 1) {
    const index = (current + step) % labels.length;
    if (labels[index].trim().toLowerCase().startsWith(character)) return index;
  }
  return -1;
}

/**
 * With Ctrl or Cmd a click adds a file to the selection, and with Shift a range. The space bar
 * clicks as well, but Firefox leaves these keys out of its click, so this makes one that has
 * them. Returns whether the key was meant for that.
 */
export function selectWithSpace(event: ReactKeyboardEvent<HTMLElement>): boolean {
  const { ctrlKey, metaKey, shiftKey } = event;
  if (event.key !== " " || !(ctrlKey || metaKey || shiftKey)) return false;
  event.preventDefault();
  if (!event.repeat) {
    event.currentTarget.dispatchEvent(
      new MouseEvent("click", { bubbles: true, cancelable: true, ctrlKey, metaKey, shiftKey }),
    );
  }
  return true;
}

/** The name of a menu says what its entries act on. Without files that is the folder. */
export function fileMenuLabel(t: TFunction, files: readonly { name: string }[]): string {
  if (files.length === 0) return t("file_manager.folder_actions", "Folder actions");
  if (files.length > 1) {
    return t("file_manager.selection_actions", {
      count: files.length,
      defaultValue: `Actions for ${files.length} selected items`,
    });
  }
  return t("file_manager.row_actions", {
    name: files[0].name,
    defaultValue: `Actions for ${files[0].name}`,
  });
}
