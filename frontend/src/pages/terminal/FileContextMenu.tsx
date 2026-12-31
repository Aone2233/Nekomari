
import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent as ReactKeyboardEvent } from "react";
import { ChevronRight } from "lucide-react";
import { createPortal } from "react-dom";
import type { ReactNode } from "react";
import { focusTrail, restoreFocus } from "./dialogFocus";
import type { ContextMenuPosition } from "./terminalTypes";
import { nextMenuEntry } from "./fileMenu";

export interface ContextMenuItemConfig {
  key: string;
  label: string;
  icon?: ReactNode;
  onSelect?: () => void;
  disabled?: boolean;
  destructive?: boolean;
  submenu?: ContextMenuItemConfig[];
  separatorBefore?: boolean;
}

interface FileContextMenuProps {
  open: boolean;
  position: ContextMenuPosition | null;
  items: ContextMenuItemConfig[];
  /** What the entries act on. It is the name of the menu for a screen reader. */
  label: string;
  onOpenChange: (open: boolean) => void;
}

const entryClass = (item: ContextMenuItemConfig) =>
  `flex w-full min-w-0 items-center gap-2 rounded-[4px] border-0 bg-transparent px-2 py-1.5 text-left text-xs text-neutral-200 transition-colors hover:bg-neutral-800 hover:text-white focus-visible:bg-neutral-800 focus-visible:text-white focus-visible:outline-1 focus-visible:-outline-offset-1 focus-visible:outline-[#55a7e0] disabled:pointer-events-none disabled:opacity-40 ${
    item.destructive ? "text-red-400 hover:bg-red-500/15 hover:text-red-300 focus-visible:bg-red-500/15 focus-visible:text-red-300" : ""
  }`;

/** The entries of one menu that can be chosen. An open submenu has its own. */
const entriesOf = (menu: HTMLElement) =>
  Array.from(menu.querySelectorAll<HTMLElement>('[role="menuitem"]:enabled'))
    .filter((entry) => entry.closest('[role="menu"]') === menu);

const focusFirstEntry = (menu: HTMLElement) =>
  (entriesOf(menu)[0] ?? menu).focus({ preventScroll: true });

const moveFocus = (event: ReactKeyboardEvent<HTMLElement>) => {
  const menu = event.currentTarget;
  const entry = event.target as HTMLElement;
  // A key that a submenu has no use for passes through here too.
  if (entry.closest('[role="menu"]') !== menu) return;
  const entries = entriesOf(menu);
  const next = nextMenuEntry(event, entries.indexOf(entry), entries.map((item) => item.textContent ?? ""));
  if (next < 0) return;
  event.preventDefault();
  event.stopPropagation();
  entries[next].focus();
};

