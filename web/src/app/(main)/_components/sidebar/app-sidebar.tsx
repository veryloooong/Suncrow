"use client";

import Link from "next/link";

import { useShallow } from "zustand/react/shallow";

import {
  Sidebar,
  SidebarContent,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
} from "@/components/ui/sidebar";
import { APP_CONFIG } from "@/config/app-config";
import { sidebarItems } from "@/navigation/sidebar/sidebar-items";
import { usePreferencesStore } from "@/stores/preferences/preferences-provider";

import { CompanySwitcher } from "./company-switcher";
import { NavMain } from "./nav-main";

export function AppSidebar({ ...props }: React.ComponentProps<typeof Sidebar>) {
  const { sidebarVariant, sidebarCollapsible, isSynced } = usePreferencesStore(
    useShallow((s) => ({
      sidebarVariant: s.sidebarVariant,
      sidebarCollapsible: s.sidebarCollapsible,
      isSynced: s.isSynced,
    })),
  );

  const variant = isSynced ? sidebarVariant : props.variant;
  const collapsible = isSynced ? sidebarCollapsible : props.collapsible;

  return (
    <Sidebar {...props} variant={variant} collapsible={collapsible}>
      <SidebarHeader>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton
              asChild
              size="lg"
              tooltip={APP_CONFIG.name}
              className="h-12 gap-2.5 rounded-lg px-2 py-1.5 group-data-[collapsible=icon]:justify-center"
            >
              <Link prefetch={false} href="/overview" className="min-w-0">
                {/* eslint-disable-next-line @next/next/no-img-element */}
                <picture className="block size-[34px] shrink-0 group-data-[collapsible=icon]:size-6">
                  <source srcSet="/logo.svg" type="image/svg+xml" />
                  <source srcSet="/logo.webp" type="image/webp" />
                  <img src="/logo.png" alt="Suncrow" width={34} height={34} className="size-full object-contain" />
                </picture>
                <span className="grid min-w-0 leading-none group-data-[collapsible=icon]:hidden">
                  <span className="truncate font-semibold text-[15px] tracking-[-0.02em]">{APP_CONFIG.name}</span>
                  <span className="mt-1 truncate font-medium text-[9.5px] text-sidebar-foreground/55 uppercase tracking-[0.16em]">
                    {APP_CONFIG.tagline}
                  </span>
                </span>
              </Link>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
        <CompanySwitcher />
      </SidebarHeader>
      <SidebarContent>
        <NavMain items={sidebarItems} />
        {/* <NavDocuments items={data.documents} /> */}
        {/* <NavSecondary items={data.navSecondary} className="mt-auto" /> */}
      </SidebarContent>
    </Sidebar>
  );
}
