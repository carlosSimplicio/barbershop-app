"use client";

import { useRef, useState, type ReactNode } from "react";
import {
  Button,
  Feedback,
  Modal,
  ModalActions,
  RecordListPanel,
  RecordSummary,
  SelectField,
} from "@/components/ui";
import { FIRST_PAGE_OFFSET } from "@/lib/api/pagination";
import type { ApiResult } from "@/lib/api/client";
import { useMutationRequest } from "@/lib/api/use-mutation-request/use-mutation-request";
import {
  cancelScheduleBlock,
  createScheduleBlock,
  editScheduleBlock,
  readScheduleBlockImpact,
  type ScheduleBlock,
  type ScheduleBlockImpact,
  type ScheduleBlockImpactConfirmation,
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
  type ScheduleBlockValues,
} from "@/lib/professionals/schedule-blocks";
import {
  ScheduleBlockForm,
  type ScheduleBlockSubmission,
} from "./schedule-block-form";
import { ScheduleBlockImpactDialog } from "./schedule-block-impact-dialog";
import { useScheduleBlocksList } from "./use-schedule-blocks-list";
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
type Notice = {
  title: string;
  variant: "error" | "success";
  detail?: ReactNode;
  startInPast?: true;
  blockReadOnly?: true;
};
type BlockDialog =
  | { kind: "form"; timeZone: string; original?: ScheduleBlock }
  | { kind: "cancellation"; block: ScheduleBlock; interval: string };
