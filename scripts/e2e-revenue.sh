#!/usr/bin/env bash
# Full autonomous path: anvil → deploy LP-1.0 (+ PoolFactory) → trade → assert protocol fees →
# Frame service (setup + run) → Connect/JSON surface → pool created on chain is indexed →
# member deposit shows as a membership.
set -euo pipefail
trap 'echo "FAIL: e2e assertion failed at line $LINENO" >&2' ERR
export PATH="${HOME}/.foundry/bin:${PATH}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
RPC="${RPC_URL:-http://127.0.0.1:8545}"
API_PORT="${API_PORT:-18081}"
API="${API_URL:-http://127.0.0.1:${API_PORT}}"
PK0=0xac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80
PK1=0x59c6995e998f97a5a0044966f0945389dc9e86dae88c7a8412f4603b6b78690d
A0=0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266
A1=0x70997970C51812dc3A010C7d01b50e0d17dc79C8
ADDR_FILE="${ROOT}/contracts/deployments/local/addresses.json"
COMPOSE="${ROOT}/deploy/compose/docker-compose.yml"
DATABASE_URL="${DATABASE_URL:-postgres://socialtrader:socialtrader@127.0.0.1:5432/socialtrader?sslmode=disable}"

# Connect JSON call: POST /<package>.<Service>/<Method> with a JSON body.
rpc() { curl -sf -X POST "$API$1" -H 'content-type: application/json' --data "$2"; }
# Poll a Connect call until its JSON contains a string (indexer catch-up).
wait_rpc() { # path body needle
  for _ in $(seq 1 40); do
    if out=$(rpc "$1" "$2" 2>/dev/null) && grep -q "$3" <<<"$out"; then echo "$out"; return 0; fi
    sleep 0.5
  done
  echo "FAIL: $1 never returned $3" >&2; rpc "$1" "$2" >&2 || true; return 1
}

echo "==> 1. Chain available?"
if ! curl -s -m 3 -X POST "$RPC" -H 'content-type: application/json' \
  --data '{"jsonrpc":"2.0","method":"eth_chainId","params":[],"id":1}' | grep -q result; then
  echo "Starting anvil..."
  anvil --port 8545 --chain-id 31337 >"${ROOT}/.anvil.log" 2>&1 &
  echo $! >"${ROOT}/.anvil.pid"
  sleep 2
fi
CHAIN=$(cast chain-id --rpc-url "$RPC")
echo "    chain_id=$CHAIN"

echo "==> 2. Deploy LP-1.0 (PoolFactory with POOL_CREATOR=$A0)"
cd "${ROOT}/contracts"
POOL_CREATOR="$A0" forge script script/DeployLP1.s.sol:DeployLP1 \
  --rpc-url "$RPC" --private-key "$PK0" --broadcast -vv 2>&1 | tee /tmp/st-deploy.log | tail -25

GATE=$(grep -E '^\s+FeatureGate ' /tmp/st-deploy.log | awk '{print $2}' | tail -1)
VAULT=$(grep -E '^\s+AssetVault ' /tmp/st-deploy.log | awk '{print $2}' | tail -1)
FEES=$(grep -E '^\s+FeeRouter ' /tmp/st-deploy.log | awk '{print $2}' | tail -1)
BOOK=$(grep -E '^\s+OrderBook ' /tmp/st-deploy.log | awk '{print $2}' | tail -1)
USDC=$(grep -E '^\s+USDC ' /tmp/st-deploy.log | awk '{print $2}' | tail -1)
WS=$(grep -E '^\s+wS ' /tmp/st-deploy.log | awk '{print $2}' | tail -1)
FACTORY=$(grep -E '^\s+MarketFactory ' /tmp/st-deploy.log | awk '{print $2}' | tail -1)
POOL_FACTORY=$(grep -E '^\s+PoolFactory ' /tmp/st-deploy.log | awk '{print $2}' | tail -1)
MID=$(cast keccak S_USDC)

mkdir -p "$(dirname "$ADDR_FILE")"
cat >"$ADDR_FILE" <<JSON
{
  "chainId": ${CHAIN},
  "network": "local-e2e",
  "contracts": {
    "FeatureGate": "${GATE}",
    "AssetVault": "${VAULT}",
    "FeeRouter": "${FEES}",
    "MarketFactory": "${FACTORY}",
    "PoolFactory": "${POOL_FACTORY}",
    "OrderBook": "${BOOK}",
    "USDC": "${USDC}",
    "wS": "${WS}",
    "Treasury": "${A0}",
    "Admin": "${A0}"
  },
  "markets": {
    "S_USDC": {
      "marketId": "${MID}",
      "base": "wS",
      "quote": "USDC",
      "orderBook": "${BOOK}"
    }
  }
}
JSON
echo "    wrote $ADDR_FILE"
echo "    vault=$VAULT book=$BOOK usdc=$USDC poolFactory=$POOL_FACTORY"

