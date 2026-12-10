# Produto e regras de negócio

## Visão e públicos

O produto atende estabelecimentos de beleza e cuidados pessoais. Seus públicos são:

- Clientes finais, que usam a página pública do estabelecimento sem criar conta.
- Proprietários, que administram o estabelecimento.
- Profissionais, que operam a própria agenda.

O fluxo público permite escolher profissional, serviço, dia e horário. O painel permite administrar agenda, serviços, profissionais, faturamento, despesas e comissões.

## Cadastro, usuários e permissões

- O próprio proprietário realiza um cadastro público e cria sua conta e seu estabelecimento.
- A criação da conta, do estabelecimento e do vínculo como proprietário deve ser atômica.
- Não existe aprovação manual da plataforma, mas o proprietário precisa confirmar seu e-mail.
- O proprietário escolhe o slug público durante o cadastro do estabelecimento.
- O slug não pode ser alterado depois da criação no MVP.
- Slugs não podem colidir com rotas da plataforma: `admin`, `api`, `assets`, `cadastro`, `confirmar-email`, `design-system`, `login`, `painel`, `recuperar-senha`, `redefinir-senha` e `testes`. Cadastros legados com esses valores são preservados, mas não podem publicar a página canônica até uma resolução operacional explícita.
- O cadastro pode ser concluído sem plano ou assinatura ativa, permitindo o início de um período de avaliação.
- O cadastro inicial recebe nome do estabelecimento, slug, fuso IANA, e-mail e senha. Ele cria atomicamente estabelecimento, proprietário, credencial e solicitação de confirmação, mas não inicia o trial.
- E-mail já cadastrado e slug indisponível são apresentados como conflitos específicos dos respectivos campos. Uma indisponibilidade no envio da confirmação depois da persistência não desfaz o cadastro.
- O proprietário pode solicitar uma nova confirmação informando o e-mail. A resposta não revela se a conta existe, já foi confirmada ou recebeu um novo token; quando aplicável, o token anterior é invalidado antes do novo envio.
- A API aceita solicitação de recuperação de senha apenas para proprietário ativo com e-mail confirmado. A resposta `202` não revela a elegibilidade; cada novo pedido invalida o link anterior, e o link expira em 1 hora. Com token válido, a API exige senha diferente da atual, troca a credencial, revoga todas as sessões anteriores e não cria outra sessão. O login oferece acesso a `/recuperar-senha`, onde o proprietário solicita o link com resposta genérica. Em `/redefinir-senha`, a interface remove o token da URL, permite definir a nova senha e orienta voltar ao login após o sucesso, sem autenticação automática.
- A confirmação recebe o token somente no corpo, recusa de forma indistinguível tokens inexistentes, expirados, substituídos ou usados e, quando válida, confirma a conta e autentica automaticamente o proprietário.
- Antes da confirmação, o estabelecimento persistido não possui trial e o proprietário ainda não possui sessão. Depois da confirmação, a sessão autenticada pode consultar somente seu próprio estabelecimento, com identificador, nome, slug, fuso IANA e situação básica do trial; a resposta admite `trial: null` para estabelecimentos sem o benefício e, quando ele existe, informa `active` ou `expired` e seus limites exatos em UTC. A área temporária `/testes` mostra nome, slug, fuso e situação do trial; a ação fica indisponível enquanto o profissional precisa trocar a senha temporária.
- A interface de cadastro detecta o fuso do dispositivo quando ele corresponde a uma das quatro opções brasileiras; caso contrário, usa `America/Sao_Paulo` como fallback. Cadastro e configurações oferecem os mesmos quatro fusos com nomes em português, e o backend valida e persiste o identificador IANA selecionado. Após o cadastro, a interface orienta a conferir o e-mail sem apresentar o trial como iniciado e permite solicitar novo link para o mesmo endereço, com resposta genérica. A página `/confirmar-email` remove o token do fragmento da URL antes da verificação, envia-o somente no corpo e informa links inválidos ou expirados; quando a API confirma a conta, sincroniza a sessão e segue para `/painel`. `/login` atende proprietários e profissionais e oferece reenvio quando falta confirmação. Login, confirmação e acesso ao painel por proprietário já autenticado usam `/painel` como entrada: sem logo, a interface direciona para Configurações; com logo, para Profissionais. Falhas temporárias ao consultar as configurações permitem tentar novamente sem declarar a sessão ausente. A ausência de logo não bloqueia o acesso direto a Profissionais. Profissionais seguem para `/testes`. O painel do proprietário permite abrir `/testes` pela navegação; essa área mantém a consulta da sessão e do estabelecimento, a troca de senha temporária quando exigida e o encerramento da sessão. Durante a troca obrigatória, a consulta do estabelecimento permanece indisponível até a sessão refletir a troca.

- O proprietário pode cadastrar um profissional do próprio estabelecimento com nome obrigatório de até 120 caracteres, e-mail globalmente único e senha temporária. O cadastro cria usuário, credencial e perfil atomicamente; o profissional pode entrar com a senha temporária, mas precisa trocá-la antes de acessar recursos de domínio. O proprietário também pode listar e consultar individualmente os profissionais ativos e inativos do próprio estabelecimento, com paginação na lista, mesmo depois da expiração do trial. A consulta individual retorna apenas ID, nome, e-mail e estado ativo. A API permite editar somente o nome de ativos e inativos: até 120 pontos de código, sem NUL e com remoção de espaços nas extremidades; e-mail, identidade, estado e credenciais são preservados. A edição exige acesso gravável. `/painel/profissionais` é exclusivo do proprietário e oferece o formulário de cadastro e uma lista com nome, e-mail e estado ativo, carregamento, vazio, erro e paginação. O formulário valida campos por conveniência, envia CSRF, não exibe mensagens brutas do servidor, limpa a senha temporária após o sucesso e orienta compartilhá-la por canal seguro; essa senha não pode ser recuperada. A ação “Editar” consulta o cadastro ativo ou inativo, mantém o e-mail somente para leitura e permite alterar apenas o nome; cancelar não grava e devolve o foco. O nome compartilha limites e validação com o cadastro. Escritas ficam bloqueadas enquanto os direitos da lista estão pendentes, falham ou indicam leitura; `read_only` recebido também bloqueia os demais formulários. A lista recebe apenas registros confirmados, sem o rascunho. Falhas da edição conservam o nome editado, exibem erro e permitem nova tentativa explícita sem consulta de confirmação. Com trial expirado, a consulta continua disponível, mas cadastro, edição, desativação e reativação são bloqueados com explicação.

## Planos, assinatura e trial

