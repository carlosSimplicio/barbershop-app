import { useEffect, useRef, useState } from "react";

import { Button, SelectField } from "@/components/ui";
import {
  DEFAULT_PAGE_SIZE,
  FIRST_PAGE_OFFSET,
  MAX_PAGE_OFFSET,
} from "@/lib/api/pagination";
import {
  agendaPaymentMethods,
  isAgendaPaymentMethod,
} from "@/lib/appointments/agenda-display";
import { listOfferings } from "@/lib/catalog/catalog-api";
import { isRecord } from "@/lib/establishment/public-booking";
import type {
  DashboardFilters,
  DashboardFilterOption,
} from "@/lib/finance/financial-dashboard";
import { listProfessionals } from "@/lib/professionals/professionals-api";

import styles from "./owner-financial-dashboard.module.css";

type DashboardFiltersProps = {
  filters: DashboardFilters;
  onChange: (filters: DashboardFilters) => void;
};

type CatalogOption = { id: string; name: string; active: boolean };
type OptionsLoader = typeof listProfessionals | typeof listOfferings;
type CatalogFilterProps = {
  label: string;
  allLabel: string;
  pluralLabel: string;
  selection?: DashboardFilterOption;
  onChange: (option: DashboardFilterOption | undefined) => void;
  loadOptions: OptionsLoader;
};

type CatalogState = {
  status: "loading" | "ready" | "error";
  items: CatalogOption[];
  nextOffset?: number;
};

export function DashboardFilterFields({
  filters,
  onChange,
}: DashboardFiltersProps) {
  return (
    <>
      <CatalogFilter
        label="Profissional"
        allLabel="Todos os profissionais"
        pluralLabel="profissionais"
        loadOptions={listProfessionals}
        selection={filters.professional}
        onChange={(professional) => onChange({ ...filters, professional })}
      />
      <CatalogFilter
        label="Serviço"
        allLabel="Todos os serviços"
        pluralLabel="serviços"
        loadOptions={listOfferings}
        selection={filters.service}
        onChange={(service) => onChange({ ...filters, service })}
      />
      <SelectField
        label="Forma de pagamento"
        value={filters.paymentMethod ?? ""}
        onChange={(event) => {
          const value = event.currentTarget.value;
          onChange({
            ...filters,
            paymentMethod: isAgendaPaymentMethod(value) ? value : undefined,
          });
        }}
      >
        <option value="">Todas as formas</option>
        {Object.entries(agendaPaymentMethods).map(([value, label]) => (
          <option key={value} value={value}>
            {label}
          </option>
        ))}
      </SelectField>
    </>
  );
}

function CatalogFilter({
  label,
  allLabel,
  pluralLabel,
  selection,
  onChange,
  loadOptions,
}: CatalogFilterProps) {
  const [request, setRequest] = useState({ offset: FIRST_PAGE_OFFSET });
  const [catalog, setCatalog] = useState<CatalogState>({
    status: "loading",
    items: [],
  });
  const select = useRef<HTMLSelectElement>(null);
  const nextOffset = catalog.nextOffset;

  useEffect(() => {
    const controller = new AbortController();
    function showError() {
      if (!controller.signal.aborted)
        setCatalog((current) => ({ ...current, status: "error" }));
    }
    void loadOptions({
      limit: DEFAULT_PAGE_SIZE,
      offset: request.offset,
      signal: controller.signal,
    })
      .then((result) => {
        if (controller.signal.aborted) return;
        if (
          result.state !== "success" ||
          result.status !== 200 ||
          !isCatalogPage(result.data, request.offset)
        ) {
          showError();
          return;
        }
        const { items, has_more } = result.data;
        const offset = request.offset + DEFAULT_PAGE_SIZE;
        setCatalog((current) => ({
          status: "ready",
          items: [
            ...new Map(
              [...current.items, ...items].map((item) => [item.id, item]),
            ).values(),
          ],
          nextOffset:
            has_more && offset <= MAX_PAGE_OFFSET ? offset : undefined,
        }));
      })
      .catch(showError);
    return () => controller.abort();
  }, [loadOptions, request]);

  function loadPage(offset: number) {
    select.current?.focus();
    setCatalog((current) => ({ ...current, status: "loading" }));
    setRequest({ offset });
  }

  return (
    <div className={styles.catalogFilter}>
      <SelectField
        ref={select}
        label={label}
        value={selection?.id ?? ""}
        hint={
          catalog.status === "loading"
            ? `Carregando ${pluralLabel}…`
            : undefined
        }
        onChange={(event) => {
          const item = catalog.items.find(
            ({ id }) => id === event.currentTarget.value,
          );
          onChange(
            item ? { id: item.id, label: optionLabel(item) } : undefined,
          );
        }}
      >
        <option value="">{allLabel}</option>
        {catalog.items.map((item) => (
          <option key={item.id} value={item.id}>
            {optionLabel(item)}
          </option>
        ))}
      </SelectField>
      {catalog.status === "error" ? (
        <Button
          type="button"
          variant="secondary"
          onClick={() => loadPage(request.offset)}
        >
          Recarregar {pluralLabel}
        </Button>
      ) : null}
      {catalog.status === "ready" && nextOffset !== undefined ? (
        <Button
          type="button"
          variant="secondary"
          onClick={() => loadPage(nextOffset)}
        >
          Carregar mais {pluralLabel}
        </Button>
      ) : null}
    </div>
  );
}

function optionLabel(option: CatalogOption) {
  return option.active ? option.name : `${option.name} (inativo)`;
}

function isCatalogPage(
  value: unknown,
  offset: number,
): value is { items: CatalogOption[]; has_more: boolean } {
  return (
    isRecord(value) &&
    value.limit === DEFAULT_PAGE_SIZE &&
    value.offset === offset &&
    typeof value.has_more === "boolean" &&
    Array.isArray(value.items) &&
    value.items.length <= DEFAULT_PAGE_SIZE &&
    (!value.has_more || value.items.length === DEFAULT_PAGE_SIZE) &&
    value.items.every(
      (item) =>
        isRecord(item) &&
        typeof item.id === "string" &&
        item.id.length > 0 &&
        typeof item.name === "string" &&
        item.name.length > 0 &&
        typeof item.active === "boolean",
    )
  );
}

export function ConsultedDashboardFilters({
  filters,
}: {
  filters: DashboardFilters;
}) {
  return (
    <div className={styles.consultedFilters}>
      <dl aria-label="Filtros consultados">
        {filters.professional ? (
          <div>
            <dt>Profissional</dt>
            <dd>{filters.professional.label}</dd>
          </div>
        ) : null}
        {filters.service ? (
          <div>
            <dt>Serviço</dt>
            <dd>{filters.service.label}</dd>
          </div>
        ) : null}
        {filters.paymentMethod ? (
          <div>
            <dt>Forma de pagamento</dt>
            <dd>{agendaPaymentMethods[filters.paymentMethod]}</dd>
          </div>
        ) : null}
      </dl>
      <p>Despesas e resultado líquido ficam na visão geral.</p>
    </div>
  );
}
