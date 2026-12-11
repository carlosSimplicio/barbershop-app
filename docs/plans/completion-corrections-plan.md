# Correções e anulação de atendimentos concluídos

O proprietário ajusta o valor ao concluir, corrige valor ou forma de pagamento depois da conclusão, anula lançamentos feitos por engano e corrige estados que envolvam `completed`, sempre com histórico auditável.

Esta entrega continua a fase 7. Ficam para as próximas entregas: atendimento sem agendamento, visão financeira do profissional e indicadores.

**Decisões confirmadas pelo usuário, a registrar em `docs/product.md` nesta entrega:**

- **D1:** o ajuste “antes da conclusão” acontece na própria modal “Concluir”, somente para o proprietário. O preço registrado na reserva não muda. O valor cobrado fica no registro financeiro.
- **D2:** anular e corrigir estado são ações separadas. “Anular” mantém a reserva `completed` com o registro financeiro anulado. Retirar a reserva de `completed` anula o registro válido na mesma transação.
- **D3:** quando uma reserva `canceled` ou `no_show` é corrigida para `completed`, a receita é reconhecida no instante da correção, não na data do atendimento.

**Premissas confirmadas pelo usuário, também a registrar em `docs/product.md` nesta entrega:**

- **P1:** o ajuste de valor feito ao concluir não exige justificativa. O preço da reserva, o valor cobrado e o autor da conclusão ficam registrados. Toda alteração posterior exige justificativa.
- **P2:** corrigir valor ou forma de pagamento preserva o instante da conclusão. A receita continua no período original, com o valor corrigido.
- **P3:** a anulação de um registro é definitiva. Para desfazer uma anulação indevida, o proprietário corrige a reserva para `canceled` ou `no_show` e depois para `completed`, o que gera um novo registro. O anulado permanece no histórico.
- **P4:** o profissional vê nas próprias reservas o valor atual, a indicação de anulado e o histórico com justificativas, como já ocorre nas correções de estado. Ele não corrige nem anula.
- **P5:** corrigir para `completed` usa a regra de comissão vigente no instante da correção. Corrigir um registro existente usa a regra gravada nele.

### 1. Persistir correções e anulações

- **O que:** criar em nova migration Goose o histórico de correções financeiras, os metadados de anulação em `service_records` e as transições de correção que envolvem `completed`.
- **Motivação:** corrigir sem sobrescrever silenciosamente e permitir um novo registro depois de uma anulação.
- **Onde:** nova migration em `backend/db/migrations/`; `backend/db/query/service_records.sql`; artefatos `sqlc`; novo teste de migration em `backend/integration/`; `docs/architecture.md`, “Banco de dados”; `docs/operations.md`, seção das migrations.
- **Base documental:** `docs/product.md`, “Estado e alteração de agendamentos” e “Financeiro”; `docs/implementation-scope.md`, seções 3, 15 e 16.
- **Requisitos de entrega:**
  - `service_records` guarda instante, autor e justificativa da anulação, preenchidos juntos ou todos nulos.
  - A unicidade por agendamento passa a valer somente para registros não anulados.
  - Uma nova tabela de correções guarda registro, autor, instante, justificativa, versões anterior e nova da reserva, e valor, forma de pagamento e comissão anteriores e novos. FKs compostas com `ON DELETE RESTRICT` mantêm tudo no mesmo estabelecimento.
  - Cada versão anterior de uma reserva origina no máximo uma correção financeira.
  - `appointment_state_changes_actor` aceita `canceled` ou `no_show` → `completed` e `completed` → `canceled` ou `no_show`, com autor interno, versões e justificativa. As combinações atuais continuam válidas.
  - A migration preserva os registros existentes como válidos. O `Down` é recusado enquanto houver correções, anulações ou as novas transições.
- **Verificação:** integração com PostgreSQL para cada recusa, referência cruzada entre estabelecimentos, novo registro depois de anulação, dois registros válidos recusados, migration sobre dados existentes e `Down` com e sem dados.

