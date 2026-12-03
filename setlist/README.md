# SETLIST — hub de turnês em tempo real

Projeto demonstrativo de portfólio, criado por Felipe Alexandre em **02/12/2026**. Todos os artistas, shows e títulos de músicas são fictícios. Nenhuma música ou arte oficial é usada.

## Prévia publicada

A demonstração estática em `demo/index.html` é uma demonstração interativa compatível com GitHub Pages. Nela, votos e check-ins ficam somente no armazenamento do navegador e o limite de 10 segundos é aplicado localmente. Abra [a página SETLIST](https://agonisingbasher.github.io/personal-website/setlist/demo/). A aplicação Go + Next.js abaixo é a versão com API e SSE de verdade, para executar localmente ou em hospedagem de serviços.

A prévia agora inclui oito shows fictícios, filtros por gênero/cidade/status e ordenação refletidos na URL, contagem regressiva, faixa de destaques simulada, sintetizador gerado pelo navegador, apresentação da arquitetura, dados do show, mural de check-in, compartilhamento e painel com indicadores e ranking global. O selo **MODO DEMO** identifica o comportamento simulado. Os dados da prévia não são compartilhados entre visitantes.

As páginas [Apoiar o SETLIST](https://agonisingbasher.github.io/personal-website/setlist/demo/support.html) e [Sobre o SETLIST](https://agonisingbasher.github.io/personal-website/setlist/demo/site-development.html) apresentam o apoio, a autoria e a ficha técnica no mesmo visual do projeto. O botão de retorno leva à seção de projetos do portfólio.

## Arquitetura

```text
Navegador React + TypeScript
        ↓
Next.js App Router / Route Handlers (BFF)
        ↓
API Go net/http + dados em memória + SSE
```

O Go mantém os dados e os votos concorrentes sob `sync.RWMutex`, valida entradas, aplica um voto por IP a cada 10 segundos por show e publica cada atualização para assinantes SSE. O Next.js é a camada intermediária: protege a URL da API, limita o tempo das chamadas e transmite o stream ao navegador. O React gerencia voto, ranking e check-in interativos. Reiniciar a API restaura os dados fictícios iniciais.

## Rodar

```bash
docker compose up --build
```

Abra `http://localhost:3000/pt`. Idiomas: `/pt`, `/en`, `/es` e `/fr`. API: `http://localhost:8080/healthz`.

Para desenvolvimento sem Docker: execute `go run ./cmd/server` dentro de `api`; depois `npm install` e `npm run dev` dentro de `web`, com `API_URL=http://localhost:8080`.

## API

| Método | Rota | Função |
| --- | --- | --- |
| GET | `/healthz` | Saúde |
| GET | `/shows` | Lista de shows |
| GET | `/shows?genre=&city=&status=&sort=` | Filtra e ordena o catálogo |
| GET | `/shows/{id}` | Show e candidatas |
| POST | `/shows/{id}/vote` | Voto, `{"songId":"luzes"}` |
| GET | `/shows/{id}/live` | Ranking em SSE |
| POST | `/shows/{id}/checkin` | Presença, `{"name":"Ana","vibe":"indie"}` |
| GET | `/stats` | Votos e vibes |
| GET | `/ranking` | Top 10 global |
| GET | `/shows/{id}/timeline` | Votos dos últimos 30 minutos |
| GET | `/activity` | Check-ins recentes |

Teste da API: `cd api && go test ./...`. Build do front: `cd web && npm install && npm run build`.

## Implantação

Hospede a API Go em Render ou Fly.io com Docker e configure o serviço web na Vercel com diretório raiz `setlist/web` e `API_URL` apontando para a URL HTTPS pública da API. GitHub Pages hospeda páginas estáticas e, por isso, não executa a API Go nem o Next.js com Route Handlers. Publicar somente esta pasta no GitHub não cria uma demonstração funcional online.


## Estrutura de diretórios

```text
setlist/
├── api/                  # API Go
├── web/                  # Aplicação Next.js + React
├── demo/                 # Prévia estática para GitHub Pages
│   ├── index.html
│   ├── demo.css
│   ├── demo.js
│   ├── features.css
│   ├── features.js
│   ├── info.css
│   ├── info.js
│   ├── site-development.html
│   └── support.html
├── README.md
├── docker-compose.yml
└── ...
```

O caminho antigo `/setlist/index.html` permanece disponível e redireciona para `/setlist/demo/`.
