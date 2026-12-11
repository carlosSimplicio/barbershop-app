# Configuração de comissões

O proprietário configura uma comissão padrão por profissional e uma comissão específica por serviço, que prevalece sobre a padrão quando definida para o par.

Esta entrega cobre a configuração na API e em `/painel/profissionais`. A conclusão de atendimentos, o cálculo sobre o valor cobrado, os snapshots e a visão financeira pertencem às entregas seguintes da fase 7.

### 1. Persistir a configuração de comissão

- **O que** — Adicionar a regra padrão ao perfil do profissional e a regra opcional ao vínculo profissional-serviço em uma nova migration Goose.
- **Motivação** — Vincular cada regra ao recurso que a identifica e preservar a configuração ao desativar cadastros ou remover um vínculo.
- **Onde** — Nova migration em `backend/db/migrations/`, `backend/db/query/professionals.sql`, `backend/db/query/professional_services.sql` e artefatos `sqlc`.
- **Base documental** — `docs/architecture.md`, “Banco de dados” e “Serviços por profissional”; `docs/product.md`, “Financeiro”; decisões confirmadas sobre 0% inicial e recuperação da regra na reassociação.
- **Requisitos de entrega**
  - Profissionais existentes e novos começam com comissão padrão de 0%.
  - Vínculos existentes e novos começam sem comissão específica. Uma regra específica de 0% é distinta da ausência de regra.
  - Desativar ou reativar um cadastro preserva suas regras. Remover e reassociar um serviço conserva a regra específica no mesmo vínculo.
  - A migration preserva os relacionamentos existentes e suas referências compostas por estabelecimento. Alterar a configuração mantém também preços, duração, elegibilidade e o marcador de início operacional.
- **Verificação** — Aplicar a migration sobre dados existentes em PostgreSQL descartável e testar os defaults para registros novos e a preservação de uma regra após remover e reassociar o vínculo.

### 2. Validar a mesma regra nos dois níveis

- **O que** — Definir a representação e a validação de uma regra configurável, reutilizada nas duas escritas.
- **Motivação** — Manter as mesmas unidades e limites para a comissão padrão e a específica.
- **Onde** — Domínio previsto em `backend/internal/professionals/` e schema compartilhado em `backend/openapi/openapi.yaml`.
- **Base documental** — `docs/product.md`, “Financeiro”; `docs/architecture.md`, “API contract-first” e “Backend”; decisões confirmadas sobre precisão e limite da comissão fixa.
- **Requisitos de entrega**
  - `type: percentage` usa `rate_basis_points`, um inteiro de `0` a `10000`. `1250` representa 12,50%.
  - `type: fixed` usa `amount_cents`, um inteiro não negativo. O contrato limita a representação JSON ao maior inteiro seguro de JavaScript para preservar centavos entre PostgreSQL, Go e TypeScript.
  - O contrato recusa unidades incompatíveis, valores fracionários na unidade da API e entradas fora dos limites.
  - A configuração da regra fixa independe do preço atual do serviço. O limite sobre o valor efetivamente cobrado será aplicado quando houver um lançamento financeiro.
- **Verificação** — Testes unitários das unidades, dos limites, do zero explícito e de regras inválidas.

### 3. Consultar a comissão padrão

- **O que** — Entregar `GET /api/v1/professionals/{professional_id}/commission`.
- **Motivação** — Carregar a regra confirmada ao abrir a configuração sem alterar o contrato do cadastro de profissionais.
- **Onde** — OpenAPI, slice de profissionais, queries `sqlc` e composição em `backend/cmd/api/main.go` e `backend/internal/httpapi/handler.go`.
- **Base documental** — `docs/product.md`, “Cadastro, usuários e permissões” e “Financeiro”; `docs/architecture.md`, “API contract-first” e “Multi-tenancy e página pública”.
- **Requisitos de entrega**
  - Somente o proprietário consulta profissionais ativos ou inativos do próprio estabelecimento.
  - A consulta retorna a regra persistida e `can_write`, inclusive após a expiração do trial, com `Cache-Control: no-store`.
  - Profissional inexistente e identificador de outro estabelecimento recebem o mesmo `404`.
