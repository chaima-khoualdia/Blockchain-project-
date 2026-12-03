package main

import (
	"fmt"

	"github.com/hyperledger/fabric-contract-api-go/v2/contractapi"
)

// CredentialRegistry lets an ACTIVE institution issue diploma credentials and lets anyone verify them.
type CredentialRegistry struct {
	contractapi.Contract
}

// IssueCredential records a new credential. The caller's org must be a registered, ACTIVE institution.
func (c *CredentialRegistry) IssueCredential(ctx contractapi.TransactionContextInterface, credentialID string, diplomaHash string, programmeCode string) error {
	id, err := normaliseCredentialID(credentialID)
	if err != nil {
		return err
	}
	hash, err := normaliseHash(diplomaHash)
	if err != nil {
		return err
	}
	if !programmeCodePattern.MatchString(programmeCode) {
		return fmt.Errorf("invalid programmeCode %q: use 1-32 letters, digits, '_' or '-'", programmeCode)
	}

	issuer, err := callerMSP(ctx)
	if err != nil {
		return err
	}
	inst, err := readInstitution(ctx, issuer)
	if err != nil {
		return fmt.Errorf("access denied: %v", err)
	}
	if inst.Status != StatusActive {
		return fmt.Errorf("access denied: institution %s is %s and cannot issue credentials", issuer, inst.Status)
	}

	existing, err := ctx.GetStub().GetState(credentialPrefix + id)
	if err != nil {
		return fmt.Errorf("failed to read world state: %v", err)
	}
	if existing != nil {
		return fmt.Errorf("credential %s already exists", id)
	}

	ts, err := txTimestamp(ctx)
	if err != nil {
		return err
	}
	cred := Credential{
		CredentialID:  id,
		DiplomaHash:   hash,
		ProgrammeCode: programmeCode,
		IssuerMSP:     issuer,
		Status:        StatusActive,
		IssuedAt:      ts,
	}
	if err := writeState(ctx, credentialPrefix+id, cred); err != nil {
		return err
	}
	return appendHistory(ctx, id, "ISSUE", "", StatusActive, "")
}

// VerifyCredential compares a hash computed off-chain with the stored one.
func (c *CredentialRegistry) VerifyCredential(ctx contractapi.TransactionContextInterface, credentialID string, diplomaHash string) (*VerificationResult, error) {
	id, err := normaliseCredentialID(credentialID)
	if err != nil {
		return nil, err
	}
	hash, err := normaliseHash(diplomaHash)
	if err != nil {
		return nil, err
	}
	cred, err := readCredential(ctx, id)
	if err != nil {
		return nil, err
	}
	return &VerificationResult{
		Match:     cred.DiplomaHash == hash,
		Status:    cred.Status,
		IssuerMSP: cred.IssuerMSP,
	}, nil
}

// GetCredential returns the on-chain record of a credential.
func (c *CredentialRegistry) GetCredential(ctx contractapi.TransactionContextInterface, credentialID string) (*Credential, error) {
	id, err := normaliseCredentialID(credentialID)
	if err != nil {
		return nil, err
	}
	return readCredential(ctx, id)
}