- Planos, cobrança de assinatura do estabelecimento e períodos de avaliação fazem parte do produto.
- Não confunda a assinatura paga pelo estabelecimento com pagamentos de clientes pelos serviços realizados.
- O proprietário pode criar conta e estabelecimento sem contratar imediatamente um plano.
- O trial dura 14 dias e oferece acesso completo às funcionalidades disponíveis.
- O trial começa quando o proprietário confirma o e-mail e ativa a conta; o tempo entre cadastro e confirmação não consome o período.
- Cada proprietário e estabelecimento tem direito a um único trial. Cancelar, expirar, renovar ou recriar a assinatura não reinicia o benefício.
- A confirmação válida cria o trial no intervalo exato de 14 períodos de 24 horas a partir do instante da confirmação; a confirmação, o consumo do token, o trial e a sessão são persistidos atomicamente.
- O MVP oferece um único plano pago com todas as funcionalidades atuais.
- O plano inicial custa R$ 20,00 por mês.
- O catálogo inicial é criado por seed versionado; não existe perfil ou painel de administrador da plataforma no MVP.
- A arquitetura deve permitir futuramente múltiplos planos, diferentes períodos de cobrança, como mensal e semestral, e adicionais cobrados junto à assinatura, como uma ferramenta de IA.
- O gateway real ainda não foi escolhido; a primeira versão usa cobrança mockada, sem movimentar dinheiro.
- No fluxo mockado, o proprietário escolhe “Assinar plano” e a cobrança é aprovada imediatamente, ativando a assinatura mensal sem solicitar dados de pagamento.
- O mock não renova automaticamente. O proprietário precisa escolher “Renovar” a cada período mensal.
- Se a renovação ocorrer durante um período ativo, acrescente um mês ao fim vigente; se ocorrer após expiração, inicie um novo período na reativação.
- O proprietário pode cancelar a assinatura; o acesso permanece ativo até o fim do período já contratado e nenhuma nova renovação ocorre depois.
- O cancelamento não remove dados, não encerra o acesso imediatamente e não gera reembolso automático.
- Quando trial ou assinatura expirar, preserve todos os dados e coloque o painel em modo somente leitura.
- Com acesso expirado, permita autenticação, consulta dos dados e assinatura/renovação, mas bloqueie demais alterações.
- A página pública pode continuar identificando o estabelecimento, mas não oferece nem aceita novos agendamentos até a reativação.
- Preserve agendamentos futuros criados antes da expiração. A consulta pública por telefone continua disponível para agendamentos futuros em estabelecimentos publicáveis.
- Enquanto o acesso estiver expirado, esses agendamentos ficam congelados e não podem ser cancelados, reagendados, concluídos ou alterados por cliente, profissional ou proprietário.
- Ao reativar a assinatura, restaure o acesso normal aos agendamentos preservados.
- Agendamentos cuja data passou durante a expiração continuam como `scheduled`; não aplique transição automática.
- Após a reativação, alerte o proprietário sobre esses registros para resolução manual como concluído, `no_show` ou cancelado.
- Proprietários e profissionais entram com e-mail e senha. Senhas têm de 8 a 32 pontos de código e recusam espaços, controles e caracteres invisíveis de formatação ou ignoráveis por padrão, incluindo `U+FEFF` e `U+200B`, sem remover ou normalizar o valor informado. A regra vale para cadastro, login, senha temporária, troca obrigatória e recuperação; acentos combinantes normais e símbolos visíveis continuam permitidos.
- Cada usuário pertence a exatamente um estabelecimento; garanta essa cardinalidade também no banco.
- O proprietário administra apenas seu estabelecimento e pode cadastrar e administrar serviços e profissionais.
- O profissional acessa somente a própria agenda e pode corrigir apenas o nome de clientes relacionados aos seus agendamentos; não pode alterar telefones.
- O proprietário acessa e administra o financeiro completo do estabelecimento.
- O profissional possui uma visão financeira somente leitura restrita aos próprios atendimentos e comissões.
- O profissional não acessa despesas, faturamento geral nem informações financeiras de outros profissionais.
- Toda autorização é aplicada no backend. Ocultar ações na interface não substitui controle de acesso.

## Clientes

- Clientes não criam conta. O agendamento público exige somente nome e telefone.
- Não solicite e-mail, documento, endereço, observações ou outros dados pessoais no MVP.
- O telefone não é verificado por SMS, WhatsApp ou código temporário.
- Dentro de um estabelecimento, o telefone normalizado identifica um cliente e reúne seu histórico.
- A persistência de clientes aceita telefone brasileiro fixo ou celular com DDD e usa a forma canônica com `+55`. Ao localizar ou criar um cadastro, o backend exige nome com conteúdo após retirar os espaços das extremidades e rejeita o caractere nulo.
- Garanta unicidade por `(establishment_id, normalized_phone)`, nunca pelo telefone globalmente.
- O mesmo telefone pode representar clientes independentes em estabelecimentos diferentes.
- Alterar o nome não pode quebrar ou duplicar o histórico.
- Somente o proprietário pode alterar o telefone de um cliente. O profissional pode alterar apenas o nome e somente quando possuir agendamento relacionado ao cliente.
- Ao alterar um telefone, preserve o mesmo cliente e seu histórico. Se o novo telefone normalizado já pertencer a outro cliente do estabelecimento, rejeite a alteração; não mescle históricos automaticamente no MVP.
- Em novo agendamento público, se o telefone já identificar um cliente, vincule o agendamento ao cadastro existente e não sobrescreva seu nome com o valor recebido.
- Não revele no fluxo público se o nome informado diverge do cadastro; correções de nome ocorrem somente no painel autorizado.
- Para reencontrar seus agendamentos, o cliente preenche o telefone em “Meus agendamentos” na página pública do estabelecimento e aciona “Consultar”. A seção continua disponível quando o catálogo está vazio, com agenda indisponível ou em falha temporária.
- A API pública consulta somente agendamentos `scheduled` daquele cliente no estabelecimento, com início estritamente posterior ao horário do servidor. Retorna o fuso IANA e, por agendamento, apenas identificador, nomes do serviço e do profissional e início em UTC. As páginas têm até 20 itens em ordem de início e identificador. Telefones sem cadastro e cadastros sem próximos agendamentos retornam a mesma lista vazia.
- Não exponha ao cliente, por telefone, atendimentos concluídos, cancelados, `no_show` ou horários já passados; esse histórico permanece no painel autenticado.
- A consulta limita cada IP a 10 buscas por minuto e 60 por hora entre estabelecimentos e cada telefone a cinco buscas em 15 minutos no mesmo estabelecimento. Cada página carregada conta como busca, inclusive quando o resultado é vazio; voltar a uma página já exibida na mesma consulta não gera nova busca.
- Risco aceito no MVP: como a consulta não tem verificação, quem conhece o telefone e o estabelecimento pode esgotar a cota daquele telefone e impedir a consulta do cliente por até 15 minutos. A cota por telefone continua necessária para limitar buscas do mesmo cadastro a partir de muitos IPs. Cancelamento e reagendamento têm cotas independentes somente por IP. No reagendamento, a leitura das opções e a confirmação compartilham uma cota de 10 tentativas por minuto e 60 por hora entre estabelecimentos. A consulta de horários do reagendamento tem cota própria de 60 consultas por minuto por IP, para que escolher datas, serviços e profissionais não consuma as tentativas de confirmação.
- Não há fluxo automatizado de exclusão ou anonimização no MVP. Não remova dados pessoais de forma improvisada.

## Localização

- O produto atende inicialmente o Brasil, com interface e mensagens em `pt-BR` e moeda `BRL`.
- Formate moeda apenas na apresentação e represente valores com tipo exato, nunca ponto flutuante binário.
- Cada estabelecimento possui fuso horário IANA configurável. Use `America/Sao_Paulo` como padrão e ofereça no cadastro e no painel quatro opções brasileiras: Horário de Brasília, Horário da Amazônia, Horário do Acre e Horário de Fernando de Noronha. A API continua validando o identificador IANA recebido.
- Permita alterar o fuso somente até o primeiro agendamento, bloqueio ou lançamento financeiro. A primeira criação de bloqueio já fixa o fuso na mesma transação. Formulários preenchidos com um fuso anterior exigem atualização antes do envio.
- Interprete jornadas, bloqueios e datas no fuso do estabelecimento.
- Persista instantes concretos de forma inequívoca e converta-os ao exibir ou calcular disponibilidade.
- Normalize telefones brasileiros de maneira consistente, mantendo código do país e DDD quando disponíveis.

## Agenda e disponibilidade

