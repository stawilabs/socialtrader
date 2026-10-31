#!/usr/bin/env bash
# Boot local anvil + deploy LP-1.0 + write addresses + start API.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
export PATH="${HOME}/.foundry/bin:${PATH}"

ANVIL_PORT="${ANVIL_PORT:-8545}"
API_PORT="${API_PORT:-8080}"
ADDR_FILE="${ROOT}/contracts/deployments/local/addresses.json"

mkdir -p "$(dirname "$ADDR_FILE")"

if ! curl -s -X POST "http://127.0.0.1:${ANVIL_PORT}" -H 'content-type: application/json' \
  --data '{"jsonrpc":"2.0","method":"eth_chainId","params":[],"id":1}' >/dev/null 2>&1; then
  echo "Starting anvil on :${ANVIL_PORT}..."
  anvil --port "$ANVIL_PORT" --chain-id 31337 >"${ROOT}/.anvil.log" 2>&1 &
  echo $! >"${ROOT}/.anvil.pid"
  sleep 1
else
  echo "Anvil already running on :${ANVIL_PORT}"
fi

# Default anvil account #0
ADMIN="${ADMIN:-0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266}"
PK="${PRIVATE_KEY:-0xac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80}"

echo "Deploying LP-1.0..."
cd "${ROOT}/contracts"
OUT=$(forge script script/DeployLP1.s.sol:DeployLP1 \
  --rpc-url "http://127.0.0.1:${ANVIL_PORT}" \
  --private-key "$PK" \
  --broadcast \
  -vv 2>&1)
echo "$OUT" | tail -40

# Parse addresses from broadcast run-latest or console — use cast from broadcast JSON
BROADCAST=$(ls -t broadcast/DeployLP1.s.sol/31337/run-*.json 2>/dev/null | head -1 || true)
if [[ -z "${BROADCAST}" ]]; then
  echo "ERROR: no broadcast file; deploy failed"
  exit 1
fi

python3 - <<'PY' "$BROADCAST" "$ADDR_FILE" "$ADMIN"
import json, sys, hashlib
broadcast_path, out_path, admin = sys.argv[1], sys.argv[2], sys.argv[3]
data = json.load(open(broadcast_path))
txs = data.get("transactions", [])
# Map created contracts by contractName
created = {}
for t in txs:
    if t.get("contractName") and t.get("contractAddress"):
        created[t["contractName"]] = t["contractAddress"]
# Also from receipts additionalContracts
for t in txs:
    for a in t.get("additionalContracts") or []:
        if a.get("contractName") and a.get("address"):
            created[a["contractName"]] = a["address"]

# Fallback: ordered creates from transactionType CREATE
creates = [t for t in txs if t.get("transactionType") == "CREATE" or t.get("contractAddress")]
# Prefer named
def g(*names):
    for n in names:
        if n in created:
            return created[n]
    return None

# MockERC20 deployed twice — order from script: FeatureGate, NoopHook, AssetVault, USDC, wS, FeeRouter, MarketRegistry, OrderBook
ordered = []
for t in txs:
    addr = t.get("contractAddress")
    name = t.get("contractName")
    if addr and name:
        ordered.append((name, addr))

# Collect MockERC20s in order
mocks = [a for n,a in ordered if n == "MockERC20"]
usdc = mocks[0] if len(mocks) > 0 else None
ws = mocks[1] if len(mocks) > 1 else None

contracts = {
    "FeatureGate": g("FeatureGate"),
    "NoopHook": g("NoopHook"),
    "AssetVault": g("AssetVault"),
    "FeeRouter": g("FeeRouter"),
    "MarketRegistry": g("MarketRegistry"),
    "OrderBook": g("OrderBook"),
    "USDC": usdc,
    "wS": ws,
    "Treasury": admin,
    "Admin": admin,
}
# fill missing OrderBook etc from ordered list by position if needed
if not contracts["OrderBook"]:
    for n,a in ordered:
        if n == "OrderBook":
            contracts["OrderBook"] = a

market_id = "0x" + hashlib.sha256(b"S_USDC").hexdigest()
# keccak256("S_USDC") — use python pysha3 if available; else leave empty and API uses OrderBook key
try:
    from eth_hash.auto import keccak
    market_id = "0x" + keccak(text="S_USDC").hex()
except Exception:
    try:
        import sha3
        k = sha3.keccak_256()
        k.update(b"S_USDC")
        market_id = "0x" + k.hexdigest()
    except Exception:
        # hardcode keccak256("S_USDC")
        market_id = "0x" + __import__("subprocess").check_output(
            ["cast", "keccak", "S_USDC"], text=True
        ).strip()[2:]

out = {
    "chainId": 31337,
    "network": "anvil",
    "contracts": {k: v for k, v in contracts.items() if v},
    "markets": {
        "S_USDC": {
            "marketId": market_id if not market_id.startswith("0x0x") else market_id,
            "base": "wS",
            "quote": "USDC",
            "orderBook": contracts.get("OrderBook"),
        }
    },
}
# normalize market id
if out["markets"]["S_USDC"]["marketId"] and not out["markets"]["S_USDC"]["marketId"].startswith("0x"):
    out["markets"]["S_USDC"]["marketId"] = "0x" + out["markets"]["S_USDC"]["marketId"]

import os
os.makedirs(os.path.dirname(out_path), exist_ok=True)
json.dump(out, open(out_path, "w"), indent=2)
print("Wrote", out_path)
print(json.dumps(out, indent=2))
PY

echo "Building Hugo marketing site..."
(cd "${ROOT}/website" && hugo --minify) || true

echo "Starting API on :${API_PORT}..."
cd "${ROOT}/services/api"
export HTTP_ADDR=":${API_PORT}"
export CHAIN_ID=31337
export RPC_URL="http://127.0.0.1:${ANVIL_PORT}"
export ADDRESSES_FILE="$ADDR_FILE"
export MARKETING_DIR="${ROOT}/website/public"
go run ./cmd/api >"${ROOT}/.api.log" 2>&1 &
echo $! >"${ROOT}/.api.pid"
sleep 1
curl -s "http://127.0.0.1:${API_PORT}/healthz" || true
echo ""
echo "MVP ready:"
echo "  Marketing: http://127.0.0.1:${API_PORT}/www/"
echo "  Agent:     http://127.0.0.1:${API_PORT}/v1/agent"
echo "  API:       http://127.0.0.1:${API_PORT}/v1/system/status"
echo "  Flutter:   cd apps/socialtrader && flutter run -d chrome --dart-define=API_BASE_URL=http://127.0.0.1:${API_PORT}"
echo "  RPC:       http://127.0.0.1:${ANVIL_PORT}"
echo "  Anvil key0: ${PK}"
echo "  Addresses: ${ADDR_FILE}"
