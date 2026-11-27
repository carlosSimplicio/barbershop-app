"use client";

import { useEffect, useEffectEvent, useRef, useState } from "react";
import {
  Button,
  Feedback,
  Modal,
  ModalActions,
  RecordListPanel,
  RecordSummary,
  SelectField,
} from "@/components/ui";
import { DEFAULT_PAGE_SIZE, FIRST_PAGE_OFFSET } from "@/lib/api/pagination";
import { useMutationRequest } from "@/lib/api/use-mutation-request/use-mutation-request";
import {
  createScheduleBlock,
  listScheduleBlocks,
  type ScheduleBlock,
  type ScheduleBlocksPage,
  type ScheduleBlocksQuery,
} from "@/lib/professionals/schedule-blocks-api";
import {
  blockFormatter,
  blockStatusLabel,
  formatBlockInterval,
  isHistoryBlock,
  isScheduleBlock,
  parseBlocksPage,
} from "@/lib/professionals/schedule-blocks";
import {
  ScheduleBlockForm,
  type ScheduleBlockValues,
} from "./schedule-block-form";
import styles from "./schedule-blocks.module.css";

type Props = {
  professionalId: string;
  sessionKey?: string;
  canWrite?: boolean;
  busy?: boolean;
  onClose?: () => void;
  onBusyChange?: (pending: boolean) => void;
  onReadOnly?: () => void;
  onUnauthorized?: () => void;
};
type ListState =
  | { status: "loading" | "error" | "unauthorized" }
  | { status: "success"; page: ScheduleBlocksPage; refreshFailed?: boolean };