echo "==> 3. Fund + deposit + trade (revenue path)"
cast send "$USDC" "mint(address,uint256)" "$A0" 100000000000 --private-key "$PK0" --rpc-url "$RPC" >/dev/null
cast send "$WS" "mint(address,uint256)" "$A0" 1000000000000000000000 --private-key "$PK0" --rpc-url "$RPC" >/dev/null
cast send "$USDC" "mint(address,uint256)" "$A1" 100000000000 --private-key "$PK0" --rpc-url "$RPC" >/dev/null
cast send "$WS" "mint(address,uint256)" "$A1" 1000000000000000000000 --private-key "$PK0" --rpc-url "$RPC" >/dev/null

cast send "$USDC" "approve(address,uint256)" "$VAULT" 100000000000 --private-key "$PK0" --rpc-url "$RPC" >/dev/null
cast send "$WS" "approve(address,uint256)" "$VAULT" 1000000000000000000000 --private-key "$PK0" --rpc-url "$RPC" >/dev/null
cast send "$USDC" "approve(address,uint256)" "$VAULT" 100000000000 --private-key "$PK1" --rpc-url "$RPC" >/dev/null
cast send "$WS" "approve(address,uint256)" "$VAULT" 1000000000000000000000 --private-key "$PK1" --rpc-url "$RPC" >/dev/null

cast send "$VAULT" "deposit(address,uint256)" "$WS" 50000000000000000000 --private-key "$PK0" --rpc-url "$RPC" >/dev/null
cast send "$VAULT" "deposit(address,uint256)" "$USDC" 50000000000 --private-key "$PK1" --rpc-url "$RPC" >/dev/null

# Maker sell 5 wS @ 2 USDC; taker buy 5
cast send "$BOOK" "placeLimit(bool,uint128,uint128)" false 2000000 5000000000000000000 --private-key "$PK0" --rpc-url "$RPC" >/dev/null
cast send "$BOOK" "placeLimit(bool,uint128,uint128)" true 2000000 5000000000000000000 --private-key "$PK1" --rpc-url "$RPC" >/dev/null

LAST=$(cast call "$BOOK" "lastTradePrice()(uint128)" --rpc-url "$RPC" | awk '{print $1}')
FEES_BAL=$(cast call "$VAULT" "protocolFees(address)(uint256)" "$USDC" --rpc-url "$RPC" | awk '{print $1}')
echo "    lastTradePrice=$LAST"
echo "    protocolFees(USDC)=$FEES_BAL"
if [[ "$FEES_BAL" == "0" ]]; then
  echo "FAIL: no protocol fees accrued"
  exit 1
fi
echo "    revenue path OK (fees > 0)"
cast send "$FEES" "withdrawProtocolFees(address,uint256)" "$USDC" "$FEES_BAL" --private-key "$PK0" --rpc-url "$RPC" >/dev/null
echo "    treasury withdraw path exercised"

echo "==> 4. Postgres + Frame service (setup, then run on :$API_PORT)"
docker compose -f "$COMPOSE" up -d postgres >/dev/null
for i in $(seq 1 30); do
  if docker compose -f "$COMPOSE" exec -T postgres pg_isready -U socialtrader -d socialtrader >/dev/null 2>&1; then break; fi
  sleep 1
  if [[ $i -eq 30 ]]; then echo "FAIL: postgres not ready"; exit 1; fi
done

if [[ -f "${ROOT}/.api.pid" ]]; then
  kill "$(cat "${ROOT}/.api.pid")" 2>/dev/null || true
  rm -f "${ROOT}/.api.pid"
fi
fuser -k "${API_PORT}/tcp" 2>/dev/null || true
sleep 1
cd "$ROOT"
API_BIN="${ROOT}/.bin/socialtrader"
mkdir -p "${ROOT}/.bin"
echo "    building service..."
go build -o "$API_BIN" ./apps/default/cmd