- Cada agendamento possui exatamente um serviço e um profissional.
- O proprietário define explicitamente quais serviços cada profissional oferece; um profissional não oferece automaticamente todos os serviços do estabelecimento. Serviços e profissionais recém-criados não adquirem vínculos automaticamente.
- A API e o painel consultam, por profissional do próprio estabelecimento, o catálogo paginado com serviços ativos e inativos e um indicador de associação independente da atividade do serviço. Profissionais inativos também podem ser consultados. Vínculo ausente ou inativo aparece como não associado; sem trial ativo, a leitura permanece disponível e a escrita fica bloqueada.
- O proprietário com direito de escrita pode associar ou remover um serviço por vez, inclusive para profissional e serviço inativos. Cada operação é idempotente: repetir o estado não altera datas, remover vínculo ausente não cria registro e reassociar reutiliza a identidade preservada. Nome, credenciais, estado dos cadastros, preço e duração não mudam. A consulta pública de disponibilidade exige profissional, serviço e vínculo ativos. Essa elegibilidade também se aplica à criação pública de agendamentos.
- No painel, “Serviços” dentro da edição abre uma modal própria com nome do profissional, catálogo paginado, preço BRL, duração e estados de atividade e associação. A modal explica que vínculo com cadastro inativo não habilita novos agendamentos. Fechar ou Escape afeta somente a modal superior, preserva o nome em edição e retorna o foco a “Serviços”; ações de estado e gestão de serviços são mutuamente exclusivas.
- “Associar” e “Remover” salvam imediatamente um único vínculo, sem confirmação adicional nem salvar o nome editado. Direitos confirmados na lista principal e na modal são necessários para escrever; uma recusa `read_only` bloqueia os demais formulários. Durante envio, outros envios, paginação, atualização e fechamento ficam bloqueados. Somente resposta válida correspondente ao serviço e estado solicitado atualiza o item e anuncia sucesso, sem GET adicional obrigatório nem atualização otimista.
- Erros de rede, `5xx` ou respostas fora do contrato mostram mensagem local segura e liberam os controles. “Tentar novamente” repete manualmente o mesmo estado desejado; não há repetição automática, consulta de confirmação ou afirmação de rollback. Ausência de recurso, sessão e acesso recusado recebem tratamento local. Alterações anteriores confirmadas permanecem salvas ao fechar a modal.
- Exiba e aceite novos agendamentos somente para pares ativos de profissional e serviço pertencentes ao mesmo estabelecimento.
- `GET /api/v1/public/establishments/{slug}/booking-options` oferece sem sessão o catálogo selecionável de um estabelecimento publicável com direito ativo à agenda. Cada serviço ativo com pelo menos um profissional elegível inclui identificador, nome, preço em centavos, duração em minutos e os identificadores e nomes dos profissionais elegíveis. A resposta informa o fuso do estabelecimento e retorna uma lista vazia quando faltam pares ativos. Com acesso expirado, o catálogo recebe `403 schedule_unavailable` e o perfil informativo continua acessível.
- A associação determina elegibilidade, mas não redefine preço ou duração do serviço. A eventual comissão específica continua configurada separadamente para o par profissional-serviço.
- Preço e duração pertencem ao serviço e são iguais para todos os profissionais associados; não crie sobrescritas por profissional no MVP.
- Cada profissional possui jornada semanal recorrente própria, editável por ele ou pelo proprietário.
- A API já permite ao proprietário consultar a jornada de profissionais ativos e inativos do próprio estabelecimento. O profissional consulta somente a própria jornada depois da troca obrigatória de senha, quando exigida. A consulta permanece disponível após a expiração do trial e informa o fuso do estabelecimento e o direito de escrita.
- A API salva a semana inteira com direito de escrita para os mesmos papéis e profissionais da consulta. Profissionais novos e existentes começam com jornada vazia. Enviar uma semana vazia limpa os períodos. A última gravação aceita prevalece. Reenviar os mesmos períodos preserva os registros e confirma a semana com o fuso vigente no momento da gravação. Se a semana for inválida ou a gravação aguardar até o acesso expirar, a API recusa a alteração e preserva a semana anterior.
- A jornada aceita vários períodos por dia, como `08:00–12:00` e `13:00–18:00`, com precisão de minuto, início anterior ao fim e sem sobreposição. Períodos adjacentes são válidos. Para trabalhar após a meia-noite, use `24:00` no fim do primeiro período e `00:00` no início de outro no dia seguinte. Alterar a jornada preserva o fuso e não inicia os dados operacionais do estabelecimento.
- Em Profissionais, “Jornada” dentro da edição abre a semana de um profissional ativo ou inativo. A modal preserva o nome em rascunho e devolve o foco a “Jornada” ao fechar. Jornada, Serviços e mudança de estado são acionados um por vez. Durante o salvamento, o fechamento e as operações concorrentes ficam bloqueados. Sem acesso ativo, a modal continua consultável, e uma recusa de escrita por expiração coloca o painel em modo somente leitura.
- Em `/testes`, “Minha jornada” fica disponível ao profissional autenticado depois de concluída a troca obrigatória de senha, quando exigida. Em `/painel/minha-jornada`, ele consulta e configura a própria semana no mesmo editor usado pelo proprietário. O acesso direto aplica as mesmas regras de papel e senha. Com o trial expirado, os horários continuam consultáveis em modo somente leitura.
- O editor exibe até 20 períodos por página em cada dia e preserva as alterações ao navegar entre páginas. Adicionar um período leva o foco ao novo horário de início. Quando um campo impede o salvamento, o editor abre a página correspondente e move o foco para ele. “Salvar” fica disponível quando há alterações ou uma tentativa anterior terminou sem confirmação.
- A API permite que o proprietário consulte e crie bloqueios de profissionais ativos e inativos do próprio estabelecimento. Profissionais consultam e criam apenas os próprios bloqueios após eventual troca obrigatória de senha. Após a expiração do trial, a leitura continua disponível e a criação fica bloqueada.
- Bloqueios começam a partir do instante atual e terminam depois do início, com precisão de minuto no fuso do estabelecimento. Podem cobrir dias inteiros ou vários dias, sobrepor outros bloqueios e cair fora da jornada. O motivo interno opcional aceita até 250 pontos de código Unicode depois de remover espaços nas extremidades. A repetição da mesma operação preserva o bloqueio confirmado.
- Ao criar um bloqueio sobre reservas `scheduled`, a API informa quantas serão afetadas antes de gravar. O responsável decide se mantém todas ou cancela todas. Cancelar exige justificativa interna, mesmo para reservas já iniciadas. Se o conjunto de reservas mudar antes da confirmação, a API pede nova decisão com a contagem atual. Se nenhuma reserva continuar afetada, a confirmação grava o bloqueio sem cancelamentos. O bloqueio impede novas reservas sobrepostas nas duas escolhas.
- Editar um bloqueio aplica a mesma decisão ao intervalo resultante. Outra edição invalida a confirmação anterior mesmo se nenhuma reserva continuar afetada. Se as reservas deixarem de ser afetadas e o bloqueio mantiver a mesma versão, a edição pode ser confirmada sem cancelamentos. A confirmação efetiva grava a revisão e os cancelamentos juntos. Repetir a confirmação preserva o registro da edição e dos cancelamentos aplicados.
- Em Profissionais e em Minha jornada, a confirmação mostra a quantidade de agendamentos afetados e oferece “Manter todas” e “Cancelar todas”. “Voltar” preserva o formulário e devolve o foco a “Salvar”. Uma falha temporária mantém o rascunho e a justificativa. Se o impacto mudar e ainda houver reservas afetadas, a interface mostra o impacto atualizado e aguarda outra decisão. Se outra edição invalidar a confirmação e nenhuma reserva continuar afetada, o painel mostra os horários e o motivo atuais para revisão e preserva os campos editados no rascunho.
- A API permite editar início, fim e motivo de bloqueios futuros. Em andamento, permite alterar o fim para um instante futuro e o motivo, preservando o início. Bloqueios encerrados e cancelados permanecem disponíveis para consulta. Cada edição efetiva preserva os valores anterior e novo e registra autor e instante.
- A API permite cancelar bloqueios vigentes e futuros com os mesmos direitos da edição. O cancelamento registra autor e instante, move o bloqueio para o histórico e preserva horários, motivo e revisões. Bloqueios encerrados ficam disponíveis para consulta. Repetir um cancelamento preserva o primeiro registro.
- Em Profissionais, “Bloqueios” na edição abre uma modal do profissional selecionado, preserva o rascunho cadastral e devolve o foco ao acionador. Em “Minha jornada”, o profissional consulta a própria lista. As duas entradas mostram vigentes e futuros ou histórico em páginas, com horários no fuso do estabelecimento, deslocamento GMT em cada horário e motivo interno quando presente. Após expiração do trial, a consulta indica modo somente leitura.
- Em ambas as entradas, “Novo bloqueio” abre um formulário com datas independentes para início e fim, precisão de minuto e motivo opcional com o limite indicado. Uma falha preserva o rascunho e permite repetir a mesma tentativa. Se o bloqueio já tiver sido salvo, a repetição confirma o mesmo registro, com eventuais edições mais recentes. Se o horário de início tiver passado, o formulário indica o campo **Início** e orienta a escolher um horário futuro. Uma recusa por expiração coloca também as ações coordenadas da tela em modo somente leitura.
- Em ambas as entradas, “Editar” abre o mesmo formulário com horários e motivo preenchidos. Antes do início, os dois horários podem ser ajustados. Quando o bloqueio começa, o início passa a ser somente para leitura. Se a API confirmar a transição durante a edição, o formulário mostra o início registrado e preserva o fim e o motivo em rascunho para revisão. O histórico permanece disponível para consulta.
- Para um bloqueio vigente ou futuro, “Cancelar” abre uma confirmação com o intervalo e os deslocamentos GMT, que distinguem horários repetidos. Fechar a confirmação devolve o foco à ação. Após confirmar, o item sai da lista e fica disponível no histórico. Se a página ficar vazia, a lista volta à anterior, quando houver. Uma falha temporária conserva o item e permite tentar novamente ou fechar. Se a API informar que o bloqueio está disponível somente para consulta durante a edição ou confirmação, o painel desabilita o envio, permite fechar a modal e atualiza a lista. A consulta pública de horários desconta os bloqueios que ainda não foram cancelados.
- Serviço exige nome não vazio após remover espaços nas extremidades, com até 120 pontos de código Unicode e sem caractere nulo (`U+0000`); nomes repetidos são permitidos no mesmo estabelecimento.
- Cada serviço possui preço obrigatório de R$ 0,00 a R$ 99.999,99, com até duas casas decimais, representado em centavos inteiros; aceite zero para serviços gratuitos.
- O proprietário define a duração do serviço entre 1 e 1.440 minutos inteiros, sem exigir múltiplos de 15; quando vazia, use 30 minutos.
- Ofereça inícios em intervalos de 15 minutos. Não existe buffer antes ou depois do serviço no MVP.
- Some a duração integral do serviço em minutos decorridos ao instante de início. A jornada deve cobrir do início inclusive ao fim exclusivo, com períodos adjacentes compondo a cobertura inclusive à meia-noite. Qualquer pausa invalida o início. Ignore inícios locais inexistentes e avalie separadamente cada ocorrência de um horário repetido, considerando a jornada em todo o intervalo decorrido.
- A API oferece consulta anônima por `GET /api/v1/public/establishments/{slug}/availability`, com `service_id`, `professional_id` e `date` obrigatórios. A data é civil no fuso do estabelecimento. A resposta informa a data, o fuso e os intervalos disponíveis em UTC, ordenados pelo início. Uma data válida sem horários retorna uma lista vazia. Quando a fila da consulta estiver cheia ou o prazo esgotar, a API retorna `503` e orienta a tentar novamente.
- A consulta exige publicação, elegibilidade do par e direito ativo à agenda. Estabelecimento ausente ou não publicável e par inelegível recebem o mesmo `404`. Um par elegível em estabelecimento publicável sem direito ativo recebe `403`. A validação do direito e a janela de agendamento usam o instante capturado após a leitura do trial. O perfil informativo permanece disponível após expiração.
- A consulta aplica jornada, duração e limites do cliente e desconta bloqueios não cancelados e agendamentos `scheduled` do profissional no estabelecimento. Motivos e dados internos dos bloqueios e reservas são privados. O banco protege a ocupação das reservas. A página pública oferece a seleção de horários.
- Uma sobreposição total ou parcial com agendamento ou bloqueio torna o intervalo indisponível. Intervalos que apenas se tocam nas extremidades são permitidos.
- Permita que o mesmo cliente mantenha agendamentos `scheduled` sobrepostos, inclusive com profissionais diferentes. Não trate telefone ou cliente como recurso exclusivo de agenda.
- A sobreposição permitida não elimina proteção contra submissões duplicadas: operações de criação devem ser idempotentes para não gerar cópias acidentais da mesma solicitação.
- A API confirma reservas públicas por `POST /api/v1/public/establishments/{slug}/appointments`, com origem confiável e sem sessão. O cliente informa nome e telefone no corpo JSON, junto com o serviço, o profissional, o fuso, o início e os termos exibidos. Se preço ou duração mudou, a API informa os termos vigentes e se o horário ainda comporta o atendimento. Se o horário ficou indisponível, o cliente escolhe outro. As recusas preservam os cadastros e o marcador operacional.
- Uma chave aleatória por estabelecimento permite recuperar a confirmação após falha de rede. A repetição com os mesmos dados devolve a reserva confirmada, sujeita à publicação e ao direito à agenda. Se a reserva tiver sido cancelada depois da confirmação, a repetição informa que ela não está mais ativa e o cliente escolhe um novo horário. A confirmação preserva a privacidade dos dados do cliente e do cadastro anterior. A API aceita até 10 tentativas válidas por minuto por IP, compartilhadas entre estabelecimentos, incluindo replays e recusas de domínio.
- Valide novamente no backend ao criar ou reagendar e impeça condições de corrida e dupla ocupação do profissional.
- Copie para o agendamento o preço e a duração do serviço no momento da criação.
- Alterar preço ou duração no catálogo mantém os valores e intervalos já registrados.
- Cancelar ou reagendar mantendo o serviço preserva os snapshots de preço e duração. Quando o cliente, o proprietário ou o profissional troca o serviço ao reagendar, a reserva usa o preço e a duração vigentes do novo serviço após a confirmação dos termos. O histórico guarda os valores anteriores.

