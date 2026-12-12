"use client";

import { useRef, useState } from "react";

import { ScheduleBlockImpactDialog } from "@/components/professionals/schedule-blocks/schedule-block-impact-dialog";
import {
  ActionLink,
  AffixedInput,
  BrazilianPhoneField,
  Button,
  CheckboxField,
  DataTable,
  Field,
  FileField,
  Feedback,
  IconButton,
  LocalTimeField,
  MetricGroup,
  Modal,
  ModalActions,
  PasswordField,
  RecordList,
  RecordListPanel,
  RecordSummary,
  SegmentedControl,
  type RecordListView,
  SelectField,
  TextareaField,
  TextField,
} from "@/components/ui";

import { localTimeFormatter, resolveLocalTime } from "@/lib/time/local-time";

import styles from "./showcase.module.css";

const localTimeExampleFormatter = localTimeFormatter("America/New_York");

type Theme = "light" | "dark";
type ListExampleState = "success" | "loading" | "error" | "empty" | "long";

const sampleRecords = [
  { id: "ana-lima", name: "Ana Lima", detail: "ana@example.test" },
  { id: "bia-souza", name: "Beatriz Souza", detail: "bia@example.test" },
];

const longSampleRecords = Array.from({ length: 20 }, (_, index) => ({
  id: `record-${index + 1}`,
  name: `Registro de exemplo ${index + 1}`,
  detail: "Detalhes para conferir a rolagem interna da lista.",
}));

const swatches = [
  ["Azul principal", "--color-primary", "primary"],
  ["Azul suave", "--color-accent", "accent"],
  ["Texto", "--color-ink", "ink"],
  ["Superfície", "--color-surface", "surface"],
  ["Contorno", "--color-line", "line"],
  ["Erro", "--color-danger", "danger"],
] as const;

