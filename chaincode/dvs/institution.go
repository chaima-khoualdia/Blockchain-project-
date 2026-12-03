package main

import (
	"fmt"
	"strings"

	"github.com/hyperledger/fabric-contract-api-go/v2/contractapi"
)

// InstitutionRegistry lets the Ministry register universities and suspend or re-activate them.
type InstitutionRegistry struct {
	contractapi.Contract
}

// RegisterInstitution registers a university as ACTIVE. Ministry only.
func (c *InstitutionRegistry) RegisterInstitution(ctx contractapi.TransactionContextInterface, mspID string, name string) error {
	if err := requireMinistry(ctx, "register an institution"); err != nil {
		return err
	}

	mspID = strings.TrimSpace(mspID)
	name = strings.TrimSpace(name)
	if err := validateMspID(mspID); err != nil {
		return err
	}
	if mspID == MinistryMSP {
		return fmt.Errorf("the Ministry (%s) cannot register itself as an institution", MinistryMSP)
	}
	if name == "" || len(name) > 128 {
		return fmt.Errorf("invalid name: must be 1-128 characters")
	}

	existing, err := ctx.GetStub().GetState(institutionPrefix + mspID)
	if err != nil {
		return fmt.Errorf("failed to read world state: %v", err)
	}
	if existing != nil {
		return fmt.Errorf("institution %s is already registered", mspID)
	}

	ts, err := txTimestamp(ctx)
	if err != nil {
		return err
	}
	return writeState(ctx, institutionPrefix+mspID, Institution{
		MspID:        mspID,
		Name:         name,
		Status:       StatusActive,
		RegisteredAt: ts,
	})
}

// SetInstitutionStatus sets an institution to ACTIVE or SUSPENDED. Ministry only.
func (c *InstitutionRegistry) SetInstitutionStatus(ctx contractapi.TransactionContextInterface, mspID string, status string) error {
	if err := requireMinistry(ctx, "change an institution's status"); err != nil {
		return err
	}
	if status != StatusActive && status != StatusSuspended {
		return fmt.Errorf("invalid status %q: must be ACTIVE or SUSPENDED", status)
	}

	inst, err := readInstitution(ctx, strings.TrimSpace(mspID))
	if err != nil {
		return err
	}
	inst.Status = status
	return writeState(ctx, institutionPrefix+inst.MspID, inst)
}

// GetInstitution returns a registered institution.
func (c *InstitutionRegistry) GetInstitution(ctx contractapi.TransactionContextInterface, mspID string) (*Institution, error) {
	return readInstitution(ctx, strings.TrimSpace(mspID))
}

// requireMinistry fails unless the caller belongs to the Ministry's MSP.
func requireMinistry(ctx contractapi.TransactionContextInterface, action string) error {
	caller, err := callerMSP(ctx)
	if err != nil {
		return err
	}
	if caller != MinistryMSP {
		return fmt.Errorf("access denied: only the Ministry (%s) can %s, caller is %s", MinistryMSP, action, caller)
	}
	return nil
}
