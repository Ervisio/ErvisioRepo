import { useQuery } from "@tanstack/react-query";
import { request } from "./http.ts";
import type { components } from "./schema";

export type Meta = components["schemas"]["Meta"];

/** What the instance says of itself (version, public URL, registration): it changes only with a restart. */
export const useMeta = () => useQuery({ queryKey: ["meta"], staleTime: 5 * 60_000, queryFn: () => request<Meta>("GET", "/meta") });
