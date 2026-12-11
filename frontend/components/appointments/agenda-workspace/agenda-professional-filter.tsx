"use client";

import { useEffect, useState } from "react";

import { Button, Feedback, SelectField } from "@/components/ui";
import {
  DEFAULT_PAGE_SIZE,
  FIRST_PAGE_OFFSET,
  MAX_PAGE_OFFSET,
} from "@/lib/api/pagination";
import { isProfessionalList } from "@/lib/professionals/professional-operation-result";
import {
  listProfessionals,
  type Professional,
  type ProfessionalList,
} from "@/lib/professionals/professionals-api";

import styles from "./agenda-workspace.module.css";

type ProfessionalRead = {
  request: { offset: number };
  page?: ProfessionalList;
};

export type AgendaProfessional = Pick<Professional, "id" | "name" | "active">;

export function AgendaProfessionalFilter({
  selected,
  onSelect,
}: {
  selected?: AgendaProfessional;
  onSelect: (professional?: AgendaProfessional) => void;
}) {
  const [request, setRequest] = useState({ offset: FIRST_PAGE_OFFSET });
  const [read, setRead] = useState<ProfessionalRead>();
  const current = read?.request === request ? read : undefined;
  const page = current?.page;
  const available = page?.items ?? [];
  const choices =
    selected &&
    !available.some((professional) => professional.id === selected.id)
      ? [selected, ...available]
      : available;

  useEffect(() => {
    const controller = new AbortController();
    void listProfessionals({
      limit: DEFAULT_PAGE_SIZE,
      offset: request.offset,
      signal: controller.signal,
    })
      .then((result) => {
        if (controller.signal.aborted) return;
        const page =
          result.state === "success" &&
          result.status === 200 &&
          isProfessionalList(result.data) &&
          result.data.offset === request.offset
            ? result.data
            : undefined;
        setRead({ request, page });
      })
      .catch(() => {
        if (!controller.signal.aborted) setRead({ request });
      });
    return () => controller.abort();
  }, [request]);

  return (
    <div>
      <SelectField
        label="Profissional"
        value={selected?.id ?? ""}
        disabled={!page}
        onChange={(event) =>
          onSelect(
            choices.find((item) => item.id === event.currentTarget.value),
          )
        }
      >
        <option value="">Todos os profissionais</option>
        {choices.map((professional) => (
          <option key={professional.id} value={professional.id}>
            {professional.name}
            {professional.active ? "" : " (Inativo)"}
          </option>
        ))}
      </SelectField>
      {current && !page ? (
        <Feedback
          variant="error"
          title="Não foi possível carregar os profissionais"
          action={
            <Button
              variant="secondary"
              onClick={() => setRequest((previous) => ({ ...previous }))}
            >
              Tentar novamente
            </Button>
          }
        >
          A agenda continua disponível para consulta.
        </Feedback>
      ) : null}
      {page && (page.has_more || page.offset > FIRST_PAGE_OFFSET) ? (
        <nav
          aria-label="Páginas de profissionais"
          className={styles.filterNavigation}
        >
          <Button
            variant="secondary"
            disabled={page.offset === FIRST_PAGE_OFFSET}
            onClick={() =>
              setRequest({
                offset: Math.max(FIRST_PAGE_OFFSET, page.offset - page.limit),
              })
            }
          >
            Profissionais anteriores
          </Button>
          <Button
            variant="secondary"
            disabled={
              !page.has_more || page.offset > MAX_PAGE_OFFSET - page.limit
            }
            onClick={() => setRequest({ offset: page.offset + page.limit })}
          >
            Próximos profissionais
          </Button>
        </nav>
      ) : null}
    </div>
  );
}
