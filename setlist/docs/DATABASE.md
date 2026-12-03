# Banco de dados e persistência do SETLIST

## Arquitetura

PostgreSQL é a fonte de verdade para shows, músicas, votos, check-ins e atividade. A API Go executa migrations versionadas e usa transações. O frontend Next.js continua atuando como BFF; ele encaminha cookies de sessão e o cabeçalho `Last-Event-ID`.

```mermaid
erDiagram
    USERS ||--o{ SESSIONS : opens
    EVENTS ||--o{ EVENT_SONGS : contains
    SONGS ||--o{ EVENT_SONGS : appears_in
    EVENTS ||--o{ VOTES : receives
    EVENT_SONGS ||--o{ VOTES : validates_song
    SESSIONS ||--o{ VOTES : casts
    EVENTS ||--o{ EVENT_ACTIVITY : records
    EVENT_ACTIVITY ||--o| OUTBOX_EVENTS : publishes
    EVENTS ||--o{ CHECKINS : receives
    SESSIONS ||--o{ CHECKINS : attends
    SIMULATOR_AGENTS ||--o{ VOTES : simulates
    VOTES ||--o{ VOTE_HISTORY : changes
```

## Integridade das votações

- `event_songs(event_id, song_id)` é uma chave primária composta.
- `votes(event_id, song_id)` referencia essa associação composta; um voto não consegue apontar para uma música que não pertence ao show.
- Um evento guarda `max_votes_per_user`, `voting_status` e `allow_vote_change`.
- A API bloqueia a linha do evento com `SELECT ... FOR UPDATE`, valida o limite dentro da transação e grava voto, histórico, atividade e outbox no mesmo commit.
- Índices únicos parciais impedem a mesma música duplicada para a mesma identidade real ou simulada. Índices distintos cobrem sessões convidadas e contas autenticadas futuras.
- Por enquanto, a identidade real é uma sessão convidada persistida em cookie HttpOnly e armazenada como hash no banco. Não é uma conta verificada: limpar o cookie gera uma nova identidade. A autenticação completa e a consolidação de sessões por usuário continuam sendo a próxima fase, antes de usar a plataforma para votações que exijam identidade forte.
- `vote_history` preserva criação e substituição. Quando um evento não permite alteração, atingir o limite devolve HTTP 409.

## SSE e transactional outbox

Uma operação grava uma linha em `event_activity` e uma linha correspondente em `outbox_events` na mesma transação do voto/check-in. Após o commit, um worker consome a outbox e sinaliza o hub em memória. O hub só acorda conexões; o payload durável e o cursor vêm do PostgreSQL.

O stream envia `id: <event_activity.id>` e nomes como `vote.created`, `vote.changed` e `checkin.created`. Na reconexão, a API lê `Last-Event-ID` e reenvia os registros posteriores. Se o atraso exceder 5.000 atividades, envia um snapshot atual com um novo cursor para recuperar o ranking sem um replay ilimitado. Além do sinal do hub, há polling de recuperação a cada dois segundos; assim, um processo que caia após o commit e antes do broadcast não perde a atualização persistida.

## Check-in, privacidade e retenção

- Check-in é opcional e independente da votação.
- Cada sessão pode manter um check-in por evento; tentativas antes do cooldown configurado retornam HTTP 429.
- Eventos seed usam visibilidade `anonymous`, retenção de 30 dias e cooldown de uma hora. Nesse modo, nomes enviados são descartados.
- Um nome só é salvo se o evento estiver explicitamente em visibilidade `public` e a pessoa enviar `shareName: true` junto de um nome. Sem consentimento explícito, o valor não é persistido.
- O endpoint de atividade não inclui IP. Uma rotina remove check-ins/atividades de check-in ao vencer a retenção; atividades gerais são mantidas por até 90 dias.
- Não há painel de configuração de visibilidade nesta entrega. A configuração está modelada no evento e a interface só oferece a caixa de consentimento quando a visibilidade retornada for pública.

## Seeds e migrations

As migrations ficam em `api/internal/migrations/001_schema.sql` e `002_seed.sql`, embutidas no binário Go. `001_schema.sql` cria as tabelas, índices e constraints. `002_seed.sql` carrega idempotentemente os oito shows e as 24 músicas fictícias já existentes no projeto, além de 32 identidades exclusivas do simulador.

Os votos da demonstração estática não são migrados. Eles continuam em `localStorage`, incluem incrementos artificiais do ticker da prévia e não representam participantes reais. O banco começa sem votos; contagens simuladas do servidor ficam marcadas com `source='simulated'`.

## Simulador transparente

O simulador é um serviço separado no Go e permanece parado por padrão. Para permitir seu uso, o operador precisa iniciar o serviço com `SIMULATOR_ENABLED=true` **e** definir `SIMULATOR_ADMIN_TOKEN`. A configuração persistente da tabela `simulator_settings` começa desligada.

Com o token administrativo, os endpoints locais são:

```http
GET    /admin/simulator
PUT    /admin/simulator
DELETE /admin/simulator/votes
```

Exemplo de configuração:

```json
{
  "enabled": true,
  "minIntervalSeconds": 10,
  "maxIntervalSeconds": 45,
  "maxVotesPerHour": 30,
  "eligible": [
    {"showId": "aurora-001", "songId": "luzes", "weight": 3},
    {"showId": "aurora-001", "songId": "orbita", "weight": 2},
    {"showId": "aurora-001", "songId": "neon", "weight": 1}
  ]
}
```

O simulador usa identidades próprias da tabela `simulator_agents`, respeita estado do evento, elegibilidade, limite por identidade e a regra de alteração. A configuração é bloqueada na mesma transação do voto para impedir que instâncias concorrentes ultrapassem o teto horário ou continuem votando após a pausa. A distribuição é ponderada; todos os pesos precisam ser positivos. A tela, o ranking e as estatísticas apresentam colunas separadas de votos reais e simulados. A limpeza pausa o simulador e apaga somente votos, histórico e atividade marcados como simulados; uma atividade de sistema atualiza os clientes conectados.

## Executar e testar

Na pasta `setlist`:

```bash
docker compose up --build
```

O banco usa o volume nomeado `setlist-postgres`; migrations são aplicadas na inicialização da API. Para os testes de integração Go, configure `TEST_DATABASE_URL` para um banco de teste descartável:

```bash
cd api
TEST_DATABASE_URL='postgres://setlist:setlist_dev@localhost:5432/setlist?sslmode=disable' go test -race ./...
```

Os testes cobrem os seeds, constraints/limites de votos, concorrência, mudança de voto, check-in, configuração e separação do simulador. Um smoke test de CI vota, reinicia o contêiner da API e confirma que o voto e a rejeição de duplicidade permanecem.

Para descartar os dados locais, `docker compose down -v` remove o volume do PostgreSQL. Isso é destrutivo para o banco local.