### Administração do catálogo

- As listas de Serviços e Profissionais sempre exibem a paginação após uma consulta bem-sucedida, inclusive quando vazias ou com uma única página. Mostram o número da página e os botões “Anterior” e “Próxima”, desabilitando os sentidos sem página disponível. A área de itens tem altura limitada e rolagem interna nas duas listas; título, atualização e paginação ficam fora dessa área, e listas curtas ocupam somente o espaço necessário. Atualizar usa botão compacto com ícone de recarga junto ao título da lista; editar usa um lápis em cada item, com identificação acessível e dica ao passar o mouse.
- Todas as modais do painel seguem o design system: ações com botões compactos e largura natural, textos curtos quando possível, sempre na mesma linha e alinhadas à direita, inclusive nos cadastros e nas confirmações. Cancelar usa botão secundário com fundo branco, texto escuro e borda, nos temas claro e escuro.
- O lápis de cada item abre a edição em modal nas páginas de Serviços e Profissionais. As ações de ativar/desativar serviço e desativar/reativar profissional ficam somente nessa modal, no topo à direita e alinhadas ao estado atual, antes dos campos de edição. Os botões de edição usam os rótulos “Salvar” e “Cancelar” e ficam lado a lado, alinhados à direita na mesma linha do rodapé. Os botões da confirmação usam os rótulos “Confirmar”, “Cancelar” e, após concluir, “Fechar”. A confirmação abre uma segunda modal sobre a edição; a reativação solicita a senha temporária nessa confirmação. O editor permanece aberto e preserva o rascunho. Durante envio, fechamento fica bloqueado. Depois de erro, é possível cancelar a confirmação, fechar a modal ou tentar novamente. Fechar ou cancelar a confirmação retorna ao editor sem gravar; × e Escape atuam somente na modal de confirmação enquanto ela estiver aberta. Ao sair, o foco retorna ao lápis de origem.
- Nos painéis de Serviços e Profissionais, o cadastro abre em modal pelo botão `+` no canto superior direito, alinhado ao título da seção. A ação fica indisponível sem direito de escrita confirmado. Fechar por `×` ou Escape preserva o rascunho apenas em memória; sair do fluxo ou trocar de identidade o descarta. Durante envio, o fechamento fica bloqueado. Após sucesso, a modal mantém a confirmação e a senha temporária do profissional é limpa. Erros exibem mensagem local, preservam o rascunho e permitem nova tentativa explícita, inclusive depois de fechar e reabrir, sem conferir a lista.

