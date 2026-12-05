import type { Role } from "@/contexts/AccountContext";

export interface MenuItem {
  labelKey: string;
  path: string;
  icon: string;
  children?: MenuItem[];
  newTab?: boolean;
  bottom?: boolean;
  /**
   * Lowest tier that may see this entry. Omitted means everyone who can reach
   * the admin shell, which is `admin` today. The list mirrors
   * web/rpc/jsonrpc/admin.tiers.go: hiding an entry the server allows is a bug,
   * and showing one it refuses is a page of `Permission denied`.
   */
  minRole?: Role;
}
