import { Checkbox } from "@radix-ui/themes";

/**
 * The node-list selection controls.
 *
 * They exist to feed the bulk editor (`BulkEntry` → `/admin/bulk`), whose page is
 * operator-level. A tier that cannot open that page must not be offered the
 * checkbox that leads to it, so both the per-row box and the select-all box live
 * here and are rendered through one `<RequireRole minRole="operator">` in
 * NodeTable — one control with one identity, rather than two anonymous
 * `<Checkbox>` elements a reviewer has to reason about separately.
 */

export const RowSelectCheckbox = ({
  checked,
  onCheckedChange,
}: {
  checked: boolean;
  onCheckedChange: (checked: boolean) => void;
}) => <Checkbox checked={checked} onCheckedChange={(value) => onCheckedChange(!!value)} />;

export const SelectAllCheckbox = ({
  checked,
  onCheckedChange,
}: {
  checked: boolean;
  onCheckedChange: (checked: boolean) => void;
}) => (
  <Checkbox
    data-testid="select-all"
    checked={checked}
    onCheckedChange={(value) => onCheckedChange(!!value)}
  />
);
