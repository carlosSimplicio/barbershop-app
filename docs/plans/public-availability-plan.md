# Consulta pública de disponibilidade

Permitir que um cliente sem sessão consulte os horários disponíveis para um serviço, profissional e dia de um estabelecimento publicado. A seleção na página pública e a gravação de reservas entram na próxima entrega. Como ainda não há persistência de agendamentos, esta consulta desconta os bloqueios da jornada. A próxima entrega também descontará agendamentos `scheduled` e revalidará o horário na gravação.

### 1. Calcular horários a partir da jornada e dos bloqueios

- **O que** — Criar o cálculo de disponibilidade em Go, com entradas explícitas de data local, fuso, duração do serviço, jornada semanal e intervalos ocupados por bloqueios.
- **Motivação** — Aplicar a mesma regra de cobertura a jornadas fracionadas, atendimentos que atravessam a meia-noite e intervalos com bloqueios.
- **Onde** — Novo slice em `backend/internal/availability/`, usando a representação de dia da semana e minutos locais de `backend/internal/professionals/schedule/` como referência.
- **Base documental** — `docs/product.md`, “Localização” e “Agenda e disponibilidade”. Decisão confirmada de aceitar cobertura contínua entre períodos adjacentes, inclusive à meia-noite.
- **Requisitos de entrega**
  - Gerar inícios nos minutos `00`, `15`, `30` e `45` da data local solicitada. Calcular o fim somando a duração integral em minutos decorridos ao instante de início, sem buffer ou arredondamento.
  - Exigir que a jornada cubra todo o intervalo do início inclusive ao fim exclusivo. Períodos adjacentes podem compor a cobertura, inclusive entre dias. Qualquer pausa ao longo do intervalo invalida o início.
  - Uma sobreposição total ou parcial com bloqueio invalida o início. Um bloqueio que só toca o início ou o fim do atendimento permite o horário.
  - Ignorar horários locais inexistentes e avaliar separadamente cada ocorrência de um horário repetido, com seu próprio deslocamento de fuso. Conferir a cobertura ao longo do tempo decorrido, inclusive quando o relógio volta durante o atendimento.
- **Verificação** — Testes unitários para jornada vazia, duração fora da grade, períodos adjacentes e com pausa, virada de dia e fronteiras com bloqueios. Em `America/New_York`, verificar que a jornada `01:30–02:30` em `2027-11-07` aceita apenas a segunda ocorrência de `01:30` para um serviço de 60 minutos. Verificar também que um início às `23:45` de `2027-03-13`, com duração de 1.440 minutos e jornada contínua, termina às `00:45` de `2027-03-15`.

### 2. Aplicar a janela de agendamento do cliente

- **O que** — Definir a regra que determina se um início cabe na janela pública de agendamento, a partir de um instante de referência e dos limites persistidos.
- **Motivação** — Aplicar a antecedência e o horizonte de forma consistente para o estabelecimento e permitir reutilização na futura validação de reservas.
- **Onde** — Novo slice em `backend/internal/availability/` e “Limites configuráveis” em `docs/product.md`.
- **Base documental** — `docs/product.md`, “Limites configuráveis”, e decisão confirmada de medir o horizonte em dias de calendário no fuso do estabelecimento.
- **Requisitos de entrega**
  - Excluir inícios passados. Com antecedência definida, aceitar o primeiro início exatamente no limite de minutos ou depois dele. Ausência ou zero preserva a restrição de não oferecer inícios passados.
  - Para um horizonte de N dias, aceitar inícios até o fim da data local de hoje mais N dias. Um horizonte de um dia permite horários até o fim de amanhã. A janela se aplica ao início do atendimento.
  - Horizonte ausente deixa a data futura sem limite de produto. O prazo mínimo de cancelamento e reagendamento tem aplicação própria nos fluxos correspondentes.
  - Aceitar toda a faixa já válida nas configurações. O cálculo da antecedência e a comparação de datas do horizonte devem preservar o resultado para valores até o máximo de `int32`, sem estouro aritmético.
