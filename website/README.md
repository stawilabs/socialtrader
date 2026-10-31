# SocialTrader website (Hugo)

Feature-complete marketing + documentation site.

## Includes

| Section | Path |
|---------|------|
| Home | `/` |
| Product | `/product/` |
| Security | `/security/` |
| About | `/about/` |
| **Blog** | `/blog/` (+ posts) |
| **Careers** | `/careers/` (+ role pages) |
| **Docs** | `/docs/` (synced from repo `docs/`) |

## Develop

```bash
make website-serve
# http://127.0.0.1:1313/
```

## Build

```bash
make website
# → website/public/
```

Serve via API:

```bash
export MARKETING_DIR=$PWD/website/public
# go run ./cmd/api  →  http://127.0.0.1:8080/www/
```

## Config

Edit `hugo.yaml` params:

- `apiBaseURL` — live markets / agent links  
- `appURL` — Launch App button  
- `email` / `careersEmail`  

## Content workflow

- Marketing pages: `content/*.md`, `content/blog/`, `content/careers/`  
- Technical docs: edit `docs/*.md` at repo root, then `make website-sync-docs` (or `make website`)  
