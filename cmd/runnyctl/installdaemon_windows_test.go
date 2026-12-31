//go:build windows

package main

import (
	"strings"
	"testing"
)

func TestRefuseMultipleOperators(t *testing.T) {
	if err := refuseMultipleOperators([]string{`CORP\alice`}); err != nil {
		t.Errorf("one operator: got %v, want nil", err)
	}
	err := refuseMultipleOperators([]string{`CORP\alice`, `CORP\bob`})
	if err == nil || !strings.Contains(err.Error(), "only the account that runs install-daemon") {
		t.Errorf("two operators: got %v, want an error that says which account Windows accepts", err)
	}
}

func TestRefuseSystemOperator(t *testing.T) {
	cases := map[string]bool{ // operator -> want error
		`NT AUTHORITY\SYSTEM`: true,
		`nt authority\system`: true, // case-insensitive
		`CORP\alice`:          false,
	}
	for op, wantErr := range cases {
		if err := refuseSystemOperator(op); (err != nil) != wantErr {
			t.Errorf("refuseSystemOperator(%q) error = %v, want error = %v", op, err, wantErr)
		}
	}
}