### 2. Concluir com valor ajustado pelo proprietário

- **O que:** aceitar `charged_amount_cents` opcional em `POST /appointments/{appointment_id}/completion`.
- **Motivação:** registrar desconto ou acréscimo combinado no atendimento sem exigir uma correção em seguida.
- **Onde:** `backend/openapi/openapi.yaml`; `operational_completion.go`, `operational_state.go` e `operational_state_handler.go` em `backend/internal/appointments/`; `InsertAppointmentServiceRecord` e `GetServiceRecordPaymentMethod` em `backend/db/query/service_records.sql`; artefatos gerados; `docs/product.md`; `docs/architecture.md`, “Agenda Operacional”.
- **Base documental:** D1 e P1; `docs/product.md`, “Financeiro”.
- **Requisitos de entrega:**
  - A ausência do campo mantém o comportamento atual, com o preço da reserva.
  - O valor vai de zero a R$ 99.999,99, em constante própria do domínio de atendimentos, distinta do limite de preço do catálogo. Fora da faixa, `null` ou não inteiro recebe `400`.
  - O profissional que enviar o campo recebe `403`, mesmo com valor igual ao da reserva.
  - A exigência de forma de pagamento e o cálculo da comissão usam o valor cobrado final, inclusive ao levar um preço positivo a zero e o inverso.
  - O preço registrado na reserva não muda.
  - Repetir a solicitação só recupera a conclusão quando autor, versão, forma de pagamento e valor final coincidem com o registro válido.
- **Verificação:** testes unitários da validação de valor e pagamento. Integração para os dois papéis, limites, comissão fixa limitada ao novo valor, transições entre gratuito e pago e repetição com valor diferente.
- **Dependências:** 1.

### 3. Corrigir valor e forma de pagamento

- **O que:** entregar `POST /appointments/{appointment_id}/completion-correction` com `version`, `charged_amount_cents`, `payment_method` e `reason`.
- **Motivação:** resolver erros de lançamento sem desfazer o atendimento.
- **Onde:** OpenAPI; novo arquivo em `backend/internal/appointments/`; queries de `service_records`; `backend/internal/httpapi/handler.go`; rotas com CSRF em `backend/internal/auth/middleware.go`; `docs/product.md`; `docs/architecture.md`, “Agenda Operacional”.
- **Base documental:** P2 e P5; `docs/product.md`, “Estado e alteração de agendamentos”.
- **Requisitos de entrega:**
  - Exclusivo do proprietário, com os controles de sessão, origem, CSRF, escrita, versão e bloqueio da correção de estado. Reserva de outro estabelecimento recebe `404`.
  - Aceita somente reserva `completed` com registro válido. Nos demais casos, retorna `409 appointment_changed`.
  - O corpo informa o resultado completo: valor obrigatório e forma de pagamento conforme as regras da conclusão.
  - A comissão é recalculada com a regra gravada no registro, mesmo que a configuração tenha mudado.
  - Na mesma transação, o registro recebe os novos valores, a correção grava os anteriores e os novos, e a versão da reserva avança.
  - Valor e forma de pagamento iguais aos vigentes devolvem a reserva sem nova versão nem histórico.
  - Repetir a mesma solicitação recupera a correção enquanto ela for a versão vigente.
  - A justificativa usa a normalização existente. Valores e justificativas não aparecem em logs ou mensagens de erro.
- **Verificação:** integração para recálculo percentual e fixo depois de mudar a configuração, pago para gratuito e o inverso, recusa ao profissional, outro estabelecimento, acesso expirado, versão obsoleta, repetição, reversão em caso de falha e concorrência com anulação e correção de estado.
- **Dependências:** 1 e 2.

### 4. Anular o registro financeiro

