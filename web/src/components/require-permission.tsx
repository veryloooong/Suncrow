"use client";

import type * as React from "react";

import Link from "next/link";

import { ShieldAlert } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { t } from "@/i18n";
import { useAuth } from "@/providers/auth-provider";

export function RequirePermission({
  permission,
  children,
}: {
  readonly permission: string;
  readonly children: React.ReactNode;
}) {
  const { role, loading, can } = useAuth();
  if (loading) return null;
  if (can(permission)) return <>{children}</>;
  return (
    <div className="flex min-h-[60vh] items-center justify-center p-6">
      <Card className="w-full max-w-md">
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <ShieldAlert className="size-5 text-destructive" />
            {t("You do not have permission to perform this action.")}
          </CardTitle>
          <CardDescription>
            {t("Your role: {role}. Required permission: {permission}.", { role, permission })}
          </CardDescription>
        </CardHeader>
        <CardContent>
          <Button asChild>
            <Link href="/function/tasks">{t("Back to tasks")}</Link>
          </Button>
        </CardContent>
      </Card>
    </div>
  );
}
