# Assinatura mensal e anual com renovação automática

Concluir a Fase 9 do MVP para que o proprietário possa contratar uma assinatura simulada, acompanhar sua renovação automática e cancelar ou retomar a renovação pelo painel.

## Decisões confirmadas

- O mesmo conjunto de funcionalidades pode ser contratado por R$ 20,00 por mês ou R$ 200,00 por ano. O catálogo continua preparado para outros planos e adicionais.
- O gateway é simulado no MVP. A contratação é aprovada imediatamente, com indicação de simulação na interface e sem coleta de dados de pagamento.
- A renovação automática é habilitada na contratação e substitui a renovação manual descrita em `docs/product.md`, `docs/architecture.md` e `docs/implementation-scope.md`. O proprietário pode cancelar a próxima renovação e desfazer o cancelamento antes do vencimento. O período já pago continua válido até o fim. A troca de periodicidade durante uma assinatura ativa fica fora desta entrega.
- Falhas técnicas na renovação são repetidas automaticamente. Se o período vencer antes de uma aprovação, o estabelecimento entra em modo somente leitura até a aprovação. Recusa definitiva exige nova contratação pelo proprietário.
- Permanecem as regras documentadas de trial único de 14 dias, preservação de dados, congelamento da agenda enquanto o acesso estiver expirado e restauração dos direitos após reativação.

### 1. Consultar as opções do catálogo

- **O que** — Entregar `GET /api/v1/subscription-plans` e a migration com o catálogo e seus preços iniciais.
- **Motivação** — Fazer da versão persistida do preço a fonte dos valores exibidos e contratados.
- **Onde** — Nova migration em `backend/db/migrations`, queries e slice `backend/internal/subscriptions` previstos, `backend/openapi/openapi.yaml`, `backend/internal/httpapi/handler.go` e composição da API e da integração.
- **Base documental** — `docs/product.md` e `docs/architecture.md`, seções de assinatura. Atualizar os itens de catálogo e seed dos escopos 3 e 20 de `docs/implementation-scope.md` quando verificados.
- **Requisitos de entrega**
  - Seed versionado e idempotente com um plano, duas opções de periodicidade e preços exatos de 2.000 e 20.000 centavos em BRL.
  - Plano, periodicidade e versão de preço são conceitos distintos. Versões históricas continuam referenciáveis. A consulta retorna somente as opções vigentes e seus identificadores de preço.
  - Proprietário autenticado pode consultar inclusive com acesso expirado. A API responde com `Cache-Control: no-store` e recusa o papel de profissional.
- **Verificação** — Integração HTTP com migrations reais, conferindo preços, opções vigentes, acesso expirado e autorização.

### 2. Configurar e simular decisões de cobrança

- **O que** — Definir a interface de cobrança e o adaptador mockado. Ligar o adaptador à configuração explícita do backend.
- **Motivação** — Exercitar aprovação, falha transitória e recusa de renovação sem movimentar dinheiro.
- **Onde** — Slice previsto `backend/internal/subscriptions`, `backend/internal/config`, `backend/cmd/api/main.go`, `.env.example` e configuração local do Compose, conforme necessário.
- **Base documental** — `docs/architecture.md`, “Assinaturas da plataforma”, e `docs/operations.md`, “Configuração e segredos”. Documentar a habilitação local e marcar a interface e o mock no escopo 20 ao concluir.
- **Requisitos de entrega**
  - A contratação inicial no mock aprova imediatamente. Os outros resultados são simulados de forma determinística para verificar a renovação.
  - Cada solicitação de cobrança leva uma identidade estável de operação, reutilizada em tentativas do mesmo ciclo.
  - O mock só é habilitado explicitamente em ambiente autorizado. Configuração ausente ou inválida jamais o habilita implicitamente onde se exige um provedor real. Nenhum fluxo coleta dados de pagamento.
  - Logs estruturados identificam o modo simulado e registram resultados operacionais sem dados pessoais, valores financeiros ou segredos.
- **Verificação** — Testes unitários da configuração do adaptador, dos resultados que o domínio consome e da repetição com a mesma identidade de operação.

