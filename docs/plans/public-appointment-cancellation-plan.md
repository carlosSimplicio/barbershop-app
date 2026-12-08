# Cancelamento público de agendamentos

Em “Meus agendamentos”, o cliente pode cancelar uma reserva futura dentro do prazo do estabelecimento, sem informar motivo. A operação libera o horário, preserva a reserva e registra a alteração no histórico.

### 1. Registrar o cliente como autor do cancelamento

- **O que** — Ampliar `appointment_state_changes` com uma migration Goose que comporte cancelamentos públicos e preserve a auditoria existente por bloqueio.
- **Motivação** — A tabela atual exige usuário interno, bloqueio e justificativa. O cliente é identificado pelo cadastro vinculado à reserva.
- **Onde** — `backend/db/migrations/`, `backend/db/query/appointments.sql`, `backend/integration/appointment_block_cancellation_test.go` e `docs/architecture.md`.
- **Base documental** — `docs/product.md`, seção “Estado e alteração de agendamentos”, e `docs/architecture.md`, seção “Banco de dados”.
- **Requisitos de entrega**
  - O histórico aceita a transição pública de `scheduled` para `canceled` com o cliente do estabelecimento, o instante e os estados anterior e novo. Usuário interno, bloqueio e justificativa ficam ausentes nesse caso.
  - Registros de cancelamento por bloqueio preservam usuário, bloqueio, justificativa e referências do mesmo tenant. A restrição do banco rejeita combinações inválidas de autoria.
  - A migration aplica sobre o schema existente e recusa reversão quando houver eventos públicos que o schema anterior não possa representar. O Go gerado reflete a migration.
- **Verificação** — Testes com PostgreSQL real para aplicar a migration sobre histórico existente, validar as referências e exercitar a proteção da reversão. Executar as regressões de cancelamento por bloqueio.

### 2. Limitar as tentativas públicas de cancelamento

- **O que** — Adicionar uma política própria no rate limiter PostgreSQL e registrá-la na documentação de retenção.
- **Motivação** — Limitar tentativas em massa e manter a cota de consulta independente.
- **Onde** — `backend/internal/appointments/`, `backend/internal/platform/ratelimit/`, `docs/architecture.md` e `docs/operations.md`.
- **Base documental** — `docs/product.md`, seção “Clientes”, e `docs/architecture.md`, seção de multi-tenancy. O usuário confirmou cota independente somente por IP.
- **Requisitos de entrega**
  - O escopo `public-appointment-cancellation` aceita até 10 pedidos estruturalmente válidos por minuto e 60 por hora por IP entre estabelecimentos. As janelas são móveis e o identificador da cota é derivado por HMAC com domínio próprio.
  - Cada pedido admitido consome uma vaga antes de resolver o estabelecimento, inclusive repetições e recusas de domínio. A cota esgotada fornece o tempo de espera para `Retry-After`.
  - Cotas de consulta e criação preservam seus comportamentos. Os eventos de cancelamento entram na política documentada de retenção.
- **Verificação** — Exercitar ambas as janelas, a independência dos escopos e a reserva concorrente no PostgreSQL.

### 3. Cancelar a reserva pela API pública

