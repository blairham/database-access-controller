// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package databaseaccess

import (
	"context"
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	ctrl "sigs.k8s.io/controller-runtime"

	dbv1alpha1 "github.com/blairham/database-access-controller/apis/db/v1alpha1"
)

// ReasonOverlappingAccess is the Warning event raised when another resource
// declares the same role on the same database and one would undo the other's
// grants: either side revokes on delete (#31), or they disagree on
// createSchema (#75).
const ReasonOverlappingAccess = "OverlappingAccess"

// accessKey is what makes two resources act on the same grants: the role is
// server-wide, grants are per database.
type accessKey struct {
	endpoint string
	database string
	role     string
	port     int32
}

func keyOf(da *dbv1alpha1.DatabaseAccess) accessKey {
	a := Access(da.Spec)
	return accessKey{
		endpoint: strings.TrimSuffix(strings.ToLower(da.Spec.Instance.Endpoint), "."),
		port:     da.Spec.Instance.Port,
		database: a.Database,
		role:     a.Principal,
	}
}

// overlaps returns a warning for each live resource in others that shares
// da's role and database and would undo grants da declares: on delete, when
// either side revokes on delete, and on every reconcile, when the two disagree
// on createSchema (#75). Neither is guarded: the controller does not know about
// other resources when it revokes, and two endpoints that reach one server (a
// cluster and an instance endpoint) are not recognized as one.
func overlaps(da *dbv1alpha1.DatabaseAccess, others []dbv1alpha1.DatabaseAccess) []string {
	key := keyOf(da)
	var out []string
	for i := range others {
		o := &others[i]
		if o.UID == da.UID || !o.DeletionTimestamp.IsZero() || keyOf(o) != key {
			continue
		}
		other := o.Namespace + "/" + o.Name
		if da.Spec.RevokeOnDelete || o.Spec.RevokeOnDelete {
			var who string
			switch {
			case da.Spec.RevokeOnDelete && o.Spec.RevokeOnDelete:
				who = "deleting either revokes"
			case da.Spec.RevokeOnDelete:
				who = "deleting this resource (revokeOnDelete) revokes"
			default:
				who = "deleting " + other + " (revokeOnDelete) revokes"
			}
			out = append(out, fmt.Sprintf(
				"role %q on database %q is also declared by %s; %s the database grants, and any shared schema's, "+
					"that the other still declares until its next reconcile. Use one DatabaseAccess per role per database",
				key.role, key.database, other, who,
			))
		}
		if da.Spec.CreateSchema != o.Spec.CreateSchema {
			out = append(out, fmt.Sprintf(
				"role %q on database %q is also declared by %s with createSchema=%t, and this resource has "+
					"createSchema=%t: the two grant and revoke CREATE on the database in turn on every reconcile. "+
					"Use one DatabaseAccess per role per database",
				key.role, key.database, other, o.Spec.CreateSchema, da.Spec.CreateSchema,
			))
		}
	}
	return out
}

// warnOverlaps records an OverlappingAccess event for each overlap. A failed
// list only skips the warning; it never fails the reconcile.
func (r *Reconciler) warnOverlaps(ctx context.Context, da *dbv1alpha1.DatabaseAccess) {
	if r.Recorder == nil {
		return
	}
	var all dbv1alpha1.DatabaseAccessList
	if err := r.List(ctx, &all); err != nil {
		ctrl.LoggerFrom(ctx).Error(err, "listing DatabaseAccess resources to check for overlaps")
		return
	}
	for _, msg := range overlaps(da, all.Items) {
		r.Recorder.Eventf(da, nil, corev1.EventTypeWarning, ReasonOverlappingAccess, "Reconcile", "%s", msg)
	}
}
