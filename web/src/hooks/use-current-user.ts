"use client";

import type { CurrentUser } from "@/lib/auth";
import { useAuth } from "@/providers/auth-provider";

const FALLBACK: CurrentUser = {
  id: "1",
  name: "Suncrow",
  username: "Suncrow",
  email: "",
  avatar: "",
  role: "operator",
};

export function useCurrentUser(): CurrentUser {
  const { user } = useAuth();
  if (!user) return FALLBACK;
  return {
    id: String(user.id),
    name: user.display_name || user.username,
    username: user.username,
    email: user.email ?? "",
    avatar: "",
    role: user.role,
  };
}
