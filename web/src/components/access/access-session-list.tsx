"use client";

import Link from "next/link";

import { ActivityIcon, ArrowUpRightIcon, ClockIcon, TerminalSquareIcon, WavesIcon } from "lucide-react";

import { AccessStatusBadge } from "@/components/access/access-badges";
import { Badge } from "@/components/ui/badge";
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { Skeleton } from "@/components/ui/skeleton";
import { t } from "@/i18n";
import type { PostexSession } from "@/lib/types";

function sessionHref(session: PostexSession): string {
  if (session.kind === "c2") return `/access/c2/detail?id=${session.id}`;
  const connection = session.webshell_connection_id ? `id=${session.webshell_connection_id}&` : "";
  return `/access/webshell?${connection}session=${session.id}`;
}

function sessionTarget(session: PostexSession): string {
  return [session.hostname, session.target_host, session.asset_label].find(Boolean) ?? `#${session.id}`;
}

function formatTime(value?: string): string {
  if (!value) return "—";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

export function AccessSessionList({
  sessions,
  loading,
  emptyTitle = t("No Access sessions"),
  emptyDescription = t("Sessions appear here after this record is used through C2 or WebShell."),
}: {
  sessions: PostexSession[];
  loading?: boolean;
  emptyTitle?: string;
  emptyDescription?: string;
}) {
  if (loading) {
    return (
      <div className="space-y-2">
        {[0, 1, 2].map((i) => (
          <Skeleton key={i} className="h-16 w-full" />
        ))}
      </div>
    );
  }
  if (sessions.length === 0) {
    return (
      <Empty className="min-h-40">
        <EmptyHeader>
          <EmptyMedia variant="icon">
            <TerminalSquareIcon />
          </EmptyMedia>
          <EmptyTitle>{emptyTitle}</EmptyTitle>
          <EmptyDescription>{emptyDescription}</EmptyDescription>
        </EmptyHeader>
      </Empty>
    );
  }
  return (
    <div className="divide-y overflow-hidden rounded-lg border">
      {sessions.map((session) => {
        const target = sessionTarget(session);
        const context =
          session.kind === "c2"
            ? [session.c2_provider_name, session.listener_name || session.external_id].filter(Boolean).join(" · ")
            : session.asset_label || session.username || "";
        return (
          <Link
            key={session.id}
            href={sessionHref(session)}
            prefetch={false}
            className="group flex items-center gap-3 px-3 py-2.5 transition-colors hover:bg-muted/40"
          >
            <span className="flex size-8 shrink-0 items-center justify-center rounded-md bg-muted text-muted-foreground">
              {session.kind === "c2" ? <WavesIcon className="size-4" /> : <TerminalSquareIcon className="size-4" />}
            </span>
            <div className="min-w-0 flex-1">
              <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                <span className="truncate font-medium text-sm">{target}</span>
                <Badge variant="outline" className="h-5 px-1.5 text-[10px] uppercase">
                  {session.kind}
                </Badge>
                <AccessStatusBadge status={session.status} />
                {session.pending_action_count > 0 && (
                  <Badge variant="destructive" className="h-5 px-1.5 text-[10px]">
                    {t("{count} pending", { count: session.pending_action_count })}
                  </Badge>
                )}
              </div>
              <div className="mt-0.5 flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5 text-muted-foreground text-xs">
                <span className="font-mono">#{session.id}</span>
                {context && <span className="truncate">{context}</span>}
                <span className="inline-flex items-center gap-1">
                  <ActivityIcon className="size-3" />
                  {t("{count} actions", { count: session.action_count })}
                </span>
                <span className="inline-flex items-center gap-1">
                  <ClockIcon className="size-3" />
                  {formatTime(session.last_seen_at)}
                </span>
              </div>
            </div>
            <ArrowUpRightIcon className="size-4 shrink-0 text-muted-foreground transition-colors group-hover:text-foreground" />
          </Link>
        );
      })}
    </div>
  );
}
