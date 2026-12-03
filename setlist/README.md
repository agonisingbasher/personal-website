# SETLIST — hub de turnês

Projeto demonstrativo de portfólio criado por Felipe Alexandre. Artistas, shows e músicas são fictícios.

## Demonstração GitHub Pages

Abra a [prévia interativa](https://agonisingbasher.github.io/personal-website/setlist/index.html). Ela é estática: os votos simulados pelo ticker e os check-ins ficam no navegador e não são enviados à aplicação Go. A demo permanece independente do banco e não é fonte de dados reais.

## Stack local

    GitHub Pages: HTML/CSS/JavaScript de demonstração (sem API)
    Next.js App Router + React + TypeScript
    Next.js BFF / Route Handlers
    API Go + PostgreSQL
    PostgreSQL event_activity + transactional outbox + SSE

O serviço Go é a fonte de verdade para a aplicação local. Migrations versionadas e seeds reproduzíveis são executadas no início da API. O banco mantém dados após reinício dos contêineres no volume Docker.

## Executar

Na pasta setlist:

    docker compose up --build

- Web: <http://localhost:3000/pt>
- API: <http://localhost:8080/healthz>
- PostgreSQL: porta local 5432

Copie .env.example para .env se quiser configurar as variáveis. O compose usa uma senha de desenvolvimento por padrão; configure outra antes de expor os serviços fora da máquina. O cookie de sessão deve usar COOKIE_SECURE=true em HTTPS e PUBLIC_ORIGIN deve corresponder à origem da aplicação web.

## Regras atuais

- Cada sessão convidada recebe um token aleatório HttpOnly; só o hash do token é salvo em sessions.
- Eventos começam com um voto ativo por sessão. Eventos podem configurar outro limite. A troca só funciona quando allow_vote_change=true; alterações são gravadas em vote_history.
- Ainda não há login de conta. A identidade da sessão convidada não é prova de identidade individual e pode ser substituída apagando o cookie. Para votações que exijam identidade forte, a próxima fase precisa implementar contas e associar sessões/votos ao usuário.
- Check-in é opcional, anônimo por padrão, com cooldown e retenção configuráveis por evento. Um nome só é salvo com visibilidade pública e consentimento explícito.
- O simulador fica desligado. Votos simulados têm origem e identidades próprias, respeitam as regras do evento, aparecem separados nas estatísticas e podem ser limpos sem apagar votos reais.

## Simulador local

Para permitir a execução, configure explicitamente:

    SIMULATOR_ENABLED=true
    SIMULATOR_ADMIN_TOKEN=use-um-segredo-aleatorio

Reinicie a API. Com esse token, use GET /admin/simulator para ler a configuração, PUT /admin/simulator para ativar/pausar e escolher intervalo, limite por hora e pares show/música ponderados; use DELETE /admin/simulator/votes para pausar e limpar apenas os registros simulados. A configuração salva no banco também começa desligada. Não habilite o simulador em produção sem uma decisão explícita do operador.

Veja [docs/DATABASE.md](docs/DATABASE.md) para um exemplo JSON e detalhes das regras.

## Rotas da API

| Método | Rota | Descrição |
| --- | --- | --- |
| GET | /healthz | Saúde do banco e da API |
| GET | /shows | Shows; filtros genre, city, status, sort |
| GET | /shows/{slug} | Show e contagens separadas |
| POST | /shows/{slug}/vote | Criar ou, quando permitido, alterar voto |
| POST | /shows/{slug}/checkin | Check-in opcional |
| GET | /shows/{slug}/live | SSE com IDs persistentes e replay |
| GET | /shows/{slug}/timeline | Atividade de voto recente do show |
| GET | /ranking | Ranking com totais reais e simulados separados |
| GET | /activity | Atividade recente sem IP |
| GET | /stats | Shows, votos por origem e check-ins por vibe |
| GET/PUT | /admin/simulator | Ler ou mudar configuração, protegido por token |
| DELETE | /admin/simulator/votes | Limpar somente votos simulados |

## Testes

Os testes de integração exigem PostgreSQL:

    cd api
    TEST_DATABASE_URL='postgres://setlist:setlist_dev@localhost:5432/setlist?sslmode=disable' go test -race ./...

O workflow do GitHub Actions roda migrations/seeds, testes de integração e concorrência, build dos serviços e um smoke test que reinicia a API para confirmar a persistência do voto. Sem TEST_DATABASE_URL, os testes de integração são pulados; os testes unitários continuam rodando.

## Publicação

GitHub Pages continua atendendo somente a demonstração estática. A API Go e o Next.js dinâmico precisam de hospedagem própria com HTTPS e PostgreSQL. Nenhuma credencial de banco deve ir para o frontend.