- O proprietário pode cadastrar, listar, consultar, editar, ativar e desativar serviços do próprio estabelecimento pela API e em `/painel/servicos`. O cadastro cria serviço ativo; a associação a profissionais é explícita e sua API e gestão no painel estão entregues no slice próprio, sem sobrescritas de preço ou duração.
- A listagem paginada inclui ativos e inativos, nome, preço em BRL, duração e estado, com carregamento, vazio, erro e nova tentativa. Com acesso expirado, mantém a consulta e informa modo somente leitura, bloqueando alterações.
- Os formulários de cadastro e edição apresentam antecipadamente nome obrigatório com até 120 caracteres, preço de R$ 0,00 a R$ 99.999,99 com até duas casas decimais e duração de 1 a 1.440 minutos. O cadastro valida campos por conveniência, usa 30 minutos quando a duração estiver vazia e impede envio simultâneo. Após confirmação, atualiza a lista; falha na recarga não desfaz o sucesso. Falhas de cadastro exibem erro e liberam nova tentativa explícita, sem conferir a lista.
- A edição carrega o registro persistido, inclusive inativo, e envia apenas campos alterados. Omitidos permanecem inalterados; limpar duração aplica 30 minutos. Cancelar não grava. Erros preservam os campos editados e permitem nova tentativa explícita. Respostas bem-sucedidas de mudança de estado preservam alterações do usuário e atualizam os demais campos com os valores retornados. Toda consulta individual confirmada pelo editor também atualiza o registro na lista com os dados persistidos, sem publicar o rascunho.
- Ativar ou desativar parte da modal de edição e abre uma modal de confirmação identificando o serviço, com opção de cancelar. A ação preserva o catálogo e o histórico e só apresenta sucesso após confirmação. A lista e o editor aberto refletem diretamente o estado retornado, sem nova consulta. Falhas exibem erro e permitem cancelar, fechar ou tentar novamente. Durante um envio, a interface impede outros envios e mudanças da lista.
- A contagem prévia e os alertas de desativação de serviços e profissionais serão entregues na agenda operacional, conforme “Serviços e profissionais inativos”.

### Limites configuráveis

O proprietário pode configurar por estabelecimento:

- Antecedência mínima, em minutos, para o cliente agendar.
- Horizonte máximo, em dias, para o cliente agendar.
- Prazo mínimo, em minutos, antes do atendimento para o cliente cancelar ou reagendar.

As três configurações são opcionais e aplicam-se apenas ao cliente. O início deve ser igual ou posterior ao instante atual mais a antecedência em minutos decorridos. Antecedência ausente ou zero mantém a exigência de um início igual ou posterior ao instante atual. Um horizonte de N dias permite inícios até o fim da data local de hoje mais N dias, no fuso do estabelecimento. Um dia permite até o fim de amanhã. Horizonte ausente deixa as datas futuras sem limite de produto. O prazo mínimo para cancelar ou reagendar vale nos fluxos correspondentes. Proprietários e profissionais podem ajustar a agenda a qualquer momento, respeitando jornada, bloqueios e conflitos.

O proprietário pode atualizar esses limites e os dados opcionais do perfil por `PATCH /api/v1/establishment/settings`. Os campos omitidos permanecem inalterados, `null` limpa dados opcionais e uma lista de links vazia remove os links. O backend aplica a janela de início na disponibilidade, na criação e no reagendamento públicos. As APIs de cancelamento e reagendamento aplicam o prazo em minutos decorridos e aceitam a antecedência mínima exata enquanto o agendamento for futuro. Com prazo ausente ou zero, o cliente pode alterar a reserva até antes do início.

## Estado e alteração de agendamentos