export DATABASE_URL
export HTTP_PORT=":${API_PORT}" PORT=":$((API_PORT + 1))"
export RUN_SERVICE_SECURELY=false OTEL_TRACES_EXPORTER=none LOG_LEVEL="${LOG_LEVEL:-info}"
export CHAIN_RPC_URL="$RPC" CHAIN_ID="$CHAIN" ADDRESSES_FILE="$ADDR_FILE"
export INDEXER_POLL_SECONDS=1 INDEXER_REORG_DEPTH=2
export CORS_ORIGINS="${CORS_ORIGINS:-http://localhost:3000}" PUBLIC_ORIGIN="$API"
export DATABASE_MIGRATION_PATH="${ROOT}/apps/default/migrations/0001"
# The service holds one key: anvil key 0, which DeployLP1 granted POOL_CREATOR_ROLE.
KEY_FILE="${ROOT}/.bin/pool-creator.key"
printf '%s\n' "$PK0" >"$KEY_FILE"
chmod 600 "$KEY_FILE"
export POOL_CREATOR_KEY_FILE="$KEY_FILE"

# Each run deploys to a fresh chain, so the database must be fresh too: a
# cursor left by a previous run points at blocks this anvil never had.
docker compose -f "$COMPOSE" exec -T postgres psql -q -U socialtrader -d socialtrader \
  -c 'DROP SCHEMA public CASCADE; CREATE SCHEMA public;' >/dev/null
echo "    running setup (migrations on a fresh schema)..."
"$API_BIN" setup >"${ROOT}/.api-setup.log" 2>&1 || { echo "FAIL: setup"; tail -40 "${ROOT}/.api-setup.log"; exit 1; }

"$API_BIN" >"${ROOT}/.api.log" 2>&1 &
echo $! >"${ROOT}/.api.pid"
for i in $(seq 1 60); do
  if [[ "$(curl -s -o /dev/null -w '%{http_code}' "$API/healthz")" == "200" ]]; then break; fi
  sleep 0.5
  if [[ $i -eq 60 ]]; then
    echo "FAIL: service did not become healthy on $API"
    tail -40 "${ROOT}/.api.log" || true
    exit 1
  fi
done
echo "    healthz OK"

echo "==> 5. API + agent surface"
# Readiness needs the database and a chain probe; give it up to 30s under load before asserting.
for i in $(seq 1 60); do
  [[ "$(curl -s -o /dev/null -w '%{http_code}' "$API/readyz")" == "200" ]] && break
  sleep 0.5
  if [[ $i -eq 60 ]]; then echo "FAIL: readyz never became 200"; curl -s "$API/readyz"; exit 1; fi
done
curl -sf "$API/openapi.yaml" | grep -q "socialtrader.v1.PoolService/ListPools"
curl -sf "$API/v1/agent" | grep -q quickstart
curl -sf "$API/v1/agent/tools" | grep -q prepare_limit_order
curl -sf "$API/v1/agent/playbook" | grep -q prepare_order
curl -sf "$API/v1/system/capabilities" | grep -q '"socialtrader_create_pool":true'
# CORS: the listed origin is reflected, any other gets no header and a refused preflight.
curl -sf -D - -o /dev/null -H "Origin: $CORS_ORIGINS" "$API/v1/agent" | grep -qi "^access-control-allow-origin: $CORS_ORIGINS"
if curl -sf -D - -o /dev/null -H "Origin: https://evil.example" "$API/v1/agent" | grep -qi "^access-control-allow-origin"; then
  echo "FAIL: unlisted origin was allowed"; exit 1
