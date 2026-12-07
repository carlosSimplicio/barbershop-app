# Criação de agendamentos públicos

Na página pública do estabelecimento, o cliente escolhe serviço, profissional, dia e horário e confirma a reserva com nome e telefone. No painel, criar ou editar um bloqueio sobre reservas agendadas exige decidir se todas serão mantidas ou canceladas.

Consulta, cancelamento e reagendamento pelo cliente seguem em entregas próprias. A contagem e os alertas de desativação de serviços e profissionais entram com a agenda operacional, conforme decisão nesta sessão.

### 1. Identificar clientes pelo telefone no estabelecimento

- **O que** — Criar a persistência e a validação da identidade do cliente usada na reserva pública.
- **Motivação** — Vincular novas reservas ao mesmo histórico sem revelar cadastros ou atualizar nomes pelo fluxo público.
- **Onde** — Nova migration Goose, queries em `backend/db/query/` e domínio previsto em `backend/internal/clients/`. Verificar a extração da normalização brasileira de `backend/internal/establishment/settings_patch.go` para reutilizar o formato já aceito pelas configurações e pelo `BrazilianPhoneField`.
- **Base documental** — `docs/product.md`, “Clientes” e “Localização”. `docs/implementation-scope.md`, seções 3 e 11.
- **Requisitos de entrega**
  - Cada cliente possui UUID imprevisível, nome, telefone normalizado e estabelecimento.
  - Formatos brasileiros equivalentes de telefone fixo ou celular com DDD resultam na mesma forma canônica `+55`.
  - A unicidade é por estabelecimento e telefone normalizado. O mesmo número pode identificar clientes independentes em dois estabelecimentos.
  - Inserções concorrentes para o mesmo telefone e estabelecimento convergem para um único cliente e preservam o nome cadastrado primeiro.
  - A operação de localizar ou criar aceita as queries da transação da reserva. A validação do nome exige conteúdo após remover espaços nas extremidades e recusa NUL.
- **Verificação** — Testes Go de normalização e regressão do telefone de contato. Testes de persistência com PostgreSQL para reutilização sob concorrência, preservação do nome e isolamento entre estabelecimentos.

### 2. Persistir agendamentos e proteger a ocupação do profissional

- **O que** — Criar o schema de agendamentos com snapshots e a invariante de ocupação.
- **Motivação** — Preservar o horário e as condições da reserva mesmo após alterações no catálogo e impedir dupla ocupação no banco.
- **Onde** — Nova migration Goose, novas queries em `backend/db/query/` e `backend/integration/`.
- **Base documental** — `docs/product.md`, “Agenda e disponibilidade”, “Estado e alteração de agendamentos” e “Serviços e profissionais inativos”. `docs/architecture.md`, “Banco de dados”.
- **Requisitos de entrega**
  - Cada reserva tem UUID imprevisível, referências protegidas ao cliente, serviço e profissional do mesmo estabelecimento, início e fim em `timestamptz`, estado inicial `scheduled` e instante de criação.
  - Preço em centavos inteiros e duração em minutos são persistidos como snapshots. As referências históricas permanecem disponíveis quando o serviço ou profissional é desativado.
  - O PostgreSQL recusa sobreposição de intervalos `[início, fim)` entre reservas `scheduled` do mesmo profissional e estabelecimento, com constraint de exclusão usando GiST. Extremidades adjacentes são válidas.
  - A ocupação tem como chave o profissional. Um cliente pode ter reservas sobrepostas com profissionais distintos.
  - A migration preserva as bases existentes e recusa rollback com registros gravados. Regenerar o SQL com `sqlc` e documentar a migration em `docs/architecture.md` e `docs/operations.md`.
- **Verificação** — Aplicar a migration em PostgreSQL descartável. Testar FKs compostas, rejeição de sobreposição concorrente, adjacência e liberação após cancelamento.

### 3. Excluir horários reservados da consulta pública

- **O que** — Descontar agendamentos `scheduled` na rota pública de disponibilidade.
- **Motivação** — Fazer o horário sair da oferta assim que uma reserva for confirmada.
- **Onde** — `backend/db/query/public_availability.sql`, `backend/internal/availability/store.go`, `backend/openapi/openapi.yaml` e os testes `backend/integration/public_availability*_test.go`.
- **Base documental** — `docs/product.md`, “Agenda e disponibilidade”. `docs/implementation-scope.md`, seção 12.
- **Requisitos de entrega**
  - A consulta exclui cada candidato que se sobreponha a agendamento `scheduled` ou a bloqueio não cancelado, com filtros de estabelecimento e profissional, na mesma transação de leitura.
  - Agendamentos em outros estados e intervalos que apenas se tocam não retiram o horário da oferta.
  - Cada busca de sobreposição usa o índice aplicável e para no primeiro conflito. O contrato de resposta, a janela de agendamento e a cota atual da rota permanecem válidos.
  - Sincronizar OpenAPI, código gerado, arquitetura, produto e checkbox de desconto de agendamentos.
