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

	// Every engine.Access field is exercised above, down through the
	// Namespaces elements, so a new one fails here until this test, and the
	// mapping, set it.
	for _, path := range zeroFields(reflect.ValueOf(want), "engine.Access") {
		t.Errorf("%s is zero in want; set it so the mapping is tested", path)
	}
}

// zeroFields returns the path of each struct field that is zero in v. A field
// of a slice-of-struct counts as set when any element sets it, so one element
// may carry Owner and another leave it false.
func zeroFields(v reflect.Value, path string) []string {
	var out []string
	for i := range v.NumField() {
		f, name := v.Field(i), path+"."+v.Type().Field(i).Name
		if f.IsZero() {
			out = append(out, name)
			continue
		}
		if f.Kind() != reflect.Slice || f.Type().Elem().Kind() != reflect.Struct {
			continue
		}
		missing := map[string]int{}
		for j := range f.Len() {
			for _, p := range zeroFields(f.Index(j), name+"[]") {
				missing[p]++
			}
		}
		for p, n := range missing {
			if n == f.Len() {
				out = append(out, p)
			}
		}
	}
	return out
}

func TestZeroFieldsFindsAnUnsetNestedField(t *testing.T) {
	a := engine.Access{
		Database: "d", Principal: "p", IAMAuth: true, CreateSchema: true,
		Namespaces: []engine.Namespace{{Name: "a", Privileges: []string{"SELECT"}}},
	}
	got := zeroFields(reflect.ValueOf(a), "engine.Access")
	if len(got) != 1 || got[0] != "engine.Access.Namespaces[].Owner" {
		t.Errorf("zeroFields = %q, want only engine.Access.Namespaces[].Owner", got)
	}
}

func TestAccessDefaultsTheDatabase(t *testing.T) {
	if got := Access(dbv1alpha1.DatabaseAccessSpec{Role: "r"}).Database; got != "appdb" {
		t.Errorf("Database = %q, want appdb", got)
	}
}