- **Verificação** — Integração HTTP para o padrão de 0%, perfil inativo, trial expirado e recusas por papel e tenant.
- **Dependências** — 1 e 2.

### 4. Gravar a comissão padrão

- **O que** — Entregar `PUT /api/v1/professionals/{professional_id}/commission`.
- **Motivação** — Permitir que o proprietário defina a regra usada quando o serviço não tem regra específica.
- **Onde** — OpenAPI, slice de profissionais, `backend/db/query/professionals.sql`, composição HTTP e `backend/internal/auth/middleware.go`.
- **Base documental** — `docs/product.md`, “Financeiro”; `docs/architecture.md`, “Campos opcionais e atualizações parciais” e “Autenticação”.
- **Requisitos de entrega**
  - A escrita exige proprietário do estabelecimento, sessão apta, origem confiável, CSRF e direito centralizado de escrita.
  - O campo `commission` exige uma regra completa. Para configurar zero, envie um valor zero explícito. Omissão e `null` recebem erro de validação.
  - O `200` retorna a configuração confirmada. Repetir a mesma regra conserva o estado persistido e a operação preserva nome, e-mail, credenciais e estado do profissional.
- **Verificação** — Integração HTTP para configurar percentual e valor fixo, consultar o resultado, repetir a solicitação e recusar escrita sem autorização, CSRF ou direito de escrita. Verificar que editar o nome continua independente da comissão.
- **Dependências** — 1, 2 e 3.

### 5. Consultar a comissão específica

- **O que** — Entregar `GET /api/v1/professionals/{professional_id}/services/{service_id}/commission`.
- **Motivação** — Permitir conferir a regra do serviço e distinguir uma regra de zero da herança da comissão padrão.
- **Onde** — OpenAPI, `backend/internal/professionals/offerings/`, `backend/db/query/professional_services.sql` e composição HTTP.
- **Base documental** — `docs/product.md`, “Agenda e disponibilidade” e “Financeiro”; `docs/architecture.md`, “Serviços por profissional”.
- **Requisitos de entrega**
  - Somente o proprietário consulta o par associado de seu estabelecimento, inclusive quando um cadastro estiver inativo, seguindo o escopo da gestão de serviços por profissional.
  - A resposta é `no-store` e retorna a regra específica ou `null`, a regra padrão vigente e `can_write`. As duas regras vêm do mesmo snapshot de leitura.
  - Par ausente, associação removida e recurso de outro estabelecimento recebem o mesmo `404`. A reassociação volta a expor a configuração preservada.
- **Verificação** — Integração HTTP para herança, zero explícito, mudança da regra padrão, par de outro tenant e leitura após remoção e reassociação.
- **Dependências** — 1 e 2.

### 6. Gravar ou limpar a comissão específica

- **O que** — Entregar `PUT /api/v1/professionals/{professional_id}/services/{service_id}/commission`.
- **Motivação** — Permitir substituir a regra padrão para um único serviço ou voltar a usá-la.
- **Onde** — OpenAPI, `backend/internal/professionals/offerings/`, `backend/db/query/professional_services.sql`, composição HTTP e `backend/internal/auth/middleware.go`.
- **Base documental** — `docs/product.md`, “Agenda e disponibilidade” e “Financeiro”; `docs/architecture.md`, “Campos opcionais e atualizações parciais” e “Serviços por profissional”.
- **Requisitos de entrega**
  - A escrita aplica os mesmos controles de sessão, proprietário, tenant, origem, CSRF e direito de escrita da regra padrão.
  - O campo `commission` é obrigatório. Um objeto define a regra, `null` volta à comissão padrão e campo omitido recebe erro.
  - A escrita é idempotente e serializa com a remoção e a reassociação no próprio vínculo. Um par já removido recebe `404`, sem criação ou reativação implícita.
  - O `200` retorna a configuração confirmada. O preço, a duração, a atividade do vínculo e a comissão padrão são preservados.
- **Verificação** — Integração HTTP para definir, repetir e limpar a regra específica, proteger a distinção entre zero e `null`, recusar um par não associado e verificar concorrência com remoção.
- **Dependências** — 1, 2 e 5.

### 7. Configurar a comissão padrão no painel