- A Agenda em `/painel/agenda` e sua API em `GET /api/v1/appointments` listam os agendamentos dos quatro estados pelo dia civil de início. A tela abre em hoje no fuso do estabelecimento, permite escolher outra data e mostra o deslocamento junto dos horários. O proprietário acessa a Agenda pela navegação do painel, pode consultar todos ou filtrar por profissional, inclusive inativo. O profissional acessa a Agenda pela área de sessão em `/testes` e consulta somente os próprios agendamentos depois de concluir eventual troca obrigatória de senha. Quando o acesso expira, a consulta exibe o aviso de modo somente leitura.
- A API da Agenda oferece combinações de profissional, serviço e vínculo ativos para a equipe, com os termos vigentes do serviço. O profissional consulta apenas suas próprias ofertas. As reservas continuam na lista diária quando sua combinação sai das opções.
- A consulta interna de horários oferece destinos a partir do instante atual e respeita a jornada, bloqueios e outras reservas do profissional. Os limites do cliente valem apenas na página pública. A equipe pode consultar um novo horário para uma reserva ainda `scheduled` mesmo depois de seu início. Na consulta para reagendamento, o mesmo serviço conserva os termos registrados e outro serviço usa o preço e a duração vigentes.
- A API da Agenda cria agendamentos internos para o próprio profissional ou, no caso do proprietário, para qualquer profissional elegível do estabelecimento. A reserva exige nome e telefone, reaproveita um cliente existente sem alterar seu nome e confirma os termos vigentes. Se os termos mudarem, a API informa os novos termos para confirmação. A mesma tentativa autorizada recupera a reserva gravada.
- Pela API interna, o proprietário pode mudar data, horário, profissional e serviço. O profissional pode mudar data, horário e serviço nas próprias reservas. A operação mantém o mesmo agendamento, aceita origem `scheduled` mesmo depois do início e exige destino a partir do instante atual, com profissional, serviço e vínculo ativos. Uma falha preserva a reserva original. Cada mudança confirmada registra o usuário autor e os horários e termos anteriores e novos.
- “Novo agendamento” abre um formulário na Agenda para selecionar serviço, profissional quando aplicável, data e horário. O formulário mostra o preço, a duração e o fuso antes de confirmar. Falha temporária preserva o rascunho e permite repetir a mesma tentativa. Termos alterados são exibidos para nova confirmação. Se as opções ou o fuso mudarem, a modal recarrega as opções e mantém nome e telefone. A confirmação apresenta a data e o horário atuais da reserva retornada, inclusive quando ela mudou desde a primeira tentativa. A lista usa a reserva retornada quando ela pertence ao dia e ao filtro exibidos.
- Estados válidos: `scheduled`, `completed`, `canceled` e `no_show`, apresentados em português na interface.
- Não crie outros estados nem transições automáticas sem decisão de produto.
- Proprietário, profissional e cliente podem cancelar ou reagendar dentro do próprio escopo.
- O cancelamento feito pelo cliente não solicita motivo. Cancelamentos feitos por proprietário ou profissional exigem justificativa interna e registram autor e data.
- No cancelamento por bloqueio, somente o proprietário do estabelecimento ou o profissional responsável pode cancelar. Reservas que ainda estejam `scheduled` e sobreponham o bloqueio entram na decisão, inclusive quando já iniciadas. O histórico registra o bloqueio, a justificativa e os estados anterior e novo, preservando intervalo, cliente e valores originais.
- O cliente só pode cancelar ou reagendar um agendamento `scheduled` antes de seu horário de início, considerando o fuso do estabelecimento.
- Os limites configuráveis podem restringir ainda mais essa janela, mas nunca permitir ao cliente alterar um agendamento já iniciado ou passado.
- O profissional pode marcar seus próprios agendamentos como `completed` ou `no_show`.
- O proprietário pode marcar como `completed` ou `no_show` qualquer agendamento do estabelecimento.
- Depois que um agendamento entrar em `completed`, `canceled` ou `no_show`, clientes e profissionais não podem reverter nem trocar seu estado.
- Somente o proprietário pode corrigir um estado final. Exija justificativa e preserve autor, data, estado anterior e novo no histórico de auditoria.
- Uma correção para `completed` aplica as mesmas exigências de pagamento e gera receita e comissão na mesma transação. Uma correção que retire `completed` reverte esses efeitos como correção interna, sem representar reembolso.
- Só permita corrigir um estado final de volta para `scheduled` se o horário ainda for futuro e a disponibilidade for revalidada sem conflito.
- Ao concluir um atendimento com valor maior que zero, exija uma única forma de pagamento e gere receita e comissão de forma atômica usando o valor registrado no agendamento.
- Quando o valor final for zero, não exija forma de pagamento e registre receita e comissão como zero.
- O profissional pode concluir o próprio atendimento e informar a forma de pagamento, mas não pode alterar o valor cobrado.
- Somente o proprietário pode ajustar o valor do atendimento, antes ou depois da conclusão.
- Marcar `no_show` não gera receita nem comissão.
- Depois da conclusão, somente o proprietário pode corrigir valor cobrado ou forma de pagamento.
- Preserve um histórico auditável com autor, data, valores anteriores e valores novos; não sobrescreva silenciosamente o registro original.
- Exija uma justificativa textual para toda correção pós-conclusão e armazene-a no histórico de auditoria.
- Ao corrigir o valor, recalcule a comissão usando o tipo e a regra de comissão registrados na conclusão, não a configuração vigente no momento da correção.
- Reagendamento repete todas as validações da criação.
- Reagendamento altera o mesmo agendamento de forma atômica e preserva no histórico autor, data, horário anterior e novo.
- Se a validação ou reserva do novo horário falhar, mantenha o horário original sem qualquer alteração.
- Cancelamento preserva o registro; não faça exclusão física.
- O cliente não passa por login, OTP, SMS ou WhatsApp para cancelar ou reagendar no MVP.
- A API pública cancela com o telefone do cliente, o ID e a versão da reserva exibida na consulta do mesmo estabelecimento. A agenda deve estar ativa. Se a reserva foi reagendada desde a consulta, o cancelamento é recusado e o cliente deve conferir a versão atual. Risco aceito no MVP: quem conhece o telefone e o estabelecimento pode localizar a reserva pela consulta pública e cancelá-la.
- Um cancelamento público preserva a reserva, seus horários, preço e duração, registra o cliente e o instante no histórico e libera seu intervalo quando as demais regras de disponibilidade permitirem. Uma repetição com os mesmos dados confirma a operação já gravada enquanto a agenda estiver ativa, inclusive depois do início previsto.
- A API de reagendamento público autoriza o cliente pelo telefone e ID da reserva no mesmo estabelecimento e exige agenda ativa. O cliente pode escolher outro serviço, profissional, data e horário. Quem conhece o telefone e o estabelecimento pode localizar o ID pela consulta pública. O mesmo modelo de acesso sem conta vale para reagendar.
- O reagendamento mantém o ID, o cliente e o estado da reserva e registra os horários, profissionais, serviços e termos anteriores e novos. Se os termos exibidos mudarem antes da gravação, o backend informa os valores vigentes e se o horário ainda está disponível, para nova confirmação. Repetir a mesma tentativa recupera a última revisão confirmada enquanto ela for a atual, a reserva continuar `scheduled` e a agenda estiver ativa. Uma versão obsoleta recebe uma recusa que orienta o cliente a consultar novamente.
- Em “Meus agendamentos”, a ação “Reagendar” abre a reserva consultada e oferece as opções para mudar serviço, profissional, data e horário. Antes de confirmar, o cliente vê o destino com o fuso do estabelecimento, o preço e a duração aplicáveis. Após uma confirmação da API, a interface mostra a nova reserva e permite uma nova consulta pelo telefone.

## Serviços e profissionais inativos

- Quando houver histórico, desative profissionais e serviços em vez de excluí-los.
- A API permite ao proprietário com acesso gravável desativar profissionais do próprio estabelecimento. A transição preserva perfil, e-mail e hash, incrementa a versão da credencial e revoga imediatamente todas as sessões em uma transação, impedindo novos logins. Repetir a desativação de um inativo retorna seu registro sem novos efeitos. O painel oferece confirmação de desativação identificando o profissional e avisando que suas sessões serão encerradas. Cancelar não grava; sucesso atualiza lista e editor sem excluir o cadastro. Falhas exibem erro e permitem cancelar, fechar ou tentar novamente explicitamente, sem consulta de confirmação ou repetição automática. A API de reativação recebe senha temporária válida, inclusive igual ao valor anterior, mas gera novo hash com salt próprio, incrementa versão e revoga sessões anteriores atomicamente. A reativação exige nova troca pelo profissional após login restrito; tentar reativar ativo retorna conflito sem alterar credencial ou sessões. O painel oferece reativação somente para inativo, com confirmação e senha temporária pelas mesmas regras do cadastro, sem exigir diferença da anterior. Sucesso confirmado atualiza lista e editor e limpa a senha; cancelar ou sair do formulário também a remove. Conflito não anuncia sucesso da credencial. Após erro de rede ou `5xx`, a senha permanece apenas em memória para nova tentativa explícita e é descartada ao cancelar ou sair. Nenhuma consulta de confirmação ou reativação é executada automaticamente.
- Itens inativos ficam fora de novos agendamentos públicos e permanecem disponíveis em consultas históricas. Reservas futuras já agendadas continuam na consulta pública por telefone mesmo quando o serviço, o profissional ou o vínculo está inativo.
- Desativar ou reativar serviço/profissional preserva os vínculos já configurados. A configuração de vínculos permanece permitida para cadastros inativos, mas não os ativa nem habilita novos agendamentos enquanto qualquer cadastro estiver inativo.
- Ao remover uma associação entre profissional e serviço, impeça somente novos agendamentos para esse par e preserve agendamentos existentes.
- Preserve referências e snapshots necessários para interpretar agenda e financeiro antigos.
- Na agenda operacional, informe antes de desativar quantos agendamentos futuros serão afetados e exiba o alerta interno correspondente. A API do catálogo já permite ativar e desativar serviços. A entrega de agendamento público mostra a contagem de impacto na criação e edição de bloqueios.
- Agendamentos futuros continuam válidos; não os cancele automaticamente.
- Exiba um alerta interno ao proprietário para tratamento manual, sem notificação externa.
- Não use exclusão em cascata que remova agendamentos, atendimentos, comissões ou lançamentos.

## Financeiro

