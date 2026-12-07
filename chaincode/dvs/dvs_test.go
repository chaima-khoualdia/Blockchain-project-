package main

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

const (
	ministry   = "Org1MSP"
	university = "Org2MSP"
	otherUni   = "Org3MSP"
	credID     = "3f2b8c1e-9a4d-4e7b-8c2a-1d5e6f7a8b9c"
	programme  = "CS-MSC"
)

var (
	institutions = &InstitutionRegistry{}
	credentials  = &CredentialRegistry{}
	revocations  = &RevocationManager{}
)

// hashOf mimics what the university does off-chain: SHA-256(diploma JSON + salt).
func hashOf(diplomaJSON, salt string) string {
	sum := sha256.Sum256([]byte(diplomaJSON + salt))
	return hex.EncodeToString(sum[:])
}

var goodHash = hashOf(`{"student":"Alice","grade":"A"}`, "c0ffee")

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func fails(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected an error containing %q, got nil", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("expected an error containing %q, got %q", want, err.Error())
	}
}

// withUniversity returns a ledger where the Ministry has registered Org2MSP.
func withUniversity(t *testing.T) *testLedger {
	t.Helper()
	l := newLedger()
	ok(t, institutions.RegisterInstitution(l.as(ministry), university, "Demo University"))
	return l
}

// withCredential also has Org2MSP issue one credential.
func withCredential(t *testing.T) *testLedger {
	t.Helper()
	l := withUniversity(t)
	ok(t, credentials.IssueCredential(l.as(university), credID, goodHash, programme))
	return l
}

// 1. Happy path: the Ministry registers a university.
func TestMinistryRegistersInstitution(t *testing.T) {
	l := withUniversity(t)

	inst, err := institutions.GetInstitution(l.as(university), university)
	ok(t, err)
	if inst.Status != StatusActive || inst.Name != "Demo University" {
		t.Fatalf("unexpected institution: %+v", inst)
	}
	if inst.RegisteredAt != "2026-07-01T09:01:00Z" {
		t.Fatalf("registeredAt should be the tx timestamp, got %s", inst.RegisteredAt)
	}
	fails(t, institutions.RegisterInstitution(l.as(ministry), university, "Again"), "already registered")
	fails(t, institutions.RegisterInstitution(l.as(ministry), ministry, "Ministry Uni"), "cannot register itself")
}

// 2. Only the Ministry can manage institutions.
func TestUniversityCannotManageInstitutions(t *testing.T) {
	l := withUniversity(t)

	fails(t, institutions.RegisterInstitution(l.as(university), otherUni, "Fake Uni"), "access denied")
	fails(t, institutions.SetInstitutionStatus(l.as(university), university, StatusSuspended), "access denied")
	fails(t, institutions.SetInstitutionStatus(l.as(ministry), university, "CLOSED"), "invalid status")
}

// 3. Happy path: issue, read and verify a credential.
func TestIssueAndVerifyCredential(t *testing.T) {
	l := withCredential(t)

	cred, err := credentials.GetCredential(l.as(otherUni), credID)
	ok(t, err)
	if cred.IssuerMSP != university || cred.Status != StatusActive || cred.DiplomaHash != goodHash {
		t.Fatalf("unexpected credential: %+v", cred)
	}
	if cred.IssuedAt != "2026-07-01T09:02:00Z" {
		t.Fatalf("issuedAt should be the tx timestamp, got %s", cred.IssuedAt)
	}

	res, err := credentials.VerifyCredential(l.as(otherUni), credID, goodHash)
	ok(t, err)
	if !res.Match || res.Status != StatusActive || res.IssuerMSP != university {
		t.Fatalf("expected a valid match, got %+v", res)
	}
}

// 4. A tampered diploma gives a different hash, so there is no match.
func TestVerifyTamperedHashDoesNotMatch(t *testing.T) {
	l := withCredential(t)

	tampered := hashOf(`{"student":"Alice","grade":"A+"}`, "c0ffee")
	res, err := credentials.VerifyCredential(l.as(otherUni), credID, tampered)
	ok(t, err)
	if res.Match {
		t.Fatalf("tampered hash must not match")
	}
}

// 5. Wrong org: an org that is not a registered institution cannot issue.
func TestUnregisteredOrgCannotIssue(t *testing.T) {
	l := withUniversity(t)
	fails(t, credentials.IssueCredential(l.as(otherUni), credID, goodHash, programme), "not registered")
}

// 6. A suspended institution cannot issue.
func TestSuspendedInstitutionCannotIssue(t *testing.T) {
	l := withUniversity(t)
	ok(t, institutions.SetInstitutionStatus(l.as(ministry), university, StatusSuspended))

	fails(t, credentials.IssueCredential(l.as(university), credID, goodHash, programme), "SUSPENDED")
}

// 7. Duplicate credential IDs are rejected.
func TestDuplicateCredentialRejected(t *testing.T) {
	l := withCredential(t)
	fails(t, credentials.IssueCredential(l.as(university), credID, goodHash, programme), "already exists")
}

