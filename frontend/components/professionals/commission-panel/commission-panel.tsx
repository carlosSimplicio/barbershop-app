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
  getServiceCommission,
  setDefaultCommission,
  setServiceCommission,
  type DefaultCommission,
  type ServiceCommission,
  type CommissionRule,
} from "@/lib/professionals/commission-api";
import {
  commissionFields,
  formatCommissionRule,
  isDefaultCommission,
  isServiceCommission,
  parseCommissionDraft,
  toCommissionDraft,
  type CommissionDraft,
} from "@/lib/professionals/commission-form";
import formStyles from "../create-professional-form/create-professional-form.module.css";

type Props = {
  professionalId: string;
  serviceId?: string;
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
  | { status: "ready"; configuration: DefaultCommission | ServiceCommission };
type Draft = CommissionDraft | { type: "inherit" };
type Notice = "saved" | "read_only" | "save_failed";

export function CommissionPanel({
  professionalId,
  serviceId,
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
  const [draft, setDraft] = useState<Draft>({
    type: "percentage",
    value: "",
  });
  const [notice, setNotice] = useState<Notice>();
  const [fieldError, setFieldError] = useState<string>();
  const valueControl = useRef<HTMLInputElement>(null);
  const { submitting, begin, isPending } = useMutationRequest(onBusyChange);
  const writeAllowed =
    canWrite && view.status === "ready" && view.configuration.can_write;

  const isService = serviceId !== undefined;
  const isConfiguration = isService ? isServiceCommission : isDefaultCommission;

  function applyConfiguration(
    configuration: DefaultCommission | ServiceCommission,
  ) {
    setView({ status: "ready", configuration });
    setDraft(
      configuration.commission
        ? toCommissionDraft(configuration.commission)
        : { type: "inherit" },
    );
  }

  useEffect(() => {
    const controller = new AbortController();
    const reading =
      serviceId === undefined
        ? getDefaultCommission(professionalId, controller.signal)
        : getServiceCommission(professionalId, serviceId, controller.signal);
    void reading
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
          isConfiguration(result.data)
        ) {
          applyConfiguration(result.data);
        } else {
          setView({ status: "error" });
        }
      })
      .catch(() => {
        if (!controller.signal.aborted) setView({ status: "error" });
      });
    return () => controller.abort();
  }, [professionalId, serviceId, version, onUnauthorized, isConfiguration]);

  function close() {
    if (!isPending()) onClose();
  }

  function updateDraft(next: Draft) {
    setDraft(next);
    setFieldError(undefined);
    setNotice(undefined);
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!writeAllowed || isPending()) return;
    let rule: CommissionRule | null = null;
    if (draft.type !== "inherit") {
      rule = parseCommissionDraft(draft);
      if (!rule) {
        setFieldError(
          "Informe um número dentro do limite, com até duas casas decimais.",
        );
        valueControl.current?.focus();
        return;
      }
    }
    const request = begin();
    if (!request) return;
    setNotice(undefined);
    setFieldError(undefined);
    try {
      const result =
        serviceId !== undefined
          ? await setServiceCommission(
              professionalId,
              serviceId,
              { commission: rule },
              request.signal,
            )
          : rule &&
            (await setDefaultCommission(
              professionalId,
              { commission: rule },
              request.signal,
            ));
      if (!result || request.signal.aborted) return;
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
        applyConfiguration({ ...view.configuration, can_write: false });
        onReadOnly();
        setNotice("read_only");
      } else if (
        result.state === "success" &&
        result.status === 200 &&
        isConfiguration(result.data)
      ) {
        applyConfiguration(result.data);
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
            {isService
              ? "O vínculo com este serviço está indisponível."
              : "O cadastro selecionado está indisponível."}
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
            {isService && "default_commission" in view.configuration ? (
              <p>
                Comissão padrão de{" "}
                {formatCommissionRule(view.configuration.default_commission)}
              </p>
            ) : null}
            <SelectField
              label="Tipo de comissão"
              value={draft.type}
              disabled={disabled}
              onChange={(event) => {
                const type = event.target.value;
                if (type === "inherit") updateDraft({ type });
                else
                  updateDraft({
                    type: type === "fixed" ? "fixed" : "percentage",
                    value: "",
                  });
              }}
            >
              {isService ? (
                <option value="inherit">Usar comissão padrão</option>
              ) : null}
              <option value="percentage">Percentual</option>
              <option value="fixed">Valor fixo</option>
            </SelectField>
            {draft.type !== "inherit" ? (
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
            ) : null}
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
