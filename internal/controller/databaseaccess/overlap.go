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

// Event actions for OverlappingAccess, one per kind of overlap. The events
// API folds events that share type, reason, action, regarding and related into
// one series and keeps only the first note (#84), so each kind gets its own
// action and the peer goes in related.
const (
	actionRevokeOnDelete = "RevokeOnDelete"
	actionCreateSchema   = "CreateSchema"
)

// overlap is one way a peer resource undoes grants da declares.
type overlap struct {
	peer    *dbv1alpha1.DatabaseAccess
	action  string
	message string
}

// enforcing reports whether da changes the database. An Observe resource
// neither applies nor revokes on delete, so it cannot undo another's grants
// (#85).
func enforcing(da *dbv1alpha1.DatabaseAccess) bool {
	return da.Spec.Mode != dbv1alpha1.ModeObserve
}

// overlaps returns each way a live resource in others that shares da's role
// and database would undo grants da declares: on delete, when either side
// revokes on delete, and on every reconcile, when the two disagree on
// createSchema (#75). Only Enforce resources count on either side. Neither
// is guarded: the controller does not know about other resources when it
// revokes, and two endpoints that reach one server (a cluster and an instance
// endpoint) are not recognized as one.
func overlaps(da *dbv1alpha1.DatabaseAccess, others []dbv1alpha1.DatabaseAccess) []overlap {
	key := keyOf(da)
	var out []overlap
	for i := range others {
		o := &others[i]
		if o.UID == da.UID || !o.DeletionTimestamp.IsZero() || keyOf(o) != key {
			continue
		}
		other := o.Namespace + "/" + o.Name
		selfRevokes := da.Spec.RevokeOnDelete && enforcing(da)
		otherRevokes := o.Spec.RevokeOnDelete && enforcing(o)
		if selfRevokes || otherRevokes {
			var who string
			switch {
			case selfRevokes && otherRevokes:
				who = "deleting either revokes"
			case selfRevokes:
				who = "deleting this resource (revokeOnDelete) revokes"
			default:
				who = "deleting " + other + " (revokeOnDelete) revokes"
			}
			out = append(out, overlap{peer: o, action: actionRevokeOnDelete, message: fmt.Sprintf(
				"role %q on database %q is also declared by %s; %s the database grants, and any shared schema's, "+
					"that the other still declares until its next reconcile. Use one DatabaseAccess per role per database",
				key.role, key.database, other, who,
			)})
		}
		if da.Spec.CreateSchema != o.Spec.CreateSchema && enforcing(da) && enforcing(o) {
			out = append(out, overlap{peer: o, action: actionCreateSchema, message: fmt.Sprintf(
				"role %q on database %q is also declared by %s with createSchema=%t, and this resource has "+
					"createSchema=%t: each grants or revokes CREATE on the database after the other did, on every "+
					"reconcile, and still reports Converged because it re-plans after its own apply. "+
					"Use one DatabaseAccess per role per database",
				key.role, key.database, other, o.Spec.CreateSchema, da.Spec.CreateSchema,
			)})
		}
	}
	return out
}

// warnOverlaps records an OverlappingAccess event for each overlap, with the
// peer as the related object. A failed list only skips the warning; it never
// fails the reconcile.
func (r *Reconciler) warnOverlaps(ctx context.Context, da *dbv1alpha1.DatabaseAccess) {
	if r.Recorder == nil {
		return
	}
	var all dbv1alpha1.DatabaseAccessList
	if err := r.List(ctx, &all); err != nil {
		ctrl.LoggerFrom(ctx).Error(err, "listing DatabaseAccess resources to check for overlaps")
		return
	}
	for _, ov := range overlaps(da, all.Items) {
		r.Recorder.Eventf(da, ov.peer, corev1.EventTypeWarning, ReasonOverlappingAccess, ov.action, "%s", ov.message)
	}
}
