# Conclusão de agendamentos com recebimento e comissão

Proprietários e profissionais concluem agendamentos `scheduled` pela Agenda, registrando na mesma transação a forma de pagamento, a receita e a comissão.

Esta entrega abre a fase 7. Ficam para as próximas entregas: ajuste de valor, correção da forma de pagamento, anulação, correções de estado que envolvam `completed`, atendimento sem agendamento e visões financeiras. Até lá, uma conclusão feita por engano não pode ser desfeita pela interface.

**Decisões confirmadas pelo usuário e registradas em `docs/product.md` nesta entrega:**

- **D1:** a conclusão é permitida a partir do início previsto, pelo horário do servidor, como em `no_show`.
- **D2:** nesta entrega, todos concluem pelo valor registrado no agendamento. O ajuste pelo proprietário fica para a entrega de correções auditadas.
- **D3:** se o vínculo profissional-serviço foi removido depois da reserva, a comissão específica preservada nele continua valendo. Sem regra específica, vale a padrão do profissional.
- **D4:** a Agenda mostra valor cobrado, forma de pagamento e comissão dos agendamentos concluídos ao proprietário e ao profissional responsável.

### 1. Calcular a comissão de um atendimento

- **O que:** adicionar a `CommissionRule` o cálculo puro da comissão em centavos a partir do valor cobrado.
- **Motivação:** isolar arredondamento e limite em uma regra testável e reutilizável pelas correções e pelo atendimento sem agendamento.
- **Onde:** `backend/internal/professionals/commission_rule.go` e `commission_rule_test.go`.
- **Base documental:** `docs/product.md`, “Financeiro” (arredondamento de metade para cima e limite da comissão fixa); `docs/implementation-scope.md`, seção 17.
- **Requisitos de entrega:**
  - A regra percentual incide sobre o valor cobrado e arredonda para o centavo mais próximo, com metade para cima.
  - A regra fixa resulta no menor valor entre a comissão configurada e o valor cobrado.
  - Valor cobrado zero resulta em comissão zero nos dois tipos.
  - O cálculo usa somente inteiros e suporta o maior preço e a maior regra aceitos, sem overflow.
- **Verificação:** testes unitários com resultado logo abaixo, exatamente em e logo acima de meio centavo, 0%, 100%, comissão fixa maior que o valor, valor zero e limites máximos.

### 2. Persistir o registro financeiro do atendimento

- **O que:** criar em nova migration Goose a tabela `service_records` e permitir `scheduled` → `completed` no histórico de estados.
- **Motivação:** guardar receita, comissão e a regra aplicada em um registro independente de mudanças futuras no catálogo.
- **Onde:** nova migration em `backend/db/migrations/`, com alteração da constraint `appointment_state_changes_actor`; novo arquivo em `backend/db/query/`; artefatos `sqlc`; testes de schema em `backend/integration/`; `docs/architecture.md`, “Banco de dados”.
- **Base documental:** `docs/product.md`, “Estado e alteração de agendamentos” e “Financeiro”; `docs/architecture.md`, “Banco de dados”; `docs/implementation-scope.md`, seções 3, 16 e 17.
- **Requisitos de entrega:**
  - O registro guarda agendamento, profissional, serviço, valor cobrado, forma de pagamento, regra de comissão aplicada, comissão calculada, instante do atendimento (início previsto), instante da conclusão e autor.
  - O instante da conclusão é a data de reconhecimento da receita e fica separado do instante do atendimento.
  - FKs compostas com `ON DELETE RESTRICT` impedem referências a outro estabelecimento e a perda do histórico.
  - Um agendamento possui no máximo um registro financeiro.
  - O banco recusa forma de pagamento diferente de `pix`, `card` ou `cash`, valor positivo sem forma de pagamento, valor zero com forma de pagamento, regra de comissão ausente ou dupla e comissão maior que o valor cobrado.
  - O histórico aceita `completed` somente como destino de `scheduled`, com autor interno, versões e sem justificativa. As demais combinações mantêm as regras atuais.
  - A migration preserva os dados existentes, e o `Down` é recusado enquanto houver registros financeiros ou transições para `completed`.
- **Verificação:** integração com PostgreSQL para cada recusa, referência cruzada entre estabelecimentos, aplicação da migration sobre histórico existente e `Down` com e sem dados.

### 3. Expor preço e dados da conclusão na Agenda