- **Verificação** — Ampliar os testes HTTP/PostgreSQL com sobreposição total e parcial, adjacência, estado cancelado e isolamento. Preservar a regressão de desempenho sob plano genérico.
- **Dependências** — 2.

### 4. Revalidar o horário escolhido com as regras da disponibilidade

- **O que** — Reutilizar as regras puras em `internal/availability` para avaliar um único início e calcular o fim do atendimento.
- **Motivação** — Consulta e gravação precisam concordar sobre janela, grade e cobertura da jornada, inclusive em mudanças de fuso.
- **Onde** — `backend/internal/availability/slots.go`, `window.go` e seus testes.
- **Base documental** — `docs/product.md`, “Agenda e disponibilidade” e “Limites configuráveis”.
- **Requisitos de entrega**
  - O início é um instante concreto em RFC 3339, interpretado no fuso vigente. Deve cair na grade local de 15 minutos e respeitar a antecedência mínima e o horizonte civil aplicáveis.
  - O fim é obtido somando a duração integral em minutos decorridos. A jornada deve cobrir todo o intervalo, inclusive em períodos adjacentes, virada de dia e mudança de deslocamento.
  - O cálculo para a gravação avalia o horário escolhido diretamente. A consulta existente continua usando as mesmas regras para listar os candidatos do dia.
- **Verificação** — Testes unitários com horários que também seriam aceitos ou recusados na consulta, fronteiras de antecedência e horizonte, pausa na jornada, meia-noite e instantes distintos de uma hora local repetida.

### 5. Expor o catálogo selecionável da página pública

- **O que** — Criar a leitura anônima do catálogo de agendamento, prevista em `GET /api/v1/public/establishments/{slug}/booking-options`.
- **Motivação** — A página informativa não conhece os pares elegíveis nem os termos exibidos ao cliente.
- **Onde** — `backend/openapi/openapi.yaml`, `backend/internal/httpapi/`, `backend/internal/auth/middleware.go` e slice público de agendamento previsto em `backend/internal/appointments/`.
- **Base documental** — `docs/product.md`, “Agenda e disponibilidade” e “Experiência de uso”. `docs/architecture.md`, “Multi-tenancy e página pública” e “Renderização e API”.
- **Requisitos de entrega**
  - Resolver publicação pelo slug e usar `entitlements.Service` para exigir direito ativo à agenda.
  - Expor somente serviço ativo que tenha ao menos um profissional associado e ativo e os profissionais elegíveis por serviço. Retornar IDs públicos, nomes, preço em centavos, duração e fuso do estabelecimento.
  - Estabelecimento publicável sem pares retorna lista vazia. Sem direito à agenda, o catálogo responde `403 schedule_unavailable` e o perfil público continua consultável.
  - Declarar a exceção de autenticação pelo método e caminho exatos. Usar `no-store` e regenerar os tipos do contrato.
- **Verificação** — Testes HTTP com catálogo vazio, pares ativos e inativos, isolamento, slug não publicável e trial expirado.

### 6. Criar a reserva pública com revalidação transacional

