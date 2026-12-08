// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package databaseaccess

import (
	"reflect"
	"testing"

	dbv1alpha1 "github.com/blairham/database-access-controller/apis/db/v1alpha1"
	"github.com/blairham/database-access-controller/internal/engine"
)

// Every field the engine reads must come from the spec. Each spec field below
// is set to a non-zero value, so a mapping line that goes missing reads as a
// zero and fails the comparison (#80).
func TestAccessMapsEverySpecField(t *testing.T) {
	spec := dbv1alpha1.DatabaseAccessSpec{
		Instance:     dbv1alpha1.InstanceRef{Database: "orders"},
		Role:         "orders_app",
		GrantRdsIam:  true,
		CreateSchema: true,
		Grants: []dbv1alpha1.SchemaGrant{
			{Schema: "orders", Privileges: []string{"SELECT", "INSERT"}, OwnerOf: true},
			{Schema: "ref", Privileges: []string{"SELECT"}},
		},
	}
	want := engine.Access{
		Database:     "orders",
		Principal:    "orders_app",
		IAMAuth:      true,
		CreateSchema: true,
		Namespaces: []engine.Namespace{
			{Name: "orders", Privileges: []string{"SELECT", "INSERT"}, Owner: true},
			{Name: "ref", Privileges: []string{"SELECT"}},
		},
	}
	if got := Access(spec); !reflect.DeepEqual(got, want) {
		t.Errorf("Access() = %+v\nwant       %+v", got, want)
	}

	// Every engine.Access field is exercised above, so a new one fails here
	// until this test, and the mapping, set it.
	v := reflect.ValueOf(want)
	for i := range v.NumField() {
		if v.Field(i).IsZero() {
			t.Errorf("engine.Access.%s is zero in want; set it so the mapping is tested", v.Type().Field(i).Name)
		}
	}
}

func TestAccessDefaultsTheDatabase(t *testing.T) {
	if got := Access(dbv1alpha1.DatabaseAccessSpec{Role: "r"}).Database; got != "appdb" {
		t.Errorf("Database = %q, want appdb", got)
	}
}
