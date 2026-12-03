package main

import (
	"fmt"
	"time"

	"github.com/hyperledger/fabric-chaincode-go/v2/pkg/cid"
	"github.com/hyperledger/fabric-chaincode-go/v2/shim"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// mockStub is an in-memory world state. It embeds the real interface so it
// satisfies it; only the methods the chaincode uses are implemented
// (calling any other method panics, which would show up in the tests).
type mockStub struct {
	shim.ChaincodeStubInterface
	state  map[string][]byte
	txID   string
	txTime time.Time
}

func (s *mockStub) GetState(key string) ([]byte, error) { return s.state[key], nil }

func (s *mockStub) PutState(key string, value []byte) error {
	s.state[key] = append([]byte(nil), value...)
	return nil
}

func (s *mockStub) GetTxID() string { return s.txID }

func (s *mockStub) GetTxTimestamp() (*timestamppb.Timestamp, error) {
	return timestamppb.New(s.txTime), nil
}

// mockIdentity returns a fixed MSP ID for the caller.
type mockIdentity struct {
	cid.ClientIdentity
	mspID string
}

func (i *mockIdentity) GetMSPID() (string, error) { return i.mspID, nil }

// mockContext implements contractapi.TransactionContextInterface.
type mockContext struct {
	stub     *mockStub
	identity *mockIdentity
}

func (c *mockContext) GetStub() shim.ChaincodeStubInterface  { return c.stub }
func (c *mockContext) GetClientIdentity() cid.ClientIdentity { return c.identity }

// testLedger shares one world state between transactions sent by different orgs.
type testLedger struct {
	stub *mockStub
	n    int
}

var startTime = time.Date(2026, 7, 1, 9, 0, 0, 0, time.UTC)

func newLedger() *testLedger {
	return &testLedger{stub: &mockStub{state: map[string][]byte{}}}
}

// as starts a new transaction submitted by the given MSP.
// Each transaction gets its own tx ID and a timestamp one minute after the previous one.
func (l *testLedger) as(mspID string) *mockContext {
	l.n++
	l.stub.txID = fmt.Sprintf("tx%d", l.n)
	l.stub.txTime = startTime.Add(time.Duration(l.n) * time.Minute)
	return &mockContext{stub: l.stub, identity: &mockIdentity{mspID: mspID}}
}
