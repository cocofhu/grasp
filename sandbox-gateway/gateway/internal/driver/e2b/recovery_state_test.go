package e2b

import (
	"encoding/json"

	"reflect"
	"testing"
	"time"
)

func checkpointStateRecord() record {
	r := privateStateRecord()
	r.Phase = "paused"
	r.BackupKeep = 2
	r.RecoveryPoints = []recoveryPoint{{Name: "grasp-checkpoint", ID: "snapshot-id", SourceID: r.Provider.ID, CreatedAt: time.Now().UTC(), Dispatched: true, Ready: true}}
	r.LatestSnapshotID = "snapshot-id"
	r.Restore = &snapshotRestore{Token: "restore-attempt", SnapshotID: "snapshot-id", SourceID: r.Provider.ID, Dispatched: true}
	return r
}

func TestRecoveryStateRejectsPreviousJournal(t *testing.T) {
	d := privateStateDriver(t)
	r := privateStateRecord()
	r.Version = 1
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.opts.Cluster.Write(t.Context(), "e2b/"+r.ID, r.revision, string(data)); err != nil {
		t.Fatal(err)
	}
	if err := d.load(t.Context(), r.ID); err == nil {
		t.Fatal("opened a journal from a previous release")
	}
}

func TestRecoveryStateRejectsJournalFromAnotherGateway(t *testing.T) {
	d := privateStateDriver(t)
	r := privateStateRecord()
	if err := d.save(&r); err != nil {
		t.Fatal(err)
	}
	d.opts.OwnerID = "another-gateway"
	if err := d.load(t.Context(), r.ID); err == nil || len(d.entries) != 0 {
		t.Fatal("another Gateway's recovery journal was accepted")
	}
}

func TestRecoveryStatePreservesCaptureRestoreAndCleanupAcrossRestart(t *testing.T) {
	for name, prepare := range map[string]func(*record){
		"ambiguous-restore": func(r *record) {},
		"known-restored-guest": func(r *record) {
			r.Restore.SandboxID = "restored-guest"
		},
		"committed-release": func(r *record) {
			r.Restore, r.Phase = nil, "releasing"
		},
		"pending-capture": func(r *record) {
			r.Restore, r.LatestSnapshotID = nil, ""
			r.CaptureName = "grasp-capture"
			r.RecoveryPoints = append(r.RecoveryPoints, recoveryPoint{Name: r.CaptureName, SourceID: r.Provider.ID, Dispatched: true})
		},
		"pending-deletion": func(r *record) {
			r.Restore, r.LatestSnapshotID, r.Phase = nil, "", "deleting"
			r.RecoveryPoints[0].Deleting = true
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := privateStateDriver(t)
			r := checkpointStateRecord()
			prepare(&r)
			if err := d.save(&r); err != nil {
				t.Fatal(err)
			}
			if err := d.load(t.Context(), r.ID); err != nil {
				t.Fatal(err)
			}
			got := d.entries[r.ID].record
			if got.Version != 3 || got.BackupKeep != r.BackupKeep || got.CaptureName != r.CaptureName || got.LatestSnapshotID != r.LatestSnapshotID || !reflect.DeepEqual(got.Restore, r.Restore) || !reflect.DeepEqual(got.RecoveryPoints, r.RecoveryPoints) {
				t.Fatal("journal reload lost the pending capture/restore/cleanup intent")
			}
		})
	}
}

func TestRecoveryStateRejectsMalformedReferencesBeforeProviderCalls(t *testing.T) {
	for name, change := range map[string]func(*record){
		"snapshot-name":    func(r *record) { r.RecoveryPoints[0].Name = "foreign-name" },
		"snapshot-source":  func(r *record) { r.RecoveryPoints[0].SourceID = "../foreign" },
		"snapshot-id":      func(r *record) { r.RecoveryPoints[0].ID = "../foreign" },
		"ready-without-id": func(r *record) { r.RecoveryPoints[0].ID = "" },
		"duplicate-name":   func(r *record) { r.RecoveryPoints = append(r.RecoveryPoints, r.RecoveryPoints[0]) },
		"duplicate-immutable-id": func(r *record) {
			p := r.RecoveryPoints[0]
			p.Name = "grasp-other"
			r.RecoveryPoints = append(r.RecoveryPoints, p)
		},
		"missing-capture": func(r *record) { r.CaptureName = "grasp-absent" },
		"deleting-capture": func(r *record) {
			r.Restore, r.LatestSnapshotID = nil, ""
			r.CaptureName = r.RecoveryPoints[0].Name
			r.RecoveryPoints[0].Deleting = true
		},
		"missing-latest":     func(r *record) { r.LatestSnapshotID = "absent" },
		"unfinished-latest":  func(r *record) { r.RecoveryPoints[0].Ready = false },
		"deleting-latest":    func(r *record) { r.RecoveryPoints[0].Deleting = true },
		"negative-retention": func(r *record) { r.BackupKeep = -1 },
		"release-without-checkpoint": func(r *record) {
			r.Restore, r.LatestSnapshotID, r.Phase = nil, "", "releasing"
		},
		"restore-token":          func(r *record) { r.Restore.Token = "../token" },
		"restore-source":         func(r *record) { r.Restore.SourceID = "../source" },
		"restore-from-older":     func(r *record) { r.Restore.SnapshotID = "older-id" },
		"restore-without-latest": func(r *record) { r.Restore.SnapshotID, r.LatestSnapshotID = "", "" },
		"restore-guest":          func(r *record) { r.Restore.SandboxID = "../guest" },
		"undispatched-guest": func(r *record) {
			r.Restore.Dispatched = false
			r.Restore.SandboxID = "restored-guest"
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := privateStateDriver(t)
			r := checkpointStateRecord()
			if err := d.save(&r); err != nil {
				t.Fatal(err)
			}
			change(&r)
			data, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.opts.Cluster.Write(t.Context(), "e2b/"+r.ID, r.revision, string(data)); err != nil {
				t.Fatal(err)
			}
			if err := d.load(t.Context(), r.ID); err == nil {
				t.Fatal("unsafe checkpoint/restore reference was accepted")
			}
			if len(d.entries) != 0 {
				t.Fatal("invalid state became available to provider cleanup or restore")
			}
		})
	}
}
