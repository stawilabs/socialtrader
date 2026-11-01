# Service-specific configuration
SERVICE_NAME := socialtrader
APP_DIRS     := apps/default
HAS_UI       := true
UI_DIR       := apps/socialtrader
# Prefer the Flutter SDK already on PATH; Makefile.common falls back to
# $(HOME)/flutter and can install one with `make flutter-install`.
FLUTTER_HOME ?= $(shell d=$$(command -v flutter 2>/dev/null) && cd "$$(dirname "$$d")/.." && pwd || echo $(HOME)/flutter)

export PATH := $(HOME)/.foundry/bin:$(PATH)
# Pinned in .github/workflows/ci.yml as well; the order book gas assertions depend on this release's accounting.
FORGE_VERSION ?= 1.8.7

ROOT      := $(shell pwd)
CONTRACTS := $(ROOT)/contracts

# Bootstrap: download the shared Makefile.common pinned to an immutable commit
# of antinvestor/common and verify its sha256 before including it. A checksum
# mismatch deletes the download and fails the build (fail closed).
#
# To bump: set MAKEFILE_COMMON_SHA to the new commit, download the file,
# `sha256sum` it, and update MAKEFILE_COMMON_SHA256.
MAKEFILE_COMMON_SHA    := f333212e1c0a8d02ceb14ad26d658f150ce19e9a
MAKEFILE_COMMON_SHA256 := 242233fce36c88679ee3c7fb942e94004e070d62866f386575b94544ba7d3582
MAKEFILE_COMMON_URL    := https://raw.githubusercontent.com/antinvestor/common/$(MAKEFILE_COMMON_SHA)/Makefile.common

ifeq (,$(wildcard .tmp/Makefile.common))
  $(shell mkdir -p .tmp && curl -sSfL $(MAKEFILE_COMMON_URL) -o .tmp/Makefile.common)
endif
MAKEFILE_COMMON_ACTUAL := $(shell sha256sum .tmp/Makefile.common 2>/dev/null | cut -d' ' -f1)
ifneq ($(MAKEFILE_COMMON_ACTUAL),$(MAKEFILE_COMMON_SHA256))
  $(shell rm -f .tmp/Makefile.common)
  $(error .tmp/Makefile.common sha256 mismatch: got "$(MAKEFILE_COMMON_ACTUAL)", want $(MAKEFILE_COMMON_SHA256); refusing to include an unverified Makefile)
endif

include .tmp/Makefile.common

# ------------------------------------------------------------------------------
# SocialTrader additions: contracts, race tests, e2e, website
# ------------------------------------------------------------------------------

.PHONY: up
up: ## Start local Postgres
	docker compose -f deploy/compose/docker-compose.yml up -d

.PHONY: down
down: ## Stop local Postgres and drop its volume
	docker compose -f deploy/compose/docker-compose.yml down -v

.PHONY: contracts-build
contracts-build: ## Build contracts with Foundry
	cd $(CONTRACTS) && forge build

.PHONY: contracts-test
contracts-test: ## Foundry (unit + e2e + invariant)
	@v=$$(forge --version | sed -nE 's/^forge Version: ([0-9]+\.[0-9]+).*/\1/p'); \
	case "$$v" in 1.[0-7]|0.*) echo "forge $$v is too old: gas accounting differs; install the pinned toolchain with 'foundryup -i $(FORGE_VERSION)'" >&2; exit 1;; esac
	cd $(CONTRACTS) && forge test -vv

.PHONY: contracts-test-invariant
contracts-test-invariant: ## Foundry invariant tests only
	cd $(CONTRACTS) && forge test --match-path 'test/invariants/*' -vv

.PHONY: contracts-lint
contracts-lint: ## forge fmt --check
	cd $(CONTRACTS) && forge fmt --check

.PHONY: test-race
test-race: ## Go tests with -race (CI)
	TESTCONTAINERS_RYUK_RECONNECTION_TIMEOUT=$(TESTCONTAINERS_RYUK_RECONNECTION_TIMEOUT) \
	$(GO) test ./... -race -count=1 -p 1

.PHONY: vulncheck
vulncheck: ## govulncheck over the Go module
	$(GO) run golang.org/x/vuln/cmd/govulncheck@v1.9.0 ./...

.PHONY: openapi-validate
openapi-validate: ## Validate the buf-generated OpenAPI spec exists and parses
	@test -f apps/default/spec/socialtrader.openapi.yaml
	@$(GO) run ./tools/openapi-validate apps/default/spec/socialtrader.openapi.yaml

.PHONY: anvil-deploy
anvil-deploy: ## Deploy LP-1.0 to local anvil only
	@bash -c 'curl -s -X POST http://127.0.0.1:8545 -H "content-type: application/json" --data "{\"jsonrpc\":\"2.0\",\"method\":\"eth_chainId\",\"params\":[],\"id\":1}" | grep -q result || (anvil --port 8545 --chain-id 31337 > $(ROOT)/.anvil.log 2>&1 & echo $$! > $(ROOT)/.anvil.pid; sleep 2)'
	cd $(CONTRACTS) && forge script script/DeployLP1.s.sol:DeployLP1 \
		--rpc-url http://127.0.0.1:8545 \
		--private-key 0xac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80 \
		--broadcast -vv

.PHONY: e2e-revenue
e2e-revenue: ## Anvil + deploy + trade + service assertions
	bash scripts/e2e-revenue.sh

.PHONY: website-sync-docs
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

.PHONY: website-build
website-build: website-sync-docs ## Build Hugo marketing site → website/public
	cd $(ROOT)/website && hugo --minify

.PHONY: website-serve
website-serve: website-sync-docs ## Hugo dev server :1313
	cd $(ROOT)/website && hugo server -D --bind 0.0.0.0 --baseURL http://127.0.0.1:1313/

.PHONY: ci
ci: lint contracts-lint contracts-test test-race vulncheck openapi-validate ui-analyze ui-test ui-test-web ## Full CI gate: contracts, Go, Flutter
	@echo "CI gate passed"

.PHONY: ui-test-web
ui-test-web: ## Flutter tests that need a browser (the injected-wallet bridge); CHROME_EXECUTABLE may point at Chrome
	cd $(UI_DIR) && "$(FLUTTER)" test --platform chrome test/core/wallet/wallet_web_test.dart