- **O que:** entregar `POST /appointments/{appointment_id}/completion-void` com `version` e `reason` e expor a anulação na Agenda.
- **Motivação:** retirar receita e comissão indevidas sem apagar dados nem criar outro estado.
- **Onde:** OpenAPI, com a indicação de anulação em `OperationalAgendaCompletion`; os mesmos arquivos da subtarefa 3; `ListOperationalAgenda` e `GetAgendaBooking` em `backend/db/query/appointments.sql`; `operational_agenda.go` e `operational_agenda_store.go`.
- **Base documental:** D2 e P3; `docs/product.md`, “Financeiro”.
- **Requisitos de entrega:**
  - Mesmos controles e recusas da subtarefa 3. A reserva continua `completed` e sua versão avança.
  - O registro preserva valor, forma de pagamento, regra e comissão e recebe os metadados da anulação.
  - `completion` informa `voided_at` somente quando o registro está anulado, mantendo os valores originais.
  - As leituras usam o registro válido ou, em reserva `completed` sem registro válido, o anulado mais recente. Fora de `completed`, `completion` é omitido. Cada reserva aparece uma única vez, mesmo com vários registros anulados.
  - Repetir a mesma solicitação recupera a anulação enquanto ela for a versão vigente.
- **Verificação:** integração para os dois papéis, repetição, anulação concorrente, lista com mais de um registro anulado, paginação sem duplicidade e leitura com acesso expirado.
- **Dependências:** 1.

### 5. Corrigir estados que envolvem `completed`

- **O que:** ampliar `state-correction` para aceitar `completed` como origem e destino.
- **Motivação:** desfazer uma conclusão indevida e recuperar um atendimento marcado como cancelado ou falta.
- **Onde:** OpenAPI (`OperationalStateCorrectionInput`); `operational_state.go`, `operational_state_handler.go` e `operational_completion.go` em `backend/internal/appointments/`; `docs/product.md`; `docs/architecture.md`, “Agenda Operacional”.
- **Base documental:** D2, D3 e P5; `docs/product.md`, “Estado e alteração de agendamentos”.
- **Requisitos de entrega:**
  - Para `completed`, aplica as exigências de início previsto, valor e pagamento da conclusão. O estado, o histórico e o novo registro são gravados na mesma transação, com `completed_at` no instante da correção.
  - A correção para `completed` é aceita mesmo que o horário já tenha sido ocupado por outra reserva, pois reservas concluídas não ocupam a agenda.
  - De `completed` para `canceled` ou `no_show`, anula o registro válido com o mesmo autor, instante e justificativa. Um registro já anulado mantém seus metadados originais.
  - De `completed` para `scheduled` é recusado com `409 slot_unavailable`, pois o início já passou.
  - `charged_amount_cents` e `payment_method` são recusados com `400` quando o destino não é `completed`.
  - A recuperação de uma tentativa para `completed` também compara valor e forma de pagamento.
  - O profissional continua sem acesso à correção de estado.
- **Verificação:** integração para cada transição, gratuito e pago, ciclo `completed` → `no_show` → `completed` com dois registros, correção depois de anulação avulsa, reversão em caso de falha ao gravar o registro e concorrência com reagendamento e conclusão.
- **Dependências:** 2 e 4.

### 6. Incluir eventos financeiros no histórico

- **O que:** acrescentar correções e anulações a `GET /appointments/{appointment_id}/history` e à modal “Histórico”.
- **Motivação:** tornar a auditoria consultável pela interface.
- **Onde:** OpenAPI, com dois novos tipos em `OperationalAgendaHistoryItem`; `backend/db/query/appointment_history.sql`; `operational_history.go` e `operational_history_handler.go`; `agenda-history-modal.tsx` e seus testes.
- **Base documental:** P4; `docs/product.md`, “Estado e alteração de agendamentos”.
- **Requisitos de entrega:**
  - A correção mostra valor, forma de pagamento e comissão anteriores e novos, autor, instante e justificativa.
  - A anulação mostra os valores anulados, autor, instante e justificativa.
  - Retirar a reserva de `completed` produz dois itens, a mudança de estado e a anulação, em ordem estável.
  - A paginação continua única e ordenada para todos os tipos de evento.
- **Verificação:** integração para ordem, paginação, papéis e outro estabelecimento. Vitest para os novos itens e atendimento gratuito.
- **Dependências:** 3, 4 e 5.

