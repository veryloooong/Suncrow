"use client";

import * as React from "react";

import Link from "next/link";
import { usePathname } from "next/navigation";

import { ChevronRight } from "lucide-react";

import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarMenu,
  SidebarMenuBadge,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarMenuSub,
  SidebarMenuSubButton,
  SidebarMenuSubItem,
  useSidebar,
} from "@/components/ui/sidebar";
import { useAccessStatus } from "@/hooks/use-access-status";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { setVisibleInterval } from "@/lib/polling";
import { cn } from "@/lib/utils";
import type {
  NavBadge,
  NavGroup,
  NavMainItem,
  NavMainLinkItem,
  NavMainParentItem,
} from "@/navigation/sidebar/sidebar-items";
import { useAuth } from "@/providers/auth-provider";

interface NavMainProps {
  readonly items: readonly NavGroup[];
}
interface NavItemProps {
  readonly item: NavMainItem;
  readonly isItemActive: (item: NavMainItem) => boolean;
  readonly isSubItemActive: (url: string) => boolean;
  readonly isSubmenuOpen: (item: NavMainParentItem) => boolean;
}

interface NavLinkItemProps {
  readonly item: NavMainLinkItem;
  readonly isActive: boolean;
  readonly showIconFallback: boolean;
}

interface NavLinkIconProps {
  readonly item: NavMainLinkItem;
  readonly showFallback: boolean;
}

interface NavDropdownItemProps {
  readonly item: NavMainParentItem;
  readonly isActive: boolean;
  readonly isSubItemActive: (url: string) => boolean;
}

interface NavCollapsibleItemProps {
  readonly item: NavMainParentItem;
  readonly isActive: boolean;
  readonly defaultOpen: boolean;
  readonly isSubItemActive: (url: string) => boolean;
}

const NAV_ICON_CLASS = "nav-icon";

function CollapsedIconFallback({ title }: { title: string }) {
  return (
    <span className="flex size-4 shrink-0 items-center justify-center rounded-xs font-medium text-[10px] outline">
      {title.slice(0, 1)}
    </span>
  );
}

function hasSubItems(item: NavMainItem): item is NavMainParentItem {
  return Boolean(item.subItems?.length);
}

function normalizePathname(value: string): string {
  if (value.length <= 1) return value;
  return value.replace(/\/+$/, "");
}

function isPathMatch(path: string, url: string): boolean {
  return path === normalizePathname(url);
}

function isPathWithin(path: string, url: string): boolean {
  const base = normalizePathname(url);
  return path === base || path.startsWith(`${base}/`);
}

// filterNavItems drops links the current role may not open, and sub-links it may
// not open from an otherwise visible parent. A parent left with no sub-links is
// hidden too, so an operator never sees an empty "System" group.
function filterNavItems(items: readonly NavMainItem[], can: (permission: string) => boolean): NavMainItem[] {
  const visible: NavMainItem[] = [];
  for (const item of items) {
    if (item.permission && !can(item.permission)) continue;
    if (hasSubItems(item)) {
      const subItems = item.subItems.filter((sub) => !sub.permission || can(sub.permission));
      if (subItems.length > 0) visible.push({ ...item, subItems });
      continue;
    }
    visible.push(item);
  }
  return visible;
}

interface AccessNavCounts {
  awaiting: number;
  degraded: number;
}

// The Access group shows two counts: actions awaiting approval and degraded C2
// servers. One overview call feeds both; hidden while the group is disabled.
function useAccessNavCounts(enabled: boolean): AccessNavCounts {
  const [counts, setCounts] = React.useState<AccessNavCounts>({ awaiting: 0, degraded: 0 });
  React.useEffect(() => {
    if (!enabled) {
      setCounts({ awaiting: 0, degraded: 0 });
      return;
    }
    let live = true;
    async function poll() {
      try {
        const next = await api.accessOverview();
        if (live) setCounts({ awaiting: next.awaiting_approval, degraded: next.degraded_c2_servers });
      } catch {
        /* ignore */
      }
    }
    void poll();
    const stop = setVisibleInterval(poll, 30000);
    return () => {
      live = false;
      stop();
    };
  }, [enabled]);
  return counts;
}

