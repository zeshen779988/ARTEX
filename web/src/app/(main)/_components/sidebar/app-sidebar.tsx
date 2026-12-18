"use client";

import Link from "next/link";

import { useShallow } from "zustand/react/shallow";

import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarSeparator,
} from "@/components/ui/sidebar";
import { APP_CONFIG } from "@/config/app-config";
import { useCurrentUser } from "@/hooks/use-current-user";
import { sidebarItems } from "@/navigation/sidebar/sidebar-items";
import { usePreferencesStore } from "@/stores/preferences/preferences-provider";

import { NavMain } from "./nav-main";
import { NavUser } from "./nav-user";

export function AppSidebar({ ...props }: React.ComponentProps<typeof Sidebar>) {
  const currentUser = useCurrentUser();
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
      <SidebarHeader className="px-3 pt-3 pb-2">
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton
              asChild
              size="lg"
              tooltip={APP_CONFIG.name}
              className="h-auto gap-2.5 rounded-xl px-2 py-2 group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:p-1.5"
            >
              <Link prefetch={false} href="/function/tasks">
                {/* eslint-disable-next-line @next/next/no-img-element */}
                <img
                  src="/sidebar-avatar.jpg"
                  alt="ARTEX"
                  width={36}
                  height={36}
                  className="size-9 shrink-0 rounded-lg object-cover ring-1 ring-sidebar-border"
                />
                <span className="flex min-w-0 flex-col text-left leading-tight group-data-[collapsible=icon]:hidden">
                  <span className="truncate font-semibold text-[15px] tracking-tight">{APP_CONFIG.name}</span>
                  <span className="truncate text-[11px] text-muted-foreground">AI 渗透作战平台</span>
                </span>
              </Link>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarHeader>
      <SidebarSeparator className="mx-3 my-0 w-auto bg-sidebar-border/70" />
      <SidebarContent className="px-1.5 py-1">
        <NavMain items={sidebarItems} />
      </SidebarContent>
      <SidebarSeparator className="mx-3 my-0 w-auto bg-sidebar-border/70" />
      <SidebarFooter className="px-3 pt-2 pb-3">
        <NavUser user={currentUser} />
      </SidebarFooter>
    </Sidebar>
  );
}