### 7. Operar correções pela Agenda

- **O que:** adicionar ajuste de valor em “Concluir”, as ações “Corrigir valor” e “Anular” e as novas opções de “Corrigir estado”.
- **Motivação:** permitir que o proprietário resolva os erros sem apoio técnico.
- **Onde:** `agenda-workspace.tsx`, `agenda-state-modal.tsx` e testes em `frontend/components/appointments/agenda-workspace/`; `agenda-api.ts` e `agenda-display.ts` em `frontend/lib/appointments/`; `frontend/lib/catalog/` para reutilizar a leitura de valores em BRL; `docs/product.md`; `docs/architecture.md`; `docs/operations.md`, “Validação local da Agenda Operacional”; `docs/implementation-scope.md`.
- **Base documental:** D1, D2 e P3; `docs/product.md`, “Experiência de uso”; `docs/architecture.md`, “Ciclo das mutações”; regra de `ModalActions` no `AGENTS.md`.
- **Requisitos de entrega:**
  - Em “Concluir”, o proprietário recebe o valor preenchido com o preço da reserva e pode editá-lo. O profissional continua com o valor somente para leitura. O cliente envia o campo apenas quando o valor difere do preço.
  - A forma de pagamento aparece ou desaparece conforme o valor digitado. Nenhum valor oculto é enviado.
  - A validação de leitura deixa de exigir valor cobrado igual ao preço da reserva, e a lista mostra os dois quando forem diferentes.
  - Reservas concluídas com registro válido oferecem ao proprietário “Corrigir valor”, “Anular”, “Corrigir estado” e “Histórico”. Com registro anulado, oferecem “Corrigir estado” e “Histórico”. O profissional vê somente “Histórico”.
  - “Anular” explica que receita e comissão saem dos totais e que nenhum reembolso é feito.
  - “Corrigir estado” não oferece “Agendado” para reservas concluídas. Ao escolher “Concluído”, pede valor e forma de pagamento. Ao sair de “Concluído”, avisa que o registro financeiro será anulado.
  - Registro anulado aparece como “Anulado”, com os valores originais identificados como desconsiderados, sem depender apenas de cor.
  - Falha temporária, versão obsoleta, `read_only`, `401` e `password_change_required` seguem o tratamento das demais ações.
  - A separação da modal atual deve evitar que um único componente concentre todas as variações de formulário.
- **Verificação:** Vitest para os dois papéis, valor ajustado, alternância entre pago e gratuito, cada ação por situação do registro, falha com nova tentativa, versão obsoleta e modo somente leitura.
- **Dependências:** 2 a 6.

## Checklist a atualizar

- **Concluir:** seção 14, correções que envolvem a conclusão; seção 15, correção de valor ou forma de pagamento; seção 16, ajuste de valor antes ou depois, recálculo da comissão e anulação.
- **Manter pendente:** seção 16, exclusão de valores anulados dos totais, até existirem os indicadores.
- Retirar de `docs/product.md` e `docs/architecture.md` as frases que descrevem essas correções como futuras.

## Riscos

- **Abas abertas durante o deploy:** a versão anterior do frontend recusa a leitura quando o valor cobrado difere do preço ou quando há um novo tipo de histórico. Recarregar a página resolve. Os dados não são afetados.
- **Indicadores futuros:** toda soma deve partir de registros não anulados. A fase 8 precisa de teste explícito para isso.

## Verificação conjunta

- Executar `make check` e `make build`.
- No navegador, em tela estreita, percorrer como proprietário: concluir com desconto, corrigir a forma de pagamento, anular, corrigir para “Não compareceu” e voltar para “Concluído”. Conferir lista, foco e “Histórico” a cada etapa.
- Como profissional, conferir que os valores corrigidos e anulados aparecem e que nenhuma ação de correção é oferecida.
- Conferir que código, OpenAPI, artefatos gerados, migration, documentos e checklist descrevem o mesmo comportamento.