export function DesignSystemShowcase() {
  const [theme, setTheme] = useState<Theme>("light");
  const [actionMessage, setActionMessage] = useState(
    "Use os controles para validar as interações.",
  );
  const [iconPressed, setIconPressed] = useState(false);
  const [localTime, setLocalTime] = useState(() =>
    resolveLocalTime("2030-11-03T01:30", localTimeExampleFormatter),
  );
  const [phoneNumber, setPhoneNumber] = useState("(11) 99999-0000");
  const modalTrigger = useRef<HTMLButtonElement>(null);
  const confirmationTrigger = useRef<HTMLButtonElement>(null);
  const [modalOpen, setModalOpen] = useState(false);
  const [modalBusy, setModalBusy] = useState(false);
  const [confirmationOpen, setConfirmationOpen] = useState(false);

  return (
    <main className={styles.page} data-theme={theme}>
      <header className={styles.header}>
        <div>
          <span className={styles.eyebrow}>Identidade visual</span>
          <h1>Clareza para cuidar.</h1>
          <p>
            Componentes reais, configuráveis e compartilhados por todas as
            páginas do produto.
          </p>
        </div>

        <fieldset className={styles.themeSwitcher}>
          <legend>Tema da referência</legend>
          {(["light", "dark"] as const).map((option) => (
            <button
              aria-pressed={theme === option}
              key={option}
              onClick={() => setTheme(option)}
              type="button"
            >
              <span aria-hidden="true">{option === "light" ? "☀" : "◐"}</span>
              {option === "light" ? "Claro" : "Escuro"}
            </button>
          ))}
        </fieldset>
      </header>

      <nav aria-label="Seções da referência" className={styles.navigation}>
        <a href="#foundations">Fundamentos</a>
        <a href="#actions">Ações</a>
        <a href="#fields">Campos</a>
        <a href="#states">Estados</a>
        <a href="#tables">Tabelas</a>
        <a href="#modals">Modais</a>
        <a href="#accessibility">Acessibilidade</a>
      </nav>

      <section className={styles.section} id="foundations">
        <SectionHeading
          description="Tokens semânticos permitem evoluir a aparência sem alterar as páginas."
          number="01"
          title="Fundamentos"
        />
        <Showcase title="Paleta essencial">
          <div className={styles.swatchGrid}>
            {swatches.map(([label, token, color]) => (
              <div className={styles.swatch} key={token}>
                <span className={styles[color]} />
                <strong>{label}</strong>
                <code>{token}</code>
              </div>
            ))}
          </div>
        </Showcase>
        <div className={styles.foundationGrid}>
          <Showcase title="Tipografia">
            <p className={styles.displaySample}>Organize o seu tempo.</p>
            <p className={styles.bodySample}>
              Montserrat mantém a leitura simples em títulos, textos e rótulos.
            </p>
          </Showcase>
          <Showcase title="Raios e espaço">
            <div className={styles.radiusGrid}>
              <span data-radius="sm">12px</span>
              <span data-radius="md">16px</span>
              <span data-radius="lg">32px</span>
            </div>
          </Showcase>
        </div>
      </section>

      <section className={styles.section} id="actions">
        <SectionHeading
          description="Labels, ícones e callbacks pertencem à página consumidora."
          number="02"
          title="Controles de ação"
        />
        <Showcase title="Botões">
          <div className={styles.actionGrid}>
            <Button
              onClick={() => setActionMessage("Ação primária executada.")}
            >
              Criar meu espaço <ChevronIcon />
            </Button>
            <Button disabled>Indisponível</Button>
            <Button
              variant="secondary"
              onClick={() => setActionMessage("Ação cancelada.")}
            >
              Cancelar
            </Button>
            <Button variant="secondary" disabled>
              Cancelar
            </Button>
            <IconButton
              aria-label={
                iconPressed ? "Desmarcar favorito" : "Marcar favorito"
              }
              onClick={() => {
                const nextPressed = !iconPressed;
                setIconPressed(nextPressed);
                setActionMessage(
                  nextPressed ? "Ícone pressionado." : "Ícone desmarcado.",
                );
              }}
              pressed={iconPressed}
            >
              <StarIcon />
            </IconButton>
            <IconButton aria-label="Ação indisponível" disabled>
              <StarIcon />
            </IconButton>
          </div>
          <p aria-live="polite" className={styles.status} role="status">
            {actionMessage}
          </p>
          <p className={styles.instruction}>
            Use ponteiro e Tab para conferir hover, foco, clique e estado ativo.
            Button usa a variante primary por padrão. Ações de cancelamento usam
            a variante secondary, com fundo branco, texto escuro e borda,
            inclusive no tema escuro, sem a sombra da ação principal.
          </p>
        </Showcase>
        <Showcase title="Links de ação">
          <div className={styles.actionGrid}>
            <ActionLink href="/cadastro">Criar minha conta</ActionLink>
            <ActionLink href="/login" variant="secondary">
              Entrar
            </ActionLink>
          </div>
          <p className={styles.instruction}>
            Navegação usa links semânticos com foco visível; ações locais usam
            botões.
          </p>
        </Showcase>
      </section>

      <section className={styles.section} id="fields">
        <SectionHeading
          description="Primitivas flexíveis e wrappers prontos compartilham os mesmos estilos."
          number="03"
          title="Campos de formulário"
        />
        <Showcase title="Tipos utilizados">
          <div className={styles.fieldGrid}>
            <TextField
              hint="Para nomes e informações curtas."
              label="Texto"
              placeholder="Ex.: Estúdio Aurora"
            />
            <CheckboxField label="Opção que muda o formulário" />
            <CheckboxField label="Opção indisponível" disabled />
            <BrazilianPhoneField
              hint="DDD e número com máscara para telefone fixo ou celular."
              id="showcase-phone"
              label="Telefone brasileiro"
              onValueChange={setPhoneNumber}
              value={phoneNumber}
            />
            <TextField
              defaultValue="voce@exemplo.com"
              hint="Use teclado e autocomplete adequados."
              label="E-mail"
              type="email"
            />
            <TextareaField
              defaultValue="Cortes, barba e cuidado em um só lugar."
              hint="Até 500 caracteres, apresentados como texto simples."
              label="Descrição"
              maxLength={500}
            />
            <FileField
              hint="PNG, JPEG ou WebP. Até 2 MiB e 4.096 × 4.096 pixels. O backend confirma a validade do arquivo."
              label="Logo do estabelecimento"
            />
            <Field
              hint="O prefixo contextualiza sem fazer parte do valor."
              hintId="showcase-slug-hint"
              htmlFor="showcase-slug"
              label="Campo com prefixo"
            >
              <AffixedInput
                affix="https://"
                aria-describedby="showcase-slug-hint"
                defaultValue="estudio-aurora"
                id="showcase-slug"
              />
            </Field>
            <Field
              htmlFor="brl-price"
              hintId="brl-price-help"
              label="Preço em BRL"
              hint="Composição de Field e AffixedInput: teclado decimal, prefixo R$ e texto preservado para validação sem arredondamento."
            >
              <AffixedInput
                id="brl-price"
                aria-describedby="brl-price-help"
                affix="R$"
                inputMode="decimal"
                defaultValue="35,00"
              />
            </Field>
            <Field
              htmlFor="brl-price-error"
              label="Preço com erro"
              error="Informe até duas casas decimais."
              errorId="brl-price-error-message"
            >
              <AffixedInput
                id="brl-price-error"
                affix="R$"
                inputMode="decimal"
                defaultValue="35,001"
                aria-invalid="true"
                aria-describedby="brl-price-error-message"
              />
            </Field>
            <Field htmlFor="brl-price-disabled" label="Preço indisponível">
              <AffixedInput
                id="brl-price-disabled"
                affix="R$"
                inputMode="decimal"
                defaultValue="35,00"
                disabled
              />
            </Field>
            <SelectField
              defaultValue="America/Sao_Paulo"
              hint="Mantenha uma opção inicial válida."
              label="Seleção"
            >
              <option value="America/Sao_Paulo">São Paulo (GMT−3)</option>
              <option value="America/Manaus">Manaus (GMT−4)</option>
            </SelectField>
            <LocalTimeField
              disabled={false}
              draft={localTime}
              formatter={localTimeExampleFormatter}
              hint="Pede o deslocamento quando o relógio repete o horário."
              label="Horário local"
              onChange={setLocalTime}
            />
            <PasswordField
              defaultValue="senhasegura"
              hint="Use de 8 a 32 caracteres, sem espaços ou caracteres invisíveis."
              label="Senha"
            />
          </div>
        </Showcase>
      </section>

      <section className={styles.section} id="states">
        <SectionHeading
          description="O espaço de erro permanece reservado para evitar saltos no layout."
          number="04"
          title="Estados e validação"
        />
        <Showcase title="Estados observáveis">
          <div className={styles.fieldGrid}>
            <TextField hint="Ajuda opcional e objetiva." label="Padrão" />
            <TextField
              defaultValue="email-invalido"
              error="Digite um e-mail válido."
              hint="A instrução continua disponível."
              label="Erro"
              type="email"
            />
            <TextareaField
              defaultValue="Descrição muito longa"
              error="Use até 500 caracteres."
              hint="A ajuda permanece associada durante a correção."
              label="Descrição com erro"
              maxLength={500}
            />
            <FileField
              error="Escolha uma imagem dentro dos limites informados."
              hint="PNG, JPEG ou WebP. Até 2 MiB e 4.096 × 4.096 pixels."
              label="Logo com erro"
            />
            <TextField
              defaultValue="Não editável"
              disabled
              hint="Explique no contexto por que está indisponível."
              label="Desabilitado"
            />
            <SelectField disabled label="Seleção desabilitada">
              <option>Não editável</option>
            </SelectField>
            <TextareaField
              defaultValue="Não editável"
              disabled
              hint="Trial expirado: leitura disponível, edição bloqueada."
              label="Descrição desabilitada"
            />
            <FileField
              disabled
              hint="Envio indisponível no momento."
              label="Logo desabilitado"
            />
          </div>
        </Showcase>
        <Showcase title="Feedback assíncrono">
          <div className={styles.feedbackGrid}>
            <Feedback title="Cadastro recebido" variant="success">
              Enviamos as instruções de confirmação para o seu e-mail.
            </Feedback>
            <Feedback title="Atenção necessária" variant="warning">
              Sua sessão está perto de expirar.
            </Feedback>
            <Feedback
              action={<Button>Tentar novamente</Button>}
              title="Não foi possível concluir"
              variant="error"
            >
              Confira sua conexão e repita a solicitação.
            </Feedback>
          </div>
        </Showcase>
        <Showcase title="Lista de registros e estado vazio">
          <div className={styles.fieldGrid}>
            <RecordList
              emptyMessage="Nenhum profissional cadastrado."
              getKey={(record) => record.id}
              items={sampleRecords}
              label="Profissionais cadastrados"
              renderItem={(record) => (
                <>
                  <strong>{record.name}</strong>
                  <br />
                  {record.detail}
                </>
              )}
            />
            <RecordList
              emptyMessage="Nenhum profissional cadastrado."
              getKey={(record) => record.id}
              items={[] as typeof sampleRecords}
              label="Profissionais cadastrados"
              renderItem={(record) => record.name}
            />
          </div>
        </Showcase>
        <Showcase title="Painel de lista e itens compartilhados">
          <p>
            RecordListPanel reúne atualização, carregamento, erro, vazio e
            paginação. RecordSummary organiza nome, detalhes, situação textual e
            ações; cada fluxo define seus próprios campos, permissões e
            callbacks. Ambos acompanham o tema e empilham conteúdo e ações em
            telas estreitas.
          </p>
          <p>
            Os rótulos identificam região, lista e paginação. O carregamento é
            anunciado e bloqueia a atualização; operações pendentes bloqueiam os
            controles. A referência da região permite devolver o foco após
            fechar editores ou modais.
          </p>
          <RecordListPanelExample />
          <p>
            A situação tem os tons neutro, de sucesso e de alerta. O texto
            sempre a identifica; a cor apenas a reforça.
          </p>
          <RecordSummary
            title="Registro em atraso"
            status={{ label: "Atrasada", tone: "danger" }}
          >
            <span>Situação que pede atenção.</span>
          </RecordSummary>
          <p>
            A consulta pública compõe RecordList e RecordSummary com botões
            secundários para paginar por cursor. Páginas já carregadas são
            reapresentadas sem nova requisição. O carregamento e a página atual
            são anunciados. Uma consulta concluída pode levar o foco à região
            dos resultados para facilitar a navegação por teclado.
          </p>
          <p>
            A área de itens tem altura limitada e rolagem interna. Título,
            atualização e paginação ficam fora dela. Use Tab para focar a região
            da lista e as teclas de navegação para rolar; o foco das ações deve
            continuar visível. Selecione “Lista longa” para conferir o
            comportamento.
          </p>
        </Showcase>
        <Showcase title="Alternância de visão">
          <p>
            SegmentedControl alterna entre poucas visões do mesmo conteúdo. O
            grupo tem rótulo acessível, e a opção atual é informada como
            pressionada. Em telas estreitas, as opções quebram de linha.
          </p>
          <SegmentedControlExample />
        </Showcase>
        <Showcase title="Indicadores somente leitura">
          <p>
            MetricGroup apresenta indicadores de um contexto em cartões com
            rótulo visível e valor já formatado, em uma lista de definições
            identificada. Os cartões se reorganizam em uma coluna em telas
            estreitas. Durante uma nova consulta, o grupo é marcado como ocupado
            e mantém os valores anteriores até a resposta.
          </p>
          <MetricGroup
            label="Indicadores de exemplo"
            metrics={[
              { key: "count", label: "Atendimentos", value: "12" },
              { key: "revenue", label: "Faturamento", value: "R$\u00a0540,00" },
              { key: "commission", label: "Comissões", value: "R$\u00a054,00" },
              { key: "ticket", label: "Ticket médio", value: "R$\u00a045,00" },
            ]}
          />
          <MetricGroup
            busy
            label="Indicadores em atualização"
            metrics={[
              { key: "count", label: "Atendimentos", value: "12" },
              { key: "revenue", label: "Faturamento", value: "R$\u00a0540,00" },
            ]}
          />
        </Showcase>
      </section>

      <section
        aria-labelledby="tables-heading"
        className={styles.section}
        id="tables"
      >
        <header className={styles.sectionHeading}>
          <h2 id="tables-heading">Tabelas</h2>
        </header>
        <Showcase title="Leitura de lançamentos">
          <DataTable
            caption="Despesas pagas"
            columns={[
              { title: "Descrição", render: (item) => item.description },
              { title: "Categoria", render: (item) => item.category },
              { title: "Pagamento", render: (item) => item.date },
              { title: "Valor", numeric: true, render: (item) => item.amount },
            ]}
            rows={[
              {
                id: "rent",
                description: "Aluguel de janeiro",
                category: "Aluguel",
                date: "04/01/2027",
                amount: "R$ 1.500,00",
              },
              {
                id: "electricity",
                description: "Conta de energia",
                category: "Energia",
                date: "02/01/2027",
                amount: "R$ 215,30",
              },
            ]}
          />
        </Showcase>
      </section>

      <section className={styles.section} id="modals">
        <SectionHeading
          description="Modal controlada e reutilizável para cadastro e edição, com título obrigatório, descrição opcional e conteúdo livre."
          number="05"
          title="Modais"
        />
        <Showcase title="Cadastro em modal">
          <div className={styles.actionGrid}>
            <strong>Exemplo de seção</strong>
            <IconButton
              ref={modalTrigger}
              aria-label="Adicionar registro"
              aria-haspopup="dialog"
              onClick={() => setModalOpen(true)}
            >
              <svg aria-hidden="true" viewBox="0 0 24 24">
                <path d="M12 5v14M5 12h14" />
              </svg>
            </IconButton>
          </div>
          <p>
            Use o botão + à direita do título da seção para abrir um cadastro. A
            modal acompanha o tema claro ou escuro e permite rolagem em telas
            estreitas.
          </p>
          <p>
            O foco começa no título, Tab permanece na modal e o fundo fica
            indisponível. Feche pelo × ou Escape; o foco volta ao acionador. Use
            returnFocusRef para indicar o acionador quando ele fica desabilitado
            durante a confirmação; fallbackFocusRef recebe o foco se o acionador
            estiver indisponível. A restauração acontece após atualizar os
            controles. Cliques no fundo não fecham a modal. Durante um envio,
            bloqueie o fechamento com closeDisabled. O conteúdo permanece
            montado ao fechar; o fluxo consumidor controla o descarte de
            rascunhos. Na edição, a ação de estado abre uma segunda modal de
            confirmação, preservando o editor abaixo. Escape e Tab atuam somente
            na confirmação; ao fechar, o foco retorna à ação de estado. Use
            rótulos curtos: “Confirmar”, “Cancelar” e “Fechar” após a conclusão.
            O estado e a ação correspondente ficam alinhados no topo, antes dos
            campos; use “Salvar” e “Cancelar” lado a lado, alinhados à direita
            na mesma linha do rodapé, para a edição. Envios pendentes bloqueiam
            o fechamento. Após erro, os controles ficam disponíveis novamente.
          </p>
          <p>
            Todas as modais usam ModalActions para agrupar suas ações em uma
            única linha à direita, com botões compactos de largura natural e
            textos curtos. O tamanho preserva a área mínima de toque de 44
            pixels. Use compactOnNarrowScreens quando três rótulos curtos
            precisarem caber em telas de até 380 pixels. A variação reduz o
            espaçamento interno lateral e preserva a área de toque. Mantenha os
            botões de envio dentro do formulário. No exemplo, Enviar simula uma
            operação pendente e Concluir a encerra.
          </p>
          <Modal
            returnFocusRef={modalTrigger}
            open={modalOpen}
            title="Novo registro"
            description="Exemplo com formulário e bloqueio durante envio."
            closeDisabled={modalBusy}
            onClose={() => setModalOpen(false)}
          >
            <TextField label="Nome do registro" />

            {confirmationOpen ? (
              <Modal
                open
                returnFocusRef={confirmationTrigger}
                title="Confirmar alteração"
                description="O rascunho da edição permanece na modal abaixo."
                onClose={() => setConfirmationOpen(false)}
              >
                <ModalActions>
                  <Button onClick={() => setConfirmationOpen(false)}>
                    Confirmar
                  </Button>
                  <Button
                    variant="secondary"
                    onClick={() => setConfirmationOpen(false)}
                  >
                    Cancelar
                  </Button>
                </ModalActions>
              </Modal>
            ) : null}
            <ModalActions compactOnNarrowScreens>
              <Button
                ref={confirmationTrigger}
                disabled={modalBusy || confirmationOpen}
                onClick={() => setConfirmationOpen(true)}
              >
                Confirmar
              </Button>
              <Button onClick={() => setModalBusy(!modalBusy)}>
                {modalBusy ? "Concluir" : "Enviar"}
              </Button>
            </ModalActions>
          </Modal>
        </Showcase>
        <Showcase title="Impacto de um bloqueio">
          <p>
            A confirmação mostra a quantidade de reservas afetadas. Voltar
            preserva o editor e devolve o foco à ação que abriu a confirmação.
          </p>
          <ScheduleBlockImpactExample />
        </Showcase>
      </section>

      <section className={styles.section} id="accessibility">
        <SectionHeading
          description="Regras mínimas incorporadas aos componentes compartilhados."
          number="06"
          title="Acessibilidade"
        />
        <div className={styles.ruleGrid}>
          <Rule title="Rótulo persistente">
            Placeholder não substitui label.
          </Rule>
          <Rule title="Foco evidente">Todo controle responde ao teclado.</Rule>
          <Rule title="Erro associado">
            Mensagem, ajuda e campo compartilham IDs.
          </Rule>
          <Rule title="Alvo confortável">
            Ações possuem pelo menos 44 × 44 px.
          </Rule>
        </div>
      </section>

      <footer className={styles.footer}>
        Barbershop Design System <span aria-hidden="true">•</span> referência
        React disponível somente em desenvolvimento
      </footer>
    </main>
  );
}

