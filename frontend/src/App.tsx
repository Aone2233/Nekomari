import React, { useMemo } from "react";
import { Theme } from "@radix-ui/themes";
import {
  ThemeContext,
  THEME_DEFAULTS,
  type Appearance,
  type Colors,
} from "./contexts/ThemeContext";
import { useLocalStorage } from "./hooks/useLocalStorage";
import { useSystemTheme } from "./hooks/useSystemTheme";
// i18n 由入口在 createRoot 之前初始化（见 src/i18n/config 的 initI18n，入口是
// src/main.tsx 与 src/entries/*.tsx）：App 不参与初始化，也不该让静态 import 抢在它之前。
import { Suspense } from "react";
import { useLocation, useRoutes } from "react-router-dom";
import { routes } from "./routes";
import Loading from "./components/loading";
import { PublicInfoProvider } from "./contexts/PublicInfoProvider";
import { PWAInstallPrompt } from "./components/PWAInstallPrompt";
import { OfflineIndicator } from "./components/OfflineIndicator";
import { Toaster } from "./components/ui/sonner";
import { RPC2Provider } from "./contexts/RPC2Provider";
import { NodeListProvider } from "./contexts/NodeListProvider";
import { AccountProvider } from "./contexts/AccountProvider";
import { AdminSession } from "./components/admin/AdminSession";

export const App = () => {
  const restrictedPath = useLocation().pathname.toLowerCase().replace(/\/+$/, "");
  const isAdmin = restrictedPath === "/admin" || restrictedPath.startsWith("/admin/");
  const isRestrictedGuideRoute = [
    "/admin/database-migration",
    // Not a guide, but it too runs without a session and on the guides' own servers.
    "/admin/oauth-2fa",
    "/install",
    "/database-recovery",
  ].includes(restrictedPath);
  React.useEffect(() => {
    const params = new URLSearchParams(window.location.search);
    const tempKey = params.get("temp_key");

    if (tempKey) {
      document.cookie = `temp_key=${tempKey}; path=/; max-age=${60 * 60 * 24 * 365 * 100}`;
      params.delete("temp_key");
      window.history.replaceState(
        {},
        document.title,
        `${window.location.pathname}${params.toString() ? "?" + params.toString() : ""}`,
      );
    }
  }, []);
  const [appearance, setAppearance] = useLocalStorage<Appearance>(
    "appearance",
    THEME_DEFAULTS.appearance,
  );
  const [color, setColor] = useLocalStorage<Colors>(
    "color",
    THEME_DEFAULTS.color,
  );

  // Use the system theme hook to resolve "system" to actual theme
  const resolvedAppearance = useSystemTheme(appearance);

  React.useEffect(() => {
    const isDark = resolvedAppearance === "dark";
    document.documentElement.classList.toggle("dark", isDark);
  }, [resolvedAppearance]);

  const themeContextValue = useMemo(
    () => ({
      appearance,
      setAppearance,
      color,
      setColor,
    }),
    [appearance, setAppearance, color, setColor],
  );
  const routing = useRoutes(routes);
  const panel = (
    <RPC2Provider>
      <NodeListProvider>
        {routing}
        <PWAInstallPrompt />
      </NodeListProvider>
    </RPC2Provider>
  );
  return (
    <Suspense fallback={<Loading />}>
      <ThemeContext.Provider value={themeContextValue}>
        <Theme
          appearance={resolvedAppearance}
          accentColor={color}
          scaling="110%"
          className="theme-root"
          style={{
            backgroundColor: "transparent",
            minHeight: "100vh",
          }}
        >
          {isRestrictedGuideRoute ? (
            <>
              <Toaster />
              {routing}
            </>
          ) : (
            <PublicInfoProvider>
              <Toaster />
              <OfflineIndicator />
              {isAdmin ? <AccountProvider><AdminSession>{panel}</AdminSession></AccountProvider> : panel}
            </PublicInfoProvider>
          )}
        </Theme>
      </ThemeContext.Provider>
    </Suspense>
  );
};