- **Verificação** — Testes unitários para limites ausentes, antecedência zero e positiva, igualdade no limite, último dia permitido e mudança de dia no fuso do estabelecimento. Com antecedência máxima, um início no dia seguinte deve ser recusado. Com horizonte máximo e antecedência ausente, o mesmo início deve ser aceito.

### 3. Permitir políticas de rate limiting por escopo

- **O que** — Permitir que cada escopo forneça seus limites e janelas à infraestrutura de rate limiting já usada no backend.
- **Motivação** — A infraestrutura atual aplica as mesmas janelas de autenticação a todos os escopos e consulta até 24 horas de eventos por chave. A disponibilidade precisa de uma política própria e de uma busca limitada à janela aplicável.
- **Onde** — `backend/internal/platform/ratelimit/`, os consumidores atuais de autenticação e onboarding e `docs/architecture.md`. Reutilizar `ListRateLimitEventsSince` em `backend/db/query/rate_limit.sql`, que já recebe o corte temporal.
- **Base documental** — `docs/architecture.md`, “Autenticação”, e decisão confirmada de permitir 60 consultas de disponibilidade por minuto por IP.
- **Requisitos de entrega**
  - As políticas atuais de login, cadastro, confirmação e recuperação preservam limites, janelas, chaves e semântica de contagem e liberação.
  - O store consulta somente eventos da maior janela aplicável à política informada e preserva o isolamento por escopo e a decisão atômica sob concorrência.
  - A arquitetura descreve como cada escopo fornece sua política. Regenerar os artefatos `sqlc` se houver alteração nas queries.
- **Verificação** — Rodar a cobertura atual dos fluxos de autenticação e onboarding e testar janelas distintas, isolamento por escopo e cálculo de `Retry-After` com a nova política.

### 4. Entregar a consulta pública por dia

- **O que** — Implementar `GET /api/v1/public/establishments/{slug}/availability` com os parâmetros obrigatórios `service_id`, `professional_id` e `date`.
- **Motivação** — Entregar uma consulta verificável sem sessão que a página pública poderá consumir diretamente quando o fluxo de reserva for criado.
- **Onde** — `backend/openapi/openapi.yaml`, `backend/internal/availability/`, `backend/db/query/`, `backend/internal/auth/middleware.go`, `backend/internal/httpapi/handler.go`, `backend/cmd/api/main.go`, `backend/integration/` e documentação afetada.
- **Base documental** — `docs/product.md`, “Agenda e disponibilidade” e “Limites configuráveis”, `docs/architecture.md`, “Multi-tenancy e página pública”, e escopos 12, 13 e 22 de `docs/implementation-scope.md`.
- **Requisitos de entrega**
  - Permitir acesso anônimo somente ao `GET` na rota definida. Validar a data civil em `YYYY-MM-DD` e os IDs como UUIDs. Parâmetros ausentes ou inválidos retornam `400` no formato de erro da API antes de reservar cota, inclusive quando a cota estiver esgotada.
  - Após validar os parâmetros e antes de resolver o slug, aplicar uma janela móvel de um minuto por IP, compartilhada entre estabelecimentos nessa rota. Admitir até 60 consultas e retornar `429` com `Retry-After` em segundos inteiros positivos quando a cota estiver esgotada. Reutilizar a origem de IP configurada no servidor, chaves HMAC e armazenamento existente. Capturar o instante da decisão após adquirir o lock da chave e usá-lo para consultar a janela, calcular `Retry-After` e datar o evento. Uma vaga que abra durante a leitura dos eventos fica disponível para a próxima consulta. Cada consulta admitida consome cota mesmo que depois receba `404` ou `403`. Limitar a fila por instância e aplicar um prazo único de cinco segundos à espera e às operações no banco. Retornar `503 availability_busy` para fila cheia ou prazo esgotado.
  - Resolver o estabelecimento publicável pelo slug com `PublicEstablishmentResolver`. Exigir profissional, serviço e vínculo ativos no mesmo estabelecimento. Retornar o mesmo `404` para estabelecimento ausente ou não publicável e para par inelegível, incluindo IDs de outro estabelecimento. A inelegibilidade continua retornando `404` quando o trial também estiver expirado.
  - Para estabelecimento publicável e par elegível, usar `entitlements.Service` para exigir acesso ativo à agenda. Retornar `403` sem horários quando o direito estiver ausente ou expirado. Capturar o relógio após ler o trial e usar o mesmo instante para validar o direito e a janela de agendamento. Falhas internas seguem o tratamento de `5xx` da API. O perfil público informativo continua acessível após a expiração.
  - Ler publicação, elegibilidade do par, direito de agenda, fuso, limites, duração, jornada e bloqueios no mesmo snapshot. Se houver múltiplas consultas, vincular todos os stores envolvidos à mesma transação de leitura com snapshot estável. Restringir as consultas ao estabelecimento resolvido e, conforme o recurso, ao profissional ou serviço do pedido.
  - Derivar os dias locais da jornada e o intervalo de consulta de bloqueios dos inícios candidatos e de seus fins reais, incluindo as datas adicionais alcançadas em transições de fuso. Buscar apenas períodos pertinentes e bloqueios não cancelados que possam sobrepor esses intervalos, aproveitando os índices existentes.
  - Retornar `200` com `date`, `time_zone` e `slots` ordenados pelo instante de início. Serializar `starts_at` e `ends_at` em UTC no formato RFC 3339. Omitir candidatos cujos instantes não caibam nesse formato, preservando a duração integral dos demais. Retornar `slots: []` para data válida sem horários, inclusive fora da janela. Usar `Cache-Control: no-store` e omitir dados e motivos internos dos bloqueios.
  - Regenerar os artefatos Go, TypeScript e `sqlc` afetados. Atualizar `docs/product.md`, `docs/architecture.md`, `docs/operations.md` e os itens entregues em `docs/implementation-scope.md`. Desdobrar itens que combinem consulta e reserva para registrar a consulta concluída e manter pendentes persistência, conflito com `scheduled`, revalidação e dupla ocupação.
  - Registrar em `docs/operations.md` a gravação de um evento por consulta admitida, até 86.400 por IP ao dia. A rotina de retenção já prevista continua pendente e deve estar operante antes do uso contínuo em produção.
