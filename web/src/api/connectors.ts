import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { request, toError } from "./http.ts";
import type { components } from "./schema";

// AI connectors (MCP clients): the consent request, the connections of the account and the clients
// registered on the instance (admin).
type S = components["schemas"];
export type ConnectorClient = S["ConnectorClient"];
export type ConnectorConsent = S["ConnectorConsent"];
export type ConnectorConsentDecision = S["ConnectorConsentDecision"];
export type ConnectorPermissions = S["ConnectorPermissions"];
export type Connection = S["Connection"];
export type ConnectionUpdate = S["ConnectionUpdate"];
export type ConnectionRepo = S["ConnectionRepo"];
export type ConnectionOwner = S["ConnectionOwner"];
export type ConnectionEvent = S["ConnectionEvent"];
export type ConnectionTest = S["ConnectionTest"];
export type ConnectorAccessRequest = S["ConnectorAccessRequest"];
/** How long a connection works from now on. */
export type Lifetime = S["ConnectorLifetime"];
export const LIFETIMES: readonly Lifetime[] = ["1h", "1d", "30d", "none"];

export type Level = "none" | "read" | "write";
export const LEVELS: readonly Level[] = ["none", "read", "write"];

/** Areas the settings page offers (the consent page gets its own list from the server), in display order. */
export const REPOSITORY_AREAS = ["contents", "issues", "pull_requests", "checks", "statuses", "actions", "secrets", "variables", "administration", "workflows", "deployments"] as const;
/** Areas the server grants for writing only. */
export const WRITE_ONLY_AREAS: readonly string[] = ["workflows"];
export const ACCOUNT_AREAS = ["profile", "notifications", "todos", "orgs", "admin"] as const;

const enc = encodeURIComponent;
const connectionPath = (id: string) => `/user/connections/${enc(id)}`;

/** What GET /user/connector-consent answers: the request to ask about, or where to send the browser instead. */
export type ConsentLookup = { kind: "ask"; consent: ConnectorConsent } | { kind: "redirect"; url: string };

/** `search` is the raw authorize query ("?client_id=..."), passed through untouched. 409 carries the redirect to the client. */
export async function getConnectorConsent(search: string): Promise<ConsentLookup> {
  const res = await fetch(`/api/v1/user/connector-consent${search}`, {
    headers: { Accept: "application/json, application/problem+json" },
    credentials: "same-origin",
  });
  if (res.status === 409) return { kind: "redirect", url: ((await res.json()) as S["OAuthRedirect"]).url };
  if (!res.ok) throw await toError(res);
  return { kind: "ask", consent: (await res.json()) as ConnectorConsent };
}

/** Approves or denies; the answer is where to send the browser. */
export const decideConnectorConsent = (body: ConnectorConsentDecision) =>
  request<S["OAuthRedirect"]>("POST", "/user/connector-consent", body);

/** The authorize parameters the consent page forwards, read from the raw query string. */
export function parseConnectorQuery(search: string): Omit<ConnectorConsentDecision, "approve"> {
  const q = new URLSearchParams(search);
  const opt = (k: string) => q.get(k) ?? undefined;
  return {
    clientId: q.get("client_id") ?? "",
    redirectUri: opt("redirect_uri"),
    responseType: opt("response_type"),
    scope: opt("scope"),
    state: opt("state"),
    codeChallenge: opt("code_challenge"),
    codeChallengeMethod: opt("code_challenge_method"),
    resource: opt("resource"),
  };
}

export const useConnections = () =>
  useQuery({ queryKey: ["user", "connections"], queryFn: () => request<Connection[]>("GET", "/user/connections") });

/** Tool calls and grant changes of a connection, newest first, with its usage. */
export const useConnectionActivity = (id: string) =>
  useInfiniteQuery({
    queryKey: ["user", "connection-activity", id],
    initialPageParam: "",
    queryFn: ({ pageParam }) => request<S["ConnectionActivity"]>("GET", `${connectionPath(id)}/activity${pageParam && `?before=${enc(pageParam)}`}`),
    getNextPageParam: (last) => (last.hasMore ? last.items.at(-1)?.id : undefined),
  });

export function useUpdateConnection(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (b: ConnectionUpdate) => request<Connection>("PATCH", connectionPath(id), b),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["user", "connections"] }),
  });
}

export function useRevokeConnection() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => request<void>("DELETE", connectionPath(id)),
    onSuccess: () => Promise.all([
      qc.invalidateQueries({ queryKey: ["user", "connections"] }),
      qc.invalidateQueries({ queryKey: ["admin", "connectors"] }),
    ]),
  });
}

/** Tries a read of each area as the connection; nothing changes. */
export const useTestConnection = (id: string) =>
  useMutation({ mutationFn: () => request<ConnectionTest>("POST", `${connectionPath(id)}/test`) });

/** Requests of the apps for more access that wait for an answer. */
export const useAccessRequests = () =>
  useQuery({ queryKey: ["user", "connector-requests"], queryFn: () => request<ConnectorAccessRequest[]>("GET", "/user/connector-requests") });

export const useAccessRequest = (id: string, enabled: boolean) =>
  useQuery({ queryKey: ["user", "connector-requests", id], queryFn: () => request<ConnectorAccessRequest>("GET", `/user/connector-requests/${enc(id)}`), enabled });

export function useDecideAccessRequest(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (approve: boolean) => request<ConnectorAccessRequest>("POST", `/user/connector-requests/${enc(id)}`, { approve }),
    onSuccess: (r) => {
      qc.setQueryData(["user", "connector-requests", id], r);
      void qc.invalidateQueries({ queryKey: ["user", "connector-requests"], exact: true });
      void qc.invalidateQueries({ queryKey: ["user", "connections"] });
    },
  });
}

export const useConnectorClients = () =>
  useQuery({ queryKey: ["admin", "connectors"], queryFn: () => request<ConnectorClient[]>("GET", "/admin/connectors") });

export function useDeleteConnectorClient() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (clientId: string) => request<void>("DELETE", `/admin/connectors/${enc(clientId)}`),
    onSuccess: () => Promise.all([
      qc.invalidateQueries({ queryKey: ["admin", "connectors"] }),
      qc.invalidateQueries({ queryKey: ["user", "connections"] }),
    ]),
  });
}