export function FileContextMenu({ open, position, items, label, onOpenChange }: FileContextMenuProps) {
  const menuRef = useRef<HTMLDivElement>(null);
  const [coords, setCoords] = useState<ContextMenuPosition | null>(null);
  const hasSubmenus = items.some((item) => item.submenu && item.submenu.length > 0);
  const shown = open && position !== null && items.length > 0;
  const byKeyboard = position?.byKeyboard === true;

  useEffect(() => {
    if (!open) return;
    const close = () => onOpenChange(false);
    const closeIfOutside = (event: PointerEvent) => {
      if (!menuRef.current || !menuRef.current.contains(event.target as Node)) {
        close();
      }
    };
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") close();
    };
    window.addEventListener("pointerdown", closeIfOutside);
    window.addEventListener("keydown", handleKeyDown);
    window.addEventListener("blur", close);
    window.addEventListener("resize", close);
    return () => {
      window.removeEventListener("pointerdown", closeIfOutside);
      window.removeEventListener("keydown", handleKeyDown);
      window.removeEventListener("blur", close);
      window.removeEventListener("resize", close);
    };
  }, [onOpenChange, open]);

  useLayoutEffect(() => {
    if (!open) return;
    const trail = focusTrail(document.activeElement);
    // The chosen item had the focus and is gone with the menu. A dialog that it opened
    // returns the focus to where it finds it, so give it back before that dialog looks.
    return () => {
      if (document.activeElement === document.body) restoreFocus(trail);
    };
  }, [open]);

  useLayoutEffect(() => {
    if (!open || !position || !menuRef.current) return;
    const rect = menuRef.current.getBoundingClientRect();
    const lowest = window.innerHeight - rect.height - 4;
    const y = position.above !== undefined && position.y > lowest ? position.above - rect.height : position.y;
    setCoords({
      x: Math.max(4, Math.min(position.x, window.innerWidth - rect.width - 4)),
      y: Math.max(4, Math.min(y, lowest)),
    });
  }, [items, open, position]);

  // The focus is in the menu while it is open, so that the keyboard can work it, and goes
  // back to where it was. A mouse has its own place in the menu: nothing is marked for it.
  useLayoutEffect(() => {
    const menu = menuRef.current;
    if (!shown || !menu) return;
    const opener = document.activeElement;
    if (byKeyboard) focusFirstEntry(menu);
    else menu.focus({ preventScroll: true });
    return () => {
      // The menu is gone by now. If the focus is not, an entry has given it to something else.
      if (document.activeElement === document.body && opener instanceof HTMLElement) {
        opener.focus({ preventScroll: true });
      }
    };
  }, [byKeyboard, shown]);

  if (!shown) {
    return null;
  }

  return (
    createPortal(
      <div
        ref={menuRef}
        role="menu"
        aria-label={label}
        tabIndex={-1}
        className={`pointer-events-auto fixed z-[100000] min-w-[170px] outline-none rounded-md border border-neutral-800 bg-[#161616] p-1 text-neutral-200 shadow-2xl backdrop-blur-md ${
          hasSubmenus
            ? "overflow-visible"
            : "max-h-[min(70vh,620px)] overflow-y-auto overscroll-contain"
        }`}
        style={{ left: coords?.x ?? position.x, top: coords?.y ?? position.y }}
        onClick={(event) => event.stopPropagation()}
        onPointerDown={(event) => event.stopPropagation()}
        onContextMenu={(event) => {
          event.preventDefault();
          event.stopPropagation();
        }}
        onKeyDown={(event) => {
          if (event.key === "Escape" || event.key === "Tab") {
            // Left to the browser, Tab would go on from the opener in Chromium, but in Firefox
            // from the end of the page, where the menu was.
            event.preventDefault();
            event.stopPropagation();
            onOpenChange(false);
          } else if (event.repeat && (event.key === "Enter" || event.key === " ")) {
            // Still held from opening the menu. It must not choose the first entry as well.
            event.preventDefault();
          } else {
            moveFocus(event);
          }
        }}
      >
        {items.map((item) => (
          <ContextMenuItem
            key={item.key}
            item={item}
            onOpenChange={onOpenChange}
          />
        ))}
      </div>,
      document.body,
    )
  );
}

