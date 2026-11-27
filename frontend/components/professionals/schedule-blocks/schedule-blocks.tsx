"use client";

import { useEffect, useEffectEvent, useRef, useState } from "react";
import {
  Button,
  Feedback,
  ModalActions,
  RecordListPanel,
  RecordSummary,
  SelectField,
} from "@/components/ui";
import { DEFAULT_PAGE_SIZE, FIRST_PAGE_OFFSET } from "@/lib/api/pagination";
import {
  listScheduleBlocks,
  type ScheduleBlocksPage,
  type ScheduleBlocksQuery,
} from "@/lib/professionals/schedule-blocks-api";
import {
  blockFormatter,
  blockStatusLabel,
  formatBlockInterval,
  parseBlocksPage,
} from "@/lib/professionals/schedule-blocks";
import styles from "./schedule-blocks.module.css";

type Props = {
  professionalId: string;
  sessionKey?: string;
  canWrite?: boolean;
  onClose?: () => void;
  onUnauthorized?: () => void;
};
type ListState =
  | { status: "loading" | "error" | "unauthorized" }
  | { status: "success"; page: ScheduleBlocksPage };

export function ScheduleBlocks(props: Props) {
  return (
    <ScheduleBlocksRequest
      key={JSON.stringify([props.sessionKey, props.professionalId])}
      {...props}
    />
  );
}

function ScheduleBlocksRequest({
  professionalId,
  canWrite = true,
  onClose,
  onUnauthorized,
}: Props) {
  const [list, setList] = useState<ListState>({ status: "loading" });
  const [filter, setFilter] = useState<ScheduleBlocksQuery["view"]>("upcoming");
  const [offset, setOffset] = useState(FIRST_PAGE_OFFSET);
  const [reload, setReload] = useState(0);
  const activeRead = useRef<AbortController | null>(null);
  const invalidate = useEffectEvent(() => {
    setList({ status: "unauthorized" });
    onUnauthorized?.();
  });

  useEffect(() => {
    const controller = new AbortController();
    activeRead.current = controller;
    const query: ScheduleBlocksQuery = {
      view: filter,
      limit: DEFAULT_PAGE_SIZE,
      offset,
    };
    void listScheduleBlocks(professionalId, query, controller.signal)
      .then((result) => {
        if (controller.signal.aborted) return;
        if (result.status === 401) {
          invalidate();
          return;
        }
        const page =
          result.state === "success" && result.status === 200
            ? parseBlocksPage(result.data, professionalId, query)
            : null;
        setList(page ? { status: "success", page } : { status: "error" });
      })
      .catch(() => {
        if (!controller.signal.aborted) setList({ status: "error" });
      });
    return () => controller.abort();
  }, [professionalId, filter, offset, reload]);

  function loadPage(nextOffset: number, nextFilter = filter) {
    activeRead.current?.abort();
    setList({ status: "loading" });
    setOffset(nextOffset);
    setFilter(nextFilter);
    setReload((current) => current + 1);
  }

  if (list.status === "unauthorized") return null;
  const formatter =
    list.status === "success" ? blockFormatter(list.page.time_zone) : null;
  const readOnly =
    !canWrite || (list.status === "success" && !list.page.can_write);

  return (
    <div className={styles.panel}>
      {list.status === "success" ? (
        <p>
          Fuso horário <strong>{list.page.time_zone}</strong>
        </p>
      ) : null}
      <SelectField
        label="Mostrar"
        value={filter}
        fieldClassName={styles.filter}
        onChange={(event) =>
          loadPage(
            FIRST_PAGE_OFFSET,
            event.target.value === "history" ? "history" : "upcoming",
          )
        }
      >
        <option value="upcoming">Vigentes e futuros</option>
        <option value="history">Histórico</option>
      </SelectField>
      {readOnly ? (
        <Feedback variant="warning" title="Modo somente leitura">
          Alterações ficam disponíveis com acesso ativo.
        </Feedback>
      ) : null}
      <RecordListPanel
        title="Bloqueios de agenda"
        label="Lista de bloqueios"
        paginationLabel="Paginação de bloqueios"
        view={list}
        busy={false}
        messages={{
          loading: "Carregando bloqueios…",
          empty:
            filter === "history"
              ? "Nenhum bloqueio no histórico."
              : "Nenhum bloqueio vigente ou futuro.",
          errorTitle: "Não foi possível consultar os bloqueios",
          errorDescription: "Tente consultar a lista novamente.",
        }}
        getKey={(block) => block.id}
        onRefresh={() => loadPage(offset)}
        onPageChange={loadPage}
        renderItem={(block) =>
          formatter && (
            <RecordSummary
              title={formatBlockInterval(block, formatter)}
              status={{ label: blockStatusLabel(block) }}
            >
              {block.reason ? (
                <p className={styles.reason}>{block.reason}</p>
              ) : null}
            </RecordSummary>
          )
        }
      />
      {onClose ? (
        <ModalActions>
          <Button variant="secondary" onClick={onClose}>
            Fechar
          </Button>
        </ModalActions>
      ) : null}
    </div>
  );
}