function decorateAccessCounts(item: NavMainItem, counts: AccessNavCounts): NavMainItem {
  if (!hasSubItems(item)) return item;
  return {
    ...item,
    subItems: item.subItems.map((sub) => {
      if (sub.id === "access-overview" && counts.awaiting > 0) {
        return { ...sub, count: counts.awaiting, tone: "warning" as const };
      }
      if (sub.id === "access-c2" && counts.degraded > 0) {
        return { ...sub, count: counts.degraded, tone: "danger" as const };
      }
      return sub;
    }),
  };
}

function hideC2(items: NavMainItem[]): NavMainItem[] {
  return items.filter((item) => item.id !== "access-c2");
}

export function NavMain({ items }: NavMainProps) {
  const { can } = useAuth();
  const { status: accessStatus } = useAccessStatus();
  const accessEnabled = Boolean(accessStatus?.enabled);
  const accessCounts = useAccessNavCounts(accessEnabled);
  const rawPath = usePathname();
  // Route segments contain Chinese, so the pathname may be percent-encoded; decode it before comparing against nav urls so highlighting hits.
  const path = (() => {
    try {
      return normalizePathname(decodeURIComponent(rawPath));
    } catch {
      return normalizePathname(rawPath);
    }
  })();

  const isItemActive = (item: NavMainItem) => {
    if (hasSubItems(item)) {
      return item.subItems.some((sub) => isPathWithin(path, sub.url));
    }

    return isPathMatch(path, item.url) || (item.matchUrls ?? []).some((url) => isPathWithin(path, url));
  };

  const isSubItemActive = (url: string) => {
    return isPathMatch(path, url);
  };

  const isSubmenuOpen = (item: NavMainParentItem) => {
    return item.subItems.some((sub) => isPathWithin(path, sub.url));
  };

  const groups = items
    // SystemAdmin keeps the entry point while Access is off so the switch and
    // read-only history remain discoverable; pages still render the disabled
    // banner and the backend keeps non-admins at 404.
    .filter((group) => !group.requiresAccess || accessEnabled || can("system_admin"))
    .map((group) => {
      let visible = filterNavItems(group.items, can);
      if (group.requiresAccess && !accessStatus?.c2_enabled && !can("system_admin")) {
        visible = hideC2(visible);
      }
      return {
        ...group,
        items: group.requiresAccess ? visible.map((item) => decorateAccessCounts(item, accessCounts)) : visible,
      };
    })
    .filter((group) => group.items.length > 0);

  return (
    <>
      {groups.map((group) => (
        <SidebarGroup key={group.id}>
          {group.label && (
            <SidebarGroupLabel className="group-data-[collapsible=icon]:pointer-events-none">
              {group.label}
            </SidebarGroupLabel>
          )}
          <SidebarGroupContent>
            <SidebarMenu>
              {group.items.map((item) => (
                <NavItem
                  key={item.id}
                  item={item}
                  isItemActive={isItemActive}
                  isSubItemActive={isSubItemActive}
                  isSubmenuOpen={isSubmenuOpen}
                />
              ))}
            </SidebarMenu>
          </SidebarGroupContent>
        </SidebarGroup>
      ))}
    </>
  );
}

function NavItem({ item, isItemActive, isSubItemActive, isSubmenuOpen }: NavItemProps) {
  const { state, isMobile } = useSidebar();
  const isCollapsedDesktop = state === "collapsed" && !isMobile;

  if (!hasSubItems(item)) {
    return <NavLinkItem item={item} isActive={isItemActive(item)} showIconFallback={isCollapsedDesktop} />;
  }

  if (isCollapsedDesktop) {
    return <NavDropdownItem item={item} isActive={isItemActive(item)} isSubItemActive={isSubItemActive} />;
  }

  return (
    <NavCollapsibleItem
      item={item}
      isActive={isItemActive(item)}
      defaultOpen={isSubmenuOpen(item)}
      isSubItemActive={isSubItemActive}
    />
  );
}

