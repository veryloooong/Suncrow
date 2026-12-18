"use client";

import * as React from "react";

import { ChevronDownIcon } from "lucide-react";

import { CardDescription } from "@/components/ui/card";
import { t } from "@/i18n";
import { cn } from "@/lib/utils";

export function SettingsCardDescription({
  children,
  collapsible = false,
  className,
  id,
}: {
  children: React.ReactNode;
  collapsible?: boolean;
  className?: string;
  id?: string;
}) {
  const [open, setOpen] = React.useState(false);

  if (!collapsible) {
    return (
      <CardDescription id={id} className={className}>
        {children}
      </CardDescription>
    );
  }

  return (
    <CardDescription id={id} className={className}>
      <div className={cn(!open && "line-clamp-2")}>{children}</div>
      <button
        type="button"
        aria-expanded={open}
        className="mt-1.5 inline-flex w-fit items-center gap-1 rounded-sm font-normal text-primary text-xs hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
        onClick={() => setOpen((value) => !value)}
      >
        {open ? t("Collapse") : t("Expand details")}
        <ChevronDownIcon
          aria-hidden="true"
          className={cn("size-3.5 transition-transform duration-200", open && "rotate-180")}
        />
      </button>
    </CardDescription>
  );
}