- Use regime de caixa no MVP.
- Somente o proprietário pode administrar lançamentos e consultar a visão financeira geral.
- A visão do profissional exibe apenas seus atendimentos, valores e comissões e não permite alterar lançamentos financeiros.
- O fechamento do próprio atendimento pelo profissional não é edição financeira direta: ele registra a forma de pagamento e gera receita e comissão como parte do caso de uso de conclusão, sem permissão para alterar o valor.
- Faturamento considera apenas atendimentos concluídos. Agendamentos marcados, cancelados e `no_show` não entram.
- Reconheça a receita quando o atendimento for concluído e seu pagamento registrado.
- Permita registrar atendimento sem agendamento para encaixe ou chegada espontânea.
- Esse registro contém exatamente um serviço e, no mínimo, profissional, valor e data; entra como concluído. Exija forma de pagamento somente quando o valor for maior que zero.
- Não exija nome nem telefone do cliente em atendimentos sem agendamento; permita registrá-los sem cliente identificado.
- O proprietário pode registrar esse atendimento para qualquer profissional do estabelecimento; o profissional pode registrá-lo somente para si próprio.
- O atendimento sem agendamento exige uma associação ativa entre o profissional e o serviço; o proprietário deve criá-la antes do lançamento quando ela não existir.
- Quando o profissional registrar o próprio atendimento, use o preço atual do serviço e não permita que ele altere o valor. Ajustes de valor continuam exclusivos do proprietário.
- O proprietário pode informar a data e hora atual ou passada do atendimento; o profissional só pode registrar atendimentos ocorridos no dia atual do estabelecimento.
- Rejeite datas futuras. Persista separadamente quando o atendimento ocorreu e quando e por quem o lançamento foi criado.
- Somente o proprietário pode anular um atendimento concluído ou sem agendamento registrado por engano.
- A anulação exige justificativa e preserva autor, data e dados originais para auditoria; não exclua nem sobrescreva o registro.
- Receita e comissão anuladas deixam de compor os indicadores financeiros.
- A anulação financeira não adiciona outro estado ao agendamento: mantenha os quatro estados definidos e represente a reversão com metadados próprios do atendimento ou lançamento.
- Trate a anulação somente como correção interna de lançamento. Ela não processa nem registra reembolso, estorno ou devolução de dinheiro ao cliente no MVP.
- Registre despesas separadamente das receitas.
- Estados de despesa: `planned`, `paid` e `canceled`, traduzidos na interface.
- Permita cadastrar uma despesa prevista com data atual ou futura. Despesas `planned` não compõem os totais financeiros.
- Para uma despesa já quitada, permita a criação direta como `paid`, desde que a data real do pagamento seja atual ou passada.
- Uma despesa com data futura deve ser criada como `planned` e nunca como `paid`.
- A chegada da data prevista não altera o estado automaticamente. Somente o proprietário pode marcar a despesa como `paid` e informar a data real do pagamento.
- Destaque no painel como atrasada toda despesa ainda `planned` cuja data prevista já passou no fuso do estabelecimento. Esse alerta é calculado e não cria outro estado.
- Não envie notificação externa sobre o atraso no MVP.
- A data real de pagamento não pode estar no futuro. Reconheça a despesa somente nessa data e apenas enquanto estiver `paid`.
- Somente o proprietário pode criar ou editar despesas.
- Ao editar uma despesa, exija justificativa e preserve autor, data, valores anteriores e novos no histórico de auditoria.
- Não sobrescreva silenciosamente lançamentos de despesas já contabilizados.
- O proprietário pode cancelar uma despesa lançada por engano, mas não excluí-la fisicamente.
- Cancelamento exige justificativa e registra autor e data; a despesa cancelada permanece no histórico e deixa de compor os totais financeiros.
- Cada despesa é lançada individualmente no MVP; não gere recorrências automaticamente.
- Ofereça categorias padrão de despesas definidas pelo sistema.
- Categorias padrão iniciais: `rent` (aluguel), `water` (água), `electricity` (energia), `internet_phone` (internet/telefone), `supplies` (materiais e insumos), `maintenance` (manutenção), `marketing`, `taxes_fees` (impostos e taxas) e `other` (outros).
- Permita que o proprietário crie categorias personalizadas restritas ao próprio estabelecimento.
- Categorias padrão não podem ser renomeadas ou excluídas pelo estabelecimento.
- Categorias personalizadas já usadas em lançamentos devem ser desativadas, não excluídas, preservando o histórico.
- Categorias inativas não aparecem em novos lançamentos, mas continuam visíveis nos registros anteriores.
- Cada despesa exige descrição, categoria, valor e data prevista. A data de pagamento é obrigatória somente ao marcá-la como `paid`; não registre forma de pagamento para despesas no MVP.
- Formas de recebimento dos atendimentos: `pix`, `card` e `cash`, traduzidas na interface.
- Cada atendimento com valor maior que zero possui exatamente uma forma de pagamento; não divida um recebimento entre múltiplas formas no MVP. Atendimentos gratuitos não possuem forma de pagamento.
- A forma de pagamento é informada somente após o atendimento.
- O sistema apenas registra a forma usada: não processa nem confirma pagamentos e não integra gateways.
- Nunca colete número, código de segurança ou outros dados de cartão.
- O proprietário define comissão padrão por profissional, percentual sobre o valor cobrado ou valor fixo.
- Pode existir uma comissão específica por profissional e serviço; ela prevalece sobre a padrão.
- No MVP, calcule e apresente as comissões geradas, mas não controle pagamento, liquidação, fechamento de período ou saldo devedor ao profissional.
- Comissão percentual deve ficar entre 0% e 100%; comissão fixa não pode ser negativa nem superar o valor cobrado pelo atendimento.
- Calcule a comissão percentual sobre o valor efetivamente cobrado e arredonde para o centavo mais próximo, usando metade para cima em caso de empate.
- Preserve valor, preço e regra de comissão aplicados na conclusão. Mudanças futuras não alteram o histórico.

### Indicadores financeiros

- Exiba faturamento bruto: soma das receitas válidas de atendimentos concluídos no período.
- Exiba total de comissões: soma das comissões válidas geradas no período.
- Exiba despesas: soma das despesas pagas e não canceladas no período.
- Exiba resultado líquido: faturamento bruto menos comissões e despesas.
- Exiba quantidade de atendimentos concluídos.
- Exiba ticket médio: faturamento bruto dividido pela quantidade de atendimentos concluídos; quando não houver atendimentos, apresente zero sem dividir por zero.
- Permita filtrar por período, profissional, serviço e forma de pagamento, inclusive combinando filtros.
- Aplique limites de período conforme o fuso horário do estabelecimento e use as mesmas regras de cálculo em cards, tabelas e exportações futuras.
- Na visão do profissional, restrinja os indicadores aos próprios atendimentos e comissões e não exponha despesas nem o resultado geral.

## Experiência de uso

