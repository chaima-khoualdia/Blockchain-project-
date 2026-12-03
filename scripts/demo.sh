#!/usr/bin/env bash
# End-to-end demo of the diploma verification system (dvs) on the Fabric test-network.
#
#   network up -> deploy -> register university -> issue -> verify (VALID)
#   -> revoke -> verify (REVOKED) -> tampered hash (no match)
#
# Usage:  FABRIC_SAMPLES=~/fabric-samples ./scripts/demo.sh
set -euo pipefail

PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
FABRIC_SAMPLES="${FABRIC_SAMPLES:-$HOME/fabric-samples}"
TN="$FABRIC_SAMPLES/test-network"
CHANNEL=mychannel
CC_NAME=dvs

step() { printf '\n\033[1;34m==> %s\033[0m\n' "$*"; }
die()  { printf '\033[1;31mERROR: %s\033[0m\n' "$*" >&2; exit 1; }

# ---------- prerequisites ----------
[ -x "$TN/network.sh" ] || die "test-network not found at $TN (set FABRIC_SAMPLES)"
export PATH="$FABRIC_SAMPLES/bin:$PATH"
export FABRIC_CFG_PATH="$FABRIC_SAMPLES/config"
for tool in docker go jq peer sha256sum openssl; do
  command -v "$tool" >/dev/null || die "'$tool' is not installed or not on PATH"
done

# ---------- 1. network up ----------
step "1. Starting the test-network (Org1 = Ministry, Org2 = University)"
cd "$TN"
BFT_FLAG=""
if grep -q -- '-bft' network.sh; then
  BFT_FLAG="-bft"
  echo "This test-network supports BFT ordering: using -bft"
else
  echo "This test-network has no -bft option: using the default (Raft) orderer"
fi
./network.sh down
./network.sh up createChannel -c "$CHANNEL" $BFT_FLAG

# ---------- 2. deploy ----------
step "2. Deploying chaincode '$CC_NAME'"
# Copy the chaincode to a path without spaces; network.sh does not handle spaces well.
CC_SRC="$(mktemp -d)/dvs"
cp -r "$PROJECT_DIR/chaincode/dvs" "$CC_SRC"
(cd "$CC_SRC" && go mod tidy)
./network.sh deployCC -c "$CHANNEL" -ccn "$CC_NAME" -ccp "$CC_SRC" -ccl go

# ---------- peer CLI helpers ----------
export CORE_PEER_TLS_ENABLED=true
ORDERER_CA="$TN/organizations/ordererOrganizations/example.com/tlsca/tlsca.example.com-cert.pem"
ORG1_CA="$TN/organizations/peerOrganizations/org1.example.com/tlsca/tlsca.org1.example.com-cert.pem"
ORG2_CA="$TN/organizations/peerOrganizations/org2.example.com/tlsca/tlsca.org2.example.com-cert.pem"