- **O que** — Entregar `POST /api/v1/public/establishments/{slug}/appointments/cancel` com transição e histórico na mesma transação.
- **Motivação** — Aplicar a janela de cancelamento e liberar o horário com isolamento e segurança em pedidos concorrentes.
- **Onde** — `backend/openapi/openapi.yaml`, `backend/internal/appointments/`, `backend/db/query/appointments.sql`, `backend/internal/auth/middleware.go`, `backend/cmd/api/main.go`, `backend/integration/` e a documentação afetada.
- **Base documental** — `docs/product.md`, seções “Clientes”, “Limites configuráveis” e “Estado e alteração de agendamentos”. O usuário aceitou que quem conhece o telefone e o estabelecimento pode localizar o ID e cancelar a reserva. Confirmou também que repetir um cancelamento público já efetivado deve confirmar o resultado enquanto a agenda estiver ativa.
- **Requisitos de entrega**
  - A exceção de sessão se limita ao método e à rota exatos. Exige origem confiável e usa `Cache-Control: no-store`. O corpo JSON de até 1 KiB aceita somente `phone` e `appointment_id`. O telefone usa a normalização brasileira existente. Corpo e valores informados ficam fora das URLs, dos logs e das mensagens de erro.
  - O backend resolve o estabelecimento publicável pelo slug, confere o direito ativo à agenda pelo serviço central e localiza a reserva pelo tenant, pelo ID e pelo cliente com telefone correspondente. Ausência de direito em perfil publicável retorna `403 schedule_unavailable`. Perfil ausente ou não publicável, reserva de outro cliente ou tenant e reserva indisponível recebem o mesmo `404 not_found`.
  - Para uma transição inédita, apenas `scheduled` com início estritamente futuro pode ser cancelado. Com prazo configurado, aceite o limite exato em minutos decorridos. Se faltar menos tempo que o prazo configurado para uma reserva futura, retorne `409 cancellation_deadline_passed`. Prazo ausente ou zero mantém o limite estrito do início.
  - Leia a configuração vigente e reavalie direito, estado e horário após adquirir os bloqueios necessários. Use a ordem estabelecimento → agendamento e mantenha compatibilidade com a ordem de criação e bloqueios. A atividade do serviço, do profissional ou do vínculo não condiciona o cancelamento.
  - A mesma transação grava `canceled` e um evento de auditoria, preservando ID, cliente, intervalo, preço e duração. Uma falha na auditoria preserva a reserva `scheduled`. A consulta deixa de listar a reserva cancelada. A disponibilidade volta a considerar o intervalo se as demais regras permitirem.
  - `204` confirma a transição ou uma repetição do mesmo cancelamento público para o cliente correspondente, inclusive após o início se o perfil e a agenda continuarem ativos. A repetição conserva o evento original. Cancelamentos por bloqueio recebem o `404` uniforme. Cota esgotada retorna `429 rate_limited` com `Retry-After`.
  - O OpenAPI descreve as respostas e os artefatos Go, TypeScript e sqlc são regenerados. `docs/product.md` e `docs/architecture.md` registram a política de autorização, o risco aceito e o contrato. O checklist mantém pendentes os itens compartilhados que também exigem reagendamento.
- **Verificação** — Testes unitários para as fronteiras de tempo. Integração HTTP com PostgreSQL para origem, validação, isolamento por tenant e telefone, direito expirado, recusa após espera por lock, cota, rollback da auditoria e concorrência entre pedidos públicos e cancelamento por bloqueio. Verificar preservação dos snapshots, atualização da consulta e liberação de um horário sem outros impedimentos.
- **Dependências** — Subtarefas 1 e 2.

### 4. Confirmar o cancelamento em “Meus agendamentos”

- **O que** — Oferecer “Cancelar agendamento” na lista pública, com confirmação e atualização após resposta da API.
- **Motivação** — Permitir que o cliente confira a reserva selecionada e veja o resultado da ação na própria lista.
- **Onde** — `frontend/components/establishment/public-appointment-lookup/`, `frontend/lib/establishment/`, `frontend/components/ui/modal/`, `docs/product.md`, `docs/architecture.md` e `docs/implementation-scope.md`.
- **Base documental** — `docs/product.md`, seções “Clientes” e “Estado e alteração de agendamentos”, e `docs/architecture.md`, seções “Renderização e API” e “Ciclo das mutações”.
- **Requisitos de entrega**
  - A modal usa `Modal` e `ModalActions`, mostra serviço, profissional e data e hora no fuso da lista e usa “Voltar” com `Button variant="secondary"` e “Confirmar”. Voltar ou fechar antes de confirmar preserva a lista e devolve o foco à ação.
  - O cliente tipado chama a API sem credenciais e usa o telefone já consultado e o ID da seleção, mantidos em memória. Um envio pendente bloqueia confirmação duplicada, fechamento e navegação conflitante na lista. Sair da página descarta o pedido e os dados locais conforme o fluxo de consulta.
  - Ao receber `204`, a tela anuncia o sucesso, remove somente aquela reserva das páginas em memória e restaura o foco à lista se a ação desaparecer. A consulta e a paginação continuam utilizáveis sem recarga obrigatória.
  - A interface trata prazo encerrado, agenda indisponível, reserva indisponível, cota e falha temporária com mensagens em português. Uma falha temporária mantém o item e permite fechar ou repetir a ação explicitamente. A consulta por telefone segue disponível com agenda expirada.
  - A documentação descreve o fluxo entregue e o checklist marca o cancelamento concluído.
- **Verificação** — Vitest para desistência, envio único, sucesso, páginas em memória, retorno de foco, recusas e repetição manual após falha temporária. Validar em navegador o fluxo móvel, o teclado e o foco da modal.
- **Dependências** — Subtarefa 3.

## Verificação conjunta

Execute `make test`, `make check` e `make build`. Confira o OpenAPI, o código gerado, a migration e o checklist contra o fluxo entregue. Em uma barbearia de teste, crie uma reserva, localize-a pelo telefone, confirme o cancelamento e verifique a retirada da lista e a liberação do horário quando elegível.