function ContextMenuItem({
  item,
  depth = 0,
  onOpenChange,
}: {
  item: ContextMenuItemConfig;
  depth?: number;
  onOpenChange: (open: boolean) => void;
}) {
  const itemRef = useRef<HTMLDivElement>(null);
  const entryRef = useRef<HTMLButtonElement>(null);
  const submenuRef = useRef<HTMLDivElement>(null);
  const enterSubmenuRef = useRef(false);
  const [expanded, setExpanded] = useState(false);
  const [submenuPlacement, setSubmenuPlacement] = useState<{
    top: number;
    side: "left" | "right";
  } | null>(null);
  const closeTimerRef = useRef<number | null>(null);

  useEffect(() => () => {
    if (closeTimerRef.current !== null) {
      window.clearTimeout(closeTimerRef.current);
    }
  }, []);

  const openSubmenu = () => {
    if (item.disabled) return;
    if (closeTimerRef.current !== null) {
      window.clearTimeout(closeTimerRef.current);
      closeTimerRef.current = null;
    }
    setExpanded(true);
  };

  useLayoutEffect(() => {
    if (!expanded || !itemRef.current || !submenuRef.current) {
      setSubmenuPlacement(null);
      return;
    }
    const itemRect = itemRef.current.getBoundingClientRect();
    const submenuRect = submenuRef.current.getBoundingClientRect();
    const gap = 4;
    const side = itemRect.right + gap + submenuRect.width <= window.innerWidth - 4 ? "right" : "left";
    const preferredTop = itemRect.top - 5;
    const maxTop = Math.max(4, window.innerHeight - submenuRect.height - 4);
    const y = Math.max(4, Math.min(preferredTop, maxTop));
    setSubmenuPlacement({ top: y - itemRect.top, side });
  }, [expanded, item.submenu?.length]);

  // A submenu is hidden until it has its place, and what is hidden cannot take the focus.
  useLayoutEffect(() => {
    if (!submenuPlacement || !submenuRef.current || !enterSubmenuRef.current) return;
    enterSubmenuRef.current = false;
    focusFirstEntry(submenuRef.current);
  }, [submenuPlacement]);

  const enterSubmenu = () => {
    openSubmenu();
    if (submenuRef.current) focusFirstEntry(submenuRef.current);
    else enterSubmenuRef.current = true;
  };

  const closeSubmenu = () => {
    if (submenuRef.current?.contains(document.activeElement)) entryRef.current?.focus();
    setExpanded(false);
  };

  const scheduleCloseSubmenu = () => {
    if (closeTimerRef.current !== null) {
      window.clearTimeout(closeTimerRef.current);
    }
    closeTimerRef.current = window.setTimeout(() => {
      closeSubmenu();
      closeTimerRef.current = null;
    }, 80);
  };

  if (!item.submenu || item.submenu.length === 0) {
    return (
      <div>
        {item.separatorBefore && <div role="separator" className="my-1 h-px bg-neutral-800" />}
        <button
          type="button"
          role="menuitem"
          tabIndex={-1}
          disabled={item.disabled}
          className={entryClass(item)}
          onClick={() => {
            item.onSelect?.();
            onOpenChange(false);
          }}
        >
          {item.icon}
          <span className="min-w-0 truncate">{item.label}</span>
        </button>
      </div>
    );
  }

  return (
    <div
      ref={itemRef}
      className="relative"
      onMouseEnter={openSubmenu}
      onMouseLeave={scheduleCloseSubmenu}
      onKeyDown={(event) => {
        const inside = submenuRef.current?.contains(event.target as Node) ?? false;
        const keys = inside ? ["ArrowLeft", "Escape"] : ["ArrowRight", "Enter", " "];
        if (event.repeat || !keys.includes(event.key)) return;
        event.preventDefault();
        event.stopPropagation();
        if (inside) closeSubmenu();
        else enterSubmenu();
      }}
    >
      {item.separatorBefore && <div role="separator" className="my-1 h-px bg-neutral-800" />}
      <button
        ref={entryRef}
        type="button"
        role="menuitem"
        tabIndex={-1}
        aria-haspopup="menu"
        aria-expanded={expanded}
        disabled={item.disabled}
        className={entryClass(item)}
        onClick={(event) => {
          event.stopPropagation();
          setExpanded((value) => !value);
        }}
      >
        {item.icon}
        <span className="min-w-0 flex-1 truncate">{item.label}</span>
        <ChevronRight size={12} />
      </button>
      {expanded && (
        <div
          className="absolute z-[100001]"
          style={{
            top: submenuPlacement?.top ?? -5,
            ...(submenuPlacement?.side === "left"
              ? { right: "calc(100% + 4px)", paddingRight: 4 }
              : { left: "calc(100% + 4px)", paddingLeft: 4 }),
            visibility: submenuPlacement ? "visible" : "hidden",
          }}
          onMouseEnter={openSubmenu}
          onMouseLeave={scheduleCloseSubmenu}
        >
          <div
            ref={submenuRef}
            role="menu"
            aria-label={item.label}
            onKeyDown={moveFocus}
            className="relative max-h-[min(70vh,620px)] min-w-[130px] overflow-y-auto overscroll-contain rounded-md border border-neutral-800 bg-[#161616] p-1 shadow-2xl backdrop-blur-md"
          >
            {item.submenu.map((child) => (
              <ContextMenuItem
                key={child.key}
                item={child}
                depth={depth + 1}
                onOpenChange={onOpenChange}
              />
            ))}
          </div>
        </div>
      )}
    </div>
  );
}

export default FileContextMenu;