- A home deslogada da plataforma apresenta sua proposta de valor em português e oferece caminhos para cadastro e login. O formulário de cadastro, o estado de confirmação pendente, o login, a solicitação de recuperação e a redefinição de senha por link estão disponíveis. Depois da confirmação ou login, o proprietário passa por `/painel`, que consulta as configurações e encaminha para Configurações se o logo estiver ausente ou para Profissionais se estiver presente; falhas de consulta oferecem nova tentativa. O profissional, inclusive com senha temporária pendente de troca, chega a `/testes`. O painel permite cadastrar profissionais com nome, e-mail e senha temporária, consultar e editar nome, desativar com perda de acesso e reativar inativos com senha temporária. Mostra a lista paginada do estabelecimento com carregamento, estado vazio e erro. Quando o cadastro é bem-sucedido, a lista é atualizada e a senha é removida do formulário; quando o trial expirou, a interface explica que a consulta permanece disponível e as alterações são bloqueadas. A navegação do painel mantém `/testes` acessível ao proprietário para diagnóstico de sessão e estabelecimento, troca de senha temporária quando exigida e encerramento da sessão.
- A navegação do painel permite ao proprietário alternar entre Profissionais, Configurações (`/painel/configuracoes`) e a área temporária de testes. A página de configurações permite consultar e editar o perfil público e os limites opcionais de agenda. O slug é somente leitura; o fuso pode ser alterado somente quando a API indicar que continua editável. Campos opcionais e limites podem ser limpos, representando ausência de restrição. Se o salvamento for confirmado mas a consulta posterior falhar, a interface mantém o sucesso, informa a falha de atualização e permite continuar editando ou enviando logo. Uma falha no PATCH apenas exibe erro, preserva os campos e libera nova tentativa explícita, sem consulta de confirmação. O proprietário seleciona o logo, vê uma pré-visualização temporária e pode limpar a seleção antes do envio sem remover o logo publicado; também pode enviar ou substituir a imagem. A pré-visualização ocupa o lugar do logo atual enquanto há uma seleção. Após sucesso, a seleção e as URLs `blob:` são limpas. Em recusas `4xx`, a seleção e sua URL `blob:` são limpas, inclusive no primeiro upload sem logo anterior; o logo publicado reaparece quando existir; é necessário selecionar o arquivo novamente para tentar outra vez. Para `5xx`, respostas fora do contrato ou falha de rede, a página apenas exibe erro, preserva a seleção e permite tentar novamente explicitamente, sem consultar configurações. A página oferece o endereço público quando a API confirma a publicação ou quando um upload confirmado conclui os requisitos com nome e slug sem conflito. Após a expiração do trial, as configurações continuam consultáveis, inclusive o logo atual, mas não editáveis. Conflitos de slug legado são sinalizados e exigem resolução operacional explícita; o sistema não renomeia o slug automaticamente.
- A página pública sempre exibe nome e logo do estabelecimento; ambos são obrigatórios.
- Descrição de até 500 caracteres, endereço de até 500 caracteres, telefone de contato brasileiro normalizado e até cinco links de redes sociais são opcionais e aparecem somente quando preenchidos.
- O proprietário pode cadastrar até cinco links das redes Instagram, Facebook, X, YouTube, TikTok e LinkedIn. A rede define o rótulo e um prefixo HTTPS fixo, que não pode ser removido ao preencher o perfil; o sufixo informa o usuário ou endereço do perfil. Links existentes com domínio ou caminho incompatível com o prefixo do editor, como páginas empresariais do LinkedIn e links curtos do YouTube, são preservados como legados até substituição ou remoção explícita, sem reconstruir seu destino.
- Cada URL continua sujeita à validação do backend: HTTPS, sem credenciais e com até 2.048 caracteres.
- Descrição, endereço e rótulos de links são apresentados como texto simples; a interface não interpreta HTML fornecido pelo proprietário.
- Na página pública, “Agendar horário” permite escolher serviço, profissional elegível, data e horário. A seleção exibe preço em BRL e duração. Usa a data e o horário locais do estabelecimento e inclui o deslocamento GMT para distinguir horas repetidas. Catálogo vazio, dia sem vagas, agenda indisponível e falha temporária têm mensagens próprias. Falhas temporárias permitem nova tentativa e o perfil continua visível. Depois de escolher o horário, o cliente informa nome e telefone no formulário. Uma falha temporária preserva o rascunho em memória e permite repetir a tentativa. Mudanças de preço ou duração exigem nova confirmação. Quando o horário não serve mais, inclusive se uma repetição indicar que a reserva foi cancelada, a página atualiza as vagas e mantém o rascunho. Uma reserva cancelada não reaproveita a tentativa anterior. Uma confirmação válida exibe serviço, profissional, data, horário e termos da reserva e limpa os dados do formulário.
- “Meus agendamentos” apresenta serviço, profissional e data e hora no fuso do estabelecimento. Inclui o deslocamento GMT para distinguir horários locais repetidos. A lista permite avançar ou voltar entre páginas e anuncia o carregamento e resultados vazios. Páginas já carregadas são reapresentadas sem nova consulta até que o cliente consulte novamente. Limite de tentativas e falha temporária têm mensagens próprias e nova tentativa explícita. Editar o telefone, trocar de estabelecimento ou sair descarta a consulta anterior.
- “Cancelar agendamento” abre uma confirmação com serviço, profissional, data e horário no fuso da lista. “Voltar” preserva a reserva e devolve o foco ao acionador. Depois de confirmar, a lista remove a reserva somente quando a API confirma o cancelamento. Quando a reserva mudou, a interface descarta a lista anterior e pede nova consulta. Prazo encerrado, agenda indisponível, reserva indisponível e limite de tentativas têm mensagens próprias. Ao atingir a cota de cancelamento, a confirmação exibe o tempo de espera informado pela API. Falha temporária preserva a reserva na lista e permite voltar ou confirmar novamente. A consulta continua acessível com a agenda expirada.
- O nome do estabelecimento é obrigatório e tem até 120 caracteres; descrição e endereço aceitam texto simples de até 500 caracteres. O campo de telefone aplica máscara brasileira para fixo com 10 dígitos ou celular com 11 dígitos, incluindo DDD, e limita a entrada ao formato exibido. O backend valida e normaliza o telefone com código do país.
- O proprietário envia ou substitui o logo por `PUT /api/v1/establishment/logo`. Em Configurações, a interface usa multipart com CSRF, deixa o navegador definir o boundary, apresenta pré-visualização e informa que aceita PNG, JPEG ou WebP de até 2 MiB e 4.096 × 4.096 pixels; o backend valida o arquivo definitivamente. Uma falha preserva o logo publicado e permite nova tentativa. O envio só conclui o preenchimento obrigatório quando nome e slug utilizável já estão presentes; um logo associado não pode ser removido pelas configurações.
- O perfil informativo de estabelecimento publicável pode ser consultado sem sessão por `GET /api/v1/public/establishments/{slug}`. A resposta inclui nome, slug, URL do logo e somente descrição, endereço, telefone e links preenchidos; não inclui trial, configuração de agenda nem dados de usuário. O perfil permanece disponível após a expiração do trial. A disponibilidade tem endpoint próprio. O logo é servido por `GET /api/v1/public/establishments/{slug}/logo`, também após a expiração do trial, com cache revalidável para que substituições apareçam no endereço estável. A página canônica `/{slug}` renderiza essas informações e metadados no servidor, sem seções opcionais vazias. Apenas estabelecimento ausente ou não publicável resulta em página não encontrada; falhas temporárias permitem nova tentativa. O fluxo entregue é cadastro → confirmação → Configurações quando falta logo → publicação no endereço público. O agendamento pode ser confirmado pela página pública.
- O fuso horário usa um identificador IANA entre as quatro opções brasileiras exibidas no cadastro e nas configurações. O proprietário pode alterá-lo enquanto não houver dado operacional registrado; slug e marcador operacional não são editáveis pelas configurações.
- Não renderize seções vazias ou placeholders para informações públicas opcionais ausentes.
- Use o nome do estabelecimento como base para o texto alternativo do logo quando não houver descrição mais adequada.
- Página pública e agenda operacional são mobile-first.
- Demais áreas administrativas e financeiras priorizam desktop, mas permanecem responsivas.
- Evite versões duplicadas quando um componente responsivo atender aos dois contextos.
- Componentes próprios devem preservar alvos de toque adequados, navegação por teclado, foco visível, contraste e rótulos acessíveis.

## Fora do MVP

- Notificações ou confirmações de agenda por WhatsApp e SMS.
- Processamento de pagamentos dos clientes finais pelos serviços e integrações do agendamento com adquirentes ou gateways. Essa restrição não se aplica à futura cobrança da assinatura da plataforma.
- Emissão de nota fiscal e integrações fiscais.
- Exclusão ou anonimização automatizada de dados de clientes.
- Despesas recorrentes e geração automática de lançamentos.
- Serviços externos de comunicação além do e-mail transacional necessário à autenticação do proprietário.