### 3. Preservar histórico e exclusividade dos períodos pagos

- **O que** — Criar a persistência de assinaturas, períodos aprovados e operações de cobrança.
- **Motivação** — Manter as condições originalmente contratadas e impedir duplicidade de assinatura ou período sob concorrência.
- **Onde** — Novas migrations e queries em `backend/db`, slice previsto `backend/internal/subscriptions` e `backend/integration`.
- **Base documental** — `docs/architecture.md`, “Assinaturas da plataforma”, e escopos 3 e 20 de `docs/implementation-scope.md`. Documentar schema, índices e reversão em `docs/architecture.md` e `docs/operations.md`.
- **Requisitos de entrega**
  - O banco vincula assinaturas, períodos e operações ao mesmo estabelecimento e preserva a versão, a periodicidade e o preço acordados. A estrutura prevê itens adicionais independentes para evolução futura.
  - Um estabelecimento tem no máximo uma assinatura em curso. Períodos aprovados de um mesmo estabelecimento não se sobrepõem. Cada ciclo gera no máximo um período aprovado.
  - Histórico distingue contratação, renovação, falhas e alterações da renovação automática, com autoria interna nas ações do proprietário. O trial existente continua armazenado separadamente.
  - A migration preserva os dados existentes e protege o histórico da assinatura contra uma reversão destrutiva.
- **Verificação** — Integração com PostgreSQL real para constraints de tenant e período, histórico após nova versão de preço e tentativa concorrente de duplicação.
- **Dependências** — 1.

### 4. Contratar ou recontratar pelo painel do proprietário

- **O que** — Entregar `POST /api/v1/subscriptions` para contratar uma opção vigente, inclusive depois de uma expiração ou recusa definitiva.
- **Motivação** — Dar início ao primeiro período pago com os termos confirmados pelo proprietário e recuperar o acesso após uma expiração.
- **Onde** — OpenAPI, slice de assinaturas, queries da etapa 3, roteamento e composição em `backend/internal/httpapi`, `backend/cmd/api` e `backend/integration`.
- **Base documental** — `docs/product.md`, “Planos, assinatura e trial”, e escopo 20 de `docs/implementation-scope.md`. Atualizar as regras de contratação e documentar o contrato entregue.
- **Requisitos de entrega**
  - A contratação exige proprietário, origem confiável e CSRF. O tenant vem do `Principal`. A operação continua disponível com acesso expirado.
  - A requisição escolhe a versão de preço do catálogo e usa uma chave de idempotência. O backend resolve o preço vigente e pede nova confirmação se a oferta ficou obsoleta. Repetir uma contratação confirmada devolve o resultado original, inclusive se o preço saiu do catálogo. A mesma chave com outro conteúdo recebe conflito.
  - A aprovação registra o período a partir da contratação, pelo prazo mensal ou anual escolhido, e habilita a renovação automática. O trial continua com seus limites originais.
  - Uma assinatura vigente ou ainda em renovação ativa impede nova contratação simultânea. O vínculo entre solicitação, aprovação e período é recuperável após falha, sem duplicar efeitos.
- **Verificação** — Integração HTTP para contratação mensal e anual, trial ativo, recontratação com acesso expirado, preço obsoleto, repetição após perda de resposta, concorrência, CSRF e autorização.
- **Dependências** — 1, 2 e 3.

### 5. Consultar o estado da assinatura e do trial

- **O que** — Entregar `GET /api/v1/subscription` com o estado comercial e as datas relevantes do próprio estabelecimento.
- **Motivação** — Permitir que a interface apresente as ações e os prazos autorizados pelo backend.
- **Onde** — OpenAPI, slice de assinaturas, consultas de trial e assinatura, roteamento e suíte de integração.
- **Base documental** — `docs/product.md`, “Planos, assinatura e trial”, e `docs/architecture.md`, “Assinaturas da plataforma”. Preservar o contrato existente de `GET /establishment`.
- **Requisitos de entrega**
  - A consulta é exclusiva do proprietário do tenant autenticado, inclusive em modo somente leitura, com `Cache-Control: no-store`.
  - Em um único snapshot, informa trial, período contratado, preço e periodicidade quando aplicáveis, próxima renovação ou fim do acesso e ações permitidas.
  - Distingue ausência de assinatura, período ativo, cancelamento programado, renovação pendente após vencimento, recusa definitiva e expiração. Nenhum estado pendente concede direito de escrita por si só.
