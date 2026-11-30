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
import type { ApiResult } from "@/lib/api/client";
import { useMutationRequest } from "@/lib/api/use-mutation-request/use-mutation-request";
import {
  cancelScheduleBlock,
  createScheduleBlock,
  editScheduleBlock,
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
  isScheduleBlockTimestamp,
  parseBlocksPage,
  type ScheduleBlockValues,
} from "@/lib/professionals/schedule-blocks";
import {
  ScheduleBlockForm,
  type ScheduleBlockSubmission,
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
type Notice = {
  title: string;
  variant: "error" | "success";
  detail?: string;
  startInPast?: true;
};
type BlockDialog =
  | { kind: "form"; timeZone: string; original?: ScheduleBlock }
  | { kind: "cancellation"; block: ScheduleBlock; interval: string };
type Mutation<TBlock extends ScheduleBlock> = {
  send: (signal: AbortSignal) => Promise<ApiResult<TBlock>>;
  status: 200 | 201;
  accepts: (block: TBlock) => boolean;
  needsRefresh: (block: ScheduleBlock, page: ScheduleBlocksPage) => boolean;
  success: string;
  failure: string;
};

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
  const [pageCursors, setPageCursors] = useState<
    Record<number, string | undefined>
  >({});
  const cursor = pageCursors[offset];
  const [reload, setReload] = useState(0);
  const [writeRefused, setWriteRefused] = useState(false);
  const [dialog, setDialog] = useState<BlockDialog | null>(null);
  const [notice, setNotice] = useState<Notice | null>(null);
  const activeRead = useRef<AbortController | null>(null);
  const sessionInvalid = useRef(false);
  const listPanel = useRef<HTMLElement>(null);
  const dialogAction = useRef<HTMLButtonElement | null>(null);
  const lastAttempt = useRef<{ signature: string; key: string } | null>(null);
  const { begin, isPending, submitting } = useMutationRequest(onBusyChange);

  function invalidate() {
    sessionInvalid.current = true;
    activeRead.current?.abort();
    lastAttempt.current = null;
    setDialog(null);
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
      cursor,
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
        if (!page) {
          reportReadFailure();
          return;
        }
        if (offset > FIRST_PAGE_OFFSET && page.items.length === 0) {
          setList({ status: "loading" });
          setOffset(Math.max(FIRST_PAGE_OFFSET, offset - page.limit));
          return;
        }
        setList({ status: "success", page });
      })
      .catch(() => {
        if (!controller.signal.aborted) reportReadFailure();
      })
      .finally(() => {
        if (activeRead.current === controller) activeRead.current = null;
      });
    return () => controller.abort();
  }, [professionalId, filter, offset, cursor, reload]);

  function loadPage(nextOffset: number, nextFilter = filter) {
    if (dialog || busy || isPending()) return;
    activeRead.current?.abort();
    setNotice(null);
    setList({ status: "loading" });
    if (nextFilter !== filter) {
      setPageCursors({});
    } else if (nextOffset > offset && list.status === "success") {
      setPageCursors((current) => ({
        ...current,
        [nextOffset]: list.page.next_cursor,
      }));
    }
    setOffset(nextOffset);
    setFilter(nextFilter);
    setReload((current) => current + 1);
  }

  const readOnly =
    writeRefused ||
    !canWrite ||
    (list.status === "success" && !list.page.can_write);
  const writable = list.status === "success" && !readOnly;

  function closeDialog() {
    if (isPending()) return;
    setDialog(null);
    setNotice(null);
    lastAttempt.current = null;
  }

  function openForm(trigger: HTMLButtonElement, original?: ScheduleBlock) {
    if (list.status !== "success") return;
    openDialog(trigger, {
      kind: "form",
      timeZone: list.page.time_zone,
      original,
    });
  }

  function openDialog(trigger: HTMLButtonElement, next: BlockDialog) {
    if (!writable || dialog || busy || filter === "history" || isPending())
      return;
    dialogAction.current = trigger;
    setNotice(null);
    setDialog(next);
  }

  function save(submission: ScheduleBlockSubmission) {
    if (dialog?.kind !== "form") return;
    const { original, timeZone } = dialog;
    if (submission.kind === "create") {
      const { values } = submission;
      void mutate({
        send: (signal) =>
          createScheduleBlock(
            professionalId,
            {
              ...values,
              time_zone: timeZone,
              operation_key: operationKey(timeZone, values),
            },
            signal,
          ),
        status: 201,
        accepts: (block) =>
          lastAttempt.current !== null &&
          block.operation_key === lastAttempt.current.key,
        needsRefresh: () => true,
        success: "Bloqueio criado",
        failure: "Não foi possível criar o bloqueio",
      });
      return;
    }

    if (!original) return;
    const { changes } = submission;
    void mutate({
      send: (signal) =>
        editScheduleBlock(professionalId, original.id, changes, signal),
      status: 200,
      accepts: (block) =>
        block.id === original.id &&
        (changes.starts_at === undefined ||
          Date.parse(block.starts_at) === Date.parse(changes.starts_at)) &&
        (changes.ends_at === undefined ||
          Date.parse(block.ends_at) === Date.parse(changes.ends_at)) &&
        (changes.reason === undefined ||
          (block.reason ?? null) === changes.reason),
      needsRefresh: (block, page) =>
        isHistoryBlock(block) ||
        (block.starts_at !==
          page.items.find((item) => item.id === block.id)?.starts_at &&
          (page.offset > FIRST_PAGE_OFFSET || page.has_more)),
      success: "Bloqueio atualizado",
      failure: "Não foi possível editar o bloqueio",
    });
  }

  function confirmCancellation() {
    if (dialog?.kind !== "cancellation") return;
    const blockId = dialog.block.id;
    void mutate({
      send: (signal) => cancelScheduleBlock(professionalId, blockId, signal),
      status: 200,
      accepts: (block) => block.id === blockId && block.status === "cancelled",
      needsRefresh: () => true,
      success: "Bloqueio cancelado",
      failure: "Não foi possível cancelar o bloqueio",
    });
  }

  async function mutate<TBlock extends ScheduleBlock>(
    mutation: Mutation<TBlock>,
  ) {
    if (!writable || busy || sessionInvalid.current) return;
    const request = begin();
    if (!request) return;
    setNotice(null);
    const failure = (
      detail = "Você pode tentar novamente ou fechar esta janela.",
    ) =>
      setNotice({
        title: mutation.failure,
        detail,
        variant: "error",
      });
    try {
      const result = await mutation.send(request.signal);
      if (request.signal.aborted || sessionInvalid.current) return;
      if (result.status === 401) {
        invalidate();
        return;
      }
      if (
        dialog?.kind === "form" &&
        result.state === "error" &&
        result.status === 400 &&
        result.error.code === "validation_failed" &&
        result.error.fields?.some(
          ({ field, code }) =>
            field === "starts_at" && code === "start_in_past",
        )
      ) {
        setNotice({
          title: mutation.failure,
          variant: "error",
          startInPast: true,
        });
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
        dialog?.kind === "form" &&
        dialog.original &&
        result.state === "error" &&
        result.status === 409 &&
        result.error.code === "block_started"
      ) {
        const currentStart =
          "current_start" in result.error
            ? result.error.current_start
            : undefined;
        const currentEnd =
          "current_end" in result.error ? result.error.current_end : undefined;
        const currentInterval =
          isScheduleBlockTimestamp(currentStart) &&
          isScheduleBlockTimestamp(currentEnd) &&
          Date.parse(currentStart) < Date.parse(currentEnd)
            ? { starts_at: currentStart, ends_at: currentEnd }
            : undefined;
        setDialog({
          ...dialog,
          original: {
            ...dialog.original,
            status: "ongoing",
            ...currentInterval,
          },
        });
        failure(
          "O bloqueio começou e o início foi preservado. Confira o fim e o motivo antes de salvar.",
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
        result.status === mutation.status &&
        isScheduleBlock(result.data)
          ? result.data
          : null;
      if (!block || !mutation.accepts(block)) {
        failure();
        return;
      }
      lastAttempt.current = null;
      setDialog(null);
      setNotice({
        variant: "success",
        title: mutation.success,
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
      if (activeRead.current || mutation.needsRefresh(block, list.page)) {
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
      {dialog ? (
        <Modal
          open
          title={
            dialog.kind === "cancellation"
              ? "Cancelar bloqueio"
              : dialog.original
                ? "Editar bloqueio"
                : "Novo bloqueio"
          }
          description={
            dialog.kind === "cancellation" ? dialog.interval : undefined
          }
          onClose={closeDialog}
          closeDisabled={submitting}
          returnFocusRef={dialogAction}
          fallbackFocusRef={listPanel}
        >
          {dialog.kind === "form" ? (
            <ScheduleBlockForm
              timeZone={dialog.timeZone}
              initial={dialog.original}
              disabled={!writable || busy}
              submitting={submitting}
              notice={feedback}
              startInPast={notice?.startInPast}
              onStartChange={() => {
                if (notice?.startInPast) setNotice(null);
              }}
              onSave={save}
              onCancel={closeDialog}
            />
          ) : (
            <>
              <p>Você poderá consultar este bloqueio no histórico.</p>
              {feedback}
              <ModalActions>
                <Button
                  variant="secondary"
                  disabled={submitting}
                  onClick={closeDialog}
                >
                  Cancelar
                </Button>
                <Button
                  disabled={!writable || interactionsBlocked}
                  onClick={confirmCancellation}
                >
                  {submitting ? "Cancelando…" : "Confirmar"}
                </Button>
              </ModalActions>
            </>
          )}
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
            list.status === "success" && list.page.offset > FIRST_PAGE_OFFSET
              ? "Nenhum bloqueio nesta página."
              : filter === "history"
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
                    <Button
                      variant="secondary"
                      aria-haspopup="dialog"
                      aria-label={`Cancelar bloqueio de ${interval}`}
                      disabled={interactionsBlocked}
                      onClick={(event) =>
                        openDialog(event.currentTarget, {
                          kind: "cancellation",
                          block,
                          interval,
                        })
                      }
                    >
                      Cancelar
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
  const visibleItems = items.slice(0, page.limit);
  const oldLast = page.items.at(-1);
  const last = visibleItems.at(-1);
  // If a local insert or reorder changes the boundary, wait for the API to
  // provide a cursor for the confirmed page before offering Next again.
  const cursorStale =
    page.next_cursor !== undefined &&
    (last?.id !== oldLast?.id || last?.starts_at !== oldLast?.starts_at);
  return {
    ...page,
    items: visibleItems,
    has_more: !cursorStale && (page.has_more || items.length > page.limit),
    next_cursor: cursorStale ? undefined : page.next_cursor,
  };
}
