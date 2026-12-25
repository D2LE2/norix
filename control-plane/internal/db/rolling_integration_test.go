package db_test

import (
	"slices"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func (f *adoptFixture) observe(replica string, item db.ObservedWorkload) {
	f.t.Helper()
	item.ID = replica
	f.must(db.ApplyObservedWorkloads(f.ctx, f.app, f.org, f.node, []db.ObservedWorkload{item}))
}

// upstreams returns the ports behind the domain, or nil when the proxy must not send traffic.
func (f *adoptFixture) upstreams() (ports []string) {
	f.t.Helper()
	plan, err := db.ForceDesiredEdgePlan(f.ctx, f.app, f.org, f.node)
	f.must(err)
	for _, route := range plan.Routes {
		if route.Action == "upsert" {
			ports = append(ports, route.Upstreams...)
		}
	}
	return ports
}

func (f *adoptFixture) port(replica string) (port, surge int32) {
	f.t.Helper()
	f.must(f.admin.QueryRow(f.ctx, `SELECT host_port, COALESCE(surge_host_port, 0) FROM workload_replicas WHERE id = $1::uuid`, replica).Scan(&port, &surge))
	return port, surge
}

// The domain works during the whole update and changes to the new container (#517).
func TestRollingUpdateKeepsTheDomain(t *testing.T) {
	f := newAdoptFixture(t)
	f.domain()
	old, _ := f.port(f.replica)
	f.ack("running", "c1")
	before := f.upstreams()

	f.deploy()
	want := f.desired()
	if want.UpdateStrategy != "rolling" || want.SurgeHostPort <= 0 {
		t.Fatalf("not a rolling update: %+v", want)
	}
	f.observe(f.replica, db.ObservedWorkload{Status: "deploying", ContainerID: "c1", ObservedGeneration: want.DesiredGeneration - 1, HostPort: old})
	if got := f.upstreams(); !slices.Equal(got, before) {
		t.Fatalf("waiting for the new container: %v, want %v", got, before)
	}
	f.observe(f.replica, db.ObservedWorkload{Status: "running", ContainerID: "c2", ObservedGeneration: want.DesiredGeneration, HostPort: want.SurgeHostPort, Ready: true})
	if got := f.upstreams(); len(got) != 1 || slices.Equal(got, before) {
		t.Fatalf("after the update: %v", got)
	}
	// The old container still has its port for a moment.
	if port, err := db.ClaimHostPort(f.ctx, f.app, f.org, f.addWorkload("later"), old); err != nil || port == old {
		t.Fatalf("port of the replaced container given away: %d %v", port, err)
	}

	f.deploy()
	f.observe(f.replica, db.ObservedWorkload{Status: "failed", ContainerID: "c2", ObservedGeneration: f.row().Generation, HostPort: want.SurgeHostPort, Ready: true, Message: "bad image"})
	if got := f.upstreams(); len(got) != 1 {
		t.Fatal("a failed update took the domain away from the container that works")
	}
	f.observe(f.replica, db.ObservedWorkload{Status: "failed", ObservedGeneration: f.row().Generation})
	if got := f.upstreams(); got != nil {
		t.Fatalf("traffic for a dead app: %v", got)
	}
}

// Two deploys in a row: the first one ends when the second one is already ordered. The port that the
// first one took cannot be the port of the second one, or the application stays "failed".
func TestTheNextUpdateGetsItsOwnPort(t *testing.T) {
	f := newAdoptFixture(t)
	f.deploy()
	first := f.desired()
	f.deploy()
	f.observe(f.replica, db.ObservedWorkload{Status: "running", ContainerID: "c2", ObservedGeneration: first.DesiredGeneration, HostPort: first.SurgeHostPort, Ready: true})
	second := f.desired()
	if second.DesiredGeneration <= first.DesiredGeneration || second.HostPort != first.SurgeHostPort {
		t.Fatalf("first %+v, second %+v", first, second)
	}
	if second.SurgeHostPort <= 0 || second.SurgeHostPort == second.HostPort || second.SurgeHostPort == first.HostPort {
		t.Fatalf("ports in use: %d and %d; the update gets %d", second.HostPort, first.HostPort, second.SurgeHostPort)
	}
}

func TestDomainReachesEveryReadyReplica(t *testing.T) {
	f := newAdoptFixture(t)
	f.domain()
	_, err := f.admin.Exec(f.ctx, `UPDATE workloads SET replica_count = 2 WHERE id = $1::uuid`, f.workload)
	f.must(err)
	f.deploy()
	var second string
	f.must(f.admin.QueryRow(f.ctx, `SELECT id::text FROM workload_replicas WHERE workload_id = $1::uuid AND replica_index = 1`, f.workload).Scan(&second))
	f.ack("running", "c1")
	if got := f.upstreams(); len(got) != 1 {
		t.Fatalf("the second replica has not started: %v", got)
	}
	f.observe(second, db.ObservedWorkload{Status: "running", ContainerID: "c2", ObservedGeneration: 1, Ready: true})
	if got := f.upstreams(); len(got) != 2 {
		t.Fatalf("upstreams = %v, want both replicas", got)
	}
	f.observe(f.replica, db.ObservedWorkload{Status: "unready", ContainerID: "c1", ObservedGeneration: f.row().Generation})
	if got := f.upstreams(); len(got) != 1 {
		t.Fatalf("upstreams = %v, want only the ready replica", got)
	}
}

// Two containers cannot have the same volume or the same port.
func TestVolumesAndChosenPortsAreRecreated(t *testing.T) {
	f := newAdoptFixture(t)
	f.deploy()
	f.setApp(`volume_mounts = '[{"name":"data","mount_path":"/data"}]'`)
	if got := f.desired().UpdateStrategy; got != "recreate" {
		t.Fatalf("app with a volume: %s", got)
	}
	f.setApp(`volume_mounts = '[]', preferred_host_port = 25000`)
	f.deploy()
	if got := f.desired(); got.UpdateStrategy != "recreate" || got.HostPort != 25000 {
		t.Fatalf("app with a chosen port: %+v", got)
	}
}

func (f *adoptFixture) setApp(columns string) {
	f.t.Helper()
	_, err := f.admin.Exec(f.ctx, `UPDATE workloads SET `+columns+` WHERE id = $1::uuid`, f.workload)
	f.must(err)
}