type Notice = { title: string; variant: "error" | "success"; detail?: string };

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
  busy = false,
  onClose,
  onBusyChange,
  onReadOnly,
  onUnauthorized,
}: Props) {
  const [list, setList] = useState<ListState>({ status: "loading" });
  const [filter, setFilter] = useState<ScheduleBlocksQuery["view"]>("upcoming");
  const [offset, setOffset] = useState(FIRST_PAGE_OFFSET);
  const [reload, setReload] = useState(0);
  const [writeRefused, setWriteRefused] = useState(false);
  const [creationZone, setCreationZone] = useState<string | null>(null);
  const [notice, setNotice] = useState<Notice | null>(null);
  const activeRead = useRef<AbortController | null>(null);
  const sessionInvalid = useRef(false);
  const listPanel = useRef<HTMLElement>(null);
  const createAction = useRef<HTMLButtonElement>(null);
  const lastAttempt = useRef<{ signature: string; key: string } | null>(null);
  const { begin, isPending, submitting } = useMutationRequest(onBusyChange);

  function invalidate() {
    sessionInvalid.current = true;
    activeRead.current?.abort();
    lastAttempt.current = null;
    setCreationZone(null);
    setNotice(null);
    setList({ status: "unauthorized" });
    onUnauthorized?.();
  }
  const invalidateFromRead = useEffectEvent(invalidate);

  useEffect(() => {
    if (sessionInvalid.current) return;
    const controller = new AbortController();
    activeRead.current = controller;
    const query: ScheduleBlocksQuery = {
      view: filter,
      limit: DEFAULT_PAGE_SIZE,
      offset,
    };
    function reportReadFailure() {
      setList((current) =>
        current.status === "success"
          ? { ...current, refreshFailed: true }
          : { status: "error" },
      );
    }
    void listScheduleBlocks(professionalId, query, controller.signal)
      .then((result) => {
        if (controller.signal.aborted) return;
        if (result.status === 401) {
          invalidateFromRead();
          return;
        }
        const page =
          result.state === "success" && result.status === 200
            ? parseBlocksPage(result.data, professionalId, query)
            : null;
        if (page) setList({ status: "success", page });
        else reportReadFailure();
      })
      .catch(() => {
        if (!controller.signal.aborted) reportReadFailure();
      });
    return () => controller.abort();
  }, [professionalId, filter, offset, reload]);

  function loadPage(nextOffset: number, nextFilter = filter) {
    if (busy || isPending()) return;
    activeRead.current?.abort();
    setNotice(null);
    setList({ status: "loading" });
    setOffset(nextOffset);
    setFilter(nextFilter);
    setReload((current) => current + 1);
  }

  const readOnly =
    writeRefused ||
    !canWrite ||
    (list.status === "success" && !list.page.can_write);
  const writable = list.status === "success" && !readOnly;

  function closeForm() {
    if (isPending()) return;
    setCreationZone(null);
    setNotice(null);
    lastAttempt.current = null;
  }

  async function create(values: ScheduleBlockValues) {
    if (!writable || !creationZone || busy || sessionInvalid.current) return;
    const request = begin();
    if (!request) return;
    setNotice(null);
    const failure = (detail = "Confira os campos e tente novamente.") =>
      setNotice({
        title: "Não foi possível criar o bloqueio",
        detail,
        variant: "error",
      });
    try {
      const signature = JSON.stringify([creationZone, values]);
      if (lastAttempt.current?.signature !== signature) {
        lastAttempt.current = { signature, key: crypto.randomUUID() };
      }
      const result = await createScheduleBlock(
        professionalId,
        {
          ...values,
          time_zone: creationZone,
          operation_key: lastAttempt.current.key,
        },
        request.signal,
      );
      if (request.signal.aborted || sessionInvalid.current) return;
      if (result.status === 401) {
        invalidate();
        return;
      }
      if (
        result.state === "error" &&
        result.status === 403 &&
        result.error.code === "read_only"
      ) {
        setWriteRefused(true);
        onReadOnly?.();
        failure("O estabelecimento está em modo somente leitura.");
        return;
      }
      if (
        result.state === "error" &&
        result.status === 409 &&
        result.error.code === "time_zone_changed"
      ) {
        failure(
          "O fuso mudou. Feche o formulário, atualize a lista e informe os horários novamente.",
        );
        return;
      }
      const block =
        result.state === "success" &&
        result.status === 201 &&
        isScheduleBlock(result.data)
          ? result.data
          : null;
      if (
        !block ||
        Date.parse(block.starts_at) !== Date.parse(values.starts_at) ||
        Date.parse(block.ends_at) !== Date.parse(values.ends_at) ||
        (block.reason ?? null) !== values.reason
      ) {
        failure();
        return;
      }
      lastAttempt.current = null;
      setCreationZone(null);
      setNotice({ variant: "success", title: "Bloqueio criado" });
      setList((current) =>
        current.status === "success"
          ? {
              ...current,
              page: pageAfterCreation(current.page, block),
              refreshFailed: false,
            }
          : current,
      );
      activeRead.current?.abort();
      setReload((current) => current + 1);
    } catch {
      if (!request.signal.aborted && !sessionInvalid.current) failure();
    } finally {
      request.finish();
    }
  }

  if (list.status === "unauthorized") return null;
  const formatter =
    list.status === "success" ? blockFormatter(list.page.time_zone) : null;
  const interactionsBlocked = busy || submitting;
  const feedback = notice ? (
    <Feedback variant={notice.variant} title={notice.title}>
      {notice.detail}
    </Feedback>
  ) : null;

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
        disabled={interactionsBlocked}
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
      {writable && filter === "upcoming" ? (
        <ModalActions>
          <Button
            ref={createAction}
            aria-haspopup="dialog"
            disabled={interactionsBlocked}
            onClick={() => {
              setNotice(null);
              setCreationZone(list.page.time_zone);
            }}
          >
            Novo bloqueio
          </Button>
        </ModalActions>
      ) : null}
      {creationZone ? (
        <Modal
          open
          title="Novo bloqueio"
          onClose={closeForm}
          closeDisabled={submitting}
          returnFocusRef={createAction}
          fallbackFocusRef={listPanel}
        >
          <ScheduleBlockForm
            timeZone={creationZone}
            disabled={!writable || busy}
            submitting={submitting}
            notice={feedback}
            onSave={(values) => void create(values)}
            onCancel={closeForm}
          />
        </Modal>
      ) : (
        feedback
      )}
      {list.status === "success" && list.refreshFailed ? (
        <Feedback variant="warning" title="Não foi possível atualizar a lista">
          Use Atualizar lista para consultar novamente.
        </Feedback>
      ) : null}
      <RecordListPanel
        ref={listPanel}
        title="Bloqueios de agenda"
        label="Lista de bloqueios"
        paginationLabel="Paginação de bloqueios"
        view={list}
        busy={interactionsBlocked}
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
          <Button
            variant="secondary"
            disabled={interactionsBlocked}
            onClick={() => {
              if (!isPending()) onClose();
            }}
          >
            Fechar
          </Button>
        </ModalActions>
      ) : null}
    </div>
  );
}

function pageAfterCreation(
  page: ScheduleBlocksPage,
  block: ScheduleBlock,
): ScheduleBlocksPage {
  if (isHistoryBlock(block)) return page;
  const present = page.items.some((item) => item.id === block.id);
  // A later page does not know the intervals that precede its first item.
  if (!present && page.offset !== FIRST_PAGE_OFFSET) return page;
  const items = [...page.items.filter((item) => item.id !== block.id), block];
  items.sort(
    (left, right) =>
      Date.parse(left.starts_at) - Date.parse(right.starts_at) ||
      left.id.localeCompare(right.id),
  );
  return {
    ...page,
    items: items.slice(0, page.limit),
    has_more: page.has_more || items.length > page.limit,
  };
}
