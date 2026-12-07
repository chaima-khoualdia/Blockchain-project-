package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hyperledger/fabric-contract-api-go/v2/contractapi"
)

// MinistryMSP is the MSP ID of the Ministry of Higher Education (test-network Org1).
const MinistryMSP = "Org1MSP"

// Statuses used for institutions and credentials.
const (
	StatusActive    = "ACTIVE"
	StatusSuspended = "SUSPENDED"
	StatusRevoked   = "REVOKED" // credentials only
)

// Key prefixes in the world state.
const (
	institutionPrefix = "INST_"
	credentialPrefix  = "CRED_"
	historyPrefix     = "HIST_"
)

// Input formats.
var (
	mspIDPattern         = regexp.MustCompile(`^[A-Za-z0-9.-]{1,64}$`)
	uuidPattern          = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	sha256Pattern        = regexp.MustCompile(`^[0-9a-f]{64}$`)
	programmeCodePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)
)

var allowedReasonCodes = map[string]bool{
	"ADMIN_ERROR":    true,
	"ISSUANCE_ERROR": true,
	"INVESTIGATION":  true,
	"LEGAL_ORDER":    true,
}

// Institution is a registered organisation that may issue diplomas.
type Institution struct {
	MspID        string `json:"mspId"`
	Name         string `json:"name"`
	Status       string `json:"status"`
	RegisteredAt string `json:"registeredAt"`
}

// Credential is the on-chain part of a diploma. It contains no personal data.
type Credential struct {
	CredentialID  string `json:"credentialId"`
	DiplomaHash   string `json:"diplomaHash"`
	ProgrammeCode string `json:"programmeCode"`
	IssuerMSP     string `json:"issuerMsp"`
	Status        string `json:"status"`
	IssuedAt      string `json:"issuedAt"`
}

// HistoryRecord describes one status change of a credential.k
type HistoryRecord struct {
	Action     string `json:"action"`
	OldStatus  string `json:"oldStatus,omitempty" metadata:",optional"` // empty for ISSUE
	NewStatus  string `json:"newStatus"`
	ReasonCode string `json:"reasonCode,omitempty" metadata:",optional"` // empty for ISSUE and REINSTATE
	ActorMSP   string `json:"actorMsp"`
	TxID       string `json:"txId"`
	Timestamp  string `json:"timestamp"`
}

// VerificationResult is returned by CredentialRegistry.VerifyCredential.
// Match has no omitempty: a false result must still appear in the JSON.
type VerificationResult struct {
	Match     bool   `json:"match"`
	Status    string `json:"status"`
	IssuerMSP string `json:"issuerMsp"`
}

// ---------- helpers shared by the three contracts ----------

// callerMSP returns the MSP ID of the submitting client (never taken from a parameter).
func callerMSP(ctx contractapi.TransactionContextInterface) (string, error) {
	msp, err := ctx.GetClientIdentity().GetMSPID()
	if err != nil {
		return "", fmt.Errorf("failed to read caller MSP ID: %v", err)
	}
	return msp, nil
}

// txTimestamp returns the transaction timestamp (same on every endorsing peer).
func txTimestamp(ctx contractapi.TransactionContextInterface) (string, error) {
	ts, err := ctx.GetStub().GetTxTimestamp()
	if err != nil {
		return "", fmt.Errorf("failed to read transaction timestamp: %v", err)
	}
	return ts.AsTime().UTC().Format(time.RFC3339), nil
}

// readState loads a JSON value. It returns false if the key does not exist.
func readState(ctx contractapi.TransactionContextInterface, key string, out interface{}) (bool, error) {
	data, err := ctx.GetStub().GetState(key)
	if err != nil {
		return false, fmt.Errorf("failed to read %s from world state: %v", key, err)
	}
	if data == nil {
		return false, nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return false, fmt.Errorf("failed to decode %s: %v", key, err)
	}
	return true, nil
}

// writeState stores a value as JSON.
func writeState(ctx contractapi.TransactionContextInterface, key string, value interface{}) error {
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("failed to encode %s: %v", key, err)
	}
	if err := ctx.GetStub().PutState(key, data); err != nil {
		return fmt.Errorf("failed to write %s to world state: %v", key, err)
	}
	return nil
}

func readInstitution(ctx contractapi.TransactionContextInterface, mspID string) (*Institution, error) {
	var inst Institution
	found, err := readState(ctx, institutionPrefix+mspID, &inst)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("institution %s is not registered", mspID)
	}
	return &inst, nil
}

func readCredential(ctx contractapi.TransactionContextInterface, credentialID string) (*Credential, error) {
	var cred Credential
	found, err := readState(ctx, credentialPrefix+credentialID, &cred)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("credential %s does not exist", credentialID)
	}
	return &cred, nil
}

// appendHistory adds one record to the credential's history list.
func appendHistory(ctx contractapi.TransactionContextInterface, credentialID, action, oldStatus, newStatus, reasonCode string) error {
	actor, err := callerMSP(ctx)
	if err != nil {
		return err
	}
	ts, err := txTimestamp(ctx)
	if err != nil {
		return err
	}

	history := []HistoryRecord{}
	if _, err := readState(ctx, historyPrefix+credentialID, &history); err != nil {
		return err
	}
	history = append(history, HistoryRecord{
		Action:     action,
		OldStatus:  oldStatus,
		NewStatus:  newStatus,
		ReasonCode: reasonCode,
		ActorMSP:   actor,
		TxID:       ctx.GetStub().GetTxID(),
		Timestamp:  ts,
	})
	return writeState(ctx, historyPrefix+credentialID, history)
}

// ---------- input validation ----------

func validateMspID(mspID string) error {
	if !mspIDPattern.MatchString(mspID) {
		return fmt.Errorf("invalid mspId %q: use 1-64 letters, digits, '.' or '-'", mspID)
	}
	return nil
}

func normaliseCredentialID(id string) (string, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	if !uuidPattern.MatchString(id) {
		return "", fmt.Errorf("invalid credentialId %q: must be a UUID", id)
	}
	return id, nil
}

func normaliseHash(hash string) (string, error) {
	hash = strings.ToLower(strings.TrimSpace(hash))
	if !sha256Pattern.MatchString(hash) {
		return "", fmt.Errorf("invalid diplomaHash: must be 64 hexadecimal characters (SHA-256)")
	}
	return hash, nil
}

func validateReasonCode(code string) error {
	if !allowedReasonCodes[code] {
		return fmt.Errorf("invalid reasonCode %q: must be ADMIN_ERROR, ISSUANCE_ERROR, INVESTIGATION or LEGAL_ORDER", code)
	}
	return nil
}
