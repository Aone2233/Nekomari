import { useState } from "react";
import type { ContextMenuPosition } from "./terminalTypes";

export function useContextMenu() {
  const [contextMenuPosition, setContextMenuPosition] = useState<ContextMenuPosition | null>(null);
  const [contextMenuOpen, setContextMenuOpen] = useState(false);

  return {
    contextMenuPosition,
    contextMenuOpen,
    // `buildItems` runs inside the animation frame that opens the menu, not
    // during render: a caller whose item list is expensive, or whose items
    // close over a ref, must not build them for a menu that stays shut.
    openContextMenu: (
      event: { clientX: number; clientY: number; preventDefault?: () => void },
      buildItems?: () => void,
    ) => {
      event.preventDefault?.();
      setContextMenuPosition({ x: event.clientX, y: event.clientY });
      requestAnimationFrame(() => {
        buildItems?.();
        setContextMenuOpen(true);
      });
    },
    // For a key or a button, which have an element instead of a mouse position. This one does
    // not wait for a frame: on Windows the browser sends its own `contextmenu` once the menu
    // key is released, and by then the menu has to have the focus to catch it.
    openContextMenuAt: (anchor: Element, byKeyboard: boolean, buildItems?: () => void) => {
      const { left, top, bottom } = anchor.getBoundingClientRect();
      setContextMenuPosition({ x: left, y: bottom + 2, above: top - 2, byKeyboard });
      buildItems?.();
      setContextMenuOpen(true);
    },
    closeContextMenu: () => setContextMenuOpen(false),
    setContextMenuOpen,
  };
}
