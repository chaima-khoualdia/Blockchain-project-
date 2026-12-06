# Diploma Verification System (DVS) on Hyperledger Fabric

**Authors:** Ranim Aloui, Chaima Khoualdia, Tasnim BenDhia · **Course:** Blockchain Systems (IT440), Tunis Business School · **Professor:** Mariem Thaalbi · **Date:** December 2026

A small university project. The Ministry of Higher Education registers universities, universities issue diploma credentials, and anyone on the channel can verify a diploma. No personal data is stored on the ledger.

| Fabric org | Role |
|---|---|
| `Org1MSP` | Ministry of Higher Education |
| `Org2MSP` | University |

One Go chaincode, `dvs` (fabric-contract-api-go v2), contains 3 contracts:

| Contract | Functions | Who may call |
|---|---|---|
| `InstitutionRegistry` | `RegisterInstitution(mspId, name)`, `SetInstitutionStatus(mspId, status)` | Ministry only (it cannot register itself) |
| | `GetInstitution(mspId)` | anyone |
| `CredentialRegistry` | `IssueCredential(credentialId, diplomaHash, programmeCode)` | a registered, ACTIVE institution |
| | `VerifyCredential(credentialId, diplomaHash)` → `{match, status, issuerMsp}`, `GetCredential(credentialId)` | anyone |
| `RevocationManager` | `RevokeCredential(credentialId, reasonCode)` | issuing university or Ministry |
| | `SuspendCredential(credentialId, reasonCode)`, `ReinstateCredential(credentialId)` | issuing university only |
| | `GetHistory(credentialId)` | anyone |

The caller's org always comes from `GetClientIdentity().GetMSPID()`, never from a parameter.

Credential states: `ACTIVE ⇄ SUSPENDED`, and `ACTIVE → REVOKED` or `SUSPENDED → REVOKED`. REVOKED is final. Revoking from SUSPENDED means the Ministry can still revoke a credential that a university suspended and never reinstated. Every change, including the first issue, adds a history record: action, old and new status, reason code, actor MSP, tx ID and tx timestamp.

## On-chain vs off-chain

| Where | What |
|---|---|
| **On-chain** (world state) | `credentialId` (random UUID), `diplomaHash`, `programmeCode`, `issuerMsp`, status, issue timestamp, status history; institutions (MSP ID, name, status) |
| **Off-chain** (kept by the university, handed to the graduate) | the diploma JSON (name, date of birth, grades, …) and the random `salt` |

`diplomaHash = SHA-256(diploma JSON bytes + salt)`, written as 64 lowercase hex characters.

**Why**
- A ledger is replicated to every peer and cannot be erased, so personal data must not go on it. This follows privacy law such as GDPR and its right to erasure.
- The hash lets a verifier check that the diploma they were shown is exactly the one that was issued. If any byte changes, the hash changes (see step 8 of the demo).
- The salt stops anyone from guessing a diploma by hashing likely values (name + programme + grade) and comparing the result with the ledger.
- The UUID is random, so it reveals nothing about the student.

To verify, the graduate gives the employer `diploma.json` and `salt`. The employer computes the hash and calls `VerifyCredential`. A diploma is genuine when `match = true` and `status = ACTIVE`.

## Prerequisites

Run everything on Linux, or in **WSL 2 (Ubuntu)** on Windows:

- Docker with Docker Compose
- Go 1.26 or newer, `jq`, `openssl`, `git`, `curl`. The chaincode pins `fabric-contract-api-go v2.2.2` so that `go.mod` needs only Go 1.26.0. The Fabric 3.1 `ccenv` build image has Go 1.26.4. Newer contract-api versions need Go 1.26.7, which makes every chaincode build download a Go toolchain.
- fabric-samples with the Fabric 3.x binaries and Docker images:
  ```bash
  cd ~
  curl -sSLO https://raw.githubusercontent.com/hyperledger/fabric/main/scripts/install-fabric.sh
  chmod +x install-fabric.sh
  ./install-fabric.sh docker samples binary     # creates ~/fabric-samples
  ```

## Run the unit tests

```bash
cd chaincode/dvs
go mod tidy        # first time only: downloads dependencies
go test ./...
```

The tests use hand-written mocks (`mocks_test.go`): an in-memory world state, a fixed caller MSP, and a tx ID and timestamp for each transaction. They cover:

- the happy paths (register, issue, verify, revoke, suspend and reinstate, history)
- the Ministry revoking a suspended credential (it cannot reinstate it)
- the Ministry trying to register itself as an institution
- a wrong org trying to issue or revoke
- a duplicate credential
- a suspended institution trying to issue
- revoking twice
- a tampered hash
- invalid input

## Run the demo

```bash
FABRIC_SAMPLES=~/fabric-samples bash scripts/demo.sh
```

The script runs these steps:

1. Network up, with a channel `mychannel`.
2. Deploy `dvs`.
3. The Ministry registers `Org2MSP`.
4. The university creates the diploma JSON and salt off-chain, hashes them and issues the credential.
5. Verify → **VALID**.
6. Revoke (`ADMIN_ERROR`).
7. Verify → **REVOKED**.
8. Verify with a tampered diploma (grade changed) → **NO MATCH**.

The script stops with an error if any result is not the one expected. To stop the network afterwards: `cd ~/fabric-samples/test-network && ./network.sh down`.

**Ordering service:** the script checks whether the installed `network.sh` supports `-bft`, which Fabric 3.x test-network does. If it does, it starts a BFT ordering service. If not, it uses the default Raft orderer and prints a message saying so.

## Security audit

After deployment the chaincode was frozen (the code in `chaincode/dvs` is the deployed version) and two contracts were audited: `CredentialRegistry` (`credential.go`) and `RevocationManager` (`revocation.go`). The full audit, with the code before and after each fix, is in the project report.

| Activity | Tools | Result |
|---|---|---|
| AI auditing (4 adversarial scenarios per contract) | Cline, Kilo Code, Google Gemini | 8 / 8 scenarios blocked or handled. Best tool: **Cline** (code-grounded, ran the tests, no factual errors) |
| Dynamic testing | `go test` | 12 / 12 unit tests pass |
| Static analysis (SAST) | `gosec` | 0 issues in the 5 source files |
| Dependency scan | `govulncheck` | 0 vulnerabilities in code the chaincode calls |
| Manual threat analysis | -- | 5 design-level threats found that the tools did not report |

Threats found and the proposed fixes (not applied to the deployed chaincode):

| ID | Contract | Threat | Proposed fix |
|---|---|---|---|
| T1 | CredentialRegistry | Status and issuer disclosed to anyone who knows a credential ID | Return status only when the hash matches; `GetCredential` for issuer or Ministry only |
| T2 | CredentialRegistry | Same diploma hash can be anchored again under a new ID (revocation bypass) | Index `HASH_<diplomaHash>`; refuse a hash already anchored |
| T3 | RevocationManager | One identity can revoke a diploma alone, irreversibly | Two-person rule: `RevokeCredential` opens a request, `ConfirmRevocation` by a different identity |
| T4 | RevocationManager | Unlimited suspend/reinstate cycles grow the history without bound | Cap of 50 history records per credential |
| T5 | RevocationManager | History (reason codes, actors) readable by every member | `GetHistory` for issuer or Ministry only |

Run the static tools yourself:

```bash
cd chaincode/dvs
go install github.com/securego/gosec/v2/cmd/gosec@latest
go install golang.org/x/vuln/cmd/govulncheck@latest
gosec ./...
govulncheck ./...
```

## Project layout

```
chaincode/dvs/
  main.go          starts the chaincode with the 3 contracts
  common.go        data types, shared helpers, input validation
  institution.go   InstitutionRegistry
  credential.go    CredentialRegistry
  revocation.go    RevocationManager
  mocks_test.go    mock stub / identity / context
  dvs_test.go      unit tests
scripts/demo.sh    end-to-end demo
```

## Design notes

- Timestamps come from `GetTxTimestamp()`, never `time.Now()`. Every endorsing peer must compute the same result.
- `credentialId` must be a UUID. `diplomaHash` must be 64 hex characters. Both are stored in lowercase.
- `reasonCode` must be a short uppercase code such as `ADMIN_ERROR` or `FRAUD`. Free text is rejected, so no personal data can be stored this way.
- The demo uses the test-network's default endorsement policy (majority), so every transaction is endorsed by both orgs.

## Future work

- Keep a history of institution status changes (who suspended or re-activated a university, when, and why), the same way credentials have one. Today `SetInstitutionStatus` only overwrites the current status.
- Release the hardened versions of `credential.go` and `revocation.go` proposed by the security audit (T1 to T5), with a unit test for each fix.

- Keep a history of institution status changes (who suspended or re-activated a university, when, and why), the same way credentials have one. Today `SetInstitutionStatus` only overwrites the current status.