function ScheduleBlockImpactExample() {
  const trigger = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const [collectingReason, setCollectingReason] = useState(false);
  const [justification, setJustification] = useState("");
  const close = () => setOpen(false);
  return (
    <>
      <Button
        ref={trigger}
        aria-haspopup="dialog"
        onClick={() => {
          setCollectingReason(false);
          setJustification("");
          setOpen(true);
        }}
      >
        Conferir impacto
      </Button>
      {open ? (
        <ScheduleBlockImpactDialog
          impact={{ count: 2, reference: "exemplo" }}
          collectingReason={collectingReason}
          justification={justification}
          disabled={false}
          submitting={false}
          notice={null}
          returnFocusRef={trigger}
          onClose={close}
          onRequestReason={() => setCollectingReason(true)}
          onJustificationChange={setJustification}
          onConfirm={close}
        />
      ) : null}
    </>
  );
}

function SegmentedControlExample() {
  const [value, setValue] = useState<"planned" | "paid">("planned");
  return (
    <SegmentedControl
      label="Visão de exemplo"
      options={[
        { value: "planned", label: "Previstas" },
        { value: "paid", label: "Pagas" },
      ]}
      value={value}
      onChange={setValue}
    />
  );
}

function RecordListPanelExample() {
  const [mode, setMode] = useState<ListExampleState>("success");
  const [offset, setOffset] = useState(0);
  const [busy, setBusy] = useState(false);
  const records = mode === "long" ? longSampleRecords : sampleRecords;
  const limit = mode === "long" ? longSampleRecords.length : 1;
  const view: RecordListView<(typeof sampleRecords)[number]> =
    mode === "success" || mode === "empty" || mode === "long"
      ? {
          status: "success",
          page: {
            items:
              mode === "empty" ? [] : records.slice(offset, offset + limit),
            offset: mode === "empty" ? 0 : offset,
            limit,
            has_more: mode !== "empty" && offset + limit < records.length,
          },
        }
      : { status: mode };
  return (
    <>
      <div className={styles.actionGrid}>
        <SelectField
          label="Estado da lista"
          value={mode}
          onChange={(event) => {
            setMode(event.target.value as ListExampleState);
            setOffset(0);
          }}
        >
          <option value="success">Com registros</option>
          <option value="loading">Carregando</option>
          <option value="error">Erro</option>
          <option value="empty">Vazio</option>
          <option value="long">Lista longa (20 itens)</option>
        </SelectField>
        <Button aria-pressed={busy} onClick={() => setBusy(!busy)}>
          {busy ? "Liberar controles da lista" : "Simular operação pendente"}
        </Button>
      </div>
      <RecordListPanel
        title="Registros de exemplo"
        label="Lista de exemplo"
        paginationLabel="Paginação de exemplo"
        view={view}
        busy={busy}
        messages={{
          loading: "Carregando registros…",
          empty: "Nenhum registro cadastrado.",
          errorTitle: "Não foi possível consultar os registros",
          errorDescription: "Tente atualizar a lista novamente.",
        }}
        getKey={(record) => record.id}
        onRefresh={() => setMode("success")}
        onPageChange={setOffset}
        renderItem={(record) => (
          <RecordSummary
            title={record.name}
            status={{
              label: record.id === "ana-lima" ? "Ativo" : "Inativo",
              tone: record.id === "ana-lima" ? "success" : "neutral",
            }}
            actions={
              <IconButton
                aria-label="Editar registro"
                title="Editar registro"
                disabled={busy}
              >
                <svg aria-hidden="true" viewBox="0 0 24 24">
                  <path d="m16 3 5 5-13 13-5 1 1-5L16 3ZM14 5l5 5" />
                </svg>
              </IconButton>
            }
          >
            <span>{record.detail}</span>
          </RecordSummary>
        )}
      />
    </>
  );
}

