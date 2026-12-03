# Auditoria do SETLIST

**Data:** 02/12/2026  
**Revisão auditada:** `main` em `0311b9b278c7d7a180055f2fa8c5a9f84e0699c9`  
**Escopo:** demonstração GitHub Pages e código em `setlist/`  
**Status:** diagnóstico inicial preservado; evolução técnica na branch `codex/setlist-persistence-simulator`

## Resumo

O SETLIST já tem uma demonstração visual completa e uma base local executável com API Go, aplicação Next.js/React e atualizações SSE. O repositório deixa claro que artistas, shows e músicas são fictícios e que a página de GitHub Pages simula os votos no navegador.

A aplicação local ainda não é uma plataforma persistente. A API mantém shows, votos, check-ins e ranking na memória; os dados são reiniciados quando o processo para. O limite de voto usa o endereço IP e uma janela de dez segundos. Não há contas, sessões, PostgreSQL, migrations ou painel administrativo.

## Arquitetura encontrada

```text
Demonstração publicada: HTML + CSS + JavaScript → GitHub Pages
Aplicação local: Next.js 15 / React 19 / TypeScript → API Go 1.22 → mapas em memória
Atualizações ao vivo: API Go → hub SSE em memória → Route Handler Next.js → navegador
```

O diretório `setlist/` reúne a demonstração estática, o serviço Go e o app web. O compose sobe os serviços web e API; não define banco de dados, volume persistente, healthcheck ou espera por disponibilidade real da API.

## Funcionalidades existentes

- Página estática responsiva com oito shows fictícios, quatro idiomas, filtros por gênero/cidade/status, ordenação, contagem regressiva, sintetizador, ranking, check-in e painel.
- A demonstração usa `localStorage` para votos/check-ins e aplica localmente um intervalo entre votos.
- A demonstração incrementa contagens de votos automaticamente a cada 15 segundos para simular atividade ao vivo.
- API Go com `/healthz`, listagem e detalhe de shows, votação, check-in, ranking, estatísticas, atividade, timeline e stream SSE.
- Dados iniciais de oito shows e suas músicas embutidos no código Go.
- A votação valida o show e a música e serializa atualizações com mutex.
- Next.js fornece páginas em português, inglês, espanhol e francês, proxy HTTP da API e proxy SSE.
- Há Dockerfiles para API e frontend, compose e testes unitários básicos para handler e concorrência do store.

## Implementação parcial ou simulada

| Área | Estado observado |
| --- | --- |
| Persistência | Parcial: apenas estruturas em memória no Go e `localStorage` na demonstração. Reiniciar a API restaura os dados iniciais. |
| Identidade e autenticação | Ausente: não há cadastro, login, sessão, recuperação de senha ou autorização administrativa. |
| Regra de votação | Parcial: um voto a cada dez segundos por IP e por show; não corresponde a um voto por conta nem impede voto repetido por música. |
| Catálogo | Parcial: shows e músicas são dados fixos no código, sem operações administrativas. |
| SSE | Funciona como broadcast em memória por show; não há replay/Last-Event-ID nem armazenamento de eventos. |
| Check-in | Parcial: aceita nome e vibe e os mantém em memória; não há persistência, autenticação ou limite de requisições. |
| Demonstração Pages | Intencionalmente simulada e isolada da API. O ticker altera votos locais para representar atividade; esses números não são votos de visitantes. |
| Administração e histórico | Ausentes. |
| Infraestrutura | Parcial: Docker local básico; sem PostgreSQL, migrations, volume de dados, healthchecks ou pipeline específico do SETLIST identificado na árvore auditada. |

## Testes encontrados

- `api/internal/handlers/handlers_test.go`: valida uma votação e o rate limit, além de alguns endpoints de descoberta.
- `api/internal/store/store_test.go`: verifica incremento concorrente usando IPs distintos.
- Não foram encontrados testes de frontend, autenticação, persistência, SSE, migrations, votação idempotente ou integração com banco.
- Os testes **não foram executados** nesta auditoria. A inspeção foi feita pela leitura da árvore e dos arquivos na revisão indicada; portanto, este documento não afirma que o build ou os testes passam.

## Segurança, confiabilidade e pontos de atenção

