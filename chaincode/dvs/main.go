// Chaincode "dvs" — Diploma Verification System.
// One chaincode, three contracts:
//
//	InstitutionRegistry, CredentialRegistry, RevocationManager.
package main

import (
	"log"

	"github.com/hyperledger/fabric-contract-api-go/v2/contractapi"
)

func main() {
	institutions := &InstitutionRegistry{}
	institutions.Name = "InstitutionRegistry"

	credentials := &CredentialRegistry{}
	credentials.Name = "CredentialRegistry"

	revocations := &RevocationManager{}
	revocations.Name = "RevocationManager"

	cc, err := contractapi.NewChaincode(institutions, credentials, revocations)
	if err != nil {
		log.Panicf("error creating dvs chaincode: %v", err)
	}
	if err := cc.Start(); err != nil {
		log.Panicf("error starting dvs chaincode: %v", err)
	}
}
