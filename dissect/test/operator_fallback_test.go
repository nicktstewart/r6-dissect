package test

import (
	"encoding/json"
	"testing"

	"github.com/nicktstewart/r6-dissect/dissect"
)

func TestUnknownOperatorName(t *testing.T) {
	if got := dissect.Operator(123456789).Name(); got != dissect.UnknownOperatorName {
		t.Fatalf("Name() = %q, want %q", got, dissect.UnknownOperatorName)
	}
	if got := dissect.Noor.Name(); got != "Noor" {
		t.Fatalf("Noor.Name() = %q", got)
	}
}

func TestUnknownOperatorJSONKeepsID(t *testing.T) {
	out, err := json.Marshal(dissect.Operator(123456789))
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"name":"Unknown","id":123456789}`; string(out) != want {
		t.Fatalf("json = %s, want %s", out, want)
	}
}

func TestRoleReturnsEmptyForUnknownOperator(t *testing.T) {
	if got := dissect.Operator(123456789).Role(); got != "" {
		t.Fatalf("Role() = %q, want empty", got)
	}
}
