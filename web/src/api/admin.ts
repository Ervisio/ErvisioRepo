import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { request } from "./http.ts";
import type { components } from "./schema";

// Instance administration: users, invitations and editable instance settings.
type S = components["schemas"];
export type AdminUser = S["AdminUser"];
export type AdminUserUpdate = S["AdminUserUpdate"];
export type AdminInvite = S["AdminInvite"];
export type InstanceSetting = S["InstanceSetting"];
export type InstanceSettings = S["InstanceSettings"];
export type UserRole = AdminUser["role"];
export const USER_ROLES: readonly UserRole[] = ["admin", "user", "restricted"];
export const ADMIN_PAGE_SIZE = 30;

const enc = encodeURIComponent;

export type AdminOverview = S["AdminOverview"];
export type AdminService = S["AdminService"];
export type OverviewRange = AdminOverview["range"];

/** Health, activity charts and counts of the instance; refreshed every minute. */
export const useAdminOverview = (range: OverviewRange) =>
  useQuery({
    queryKey: ["admin", "overview", range],
    placeholderData: keepPreviousData,
    refetchInterval: 60_000,
    queryFn: () => request<AdminOverview>("GET", `/admin/overview?range=${range}`),
  });

export type UserFilter = { q?: string; role?: UserRole; suspended?: boolean; twoFactor?: boolean; bot?: boolean; page: number };

export function useAdminUsers(f: UserFilter) {
  const q = new URLSearchParams({ limit: String(ADMIN_PAGE_SIZE), offset: String((f.page - 1) * ADMIN_PAGE_SIZE) });
  if (f.q) q.set("q", f.q);
  if (f.role) q.set("role", f.role);
  if (f.suspended !== undefined) q.set("suspended", String(f.suspended));
  if (f.twoFactor !== undefined) q.set("twoFactor", String(f.twoFactor));
  if (f.bot !== undefined) q.set("bot", String(f.bot));
  return useQuery({
    queryKey: ["admin", "users", "list", f],
    placeholderData: keepPreviousData,
    queryFn: () => request<S["AdminUserPage"]>("GET", `/admin/users?${q}`),
  });
}

export const useAdminUser = (login: string) =>
  useQuery({ queryKey: ["admin", "users", "one", login], queryFn: () => request<AdminUser>("GET", `/admin/users/${enc(login)}`) });

export function useUpdateAdminUser(login: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (b: AdminUserUpdate) => request<AdminUser>("PATCH", `/admin/users/${enc(login)}`, b),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["admin", "users"] }),
  });
}

/** Applies one change to several accounts, one request each; settles when all are done. */
export function useBulkUpdateAdminUsers() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ logins, change }: { logins: string[]; change: AdminUserUpdate }) =>
      Promise.allSettled(logins.map((l) => request<AdminUser>("PATCH", `/admin/users/${enc(l)}`, change))),
    onSettled: () => qc.invalidateQueries({ queryKey: ["admin", "users"] }),
  });
}

export function useResetUser2fa(login: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => request("DELETE", `/admin/users/${enc(login)}/2fa`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["admin", "users"] }),
  });
}

/** Asks the user for the second factor on every device again. */
export function useForgetUserDevices(login: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => request("DELETE", `/admin/users/${enc(login)}/trusted-devices`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["admin", "users"] }),
  });
}

/** One-time link to choose a new password, shown once (POST /admin/users/{login}/reset-link). */
export const useCreateResetLink = (login: string) =>
  useMutation({ mutationFn: () => request<S["AdminResetLink"]>("POST", `/admin/users/${enc(login)}/reset-link`) });

/** Marks the primary address as verified, for instances that send no mail. */
export function useVerifyUserEmail(login: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => request<AdminUser>("POST", `/admin/users/${enc(login)}/verify-email`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["admin", "users"] }),
  });
}

export type SignInLock = S["SignInLock"];
export type UntrustedProxy = S["UntrustedProxy"];
const signInKey = ["admin", "sign-in"];

/** Sign-in delays in force and the untrusted proxy, if any. `live` refreshes the list while it is on screen. */
export const useAdminSignIn = (live = false) =>
  useQuery({ queryKey: signInKey, refetchInterval: live ? 5_000 : 60_000, queryFn: () => request<S["AdminSignIn"]>("GET", "/admin/sign-in") });

export function useUnlockSignIn() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => request("DELETE", `/admin/sign-in/locks/${enc(id)}`),
    onSettled: () => qc.invalidateQueries({ queryKey: signInKey }),
  });
}

export function useAdminInvites(page: number) {
  const q = new URLSearchParams({ limit: String(ADMIN_PAGE_SIZE), offset: String((page - 1) * ADMIN_PAGE_SIZE) });
  return useQuery({
    queryKey: ["admin", "invites", page],
    placeholderData: keepPreviousData,
    queryFn: () => request<S["AdminInvitePage"]>("GET", `/admin/invites?${q}`),
  });
}

export function useCreateAdminInvite() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (b: S["InviteRequest"]) => request<S["Invite"]>("POST", "/admin/invites", b),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["admin", "invites"] }),
  });
}

export function useRevokeAdminInvite() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => request("DELETE", `/admin/invites/${enc(id)}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["admin", "invites"] }),
  });
}

export const useInstanceSettings = () =>
  useQuery({ queryKey: ["admin", "settings"], queryFn: () => request<InstanceSettings>("GET", "/admin/settings") });

export function useUpdateInstanceSettings() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (values: Record<string, unknown>) => request<InstanceSettings>("PUT", "/admin/settings", { values }),
    onSuccess: (data) => {
      qc.setQueryData(["admin", "settings"], data);
      // The sign-in policy applies at once: locks, password rules and what the sign-in pages show.
      void qc.invalidateQueries({ queryKey: signInKey });
      void qc.invalidateQueries({ queryKey: ["meta"] });
    },
  });
}
