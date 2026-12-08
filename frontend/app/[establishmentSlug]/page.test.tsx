import { render, screen, within } from "@testing-library/react";
import { beforeEach, expect, test, vi } from "vitest";
import { getPublicEstablishment } from "@/lib/establishment/public-establishment-server";
import EstablishmentPage, { generateMetadata } from "./page";

const { getPublicBookingOptions, refresh } = vi.hoisted(() => ({
  getPublicBookingOptions: vi.fn(),
  refresh: vi.fn(),
}));
vi.mock("@/lib/establishment/public-establishment-server", () => ({
  getPublicEstablishment: vi.fn(),
  getPublicBookingOptions,
  getServerConfig: () => ({ publicAppUrl: "https://example.test" }),
}));
vi.mock("next/navigation", () => ({
  useRouter: () => ({ refresh }),
  notFound: () => {
    throw new Error("NOT_FOUND");
  },
}));
const profile = {
  name: "Estúdio Exemplo",
  slug: "estudio-exemplo",
  logo_url: "/api/v1/public/establishments/estudio-exemplo/logo",
};
const props = { params: Promise.resolve({ establishmentSlug: profile.slug }) };
beforeEach(() => {
  vi.mocked(getPublicEstablishment).mockReset().mockResolvedValue(profile);
  getPublicBookingOptions
    .mockReset()
    .mockResolvedValue({ state: "unavailable" });
});
test("preserves the public profile and metadata with an unavailable schedule", async () => {
  render(await EstablishmentPage(props));
  expect(screen.getByRole("heading", { name: profile.name })).toBeVisible();
  expect(
    screen.getByRole("img", { name: `Logo de ${profile.name}` }),
  ).toHaveAttribute("src", profile.logo_url);
  expect(screen.getByText("Agenda indisponível")).toBeVisible();
  expect(
    screen.queryByRole("region", { name: "Endereço" }),
  ).not.toBeInTheDocument();
  expect(screen.queryByRole("navigation")).not.toBeInTheDocument();
  const booking = screen.getByRole("region", { name: "Agendar horário" });
  expect(within(booking).queryByRole("button")).not.toBeInTheDocument();
  const lookup = screen.getByRole("form", { name: "Meus agendamentos" });
  expect(
    within(lookup).getByRole("button", { name: "Consultar" }),
  ).toBeEnabled();
  expect(await generateMetadata(props)).toMatchObject({
    title: profile.name,
    alternates: { canonical: "https://example.test/estudio-exemplo" },
  });
});
test("loads the booking catalog on the server and preserves the profile on a temporary catalog error", async () => {
  getPublicBookingOptions.mockResolvedValue({ state: "error" });
  render(await EstablishmentPage(props));
  expect(getPublicBookingOptions).toHaveBeenCalledWith(profile.slug);
  expect(screen.getByRole("heading", { name: profile.name })).toBeVisible();
  expect(
    screen.getByRole("button", { name: "Tentar novamente" }),
  ).toBeVisible();
  expect(screen.getByRole("form", { name: "Meus agendamentos" })).toBeVisible();
});

test("keeps the appointment lookup visible with an empty catalog", async () => {
  getPublicBookingOptions.mockResolvedValue({
    state: "ready",
    today: "2027-04-05",
    options: { time_zone: "America/Sao_Paulo", services: [] },
  });
  render(await EstablishmentPage(props));
  expect(
    screen.getByText("Nenhum serviço está disponível para agendamento."),
  ).toBeVisible();
  expect(screen.getByRole("form", { name: "Meus agendamentos" })).toBeVisible();
});

test("renders only filled optional data, preserving plain text and link order", async () => {
  vi.mocked(getPublicEstablishment).mockResolvedValue({
    ...profile,
    description: "<b>Sobre o estúdio</b>",
    address: "Rua Exemplo, 10",
    contact_phone: "+5511999999999",
    social_links: [
      { label: "Instagram", url: "https://instagram.com/example" },
      { label: "YouTube", url: "https://youtube.com/@example" },
    ],
  });
  render(await EstablishmentPage(props));
  expect(screen.getByText("<b>Sobre o estúdio</b>")).toBeVisible();
  expect(screen.getByText("Rua Exemplo, 10")).toBeVisible();
  expect(screen.getByRole("link", { name: "+5511999999999" })).toHaveAttribute(
    "href",
    "tel:+5511999999999",
  );
  expect(
    screen
      .getAllByRole("link")
      .slice(1)
      .map((link) => link.textContent),
  ).toEqual(["Instagram", "YouTube"]);
});
test("uses not found for an absent profile and propagates temporary failure", async () => {
  vi.mocked(getPublicEstablishment)
    .mockResolvedValueOnce(null)
    .mockRejectedValueOnce(new Error("Temporary failure"));
  await expect(EstablishmentPage(props)).rejects.toThrow("NOT_FOUND");
  await expect(EstablishmentPage(props)).rejects.toThrow("Temporary failure");
});
