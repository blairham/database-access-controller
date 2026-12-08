// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package databaseaccess

import (
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	dbv1alpha1 "github.com/blairham/database-access-controller/apis/db/v1alpha1"
)

func overlapAccess(name, endpoint, database, role string, revoke bool) dbv1alpha1.DatabaseAccess {
	return dbv1alpha1.DatabaseAccess{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "team", UID: types.UID(name)},
		Spec: dbv1alpha1.DatabaseAccessSpec{
			Instance:       dbv1alpha1.InstanceRef{Endpoint: endpoint, Port: 5432, Database: database},
			Role:           role,
			RevokeOnDelete: revoke,
		},
	}
}

func TestOverlapsWarnsOnlyWhenARevokeWouldReachTheOther(t *testing.T) {
	const ep = "db.example.com"
	self := overlapAccess("self", ep, "appdb", "svc", true)
	deleting := overlapAccess("deleting", ep, "appdb", "svc", true)
	now := metav1.Now()
	deleting.DeletionTimestamp = &now

	for _, tc := range []struct {
		self  dbv1alpha1.DatabaseAccess
		other dbv1alpha1.DatabaseAccess
		name  string
		want  bool
	}{
		{
			name:  "same role and database, self revokes",
			self:  self,
			other: overlapAccess("o", ep, "appdb", "svc", false),
			want:  true,
		},
		{
			name:  "same role and database, other revokes",
			self:  overlapAccess("s", ep, "appdb", "svc", false),
			other: overlapAccess("o", ep, "appdb", "svc", true),
			want:  true,
		},
		{
			name:  "endpoint differs only in case and trailing dot",
			self:  self,
			other: overlapAccess("o", "DB.example.com.", "appdb", "svc", false),
			want:  true,
		},
		{
			name:  "empty database defaults to appdb on both",
			self:  overlapAccess("s", ep, "", "svc", true),
			other: overlapAccess("o", ep, "appdb", "svc", false),
			want:  true,
		},
		{
			name:  "neither revokes",
			self:  overlapAccess("s", ep, "appdb", "svc", false),
			other: overlapAccess("o", ep, "appdb", "svc", false),
			want:  false,
		},
		{
			name:  "different database (the #27 layout)",
			self:  self,
			other: overlapAccess("o", ep, "otherdb", "svc", true),
			want:  false,
		},
		{
			name:  "different role",
			self:  self,
			other: overlapAccess("o", ep, "appdb", "other", true),
			want:  false,
		},
		{
			name:  "different server",
			self:  self,
			other: overlapAccess("o", "db2.example.com", "appdb", "svc", true),
			want:  false,
		},
		{
			name:  "other already being deleted",
			self:  self,
			other: deleting,
			want:  false,
		},
		{
			name:  "itself",
			self:  self,
			other: self,
			want:  false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := overlaps(&tc.self, []dbv1alpha1.DatabaseAccess{tc.other})
			if (len(got) > 0) != tc.want {
				t.Fatalf("overlaps = %+v, want a warning: %t", got, tc.want)
			}
			if tc.want && !strings.Contains(got[0].message, "team/"+tc.other.Name) {
				t.Errorf("warning %+v does not name the other resource team/%s", got[0], tc.other.Name)
			}
		})
	}
}

// Two resources that disagree on createSchema grant and revoke CREATE in turn,
// with or without revokeOnDelete (#75), but only when both apply: an Observe
// resource changes nothing (#85).
func TestOverlapsWarnsWhenCreateSchemaDisagrees(t *testing.T) {
	const ep = "db.example.com"
	withCreate := func(name string, create bool, mode dbv1alpha1.Mode) dbv1alpha1.DatabaseAccess {
		da := overlapAccess(name, ep, "appdb", "svc", false)
		da.Spec.CreateSchema = create
		da.Spec.Mode = mode
		return da
	}
	const (
		enforce = dbv1alpha1.ModeEnforce
		observe = dbv1alpha1.ModeObserve
	)
	for _, tc := range []struct {
		name                string
		selfMode, otherMode dbv1alpha1.Mode
		self, other         bool
		want                bool
	}{
		{"self opts in, other does not", enforce, enforce, true, false, true},
		{"other opts in, self does not", enforce, enforce, false, true, true},
		{"both opt in", enforce, enforce, true, true, false},
		{"neither opts in", enforce, enforce, false, false, false},
		{"mode left empty means Enforce", "", "", true, false, true},
		{"other is in Observe mode", enforce, observe, true, false, false},
		{"self is in Observe mode", observe, enforce, false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			self := withCreate("s", tc.self, tc.selfMode)
			got := overlaps(&self, []dbv1alpha1.DatabaseAccess{withCreate("o", tc.other, tc.otherMode)})
			if (len(got) > 0) != tc.want {
				t.Fatalf("overlaps = %+v, want a warning: %t", got, tc.want)
			}
			if tc.want && (!strings.Contains(got[0].message, "team/o") || got[0].action != actionCreateSchema) {
				t.Errorf("warning %+v does not name team/o with action %s", got[0], actionCreateSchema)
			}
		})
	}
}

// An Observe resource never revokes on delete, so its revokeOnDelete does not
// threaten a peer; an Enforce peer's still threatens it.
func TestOverlapsIgnoresRevokeOnDeleteInObserveMode(t *testing.T) {
	const ep = "db.example.com"
	observing := overlapAccess("s", ep, "appdb", "svc", true)
	observing.Spec.Mode = dbv1alpha1.ModeObserve
	if got := overlaps(
		&observing,
		[]dbv1alpha1.DatabaseAccess{overlapAccess("o", ep, "appdb", "svc", false)},
	); len(
		got,
	) != 0 {
		t.Errorf("Observe self with revokeOnDelete: overlaps = %+v, want none", got)
	}
	got := overlaps(&observing, []dbv1alpha1.DatabaseAccess{overlapAccess("o", ep, "appdb", "svc", true)})
	if len(got) != 1 || !strings.Contains(got[0].message, "deleting team/o (revokeOnDelete)") {
		t.Errorf("Enforce peer with revokeOnDelete: overlaps = %+v, want one warning naming team/o as the revoker", got)
	}
}

// A peer that overlaps both ways yields one warning per kind, each with its
// own action and the peer attached, so the events API keeps them as separate
// series rather than folding the second into the first (#84).
func TestOverlapsReportsEachKindSeparately(t *testing.T) {
	const ep = "db.example.com"
	self := overlapAccess("s", ep, "appdb", "svc", true)
	self.Spec.CreateSchema = true
	peer := overlapAccess("o", ep, "appdb", "svc", false)

	got := overlaps(&self, []dbv1alpha1.DatabaseAccess{peer})
	if len(got) != 2 {
		t.Fatalf("overlaps = %+v, want two warnings", got)
	}
	actions := map[string]string{}
	for _, ov := range got {
		if ov.peer == nil || ov.peer.Name != "o" {
			t.Errorf("warning %+v does not carry the peer team/o", ov)
		}
		actions[ov.action] = ov.message
	}
	if m := actions[actionRevokeOnDelete]; !strings.Contains(m, "revokeOnDelete") {
		t.Errorf("%s warning = %q, want the revokeOnDelete text", actionRevokeOnDelete, m)
	}
	if m := actions[actionCreateSchema]; !strings.Contains(m, "createSchema=false") {
		t.Errorf("%s warning = %q, want the createSchema text", actionCreateSchema, m)
	}
}