- **Verificação** — Integração HTTP com relógio controlado, incluindo limites do período, cancelamento, falha, acesso expirado e isolamento entre dois estabelecimentos.
- **Dependências** — 3 para o contrato inicial. Cobrir todos os resultados ao integrar as etapas 6 e 7.

### 6. Cancelar ou retomar a renovação automática

- **O que** — Entregar `PUT /api/v1/subscriptions/{subscription_id}/auto-renewal` para registrar o estado desejado da renovação.
- **Motivação** — Dar controle ao proprietário sem alterar o período já pago.
- **Onde** — OpenAPI, slice de assinaturas, queries de alteração e integração HTTP.
- **Base documental** — Decisão confirmada sobre cancelamento e `docs/product.md`, “Planos, assinatura e trial”. Atualizar produto, arquitetura e o item de cancelamento no escopo 20.
- **Requisitos de entrega**
  - Apenas o proprietário do estabelecimento pode alterar a própria assinatura, com origem confiável e CSRF. IDs de outro tenant são tratados como ausentes.
  - Cancelar preserva o acesso até a expiração do período e impede futuras renovações. Quando houver retentativas após o vencimento, cancelar interrompe novas tentativas. Cancelamento preserva dados e não gera reembolso automático.
  - Retomar é permitido somente antes do vencimento. Uma repetição do mesmo estado é idempotente. Uma operação baseada em estado obsoleto não altera a renovação do período seguinte silenciosamente.
  - A alteração e o processamento da renovação usam a mesma proteção transacional. Uma tentativa vencida ou cancelada revalida a situação antes de gravar.
- **Verificação** — Integração HTTP para cancelamento, retomada antes e no vencimento, repetição, tenant estrangeiro e CSRF. Na etapa 7, testar cancelamento concorrente e interrupção das retentativas.
- **Dependências** — 3 e 4.

### 7. Processar renovações e retentativas sem tráfego HTTP

- **O que** — Adicionar à composição do backend uma rotina de renovação com fila persistida no PostgreSQL e processamento em lotes limitados.
- **Motivação** — Executar a renovação quando o período vence e retomar trabalho pendente após reinício.
- **Onde** — Slice previsto `backend/internal/subscriptions`, `backend/db/query`, `backend/cmd/api/main.go`, configuração, testes de integração e `docs/operations.md`.
- **Base documental** — Decisão confirmada sobre renovação automática, falhas e acesso expirado. Substituir a regra manual em `docs/product.md`, `docs/architecture.md` e na Fase 9 e escopo 20 de `docs/implementation-scope.md`. Documentar execução, sinais de atraso e recuperação em `docs/operations.md`.
- **Requisitos de entrega**
  - A rotina seleciona assinaturas elegíveis a partir do vencimento, via consulta indexada, e usa o preço e a periodicidade contratados. O cálculo usa meses ou anos de calendário, com datas válidas no fim de meses e em anos bissextos. Os períodos são persistidos como instantes.
  - Cada ciclo tem uma identidade persistida comum a novas tentativas. Instâncias concorrentes e reinícios mantêm no máximo uma aprovação e um período por ciclo. O cancelamento confirmado antes da renovação impede a cobrança simulada seguinte.
  - Falha técnica grava a próxima tentativa com intervalo crescente e teto para o intervalo. Recusa definitiva encerra as tentativas daquele contrato e deixa disponível uma nova contratação.
  - O período começa no vencimento anterior se a renovação for aprovada naquele instante. Se o acesso vencer sem confirmação, aprovação posterior inicia o novo período na reativação e preserva o intervalo expirado.
  - A rotina inicia com o backend quando habilitada, encerra junto com o processo e registra resultados agregados e atraso, sem dados sensíveis. Não há endpoint público para executá-la.