- **O que** — Entregar `POST /api/v1/public/establishments/{slug}/appointments` com idempotência, revalidação e limite de requisições.
- **Motivação** — O catálogo e a disponibilidade podem mudar depois que o cliente escolhe o horário. Uma falha de rede também pode ocorrer depois do commit.
- **Onde** — Slice de agendamentos em `backend/internal/appointments/`, `backend/internal/platform/ratelimit/`, composição em `backend/cmd/api/main.go` e `backend/internal/httpapi/`, OpenAPI e testes HTTP/PostgreSQL.
- **Base documental** — `docs/product.md`, “Clientes”, “Agenda e disponibilidade” e “Localização”. `docs/architecture.md`, “Autenticação” e “Multi-tenancy e página pública”. Decisões nesta sessão sobre reconfirmação e cota da criação.
- **Requisitos de entrega**
  - Aceitar nome e telefone somente no corpo JSON, junto com serviço, profissional, início, fuso e preço e duração esperados. O backend valida todos os dados, resolve o estabelecimento pelo slug e mantém a validação de origem confiável para a mutação anônima.
  - Limitar a criação a 10 solicitações estruturalmente válidas por minuto, em janela móvel por IP compartilhada entre estabelecimentos, com escopo próprio e chave HMAC. Reservar a cota antes de consultar o estabelecimento, contar recusas de domínio e replays e responder `429` com `Retry-After` quando esgotar.
  - Na transação, serializar com as mudanças de jornada, bloqueios e desativação pelo lock já usado na linha do profissional. Coordenar também as leituras de publicação, fuso, limites, serviço e vínculo com suas escritas, respeitando uma ordem de locks compatível com os fluxos existentes.
  - Revalidar o direito à agenda após as esperas por locks e antes do commit. Para uma nova reserva, conferir par elegível, fuso, janela, jornada e sobreposição com bloqueios vigentes e reservas `scheduled` sob esses locks.
  - Se preço ou duração divergirem dos termos enviados, recusar a gravação e informar os termos vigentes para reconfirmação. Se o horário já não couber, orientar nova escolha. Nenhuma recusa cria cliente ou reserva.
  - Localizar ou criar o cliente, gravar a reserva com preço e duração vigentes e iniciar `operational_data_started_at` na mesma transação quando o marcador ainda estiver ausente.
  - Usar chave de operação imprevisível e escopo por estabelecimento. Repetir uma solicitação já confirmada com a mesma chave devolve a confirmação persistida, sem revalidar o horário como se fosse uma nova reserva. Reusar a chave com dados diferentes resulta em conflito e não altera a reserva. Conferir publicação e direito à agenda também no replay.
  - Responder com os dados mínimos para confirmar a reserva, sem retornar telefone, nome do cliente, ID do cliente ou informação sobre cadastro prévio. Não armazenar uma cópia de nome ou telefone para comparar replays. Usar `Cache-Control: no-store` e manter dados pessoais fora de URLs, erros e logs.
  - Atualizar produto, arquitetura, operação, OpenAPI, gerados e os checkboxes efetivamente entregues nas seções 7, 11, 12 e 13. Manter pendentes os itens que também exigem consulta, cancelamento ou reagendamento público.
- **Verificação** — Testes de integração para sucesso, telefone já cadastrado com outro nome, isolamento, trial expirado após espera, alteração de termos, replay concorrente ou após resposta perdida, duas reservas para o mesmo horário e corrida com bloqueio, jornada, fuso e desativação. Conferir que recusas preservam cliente, reserva e marcador operacional, e que a 11ª tentativa recebe `429` mesmo ao alternar slugs.
- **Dependências** — 1 a 4.

### 7. Selecionar serviço, profissional, dia e horário

- **O que** — Integrar o catálogo e a disponibilidade à página canônica com seleção mobile-first.
- **Motivação** — Transformar o perfil público em ponto de entrada da reserva usando os pares retornados pela API.
- **Onde** — `frontend/app/[establishmentSlug]/page.tsx`, `frontend/lib/establishment/public-establishment-server.ts` e novo componente de agendamento em `frontend/components/establishment/`.
- **Base documental** — `docs/architecture.md`, “Renderização e API” e “Estado”. `docs/product.md`, “Experiência de uso”.
- **Requisitos de entrega**
  - Carregar o catálogo no servidor a partir da API Go, mantendo perfil e metadados renderizados no servidor. O seletor interativo chama a disponibilidade diretamente em `/api/v1`.
  - Exibir preço em BRL e duração. Filtrar profissionais pelo serviço escolhido e interpretar a data e os horários no fuso informado pelo estabelecimento. Distinguir horários locais repetidos pelo deslocamento.
  - Ao mudar serviço, profissional ou dia, invalidar a escolha incompatível, cancelar a consulta obsoleta e impedir que respostas antigas restaurem horários da seleção anterior.
  - Distinguir catálogo vazio, dia sem vagas, falha temporária com nova tentativa e agenda indisponível. Manter o perfil disponível nessas situações.
  - Usar o design system com rótulos, foco visível e alvos de toque adequados. Registrar novos componentes ou variantes na referência React se a implementação exigir algum.
- **Verificação** — Testes unitários Vitest para seleção encadeada, resposta fora de ordem, fuso e estados de indisponibilidade. Conferência manual em tela estreita e por teclado.
- **Dependências** — 3 e 5.

### 8. Confirmar a reserva e tratar mudança de termos