// 8. Bad inputs are rejected.
func TestIssueRejectsInvalidInput(t *testing.T) {
	l := withUniversity(t)
	ctx := l.as(university)

	fails(t, credentials.IssueCredential(ctx, credID, "abc123", programme), "64 hexadecimal")
	fails(t, credentials.IssueCredential(ctx, credID, strings.Repeat("z", 64), programme), "64 hexadecimal")
	fails(t, credentials.IssueCredential(ctx, "not-a-uuid", goodHash, programme), "must be a UUID")
	fails(t, credentials.IssueCredential(ctx, credID, goodHash, ""), "invalid programmeCode")
}

// 9. The issuer revokes; revoking twice fails; history is recorded.
func TestRevokeByIssuerAndRevokeTwice(t *testing.T) {
	l := withCredential(t)

	ok(t, revocations.RevokeCredential(l.as(university), credID, "ADMIN_ERROR"))
	res, err := credentials.VerifyCredential(l.as(otherUni), credID, goodHash)
	ok(t, err)
	if !res.Match || res.Status != StatusRevoked {
		t.Fatalf("expected match with status REVOKED, got %+v", res)
	}

	fails(t, revocations.RevokeCredential(l.as(university), credID, "ADMIN_ERROR"), "already revoked")

	history, err := revocations.GetHistory(l.as(otherUni), credID)
	ok(t, err)
	if len(history) != 2 {
		t.Fatalf("expected 2 history records (ISSUE, REVOKE), got %d", len(history))
	}
	h := history[1]
	if h.Action != "REVOKE" || h.OldStatus != StatusActive || h.NewStatus != StatusRevoked ||
		h.ActorMSP != university || h.ReasonCode != "ADMIN_ERROR" || h.TxID != "tx3" || h.Timestamp != "2026-07-01T09:03:00Z" {
		t.Fatalf("unexpected history record: %+v", h)
	}
}

// 10. Wrong org: another university cannot revoke; the Ministry can.
func TestRevokeWrongOrgRejectedMinistryAllowed(t *testing.T) {
	l := withCredential(t)
	ok(t, institutions.RegisterInstitution(l.as(ministry), otherUni, "Other University"))

	fails(t, revocations.RevokeCredential(l.as(otherUni), credID, "INVESTIGATION"), "access denied")
	fails(t, revocations.RevokeCredential(l.as(university), credID, "made a mistake"), "invalid reasonCode")

	ok(t, revocations.RevokeCredential(l.as(ministry), credID, "INVESTIGATION"))
	cred, err := credentials.GetCredential(l.as(ministry), credID)
	ok(t, err)
	if cred.Status != StatusRevoked {
		t.Fatalf("expected REVOKED, got %s", cred.Status)
	}
}

// 11. Suspend and reinstate (issuer only); REVOKED is final.
func TestSuspendReinstateAndRevokedIsFinal(t *testing.T) {
	l := withCredential(t)

	fails(t, revocations.SuspendCredential(l.as(ministry), credID, "INVESTIGATION"), "access denied")

	ok(t, revocations.SuspendCredential(l.as(university), credID, "INVESTIGATION"))
	fails(t, revocations.SuspendCredential(l.as(university), credID, "INVESTIGATION"), "expected ACTIVE")
	ok(t, revocations.ReinstateCredential(l.as(university), credID))
	fails(t, revocations.ReinstateCredential(l.as(university), credID), "expected SUSPENDED")

	ok(t, revocations.RevokeCredential(l.as(university), credID, "ADMIN_ERROR"))
	fails(t, revocations.ReinstateCredential(l.as(university), credID), "REVOKED is final")
	fails(t, revocations.SuspendCredential(l.as(university), credID, "INVESTIGATION"), "REVOKED is final")

	history, err := revocations.GetHistory(l.as(otherUni), credID)
	ok(t, err)
	var actions []string
	for _, h := range history {
		actions = append(actions, h.Action)
	}
	if got := strings.Join(actions, ","); got != "ISSUE,SUSPEND,REINSTATE,REVOKE" {
		t.Fatalf("unexpected history: %s", got)
	}
}

// 12. The Ministry can revoke a credential that the university suspended and never reinstated.
func TestMinistryRevokesSuspendedCredential(t *testing.T) {
	l := withCredential(t)

	ok(t, revocations.SuspendCredential(l.as(university), credID, "INVESTIGATION"))
	fails(t, revocations.ReinstateCredential(l.as(ministry), credID), "access denied")
	ok(t, revocations.RevokeCredential(l.as(ministry), credID, "INVESTIGATION"))

	history, err := revocations.GetHistory(l.as(otherUni), credID)
	ok(t, err)
	h := history[len(history)-1]
	if h.Action != "REVOKE" || h.OldStatus != StatusSuspended || h.NewStatus != StatusRevoked || h.ActorMSP != ministry {
		t.Fatalf("unexpected history record: %+v", h)
	}
}

// M5: only the four fixed reason codes are accepted.
func TestReasonCodeFixedList(t *testing.T) {
	l := withCredential(t)
	fails(t, revocations.RevokeCredential(l.as(university), credID, "FRAUD"), "invalid reasonCode")
	ok(t, revocations.RevokeCredential(l.as(university), credID, "ADMIN_ERROR"))
}
