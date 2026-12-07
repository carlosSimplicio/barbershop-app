import "server-only";

import type { components } from "@/types/generated/api";

import { ESTABLISHMENT_LIMITS } from "./establishment-limits";
import {
  bookingLocalDate,
  isBookingOptions,
  isRecord,
  publicBookingEndpoint,
  type BookingCatalog,
} from "./public-booking";

export type PublicEstablishment =
  components["schemas"]["PublicEstablishmentProfileResponse"];

export function getServerConfig() {
  return {
    apiInternalUrl: origin("API_INTERNAL_URL", ["http:", "https:"]),
    publicAppUrl: origin("PUBLIC_APP_URL", ["https:"]),
  };
}

function origin(name: string, protocols: string[]) {
  try {
    const url = new URL(process.env[name] ?? "");
    if (
      !protocols.includes(url.protocol) ||
      url.username ||
      url.password ||
      url.pathname !== "/" ||
      url.search ||
      url.hash
    )
      throw new Error();
    return url.origin;
  } catch {
    throw new Error(
      `${name} deve ser uma origem válida sem credenciais, caminho, query ou fragmento.`,
    );
  }
}

export async function getPublicEstablishment(
  slug: string,
): Promise<PublicEstablishment | null> {
  const { apiInternalUrl } = getServerConfig();
  if (
    slug.length < ESTABLISHMENT_LIMITS.slug.minLength ||
    slug.length > ESTABLISHMENT_LIMITS.slug.maxLength ||
    !/^[a-z0-9](?:[a-z0-9-]*[a-z0-9])$/.test(slug)
  )
    return null;
  try {
    const response = await fetch(
      `${apiInternalUrl}/api/v1/public/establishments/${encodeURIComponent(slug)}`,
      {
        cache: "no-store",
        credentials: "omit",
        redirect: "error",
        signal: AbortSignal.timeout(5000),
      },
    );
    if (response.status === 404) return null;
    if (response.status !== 200) throw new Error();
    return (await response.json()) as PublicEstablishment;
  } catch {
    throw new Error("Não foi possível consultar o estabelecimento.");
  }
}

export async function getPublicBookingOptions(
  slug: string,
): Promise<BookingCatalog> {
  try {
    const { apiInternalUrl } = getServerConfig();
    const response = await fetch(
      `${apiInternalUrl}${publicBookingEndpoint(slug, "booking-options")}`,
      {
        cache: "no-store",
        credentials: "omit",
        redirect: "error",
        signal: AbortSignal.timeout(5000),
      },
    );
    if (response.status === 404) return { state: "unavailable" };
    const data: unknown = await response.json();
    if (
      response.status === 403 &&
      isRecord(data) &&
      data.code === "schedule_unavailable"
    ) {
      return { state: "unavailable" };
    }
    if (response.status === 200 && isBookingOptions(data)) {
      return {
        state: "ready",
        options: data,
        today: bookingLocalDate(new Date(), data.time_zone),
      };
    }
  } catch {
    // A catalog failure must leave the public profile available.
  }
  return { state: "error" };
}