- **Verificação**
  - Testar por HTTP e PostgreSQL real o acesso anônimo, parâmetros inválidos, lista vazia, duração integral, bloqueios ativos e cancelados, limites no fuso local e ausência de dados internos. Com horizonte ausente, consultar `9999-12-31` em UTC e verificar que o retorno preserva os slots representáveis e omite o que terminaria no ano 10000.
  - Com relógio controlado, consultar o caso do serviço de 1.440 minutos em `America/New_York` da tarefa 1. Verificar que um bloqueio em `2027-03-15` que sobreponha o atendimento exclui o início de `2027-03-13`.
  - Verificar `404` uniforme para estabelecimento ausente ou não publicável e par inelegível, inclusive quando há expiração ou IDs de outro estabelecimento. Verificar `403` para par elegível sem acesso e `200` no perfil do mesmo estabelecimento.
  - Coordenar uma consulta com uma atualização concorrente de fuso seguida da criação do primeiro bloqueio. Verificar que a resposta combina dados de um único estado, sem misturar o fuso anterior com o bloqueio novo.
  - Enviar mais de 60 consultas do mesmo IP em lotes concorrentes dentro da capacidade da instância, distribuídas entre dois slugs, e comprovar exatamente 60 admissões na janela, inclusive com `404` e `403`. Verificar também `503` quando a fila lotar ou o prazo expirar. Verificar `429` com `Retry-After`, `400` para parâmetros inválidos mesmo com cota esgotada e nova admissão quando houver espaço na janela móvel. Verificar que a referência é capturada após a espera pelo lock da chave e preservada durante a leitura e a gravação dos eventos.
- **Dependências** — 1, 2 e 3.

## Verificação conjunta

Executar `make generate`, conferir o diff dos artefatos e rodar `make check` e `make build`. A suíte de integração aplica as migrations reais em PostgreSQL descartável via Testcontainers. Na revisão final, comparar OpenAPI, respostas HTTP, código gerado e os itens do MVP que a consulta efetivamente conclui.