- **O que** — Adicionar a ação “Comissão padrão” ao editor de profissionais, com um formulário próprio.
- **Motivação** — Permitir configurar a regra sem gravar o rascunho do nome.
- **Onde** — `frontend/components/professionals/edit-professional-panel/`, `frontend/components/professionals/professionals-workspace/`, `frontend/lib/professionals/` e componentes existentes em `frontend/components/ui/`.
- **Base documental** — `docs/product.md`, “Cadastro, usuários e permissões” e “Administração do catálogo”; `docs/architecture.md`, “Ciclo das mutações”. Documentar o acesso e o contrato da comissão padrão em `docs/product.md` e `docs/architecture.md`. Concluir o item de comissão padrão da seção 9 de `docs/implementation-scope.md`.
- **Requisitos de entrega**
  - O formulário abre com a configuração persistida, permite escolher percentual ou fixo e apresenta unidades e limites em pt-BR. Usa conversão decimal exata para centésimos e centavos.
  - A modal usa `ModalActions` com “Cancelar” e “Salvar”. Fechar devolve o foco à ação de origem e preserva o rascunho do nome.
  - A leitura permanece acessível com trial expirado. A escrita exige direitos confirmados e fica bloqueada durante o envio. Uma recusa `read_only` atualiza o bloqueio de edição no painel.
  - Sucesso aplica apenas o valor confirmado pela API. Erro temporário preserva o rascunho e permite nova tentativa explícita. Trocar de identidade descarta os pedidos antigos e `401` retira os dados protegidos.
- **Verificação** — Vitest para carregamento, conversão de 12,50%, valor fixo, zero, leitura após expiração, falha recuperável e preservação do rascunho do editor principal.
- **Dependências** — 3 e 4.

### 8. Configurar a comissão por serviço no painel

- **O que** — Adicionar a configuração de comissão por item associado no painel de serviços do profissional, reutilizando os campos da comissão padrão.
- **Motivação** — Permitir escolher entre seguir a comissão padrão e definir uma regra para aquele serviço.
- **Onde** — `frontend/components/professionals/professional-services-panel/`, `frontend/components/professionals/professionals-workspace/`, `frontend/lib/professionals/` e componentes existentes em `frontend/components/ui/`.
- **Base documental** — `docs/product.md`, “Agenda e disponibilidade” e “Financeiro”; `docs/architecture.md`, “Serviços por profissional” e “Ciclo das mutações”. Documentar o fluxo e o contrato nesses arquivos. Na seção 9 de `docs/implementation-scope.md`, concluir o item de comissão específica. Na seção 17, concluir os itens de regra padrão, regra específica e faixa percentual. Dividir o item de valor fixo em validação do valor não negativo ao configurar e limite sobre o valor efetivamente cobrado no lançamento. Concluir o primeiro e manter o segundo pendente junto com cálculo, snapshot, histórico financeiro e exibição de comissões geradas.
- **Requisitos de entrega**
  - A ação abre para um serviço associado e mostra se a regra é própria ou segue a padrão. Escolher “Usar comissão padrão” envia `null` e uma regra de 0% continua aparecendo como específica.
  - O proprietário consegue consultar a regra em modo somente leitura. A modal coordena o envio com alterações de vínculo e paginação, preserva a regra editada em falha temporária e aplica sucesso apenas ao serviço solicitado. Uma recusa `read_only` propaga o bloqueio ao painel.
  - Fechar a modal devolve o foco à ação que a abriu e mantém a página atual de serviços e o rascunho do nome. Leituras e respostas obsoletas são descartadas após troca de serviço ou sessão.
- **Verificação** — Vitest para herança, precedência de 0%, limpar a regra, falha com nova tentativa, modo somente leitura, troca de seleção e retorno de foco.
- **Dependências** — 5, 6 e 7.

## Verificação conjunta

- Executar `make check` e `make build`, conforme `docs/operations.md`, “Testes e qualidade”.
- Conferir o diff em conjunto com o OpenAPI, os artefatos gerados, as migrations, os testes e os itens afetados do checklist. Verificar que as regras configuradas não aparecem em respostas públicas, logs ou URLs.