function SectionHeading({
  description,
  number,
  title,
}: {
  description: string;
  number: string;
  title: string;
}) {
  return (
    <div className={styles.sectionHeading}>
      <div>
        <span>{number}</span>
        <h2>{title}</h2>
      </div>
      <p>{description}</p>
    </div>
  );
}

function Showcase({
  children,
  title,
}: {
  children: React.ReactNode;
  title: string;
}) {
  return (
    <article className={styles.showcase}>
      <h3>{title}</h3>
      {children}
    </article>
  );
}

function Rule({
  children,
  title,
}: {
  children: React.ReactNode;
  title: string;
}) {
  return (
    <article>
      <h3>{title}</h3>
      <p>{children}</p>
    </article>
  );
}

function ChevronIcon() {
  return (
    <svg aria-hidden="true" className={styles.inlineIcon} viewBox="0 0 24 24">
      <path d="m9 5 7 7-7 7" />
    </svg>
  );
}

function StarIcon() {
  return (
    <svg aria-hidden="true" viewBox="0 0 24 24">
      <path d="m12 3 2.7 5.5 6.1.9-4.4 4.3 1 6.1-5.4-2.9-5.4 2.9 1-6.1-4.4-4.3 6.1-.9L12 3Z" />
    </svg>
  );
}
