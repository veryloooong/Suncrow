import {
  Activity,
  Bot,
  Brain,
  Bug,
  BuildingIcon,
  CalendarClock,
  CalendarSearch,
  ClipboardList,
  Container,
  Crosshair,
  FileDiff,
  FolderOpen,
  Globe,
  LayoutDashboard,
  LibraryBig,
  type LucideIcon,
  MessageSquare,
  MessagesSquare,
  MonitorCog,
  Network,
  Plug,
  Puzzle,
  Radar,
  Radio,
  SatelliteDish,
  ScanLine,
  ScrollText,
  Server,
  ServerCog,
  Settings2,
  ShieldAlert,
  Sparkles,
  SquareTerminal,
  Target,
  Terminal,
  Users,
  Webhook,
  Workflow,
  Wrench,
} from "lucide-react";

import { t } from "@/i18n";

export type NavBadge = "new" | "soon";

export interface NavSubItem {
  id: string;
  title: string;
  url: string;
  icon?: LucideIcon;
  badge?: NavBadge;
  count?: number;
  tone?: "warning" | "danger";
  disabled?: boolean;
  newTab?: boolean;
  permission?: string;
}

interface NavItemBase {
  id: string;
  title: string;
  icon?: LucideIcon;
  badge?: NavBadge;
  disabled?: boolean;
  newTab?: boolean;
  permission?: string;
}

export interface NavMainLinkItem extends NavItemBase {
  url: string;
  matchUrls?: string[];
  searchItems?: NavSubItem[];
  subItems?: never;
}

export interface NavMainParentItem extends NavItemBase {
  subItems: NavSubItem[];
}

export type NavMainItem = NavMainLinkItem | NavMainParentItem;

export interface NavGroup {
  id: number;
  label?: string;
  requiresAccess?: boolean;
  items: NavMainItem[];
}

export const sidebarItems: NavGroup[] = [
  {
    id: 1,
    label: t("Functions"),
    items: [
      { id: "overview", title: t("Overview"), url: "/overview", icon: LayoutDashboard },
      { id: "chat", title: t("Chat"), url: "/chat", icon: MessageSquare },
      { id: "tasks", title: t("Tasks"), url: "/function/tasks", icon: Target },
      { id: "findings", title: t("Findings"), url: "/function/findings", icon: Bug },
    ],
  },
  {
    id: 3,
    label: t("Assets"),
    items: [
      { id: "risk-calendar", title: t("Risk"), url: "/scan/risk-calendar", icon: CalendarSearch },
      { id: "assets", title: t("Assets"), url: "/function/assets", icon: Network },
      { id: "companies", title: t("Companies"), url: "/function/companies", icon: BuildingIcon },
    ],
  },
  {
    id: 2,
    label: t("Scan"),
    items: [
      { id: "scan-jobs", title: t("On-demand jobs"), url: "/scan/jobs", icon: ScanLine },
      { id: "scan-schedules", title: t("Scheduled jobs"), url: "/scan/schedules", icon: CalendarClock },
      { id: "scan-nodes", title: t("Scan nodes"), url: "/scan/nodes", icon: Server },
      {
        id: "scan-resources",
        title: t("Config & monitoring"),
        url: "/scan/content",
        matchUrls: ["/scan/fingerprints", "/scan/page-monitors", "/scan/collectors", "/scan/ingest-hooks"],
        searchItems: [
          { id: "scan-content", title: t("Content library"), url: "/scan/content", icon: LibraryBig },
          { id: "scan-page-monitors", title: t("Page monitors"), url: "/scan/page-monitors", icon: FileDiff },
          {
            id: "scan-collectors",
            title: t("Collector plugins"),
            url: "/scan/collectors",
            icon: Puzzle,
          },
          { id: "scan-ingest-hooks", title: t("Asset ingest hooks"), url: "/scan/ingest-hooks", icon: Webhook },
        ],
        icon: MonitorCog,
      },
      { id: "scan-workflows", title: t("Workflows"), url: "/scan/workflows", icon: Workflow },
    ],
  },
  {
    id: 7,
    label: t("Access menu"),
    requiresAccess: true,
    items: [
      { id: "access-overview", title: t("Access overview"), url: "/access", icon: Crosshair, permission: "view" },
      {
        id: "access-webshell",
        title: t("WebShell"),
        url: "/access/webshell",
        icon: SquareTerminal,
        permission: "view",
      },
      { id: "access-c2", title: t("C2 Server"), url: "/access/c2", icon: SatelliteDish, permission: "view" },
    ],
  },
  {
    id: 4,
    label: t("Proxy menu"),
    items: [
      { id: "proxy-nodes", title: t("Proxy nodes"), url: "/proxy/nodes", icon: ServerCog, permission: "operate" },
      {
        id: "proxy-coverage",
        title: t("Network coverage"),
        url: "/proxy/coverage",
        icon: Radar,
        permission: "operate",
      },
    ],
  },
  {
    id: 6,
    label: t("Runtime menu"),
    items: [
      {
        id: "workspace",
        title: t("Workspace"),
        url: "/function/workspace",
        icon: FolderOpen,
        permission: "workspace",
      },
      { id: "traffic", title: t("Traffic capture"), url: "/function/traffic", icon: Activity, permission: "operate" },
      {
        id: "commands",
        title: t("Tool Execution"),
        url: "/function/commands",
        icon: Terminal,
        permission: "system_admin",
      },
      {
        id: "llm-records",
        title: t("LLM Recording"),
        url: "/function/llm-records",
        icon: Radio,
        permission: "system_admin",
      },
      { id: "browser", title: t("Browser"), url: "/function/browser", icon: Globe, permission: "operate" },
    ],
  },
  {
    id: 5,
    label: t("System"),
    items: [
      { id: "llm", title: t("Model"), url: "/system/llm", icon: Brain, permission: "system_admin" },
      { id: "agents", title: t("Agent"), url: "/system/agents", icon: Bot, permission: "system_admin" },
      { id: "mcp", title: t("MCP"), url: "/system/mcp", icon: Plug, permission: "system_admin" },
      { id: "skills", title: t("Skill"), url: "/system/skills", icon: Sparkles, permission: "system_admin" },
      { id: "tools", title: t("Tools"), url: "/system/tools", icon: Wrench, permission: "system_admin" },
      {
        id: "sandbox",
        title: t("Sandbox"),
        url: "/system/sandbox",
        icon: Container,
        permission: "system_admin",
      },
      {
        id: "intercept",
        title: t("Interception"),
        url: "/system/intercept",
        icon: ShieldAlert,
        permission: "system_admin",
      },
      {
        id: "notify",
        title: t("Message center"),
        url: "/system/notify",
        icon: MessagesSquare,
        permission: "system_admin",
      },
      {
        id: "approvals",
        title: t("Approval Records"),
        url: "/system/intercept/approvals",
        icon: ClipboardList,
        permission: "approve_task",
      },
      {
        id: "users",
        title: t("User management"),
        url: "/system/users",
        icon: Users,
        permission: "user_admin",
      },
      { id: "logs", title: t("System logs"), url: "/system/logs", icon: ScrollText, permission: "system_admin" },
      {
        id: "settings",
        title: t("System Settings"),
        url: "/system/settings",
        icon: Settings2,
        permission: "system_admin",
      },
    ],
  },
];
