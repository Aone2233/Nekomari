import type {
  Active,
  Announcements,
  Over,
  ScreenReaderInstructions,
} from "@dnd-kit/core";
import type { TFunction } from "i18next";

type ReorderItem = { id: string; name: string };

/**
 * What a screen reader is told while a row of a list is moved.
 *
 * The defaults of `@dnd-kit/core` are English in every language and read out the
 * internal ID. These say the name and the position the row would get.
 *
 * `enabled` is false when the list cannot be reordered (any more). A row that was
 * picked up before that is not moved when it is dropped, so it must not be
 * announced as dropped either.
 */
export function reorderAccessibility(
  t: TFunction,
  items: ReorderItem[],
  enabled: boolean,
): { announcements: Announcements; screenReaderInstructions: ScreenReaderInstructions } {
  const describe =
    (key: "over" | "dropped" | "cancelled") =>
    ({ active, over }: { active: Active; over?: Over | null }) => {
      const position = (id: unknown) => items.findIndex((item) => item.id === id);
      const item = items[position(active.id)];
      // Deleted by somebody else in the meantime: nothing is moved.
      if (!item) return undefined;
      return t(`reorder.${enabled ? key : "cancelled"}`, {
        name: item.name,
        position: position(over?.id ?? active.id) + 1,
        total: items.length,
      });
    };
  return {
    screenReaderInstructions: { draggable: t("reorder.instructions") },
    announcements: {
      // Followed at once by the first onDragOver, which says where the row is.
      onDragStart: () => undefined,
      onDragOver: describe("over"),
      onDragEnd: describe("dropped"),
      onDragCancel: describe("cancelled"),
    },
  };
}