- **Verificação** — Testes unitários de calendário, transições e retentativas com relógio controlado. Integração com PostgreSQL para concorrência entre executores, reinício com tentativa pendente, aprovação após falha, recusa definitiva e cancelamento antes ou durante uma tentativa. Conferir inicialização e encerramento no Compose local.
- **Dependências** — 2, 3, 4 e 6.

### 8. Conceder escrita e agenda por acesso ativo

- **O que** — Estender `entitlements.Service` para resolver trial e períodos pagos e manter a decisão central nas rotas internas e públicas.
- **Motivação** — Liberar as ações de uma assinatura válida e preservar o acesso somente leitura quando o direito expirar.
- **Onde** — `backend/internal/entitlements`, `backend/db/query/entitlements.sql`, consumidores em `backend/internal/appointments` e `backend/internal/availability`, demais mutações autenticadas, documentação e descrições de direitos no OpenAPI.
- **Base documental** — `docs/product.md`, regras de expiração e congelamento, e `docs/architecture.md`, política central. Atualizar os itens correspondentes dos escopos 6, 20 e 26.
- **Requisitos de entrega**
  - Trial ou período pago autoriza escrita e agenda do início inclusivo ao fim exclusivo, no tenant consultado e mediante as permissões da operação. Erro de infraestrutura permanece distinto de acesso expirado.
  - A leitura dos direitos preserva o snapshot e o relógio das transações existentes. Nenhuma rota infere acesso pela data do trial, pelo nome do plano ou pela mera existência da assinatura.
  - Com acesso expirado, autenticação, consultas permitidas, gestão da assinatura e consulta pública por telefone permanecem disponíveis. A página informativa continua publicada quando elegível. A agenda bloqueia novas reservas e alterações de reservas existentes, preservando estados e dados.
  - A reativação devolve os direitos do plano sem reescrever reservas ou histórico. Textos do painel e erros do OpenAPI passam a refletir o acesso efetivo.
- **Verificação** — Adaptar `entitlements/service_test.go` para limites e falhas. Integração HTTP para os dois papéis, tenant estrangeiro, trial sobreposto, assinatura válida, expirada e reativada. Cobrir `can_write`, página pública, consulta por telefone e mutações de agenda de cliente e painel, incluindo revalidação após lock onde já exigida.
- **Dependências** — 3 e 4. Verificar o ciclo completo após 7.

### 9. Exibir a situação e os preços no painel

- **O que** — Criar `/painel/assinatura` e a entrada “Assinatura” na navegação do proprietário.
- **Motivação** — Mostrar o valor de cada opção, a situação do acesso e a data relevante para a próxima ação.
- **Onde** — `frontend/app/(session)/painel`, `frontend/components/session/owner-panel-shell`, `frontend/components/ui` e módulos de assinatura previstos em `frontend/components` e `frontend/lib`.
- **Base documental** — `docs/product.md`, “Planos, assinatura e trial”, e `docs/architecture.md`, sessão e consumo de API. Documentar os estados entregues e atualizar a parte correspondente das telas no escopo 20.
- **Requisitos de entrega**
  - `SessionGuard` restringe a página ao proprietário. Navegação, carregamento, consulta vazia, falha recuperável e acesso expirado têm estados acessíveis.
  - A tela apresenta as opções em BRL, as datas em `pt-BR` no fuso do estabelecimento e a indicação de cobrança simulada. Mostra a data da próxima renovação ou a data final do acesso, de acordo com a resposta do backend.
  - Consultas usam cliente tipado, descartam respostas obsoletas e retiram o conteúdo protegido em `401`. A página usa o design system e atualiza sua referência React se introduzir um componente ou estado visual.
- **Verificação** — Vitest para papéis, escolha de periodicidade, situação do trial, estados de assinatura, falha transitória, `401` e troca de identidade. Conferência por teclado e em tela estreita.
- **Dependências** — 1 e 5.

