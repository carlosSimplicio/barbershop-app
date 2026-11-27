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
  editScheduleBlock,
  listScheduleBlocks,
  type ScheduleBlock,
  type ScheduleBlocksPage,
  type ScheduleBlocksQuery,
} from "@/lib/professionals/schedule-blocks-api";
import {
  blockFormatter,
  blockChanges,
  blockStatusLabel,
  formatBlockInterval,
  isHistoryBlock,
  isScheduleBlock,
  parseBlocksPage,
  type ScheduleBlockValues,
} from "@/lib/professionals/schedule-blocks";
import { ScheduleBlockForm } from "./schedule-block-form";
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
type BlockForm = { timeZone: string; original?: ScheduleBlock };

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
  const [form, setForm] = useState<BlockForm | null>(null);
  const [notice, setNotice] = useState<Notice | null>(null);
  const activeRead = useRef<AbortController | null>(null);
  const sessionInvalid = useRef(false);
  const listPanel = useRef<HTMLElement>(null);
  const formAction = useRef<HTMLButtonElement | null>(null);
  const lastAttempt = useRef<{ signature: string; key: string } | null>(null);
  const { begin, isPending, submitting } = useMutationRequest(onBusyChange);

  function invalidate() {
    sessionInvalid.current = true;
    activeRead.current?.abort();
    lastAttempt.current = null;
    setForm(null);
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
      })
      .finally(() => {
        if (activeRead.current === controller) activeRead.current = null;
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
    setForm(null);
    setNotice(null);
    lastAttempt.current = null;
  }

  function openForm(trigger: HTMLButtonElement, original?: ScheduleBlock) {
    if (!writable || busy || filter === "history" || isPending()) return;
    formAction.current = trigger;
    setNotice(null);
    setForm({ timeZone: list.page.time_zone, original });
  }

  async function save(values: ScheduleBlockValues) {
    if (!writable || !form || busy || sessionInvalid.current) return;
    const { original, timeZone } = form;
    const changes = original ? blockChanges(original, values) : values;
    if (original && Object.keys(changes).length === 0) return;
    const request = begin();
    if (!request) return;
    setNotice(null);
    const failure = (detail = "Confira os campos e tente novamente.") =>
      setNotice({
        title: original
          ? "Não foi possível editar o bloqueio"
          : "Não foi possível criar o bloqueio",
        detail,
        variant: "error",
      });
    try {
      const result = original
        ? await editScheduleBlock(
            professionalId,
            original.id,
            changes,
            request.signal,
          )
        : await createScheduleBlock(
            professionalId,
            {
              ...values,
              time_zone: timeZone,
              operation_key: operationKey(timeZone, values),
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
      if (
        result.state === "error" &&
        result.status === 409 &&
        result.error.code === "block_started"
      ) {
        failure(
          "O bloqueio começou. Atualize a lista antes de alterar o início.",
        );
        return;
      }
      if (
        result.state === "error" &&
        result.status === 409 &&
        result.error.code === "block_read_only"
      ) {
        failure("Este bloqueio está disponível somente para consulta.");
        return;
      }
      const block =
        result.state === "success" &&
        result.status === (original ? 200 : 201) &&
        isScheduleBlock(result.data)
          ? result.data
          : null;
      if (
        !block ||
        (original && block.id !== original.id) ||
        (changes.starts_at !== undefined &&
          Date.parse(block.starts_at) !== Date.parse(changes.starts_at)) ||
        (changes.ends_at !== undefined &&
          Date.parse(block.ends_at) !== Date.parse(changes.ends_at)) ||
        (changes.reason !== undefined &&
          (block.reason ?? null) !== changes.reason)
      ) {
        failure();
        return;
      }
      lastAttempt.current = null;
      setForm(null);
      setNotice({
        variant: "success",
        title: original ? "Bloqueio atualizado" : "Bloqueio criado",
      });
      setList((current) =>
        current.status === "success"
          ? {
              ...current,
              page: pageAfterWrite(current.page, block),
              refreshFailed: false,
            }
          : current,
      );
      if (
        activeRead.current ||
        !original ||
        isHistoryBlock(block) ||
        (Date.parse(block.starts_at) !== Date.parse(original.starts_at) &&
          (list.page.offset > FIRST_PAGE_OFFSET || list.page.has_more))
      ) {
        activeRead.current?.abort();
        setReload((current) => current + 1);
      }
    } catch {
      if (!request.signal.aborted && !sessionInvalid.current) failure();
    } finally {
      request.finish();
    }
  }

  function operationKey(timeZone: string, values: ScheduleBlockValues) {
    const signature = JSON.stringify([timeZone, values]);
    if (lastAttempt.current?.signature !== signature)
      lastAttempt.current = { signature, key: crypto.randomUUID() };
    return lastAttempt.current.key;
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
            aria-haspopup="dialog"
            disabled={interactionsBlocked}
            onClick={(event) => openForm(event.currentTarget)}
          >
            Novo bloqueio
          </Button>
        </ModalActions>
      ) : null}
      {form ? (
        <Modal
          open
          title={form.original ? "Editar bloqueio" : "Novo bloqueio"}
          onClose={closeForm}
          closeDisabled={submitting}
          returnFocusRef={formAction}
          fallbackFocusRef={listPanel}
        >
          <ScheduleBlockForm
            timeZone={form.timeZone}
            initial={form.original}
            disabled={!writable || busy}
            submitting={submitting}
            notice={feedback}
            onSave={(values) => void save(values)}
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
        renderItem={(block) => {
          if (!formatter) return null;
          const interval = formatBlockInterval(block, formatter);
          return (
            <RecordSummary
              title={interval}
              status={{ label: blockStatusLabel(block) }}
              actions={
                writable &&
                !isHistoryBlock(block) && (
                  <ModalActions>
                    <Button
                      aria-haspopup="dialog"
                      aria-label={`Editar bloqueio de ${interval}`}
                      disabled={interactionsBlocked}
                      onClick={(event) => openForm(event.currentTarget, block)}
                    >
                      Editar
                    </Button>
                  </ModalActions>
                )
              }
            >
              {block.reason ? (
                <p className={styles.reason}>{block.reason}</p>
              ) : null}
            </RecordSummary>
          );
        }}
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

function pageAfterWrite(
  page: ScheduleBlocksPage,
  block: ScheduleBlock,
): ScheduleBlocksPage {
  const present = page.items.some((item) => item.id === block.id);
  if (isHistoryBlock(block))
    return present
      ? { ...page, items: page.items.filter((item) => item.id !== block.id) }
      : page;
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
