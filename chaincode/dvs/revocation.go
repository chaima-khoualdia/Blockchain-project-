package main

import (
	"fmt"

	"github.com/hyperledger/fabric-contract-api-go/v2/contractapi"
)

// RevocationManager changes the status of credentials and keeps their history.
//
//	ACTIVE    --Revoke (issuer or Ministry)--> REVOKED   (final)
//	SUSPENDED --Revoke (issuer or Ministry)--> REVOKED   (final)
//	ACTIVE    --Suspend (issuer)-------------> SUSPENDED
//	SUSPENDED --Reinstate (issuer)-----------> ACTIVE
type RevocationManager struct {
	contractapi.Contract
}

// RevokeCredential permanently revokes an ACTIVE or SUSPENDED credential. Issuing university or Ministry.
// Allowing SUSPENDED means the Ministry can still revoke a credential that the university suspended
// and never reinstated (the Ministry cannot reinstate).
func (c *RevocationManager) RevokeCredential(ctx contractapi.TransactionContextInterface, credentialID string, reasonCode string) error {
	if err := validateReasonCode(reasonCode); err != nil {
		return err
	}
	cred, err := loadForChange(ctx, credentialID, true)
	if err != nil {
		return err
	}
	if cred.Status != StatusActive && cred.Status != StatusSuspended {
		return fmt.Errorf("cannot revoke credential %s: status is %s, expected ACTIVE or SUSPENDED", cred.CredentialID, cred.Status)
	}
	return changeStatus(ctx, cred, "REVOKE", StatusRevoked, reasonCode)
}

// SuspendCredential temporarily suspends an ACTIVE credential. Issuing university only.
func (c *RevocationManager) SuspendCredential(ctx contractapi.TransactionContextInterface, credentialID string, reasonCode string) error {
	if err := validateReasonCode(reasonCode); err != nil {
		return err
	}
	cred, err := loadForChange(ctx, credentialID, false)
	if err != nil {
		return err
	}
	if cred.Status != StatusActive {
		return fmt.Errorf("cannot suspend credential %s: status is %s, expected ACTIVE", cred.CredentialID, cred.Status)
	}
	return changeStatus(ctx, cred, "SUSPEND", StatusSuspended, reasonCode)
}

// ReinstateCredential moves a SUSPENDED credential back to ACTIVE. Issuing university only.
func (c *RevocationManager) ReinstateCredential(ctx contractapi.TransactionContextInterface, credentialID string) error {
	cred, err := loadForChange(ctx, credentialID, false)
	if err != nil {
		return err
	}
	if cred.Status != StatusSuspended {
		return fmt.Errorf("cannot reinstate credential %s: status is %s, expected SUSPENDED", cred.CredentialID, cred.Status)
	}
	return changeStatus(ctx, cred, "REINSTATE", StatusActive, "")
}

// GetHistory returns every status change of a credential, oldest first.
func (c *RevocationManager) GetHistory(ctx contractapi.TransactionContextInterface, credentialID string) ([]HistoryRecord, error) {
	id, err := normaliseCredentialID(credentialID)
	if err != nil {
		return nil, err
	}
	history := []HistoryRecord{}
	found, err := readState(ctx, historyPrefix+id, &history)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("credential %s does not exist", id)
	}
	return history, nil
}

// loadForChange reads a credential and checks that the caller may change it:
// the issuing university always, the Ministry only if ministryAllowed.
// A REVOKED credential can never change again.
func loadForChange(ctx contractapi.TransactionContextInterface, credentialID string, ministryAllowed bool) (*Credential, error) {
	id, err := normaliseCredentialID(credentialID)
	if err != nil {
		return nil, err
	}
	cred, err := readCredential(ctx, id)
	if err != nil {
		return nil, err
	}

	caller, err := callerMSP(ctx)
	if err != nil {
		return nil, err
	}
	isIssuer := caller == cred.IssuerMSP
	isMinistry := ministryAllowed && caller == MinistryMSP
	if !isIssuer && !isMinistry {
		return nil, fmt.Errorf("access denied: %s is not allowed to change credential %s issued by %s", caller, id, cred.IssuerMSP)
	}

	if cred.Status == StatusRevoked {
		return nil, fmt.Errorf("credential %s is already revoked; REVOKED is final", id)
	}
	return cred, nil
}

// changeStatus saves the new status and appends a history record.
func changeStatus(ctx contractapi.TransactionContextInterface, cred *Credential, action, newStatus, reasonCode string) error {
	oldStatus := cred.Status
	cred.Status = newStatus
	if err := writeState(ctx, credentialPrefix+cred.CredentialID, cred); err != nil {
		return err
	}
	return appendHistory(ctx, cred.CredentialID, action, oldStatus, newStatus, reasonCode)
}