as_ministry() {
  export CORE_PEER_LOCALMSPID=Org1MSP
  export CORE_PEER_ADDRESS=localhost:7051
  export CORE_PEER_TLS_ROOTCERT_FILE="$ORG1_CA"
  export CORE_PEER_MSPCONFIGPATH="$TN/organizations/peerOrganizations/org1.example.com/users/Admin@org1.example.com/msp"
}
as_university() {
  export CORE_PEER_LOCALMSPID=Org2MSP
  export CORE_PEER_ADDRESS=localhost:9051
  export CORE_PEER_TLS_ROOTCERT_FILE="$ORG2_CA"
  export CORE_PEER_MSPCONFIGPATH="$TN/organizations/peerOrganizations/org2.example.com/users/Admin@org2.example.com/msp"
}
# invoke FUNCTION ARG... : submit a transaction endorsed by both orgs
invoke() {
  local fn="$1"; shift
  peer chaincode invoke -o localhost:7050 --ordererTLSHostnameOverride orderer.example.com \
    --tls --cafile "$ORDERER_CA" -C "$CHANNEL" -n "$CC_NAME" \
    --peerAddresses localhost:7051 --tlsRootCertFiles "$ORG1_CA" \
    --peerAddresses localhost:9051 --tlsRootCertFiles "$ORG2_CA" \
    --waitForEvent -c "$(jq -nc --arg fn "$fn" '{function: $fn, Args: $ARGS.positional}' --args "$@")"
}
# query FUNCTION ARG... : evaluate on the current peer, prints the JSON result
query() {
  local fn="$1"; shift
  peer chaincode query -C "$CHANNEL" -n "$CC_NAME" \
    -c "$(jq -nc --arg fn "$fn" '{function: $fn, Args: $ARGS.positional}' --args "$@")"
}
# verify HASH : prints VALID / REVOKED / SUSPENDED / NO MATCH
verify() {
  local result
  result="$(query CredentialRegistry:VerifyCredential "$CRED_ID" "$1")"
  echo "on-chain answer: $result" >&2
  if [ "$(jq -r .match <<<"$result")" != "true" ]; then echo "NO MATCH"
  elif [ "$(jq -r .status <<<"$result")" = "ACTIVE" ]; then echo "VALID"
  else jq -r .status <<<"$result"
  fi
}
expect() { # expect ACTUAL EXPECTED
  if [ "$1" = "$2" ]; then echo "Result: $1 (as expected)"; else die "expected $2, got $1"; fi
}

# ---------- 3. register university ----------
step "3. Ministry (Org1) registers the University (Org2)"
as_ministry
invoke InstitutionRegistry:RegisterInstitution Org2MSP "Demo University"
query InstitutionRegistry:GetInstitution Org2MSP | jq .

# ---------- 4. issue ----------
step "4. University prepares the diploma off-chain and issues the credential"
OFFCHAIN="$(mktemp -d)"
CRED_ID="$(cat /proc/sys/kernel/random/uuid)"
SALT="$(openssl rand -hex 32)"
printf '%s' '{"student":"Jane Doe","dateOfBirth":"2001-04-12","programme":"CS-MSC","grade":"Distinction","year":2026}' > "$OFFCHAIN/diploma.json"
printf '%s' "$SALT" > "$OFFCHAIN/salt.txt"
HASH="$(cat "$OFFCHAIN/diploma.json" "$OFFCHAIN/salt.txt" | sha256sum | cut -d' ' -f1)"
echo "Off-chain files (kept by the university): $OFFCHAIN"
echo "credentialId = $CRED_ID"
echo "diplomaHash  = $HASH"

as_university
invoke CredentialRegistry:IssueCredential "$CRED_ID" "$HASH" CS-MSC
query CredentialRegistry:GetCredential "$CRED_ID" | jq .

# ---------- 5. verify ----------
step "5. An employer verifies the diploma they were given (diploma.json + salt)"
expect "$(verify "$HASH")" "VALID"

# ---------- 6. revoke ----------
step "6. University revokes the credential (reason: ADMIN_ERROR)"
invoke RevocationManager:RevokeCredential "$CRED_ID" ADMIN_ERROR
query RevocationManager:GetHistory "$CRED_ID" | jq .

# ---------- 7. verify again ----------
step "7. Verifying again"
expect "$(verify "$HASH")" "REVOKED"

# ---------- 8. tampered diploma ----------
step "8. Someone changes the grade in the diploma JSON and tries to verify it"
sed 's/"Distinction"/"First Class"/' "$OFFCHAIN/diploma.json" > "$OFFCHAIN/tampered.json"
TAMPERED_HASH="$(cat "$OFFCHAIN/tampered.json" "$OFFCHAIN/salt.txt" | sha256sum | cut -d' ' -f1)"
expect "$(verify "$TAMPERED_HASH")" "NO MATCH"

step "Demo finished. Stop the network with: (cd $TN && ./network.sh down)"