type Mutation<TBlock extends ScheduleBlock> = {
  blockId?: string;
  send: (signal: AbortSignal) => Promise<ApiResult<TBlock>>;
  status: 200 | 201;
  accepts: (block: TBlock) => boolean;
  needsRefresh: (block: ScheduleBlock, page: ScheduleBlocksPage) => boolean;
  success: string;
  failure: string;
  submission?: ScheduleBlockSubmission;
};
type ImpactPrompt = {
  impact: ScheduleBlockImpact;
  submission: ScheduleBlockSubmission;
  collectingReason: boolean;
  justification: string;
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
  const [writeRefused, setWriteRefused] = useState(false);
  const [dialog, setDialog] = useState<BlockDialog | null>(null);
  const [notice, setNotice] = useState<Notice | null>(null);
  const [impactPrompt, setImpactPrompt] = useState<ImpactPrompt | null>(null);
  const listPanel = useRef<HTMLElement>(null);
  const dialogAction = useRef<HTMLButtonElement | null>(null);
  const formSave = useRef<HTMLButtonElement>(null);
  const formRoot = useRef<HTMLFormElement>(null);
  const lastAttempt = useRef<{ signature: string; key: string } | null>(null);
  const { begin, isPending, submitting } = useMutationRequest(onBusyChange);

  const {
    list,
    filter,
    offset,
    loadPage: requestPage,
    reconcile,
    removeUnavailable,
    invalidate,
    isUnauthorized,
  } = useScheduleBlocksList(professionalId, () => {
    lastAttempt.current = null;
    setDialog(null);
    setImpactPrompt(null);
    setNotice(null);
    onUnauthorized?.();
  });

  function loadPage(
    nextOffset: number,
    nextFilter?: ScheduleBlocksQuery["view"],
  ) {
    if (dialog || busy || isPending()) return;
    setNotice(null);
    requestPage(nextOffset, nextFilter);
  }

  const readOnly =
    writeRefused ||
    !canWrite ||
    (list.status === "success" && !list.page.can_write);
  const writable = list.status === "success" && !readOnly;
  const dialogReadOnly = notice?.blockReadOnly === true;

  function closeDialog() {
    if (isPending() || impactPrompt) return;
    setDialog(null);
    setImpactPrompt(null);
    setNotice(null);
    lastAttempt.current = null;
  }

  function closeImpact() {
    if (isPending()) return;
    setImpactPrompt(null);
    setNotice((current) => (current?.blockReadOnly ? current : null));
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

  function save(
    submission: ScheduleBlockSubmission,
    confirmation?: ScheduleBlockImpactConfirmation,
  ) {
    if (dialog?.kind !== "form" || (impactPrompt && !confirmation)) return;
    const { original, timeZone } = dialog;
    if (submission.kind === "create") {
      const { values } = submission;
      void mutate({
        submission,
        send: (signal) =>
          createScheduleBlock(
            professionalId,
            {
              ...values,
              time_zone: timeZone,
              operation_key: operationKey(timeZone, values),
              impact_confirmation: confirmation,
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
      submission,
      blockId: original.id,
      send: (signal) =>
        editScheduleBlock(
          professionalId,
          original.id,
          { ...changes, impact_confirmation: confirmation },
          signal,
        ),
      status: 200,
      accepts: (block) =>
        block.id === original.id &&
        // A confirmed replay returns the current block, including subsequent edits.
        (confirmation !== undefined ||
          ((changes.starts_at === undefined ||
            Date.parse(block.starts_at) === Date.parse(changes.starts_at)) &&
            (changes.ends_at === undefined ||
              Date.parse(block.ends_at) === Date.parse(changes.ends_at)) &&
            (changes.reason === undefined ||
              (block.reason ?? null) === changes.reason))),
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
      blockId,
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
    if (!writable || busy || dialogReadOnly || isUnauthorized()) return;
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
      if (request.signal.aborted || isUnauthorized()) return;
      if (result.status === 401) {
        invalidate();
        return;
      }
      if (
        mutation.submission &&
        result.state === "error" &&
        result.status === 409
      ) {
        const impact = readScheduleBlockImpact(result.error);
        if (impact) {
          const submission = mutation.submission;
          setImpactPrompt((previous) => ({
            impact,
            submission,
            collectingReason: false,
            justification: previous?.justification ?? "",
          }));
          return;
        }
        if (result.error.code === "block_changed") {
          setImpactPrompt(null);
          const current =
            "current_block" in result.error ? result.error.current_block : null;
          if (
            dialog?.kind !== "form" ||
            !isScheduleBlock(current) ||
            current.id !== dialog.original?.id
          ) {
            setNotice({
              title: mutation.failure,
              detail:
                "Feche o formulário e atualize a lista antes de editar novamente.",
              variant: "error",
              blockReadOnly: true,
            });
            return;
          }
          setDialog({ ...dialog, original: current });
          reconcile(current, mutation.needsRefresh);
          const readOnly = isHistoryBlock(current);
          setNotice({
            title: "O bloqueio mudou",
            detail: (
              <>
                <p>
                  {readOnly
                    ? "Este bloqueio está disponível somente para consulta."
                    : "Confira os dados atuais antes de salvar seu rascunho."}
                </p>
                <p>
                  {formatBlockInterval(
                    current,
                    blockFormatter(dialog.timeZone),
                  )}
                </p>
                <p>
                  <strong>Motivo atual</strong>{" "}
                  {current.reason ?? "Sem motivo informado"}
                </p>
              </>
            ),
            variant: "error",
            blockReadOnly: readOnly ? true : undefined,
          });
          return;
        }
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
        setImpactPrompt(null);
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
        setImpactPrompt(null);
        failure(
          "O bloqueio começou e o início foi preservado. Confira o fim e o motivo antes de salvar.",
        );
        return;
      }
      if (
        mutation.blockId &&
        result.state === "error" &&
        result.status === 409 &&
        result.error.code === "block_read_only"
      ) {
        setNotice({
          title: mutation.failure,
          detail: "Este bloqueio está disponível somente para consulta.",
          variant: "error",
          blockReadOnly: true,
        });
        removeUnavailable(mutation.blockId);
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
      setImpactPrompt(null);
      setDialog(null);
      setNotice({
        variant: "success",
        title: mutation.success,
      });
      reconcile(block, mutation.needsRefresh);
    } catch {
      if (!request.signal.aborted && !isUnauthorized()) failure();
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
          closeDisabled={submitting || Boolean(impactPrompt)}
          returnFocusRef={dialogAction}
          fallbackFocusRef={listPanel}
        >
          {dialog.kind === "form" ? (
            <>
              <ScheduleBlockForm
                timeZone={dialog.timeZone}
                initial={dialog.original}
                disabled={
                  !writable || busy || dialogReadOnly || Boolean(impactPrompt)
                }
                submitting={submitting}
                notice={impactPrompt ? undefined : feedback}
                startInPast={notice?.startInPast}
                onStartChange={() => {
                  if (notice?.startInPast) setNotice(null);
                }}
                onSave={save}
                onCancel={closeDialog}
                saveRef={formSave}
                formRef={formRoot}
              />
              {impactPrompt ? (
                <ScheduleBlockImpactDialog
                  impact={impactPrompt.impact}
                  collectingReason={impactPrompt.collectingReason}
                  justification={impactPrompt.justification}
                  disabled={!writable || busy || dialogReadOnly}
                  submitting={submitting}
                  notice={feedback}
                  returnFocusRef={formSave}
                  fallbackFocusRef={formRoot}
                  onClose={closeImpact}
                  onRequestReason={() =>
                    setImpactPrompt({ ...impactPrompt, collectingReason: true })
                  }
                  onJustificationChange={(justification) =>
                    setImpactPrompt({ ...impactPrompt, justification })
                  }
                  onConfirm={(confirmation) =>
                    save(impactPrompt.submission, confirmation)
                  }
                />
              ) : null}
            </>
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
                  disabled={!writable || interactionsBlocked || dialogReadOnly}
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
