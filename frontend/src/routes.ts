// routes.js
import { lazy } from "react";
import type { RouteObject } from "react-router-dom";
import React from "react";
import { Navigate } from "react-router-dom";

const Index = lazy(() => import("./pages/Index"));
const loadServers = () => import("./pages/admin");
const loadDashboard = () => import("./pages/admin/dashboard");
const AdminLayout = lazy(() => {
  const layout = import("./pages/admin/_layout");
  const path = window.location.pathname.toLowerCase().replace(/\/+$/, "");
  const landing = path === "/admin/servers" ? loadServers : path === "/admin" || path === "/admin/dashboard" ? loadDashboard : null;
  return landing ? Promise.all([layout, landing()]).then(([module]) => module) : layout;
});
const Admin = lazy(loadServers);
const Dashboard = lazy(loadDashboard);
const NotFound = lazy(() => import("./pages/404"));

export const routes: RouteObject[] = [
  {
    path: "/",
    element: React.createElement(lazy(() => import("./pages/_layout"))),
    children: [
      { index: true, element: React.createElement(Index) },
      {
        path: "instance/:uuid",
        element: React.createElement(lazy(() => import("./pages/instance"))),
      },
      {
        path: "plugin/:short/*",
        element: React.createElement(lazy(() => import("./pages/plugin_page"))),
      },
      // Public sharing keeps its standalone entry: an installed theme replaces
      // this public layout. The panel-owned /admin routes below remain available.
    ],
  },
  {
    path: "/admin/database-migration",
    element: React.createElement(
      lazy(() => import("./pages/database_migration")),
    ),
  },
  {
    path: "/admin/oauth-2fa",
    element: React.createElement(lazy(() => import("./pages/oauth_2fa"))),
  },
  {
    path: "/install",
    element: React.createElement(lazy(() => import("./pages/install"))),
  },
  {
    path: "/database-recovery",
    element: React.createElement(
      lazy(() => import("./pages/database_recovery")),
    ),
  },
  {
    path: "/admin",
    element: React.createElement(AdminLayout),
    children: [
      { index: true, element: React.createElement(Navigate, { to: "/admin/dashboard", replace: true }) },
      {
        path: "dashboard",
        element: React.createElement(Dashboard),
      },
      {
        path: "servers",
        element: React.createElement(Admin),
      },
      {
        path: "servers/:uuid/charts",
        element: React.createElement(lazy(() => import("./pages/admin/NodeCharts"))),
      },
      {
        path: "uptime-history",
        element: React.createElement(lazy(() => import("./pages/admin/uptime-history"))),
      },
      {
        path: "certificates",
        element: React.createElement(lazy(() => import("./pages/admin/certificates"))),
      },
      {
        path: "sla",
        element: React.createElement(lazy(() => import("./pages/admin/sla"))),
      },
      {
        path: "bulk",
        element: React.createElement(lazy(() => import("./pages/bulk"))),
      },
      {
        path: "maintenance",
        element: React.createElement(lazy(() => import("./pages/maintenance"))),
      },
      {
        path: "config",
        element: React.createElement(lazy(() => import("./pages/config"))),
      },
      {
        path: "forecast",
        element: React.createElement(lazy(() => import("./pages/forecast"))),
      },
      {
        path: "theme_managed",
        element: React.createElement(
          lazy(() => import("./pages/admin/theme_managed.tsx"))
        ),
      },
      {
        path: "theme_raw",
        element: React.createElement(
          lazy(() => import("./pages/admin/theme_raw.tsx"))
        ),
      },
      {
        path: "themes",
        element: React.createElement(
          lazy(() => import("./pages/admin/settings/_layout"))
        ),
        children: [
          {
            index: true,
            element: React.createElement(
              lazy(() => import("./pages/admin/themes"))
            ),
          },
        ],
      },
      {
        path: "theme",
        element: React.createElement(Navigate, {
          to: "/admin/themes",
          replace: true,
        }),
      },
      {
        path: "plugins",
        element: React.createElement(
          lazy(() => import("./pages/admin/plugins"))
        ),
      },
      {
        path: "plugins/config",
        element: React.createElement(
          lazy(() => import("./pages/admin/plugin_config"))
        ),
      },
      {
        path: "plugin-page",
        element: React.createElement(
          lazy(() => import("./pages/admin/plugin_page"))
        ),
      },
      {
        path: "market/themes",
        element: React.createElement(
          lazy(() => import("./pages/admin/market/themes"))
        ),
      },
      {
        path: "market/plugins",
        element: React.createElement(
          lazy(() => import("./pages/admin/market/plugins"))
        ),
      },
      {
        path: "sessions",
        element: React.createElement(
          lazy(() => import("./pages/admin/sessions"))
        ),
      },
      {
        path: "account",
        element: React.createElement(
          lazy(() => import("./pages/admin/account"))
        ),
      },
      {
        // Accounts and roles. Admin-only on the server and hidden from the menu
        // for lower tiers; the page itself explains the refusal if reached.
        path: "users",
        element: React.createElement(
          lazy(() => import("./pages/admin/users"))
        ),
      },
      {
        path: "settings",
        element: React.createElement(
          lazy(() => import("./pages/admin/settings/_layout"))
        ),
        children: [
          {
            index: true,
            element: React.createElement(Navigate, {
              to: "/admin/settings/site",
              replace: true,
            }),
          },
          {
            path: "site",
            element: React.createElement(
              lazy(() => import("./pages/admin/settings/site"))
            ),
          },
          {
            path: "theme",
            element: React.createElement(Navigate, {
              to: "/admin/themes",
              replace: true,
            }),
          },
          {
            path: "custom",
            element: React.createElement(
              lazy(() => import("./pages/admin/settings/custom"))
            ),
          },
          {
            path: "sign-on",
            element: React.createElement(
              lazy(() => import("./pages/admin/settings/sign-on"))
            ),
          },
          {
            path: "notification",
            element: React.createElement(Navigate, {
              to: "/admin/notification/channels",
              replace: true,
            }),
          },
          {
            path: "general",
            element: React.createElement(
              lazy(() => import("./pages/admin/settings/general"))
            ),
          },
          {
            path: "xtermjs",
            element: React.createElement(
              lazy(() => import("./pages/admin/settings/xtermjs"))
            ),
          },
          {
            path: "metrics",
            element: React.createElement(
              lazy(() => import("./pages/admin/settings/metrics"))
            ),
          },
        ],
      },
      {
        path: "notification",
        children: [
          {
            index: true,
            element: React.createElement(Navigate, {
              to: "/admin/notification/channels",
              replace: true,
            }),
          },
          {
            path: "channels",
            element: React.createElement(
              lazy(() => import("./pages/admin/settings/_layout"))
            ),
            children: [
              {
                index: true,
                element: React.createElement(
                  lazy(() => import("./pages/admin/notification/channels"))
                ),
              },
            ],
          },
          {
            path: "offline",
            element: React.createElement(
              lazy(() => import("./pages/admin/notification/offline"))
            ),
          },
          {
            path: "load",
            element: React.createElement(
              lazy(() => import("./pages/admin/notification/load"))
            ),
          },
          {
            path: "general",
            element: React.createElement(
              lazy(() => import("./pages/admin/notification/general"))
            ),
          },
        ],
      },
      {
        path: "ping",
        element: React.createElement(
          lazy(() => import("./pages/admin/pingTask"))
        ),
      },
      {
        path: "about",
        element: React.createElement(lazy(() => import("./pages/admin/about"))),
      },
      {
        path: "logs",
        element: React.createElement(lazy(() => import("./pages/admin/log"))),
      },
      {
        path: "pprof",
        element: React.createElement(lazy(() => import("./pages/admin/pprof"))),
      },
      {
        path: "probe-quality",
        element: React.createElement(lazy(() => import("./pages/admin/probe-quality"))),
      },
      {
        path: "exec",
        element: React.createElement(lazy(() => import("./pages/admin/exec"))),
      }
    ],
  },
  {
    path: "/terminal",
    element: React.createElement(lazy(() => import("./pages/terminal"))),
  },
  {
    path: "/manage/*",
    element: React.createElement(lazy(() => import("./pages/manage"))),
  },
  // Catch-all 404 route
  { path: "*", element: React.createElement(NotFound) },
];