// InterceptPendingBadge polls /api/intercept/pending every 5 s and shows a red
// count badge when there are unresolved approval requests.
function InterceptPendingBadge() {
  const { can } = useAuth();
  const allowed = can("approve_task");
  const [count, setCount] = React.useState(0);
  React.useEffect(() => {
    if (!allowed) return;
    let live = true;
    async function poll() {
      try {
        const list = await api.interceptPending();
        if (live) setCount(list.length);
      } catch {
        /* ignore */
      }
    }
    void poll();
    const stopPolling = setVisibleInterval(poll, 5000);
    return () => {
      live = false;
      stopPolling();
    };
  }, [allowed]);
  if (!allowed || count === 0) return null;
  return (
    <SidebarMenuBadge className="flex h-4.5 min-w-[18px] items-center justify-center rounded-full bg-warning px-1 font-semibold text-[10px] text-warning-foreground leading-none shadow-sm ring-1 ring-warning/30">
      {count > 99 ? "99+" : count}
    </SidebarMenuBadge>
  );
}

// ProxyPendingBadge is the same visible-only poll as the intercept badge, but
// counts proxy nodes waiting for operator approval.
function ProxyPendingBadge() {
  const { can } = useAuth();
  const allowed = can("operate");
  const [count, setCount] = React.useState(0);
  React.useEffect(() => {
    if (!allowed) return;
    let live = true;
    async function poll() {
      try {
        const summary = await api.proxySummary();
        if (live) setCount(summary.nodes.pending);
      } catch {
        /* ignore */
      }
    }
    void poll();
    const stopPolling = setVisibleInterval(poll, 15000);
    return () => {
      live = false;
      stopPolling();
    };
  }, [allowed]);
  if (!allowed || count === 0) return null;
  return (
    <SidebarMenuBadge className="flex h-4.5 min-w-[18px] items-center justify-center rounded-full bg-warning px-1 font-semibold text-[10px] text-warning-foreground leading-none shadow-sm ring-1 ring-warning/30">
      {count > 99 ? "99+" : count}
    </SidebarMenuBadge>
  );
}

function NavLinkItem({ item, isActive, showIconFallback }: NavLinkItemProps) {
  let badge = <NavItemBadge badge={item.badge} />;
  if (item.id === "approvals") badge = <InterceptPendingBadge />;
  else if (item.id === "proxy-nodes") badge = <ProxyPendingBadge />;
  return (
    <SidebarMenuItem>
      <SidebarMenuButton asChild aria-disabled={item.disabled} tooltip={item.title} isActive={isActive}>
        <Link
          prefetch={false}
          href={item.url}
          target={item.newTab ? "_blank" : undefined}
          rel={item.newTab ? "noreferrer" : undefined}
        >
          <NavLinkIcon item={item} showFallback={showIconFallback} />
          <span>{item.title}</span>
        </Link>
      </SidebarMenuButton>
      {badge}
    </SidebarMenuItem>
  );
}

function NavLinkIcon({ item, showFallback }: NavLinkIconProps) {
  const Icon = item.icon;

  if (Icon) {
    return <Icon className={NAV_ICON_CLASS} strokeWidth={1.7} />;
  }

  if (showFallback) {
    return <CollapsedIconFallback title={item.title} />;
  }

  return null;
}