### 10. Confirmar contratação e gerir a renovação pela interface

- **O que** — Conectar os controles de contratação, recontratação, cancelamento e retomada às operações da API.
- **Motivação** — Permitir que o proprietário confirme o valor, a periodicidade e o efeito de cada ação antes de enviar.
- **Onde** — Página e módulos da etapa 9, `frontend/lib/api/use-mutation-request`, `Modal`, `ModalActions` e `Button` em `frontend/components/ui`.
- **Base documental** — Decisões confirmadas e padrões de mutação de `docs/architecture.md`. Atualizar `docs/product.md`, `docs/architecture.md` e o item de telas do escopo 20 com o fluxo entregue.
- **Requisitos de entrega**
  - A confirmação de contratação exibe preço, período, renovação automática e modo simulado. Na recusa definitiva, a interface oferece nova contratação. Durante falha técnica, indica que o sistema tentará novamente.
  - A confirmação de cancelamento informa a data final do acesso. A retomada aparece somente enquanto autorizada pela API. A página oferece contratação mesmo quando o restante do painel está em modo somente leitura.
  - Envios usam CSRF e `useMutationRequest`. Nova tentativa explícita de contratação conserva a chave da operação. Erros temporários liberam os controles e uma oferta obsoleta exige nova confirmação dos termos. A interface só exibe alterações confirmadas pela API.
  - Modais usam `ModalActions`, botões compactos à direita e botão secundário para desistir. As ações preservam o foco e apresentam feedback acessível.
- **Verificação** — Vitest para contratação mensal e anual, renovação pendente, recontratação, cancelar e retomar, perda de resposta, oferta obsoleta, focos e bloqueio de envio duplicado.
- **Dependências** — 4, 6, 7, 8 e 9.

### 11. Sinalizar reservas que passaram durante a expiração

- **O que** — Estender `GET /api/v1/appointments/alerts` e a modal de alertas da Agenda do proprietário com o motivo de acesso expirado.
- **Motivação** — Permitir que o proprietário resolva manualmente os agendamentos que já passaram e ainda estão marcados após recuperar o acesso.
- **Onde** — `backend/db/query/appointment_alerts.sql`, `backend/internal/appointments/operational_alerts.go`, OpenAPI, `backend/integration/operational_agenda_alerts_test.go` e `frontend/components/appointments/agenda-workspace/agenda-alerts.tsx`.
- **Base documental** — `docs/product.md`, reativação da assinatura, e `docs/architecture.md`, alertas de agenda e acesso. Atualizar o item de alertas após reativação da Fase 9 e do escopo 20.
- **Requisitos de entrega**
  - Depois da reativação, listar somente reservas do próprio estabelecimento que seguem `scheduled` e cujo horário de início caiu em um intervalo sem trial nem período pago ativo.
  - O alerta usa histórico persistido e não altera estado da reserva. A reserva sai da lista ao ser resolvida. Alertas de inatividade mantêm seu comportamento.
  - A lista mantém paginação, ordenação determinística, fuso local e ação “Abrir dia”. A consulta limita o trabalho no banco ao recorte e aos estados relevantes.
- **Verificação** — Integração HTTP para gaps entre períodos, sobreposição com trial, limites de expiração e reativação, paginação, tenant estrangeiro e reserva já resolvida. Vitest para identificação do motivo, abertura da Agenda e preservação dos alertas existentes.
- **Dependências** — 7 e 8.

## Verificação conjunta

- Atualizar o OpenAPI antes de cada alteração de contrato e regenerar os artefatos afetados com `make generate`. Rodar `make check`, `make build` e `make compose-config`.
- Validar no ambiente local com gateway simulado o trajeto de trial, contratação mensal e anual, renovação automática, falha temporária e definitiva, cancelamento e retomada, expiração e reativação com alertas. Conferir que o painel e a agenda pública acompanham a mesma decisão de acesso.
- Revisar o diff contra produto, arquitetura, operação, contrato e testes. Marcar no checklist apenas os itens entregues e verificados, mantendo trabalho futuro e integração real identificados como pendentes.