- **O que** — Conectar o formulário público à criação e apresentar o resumo confirmado.
- **Motivação** — O cliente precisa recuperar a tentativa com segurança e aceitar explicitamente os termos atualizados.
- **Onde** — Componente público de agendamento previsto, `frontend/lib/api/`, `useMutationRequest`, `TextField` e `BrazilianPhoneField`.
- **Base documental** — `docs/product.md`, “Clientes” e “Experiência de uso”. `docs/architecture.md`, “Ciclo das mutações”. Decisão nesta sessão sobre mudança de preço ou duração.
- **Requisitos de entrega**
  - Solicitar somente nome e telefone e manter os dados pessoais do rascunho em memória. Enviar a mutação sem acoplar o fluxo a login ou cookies de sessão.
  - Impedir envios simultâneos e reutilizar a mesma chave ao repetir explicitamente o mesmo pedido após falha temporária. Gerar nova chave para uma decisão deliberada com dados diferentes.
  - Em mudança de preço ou duração, exibir os dados atualizados e pedir nova confirmação. Se o horário ficou inválido, atualizar a disponibilidade e pedir outro horário, preservando nome e telefone no formulário.
  - Distinguir conflito de horário, agenda indisponível, cota esgotada e falha temporária. Mostrar confirmação e limpar dados pessoais somente após resposta de sucesso válida.
  - Atualizar “Experiência de uso” e os checkboxes do fluxo interativo e da coleta de dados em `docs/implementation-scope.md`.
- **Verificação** — Testes Vitest para duplo envio, repetição após falha, reconfirmação, conflito, cota e confirmação. Validar localmente uma reserva completa e a retirada do horário da oferta.
- **Dependências** — 6 e 7.

### 9. Registrar cancelamentos feitos pelo painel

- **O que** — Implementar a transição auditável de `scheduled` para `canceled` usada pela confirmação de bloqueios.
- **Motivação** — Cancelar uma reserva afetada precisa preservar o registro e explicar quem tomou a decisão.
- **Onde** — Nova migration Goose, queries e domínio de agendamentos. `docs/product.md`, “Estado e alteração de agendamentos”.
- **Base documental** — Regras vigentes de autorização, justificativa e auditoria de cancelamento interno. Decisões nesta sessão sobre reservas sobrepostas, inclusive as já iniciadas.
- **Requisitos de entrega**
  - Somente o proprietário do estabelecimento ou o profissional responsável pela própria agenda pode cancelar nesse fluxo. Somente reservas ainda `scheduled` podem mudar de estado, inclusive quando já iniciadas.
  - Cada cancelamento grava autor, instante, justificativa interna, vínculo com o bloqueio e estados anterior e novo sem apagar intervalo, cliente ou snapshots.
  - A alteração e seu histórico participam da transação do bloqueio. O rollback da migration recusa remover histórico existente.
- **Verificação** — Testes Go da transição e da justificativa. Testes PostgreSQL de isolamento, histórico preservado, repetição sem nova transição e rollback da transação quando uma escrita falha.
- **Dependências** — 2.

### 10. Confirmar o impacto ao criar um bloqueio

- **O que** — Estender a criação de bloqueios para apresentar e aplicar a decisão sobre reservas afetadas.
- **Motivação** — Bloquear um intervalo pode exigir cancelar reservas já confirmadas ou mantê-las fora da oferta de novos horários.
- **Onde** — `POST /api/v1/professionals/{professional_id}/schedule-blocks`, `backend/internal/professionals/blocks/store.go`, OpenAPI e `backend/integration/schedule_blocks_create_test.go`.
- **Base documental** — `docs/product.md`, “Agenda e disponibilidade” e “Estado e alteração de agendamentos”. Decisões nesta sessão de exibir a quantidade e permitir manter todas ou cancelar todas.
- **Requisitos de entrega**
  - Sob o mesmo lock usado pela reserva, identificar as reservas `scheduled` do profissional e estabelecimento que sobrepõem o intervalo. Com impacto e sem confirmação, responder conflito com a quantidade e uma referência opaca vinculada à operação, ao intervalo e ao conjunto conferido. Nenhuma escrita é feita nesse momento.
  - Oferecer apenas manter todas ou cancelar todas. Cancelar todas exige justificativa e inclui reservas ainda agendadas cujo horário já iniciou. Manter todas preserva os registros. Em ambos os casos o bloqueio impede novas reservas sobrepostas.
  - Recalcular o impacto na confirmação. Se o conjunto mudou e ainda houver reservas afetadas, informar a nova quantidade e pedir nova decisão antes de escrever, mesmo quando a contagem for igual. Se nenhuma reserva continuar afetada, gravar sem cancelamentos.
  - Gravar bloqueio e eventuais cancelamentos auditados em uma transação. A repetição da operação confirmada não cria novo bloqueio nem repete cancelamentos.
  - Preservar as regras atuais de criação sem impacto, direitos, horários e idempotência. Atualizar produto, arquitetura, OpenAPI e gerados.