- **O que:** acrescentar a `OperationalAgendaAppointment` o preço registrado e, nos concluídos, os dados financeiros.
- **Motivação:** a modal precisa saber se exige forma de pagamento, e D4 exige mostrar o resultado na lista. Hoje o contrato não informa nenhum dos dois.
- **Onde:** `backend/openapi/openapi.yaml`; `ListOperationalAgenda` e `GetAgendaBooking` em `backend/db/query/appointments.sql`; `backend/db/query/appointment_alerts.sql`; `operational_agenda.go`, `operational_agenda_store.go`, `operational_create.go` e `operational_alerts.go` em `backend/internal/appointments/`; artefatos gerados; `docs/architecture.md`, “Agenda Operacional”.
- **Base documental:** D4; `docs/product.md`, “Financeiro” (visão restrita do profissional); `docs/architecture.md`, “API contract-first”.
- **Requisitos de entrega:**
  - Toda reserva retornada inclui `price_cents` com o preço registrado, inclusive nos alertas e nas confirmações de escrita.
  - Reservas `completed` incluem `completion` com valor cobrado, forma de pagamento, comissão em centavos e instante da conclusão. Nos demais estados, o campo é omitido.
  - Em atendimento gratuito, `completion` omite a forma de pagamento e traz valor e comissão zero.
  - O profissional recebe esses dados somente das próprias reservas. As consultas públicas continuam sem eles.
  - Os dados continuam consultáveis com acesso expirado e depois de alterar preço ou comissão no cadastro.
  - A lista obtém os dados na consulta paginada existente, sem consulta adicional por reserva.
- **Verificação:** integração HTTP para os dois papéis, reserva gratuita, outro estabelecimento, acesso expirado e ausência dos campos na consulta pública.
- **Dependências:** 2.

### 4. Concluir um agendamento pela API

- **O que:** entregar `POST /api/v1/appointments/{appointment_id}/completion` com `version` e `payment_method`.
- **Motivação:** tornar mudança de estado, receita e comissão uma única operação.
- **Onde:** OpenAPI; `operational_state.go`, `operational_state_handler.go` e novo arquivo de conclusão em `backend/internal/appointments/`; query da comissão aplicável em `backend/db/query/professional_services.sql`; `backend/internal/httpapi/handler.go`; lista de rotas com CSRF em `backend/internal/auth/middleware.go`; `docs/product.md`, “Estado e alteração de agendamentos” e “Financeiro”; `docs/architecture.md`, “Agenda Operacional”.
- **Base documental:** D1, D2 e D3, a registrar em `docs/product.md` nesta subtarefa; `docs/product.md`, “Estado e alteração de agendamentos”; `docs/architecture.md`, “Agenda Operacional” (protocolo de `no-show`).
- **Requisitos de entrega:**
  - O proprietário conclui qualquer agendamento `scheduled` do estabelecimento, e o profissional conclui somente os próprios. Reserva ausente ou fora do escopo recebe o mesmo `404`.
  - A rota exige sessão apta, origem confiável, CSRF e direito de escrita, revalidado dentro da transação.
  - Antes do início previsto, retorna `409 appointment_not_started`, avaliado pelo relógio do servidor após os bloqueios.
  - Com preço positivo, `payment_method` ausente ou inválido recebe `400`. Com preço zero, informar a forma de pagamento recebe `400`. O corpo não aceita valor.
  - O sucesso grava estado, histórico e registro financeiro na mesma transação. Qualquer falha preserva a reserva sem efeito parcial.
  - A comissão usa a regra específica do par, inclusive com vínculo removido ou cadastro inativo. Sem ela, usa a padrão do profissional. As duas são lidas em uma única consulta no momento da conclusão.
  - Repetir a solicitação com mesmo autor, versão e forma de pagamento devolve a conclusão vigente sem novo registro. Outra forma de pagamento, autor ou versão obsoleta recebe `409 appointment_changed`.
  - Estados finais não podem ser concluídos, e `state-correction` continua recusando origem ou destino `completed`.
  - A resposta `200` usa `OperationalBookingConfirmation` com `completion` e `Cache-Control: no-store`.
  - Valor, forma de pagamento e comissão não aparecem em logs ou mensagens de erro.
