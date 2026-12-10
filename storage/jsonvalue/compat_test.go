package jsonvalue_test

import (
	"testing"

	"github.com/AviaryDevs/solovey-backend/storage/jsonvalue"
)

func TestPersistedInputValidationKeepsItsPublicContract(t *testing.T) {
	if jsonvalue.MaxStrictDepth != 256 || jsonvalue.MaxStrictMembers != 1<<20 {
		t.Fatal("persisted JSON limits changed")
	}
	if err := jsonvalue.StrictObject([]byte(`{"value":[9007199254740993]}`)); err != nil {
		t.Fatal(err)
	}
	if err := jsonvalue.StrictObject([]byte(`{"value":1,"value":2}`)); err == nil || err.Error() != "JSON member is ambiguous" {
		t.Fatalf("ambiguous stored input: %v", err)
	}
	if err := jsonvalue.OptionalObject("client config", []byte(`[]`)); err == nil || err.Error() != "client config must be a JSON object" {
		t.Fatalf("client config shape: %v", err)
	}
	if err := jsonvalue.OptionalArray("client links", []byte(`null`)); err != nil {
		t.Fatalf("a null optional list must still be accepted: %v", err)
	}
}
