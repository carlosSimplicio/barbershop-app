"use client";

import {
  useEffect,
  useRef,
  useState,
  type FormEvent,
  type RefObject,
} from "react";
import {
  Button,
  Feedback,
  Modal,
  ModalActions,
  SelectField,
  TextField,
} from "@/components/ui";
import { useMutationRequest } from "@/lib/api/use-mutation-request/use-mutation-request";
import {
  getDefaultCommission,
  setDefaultCommission,
  type DefaultCommission,
} from "@/lib/professionals/commission-api";
import {
  commissionFields,
  isDefaultCommission,
  parseCommissionDraft,
  toCommissionDraft,
  type CommissionDraft,
} from "@/lib/professionals/commission-form";
import formStyles from "../create-professional-form/create-professional-form.module.css";

type Props = {
  professionalId: string;
  title: string;
  canWrite: boolean;
  returnFocusRef: RefObject<HTMLElement | null>;
  onClose: () => void;
  onBusyChange: (busy: boolean) => void;
  onReadOnly: () => void;
  onUnauthorized: () => void;
};
type View =
  | { status: "loading" | "error" | "missing" | "unauthorized" }
  | { status: "ready"; configuration: DefaultCommission };
type Notice = "saved" | "read_only" | "save_failed";

export function CommissionPanel({
  professionalId,
  title,
  canWrite,
  returnFocusRef,
  onClose,
  onBusyChange,
  onReadOnly,
  onUnauthorized,
}: Props) {
  const [view, setView] = useState<View>({ status: "loading" });
  const [version, setVersion] = useState(0);
  const [draft, setDraft] = useState<CommissionDraft>({
    type: "percentage",
    value: "",
  });
  const [notice, setNotice] = useState<Notice>();
  const [fieldError, setFieldError] = useState<string>();
  const valueControl = useRef<HTMLInputElement>(null);
  const { submitting, begin, isPending } = useMutationRequest(onBusyChange);
  const writeAllowed =
    canWrite && view.status === "ready" && view.configuration.can_write;

  useEffect(() => {
    const controller = new AbortController();
    void getDefaultCommission(professionalId, controller.signal)
      .then((result) => {
        if (controller.signal.aborted) return;
        if (result.status === 401) {
          setView({ status: "unauthorized" });
          onUnauthorized();
        } else if (result.status === 404) {
          setView({ status: "missing" });
        } else if (
          result.state === "success" &&
          result.status === 200 &&
          isDefaultCommission(result.data)
        ) {
          setView({ status: "ready", configuration: result.data });
          setDraft(toCommissionDraft(result.data.commission));
        } else {
          setView({ status: "error" });
        }
      })
      .catch(() => {
        if (!controller.signal.aborted) setView({ status: "error" });
      });
    return () => controller.abort();
  }, [professionalId, version, onUnauthorized]);

  function close() {
    if (!isPending()) onClose();
  }

  function updateDraft(next: CommissionDraft) {
    setDraft(next);
    setFieldError(undefined);
    setNotice(undefined);
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!writeAllowed || isPending()) return;
    const rule = parseCommissionDraft(draft);
    if (!rule) {
      setFieldError(
        "Informe um número dentro do limite, com até duas casas decimais.",
      );
      valueControl.current?.focus();
      return;
    }
    const request = begin();
    if (!request) return;
    setNotice(undefined);
    setFieldError(undefined);
    try {
      const result = await setDefaultCommission(
        professionalId,
        { commission: rule },
        request.signal,
      );
      if (request.signal.aborted) return;
      if (result.status === 401) {
        setView({ status: "unauthorized" });
        onUnauthorized();
      } else if (result.status === 404) {
        setView({ status: "missing" });
      } else if (
        result.state === "error" &&
        result.status === 403 &&
        result.error.code === "read_only"
      ) {
        onReadOnly();
        setNotice("read_only");
      } else if (
        result.state === "success" &&
        result.status === 200 &&
        isDefaultCommission(result.data)
      ) {
        setView({ status: "ready", configuration: result.data });
        setDraft(toCommissionDraft(result.data.commission));
        setNotice("saved");
      } else {
        setNotice("save_failed");
      }
    } catch {
      if (!request.signal.aborted) setNotice("save_failed");
    } finally {
      request.finish();
    }
  }

  if (view.status === "unauthorized") return null;
  const disabled = !writeAllowed || submitting;
  return (
    <Modal
      open
      title={title}
      onClose={close}
      closeDisabled={submitting}
      returnFocusRef={returnFocusRef}
    >
      <form noValidate onSubmit={submit} className={formStyles.form}>
        {view.status === "loading" ? (
          <p role="status">Carregando comissão…</p>
        ) : null}
        {view.status === "error" ? (
          <Feedback
            variant="error"
            title="Não foi possível consultar a comissão"
            action={
              <ModalActions>
                <Button
                  onClick={() => {
                    setView({ status: "loading" });
                    setVersion((current) => current + 1);
                  }}
                >
                  Tentar novamente
                </Button>
              </ModalActions>
            }
          >
            Verifique sua conexão e tente novamente.
          </Feedback>
        ) : null}
        {view.status === "missing" ? (
          <Feedback variant="warning" title="Comissão indisponível">
            O cadastro selecionado está indisponível.
          </Feedback>
        ) : null}
        {notice === "saved" ? (
          <Feedback variant="success" title="Comissão salva">
            {null}
          </Feedback>
        ) : null}
        {notice === "save_failed" ? (
          <Feedback variant="error" title="Não foi possível salvar a comissão">
            Tente salvar novamente.
          </Feedback>
        ) : null}
        {view.status === "ready" && !writeAllowed ? (
          <Feedback
            variant="warning"
            title={
              notice === "read_only"
                ? "Edição indisponível"
                : "Modo somente leitura"
            }
          >
            O estabelecimento precisa de acesso ativo para editar a comissão.
          </Feedback>
        ) : null}
        {view.status === "ready" ? (
          <>
            <SelectField
              label="Tipo de comissão"
              value={draft.type}
              disabled={disabled}
              onChange={(event) =>
                updateDraft({
                  type: event.target.value === "fixed" ? "fixed" : "percentage",
                  value: "",
                })
              }
            >
              <option value="percentage">Percentual</option>
              <option value="fixed">Valor fixo</option>
            </SelectField>
            <TextField
              {...commissionFields[draft.type]}
              value={draft.value}
              inputMode="decimal"
              ref={valueControl}
              required
              error={fieldError}
              disabled={disabled}
              onChange={(event) =>
                updateDraft({ ...draft, value: event.target.value })
              }
            />
          </>
        ) : null}
        <ModalActions>
          <Button variant="secondary" onClick={close} disabled={submitting}>
            Cancelar
          </Button>
          <Button type="submit" disabled={disabled}>
            {submitting ? "Salvando…" : "Salvar"}
          </Button>
        </ModalActions>
      </form>
    </Modal>
  );
}