1. **IP não é identidade de usuário.** Pessoas atrás do mesmo NAT podem compartilhar o limite; IPs diferentes ou variáveis contornam a regra. O código usa `RemoteAddr` diretamente, então a configuração atrás de proxy precisa ser definida sem confiar cegamente em cabeçalhos enviados pelo cliente.
2. **Sem persistência, não há integridade durável.** Reinício do backend apaga votos e check-ins e restaura os números de demonstração.
3. **Check-in expõe nomes em atividade pública.** A rota de atividade retorna nomes e vibes; o endpoint não tem autenticação nem rate limit. Definir minimização e retenção antes de torná-lo um serviço público.
4. **SSE pode perder eventos sob sobrecarga.** O hub usa canais com buffer limitado e descarta silenciosamente atualizações quando cheios; não há cursor ou recuperação de eventos perdidos na conexão atual.
5. **CORS permite qualquer origem.** Isso pode ser aceitável para uma API pública de demonstração, mas precisa ser limitado à origem prevista quando houver contas ou operações protegidas.
6. **Inicialização Docker não confirma prontidão.** `depends_on` inicia a API antes do frontend, mas não verifica que a API já esteja pronta.
7. **Há controles úteis na entrada:** JSON limitado a 2 KiB, rejeição de campos desconhecidos, validação básica do nome e timeouts no proxy web. Eles não substituem autenticação, autorização, persistência ou limites de abuso.

## Débitos técnicos

- Estado e catálogo acoplados ao store em memória e a dados embutidos no código.
- Regra de votação não vinculada à conta nem configurável por evento.
- Ausência de banco, migrations e estratégia para preservar votos históricos.
- Ausência de autenticação, autorização, gestão de sessões e trilha de auditoria.
- Sem política definida para privacidade, retenção ou exposição de nomes no check-in.
- Sem recuperação de eventos SSE perdidos.
- Pouca cobertura automatizada para os fluxos centrais e nenhum teste de interface observado.
- Compose não representa o ambiente futuro com banco persistente.

## Plano incremental recomendado

1. **Definir o contrato do núcleo:** estados de evento, limite de votos por usuário, possibilidade de alterar voto, regras de check-in e dados pessoais estritamente necessários. Manter a demonstração estática atual separada e identificada como demo.
2. **Persistência primeiro:** desenhar migrations PostgreSQL para usuários, eventos, músicas, músicas por evento, votos e sessões. Usar transações e restrições para impedir duplicidade e concorrência inválida; preservar histórico por desativação lógica quando necessário.
3. **API e segurança:** introduzir autenticação e autorização no Go, trocar o rate limit por IP pela regra persistente por usuário, validar participação da música no evento, adicionar idempotência e limites para endpoints públicos. Minimizar ou remover nomes da atividade pública.
4. **SSE resiliente:** publicar mudanças somente após confirmação da transação, incluir identificadores de evento e estratégia de reconexão/reconstrução do estado.
5. **Integração web:** conectar cadastro/login, perfil, histórico e votação à API; tratar estados de evento e erros sem depender de controles somente no frontend.
6. **Ambiente reproduzível e qualidade:** adicionar PostgreSQL ao compose com volume e healthcheck, migrations explícitas e `.env.example`; ampliar testes de integração, concorrência, SSE e frontend; depois verificar build e suíte.
7. **Documentação e deploy:** atualizar API, banco, segurança e instruções de execução; hospedar a aplicação dinâmica e o banco em infraestrutura compatível. Preservar GitHub Pages como demonstração estática, sem declarar que ela usa o backend.

**Próximo passo sugerido:** revisar e aprovar as regras de votação e check-in do item 1. Em seguida implementar a persistência PostgreSQL e as migrations antes de iniciar autenticação ou painel administrativo.

## Atualização — primeira entrega de persistência

**Data:** 02/12/2026

**Branch:** `codex/setlist-persistence-simulator`
**Base:** revisão inicial acima; a demonstração publicada não foi alterada nem conectada ao banco.

As decisões de votação e check-in foram aprovadas e implementadas na API Go local. PostgreSQL passou a ser a fonte de verdade da aplicação dinâmica. Foram adicionadas migrations versionadas e idempotentes para usuários, eventos, músicas, associação evento-música, sessões, votos, histórico, check-ins, atividade, outbox e configuração/identidades do simulador. A seed preserva os oito shows e as 24 músicas fictícias existentes. Votos simulados da página estática não são importados.

A votação agora usa sessão convidada persistida, limite configurável por evento, mudança opcional, histórico e transação com bloqueio da linha do evento. Constraints garantem que música e evento correspondam; índices únicos impedem duplicidade. A implementação deixa espaço para mais de um voto por usuário quando o evento permitir, sem fixar a regra de um voto como limitação estrutural.