fi
[[ "$(curl -s -o /dev/null -w '%{http_code}' -X OPTIONS -H "Origin: https://evil.example" "$API/socialtrader.v1.MarketService/ListMarkets")" == "403" ]]
echo "    CORS allowlist enforced for $CORS_ORIGINS"
rpc /socialtrader.v1.MarketService/ListMarkets '{}' | grep -q S_USDC
rpc /socialtrader.v1.MarketService/GetBook '{"marketId":"S_USDC"}' | grep -q lastTradePrice
rpc /socialtrader.v1.TradingService/GetSolvency '{}' | grep -q '"ok":true'
echo "    readiness + openapi + agent + markets + book + solvency OK"

PREP=$(rpc /socialtrader.v1.TradingService/PrepareTx '{"intent":"place_limit","params":{"market":"S_USDC","side":"sell","price":"2100000","base_amount":"1000000000000000000"}}')
grep -q '"data":"0x' <<<"$PREP"
grep -qi "$BOOK" <<<"$PREP"
echo "    prepare OK (calldata targets the market's book)"

echo "==> 6. Pool: create on chain, indexed by the service, member deposits"
ROOM="room-e2e-$(date +%s)"
# CreatePool through the service is enabled (the creator key is loaded) but
# bound to a signed-in profile: an anonymous call is refused, never sent.
CODE=$(curl -s -o /dev/null -w '%{http_code}' -X POST "$API/socialtrader.v1.PoolService/CreatePool" \
  -H 'content-type: application/json' --data "{\"roomRef\":\"$ROOM\",\"marketId\":\"S_USDC\"}")
[[ "$CODE" == "401" ]] || { echo "FAIL: anonymous CreatePool returned $CODE"; exit 1; }
echo "    CreatePool enabled on the service and refused without a profile (401)"
# The e2e has no identity provider or chat, so the pool itself is created
# with the creator key through cast; the service indexes it.
cast send "$POOL_FACTORY" "createPool(bytes32,address,uint16,uint16,uint256,string)" \
  "$MID" "$A0" 1000 0 100000000000 "$ROOM" --private-key "$PK0" --rpc-url "$RPC" >/dev/null
POOL=$(cast call "$POOL_FACTORY" "poolByRoomRef(bytes32)(address)" "$(cast keccak "$ROOM")" --rpc-url "$RPC")
echo "    pool=$POOL room=$ROOM"
GOT=$(wait_rpc /socialtrader.v1.PoolService/GetPool "{\"pool\":\"$POOL\"}" "$ROOM")
grep -qi "\"leader\":\"$A0\"" <<<"$GOT"
echo "    GetPool shows the pool with its room ref and leader"

# Member A1 commits 1 USDC the way the apps do: the service prepares every
# transaction and the wallet only signs. Before the approval is mined the
# deposit cannot be prepared (FAILED_PRECONDITION), so a client can never send
# a deposit that would revert on allowance.
GATED=$(curl -s -X POST "$API/socialtrader.v1.PoolService/PreparePoolDeposit" -H 'content-type: application/json' \
  --data "{\"pool\":\"$POOL\",\"assets\":\"1000000\",\"receiver\":\"$A1\",\"owner\":\"$A1\"}")
grep -q '"code":"failed_precondition"' <<<"$GATED" || { echo "FAIL: deposit prepared without an allowance: $GATED"; exit 1; }
grep -q 'allowance' <<<"$GATED"
echo "    PreparePoolDeposit refuses until the member has approved the pool"
APPROVAL=$(rpc /socialtrader.v1.PoolService/PreparePoolApproval "{\"pool\":\"$POOL\",\"assets\":\"1000000\"}")
grep -qi "\"to\":\"$USDC\"" <<<"$APPROVAL"
cast send "$(jq -r .to <<<"$APPROVAL")" "$(jq -r .data <<<"$APPROVAL")" --private-key "$PK1" --rpc-url "$RPC" >/dev/null
DEPOSIT=$(rpc /socialtrader.v1.PoolService/PreparePoolDeposit "{\"pool\":\"$POOL\",\"assets\":\"1000000\",\"receiver\":\"$A1\",\"owner\":\"$A1\"}")
grep -qi "\"to\":\"$POOL\"" <<<"$DEPOSIT"
cast send "$(jq -r .to <<<"$DEPOSIT")" "$(jq -r .data <<<"$DEPOSIT")" --private-key "$PK1" --rpc-url "$RPC" >/dev/null
echo "    approval and deposit prepared by the service, signed by the member"
MEM=$(wait_rpc /socialtrader.v1.PoolService/GetMembership "{\"pool\":\"$POOL\",\"wallet\":\"$A1\"}" '"shares":"1000000"')
grep -q '"previewAssets"' <<<"$MEM"
echo "    GetMembership shows 1000000 shares for the member after the deposit"
rpc /socialtrader.v1.PoolService/GetPoolPerformance "{\"pool\":\"$POOL\"}" | grep -q '"formulaVersion":"pool-nav-v1"'
rpc /socialtrader.v1.PoolService/PreparePoolRedeem "{\"pool\":\"$POOL\",\"shares\":\"1000000\",\"receiver\":\"$A1\"}" | grep -qi "\"to\":\"$POOL\""
echo "    performance series + prepared redeem OK"

kill "$(cat "${ROOT}/.api.pid")" 2>/dev/null || true
rm -f "${ROOT}/.api.pid"

echo ""
echo "=========================================="
echo " E2E REVENUE PATH PASSED"
echo " fees_accrued=$FEES_BAL last=$LAST"
echo " pool=$POOL member_shares=1000000"
echo " addresses=$ADDR_FILE"
echo " service=$API agent=$API/v1/agent openapi=$API/openapi.yaml"
echo "=========================================="
