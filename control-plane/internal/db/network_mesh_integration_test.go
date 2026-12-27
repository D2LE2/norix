package db_test

import (
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestPrivateNetworkOfTheNodes(t *testing.T) {
	f := newAdoptFixture(t)
	second, third := f.addNode("node-2"), f.addNode("node-3")
	plan := func(node string) db.DesiredNetworkPlan {
		t.Helper()
		got, err := db.GetDesiredNetworkPlan(f.ctx, f.app, f.org, node)
		f.must(err)
		return got
	}
	for node, address := range map[string]string{f.node: "192.0.2.1", second: "2001:db8::2", third: "127.0.0.1"} {
		f.exec(`UPDATE nodes SET address = $2, hostname = 'a-name-without-dns' WHERE id = $1::uuid`, node, address)
	}
	for i, node := range []string{f.node, second, third} {
		if got, want := plan(node).Address, []string{"10.88.0.1/32", "10.88.0.2/32", "10.88.0.3/32"}[i]; got != want {
			t.Fatalf("address %s, want %s", got, want)
		}
	}
	first := plan(f.node)
	if len(first.Peers) != 2 || first.Peers[0].Endpoint != "[2001:db8::2]:51820" || first.Peers[1].Endpoint != "" {
		t.Fatalf("peers = %+v", first.Peers)
	}
	if !strings.Contains(first.WGConfig, "Endpoint = [2001:db8::2]:51820") || strings.Contains(first.WGConfig, "without-dns") {
		t.Fatal("the configuration does not use the address of the node")
	}
	if again := plan(f.node); again.WGConfig != first.WGConfig || again.Generation != first.Generation {
		t.Fatal("the same nodes give another plan")
	}

	// A node that leaves frees its address, and only a new one takes it.
	f.exec(`DELETE FROM nodes WHERE id = $1::uuid`, second)
	fourth := f.addNode("node-4")
	if got := plan(fourth).Address; got != "10.88.0.2/32" {
		t.Fatalf("address of the new node: %s", got)
	}
	// Older versions could repeat one.
	f.exec(`UPDATE nodes SET wg_address = '10.88.0.3/32' WHERE id = $1::uuid`, fourth)
	if got := plan(fourth).Address; got != "10.88.0.2/32" {
		t.Fatalf("the repeated address stays: %s", got)
	}
	if got := plan(third).Address; got != "10.88.0.3/32" {
		t.Fatalf("the older node lost its address: %s", got)
	}

	rotated, err := db.RotateNodeWireGuardKeys(f.ctx, f.app, f.org, third, db.AuditActor{})
	f.must(err)
	if rotated.WGPublicKey == plan(f.node).PublicKey || !strings.Contains(plan(f.node).WGConfig, rotated.WGPublicKey) || plan(third).Address != "10.88.0.3/32" {
		t.Fatal("the other nodes need the new key, and the address stays")
	}
	f.exec(`UPDATE nodes SET status = 'offline' WHERE id = $1::uuid`, third)
	if got := plan(f.node).Peers; len(got) != 1 || got[0].NodeID != fourth {
		t.Fatalf("peers without the offline node: %+v", got)
	}
	other, _ := seedTenant(t, f.ctx, f.admin, "other"+f.org[:8], "other"+f.org+"@example.com")
	if _, err := db.GetDesiredNetworkPlan(f.ctx, f.app, other, f.node); err == nil {
		t.Fatal("another organization gets the keys of the node")
	}
}