function NavDropdownItem({ item, isActive, isSubItemActive }: NavDropdownItemProps) {
  const Icon = item.icon;

  return (
    <SidebarMenuItem>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <SidebarMenuButton tooltip={item.title} isActive={isActive} disabled={item.disabled}>
            {Icon ? (
              <Icon className={NAV_ICON_CLASS} strokeWidth={1.7} />
            ) : (
              <CollapsedIconFallback title={item.title} />
            )}
            <span>{item.title}</span>
          </SidebarMenuButton>
        </DropdownMenuTrigger>

        <DropdownMenuContent side="right" align="start" sideOffset={12} className="w-48">
          <DropdownMenuGroup>
            {item.subItems.map((subItem) => {
              const SubIcon = subItem.icon;

              return (
                <DropdownMenuItem key={subItem.id} asChild disabled={subItem.disabled}>
                  <Link
                    prefetch={false}
                    href={subItem.url}
                    target={subItem.newTab ? "_blank" : undefined}
                    rel={subItem.newTab ? "noreferrer" : undefined}
                    aria-current={isSubItemActive(subItem.url) ? "page" : undefined}
                    className="flex items-center gap-2"
                  >
                    {SubIcon && <SubIcon className="size-4 shrink-0 opacity-70" strokeWidth={1.7} />}
                    <span>{subItem.title}</span>
                    <NavSubCount item={subItem} />
                  </Link>
                </DropdownMenuItem>
              );
            })}
          </DropdownMenuGroup>
        </DropdownMenuContent>
      </DropdownMenu>
    </SidebarMenuItem>
  );
}

function NavCollapsibleItem({ item, isActive, defaultOpen, isSubItemActive }: NavCollapsibleItemProps) {
  const Icon = item.icon;

  return (
    <Collapsible asChild defaultOpen={defaultOpen} className="group/collapsible">
      <SidebarMenuItem>
        <CollapsibleTrigger asChild>
          <SidebarMenuButton tooltip={item.title} isActive={isActive} disabled={item.disabled}>
            {Icon && <Icon className={NAV_ICON_CLASS} strokeWidth={1.7} />}
            <span>{item.title}</span>
            <ChevronRight className="ml-auto transition-transform duration-200 group-data-[state=open]/collapsible:rotate-90" />
          </SidebarMenuButton>
        </CollapsibleTrigger>
        <NavItemBadge badge={item.badge} />

        <CollapsibleContent>
          <SidebarMenuSub>
            {item.subItems.map((subItem) => {
              const SubIcon = subItem.icon;

              return (
                <SidebarMenuSubItem key={subItem.id}>
                  <SidebarMenuSubButton
                    asChild
                    aria-disabled={subItem.disabled}
                    isActive={isSubItemActive(subItem.url)}
                  >
                    <Link
                      prefetch={false}
                      href={subItem.url}
                      target={subItem.newTab ? "_blank" : undefined}
                      rel={subItem.newTab ? "noreferrer" : undefined}
                    >
                      {SubIcon && <SubIcon className="size-4 shrink-0 opacity-70" strokeWidth={1.7} />}
                      <span>{subItem.title}</span>
                      <NavSubCount item={subItem} />
                    </Link>
                  </SidebarMenuSubButton>
                </SidebarMenuSubItem>
              );
            })}
          </SidebarMenuSub>
        </CollapsibleContent>
      </SidebarMenuItem>
    </Collapsible>
  );
}

function NavSubCount({ item }: { item: { count?: number; tone?: "warning" | "danger" } }) {
  if (!item.count) return null;
  return (
    <span
      className={cn(
        "ml-auto inline-flex h-4 min-w-4 items-center justify-center rounded-full px-1 font-semibold text-[10px] leading-none",
        item.tone === "danger" ? "bg-destructive text-destructive-foreground" : "bg-warning text-warning-foreground",
      )}
    >
      {item.count > 99 ? "99+" : item.count}
    </span>
  );
}

function NavItemBadge({ badge }: { badge?: NavBadge }) {
  if (!badge) {
    return null;
  }

  return (
    <SidebarMenuBadge
      className={cn(
        "rounded-sm border capitalize",
        badge === "new" &&
          "border-success text-success peer-hover/menu-button:text-success peer-data-active/menu-button:text-success",
        badge === "soon" && "border-muted-foreground text-muted-foreground",
      )}
    >
      {t(badge)}
    </SidebarMenuBadge>
  );
}