Atividade durável e outbox são gravadas no mesmo commit dos votos/check-ins. SSE oferece `Last-Event-ID`, replay, snapshots de ranking, polling de recuperação e IDs de atividade persistentes. O check-in é opcional, aceita envio anônimo, guarda nome somente com visibilidade pública e consentimento, limita uma participação por sessão dentro do cooldown e aplica retenção.

O simulador é um serviço separado, desligado por padrão e sujeito a uma variável explícita de inicialização e token administrativo. Usa agentes dedicados, elegibilidade e pesos configuráveis, teto horário persistido e travado dentro da transação; seus contadores são separados dos reais e a limpeza remove somente registros simulados. A página GitHub Pages continua como demonstração estática.

### Validação desta entrega

- A suíte Go existente foi executada antes da substituição do store em memória e passou (`handlers`, `store`).
- Na implementação atual, `go test ./...`, `go test -race -p 1 ./...` e `go vet ./...` passaram localmente. Os testes que precisam de PostgreSQL são ignorados quando `TEST_DATABASE_URL` não está configurada.
- `npm run build` do Next.js passou.
- Docker e PostgreSQL não estão disponíveis neste ambiente de execução; por isso, a integração real com banco foi validada na pipeline remota, não localmente.
- A execução final da pipeline [SETLIST validation](https://github.com/agonisingbasher/personal-website/actions/runs/47017902272) passou: PostgreSQL subiu, `go vet` e `go test -race -p 1 ./...` passaram contra o banco, os containers web/API foram construídos e o smoke test confirmou que o voto e o limite da sessão sobrevivem ao reinício da API.

### Limites restantes antes de uso público com identidade forte

- Esta entrega usa sessão convidada persistente, não autenticação de usuário. A pessoa pode criar outra identidade limpando o cookie; isso não substitui login verificado.
- Não há painel administrativo geral. O token administrativo nesta fase controla somente o simulador.
- A validação automatizada passou nesta revisão, mas produção ainda exige configuração operacional segura de banco e segredos.
- O deployment público e a conexão da demonstração estática com a API não fazem parte desta etapa.

**Evolução posterior:** o proprietário autorizou a execução de todas as fases no mesmo ciclo de trabalho; a auditoria inicial permanece preservada como registro do estado anterior.

## Atualização — contas, administração e simulador

**Data:** 03/12/2026
**Branch:** `codex/setlist-persistence-simulator`

O trabalho avançou em migrations aditivas `003_auth.sql` e `004_admin.sql`. A API agora contém fluxos para cadastro pendente com verificação de e-mail, senha Argon2id, login/logout, recuperação de senha, alteração confirmada de e-mail, perfil e revogação de sessões. O Next.js recebeu as páginas correspondentes em quatro idiomas e protege `/profile` e `/admin` contra navegação sem sessão; a API continua validando papel administrativo nas operações protegidas.

O painel de administração altera regra de votação e check-in de cada show e controla os parâmetros do simulador. A primeira conta ativa e verificada pode ser promovida explicitamente com `BOOTSTRAP_ADMIN_EMAIL`. O simulador segue desligado por padrão e sua ativação exige também `SIMULATOR_ENABLED=true` no processo. A escolha ponderada agora reduz a concentração em uma música quando há outras elegíveis.

Foi gerado um ícone SETLIST e conectado à interface Next.js e ao favicon da demo estática. As contagens de ranking foram ajustadas para ignorar votos inativos preservados no histórico.

### Validação desta atualização

- `npm run build` passou depois de adicionar páginas de cadastro, login, verificação, recuperação, perfil e administração.
- Testes novos cobrem verificação/login/recuperação de conta, sessão e voto convidado associado à conta, concorrência de votos em múltiplas sessões, unicidade de check-in autenticado, alteração de regras administrativas e distribuição simulada.
- `go vet ./...` passou na pipeline com Go 1.22.
- `go test -race -p 1 ./...` passou contra PostgreSQL 16, incluindo concorrência de votos/check-ins, autenticação, mesclagem de votos convidados e regras do simulador.
- A pipeline construiu e iniciou API e web em Docker Compose. O smoke test confirmou que o voto persistido e seu limite por sessão permanecem após reiniciar a API.
- `npm run build` passou localmente para Next.js 15.5.29; `git diff --check` passou.
- Resultado ponta a ponta: [SETLIST validation — run 14](https://github.com/agonisingbasher/personal-website/actions/runs/47031931784).
- A publicação do site e a alteração da branch principal continuam fora desta atualização; a demo GitHub Pages permanece estática e separada dos dados dinâmicos.
