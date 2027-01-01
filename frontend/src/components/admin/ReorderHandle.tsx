import type { useSortable } from "@dnd-kit/sortable";
import { MenuIcon } from "lucide-react";
import { useTranslation } from "react-i18next";
import { useIsMobile } from "@/hooks/use-mobile";

/**
 * The handle that moves a row of an admin list, by pointer, touch or keyboard.
 *
 * Callers wrap it in `RequireRole`: the order is operator-level on the server.
 */
export const ReorderHandle = ({
  name,
  sortable: { attributes, listeners },
  blockedBy,
}: {
  /** What is moved, as the user knows it. */
  name: string;
  sortable: Pick<ReturnType<typeof useSortable>, "attributes" | "listeners">;
  /** Why the list cannot be reordered now, and the ID of the element that says so. */
  blockedBy?: { id: string; text: string };
}) => {
  const { t } = useTranslation();
  const isMobile = useIsMobile();
  return (
    // On a plain button Orca keeps the arrow keys, which move the row, for itself.
    <div role="toolbar" aria-label={name} className="inline-flex">
      <button
        type="button"
        {...attributes}
        {...listeners}
        // dnd-kit would have it read as "sortable", in English in every language.
        aria-roledescription={undefined}
        // Not `disabled`: it stays in the tab order, so that the reason can be read.
        aria-disabled={blockedBy ? true : undefined}
        aria-describedby={blockedBy?.id ?? attributes["aria-describedby"]}
        className={`p-2 rounded transition-colors select-none ${
          blockedBy
            ? "cursor-not-allowed opacity-50"
            : "cursor-move touch-none hover:bg-accent-a3"
        }`}
        title={
          blockedBy?.text ??
          (isMobile ? t("admin.nodeTable.dragToReorder") : undefined)
        }
      >
        <MenuIcon size={isMobile ? 18 : 16} color="var(--gray-8)" />
        <span className="sr-only">{t("reorder.move", { name })}</span>
      </button>
    </div>
  );
};