- **Verificação:** testes unitários da validação do pagamento e da precedência da regra. Integração HTTP para os dois papéis, precedência da comissão, vínculo removido, atendimento gratuito, recusas, repetição, reversão em caso de falha ao gravar o registro e concorrência entre duas conclusões e entre conclusão e cancelamento. Conferir que a alteração posterior de preço e comissão preserva o registro e que a transição aparece em `GET /appointments/{appointment_id}/history`.
- **Dependências:** 1, 2 e 3.

### 5. Concluir pela Agenda

- **O que:** adicionar a ação “Concluir” às reservas e a respectiva modal.
- **Motivação:** permitir o fechamento do atendimento no fluxo mobile-first da equipe.
- **Onde:** `agenda-workspace.tsx`, `agenda-state-modal.tsx` e `agenda-state.test.tsx` em `frontend/components/appointments/agenda-workspace/`; `frontend/lib/appointments/agenda-api.ts` e `agenda-display.ts`; `docs/product.md`, `docs/architecture.md`, “Agenda Operacional”, e `docs/operations.md`, “Validação local da Agenda Operacional”; `docs/implementation-scope.md`.
- **Base documental:** D1 e D2; `docs/product.md`, “Estado e alteração de agendamentos” e “Experiência de uso”; `docs/architecture.md`, “Ciclo das mutações”; regra de `ModalActions` no `AGENTS.md`.
- **Requisitos de entrega:**
  - “Concluir” aparece em reservas `scheduled` a partir do início previsto, com direito de escrita, pela mesma referência de horário de “Não compareceu”.
  - A modal identifica cliente, serviço e horário e mostra o valor somente para leitura.
  - Com valor positivo, exige escolher Pix, cartão ou dinheiro, sem opção pré-selecionada. Com valor zero, informa que o atendimento é gratuito e não pede forma de pagamento.
  - Sucesso aplica a reserva retornada na lista, que permanece no dia como “Concluído”.
  - Falha temporária preserva a forma escolhida e permite nova tentativa explícita. Versão obsoleta oferece atualizar a Agenda.
  - `read_only`, `401` e `password_change_required` seguem o tratamento das demais ações da Agenda.
  - Uma resposta sem `price_cents`, vinda de versão anterior da API, mantém a lista visível e não oferece a conclusão.
  - Em `docs/implementation-scope.md`, ficam concluídos: na seção 14, a conclusão de atendimentos; na 15, os quatro primeiros itens; na 16, a geração atômica e o atendimento gratuito; na 17, limite da comissão fixa, percentual, arredondamento, snapshot e preservação do histórico.
- **Verificação:** Vitest para valor positivo, gratuito, ação antes do início, falha com nova tentativa, versão obsoleta, perda do direito de escrita e resposta sem preço.
- **Dependências:** 4.

### 6. Mostrar os dados da conclusão na Agenda

- **O que:** exibir valor cobrado, forma de pagamento e comissão nas reservas concluídas.
- **Motivação:** permitir conferir o resultado sem esperar pelas visões financeiras.
- **Onde:** `frontend/components/appointments/agenda-workspace/agenda-workspace.tsx` e seu CSS Module; `frontend/lib/appointments/agenda-display.ts`; testes correspondentes; `docs/product.md`, “Estado e alteração de agendamentos”.
- **Base documental:** D4, a registrar em `docs/product.md` nesta subtarefa; `docs/product.md`, “Experiência de uso”.
- **Requisitos de entrega:**
  - Reservas concluídas mostram valor e comissão em BRL e a forma como “Pix”, “Cartão” ou “Dinheiro”, para proprietário e profissional, inclusive em modo somente leitura.
  - Atendimento gratuito mostra valor e comissão de R$ 0,00, sem forma de pagamento.
  - Reservas em outros estados não exibem esses dados.
  - Em tela estreita, as informações cabem no item sem rolagem horizontal.
  - Uma reserva concluída não oferece reagendar, cancelar, registrar falta nem corrigir estado.
  - O item “Exibir comissões calculadas” da seção 17 permanece pendente até a visão financeira do profissional.
- **Verificação:** Vitest para os dois papéis, atendimento gratuito, modo somente leitura e ações disponíveis após a conclusão.
- **Dependências:** 3 e 5.

## Verificação conjunta

- Executar `make check` e `make build`.
- No navegador, em tela estreita, concluir uma reserva paga e uma gratuita com cada papel e conferir foco, lista e “Histórico”.
- Conferir que código, OpenAPI, artefatos gerados, migration, documentos e checklist descrevem o mesmo comportamento, incluindo D1 a D4.
