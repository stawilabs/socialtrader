.PHONY: help up down contracts-test contracts-build test-go test-go-race test lint fmt openapi-validate e2e-smoke e2e-revenue ci mvp anvil-deploy website website-build website-serve website-sync-docs

export PATH := $(HOME)/.foundry/bin:$(PATH)

ROOT := $(shell pwd)
CONTRACTS := $(ROOT)/contracts
API := $(ROOT)/services/api

help:
	@echo "SocialTrader targets:"
	@echo "  make test / ci       - Full test gate"
	@echo "  make contracts-test  - Foundry (unit + e2e + invariant)"
	@echo "  make test-go-race    - Go tests with -race"
	@echo "  make website         - Build Hugo marketing site → website/public"
	@echo "  make website-serve   - Hugo dev server :1313"
	@echo "  make mvp             - Anvil + deploy + API (user onboarding)"
	@echo "  make anvil-deploy    - Deploy LP-1.0 to local anvil only"

up:
	docker compose -f deploy/compose/docker-compose.yml up -d

down:
	docker compose -f deploy/compose/docker-compose.yml down -v

contracts-build:
	cd $(CONTRACTS) && forge build

contracts-test:
	cd $(CONTRACTS) && forge test -vv

contracts-test-invariant:
	cd $(CONTRACTS) && forge test --match-path 'test/invariants/*' -vv

test-go:
	cd $(API) && go test ./... -count=1

test-go-race:
	cd $(API) && go test ./... -race -count=1

test: contracts-test test-go

lint:
	cd $(API) && go vet ./...
	cd $(CONTRACTS) && forge fmt --check

fmt:
	cd $(API) && gofmt -w .
	cd $(CONTRACTS) && forge fmt

openapi-validate:
	@test -f $(API)/openapi/openapi.yaml
	@echo "openapi.yaml present"

anvil-deploy:
	@bash -c 'curl -s -X POST http://127.0.0.1:8545 -H "content-type: application/json" --data "{\"jsonrpc\":\"2.0\",\"method\":\"eth_chainId\",\"params\":[],\"id\":1}" | grep -q result || (anvil --port 8545 --chain-id 31337 > $(ROOT)/.anvil.log 2>&1 & echo $$! > $(ROOT)/.anvil.pid; sleep 2)'
	cd $(CONTRACTS) && forge script script/DeployLP1.s.sol:DeployLP1 \
		--rpc-url http://127.0.0.1:8545 \
		--private-key 0xac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80 \
		--broadcast -vv

mvp: anvil-deploy
	@echo "Addresses: $(CONTRACTS)/deployments/local/addresses.json"
	@echo "Start API: cd services/api && ADDRESSES_FILE=../../contracts/deployments/local/addresses.json RPC_URL=http://127.0.0.1:8545 MARKETING_DIR=../../website/public go run ./cmd/api"
	@echo "Marketing: make website && open http://127.0.0.1:8080/www/"
	@echo "App: cd apps/socialtrader && flutter run -d chrome --dart-define=API_BASE_URL=http://127.0.0.1:8080"

e2e-smoke:
	@curl -sf http://127.0.0.1:8080/healthz >/dev/null
	@curl -sf http://127.0.0.1:8080/v1/markets >/dev/null
	@curl -sf http://127.0.0.1:8080/v1/markets/S_USDC/book >/dev/null
	@curl -sf http://127.0.0.1:8080/v1/agent >/dev/null
	@echo "e2e-smoke API OK"

e2e-revenue:
	bash scripts/e2e-revenue.sh

website-sync-docs:
	@mkdir -p website/content/docs
	@for pair in \
		"ONBOARDING.md:onboarding:Onboarding:Run locally and on testnet" \
		"AGENT_API.md:agent-api:Agent API:AI-friendly order placement" \
		"API.md:api:HTTP API:REST surface for clients and agents" \
		"ARCHITECTURE.md:architecture:Architecture:System structure and scale" \
		"MULTI_MARKET.md:multi-market:Multi-market:List new pairs without rewrites" \
		"PLATFORM_INTEGRATION.md:platform-integration:Platform integration:Auth profile chat notify payments" \
		"REVENUE.md:revenue:Revenue:Fees and treasury operations" \
		"SHIP_READY.md:ship-ready:Ship readiness:Deploy status and gates" \
		"DEPLOY_CHECKLIST.md:deploy:Deploy checklist:Local testnet mainnet" \
		"GOVERNANCE_AND_OPS.md:governance:Governance and ops:Roles alerts process" \
		"DESIGN.md:design:System design:Full protocol and product design"; do \
		src=$${pair%%:*}; rest=$${pair#*:}; slug=$${rest%%:*}; rest2=$${rest#*:}; title=$${rest2%%:*}; desc=$${rest2#*:}; \
		printf '%s\n' "---" "title: \"$${title}\"" "description: \"$${desc}\"" "---" "" > "website/content/docs/$${slug}.md"; \
		cat "docs/$${src}" >> "website/content/docs/$${slug}.md"; \
	done
	@echo "Synced docs → website/content/docs/"

# Note: target name "website-build" avoids clashing with the website/ directory.
website-build: website-sync-docs
	cd $(ROOT)/website && hugo --minify
	@echo "Built website/public"

website: website-build

website-serve: website-sync-docs
	cd $(ROOT)/website && hugo server -D --bind 0.0.0.0 --baseURL http://127.0.0.1:1313/

ci: lint contracts-test test-go-race openapi-validate website-build
	@echo "CI gate passed"