- **Verificação** — Testes HTTP/PostgreSQL para manter, cancelar, justificar, impacto alterado, repetição, rollback e corrida com a criação pública.
- **Dependências** — 2, 6 e 9.

### 11. Confirmar o impacto ao editar um bloqueio

- **O que** — Aplicar à edição a mesma decisão de impacto, usando o intervalo que resultaria da alteração.
- **Motivação** — O horário novo pode atingir reservas diferentes das abrangidas pela versão vigente do bloqueio.
- **Onde** — `PATCH /api/v1/professionals/{professional_id}/schedule-blocks/{block_id}`, `backend/internal/professionals/blocks/block_write_store.go`, OpenAPI e `backend/integration/schedule_blocks_edit_test.go`.
- **Base documental** — `docs/product.md`, “Agenda e disponibilidade” e “Estado e alteração de agendamentos”. Decisões nesta sessão sobre edição sobreposta.
- **Requisitos de entrega**
  - Aplicar as regras de edição atuais para obter o intervalo resultante, inclusive a preservação do início de bloqueio em andamento.
  - Exigir a mesma decisão de impacto na edição efetiva. Vincular a confirmação também à versão do bloqueio e recalcular se o bloqueio ou as reservas mudarem. Se o impacto desaparecer e a versão mudar, devolver o registro atual para revisão do rascunho. Uma confirmação antiga não aplica mudanças.
  - Efetivar edição, revisão do bloqueio e cancelamentos em uma transação. Repetir uma confirmação aplicada não insere revisão nem cancela outras reservas.
  - Preservar edição sem impacto, campos omitidos e histórico existentes. Atualizar arquitetura, OpenAPI e gerados.
- **Verificação** — Testes HTTP/PostgreSQL para extensão de bloqueio em andamento, alteração que remove ou inclui sobreposição, manter todas, cancelar as reservas alcançadas, concorrência, repetição e falha atômica.
- **Dependências** — 10.

### 12. Mostrar o impacto de bloqueios no painel

- **O que** — Exibir o alerta de impacto e coletar a decisão antes de confirmar a criação ou edição.
- **Motivação** — O proprietário e o profissional precisam entender quantas reservas serão afetadas antes de escolher.
- **Onde** — `frontend/components/professionals/schedule-blocks/`, `frontend/lib/professionals/schedule-blocks-api.ts` e referência do design system.
- **Base documental** — `docs/architecture.md`, “Bloqueios pontuais de agenda” e “Ciclo das mutações”. Decisões nesta sessão sobre quantidade e confirmação.
- **Requisitos de entrega**
  - Mostrar a quantidade informada pela API e oferecer “Manter todas” e “Cancelar todas”, com saída que permite revisar o bloqueio sem gravar.
  - Solicitar justificativa para cancelar todas. Mostrar nova confirmação quando o impacto mudar e preservar o rascunho no erro.
  - Reutilizar `Modal` e `ModalActions` quando a confirmação abrir em modal, manter a coordenação contra envios simultâneos e restaurar o foco ao voltar ao formulário.
  - Confirmar o resultado somente após resposta válida e reconciliar a lista de bloqueios com a edição ou criação persistida. Atualizar a documentação de produto, arquitetura e validação local.
- **Verificação** — Testes Vitest para as duas decisões, justificativa obrigatória, alteração da quantidade, falha temporária e retorno ao formulário. Validar no painel do proprietário e em Minha jornada.
- **Dependências** — 10 e 11.

## Verificação conjunta

Entregar o fluxo de bloqueios junto com a reserva pública. Executar `make check` e `make build`. Em ambiente local com dados fictícios, validar a jornada completa com dois estabelecimentos, incluindo mudança de preço ou duração entre seleção e confirmação, expiração do trial, conflito de horário e criação e edição de bloqueios nas duas decisões. Conferir a consistência entre OpenAPI, gerados, migrations, testes e documentação. Registrar o procedimento em `docs/local-validation-checklist.md` na implementação. Manter `docs/product.md` e o checklist explícitos sobre a entrega da contagem e dos alertas de desativação na agenda operacional.
